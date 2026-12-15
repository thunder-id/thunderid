// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/flow/executormeta"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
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
	meta := newSessionRevocationExecutor(s.factory, sessionmock.NewServiceMock(s.T()), nil).GetMeta()
	catalogMeta, ok := executormeta.MetaFor(ExecutorNameSessionRevocation)

	s.Require().True(ok)
	s.Contains(meta.SupportedFlowTypes, providers.FlowTypeSelf)
	s.Contains(meta.SupportedFlowTypes, providers.FlowTypeAdminInitiated)
	s.ElementsMatch(catalogMeta.SupportedFlowTypes, meta.SupportedFlowTypes)
}

// Neither a flow input nor a plan another flow published names the subject of a self flow, and no session is kept.
func (s *SessionRevocationExecutorTestSuite) TestSelfFlow_EndsEverySessionOfTheBoundUser() {
	sessions := sessionmock.NewServiceMock(s.T())
	sessions.EXPECT().RevokeBySubject(mock.Anything, "user-1", "").Return(nil).Once()
	ctx := selfFlowNodeContext("", "user-1", providers.BoundSubjectSourceOwnToken)
	ctx.UserInputs = map[string]string{revocationInputSubject: "user-2", revocationInputEntity: "user-2"}
	ctx.SharedRuntimeData = withRevocationPlan(s.T(), "", roleDeletionPlan()).SharedRuntimeData

	resp, err := newSessionRevocationExecutor(s.factory, sessions, nil).Execute(ctx)

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
}

func (s *SessionRevocationExecutorTestSuite) TestSelfFlow_FailsWithoutAUserTheirOwnTokenBound() {
	for name, tc := range revocationSubjectCases {
		s.Run(name, func() {
			sessions := sessionmock.NewServiceMock(s.T())

			resp, err := newSessionRevocationExecutor(s.factory, sessions, nil).Execute(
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

	resp, err := newSessionRevocationExecutor(s.factory, sessions, nil).Execute(
		selfFlowNodeContext("", "user-1", providers.BoundSubjectSourceOwnToken))

	s.Require().Error(err)
	s.Nil(resp)
}

func (s *SessionRevocationExecutorTestSuite) TestRefusesWithoutASessionService() {
	resp, err := newSessionRevocationExecutor(s.factory, nil, nil).Execute(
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

	resp, err := newSessionRevocationExecutor(s.factory, sessions, users).Execute(ctx)

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
}

func (s *SessionRevocationExecutorTestSuite) TestAdminInitiatedFlow_FailsWhenTheAdministratorMayNotRevoke() {
	sessions := sessionmock.NewServiceMock(s.T())
	users := usermgtprovidermock.NewUserMgtProviderMock(s.T())
	users.EXPECT().ValidateUserRevocation(mock.Anything, "user-1").Return(&tidcommon.ErrorUnauthorized).Once()

	resp, err := newSessionRevocationExecutor(s.factory, sessions, users).Execute(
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

			resp, err := newSessionRevocationExecutor(s.factory, sessions, users).Execute(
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
				provider).Execute(ctx)

			s.Require().Error(err)
			s.Nil(resp)
		})
	}
}
