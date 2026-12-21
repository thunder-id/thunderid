// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"context"
	"fmt"

	"github.com/thunder-id/thunderid/internal/entityprovider"
	"github.com/thunder-id/thunderid/internal/entitytype"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// attributeUniquenessValidator checks whether values supplied for unique schema attributes
// are already held by an existing entity.  It is intended to be placed in a flow immediately
// after a prompt node so that conflicts can be reported with the specific attribute name
// before any creation executor runs.
type attributeUniquenessValidator struct {
	providers.Executor
	entityTypeService entitytype.EntityTypeServiceInterface
	entityProvider    entityprovider.EntityProviderInterface
	authnProvider     providers.AuthnProviderManager
	logger            *log.Logger
}

// newAttributeUniquenessValidator creates a new instance of attributeUniquenessValidator.
func newAttributeUniquenessValidator(
	flowFactory core.FlowFactoryInterface,
	entityTypeService entitytype.EntityTypeServiceInterface,
	entityProvider entityprovider.EntityProviderInterface,
	authnProvider providers.AuthnProviderManager,
) *attributeUniquenessValidator {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, ExecutorNameAttributeUniquenessValidator))
	prerequisites := []providers.Input{
		{
			Identifier: categoryNameKey,
			Required:   true,
		},
		{
			Identifier: categoryTypeKey,
			Required:   true,
		},
	}
	base := flowFactory.CreateExecutor(ExecutorNameAttributeUniquenessValidator, providers.ExecutorTypeUtility,
		[]providers.Input{}, prerequisites, &providers.ExecutorMeta{})
	return &attributeUniquenessValidator{
		Executor:          base,
		entityTypeService: entityTypeService,
		entityProvider:    entityProvider,
		authnProvider:     authnProvider,
		logger:            logger,
	}
}

// Execute iterates over the unique attributes defined in the entity type and checks whether
// any value already present in UserInputs belongs to an existing entity.
// Returns ExecUserInputRequired (triggering onIncomplete routing) with the specific attribute
// named in the structured error when a conflict is detected, or ExecComplete when all values are free.
func (e *attributeUniquenessValidator) Execute(ctx *providers.NodeContext) (*providers.ExecutorResponse, error) {
	logger := e.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))
	logger.Debug(ctx.Context, "Executing uniqueness checker executor")

	execResp := &providers.ExecutorResponse{
		AdditionalData: make(map[string]string),
		RuntimeData:    make(map[string]string),
	}

	if !e.ValidatePrerequisites(ctx, execResp, e.authnProvider) {
		return execResp, nil
	}

	categoryName := ctx.RuntimeData[categoryNameKey]
	entityType := ctx.RuntimeData[categoryTypeKey]
	if categoryName == "" || entityType == "" {
		logger.Debug(ctx.Context, "No category or entity type in runtime data, nothing to check uniqueness against")
		execResp.Status = providers.ExecComplete
		return execResp, nil
	}

	category := entitytype.TypeCategory(categoryName)
	if !category.IsValid() {
		return nil, fmt.Errorf("invalid category: %s", category)
	}

	svcCtx := security.WithRuntimeContext(ctx.Context)
	uniqueAttrs, svcErr := e.entityTypeService.GetUniqueAttributes(svcCtx, category, entityType)
	if svcErr != nil {
		return nil, fmt.Errorf("failed to retrieve unique attributes from schema for %s type %s: %s",
			category, entityType, svcErr.Error.DefaultValue)
	}

	ouID, err := e.targetOUID(svcCtx, ctx, category, entityType)
	if err != nil {
		return nil, err
	}

	// A holder outside the sign-in boundary must still be found.
	identifyCtx := security.WithRuntimeContext(context.Background())
	for _, attr := range uniqueAttrs {
		value, exists := ctx.UserInputs[attr]
		if !exists || value == "" {
			continue
		}

		taken, svcErr := e.entityProvider.IsAttributeValueTaken(identifyCtx,
			providers.EntityCategory(category), entityType, ouID, attr, value)
		if svcErr != nil {
			return nil, fmt.Errorf("failed to check uniqueness for attribute %s: %s", attr, svcErr.Message)
		}

		if taken {
			logger.Debug(ctx.Context, "Unique attribute conflict detected", log.String("attribute", attr))
			execResp.Status = providers.ExecUserInputRequired
			execResp.Error = errAttributeNotUniqueFor(attr, category)
			// Ask for the value again: a dynamic prompt only offers inputs that are still missing.
			delete(ctx.UserInputs, attr)
			execResp.RuntimeData[attr] = ""
			execResp.Inputs = []providers.Input{e.reaskInput(svcCtx, category, entityType, attr)}
			execResp.ForwardedData = map[string]interface{}{common.ForwardedDataKeyInputs: execResp.Inputs}
			return execResp, nil
		}
	}

	execResp.Status = providers.ExecComplete
	return execResp, nil
}

// reaskInput builds the input that asks for a conflicting value again. It takes the display name, type
// and choices from the schema attribute when the schema has it, and is a plain required text input otherwise.
// targetOUID returns the organization unit the entity is provisioned into, which bounds uniqueness: the unit
// a resolver recorded, else the entity type's own unit.
func (e *attributeUniquenessValidator) targetOUID(svcCtx context.Context, ctx *providers.NodeContext,
	category entitytype.TypeCategory, entityType string) (string, error) {
	if ouID := ctx.RuntimeData[ouIDKey]; ouID != "" {
		return ouID, nil
	}
	if ouID := ctx.RuntimeData[defaultOUIDKey]; ouID != "" {
		return ouID, nil
	}
	typ, svcErr := e.entityTypeService.GetEntityTypeByHandle(svcCtx, category, entityType)
	if svcErr != nil {
		return "", fmt.Errorf("failed to retrieve %s type %s: %s", category, entityType, svcErr.Error.DefaultValue)
	}
	return typ.OUID, nil
}

func (e *attributeUniquenessValidator) reaskInput(ctx context.Context, category entitytype.TypeCategory,
	entityType, attr string) providers.Input {
	input := providers.Input{Identifier: attr, Type: providers.InputTypeText, Required: true}
	attrs, svcErr := e.entityTypeService.GetAttributes(ctx, category, entityType,
		entitytype.AttributeFilter{AllowNonCredential: true})
	if svcErr != nil {
		return input
	}
	for _, schemaAttr := range attrs {
		if schemaAttr.Attribute != attr {
			continue
		}
		input.DisplayName = schemaAttr.DisplayName
		input.Type = inputTypeForSchemaType(schemaAttr.Type)
		if len(schemaAttr.Enum) > 0 {
			input.Type = providers.InputTypeSelect
			input.Options = schemaAttr.Enum
			input.Ref = attr
		}
		break
	}
	return input
}
