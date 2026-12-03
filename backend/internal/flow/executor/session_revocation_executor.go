// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"fmt"

	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/flow/session"
	"github.com/thunder-id/thunderid/internal/revocation"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// sessionRevocationExecutor terminates the SSO sessions of the subjects named in the trusted
// revocation plan.
type sessionRevocationExecutor struct {
	providers.Executor
	sessionSvc session.Service
}

var _ providers.Executor = (*sessionRevocationExecutor)(nil)

// newSessionRevocationExecutor creates an executor that terminates sessions matching a trusted plan.
func newSessionRevocationExecutor(factory core.FlowFactoryInterface,
	sessionSvc session.Service) *sessionRevocationExecutor {
	base := factory.CreateExecutor(ExecutorNameSessionRevocation, providers.ExecutorTypeUtility,
		nil, nil, &providers.ExecutorMeta{
			SupportedFlowTypes: []providers.FlowType{providers.FlowTypeAdministration, providers.FlowTypeSystem},
		})
	return &sessionRevocationExecutor{Executor: base, sessionSvc: sessionSvc}
}

// Execute acts on every session dimension the trusted plan selects. A subject plan ends that subject's sessions
// outright, but the one it keeps for a subject that made the change while signed in; a client plan detaches only
// that client's participation, since a session routinely spans several clients. The client branch keys off the
// plan's target rather than its criteria, so it runs even when there is nothing to revoke, and applies to a client's
// deletion or suspension only.
func (e *sessionRevocationExecutor) Execute(ctx *providers.NodeContext) (*providers.ExecutorResponse, error) {
	if e.sessionSvc == nil {
		return nil, fmt.Errorf("session service is not configured")
	}
	plan, err := decodeRevocationPlan(ctx.SharedRuntimeData)
	if err != nil {
		return nil, err
	}
	for _, criterion := range plan.Criteria {
		if criterion.Type != revocation.CriterionTypeSubject {
			continue
		}
		if err := e.sessionSvc.TerminateBySubject(ctx.Context, criterion.Value, plan.KeepTokenFamily); err != nil {
			return nil, fmt.Errorf("failed to terminate sessions by subject: %w", err)
		}
	}
	var reason session.TerminationReason
	switch {
	case isClientDeletionPlan(plan):
		reason = session.TerminationReasonApplicationRemoved
	case isClientSuspensionPlan(plan):
		reason = session.TerminationReasonApplicationSuspended
	}
	if reason != "" {
		if err := e.sessionSvc.DetachApplication(ctx.Context, plan.TargetID, reason); err != nil {
			return nil, fmt.Errorf("failed to detach application from sessions: %w", err)
		}
	}
	return &providers.ExecutorResponse{Status: providers.ExecComplete}, nil
}
