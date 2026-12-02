// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package dispatch

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	syshttp "github.com/thunder-id/thunderid/internal/system/http"
	"github.com/thunder-id/thunderid/tests/mocks/eventbusmock"
)

// testClients builds the dispatchers' clients; test receivers listen on loopback.
var testClients = syshttp.Initialize(true)

const (
	testCategory eventbus.Category = "security"
	testEvent    string            = "token.revocation"
	testAdapter  string            = "test-adapter"
)

// testPayload is a payload in the test category.
type testPayload struct{ Value string }

func (testPayload) Category() eventbus.Category { return testCategory }

// otherPayload is a payload of another event in the same category.
type otherPayload struct{}

func (otherPayload) Category() eventbus.Category { return testCategory }

type InitTestSuite struct {
	suite.Suite
}

func TestInitTestSuite(t *testing.T) {
	suite.Run(t, new(InitTestSuite))
}

// adapterMock returns an adapter named testAdapter rendering testEvent, whose renderers come from renderer.
func (s *InitTestSuite) adapterMock(renderer RendererInterface) *AdapterInterfaceMock {
	adapter := NewAdapterInterfaceMock(s.T())
	adapter.On("Name").Return(testAdapter).Maybe()
	adapter.On("Events").Return(map[string]eventbus.Category{testEvent: testCategory}).Maybe()
	adapter.On("CreateRenderer", mock.Anything, mock.Anything).Return(renderer, nil).Maybe()
	return adapter
}

func enabled(dispatchers ...config.EventDispatcherConfig) config.EventDispatchConfig {
	on := true
	return config.EventDispatchConfig{Enabled: &on, RequestTimeout: 5, Dispatchers: dispatchers}
}

func dispatcherConfig(id, url string) config.EventDispatcherConfig {
	return config.EventDispatcherConfig{ID: id, Event: testEvent, Adapter: testAdapter, URL: url}
}

func (s *InitTestSuite) TestDisabledRegistersNothing() {
	registry := eventbusmock.NewRegistryInterfaceMock(s.T())
	cfg := enabled(dispatcherConfig("gw-a", "https://gw-a.example.com/revocations"))
	cfg.Enabled = nil

	s.NoError(Initialize(cfg, "", registry, testClients, s.adapterMock(NewRendererInterfaceMock(s.T()))))
}

func (s *InitTestSuite) TestRegistersOneSubscriptionPerDispatcherInItsEventsCategory() {
	registry := eventbusmock.NewRegistryInterfaceMock(s.T())
	registry.On("Register", testCategory, "dispatch.gw-a", mock.Anything).Return(nil).Once()
	registry.On("Register", testCategory, "dispatch.gw-b", mock.Anything).Return(nil).Once()

	s.NoError(Initialize(enabled(
		dispatcherConfig("gw-a", "https://gw-a.example.com/revocations"),
		dispatcherConfig("gw-b", "https://gw-b.example.com/revocations"),
	), "", registry, testClients, s.adapterMock(NewRendererInterfaceMock(s.T()))))
}

func (s *InitTestSuite) TestASubscriptionFailureStopsStartup() {
	registry := eventbusmock.NewRegistryInterfaceMock(s.T())
	registry.On("Register", testCategory, "dispatch.gw-a", mock.Anything).Return(errors.New("bus closed"))

	err := Initialize(enabled(dispatcherConfig("gw-a", "https://gw-a.example.com/revocations")), "", registry,
		testClients, s.adapterMock(NewRendererInterfaceMock(s.T())))

	s.ErrorContains(err, "bus closed")
}

// Each startup rule refuses the whole configuration, and nothing is registered.
func (s *InitTestSuite) TestInvalidConfigurationStopsStartup() {
	caFile := filepath.Join(s.T().TempDir(), "not-a-certificate.pem")
	s.Require().NoError(os.WriteFile(caFile, []byte("not a certificate"), 0o600))
	cases := map[string]struct {
		mutate func(cfg *config.EventDispatchConfig)
		want   error
	}{
		"timeout too short": {func(cfg *config.EventDispatchConfig) { cfg.RequestTimeout = 0 },
			errInvalidRequestTimeout},
		"timeout too long": {func(cfg *config.EventDispatchConfig) { cfg.RequestTimeout = 31 },
			errInvalidRequestTimeout},
		"timeout that overflows a duration": {func(cfg *config.EventDispatchConfig) {
			cfg.RequestTimeout = 18446744075
		}, errInvalidRequestTimeout},
		"empty id": {func(cfg *config.EventDispatchConfig) { cfg.Dispatchers[0].ID = "" }, errInvalidDispatcherID},
		"id with capitals": {func(cfg *config.EventDispatchConfig) { cfg.Dispatchers[0].ID = "GW-A" },
			errInvalidDispatcherID},
		"id starting with a hyphen": {func(cfg *config.EventDispatchConfig) { cfg.Dispatchers[0].ID = "-gw" },
			errInvalidDispatcherID},
		"id ending with an underscore": {func(cfg *config.EventDispatchConfig) { cfg.Dispatchers[0].ID = "gw_" },
			errInvalidDispatcherID},
		"duplicate id": {func(cfg *config.EventDispatchConfig) {
			cfg.Dispatchers = append(cfg.Dispatchers, cfg.Dispatchers[0])
		}, errDuplicateDispatcherID},
		"unknown adapter": {func(cfg *config.EventDispatchConfig) { cfg.Dispatchers[0].Adapter = "nope" },
			errUnknownAdapter},
		"event the adapter cannot render": {func(cfg *config.EventDispatchConfig) {
			cfg.Dispatchers[0].Event = "user.delete"
		}, errUnsupportedEvent},
		"http to a remote host": {func(cfg *config.EventDispatchConfig) {
			cfg.Dispatchers[0].URL = "http://gw-a.example.com/revocations"
		}, errInvalidURL},
		"user info in the url": {func(cfg *config.EventDispatchConfig) {
			cfg.Dispatchers[0].URL = "https://user:pass@gw-a.example.com/revocations"
		}, errInvalidURL},
		"relative url": {func(cfg *config.EventDispatchConfig) { cfg.Dispatchers[0].URL = "/revocations" },
			errInvalidURL},
		"unreadable ca file": {func(cfg *config.EventDispatchConfig) {
			cfg.Dispatchers[0].TLS.CAFile = "missing.pem"
		}, errInvalidCAFile},
		"ca file without certificates": {func(cfg *config.EventDispatchConfig) {
			cfg.Dispatchers[0].TLS.CAFile = caFile
		}, errInvalidCAFile},
	}
	for name, tc := range cases {
		s.Run(name, func() {
			// The registry mock fails the test on any registration.
			registry := eventbusmock.NewRegistryInterfaceMock(s.T())
			cfg := enabled(dispatcherConfig("gw-a", "https://gw-a.example.com/revocations"))
			tc.mutate(&cfg)

			err := Initialize(cfg, "", registry, testClients, s.adapterMock(NewRendererInterfaceMock(s.T())))

			s.ErrorIs(err, tc.want)
		})
	}
}

func (s *InitTestSuite) TestInvalidAuthenticationStopsStartup() {
	_, registry, stopper := eventbus.Initialize()
	s.T().Cleanup(stopper.Stop)
	cfg := enabled(dispatcherConfig("gw-a", "https://gw-a.example.com/revocations"))
	cfg.Dispatchers[0].Authentication = config.EventDispatcherAuthentication{Type: "basic",
		Properties: map[string]string{"username": "admin"}}

	err := Initialize(cfg, "", registry, testClients, s.adapterMock(NewRendererInterfaceMock(s.T())))

	s.ErrorContains(err, "invalid authentication")
}

func (s *InitTestSuite) TestInvalidAdapterSettingsStopStartup() {
	_, registry, stopper := eventbus.Initialize()
	s.T().Cleanup(stopper.Stop)
	adapter := NewAdapterInterfaceMock(s.T())
	adapter.On("Name").Return(testAdapter)
	adapter.On("Events").Return(map[string]eventbus.Category{testEvent: testCategory})
	adapter.On("CreateRenderer", mock.Anything, mock.Anything).Return(nil, errors.New("chunk_size must be positive"))

	err := Initialize(enabled(dispatcherConfig("gw-a", "https://gw-a.example.com/revocations")), "", registry,
		testClients, adapter)

	s.ErrorContains(err, "chunk_size must be positive")
}

func (s *InitTestSuite) TestDuplicateAdapterNamesStopStartup() {
	_, registry, stopper := eventbus.Initialize()
	s.T().Cleanup(stopper.Stop)
	renderer := NewRendererInterfaceMock(s.T())

	err := Initialize(enabled(), "", registry, testClients, s.adapterMock(renderer), s.adapterMock(renderer))

	s.ErrorIs(err, errDuplicateAdapter)
}

// The renderer learns the receiver it builds for, so an adapter can address its requests to it.
func (s *InitTestSuite) TestRendererIsBuiltForItsReceiver() {
	_, registry, stopper := eventbus.Initialize()
	s.T().Cleanup(stopper.Stop)
	adapter := NewAdapterInterfaceMock(s.T())
	adapter.On("Name").Return(testAdapter)
	adapter.On("Events").Return(map[string]eventbus.Category{testEvent: testCategory})
	settings := map[string]interface{}{"chunk_size": 10}
	adapter.On("CreateRenderer", Receiver{DispatcherID: "gw-a", URL: "https://gw-a.example.com/revocations"},
		settings).Return(NewRendererInterfaceMock(s.T()), nil).Once()
	cfg := enabled(dispatcherConfig("gw-a", "https://gw-a.example.com/revocations"))
	cfg.Dispatchers[0].Settings = settings

	s.NoError(Initialize(cfg, "", registry, testClients, adapter))
}

// A dispatcher runs on its own subscription: a receiver that never answers delays only its own events.
func (s *InitTestSuite) TestASlowReceiverDelaysOnlyItself() {
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-release
		w.WriteHeader(http.StatusAccepted)
	}))
	defer slow.Close()
	fast, received := recordingServer(s.T())

	bus, registry, stopper := eventbus.Initialize()
	defer stopper.Stop()
	// Released before the bus stops, so its drain does not wait for the slow receiver.
	defer close(release)
	renderer := NewRendererInterfaceMock(s.T())
	renderer.On("Build", mock.Anything, mock.Anything, mock.Anything).
		Return([]Request{{Body: []byte("event"), Key: "k"}}, nil)
	s.Require().NoError(Initialize(enabled(
		dispatcherConfig("slow", slow.URL), dispatcherConfig("fast", fast.URL),
	), "", registry, testClients, s.adapterMock(renderer)))

	s.Require().NoError(bus.Publish(context.Background(),
		eventbus.NewEvent(context.Background(), testEvent).With(testPayload{Value: "v"})))

	select {
	case got := <-received:
		s.Equal("event", got.body)
	case <-time.After(2 * time.Second):
		s.Fail("the fast receiver waited for the slow one")
	}
}

// receivedRequest is what a test receiver saw.
type receivedRequest struct {
	method string
	path   string
	header http.Header
	body   string
}

// recordingServer is a loopback receiver that records each request and answers 202.
func recordingServer(t *testing.T) (*httptest.Server, chan receivedRequest) {
	received := make(chan receivedRequest, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		received <- receivedRequest{method: r.Method, path: r.URL.Path, header: r.Header.Clone(),
			body: string(body)}
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(server.Close)
	return server, received
}
