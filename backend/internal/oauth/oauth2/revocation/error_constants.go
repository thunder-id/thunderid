// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package revocation

import (
	"errors"
	"fmt"
)

// ErrTokenRevoked indicates the presented token is on a deny list, by its JTI or by a criterion it carries.
var ErrTokenRevoked = errors.New("token has been revoked")

// ErrTokenIDRevoked indicates the presented token's own JTI is on the deny list; it matches ErrTokenRevoked.
var ErrTokenIDRevoked = fmt.Errorf("%w by its jti", ErrTokenRevoked)

// ErrRefreshTokenAlreadyConsumed indicates another refresh request already claimed this token's JTI
// during rotation. The losing request must be rejected and trigger token-family replay revocation.
var ErrRefreshTokenAlreadyConsumed = errors.New("refresh token was already consumed by another rotation")

// ErrEnforcementUnavailable indicates the deny list could not be consulted (runtime persistent DB
// unavailable or the circuit is open). Under the fail-closed policy callers MUST reject the token.
var ErrEnforcementUnavailable = errors.New("token revocation enforcement is unavailable")
