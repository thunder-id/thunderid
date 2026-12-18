// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package authn

import (
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/thunder-id/thunderid/internal/authn/assert"
	"github.com/thunder-id/thunderid/internal/authn/common"
	authnconfig "github.com/thunder-id/thunderid/internal/authn/config"
	"github.com/thunder-id/thunderid/internal/authn/github"
	"github.com/thunder-id/thunderid/internal/authn/google"
	"github.com/thunder-id/thunderid/internal/authn/magiclink"
	"github.com/thunder-id/thunderid/internal/authn/nextjssdk"
	"github.com/thunder-id/thunderid/internal/authn/oauth"
	"github.com/thunder-id/thunderid/internal/authn/oidc"
	"github.com/thunder-id/thunderid/internal/authn/otp"
	"github.com/thunder-id/thunderid/internal/authn/reactsdk"
	"github.com/thunder-id/thunderid/internal/entitytype"
	"github.com/thunder-id/thunderid/internal/identitygovernance"
	"github.com/thunder-id/thunderid/internal/idp"
	"github.com/thunder-id/thunderid/internal/notification"
	"github.com/thunder-id/thunderid/internal/notificationtemplate"
	"github.com/thunder-id/thunderid/internal/system/jose/jwt"
	"github.com/thunder-id/thunderid/internal/system/middleware"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// Initialize initializes the authentication service and, when cfg.DirectAPIEnabled is set, registers
// the Direct API routes. It also creates the Direct Auth Secret guard used to gate the Direct API endpoints
// and returns it so callers that own other Direct API endpoints (e.g. authzen) can reuse the same guard.
func Initialize(
	mux *http.ServeMux,
	mcpServer *mcp.Server,
	idpSvc idp.IDPServiceInterface,
	jwtSvc jwt.JWTServiceInterface,
	authnProvider providers.AuthnProviderManager,
	authAssertGen assert.AuthAssertGeneratorInterface,
	otpSvc otp.OTPAuthnServiceInterface,
	notifSenderSvc notification.NotificationSenderServiceInterface,
	templateRenderer notificationtemplate.TemplateRendererInterface,
	magicLinkSvc magiclink.MagicLinkAuthnServiceInterface,
	oauthSvc oauth.OAuthAuthnServiceInterface,
	oidcSvc oidc.OIDCAuthnServiceInterface,
	googleSvc google.GoogleOIDCAuthnServiceInterface,
	githubSvc github.GithubOAuthAuthnServiceInterface,
	entityTypeSvc entitytype.EntityTypeServiceInterface,
	governance identitygovernance.IdentityGovernanceServiceInterface,
	cfg authnconfig.Config,
) (AuthenticationServiceInterface, DirectAuthGuardInterface) {
	common.RegisterAuthenticator(common.AuthenticatorMeta{
		Name:    common.AuthenticatorCredentials,
		Factors: []common.AuthenticationFactor{common.FactorKnowledge},
	})
	common.RegisterAuthenticator(common.AuthenticatorMeta{
		Name:    common.AuthenticatorOTP,
		Factors: []common.AuthenticationFactor{common.FactorPossession},
	})
	common.RegisterAuthenticator(common.AuthenticatorMeta{
		Name:    common.AuthenticatorPasskey,
		Factors: []common.AuthenticationFactor{common.FactorPossession, common.FactorInherence},
	})
	common.RegisterAuthenticator(common.AuthenticatorMeta{
		Name:          common.AuthenticatorOAuth,
		Factors:       []common.AuthenticationFactor{common.FactorKnowledge},
		AssociatedIDP: providers.IDPTypeOAuth,
	})
	common.RegisterAuthenticator(common.AuthenticatorMeta{
		Name:          common.AuthenticatorOIDC,
		Factors:       []common.AuthenticationFactor{common.FactorKnowledge},
		AssociatedIDP: providers.IDPTypeOIDC,
	})
	common.RegisterAuthenticator(common.AuthenticatorMeta{
		Name:          common.AuthenticatorGithub,
		Factors:       []common.AuthenticationFactor{common.FactorKnowledge},
		AssociatedIDP: providers.IDPTypeGitHub,
	})
	common.RegisterAuthenticator(common.AuthenticatorMeta{
		Name:          common.AuthenticatorGoogle,
		Factors:       []common.AuthenticationFactor{common.FactorKnowledge},
		AssociatedIDP: providers.IDPTypeGoogle,
	})
	common.RegisterAuthenticator(common.AuthenticatorMeta{
		Name:    common.AuthenticatorMagicLink,
		Factors: []common.AuthenticationFactor{common.FactorPossession},
	})
	common.RegisterAuthenticator(common.AuthenticatorMeta{
		Name:    common.AuthenticatorOpenID4VP,
		Factors: []common.AuthenticationFactor{common.FactorPossession, common.FactorInherence},
	})
	common.RegisterAuthenticator(common.AuthenticatorMeta{
		Name:    common.AuthenticatorTOTP,
		Factors: []common.AuthenticationFactor{common.FactorPossession},
	})

	authnService := newAuthenticationService(
		idpSvc,
		jwtSvc,
		authAssertGen,
		authnProvider,
		otpSvc,
		notifSenderSvc,
		templateRenderer,
		magicLinkSvc,
		oauthSvc,
		oidcSvc,
		googleSvc,
		githubSvc,
		entityTypeSvc,
		governance,
	)

	directAuthGuard := newDirectAuthGuard(cfg.DirectAuthSecret)

	if cfg.DirectAPIEnabled {
		authnHandler := newAuthenticationHandler(authnService)
		registerRoutes(mux, authnHandler, directAuthGuard)
	}

	// Register MCP tools
	if mcpServer != nil {
		reactsdk.RegisterTools(mcpServer, cfg.ProductName)
		nextjssdk.RegisterTools(mcpServer, cfg.ProductName)
	}

	return authnService, directAuthGuard
}

// registerRoutes registers the routes for the authentication. Direct API handlers are gated by the
// Direct Auth Secret; the CORS preflight (OPTIONS) handlers are not.
func registerRoutes(mux *http.ServeMux, authnHandler *authenticationHandler,
	guard DirectAuthGuardInterface) {
	opts := middleware.CORSOptions{
		AllowedMethods:   []string{"POST"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}

	// directRoute gates a handler with the guard, applied outside CORS so a rejected request gets a
	// bare 401 with no CORS headers.
	directRoute := func(pattern string, handler http.HandlerFunc) {
		p, corsHandler := middleware.WithCORS(pattern, handler, opts)
		mux.HandleFunc(p, guard.Wrap(corsHandler))
	}

	// Credentials authentication routes
	directRoute("POST /auth/credentials/authenticate", authnHandler.HandleCredentialsAuthRequest)
	mux.HandleFunc(middleware.WithCORS("OPTIONS /auth/credentials/authenticate",
		optionsNoContentHandler, opts))

	// SMS OTP routes
	directRoute("POST /auth/otp/sms/send", authnHandler.HandleSendSMSOTPRequest)
	directRoute("POST /auth/otp/sms/verify", authnHandler.HandleVerifySMSOTPRequest)
	mux.HandleFunc(middleware.WithCORS("OPTIONS /auth/otp/sms/send",
		optionsNoContentHandler, opts))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /auth/otp/sms/verify",
		optionsNoContentHandler, opts))

	// Google OAuth routes
	directRoute("POST /auth/oauth/google/start", authnHandler.HandleGoogleAuthStartRequest)
	directRoute("POST /auth/oauth/google/finish", authnHandler.HandleGoogleAuthFinishRequest)
	mux.HandleFunc(middleware.WithCORS("OPTIONS /auth/oauth/google/start",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, opts))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /auth/oauth/google/finish",
		optionsNoContentHandler, opts))

	// GitHub OAuth routes
	directRoute("POST /auth/oauth/github/start", authnHandler.HandleGithubAuthStartRequest)
	directRoute("POST /auth/oauth/github/finish", authnHandler.HandleGithubAuthFinishRequest)
	mux.HandleFunc(middleware.WithCORS("OPTIONS /auth/oauth/github/start",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, opts))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /auth/oauth/github/finish",
		optionsNoContentHandler, opts))

	// Standard OAuth routes
	directRoute("POST /auth/oauth/standard/start", authnHandler.HandleStandardOAuthStartRequest)
	directRoute("POST /auth/oauth/standard/finish", authnHandler.HandleStandardOAuthFinishRequest)
	mux.HandleFunc(middleware.WithCORS("OPTIONS /auth/oauth/standard/start",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, opts))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /auth/oauth/standard/finish",
		optionsNoContentHandler, opts))

	// Passkey routes
	directRoute("POST /register/passkey/start", authnHandler.HandlePasskeyRegisterStartRequest)
	directRoute("POST /register/passkey/finish", authnHandler.HandlePasskeyRegisterFinishRequest)
	directRoute("POST /auth/passkey/start", authnHandler.HandlePasskeyStartRequest)
	directRoute("POST /auth/passkey/finish", authnHandler.HandlePasskeyFinishRequest)
	mux.HandleFunc(middleware.WithCORS("OPTIONS /register/passkey/start",
		optionsNoContentHandler, opts))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /register/passkey/finish",
		optionsNoContentHandler, opts))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /auth/passkey/start",
		optionsNoContentHandler, opts))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /auth/passkey/finish",
		optionsNoContentHandler, opts))
}

// optionsNoContentHandler handles OPTIONS requests by responding with 204 No Content.
func optionsNoContentHandler(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
