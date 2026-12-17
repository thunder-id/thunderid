// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package resource

import (
	"context"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/serverconfig"
	"github.com/thunder-id/thunderid/internal/system/resourcedependency"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/tests/mocks/serverconfigmock"
)

type DefaultResourceServerDependencyTestSuite struct {
	suite.Suite
	configService *serverconfigmock.ServerConfigServiceMock
	provider      *defaultResourceServerDependencyProvider
}

func TestDefaultResourceServerDependencyTestSuite(t *testing.T) {
	suite.Run(t, new(DefaultResourceServerDependencyTestSuite))
}

func (suite *DefaultResourceServerDependencyTestSuite) SetupTest() {
	suite.configService = serverconfigmock.NewServerConfigServiceMock(suite.T())
	suite.provider = NewDefaultResourceServerDependencyProvider(
		suite.configService).(*defaultResourceServerDependencyProvider)
}

// withDefault makes the default resource server section hold the given declared and runtime layers.
func (suite *DefaultResourceServerDependencyTestSuite) withDefault(readOnly, writable string) {
	suite.configService.On("GetConfig", mock.Anything, serverconfig.ConfigNameDefaultResourceServer).
		Return(serverconfig.ServerConfigLayers{
			ReadOnly: DefaultResourceServerConfig{ResourceServerID: readOnly},
			Writable: DefaultResourceServerConfig{ResourceServerID: writable},
		}, nil)
}

// expectClear expects the clear of rs-1 and runs its updater on a stored setting that names stored.
func (suite *DefaultResourceServerDependencyTestSuite) expectClear(stored string) {
	suite.configService.On("UpdateConfig", mock.Anything, serverconfig.ConfigNameDefaultResourceServer,
		clearing("rs-1")).
		Run(func(args mock.Arguments) {
			updater := args.Get(2).(serverconfig.ConfigUpdater)
			_, _ = updater.Update(DefaultResourceServerConfig{ResourceServerID: stored})
		}).Return(nil).Once()
}

// clearing matches the updater that clears the default resource server setting for the resource server id.
func clearing(id string) any {
	return mock.MatchedBy(func(updater serverconfig.ConfigUpdater) bool {
		clear, ok := updater.(*clearDefaultResourceServer)
		return ok && clear.resourceServerID == id
	})
}

func (suite *DefaultResourceServerDependencyTestSuite) TestNewProviderRequiresServerConfigService() {
	suite.Panics(func() { NewDefaultResourceServerDependencyProvider(nil) })
}

func (suite *DefaultResourceServerDependencyTestSuite) TestGetResourceDependencies() {
	tests := []struct {
		name         string
		readOnly     string
		writable     string
		wantBehavior string
	}{
		{name: "runtime default names the resource server", writable: "rs-1",
			wantBehavior: resourcedependency.BehaviorCascade},
		{name: "declared default names the resource server", readOnly: "rs-1",
			wantBehavior: resourcedependency.BehaviorRestrict},
		{name: "declared and runtime defaults name the resource server", readOnly: "rs-1", writable: "rs-1",
			wantBehavior: resourcedependency.BehaviorRestrict},
		{name: "runtime default names another resource server", writable: "rs-2"},
		{name: "declared default names another resource server", readOnly: "rs-2"},
		{name: "runtime default is hidden behind a declared one", readOnly: "rs-2", writable: "rs-1"},
		{name: "no default is set"},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			suite.SetupTest()
			suite.withDefault(tc.readOnly, tc.writable)

			deps, err := suite.provider.GetResourceDependencies(
				context.Background(), resourcedependency.ResourceTypeResourceServer, "rs-1")

			suite.Require().NoError(err)
			if tc.wantBehavior == "" {
				suite.Empty(deps)
				return
			}
			suite.Equal([]resourcedependency.ResourceDependency{{
				ResourceType:     resourcedependency.ResourceTypeServerConfig,
				ID:               string(serverconfig.ConfigNameDefaultResourceServer),
				DisplayName:      string(serverconfig.ConfigNameDefaultResourceServer),
				BehaviorOnDelete: tc.wantBehavior,
			}}, deps)
		})
	}
}

func (suite *DefaultResourceServerDependencyTestSuite) TestGetResourceDependencies_OtherResourceType() {
	deps, err := suite.provider.GetResourceDependencies(
		context.Background(), resourcedependency.ResourceTypeResource, "rs-1")

	suite.NoError(err)
	suite.Empty(deps)
}

func (suite *DefaultResourceServerDependencyTestSuite) TestGetResourceDependencies_ReadFailure() {
	suite.configService.On("GetConfig", mock.Anything, serverconfig.ConfigNameDefaultResourceServer).
		Return(serverconfig.ServerConfigLayers{}, &tidcommon.InternalServerError)

	deps, err := suite.provider.GetResourceDependencies(
		context.Background(), resourcedependency.ResourceTypeResourceServer, "rs-1")

	suite.Error(err)
	suite.Nil(deps)
}

func (suite *DefaultResourceServerDependencyTestSuite) TestCascadeDeleteDependencies_ClearsTheRuntimeDefault() {
	suite.withDefault("", "rs-1")
	suite.expectClear("rs-1")

	cleared, err := suite.provider.CascadeDeleteDependencies(
		context.Background(), resourcedependency.ResourceTypeResourceServer, "rs-1")

	suite.NoError(err)
	suite.Equal(1, cleared)
}

// Deleting a resource server the setting does not name leaves the setting unwritten.
func (suite *DefaultResourceServerDependencyTestSuite) TestCascadeDeleteDependencies_LeavesAnotherDefaultUnwritten() {
	tests := []struct {
		name     string
		readOnly string
		writable string
	}{
		{name: "runtime default names another resource server", writable: "rs-2"},
		{name: "no default is set"},
		{name: "declared default locks the setting", readOnly: "rs-2", writable: "rs-1"},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			suite.SetupTest()
			suite.withDefault(tc.readOnly, tc.writable)

			cleared, err := suite.provider.CascadeDeleteDependencies(
				context.Background(), resourcedependency.ResourceTypeResourceServer, "rs-1")

			suite.NoError(err)
			suite.Zero(cleared)
			suite.configService.AssertNotCalled(suite.T(), "UpdateConfig", mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

// A default changed to another resource server after the read is kept by the conditional update.
func (suite *DefaultResourceServerDependencyTestSuite) TestCascadeDeleteDependencies_KeepsANewerDefault() {
	suite.withDefault("", "rs-1")
	suite.expectClear("rs-2")

	cleared, err := suite.provider.CascadeDeleteDependencies(
		context.Background(), resourcedependency.ResourceTypeResourceServer, "rs-1")

	suite.NoError(err)
	suite.Zero(cleared)
}

func (suite *DefaultResourceServerDependencyTestSuite) TestCascadeDeleteDependencies_UpdateFailure() {
	suite.withDefault("", "rs-1")
	suite.configService.On("UpdateConfig", mock.Anything, serverconfig.ConfigNameDefaultResourceServer,
		clearing("rs-1")).Return(&serverconfig.ErrorConfigWriteConflict).Once()

	cleared, err := suite.provider.CascadeDeleteDependencies(
		context.Background(), resourcedependency.ResourceTypeResourceServer, "rs-1")

	suite.Error(err)
	suite.Zero(cleared)
}

func (suite *DefaultResourceServerDependencyTestSuite) TestCascadeDeleteDependencies_ReadFailure() {
	suite.configService.On("GetConfig", mock.Anything, serverconfig.ConfigNameDefaultResourceServer).
		Return(serverconfig.ServerConfigLayers{}, &tidcommon.InternalServerError)

	cleared, err := suite.provider.CascadeDeleteDependencies(
		context.Background(), resourcedependency.ResourceTypeResourceServer, "rs-1")

	suite.Error(err)
	suite.Zero(cleared)
}

func (suite *DefaultResourceServerDependencyTestSuite) TestCascadeDeleteDependencies_OtherResourceType() {
	cleared, err := suite.provider.CascadeDeleteDependencies(
		context.Background(), resourcedependency.ResourceTypeResource, "rs-1")

	suite.NoError(err)
	suite.Zero(cleared)
}

func (suite *DefaultResourceServerDependencyTestSuite) TestClearDefaultResourceServerEmptiesTheServerItNames() {
	updater := &clearDefaultResourceServer{resourceServerID: "rs-1"}

	cleared, err := updater.Update(DefaultResourceServerConfig{ResourceServerID: "rs-1"})

	suite.NoError(err)
	suite.Equal(DefaultResourceServerConfig{}, cleared)
	suite.True(updater.cleared)
}

func (suite *DefaultResourceServerDependencyTestSuite) TestClearDefaultResourceServerKeepsAnotherDefault() {
	updater := &clearDefaultResourceServer{resourceServerID: "rs-1"}

	kept, err := updater.Update(DefaultResourceServerConfig{ResourceServerID: "rs-2"})

	suite.NoError(err)
	suite.Equal(DefaultResourceServerConfig{ResourceServerID: "rs-2"}, kept)
	suite.False(updater.cleared)
}

func (suite *DefaultResourceServerDependencyTestSuite) TestClearDefaultResourceServerRejectsAnotherSectionType() {
	_, err := (&clearDefaultResourceServer{resourceServerID: "rs-1"}).Update("unexpected")

	suite.Error(err)
}
