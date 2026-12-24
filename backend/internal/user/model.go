// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package user

import (
	"encoding/json"

	"github.com/thunder-id/thunderid/internal/system/cryptolib"
	"github.com/thunder-id/thunderid/internal/system/utils"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// Credential represents the credentials of a user.
type Credential struct {
	StorageType       string                   `json:"storageType"`
	StorageAlgo       cryptolib.CredAlgorithm  `json:"storageAlgo"`
	StorageAlgoParams cryptolib.CredParameters `json:"storageAlgoParams"`
	Value             string                   `json:"value"`
}

// Credentials represents the credential storage structure where credentials are organized by type.
// Key: Credential type (e.g., "password", "pin", "secret", "passkey")
// Value: Array of credentials of that type
type Credentials map[CredentialType][]Credential

// UserListResponse represents the response for listing users with pagination.
type UserListResponse struct {
	TotalResults int              `json:"totalResults"`
	StartIndex   int              `json:"startIndex"`
	Count        int              `json:"count"`
	Users        []providers.User `json:"users"`
	Links        []utils.Link     `json:"links"`
}

// accessibleOUScopeSiblings narrows the organization units a user can access to the current one and
// those sharing its parent.
const accessibleOUScopeSiblings = "siblings"

// AccessibleOrganizationUnit is one organization unit the signed-in user can access.
type AccessibleOrganizationUnit struct {
	ID      string `json:"id"`
	Handle  string `json:"handle"`
	Name    string `json:"name"`
	LogoURL string `json:"logoUrl,omitempty"`
}

// UserOrganizationUnitListResponse is one page of the organization units a user can access.
type UserOrganizationUnitListResponse struct {
	TotalResults      int                          `json:"totalResults"`
	StartIndex        int                          `json:"startIndex"`
	Count             int                          `json:"count"`
	OrganizationUnits []AccessibleOrganizationUnit `json:"organizationUnits"`
	Links             []utils.Link                 `json:"links"`
}

// AccessibleOrganizationUnitListResponse is one page of the organization units the signed-in user
// can access.
type AccessibleOrganizationUnitListResponse struct {
	// Current is the organization unit the list is relative to: the one the caller's token was
	// issued for, or the user's own.
	Current string `json:"current"`
	UserOrganizationUnitListResponse
}

// UserGroup represents a group with basic information for user endpoints.
type UserGroup struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	OUID string `json:"ouId"`
}

// UserGroupListResponse represents the response for listing groups that a user belongs to.
type UserGroupListResponse struct {
	TotalResults int                     `json:"totalResults"`
	StartIndex   int                     `json:"startIndex"`
	Count        int                     `json:"count"`
	Groups       []providers.EntityGroup `json:"groups"`
	Links        []utils.Link            `json:"links"`
}

// CreateUserRequest represents the request body for creating a user.
type CreateUserRequest struct {
	OUID       string          `json:"ouId,omitempty"`
	ProjectID  string          `json:"projectId,omitempty"`
	Type       string          `json:"type"                 native:"required"`
	Groups     []string        `json:"groups,omitempty"`
	Attributes json.RawMessage `json:"attributes,omitempty" native:"omitempty"`
}

// UpdateUserRequest represents the request body for updating a user.
type UpdateUserRequest struct {
	OUID       string          `json:"ouId,omitempty"`
	Type       string          `json:"type,omitempty"`
	Groups     []string        `json:"groups,omitempty"`
	Attributes json.RawMessage `json:"attributes,omitempty"`
}

// UpdateSelfUserRequest represents the request body for updating the authenticated user.
type UpdateSelfUserRequest struct {
	Attributes json.RawMessage `json:"attributes,omitempty"`
}

// SelfFlows names the SELF flow applications start for each self-service task, keyed by the task. A task with no
// configured flow is left out.
type SelfFlows struct {
	AttributeVerification *SelfFlow `json:"attributeVerification,omitempty"`
}

// SelfFlow is the SELF flow an application starts for one self-service task.
type SelfFlow struct {
	Handle string `json:"handle"`
}

// UpdateSelfUserCredentialRequest is the body of a change to one of the signed-in user's own credentials.
type UpdateSelfUserCredentialRequest struct {
	// Name is the credential attribute, such as password.
	Name string `json:"name"`
	// CurrentValue is the credential's current value, required when the user holds the credential.
	CurrentValue string `json:"currentValue,omitempty"`
	// NewValue is the value to set.
	NewValue string `json:"newValue"`
}

// SelfTOTPEnrollment reports whether the signed-in user has an authenticator app set up, and since when.
type SelfTOTPEnrollment struct {
	Enrolled bool `json:"enrolled"`
	// EnrolledAt is the RFC 3339 time the app was set up, absent when none is.
	EnrolledAt string `json:"enrolledAt,omitempty"`
}

// SelfTOTPEnrollmentStart is what the signed-in user needs to add an authenticator app and finish setting it up.
type SelfTOTPEnrollmentStart struct {
	// OTPAuthURI is the otpauth URI, shown as a QR code.
	OTPAuthURI string `json:"otpauthUri"`
	// Secret is the secret in the otpauth URI, for a user who types it into the app instead of scanning.
	Secret string `json:"secret"`
	// ExpiresIn is how many seconds the setup can be finished for.
	ExpiresIn int64 `json:"expiresIn"`
}

// SelfTOTPEnrollmentFinishRequest confirms the signed-in user's authenticator app setup with the first code the app
// shows.
type SelfTOTPEnrollmentFinishRequest struct {
	// Code is the code the authenticator app shows.
	Code string `json:"code"`
}

// UpdateUserCredentialsRequest represents the request body for updating user credentials by an admin.
type UpdateUserCredentialsRequest struct {
	Credentials json.RawMessage `json:"credentials,omitempty"`
}

// CreateUserByPathRequest represents the request body for creating a user under a handle path.
type CreateUserByPathRequest struct {
	Type       string          `json:"type"                 native:"required"`
	Groups     []string        `json:"groups,omitempty"`
	Attributes json.RawMessage `json:"attributes,omitempty"`
}

// entityToUser converts an Entity to a User, without its access status.
func entityToUser(e *providers.Entity) providers.User {
	return providers.User{
		ID:         e.ID,
		OUID:       e.OUID,
		ProjectID:  e.ProjectID,
		Type:       e.Type,
		Attributes: e.Attributes,
		IsReadOnly: e.IsReadOnly,
	}
}

// entitiesToUsers converts a slice of Entity to a slice of User.
func entitiesToUsers(entities []providers.Entity) []providers.User {
	users := make([]providers.User, len(entities))
	for i := range entities {
		users[i] = entityToUser(&entities[i])
	}
	return users
}

// userToEntity converts a User to an Entity for storage.
func userToEntity(u *providers.User) *providers.Entity {
	return &providers.Entity{
		ID:         u.ID,
		Category:   providers.EntityCategoryUser,
		Type:       u.Type,
		OUID:       u.OUID,
		ProjectID:  u.ProjectID,
		State:      providers.EntityStateActive,
		Attributes: u.Attributes,
	}
}

// credentialsToJSON marshals user Credentials to JSON for entity storage.
func credentialsToJSON(creds Credentials) (json.RawMessage, error) {
	if len(creds) == 0 {
		return nil, nil
	}
	data, err := json.Marshal(creds)
	if err != nil {
		return nil, err
	}
	return data, nil
}
