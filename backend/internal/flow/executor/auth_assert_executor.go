// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/thunder-id/thunderid/internal/attributecache"
	"github.com/thunder-id/thunderid/internal/authn/assert"
	authncm "github.com/thunder-id/thunderid/internal/authn/common"
	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	"github.com/thunder-id/thunderid/internal/entityprovider"
	"github.com/thunder-id/thunderid/internal/entitytype"
	entitytypemodel "github.com/thunder-id/thunderid/internal/entitytype/model"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/flow/session"
	"github.com/thunder-id/thunderid/internal/group"
	oauth2const "github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/role"
	"github.com/thunder-id/thunderid/internal/system/jose/jwt"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/security"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
)

const (
	authAssertLoggerComponentName = "AuthAssertExecutor"
)

// authAssertExecutor is an executor that handles authentication assertions in the flow.
type authAssertExecutor struct {
	providers.Executor
	jwtService          jwt.JWTServiceInterface
	ouService           providers.OrganizationUnitProvider
	authAssertGenerator assert.AuthAssertGeneratorInterface
	authnProvider       providers.AuthnProviderManager
	entityProvider      entityprovider.EntityProviderInterface
	attributeCacheSvc   attributecache.AttributeCacheServiceInterface
	roleService         role.RoleServiceInterface
	groupService        group.GroupServiceInterface
	entityTypeService   entitytype.EntityTypeServiceInterface
	resourceService     providers.ResourceServerProvider
	accessGuard         *accessGuard
	sessionService      session.Service
	sessionTracking     bool
	logger              *log.Logger
}

var _ providers.Executor = (*authAssertExecutor)(nil)

// sessionBinding is the session id and token family id the assertion carries.
type sessionBinding struct {
	sessionID     string
	tokenFamilyID string
	// direct is true when the ids are new, for a direct session recorded after the assertion.
	direct bool
}

// newAuthAssertExecutor creates a new instance of AuthAssertExecutor.
func newAuthAssertExecutor(
	flowFactory core.FlowFactoryInterface,
	jwtService jwt.JWTServiceInterface,
	ouService providers.OrganizationUnitProvider,
	assertGenerator assert.AuthAssertGeneratorInterface,
	authnProvider providers.AuthnProviderManager,
	entityProvider entityprovider.EntityProviderInterface,
	attributeCacheSvc attributecache.AttributeCacheServiceInterface,
	roleService role.RoleServiceInterface,
	groupService group.GroupServiceInterface,
	entityTypeService entitytype.EntityTypeServiceInterface,
	resourceService providers.ResourceServerProvider,
	accessGuard *accessGuard,
	sessionService session.Service,
	sessionTracking bool,
) *authAssertExecutor {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, authAssertLoggerComponentName),
		log.String(log.LoggerKeyExecutorName, ExecutorNameAuthAssert))

	base := flowFactory.CreateExecutor(ExecutorNameAuthAssert, providers.ExecutorTypeUtility,
		[]providers.Input{}, []providers.Input{}, &providers.ExecutorMeta{
			SupportedProperties: []providers.ExecutorSupportedProperties{
				{Property: propertyKeyCallbackType},
			},
		})

	return &authAssertExecutor{
		Executor:            base,
		jwtService:          jwtService,
		ouService:           ouService,
		authAssertGenerator: assertGenerator,
		authnProvider:       authnProvider,
		entityProvider:      entityProvider,
		attributeCacheSvc:   attributeCacheSvc,
		roleService:         roleService,
		groupService:        groupService,
		entityTypeService:   entityTypeService,
		resourceService:     resourceService,
		accessGuard:         accessGuard,
		sessionService:      sessionService,
		sessionTracking:     sessionTracking,
		logger:              logger,
	}
}

// Execute executes the authentication assertion logic.
func (a *authAssertExecutor) Execute(ctx *providers.NodeContext) (*providers.ExecutorResponse, error) {
	logger := a.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))
	logger.Debug(ctx.Context, "Executing authentication assertion executor")

	execResp := &providers.ExecutorResponse{
		AdditionalData: make(map[string]string),
		RuntimeData:    make(map[string]string),
		AuthUser:       ctx.AuthUser,
	}

	if execResp.AuthUser.IsAuthenticated() {
		if common.RuntimeDataOrShared(ctx.RuntimeData, ctx.SharedRuntimeData,
			common.RuntimeKeyOfflineAccessRequested) == "true" &&
			common.RuntimeDataOrShared(ctx.RuntimeData, ctx.SharedRuntimeData,
				common.RuntimeKeyOfflineAccessConsentDecided) != "true" {
			logger.Debug(ctx.Context, "Refusing authorization completion without an explicit offline_access consent decision")
			execResp.Status = providers.ExecFailure
			execResp.Error = &ErrConsentDenied
			return execResp, nil
		}

		// Verify the assurance accumulated in this execution (whether from executed nodes or a
		// loaded session snapshot) satisfies the request's acr_values and max_age before issuing
		// an assertion.
		if svcErr := a.checkAssurance(ctx, logger); svcErr != nil {
			execResp.Status = providers.ExecFailure
			execResp.Error = svcErr
			return execResp, nil
		}

		// Resolved once, so the hold check and the assertion act on the same entity.
		entityRef, svcErr, fault := a.resolveEntityReference(ctx, execResp)
		if fault == nil && svcErr == nil {
			svcErr, fault = a.accessGuard.refuseSignInIfHeld(ctx.Context, entityRef.EntityID, logger)
		}
		if fault == nil && svcErr == nil {
			svcErr, fault = a.refuseOutsideSignInBoundary(ctx, logger)
		}
		if fault != nil {
			return nil, fault
		}
		if svcErr != nil {
			execResp.Status = providers.ExecFailure
			execResp.Error = svcErr
			return execResp, nil
		}

		binding, err := a.sessionBinding(ctx)
		if err != nil {
			return nil, err
		}

		token, err := a.generateAuthAssertion(ctx, execResp, entityRef, binding, logger)
		// A client failure is recorded on the response; a returned error is a server fault.
		if execResp.Status == providers.ExecFailure {
			return execResp, nil
		}
		if err != nil {
			return nil, err
		}

		// Recorded only once the assertion is built, so a failed login leaves no session.
		if binding.direct {
			if err := a.recordDirectSession(ctx, entityRef, binding); err != nil {
				return nil, err
			}
		}

		logger.Debug(ctx.Context, "Generated JWT token for authentication assertion")

		a.accessGuard.recordLogin(ctx.Context, entityRef.EntityID)

		execResp.Status = providers.ExecComplete
		execResp.Assertion = token
	} else {
		execResp.Status = providers.ExecFailure
		execResp.Error = &ErrUserNotAuthenticated
	}

	logger.Debug(ctx.Context, "Authentication assertion executor execution completed",
		log.String("status", string(execResp.Status)))

	return execResp, nil
}

// resolveEntityReference resolves the authenticated user's entity reference and keeps the resolved
// AuthUser on the response. A client error means the user names no local entity.
func (a *authAssertExecutor) resolveEntityReference(ctx *providers.NodeContext,
	execResp *providers.ExecutorResponse) (*providers.EntityReference, *tidcommon.ServiceError, error) {
	authUser, entityRef, svcErr := a.authnProvider.GetEntityReference(ctx.Context, execResp.AuthUser)
	execResp.AuthUser = authUser
	if svcErr != nil {
		if svcErr.Type == tidcommon.ServerErrorType {
			return nil, nil, errors.New("something went wrong while fetching entity references")
		}
		return nil, errForEntityCategory(ErrFailedToIdentifyEntity, categoryUnscoped), nil
	}
	if entityRef == nil {
		return nil, nil, errors.New("entity reference resolved to nothing")
	}
	return entityRef, nil, nil
}

// refuseOutsideSignInBoundary returns the refusal for a bounded sign-in that decided no organization unit, or one
// the OU provider does not admit it to. A failed check is returned as a fault.
func (a *authAssertExecutor) refuseOutsideSignInBoundary(ctx *providers.NodeContext,
	logger *log.Logger) (*tidcommon.ServiceError, error) {
	if _, bounded := authnprovidercm.SignInBoundaryFrom(ctx.Context); !bounded {
		return nil, nil
	}
	ouID := ctx.RuntimeData[common.RuntimeKeyOUID]
	if ouID == "" {
		logger.Debug(ctx.Context, "Refused a bounded sign-in that decided no organization unit")
		return &ErrOrganizationNotResolved, nil
	}
	eligible, svcErr := a.ouService.IsEligibleOU(ctx.Context, ouID)
	if svcErr != nil {
		return nil, fmt.Errorf("failed to check whether the sign-in may land in its organization unit: %s",
			svcErr.Code)
	}
	if !eligible {
		logger.Debug(ctx.Context, "Refused a bounded sign-in outside its organization unit boundary")
		return &ErrNoAccessToApplication, nil
	}
	return nil, nil
}

// checkAssurance verifies that the assurance accumulated in this execution satisfies the
// request's acr_values and max_age. It returns ErrInteractionRequired when interaction
// (step-up or re-authentication) is required, or nil when the requirements are met.
func (a *authAssertExecutor) checkAssurance(ctx *providers.NodeContext,
	logger *log.Logger) *tidcommon.ServiceError {
	// acr_values: the completed authentication class must be one of the requested classes.
	requested := strings.Fields(common.RuntimeDataOrShared(ctx.RuntimeData, ctx.SharedRuntimeData,
		common.RuntimeKeyRequestedAuthClasses))
	if len(requested) > 0 {
		completed := ctx.RuntimeData[common.RuntimeKeySelectedAuthClass]
		if completed == "" || !slices.Contains(requested, completed) {
			logger.Debug(ctx.Context, "Accumulated assurance does not satisfy requested acr_values",
				log.String("completed", completed))
			return &ErrInteractionRequired
		}
	}

	// max_age: the subject must have authenticated within max_age seconds.
	if rawMaxAge, ok := ctx.RuntimeData[common.RuntimeKeyMaxAge]; ok && rawMaxAge != "" {
		maxAge, err := strconv.ParseInt(rawMaxAge, 10, 64)
		if err != nil || maxAge < 0 {
			// A malformed max_age is treated as no constraint.
			logger.Debug(ctx.Context, "Ignoring malformed max_age", log.String("maxAge", rawMaxAge))
			return nil
		}
		// A sign-in completed in this execution is as fresh as authentication gets. Its auth_time is
		// truncated to the second, so comparing it with the clock could read it a second old.
		if ctx.RuntimeData[common.RuntimeKeyAuthenticatedInExecution] == dataValueTrue {
			return nil
		}
		if time.Now().UTC().Unix()-a.resolveAuthTime(ctx) > maxAge {
			logger.Debug(ctx.Context, "Authentication is older than max_age; re-authentication required")
			return &ErrInteractionRequired
		}
	}

	return nil
}

// resolveAuthTime returns the Unix time at which the subject authenticated. On the SSO path
// this comes from the loaded session snapshot; otherwise the subject authenticated during this
// execution, so the current time is used.
func (a *authAssertExecutor) resolveAuthTime(ctx *providers.NodeContext) int64 {
	if raw, ok := ctx.RuntimeData[common.RuntimeKeyAuthTime]; ok && raw != "" {
		if ts, err := strconv.ParseInt(raw, 10, 64); err == nil {
			return ts
		}
	}
	return time.Now().UTC().Unix()
}

// addCorrelationClaim carries the flow's execution id onto the assertion so the authorization code
// minted from it, and the token issuance events that follow, report the same correlation identifier
// as the flow's own observability events.
func addCorrelationClaim(jwtClaims map[string]interface{}, executionID string) {
	if executionID == "" {
		return
	}
	jwtClaims[oauth2const.ClaimCorrelationID] = executionID
}

// reservedAssertionClaims are the assertion claims the server derives itself. App Native flows embed
// the subject's attributes directly in the assertion, so a schema attribute sharing one of these
// names would otherwise replace the server's value. That matters most for the subject identity: the
// replaced value would reach the authorization code and be reported as the event's subject, which is
// the mapped-attribute disclosure these claims exist to avoid.
var reservedAssertionClaims = map[string]bool{
	oauth2const.ClaimSubjectID:                   true,
	oauth2const.ClaimSubjectType:                 true,
	oauth2const.ClaimCorrelationID:               true,
	oauth2const.ClaimSessionID:                   true,
	oauth2const.ClaimTokenFamilyID:               true,
	oauth2const.ClaimGrantedAuthorizationDetails: true,
}

// addSubjectIdentityClaims carries the authenticated entity's resource ID and category onto the
// assertion. The assertion's sub claim holds the token subject, which the application may map to an
// attribute such as an email address, so these carry the opaque identity alongside it: token
// issuance reports the subject from them rather than from sub, and reads the category here instead
// of resolving the entity a second time.
func addSubjectIdentityClaims(jwtClaims map[string]interface{}, entityID, entityCategory string) {
	if entityID == "" {
		return
	}
	jwtClaims[oauth2const.ClaimSubjectID] = entityID
	if entityCategory != "" {
		jwtClaims[oauth2const.ClaimSubjectType] = entityCategory
	}
}

// recordResolvedAttributes puts the resolved attributes where the flow's shape requires them. A
// redirect-based flow caches them server-side and carries only the cache entry's id on the
// assertion; an App Native flow has no such round trip, so it embeds them in the assertion itself,
// skipping the reserved claims so a schema attribute cannot replace a value the server derived.
func (a *authAssertExecutor) recordResolvedAttributes(
	ctx *providers.NodeContext, jwtClaims map[string]interface{},
	resolvedAttributes map[string]interface{}, entityRef *providers.EntityReference, logger *log.Logger,
) error {
	ttlSecondsStr, exists := common.LookupRuntimeDataOrShared(ctx.RuntimeData, ctx.SharedRuntimeData,
		common.RuntimeKeyUserAttributesCacheTTLSeconds)
	if !exists {
		for attrKey, attrVal := range resolvedAttributes {
			if reservedAssertionClaims[attrKey] {
				continue
			}
			jwtClaims[attrKey] = attrVal
		}
		return nil
	}

	// Cache the session-only grants with the attributes, so a refresh can re-check scopes against them.
	sessionGrants := a.getSessionGrants(ctx)
	if len(resolvedAttributes) == 0 && sessionGrants == nil {
		return nil
	}

	ttlSeconds, err := strconv.ParseInt(ttlSecondsStr, 10, 64)
	if err != nil {
		logger.Error(ctx.Context, "Failed to parse TTL seconds from runtime data",
			log.String("key", common.RuntimeKeyUserAttributesCacheTTLSeconds),
			log.String("ttlValue", ttlSecondsStr),
			log.String("error", err.Error()))
		return errors.New("something went wrong while processing attribute cache configuration")
	}

	// Record the resolved identity alongside the attributes. A grant that later holds only this
	// entry's ID can then report the subject without resolving it again, including when the token's
	// sub is a mapped attribute and the resource ID is unrecoverable from it.
	attributeCache := &attributecache.AttributeCache{
		Attributes:      resolvedAttributes,
		TTLSeconds:      ttlSeconds,
		SubjectID:       entityRef.EntityID,
		SubjectCategory: entityRef.EntityCategory,
		SessionGrants:   sessionGrants,
	}
	result, creationErr := a.attributeCacheSvc.CreateAttributeCache(ctx.Context, attributeCache)
	if creationErr != nil {
		logger.Error(ctx.Context, "Failed to create attribute cache",
			log.String("error", creationErr.ErrorDescription.DefaultValue))
		return errors.New("failed to create attribute cache")
	}
	jwtClaims["aci"] = result.ID

	return nil
}

// sessionBinding returns the Session node's binding, or, with tracking on, new ids for a direct session when the
// flow recorded none.
func (a *authAssertExecutor) sessionBinding(ctx *providers.NodeContext) (sessionBinding, error) {
	sessionID := ctx.RuntimeData[common.RuntimeKeySSOSessionID]
	if a.sessionService == nil || ctx.Application.ID == "" || sessionID != "" {
		return sessionBinding{sessionID: sessionID, tokenFamilyID: ctx.RuntimeData[common.RuntimeKeyTokenFamilyID]}, nil
	}
	// Tracking off: no session, and not the family a Session node offered.
	if !a.sessionTracking {
		return sessionBinding{}, nil
	}
	sessionID, err := sysutils.GenerateUUIDv7()
	if err != nil {
		return sessionBinding{}, fmt.Errorf("failed to generate session id: %w", err)
	}
	// Never the family a Session node offered: after a skipped save it may be another subject's.
	tokenFamilyID, err := sysutils.GenerateUUIDv7()
	if err != nil {
		return sessionBinding{}, fmt.Errorf("failed to generate token family id: %w", err)
	}
	return sessionBinding{sessionID: sessionID, tokenFamilyID: tokenFamilyID, direct: true}, nil
}

// recordDirectSession records the direct session the assertion names, with the application as its participant.
func (a *authAssertExecutor) recordDirectSession(ctx *providers.NodeContext, entityRef *providers.EntityReference,
	binding sessionBinding) error {
	flowIn := session.SSOInputsFrom(ctx.Context)
	return a.sessionService.CreateDirect(ctx.Context, session.CreateDirectInput{
		SessionID:       binding.sessionID,
		SubjectID:       entityRef.EntityID,
		SubjectCategory: providers.EntityCategory(entityRef.EntityCategory),
		FlowID:          flowIn.FlowID,
		FlowVersion:     flowIn.FlowVersion,
		AppID:           ctx.Application.ID,
		TokenFamilyID:   binding.tokenFamilyID,
		ClientInfo:      sessionClientInfo(ctx),
	})
}

// generateAuthAssertion generates the authentication assertion token for the resolved subject.
func (a *authAssertExecutor) generateAuthAssertion(ctx *providers.NodeContext,
	execResp *providers.ExecutorResponse, entityRef *providers.EntityReference, binding sessionBinding,
	logger *log.Logger,
) (string, error) {
	tokenSub := ""

	jwtClaims := make(map[string]interface{})
	validityPeriod := int64(0)

	if ctx.Application.Assertion != nil {
		validityPeriod = ctx.Application.Assertion.ValidityPeriod
	}

	authenticatorRefs := a.extractAuthenticatorReferences(ctx.ExecutionHistory)

	// Generate assertion from engaged authenticators
	if len(authenticatorRefs) > 0 {
		assertionResult, svcErr := a.authAssertGenerator.GenerateAssertion(ctx.Context, authenticatorRefs)
		if svcErr != nil {
			if svcErr.Type == tidcommon.ServerErrorType {
				logger.Error(ctx.Context, "Failed to generate auth assertion",
					log.String("error", svcErr.Error.DefaultValue))
				return "", errors.New("something went wrong while generating auth assertion")
			}
			return "", errors.New("failed to generate auth assertion: " + svcErr.Error.DefaultValue)
		}

		jwtClaims["assurance"] = assertionResult.Context
	}

	// Include permissions in the JWT (see resolvePermissionsForClaim for the precedence chain).
	permissions, permissionErr := a.resolvePermissionsForClaim(ctx)
	if permissionErr != nil {
		return "", permissionErr
	}
	if permissions != "" {
		jwtClaims["authorized_permissions"] = permissions
	}

	if completedACR, exists := ctx.RuntimeData[common.RuntimeKeySelectedAuthClass]; exists && completedACR != "" {
		jwtClaims[oauth2const.ClaimCompletedAuthClass] = completedACR
	}

	// Carry the time the subject actually authenticated. On the SSO path that is the reused
	// session's authentication time, which is older than this assertion's iat; without the claim
	// the OAuth layer falls back to iat and auth_time advances on every authorization.
	jwtClaims[oauth2const.ClaimAuthTime] = a.resolveAuthTime(ctx)

	// Bind the assertion to the originating auth request so the corresponding callback can verify this assertion
	// authorizes the specific request it accompanies.
	if authReqID := common.RuntimeDataOrShared(ctx.RuntimeData, ctx.SharedRuntimeData,
		common.RuntimeKeyAuthorizationRequestID); authReqID != "" {
		jwtClaims[oauth2const.ClaimAuthorizationRequestID] = authReqID
	}

	if granted, ok := ctx.RuntimeData[common.RuntimeKeyConsentedAuthorizationDetails]; ok && granted != "" {
		jwtClaims[oauth2const.ClaimGrantedAuthorizationDetails] = json.RawMessage(granted)
	}
	if consentID := common.RuntimeDataOrShared(ctx.RuntimeData, ctx.SharedRuntimeData,
		common.RuntimeKeyOfflineAccessConsentID); consentID != "" {
		jwtClaims[oauth2const.ClaimConsentID] = consentID
	}
	if consentExpiry := common.RuntimeDataOrShared(ctx.RuntimeData, ctx.SharedRuntimeData,
		common.RuntimeKeyOfflineAccessConsentExpiresAt); consentExpiry != "" {
		if expiry, parseErr := strconv.ParseInt(consentExpiry, 10, 64); parseErr == nil && expiry > 0 {
			jwtClaims[oauth2const.ClaimConsentExpiry] = expiry
		}
	}

	addCorrelationClaim(jwtClaims, ctx.ExecutionID)

	// Bind the grant's tokens to the login's session.
	if binding.tokenFamilyID != "" {
		jwtClaims[oauth2const.ClaimTokenFamilyID] = binding.tokenFamilyID
	}
	if binding.sessionID != "" {
		jwtClaims[oauth2const.ClaimSessionID] = binding.sessionID
	}

	requiredAttributes := a.getRequiredUserAttributes(ctx)

	metadata := core.BuildGetAttributesMetadata(ctx)

	// Convert requested attributes from []string to *RequestedAttributes
	reqAttrs := &providers.RequestedAttributes{
		Attributes:    make(map[string]*providers.AttributeMetadataRequest),
		Verifications: nil,
	}
	for _, attrName := range requiredAttributes {
		reqAttrs.Attributes[attrName] = nil
	}

	// Ensure the configured subject attribute for this user type is fetched
	if mappedAttr := ctx.Application.SubjectAttribute[entityRef.EntityType]; mappedAttr != "" {
		if _, ok := reqAttrs.Attributes[mappedAttr]; !ok {
			reqAttrs.Attributes[mappedAttr] = nil
		}
	}

	authUser, attrResp, svcErr := a.authnProvider.GetUserAttributes(ctx.Context, reqAttrs, metadata, execResp.AuthUser)
	execResp.AuthUser = authUser
	if svcErr != nil {
		if svcErr.Type == tidcommon.ServerErrorType {
			return "", errors.New("something went wrong while fetching user attributes")
		}
		execResp.Status = providers.ExecFailure
		execResp.Error = &ErrAttributeRetrievalFailed
		return "", nil
	}

	fetchedAttributes := make(map[string]interface{})

	if attrResp != nil && len(attrResp.Attributes) > 0 {
		for attrName, attrResp := range attrResp.Attributes {
			if attrResp != nil {
				fetchedAttributes[attrName] = attrResp.Value
			}
		}
	}

	tokenSub = resolveSubject(ctx.Application.SubjectAttribute, entityRef.EntityType, fetchedAttributes,
		entityRef.EntityID)
	addSubjectIdentityClaims(jwtClaims, entityRef.EntityID, entityRef.EntityCategory)

	resolvedAttributes, attrErr := a.resolveUserAttributes(ctx, requiredAttributes, fetchedAttributes,
		entityRef.EntityID, entityRef.EntityCategory, entityRef.EntityType, entityRef.OUID)
	if attrErr != nil {
		return "", attrErr
	}

	if err := a.appendVerificationClaims(ctx.Context, requiredAttributes, resolvedAttributes, attrResp,
		entityRef); err != nil {
		return "", err
	}

	if err := a.recordResolvedAttributes(ctx, jwtClaims, resolvedAttributes, entityRef, logger); err != nil {
		return "", err
	}

	jwtClaims["aud"] = ctx.EntityID
	// iss is set to the default issuer configured in the JWT service, which is typically the server's base URL.
	token, _, err := a.jwtService.GenerateJWT(
		ctx.Context, tokenSub, "", validityPeriod, jwtClaims, jwt.TokenTypeJWT, "")
	if err != nil {
		logger.Error(ctx.Context, "Failed to generate JWT token",
			log.String("error", err.Error.DefaultValue))
		return "", errors.New("failed to generate JWT token: " + err.Error.DefaultValue)
	}

	return token, nil
}

// resolveSubject returns the token subject for the user: the value of the attribute mapped for the
// user's type in the application's subject-attribute config, or defaultSub when there is no mapping
// for the type or the mapped attribute has no string value in attrs.
func resolveSubject(
	mapping map[string]string, userType string, attrs map[string]interface{}, defaultSub string,
) string {
	mappedAttr := mapping[userType]
	if mappedAttr == "" {
		return defaultSub
	}
	if value, ok := attrs[mappedAttr].(string); ok && value != "" {
		return value
	}
	return defaultSub
}

// extractAuthenticatorReferences extracts authenticator references from execution history.
func (a *authAssertExecutor) extractAuthenticatorReferences(
	history map[string]*providers.NodeExecutionRecord) []authncm.AuthenticatorReference {
	refs := make([]authncm.AuthenticatorReference, 0)
	seenAuthenticators := make(map[string]bool)

	for _, record := range history {
		if record.ExecutorType != providers.ExecutorTypeAuthentication {
			continue
		}
		if record.Status != providers.FlowStatusComplete {
			continue
		}
		if provesNoFactor(record) {
			continue
		}

		// Map executor name to the authn service name
		authnServiceName := getAuthnServiceName(record.ExecutorName)
		if authnServiceName == "" {
			continue
		}

		// Skip if we've already seen this authenticator
		if seenAuthenticators[authnServiceName] {
			continue
		}
		seenAuthenticators[authnServiceName] = true

		refs = append(refs, authncm.AuthenticatorReference{
			Authenticator: authnServiceName,
			Step:          record.Step,
			Timestamp:     record.EndTime,
		})
	}

	// Sort by step field
	sort.Slice(refs, func(i, j int) bool {
		return refs[i].Step < refs[j].Step
	})

	// Renumber Step field to be auth step
	for i := range refs {
		refs[i].Step = i + 1
	}

	return refs
}

// getRequiredUserAttributes determines the list of user attribute keys that should be included in the
// assertion based on runtime and application configuration. When consented attributes are set, the result
// is the requested attributes restricted to the consented ones.
func (a *authAssertExecutor) getRequiredUserAttributes(ctx *providers.NodeContext) []string {
	logger := a.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))

	requestedAttributes := a.getRequestedUserAttributes(ctx)

	// Attributes are restricted to the consented ones when RuntimeKeyConsentedAttributes is set.
	consentedAttrsStr, hasConsentedAttrs := ctx.RuntimeData[common.RuntimeKeyConsentedAttributes]
	if !hasConsentedAttrs {
		return requestedAttributes
	}

	logger.Debug(ctx.Context, "Restricting user attributes to consented attributes")
	consentedAttributes := strings.Fields(consentedAttrsStr)
	userAttributes := make([]string, 0, len(requestedAttributes))
	for _, attr := range requestedAttributes {
		if slices.Contains(consentedAttributes, attr) && !slices.Contains(userAttributes, attr) {
			userAttributes = append(userAttributes, attr)
		}
	}
	return userAttributes
}

// getRequestedUserAttributes determines the list of user attribute keys requested for the assertion
// from the runtime data, falling back to the application configuration.
func (a *authAssertExecutor) getRequestedUserAttributes(ctx *providers.NodeContext) (userAttributes []string) {
	logger := a.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))

	// Check for essential/ optional attributes in runtime data.
	// If present, we should apply attribute filtering based on these attributes
	_, essentialExists := common.LookupRuntimeDataOrShared(ctx.RuntimeData, ctx.SharedRuntimeData,
		common.RuntimeKeyRequiredEssentialAttributes)
	_, optionalExists := common.LookupRuntimeDataOrShared(ctx.RuntimeData, ctx.SharedRuntimeData,
		common.RuntimeKeyRequiredOptionalAttributes)

	if essentialExists || optionalExists {
		userAttributes = []string{}
		logger.Debug(ctx.Context,
			"Essential/ optional attributes exists in runtime data. Applying attribute filtering")

		if essentialExists {
			logger.Debug(ctx.Context, "Adding required essential attributes to user attributes list")
			userAttributes = append(userAttributes, strings.Fields(common.RuntimeDataOrShared(ctx.RuntimeData,
				ctx.SharedRuntimeData, common.RuntimeKeyRequiredEssentialAttributes))...)
		}
		if optionalExists {
			logger.Debug(ctx.Context, "Adding required optional attributes to user attributes list")
			userAttributes = append(userAttributes, strings.Fields(common.RuntimeDataOrShared(ctx.RuntimeData,
				ctx.SharedRuntimeData, common.RuntimeKeyRequiredOptionalAttributes))...)
		}

		return userAttributes
	}

	// If no essential/ optional attributes specified, fallback to application token config
	if ctx.Application.Assertion != nil {
		logger.Debug(ctx.Context, "Adding application token attributes to user attributes list")
		return ctx.Application.Assertion.UserAttributes
	}

	logger.Debug(ctx.Context, "No user attributes configured for inclusion in assertion")
	return []string{}
}

// resolveUserAttributes resolves the user attributes map from the requested attributes.
func (a *authAssertExecutor) resolveUserAttributes(
	ctx *providers.NodeContext,
	requestedAttributes []string,
	fetchedAttributes map[string]interface{},
	userID, entityCategory, userType, ouID string,
) (map[string]interface{}, error) {
	// An opaque JWT/JWE from the authn provider is passed through as-is, bypassing the
	// requested-attributes allow-list: it isn't an individual claim to filter, it's the whole payload.
	if rawJWT, ok := fetchedAttributes[providers.RawJWTAttributeKey]; ok {
		return map[string]interface{}{providers.RawJWTAttributeKey: rawJWT}, nil
	}

	if len(requestedAttributes) == 0 {
		return nil, nil
	}

	attributes := make(map[string]interface{})

	standardClaims := oauth2const.GetStandardClaims()

	extIdentity := core.GetExternalIdentity(ctx.RuntimeData)
	sessionAttributes := getSessionAttributes(ctx.RuntimeData)
	for _, attr := range requestedAttributes {
		// Skip attributes that are handled separately
		if attr == oauth2const.UserAttributeGroups ||
			attr == oauth2const.UserAttributeRoles ||
			attr == oauth2const.ClaimUserType ||
			attr == oauth2const.ClaimUserTypeHandle ||
			attr == oauth2const.ClaimUserTypeName ||
			attr == oauth2const.ClaimOUID ||
			attr == oauth2const.ClaimOUName ||
			attr == oauth2const.ClaimOUHandle {
			continue
		}

		// Skip standard JWT claims if present in the user attributes
		if slices.Contains(standardClaims, attr) {
			continue
		}

		// Check runtime data
		if val, exists := ctx.RuntimeData[attr]; exists && val != "" {
			attributes[attr] = val
			continue
		}
		// A federated sign-in that keeps attributes to the session never updates the stored profile, so
		// its values win over the stored ones.
		if val, exists := sessionAttributes[attr]; exists {
			attributes[attr] = val
			continue
		}
		// Check for the attribute in attributes fetched from user/authentication provider
		if fetchedAttributes != nil {
			if val, ok := fetchedAttributes[attr]; ok {
				attributes[attr] = val
				continue
			}
		}
		// External claims are only a fallback and must never take priority over runtime data or the
		// stored profile, since a linked sign-in resolves to a local user whose profile it must not rewrite.
		if val, exists := extIdentity.Claim(attr); exists && val != "" {
			attributes[attr] = val
			continue
		}
	}

	// Append computed attributes (groups, roles, userType, OU details)
	if err := a.appendComputedAttributes(ctx, requestedAttributes, attributes,
		userID, entityCategory, userType, ouID); err != nil {
		return nil, err
	}

	return attributes, nil
}

// appendVerificationClaims sets each requested verification claim the server issues for the user's type,
// replacing any value resolved for that name. A claim is released only with its contact, and is false
// when the released value is not the one the verification status was read for.
func (a *authAssertExecutor) appendVerificationClaims(ctx context.Context, requestedAttributes []string,
	attributes map[string]interface{}, attrResp *providers.AttributesResponse,
	entityRef *providers.EntityReference) error {
	if !slices.ContainsFunc(requestedAttributes, entitytypemodel.IsVerificationClaimName) {
		return nil
	}

	if _, ok := attributes[providers.RawJWTAttributeKey]; ok {
		return nil
	}

	contacts, err := verificationClaimContacts(ctx, a.entityTypeService, entityRef.EntityCategory,
		entityRef.EntityType)
	if err != nil {
		return err
	}

	for name, contact := range contacts {
		if !slices.Contains(requestedAttributes, name) {
			continue
		}

		delete(attributes, name)

		released, ok := attributes[contact].(string)
		if !ok {
			continue
		}

		verified := false
		if attrResp != nil {
			if fetched := attrResp.Attributes[contact]; fetched != nil && fetched.Value == released {
				verified = fetched.AssuranceMetadataResponse != nil && fetched.AssuranceMetadataResponse.IsVerified
			}
		}

		attributes[name] = verified
	}

	return nil
}

// appendComputedAttributes appends computed/derived attributes (groups, roles, userType, OU details) to the claims.
func (a *authAssertExecutor) appendComputedAttributes(
	ctx *providers.NodeContext,
	requestedAttributes []string,
	attributes map[string]interface{},
	userID, entityCategory, userType, ouID string,
) error {
	groupsRequested := slices.Contains(requestedAttributes, oauth2const.UserAttributeGroups)
	rolesRequested := slices.Contains(requestedAttributes, oauth2const.UserAttributeRoles)

	// Fetch all user groups once if either groups or roles are requested.
	if (groupsRequested || rolesRequested) && userID != "" {
		allGroups, err := a.fetchAllUserGroups(ctx.Context, userID)
		if err != nil {
			return err
		}
		mappedGroups, mappedRoleIDs, err := a.getSessionOnlyMappedGroupsAndRoles(ctx, allGroups)
		if err != nil {
			return err
		}
		allGroups = append(allGroups, mappedGroups...)

		if groupsRequested {
			a.appendGroupsToClaims(allGroups, attributes)
		}

		if rolesRequested {
			if err := a.appendRolesToClaims(ctx, allGroups, mappedRoleIDs, attributes, userID); err != nil {
				return err
			}
		}
	}

	// Add user type claims (userType, userTypeHandle, userTypeName)
	if err := a.appendUserTypeDetailsToClaims(ctx.Context, entityCategory, userType,
		attributes, requestedAttributes); err != nil {
		return err
	}

	// Add OU details to the claims
	ouAttributesConfigured := slices.Contains(requestedAttributes, oauth2const.ClaimOUID) ||
		slices.Contains(requestedAttributes, oauth2const.ClaimOUName) ||
		slices.Contains(requestedAttributes, oauth2const.ClaimOUHandle)
	if boundary, bounded := authnprovidercm.SignInBoundaryFrom(ctx.Context); bounded && boundary.OUID != "" {
		ouID = boundary.OUID
	}
	if ouAttributesConfigured && ouID != "" {
		if err := a.appendOUDetailsToClaims(
			ctx.Context, ouID, attributes, requestedAttributes); err != nil {
			return err
		}
	}

	return nil
}

// appendUserTypeDetailsToClaims appends user-type claims (userType, userTypeHandle, userTypeName)
// to the JWT claims. userType carries the display name to preserve pre-handle behavior, while
// userTypeHandle and userTypeName expose the new fields explicitly.
func (a *authAssertExecutor) appendUserTypeDetailsToClaims(ctx context.Context, entityCategory, handle string,
	jwtClaims map[string]interface{}, userAttributes []string) error {
	wantUserType := slices.Contains(userAttributes, oauth2const.ClaimUserType)
	wantHandle := slices.Contains(userAttributes, oauth2const.ClaimUserTypeHandle)
	wantName := slices.Contains(userAttributes, oauth2const.ClaimUserTypeName)
	if !wantUserType && !wantHandle && !wantName {
		return nil
	}
	if handle == "" {
		return nil
	}

	displayName := handle
	if (wantUserType || wantName) && a.entityTypeService != nil {
		category, ok := typeCategoryFromEntityCategory(entityCategory)
		if ok {
			entityType, svcErr := a.entityTypeService.GetEntityTypeByHandle(ctx, category, handle)
			if svcErr != nil {
				return fmt.Errorf("failed to fetch entity type details for handle %s: code: %s, description: %s",
					handle, svcErr.Code, svcErr.ErrorDescription.DefaultValue)
			} else if entityType != nil && entityType.DisplayName != "" {
				displayName = entityType.DisplayName
			}
		}
	}

	if wantUserType {
		jwtClaims[oauth2const.ClaimUserType] = displayName
	}
	if wantHandle {
		jwtClaims[oauth2const.ClaimUserTypeHandle] = handle
	}
	if wantName {
		jwtClaims[oauth2const.ClaimUserTypeName] = displayName
	}

	return nil
}

// typeCategoryFromEntityCategory maps the entity-category string carried on an EntityReference
// to the entitytype package's TypeCategory enum.
func typeCategoryFromEntityCategory(entityCategory string) (entitytype.TypeCategory, bool) {
	switch providers.EntityCategory(entityCategory) {
	case providers.EntityCategoryUser:
		return entitytype.TypeCategoryUser, true
	case providers.EntityCategoryAgent:
		return entitytype.TypeCategoryAgent, true
	default:
		return "", false
	}
}

// appendOUDetailsToClaims appends organization unit details to the JWT claims.
// Only adds attributes that are configured in userAttributes.
func (a *authAssertExecutor) appendOUDetailsToClaims(ctx context.Context, ouID string,
	jwtClaims map[string]interface{}, userAttributes []string) error {
	organizationUnit, svcErr := a.ouService.GetOrganizationUnit(ctx, ouID)
	if svcErr != nil {
		return fmt.Errorf("failed to fetch organization unit details for ouId %s: code: %s, description: %s",
			ouID, svcErr.Code, svcErr.ErrorDescription.DefaultValue)
	}

	// Only add ouId if configured
	if slices.Contains(userAttributes, oauth2const.ClaimOUID) {
		jwtClaims[oauth2const.ClaimOUID] = organizationUnit.ID
	}

	// Only add ouName if configured
	if slices.Contains(userAttributes, oauth2const.ClaimOUName) && organizationUnit.Name != "" {
		jwtClaims[oauth2const.ClaimOUName] = organizationUnit.Name
	}

	// Only add ouHandle if configured
	if slices.Contains(userAttributes, oauth2const.ClaimOUHandle) && organizationUnit.Handle != "" {
		jwtClaims[oauth2const.ClaimOUHandle] = organizationUnit.Handle
	}

	return nil
}

// fetchAllUserGroups retrieves all groups a user belongs to, including groups inherited through
// nested group membership.
func (a *authAssertExecutor) fetchAllUserGroups(
	ctx context.Context, userID string) ([]providers.EntityGroup, error) {
	if a.entityProvider == nil || userID == "" {
		return nil, nil
	}

	groups, err := a.entityProvider.GetTransitiveEntityGroups(ctx, userID)
	if err != nil {
		a.logger.Error(ctx, "Failed to fetch transitive user groups",
			log.MaskedString(log.LoggerKeyUserID, userID), log.Any("error", err))
		return nil, errors.New("something went wrong while fetching user groups: " + err.Error())
	}

	return groups, nil
}

// getSessionGrants returns the authorization the federated login granted without storing it, or nil
// when there is none.
func (a *authAssertExecutor) getSessionGrants(ctx *providers.NodeContext) *attributecache.SessionGrants {
	// Cache the mapped groups without their ancestors, so a refresh resolves the ancestors they have then.
	_, sessionRoleIDs := getSessionGroupAndRoleIDs(ctx.RuntimeData)
	grants := &attributecache.SessionGrants{
		GroupIDs:    sysutils.ParseStringArray(ctx.RuntimeData[common.RuntimeKeySessionDirectGroupIDs], " "),
		RoleIDs:     sessionRoleIDs,
		Permissions: extractMappedPermissions(ctx, a.logger),
	}
	if len(grants.GroupIDs) == 0 && len(grants.RoleIDs) == 0 && len(grants.Permissions) == 0 {
		return nil
	}
	return grants
}

// getSessionOnlyMappedGroupsAndRoles returns the session-only mapped groups not in storedGroups, and
// the session-only mapped role IDs.
func (a *authAssertExecutor) getSessionOnlyMappedGroupsAndRoles(
	ctx *providers.NodeContext, storedGroups []providers.EntityGroup,
) ([]providers.EntityGroup, []string, error) {
	mappedGroupIDs, mappedRoleIDs := getSessionGroupAndRoleIDs(ctx.RuntimeData)
	mappedGroupIDs = slices.DeleteFunc(mappedGroupIDs, func(id string) bool {
		return slices.ContainsFunc(storedGroups, func(g providers.EntityGroup) bool { return g.ID == id })
	})
	if len(mappedGroupIDs) == 0 {
		return nil, mappedRoleIDs, nil
	}

	groups, svcErr := a.groupService.GetGroupsByIDs(ctx.Context, mappedGroupIDs)
	if svcErr != nil {
		return nil, nil, fmt.Errorf("failed to fetch mapped groups %v: %s",
			mappedGroupIDs, svcErr.ErrorDescription.DefaultValue)
	}
	mappedGroups := make([]providers.EntityGroup, 0, len(groups))
	for _, id := range mappedGroupIDs {
		if g, ok := groups[id]; ok {
			mappedGroups = append(mappedGroups, providers.EntityGroup{ID: g.ID, Name: g.Name, OUID: g.OUID})
		}
	}
	return mappedGroups, mappedRoleIDs, nil
}

// appendGroupsToClaims appends pre-fetched user groups to the JWT claims.
func (a *authAssertExecutor) appendGroupsToClaims(
	groups []providers.EntityGroup, jwtClaims map[string]interface{}) {
	userGroups := make([]string, 0, len(groups))
	for _, group := range groups {
		userGroups = append(userGroups, group.Name)
	}

	if len(userGroups) > 0 {
		jwtClaims[oauth2const.UserAttributeGroups] = userGroups
	}
}

// appendRolesToClaims appends user roles to the JWT claims using pre-fetched groups for role resolution,
// along with the roles of mappedRoleIDs. Mapped roles that no longer exist are skipped.
func (a *authAssertExecutor) appendRolesToClaims(ctx *providers.NodeContext, groups []providers.EntityGroup,
	mappedRoleIDs []string, jwtClaims map[string]interface{}, userID string) error {
	logger := a.logger.With(log.MaskedString(log.LoggerKeyUserID, userID))

	groupIDs := make([]string, 0, len(groups))
	for _, g := range groups {
		groupIDs = append(groupIDs, g.ID)
	}

	roles, svcErr := a.roleService.GetUserRoles(ctx.Context, userID, groupIDs, "")
	if svcErr != nil {
		logger.Error(ctx.Context, "Failed to fetch user roles",
			log.MaskedString(log.LoggerKeyUserID, userID),
			log.Any("error", svcErr))
		return errors.New("something went wrong while fetching user roles: " + svcErr.ErrorDescription.DefaultValue)
	}

	if len(mappedRoleIDs) > 0 {
		mappedRoles, svcErr := a.roleService.GetRolesByIDs(ctx.Context, mappedRoleIDs)
		if svcErr != nil {
			return fmt.Errorf("failed to fetch mapped roles: %s", svcErr.ErrorDescription.DefaultValue)
		}
		for _, id := range mappedRoleIDs {
			if mappedRole, ok := mappedRoles[id]; ok && !slices.Contains(roles, mappedRole.Name) {
				roles = append(roles, mappedRole.Name)
			}
		}
	}

	if len(roles) > 0 {
		jwtClaims[oauth2const.UserAttributeRoles] = roles
	}

	return nil
}

// resolvePermissionsForClaim returns the permission set to embed in the assertion. When consented
// permissions are set, the result is the authorized permissions the consented set covers, which is
// empty when the authz executor did not run. Otherwise the authorized set is returned directly. Raw
// requested permissions are intentionally not used — the authz executor must validate them first.
func (a *authAssertExecutor) resolvePermissionsForClaim(ctx *providers.NodeContext) (string, error) {
	authorized := ctx.RuntimeData[authorizedPermissionsKey]
	consented, hasConsented := ctx.RuntimeData[common.RuntimeKeyConsentedPermissions]
	if !hasConsented {
		return authorized, nil
	}
	if authorized == "" || consented == "" {
		return "", nil
	}
	delimiter := ""
	if resourceServerID := ctx.RuntimeData[common.RuntimeKeyResourceServerID]; resourceServerID != "" {
		if a.resourceService == nil {
			return "", errors.New("resource server provider is not configured")
		}
		server, svcErr := a.resourceService.GetResourceServer(
			security.WithRuntimeContext(ctx.Context), resourceServerID)
		if svcErr != nil {
			return "", fmt.Errorf("failed to resolve permission resource server: %s", svcErr.Code)
		}
		if server == nil {
			return "", errors.New("permission resource server resolved to nothing")
		}
		if server.HierarchicalPermissions {
			delimiter = server.Delimiter
		}
	}
	return consentedSubset(authorized, consented, delimiter), nil
}

// consentedSubset returns the authorized permissions that a consented permission covers, so an
// approved resource answers for the authorized permissions beneath it. An empty delimiter preserves
// exact matching.
func consentedSubset(authorized, consented, delimiter string) string {
	if authorized == "" || consented == "" {
		return ""
	}
	approved := strings.Fields(consented)

	authorizedPermissions := strings.Fields(authorized)
	out := make([]string, 0, len(authorizedPermissions))
	for _, permission := range authorizedPermissions {
		if slices.Contains(out, permission) || !security.AnyPermissionCovers(approved, permission, delimiter) {
			continue
		}
		out = append(out, permission)
	}
	return strings.Join(out, " ")
}
