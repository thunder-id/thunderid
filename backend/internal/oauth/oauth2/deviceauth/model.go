// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package deviceauth

import (
	"time"

	oauth2model "github.com/thunder-id/thunderid/internal/oauth/oauth2/model"
)

// DeviceRequestState represents the lifecycle state of a device authorization request.
type DeviceRequestState string

const (
	// DeviceStatePending indicates that the user has not completed authorization.
	DeviceStatePending DeviceRequestState = "PENDING"
	// DeviceStateRedeeming indicates that one browser has claimed the user code and is completing the flow.
	DeviceStateRedeeming DeviceRequestState = "REDEEMING"
	// DeviceStateApproved indicates that the user approved the request and tokens may be issued.
	DeviceStateApproved DeviceRequestState = "APPROVED"
	// DeviceStateConsumed indicates that tokens have already been issued for the request.
	DeviceStateConsumed DeviceRequestState = "CONSUMED"
	// DeviceStateDenied indicates that the user denied the request.
	DeviceStateDenied DeviceRequestState = "DENIED"
	// DeviceStateFailed indicates that the authorization flow failed.
	DeviceStateFailed DeviceRequestState = "FAILED"
	// DeviceStateExpired indicates that the request expired before authorization completed.
	DeviceStateExpired DeviceRequestState = "EXPIRED"
)

// DeviceAuthRequest represents a persisted device authorization request.
type DeviceAuthRequest struct {
	RequestID                     string
	ApplicationID                 string
	DeviceCodeHash                string
	UserCode                      string `json:"-"`
	ClientID                      string
	UserID                        string
	SubjectID                     string
	StandardScopes                string
	RequestedPermissions          string
	RequiredOptionalAttributes    string
	UserAttributesCacheTTLSeconds int64
	AuthorizedScopes              string
	Resources                     []string
	State                         DeviceRequestState
	AttributeCacheID              string
	CompletedACR                  string
	AuthTime                      time.Time
	SessionID                     string
	TokenFamilyID                 string
	SessionData                   []oauth2model.SessionData
	LastPolledAt                  time.Time
	PollInterval                  int64
	ExpiryTime                    time.Time
	// ClientIP and ClientUserAgent name the client that requested the device code.
	ClientIP        string
	ClientUserAgent string
}

// DeviceApproval is what an approving flow assertion records on its Device Grant request. SubjectID is the
// user's entity ID and SessionData the SSO sessions the device secret carries.
type DeviceApproval struct {
	UserID           string
	SubjectID        string
	AuthorizedScopes string
	AttributeCacheID string
	CompletedACR     string
	SessionID        string
	TokenFamilyID    string
	AuthTime         time.Time
	SessionData      []oauth2model.SessionData
}

// DeviceAuthorizationRequest contains parameters from a device authorization request.
type DeviceAuthorizationRequest struct {
	Scope     string
	Resources []string
}

// DeviceAuthorizationResponse represents a successful device authorization response.
type DeviceAuthorizationResponse struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURI         string `json:"verification_uri"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	ExpiresIn               int64  `json:"expires_in"`
	Interval                int64  `json:"interval"`
}

// DeviceAuthError holds structured OAuth error information for device authorization failures.
type DeviceAuthError struct {
	Code    string
	Message string
}

// Error returns the device authorization error message.
func (e *DeviceAuthError) Error() string {
	return e.Message
}

// assertionClaims represents the claims extracted from a Device Grant flow assertion.
type assertionClaims struct {
	userID                string
	subjectID             string
	attributeCacheID      string
	completedACR          string
	sessionID             string
	tokenFamilyID         string
	requestID             string
	authorizedPermissions string
	flowErrorType         string
}
