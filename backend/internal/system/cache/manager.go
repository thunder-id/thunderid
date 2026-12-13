// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package cache

import (
	"context"
	"reflect"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	dbutils "github.com/thunder-id/thunderid/internal/system/database/utils"
	"github.com/thunder-id/thunderid/internal/system/log"
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
)

// CacheManagerInterface defines the interface for managing caches.
type CacheManagerInterface interface {
	Close()
	IsEnabled() bool
	getMutex() *sync.RWMutex
	getCache(cacheKey string) (interface{}, bool)
	addCache(cacheKey string, cacheInstance interface{})
	getCacheConfig() engineconfig.CacheConfig
	getDeploymentID() string
	getRedisClient() *redis.Client
	startCleanupRoutine()
	cleanupAllCaches()
	reset()
}

// CacheManager implements the CacheManagerInterface for managing multiple caches.
type CacheManager struct {
	caches          map[string]interface{}
	mu              sync.RWMutex
	enabled         bool
	cleanupInterval time.Duration
	redisClient     *redis.Client
	cacheConfig     engineconfig.CacheConfig
	deploymentID    string
	stopCleanup     chan struct{}
	cleanupDone     chan struct{}
	stopOnce        sync.Once
}

// Cache logging is infrastructure-scoped: initialization, shutdown, background
// cleanup, construction, and eviction are not tied to any request, so
// context.Background() is used (there is no request trace ID to propagate).

// Initialize creates, configures, and returns a ready-to-use CacheManagerInterface.
func Initialize(cacheConfig engineconfig.CacheConfig, deploymentID string) CacheManagerInterface {
	// Cache infrastructure logging has no request scope, so context.Background() is used.
	ctx := context.Background()
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "CacheManager"))
	logger.Debug(ctx, "Initializing Cache Manager")

	cm := &CacheManager{
		cacheConfig:  cacheConfig,
		deploymentID: deploymentID,
		caches:       make(map[string]interface{}),
	}

	if cacheConfig.Disabled {
		logger.Debug(ctx, "Caching is disabled. Skipping initialization")
		return cm
	}

	cm.enabled = true

	if getCacheType(cacheConfig) == cacheTypeRedis {
		tlsConfig, err := dbutils.BuildRedisTLSConfig(cacheConfig.Redis.TLS)
		if err != nil {
			logger.Error(ctx, "Invalid Redis TLS configuration. Cache initialization aborted.", log.Error(err))
			cm.enabled = false
			return cm
		}
		cm.redisClient = redis.NewClient(&redis.Options{
			Addr:            cacheConfig.Redis.Address,
			Username:        cacheConfig.Redis.Username,
			Password:        cacheConfig.Redis.Password,
			DB:              cacheConfig.Redis.DB,
			MaxRetries:      cacheConfig.Redis.MaxRetries,
			MinRetryBackoff: time.Duration(cacheConfig.Redis.MinRetryBackoffMS) * time.Millisecond,
			MaxRetryBackoff: time.Duration(cacheConfig.Redis.MaxRetryBackoffMS) * time.Millisecond,
			DialTimeout:     time.Duration(cacheConfig.Redis.DialTimeoutMS) * time.Millisecond,
			ReadTimeout:     time.Duration(cacheConfig.Redis.ReadTimeoutMS) * time.Millisecond,
			WriteTimeout:    time.Duration(cacheConfig.Redis.WriteTimeoutMS) * time.Millisecond,
			TLSConfig:       tlsConfig,
		})
		if err := cm.redisClient.Ping(context.Background()).Err(); err != nil {
			logger.Error(ctx, "Failed to connect to Redis. Cache initialization aborted.", log.Error(err))
			if closeErr := cm.redisClient.Close(); closeErr != nil {
				logger.Warn(ctx, "Failed to close Redis client after ping failure", log.Error(closeErr))
			}
			cm.redisClient = nil
			cm.enabled = false
			return cm
		}
		logger.Debug(ctx, "Connected to Redis successfully",
			log.String("address", cacheConfig.Redis.Address))
	} else {
		cm.cleanupInterval = getCleanupInterval(cacheConfig)
		cm.startCleanupRoutine()
	}

	logger.Debug(ctx, "Cache Manager initialized", log.Bool("enabled", cm.enabled),
		log.Any("cleanupInterval", cm.cleanupInterval))
	return cm
}

// Close shuts down the CacheManager and releases resources.
func (cm *CacheManager) Close() {
	// Cache infrastructure logging has no request scope, so context.Background() is used.
	ctx := context.Background()
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "CacheManager"))

	cm.stopCleanupRoutine(ctx, logger)

	cm.mu.Lock()
	defer cm.mu.Unlock()

	if cm.redisClient != nil {
		if err := cm.redisClient.Close(); err != nil {
			logger.Warn(ctx, "Failed to close Redis client", log.Error(err))
		} else {
			logger.Debug(ctx, "Redis client closed")
		}
		cm.redisClient = nil
	}

	cm.caches = nil
	cm.enabled = false
}

// IsEnabled checks if the CacheManager is enabled.
func (cm *CacheManager) IsEnabled() bool {
	return cm.enabled
}

// getMutex returns the mutex for synchronizing access to the caches.
func (cm *CacheManager) getMutex() *sync.RWMutex {
	return &cm.mu
}

// getCache retrieves a cache instance by its key.
func (cm *CacheManager) getCache(cacheKey string) (interface{}, bool) {
	cacheInstance, exists := cm.caches[cacheKey]
	return cacheInstance, exists
}

// addCache adds a new cache instance to the manager.
func (cm *CacheManager) addCache(cacheKey string, cacheInstance interface{}) {
	if _, exists := cm.caches[cacheKey]; !exists {
		cm.caches[cacheKey] = cacheInstance
		// Cache infrastructure logging has no request scope, so context.Background() is used.
		log.GetLogger().Debug(context.Background(), "Cache added", log.String("cacheKey", cacheKey))
	}
}

// getCacheConfig returns the cache configuration used by the manager.
func (cm *CacheManager) getCacheConfig() engineconfig.CacheConfig {
	return cm.cacheConfig
}

// getDeploymentID returns the deployment identifier used for Redis key isolation.
func (cm *CacheManager) getDeploymentID() string {
	return cm.deploymentID
}

// getRedisClient returns the shared Redis client, or nil if Redis is not configured.
func (cm *CacheManager) getRedisClient() *redis.Client {
	return cm.redisClient
}

// startCleanupRoutine starts a background routine to clean up expired caches at regular intervals.
func (cm *CacheManager) startCleanupRoutine() {
	// Cache infrastructure logging has no request scope, so context.Background() is used.
	ctx := context.Background()
	if cm.cleanupInterval <= 0 {
		return
	}

	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "CacheManager"))
	logger.Debug(ctx, "Starting cleanup routine for caches")

	cm.stopCleanup = make(chan struct{})
	cm.cleanupDone = make(chan struct{})
	go func() {
		defer close(cm.cleanupDone)
		ticker := time.NewTicker(cm.cleanupInterval)
		defer ticker.Stop()

		for {
			select {
			case <-cm.stopCleanup:
				return
			case <-ticker.C:
				cm.cleanupAllCaches()
			}
		}
	}()

	logger.Debug(ctx, "Cleanup routine started", log.Any("interval", cm.cleanupInterval))
}

// stopCleanupRoutine stops the cleanup routine, if one is running, and waits a bounded time for a
// cleanup pass in progress to finish, so the caches are not released while it still reads them.
func (cm *CacheManager) stopCleanupRoutine(ctx context.Context, logger *log.Logger) {
	if cm.stopCleanup == nil {
		return
	}
	cm.stopOnce.Do(func() {
		close(cm.stopCleanup)
	})
	select {
	case <-cm.cleanupDone:
		logger.Debug(ctx, "Cleanup routine stopped")
	case <-time.After(cleanupStopTimeout):
		logger.Warn(ctx, "Cleanup routine did not stop in time on shutdown")
	}
}

// cleanupAllCaches cleans up expired entries in all caches.
func (cm *CacheManager) cleanupAllCaches() {
	// Cache infrastructure logging has no request scope, so context.Background() is used.
	ctx := context.Background()
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "CacheManager"))
	logger.Debug(ctx, "Cleaning up expired caches")

	for _, cacheEntry := range cm.caches {
		// Use type switch to handle different cache types
		switch cache := cacheEntry.(type) {
		case interface {
			IsEnabled() bool
			GetName() string
			CleanupExpired()
		}:
			if cache.IsEnabled() {
				logger.Debug(ctx, "Cleaning up cache", log.String("cacheName", cache.GetName()))
				cache.CleanupExpired()
			}
		default:
			logger.Warn(ctx, "Unknown cache type encountered", log.Any("type", reflect.TypeOf(cacheEntry)))
		}
	}
}

// reset resets the CacheManager and clears all state.
func (cm *CacheManager) reset() {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	cm.caches = make(map[string]interface{})
	cm.enabled = false
}

// buildRedisKeyPrefix composes the Redis key prefix with deployment ID for per-deployment isolation.
func buildRedisKeyPrefix(basePrefix, deploymentID string) string {
	if deploymentID == "" {
		return basePrefix
	}

	if basePrefix == "" {
		return deploymentID
	}

	return basePrefix + ":" + deploymentID
}

// newCache creates a new cache instance. A positive defaultTTL is how long an entry is kept when
// cache.properties sets no TTL for the cache.
func newCache[T any](cm CacheManagerInterface, cacheName string, defaultTTL time.Duration) CacheInterface[T] {
	// Cache infrastructure logging has no request scope, so context.Background() is used.
	ctx := context.Background()
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "CacheManager"),
		log.String("cacheName", cacheName))

	cacheConfig := cm.getCacheConfig()
	if cacheConfig.Disabled {
		logger.Debug(ctx, "Caching is disabled, returning empty")
		return &Cache[T]{
			enabled:   false,
			cacheName: cacheName,
			cacheImpl: nil,
		}
	}

	cacheProperty := getCacheProperty(cacheConfig, cacheName)
	if cacheProperty.TTL <= 0 && defaultTTL > 0 {
		cacheProperty.TTL = int(defaultTTL / time.Second)
	}

	if cacheProperty.Disabled {
		logger.Debug(ctx, "Individual cache is disabled, returning empty")
		return &Cache[T]{
			enabled:   false,
			cacheName: cacheName,
			cacheImpl: nil,
		}
	}

	logger.Debug(ctx, "Initializing the cache")

	var internalCache CacheInterface[T]
	switch getCacheType(cacheConfig) {
	case cacheTypeInMemory:
		internalCache = newInMemoryCache[T](
			cacheName,
			!cacheProperty.Disabled,
			cacheConfig,
			cacheProperty,
		)
	case cacheTypeRedis:
		redisClient := cm.getRedisClient()
		if redisClient == nil {
			logger.Warn(ctx, "Redis client not available, disabling cache")
			return &Cache[T]{
				enabled:   false,
				cacheName: cacheName,
				cacheImpl: nil,
			}
		} else {
			keyPrefix := buildRedisKeyPrefix(cacheConfig.Redis.KeyPrefix, cm.getDeploymentID())
			internalCache = newRedisCache[T](
				cacheName,
				!cacheProperty.Disabled,
				redisClient,
				keyPrefix,
				cacheConfig,
				cacheProperty,
			)
		}
	default:
		logger.Warn(ctx, "Unknown cache type, defaulting to in-memory cache")
		internalCache = newInMemoryCache[T](
			cacheName,
			!cacheProperty.Disabled,
			cacheConfig,
			cacheProperty,
		)
	}

	cacheInst := &Cache[T]{
		enabled:   true,
		cacheName: cacheName,
		cacheImpl: internalCache,
	}

	return cacheInst
}

// GetInMemoryCache returns a singleton in-memory cache instance for the given type and cache name.
func GetInMemoryCache[T any](cm CacheManagerInterface, cacheName string) CacheInterface[T] {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "CacheManager"))

	var t T
	typeName := reflect.TypeOf(t).String()
	cacheKey := cacheName + ":" + typeName

	cm.getMutex().RLock()
	if cache, exists := cm.getCache(cacheKey); exists {
		cm.getMutex().RUnlock()
		if retCache, ok := cache.(CacheInterface[T]); ok {
			return retCache
		}
	} else {
		cm.getMutex().RUnlock()
	}

	cm.getMutex().Lock()
	defer cm.getMutex().Unlock()

	if cache, exists := cm.getCache(cacheKey); exists {
		if retCache, ok := cache.(CacheInterface[T]); ok {
			return retCache
		}
	}

	// Cache construction is infrastructure-scoped, not tied to a request.
	logger.Debug(context.Background(), "Creating new in-memory cache",
		log.String("cacheName", cacheName), log.String("type", typeName))

	cacheConfig := cm.getCacheConfig()
	cacheProperty := getCacheProperty(cacheConfig, cacheName)

	var internalCache CacheInterface[T]
	if cacheConfig.Disabled || cacheProperty.Disabled {
		internalCache = &inMemoryCache[T]{name: cacheName, enabled: false}
	} else {
		internalCache = newInMemoryCache[T](cacheName, true, cacheConfig, cacheProperty)
	}

	newCacheInst := &Cache[T]{
		enabled:   !cacheConfig.Disabled && !cacheProperty.Disabled,
		cacheName: cacheName,
		cacheImpl: internalCache,
	}
	cm.addCache(cacheKey, newCacheInst)
	return newCacheInst
}

// GetCache returns a singleton cache instance for the given type and cache name.
func GetCache[T any](cm CacheManagerInterface, cacheName string) CacheInterface[T] {
	return getCache[T](cm, cacheName, 0)
}

// GetCacheWithTTL returns a singleton cache instance for the given type and cache name, whose entries are
// kept for ttl unless cache.properties sets a TTL for the cache.
func GetCacheWithTTL[T any](cm CacheManagerInterface, cacheName string, ttl time.Duration) CacheInterface[T] {
	return getCache[T](cm, cacheName, ttl)
}

// getCache returns the singleton cache instance for the given type and cache name, creating it with
// defaultTTL as its TTL when cache.properties sets none.
func getCache[T any](cm CacheManagerInterface, cacheName string, defaultTTL time.Duration) CacheInterface[T] {
	// Cache infrastructure logging has no request scope, so context.Background() is used.
	ctx := context.Background()
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "CacheManager"))

	// Create unique key for the cache
	var t T
	typeName := reflect.TypeOf(t).String()
	cacheKey := cacheName + ":" + typeName

	// First try to get from the map
	cm.getMutex().RLock()
	if cache, exists := cm.getCache(cacheKey); exists {
		cm.getMutex().RUnlock()
		if retCache, ok := cache.(CacheInterface[T]); ok {
			return retCache
		}
		logger.Warn(ctx, "Type mismatch for cache", log.String("cacheName", cacheName),
			log.String("expectedType", typeName), log.String("actualType", reflect.TypeOf(cache).String()))

		return nil
	}
	cm.getMutex().RUnlock()

	// Acquire write lock to create a new cache
	cm.getMutex().Lock()
	defer cm.getMutex().Unlock()

	if cache, exists := cm.getCache(cacheKey); exists {
		if retCache, ok := cache.(CacheInterface[T]); ok {
			return retCache
		}
		logger.Warn(ctx, "Type mismatch for cache", log.String("cacheName", cacheName),
			log.String("expectedType", typeName), log.String("actualType", reflect.TypeOf(cache).String()))

		return nil
	}

	// Create a new cache
	logger.Debug(ctx, "Creating new cache", log.String("cacheName", cacheName), log.String("type", typeName))
	newCacheInst := newCache[T](cm, cacheName, defaultTTL)
	cm.addCache(cacheKey, newCacheInst)

	return newCacheInst
}

// getCacheType retrieves the cache type from the configuration.
func getCacheType(cacheConfig engineconfig.CacheConfig) cacheType {
	if cacheConfig.Type == "" {
		return cacheTypeInMemory
	}
	switch cacheConfig.Type {
	case string(cacheTypeInMemory):
		return cacheTypeInMemory
	case string(cacheTypeRedis):
		return cacheTypeRedis
	default:
		// Cache infrastructure logging has no request scope, so context.Background() is used.
		log.GetLogger().Warn(context.Background(), "Unknown cache type, defaulting to in-memory cache")
		return cacheTypeInMemory
	}
}

// getCacheProperty retrieves the cache property for the specified cache name.
func getCacheProperty(cacheConfig engineconfig.CacheConfig, cacheName string) engineconfig.CacheProperty {
	for _, property := range cacheConfig.Properties {
		if property.Name == cacheName {
			return property
		}
	}
	return engineconfig.CacheProperty{}
}

// getCleanupInterval retrieves the cleanup interval from the cache configuration.
func getCleanupInterval(cacheConfig engineconfig.CacheConfig) time.Duration {
	cleanupIntervalInt := cacheConfig.CleanupInterval
	return time.Duration(cleanupIntervalInt) * time.Second
}
