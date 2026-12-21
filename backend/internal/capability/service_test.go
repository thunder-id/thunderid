// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package capability

import (
	"context"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
	"github.com/thunder-id/thunderid/tests/mocks/sysauthzmock"
)

type ServiceTestSuite struct {
	suite.Suite
	authz *sysauthzmock.SystemAuthorizationServiceInterfaceMock
}

func TestServiceTestSuite(t *testing.T) {
	suite.Run(t, new(ServiceTestSuite))
}

func (s *ServiceTestSuite) SetupTest() {
	security.InitControlPlanePermissions("")
	s.authz = sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(s.T())
}

// allow makes the mock allow exactly the given actions, with no record.
func (s *ServiceTestSuite) allow(actions ...security.Action) {
	allowed := make(map[security.Action]bool, len(actions))
	for _, action := range actions {
		allowed[action] = true
	}
	s.authz.On("IsActionAllowed", mock.Anything, mock.Anything, (*sysauthz.ActionContext)(nil)).
		Return(func(_ context.Context, action security.Action, _ *sysauthz.ActionContext) bool {
			return allowed[action]
		}, (*tidcommon.ServiceError)(nil))
}

func (s *ServiceTestSuite) TestReportsWhatTheBoundaryAllows() {
	s.allow(security.ActionReadApplication, security.ActionUpdateApplication, security.ActionReadProject)
	s.authz.On("GetBoundary", mock.Anything).Return(sysauthz.Boundary{Type: sysauthz.BoundaryTypeOU, OUID: "ou-1"})

	resp, svcErr := newCapabilityService(s.authz, false).GetCapabilities(context.Background())

	s.Require().Nil(svcErr)
	s.Equal(capabilityScope{Type: sysauthz.BoundaryTypeOU, OUID: "ou-1"}, resp.Scope)
	s.Equal(map[string]bool{
		"view": true, "create": false, "update": true, "delete": false,
		"sharing:view": false, "sharing:manage": false,
	}, resp.Resources[security.ResourceTypeApplication])
	s.True(resp.Resources[security.ResourceTypeProject]["view"])
	s.Equal(map[string]bool{"view": false, "update": false}, resp.Resources[security.ResourceTypeServerConfig])
	s.Equal(map[string]bool{"create": false, "delete": false}, resp.Resources[resourceImport])
}

func (s *ServiceTestSuite) TestReportsWhetherProjectsAreRequired() {
	for name, required := range map[string]bool{"required": true, "optional": false} {
		s.Run(name, func() {
			s.SetupTest()
			s.allow()
			s.authz.On("GetBoundary", mock.Anything).Return(sysauthz.Boundary{Type: sysauthz.BoundaryTypeDeployment})

			resp, svcErr := newCapabilityService(s.authz, required).GetCapabilities(context.Background())

			s.Require().Nil(svcErr)
			s.Equal(projectCapabilities{Required: required}, resp.Projects)
		})
	}
}

func (s *ServiceTestSuite) TestAnActionNeedsEveryDependency() {
	s.allow(security.ActionReadApplication, security.ActionCreateApplication, security.ActionReadOU,
		security.ActionReadFlow, security.ActionCreateFlow, security.ActionReadGroup, security.ActionCreateGroup)
	s.authz.On("GetBoundary", mock.Anything).Return(sysauthz.Boundary{Type: sysauthz.BoundaryTypeDeployment})

	resp, svcErr := newCapabilityService(s.authz, false).GetCapabilities(context.Background())

	s.Require().Nil(svcErr)
	s.False(resp.Resources[security.ResourceTypeApplication]["create"], "connections can't be listed")
	s.True(resp.Resources[security.ResourceTypeGroup]["create"])
}

func (s *ServiceTestSuite) TestAnActionNeedsWhatItsResourceViewNeeds() {
	s.allow(security.ActionReadUser, security.ActionUpdateUser, security.ActionCreateGroup)
	s.authz.On("GetBoundary", mock.Anything).Return(sysauthz.Boundary{Type: sysauthz.BoundaryTypeDeployment})

	resp, svcErr := newCapabilityService(s.authz, false).GetCapabilities(context.Background())

	s.Require().Nil(svcErr)
	s.False(resp.Resources[security.ResourceTypeUser]["update"], "user types can't be read")
	s.False(resp.Resources[security.ResourceTypeGroup]["create"], "groups can't be read")
}

func (s *ServiceTestSuite) TestSharingActions() {
	for _, tc := range []struct {
		name         string
		resource     security.ResourceType
		allowed      []security.Action
		view, manage bool
	}{
		{"updating the resource reaches neither", security.ResourceTypeApplication,
			[]security.Action{security.ActionReadApplication, security.ActionUpdateApplication,
				security.ActionReadOU}, false, false},
		{"view needs only its own action beside the reads", security.ResourceTypeFlow,
			[]security.Action{security.ActionReadFlow, security.ActionReadOU, security.ActionReadFlowSharing},
			true, false},
		{"manage needs the sharing read", security.ResourceTypeRole,
			[]security.Action{security.ActionReadRole, security.ActionReadOU, security.ActionManageRoleSharing},
			false, false},
		{"manage with the sharing read", security.ResourceTypeFlow,
			[]security.Action{security.ActionReadFlow, security.ActionReadOU, security.ActionReadFlowSharing,
				security.ActionManageFlowSharing}, true, true},
		{"both need the organization unit read", security.ResourceTypeFlow,
			[]security.Action{security.ActionReadFlow, security.ActionReadFlowSharing,
				security.ActionManageFlowSharing}, false, false},
		{"both need the resource read", security.ResourceTypeConnection,
			[]security.Action{security.ActionReadOU, security.ActionReadConnectionSharing,
				security.ActionManageConnectionSharing}, false, false},
	} {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.allow(tc.allowed...)
			s.authz.On("GetBoundary", mock.Anything).
				Return(sysauthz.Boundary{Type: sysauthz.BoundaryTypeDeployment})

			resp, svcErr := newCapabilityService(s.authz, false).GetCapabilities(context.Background())

			s.Require().Nil(svcErr)
			actions := resp.Resources[tc.resource]
			s.Require().Contains(actions, sharingViewAction)
			s.Require().Contains(actions, sharingManageAction)
			s.Equal(tc.view, actions[sharingViewAction])
			s.Equal(tc.manage, actions[sharingManageAction])
		})
	}
}

func (s *ServiceTestSuite) TestEvaluatesEachActionOnce() {
	s.allow(security.ActionReadOU)
	s.authz.On("GetBoundary", mock.Anything).Return(sysauthz.Boundary{Type: sysauthz.BoundaryTypeDeployment})

	_, svcErr := newCapabilityService(s.authz, false).GetCapabilities(context.Background())

	s.Require().Nil(svcErr)
	evaluated := make(map[security.Action]int)
	for _, call := range s.authz.Calls {
		if call.Method == "IsActionAllowed" {
			evaluated[call.Arguments.Get(1).(security.Action)]++
		}
	}
	s.Equal(1, evaluated[security.ActionReadOU])
}

func (s *ServiceTestSuite) TestRoutesFollowTheAPIPermissionMap() {
	security.InitDataPlanePermissions("")
	s.allow()
	s.authz.On("GetBoundary", mock.Anything).Return(sysauthz.Boundary{Type: sysauthz.BoundaryTypeDeployment})
	ctx := security.WithSecurityContextTest(context.Background(),
		security.NewSecurityContextForTest("admin", "ou-1", "token", []string{"system"}, nil))

	resp, svcErr := newCapabilityService(s.authz, false).GetCapabilities(ctx)

	s.Require().Nil(svcErr)
	for resource, routes := range requiredRoutes {
		for name := range routes {
			s.True(resp.Resources[resource][name], "%s:%s", resource, name)
		}
	}
	s.Equal(capabilityScope{Type: sysauthz.BoundaryTypeDeployment}, resp.Scope)
}

// On the Data Plane, an administrator holding org:session:view in the organization unit its token names may
// view sessions, as the API permission map decides for GET /sessions.
func (s *ServiceTestSuite) TestOrgSessionViewOnTheDataPlane() {
	security.InitDataPlanePermissions("")
	s.allow()
	s.authz.On("GetBoundary", mock.Anything).Return(sysauthz.Boundary{Type: sysauthz.BoundaryTypeOU, OUID: "ou-1"})
	ctx := security.WithSecurityContextTest(context.Background(),
		security.NewSecurityContextForTest("admin", "ou-1", "token", []string{"org:session:view"}, nil))

	resp, svcErr := newCapabilityService(s.authz, false).GetCapabilities(ctx)

	s.Require().Nil(svcErr)
	s.True(resp.Resources[security.ResourceTypeSession]["view"])
	s.False(resp.Resources[security.ResourceTypeSession]["delete"])
}

// On the Data Plane, org:session:delete with org:session:view lets an administrator revoke sessions, as the
// API permission map decides for the DELETE /sessions routes.
func (s *ServiceTestSuite) TestOrgSessionDeleteOnTheDataPlane() {
	security.InitDataPlanePermissions("")
	s.allow()
	s.authz.On("GetBoundary", mock.Anything).Return(sysauthz.Boundary{Type: sysauthz.BoundaryTypeOU, OUID: "ou-1"})
	ctx := security.WithSecurityContextTest(context.Background(), security.NewSecurityContextForTest("admin",
		"ou-1", "token", []string{"org:session:view", "org:session:delete"}, nil))

	resp, svcErr := newCapabilityService(s.authz, false).GetCapabilities(ctx)

	s.Require().Nil(svcErr)
	s.True(resp.Resources[security.ResourceTypeSession]["delete"])
}

// org:session:delete without org:session:view doesn't answer session.delete, since every action beyond view
// includes it.
func (s *ServiceTestSuite) TestOrgSessionDeleteWithoutViewOnTheDataPlane() {
	security.InitDataPlanePermissions("")
	s.allow()
	s.authz.On("GetBoundary", mock.Anything).Return(sysauthz.Boundary{Type: sysauthz.BoundaryTypeOU, OUID: "ou-1"})
	ctx := security.WithSecurityContextTest(context.Background(), security.NewSecurityContextForTest("admin",
		"ou-1", "token", []string{"org:session:delete"}, nil))

	resp, svcErr := newCapabilityService(s.authz, false).GetCapabilities(ctx)

	s.Require().Nil(svcErr)
	s.False(resp.Resources[security.ResourceTypeSession]["delete"])
	s.False(resp.Resources[security.ResourceTypeSession]["view"])
}

// The Control Plane serves no sessions, so not even the root permission may view them there.
func (s *ServiceTestSuite) TestSessionsAreNotServedOnTheControlPlane() {
	s.allow()
	s.authz.On("GetBoundary", mock.Anything).Return(sysauthz.Boundary{Type: sysauthz.BoundaryTypeDeployment})
	ctx := security.WithSecurityContextTest(context.Background(),
		security.NewSecurityContextForTest("admin", "", "token", []string{"system"}, nil))

	resp, svcErr := newCapabilityService(s.authz, false).GetCapabilities(ctx)

	s.Require().Nil(svcErr)
	s.False(resp.Resources[security.ResourceTypeSession]["view"])
	s.False(resp.Resources[security.ResourceTypeSession]["delete"])
	s.True(resp.Resources[resourceVariable]["view"], "a route the Control Plane serves is still allowed")
}

func (s *ServiceTestSuite) TestATokenNamingNoUnitMayDoNothingOnTheDataPlane() {
	security.InitDataPlanePermissions("")
	s.authz.On("GetBoundary", mock.Anything).Return(sysauthz.Boundary{Type: sysauthz.BoundaryTypeOU})
	noUnit := security.WithSecurityContextTest(context.Background(),
		security.NewSecurityContextForTest("admin", "", "token", []string{"org"}, nil))

	resp, svcErr := newCapabilityService(s.authz, false).GetCapabilities(noUnit)

	s.Require().Nil(svcErr)
	for resource, actions := range resp.Resources {
		for action, can := range actions {
			s.False(can, "%s %s", resource, action)
		}
	}
	s.authz.AssertNotCalled(s.T(), "IsActionAllowed", mock.Anything, mock.Anything, mock.Anything)
}

func (s *ServiceTestSuite) TestRoutesNeedTheirPermission() {
	s.allow()
	s.authz.On("GetBoundary", mock.Anything).Return(sysauthz.Boundary{Type: sysauthz.BoundaryTypeDeployment})
	ctx := security.WithSecurityContextTest(context.Background(),
		security.NewSecurityContextForTest("admin", "ou-1", "token", []string{"system:app", "system:gateway"}, nil))

	resp, svcErr := newCapabilityService(s.authz, false).GetCapabilities(ctx)

	s.Require().Nil(svcErr)
	s.False(resp.Resources[resourceExport]["create"])
	s.False(resp.Resources[resourceGatewaySecret]["view"])
}

func (s *ServiceTestSuite) TestReturnsTheAuthorizationError() {
	s.authz.On("IsActionAllowed", mock.Anything, mock.Anything, mock.Anything).
		Return(false, &tidcommon.InternalServerError).Once()

	resp, svcErr := newCapabilityService(s.authz, false).GetCapabilities(context.Background())

	s.Nil(resp)
	s.Equal(&tidcommon.InternalServerError, svcErr)
}
