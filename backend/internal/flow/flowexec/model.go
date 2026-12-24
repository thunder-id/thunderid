// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package flowexec

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	authncm "github.com/thunder-id/thunderid/internal/authn/common"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/system/error/apierror"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
)

// frame captures the per-call execution state saved when a CALL node pushes execution
// into a callee flow and restored when the callee returns.
type frame struct {
	graph               core.GraphInterface
	flowType            providers.FlowType
	currentNode         core.NodeInterface
	currentNodeResponse *common.NodeResponse
	currentAction       string
	currentSegmentID    string
	runtimeData         map[string]string
	forwardedData       map[string]interface{}
	additionalData      map[string]string
	resumeCallNodeID    string
	signInBounded       bool
	ssoFlowVersion      int
}

// EngineContext holds the overall context used by the flow engine during execution.
//
// TODO: fields on EngineContext are currently exposed directly. Convert to unexported
// fields accessed via getters and setters so that mutation can be encapsulated.
type EngineContext struct {
	Context          context.Context
	initiatorRequest *providers.InitiatorRequest

	ExecutionID string
	FlowType    providers.FlowType
	AppID       string
	Verbose     bool
	// SignInBounded marks a flow whose sign-in is limited to an OU boundary. Set only by the flow
	// execution service and persisted with the context.
	SignInBounded  bool
	UserInputs     map[string]string
	RuntimeData    map[string]string
	ForwardedData  map[string]interface{}
	AdditionalData map[string]string
	TraceID        string

	CurrentNode         core.NodeInterface
	CurrentNodeResponse *common.NodeResponse
	CurrentAction       string
	CurrentSegmentID    string

	// CurrentPromptInputs holds the inputs the prompt the flow is paused on resolved to, with the id
	// of the node that produced them. Persisted with the context and replayed by replayPromptInputs.
	CurrentPromptInputs []providers.Input
	CurrentPromptNodeID string

	Graph       core.GraphInterface
	Application providers.Application

	AuthenticatedUser authncm.AuthenticatedUser
	AuthUser          providers.AuthUser
	Assertion         string
	ExecutionHistory  map[string]*providers.NodeExecutionRecord

	InterceptorSharedData map[string]string
	// consumedInputs holds the identifiers of the inputs read within the current request: through ConsumeInput,
	// as the inputs of a prompt's action, or by an interceptor.
	consumedInputs map[string]struct{}
	// additionalInputs holds the identifiers of the inputs the current request submitted that the flow did not
	// hold before.
	additionalInputs map[string]struct{}
	// requestedInputs holds the identifiers a request continuing the flow may carry, recorded when the flow
	// paused. Nil when continuing is not limited, as before the first pause or after a redirection. Persisted
	// with the context.
	requestedInputs map[string]struct{}
	// nodeVisits counts how many times each node ran within the current request
	nodeVisits map[core.NodeInterface]int
	// executedNodes holds the nodes that executed within the current request, leaving out the ones a
	// condition skipped.
	executedNodes map[core.NodeInterface]struct{}
	// frameStack holds saved call frames. Top is the most recent caller.
	frameStack []*frame
	// sharedRuntimeData is a cross-frame key-value store available to executors that opt in.
	sharedRuntimeData map[string]string
	// SSOHandleIn carries the inbound SSO handle for this request. It is transient: read from
	// the transport at the start of execution and never persisted with the flow context.
	SSOHandleIn string
	// SSOFlowVersion is the current active version of this flow's definition, captured from the
	// flow fetched when the context is loaded. Transient; used by the SSO-Check node to reject
	// sessions established at an incompatible flow version.
	SSOFlowVersion int
	// boundSubject is the user a self or administrator-initiated flow was started for, taken at the start
	// from the caller's token or the administrator's subject input. Persisted with the context and shared by
	// every call frame; executors read it, never write it.
	boundSubject string
	// boundSubjectSource is how boundSubject was established. Persisted and shared as boundSubject is.
	boundSubjectSource providers.BoundSubjectSource
	// authority is what a flow that acts for its caller runs with. Persisted with the context; executors never
	// see it.
	authority *flowAuthority
	// rollbacks lists the changes nodes made, in the order they made them, to undo if the flow ends in an error.
	// Persisted with the context and shared by every call frame.
	rollbacks []rollbackEntry
	// rolledBack marks a step whose failure rolled back the flow's changes. The flow cannot be resumed after
	// it, so its context is removed. Transient, never persisted.
	rolledBack bool
	// SessionFlowID overrides the flow whose SSO session this execution operates on. It is set for
	// sign-out flows, which run a different flow than the one that owns the session: the login (auth)
	// flow id is carried here so the inbound cookie, SSO inputs, and cookie clear all resolve under
	// that flow rather than the running sign-out flow. Empty for all other flows. Transient — re-derived
	// from the application on each context load, never persisted.
	SessionFlowID string
	// RequiredSubjectID is the entity ID of the only subject an authentication flow may sign in, from the
	// client rules of the application's OAuth client, and is empty otherwise.
	// Transient: re-derived on each context load, never persisted.
	RequiredSubjectID string
	// expiresAt is when the stored context expires. Set when the context is first stored and persisted
	// with it, since an update keeps the stored expiry. Zero for a context stored without one.
	expiresAt time.Time
}

// rollbackEntry is a change a node made, which the node undoes if the flow ends in an error.
type rollbackEntry struct {
	FlowID string                   `json:"flowId"`
	NodeID string                   `json:"nodeId"`
	Action providers.RollbackAction `json:"action"`
}

// flowAuthority is the authority a flow that acts for its caller runs with: the caller who started it, as their
// token named them.
type flowAuthority struct {
	Subject     string   `json:"subject"`
	OUID        string   `json:"ouId"`
	Permissions []string `json:"permissions"`
}

// rootFlowType returns the type of the flow the execution started, which a call into another flow does not change.
func (ec *EngineContext) rootFlowType() providers.FlowType {
	if len(ec.frameStack) > 0 {
		return ec.frameStack[0].flowType
	}
	return ec.FlowType
}

// GetInitiatorRequest returns the original HTTP request that triggered the flow.
func (ec *EngineContext) GetInitiatorRequest() *providers.InitiatorRequest {
	return ec.initiatorRequest
}

// SetInitiatorRequest sets the original HTTP request that triggered the flow.
func (ec *EngineContext) SetInitiatorRequest(req *providers.InitiatorRequest) {
	ec.initiatorRequest = req
}

// mergeRuntimeData merges the given data into RuntimeData.
func (ec *EngineContext) mergeRuntimeData(data map[string]string) {
	if ec.RuntimeData == nil {
		ec.RuntimeData = make(map[string]string)
	}
	for k, v := range data {
		ec.RuntimeData[k] = v
	}
}

// pushFrame saves the current execution state as a new frame. Call this before swapping context to the callee.
func (e *EngineContext) pushFrame(resumeCallNodeID string) {
	f := &frame{
		graph:               e.Graph,
		flowType:            e.FlowType,
		currentNode:         e.CurrentNode,
		currentNodeResponse: e.CurrentNodeResponse,
		currentAction:       e.CurrentAction,
		currentSegmentID:    e.CurrentSegmentID,
		runtimeData:         e.RuntimeData,
		forwardedData:       e.ForwardedData,
		additionalData:      e.AdditionalData,
		resumeCallNodeID:    resumeCallNodeID,
		signInBounded:       e.SignInBounded,
		ssoFlowVersion:      e.SSOFlowVersion,
	}
	e.frameStack = append(e.frameStack, f)
}

// popFrame restores the most-recently-pushed frame and removes it from the stack.
// Returns nil when the stack is empty.
func (e *EngineContext) popFrame() *frame {
	if len(e.frameStack) == 0 {
		return nil
	}
	top := e.frameStack[len(e.frameStack)-1]
	e.frameStack = e.frameStack[:len(e.frameStack)-1]

	e.Graph = top.graph
	e.FlowType = top.flowType
	e.SignInBounded = top.signInBounded
	e.CurrentNode = top.currentNode
	e.CurrentNodeResponse = top.currentNodeResponse
	e.CurrentAction = top.currentAction
	e.CurrentSegmentID = top.currentSegmentID
	e.RuntimeData = top.runtimeData
	e.ForwardedData = top.forwardedData
	e.AdditionalData = top.additionalData
	e.SSOFlowVersion = top.ssoFlowVersion
	e.clearPausedPromptInputs()
	return top
}

// recordConsumedInputs notes inputs an executor, a prompt or an interceptor read within the current request.
func (e *EngineContext) recordConsumedInputs(identifiers []string) {
	if len(identifiers) == 0 {
		return
	}
	if e.consumedInputs == nil {
		e.consumedInputs = make(map[string]struct{}, len(identifiers))
	}
	for _, identifier := range identifiers {
		e.consumedInputs[identifier] = struct{}{}
	}
}

// onlyRequestedInputs keeps the inputs of a request continuing the flow that the step it is paused on asks
// for. A nil requestedInputs, before the first pause or after a redirection, keeps every input. The authorization
// params are left out, since only the request that starts a flow can set them.
func (e *EngineContext) onlyRequestedInputs(inputs map[string]string) map[string]string {
	if len(inputs) == 0 {
		return inputs
	}

	accepted := maps.Clone(inputs)
	for identifier := range accepted {
		_, requested := e.requestedInputs[identifier]
		if slices.Contains(authorizationParams, identifier) || (e.requestedInputs != nil && !requested) {
			delete(accepted, identifier)
		}
	}
	return accepted
}

// mergeInputs merges the inputs of a request into the flow's inputs, noting the ones the flow did not hold
// before. A value the flow already holds was used by an earlier step, so a resent one replaces it.
func (e *EngineContext) mergeInputs(inputs map[string]string) {
	if len(inputs) == 0 {
		return
	}
	e.additionalInputs = make(map[string]struct{}, len(inputs))
	for identifier := range inputs {
		if _, held := e.UserInputs[identifier]; !held {
			e.additionalInputs[identifier] = struct{}{}
		}
	}
	e.UserInputs = sysutils.MergeStringMaps(e.UserInputs, inputs)
}

// clearPausedPromptInputs drops the paused-prompt record. It is keyed by node ID, which is only
// unique within a graph, so it must not outlive a caller/callee graph switch: a node in the graph
// being entered that shares the ID would otherwise replay inputs from an unrelated prompt.
func (e *EngineContext) clearPausedPromptInputs() {
	e.CurrentPromptInputs = nil
	e.CurrentPromptNodeID = ""
}

// frameDepth returns the number of saved frames (0 means root flow).
func (e *EngineContext) frameDepth() int {
	return len(e.frameStack)
}

// setSharedRuntimeData writes a value into the cross-frame shared runtime data bucket.
func (e *EngineContext) setSharedRuntimeData(key, value string) {
	if e.sharedRuntimeData == nil {
		e.sharedRuntimeData = make(map[string]string)
	}
	e.sharedRuntimeData[key] = value
}

// getSharedRuntimeData returns a value from the cross-frame shared runtime data bucket.
func (e *EngineContext) getSharedRuntimeData(key string) (string, bool) {
	if e.sharedRuntimeData == nil {
		return "", false
	}
	v, ok := e.sharedRuntimeData[key]
	return v, ok
}

// InterceptorRunnerContext is a self-contained, request-scoped context built by the engine
// for each RunInterceptors call. It carries everything the interceptor service needs without
// requiring access to the engine context itself.
//
// TODO: fields on EngineContext are currently exposed directly. Convert to unexported
// fields accessed via getters and setters so that mutation can be encapsulated.
type InterceptorRunnerContext struct {
	Ctx                  context.Context
	ExecutionID          string
	AppID                string
	FlowType             providers.FlowType
	FlowStatus           providers.FlowStatus
	CurrentNodeID        string
	NodeType             common.NodeType
	SkipInterceptors     []string
	ExecutionPolicy      *providers.ExecutionPolicy
	AllowSegmentRestart  bool
	UserInputs           map[string]string
	ForwardedData        map[string]interface{}
	AdditionalData       map[string]string
	CurrentNodeInputs    []providers.Input
	ResolvedInterceptors []core.InterceptorUnitInterface
	SharedData           map[string]string
	// consumedInputs accumulates identifiers reported as consumed by interceptors
	// during this RunInterceptors call
	consumedInputs []string
}

// AppendConsumedInputs appends the given keys to the accumulator of inputs consumed during
// this RunInterceptors call.
func (c *InterceptorRunnerContext) AppendConsumedInputs(keys []string) {
	if len(keys) == 0 {
		return
	}
	if c.consumedInputs == nil {
		c.consumedInputs = make([]string, 0, len(keys))
	}
	c.consumedInputs = append(c.consumedInputs, keys...)
}

// GetConsumedInputs returns the keys reported via ConsumeInput by interceptors during this
// RunInterceptors call.
func (c *InterceptorRunnerContext) GetConsumedInputs() []string {
	return c.consumedInputs
}

// FlowStep represents the outcome of a individual flow step
type FlowStep struct {
	ExecutionID    string
	Type           common.FlowStepType
	Status         providers.FlowStatus
	ChallengeToken string
	Data           FlowData
	Assertion      string
	ErrorAssertion string
	Error          *tidcommon.ServiceError

	// SSOHandleOut / SSOFlowID carry an SSO session handle minted or reused during this step, and the flow
	// it belongs to, back to the transport layer (the handler). They are not part of the JSON response body.
	SSOHandleOut string
	SSOFlowID    string
	// SSOHandleReused marks SSOHandleOut as the handle the request presented.
	SSOHandleReused bool
	// SSOHandleExpiresAt is when SSOHandleOut's session ends, zero when unknown.
	SSOHandleExpiresAt time.Time
	// SSOClearFlowID carries the flow id whose per-flow SSO cookie the transport layer must clear
	// after this step terminated the session (sign-out). Empty when nothing was cleared. Not part of
	// the JSON response body.
	SSOClearFlowID string
	// SessionData and ClearedSessions are the SSO sessions this step started or reused and ended, in the
	// shape the response body returns them to a caller that holds its handles itself.
	SessionData     []IssuedSessionData
	ClearedSessions []string
	// ExpiresAt is when the paused execution expires. Zero when the step did not pause the flow, or the
	// stored context carries no expiry.
	ExpiresAt time.Time
}

// FlowData holds the data returned by a flow execution step
type FlowData struct {
	Inputs         []providers.Input   `json:"inputs,omitempty"`
	RedirectURL    string              `json:"redirectURL,omitempty"`
	Actions        []common.Action     `json:"actions,omitempty"`
	Meta           interface{}         `json:"meta,omitempty"`
	AdditionalData map[string]string   `json:"additionalData,omitempty"`
	FieldErrors    []common.FieldError `json:"fieldErrors,omitempty"`
}

// FlowResponse represents the flow execution API response body
type FlowResponse struct {
	ExecutionID    string                  `json:"executionId"`
	FlowStatus     string                  `json:"flowStatus"`
	Type           string                  `json:"type,omitempty"`
	ChallengeToken string                  `json:"challengeToken,omitempty"`
	Data           FlowData                `json:"data,omitzero"`
	Assertion      string                  `json:"assertion,omitempty"`
	ErrorAssertion string                  `json:"errorAssertion,omitempty"`
	Error          *apierror.ErrorResponse `json:"error,omitempty"`
	// SessionData lists the SSO sessions this step started, in the shape the request carries them.
	SessionData []IssuedSessionData `json:"sessionData,omitempty"`
	// ClearedSessions lists the flow identifiers whose SSO session this step ended, for the caller to drop.
	ClearedSessions []string `json:"clearedSessions,omitempty"`
	// ExpiresIn is how many seconds the paused execution stays valid. Relative, so a client measures it on its
	// own clock.
	ExpiresIn int64 `json:"expiresIn,omitempty"`
}

// SessionData is one SSO session handle a caller holds, keyed by the identifier of the flow it belongs
// to, as a browser holds it in a per-flow cookie.
type SessionData struct {
	FlowIdentifier string `json:"flowIdentifier"`
	SessionHandle  string `json:"sessionHandle"`
}

// IssuedSessionData is the SSO session a step started or reused, with how long its handle stays usable.
type IssuedSessionData struct {
	SessionData
	ExpiresIn int64 `json:"expiresIn"`
}

// FlowRequest represents the flow execution API request body
type FlowRequest struct {
	FlowID         string            `json:"flowId,omitempty"`
	ApplicationID  string            `json:"applicationId"`
	FlowType       string            `json:"flowType"`
	Handle         string            `json:"handle,omitempty"`
	Verbose        bool              `json:"verbose,omitempty"`
	ExecutionID    string            `json:"executionId"`
	ChallengeToken string            `json:"challengeToken,omitempty"`
	Action         string            `json:"action"`
	Inputs         map[string]string `json:"inputs"`
	SessionData    []SessionData     `json:"sessionData,omitempty"`
	OUID           string            `json:"ouId,omitempty"`
	// ProjectID is the project a user onboarding flow, or a flow selected by its ID, creates its entities in.
	ProjectID string `json:"projectId,omitempty"`
	// MaxAge is the maximum age in seconds of a sign-in the flow may reuse, as OIDC max_age.
	MaxAge *int64 `json:"maxAge,omitempty"`
}

// FlowInitContext represents the context for initiating a new flow with runtime data.
// SharedRuntimeData seeds the cross-frame bucket, so its values stay readable inside flows the
// initiated flow calls.
type FlowInitContext struct {
	ApplicationID     string
	FlowType          string
	RuntimeData       map[string]string
	SharedRuntimeData map[string]string
	InitialInputs     map[string]string
	ExpirySeconds     int64
	InitiatorRequest  *providers.InitiatorRequest
}

// FlowContextDB represents the database row for a flow context.
type FlowContextDB struct {
	ExecutionID string
	Context     string
	ExpiryTime  time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// serializedFrame is the on-disk representation of a single call frame.
type serializedFrame struct {
	GraphID          string  `json:"graphId"`
	CurrentNodeID    *string `json:"currentNodeId,omitempty"`
	CurrentAction    *string `json:"currentAction,omitempty"`
	CurrentSegmentID *string `json:"currentSegmentId,omitempty"`
	RuntimeData      *string `json:"runtimeData,omitempty"`
	ResumeCallNodeID string  `json:"resumeCallNodeId,omitempty"`
	SignInBounded    bool    `json:"signInBounded,omitempty"`
}

// flowContextContent holds all flow state serialized into the CONTEXT JSON column.
type flowContextContent struct {
	AppID                 string  `json:"appId"`
	Verbose               bool    `json:"verbose"`
	SignInBounded         bool    `json:"signInBounded,omitempty"`
	CurrentNodeID         *string `json:"currentNodeId,omitempty"`
	CurrentAction         *string `json:"currentAction,omitempty"`
	CurrentSegmentID      *string `json:"currentSegmentId,omitempty"`
	GraphID               string  `json:"graphId"`
	RuntimeData           *string `json:"runtimeData,omitempty"`
	ExecutionHistory      *string `json:"executionHistory,omitempty"`
	IsAuthenticated       bool    `json:"isAuthenticated"`
	UserID                *string `json:"userId,omitempty"`
	OUID                  *string `json:"ouId,omitempty"`
	UserType              *string `json:"userType,omitempty"`
	UserInputs            *string `json:"userInputs,omitempty"`
	UserAttributes        *string `json:"userAttributes,omitempty"`
	Token                 *string `json:"token,omitempty"`
	AvailableAttributes   *string `json:"availableAttributes,omitempty"`
	AuthUser              *string `json:"authUser,omitempty"`
	InterceptorSharedData *string `json:"interceptorSharedData,omitempty"`
	FrameStack            *string `json:"frameStack,omitempty"`
	SharedRuntimeData     *string `json:"sharedRuntimeData,omitempty"`
	InitiatorRequest      *string `json:"initiatorRequest,omitempty"`
	PromptInputs          *string `json:"promptInputs,omitempty"`
	PromptNodeID          *string `json:"promptNodeId,omitempty"`
	BoundSubject          string  `json:"boundSubject,omitempty"`
	BoundSubjectSource    string  `json:"boundSubjectSource,omitempty"`
	// RequestedInputs is the identifiers a request continuing the flow may carry. Absent when it is not limited.
	RequestedInputs *[]string `json:"requestedInputs,omitempty"`

	Authority *flowAuthority  `json:"authority,omitempty"`
	Rollbacks []rollbackEntry `json:"rollbacks,omitempty"`
}

// graphResolverFunc resolves a flow graph by its flow ID. Used during context deserialization to
// hydrate saved call frames.
type graphResolverFunc func(ctx context.Context, flowID string) (core.GraphInterface, error)

// GetGraphID extracts the graph ID from the context JSON.
func (f *FlowContextDB) GetGraphID(_ context.Context) (string, error) {
	var content flowContextContent
	if err := json.Unmarshal([]byte(f.Context), &content); err != nil {
		return "", err
	}
	return content.GraphID, nil
}

// buildAuthenticatedUser assembles the authenticated user from the serialized context.
func buildAuthenticatedUser(content flowContextContent, userAttributes map[string]interface{}, token string,
	availableAttributes *providers.AttributesResponse) authncm.AuthenticatedUser {
	authenticatedUser := authncm.AuthenticatedUser{
		IsAuthenticated:     content.IsAuthenticated,
		UserID:              "",
		Attributes:          userAttributes,
		Token:               token,
		AvailableAttributes: availableAttributes,
	}
	if content.UserID != nil {
		authenticatedUser.UserID = *content.UserID
	}
	if content.OUID != nil {
		authenticatedUser.OUID = *content.OUID
	}
	if content.UserType != nil {
		authenticatedUser.UserType = *content.UserType
	}

	return authenticatedUser
}

// parsePausedPrompt deserializes the inputs of the prompt the flow is paused on, together with the
// id of the node that produced them. Both are empty when the flow is not paused on a prompt.
func parsePausedPrompt(content flowContextContent) ([]providers.Input, string, error) {
	var promptInputs []providers.Input
	if content.PromptInputs != nil {
		if err := json.Unmarshal([]byte(*content.PromptInputs), &promptInputs); err != nil {
			return nil, "", err
		}
	}

	var promptNodeID string
	if content.PromptNodeID != nil {
		promptNodeID = *content.PromptNodeID
	}

	return promptInputs, promptNodeID, nil
}

// ToEngineContext converts the database model to the flow engine context.
func (f *FlowContextDB) ToEngineContext(ctx context.Context,
	graph core.GraphInterface, resolveGraph graphResolverFunc) (EngineContext, error) {
	var content flowContextContent
	if err := json.Unmarshal([]byte(f.Context), &content); err != nil {
		return EngineContext{}, err
	}
	// Parse user inputs
	var userInputs map[string]string
	if content.UserInputs != nil {
		if err := json.Unmarshal([]byte(*content.UserInputs), &userInputs); err != nil {
			return EngineContext{}, err
		}
	} else {
		userInputs = make(map[string]string)
	}

	// Parse runtime data
	var runtimeData map[string]string
	if content.RuntimeData != nil {
		if err := json.Unmarshal([]byte(*content.RuntimeData), &runtimeData); err != nil {
			return EngineContext{}, err
		}
	} else {
		runtimeData = make(map[string]string)
	}

	// Parse authenticated user attributes
	var userAttributes map[string]interface{}
	if content.UserAttributes != nil {
		if err := json.Unmarshal([]byte(*content.UserAttributes), &userAttributes); err != nil {
			return EngineContext{}, err
		}
	} else {
		userAttributes = make(map[string]interface{})
	}

	var token string
	if content.Token != nil {
		token = *content.Token
	}

	// Parse available attributes
	var availableAttributes *providers.AttributesResponse
	if content.AvailableAttributes != nil && strings.TrimSpace(*content.AvailableAttributes) != "" {
		var attrs providers.AttributesResponse
		if err := json.Unmarshal([]byte(*content.AvailableAttributes), &attrs); err != nil {
			return EngineContext{}, err
		}
		availableAttributes = &attrs
	}

	// Build authenticated user
	authenticatedUser := buildAuthenticatedUser(content, userAttributes, token, availableAttributes)

	// Parse execution history
	var executionHistory map[string]*providers.NodeExecutionRecord
	if content.ExecutionHistory != nil {
		if err := json.Unmarshal([]byte(*content.ExecutionHistory), &executionHistory); err != nil {
			return EngineContext{}, err
		}
	} else {
		executionHistory = make(map[string]*providers.NodeExecutionRecord)
	}

	// Get current node from graph if available
	var currentNode core.NodeInterface
	if content.CurrentNodeID != nil {
		if node, exists := graph.GetNode(*content.CurrentNodeID); exists {
			currentNode = node
		}
	}

	// Get current action
	currentAction := ""
	if content.CurrentAction != nil {
		currentAction = *content.CurrentAction
	}

	// Get current segment ID
	currentSegmentID := ""
	if content.CurrentSegmentID != nil {
		currentSegmentID = *content.CurrentSegmentID
	}

	// Deserialize AuthUser if present
	var authUser providers.AuthUser
	if content.AuthUser != nil {
		if err := json.Unmarshal([]byte(*content.AuthUser), &authUser); err != nil {
			return EngineContext{}, err
		}
	}

	// Parse interceptor shared data
	var interceptorSharedData map[string]string
	if content.InterceptorSharedData != nil {
		if err := json.Unmarshal([]byte(*content.InterceptorSharedData), &interceptorSharedData); err != nil {
			return EngineContext{}, err
		}
	} else {
		interceptorSharedData = make(map[string]string)
	}

	// Parse frame stack
	frameStack, err := f.deserializeFrameStack(ctx, content, resolveGraph)
	if err != nil {
		return EngineContext{}, err
	}

	// Parse shared runtime data
	var sharedRuntimeData map[string]string
	if content.SharedRuntimeData != nil {
		if err := json.Unmarshal([]byte(*content.SharedRuntimeData), &sharedRuntimeData); err != nil {
			return EngineContext{}, err
		}
	}

	// Parse the inputs of the prompt the flow is paused on
	promptInputs, promptNodeID, err := parsePausedPrompt(content)
	if err != nil {
		return EngineContext{}, err
	}

	// Parse initiator request if present
	var initiatorRequest *providers.InitiatorRequest
	if content.InitiatorRequest != nil {
		var req providers.InitiatorRequest
		if err := json.Unmarshal([]byte(*content.InitiatorRequest), &req); err != nil {
			return EngineContext{}, err
		}
		initiatorRequest = &req
	}

	engineCtx := EngineContext{
		Context:               ctx,
		ExecutionID:           f.ExecutionID,
		TraceID:               "", // TraceID is transient and set from request context
		FlowType:              graph.GetType(),
		AppID:                 content.AppID,
		Verbose:               content.Verbose,
		SignInBounded:         content.SignInBounded,
		UserInputs:            userInputs,
		RuntimeData:           runtimeData,
		CurrentNode:           currentNode,
		CurrentAction:         currentAction,
		CurrentSegmentID:      currentSegmentID,
		Graph:                 graph,
		AuthenticatedUser:     authenticatedUser,
		AuthUser:              authUser,
		ExecutionHistory:      executionHistory,
		InterceptorSharedData: interceptorSharedData,
		frameStack:            frameStack,
		sharedRuntimeData:     sharedRuntimeData,
		CurrentPromptInputs:   promptInputs,
		CurrentPromptNodeID:   promptNodeID,
		boundSubject:          content.BoundSubject,
		boundSubjectSource:    providers.BoundSubjectSource(content.BoundSubjectSource),
		authority:             content.Authority,
		rollbacks:             content.Rollbacks,
		expiresAt:             f.ExpiryTime,
	}
	if content.RequestedInputs != nil {
		engineCtx.requestedInputs = make(map[string]struct{}, len(*content.RequestedInputs))
		for _, identifier := range *content.RequestedInputs {
			engineCtx.requestedInputs[identifier] = struct{}{}
		}
	}
	engineCtx.SetInitiatorRequest(initiatorRequest)

	return engineCtx, nil
}

// FromEngineContext converts an EngineContext to the database model for persistence.
func (f *FlowContextDB) FromEngineContext(ctx EngineContext) error {
	// Serialize user inputs
	userInputsJSON, err := json.Marshal(ctx.UserInputs)
	if err != nil {
		return err
	}
	userInputs := string(userInputsJSON)

	// Serialize runtime data
	runtimeDataJSON, err := json.Marshal(ctx.RuntimeData)
	if err != nil {
		return err
	}
	runtimeData := string(runtimeDataJSON)

	// Serialize authenticated user attributes
	userAttributesJSON, err := json.Marshal(ctx.AuthenticatedUser.Attributes)
	if err != nil {
		return err
	}
	userAttributes := string(userAttributesJSON)

	// Serialize execution history
	executionHistoryJSON, err := json.Marshal(ctx.ExecutionHistory)
	if err != nil {
		return err
	}
	executionHistory := string(executionHistoryJSON)

	// Get current node ID
	var currentNodeID *string
	if ctx.CurrentNode != nil {
		nodeID := ctx.CurrentNode.GetID()
		currentNodeID = &nodeID
	}

	// Get current action
	var currentAction *string
	if ctx.CurrentAction != "" {
		currentAction = &ctx.CurrentAction
	}

	// Get current segment ID
	var currentSegmentID *string
	if ctx.CurrentSegmentID != "" {
		currentSegmentID = &ctx.CurrentSegmentID
	}

	// Get authenticated user ID
	var authenticatedUserID *string
	if ctx.AuthenticatedUser.UserID != "" {
		authenticatedUserID = &ctx.AuthenticatedUser.UserID
	}

	// Get organization unit ID
	var oUID *string
	if ctx.AuthenticatedUser.OUID != "" {
		oUID = &ctx.AuthenticatedUser.OUID
	}

	// Get user type
	var userType *string
	if ctx.AuthenticatedUser.UserType != "" {
		userType = &ctx.AuthenticatedUser.UserType
	}

	var token *string
	if ctx.AuthenticatedUser.Token != "" {
		token = &ctx.AuthenticatedUser.Token
	}

	// Serialize available attributes
	var availableAttributes *string
	if ctx.AuthenticatedUser.AvailableAttributes != nil {
		availableAttrsJSON, err := json.Marshal(ctx.AuthenticatedUser.AvailableAttributes)
		if err != nil {
			return err
		}
		availableAttrsStr := string(availableAttrsJSON)
		availableAttributes = &availableAttrsStr
	}

	// Serialize AuthUser if present
	var authUserStr *string
	if ctx.AuthUser.IsAuthenticated() {
		authUserJSON, err := json.Marshal(&ctx.AuthUser)
		if err != nil {
			return err
		}
		s := string(authUserJSON)
		authUserStr = &s
	}

	// Get graph ID
	if ctx.Graph == nil || ctx.Graph.GetID() == "" {
		return fmt.Errorf("graph with a valid ID is required to persist engine context")
	}
	graphID := ctx.Graph.GetID()

	// Serialize interceptorSharedData
	interceptorSharedDataJSON, err := json.Marshal(ctx.InterceptorSharedData)
	if err != nil {
		return err
	}
	interceptorSharedData := string(interceptorSharedDataJSON)

	// Serialize frame stack
	frameStackStr, err := f.serializeFrameStack(ctx.frameStack)
	if err != nil {
		return err
	}

	// Serialize shared runtime data
	var sharedRuntimeDataStr *string
	if len(ctx.sharedRuntimeData) > 0 {
		srdJSON, err := json.Marshal(ctx.sharedRuntimeData)
		if err != nil {
			return err
		}
		s := string(srdJSON)
		sharedRuntimeDataStr = &s
	}

	// Serialize the inputs of the prompt the flow is paused on
	var promptInputsStr, promptNodeIDStr *string
	if len(ctx.CurrentPromptInputs) > 0 && ctx.CurrentPromptNodeID != "" {
		promptInputsJSON, err := json.Marshal(ctx.CurrentPromptInputs)
		if err != nil {
			return err
		}
		s := string(promptInputsJSON)
		promptInputsStr = &s
		nodeID := ctx.CurrentPromptNodeID
		promptNodeIDStr = &nodeID
	}

	// Serialize initiator request if present
	var initiatorRequestStr *string
	if ctx.initiatorRequest != nil {
		initiatorRequestJSON, err := json.Marshal(ctx.initiatorRequest)
		if err != nil {
			return err
		}
		s := string(initiatorRequestJSON)
		initiatorRequestStr = &s
	}

	// An empty list is kept, not stored as null: a step that asks for nothing still limits the next request.
	var requestedInputs *[]string
	if ctx.requestedInputs != nil {
		sorted := slices.AppendSeq(make([]string, 0, len(ctx.requestedInputs)), maps.Keys(ctx.requestedInputs))
		slices.Sort(sorted)
		requestedInputs = &sorted
	}

	content := flowContextContent{
		AppID:                 ctx.AppID,
		Verbose:               ctx.Verbose,
		SignInBounded:         ctx.SignInBounded,
		CurrentNodeID:         currentNodeID,
		CurrentAction:         currentAction,
		CurrentSegmentID:      currentSegmentID,
		GraphID:               graphID,
		RuntimeData:           &runtimeData,
		ExecutionHistory:      &executionHistory,
		IsAuthenticated:       ctx.AuthenticatedUser.IsAuthenticated,
		UserID:                authenticatedUserID,
		OUID:                  oUID,
		UserType:              userType,
		UserInputs:            &userInputs,
		UserAttributes:        &userAttributes,
		Token:                 token,
		AvailableAttributes:   availableAttributes,
		AuthUser:              authUserStr,
		InterceptorSharedData: &interceptorSharedData,
		FrameStack:            frameStackStr,
		SharedRuntimeData:     sharedRuntimeDataStr,
		InitiatorRequest:      initiatorRequestStr,
		PromptInputs:          promptInputsStr,
		PromptNodeID:          promptNodeIDStr,
		BoundSubject:          ctx.boundSubject,
		BoundSubjectSource:    string(ctx.boundSubjectSource),
		Authority:             ctx.authority,
		RequestedInputs:       requestedInputs,
		Rollbacks:             ctx.rollbacks,
	}

	contextJSON, err := json.Marshal(content)
	if err != nil {
		return err
	}

	f.ExecutionID = ctx.ExecutionID
	f.Context = string(contextJSON)
	f.ExpiryTime = ctx.expiresAt
	return nil
}

// deserializeFrameStack reconstructs call frames from persisted content.
// Returns nil without error when FrameStack is absent or resolveGraph is nil.
func (f *FlowContextDB) deserializeFrameStack(ctx context.Context,
	content flowContextContent, resolveGraph graphResolverFunc) ([]*frame, error) {
	if content.FrameStack == nil || resolveGraph == nil {
		return nil, nil
	}

	var serializedFrames []serializedFrame
	if err := json.Unmarshal([]byte(*content.FrameStack), &serializedFrames); err != nil {
		return nil, err
	}

	frames := make([]*frame, 0, len(serializedFrames))
	for _, sf := range serializedFrames {
		frameGraph, err := resolveGraph(ctx, sf.GraphID)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve frame graph %s: %w", sf.GraphID, err)
		}

		var currentNode core.NodeInterface
		if sf.CurrentNodeID != nil {
			if n, exists := frameGraph.GetNode(*sf.CurrentNodeID); exists {
				currentNode = n
			}
		}

		var currentAction, currentSegmentID string
		if sf.CurrentAction != nil {
			currentAction = *sf.CurrentAction
		}
		if sf.CurrentSegmentID != nil {
			currentSegmentID = *sf.CurrentSegmentID
		}

		var runtimeData map[string]string
		if sf.RuntimeData != nil {
			if err := json.Unmarshal([]byte(*sf.RuntimeData), &runtimeData); err != nil {
				return nil, err
			}
		}

		frames = append(frames, &frame{
			graph:            frameGraph,
			flowType:         frameGraph.GetType(),
			currentNode:      currentNode,
			currentAction:    currentAction,
			currentSegmentID: currentSegmentID,
			runtimeData:      runtimeData,
			resumeCallNodeID: sf.ResumeCallNodeID,
			signInBounded:    sf.SignInBounded,
		})
	}

	return frames, nil
}

// serializeFrameStack converts in-memory call frames to a JSON string pointer.
// Returns nil when the stack is empty.
func (f *FlowContextDB) serializeFrameStack(frameStack []*frame) (*string, error) {
	if len(frameStack) == 0 {
		return nil, nil
	}

	serializedFrames := make([]serializedFrame, 0, len(frameStack))
	for _, f := range frameStack {
		if f.graph == nil || f.graph.GetID() == "" {
			return nil, fmt.Errorf("frame graph with a valid ID is required to persist frame stack")
		}

		sf := serializedFrame{
			GraphID:          f.graph.GetID(),
			ResumeCallNodeID: f.resumeCallNodeID,
			SignInBounded:    f.signInBounded,
		}

		if f.currentNode != nil {
			nodeID := f.currentNode.GetID()
			sf.CurrentNodeID = &nodeID
		}
		if f.currentAction != "" {
			sf.CurrentAction = &f.currentAction
		}
		if f.currentSegmentID != "" {
			sf.CurrentSegmentID = &f.currentSegmentID
		}

		if len(f.runtimeData) > 0 {
			b, err := json.Marshal(f.runtimeData)
			if err != nil {
				return nil, err
			}
			s := string(b)
			sf.RuntimeData = &s
		}

		serializedFrames = append(serializedFrames, sf)
	}

	b, err := json.Marshal(serializedFrames)
	if err != nil {
		return nil, err
	}

	s := string(b)
	return &s, nil
}
