// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package entity

import (
	"fmt"

	"github.com/thunder-id/thunderid/internal/entitytype"
	"github.com/thunder-id/thunderid/internal/ou"
	"github.com/thunder-id/thunderid/internal/sharing"
	"github.com/thunder-id/thunderid/internal/system/cache"
	"github.com/thunder-id/thunderid/internal/system/cryptolib"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// Initialize initializes the entity service.
// The entity store is always composite: a DB store backed by an in-memory file store.
// Declarative resources are loaded on demand by consumer packages (e.g. user, application)
// based on their own store mode configuration.
func Initialize(
	cacheManager cache.CacheManagerInterface,
	hashService cryptolib.HashServiceInterface,
	entityTypeService entitytype.EntityTypeServiceInterface,
	ouService ou.OrganizationUnitServiceInterface,
	sharingService sharing.SharingServiceInterface,
	observabilitySvc providers.ObservabilityProvider,
) (EntityServiceInterface, error) {
	store, transactioner, err := initializeStore(cacheManager)
	if err != nil {
		return nil, err
	}

	svc := newEntityService(store, newEntityRuntimeDBStore(), hashService, entityTypeService, ouService,
		transactioner, sharingService, observabilitySvc)
	return svc, nil
}

// initializeStore always creates a composite store (DB + in-memory file store).
func initializeStore(cacheManager cache.CacheManagerInterface) (
	entityStoreInterface, providers.Transactioner, error) {
	fileStore := newEntityFileBasedStore()
	dbStore, transactioner, err := newEntityDBStore()
	if err != nil {
		return nil, nil, err
	}
	entityByIDCache := cache.GetCache[*providers.Entity](cacheManager, "EntityByIDCache")
	entityWithCredsByIDCache := cache.GetCache[*entityWithCredentials](cacheManager,
		"EntityWithCredentialsByIDCache")
	entityIDByIdentifierCache := cache.GetCache[*string](cacheManager,
		"EntityIDByIdentifierCache")
	cacheBackedEntityStore := newCacheBackedEntityStore(dbStore, entityByIDCache,
		entityWithCredsByIDCache, entityIDByIdentifierCache)
	return newEntityCompositeStore(fileStore, cacheBackedEntityStore), transactioner, nil
}

// SetSystemFlowProvider gives the entity service the engine that runs the system flows around its changes. It is
// bound after the service, once the engine exists, and only on a server that issues tokens. A service that
// cannot take it is reported rather than left without one.
func SetSystemFlowProvider(service EntityServiceInterface, provider systemFlowProvider) error {
	es, ok := service.(*entityService)
	if !ok {
		return fmt.Errorf("entity service does not support system flow provider injection")
	}
	es.systemFlows = provider
	return nil
}

// SetTOTPEnrollmentProvider gives the entity service the authenticator app service, which enrolls an entity's
// app. It is bound after the service, since the authenticator app service depends on it, and only on a server
// that signs users in.
func SetTOTPEnrollmentProvider(service EntityServiceInterface, provider totpEnrollmentProvider) error {
	es, ok := service.(*entityService)
	if !ok {
		return fmt.Errorf("entity service does not support authenticator app enrollment provider injection")
	}
	es.totpEnrollment = provider
	return nil
}
