// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package attributeverification pins a contact attribute before a challenge and records it as verified
// once the challenge is passed.
package attributeverification

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/thunder-id/thunderid/internal/entity"
	"github.com/thunder-id/thunderid/internal/entitytype"
	entitytypemodel "github.com/thunder-id/thunderid/internal/entitytype/model"
	syscontext "github.com/thunder-id/thunderid/internal/system/context"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/observability/event"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// AttributeVerificationServiceInterface pins and records contact attribute verification.
type AttributeVerificationServiceInterface interface {
	// PrepareAttributeVerification pins the requested contact without writing.
	PrepareAttributeVerification(ctx context.Context, request providers.AttributeVerificationRequest) (
		*providers.AttributeVerificationPin, *tidcommon.ServiceError)
	// RecordAttributeVerification records the pinned contact as verified if it is still current.
	RecordAttributeVerification(ctx context.Context, pin providers.AttributeVerificationPin) *tidcommon.ServiceError
	// GetVerifiedAttributes returns the verified attributes of a loaded entity without reading storage.
	GetVerifiedAttributes(ctx context.Context, loaded providers.Entity) map[string]providers.VerifiedAttribute
}

// attributeVerificationService is the default implementation of AttributeVerificationServiceInterface.
type attributeVerificationService struct {
	entityService     entity.EntityServiceInterface
	entityTypeService entitytype.EntityTypeServiceInterface
	observability     providers.ObservabilityProvider
	authorizer        sysauthz.SystemAuthorizationServiceInterface
	logger            *log.Logger
}

// newAttributeVerificationService creates the attribute verification service.
func newAttributeVerificationService(entityService entity.EntityServiceInterface,
	entityTypeService entitytype.EntityTypeServiceInterface, observability providers.ObservabilityProvider,
	authorizer sysauthz.SystemAuthorizationServiceInterface) *attributeVerificationService {
	return &attributeVerificationService{
		entityService:     entityService,
		entityTypeService: entityTypeService,
		observability:     observability,
		authorizer:        authorizer,
		logger:            log.GetLogger().With(log.String(log.LoggerKeyComponentName, "AttributeVerificationService")),
	}
}

// PrepareAttributeVerification pins the stored contact of an existing user, or for a user pending
// creation the given value checked against the user type, without a subject and without an event. It
// also pins an agent's external owner named by an email address or mobile number. A declarative user or
// agent, an agent owner that is local or named by a user ID, an agent owner asked for by a runtime caller,
// any other entity and an attribute that is not a non-empty email or mobile contact of its type are refused.
func (s *attributeVerificationService) PrepareAttributeVerification(ctx context.Context,
	request providers.AttributeVerificationRequest) (*providers.AttributeVerificationPin, *tidcommon.ServiceError) {
	if request.PendingCreation {
		// Only users are created after verification.
		return s.prepareContact(ctx, providers.EntityCategoryUser, request.EntityType, request.Attribute,
			request.Value)
	}

	contact, _, svcErr := s.readStoredContact(ctx, request.EntityID, request.Attribute)
	if svcErr != nil {
		return nil, svcErr
	}

	actor := security.GetSubject(ctx)
	if actor == "" {
		actor = contact.pin.Subject
	}
	s.publishEvent(ctx, event.EventTypeAttributeVerificationRequested, contact.category, contact.pin, actor,
		providers.StatusSuccess)
	return &contact.pin, nil
}

// RecordAttributeVerification records a pinned contact, a user's or an agent's external owner, as verified. A
// subject deleted since the pin, or a contact that changed or is no longer eligible, is refused.
func (s *attributeVerificationService) RecordAttributeVerification(ctx context.Context,
	pin providers.AttributeVerificationPin) *tidcommon.ServiceError {
	contact, category, svcErr := s.readStoredContact(ctx, pin.Subject, pin.Attribute)
	if svcErr == nil && !s.samePin(contact.pin, pin) {
		svcErr = &ErrorAttributeNotVerifiable
	}

	if svcErr != nil {
		if svcErr.Type == tidcommon.ClientErrorType {
			subjectCategory := s.refusedSubjectCategory(category, pin)
			s.publishEvent(ctx, event.EventTypeAttributeVerificationRefused, subjectCategory, pin,
				s.proofActor(subjectCategory, pin), providers.StatusFailure)
		}

		return svcErr
	}

	// The entity service compares the canonical value again under the entity lock.
	applied, err := s.entityService.RecordAttributeVerification(ctx, entity.AttributeVerificationRecord{
		EntityID: pin.Subject, EntityCategory: contact.category, EntityType: contact.entityType,
		Attribute: pin.Attribute, Value: pin.Value, VerifiedAt: time.Now()})
	if err != nil {
		return s.serverError(ctx, "Failed to record attribute verification", pin.Subject, err)
	}

	if !applied {
		s.publishEvent(ctx, event.EventTypeAttributeVerificationRefused, contact.category, pin,
			s.proofActor(contact.category, pin), providers.StatusFailure)
		return &ErrorAttributeNotVerifiable
	}

	s.publishEvent(ctx, event.EventTypeAttributeVerificationVerified, contact.category, pin,
		s.proofActor(contact.category, pin), providers.StatusSuccess)
	return nil
}

// GetVerifiedAttributes returns the verifications recorded in the system attributes of a mutable user,
// without reading the user type's schema, and an empty map for any other entity. It logs and returns nil
// when the verification state cannot be read.
func (s *attributeVerificationService) GetVerifiedAttributes(ctx context.Context,
	loaded providers.Entity) map[string]providers.VerifiedAttribute {
	if loaded.Category != providers.EntityCategoryUser || loaded.IsReadOnly {
		return map[string]providers.VerifiedAttribute{}
	}

	entries, err := entity.ReadRecordedAttributeVerifications(loaded.SystemAttributes)
	if err != nil {
		s.logger.Warn(ctx, "Failed to read the verified attributes of an entity",
			log.MaskedString(log.LoggerKeyEntityID, loaded.ID), log.Error(err))
		return nil
	}

	return entries
}

// readStoredContact reads the stored contact of a user, or the owner of an agent, and pins its canonical
// value. An unknown entity, a declarative entity, an entity the caller may not update, an agent attribute
// other than the owner and a user attribute that is not a non-empty email or mobile contact of the user's
// type are refused. It also returns the category of the entity read, empty when none was, so a refusal names
// its subject.
func (s *attributeVerificationService) readStoredContact(ctx context.Context, entityID, attribute string) (
	*storedContact, providers.EntityCategory, *tidcommon.ServiceError) {
	profile, err := s.entityService.GetEntityProfile(ctx, entityID)
	if errors.Is(err, entity.ErrEntityNotFound) {
		return nil, "", &ErrorAttributeNotVerifiable
	}

	if err != nil {
		return nil, "", s.serverError(ctx, "Failed to read the contact for attribute verification", entityID, err)
	}

	if profile.IsReadOnly {
		return nil, profile.Category, &ErrorAttributeNotVerifiable
	}

	isAgentOwner := profile.Category == providers.EntityCategoryAgent &&
		attribute == entity.AgentOwnerVerificationAttribute
	if profile.Category != providers.EntityCategoryUser && !isAgentOwner {
		return nil, profile.Category, &ErrorAttributeNotVerifiable
	}

	// An agent's owner is verified only for an administrator who may update the agent. A runtime caller, such as
	// a self flow an agent's own token starts, would pass the authorizer, so it is refused here.
	if isAgentOwner && security.IsRuntimeContext(ctx) {
		return nil, profile.Category, &ErrorAttributeNotVerifiable
	}

	if svcErr := s.authorize(ctx, profile); svcErr != nil {
		return nil, profile.Category, svcErr
	}

	if isAgentOwner {
		contact, svcErr := s.agentOwnerContact(profile)
		return contact, profile.Category, svcErr
	}

	var values map[string]json.RawMessage
	if len(profile.Attributes) > 0 {
		if err := json.Unmarshal(profile.Attributes, &values); err != nil {
			return nil, profile.Category, s.serverError(ctx, "Failed to read the contact for attribute verification",
				entityID, err)
		}
	}

	var value string
	if err := json.Unmarshal(values[attribute], &value); err != nil {
		return nil, profile.Category, &ErrorAttributeNotVerifiable
	}

	pin, svcErr := s.prepareContact(ctx, profile.Category, profile.Type, attribute, value)
	if svcErr != nil {
		return nil, profile.Category, svcErr
	}

	pin.Subject = entityID
	return &storedContact{pin: *pin, category: profile.Category, entityType: profile.Type}, profile.Category, nil
}

// authorize requires the caller to be allowed to update the user, or the agent whose owner is verified, in
// its organization unit. A runtime caller, such as a flow acting for whoever drives it, is allowed by the
// authorizer.
func (s *attributeVerificationService) authorize(ctx context.Context,
	profile *providers.Entity) *tidcommon.ServiceError {
	action, resourceType := security.ActionUpdateUser, security.ResourceTypeUser
	if profile.Category == providers.EntityCategoryAgent {
		action, resourceType = security.ActionUpdateAgent, security.ResourceTypeAgent
	}

	allowed, svcErr := s.authorizer.IsActionAllowed(ctx, action, &sysauthz.ActionContext{
		ResourceType: resourceType, OUID: profile.OUID, ResourceID: profile.ID,
	})
	if svcErr != nil {
		s.logger.Error(ctx, "Failed to authorize attribute verification",
			log.MaskedString(log.LoggerKeyEntityID, profile.ID), log.String("errorCode", svcErr.Code))
		return &tidcommon.InternalServerError
	}

	if !allowed {
		return &tidcommon.ErrorUnauthorized
	}

	return nil
}

// agentOwnerContact pins an agent's owner when the owner is managed in another identity system and named by
// an email address or a mobile number. Any other owner, or no owner, is refused.
func (s *attributeVerificationService) agentOwnerContact(
	profile *providers.Entity) (*storedContact, *tidcommon.ServiceError) {
	value, contactType := entity.AgentOwnerContact(profile.SystemAttributes)
	if value == "" {
		return nil, &ErrorAttributeNotVerifiable
	}

	return &storedContact{pin: providers.AttributeVerificationPin{Subject: profile.ID,
		Attribute: entity.AgentOwnerVerificationAttribute, Value: value,
		Channel: entitytypemodel.ContactChannel(contactType), SubjectCategory: profile.Category},
		category: profile.Category, entityType: profile.Type}, nil
}

// prepareContact checks the entity type's schema and pins a canonical contact value without writing.
func (s *attributeVerificationService) prepareContact(ctx context.Context, category providers.EntityCategory,
	entityType, attribute, value string) (*providers.AttributeVerificationPin, *tidcommon.ServiceError) {
	if entityType == "" || s.entityTypeService == nil {
		return nil, &ErrorAttributeNotVerifiable
	}

	attributes, svcErr := s.entityTypeService.GetAttributes(ctx, entitytype.TypeCategory(category), entityType,
		entitytype.AttributeFilter{AllowNonCredential: true})
	if svcErr != nil {
		if svcErr.Code == entitytype.ErrorEntityTypeNotFound.Code {
			return nil, &ErrorAttributeNotVerifiable
		}

		s.logger.Error(ctx, "Failed to read the contact schema for attribute verification",
			log.String("errorCode", svcErr.Code))
		return nil, &tidcommon.InternalServerError
	}

	for _, contact := range attributes {
		if contact.Attribute != attribute || !entitytypemodel.IsContactType(contact.Type) {
			continue
		}

		value = entitytypemodel.CanonicalContactValue(contact.Type, value)
		if strings.TrimSpace(value) == "" {
			return nil, &ErrorAttributeNotVerifiable
		}

		return &providers.AttributeVerificationPin{Attribute: attribute, Value: value,
			Channel: entitytypemodel.ContactChannel(contact.Type), SubjectCategory: category}, nil
	}

	return nil, &ErrorAttributeNotVerifiable
}

// samePin reports whether a stored contact still pins the value a proof was made for. The subject's category is
// not compared, so a pin made before pins carried it still matches.
func (s *attributeVerificationService) samePin(stored, proven providers.AttributeVerificationPin) bool {
	return stored.Subject == proven.Subject && stored.Attribute == proven.Attribute &&
		stored.Value == proven.Value && stored.Channel == proven.Channel
}

// proofActor is the actor a verified or refused recording names: the user, who completes the proof. An agent's
// owner completes it without an account here, and the agent itself takes no action, so none is named for it.
func (s *attributeVerificationService) proofActor(category providers.EntityCategory,
	pin providers.AttributeVerificationPin) string {
	if category == providers.EntityCategoryAgent {
		return ""
	}
	return pin.Subject
}

// refusedSubjectCategory is the category of the subject a refused record names: the entity's, or for an entity no
// longer there, the one its pin carries. A pin made before pins carried it is a user's: no other entity was
// verified then.
func (s *attributeVerificationService) refusedSubjectCategory(category providers.EntityCategory,
	pin providers.AttributeVerificationPin) providers.EntityCategory {
	if category != "" {
		return category
	}
	if pin.SubjectCategory != "" {
		return pin.SubjectCategory
	}
	return providers.EntityCategoryUser
}

// publishEvent publishes an attribute verification event about the pinned contact, naming the actor.
// It names the attribute, never its value. The subject is an agent when the category is an agent's, and a
// user otherwise.
func (s *attributeVerificationService) publishEvent(ctx context.Context, eventType providers.EventType,
	category providers.EntityCategory, pin providers.AttributeVerificationPin, actor, status string) {
	if s.observability == nil || !s.observability.IsEnabled() {
		return
	}

	subjectType := event.PrincipalType(string(category))
	evt := event.NewEvent(syscontext.GetTraceID(ctx), string(eventType), event.ComponentAttributeVerification).
		WithStatus(status).
		WithData(event.DataKey.Subject, pin.Subject).
		WithData(event.DataKey.SubjectType, subjectType).
		WithData(event.DataKey.Attribute, pin.Attribute)
	if actor != "" {
		evt = evt.WithData(event.DataKey.ActorSub, actor)
	}
	s.observability.PublishEvent(ctx, evt)
}

// serverError logs an attribute verification server failure and returns the server error.
func (s *attributeVerificationService) serverError(ctx context.Context, message, entityID string,
	err error) *tidcommon.ServiceError {
	s.logger.Error(ctx, message, log.MaskedString(log.LoggerKeyEntityID, entityID), log.Error(err))
	return &tidcommon.InternalServerError
}
