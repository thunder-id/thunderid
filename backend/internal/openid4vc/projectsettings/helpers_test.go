// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package projectsettings

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/tests/mocks/sysauthzmock"
)

const (
	testProjectID = "proj-1"
	// validSettings is a project layer the deployment accepts.
	validSettings = `{"preAuthorizedCode":{"codeTtlSeconds":300,"txCodeLength":6}}`
)

// fakeStore is an in-memory openID4VCSettingsStoreInterface. It counts the reads of a project's settings record, and
// declarative lists the IDs it treats as loaded from files.
type fakeStore struct {
	mu             sync.Mutex
	profiles       map[string]OpenID4VCSettings
	declarative    map[string]bool
	byProjectReads int
	failByProject  error
}

func newFakeStore() *fakeStore {
	return &fakeStore{profiles: map[string]OpenID4VCSettings{}, declarative: map[string]bool{}}
}

func (f *fakeStore) GetSettingsListCount(context.Context) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.profiles), nil
}

func (f *fakeStore) GetSettingsList(_ context.Context, limit, offset int) ([]OpenID4VCSettings, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	list := make([]OpenID4VCSettings, 0, len(f.profiles))
	for _, p := range f.profiles {
		list = append(list, p)
	}
	if offset >= len(list) {
		return []OpenID4VCSettings{}, nil
	}
	return list[offset:min(offset+limit, len(list))], nil
}

func (f *fakeStore) CreateSettings(_ context.Context, p OpenID4VCSettings) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	p.CreatedAt, p.UpdatedAt = "2026-01-01T00:00:00Z", "2026-01-01T00:00:00Z"
	f.profiles[p.ID] = p
	return nil
}

func (f *fakeStore) GetSettings(_ context.Context, id string) (OpenID4VCSettings, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.profiles[id]
	if !ok {
		return OpenID4VCSettings{}, errSettingsNotFound
	}
	p.IsReadOnly = f.declarative[id]
	return p, nil
}

func (f *fakeStore) GetSettingsByProject(_ context.Context, projectID string) (OpenID4VCSettings, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.byProjectReads++
	if f.failByProject != nil {
		return OpenID4VCSettings{}, f.failByProject
	}
	for _, p := range f.profiles {
		if p.ProjectID == projectID {
			return p, nil
		}
	}
	return OpenID4VCSettings{}, errSettingsNotFound
}

func (f *fakeStore) IsSettingsExist(_ context.Context, id string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.profiles[id]
	return ok, nil
}

func (f *fakeStore) UpdateSettings(_ context.Context, id string, settings json.RawMessage) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.profiles[id]
	if !ok {
		return errors.New("no such profile")
	}
	p.Settings = settings
	p.UpdatedAt = "2026-01-02T00:00:00Z"
	f.profiles[id] = p
	return nil
}

func (f *fakeStore) DeleteSettings(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.profiles, id)
	return nil
}

func (f *fakeStore) IsSettingsDeclarative(_ context.Context, id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.declarative[id]
}

func (f *fakeStore) reads() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.byProjectReads
}

// recordingBus counts the events published on it. TestAuditEvents checks what they carry.
type recordingBus struct {
	mu        sync.Mutex
	published int
}

func (b *recordingBus) Publish(context.Context, *eventbus.Event) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.published++
	return nil
}

func (b *recordingBus) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.published
}

// auditRecord is one audit event the service published.
type auditRecord struct {
	name    string
	payload audit.Payload
}

// auditSink keeps every audit event it is handed, in order.
type auditSink struct {
	mu     sync.Mutex
	events []auditRecord
}

func (r *auditSink) Handle(_ context.Context, env eventbus.Envelope, payload audit.Payload) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, auditRecord{name: env.Name, payload: payload})
	return nil
}

// newAuditBus returns an event bus with an audit sink subscribed, and a function that stops the bus and
// returns the events written in order.
func newAuditBus(t *testing.T) (eventbus.EventBusInterface, func() []auditRecord) {
	bus, registry, stopper := eventbus.Initialize()
	t.Cleanup(stopper.Stop)
	sink := &auditSink{}
	require.NoError(t, audit.Subscribe(registry, "openid4vc-settings-service-test", sink))
	return bus, func() []auditRecord {
		stopper.Stop()
		sink.mu.Lock()
		defer sink.mu.Unlock()
		return sink.events
	}
}

// fakeProjects is a projectChecker that knows the projects it lists.
type fakeProjects map[string]bool

func (p fakeProjects) ProjectExists(_ context.Context, id string) (bool, *tidcommon.ServiceError) {
	return p[id], nil
}

// initRuntime loads a server runtime with the given openid4vc_settings store mode.
func initRuntime(t *testing.T, store string) {
	t.Helper()
	config.ResetServerRuntime()
	require.NoError(t, config.InitializeServerRuntime(t.TempDir(), &config.Config{
		OpenID4VCSettings: config.OpenID4VCSettingsConfig{Store: store},
	}))
	t.Cleanup(config.ResetServerRuntime)
}

// allowAllAuthz returns an authorization service that allows every action.
func allowAllAuthz(t *testing.T) *sysauthzmock.SystemAuthorizationServiceInterfaceMock {
	authz := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(t)
	authz.On("IsActionAllowed", mock.Anything, mock.Anything, mock.Anything).Return(true, nil).Maybe()
	return authz
}

// newTestService returns a service over a fake store on a mutable deployment.
func newTestService(t *testing.T, checker projectChecker) (*openID4VCSettingsService, *fakeStore, *recordingBus) {
	t.Helper()
	initRuntime(t, "mutable")
	store := newFakeStore()
	bus := &recordingBus{}
	return newOpenID4VCSettingsService(store, bus, checker, allowAllAuthz(t)), store, bus
}
