// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vci

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"time"

	"github.com/thunder-id/thunderid/internal/system/deployment"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
	"github.com/thunder-id/thunderid/internal/system/utils"
	"github.com/thunder-id/thunderid/internal/vc/mdoc"
	"github.com/thunder-id/thunderid/internal/vc/statuslist"
)

const (
	// statusListPath serves status list tokens; the list id follows.
	statusListPath = "/openid4vci/status-lists"
	// issuedCredentialsPath manages issued credentials' statuses.
	issuedCredentialsPath = "/openid4vci/issued-credentials" //nolint:gosec // a path, not a credential
	// maxStatusLists bounds how many lists the issuer opens.
	maxStatusLists = 64
	// allocationAttempts is how many random positions are tried per list before moving to the next.
	allocationAttempts = 8
	// statusTokenLifetime is how long a status list token stays valid (its exp), beyond its ttl.
	statusTokenLifetime = 24 * time.Hour

	// cwtCacheSuffix tells the cached CWT form of a status list token from its JWT form.
	cwtCacheSuffix = "\x00cwt"

	// CWT claim keys (RFC 8392 section 3.1).
	cwtClaimIssuer     = 1
	cwtClaimSubject    = 2
	cwtClaimExpiration = 4
	cwtClaimIssuedAt   = 6
)

// Errors of status management.
var (
	ErrStatusListsDisabled  = errors.New("openid4vci: status lists are not enabled")
	ErrUnknownStatusList    = errors.New("openid4vci: unknown status list")
	ErrUnknownCredential    = errors.New("openid4vci: unknown issued credential")
	ErrInvalidStatus        = errors.New("openid4vci: invalid credential status")
	ErrCredentialRevoked    = errors.New("openid4vci: the credential is revoked")
	ErrStatusListsExhausted = errors.New("openid4vci: no free status list position")
)

// cachedStatusToken is a signed status list token, in JWT (token) or CWT (cwt) form, until it expires.
type cachedStatusToken struct {
	token   string
	cwt     []byte
	expires time.Time
}

// statusEnabled reports whether issued credentials carry a status.
func (s *openid4vciService) statusEnabled() bool {
	return s.statuses != nil
}

// allocateStatus draws a random free position in a status list for a credential, records it, and
// returns the credential's status reference. It returns nil when status lists are off or the credential
// is short-lived enough to need none, unless required.
func (s *openid4vciService) allocateStatus(
	ctx context.Context, subjectID, configuration string, issuedAt time.Time, validity time.Duration,
	required bool,
) (*statuslist.Reference, error) {
	// A credential that must carry a status gets one whatever its validity, and is refused when status lists are
	// off, as it could not be revoked.
	if required && !s.statusEnabled() {
		return nil, fmt.Errorf("%w: the eudi conformance profile needs status lists, which are off", ErrIssuance)
	}
	if !s.statusEnabled() || (!required && validity < s.policy(ctx).StatusList.MinValidity) {
		return nil, nil
	}
	id, err := utils.GenerateUUIDv7()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrIssuance, err)
	}
	size := big.NewInt(int64(s.cfg.StatusList.ListSize))
	for list := 1; list <= maxStatusLists; list++ {
		listID := strconv.Itoa(list)
		for range allocationAttempts {
			n, err := rand.Int(rand.Reader, size)
			if err != nil {
				return nil, fmt.Errorf("%w: %w", ErrIssuance, err)
			}
			inserted, err := s.statuses.insert(ctx, IssuedCredentialStatus{
				ID: id, ListID: listID, Index: int(n.Int64()), SubjectID: subjectID, Configuration: configuration,
				Status: credentialStatusValid, IssuedAt: issuedAt, UpdatedAt: issuedAt,
				ExpiresAt: issuedAt.Add(validity),
			})
			if err != nil {
				return nil, fmt.Errorf("%w: %w", ErrIssuance, err)
			}
			if inserted {
				return &statuslist.Reference{Index: int(n.Int64()), URI: s.statusListURI(listID)}, nil
			}
		}
	}
	return nil, ErrStatusListsExhausted
}

func (s *openid4vciService) statusListURI(listID string) string {
	return s.cfg.BaseURL + statusListPath + "/" + listID
}

// StatusListToken returns the signed status list token of a list (draft-ietf-oauth-status-list section
// 5.1): a JWT whose sub is the list's URI, carrying the compressed list, cached for the policy's ttl.
func (s *openid4vciService) StatusListToken(ctx context.Context, listID string) (string, time.Duration, error) {
	cacheKey := statusTokenCacheKey(ctx, listID)
	ttl, now, cached, err := s.statusTokenPrelude(ctx, listID, cacheKey)
	if err != nil || cached != nil {
		if cached != nil {
			return cached.token, ttl, nil
		}
		return "", 0, err
	}
	values, err := s.statusValues(ctx, listID, now)
	if err != nil {
		return "", 0, err
	}
	lst, err := statuslist.Encode(s.cfg.StatusList.ListSize, values)
	if err != nil {
		return "", 0, fmt.Errorf("%w: %w", ErrIssuance, err)
	}

	header := map[string]interface{}{"alg": s.signingAlg, "typ": statuslist.TokenType, "x5c": s.x5c}
	if s.kid != "" {
		header["kid"] = s.kid
	}
	claims := map[string]interface{}{
		"sub": s.statusListURI(listID),
		"iss": s.cfg.CredentialIssuer,
		"iat": now.Unix(),
		"exp": now.Add(statusTokenLifetime).Unix(),
		"ttl": int64(ttl / time.Second),
		"status_list": map[string]interface{}{
			"bits": statuslist.Bits,
			"lst":  lst,
		},
	}
	token, err := s.signJWT(ctx, header, claims)
	if err != nil {
		return "", 0, err
	}
	s.statusTokens.Store(cacheKey, cachedStatusToken{token: token, expires: now.Add(ttl)})
	return token, ttl, nil
}

// StatusListTokenCWT returns the status list token of a list in CWT form (draft-ietf-oauth-status-list
// section 6): a COSE_Sign1 over the same claims, as integer keys. ISO/IEC 18013-5 section 12.3.6.3 requires
// this form for the status of an mdoc, so a verifier reading one asks for it with Accept.
func (s *openid4vciService) StatusListTokenCWT(
	ctx context.Context, listID string,
) ([]byte, time.Duration, error) {
	cacheKey := statusTokenCacheKey(ctx, listID) + cwtCacheSuffix
	ttl, now, cached, err := s.statusTokenPrelude(ctx, listID, cacheKey)
	if err != nil || cached != nil {
		if cached != nil {
			return cached.cwt, ttl, nil
		}
		return nil, 0, err
	}
	if s.signingAlg != "ES256" {
		return nil, 0, fmt.Errorf("%w: a CWT status list token requires an ES256 signing key", ErrIssuance)
	}
	values, err := s.statusValues(ctx, listID, now)
	if err != nil {
		return nil, 0, err
	}
	lst, err := statuslist.Compress(s.cfg.StatusList.ListSize, values)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %w", ErrIssuance, err)
	}
	chain, err := s.x5cChain()
	if err != nil {
		return nil, 0, err
	}
	claims := map[int]interface{}{
		cwtClaimIssuer:                s.cfg.CredentialIssuer,
		cwtClaimSubject:               s.statusListURI(listID),
		cwtClaimExpiration:            now.Add(statusTokenLifetime).Unix(),
		cwtClaimIssuedAt:              now.Unix(),
		statuslist.CWTClaimTTL:        int64(ttl / time.Second),
		statuslist.CWTClaimStatusList: map[string]interface{}{"bits": statuslist.Bits, "lst": lst},
	}
	token, err := mdoc.SignCWT(claims, statuslist.CWTMediaType, chain, s.coseSigner(ctx))
	if err != nil {
		return nil, 0, fmt.Errorf("%w: failed to sign status list: %w", ErrIssuance, err)
	}
	s.statusTokens.Store(cacheKey, cachedStatusToken{cwt: token, expires: now.Add(ttl)})
	return token, ttl, nil
}

// statusTokenPrelude checks that a status list exists and returns its ttl and the current time, with
// the cached token under cacheKey when it is still fresh.
func (s *openid4vciService) statusTokenPrelude(
	ctx context.Context, listID, cacheKey string,
) (time.Duration, time.Time, *cachedStatusToken, error) {
	if !s.statusEnabled() {
		return 0, time.Time{}, nil, ErrStatusListsDisabled
	}
	n, err := strconv.Atoi(listID)
	if err != nil || n < 1 || n > maxStatusLists || strconv.Itoa(n) != listID {
		return 0, time.Time{}, nil, ErrUnknownStatusList
	}
	now := time.Now()
	ttl := s.policy(ctx).StatusList.TTL
	if cached, ok := s.statusTokens.Load(cacheKey); ok && now.Before(cached.(cachedStatusToken).expires) {
		c := cached.(cachedStatusToken)
		return ttl, now, &c, nil
	}
	return ttl, now, nil, nil
}

// statusValues reads the credentials of a list that are not valid, as the statuses a list encodes.
func (s *openid4vciService) statusValues(
	ctx context.Context, listID string, now time.Time,
) (map[int]uint8, error) {
	stored, err := s.statuses.statuses(ctx, listID, now)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrIssuance, err)
	}
	values := make(map[int]uint8, len(stored))
	for idx, status := range stored {
		switch status {
		case credentialStatusInvalid:
			values[idx] = statuslist.Invalid
		case credentialStatusSuspended:
			values[idx] = statuslist.Suspended
		}
	}
	return values, nil
}

// statusTokenCacheKey keys a cached status list token by deployment as well as list, as the store scopes
// the statuses it is built from.
func statusTokenCacheKey(ctx context.Context, listID string) string {
	return deployment.Resolve(ctx) + "\x00" + listID
}

// signJWT signs a compact JWS with the issuer key.
func (s *openid4vciService) signJWT(
	ctx context.Context, header, claims map[string]interface{},
) (string, error) {
	h, err := json.Marshal(header)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrIssuance, err)
	}
	c, err := json.Marshal(claims)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrIssuance, err)
	}
	input := base64.RawURLEncoding.EncodeToString(h) + "." + base64.RawURLEncoding.EncodeToString(c)
	derSig, err := s.cryptoProvider.Sign(ctx, s.signingKeyRef, s.signingAlg, []byte(input))
	if err != nil {
		return "", fmt.Errorf("%w: failed to sign status list: %w", ErrIssuance, err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(ecdsaDERToJWS(derSig, s.signingAlg)), nil
}

// ListIssuedCredentials returns a user's unexpired issued credentials, for a caller that may issue
// credentials in the user's organization unit.
func (s *openid4vciService) ListIssuedCredentials(
	ctx context.Context, userID string,
) ([]IssuedCredentialStatus, error) {
	if !s.statusEnabled() {
		return nil, ErrStatusListsDisabled
	}
	if _, err := s.authorizeOfferUser(ctx, userID); err != nil {
		return nil, err
	}
	return s.statuses.bySubject(ctx, userID, time.Now())
}

// SetCredentialStatus revokes (invalid), suspends or reinstates (valid) an issued credential. A revoked
// credential stays revoked. The list's cached token is dropped so the change is published at once.
func (s *openid4vciService) SetCredentialStatus(
	ctx context.Context, id, status string,
) (*IssuedCredentialStatus, error) {
	if !s.statusEnabled() {
		return nil, ErrStatusListsDisabled
	}
	if status != credentialStatusValid && status != credentialStatusInvalid && status != credentialStatusSuspended {
		return nil, ErrInvalidStatus
	}
	current, err := s.statuses.get(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrIssuance, err)
	}
	if current == nil {
		return nil, ErrUnknownCredential
	}
	if _, err := s.authorizeOfferUser(ctx, current.SubjectID); err != nil {
		return nil, ErrUnknownCredential
	}
	if current.Status == credentialStatusInvalid {
		if status == credentialStatusInvalid {
			return current, nil
		}
		return nil, ErrCredentialRevoked
	}
	now := time.Now()
	changed, err := s.statuses.setStatus(ctx, id, status, now)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrIssuance, err)
	}
	if !changed {
		// The credential was revoked since it was read: revocation stays final, as checked above.
		if status == credentialStatusInvalid {
			current.Status = credentialStatusInvalid
			return current, nil
		}
		return nil, ErrCredentialRevoked
	}
	s.statusTokens.Delete(statusTokenCacheKey(ctx, current.ListID))
	s.statusTokens.Delete(statusTokenCacheKey(ctx, current.ListID) + cwtCacheSuffix)
	s.publishStatusChange(ctx, current, status)
	current.Status = status
	current.UpdatedAt = now
	return current, nil
}

// publishStatusChange records the audit event of a status change.
func (s *openid4vciService) publishStatusChange(ctx context.Context, c *IssuedCredentialStatus, status string) {
	if s.bus == nil {
		return
	}
	payload := audit.NewPayload(ctx, audit.Ref{Type: audit.TargetTypeIssuedCredential, ID: c.ID},
		audit.ActionUpdate, audit.OutcomeSucceeded).
		WithSubject(audit.Ref{Type: audit.TargetTypeUser, ID: c.SubjectID}).
		WithDetails(map[string]string{
			audit.DetailCredentialConfigurationIDs: c.Configuration,
			audit.DetailCredentialStatus:           status,
		})
	eventbus.TryPublish(ctx, s.bus, eventbus.NewEvent(ctx, audit.EventIssuedCredentialStatusUpdate).With(payload))
}
