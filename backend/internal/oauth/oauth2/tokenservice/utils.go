// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package tokenservice

import (
	"maps"
	"time"

	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/thunder-id/thunderid/internal/attributecache"
	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	entitypkg "github.com/thunder-id/thunderid/internal/entity"
	"github.com/thunder-id/thunderid/internal/idp"
	oauthconfig "github.com/thunder-id/thunderid/internal/oauth/config"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/model"
	oauth2utils "github.com/thunder-id/thunderid/internal/oauth/oauth2/utils"
	syscontext "github.com/thunder-id/thunderid/internal/system/context"
	"github.com/thunder-id/thunderid/internal/system/log"
	systemutils "github.com/thunder-id/thunderid/internal/system/utils"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// ParseScopes parses a space-separated scope string into a slice of scope strings.
func ParseScopes(scopeString string) []string {
	trimmed := strings.TrimSpace(scopeString)
	if trimmed == "" {
		return []string{}
	}

	// Split by space and filter out empty strings
	parts := strings.Split(trimmed, " ")
	scopes := make([]string, 0, len(parts))
	for _, part := range parts {
		if part != "" {
			scopes = append(scopes, part)
		}
	}
	return scopes
}

// JoinScopes joins a slice of scope strings into a space-separated string.
func JoinScopes(scopes []string) string {
	return strings.Join(scopes, " ")
}

// ResolveTokenConfig resolves the token configuration from the OAuth app or falls back to global config.
// accessValidityPeriod is the token subject's configured access-token validity (0 to use the
// global default); it is only consulted for TokenTypeAccess.
func ResolveTokenConfig(
	cfg oauthconfig.Config, oauthApp *providers.OAuthClient, tokenType TokenType,
	accessValidityPeriod int64,
) *TokenConfig {
	tokenConfig := &TokenConfig{
		Issuer:         cfg.JWT.Issuer,
		ValidityPeriod: cfg.JWT.ValidityPeriod,
	}

	// Override with token-type specific configuration if available
	switch tokenType {
	case TokenTypeAccess:
		if accessValidityPeriod > 0 {
			tokenConfig.ValidityPeriod = accessValidityPeriod
		}
	case TokenTypeID:
		if oauthApp != nil && oauthApp.Token != nil && oauthApp.Token.IDToken != nil {
			if oauthApp.Token.IDToken.ValidityPeriod > 0 {
				tokenConfig.ValidityPeriod = oauthApp.Token.IDToken.ValidityPeriod
			}
			tokenConfig.SigningAlg = oauthApp.Token.IDToken.SigningAlg
		}
	case TokenTypeRefresh:
		if cfg.OAuth.RefreshToken.ValidityPeriod > 0 {
			tokenConfig.ValidityPeriod = cfg.OAuth.RefreshToken.ValidityPeriod
		}
		if oauthApp != nil && oauthApp.Token != nil && oauthApp.Token.RefreshToken != nil {
			if oauthApp.Token.RefreshToken.ValidityPeriod > 0 {
				tokenConfig.ValidityPeriod = oauthApp.Token.RefreshToken.ValidityPeriod
			}
		}
	}

	return tokenConfig
}

// ResolveUserAttributesCacheTTL keeps the attributes available through redemption and the life of
// the longest-lived token that can use them. The grant supplies its own redemption window in seconds.
func ResolveUserAttributesCacheTTL(cfg oauthconfig.Config, app *providers.OAuthClient, redemptionWindow int64) int64 {
	accessValidity := app.UserAccessTokenConfig().ValidityPeriodOrZero()
	validity := ResolveTokenConfig(cfg, app, TokenTypeAccess, accessValidity).ValidityPeriod
	if app.IsAllowedGrantType(providers.GrantTypeRefreshToken) {
		validity = max(validity, ResolveTokenConfig(cfg, app, TokenTypeRefresh, 0).ValidityPeriod)
	}
	return validity + redemptionWindow + constants.AttributeCacheTTLBufferSeconds
}

// extractStringClaim safely extracts a non-empty string claim from a claims map.
func extractStringClaim(claims map[string]interface{}, key string) (string, error) {
	value, ok := claims[key]
	if !ok {
		return "", fmt.Errorf("missing claim: %s", key)
	}

	strValue, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("claim %s is not a string", key)
	}

	if strValue == "" {
		return "", fmt.Errorf("claim %s is empty", key)
	}

	return strValue, nil
}

// extractAudiences returns the JWT "aud" claim as a []string, accepting either
// the RFC 7519 §4.1.3 string form or the array form. Returns an error when the
// claim is missing, empty, or has an unsupported type.
func extractAudiences(claims map[string]interface{}) ([]string, error) {
	value, ok := claims["aud"]
	if !ok {
		return nil, fmt.Errorf("missing claim: aud")
	}

	switch v := value.(type) {
	case string:
		if v == "" {
			return nil, fmt.Errorf("claim aud is empty")
		}
		return []string{v}, nil
	case []interface{}:
		if len(v) == 0 {
			return nil, fmt.Errorf("claim aud is an empty array")
		}
		result := make([]string, 0, len(v))
		for _, item := range v {
			s, ok := item.(string)
			if !ok || s == "" {
				return nil, fmt.Errorf("claim aud array contains a non-string or empty element")
			}
			result = append(result, s)
		}
		return result, nil
	default:
		return nil, fmt.Errorf("claim aud has unsupported type")
	}
}

// isPastSelfIssuedExp reports whether a token this server issued has reached its exp. The issuer and
// the validator share one clock, so no clock-skew leeway applies.
func isPastSelfIssuedExp(claims map[string]interface{}) bool {
	exp, err := extractInt64Claim(claims, constants.ClaimExp)
	return err == nil && time.Now().Unix() >= exp
}

// extractInt64Claim safely extracts an int64 claim from a claims map.
func extractInt64Claim(claims map[string]interface{}, key string) (int64, error) {
	value, ok := claims[key]
	if !ok {
		return 0, fmt.Errorf("missing claim: %s", key)
	}

	// JSON numbers are decoded as float64
	switch v := value.(type) {
	case float64:
		return int64(v), nil
	case int64:
		return v, nil
	case int:
		return int64(v), nil
	default:
		return 0, fmt.Errorf("claim %s is not a number", key)
	}
}

// extractStringSliceClaim extracts a claim that may be a string or a JSON array of strings.
// Returns nil if the claim is missing or not a recognized type.
func extractStringSliceClaim(claims map[string]interface{}, key string) []string {
	value, ok := claims[key]
	if !ok {
		return nil
	}

	switch v := value.(type) {
	case string:
		if v == "" {
			return nil
		}
		return []string{v}
	case []interface{}:
		result := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok && s != "" {
				result = append(result, s)
			}
		}
		if len(result) == 0 {
			return nil
		}
		return result
	default:
		return nil
	}
}

// extractScopesFromClaims extracts and parses scopes from a claims map.
func extractScopesFromClaims(claims map[string]interface{}, isAuthAssertion bool) []string {
	scopeValue, ok := claims["scope"]
	if ok {
		scopeString, ok := scopeValue.(string)
		if ok && scopeString != "" {
			return ParseScopes(scopeString)
		}
	}

	// This allows auth assertions with authorized_permissions to be used in token exchange
	if isAuthAssertion {
		authorizedPermsValue, ok := claims["authorized_permissions"]
		if ok {
			authorizedPermsString, ok := authorizedPermsValue.(string)
			if ok && authorizedPermsString != "" {
				return ParseScopes(authorizedPermsString)
			}
		}
	}

	return []string{}
}

// getStandardJWTClaims returns the standard JWT claims that should be excluded from user attributes.
func getStandardJWTClaims() map[string]bool {
	return map[string]bool{
		"sub":       true,
		"iss":       true,
		"aud":       true,
		"exp":       true,
		"nbf":       true,
		"iat":       true,
		"jti":       true,
		"scope":     true,
		"client_id": true,
		"act":       true,
	}
}

// ExtractUserAttributes extracts user attributes from JWT claims by filtering out standard claims.
func ExtractUserAttributes(claims map[string]interface{}) map[string]interface{} {
	standardClaims := getStandardJWTClaims()

	userAttributes := make(map[string]interface{})
	for key, value := range claims {
		if !standardClaims[key] {
			userAttributes[key] = value
		}
	}

	return userAttributes
}

// FetchUserAttributes fetches user attributes and merges default claims and groups into the return map.
// Callers should log errors with their own context.
func FetchUserAttributes(
	ctx context.Context,
	attrCacheService attributecache.AttributeCacheServiceInterface,
	allowedClaims []string,
	attributeCacheKey string,
) (map[string]interface{}, error) {
	attrs := make(map[string]interface{})

	// Helper to check if a claim should be included
	shouldInclude := func(claimName string) bool {
		// An opaque JWT/JWE from the identity system is not a configured claim, so it is never
		// gated by the allow-list.
		if claimName == providers.RawJWTAttributeKey {
			return true
		}
		if len(allowedClaims) == 0 {
			return false // Only add special claims if explicitly allowed
		}
		return slices.Contains(allowedClaims, claimName)
	}

	if attributeCacheKey != "" {
		attrCache, err := attrCacheService.GetAttributeCache(ctx, attributeCacheKey)
		if err != nil {
			return nil, fmt.Errorf("failed to fetch attribute cache: %s", err.Error)
		}
		if attrCache == nil || attrCache.Attributes == nil {
			return nil, fmt.Errorf("attribute cache not found for key: %s", attributeCacheKey)
		}
		for key, value := range attrCache.Attributes {
			if shouldInclude(key) {
				attrs[key] = value
			}
		}
	}

	return attrs, nil
}

// BuildClaims builds claims by merging scope-based claims with explicit claims request.
// Explicit claims override scope claims. Returns empty if allowedUserAttributes is not configured.
// The requestedClaims should contain only the relevant claims map (IDToken or UserInfo) for the target.
func BuildClaims(
	scopes []string,
	requestedClaims map[string]*model.IndividualClaimRequest,
	userAttributes map[string]interface{},
	scopeClaimsMapping map[string][]string,
	allowedUserAttributes []string,
) map[string]interface{} {
	result := make(map[string]interface{})

	// Check for openid scope first
	hasOpenIDScope := slices.Contains(scopes, constants.ScopeOpenID)
	if !hasOpenIDScope || userAttributes == nil {
		return result
	}

	// Build scope claims
	scopeClaims := buildClaimsFromScopes(scopes, userAttributes, scopeClaimsMapping, allowedUserAttributes)

	// Process explicit claims request if present
	if requestedClaims != nil {
		explicitClaims := buildClaimsFromRequest(requestedClaims, userAttributes, allowedUserAttributes)

		// Add scope claims that are not explicitly requested
		for k, v := range scopeClaims {
			if _, explicitlyRequested := requestedClaims[k]; !explicitlyRequested {
				result[k] = v
			}
		}

		// Add validated explicit claims (takes precedence over scope claims)
		for claimName, value := range explicitClaims {
			result[claimName] = value
		}
	} else {
		// No explicit claims request, add all scope claims
		for k, v := range scopeClaims {
			result[k] = v
		}
	}

	return result
}

// buildClaimsFromScopes builds claims from OIDC scopes based on scope-to-claims mapping.
func buildClaimsFromScopes(
	scopes []string,
	userAttributes map[string]interface{},
	scopeClaimsMapping map[string][]string,
	allowedUserAttributes []string,
) map[string]interface{} {
	claims := make(map[string]interface{})

	if len(allowedUserAttributes) == 0 || userAttributes == nil || len(scopes) == 0 {
		return claims
	}

	// For each scope, get the claims it releases: the app's mapping, or the standard OIDC set
	for _, scope := range scopes {
		// Add claims if they're in user attributes and allowed in config
		for _, claim := range oauth2utils.ResolveScopeClaims(scope, scopeClaimsMapping) {
			if slices.Contains(allowedUserAttributes, claim) {
				if value, ok := userAttributes[claim]; ok && value != nil {
					claims[claim] = value
				}
			}
		}
	}

	return claims
}

// buildClaimsFromRequest builds claims from explicit claims parameter.
// Returns empty if allowedUserAttributes is not configured.
// Filters claims by availability, allowed attributes, and value/values constraints.
func buildClaimsFromRequest(
	requestedClaims map[string]*model.IndividualClaimRequest,
	userAttributes map[string]interface{},
	allowedUserAttributes []string,
) map[string]interface{} {
	result := make(map[string]interface{})

	if requestedClaims == nil || userAttributes == nil {
		return result
	}

	// Return empty if no allowed attributes configured
	if len(allowedUserAttributes) == 0 {
		return result
	}

	// Process each requested claim
	for claimName, claimReq := range requestedClaims {
		// Check if claim value is available in user attributes
		value, exists := userAttributes[claimName]
		if !exists || value == nil {
			// Per OIDC spec, it's not an error to not return a requested claim
			continue
		}

		// Check if this claim is allowed by app config
		if !slices.Contains(allowedUserAttributes, claimName) {
			continue
		}

		// Check value/values constraints if specified
		if claimReq != nil && !claimReq.MatchesValue(value) {
			// Value doesn't match the requested constraint, skip this claim
			continue
		}

		// TODO: Revisit "essential" claim handling if needed.

		result[claimName] = value
	}

	return result
}

// ReservedAccessTokenClaimNames returns the claim names set by the token builder itself.
// Configured attribute allow-lists (userAttributes, clientAttributes) must not be allowed to use these.
func ReservedAccessTokenClaimNames() map[string]bool {
	reserved := getStandardJWTClaims()
	reserved["grant_type"] = true
	reserved["aci"] = true
	reserved["cnf"] = true
	reserved[constants.ClaimOUID] = true
	reserved[constants.ClaimOUName] = true
	reserved[constants.ClaimOUHandle] = true
	reserved[constants.ClaimUserType] = true
	reserved[constants.ClaimUserTypeHandle] = true
	reserved[constants.ClaimUserTypeName] = true
	reserved[constants.ClaimClaimsRequest] = true
	reserved[constants.ClaimClaimsLocales] = true
	reserved[constants.ClaimSubType] = true
	reserved[constants.ClaimIDP] = true
	reserved[constants.ClaimAuthTime] = true
	reserved[constants.ClaimTokenFamilyID] = true
	reserved[constants.ClaimSessionID] = true
	reserved[constants.ClaimAuthorizationDetails] = true
	return reserved
}

// builderOwnedIDTokenClaimNames returns the ID-token claims the builder writes itself, so a configured
// attribute of the same name can never supply or replace one.
func builderOwnedIDTokenClaimNames() map[string]bool {
	return map[string]bool{
		constants.ClaimAuthTime:     true,
		constants.RequestParamNonce: true,
		constants.ClaimACR:          true,
		constants.ClaimSessionID:    true,
	}
}

// builderOwnedClaimNames returns the access-token claims the builder writes itself, so a configured
// attribute can never supply one. The reserved set minus the OU and user-type claims, which a
// user-subject token legitimately receives through the attribute channel.
func builderOwnedClaimNames() map[string]bool {
	owned := ReservedAccessTokenClaimNames()
	delete(owned, constants.ClaimOUID)
	delete(owned, constants.ClaimOUName)
	delete(owned, constants.ClaimOUHandle)
	delete(owned, constants.ClaimUserType)
	delete(owned, constants.ClaimUserTypeHandle)
	delete(owned, constants.ClaimUserTypeName)
	return owned
}

// FilterAttributesByAllowList returns the subset of attrs whose keys are listed in the given
// sub-config's Attributes allow-list. Returns an empty map when the sub-config or its allow-list
// is empty. Used by grant handlers to resolve a user subject's access token attributes. owner_verified
// is never copied from an attribute: only the server states it, for an agent's own token.
func FilterAttributesByAllowList(
	attrs map[string]interface{}, subConfig *providers.AccessTokenSubConfig,
) map[string]interface{} {
	if subConfig == nil {
		return make(map[string]interface{})
	}
	filtered := filterAttributes(attrs, subConfig.Attributes)
	delete(filtered, constants.ClaimOwnerVerified)
	return filtered
}

// filterAttributes returns the entries of attrs whose names are listed in allowed.
func filterAttributes(attrs map[string]interface{}, allowed []string) map[string]interface{} {
	filtered := make(map[string]interface{})
	for _, attr := range allowed {
		if val, ok := attrs[attr]; ok {
			filtered[attr] = val
		}
	}
	return filtered
}

// idjagIdentityClaims returns the subject attributes an ID-JAG carries: the ones the client's ID token
// configuration releases, except the names idjagExcludedAttributeNames lists.
func idjagIdentityClaims(attrs map[string]interface{}, oauthApp *providers.OAuthClient) map[string]interface{} {
	if oauthApp == nil || oauthApp.Token == nil || oauthApp.Token.IDToken == nil {
		return make(map[string]interface{})
	}
	claims := filterAttributes(attrs, oauthApp.Token.IDToken.UserAttributes)
	for name := range idjagExcludedAttributeNames() {
		delete(claims, name)
	}
	return claims
}

// idjagExcludedAttributeNames returns the names a copied attribute never takes in an ID-JAG: the claims
// the ID token builder writes itself, the claims the grant defines
// (draft-ietf-oauth-identity-assertion-authz-grant Section 3.1), and roles and groups, which name this
// deployment's entitlements rather than the target's.
func idjagExcludedAttributeNames() map[string]bool {
	excluded := builderOwnedIDTokenClaimNames()
	for _, name := range []string{
		constants.ClaimIss, constants.ClaimSub, constants.ClaimSubjectID, constants.ClaimAud,
		constants.ClaimClientID, constants.ClaimJTI, constants.ClaimExp, constants.ClaimIat, constants.ClaimNbf,
		constants.ClaimResource, constants.ClaimScope, constants.ClaimAuthorizationDetails, constants.ClaimAct,
		constants.ClaimTenant, constants.ClaimAudTenant, constants.ClaimAudSub, constants.ClaimCnf,
		constants.ClaimAMR, constants.UserAttributeRoles, constants.UserAttributeGroups,
	} {
		excluded[name] = true
	}
	return excluded
}

// BuildClientAttributes gathers all OAuth client/application-scoped attributes that should be added
// to an access token for the given OAuth application.
//
// The organization claims are not among them: BuildClientEffectiveOUAttributes resolves those, and
// they travel in a field of their own on the build context.
func BuildClientAttributes(
	ctx context.Context,
	oauthApp *providers.OAuthClient,
	actorProvider providers.ActorProvider,
) (map[string]interface{}, error) {
	claims := make(map[string]interface{})

<<<<<<< HEAD
=======
	ouClaims, err := resolveClientOUAttributes(ctx, oauthApp, ouService)
	if err != nil {
		return nil, err
	}
	for k, v := range ouClaims {
		claims[k] = v
	}

>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	entity, err := fetchClientEntity(ctx, oauthApp, actorProvider)
	if err != nil {
		return nil, err
	}

	entityClaims, err := resolveClientEntityAttributes(oauthApp, entity)
	if err != nil {
		return nil, err
	}
	for k, v := range entityClaims {
		claims[k] = v
	}

	// Merge system attributes last so they win over a colliding schema attribute.
	systemClaims, err := resolveClientSystemAttributes(oauthApp, entity)
	if err != nil {
		return nil, err
	}
	for k, v := range systemClaims {
		claims[k] = v
	}

	groupRoleClaims, err := resolveClientGroupRoleClaims(ctx, oauthApp, actorProvider)
	if err != nil {
		return nil, err
	}
	for k, v := range groupRoleClaims {
		claims[k] = v
	}

	if len(claims) == 0 {
		return nil, nil
	}
	return claims, nil
}

// isClientOUClaim reports whether name is one of the OU claims resolved from the OU service
// (not from the entity).
func isClientOUClaim(name string) bool {
	return name == constants.ClaimOUID || name == constants.ClaimOUName || name == constants.ClaimOUHandle
}

// resolvedWithoutEntity reports whether name is a claim resolved from a source other than the
// entity record (OU service, or the actor's group/role assignments).
func resolvedWithoutEntity(name string) bool {
	return isClientOUClaim(name) ||
		name == constants.UserAttributeGroups || name == constants.UserAttributeRoles
}

// fetchClientEntity loads the backing entity for the OAuth client once, so the schema- and
// system-attribute resolvers can share it. Returns nil when no requested attribute needs the
// entity: an empty allow-list, or one that lists only claims resolved elsewhere (OU, groups, roles).
func fetchClientEntity(
	ctx context.Context,
	oauthApp *providers.OAuthClient,
	actorProvider providers.ActorProvider,
) (*providers.Entity, error) {
	if oauthApp == nil || actorProvider == nil {
		return nil, nil
	}

	needsEntity := false
	for _, name := range clientConfigAttributeNames(oauthApp) {
		if !resolvedWithoutEntity(name) {
			needsEntity = true
			break
		}
	}
	if !needsEntity {
		return nil, nil
	}

	entity, svcErr := actorProvider.GetActor(ctx, oauthApp.ID)
	if svcErr != nil {
		return nil, fmt.Errorf("failed to fetch entity %s for client attributes: %s", oauthApp.ID, svcErr.Error)
	}
	return entity, nil
}

// clientConfigAttributeNames returns the client-token attribute allow-list, or nil when unset.
func clientConfigAttributeNames(oauthApp *providers.OAuthClient) []string {
	if oauthApp == nil || oauthApp.Token == nil || oauthApp.Token.AccessToken == nil ||
		oauthApp.Token.AccessToken.ClientConfig == nil {
		return nil
	}
	return oauthApp.Token.AccessToken.ClientConfig.Attributes
}

// BuildClientEffectiveOUAttributes returns the organization unit claims (ouId, ouName, ouHandle) an
// OAuth client's token should carry, selected by ClientConfig.Attributes.
func BuildClientEffectiveOUAttributes(
	ctx context.Context,
	oauthApp *providers.OAuthClient,
	ouService providers.OrganizationUnitProvider,
) (map[string]interface{}, error) {
	if oauthApp == nil || ouService == nil {
		return nil, nil
	}

	// The guard is split rather than checking the application and the accessing unit at once, so an
	// application with no organization unit of its own still answers for one a request named.
	ouID := oauthApp.OUID
	if accessingOUID := syscontext.GetAccessingOUID(ctx); accessingOUID != "" {
		ouID = accessingOUID
	}
	if ouID == "" {
		return nil, nil
	}

	attrNames := clientConfigAttributeNames(oauthApp)
	wantOUID := slices.Contains(attrNames, constants.ClaimOUID)
	wantOUName := slices.Contains(attrNames, constants.ClaimOUName)
	wantOUHandle := slices.Contains(attrNames, constants.ClaimOUHandle)
	if !wantOUID && !wantOUName && !wantOUHandle {
		return nil, nil
	}

	orgUnit, svcErr := ouService.GetOrganizationUnit(ctx, ouID)
	if svcErr != nil {
		return nil, fmt.Errorf("failed to fetch organization unit %s for app %s: %s",
			ouID, oauthApp.ID, svcErr.Error)
	}

	claims := make(map[string]interface{})
	if wantOUID {
		claims[constants.ClaimOUID] = orgUnit.ID
	}
	if wantOUName && orgUnit.Name != "" {
		claims[constants.ClaimOUName] = orgUnit.Name
	}
	if wantOUHandle && orgUnit.Handle != "" {
		claims[constants.ClaimOUHandle] = orgUnit.Handle
	}
	return claims, nil
}

// resolveClientEntityAttributes returns the subset of the OAuth client's own schema attributes
// selected by ClientConfig.Attributes. Resolves generically off Entity.Attributes regardless of
// EntityCategory — populated only for Agent entities (the only category with a schema and
// stored attributes); a no-op for plain Application clients, which have neither.
func resolveClientEntityAttributes(
	oauthApp *providers.OAuthClient,
	entity *providers.Entity,
) (map[string]interface{}, error) {
	if entity == nil || len(entity.Attributes) == 0 {
		return nil, nil
	}

	var allAttrs map[string]interface{}
	if err := json.Unmarshal(entity.Attributes, &allAttrs); err != nil {
		return nil, fmt.Errorf("failed to unmarshal entity attributes for %s: %w", oauthApp.ID, err)
	}

	reserved := ReservedAccessTokenClaimNames()
	filtered := make(map[string]interface{})
	for _, name := range clientConfigAttributeNames(oauthApp) {
		if reserved[name] {
			continue
		}
		// owner_verified asserts that the server verified an agent's owner, so an attribute of the agent cannot
		// state it, even where the server states no verification.
		if name == constants.ClaimOwnerVerified && entity.Category == providers.EntityCategoryAgent {
			continue
		}
		if val, ok := allAttrs[name]; ok {
			filtered[name] = val
		}
	}
	return filtered, nil
}

// resolveClientSystemAttributes returns the agent system attributes (owner, owner_verified, sub_valid_until)
// selected by ClientConfig.Attributes, read from Entity.SystemAttributes. Restricted to agent entities so an
// application client can never surface these claims regardless of its stored allow-list.
// sub_valid_until is the stored validUntil, kept in RFC 3339 and surfaced in Unix seconds, as the other
// time claims are, and is left out when the lifespan does not end.
func resolveClientSystemAttributes(
	oauthApp *providers.OAuthClient,
	entity *providers.Entity,
) (map[string]interface{}, error) {
	if entity == nil || entity.Category != providers.EntityCategoryAgent || len(entity.SystemAttributes) == 0 {
		return nil, nil
	}

	var sysAttrs map[string]interface{}
	if err := json.Unmarshal(entity.SystemAttributes, &sysAttrs); err != nil {
		return nil, fmt.Errorf("failed to unmarshal entity system attributes for %s: %w", oauthApp.ID, err)
	}

	filtered := make(map[string]interface{})
	for _, name := range clientConfigAttributeNames(oauthApp) {
		if !constants.SurfaceableClientSystemClaims[name] {
			continue
		}
		if name == constants.ClaimSubValidUntil {
			// An unreadable end is refused at issuance, so it never reaches a token.
			if end, bounded, err := authnprovidercm.ValidUntilOf(entity.SystemAttributes); err == nil && bounded {
				filtered[name] = end.Unix()
			}
			continue
		}
		if name == constants.ClaimOwnerVerified {
			// Stated only for an owner that can be verified, as the agent's own reads state it: never for a
			// declarative agent.
			verifiedAt, verifiable := entitypkg.AgentOwnerVerifiedAt(entity.SystemAttributes)
			if verifiable && !entity.IsReadOnly {
				filtered[name] = verifiedAt != ""
			}
			continue
		}
		if name == constants.ClaimOwner {
			// The owner is stored as an object; the claim carries its ID.
			owner, _ := sysAttrs[name].(map[string]interface{})
			if id, ok := owner["id"].(string); ok && id != "" {
				filtered[name] = id
			}
			continue
		}
		if val, ok := sysAttrs[name]; ok {
			filtered[name] = val
		}
	}
	return filtered, nil
}

// ouActorRoleProvider is implemented by an actor provider that can read the roles an actor holds
// through the assignments made in one organization unit. The server's own provider does.
type ouActorRoleProvider interface {
	GetActorRolesInOU(
		ctx context.Context, actorID string, groupIDs []string, ouID string,
	) ([]string, *tidcommon.ServiceError)
}

// actorRolesInOU returns the actor's roles from the assignments made in ouID. A provider that cannot
// narrow its roles to an organization unit answers with the roles assigned anywhere, as before.
func actorRolesInOU(
	ctx context.Context, actorProvider providers.ActorProvider, actorID string, groupIDs []string, ouID string,
) ([]string, *tidcommon.ServiceError) {
	if p, ok := actorProvider.(ouActorRoleProvider); ok {
		return p.GetActorRolesInOU(ctx, actorID, groupIDs, ouID)
	}
	return actorProvider.GetActorRoles(ctx, actorID, groupIDs)
}

// resolveClientGroupRoleClaims returns the client's groups and/or roles claims selected by
// ClientConfig.Attributes. Groups come from the actor's transitive memberships; roles are resolved
// from those groups plus direct assignments. The shared group lookup runs once for both.
func resolveClientGroupRoleClaims(
	ctx context.Context,
	oauthApp *providers.OAuthClient,
	actorProvider providers.ActorProvider,
) (map[string]interface{}, error) {
	if oauthApp == nil || actorProvider == nil {
		return nil, nil
	}

	attrNames := clientConfigAttributeNames(oauthApp)
	wantGroups := slices.Contains(attrNames, constants.UserAttributeGroups)
	wantRoles := slices.Contains(attrNames, constants.UserAttributeRoles)
	if !wantGroups && !wantRoles {
		return nil, nil
	}

<<<<<<< HEAD
	allGroups, svcErr := actorProvider.GetActorGroups(ctx, oauthApp.ID)
=======
	groups, svcErr := actorProvider.GetActorGroups(ctx, oauthApp.ID)
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	if svcErr != nil {
		return nil, fmt.Errorf("failed to fetch groups for client %s: %s", oauthApp.ID, svcErr.Error)
	}
	// The client's groups and roles are those of its own organization unit. Groups of an organization
	// unit it is shared with, and roles assigned to it there, are that unit's, not the client's.
	groups := make([]providers.EntityGroup, 0, len(allGroups))
	for _, g := range allGroups {
		if g.OUID == oauthApp.OUID {
			groups = append(groups, g)
		}
	}

	claims := make(map[string]interface{})
	if wantGroups {
		names := make([]string, 0, len(groups))
		for _, g := range groups {
			if g.Name != "" {
				names = append(names, g.Name)
			}
		}
		if len(names) > 0 {
			claims[constants.UserAttributeGroups] = names
		}
	}
	if wantRoles {
		groupIDs := make([]string, 0, len(groups))
		for _, g := range groups {
			if g.ID != "" {
				groupIDs = append(groupIDs, g.ID)
			}
		}
<<<<<<< HEAD
		roles, roleErr := actorRolesInOU(ctx, actorProvider, oauthApp.ID, groupIDs, oauthApp.OUID)
=======
		roles, roleErr := actorProvider.GetActorRoles(ctx, oauthApp.ID, groupIDs)
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		if roleErr != nil {
			return nil, fmt.Errorf("failed to fetch roles for client %s: %s", oauthApp.ID, roleErr.Error)
		}
		if len(roles) > 0 {
			claims[constants.UserAttributeRoles] = roles
		}
	}
	return claims, nil
}

// ArtifactLifetime returns the longest an artifact issued to this client can remain valid: the longest
// access-token validity across both token subjects, the refresh-token validity when the client may use
// it, plus the authorization-code window.
func ArtifactLifetime(cfg oauthconfig.Config, client *providers.OAuthClient) time.Duration {
	if client == nil {
		return 0
	}
	// User-subject tokens and client_credentials tokens read separate validity sub-configs, so only the
	// longest of the two bounds how long an access token issued to this client can live.
	maxValidity := ResolveTokenConfig(cfg, client, TokenTypeAccess,
		client.UserAccessTokenConfig().ValidityPeriodOrZero()).ValidityPeriod
	clientAccessValidity := ResolveTokenConfig(cfg, client, TokenTypeAccess,
		client.ClientAccessTokenConfig().ValidityPeriodOrZero()).ValidityPeriod
	if clientAccessValidity > maxValidity {
		maxValidity = clientAccessValidity
	}
	if client.IsAllowedGrantType(providers.GrantTypeRefreshToken) {
		refreshValidity := ResolveTokenConfig(cfg, client, TokenTypeRefresh, 0).ValidityPeriod
		if refreshValidity > maxValidity {
			maxValidity = refreshValidity
		}
	}
	maxValidity += cfg.OAuth.AuthorizationCode.ValidityPeriod

	return time.Duration(maxValidity) * time.Second
}

// BuildAccessEvaluationsRequest builds a batch access evaluation request, one evaluation per
// permission, for the given subject, each with the given context when there is one. Shared by grant handlers
// that evaluate authorization permissions.
func BuildAccessEvaluationsRequest(
	entityID string,
	entityCategory string,
	groupIDs []string,
	roleIDs []string,
	permissions []string,
	resourceServerID string,
	context map[string]interface{},
) providers.AccessEvaluationsRequest {
	evaluations := make([]providers.AccessEvaluationRequest, 0, len(permissions))
	for _, permission := range permissions {
		evaluations = append(evaluations, providers.AccessEvaluationRequest{
			Subject: providers.Subject{
				Category: entityCategory,
				ID:       entityID,
				GroupIDs: groupIDs,
				RoleIDs:  roleIDs,
			},
			ResourceServer: providers.AccessEvaluationResourceServer{ID: resourceServerID},
			Permission:     providers.Permission{Name: permission},
			Context:        maps.Clone(context),
		})
	}
	return providers.AccessEvaluationsRequest{Evaluations: evaluations}
}

// FilterAuthorizedScopes returns approved requests and held alternatives for denied parents.
// Alternatives do not grant the denied parent.
func FilterAuthorizedScopes(scopes []string, evaluations []providers.AccessEvaluationResponse) []string {
	authorizedScopes := make([]string, 0, len(evaluations))
	seen := make(map[string]bool, len(evaluations))
	appendScope := func(scope string) {
		if scope == "" || seen[scope] {
			return
		}
		seen[scope] = true
		authorizedScopes = append(authorizedScopes, scope)
	}

	for i, evaluation := range evaluations {
		if i >= len(scopes) {
			continue
		}
		if evaluation.Decision {
			appendScope(scopes[i])
			continue
		}
		for _, substituted := range evaluation.GrantedInstead {
			appendScope(substituted)
		}
	}
	return authorizedScopes
}

// ApplyMappedAuthorization grants permission scopes from mapped permissions and mapped roles/groups
// (via the RBAC engine, no local entity id) when the mapping is the sole authority, as it is for every
// external token: no targets grant nothing. A no-op otherwise.
func ApplyMappedAuthorization(
	ctx context.Context,
	authzService providers.AuthorizationProvider,
	actorProvider providers.ActorProvider,
	authorizationTargets []providers.AuthorizationTarget,
	resourceServerID string,
	permissionScopes []string,
	authorityIsMapping bool,
	logger *log.Logger,
) ([]string, *model.ErrorResponse) {
	if !authorityIsMapping || len(permissionScopes) == 0 {
		return permissionScopes, nil
	}

	roleIDs, groupIDs, mappedPermissions := idp.SplitAuthorizationTargets(authorizationTargets)
	granted := idp.UnionMappedPermissionTargets(nil, permissionScopes, mappedPermissions, resourceServerID)
	if len(roleIDs) == 0 && len(groupIDs) == 0 {
		return granted, nil
	}

	if authzService == nil {
		logger.Error(ctx, "Authorization provider unavailable while mapping is the sole authority for scopes")
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorServerError,
			ErrorDescription: "Failed to generate token",
		}
	}
<<<<<<< HEAD
	groupIDs, err := ExpandMappedGroupAncestors(ctx, actorProvider, groupIDs)
=======
	groupIDs, err := expandMappedGroupAncestors(ctx, actorProvider, groupIDs)
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	if err != nil {
		logger.Error(ctx, "Failed to resolve ancestors of a mapped group", log.Error(err))
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorServerError,
			ErrorDescription: "Failed to generate token",
		}
	}
	pending := make([]string, 0, len(permissionScopes))
	for _, scope := range permissionScopes {
		if !slices.Contains(granted, scope) {
			pending = append(pending, scope)
		}
	}
	if len(pending) == 0 {
		return granted, nil
	}

	authzResp, svcErr := authzService.EvaluateAccessBatch(ctx,
		BuildAccessEvaluationsRequest("", "", groupIDs, roleIDs, pending, resourceServerID, nil))
	if svcErr != nil {
		logger.Error(ctx, "Failed to evaluate mapped authorization",
			log.String("error", svcErr.Error.DefaultValue))
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorServerError,
			ErrorDescription: "Failed to generate token",
		}
	}

	return append(granted, FilterAuthorizedScopes(pending, authzResp.Evaluations)...), nil
}

// ExpandMappedGroupAncestors adds each mapped group's ancestor groups. Fails closed, like
// resolveMappedAuthorization above.
<<<<<<< HEAD
func ExpandMappedGroupAncestors(
=======
func expandMappedGroupAncestors(
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	ctx context.Context, actorProvider providers.ActorProvider, groupIDs []string,
) ([]string, error) {
	if actorProvider == nil || len(groupIDs) == 0 {
		return groupIDs, nil
	}
	expanded := groupIDs
	for _, groupID := range groupIDs {
		ancestors, svcErr := actorProvider.GetTransitiveGroupAncestors(ctx, groupID)
		if svcErr != nil {
			return nil, fmt.Errorf(
				"%w: failed to resolve ancestors of group %q: %s",
				ErrAuthorizationMappingUnavailable, groupID, svcErr.Error.DefaultValue)
		}
		expanded = systemutils.MergeUniqueStrings(expanded, ancestors)
	}
	return expanded, nil
}

// ResolveBinding decides every grant's binding, from the login's assertion or the presented token. A login
// without a token family gets a new one, keeping any session id, so its grant can still be revoked on its own.
func ResolveBinding(grantType providers.GrantType, from SessionBinding) (SessionBinding, error) {
	switch grantType {
	case providers.GrantTypeAuthorizationCode, providers.GrantTypeCIBA, providers.GrantTypeDeviceCode:
		if from.TokenFamilyID != "" {
			return from, nil
		}
		id, err := systemutils.GenerateUUIDv7()
		if err != nil {
			return SessionBinding{}, fmt.Errorf("failed to generate token family id: %w", err)
		}
		return SessionBinding{SessionID: from.SessionID, TokenFamilyID: id}, nil
	case providers.GrantTypeRefreshToken, providers.GrantTypeTokenExchange:
		return from, nil
	case providers.GrantTypeClientCredentials, providers.GrantTypeJWTBearer:
		return SessionBinding{}, nil
	default:
		return SessionBinding{}, fmt.Errorf("no binding rule for grant type %q", grantType)
	}
}
