// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package revocationcache

import (
	"sync"
	"time"
)

// revokedCache is the concurrent in-memory deny-list snapshot. It maps each revoked jti and each
// revoked token-family id (tfid) to its original expiry, so a lookup can ignore entries whose token
// has already expired (and is rejected by time-claim validation anyway) even between syncs. The two
// dimensions are kept separate so a jti is never matched against a tfid.
type revokedCache struct {
	mu                    sync.RWMutex
	ready                 bool
	lastSuccessfulRefresh time.Time
	maxAge                time.Duration
	tokens                map[string]time.Time
	families              map[string]time.Time
	consents              map[string]revokedEntry
	subjects              map[string]revokedEntry
	appKeys               map[string]revokedEntry
	// entityScopes and scopes are keyed by criterion digest.
	entityScopes        map[string]revokedEntry
	entityScopeSubtrees map[string]revokedEntry
	scopes              map[string]revokedEntry
	// The organization unit scoped dimensions are keyed by criterion digest.
	subjectOUs            map[string]revokedEntry
	appKeyOUs             map[string]revokedEntry
	entityScopeOUs        map[string]revokedEntry
	entityScopeSubtreeOUs map[string]revokedEntry
	audienceOUs           map[string]revokedEntry
}

// newRevokedCache creates an empty cache. It holds nothing until the first snapshot is loaded.
func newRevokedCache() *revokedCache {
	return &revokedCache{
		tokens:                make(map[string]time.Time),
		families:              make(map[string]time.Time),
		consents:              make(map[string]revokedEntry),
		subjects:              make(map[string]revokedEntry),
		appKeys:               make(map[string]revokedEntry),
		entityScopes:          make(map[string]revokedEntry),
		entityScopeSubtrees:   make(map[string]revokedEntry),
		scopes:                make(map[string]revokedEntry),
		subjectOUs:            make(map[string]revokedEntry),
		appKeyOUs:             make(map[string]revokedEntry),
		entityScopeOUs:        make(map[string]revokedEntry),
		entityScopeSubtreeOUs: make(map[string]revokedEntry),
		audienceOUs:           make(map[string]revokedEntry),
	}
}

// replace atomically swaps the snapshot for the given entries. It is called by the syncer after each
// successful source read; a failed read leaves the previous snapshot in place (last-known-good).
func (c *revokedCache) replace(snapshot revokedSnapshot) {
	tokens := indexByValue(snapshot.Tokens)
	families := indexByValue(snapshot.Families)
	consents := indexEntriesByValue(snapshot.Consents)
	subjects := indexEntriesByValue(snapshot.Subjects)
	appKeys := indexEntriesByValue(snapshot.AppKeys)
	entityScopes := indexEntriesByValue(snapshot.EntityScopes)
	entityScopeSubtrees := indexEntriesByValue(snapshot.EntityScopeSubtrees)
	scopes := indexEntriesByValue(snapshot.Scopes)
	subjectOUs := indexEntriesByValue(snapshot.SubjectOUs)
	appKeyOUs := indexEntriesByValue(snapshot.AppKeyOUs)
	entityScopeOUs := indexEntriesByValue(snapshot.EntityScopeOUs)
	entityScopeSubtreeOUs := indexEntriesByValue(snapshot.EntityScopeSubtreeOUs)
	audienceOUs := indexEntriesByValue(snapshot.AudienceOUs)
	c.mu.Lock()
	c.tokens = tokens
	c.families = families
	c.consents = consents
	c.subjects = subjects
	c.appKeys = appKeys
	c.entityScopes = entityScopes
	c.entityScopeSubtrees = entityScopeSubtrees
	c.scopes = scopes
	c.subjectOUs = subjectOUs
	c.appKeyOUs = appKeyOUs
	c.entityScopeOUs = entityScopeOUs
	c.entityScopeSubtreeOUs = entityScopeSubtreeOUs
	c.audienceOUs = audienceOUs
	c.lastSuccessfulRefresh = time.Now().UTC()
	c.ready = true
	c.mu.Unlock()
}

// isReady reports whether at least one complete source snapshot has been loaded successfully.
func (c *revokedCache) isReady() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.ready && (c.maxAge <= 0 || time.Since(c.lastSuccessfulRefresh) < c.maxAge)
}

// isConsentRevoked reports whether the consent that authorized a grant was withdrawn at or after
// the artifact's establishment time.
func (c *revokedCache) isConsentRevoked(consentID string, establishedAt time.Time) bool {
	c.mu.RLock()
	entry, ok := c.consents[consentID]
	c.mu.RUnlock()
	return matchesEntry(entry, ok, establishedAt)
}

func (c *revokedCache) isSubjectRevoked(subject string, establishedAt time.Time) bool {
	c.mu.RLock()
	entry, ok := c.subjects[subject]
	c.mu.RUnlock()
	return matchesEntry(entry, ok, establishedAt)
}

// isAppKeyRevoked reports whether the OAuth client the token was issued to is revoked, honoring the
// establishment cutoff so a token minted after a secret regeneration still passes.
func (c *revokedCache) isAppKeyRevoked(appKey string, establishedAt time.Time) bool {
	c.mu.RLock()
	entry, ok := c.appKeys[appKey]
	c.mu.RUnlock()
	return matchesEntry(entry, ok, establishedAt)
}

// isEntityScopeRevoked reports whether the scope is revoked for one entity, honoring the cutoff.
func (c *revokedCache) isEntityScopeRevoked(digest string, establishedAt time.Time) bool {
	c.mu.RLock()
	entry, ok := c.entityScopes[digest]
	c.mu.RUnlock()
	return matchesEntry(entry, ok, establishedAt)
}

// isScopeRevoked reports whether the scope is revoked deployment-wide, honoring the cutoff.
func (c *revokedCache) isScopeRevoked(digest string, establishedAt time.Time) bool {
	c.mu.RLock()
	entry, ok := c.scopes[digest]
	c.mu.RUnlock()
	return matchesEntry(entry, ok, establishedAt)
}

// isSubjectOURevoked reports whether the subject is revoked within one organization unit, honoring the cutoff.
func (c *revokedCache) isSubjectOURevoked(digest string, establishedAt time.Time) bool {
	c.mu.RLock()
	entry, ok := c.subjectOUs[digest]
	c.mu.RUnlock()
	return matchesEntry(entry, ok, establishedAt)
}

// isAppKeyOURevoked reports whether the OAuth client is revoked within one organization unit, honoring the cutoff.
func (c *revokedCache) isAppKeyOURevoked(digest string, establishedAt time.Time) bool {
	c.mu.RLock()
	entry, ok := c.appKeyOUs[digest]
	c.mu.RUnlock()
	return matchesEntry(entry, ok, establishedAt)
}

// isEntityScopeOURevoked reports whether the scope is revoked for one entity within one organization unit,
// honoring the cutoff.
func (c *revokedCache) isEntityScopeOURevoked(digest string, establishedAt time.Time) bool {
	c.mu.RLock()
	entry, ok := c.entityScopeOUs[digest]
	c.mu.RUnlock()
	return matchesEntry(entry, ok, establishedAt)
}

// isAudienceOURevoked reports whether every token for the audience is revoked within one organization unit,
// honoring the cutoff.
func (c *revokedCache) isAudienceOURevoked(digest string, establishedAt time.Time) bool {
	c.mu.RLock()
	entry, ok := c.audienceOUs[digest]
	c.mu.RUnlock()
	return matchesEntry(entry, ok, establishedAt)
}

// isEntityScopeSubtreeOURevoked applies the subtree rule recorded within one organization unit.
func (c *revokedCache) isEntityScopeSubtreeOURevoked(digest string, establishedAt time.Time) bool {
	c.mu.RLock()
	entry, ok := c.entityScopeSubtreeOUs[digest]
	c.mu.RUnlock()
	return matchesEntry(entry, ok, establishedAt)
}

// matchesEntry applies the shared terminal-versus-bounded decision. A terminal entry rejects on
// membership alone; a bounded entry rejects only artifacts established at or before its cutoff. An
// unknown establishment time is treated as revoked, keeping the decision fail-closed.
func matchesEntry(entry revokedEntry, found bool, establishedAt time.Time) bool {
	return found && time.Now().Before(entry.ExpiryTime) &&
		(!entry.Boundary || establishedAt.IsZero() || !establishedAt.After(entry.RevokedAt))
}

// indexEntriesByValue builds a value-to-entry map while preserving criterion metadata.
func indexEntriesByValue(entries []revokedEntry) map[string]revokedEntry {
	indexed := make(map[string]revokedEntry, len(entries))
	for _, entry := range entries {
		indexed[entry.Value] = entry
	}
	return indexed
}

// isTokenRevoked reports whether jti is on the single-token deny list and has not yet expired.
func (c *revokedCache) isTokenRevoked(jti string) bool {
	c.mu.RLock()
	expiry, ok := c.tokens[jti]
	c.mu.RUnlock()
	return ok && time.Now().Before(expiry)
}

// isTokenFamilyRevoked reports whether tfid is on the family deny list and has not yet expired.
func (c *revokedCache) isTokenFamilyRevoked(tfid string) bool {
	c.mu.RLock()
	expiry, ok := c.families[tfid]
	c.mu.RUnlock()
	return ok && time.Now().Before(expiry)
}

// indexByValue builds a value -> expiry map from a slice of entries.
func indexByValue(entries []revokedEntry) map[string]time.Time {
	m := make(map[string]time.Time, len(entries))
	for _, e := range entries {
		m[e.Value] = e.ExpiryTime
	}
	return m
}

// isEntityScopeSubtreeRevoked applies the recorded subtree rule's original cutoff.
func (c *revokedCache) isEntityScopeSubtreeRevoked(digest string, establishedAt time.Time) bool {
	c.mu.RLock()
	entry, ok := c.entityScopeSubtrees[digest]
	c.mu.RUnlock()
	return matchesEntry(entry, ok, establishedAt)
}
