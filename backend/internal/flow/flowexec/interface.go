// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package flowexec

import (
	"context"

	"github.com/thunder-id/thunderid/internal/flow/common"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// FlowExecServiceInterface defines the interface for flow orchestration and acts as the
// entry point for flow execution.
type FlowExecServiceInterface interface {
	Execute(ctx context.Context, appID, executionID, flowType, handle string, verbose bool,
		action string, inputs map[string]string, challengeToken, flowSecret, attestationToken string,
		sessionData []SessionData) (*FlowStep, *tidcommon.ServiceError)
	ExecuteByID(ctx context.Context, flowID, executionID string, verbose bool,
		action string, inputs map[string]string, challengeToken string, sessionData []SessionData) (
		*FlowStep, *tidcommon.ServiceError)
	InitiateFlow(ctx context.Context, initContext *FlowInitContext) (string, *tidcommon.ServiceError)
	InitiateAndExecute(ctx context.Context, initContext *FlowInitContext) (*FlowStep, *tidcommon.ServiceError)
	ExecuteSystemFlow(ctx context.Context, sysCtx *common.SystemFlowContext) (*common.SystemFlowResult,
		*tidcommon.ServiceError)
	GetExecutionPosition(ctx context.Context, executionID string) (string, string, *tidcommon.ServiceError)
}

// HandoffRunnerInterface starts and ends the runs of a flow that recorded a handoff. Only the service that keeps the
// handoffs holds it.
type HandoffRunnerInterface interface {
	// ResumeHandoff stores a new run of the handoff's flow at its resume node and returns its execution ID and the
	// challenge token its first request must carry.
	ResumeHandoff(ctx context.Context, handoff *common.FlowHandoff) (string, string, *tidcommon.ServiceError)
	// ReplayHandoff runs the handoff's flow again from nodeID to its end, for the caller, and returns the data its
	// last step returned, or nil when the run did not start. A run that pauses returns the data of the step it paused
	// at with FES-1035.
	ReplayHandoff(ctx context.Context, handoff *common.FlowHandoff, nodeID string) (map[string]string,
		*tidcommon.ServiceError)
	// AbortExecution ends a paused execution.
	AbortExecution(ctx context.Context, executionID string) *tidcommon.ServiceError
}
