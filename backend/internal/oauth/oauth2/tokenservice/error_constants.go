// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package tokenservice

import (
	"errors"
	"fmt"

	"github.com/thunder-id/thunderid/internal/oauth/oauth2/utils"
)

// Reasons a token failed validation, discriminated by callers with errors.Is to pick a specific error_description.
var (
	// ErrTokenExpired indicates the token's exp claim is in the past. The token builder also returns it when the
	// access token a token is exchanged from leaves no whole second.
	ErrTokenExpired = errors.New("token has expired")

	// ErrIssuerNotTrusted indicates the token's iss claim resolves to neither this server nor an
	// identity provider registered as a trusted issuer for the grant being used.
	ErrIssuerNotTrusted = errors.New("token issuer is not trusted")

	// ErrAudienceNotAccepted indicates the token's aud claim names none of the audiences the grant
	// accepts, such as this server's issuer or an identity provider's trusted token audience.
	ErrAudienceNotAccepted = errors.New("token audience is not accepted")

	// ErrAssertionReplayed indicates the assertion's jti has already been recorded in the replay cache.
	// Aliased to the shared sentinel so that every redemption path — this one and the authorization
	// callback — reports replay as the same error value.
	ErrAssertionReplayed = utils.ErrAssertionReplayed

	// ErrAuthorizationMappingUnavailable indicates authorization mapping resolution failed because a
	// dependency (the role, group, or resource service) was unavailable, rather than because the
	// token's issuer is untrusted. Callers must map this to server_error, not to an issuer-trust or
	// request-validation failure.
	ErrAuthorizationMappingUnavailable = errors.New("authorization mapping resolution unavailable")
)

// ErrIssuanceRefused indicates the token builder refused issuance because an entity the token is
// issued to or for may not be issued tokens now: the identity governance authority does not admit it,
// or its lifespan has ended. Grant handlers map it to invalid_grant.
var ErrIssuanceRefused = errors.New("an entity involved in the token may not be issued tokens")

// ErrSessionEnded refuses issuance because the session the token is issued under has ended. It wraps
// ErrIssuanceRefused, so a grant handler that doesn't single it out answers invalid_grant.
var ErrSessionEnded = fmt.Errorf("%w: its session has ended", ErrIssuanceRefused)
