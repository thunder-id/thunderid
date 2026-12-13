// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vp

import (
	"errors"

	"github.com/thunder-id/thunderid/internal/vc/truststore"
	"github.com/thunder-id/thunderid/internal/vc/verifier"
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

<<<<<<< HEAD:backend/internal/authn/openid4vp/error_constants.go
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
			DefaultValue: "Sign-in requires a credential whose issuer matches its certificate",
		},
	}

	// ErrorDefinitionNotForSignIn indicates the presentation definition names no subject claim, so it verifies
	// presentations but cannot sign users in.
	ErrorDefinitionNotForSignIn = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "EUDI-1007",
		Error: tidcommon.I18nMessage{
			Key:          "error.eudi.definition_not_for_sign_in",
			DefaultValue: "Presentation definition not set up for sign-in",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.eudi.definition_not_for_sign_in_description",
			DefaultValue: "Set a subject claim on the presentation definition to sign users in with it",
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
			Key:          "error.eudi.definition_without_trusted_issuers_description",
			DefaultValue: "Add a trusted issuer certificate to the presentation definition",
=======
	// ErrorInvalidResponseCode indicates the response_code is unknown, expired, or already used.
	ErrorInvalidResponseCode = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "EUDI-1005",
		Error: tidcommon.I18nMessage{
			Key:          "error.eudi.invalid_response_code",
			DefaultValue: "Invalid response code",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.eudi.invalid_response_code_description",
			DefaultValue: "The response code is unknown, expired, or already used",
		},
	}

	// ErrorInvalidUserCode indicates a wrong user code; the user can try again.
	ErrorInvalidUserCode = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "EUDI-1006",
		Error: tidcommon.I18nMessage{
			Key:          "error.eudi.invalid_user_code",
			DefaultValue: "Invalid user code",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.eudi.invalid_user_code_description",
			DefaultValue: "The user code does not match the code shown on the wallet device",
		},
	}

	// ErrorUserCodeRejected indicates the user code expired or its attempts were exhausted, and the request failed.
	ErrorUserCodeRejected = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "EUDI-1007",
		Error: tidcommon.I18nMessage{
			Key:          "error.eudi.user_code_rejected",
			DefaultValue: "User code rejected",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.eudi.user_code_rejected_description",
			DefaultValue: "The user code expired or too many wrong codes were entered",
>>>>>>> 349806008 (Fixes #5734):backend/internal/oauth/oauth2/openid4vp/error_constants.go
		},
	}
)

// Sentinel errors returned by the verifier. HTTP-facing service errors live in error_constants.go.
var (
<<<<<<< HEAD:backend/internal/authn/openid4vp/error_constants.go
	ErrUntrustedIssuer       = errors.New("openid4vp: untrusted credential issuer")
	ErrUnexpectedVCT         = errors.New("openid4vp: unexpected credential type (vct)")
	ErrUnrequestedClaim      = errors.New("openid4vp: disclosed claim was not requested")
	ErrMissingMandatoryClaim = errors.New("openid4vp: mandatory claim missing")
	ErrInvalidSubjectClaim   = errors.New("openid4vp: subject claim missing or not a string")
	ErrClaimValueNotAllowed  = errors.New("openid4vp: disclosed claim value not in the allowed set")
	ErrInvalidPresentation   = errors.New("openid4vp: invalid presentation")
=======
	ErrMissingMandatoryClaim = errors.New("openid4vp: requested claims missing")
>>>>>>> 349806008 (Fixes #5734):backend/internal/oauth/oauth2/openid4vp/error_constants.go
	ErrInvalidResponse       = errors.New("openid4vp: invalid authorization response")
	ErrPolicy                = errors.New("openid4vp: invalid verification policy")
	ErrUnknownDefinition     = errors.New("openid4vp: unknown presentation definition")
	ErrUnknownState          = errors.New("openid4vp: unknown or expired request state")
	ErrStateMismatch         = errors.New("openid4vp: response state mismatch")
)

// toServiceError maps an internal verifier error to a client-facing service error.
func toServiceError(err error) *tidcommon.ServiceError {
	switch {
	case errors.Is(err, ErrUnknownState):
		return &ErrorUnknownState
	case errors.Is(err, ErrUnknownDefinition):
		return &ErrorUnknownDefinition
	case errors.Is(err, ErrPolicy):
		return &tidcommon.InternalServerError
	case errors.Is(err, ErrInvalidResponse),
		errors.Is(err, ErrStateMismatch),
<<<<<<< HEAD:backend/internal/authn/openid4vp/error_constants.go
		errors.Is(err, ErrUntrustedIssuer),
		errors.Is(err, ErrUnexpectedVCT),
		errors.Is(err, ErrUnrequestedClaim),
		errors.Is(err, ErrMissingMandatoryClaim),
		errors.Is(err, ErrInvalidSubjectClaim),
		errors.Is(err, ErrClaimValueNotAllowed):
=======
		errors.Is(err, truststore.ErrUntrustedIssuer),
		errors.Is(err, verifier.ErrInvalidCredential),
		errors.Is(err, verifier.ErrUnexpectedCredentialType),
		errors.Is(err, verifier.ErrUnrequestedClaim),
		errors.Is(err, verifier.ErrMissingSubjectClaim),
		errors.Is(err, ErrMissingMandatoryClaim):
>>>>>>> 349806008 (Fixes #5734):backend/internal/oauth/oauth2/openid4vp/error_constants.go
		return &ErrorVerificationFailed
	default:
		return &tidcommon.InternalServerError
	}
}
