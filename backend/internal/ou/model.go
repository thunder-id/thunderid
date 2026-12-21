// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package ou

import (
	"context"
	"encoding/json"
	"time"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	"github.com/thunder-id/thunderid/internal/system/resourcedependency"
	"github.com/thunder-id/thunderid/internal/system/utils"
)

// OrganizationUnitRequest represents the request body for creating an organization unit.
type OrganizationUnitRequest struct {
	Handle                    string  `json:"handle" native:"required,min=1,max=100"`
	Name                      string  `json:"name" native:"required,min=1,max=100"`
	Description               string  `json:"description,omitempty"`
	Parent                    *string `json:"parent" native:"omitempty,max=255"`
	ProjectID                 string  `json:"projectId,omitempty"`
	ThemeID                   string  `json:"themeId,omitempty"`
	LayoutID                  string  `json:"layoutId,omitempty"`
	AuthFlowID                string  `json:"authFlowId,omitempty"`
	RegistrationFlowID        string  `json:"registrationFlowId,omitempty"`
	IsRegistrationFlowEnabled bool    `json:"isRegistrationFlowEnabled"`
	RecoveryFlowID            string  `json:"recoveryFlowId,omitempty"`
	IsRecoveryFlowEnabled     bool    `json:"isRecoveryFlowEnabled"`
	SignOutFlowID             string  `json:"signOutFlowId,omitempty"`
	UserOnboardingFlowID      string  `json:"userOnboardingFlowId,omitempty"`
	LogoURL                   string  `json:"logoUrl,omitempty" native:"omitempty,url,max=2048"`
	TosURI                    string  `json:"tosUri,omitempty" native:"omitempty,url,max=2048"`
	PolicyURI                 string  `json:"policyUri,omitempty" native:"omitempty,url,max=2048"`
	CookiePolicyURI           string  `json:"cookiePolicyUri,omitempty" native:"omitempty,url,max=2048"`
	// Type is the handle of the organization unit type. An organization unit without one has no attributes.
	Type       string          `json:"type,omitempty" native:"omitempty,max=100"`
	Attributes json.RawMessage `json:"attributes,omitempty"`
}

// OwnerErrors are the errors a kind of resource answers with when it refuses the organization unit that owns it, so
// each kind keeps its own error codes.
type OwnerErrors struct {
	// Required is returned when neither an id nor a handle is given for a new resource.
	Required tidcommon.ServiceError
	// NotFound is returned when the organization unit named does not exist.
	NotFound tidcommon.ServiceError
	// Changed is returned when the organization unit named for an existing resource is not the one it has.
	Changed tidcommon.ServiceError
}

// OrganizationUnit is the management representation of an organization unit. It backs the REST
// API, the declarative YAML resource and the persistence layer. The runtime sees only the narrower
// OrganizationUnit.
type OrganizationUnit struct {
	ID                        string    `json:"id" yaml:"id"`
	Handle                    string    `json:"handle" yaml:"handle"`
	Name                      string    `json:"name" yaml:"name"`
	Description               string    `json:"description,omitempty" yaml:"description,omitempty"`
	Parent                    *string   `json:"parent" yaml:"parent"`
	ProjectID                 string    `json:"projectId,omitempty" yaml:"projectId,omitempty"`
	ThemeID                   string    `json:"themeId,omitempty" yaml:"themeId,omitempty"`
	LayoutID                  string    `json:"layoutId,omitempty" yaml:"layoutId,omitempty"`
	AuthFlowID                string    `json:"authFlowId,omitempty" yaml:"authFlowId,omitempty"`
	RegistrationFlowID        string    `json:"registrationFlowId,omitempty" yaml:"registrationFlowId,omitempty"`
	IsRegistrationFlowEnabled bool      `json:"isRegistrationFlowEnabled" yaml:"isRegistrationFlowEnabled"`
	RecoveryFlowID            string    `json:"recoveryFlowId,omitempty" yaml:"recoveryFlowId,omitempty"`
	IsRecoveryFlowEnabled     bool      `json:"isRecoveryFlowEnabled" yaml:"isRecoveryFlowEnabled"`
	SignOutFlowID             string    `json:"signOutFlowId,omitempty" yaml:"signOutFlowId,omitempty"`
	UserOnboardingFlowID      string    `json:"userOnboardingFlowId,omitempty" yaml:"userOnboardingFlowId,omitempty"`
	LogoURL                   string    `json:"logoUrl,omitempty" yaml:"logoUrl,omitempty"`
	TosURI                    string    `json:"tosUri,omitempty" yaml:"tosUri,omitempty"`
	PolicyURI                 string    `json:"policyUri,omitempty" yaml:"policyUri,omitempty"`
	CookiePolicyURI           string    `json:"cookiePolicyUri,omitempty" yaml:"cookiePolicyUri,omitempty"`
	CreatedAt                 time.Time `json:"createdAt" yaml:"createdAt"`
	UpdatedAt                 time.Time `json:"updatedAt" yaml:"updatedAt"`
	// Type and Attributes are kept in the entity of the organization unit, not in the organization unit store.
	Type       string          `json:"type,omitempty" yaml:"-"`
	Attributes json.RawMessage `json:"attributes,omitempty" yaml:"-"`
	// IsReadOnly marks an organization unit declared in a resource file or deployed by a control plane.
	// It is never exported.
	IsReadOnly bool `json:"isReadOnly" yaml:"-"`
}

// OrganizationUnitRequestWithID represents the request body for creating an organization unit
// in import/declarative paths where preserving IDs is required.
type OrganizationUnitRequestWithID struct {
	ID                        string  `json:"id" yaml:"id" native:"required"`
	Handle                    string  `json:"handle" yaml:"handle" native:"required,min=1,max=100"`
	Name                      string  `json:"name" yaml:"name" native:"required,min=1,max=100"`
	Description               string  `json:"description,omitempty" yaml:"description,omitempty"`
	Parent                    *string `json:"parent" yaml:"parent"`
	ProjectID                 string  `json:"projectId,omitempty" yaml:"projectId,omitempty"`
	ThemeID                   string  `json:"themeId,omitempty" yaml:"themeId,omitempty"`
	LayoutID                  string  `json:"layoutId,omitempty" yaml:"layoutId,omitempty"`
	AuthFlowID                string  `json:"authFlowId,omitempty" yaml:"authFlowId,omitempty"`
	RegistrationFlowID        string  `json:"registrationFlowId,omitempty" yaml:"registrationFlowId,omitempty"`
	IsRegistrationFlowEnabled bool    `json:"isRegistrationFlowEnabled" yaml:"isRegistrationFlowEnabled"`
	RecoveryFlowID            string  `json:"recoveryFlowId,omitempty" yaml:"recoveryFlowId,omitempty"`
	IsRecoveryFlowEnabled     bool    `json:"isRecoveryFlowEnabled" yaml:"isRecoveryFlowEnabled"`
	SignOutFlowID             string  `json:"signOutFlowId,omitempty" yaml:"signOutFlowId,omitempty"`
	UserOnboardingFlowID      string  `json:"userOnboardingFlowId,omitempty" yaml:"userOnboardingFlowId,omitempty"`

	// Branding URIs, validated as absolute URLs on the management API.
	LogoURL         string `json:"logoUrl,omitempty" yaml:"logoUrl,omitempty" native:"omitempty,url,max=2048"`
	TosURI          string `json:"tosUri,omitempty" yaml:"tosUri,omitempty" native:"omitempty,url,max=2048"`
	PolicyURI       string `json:"policyUri,omitempty" yaml:"policyUri,omitempty" native:"omitempty,url,max=2048"`
	CookiePolicyURI string `json:"cookiePolicyUri,omitempty" yaml:"cookiePolicyUri,omitempty" native:"url,max=2048"`

	// Type is the handle of the organization unit type. An organization unit without one has no attributes.
	Type       string          `json:"type,omitempty" yaml:"-"`
	Attributes json.RawMessage `json:"attributes,omitempty" yaml:"-"`
}

// OrganizationUnitListResponse represents the response for listing organization units with pagination.
type OrganizationUnitListResponse struct {
	TotalResults      int                     `json:"totalResults"`
	StartIndex        int                     `json:"startIndex"`
	Count             int                     `json:"count"`
	OrganizationUnits []OrganizationUnitBasic `json:"organizationUnits"`
	Links             []utils.Link            `json:"links"`
}

// OrganizationUnitBasic represents the basic information of an organization unit.
type OrganizationUnitBasic struct {
	ID          string `json:"id"`
	Handle      string `json:"handle"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	ProjectID   string `json:"projectId,omitempty"`
	// Parent is the ID of the parent organization unit, omitted for a root organization unit.
	Parent     *string `json:"parent,omitempty"`
	LogoURL    string  `json:"logoUrl,omitempty"`
	IsReadOnly bool    `json:"isReadOnly"`
	// IsSystem marks the system organization unit where a placement listing lists it.
	IsSystem  bool      `json:"isSystem,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// User represents a user with basic information for OU endpoints. IsOwnedByOU reports whether the
// organization unit owns the user rather than being shared it.
type User struct {
	ID          string `json:"id"`
	Type        string `json:"type,omitempty"`
	Display     string `json:"display,omitempty"`
	IsOwnedByOU bool   `json:"isOwnedByOU"`
}

// Group represents a group with basic information for OU endpoints.
type Group struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// UserListResponse represents the response for listing users in an organization unit.
type UserListResponse struct {
	TotalResults int          `json:"totalResults"`
	StartIndex   int          `json:"startIndex"`
	Count        int          `json:"count"`
	Users        []User       `json:"users"`
	Links        []utils.Link `json:"links"`
}

// OUUserResolver provides access to user data for an organization unit
// without requiring direct import of the user package.
type OUUserResolver interface {
	// GetUserListByOUID returns one page of the users an organization unit owns, followed by the ones
	// shared into it, and the total across every page.
	GetUserListByOUID(ctx context.Context, ouID string, limit, offset int, includeDisplay bool) ([]User, int, error)
	GetResourceDependencies(
		ctx context.Context, resourceType, id string) ([]resourcedependency.ResourceDependency, error)
}

// OUGroupResolver provides access to group data for an organization unit
// without requiring direct import of the group package.
type OUGroupResolver interface {
	GetGroupCountByOUID(ctx context.Context, ouID string) (int, error)
	GetGroupListByOUID(ctx context.Context, ouID string, limit, offset int) ([]Group, error)
	GetResourceDependencies(
		ctx context.Context, resourceType, id string) ([]resourcedependency.ResourceDependency, error)
}

// GroupListResponse represents the response for listing groups in an organization unit.
type GroupListResponse struct {
	TotalResults int          `json:"totalResults"`
	StartIndex   int          `json:"startIndex"`
	Count        int          `json:"count"`
	Groups       []Group      `json:"groups"`
	Links        []utils.Link `json:"links"`
}

// Role represents a role with basic information for OU endpoints. IsOwnedByOU reports whether the
// organization unit owns the role rather than being shared it.
type Role struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	IsReadOnly  bool   `json:"isReadOnly"`
	IsOwnedByOU bool   `json:"isOwnedByOU"`
}

// RoleListResponse represents the response for listing roles in an organization unit.
type RoleListResponse struct {
	TotalResults int          `json:"totalResults"`
	StartIndex   int          `json:"startIndex"`
	Count        int          `json:"count"`
	Roles        []Role       `json:"roles"`
	Links        []utils.Link `json:"links"`
}

// OURoleResolver provides access to role data for an organization unit
// without requiring direct import of the role package.
type OURoleResolver interface {
	// GetRoleListByOUID returns one page of the roles an organization unit owns, followed by the ones
	// shared with it, and the total across every page.
	GetRoleListByOUID(ctx context.Context, ouID string, limit, offset int) ([]Role, int, error)
}

// OUEntityStore keeps the entity that holds the attributes of an organization unit with a type. The entity has
// the organization unit's ID. It is implemented outside this package, since the entity service imports it.
type OUEntityStore interface {
	// ValidateOUEntity checks attributes against the schema of the organization unit type without writing
	// anything. Uniqueness is checked when the entity is written, since it depends on the values stored then.
	ValidateOUEntity(ctx context.Context, ouType string, attributes json.RawMessage) *tidcommon.ServiceError
	// GetOUTypeOwner returns the ID of the organization unit that owns an organization unit type.
	GetOUTypeOwner(ctx context.Context, ouType string) (string, *tidcommon.ServiceError)
	// CreateOUEntity creates the entity of an organization unit that gets a type, checking its attributes
	// against the type's schema and the values other entities hold.
	CreateOUEntity(ctx context.Context, ouID, projectID, ouType string,
		attributes json.RawMessage) *tidcommon.ServiceError
	// GetOUEntity returns the type and attributes of an organization unit. The type is empty when it has none.
	GetOUEntity(ctx context.Context, ouID string) (string, json.RawMessage, *tidcommon.ServiceError)
	// UpdateOUEntity replaces the type and attributes of an organization unit with a type, checking them as
	// CreateOUEntity does.
	UpdateOUEntity(ctx context.Context, ouID, ouType string, attributes json.RawMessage) *tidcommon.ServiceError
	// DeleteOUEntity deletes the entity of an organization unit. An organization unit without one is left as is.
	DeleteOUEntity(ctx context.Context, ouID string) *tidcommon.ServiceError
}
