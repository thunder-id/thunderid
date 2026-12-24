// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vp

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"time"

	authncommon "github.com/thunder-id/thunderid/internal/authn/common"
	"github.com/thunder-id/thunderid/internal/system/jose/jwt"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/vc/verifier"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// OpenID4VPServiceInterface is the external contract for the OpenID4VP verifier.
type OpenID4VPServiceInterface interface {
	// Initiate creates a new presentation request.
	Initiate(ctx context.Context, req InitiateRequest) (*Initiation, *tidcommon.ServiceError)
	// GetResult returns the current state of a request, consuming terminal states from the store. A
	// completed result is returned to only one caller.
	GetResult(ctx context.Context, state string) (*RequestState, *tidcommon.ServiceError)
	// ConfirmUserCode checks the user code entered in the browser that started the request. On a
	// match the request completes and its state is returned and removed from the store. A wrong code
	// returns the updated state with ErrorInvalidUserCode until the attempts run out, then
	// ErrorUserCodeRejected.
	ConfirmUserCode(ctx context.Context, state, userCode string) (*RequestState, *tidcommon.ServiceError)
	// Authenticate converts an OpenID4VP credential into an authentication result.
	Authenticate(ctx context.Context, cred *authncommon.OpenID4VPCredential) (
		*authncommon.AuthnResult, *tidcommon.ServiceError,
	)
	// PollInterval returns how long a UI should wait before polling again, or 0 when it should not poll.
	PollInterval(status Status) time.Duration
}

var _ OpenID4VPServiceInterface = (*openid4vpService)(nil)

const (
	// userCodeDigits is the length of the numeric user code shown on the wallet device.
	userCodeDigits = 6
	// userCodeSpace is the number of possible user codes, 10^userCodeDigits.
	userCodeSpace = 1_000_000
	// maxSwapRetries bounds how often a conditional write is retried after losing a race.
	maxSwapRetries = 2
	// defaultWalletURI is the wallet deep link base used when the verifier configures none.
	defaultWalletURI = "openid4vp://"
	// Defaults applied when the configuration leaves a TTL, attempt limit or polling interval unset.
	defaultStateTTLSeconds = 300
	// defaultResponseCodeTTLSeconds is the TTL for a response_code issued by the wallet.
	defaultResponseCodeTTLSeconds = 30
	// defaultUserCodeTTLSeconds is the TTL for the user code.
	defaultUserCodeTTLSeconds = 120
	// defaultUserCodeMaxAttempts is the maximum number of attempts for the user code.
	defaultUserCodeMaxAttempts = 2
	// defaultPendingIntervalSeconds is the polling interval for pending requests.
	defaultPendingIntervalSeconds = 5
	// defaultActiveIntervalSeconds is the polling interval for active requests.
	defaultActiveIntervalSeconds = 2
)

// openid4vpService drives the OpenID4VP verifier: issues signed requests, verifies encrypted responses.
type openid4vpService struct {
	cfg                    engineconfig.OpenID4VPConfig
	store                  openID4VPStoreInterface
	verifierConfigProvider providers.VCVerifierClientConfigProvider
	cryptoProvider         providers.RuntimeCryptoProvider
	signingKeyRef          providers.KeyRef
	signingAlg             string
	x5c                    []string
	jwtSvc                 jwt.JWTServiceInterface
	requestURL             string
	responseURL            string
	verifierRegistry       verifier.VCVerifierRegistryInterface
	issuerURL              string
	i18nProvider           providers.I18nProvider
	logger                 *log.Logger
}

// newOpenID4VPService creates an OpenID4VP verifier engine.
func newOpenID4VPService(
	cfg engineconfig.OpenID4VPConfig,
	store openID4VPStoreInterface,
	cryptoProvider providers.RuntimeCryptoProvider,
	signingKeyRef providers.KeyRef,
	signingAlg string,
	x5c []string,
	verifierRegistry verifier.VCVerifierRegistryInterface,
	verifierConfigProvider providers.VCVerifierClientConfigProvider,
	jwtSvc jwt.JWTServiceInterface,
	requestURL string,
	responseURL string,
	issuerURL string,
	i18nProvider providers.I18nProvider,
) (*openid4vpService, error) {
	if store == nil || verifierConfigProvider == nil || cryptoProvider == nil || verifierRegistry == nil {
		return nil, fmt.Errorf("%w: store, verifier registry, crypto provider and verifier config provider "+
			"are required", ErrPolicy)
	}
	if requestURL == "" || responseURL == "" {
		return nil, fmt.Errorf("%w: request_uri and response_uri base URLs are required", ErrPolicy)
	}
	return &openid4vpService{
		cfg:                    cfg,
		store:                  store,
		verifierConfigProvider: verifierConfigProvider,
		cryptoProvider:         cryptoProvider,
		signingKeyRef:          signingKeyRef,
		signingAlg:             signingAlg,
		x5c:                    x5c,
		jwtSvc:                 jwtSvc,
		requestURL:             requestURL,
		responseURL:            responseURL,
		verifierRegistry:       verifierRegistry,
		issuerURL:              issuerURL,
		i18nProvider:           i18nProvider,
		logger:                 log.GetLogger().With(log.String(log.LoggerKeyComponentName, "OpenID4VPService")),
	}, nil
}

func (s *openid4vpService) Initiate(
	ctx context.Context, req InitiateRequest,
) (*Initiation, *tidcommon.ServiceError) {
	init, err := s.initiate(ctx, req)
	if err != nil {
		return nil, toServiceError(err)
	}
	return init, nil
}

// Initiate creates a fresh request for definitionID.
func (s *openid4vpService) initiate(
	ctx context.Context, req InitiateRequest,
) (*Initiation, error) {
	verifierClientConfig, err := s.resolveVerifierClientConfig(ctx, req.VerifierID)
	if err != nil {
		return nil, err
	}
	// Fail before the user shares a credential that could not be verified.
	if _, err := s.resolveVCVerifier(ctx, verifierClientConfig); err != nil {
		return nil, err
	}

	clientID, err := deriveClientID(verifierClientConfig.ClientIDScheme, verifierClientConfig.ClientID,
		s.x5c, s.responseURL)
	if err != nil {
		return nil, fmt.Errorf("%w: failed to derive client_id: %w", ErrPolicy, err)
	}
	state, err := randomToken()
	if err != nil {
		return nil, fmt.Errorf("failed to generate state: %w", err)
	}
	nonce, err := randomToken()
	if err != nil {
		return nil, fmt.Errorf("failed to generate nonce: %w", err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("failed to generate ephemeral key: %w", err)
	}

	// The wallet must be redirected to a page that exchanges the response_code, so user code
	// confirmation needs the result redirect URI.
	var binding, bindingHash string
	if req.RequireUserCodeConfirmation {
		if s.cfg.ResultRedirectURI == "" {
			return nil, fmt.Errorf("%w: result_redirect_uri is required for user code confirmation", ErrPolicy)
		}
		binding, err = randomToken()
		if err != nil {
			return nil, fmt.Errorf("failed to generate binding: %w", err)
		}
		bindingHash = hashSecret(binding)
	}

	requestURI := s.requestURI(state)
	walletURI := WalletAuthorizationURI(verifierClientConfig.WalletURI, clientID, requestURI, s.cfg.RequestURIMethod)
	expiresAt := time.Now().Add(time.Duration(s.cfg.StateTTLSeconds) * time.Second)
	rs := &RequestState{
		State:                       state,
		VerifierID:                  req.VerifierID,
		ResponseMode:                responseModeOf(verifierClientConfig),
		Nonce:                       nonce,
		EphemeralKey:                key,
		ClientID:                    clientID,
		RequestURI:                  requestURI,
		WalletURI:                   walletURI,
		Status:                      StatusPending,
		ExpiresAt:                   expiresAt,
		RequireUserCodeConfirmation: req.RequireUserCodeConfirmation,
		BindingHash:                 bindingHash,
		ClientName:                  req.Client.Name,
		ClientLogoURI:               req.Client.LogoURI,
	}
	if err := s.store.SaveRequestState(ctx, rs); err != nil {
		s.logger.Error(ctx, "Failed to store OpenID4VP request state",
			log.String("verifierClientConfigID", req.VerifierID), log.String("error", err.Error()))
		return nil, fmt.Errorf("failed to store request state: %w", err)
	}

	return &Initiation{
		State:      state,
		ClientID:   clientID,
		RequestURI: requestURI,
		WalletURI:  walletURI,
		ExpiresAt:  expiresAt,
		Binding:    binding,
	}, nil
}

// GetResult returns the request state, consuming terminal states from the store (result delivered once).
func (s *openid4vpService) GetResult(ctx context.Context, state string) (*RequestState, *tidcommon.ServiceError) {
	rs, ok := s.store.GetRequestState(ctx, state)
	if !ok || rs == nil {
		return nil, &ErrorUnknownState
	}
	if time.Now().After(rs.ExpiresAt) {
		s.logger.Debug(ctx, "OpenID4VP request state expired", log.String("state", state))
		rs.Status = StatusExpired
		_ = s.store.DeleteRequestState(ctx, state)
		return rs, nil
	}
	// A request waiting for its response_code or user code fails once that code expires, so the
	// browser polling it is not left waiting until the whole request expires.
	if reason := expiredCodeReason(rs); reason != "" {
		rs.Status = StatusFailed
		rs.FailureReason = reason
	}
	switch rs.Status {
	case StatusCompleted:
		if s.jwtSvc == nil {
			return nil, &tidcommon.InternalServerError
		}
		claims := map[string]interface{}{
			"aud":             s.issuerURL,
			"jti":             rs.State,
			"txn":             rs.State,
			"definition_id":   rs.VerifierID,
			"subject":         rs.Result.Subject,
			"verified_claims": rs.Result.Claims,
			"verifier":        rs.ClientID,
		}
		token, _, svcErr := s.jwtSvc.GenerateJWT(ctx, rs.Result.Subject, s.issuerURL,
			int64(s.cfg.ResultTokenValiditySeconds), claims, "JWT", "")
		if svcErr != nil {
			s.logger.Error(ctx, "Failed to issue OpenID4VP result token",
				log.String("state", state), log.String("error", svcErr.Code))
			return nil, &tidcommon.InternalServerError
		}
		// Only the poll that removes the completed state delivers the result, so concurrent polls
		// cannot both receive a result token.
		if svcErr := s.takeCompleted(ctx, state); svcErr != nil {
			return nil, svcErr
		}
		rs.ResultToken = token
	case StatusFailed:
		_ = s.store.DeleteRequestState(ctx, state)
	}
	return rs, nil
}

// ConfirmUserCode checks userCode against the user code issued for state. Each wrong code counts as
// an attempt; the request fails when the attempts run out or the code expires. A write that loses a
// race with another writer is retried from a fresh read, so every attempt is counted.
func (s *openid4vpService) ConfirmUserCode(
	ctx context.Context, state, userCode string,
) (*RequestState, *tidcommon.ServiceError) {
	for range maxSwapRetries {
		rs, err := s.load(ctx, state)
		if err != nil {
			return nil, toServiceError(err)
		}
		if rs.Status != StatusUserCodeIssued {
			return nil, &ErrorUnknownState
		}

		if time.Now().After(rs.UserCodeExpiresAt) {
			rs.Status = StatusFailed
			rs.FailureReason = "user code expired"
		} else if secretMatches(rs.UserCodeHash, userCode) {
			rs.Status = StatusCompleted
		} else {
			rs.UserCodeAttemptsRemaining--
			if rs.UserCodeAttemptsRemaining <= 0 {
				rs.Status = StatusFailed
				rs.FailureReason = "user code attempts exhausted"
			}
		}
		if rs.Status != StatusUserCodeIssued {
			rs.UserCodeHash = ""
		}

		swapped, err := s.store.CompareAndSwapRequestState(ctx, rs)
		if err != nil {
			s.logger.Error(ctx, "Failed to persist OpenID4VP user code confirmation",
				log.String("state", state), log.Error(err))
			return nil, &tidcommon.InternalServerError
		}
		if !swapped {
			continue
		}

		switch rs.Status {
		case StatusCompleted:
			// A concurrent poll may read the completed state first; only one of them delivers it.
			if svcErr := s.takeCompleted(ctx, state); svcErr != nil {
				return nil, svcErr
			}
			return rs, nil
		case StatusFailed:
			s.logger.Debug(ctx, "OpenID4VP user code rejected",
				log.String("state", state), log.String("reason", rs.FailureReason))
			_ = s.store.DeleteRequestState(ctx, state)
			return nil, &ErrorUserCodeRejected
		default:
			return rs, &ErrorInvalidUserCode
		}
	}

	s.logger.Error(ctx, "OpenID4VP user code confirmation kept conflicting with concurrent writes",
		log.String("state", state))
	return nil, &tidcommon.InternalServerError
}

// Authenticate converts a verified presentation credential into an AuthnResult.
func (s *openid4vpService) Authenticate(_ context.Context, cred *authncommon.OpenID4VPCredential) (
	*authncommon.AuthnResult, *tidcommon.ServiceError) {
	if cred == nil {
		return nil, &tidcommon.InternalServerError
	}

	if cred.Subject == "" {
		return nil, &ErrorVerificationFailed
	}

	claims := make(map[string]interface{}, len(cred.Claims)+1)
	for k, v := range cred.Claims {
		claims[k] = v
	}
	claims["sub"] = cred.Subject

	// Identification keys on subject only so IdentifyEntity matches a returning
	// holder by sub rather than over all disclosed claims.
	return &authncommon.AuthnResult{
		Token:               map[string]interface{}{"sub": cred.Subject},
		AuthenticatedClaims: claims,
	}, nil
}

// PollInterval returns how long a client should wait before polling again, or 0 when it should not poll.
func (s *openid4vpService) PollInterval(status Status) time.Duration {
	switch status {
	case StatusPending:
		return time.Duration(s.cfg.Polling.PendingIntervalSeconds) * time.Second
	case StatusStarted, StatusReceived, StatusVerified:
		return time.Duration(s.cfg.Polling.ActiveIntervalSeconds) * time.Second
	default:
		return 0
	}
}

// resolveVerifierClientConfig fetches the verifier client configuration for verifierID and builds its
// engine representation.
func (s *openid4vpService) resolveVerifierClientConfig(
	ctx context.Context, verifierID string,
) (*providers.VCVerifierClientConfig, error) {
	cfg, svcErr := s.verifierConfigProvider.GetVCVerifierClientConfigByID(ctx, verifierID)
	if svcErr != nil {
		if svcErr.Type == tidcommon.ClientErrorType {
			return nil, fmt.Errorf("%w: no verifier client configuration found for %q",
				ErrUnknownDefinition, verifierID)
		}
		return nil, fmt.Errorf("failed to resolve verifier client configuration %q", verifierID)
	}
	if cfg == nil {
		return nil, fmt.Errorf("%w: no verifier client configuration found for %q",
			ErrUnknownDefinition, verifierID)
	}
	if len(cfg.DCQL.Credentials) == 0 {
		return nil, fmt.Errorf("%w: verifier client configuration %q has no credential queries",
			ErrPolicy, verifierID)
	}
	switch cfg.ResponseMode {
	case "", providers.ResponseModeDirectPost, providers.ResponseModeDirectPostJWT:
	default:
		return nil, fmt.Errorf("%w: verifier client configuration %q has unsupported response mode %q",
			ErrPolicy, verifierID, cfg.ResponseMode)
	}
	return cfg, nil
}

// resolveVCVerifier returns the VC verifier for the credential format requested by cfg, which must have
// been returned by resolveVerifierClientConfig.
func (s *openid4vpService) resolveVCVerifier(
	ctx context.Context, cfg *providers.VCVerifierClientConfig,
) (providers.VCVerifierProvider, error) {
	vcVerifier, err := s.verifierRegistry.GetVerifier(cfg.DCQL.Credentials[0].Format)
	if err != nil {
		s.logger.Error(ctx, "No VC verifier available for the requested credential format",
			log.String("verifierClientConfigID", cfg.VerifierID), log.Error(err))
		return nil, fmt.Errorf("%w: %w", ErrPolicy, err)
	}
	return vcVerifier, nil
}

// takeCompleted removes a completed request state so its result is delivered once. It returns
// ErrorUnknownState when another caller has already taken it.
func (s *openid4vpService) takeCompleted(ctx context.Context, state string) *tidcommon.ServiceError {
	taken, err := s.store.TakeRequestState(ctx, state)
	if err != nil {
		s.logger.Error(ctx, "Failed to consume completed OpenID4VP request state",
			log.String("state", state), log.Error(err))
		return &tidcommon.InternalServerError
	}
	if !taken {
		return &ErrorUnknownState
	}
	return nil
}

// load fetches non-expired state, deleting and rejecting expired entries.
func (s *openid4vpService) load(ctx context.Context, state string) (*RequestState, error) {
	rs, ok := s.store.GetRequestState(ctx, state)
	if !ok || rs == nil {
		return nil, ErrUnknownState
	}
	if time.Now().After(rs.ExpiresAt) {
		_ = s.store.DeleteRequestState(ctx, state)
		return nil, ErrUnknownState
	}
	return rs, nil
}

// fail records a verification failure and returns the wrapped reason.
func (s *openid4vpService) fail(ctx context.Context, rs *RequestState, reason error) error {
	rs.Status = StatusFailed
	rs.FailureReason = reason.Error()
	s.logger.Debug(ctx, "OpenID4VP presentation verification failed",
		log.String("state", rs.State), log.String("reason", reason.Error()))
	swapped, err := s.store.CompareAndSwapRequestState(ctx, rs)
	if err != nil {
		s.logger.Error(ctx, "Failed to persist OpenID4VP failure state",
			log.String("state", rs.State), log.String("error", err.Error()))
	} else if !swapped {
		s.logger.Debug(ctx, "OpenID4VP request state changed concurrently, failure state not recorded",
			log.String("state", rs.State))
	}
	return reason
}

// failOnInvalidConfig marks rs failed when err, returned by resolveVerifierClientConfig, means the
// verifier client configuration was removed or is invalid, so the browser polling it does not wait
// until the state expires. Other errors may be transient and leave rs unchanged for the wallet to retry.
func (s *openid4vpService) failOnInvalidConfig(ctx context.Context, rs *RequestState, err error) error {
	if errors.Is(err, ErrUnknownDefinition) || errors.Is(err, ErrPolicy) {
		return s.fail(ctx, rs, err)
	}
	return err
}

// expiredCodeReason returns why rs failed when the code it is waiting for has expired, or "".
func expiredCodeReason(rs *RequestState) string {
	now := time.Now()
	switch {
	case rs.Status == StatusVerified && now.After(rs.ResponseCodeExpiresAt):
		return "response code expired"
	case rs.Status == StatusUserCodeIssued && now.After(rs.UserCodeExpiresAt):
		return "user code expired"
	}
	return ""
}

// generateUserCode returns a random numeric user code of userCodeDigits digits.
func generateUserCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(userCodeSpace))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%0*d", userCodeDigits, n.Int64()), nil
}

// hashSecret returns the base64url-encoded SHA-256 of secret, so secrets are never stored in plain.
func hashSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// secretMatches reports, in constant time, whether candidate hashes to storedHash.
func secretMatches(storedHash, candidate string) bool {
	if storedHash == "" || candidate == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(storedHash), []byte(hashSecret(candidate))) == 1
}

// randomToken returns 32 cryptographically random bytes, base64url-encoded.
func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// deriveClientID builds the full client_id value from the configured scheme and the signing
// certificate; an empty scheme means x509_san_dns. A pre-registered client_id carries no prefix
// (OpenID4VP 1.0 §5.9.2). responseURL is used only for the redirect_uri scheme.
func deriveClientID(
	scheme providers.ClientIDScheme, id string, x5c []string, responseURL string,
) (string, error) {
	switch scheme {
	case providers.ClientIDSchemePreRegistered:
		if id == "" {
			return "", fmt.Errorf("client_id is required for the %q client_id_scheme", scheme)
		}
		return id, nil
	case providers.ClientIDSchemeX509Hash:
		der, err := leafCertDER(x5c)
		if err != nil {
			return "", err
		}
		hash := sha256.Sum256(der)
		return "x509_hash:" + base64.RawURLEncoding.EncodeToString(hash[:]), nil
	case "", providers.ClientIDSchemeX509SanDNS:
		der, err := leafCertDER(x5c)
		if err != nil {
			return "", err
		}
		cert, err := x509.ParseCertificate(der)
		if err != nil {
			return "", fmt.Errorf("failed to parse signing certificate: %w", err)
		}
		if len(cert.DNSNames) == 0 {
			return "", fmt.Errorf("signing certificate has no DNS SAN entries")
		}
		return "x509_san_dns:" + cert.DNSNames[0], nil
	case providers.ClientIDSchemeRedirectURI:
		return "redirect_uri:" + responseURL, nil
	default:
		return "", fmt.Errorf("unsupported client_id_scheme %q", scheme)
	}
}

// leafCertDER decodes the leaf certificate from a standard base64 encoded x5c chain.
func leafCertDER(x5c []string) ([]byte, error) {
	if len(x5c) == 0 {
		return nil, fmt.Errorf("signing certificate chain is empty")
	}
	der, err := base64.StdEncoding.DecodeString(x5c[0])
	if err != nil {
		return nil, fmt.Errorf("failed to decode signing certificate: %w", err)
	}
	return der, nil
}
