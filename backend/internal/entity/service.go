// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package entity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	"github.com/thunder-id/thunderid/internal/entitytype"
	entitytypemodel "github.com/thunder-id/thunderid/internal/entitytype/model"
	"github.com/thunder-id/thunderid/internal/identitygovernance"
	"github.com/thunder-id/thunderid/internal/ou"
	"github.com/thunder-id/thunderid/internal/sharing"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	syscontext "github.com/thunder-id/thunderid/internal/system/context"
	"github.com/thunder-id/thunderid/internal/system/cryptolib"
	dbutils "github.com/thunder-id/thunderid/internal/system/database/utils"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/managedresource"
	"github.com/thunder-id/thunderid/internal/system/observability/event"
	"github.com/thunder-id/thunderid/internal/system/security"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// EntityServiceInterface is the interface for managing entities.
type EntityServiceInterface interface {
	// Core CRUD
	CreateEntity(ctx context.Context, entity *providers.Entity,
		systemCredentials json.RawMessage, link *providers.LinkedAccount) (*providers.Entity, error)
	GetEntity(ctx context.Context, entityID string) (*providers.Entity, error)
	// GetEntityProfile reads an entity without its runtime state. State is empty.
	GetEntityProfile(ctx context.Context, entityID string) (*providers.Entity, error)
	GetCredentialsByType(ctx context.Context, entityID string,
		credType string) ([]StoredCredential, error)
	// GetHeldCredentialTypes returns the credentials the entity's type declares that the entity holds a
	// value for.
	GetHeldCredentialTypes(ctx context.Context, entityID string) ([]string, error)
	// GetDeclaredCredentialValues returns the value that attributes, as written to an entity, hold for
	// each credential the entity type declares. A credential with no value there is left out.
	GetDeclaredCredentialValues(ctx context.Context, category providers.EntityCategory, entityType string,
		attributes json.RawMessage) (map[string]string, error)
	// UpdateEntity fully updates an entity. An entity with no project ID keeps its stored project, unlike
	// UpdateOwnership, which treats an empty project ID as no project.
	UpdateEntity(ctx context.Context, entityID string, entity *providers.Entity) (*providers.Entity, error)
	DeleteEntity(ctx context.Context, entityID string) error

	// Partial updates
	UpdateAttributes(ctx context.Context, entityID string, attributes json.RawMessage) error
	// ValidateAttributes checks attribute updates as UpdateAttributes does, writing nothing.
	ValidateAttributes(ctx context.Context, entityID string, attributes json.RawMessage) error
	// CheckUniqueness returns the attribute of the entity whose value another entity already holds
	// when that value must be unique, or an empty string when none does. When an entity with the
	// entity's ID is stored, the values it already holds are not checked again.
	CheckUniqueness(ctx context.Context, entity providers.Entity) (string, error)
	UpdateSystemAttributes(ctx context.Context, entityID string, attrs json.RawMessage) error
	// UpdateOwnership moves an entity to another organization unit and project. An empty projectID
	// leaves the entity in no project.
	UpdateOwnership(ctx context.Context, entityID, ouID, projectID string) error

	// Credentials
	// ValidateCredentials checks schema-defined credential updates as UpdateCredentials does, writing nothing.
	ValidateCredentials(ctx context.Context, entityID string, plaintextUpdates json.RawMessage) error
	UpdateCredentials(ctx context.Context, entityID string,
		plaintextUpdates json.RawMessage) error
	UpdateSystemCredentials(ctx context.Context, entityID string,
		plaintextUpdates json.RawMessage) error
	// RemoveCredential removes the stored values of one declared credential and returns the credential
	// marker it wrote.
	RemoveCredential(ctx context.Context, entityID, credentialType string) (string, error)
	// SetValidUntil sets the reserved validUntil system attribute alone. Only the service that owns
	// the entity type calls it, today the agent service, after authorizing and validating the change.
	SetValidUntil(ctx context.Context, entityID string, validUntil string) error

	// Identification
	IdentifyEntity(ctx context.Context, filters map[string]interface{}) (*string, error)
	ResolveLinkedAccounts(ctx context.Context, idpID, sub string) ([]string, error)
	GetLinkedEntities(ctx context.Context, idpID, sub string) ([]providers.Entity, error)
	LinkAccount(ctx context.Context, entityID, idpID, sub string) error
	SearchEntities(ctx context.Context, filters map[string]interface{}) ([]providers.Entity, error)
	// EntityOUs returns the organization units an entity is in: its own first, then, when its category can be
	// shared, the ones it is shared into. found is false when the store holds no entity with that ID.
	EntityOUs(ctx context.Context, entityID string) (ouIDs []string, found bool, err error)

	// Lists (category-scoped)
	GetEntityListCount(ctx context.Context, category providers.EntityCategory,
		filters map[string]interface{}) (int, error)
	GetEntityList(ctx context.Context, category providers.EntityCategory,
		limit, offset int, filters map[string]interface{}) ([]providers.Entity, error)
	GetEntityListCountByOUIDs(ctx context.Context, category providers.EntityCategory,
		ouIDs []string, filters map[string]interface{}) (int, error)
	GetEntityListByOUIDs(ctx context.Context, category providers.EntityCategory,
		ouIDs []string, limit, offset int, filters map[string]interface{}) ([]providers.Entity, error)
	GetEntityListCountByProject(ctx context.Context, category providers.EntityCategory,
		projectID string, ouIDs []string) (int, error)
	GetEntityListByProject(ctx context.Context, category providers.EntityCategory,
		projectID string, ouIDs []string, limit, offset int) ([]providers.Entity, error)
	GetEntityListCountOutsideProjects(ctx context.Context, category providers.EntityCategory,
		filters map[string]interface{}) (int, error)
	GetEntityListOutsideProjects(ctx context.Context, category providers.EntityCategory,
		limit, offset int, filters map[string]interface{}) ([]providers.Entity, error)
	ProjectHasEntities(ctx context.Context, projectID string) (bool, error)
	// GetEntityPageInOU lists the entities of a category an organization unit owns, in the store's list
	// order, then the ones shared into it.
	GetEntityPageInOU(ctx context.Context, category providers.EntityCategory, ouID string,
		scope OUEntityScope, limit, offset int, filters map[string]interface{}) (*OUEntityPage, error)
	GetEntityListCountBySystemAttributes(ctx context.Context, category providers.EntityCategory,
		sysQuery SystemAttributeQuery) (int, error)
	GetEntityListBySystemAttributes(ctx context.Context, category providers.EntityCategory,
		sysQuery SystemAttributeQuery, limit, offset int) ([]providers.Entity, error)
	GetEntityListCountBySystemAttributesAndOUIDs(ctx context.Context, category providers.EntityCategory,
		sysQuery SystemAttributeQuery, ouIDs []string) (int, error)
	GetEntityListBySystemAttributesAndOUIDs(ctx context.Context, category providers.EntityCategory,
		sysQuery SystemAttributeQuery, ouIDs []string, limit, offset int) ([]providers.Entity, error)
	GetEntityListByType(ctx context.Context, category providers.EntityCategory, entityType string,
		limit int) ([]providers.Entity, error)

	// Bulk
	ValidateEntityIDs(ctx context.Context, entityIDs []string) ([]string, error)
	GetEntitiesByIDs(ctx context.Context, entityIDs []string) ([]providers.Entity, error)
	ValidateEntityIDsInOUs(ctx context.Context, entityIDs []string, ouIDs []string) ([]string, error)

	// Groups
	GetGroupCountForEntity(ctx context.Context, entityID string) (int, error)
	GetEntityGroups(ctx context.Context, entityID string, limit, offset int) ([]providers.EntityGroup, error)
	GetTransitiveEntityGroups(ctx context.Context, entityID string) ([]providers.EntityGroup, error)
	// GetTransitiveGroupAncestors resolves the ancestor chain of a single group.
	GetTransitiveGroupAncestors(ctx context.Context, groupID string) ([]string, error)

	// Authentication
	AuthenticateEntity(ctx context.Context, identifiers map[string]interface{},
		credentials map[string]interface{}) (*AuthenticateResult, string, error)
	AuthenticateEntityByID(ctx context.Context, entityID string,
		credentials map[string]interface{}) (*AuthenticateResult, string, error)

	// Declarative
	IsEntityDeclarative(ctx context.Context, entityID string) (bool, error)
	LoadDeclarativeResources(config DeclarativeLoaderConfig) error

	// Config
	LoadIndexedAttributes(attributes []string) error

	// GroupMembershipProvider registration
	SetGroupMembershipProvider(provider GroupMembershipProvider)

	// RegisterUniqueSystemAttributes names the system attributes that entities of a category hold unique.
	// It is called while the server starts, before any entity is written.
	RegisterUniqueSystemAttributes(category providers.EntityCategory, attributes []string)

	// Sharing registration
	// RegisterSharedCategory makes entities of a category shareable under the given sharing resource
	// type, so an organization unit's entity pages list the ones shared into it.
	RegisterSharedCategory(category providers.EntityCategory, resourceType sharing.ResourceType)
	// GetSharedResourceType returns the sharing resource type a category is shareable under, and
	// false when the category cannot be shared.
	GetSharedResourceType(category providers.EntityCategory) (sharing.ResourceType, bool)

	// Client secrets
	// RegisterClientSecretHolder names the service that decides whether the client secret of an entity of
	// the category may be regenerated.
	RegisterClientSecretHolder(category providers.EntityCategory, holder ClientSecretHolderInterface)
	// RegenerateClientSecret replaces the entity's client secret with a generated one, revoking what the
	// old one issued, and returns it.
	RegenerateClientSecret(ctx context.Context, category providers.EntityCategory, entityID string) (
		*ClientSecretRegeneration, *tidcommon.ServiceError)
	// RotateClientSecret runs write, which replaces the entity's client secret, between the flows that revoke
	// what the entity's OAuth client issued before it. A failure of the flow after the write is returned as
	// revocationErr, since the secret is stored by then.
	RotateClientSecret(ctx context.Context, entityID string, write func() *tidcommon.ServiceError) (
		svcErr, revocationErr *tidcommon.ServiceError)

	// Runtime state, used by the governance service.
	GetGovernedEntity(ctx context.Context, entityID string,
		seedMissing bool) (*identitygovernance.GovernedEntity, error)
	IncrementFailure(ctx context.Context, entityID string, method providers.AuthenticationMethod,
		now, windowStart time.Time) (identitygovernance.LockEntry, bool, error)
	FormLock(ctx context.Context, entityID string, method providers.AuthenticationMethod,
		observed identitygovernance.LockEntry, episode identitygovernance.LockEpisode, now time.Time) (bool, error)
	ClearAccessState(ctx context.Context, entityID string, methods []providers.AuthenticationMethod) error
	ClearAccessStateIfUnchanged(ctx context.Context, entityID string, method providers.AuthenticationMethod,
		revision int64) (bool, error)
	RecordLogin(ctx context.Context, entityID string, at, notBefore time.Time) error
	SetSuspension(ctx context.Context, entityID string, at time.Time, operatorNote string) (bool, error)
	SetOwnerSuspension(ctx context.Context, entityID string, at time.Time) (bool, error)
	ClearOwnerSuspension(ctx context.Context, entityID string) (bool, error)
	SetCascadeSuspension(ctx context.Context, entityID string, at time.Time) (bool, error)
	ClearCascadeSuspension(ctx context.Context, entityID string) (bool, error)
	ClearSuspension(ctx context.Context, entityID string, hold *identitygovernance.AccountHold,
		suspendedAt string) (bool, error)

	// Attribute verification
	// RecordAttributeVerification records the attribute as verified while the entity has the record's type
	// and the attribute's canonical value is the record's value.
	RecordAttributeVerification(ctx context.Context, record AttributeVerificationRecord) (bool, error)
}

// GroupMembershipProvider resolves group memberships for entities. Implemented by the group
// package's store and injected after group initialization to avoid a circular import.
// Covers both DB-backed and declarative (YAML) group memberships.
type GroupMembershipProvider interface {
	GetTransitiveGroupsForEntity(ctx context.Context, entityID string) ([]providers.EntityGroup, error)
	GetTransitiveAncestorGroups(ctx context.Context, groupID string) ([]string, error)
}

// entityService is the default implementation of EntityServiceInterface. The entity service trusts its
// caller; the flow-facing provider and the domain services are the boundaries.
type entityService struct {
	store                   entityStoreInterface
	runtimeStore            entityRuntimeStoreInterface
	hashService             cryptolib.HashServiceInterface
	entityTypeService       entitytype.EntityTypeServiceInterface
	ouService               ou.OrganizationUnitServiceInterface
	sharingService          sharing.SharingServiceInterface
	sharedTypes             map[providers.EntityCategory]sharing.ResourceType
	transactioner           providers.Transactioner
	observability           providers.ObservabilityProvider
	logger                  *log.Logger
	groupMembershipProvider GroupMembershipProvider
	// secretHolders decide, by entity category, whether a client secret may be regenerated.
	secretHolders map[providers.EntityCategory]ClientSecretHolderInterface
	// uniqueSystemAttributes are, by entity category, the system attributes held unique.
	uniqueSystemAttributes map[providers.EntityCategory][]string
	// systemFlows is nil where system flows are off.
	systemFlows systemFlowProvider
}

// usesEntityType reports whether entities of the given category route through the entity type
// infrastructure for attribute validation, credential extraction, and uniqueness checks.
func usesEntityType(category providers.EntityCategory) bool {
	return category == providers.EntityCategoryUser || category == providers.EntityCategoryAgent
}

// newEntityService creates a new entity service.
func newEntityService(
	store entityStoreInterface,
	runtimeStore entityRuntimeStoreInterface,
	hashService cryptolib.HashServiceInterface,
	entityTypeService entitytype.EntityTypeServiceInterface,
	ouService ou.OrganizationUnitServiceInterface,
	transactioner providers.Transactioner,
	sharingService sharing.SharingServiceInterface,
	observabilitySvc providers.ObservabilityProvider,
) EntityServiceInterface {
	return &entityService{
		store:                  store,
		runtimeStore:           runtimeStore,
		hashService:            hashService,
		entityTypeService:      entityTypeService,
		ouService:              ouService,
		sharingService:         sharingService,
		sharedTypes:            map[providers.EntityCategory]sharing.ResourceType{},
		secretHolders:          map[providers.EntityCategory]ClientSecretHolderInterface{},
		uniqueSystemAttributes: map[providers.EntityCategory][]string{},
		transactioner:          transactioner,
		observability:          observabilitySvc,
		logger:                 log.GetLogger().With(log.String(log.LoggerKeyComponentName, "EntityService")),
	}
}

// CreateEntity creates a new entity, linked to the identity provider subject link names when it is
// set. Links come only from link: any linkedIds in the entity's system attributes are dropped.
// Uses a transaction to ensure the entity row and its indexed identifiers are created atomically.
func (s *entityService) CreateEntity(ctx context.Context, entity *providers.Entity,
	systemCredentials json.RawMessage, link *providers.LinkedAccount) (*providers.Entity, error) {
	if entity == nil {
		return nil, ErrEntityNotFound
	}
	if link != nil && (link.IdpID == "" || link.Sub == "") {
		return nil, ErrBadAttributesInRequest
	}
	sysAttrs, err := s.withoutCreateProtectedAttributes(entity.SystemAttributes)
	if err != nil {
		return nil, err
	}
	if link != nil {
		if sysAttrs, err = withLinkedSubject(sysAttrs, link.IdpID, link.Sub); err != nil {
			return nil, err
		}
	}
	entity.SystemAttributes = sysAttrs

	idSupplied := entity.ID != ""
	if !idSupplied {
		id, err := sysutils.GenerateUUIDv7()
		if err != nil {
			return nil, fmt.Errorf("failed to generate entity ID: %w", err)
		}
		entity.ID = id
	}
	s.logger.Debug(ctx, "Creating entity", log.MaskedString("id", entity.ID))

	if err := s.validateIndexedValueLimit(entity.Attributes); err != nil {
		return nil, err
	}
	if err := s.validateIndexedValueLimit(entity.SystemAttributes); err != nil {
		return nil, err
	}

	if err := s.validateEntityType(ctx, entity.Category, entity.Type, entity.Attributes, false); err != nil {
		return nil, err
	}
	if _, err := s.checkUniqueness(ctx, *entity, noStoredEntity); err != nil {
		return nil, err
	}

	// Extract schema-defined credential fields from Attributes.
	schemaCredsJSON, err := s.extractAndHashSchemaCredentials(ctx, entity)
	if err != nil {
		return nil, fmt.Errorf("failed to extract schema credentials: %w", err)
	}

	// Hash plaintext system credentials.
	hashedSysCreds, err := s.hashPlaintextCredentials(systemCredentials)
	if err != nil {
		return nil, fmt.Errorf("failed to hash system credentials: %w", err)
	}

	if idSupplied {
		if err := s.checkIDNotDeclarative(ctx, entity.ID); err != nil {
			return nil, err
		}
	}

	entity.State = providers.EntityStateActive
	entity.RuntimeAttributes = nil
	var created providers.Entity
	err = s.transactioner.Transact(ctx, func(txCtx context.Context) error {
		if err := s.store.CreateEntity(txCtx, *entity, schemaCredsJSON, hashedSysCreds); err != nil {
			return err
		}

		result, err := s.store.GetEntity(txCtx, entity.ID)
		if err != nil {
			return err
		}
		created = result
		return nil
	})
	if err != nil {
		return nil, err
	}

	// The runtime row is in another database, so it is written after the entity commits. A failed
	// write is logged and the create stands: a missing row reads as the starting state.
	if err := s.runtimeStore.ResetRuntimeData(ctx, entity.ID, entity.State); err != nil {
		s.logger.Warn(ctx, "Failed to reset entity runtime data", log.MaskedString("id", entity.ID),
			log.Error(err))
	}

	created.State = entity.State
	created.RuntimeAttributes = json.RawMessage(`{}`)
	return &created, nil
}

// GetEntity retrieves an entity by ID.
func (s *entityService) GetEntity(ctx context.Context, entityID string) (*providers.Entity, error) {
	entity, err := s.store.GetEntity(ctx, entityID)
	if err != nil {
		return nil, err
	}
	entities := []providers.Entity{entity}
	if err := s.populateRuntime(ctx, entities); err != nil {
		return nil, err
	}
	return &entities[0], nil
}

// GetEntityProfile reads an entity without its runtime state. State is empty.
func (s *entityService) GetEntityProfile(ctx context.Context, entityID string) (*providers.Entity, error) {
	profile, err := s.store.GetEntity(ctx, entityID)
	if err != nil {
		return nil, err
	}
	profile.State = ""
	profile.RuntimeAttributes = nil
	return &profile, nil
}

// GetCredentialsByType retrieves the slice of credentials matching the given credential type.
func (s *entityService) GetCredentialsByType(
	ctx context.Context, entityID string, credType string,
) ([]StoredCredential, error) {
	result, err := s.store.GetEntityWithCredentials(ctx, entityID)
	if err != nil {
		return nil, err
	}
	return credentialsOfType(result, credType)
}

// credentialsOfType returns the stored credentials of credType in a read entity. A system credential of the
// type replaces a schema one.
func credentialsOfType(result *entityWithCredentials, credType string) ([]StoredCredential, error) {
	var creds []StoredCredential
	if len(result.SchemaCredentials) > 0 {
		var schemaMap map[string][]StoredCredential
		if err := json.Unmarshal(result.SchemaCredentials, &schemaMap); err != nil {
			return nil, fmt.Errorf("failed to unmarshal schema credentials: %w", err)
		}
		if v, ok := schemaMap[credType]; ok {
			creds = v
		}
	}
	if len(result.SystemCredentials) > 0 {
		var systemMap map[string][]StoredCredential
		if err := json.Unmarshal(result.SystemCredentials, &systemMap); err != nil {
			return nil, fmt.Errorf("failed to unmarshal system credentials: %w", err)
		}
		if v, ok := systemMap[credType]; ok {
			creds = v
		}
	}
	return creds, nil
}

// GetHeldCredentialTypes returns the credentials the entity's type declares that the entity holds a
// value for. A credential the type does not declare, such as a client secret or a passkey, is left
// out.
func (s *entityService) GetHeldCredentialTypes(ctx context.Context, entityID string) ([]string, error) {
	result, err := s.store.GetEntityWithCredentials(ctx, entityID)
	if err != nil {
		return nil, err
	}
	if result == nil || result.Entity == nil {
		return nil, ErrEntityNotFound
	}
	return s.heldCredentialTypes(ctx, result)
}

// heldCredentialTypes returns the credentials the type of a read entity declares that it holds a value for.
func (s *entityService) heldCredentialTypes(ctx context.Context, result *entityWithCredentials) ([]string, error) {
	declared, err := s.declaredCredentialTypes(ctx, result.Entity.Category, result.Entity.Type)
	if err != nil || len(declared) == 0 {
		return nil, err
	}

	held := map[string]bool{}
	for _, stored := range []json.RawMessage{result.SchemaCredentials, result.SystemCredentials} {
		if len(stored) == 0 {
			continue
		}
		var byType map[string][]StoredCredential
		if err = json.Unmarshal(stored, &byType); err != nil {
			return nil, fmt.Errorf("failed to unmarshal stored credentials: %w", err)
		}
		for credType, values := range byType {
			if len(values) > 0 {
				held[credType] = true
			}
		}
	}

	var types []string
	for _, credType := range declared {
		if held[credType] {
			types = append(types, credType)
		}
	}
	return types, nil
}

// GetDeclaredCredentialValues returns the value that attributes, as written to an entity, hold for
// each credential the entity type declares. A credential with no value there, or an empty one, is
// left out, as is any attribute the type does not declare as a credential.
func (s *entityService) GetDeclaredCredentialValues(ctx context.Context, category providers.EntityCategory,
	entityType string, attributes json.RawMessage) (map[string]string, error) {
	if len(attributes) == 0 {
		return map[string]string{}, nil
	}
	declared, err := s.declaredCredentialTypes(ctx, category, entityType)
	if err != nil {
		return nil, err
	}
	var attrsMap map[string]interface{}
	if err := json.Unmarshal(attributes, &attrsMap); err != nil {
		return nil, fmt.Errorf("failed to unmarshal entity attributes: %w", err)
	}
	return credentialValues(declared, attrsMap), nil
}

// UpdateEntity updates an entity. An entity with no project ID keeps its stored project.
// Uses a transaction to ensure the entity update and identifier re-sync are atomic.
// The entity's state is not written: lifecycle state lives in the runtime store.
func (s *entityService) UpdateEntity(
	ctx context.Context, entityID string, entity *providers.Entity,
) (*providers.Entity, error) {
	if entity == nil {
		return nil, ErrEntityNotFound
	}
	s.logger.Debug(ctx, "Updating entity", log.MaskedString("id", entityID))

	// Drop stale attributes no longer in the schema so they don't block the update.
	cleanedAttrs, err := s.stripUndeclaredAttributes(ctx, entity.Category, entity.Type, entity.Attributes)
	if err != nil {
		return nil, err
	}
	entity.Attributes = cleanedAttrs

	if err := s.validateIndexedValueLimit(entity.Attributes); err != nil {
		return nil, err
	}
	if err := s.validateIndexedValueLimit(entity.SystemAttributes); err != nil {
		return nil, err
	}

	if err := s.validateEntityType(ctx, entity.Category, entity.Type, entity.Attributes, true); err != nil {
		return nil, err
	}
	candidate := *entity
	candidate.ID = entityID
	unchanged, err := s.checkUniqueness(ctx, candidate, s.storedEntity(ctx, entityID))
	if err != nil {
		return nil, err
	}

	// Extract schema credentials from attributes.
	// These will be merged with existing credentials atomically.
	schemaCredsJSON, err := s.extractAndHashSchemaCredentials(ctx, entity)
	if err != nil {
		return nil, fmt.Errorf("failed to extract schema credentials: %w", err)
	}

	// The runtime row is in another database and the update never changes it, so it is read before
	// the transaction rather than while it holds the entity row.
	runtimeRecords, err := s.runtimeStore.GetRuntimeData(ctx, []string{entityID})
	if err != nil {
		return nil, err
	}

	verifiableAttributes, err := s.verifiableAttributesOf(ctx, entity.Category, entity.Type)
	if err != nil {
		return nil, err
	}

	var updated providers.Entity
	var cleared []clearedVerification
	err = s.transactioner.Transact(ctx, func(txCtx context.Context) error {
		entity.ID = entityID
		current, lockErr := s.store.LockEntity(txCtx, entityID)
		if lockErr != nil {
			return lockErr
		}
		if err := s.checkStillHeld(candidate, current, unchanged); err != nil {
			return err
		}

		preserved, prErr := s.mergeReservedAttributes(current.SystemAttributes, entity.SystemAttributes)
		if prErr != nil {
			return prErr
		}

		var invalidateErr error
		entity.SystemAttributes, cleared, invalidateErr = s.invalidateVerification(current, entity.Type,
			verifiableAttributes, entity.Attributes, preserved)
		if invalidateErr != nil {
			return invalidateErr
		}

		if err := s.store.UpdateEntity(txCtx, entity); err != nil {
			return err
		}

		// Merge extracted schema credentials with existing credentials.
		if len(schemaCredsJSON) > 0 {
			// Read from the store under the lock, so a cached copy cannot restore a removed credential.
			existing, getErr := s.store.LockEntityWithCredentials(txCtx, entityID)
			if getErr != nil {
				return getErr
			}

			mergedCreds := mergeCredentialJSON(existing.SchemaCredentials, schemaCredsJSON)
			if err := s.store.UpdateCredentials(txCtx, entityID, mergedCreds); err != nil {
				return err
			}
			if _, err := s.stampCredentialMarker(txCtx, entityID, entity.SystemAttributes); err != nil {
				return err
			}
		}

		result, err := s.store.GetEntity(txCtx, entityID)
		if err != nil {
			return err
		}
		updated = result
		return nil
	})
	if err != nil {
		return nil, err
	}

	s.publishClearedVerifications(ctx, entityID, cleared)

	entities := []providers.Entity{updated}
	applyRuntimeData(entities, runtimeRecords)
	return &entities[0], nil
}

// DeleteEntity deletes an entity, revoking what was issued to it as a subject and ending its sessions.
// Uses a transaction to ensure the entity row and its indexed identifiers are deleted atomically. A failure
// to revoke after the deletion is logged and the deletion reported as done, since the entity is gone and
// deleting again could not revoke anything more.
func (s *entityService) DeleteEntity(ctx context.Context, entityID string) error {
	s.logger.Debug(ctx, "Deleting entity", log.MaskedString("id", entityID))
	err := s.revokeAround(ctx, entityID, systemFlowEntityDeletePre, systemFlowRevocationPost, func() error {
		err := s.transactioner.Transact(ctx, func(txCtx context.Context) error {
			return s.store.DeleteEntity(txCtx, entityID)
		})
		if err != nil {
			return err
		}

		// Deleted after the entity commit, so a failed entity delete never loses its holds. A row left
		// behind is reset by a later create at the same id.
		if err := s.runtimeStore.DeleteRuntimeData(ctx, entityID); err != nil {
			s.logger.Warn(ctx, "Failed to delete entity runtime data", log.MaskedString("id", entityID),
				log.Error(err))
		}
		return nil
	})
	if errors.Is(err, ErrRevocationIncomplete) {
		s.logger.Error(ctx, "The entity was deleted, but revoking what was issued to it while it was deleted "+
			"failed; a token issued in that window can stay valid until it expires",
			log.MaskedString("id", entityID), log.Error(err))
		return nil
	}
	return err
}

// UpdateAttributes updates only the schema attributes of an entity.
// Any credential fields present in the attributes are extracted, hashed, and merged
// with the existing credentials atomically.
func (s *entityService) UpdateAttributes(ctx context.Context, entityID string, attributes json.RawMessage) error {
	s.logger.Debug(ctx, "Updating entity attributes", log.MaskedString("id", entityID))

	// Load entity to get its category and type for schema validation and credential extraction.
	existing, err := s.store.GetEntity(ctx, entityID)
	if err != nil {
		return err
	}

	attributes, unchanged, err := s.checkAttributeUpdate(ctx, entityID, existing, attributes)
	if err != nil {
		return err
	}

	// Extract and hash any schema-defined credential fields from the attributes.
	entityForExtraction := &providers.Entity{
		Category:   existing.Category,
		Type:       existing.Type,
		Attributes: attributes,
	}
	schemaCredsJSON, err := s.extractAndHashSchemaCredentials(ctx, entityForExtraction)
	if err != nil {
		return fmt.Errorf("failed to extract schema credentials: %w", err)
	}
	// entityForExtraction.Attributes has credential fields removed.
	cleanedAttrs := entityForExtraction.Attributes

	var cleared []clearedVerification
	typeUnchanged, err := s.transactOnLockedEntity(ctx, existing, func(txCtx context.Context,
		current providers.Entity, verifiableAttributes map[string]string) error {
		written := current
		written.Attributes = attributes
		if err := s.checkStillHeld(written, current, unchanged); err != nil {
			return err
		}
		var invalidated json.RawMessage
		var err error
		invalidated, cleared, err = s.invalidateVerification(current, current.Type, verifiableAttributes,
			cleanedAttrs, current.SystemAttributes)
		if err != nil {
			return err
		}

		if err := s.store.UpdateAttributes(txCtx, entityID, cleanedAttrs); err != nil {
			return err
		}

		if len(cleared) > 0 {
			if err := s.store.UpdateSystemAttributes(txCtx, entityID, invalidated); err != nil {
				return err
			}
		}

		// Merge extracted schema credentials with existing credentials.
		if len(schemaCredsJSON) > 0 {
			// Read from the store under the lock, so a cached copy cannot restore a removed credential.
			existingWithCreds, getErr := s.store.LockEntityWithCredentials(txCtx, entityID)
			if getErr != nil {
				return getErr
			}
			mergedCreds := mergeCredentialJSON(existingWithCreds.SchemaCredentials, schemaCredsJSON)
			if err := s.store.UpdateCredentials(txCtx, entityID, mergedCreds); err != nil {
				return err
			}
			// Stamped over the system attributes this transaction wrote, so a cleared verification is kept.
			_, err := s.stampCredentialMarker(txCtx, entityID, invalidated)
			return err
		}

		return nil
	})
	if err != nil {
		return err
	}

	// The attributes were validated against the type read before the lock.
	if !typeUnchanged {
		return ErrSchemaValidationFailed
	}

	s.publishClearedVerifications(ctx, entityID, cleared)
	return nil
}

// UpdateSystemAttributes updates the system-managed attributes of an entity.
func (s *entityService) UpdateSystemAttributes(ctx context.Context, entityID string,
	attrs json.RawMessage) error {
	s.logger.Debug(ctx, "Updating entity system attributes", log.MaskedString("id", entityID))
	if err := s.validateIndexedValueLimit(attrs); err != nil {
		return err
	}
	unchanged, err := s.checkSystemAttributeUniqueness(ctx, entityID, attrs)
	if err != nil {
		return err
	}
	var cleared []clearedVerification
	err = s.transactioner.Transact(ctx, func(txCtx context.Context) error {
		current, err := s.store.LockEntity(txCtx, entityID)
		if err != nil {
			return err
		}
		written := current
		written.SystemAttributes = attrs
		if err := s.checkStillHeld(written, current, unchanged); err != nil {
			return err
		}

		preserved, err := s.mergeReservedAttributes(current.SystemAttributes, attrs)
		if err != nil {
			return err
		}
		if current.Category == providers.EntityCategoryAgent {
			if preserved, cleared, err = s.invalidateOwnerVerification(current, preserved); err != nil {
				return err
			}
		}
		return s.store.UpdateSystemAttributes(txCtx, entityID, preserved)
	})
	if err != nil {
		return err
	}

	s.publishClearedVerifications(ctx, entityID, cleared)
	return nil
}

// UpdateOwnership moves an entity to another organization unit and project.
func (s *entityService) UpdateOwnership(ctx context.Context, entityID, ouID, projectID string) error {
	s.logger.Debug(ctx, "Updating entity ownership", log.MaskedString("id", entityID))
	return s.store.UpdateOwnership(ctx, entityID, ouID, projectID)
}

// SetValidUntil sets the entity's lifespan end, which every other system-attribute write carries
// forward as a reserved key.
func (s *entityService) SetValidUntil(ctx context.Context, entityID string, validUntil string) error {
	s.logger.Debug(ctx, "Setting entity lifespan", log.MaskedString("id", entityID))
	return s.transactioner.Transact(ctx, func(txCtx context.Context) error {
		return s.setReservedAttribute(txCtx, entityID, authnprovidercm.SystemAttrValidUntil, validUntil)
	})
}

// IdentifyEntity identifies an entity using the given filters. When a sign-in has fixed its organization unit, only
// users in it are considered, so a username another unit also uses still identifies one user.
func (s *entityService) IdentifyEntity(ctx context.Context,
	filters map[string]interface{}) (*string, error) {
	ouID := signInOU(ctx)
	if ouID == "" {
		id, err := s.store.IdentifyEntity(ctx, filters)
		if err != nil {
			return nil, err
		}
		return id, nil
	}

	// A search without filters lists every entity, which identifies none of them.
	if len(filters) == 0 {
		return nil, ErrEntityNotFound
	}
	entities, err := s.searchInOU(ctx, filters, ouID)
	if err != nil {
		return nil, err
	}
	if len(entities) > 1 {
		return nil, ErrAmbiguousEntity
	}
	return &entities[0].ID, nil
}

// EntityOUs returns the organization units an entity is in: its own first, then, when its category can be shared,
// the ones it is shared into. found is false when the store holds no entity with that ID.
func (s *entityService) EntityOUs(ctx context.Context, entityID string) ([]string, bool, error) {
	e, err := s.store.GetEntity(ctx, entityID)
	if errors.Is(err, ErrEntityNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	ouIDs := []string{e.OUID}
	if resourceType, ok := s.sharedTypes[e.Category]; ok {
		shared, svcErr := s.sharingService.ListResourceSharedOUIDs(ctx, resourceType, e.ID)
		if svcErr != nil {
			return nil, false, fmt.Errorf("failed to list the organization units the entity is shared into: %s",
				svcErr.Error.DefaultValue)
		}
		// The reach comes in no particular order, so it is sorted for a stable list.
		slices.Sort(shared)
		ouIDs = append(ouIDs, shared...)
	}
	return ouIDs, true, nil
}

// signInOU returns the organization unit a sign-in on the context has fixed, or "" when lookups run
// deployment-wide.
func signInOU(ctx context.Context) string {
	b, _ := authnprovidercm.SignInBoundaryFrom(ctx)
	return b.OUID
}

// searchInOU searches for the entities the filters match, leaving out entities not in the organization unit.
func (s *entityService) searchInOU(ctx context.Context, filters map[string]interface{},
	ouID string) ([]providers.Entity, error) {
	entities, err := s.store.SearchEntities(ctx, filters)
	if err != nil {
		return nil, err
	}
	inside, err := s.keepInOU(ctx, entities, ouID)
	if err != nil {
		return nil, err
	}
	if len(inside) == 0 {
		return nil, ErrEntityNotFound
	}
	return inside, nil
}

// keepInOU leaves out entities the organization unit neither owns nor, for a category that can be shared, is
// shared with.
func (s *entityService) keepInOU(ctx context.Context, entities []providers.Entity,
	ouID string) ([]providers.Entity, error) {
	inside := make([]providers.Entity, 0, len(entities))
	for _, e := range entities {
		if e.OUID != ouID {
			resourceType, shareable := s.sharedTypes[e.Category]
			if !shareable {
				continue
			}
			shared, svcErr := s.sharingService.IsVisible(ctx, resourceType, e.ID, ouID)
			if svcErr != nil {
				return nil, fmt.Errorf("failed to check whether the entity is shared into the organization unit: %s",
					svcErr.Error.DefaultValue)
			}
			if !shared {
				continue
			}
		}
		inside = append(inside, e)
	}
	return inside, nil
}

// ResolveLinkedAccounts returns the entities linked to an identity provider subject, leaving out entities not in the
// organization unit a sign-in has fixed. A subject no entity is linked to returns an empty list.
func (s *entityService) ResolveLinkedAccounts(ctx context.Context, idpID, sub string) ([]string, error) {
	if idpID == "" || sub == "" {
		return nil, ErrBadAttributesInRequest
	}
	entityIDs, err := s.store.ResolveLinkedAccounts(ctx, idpID, sub)
	ouID := signInOU(ctx)
	if err != nil || ouID == "" || len(entityIDs) == 0 {
		return entityIDs, err
	}
	entities, err := s.store.GetEntitiesByIDs(ctx, entityIDs)
	if err != nil {
		return nil, err
	}
	inside, err := s.keepInOU(ctx, entities, ouID)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(inside))
	for _, e := range inside {
		ids = append(ids, e.ID)
	}
	return ids, nil
}

// GetLinkedEntities returns the entities linked to an identity provider subject, with their OUHandle
// populated for disambiguation consumers.
func (s *entityService) GetLinkedEntities(ctx context.Context, idpID, sub string) ([]providers.Entity, error) {
	entityIDs, err := s.ResolveLinkedAccounts(ctx, idpID, sub)
	if err != nil {
		return nil, err
	}
	entities, err := s.store.GetEntitiesByIDs(ctx, entityIDs)
	if err != nil {
		return nil, err
	}
	s.populateOUHandles(ctx, entities)
	return entities, nil
}

// LinkAccount records that an entity authenticates as the given subject at the given connection.
// Other entities may hold the same subject.
func (s *entityService) LinkAccount(ctx context.Context, entityID, idpID, sub string) error {
	if entityID == "" || idpID == "" || sub == "" {
		return ErrBadAttributesInRequest
	}
	s.logger.Debug(ctx, "Linking account", log.MaskedString("id", entityID),
		log.String(log.LoggerKeyIDPID, idpID))

	return s.transactioner.Transact(ctx, func(txCtx context.Context) error {
		current, err := s.store.LockEntity(txCtx, entityID)
		if err != nil {
			return err
		}

		merged, err := withLinkedSubject(current.SystemAttributes, idpID, sub)
		if err != nil || merged == nil {
			return err
		}
		return s.store.UpdateSystemAttributes(txCtx, entityID, merged)
	})
}

// SearchEntities searches for all entities matching the provided filters, leaving out entities not in the
// organization unit a sign-in has fixed. The returned entities have their OUHandle populated for
// presentation/disambiguation consumers.
func (s *entityService) SearchEntities(ctx context.Context,
	filters map[string]interface{}) ([]providers.Entity, error) {
	var entities []providers.Entity
	var err error
	if ouID := signInOU(ctx); ouID != "" {
		entities, err = s.searchInOU(ctx, filters, ouID)
	} else {
		entities, err = s.store.SearchEntities(ctx, filters)
	}
	if err != nil {
		return nil, err
	}
	if err := s.populateRuntime(ctx, entities); err != nil {
		return nil, err
	}
	s.populateOUHandles(ctx, entities)
	return entities, nil
}

// GetEntityListCount retrieves the total count of entities by category.
func (s *entityService) GetEntityListCount(ctx context.Context, category providers.EntityCategory,
	filters map[string]interface{}) (int, error) {
	return s.store.GetEntityListCount(ctx, string(category), filters)
}

// GetEntityList retrieves a list of entities by category.
func (s *entityService) GetEntityList(ctx context.Context, category providers.EntityCategory,
	limit, offset int, filters map[string]interface{}) ([]providers.Entity, error) {
	entities, err := s.store.GetEntityList(ctx, string(category), limit, offset, filters)
	if err != nil {
		return nil, err
	}
	if err := s.populateRuntime(ctx, entities); err != nil {
		return nil, err
	}
	return entities, nil
}

// GetEntityListCountByOUIDs retrieves the total count of entities scoped to OU IDs.
func (s *entityService) GetEntityListCountByOUIDs(ctx context.Context, category providers.EntityCategory,
	ouIDs []string, filters map[string]interface{}) (int, error) {
	return s.store.GetEntityListCountByOUIDs(ctx, string(category), ouIDs, filters)
}

// GetEntityListByOUIDs retrieves a list of entities scoped to OU IDs.
func (s *entityService) GetEntityListByOUIDs(ctx context.Context, category providers.EntityCategory,
	ouIDs []string, limit, offset int, filters map[string]interface{}) ([]providers.Entity, error) {
	entities, err := s.store.GetEntityListByOUIDs(ctx, string(category), ouIDs, limit, offset, filters)
	if err != nil {
		return nil, err
	}
	if err := s.populateRuntime(ctx, entities); err != nil {
		return nil, err
	}
	return entities, nil
}

// GetEntityListCountByProject retrieves the number of entities of a category in a project, narrowed to
// the given organization units when ouIDs is not nil.
func (s *entityService) GetEntityListCountByProject(ctx context.Context, category providers.EntityCategory,
	projectID string, ouIDs []string) (int, error) {
	return s.store.GetEntityListCountByProject(ctx, string(category), projectID, ouIDs)
}

// GetEntityListByProject retrieves a page of the entities of a category in a project, narrowed to
// the given organization units when ouIDs is not nil.
func (s *entityService) GetEntityListByProject(ctx context.Context, category providers.EntityCategory,
	projectID string, ouIDs []string, limit, offset int) ([]providers.Entity, error) {
	entities, err := s.store.GetEntityListByProject(ctx, string(category), projectID, ouIDs, limit, offset)
	if err != nil {
		return nil, err
	}
	if err := s.populateRuntime(ctx, entities); err != nil {
		return nil, err
	}
	return entities, nil
}

// GetEntityListCountOutsideProjects retrieves the number of entities of a category that belong to no
// project.
func (s *entityService) GetEntityListCountOutsideProjects(ctx context.Context, category providers.EntityCategory,
	filters map[string]interface{}) (int, error) {
	return s.store.GetEntityListCountOutsideProjects(ctx, string(category), filters)
}

// GetEntityListOutsideProjects retrieves a page of the entities of a category that belong to no
// project.
func (s *entityService) GetEntityListOutsideProjects(ctx context.Context, category providers.EntityCategory,
	limit, offset int, filters map[string]interface{}) ([]providers.Entity, error) {
	entities, err := s.store.GetEntityListOutsideProjects(ctx, string(category), limit, offset, filters)
	if err != nil {
		return nil, err
	}
	if err := s.populateRuntime(ctx, entities); err != nil {
		return nil, err
	}
	return entities, nil
}

// ProjectHasEntities reports whether any entity, of any category, is in a project.
func (s *entityService) ProjectHasEntities(ctx context.Context, projectID string) (bool, error) {
	return s.store.ProjectHasEntities(ctx, projectID)
}

// GetEntityPageInOU retrieves one page of the entities of a category an organization unit owns,
// followed by the ones shared into it, as the scope selects. Only the page's entities are read.
func (s *entityService) GetEntityPageInOU(ctx context.Context, category providers.EntityCategory, ouID string,
	scope OUEntityScope, limit, offset int, filters map[string]interface{}) (*OUEntityPage, error) {
	// A shared entity is matched on its own values and the sharee's overlays, which no filter reads
	// yet. Refusing keeps a page from listing shared entities a filter would have left out.
	if len(filters) > 0 && scope != OUEntityScopeOwned {
		return nil, errSharedEntityFilterUnsupported
	}
	ouIDs := []string{ouID}
	ownedCount := 0
	if scope != OUEntityScopeShared {
		count, err := s.store.GetEntityListCountByOUIDs(ctx, string(category), ouIDs, filters)
		if err != nil {
			return nil, err
		}
		ownedCount = count
	}

	var sharedIDs []string
	if scope != OUEntityScopeOwned {
		ids, err := s.sharedEntityIDs(ctx, category, ouID)
		if err != nil {
			return nil, err
		}
		sharedIDs = ids
	}

	owned, shared, err := sysutils.PaginateOwnedThenShared(
		ownedCount,
		func(limit, offset int) ([]providers.Entity, error) {
			return s.store.GetEntityListByOUIDs(ctx, string(category), ouIDs, limit, offset, filters)
		},
		sharedIDs,
		func(ids []string) ([]providers.Entity, error) {
			entities, err := s.store.GetEntitiesByIDs(ctx, ids)
			if err != nil {
				return nil, err
			}
			return slices.DeleteFunc(entities, func(e providers.Entity) bool {
				return e.Category != category
			}), nil
		},
		func(e providers.Entity) string { return e.ID },
		limit, offset,
	)
	if err != nil {
		return nil, err
	}

	page := slices.Concat(owned, shared)
	if err := s.populateRuntime(ctx, page); err != nil {
		return nil, err
	}
	return &OUEntityPage{
		Owned:        page[:len(owned)],
		Shared:       page[len(owned):],
		TotalResults: ownedCount + len(sharedIDs),
	}, nil
}

// sharedEntityIDs returns the entities of a category shared into an organization unit, sorted by ID.
// A category that cannot be shared, or an organization unit that does not exist, has none.
func (s *entityService) sharedEntityIDs(
	ctx context.Context, category providers.EntityCategory, ouID string,
) ([]string, error) {
	resourceType, ok := s.sharedTypes[category]
	if !ok {
		return nil, nil
	}
	ids, svcErr := s.sharingService.ListVisibleResourceIDs(ctx, resourceType, ouID)
	if svcErr != nil {
		if svcErr.Code == ou.ErrorOrganizationUnitNotFound.Code {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to list %s entities shared into organization unit: %s",
			category, svcErr.Error.DefaultValue)
	}
	return ids, nil
}

// GetEntityListCountBySystemAttributes retrieves the number of entities a system attribute query selects.
func (s *entityService) GetEntityListCountBySystemAttributes(ctx context.Context,
	category providers.EntityCategory, sysQuery SystemAttributeQuery) (int, error) {
	return s.store.GetEntityListCountBySystemAttributes(ctx, string(category), sysQuery)
}

// GetEntityListBySystemAttributes retrieves the entities a system attribute query selects.
func (s *entityService) GetEntityListBySystemAttributes(ctx context.Context,
	category providers.EntityCategory, sysQuery SystemAttributeQuery, limit, offset int) (
	[]providers.Entity, error) {
	entities, err := s.store.GetEntityListBySystemAttributes(ctx, string(category), sysQuery, limit, offset)
	if err != nil {
		return nil, err
	}
	if err := s.populateRuntime(ctx, entities); err != nil {
		return nil, err
	}
	return entities, nil
}

// GetEntityListCountBySystemAttributesAndOUIDs retrieves the number of entities a system attribute query
// selects within the given organization units.
func (s *entityService) GetEntityListCountBySystemAttributesAndOUIDs(ctx context.Context,
	category providers.EntityCategory, sysQuery SystemAttributeQuery, ouIDs []string) (int, error) {
	return s.store.GetEntityListCountBySystemAttributesAndOUIDs(ctx, string(category), sysQuery, ouIDs)
}

// GetEntityListBySystemAttributesAndOUIDs retrieves the entities a system attribute query selects within
// the given organization units.
func (s *entityService) GetEntityListBySystemAttributesAndOUIDs(ctx context.Context,
	category providers.EntityCategory, sysQuery SystemAttributeQuery, ouIDs []string, limit, offset int) (
	[]providers.Entity, error) {
	entities, err := s.store.GetEntityListBySystemAttributesAndOUIDs(
		ctx, string(category), sysQuery, ouIDs, limit, offset)
	if err != nil {
		return nil, err
	}
	if err := s.populateRuntime(ctx, entities); err != nil {
		return nil, err
	}
	return entities, nil
}

// GetEntityListByType retrieves up to limit entities of a category that are of the given type.
func (s *entityService) GetEntityListByType(ctx context.Context, category providers.EntityCategory,
	entityType string, limit int) ([]providers.Entity, error) {
	entities, err := s.store.GetEntityListByType(ctx, string(category), entityType, limit)
	if err != nil {
		return nil, err
	}
	if err := s.populateRuntime(ctx, entities); err != nil {
		return nil, err
	}
	return entities, nil
}

// ValidateEntityIDs checks if all provided entity IDs exist.
func (s *entityService) ValidateEntityIDs(ctx context.Context, entityIDs []string) ([]string, error) {
	return s.store.ValidateEntityIDs(ctx, entityIDs)
}

// GetEntitiesByIDs retrieves entities by a list of IDs.
func (s *entityService) GetEntitiesByIDs(ctx context.Context, entityIDs []string) ([]providers.Entity, error) {
	entities, err := s.store.GetEntitiesByIDs(ctx, entityIDs)
	if err != nil {
		return nil, err
	}
	if err := s.populateRuntime(ctx, entities); err != nil {
		return nil, err
	}
	return entities, nil
}

// ValidateEntityIDsInOUs checks which of the provided entity IDs belong to the given OU method.
func (s *entityService) ValidateEntityIDsInOUs(ctx context.Context,
	entityIDs []string, ouIDs []string) ([]string, error) {
	return s.store.ValidateEntityIDsInOUs(ctx, entityIDs, ouIDs)
}

// GetGroupCountForEntity retrieves the total count of groups an entity belongs to.
func (s *entityService) GetGroupCountForEntity(ctx context.Context, entityID string) (int, error) {
	return s.store.GetGroupCountForEntity(ctx, entityID)
}

// GetEntityGroups retrieves groups that an entity belongs to with pagination.
func (s *entityService) GetEntityGroups(ctx context.Context, entityID string,
	limit, offset int) ([]providers.EntityGroup, error) {
	return s.store.GetEntityGroups(ctx, entityID, limit, offset)
}

// SetGroupMembershipProvider registers the group store used to resolve all group memberships.
func (s *entityService) SetGroupMembershipProvider(provider GroupMembershipProvider) {
	s.groupMembershipProvider = provider
}

// RegisterSharedCategory makes entities of a category shareable under the given sharing resource type.
// It is called while the server starts, before any page is read.
func (s *entityService) RegisterSharedCategory(category providers.EntityCategory, resourceType sharing.ResourceType) {
	s.sharedTypes[category] = resourceType
}

// GetSharedResourceType returns the sharing resource type a category is shareable under.
func (s *entityService) GetSharedResourceType(category providers.EntityCategory) (sharing.ResourceType, bool) {
	resourceType, ok := s.sharedTypes[category]
	return resourceType, ok
}

// GetTransitiveEntityGroups retrieves all groups an entity belongs to, including nested group membership,
// leaving out groups the organization unit a sign-in has fixed does not own, since groups are never shared.
// Delegates the lookup to the group membership provider which covers both DB and declarative groups.
func (s *entityService) GetTransitiveEntityGroups(
	ctx context.Context, entityID string,
) ([]providers.EntityGroup, error) {
	if s.groupMembershipProvider == nil {
		return []providers.EntityGroup{}, nil
	}
	groups, err := s.groupMembershipProvider.GetTransitiveGroupsForEntity(ctx, entityID)
	ouID := signInOU(ctx)
	if err != nil || ouID == "" {
		return groups, err
	}
	inOU := make([]providers.EntityGroup, 0, len(groups))
	for _, group := range groups {
		if group.OUID == ouID {
			inOU = append(inOU, group)
		}
	}
	return inOU, nil
}

// GetTransitiveGroupAncestors resolves the ancestor chain of a single group.
func (s *entityService) GetTransitiveGroupAncestors(
	ctx context.Context, groupID string,
) ([]string, error) {
	if s.groupMembershipProvider == nil {
		return []string{}, nil
	}
	return s.groupMembershipProvider.GetTransitiveAncestorGroups(ctx, groupID)
}

// AuthenticateEntity authenticates an entity by combining identify and verify operations.
// Identifiers are used to find the entity, and credentials are verified against stored credentials.
func (s *entityService) AuthenticateEntity(
	ctx context.Context,
	identifiers map[string]interface{},
	credentials map[string]interface{},
) (*AuthenticateResult, string, error) {
	if len(identifiers) == 0 {
		return nil, "", ErrEntityNotFound
	}
	if len(credentials) == 0 {
		return nil, "", ErrAuthenticationFailed
	}

	entityID, err := s.IdentifyEntity(ctx, identifiers)
	if err != nil {
		return nil, "", err
	}

	return s.AuthenticateEntityByID(ctx, *entityID, credentials)
}

// AuthenticateEntityByID authenticates an entity using its known primary key and the
// provided credentials. This skips the identification step, which is useful when the
// entity ID has already been resolved (e.g., after user disambiguation). On a credential that
// was compared and did not match, it also returns the ID of the entity the credential belongs to.
func (s *entityService) AuthenticateEntityByID(
	ctx context.Context,
	entityID string,
	credentials map[string]interface{},
) (*AuthenticateResult, string, error) {
	if entityID == "" {
		return nil, "", ErrEntityNotFound
	}
	if len(credentials) == 0 {
		return nil, "", ErrAuthenticationFailed
	}

	result, err := s.store.GetEntityWithCredentials(ctx, entityID)
	if err != nil {
		return nil, "", err
	}

	mismatched, err := s.verifyCredentials(ctx, credentials, result.SchemaCredentials, result.SystemCredentials)
	if err != nil {
		if !mismatched {
			return nil, "", err
		}
		return nil, result.Entity.ID, err
	}

	return &AuthenticateResult{
		EntityID:       result.Entity.ID,
		EntityCategory: result.Entity.Category,
		EntityType:     result.Entity.Type,
		OUID:           result.Entity.OUID,
	}, "", nil
}

// verifyCredentials verifies provided credentials from both schema and system credentials.
// The first return reports a credential that matched no stored candidate.
func (s *entityService) verifyCredentials(ctx context.Context, credentials map[string]interface{},
	schemaCredsJSON, systemCredsJSON json.RawMessage) (bool, error) {
	// Merge both credential columns for verification.
	storedCreds := make(map[string][]StoredCredential)
	if len(schemaCredsJSON) > 0 {
		var schemaCreds map[string][]StoredCredential
		if err := json.Unmarshal(schemaCredsJSON, &schemaCreds); err != nil {
			return false, fmt.Errorf("failed to unmarshal schema credentials: %w", err)
		}
		for k, v := range schemaCreds {
			storedCreds[k] = v
		}
	}
	if len(systemCredsJSON) > 0 {
		var sysCreds map[string][]StoredCredential
		if err := json.Unmarshal(systemCredsJSON, &sysCreds); err != nil {
			return false, fmt.Errorf("failed to unmarshal system credentials: %w", err)
		}
		for k, v := range sysCreds {
			storedCreds[k] = v
		}
	}

	if len(storedCreds) == 0 {
		return false, ErrAuthenticationFailed
	}

	// Filter to credentials that have stored entries.
	credentialsToVerify := make(map[string]string)
	for credType, credValueInterface := range credentials {
		if _, exists := storedCreds[credType]; !exists {
			continue
		}
		credValue, ok := credValueInterface.(string)
		if !ok || credValue == "" {
			continue
		}
		credentialsToVerify[credType] = credValue
	}

	if len(credentialsToVerify) == 0 {
		return false, ErrAuthenticationFailed
	}

	// Verify each credential against stored values, in a fixed order. A mismatch decides over an
	// indeterminate result.
	indeterminateFailure := false
	for _, credType := range slices.Sorted(maps.Keys(credentialsToVerify)) {
		verified, indeterminate := s.verifyOneCredential(ctx, credType, credentialsToVerify[credType],
			storedCreds[credType])
		if verified {
			continue
		}
		if indeterminate {
			indeterminateFailure = true
			continue
		}
		return true, ErrAuthenticationFailed
	}

	if indeterminateFailure {
		return false, ErrAuthenticationFailed
	}
	return false, nil
}

// verifyOneCredential compares one supplied value against every stored candidate of its type. It
// reports whether one matched, and whether any candidate could not be evaluated.
func (s *entityService) verifyOneCredential(ctx context.Context, credType, credValue string,
	credList []StoredCredential) (bool, bool) {
	indeterminate := false
	for _, stored := range credList {
		ref := cryptolib.Credential{
			Algorithm:  stored.StorageAlgo,
			Hash:       stored.Value,
			Parameters: stored.StorageAlgoParams,
		}
		ok, verifyErr := s.hashService.Verify([]byte(credValue), ref)
		if verifyErr != nil {
			s.logger.Debug(ctx, "Credential verification error", log.String("credentialType", credType),
				log.Any("error", verifyErr))
			indeterminate = true
			continue
		}
		if ok {
			return true, false
		}
	}
	return false, indeterminate
}

// UpdateCredentials updates schema-defined credentials (e.g., password) by hashing new
// plaintext values and merging with existing stored credentials. Payload keys are
// restricted to fields declared as credentials in the entity's schema. An update that replaces a
// credential the entity holds revokes what was issued to it as a subject and ends its sessions, even with
// the value it holds, so a reset ends a session that was taken without the credential; one that sets a
// credential for the first time replaces nothing, so it revokes nothing. A managed import re-sends the
// credentials a control plane deployed on every apply, so there a value the entity already holds is not
// written, and an apply that changes nothing revokes nothing.
func (s *entityService) UpdateCredentials(ctx context.Context, entityID string,
	plaintextUpdates json.RawMessage) error {
	if len(plaintextUpdates) == 0 {
		return nil
	}
	if err := s.ValidateCredentials(ctx, entityID, plaintextUpdates); err != nil {
		return err
	}
	changes, replaces, err := s.credentialChanges(ctx, entityID, plaintextUpdates,
		managedresource.IsManagedImport(ctx))
	if err != nil || changes == nil {
		return err
	}
	if !replaces {
		return s.writeCredentials(ctx, entityID, changes)
	}
	return s.revokeAround(ctx, entityID, systemFlowCredentialUpdatePre, systemFlowCredentialUpdatePost,
		func() error { return s.writeCredentials(ctx, entityID, changes) })
}

// credentialChanges reports whether the update replaces a credential the entity holds. With dropHeldValues
// it first drops each value the entity already holds, and returns nil changes when nothing is left. A value
// that cannot be compared with the stored one counts as a change.
func (s *entityService) credentialChanges(ctx context.Context, entityID string, plaintextUpdates json.RawMessage,
	dropHeldValues bool) (json.RawMessage, bool, error) {
	var updates map[string]json.RawMessage
	if err := json.Unmarshal(plaintextUpdates, &updates); err != nil {
		return nil, false, fmt.Errorf("%w: failed to parse credentials", ErrInvalidCredential)
	}
	// One read serves both the credentials held and the values they are compared with.
	stored, err := s.store.GetEntityWithCredentials(ctx, entityID)
	if err != nil {
		return nil, false, err
	}
	if stored == nil || stored.Entity == nil {
		return nil, false, ErrEntityNotFound
	}
	held, err := s.heldCredentialTypes(ctx, stored)
	if err != nil {
		return nil, false, err
	}
	replaces := false
	for _, credType := range held {
		value, ok := updates[credType]
		if !ok {
			continue
		}
		if !dropHeldValues {
			replaces = true
			continue
		}
		unchanged, err := s.holdsCredentialValue(ctx, stored, credType, value)
		if err != nil {
			return nil, false, err
		}
		if unchanged {
			delete(updates, credType)
			continue
		}
		replaces = true
	}
	if len(updates) == 0 {
		return nil, false, nil
	}
	changes, err := json.Marshal(updates)
	if err != nil {
		return nil, false, fmt.Errorf("failed to marshal credential updates: %w", err)
	}
	return changes, replaces, nil
}

// holdsCredentialValue reports whether value, a plaintext credential of credType, matches one the entity
// holds.
func (s *entityService) holdsCredentialValue(ctx context.Context, result *entityWithCredentials, credType string,
	value json.RawMessage) (bool, error) {
	var plaintext string
	if err := json.Unmarshal(value, &plaintext); err != nil || plaintext == "" {
		return false, nil
	}
	stored, err := credentialsOfType(result, credType)
	if err != nil {
		return false, err
	}
	matched, _ := s.verifyOneCredential(ctx, credType, plaintext, stored)
	return matched, nil
}

// writeCredentials hashes the validated plaintext credentials and merges them into the stored ones.
func (s *entityService) writeCredentials(ctx context.Context, entityID string,
	plaintextUpdates json.RawMessage) error {
	// Hash new plaintext values.
	hashedUpdates, err := s.hashPlaintextCredentials(plaintextUpdates)
	if err != nil {
		return fmt.Errorf("failed to hash credential updates: %w", err)
	}

	var hashedMap map[string]interface{}
	if err := json.Unmarshal(hashedUpdates, &hashedMap); err != nil {
		return fmt.Errorf("failed to unmarshal hashed updates: %w", err)
	}

	// Fetch existing under the entity's lock, merge, and store, so a concurrent credential write is kept.
	return s.transactioner.Transact(ctx, func(txCtx context.Context) error {
		existingWithCreds, err := s.store.LockEntityWithCredentials(txCtx, entityID)
		if err != nil {
			return err
		}

		existingCreds := make(map[string]interface{})
		if len(existingWithCreds.SchemaCredentials) > 0 {
			if err := json.Unmarshal(existingWithCreds.SchemaCredentials, &existingCreds); err != nil {
				return fmt.Errorf("failed to unmarshal existing credentials: %w", err)
			}
		}

		// Merge: existing preserved, new/updated types replaced.
		for k, v := range hashedMap {
			existingCreds[k] = v
		}

		mergedJSON, err := json.Marshal(existingCreds)
		if err != nil {
			return fmt.Errorf("failed to marshal merged credentials: %w", err)
		}

		if err := s.store.UpdateCredentials(txCtx, entityID, mergedJSON); err != nil {
			return err
		}

		// Record the change so the refresh grant can reject tokens established before it. Every
		// password change lands here, and the marker shares this transaction with the write. The blob
		// is read under the entity's lock, since a cached copy could drop a concurrent link write.
		_, err = s.stampCredentialMarker(txCtx, entityID, existingWithCreds.Entity.SystemAttributes)
		return err
	})
}

// validateCredentialRemoval checks that the entity's type declares credentialType as a credential. A
// type that declares none, or an entity without a type, has nothing to remove.
func (s *entityService) validateCredentialRemoval(ctx context.Context, entityID, credentialType string) error {
	existing, err := s.store.GetEntity(ctx, entityID)
	if err != nil {
		return err
	}
	declared, err := s.declaredCredentialTypes(ctx, existing.Category, existing.Type)
	if err != nil {
		return err
	}
	if !slices.Contains(declared, credentialType) {
		return fmt.Errorf("%w: %q is not a declared credential", ErrInvalidCredential, credentialType)
	}
	return nil
}

// RemoveCredential removes the stored values of credentialType, keeping every other credential, so the
// removed value no longer authenticates. As a replaced credential does, it revokes what was issued to the entity
// before it and ends its sessions. A credential already absent is removed again without error. The
// credential marker is written with sub-second precision, so a later change in the same second still
// moves it; the refresh grant reads it to the second.
func (s *entityService) RemoveCredential(ctx context.Context, entityID, credentialType string) (string, error) {
	if err := s.validateCredentialRemoval(ctx, entityID, credentialType); err != nil {
		return "", err
	}

	var marker string
	err := s.revokeAround(ctx, entityID, systemFlowCredentialUpdatePre, systemFlowCredentialUpdatePost,
		func() error {
			var err error
			marker, err = s.removeCredential(ctx, entityID, credentialType)
			return err
		})
	if err != nil {
		return "", err
	}
	return marker, nil
}

// removeCredential deletes the stored values of credentialType and returns the credential marker it wrote. It
// reads the credentials under the entity's lock, so a concurrent credential write cannot restore the value, and
// takes the marker under that lock.
func (s *entityService) removeCredential(ctx context.Context, entityID, credentialType string) (string, error) {
	var marker string
	err := s.transactioner.Transact(ctx, func(txCtx context.Context) error {
		existing, err := s.store.LockEntityWithCredentials(txCtx, entityID)
		if err != nil {
			return err
		}

		creds := make(map[string]any)
		if len(existing.SchemaCredentials) > 0 {
			if err := json.Unmarshal(existing.SchemaCredentials, &creds); err != nil {
				return fmt.Errorf("failed to unmarshal existing credentials: %w", err)
			}
		}
		delete(creds, credentialType)

		remaining, err := json.Marshal(creds)
		if err != nil {
			return fmt.Errorf("failed to marshal remaining credentials: %w", err)
		}
		if err := s.store.UpdateCredentials(txCtx, entityID, remaining); err != nil {
			return err
		}
		marker, err = s.stampCredentialMarker(txCtx, entityID, existing.Entity.SystemAttributes)
		return err
	})
	if err != nil {
		return "", err
	}
	return marker, nil
}

// stampCredentialMarker writes a new credential marker over systemAttributes, the system attributes the entity
// holds under its lock, including any written earlier in the transaction, and returns it. The marker is always
// later than the stored one, so no write repeats the marker a reset recorded.
func (s *entityService) stampCredentialMarker(txCtx context.Context, entityID string,
	systemAttributes json.RawMessage) (string, error) {
	var attrs map[string]any
	if len(systemAttributes) > 0 {
		if err := json.Unmarshal(systemAttributes, &attrs); err != nil {
			return "", fmt.Errorf("failed to unmarshal system attributes: %w", err)
		}
	}
	now := time.Now().UTC()
	stored, _ := attrs[authnprovidercm.SystemAttrCredentialUpdatedAt].(string)
	if previous, err := time.Parse(time.RFC3339Nano, stored); err == nil && !now.After(previous) {
		now = previous.Add(time.Nanosecond)
	}
	marker := now.Format(time.RFC3339Nano)

	updated, err := withSystemAttribute(systemAttributes, authnprovidercm.SystemAttrCredentialUpdatedAt, marker)
	if err != nil {
		return "", err
	}
	if err := s.store.UpdateSystemAttributes(txCtx, entityID, updated); err != nil {
		return "", err
	}
	return marker, nil
}

// ValidateAttributes checks attribute updates the way UpdateAttributes does, without writing them.
func (s *entityService) ValidateAttributes(ctx context.Context, entityID string, attributes json.RawMessage) error {
	existing, err := s.store.GetEntity(ctx, entityID)
	if err != nil {
		return err
	}
	_, _, err = s.checkAttributeUpdate(ctx, entityID, existing, attributes)
	return err
}

// checkAttributeUpdate drops the attributes the entity's schema no longer declares, so they don't block the
// update, and checks the rest: indexed value limits, the schema and uniqueness, excluding the entity itself and
// requiring no credentials. It returns the attributes to write and the unique values the uniqueness check left
// out because the entity already held them.
func (s *entityService) checkAttributeUpdate(ctx context.Context, entityID string, existing providers.Entity,
	attributes json.RawMessage) (json.RawMessage, attributeValues, error) {
	attributes, err := s.stripUndeclaredAttributes(ctx, existing.Category, existing.Type, attributes)
	if err != nil {
		return nil, nil, err
	}
	if err := s.validateIndexedValueLimit(attributes); err != nil {
		return nil, nil, err
	}
	if err := s.validateEntityType(ctx, existing.Category, existing.Type, attributes, true); err != nil {
		return nil, nil, err
	}
	candidate := existing
	candidate.ID = entityID
	candidate.Attributes = attributes
	unchanged, err := s.checkUniqueness(ctx, candidate, storedAs(existing))
	if err != nil {
		return nil, nil, err
	}
	return attributes, unchanged, nil
}

// ValidateCredentials checks schema-defined credential updates the way UpdateCredentials does, without
// writing them: each value is non-empty, each key is a credential the entity's schema declares, and each
// value meets its schema definition.
func (s *entityService) ValidateCredentials(ctx context.Context, entityID string,
	plaintextUpdates json.RawMessage) error {
	var updates map[string]any
	if err := json.Unmarshal(plaintextUpdates, &updates); err != nil {
		return fmt.Errorf("%w: failed to parse credentials", ErrInvalidCredential)
	}

	for credType, credValue := range updates {
		switch v := credValue.(type) {
		case string:
			if strings.TrimSpace(v) == "" {
				return fmt.Errorf("%w: empty value for credential type %q", ErrInvalidCredential, credType)
			}
		case nil:
			return fmt.Errorf("%w: nil value for credential type %q", ErrInvalidCredential, credType)
		}
	}

	// Load entity to route schema by category/type and enforce the credential-field allowlist.
	existing, err := s.store.GetEntity(ctx, entityID)
	if err != nil {
		return err
	}
	if err := s.validateCredentialKeys(ctx, existing.Category, existing.Type, updates); err != nil {
		return err
	}
	return s.validateCredentialValues(ctx, existing.Category, existing.Type, plaintextUpdates)
}

// validateCredentialKeys rejects any payload key that isn't declared as a credential field
// in the entity's schema. Non-user categories are skipped until they get schema validation.
func (s *entityService) validateCredentialKeys(
	ctx context.Context, category providers.EntityCategory, entityType string, updates map[string]interface{},
) error {
	if !usesEntityType(category) || s.entityTypeService == nil {
		return nil
	}

	declared, err := s.declaredCredentialTypes(ctx, category, entityType)
	if err != nil {
		return err
	}
	for key := range updates {
		if !slices.Contains(declared, key) {
			return fmt.Errorf("%w: %q is not a declared credential", ErrInvalidCredential, key)
		}
	}
	return nil
}

// validateCredentialValues checks new credential values against their schema definitions, such as a
// password regex, the same way they are checked when the entity is created.
func (s *entityService) validateCredentialValues(
	ctx context.Context, category providers.EntityCategory, entityType string, credentials json.RawMessage,
) error {
	if !usesEntityType(category) || s.entityTypeService == nil {
		return nil
	}

	isValid, svcErr := s.entityTypeService.ValidateEntityValues(ctx, entitytype.TypeCategory(category),
		entityType, credentials)
	if svcErr != nil {
		if svcErr.Type == tidcommon.ServerErrorType {
			return fmt.Errorf("failed to validate credential values against schema: %s", svcErr.ErrorDescription)
		}
		return fmt.Errorf("%w: %s", ErrSchemaValidationFailed, svcErr.ErrorDescription)
	}
	if !isValid {
		return ErrSchemaValidationFailed
	}
	return nil
}

// stripUndeclaredAttributes drops top-level attribute keys not declared in the entity type's current
// schema, so a schema changed after an entity was created (attribute renamed or removed) does not
// block updates. Only used on update; create still rejects undeclared attributes.
func (s *entityService) stripUndeclaredAttributes(
	ctx context.Context, category providers.EntityCategory, entityType string, attributes json.RawMessage,
) (json.RawMessage, error) {
	if !usesEntityType(category) || s.entityTypeService == nil || len(attributes) == 0 {
		return attributes, nil
	}

	attrInfos, svcErr := s.entityTypeService.GetAttributes(ctx,
		entitytype.TypeCategory(category), entityType,
		entitytype.AttributeFilter{AllowCredential: true, AllowNonCredential: true})
	if svcErr != nil {
		return nil, fmt.Errorf("failed to get schema attributes: %s", svcErr.ErrorDescription)
	}
	// No declared attributes means an unconstrained schema, which Schema.Validate never rejects.
	if len(attrInfos) == 0 {
		return attributes, nil
	}

	declared := make(map[string]struct{}, len(attrInfos))
	for _, a := range attrInfos {
		declared[a.Attribute] = struct{}{}
	}

	var attrs map[string]json.RawMessage
	if err := json.Unmarshal(attributes, &attrs); err != nil {
		return nil, fmt.Errorf("failed to unmarshal attributes: %w", err)
	}

	dropped := 0
	for key := range attrs {
		if _, ok := declared[key]; !ok {
			delete(attrs, key)
			dropped++
		}
	}
	if dropped == 0 {
		return attributes, nil
	}

	s.logger.Debug(ctx, "Dropping attributes not declared in schema on update", log.Int("count", dropped))
	cleaned, err := json.Marshal(attrs)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal cleaned attributes: %w", err)
	}
	return cleaned, nil
}

// UpdateSystemCredentials updates system credentials by hashing new plaintext values and
// merging with existing stored credentials. Existing credential types not in the update
// are preserved.
func (s *entityService) UpdateSystemCredentials(ctx context.Context, entityID string,
	plaintextUpdates json.RawMessage) error {
	if len(plaintextUpdates) == 0 {
		return nil
	}

	// Parse and validate new credential updates.
	var updates map[string]interface{}
	if err := json.Unmarshal(plaintextUpdates, &updates); err != nil {
		return fmt.Errorf("%w: failed to parse credentials", ErrInvalidCredential)
	}

	for credType, credValue := range updates {
		switch v := credValue.(type) {
		case string:
			if strings.TrimSpace(v) == "" {
				return fmt.Errorf("%w: empty value for credential type %q", ErrInvalidCredential, credType)
			}
		case []interface{}:
			// Structured credentials (e.g., passkey objects) — validate non-empty.
			if len(v) == 0 {
				return fmt.Errorf("%w: empty array for credential type %q", ErrInvalidCredential, credType)
			}
		case nil:
			return fmt.Errorf("%w: nil value for credential type %q", ErrInvalidCredential, credType)
		}
	}

	// Hash new plaintext values.
	hashedUpdates, err := s.hashPlaintextCredentials(plaintextUpdates)
	if err != nil {
		return fmt.Errorf("failed to hash credential updates: %w", err)
	}

	var hashedMap map[string]interface{}
	if err := json.Unmarshal(hashedUpdates, &hashedMap); err != nil {
		return fmt.Errorf("failed to unmarshal hashed updates: %w", err)
	}

	// Fetch existing, merge, and store.
	return s.transactioner.Transact(ctx, func(txCtx context.Context) error {
		existing, err := s.store.GetEntityWithCredentials(txCtx, entityID)
		if err != nil {
			return err
		}

		existingCreds := make(map[string]interface{})
		if len(existing.SystemCredentials) > 0 {
			if err := json.Unmarshal(existing.SystemCredentials, &existingCreds); err != nil {
				return fmt.Errorf("failed to unmarshal existing credentials: %w", err)
			}
		}

		// Merge: existing preserved, new/updated types replaced.
		for k, v := range hashedMap {
			existingCreds[k] = v
		}

		mergedJSON, err := json.Marshal(existingCreds)
		if err != nil {
			return fmt.Errorf("failed to marshal merged credentials: %w", err)
		}

		if err := s.store.UpdateSystemCredentials(txCtx, entityID, mergedJSON); err != nil {
			return err
		}

		// Only a client secret rotation marks the entity. A passkey adds an authentication option
		// rather than replacing one, and the flow secret does not authenticate the client.
		if _, rotatesClientSecret := updates[authnprovidercm.CredentialTypeClientSecret]; !rotatesClientSecret {
			return nil
		}
		return s.setReservedAttribute(txCtx, entityID, authnprovidercm.SystemAttrCredentialUpdatedAt,
			time.Now().UTC().Format(time.RFC3339))
	})
}

// withoutCreateProtectedAttributes drops incoming linked identities and verification metadata.
func (s *entityService) withoutCreateProtectedAttributes(systemAttributes json.RawMessage) (json.RawMessage, error) {
	if len(systemAttributes) == 0 {
		return systemAttributes, nil
	}
	attrs := map[string]interface{}{}
	if err := json.Unmarshal(systemAttributes, &attrs); err != nil {
		return nil, fmt.Errorf("failed to unmarshal system attributes: %w", err)
	}
	count := len(attrs)
	delete(attrs, authnprovidercm.SystemAttrLinkedIDs)
	delete(attrs, systemAttrAttributeVerification)
	if len(attrs) == count {
		return systemAttributes, nil
	}
	stripped, err := json.Marshal(attrs)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal system attributes: %w", err)
	}
	return stripped, nil
}

// withLinkedSubject returns systemAttributes with the subject added to its linkedIds at the
// connection, or nil when the subject is already there.
func withLinkedSubject(systemAttributes json.RawMessage, idpID, sub string) (json.RawMessage, error) {
	attrs := map[string]interface{}{}
	if len(systemAttributes) > 0 {
		if err := json.Unmarshal(systemAttributes, &attrs); err != nil {
			return nil, fmt.Errorf("failed to unmarshal system attributes: %w", err)
		}
	}

	links, err := objectAt(attrs, authnprovidercm.SystemAttrLinkedIDs)
	if err != nil {
		return nil, err
	}
	if hasLinkedSubject(links, idpID, sub) {
		return nil, nil
	}
	if len(linkedIdentifierRows(links)) >= maxIndexedValuesPerAttribute {
		return nil, fmt.Errorf("%w: %s holds at most %d links", ErrIndexedValueLimitExceeded,
			authnprovidercm.SystemAttrLinkedIDs, maxIndexedValuesPerAttribute)
	}

	subjects, err := objectAt(links, idpID)
	if err != nil {
		return nil, err
	}
	subjects[sub] = map[string]interface{}{}
	links[idpID] = subjects
	attrs[authnprovidercm.SystemAttrLinkedIDs] = links

	merged, err := json.Marshal(attrs)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal system attributes: %w", err)
	}
	return merged, nil
}

// hasLinkedSubject reports whether a subject is already recorded for a connection.
func hasLinkedSubject(links map[string]interface{}, idpID, sub string) bool {
	subjects, _ := links[idpID].(map[string]interface{})
	_, ok := subjects[sub]
	return ok
}

// objectAt returns the object stored under key, or an empty one when the key is absent or null. A
// value of any other shape is an error, since replacing it would silently drop what it holds.
func objectAt(m map[string]interface{}, key string) (map[string]interface{}, error) {
	raw := m[key]
	if raw == nil {
		return map[string]interface{}{}, nil
	}
	obj, ok := raw.(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("stored linked account entry %q is not an object", key)
	}
	return obj, nil
}

// populateOUHandles resolves OU handles for a slice of entities in-place.
func (s *entityService) populateOUHandles(ctx context.Context, entities []providers.Entity) {
	if s.ouService == nil || len(entities) == 0 {
		return
	}
	ouIDs := make([]string, 0, len(entities))
	seen := make(map[string]bool, len(entities))
	for i := range entities {
		if entities[i].OUID != "" && !seen[entities[i].OUID] {
			ouIDs = append(ouIDs, entities[i].OUID)
			seen[entities[i].OUID] = true
		}
	}
	if len(ouIDs) == 0 {
		return
	}
	handleMap, svcErr := s.ouService.GetOrganizationUnitHandlesByIDs(ctx, ouIDs)
	if svcErr != nil {
		s.logger.Warn(ctx, "Failed to resolve OU handles, skipping", log.Any("error", svcErr))
		return
	}
	for i := range entities {
		if handle, ok := handleMap[entities[i].OUID]; ok {
			entities[i].OUHandle = handle
		}
	}
}

// validateIndexedValueLimit rejects input attributes in which an indexed name has more values than
// an entity may index. It checks input only: stored data is re-indexed as is on every write, so an
// entity stored over the limit stays updatable.
func (s *entityService) validateIndexedValueLimit(attributes json.RawMessage) error {
	if len(attributes) == 0 {
		return nil
	}
	var attrMap map[string]interface{}
	if err := json.Unmarshal(attributes, &attrMap); err != nil {
		return fmt.Errorf("%w: %w", ErrSchemaValidationFailed, err)
	}
	if err := validateIndexedValueCounts(attrMap, s.store.GetIndexedAttributes()); err != nil {
		return fmt.Errorf("%w: %w", ErrSchemaValidationFailed, err)
	}
	return nil
}

// validateEntityType validates entity attributes against the entity type. skipCredentialRequired
// controls whether credential fields are required (false for creates, true for updates).
func (s *entityService) validateEntityType(
	ctx context.Context,
	category providers.EntityCategory,
	entityType string,
	attributes json.RawMessage,
	skipCredentialRequired bool,
) error {
	if !usesEntityType(category) || s.entityTypeService == nil {
		return nil
	}

	schemaCategory := entitytype.TypeCategory(category)

	// Validate attributes against schema (required fields, regex patterns, types).
	isValid, svcErr := s.entityTypeService.ValidateEntity(ctx, schemaCategory, entityType, attributes,
		skipCredentialRequired)
	if svcErr != nil {
		if svcErr.Type == tidcommon.ServerErrorType {
			return fmt.Errorf("failed to validate attributes against schema: %s", svcErr.ErrorDescription)
		}
		return fmt.Errorf("%w: %s", ErrSchemaValidationFailed, svcErr.ErrorDescription)
	}
	if !isValid {
		return ErrSchemaValidationFailed
	}

	return nil
}

// RegisterUniqueSystemAttributes names the system attributes that entities of a category hold unique.
func (s *entityService) RegisterUniqueSystemAttributes(category providers.EntityCategory, attributes []string) {
	s.uniqueSystemAttributes[category] = attributes
}

// CheckUniqueness returns the attribute of the entity whose value another entity already holds when that
// value must be unique, or an empty string when none does. An entity stored under the entity's ID is the
// one being changed, so the values it already holds are not checked again.
func (s *entityService) CheckUniqueness(ctx context.Context, entity providers.Entity) (string, error) {
	attribute, _, err := s.uniquenessConflict(ctx, entity, s.storedEntity(ctx, entity.ID))
	return attribute, err
}

// attributeValues holds an entity's string and number values by attribute path. A path holds two values
// when an attribute and a system attribute share its name.
type attributeValues map[string][]interface{}

// storedLoader reads the entity as stored before a change, and nil for a new entity.
type storedLoader func() (*providers.Entity, error)

// noStoredEntity is the storedLoader of a new entity.
func noStoredEntity() (*providers.Entity, error) {
	return nil, nil
}

// storedAs is the storedLoader of an entity already read.
func storedAs(stored providers.Entity) storedLoader {
	return func() (*providers.Entity, error) {
		return &stored, nil
	}
}

// storedEntity is the storedLoader that reads the entity stored under entityID, if any.
func (s *entityService) storedEntity(ctx context.Context, entityID string) storedLoader {
	return func() (*providers.Entity, error) {
		if entityID == "" {
			return nil, nil
		}
		stored, err := s.store.GetEntity(ctx, entityID)
		if errors.Is(err, ErrEntityNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		return &stored, nil
	}
}

// checkUniqueness refuses an entity with ErrAttributeConflict when another entity holds a value of it that
// must be unique. stored reads the entity as it was before the change. It returns the values it let through
// only because the entity already held them, for checkStillHeld to confirm under the write's lock.
func (s *entityService) checkUniqueness(ctx context.Context, entity providers.Entity, stored storedLoader) (
	attributeValues, error) {
	attribute, unchanged, err := s.uniquenessConflict(ctx, entity, stored)
	if err != nil {
		return nil, err
	}
	if attribute != "" {
		return nil, fmt.Errorf("%w: %s", ErrAttributeConflict, attribute)
	}
	return unchanged, nil
}

// checkStillHeld refuses a write with ErrAttributeConflict when the entity, as locked for it, no longer
// holds a value the uniqueness check let through only because the entity held it when read before the
// lock: another entity holds that value too. written is the entity as the write stores it.
func (s *entityService) checkStillHeld(written, locked providers.Entity, unchanged attributeValues) error {
	if len(unchanged) == 0 {
		return nil
	}
	changed, _, err := s.changedValues(written, &locked)
	if err != nil {
		return err
	}
	for _, path := range slices.Sorted(maps.Keys(unchanged)) {
		for _, value := range unchanged[path] {
			if slices.Contains(changed[path], value) {
				return fmt.Errorf("%w: %s", ErrAttributeConflict, path)
			}
		}
	}
	return nil
}

// checkSystemAttributeUniqueness refuses replacing an entity's system attributes with ErrAttributeConflict
// when another entity holds a value of one its category holds unique. It returns the values let through as
// unchanged, as checkUniqueness does. Only the system attributes change, and the category holds each of them
// unique, so the entity types are not read.
func (s *entityService) checkSystemAttributeUniqueness(ctx context.Context, entityID string,
	attrs json.RawMessage) (attributeValues, error) {
	if len(s.uniqueSystemAttributes) == 0 {
		return nil, nil
	}
	stored, err := s.store.GetEntity(ctx, entityID)
	if err != nil {
		return nil, err
	}
	system := s.uniqueSystemAttributes[stored.Category]
	if len(system) == 0 {
		return nil, nil
	}
	candidate := stored
	candidate.SystemAttributes = attrs
	changed, unchanged, err := s.changedValues(candidate, &stored)
	if err != nil {
		return nil, err
	}
	isSystem := func(path string) bool { return slices.Contains(system, path) }
	attribute, shared, err := s.conflictIn(ctx, candidate, changed, unchanged, isSystem, system)
	if err != nil {
		return nil, err
	}
	if attribute != "" {
		return nil, fmt.Errorf("%w: %s", ErrAttributeConflict, attribute)
	}
	return shared, nil
}

// uniquenessConflict returns the attribute of entity whose value another entity holds, when the type of
// either entity holds that attribute unique, or an empty string when none clashes. A value unchanged from the
// entity as stored before the change does not clash, so an entity that already shares a value can still be
// edited; it returns those that another entity holds too. The lookup reads the store, so a sign-in boundary
// does not narrow it.
func (s *entityService) uniquenessConflict(ctx context.Context, entity providers.Entity,
	stored storedLoader) (string, attributeValues, error) {
	unique, listed, err := s.uniqueAttributesOfAll(ctx)
	if err != nil {
		return "", nil, err
	}
	own, err := s.uniqueAttributesOf(ctx, entity.Category, entity.Type)
	if err != nil {
		return "", nil, err
	}
	unique = append(unique, own...)
	if listed && len(unique) == 0 {
		return "", nil, nil
	}
	before, err := stored()
	if err != nil {
		return "", nil, err
	}
	changed, unchanged, err := s.changedValues(entity, before)
	if err != nil {
		return "", nil, err
	}
	// When the types are too many to list, any attribute may be unique, but only one whose name the holder
	// search can express can be looked up. One the entity's own type holds unique is looked up regardless.
	mayBeUnique := func(path string) bool {
		if listed {
			return slices.Contains(unique, path)
		}
		return slices.Contains(own, path) || dbutils.ValidateKey(path) == nil
	}
	return s.conflictIn(ctx, entity, changed, unchanged, mayBeUnique, own)
}

// conflictIn returns the attribute at which another entity holds a changed value of entity that may be
// unique and clashes, and the unchanged values that may be unique and that another entity holds too. own
// lists the attributes entity's own type holds unique.
func (s *entityService) conflictIn(ctx context.Context, entity providers.Entity,
	changed, unchanged attributeValues, mayBeUnique func(string) bool, own []string) (
	string, attributeValues, error) {
	held := map[string][]string{}
	for _, path := range slices.Sorted(maps.Keys(changed)) {
		if !mayBeUnique(path) {
			continue
		}
		for _, value := range changed[path] {
			clash, err := s.clashesAt(ctx, entity, path, value, slices.Contains(own, path), held)
			if err != nil {
				return "", nil, err
			}
			if clash {
				return path, nil, nil
			}
		}
	}
	shared := attributeValues{}
	for _, path := range slices.Sorted(maps.Keys(unchanged)) {
		if !mayBeUnique(path) {
			continue
		}
		for _, value := range unchanged[path] {
			clash, err := s.clashesAt(ctx, entity, path, value, slices.Contains(own, path), held)
			if err != nil {
				return "", nil, err
			}
			if clash {
				shared.add(path, value)
			}
		}
	}
	return "", shared, nil
}

// clashesAt reports whether another entity holds value at path while entity's own type, as ownUnique says,
// or the holder's type holds path unique. A holder holds the value only as a string or number at that path,
// as the entity being checked does, not as an item of a list. held keeps the unique attributes of the holder
// types already read.
func (s *entityService) clashesAt(ctx context.Context, entity providers.Entity, path string, value interface{},
	ownUnique bool, held map[string][]string) (bool, error) {
	holders, err := s.holdersOf(ctx, path, value, !ownUnique)
	if err != nil {
		return false, err
	}
	for _, holder := range holders {
		if holder.ID == entity.ID {
			continue
		}
		holderValues, err := scalarValues(holder, s.uniqueSystemAttributes[holder.Category])
		if err != nil {
			return false, err
		}
		if !slices.Contains(holderValues[path], value) {
			continue
		}
		if ownUnique {
			return true, nil
		}
		key := string(holder.Category) + "/" + holder.Type
		holderUnique, ok := held[key]
		if !ok {
			if holderUnique, err = s.uniqueAttributesOf(ctx, holder.Category, holder.Type); err != nil {
				return false, err
			}
			held[key] = holderUnique
		}
		if slices.Contains(holderUnique, path) {
			return true, nil
		}
	}
	return false, nil
}

// holdersOf returns entities that hold value at path, in their attributes or, for the categories that hold
// path unique as a system attribute, in their system attributes. Any one holder other than the entity being
// checked is enough when its own type holds path unique; every reads every attribute holder instead, past
// the first page of the search, for each holder's type to decide.
func (s *entityService) holdersOf(ctx context.Context, path string, value interface{}, every bool) (
	[]providers.Entity, error) {
	filter := map[string]interface{}{path: value}
	holders, err := s.store.SearchEntities(ctx, filter)
	if err != nil && !errors.Is(err, ErrEntityNotFound) {
		return nil, err
	}
	if every && len(holders) >= serverconst.MaxPageSize {
		if holders, err = s.everyHolderOf(ctx, filter); err != nil {
			return nil, err
		}
	}
	for _, category := range slices.Sorted(maps.Keys(s.uniqueSystemAttributes)) {
		if !slices.Contains(s.uniqueSystemAttributes[category], path) {
			continue
		}
		systemHolders, err := s.store.GetEntityListBySystemAttributes(ctx, string(category),
			SystemAttributeQuery{SystemAttributes: filter}, serverconst.MaxPageSize, 0)
		if err != nil {
			return nil, err
		}
		holders = append(holders, systemHolders...)
	}
	return holders, nil
}

// everyHolderOf returns every entity whose attributes match filter, reading each category in one listing.
func (s *entityService) everyHolderOf(ctx context.Context, filter map[string]interface{}) (
	[]providers.Entity, error) {
	var holders []providers.Entity
	for _, category := range []providers.EntityCategory{
		providers.EntityCategoryUser, providers.EntityCategoryAgent, providers.EntityCategoryApp,
	} {
		count, err := s.store.GetEntityListCount(ctx, string(category), filter)
		if err != nil {
			return nil, err
		}
		if count == 0 {
			continue
		}
		listed, err := s.store.GetEntityList(ctx, string(category), count, 0, filter)
		if err != nil {
			return nil, err
		}
		holders = append(holders, listed...)
	}
	return holders, nil
}

// changedValues splits, by path, the string and number values of entity into those stored does not hold at
// the same path and those it does: its attributes, nested ones by dot-joined path, and the system attributes
// its category holds unique. An attribute counts as changed when the entity type changed.
func (s *entityService) changedValues(entity providers.Entity, stored *providers.Entity) (
	attributeValues, attributeValues, error) {
	system := s.uniqueSystemAttributes[entity.Category]
	values, err := scalarValues(entity, system)
	if err != nil || stored == nil || stored.Category != entity.Category {
		return values, attributeValues{}, err
	}
	before, err := scalarValues(*stored, system)
	if err != nil {
		return nil, nil, err
	}
	changed, unchanged := attributeValues{}, attributeValues{}
	for path, pathValues := range values {
		kept := stored.Type == entity.Type || slices.Contains(system, path)
		for _, value := range pathValues {
			if kept && slices.Contains(before[path], value) {
				unchanged[path] = append(unchanged[path], value)
			} else {
				changed[path] = append(changed[path], value)
			}
		}
	}
	return changed, unchanged, nil
}

// uniqueAttributesOf returns the attributes entities of a category and type hold unique: the system
// attributes the category holds unique and those the type marks unique. A type that does not exist marks
// none.
func (s *entityService) uniqueAttributesOf(ctx context.Context, category providers.EntityCategory,
	entityType string) ([]string, error) {
	attributes := slices.Clone(s.uniqueSystemAttributes[category])
	if !usesEntityType(category) || s.entityTypeService == nil || entityType == "" {
		return attributes, nil
	}
	typed, svcErr := s.entityTypeService.GetUniqueAttributes(ctx, entitytype.TypeCategory(category), entityType)
	if svcErr != nil {
		if svcErr.Type == tidcommon.ServerErrorType {
			return nil, fmt.Errorf("failed to read the unique attributes of an entity type: %s",
				svcErr.ErrorDescription)
		}
		return attributes, nil
	}
	return append(attributes, typed...), nil
}

// uniqueAttributesOfAll returns every attribute that some category or entity type holds unique. It returns
// false when the entity types are too many to list, and every attribute must then be treated as possibly
// unique.
func (s *entityService) uniqueAttributesOfAll(ctx context.Context) ([]string, bool, error) {
	var attributes []string
	for _, system := range s.uniqueSystemAttributes {
		attributes = append(attributes, system...)
	}
	if s.entityTypeService == nil {
		return attributes, true, nil
	}
	typed, listed, svcErr := s.entityTypeService.GetUniqueAttributesOfAllTypes(ctx)
	if svcErr != nil {
		return nil, false, fmt.Errorf("failed to read the unique attributes of entity types: %s",
			svcErr.ErrorDescription)
	}
	return append(attributes, typed...), listed, nil
}

// scalarValues returns, by path, the string and number values of an entity's attributes, nested ones by
// dot-joined path, and the non-empty ones of the named system attributes. An empty string an attribute holds
// counts, as a value two entities can share; an empty system attribute stands for one not set. An attribute
// whose own name holds a dot is left out: the holder search reads every dot as nesting, so it cannot tell
// that attribute from a nested one.
func scalarValues(entity providers.Entity, system []string) (attributeValues, error) {
	values := attributeValues{}
	if len(entity.Attributes) > 0 {
		var attrs map[string]interface{}
		if err := json.Unmarshal(entity.Attributes, &attrs); err != nil {
			return nil, fmt.Errorf("failed to unmarshal attributes: %w", err)
		}
		collectScalars(values, "", attrs, true)
	}
	if len(system) == 0 {
		return values, nil
	}
	var sysAttrs map[string]interface{}
	if len(entity.SystemAttributes) > 0 {
		if err := json.Unmarshal(entity.SystemAttributes, &sysAttrs); err != nil {
			return nil, fmt.Errorf("failed to unmarshal system attributes: %w", err)
		}
	}
	for _, name := range system {
		collectScalars(values, "", map[string]interface{}{name: sysAttrs[name]}, false)
	}
	return values, nil
}

// collectScalars adds the string and the number values of attrs to values, by path under prefix, and
// leaves out empty strings unless keepEmpty, and attributes whose names hold a dot.
func collectScalars(values attributeValues, prefix string, attrs map[string]interface{}, keepEmpty bool) {
	for name, value := range attrs {
		if strings.Contains(name, ".") {
			continue
		}
		path := name
		if prefix != "" {
			path = prefix + "." + name
		}
		switch v := value.(type) {
		case string:
			if v != "" || keepEmpty {
				values.add(path, v)
			}
		case float64:
			values.add(path, v)
		case map[string]interface{}:
			collectScalars(values, path, v, keepEmpty)
		}
	}
}

// add records value at path once.
func (v attributeValues) add(path string, value interface{}) {
	if !slices.Contains(v[path], value) {
		v[path] = append(v[path], value)
	}
}

// checkIDNotDeclarative refuses a caller-supplied id that a declarative account holds. Creating it in
// the database would shadow that entity and reset its runtime row.
func (s *entityService) checkIDNotDeclarative(ctx context.Context, entityID string) error {
	declarative, err := s.store.IsEntityDeclarative(ctx, entityID)
	if err != nil && !errors.Is(err, ErrEntityNotFound) {
		return err
	}
	if declarative {
		return fmt.Errorf("%w: id is held by a declarative entity", ErrAttributeConflict)
	}
	return nil
}

// mergeReservedAttributes carries the reserved, server-owned keys of an entity's stored system
// attributes into a replacement blob. Both write paths replace the blob wholesale, and the services
// that own an entity rebuild it from their own model, so without this a rename would drop the
// credential-change marker this package writes and revive the tokens a credential change invalidated.
// A reserved key the caller sends is replaced by the stored value, or dropped when none is stored, so
// only this package writes them. The caller reads current under the entity's lock rather than from the
// cache, so a concurrent write to a reserved key is carried across instead of being overwritten.
func (s *entityService) mergeReservedAttributes(current, incoming json.RawMessage) (json.RawMessage, error) {
	preserved, err := reservedAttributesOf(current)
	if err != nil {
		return nil, err
	}

	var attrs map[string]json.RawMessage
	if len(incoming) > 0 {
		if err := json.Unmarshal(incoming, &attrs); err != nil {
			return nil, fmt.Errorf("failed to unmarshal system attributes: %w", err)
		}
	}
	if attrs == nil {
		attrs = map[string]json.RawMessage{}
	}

	changed := false
	for _, key := range reservedSystemAttributes {
		value, stored := preserved[key]
		if !stored {
			if _, sent := attrs[key]; sent {
				delete(attrs, key)
				changed = true
			}
			continue
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal system attribute %q: %w", key, err)
		}
		attrs[key] = raw
		changed = true
	}
	if !changed {
		return incoming, nil
	}

	merged, err := json.Marshal(attrs)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal system attributes: %w", err)
	}
	return merged, nil
}

// reservedAttributesOf returns the reserved keys present in the given system attributes.
// An unparsable blob is an error rather than an empty result, since replacing it would silently drop
// the reserved keys it holds.
func reservedAttributesOf(systemAttributes json.RawMessage) (map[string]interface{}, error) {
	if len(systemAttributes) == 0 {
		return nil, nil
	}
	var attrs map[string]interface{}
	if err := json.Unmarshal(systemAttributes, &attrs); err != nil {
		return nil, fmt.Errorf("failed to unmarshal stored system attributes: %w", err)
	}

	preserved := map[string]interface{}{}
	for _, key := range reservedSystemAttributes {
		if value, ok := attrs[key]; ok {
			preserved[key] = value
		}
	}
	return preserved, nil
}

// setReservedAttribute sets one reserved system-attribute key, which the generic system-attribute
// writes carry forward rather than take from their caller. It runs inside the caller's transaction and
// reads the blob under the entity's lock, so only the key changes and a concurrent write to another
// key is kept.
func (s *entityService) setReservedAttribute(txCtx context.Context, entityID, key, value string) error {
	locked, err := s.store.LockEntity(txCtx, entityID)
	if err != nil {
		return err
	}
	updated, err := withSystemAttribute(locked.SystemAttributes, key, value)
	if err != nil {
		return err
	}
	return s.store.UpdateSystemAttributes(txCtx, entityID, updated)
}

// withSystemAttribute returns systemAttributes with key set to value. The key is merged in rather than
// replacing the blob, whose other keys belong to the service that owns the entity. Unlike
// mergeCredentialJSON, an unparsable blob is an error rather than a silent overwrite, since dropping
// those keys would go unnoticed.
func withSystemAttribute(systemAttributes json.RawMessage, key, value string) (json.RawMessage, error) {
	attrs := map[string]interface{}{}
	if len(systemAttributes) > 0 {
		if err := json.Unmarshal(systemAttributes, &attrs); err != nil {
			return nil, fmt.Errorf("failed to unmarshal system attributes: %w", err)
		}
	}
	attrs[key] = value

	updated, err := json.Marshal(attrs)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal system attributes: %w", err)
	}
	return updated, nil
}

// mergeCredentialJSON merges new credential JSON into existing credential JSON.
// New credential types replace existing ones; types not in the update are preserved.
func mergeCredentialJSON(existing, updates json.RawMessage) json.RawMessage {
	if len(updates) == 0 {
		return existing
	}
	if len(existing) == 0 {
		return updates
	}

	var existingMap map[string]interface{}
	if err := json.Unmarshal(existing, &existingMap); err != nil {
		return updates
	}

	var updatesMap map[string]interface{}
	if err := json.Unmarshal(updates, &updatesMap); err != nil {
		return existing
	}

	for k, v := range updatesMap {
		existingMap[k] = v
	}

	merged, err := json.Marshal(existingMap)
	if err != nil {
		return updates
	}
	return merged
}

// extractAndHashSchemaCredentials extracts schema-defined credential fields from entity.Attributes,
// hashes them, and returns the hashed credentials.
func (s *entityService) extractAndHashSchemaCredentials(
	ctx context.Context, entity *providers.Entity,
) (json.RawMessage, error) {
	if len(entity.Attributes) == 0 {
		return nil, nil
	}

	declared, err := s.declaredCredentialTypes(ctx, entity.Category, entity.Type)
	if err != nil || len(declared) == 0 {
		return nil, err
	}

	var attrsMap map[string]interface{}
	if err := json.Unmarshal(entity.Attributes, &attrsMap); err != nil {
		return nil, fmt.Errorf("failed to unmarshal entity attributes: %w", err)
	}

	plaintextCreds := credentialValues(declared, attrsMap)
	for credType := range plaintextCreds {
		delete(attrsMap, credType)
	}

	if len(plaintextCreds) == 0 {
		return nil, nil
	}

	// Update entity.Attributes with credentials removed.
	cleanAttrs, err := json.Marshal(attrsMap)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal cleaned attributes: %w", err)
	}
	entity.Attributes = cleanAttrs

	// Hash and return as JSON.
	plaintextJSON, err := json.Marshal(plaintextCreds)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal plaintext credentials: %w", err)
	}

	return s.hashPlaintextCredentials(plaintextJSON)
}

// declaredCredentialTypes returns the attributes an entity type declares as credentials. Only user and
// agent entities have a type to declare them. A type the lookup refuses, such as one that no longer
// exists, fails schema validation, as it does when an entity of that type is written.
func (s *entityService) declaredCredentialTypes(
	ctx context.Context, category providers.EntityCategory, entityType string,
) ([]string, error) {
	if !usesEntityType(category) || s.entityTypeService == nil {
		return nil, nil
	}
	credentialInfos, svcErr := s.entityTypeService.GetAttributes(ctx,
		entitytype.TypeCategory(category), entityType, entitytype.AttributeFilter{AllowCredential: true})
	if svcErr != nil {
		if svcErr.Type == tidcommon.ClientErrorType {
			return nil, fmt.Errorf("%w: %s", ErrSchemaValidationFailed, svcErr.ErrorDescription)
		}
		return nil, fmt.Errorf("failed to get credential attributes from schema: %s", svcErr.ErrorDescription)
	}
	types := make([]string, 0, len(credentialInfos))
	for _, info := range credentialInfos {
		types = append(types, info.Attribute)
	}
	return types, nil
}

// credentialValues returns the non-empty string value attributes hold for each declared credential.
func credentialValues(declared []string, attributes map[string]interface{}) map[string]string {
	values := make(map[string]string, len(declared))
	for _, credType := range declared {
		if value, ok := attributes[credType].(string); ok && value != "" {
			values[credType] = value
		}
	}
	return values
}

// hashPlaintextCredentials processes system credentials JSON, hashing any plaintext values.
// Values that are already in the stored format (arrays of credential objects) are passed through as-is.
// This allows declarative resource loaders to pre-hash credentials.
func (s *entityService) hashPlaintextCredentials(creds json.RawMessage) (json.RawMessage, error) {
	if len(creds) == 0 {
		return creds, nil
	}

	var credsMap map[string]interface{}
	if err := json.Unmarshal(creds, &credsMap); err != nil {
		return nil, fmt.Errorf("failed to unmarshal credentials: %w", err)
	}

	if len(credsMap) == 0 {
		return creds, nil
	}

	result := make(map[string]interface{}, len(credsMap))
	for credType, credValue := range credsMap {
		switch v := credValue.(type) {
		case string:
			// Plaintext string value — hash it.
			if v == "" {
				continue
			}
			credHash, err := s.hashService.Generate([]byte(v))
			if err != nil {
				return nil, fmt.Errorf("failed to hash credential %q: %w", credType, err)
			}
			result[credType] = []StoredCredential{
				{
					StorageAlgo:       credHash.Algorithm,
					StorageAlgoParams: credHash.Parameters,
					Value:             credHash.Hash,
				},
			}
		default:
			// Already in stored format (array of credential objects) — pass through.
			result[credType] = credValue
		}
	}

	return json.Marshal(result)
}

// IsEntityDeclarative checks if an entity is declarative (immutable).
func (s *entityService) IsEntityDeclarative(ctx context.Context, entityID string) (bool, error) {
	return s.store.IsEntityDeclarative(ctx, entityID)
}

// LoadDeclarativeResources loads declarative resources for a given entity category.
// Consumer packages provide parser/validator callbacks for type-specific YAML processing.
func (s *entityService) LoadDeclarativeResources(config DeclarativeLoaderConfig) error {
	return loadDeclarativeResources(s.store, s, config)
}

// LoadIndexedAttributes loads attributes to be indexed for fast lookups.
// Consumers call this at startup to declare which of their attributes should be indexed.
func (s *entityService) LoadIndexedAttributes(attributes []string) error {
	return s.store.LoadIndexedAttributes(attributes)
}

// GetGovernedEntity reads the profile, a fresh runtime row and its parsed access state. It returns nil
// when no entity has the ID. A document that cannot be parsed fails the read. seedMissing creates a
// missing row; without it the read writes nothing.
func (s *entityService) GetGovernedEntity(ctx context.Context,
	entityID string, seedMissing bool) (*identitygovernance.GovernedEntity, error) {
	entity, err := s.store.GetEntity(ctx, entityID)
	if errors.Is(err, ErrEntityNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	record, err := s.governedRuntimeData(ctx, entity, seedMissing)
	if err != nil {
		return nil, err
	}
	entity.State = record.State
	entity.RuntimeAttributes = record.Attributes

	governed, err := governedEntityOf(entity)
	if err != nil {
		return nil, err
	}
	governed.Revision = record.Revision

	return governed, nil
}

// IncrementFailure records one failed attempt against a method. The second return is false when
// nothing was written: the entity has no runtime row or a lock is live.
func (s *entityService) IncrementFailure(ctx context.Context, entityID string, method providers.AuthenticationMethod,
	now, windowStart time.Time) (identitygovernance.LockEntry, bool, error) {
	return s.runtimeStore.IncrementAccessFailure(ctx, entityID, method, now, windowStart)
}

// FormLock opens a lock episode, guarded on the counters the increment observed. It returns false
// when the row changed since then.
func (s *entityService) FormLock(ctx context.Context, entityID string, method providers.AuthenticationMethod,
	observed identitygovernance.LockEntry, episode identitygovernance.LockEpisode, now time.Time) (bool, error) {
	return s.runtimeStore.FormAccessLock(ctx, entityID, method, observed, episode, now)
}

// ClearAccessState removes the given methods' failure and lock state.
func (s *entityService) ClearAccessState(ctx context.Context, entityID string,
	methods []providers.AuthenticationMethod) error {
	return s.runtimeStore.ClearAccessState(ctx, entityID, methods)
}

// ClearAccessStateIfUnchanged removes one method's state only if the runtime row still has the given
// revision, and reports whether it did.
func (s *entityService) ClearAccessStateIfUnchanged(ctx context.Context, entityID string,
	method providers.AuthenticationMethod, revision int64) (bool, error) {
	return s.runtimeStore.ClearAccessStateIfUnchanged(ctx, entityID, method, revision)
}

// RecordLogin stores when access was last granted, unless the stored value is already within
// [notBefore, at].
func (s *entityService) RecordLogin(ctx context.Context, entityID string,
	at, notBefore time.Time) error {
	return s.runtimeStore.RecordAccessLogin(ctx, entityID, at, notBefore)
}

// SetSuspension suspends the entity, recording when and the operator's note. It reports false when
// the entity is already suspended.
func (s *entityService) SetSuspension(ctx context.Context, entityID string,
	at time.Time, operatorNote string) (bool, error) {
	return s.runtimeStore.SetAccessSuspension(ctx, entityID, at, operatorNote)
}

// SetOwnerSuspension records the owner's suspension. It reports false when it is already in place.
func (s *entityService) SetOwnerSuspension(ctx context.Context, entityID string, at time.Time) (bool, error) {
	return s.runtimeStore.SetAccessOwnerSuspension(ctx, entityID, at)
}

// ClearOwnerSuspension removes the owner's suspension. It reports false when there is none.
func (s *entityService) ClearOwnerSuspension(ctx context.Context, entityID string) (bool, error) {
	return s.runtimeStore.ClearAccessOwnerSuspension(ctx, entityID)
}

// SetCascadeSuspension records the cascaded suspension. It reports false when it is already in place.
func (s *entityService) SetCascadeSuspension(ctx context.Context, entityID string, at time.Time) (bool, error) {
	return s.runtimeStore.SetAccessCascadeSuspension(ctx, entityID, at)
}

// ClearCascadeSuspension removes the cascaded suspension. It reports false when there is none.
func (s *entityService) ClearCascadeSuspension(ctx context.Context, entityID string) (bool, error) {
	return s.runtimeStore.ClearAccessCascadeSuspension(ctx, entityID)
}

// ClearSuspension removes the suspension placed at suspendedAt, optionally replacing it with an
// account-wide hold in the same write. It reports false when that suspension is no longer there.
func (s *entityService) ClearSuspension(ctx context.Context, entityID string,
	hold *identitygovernance.AccountHold, suspendedAt string) (bool, error) {
	return s.runtimeStore.ClearAccessSuspension(ctx, entityID, hold, suspendedAt)
}

// RecordAttributeVerification writes the verification entry of the record's attribute under the entity
// lock, only while the entity still has the record's type and the attribute's canonical value is still
// the record's value, compared as invalidation compares it. It returns false when either changed, the
// attribute is no longer verifiable or the entity is gone.
func (s *entityService) RecordAttributeVerification(ctx context.Context,
	record AttributeVerificationRecord) (bool, error) {
	if record.Value == "" {
		return false, nil
	}

	pinned := providers.Entity{ID: record.EntityID, Category: record.EntityCategory, Type: record.EntityType}
	applied := false
	_, err := s.transactOnLockedEntity(ctx, pinned, func(txCtx context.Context, current providers.Entity,
		verifiableAttributes map[string]string) error {
		stored, err := s.verifiableValue(current, verifiableAttributes, record.Attribute)
		if err != nil || stored != record.Value {
			return err
		}

		entries, err := ReadRecordedAttributeVerifications(current.SystemAttributes)
		if err != nil {
			return err
		}

		entries[record.Attribute] = providers.VerifiedAttribute{
			VerifiedAt: record.VerifiedAt.UTC().Format(time.RFC3339Nano)}
		attrs, err := s.withVerifiedAttributes(current.SystemAttributes, entries)
		if err != nil {
			return err
		}

		if err := s.store.UpdateSystemAttributes(txCtx, record.EntityID, attrs); err != nil {
			return err
		}

		applied = true
		return nil
	})
	if errors.Is(err, ErrEntityNotFound) {
		return false, nil
	}

	if err != nil {
		return false, err
	}

	return applied, nil
}

// populateRuntime sets the runtime state and attributes on each entity, read outside the profile
// cache. It never writes: an entity with no row reads as the row it starts with.
func (s *entityService) populateRuntime(ctx context.Context, entities []providers.Entity) error {
	if len(entities) == 0 {
		return nil
	}

	ids := make([]string, len(entities))
	for i := range entities {
		ids[i] = entities[i].ID
	}

	records, err := s.runtimeStore.GetRuntimeData(ctx, ids)
	if err != nil {
		return err
	}

	applyRuntimeData(entities, records)
	return nil
}

// governedRuntimeData reads the entity's runtime row; a missing row reads as the starting row. Only the
// governance read seeds, with seedMissing, since every runtime write follows it and needs a row to update.
func (s *entityService) governedRuntimeData(ctx context.Context,
	entity providers.Entity, seedMissing bool) (entityRuntimeData, error) {
	ids := []string{entity.ID}
	records, err := s.runtimeStore.GetRuntimeData(ctx, ids)
	if err != nil {
		return entityRuntimeData{}, err
	}
	if record, ok := records[entity.ID]; ok {
		return record, nil
	}
	if !seedMissing {
		return startingRuntimeData(entity), nil
	}

	seed := []entityRuntimeData{startingRuntimeData(entity)}
	if err := s.runtimeStore.InitializeRuntimeData(ctx, seed); err != nil {
		return entityRuntimeData{}, err
	}

	// Read the seeded row back: a row another request wrote first wins over this seed.
	records, err = s.runtimeStore.GetRuntimeData(ctx, ids)
	if err != nil {
		return entityRuntimeData{}, err
	}
	record, ok := records[entity.ID]
	if !ok {
		return entityRuntimeData{}, fmt.Errorf("entity runtime row disappeared during initialization")
	}

	return record, nil
}

// publishClearedVerifications publishes an event for each verification a committed write cleared.
func (s *entityService) publishClearedVerifications(ctx context.Context, entityID string,
	cleared []clearedVerification) {
	if len(cleared) == 0 || s.observability == nil || !s.observability.IsEnabled() {
		return
	}

	for _, c := range cleared {
		s.observability.PublishEvent(ctx, s.newVerificationInvalidatedEvent(ctx, entityID, c))
	}
}

// newVerificationInvalidatedEvent describes a write that cleared a recorded verification. It names the
// attribute, never its value, and names the caller as the actor outside a runtime context.
func (s *entityService) newVerificationInvalidatedEvent(ctx context.Context, entityID string,
	cleared clearedVerification) *providers.Event {
	subjectType := event.PrincipalType(string(cleared.category))
	evt := event.NewEvent(syscontext.GetTraceID(ctx), string(event.EventTypeAttributeVerificationInvalidated),
		event.ComponentEntityService).
		WithStatus(providers.StatusSuccess).
		WithData(event.DataKey.Subject, entityID).
		WithData(event.DataKey.SubjectType, subjectType).
		WithData(event.DataKey.Attribute, cleared.attribute).
		WithData(event.DataKey.InvalidationReason, string(cleared.reason))
	if actor := security.GetSubject(ctx); actor != "" && !security.IsRuntimeContext(ctx) {
		evt.WithData(event.DataKey.ActorSub, actor)
	}

	return evt
}

// verifiableAttributesOf maps each email or mobile attribute of an entity type to its attribute type.
// A category without verifiable attributes, or a service without an entity type service, has none.
func (s *entityService) verifiableAttributesOf(ctx context.Context, category providers.EntityCategory,
	entityType string) (map[string]string, error) {
	if category != providers.EntityCategoryUser {
		return nil, nil
	}

	verifiableAttributes := make(map[string]string)
	if s.entityTypeService == nil {
		return verifiableAttributes, nil
	}

	attributes, svcErr := s.entityTypeService.GetAttributes(ctx, entitytype.TypeCategoryUser, entityType,
		entitytype.AttributeFilter{AllowNonCredential: true})
	if svcErr != nil {
		return nil, fmt.Errorf("failed to read contact schema: %s", svcErr.Code)
	}

	for _, attribute := range attributes {
		if entitytypemodel.IsContactType(attribute.Type) {
			verifiableAttributes[attribute.Attribute] = attribute.Type
		}
	}

	return verifiableAttributes, nil
}

// transactOnLockedEntity reads the verifiable attributes of existing's type, then runs fn in a transaction
// with the entity locked. They come from the configuration database, so they are read before the
// transaction. It returns false without running fn when the locked entity's category or type is no
// longer the one read.
func (s *entityService) transactOnLockedEntity(ctx context.Context, existing providers.Entity,
	fn func(txCtx context.Context, current providers.Entity, verifiableAttributes map[string]string) error) (
	bool, error) {
	verifiableAttributes, err := s.verifiableAttributesOf(ctx, existing.Category, existing.Type)
	if err != nil {
		return false, err
	}

	typeUnchanged := false
	err = s.transactioner.Transact(ctx, func(txCtx context.Context) error {
		current, err := s.store.LockEntity(txCtx, existing.ID)
		if err != nil {
			return err
		}

		if current.Category != existing.Category || current.Type != existing.Type {
			return nil
		}

		typeUnchanged = true
		return fn(txCtx, current, verifiableAttributes)
	})

	return typeUnchanged, err
}

// invalidateVerification removes the verifications a write to the locked entity invalidates, and
// returns the system attributes to write with the attributes it cleared.
func (s *entityService) invalidateVerification(current providers.Entity, nextType string,
	verifiableAttributes map[string]string, nextAttributes, systemAttributes json.RawMessage) (
	json.RawMessage, []clearedVerification, error) {
	if current.Category == providers.EntityCategoryAgent {
		return s.invalidateOwnerVerification(current, systemAttributes)
	}

	if current.Category != providers.EntityCategoryUser {
		return systemAttributes, nil, nil
	}

	entries, err := ReadRecordedAttributeVerifications(current.SystemAttributes)
	if err != nil {
		return nil, nil, err
	}

	if len(entries) == 0 {
		return systemAttributes, nil, nil
	}

	var cleared []clearedVerification
	if current.Type != nextType {
		for _, name := range slices.Sorted(maps.Keys(entries)) {
			cleared = append(cleared, clearedVerification{attribute: name,
				reason: verificationUserTypeChanged, category: current.Category})
		}
	} else {
		cleared, err = s.changedVerifiedValues(current, verifiableAttributes, nextAttributes, entries)
		if err != nil {
			return nil, nil, err
		}
	}

	if len(cleared) == 0 {
		return systemAttributes, nil, nil
	}

	for _, c := range cleared {
		delete(entries, c.attribute)
	}

	invalidated, err := s.withVerifiedAttributes(systemAttributes, entries)
	if err != nil {
		return nil, nil, err
	}

	return invalidated, cleared, nil
}

// invalidateOwnerVerification removes an agent's owner verification when the system attributes being written
// change the owner it was recorded for, or no longer name an owner that can be verified.
func (s *entityService) invalidateOwnerVerification(current providers.Entity, systemAttributes json.RawMessage) (
	json.RawMessage, []clearedVerification, error) {
	entries, err := ReadRecordedAttributeVerifications(systemAttributes)
	if err != nil {
		return nil, nil, err
	}

	if _, recorded := entries[AgentOwnerVerificationAttribute]; !recorded {
		return systemAttributes, nil, nil
	}

	before, beforeType := AgentOwnerContact(current.SystemAttributes)
	after, afterType := AgentOwnerContact(systemAttributes)
	if after != "" && after == before && afterType == beforeType {
		return systemAttributes, nil, nil
	}

	reason := verificationValueChanged
	if after == "" {
		reason = verificationValueRemoved
	}

	delete(entries, AgentOwnerVerificationAttribute)
	invalidated, err := s.withVerifiedAttributes(systemAttributes, entries)
	if err != nil {
		return nil, nil, err
	}

	return invalidated, []clearedVerification{{attribute: AgentOwnerVerificationAttribute, reason: reason,
		category: current.Category}}, nil
}

// verifiableValue returns the canonical value a verification of the attribute is recorded for: an agent's
// owner managed in another identity system, or an email or mobile attribute of the entity's type.
func (s *entityService) verifiableValue(current providers.Entity, verifiableAttributes map[string]string,
	attribute string) (string, error) {
	if current.Category == providers.EntityCategoryAgent && attribute == AgentOwnerVerificationAttribute {
		value, _ := AgentOwnerContact(current.SystemAttributes)
		return value, nil
	}

	return s.storedContactValue(current.Attributes, verifiableAttributes, attribute)
}

// withVerifiedAttributes returns the system attributes with the recorded verification replaced by entries.
func (s *entityService) withVerifiedAttributes(systemAttributes json.RawMessage,
	entries map[string]providers.VerifiedAttribute) (json.RawMessage, error) {
	var attributes map[string]json.RawMessage
	if len(systemAttributes) > 0 {
		if err := json.Unmarshal(systemAttributes, &attributes); err != nil {
			return nil, err
		}
	}

	if attributes == nil {
		attributes = make(map[string]json.RawMessage)
	}

	encoded, err := json.Marshal(entries)
	if err != nil {
		return nil, err
	}
	attributes[systemAttrAttributeVerification] = encoded

	return json.Marshal(attributes)
}

// changedVerifiedValues returns the verified attributes whose value the write changes or removes.
func (s *entityService) changedVerifiedValues(current providers.Entity, verifiableAttributes map[string]string,
	nextAttributes json.RawMessage, entries map[string]providers.VerifiedAttribute) ([]clearedVerification, error) {
	var before, after map[string]json.RawMessage
	if len(current.Attributes) > 0 {
		if err := json.Unmarshal(current.Attributes, &before); err != nil {
			return nil, err
		}
	}

	if len(nextAttributes) > 0 {
		if err := json.Unmarshal(nextAttributes, &after); err != nil {
			return nil, err
		}
	}

	var cleared []clearedVerification
	for _, name := range slices.Sorted(maps.Keys(entries)) {
		newValue := s.verificationValue(after[name], verifiableAttributes[name])
		if s.verificationValue(before[name], verifiableAttributes[name]) == newValue {
			continue
		}

		reason := verificationValueChanged
		if newValue == "" {
			reason = verificationValueRemoved
		}

		cleared = append(cleared, clearedVerification{attribute: name, reason: reason, category: current.Category})
	}

	return cleared, nil
}

// storedContactValue returns the canonical value an attribute holds, compared as invalidation compares
// it, or empty when the attribute is not one of verifiableAttributes or holds no string.
func (s *entityService) storedContactValue(attributes json.RawMessage, verifiableAttributes map[string]string,
	attribute string) (string, error) {
	attributeType := verifiableAttributes[attribute]
	if attributeType == "" || len(attributes) == 0 {
		return "", nil
	}

	var values map[string]json.RawMessage
	if err := json.Unmarshal(attributes, &values); err != nil {
		return "", err
	}

	return s.verificationValue(values[attribute], attributeType), nil
}

// verificationValue returns the canonical form of a stored contact value, empty when it is absent or
// not a string.
func (s *entityService) verificationValue(raw json.RawMessage, attributeType string) string {
	var value string
	if json.Unmarshal(raw, &value) != nil {
		return ""
	}

	return entitytypemodel.CanonicalContactValue(attributeType, value)
}

// governedEntityOf narrows a hydrated entity to the part governance needs.
func governedEntityOf(entity providers.Entity) (*identitygovernance.GovernedEntity, error) {
	var stored identitygovernance.RuntimeAttributes
	if len(entity.RuntimeAttributes) > 0 {
		if err := json.Unmarshal(entity.RuntimeAttributes, &stored); err != nil {
			return nil, fmt.Errorf("failed to unmarshal runtime attributes: %w", err)
		}
	}
	// A lifespan end that does not parse is handed over as an error rather than failing the read, so
	// lifecycle operations such as a suspension still work. Governance gets the end in normalized UTC
	// form, empty when the lifespan does not end.
	validUntil, bounded, validUntilErr := authnprovidercm.ValidUntilOf(entity.SystemAttributes)
	storedValidUntil := ""
	if bounded {
		storedValidUntil = validUntil.Format(time.RFC3339)
	}

	return &identitygovernance.GovernedEntity{
		ID:            entity.ID,
		Category:      entity.Category,
		Type:          entity.Type,
		OUID:          entity.OUID,
		State:         entity.State,
		AccessState:   stored.AccessState,
		ValidUntil:    storedValidUntil,
		ValidUntilErr: validUntilErr,
	}, nil
}

// applyRuntimeData sets each entity's runtime state and attributes from its row, or from the row it
// starts with when it has none.
func applyRuntimeData(entities []providers.Entity, records map[string]entityRuntimeData) {
	for i := range entities {
		record, ok := records[entities[i].ID]
		if !ok {
			record = startingRuntimeData(entities[i])
		}
		entities[i].State = record.State
		entities[i].RuntimeAttributes = record.Attributes
	}
}

// startingRuntimeData is the row an entity starts with: the declarative file's state, or ACTIVE.
func startingRuntimeData(entity providers.Entity) entityRuntimeData {
	state := entity.State
	if state == "" {
		state = providers.EntityStateActive
	}
	return entityRuntimeData{ID: entity.ID, State: state, Attributes: json.RawMessage(`{}`)}
}
