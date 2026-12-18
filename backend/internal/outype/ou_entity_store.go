// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package outype

import (
	"context"
	"encoding/json"
	"errors"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/thunder-id/thunderid/internal/entity"
	"github.com/thunder-id/thunderid/internal/entitytype"
	"github.com/thunder-id/thunderid/internal/ou"
	"github.com/thunder-id/thunderid/internal/system/log"
)

// ouEntityStore keeps the entity that holds the attributes of an organization unit with a type, through the
// entity service. It lives here because the entity service imports the organization unit package.
type ouEntityStore struct {
	entityService     entity.EntityServiceInterface
	entityTypeService entitytype.EntityTypeServiceInterface
	logger            *log.Logger
}

var _ ou.OUEntityStore = (*ouEntityStore)(nil)

// newOUEntityStore creates the organization unit entity store over the entity and entity type services.
func newOUEntityStore(
	entityService entity.EntityServiceInterface, entityTypeService entitytype.EntityTypeServiceInterface,
) *ouEntityStore {
	return &ouEntityStore{
		entityService:     entityService,
		entityTypeService: entityTypeService,
		logger:            log.GetLogger().With(log.String(log.LoggerKeyComponentName, "OUEntityStore")),
	}
}

// ValidateOUEntity checks attributes against the schema of the organization unit type without writing anything.
func (s *ouEntityStore) ValidateOUEntity(ctx context.Context, ouType string,
	attributes json.RawMessage) *tidcommon.ServiceError {
	valid, svcErr := s.entityTypeService.ValidateEntity(ctx, entitytype.TypeCategoryOU, ouType, attributes, false)
	if svcErr != nil {
		return toOUEntityError(svcErr)
	}
	if !valid {
		return &ou.ErrorInvalidOUAttributes
	}
	return nil
}

// GetOUTypeOwner returns the ID of the organization unit that owns an organization unit type.
func (s *ouEntityStore) GetOUTypeOwner(ctx context.Context, ouType string) (string, *tidcommon.ServiceError) {
	ouTypeDef, svcErr := s.entityTypeService.GetEntityTypeSchema(ctx, entitytype.TypeCategoryOU, ouType)
	if svcErr != nil {
		return "", toOUEntityError(svcErr)
	}
	return ouTypeDef.OUID, nil
}

// CreateOUEntity creates the entity of an organization unit that gets a type. The entity has the organization
// unit's ID and belongs to the organization unit itself.
func (s *ouEntityStore) CreateOUEntity(ctx context.Context, ouID, projectID, ouType string,
	attributes json.RawMessage) *tidcommon.ServiceError {
	ouEntity := &providers.Entity{
		ID:         ouID,
		Category:   providers.EntityCategoryOU,
		Type:       ouType,
		OUID:       ouID,
		ProjectID:  projectID,
		Attributes: attributes,
	}
	if _, err := s.entityService.CreateEntity(ctx, ouEntity, nil, nil); err != nil {
		return s.fromEntityError(ctx, "Failed to create the organization unit entity", ouID, err)
	}
	return nil
}

// GetOUEntity returns the type and attributes of an organization unit. The type is empty when it has none.
func (s *ouEntityStore) GetOUEntity(ctx context.Context, ouID string) (
	string, json.RawMessage, *tidcommon.ServiceError) {
	ouEntity, err := s.getOUEntity(ctx, ouID)
	if err != nil {
		if errors.Is(err, entity.ErrEntityNotFound) {
			return "", nil, nil
		}
		return "", nil, s.fromEntityError(ctx, "Failed to get the organization unit entity", ouID, err)
	}
	return ouEntity.Type, ouEntity.Attributes, nil
}

// UpdateOUEntity replaces the type and attributes of an organization unit with a type, keeping the rest of its
// entity.
func (s *ouEntityStore) UpdateOUEntity(ctx context.Context, ouID, ouType string,
	attributes json.RawMessage) *tidcommon.ServiceError {
	ouEntity, err := s.getOUEntity(ctx, ouID)
	if err != nil {
		return s.fromEntityError(ctx, "Failed to get the organization unit entity", ouID, err)
	}
	ouEntity.Type = ouType
	ouEntity.Attributes = attributes
	if _, err = s.entityService.UpdateEntity(ctx, ouID, ouEntity); err != nil {
		return s.fromEntityError(ctx, "Failed to update the organization unit entity", ouID, err)
	}
	return nil
}

// DeleteOUEntity deletes the entity of an organization unit. An organization unit without one is left as is.
func (s *ouEntityStore) DeleteOUEntity(ctx context.Context, ouID string) *tidcommon.ServiceError {
	if _, err := s.getOUEntity(ctx, ouID); err != nil {
		if errors.Is(err, entity.ErrEntityNotFound) {
			return nil
		}
		return s.fromEntityError(ctx, "Failed to get the organization unit entity", ouID, err)
	}
	if err := s.entityService.DeleteEntity(ctx, ouID); err != nil && !errors.Is(err, entity.ErrEntityNotFound) {
		return s.fromEntityError(ctx, "Failed to delete the organization unit entity", ouID, err)
	}
	return nil
}

// getOUEntity returns the entity of an organization unit. An entity of another category with the same ID, such
// as a user, is reported as not found, because an organization unit without a type can share its ID with one.
func (s *ouEntityStore) getOUEntity(ctx context.Context, ouID string) (*providers.Entity, error) {
	ouEntity, err := s.entityService.GetEntity(ctx, ouID)
	if err != nil {
		return nil, err
	}
	if ouEntity.Category != providers.EntityCategoryOU {
		return nil, entity.ErrEntityNotFound
	}
	return ouEntity, nil
}

// toOUEntityError maps an entity type service error to an organization unit error. The entity type service
// logs the server errors it returns.
func toOUEntityError(svcErr *tidcommon.ServiceError) *tidcommon.ServiceError {
	if svcErr.Type == tidcommon.ClientErrorType && svcErr.Code == entitytype.ErrorEntityTypeNotFound.Code {
		return &ou.ErrorInvalidOUType
	}
	return &tidcommon.InternalServerError
}

// fromEntityError maps an entity service error to an organization unit error, logging a server failure.
func (s *ouEntityStore) fromEntityError(
	ctx context.Context, msg, ouID string, err error) *tidcommon.ServiceError {
	switch {
	case errors.Is(err, entity.ErrSchemaValidationFailed):
		return &ou.ErrorInvalidOUAttributes
	case errors.Is(err, entity.ErrAttributeConflict):
		return &ou.ErrorOUAttributeConflict
	case errors.Is(err, entity.ErrEntityNotFound):
		return &ou.ErrorOrganizationUnitNotFound
	}
	s.logger.Error(ctx, msg, log.String("ouID", ouID), log.Error(err))
	return &tidcommon.InternalServerError
}
