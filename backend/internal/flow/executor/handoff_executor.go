// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"context"
	"fmt"
	"maps"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/system/utils"
)

// handoffRecorder keeps the handoffs flows record for a later run.
type handoffRecorder interface {
	RecordHandoff(ctx context.Context, handoff *common.FlowHandoff) *tidcommon.ServiceError
}

// handoffExecutor records where a later run of the flow starts, its onResume node, where a resend runs it again
// from, its onResend node, and what the steps after it can read, so someone else can continue the flow after this
// run ends. Placed after the invite and send steps, it is what makes the sent link work.
type handoffExecutor struct {
	providers.Executor
	handoffs handoffRecorder
	logger   *log.Logger
}

var _ providers.Executor = (*handoffExecutor)(nil)

// newHandoffExecutor creates a new instance of the handoff executor.
func newHandoffExecutor(flowFactory core.FlowFactoryInterface, handoffs handoffRecorder) *handoffExecutor {
	base := flowFactory.CreateExecutor(ExecutorNameHandoffExecutor, providers.ExecutorTypeUtility,
		[]providers.Input{}, []providers.Input{}, &providers.ExecutorMeta{
			SupportedFlowTypes: []providers.FlowType{providers.FlowTypeUserOnboarding, providers.FlowTypeInvitation},
		})
	return &handoffExecutor{
		Executor: base,
		handoffs: handoffs,
		logger:   log.GetLogger().With(log.String(log.LoggerKeyComponentName, "HandoffExecutor")),
	}
}

// Execute records the handoff under the ID the invite step before it used, or a new one. The run lets go of the ID
// afterwards, so going back to the invite step sends a new invitation.
func (e *handoffExecutor) Execute(ctx *providers.NodeContext) (*providers.ExecutorResponse, error) {
	execResp := &providers.ExecutorResponse{
		AdditionalData: make(map[string]string),
		RuntimeData:    make(map[string]string),
	}
	if ctx.ResumeNodeID == "" {
		return nil, fmt.Errorf("handoff node %s has no onResume node", ctx.CurrentNodeID)
	}
	if e.handoffs == nil {
		return nil, fmt.Errorf("handoff node %s runs where no handoff store is available", ctx.CurrentNodeID)
	}
	if ctx.FlowID == "" {
		return nil, fmt.Errorf("handoff node %s runs inside a called flow, which a later run cannot start in",
			ctx.CurrentNodeID)
	}

	id := ctx.SharedRuntimeData[common.RuntimeKeyHandoffID]
	if id == "" {
		var err error
		if id, err = utils.GenerateUUIDv7(); err != nil {
			return nil, fmt.Errorf("failed to generate a handoff ID: %w", err)
		}
	}
	shared := maps.Clone(ctx.SharedRuntimeData)
	if shared == nil {
		shared = make(map[string]string)
	}
	shared[common.RuntimeKeyHandoffID] = id
	handoff := &common.FlowHandoff{
		ID:                id,
		FlowID:            ctx.FlowID,
		ResumeNodeID:      ctx.ResumeNodeID,
		ResendNodeID:      ctx.ResendNodeID,
		AppID:             ctx.EntityID,
		UserInputs:        maps.Clone(ctx.UserInputs),
		RuntimeData:       maps.Clone(ctx.RuntimeData),
		SharedRuntimeData: shared,
		ExecutionID:       ctx.ExecutionID,
		FlowType:          ctx.FlowType,
	}
	if subject := security.GetSubject(ctx.Context); subject != "" {
		handoff.Caller = &common.HandoffCaller{Subject: subject, OUID: security.GetOUID(ctx.Context),
			Permissions: security.GetPermissions(ctx.Context)}
	}
	if svcErr := e.handoffs.RecordHandoff(ctx.Context, handoff); svcErr != nil {
		return nil, fmt.Errorf("failed to record the handoff: %s", svcErr.Code)
	}

	e.logger.Debug(ctx.Context, "Recorded a handoff", log.String(log.LoggerKeyExecutionID, ctx.ExecutionID),
		log.String("resumeNodeID", ctx.ResumeNodeID))
	execResp.SharedRuntimeData = map[string]string{common.RuntimeKeyHandoffID: ""}
	execResp.Status = providers.ExecComplete
	return execResp, nil
}
