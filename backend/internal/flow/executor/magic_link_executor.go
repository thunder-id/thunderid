// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"errors"
	"fmt"
	"slices"
	"strconv"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/thunder-id/thunderid/internal/authn/magiclink"
	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	authnprovidermgr "github.com/thunder-id/thunderid/internal/authnprovider/manager"
	"github.com/thunder-id/thunderid/internal/entityprovider"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/system/jose/jwt"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/utils"
)

// magicLinkExecutor implements the ExecutorInterface for Magic Link authentication.
type magicLinkExecutor struct {
	providers.Executor
	identifyingExecutorInterface
	entityProvider   entityprovider.EntityProviderInterface
	magicLinkService magiclink.MagicLinkAuthnServiceInterface
	authnProvider    providers.AuthnProviderManager
	accessGuard      *accessGuard
	logger           *log.Logger
}

var _ providers.Executor = (*magicLinkExecutor)(nil)
var _ identifyingExecutorInterface = (*magicLinkExecutor)(nil)

// newMagicLinkExecutorResponse creates a new instance of ExecutorResponse for Magic Link authentication.
func newMagicLinkExecutorResponse() *providers.ExecutorResponse {
	return &providers.ExecutorResponse{
		AdditionalData: make(map[string]string),
		RuntimeData:    make(map[string]string),
		ForwardedData:  make(map[string]interface{}),
	}
}

// newMagicLinkExecutor creates a new instance of MagicLinkExecutor.
func newMagicLinkExecutor(
	flowFactory core.FlowFactoryInterface,
	magicLinkService magiclink.MagicLinkAuthnServiceInterface,
	authnProvider providers.AuthnProviderManager,
	entityProvider entityprovider.EntityProviderInterface,
	accessGuard *accessGuard,
) *magicLinkExecutor {
	defaultInputs := []providers.Input{{
		Ref:        "magic_link_token_input",
		Identifier: userInputMagicLinkToken,
		Type:       providers.InputTypeHidden,
		Required:   true,
	}}
	var prerequisites []providers.Input

	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "MagicLinkExecutor"),
		log.String(log.LoggerKeyExecutorName, ExecutorNameMagicLink))

	identifyExec := newIdentifyingExecutor(ExecutorNameMagicLink, defaultInputs, prerequisites,
		flowFactory, entityProvider, nil, nil)
	base := flowFactory.CreateExecutor(ExecutorNameMagicLink, providers.ExecutorTypeAuthentication,
		defaultInputs, prerequisites, &providers.ExecutorMeta{
			SupportedModes: []string{ExecutorModeGenerate, ExecutorModeVerify},
			SupportedProperties: []providers.ExecutorSupportedProperties{
				{Property: propertyKeyTokenExpiry},
				{Property: propertyKeyMagicLinkURL},
			},
		})

	return &magicLinkExecutor{
		Executor:                     base,
		identifyingExecutorInterface: identifyExec,
		entityProvider:               entityProvider,
		magicLinkService:             magicLinkService,
		authnProvider:                authnProvider,
		accessGuard:                  accessGuard,
		logger:                       logger,
	}
}

// Execute executes the Magic Link authentication logic.
func (m *magicLinkExecutor) Execute(ctx *providers.NodeContext) (*providers.ExecutorResponse, error) {
	logger := m.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))
	logger.Debug(ctx.Context, "Executing Magic Link authentication executor")

	execResp := newMagicLinkExecutorResponse()
	execResp.AuthUser = ctx.AuthUser

	if !m.ValidatePrerequisites(ctx, execResp, m.authnProvider) {
		logger.Debug(ctx.Context, "Prerequisites not met for Magic Link authentication executor")
		return execResp, nil
	}

	switch ctx.ExecutorMode {
	case ExecutorModeGenerate:
		return m.executeGenerate(ctx)
	case ExecutorModeVerify:
		return m.executeVerify(ctx)
	default:
		return execResp, fmt.Errorf("invalid executor mode: %s", ctx.ExecutorMode)
	}
}

// GetExecutionPolicy returns the execution policy for the given mode.
// The verify mode skips challenge token validation because the magicLink token itself serves as the challenge.
func (m *magicLinkExecutor) GetExecutionPolicy(mode string) *providers.ExecutionPolicy {
	if mode == ExecutorModeVerify {
		return &providers.ExecutionPolicy{
			SkipChallengeValidation: true,
			AllowSegmentRestart:     false,
		}
	}
	return nil
}

// executeGenerate handles the generation of the magic link
func (m *magicLinkExecutor) executeGenerate(ctx *providers.NodeContext) (*providers.ExecutorResponse, error) {
	logger := m.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))
	execResp, err := m.InitiateMagicLink(ctx, logger)
	if err != nil {
		return execResp, err
	}
	logger.Debug(ctx.Context, "Magic link generation completed",
		log.String("status", string(execResp.Status)))
	return execResp, nil
}

// InitiateMagicLink performs the core logic for generating a magic link
func (m *magicLinkExecutor) InitiateMagicLink(ctx *providers.NodeContext,
	logger *log.Logger) (*providers.ExecutorResponse, error) {
	execResp := newMagicLinkExecutorResponse()
	execResp.AuthUser = ctx.AuthUser
	isRegistration := isRegistrationFlow(ctx)
	selfFlowUser := ctx.GetSelfFlowUser()
	// A registration link goes to a submitted address, which a self flow never sends to.
	if isRegistration && selfFlowUser != "" {
		logger.Debug(ctx.Context, "Registration magic link refused in a flow a self flow called")
		execResp.Status = providers.ExecFailure
		execResp.Error = &ErrMagicLinkGeneration
		return execResp, nil
	}
	searchAttrs := m.buildUserSearchAttributes(ctx)

	// 1. Resolve the destination attribute name
	destAttr := m.resolveDestinationAttribute(ctx)

	// 2. Look for the destination value using the attribute name
	destValue := utils.ConvertInterfaceValueToString(searchAttrs[destAttr])
	var subject string

	if isRegistration {
		execResp.RuntimeData[common.RuntimeKeyMagicLinkDestinationAttribute] = destAttr
		if destValue == "" {
			return execResp, fmt.Errorf("%s is required for magic link registration", destAttr)
		}
		userID, identifyErr := m.IdentifyEntity(ctx.Context, searchAttrs, execResp, categoryUnscoped)
		if identifyErr != nil {
			return execResp, fmt.Errorf("failed to identify user: %w", identifyErr)
		}
		if userID != nil && *userID != "" {
			// ANTI-ENUMERATION: Pretend it succeeded but skip sending the magic link.
			logger.Debug(ctx.Context,
				"Registration attempted for existing user. Skipping delivery to prevent enumeration.")
			execResp.RuntimeData[common.RuntimeKeySkipDelivery] = dataValueTrue
			execResp.Status = providers.ExecComplete
			return execResp, nil
		}
		subject = destValue
	} else {
		userID := selfFlowUser
		if userID == "" && ctx.AuthUser.IsAuthenticated() {
			userID = m.GetUserIDFromContext(ctx, execResp, m.authnProvider)
			if userID == "" {
				return execResp, errors.New("user ID is empty in the context")
			}
		} else if userID == "" {
			identifiedUserID, providerErr := m.entityProvider.IdentifyEntity(ctx.Context, searchAttrs)
			if providerErr != nil || identifiedUserID == nil || *identifiedUserID == "" {
				logger.Debug(ctx.Context, "User not found, completing without delivery for anti-enumeration")
				execResp.RuntimeData[common.RuntimeKeySkipDelivery] = dataValueTrue
				execResp.Status = providers.ExecComplete
				return execResp, nil
			}
			userID = *identifiedUserID
		}
		// A refusal that names no hold answers as an unknown user does: delivery is skipped and the step
		// succeeds.
		withheld, stated, fault := m.accessGuard.heldAtDispatch(ctx.Context, userID,
			providers.AuthenticationMethodMagicLink, challengeFlowType(ctx), logger)
		if fault != nil {
			// Answered as a failed user lookup.
			execResp.RuntimeData[common.RuntimeKeySkipDelivery] = dataValueTrue
			execResp.Status = providers.ExecComplete
			return execResp, nil
		}
		if withheld {
			if stated != nil {
				execResp.Status = providers.ExecFailure
				execResp.Error = stated
				return execResp, nil
			}
			execResp.RuntimeData[common.RuntimeKeySkipDelivery] = dataValueTrue
			execResp.Status = providers.ExecComplete
			return execResp, nil
		}

		// A self flow's user stays unidentified until the link is verified.
		if selfFlowUser == "" {
			execResp.RuntimeData[userAttributeUserID] = userID
		}
		subject = userID
	}

	claims := map[string]interface{}{"executionId": ctx.ExecutionID}

	expirySeconds := m.getTokenExpiry(ctx)
	magicLinkURL := m.getMagicLinkURL(ctx)

	queryParams := map[string]string{
		"id":            ctx.ExecutionID,
		"applicationId": ctx.Application.ID,
		"type":          string(ctx.FlowType),
	}

	generatedURL, svcErr := m.magicLinkService.GenerateMagicLink(
		ctx.Context, subject, expirySeconds, queryParams, claims, magicLinkURL)

	if svcErr != nil {
		if svcErr.Type == tidcommon.ClientErrorType {
			execResp.Status = providers.ExecFailure
			execResp.Error = &ErrMagicLinkGeneration
			return execResp, nil
		}
		return execResp, errors.New("failed to generate magic link")
	}

	if isRegistration {
		execResp.RuntimeData[destAttr] = destValue
	}
	// An earlier skipped attempt in this flow left the flag set; this link is delivered.
	if ctx.RuntimeData[common.RuntimeKeySkipDelivery] == dataValueTrue {
		execResp.RuntimeData[common.RuntimeKeySkipDelivery] = ""
	}

	execResp.ForwardedData[common.ForwardedDataKeyTemplateData] = map[string]interface{}{
		"magicLink":  generatedURL,
		"expiryTime": utils.FormatExpiryDuration(expirySeconds),
		"appName":    ctx.Application.Name,
	}

	execResp.Status = providers.ExecComplete
	return execResp, nil
}

// getTokenExpiry returns the magic link token expiry in seconds from node properties,
// falling back to the default if not configured or invalid.
func (m *magicLinkExecutor) getTokenExpiry(ctx *providers.NodeContext) int64 {
	if ctx.NodeProperties != nil {
		if val, ok := ctx.NodeProperties[propertyKeyTokenExpiry]; ok {
			if str := utils.ConvertInterfaceValueToString(val); str != "" {
				if parsed, err := strconv.ParseInt(str, 10, 64); err == nil && parsed > 0 {
					return parsed
				}
			}
		}
	}

	return int64(magiclink.DefaultExpirySeconds)
}

// getMagicLinkURL returns the magic link URL prefix from node properties,
// returning nil if not configured.
func (m *magicLinkExecutor) getMagicLinkURL(ctx *providers.NodeContext) string {
	if ctx.NodeProperties != nil {
		if val, ok := ctx.NodeProperties[propertyKeyMagicLinkURL]; ok {
			if str, valid := val.(string); valid && str != "" {
				return str
			}
		}
	}
	return ""
}

// buildUserSearchAttributes collects search attributes from node inputs,
// looking in user inputs, runtime data, and forwarded data.
func (m *magicLinkExecutor) buildUserSearchAttributes(ctx *providers.NodeContext) map[string]interface{} {
	attrs := make(map[string]interface{})
	identifiers := make(map[string]struct{})

	for _, input := range ctx.NodeInputs {
		if isSearchableIdentifier(input.Identifier) {
			identifiers[input.Identifier] = struct{}{}
		}
	}

	if len(identifiers) == 0 {
		for key, value := range ctx.UserInputs {
			if value != "" && isSearchableIdentifier(key) {
				identifiers[key] = struct{}{}
			}
		}
	}

	for identifier := range identifiers {
		if value, ok := ctx.UserInputs[identifier]; ok && value != "" {
			attrs[identifier] = value
		}
	}

	return attrs
}

// isSearchableIdentifier checks if an identifier is searchable.
func isSearchableIdentifier(identifier string) bool {
	if identifier == "" {
		return false
	}

	if slices.Contains(nonSearchableInputs, identifier) {
		return false
	}

	return true
}

// executeVerify handles the verification of the magic link token
func (m *magicLinkExecutor) executeVerify(ctx *providers.NodeContext) (*providers.ExecutorResponse, error) {
	logger := m.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))
	execResp := newMagicLinkExecutorResponse()
	execResp.AuthUser = ctx.AuthUser

	if !m.HasRequiredInputs(ctx, execResp) {
		logger.Debug(ctx.Context, "Required inputs for Magic Link verification are not provided")
		execResp.Status = providers.ExecUserInputRequired
		return execResp, nil
	}

	token := ctx.UserInputs[userInputMagicLinkToken]

	subjectAttribute := ""
	if isRegistrationFlow(ctx) {
		subjectAttribute = ctx.RuntimeData[common.RuntimeKeyMagicLinkDestinationAttribute]
		if subjectAttribute == "" {
			return execResp, errors.New("magic link destination attribute missing from runtime data")
		}
	}

	creds := map[string]interface{}{
		authnprovidercm.CredentialTypeMagicLink: map[string]interface{}{
			"token":            token,
			"subjectAttribute": subjectAttribute,
		},
	}

	newAuthUser, authenticatedClaims, svcErr := m.authnProvider.AuthenticateUser(
		ctx.Context, nil, creds, nil, nil, execResp.AuthUser)
	execResp.AuthUser = newAuthUser
	if svcErr != nil {
		// A stated hold fails the step, as a failed verification does.
		if stated := statedHold(svcErr); stated != nil {
			execResp.Status = providers.ExecFailure
			execResp.Error = stated
			return execResp, nil
		}
		if svcErr.Code == authnprovidermgr.ErrorAuthenticationFailed.Code {
			execResp.Status = providers.ExecFailure
			execResp.Error = svcErr
			return execResp, nil
		}
		if svcErr.Code == authnprovidermgr.ErrorSubjectNotAllowed.Code {
			logger.Debug(ctx.Context, "Magic link refused for a subject the flow does not accept")
			execResp.Status = providers.ExecFailure
			execResp.Error = errForEntityCategory(ErrEntityAuthFailed, categoryUnscoped)
			return execResp, nil
		}
		return execResp, fmt.Errorf("failed to verify magic link: %s", svcErr.ErrorDescription.DefaultValue)
	}
	for key, value := range authenticatedClaims {
		execResp.RuntimeData[key] = utils.ConvertInterfaceValueToString(value)
	}

	tokenJTI, execErr := m.validateFlowClaims(ctx, token, logger)
	if execErr != nil {
		execResp.Status = providers.ExecFailure
		execResp.Error = execErr
		return execResp, nil
	}
	execResp.RuntimeData[common.RuntimeKeyMagicLinkUsedJti] = tokenJTI

	execResp.Status = providers.ExecComplete
	logger.Debug(ctx.Context, "Magic link verify completed successfully")
	return execResp, nil
}

// validateFlowClaims checks executionId and JTI claims in the magic link JWT token.
// These are flow-specific concerns and not part of the auth provider contract.
func (m *magicLinkExecutor) validateFlowClaims(ctx *providers.NodeContext,
	token string, logger *log.Logger) (string, *tidcommon.ServiceError) {
	payload, decodeErr := jwt.DecodeJWTPayload(token)
	if decodeErr != nil {
		logger.Debug(ctx.Context, "Failed to decode magic link token", log.Error(decodeErr))
		return "", &ErrInvalidMagicLinkToken
	}

	executionIDClaim := utils.ConvertInterfaceValueToString(payload["executionId"])
	if executionIDClaim == "" || executionIDClaim != ctx.ExecutionID {
		logger.Debug(ctx.Context, "Magic link token executionId mismatch")
		return "", &ErrInvalidMagicLinkToken
	}

	jtiClaim := utils.ConvertInterfaceValueToString(payload["jti"])
	if jtiClaim == "" {
		return "", &ErrInvalidMagicLinkToken
	}
	if usedJti, exists := ctx.RuntimeData[common.RuntimeKeyMagicLinkUsedJti]; exists && usedJti == jtiClaim {
		logger.Debug(ctx.Context, "Magic link token has already been used", log.String("jti", jtiClaim))
		return "", &ErrInvalidMagicLinkToken
	}

	logger.Debug(ctx.Context, "Magic link token validated successfully")
	return jtiClaim, nil
}

// resolveDestinationAttribute infers the destination attribute from the first configured node input.
// Falls back to "email" if none is configured or if the first input is invalid.
func (m *magicLinkExecutor) resolveDestinationAttribute(ctx *providers.NodeContext) string {
	// Explicitly check ONLY the first input (index 0) to prevent multi-input ambiguity
	if len(ctx.NodeInputs) > 0 {
		firstInput := ctx.NodeInputs[0]
		if isSearchableIdentifier(firstInput.Identifier) {
			return firstInput.Identifier
		}
	}

	// Fallback to email
	return common.AttributeEmail
}
