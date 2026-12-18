// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package entityprovider

import (
	"context"
	"encoding/json"

	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// EntityProviderInterface defines the boundary contract between the gateway layer and the
// directory layer for entity operations.
type EntityProviderInterface interface {
	// IdentifyEntity resolves an entity ID from indexed attribute filters (e.g., email, clientId).
	IdentifyEntity(ctx context.Context, filters map[string]interface{}) (*string, *EntityProviderError)

	// SearchEntities searches for all entities matching the given filters.
<<<<<<< HEAD
	SearchEntities(ctx context.Context, filters map[string]interface{}) ([]*providers.Entity, *EntityProviderError)

	// GetLinkedEntities returns the entities linked to a subject at a connection, with OUHandle set.
	GetLinkedEntities(ctx context.Context, idpID, sub string) ([]*providers.Entity, *EntityProviderError)
=======
	SearchEntities(
		ctx context.Context, filters map[string]interface{},
	) ([]*providers.Entity, *EntityProviderError)
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	// GetEntity retrieves an entity by ID. Credentials are never returned.
	GetEntity(ctx context.Context, entityID string) (*providers.Entity, *EntityProviderError)

<<<<<<< HEAD
	// GetEntityProfile retrieves an entity's profile by ID, without its runtime state. State is empty.
	// Use it whenever the caller does not need the entity's status.
	GetEntityProfile(ctx context.Context, entityID string) (*providers.Entity, *EntityProviderError)
=======
	// CreateEntity creates a new entity.
	CreateEntity(ctx context.Context, entity *providers.Entity,
		systemCredentials json.RawMessage) (*providers.Entity, *EntityProviderError)

	// UpdateEntity updates an existing entity's core fields.
	UpdateEntity(
		ctx context.Context, entityID string, entity *providers.Entity,
	) (*providers.Entity, *EntityProviderError)

	// DeleteEntity deletes an entity by ID. Cascades to identifiers.
	DeleteEntity(ctx context.Context, entityID string) *EntityProviderError
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	// UpdateCredentials updates schema-defined credentials for an entity.
	UpdateCredentials(ctx context.Context, entityID string,
		credentials json.RawMessage) *EntityProviderError

	// UpdateAttributes updates schema-defined attributes for an entity.
	UpdateAttributes(ctx context.Context, entityID string,
		attributes json.RawMessage) *EntityProviderError

	// UpdateSystemAttributes updates system-managed attributes for an entity.
	UpdateSystemAttributes(ctx context.Context, entityID string,
		attributes json.RawMessage) *EntityProviderError

	// UpdateSystemCredentials updates system-managed credentials for an entity.
	UpdateSystemCredentials(ctx context.Context, entityID string,
		credentials json.RawMessage) *EntityProviderError

<<<<<<< HEAD
=======
	// SyncFederatedEntity writes what a federated sign-in syncs to a returning entity, and returns the
	// attributes written.
	SyncFederatedEntity(
		ctx context.Context, entityID string, sync providers.FederatedEntitySync,
	) (map[string]interface{}, *EntityProviderError)

>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	// GetTransitiveEntityGroups retrieves all groups an entity belongs to, including inherited groups.
	GetTransitiveEntityGroups(ctx context.Context, entityID string) ([]providers.EntityGroup, *EntityProviderError)

	// GetTransitiveGroupAncestors resolves the ancestor chain of a single group.
	GetTransitiveGroupAncestors(ctx context.Context, groupID string) ([]string, *EntityProviderError)

	// ValidateEntityIDs validates that the given entity IDs exist. Returns IDs that are invalid.
	ValidateEntityIDs(ctx context.Context, entityIDs []string) ([]string, *EntityProviderError)

	// GetEntitiesByIDs retrieves multiple entities by their IDs.
	GetEntitiesByIDs(ctx context.Context, entityIDs []string) ([]providers.Entity, *EntityProviderError)

	// GetEntityListCount returns the total number of entities in the given category.
	GetEntityListCount(
		ctx context.Context, category providers.EntityCategory, filters map[string]interface{},
	) (int, *EntityProviderError)

	// GetEntityList returns a page of entities in the given category.
	GetEntityList(ctx context.Context, category providers.EntityCategory, limit, offset int,
		filters map[string]interface{}) ([]providers.Entity, *EntityProviderError)
}
