// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package verifier

import "errors"

var (
	// ErrInvalidRegistration is returned when a verifier is registered with an empty format or a nil verifier.
	ErrInvalidRegistration = errors.New("invalid vc verifier registration")
	// ErrVerifierNotFound is returned when no verifier is registered for the format.
	ErrVerifierNotFound = errors.New("no vc verifier registered for format")
	// ErrInvalidCredential is returned when a credential fails parsing or cryptographic verification.
	ErrInvalidCredential = errors.New("vc verifier: invalid credential")
	// ErrUnexpectedCredentialType is returned when the credential type does not match the expected type.
	ErrUnexpectedCredentialType = errors.New("vc verifier: unexpected credential type")
	// ErrUnrequestedClaim is returned when a credential discloses a claim the credential query did not request.
	ErrUnrequestedClaim = errors.New("vc verifier: disclosed claim was not requested")
	// ErrUnexpectedClaimValue is returned when a claim's value is not one of the values the credential query allows.
	ErrUnexpectedClaimValue = errors.New("vc verifier: claim value not allowed")
	// ErrMissingSubjectClaim is returned when the credential lacks the configured subject claim.
	ErrMissingSubjectClaim = errors.New("vc verifier: credential missing subject claim")
)
