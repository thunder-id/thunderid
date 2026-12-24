// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/executormeta"
	"github.com/thunder-id/thunderid/internal/system/log"
)

// ExecutorBackedNodeInterface extends NodeInterface for nodes backed by executors.
// Only task execution nodes implement this interface to delegate their execution logic to executors.
type ExecutorBackedNodeInterface interface {
	NodeInterface
	GetExecutorName() string
	SetExecutorName(name string)
	GetExecutor() providers.Executor
	SetExecutor(executor providers.Executor)
	GetInputs() []providers.Input
	SetInputs(inputs []providers.Input)
	GetOnSuccess() string
	SetOnSuccess(nodeID string)
	GetOnFailure() string
	SetOnFailure(nodeID string)
	GetOnIncomplete() string
	SetOnIncomplete(nodeID string)
	GetMode() string
	SetMode(mode string)
}

// taskExecutionNode represents a node that executes a task via an executor
type taskExecutionNode struct {
	*node
	executorName string
	executor     providers.Executor
	mode         string
	inputs       []providers.Input
	onSuccess    string
	onFailure    string
	onIncomplete string
	logger       *log.Logger
}

// Ensure taskExecutionNode implements ExecutorBackedNodeInterface
var _ ExecutorBackedNodeInterface = (*taskExecutionNode)(nil)

// newTaskExecutionNode creates a new TaskExecutionNode with the given details.
func newTaskExecutionNode(id string, properties map[string]interface{}, isStartNode bool,
	isFinalNode bool) NodeInterface {
	return &taskExecutionNode{
		node: &node{
			id:               id,
			_type:            common.NodeTypeTaskExecution,
			properties:       properties,
			isStartNode:      isStartNode,
			isFinalNode:      isFinalNode,
			nextNodeList:     []string{},
			previousNodeList: []string{},
		},
		executorName: "",
		executor:     nil,
		inputs:       []providers.Input{},
		logger: log.GetLogger().With(log.String(log.LoggerKeyComponentName, "TaskExecutionNode"),
			log.String(log.LoggerKeyNodeID, id)),
	}
}

// Execute executes the node's executor.
func (n *taskExecutionNode) Execute(ctx *providers.NodeContext) (*common.NodeResponse, *tidcommon.ServiceError) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))
	logger.Debug(ctx.Context, "Executing task execution node")

	if n.executor == nil {
		logger.Error(ctx.Context, "No executor configured for the node")
		return nil, &tidcommon.InternalServerError
	}

	// Set node properties in context, with any variable placeholders resolved. A resolved set of properties is a
	// copy: the node belongs to a graph every execution shares.
	if len(n.GetProperties()) > 0 {
		ctx.NodeProperties = n.GetProperties()
		if resolved, ok := resolveVariables(ctx.NodeProperties, ctx).(map[string]interface{}); ok {
			ctx.NodeProperties = resolved
		}
	} else {
		ctx.NodeProperties = make(map[string]interface{})
	}

	// Set executor mode in context
	ctx.ExecutorMode = n.mode

	n.enrichRuntimeData(ctx)
	if svcErr := n.resolveInputValues(ctx, logger); svcErr != nil {
		return nil, svcErr
	}

	execResp, svcErr := n.triggerExecutor(ctx, logger)
	if svcErr != nil {
		return nil, svcErr
	}

	nodeResp := n.buildNodeResponse(execResp)

	// Set the next node ID based on execution outcome
	if nodeResp.Status == common.NodeStatusComplete {
		if n.onSuccess != "" {
			nodeResp.NextNodeID = n.onSuccess
		}
	} else if nodeResp.Status == common.NodeStatusFailure && n.onFailure != "" {
		// Change status to Forward so engine forwards execution to onFailure node
		nodeResp.Status = common.NodeStatusForward
		nodeResp.NextNodeID = n.onFailure

		// Store failure reason in RuntimeData so it's available to the onFailure handler
		if nodeResp.Error != nil {
			if jsonBytes, err := json.Marshal(nodeResp.Error); err == nil {
				nodeResp.RuntimeData["failureReasonJSON"] = string(jsonBytes)
			}
		}

		// Clear user inputs consumed by this executor
		for _, input := range n.inputs {
			delete(ctx.UserInputs, input.Identifier)
		}
	} else if nodeResp.Status == common.NodeStatusIncomplete && n.onIncomplete != "" &&
		!n.pausesOnRedirection(nodeResp) {
		// Executor requires user input - forward to dedicated prompt node
		// Change status to Forward so engine forwards execution to onIncomplete node
		nodeResp.Status = common.NodeStatusForward
		nodeResp.NextNodeID = n.onIncomplete

		// Propagate failure reason if present
		if nodeResp.Error != nil {
			if nodeResp.RuntimeData == nil {
				nodeResp.RuntimeData = make(map[string]string)
			}
			if jsonBytes, err := json.Marshal(nodeResp.Error); err == nil {
				nodeResp.RuntimeData["failureReasonJSON"] = string(jsonBytes)
			}

			// Clear user inputs consumed by this executor
			for _, input := range n.inputs {
				delete(ctx.UserInputs, input.Identifier)
			}
		}
	} else if nodeResp.Status == common.NodeStatusIncomplete && nodeResp.Type == common.NodeResponseTypeView &&
		len(nodeResp.Inputs) == 0 {
		// Executor returned INCOMPLETE+VIEW with no inputs — broken executor implementation.
		// There is nothing for the client to act on; surface as a server error.
		logger.Error(ctx.Context, "Executor returned INCOMPLETE with VIEW type but no inputs")
		return nil, &tidcommon.InternalServerError
	}

	return nodeResp, nil
}

// enrichRuntimeData initializes the runtime data map and attaches identifiers like application, IDP,
// and sender IDs so downstream executors and placeholders can use them.
func (n *taskExecutionNode) enrichRuntimeData(ctx *providers.NodeContext) {
	if ctx.RuntimeData == nil {
		ctx.RuntimeData = make(map[string]string)
	}

	if ctx.EntityID != "" {
		ctx.RuntimeData["applicationId"] = ctx.EntityID
	}

	if idpID, ok := ctx.NodeProperties["idpId"].(string); ok && idpID != "" {
		ctx.RuntimeData["idpId"] = idpID
	}

	if senderID, ok := ctx.NodeProperties["senderId"].(string); ok && senderID != "" {
		ctx.RuntimeData["senderId"] = senderID
	}
}

// resolveInputValues writes the configured default and constant input values to UserInputs so the
// executor sees them. A constant replaces any existing value and a default only fills a missing one.
// An empty default is never written. A constant without a default value is a configuration error.
func (n *taskExecutionNode) resolveInputValues(ctx *providers.NodeContext,
	logger *log.Logger) *tidcommon.ServiceError {
	for _, input := range n.inputs {
		if input.DefaultValue == "" {
			if input.Constant {
				logger.Error(ctx.Context, "Constant input has no default value",
					log.String(log.LoggerKeyNodeID, n.GetID()), log.String("identifier", input.Identifier))
				return &tidcommon.InternalServerError
			}
			continue
		}
		if !input.Constant && hasUsableInputValue(ctx, input) {
			continue
		}
		writeInputDefault(ctx, input)
	}
	return nil
}

// triggerExecutor triggers the executor configured for the node.
func (n *taskExecutionNode) triggerExecutor(ctx *providers.NodeContext, logger *log.Logger) (
	*providers.ExecutorResponse, *tidcommon.ServiceError) {
	execResp, err := n.executor.Execute(ctx)
	if err != nil {
		logger.Error(ctx.Context, "Error executing node executor", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	if execResp == nil {
		logger.Error(ctx.Context, "Executor returned a nil response")
		return nil, &tidcommon.InternalServerError
	}

	return execResp, nil
}

// buildNodeResponse constructs a NodeResponse from the ExecutorResponse.
func (n *taskExecutionNode) buildNodeResponse(execResp *providers.ExecutorResponse) *common.NodeResponse {
	nodeResp := &common.NodeResponse{
		Error:             execResp.Error,
		Inputs:            execResp.Inputs,
		AdditionalData:    execResp.AdditionalData,
		RedirectURL:       execResp.RedirectURL,
		RuntimeData:       execResp.RuntimeData,
		SharedRuntimeData: execResp.SharedRuntimeData,
		ForwardedData:     execResp.ForwardedData,
		Assertion:         execResp.Assertion,
		AuthUser:          execResp.AuthUser,
		EngineData:        execResp.EngineData,
		RollbackActions:   execResp.RollbackData.Actions,
	}
	if nodeResp.AdditionalData == nil {
		nodeResp.AdditionalData = make(map[string]string)
	}
	if nodeResp.RuntimeData == nil {
		nodeResp.RuntimeData = make(map[string]string)
	}
	if nodeResp.ForwardedData == nil {
		nodeResp.ForwardedData = make(map[string]interface{})
	}
	if nodeResp.Inputs == nil {
		nodeResp.Inputs = make([]providers.Input, 0)
	}
	if nodeResp.Actions == nil {
		nodeResp.Actions = make([]common.Action, 0)
	}

	switch execResp.Status {
	case providers.ExecComplete:
		nodeResp.Status = common.NodeStatusComplete
		nodeResp.Type = ""
	case providers.ExecUserInputRequired:
		nodeResp.Status = common.NodeStatusIncomplete
		nodeResp.Type = common.NodeResponseTypeView
	case providers.ExecExternalRedirection:
		nodeResp.Status = common.NodeStatusIncomplete
		nodeResp.Type = common.NodeResponseTypeRedirection
	case providers.ExecRetry:
		nodeResp.Status = common.NodeStatusIncomplete
		nodeResp.Type = common.NodeResponseTypeRetry
	case providers.ExecFailure:
		nodeResp.Status = common.NodeStatusFailure
		nodeResp.Type = ""
	default:
		nodeResp.Status = common.NodeStatusIncomplete
		nodeResp.Type = ""
	}

	return nodeResp
}

// GetExecutionPolicy returns the execution policy for the current node by delegating to the
// configured executor with the node's mode. Returns nil if no executor is set.
func (n *taskExecutionNode) GetExecutionPolicy() *providers.ExecutionPolicy {
	if n.executor == nil {
		return nil
	}
	return n.executor.GetExecutionPolicy(n.mode)
}

// Rollback has the node's executor undo one change it reported.
func (n *taskExecutionNode) Rollback(ctx context.Context, rollbackCtx *providers.RollbackContext) error {
	rollbackExec, ok := n.executor.(providers.RollbackAwareExecutor)
	if !ok {
		return fmt.Errorf("executor %s cannot roll back its changes", n.executorName)
	}
	return rollbackExec.Rollback(ctx, rollbackCtx)
}

// GetExecutorName returns the executor name for the task execution node
// pausesOnRedirection reports whether a redirection pauses on this node instead of forwarding to onIncomplete. An
// extension step sends the browser to its service and is resumed by the return, so its redirection must reach
// the client. Other executors keep forwarding to onIncomplete as they did before extension redirects existed.
func (n *taskExecutionNode) pausesOnRedirection(nodeResp *common.NodeResponse) bool {
	if nodeResp.Type != common.NodeResponseTypeRedirection {
		return false
	}
	return n.executorName == executormeta.ExecutorNameExtension ||
		n.executorName == executormeta.ExecutorNameExtensionFederation
}

func (n *taskExecutionNode) GetExecutorName() string {
	return n.executorName
}

// SetExecutorName sets the executor name for the task execution node
func (n *taskExecutionNode) SetExecutorName(name string) {
	n.executorName = name
}

// GetExecutor returns the executor instance associated with the task execution node
func (n *taskExecutionNode) GetExecutor() providers.Executor {
	return n.executor
}

// SetExecutor sets the executor instance for the task execution node
func (n *taskExecutionNode) SetExecutor(executor providers.Executor) {
	n.executor = executor
	if executor != nil {
		n.executorName = executor.GetName()
	}
}

// GetOnSuccess returns the onSuccess node ID
func (n *taskExecutionNode) GetOnSuccess() string {
	return n.onSuccess
}

// SetOnSuccess sets the onSuccess node ID
func (n *taskExecutionNode) SetOnSuccess(nodeID string) {
	n.onSuccess = nodeID
}

// GetOnFailure returns the onFailure node ID
func (n *taskExecutionNode) GetOnFailure() string {
	return n.onFailure
}

// SetOnFailure sets the onFailure node ID
func (n *taskExecutionNode) SetOnFailure(nodeID string) {
	n.onFailure = nodeID
}

// GetOnIncomplete returns the onIncomplete node ID
func (n *taskExecutionNode) GetOnIncomplete() string {
	return n.onIncomplete
}

// SetOnIncomplete sets the onIncomplete node ID
func (n *taskExecutionNode) SetOnIncomplete(nodeID string) {
	n.onIncomplete = nodeID
}

// GetMode returns the mode for the executor that supports multi-step execution
func (n *taskExecutionNode) GetMode() string {
	return n.mode
}

// SetMode sets the mode for the executor that supports multi-step execution
func (n *taskExecutionNode) SetMode(mode string) {
	n.mode = mode
}

// GetInputs returns the inputs required for the task execution node
func (n *taskExecutionNode) GetInputs() []providers.Input {
	return n.inputs
}

// SetInputs sets the inputs required for the task execution node
func (n *taskExecutionNode) SetInputs(inputs []providers.Input) {
	n.inputs = inputs
}
