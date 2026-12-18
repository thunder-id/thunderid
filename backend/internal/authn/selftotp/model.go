// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package selftotp

// TOTPEnrollmentResponse reports whether the user has an authenticator app set up, and since when.
type TOTPEnrollmentResponse struct {
	Enrolled bool `json:"enrolled"`
	// EnrolledAt is the RFC 3339 time the app was set up, absent when none is.
	EnrolledAt string `json:"enrolledAt,omitempty"`
}

// TOTPEnrollmentStartResponse is what the user needs to add an authenticator app and finish setting it up.
type TOTPEnrollmentStartResponse struct {
	// OTPAuthURI is the otpauth URI, shown as a QR code.
	OTPAuthURI string `json:"otpauthUri"`
	// ManualEntryKey is the secret as a key the user types in by hand.
	ManualEntryKey string `json:"manualEntryKey"`
	// SessionToken identifies the setup when it is finished.
	SessionToken string `json:"sessionToken"`
	// ExpiresIn is how many seconds the setup can be finished for.
	ExpiresIn int64 `json:"expiresIn"`
}

// TOTPEnrollmentFinishRequest confirms an authenticator app setup with the first code the app shows.
type TOTPEnrollmentFinishRequest struct {
	// SessionToken identifies the setup, as the start of the setup returned it.
	SessionToken string `json:"sessionToken"`
	// Code is the code the authenticator app shows.
	Code string `json:"code"`
}
