// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package event

import "github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

// DataKey provides standardized keys for Event.Data map.
// Using these constants prevents typos and makes refactoring easier.
//
// Usage:
//
//	evt.WithData(event.DataKey.ClientID, "client123")
//	evt.WithData(event.DataKey.Subject, "019d3279-78bc-7af0-8ea8-979a9c9a8cb7")
var DataKey = struct {
	// Identity & User Keys
	Username string
	ClientID string
	EntityID string

	// Principal & Delegation Keys.
	// The subject and actor axes are named after the token claims they mirror, so one vocabulary
	// covers both tokens and events: sub/sub_type for the principal a token is about, act_sub/act_type
	// for the principal acting on its behalf.
	ActorType   string
	ActorSub    string
	Subject     string
	SubjectType string
	IsDelegated string

	// Flow Execution Keys
	ExecutionID   string
	FlowType      string
	NodeID        string
	NodeType      string
	NodeStatus    string
	ExecutorName  string
	ExecutorType  string
	StepNumber    string
	AttemptNumber string
	AuthMethod    string
	RedirectTo    string
	FailedStep    string

	// Extension Call Keys
	ConnectionID  string
	Outcome       string
	ErrorKind     string
	FailureReason string

	// OAuth/Token Keys
	Scope            string
	GrantType        string
	JTI              string
	RevocationReason string
	AccessingOUID    string
	CriterionType    string

	// Administration Keys. Records whether an operator note was given, never the note itself.
	OperatorNoteRecorded string
	AppliedBy            string
	// ConfigName is the server-config section a change targets.
	ConfigName string

	// Account Lock Keys. UnlockAt is set only for a lock that expires.
	LockMethod    string
	LockCount     string
	LockPermanent string
	UnlockAt      string

	// Lifespan Keys
	ValidUntil         string
	PreviousValidUntil string
	// Attribute Verification Keys. Names the verified attribute, never its value.
	Attribute          string
	InvalidationReason string
	// Account Linking Keys. LinkMethod is "verified" or "provisioned".
	IdpID          string
	LinkMethod     string
	CandidateCount string

	// Session & Delivery Keys
	SessionID  string
	HTTPStatus string

	// Event Metadata Keys
	Message       string
	Error         string
	DurationMs    string
	LatencyUs     string
	TraceParent   string
	CorrelationID string

	// Testing Keys
	Key   string
	Value string
}{
	// Identity & User Keys
	Username: "username",
	ClientID: "client_id",
	EntityID: "app_id",

	// Principal & Delegation Keys
	ActorType:   "act_type",
	ActorSub:    "act_sub",
	Subject:     "sub",
	SubjectType: "sub_type",
	IsDelegated: "is_delegated",

	// Flow Execution Keys
	ExecutionID:   "execution_id",
	FlowType:      "flow_type",
	NodeID:        "node_id",
	NodeType:      "node_type",
	NodeStatus:    "node_status",
	ExecutorName:  "executor_name",
	ExecutorType:  "executor_type",
	StepNumber:    "step_number",
	AttemptNumber: "attempt_number",
	AuthMethod:    "auth_method",
	RedirectTo:    "redirect_to",
	FailedStep:    "failed_step",

	// Extension Call Keys
	ConnectionID:  "connection_id",
	Outcome:       "outcome",
	ErrorKind:     "error_kind",
	FailureReason: "failure_reason",

	// OAuth/Token Keys
	Scope:            "scope",
	GrantType:        "grant_type",
	JTI:              "jti",
	RevocationReason: "revocation_reason",
	AccessingOUID:    "accessing_ou_id",
	CriterionType:    "criterion_type",

	// Administration Keys
	OperatorNoteRecorded: "operator_note_recorded",
	AppliedBy:            "applied_by",
	ConfigName:           "config_name",

	// Account Lock Keys
	LockMethod:    "lock_method",
	LockCount:     "lock_count",
	LockPermanent: "lock_permanent",
	UnlockAt:      "unlock_at",

	// Lifespan Keys
	ValidUntil:         "valid_until",
	PreviousValidUntil: "previous_valid_until",
	// Attribute Verification Keys
	Attribute:          "attribute",
	InvalidationReason: "invalidation_reason",
	// Account Linking Keys
	IdpID:          "idp_id",
	LinkMethod:     "link_method",
	CandidateCount: "candidate_count",

	// Session & Delivery Keys
	SessionID:  "session_id",
	HTTPStatus: "http_status",

	// Event Metadata Keys
	Message:       "message",
	Error:         "error",
	DurationMs:    "duration_ms",
	LatencyUs:     "latency_us",
	TraceParent:   "trace_parent",
	CorrelationID: "correlation_id",

	// Testing Keys
	Key:   "key",
	Value: "value",
}

// Principal type values reported by the act_type and sub_type keys. They match the wire values of
// the token's sub_type claim so one vocabulary describes a principal in both places.
const (
	PrincipalTypeUser        = "user"
	PrincipalTypeAgent       = "agent"
	PrincipalTypeApplication = "application"
)

// Link method values reported by the link_method key.
const (
	LinkMethodVerified    = "verified"
	LinkMethodProvisioned = "provisioned"
)

// PrincipalType maps an entity category to the value reported for act_type and sub_type. The entity
// vocabulary spells an application "app" while the token claim spells it "application"; this is the
// single place that difference is reconciled. An unrecognized category returns an empty string, so
// the caller omits the field rather than reporting a category consumers cannot interpret.
func PrincipalType(entityCategory string) string {
	switch providers.EntityCategory(entityCategory) {
	case providers.EntityCategoryUser:
		return PrincipalTypeUser
	case providers.EntityCategoryAgent:
		return PrincipalTypeAgent
	case providers.EntityCategoryApp:
		return PrincipalTypeApplication
	default:
		return ""
	}
}
