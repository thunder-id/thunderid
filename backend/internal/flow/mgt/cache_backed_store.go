// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package flowmgt

import (
	"context"
	"errors"

	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/thunder-id/thunderid/internal/system/cache"
	"github.com/thunder-id/thunderid/internal/system/log"
)

const cacheBackedStoreLoggerComponentName = "CacheBackedFlowStore"

// cacheBackedFlowStore is the implementation of flowStoreInterface that uses caching.
type cacheBackedFlowStore struct {
	flowByIDCache     cache.CacheInterface[*providers.CompleteFlowDefinition]
	flowByHandleCache cache.CacheInterface[*providers.CompleteFlowDefinition]
	store             flowStoreInterface
	logger            *log.Logger
}

// newCacheBackedFlowStore creates a new instance of cacheBackedFlowStore.
func newCacheBackedFlowStore(
	flowByIDCache cache.CacheInterface[*providers.CompleteFlowDefinition],
	flowByHandleCache cache.CacheInterface[*providers.CompleteFlowDefinition],
) (flowStoreInterface, providers.Transactioner, error) {
	store, transactioner, err := newFlowStore()
	if err != nil {
		return nil, nil, err
	}
	return &cacheBackedFlowStore{
		flowByIDCache:     flowByIDCache,
		flowByHandleCache: flowByHandleCache,
		store:             store,
		logger: log.GetLogger().With(
			log.String(log.LoggerKeyComponentName, cacheBackedStoreLoggerComponentName)),
	}, transactioner, nil
}

// ListFlows retrieves a paginated list of flow definitions.
// Note: List operations are not cached as they can vary by parameters and change frequently.
func (s *cacheBackedFlowStore) ListFlows(ctx context.Context, limit, offset int, flowType string) (
	[]BasicFlowDefinition, int, error) {
	return s.store.ListFlows(ctx, limit, offset, flowType)
}

// ListFlowsOutsideProjects lists one page of the flows that belong to no project. Like ListFlows, it is not cached.
func (s *cacheBackedFlowStore) ListFlowsOutsideProjects(ctx context.Context, limit, offset int, flowType string) (
	[]BasicFlowDefinition, int, error) {
	return s.store.ListFlowsOutsideProjects(ctx, limit, offset, flowType)
}

// ListFlowsByOU lists one page of the flows an organization unit owns. Like ListFlows, it is not cached.
func (s *cacheBackedFlowStore) ListFlowsByOU(ctx context.Context, ouID string, limit, offset int, flowType string) (
	[]BasicFlowDefinition, int, error) {
	return s.store.ListFlowsByOU(ctx, ouID, limit, offset, flowType)
}

// ListFlowsByProject lists one page of the flows of a project. Like ListFlows, it is not cached.
func (s *cacheBackedFlowStore) ListFlowsByProject(ctx context.Context, projectID, ouID string, limit, offset int,
	flowType string) ([]BasicFlowDefinition, int, error) {
	return s.store.ListFlowsByProject(ctx, projectID, ouID, limit, offset, flowType)
}

// ListFlowsByIDs reads the flows with the given IDs. Like ListFlows, it is not cached.
func (s *cacheBackedFlowStore) ListFlowsByIDs(ctx context.Context, ids []string, flowType string) (
	[]BasicFlowDefinition, error) {
	return s.store.ListFlowsByIDs(ctx, ids, flowType)
}

// ListActiveFlowsWithNodes retrieves active flows with their nodes. Like ListFlows, this scan is not
// cached and is delegated to the underlying store.
func (s *cacheBackedFlowStore) ListActiveFlowsWithNodes(ctx context.Context) (
	[]*providers.CompleteFlowDefinition, error) {
	return s.store.ListActiveFlowsWithNodes(ctx)
}

// CreateFlow creates a new flow definition and caches it.
func (s *cacheBackedFlowStore) CreateFlow(ctx context.Context, flowID string, flow *FlowDefinition) (
	*providers.CompleteFlowDefinition, error) {
	createdFlow, err := s.store.CreateFlow(ctx, flowID, flow)
	if err != nil {
		return nil, err
	}
	s.cacheFlow(ctx, createdFlow)

	return createdFlow, nil
}

// GetFlowByID retrieves a flow definition by its ID, using cache if available.
func (s *cacheBackedFlowStore) GetFlowByID(
	ctx context.Context,
	flowID string,
) (*providers.CompleteFlowDefinition, error) {
	cacheKey := cache.CacheKey{
		Key: flowID,
	}
	cachedFlow, ok := s.flowByIDCache.Get(ctx, cacheKey)
	if ok {
		return cachedFlow, nil
	}

	flow, err := s.store.GetFlowByID(ctx, flowID)
	if err != nil || flow == nil {
		return flow, err
	}
	s.cacheFlow(ctx, flow)

	return flow, nil
}

// GetFlowByHandle retrieves a flow definition by handle and flow type, using cache if available.
func (s *cacheBackedFlowStore) GetFlowByHandle(ctx context.Context, handle string, flowType providers.FlowType) (
	*providers.CompleteFlowDefinition, error) {
	cacheKey := getFlowByHandleCacheKey(handle, flowType)
	cachedFlow, ok := s.flowByHandleCache.Get(ctx, cacheKey)
	if ok {
		return cachedFlow, nil
	}

	flow, err := s.store.GetFlowByHandle(ctx, handle, flowType)
	if err != nil || flow == nil {
		return flow, err
	}

	s.cacheFlow(ctx, flow)

	return flow, nil
}

// UpdateFlow updates an existing flow definition and invalidates any cached copies.
// It invalidates rather than repopulates the cache because the underlying store write may still
// be inside an outer transaction that has not yet committed.
func (s *cacheBackedFlowStore) UpdateFlow(ctx context.Context, flowID string, flow *FlowDefinition) (
	*providers.CompleteFlowDefinition, error) {
	updatedFlow, err := s.store.UpdateFlow(ctx, flowID, flow)
	if err != nil {
		return nil, err
	}
	s.invalidateFlowCache(ctx, flowID)
	s.invalidateFlowCacheByHandle(ctx, updatedFlow.Handle, updatedFlow.FlowType)

	return updatedFlow, nil
}

// InvalidateCache drops the cached entries for the flow keyed by ID and by handle+type. Called
// post-transaction by flowMgtService.UpdateFlow to purge any entries repopulated by dependent-
// resource walkers reading the uncommitted mid-transaction row.
func (s *cacheBackedFlowStore) InvalidateCache(
	ctx context.Context, flowID, handle string, flowType providers.FlowType) {
	if flowID != "" {
		s.invalidateFlowCache(ctx, flowID)
	}
	if handle != "" {
		s.invalidateFlowCacheByHandle(ctx, handle, flowType)
	}
}

// DeleteFlow deletes a flow definition by its ID and invalidates the cache.
func (s *cacheBackedFlowStore) DeleteFlow(ctx context.Context, flowID string) error {
	cacheKey := cache.CacheKey{
		Key: flowID,
	}
	existingFlow, ok := s.flowByIDCache.Get(ctx, cacheKey)
	if !ok {
		var err error
		existingFlow, err = s.store.GetFlowByID(ctx, flowID)
		if err != nil {
			if errors.Is(err, errFlowNotFound) {
				return nil
			}
			return err
		}
	}
	if existingFlow == nil {
		return nil
	}

	if err := s.store.DeleteFlow(ctx, flowID); err != nil {
		return err
	}
	s.invalidateFlowCache(ctx, flowID)
	s.invalidateFlowCacheByHandle(ctx, existingFlow.Handle, existingFlow.FlowType)

	return nil
}

// IsFlowExistsByHandle checks if a flow exists with a given handle and flow type, using cache if available.
func (s *cacheBackedFlowStore) IsFlowExistsByHandle(ctx context.Context, handle string,
	flowType providers.FlowType) (bool, error) {
	cacheKey := getFlowByHandleCacheKey(handle, flowType)
	cachedFlow, ok := s.flowByHandleCache.Get(ctx, cacheKey)
	if ok && cachedFlow != nil {
		return true, nil
	}

	return s.store.IsFlowExistsByHandle(ctx, handle, flowType)
}

// ListFlowVersions retrieves all versions of a flow.
// Note: Version operations are not cached as they are less frequently accessed.
func (s *cacheBackedFlowStore) ListFlowVersions(ctx context.Context, flowID string) ([]BasicFlowVersion, error) {
	return s.store.ListFlowVersions(ctx, flowID)
}

// GetFlowVersion retrieves a specific version of a flow.
// Note: Version operations are not cached as they are less frequently accessed.
func (s *cacheBackedFlowStore) GetFlowVersion(ctx context.Context, flowID string, version int) (*FlowVersion, error) {
	return s.store.GetFlowVersion(ctx, flowID, version)
}

// RestoreFlowVersion restores a flow to a specific version and invalidates the cache.
func (s *cacheBackedFlowStore) RestoreFlowVersion(ctx context.Context, flowID string, version int) (
	*providers.CompleteFlowDefinition, error) {
	restoredFlow, err := s.store.RestoreFlowVersion(ctx, flowID, version)
	if err != nil {
		return nil, err
	}

	s.cacheFlow(ctx, restoredFlow)

	return restoredFlow, nil
}

// cacheFlow caches the flow definition by ID and by handle.
func (s *cacheBackedFlowStore) cacheFlow(ctx context.Context, flow *providers.CompleteFlowDefinition) {
	if flow == nil {
		return
	}

	logger := s.logger.With(log.String("flowID", flow.ID))

	// Cache by ID
	if flow.ID != "" {
		cacheKey := cache.CacheKey{
			Key: flow.ID,
		}
		if err := s.flowByIDCache.Set(ctx, cacheKey, flow); err != nil {
			logger.Error(ctx, "Failed to cache flow by ID", log.Error(err))
		} else {
			logger.Debug(ctx, "Flow cached by ID")
		}
	}

	// Cache by handle and flowType
	if flow.Handle != "" && flow.FlowType != "" {
		handleCacheKey := getFlowByHandleCacheKey(flow.Handle, flow.FlowType)
		if err := s.flowByHandleCache.Set(ctx, handleCacheKey, flow); err != nil {
			logger.Error(ctx, "Failed to cache flow by handle", log.String("handle", flow.Handle),
				log.String("flowType", string(flow.FlowType)), log.Error(err))
		} else {
			logger.Debug(ctx, "Flow cached by handle",
				log.String("handle", flow.Handle), log.String("flowType", string(flow.FlowType)))
		}
	}
}

// invalidateFlowCache invalidates the flow cache for the given ID.
func (s *cacheBackedFlowStore) invalidateFlowCache(ctx context.Context, flowID string) {
	logger := s.logger.With(log.String("flowID", flowID))

	if flowID != "" {
		cacheKey := cache.CacheKey{
			Key: flowID,
		}
		if err := s.flowByIDCache.Delete(ctx, cacheKey); err != nil {
			logger.Error(ctx, "Failed to invalidate flow cache by ID", log.Error(err))
		} else {
			logger.Debug(ctx, "Flow cache invalidated by ID")
		}
	}
}

// invalidateFlowCacheByHandle invalidates the flow cache for the given handle and type.
func (s *cacheBackedFlowStore) invalidateFlowCacheByHandle(
	ctx context.Context, handle string, flowType providers.FlowType) {
	if handle == "" || flowType == "" {
		return
	}

	cacheKey := getFlowByHandleCacheKey(handle, flowType)
	if err := s.flowByHandleCache.Delete(ctx, cacheKey); err != nil {
		s.logger.Error(ctx, "Failed to invalidate flow cache by handle",
			log.String("handle", handle), log.String("flowType", string(flowType)), log.Error(err))
	}
}

// getFlowByHandleCacheKey generates a cache key for flow lookup by handle and type.
func getFlowByHandleCacheKey(handle string, flowType providers.FlowType) cache.CacheKey {
	return cache.CacheKey{
		Key: handle + ":" + string(flowType),
	}
}
