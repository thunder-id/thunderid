// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package totp

import "time"

// EnrollmentStartRequest names the user who enrolls an authenticator app.
type EnrollmentStartRequest struct {
	EntityID string
}

// EnrollmentStartData is what the user needs to add the secret to an authenticator app.
type EnrollmentStartData struct {
	// URI is the otpauth URI the enrollment QR code shows.
	URI string
	// Secret is the secret, base32 encoded as the URI carries it, for a user to add without scanning the QR code.
	Secret string
	// SessionToken identifies the pending enrollment when it is finished.
	SessionToken string
	// ExpiresIn is how many seconds the pending enrollment can be finished for.
	ExpiresIn int64
}

// EnrollmentResumeRequest names a pending enrollment whose QR data is shown again, and the user who started it.
type EnrollmentResumeRequest struct {
	EntityID     string
	SessionToken string
}

// EnrollmentFinishRequest confirms a pending enrollment with the first code the authenticator app shows.
type EnrollmentFinishRequest struct {
	EntityID     string
	SessionToken string
	Code         string
}

// AuthenticationStartRequest names the user an authenticator app sign-in starts for.
type AuthenticationStartRequest struct {
	EntityID string
}

// AuthenticationStartData is what the code prompt of a user with an app shows.
type AuthenticationStartData struct {
	// Issuer is the issuer the app was enrolled with, which names the entry in the user's authenticator app.
	Issuer string
}

// AuthenticationRequest is a code to check for a user already identified by an earlier factor.
type AuthenticationRequest struct {
	EntityID string
	Code     string
}

// Enrollment reports whether a user has an authenticator app enrolled, and since when.
type Enrollment struct {
	Enrolled bool
	// EnrolledAt is the time of enrollment, zero when no app is enrolled.
	EnrolledAt time.Time
	// Issuer is the issuer the app was enrolled with, which names the entry in the user's authenticator app.
	// Empty when no app is enrolled.
	Issuer string
}

// pendingEnrollment is an enrollment kept in the runtime store until the user confirms it.
type pendingEnrollment struct {
	EntityID        string `json:"entityId"`
	EncryptedSecret []byte `json:"encryptedSecret"`
	Attempts        int    `json:"attempts"`
	// StartedAt is when the enrollment started, so a credential change after it, such as a removal, ends the
	// enrollment.
	StartedAt time.Time `json:"startedAt"`
	// ExpiresAt is when the enrollment ends, so it lasts the whole configured lifetime and a resumed enrollment
	// can report the time left.
	ExpiresAt time.Time `json:"expiresAt"`
	// Issuer is the issuer resolved when the enrollment started, so a resumed QR code and the stored credential
	// name the entry the user scanned even if the configuration changes in between.
	Issuer string `json:"issuer"`
}

// storedSecret is the value of a user's totp credential entry. Only the secret is encrypted, so enrollment
// status is read without decrypting.
type storedSecret struct {
	EncryptedSecret []byte    `json:"secret"`
	Algorithm       string    `json:"algorithm"`
	Digits          int       `json:"digits"`
	Period          int       `json:"period"`
	EnrolledAt      time.Time `json:"enrolledAt"`
	// Issuer is the issuer the app was enrolled with, kept so the code prompt names the entry the user has,
	// which a later issuer change does not rename.
	Issuer string `json:"issuer"`
}
