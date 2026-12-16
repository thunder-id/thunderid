// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vci

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/thunder-id/thunderid/internal/oauth/oauth2/dpop"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/preauthcode"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/tokenservice"
	"github.com/thunder-id/thunderid/internal/openid4vc"
	"github.com/thunder-id/thunderid/internal/openid4vc/regcert"
	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/jose/attestation"
	joseconfig "github.com/thunder-id/thunderid/internal/system/jose/config"
	"github.com/thunder-id/thunderid/internal/system/jose/jwe"
	x5cpkg "github.com/thunder-id/thunderid/internal/system/jose/x5c"
	"github.com/thunder-id/thunderid/internal/system/log"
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
// When no signing key is configured, issuance is disabled and Initialize returns nil without error.
func Initialize(
	mux *http.ServeMux, cryptoProvider providers.RuntimeCryptoProvider,
	tokenValidator tokenservice.TokenValidatorInterface, userService user.UserServiceInterface,
	dpopVerifier dpop.VerifierInterface, credSvc credential.CredentialConfigurationServiceInterface,
	actorProvider providers.ActorProvider,
	store providers.RuntimeStoreProvider,
	authzService sysauthz.SystemAuthorizationServiceInterface,
	auditBus eventbus.EventBusInterface,
	notifier txCodeNotifier, renderer txCodeRenderer,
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
	prepared, err := x5cpkg.Prepare(chain, cfg.HAIPStrict)
	if err != nil {
		return nil, fmt.Errorf("%w: signing key %q: %w", ErrPolicy, cfg.SigningKeyID, err)
	}
	for _, warning := range prepared.Warnings {
		log.GetLogger().Warn(context.Background(), "The signing certificate chain is not what HAIP 1.0 allows",
			log.String("problem", warning))
	}
	x5c := make([]string, 0, len(prepared.Chain))
	for _, derBytes := range prepared.Chain {
		x5c = append(x5c, base64.StdEncoding.EncodeToString(derBytes))
	}
	if err := checkIssuerCertificate(signingKey.CertificateDER, credentialIssuer, cfg.HAIPStrict); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPolicy, err)
	}

	// Key attestations chain to the wallet providers the issuer trusts, by default the ones the
	// authorization server trusts for client attestations.
	kaCfg := cfg.KeyAttestation
	trusted := kaCfg.TrustedCertificates
	if len(trusted) == 0 {
		trusted = runtime.Config.OAuth.ClientAssertion.Attestation.TrustedCertificates
	}
	anchors, err := attestation.ParseAnchors(trusted)
	if err != nil {
		return nil, fmt.Errorf("%w: key attestation trust anchors: %w", ErrPolicy, err)
	}
	if len(kaCfg.RequiredFor) > 0 && anchors.Empty() {
		return nil, fmt.Errorf("%w: key attestations are required but no wallet provider is trusted", ErrPolicy)
	}
	keyAttestation := keyAttestationPolicy{
		Anchors:            anchors,
		RequiredFor:        kaCfg.RequiredFor,
		KeyStorage:         kaCfg.KeyStorage,
		UserAuthentication: kaCfg.UserAuthentication,
		MaxAge:             time.Duration(kaCfg.MaxAgeSeconds) * time.Second,
	}

	statusList, err := statusListPolicyFrom(cfg.StatusList)
	if err != nil {
		return nil, err
	}

	// Pre-authorized offers are served while the token endpoint redeems their codes, that is while the grant
	// type is allowed. An empty allow list allows every supported grant type.
	var preAuthCodes preauthcode.StoreInterface
	allowedGrants := runtime.Config.OAuth.AllowedGrantTypes
	if len(allowedGrants) == 0 || slices.Contains(allowedGrants, string(providers.GrantTypePreAuthorizedCode)) {
		preAuthCodes = preauthcode.Initialize(store)
	}

	if err := checkTxCodeLength(cfg.PreAuthorizedCode.TxCodeLength); err != nil {
		return nil, err
	}

	offerScheme, err := offerSchemeFrom(cfg.OfferURIScheme)
	if err != nil {
		return nil, err
	}

	encryption, err := newEncryptionSettings(context.Background(), cfg.CredentialEncryption, cfg.EncryptionKeyID,
		cfg.SigningKeyID, cryptoProvider, func(keyID string) (jwe.JWEServiceInterface, error) {
			return jwe.Initialize(cryptoProvider, joseconfig.Config{PreferredKeyID: keyID})
		})
	if err != nil {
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
		HAIPStrict:           cfg.HAIPStrict,
		OfferScheme:          offerScheme,
		PreAuthorizedCodeTTL: time.Duration(cfg.PreAuthorizedCode.CodeTTLSeconds) * time.Second,
		TxCodeRequired:       cfg.PreAuthorizedCode.TxCodeRequired,
		TxCodeLength:         cfg.PreAuthorizedCode.TxCodeLength,
		TxCodeDelivery:       txCodeDeliveryPolicyFromConfig(cfg.PreAuthorizedCode.TxCodeDelivery),
		KeyAttestation:       keyAttestation,
		StatusList:           statusList,
	}, cryptoProvider, providers.KeyRef{KeyID: cfg.SigningKeyID},
		signingKey.Algorithm, signingKey.Thumbprint, x5c,
		newOpenID4VCIStore(store), tokenValidator, userService, credSvc, actorProvider, authzService, preAuthCodes,
		auditBus)
	if err != nil {
		return nil, err
	}

	// An issuer registration certificate's sub must equal the organizationIdentifier of the certificate that
	// signs the credentials, and it should register every credential configuration the issuer offers.
	if accessCert, err := x509.ParseCertificate(signingKey.CertificateDER); err == nil {
		openid4vc.SetIssuerAccessCertificate(accessCert)
		warnIfNoCountry(accessCert)
	}
	openid4vc.SetOfferedCredentials(func(ctx context.Context) []regcert.OfferedCredential {
		return registeredOfferings(ctx, credSvc)
	})

	if impl, ok := svc.(*openid4vciService); ok {
		if cfg.StatusList.Enabled {
			impl.statuses = newStatusStore()
		}
		impl.encryption = encryption
		impl.txCodeNotifier = notifier
		impl.txCodeRenderer = renderer
	}

	nonceTTL := time.Duration(cfg.NonceTTLSeconds) * time.Second
	handler := newOpenID4VCIHandler(svc, dpopVerifier, baseURL+credentialPath, nonceTTL)
	registerRoutes(mux, handler)
	if preAuthCodes != nil {
		registerPreAuthorizedOfferRoute(mux, handler)
	}
	if cfg.StatusList.Enabled {
		registerStatusRoutes(mux, handler)
	}
	return svc, nil
}

// offerSchemeFrom validates the configured offer URI scheme; empty is the standard openid-credential-offer.
func offerSchemeFrom(scheme string) (string, error) {
	switch scheme {
	case "", "openid-credential-offer":
		return credentialOfferScheme, nil
	case "haip-vci":
		return haipOfferScheme, nil
	default:
		return "", fmt.Errorf("%w: offer_uri_scheme must be openid-credential-offer or haip-vci", ErrPolicy)
	}
}

// checkTxCodeLength refuses a length outside the accepted range, which would make every offer that sets none
// fail.
func checkTxCodeLength(length int) error {
	if length != 0 && (length < minTxCodeLength || length > maxTxCodeLength) {
		return fmt.Errorf("%w: pre_authorized_code.tx_code_length must be 0 or between %d and %d",
			ErrPolicy, minTxCodeLength, maxTxCodeLength)
	}
	return nil
}

// checkIssuerCertificate checks that the signing certificate names the credential issuer identifier, as an
// SD-JWT VC verifier expects of a credential carrying an x5c header (Paradym enforces it; some wallets do
// not). A strict server refuses to start without it, a lenient one only warns.
func checkIssuerCertificate(certDER []byte, credentialIssuer string, strict bool) error {
	cert, err := x509.ParseCertificate(certDER)
	if err != nil || x5cpkg.CoversIdentifier(cert, credentialIssuer) {
		return nil
	}
	const format = "the signing certificate does not name the credential issuer %q (a dNSName or URI subject " +
		"alternative name): wallets that check it refuse the credentials"
	if strict {
		return fmt.Errorf(format, credentialIssuer)
	}
	log.GetLogger().Warn(context.Background(), fmt.Sprintf(format, credentialIssuer))
	return nil
}

// hasCountry reports whether a certificate names a country in its subject.
func hasCountry(cert *x509.Certificate) bool {
	return len(cert.Subject.Country) > 0
}

// warnIfNoCountry warns when the signing certificate names no country in its subject. ISO/IEC 18013-5
// (annex B.1.4) requires one of a document signer certificate, and a wallet such as Paradym refuses an mdoc
// signed with a certificate without it. It only warns: an issuer of SD-JWT VCs does not need a country, and
// mdoc credential configurations can be added after the start.
func warnIfNoCountry(cert *x509.Certificate) {
	if hasCountry(cert) {
		return
	}
	log.GetLogger().Warn(context.Background(),
		"The signing certificate has no country (C) in its subject; wallets refuse the mdocs it signs",
		log.String("subject", cert.Subject.String()))
}

// statusListPolicyFrom validates the status list configuration.
func statusListPolicyFrom(cfg config.StatusListConfig) (statusListPolicy, error) {
	if !cfg.Enabled {
		return statusListPolicy{}, nil
	}
	if cfg.ListSize < 1024 || cfg.ListSize > 1<<24 {
		return statusListPolicy{}, fmt.Errorf("%w: status_list.list_size must be between 1024 and %d",
			ErrPolicy, 1<<24)
	}
	if cfg.TTLSeconds <= 0 || cfg.MinValiditySeconds < 0 {
		return statusListPolicy{}, fmt.Errorf("%w: status_list.ttl_seconds must be positive", ErrPolicy)
	}
	return statusListPolicy{
		ListSize:    cfg.ListSize,
		TTL:         time.Duration(cfg.TTLSeconds) * time.Second,
		MinValidity: time.Duration(cfg.MinValiditySeconds) * time.Second,
	}, nil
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
