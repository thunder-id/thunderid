// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"flag"
	"os"
	"path"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/suite"
	"gopkg.in/yaml.v3"

	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/observability"
	"github.com/thunder-id/thunderid/internal/system/utils"
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
)

// systemResourceServerID is the ID of the System resource server in the default bootstrap bundle.
const systemResourceServerID = "01900000-0000-7000-8000-000000000020"

type BootstrapCmdTestSuite struct {
	suite.Suite
}

func TestBootstrapCmdTestSuite(t *testing.T) {
	suite.Run(t, new(BootstrapCmdTestSuite))
}

func (suite *BootstrapCmdTestSuite) SetupTest() {
	suite.T().Setenv("ADMIN_USERNAME", "")
	suite.T().Setenv("ADMIN_PASSWORD", "")
	suite.T().Setenv("PUBLIC_URL", "https://localhost:8090")

	config.ResetServerRuntime()
	_ = config.InitializeServerRuntime("/tmp/test", &config.Config{})
}

func (suite *BootstrapCmdTestSuite) TearDownTest() {
	config.ResetServerRuntime()
}

func (suite *BootstrapCmdTestSuite) TestParseBootstrapOptions_FlagsWin() {
	_, err := parseBootstrapOptions("/tmp/test", []string{
		"--admin-username", "custom-admin",
		"--admin-password", "custom-password",
	})

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "custom-admin", os.Getenv("ADMIN_USERNAME"))
	assert.Equal(suite.T(), "custom-password", os.Getenv("ADMIN_PASSWORD"))
}

func (suite *BootstrapCmdTestSuite) TestParseBootstrapOptions_EnvVarsWinOverDefaults() {
	suite.T().Setenv("ADMIN_USERNAME", "env-admin")
	suite.T().Setenv("ADMIN_PASSWORD", "env-password")

	_, err := parseBootstrapOptions("/tmp/test", []string{})

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "env-admin", os.Getenv("ADMIN_USERNAME"))
	assert.Equal(suite.T(), "env-password", os.Getenv("ADMIN_PASSWORD"))
}

func (suite *BootstrapCmdTestSuite) TestParseBootstrapOptions_FailsWhenPasswordMissing() {
	_, err := parseBootstrapOptions("/tmp/test", []string{})

	assert.Error(suite.T(), err, "bootstrap must fail rather than default or generate a password itself")
}

func (suite *BootstrapCmdTestSuite) TestParseBootstrapOptions_UsernameDefaultsToAdminWhenPasswordSupplied() {
	suite.T().Setenv("ADMIN_PASSWORD", "supplied-password")

	_, err := parseBootstrapOptions("/tmp/test", []string{})

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "admin", os.Getenv("ADMIN_USERNAME"), "username should default to admin")
	assert.Equal(suite.T(), "supplied-password", os.Getenv("ADMIN_PASSWORD"))
}

func (suite *BootstrapCmdTestSuite) TestParseBootstrapOptions_FlagUsernameOnlyStillFailsWithoutPassword() {
	_, err := parseBootstrapOptions("/tmp/test", []string{"--admin-username", "custom-admin"})

	assert.Error(suite.T(), err)
}

func (suite *BootstrapCmdTestSuite) TestRunBootstrap_TearsDownAndReturnsErrorWhenPasswordMissing() {
	// Simulate `thunderid bootstrap` with no --admin-password and no ADMIN_PASSWORD, so
	// parseBootstrapOptions fails and runBootstrap must tear down and return the error
	// instead of proceeding to seed resources.
	origCmdLine := flag.CommandLine
	origObservability := observabilitySvc
	suite.T().Cleanup(func() {
		flag.CommandLine = origCmdLine
		observabilitySvc = origObservability
	})

	flag.CommandLine = flag.NewFlagSet("test", flag.ContinueOnError)
	_ = flag.CommandLine.Parse([]string{bootstrapSubcommand})

	// shutdownBootstrap tears observability down; a disabled service handles it as a no-op.
	observabilitySvc = observability.Initialize(config.GetServerRuntime().Config.Observability)

	err := runBootstrap(context.Background(), log.GetLogger(), suite.T().TempDir(), nil, nil)

	assert.Error(suite.T(), err, "runBootstrap must return an error when no admin password is supplied")
}

func (suite *BootstrapCmdTestSuite) TestBootstrap_SystemResourceServerIdentifierFollowsServerURL() {
	testCases := []struct {
		name     string
		server   engineconfig.ServerConfig
		expected string
	}{
		{
			name:     "PublicURL",
			server:   engineconfig.ServerConfig{PublicURL: "https://id.example.com", Hostname: "localhost", Port: 8090},
			expected: "https://id.example.com/mcp",
		},
		{
			name:     "HostnameAndPort",
			server:   engineconfig.ServerConfig{Hostname: "localhost", Port: 8090},
			expected: "https://localhost:8090/mcp",
		},
		{
			name:     "HTTPOnly",
			server:   engineconfig.ServerConfig{Hostname: "id.internal", Port: 9090, HTTPOnly: true},
			expected: "http://id.internal:9090/mcp",
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			suite.Equal(tc.expected, suite.bootstrapSystemResourceServerIdentifier(tc.server))
		})
	}
}

// bootstrapSystemResourceServerIdentifier resolves the default bundle under the given server config
// and returns the System resource server's identifier.
func (suite *BootstrapCmdTestSuite) bootstrapSystemResourceServerIdentifier(server engineconfig.ServerConfig) string {
	suite.T().Setenv("PUBLIC_URL", "")
	suite.T().Setenv("ADMIN_PASSWORD", "admin")
	config.ResetServerRuntime()
	suite.Require().NoError(config.InitializeServerRuntime("/tmp/test", &config.Config{Server: server}))

	opts, err := parseBootstrapOptions(".", []string{})
	suite.Require().NoError(err)

	content, err := os.ReadFile(path.Join(opts.DefaultsDir, "01-default-resources.yaml"))
	suite.Require().NoError(err)
	resolved, err := utils.SubstituteEnvironmentVariables(content)
	suite.Require().NoError(err)

	for _, document := range strings.Split(string(resolved), "\n---\n") {
		var resource struct {
			ResourceType string `yaml:"resource_type"`
			ID           string `yaml:"id"`
			Identifier   string `yaml:"identifier"`
		}
		if yaml.Unmarshal([]byte(document), &resource) != nil {
			continue
		}
		if resource.ResourceType == "resource_server" && resource.ID == systemResourceServerID {
			return resource.Identifier
		}
	}
	suite.FailNow("the default bootstrap bundle has no System resource server")
	return ""
}
