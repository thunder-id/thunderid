// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package oauth provides centralized initialization for all OAuth-related services.
package oauth

import (
	"net/http"
	"slices"

	"github.com/thunder-id/thunderid/internal/attributecache"
	"github.com/thunder-id/thunderid/internal/flow/flowexec"
	"github.com/thunder-id/thunderid/internal/flow/session"
	oauthconfig "github.com/thunder-id/thunderid/internal/oauth/config"
	"github.com/thunder-id/thunderid/internal/oauth/jwks"
	oauth2authz "github.com/thunder-id/thunderid/internal/oauth/oauth2/authz"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/callback"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/ciba"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/deviceauth"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/discovery"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/dpop"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/granthandlers"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/introspect"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/jti"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/jwksresolver"
	oauth2logout "github.com/thunder-id/thunderid/internal/oauth/oauth2/logout"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/logout/backchannel"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/par"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/preauthcode"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/revocation"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/token"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/tokenservice"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/userinfo"
	"github.com/thunder-id/thunderid/internal/oauth/scope"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	syshttp "github.com/thunder-id/thunderid/internal/system/http"
	"github.com/thunder-id/thunderid/internal/system/jose/jwe"
	"github.com/thunder-id/thunderid/internal/system/jose/jwt"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// Initialize initializes all OAuth-related services and registers their routes. bus is required: every
// token request, every revocation request and every refused client authentication is audited on it.
// outbound builds the clients back-channel logout delivers through.
func Initialize(
	mux *http.ServeMux,
	actorProvider providers.ActorProvider,
	authnProvider providers.AuthnProviderManager,
	jwtService jwt.JWTServiceInterface,
	jweService jwe.JWEServiceInterface,
	flowExecService flowexec.FlowExecServiceInterface,
	observabilitySvc providers.ObservabilityProvider,
	runtimeCrypto providers.RuntimeCryptoProvider,
	ouService providers.OrganizationUnitProvider,
	attributeCacheSvc attributecache.AttributeCacheServiceInterface,
	authzService providers.AuthorizationProvider,
	resourceService providers.ResourceServerProvider,
	i18nService providers.I18nProvider,
	idpService providers.IDPProvider,
	dpopVerifier dpop.VerifierInterface,
	runtimeStore providers.RuntimeStoreProvider,
	transactioner providers.Transactioner,
	enforcementService revocation.EnforcementServiceInterface,
	revocationSvc revocation.RevocationServiceInterface,
	ssoSession session.Service,
	ssoTransport session.HandleTransportInterface,
	flowProvider providers.FlowProvider,
	governance providers.IdentityGovernanceProvider,
	authzDetails providers.AuthorizationDetailProvider,
	authzDetailTypes providers.AuthorizationDetailTypeProvider,
	cfg oauthconfig.Config,
	bus eventbus.EventBusInterface,
	outbound syshttp.OutboundClientFactoryInterface,
	strictOutbound syshttp.OutboundClientFactoryInterface,
) (tokenservice.TokenValidatorInterface, backchannel.DispatcherInterface, error) {
	if bus == nil {
		return nil, nil, errNilEventBus
	}
	jwks.Initialize(mux, runtimeCrypto)
	// A relying party's JWKS URI can come from dynamic client registration, so its keys are retrieved
	// through strictOutbound, whose clients always refuse private and loopback addresses.
	httpClient := strictOutbound.NewHTTPClientWithCheckRedirect(jwksFetchTimeout,
		func(req *http.Request, _ []*http.Request) error {
			return syshttp.IsSSRFSafeURL(req.URL.String())
		})
	resolver := jwksresolver.Initialize(httpClient)
	scopeValidator := scope.Initialize()
	discoveryService := discovery.Initialize(mux, runtimeCrypto, jweService, authzDetailTypes, cfg)
	jtiStore := jti.Initialize(runtimeStore)
	// The revocation services are constructed by the service manager, not here: the session service
	// needs the same criteria revoker, and it is wired before the OAuth engine. This registers the
	// RFC 7009 routes against the already-built service.
	if cfg.OAuth.TokenRevocation.IsEnabled() {
		revocation.RegisterRoutes(mux, jwtService, actorProvider, authnProvider, discoveryService,
			revocationSvc, jtiStore, governance, cfg.OAuth.ClientAssertion, cfg.JWT.Leeway, bus)
	} else {
		enforcementService = nil
		revocationSvc = nil
	}

	tokenBuilder, tokenValidator := tokenservice.Initialize(
		cfg, jwtService, jweService, resolver, idpService, enforcementService, jtiStore, actorProvider, governance)
	parService := par.Initialize(mux, actorProvider, authnProvider, jwtService, discoveryService,
		resourceService, dpopVerifier, cfg, runtimeStore, jtiStore, governance, authzDetails, bus)
	oauth2AuthzService, err := oauth2authz.Initialize(mux, actorProvider, resourceService,
		jwtService, flowExecService, parService, revocationSvc, ssoSession, ssoTransport, flowProvider,
		governance, cfg, runtimeStore, transactioner, jtiStore, authzDetails)
	if err != nil {
		return nil, nil, err
	}

	var cibaService ciba.CIBAServiceInterface
	if len(cfg.OAuth.AllowedGrantTypes) == 0 ||
		slices.Contains(cfg.OAuth.AllowedGrantTypes, string(providers.GrantTypeCIBA)) {
		cibaService = ciba.Initialize(mux, jwtService, actorProvider, authnProvider, flowExecService,
			discoveryService, resourceService, runtimeStore, jtiStore, governance, authzDetails, cfg, bus)
	}
	var deviceAuthService deviceauth.DeviceAuthServiceInterface
	if len(cfg.OAuth.AllowedGrantTypes) == 0 ||
		slices.Contains(cfg.OAuth.AllowedGrantTypes, string(providers.GrantTypeDeviceCode)) {
		deviceAuthService = deviceauth.Initialize(mux, jwtService, actorProvider, authnProvider, discoveryService,
			resourceService, runtimeStore, jtiStore, governance, cfg, bus)
	}

	// A device secret lasts as long as an SSO session can. The embedded engine has no session service,
	// so it issues none.
	var preAuthCodeStore preauthcode.StoreInterface
	if slices.Contains(cfg.OAuth.AllowedGrantTypes, string(providers.GrantTypePreAuthorizedCode)) {
		preAuthCodeStore = preauthcode.Initialize(runtimeStore)
	}
	grantHandlerProvider := granthandlers.Initialize(
		jwtService, oauth2AuthzService, tokenBuilder, tokenValidator,
		attributeCacheSvc, ouService, authzService, actorProvider, resourceService,
		cibaService, deviceAuthService, preAuthCodeStore, revocationSvc, revocationSvc, enforcementService,
		governance, authzDetails, ssoSession, cfg)

	token.Initialize(mux, jwtService, actorProvider, authnProvider, grantHandlerProvider,
		scopeValidator, observabilitySvc, discoveryService, dpopVerifier, jtiStore, ouService, governance, cfg, bus)
	introspect.Initialize(mux, jwtService, actorProvider, authnProvider, discoveryService, tokenValidator,
		jtiStore, governance, cfg.OAuth.ClientAssertion, cfg.JWT.Leeway, bus)
	userinfo.Initialize(mux, jwtService, jweService, resolver,
		tokenValidator, actorProvider, attributeCacheSvc,
		discoveryService, dpopVerifier, governance, cfg)
	callback.Initialize(mux, oauth2AuthzService, cibaService, deviceAuthService, cfg)

	if cfg.OAuth.Logout.IsEnabled() {
		oauth2logout.Initialize(mux, jwtService, actorProvider, flowExecService, runtimeStore, cfg)
	}
	// Sessions also end without the logout endpoint, such as on user deletion, so delivery follows
	// only its own flag.
	dispatcher := backchannel.Initialize(tokenBuilder, actorProvider, observabilitySvc, bus, cfg, outbound)
	return tokenValidator, dispatcher, nil
}
