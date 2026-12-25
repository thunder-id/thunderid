// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package revocationcache

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thunder-id/thunderid/internal/system/security"

	"github.com/thunder-id/thunderid/internal/system/config"
)

func TestInitialize_DisabledReturnsNoops(t *testing.T) {
	enforcer, syncer, err := Initialize(Config{Enabled: false})

	assert.NoError(t, err)
	assert.IsType(t, noopEnforcer{}, enforcer)
	assert.IsType(t, noopSyncer{}, syncer)
	assert.NoError(t, enforcer.EnsureNotRevoked(context.Background(), security.RevocationIdentity{JTI: "anything"}))
}

func TestInitialize_UnsupportedSource(t *testing.T) {
	enforcer, syncer, err := Initialize(Config{Enabled: true, Source: "events"})

	assert.ErrorIs(t, err, errUnsupportedSource)
	assert.Nil(t, enforcer)
	assert.Nil(t, syncer)
}

func TestInitializeWithSource_InitialLoadPopulatesCache(t *testing.T) {
	source := &fakeSource{entries: []revokedEntry{futureEntry("jti-1")}}

	enforcer, syncer := initializeWithSource(Config{Enabled: true, SyncInterval: time.Minute}, source)

	assert.Equal(t, 1, source.callCount(), "the initial snapshot is loaded synchronously")
	assert.ErrorIs(t, enforcer.EnsureNotRevoked(context.Background(),
		security.RevocationIdentity{JTI: "jti-1"}), errTokenRevoked)
	assert.NoError(t, enforcer.EnsureNotRevoked(context.Background(), security.RevocationIdentity{JTI: "other"}))
	assert.NotNil(t, syncer, "initializeWithSource returns a syncer whose loop the caller starts")
}

func TestInitializeWithSource_InitialLoadFailureFailsClosedUntilRetrySucceeds(t *testing.T) {
	source := &fakeSource{err: errors.New("source unavailable")}

	enforcer, syncer := initializeWithSource(Config{Enabled: true, SyncInterval: time.Hour}, source)

	require.NotNil(t, enforcer, "a failed initial load need not stop process startup")
	require.NotNil(t, syncer)
	identity := security.RevocationIdentity{JTI: "jti-1"}
	assert.ErrorIs(t, enforcer.EnsureNotRevoked(context.Background(), identity), errCacheUnavailable,
		"an empty cache must never be mistaken for an authoritative empty deny list")

	source.set([]revokedEntry{futureEntry("jti-1")}, nil)
	syncer.Start(context.Background())
	defer syncer.Stop()
	assert.Eventually(t, func() bool {
		return errors.Is(enforcer.EnsureNotRevoked(context.Background(), identity), errTokenRevoked)
	}, time.Second, time.Millisecond,
		"the first successful retry must atomically make the cache ready and enforce its snapshot")
}

func TestSelectSource(t *testing.T) {
	// newDBSource reads the deployment identifier from the server runtime, so it must be initialized.
	require.NoError(t, config.InitializeServerRuntime("test", &config.Config{}))
	defer config.ResetServerRuntime()

	dbFromDefault, err := selectSource("")
	assert.NoError(t, err)
	assert.NotNil(t, dbFromDefault)

	dbExplicit, err := selectSource(sourceDB)
	assert.NoError(t, err)
	assert.NotNil(t, dbExplicit)

	_, err = selectSource("endpoint")
	assert.ErrorIs(t, err, errUnsupportedSource)
}
