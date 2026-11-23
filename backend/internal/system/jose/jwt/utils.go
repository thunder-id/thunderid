// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package jwt

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ValidateTimeClaims validates the exp and nbf claims of a decoded JWT payload against now,
// tolerating leeway of clock skew. exp is required, nbf is checked when present, and both
// must be numbers.
func ValidateTimeClaims(payload map[string]interface{}, now time.Time, leeway time.Duration) error {
	expRaw, ok := payload["exp"]
	if !ok {
		return fmt.Errorf("%w: missing exp", errInvalidClaim)
	}
	exp, isNumber := expRaw.(float64)
	if !isNumber {
		return fmt.Errorf("%w: exp is not a number", errInvalidClaim)
	}
	if !now.Before(time.Unix(int64(exp), 0).Add(leeway)) {
		return errClaimExpired
	}

	// Validate nbf only when present. Many OIDC providers omit this claim.
	if nbfRaw, ok := payload["nbf"]; ok {
		nbf, isNumber := nbfRaw.(float64)
		if !isNumber {
			return fmt.Errorf("%w: nbf is not a number", errInvalidClaim)
		}
		if now.Before(time.Unix(int64(nbf), 0).Add(-leeway)) {
			return errClaimNotYetValid
		}
	}
	return nil
}

// DecodeJWT decodes a JWT string and returns its header and payload as maps.
func DecodeJWT(token string) (map[string]interface{}, map[string]interface{}, error) {
	header, err := DecodeJWTHeader(token)
	if err != nil {
		return nil, nil, err
	}

	payload, err := DecodeJWTPayload(token)
	if err != nil {
		return nil, nil, err
	}

	return header, payload, nil
}

// DecodeJWTPayload decodes the payload of a JWT token and returns it as a map.
func DecodeJWTPayload(jwtToken string) (map[string]interface{}, error) {
	payload, err := decodePayload(jwtToken)
	if err != nil {
		return nil, err
	}

	var claims map[string]interface{}
	if err = json.Unmarshal(payload, &claims); err != nil {
		return nil, fmt.Errorf("failed to unmarshal JWT claims: %w", err)
	}

	return claims, nil
}

// DecodeJWTClaim returns a claim of a JWT payload as raw JSON, preserving number precision.
func DecodeJWTClaim(jwtToken, name string) (json.RawMessage, bool, error) {
	payload, err := decodePayload(jwtToken)
	if err != nil {
		return nil, false, err
	}

	var claims map[string]json.RawMessage
	if err = json.Unmarshal(payload, &claims); err != nil {
		return nil, false, fmt.Errorf("failed to unmarshal JWT claims: %w", err)
	}

	claim, ok := claims[name]
	return claim, ok, nil
}

// DecodeJWTHeader decodes the header of a JWT token and returns it as a map.
func DecodeJWTHeader(jwtToken string) (map[string]interface{}, error) {
	parts := strings.Split(jwtToken, ".")
	if len(parts) != 3 {
		return nil, errors.New("invalid JWT format")
	}

	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, fmt.Errorf("failed to decode JWT header: %w", err)
	}

	var header map[string]interface{}
	if err = json.Unmarshal(headerBytes, &header); err != nil {
		return nil, fmt.Errorf("failed to unmarshal JWT header: %w", err)
	}

	return header, nil
}

// IsAccessTokenType reports whether a typ header names an access token. RFC 9068 Section 4 requires
// both the compact and the media-type spelling to be accepted, compared case-insensitively.
func IsAccessTokenType(typ string) bool {
	return strings.EqualFold(typ, TokenTypeAccessToken) || strings.EqualFold(typ, TokenTypeAccessTokenWithPrefix)
}

// IsRefreshTokenType reports whether a typ header names a refresh token.
func IsRefreshTokenType(typ string) bool {
	return strings.EqualFold(typ, TokenTypeRefreshToken)
}

// IsLegacyRefreshTokenType reports whether a typ header is the generic type that refresh tokens
// minted before rt+jwt carry. Such a token is a refresh token only if it also has access_token_sub.
//
// TODO: Remove this and its callers on the next major version, once no pre-rt+jwt refresh token
// can still be valid; refresh tokens will then be identified by their typ header alone.
func IsLegacyRefreshTokenType(typ string) bool {
	return strings.EqualFold(typ, TokenTypeJWT)
}

// decodePayload returns the decoded payload of a compact JWT.
func decodePayload(jwtToken string) ([]byte, error) {
	parts := strings.Split(jwtToken, ".")
	if len(parts) != 3 {
		return nil, errors.New("invalid JWT format")
	}

	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, fmt.Errorf("failed to decode JWT payload: %w", err)
	}
	return payload, nil
}
