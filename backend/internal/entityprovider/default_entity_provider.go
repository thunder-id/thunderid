// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package entityprovider implements the gateway-to-directory boundary for entity operations.
package entityprovider

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/thunder-id/thunderid/internal/entity"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// defaultEntityProvider is the flow-facing boundary to the entity service. It reads with the system's
// authority and authorizes the caller's writes, which run as the caller.
type defaultEntityProvider struct {
	entitySvc entity.EntityServiceInterface
	authzSvc  sysauthz.SystemAuthorizationServiceInterface
}

// newDefaultEntityProvider creates a new default entity provider.
func newDefaultEntityProvider(
	entitySvc entity.EntityServiceInterface,
	authzSvc sysauthz.SystemAuthorizationServiceInterface,
) EntityProviderInterface {
	return &defaultEntityProvider{
		entitySvc: entitySvc,
		authzSvc:  authzSvc,
	}
}

// IdentifyEntity resolves an entity ID from indexed attribute filters.
func (p *defaultEntityProvider) IdentifyEntity(
	ctx context.Context,
	filters map[string]interface{},
) (*string, *EntityProviderError) {
	ctx = security.WithRuntimeContext(ctx)
	entityID, err := p.entitySvc.IdentifyEntity(ctx, filters)
	if err != nil {
		return nil, mapEntityError(err)
	}
	return entityID, nil
}

// SearchEntities searches for all entities matching the given filters.
// OUHandle is not resolved here — callers that need it (e.g. disambiguation flows)
// resolve it on demand via the OU service.
func (p *defaultEntityProvider) SearchEntities(
	ctx context.Context,
	filters map[string]interface{},
) ([]*providers.Entity, *EntityProviderError) {
	ctx = security.WithRuntimeContext(ctx)
	entities, err := p.entitySvc.SearchEntities(ctx, filters)
	if err != nil {
		return nil, mapEntityError(err)
	}
	result := make([]*providers.Entity, 0, len(entities))
	for i := range entities {
		result = append(result, toProviderEntity(&entities[i]))
	}
	return result, nil
}

// GetLinkedEntities returns the entities linked to a subject at a connection, with OUHandle set.
func (p *defaultEntityProvider) GetLinkedEntities(
	ctx context.Context,
	idpID, sub string,
) ([]*providers.Entity, *EntityProviderError) {
	ctx = security.WithRuntimeContext(ctx)
	entities, err := p.entitySvc.GetLinkedEntities(ctx, idpID, sub)
	if err != nil {
		return nil, mapEntityError(err)
	}
	result := make([]*providers.Entity, 0, len(entities))
	for i := range entities {
		result = append(result, toProviderEntity(&entities[i]))
	}
	return result, nil
}

// GetEntity retrieves an entity by ID.
func (p *defaultEntityProvider) GetEntity(
<<<<<<< HEAD
	ctx context.Context, entityID string,
=======
	ctx context.Context,
	entityID string,
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
) (*providers.Entity, *EntityProviderError) {
	ctx = security.WithRuntimeContext(ctx)
	result, err := p.entitySvc.GetEntity(ctx, entityID)
	if err != nil {
		return nil, mapEntityError(err)
	}
	return toProviderEntity(result), nil
}

<<<<<<< HEAD
// GetEntityProfile retrieves an entity's profile by ID, without reading its runtime state.
func (p *defaultEntityProvider) GetEntityProfile(
	ctx context.Context, entityID string,
) (*providers.Entity, *EntityProviderError) {
	ctx = security.WithRuntimeContext(ctx)
	result, err := p.entitySvc.GetEntityProfile(ctx, entityID)
=======
// CreateEntity creates a new entity.
func (p *defaultEntityProvider) CreateEntity(
	ctx context.Context,
	e *providers.Entity, systemCredentials json.RawMessage,
) (*providers.Entity, *EntityProviderError) {
	if e == nil {
		return nil, NewEntityProviderError(ErrorCodeInvalidRequestFormat, "Invalid request",
			"Entity cannot be nil")
	}
	ctx = security.WithRuntimeContext(ctx)
	svcEntity := toServiceEntity(e)
	result, err := p.entitySvc.CreateEntity(ctx, svcEntity, systemCredentials)
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	if err != nil {
		return nil, mapEntityError(err)
	}
	return toProviderEntity(result), nil
}

<<<<<<< HEAD
=======
// UpdateEntity updates an existing entity.
func (p *defaultEntityProvider) UpdateEntity(
	ctx context.Context,
	entityID string, e *providers.Entity,
) (*providers.Entity, *EntityProviderError) {
	if e == nil {
		return nil, NewEntityProviderError(ErrorCodeInvalidRequestFormat, "Invalid request",
			"Entity cannot be nil")
	}
	ctx = security.WithRuntimeContext(ctx)
	svcEntity := toServiceEntity(e)
	result, err := p.entitySvc.UpdateEntity(ctx, entityID, svcEntity)
	if err != nil {
		return nil, mapEntityError(err)
	}
	return toProviderEntity(result), nil
}

// DeleteEntity deletes an entity by ID.
func (p *defaultEntityProvider) DeleteEntity(
	ctx context.Context,
	entityID string,
) *EntityProviderError {
	ctx = security.WithRuntimeContext(ctx)
	err := p.entitySvc.DeleteEntity(ctx, entityID)
	if err != nil {
		if errors.Is(err, entity.ErrEntityNotFound) {
			return nil
		}
		return mapEntityError(err)
	}
	return nil
}

>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
// UpdateCredentials updates schema-defined credentials for an entity.
func (p *defaultEntityProvider) UpdateCredentials(
	ctx context.Context,
	entityID string, credentials json.RawMessage,
) *EntityProviderError {
<<<<<<< HEAD
	if authErr := p.authorizeWrite(ctx, entityID); authErr != nil {
		return authErr
	}
	if authErr := p.requireEntityCoverage(ctx, entityID); authErr != nil {
		return authErr
	}
=======
	ctx = security.WithRuntimeContext(ctx)
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	err := p.entitySvc.UpdateCredentials(ctx, entityID, credentials)
	if err != nil {
		return mapEntityError(err)
	}
	return nil
}

// UpdateAttributes updates schema-defined attributes for an entity.
func (p *defaultEntityProvider) UpdateAttributes(
	ctx context.Context,
	entityID string, attributes json.RawMessage,
) *EntityProviderError {
<<<<<<< HEAD
	if authErr := p.authorizeWrite(ctx, entityID); authErr != nil {
		return authErr
	}
	if authErr := p.requireEntityCoverage(ctx, entityID); authErr != nil {
		return authErr
	}
=======
	ctx = security.WithRuntimeContext(ctx)
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	err := p.entitySvc.UpdateAttributes(ctx, entityID, attributes)
	if err != nil {
		return mapEntityError(err)
	}
	return nil
}

<<<<<<< HEAD
=======
// SyncFederatedEntity writes what a federated sign-in syncs to a returning entity, and returns the
// attributes written.
func (p *defaultEntityProvider) SyncFederatedEntity(
	ctx context.Context,
	entityID string, sync providers.FederatedEntitySync,
) (map[string]interface{}, *EntityProviderError) {
	ctx = security.WithRuntimeContext(ctx)
	written, err := p.entitySvc.SyncFederatedEntity(ctx, entityID, sync)
	if err != nil {
		return nil, mapEntityError(err)
	}
	return written, nil
}

>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
// UpdateSystemAttributes updates system-managed attributes for an entity.
func (p *defaultEntityProvider) UpdateSystemAttributes(
	ctx context.Context,
	entityID string, attributes json.RawMessage,
) *EntityProviderError {
	ctx = security.WithRuntimeContext(ctx)
	err := p.entitySvc.UpdateSystemAttributes(ctx, entityID, attributes)
	if err != nil {
		return mapEntityError(err)
	}
	return nil
}

// UpdateSystemCredentials updates system-managed credentials for an entity.
// Uses merge behavior — existing credential types not in the update are preserved.
func (p *defaultEntityProvider) UpdateSystemCredentials(
	ctx context.Context,
	entityID string, credentials json.RawMessage,
) *EntityProviderError {
	ctx = security.WithRuntimeContext(ctx)
	err := p.entitySvc.UpdateSystemCredentials(ctx, entityID, credentials)
	if err != nil {
		return mapEntityError(err)
	}
	return nil
}

// GetTransitiveEntityGroups retrieves all groups an entity belongs to, including inherited groups.
func (p *defaultEntityProvider) GetTransitiveEntityGroups(
<<<<<<< HEAD
	ctx context.Context, entityID string,
=======
	ctx context.Context,
	entityID string,
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
) ([]providers.EntityGroup, *EntityProviderError) {
	ctx = security.WithRuntimeContext(ctx)
	groups, err := p.entitySvc.GetTransitiveEntityGroups(ctx, entityID)
	if err != nil {
		return nil, mapEntityError(err)
	}

	result := make([]providers.EntityGroup, len(groups))
	copy(result, groups)
	return result, nil
}

// GetTransitiveGroupAncestors resolves the ancestor chain of a single group.
func (p *defaultEntityProvider) GetTransitiveGroupAncestors(
<<<<<<< HEAD
	ctx context.Context, groupID string,
=======
	ctx context.Context,
	groupID string,
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
) ([]string, *EntityProviderError) {
	ctx = security.WithRuntimeContext(ctx)
	ancestors, err := p.entitySvc.GetTransitiveGroupAncestors(ctx, groupID)
	if err != nil {
		return nil, mapEntityError(err)
	}
	return ancestors, nil
}

// ValidateEntityIDs validates that the given entity IDs exist.
func (p *defaultEntityProvider) ValidateEntityIDs(
	ctx context.Context,
	entityIDs []string,
) ([]string, *EntityProviderError) {
	ctx = security.WithRuntimeContext(ctx)
	invalidIDs, err := p.entitySvc.ValidateEntityIDs(ctx, entityIDs)
	if err != nil {
		return nil, mapEntityError(err)
	}
	return invalidIDs, nil
}

// GetEntitiesByIDs retrieves multiple entities by their IDs.
func (p *defaultEntityProvider) GetEntitiesByIDs(
	ctx context.Context,
	entityIDs []string,
) ([]providers.Entity, *EntityProviderError) {
	ctx = security.WithRuntimeContext(ctx)
	entities, err := p.entitySvc.GetEntitiesByIDs(ctx, entityIDs)
	if err != nil {
		return nil, mapEntityError(err)
	}

	result := make([]providers.Entity, len(entities))
	for i := range entities {
		result[i] = *toProviderEntity(&entities[i])
	}
	return result, nil
}

// GetEntityListCount returns the total number of entities in the given category.
func (p *defaultEntityProvider) GetEntityListCount(
	ctx context.Context,
	category providers.EntityCategory, filters map[string]interface{},
) (int, *EntityProviderError) {
	ctx = security.WithRuntimeContext(ctx)
	count, err := p.entitySvc.GetEntityListCount(ctx, category, filters)
	if err != nil {
		return 0, mapEntityError(err)
	}
	return count, nil
}

// GetEntityList returns a page of entities in the given category.
func (p *defaultEntityProvider) GetEntityList(
	ctx context.Context,
	category providers.EntityCategory, limit, offset int, filters map[string]interface{},
) ([]providers.Entity, *EntityProviderError) {
	ctx = security.WithRuntimeContext(ctx)
	entities, err := p.entitySvc.GetEntityList(ctx, category, limit, offset, filters)
	if err != nil {
		return nil, mapEntityError(err)
	}
	result := make([]providers.Entity, len(entities))
	for i := range entities {
		result[i] = *toProviderEntity(&entities[i])
	}
	return result, nil
}

// writeChecks names, for each entity category, the action that changes an entity of it and the resource type the
// action is checked on.
var writeChecks = map[providers.EntityCategory]struct {
	action       security.Action
	resourceType security.ResourceType
}{
	providers.EntityCategoryUser:  {security.ActionUpdateUser, security.ResourceTypeUser},
	providers.EntityCategoryAgent: {security.ActionUpdateAgent, security.ResourceTypeAgent},
	providers.EntityCategoryApp:   {security.ActionUpdateApplication, security.ResourceTypeApplication},
}

// authorizeWrite reads the entity with the system's authority and checks the caller may change it in its
// organization unit.
func (p *defaultEntityProvider) authorizeWrite(ctx context.Context, entityID string) *EntityProviderError {
	target, err := p.entitySvc.GetEntityProfile(security.WithRuntimeContext(ctx), entityID)
	if err != nil {
		return mapEntityError(err)
	}
	check, governed := writeChecks[target.Category]
	if !governed {
		return NewEntityProviderError(ErrorCodeUnauthorized, "Unauthorized",
			"No permission governs writes to this entity category")
	}
	allowed, svcErr := p.authzSvc.IsActionAllowed(ctx, check.action, &sysauthz.ActionContext{
		OUID: target.OUID, ResourceType: check.resourceType, ResourceID: entityID,
	})
	if svcErr != nil {
		return NewEntityProviderError(ErrorCodeSystemError, "System error", svcErr.Error.DefaultValue)
	}
	if !allowed {
		return NewEntityProviderError(ErrorCodeUnauthorized, "Unauthorized",
			"The caller is not permitted to change this entity")
	}
	return nil
}

func (p *defaultEntityProvider) requireEntityCoverage(ctx context.Context, entityID string) *EntityProviderError {
	if security.IsRuntimeContext(ctx) {
		return nil
	}
	svcErr := p.authzSvc.CanControlEntity(ctx, entityID)
	if svcErr != nil {
		if svcErr.Code == sysauthz.ErrorGrantNotPermitted.Code {
			return NewEntityProviderError(ErrorCodeUnauthorized, "Unauthorized",
				"The caller is not permitted to change this entity")
		}
		return NewEntityProviderError(ErrorCodeSystemError, "System error", svcErr.Error.DefaultValue)
	}
	return nil
}

// toProviderEntity converts an entity service Entity to a provider Entity.
func toProviderEntity(e *providers.Entity) *providers.Entity {
	if e == nil {
		return nil
	}
	return &providers.Entity{
		ID:               e.ID,
		Category:         e.Category,
		Type:             e.Type,
		State:            e.State,
		OUID:             e.OUID,
		OUHandle:         e.OUHandle,
		Attributes:       e.Attributes,
		SystemAttributes: e.SystemAttributes,
		IsReadOnly:       e.IsReadOnly,
	}
}

// mapEntityError converts an entity service error into an EntityProviderError,
// preserving the underlying error code semantics where possible.
func mapEntityError(err error) *EntityProviderError {
	switch {
	case errors.Is(err, entity.ErrEntityNotFound):
		return NewEntityProviderError(ErrorCodeEntityNotFound, "Entity not found", err.Error())
	case errors.Is(err, entity.ErrAmbiguousEntity):
		return NewEntityProviderError(ErrorCodeAmbiguousEntity, "Ambiguous entity", err.Error())
	case errors.Is(err, entity.ErrAttributeConflict):
		return NewEntityProviderError(ErrorCodeAttributeConflict, "Attribute conflict", err.Error())
	case errors.Is(err, entity.ErrSchemaValidationFailed):
		return NewEntityProviderError(ErrorCodeSchemaValidationFailed, "Schema validation failed", err.Error())
	case errors.Is(err, entity.ErrInvalidCredential):
		return NewEntityProviderError(ErrorCodeInvalidRequestFormat, "Invalid credential", err.Error())
	case errors.Is(err, entity.ErrBadAttributesInRequest):
		return NewEntityProviderError(ErrorCodeInvalidRequestFormat, "Invalid request", err.Error())
	default:
		return NewEntityProviderError(ErrorCodeSystemError, "System error", err.Error())
	}
}
