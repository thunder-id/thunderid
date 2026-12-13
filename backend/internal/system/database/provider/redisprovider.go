// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package provider

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/thunder-id/thunderid/internal/system/config"
	dbutils "github.com/thunder-id/thunderid/internal/system/database/utils"
	"github.com/thunder-id/thunderid/internal/system/log"
)

// DataSourceTypeRedis is the type identifier for a Redis data source.
const DataSourceTypeRedis = "redis"

// RedisProviderInterface provides a Redis client for runtime store operations.
type RedisProviderInterface interface {
	GetRedisClient() *redis.Client
	GetKeyPrefix() string
}

// RedisProviderCloser is a separate interface for closing the provider.
// Only the lifecycle manager should use this interface.
type RedisProviderCloser interface {
	Close() error
}

// redisProvider is the implementation of RedisProviderInterface.
type redisProvider struct {
	client    *redis.Client
	keyPrefix string
	mu        sync.RWMutex
}

var (
	redisInstance *redisProvider
	redisInitErr  error
	redisOnce     sync.Once
)

// initRedisProvider initializes the singleton Redis provider once, recording why it failed if it did.
func initRedisProvider() {
	redisOnce.Do(func() {
		redisInitErr = connectRedisProvider()
	})
}

// connectRedisProvider connects to the Redis runtime store when the runtime transient datasource is Redis.
func connectRedisProvider() error {
	cfg := config.GetServerRuntime().Config.Database.RuntimeTransient
	// This is a no-op when runtime.type is not "redis".
	if cfg.Type != DataSourceTypeRedis {
		return nil
	}

	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "RedisProvider"))

	r := cfg.Redis
	tlsConfig, err := dbutils.BuildRedisTLSConfig(r.TLS)
	if err != nil {
		return fmt.Errorf("invalid Redis TLS configuration: %w", err)
	}
	client := redis.NewClient(&redis.Options{
		Addr:            r.Address,
		Username:        r.Username,
		Password:        r.Password,
		DB:              r.DB,
		MaxRetries:      r.MaxRetries,
		MinRetryBackoff: time.Duration(r.MinRetryBackoffMS) * time.Millisecond,
		MaxRetryBackoff: time.Duration(r.MaxRetryBackoffMS) * time.Millisecond,
		DialTimeout:     time.Duration(r.DialTimeoutMS) * time.Millisecond,
		ReadTimeout:     time.Duration(r.ReadTimeoutMS) * time.Millisecond,
		WriteTimeout:    time.Duration(r.WriteTimeoutMS) * time.Millisecond,
		TLSConfig:       tlsConfig,
	})

	if err := client.Ping(context.Background()).Err(); err != nil {
		if closeErr := client.Close(); closeErr != nil {
			return fmt.Errorf("failed to connect to Redis runtime store: %w (close error: %w)", err, closeErr)
		}
		return fmt.Errorf("failed to connect to Redis runtime store: %w", err)
	}

	// Redis client is initialized at startup, outside any request.
	logger.Info(context.Background(), "Connected to Redis runtime store",
		log.String("address", r.Address), log.Bool("tls", tlsConfig != nil))
	redisInstance = &redisProvider{
		client:    client,
		keyPrefix: r.KeyPrefix,
	}
	return nil
}

// InitRedisProvider connects to the Redis runtime store, when the configuration uses one, and returns why
// it failed if it did. Calling it before GetRedisProvider lets the caller handle the failure; without it,
// GetRedisProvider exits the process on a failure.
func InitRedisProvider() error {
	initRedisProvider()
	return redisInitErr
}

// getRedisProviderOrExit returns the singleton Redis provider and exits the process if connecting failed.
func getRedisProviderOrExit() *redisProvider {
	initRedisProvider()
	if redisInitErr != nil {
		// Startup runs outside any request.
		log.GetLogger().With(log.String(log.LoggerKeyComponentName, "RedisProvider")).
			Fatal(context.Background(), "Failed to initialize the Redis runtime store", log.Error(redisInitErr))
	}
	return redisInstance
}

// GetRedisProvider returns the singleton Redis provider.
func GetRedisProvider() RedisProviderInterface {
	return getRedisProviderOrExit()
}

// GetRedisProviderCloser returns the Redis provider with closing capability.
func GetRedisProviderCloser() RedisProviderCloser {
	return getRedisProviderOrExit()
}

// GetRedisClient returns the underlying Redis client.
func (r *redisProvider) GetRedisClient() *redis.Client {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.client
}

// GetKeyPrefix returns the key prefix for namespacing Redis keys.
func (r *redisProvider) GetKeyPrefix() string {
	return r.keyPrefix
}

// Close closes the Redis connection. Called by the lifecycle manager on shutdown.
func (r *redisProvider) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.client != nil {
		if err := r.client.Close(); err != nil {
			return err
		}
		r.client = nil
	}
	return nil
}
