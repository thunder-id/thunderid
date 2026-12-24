// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package entity provides the unified entity management layer for identity principals.
package entity

import (
	"encoding/json"
	"time"

	"github.com/thunder-id/thunderid/internal/system/cryptolib"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// entityWithCredentials wraps an providers.Entity with its credential data.
type entityWithCredentials struct {
	Entity            *providers.Entity
	SchemaCredentials json.RawMessage
	SystemCredentials json.RawMessage
}

// EntityIdentifier represents an indexed identifier for fast entity lookup.
type EntityIdentifier struct {
	EntityID string `json:"entityId"`
	Type     string `json:"type"`
	Value    string `json:"value"`
	Source   string `json:"source"`
}

// SystemAttributeQuery selects the entities of a category whose system attributes hold the given
// values.
type SystemAttributeQuery struct {
	// SystemAttributes are matched against the system attributes only. At least one is required.
	SystemAttributes map[string]interface{}
	// Attributes are matched the way the list filters match them.
	Attributes map[string]interface{}
}

// OUEntityScope selects which of an organization unit's entities a page lists.
type OUEntityScope int

const (
	// OUEntityScopeAll lists the entities the organization unit owns, followed by the ones shared into it.
	// It is the zero value, so a page lists both unless told otherwise.
	OUEntityScopeAll OUEntityScope = iota
	// OUEntityScopeOwned lists only the entities the organization unit owns.
	OUEntityScopeOwned
	// OUEntityScopeShared lists only the entities shared into the organization unit.
	OUEntityScopeShared
)

// OUEntityPage is one page of the entities an organization unit owns, followed by the ones shared
// into it.
type OUEntityPage struct {
	// Owned holds the page's entities the organization unit owns.
	Owned []providers.Entity
	// Shared holds the page's entities shared into the organization unit.
	Shared []providers.Entity
	// TotalResults counts the owned and shared entities across every page.
	TotalResults int
}

// AuthenticateResult represents the result of an entity authentication.
type AuthenticateResult struct {
	EntityID       string                   `json:"entityId"`
	EntityCategory providers.EntityCategory `json:"entityCategory"`
	EntityType     string                   `json:"entityType"`
	OUID           string                   `json:"ouId"`
}

// StoredCredential represents a single credential entry stored in the entity's schema or
// system credentials column.
type StoredCredential struct {
	StorageAlgo       cryptolib.CredAlgorithm  `json:"storageAlgo"`
	StorageAlgoParams cryptolib.CredParameters `json:"storageAlgoParams"`
	Value             string                   `json:"value"`
}

// DeclarativeLoaderConfig configures declarative resource loading for a specific entity category.
// Consumer packages (e.g., user) provide parser and validator callbacks for type-specific processing.
type DeclarativeLoaderConfig struct {
	// Directory is the YAML directory name under declarative_resources/ (e.g., "users").
	Directory string
	// Category is the entity category for these resources.
	Category providers.EntityCategory
	// Parser converts YAML bytes into an providers.Entity with optional credentials.
	// Returns the entity, schema credentials (JSON), system credentials (JSON), and any error.
	// Either credential may be nil if not applicable for the entity category.
	Parser func(data []byte) (*providers.Entity, json.RawMessage, json.RawMessage, error)
	// Validator validates the parsed entity. Called after parsing, before storing.
	Validator func(entity *providers.Entity, svc EntityServiceInterface) error
	// IDExtractor extracts the entity ID from the parsed entity for storage key.
	IDExtractor func(entity *providers.Entity) string
}

// entityStoreEntry wraps an providers.Entity with its credentials for internal file-based storage.
// Credentials are stored alongside the entity in declarative mode but never exposed via GetEntity.
type entityStoreEntry struct {
	Entity            providers.Entity
	Credentials       json.RawMessage
	SystemCredentials json.RawMessage
}

// entityRuntimeData is an entity's row in ENTITY_RUNTIME_DATA. It is not cached with the profile.
type entityRuntimeData struct {
	ID         string
	State      providers.EntityState
	Attributes json.RawMessage
	Revision   int64
}

// lastUsedStepRuntimeAttributes is the member of an entity's runtime attributes that holds, per authentication
// method, the step of the last accepted one-time code.
type lastUsedStepRuntimeAttributes struct {
	LastUsedSteps map[providers.AuthenticationMethod]uint64 `json:"lastUsedSteps"`
}

// clearedVerification names a verified attribute a write invalidated.
type clearedVerification struct {
	attribute string
	reason    verificationInvalidationReason
	// category is the category of the entity whose verification was cleared.
	category providers.EntityCategory
}

// AttributeVerificationRecord is a verification to record: the attribute of an entity of the given category and type,
// the canonical value it was proved for, and when.
type AttributeVerificationRecord struct {
	EntityID       string
	EntityCategory providers.EntityCategory
	EntityType     string
	Attribute      string
	Value          string
	VerifiedAt     time.Time
}

// TOTPEnrollment reports whether an entity has an authenticator app enrolled, and since when.
type TOTPEnrollment struct {
	Enrolled bool
	// EnrolledAt is the time of enrollment, zero when no app is enrolled.
	EnrolledAt time.Time
}

// TOTPEnrollmentStart is what an entity needs to add an authenticator app and finish enrolling it.
type TOTPEnrollmentStart struct {
	// URI is the otpauth URI, shown as a QR code.
	URI string
	// Secret is the secret, base32 encoded as the URI carries it, for adding the app without scanning the QR code.
	Secret string
	// ExpiresIn is how many seconds the enrollment can be finished for.
	ExpiresIn int64
}
