// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package executor defines executors that can be used during flow executions for authentication, registration
// and other purposes.
package executor

import (
	"errors"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	authnprovidermgr "github.com/thunder-id/thunderid/internal/authnprovider/manager"
	"github.com/thunder-id/thunderid/internal/entityprovider"
	"github.com/thunder-id/thunderid/internal/entitytype"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/system/log"
)

// credentialsAuthExecutor implements the ExecutorInterface for credentials-based authentication.
type credentialsAuthExecutor struct {
	providers.Executor
	identifyingExecutorInterface
	entityProvider entityprovider.EntityProviderInterface
	authnProvider  providers.AuthnProviderManager
	logger         *log.Logger
}

var _ providers.Executor = (*credentialsAuthExecutor)(nil)
var _ identifyingExecutorInterface = (*credentialsAuthExecutor)(nil)

// newCredentialsAuthExecutor creates a new instance of CredentialsAuthExecutor.
func newCredentialsAuthExecutor(
	flowFactory core.FlowFactoryInterface,
	entityProvider entityprovider.EntityProviderInterface,
	authnProvider providers.AuthnProviderManager,
) *credentialsAuthExecutor {
	defaultInputs := []providers.Input{
		{
			Identifier: userAttributeUsername,
			Type:       providers.InputTypeText,
			Required:   true,
		},
		{
			Identifier: userAttributePassword,
			Type:       providers.InputTypePassword,
			Required:   true,
		},
	}

	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "CredentialsAuthExecutor"),
		log.String(log.LoggerKeyExecutorName, ExecutorNameCredentialsAuth))

	identifyExec := newIdentifyingExecutor(ExecutorNameCredentialsAuth, defaultInputs, []providers.Input{},
		flowFactory, entityProvider, nil, nil)
	base := flowFactory.CreateExecutor(ExecutorNameCredentialsAuth, providers.ExecutorTypeAuthentication,
		defaultInputs, []providers.Input{}, &providers.ExecutorMeta{})

	return &credentialsAuthExecutor{
		Executor:                     base,
		identifyingExecutorInterface: identifyExec,
		entityProvider:               entityProvider,
		authnProvider:                authnProvider,
		logger:                       logger,
	}
}

// Execute executes the credentials authentication logic.
func (b *credentialsAuthExecutor) Execute(ctx *providers.NodeContext) (*providers.ExecutorResponse, error) {
	logger := b.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))
	logger.Debug(ctx.Context, "Executing credentials authentication executor")

	execResp := &providers.ExecutorResponse{
		AdditionalData: make(map[string]string),
		RuntimeData:    make(map[string]string),
		AuthUser:       ctx.AuthUser,
	}

	// When a userID is pre-resolved (e.g., by an IdentifyingExecutor in resolve mode),
	// only credential inputs are required — skip the identifier input check.
	hasPreResolvedUser := b.preResolvedUserID(ctx) != ""
	if hasPreResolvedUser {
		credentialInputs := b.getCredentialInputs(ctx)
		hasMissingCredentials := false
		for _, input := range credentialInputs {
			if ctx.UserInputs[input.Identifier] == "" {
				hasMissingCredentials = true
				break
			}
		}
		if hasMissingCredentials {
			execResp.Status = providers.ExecUserInputRequired
			execResp.Inputs = credentialInputs
			return execResp, nil
		}
	} else if !b.HasRequiredInputs(ctx, execResp) {
		logger.Debug(ctx.Context, "Required inputs for credentials authentication executor is not provided")
		execResp.Status = providers.ExecUserInputRequired
		return execResp, nil
	}

	// A flow saved before reserved credential types were refused on save fails authentication, as it did
	// when the authentication provider refused the type.
	if reserved := b.reservedCredentialInput(ctx); reserved != "" {
		logger.Debug(ctx.Context, "Credentials step declares a reserved credential type as an input",
			log.String("credentialType", reserved))
		execResp.Status = providers.ExecFailure
		execResp.Error = errForEntityCategory(ErrEntityAuthFailed, entitytype.TypeCategoryUser)
		return execResp, nil
	}

	// TODO: Should handle client errors here. Service should return a ServiceError and
	//  client errors should be appended as a failure.
	//  For the moment handling returned error as a authentication failure.
	err := b.authenticateUser(ctx, execResp)
	if err != nil {
		execResp.Status = providers.ExecFailure
		execResp.Error = errForEntityCategory(ErrEntityAuthFailed, entitytype.TypeCategoryUser)
		return execResp, nil
	}
	if execResp.Status == providers.ExecFailure || execResp.Status == providers.ExecUserInputRequired {
		return execResp, nil
	}
	if !execResp.AuthUser.IsAuthenticated() && !isRegistrationFlow(ctx) {
		execResp.Status = providers.ExecUserInputRequired
		if hasPreResolvedUser {
			execResp.Inputs = b.getCredentialInputs(ctx)
		} else {
			execResp.Inputs = b.GetRequiredInputs(ctx)
		}
		execResp.Error = &ErrInvalidCredentials
		return execResp, nil
	}

	execResp.Status = providers.ExecComplete

	logger.Debug(ctx.Context, "Credentials authentication executor execution completed",
		log.String("status", string(execResp.Status)),
		log.Bool("isAuthenticated", execResp.AuthUser.IsAuthenticated()))

	return execResp, nil
}

// getCredentialInputs returns the sensitive (credential) inputs from the node's required inputs.
func (b *credentialsAuthExecutor) getCredentialInputs(ctx *providers.NodeContext) []providers.Input {
	var credentials []providers.Input
	for _, input := range b.GetRequiredInputs(ctx) {
		if input.IsSensitive() {
			credentials = append(credentials, input)
		}
	}
	return credentials
}

// retryInputs returns the inputs a failed attempt asks for again: the credentials only when the user is already
// known, as on the first ask, and every required input otherwise.
func (b *credentialsAuthExecutor) retryInputs(ctx *providers.NodeContext) []providers.Input {
	if b.preResolvedUserID(ctx) != "" {
		return b.getCredentialInputs(ctx)
	}
	return b.GetRequiredInputs(ctx)
}

// preResolvedUserID returns the user an earlier step of this flow identified, or else the user the request names,
// so a flow the request calls checks the credentials of that user only.
func (b *credentialsAuthExecutor) preResolvedUserID(ctx *providers.NodeContext) string {
	if userID := ctx.RuntimeData[userAttributeUserID]; userID != "" {
		return userID
	}
	return ctx.RuntimeData[common.RuntimeKeyRequestedSubjectID]
}

// reservedCredentialInput returns the reserved credential type a credential input names, which would let the
// user select that mechanism, or "" when none does.
func (b *credentialsAuthExecutor) reservedCredentialInput(ctx *providers.NodeContext) string {
	for _, input := range b.getCredentialInputs(ctx) {
		if authnprovidercm.IsReservedCredentialType(input.Identifier) {
			return input.Identifier
		}
	}
	return ""
}

// authenticateUser perform authentication based on the provided identifying and
// credential attributes and returns the authenticated user details.
func (b *credentialsAuthExecutor) authenticateUser(ctx *providers.NodeContext,
	execResp *providers.ExecutorResponse) error {
	logger := b.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))

	userIdentifiers := map[string]interface{}{}
	userCredentials := map[string]interface{}{}

	// When a userID is pre-resolved, use it as the identifier for authentication.
	if userID := b.preResolvedUserID(ctx); userID != "" {
		userIdentifiers[userAttributeUserID] = userID
	}

	for _, inputData := range b.GetRequiredInputs(ctx) {
		if value, ok := ctx.UserInputs[inputData.Identifier]; ok {
			if inputData.IsSensitive() {
				userCredentials[inputData.Identifier] = value
			} else {
				userIdentifiers[inputData.Identifier] = value
			}
		}
	}

	// For registration flows, only check if user exists.
	if isRegistrationFlow(ctx) {
		_, err := b.IdentifyEntity(ctx.Context, userIdentifiers, execResp, entitytype.TypeCategoryUser)
		if err != nil {
			return err
		}
		if execResp.Status == providers.ExecFailure {
			if execResp.Error != nil && execResp.Error.Code == ErrEntityNotFound.Code {
				logger.Debug(ctx.Context,
					"User not found for the provided attributes. Proceeding with registration flow.")
				execResp.Status = providers.ExecComplete
				return nil
			}
			return nil
		}
		// User found - fail registration.
		execResp.Status = providers.ExecFailure
		execResp.Error = errForEntityCategory(ErrEntityAlreadyExists, entitytype.TypeCategoryUser)
		return nil
	}

	// For authentication flows, call Authenticate directly.
	metadata := core.BuildProviderMetadata(ctx)
	authUser, authenticatedClaims, svcErr := b.authnProvider.AuthenticateUser(ctx.Context, userIdentifiers,
		userCredentials, nil, metadata, execResp.AuthUser)
	execResp.AuthUser = authUser
	if svcErr != nil {
		// A stated hold re-prompts with its own message on the sign-in page.
		if stated := statedHold(svcErr); stated != nil {
			b.logger.Debug(ctx.Context, "Authentication refused by a stated hold",
				log.String(log.LoggerKeyExecutionID, ctx.ExecutionID), log.String("errorCode", stated.Code))
			execResp.Status = providers.ExecUserInputRequired
			execResp.Inputs = b.retryInputs(ctx)
			execResp.Error = stated
			return nil
		}

		if svcErr.Type == tidcommon.ClientErrorType {
			execResp.Status = providers.ExecUserInputRequired
			execResp.Inputs = b.retryInputs(ctx)

			switch svcErr.Code {
			case authnprovidermgr.ErrorUserNotFound.Code:
				execResp.Error = errForEntityCategory(ErrEntityNotFound, entitytype.TypeCategoryUser)
			case authnprovidermgr.ErrorAuthenticationFailed.Code:
				execResp.Error = &ErrInvalidCredentials
			default:
				execResp.Error = errForEntityCategory(ErrEntityAuthFailed, entitytype.TypeCategoryUser)
			}

			return nil
		}

		logger.Error(ctx.Context, "Failed to authenticate user",
			log.String("errorCode", svcErr.Code), log.String("errorDescription", svcErr.ErrorDescription.DefaultValue))
		return errors.New("failed to authenticate user")
	}
	for key, value := range authenticatedClaims {
		if strVal, ok := value.(string); ok {
			execResp.RuntimeData[key] = strVal
		}
	}

	return nil
}
