// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package revocation

import (
	"slices"
	"time"
)

// Reason identifies why an artifact was revoked.
type Reason string

// Revocation reasons. A reason is either terminal, revoking the criterion's artifacts outright, or
// bounded, revoking only those established at or before the recorded action time. See boundaryReasons
// for the classification, which the write path, the deny-list query, and the Resource Server cache
// all share.
const (
	ReasonExplicit                     Reason = "explicit"
	ReasonRefreshRotation              Reason = "refresh_rotation"
	ReasonRefreshReplay                Reason = "refresh_replay"
	ReasonSessionLogout                Reason = "session_logout"
	ReasonCodeReplay                   Reason = "code_replay"
	ReasonExplicitTokenFamily          Reason = "explicit_token_family"
	ReasonApplicationRemoved           Reason = "application_removed"
	ReasonApplicationSecretRegenerated Reason = "application_secret_regenerated"
	ReasonRoleAssignmentRemoved        Reason = "role_assignment_removed"
	ReasonRolePermissionRemoved        Reason = "role_permission_removed"
	ReasonRoleDeleted                  Reason = "role_deleted"
	ReasonActionDeleted                Reason = "action_deleted"
	ReasonGroupDeleted                 Reason = "group_deleted"
	ReasonGroupMembershipRemoved       Reason = "group_membership_removed"
	ReasonOrganizationUnitChanged      Reason = "organization_unit_changed"
	ReasonConsentRevoked               Reason = "consent_revoked"
	ReasonUserDeleted                  Reason = "user_deleted"
	ReasonIdentityDeleted              Reason = "identity_deleted"
	ReasonClientRemoved                Reason = "client_removed"
	ReasonClientSecretRotated          Reason = "client_secret_rotated" // #nosec G101 -- reason name, not a secret
	ReasonIdentitySuspended            Reason = "identity_suspended"
	ReasonCredentialUpdated            Reason = "credential_updated" // #nosec G101 -- reason name, not a secret
	ReasonResourceUnshared             Reason = "resource_unshared"
)

// CriterionType identifies an artifact attribute used for revocation.
type CriterionType string

// Criterion dimensions. Each names an artifact attribute that a revocation can be recorded against;
// the value stored alongside it is the revoked value for that dimension. Dimensions are kept
// separate at every enforcement point so a value of one type can never match another.
const (
	CriterionTypeTokenFamily      CriterionType = "token_family"
	CriterionTypeSubject          CriterionType = "subject"
	CriterionTypeApplicationID    CriterionType = "app.id"
	CriterionTypeApplicationKey   CriterionType = "app.key"
	CriterionTypeOrganizationUnit CriterionType = "ou.id"
	CriterionTypeRole             CriterionType = "role.id"
	CriterionTypeGroup            CriterionType = "group.id"
	CriterionTypeConsent          CriterionType = "consent.id"
	// CriterionTypeEntityScope names the per-principal scope dimension.
	CriterionTypeEntityScope CriterionType = "entity.scope"
	// CriterionTypeEntityScopeSubtree revokes a frozen permission subtree for one principal.
	CriterionTypeEntityScopeSubtree CriterionType = "entity.scope.subtree"
	// CriterionTypeScope names the deployment-wide scope dimension.
	CriterionTypeScope CriterionType = "scope"
	// CriterionTypeSubjectOU names a subject within the organization unit a token was issued in.
	CriterionTypeSubjectOU CriterionType = "subject.ou"
	// CriterionTypeApplicationKeyOU names an OAuth client within the organization unit a token was issued in.
	CriterionTypeApplicationKeyOU CriterionType = "app.key.ou"
	// CriterionTypeEntityScopeOU names the per-principal scope dimension within one organization unit.
	CriterionTypeEntityScopeOU CriterionType = "entity.scope.ou"
	// CriterionTypeEntityScopeSubtreeOU revokes a frozen permission subtree for one principal within one
	// organization unit.
	CriterionTypeEntityScopeSubtreeOU CriterionType = "entity.scope.subtree.ou"
	// CriterionTypeAudienceOU names every token issued within one organization unit for one resource server
	// audience, whoever holds it.
	CriterionTypeAudienceOU CriterionType = "audience.ou"
	// CriterionTypeCredentialVersion names the credential-version dimension. The value is a version
	// marker, not a credential.
	CriterionTypeCredentialVersion CriterionType = "credential.version" // #nosec G101 -- dimension name, not a secret
)

// Mode controls whether revocation is permanent or bounded by an action time.
type Mode string

const (
	// ModeAll revokes every artifact matching the criterion, regardless of when it was established.
	ModeAll Mode = "revoke_all"
	// ModeBeforeAction revokes only the artifacts established at or before the revocation's cutoff.
	ModeBeforeAction Mode = "revoke_before_action"
)

// Criterion identifies one value in a revocation dimension.
type Criterion struct {
	Type  CriterionType
	Value string
}

// CriterionClaims are the token claim values behind a criterion's digest Value, for a scope or organization
// unit criterion, so a recorded revocation can be published in claim terms. The deny list and enforcement never
// use them.
type CriterionClaims struct {
	Subject   string `json:"subject,omitempty"`
	ClientID  string `json:"clientId,omitempty"`
	Audience  string `json:"audience,omitempty"`
	Scope     string `json:"scope,omitempty"`
	Delimiter string `json:"delimiter,omitempty"`
	// OUID is the organization unit an organization unit criterion confines the revocation to.
	OUID string `json:"ouId,omitempty"`
}

// Identity contains trusted attributes evaluated against revocation criteria.
type Identity struct {
	JTI           string
	EstablishedAt time.Time
	Criteria      []Criterion
}

// CriteriaRevocation describes a criteria-based revocation write.
type CriteriaRevocation struct {
	Criterion Criterion
	Mode      Mode
	Cutoff    time.Time
	Reason    Reason
	// TTL is how long the deny-list row must survive, for a producer that knows the lifetime of the
	// artifacts its criterion matches. It only raises the row's lifetime: the service writes the longer of
	// this and its own default, so zero keeps the default.
	TTL time.Duration
	// Claims are the claim values behind a scope criterion's digest, when the writer knows them. Without
	// them a scope criterion is still written but not published.
	Claims CriterionClaims
}

// boundaryReasons is the single source of truth for reasons that revoke only the artifacts
// established at or before the recorded action time. Every other reason is terminal: it revokes the
// criterion's artifacts outright. The write path, the deny-list SQL, and the Resource Server cache
// all derive from this slice so they cannot disagree about whether a revocation is terminal.
var boundaryReasons = []Reason{
	ReasonIdentitySuspended,
	ReasonApplicationRemoved,
	// Nothing writes it any more; it stays so the rows already stored with it keep their bound until they expire.
	ReasonApplicationSecretRegenerated,
	ReasonRoleAssignmentRemoved,
	ReasonRolePermissionRemoved,
	ReasonRoleDeleted,
	ReasonActionDeleted,
	ReasonGroupDeleted,
	ReasonGroupMembershipRemoved,
	ReasonOrganizationUnitChanged,
	ReasonConsentRevoked,
	ReasonCredentialUpdated,
	ReasonIdentityDeleted,
	ReasonClientRemoved,
	ReasonClientSecretRotated,
	ReasonResourceUnshared,
}

// BoundaryReasons returns a copy of the boundary reasons, for callers that need the full set rather
// than a single membership test.
func BoundaryReasons() []Reason {
	return slices.Clone(boundaryReasons)
}

// IsBoundaryReason reports whether the reason affects only artifacts established before the action.
func IsBoundaryReason(reason Reason) bool {
	return slices.Contains(boundaryReasons, reason)
}

// AccessRevocationTarget names the principals that lose which scopes in an authorization change.
type AccessRevocationTarget struct {
	// EntityIDs are the principals losing the scopes, with groups expanded to their members.
	EntityIDs []string
	Scopes    []AudienceScope
	// Audiences are the resource server audiences every token for which is revoked, whoever holds it.
	Audiences []string
	// AssigneeType is the public type of the principal leaving a role or group, when the change names one.
	AssigneeType string
}

// AudienceScope pairs a permission with the resource server audience that gives it meaning.
type AudienceScope struct {
	// Audience is the resource server identifier.
	Audience string
	Scope    string
	// SubtreeDelimiter marks a subtree rule; empty preserves exact matching.
	SubtreeDelimiter string
}
