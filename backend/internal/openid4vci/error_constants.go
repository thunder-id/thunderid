// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vci

import (
	"context"
	"errors"
	"net/http"

	"github.com/thunder-id/thunderid/internal/system/log"
)

// OpenID4VCI Credential Error Response codes (OpenID4VCI 1.0 §8.3.1) plus the
// OAuth 2.0 codes the issuer endpoints reuse.
const (
	errCodeInvalidCredentialRequest  = "invalid_credential_request" //nolint:gosec
	errCodeUnsupportedCredentialType = "unsupported_credential_type"
	errCodeInvalidProof              = "invalid_proof"
	errCodeInvalidNonce              = "invalid_nonce"
	errCodeInvalidToken              = "invalid_token"
	errCodeInvalidDPoPProof          = "invalid_dpop_proof"
	errCodeUseDPoPNonce              = "use_dpop_nonce"
	errCodeServerError               = "server_error"
	errCodeInvalidEncryption         = "invalid_encryption_parameters"
	errCodeInvalidRequest            = "invalid_request"
)

// oid4vciError is the error body a VCI endpoint returns, plus its HTTP status.
// CNonce and CNonceExpiresIn are set on invalid_proof/invalid_nonce responses so
// the wallet can retry with a fresh holder proof (OID4VCI 1.0 §7.2).
type oid4vciError struct {
	Status          int    `json:"-"`
	Code            string `json:"error"`
	Description     string `json:"error_description,omitempty"`
	CNonce          string `json:"c_nonce,omitempty"`
	CNonceExpiresIn int64  `json:"c_nonce_expires_in,omitempty"`
	// DPoPNonce is sent as the DPoP-Nonce header of a use_dpop_nonce error (RFC 9449 section 9).
	DPoPNonce string `json:"-"`
}

// toOID4VCIError maps an internal issuer error to its OpenID4VCI error response.
func toOID4VCIError(err error) oid4vciError {
	switch {
	case errors.Is(err, ErrInvalidToken), errors.Is(err, ErrUserNotFound):
		return oid4vciError{Status: http.StatusUnauthorized, Code: errCodeInvalidToken,
			Description: "The access token is missing, invalid, or not authorized for the requested credential"}
	case errors.Is(err, ErrInvalidDPoP):
		return oid4vciError{Status: http.StatusUnauthorized, Code: errCodeInvalidDPoPProof,
			Description: "The DPoP proof is missing or does not match the access token"}
	case errors.Is(err, ErrUseDPoPNonce):
		return oid4vciError{Status: http.StatusUnauthorized, Code: errCodeUseDPoPNonce,
			Description: "The DPoP proof must carry the nonce of the DPoP-Nonce header"}
	case errors.Is(err, ErrInvalidNonce):
		return oid4vciError{Status: http.StatusBadRequest, Code: errCodeInvalidNonce,
			Description: "The proof carries an unknown or expired c_nonce"}
	case errors.Is(err, ErrInvalidProof):
		return oid4vciError{Status: http.StatusBadRequest, Code: errCodeInvalidProof,
			Description: "The holder proof of possession is missing or invalid"}
	case errors.Is(err, ErrUnsupportedCredential):
		return oid4vciError{Status: http.StatusBadRequest, Code: errCodeUnsupportedCredentialType,
			Description: "No credential configuration is available for the request"}
	case errors.Is(err, ErrInvalidEncryptionParameters):
		return oid4vciError{Status: http.StatusBadRequest, Code: errCodeInvalidEncryption,
			Description: "The encryption parameters of the request are invalid or missing"}
	case errors.Is(err, ErrInvalidRequest):
		return oid4vciError{Status: http.StatusBadRequest, Code: errCodeInvalidCredentialRequest,
			Description: "The request is missing required parameters or is malformed"}
	default:
		return oid4vciError{Status: http.StatusInternalServerError, Code: errCodeServerError,
			Description: "The request could not be processed"}
	}
}

// toPreAuthorizedOfferError maps a pre-authorized offer creation error to its response. The caller is an
// issuer backend, so a malformed request or unknown user is its mistake, not an invalid access token as on
// the credential endpoint.
func toPreAuthorizedOfferError(ctx context.Context, err error) oid4vciError {
	switch {
	case errors.Is(err, ErrUnknownOfferUser):
		return oid4vciError{Status: http.StatusBadRequest, Code: errCodeInvalidRequest,
			Description: "The user does not exist or the caller may not issue credentials to them"}
	case errors.Is(err, ErrInvalidRequest):
		return oid4vciError{Status: http.StatusBadRequest, Code: errCodeInvalidRequest, Description: err.Error()}
	case errors.Is(err, ErrUnsupportedCredential):
		return toOID4VCIError(err)
	default:
		log.GetLogger().Error(ctx, "Failed to create a pre-authorized credential offer", log.Error(err))
		return toOID4VCIError(err)
	}
}
