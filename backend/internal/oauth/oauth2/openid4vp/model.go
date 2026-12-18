// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package openid4vp implements an OpenID4VP verifier and the authentication service for authentication via OpenID4VP.
package openid4vp

import (
	"crypto/ecdsa"
	"encoding/json"
	"time"

	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// VerifiedPresentation is the result of a successful presentation verification.
type VerifiedPresentation struct {
	Format               string
	Issuer               string
	Type                 []string
	Subject              string
	Claims               map[string]interface{}
	KeyBindingThumbprint string
}

// InitiateRequest is the input for starting a presentation request.
type InitiateRequest struct {
	VerifierID string
	// RequireUserCodeConfirmation makes a successful wallet response end in StatusVerified.
	RequireUserCodeConfirmation bool
	// Client is the application shown to the wallet user; it is empty when no application is involved.
	Client RequestingClient
}

// RequestingClient describes the application that started the flow, for display in the wallet.
type RequestingClient struct {
	Name    string
	LogoURI string
}

// requestConfig is the static (config-driven) part of the OpenID4VP request.
type requestConfig struct {
	ClientID     string
	ClientName   string
	LogoURI      string
	ResponseURI  string
	ResponseMode providers.ResponseMode
	Audience     string
	Validity     time.Duration
	DCQL         providers.DCQLQuery
	// VPFormatParams is the vp_formats_supported entry of the requested credential format.
	VPFormatParams    map[string]interface{}
	ResponseEncValues []string
	// VerifierInfo is passed through opaquely; obtaining it is part of RP onboarding.
	VerifierInfo []interface{}
}

// requestParams is the per-request dynamic input to the request object builder.
type requestParams struct {
	Nonce        string
	State        string
	EphemeralKey *ecdsa.PublicKey
	IssuedAt     time.Time
	// WalletNonce is echoed as the wallet_nonce claim when the wallet supplied one (request_uri_method=post).
	WalletNonce string
}

// walletResponse is the authorization response the wallet posted to the response URI. Response is
// set for direct_post.jwt and VPToken for direct_post.
type walletResponse struct {
	// Response is the JWE encrypted authorization response.
	Response string
	// VPToken is the JSON encoded vp_token form parameter.
	VPToken string
}

// authorizationResponse is the authorization response body returned by the wallet.
type authorizationResponse struct {
	State string
	// Presentations maps each credential query id to its presentations, each a JSON string or object.
	Presentations map[string][]json.RawMessage
}

// Initiation is what the client needs to render the QR / deep link.
type Initiation struct {
	State      string
	ClientID   string
	RequestURI string
	// WalletURI is the pre-computed openid4vp:// deep link for the wallet.
	WalletURI string
	// ExpiresAt is when the request state expires.
	ExpiresAt time.Time
	// Binding is a secret for the browser that started the request, set only when user code
	// confirmation is required. Presenting it with the response_code proves a same-device return.
	Binding string
}

// ResponseCodeExchange is the outcome of exchanging the response_code from the wallet redirect.
type ResponseCodeExchange struct {
	// Completed is true when the exchange came from the browser that started the request, so no
	// user code is needed.
	Completed bool
	// UserCode is the code to show on the wallet device, for the user to enter in the browser
	// that started the request.
	UserCode string
	// ExpiresIn is the number of seconds the user code stays valid.
	ExpiresIn int64
}

// Status is the lifecycle status of an OpenID4VP request.
type Status string

// Status values reported by the engine and consumed by callers (flow executor,
// RP-facing status endpoint).
const (
	StatusPending  Status = "PENDING"
	StatusStarted  Status = "STARTED"
	StatusReceived Status = "RECEIVED"
	StatusVerified Status = "VERIFIED"
	// StatusUserCodeIssued means the response_code was exchanged on another device, and the user code
	// shown there must be entered in the browser that started the request.
	StatusUserCodeIssued Status = "USER_CODE_ISSUED"
	StatusCompleted      Status = "COMPLETED"
	StatusFailed         Status = "FAILED"
	StatusExpired        Status = "EXPIRED"
)

// RequestState is the short-lived per-request state correlated by State.
type RequestState struct {
	State      string
	VerifierID string
	// ResponseMode is the response mode resolved when the request was initiated. The request object
	// and the wallet response use it even if the verifier configuration changes later.
	ResponseMode providers.ResponseMode
	Nonce        string
	EphemeralKey *ecdsa.PrivateKey
	ClientID     string
	RequestURI   string
	// WalletURI is the wallet deep link carrying the client_id and request_uri.
	WalletURI     string
	Status        Status
	Result        *VerifiedPresentation
	FailureReason string
	ExpiresAt     time.Time
	// ResultToken is a signed JWT result token, set by GetResult when Status==StatusCompleted.
	ResultToken string
	// ValidatedVP is the presentation that passed verification, set by SubmitResponse. It is the same JSON
	// string or object value the wallet sent, but whitespace between tokens and character escaping may differ.
	ValidatedVP json.RawMessage
	// RequireUserCodeConfirmation makes a successful wallet response end in StatusVerified instead of
	// StatusCompleted, so the flow can confirm a user code before completing.
	RequireUserCodeConfirmation bool
	// BindingHash is the SHA-256 of the Initiation.Binding secret.
	BindingHash string
	// ResponseCodeHash is the SHA-256 of the response_code issued on the wallet redirect. It is
	// cleared once the response_code is exchanged.
	ResponseCodeHash      string
	ResponseCodeExpiresAt time.Time
	// UserCodeHash is the SHA-256 of the user code issued by the response_code exchange.
	UserCodeHash              string
	UserCodeExpiresAt         time.Time
	UserCodeAttemptsRemaining int
	// Revision changes on every conditional write. CompareAndSwapRequestState succeeds only when the
	// stored revision still equals this value, so concurrent writers cannot overwrite each other.
	Revision string
	// ClientName and ClientLogoURI describe the application that started the flow, not the verifier.
	ClientName    string
	ClientLogoURI string
}

// responseCodeRequestDTO is the request body for POST /openid4vp/response-code.
type responseCodeRequestDTO struct {
	State        string `json:"state"`
	ResponseCode string `json:"response_code"`
	Binding      string `json:"binding"`
}

// responseCodeResponseDTO is the response body for POST /openid4vp/response-code.
type responseCodeResponseDTO struct {
	Completed bool   `json:"completed,omitempty"`
	UserCode  string `json:"user_code,omitempty"`
	ExpiresIn int64  `json:"expires_in,omitempty"`
}
