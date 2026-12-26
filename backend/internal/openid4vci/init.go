// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vci

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/thunder-id/thunderid/internal/oauth/oauth2/dpop"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/preauthcode"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/tokenservice"
	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/middleware"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
	"github.com/thunder-id/thunderid/internal/user"
	"github.com/thunder-id/thunderid/internal/vc/credential"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// Initialize wires the OpenID4VCI issuer engine and the wallet-facing endpoints.
// credSvc is the already-initialized credential-configuration service (owned by the caller).
// tokenValidator validates the OAuth 2.0 access token presented at the credential endpoint.
// actorProvider resolves the wallet application behind an issuance request's access token.
// authzService decides whether the caller of the pre-authorized offer API may issue credentials in a user's
// organization unit, ouService tells which project an organization unit belongs to, auditBus receives the
// audit events of offer creation.
// When no signing key is configured, issuance is disabled and Initialize returns nil without error.
func Initialize(
	mux *http.ServeMux, cryptoProvider providers.RuntimeCryptoProvider,
	tokenValidator tokenservice.TokenValidatorInterface, userService user.UserServiceInterface,
	dpopVerifier dpop.VerifierInterface, credSvc credential.CredentialConfigurationServiceInterface,
	actorProvider providers.ActorProvider,
	store providers.RuntimeStoreProvider,
	authzService sysauthz.SystemAuthorizationServiceInterface,
	ouService ouProjectReader,
	auditBus eventbus.EventBusInterface,
) (OpenID4VCIServiceInterface, error) {
	runtime := config.GetServerRuntime()
	cfg := runtime.Config.OpenID4VCI

	// Engine URLs default to the server's public URL; explicit config overrides.
	serverCfg := runtime.Config.Server
	serverURL := strings.TrimRight(config.GetServerURL(&serverCfg), "/")
	credentialIssuer := cfg.CredentialIssuer
	if credentialIssuer == "" {
		credentialIssuer = serverURL
	}
	baseURL := strings.TrimRight(cfg.BaseURL, "/")
	if baseURL == "" {
		baseURL = serverURL
	}
	authServers := cfg.AuthorizationServers
	if len(authServers) == 0 {
		authServers = []string{serverURL}
	}

	if cfg.SigningKeyID == "" {
		return nil, nil
	}

	keys, err := cryptoProvider.GetPublicKeys(context.Background(), providers.PublicKeyFilter{KeyID: cfg.SigningKeyID})
	if err != nil {
		return nil, fmt.Errorf("failed to load signing key %q: %w", cfg.SigningKeyID, err)
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("%w: no signing key found for key id %q", ErrPolicy, cfg.SigningKeyID)
	}
	signingKey := keys[0]
	if !slices.Contains(cryptoProvider.GetSupportedSigningAlgorithms(), signingKey.Algorithm) {
		return nil, fmt.Errorf("%w: unsupported signing algorithm for key %q", ErrPolicy, cfg.SigningKeyID)
	}
	if len(signingKey.CertificateDER) == 0 {
		return nil, fmt.Errorf("%w: signing key %q is not certificate-backed (x5c required)",
			ErrPolicy, cfg.SigningKeyID)
	}
	chain := signingKey.CertificateChainDER
	if len(chain) == 0 {
		chain = [][]byte{signingKey.CertificateDER}
	}
	x5c := make([]string, 0, len(chain))
	for _, derBytes := range chain {
		x5c = append(x5c, base64.StdEncoding.EncodeToString(derBytes))
	}

	// Pre-authorized offers are served while the token endpoint redeems their codes, that is while the grant
	// type is allowed. An empty allow list allows every supported grant type.
	var preAuthCodes preauthcode.StoreInterface
	allowedGrants := runtime.Config.OAuth.AllowedGrantTypes
	if len(allowedGrants) == 0 || slices.Contains(allowedGrants, string(providers.GrantTypePreAuthorizedCode)) {
		preAuthCodes = preauthcode.Initialize(store)
	}

	if err := checkPreAuthorizedCodeConfig(cfg.PreAuthorizedCode); err != nil {
		return nil, err
	}

	svc, err := newOpenID4VCIService(serviceConfig{
		CredentialIssuer:     credentialIssuer,
		BaseURL:              baseURL,
		AuthorizationServers: authServers,
		NonceTTL:             time.Duration(cfg.NonceTTLSeconds) * time.Second,
		ProofMaxAge:          time.Duration(cfg.ProofMaxAgeSeconds) * time.Second,
		CredentialValidity:   time.Duration(cfg.CredentialValiditySeconds) * time.Second,
		BatchSize:            cfg.BatchSize,
		EnforceScope:         cfg.EnforceScope,
		PreAuthorizedCodeTTL: time.Duration(cfg.PreAuthorizedCode.CodeTTLSeconds) * time.Second,
		TxCodeRequired:       cfg.PreAuthorizedCode.TxCodeRequiredEnabled(),
		TxCodeLength:         cfg.PreAuthorizedCode.TxCodeLength,
		TxCodeMaxAttempts:    cfg.PreAuthorizedCode.TxCodeMaxAttempts,
	}, cryptoProvider, providers.KeyRef{KeyID: cfg.SigningKeyID},
		signingKey.Algorithm, signingKey.Thumbprint, x5c,
		newOpenID4VCIStore(store), tokenValidator, userService, credSvc, actorProvider, authzService, ouService,
		preAuthCodes, auditBus)
	if err != nil {
		return nil, err
	}

	nonceTTL := time.Duration(cfg.NonceTTLSeconds) * time.Second
	handler := newOpenID4VCIHandler(svc, dpopVerifier, baseURL+credentialPath, nonceTTL)
	registerRoutes(mux, handler)
	if preAuthCodes != nil {
		registerPreAuthorizedOfferRoute(mux, handler)
	}
	return svc, nil
}

// checkPreAuthorizedCodeConfig refuses values that would not do what they say: a transaction code length outside
// the accepted range, which would make every offer that sets none fail, and a negative lifetime or number of
// attempts, which would silently be replaced by the default.
func checkPreAuthorizedCodeConfig(cfg config.PreAuthorizedCodeConfig) error {
	if cfg.TxCodeLength != 0 && (cfg.TxCodeLength < minTxCodeLength || cfg.TxCodeLength > maxTxCodeLength) {
		return fmt.Errorf("%w: pre_authorized_code.tx_code_length must be 0 or between %d and %d",
			ErrPolicy, minTxCodeLength, maxTxCodeLength)
	}
	if cfg.CodeTTLSeconds < 0 {
		return fmt.Errorf("%w: pre_authorized_code.code_ttl_seconds must not be negative", ErrPolicy)
	}
	if cfg.TxCodeMaxAttempts < 0 {
		return fmt.Errorf("%w: pre_authorized_code.tx_code_max_attempts must not be negative", ErrPolicy)
	}
	return nil
}

// registerRoutes registers the OpenID4VCI HTTP routes with CORS middleware on the given mux.
func registerRoutes(mux *http.ServeMux, h *openID4VCIHandler) {
	opts := middleware.CORSOptions{
		AllowedMethods:   []string{"GET", "POST"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}

	mux.HandleFunc(middleware.WithCORS("GET "+metadataPath,
		middleware.CorrelationIDMiddleware(http.HandlerFunc(h.HandleMetadata)).ServeHTTP, opts))
	mux.HandleFunc(middleware.WithCORS("GET "+offerPath,
		middleware.CorrelationIDMiddleware(http.HandlerFunc(h.HandleOffer)).ServeHTTP, opts))
	mux.HandleFunc(middleware.WithCORS("GET "+credentialOfferPath+"/{id}",
		middleware.CorrelationIDMiddleware(http.HandlerFunc(h.HandleCredentialOffer)).ServeHTTP, opts))
	mux.HandleFunc(middleware.WithCORS("POST "+noncePath,
		middleware.CorrelationIDMiddleware(http.HandlerFunc(h.HandleNonce)).ServeHTTP, opts))
	mux.HandleFunc(middleware.WithCORS("POST "+credentialPath,
		middleware.CorrelationIDMiddleware(http.HandlerFunc(h.HandleCredential)).ServeHTTP, opts))

	for _, path := range []string{metadataPath, offerPath, noncePath, credentialPath} {
		mux.HandleFunc(middleware.WithCORS("OPTIONS "+path,
			func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }, opts))
	}
	mux.HandleFunc(middleware.WithCORS("OPTIONS "+credentialOfferPath+"/{id}",
		func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }, opts))
}

// registerPreAuthorizedOfferRoute registers the API an issuer backend calls to create pre-authorized credential
// offers. Unlike the wallet-facing endpoints it is not public and takes no CORS: the security middleware
// requires the permission to issue verifiable credentials.
func registerPreAuthorizedOfferRoute(mux *http.ServeMux, h *openID4VCIHandler) {
	mux.HandleFunc("POST "+preAuthorizedOfferPath,
		middleware.CorrelationIDMiddleware(http.HandlerFunc(h.HandleCreatePreAuthorizedOffer)).ServeHTTP)
}
