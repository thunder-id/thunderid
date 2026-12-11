// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package flowexec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/flow/executor"
	"github.com/thunder-id/thunderid/internal/flow/executormeta"
	"github.com/thunder-id/thunderid/internal/flow/graphbuilder"
	"github.com/thunder-id/thunderid/internal/flow/session"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/observability/event"
	"github.com/thunder-id/thunderid/internal/system/security"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
)

// maxCallDepth is the maximum number of nested call frames allowed
const maxCallDepth = 10

// flowEngineInterface defines the interface for the flow engine.
type flowEngineInterface interface {
	Execute(ctx *EngineContext) (FlowStep, *tidcommon.ServiceError)
}

// variableValueProvider supplies the values the variables of a flow hold for an organization unit it was shared with,
// where they differ from the owner's defaults, when the application driving the flow is owned by or shared with that
// unit. An engine given none leaves every flow on the defaults its owner declared.
type variableValueProvider interface {
	GetEffectiveVariableValues(
		ctx context.Context, flowID string, app providers.Application, ouID string,
	) (map[string]string, *tidcommon.ServiceError)
}

// FlowEngine is the main engine implementation for orchestrating flow executions.
type flowEngine struct {
	executorRegistry       executor.ExecutorRegistryInterface
	interceptorRunner      InterceptorRunnerInterface
	observabilitySvc       providers.ObservabilityProvider
	flowProvider           providers.FlowProvider
	graphBuilder           graphbuilder.GraphBuilderInterface
	variableValuesProvider variableValueProvider
	logger                 *log.Logger
}

// newFlowEngine creates a new flow engine with the given dependencies.
func newFlowEngine(
	executorRegistry executor.ExecutorRegistryInterface,
	interceptorRunner InterceptorRunnerInterface,
	observabilitySvc providers.ObservabilityProvider,
	flowProvider providers.FlowProvider,
	graphBuilder graphbuilder.GraphBuilderInterface,
	variableValuesProvider variableValueProvider,
) flowEngineInterface {
	return &flowEngine{
		executorRegistry:       executorRegistry,
		interceptorRunner:      interceptorRunner,
		observabilitySvc:       observabilitySvc,
		flowProvider:           flowProvider,
		graphBuilder:           graphBuilder,
		variableValuesProvider: variableValuesProvider,
		logger:                 log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowEngine")),
	}
}

// Execute executes a step in the flow
func (fe *flowEngine) Execute(ctx *EngineContext) (FlowStep, *tidcommon.ServiceError) {
	flowStep, svcErr := fe.executeRequest(ctx)
	if svcErr == nil && flowStep.Status != providers.FlowStatusComplete {
		requested := fe.pausedStepInputs(ctx, &flowStep)
		fe.dropUnusedInputs(ctx, requested)
		fe.recordRequestedInputs(ctx, &flowStep, requested)
	}
	return flowStep, svcErr
}

// executeRequest runs the flow from the current node until it needs the user, ends, or fails.
func (fe *flowEngine) executeRequest(ctx *EngineContext) (FlowStep, *tidcommon.ServiceError) {
	logger := fe.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))

	flowStep := FlowStep{
		ExecutionID: ctx.ExecutionID,
	}

	// Track flow execution start time
	flowStartTime := time.Now().UnixMilli()

	// Publish flow started event (only if this is the first execution - check if ExecutionHistory is empty)
	if len(ctx.ExecutionHistory) == 0 {
		publishFlowStartedEvent(ctx, fe.observabilitySvc)
	}

	if err := fe.setCurrentExecutionNode(ctx, logger); err != nil {
		// Publish flow failed event before returning error
		publishFlowFailedEvent(ctx, err, flowStartTime, time.Now().UnixMilli(), fe.observabilitySvc)
		return flowStep, err
	}

	currentNode := ctx.CurrentNode

	// Run PRE_REQUEST interceptors once before any node executes.
	isSuccess, svcErr := fe.runInterceptors(
		providers.InterceptorModePreRequest, ctx, nil, &flowStep)
	if svcErr != nil {
		publishFlowFailedEvent(ctx, svcErr, flowStartTime, time.Now().UnixMilli(), fe.observabilitySvc)
		return flowStep, svcErr
	}
	if !isSuccess {
		// Check if flow failed or just incomplete
		if flowStep.Status == providers.FlowStatusError {
			publishFlowFailedEvent(ctx, nil, flowStartTime, time.Now().UnixMilli(), fe.observabilitySvc)
		}
		if _, svcErr := fe.runPostRequestInterceptorsOnExit(ctx, &flowStep, flowStartTime); svcErr != nil {
			// Ignore POST_REQUEST interceptor failures or continuation conditions,
			// since this is already a flow exit scenario.
			return flowStep, svcErr
		}
		return flowStep, nil
	}

	// Execute the graph nodes until a terminal condition is met or currentNode is nil
	for currentNode != nil {
		nodeForCleanup := currentNode
		nextNode, exitFlow, svcErr := fe.executeNodePackage(ctx, currentNode, &flowStep, flowStartTime)

		fe.clearNodePackageOneTimeUseInputs(ctx, nodeForCleanup)
		if svcErr != nil {
			return flowStep, svcErr
		}

		if exitFlow {
			return flowStep, nil
		}
		currentNode = nextNode
	}

	// If we reach here, it means the all flow nodes has been executed successfully
	flowStep.Status = providers.FlowStatusComplete
	if ctx.Assertion != "" {
		flowStep.Assertion = ctx.Assertion
	}
	if len(ctx.AdditionalData) > 0 {
		flowStep.Data.AdditionalData = ctx.AdditionalData
	}

	// Run POST_REQUEST interceptors after all nodes have been processed
	isSuccess, svcErr = fe.runPostRequestInterceptorsOnExit(ctx, &flowStep, flowStartTime)
	if svcErr != nil {
		return flowStep, svcErr
	}
	if !isSuccess {
		return flowStep, nil
	}

	// Publish flow completed event
	flowEndTime := time.Now().UnixMilli()
	publishFlowCompletedEvent(ctx, flowStartTime, flowEndTime, fe.observabilitySvc)

	return flowStep, nil
}

// executeNodePackage runs the PRE_NODE interceptors, the node, and the POST_NODE
// interceptors as a single package. It returns the next node to execute, whether the outer
// flow loop should exit (in which case the caller should return without treating it as an
// error), and any service error.
func (fe *flowEngine) executeNodePackage(ctx *EngineContext,
	currentNode core.NodeInterface, flowStep *FlowStep, flowStartTime int64) (
	core.NodeInterface, bool, *tidcommon.ServiceError) {
	logger := fe.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID),
		log.String(log.LoggerKeyNodeID, currentNode.GetID()), log.String("nodeType", string(currentNode.GetType())))

	logger.Debug(ctx.Context, "Executing node")

	if ctx.nodeVisits == nil {
		ctx.nodeVisits = make(map[core.NodeInterface]int)
	}
	ctx.nodeVisits[currentNode]++
	if ctx.nodeVisits[currentNode] > maxNodeVisitsPerRequest {
		logger.Error(ctx.Context, "Node exceeded the visit limit within a request, the flow is cycling "+
			"without pausing for user input", log.Int("limit", maxNodeVisitsPerRequest))
		publishFlowFailedEvent(ctx, &tidcommon.InternalServerError, flowStartTime, time.Now().UnixMilli(),
			fe.observabilitySvc)
		return nil, false, &tidcommon.InternalServerError
	}

	// SSO inputs ride on the context (transient, never persisted, and off the engine contract);
	// only the SSO-Check, Session and auth assert nodes read them.
	ssoCtx := session.WithSSOInputs(ctx.Context, session.SSOInputs{
		Handle:      ctx.SSOHandleIn,
		FlowID:      ssoFlowID(ctx),
		FlowVersion: ctx.SSOFlowVersion,
	})
	// The application's subject type constraints ride on the context for the same reason: the authn
	// providers enforce them below the flow graph, so no node has to carry or check them. Only an
	// authentication flow signs a subject in to the application; the other flow types resolve the
	// eligible entity types through their own executors.
	nodeCtxContext := ssoCtx
	if ctx.FlowType == providers.FlowTypeAuthentication {
		nodeCtxContext = authnprovidercm.WithSubjectTypeConstraints(ssoCtx, authnprovidercm.SubjectTypeConstraints{
			AllowedUserTypes:  ctx.Application.AllowedUserTypes,
			AllowedAgentTypes: ctx.Application.AllowedAgentTypes,
			RequiredSubjectID: ctx.RequiredSubjectID,
		})
	}
	// A recovery flow is marked too, so the default provider checks its proofs at the recovery plane. So is an
	// administrator-initiated flow, whose user recovers access through it, as in an administrator-started
	// credential reset.
	if ctx.FlowType == providers.FlowTypeRecovery || ctx.FlowType == providers.FlowTypeAdminInitiated {
		nodeCtxContext = authnprovidercm.WithRecoveryProof(nodeCtxContext)
	}
	// A bounded flow carries its sign-in boundary the same way. It is read now so an ouId or a subject an
	// earlier step set is picked up.
	if ctx.SignInBounded {
		nodeCtxContext = authnprovidercm.WithSignInBoundary(nodeCtxContext, signInBoundary(ctx))
	}
	fe.replayPromptInputs(ctx)

	nodeCtx := &providers.NodeContext{
		Context:           nodeCtxContext,
		ExecutionID:       ctx.ExecutionID,
		FlowType:          ctx.FlowType,
		EntityID:          ctx.AppID,
		CurrentAction:     ctx.CurrentAction,
		Verbose:           ctx.Verbose,
		NodeInputs:        getNodeInputs(ctx.CurrentNode),
		UserInputs:        ctx.UserInputs,
		CurrentNodeID:     ctx.CurrentNode.GetID(),
		RuntimeData:       ctx.RuntimeData,
		SharedRuntimeData: ctx.sharedRuntimeData,
		ForwardedData:     ctx.ForwardedData,
		Application:       ctx.Application,
		AuthUser:          ctx.AuthUser,
		ExecutionHistory:  ctx.ExecutionHistory,
	}
	nodeCtx.SetInitiatorRequest(ctx.GetInitiatorRequest())
	nodeCtx.SetBoundSubject(ctx.boundSubject)
	if nodeCtx.NodeInputs == nil {
		nodeCtx.NodeInputs = make([]providers.Input, 0)
	}
	if nodeCtx.UserInputs == nil {
		nodeCtx.UserInputs = make(map[string]string)
	}
	if nodeCtx.RuntimeData == nil {
		nodeCtx.RuntimeData = make(map[string]string)
	}
	if nodeCtx.ForwardedData == nil {
		nodeCtx.ForwardedData = make(map[string]interface{})
	}

	// Clear ForwardedData from engine context after passing to node context
	// This ensures ForwardedData is only available to the immediate next node
	ctx.ForwardedData = nil

	// Check if the node should be executed based on its condition
	if !currentNode.ShouldExecute(nodeCtx) {
		logger.Debug(ctx.Context, "Skipping node due to unmet condition")
		nextNode, svcErr := fe.skipToNextNode(ctx, currentNode, logger)
		if svcErr != nil {
			return nil, false, svcErr
		}
		return nextNode, false, nil
	}
	if ctx.executedNodes == nil {
		ctx.executedNodes = make(map[core.NodeInterface]struct{})
	}
	ctx.executedNodes[currentNode] = struct{}{}

	if svcErr := fe.setNodeExecutor(ctx.Context, currentNode, logger); svcErr != nil {
		return nil, false, svcErr
	}

	// Run PRE_NODE interceptors before the node executes
	isSuccess, svcErr := fe.runInterceptors(providers.InterceptorModePreNode, ctx, currentNode, flowStep)
	if svcErr != nil {
		publishFlowFailedEvent(ctx, svcErr, flowStartTime, time.Now().UnixMilli(), fe.observabilitySvc)
		return nil, false, svcErr
	}
	if !isSuccess {
		// Drain node-scope consumed inputs before the request-scope cleanup wipes the list
		fe.clearNodePackageOneTimeUseInputs(ctx, currentNode)
		if _, svcErr := fe.runPostRequestInterceptorsOnExit(ctx, flowStep, flowStartTime); svcErr != nil {
			// Ignore POST_REQUEST interceptor failures or continuation conditions,
			// since this is already a flow exit scenario.
			return nil, false, svcErr
		}
		return nil, true, nil
	}

	executionStartTime := time.Now().UnixMilli()

	// Publish node execution started event
	publishNodeExecutionStartedEvent(ctx, currentNode, fe.observabilitySvc)

	nodeResp, nodeErr := currentNode.Execute(nodeCtx)
	if nodeErr == nil {
		nodeErr = fe.applyVariableValues(ctx, currentNode, nodeResp, logger)
	}
	executionEndTime := time.Now().UnixMilli()

	ctx.recordConsumedInputs(nodeCtx.GetConsumedInputs())

	// Clear sensitive inputs from context after executor has consumed them
	fe.clearSensitiveInputs(ctx, currentNode)

	recordNodeExecution(ctx, currentNode, nodeResp, nodeErr, executionStartTime, executionEndTime)

	// Publish node execution completed or failed event
	publishNodeExecutionCompletedEvent(
		ctx, currentNode, nodeResp, nodeErr,
		executionStartTime, executionEndTime, fe.observabilitySvc,
	)

	if nodeErr != nil {
		// Publish flow failed event before returning error
		publishFlowFailedEvent(ctx, nodeErr, flowStartTime, time.Now().UnixMilli(), fe.observabilitySvc)
		return nil, false, nodeErr
	}

	fe.trackPresentedOptionalInputs(ctx, nodeResp)
	fe.updateContextWithNodeResponse(ctx, nodeResp)

	nextNode, continueExecution, svcErr := fe.processNodeResponse(ctx, nodeResp, flowStep, logger)
	if svcErr != nil {
		// Publish flow failed event before returning error
		publishFlowFailedEvent(ctx, svcErr, flowStartTime, time.Now().UnixMilli(), fe.observabilitySvc)
		return nil, false, svcErr
	}
	if !continueExecution {
		// Drain node-scope consumed inputs before the request-scope cleanup wipes the list
		fe.clearNodePackageOneTimeUseInputs(ctx, currentNode)
		// Run POST_REQUEST interceptors for incomplete flows to allow cleanup
		if _, svcErr := fe.runPostRequestInterceptorsOnExit(ctx, flowStep, flowStartTime); svcErr != nil {
			// Ignore POST_REQUEST interceptor failures or continuation conditions,
			// since this is already a flow exit scenario
			return nil, false, svcErr
		}
		return nil, true, nil
	}

	// Run POST_NODE interceptors after the node executes
	isSuccess, svcErr = fe.runInterceptors(providers.InterceptorModePostNode, ctx, currentNode, flowStep)
	if svcErr != nil {
		publishFlowFailedEvent(ctx, svcErr, flowStartTime, time.Now().UnixMilli(), fe.observabilitySvc)
		return nil, false, svcErr
	}
	if !isSuccess {
		// Drain node-scope consumed inputs before the request-scope cleanup wipes the list
		fe.clearNodePackageOneTimeUseInputs(ctx, currentNode)
		if _, svcErr := fe.runPostRequestInterceptorsOnExit(ctx, flowStep, flowStartTime); svcErr != nil {
			// Ignore POST_REQUEST interceptor failures or continuation conditions,
			// since this is already a flow exit scenario
			return nil, false, svcErr
		}
		return nil, true, nil
	}

	return nextNode, false, nil
}

// runInterceptors builds an InterceptorRunnerContext from the engine context, delegates to the
// interceptor runner, updates the engine context with the response, and processes the response
// to populate the FlowStep if needed.
// Returns (true, nil) if execution should continue, (false, nil) if the flow should stop
// (INCOMPLETE), or (false, svcErr) on failure.
func (fe *flowEngine) runInterceptors(
	mode providers.InterceptorMode, ctx *EngineContext, node core.NodeInterface,
	flowStep *FlowStep) (bool, *tidcommon.ServiceError) {
	if ctx.Graph == nil {
		return true, nil
	}

	// Determine current node info for scoping and interceptor execution context.
	currentNode := ctx.CurrentNode
	if node != nil {
		currentNode = node
	}

	var currentNodeID string
	var nodeType common.NodeType
	var skipInterceptors []string
	var executionPolicy *providers.ExecutionPolicy
	if currentNode != nil {
		currentNodeID = currentNode.GetID()
		nodeType = currentNode.GetType()
		skipInterceptors = extractSkipInterceptors(currentNode)
		executionPolicy = currentNode.GetExecutionPolicy()
	}

	isSegRestartAllowed := fe.isSegmentRestartAllowed(ctx, fe.logger)

	execCtx := &InterceptorRunnerContext{
		Ctx:                  ctx.Context,
		ExecutionID:          ctx.ExecutionID,
		AppID:                ctx.AppID,
		FlowType:             ctx.FlowType,
		FlowStatus:           flowStep.Status,
		CurrentNodeID:        currentNodeID,
		NodeType:             nodeType,
		SkipInterceptors:     skipInterceptors,
		ExecutionPolicy:      executionPolicy,
		AllowSegmentRestart:  isSegRestartAllowed,
		UserInputs:           maps.Clone(ctx.UserInputs),
		ForwardedData:        maps.Clone(ctx.ForwardedData),
		AdditionalData:       maps.Clone(ctx.AdditionalData),
		CurrentNodeInputs:    getNodeInputs(currentNode),
		ResolvedInterceptors: ctx.Graph.GetInterceptors(mode),
		SharedData:           ctx.InterceptorSharedData,
	}
	if execCtx.SharedData == nil {
		execCtx.SharedData = make(map[string]string)
	}
	if ctx.interceptorRequestData == nil {
		ctx.interceptorRequestData = make(map[string]string)
	}
	execCtx.RequestData = ctx.interceptorRequestData

	resp, svcErr := fe.interceptorRunner.runInterceptors(mode, execCtx)
	if svcErr != nil {
		return false, svcErr
	}

	ctx.recordConsumedInputs(execCtx.GetConsumedInputs())
	fe.updateContextWithInterceptorResponse(ctx, resp)

	continueExecution := fe.processInterceptorResponse(resp, flowStep)
	return continueExecution, nil
}

// extractSkipInterceptors reads the skipInterceptors property from a node's properties
// and returns it as a string slice.
func extractSkipInterceptors(node core.NodeInterface) []string {
	props := node.GetProperties()
	if props == nil {
		return nil
	}
	val, ok := props[common.NodePropertySkipInterceptors]
	if !ok {
		return nil
	}
	skipList, ok := val.([]interface{})
	if !ok {
		return nil
	}
	result := make([]string, 0, len(skipList))
	for _, item := range skipList {
		if name, ok := item.(string); ok {
			result = append(result, name)
		}
	}
	return result
}

// runPostRequestInterceptorsOnExit runs POST_REQUEST interceptors when the flow is about to return.
// It handles error publishing for interceptor failures and flow error statuses. Consumed
// one-time-use inputs declared by request-scoped interceptors are cleared after the
// POST_REQUEST stage completes.
// Returns (true, nil) if execution should continue, (false, nil) if the flow should stop,
// or (false, svcErr) on interceptor failure.
func (fe *flowEngine) runPostRequestInterceptorsOnExit(
	ctx *EngineContext, flowStep *FlowStep, flowStartTime int64) (bool, *tidcommon.ServiceError) {
	interceptorExecSuccess, svcErr := fe.runInterceptors(
		providers.InterceptorModePostRequest, ctx, nil, flowStep)

	fe.clearRequestPackageOneTimeUseInputs(ctx)

	if svcErr != nil {
		publishFlowFailedEvent(ctx, svcErr, flowStartTime, time.Now().UnixMilli(), fe.observabilitySvc)
		return false, svcErr
	}
	if !interceptorExecSuccess {
		if flowStep.Status == providers.FlowStatusError {
			publishFlowFailedEvent(ctx, nil, flowStartTime, time.Now().UnixMilli(), fe.observabilitySvc)
		}
		return false, nil
	}

	return true, nil
}

// applyVariableValues makes a VARIABLES node resolve to the values its flow holds for the organization unit a prompt
// picked, when the flow was shared with that unit. A flow resolves for no other unit: not the one that owns the flow
// nor the one that owns the application. A flow the unit owns, or does not hold, runs on its own defaults. A connection
// variable that is still without a connection then goes on to the onFailure node of the VARIABLES node, a prompt that
// shows the failure, or stops the flow when the node has none.
func (fe *flowEngine) applyVariableValues(
	ctx *EngineContext, node core.NodeInterface, nodeResp *common.NodeResponse, logger *log.Logger,
) *tidcommon.ServiceError {
	if nodeResp == nil || node.GetType() != common.NodeTypeVariables {
		return nil
	}
	if nodeResp.RuntimeData == nil {
		nodeResp.RuntimeData = make(map[string]string)
	}
	if svcErr := fe.applyHeldValues(ctx, node, nodeResp, logger); svcErr != nil {
		return svcErr
	}
	if unset := core.UnsetConnectionVariables(node, nodeResp.RuntimeData); len(unset) > 0 {
		logger.Warn(ctx.Context, "The flow needs a connection that is not set for the organization unit",
			log.String("flowID", ctx.Graph.GetID()), log.String("ouID", ctx.RuntimeData[common.RuntimeKeyOUID]),
			log.String("variables", strings.Join(unset, ",")))
		onFailure := ""
		if variablesNode, ok := node.(core.VariablesNodeInterface); ok {
			onFailure = variablesNode.GetOnFailure()
		}
		if onFailure == "" {
			return &ErrorFlowConnectionNotSet
		}
		fe.forgetOUSelection(ctx)
		nodeResp.Status = common.NodeStatusForward
		nodeResp.NextNodeID = onFailure
		nodeResp.Error = &ErrorFlowConnectionNotSet
		if jsonBytes, err := json.Marshal(&ErrorFlowConnectionNotSet); err == nil {
			nodeResp.RuntimeData["failureReasonJSON"] = string(jsonBytes)
		}
	}
	return nil
}

// forgetOUSelection drops the organization unit a step of the flow picked, and the selection the user submitted for it,
// so that a flow that goes on to an onFailure node and then back to the OU resolver asks for the organization unit
// again, instead of keeping the one that just failed. An organization unit fixed before the flow ran stays.
func (fe *flowEngine) forgetOUSelection(ctx *EngineContext) {
	if ctx.RuntimeData[common.RuntimeKeyOUFixed] != "true" {
		delete(ctx.RuntimeData, common.RuntimeKeyOUID)
	}
	// TODO: The engine should not know the OU resolver executor or its input names. Have the node or executor layer
	// expose the inputs to clear, instead of matching the executor name and the "ouHandle" literal here.
	delete(ctx.UserInputs, common.RuntimeKeyOUID)
	delete(ctx.UserInputs, "ouHandle")
	if ctx.Graph == nil {
		return
	}
	for _, n := range ctx.Graph.GetNodes() {
		resolver, ok := n.(core.ExecutorBackedNodeInterface)
		if !ok || resolver.GetExecutorName() != executormeta.ExecutorNameOUResolver {
			continue
		}
		for _, input := range resolver.GetInputs() {
			delete(ctx.UserInputs, input.Identifier)
		}
	}
}

// applyHeldValues puts the values the organization unit a prompt picked holds in place of the defaults.
func (fe *flowEngine) applyHeldValues(
	ctx *EngineContext, node core.NodeInterface, nodeResp *common.NodeResponse, logger *log.Logger,
) *tidcommon.ServiceError {
	unit := ctx.RuntimeData[common.RuntimeKeyOUID]
	if fe.variableValuesProvider == nil || ctx.Graph == nil || ctx.Graph.GetID() == "" || unit == "" {
		return nil
	}
	raws, svcErr := fe.variableValuesProvider.GetEffectiveVariableValues(
		ctx.Context, ctx.Graph.GetID(), ctx.Application, unit)
	if svcErr != nil {
		logger.Error(ctx.Context, "Failed to read the values of the variables for the organization unit",
			log.String("flowID", ctx.Graph.GetID()), log.String("ouID", unit), log.String("code", svcErr.Code))
		return &tidcommon.InternalServerError
	}
	values, err := core.VariableRuntimeValues(node, raws)
	if err != nil {
		logger.Error(ctx.Context, "The value of a variable is not usable", log.Error(err))
		return &tidcommon.InternalServerError
	}
	maps.Copy(nodeResp.RuntimeData, values)
	return nil
}

// trackPresentedOptionalInputs records the optional inputs presented in an incomplete view response
// into the node response's runtime data so they can be skipped in subsequent execution steps.
func (fe *flowEngine) trackPresentedOptionalInputs(ctx *EngineContext, nodeResp *common.NodeResponse) {
	if nodeResp == nil || nodeResp.Status != common.NodeStatusIncomplete ||
		nodeResp.Type != common.NodeResponseTypeView || len(nodeResp.Inputs) == 0 {
		return
	}

	optionalIdentifiers := make([]string, 0, len(nodeResp.Inputs))
	for _, input := range nodeResp.Inputs {
		if !input.Required {
			optionalIdentifiers = append(optionalIdentifiers, input.Identifier)
		}
	}
	if len(optionalIdentifiers) == 0 {
		return
	}

	if nodeResp.RuntimeData == nil {
		nodeResp.RuntimeData = make(map[string]string)
	}

	raw := nodeResp.RuntimeData[common.RuntimeKeyPresentedOptionalInputs]
	if raw == "" && ctx != nil {
		raw = ctx.RuntimeData[common.RuntimeKeyPresentedOptionalInputs]
	}

	nodeResp.RuntimeData[common.RuntimeKeyPresentedOptionalInputs] =
		core.MergePresentedOptionalInputIdentifiers(raw, optionalIdentifiers)
}

// setCurrentExecutionNode sets the current execution node in the context.
func (fe *flowEngine) setCurrentExecutionNode(ctx *EngineContext,
	logger *log.Logger) *tidcommon.ServiceError {
	graph := ctx.Graph
	if graph == nil {
		logger.Error(ctx.Context, "Flow graph is not initialized in the context")
		return &tidcommon.InternalServerError
	}

	currentNode := ctx.CurrentNode
	if currentNode == nil {
		logger.Debug(ctx.Context, "Current node is nil. Setting start node as the current node.")
		var err error
		currentNode, err = graph.GetStartNode()
		if err != nil {
			logger.Error(ctx.Context, "Start node not found in the flow graph", log.Error(err))
			return &tidcommon.InternalServerError
		}
		ctx.CurrentNode = currentNode
	}

	// Initialize execution history map if needed
	if ctx.ExecutionHistory == nil {
		ctx.ExecutionHistory = make(map[string]*providers.NodeExecutionRecord)
	}

	return nil
}

// getNodeInputs extracts required inputs for a node.
func getNodeInputs(node core.NodeInterface) []providers.Input {
	if execNode, ok := node.(core.ExecutorBackedNodeInterface); ok {
		return execNode.GetInputs()
	}
	if promptNode, ok := node.(core.PromptNodeInterface); ok {
		var inputs []providers.Input
		for _, prompt := range promptNode.GetPrompts() {
			inputs = append(inputs, prompt.Inputs...)
		}
		return inputs
	}
	return nil
}

// setNodeExecutor sets the executor for the given node if it is not already set.
func (fe *flowEngine) setNodeExecutor(
	ctx context.Context, node core.NodeInterface, logger *log.Logger) *tidcommon.ServiceError {
	if node.GetType() != common.NodeTypeTaskExecution {
		return nil
	}
	executableNode, ok := node.(core.ExecutorBackedNodeInterface)
	if !ok {
		logger.Error(ctx, "Task execution node does not implement ExecutorBackedNodeInterface")
		return &tidcommon.InternalServerError
	}

	// Return if executor is already set
	if executableNode.GetExecutor() != nil {
		return nil
	}

	logger.Debug(ctx, "Executor not set for the node. Constructing executor.")

	executorName := executableNode.GetExecutorName()
	if executorName == "" {
		logger.Error(ctx, "Executor name not configured for executable node")
		return &tidcommon.InternalServerError
	}

	executor, err := fe.getExecutorByName(executorName)
	if err != nil {
		logger.Error(ctx, "Error constructing executor for node",
			log.String(log.LoggerKeyExecutorName, executorName), log.Error(err))
		return &tidcommon.InternalServerError
	}

	executableNode.SetExecutor(executor)
	return nil
}

// getExecutorByName retrieves executor instance from the executor registry.
func (fe *flowEngine) getExecutorByName(executorName string) (providers.Executor, error) {
	exec, err := fe.executorRegistry.GetExecutor(executorName)
	if err != nil {
		return nil, fmt.Errorf("failed to get executor '%s': %w", executorName, err)
	}

	return exec, nil
}

// clearSensitiveInputs removes sensitive user inputs from the engine context after a node has executed.
// This cleanup is only applied for authentication flows.
func (fe *flowEngine) clearSensitiveInputs(ctx *EngineContext, node core.NodeInterface) {
	if ctx.FlowType != providers.FlowTypeAuthentication {
		return
	}

	execNode, ok := node.(core.ExecutorBackedNodeInterface)
	if !ok {
		return
	}

	// Get inputs from the node configuration. If the node does not define its own inputs,
	// fall back to the executor's default inputs.
	inputs := execNode.GetInputs()
	if len(inputs) == 0 {
		if executor := execNode.GetExecutor(); executor != nil {
			inputs = executor.GetDefaultInputs()
		}
	}

	for _, input := range inputs {
		if input.IsSensitive() {
			delete(ctx.UserInputs, input.Identifier)
		}
	}
}

// pausedStepInputs returns the inputs the step the flow pauses on asks for: those of the step's response,
// of its node package, and of the request interceptors.
func (fe *flowEngine) pausedStepInputs(ctx *EngineContext, flowStep *FlowStep) map[string]struct{} {
	requested := make(map[string]struct{})
	addInputs(requested, flowStep.Data.Inputs)
	if ctx.CurrentNode != nil {
		// Without an executor only the node's declared inputs count. The next request fails on the same call
		// before the node runs, so nothing it sends is used.
		if svcErr := fe.setNodeExecutor(ctx.Context, ctx.CurrentNode, fe.logger); svcErr != nil {
			fe.logger.Debug(ctx.Context, "Taking only the declared inputs of the paused node",
				log.String(log.LoggerKeyExecutionID, ctx.ExecutionID),
				log.String(log.LoggerKeyNodeID, ctx.CurrentNode.GetID()))
		}
		addInputs(requested, fe.nodePackageInputs(ctx, ctx.CurrentNode))
	}
	addInputs(requested, fe.interceptorInputs(ctx, providers.InterceptorModePreRequest,
		providers.InterceptorModePostRequest))
	return requested
}

// dropUnusedInputs removes the inputs this request added that nothing in it used, so the paused flow does not
// hold them for a later step. An input is used when the paused step asks for it, it was consumed, or a node that
// executed declares it. A prompt consumes the inputs of the action taken, so its declared inputs do not count. The
// authorization params are kept, since only the request that starts a flow can set them and the authorization
// step may run after a pause.
func (fe *flowEngine) dropUnusedInputs(ctx *EngineContext, requested map[string]struct{}) {
	if len(ctx.additionalInputs) == 0 {
		return
	}

	used := maps.Clone(requested)
	maps.Copy(used, ctx.consumedInputs)
	for node := range ctx.executedNodes {
		if _, ok := node.(core.PromptNodeInterface); !ok {
			addInputs(used, fe.nodeOwnInputs(node))
		}
	}
	for _, identifier := range authorizationParams {
		used[identifier] = struct{}{}
	}

	for identifier := range ctx.additionalInputs {
		if _, ok := used[identifier]; !ok {
			delete(ctx.UserInputs, identifier)
		}
	}
}

// recordRequestedInputs records the inputs the next request may carry: those the paused step asks for, and those
// of every node interceptor of the flow and its calling flows, since one can run on a node the next request
// reaches past the paused step. A calling flow's POST_REQUEST interceptors count too, since they run when the
// called flow returns in that request. A
// redirection step is not limited, since its callback carries the external party's parameters.
func (fe *flowEngine) recordRequestedInputs(ctx *EngineContext, flowStep *FlowStep,
	requested map[string]struct{}) {
	if flowStep.Type == common.StepTypeRedirection {
		ctx.requestedInputs = nil
		return
	}
	ctx.requestedInputs = maps.Clone(requested)
	addInputs(ctx.requestedInputs,
		fe.interceptorInputs(ctx, providers.InterceptorModePreNode, providers.InterceptorModePostNode))
	for _, callerFrame := range ctx.frameStack {
		addInputs(ctx.requestedInputs, graphInterceptorInputs(callerFrame.graph, providers.InterceptorModePreNode,
			providers.InterceptorModePostNode, providers.InterceptorModePostRequest))
	}
}

// addInputs adds the identifiers of inputs to set.
func addInputs(set map[string]struct{}, inputs []providers.Input) {
	for _, input := range inputs {
		set[input.Identifier] = struct{}{}
	}
}

// interceptorInputs returns the inputs of the graph's interceptors that run in the given modes.
func (fe *flowEngine) interceptorInputs(ctx *EngineContext, modes ...providers.InterceptorMode) []providers.Input {
	return graphInterceptorInputs(ctx.Graph, modes...)
}

// nodePackageInputs returns the inputs of a node package: the node's own inputs and those of the PRE_NODE and
// POST_NODE interceptors that apply to it.
func (fe *flowEngine) nodePackageInputs(ctx *EngineContext, node core.NodeInterface) []providers.Input {
	return append(fe.nodeOwnInputs(node), fe.nodeInterceptorInputs(ctx, node)...)
}

// nodeOwnInputs returns the inputs a node declares, or its executor's default inputs when it declares none.
func (fe *flowEngine) nodeOwnInputs(node core.NodeInterface) []providers.Input {
	inputs := slices.Clone(getNodeInputs(node))
	if execNode, ok := node.(core.ExecutorBackedNodeInterface); ok && len(inputs) == 0 {
		if executor := execNode.GetExecutor(); executor != nil {
			inputs = slices.Clone(executor.GetDefaultInputs())
		}
	}
	return inputs
}

// nodeInterceptorInputs returns the inputs of the PRE_NODE and POST_NODE interceptors that apply to a node.
func (fe *flowEngine) nodeInterceptorInputs(ctx *EngineContext, node core.NodeInterface) []providers.Input {
	var inputs []providers.Input
	if ctx.Graph != nil {
		nodeID := node.GetID()
		skipInterceptors := extractSkipInterceptors(node)
		for _, mode := range []providers.InterceptorMode{
			providers.InterceptorModePreNode,
			providers.InterceptorModePostNode,
		} {
			for _, unit := range ctx.Graph.GetInterceptors(mode) {
				if !shouldApplyToNode(unit, nodeID, skipInterceptors) {
					continue
				}
				if ic := unit.GetInterceptor(); ic != nil {
					inputs = append(inputs, ic.GetInputs()...)
				}
			}
		}
	}
	return inputs
}

// clearConsumedOneTimeUseInputs removes each of inputs declared OneTimeUse that was consumed within the current
// request from ctx.UserInputs.
func (fe *flowEngine) clearConsumedOneTimeUseInputs(ctx *EngineContext, inputs []providers.Input) {
	for _, input := range inputs {
		if _, consumed := ctx.consumedInputs[input.Identifier]; consumed && input.OneTimeUse {
			delete(ctx.UserInputs, input.Identifier)
		}
	}
}

// clearNodePackageOneTimeUseInputs removes each consumed input declared OneTimeUse on the node or on an
// applicable PRE_NODE/POST_NODE interceptor from ctx.UserInputs.
func (fe *flowEngine) clearNodePackageOneTimeUseInputs(ctx *EngineContext, node core.NodeInterface) {
	if len(ctx.consumedInputs) == 0 || node == nil {
		return
	}

	fe.clearConsumedOneTimeUseInputs(ctx, fe.nodePackageInputs(ctx, node))
}

// clearRequestPackageOneTimeUseInputs removes each consumed input declared OneTimeUse on a
// PRE_REQUEST/POST_REQUEST interceptor from ctx.UserInputs.
func (fe *flowEngine) clearRequestPackageOneTimeUseInputs(ctx *EngineContext) {
	if len(ctx.consumedInputs) == 0 {
		return
	}

	fe.clearConsumedOneTimeUseInputs(ctx, fe.interceptorInputs(ctx, providers.InterceptorModePreRequest,
		providers.InterceptorModePostRequest))
}

// updateContextWithNodeResponse updates the engine context with the node response and authenticated user.
func (fe *flowEngine) updateContextWithNodeResponse(engineCtx *EngineContext, nodeResp *common.NodeResponse) {
	engineCtx.CurrentNodeResponse = nodeResp

	// Clear action only when node completes or forwards
	if nodeResp.Status == common.NodeStatusComplete || nodeResp.Status == common.NodeStatusForward {
		engineCtx.CurrentAction = ""
	}

	// Handle runtime data from the node response
	if len(nodeResp.RuntimeData) > 0 {
		if engineCtx.RuntimeData == nil {
			engineCtx.RuntimeData = make(map[string]string)
		}
		engineCtx.RuntimeData = sysutils.MergeStringMaps(engineCtx.RuntimeData, nodeResp.RuntimeData)
	}
	if len(nodeResp.SharedRuntimeData) > 0 {
		if engineCtx.sharedRuntimeData == nil {
			engineCtx.sharedRuntimeData = make(map[string]string)
		}
		engineCtx.sharedRuntimeData = sysutils.MergeStringMaps(
			engineCtx.sharedRuntimeData, nodeResp.SharedRuntimeData)
	}

	// Handle additional data from the node response (e.g., passkeyCreationOptions, passkeyChallenge)
	if len(nodeResp.AdditionalData) > 0 {
		if engineCtx.AdditionalData == nil {
			engineCtx.AdditionalData = make(map[string]string)
		}
		engineCtx.AdditionalData = sysutils.MergeStringMaps(engineCtx.AdditionalData, nodeResp.AdditionalData)
	}

	// Add assertion to the context
	if nodeResp.Assertion != "" {
		engineCtx.Assertion = nodeResp.Assertion
	}

	// Handle forwarded data from the node response
	// It replaces any existing forwarded data rather than merging
	if len(nodeResp.ForwardedData) > 0 {
		engineCtx.ForwardedData = nodeResp.ForwardedData
	}

	if nodeResp.AuthUser.IsAuthenticated() {
		engineCtx.AuthUser = nodeResp.AuthUser
	}
}

// updateContextWithInterceptorResponse merges interceptor response data into the engine context.
func (fe *flowEngine) updateContextWithInterceptorResponse(
	engineCtx *EngineContext, resp *common.InterceptorResponse,
) {
	if resp == nil {
		return
	}

	if len(resp.EngineOutputs) > 0 {
		engineCtx.mergeRuntimeData(resp.EngineOutputs)
	}
}

// processInterceptorResponse processes the interceptor response and determines whether to continue
// execution. Returns true if execution should continue, false if it should stop.
func (fe *flowEngine) processInterceptorResponse(resp *common.InterceptorResponse,
	flowStep *FlowStep) bool {
	if resp == nil {
		return true
	}

	switch resp.Status {
	case common.InterceptorStatusComplete:
		fe.updateFlowStepWithInterceptorResponse(flowStep, resp)
		return true
	case common.InterceptorStatusIncomplete:
		fe.updateFlowStepWithInterceptorResponse(flowStep, resp)
		flowStep.Status = providers.FlowStatusIncomplete
		return false
	case common.InterceptorStatusFailure:
		flowStep.Status = providers.FlowStatusError
		flowStep.Error = resp.Error
		return false
	default:
		return true
	}
}

// updateFlowStepWithInterceptorResponse updates the FlowStep with relevant information from the interceptor response,
// such as errors, field errors, and challenge tokens.
func (fe *flowEngine) updateFlowStepWithInterceptorResponse(flowStep *FlowStep, resp *common.InterceptorResponse) {
	if resp == nil {
		return
	}
	if resp.Error != nil {
		flowStep.Error = resp.Error
	}
	if len(resp.FieldErrors) > 0 {
		flowStep.Data.FieldErrors = resp.FieldErrors
	}
	if resp.ChallengeToken != "" {
		flowStep.ChallengeToken = resp.ChallengeToken
	}
}

// processNodeResponse processes the node response and determines the next action.
// Returns:
// - The next node to execute.
// - Whether to continue execution.
// - Any service error.
func (fe *flowEngine) processNodeResponse(ctx *EngineContext, nodeResp *common.NodeResponse,
	flowStep *FlowStep, logger *log.Logger) (
	core.NodeInterface, bool, *tidcommon.ServiceError) {
	if nodeResp.Status == "" {
		logger.Error(ctx.Context, "Node response status not found in the flow graph")
		return nil, false, &tidcommon.InternalServerError
	}

	// Carry any SSO handle this node minted or reused onto the flow step, with its session's end. The
	// Session node emits them on the engine-only EngineData channel (off the engine contract). Stamped
	// here (not only at completion) so they survive an immediately following prompt step that returns the
	// flow as incomplete. The handle the request presented is marked reused.
	if handle := nodeResp.EngineData[common.RuntimeKeySSOSessionHandle]; handle != "" {
		flowStep.SSOHandleOut = handle
		flowStep.SSOFlowID = ssoFlowID(ctx)
		flowStep.SSOHandleReused = handle == ctx.SSOHandleIn
		flowStep.SSOHandleExpiresAt = time.Time{}
		if raw := nodeResp.EngineData[common.RuntimeKeySSOSessionExpiresAt]; raw != "" {
			if seconds, err := strconv.ParseInt(raw, 10, 64); err == nil {
				flowStep.SSOHandleExpiresAt = time.Unix(seconds, 0)
			} else {
				logger.Debug(ctx.Context, "Ignoring an unreadable SSO session end", log.String("value", raw))
			}
		}
	}

	// Carry a session-termination signal onto the flow step so the transport layer clears the
	// per-flow cookie. The session sign-out node raises it on the engine-only EngineData channel once
	// it has ended the session.
	if cleared := nodeResp.EngineData[common.RuntimeKeySSOSessionCleared]; cleared != "" {
		flowStep.SSOClearFlowID = ssoFlowID(ctx)
	}

	if isSignInBoundaryRefusal(nodeResp.Error) {
		dropRefusedSignIn(ctx, flowStep)
	}

	switch nodeResp.Status {
	case common.NodeStatusComplete:
		if fe.isDisplayOnlyPromptNode(ctx.CurrentNode) {
			return fe.handleDisplayOnlyPromptResponse(ctx, nodeResp, flowStep, logger)
		}

		nextNode, svcErr := fe.handleCompletedResponse(ctx, nodeResp, logger)
		if svcErr != nil {
			return nil, false, svcErr
		}
		return nextNode, true, nil
	case common.NodeStatusIncomplete:
		svcErr := fe.handleIncompleteResponse(ctx, nodeResp, flowStep, logger)
		if svcErr != nil {
			return nil, false, svcErr
		}
		return nil, false, nil
	case common.NodeStatusForward:
		nextNode, svcErr := fe.handleForwardResponse(ctx, nodeResp, logger)
		if svcErr != nil {
			return nil, false, svcErr
		}
		return nextNode, true, nil
	case common.NodeStatusCall:
		nextNode, svcErr := fe.handleCallResponse(ctx, nodeResp, logger)
		if svcErr != nil {
			return nil, false, svcErr
		}
		return nextNode, true, nil
	case common.NodeStatusFailure:
		if ctx.frameDepth() > 0 {
			return fe.handleCalleeFailure(ctx, nodeResp, flowStep, logger)
		}
		flowStep.Status = providers.FlowStatusError
		flowStep.Error = nodeResp.Error
		return nil, false, nil
	default:
		logger.Error(ctx.Context, "Unsupported response status returned from the node",
			log.String("status", string(nodeResp.Status)))
		return nil, false, &tidcommon.InternalServerError
	}
}

// isSignInBoundaryRefusal reports whether a node refused a sign-in for its organization unit boundary.
func isSignInBoundaryRefusal(err *tidcommon.ServiceError) bool {
	return err != nil &&
		(err.Code == executor.ErrOrganizationNotResolved.Code || err.Code == executor.ErrNoAccessToApplication.Code)
}

// dropRefusedSignIn drops the user, assertion and session handle of a refused sign-in, so none of them
// reaches the client or a calling flow.
func dropRefusedSignIn(ctx *EngineContext, flowStep *FlowStep) {
	ctx.AuthUser = providers.AuthUser{}
	ctx.Assertion = ""
	flowStep.SSOHandleOut = ""
	flowStep.SSOFlowID = ""
	flowStep.SSOHandleReused = false
	flowStep.SSOHandleExpiresAt = time.Time{}
}

// isDisplayOnlyPromptNode checks if the current node is a display-only prompt node.
func (fe *flowEngine) isDisplayOnlyPromptNode(node core.NodeInterface) bool {
	promptNode, ok := node.(core.PromptNodeInterface)
	return ok && promptNode.IsDisplayOnly()
}

// handleDisplayOnlyPromptResponse handles the response for display-only prompt nodes.
// It checks the next node and updates the flow step accordingly.
func (fe *flowEngine) handleDisplayOnlyPromptResponse(ctx *EngineContext,
	nodeResp *common.NodeResponse, flowStep *FlowStep, logger *log.Logger) (
	core.NodeInterface, bool, *tidcommon.ServiceError) {
	promptNode := ctx.CurrentNode.(core.PromptNodeInterface)
	nextNodeID := promptNode.GetNextNode()
	continueExecution := false

	nextNode, exists := ctx.Graph.GetNode(nextNodeID)
	if !exists || nextNode == nil {
		logger.Error(ctx.Context, "Display-only prompt references unknown next node",
			log.String("nextNodeID", nextNodeID))
		return nil, continueExecution, &tidcommon.InternalServerError
	}

	// If the next node is END, complete the flow
	if nextNode.GetType() == common.NodeTypeEnd {
		flowStep.Status = providers.FlowStatusComplete
		continueExecution = true
	} else {
		// Set current node to the next node so that flow can be resumed from there in the next execution
		ctx.CurrentNode = nextNode
		flowStep.Status = providers.FlowStatusIncomplete
		flowStep.Type = common.StepTypeView

		// Set current segment to the next node's segment if segments are defined in the graph
		if ctx.Graph.HasSegments() {
			if seg := ctx.Graph.GetSegmentByStartNode(nextNode.GetID()); seg != nil {
				ctx.CurrentSegmentID = seg.ID
			}
		}
	}

	// Copy additional data from context
	if len(ctx.AdditionalData) > 0 {
		flowStep.Data.AdditionalData = ctx.AdditionalData
	}

	// Include meta in the flow step if present
	if nodeResp.Meta != nil {
		flowStep.Data.Meta = nodeResp.Meta
	}

	// Include additionalData in the flow step if present
	if len(nodeResp.AdditionalData) > 0 {
		if flowStep.Data.AdditionalData == nil {
			flowStep.Data.AdditionalData = make(map[string]string)
		}
		maps.Copy(flowStep.Data.AdditionalData, nodeResp.AdditionalData)
	}

	return nil, continueExecution, nil
}

// handleCompletedResponse handles the completed node and returns the next node to execute.
func (fe *flowEngine) handleCompletedResponse(ctx *EngineContext,
	nodeResp *common.NodeResponse, logger *log.Logger) (
	core.NodeInterface, *tidcommon.ServiceError) {
	// If we're in a callee flow and the completed node is END, pop the frame and
	// route to the caller call node's onSuccess
	if ctx.frameDepth() > 0 && ctx.CurrentNode.GetType() == common.NodeTypeEnd {
		return fe.handleCalleeReturn(ctx, logger)
	}

	nextNode, err := fe.resolveToNextNode(ctx, nodeResp)
	if err != nil {
		logger.Error(ctx.Context, "Error moving to the next node", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	ctx.CurrentNode = nextNode
	return nextNode, nil
}

// handleIncompleteResponse handles the node response when the status is incomplete.
// It resolves the flow step details based on the type of node response. The same node will be executed again
// in the next request with the required data.
func (fe *flowEngine) handleIncompleteResponse(ctx *EngineContext, nodeResp *common.NodeResponse,
	flowStep *FlowStep, logger *log.Logger) *tidcommon.ServiceError {
	switch nodeResp.Type {
	case common.NodeResponseTypeRedirection:
		err := fe.resolveStepForRedirection(ctx, nodeResp, flowStep)
		if err != nil {
			logger.Error(ctx.Context, "Error while resolving step for redirection", log.Error(err))
			return &tidcommon.InternalServerError
		}
		return nil
	case common.NodeResponseTypeView:
		err := fe.resolveStepDetailsForPrompt(ctx, nodeResp, flowStep)
		if err != nil {
			logger.Error(ctx.Context, "Error while resolving step details for prompt", log.Error(err))
			return &tidcommon.InternalServerError
		}
		fe.attachInterceptorPromptData(ctx, flowStep, logger)
		return nil
	default:
		logger.Error(ctx.Context, "Unsupported response type returned from the node",
			log.String("responseType", string(nodeResp.Type)))
		return &tidcommon.InternalServerError
	}
	// TODO: Handle retry scenarios with nodeResp.Type == common.NodeResponseTypeRetry
}

// handleForwardResponse handles forwarding to the next node (e.g., onFailure handler)
func (fe *flowEngine) handleForwardResponse(ctx *EngineContext,
	nodeResp *common.NodeResponse, logger *log.Logger) (
	core.NodeInterface, *tidcommon.ServiceError) {
	errorMsg := ""
	if nodeResp.Error != nil {
		errorMsg = nodeResp.Error.Error.DefaultValue
	}
	logger.Debug(ctx.Context, "Forwarding to next node",
		log.String("nextNodeID", nodeResp.NextNodeID),
		log.String("error", errorMsg))

	nextNode, err := fe.resolveToNextNode(ctx, nodeResp)
	if err != nil {
		logger.Error(ctx.Context, "Error resolving to next node", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	ctx.CurrentNode = nextNode
	return nextNode, nil
}

// handleCallResponse handles a NodeStatusCall response by pushing a frame and switching
// context to the callee flow's start node.
func (fe *flowEngine) handleCallResponse(ctx *EngineContext,
	nodeResp *common.NodeResponse, logger *log.Logger) (
	core.NodeInterface, *tidcommon.ServiceError) {
	if ctx.frameDepth() >= maxCallDepth {
		logger.Debug(ctx.Context, "Maximum call depth exceeded", log.Int("frameDepth", ctx.frameDepth()),
			log.Int("maxCallDepth", maxCallDepth))
		return nil, &ErrorMaxCallDepthExceeded
	}

	targetFlowID := nodeResp.CallTargetFlowID
	flow, svcErr := fe.flowProvider.GetFlow(security.WithRuntimeContext(ctx.Context), targetFlowID)
	if svcErr != nil {
		logger.Error(ctx.Context, "Failed to get call target flow",
			log.String("targetFlowID", targetFlowID))
		return nil, &tidcommon.InternalServerError
	}
	// A flow running with the system's authority would lend it to a callee that should act for its caller.
	if !actsForCaller(ctx.rootFlowType()) && actsForCaller(flow.FlowType) {
		logger.Debug(ctx.Context, "Call target acts for its caller", log.String("targetFlowID", targetFlowID),
			log.String("targetFlowType", string(flow.FlowType)))
		return nil, &ErrorCallTargetNotPermitted
	}

	calleeGraph, svcErr := fe.graphBuilder.GetGraph(ctx.Context, flow)
	if svcErr != nil {
		logger.Error(ctx.Context, "Failed to build call target graph",
			log.String("targetFlowID", targetFlowID))
		return nil, &tidcommon.InternalServerError
	}

	return fe.switchContextToCallee(ctx, nodeResp, calleeGraph, flow.FlowType, flow.ActiveVersion, logger)
}

// switchContextToCallee switches the engine context to the callee flow's graph and
// sets the current node to the start node.
func (fe *flowEngine) switchContextToCallee(ctx *EngineContext,
	nodeResp *common.NodeResponse, calleeGraph core.GraphInterface, calleeFlowType providers.FlowType,
	calleeFlowVersion int,
	logger *log.Logger) (
	core.NodeInterface, *tidcommon.ServiceError) {
	// The caller's boundedness and decided organization unit are read before the reset below.
	callerBounded := ctx.SignInBounded
	callerOUID := ctx.RuntimeData[common.RuntimeKeyOUID]
	callerOUFixed := ctx.RuntimeData[common.RuntimeKeyOUFixed]

	// Push the current frame before switching to the callee
	resumeCallNodeID := ctx.CurrentNode.GetID()
	ctx.pushFrame(resumeCallNodeID)
	if calleeFlowType == providers.FlowTypeAuthentication {
		ctx.SSOFlowVersion = calleeFlowVersion
	}

	// Switch context to the callee flow. Per-frame transient state is reset so the callee
	// starts with a clean slate; shared identity/input state (UserInputs, AuthUser, etc.) is
	// intentionally left in place
	ctx.Graph = calleeGraph
	ctx.FlowType = calleeGraph.GetType()
	// Boundedness is per frame: a sign-in callee is bounded only inside a bounded caller.
	ctx.SignInBounded = callerBounded && ctx.FlowType == providers.FlowTypeAuthentication
	ctx.RuntimeData = make(map[string]string)
	ctx.ForwardedData = nil
	ctx.AdditionalData = make(map[string]string)
	ctx.CurrentNodeResponse = nil
	ctx.CurrentSegmentID = ""
	ctx.CurrentAction = ""
	ctx.clearPausedPromptInputs()

	// A bounded callee stays in the organization unit its caller decided, and keeps it fixed when the caller's was.
	if ctx.SignInBounded && callerOUID != "" {
		ctx.RuntimeData[common.RuntimeKeyOUID] = callerOUID
		if callerOUFixed != "" {
			ctx.RuntimeData[common.RuntimeKeyOUFixed] = callerOUFixed
		}
	}

	// Set the current node to the start node of the callee graph
	startNode, startErr := calleeGraph.GetStartNode()
	if startErr != nil {
		logger.Error(ctx.Context, "Callee flow has no start node",
			log.String("targetFlowID", nodeResp.CallTargetFlowID), log.Error(startErr))
		return nil, &tidcommon.InternalServerError
	}
	ctx.CurrentNode = startNode

	return startNode, nil
}

// handleCalleeReturn is called when the callee flow's END node completes while there is a
// caller frame on the stack. It pops the frame and routes to the caller call node's onSuccess.
func (fe *flowEngine) handleCalleeReturn(ctx *EngineContext, logger *log.Logger) (
	core.NodeInterface, *tidcommon.ServiceError) {
	savedFrame := ctx.popFrame()
	if savedFrame == nil {
		logger.Error(ctx.Context, "Frame stack underflow on callee return")
		return nil, &tidcommon.InternalServerError
	}

	// Find the call node in the restored caller graph
	callNode, exists := ctx.Graph.GetNode(savedFrame.resumeCallNodeID)
	if !exists {
		logger.Error(ctx.Context, "Caller call node not found after frame pop",
			log.String("callNodeID", savedFrame.resumeCallNodeID))
		return nil, &tidcommon.InternalServerError
	}

	cn, ok := callNode.(core.CallNodeInterface)
	if !ok {
		logger.Error(ctx.Context, "Caller resume node is not a CallNodeInterface",
			log.String("callNodeID", savedFrame.resumeCallNodeID))
		return nil, &tidcommon.InternalServerError
	}

	onSuccessID := cn.GetOnSuccess()
	if onSuccessID == "" {
		logger.Error(ctx.Context, "call node has no onSuccess target",
			log.String("callNodeID", savedFrame.resumeCallNodeID))
		return nil, &tidcommon.InternalServerError
	}

	nextNode, ok := ctx.Graph.GetNode(onSuccessID)
	if !ok {
		logger.Error(ctx.Context, "call onSuccess node not found",
			log.String("onSuccessID", onSuccessID))
		return nil, &tidcommon.InternalServerError
	}
	ctx.CurrentNode = nextNode

	return nextNode, nil
}

// handleCalleeFailure is called when the callee flow ends with NodeStatusFailure while
// there is a caller frame on the stack. It pops the frame and either routes to the caller
// call node's onFailure (forwarding the error) or terminates the whole flow.
func (fe *flowEngine) handleCalleeFailure(ctx *EngineContext, nodeResp *common.NodeResponse,
	flowStep *FlowStep, logger *log.Logger) (
	core.NodeInterface, bool, *tidcommon.ServiceError) {
	savedFrame := ctx.popFrame()
	if savedFrame == nil {
		logger.Error(ctx.Context, "Frame stack underflow on callee failure")
		return nil, false, &tidcommon.InternalServerError
	}

	callNode, exists := ctx.Graph.GetNode(savedFrame.resumeCallNodeID)
	if !exists {
		logger.Error(ctx.Context, "Caller call node not found after failure frame pop",
			log.String("callNodeID", savedFrame.resumeCallNodeID))
		return nil, false, &tidcommon.InternalServerError
	}

	cn, ok := callNode.(core.CallNodeInterface)
	if !ok {
		logger.Error(ctx.Context, "Caller resume node is not a CallNodeInterface on failure",
			log.String("callNodeID", savedFrame.resumeCallNodeID))
		return nil, false, &tidcommon.InternalServerError
	}

	// If the call node has no onFailure target, terminate the flow with error
	onFailureID := cn.GetOnFailure()
	if onFailureID == "" {
		flowStep.Status = providers.FlowStatusError
		flowStep.Error = nodeResp.Error
		return nil, false, nil
	}

	// If the call node has an onFailure target, forward to that node and continue execution
	nextNode, exists := ctx.Graph.GetNode(onFailureID)
	if !exists {
		logger.Error(ctx.Context, "Call onFailure node not found",
			log.String("onFailureID", onFailureID))
		return nil, false, &tidcommon.InternalServerError
	}

	ctx.CurrentNode = nextNode
	ctx.CurrentNodeResponse = &common.NodeResponse{
		Status:     common.NodeStatusForward,
		NextNodeID: onFailureID,
		Error:      nodeResp.Error,
	}

	return nextNode, true, nil
}

// skipToNextNode skips the current node and moves to the next node. It updates the context with the
// next node and returns it.
func (fe *flowEngine) skipToNextNode(ctx *EngineContext, currentNode core.NodeInterface,
	logger *log.Logger) (core.NodeInterface, *tidcommon.ServiceError) {
	condition := currentNode.GetCondition()

	// Condition must specify where to skip to
	if condition == nil || condition.OnSkip == "" {
		logger.Error(ctx.Context, "Node has condition but onSkip is not specified")
		return nil, &tidcommon.InternalServerError
	}

	logger.Debug(ctx.Context, "Using condition's onSkip for skipped node",
		log.String("onSkip", condition.OnSkip))

	nodeResp := &common.NodeResponse{NextNodeID: condition.OnSkip}

	// Resolve to the next node
	nextNode, err := fe.resolveToNextNode(ctx, nodeResp)
	if err != nil {
		logger.Error(ctx.Context, "Error moving to the next node after skipping", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	ctx.CurrentNode = nextNode
	return nextNode, nil
}

// resolveToNextNode resolves the next node to execute based on nodeResp.NextNodeID.
func (fe *flowEngine) resolveToNextNode(engineCtx *EngineContext, nodeResp *common.NodeResponse) (
	core.NodeInterface, error) {
	logger := fe.logger.With(log.String(log.LoggerKeyExecutionID, engineCtx.ExecutionID))
	graph := engineCtx.Graph
	if nodeResp == nil || nodeResp.NextNodeID == "" {
		logger.Debug(engineCtx.Context, "No next node ID in response. Returning nil.")
		return nil, nil
	}

	nextNode, ok := graph.GetNode(nodeResp.NextNodeID)
	if !ok {
		return nil, errors.New("next node not found in the graph")
	}

	logger.Debug(engineCtx.Context, "Moving to next node", log.String("nextNodeID", nextNode.GetID()))
	return nextNode, nil
}

// resolveStepForRedirection resolves the flow step details for a redirection response.
func (fe *flowEngine) resolveStepForRedirection(ctx *EngineContext, nodeResp *common.NodeResponse,
	flowStep *FlowStep) error {
	if nodeResp == nil {
		return errors.New("node response is nil")
	}
	if nodeResp.RedirectURL == "" {
		return errors.New("redirect URL not found in the node response")
	}

	// Copy additional data from context (accumulated from all node responses)
	if len(ctx.AdditionalData) > 0 {
		flowStep.Data.AdditionalData = ctx.AdditionalData
	}

	flowStep.Data.RedirectURL = nodeResp.RedirectURL

	if flowStep.Data.Inputs == nil {
		flowStep.Data.Inputs = make([]providers.Input, 0)
		flowStep.Data.Inputs = nodeResp.Inputs
	} else {
		// Append to the existing inputs
		flowStep.Data.Inputs = append(flowStep.Data.Inputs, nodeResp.Inputs...)
	}

	flowStep.Status = providers.FlowStatusIncomplete
	flowStep.Type = common.StepTypeRedirection
	return nil
}

// replayPromptInputs restores the inputs the paused prompt resolved to into ForwardedData before
// that same node runs again. Dynamic inputs (schema attributes an executor found missing, resolver
// options) reach a prompt through ForwardedData, which executeNodePackage clears after a single hop,
// so a bare resume or a page refresh would otherwise render the prompt with only its static inputs.
// Skipped when an action was selected, since the prompt then evaluates against that action's own
// inputs, and when an executor already forwarded inputs in this traversal.
func (fe *flowEngine) replayPromptInputs(ctx *EngineContext) {
	if len(ctx.CurrentPromptInputs) == 0 || ctx.CurrentNode == nil {
		return
	}
	if ctx.CurrentAction != "" {
		return
	}
	if ctx.CurrentNode.GetID() != ctx.CurrentPromptNodeID {
		return
	}
	if ctx.ForwardedData != nil {
		if _, ok := ctx.ForwardedData[common.ForwardedDataKeyInputs]; ok {
			return
		}
	}

	if ctx.ForwardedData == nil {
		ctx.ForwardedData = make(map[string]interface{})
	}
	ctx.ForwardedData[common.ForwardedDataKeyInputs] = ctx.CurrentPromptInputs
}

// resolveStepDetailsForPrompt resolves the step details for a user prompt response.
func (fe *flowEngine) resolveStepDetailsForPrompt(ctx *EngineContext, nodeResp *common.NodeResponse,
	flowStep *FlowStep) error {
	if nodeResp == nil {
		return errors.New("node response is nil")
	}
	if len(nodeResp.Inputs) == 0 && len(nodeResp.Actions) == 0 {
		return errors.New("no required data or actions found in the node response")
	}

	if len(nodeResp.Inputs) > 0 {
		if flowStep.Data.Inputs == nil {
			flowStep.Data.Inputs = make([]providers.Input, 0)
			flowStep.Data.Inputs = nodeResp.Inputs
		} else {
			// Append to the existing inputs
			flowStep.Data.Inputs = append(flowStep.Data.Inputs, nodeResp.Inputs...)
		}
	}

	if len(nodeResp.Actions) > 0 {
		if flowStep.Data.Actions == nil {
			flowStep.Data.Actions = make([]common.Action, 0)
		}
		flowStep.Data.Actions = nodeResp.Actions
	}

	// Copy additional data from context (accumulated from all node responses)
	if len(ctx.AdditionalData) > 0 {
		flowStep.Data.AdditionalData = ctx.AdditionalData
	}

	// Include meta in the flow step if present
	if nodeResp.Meta != nil {
		flowStep.Data.Meta = nodeResp.Meta
	}

	// Include additionalData in the flow step if present
	if len(nodeResp.AdditionalData) > 0 {
		if flowStep.Data.AdditionalData == nil {
			flowStep.Data.AdditionalData = make(map[string]string)
		}
		for key, value := range nodeResp.AdditionalData {
			flowStep.Data.AdditionalData[key] = value
		}
	}

	// Set error if present (e.g., when handling onFailure)
	if nodeResp.Error != nil {
		flowStep.Error = nodeResp.Error
	}

	if len(nodeResp.FieldErrors) > 0 {
		flowStep.Data.FieldErrors = nodeResp.FieldErrors
	}

	// Record how this prompt resolved so re-entering it renders the same step.
	if ctx.CurrentNode != nil {
		ctx.CurrentPromptInputs = flowStep.Data.Inputs
		ctx.CurrentPromptNodeID = ctx.CurrentNode.GetID()
	}

	flowStep.Status = providers.FlowStatusIncomplete
	flowStep.Type = common.StepTypeView
	return nil
}

// attachInterceptorPromptData adds to a prompt step's additional data the data that the PRE_NODE interceptors on
// the nodes its next submit can run give the client, such as how to get a token an interceptor checks. An
// interceptor that cannot give its data is left out, so the routes it does not protect stay usable, and the node
// it protects refuses the submit.
func (fe *flowEngine) attachInterceptorPromptData(ctx *EngineContext, flowStep *FlowStep, logger *log.Logger) {
	callerNext := make([]submitStep, 0, len(ctx.frameStack))
	for _, caller := range ctx.frameStack {
		callerNode, _ := caller.graph.GetNode(caller.resumeCallNodeID)
		callerNext = append(callerNext, submitStep{graph: caller.graph, nodeID: callNodeOnSuccess(callerNode)})
	}
	starts := make([]submitStep, 0, len(flowStep.Data.Actions)+1)
	if ctx.CurrentNode != nil {
		starts = append(starts, submitStep{graph: ctx.Graph, nodeID: ctx.CurrentNode.GetID(), callerNext: callerNext})
	}
	for _, action := range flowStep.Data.Actions {
		starts = append(starts, submitStep{graph: ctx.Graph, nodeID: action.NextNode, callerNext: callerNext})
	}
	promptData := map[string]string{}
	for _, reached := range fe.nodesReachedBySubmit(ctx.Context, starts, logger) {
		addInterceptorPromptData(ctx.Context, reached.graph, reached.nodes, promptData, logger)
	}
	if len(promptData) == 0 {
		return
	}
	additionalData := maps.Clone(flowStep.Data.AdditionalData)
	if additionalData == nil {
		additionalData = make(map[string]string, len(promptData))
	}
	maps.Copy(additionalData, promptData)
	flowStep.Data.AdditionalData = additionalData
}

// submitStep is a node of a graph that a submit can run, with the nodes of the calling flows it continues at when
// its flow ends, innermost last.
type submitStep struct {
	graph      core.GraphInterface
	nodeID     string
	callerNext []submitStep
}

// key identifies the step, with the flows it returns to, among the steps of one walk.
func (s submitStep) key() string {
	var key strings.Builder
	fmt.Fprintf(&key, "%p %s", s.graph, s.nodeID)
	for _, next := range s.callerNext {
		fmt.Fprintf(&key, " %p %s", next.graph, next.nodeID)
	}
	return key.String()
}

// submitReach holds the nodes of one graph that a submit can run.
type submitReach struct {
	graph core.GraphInterface
	nodes []core.NodeInterface
}

// nodesReachedBySubmit returns, for each graph in the order it is first reached, the nodes a submit can run from
// the start steps, in breadth-first order. It follows every route until the flow pauses: past a node that can be
// skipped to its onSkip target, into the flow a call node calls, and back to the calling flow when a called flow
// ends. Prompts are included and not followed, except to the node their skip goes to.
func (fe *flowEngine) nodesReachedBySubmit(ctx context.Context, starts []submitStep,
	logger *log.Logger) []submitReach {
	reached := make([]submitReach, 0)
	graphIndex := map[core.GraphInterface]int{}
	seen := map[string]bool{}
	queue := slices.Clone(starts)
	for len(queue) > 0 {
		step := queue[0]
		queue = queue[1:]
		if step.graph == nil || step.nodeID == "" || seen[step.key()] {
			continue
		}
		seen[step.key()] = true
		node, exists := step.graph.GetNode(step.nodeID)
		if !exists || node == nil {
			continue
		}
		i, known := graphIndex[step.graph]
		if !known {
			i = len(reached)
			graphIndex[step.graph] = i
			reached = append(reached, submitReach{graph: step.graph})
		}
		reached[i].nodes = append(reached[i].nodes, node)
		if condition := node.GetCondition(); condition != nil && condition.OnSkip != "" {
			queue = append(queue, submitStep{graph: step.graph, nodeID: condition.OnSkip, callerNext: step.callerNext})
		}
		switch node.GetType() {
		case common.NodeTypePrompt:
		case common.NodeTypeEnd:
			if last := len(step.callerNext) - 1; last >= 0 {
				next := step.callerNext[last]
				queue = append(queue, submitStep{graph: next.graph, nodeID: next.nodeID,
					callerNext: step.callerNext[:last]})
			}
		case common.NodeTypeCall:
			if callee := fe.calleeGraph(ctx, node, len(step.callerNext), logger); callee != nil {
				callerNext := append(slices.Clone(step.callerNext),
					submitStep{graph: step.graph, nodeID: callNodeOnSuccess(node)})
				queue = append(queue,
					submitStep{graph: callee, nodeID: callee.GetStartNodeID(), callerNext: callerNext})
			}
		default:
			for _, nextID := range node.GetNextNodeList() {
				queue = append(queue, submitStep{graph: step.graph, nodeID: nextID, callerNext: step.callerNext})
			}
		}
	}
	return reached
}

// calleeGraph returns the graph of the flow a call node calls, or nil when it cannot be loaded or a call at the
// given depth would go deeper than the engine allows.
func (fe *flowEngine) calleeGraph(ctx context.Context, node core.NodeInterface, depth int,
	logger *log.Logger) core.GraphInterface {
	callNode, ok := node.(core.CallNodeInterface)
	if !ok || depth >= maxCallDepth {
		return nil
	}
	targetFlowID := callNode.GetReferencedFlow()
	flow, svcErr := fe.flowProvider.GetFlow(security.WithRuntimeContext(ctx), targetFlowID)
	if svcErr != nil {
		logger.Error(ctx, "Failed to get a called flow, so its prompt data is left out",
			log.String("targetFlowID", targetFlowID))
		return nil
	}
	graph, svcErr := fe.graphBuilder.GetGraph(ctx, flow)
	if svcErr != nil {
		logger.Error(ctx, "Failed to build a called flow's graph, so its prompt data is left out",
			log.String("targetFlowID", targetFlowID))
		return nil
	}
	return graph
}

// addInterceptorPromptData asks each PRE_NODE interceptor of the graph that applies to one of the nodes for its
// prompt data once, and adds the keys promptData does not hold yet.
func addInterceptorPromptData(ctx context.Context, graph core.GraphInterface, nodes []core.NodeInterface,
	promptData map[string]string, logger *log.Logger) {
	units := graph.GetInterceptors(providers.InterceptorModePreNode)
	asked := make([]bool, len(units))
	for _, node := range nodes {
		skipInterceptors := extractSkipInterceptors(node)
		for i, unit := range units {
			if asked[i] || !shouldApplyToNode(unit, node.GetID(), skipInterceptors) {
				continue
			}
			provider, ok := unit.GetInterceptor().(core.PromptDataInterceptorInterface)
			if !ok {
				continue
			}
			asked[i] = true
			data, err := provider.GetPromptData(ctx, graph.GetType(), unit.GetProperties())
			if err != nil {
				logger.Error(ctx, "Interceptor could not give its prompt data, so the step is shown without it",
					log.String("interceptorName", unit.GetName()), log.String(log.LoggerKeyNodeID, node.GetID()),
					log.Error(err))
				continue
			}
			for key, value := range data {
				if _, exists := promptData[key]; !exists {
					promptData[key] = value
				}
			}
		}
	}
}

// callNodeOnSuccess returns the node a call node continues to when its callee ends, or "" when node is not a call
// node.
func callNodeOnSuccess(node core.NodeInterface) string {
	callNode, ok := node.(core.CallNodeInterface)
	if !ok {
		return ""
	}
	return callNode.GetOnSuccess()
}

// isSegmentRestartAllowed checks whether the current flow is resuming inside a segment whose
// start node allows segment restart.
func (fe *flowEngine) isSegmentRestartAllowed(ctx *EngineContext, logger *log.Logger) bool {
	if ctx.Graph == nil || !ctx.Graph.HasSegments() || ctx.CurrentSegmentID == "" {
		return false
	}

	seg := ctx.Graph.GetSegmentByID(ctx.CurrentSegmentID)
	if seg == nil {
		return false
	}

	segStartNode, exists := ctx.Graph.GetNode(seg.StartNodeID)
	if !exists {
		return false
	}

	nodeLogger := logger.With(log.String(log.LoggerKeyNodeID, seg.StartNodeID))
	if svcErr := fe.setNodeExecutor(ctx.Context, segStartNode, nodeLogger); svcErr != nil {
		return false
	}

	policy := segStartNode.GetExecutionPolicy()
	return policy != nil && policy.AllowSegmentRestart
}

// recordNodeExecution adds or updates execution record for the node.
func recordNodeExecution(ctx *EngineContext, node core.NodeInterface, nodeResp *common.NodeResponse,
	nodeErr *tidcommon.ServiceError, executionStartTime int64, executionEndTime int64) {
	nodeID := node.GetID()
	record := ctx.ExecutionHistory[nodeID]

	// Create new record if it does not exist
	if record == nil {
		nextStep := len(ctx.ExecutionHistory) + 1
		newRecord := createExecutionRecord(node, nextStep)
		ctx.ExecutionHistory[nodeID] = &newRecord
		record = &newRecord
	}

	attempt := createExecutionAttempt(record, nodeResp, nodeErr, executionStartTime, executionEndTime)
	record.Executions = append(record.Executions, attempt)

	record.Status = attempt.Status
	record.EndTime = attempt.EndTime
}

// createExecutionRecord creates a new node execution record.
func createExecutionRecord(node core.NodeInterface, step int) providers.NodeExecutionRecord {
	record := providers.NodeExecutionRecord{
		NodeID:     node.GetID(),
		NodeType:   string(node.GetType()),
		Step:       step,
		Status:     providers.FlowStatusIncomplete,
		Executions: make([]providers.ExecutionAttempt, 0),
		StartTime:  time.Now().Unix(),
	}

	// Set executor details if applicable (only for executor-backed nodes)
	if node.GetType() == common.NodeTypeTaskExecution {
		if executableNode, ok := node.(core.ExecutorBackedNodeInterface); ok {
			executor := executableNode.GetExecutor()
			if executor != nil {
				record.ExecutorName = executor.GetName()
				record.ExecutorType = executor.GetType()
			}
			record.ExecutorMode = executableNode.GetMode()
		}
	}

	return record
}

// createExecutionAttempt creates a new execution attempt.
func createExecutionAttempt(nodeRecord *providers.NodeExecutionRecord, nodeResp *common.NodeResponse,
	nodeErr *tidcommon.ServiceError, executionStartTime int64, executionEndTime int64) providers.ExecutionAttempt {
	attempt := providers.ExecutionAttempt{
		Attempt:   len(nodeRecord.Executions) + 1,
		Timestamp: executionEndTime,
		StartTime: executionStartTime,
		EndTime:   executionEndTime,
	}

	// Determine status
	if nodeErr != nil {
		attempt.Status = providers.FlowStatusError
	} else if nodeResp != nil {
		switch nodeResp.Status {
		case common.NodeStatusComplete:
			attempt.Status = providers.FlowStatusComplete
		case common.NodeStatusIncomplete:
			attempt.Status = providers.FlowStatusIncomplete
		case common.NodeStatusFailure:
			attempt.Status = providers.FlowStatusError
		default:
			attempt.Status = providers.FlowStatusIncomplete
		}
	}

	return attempt
}

// publishNodeExecutionStartedEvent publishes an observability event when node execution starts.
func publishNodeExecutionStartedEvent(
	ctx *EngineContext,
	node core.NodeInterface,
	obsSvc providers.ObservabilityProvider,
) {
	if obsSvc == nil || !obsSvc.IsEnabled() {
		return
	}

	// Get node execution record to determine step number and attempt
	record := ctx.ExecutionHistory[node.GetID()]
	stepNumber := len(ctx.ExecutionHistory) + 1
	attemptNumber := 1
	if record != nil {
		stepNumber = record.Step
		attemptNumber = len(record.Executions) + 1
	}

	evt := event.NewEvent(
		ctx.TraceID,
		string(event.EventTypeFlowNodeExecutionStarted),
		event.ComponentFlowEngine,
	).
		WithStatus(providers.StatusInProgress).
		WithData(event.DataKey.ExecutionID, ctx.ExecutionID).
		WithData(event.DataKey.FlowType, string(ctx.FlowType)).
		WithData(event.DataKey.NodeID, node.GetID()).
		WithData(event.DataKey.NodeType, string(node.GetType())).
		WithData(event.DataKey.StepNumber, fmt.Sprintf("%d", stepNumber)).
		WithData(event.DataKey.AttemptNumber, fmt.Sprintf("%d", attemptNumber))
	addFlowEventContext(ctx, evt, ctx.AuthUser)

	obsSvc.PublishEvent(ctx.Context, evt)
}

// publishNodeExecutionCompletedEvent publishes an observability event when node execution completes or fails.
func publishNodeExecutionCompletedEvent(ctx *EngineContext, node core.NodeInterface,
	nodeResp *common.NodeResponse, nodeErr *tidcommon.ServiceError,
	executionStartTime int64, executionEndTime int64, obsSvc providers.ObservabilityProvider) {
	if obsSvc == nil || !obsSvc.IsEnabled() {
		return
	}

	// Get node execution record to determine step number and attempt
	record := ctx.ExecutionHistory[node.GetID()]
	if record == nil {
		return
	}

	stepNumber := record.Step
	attemptNumber := len(record.Executions)

	// Determine event type and status based on outcome
	var eventType providers.EventType
	var status string
	var nodeStatus string

	if nodeErr != nil {
		eventType = event.EventTypeFlowNodeExecutionFailed
		status = providers.StatusFailure
		nodeStatus = string(providers.FlowStatusError)
	} else if nodeResp != nil {
		switch nodeResp.Status {
		case common.NodeStatusComplete:
			eventType = event.EventTypeFlowNodeExecutionCompleted
			status = providers.StatusSuccess
			nodeStatus = string(providers.FlowStatusComplete)
		case common.NodeStatusIncomplete:
			eventType = event.EventTypeFlowNodeExecutionCompleted
			status = providers.StatusSuccess
			nodeStatus = string(providers.FlowStatusIncomplete)
		case common.NodeStatusFailure:
			eventType = event.EventTypeFlowNodeExecutionFailed
			status = providers.StatusFailure
			nodeStatus = string(providers.FlowStatusError)
		default:
			eventType = event.EventTypeFlowNodeExecutionCompleted
			status = providers.StatusSuccess
			nodeStatus = string(nodeResp.Status)
		}
	} else {
		eventType = event.EventTypeFlowNodeExecutionCompleted
		status = providers.StatusSuccess
		nodeStatus = string(providers.FlowStatusComplete)
	}

	// Calculate duration in milliseconds
	durationMs := executionEndTime - executionStartTime

	evt := event.NewEvent(
		ctx.TraceID,
		string(eventType),
		event.ComponentFlowEngine,
	).
		WithStatus(status).
		WithData(event.DataKey.ExecutionID, ctx.ExecutionID).
		WithData(event.DataKey.FlowType, string(ctx.FlowType)).
		WithData(event.DataKey.NodeID, node.GetID()).
		WithData(event.DataKey.NodeType, string(node.GetType())).
		WithData(event.DataKey.NodeStatus, nodeStatus).
		WithData(event.DataKey.StepNumber, fmt.Sprintf("%d", stepNumber)).
		WithData(event.DataKey.AttemptNumber, fmt.Sprintf("%d", attemptNumber)).
		WithData(event.DataKey.DurationMs, fmt.Sprintf("%d", durationMs))

	// The node that authenticates the subject reports it on its own response, and the engine merges
	// that into the context only after this event is published. Prefer the response so the
	// authenticating node's own event carries the subject it just resolved, rather than first
	// reporting it one node later.
	addFlowEventContext(ctx, evt, subjectAuthUser(ctx, nodeResp))

	// Add error or failure details
	if nodeErr != nil {
		evt.WithData(event.DataKey.Error, processServiceErrorForEventPublish(nodeErr))
	} else if nodeResp != nil && nodeResp.Error != nil {
		evt.WithData(event.DataKey.Error, processNodeResponseErrorForEventPublish(nodeResp))
	}

	obsSvc.PublishEvent(ctx.Context, evt)
}

// publishFlowStartedEvent publishes an observability event when flow execution starts.
func publishFlowStartedEvent(ctx *EngineContext, obsSvc providers.ObservabilityProvider) {
	if obsSvc == nil || !obsSvc.IsEnabled() {
		return
	}

	evt := event.NewEvent(
		ctx.TraceID,
		string(event.EventTypeFlowStarted),
		event.ComponentFlowEngine,
	).
		WithStatus(providers.StatusInProgress).
		WithData(event.DataKey.ExecutionID, ctx.ExecutionID).
		WithData(event.DataKey.FlowType, string(ctx.FlowType))
	addFlowEventContext(ctx, evt, ctx.AuthUser)

	obsSvc.PublishEvent(ctx.Context, evt)
}

// publishFlowCompletedEvent publishes an observability event when flow execution completes successfully.
func publishFlowCompletedEvent(
	ctx *EngineContext,
	flowStartTime int64,
	flowEndTime int64,
	obsSvc providers.ObservabilityProvider,
) {
	if obsSvc == nil || !obsSvc.IsEnabled() {
		return
	}

	// Calculate duration in milliseconds
	durationMs := flowEndTime - flowStartTime

	evt := event.NewEvent(
		ctx.TraceID,
		string(event.EventTypeFlowCompleted),
		event.ComponentFlowEngine,
	).
		WithStatus(providers.StatusSuccess).
		WithData(event.DataKey.ExecutionID, ctx.ExecutionID).
		WithData(event.DataKey.FlowType, string(ctx.FlowType)).
		WithData(event.DataKey.DurationMs, fmt.Sprintf("%d", durationMs))
	addFlowEventContext(ctx, evt, ctx.AuthUser)

	obsSvc.PublishEvent(ctx.Context, evt)
}

// publishFlowFailedEvent publishes an observability event when flow execution fails.
func publishFlowFailedEvent(ctx *EngineContext, svcErr *tidcommon.ServiceError,
	flowStartTime int64, flowEndTime int64, obsSvc providers.ObservabilityProvider) {
	if obsSvc == nil || !obsSvc.IsEnabled() {
		return
	}

	// Calculate duration in milliseconds
	durationMs := flowEndTime - flowStartTime

	evt := event.NewEvent(
		ctx.TraceID,
		string(event.EventTypeFlowFailed),
		event.ComponentFlowEngine,
	).
		WithStatus(providers.StatusFailure).
		WithData(event.DataKey.ExecutionID, ctx.ExecutionID).
		WithData(event.DataKey.FlowType, string(ctx.FlowType)).
		WithData(event.DataKey.DurationMs, fmt.Sprintf("%d", durationMs))
	addFlowEventContext(ctx, evt, ctx.AuthUser)

	// Add error details if available
	if svcErr != nil {
		evt.WithData(event.DataKey.Error, processServiceErrorForEventPublish(svcErr))
	}

	obsSvc.PublishEvent(ctx.Context, evt)
}

// addFlowEventContext stamps the shared context of a flow execution onto an observability event: the
// execution id as the correlation identifier, the entity the flow runs for (its resource ID, its
// OAuth client_id, and its principal type, so an agent-driven flow is distinguishable from an
// application one without a registry lookup), and the authenticated subject once one is resolved.
// The subject is reported as its entity resource ID rather than the subject the token will carry:
// the latter is configurable per application through SubjectAttribute and may be a directly
// identifying attribute, while the resource ID is opaque and joins with the token events.
// authUser carries that subject: callers pass the engine context's copy, except the node-completed
// publisher, which prefers the node response (see publishNodeExecutionCompletedEvent).
func addFlowEventContext(ctx *EngineContext, evt *providers.Event, authUser providers.AuthUser) {
	evt.WithData(event.DataKey.EntityID, ctx.AppID)
	evt.WithData(event.DataKey.CorrelationID, ctx.ExecutionID)

	if clientID := ctx.Application.OAuthClientID(); clientID != "" {
		evt.WithData(event.DataKey.ClientID, clientID)
	}
	if actorType := event.PrincipalType(string(ctx.Application.EntityCategory)); actorType != "" {
		evt.WithData(event.DataKey.ActorType, actorType)
	}

	subject, subjectCategory := authenticatedSubject(authUser)
	if subject == "" {
		return
	}
	evt.WithData(event.DataKey.Subject, subject)
	if subjectType := event.PrincipalType(subjectCategory); subjectType != "" {
		evt.WithData(event.DataKey.SubjectType, subjectType)
	}
}

// subjectAuthUser picks the authentication state that describes the subject at the time a node
// completes: the node response's when it has resolved one, otherwise the engine context's.
func subjectAuthUser(ctx *EngineContext, nodeResp *common.NodeResponse) providers.AuthUser {
	if nodeResp != nil {
		if subject, _ := authenticatedSubject(nodeResp.AuthUser); subject != "" {
			return nodeResp.AuthUser
		}
	}
	return ctx.AuthUser
}

// authenticatedSubject returns the entity id and category of the subject an authentication resolved,
// or empty strings when it has resolved none. Both are read from the entity reference the
// authentication executors record on AuthUser, so an agent that authenticates through a flow is
// reported as an agent subject rather than assumed to be a user. Providers are visited in the stable
// order AuthUser.ProviderNames guarantees; the first resolved reference wins.
func authenticatedSubject(authUser providers.AuthUser) (subject, category string) {
	for _, provider := range authUser.ProviderNames() {
		state, ok := authUser.StateFor(provider)
		if !ok || state.EntityReference == nil || state.EntityReference.EntityID == "" {
			continue
		}
		return state.EntityReference.EntityID, state.EntityReference.EntityCategory
	}
	return "", ""
}

// processServiceErrorForEventPublish processes a service error to extract relevant information
// for observability events.
func processServiceErrorForEventPublish(svcErr *tidcommon.ServiceError) map[string]interface{} {
	if svcErr == nil {
		return nil
	}

	return map[string]interface{}{
		"code": svcErr.Code,
		"message": map[string]string{
			"key":          svcErr.Error.Key,
			"defaultValue": svcErr.Error.DefaultValue,
		},
		"description": map[string]string{
			"key":          svcErr.ErrorDescription.Key,
			"defaultValue": svcErr.ErrorDescription.DefaultValue,
		},
	}
}

// processNodeResponseErrorForEventPublish processes the node response error to extract relevant information
// for observability events.
func processNodeResponseErrorForEventPublish(nodeResp *common.NodeResponse) map[string]interface{} {
	if nodeResp == nil || nodeResp.Error == nil {
		return nil
	}

	return map[string]interface{}{
		"code": nodeResp.Error.Code,
		"message": map[string]string{
			"key":          nodeResp.Error.Error.Key,
			"defaultValue": nodeResp.Error.Error.DefaultValue,
		},
		"description": map[string]string{
			"key":          nodeResp.Error.ErrorDescription.Key,
			"defaultValue": nodeResp.Error.ErrorDescription.DefaultValue,
		},
	}
}

// ssoFlowID returns the current flow's ID (used as the SSO group key), or "" if no graph
// is set on the context.
func ssoFlowID(ctx *EngineContext) string {
	if ctx == nil {
		return ""
	}
	// A sign-out flow operates on a different flow's session than the one it runs; SessionFlowID
	// carries that flow (the login flow) so the inbound cookie, SSO inputs, and cookie clear all
	// resolve under it. Other flows fall back to the running flow's own id.
	if ctx.SessionFlowID != "" {
		return ctx.SessionFlowID
	}
	if ctx.Graph == nil {
		return ""
	}
	return ctx.Graph.GetID()
}

// graphInterceptorInputs returns the inputs of the graph's interceptors of the given modes.
func graphInterceptorInputs(graph core.GraphInterface, modes ...providers.InterceptorMode) []providers.Input {
	if graph == nil {
		return nil
	}
	var inputs []providers.Input
	for _, mode := range modes {
		for _, unit := range graph.GetInterceptors(mode) {
			if ic := unit.GetInterceptor(); ic != nil {
				inputs = append(inputs, ic.GetInputs()...)
			}
		}
	}
	return inputs
}
