// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package authzen

// Subject identifies the principal in an AuthZEN access evaluation request.
type Subject struct {
	Type       string                 `json:"type"`
	ID         string                 `json:"id"`
	Properties map[string]interface{} `json:"properties,omitempty"`
}

// Resource identifies the protected resource in an AuthZEN access evaluation request.
// Type is the ThunderID resource server identifier. ID is reserved for future instance-based authorization.
type Resource struct {
	Type       string                 `json:"type"`
	ID         string                 `json:"id"`
	Properties map[string]interface{} `json:"properties,omitempty"`
}

// Action identifies the operation in an AuthZEN access evaluation request.
type Action struct {
	Name       string                 `json:"name"`
	Properties map[string]interface{} `json:"properties,omitempty"`
}

// AccessEvaluationRequest represents a single AuthZEN access evaluation request.
type AccessEvaluationRequest struct {
	Subject  Subject                `json:"subject"`
	Resource Resource               `json:"resource"`
	Action   Action                 `json:"action"`
	Context  map[string]interface{} `json:"context,omitempty"`
}

// AccessEvaluationResponse represents a single AuthZEN access evaluation response.
type AccessEvaluationResponse struct {
	Decision bool                   `json:"decision"`
	Context  map[string]interface{} `json:"context,omitempty"`
}

// AccessEvaluationsRequest represents a batched AuthZEN access evaluations request. The top-level
// subject, action, resource and context are defaults; an evaluation that carries its own replaces
// the default for that evaluation.
type AccessEvaluationsRequest struct {
	Subject     Subject                 `json:"subject,omitzero"`
	Action      Action                  `json:"action,omitzero"`
	Resource    Resource                `json:"resource,omitzero"`
	Context     map[string]interface{}  `json:"context,omitempty"`
	Evaluations []AccessEvaluationsItem `json:"evaluations"`
	Options     EvaluationsOptions      `json:"options,omitzero"`
}

// AccessEvaluationsItem is one evaluation of a batched request. A member it leaves out is nil and
// takes the request's top-level default; a member it sends, even an empty one, is used as sent.
type AccessEvaluationsItem struct {
	Subject  *Subject               `json:"subject,omitempty"`
	Resource *Resource              `json:"resource,omitempty"`
	Action   *Action                `json:"action,omitempty"`
	Context  map[string]interface{} `json:"context,omitempty"`
}

// Values of the evaluations_semantic batch option.
const (
	evaluationsSemanticExecuteAll          = "execute_all"
	evaluationsSemanticDenyOnFirstDeny     = "deny_on_first_deny"
	evaluationsSemanticPermitOnFirstPermit = "permit_on_first_permit"
)

// EvaluationsOptions holds the options of a batched access evaluations request.
type EvaluationsOptions struct {
	EvaluationsSemantic string `json:"evaluations_semantic,omitempty"`
}

// AccessEvaluationsResponse represents a batched AuthZEN access evaluations response.
type AccessEvaluationsResponse struct {
	Evaluations []AccessEvaluationResponse `json:"evaluations"`
}

// AccessActionSearchRequest represents an AuthZEN action search request.
type AccessActionSearchRequest struct {
	Subject  Subject                `json:"subject"`
	Resource Resource               `json:"resource"`
	Context  map[string]interface{} `json:"context,omitempty"`
}

// AccessSearchResponse represents an AuthZEN search response.
type AccessSearchResponse struct {
	Results []Action `json:"results"`
}

// MetadataResponse represents AuthZEN PDP metadata.
type MetadataResponse struct {
	PolicyDecisionPoint       string `json:"policy_decision_point"`
	AccessEvaluationEndpoint  string `json:"access_evaluation_endpoint"`
	AccessEvaluationsEndpoint string `json:"access_evaluations_endpoint,omitempty"`
	SearchActionEndpoint      string `json:"search_action_endpoint,omitempty"`
}
