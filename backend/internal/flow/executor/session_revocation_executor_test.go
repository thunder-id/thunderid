// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/flow/executormeta"
	"github.com/thunder-id/thunderid/internal/flow/session"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/authnprovider/managermock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/sessionmock"
	"github.com/thunder-id/thunderid/tests/mocks/usermgtprovidermock"
)

type SessionRevocationExecutorTestSuite struct {
	suite.Suite
	factory core.FlowFactoryInterface
}

func TestSessionRevocationExecutorTestSuite(t *testing.T) {
	suite.Run(t, new(SessionRevocationExecutorTestSuite))
}

func (s *SessionRevocationExecutorTestSuite) SetupTest() {
	s.factory = newAdministrationTestFactory(s.T())
}

func (s *SessionRevocationExecutorTestSuite) TestSupportsTheFlowTypesTheCatalogDeclares() {
	meta := newSessionRevocationExecutor(s.factory, sessionmock.NewServiceMock(s.T()), nil, nil).GetMeta()
	catalogMeta, ok := executormeta.MetaFor(ExecutorNameSessionRevocation)

	s.Require().True(ok)
	s.Contains(meta.SupportedFlowTypes, providers.FlowTypeSelf)
	s.Contains(meta.SupportedFlowTypes, providers.FlowTypeAdminInitiated)
	s.Contains(meta.SupportedFlowTypes, providers.FlowTypeAuthentication)
	s.Contains(meta.SupportedFlowTypes, providers.FlowTypeRecovery)
	s.ElementsMatch(catalogMeta.SupportedFlowTypes, meta.SupportedFlowTypes)
}

// Neither a flow input nor a plan another flow published names the subject of a self flow, and no session is kept.
func (s *SessionRevocationExecutorTestSuite) TestSelfFlow_EndsEverySessionOfTheBoundUser() {
	sessions := sessionmock.NewServiceMock(s.T())
	sessions.EXPECT().RevokeBySubject(mock.Anything, "user-1", "").Return(nil).Once()
	ctx := selfFlowNodeContext("", "user-1", providers.BoundSubjectSourceOwnToken)
	ctx.UserInputs = map[string]string{revocationInputSubject: "user-2", revocationInputEntity: "user-2"}
	ctx.SharedRuntimeData = withRevocationPlan(s.T(), "", roleDeletionPlan()).SharedRuntimeData

	resp, err := newSessionRevocationExecutor(s.factory, sessions, nil, nil).Execute(ctx)

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
}

func (s *SessionRevocationExecutorTestSuite) TestSelfFlow_FailsWithoutAUserTheirOwnTokenBound() {
	for name, tc := range revocationSubjectCases {
		s.Run(name, func() {
			sessions := sessionmock.NewServiceMock(s.T())

			resp, err := newSessionRevocationExecutor(s.factory, sessions, nil, nil).Execute(
				selfFlowNodeContext("", tc.subject, tc.source))

			s.Require().NoError(err)
			s.Equal(providers.ExecFailure, resp.Status)
			s.Require().NotNil(resp.Error)
			s.Equal(errRevocationSubjectNotEstablished.Code, resp.Error.Code)
		})
	}
}

func (s *SessionRevocationExecutorTestSuite) TestSelfFlow_SessionServiceErrorFailsTheNode() {
	sessions := sessionmock.NewServiceMock(s.T())
	sessions.EXPECT().RevokeBySubject(mock.Anything, "user-1", "").Return(errors.New("store down")).Once()

	resp, err := newSessionRevocationExecutor(s.factory, sessions, nil, nil).Execute(
		selfFlowNodeContext("", "user-1", providers.BoundSubjectSourceOwnToken))

	s.Require().Error(err)
	s.Nil(resp)
}

func (s *SessionRevocationExecutorTestSuite) TestRefusesWithoutASessionService() {
	resp, err := newSessionRevocationExecutor(s.factory, nil, nil, nil).Execute(
		selfFlowNodeContext("", "user-1", providers.BoundSubjectSourceOwnToken))

	s.Require().Error(err)
	s.Nil(resp)
}

// Every session of the named user ends once the administrator may revoke for them, and none is kept.
func (s *SessionRevocationExecutorTestSuite) TestAdminInitiatedFlow_EndsEverySessionOfTheNamedUser() {
	sessions := sessionmock.NewServiceMock(s.T())
	users := usermgtprovidermock.NewUserMgtProviderMock(s.T())
	users.EXPECT().ValidateUserRevocation(mock.Anything, "user-1").Return(nil).Once()
	sessions.EXPECT().RevokeBySubject(mock.Anything, "user-1", "").Return(nil).Once()
	ctx := adminInitiatedNodeContext("", "user-1", providers.BoundSubjectSourceAdministrator)
	ctx.UserInputs = map[string]string{revocationInputSubject: "user-2"}

	resp, err := newSessionRevocationExecutor(s.factory, sessions, users, nil).Execute(ctx)

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
}

func (s *SessionRevocationExecutorTestSuite) TestAdminInitiatedFlow_FailsWhenTheAdministratorMayNotRevoke() {
	sessions := sessionmock.NewServiceMock(s.T())
	users := usermgtprovidermock.NewUserMgtProviderMock(s.T())
	users.EXPECT().ValidateUserRevocation(mock.Anything, "user-1").Return(&tidcommon.ErrorUnauthorized).Once()

	resp, err := newSessionRevocationExecutor(s.factory, sessions, users, nil).Execute(
		adminInitiatedNodeContext("", "user-1", providers.BoundSubjectSourceAdministrator))

	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, resp.Status)
	s.Require().NotNil(resp.Error)
	s.Equal(errRevocationSubjectNotEstablished.Code, resp.Error.Code)
}

func (s *SessionRevocationExecutorTestSuite) TestAdminInitiatedFlow_FailsWithoutANamedUser() {
	for name, tc := range adminInitiatedSubjectCases {
		s.Run(name, func() {
			sessions := sessionmock.NewServiceMock(s.T())
			users := usermgtprovidermock.NewUserMgtProviderMock(s.T())

			resp, err := newSessionRevocationExecutor(s.factory, sessions, users, nil).Execute(
				adminInitiatedNodeContext("", tc.subject, tc.source))

			s.Require().NoError(err)
			s.Equal(providers.ExecFailure, resp.Status)
			s.Require().NotNil(resp.Error)
			s.Equal(errRevocationSubjectNotEstablished.Code, resp.Error.Code)
		})
	}
}

func (s *SessionRevocationExecutorTestSuite) TestAdminInitiatedFlow_CheckFailureFailsTheNode() {
	users := usermgtprovidermock.NewUserMgtProviderMock(s.T())
	users.EXPECT().ValidateUserRevocation(mock.Anything, "user-1").Return(&tidcommon.InternalServerError).Once()
	ctx := adminInitiatedNodeContext("", "user-1", providers.BoundSubjectSourceAdministrator)

	for name, provider := range map[string]providers.UserMgtProvider{"check fails": users, "no provider": nil} {
		s.Run(name, func() {
			resp, err := newSessionRevocationExecutor(s.factory, sessionmock.NewServiceMock(s.T()),
				provider, nil).Execute(ctx)

			s.Require().Error(err)
			s.Nil(resp)
		})
	}
}

// A sign-in ends the user's other sessions and keeps the one it uses, whatever an input names.
func (s *SessionRevocationExecutorTestSuite) TestSignInFlow_KeepsTheSessionTheSignInUses() {
	cases := map[string]struct {
		runtimeData map[string]string
		resolved    *session.Session
		kept        string
	}{
		"established or loaded": {map[string]string{common.RuntimeKeySSOSessionID: "session-1",
			common.RuntimeKeySSOSessionHandle: "handle-1"}, nil, "session-1"},
		"named by its handle": {map[string]string{common.RuntimeKeySSOSessionHandle: "handle-1"},
			&session.Session{SessionID: "session-2"}, "session-2"},
		"handle of no live session": {map[string]string{common.RuntimeKeySSOSessionHandle: "handle-1"}, nil, ""},
		"no session yet":            {map[string]string{}, nil, ""},
	}
	for name, tc := range cases {
		s.Run(name, func() {
			sessions := sessionmock.NewServiceMock(s.T())
			_, established := tc.runtimeData[common.RuntimeKeySSOSessionID]
			if _, named := tc.runtimeData[common.RuntimeKeySSOSessionHandle]; named && !established {
				sessions.EXPECT().Resolve(mock.Anything, "handle-1", "flow-1", 2, mock.Anything).
					Return(tc.resolved, nil).Once()
			}
			sessions.EXPECT().RevokeBySubject(mock.Anything, "user-1", tc.kept).Return(nil).Once()
			ctx := signInNodeContext("", authenticatedAuthUser())
			ctx.Context = session.WithSSOInputs(ctx.Context, session.SSOInputs{FlowID: "flow-1", FlowVersion: 2})
			ctx.RuntimeData = tc.runtimeData
			ctx.UserInputs = map[string]string{revocationInputSubject: "user-2"}

			resp, err := newSessionRevocationExecutor(s.factory, sessions, nil,
				signedInAs(s.T(), "user-1", nil)).Execute(ctx)

			s.Require().NoError(err)
			s.Equal(providers.ExecComplete, resp.Status)
		})
	}
}

func (s *SessionRevocationExecutorTestSuite) TestSignInFlow_SessionResolutionFailureFailsTheNode() {
	sessions := sessionmock.NewServiceMock(s.T())
	sessions.EXPECT().Resolve(mock.Anything, "handle-1", mock.Anything, mock.Anything, mock.Anything).
		Return(nil, errors.New("store down")).Once()
	ctx := signInNodeContext("", authenticatedAuthUser())
	ctx.RuntimeData[common.RuntimeKeySSOSessionHandle] = "handle-1"

	resp, err := newSessionRevocationExecutor(s.factory, sessions, nil, signedInAs(s.T(), "user-1", nil)).Execute(ctx)

	s.Require().Error(err)
	s.Nil(resp)
}

func (s *SessionRevocationExecutorTestSuite) TestSignInFlow_FailsWithoutASignedInUser() {
	resp, err := newSessionRevocationExecutor(s.factory, sessionmock.NewServiceMock(s.T()), nil,
		managermock.NewAuthnProviderManagerMock(s.T())).Execute(signInNodeContext("", providers.AuthUser{}))

	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, resp.Status)
	s.Require().NotNil(resp.Error)
	s.Equal(errRevocationSubjectNotEstablished.Code, resp.Error.Code)
}

// A recovery ends every session of the user its credential write proved, a session in its runtime data included.
func (s *SessionRevocationExecutorTestSuite) TestRecoveryFlow_EndsEverySessionOfTheProvenUser() {
	sessions := sessionmock.NewServiceMock(s.T())
	sessions.EXPECT().RevokeBySubject(mock.Anything, "user-1", "").Return(nil).Once()
	ctx := recoveryNodeContext("", "user-1")
	ctx.RuntimeData[common.RuntimeKeySSOSessionID] = "session-1"

	resp, err := newSessionRevocationExecutor(s.factory, sessions, nil, nil).Execute(ctx)

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
}

func (s *SessionRevocationExecutorTestSuite) TestRecoveryFlow_FailsWithoutProof() {
	resp, err := newSessionRevocationExecutor(s.factory, sessionmock.NewServiceMock(s.T()), nil, nil).Execute(
		recoveryNodeContext("", ""))

	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, resp.Status)
	s.Require().NotNil(resp.Error)
	s.Equal(errRevocationSubjectNotEstablished.Code, resp.Error.Code)
}
