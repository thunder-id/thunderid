// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package common defines the common models and functions for authentication handling.
package common

import (
	"context"
	"time"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// AuthenticatedUser represents the user information of an authenticated user.
type AuthenticatedUser struct {
	IsAuthenticated     bool
	UserID              string
	OUID                string
	UserType            string
	Attributes          map[string]interface{}
	AvailableAttributes *providers.AttributesResponse
	Token               string
}

// AuthenticationContext represents the context of an authentication session.
type AuthenticationContext struct {
	context.Context
	SessionDataKey     string
	RequestQueryParams map[string]string
	AuthenticatedUser  AuthenticatedUser
	AuthTime           time.Time
}

// AuthenticationResponse represents the response after successful authentication.
type AuthenticationResponse struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	OUID      string `json:"ouId"`
	Assertion string `json:"assertion,omitempty"`
}

// AuthenticatorMeta represents an authenticator's metadata including authentication factors.
type AuthenticatorMeta struct {
	// Name is the unique identifier for the authenticator (used in individual authentication APIs)
	Name string
	// Factors represents the authentication factors this authenticator validates
	Factors []AuthenticationFactor
	// AssociatedIDP is the optional identity provider type this authenticator is associated with.
	AssociatedIDP providers.IDPType
}

// AuthenticatorReference represents an engaged authenticator in the authentication flow.
type AuthenticatorReference struct {
	// Authenticator is the name of the authenticator
	Authenticator string `json:"authenticator"`
	// Step is the step number in the flow where this authenticator was engaged
	Step int `json:"step"`
	// Timestamp is the authenticator engaged time (Unix epoch time in seconds)
	Timestamp int64 `json:"timestamp"`
}

// AuthorizationData holds authorization flow parameters exchanged during federated authentication.
type AuthorizationData struct {
	// Code is the authorization code received from the identity provider
	Code string
	// Nonce is the nonce parameter received from the identity provider (if applicable)
	Nonce string
}

// FederatedAuthCredential carries the credential data for federated authentication.
type FederatedAuthCredential struct {
	IDPID             string
	IDPType           providers.IDPType
	AuthorizationData AuthorizationData
}

// OpenID4VPCredential carries the verified presentation result to the authn provider.
type OpenID4VPCredential struct {
	// ConnectionID is the credential issuer connection that authenticated the credential.
	ConnectionID string
	// Subject is the holder's identifier within that issuer, as recorded in a link.
	Subject string
	Claims  map[string]interface{}
}

// ExtensionVerifiedCredential carries the identity an organization's service verified through an
// authentication endpoint connection: the subject it names and the attributes it returns for that subject.
type ExtensionVerifiedCredential struct {
	ConnectionID string
	Subject      string
	Claims       map[string]interface{}
}

// ExtensionVerifiedAuthenticator defines the interface for the service that builds the authentication result of
// an identity an organization's service verified.
type ExtensionVerifiedAuthenticator interface {
	Authenticate(ctx context.Context, credential *ExtensionVerifiedCredential) (*AuthnResult, *tidcommon.ServiceError)
}

// FederatedAuthenticator defines the interface for federated authentication services.
// Authenticate exchanges the code, extracts the claims and builds the federated token; the entity
// is resolved later through recorded links.
type FederatedAuthenticator interface {
	Authenticate(ctx context.Context, idpID string, authzData AuthorizationData) (*AuthnResult, *tidcommon.ServiceError)
}

// AuthnResult represents the result of an authentication attempt,
// including the issued token and any authenticated claims.
type AuthnResult struct {
	Token               map[string]interface{} `json:"token"`
	AuthenticatedClaims map[string]interface{} `json:"authenticatedClaims,omitempty"`
	// ReceivedClaims holds a federated identity's claims as the provider sent them, before mapping.
	ReceivedClaims map[string]interface{} `json:"-"`
}
