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
	sessionSvc      session.Service
	userMgtProvider providers.UserMgtProvider
}

var _ providers.Executor = (*sessionRevocationExecutor)(nil)

// newSessionRevocationExecutor creates an executor that terminates sessions matching a trusted plan.
func newSessionRevocationExecutor(factory core.FlowFactoryInterface,
	sessionSvc session.Service, userMgtProvider providers.UserMgtProvider) *sessionRevocationExecutor {
	base := factory.CreateExecutor(ExecutorNameSessionRevocation, providers.ExecutorTypeUtility,
		nil, nil, &providers.ExecutorMeta{
			SupportedFlowTypes: []providers.FlowType{
				providers.FlowTypeAdministration, providers.FlowTypeSystem, providers.FlowTypeSelf,
				providers.FlowTypeAdminInitiated},
		})
	return &sessionRevocationExecutor{Executor: base, sessionSvc: sessionSvc, userMgtProvider: userMgtProvider}
}

// Execute acts on every session dimension the trusted plan selects. A subject plan ends that subject's
// sessions outright; a client plan detaches only that client's participation, since a session
// routinely spans several clients. The client branch keys off the plan's target rather than its
// criteria, so it runs even when there is nothing to revoke, and applies to a client's deletion or a suspension only.
func (e *sessionRevocationExecutor) Execute(ctx *providers.NodeContext) (*providers.ExecutorResponse, error) {
	if e.sessionSvc == nil {
		return nil, fmt.Errorf("session service is not configured")
	}
	if revokesForFlowSubject(ctx.FlowType) {
		return e.revokeFlowSubject(ctx)
	}
	plan, err := decodeRevocationPlan(ctx.SharedRuntimeData)
	if err != nil {
		return nil, err
	}
	for _, criterion := range plan.Criteria {
		if criterion.Type != revocation.CriterionTypeSubject {
			continue
		}
		if err := e.sessionSvc.TerminateBySubject(ctx.Context, criterion.Value); err != nil {
			return nil, fmt.Errorf("failed to terminate sessions by subject: %w", err)
		}
	}
	var reason session.TerminationReason
	switch {
	case isClientDeletionPlan(plan):
		reason = session.TerminationReasonApplicationRemoved
	case isSuspensionPlan(plan):
		reason = session.TerminationReasonApplicationSuspended
	}
	if reason != "" {
		if err := e.sessionSvc.DetachApplication(ctx.Context, plan.TargetID, reason); err != nil {
			return nil, fmt.Errorf("failed to detach application from sessions: %w", err)
		}
	}
	return &providers.ExecutorResponse{Status: providers.ExecComplete}, nil
}

// revokeFlowSubject ends every session of the flow's own user and revokes the grants issued through them, and fails
// when the flow has no such user.
func (e *sessionRevocationExecutor) revokeFlowSubject(ctx *providers.NodeContext) (
	*providers.ExecutorResponse, error) {
	subject := flowRevocationSubject(ctx)
	if subject == "" {
		return &providers.ExecutorResponse{
			Status: providers.ExecFailure, Error: &errRevocationSubjectNotEstablished}, nil
	}
	if refusal, err := flowRevocationRefusal(ctx, e.userMgtProvider, subject); refusal != nil || err != nil {
		return refusal, err
	}
	if err := e.sessionSvc.RevokeBySubject(ctx.Context, subject, ""); err != nil {
		return nil, fmt.Errorf("failed to revoke sessions by subject: %w", err)
	}
	return &providers.ExecutorResponse{Status: providers.ExecComplete}, nil
}
