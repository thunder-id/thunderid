// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"context"
	"fmt"
	"strconv"

	"github.com/thunder-id/thunderid/internal/authn/otp"
	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	authnprovidermgr "github.com/thunder-id/thunderid/internal/authnprovider/manager"
	"github.com/thunder-id/thunderid/internal/entityprovider"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	notifcommon "github.com/thunder-id/thunderid/internal/notification/common"
	"github.com/thunder-id/thunderid/internal/system/log"
	systemutils "github.com/thunder-id/thunderid/internal/system/utils"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// otpExecutor handles channel-agnostic OTP generation and verification.
// Generate mode: identifies the user, generates an OTP session token, and forwards
// the plaintext OTP via ForwardedData to a downstream sender executor.
// Verify mode: validates the OTP code against the session token and authenticates the user.
type otpExecutor struct {
	providers.Executor
	entityProvider entityprovider.EntityProviderInterface
	otpService     otp.OTPAuthnServiceInterface
	authnProvider  providers.AuthnProviderManager
	accessGuard    *accessGuard
	logger         *log.Logger
}

// newOTPExecutor creates a new instance of otpExecutor.
func newOTPExecutor(
	flowFactory core.FlowFactoryInterface,
	otpService otp.OTPAuthnServiceInterface,
	authnProvider providers.AuthnProviderManager,
	entityProvider entityprovider.EntityProviderInterface,
	accessGuard *accessGuard,
) *otpExecutor {
	defaultInputs := []providers.Input{
		{
			Ref:        "otp_input",
			Identifier: userInputOTP,
			Type:       providers.InputTypeOTP,
			Required:   true,
		},
	}
	prerequisites := []providers.Input{
		{
			Identifier: common.RuntimeKeyOTPSessionToken,
			Type:       providers.InputTypeHidden,
			Required:   true,
		},
	}

	logger := log.GetLogger().With(
		log.String(log.LoggerKeyComponentName, "OTPExecutor"),
		log.String(log.LoggerKeyExecutorName, ExecutorNameOTPExecutor),
	)

	base := flowFactory.CreateExecutor(ExecutorNameOTPExecutor, providers.ExecutorTypeAuthentication,
		defaultInputs, prerequisites, &providers.ExecutorMeta{
			SupportedModes: []string{
				ExecutorModeGenerate,
				ExecutorModeVerify,
			},
			SupportedProperties: []providers.ExecutorSupportedProperties{
				{Property: common.NodePropertyMaxAttempts},
				{Property: propertyKeyOTPLength},
				{Property: propertyKeyOTPUseNumericOnly},
				{Property: propertyKeyOTPValidityPeriodSeconds},
			},
		})

	return &otpExecutor{
		Executor:       base,
		entityProvider: entityProvider,
		otpService:     otpService,
		authnProvider:  authnProvider,
		accessGuard:    accessGuard,
		logger:         logger,
	}
}

// Execute dispatches to generate or verify mode based on ctx.ExecutorMode.
func (e *otpExecutor) Execute(ctx *providers.NodeContext) (*providers.ExecutorResponse, error) {
	logger := e.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))
	logger.Debug(ctx.Context, "Executing OTP executor")

	execResp := &providers.ExecutorResponse{
		AdditionalData: make(map[string]string),
		RuntimeData:    make(map[string]string),
		ForwardedData:  make(map[string]interface{}),
		AuthUser:       ctx.AuthUser,
	}

	switch ctx.ExecutorMode {
	case ExecutorModeGenerate:
		return e.executeGenerate(ctx, execResp)
	case ExecutorModeVerify:
		return e.executeVerify(ctx, execResp)
	default:
		return execResp, fmt.Errorf("invalid executor mode: %s", ctx.ExecutorMode)
	}
}

// executeGenerate identifies the user from declared node inputs, generates an OTP, and
// forwards the session token and plaintext OTP value to downstream sender executors via ForwardedData.
//
// For authentication flows the recipient is the resolved userID. For registration flows
// the user does not exist yet, so when identification fails the first phone or email nodeInput
// attribute value is used directly as the recipient.
func (e *otpExecutor) executeGenerate(ctx *providers.NodeContext,
	execResp *providers.ExecutorResponse) (*providers.ExecutorResponse, error) {
	logger := e.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))

	proof, err := pinnedVerificationEvidence(ctx)
	if err != nil {
		return execResp, err
	}

	attemptCount, err := e.validateAttempts(ctx, execResp, logger)
	if err != nil {
		return execResp, err
	}
	if execResp.Status == providers.ExecFailure {
		return execResp, nil
	}

	userID, err := e.resolveUserID(ctx, execResp)
	if err != nil {
		return execResp, err
	}

	recipient := userID
	recipientAttr := authnprovidercm.UserAttributeUserID
	heldSubject := userID

	// No user was identified, so execResp already asks for input or carries the failure.
	if recipient == "" {
		destAttr, destValue := e.resolveOTPDestination(ctx)
		if !isRegistrationFlow(ctx) {
			logger.Debug(ctx.Context, "OTP generate: user not found, non-registration flow — aborting")
			// A destination only a claim supplies names no user, and asking for it again would loop,
			// since the prompt treats the claim as already supplied. An input the claims do not
			// supply can still name the user, so it is asked for.
			if execResp.Status == providers.ExecUserInputRequired && destValue != "" &&
				!e.hasUnclaimedRequiredInput(ctx) {
				execResp.Status = providers.ExecFailure
				execResp.Error = errForEntityCategory(ErrEntityNotFound, categoryUnscoped)
				execResp.Inputs = nil
			}
			return execResp, nil
		}
		// Registration: user does not exist yet — use the declared nodeInput attribute value, or the
		// claim that supplies it, directly as the OTP recipient so the session token is keyed to that
		// identifier.
		if destValue == "" {
			execResp.Status = providers.ExecUserInputRequired
			execResp.Error = nil
			execResp.Inputs = e.getGenerateInputs(ctx)
			return execResp, nil
		}

		execResp.Status = ""
		execResp.Error = nil
		execResp.Inputs = nil
		recipient = destValue
		recipientAttr = destAttr
		heldSubject, err = e.claimedContactOwner(ctx, destAttr, destValue)
		if err != nil {
			return execResp, err
		}
	}

	// A refusal that names no hold generates a code but skips delivery, so the step answers as a sent
	// code does.
	skipDelivery := false
	if heldSubject != "" {
		plane := dispatchPlaneFor(ctx.FlowType)
		// A pinned contact's code is a contact proof, which an automatic lock does not hold.
		if proof != nil {
			plane = providers.AccessPlaneVerification
		}

		withheld, stated, fault := e.accessGuard.heldAt(ctx.Context, heldSubject, plane,
			providers.AuthenticationMethodOTP, logger)
		if fault != nil {
			return nil, fault
		}
		if withheld && stated != nil {
			execResp.Status = providers.ExecFailure
			execResp.Error = stated
			return execResp, nil
		}
		skipDelivery = withheld
	}

	otpCfg := e.resolveOTPProperties(ctx)
	sessionToken, otpValue, expirySeconds, svcErr :=
		e.otpService.GenerateOTP(ctx.Context, recipient, recipientAttr, otpCfg)
	if svcErr != nil {
		return execResp, fmt.Errorf("failed to generate OTP: %s", svcErr.ErrorDescription.DefaultValue)
	}

	// A pinned contact must pass this new code.
	if proof != nil && proof.Passed {
		proof.Passed = false
		shared, err := sharedVerificationEvidence(*proof)
		if err != nil {
			return nil, err
		}

		execResp.SharedRuntimeData = shared
	}

	execResp.RuntimeData[common.RuntimeKeyOTPSessionToken] = sessionToken
	execResp.RuntimeData[common.RuntimeKeyOTPAttemptCount] = strconv.Itoa(attemptCount + 1)
	execResp.RuntimeData[common.RuntimeKeyOTPFailedVerifyCount] = ""
	if skipDelivery {
		execResp.RuntimeData[common.RuntimeKeySkipDelivery] = dataValueTrue
	} else if ctx.RuntimeData[common.RuntimeKeySkipDelivery] == dataValueTrue {
		// A resend after the hold lifted is delivered.
		execResp.RuntimeData[common.RuntimeKeySkipDelivery] = ""
	}
	// Published from the generated value rather than the configured otpLength property, since the
	// property is clamped and may fall back to the server default.
	execResp.AdditionalData[common.DataOTPLength] = strconv.Itoa(len(otpValue))
	execResp.AdditionalData[common.DataOTPNumericOnly] = strconv.FormatBool(isNumericOTP(otpValue))
	execResp.ForwardedData[common.ForwardedDataKeyTemplateData] = map[string]interface{}{
		common.ForwardedDataKeyOTPCode:    otpValue,
		common.ForwardedDataKeyExpiryTime: systemutils.FormatExpiryDuration(expirySeconds),
	}
	execResp.Status = providers.ExecComplete

	logger.Debug(ctx.Context, "OTP generated successfully")
	return execResp, nil
}

// executeVerify validates the OTP code supplied by the user and authenticates them.
func (e *otpExecutor) executeVerify(ctx *providers.NodeContext,
	execResp *providers.ExecutorResponse) (*providers.ExecutorResponse, error) {
	proof, err := pinnedVerificationEvidence(ctx)
	if err != nil {
		return execResp, err
	}

	if !e.ValidatePrerequisites(ctx, execResp, e.authnProvider) {
		return execResp, nil
	}

	maxFailures, capped := e.maxAttemptsProperty(ctx)
	failures, err := e.failedVerifyCount(ctx)
	if err != nil {
		return execResp, err
	}
	// A code is void once its wrong codes reach the node's cap; a new code resets the count.
	if capped && failures >= maxFailures {
		e.rejectVoidCode(ctx, execResp, maxFailures)
		return execResp, nil
	}

	authnCtx := ctx.Context
	if proof != nil {
		authnCtx = authnprovidercm.WithContactProof(authnCtx)
	}

	authUser, claims, err := e.getAuthenticatedUser(authnCtx, ctx, execResp)
	if err != nil {
		return execResp, err
	}
	if execResp.Status != providers.ExecComplete {
		if capped && ctx.UserInputs[userInputOTP] != "" && execResp.Error != nil &&
			execResp.Error.Code == ErrInvalidOTP.Code {
			failures++
			execResp.RuntimeData[common.RuntimeKeyOTPFailedVerifyCount] = strconv.Itoa(failures)
			if failures >= maxFailures {
				e.rejectVoidCode(ctx, execResp, maxFailures)
			}
		}
		return execResp, nil
	}

	// A pinned contact's code is a contact proof, never a sign-in, even after a CALL returns.
	if proof != nil {
		proof.Passed = true
		shared, err := sharedVerificationEvidence(*proof)
		if err != nil {
			return nil, err
		}

		execResp.SharedRuntimeData = shared
		return execResp, nil
	}

	execResp.AuthUser = authUser
	for key, value := range claims {
		execResp.RuntimeData[key] = systemutils.ConvertInterfaceValueToString(value)
	}
	return execResp, nil
}

// rejectVoidCode asks for the code again without checking it, stating the cap.
func (e *otpExecutor) rejectVoidCode(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	maxFailures int) {
	e.logger.Debug(ctx.Context, "Maximum OTP verification attempts reached",
		log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))
	execResp.Status = providers.ExecUserInputRequired
	execResp.Inputs = e.GetRequiredInputs(ctx)
	execResp.Error = errMaxOTPAttemptsReachedFor(maxFailures)
}

// failedVerifyCount returns the wrong codes entered for the current code.
func (e *otpExecutor) failedVerifyCount(ctx *providers.NodeContext) (int, error) {
	countStr := ctx.RuntimeData[common.RuntimeKeyOTPFailedVerifyCount]
	if countStr == "" {
		return 0, nil
	}

	count, err := strconv.Atoi(countStr)
	if err != nil {
		return 0, fmt.Errorf("failed to parse failed verification count: %w", err)
	}
	return count, nil
}

// resolveUserID identifies the user from the declared node inputs.
// For authenticated flows the userID is read directly from the AuthUser context.
// Otherwise all declared node inputs are collected and used to search the entity store.
func (e *otpExecutor) resolveUserID(ctx *providers.NodeContext,
	execResp *providers.ExecutorResponse) (string, error) {
	if userID := ctx.RuntimeData[userAttributeUserID]; userID != "" {
		return userID, nil
	}

	if e.authnProvider != nil && ctx.AuthUser.IsAuthenticated() {
		authUser, entityRef, err := e.authnProvider.GetEntityReference(ctx.Context, ctx.AuthUser)
		execResp.AuthUser = authUser
		if err == nil && entityRef != nil && entityRef.EntityID != "" {
			execResp.RuntimeData[userAttributeUserID] = entityRef.EntityID
			return entityRef.EntityID, nil
		}
	}

	searchAttrs := e.buildSearchAttributes(ctx)
	if len(searchAttrs) == 0 {
		execResp.Status = providers.ExecUserInputRequired
		execResp.Inputs = e.getGenerateInputs(ctx)
		return "", nil
	}

	identifiedUserID, providerErr := e.entityProvider.IdentifyEntity(ctx.Context, searchAttrs)
	if providerErr != nil {
		if providerErr.Code == entityprovider.ErrorCodeEntityNotFound {
			execResp.Status = providers.ExecFailure
			execResp.Error = errForEntityCategory(ErrEntityNotFound, categoryUnscoped)
			return "", nil
		}
		return "", fmt.Errorf("failed to identify user: %s", providerErr.Error())
	}
	if identifiedUserID == nil || *identifiedUserID == "" {
		execResp.Status = providers.ExecFailure
		execResp.Error = errForEntityCategory(ErrEntityNotFound, categoryUnscoped)
		return "", nil
	}

	execResp.RuntimeData[userAttributeUserID] = *identifiedUserID
	return *identifiedUserID, nil
}

// claimedContactOwner returns the user holding a contact the user search did not resolve, or "" when no
// single user does. It serves only to check that user for a hold: the contact never names the user the flow
// acts on.
func (e *otpExecutor) claimedContactOwner(ctx *providers.NodeContext, attr, value string) (string, error) {
	// The user search matches every attribute together, so finding nobody rules out an owner only when it
	// searched on this contact alone.
	if searched := e.buildSearchAttributes(ctx); len(searched) == 1 && searched[attr] == value {
		return "", nil
	}

	ownerID, providerErr := e.entityProvider.IdentifyEntity(ctx.Context, map[string]interface{}{attr: value})
	if providerErr != nil {
		if providerErr.Code == entityprovider.ErrorCodeEntityNotFound ||
			providerErr.Code == entityprovider.ErrorCodeAmbiguousEntity {
			return "", nil
		}
		return "", fmt.Errorf("failed to look up the owner of the claimed contact: %s", providerErr.Error())
	}
	if ownerID == nil {
		return "", nil
	}
	return *ownerID, nil
}

// buildSearchAttributes collects non-OTP input values from UserInputs, RuntimeData, and ForwardedData
// using the identifiers declared in NodeInputs.
func (e *otpExecutor) buildSearchAttributes(ctx *providers.NodeContext) map[string]interface{} {
	attrs := make(map[string]interface{})

	inputs := ctx.NodeInputs
	if len(inputs) == 0 {
		inputs = e.getGenerateInputs(ctx)
	}

	// External claims are never searched on: a value the provider asserted would name an existing user
	// the End-User never proved.
	for _, input := range inputs {
		if input.Identifier == userInputOTP || !isSearchableIdentifier(input.Identifier) {
			continue
		}
		if v, ok := ctx.UserInputs[input.Identifier]; ok && v != "" {
			attrs[input.Identifier] = v
			continue
		}
		if v, ok := ctx.RuntimeData[input.Identifier]; ok && v != "" {
			attrs[input.Identifier] = v
			continue
		}
		if v, ok := ctx.ForwardedData[input.Identifier]; ok {
			if strVal, isStr := v.(string); isStr && strVal != "" {
				attrs[input.Identifier] = strVal
			}
		}
	}

	return attrs
}

// getAuthenticatedUser verifies the OTP code via the authn provider under authnCtx and returns the
// authenticated user and claims, which let downstream executors (e.g. AuthAssertExecutor) resolve the
// entity reference.
func (e *otpExecutor) getAuthenticatedUser(authnCtx context.Context, ctx *providers.NodeContext,
	execResp *providers.ExecutorResponse) (providers.AuthUser, providers.AuthenticatedClaims, error) {
	logger := e.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))

	providedOTP := ctx.UserInputs[userInputOTP]
	if providedOTP == "" {
		execResp.Status = providers.ExecUserInputRequired
		execResp.Inputs = e.GetRequiredInputs(ctx)
		execResp.Error = &ErrInvalidOTP
		return providers.AuthUser{}, nil, nil
	}

	// No session token means no live code, as when a later code or a pin voided it.
	sessionToken := ctx.RuntimeData[common.RuntimeKeyOTPSessionToken]
	if sessionToken == "" {
		logger.Debug(ctx.Context, "No OTP session token to verify the code against")
		execResp.Status = providers.ExecUserInputRequired
		execResp.Inputs = e.GetRequiredInputs(ctx)
		execResp.Error = &ErrInvalidOTP
		return providers.AuthUser{}, nil, nil
	}

	credentials := map[string]interface{}{
		authnprovidercm.CredentialTypeOTP: map[string]interface{}{
			"sessionToken": sessionToken,
			"otp":          providedOTP,
		},
	}
	authUser, authenticatedClaims, svcErr := e.authnProvider.AuthenticateUser(
		authnCtx, nil, credentials, nil, nil, execResp.AuthUser)
	if svcErr != nil {
		// A stated hold re-prompts with its own message.
		if stated := statedHold(svcErr); stated != nil {
			logger.Debug(ctx.Context, "OTP verification refused by a stated hold",
				log.String("errorCode", stated.Code))
			execResp.Status = providers.ExecUserInputRequired
			execResp.Inputs = e.GetRequiredInputs(ctx)
			execResp.Error = stated
			return providers.AuthUser{}, nil, nil
		}
		if svcErr.Code == authnprovidermgr.ErrorAuthenticationFailed.Code ||
			svcErr.Code == authnprovidermgr.ErrorInvalidRequest.Code {
			logger.Debug(ctx.Context, "OTP verification failed")
			execResp.Status = providers.ExecUserInputRequired
			execResp.Inputs = e.GetRequiredInputs(ctx)
			execResp.Error = &ErrInvalidOTP
			return providers.AuthUser{}, nil, nil
		}
		return providers.AuthUser{}, nil, fmt.Errorf("failed to verify OTP: %s", svcErr.ErrorDescription.DefaultValue)
	}

	execResp.RuntimeData[common.RuntimeKeyOTPSessionToken] = ""
	execResp.Status = providers.ExecComplete
	return authUser, authenticatedClaims, nil
}

// hasUnclaimedRequiredInput reports whether a required input that can name a user has no value among the
// external identity's claims.
func (e *otpExecutor) hasUnclaimedRequiredInput(ctx *providers.NodeContext) bool {
	extIdentity := core.GetExternalIdentity(ctx.RuntimeData)
	for _, input := range e.getGenerateInputs(ctx) {
		if !input.Required || input.Identifier == userInputOTP || !isSearchableIdentifier(input.Identifier) {
			continue
		}
		if value, ok := extIdentity.Claim(input.Identifier); !ok || value == "" {
			return true
		}
	}
	return false
}

// resolveOTPDestination returns the identifier and value of the first phone or email node input that has a
// value. A value from user input or runtime data in any of them comes before an external claim.
// Channel is determined by input type or, as a fallback, by the well-known identifier names
// (mobile_number, email), so flows that use TEXT_INPUT for these attributes work correctly.
func (e *otpExecutor) resolveOTPDestination(ctx *providers.NodeContext) (attrName, attrValue string) {
	var contacts []string
	for _, input := range e.getGenerateInputs(ctx) {
		isPhone := input.Type == providers.InputTypePhone || input.Identifier == common.AttributeMobileNumber
		isEmail := input.Type == providers.InputTypeEmail || input.Identifier == common.AttributeEmail
		if (!isPhone && !isEmail) || !isSearchableIdentifier(input.Identifier) {
			continue
		}
		if val, ok := ctx.UserInputs[input.Identifier]; ok && val != "" {
			return input.Identifier, val
		}
		if val, ok := ctx.RuntimeData[input.Identifier]; ok && val != "" {
			return input.Identifier, val
		}
		contacts = append(contacts, input.Identifier)
	}

	extIdentity := core.GetExternalIdentity(ctx.RuntimeData)
	for _, contact := range contacts {
		if val, ok := extIdentity.Claim(contact); ok && val != "" {
			return contact, val
		}
		if val, ok := ctx.ForwardedData[contact].(string); ok && val != "" {
			return contact, val
		}
	}
	return "", ""
}

func (e *otpExecutor) getGenerateInputs(ctx *providers.NodeContext) []providers.Input {
	if len(ctx.NodeInputs) > 0 {
		return ctx.NodeInputs
	}
	return []providers.Input{
		{Identifier: common.AttributeMobileNumber, Type: providers.InputTypePhone, Required: true},
	}
}

// validateAttempts checks the OTP generation attempt count against the maximum allowed.
func (e *otpExecutor) validateAttempts(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	logger *log.Logger) (int, error) {
	attemptCount := 0
	if countStr := ctx.RuntimeData[common.RuntimeKeyOTPAttemptCount]; countStr != "" {
		count, err := strconv.Atoi(countStr)
		if err != nil {
			return 0, fmt.Errorf("failed to parse attempt count: %w", err)
		}
		attemptCount = count
	}

	if attemptCount >= e.getMaxOTPAttempts(ctx) {
		logger.Debug(ctx.Context, "Maximum OTP generation attempts reached",
			log.Int("attemptCount", attemptCount))
		execResp.Status = providers.ExecFailure
		execResp.Error = errMaxOTPAttemptsReachedFor(attemptCount)
		return 0, nil
	}

	return attemptCount, nil
}

// resolveOTPProperties reads flow-level OTP configuration overrides from NodeProperties.
// Returns nil if no override is specified; otherwise returns an OTPConfig with only
// the fields that were explicitly set and valid.
func (e *otpExecutor) resolveOTPProperties(ctx *providers.NodeContext) *notifcommon.OTPConfig {
	var cfg notifcommon.OTPConfig
	hasOverride := false

	if v, ok := ctx.NodeProperties[propertyKeyOTPLength]; ok {
		if n, ok := systemutils.ToInt64(v); ok {
			if f, isFloat := v.(float64); !isFloat || f == float64(n) {
				length := int(n)
				cfg.Length = &length
				hasOverride = true
			}
		}
	}

	if v, ok := ctx.NodeProperties[propertyKeyOTPUseNumericOnly]; ok {
		if numericOnly, ok := systemutils.ToBool(v); ok {
			cfg.UseNumericOnly = &numericOnly
			hasOverride = true
		}
	}

	if v, ok := ctx.NodeProperties[propertyKeyOTPValidityPeriodSeconds]; ok {
		if n, ok := systemutils.ToInt64(v); ok {
			if f, isFloat := v.(float64); !isFloat || f == float64(n) {
				validity := int(n)
				cfg.ValidityPeriodSeconds = &validity
				hasOverride = true
			}
		}
	}

	if !hasOverride {
		return nil
	}
	return &cfg
}

// isNumericOTP reports whether the OTP consists solely of ASCII digits.
func isNumericOTP(otpValue string) bool {
	for _, r := range otpValue {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// getMaxOTPAttempts returns the maximum OTP generation attempts from NodeProperties,
// falling back to 3 if not set or invalid.
func (e *otpExecutor) getMaxOTPAttempts(ctx *providers.NodeContext) int {
	const defaultMaxAttempts = 3
	if n, ok := e.maxAttemptsProperty(ctx); ok {
		return n
	}
	return defaultMaxAttempts
}

// maxAttemptsProperty returns the node's positive maxAttempts property, or false when it is unset or
// not positive.
func (e *otpExecutor) maxAttemptsProperty(ctx *providers.NodeContext) (int, bool) {
	switch v := ctx.NodeProperties[common.NodePropertyMaxAttempts].(type) {
	case string:
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n, true
		}
	case int:
		if v > 0 {
			return v, true
		}
	case float64:
		if n := int(v); n > 0 {
			return n, true
		}
	}
	return 0, false
}
