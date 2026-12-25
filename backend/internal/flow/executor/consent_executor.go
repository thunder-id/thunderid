// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	consentauthn "github.com/thunder-id/thunderid/internal/authn/consent"
	authzdetail "github.com/thunder-id/thunderid/internal/authzdetail/common"
	"github.com/thunder-id/thunderid/internal/entitytype"
	entitytypemodel "github.com/thunder-id/thunderid/internal/entitytype/model"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	oauth2const "github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/system/log"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
)

// oneTimeConsentValidityPeriod is the validity period, in seconds, a decision is recorded with when the user
// chooses not to remember it. The consent is kept for audit and expires at once.
const oneTimeConsentValidityPeriod = 1

// consentExecutor handles consent collection during identity journeys.
// It checks whether the authenticated user has the required consents for the application,
// prompts if not, and records the user's decisions after they are collected by the prompt node.
type consentExecutor struct {
	providers.Executor
	consentEnforcer   providers.ConsentProvider
	authnProvider     providers.AuthnProviderManager
	entityTypeService entitytype.EntityTypeServiceInterface
	logger            *log.Logger
}

var _ providers.Executor = (*consentExecutor)(nil)

// newConsentExecutor creates a new instance of consentExecutor.
func newConsentExecutor(
	flowFactory core.FlowFactoryInterface,
	consentEnforcer providers.ConsentProvider,
	authnProvider providers.AuthnProviderManager,
	entityTypeService entitytype.EntityTypeServiceInterface,
) *consentExecutor {
	logger := log.GetLogger().With(
		log.String(log.LoggerKeyComponentName, "ConsentExecutor"),
		log.String(log.LoggerKeyExecutorName, ExecutorNameConsent),
	)
	defaultInputs := []providers.Input{
		{
			Identifier: userInputConsentDecisions,
			Type:       providers.InputTypeConsent,
			Required:   true,
		},
	}
	prerequisites := []providers.Input{
		{
			Identifier: userAttributeUserID,
			Type:       providers.InputTypeText,
			Required:   true,
		},
	}

	base := flowFactory.CreateExecutor(ExecutorNameConsent, providers.ExecutorTypeUtility,
		defaultInputs, prerequisites, &providers.ExecutorMeta{
			SupportedProperties: []providers.ExecutorSupportedProperties{
				{Property: "timeout"},
				{Property: propertyKeyConsentFailOnDeny},
				{Property: propertyKeyConsentPromptValidityPeriod},
			},
		})

	return &consentExecutor{
		Executor:          base,
		consentEnforcer:   consentEnforcer,
		authnProvider:     authnProvider,
		entityTypeService: entityTypeService,
		logger:            logger,
	}
}

// Execute runs the consent enforcement logic.
func (e *consentExecutor) Execute(ctx *providers.NodeContext) (*providers.ExecutorResponse, error) {
	logger := e.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))
	logger.Debug(ctx.Context, "Executing consent executor")

	execResp := &providers.ExecutorResponse{
		AdditionalData: make(map[string]string),
		RuntimeData:    make(map[string]string),
		ForwardedData:  make(map[string]interface{}),
		AuthUser:       ctx.AuthUser,
	}

	if !e.ValidatePrerequisites(ctx, execResp, e.authnProvider) {
		logger.Debug(ctx.Context, "Prerequisites validation failed for consent executor")
		execResp.Status = providers.ExecFailure
		execResp.Error = &ErrConsentPrereqFailed
		return execResp, nil
	}

	if !execResp.AuthUser.IsAuthenticated() {
		execResp.Status = providers.ExecFailure
		execResp.Error = &ErrUserNotAuthenticated
		return execResp, nil
	}

	authUser, entityRef, svcErr := e.authnProvider.GetEntityReference(ctx.Context, execResp.AuthUser)
	execResp.AuthUser = authUser
	if svcErr != nil {
		return execResp, errors.New("failed to get entity reference from AuthUser")
	}

	availableAttrs, svcErr := e.authnProvider.GetUserAvailableAttributes(ctx.Context, execResp.AuthUser)
	execResp.AuthUser = authUser
	if svcErr != nil {
		e.logger.Debug(ctx.Context, "Failed to get available attributes from AuthUser",
			log.Any("error", svcErr))
	}

	// TODO: Replace with application's actual OU when OU support is added
	ouID := "default"
	appID := ctx.EntityID
	entityID := entityRef.EntityID

	if !e.HasRequiredInputs(ctx, execResp) {
		logger.Debug(ctx.Context, "Required consent decisions not provided; checking if consent is needed")
		return e.checkConsent(ctx, execResp, ouID, appID, availableAttrs, entityRef)
	}

	logger.Debug(ctx.Context, "Consent decisions provided; processing consent decisions")
	return e.handleConsentDecisions(ctx, execResp, ouID, appID, entityID)
}

// checkConsent resolves whether consent is needed and either completes or forwards to a prompt.
func (e *consentExecutor) checkConsent(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	ouID, appID string,
	availableAttrResp *providers.AttributesResponse,
	entityRef *providers.EntityReference,
) (*providers.ExecutorResponse, error) {
	logger := e.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))
	logger.Debug(ctx.Context, "Checking if user consent is required")

	essentialAttributes, optionalAttributes := e.getRequiredAttributes(ctx)
	authorizedPermissions := strings.Fields(ctx.RuntimeData["authorized_permissions"])
	availableAttributes := e.buildAugmentedAvailableAttributes(availableAttrResp, entityRef)
	requested := append(slices.Clone(essentialAttributes), optionalAttributes...)
	if err := e.offerVerificationClaims(ctx.Context, requested, availableAttributes, entityRef); err != nil {
		return nil, err
	}
	appName := ctx.Application.Name
	// The request can ask for a fresh consent (prompt=consent, CIBA), and so can the client's own setting.
	forceReprompt := common.RuntimeDataOrShared(ctx.RuntimeData, ctx.SharedRuntimeData,
		common.RuntimeKeyForceConsentReprompt) == "true" || e.alwaysPromptsConsent(ctx)
	authorizationDetails, err := requestedAuthorizationDetails(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to read the requested authorization details: %w", err)
	}
	// Details that skipped the processor their type declares are refused whatever the consent provider decides.
	for _, detail := range authorizationDetails {
		if !detail.Admitted {
			logger.Debug(ctx.Context, "Authorization details reached consent without their processor")
			return authorizationDetailsFailed(execResp, &ErrAuthorizationDetailsNotChecked), nil
		}
	}

	// Resolve missing consent using the authorization step's resource-server binding.
	var resourcePermissions []providers.AuthorizedResourcePermissions
	if len(authorizedPermissions) > 0 {
		resourcePermissions = []providers.AuthorizedResourcePermissions{{
			ResourceServerID: ctx.RuntimeData[common.RuntimeKeyResourceServerID],
			Permissions:      authorizedPermissions,
		}}
	}
	resolution, svcErr := e.consentEnforcer.ResolveConsent(
		ctx.Context, ouID, appID, appName, entityRef.EntityID,
		essentialAttributes, optionalAttributes, resourcePermissions, authorizationDetails,
		availableAttributes, forceReprompt, core.BuildProviderMetadata(ctx).RuntimeMetadata)
	if svcErr != nil {
		if detailsErr := undecidedAuthorizationDetailsError(svcErr); detailsErr != nil {
			return authorizationDetailsFailed(execResp, detailsErr), nil
		}
		if svcErr.Type == tidcommon.ClientErrorType {
			logger.Debug(ctx.Context, "Client error while resolving user consent", log.Any("error", svcErr))
			execResp.Status = providers.ExecFailure
			execResp.Error = &ErrConsentResolutionFailed
			return execResp, nil
		}

		logger.Error(ctx.Context, "Failed to resolve consent", log.Any("error", svcErr))
		return nil, errors.New("failed to resolve consent")
	}

	offlineAccessRequested := common.RuntimeDataOrShared(ctx.RuntimeData, ctx.SharedRuntimeData,
		common.RuntimeKeyOfflineAccessRequested) == "true"

	// An offline grant must have a fresh, explicit decision. Fail closed if the consent provider
	// cannot produce a prompt, rather than silently treating prompt=consent as approval.
	if offlineAccessRequested && (resolution == nil || resolution.Prompt == nil) {
		logger.Debug(ctx.Context, "Offline access requires an explicit consent prompt")
		execResp.Status = providers.ExecFailure
		execResp.Error = &ErrConsentResolutionFailed
		return execResp, nil
	}

	// All consents are active — nothing to prompt
	if resolution == nil {
		if err := setConsentedAuthorizationDetails(execResp, authorizationDetails); err != nil {
			return nil, err
		}
		logger.Debug(ctx.Context, "All required consents are active; completing consent executor")
		execResp.Status = providers.ExecComplete
		return execResp, nil
	}

	if resolution.Prompt == nil {
		logger.Debug(ctx.Context, "All required consents are active; completing consent executor")
		if err := setConsentedAuthorizationDetails(execResp, authorizationDetails); err != nil {
			return nil, err
		}
		if resolution.Consent != nil {
			e.setConsentRuntimeData(execResp, appID, resolution.Consent)
		}
		execResp.Status = providers.ExecComplete
		return execResp, nil
	}

	// Consent is needed — forward prompt data to the prompt node via ForwardedData
	promptData := resolution.Prompt
	promptJSON, err := json.Marshal(promptData.Purposes)
	if err != nil {
		logger.Error(ctx.Context, "Failed to marshal consent prompt data", log.Error(err))
		return nil, errors.New("failed to prepare consent prompt data")
	}

	execResp.ForwardedData[common.ForwardedDataKeyConsentPrompt] = promptData.Purposes
	execResp.AdditionalData[common.DataConsentPrompt] = string(promptJSON)
	e.addClientHosts(ctx, execResp)
	e.addValidityInput(ctx, execResp)

	// Store the session token in RuntimeData for validation during consent recording
	if promptData.SessionToken != "" {
		execResp.RuntimeData[common.RuntimeKeyConsentSessionToken] = promptData.SessionToken
	}

	// Check if a timeout is configured (in seconds)
	if timeoutStr, ok := ctx.NodeProperties["timeout"].(string); ok && timeoutStr != "" {
		if timeoutSec, err := strconv.ParseInt(timeoutStr, 10, 64); err == nil && timeoutSec > 0 {
			expiresAt := time.Now().Add(time.Duration(timeoutSec) * time.Second).UnixMilli()
			expiresAtStr := strconv.FormatInt(expiresAt, 10)
			logger.Debug(ctx.Context, "Consent timeout configured", log.String("expiresAt", expiresAtStr))

			execResp.AdditionalData[common.DataStepTimeout] = expiresAtStr
			execResp.RuntimeData[common.RuntimeKeyStepTimeout] = expiresAtStr
		}
	}

	logger.Debug(ctx.Context, "Prompting for user consent",
		log.Int("purposeCount", len(promptData.Purposes)))
	execResp.Status = providers.ExecUserInputRequired
	return execResp, nil
}

// addClientHosts adds the client ID and redirect URI hosts the authorization request supplied to the
// consent prompt, with whether the redirect URI host is a loopback host.
func (e *consentExecutor) addClientHosts(ctx *providers.NodeContext, execResp *providers.ExecutorResponse) {
	clientIDHost := ctx.RuntimeData[common.RuntimeKeyClientIDHost]
	redirectURIHost := ctx.RuntimeData[common.RuntimeKeyRedirectURIHost]
	if clientIDHost == "" || redirectURIHost == "" {
		return
	}
	execResp.AdditionalData[common.DataClientIDHost] = clientIDHost
	execResp.AdditionalData[common.DataRedirectURIHost] = redirectURIHost
	execResp.AdditionalData[common.DataRedirectURILoopback] =
		strconv.FormatBool(sysutils.IsLoopbackRedirectHost(redirectURIHost))
}

// alwaysPromptsConsent reports whether the application or agent asks for consent on every authorization.
func (e *consentExecutor) alwaysPromptsConsent(ctx *providers.NodeContext) bool {
	loginConsent := ctx.Application.LoginConsent
	return loginConsent != nil && loginConsent.AlwaysPrompt != nil && *loginConsent.AlwaysPrompt
}

// addValidityInput asks the consent prompt to let the user choose how long their consent lasts, with the
// longest period the application or agent allows, or 0 when it sets none. It asks nothing of a client that
// prompts every time, since a remembered consent is never used there and the choice would change nothing.
func (e *consentExecutor) addValidityInput(ctx *providers.NodeContext, execResp *providers.ExecutorResponse) {
	if !e.promptsValidityPeriod(ctx) || e.alwaysPromptsConsent(ctx) {
		return
	}
	execResp.AdditionalData[common.DataPromptConsentValidity] = "true"
	execResp.AdditionalData[common.DataMaxConsentValidity] =
		strconv.FormatInt(noExpiryAsZero(e.configuredValidityPeriod(ctx)), 10)
}

// promptsValidityPeriod reports whether the node lets the user choose how long their consent lasts.
func (e *consentExecutor) promptsValidityPeriod(ctx *providers.NodeContext) bool {
	prompt, _ := ctx.NodeProperties[propertyKeyConsentPromptValidityPeriod].(bool)
	return prompt
}

// configuredValidityPeriod returns the consent validity period, in seconds, set on the application or agent. A
// consent that does not expire is reported as the longest period, so that every period compares the same way.
func (e *consentExecutor) configuredValidityPeriod(ctx *providers.NodeContext) int64 {
	if ctx.Application.LoginConsent == nil || ctx.Application.LoginConsent.ValidityPeriod <= 0 {
		return consentauthn.MaxValidityPeriod
	}
	return min(ctx.Application.LoginConsent.ValidityPeriod, consentauthn.MaxValidityPeriod)
}

// noExpiryAsZero returns 0, which stands for consent that does not expire, for the longest period, and the period
// itself otherwise.
func noExpiryAsZero(period int64) int64 {
	if period >= consentauthn.MaxValidityPeriod {
		return 0
	}
	return period
}

// resolveValidityPeriod returns the validity period, in seconds, to record the consent with, and whether the user
// chose not to remember the decision. When the node lets the user choose and the user approves, a decision the
// user chose not to remember is recorded for one second, and otherwise the period is their choice capped to the
// period of the application or agent. In every other case, and when the user chose nothing usable, it is that
// period. The longest period is recorded as zero, a consent that does not expire.
func (e *consentExecutor) resolveValidityPeriod(ctx *providers.NodeContext, decisionsJSON string,
	decisions providers.ConsentDecisions) (int64, bool) {
	period := e.configuredValidityPeriod(ctx)
	oneTime := false
	if decisions.Approved && e.promptsValidityPeriod(ctx) {
		if decisions.OneTime {
			period = oneTimeConsentValidityPeriod
			oneTime = true
		} else if chosen := e.chosenValidityPeriod(decisionsJSON); chosen > 0 {
			period = min(chosen, period)
		}
	}

	return noExpiryAsZero(period), oneTime
}

// chosenValidityPeriod returns the whole seconds the user chose in the submitted decisions, or 0 when the
// value is missing, not a number or below one second.
func (e *consentExecutor) chosenValidityPeriod(decisionsJSON string) int64 {
	var submitted struct {
		ValidityPeriod float64 `json:"validityPeriod"`
	}
	if err := json.Unmarshal([]byte(decisionsJSON), &submitted); err != nil || submitted.ValidityPeriod < 1 {
		return 0
	}
	return int64(min(submitted.ValidityPeriod, float64(consentauthn.MaxValidityPeriod)))
}

// handleConsentDecisions processes the user's consent decisions.
func (e *consentExecutor) handleConsentDecisions(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	ouID, appID, userID string) (*providers.ExecutorResponse, error) {
	logger := e.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))
	logger.Debug(ctx.Context, "Processing consent decisions from user")

	decisionsJSON, ok := ctx.UserInputs[userInputConsentDecisions]
	if !ok || decisionsJSON == "" {
		logger.Debug(ctx.Context, "Consent decisions input is missing or empty")
		execResp.Status = providers.ExecFailure
		execResp.Error = &ErrConsentDecisionsMissing
		return execResp, nil
	}

	var decisions providers.ConsentDecisions
	if err := json.Unmarshal([]byte(decisionsJSON), &decisions); err != nil {
		logger.Error(ctx.Context, "Failed to parse consent decisions", log.Error(err))
		execResp.Status = providers.ExecFailure
		execResp.Error = &ErrConsentDecisionsParseFail
		return execResp, nil
	}

	failOnDeny, _ := ctx.NodeProperties[propertyKeyConsentFailOnDeny].(bool)
	if common.RuntimeDataOrShared(ctx.RuntimeData, ctx.SharedRuntimeData,
		common.RuntimeKeyOfflineAccessRequested) == "true" {
		failOnDeny = true
	}

	// A timed out prompt is not a user decision, so nothing is recorded and nothing is consented.
	// The expiry check below is skipped because such a submission is expected to arrive late.
	if decisions.Reason == providers.ConsentDecisionReasonTimeout {
		if failOnDeny {
			logger.Debug(ctx.Context, "Consent prompt timed out and failOnDeny is enabled. Failing the flow")
			execResp.Status = providers.ExecFailure
			execResp.Error = &ErrConsentPromptTimedOut
			return execResp, nil
		}

		logger.Debug(ctx.Context, "Consent prompt timed out. Completing without recording consent")
		execResp.RuntimeData[common.RuntimeKeyConsentedAttributes] = ""
		execResp.RuntimeData[common.RuntimeKeyConsentedPermissions] = ""
		if common.RuntimeDataOrShared(ctx.RuntimeData, ctx.SharedRuntimeData,
			common.RuntimeKeyRequestedAuthorizationDetails) != "" {
			if err := setConsentedAuthorizationDetails(execResp, []providers.AuthorizationDetail{}); err != nil {
				return nil, err
			}
		}
		execResp.Status = providers.ExecComplete
		return execResp, nil
	}

	// Check if the consent prompt has timed out
	if expiresAtStr, ok := ctx.RuntimeData[common.RuntimeKeyStepTimeout]; ok && expiresAtStr != "" {
		if expiresAt, err := strconv.ParseInt(expiresAtStr, 10, 64); err == nil {
			if time.Now().UnixMilli() > expiresAt {
				logger.Debug(ctx.Context, "Consent prompt has timed out", log.Any("expiresAt", expiresAt))
				execResp.Status = providers.ExecFailure
				execResp.Error = &ErrConsentPromptTimedOut
				return execResp, nil
			}
		}
	}

	validityPeriod, oneTime := e.resolveValidityPeriod(ctx, decisionsJSON, decisions)
	decisions.OneTime = oneTime

	// Retrieve the consent session token from RuntimeData for server-side validation
	sessionToken := ctx.RuntimeData[common.RuntimeKeyConsentSessionToken]

	// Always record consent decisions (including denials) for audit/compliance purposes.
	// The session token is used to verify completeness and enforce essential attribute rules
	consentRecord, svcErr := e.consentEnforcer.RecordConsent(ctx.Context, ouID, appID, userID,
		&decisions, sessionToken, validityPeriod, core.BuildProviderMetadata(ctx).RuntimeMetadata)
	if svcErr != nil {
		if detailsErr := undecidedAuthorizationDetailsError(svcErr); detailsErr != nil {
			return authorizationDetailsFailed(execResp, detailsErr), nil
		}
		if svcErr.Code == consentauthn.ErrorAuthorizationDetailModificationRefused.Code {
			logger.Debug(ctx.Context, "Authorization details change refused")
			return authorizationDetailsFailed(execResp, &ErrAuthorizationDetailsChangeRefused), nil
		}
		// Essential consent denied: the consent record was persisted but the user denied
		// a required attribute, so the flow cannot proceed
		if svcErr.Code == providers.ErrorEssentialConsentDenied.Code {
			logger.Debug(ctx.Context, "User denied essential consent attributes")
			execResp.Status = providers.ExecFailure
			execResp.Error = &ErrConsentDenied
			return execResp, nil
		}

		if svcErr.Type == tidcommon.ClientErrorType {
			logger.Debug(ctx.Context, "Client error while recording user consent", log.Any("error", svcErr))
			execResp.Status = providers.ExecFailure
			execResp.Error = &ErrConsentRecordFailed
			return execResp, nil
		}

		logger.Error(ctx.Context, "Failed to record consent", log.Any("error", svcErr))
		return nil, errors.New("failed to record consent")
	}

	// A one-time consent is deliberately not a durable authorization for background access.
	if common.RuntimeDataOrShared(ctx.RuntimeData, ctx.SharedRuntimeData,
		common.RuntimeKeyOfflineAccessRequested) == "true" && decisions.OneTime {
		logger.Debug(ctx.Context, "Offline access cannot be granted from a one-time consent decision")
		execResp.Status = providers.ExecFailure
		execResp.Error = &ErrConsentDenied
		return execResp, nil
	}

	// Fail the flow when the node opts into strict denial handling and the user did not approve
	// the prompt. This is verified with the IsApproved flag on the consent decisions struct.
	if failOnDeny && !decisions.Approved {
		logger.Debug(ctx.Context, "User denied consent and failOnDeny is enabled",
			log.String("consentID", consentRecord.ID))
		execResp.Status = providers.ExecFailure
		execResp.Error = &ErrConsentDenied
		return execResp, nil
	}

	grantedDetails, err := e.decideAuthorizationDetails(ctx, consentRecord)
	if err != nil {
		return nil, fmt.Errorf("failed to decide the authorization details: %w", err)
	}
	if err := setConsentedAuthorizationDetails(execResp, grantedDetails); err != nil {
		return nil, err
	}

	e.setConsentRuntimeData(execResp, appID, consentRecord)

	logger.Debug(ctx.Context, "Consent recorded successfully", log.String("consentID", consentRecord.ID))
	execResp.Status = providers.ExecComplete
	return execResp, nil
}

// getRequiredAttributes retrieves the essential and optional attributes required for consent from the
// runtime data or application assertion.
func (e *consentExecutor) getRequiredAttributes(ctx *providers.NodeContext) (
	essentialAttributes, optionalAttributes []string) {
	essentialAttributes = []string{}
	optionalAttributes = []string{}
	requiredAttributesProvided := false

	// Get required attributes from essential and optional attributes if present in runtime data
	if essentialAttrsStr, exists := common.LookupRuntimeDataOrShared(ctx.RuntimeData, ctx.SharedRuntimeData,
		common.RuntimeKeyRequiredEssentialAttributes); exists {
		requiredAttributesProvided = true
		essentialAttributes = strings.Fields(essentialAttrsStr)
	}
	if optionalAttrsStr, exists := common.LookupRuntimeDataOrShared(ctx.RuntimeData, ctx.SharedRuntimeData,
		common.RuntimeKeyRequiredOptionalAttributes); exists {
		requiredAttributesProvided = true
		optionalAttributes = strings.Fields(optionalAttrsStr)
	}

	// If neither runtime key was provided but the application has an assertion with user attributes,
	// take those attributes. We treat all assertion attributes as optional
	if !requiredAttributesProvided && ctx.Application.Assertion != nil {
		optionalAttributes = ctx.Application.Assertion.UserAttributes
	}

	return essentialAttributes, optionalAttributes
}

// buildAugmentedAvailableAttributes returns an AttributesResponse value augmented with
// special attribute keys (groups, roles, userType, ouId, ouName, ouHandle) that are present by
// construction in the authenticated user context but are never included in AttributesResponse
// by authentication providers.
//
// When the source is empty, nil is returned so that the downstream consent enforcer
// skips profile-presence filtering entirely.
func (e *consentExecutor) buildAugmentedAvailableAttributes(
	availableAttrResp *providers.AttributesResponse, entityRef *providers.EntityReference,
) *providers.AttributesResponse {
	augmented := make(map[string]*providers.AttributeResponse)
	baseVerifications := make(map[string]*providers.VerificationResponse)
	hasSource := false

	if base := availableAttrResp; base != nil {
		hasSource = true
		for k, v := range base.Attributes {
			augmented[k] = v
		}
		for k, v := range base.Verifications {
			baseVerifications[k] = v
		}
	}

	if !hasSource {
		return nil
	}

	// Inject special attribute keys.
	// Value is set to empty since the consent enforcer only checks for presence of the key, and the actual values
	// can be obtained from the authenticated user context if needed
	if entityRef.EntityType != "" {
		augmented[oauth2const.ClaimUserType] = &providers.AttributeResponse{}
		augmented[oauth2const.ClaimUserTypeHandle] = &providers.AttributeResponse{}
		augmented[oauth2const.ClaimUserTypeName] = &providers.AttributeResponse{}
	}
	if entityRef.OUID != "" {
		augmented[oauth2const.ClaimOUID] = &providers.AttributeResponse{}
		augmented[oauth2const.ClaimOUName] = &providers.AttributeResponse{}
		augmented[oauth2const.ClaimOUHandle] = &providers.AttributeResponse{}
	}
	if entityRef.EntityID != "" {
		augmented[oauth2const.UserAttributeGroups] = &providers.AttributeResponse{}
		augmented[oauth2const.UserAttributeRoles] = &providers.AttributeResponse{}
	}

	return &providers.AttributesResponse{
		Attributes:    augmented,
		Verifications: baseVerifications,
	}
}

// offerVerificationClaims makes each verification claim the server issues for the user's type available
// with its contact. The schema is read only when a verification claim is requested.
func (e *consentExecutor) offerVerificationClaims(ctx context.Context, requested []string,
	available *providers.AttributesResponse, entityRef *providers.EntityReference) error {
	if available == nil || !slices.ContainsFunc(requested, entitytypemodel.IsVerificationClaimName) {
		return nil
	}

	contacts, err := verificationClaimContacts(ctx, e.entityTypeService, entityRef.EntityCategory,
		entityRef.EntityType)
	if err != nil {
		return err
	}

	for name, contact := range contacts {
		if _, offered := available.Attributes[contact]; offered {
			available.Attributes[name] = &providers.AttributeResponse{}
		}
	}

	return nil
}

// setConsentRuntimeData stores the approved attribute names and the approved permissions of the consent
// in RuntimeData.
func (e *consentExecutor) setConsentRuntimeData(execResp *providers.ExecutorResponse, appID string,
	consent *providers.Consent) {
	consentedAttrs := collectApprovedElementsByPurposeName(consent, buildAttributePurposeName(appID))
	execResp.RuntimeData[common.RuntimeKeyConsentedAttributes] = strings.Join(consentedAttrs, " ")

	consentedPerms := collectApprovedElementsByPurposeName(consent, buildPermissionsPurposeName(appID))
	execResp.RuntimeData[common.RuntimeKeyConsentedPermissions] = strings.Join(consentedPerms, " ")

	// The user may explicitly deny the optional offline_access permission while still approving
	// the interactive authorization. Preserve that distinction from a missing consent decision:
	// AuthAssert must reject an undecided prompt, but a recorded denial may continue without an
	// OFFLINE session or refresh token.
	delete(execResp.RuntimeData, common.RuntimeKeyOfflineAccessConsentDecided)
	delete(execResp.RuntimeData, common.RuntimeKeyOfflineAccessConsentApproved)
	delete(execResp.RuntimeData, common.RuntimeKeyOfflineAccessConsentID)
	delete(execResp.RuntimeData, common.RuntimeKeyOfflineAccessConsentExpiresAt)
	for _, purpose := range consent.Purposes {
		if purpose.Name != buildPermissionsPurposeName(appID) {
			continue
		}
		for _, element := range purpose.Elements {
			if element.Name != "offline_access" {
				continue
			}
			execResp.RuntimeData[common.RuntimeKeyOfflineAccessConsentDecided] = "true"
			if element.IsUserApproved {
				execResp.RuntimeData[common.RuntimeKeyOfflineAccessConsentApproved] = "true"
				execResp.RuntimeData[common.RuntimeKeyOfflineAccessConsentID] = consent.ID
				if consent.ValidityTime > 0 {
					execResp.RuntimeData[common.RuntimeKeyOfflineAccessConsentExpiresAt] = strconv.FormatInt(consent.ValidityTime, 10)
				}
			}
			return
		}
	}
}

// collectApprovedElementsByPurposeName returns a list of element names that are approved by the user for a
// given purpose name in the consent record.
func collectApprovedElementsByPurposeName(c *providers.Consent, purposeName string) []string {
	for _, p := range c.Purposes {
		if p.Name == purposeName {
			var out []string
			for _, e := range p.Elements {
				if e.IsUserApproved && !slices.Contains(out, e.Name) {
					out = append(out, e.Name)
				}
			}
			return out
		}
	}
	return []string{}
}

func buildAttributePurposeName(appID string) string {
	return "attributes:" + appID
}

func buildPermissionsPurposeName(appID string) string {
	return "permissions:" + appID
}

// undecidedAuthorizationDetailsError returns the flow error for a service error that means the authorization
// details cannot be decided in this flow, or nil for any other error.
func undecidedAuthorizationDetailsError(svcErr *tidcommon.ServiceError) *tidcommon.ServiceError {
	if svcErr.Code == authzdetail.ErrorAuthorizationDetailTypeChanged.Code {
		return &ErrAuthorizationDetailsUnavailable
	}
	return nil
}

// authorizationDetailsFailed fails the step with err as a denial rather than a server error.
func authorizationDetailsFailed(execResp *providers.ExecutorResponse,
	err *tidcommon.ServiceError) *providers.ExecutorResponse {
	execResp.Status = providers.ExecFailure
	execResp.Error = err
	return execResp
}

// decideAuthorizationDetails returns the granted authorization details in request order, as the consent
// enforcer decided them: those an earlier approval covers when the prompt is approved, and those the user
// approved on the prompt. Only the value is taken from the enforcer; the rest comes from the request.
func (e *consentExecutor) decideAuthorizationDetails(ctx *providers.NodeContext,
	record *providers.Consent) ([]providers.AuthorizationDetail, error) {
	details, err := requestedAuthorizationDetails(ctx)
	if err != nil {
		return nil, err
	}
	if details == nil {
		return nil, nil
	}
	decided := make(map[string]providers.AuthorizationDetail, len(record.GrantedAuthorizationDetails))
	for _, detail := range record.GrantedAuthorizationDetails {
		decided[detail.ID] = detail
	}
	granted := []providers.AuthorizationDetail{}
	for _, detail := range details {
		if decision, ok := decided[detail.ID]; ok {
			detail.Value = decision.Value
			granted = append(granted, detail)
		}
	}
	return granted, nil
}

// setConsentedAuthorizationDetails records the granted authorization details for the assertion.
func setConsentedAuthorizationDetails(execResp *providers.ExecutorResponse,
	granted []providers.AuthorizationDetail) error {
	if granted == nil {
		return nil
	}
	encoded, err := json.Marshal(granted)
	if err != nil {
		return fmt.Errorf("failed to encode the granted authorization details: %w", err)
	}
	execResp.RuntimeData[common.RuntimeKeyConsentedAuthorizationDetails] = string(encoded)
	return nil
}
