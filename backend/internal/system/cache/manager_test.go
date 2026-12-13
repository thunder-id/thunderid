// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package cache

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/config"
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
)

type TestString string
type TestInt int

type CacheManagerTestSuite struct {
	suite.Suite
}

func TestCacheManagerSuite(t *testing.T) {
	suite.Run(t, new(CacheManagerTestSuite))
}

func (suite *CacheManagerTestSuite) SetupSuite() {
	mockConfig := &config.Config{
		Cache: engineconfig.CacheConfig{
			Disabled: true, // Disable cache globally for tests
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/test/thunderid/home", mockConfig)
	if err != nil {
		suite.T().Fatal("Failed to initialize server runtime:", err)
	}
}

func (suite *CacheManagerTestSuite) TearDownSuite() {
	config.ResetServerRuntime()
}

func (suite *CacheManagerTestSuite) TestInitialize() {
	t := suite.T()

	manager := Initialize(engineconfig.CacheConfig{Disabled: true}, "test-deployment")
	assert.NotNil(t, manager, "Cache manager should not be nil")
	assert.IsType(t, &CacheManager{}, manager, "Cache manager should be of type *CacheManager")
}

func (suite *CacheManagerTestSuite) TestInitializeWithCacheConfig() {
	t := suite.T()

	tests := []struct {
		name              string
		cacheConfig       engineconfig.CacheConfig
		expectEnabled     bool
		expectCleanupSecs int
	}{
		{
			name:          "returns disabled manager when cache is disabled",
			cacheConfig:   engineconfig.CacheConfig{Disabled: true},
			expectEnabled: false,
		},
		{
			name: "enables in-memory manager with configured cleanup interval",
			cacheConfig: engineconfig.CacheConfig{
				Disabled:        false,
				Type:            "inmemory",
				CleanupInterval: 60,
			},
			expectEnabled:     true,
			expectCleanupSecs: 60,
		},
		{
			name: "defaults to in-memory when cache type is empty",
			cacheConfig: engineconfig.CacheConfig{
				Disabled:        false,
				CleanupInterval: 30,
			},
			expectEnabled:     true,
			expectCleanupSecs: 30,
		},
		{
			name: "disables manager when redis connection fails",
			cacheConfig: engineconfig.CacheConfig{
				Disabled: false,
				Type:     "redis",
				Redis: engineconfig.RedisConfig{
					Address:        "127.0.0.1:1",
					DialTimeoutMS:  100,
					ReadTimeoutMS:  100,
					WriteTimeoutMS: 100,
				},
			},
			expectEnabled: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			manager := Initialize(tt.cacheConfig, "test-deployment").(*CacheManager)

			assert.Equal(t, tt.expectEnabled, manager.IsEnabled())
			if tt.expectEnabled {
				assert.Equal(t, time.Duration(tt.expectCleanupSecs)*time.Second, manager.cleanupInterval)
				assert.Nil(t, manager.redisClient)
			} else {
				assert.Nil(t, manager.redisClient)
			}
		})
	}
}

func (suite *CacheManagerTestSuite) TestCacheManagerInit() {
	t := suite.T()

	manager := Initialize(engineconfig.CacheConfig{Disabled: true}, "test-deployment")
	assert.False(t, manager.IsEnabled(), "Cache should be disabled")

	enabledCacheConfig := engineconfig.CacheConfig{
		Disabled:        false,
		Size:            1000,
		TTL:             3600,
		EvictionPolicy:  "LRU",
		CleanupInterval: 60,
	}

	manager = Initialize(enabledCacheConfig, "test-deployment")
	assert.True(t, manager.IsEnabled(), "Cache should be enabled")
	assert.Equal(t, time.Duration(60)*time.Second, manager.(*CacheManager).cleanupInterval,
		"Cleanup interval should be set")
}

func (suite *CacheManagerTestSuite) TestGetMutex() {
	t := suite.T()

	manager := &CacheManager{
		caches: make(map[string]interface{}),
	}

	// Verify getMutex returns the expected mutex
	mu := manager.getMutex()
	assert.NotNil(t, mu, "getMutex should return a non-nil mutex")
	assert.IsType(t, &sync.RWMutex{}, mu, "getMutex should return a pointer to sync.RWMutex")
}

func (suite *CacheManagerTestSuite) TestAddAndGetCache() {
	t := suite.T()

	manager := &CacheManager{
		caches: make(map[string]interface{}),
	}

	// Test adding a cache
	mockCache := NewCacheInterfaceMock[any](t)
	cacheKey := "testCacheKey"

	manager.addCache(cacheKey, mockCache)

	// Verify it was added
	cacheInstance, exists := manager.getCache(cacheKey)
	assert.True(t, exists, "Cache should exist after adding")
	assert.Same(t, mockCache, cacheInstance, "Should return the same cache instance")

	// Add the same cache again (should be a no-op)
	manager.addCache(cacheKey, mockCache)

	// Test getting a non-existent cache
	_, exists = manager.getCache("nonExistentKey")
	assert.False(t, exists, "Non-existent cache should return false")
}

func (suite *CacheManagerTestSuite) TestGetCache() {
	t := suite.T()

	manager := Initialize(config.GetServerRuntime().Config.Cache, "test-deployment")
	cacheName := "testCache"
	cache1 := GetCache[string](manager, cacheName)
	assert.NotNil(t, cache1, "Cache should not be nil")

	cache2 := GetCache[string](manager, cacheName)
	assert.Same(t, cache1, cache2, "GetCache should return the same instance for the same type and name")

	differentCacheName := "anotherCache"
	cache3 := GetCache[string](manager, differentCacheName)
	assert.NotNil(t, cache3, "Cache should not be nil")
	assert.NotSame(t, cache1, cache3, "Different cache names should create different caches")
}

func (suite *CacheManagerTestSuite) TestGetCacheWithTTL() {
	t := suite.T()

	ttlConfig := config.Config{
		Cache: engineconfig.CacheConfig{
			Type: "inmemory",
			Size: 10,
			TTL:  3600,
			Properties: []engineconfig.CacheProperty{
				{Name: "configuredTTLCache", TTL: 120},
			},
		},
	}
	config.ResetServerRuntime()
	assert.NoError(t, config.InitializeServerRuntime("/test/thunderid/home", &ttlConfig))
	manager := Initialize(config.GetServerRuntime().Config.Cache, "test-deployment")

	defaulted := GetCacheWithTTL[string](manager, "defaultTTLCache", 30*time.Second)
	assert.Equal(t, 30*time.Second, inMemoryTTL(t, defaulted), "the caller's TTL applies when none is configured")

	configured := GetCacheWithTTL[string](manager, "configuredTTLCache", 30*time.Second)
	assert.Equal(t, 120*time.Second, inMemoryTTL(t, configured), "a configured TTL wins over the caller's")

	plain := GetCache[string](manager, "plainCache")
	assert.Equal(t, time.Hour, inMemoryTTL(t, plain), "without either, the cache-wide TTL applies")
}

// inMemoryTTL returns how long the in-memory cache behind c keeps an entry.
func inMemoryTTL(t *testing.T, c CacheInterface[string]) time.Duration {
	t.Helper()
	wrapper, ok := c.(*Cache[string])
	if !ok {
		t.Fatalf("unexpected cache type %T", c)
	}
	impl, ok := wrapper.cacheImpl.(*inMemoryCache[string])
	if !ok {
		t.Fatalf("unexpected cache implementation %T", wrapper.cacheImpl)
	}
	return impl.ttl
}

func (suite *CacheManagerTestSuite) TestGetCacheMultipleTypes() {
	t := suite.T()

	manager := Initialize(config.GetServerRuntime().Config.Cache, "test-deployment")
	cacheName := "testMultiTypeCache"

	cacheString := GetCache[string](manager, cacheName)
	cacheInt := GetCache[int](manager, cacheName)
	cacheTestString := GetCache[TestString](manager, cacheName)
	cacheTestInt := GetCache[TestInt](manager, cacheName)

	assert.NotNil(t, cacheString, "String cache should not be nil")
	assert.NotNil(t, cacheInt, "Int cache should not be nil")
	assert.NotNil(t, cacheTestString, "TestString cache should not be nil")
	assert.NotNil(t, cacheTestInt, "TestInt cache should not be nil")

	assert.NotSame(t, cacheString, cacheInt, "Different types should create different caches")
	assert.NotSame(t, cacheString, cacheTestString, "Different types should create different caches")
	assert.NotSame(t, cacheInt, cacheTestInt, "Different types should create different caches")
	assert.NotSame(t, cacheTestString, cacheTestInt, "Different types should create different caches")

	cacheStringSame := GetCache[string](manager, cacheName)
	assert.Same(t, cacheString, cacheStringSame, "Same type and name should return the same cache")
}

func (suite *CacheManagerTestSuite) TestResetCacheManager() {
	t := suite.T()

	manager := Initialize(config.GetServerRuntime().Config.Cache, "test-deployment").(*CacheManager)
	cacheName := "testResetCache"
	cm := GetCache[string](manager, cacheName)
	assert.NotNil(t, cm, "Cache should not be nil")
	assert.NotEmpty(t, manager.caches, "Cache map should not be empty after creating a cache")

	manager.reset()
	assert.Empty(t, manager.caches, "Cache map should be empty after reset")

	cmNew := GetCache[string](manager, cacheName)
	assert.NotNil(t, cmNew, "New cache should not be nil")
	assert.NotSame(t, cm, cmNew, "After reset, should get a new cache instance")
}

func (suite *CacheManagerTestSuite) TestCleanupAllCaches() {
	t := suite.T()

	// Create mock caches
	cacheName1 := "testCleanupCache1"
	cacheName2 := "testCleanupCache2"

	mockCache1 := NewCacheInterfaceMock[any](t)
	mockCache1.EXPECT().IsEnabled().Return(true)
	mockCache1.EXPECT().GetName().Return(cacheName1)
	mockCache1.EXPECT().CleanupExpired().Once()

	mockCache2 := NewCacheInterfaceMock[any](t)
	mockCache2.EXPECT().IsEnabled().Return(true)
	mockCache2.EXPECT().GetName().Return(cacheName2)
	mockCache2.EXPECT().CleanupExpired().Once()

	// Add mocks to the manager
	manager := &CacheManager{
		caches: make(map[string]interface{}),
	}
	manager.caches["testkey1"] = mockCache1
	manager.caches["testkey2"] = mockCache2

	// Call cleanupAllCaches
	manager.cleanupAllCaches()

	// Assertions are handled by the mock expectations
}

func (suite *CacheManagerTestSuite) TestConcurrentAccess() {
	t := suite.T()

	// Setup enabled config
	enabledConfig := &config.Config{
		Cache: engineconfig.CacheConfig{
			Disabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/test/thunderid/home", enabledConfig)
	assert.NoError(t, err)

	cm := Initialize(config.GetServerRuntime().Config.Cache, "test-deployment")

	// Number of goroutines to use
	numGoroutines := 10
	done := make(chan bool, numGoroutines)
	var wg sync.WaitGroup
	wg.Add(numGoroutines)

	// Create multiple caches concurrently
	for i := 0; i < numGoroutines; i++ {
		go func(index int) {
			defer wg.Done()
			// Use different cache names to avoid collisions
			cacheName := fmt.Sprintf("concurrentCache%c", 'A'+index)
			cache := GetCache[string](cm, cacheName)
			assert.NotNil(t, cache, "Cache should not be nil even with concurrent access")
			done <- true
		}(i)
	}

	// Wait for all goroutines to complete
	wg.Wait()
	close(done)

	// Count completed goroutines
	completedCount := 0
	for range done {
		completedCount++
	}

	// Verify all goroutines completed successfully
	assert.Equal(t, numGoroutines, completedCount, "All goroutines should complete successfully")

	// Verify manager has the expected number of entries
	assert.Equal(t, numGoroutines, len(cm.(*CacheManager).caches), "Cache map should have an entry for each goroutine")
}

func (suite *CacheManagerTestSuite) TestTypeMismatch() {
	t := suite.T()

	cacheName := "typeMismatchCache"
	manager := Initialize(config.GetServerRuntime().Config.Cache, "test-deployment").(*CacheManager)

	var mockCache interface{} = &Cache[int]{} // Int type
	typeName := "string"
	cacheKey := cacheName + ":" + typeName

	manager.mu.Lock()
	manager.caches[cacheKey] = mockCache
	manager.mu.Unlock()

	cache := GetCache[string](manager, cacheName)
	assert.Nil(t, cache, "Should return nil when there's a type mismatch")
}

func (suite *CacheManagerTestSuite) TestNewCache() {
	t := suite.T()

	// Save and restore original config
	originalConfig := config.GetServerRuntime().Config
	defer func() {
		// Reset config to original
		config.ResetServerRuntime()
		err := config.InitializeServerRuntime("/test/thunderid/home", &originalConfig)
		assert.NoError(t, err)
	}()

	// Test 1: Test with cache globally disabled
	disabledConfig := config.Config{
		Cache: engineconfig.CacheConfig{
			Disabled: true,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/test/thunderid/home", &disabledConfig)
	assert.NoError(t, err)

	cache1 := newCache[string](
		Initialize(config.GetServerRuntime().Config.Cache, "test-deployment"),
		"testDisabledCache", 0,
	)
	assert.NotNil(t, cache1)
	assert.False(t, cache1.IsEnabled())

	// Test 2: Test with specific cache disabled
	enabledConfig := config.Config{
		Cache: engineconfig.CacheConfig{
			Disabled: false,
			Properties: []engineconfig.CacheProperty{
				{
					Name:     "testSpecificDisabledCache",
					Disabled: true,
				},
			},
		},
	}
	config.ResetServerRuntime()
	err = config.InitializeServerRuntime("/test/thunderid/home", &enabledConfig)
	assert.NoError(t, err)

	cache2 := newCache[string](
		Initialize(config.GetServerRuntime().Config.Cache, "test-deployment"),
		"testSpecificDisabledCache", 0,
	)
	assert.NotNil(t, cache2)
	assert.False(t, cache2.IsEnabled())

	// Test 3: Test with in-memory cache type
	inMemConfig := config.Config{
		Cache: engineconfig.CacheConfig{
			Disabled: false,
			Type:     "inmemory",
			Properties: []engineconfig.CacheProperty{
				{
					Name: "testInMemCache",
					Size: 100,
					TTL:  300,
				},
			},
		},
	}
	config.ResetServerRuntime()
	err = config.InitializeServerRuntime("/test/thunderid/home", &inMemConfig)
	assert.NoError(t, err)

	cache3 := newCache[string](Initialize(config.GetServerRuntime().Config.Cache, "test-deployment"),
		"testInMemCache", 0)
	assert.NotNil(t, cache3)
	assert.True(t, cache3.IsEnabled())

	// Test 4: Test with unknown cache type
	unknownTypeConfig := config.Config{
		Cache: engineconfig.CacheConfig{
			Disabled: false,
			Type:     "unknown-type",
		},
	}
	config.ResetServerRuntime()
	err = config.InitializeServerRuntime("/test/thunderid/home", &unknownTypeConfig)
	assert.NoError(t, err)

	cache4 := newCache[string](
		Initialize(config.GetServerRuntime().Config.Cache, "test-deployment"),
		"testUnknownTypeCache", 0,
	)
	assert.NotNil(t, cache4)
	assert.True(t, cache4.IsEnabled())
}

func (suite *CacheManagerTestSuite) TestGetCleanupInterval() {
	t := suite.T()
	config := engineconfig.CacheConfig{
		CleanupInterval: 120,
	}
	interval := getCleanupInterval(config)
	assert.Equal(t, time.Duration(120)*time.Second, interval, "Should use configured cleanup interval")
}

func (suite *CacheManagerTestSuite) TestCacheManagerAccessors() {
	t := suite.T()

	client := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1"})
	manager := &CacheManager{
		caches:       make(map[string]interface{}),
		cacheConfig:  engineconfig.CacheConfig{Disabled: false},
		deploymentID: "deployment-test",
		redisClient:  client,
	}

	assert.Equal(t, "deployment-test", manager.getDeploymentID())
	assert.Same(t, client, manager.getRedisClient())
}

func (suite *CacheManagerTestSuite) TestBuildRedisKeyPrefix() {
	t := suite.T()

	// Preserve runtime config because this test mutates the global runtime singleton.
	originalConfig := config.GetServerRuntime().Config
	defer func() {
		config.ResetServerRuntime()
		err := config.InitializeServerRuntime("/test/thunderid/home", &originalConfig)
		assert.NoError(t, err)
	}()

	testCases := []struct {
		name         string
		basePrefix   string
		deploymentID string
		expected     string
	}{
		{
			name:         "both basePrefix and deploymentID",
			basePrefix:   "thunderid",
			deploymentID: "deployment-1",
			expected:     "thunderid:deployment-1",
		},
		{
			name:         "only deploymentID",
			basePrefix:   "",
			deploymentID: "deployment-1",
			expected:     "deployment-1",
		},
		{
			name:         "only basePrefix",
			basePrefix:   "thunderid",
			deploymentID: "",
			expected:     "thunderid",
		},
		{
			name:         "both empty",
			basePrefix:   "",
			deploymentID: "",
			expected:     "",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := originalConfig
			cfg.Server.Identifier = tc.deploymentID
			config.ResetServerRuntime()
			err := config.InitializeServerRuntime("/test/thunderid/home", &cfg)
			assert.NoError(t, err)

			result := buildRedisKeyPrefix(tc.basePrefix, tc.deploymentID)
			assert.Equal(t, tc.expected, result)
		})
	}
}

func (suite *CacheManagerTestSuite) TestStartCleanupRoutine() {
	t := suite.T()

	// Create a manager with short cleanup interval
	manager := &CacheManager{
		caches:          make(map[string]interface{}),
		enabled:         true,
		cleanupInterval: 50 * time.Millisecond,
	}

	// Create a mock cache
	mockCache := NewCacheInterfaceMock[any](t)
	mockCache.EXPECT().IsEnabled().Return(true).Maybe()
	mockCache.EXPECT().GetName().Return("testCache").Maybe()
	mockCache.EXPECT().CleanupExpired().Maybe()

	// Add mock to manager
	manager.caches["testkey"] = mockCache

	// Start cleanup routine
	manager.startCleanupRoutine()

	// Sleep to allow cleanup to run
	time.Sleep(100 * time.Millisecond)

	// No assertion needed as we're just testing that it doesn't crash
	// The mock is configured with Maybe() since we can't predict exactly how many times
	// the cleanup routine will execute in the short time window
}

func (suite *CacheManagerTestSuite) TestCloseStopsCleanupRoutine() {
	manager := &CacheManager{
		caches:          make(map[string]interface{}),
		enabled:         true,
		cleanupInterval: 10 * time.Millisecond,
	}
	manager.startCleanupRoutine()

	manager.Close()

	select {
	case <-manager.cleanupDone:
	case <-time.After(time.Second):
		suite.Fail("cleanup routine still running after Close")
	}
	suite.Nil(manager.caches)
	suite.False(manager.IsEnabled())
}

func (suite *CacheManagerTestSuite) TestCloseTwiceAfterCleanupRoutine() {
	manager := &CacheManager{
		caches:          make(map[string]interface{}),
		enabled:         true,
		cleanupInterval: 10 * time.Millisecond,
	}
	manager.startCleanupRoutine()

	suite.NotPanics(func() {
		manager.Close()
		manager.Close()
	})
}

func (suite *CacheManagerTestSuite) TestCloseWithoutCleanupRoutine() {
	manager := &CacheManager{caches: make(map[string]interface{}), enabled: true}

	suite.NotPanics(manager.Close)
	suite.Nil(manager.cleanupDone)
}
