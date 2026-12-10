// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package totp

// Code parameters. They are fixed, since several authenticator apps ignore other values and would show
// codes the server rejects.
const (
	// codeDigits is the number of digits in a code.
	codeDigits = 6
	// codeModulus is 10 to the power of codeDigits, the range a truncated value is reduced to.
	codeModulus = 1_000_000
	// periodSeconds is the length of one time step.
	periodSeconds = 30
	// acceptedPastSteps is how many steps before the current one a code may come from, to allow for
	// the time the user takes to type it (RFC 6238 section 5.2).
	acceptedPastSteps = 1
	// secretLength is the secret size in bytes, 160 bits as RFC 4226 recommends.
	secretLength = 20
	// uriAlgorithm is the algorithm name written in the otpauth URI.
	uriAlgorithm = "SHA1"
)

// entityEnrollmentKeyPrefix starts the runtime store key of an enrollment kept under its entity rather than a
// session token. A session token is hex, so it never contains the colon.
const entityEnrollmentKeyPrefix = "entity:"

// Enrollment and verification limits. They are fixed.
const (
	// timeStepWriteAttempts is how many times recording a time step is tried when another request recorded one
	// in between.
	timeStepWriteAttempts = 2
)

// Dynamic truncation masks (RFC 4226 section 5.3).
const (
	// truncationOffsetMask selects the offset from the low four bits of the last HMAC byte.
	truncationOffsetMask = 0x0f
	// truncationValueMask clears the sign bit of the four bytes read at the offset.
	truncationValueMask = 0x7fffffff
)
