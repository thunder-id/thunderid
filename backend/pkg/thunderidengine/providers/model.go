// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package providers provides models for the providers module.
//
//nolint:lll
package providers

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"time"

	gocrypto "crypto"

	"gopkg.in/yaml.v3"

	"github.com/thunder-id/thunderid/internal/system/cmodels"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// DeviceVerificationResult contains trusted request data returned after a Device Grant user code check.
type DeviceVerificationResult struct {
	InvalidCode                   bool
	ApplicationID                 string
	AuthID                        string
	RequestedPermissions          string
	ResourceServerIdentifier      string
	RequiredOptionalAttributes    string
	UserAttributesCacheTTLSeconds int64
	// ClientIP and ClientUserAgent name the client that requested the device code.
	ClientIP        string
	ClientUserAgent string
}

// LanguageTranslationsResponse represents all translations for a language, organized by namespace.
type LanguageTranslationsResponse struct {
	Language     string                       `json:"language"`
	TotalResults int                          `json:"totalResults,omitempty"`
	Translations map[string]map[string]string `json:"translations"`
}

// DesignResponse represents the response body for design resolve operations.
type DesignResponse struct {
	Theme  json.RawMessage `json:"theme,omitempty"`
	Layout json.RawMessage `json:"layout,omitempty"`
}

// OrganizationUnit is the runtime view of an organization unit: its identity and the branding the
// OAuth and flow layers render. The management model, with its REST, YAML and persistence
// representations, belongs to the organization unit service.
type OrganizationUnit struct {
	ID string
	// Parent is the ID of the parent organization unit. It is empty only for a root organization unit.
	Parent          string
	Handle          string
	Name            string
	Description     string
	LogoURL         string
	TosURI          string
	PolicyURI       string
	CookiePolicyURI string
}

// OrganizationUnitRequestWithID is the runtime request for provisioning an organization unit. ID
// may be left empty for the provider to generate one; the flow engine does not set it.
type OrganizationUnitRequestWithID struct {
	ID          string
	Handle      string
	Name        string
	Description string
	Parent      *string
}

// OrganizationUnitListResponse is a page of organization units. The runtime reads TotalResults to
// decide whether a unit has children; the remaining fields describe the page.
type OrganizationUnitListResponse struct {
	TotalResults      int
	StartIndex        int
	Count             int
	OrganizationUnits []OrganizationUnitBasic
}

// OrganizationUnitBasic identifies an organization unit within a list response.
type OrganizationUnitBasic struct {
	ID          string
	Handle      string
	Name        string
	Description string
}

// ResourceServerType represents the type of a resource server.
type ResourceServerType string

const (
	// ResourceServerTypeAPI represents an API resource server.
	ResourceServerTypeAPI ResourceServerType = "API"
	// ResourceServerTypeMCP represents an MCP resource server.
	ResourceServerTypeMCP ResourceServerType = "MCP"
	// ResourceServerTypeCustom represents a custom resource server.
	ResourceServerTypeCustom ResourceServerType = "CUSTOM"
)

// supportedResourceServerTypes lists all the supported resource server types.
var supportedResourceServerTypes = []ResourceServerType{
	ResourceServerTypeAPI,
	ResourceServerTypeMCP,
	ResourceServerTypeCustom,
}

// IsValid reports whether the resource server type is one of the supported values.
func (t ResourceServerType) IsValid() bool {
	for _, supported := range supportedResourceServerTypes {
		if t == supported {
			return true
		}
	}
	return false
}

// ActionKind discriminates MCP primitives stored as actions.
type ActionKind string

const (
	// ActionKindTool represents an MCP tool.
	ActionKindTool ActionKind = "tool"
	// ActionKindResource represents an MCP resource.
	ActionKindResource ActionKind = "resource"
)

// supportedActionKinds lists all the supported action kinds.
var supportedActionKinds = []ActionKind{
	ActionKindTool,
	ActionKindResource,
}

// IsValid reports whether the action kind is one of the supported values.
func (k ActionKind) IsValid() bool {
	for _, supported := range supportedActionKinds {
		if k == supported {
			return true
		}
	}
	return false
}

// Consolidated resource models for YAML parsing, processing, and service layer
// These models use:
// - yaml tags for YAML parsing (serialize/deserialize)
// - json tags for many fields (e.g., in Action, Resource, ResourceServer) for service/API use
// - Computed/internal fields marked with json:"-" and yaml:"-" as appropriate

// Action represents an action in both declarative resources and service layer.
type Action struct {
	ID          string `yaml:"-"                     json:"-"` // Set when retrieved from database
	Name        string `yaml:"name"                  json:"name"`
	Handle      string `yaml:"handle"                json:"handle"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
	Permission  string `yaml:"-"                     json:"-"` // Computed permission string, not serialized to YAML
	// Kind is empty ("") for API/CUSTOM actions; "tool"|"resource" for MCP actions.
	Kind ActionKind `yaml:"kind,omitempty" json:"-"`
}

// Resource represents a resource in both declarative resources and service layer.
type Resource struct {
	ID           string   `yaml:"-"                     json:"-"` // Set when retrieved from database
	Name         string   `yaml:"name"                  json:"name"`
	Handle       string   `yaml:"handle"                json:"handle"`
	Description  string   `yaml:"description,omitempty" json:"description,omitempty"`
	Parent       *string  `yaml:"-"                     json:"-"`                // Resolved parent ID
	ParentHandle string   `yaml:"parent,omitempty"      json:"parent,omitempty"` // Parent reference; the parent's full path once processed
	Permission   string   `yaml:"-"                     json:"-"`                // Computed permission string
	Actions      []Action `yaml:"actions,omitempty"     json:"actions,omitempty"`
}

// ResourceServer represents a resource server in both declarative resources and service layer.
type ResourceServer struct {
	ID          string             `yaml:"id"                    json:"-"`
	Name        string             `yaml:"name"                  json:"name"`
	Description string             `yaml:"description,omitempty" json:"description,omitempty"`
	Identifier  string             `yaml:"identifier"            json:"identifier"`
	Type        ResourceServerType `yaml:"type,omitempty"        json:"type,omitempty"`
	OUID        string             `yaml:"ouId,omitempty"        json:"ouId"`
	OUHandle    string             `yaml:"ouHandle,omitempty"    json:"-"`
	ProjectID   string             `yaml:"projectId,omitempty"   json:"projectId,omitempty"`
	Delimiter   string             `yaml:"delimiter,omitempty"   json:"delimiter,omitempty"   yamlfmt:"quoted"`
	// HierarchicalPermissions enables parent-to-descendant permission inheritance. Defaults to false.
	HierarchicalPermissions bool                      `yaml:"hierarchicalPermissions,omitempty" json:"hierarchicalPermissions,omitempty"`
	AuthorizationEngine     AuthorizationEngineConfig `yaml:"authorizationEngine,omitempty" json:"authorizationEngine,omitempty"`
	IsReadOnly              bool                      `yaml:"-"                     json:"-"`
	Actions                 []Action                  `yaml:"actions,omitempty"     json:"actions,omitempty"`
	Resources               []Resource                `yaml:"resources,omitempty"   json:"resources,omitempty"`
	// IsOwnedByOU says, on a read, whether the organization unit the resource server is read in owns it rather than
	// having it shared with it. A list that is not narrowed to an organization unit leaves it unset.
	IsOwnedByOU *bool `yaml:"-" json:"-"`
}

// AuthorizationEngineTypeAuthZENPDP identifies the AuthZEN PDP authorization engine.
const AuthorizationEngineTypeAuthZENPDP = "authzen_pdp"

// AuthorizationEngineTypeRBAC identifies the default role-based authorization engine.
const AuthorizationEngineTypeRBAC = "rbac"

// AuthorizationEngineConfig selects the authorization engine for a resource server.
type AuthorizationEngineConfig struct {
	Type       string                        `yaml:"type,omitempty"       json:"type,omitempty"`
	Properties AuthorizationEngineProperties `yaml:"properties,omitempty" json:"properties,omitempty"`
}

// IsZero reports whether no authorization engine is configured.
func (c AuthorizationEngineConfig) IsZero() bool {
	return c.Type == "" && c.Properties.PDPConnectionID == ""
}

// AuthorizationEngineProperties configures the selected authorization engine.
type AuthorizationEngineProperties struct {
	PDPConnectionID string `yaml:"pdpConnectionId,omitempty" json:"pdpConnectionId,omitempty"`
}

// CompleteFlowDefinition represents a complete flow definition with all details.
type CompleteFlowDefinition struct {
	ID            string                  `json:"id"                      yaml:"id"                     jsonschema:"Unique identifier of the flow. UUID format."`
	Handle        string                  `json:"handle"                  yaml:"handle"                 jsonschema:"URL-friendly handle for the flow."`
	Name          string                  `json:"name"                    yaml:"name"                   jsonschema:"Display name of the flow."`
	FlowType      FlowType                `json:"flowType"                yaml:"flowType"               jsonschema:"Type of flow (AUTHENTICATION or REGISTRATION)."`
	ActiveVersion int                     `json:"activeVersion,omitempty" yaml:"activeVersion"          jsonschema:"Current active version number of the flow."`
	Interceptors  []InterceptorDefinition `json:"interceptors,omitempty"  yaml:"interceptors,omitempty" jsonschema:"Interceptor declarations for cross-cutting concerns."`
	Nodes         []NodeDefinition        `json:"nodes,omitempty"         yaml:"nodes"                  jsonschema:"List of nodes defining the flow logic."`
	CreatedAt     string                  `json:"createdAt,omitempty"     yaml:"createdAt"              jsonschema:"Timestamp when the flow was created."`
	UpdatedAt     string                  `json:"updatedAt,omitempty"     yaml:"updatedAt"              jsonschema:"Timestamp when the flow was last updated."`
	IsReadOnly    bool                    `json:"isReadOnly"              yaml:"isReadOnly"             jsonschema:"Whether the flow is immutable (declarative)."`
	OUID          string                  `json:"ouId"                    yaml:"ouId,omitempty"         jsonschema:"Organization unit that owns this flow."`
	OUHandle      string                  `json:"-"                       yaml:"ouHandle,omitempty"`
	ProjectID     string                  `json:"projectId,omitempty"     yaml:"projectId,omitempty"    jsonschema:"Project the flow belongs to."`
}

// InterceptorDefinition describes how an interceptor is declared in the flow definition.
type InterceptorDefinition struct {
	Name       string                 `json:"name"`
	Mode       InterceptorMode        `json:"mode"`
	Scope      InterceptorScope       `json:"scope,omitempty"`
	ApplyTo    []string               `json:"applyTo,omitempty"`
	Properties map[string]interface{} `json:"properties,omitempty"`
}

// NodeLayout represents the layout information for a node in the flow composer UI.
type NodeLayout struct {
	Size     *NodeSize     `json:"size,omitempty"     yaml:"size,omitempty"     jsonschema:"Dimensions of the node."`
	Position *NodePosition `json:"position,omitempty" yaml:"position,omitempty" jsonschema:"Coordinates of the node on the canvas."`
}

// NodeSize represents the dimensions of a node.
type NodeSize struct {
	Width  float64 `json:"width"  yaml:"width"  jsonschema:"Width of the node in pixels."`
	Height float64 `json:"height" yaml:"height" jsonschema:"Height of the node in pixels."`
}

// NodePosition represents the position of a node on the canvas.
type NodePosition struct {
	X float64 `json:"x" yaml:"x" jsonschema:"X-coordinate of the node."`
	Y float64 `json:"y" yaml:"y" jsonschema:"Y-coordinate of the node."`
}

// NodeDefinition represents a single node in a flow definition.
type NodeDefinition struct {
	ID           string                   `json:"id"                     yaml:"id"                     jsonschema:"Unique node identifier within the flow. Example: 'start', 'username-password', 'end'"`
	Type         string                   `json:"type"                   yaml:"type"                   jsonschema:"Node type: 'START' (entry point), 'END' (exit point), 'TASK_EXECUTION' (backend logic), 'PROMPT' (user input), 'CALL' (invoke another flow), or 'VARIABLES' (declares the flow's variables and resolves them, showing nothing to the user)"`
	Layout       *NodeLayout              `json:"layout,omitempty"       yaml:"layout,omitempty"       jsonschema:"Optional UI layout information for flow composer (position and size on canvas)"`
	Meta         interface{}              `json:"meta,omitempty"         yaml:"meta,omitempty"         jsonschema:"Optional metadata. For PROMPT nodes, must include 'components' array for UI rendering. See existing flows for examples."`
	Prompts      []PromptDefinition       `json:"prompts,omitempty"      yaml:"prompts,omitempty"      jsonschema:"For PROMPT nodes: defines user inputs and actions. Each prompt has inputs (form fields) and an action (what happens on submit)."`
	Inputs       []VariableDefinition     `json:"inputs,omitempty"       yaml:"inputs,omitempty"       jsonschema:"For VARIABLES nodes only: the variables the flow declares. Each has a type, a default and optionally the rules a value has to meet."`
	Variant      NodeVariant              `json:"variant,omitempty"      yaml:"variant,omitempty"      jsonschema:"Optional PROMPT node variant. Use 'LOGIN_OPTIONS' to enable login option filtering on this node."`
	Next         string                   `json:"next,omitempty"         yaml:"next,omitempty"         jsonschema:"For display-only PROMPT nodes: ID of the next node. Mutually exclusive with 'prompts'."`
	Message      string                   `json:"message,omitempty"      yaml:"message,omitempty"      jsonschema:"For display-only PROMPT nodes: textual message for non-verbose mode."`
	Properties   map[string]interface{}   `json:"properties,omitempty"   yaml:"properties,omitempty"   jsonschema:"Optional node-specific properties for configuration"`
	Executor     *ExecutorDefinition      `json:"executor,omitempty"     yaml:"executor,omitempty"     jsonschema:"For TASK_EXECUTION nodes: defines which executor to run (e.g., 'UsernamePasswordAuthenticator', 'OTPGenerator')"`
	OnSuccess    string                   `json:"onSuccess,omitempty"    yaml:"onSuccess,omitempty"    jsonschema:"ID of the next node to execute on successful completion"`
	OnFailure    string                   `json:"onFailure,omitempty"    yaml:"onFailure,omitempty"    jsonschema:"ID of the next node to execute on failure"`
	OnIncomplete string                   `json:"onIncomplete,omitempty" yaml:"onIncomplete,omitempty" jsonschema:"For TASK_EXECUTION nodes: ID of the PROMPT node to forward to when user input is required."`
	Condition    *ConditionDefinition     `json:"condition,omitempty"    yaml:"condition,omitempty"    jsonschema:"Optional condition to determine if this node should execute"`
	Flow         *FlowReferenceDefinition `json:"flow,omitempty"       yaml:"flow,omitempty"         jsonschema:"For CALL nodes: identifies the target flow to invoke by its ID."`
}

// FlowReferenceDefinition identifies the target flow for a CALL node.
type FlowReferenceDefinition struct {
	Ref string `json:"ref" yaml:"ref" jsonschema:"ID of the flow to invoke."`
}

type nodeDefinitionAlias NodeDefinition

// MarshalYAML implements custom YAML marshaling for NodeDefinition.
// It converts the Meta interface{} field to a JSON-encoded string for proper serialization.
func (nd *NodeDefinition) MarshalYAML() (interface{}, error) {
	alias := nodeDefinitionAlias(*nd)

	if alias.Meta == nil {
		return alias, nil
	}

	metaJSON, err := json.Marshal(alias.Meta)
	if err != nil {
		return nil, err
	}

	alias.Meta = string(metaJSON)

	return alias, nil
}

// UnmarshalYAML implements custom YAML unmarshaling for NodeDefinition.
// It parses the Meta field from a JSON-encoded string back to interface{}.
func (nd *NodeDefinition) UnmarshalYAML(value *yaml.Node) error {
	var alias nodeDefinitionAlias

	if err := value.Decode(&alias); err != nil {
		return err
	}

	*nd = NodeDefinition(alias)

	if metaStr, ok := nd.Meta.(string); ok && metaStr != "" {
		var metaData interface{}
		if err := json.Unmarshal([]byte(metaStr), &metaData); err != nil {
			return nil
		}
		nd.Meta = metaData
	}

	return nil
}

// InputDefinition represents an input parameter for a node.
type InputDefinition struct {
	Ref          string                     `json:"ref,omitempty"        yaml:"ref,omitempty"        jsonschema:"Reference ID for the input."`
	Type         string                     `json:"type"                 yaml:"type"                 jsonschema:"Input type (e.g., 'text', 'password', 'email')."`
	Identifier   string                     `json:"identifier"           yaml:"identifier"           jsonschema:"Field identifier or name."`
	Required     bool                       `json:"required"             yaml:"required"             jsonschema:"Whether this input is mandatory."`
	OneTimeUse   bool                       `json:"oneTimeUse,omitempty" yaml:"oneTimeUse,omitempty" jsonschema:"When true, the input is removed from the flow context after being consumed. Supported on executor inputs only."`
	DefaultValue string                     `json:"defaultValue,omitempty" yaml:"defaultValue,omitempty" jsonschema:"Value the flow supplies for the input when it has none. On a prompt input the person still sees it, prefilled. For a constant input, the fixed value."`
	Constant     bool                       `json:"constant,omitempty"   yaml:"constant,omitempty"   jsonschema:"When true, DefaultValue always replaces any existing value for this input. Supported on executor inputs only and requires a non-empty DefaultValue."`
	Validation   []ValidationRuleDefinition `json:"validation,omitempty" yaml:"validation,omitempty" jsonschema:"Server-enforced validation rules applied to the submitted value."`
}

// VariableDefinition declares one variable of a flow. It is described in the vocabulary of a prompt's inputs: an
// identifier, a type and validation rules, with the options of a select. Because a variable always has a value, it also
// has a default, and it can bound a number or name the kind of connection it takes.
type VariableDefinition struct {
	Identifier      string                     `json:"identifier"                yaml:"identifier"                jsonschema:"Name of the variable, which a '{{var(name)}}' placeholder uses. Starts with a letter and holds letters, digits and underscores."`
	Type            string                     `json:"type"                      yaml:"type"                      jsonschema:"Input type: 'TEXT_INPUT', 'EMAIL_INPUT', 'PHONE_INPUT', 'NUMBER_INPUT', 'DATE_INPUT', 'BOOLEAN_INPUT', 'SELECT' or 'CONNECTION_SELECT'."`
	Label           string                     `json:"label,omitempty"           yaml:"label,omitempty"           jsonschema:"Human-readable name shown where a value is set."`
	Description     string                     `json:"description,omitempty"     yaml:"description,omitempty"     jsonschema:"What the variable is for."`
	DefaultValue    interface{}                `json:"defaultValue"              yaml:"defaultValue"              jsonschema:"The value the variable has until another is set. Required, and has to be valid for the type."`
	Validation      []ValidationRuleDefinition `json:"validation,omitempty"      yaml:"validation,omitempty"      jsonschema:"Rules a text value has to meet: 'regex', 'minLength' and 'maxLength'."`
	Options         []interface{}              `json:"options,omitempty"         yaml:"options,omitempty"         jsonschema:"For a 'SELECT': the values it can take. All booleans make the variable a boolean, all numbers a number, anything else a string."`
	Min             *float64                   `json:"min,omitempty"             yaml:"min,omitempty"             jsonschema:"For a 'NUMBER_INPUT': the lowest value."`
	Max             *float64                   `json:"max,omitempty"             yaml:"max,omitempty"             jsonschema:"For a 'NUMBER_INPUT': the highest value."`
	Category        string                     `json:"category,omitempty"        yaml:"category,omitempty"        jsonschema:"For a 'CONNECTION_SELECT': the kind of connection it takes, such as 'IDENTITY_PROVIDER'."`
	ConnectionTypes []string                   `json:"connectionTypes,omitempty" yaml:"connectionTypes,omitempty" jsonschema:"For a 'CONNECTION_SELECT': limits it to these vendors, such as 'google'."`
}

// ValidationRuleDefinition represents a single validation constraint on an input.
// Type is one of "regex", "minLength", or "maxLength"; Value holds the constraint
// parameter (string for regex, number for length types); Message is an i18n key or
// literal string returned in fieldErrors when the rule fails.
type ValidationRuleDefinition struct {
	Type    string      `json:"type"              yaml:"type"              jsonschema:"Rule type: 'regex', 'minLength', or 'maxLength'."`
	Value   interface{} `json:"value"             yaml:"value"             jsonschema:"Constraint value: regex pattern (string) or length (number)."`
	Message string      `json:"message,omitempty" yaml:"message,omitempty" jsonschema:"i18n key or literal message returned when the rule fails."`
}

// ActionDefinition represents an action to be executed by a node.
type ActionDefinition struct {
	Ref      string `json:"ref"            yaml:"ref"            jsonschema:"Reference ID for the action."`
	Type     string `json:"type,omitempty" yaml:"type,omitempty" jsonschema:"Action type. Forwarded to next executor to determine the action to take."`
	NextNode string `json:"nextNode"       yaml:"nextNode"       jsonschema:"ID of the node to transition to when this action is taken."`
}

// PromptDefinition groups inputs with an action for prompt nodes.
type PromptDefinition struct {
	Inputs []InputDefinition `json:"inputs,omitempty" yaml:"inputs,omitempty" jsonschema:"List of input fields shown to the user."`
	Action *ActionDefinition `json:"action,omitempty" yaml:"action,omitempty" jsonschema:"Action to take upon submission."`
}

// ExecutorDefinition represents the executor configuration for a node.
type ExecutorDefinition struct {
	Name   string            `json:"name"             yaml:"name"             jsonschema:"Name of the executor (e.g., 'UsernamePasswordAuthenticator')."`
	Mode   string            `json:"mode,omitempty"   yaml:"mode,omitempty"   jsonschema:"Execution mode or configuration."`
	Inputs []InputDefinition `json:"inputs,omitempty" yaml:"inputs,omitempty" jsonschema:"Static inputs or configuration parameters for the executor."`
}

// ConditionDefinition represents a condition for node execution.
type ConditionDefinition struct {
	Key    string `json:"key"    yaml:"key"    jsonschema:"Attribute key to check."`
	Value  string `json:"value"  yaml:"value"  jsonschema:"Value to match."`
	OnSkip string `json:"onSkip" yaml:"onSkip" jsonschema:"Node ID to skip to if condition is not met."`
}

// AuthnMetadata contains metadata for authentication.
type AuthnMetadata struct {
	RuntimeMetadata map[string][]string `json:"runtimeMetadata,omitempty"`
	// DeferSync asks the authn provider manager not to sync a federated sign-in to the account holding its
	// link yet, and to keep it pending for a later authentication by entity ID instead. Providers ignore it.
	DeferSync bool `json:"deferSync,omitempty"`
	// Created marks the authentication of an entity the flow has just created.
	Created bool `json:"created,omitempty"`
}

// AuthenticatedClaims holds claims produced by an authentication mechanism.
type AuthenticatedClaims map[string]interface{}

// AuthnResult represents the result of an authentication attempt.
type AuthnResult struct {
	AuthenticatedClaims AuthenticatedClaims `json:"authenticatedClaims,omitempty"`
	// EntityReferenceToken can be nil, iff entity reference is included
	EntityReferenceToken any              `json:"entityReferenceToken"`
	EntityReference      *EntityReference `json:"entityReference,omitempty"`
	// AttributeToken can be nil, iff attribute values are included
	AttributeToken any                 `json:"attributeToken"`
	Attributes     *AttributesResponse `json:"attributes,omitempty"`
	// FederatedIdentity is the federated sign-in the provider verified, if any. The authn provider manager
	// syncs it to the account holding its link.
	FederatedIdentity *FederatedIdentity `json:"federatedIdentity,omitempty"`
}

// FederatedIdentity is a federated sign-in an authn provider verified.
type FederatedIdentity struct {
	IdpID string `json:"idpId"`
	Sub   string `json:"sub"`
	// Claims holds the raw claims from the identity provider, before mapping.
	Claims map[string]interface{} `json:"claims,omitempty"`
}

// AssuranceMetadataResponse contains assurance metadata for an attribute.
type AssuranceMetadataResponse struct {
	IsVerified bool `json:"isVerified"`
	// this should be the key of the corresponding verification response in the verifications map
	VerificationID string `json:"verificationId,omitempty"`
}

// VerificationResponse contains verification details for an attribute.
type VerificationResponse struct {
	TrustFramework      string `json:"trustFramework,omitempty"`
	Time                string `json:"time,omitempty"`
	VerificationProcess string `json:"verificationProcess,omitempty"`
}

// RequestedAttributes contains the requested attributes and verifications.
type RequestedAttributes struct {
	Attributes    map[string]*AttributeMetadataRequest `json:"attributes,omitempty"`
	Verifications map[string]*VerificationRequest      `json:"verifications,omitempty"`
}

// AttributeMetadataRequest contains metadata request details for an attribute.
type AttributeMetadataRequest struct {
	GenericMetadataRequest   *GenericMetadataRequest   `json:"genericMetadataRequest,omitempty"`
	AssuranceMetadataRequest *AssuranceMetadataRequest `json:"assuranceMetadataRequest,omitempty"`
}

// GenericMetadataRequest contains generic metadata request details.
type GenericMetadataRequest struct {
	Essential bool     `json:"essential,omitempty"`
	Value     string   `json:"value,omitempty"`
	Values    []string `json:"values,omitempty"`
}

// GenericTimeMetadataRequest extends GenericMetadataRequest with time-related metadata.
type GenericTimeMetadataRequest struct {
	GenericMetadataRequest
	MaxAge *int `json:"maxAge,omitempty"`
}

// AssuranceMetadataRequest contains assurance metadata request details.
type AssuranceMetadataRequest struct {
	ShouldVerify bool `json:"shouldVerify,omitempty"`
	// this should be the key of the corresponding verification request in the verifications map
	VerificationID string `json:"verificationId,omitempty"`
}

// VerificationRequest contains verification request details.
type VerificationRequest struct {
	TrustFramework      *GenericMetadataRequest     `json:"trustFramework,omitempty"`
	VerificationProcess *GenericMetadataRequest     `json:"verificationProcess,omitempty"`
	Time                *GenericTimeMetadataRequest `json:"time,omitempty"`
}

// AttributesResponse contains the response with attributes and verifications.
type AttributesResponse struct {
	Attributes    map[string]*AttributeResponse    `json:"attributes,omitempty"`
	Verifications map[string]*VerificationResponse `json:"verifications,omitempty"`
}

// AttributeResponse contains the response for an attribute with its value and assurance metadata.
type AttributeResponse struct {
	Value                     interface{}                `json:"value,omitempty"`
	AssuranceMetadataResponse *AssuranceMetadataResponse `json:"assuranceMetadataResponse,omitempty"`
}

// EntityReference contains the reference to an entity.
type EntityReference struct {
	EntityID       string `json:"entityId"`
	EntityCategory string `json:"entityCategory"`
	EntityType     string `json:"entityType"`
	OUID           string `json:"ouId"`
}

// LinkCandidates are the entities an identity's account-linking attributes matched, sorted by id,
// with the matched values keyed by local attribute name.
type LinkCandidates struct {
	EntityIDs         []string
	EntityTypes       []string
	MatchedAttributes map[string]string
}

// GetAttributesMetadata holds metadata used when retrieving entity attributes.
type GetAttributesMetadata struct {
	Locale          string              `json:"locale"`
	RuntimeMetadata map[string][]string `json:"runtimeMetadata,omitempty"`
}

// AuthState is the per-provider authentication state held inside an AuthUser.
// EntityReferenceToken and EntityReference are mutually exclusive (one is nil
// while the other carries the value); same for AttributeToken and Attributes.
type AuthState struct {
	EntityReferenceToken any                 `json:"entityReferenceToken"`
	EntityReference      *EntityReference    `json:"entityReference,omitempty"`
	AttributeToken       any                 `json:"attributeToken"`
	Attributes           *AttributesResponse `json:"attributes,omitempty"`
	// PendingIdentity is a federated sign-in the authn provider manager has not synced yet, kept until a
	// deferred sync uses it up. Resolving the entity reference or the attributes leaves it unchanged.
	PendingIdentity *FederatedIdentity `json:"pendingIdentity,omitempty"`
}

// AuthUser accumulates per-provider authentication state produced during flow execution.
// State is keyed by provider name; the meaning of each key is policy owned by the
// authn provider manager.
type AuthUser struct {
	state map[string]AuthState
}

// IsAuthenticated reports whether every per-provider state held by this AuthUser
// has both an entity-reference side and an attribute side populated. Returns false
// when no state has been recorded.
func (a AuthUser) IsAuthenticated() bool {
	if len(a.state) == 0 {
		return false
	}
	for _, s := range a.state {
		if (s.EntityReference == nil && s.EntityReferenceToken == nil) ||
			(s.Attributes == nil && s.AttributeToken == nil) {
			return false
		}
	}
	return true
}

// ProviderNames returns the sorted list of provider names that have recorded state.
func (a AuthUser) ProviderNames() []string {
	if len(a.state) == 0 {
		return nil
	}
	names := make([]string, 0, len(a.state))
	for name := range a.state {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// StateFor returns the authentication state recorded for the named provider.
// The second return value reports whether the named provider has any state.
func (a AuthUser) StateFor(name string) (AuthState, bool) {
	s, ok := a.state[name]
	return s, ok
}

// SetStateFor records (or replaces) the authentication state for the named provider.
func (a *AuthUser) SetStateFor(name string, s AuthState) {
	if a.state == nil {
		a.state = make(map[string]AuthState)
	}
	a.state[name] = s
}

// MarshalJSON implements json.Marshaler. AuthUser is serialized as a per-provider
// envelope: a map of provider name to AuthState. A zero AuthUser marshals to `{}`.
func (a *AuthUser) MarshalJSON() ([]byte, error) {
	if a.state == nil {
		return []byte("{}"), nil
	}
	return json.Marshal(a.state)
}

// UnmarshalJSON implements json.Unmarshaler. Expects the per-provider envelope shape.
func (a *AuthUser) UnmarshalJSON(b []byte) error {
	var state map[string]AuthState
	if err := json.Unmarshal(b, &state); err != nil {
		return err
	}
	a.state = state
	return nil
}

// OAuthClient is the resolved runtime view.
type OAuthClient struct {
	ID                                 string                  `yaml:"id,omitempty"`
	OUID                               string                  `yaml:"ouId,omitempty"`
	ClientID                           string                  `yaml:"clientId,omitempty"`
	RedirectURIs                       []string                `yaml:"redirectUris,omitempty"`
	PostLogoutRedirectURIs             []string                `yaml:"postLogoutRedirectUris,omitempty"`
	BackchannelLogoutURI               string                  `yaml:"backchannelLogoutUri,omitempty"`
	GrantTypes                         []GrantType             `yaml:"grantTypes,omitempty"`
	ResponseTypes                      []ResponseType          `yaml:"responseTypes,omitempty"`
	TokenEndpointAuthMethod            TokenEndpointAuthMethod `yaml:"tokenEndpointAuthMethod,omitempty"`
	PKCERequired                       bool                    `yaml:"pkceRequired,omitempty"`
	PublicClient                       bool                    `yaml:"publicClient,omitempty"`
	RequirePushedAuthorizationRequests bool                    `yaml:"requirePushedAuthorizationRequests,omitempty"`
	DPoPBoundAccessTokens              bool                    `yaml:"dpopBoundAccessTokens,omitempty"`
	IncludeActClaim                    bool                    `yaml:"includeActClaim,omitempty"`
	ClientIDMetadataDocument           bool                    `yaml:"clientIdMetadataDocument,omitempty"`
	EntityCategory                     EntityCategory          `yaml:"entityCategory,omitempty"`
	Token                              *OAuthTokenConfig       `yaml:"token,omitempty"`
	Scopes                             []string                `yaml:"scopes,omitempty"`
	UserInfo                           *UserInfoConfig         `yaml:"userInfo,omitempty"`
	ScopeClaims                        map[string][]string     `yaml:"scopeClaims,omitempty"`
	Certificate                        *Certificate            `yaml:"certificate,omitempty"`
	AcrValues                          []string                `yaml:"acrValues,omitempty"`
	// Rules are the runtime rules the actor provider resolves for the client. Never serialized.
	Rules ClientRules `yaml:"-" json:"-"`
}

// OAuthTokenConfig wraps access and ID token configs.
type OAuthTokenConfig struct {
	AccessToken  *AccessTokenConfig  `json:"accessToken,omitempty"  yaml:"accessToken,omitempty"  jsonschema:"Access token configuration."`
	IDToken      *IDTokenConfig      `json:"idToken,omitempty"      yaml:"idToken,omitempty"      jsonschema:"ID token configuration."`
	RefreshToken *RefreshTokenConfig `json:"refreshToken,omitempty" yaml:"refreshToken,omitempty" jsonschema:"Refresh token configuration."`
	IDJAG        *IDJAGConfig        `json:"idJag,omitempty"        yaml:"idJag,omitempty"        jsonschema:"Identity Assertion Authorization Grant (ID-JAG) configuration."`
}

// IDJAGConfig is the Identity Assertion Authorization Grant (ID-JAG) configuration. Enabled must be
// true and AllowedAudiences must be non-empty for the application to request ID-JAGs via token
// exchange.
type IDJAGConfig struct {
	Enabled          bool     `json:"enabled"                    yaml:"enabled"                    jsonschema:"Enable ID-JAG issuance for this application."`
	AllowedAudiences []string `json:"allowedAudiences,omitempty" yaml:"allowedAudiences,omitempty" jsonschema:"Resource authorization server identifiers for which this application may request ID-JAGs."`
	ValidityPeriod   int64    `json:"validityPeriod,omitempty"   yaml:"validityPeriod,omitempty"   jsonschema:"Validity period of an issued ID-JAG in seconds. Defaults to 300 when unset."`
}

// AccessTokenConfig is the access token configuration, split by token subject: an end user
// (UserConfig) or the OAuth client itself, issued only via the client_credentials grant
// (ClientConfig).
type AccessTokenConfig struct {
	UserConfig      *AccessTokenSubConfig `json:"userConfig,omitempty"   yaml:"userConfig,omitempty"   jsonschema:"Access token configuration applied when the token subject is an end user."`
	ClientConfig    *AccessTokenSubConfig `json:"clientConfig,omitempty" yaml:"clientConfig,omitempty" jsonschema:"Access token configuration applied when the token subject is the OAuth client itself, issued only via the client_credentials grant."`
	DefaultAudience string                `json:"defaultAudience,omitempty" yaml:"defaultAudience,omitempty" jsonschema:"Audience for access tokens not bound to a resource server (OIDC-only or scopeless requests). Falls back to the client_id when empty."`
}

// AccessTokenSubConfig holds the validity period and attribute selection for one access
// token subject type (user or client).
type AccessTokenSubConfig struct {
	ValidityPeriod int64    `json:"validityPeriod,omitempty" yaml:"validityPeriod,omitempty" jsonschema:"Access token validity period in seconds."`
	Attributes     []string `json:"attributes,omitempty"     yaml:"attributes,omitempty"     jsonschema:"Attributes to embed in the access token."`
}

// ValidityPeriodOrZero returns the configured validity period, or 0 when the sub-config is unset.
func (c *AccessTokenSubConfig) ValidityPeriodOrZero() int64 {
	if c == nil {
		return 0
	}
	return c.ValidityPeriod
}

// IDTokenConfig is the ID token configuration.
type IDTokenConfig struct {
	ValidityPeriod int64               `json:"validityPeriod,omitempty" yaml:"validityPeriod,omitempty" jsonschema:"ID token validity period in seconds."`
	UserAttributes []string            `json:"userAttributes,omitempty" yaml:"userAttributes,omitempty" jsonschema:"User attributes to embed in the ID token. Identity assertions (ID-JAG) also carry the ones the ID token holds, except roles and groups."`
	ResponseType   IDTokenResponseType `json:"responseType,omitempty"   yaml:"responseType,omitempty"   jsonschema:"ID token response type (JWT, JWE, NESTED_JWT). Defaults to JWT."`
	SigningAlg     string              `json:"signingAlg,omitempty"     yaml:"signingAlg,omitempty"     jsonschema:"JWS algorithm used to sign the ID token. Defaults to the server's preferred signing key algorithm."`
	EncryptionAlg  string              `json:"encryptionAlg,omitempty"  yaml:"encryptionAlg,omitempty"  jsonschema:"JWE key-management algorithm. Required when responseType is JWE or NESTED_JWT."`
	EncryptionEnc  string              `json:"encryptionEnc,omitempty"  yaml:"encryptionEnc,omitempty"  jsonschema:"JWE content-encryption algorithm. Required when responseType is JWE or NESTED_JWT."`
}

// RefreshTokenConfig is the refresh token configuration.
type RefreshTokenConfig struct {
	ValidityPeriod int64 `json:"validityPeriod,omitempty" yaml:"validityPeriod,omitempty" jsonschema:"Refresh token validity period in seconds."`
}

// UserInfoConfig is the user info endpoint configuration.
type UserInfoConfig struct {
	ResponseType   UserInfoResponseType `json:"responseType,omitempty"   yaml:"responseType,omitempty"   jsonschema:"UserInfo response type (JSON, JWS, JWE, NESTED_JWT). Required algorithm fields must match the selected response type."`
	UserAttributes []string             `json:"userAttributes,omitempty" yaml:"userAttributes,omitempty" jsonschema:"User attributes to include in the userinfo response."`
	SigningAlg     string               `json:"signingAlg,omitempty"     yaml:"signingAlg,omitempty"     jsonschema:"JWS algorithm for signed userinfo responses (e.g. RS256)."`
	EncryptionAlg  string               `json:"encryptionAlg,omitempty"  yaml:"encryptionAlg,omitempty"  jsonschema:"JWE key-management algorithm for encrypted userinfo responses (e.g. RSA-OAEP-256)."`
	EncryptionEnc  string               `json:"encryptionEnc,omitempty"  yaml:"encryptionEnc,omitempty"  jsonschema:"JWE content-encryption algorithm (e.g. A256GCM). Required when encryptionAlg is set."`
}

// Certificate is a user-supplied certificate input.
type Certificate struct {
	Type  CertificateType `json:"type,omitempty"  yaml:"type,omitempty"  jsonschema:"Certificate type (PEM, JWK, etc.)."`
	Value string          `json:"value,omitempty" yaml:"value,omitempty" yamlfmt:"quoted" jsonschema:"Certificate value in the format specified by type."`
}

// AttestationConfig holds per-application platform attestation settings used to verify the binary
// identity of a mobile client when it initiates a flow directly over HTTP.
type AttestationConfig struct {
	Android *AndroidAttestationConfig `json:"android,omitempty" yaml:"android,omitempty" jsonschema:"Google Play Integrity attestation configuration for Android clients."`
	Apple   *AppleAttestationConfig   `json:"apple,omitempty"   yaml:"apple,omitempty"   jsonschema:"Apple App Attest attestation configuration for iOS clients."`
	DevMode bool                      `json:"devMode,omitempty" yaml:"devMode,omitempty" jsonschema:"When true, skips the platform-attestation check for a mobile application during direct flow initiation. Disabled by default; enable only for testing or trying out sample/development mobile clients."`
}

// AndroidAttestationConfig holds the Google Play Integrity settings for an Android application.
type AndroidAttestationConfig struct {
	PackageName               string   `json:"packageName,omitempty"               yaml:"packageName,omitempty"               jsonschema:"Android application package name that must match the attested app."`
	CertificateSha256Digests  []string `json:"certificateSha256Digests,omitempty"  yaml:"certificateSha256Digests,omitempty"  jsonschema:"Allowed SHA-256 digests of the app signing certificate. The attested app must match one of these."`
	ServiceAccountCredentials string   `json:"serviceAccountCredentials,omitempty" yaml:"serviceAccountCredentials,omitempty" jsonschema:"Google Cloud service account credentials (JSON) used to call the Play Integrity API. Write-only; never returned in responses."`
}

// AppleAttestationConfig holds the Apple App Attest settings for an iOS application.
type AppleAttestationConfig struct {
	TeamID   string `json:"teamId,omitempty"   yaml:"teamId,omitempty"   jsonschema:"Apple Developer Team ID."`
	BundleID string `json:"bundleId,omitempty" yaml:"bundleId,omitempty" jsonschema:"iOS application bundle identifier that must match the attested app."`
}

// WithoutCredentials returns a deep copy of the attestation config with all write-only secrets
// removed, safe to include in API responses. Returns nil for a nil receiver.
func (c *AttestationConfig) WithoutCredentials() *AttestationConfig {
	if c == nil {
		return nil
	}
	sanitized := &AttestationConfig{DevMode: c.DevMode}
	if c.Android != nil {
		android := *c.Android
		android.ServiceAccountCredentials = ""
		android.CertificateSha256Digests = append([]string(nil), c.Android.CertificateSha256Digests...)
		sanitized.Android = &android
	}
	if c.Apple != nil {
		apple := *c.Apple
		sanitized.Apple = &apple
	}
	return sanitized
}

// OAuthProfile is the persistence shape (OAUTH_PROFILE JSONB column).
type OAuthProfile struct {
	RedirectURIs                       []string            `json:"redirectUris"`
	PostLogoutRedirectURIs             []string            `json:"postLogoutRedirectUris,omitempty"`
	BackchannelLogoutURI               string              `json:"backchannelLogoutUri,omitempty"`
	GrantTypes                         []string            `json:"grantTypes"`
	ResponseTypes                      []string            `json:"responseTypes"`
	TokenEndpointAuthMethod            string              `json:"tokenEndpointAuthMethod"`
	PKCERequired                       bool                `json:"pkceRequired"`
	PublicClient                       bool                `json:"publicClient"`
	RequirePushedAuthorizationRequests bool                `json:"requirePushedAuthorizationRequests"`
	DPoPBoundAccessTokens              bool                `json:"dpopBoundAccessTokens"`
	IncludeActClaim                    bool                `json:"includeActClaim"`
	ClientIDMetadataDocument           bool                `json:"clientIdMetadataDocument,omitempty"`
	Token                              *OAuthTokenConfig   `json:"token,omitempty"`
	Scopes                             []string            `json:"scopes,omitempty"`
	UserInfo                           *UserInfoConfig     `json:"userInfo,omitempty"`
	ScopeClaims                        map[string][]string `json:"scopeClaims,omitempty"`
	Certificate                        *Certificate        `json:"certificate,omitempty"`
	AcrValues                          []string            `json:"acrValues,omitempty"`
}

// AccessLockedMethod is one live automatic lock. Method is the authentication method it holds, or the
// account key when it holds every method. ExpiresAt is when it lifts on its own, empty when it does
// not. An entity can hold several at once.
type AccessLockedMethod struct {
	Method    string `json:"method"              yaml:"-"`
	ExpiresAt string `json:"expiresAt,omitempty" yaml:"-"`
}

// AccessStatusDetails describes a status on a management read. Every field is optional. Since is
// when a suspension was placed. OperatorNote is never disclosed on a refusal. LockedMethods lists the
// live automatic locks in registry order, and is empty unless the status is LOCKED.
type AccessStatusDetails struct {
	Reason        AccessHoldReason      `json:"reason,omitempty"       yaml:"-"`
	Since         string                `json:"since,omitempty"        yaml:"-"`
	OperatorNote  string                `json:"operatorNote,omitempty" yaml:"-"`
	AppliedBy     []SuspensionAppliedBy `json:"appliedBy,omitempty"    yaml:"-"`
	LockedMethods []AccessLockedMethod  `json:"lockedMethods,omitempty" yaml:"-"`
}

// ApplicationStatusReport exposes only the application lifecycle status.
type ApplicationStatusReport struct {
	Value AccessStatus `json:"value"`
}

// AccessStatusReport is the access status a management read returns: the effective value
// (SUSPENDED, LOCKED or ACTIVE) and its details, nil when there is nothing to add.
type AccessStatusReport struct {
	Value   AccessStatus         `json:"value"             yaml:"-"`
	Details *AccessStatusDetails `json:"details,omitempty" yaml:"-"`
}

// AccessDecision is the result of an access check. A refusal's Reason names the hold; a refusal that
// names none answers as a wrong credential. NotAfter, on an admitted decision, is the latest instant a
// token issued now for the entity may expire: its lifespan end. It is zero when the lifespan does not
// end.
type AccessDecision struct {
	Admitted bool
	Reason   AccessRefusalReason
	NotAfter time.Time
}

// VerifiedAttribute records when control of the current contact was proved.
type VerifiedAttribute struct {
	VerifiedAt string `json:"verifiedAt"`
}

// AttributeVerificationRequest names the contact attribute to pin: the stored value of an existing
// entity, or, while the entity is pending creation, the given value checked against the entity type.
type AttributeVerificationRequest struct {
	EntityID        string
	EntityType      string
	Attribute       string
	Value           string
	PendingCreation bool
}

// AttributeVerificationPin binds proof to one contact value: an entity's stored value, or a value
// collected for an entity pending creation, which has no subject until the contact is recorded.
// SubjectCategory is the category of the entity the contact belongs to, so a refusal can name it even
// after the entity is gone.
type AttributeVerificationPin struct {
	Subject         string              `json:"subject"`
	Attribute       string              `json:"attribute"`
	Value           string              `json:"value"`
	Channel         VerificationChannel `json:"channel"`
	SubjectCategory EntityCategory      `json:"subjectCategory,omitempty"`
}

// User represents a user in the system. Status is derived at read time and read-only. LastLoginAt is
// recorded by the runtime, session reuse included, never by a profile write.
type User struct {
	ID          string              `json:"id,omitempty"`
	OUID        string              `json:"ouId,omitempty"`
	OUHandle    string              `json:"ouHandle,omitempty"`
	ProjectID   string              `json:"projectId,omitempty"`
	Type        string              `json:"type,omitempty"`
	Attributes  json.RawMessage     `json:"attributes,omitempty"`
	Display     string              `json:"display,omitempty"`
	IsReadOnly  bool                `json:"isReadOnly"`
	Status      *AccessStatusReport `json:"status,omitempty"`
	LastLoginAt string              `json:"lastLoginAt,omitempty"`
	IsOwnedByOU *bool               `json:"isOwnedByOU,omitempty"`
	// LinkedAccount, set on create, records the user's linked account in the same write.
	LinkedAccount *LinkedAccount `json:"-"`
	// VerifiedAttributes maps each verified contact attribute to when it was verified.
	VerifiedAttributes map[string]VerifiedAttribute `json:"verifiedAttributes,omitzero"`
}

// LinkedAccount names a subject at a connection.
type LinkedAccount struct {
	IdpID string
	Sub   string
}

// AgentOwnerIDType is the kind of value an agent owner's ID holds.
type AgentOwnerIDType string

const (
	// AgentOwnerIDTypeUUID identifies the owner by its entity ID.
	AgentOwnerIDTypeUUID AgentOwnerIDType = "uuid"
	// AgentOwnerIDTypeEmail identifies the owner by an email address.
	AgentOwnerIDTypeEmail AgentOwnerIDType = "email"
	// AgentOwnerIDTypeMobile identifies the owner by a mobile number.
	AgentOwnerIDTypeMobile AgentOwnerIDType = "mobile"
)

// AgentOwnerLocality says whether an agent owner is an entity of this deployment. It holds "true" or
// "false", or, on a control plane, which keeps configuration as references, a reference to the value
// each deployment holds. It is written as a boolean, and as text only while it holds a reference.
type AgentOwnerLocality string

const (
	// AgentOwnerLocal is an owner that is an entity of this deployment.
	AgentOwnerLocal AgentOwnerLocality = "true"
	// AgentOwnerExternal is an owner managed in another identity system.
	AgentOwnerExternal AgentOwnerLocality = "false"
)

// AgentOwnerLocalityOf returns the locality a boolean states.
func AgentOwnerLocalityOf(local bool) AgentOwnerLocality {
	if local {
		return AgentOwnerLocal
	}
	return AgentOwnerExternal
}

// Bool returns whether the locality is local, and whether it states one at all. An empty locality
// reads as local; a reference states none.
func (l AgentOwnerLocality) Bool() (local, stated bool) {
	switch l {
	case "", AgentOwnerLocal:
		return true, true
	case AgentOwnerExternal:
		return false, true
	default:
		return false, false
	}
}

// MarshalJSON writes a stated locality as a boolean and a reference as text.
func (l AgentOwnerLocality) MarshalJSON() ([]byte, error) {
	if local, stated := l.Bool(); stated {
		return json.Marshal(local)
	}
	return json.Marshal(string(l))
}

// UnmarshalJSON reads a boolean, or text, which is how a reference arrives. A null leaves the
// locality unstated. Any other value is a type error that names this type.
func (l *AgentOwnerLocality) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		return nil
	}
	var local bool
	if json.Unmarshal(data, &local) == nil {
		*l = AgentOwnerLocalityOf(local)
		return nil
	}
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &typeErr) {
			return &json.UnmarshalTypeError{Value: typeErr.Value, Type: reflect.TypeFor[AgentOwnerLocality]()}
		}
		return err
	}
	*l = AgentOwnerLocality(text)
	return nil
}

// MarshalYAML writes a stated locality as a boolean and a reference as text.
func (l AgentOwnerLocality) MarshalYAML() (interface{}, error) {
	if local, stated := l.Bool(); stated {
		return local, nil
	}
	return string(l), nil
}

// UnmarshalYAML reads a boolean, or text: a reference, or the "true" or "false" a resolved reference
// becomes, since a resolved value is always text.
func (l *AgentOwnerLocality) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.ScalarNode {
		return fmt.Errorf("line %d: isLocal must be true, false or a reference", node.Line)
	}
	if node.Tag == "!!bool" {
		var local bool
		if err := node.Decode(&local); err != nil {
			return err
		}
		*l = AgentOwnerLocalityOf(local)
		return nil
	}
	*l = AgentOwnerLocality(node.Value)
	return nil
}

// AgentOwner names who is accountable for an agent. A local owner is an entity of this deployment;
// any other owner is managed in another identity system and is recorded as given.
type AgentOwner struct {
	ID     string           `json:"id"               yaml:"id"`
	IDType AgentOwnerIDType `json:"idType,omitempty" yaml:"idType,omitempty"`
	// IsLocal is empty when the owner does not say, which reads as local.
	IsLocal AgentOwnerLocality `json:"isLocal,omitempty" yaml:"isLocal,omitempty"`
	// Verified says, for an owner managed in another identity system, whether it proved control of its email
	// address or mobile number. VerifiedAt is when it did. The server sets both on reads; they are never
	// accepted as input, stored with the owner or exported.
	Verified   *bool  `json:"verified,omitempty"   yaml:"-"`
	VerifiedAt string `json:"verifiedAt,omitempty" yaml:"-"`
}

// Local reports whether the owner is an entity of this deployment. An owner whose locality is a
// reference is not, as no deployment is named by it yet.
func (o *AgentOwner) Local() bool {
	local, _ := o.IsLocal.Bool()
	return local
}

// Agent is the service-level model for agent create operations.
type Agent struct {
	ID          string          `json:"id,omitempty"`
	OUID        string          `json:"ouId"`
	OUHandle    string          `json:"ouHandle,omitempty"`
	Type        string          `json:"type"`
	Description string          `json:"description,omitempty"`
	LogoURL     string          `json:"logoUrl,omitempty"`
	Owner       *AgentOwner     `json:"owner,omitempty"`
	Attributes  json.RawMessage `json:"attributes,omitempty"`
	// ValidUntil is the RFC 3339 instant the agent's lifespan ends; nil registers an agent that does
	// not expire.
	ValidUntil *string `json:"validUntil,omitempty"`

	// Kind is the agent kind, fixed once the agent is created. The personal assistant kind makes the
	// agent a personal agent of its owner.
	Kind AgentKind `json:"kind,omitempty"`

	// Delegated marks an agent that acts on behalf of a user. It selects the OAuth grant types applied
	// and checked when the agent is created and is not stored.
	Delegated bool `json:"delegated,omitempty"`

	// ProjectID is the project the agent belongs to. On a deployment that serves projects, the project
	// must exist and the agent must be in the system organization unit.
	ProjectID string `json:"projectId,omitempty"`

	// The service-level model carries the full internal profile.
	InboundAuthProfile
	InboundAuthConfig []InboundAuthConfigWithSecret `json:"inboundAuthConfig,omitempty"`
}

// ClientRules holds the runtime rules of a client, beyond its configuration. They are resolved by the domain
// that owns the client's entity, never stored, and applied as given, without knowing why the client has them.
type ClientRules struct {
	// RequiredSubjectID, when set, is the entity ID of the only subject the client may act for.
	RequiredSubjectID string
}

// InboundClient is the persistence shape for protocol-agnostic inbound client record.
type InboundClient struct {
	ID                        string
	AuthFlowID                string
	DeviceGrantFlowID         string
	RegistrationFlowID        string
	IsRegistrationFlowEnabled bool
	RecoveryFlowID            string
	IsRecoveryFlowEnabled     bool
	SignOutFlowID             string
	ThemeID                   string
	LayoutID                  string
	Assertion                 *AssertionConfig
	LoginConsent              *LoginConsentConfig
	AllowedUserTypes          []string
	AllowedAgentTypes         []string
	SubjectAttribute          map[string]string
	PasskeyAllowedOrigins     []string
	// Attestation holds the optional platform attestation config that lets a mobile client prove
	// its binary identity to initiate a flow directly, independent of any protocol profile.
	Attestation *AttestationConfig
	Properties  map[string]interface{}
	IsReadOnly  bool
}

// AssertionConfig is the entity-level assertion config; token configs fall back to it.
type AssertionConfig struct {
	ValidityPeriod int64    `json:"validityPeriod,omitempty" yaml:"validityPeriod,omitempty" jsonschema:"Assertion validity period in seconds."`
	UserAttributes []string `json:"userAttributes,omitempty" yaml:"userAttributes,omitempty" jsonschema:"User attributes to include in the assertion."`
}

// LoginConsentConfig is the login consent configuration.
type LoginConsentConfig struct {
	ValidityPeriod int64 `json:"validityPeriod" yaml:"validityPeriod" jsonschema:"Consent validity period in seconds. 0 means never expire."`
	AlwaysPrompt   *bool `json:"alwaysPrompt,omitempty" yaml:"alwaysPrompt,omitempty" jsonschema:"Ask for consent on every authorization, even when an earlier consent covers it. Defaults to false."`
}

// Entity represents a unified identity principal returned by the entity provider.
// RuntimeAttributes is the entity's runtime data, never serialized or cached with the profile.
type Entity struct {
	ID                string          `json:"id,omitempty"`
	Category          EntityCategory  `json:"category,omitempty"`
	Type              string          `json:"type,omitempty"`
	State             EntityState     `json:"state,omitempty"`
	OUID              string          `json:"ouId,omitempty"`
	OUHandle          string          `json:"ouHandle,omitempty"`
	ProjectID         string          `json:"projectId,omitempty"`
	Attributes        json.RawMessage `json:"attributes,omitempty"`
	SystemAttributes  json.RawMessage `json:"systemAttributes,omitempty"`
	RuntimeAttributes json.RawMessage `json:"-"`
	IsReadOnly        bool            `json:"isReadOnly"`
	// Display is the value of the entity type's display attribute, falling back to the entity ID.
	// It is populated only by callers that resolve it, such as the actor provider for agents.
	Display string `json:"display,omitempty"`
}

// EntityGroup represents a group with basic information for entity group membership queries.
type EntityGroup struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	OUID string `json:"ouId"`
}

// IDPDTO represents the data transfer object for an identity provider.
type IDPDTO struct {
	ID                     string                  `yaml:"id"`
	Name                   string                  `yaml:"name"`
	Description            string                  `yaml:"description,omitempty"`
	Type                   IDPType                 `yaml:"type"`
	OUID                   string                  `yaml:"ouId,omitempty"`
	OUHandle               string                  `yaml:"ouHandle,omitempty"`
	Properties             []cmodels.Property      `yaml:"properties,omitempty"`
	AttributeConfiguration *AttributeConfiguration `yaml:"attribute_configuration,omitempty"`
}

// AttributeMapping defines how a single external IDP attribute maps to a local user attribute.
// ExternalAttribute is the source attribute name (may be a dot-notation path into a nested claim);
// LocalAttribute is the target user-type attribute.
type AttributeMapping struct {
	ExternalAttribute string `json:"externalAttribute" yaml:"external_attribute"`
	LocalAttribute    string `json:"localAttribute"    yaml:"local_attribute"`
}

// UserTypeResolution resolves which local user type an incoming identity maps to. Default is the
// fixed user type applied when claim-driven resolution is not configured or does not match. When
// ExternalAttribute and ValueMapping are set, the user type is derived from the value of the external
// attribute (ValueMapping maps an external value to a local user type), falling back to Default.
type UserTypeResolution struct {
	Default           string            `json:"default,omitempty"           yaml:"default,omitempty"`
	ExternalAttribute string            `json:"externalAttribute,omitempty" yaml:"externalAttribute,omitempty"`
	ValueMapping      map[string]string `json:"valueMapping,omitempty"      yaml:"valueMapping,omitempty"`
}

// UserTypeAttributeMapping holds the external-to-local attribute mappings for a single local user type.
type UserTypeAttributeMapping struct {
	UserType   string             `json:"userType,omitempty"   yaml:"user_type,omitempty"`
	Attributes []AttributeMapping `json:"attributes,omitempty" yaml:"attributes,omitempty"`
}

// AccountLinking configures which attributes name an existing local user for an incoming federated
// identity that has no recorded link. Attributes is a list of external claim names. Each one matches
// on every local attribute the IdP's attribute mappings copy it to and on the local attribute of the
// same name; every attribute with a value must match.
type AccountLinking struct {
	Attributes []string `json:"attributes,omitempty" yaml:"attributes,omitempty"`
}

// AttributeConfiguration holds the user-type resolution and per-user-type attribute mappings for an
// identity provider.
type AttributeConfiguration struct {
	UserTypeResolution        *UserTypeResolution        `json:"userTypeResolution,omitempty"        yaml:"user_type_resolution,omitempty"`         //nolint:lll
	UserTypeAttributeMappings []UserTypeAttributeMapping `json:"userTypeAttributeMappings,omitempty" yaml:"user_type_attribute_mappings,omitempty"` //nolint:lll
	AccountLinking            *AccountLinking            `json:"accountLinking,omitempty"           yaml:"accountLinking,omitempty"`                //nolint:lll
	AuthorizationMapping      *AuthorizationMapping      `json:"authorizationMapping,omitempty"      yaml:"authorizationMapping,omitempty"`         //nolint:lll
	Sync                      *SyncConfiguration         `json:"sync,omitempty"                      yaml:"sync,omitempty"`                         //nolint:lll
}

// SyncMode controls how a federated sign-in keeps the local account in line with the provider.
type SyncMode string

const (
	// SyncModeNoSync writes the provider's data when the account is created, and never after.
	SyncModeNoSync SyncMode = "no_sync"
	// SyncModeSessionOnly applies the provider's data to the session and tokens without storing it. The
	// attributes the user type or the Provisioning step requires are still stored when the account is created.
	SyncModeSessionOnly SyncMode = "session_only"
	// SyncModeOverrideReceived overwrites the attributes the connection maps and the provider sends, and
	// keeps the rest. Valid for attributes only.
	SyncModeOverrideReceived SyncMode = "override_received"
	// SyncModeOverrideAll sets the account's groups and roles to what the authorization mapping resolves,
	// removals included. Valid for groups and roles only.
	SyncModeOverrideAll SyncMode = "override_all"
)

// SyncConfiguration holds a connection's sync modes. An unset mode takes its default:
// SyncModeOverrideReceived for attributes and SyncModeNoSync for groups and roles.
type SyncConfiguration struct {
	Attributes     SyncMode `json:"attributes,omitempty"     yaml:"attributes,omitempty"`
	GroupsAndRoles SyncMode `json:"groupsAndRoles,omitempty" yaml:"groupsAndRoles,omitempty"`
}

// AttributesMode returns the attributes sync mode, SyncModeOverrideReceived when unset.
func (s *SyncConfiguration) AttributesMode() SyncMode {
	if s == nil || s.Attributes == "" {
		return SyncModeOverrideReceived
	}
	return s.Attributes
}

// GroupsAndRolesMode returns the groups and roles sync mode, SyncModeNoSync when unset.
func (s *SyncConfiguration) GroupsAndRolesMode() SyncMode {
	if s == nil || s.GroupsAndRoles == "" {
		return SyncModeNoSync
	}
	return s.GroupsAndRoles
}

// AuthorizationMapping holds a connection's authorization mapping configuration: explicit
// value-to-target rules, direct name-based lookups, or both together, in which case their resolved
// targets union.
type AuthorizationMapping struct {
	Rules  []AuthorizationRuleMapping   `json:"rules,omitempty"  yaml:"rules,omitempty"`
	Direct []AuthorizationDirectMapping `json:"direct,omitempty" yaml:"direct,omitempty"`
}

// AuthorizationTargetType names what a mapped external attribute value resolves to.
type AuthorizationTargetType string

// Supported authorization target types.
const (
	AuthorizationTargetRole       AuthorizationTargetType = "role"
	AuthorizationTargetGroup      AuthorizationTargetType = "group"
	AuthorizationTargetPermission AuthorizationTargetType = "permission"
)

// AuthorizationTarget names a single local role, group, or permission a mapped attribute value
// confers. For Role and Group, ID identifies the target directly. For Permission, ResourceServerID
// and Permission together identify it, since a permission only means something on a resource server.
type AuthorizationTarget struct {
	Type             AuthorizationTargetType `json:"type"                       yaml:"type"`
	ID               string                  `json:"id,omitempty"               yaml:"id,omitempty"`
	ResourceServerID string                  `json:"resourceServerId,omitempty" yaml:"resourceServerId,omitempty"`
	Permission       string                  `json:"permission,omitempty"       yaml:"permission,omitempty"`
}

// AuthorizationOperator names how a rule's Value is compared against a claim's resolved value(s).
type AuthorizationOperator string

// Supported authorization operators. Equals/not_equals and the ordering operators are scalar
// comparisons; includes/not_includes test set membership and require a multi-valued claim (see
// AuthorizationRuleMapping.IsMultiValued).
const (
	AuthorizationOperatorEquals             AuthorizationOperator = "equals"
	AuthorizationOperatorNotEquals          AuthorizationOperator = "not_equals"
	AuthorizationOperatorGreaterThan        AuthorizationOperator = "greater_than"
	AuthorizationOperatorLessThan           AuthorizationOperator = "less_than"
	AuthorizationOperatorGreaterThanOrEqual AuthorizationOperator = "greater_than_or_equal"
	AuthorizationOperatorLessThanOrEqual    AuthorizationOperator = "less_than_or_equal"
	AuthorizationOperatorIncludes           AuthorizationOperator = "includes"
	AuthorizationOperatorNotIncludes        AuthorizationOperator = "not_includes"
)

// supportedAuthorizationOperators lists all the supported authorization operators.
var supportedAuthorizationOperators = []AuthorizationOperator{
	AuthorizationOperatorEquals,
	AuthorizationOperatorNotEquals,
	AuthorizationOperatorGreaterThan,
	AuthorizationOperatorLessThan,
	AuthorizationOperatorGreaterThanOrEqual,
	AuthorizationOperatorLessThanOrEqual,
	AuthorizationOperatorIncludes,
	AuthorizationOperatorNotIncludes,
}

// IsValid reports whether the operator is one of the supported values.
func (o AuthorizationOperator) IsValid() bool {
	for _, supported := range supportedAuthorizationOperators {
		if o == supported {
			return true
		}
	}
	return false
}

// IsOrdering reports whether the operator compares magnitude rather than equality, which is only
// meaningful for AuthorizationValueTypeNumber.
func (o AuthorizationOperator) IsOrdering() bool {
	switch o {
	case AuthorizationOperatorGreaterThan, AuthorizationOperatorLessThan,
		AuthorizationOperatorGreaterThanOrEqual, AuthorizationOperatorLessThanOrEqual:
		return true
	}
	return false
}

// IsMembership reports whether the operator tests set membership across every value a claim carries,
// which is only meaningful for a multi-valued claim (see AuthorizationRuleMapping.IsMultiValued).
func (o AuthorizationOperator) IsMembership() bool {
	return o == AuthorizationOperatorIncludes || o == AuthorizationOperatorNotIncludes
}

// AuthorizationValueType names how a claim's value(s) are interpreted: as a scalar to compare
// (string, number, boolean) or as a set to test membership in (array).
type AuthorizationValueType string

// Supported authorization value types.
const (
	AuthorizationValueTypeString  AuthorizationValueType = "string"
	AuthorizationValueTypeNumber  AuthorizationValueType = "number"
	AuthorizationValueTypeBoolean AuthorizationValueType = "boolean"
	AuthorizationValueTypeArray   AuthorizationValueType = "array"
)

// supportedAuthorizationValueTypes lists all the supported authorization value types.
var supportedAuthorizationValueTypes = []AuthorizationValueType{
	AuthorizationValueTypeString,
	AuthorizationValueTypeNumber,
	AuthorizationValueTypeBoolean,
	AuthorizationValueTypeArray,
}

// IsValid reports whether the value type is one of the supported values.
func (t AuthorizationValueType) IsValid() bool {
	for _, supported := range supportedAuthorizationValueTypes {
		if t == supported {
			return true
		}
	}
	return false
}

// AuthorizationRule matches a claim token against Value using Operator, interpreted per the owning
// mapping's value type, and grants Targets when it matches.
type AuthorizationRule struct {
	Operator AuthorizationOperator `json:"operator"      yaml:"operator"`
	Value    string                `json:"value"         yaml:"value"`
	Targets  []AuthorizationTarget `json:"targets"       yaml:"targets"`
}

// AuthorizationRuleMapping maps values of a single external claim to local roles, groups, or permissions.
// The result is the union of every matching rule's Targets; an unmapped value confers nothing.
type AuthorizationRuleMapping struct {
	Claim     string                 `json:"claim"                yaml:"claim"`
	ValueType AuthorizationValueType `json:"valueType,omitempty"  yaml:"valueType,omitempty"`
	Delimiter string                 `json:"delimiter,omitempty"  yaml:"delimiter,omitempty"`
	Values    []AuthorizationRule    `json:"values"               yaml:"values"`
}

// AuthorizationDirectMapping feeds every value of a single external claim directly onto local
// roles, groups, or permissions of TargetType, using each value as the name (or permission string) to
// look up, rather than an explicit per-value rule table. A value with no unambiguous match confers
// nothing. ResourceServerID is required when TargetType is permission, since a permission only means
// something on a resource server; it is otherwise unused.
type AuthorizationDirectMapping struct {
	Claim            string                  `json:"claim"                      yaml:"claim"`
	Delimiter        string                  `json:"delimiter,omitempty"        yaml:"delimiter,omitempty"`
	TargetType       AuthorizationTargetType `json:"targetType"                 yaml:"targetType"`
	ResourceServerID string                  `json:"resourceServerId,omitempty" yaml:"resourceServerId,omitempty"`
}

// EffectiveValueType returns ValueType, defaulting to AuthorizationValueTypeString when unset, so
// callers never need to special-case the zero value.
func (m AuthorizationRuleMapping) EffectiveValueType() AuthorizationValueType {
	if m.ValueType == "" {
		return AuthorizationValueTypeString
	}
	return m.ValueType
}

// IsMultiValued reports whether the mapping declares a set-membership claim (an array, or a
// delimited string) rather than a single value to compare.
func (m AuthorizationRuleMapping) IsMultiValued() bool {
	valueType := m.EffectiveValueType()
	return valueType == AuthorizationValueTypeArray ||
		(valueType == AuthorizationValueTypeString && m.Delimiter != "")
}

// AuthorizedResourcePermissions binds authorized permissions to their resource server.
type AuthorizedResourcePermissions struct {
	ResourceServerID string
	Permissions      []string
}

// ConsentElementApproval represents a user's approval decision for a specific element.
type ConsentElementApproval struct {
	// Name is the consent element name
	Name string
	// Namespace is the consent namespace to which this element belongs (e.g. "attribute")
	Namespace Namespace
	// IsUserApproved indicates whether the user approved this element
	IsUserApproved bool
}

// ConsentPurposeItem represents an element approval record within a consent.
type ConsentPurposeItem struct {
	// Name is the consent purpose name
	Name string
	// Elements is the list of element approval records for this purpose
	Elements []ConsentElementApproval
}

// ConsentAuthorization represents the authorization record within a consent.
type ConsentAuthorization struct {
	// ID is the unique identifier of the authorization record
	ID string
	// UserID is the identifier of the user who performed the authorization
	UserID string
	// Type is the authorization type (e.g. "authorization")
	Type ConsentAuthorizationType
	// Status is the authorization status (e.g. "APPROVED", "CREATED", "REJECTED")
	Status ConsentAuthorizationStatus
	// UpdatedTime is the Unix timestamp of the last status change
	UpdatedTime int64
}

// ConsentResolution is the outcome of resolving consent for a user and application.
type ConsentResolution struct {
	// Prompt holds the purposes that need user consent and the session token. Nil when no prompt is needed.
	Prompt *ConsentPrompt
	// Consent is the user's saved consent for the application, used to restrict the assertion when no
	// prompt is needed. Only its "attributes:<appID>" and "permissions:<appID>" purposes are read. Optional.
	Consent *Consent
}

// ConsentPrompt holds the structured data needed to render a consent prompt for the user.
// It contains all purposes whose consent is required, with their elements grouped under each purpose.
type ConsentPrompt struct {
	// Purposes is the list of consent purposes that require user consent, along with their elements
	Purposes []ConsentPurposePrompt `json:"purposes"`
	// SessionToken is the signed JWT token that encapsulates the consent session data
	SessionToken string `json:"sessionToken,omitempty"`
}

// ConsentPurposePrompt holds a single consent purpose's elements that need user consent.
// The Type discriminator tells the UI how to label and group sections.
type ConsentPurposePrompt struct {
	// PurposeName is the name of the consent purpose (e.g. "app:my_app:attrs")
	PurposeName string `json:"purposeName"`
	// PurposeID is the unique identifier of the consent purpose
	PurposeID string `json:"purposeId"`
	// Description is a human-readable description of the consent purpose
	Description string `json:"description,omitempty"`
	// Type discriminates between attribute, permission and authorization details consent purposes.
	Type string `json:"type,omitempty"`
	// Essential is the list of mandatory elements that require user consent
	Essential []PromptElement `json:"essential"`
	// Optional is the list of elements the user can opt in or out of
	Optional []PromptElement `json:"optional"`
	// PermissionDelimiter enables one consent decision per permission branch. Empty keeps exact decisions.
	PermissionDelimiter string `json:"permissionDelimiter,omitempty"`
	// DisplayElements describes the full covered tree without adding consent decisions or token scopes.
	DisplayElements []PromptElement `json:"displayElements,omitempty"`
}

// ConsentDetailRowOriginServer is the ConsentDetailRow origin of a field value the type's processor supplied.
const ConsentDetailRowOriginServer = "server"

// ConsentDetailRow is one field of an authorization details object presented for consent.
type ConsentDetailRow struct {
	// Path is the dot-separated location of the field within the detail object.
	Path string `json:"path"`
	// Label is the display label declared by the type, defaulting to the path.
	Label string `json:"label"`
	// Value is the field value as it appears in the detail.
	Value json.RawMessage `json:"value"`
	// Modification is the change the user may make to the field before approving, if any.
	Modification string `json:"modification,omitempty"`
	// As is the ordering the modification compares the field by, if any.
	As string `json:"as,omitempty"`
	// Origin is ConsentDetailRowOriginServer when the value was supplied by the type's processor rather than the
	// client.
	Origin string `json:"origin,omitempty"`
	// Options lists the values the user may add to a list field, when the schema restricts them.
	Options json.RawMessage `json:"options,omitempty"`
	// Description is the description the type declares for the field, if any.
	Description string `json:"description,omitempty"`
	// Minimum and Maximum are the inclusive limits of a number or a date the user may change: the schema's
	// own for a number, the field policy's for a date.
	Minimum json.RawMessage `json:"minimum,omitempty"`
	Maximum json.RawMessage `json:"maximum,omitempty"`
	// ExclusiveMinimum and ExclusiveMaximum are the exclusive limits of a number the user may change.
	ExclusiveMinimum json.RawMessage `json:"exclusiveMinimum,omitempty"`
	ExclusiveMaximum json.RawMessage `json:"exclusiveMaximum,omitempty"`
	// MultipleOf is the step a number the user may change must be a multiple of.
	MultipleOf json.RawMessage `json:"multipleOf,omitempty"`
	// MinItems is the fewest items the user may keep in a list whose items they may remove.
	MinItems json.RawMessage `json:"minItems,omitempty"`
	// MaxItems is the most items a list whose items the user may add may hold.
	MaxItems json.RawMessage `json:"maxItems,omitempty"`
}

// AuthorizationDetailType is a registered RFC 9396 authorization details type.
type AuthorizationDetailType struct {
	ID string
	// Type is the type value clients send in authorization_details.
	Type        string
	Name        string
	Description string
	// Version starts at 1 and increments when the schema, the consent template or Reuse changes, or the processor
	// is added or removed. An approval holds only for the version it was given on.
	Version int
	// Schema is the JSON Schema 2020-12 schema, with field policies, that details of the type conform to.
	Schema          json.RawMessage
	ConsentTemplate string
	Processor       *AuthorizationDetailProcessor
	// Reuse lets a covering earlier approval skip the prompt and keeps the details in the refresh token.
	Reuse bool
	// IsReadOnly reports that the type is declaratively defined and cannot be changed through the API.
	IsReadOnly bool
	// ProjectID is the project the type belongs to, which a deployment that serves projects requires. It only
	// organizes management: the type value is used across every project at runtime.
	ProjectID string
}

// AuthorizationDetailProcessor identifies the endpoint that authorizes and enriches a type's details.
type AuthorizationDetailProcessor struct {
	Endpoint string `json:"endpoint" yaml:"endpoint"`
	// AuthenticationProperties hold the outbound authentication for processor calls, credentials encrypted.
	AuthenticationProperties []cmodels.Property `json:"-" yaml:"-"`
}

// AuthorizationDetail is a validated RFC 9396 authorization detail carried through an authentication flow.
type AuthorizationDetail struct {
	// ID identifies the detail within the request and is never sent to the client.
	ID string `json:"id"`
	// Type is the detail's authorization details type value.
	Type string `json:"type"`
	// TypeID and TypeVersion identify the type definition the request started on.
	TypeID      string `json:"typeId"`
	TypeVersion int    `json:"typeVersion"`
	// Requested is the detail as the client requested it.
	Requested json.RawMessage `json:"requested"`
	// Value is the detail after processing.
	Value json.RawMessage `json:"value"`
	// Admitted reports whether the detail passed its type's processor, or the type declares none.
	Admitted bool `json:"admitted"`
}

// PromptElement represents a single element within a consent purpose prompt. Parent carries
// rollup linkage for permission elements (zero value, omitted on the wire, for attribute elements).
type PromptElement struct {
	// Name is the canonical element name (attribute name, permission string or authorization detail ID)
	Name string `json:"name"`
	// Parent is the canonical name of the rollup parent, if any
	Parent string `json:"parent,omitempty"`
	// DetailType is the type of an authorization detail element.
	DetailType string `json:"detailType,omitempty"`
	// Summary is the rendered consent sentence of an authorization detail element.
	Summary string `json:"summary,omitempty"`
	// Rows are the fields of an authorization detail element.
	Rows []ConsentDetailRow `json:"rows,omitempty"`
}

// ConsentDecisions holds the user's consent decisions.
//
// Approval is hierarchical: ConsentDecisions, PurposeDecision and ElementDecision each carry their
// own Approved flag, and a denial at any level denies everything below it. Approval does not flow
// the other way, so an approved parent still honors a denied child.
type ConsentDecisions struct {
	// Approved indicates whether the user approved the consent as a whole
	Approved bool `json:"approved"`
	// Reason optionally records why the decision was made, e.g. the prompt timed out
	Reason ConsentDecisionReason `json:"reason,omitempty"`
	// Purposes contains the per-purpose element approval decisions
	Purposes []PurposeDecision `json:"purposes"`
	// OneTime is set when the user approved but chose not to remember the decision. The consent is kept for audit
	// and expires at once. The consent executor honors it only where the node lets the user choose how long
	// consent lasts.
	OneTime bool `json:"oneTime,omitempty"`
}

// PurposeDecision holds the consent decisions for a single purpose
type PurposeDecision struct {
	// PurposeName is the name of the consent purpose
	PurposeName string `json:"purposeName"`
	// Approved indicates whether the user approved this purpose
	Approved bool `json:"approved"`
	// Elements contains the per-element approval decisions
	Elements []ElementDecision `json:"elements"`
}

// ElementDecision holds the approval decision for a single consent element
type ElementDecision struct {
	// Name is the name of the consent element
	Name string `json:"name"`
	// Approved indicates whether the user approved sharing this element
	Approved bool `json:"approved"`
	// Modified holds the user's changes to an authorization detail's fields, keyed by field path, as the type's
	// field policies allow.
	Modified map[string]json.RawMessage `json:"modified,omitempty"`
}

// Consent represents a consent record in the system, containing all relevant details and status.
type Consent struct {
	// ID is the unique identifier of the consent
	ID string
	// Type is the consent type (e.g. "authentication")
	Type ConsentType
	// GroupID is the group ID that this consent is associated with (e.g. app id)
	GroupID string
	// Status is the consent status (CREATED, ACTIVE, REJECTED, REVOKED, EXPIRED)
	Status ConsentStatus
	// ValidityTime is the Unix timestamp until which the consent is valid
	ValidityTime int64
	// Purposes is the list of consent purposes with element approval records
	Purposes []ConsentPurposeItem
	// Authorizations is the list of authorization records for this consent
	Authorizations []ConsentAuthorization
	// CreatedTime is the Unix timestamp when the consent was created
	CreatedTime int64
	// UpdatedTime is the Unix timestamp when the consent was last updated
	UpdatedTime int64
	// GrantedAuthorizationDetails holds the authorization details the recorded decision grants.
	GrantedAuthorizationDetails []AuthorizationDetail
}

// ExecutorSupportedProperties describes the properties that an executor supports, including whether each property is required.
type ExecutorSupportedProperties struct {
	// Property is the name of the property that the executor supports.
	Property string `json:"property"`
	// IsRequired indicates whether the property is required for the executor to function correctly.
	IsRequired bool `json:"isRequired"`
	// ApplicableModes limits the required check to the listed modes.
	ApplicableModes []string `json:"applicableModes,omitempty"`
}

// ExecutorMeta describes the static capabilities of an executor.
type ExecutorMeta struct {
	// DefaultMode is used when the node does not specify a mode.
	// If empty and SupportedModes is non-empty, mode is required in the node definition.
	DefaultMode string `json:"defaultMode"`
	// SupportedModes lists valid executor modes. Empty means all modes are permitted.
	SupportedModes []string `json:"supportedModes"`
	// SupportedFlowTypes lists flow types this executor may be used in. Empty means all.
	SupportedFlowTypes []FlowType `json:"supportedFlowTypes"`
	// SupportedProperties lists NodeDefinition.Properties keys that must be non-empty.
	SupportedProperties []ExecutorSupportedProperties `json:"supportedProperties"`
}

// ExecutorResponse represents the response from an executor
type ExecutorResponse struct {
	Status         ExecutorStatus    `json:"status"`
	Inputs         []Input           `json:"inputs,omitempty"`
	AdditionalData map[string]string `json:"additionalData,omitempty"`
	RedirectURL    string            `json:"redirectUrl,omitempty"`
	RuntimeData    map[string]string `json:"runtimeData,omitempty"`
	// SharedRuntimeData carries trusted executor output across CALL flow boundaries.
	SharedRuntimeData map[string]string      `json:"-"`
	ForwardedData     map[string]interface{} `json:"forwardedData,omitempty"`
	Assertion         string                 `json:"assertion,omitempty"`
	Error             *common.ServiceError   `json:"error,omitempty"`
	AuthUser          AuthUser               `json:"-"`
	// EngineData carries executor output the flow engine consumes internally (for example, a
	// transport signal such as a minted session handle). Unlike AdditionalData, it is never
	// serialized to the client.
	EngineData map[string]string `json:"-"`
}

// ExecutionPolicy defines behavioral policies for node execution.
type ExecutionPolicy struct {
	SkipChallengeValidation bool
	AllowSegmentRestart     bool
}

// sensitiveInputTypes contains the list of input types that are considered sensitive.
var sensitiveInputTypes = []string{
	InputTypePassword,
	InputTypeOTP,
}

// Input represents the inputs required for a node
type Input struct {
	Ref         string           `json:"ref,omitempty"`
	Identifier  string           `json:"identifier"`
	Type        string           `json:"type"`
	Required    bool             `json:"required"`
	Options     []string         `json:"options,omitempty"`
	DisplayName string           `json:"-"`
	Validation  []ValidationRule `json:"validation,omitempty"`
	// OneTimeUse indicates that the input can only be consumed once
	OneTimeUse bool `json:"oneTimeUse,omitempty"`
	// DefaultValue is written to the flow context for a missing input and returned with a prompted input.
	DefaultValue string `json:"defaultValue,omitempty"`
	// Constant makes DefaultValue replace an existing value instead of only filling a missing one. Executor inputs only.
	Constant bool `json:"-"`
}

// IsSensitive checks whether this input's type is considered sensitive.
func (i Input) IsSensitive() bool {
	return slices.Contains(sensitiveInputTypes, i.Type)
}

// IsSensitive checks whether this input definition's type is considered sensitive.
func (d InputDefinition) IsSensitive() bool {
	return slices.Contains(sensitiveInputTypes, d.Type)
}

// ValidationRule defines a single constraint on a flow input. CompiledRegex is
// populated by PrepareValidationRules at graph-build time and excluded from JSON.
type ValidationRule struct {
	Type          ValidationType `json:"type"`
	Value         interface{}    `json:"value"`
	Message       string         `json:"message,omitempty"`
	CompiledRegex *regexp.Regexp `json:"-"`
}

// Application represents the structure for application which returns in GetApplicationById.
type Application struct {
	ID          string `yaml:"id,omitempty" json:"id,omitempty" jsonschema:"Application ID. Auto-generated unique identifier."`
	OUID        string `yaml:"ouId,omitempty" json:"ouId,omitempty" jsonschema:"Organization unit ID. The OU this application belongs to."`
	ProjectID   string `yaml:"projectId,omitempty" json:"projectId,omitempty" jsonschema:"Project ID. The project this application belongs to, if any."`
	Name        string `yaml:"name,omitempty" json:"name,omitempty" jsonschema:"Application name."`
	Description string `yaml:"description,omitempty" json:"description,omitempty" jsonschema:"Optional description of the application's purpose."`
	Type        string `yaml:"type,omitempty" json:"type,omitempty" jsonschema:"Application type (browser, fullstack, mobile, m2m, mcp, custom)."`
	Template    string `yaml:"template,omitempty" json:"template,omitempty" jsonschema:"Template used to create the application."`

	URL       string   `yaml:"url,omitempty" json:"url,omitempty" jsonschema:"Application home URL."`
	LogoURL   string   `yaml:"logoUrl,omitempty" json:"logoUrl,omitempty" jsonschema:"Application logo URL."`
	TosURI    string   `yaml:"tosUri,omitempty" json:"tosUri,omitempty" jsonschema:"Terms of Service URI."`
	PolicyURI string   `yaml:"policyUri,omitempty" json:"policyUri,omitempty" jsonschema:"Privacy Policy URI."`
	Contacts  []string `yaml:"contacts,omitempty" json:"contacts,omitempty"`

	// Status is the effective access status, derived at read time.
	Status *ApplicationStatusReport `yaml:"-" json:"status,omitempty" jsonschema:"Effective access status. Read-only."`

	InboundAuthProfile `yaml:",inline"`
	InboundAuthConfig  []InboundAuthConfigWithSecret `yaml:"inboundAuthConfig,omitempty" json:"inboundAuthConfig,omitempty" jsonschema:"Inbound authentication configuration (OAuth2/OIDC settings)."`
	Metadata           map[string]interface{}        `yaml:"metadata,omitempty" json:"metadata,omitempty" jsonschema:"Generic metadata key-value pairs."`

	// EntityCategory is the category of the entity backing this runtime application view (app or
	// agent). Runtime-only: never serialized on the application API or in declarative resources.
	EntityCategory EntityCategory `yaml:"-" json:"-"`
	// IsOwnedByOU says, on a read, whether the organization unit the application is read in owns it rather
	// than being shared it.
	IsOwnedByOU *bool `yaml:"-" json:"-"`
	// IsReadOnly reports, on a read, that the organization unit the application is read in cannot change it.
	IsReadOnly bool `yaml:"-" json:"-"`
}

// OAuthClientID returns the client_id of the application's OAuth inbound auth config, or an empty
// string when it has no OAuth config.
func (a *Application) OAuthClientID() string {
	if a == nil {
		return ""
	}
	for _, inbound := range a.InboundAuthConfig {
		if inbound.Type == OAuthInboundAuthType && inbound.OAuthConfig != nil {
			return inbound.OAuthConfig.ClientID
		}
	}
	return ""
}

// InboundAuthProfile is the wire field block embedded in entity DTOs (requests and responses).
type InboundAuthProfile struct {
	AuthFlowID                string              `json:"authFlowId,omitempty"             yaml:"authFlowId,omitempty"             jsonschema:"Authentication flow ID. Optional. Specifies which login flow to use (e.g., MFA, passwordless). If omitted, the default authentication flow is used."`
	DeviceGrantFlowID         string              `json:"deviceGrantFlowId,omitempty"      yaml:"deviceGrantFlowId,omitempty"      jsonschema:"Device Grant flow ID. Optional. Specifies the flow used to approve device authorization requests."`
	DeviceGrantFlowHandle     string              `json:"deviceGrantFlowHandle,omitempty"  yaml:"deviceGrantFlowHandle,omitempty"  jsonschema:"Device Grant flow handle. Optional. Alternative to deviceGrantFlowId — resolved to an ID at import time."`
	AuthFlowHandle            string              `json:"authFlowHandle,omitempty"         yaml:"authFlowHandle,omitempty"         jsonschema:"Authentication flow handle. Optional. Alternative to authFlowId — resolved to an ID at import time."`
	RegistrationFlowID        string              `json:"registrationFlowId,omitempty"     yaml:"registrationFlowId,omitempty"     jsonschema:"Registration flow ID. Optional. Specifies the user registration/signup flow."`
	RegistrationFlowHandle    string              `json:"registrationFlowHandle,omitempty" yaml:"registrationFlowHandle,omitempty" jsonschema:"Registration flow handle. Optional. Alternative to registrationFlowId — resolved to an ID at import time."`
	IsRegistrationFlowEnabled bool                `json:"isRegistrationFlowEnabled"        yaml:"isRegistrationFlowEnabled"        jsonschema:"Enable self-service registration. Set to true to allow users to sign up themselves. Requires registrationFlowId or registrationFlowHandle to be set."`
	RecoveryFlowID            string              `json:"recoveryFlowId,omitempty"         yaml:"recoveryFlowId,omitempty"         jsonschema:"Recovery flow ID. Optional. Specifies the user recovery flow."`
	RecoveryFlowHandle        string              `json:"recoveryFlowHandle,omitempty"     yaml:"recoveryFlowHandle,omitempty"     jsonschema:"Recovery flow handle. Optional. Alternative to recoveryFlowId — resolved to an ID at import time."`
	IsRecoveryFlowEnabled     bool                `json:"isRecoveryFlowEnabled"            yaml:"isRecoveryFlowEnabled"            jsonschema:"Enable self-service recovery. Set to true to allow users to recover their accounts (e.g., password reset). Requires recoveryFlowId or recoveryFlowHandle to be set."`
	SignOutFlowID             string              `json:"signOutFlowId,omitempty"           yaml:"signOutFlowId,omitempty"           jsonschema:"Sign-out flow ID. Optional. Specifies the flow that terminates the SSO session established by the authentication flow."`
	SignOutFlowHandle         string              `json:"signOutFlowHandle,omitempty"       yaml:"signOutFlowHandle,omitempty"       jsonschema:"Sign-out flow handle. Optional. Alternative to signOutFlowId — resolved to an ID at import time."`
	ThemeID                   string              `json:"themeId,omitempty"                yaml:"themeId,omitempty"                jsonschema:"Theme configuration ID. Optional. Customizes the visual styling of login pages."`
	LayoutID                  string              `json:"layoutId,omitempty"               yaml:"layoutId,omitempty"               jsonschema:"Layout configuration ID. Optional. Customizes the screen structure and component positioning of login pages."`
	Assertion                 *AssertionConfig    `json:"assertion,omitempty"              yaml:"assertion,omitempty"              jsonschema:"Assertion configuration. Optional. Customize assertion validity periods and included user attributes."`
	LoginConsent              *LoginConsentConfig `json:"loginConsent,omitempty"           yaml:"loginConsent,omitempty"           jsonschema:"Login consent configuration settings."`
	AllowedUserTypes          []string            `json:"allowedUserTypes,omitempty"           yaml:"allowedUserTypes,omitempty"           jsonschema:"Allowed user type handles. Optional. Restricts which user types can authenticate to, register, or sign up through this resource."`
	AllowedAgentTypes         []string            `json:"allowedAgentTypes,omitempty"          yaml:"allowedAgentTypes,omitempty"          jsonschema:"Allowed agent type handles. Optional. Agents may authenticate to this resource only when their agent type handle is listed here; when the list is empty no agent can authenticate. A list holding only * admits an agent of any agent type; * cannot be combined with other entries."`
	SubjectAttribute          map[string]string   `json:"subjectAttribute,omitempty"           yaml:"subjectAttribute,omitempty"           jsonschema:"Per-user-type mapping of the schema attribute to use as the token subject (sub) claim, keyed by user type handle. The attribute must be unique, required, and string-typed in that user type's schema. When no entry applies, the user's ID is used as the subject."`
	PasskeyAllowedOrigins     []string            `json:"passkeyAllowedOrigins,omitempty"      yaml:"passkeyAllowedOrigins,omitempty"      jsonschema:"Allowed origins for WebAuthn/passkey operations for this application. Optional. When set, overrides the server-level passkey allowed origins for flow-based passkey operations."`
	Attestation               *AttestationConfig  `json:"attestation,omitempty"                yaml:"attestation,omitempty"                jsonschema:"Platform attestation configuration. Optional. Enables a mobile client to initiate flows directly by proving its binary identity (e.g. Google Play Integrity), regardless of protocol. The service account credentials are write-only and never returned in responses."`
}

// OAuthConfigWithSecret is the wire input shape and the create/update echo response shape.
// Carries ClientSecret (omitempty) so it appears only when freshly issued.
type OAuthConfigWithSecret struct {
	ClientID                           string                  `json:"clientId,omitempty"                 yaml:"clientId,omitempty"                 jsonschema:"OAuth client ID (auto-generated if not provided)"`
	ClientSecret                       string                  `json:"clientSecret,omitempty"             yaml:"clientSecret,omitempty"             jsonschema:"OAuth client secret (auto-generated if not provided)"`
	RedirectURIs                       []string                `json:"redirectUris,omitempty"             yaml:"redirectUris,omitempty"             jsonschema:"Allowed redirect URIs. Required for Public (SPA/Mobile) and Confidential (Server) clients. Omit for M2M."`
	PostLogoutRedirectURIs             []string                `json:"postLogoutRedirectUris,omitempty"   yaml:"postLogoutRedirectUris,omitempty"   jsonschema:"Allowed post-logout redirect URIs. Optional. A post_logout_redirect_uri supplied to the logout endpoint must match one of these."`
	BackchannelLogoutURI               string                  `json:"backchannelLogoutUri,omitempty"     yaml:"backchannelLogoutUri,omitempty"     jsonschema:"OIDC Back-Channel Logout endpoint. Optional. The server POSTs a logout token here when a session this client shares ends. Absolute http or https URL; public clients must use https."`
	GrantTypes                         []GrantType             `json:"grantTypes,omitempty"               yaml:"grantTypes,omitempty"               jsonschema:"OAuth grant types. Common: [authorization_code, refresh_token] for user apps, [client_credentials] for M2M."`
	ResponseTypes                      []ResponseType          `json:"responseTypes,omitempty"            yaml:"responseTypes,omitempty"            jsonschema:"OAuth response types. Common: [code] for user apps. Omit for M2M."`
	TokenEndpointAuthMethod            TokenEndpointAuthMethod `json:"tokenEndpointAuthMethod,omitempty"  yaml:"tokenEndpointAuthMethod,omitempty"  jsonschema:"Client authentication method. Use 'none' for Public clients, 'client_secret_basic' for Confidential/M2M."`
	PKCERequired                       bool                    `json:"pkceRequired"                       yaml:"pkceRequired"                       jsonschema:"Require PKCE for security. Recommended for all user-interactive flows."`
	PublicClient                       bool                    `json:"publicClient"                       yaml:"publicClient"                       jsonschema:"Identify if client is public (cannot store secrets). Set true for SPA/Mobile."`
	RequirePushedAuthorizationRequests bool                    `json:"requirePushedAuthorizationRequests" yaml:"requirePushedAuthorizationRequests" jsonschema:"Require Pushed Authorization Requests (PAR) per RFC 9126."`
	DPoPBoundAccessTokens              bool                    `json:"dpopBoundAccessTokens"              yaml:"dpopBoundAccessTokens"              jsonschema:"Require DPoP-bound access tokens (RFC 9449)."`
	IncludeActClaim                    bool                    `json:"includeActClaim"                    yaml:"includeActClaim"                    jsonschema:"Include an implicit on-behalf-of 'act' claim (identifying the application entity) in access tokens this client obtains for a user through the authorization code, CIBA or jwt-bearer grant, or through token exchange without an actor token. Agents always include it regardless of this setting."`
	ClientIDMetadataDocument           bool                    `json:"clientIdMetadataDocument,omitempty" yaml:"clientIdMetadataDocument,omitempty" jsonschema:"Registered from a Client ID Metadata Document. The client ID is the document URL and the values must satisfy the document rules. Fixed at creation."`
	Token                              *OAuthTokenConfig       `json:"token,omitempty"                    yaml:"token,omitempty"                    jsonschema:"Token configuration for access tokens and ID tokens"`
	Scopes                             []string                `json:"scopes,omitempty"                   yaml:"scopes,omitempty"                   jsonschema:"Allowed OAuth scopes. Add custom scopes as needed for your application."`
	UserInfo                           *UserInfoConfig         `json:"userInfo,omitempty"                 yaml:"userInfo,omitempty"                 jsonschema:"UserInfo endpoint configuration. Configure user attributes returned from the OIDC userinfo endpoint."`
	ScopeClaims                        map[string][]string     `json:"scopeClaims,omitempty"              yaml:"scopeClaims,omitempty"              jsonschema:"Scope-to-claims mapping. Maps OAuth scopes to user claims for both ID token and userinfo."`
	Certificate                        *Certificate            `json:"certificate,omitempty"              yaml:"certificate,omitempty"              jsonschema:"Application certificate. Optional. For certificate-based authentication or JWT validation."`
	AcrValues                          []string                `json:"acrValues,omitempty"                yaml:"acrValues,omitempty"                jsonschema:"Default ACR values applied when the request does not specify acr_values."`
}

// InboundAuthConfigWithSecret is the wire input wrapper and create/update echo response wrapper.
type InboundAuthConfigWithSecret struct {
	Type        InboundAuthType        `json:"type"             yaml:"type"             jsonschema:"Inbound authentication type. Use 'oauth2' for OAuth/OIDC applications."`
	OAuthConfig *OAuthConfigWithSecret `json:"config,omitempty" yaml:"config,omitempty" jsonschema:"OAuth/OIDC configuration. Required when type is 'oauth2'. Defines OAuth grant types, redirect URIs, client authentication, and PKCE settings."`
}

// InitiatorRequest holds the original HTTP request data that triggered the flow (e.g. the OAuth2
// authorization request). It is persisted with the flow context for redirect-based flows.
type InitiatorRequest struct {
	Headers     map[string][]string `json:"headers,omitempty"     yaml:"headers,omitempty"`
	QueryParams map[string][]string `json:"queryParams,omitempty" yaml:"queryParams,omitempty"`
}

// CurrentRequest holds the HTTP request data driving the current flow step. Unlike InitiatorRequest
// it is transient: it rides on the request context for one execution and is never persisted.
type CurrentRequest struct {
	Headers     map[string][]string
	QueryParams map[string][]string
}

// NodeContext holds the context for a specific node in the flow execution.
//
// TODO: fields on NodeContext are currently exposed directly. Convert to unexported
// fields accessed via getters and setters so that mutation can be encapsulated.
type NodeContext struct {
	Context          context.Context
	initiatorRequest *InitiatorRequest
	boundSubject     string

	ExecutionID   string
	FlowType      FlowType
	EntityID      string
	Verbose       bool
	CurrentAction string
	CurrentNodeID string
	ExecutorMode  string

	NodeProperties map[string]interface{}
	NodeInputs     []Input
	// UserInputs holds the inputs submitted to the flow. Read them through ConsumeInput. A request continuing a
	// paused flow carries only the inputs the paused step asks for, and an unused input is dropped on a pause.
	UserInputs  map[string]string
	RuntimeData map[string]string
	// SharedRuntimeData contains trusted data shared by every frame in the execution.
	SharedRuntimeData map[string]string
	ForwardedData     map[string]interface{}
	// consumedInputs accumulates identifiers of inputs the node has used up
	consumedInputs   []string
	Application      Application
	AuthUser         AuthUser
	ExecutionHistory map[string]*NodeExecutionRecord
}

// ConsumeInput returns the value for key from UserInputs and records key on the consumed
// inputs list. Nodes/ executors should prefer this over direct UserInputs access so the engine
// has a full audit trail of what was used.
func (nc *NodeContext) ConsumeInput(key string) (string, bool) {
	v, ok := nc.UserInputs[key]
	if ok {
		nc.consumedInputs = append(nc.consumedInputs, key)
	}
	return v, ok
}

// AppendConsumedInputs records the given keys on the consumed inputs list without
// reading from UserInputs.
func (nc *NodeContext) AppendConsumedInputs(keys []string) {
	if len(keys) == 0 {
		return
	}
	if nc.consumedInputs == nil {
		nc.consumedInputs = make([]string, 0, len(keys))
	}
	nc.consumedInputs = append(nc.consumedInputs, keys...)
}

// GetConsumedInputs returns the list of input keys that have been consumed by the node
// during this call.
func (nc *NodeContext) GetConsumedInputs() []string {
	return nc.consumedInputs
}

// GetInitiatorRequest returns the original HTTP request that triggered the flow.
func (nc *NodeContext) GetInitiatorRequest() *InitiatorRequest {
	return nc.initiatorRequest
}

// SetInitiatorRequest sets the original HTTP request that triggered the flow.
func (nc *NodeContext) SetInitiatorRequest(req *InitiatorRequest) {
	nc.initiatorRequest = req
}

// GetBoundSubject returns the user the engine bound to a self or administrator-initiated flow execution at its
// start, or "" when the execution has none. It is not an authenticated user.
func (nc *NodeContext) GetBoundSubject() string {
	return nc.boundSubject
}

// SetBoundSubject sets the bound subject the engine copies in. The engine never reads it back.
func (nc *NodeContext) SetBoundSubject(subject string) {
	nc.boundSubject = subject
}

// NodeExecutionRecord represents a record of a node execution in the flow.
type NodeExecutionRecord struct {
	NodeID       string             `json:"nodeId"`
	NodeType     string             `json:"nodeType"`
	ExecutorName string             `json:"executorName,omitempty"`
	ExecutorType ExecutorType       `json:"executorType,omitempty"`
	ExecutorMode string             `json:"executorMode,omitempty"`
	Step         int                `json:"step"`
	Status       FlowStatus         `json:"status"`
	Executions   []ExecutionAttempt `json:"executions"`
	StartTime    int64              `json:"startTime,omitempty"`
	EndTime      int64              `json:"endTime,omitempty"`
}

// GetDuration calculates the duration of the execution in milliseconds.
func (n *NodeExecutionRecord) GetDuration() int64 {
	return getDuration(n.StartTime, n.EndTime)
}

// ExecutionAttempt represents a single execution attempt of a node.
type ExecutionAttempt struct {
	Attempt   int        `json:"attempt"`
	Timestamp int64      `json:"timestamp"`
	Status    FlowStatus `json:"status"`
	StartTime int64      `json:"startTime"`
	EndTime   int64      `json:"endTime"`
}

// GetDuration calculates the duration of the execution attempt in milliseconds.
func (e *ExecutionAttempt) GetDuration() int64 {
	return getDuration(e.StartTime, e.EndTime)
}

// getDuration calculates the duration between startTime and endTime in milliseconds.
func getDuration(startTime int64, endTime int64) int64 {
	if startTime == 0 || endTime == 0 {
		return 0
	}
	return (endTime - startTime) * 1000
}

// Subject identifies the principal for an access evaluation.
type Subject struct {
	Category string `json:"category,omitempty"`
	Type     string `json:"type,omitempty"`
	// ID is optional: a federated identity with no local record is described by GroupIDs and
	// RoleIDs alone.
	ID       string   `json:"id"`
	GroupIDs []string `json:"groupIds,omitempty"`
	// RoleIDs names roles the subject holds without a stored assignment, such as those derived
	// from an external attribute mapping. It is resolved server-side, like GroupIDs, and must never
	// be populated from request input.
	RoleIDs    []string               `json:"roleIds,omitempty"`
	Properties map[string]interface{} `json:"properties,omitempty"`
}

// AccessEvaluationResourceServer identifies the resource server for an access evaluation.
type AccessEvaluationResourceServer struct {
	ID         string                 `json:"id,omitempty"`
	ResourceID string                 `json:"resourceId,omitempty"`
	Properties map[string]interface{} `json:"properties,omitempty"`
}

// Permission identifies the permission string being evaluated.
type Permission struct {
	Name       string                 `json:"name"`
	Properties map[string]interface{} `json:"properties,omitempty"`
}

// AccessEvaluationRequest represents a single fine-grained access evaluation request.
type AccessEvaluationRequest struct {
	Subject        Subject                        `json:"subject"`
	ResourceServer AccessEvaluationResourceServer `json:"resourceServer"`
	Permission     Permission                     `json:"permission"`
	Context        map[string]interface{}         `json:"context,omitempty"`
	// OUID, when set, evaluates the subject's role assignments, direct and through its groups, in
	// this organization unit only. Without it, assignments made in any organization unit count.
	OUID string `json:"ouId,omitempty"`
}

// AccessEvaluationResponse represents a single fine-grained access evaluation response.
type AccessEvaluationResponse struct {
	Decision bool                   `json:"decision"`
	Context  map[string]interface{} `json:"context,omitempty"`
	// GrantedInstead contains provider-authorized alternatives for a denied permission, never JSON input.
	GrantedInstead []string `json:"-"`
}

// AccessEvaluationsRequest represents a batched fine-grained access evaluation request.
type AccessEvaluationsRequest struct {
	Evaluations []AccessEvaluationRequest `json:"evaluations"`
}

// AccessEvaluationContextAuthorizationDetails is the evaluation context key for authorization details. Its value
// is a JSON array (json.RawMessage) of the requested details during a flow and of the granted details at the token
// endpoint.
const AccessEvaluationContextAuthorizationDetails = "authorization_details"

// AccessEvaluationsResponse represents a batched fine-grained access evaluation response.
type AccessEvaluationsResponse struct {
	Evaluations []AccessEvaluationResponse `json:"evaluations"`
}

// Event represents a generic analytics or audit event in the system.
// This is a minimal, generic structure that can represent any type of event.
// Event-specific data should be stored in the Data map.
type Event struct {
	// TraceID is the correlation ID for tracking related events across the system.
	TraceID string `json:"trace_id"`

	// EventID is the unique identifier for this specific event.
	EventID string `json:"event_id"`

	// Type indicates the type/name of the event (e.g., "user.created", "order.completed").
	Type string `json:"type"`

	// Timestamp is when the event occurred.
	Timestamp time.Time `json:"timestamp"`

	// Component is the source component/service that generated the event.
	Component string `json:"component"`

	// Status indicates the outcome of the event (e.g., "success", "failure", "in_progress").
	Status string `json:"status"`

	// ServerIdentifier is the identifier of the deployment that generated the event.
	ServerIdentifier string `json:"server_identifier"`

	// Data contains event-specific structured data.
	// Use this to store any additional information relevant to the event type.
	// Examples:
	//   - user_id, client_id, session_id
	//   - error details, duration, IP address
	//   - business-specific fields
	Data map[string]interface{} `json:"data,omitempty"`
}

// WithStatus sets the status and returns the event for chaining.
func (e *Event) WithStatus(status string) *Event {
	e.Status = status
	return e
}

// WithData sets a data field and returns the event for chaining.
// Use this to add event-specific information like user_id, client_id, error details, etc.
func (e *Event) WithData(key string, value interface{}) *Event {
	if e.Data == nil {
		e.Data = make(map[string]interface{})
	}
	e.Data[key] = value
	return e
}

// WithDataMap sets multiple data fields at once and returns the event for chaining.
func (e *Event) WithDataMap(data map[string]interface{}) *Event {
	if e.Data == nil {
		e.Data = make(map[string]interface{})
	}
	for k, v := range data {
		e.Data[k] = v
	}
	return e
}

// Validate validates the event and returns an error if invalid.
func (e *Event) Validate() error {
	if e == nil {
		return fmt.Errorf("event is nil")
	}

	if e.TraceID == "" {
		return fmt.Errorf("trace_id is required")
	}

	if e.EventID == "" {
		return fmt.Errorf("event_id is required")
	}

	if e.Type == "" {
		return fmt.Errorf("type is required")
	}

	if e.Component == "" {
		return fmt.Errorf("component is required")
	}

	if e.Timestamp.IsZero() {
		return fmt.Errorf("timestamp is required")
	}

	return nil
}

// CaptchaVerificationResult holds the outcome of a captcha token verification.
type CaptchaVerificationResult struct {
	// Success reports whether the provider accepted the token as valid.
	Success bool
}

// CustomAuthnProvider pairs a provider instance with the credential keys it handles.
type CustomAuthnProvider struct {
	Instance AuthnProviderInterface
	Creds    []string
}

// KeyRef identifies a cryptographic key by its ID.
// KeyID takes high precedence over PublicKey when both are present.
// PublicKey is included for convenience when the key is already loaded; it may be nil if not available.
type KeyRef struct {
	KeyID        string
	PublicKey    gocrypto.PublicKey
	PublicKeyJWK map[string]interface{}
}

// PublicKeyFilter specifies criteria for filtering public keys in GetPublicKeys.
type PublicKeyFilter struct {
	KeyID     string
	Algorithm string
}

// CryptoDetails carries algorithm-specific outputs from an Encrypt operation.
// EPK is the generated ephemeral public key for ECDH-ES variants, to be embedded in the JWE header.
// CEK is the content encryption key generated or derived during key establishment.
// Nil CryptoDetails is returned for algorithms that produce no extra output (e.g. AES-GCM).
// For RSA-OAEP, RSA-OAEP-256 and ECDH-ES variants, both EPK (where applicable) and CEK are populated.
// CEK is nil for AES-GCM; EPK is nil for RSA-OAEP and RSA-OAEP-256 (no ephemeral key is generated).
// IV and Tag are set only for AES-GCM Key Wrap (A128GCMKW etc.) and must be embedded in the JWE protected header.
type CryptoDetails struct {
	EPK gocrypto.PublicKey // ECDH-ES variants only; nil for RSA-OAEP, RSA-OAEP-256 and AES-GCM
	CEK []byte             // Generated or derived CEK; nil for AES-GCM
	IV  []byte             // AES-GCM Key Wrap only: IV used to wrap the CEK
	Tag []byte             // AES-GCM Key Wrap only: authentication tag from wrapping the CEK
}

// PublicKeyInfo describes a public key returned by GetPublicKeys.
type PublicKeyInfo struct {
	KeyID string // Unique identifier for the key within the system.
	Kid   string // Key ID used in JWKS and JWT headers; may be the same as KeyID or thumbprint
	// Algorithm is the JWA algorithm name for this key (e.g. "RS256", "ES256", "EdDSA", "ML-DSA-65").
	// Providers must always populate it: it is published verbatim as the JWK "alg" with no fallback.
	Algorithm           string
	PublicKey           gocrypto.PublicKey
	Thumbprint          string
	CertificateDER      []byte
	CertificateChainDER [][]byte // leaf first, then intermediates; nil if not certificate-backed
}

// VCVerifierClientConfig is the configuration of a verifier client that requests and verifies
// verifiable credentials (VCs) over OpenID4VP.
type VCVerifierClientConfig struct {
	VerifierID string
	// DCQL is the credential query sent to the wallet. The engine derives the expected credential
	// type, the requested claims and their allowed values from its first credential query. Every claim
	// listed there is mandatory unless claim_sets or ClaimsOptional says otherwise; credential_sets is
	// not supported. At least one credential query is required, and only one is supported: additional
	// queries are not rejected and still reach the wallet, but their formats are not advertised in
	// vp_formats_supported and their presentations are not verified.
	DCQL DCQLQuery
	// ClaimsOptional accepts a presentation that discloses none of the DCQL query's claims. Its
	// claim_sets still guide the wallet, since DCQL cannot express a set with no required claims.
	ClaimsOptional bool
	// TrustedAuthorities restricts the accepted trust anchors, keyed by the base64url-encoded
	// SubjectKeyId of each anchor certificate; empty means any. The DCQL query must carry the same
	// keys as its trusted_authorities (aki) entries; the engine sends DCQL to the wallet as-is.
	TrustedAuthorities map[string]*x509.Certificate
	// EnforceTrustedIssuer requires the issuer chain to terminate at a trust anchor; nil means the
	// engine default.
	EnforceTrustedIssuer *bool
	// ClientIDScheme selects how the verifier's client_id is formed; empty means x509_san_dns.
	ClientIDScheme ClientIDScheme
	// ClientID is the verifier's client_id, used only with ClientIDSchemePreRegistered.
	ClientID string
	// SubjectClaim is the dotted claim path holding the holder's identifier. When set, a credential
	// without it fails verification. When empty, the sub claim is used, then the key binding
	// thumbprint URN.
	SubjectClaim string
	// ClaimMappings renames verified claims, keyed by dotted VC claim path, to user claim names.
	// Unmapped claims keep their path.
	ClaimMappings map[string]string
	// WalletURI is the base of the wallet deep link; empty means openid4vp://.
	WalletURI string
	// ResponseMode is how the wallet returns the presentation; empty means
	// ResponseModeDirectPostJWT.
	ResponseMode ResponseMode
	// EnforceKeyBinding requires a key binding proof of holder possession; nil means the engine
	// default.
	EnforceKeyBinding *bool
	// VerifierInfo is the request object's verifier_info array of attestations about the verifier
	// (e.g. a registration certificate); empty omits it.
	VerifierInfo []interface{}
}

// ClientIDScheme selects how an OpenID4VP verifier's client_id is formed (OpenID4VP 1.0 §5.9).
type ClientIDScheme string

const (
	// ClientIDSchemePreRegistered uses the configured ClientID as is, without a prefix.
	ClientIDSchemePreRegistered ClientIDScheme = "pre-registered"
	// ClientIDSchemeX509SanDNS prefixes the first DNS SAN of the signing certificate.
	ClientIDSchemeX509SanDNS ClientIDScheme = "x509_san_dns"
	// ClientIDSchemeX509Hash prefixes the SHA-256 hash of the signing certificate.
	ClientIDSchemeX509Hash ClientIDScheme = "x509_hash"
	// ClientIDSchemeRedirectURI prefixes the response URI.
	ClientIDSchemeRedirectURI ClientIDScheme = "redirect_uri"
)

// ResponseMode is how the wallet returns an OpenID4VP authorization response.
type ResponseMode string

const (
	// ResponseModeDirectPost posts the response parameters as a form to the response URI.
	ResponseModeDirectPost ResponseMode = "direct_post"
	// ResponseModeDirectPostJWT posts the response as a JWE encrypted to the verifier.
	ResponseModeDirectPostJWT ResponseMode = "direct_post.jwt"
)

// DCQLQuery is an OpenID4VP Digital Credentials Query Language (DCQL) query.
type DCQLQuery struct {
	Credentials []DCQLCredentialQuery `json:"credentials"`
}

// DCQLCredentialQuery requests a single credential.
type DCQLCredentialQuery struct {
	ID     string            `json:"id"`
	Format string            `json:"format"`
	Meta   *DCQLMeta         `json:"meta,omitempty"`
	Claims []DCQLClaimsQuery `json:"claims,omitempty"`
	// ClaimSets lists the acceptable combinations of claim IDs, most preferred first. When empty,
	// every claim in Claims is required.
	ClaimSets                         [][]string             `json:"claim_sets,omitempty"`
	TrustedAuthorities                []DCQLTrustedAuthority `json:"trusted_authorities,omitempty"`
	RequireCryptographicHolderBinding *bool                  `json:"require_cryptographic_holder_binding,omitempty"`
}

// DCQLMeta carries format-specific credential matching metadata.
type DCQLMeta struct {
	// VCTValues lists the accepted credential types of an SD-JWT VC.
	VCTValues []string `json:"vct_values,omitempty"`
	// DoctypeValue is the accepted document type of an ISO mdoc.
	DoctypeValue string `json:"doctype_value,omitempty"`
	// TypeValues lists the accepted combinations of fully expanded types of a W3C verifiable credential.
	TypeValues [][]string `json:"type_values,omitempty"`
}

// DCQLClaimsQuery selects a single claim by its path, optionally constrained to a set of values.
type DCQLClaimsQuery struct {
	// ID identifies the claim within its credential query; required when ClaimSets is present.
	ID     string        `json:"id,omitempty"`
	Path   []interface{} `json:"path"`
	Values []interface{} `json:"values,omitempty"`
}

// DCQLTrustedAuthority is a per-credential-query trust constraint.
type DCQLTrustedAuthority struct {
	Type   string   `json:"type"`
	Values []string `json:"values"`
}

// VCVerifierParams carries the verification inputs for VCVerifierProvider.Verify.
type VCVerifierParams struct {
	SubjectClaim string
	// CredentialQuery is the requested DCQL credential query for the credential to verify.
	CredentialQuery DCQLCredentialQuery
	// Nonce is the expected holder key binding nonce.
	Nonce string
	// Audience is the expected holder key binding audience.
	Audience string
	// EnforceTrustedIssuer requires the issuer chain to terminate at a configured trust anchor.
	EnforceTrustedIssuer bool
	// TrustedAuthorities restricts the accepted trust anchors, keyed by the base64url-encoded
	// SubjectKeyId of each anchor certificate; empty means any configured anchor.
	TrustedAuthorities map[string]*x509.Certificate
	// EnforceKeyBinding requires a key binding proof of holder possession.
	EnforceKeyBinding bool
	// OtherParams carries format-specific inputs not covered by the fields above. Promote a key
	// to a typed field once a built-in verifier or more than one format relies on it.
	OtherParams map[string]interface{}
}

// VerifiedCredential represents a verifiable credential that has been successfully verified,
// including its format, issuer, type, claims and key binding thumbprint. The verifier has already
// applied its format's disclosure rules, such as rejecting SD-JWT disclosures the query did not request.
type VerifiedCredential struct {
	Format  string
	Issuer  string
	Type    []string
	Subject string
	// Claims is a map of claim paths to their corresponding values, representing the verified claims in the credential.
	Claims               map[string]interface{}
	KeyBindingThumbprint string
}
