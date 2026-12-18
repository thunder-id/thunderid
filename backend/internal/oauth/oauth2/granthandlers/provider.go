// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package granthandlers

import (
	"slices"

	"github.com/thunder-id/thunderid/internal/attributecache"
	"github.com/thunder-id/thunderid/internal/flow/session"
	oauthconfig "github.com/thunder-id/thunderid/internal/oauth/config"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/authz"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/ciba"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/deviceauth"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/preauthcode"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/revocation"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/tokenservice"
	"github.com/thunder-id/thunderid/internal/system/jose/jwt"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// GrantHandlerProviderInterface defines the interface for the grant handler provider.
type GrantHandlerProviderInterface interface {
	GetGrantHandler(grantType providers.GrantType) (GrantHandlerInterface, error)
}

// GrantHandlerProvider implements the GrantHandlerProviderInterface.
type GrantHandlerProvider struct {
	clientCredentialsGrantHandler GrantHandlerInterface
	authorizationCodeGrantHandler GrantHandlerInterface
	refreshTokenGrantHandler      GrantHandlerInterface
	tokenExchangeGrantHandler     GrantHandlerInterface
	cibaGrantHandler              GrantHandlerInterface
	deviceCodeGrantHandler        GrantHandlerInterface
	jwtBearerGrantHandler         GrantHandlerInterface
	preAuthorizedCodeGrantHandler GrantHandlerInterface
}

// newGrantHandlerProvider creates a new instance of GrantHandlerProvider.
func newGrantHandlerProvider(
	jwtService jwt.JWTServiceInterface,
	authzService authz.AuthorizeServiceInterface,
	tokenBuilder tokenservice.TokenBuilderInterface,
	tokenValidator tokenservice.TokenValidatorInterface,
	attrCacheService attributecache.AttributeCacheServiceInterface,
	ouService providers.OrganizationUnitProvider,
	rbacAuthzService providers.AuthorizationProvider,
	actorProvider providers.ActorProvider,
	resourceService providers.ResourceServerProvider,
	cibaService ciba.CIBAServiceInterface,
	deviceService deviceauth.DeviceAuthServiceInterface,
	preAuthCodeStore preauthcode.StoreInterface,
	refreshTokenRevoker revocation.RefreshTokenRevokerInterface,
	criteriaRevoker revocation.CriteriaRevokerInterface,
	enforcementService revocation.EnforcementServiceInterface,
	governance providers.IdentityGovernanceProvider,
	authzDetails providers.AuthorizationDetailProvider,
	ssoSession session.Service,
	cfg oauthconfig.Config,
) GrantHandlerProviderInterface {
	allowedGrantTypes := cfg.OAuth.AllowedGrantTypes
	grantProvider := &GrantHandlerProvider{}
	if isGrantTypeAllowed(allowedGrantTypes, providers.GrantTypeClientCredentials) {
		grantProvider.clientCredentialsGrantHandler = newClientCredentialsGrantHandler(
			tokenBuilder, ouService, rbacAuthzService, actorProvider, resourceService, governance, authzDetails)
	}
	var codeGrant *authorizationCodeGrantHandler
	if isGrantTypeAllowed(allowedGrantTypes, providers.GrantTypeAuthorizationCode) {
		codeGrant = newAuthorizationCodeGrantHandler(
			authzService, tokenBuilder, attrCacheService, resourceService, enforcementService, ssoSession,
			authzDetails)
		grantProvider.authorizationCodeGrantHandler = codeGrant
	}
	if isGrantTypeAllowed(allowedGrantTypes, providers.GrantTypeRefreshToken) {
		grantProvider.refreshTokenGrantHandler = newRefreshTokenGrantHandler(
			jwtService, tokenBuilder, tokenValidator, attrCacheService, resourceService,
			rbacAuthzService, actorProvider, refreshTokenRevoker, criteriaRevoker, authzDetails, ouService, ssoSession,
			cfg)
	}
	if isGrantTypeAllowed(allowedGrantTypes, providers.GrantTypeTokenExchange) {
		grantProvider.tokenExchangeGrantHandler = newTokenExchangeGrantHandler(
			tokenBuilder, tokenValidator, resourceService, rbacAuthzService, actorProvider, authzService, codeGrant,
			attrCacheService, ssoSession, cfg)
	}
	if isGrantTypeAllowed(allowedGrantTypes, providers.GrantTypeCIBA) {
		grantProvider.cibaGrantHandler = newCIBAGrantHandler(cibaService, tokenBuilder, attrCacheService,
			resourceService, enforcementService, authzDetails, ssoSession)
	}
	if isGrantTypeAllowed(allowedGrantTypes, providers.GrantTypeDeviceCode) {
		grantProvider.deviceCodeGrantHandler = newDeviceCodeGrantHandler(
			deviceService, tokenBuilder, attrCacheService, resourceService, enforcementService, ssoSession)
	}
	if isGrantTypeAllowed(allowedGrantTypes, providers.GrantTypePreAuthorizedCode) && preAuthCodeStore != nil {
		grantProvider.preAuthorizedCodeGrantHandler = newPreAuthorizedCodeGrantHandler(
			preAuthCodeStore, tokenBuilder, cfg.PreAuthorizedCode.TxCodeMaxAttempts)
	}
	// The jwt-bearer grant accepts only ID-JAGs, so do not serve it while ID-JAG acceptance is off.
	if isGrantTypeAllowed(allowedGrantTypes, providers.GrantTypeJWTBearer) && cfg.OAuth.IDJAG.Acceptance.IsEnabled() {
		grantProvider.jwtBearerGrantHandler = newJWTBearerGrantHandler(
			tokenBuilder, tokenValidator, resourceService, rbacAuthzService, actorProvider)
	}
	return grantProvider
}

// isGrantTypeAllowed reports whether the given grant type may be registered. An empty
// allow list means no restriction is configured, so every grant type is allowed.
func isGrantTypeAllowed(allowedGrantTypes []string, grantType providers.GrantType) bool {
	if len(allowedGrantTypes) == 0 {
		return true
	}
	return slices.Contains(allowedGrantTypes, string(grantType))
}

// GetGrantHandler returns the appropriate grant handler for the given grant type.
func (p *GrantHandlerProvider) GetGrantHandler(grantType providers.GrantType) (GrantHandlerInterface, error) {
	var handler GrantHandlerInterface
	switch grantType {
	case providers.GrantTypeClientCredentials:
		handler = p.clientCredentialsGrantHandler
	case providers.GrantTypeAuthorizationCode:
		handler = p.authorizationCodeGrantHandler
	case providers.GrantTypeRefreshToken:
		handler = p.refreshTokenGrantHandler
	case providers.GrantTypeTokenExchange:
		handler = p.tokenExchangeGrantHandler
	case providers.GrantTypeCIBA:
		handler = p.cibaGrantHandler
	case providers.GrantTypeDeviceCode:
		handler = p.deviceCodeGrantHandler
	case providers.GrantTypeJWTBearer:
		handler = p.jwtBearerGrantHandler
	case providers.GrantTypePreAuthorizedCode:
		handler = p.preAuthorizedCodeGrantHandler
	}
	if handler == nil {
		return nil, constants.UnSupportedGrantTypeError
	}
	return handler, nil
}
