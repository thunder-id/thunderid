// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package provider

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/config"
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
)

// RedisProviderTestSuite tests the redisProvider struct methods directly.
//
// Note: initRedisProvider / GetRedisProvider / GetRedisProviderCloser rely on
// a package-level sync.Once and require a live Redis connection. Those paths
// are validated by integration tests against a real Redis server.
type RedisProviderTestSuite struct {
	suite.Suite
}

func TestRedisProviderTestSuite(t *testing.T) {
	suite.Run(t, new(RedisProviderTestSuite))
}

func (suite *RedisProviderTestSuite) TearDownTest() {
	config.ResetServerRuntime()
	redisOnce = sync.Once{}
	redisInstance = nil
	redisInitErr = nil
}

func (suite *RedisProviderTestSuite) initRuntime(runtimeTransient config.DataSource) {
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime(".", &config.Config{
		Database: config.DatabaseConfig{RuntimeTransient: runtimeTransient},
	})
	suite.Require().NoError(err)
}

func (suite *RedisProviderTestSuite) TestInitRedisProvider_NotConfigured() {
	suite.initRuntime(config.DataSource{Type: "sqlite"})

	suite.NoError(InitRedisProvider())
	suite.Nil(redisInstance)
}

func (suite *RedisProviderTestSuite) TestInitRedisProvider_UnreachableReturnsError() {
	suite.initRuntime(config.DataSource{Type: DataSourceTypeRedis, Redis: config.RedisDataSource{
		Address: "127.0.0.1:1", DialTimeoutMS: 200,
	}})

	err := InitRedisProvider()

	suite.ErrorContains(err, "failed to connect to Redis runtime store")
	suite.Nil(redisInstance)
	// The failure is kept, so a second call reports it without reconnecting.
	suite.Equal(err, InitRedisProvider())
}

func (suite *RedisProviderTestSuite) TestInitRedisProvider_InvalidTLSReturnsError() {
	suite.initRuntime(config.DataSource{Type: DataSourceTypeRedis, Redis: config.RedisDataSource{
		Address: "127.0.0.1:1",
		TLS:     engineconfig.RedisTLSConfig{Enabled: true, CAFile: "/does/not/exist.pem"},
	}})

	suite.ErrorContains(InitRedisProvider(), "invalid Redis TLS configuration")
}

func (suite *RedisProviderTestSuite) TestGetKeyPrefix() {
	p := &redisProvider{keyPrefix: "thunderid"}
	suite.Equal("thunderid", p.GetKeyPrefix())
}

func (suite *RedisProviderTestSuite) TestGetRedisClient_Nil() {
	p := &redisProvider{client: nil}
	suite.Nil(p.GetRedisClient())
}

func (suite *RedisProviderTestSuite) TestClose_NilClient_NoError() {
	// Closing when the client was never initialized should be a no-op.
	p := &redisProvider{client: nil}
	err := p.Close()
	suite.NoError(err)
}
