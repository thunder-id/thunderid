// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vp

import (
	"errors"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// Client-facing API errors for the OpenID4VP verifier endpoints.
var (
	// ErrorInvalidRequest indicates a malformed or incomplete endpoint request.
	ErrorInvalidRequest = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "EUDI-1001",
		Error: tidcommon.I18nMessage{
			Key:          "error.eudi.invalid_request",
			DefaultValue: "Invalid request",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.eudi.invalid_request_description",
			DefaultValue: "The request is missing required parameters or is malformed",
		},
	}

	// ErrorUnknownState indicates the state value is unknown or has expired.
	ErrorUnknownState = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "EUDI-1002",
		Error: tidcommon.I18nMessage{
			Key:          "error.eudi.unknown_state",
			DefaultValue: "Unknown or expired request",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.eudi.unknown_state_description",
			DefaultValue: "No active request was found for the supplied state value",
		},
	}

	// ErrorVerificationFailed indicates the presentation failed verification.
	ErrorVerificationFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "EUDI-1003",
		Error: tidcommon.I18nMessage{
			Key:          "error.eudi.verification_failed",
			DefaultValue: "Presentation verification failed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.eudi.verification_failed_description",
			DefaultValue: "The presented credential could not be verified",
		},
	}

	// ErrorUnknownDefinition indicates the requested presentation_definition_id is not registered.
	ErrorUnknownDefinition = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "EUDI-1004",
		Error: tidcommon.I18nMessage{
			Key:          "error.eudi.unknown_definition",
			DefaultValue: "Unknown presentation definition",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.eudi.unknown_definition_description",
			DefaultValue: "No presentation definition is registered for the supplied id",
		},
	}

	// ErrorNoHolderIdentifier indicates the presentation carries nothing that identifies the holder, so
	// no user can be resolved or provisioned for it.
	ErrorNoHolderIdentifier = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "EUDI-1005",
		Error: tidcommon.I18nMessage{
			Key:          "error.eudi.no_holder_identifier",
			DefaultValue: "Holder not identifiable",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.eudi.no_holder_identifier_description",
			DefaultValue: "The credential does not carry a stable identifier for the holder",
		},
	}

	// ErrorUntrustedHolderIssuer indicates the credential's issuer was not verified, so its subject cannot
	// identify a user at sign-in.
	ErrorUntrustedHolderIssuer = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "EUDI-1006",
		Error: tidcommon.I18nMessage{
			Key:          "error.eudi.untrusted_holder_issuer",
			DefaultValue: "Credential issuer not trusted for sign-in",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.eudi.untrusted_holder_issuer_description",
			DefaultValue: "No single issuer connection matches the credential chain, issuer and signing certificate",
		},
	}

	// ErrorDefinitionNotForSignIn indicates the issuers of the presentation definition share no single subject
	// claim that it requires, so it verifies presentations but cannot sign users in.
	ErrorDefinitionNotForSignIn = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "EUDI-1007",
		Error: tidcommon.I18nMessage{
			Key:          "error.eudi.definition_not_for_sign_in",
			DefaultValue: "Presentation definition not set up for sign-in",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.eudi.definition_not_for_sign_in_description",
			DefaultValue: "Every issuer connection must share one subject claim, and it must be a mandatory claim",
		},
	}

	// ErrorDefinitionWithoutTrustedIssuers indicates the presentation definition trusts no issuer
	// certificate, so every presentation would fail verification.
	ErrorDefinitionWithoutTrustedIssuers = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "EUDI-1008",
		Error: tidcommon.I18nMessage{
			Key:          "error.eudi.definition_without_trusted_issuers",
			DefaultValue: "Presentation definition trusts no issuer",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.eudi.definition_without_trusted_issuers_description",
			DefaultValue: "Point the presentation definition at credential issuer connections its " +
				"organization unit can use",
		},
	}
)

// Sentinel errors returned by the verifier. HTTP-facing service errors live in error_constants.go.
var (
	ErrUntrustedIssuer                 = errors.New("openid4vp: untrusted credential issuer")
	ErrUnexpectedVCT                   = errors.New("openid4vp: unexpected credential type (vct)")
	ErrUnrequestedClaim                = errors.New("openid4vp: disclosed claim was not requested")
	ErrMissingMandatoryClaim           = errors.New("openid4vp: mandatory claim missing")
	ErrInvalidSubjectClaim             = errors.New("openid4vp: subject claim missing or not a string")
	ErrClaimValueNotAllowed            = errors.New("openid4vp: disclosed claim value not in the allowed set")
	ErrInvalidPresentation             = errors.New("openid4vp: invalid presentation")
	ErrInvalidResponse                 = errors.New("openid4vp: invalid authorization response")
	ErrPolicy                          = errors.New("openid4vp: invalid verification policy")
	ErrUnknownDefinition               = errors.New("openid4vp: unknown presentation definition")
	ErrDefinitionWithoutTrustedIssuers = errors.New("openid4vp: definition has unresolved trusted issuers")
	ErrUnknownState                    = errors.New("openid4vp: unknown or expired request state")
	ErrStateMismatch                   = errors.New("openid4vp: response state mismatch")
)

// toServiceError maps an internal verifier error to a client-facing service error.
func toServiceError(err error) *tidcommon.ServiceError {
	switch {
	case errors.Is(err, ErrUnknownState):
		return &ErrorUnknownState
	case errors.Is(err, ErrUnknownDefinition):
		return &ErrorUnknownDefinition
	case errors.Is(err, ErrDefinitionWithoutTrustedIssuers):
		return &ErrorDefinitionWithoutTrustedIssuers
	case errors.Is(err, ErrPolicy):
		return &tidcommon.InternalServerError
	case errors.Is(err, ErrInvalidResponse),
		errors.Is(err, ErrInvalidPresentation),
		errors.Is(err, ErrStateMismatch),
		errors.Is(err, ErrUntrustedIssuer),
		errors.Is(err, ErrUnexpectedVCT),
		errors.Is(err, ErrUnrequestedClaim),
		errors.Is(err, ErrMissingMandatoryClaim),
		errors.Is(err, ErrInvalidSubjectClaim),
		errors.Is(err, ErrClaimValueNotAllowed):
		return &ErrorVerificationFailed
	default:
		return &tidcommon.InternalServerError
	}
}
