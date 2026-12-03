// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vp

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/thunder-id/thunderid/internal/system/jose/jwt"
	"github.com/thunder-id/thunderid/internal/system/middleware"
	"github.com/thunder-id/thunderid/internal/vc/verifier"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
)

// Initialize wires the OpenID4VP verifier engine.
func Initialize(
	mux *http.ServeMux,
	issuerURL string,
	serverHome string,
	cryptoProvider providers.RuntimeCryptoProvider,
	jwtService jwt.JWTServiceInterface,
	config engineconfig.OpenID4VPConfig,
	verifierClientConfig providers.VCVerifierClientConfigProvider,
	store providers.RuntimeStoreProvider,
	verifierRegistry verifier.VCVerifierRegistryInterface,
	i18nProvider providers.I18nProvider,
) (OpenID4VPServiceInterface, error) {
	signingAlg, x5c, err := loadSigningKey(cryptoProvider, config.SigningKeyID)
	if err != nil {
		return nil, err
	}
	config = applyDefaults(config)
	requestURIMethod, err := normalizeRequestURIMethod(config.RequestURIMethod)
	if err != nil {
		return nil, err
	}
	config.RequestURIMethod = requestURIMethod

	issuerURL = strings.TrimRight(issuerURL, "/")
	requestURL := issuerURL + requestURIPath
	responseURL := issuerURL + responseURIPath

	svc, err := newOpenID4VPService(config,
		newOpenID4VPStore(cryptoProvider, store),
		cryptoProvider,
		providers.KeyRef{KeyID: config.SigningKeyID},
		signingAlg,
		x5c,
		verifierRegistry,
		verifierClientConfig,
		jwtService,
		requestURL,
		responseURL,
		issuerURL,
		i18nProvider)
	if err != nil {
		return nil, err
	}

	registerRoutes(mux, newOpenID4VPHandler(svc))

	return svc, nil
}

// ValidateClientID checks that a client_id can be formed for scheme with the configured signing
// certificate, so a bad client_id configuration fails startup instead of the first request.
func ValidateClientID(
	cryptoProvider providers.RuntimeCryptoProvider, signingKeyID string,
	scheme providers.ClientIDScheme, clientID string, issuerURL string,
) error {
	_, x5c, err := loadSigningKey(cryptoProvider, signingKeyID)
	if err != nil {
		return err
	}
	responseURL := strings.TrimRight(issuerURL, "/") + responseURIPath
	if _, err := deriveClientID(scheme, clientID, x5c, responseURL); err != nil {
		return fmt.Errorf("%w: %w", ErrPolicy, err)
	}
	return nil
}

// loadSigningKey loads the request signing key and returns its algorithm and x5c chain.
func loadSigningKey(cryptoProvider providers.RuntimeCryptoProvider, signingKeyID string) (string, []string, error) {
	if signingKeyID == "" {
		return "", nil, fmt.Errorf("%w: signing_key_id is required", ErrPolicy)
	}

	keys, err := cryptoProvider.GetPublicKeys(context.Background(),
		providers.PublicKeyFilter{KeyID: signingKeyID})
	if err != nil {
		return "", nil, fmt.Errorf("failed to load signing key %q: %w", signingKeyID, err)
	}
	if len(keys) == 0 {
		return "", nil, fmt.Errorf("%w: no signing key found for key id %q", ErrPolicy, signingKeyID)
	}
	signingKey := keys[0]
	if !slices.Contains(cryptoProvider.GetSupportedSigningAlgorithms(), signingKey.Algorithm) {
		return "", nil, fmt.Errorf("%w: unsupported signing algorithm for key %q", ErrPolicy, signingKeyID)
	}
	if len(signingKey.CertificateDER) == 0 {
		return "", nil, fmt.Errorf("%w: signing key %q is not certificate-backed (x5c required)",
			ErrPolicy, signingKeyID)
	}

	chain := signingKey.CertificateChainDER
	if len(chain) == 0 {
		chain = [][]byte{signingKey.CertificateDER}
	}
	x5c := make([]string, 0, len(chain))
	for _, derBytes := range chain {
		x5c = append(x5c, base64.StdEncoding.EncodeToString(derBytes))
	}
	return signingKey.Algorithm, x5c, nil
}

// applyDefaults fills unset TTLs, attempt limits and polling intervals, so a configuration that omits
// them does not expire every request at once, reject the first wrong user code or stop clients polling.
func applyDefaults(cfg engineconfig.OpenID4VPConfig) engineconfig.OpenID4VPConfig {
	if cfg.StateTTLSeconds <= 0 {
		cfg.StateTTLSeconds = defaultStateTTLSeconds
	}
	if cfg.ResponseCodeTTLSeconds <= 0 {
		cfg.ResponseCodeTTLSeconds = defaultResponseCodeTTLSeconds
	}
	if cfg.UserCodeTTLSeconds <= 0 {
		cfg.UserCodeTTLSeconds = defaultUserCodeTTLSeconds
	}
	if cfg.UserCodeMaxAttempts <= 0 {
		cfg.UserCodeMaxAttempts = defaultUserCodeMaxAttempts
	}
	if cfg.Polling.PendingIntervalSeconds <= 0 {
		cfg.Polling.PendingIntervalSeconds = defaultPendingIntervalSeconds
	}
	if cfg.Polling.ActiveIntervalSeconds <= 0 {
		cfg.Polling.ActiveIntervalSeconds = defaultActiveIntervalSeconds
	}
	return cfg
}

// normalizeRequestURIMethod validates a configured request_uri_method, defaulting to "get" when empty.
func normalizeRequestURIMethod(method string) (string, error) {
	switch m := strings.ToLower(strings.TrimSpace(method)); m {
	case "", requestURIMethodGet:
		return requestURIMethodGet, nil
	case requestURIMethodPost:
		return requestURIMethodPost, nil
	default:
		return "", fmt.Errorf("%w: unsupported request_uri_method %q", ErrPolicy, method)
	}
}

// registerRoutes registers the OpenID4VP HTTP routes on mux with CORS middleware.
// Both methods are registered; the configured method is advertised to wallets.
func registerRoutes(mux *http.ServeMux, h *openID4VPHandler) {
	opts := middleware.CORSOptions{
		AllowedMethods:   []string{"GET", "POST"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}

	mux.HandleFunc(middleware.WithCORS("GET "+requestURIPath,
		middleware.CorrelationIDMiddleware(http.HandlerFunc(h.HandleRequestObject)).ServeHTTP, opts))
	mux.HandleFunc(middleware.WithCORS("POST "+requestURIPath,
		middleware.CorrelationIDMiddleware(http.HandlerFunc(h.HandleRequestObjectPost)).ServeHTTP, opts))
	mux.HandleFunc(middleware.WithCORS("POST "+responseURIPath,
		middleware.CorrelationIDMiddleware(http.HandlerFunc(h.HandleResponse)).ServeHTTP, opts))
	mux.HandleFunc(middleware.WithCORS("POST "+responseCodeURIPath,
		middleware.CorrelationIDMiddleware(http.HandlerFunc(h.HandleResponseCode)).ServeHTTP, opts))

	allPaths := []string{requestURIPath, responseURIPath, responseCodeURIPath}
	for _, path := range allPaths {
		mux.HandleFunc(middleware.WithCORS("OPTIONS "+path,
			func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }, opts))
	}
}
