// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package flowhandoff

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	flowcommon "github.com/thunder-id/thunderid/internal/flow/common"
	flowconfig "github.com/thunder-id/thunderid/internal/flow/config"
	"github.com/thunder-id/thunderid/internal/system/cryptolib"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/crypto/cryptomock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/flowconfigmock"
	"github.com/thunder-id/thunderid/tests/mocks/sysauthzmock"
)

const (
	testOUID         = "ou-1"
	testInvitationID = "inv-1"
	testContact      = "alex@example.com"
	testToken        = "token"
	testExecutionID  = "exec-1"
	testFlowID       = "flow-1"
	// testOriginExecutionID is the administrator's run, which recorded the handoff.
	testOriginExecutionID = "exec-admin"
	sealedPrefix          = "sealed:"
	testInviteLink        = "https://gate/invite"
	// testValidity is how long an invitation flow's paused run lives by default.
	testValidity = 24 * time.Hour
	// testOtherInvitationID is an earlier invitation of the same contact.
	testOtherInvitationID = "inv-0"
	// The attribute names a user type gives the contact; the step's input types say the channel.
	testEmailAttribute  = "workEmail"
	testMobileAttribute = "mobileNumber"
)

type FlowHandoffServiceTestSuite struct {
	suite.Suite
	store  *handoffStoreInterfaceMock
	authz  *sysauthzmock.SystemAuthorizationServiceInterfaceMock
	runner *flowRunnerMock
	svc    *flowHandoffService
	now    time.Time
}

func TestFlowHandoffServiceTestSuite(t *testing.T) {
	suite.Run(t, new(FlowHandoffServiceTestSuite))
}

func (s *FlowHandoffServiceTestSuite) SetupTest() {
	s.store = newHandoffStoreInterfaceMock(s.T())
	s.authz = sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(s.T())
	s.runner = newFlowRunnerMock(s.T())
	// The runtime key is stood in for by a prefix, so a test can read what the service seals.
	crypto := cryptomock.NewRuntimeCryptoProviderMock(s.T())
	crypto.EXPECT().Encrypt(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ *providers.KeyRef, _ string, _ map[string]interface{},
			content []byte) ([]byte, *providers.CryptoDetails, error) {
			return []byte(sealedPrefix + string(content)), nil, nil
		}).Maybe()
	crypto.EXPECT().Decrypt(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ *providers.KeyRef, _ string, _ map[string]interface{},
			content []byte) ([]byte, error) {
			return []byte(strings.TrimPrefix(string(content), sealedPrefix)), nil
		}).Maybe()
	s.svc = newFlowHandoffService(s.store, s.authz, nil, crypto)
	s.svc.runner = s.runner
	s.now = time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	s.svc.now = func() time.Time { return s.now }
}

func (s *FlowHandoffServiceTestSuite) handoff() *flowcommon.FlowHandoff {
	return &flowcommon.FlowHandoff{ID: testInvitationID, FlowID: testFlowID, ResumeNodeID: "verify",
		ResendNodeID: "send", UserInputs: map[string]string{"email": testContact},
		RuntimeData: map[string]string{flowcommon.RuntimeKeyInviteLink: testInviteLink}}
}

// recorded is the handoff as the administrator's run records it.
func (s *FlowHandoffServiceTestSuite) recorded() *flowcommon.FlowHandoff {
	handoff := s.handoff()
	handoff.ExecutionID = testOriginExecutionID
	handoff.FlowType = providers.FlowTypeInvitation
	return handoff
}

func (s *FlowHandoffServiceTestSuite) sealedHandoff() string {
	data, err := json.Marshal(s.handoff())
	s.Require().NoError(err)
	return sealedPrefix + string(data)
}

// draft is a handoff recorded with no invite step before it.
func (s *FlowHandoffServiceTestSuite) draft() *HandoffRecord {
	return &HandoffRecord{ID: testInvitationID, Status: statusDraft, Revision: 1, Handoff: s.sealedHandoff(),
		SentAt: s.now.Add(-time.Minute), ExpiresAt: s.now.Add(time.Hour)}
}

// written is the draft an invite step wrote, before its handoff step records the handoff.
func (s *FlowHandoffServiceTestSuite) written() *HandoffRecord {
	return &HandoffRecord{
		ID: testInvitationID, OUID: testOUID, ContactAttribute: testEmailAttribute, ContactValue: testContact,
		FlowType: providers.FlowTypeInvitation, Status: statusDraft, Revision: 1,
		TokenHash: cryptolib.HashToken(testToken),
		SentAt:    s.now.Add(-time.Minute), ExpiresAt: s.now.Add(time.Hour),
	}
}

func (s *FlowHandoffServiceTestSuite) pending() *HandoffRecord {
	return &HandoffRecord{
		ID: testInvitationID, OUID: testOUID, ContactAttribute: testEmailAttribute, ContactValue: testContact,
		FlowType: providers.FlowTypeInvitation, Status: StatusPending, Revision: 2,
		TokenHash: cryptolib.HashToken(testToken),
		Handoff:   s.sealedHandoff(),
		SentAt:    s.now.Add(-time.Hour), ExpiresAt: s.now.Add(time.Hour),
	}
}

func (s *FlowHandoffServiceTestSuite) issueRequest() IssueRequest {
	return IssueRequest{OUID: testOUID, ContactAttribute: testEmailAttribute, ContactValue: "  Alex@Example.com ",
		Channel: ChannelEmail, InitiatorType: "user", InitiatorID: "admin", FlowID: testFlowID,
		FlowType: providers.FlowTypeInvitation}
}

func (s *FlowHandoffServiceTestSuite) allow(action security.Action, allowed bool) {
	s.authz.EXPECT().IsActionAllowed(mock.Anything, action,
		&sysauthz.ActionContext{ResourceType: security.ResourceTypeUser, OUID: testOUID}).
		Return(allowed, nil).Once()
}

func (s *FlowHandoffServiceTestSuite) TestRecordHandoff_SendsTheDraftItsInviteStepWrote() {
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.written(), nil).Once()
	var sent *HandoffRecord
	s.store.EXPECT().WriteDraft(mock.Anything, mock.Anything).
		Run(func(_ context.Context, inv *HandoffRecord) { sent = inv }).Return(true, nil).Once()

	svcErr := s.svc.RecordHandoff(context.Background(), s.recorded())

	s.Require().Nil(svcErr)
	s.Equal(StatusPending, sent.Status, "the link works from now on")
	s.Equal(s.sealedHandoff(), sent.Handoff, "the handoff is stored encrypted")
	s.Equal(cryptolib.HashToken(testToken), sent.TokenHash, "the link the invite step sent is kept")
	s.Equal(testOriginExecutionID, sent.OriginExecutionID, "the run that sent it is kept for tracing")
	s.Equal(s.now, sent.SentAt)
	s.Equal(s.now.Add(testValidity), sent.ExpiresAt)
	s.Equal(s.now.Add(testValidity+defaultRetention), sent.ExpiryTime)
}

func (s *FlowHandoffServiceTestSuite) TestRecordHandoff_UsesTheConfiguredLifetimes() {
	s.useFlowSection(flowconfig.FlowSectionConfig{
		UserOnboardingFlow: flowconfig.FlowTypeConfig{ExpirySeconds: 600},
		Invitation:         flowconfig.InvitationConfig{RetentionSeconds: 60}})
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.written(), nil).Once()
	var sent *HandoffRecord
	s.store.EXPECT().WriteDraft(mock.Anything, mock.Anything).
		Run(func(_ context.Context, inv *HandoffRecord) { sent = inv }).Return(true, nil).Once()

	s.Require().Nil(s.svc.RecordHandoff(context.Background(), s.recorded()))

	s.Equal(s.now.Add(10*time.Minute), sent.ExpiresAt, "an invitation flow uses the user onboarding expiry")
	s.Equal(s.now.Add(11*time.Minute), sent.ExpiryTime)
}

func (s *FlowHandoffServiceTestSuite) TestRecordHandoff_LivesAsLongAsARunOfItsFlowType() {
	s.useFlowSection(flowconfig.FlowSectionConfig{
		UserOnboardingFlow: flowconfig.FlowTypeConfig{ExpirySeconds: 600},
		AdminInitiatedFlow: flowconfig.FlowTypeConfig{ExpirySeconds: 120}})
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.written(), nil).Once()
	var sent *HandoffRecord
	s.store.EXPECT().WriteDraft(mock.Anything, mock.Anything).
		Run(func(_ context.Context, inv *HandoffRecord) { sent = inv }).Return(true, nil).Once()
	handoff := s.recorded()
	handoff.FlowType = providers.FlowTypeAdminInitiated

	s.Require().Nil(s.svc.RecordHandoff(context.Background(), handoff))

	s.Equal(s.now.Add(2*time.Minute), sent.ExpiresAt)
}

// useFlowSection serves cfg as the flow section of the server configuration.
func (s *FlowHandoffServiceTestSuite) useFlowSection(cfg flowconfig.FlowSectionConfig) {
	reader := flowconfigmock.NewServerConfigReaderMock(s.T())
	reader.EXPECT().GetMergedConfig(mock.Anything, mock.Anything).Return(cfg, nil)
	s.svc.serverConfig = reader
}

func (s *FlowHandoffServiceTestSuite) TestRecordHandoff_WithNoInviteStepRecordsADraft() {
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(nil, errHandoffNotFound).Once()
	var stored *HandoffRecord
	s.store.EXPECT().CreateHandoff(mock.Anything, mock.Anything).
		Run(func(_ context.Context, inv *HandoffRecord) { stored = inv }).Return(nil).Once()

	svcErr := s.svc.RecordHandoff(context.Background(), s.recorded())

	s.Require().Nil(svcErr)
	s.Equal(statusDraft, stored.Status)
	s.Equal(s.sealedHandoff(), stored.Handoff)
	s.Equal(testOriginExecutionID, stored.OriginExecutionID)
	s.Equal(testFlowID, stored.FlowID)
	s.Equal(s.now.Add(testValidity), stored.ExpiryTime, "a draft no flow sends is purged")
}

func (s *FlowHandoffServiceTestSuite) TestRecordHandoff_ADraftWithNoLinkTakesTheNewHandoff() {
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.draft(), nil).Once()
	s.store.EXPECT().WriteDraft(mock.Anything, mock.MatchedBy(func(inv *HandoffRecord) bool {
		return inv.Status == statusDraft && inv.Handoff == s.sealedHandoff()
	})).Return(true, nil).Once()

	s.Nil(s.svc.RecordHandoff(context.Background(), s.handoff()))
}

func (s *FlowHandoffServiceTestSuite) TestRecordHandoff_ASentInvitationKeepsItsHandoff() {
	for _, status := range []Status{StatusPending, StatusRevoked} {
		s.Run(string(status), func() {
			s.SetupTest()
			inv := s.pending()
			inv.Status = status
			s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(inv, nil).Once()

			s.Nil(s.svc.RecordHandoff(context.Background(), s.handoff()), "a resend runs through the step")
		})
	}
}

func (s *FlowHandoffServiceTestSuite) TestRecordHandoff_Failures() {
	for _, tc := range []struct {
		name    string
		handoff *flowcommon.FlowHandoff
		prepare func()
		code    string
	}{
		{name: "no handoff ID", handoff: &flowcommon.FlowHandoff{}, code: tidcommon.InternalServerError.Code},
		{name: "a read failure", handoff: s.handoff(), code: tidcommon.InternalServerError.Code, prepare: func() {
			s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(nil, errors.New("down")).Once()
		}},
		{name: "a create failure", handoff: s.handoff(), code: tidcommon.InternalServerError.Code, prepare: func() {
			s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(nil, errHandoffNotFound).Once()
			s.store.EXPECT().CreateHandoff(mock.Anything, mock.Anything).Return(errors.New("down")).Once()
		}},
		{name: "a write failure", handoff: s.handoff(), code: tidcommon.InternalServerError.Code, prepare: func() {
			s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.written(), nil).Once()
			s.store.EXPECT().WriteDraft(mock.Anything, mock.Anything).Return(false, errors.New("down")).Once()
		}},
		{name: "sent meanwhile", handoff: s.handoff(), code: ErrorInvitationClosed.Code, prepare: func() {
			s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.written(), nil).Once()
			s.store.EXPECT().WriteDraft(mock.Anything, mock.Anything).Return(false, nil).Once()
		}},
	} {
		s.Run(tc.name, func() {
			s.SetupTest()
			if tc.prepare != nil {
				tc.prepare()
			}

			svcErr := s.svc.RecordHandoff(context.Background(), tc.handoff)

			s.Require().NotNil(svcErr)
			s.Equal(tc.code, svcErr.Code)
		})
	}
}

// expectNewDraft expects the invite step's first write and returns where it is captured.
func (s *FlowHandoffServiceTestSuite) expectNewDraft() **HandoffRecord {
	var written *HandoffRecord
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(nil, errHandoffNotFound).Once()
	s.store.EXPECT().CreateHandoff(mock.Anything, mock.Anything).
		Run(func(_ context.Context, inv *HandoffRecord) { written = inv }).Return(nil).Once()
	return &written
}

func (s *FlowHandoffServiceTestSuite) TestIssueLink_WritesADraft() {
	written := s.expectNewDraft()
	s.store.EXPECT().
		GetPendingHandoff(mock.Anything, testOUID, contactKey(testEmailAttribute, testContact), testFlowID).
		Return(nil, errHandoffNotFound).Once()

	token, svcErr := s.svc.IssueLink(context.Background(), testInvitationID, s.issueRequest())

	s.Require().Nil(svcErr)
	draft := *written
	s.Equal(statusDraft, draft.Status, "the link works once the handoff step records the handoff")
	s.Equal(testFlowID, draft.FlowID, "a contact has one pending invitation into a unit per flow")
	s.Equal(testContact, draft.ContactValue, "the contact is stored normalized")
	s.Equal(ChannelEmail, draft.Channel)
	s.Equal(providers.FlowTypeInvitation, draft.FlowType)
	s.Equal("user", draft.InitiatorType)
	s.Equal("admin", draft.InitiatorID)
	s.Empty(draft.Handoff)
	s.True(cryptolib.ValidateTokenHash(token, draft.TokenHash))
	s.Equal(s.now.Add(testValidity), draft.ExpiryTime, "a draft no flow sends is purged")
}

func (s *FlowHandoffServiceTestSuite) TestIssueLink_OnlyThePendingInvitationOfTheSameFlowRefuses() {
	written := s.expectNewDraft()
	req := s.issueRequest()
	req.FlowID = "flow-2"
	s.store.EXPECT().
		GetPendingHandoff(mock.Anything, testOUID, contactKey(testEmailAttribute, testContact), "flow-2").
		Return(nil, errHandoffNotFound).Once()

	_, svcErr := s.svc.IssueLink(context.Background(), testInvitationID, req)

	s.Require().Nil(svcErr, "a pending invitation from another flow does not count")
	s.Equal("flow-2", (*written).FlowID)
}

func (s *FlowHandoffServiceTestSuite) TestIssueLink_WritesTheDraftAgain() {
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.written(), nil).Once()
	s.store.EXPECT().GetPendingHandoff(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil, errHandoffNotFound).Once()
	var draft *HandoffRecord
	s.store.EXPECT().WriteDraft(mock.Anything, mock.Anything).
		Run(func(_ context.Context, inv *HandoffRecord) { draft = inv }).Return(true, nil).Once()
	req := s.issueRequest()
	req.UserType = "employee"

	token, svcErr := s.svc.IssueLink(context.Background(), testInvitationID, req)

	s.Require().Nil(svcErr, "a run sent back to its invite step before the handoff writes the draft again")
	s.NotEqual(testToken, token, "a new link")
	s.Equal(statusDraft, draft.Status)
	s.Equal("employee", draft.UserType)
}

func (s *FlowHandoffServiceTestSuite) TestIssueLink_ALinkWithNoContact() {
	written := s.expectNewDraft()

	_, svcErr := s.svc.IssueLink(context.Background(), testInvitationID,
		IssueRequest{OUID: testOUID, ContactValue: " "})

	s.Require().Nil(svcErr)
	s.Empty((*written).ContactValue)
	s.Empty((*written).Channel)
}

func (s *FlowHandoffServiceTestSuite) TestIssueLink_KeepsTheChannelTheStepNamed() {
	written := s.expectNewDraft()
	s.store.EXPECT().GetPendingHandoff(mock.Anything, testOUID,
		contactKey(testMobileAttribute, "+94771234567"), "").Return(nil, errHandoffNotFound).Once()

	_, svcErr := s.svc.IssueLink(context.Background(), testInvitationID, IssueRequest{OUID: testOUID,
		ContactAttribute: testMobileAttribute, ContactValue: "+94771234567", Channel: ChannelSMS})

	s.Require().Nil(svcErr)
	s.Equal(ChannelSMS, (*written).Channel)
}

func (s *FlowHandoffServiceTestSuite) TestIssueLink_RefusesAContactWithAPendingInvitation() {
	other := s.pending()
	other.ID = testOtherInvitationID
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(nil, errHandoffNotFound).Once()
	s.store.EXPECT().
		GetPendingHandoff(mock.Anything, testOUID, contactKey(testEmailAttribute, testContact), testFlowID).
		Return(other, nil).Once()

	_, svcErr := s.svc.IssueLink(context.Background(), testInvitationID, s.issueRequest())

	s.Equal(ErrorInvitationAlreadyPending.Code, svcErr.Code)
}

func (s *FlowHandoffServiceTestSuite) TestIssueLink_ClosesAnExpiredInvitationOfTheContactFirst() {
	expired := s.pending()
	expired.ID = testOtherInvitationID
	expired.ExpiresAt = s.now.Add(-time.Minute)
	expired.ResumedExecutionID = "exec-old"
	s.expectNewDraft()
	s.store.EXPECT().
		GetPendingHandoff(mock.Anything, testOUID, contactKey(testEmailAttribute, testContact), testFlowID).
		Return(expired, nil).Once()
	s.store.EXPECT().UpdateHandoff(mock.Anything, mock.MatchedBy(func(inv *HandoffRecord) bool {
		return inv.ID == testOtherInvitationID && inv.Status == StatusExpired
	}), int64(2)).Return(true, nil).Once()
	s.runner.EXPECT().AbortExecution(mock.Anything, "exec-old").Return(nil).Once()

	_, svcErr := s.svc.IssueLink(context.Background(), testInvitationID, s.issueRequest())

	s.Nil(svcErr)
}

func (s *FlowHandoffServiceTestSuite) TestIssueLink_FailsWhenTheLapsedInvitationCannotBeClosed() {
	expired := s.pending()
	expired.ExpiresAt = s.now.Add(-time.Minute)
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(nil, errHandoffNotFound).Once()
	s.store.EXPECT().
		GetPendingHandoff(mock.Anything, testOUID, contactKey(testEmailAttribute, testContact), testFlowID).
		Return(expired, nil).Once()
	s.store.EXPECT().UpdateHandoff(mock.Anything, s.closedAs(StatusExpired, ""), int64(2)).
		Return(false, errors.New("down")).Once()

	_, svcErr := s.svc.IssueLink(context.Background(), testInvitationID, s.issueRequest())

	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (s *FlowHandoffServiceTestSuite) TestIssueLink_RefusesATooLongContact() {
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(nil, errHandoffNotFound).Once()

	_, svcErr := s.svc.IssueLink(context.Background(), testInvitationID, IssueRequest{OUID: testOUID,
		ContactAttribute: testEmailAttribute, ContactValue: strings.Repeat("a", maxContactLength) + "@example.com"})

	s.Equal(ErrorInvalidContact.Code, svcErr.Code)
}

func (s *FlowHandoffServiceTestSuite) TestIssueLink_ADraftSentMeanwhileIsClosed() {
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.written(), nil).Once()
	s.store.EXPECT().GetPendingHandoff(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil, errHandoffNotFound).Once()
	s.store.EXPECT().WriteDraft(mock.Anything, mock.Anything).Return(false, nil).Once()

	_, svcErr := s.svc.IssueLink(context.Background(), testInvitationID, s.issueRequest())

	s.Equal(ErrorInvitationClosed.Code, svcErr.Code)
}

func (s *FlowHandoffServiceTestSuite) TestIssueLink_RefusesASentInvitation() {
	for _, status := range []Status{StatusPending, StatusRevoked} {
		s.Run(string(status), func() {
			s.SetupTest()
			inv := s.pending()
			inv.Status = status
			s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(inv, nil).Once()

			_, svcErr := s.svc.IssueLink(context.Background(), testInvitationID, s.issueRequest())

			s.Equal(ErrorInvitationClosed.Code, svcErr.Code)
		})
	}
}

func (s *FlowHandoffServiceTestSuite) TestIssueLink_Failures() {
	_, svcErr := s.svc.IssueLink(context.Background(), "", s.issueRequest())
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code, "no ID")

	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(nil, errors.New("down")).Once()
	_, svcErr = s.svc.IssueLink(context.Background(), testInvitationID, s.issueRequest())
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code, "a read failure")

	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(nil, errHandoffNotFound).Once()
	s.store.EXPECT().GetPendingHandoff(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil, errHandoffNotFound).Once()
	s.store.EXPECT().CreateHandoff(mock.Anything, mock.Anything).Return(errors.New("down")).Once()
	_, svcErr = s.svc.IssueLink(context.Background(), testInvitationID, s.issueRequest())
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code, "a write failure")
}

func (s *FlowHandoffServiceTestSuite) TestVerifyLinkToken() {
	expired := s.pending()
	expired.ExpiresAt = s.now
	revoked := s.pending()
	revoked.Status = StatusRevoked
	cases := []struct {
		name  string
		inv   *HandoffRecord
		err   error
		token string
		code  string
	}{
		{name: "matching token", inv: s.pending(), token: testToken},
		{name: "wrong token", inv: s.pending(), token: "other", code: ErrorInvitationNotUsable.Code},
		{name: "empty token", inv: s.pending(), code: ErrorInvitationNotUsable.Code},
		{name: "a draft", inv: s.draft(), token: testToken, code: ErrorInvitationNotUsable.Code},
		{name: "expired", inv: expired, token: testToken, code: ErrorInvitationNotUsable.Code},
		{name: "revoked", inv: revoked, token: testToken, code: ErrorInvitationNotUsable.Code},
		{name: "unknown", err: errHandoffNotFound, token: testToken, code: ErrorInvitationNotUsable.Code},
		{name: "store down", err: errors.New("down"), token: testToken, code: tidcommon.InternalServerError.Code},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(tc.inv, tc.err).Once()

			svcErr := s.svc.VerifyLinkToken(context.Background(), testInvitationID, tc.token)

			if tc.code == "" {
				s.Nil(svcErr)
				return
			}
			s.Require().NotNil(svcErr)
			s.Equal(tc.code, svcErr.Code)
		})
	}
}

func (s *FlowHandoffServiceTestSuite) TestResume_StartsTheInviteeRunFromTheHandoff() {
	opened := s.pending()
	opened.ResumedExecutionID = "exec-old"
	opened.OriginExecutionID = testOriginExecutionID
	started := s.handoff()
	started.ExecutionID = testOriginExecutionID
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(opened, nil).Once()
	s.runner.EXPECT().ResumeHandoff(mock.Anything, started).
		Return(testExecutionID, "ct-1", nil).Once()
	s.store.EXPECT().UpdateHandoff(mock.Anything, mock.MatchedBy(func(inv *HandoffRecord) bool {
		return inv.ResumedExecutionID == testExecutionID && inv.Status == StatusPending
	}), int64(2)).Return(true, nil).Once()
	s.runner.EXPECT().AbortExecution(mock.Anything, "exec-old").Return(nil).Once()

	resp, svcErr := s.svc.Resume(context.Background(), testInvitationID, testToken)

	s.Require().Nil(svcErr)
	s.Equal(testExecutionID, resp.ExecutionID)
	s.Equal("ct-1", resp.ChallengeToken)
}

func (s *FlowHandoffServiceTestSuite) TestResume_RefusesAWrongToken() {
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.pending(), nil).Once()

	_, svcErr := s.svc.Resume(context.Background(), testInvitationID, "other")

	s.Equal(ErrorInvitationNotUsable.Code, svcErr.Code)
}

func (s *FlowHandoffServiceTestSuite) TestResume_AFlowThatCannotResumeIsNotUsable() {
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.pending(), nil).Once()
	s.runner.EXPECT().ResumeHandoff(mock.Anything, mock.Anything).
		Return("", "", &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "FES-1034"}).Once()

	_, svcErr := s.svc.Resume(context.Background(), testInvitationID, testToken)

	s.Equal(ErrorInvitationNotUsable.Code, svcErr.Code)
}

func (s *FlowHandoffServiceTestSuite) TestResume_ClosedMeanwhileEndsTheNewRun() {
	revoked := s.pending()
	revoked.Status = StatusRevoked
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.pending(), nil).Once()
	s.runner.EXPECT().ResumeHandoff(mock.Anything, mock.Anything).Return(testExecutionID, "ct-1", nil).Once()
	s.store.EXPECT().UpdateHandoff(mock.Anything, mock.Anything, int64(2)).Return(false, nil).Once()
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(revoked, nil).Once()
	s.runner.EXPECT().AbortExecution(mock.Anything, testExecutionID).Return(nil).Once()

	_, svcErr := s.svc.Resume(context.Background(), testInvitationID, testToken)

	s.Equal(ErrorInvitationNotUsable.Code, svcErr.Code)
}

func (s *FlowHandoffServiceTestSuite) TestResume_ResentMeanwhileRecordsTheRun() {
	resent := s.pending()
	resent.Revision = 3
	resent.ResendCount = 1
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.pending(), nil).Once()
	s.runner.EXPECT().ResumeHandoff(mock.Anything, mock.Anything).Return(testExecutionID, "ct-1", nil).Once()
	s.store.EXPECT().UpdateHandoff(mock.Anything, mock.Anything, int64(2)).Return(false, nil).Once()
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(resent, nil).Once()
	s.store.EXPECT().UpdateHandoff(mock.Anything, mock.MatchedBy(func(inv *HandoffRecord) bool {
		return inv.ResumedExecutionID == testExecutionID && inv.ResendCount == 1
	}), int64(3)).Return(true, nil).Once()

	resp, svcErr := s.svc.Resume(context.Background(), testInvitationID, testToken)

	s.Require().Nil(svcErr, "a resend landing meanwhile does not refuse the invitee")
	s.Equal(testExecutionID, resp.ExecutionID)
}

func (s *FlowHandoffServiceTestSuite) TestResume_ChangedTwiceEndsTheNewRun() {
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.pending(), nil).Twice()
	s.runner.EXPECT().ResumeHandoff(mock.Anything, mock.Anything).Return(testExecutionID, "ct-1", nil).Once()
	s.store.EXPECT().UpdateHandoff(mock.Anything, mock.Anything, int64(2)).Return(false, nil).Twice()
	s.runner.EXPECT().AbortExecution(mock.Anything, testExecutionID).Return(nil).Once()

	_, svcErr := s.svc.Resume(context.Background(), testInvitationID, testToken)

	s.Equal(ErrorInvitationNotUsable.Code, svcErr.Code)
}

func (s *FlowHandoffServiceTestSuite) TestResume_WithoutTheFlowEngineIsNotUsable() {
	s.svc.runner = nil
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.pending(), nil).Once()

	_, svcErr := s.svc.Resume(context.Background(), testInvitationID, testToken)

	s.Equal(ErrorInvitationNotUsable.Code, svcErr.Code)
}

func (s *FlowHandoffServiceTestSuite) TestComplete_ClosesAPendingInvitation() {
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.pending(), nil).Once()
	s.store.EXPECT().UpdateHandoff(mock.Anything, s.closedAs(StatusAccepted, "user-1"), int64(2)).
		Return(true, nil).Once()

	s.Nil(s.svc.Complete(context.Background(), testInvitationID, "user-1"))
}

func (s *FlowHandoffServiceTestSuite) TestComplete_ClosesAnInvitationThatExpiredDuringTheRun() {
	expired := s.pending()
	expired.ExpiresAt = s.now.Add(-time.Minute)
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(expired, nil).Once()
	s.store.EXPECT().UpdateHandoff(mock.Anything, s.closedAs(StatusAccepted, "user-1"), int64(2)).
		Return(true, nil).Once()

	s.Nil(s.svc.Complete(context.Background(), testInvitationID, "user-1"),
		"validity is checked when the run starts")
}

func (s *FlowHandoffServiceTestSuite) TestComplete_AcceptsAnInvitationResentSince() {
	resent := s.pending()
	resent.Revision = 3
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.pending(), nil).Once()
	s.store.EXPECT().UpdateHandoff(mock.Anything, mock.Anything, int64(2)).Return(false, nil).Once()
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(resent, nil).Once()
	s.store.EXPECT().UpdateHandoff(mock.Anything, mock.Anything, int64(3)).Return(true, nil).Once()

	s.Nil(s.svc.Complete(context.Background(), testInvitationID, "user-1"),
		"the invitee who started before a resend can finish")
}

func (s *FlowHandoffServiceTestSuite) TestDecline_RefusesAClosedInvitation() {
	revoked := s.pending()
	revoked.Status = StatusRevoked
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(revoked, nil).Once()

	svcErr := s.svc.Decline(context.Background(), testInvitationID)

	s.Equal(ErrorInvitationNotUsable.Code, svcErr.Code)
}

// expectRenewal expects the resend to restart the invitation's validity.
func (s *FlowHandoffServiceTestSuite) expectRenewal() {
	renewed := s.pending()
	renewed.Revision = 3
	renewed.ResendCount = 1
	renewed.SentAt = s.now
	s.store.EXPECT().UpdateHandoff(mock.Anything, mock.MatchedBy(func(inv *HandoffRecord) bool {
		return inv.ResendCount == 1 && inv.SentAt.Equal(s.now) && inv.ExpiresAt.Equal(s.now.Add(testValidity)) &&
			inv.TokenHash == cryptolib.HashToken(testToken)
	}), int64(2)).Return(true, nil).Once()
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(renewed, nil).Once()
}

func (s *FlowHandoffServiceTestSuite) TestResend_ReplaysFromTheResendNodeAndRenews() {
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.pending(), nil).Once()
	s.allow(security.ActionCreateUser, true)
	s.runner.EXPECT().ReplayHandoff(mock.Anything, s.handoff(), "send").
		Return(map[string]string{flowcommon.DataEmailSent: "true"}, nil).Once()
	s.expectRenewal()

	resp, svcErr := s.svc.Resend(context.Background(), testInvitationID)

	s.Require().Nil(svcErr)
	s.Equal(1, resp.Invitation.ResendCount)
	s.Empty(resp.InviteLink, "a delivered link is not returned")
}

func (s *FlowHandoffServiceTestSuite) TestResend_AnUndeliveredLinkIsReturned() {
	for name, data := range map[string]map[string]string{
		"the email failed":       {flowcommon.DataEmailSent: "false", flowcommon.DataInviteLink: testInviteLink},
		"the flow sends nothing": {flowcommon.DataInviteLink: testInviteLink},
		"a step refused":         {flowcommon.DataSMSSent: "false", flowcommon.DataInviteLink: testInviteLink},
	} {
		s.Run(name, func() {
			s.SetupTest()
			s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.pending(), nil).Once()
			s.allow(security.ActionCreateUser, true)
			s.runner.EXPECT().ReplayHandoff(mock.Anything, s.handoff(), "send").Return(data,
				&tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "FET-1147"}).Once()
			s.expectRenewal()

			resp, svcErr := s.svc.Resend(context.Background(), testInvitationID)

			s.Require().Nil(svcErr, "the replay ended, so the invitation is renewed")
			s.Equal(testInviteLink, resp.InviteLink, "the link the replay returned")
		})
	}
}

func (s *FlowHandoffServiceTestSuite) TestResend_AReplayThatReturnsNoLinkNeverGetsTheOneSentBefore() {
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.pending(), nil).Once()
	s.allow(security.ActionCreateUser, true)
	s.runner.EXPECT().ReplayHandoff(mock.Anything, s.handoff(), "send").
		Return(map[string]string{flowcommon.DataEmailSent: "false"}, nil).Once()
	s.expectRenewal()

	resp, svcErr := s.svc.Resend(context.Background(), testInvitationID)

	s.Require().Nil(svcErr)
	s.Empty(resp.InviteLink, "the replay may have replaced it")
}

func (s *FlowHandoffServiceTestSuite) TestResend_ReturnsTheNewLinkTheReplayMadeAndKeepsItsToken() {
	newLink := "https://localhost:8090/gate/invite?invitationId=inv-1&inviteToken=fresh"
	reissued := s.pending()
	reissued.Revision = 3
	reissued.TokenHash = cryptolib.HashToken("fresh")
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.pending(), nil).Once()
	s.allow(security.ActionCreateUser, true)
	s.runner.EXPECT().ReplayHandoff(mock.Anything, s.handoff(), "send").
		Return(map[string]string{flowcommon.DataInviteLink: newLink, flowcommon.DataEmailSent: "false"}, nil).Once()
	// The new token moved the revision on, so the renewal reads the invitation again.
	s.store.EXPECT().UpdateHandoff(mock.Anything, mock.Anything, int64(2)).Return(false, nil).Once()
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(reissued, nil).Once()
	s.store.EXPECT().UpdateHandoff(mock.Anything, mock.MatchedBy(func(inv *HandoffRecord) bool {
		return inv.TokenHash == cryptolib.HashToken("fresh") && inv.ResendCount == 1
	}), int64(3)).Return(true, nil).Once()
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(reissued, nil).Once()

	resp, svcErr := s.svc.Resend(context.Background(), testInvitationID)

	s.Require().Nil(svcErr)
	s.Equal(newLink, resp.InviteLink, "the link the replay made, not the one sent before")
}

func (s *FlowHandoffServiceTestSuite) TestReissueLink_GivesAPendingInvitationANewToken() {
	var written *HandoffRecord
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.pending(), nil).Once()
	s.store.EXPECT().UpdateHandoff(mock.Anything, mock.Anything, int64(2)).
		Run(func(_ context.Context, inv *HandoffRecord, _ int64) { written = inv }).Return(true, nil).Once()

	token, svcErr := s.svc.ReissueLink(context.Background(), testInvitationID)

	s.Require().Nil(svcErr)
	s.NotEqual(testToken, token)
	s.True(cryptolib.ValidateTokenHash(token, written.TokenHash))
	s.False(cryptolib.ValidateTokenHash(testToken, written.TokenHash), "the link sent before stops working")
	s.Equal(StatusPending, written.Status)
	s.Equal(s.pending().ExpiresAt, written.ExpiresAt, "the resend renews the validity, not this")
}

func (s *FlowHandoffServiceTestSuite) TestReissueLink_ReadsAWriteSinceTheReadOnce() {
	opened := s.pending()
	opened.Revision = 3
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.pending(), nil).Once()
	s.store.EXPECT().UpdateHandoff(mock.Anything, mock.Anything, int64(2)).Return(false, nil).Once()
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(opened, nil).Once()
	s.store.EXPECT().UpdateHandoff(mock.Anything, mock.Anything, int64(3)).Return(true, nil).Once()

	token, svcErr := s.svc.ReissueLink(context.Background(), testInvitationID)

	s.Require().Nil(svcErr)
	s.NotEmpty(token)
}

func (s *FlowHandoffServiceTestSuite) TestReissueLink_Refuses() {
	revoked := s.pending()
	revoked.Status = StatusRevoked
	for name, expect := range map[string]func(){
		"a closed invitation": func() {
			s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(revoked, nil).Once()
		},
		"two writes since the read": func() {
			s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.pending(), nil).Twice()
			s.store.EXPECT().UpdateHandoff(mock.Anything, mock.Anything, int64(2)).Return(false, nil).Twice()
		},
	} {
		s.Run(name, func() {
			s.SetupTest()
			expect()

			token, svcErr := s.svc.ReissueLink(context.Background(), testInvitationID)

			s.Empty(token)
			s.Require().NotNil(svcErr)
			s.Equal(ErrorInvitationClosed.Code, svcErr.Code)
		})
	}
}

func (s *FlowHandoffServiceTestSuite) TestReissueLink_AStoreFailureIsAServerError() {
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.pending(), nil).Once()
	s.store.EXPECT().UpdateHandoff(mock.Anything, mock.Anything, int64(2)).Return(false, errors.New("boom")).Once()

	_, svcErr := s.svc.ReissueLink(context.Background(), testInvitationID)

	s.Require().NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (s *FlowHandoffServiceTestSuite) TestResend_WithNoResendNodeRenews() {
	for _, tc := range []struct {
		name     string
		flowType providers.FlowType
		link     string
	}{
		{name: "and returns an onboarding flow's link", flowType: providers.FlowTypeUserOnboarding,
			link: testInviteLink},
		{name: "and keeps an invitation flow's link", flowType: providers.FlowTypeInvitation},
	} {
		s.Run(tc.name, func() {
			handoff := s.handoff()
			handoff.ResendNodeID = ""
			data, err := json.Marshal(handoff)
			s.Require().NoError(err)
			inv := s.pending()
			inv.FlowType = tc.flowType
			inv.Handoff = sealedPrefix + string(data)
			s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(inv, nil).Once()
			s.allow(security.ActionCreateUser, true)
			s.store.EXPECT().UpdateHandoff(mock.Anything, mock.Anything, int64(2)).Return(true, nil).Once()
			s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(inv, nil).Once()

			resp, svcErr := s.svc.Resend(context.Background(), testInvitationID)

			s.Require().Nil(svcErr)
			s.Equal(tc.link, resp.InviteLink)
			s.runner.AssertNotCalled(s.T(), "ReplayHandoff", mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

// undecryptable makes every handoff unreadable, as one sealed under an earlier key is.
func (s *FlowHandoffServiceTestSuite) undecryptable() {
	crypto := cryptomock.NewRuntimeCryptoProviderMock(s.T())
	crypto.EXPECT().Decrypt(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil, errors.New("other key")).Once()
	s.svc.cryptoSvc = crypto
}

func (s *FlowHandoffServiceTestSuite) TestResume_AHandoffThatCannotBeDecryptedIsNotUsable() {
	s.undecryptable()
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.pending(), nil).Once()

	_, svcErr := s.svc.Resume(context.Background(), testInvitationID, testToken)

	s.Require().NotNil(svcErr)
	s.Equal(ErrorInvitationNotUsable.Code, svcErr.Code)
	s.runner.AssertNotCalled(s.T(), "ResumeHandoff", mock.Anything, mock.Anything)
}

func (s *FlowHandoffServiceTestSuite) TestResend_AHandoffThatCannotBeDecryptedIsNotResendable() {
	s.undecryptable()
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.pending(), nil).Once()
	s.allow(security.ActionCreateUser, true)

	_, svcErr := s.svc.Resend(context.Background(), testInvitationID)

	s.Require().NotNil(svcErr)
	s.Equal(ErrorInvitationNotResendable.Code, svcErr.Code)
	s.runner.AssertNotCalled(s.T(), "ReplayHandoff", mock.Anything, mock.Anything, mock.Anything)
}

func (s *FlowHandoffServiceTestSuite) TestResend_NeedsAHandoffAndTheFlowEngine() {
	for _, tc := range []struct {
		name    string
		prepare func(inv *HandoffRecord)
	}{
		{name: "no handoff", prepare: func(inv *HandoffRecord) { inv.Handoff = "" }},
		{name: "no flow engine", prepare: func(*HandoffRecord) { s.svc.runner = nil }},
	} {
		s.Run(tc.name, func() {
			s.SetupTest()
			inv := s.pending()
			tc.prepare(inv)
			s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(inv, nil).Once()
			s.allow(security.ActionCreateUser, true)

			_, svcErr := s.svc.Resend(context.Background(), testInvitationID)

			s.Equal(ErrorInvitationNotResendable.Code, svcErr.Code)
		})
	}
}

func (s *FlowHandoffServiceTestSuite) TestResend_AReplayThatDidNotStartOrFinish() {
	for _, tc := range []struct {
		name   string
		refuse *tidcommon.ServiceError
		code   string
	}{
		{name: "the flow no longer has the node", refuse: &tidcommon.ServiceError{Type: tidcommon.ClientErrorType,
			Code: "FES-1034"}, code: ErrorInvitationNotResendable.Code},
		{name: "the replay stopped to wait for input", refuse: &tidcommon.ServiceError{
			Type: tidcommon.ClientErrorType, Code: "FES-1035"}, code: ErrorInvitationNotResendable.Code},
		{name: "a server failure", refuse: &tidcommon.InternalServerError, code: tidcommon.InternalServerError.Code},
	} {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.pending(), nil).Once()
			s.allow(security.ActionCreateUser, true)
			s.runner.EXPECT().ReplayHandoff(mock.Anything, mock.Anything, "send").Return(nil, tc.refuse).Once()

			_, svcErr := s.svc.Resend(context.Background(), testInvitationID)

			s.Require().NotNil(svcErr)
			s.Equal(tc.code, svcErr.Code)
			s.store.AssertNotCalled(s.T(), "UpdateHandoff", mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

func (s *FlowHandoffServiceTestSuite) TestResend_RenewalRaces() {
	for _, tc := range []struct {
		name    string
		current func() *HandoffRecord
		code    string
	}{
		{name: "revoked meanwhile", code: ErrorInvitationClosed.Code, current: func() *HandoffRecord {
			inv := s.pending()
			inv.Status = StatusRevoked
			return inv
		}},
		{name: "another resend meanwhile", code: ErrorInvitationSentRecently.Code, current: func() *HandoffRecord {
			inv := s.pending()
			inv.Revision = 3
			inv.ResendCount = 1
			return inv
		}},
	} {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.pending(), nil).Once()
			s.allow(security.ActionCreateUser, true)
			s.runner.EXPECT().ReplayHandoff(mock.Anything, mock.Anything, "send").
				Return(map[string]string{}, nil).Once()
			s.store.EXPECT().UpdateHandoff(mock.Anything, mock.Anything, int64(2)).Return(false, nil).Once()
			s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(tc.current(), nil).Once()

			_, svcErr := s.svc.Resend(context.Background(), testInvitationID)

			s.Require().NotNil(svcErr)
			s.Equal(tc.code, svcErr.Code)
		})
	}
}

func (s *FlowHandoffServiceTestSuite) TestResend_RenewsAsWrittenSinceTheRead() {
	opened := s.pending()
	opened.Revision = 3
	opened.ResumedExecutionID = testExecutionID
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.pending(), nil).Once()
	s.allow(security.ActionCreateUser, true)
	s.runner.EXPECT().ReplayHandoff(mock.Anything, mock.Anything, "send").Return(map[string]string{}, nil).Once()
	s.store.EXPECT().UpdateHandoff(mock.Anything, mock.Anything, int64(2)).Return(false, nil).Once()
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(opened, nil).Once()
	s.store.EXPECT().UpdateHandoff(mock.Anything, mock.MatchedBy(func(inv *HandoffRecord) bool {
		return inv.ResumedExecutionID == testExecutionID && inv.ResendCount == 1
	}), int64(3)).Return(true, nil).Once()
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(opened, nil).Once()

	_, svcErr := s.svc.Resend(context.Background(), testInvitationID)

	s.Nil(svcErr, "the invitee opening the link meanwhile does not stop a resend")
}

func (s *FlowHandoffServiceTestSuite) TestRevoke_ClosesAPendingInvitationAndEndsTheInviteeRun() {
	opened := s.pending()
	opened.ResumedExecutionID = testExecutionID
	revoked := s.pending()
	revoked.Status = StatusRevoked
	revoked.ClosedAt = s.now
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(opened, nil).Once()
	s.allow(security.ActionCreateUser, true)
	s.store.EXPECT().UpdateHandoff(mock.Anything, s.closedAs(StatusRevoked, ""), int64(2)).Return(true, nil).Once()
	s.runner.EXPECT().AbortExecution(mock.Anything, testExecutionID).Return(nil).Once()
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(revoked, nil).Once()

	resp, svcErr := s.svc.Revoke(context.Background(), testInvitationID)

	s.Require().Nil(svcErr)
	s.Equal(StatusRevoked, resp.Status)
	s.NotEmpty(resp.ClosedAt)
}

func (s *FlowHandoffServiceTestSuite) TestRevoke_AnEndedRunIsNotAFailure() {
	opened := s.pending()
	opened.ResumedExecutionID = testExecutionID
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(opened, nil).Once()
	s.allow(security.ActionCreateUser, true)
	s.store.EXPECT().UpdateHandoff(mock.Anything, s.closedAs(StatusRevoked, ""), int64(2)).Return(true, nil).Once()
	s.runner.EXPECT().AbortExecution(mock.Anything, testExecutionID).Return(&tidcommon.InternalServerError).Once()
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.pending(), nil).Once()

	_, svcErr := s.svc.Revoke(context.Background(), testInvitationID)

	s.Nil(svcErr)
}

func (s *FlowHandoffServiceTestSuite) TestList_RefusesABadFilter() {
	for _, tc := range []struct {
		name   string
		filter ListFilter
		code   string
	}{
		{name: "limit over the maximum", filter: ListFilter{Limit: 101}, code: ErrorInvalidLimit.Code},
		{name: "negative offset", filter: ListFilter{Offset: -1}, code: ErrorInvalidOffset.Code},
		{name: "unknown status", filter: ListFilter{Status: "LOST"}, code: ErrorInvalidFilter.Code},
		{name: "the draft status", filter: ListFilter{Status: statusDraft}, code: ErrorInvalidFilter.Code},
	} {
		s.Run(tc.name, func() {
			_, svcErr := s.svc.List(context.Background(), tc.filter)

			s.Equal(tc.code, svcErr.Code)
		})
	}
}

func (s *FlowHandoffServiceTestSuite) TestList_KeepsToTheCallersUnits() {
	s.authz.EXPECT().GetAccessibleResources(mock.Anything, security.ActionListUsers, security.ResourceTypeOU).
		Return(&sysauthz.AccessibleResources{IDs: []string{testOUID}}, nil).Once()
	s.store.EXPECT().ListHandoffs(mock.Anything, storeListFilter{OUIDs: []string{testOUID},
		Status: StatusPending, Now: s.now, Limit: 30}).Return([]HandoffRecord{*s.pending()}, 1, nil).Once()

	resp, svcErr := s.svc.List(context.Background(), ListFilter{Status: StatusPending})

	s.Require().Nil(svcErr)
	s.Equal(1, resp.TotalResults)
	s.Equal(1, resp.StartIndex)
	s.Equal(StatusPending, resp.Invitations[0].Status)
}

func (s *FlowHandoffServiceTestSuite) TestList_SearchesTheContactAndLinksThePages() {
	s.authz.EXPECT().GetAccessibleResources(mock.Anything, security.ActionListUsers, security.ResourceTypeOU).
		Return(&sysauthz.AccessibleResources{IDs: []string{testOUID}}, nil).Once()
	s.store.EXPECT().ListHandoffs(mock.Anything, storeListFilter{OUIDs: []string{testOUID}, Status: StatusPending,
		Contact: "alex", ContactPrefix: true, Now: s.now, Limit: 1}).
		Return([]HandoffRecord{*s.pending()}, 2, nil).Once()

	resp, svcErr := s.svc.List(context.Background(), ListFilter{Status: StatusPending, Contact: "alex",
		ContactPrefix: true, Limit: 1})

	s.Require().Nil(svcErr)
	s.Equal(2, resp.TotalResults)
	s.Require().Len(resp.Links, 2)
	s.Equal("/users/invitations?offset=1&limit=1&filter="+
		url.QueryEscape(`status eq "PENDING" and contact.value sw "alex"`), resp.Links[0].Href)
	s.Equal("next", resp.Links[0].Rel)
}

func (s *FlowHandoffServiceTestSuite) TestList_ReturnsWhatTheFlowAddedAsProperties() {
	s.authz.EXPECT().GetAccessibleResources(mock.Anything, security.ActionListUsers, security.ResourceTypeOU).
		Return(&sysauthz.AccessibleResources{IDs: []string{testOUID}}, nil).Once()
	accepted, sentByKey := *s.pending(), *s.pending()
	accepted.InitiatorType, accepted.InitiatorID = "agent", "agent-1"
	accepted.FlowType, accepted.UserType = providers.FlowTypeInvitation, "employee"
	accepted.Status, accepted.AcceptedUserID, accepted.ClosedAt = StatusAccepted, "user-1", s.now
	sentByKey.InitiatorType, sentByKey.InitiatorID, sentByKey.FlowType, sentByKey.UserType = "", "", "", ""
	s.store.EXPECT().ListHandoffs(mock.Anything, storeListFilter{OUIDs: []string{testOUID}, Now: s.now,
		Limit: 30}).Return([]HandoffRecord{accepted, sentByKey}, 2, nil).Once()

	resp, svcErr := s.svc.List(context.Background(), ListFilter{})

	s.Require().Nil(svcErr)
	s.Equal(map[string]string{"flowType": "INVITATION", "invitedById": "agent-1", "invitedByType": "agent",
		"userType": "employee", "acceptedUserId": "user-1"}, resp.Invitations[0].Properties)
	s.Equal(map[string]string{}, resp.Invitations[1].Properties, "a property with no value is left out")
}

func (s *FlowHandoffServiceTestSuite) TestList_AUnitTheCallerCannotReachHasNone() {
	s.authz.EXPECT().GetAccessibleResources(mock.Anything, security.ActionListUsers, security.ResourceTypeOU).
		Return(&sysauthz.AccessibleResources{IDs: []string{testOUID}}, nil).Once()

	resp, svcErr := s.svc.List(context.Background(), ListFilter{OUID: "ou-2"})

	s.Require().Nil(svcErr)
	s.Empty(resp.Invitations)
	s.store.AssertNotCalled(s.T(), "ListHandoffs", mock.Anything, mock.Anything)
}

func (s *FlowHandoffServiceTestSuite) TestList_ADeploymentWideCallerFiltersByUnit() {
	s.authz.EXPECT().GetAccessibleResources(mock.Anything, security.ActionListUsers, security.ResourceTypeOU).
		Return(&sysauthz.AccessibleResources{AllAllowed: true}, nil).Once()
	s.store.EXPECT().ListHandoffs(mock.Anything, storeListFilter{OUIDs: []string{"ou-2"}, Now: s.now,
		Limit: 10, Offset: 20}).Return(nil, 0, nil).Once()

	resp, svcErr := s.svc.List(context.Background(), ListFilter{OUID: "ou-2", Limit: 10, Offset: 20})

	s.Require().Nil(svcErr)
	s.Equal(21, resp.StartIndex)
}

func (s *FlowHandoffServiceTestSuite) TestGet_HidesAnInvitationTheCallerMayNotRead() {
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.pending(), nil).Once()
	s.allow(security.ActionReadUser, false)

	_, svcErr := s.svc.Get(context.Background(), testInvitationID)

	s.Equal(ErrorInvitationNotFound.Code, svcErr.Code)
}

func (s *FlowHandoffServiceTestSuite) TestADraftIsNotAnInvitation() {
	for name, call := range map[string]func(*flowHandoffService) *tidcommon.ServiceError{
		"get": func(svc *flowHandoffService) *tidcommon.ServiceError {
			_, svcErr := svc.Get(context.Background(), testInvitationID)
			return svcErr
		},
		"resend": func(svc *flowHandoffService) *tidcommon.ServiceError {
			_, svcErr := svc.Resend(context.Background(), testInvitationID)
			return svcErr
		},
		"revoke": func(svc *flowHandoffService) *tidcommon.ServiceError {
			_, svcErr := svc.Revoke(context.Background(), testInvitationID)
			return svcErr
		},
	} {
		s.Run(name, func() {
			s.SetupTest()
			s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.draft(), nil).Once()

			s.Equal(ErrorInvitationNotFound.Code, call(s.svc).Code)
		})
	}
}

func (s *FlowHandoffServiceTestSuite) TestGet_PresentsTheDerivedStatus() {
	expired := s.pending()
	expired.ExpiresAt = s.now.Add(-time.Second)
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(expired, nil).Once()
	s.allow(security.ActionReadUser, true)

	resp, svcErr := s.svc.Get(context.Background(), testInvitationID)

	s.Require().Nil(svcErr)
	s.Equal(StatusExpired, resp.Status)
}

func (s *FlowHandoffServiceTestSuite) TestRevoke_RefusesAClosedInvitation() {
	closed := s.pending()
	closed.Status = StatusAccepted
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.pending(), nil).Once()
	s.allow(security.ActionCreateUser, true)
	s.store.EXPECT().UpdateHandoff(mock.Anything, s.closedAs(StatusRevoked, ""), int64(2)).Return(false, nil).Once()
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(closed, nil).Once()

	_, svcErr := s.svc.Revoke(context.Background(), testInvitationID)

	s.Equal(ErrorInvitationClosed.Code, svcErr.Code)
}

func (s *FlowHandoffServiceTestSuite) TestRevoke_RefusesAReplacedInvitation() {
	replaced := s.pending()
	replaced.Status = StatusExpired
	replaced.ClosedAt = s.now
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(replaced, nil).Once()
	s.allow(security.ActionCreateUser, true)

	_, svcErr := s.svc.Revoke(context.Background(), testInvitationID)

	s.Equal(ErrorInvitationClosed.Code, svcErr.Code)
}

func (s *FlowHandoffServiceTestSuite) TestGet_AnInvitationWithNoUnit() {
	cases := []struct {
		name       string
		accessible *sysauthz.AccessibleResources
		err        *tidcommon.ServiceError
		want       string
	}{
		{name: "a caller who acts in every unit reads it", accessible: &sysauthz.AccessibleResources{AllAllowed: true}},
		{name: "a caller confined to units does not see it",
			accessible: &sysauthz.AccessibleResources{IDs: []string{testOUID}}, want: ErrorInvitationNotFound.Code},
		{name: "an authorization failure is a server error", err: &tidcommon.InternalServerError,
			want: tidcommon.InternalServerError.Code},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			s.SetupTest()
			inv := s.pending()
			inv.OUID = ""
			s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(inv, nil).Once()
			s.authz.EXPECT().IsActionAllowed(mock.Anything, security.ActionReadUser,
				&sysauthz.ActionContext{ResourceType: security.ResourceTypeUser}).Return(true, nil).Once()
			s.authz.EXPECT().GetAccessibleResources(mock.Anything, security.ActionReadUser, security.ResourceTypeOU).
				Return(tc.accessible, tc.err).Once()

			resp, svcErr := s.svc.Get(context.Background(), testInvitationID)

			if tc.want == "" {
				s.Require().Nil(svcErr)
				s.Equal(testInvitationID, resp.ID)
				return
			}
			s.Require().NotNil(svcErr)
			s.Equal(tc.want, svcErr.Code)
		})
	}
}

func (s *FlowHandoffServiceTestSuite) TestRevoke_HidesAnInvitationTheCallerMayNotManage() {
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.pending(), nil).Once()
	s.allow(security.ActionCreateUser, false)

	_, svcErr := s.svc.Revoke(context.Background(), testInvitationID)

	s.Equal(ErrorInvitationNotFound.Code, svcErr.Code)
}

func (s *FlowHandoffServiceTestSuite) TestList_ACallerWithNoUnitsHasNone() {
	s.authz.EXPECT().GetAccessibleResources(mock.Anything, security.ActionListUsers, security.ResourceTypeOU).
		Return(&sysauthz.AccessibleResources{IDs: []string{}}, nil).Once()

	resp, svcErr := s.svc.List(context.Background(), ListFilter{})

	s.Require().Nil(svcErr)
	s.Empty(resp.Invitations)
}

func (s *FlowHandoffServiceTestSuite) TestList_ADeploymentWideCallerListsEveryUnit() {
	s.authz.EXPECT().GetAccessibleResources(mock.Anything, security.ActionListUsers, security.ResourceTypeOU).
		Return(&sysauthz.AccessibleResources{AllAllowed: true}, nil).Once()
	s.store.EXPECT().ListHandoffs(mock.Anything, storeListFilter{Now: s.now, Limit: 30}).
		Return(nil, 0, nil).Once()

	_, svcErr := s.svc.List(context.Background(), ListFilter{})

	s.Nil(svcErr)
}

func (s *FlowHandoffServiceTestSuite) TestList_AnAuthorizationFailureIsAServerError() {
	s.authz.EXPECT().GetAccessibleResources(mock.Anything, security.ActionListUsers, security.ResourceTypeOU).
		Return(nil, &tidcommon.InternalServerError).Once()

	_, svcErr := s.svc.List(context.Background(), ListFilter{})

	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (s *FlowHandoffServiceTestSuite) TestGet_AnAuthorizationFailureIsAServerError() {
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.pending(), nil).Once()
	s.authz.EXPECT().IsActionAllowed(mock.Anything, security.ActionReadUser, mock.Anything).
		Return(false, &tidcommon.InternalServerError).Once()

	_, svcErr := s.svc.Get(context.Background(), testInvitationID)

	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (s *FlowHandoffServiceTestSuite) TestResend_RefusesAClosedInvitation() {
	closed := s.pending()
	closed.Status = StatusDeclined
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(closed, nil).Once()
	s.allow(security.ActionCreateUser, true)

	_, svcErr := s.svc.Resend(context.Background(), testInvitationID)

	s.Equal(ErrorInvitationClosed.Code, svcErr.Code)
}

func (s *FlowHandoffServiceTestSuite) TestResend_RefusesAReplacedInvitation() {
	replaced := s.pending()
	replaced.Status = StatusExpired
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(replaced, nil).Once()
	s.allow(security.ActionCreateUser, true)

	_, svcErr := s.svc.Resend(context.Background(), testInvitationID)

	s.Equal(ErrorInvitationClosed.Code, svcErr.Code)
}

func (s *FlowHandoffServiceTestSuite) TestResend_RefusesWithinTheCooldown() {
	inv := s.pending()
	inv.SentAt = s.now.Add(-30 * time.Second)
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(inv, nil).Once()
	s.allow(security.ActionCreateUser, true)

	_, svcErr := s.svc.Resend(context.Background(), testInvitationID)

	s.Require().NotNil(svcErr)
	s.Equal(ErrorInvitationSentRecently.Code, svcErr.Code)
	s.Equal("60", svcErr.ErrorDescription.Params["seconds"])
}

// closedAs matches the invitation the service writes when it closes the pending one with status.

func (s *FlowHandoffServiceTestSuite) TestRevoke_RevokesAnInvitationResentMeanwhile() {
	resent := s.pending()
	resent.Revision = 3
	revoked := s.pending()
	revoked.Status = StatusRevoked
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(s.pending(), nil).Once()
	s.allow(security.ActionCreateUser, true)
	s.store.EXPECT().UpdateHandoff(mock.Anything, s.closedAs(StatusRevoked, ""), int64(2)).Return(false, nil).Once()
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(resent, nil).Once()
	s.store.EXPECT().UpdateHandoff(mock.Anything, s.closedAs(StatusRevoked, ""), int64(3)).Return(true, nil).Once()
	s.store.EXPECT().GetHandoff(mock.Anything, testInvitationID).Return(revoked, nil).Once()

	resp, svcErr := s.svc.Revoke(context.Background(), testInvitationID)

	s.Require().Nil(svcErr)
	s.Equal(StatusRevoked, resp.Status)
}

// closedAs matches the invitation the service writes when it closes the pending one with status.
func (s *FlowHandoffServiceTestSuite) closedAs(status Status, userID string) interface{} {
	return mock.MatchedBy(func(inv *HandoffRecord) bool {
		return inv.ID == testInvitationID && inv.Status == status && inv.AcceptedUserID == userID &&
			inv.TokenHash == "" && inv.ClosedAt.Equal(s.now) &&
			inv.ExpiryTime.Equal(s.now.Add(defaultRetention))
	})
}
