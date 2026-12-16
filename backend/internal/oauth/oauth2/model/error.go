// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package model

// ErrorResponse represents the OAuth2 error response.
type ErrorResponse struct {
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description,omitempty"`
	ErrorURI         string `json:"error_uri,omitempty"`
	// DPoPNonce is the nonce the client puts in its next DPoP proof, sent as the DPoP-Nonce header of a
	// use_dpop_nonce error (RFC 9449 section 8).
	DPoPNonce string `json:"-"`
}
