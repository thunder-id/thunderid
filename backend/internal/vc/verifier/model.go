// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package verifier

import "time"

// Config holds the settings of the built-in VC verifiers that do not change between verifications.
type Config struct {
	// Leeway is the clock skew tolerance for credential validity and key binding validation.
	Leeway time.Duration
	// KeyBindingMaxAge rejects key binding proofs older than this; 0 disables the check.
	KeyBindingMaxAge time.Duration
	// RequireExpClaim fails verification when the credential has no exp claim.
	RequireExpClaim bool
}
