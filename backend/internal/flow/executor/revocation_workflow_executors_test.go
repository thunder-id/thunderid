// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/flow/session"
	oauth2const "github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/revocation"
	"github.com/thunder-id/thunderid/internal/system/cache"
	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/security"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/actorprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/sessionmock"
	"github.com/thunder-id/thunderid/tests/mocks/oauth/oauth2/revocationmock"
)

type RevocationWorkflowExecutorsTestSuite struct {
	suite.Suite
	factory core.FlowFactoryInterface
	actors  *actorprovidermock.ActorProviderMock
	planner *preRevocationExecutor
}

func TestRevocationWorkflowExecutorsTestSuite(t *testing.T) {
	suite.Run(t, new(RevocationWorkflowExecutorsTestSuite))
}

func (s *RevocationWorkflowExecutorsTestSuite) SetupTest() {
	s.Require().NoError(config.InitializeServerRuntime(s.T().TempDir(), &config.Config{}))
	s.T().Cleanup(config.ResetServerRuntime)
	s.factory, _ = core.Initialize(cache.Initialize(config.GetServerRuntime().Config.Cache, "test-deployment"))
	s.actors = actorprovidermock.NewActorProviderMock(s.T())
	s.planner = newPreRevocationExecutor(s.factory, func(*providers.OAuthClient) time.Duration { return time.Hour },
		nil)
	s.planner.setActorProvider(s.actors)
}

// plan runs the planner in the given mode for the entity and returns what it shared.
func (s *RevocationWorkflowExecutorsTestSuite) plan(mode, entityID string) map[string]string {
	resp, err := s.planner.Execute(&providers.NodeContext{
		Context:      context.Background(),
		ExecutorMode: mode,
		UserInputs:   map[string]string{revocationInputEntity: entityID},
	})
	s.Require().NoError(err)
	s.Require().Equal(providers.ExecComplete, resp.Status)
	return resp.SharedRuntimeData
}

// The entity deletion flow revokes what was issued to the entity as a subject and ends its sessions.
func (s *RevocationWorkflowExecutorsTestSuite) TestEntityDeletionFlow() {
	shared := s.plan(ExecutorModeIdentityDeletion, "user-123")

	revoker := revocationmock.NewCriteriaRevokerInterfaceMock(s.T())
	revoker.EXPECT().RevokeCriteriaBatch(mock.Anything,
		mock.MatchedBy(func(batch []revocation.CriteriaRevocation) bool {
			return len(batch) == 1 && batch[0].Criterion.Type == revocation.CriterionTypeSubject &&
				batch[0].Criterion.Value == "user-123" && batch[0].Mode == revocation.ModeBeforeAction &&
				batch[0].Reason == revocation.ReasonIdentityDeleted
		})).Return(nil)
	criteriaResp, err := newCriteriaRevocationExecutor(s.factory, revoker).Execute(&providers.NodeContext{
		Context: context.Background(), SharedRuntimeData: shared,
	})
	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, criteriaResp.Status)

	sessions := sessionmock.NewServiceMock(s.T())
	sessions.EXPECT().TerminateBySubject(mock.Anything, "user-123", "").Return(nil)
	sessionResp, err := newSessionRevocationExecutor(s.factory, sessions).Execute(&providers.NodeContext{
		Context: context.Background(), SharedRuntimeData: shared,
	})
	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, sessionResp.Status)
}

// The inbound client deletion flow revokes what the client issued and detaches the entity from the
// sessions it took part in, leaving the sessions themselves to their subjects.
func (s *RevocationWorkflowExecutorsTestSuite) TestInboundClientDeletionFlow() {
	s.actors.EXPECT().GetOAuthClientByID(mock.Anything, "agent-1").
		Return(&providers.OAuthClient{ClientID: "client-1"}, nil)
	shared := s.plan(ExecutorModeClientRemoval, "agent-1")

	revoker := revocationmock.NewCriteriaRevokerInterfaceMock(s.T())
	revoker.EXPECT().RevokeCriteriaBatch(mock.Anything,
		mock.MatchedBy(func(batch []revocation.CriteriaRevocation) bool {
			return len(batch) == 1 && batch[0].Criterion.Type == revocation.CriterionTypeApplicationKey &&
				batch[0].Criterion.Value == "client-1" && batch[0].Reason == revocation.ReasonClientRemoved &&
				batch[0].TTL == time.Hour
		})).Return(nil)
	criteriaResp, err := newCriteriaRevocationExecutor(s.factory, revoker).Execute(&providers.NodeContext{
		Context: context.Background(), SharedRuntimeData: shared,
	})
	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, criteriaResp.Status)

	sessions := sessionmock.NewServiceMock(s.T())
	sessions.EXPECT().DetachApplication(mock.Anything, "agent-1",
		session.TerminationReasonApplicationRemoved).Return(nil)
	sessionResp, err := newSessionRevocationExecutor(s.factory, sessions).Execute(&providers.NodeContext{
		Context: context.Background(), SharedRuntimeData: shared,
	})
	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, sessionResp.Status)
}

// signedInContext is a request context whose caller is the subject, signed in through a grant of the token family.
func signedInContext(subject, tokenFamilyID string) context.Context {
	return security.WithSecurityContextTest(context.Background(), security.NewSecurityContextForTest(subject, "", "",
		nil, map[string]interface{}{oauth2const.ClaimTokenFamilyID: tokenFamilyID}))
}

// planIn runs the planner in the given mode for the entity, on the request context, and returns the plan it shared.
func (s *RevocationWorkflowExecutorsTestSuite) planIn(ctx context.Context, mode, entityID string) revocationPlan {
	resp, err := s.planner.Execute(&providers.NodeContext{
		Context:      ctx,
		ExecutorMode: mode,
		UserInputs:   map[string]string{revocationInputEntity: entityID},
	})
	s.Require().NoError(err)
	s.Require().Equal(providers.ExecComplete, resp.Status)
	plan, err := decodeRevocationPlan(resp.SharedRuntimeData)
	s.Require().NoError(err)
	return plan
}

// A subject that changes its own credential while signed in keeps the session it made the change from, so the plan
// names that grant's family and the session step passes it on; every other session still ends.
func (s *RevocationWorkflowExecutorsTestSuite) TestACredentialChangeByTheSubjectKeepsItsSession() {
	plan := s.planIn(signedInContext("user-123", "tfid-current"), ExecutorModeCredentialUpdate, "user-123")
	s.Equal("tfid-current", plan.KeepTokenFamily)
	encoded, err := encodeRevocationPlan(plan)
	s.Require().NoError(err)

	sessions := sessionmock.NewServiceMock(s.T())
	sessions.EXPECT().TerminateBySubject(mock.Anything, "user-123", "tfid-current").Return(nil).Once()
	resp, err := newSessionRevocationExecutor(s.factory, sessions).Execute(&providers.NodeContext{
		Context: context.Background(), SharedRuntimeData: map[string]string{common.RuntimeKeyRevocationPlan: encoded},
	})
	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
}

// Any other change keeps no session: a reset by an administrator, one with no caller, as a forgotten password's
// reset has, and the subject's own deletion.
func (s *RevocationWorkflowExecutorsTestSuite) TestOtherChangesKeepNoSession() {
	for _, tc := range []struct {
		name string
		ctx  context.Context
		mode string
	}{
		{"an administrator's reset", signedInContext("admin-1", "tfid-admin"), ExecutorModeCredentialUpdate},
		{"a reset with no caller", context.Background(), ExecutorModeCredentialUpdate},
		{"a caller without a grant", signedInContext("user-123", ""), ExecutorModeCredentialUpdate},
		{"the subject's own deletion", signedInContext("user-123", "tfid-current"), ExecutorModeIdentityDeletion},
	} {
		s.Run(tc.name, func() {
			s.Empty(s.planIn(tc.ctx, tc.mode, "user-123").KeepTokenFamily)
		})
	}
}

// A suspended application or agent ends the sessions it owns and is detached from every session it took part in. A
// suspended user has no client, so nothing is detached.
func (s *RevocationWorkflowExecutorsTestSuite) TestSuspensionDetachesTheSuspendedClient() {
	now := time.Now()
	for _, tc := range []struct {
		name     string
		subject  string
		clientID string
		detach   bool
	}{
		{"an agent", "agent-1", "client-1", true},
		{"a user", "user-1", "", false},
	} {
		s.Run(tc.name, func() {
			encoded, err := encodeRevocationPlan(buildSuspensionPlan(tc.subject, tc.clientID, time.Hour, now, 0))
			s.Require().NoError(err)
			sessions := sessionmock.NewServiceMock(s.T())
			sessions.EXPECT().TerminateBySubject(mock.Anything, tc.subject, "").Return(nil).Once()
			if tc.detach {
				sessions.EXPECT().DetachApplication(mock.Anything, tc.subject,
					session.TerminationReasonApplicationSuspended).Return(nil).Once()
			}

			resp, err := newSessionRevocationExecutor(s.factory, sessions).Execute(&providers.NodeContext{
				Context:           context.Background(),
				SharedRuntimeData: map[string]string{common.RuntimeKeyRevocationPlan: encoded},
			})

			s.Require().NoError(err)
			s.Equal(providers.ExecComplete, resp.Status)
		})
	}
}

// A failed detachment fails the step, so the suspension isn't placed with the client still in its sessions.
func (s *RevocationWorkflowExecutorsTestSuite) TestSuspensionDetachFailureFailsTheStep() {
	encoded, err := encodeRevocationPlan(buildSuspensionPlan("agent-1", "client-1", time.Hour, time.Now(), 0))
	s.Require().NoError(err)
	sessions := sessionmock.NewServiceMock(s.T())
	sessions.EXPECT().TerminateBySubject(mock.Anything, "agent-1", "").Return(nil).Once()
	sessions.EXPECT().DetachApplication(mock.Anything, "agent-1", session.TerminationReasonApplicationSuspended).
		Return(errors.New("db down")).Once()

	resp, err := newSessionRevocationExecutor(s.factory, sessions).Execute(&providers.NodeContext{
		Context: context.Background(), SharedRuntimeData: map[string]string{common.RuntimeKeyRevocationPlan: encoded},
	})

	s.Nil(resp)
	s.ErrorContains(err, "failed to detach application from sessions")
}

func (s *RevocationWorkflowExecutorsTestSuite) TestCriteriaRevocationFailure() {
	encoded, err := encodeRevocationPlan(revocationPlan{
		Criteria: []revocation.Criterion{{Type: revocation.CriterionTypeSubject, Value: "user-123"}},
		Mode:     revocation.ModeAll, Reason: revocation.ReasonUserDeleted,
	})
	s.Require().NoError(err)
	revoker := revocationmock.NewCriteriaRevokerInterfaceMock(s.T())
	revoker.EXPECT().RevokeCriteriaBatch(mock.Anything, mock.Anything).Return(&tidcommon.InternalServerError)

	resp, err := newCriteriaRevocationExecutor(s.factory, revoker).Execute(&providers.NodeContext{
		Context: context.Background(), SharedRuntimeData: map[string]string{common.RuntimeKeyRevocationPlan: encoded},
	})
	s.Nil(resp)
	s.ErrorContains(err, "failed to revoke tokens by criteria")
}

func (s *RevocationWorkflowExecutorsTestSuite) TestRejectsMissingTrustedPlan() {
	resp, err := newCriteriaRevocationExecutor(s.factory,
		revocationmock.NewCriteriaRevokerInterfaceMock(s.T())).Execute(&providers.NodeContext{
		Context: context.Background(), SharedRuntimeData: map[string]string{},
	})
	s.Nil(resp)
	s.ErrorContains(err, "trusted revocation plan is missing")
}

// The breadth the planner records must survive the hop to the node that writes the revocation.
// This pins the consumer half of that path: whatever mode and cutoff the plan carries is what reaches
// the revoker, so a future mode needs no further plumbing.
func (s *RevocationWorkflowExecutorsTestSuite) TestCriteriaRevocationUsesPlanMode() {
	cutoff := time.Date(2026, time.August, 6, 10, 0, 0, 0, time.UTC)
	encoded, err := encodeRevocationPlan(revocationPlan{
		Criteria: []revocation.Criterion{{Type: revocation.CriterionTypeSubject, Value: "user-123"}},
		Mode:     revocation.ModeBeforeAction,
		Cutoff:   cutoff,
		Reason:   revocation.ReasonRoleAssignmentRemoved,
	})
	s.Require().NoError(err)

	revoker := revocationmock.NewCriteriaRevokerInterfaceMock(s.T())
	revoker.EXPECT().RevokeCriteriaBatch(mock.Anything,
		mock.MatchedBy(func(batch []revocation.CriteriaRevocation) bool {
			return len(batch) == 1 && batch[0].Mode == revocation.ModeBeforeAction &&
				batch[0].Cutoff.Equal(cutoff) && batch[0].Reason == revocation.ReasonRoleAssignmentRemoved
		})).Return(nil)

	resp, err := newCriteriaRevocationExecutor(s.factory, revoker).Execute(&providers.NodeContext{
		Context:           context.Background(),
		SharedRuntimeData: map[string]string{common.RuntimeKeyRevocationPlan: encoded},
	})

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
}
