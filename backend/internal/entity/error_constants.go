// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package entity

import "errors"

// Error variables for entity operations.
var (
	// ErrEntityNotFound is returned when the entity is not found in the system.
	ErrEntityNotFound = errors.New("entity not found")

	// ErrAuthenticationFailed is returned when entity credential verification fails.
	ErrAuthenticationFailed = errors.New("authentication failed")

	// ErrSchemaValidationFailed is returned when entity attributes fail schema validation.
	ErrSchemaValidationFailed = errors.New("schema validation failed")

	// ErrAttributeConflict is returned when entity attributes conflict with an existing entity.
	ErrAttributeConflict = errors.New("attribute conflict")

	// ErrInvalidCredential is returned when a credential value is invalid.
	ErrInvalidCredential = errors.New("invalid credential")

	// ErrAmbiguousEntity is returned when multiple entities match the provided filters.
	ErrAmbiguousEntity = errors.New("ambiguous entity")

	// ErrIndexedValueLimitExceeded is returned when an indexed attribute has more values than an
	// entity may index under one name.
	ErrIndexedValueLimitExceeded = errors.New("indexed value limit exceeded")

	// ErrBadAttributesInRequest is returned when the attributes in the request are invalid.
	ErrBadAttributesInRequest = errors.New("failed to marshal attributes")

	// errRevocationFailed is returned when revoking what was issued before a change failed. The change is
	// not made.
	errRevocationFailed = errors.New("revocation before the change failed")

	// ErrRevocationIncomplete is returned when a change is stored, but revoking what was issued while it was
	// being made failed.
	ErrRevocationIncomplete = errors.New("revocation after the change failed")

	// ErrEntitySuspended is returned when a change is refused because the entity is suspended.
	ErrEntitySuspended = errors.New("entity suspended")

	// ErrEntityExpired is returned when a change is refused because the entity's lifespan has ended.
	ErrEntityExpired = errors.New("entity lifespan ended")

	// ErrTOTPAlreadyEnrolled is returned when the entity already has an authenticator app enrolled.
	ErrTOTPAlreadyEnrolled = errors.New("authenticator app already enrolled")

	// ErrInvalidTOTPCode is returned when the code does not match the pending authenticator app enrollment,
	// which has attempts left.
	ErrInvalidTOTPCode = errors.New("invalid authenticator app code")

	// ErrTOTPEnrollmentEnded is returned when the entity has no pending authenticator app enrollment: none was
	// started, or it expired, was ended by a removal, or ran out of attempts.
	ErrTOTPEnrollmentEnded = errors.New("authenticator app enrollment ended")

	// errInvalidAuthenticationMethod is returned when a lock write names a method outside the registry.
	errInvalidAuthenticationMethod = errors.New("invalid authentication method")

	// errSharedEntityFilterUnsupported is returned when filters are given for a page that lists
	// entities shared into an organization unit, which filters cannot narrow yet.
	errSharedEntityFilterUnsupported = errors.New("filters cannot narrow shared entities")

	// errResultLimitExceededInCompositeMode is returned when the result limit is exceeded in composite mode.
	errResultLimitExceededInCompositeMode = errors.New("result limit exceeded in composite mode")
)
