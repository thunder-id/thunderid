// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package federated

import (
	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

// awaitLinkEvent returns the event of the given type the flow execution published, and checks what every
// linking event carries: the connection, and never the identity's subject at that connection.
func (s *FederatedMappingSuite) awaitLinkEvent(
	eventType, executionID, federatedSub string) testutils.ObservabilityEvent {
	s.T().Helper()
	evt, err := s.events.Await(testutils.EventOfTypeWith(eventType, "execution_id", executionID))
	s.Require().NoError(err, "the flow should publish %s", eventType)
	s.Equal(s.idpID, evt.Str("connection_id"))
	s.NotContains(evt.Raw, federatedSub, "the subject at the connection is never recorded")
	return evt
}

// Every linking outcome reaches the observability sink. The scenarios run before any event is awaited,
// since the sink flushes on a timer and each wait would pay for a flush.
func (s *FederatedMappingSuite) TestLinkingOutcomesArePublished() {
	appID := s.passwordLinkingApp("federated-link-events")
	s.Require().NoError(s.events.Reset())

	verify := func(step *common.FlowStep, username string) *common.FlowStep {
		verification, err := common.CompleteFlow(step.ExecutionID, nil, common.LinkAccountAction, step.ChallengeToken)
		s.Require().NoError(err, "confirming the match should route to the verification step")
		result, err := common.CompleteFlow(verification.ExecutionID,
			map[string]string{"username": username, "password": candidatePassword}, common.VerifyPasswordAction,
			verification.ChallengeToken)
		s.Require().NoError(err, "the verification should be answered")
		return result
	}

	// A user verifies an account that is not a candidate, and then the candidate.
	email, candidateID := s.linkTarget()
	outsiderEmail, outsiderID := s.linkTarget()
	linked, config := s.matchingIdentity(email)
	linkedStep, err := s.authenticate(appID, config, linked)
	s.Require().NoError(err, "the matched identity should reach the linking prompt")
	retry := verify(linkedStep, outsiderEmail)
	s.requireLinkingPrompt(retry, email)
	s.Require().Equal("COMPLETE", verify(retry, email).FlowStatus, "the verified candidate should authenticate")

	// A user refuses the match.
	refusedEmail, _ := s.linkTarget()
	refused, config := s.matchingIdentity(refusedEmail)
	refusedStep, err := s.authenticate(appID, config, refused)
	s.Require().NoError(err, "the matched identity should reach the linking prompt")
	_, err = common.CompleteFlow(refusedStep.ExecutionID, nil, common.SeparateAccountAction, refusedStep.ChallengeToken)
	s.Require().NoError(err, "refusing the match should be answered")

	// An identity matching nobody is provisioned with its link.
	newcomer, config := s.matchingIdentity(s.nextSubject() + "@example.com")
	provisionedStep, err := s.authenticate(appID, config, newcomer)
	s.Require().NoError(err, "the unmatched identity should be answered")
	s.Require().Equal("COMPLETE", provisionedStep.FlowStatus, "expected a new user, got %+v", provisionedStep)
	claims, err := testutils.DecodeJWT(provisionedStep.Assertion)
	s.Require().NoError(err, "failed to decode the assertion")
	s.config.CreatedUserIDs = append(s.config.CreatedUserIDs, claims.Sub)

	failed := s.awaitLinkEvent("ACCOUNT_LINK_FAILED", linkedStep.ExecutionID, linked.Sub)
	s.Equal("failure", failed.Status)
	s.Equal(outsiderID, failed.Str("sub"))
	s.Equal(nonCandidateVerifiedCode, failed.Str("error"))
	s.EqualValues(1, failed.Data["candidate_count"])

	success := s.awaitLinkEvent("ACCOUNT_LINKED", linkedStep.ExecutionID, linked.Sub)
	s.Equal("success", success.Status)
	s.Equal(candidateID, success.Str("sub"))
	s.Equal("verified", success.Str("link_method"))
	s.EqualValues(1, success.Data["candidate_count"])

	rejected := s.awaitLinkEvent("ACCOUNT_LINK_REJECTED", refusedStep.ExecutionID, refused.Sub)
	s.Equal("success", rejected.Status)
	s.False(rejected.Has("sub"), "a refused match names no account")
	s.EqualValues(1, rejected.Data["candidate_count"])

	provisioned := s.awaitLinkEvent("ACCOUNT_LINKED", provisionedStep.ExecutionID, newcomer.Sub)
	s.Equal(claims.Sub, provisioned.Str("sub"))
	s.Equal("provisioned", provisioned.Str("link_method"))
	s.EqualValues(0, provisioned.Data["candidate_count"])
}
