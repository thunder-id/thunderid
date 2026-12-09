// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package graphbuilder

import (
	"context"
	"errors"
	"fmt"
	"sort"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/flow/executormeta"
	"github.com/thunder-id/thunderid/internal/flow/interceptor"
	"github.com/thunder-id/thunderid/internal/system/log"
)

// graphBuilder is the implementation of GraphBuilderInterface.
type graphBuilder struct {
	flowFactory         core.FlowFactoryInterface
	executorRegistry    core.ExecutorMetadataProvider
	interceptorRegistry interceptor.InterceptorRegistryInterface
	graphCache          core.GraphCacheInterface
	logger              *log.Logger
}

// Initialize creates a new graph builder instance.
func Initialize(
	flowFactory core.FlowFactoryInterface,
	executorRegistry core.ExecutorMetadataProvider,
	interceptorRegistry interceptor.InterceptorRegistryInterface,
	graphCache core.GraphCacheInterface,
) GraphBuilderInterface {
	return &graphBuilder{
		flowFactory:         flowFactory,
		executorRegistry:    executorRegistry,
		interceptorRegistry: interceptorRegistry,
		graphCache:          graphCache,
		logger:              log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowGraphBuilder")),
	}
}

// GetGraph retrieves a cached graph or builds a new one from the flow definition.
func (b *graphBuilder) GetGraph(ctx context.Context, flow *providers.CompleteFlowDefinition) (
	core.GraphInterface, *tidcommon.ServiceError) {
	if flow == nil || len(flow.Nodes) == 0 {
		return nil, tidcommon.CustomServiceError(errorInvalidFlowData, tidcommon.I18nMessage{
			Key:          "error.flow.graphbuilder.invalid_flow_data_nil_or_empty_description",
			DefaultValue: "Flow definition is nil or has no nodes",
		})
	}

	logger := b.logger.With(log.String("flowID", flow.ID))
	// Check cache first, with version-based staleness detection.
	// The flow definition (with ActiveVersion) comes from the Redis-backed store,
	// so all nodes see the latest version even though the graph cache is local.
	if cachedGraph, ok := b.graphCache.Get(ctx, flow.ID); ok {
		if cachedGraph.GetVersion() == flow.ActiveVersion {
			logger.Debug(ctx, "Graph retrieved from cache")
			return cachedGraph, nil
		}
		logger.Debug(ctx, "Cached graph version mismatch, rebuilding",
			log.Int("cachedVersion", cachedGraph.GetVersion()),
			log.Int("activeVersion", flow.ActiveVersion))
		if err := b.graphCache.Invalidate(ctx, flow.ID); err != nil {
			logger.Error(ctx, "Failed to invalidate stale graph from cache", log.Error(err))
		}
	}

	graph, err := b.buildGraph(ctx, flow)
	if err != nil {
		logger.Error(ctx, "Failed to build graph", log.Error(err))
		return nil, &errorGraphBuildFailure
	}

	// Cache the built graph
	if cacheErr := b.graphCache.Set(ctx, flow.ID, graph); cacheErr != nil {
		logger.Error(ctx, "Failed to cache graph", log.Error(cacheErr))
	}
	logger.Debug(ctx, "Graph built and cached successfully")

	return graph, nil
}

// ValidateGraph builds the graph from the flow definition without caching, used for validation at create/update time.
func (b *graphBuilder) ValidateGraph(
	ctx context.Context, flow *providers.CompleteFlowDefinition,
) *tidcommon.ServiceError {
	if _, err := b.buildGraph(ctx, flow); err != nil {
		return tidcommon.CustomServiceError(errorGraphBuildFailure, tidcommon.I18nMessage{
			Key:          "error.flow.graphbuilder.graph_validation_failure_description",
			DefaultValue: err.Error(),
		})
	}

	return nil
}

// InvalidateCache invalidates the cached graph for the given flow ID.
func (b *graphBuilder) InvalidateCache(ctx context.Context, flowID string) {
	if flowID == "" {
		return
	}

	if err := b.graphCache.Invalidate(ctx, flowID); err != nil {
		b.logger.Error(ctx, "Failed to delete graph from cache",
			log.String("flowID", flowID), log.Error(err))
	}
	b.logger.Debug(ctx, "Graph cache invalidated", log.String("flowID", flowID))
}

// buildGraph converts a CompleteFlowDefinition to a core.GraphInterface for execution.
func (b *graphBuilder) buildGraph(
	ctx context.Context,
	flow *providers.CompleteFlowDefinition,
) (core.GraphInterface, error) {
	if flow == nil || len(flow.Nodes) == 0 {
		return nil, fmt.Errorf("flow definition is nil or has no nodes")
	}

	// Create a graph
	graph := b.flowFactory.CreateGraph(flow.ID, flow.FlowType, flow.ActiveVersion)

	// Process all nodes and build the graph structure
	edges := make(map[string][]string)
	boundaries := make([]segmentBoundary, 0)
	for i := range flow.Nodes {
		if err := b.processNode(ctx, &flow.Nodes[i], flow.Nodes, graph, edges, &boundaries); err != nil {
			return nil, fmt.Errorf("failed to process node %s: %w", flow.Nodes[i].ID, err)
		}
	}

	if err := b.addGraphEdges(graph, edges); err != nil {
		return nil, err
	}
	markHandingOffInvites(graph, flow.Nodes)

	if err := b.determineAndSetStartNode(graph); err != nil {
		return nil, err
	}

	b.computeSegments(graph, boundaries)
	if err := b.attachInterceptors(flow, graph); err != nil {
		return nil, err
	}

	return graph, nil
}

// variablesNodeProperties returns the properties every VARIABLES node of the flow carries: the declarations of all the
// VARIABLES nodes, so that each time one runs it resolves the whole set of variables again. The flow definition keeps
// each node with only what it declares.
func (b *graphBuilder) variablesNodeProperties(nodes []providers.NodeDefinition) (map[string]interface{}, error) {
	var all []providers.VariableDefinition
	for i := range nodes {
		if nodes[i].Type == string(common.NodeTypeVariables) {
			all = append(all, nodes[i].Inputs...)
		}
	}
	properties, err := core.PropertiesFor(all)
	if err != nil {
		return nil, fmt.Errorf("the variables of the flow are not readable: %w", err)
	}
	return properties, nil
}

// processNode processes a single node definition and adds it to the graph.
func (b *graphBuilder) processNode(
	ctx context.Context,
	nodeDef *providers.NodeDefinition,
	allNodes []providers.NodeDefinition,
	graph core.GraphInterface,
	edges map[string][]string,
	boundaries *[]segmentBoundary,
) error {
	isFinalNode := nodeDef.OnSuccess == "" &&
		nodeDef.OnFailure == "" &&
		len(nodeDef.Prompts) == 0 &&
		nodeDef.Next == "" &&
		nodeDef.Flow == nil

	// TODO: Temporarily add the call node validation here.
	// Should be moved to flow validator once implemented.
	if nodeDef.Type == string(common.NodeTypeCall) {
		if err := b.validateCallNodeDefinition(nodeDef); err != nil {
			return err
		}
	}

	properties := nodeDef.Properties
	if nodeDef.Type == string(common.NodeTypeVariables) {
		var err error
		if properties, err = b.variablesNodeProperties(allNodes); err != nil {
			return err
		}
	}

	// Construct a new node. Here we set isStartNode to false by default
	node, err := b.flowFactory.CreateNode(nodeDef.ID, nodeDef.Type, properties,
		false, isFinalNode)
	if err != nil {
		return fmt.Errorf("failed to create node %s: %w", nodeDef.ID, err)
	}

	if err := b.configureNodeNavigation(nodeDef, allNodes, node, edges); err != nil {
		return err
	}

	b.configureNodeInputs(ctx, nodeDef, node)
	b.configureNodeMeta(nodeDef, node)
	b.configureNodeVariant(nodeDef, node)
	b.configureNodeCondition(nodeDef, node)

	if err := b.configureNodePrompts(ctx, nodeDef, node, edges); err != nil {
		return err
	}
	if err := b.configureDisplayOnlyProperties(ctx, nodeDef, node, edges, boundaries); err != nil {
		return err
	}
	if err := b.configureNodeExecutor(ctx, nodeDef, node); err != nil {
		return err
	}
	b.configureCallNodeReference(nodeDef, node)

	// Add node to the graph
	if err := graph.AddNode(node); err != nil {
		return fmt.Errorf("failed to add node %s to the graph: %w", nodeDef.ID, err)
	}

	return nil
}

// configureNodeNavigation configures the onSuccess and onFailure properties for a node.
func (b *graphBuilder) configureNodeNavigation(nodeDef *providers.NodeDefinition, allNodes []providers.NodeDefinition,
	node core.NodeInterface, edges map[string][]string) error {
	// Set onSuccess if defined
	if nodeDef.OnSuccess != "" {
		if nodeWithOnSuccess, ok := node.(interface{ SetOnSuccess(string) }); ok {
			nodeWithOnSuccess.SetOnSuccess(nodeDef.OnSuccess)
		}

		// Add edge for graph structure
		if _, exists := edges[nodeDef.ID]; !exists {
			edges[nodeDef.ID] = []string{}
		}
		edges[nodeDef.ID] = append(edges[nodeDef.ID], nodeDef.OnSuccess)
	}

	// Set onFailure if defined
	if nodeDef.OnFailure != "" {
		// CALL nodes may route onFailure to any node type, not just PROMPT.
		if nodeDef.Type != string(common.NodeTypeCall) {
			if err := b.validateOnFailureTarget(allNodes, nodeDef.OnFailure); err != nil {
				return fmt.Errorf("invalid onFailure configuration for node %s: %w", nodeDef.ID, err)
			}
		}
		if taskNode, ok := node.(core.ExecutorBackedNodeInterface); ok {
			taskNode.SetOnFailure(nodeDef.OnFailure)
		}
		if callNode, ok := node.(core.CallNodeInterface); ok {
			callNode.SetOnFailure(nodeDef.OnFailure)
		}
		if variablesNode, ok := node.(core.VariablesNodeInterface); ok {
			variablesNode.SetOnFailure(nodeDef.OnFailure)
		}

		// Add edge for graph structure
		if _, exists := edges[nodeDef.ID]; !exists {
			edges[nodeDef.ID] = []string{}
		}
		edges[nodeDef.ID] = append(edges[nodeDef.ID], nodeDef.OnFailure)
	}

	// Set onIncomplete if defined
	if nodeDef.OnIncomplete != "" {
		if err := b.validateOnIncompleteTarget(allNodes, nodeDef.OnIncomplete); err != nil {
			return fmt.Errorf("invalid onIncomplete configuration for node %s: %w", nodeDef.ID, err)
		}
		if taskNode, ok := node.(core.ExecutorBackedNodeInterface); ok {
			taskNode.SetOnIncomplete(nodeDef.OnIncomplete)
		}

		// Add edge for graph structure
		if _, exists := edges[nodeDef.ID]; !exists {
			edges[nodeDef.ID] = []string{}
		}
		edges[nodeDef.ID] = append(edges[nodeDef.ID], nodeDef.OnIncomplete)
	}

	// Set onResume if defined. A later run starts there; this run never follows it.
	if nodeDef.OnResume != "" {
		taskNode, ok := node.(core.ExecutorBackedNodeInterface)
		if !ok || nodeDef.Type != string(common.NodeTypeTaskExecution) {
			return fmt.Errorf("node %s: 'onResume' is allowed only on TASK_EXECUTION nodes", nodeDef.ID)
		}
		if !hasNode(allNodes, nodeDef.OnResume) {
			return fmt.Errorf("invalid onResume configuration for node %s: target node not found", nodeDef.ID)
		}
		taskNode.SetOnResume(nodeDef.OnResume)
		edges[nodeDef.ID] = append(edges[nodeDef.ID], nodeDef.OnResume)
	}

	// Set onResend if defined. A resend runs the flow again from there; this run never follows it.
	if nodeDef.OnResend != "" {
		taskNode, ok := node.(core.ExecutorBackedNodeInterface)
		if !ok || nodeDef.Type != string(common.NodeTypeTaskExecution) {
			return fmt.Errorf("node %s: 'onResend' is allowed only on TASK_EXECUTION nodes", nodeDef.ID)
		}
		if !hasNode(allNodes, nodeDef.OnResend) {
			return fmt.Errorf("invalid onResend configuration for node %s: target node not found", nodeDef.ID)
		}
		taskNode.SetOnResend(nodeDef.OnResend)
		edges[nodeDef.ID] = append(edges[nodeDef.ID], nodeDef.OnResend)
	}

	return nil
}

// hasNode reports whether nodes holds a node with the given ID.
func hasNode(nodes []providers.NodeDefinition, nodeID string) bool {
	for _, node := range nodes {
		if node.ID == nodeID {
			return true
		}
	}
	return false
}

// validateOnFailureTarget validates that the onFailure target node is a PROMPT node.
func (b *graphBuilder) validateOnFailureTarget(nodes []providers.NodeDefinition, targetNodeID string) error {
	for _, node := range nodes {
		if node.ID == targetNodeID {
			if node.Type != "PROMPT" {
				return errors.New("onFailure must point to a PROMPT node")
			}
			return nil
		}
	}
	return errors.New("onFailure target node not found")
}

// validateOnIncompleteTarget validates that the onIncomplete target node is a PROMPT node.
func (b *graphBuilder) validateOnIncompleteTarget(nodes []providers.NodeDefinition, targetNodeID string) error {
	for _, node := range nodes {
		if node.ID == targetNodeID {
			if node.Type != "PROMPT" {
				return errors.New("onIncomplete must point to a PROMPT node")
			}
			return nil
		}
	}
	return errors.New("onIncomplete target node not found")
}

// validateCallNodeDefinition validates the constraints specific to CALL nodes.
func (b *graphBuilder) validateCallNodeDefinition(nodeDef *providers.NodeDefinition) error {
	if nodeDef.Flow == nil || nodeDef.Flow.Ref == "" {
		return fmt.Errorf("CALL node %s: 'flow.ref' is required", nodeDef.ID)
	}
	if nodeDef.OnSuccess == "" {
		return fmt.Errorf("CALL node %s: 'onSuccess' is required", nodeDef.ID)
	}
	if nodeDef.OnIncomplete != "" {
		return fmt.Errorf("CALL node %s: 'onIncomplete' is not allowed on CALL nodes", nodeDef.ID)
	}
	if len(nodeDef.Prompts) > 0 {
		return fmt.Errorf("CALL node %s: 'prompts' is not allowed on CALL nodes", nodeDef.ID)
	}
	if nodeDef.Executor != nil {
		return fmt.Errorf("CALL node %s: 'executor' is not allowed on CALL nodes", nodeDef.ID)
	}
	return nil
}

// configureCallNodeReference sets the referenced flow ID on CALL nodes.
func (b *graphBuilder) configureCallNodeReference(nodeDef *providers.NodeDefinition, node core.NodeInterface) {
	if nodeDef.Flow == nil || nodeDef.Flow.Ref == "" {
		return
	}
	if callNode, ok := node.(core.CallNodeInterface); ok {
		callNode.SetReferencedFlow(nodeDef.Flow.Ref)
	}
}

// configureNodeInputs configures the inputs for executor-backed nodes.
// Validation rules on executor inputs are intentionally not propagated:
// executor inputs are read from runtime context (already validated at the
// preceding PROMPT node), so per-rule re-validation here would be redundant.
func (b *graphBuilder) configureNodeInputs(
	ctx context.Context,
	nodeDef *providers.NodeDefinition,
	node core.NodeInterface,
) {
	logger := b.logger.With(log.String(log.LoggerKeyNodeID, nodeDef.ID))

	executorNode, ok := node.(core.ExecutorBackedNodeInterface)
	if !ok {
		logger.Debug(ctx, "Node is not executor-backed; skipping input configuration")
		return
	}

	if nodeDef.Executor == nil || len(nodeDef.Executor.Inputs) == 0 {
		logger.Debug(ctx, "No inputs defined for executor; setting empty input list")
		executorNode.SetInputs([]providers.Input{})
		return
	}

	inputs := make([]providers.Input, len(nodeDef.Executor.Inputs))
	for i, input := range nodeDef.Executor.Inputs {
		inputs[i] = providers.Input{
			Ref:          input.Ref,
			Identifier:   input.Identifier,
			Type:         input.Type,
			Required:     input.Required,
			OneTimeUse:   input.OneTimeUse,
			DefaultValue: input.DefaultValue,
			Constant:     input.Constant,
		}
	}
	executorNode.SetInputs(inputs)
}

// configureNodeVariant sets the prompt node's variant from the node definition.
func (b *graphBuilder) configureNodeVariant(nodeDef *providers.NodeDefinition, node core.NodeInterface) {
	if nodeDef.Variant == "" {
		return
	}
	if promptNode, ok := node.(core.PromptNodeInterface); ok {
		promptNode.SetVariant(nodeDef.Variant)
	}
}

// configureNodeMeta configures the meta object for a prompt node.
func (b *graphBuilder) configureNodeMeta(nodeDef *providers.NodeDefinition, node core.NodeInterface) {
	if nodeDef.Meta == nil {
		return
	}

	// Set meta only if the node is a prompt node
	if promptNode, ok := node.(core.PromptNodeInterface); ok {
		promptNode.SetMeta(nodeDef.Meta)
	}
}

// configureNodeCondition configures the condition for a node.
func (b *graphBuilder) configureNodeCondition(nodeDef *providers.NodeDefinition, node core.NodeInterface) {
	if nodeDef.Condition != nil && (nodeDef.Condition.Key != "" || nodeDef.Condition.Value != "") {
		node.SetCondition(&core.NodeCondition{
			Key:    nodeDef.Condition.Key,
			Value:  nodeDef.Condition.Value,
			OnSkip: nodeDef.Condition.OnSkip,
		})
	}
}

// configureNodePrompts configures the prompts for a prompt node.
func (b *graphBuilder) configureNodePrompts(
	ctx context.Context,
	nodeDef *providers.NodeDefinition,
	node core.NodeInterface,
	edges map[string][]string,
) error {
	logger := b.logger.With(log.String(log.LoggerKeyNodeID, nodeDef.ID))

	if len(nodeDef.Prompts) == 0 {
		logger.Debug(ctx, "No prompts to configure for this node")
		return nil
	}

	promptNode, ok := node.(core.PromptNodeInterface)
	if !ok {
		logger.Debug(ctx, "Node is not a prompt node; skipping prompt configuration")
		return nil
	}

	prompts := make([]common.Prompt, len(nodeDef.Prompts))
	for i, promptDef := range nodeDef.Prompts {
		// Convert inputs
		inputs := make([]providers.Input, len(promptDef.Inputs))
		for j, inputDef := range promptDef.Inputs {
			validation, err := common.ToValidationRules(inputDef.Validation)
			if err != nil {
				return fmt.Errorf("node %s, prompt %d, input %s: %w",
					nodeDef.ID, i, inputDef.Identifier, err)
			}
			inputs[j] = providers.Input{
				Ref:          inputDef.Ref,
				Identifier:   inputDef.Identifier,
				Type:         inputDef.Type,
				Required:     inputDef.Required,
				OneTimeUse:   inputDef.OneTimeUse,
				DefaultValue: inputDef.DefaultValue,
				Constant:     inputDef.Constant,
				Validation:   validation,
			}
		}
		prompts[i].Inputs = inputs

		// Convert action if present
		if promptDef.Action != nil {
			prompts[i].Action = &common.Action{
				Ref:      promptDef.Action.Ref,
				Type:     promptDef.Action.Type,
				NextNode: promptDef.Action.NextNode,
			}

			// Add edge for the action's next node
			if _, exists := edges[nodeDef.ID]; !exists {
				edges[nodeDef.ID] = []string{}
			}
			edges[nodeDef.ID] = append(edges[nodeDef.ID], promptDef.Action.NextNode)
		}
	}

	promptNode.SetPrompts(prompts)

	return nil
}

// configureDisplayOnlyProperties configures the 'next' and 'message' fields for display-only prompt nodes.
// It also records segment boundaries for later segment computation.
func (b *graphBuilder) configureDisplayOnlyProperties(
	ctx context.Context, nodeDef *providers.NodeDefinition, node core.NodeInterface,
	edges map[string][]string, boundaries *[]segmentBoundary) error {
	logger := b.logger.With(log.String(log.LoggerKeyNodeID, nodeDef.ID))

	if nodeDef.Next == "" {
		return nil
	}

	promptNode, ok := node.(core.PromptNodeInterface)
	if !ok {
		return fmt.Errorf("'next' field is only valid on PROMPT nodes, but node %s is of type %s",
			nodeDef.ID, nodeDef.Type)
	}

	if len(nodeDef.Prompts) > 0 {
		return fmt.Errorf("node %s has both 'prompts' and 'next'; these are mutually exclusive",
			nodeDef.ID)
	}

	logger.Debug(ctx, "Configuring display-only next for prompt node", log.String("next", nodeDef.Next))
	promptNode.SetNextNode(nodeDef.Next)

	if nodeDef.Message != "" {
		promptNode.SetMessage(nodeDef.Message)
	}

	if _, exists := edges[nodeDef.ID]; !exists {
		edges[nodeDef.ID] = []string{}
	}
	edges[nodeDef.ID] = append(edges[nodeDef.ID], nodeDef.Next)

	if boundaries != nil {
		*boundaries = append(*boundaries, segmentBoundary{
			boundaryNodeID: nodeDef.ID,
			nextNodeID:     nodeDef.Next,
		})
	}

	return nil
}

// computeSegments builds the segments slice from detected display-only prompt boundaries.
// Segment 0 starts at the graph start node; each boundary yields a subsequent segment
// starting at the boundary's next node.
func (b *graphBuilder) computeSegments(g core.GraphInterface, boundaries []segmentBoundary) {
	if len(boundaries) == 0 {
		return
	}

	startNode, err := g.GetStartNode()
	if err != nil {
		return
	}

	segments := make([]core.Segment, 0, len(boundaries)+1)
	segments = append(segments, core.Segment{
		ID:          "seg-0",
		StartNodeID: startNode.GetID(),
	})
	for i, bnd := range boundaries {
		segments = append(segments, core.Segment{
			ID:          fmt.Sprintf("seg-%d", i+1),
			StartNodeID: bnd.nextNodeID,
		})
	}
	g.SetSegments(segments)
}

// configureNodeExecutor configures the executor for a node.
func (b *graphBuilder) configureNodeExecutor(
	ctx context.Context, nodeDef *providers.NodeDefinition, node core.NodeInterface) error {
	logger := b.logger.With(log.String(log.LoggerKeyNodeID, nodeDef.ID))

	if nodeDef.Executor == nil {
		logger.Debug(ctx, "No executor to configure for this node")
		return nil
	}

	executableNode, ok := node.(core.ExecutorBackedNodeInterface)
	if !ok {
		logger.Debug(ctx, "Node does not support executors; skipping executor configuration")
		return nil
	}

	executorName := nodeDef.Executor.Name
	if executorName != "" {
		if err := b.validateExecutorName(executorName); err != nil {
			return fmt.Errorf("error while validating executor %s: %w", executorName, err)
		}

		executableNode.SetExecutorName(executorName)

		// Set executor mode if specified
		if nodeDef.Executor.Mode != "" {
			executableNode.SetMode(nodeDef.Executor.Mode)
		}
	}

	return nil
}

// validateExecutorName validates that an executor with the given name is registered.
func (b *graphBuilder) validateExecutorName(executorName string) error {
	if executorName == "" {
		return fmt.Errorf("executor name cannot be empty")
	}
	if !b.executorRegistry.IsRegistered(executorName) {
		return fmt.Errorf("executor with name %s not registered", executorName)
	}

	return nil
}

// attachInterceptors creates interceptor execution units from the flow definition, merges them with
// defaults, groups by mode, sorts by priority, and attaches the resolved map to the graph.
func (b *graphBuilder) attachInterceptors(flow *providers.CompleteFlowDefinition, graph core.GraphInterface) error {
	resolved := make(map[providers.InterceptorMode][]core.InterceptorUnitInterface)

	// Process configured interceptors.
	for _, def := range flow.Interceptors {
		if _, isDefault := interceptor.DefaultInterceptorNames[def.Name]; isDefault {
			continue
		}
		if err := b.validateInterceptorName(def.Name); err != nil {
			return fmt.Errorf("error while validating interceptor %s: %w", def.Name, err)
		}

		unit := b.flowFactory.CreateInterceptorUnit(def.Name, def.Mode, def.Scope, def.ApplyTo, def.Properties)
		resolved[def.Mode] = append(resolved[def.Mode], unit)
	}

	// Merge default interceptors (pre-grouped by mode).
	for mode, defaults := range interceptor.DefaultInterceptorsByMode {
		for _, d := range defaults {
			resolved[mode] = append(resolved[mode], d.Clone())
		}
	}

	// Sort each mode group by priority (resolved from registry).
	for mode := range resolved {
		sort.Slice(resolved[mode], func(i, j int) bool {
			pi := b.getInterceptorPriority(resolved[mode][i].GetName())
			pj := b.getInterceptorPriority(resolved[mode][j].GetName())
			return pi < pj
		})
	}

	graph.SetInterceptors(resolved)

	return nil
}

// getInterceptorPriority looks up the priority of an interceptor by name from the registry.
func (b *graphBuilder) getInterceptorPriority(name string) int {
	ic, err := b.interceptorRegistry.GetInterceptor(name)
	if err != nil {
		return 0
	}
	return ic.GetPriority()
}

// validateInterceptorName validates that an interceptor with the given name is registered.
func (b *graphBuilder) validateInterceptorName(interceptorName string) error {
	if interceptorName == "" {
		return fmt.Errorf("interceptor name cannot be empty")
	}
	if !b.interceptorRegistry.IsRegistered(interceptorName) {
		return fmt.Errorf("interceptor with name %s not registered", interceptorName)
	}

	return nil
}

// addGraphEdges adds all collected edges to the graph.
func (b *graphBuilder) addGraphEdges(graph core.GraphInterface, edges map[string][]string) error {
	for sourceID, targetIDs := range edges {
		for _, targetID := range targetIDs {
			if err := graph.AddEdge(sourceID, targetID); err != nil {
				return fmt.Errorf("failed to add edge from %s to %s: %w", sourceID, targetID, err)
			}
		}
	}
	return nil
}

// determineAndSetStartNode determines the start node and sets it in the graph.
func (b *graphBuilder) determineAndSetStartNode(graph core.GraphInterface) error {
	for _, node := range graph.GetNodes() {
		if node.GetType() == common.NodeTypeStart {
			return graph.SetStartNode(node.GetID())
		}
	}
	return fmt.Errorf("no start node found in the graph definition")
}

type segmentBoundary struct {
	boundaryNodeID string
	nextNodeID     string
}

// markHandingOffInvites tells each invite step whose link a handoff uses, so it keeps its invitation for the handoff
// step. An invite step whose link a verify step of the same run uses keeps its token in the run.
func markHandingOffInvites(graph core.GraphInterface, nodes []providers.NodeDefinition) {
	index := make(map[string]*providers.NodeDefinition, len(nodes))
	for i := range nodes {
		index[nodes[i].ID] = &nodes[i]
	}
	for i := range nodes {
		if nodes[i].Executor == nil || nodes[i].Executor.Name != executormeta.ExecutorNameInviteExecutor ||
			nodes[i].Executor.Mode != executormeta.ExecutorModeGenerate {
			continue
		}
		if handoffs, _ := executormeta.InviteLinkTargets(nodes[i].ID, index); len(handoffs) == 0 {
			continue
		}
		if node, ok := graph.GetNode(nodes[i].ID); ok {
			if taskNode, ok := node.(core.ExecutorBackedNodeInterface); ok {
				taskNode.SetHandsOff(true)
			}
		}
	}
}
