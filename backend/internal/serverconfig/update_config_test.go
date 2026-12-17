// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package serverconfig

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// memStore is a writable layer per section, written conditionally as the database writes it. beforeWrite,
// when set, runs between a read and the write that follows it, as another node's write would.
type memStore struct {
	mu          sync.Mutex
	layers      map[ConfigName]json.RawMessage
	readOnly    json.RawMessage
	beforeWrite func()
	writes      int
}

func (m *memStore) GetServerConfig(_ context.Context, name ConfigName) (storeLayers, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return storeLayers{ReadOnly: m.readOnly, Writable: m.layers[name]}, nil
}

func (m *memStore) UpsertServerConfig(_ context.Context, cfg ServerConfig) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.layers[cfg.Name] = cfg.Value
	return nil
}

func (m *memStore) ReplaceServerConfigIf(_ context.Context, cfg ServerConfig, expected json.RawMessage) (bool,
	error) {
	if hook := m.beforeWrite; hook != nil {
		m.beforeWrite = nil
		hook()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.writes++
	current, held := m.layers[cfg.Name]
	if (expected == nil && held) || (expected != nil && string(current) != string(expected)) {
		return false, nil
	}
	m.layers[cfg.Name] = cfg.Value
	return true, nil
}

// objectSection returns a section handler, built on the generated mock, that decodes a JSON object with def
// as its default (none when def is nil) and is locked while its declarative layer sets anything.
func objectSection(t *testing.T, def map[string]any) *ServerConfigHandlerInterfaceMock {
	return validatingObjectSection(t, def, nil)
}

// validatingObjectSection is objectSection with a validation that refuses what validate returns an error for.
func validatingObjectSection(t *testing.T, def map[string]any,
	validate func(incoming any) error) *ServerConfigHandlerInterfaceMock {
	handler := NewServerConfigHandlerInterfaceMock(t)
	handler.EXPECT().Decode(mock.Anything).RunAndReturn(func(raw json.RawMessage) (any, error) {
		value := map[string]any{}
		if len(raw) == 0 {
			return value, nil
		}
		err := json.Unmarshal(raw, &value)
		return value, err
	}).Maybe()
	handler.EXPECT().Validate(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, incoming, _, _ any) error {
			if validate == nil {
				return nil
			}
			return validate(incoming)
		}).Maybe()
	handler.EXPECT().IsReadOnly(mock.Anything).RunAndReturn(func(readOnly any) bool {
		ro, _ := readOnly.(map[string]any)
		return len(ro) > 0
	}).Maybe()
	handler.EXPECT().Merge(mock.Anything, mock.Anything).RunAndReturn(func(readOnly, writable any) any {
		if ro, _ := readOnly.(map[string]any); len(ro) > 0 {
			return readOnly
		}
		return writable
	}).Maybe()
	if def == nil {
		handler.EXPECT().Default().Return(nil).Maybe()
	} else {
		handler.EXPECT().Default().Return(def).Maybe()
	}
	return handler
}

// setKey is an update that sets one key of the section.
type setKey struct{ key, value string }

func (u setKey) Update(current any) (any, error) {
	next := map[string]any{}
	for key, value := range current.(map[string]any) {
		next[key] = value
	}
	next[u.key] = u.value
	return next, nil
}

type refuse struct{}

func (refuse) Update(any) (any, error) { return nil, errors.New("no") }

func newUpdateService(t *testing.T, store *memStore) ServerConfigService {
	return newServerConfigService(store,
		map[ConfigName]ServerConfigHandlerInterface{ConfigNameCORS: objectSection(t, nil)}, nil, discardingBus{}, nil,
		false)
}

// Updates to different keys of one section, from two nodes at once, all survive: one that loses the
// conditional write reads the section again and writes over the other's.
func TestConcurrentUpdatesToDifferentKeysBothSurvive(t *testing.T) {
	store := &memStore{layers: map[ConfigName]json.RawMessage{}}
	nodes := []ServerConfigService{newUpdateService(t, store), newUpdateService(t, store)}
	var wg sync.WaitGroup
	for i, key := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"} {
		wg.Add(1)
		go func(node ServerConfigService, key string) {
			defer wg.Done()
			if svcErr := node.UpdateConfig(context.Background(), ConfigNameCORS, setKey{key, "on"}); svcErr != nil {
				t.Errorf("update %s: %v", key, svcErr.Code)
			}
		}(nodes[i%2], key)
	}
	wg.Wait()

	var section map[string]any
	require.NoError(t, json.Unmarshal(store.layers[ConfigNameCORS], &section))
	assert.Len(t, section, 10, "an update was lost")
}

// A write that loses to one made after its read reads the section again and keeps that write.
func TestAnUpdateThatLosesReadsAgain(t *testing.T) {
	store := &memStore{layers: map[ConfigName]json.RawMessage{ConfigNameCORS: json.RawMessage(`{"a":"1"}`)}}
	store.beforeWrite = func() { store.layers[ConfigNameCORS] = json.RawMessage(`{"a":"1","b":"2"}`) }

	svcErr := newUpdateService(t, store).UpdateConfig(context.Background(), ConfigNameCORS, setKey{"c", "3"})

	require.Nil(t, svcErr)
	assert.JSONEq(t, `{"a":"1","b":"2","c":"3"}`, string(store.layers[ConfigNameCORS]))
	assert.Equal(t, 2, store.writes)
}

// A section that keeps changing is given up on, a refused update is an invalid value, a declarative
// section is locked, and an unknown section is refused.
func TestUpdateRefusals(t *testing.T) {
	ctx := context.Background()
	busy := &busyStore{memStore: memStore{layers: map[ConfigName]json.RawMessage{}}}
	svc := newServerConfigService(busy,
		map[ConfigName]ServerConfigHandlerInterface{ConfigNameCORS: objectSection(t, nil)}, nil, discardingBus{},
		allowingAuthz(t), false)
	assert.Equal(t, &ErrorConfigWriteConflict, svc.UpdateConfig(ctx, ConfigNameCORS, setKey{"a", "1"}))
	assert.Equal(t, maxConfigUpdateAttempts, busy.writes)

	store := &memStore{layers: map[ConfigName]json.RawMessage{}}
	assert.Equal(t, &ErrorInvalidConfigValue, newUpdateService(t, store).UpdateConfig(ctx, ConfigNameCORS, refuse{}))
	store.readOnly = json.RawMessage(`{"locked":"yes"}`)
	assert.Equal(t, &ErrorDeclarativeConfig, newUpdateService(t, store).UpdateConfig(ctx, ConfigNameCORS,
		setKey{"a", "1"}))
	assert.Equal(t, &ErrorUnsupportedConfigName, newUpdateService(t, store).UpdateConfig(ctx, "nope", setKey{"a", "1"}))
	assert.Empty(t, store.layers)

	failing := &failingStore{}
	svc = newServerConfigService(failing,
		map[ConfigName]ServerConfigHandlerInterface{ConfigNameCORS: objectSection(t, nil)}, nil, discardingBus{},
		allowingAuthz(t), false)
	assert.Equal(t, &common.InternalServerError, svc.UpdateConfig(ctx, ConfigNameCORS, setKey{"a", "1"}))
}

// busyStore loses every conditional write, as a section another node keeps writing does.
type busyStore struct{ memStore }

func (b *busyStore) ReplaceServerConfigIf(context.Context, ServerConfig, json.RawMessage) (bool, error) {
	b.writes++
	return false, nil
}

// failingStore cannot write.
type failingStore struct{ memStore }

func (f *failingStore) ReplaceServerConfigIf(context.Context, ServerConfig, json.RawMessage) (bool, error) {
	return false, errors.New("db down")
}

// An update whose request ends while it waits to try again stops waiting and gives up.
func TestAnUpdateStopsWaitingWhenItsRequestEnds(t *testing.T) {
	busy := &busyStore{memStore: memStore{layers: map[ConfigName]json.RawMessage{}}}
	svc := newServerConfigService(busy,
		map[ConfigName]ServerConfigHandlerInterface{ConfigNameCORS: objectSection(t, nil)}, nil, discardingBus{},
		allowingAuthz(t), false)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	assert.Equal(t, &ErrorConfigWriteConflict, svc.UpdateConfig(ctx, ConfigNameCORS, setKey{"a", "1"}))
	assert.Equal(t, 1, busy.writes, "it tried again after its request ended")
}

// refGone is a section whose ref names a target that no longer exists: validation refuses any section that names it.
func refGone(incoming any) error {
	if section, _ := incoming.(map[string]any); section["ref"] == "gone" {
		return errors.New("the target does not exist")
	}
	return nil
}

func newRefService(t *testing.T, store *memStore) ServerConfigService {
	return newServerConfigService(store,
		map[ConfigName]ServerConfigHandlerInterface{ConfigNameCORS: validatingObjectSection(t, nil, refGone)}, nil,
		discardingBus{}, nil, false)
}

// clearRef empties the ref while it names value, and otherwise leaves the section as it is.
type clearRef struct{ value string }

func (u clearRef) Update(current any) (any, error) {
	section := current.(map[string]any)
	if section["ref"] != u.value {
		return section, nil
	}
	return map[string]any{}, nil
}

// setRefInPlace sets the ref on the section it is given and returns that same section.
type setRefInPlace struct{ value string }

func (u setRefInPlace) Update(current any) (any, error) {
	section := current.(map[string]any)
	section["ref"] = u.value
	return section, nil
}

// An update that changes nothing is not validated again, so a ref to a target removed since does not stop an
// update that leaves it alone.
func TestAnUnchangedUpdateIsNotValidatedAgain(t *testing.T) {
	store := &memStore{layers: map[ConfigName]json.RawMessage{ConfigNameCORS: json.RawMessage(`{"ref":"gone"}`)}}

	svcErr := newRefService(t, store).UpdateConfig(context.Background(), ConfigNameCORS, clearRef{value: "other"})

	require.Nil(t, svcErr)
	assert.JSONEq(t, `{"ref":"gone"}`, string(store.layers[ConfigNameCORS]))
	assert.Equal(t, 1, store.writes, "the write is still conditional on what the database holds")
}

// An update that changes the section is validated, including one that changes the layer it was given in place.
func TestAnUpdateThatChangesTheSectionIsValidated(t *testing.T) {
	for _, updater := range []ConfigUpdater{setKey{"ref", "gone"}, setRefInPlace{"gone"}} {
		store := &memStore{layers: map[ConfigName]json.RawMessage{ConfigNameCORS: json.RawMessage(`{}`)}}

		svcErr := newRefService(t, store).UpdateConfig(context.Background(), ConfigNameCORS, updater)

		assert.Equal(t, &ErrorInvalidConfigValue, svcErr)
		assert.JSONEq(t, `{}`, string(store.layers[ConfigNameCORS]))
		assert.Zero(t, store.writes)
	}
}

// A read that was behind another node's write, of a ref to a target removed since, is found by the conditional write
// and read again, so the update then sees the section as it is.
func TestAnUnchangedUpdateOfAStaleReadReadsAgain(t *testing.T) {
	store := &memStore{layers: map[ConfigName]json.RawMessage{ConfigNameCORS: json.RawMessage(`{"ref":"gone"}`)}}
	store.beforeWrite = func() { store.layers[ConfigNameCORS] = json.RawMessage(`{"ref":"live"}`) }

	svcErr := newRefService(t, store).UpdateConfig(context.Background(), ConfigNameCORS, clearRef{value: "live"})

	require.Nil(t, svcErr)
	assert.JSONEq(t, `{}`, string(store.layers[ConfigNameCORS]))
	assert.Equal(t, 2, store.writes)
}
