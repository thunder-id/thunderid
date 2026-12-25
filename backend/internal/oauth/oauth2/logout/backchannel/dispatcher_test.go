// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package backchannel

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/flow/session"
	oauth2model "github.com/thunder-id/thunderid/internal/oauth/oauth2/model"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/tokenservice"
	"github.com/thunder-id/thunderid/internal/system/config"
	syscontext "github.com/thunder-id/thunderid/internal/system/context"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
	syshttp "github.com/thunder-id/thunderid/internal/system/http"
	"github.com/thunder-id/thunderid/internal/system/observability/event"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/actorprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/eventbusmock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/sessionmock"
	"github.com/thunder-id/thunderid/tests/mocks/httpmock"
	"github.com/thunder-id/thunderid/tests/mocks/oauth/oauth2/tokenservicemock"
	"github.com/thunder-id/thunderid/tests/mocks/observabilityprovidermock"
	"github.com/thunder-id/thunderid/tests/testhelpers"
)

type DispatcherTestSuite struct {
	suite.Suite
	tokens  *tokenservicemock.TokenBuilderInterfaceMock
	clients *actorprovidermock.ActorProviderMock
	events  *observabilityprovidermock.ObservabilityProviderMock
	bus     eventbus.EventBusInterface
	audits  *auditLog
	d       *dispatcher
	// running records that the test started the dispatcher's workers, so its audits wait for them to settle.
	running bool
	// rejectPrivate builds the dispatcher's client as server.allow_private_addresses: false does. Off,
	// the tests reach their loopback test servers.
	rejectPrivate bool

	mu        sync.Mutex
	published []*providers.Event
}

func TestDispatcherTestSuite(t *testing.T) {
	suite.Run(t, new(DispatcherTestSuite))
}

func (s *DispatcherTestSuite) SetupSuite() {
	// The HTTP client reads the TLS settings from the server runtime.
	s.Require().NoError(config.InitializeServerRuntime("", &config.Config{}))
}

func (s *DispatcherTestSuite) TearDownSuite() {
	config.ResetServerRuntime()
}

func (s *DispatcherTestSuite) SetupTest() {
	s.tokens = tokenservicemock.NewTokenBuilderInterfaceMock(s.T())
	s.clients = actorprovidermock.NewActorProviderMock(s.T())
	s.events = observabilityprovidermock.NewObservabilityProviderMock(s.T())
	s.d = nil
	s.running = false
	s.rejectPrivate = false
	s.published = nil
	s.bus, s.audits = newAuditBus(s.T())
	s.events.On("IsEnabled").Return(true).Maybe()
	s.events.On("PublishEvent", mock.Anything, mock.Anything).Run(func(args mock.Arguments) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.published = append(s.published, args.Get(1).(*providers.Event))
	}).Return().Maybe()
}

// newAuditBus returns an event bus whose audit events the returned log keeps.
func newAuditBus(t *testing.T) (eventbus.EventBusInterface, *auditLog) {
	bus, registry, stopper := eventbus.Initialize()
	t.Cleanup(stopper.Stop)
	audits := &auditLog{flush: stopper.Stop}
	sink := eventbusmock.NewSubscriberMock[audit.Payload](t)
	sink.EXPECT().Handle(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, env eventbus.Envelope, payload audit.Payload) error {
			audits.mu.Lock()
			defer audits.mu.Unlock()
			audits.events = append(audits.events, auditedEvent{name: env.Name, traceID: env.TraceID, payload: payload})
			return nil
		}).Maybe()
	require.NoError(t, audit.Subscribe(registry, "backchannel-dispatcher-test", sink))
	return bus, audits
}

// auditLog keeps every audit event the dispatcher publishes, in the order the bus delivers them.
type auditLog struct {
	mu     sync.Mutex
	events []auditedEvent
	// flush stops the bus once every queued event has reached the log.
	flush func()
}

// auditedEvent is one audit event, with the trace id of the request it was published under.
type auditedEvent struct {
	name    string
	traceID string
	payload audit.Payload
}

// waitFor blocks until n audit events were published, flushes the bus, and returns them by participant. It fails when
// more than n arrived or a participant was audited twice, so publish everything first.
func (a *auditLog) waitFor(t *testing.T, n int) map[string]auditedEvent {
	t.Helper()
	require.Eventually(t, func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return len(a.events) >= n
	}, 5*time.Second, 5*time.Millisecond, "expected %d audit events", n)
	a.flush()
	a.mu.Lock()
	defer a.mu.Unlock()
	require.Len(t, a.events, n, "no audit event arrives past the expected ones")
	byParticipant := make(map[string]auditedEvent, len(a.events))
	for _, e := range a.events {
		byParticipant[e.payload.Details()[audit.DetailParticipant]] = e
	}
	assert.Len(t, byParticipant, n, "each participant is audited once")
	return byParticipant
}

// waitForAudits waits for running workers to finish, then for n audit events, and returns them by participant.
func (s *DispatcherTestSuite) waitForAudits(n int) map[string]auditedEvent {
	s.T().Helper()
	if s.running {
		s.Require().True(s.d.waitIdle(5*time.Second), "the dispatcher settles")
	}
	return s.audits.waitFor(s.T(), n)
}

// snapshot returns the events published so far.
func (s *DispatcherTestSuite) snapshot() []*providers.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*providers.Event(nil), s.published...)
}

// SetupSubTest gives each table case its own mocks and dispatcher.
func (s *DispatcherTestSuite) SetupSubTest() {
	s.SetupTest()
}

func testConfig() engineconfig.BackchannelLogoutConfig {
	return engineconfig.BackchannelLogoutConfig{
		RequestTimeout: 2,
		MaxAttempts:    3,
		RetryDelay:     2,
		MaxInFlight:    16,
		QueueSize:      16,
	}
}

// build creates a stopped dispatcher whose token builder always succeeds.
func (s *DispatcherTestSuite) build(cfg engineconfig.BackchannelLogoutConfig) {
	s.tokens.On("BuildLogoutToken", mock.Anything, mock.Anything).
		Return(&oauth2model.TokenDTO{Token: "logout-token"}, nil).Maybe()
	s.buildWithTokens(cfg)
}

// buildWithTokens creates a stopped dispatcher with the token builder expectations already set. The
// retry delay and shutdown budget are shortened so the tests run in milliseconds.
func (s *DispatcherTestSuite) buildWithTokens(cfg engineconfig.BackchannelLogoutConfig) {
	httpClient := syshttp.Initialize(!s.rejectPrivate).NewHTTPClientWithoutRedirects(
		time.Duration(cfg.RequestTimeout) * time.Second)
	s.d = newDispatcher(cfg, s.tokens, s.clients, httpClient, s.events, s.bus)
	s.d.retryDelay = 10 * time.Millisecond
	s.d.shutdownBudget = time.Second
}

func (s *DispatcherTestSuite) withClient(appID, uri string) {
	s.clients.On("GetOAuthClientByID", mock.Anything, appID).
		Return(&providers.OAuthClient{ID: appID, ClientID: "client-" + appID, BackchannelLogoutURI: uri}, nil).
		Maybe()
}

func (s *DispatcherTestSuite) start() {
	s.d.Start(context.Background())
	s.running = true
	s.T().Cleanup(s.d.Stop)
}

// waitFor blocks until n events were published and returns them.
func (s *DispatcherTestSuite) waitFor(n int) []*providers.Event {
	s.T().Helper()
	s.Require().Eventually(func() bool { return len(s.snapshot()) >= n }, 5*time.Second, 5*time.Millisecond,
		"expected %d events", n)
	return s.snapshot()
}

func terminated(appIDs ...string) session.TerminatedSession {
	ended := session.TerminatedSession{SessionID: "session-1", SubjectID: "user-1", Reason: "sign_out"}
	for _, id := range appIDs {
		ended.Participants = append(ended.Participants, session.Participant{SessionID: "session-1", AppID: id})
	}
	return ended
}

func (s *DispatcherTestSuite) statusServer(statuses ...int) (*httptest.Server, *atomic.Int32) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := int(calls.Add(1))
		status := statuses[len(statuses)-1]
		if n <= len(statuses) {
			status = statuses[n-1]
		}
		if status == http.StatusFound {
			w.Header().Set("Location", "/elsewhere")
		}
		w.WriteHeader(status)
	}))
	s.T().Cleanup(srv.Close)
	return srv, &calls
}

// hangingServer never answers until the test ends.
func (s *DispatcherTestSuite) hangingServer() (*httptest.Server, *atomic.Int32) {
	var calls atomic.Int32
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		<-release
		w.WriteHeader(http.StatusOK)
	}))
	// Cleanups run last first: release the handlers, then close the server.
	s.T().Cleanup(srv.Close)
	s.T().Cleanup(func() { close(release) })
	return srv, &calls
}

// endlessBody is a response body that never ends; it counts what was read and whether it was closed.
type endlessBody struct {
	read   atomic.Int64
	closed atomic.Bool
}

func (b *endlessBody) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'x'
	}
	b.read.Add(int64(len(p)))
	return len(p), nil
}

func (b *endlessBody) Close() error {
	b.closed.Store(true)
	return nil
}

func (s *DispatcherTestSuite) TestDeliversLogoutToken() {
	var got *http.Request
	var form string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		_ = r.ParseForm()
		form = r.PostForm.Get("logout_token")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	s.build(testConfig())
	s.withClient("app-1", srv.URL+"/bcl")
	s.start()

	s.d.OnEvent(syscontext.WithTraceID(context.Background(), "trace-1"), terminated("app-1"))
	events := s.waitFor(1)

	require.NotNil(s.T(), got)
	assert.Equal(s.T(), http.MethodPost, got.Method)
	assert.Equal(s.T(), "application/x-www-form-urlencoded", got.Header.Get("Content-Type"))
	assert.Equal(s.T(), "logout-token", form)

	evt := events[0]
	assert.Equal(s.T(), string(event.EventTypeBackchannelLogoutDelivered), evt.Type)
	assert.Equal(s.T(), providers.StatusSuccess, evt.Status)
	assert.Equal(s.T(), "trace-1", evt.TraceID)
	assert.Equal(s.T(), "client-app-1", evt.Data[event.DataKey.ClientID])
	assert.Equal(s.T(), "app-1", evt.Data[event.DataKey.EntityID])
	assert.Equal(s.T(), "session-1", evt.Data[event.DataKey.SessionID])
	assert.Equal(s.T(), 1, evt.Data[event.DataKey.AttemptNumber])
	assert.Equal(s.T(), http.StatusOK, evt.Data[event.DataKey.HTTPStatus])
	assert.NotContains(s.T(), evt.Data, event.DataKey.Error)

	client := &providers.OAuthClient{ID: "app-1", ClientID: "client-app-1", BackchannelLogoutURI: srv.URL + "/bcl"}
	s.tokens.AssertCalled(s.T(), "BuildLogoutToken", mock.Anything, &tokenservice.LogoutTokenBuildContext{
		OAuthApp:  client,
		SubjectID: "user-1",
		SessionID: "session-1",
	})
}

func (s *DispatcherTestSuite) TestOfflineSessionDoesNotDispatchBackchannelLogout() {
	s.build(testConfig())
	s.withClient("app-1", "https://rp.example.com/bcl")
	s.start()

	ended := terminated("app-1")
	ended.Type = session.TypeOffline
	s.d.OnEvent(context.Background(), ended)

	s.d.Stop()
	assert.Empty(s.T(), s.snapshot(), "offline session termination must not queue or audit a logout delivery")
}

func (s *DispatcherTestSuite) TestClassification() {
	tests := []struct {
		name        string
		statuses    []int
		wantType    providers.EventType
		wantReason  failureReason
		wantAttempt int
		wantCalls   int32
	}{
		{"204 is delivered", []int{http.StatusNoContent}, event.EventTypeBackchannelLogoutDelivered, "", 1, 1},
		{"503 then 200 retries", []int{http.StatusServiceUnavailable, http.StatusOK},
			event.EventTypeBackchannelLogoutDelivered, "", 2, 2},
		{"429 without Retry-After retries", []int{http.StatusTooManyRequests, http.StatusOK},
			event.EventTypeBackchannelLogoutDelivered, "", 2, 2},
		{"5xx exhausts attempts", []int{http.StatusInternalServerError},
			event.EventTypeBackchannelLogoutFailed, reasonServerError, 3, 3},
		{"400 is not retried", []int{http.StatusBadRequest},
			event.EventTypeBackchannelLogoutFailed, reasonRejected, 1, 1},
		{"302 is not followed", []int{http.StatusFound}, event.EventTypeBackchannelLogoutFailed, reasonRejected, 1, 1},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			srv, calls := s.statusServer(tc.statuses...)
			s.build(testConfig())
			s.withClient("app-1", srv.URL)
			s.start()

			s.d.OnEvent(context.Background(), terminated("app-1"))
			evt := s.waitFor(1)[0]

			assert.Equal(s.T(), string(tc.wantType), evt.Type)
			assert.Equal(s.T(), tc.wantAttempt, evt.Data[event.DataKey.AttemptNumber])
			if tc.wantReason != "" {
				assert.Equal(s.T(), string(tc.wantReason), evt.Data[event.DataKey.Error])
			}
			assert.Equal(s.T(), tc.wantCalls, calls.Load())
		})
	}
}

// Many participants fail together, so their retry timers fire together.
func (s *DispatcherTestSuite) TestConcurrentRetries() {
	var mu sync.Mutex
	seen := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen[r.URL.Path]++
		first := seen[r.URL.Path] == 1
		mu.Unlock()
		if first {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cfg := testConfig()
	cfg.MaxInFlight = 64
	s.build(cfg)
	s.d.retryDelay = time.Millisecond
	appIDs := make([]string, 0, 50)
	for i := range 50 {
		id := fmt.Sprintf("app-%d", i)
		appIDs = append(appIDs, id)
		s.withClient(id, srv.URL+"/"+id)
	}
	s.start()

	s.d.OnEvent(context.Background(), terminated(appIDs...))
	events := s.waitFor(len(appIDs))

	for _, evt := range events {
		assert.Equal(s.T(), string(event.EventTypeBackchannelLogoutDelivered), evt.Type)
		assert.Equal(s.T(), 2, evt.Data[event.DataKey.AttemptNumber])
	}
}

func (s *DispatcherTestSuite) TestUnreachableEndpointExhaustsAttempts() {
	srv := httptest.NewServer(http.NotFoundHandler())
	uri := srv.URL
	srv.Close()

	s.build(testConfig())
	s.withClient("app-1", uri)
	s.start()

	s.d.OnEvent(context.Background(), terminated("app-1"))
	evt := s.waitFor(1)[0]

	assert.Equal(s.T(), string(reasonUnreachable), evt.Data[event.DataKey.Error])
	assert.Equal(s.T(), 3, evt.Data[event.DataKey.AttemptNumber])
}

func (s *DispatcherTestSuite) TestPrivateAddressIsTerminal() {
	srv, calls := s.statusServer(http.StatusOK)
	cfg := testConfig()
	s.rejectPrivate = true
	s.build(cfg)
	s.withClient("app-1", srv.URL)
	s.start()

	s.d.OnEvent(context.Background(), terminated("app-1"))
	evt := s.waitFor(1)[0]

	assert.Equal(s.T(), string(reasonPrivateAddress), evt.Data[event.DataKey.Error])
	assert.Equal(s.T(), 1, evt.Data[event.DataKey.AttemptNumber])
	assert.Zero(s.T(), calls.Load())
}

func (s *DispatcherTestSuite) TestSkipsParticipantWithoutURIAndRecordsMissingClient() {
	srv, _ := s.statusServer(http.StatusOK)
	s.build(testConfig())
	s.withClient("no-uri", "")
	s.withClient("app-1", srv.URL)
	// An application that was deleted: no OAuth client and no inbound client either.
	s.clients.On("GetOAuthClientByID", mock.Anything, "gone").
		Return((*providers.OAuthClient)(nil), (*tidcommon.ServiceError)(nil))
	notFound := &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "ACP-1001"}
	s.clients.On("GetInboundClientByID", mock.Anything, "gone").Return((*providers.InboundClient)(nil), notFound)
	// An application that exists but has no OAuth client, such as one signing in through the Flow API.
	s.clients.On("GetOAuthClientByID", mock.Anything, "no-oauth").
		Return((*providers.OAuthClient)(nil), (*tidcommon.ServiceError)(nil))
	s.clients.On("GetInboundClientByID", mock.Anything, "no-oauth").
		Return(&providers.InboundClient{ID: "no-oauth"}, (*tidcommon.ServiceError)(nil))
	s.start()

	s.d.OnEvent(context.Background(), terminated("no-uri", "gone", "no-oauth", "app-1"))
	s.waitFor(2)
	s.d.Stop()

	byApp := map[string]*providers.Event{}
	for _, evt := range s.snapshot() {
		byApp[evt.Data[event.DataKey.EntityID].(string)] = evt
	}
	require.Len(s.T(), byApp, 2)
	assert.Equal(s.T(), string(reasonClientNotFound), byApp["gone"].Data[event.DataKey.Error])
	assert.Equal(s.T(), string(event.EventTypeBackchannelLogoutDelivered), byApp["app-1"].Type)
}

// An application signed in under several organization units is one participant per unit, and gets one
// logout token.
func (s *DispatcherTestSuite) TestNotifiesAnApplicationOnceForAllItsOrganizationUnits() {
	srv, calls := s.statusServer(http.StatusOK)
	s.build(testConfig())
	s.withClient("app-1", srv.URL)
	s.withClient("app-2", srv.URL)
	s.start()

	ended := terminated()
	ended.Participants = []session.Participant{
		{SessionID: "session-1", AppID: "app-1", OUID: "ou-x", TokenFamilyID: "tfid-x"},
		{SessionID: "session-1", AppID: "app-2", OUID: "ou-x", TokenFamilyID: "tfid-z"},
		{SessionID: "session-1", AppID: "app-1", OUID: "ou-y", TokenFamilyID: "tfid-y"},
	}
	s.d.OnEvent(context.Background(), ended)
	s.waitFor(2)
	s.d.Stop()

	assert.Equal(s.T(), int32(2), calls.Load())
	delivered := map[string]int{}
	for _, evt := range s.snapshot() {
		delivered[evt.Data[event.DataKey.EntityID].(string)]++
	}
	assert.Equal(s.T(), map[string]int{"app-1": 1, "app-2": 1}, delivered)
}

// On sign-out the worker reads the client, and a failed read is retried like a failed attempt.
func (s *DispatcherTestSuite) TestClientReadFailureIsRetried() {
	srv, calls := s.statusServer(http.StatusOK)
	s.build(testConfig())
	client := &providers.OAuthClient{ID: "app-1", ClientID: "client-app-1", BackchannelLogoutURI: srv.URL}
	s.clients.On("GetOAuthClientByID", mock.Anything, "app-1").Return(nil, &tidcommon.InternalServerError).Once()
	s.clients.On("GetOAuthClientByID", mock.Anything, "app-1").Return(client, nil).Once()
	s.start()

	s.d.OnEvent(context.Background(), terminated("app-1"))
	evt := s.waitFor(1)[0]

	assert.Equal(s.T(), string(event.EventTypeBackchannelLogoutDelivered), evt.Type)
	assert.Equal(s.T(), 2, evt.Data[event.DataKey.AttemptNumber])
	assert.Equal(s.T(), int32(1), calls.Load())
}

// A revocation reads the client when the session ends. A failed read still queues the delivery, and the worker
// reads the client again before its first attempt.
func (s *DispatcherTestSuite) TestRevocationClientReadFailureIsReadAgainBeforeTheFirstAttempt() {
	srv, calls := s.statusServer(http.StatusOK)
	s.build(testConfig())
	client := &providers.OAuthClient{ID: "app-1", ClientID: "client-app-1", BackchannelLogoutURI: srv.URL}
	s.clients.On("GetOAuthClientByID", mock.Anything, "app-1").Return(nil, &tidcommon.InternalServerError).Once()
	s.clients.On("GetOAuthClientByID", mock.Anything, "app-1").Return(client, nil).Once()
	recorder := sessionmock.NewNotificationRecorderInterfaceMock(s.T())
	recorder.EXPECT().Record("app-1", session.NotificationStatusRequested,
		session.NotificationChannelBackchannelLogout).Once()
	s.start()

	ended := terminated("app-1")
	ended.Notifications = recorder
	s.d.OnEvent(context.Background(), ended)
	evt := s.waitFor(1)[0]

	assert.Equal(s.T(), string(event.EventTypeBackchannelLogoutDelivered), evt.Type)
	assert.Equal(s.T(), 1, evt.Data[event.DataKey.AttemptNumber])
	assert.Equal(s.T(), int32(1), calls.Load())
}

func (s *DispatcherTestSuite) TestClientReadFailureExhaustsAttempts() {
	s.build(testConfig())
	s.clients.On("GetOAuthClientByID", mock.Anything, "app-1").Return(nil, &tidcommon.InternalServerError)
	s.start()

	var evt *providers.Event
	out := testhelpers.CaptureLogs(s.T(), "INFO", func() {
		s.d.OnEvent(context.Background(), terminated("app-1"))
		evt = s.waitFor(1)[0]
	})

	assert.Equal(s.T(), string(reasonServerError), evt.Data[event.DataKey.Error])
	assert.Equal(s.T(), 3, evt.Data[event.DataKey.AttemptNumber])
	s.clients.AssertNumberOfCalls(s.T(), "GetOAuthClientByID", 3)
	assert.Contains(s.T(), out, tidcommon.InternalServerError.Code, "the warning carries the lookup's cause")
}

func (s *DispatcherTestSuite) TestInboundClientReadFailureIsRetried() {
	srv, calls := s.statusServer(http.StatusOK)
	s.build(testConfig())
	s.clients.On("GetOAuthClientByID", mock.Anything, "app-1").
		Return((*providers.OAuthClient)(nil), (*tidcommon.ServiceError)(nil)).Once()
	s.clients.On("GetInboundClientByID", mock.Anything, "app-1").
		Return((*providers.InboundClient)(nil), &tidcommon.InternalServerError).Once()
	s.withClient("app-1", srv.URL)
	s.start()

	s.d.OnEvent(context.Background(), terminated("app-1"))
	evt := s.waitFor(1)[0]

	assert.Equal(s.T(), string(event.EventTypeBackchannelLogoutDelivered), evt.Type)
	assert.Equal(s.T(), 2, evt.Data[event.DataKey.AttemptNumber])
	assert.Equal(s.T(), int32(1), calls.Load())
}

func (s *DispatcherTestSuite) TestTokenBuildFailureIsRetriedThenRecorded() {
	srv, calls := s.statusServer(http.StatusOK)
	cfg := testConfig()
	s.tokens.On("BuildLogoutToken", mock.Anything, mock.Anything).Return(nil, errors.New("no signing key"))
	s.buildWithTokens(cfg)
	s.withClient("app-1", srv.URL)
	s.start()

	s.d.OnEvent(context.Background(), terminated("app-1"))
	evt := s.waitFor(1)[0]

	assert.Equal(s.T(), string(reasonServerError), evt.Data[event.DataKey.Error])
	assert.Equal(s.T(), 3, evt.Data[event.DataKey.AttemptNumber])
	assert.Zero(s.T(), calls.Load())
	s.tokens.AssertNumberOfCalls(s.T(), "BuildLogoutToken", 3)
}

func (s *DispatcherTestSuite) TestRecoversPanicInAttempt() {
	cfg := testConfig()
	s.tokens.On("BuildLogoutToken", mock.Anything, mock.Anything).Run(func(mock.Arguments) { panic("boom") })
	s.buildWithTokens(cfg)
	s.withClient("app-1", "https://rp.example.com/bcl")
	s.start()

	s.d.OnEvent(context.Background(), terminated("app-1"))
	evt := s.waitFor(1)[0]

	assert.Equal(s.T(), string(reasonServerError), evt.Data[event.DataKey.Error])
}

// Before OnEvent returns, the dispatcher records how it asked each participating application: a request queued
// for one with a URI or whose client read failed, none for one that registered no URI or has no OAuth client, and
// a failure for one that no longer exists. Only the applications to deliver to are queued.
func (s *DispatcherTestSuite) TestRecordsHowEachParticipantWasAsked() {
	s.build(testConfig())
	// Mark the dispatcher started without workers, so the queue keeps what OnEvent put on it.
	s.d.started = true
	s.d.ctx, s.d.cancel = context.WithCancel(context.Background())
	defer s.d.cancel()
	s.withClient("app-1", "https://rp.example.com/bcl")
	s.withClient("no-uri", "")
	s.clients.On("GetOAuthClientByID", mock.Anything, "no-oauth").
		Return((*providers.OAuthClient)(nil), (*tidcommon.ServiceError)(nil))
	s.clients.On("GetInboundClientByID", mock.Anything, "no-oauth").
		Return(&providers.InboundClient{ID: "no-oauth"}, (*tidcommon.ServiceError)(nil))
	s.clients.On("GetOAuthClientByID", mock.Anything, "gone").
		Return((*providers.OAuthClient)(nil), (*tidcommon.ServiceError)(nil))
	notFound := &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "ACP-1001"}
	s.clients.On("GetInboundClientByID", mock.Anything, "gone").Return((*providers.InboundClient)(nil), notFound)
	s.clients.On("GetOAuthClientByID", mock.Anything, "read-fails").Return(nil, &tidcommon.InternalServerError)
	recorder := sessionmock.NewNotificationRecorderInterfaceMock(s.T())
	bcl := session.NotificationChannelBackchannelLogout
	recorder.EXPECT().Record("app-1", session.NotificationStatusRequested, bcl).Once()
	recorder.EXPECT().Record("read-fails", session.NotificationStatusRequested, bcl).Once()
	recorder.EXPECT().Record("no-uri", session.NotificationStatusNotSupported, session.NotificationChannel("")).Once()
	recorder.EXPECT().Record("no-oauth", session.NotificationStatusNotSupported, session.NotificationChannel("")).Once()
	recorder.EXPECT().Record("gone", session.NotificationStatusFailed, bcl).Once()

	ended := terminated("app-1", "no-uri", "no-oauth", "gone", "read-fails")
	ended.Notifications = recorder
	s.d.OnEvent(context.Background(), ended)

	s.Require().Len(s.d.intake, 1)
	queued := <-s.d.intake
	appIDs := make([]string, 0, len(queued.jobs))
	for _, j := range queued.jobs {
		appIDs = append(appIDs, j.appID)
	}
	assert.ElementsMatch(s.T(), []string{"app-1", "read-fails"}, appIDs)
}

// A revocation's client reads share one request_timeout. A read that blocks ends when it runs out, and its
// application is still queued, as for any failed read.
func (s *DispatcherTestSuite) TestRevocationClientReadsStopAtTheRequestTimeout() {
	s.build(testConfig())
	s.d.lookupTimeout = 20 * time.Millisecond
	s.d.started = true
	s.d.ctx, s.d.cancel = context.WithCancel(context.Background())
	defer s.d.cancel()
	var deadlines []time.Time
	s.clients.EXPECT().GetOAuthClientByID(mock.Anything, mock.Anything).
		RunAndReturn(func(ctx context.Context, _ string) (*providers.OAuthClient, *tidcommon.ServiceError) {
			deadline, ok := ctx.Deadline()
			s.True(ok, "the read has a deadline")
			deadlines = append(deadlines, deadline)
			<-ctx.Done()
			return nil, &tidcommon.InternalServerError
		}).Times(2)
	recorder := sessionmock.NewNotificationRecorderInterfaceMock(s.T())
	bcl := session.NotificationChannelBackchannelLogout
	recorder.EXPECT().Record("app-1", session.NotificationStatusRequested, bcl).Once()
	recorder.EXPECT().Record("app-2", session.NotificationStatusRequested, bcl).Once()

	ended := terminated("app-1", "app-2")
	ended.Notifications = recorder
	done := make(chan struct{})
	go func() {
		s.d.OnEvent(context.Background(), ended)
		close(done)
	}()
	s.Require().Eventually(func() bool {
		select {
		case <-done:
			return true
		default:
			return false
		}
	}, 5*time.Second, 5*time.Millisecond, "OnEvent returns once request_timeout runs out")

	s.Require().Len(deadlines, 2)
	s.Equal(deadlines[0], deadlines[1], "both reads share one deadline")
	s.Require().Len(s.d.intake, 1)
	s.Len((<-s.d.intake).jobs, 2)
}

// A termination that can't be queued records a failure for each application it would have delivered to, and
// leaves one that takes no request as not supported.
func (s *DispatcherTestSuite) TestRecordsAFailureWhenTheTerminationCannotBeQueued() {
	s.build(testConfig())
	s.withClient("app-1", "https://rp.example.com/bcl")
	s.withClient("no-uri", "")
	recorder := sessionmock.NewNotificationRecorderInterfaceMock(s.T())
	recorder.EXPECT().Record("app-1", session.NotificationStatusFailed,
		session.NotificationChannelBackchannelLogout).Once()
	recorder.EXPECT().Record("no-uri", session.NotificationStatusNotSupported, session.NotificationChannel("")).Once()

	ended := terminated("app-1", "no-uri")
	ended.Notifications = recorder
	s.d.OnEvent(context.Background(), ended)

	events := s.waitFor(1)
	s.Require().Len(events, 1, "only the application it would have delivered to is recorded")
	assert.Equal(s.T(), "app-1", events[0].Data[event.DataKey.EntityID])
	assert.Equal(s.T(), string(reasonShutdown), events[0].Data[event.DataKey.Error])
}

// A revocation with no application to deliver to takes no place on the queue and records no failure.
func (s *DispatcherTestSuite) TestQueuesNothingWithoutAnApplicationToDeliverTo() {
	s.build(testConfig())
	s.d.started = true
	s.d.ctx, s.d.cancel = context.WithCancel(context.Background())
	defer s.d.cancel()
	s.withClient("no-uri", "")
	recorder := sessionmock.NewNotificationRecorderInterfaceMock(s.T())
	recorder.EXPECT().Record("no-uri", session.NotificationStatusNotSupported, session.NotificationChannel("")).Once()

	ended := terminated("no-uri")
	ended.Notifications = recorder
	s.d.OnEvent(context.Background(), ended)

	assert.Empty(s.T(), s.d.intake)
	assert.Empty(s.T(), s.snapshot())
}

// A termination that reports nothing, such as a sign-out, queues every application and reads no client on the
// terminating request: the worker reads each one.
func (s *DispatcherTestSuite) TestSignOutQueuesEveryApplicationWithoutReadingItsClient() {
	s.build(testConfig())
	s.d.started = true
	s.d.ctx, s.d.cancel = context.WithCancel(context.Background())
	defer s.d.cancel()

	s.d.OnEvent(context.Background(), terminated("app-1", "no-uri"))

	s.Require().Len(s.d.intake, 1)
	queued := <-s.d.intake
	appIDs := make([]string, 0, len(queued.jobs))
	for _, j := range queued.jobs {
		appIDs = append(appIDs, j.appID)
		s.Nil(j.client, "the worker reads the client")
	}
	assert.ElementsMatch(s.T(), []string{"app-1", "no-uri"}, appIDs)
	s.clients.AssertNotCalled(s.T(), "GetOAuthClientByID", mock.Anything, mock.Anything)
}

func (s *DispatcherTestSuite) TestQueueFullDropsWithoutBlocking() {
	cfg := testConfig()
	cfg.QueueSize = 1
	s.build(cfg)
	// Mark the dispatcher started without workers, so nothing drains the queue.
	s.d.started = true
	s.d.ctx, s.d.cancel = context.WithCancel(context.Background())
	defer s.d.cancel()

	s.d.OnEvent(context.Background(), terminated("app-1"))
	s.d.OnEvent(context.Background(), terminated("app-2", "app-3"))

	events := s.waitFor(2)
	require.Len(s.T(), events, 2)
	for _, evt := range events {
		assert.Equal(s.T(), string(reasonQueueFull), evt.Data[event.DataKey.Error])
	}
	assert.Len(s.T(), s.d.intake, 1)
}

// A dropped termination writes one warning for the whole termination but still publishes an event
// for every participant.
func (s *DispatcherTestSuite) TestQueueFullLogsOncePerTermination() {
	cfg := testConfig()
	cfg.QueueSize = 1
	s.build(cfg)
	// Mark the dispatcher started without workers, so nothing drains the queue.
	s.d.started = true
	s.d.ctx, s.d.cancel = context.WithCancel(context.Background())
	defer s.d.cancel()
	s.d.OnEvent(context.Background(), terminated("app-1"))

	out := testhelpers.CaptureLogs(s.T(), "INFO", func() {
		s.d.OnEvent(context.Background(), terminated("app-2", "app-3", "app-4"))
	})

	lines := strings.Split(strings.TrimSpace(out), "\n")
	s.Require().Len(lines, 1, "one warning for the dropped termination: %s", out)
	for _, want := range []string{"level=WARN", "notifications dropped", "sessionID=session-1", "participants=3",
		"reason=queue_full"} {
		assert.Contains(s.T(), lines[0], want)
	}
	assert.Len(s.T(), s.waitFor(3), 3, "one event per dropped participant")
}

// Each participating application gets one audit event with its outcome, linked to its termination by the session
// and the terminating request's trace id: delivered, failed with its reason, or not supported with no channel. The
// deployment is the actor, and no event names the subject.
func (s *DispatcherTestSuite) TestAuditsEachParticipantsOutcome() {
	accepting, _ := s.statusServer(http.StatusOK)
	rejecting, _ := s.statusServer(http.StatusBadRequest)
	s.build(testConfig())
	s.withClient("app-ok", accepting.URL+"/bcl")
	s.withClient("app-rejects", rejecting.URL+"/bcl")
	s.withClient("no-uri", "")
	s.clients.On("GetOAuthClientByID", mock.Anything, "gone").
		Return((*providers.OAuthClient)(nil), (*tidcommon.ServiceError)(nil))
	s.clients.On("GetInboundClientByID", mock.Anything, "gone").Return((*providers.InboundClient)(nil),
		&tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "ACP-1001"})
	s.start()

	s.d.OnEvent(syscontext.WithTraceID(context.Background(), "trace-1"),
		terminated("app-ok", "app-rejects", "no-uri", "gone"))

	audits := s.waitForAudits(4)
	for participant, want := range map[string]struct {
		notification string
		outcome      audit.Outcome
	}{
		"app-ok":      {"delivered", audit.OutcomeSucceeded},
		"app-rejects": {"failed", audit.OutcomeFailed(string(reasonRejected))},
		"gone":        {"failed", audit.OutcomeFailed(string(reasonClientNotFound))},
		"no-uri":      {"not_supported", audit.OutcomeSucceeded},
	} {
		got := audits[participant]
		s.Equal(audit.EventSessionParticipantNotify, got.name, participant)
		s.Equal("trace-1", got.traceID, participant)
		s.Equal(audit.Ref{Type: audit.TargetTypeSession, ID: "session-1"}, got.payload.Target(), participant)
		s.Equal(audit.ActionNotify, got.payload.Action(), participant)
		s.Equal(audit.Actor{Type: audit.ActorTypeSystem}, got.payload.Actor(), participant)
		s.Equal(audit.Ref{}, got.payload.Subject(), "%s: the subject is never named", participant)
		s.Equal(want.outcome, got.payload.Outcome(), participant)
		details := map[string]string{"trigger": "sign_out", "participant": participant,
			"notification": want.notification}
		if want.notification != "not_supported" {
			details["channel"] = "backchannel_logout"
		}
		s.Equal(details, got.payload.Details(), participant)
	}
}

// A revocation audits an application that takes no sign-out request when it reads its client, since it is never
// queued, under the termination's trigger.
func (s *DispatcherTestSuite) TestRevocationAuditsAnApplicationWithoutAURIOnTheRequest() {
	s.build(testConfig())
	s.d.started = true
	s.d.ctx, s.d.cancel = context.WithCancel(context.Background())
	defer s.d.cancel()
	s.withClient("no-uri", "")
	recorder := sessionmock.NewNotificationRecorderInterfaceMock(s.T())
	recorder.EXPECT().Record("no-uri", session.NotificationStatusNotSupported, session.NotificationChannel("")).Once()

	ended := terminated("no-uri")
	ended.Reason = session.TerminationReasonSessionRevocation
	ended.Notifications = recorder
	s.d.OnEvent(context.Background(), ended)

	got := s.waitForAudits(1)["no-uri"]
	s.Equal(map[string]string{"trigger": "session_revocation", "participant": "no-uri",
		"notification": "not_supported"}, got.payload.Details())
	s.Empty(s.d.intake)
}

// A termination dropped on a full queue is audited as failed for each of its applications.
func (s *DispatcherTestSuite) TestAuditsADroppedTerminationAsFailed() {
	cfg := testConfig()
	cfg.QueueSize = 1
	s.build(cfg)
	// Mark the dispatcher started without workers, so nothing drains the queue.
	s.d.started = true
	s.d.ctx, s.d.cancel = context.WithCancel(context.Background())
	defer s.d.cancel()
	s.d.OnEvent(context.Background(), terminated("app-1"))

	s.d.OnEvent(context.Background(), terminated("app-2", "app-3"))

	audits := s.waitForAudits(2)
	for _, participant := range []string{"app-2", "app-3"} {
		s.Equal(audit.OutcomeFailed(string(reasonQueueFull)), audits[participant].payload.Outcome(), participant)
		s.Equal("failed", audits[participant].payload.Details()[audit.DetailNotification], participant)
	}
}

// A bulk termination goes to the backlog and OnEvent returns at once, so the bulk call never takes the place a
// sign-out needs on the queue, however many sessions it ends, and nothing is dropped.
func (s *DispatcherTestSuite) TestBulkTerminationGoesToTheBacklog() {
	cfg := testConfig()
	cfg.QueueSize = 1
	s.build(cfg)
	// Started without workers, so the test sees where each termination went.
	s.d.started = true
	s.d.ctx, s.d.cancel = context.WithCancel(context.Background())
	defer s.d.cancel()
	bulk := terminated("app-2", "app-3")
	bulk.Bulk = true

	s.d.OnEvent(context.Background(), bulk)
	s.d.OnEvent(context.Background(), bulk)
	s.d.OnEvent(context.Background(), terminated("app-1"))

	s.Require().Len(s.d.intake, 1, "the sign-out takes the queue's one place")
	s.Equal("app-1", (<-s.d.intake).jobs[0].appID)
	s.Len(s.d.backlog, 2, "the backlog holds more than the queue does")
	s.Empty(s.snapshot(), "nothing was dropped")
}

// A worker takes from the backlog only once the queues are empty, so a sign-out, or a retry, that arrives after a
// bulk call is delivered first.
func (s *DispatcherTestSuite) TestWorkersTakeTheBacklogOnlyOnceTheQueuesAreEmpty() {
	for _, tc := range []struct {
		name  string
		first func(d *dispatcher, uri string)
	}{
		{"a sign-out", func(d *dispatcher, _ string) {
			d.OnEvent(context.Background(), terminated("app-first"))
		}},
		{"a retry", func(d *dispatcher, uri string) {
			d.outstanding.Add(1)
			d.retries <- &job{sessionID: "session-1", subjectID: "user-1", appID: "app-first", trigger: "sign_out",
				attempt: 2, client: &providers.OAuthClient{ID: "app-first", BackchannelLogoutURI: uri}}
		}},
	} {
		s.Run(tc.name, func() {
			var (
				mu    sync.Mutex
				order []string
			)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				order = append(order, r.URL.Path)
				mu.Unlock()
				w.WriteHeader(http.StatusOK)
			}))
			s.T().Cleanup(srv.Close)
			cfg := testConfig()
			cfg.MaxInFlight = 1
			s.build(cfg)
			s.withClient("app-bulk", srv.URL+"/bulk")
			s.withClient("app-first", srv.URL+"/first")
			// Started without workers, so both are waiting when the one worker runs.
			s.d.started = true
			s.d.ctx, s.d.cancel = context.WithCancel(context.Background())
			bulk := terminated("app-bulk")
			bulk.Bulk = true
			s.d.OnEvent(context.Background(), bulk)
			tc.first(s.d, srv.URL+"/first")

			s.d.workers.Add(1)
			go s.d.work()
			s.running = true
			defer func() {
				s.d.cancel()
				s.d.workers.Wait()
			}()

			s.waitForAudits(2)
			mu.Lock()
			defer mu.Unlock()
			s.Equal([]string{"/first", "/bulk"}, order)
		})
	}
}

// A worker the backlog's signal woke while a sign-out, or a retry, was waiting too puts the signal back and takes that
// first: Go picks at random among ready cases, so the worker can't rely on the select's order.
func (s *DispatcherTestSuite) TestAWorkerWokenForTheBacklogTakesWaitingWorkFirst() {
	for _, tc := range []struct {
		name  string
		queue func(d *dispatcher)
		take  func(d *dispatcher)
	}{
		{"a sign-out",
			func(d *dispatcher) { d.OnEvent(context.Background(), terminated("app-first")) },
			func(d *dispatcher) { <-d.intake }},
		{"a retry",
			func(d *dispatcher) { d.retries <- &job{appID: "app-first", attempt: 2} },
			func(d *dispatcher) { <-d.retries }},
	} {
		s.Run(tc.name, func() {
			s.build(testConfig())
			// Started without workers, so the test plays the worker.
			s.d.started = true
			s.d.ctx, s.d.cancel = context.WithCancel(context.Background())
			defer s.d.cancel()
			bulk := terminated("app-bulk")
			bulk.Bulk = true
			s.d.OnEvent(context.Background(), bulk)
			tc.queue(s.d)
			select {
			case <-s.d.held:
			default:
				s.FailNow("the bulk termination signals the backlog")
			}

			_, ok := s.d.takeBulk()

			s.False(ok, "the waiting work goes first")
			s.Len(s.d.backlog, 1)
			s.Len(s.d.held, 1, "the signal is put back for after it")
			tc.take(s.d)
			t, ok := s.d.takeBulk()
			s.Require().True(ok)
			s.Equal("app-bulk", t.jobs[0].appID)
		})
	}
}

// A job back from a wait returns to where it came from: a bulk job to the backlog, so it never takes a sign-out's turn
// on the retry queue, and any other job to the retry queue.
func (s *DispatcherTestSuite) TestAJobBackFromAWaitReturnsToItsQueue() {
	for _, tc := range []struct {
		name string
		bulk bool
	}{{"a bulk job", true}, {"a sign-out's job", false}} {
		s.Run(tc.name, func() {
			s.build(testConfig())
			s.d.ctx, s.d.cancel = context.WithCancel(context.Background())
			defer s.d.cancel()
			j := &job{sessionID: "session-1", appID: "app-1", attempt: 1, bulk: tc.bulk}
			s.d.pending[j] = nil
			s.d.outstanding.Add(1)

			s.d.retry(j)

			if tc.bulk {
				s.Empty(s.d.retries)
				s.Require().Len(s.d.backlog, 1)
				s.Same(j, s.d.backlog[0].jobs[0])
				return
			}
			s.Empty(s.d.backlog)
			s.Require().Len(s.d.retries, 1)
			s.Same(j, <-s.d.retries)
		})
	}
}

// A bulk job back from a wait for a retry is launched from the backlog as it is: its client is not read again, and it
// keeps its attempt.
func (s *DispatcherTestSuite) TestABulkJobBackFromAWaitIsLaunchedAsItIs() {
	srv, calls := s.statusServer(http.StatusOK)
	s.build(testConfig())
	j := &job{traceID: "trace-1", sessionID: "session-1", subjectID: "user-1", appID: "app-bulk",
		trigger: "subject_revocation", attempt: 2, bulk: true,
		client: &providers.OAuthClient{ID: "app-bulk", ClientID: "client-app-bulk", BackchannelLogoutURI: srv.URL}}
	s.d.outstanding.Add(1)
	s.d.hold(termination{traceID: j.traceID, sessionID: j.sessionID, jobs: []*job{j}})

	s.start()

	events := s.waitFor(1)
	s.Equal(string(event.EventTypeBackchannelLogoutDelivered), events[0].Type)
	s.Equal(2, events[0].Data[event.DataKey.AttemptNumber])
	s.EqualValues(1, calls.Load())
	s.clients.AssertNotCalled(s.T(), "GetOAuthClientByID", mock.Anything, "app-bulk")
}

// A bulk job whose first attempt was put off after its client was read reads the client again in that attempt, so a
// URI removed while it waited gets no delivery, and the application is audited as not supported.
func (s *DispatcherTestSuite) TestABulkJobWhoseFirstAttemptWasPutOffReadsItsClientAgain() {
	srv, calls := s.statusServer(http.StatusOK)
	s.build(testConfig())
	s.withClient("app-bulk", "")
	j := &job{traceID: "trace-1", sessionID: "session-1", subjectID: "user-1", appID: "app-bulk",
		trigger: "subject_revocation", attempt: 1, bulk: true,
		client: &providers.OAuthClient{ID: "app-bulk", ClientID: "client-app-bulk", BackchannelLogoutURI: srv.URL}}
	s.d.outstanding.Add(1)
	s.d.hold(termination{traceID: j.traceID, sessionID: j.sessionID, jobs: []*job{j}})

	s.start()

	got := s.waitForAudits(1)["app-bulk"]
	s.Equal("not_supported", got.payload.Details()[audit.DetailNotification])
	s.Zero(calls.Load(), "nothing goes to the URI read before the wait")
	s.Empty(s.snapshot(), "an application with no URI gets no observability event")
}

// A worker on a bulk termination puts the jobs it hasn't launched back in the backlog instead of holding the worker a
// sign-out needs: before the next job while a sign-out is waiting, and when every permit is taken.
func (s *DispatcherTestSuite) TestABulkJobGoesBackToTheBacklogInsteadOfHoldingTheWorker() {
	for _, tc := range []struct {
		name    string
		prepare func(d *dispatcher)
		// attempt is the first job's once it is back: 1 when its client was read before it went back.
		attempt int
	}{
		{"for a waiting sign-out", func(d *dispatcher) { d.intake <- termination{sessionID: "session-2"} }, 0},
		{"with every permit taken", func(d *dispatcher) { d.inFlight <- struct{}{} }, 1},
	} {
		s.Run(tc.name, func() {
			cfg := testConfig()
			cfg.MaxInFlight = 1
			s.build(cfg)
			s.withClient("app-1", "https://rp1.example/logout")
			s.withClient("app-2", "https://rp2.example/logout")
			s.d.ctx, s.d.cancel = context.WithCancel(context.Background())
			defer s.d.cancel()
			jobs := []*job{
				{sessionID: "session-1", appID: "app-1", bulk: true},
				{sessionID: "session-1", appID: "app-2", bulk: true},
			}
			tc.prepare(s.d)
			permits := len(s.d.inFlight)
			done := make(chan struct{})

			go func() {
				defer close(done)
				s.d.expand(termination{sessionID: "session-1", jobs: jobs})
			}()

			select {
			case <-done:
			case <-time.After(time.Second):
				s.FailNow("the worker waits for a permit")
			}
			s.Require().Len(s.d.backlog, 1)
			s.Equal(jobs, s.d.backlog[0].jobs, "both jobs go back, in order")
			s.Equal(tc.attempt, jobs[0].attempt)
			s.Zero(jobs[1].attempt, "the second job's client is read once it is taken up again")
			s.Len(s.d.held, 1, "a worker is woken for the backlog")
			s.Len(s.d.inFlight, permits, "no permit is taken")
			s.Empty(s.d.clientInFlight, "no relying party's share is held")
			s.Empty(s.snapshot(), "nothing is attempted")
		})
	}
}

// A worker woken for the backlog while every permit is taken leaves the bulk termination there without putting the
// signal back, and the next permit released wakes a worker for it.
func (s *DispatcherTestSuite) TestABulkTerminationWaitsInTheBacklogForAFreePermit() {
	cfg := testConfig()
	cfg.MaxInFlight = 1
	s.build(cfg)
	// Started without workers, so the test plays the worker.
	s.d.started = true
	s.d.ctx, s.d.cancel = context.WithCancel(context.Background())
	defer s.d.cancel()
	s.d.inFlight <- struct{}{}
	bulk := terminated("app-bulk")
	bulk.Bulk = true
	s.d.OnEvent(context.Background(), bulk)
	<-s.d.held

	_, ok := s.d.takeBulk()

	s.False(ok, "no permit is free")
	s.Len(s.d.backlog, 1)
	s.Empty(s.d.held, "the signal waits for a released permit")
	s.d.releasePermit()
	s.Require().Len(s.d.held, 1, "a released permit wakes a worker for the backlog")
	t, ok := s.d.takeBulk()
	s.Require().True(ok)
	s.Equal("app-bulk", t.jobs[0].appID)
}

// A sign-out that arrives while a bulk termination's first delivery holds the only permit is delivered before the
// termination's next job: the worker doesn't wait for a permit for that job, so it takes the sign-out, which gets the
// next permit released. The client is a mock that holds the first delivery until the test frees it, so no request
// timeout plays a part.
func (s *DispatcherTestSuite) TestASignOutGoesAheadOfABulkJobWaitingForAPermit() {
	var (
		mu    sync.Mutex
		order []string
		once  sync.Once
	)
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	free := func() { once.Do(func() { close(release) }) }
	httpClient := httpmock.NewHTTPClientInterfaceMock(s.T())
	httpClient.EXPECT().Do(mock.Anything).RunAndReturn(func(req *http.Request) (*http.Response, error) {
		mu.Lock()
		order = append(order, req.URL.Path)
		mu.Unlock()
		if req.URL.Path == "/bulk-1" {
			select {
			case entered <- struct{}{}:
			default:
			}
			<-release
		}
		return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
	})
	s.tokens.On("BuildLogoutToken", mock.Anything, mock.Anything).
		Return(&oauth2model.TokenDTO{Token: "logout-token"}, nil).Maybe()
	cfg := testConfig()
	cfg.MaxInFlight = 1
	s.d = newDispatcher(cfg, s.tokens, s.clients, httpClient, s.events, s.bus)
	s.d.retryDelay = 10 * time.Millisecond
	s.d.shutdownBudget = time.Second
	s.d.workerCount = 1
	s.withClient("app-bulk-1", "https://rp.example/bulk-1")
	s.withClient("app-bulk-2", "https://rp.example/bulk-2")
	s.withClient("app-first", "https://rp.example/first")
	s.start()
	// Cleanups run last first: free a held delivery before Stop waits for it.
	s.T().Cleanup(free)
	bulk := terminated("app-bulk-1", "app-bulk-2")
	bulk.Bulk = true
	s.d.OnEvent(context.Background(), bulk)
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		s.FailNow("the first bulk delivery never started")
	}
	// The sign-out waits for the second job to be back in the backlog, so that job can't take the permit freed next.
	s.Require().Eventually(func() bool {
		s.d.backlogMu.Lock()
		defer s.d.backlogMu.Unlock()
		return len(s.d.backlog) == 1 && s.d.backlog[0].jobs[0].appID == "app-bulk-2"
	}, 5*time.Second, time.Millisecond, "the worker puts the second bulk job back in the backlog")

	s.d.OnEvent(context.Background(), terminated("app-first"))
	free()

	s.waitForAudits(3)
	mu.Lock()
	defer mu.Unlock()
	s.Equal([]string{"/bulk-1", "/first", "/bulk-2"}, order)
}

// Stop records what the backlog still holds as dropped, and audits it as failed, like the termination left on the
// queue.
func (s *DispatcherTestSuite) TestStopDropsWhatTheBacklogStillHolds() {
	cfg := testConfig()
	cfg.QueueSize = 1
	s.build(cfg)
	// No workers, so the queue and the backlog keep what they hold until Stop gives up on them.
	s.d.workerCount = 0
	s.d.shutdownBudget = 20 * time.Millisecond
	s.d.Start(context.Background())
	s.d.OnEvent(context.Background(), terminated("app-1"))
	bulk := terminated("app-2")
	bulk.Bulk = true
	s.d.OnEvent(context.Background(), bulk)

	s.d.Stop()

	for _, evt := range s.waitFor(2) {
		s.Equal(string(reasonShutdown), evt.Data[event.DataKey.Error])
	}
	audits := s.waitForAudits(2)
	for _, participant := range []string{"app-1", "app-2"} {
		s.Equal(audit.OutcomeFailed(string(reasonShutdown)), audits[participant].payload.Outcome(), participant)
	}
	s.Empty(s.d.intake)
	s.Empty(s.d.backlog)
}

func (s *DispatcherTestSuite) TestEventBeforeStartOrAfterStopIsRecorded() {
	s.build(testConfig())
	s.d.OnEvent(context.Background(), terminated("app-1"))

	s.d.Start(context.Background())
	s.d.Stop()
	s.d.Stop()
	s.d.OnEvent(context.Background(), terminated("app-2"))

	events := s.waitFor(2)
	for _, evt := range events {
		assert.Equal(s.T(), string(reasonShutdown), evt.Data[event.DataKey.Error])
	}
}

func (s *DispatcherTestSuite) TestStopBeforeStartDoesNotPreventLaterStop() {
	srv, _ := s.statusServer(http.StatusOK)
	s.build(testConfig())
	s.withClient("app-1", srv.URL)

	s.d.Stop()
	s.d.Start(context.Background())
	s.d.OnEvent(context.Background(), terminated("app-1"))
	s.d.Stop()

	events := s.snapshot()
	require.Len(s.T(), events, 1)
	assert.Equal(s.T(), string(event.EventTypeBackchannelLogoutDelivered), events[0].Type)
	assert.Error(s.T(), s.d.ctx.Err(), "the second Stop must stop the workers")
}

func (s *DispatcherTestSuite) TestBoundsInFlightDeliveries() {
	var current, peak atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := current.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
		current.Add(-1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cfg := testConfig()
	cfg.MaxInFlight = 2
	s.build(cfg)
	appIDs := []string{"a", "b", "c", "d", "e", "f"}
	for _, id := range appIDs {
		s.withClient(id, srv.URL)
	}
	s.start()

	s.d.OnEvent(context.Background(), terminated(appIDs...))
	s.waitFor(len(appIDs))

	assert.LessOrEqual(s.T(), peak.Load(), int32(2))
}

// A relying party whose endpoint hangs holds at most its share of max_in_flight, so a healthy
// relying party in the same terminations is still delivered to promptly (spec R6).
func (s *DispatcherTestSuite) TestHangingClientCannotTakeEveryPermit() {
	hanging, _ := s.hangingServer()
	healthy, healthyCalls := s.statusServer(http.StatusOK)
	cfg := testConfig()
	cfg.MaxInFlight = 2
	s.build(cfg)
	s.withClient("slow", hanging.URL)
	s.withClient("healthy", healthy.URL)
	s.start()
	s.Require().Equal(1, s.d.clientLimit)

	for range 3 {
		s.d.OnEvent(context.Background(), terminated("slow", "healthy"))
	}

	s.Require().Eventually(func() bool { return healthyCalls.Load() == 3 }, 2*time.Second, 5*time.Millisecond,
		"the healthy relying party must not wait behind the hanging one")
	s.d.mu.RLock()
	defer s.d.mu.RUnlock()
	assert.LessOrEqual(s.T(), s.d.clientInFlight["slow"], 1)
}

// A job turned away because its relying party holds its share waits without using an attempt.
func (s *DispatcherTestSuite) TestJobOverClientShareKeepsItsAttempt() {
	s.build(testConfig())
	s.d.ctx, s.d.cancel = context.WithCancel(context.Background())
	defer s.d.cancel()
	s.d.clientInFlight["app-1"] = s.d.clientLimit
	j := &job{sessionID: "session-1", appID: "app-1", attempt: 1}

	s.d.launch(j)

	s.d.mu.RLock()
	defer s.d.mu.RUnlock()
	assert.Contains(s.T(), s.d.pending, j, "the job waits on a timer")
	assert.Equal(s.T(), 1, j.attempt)
	assert.Empty(s.T(), s.d.inFlight, "no global permit is taken")
	s.d.pending[j].Stop()
}

func (s *DispatcherTestSuite) TestStopDrainsInFlightDelivery() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(100 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	s.build(testConfig())
	s.withClient("app-1", srv.URL)
	s.d.Start(context.Background())

	s.d.OnEvent(context.Background(), terminated("app-1"))
	s.d.Stop()

	events := s.snapshot()
	require.Len(s.T(), events, 1)
	assert.Equal(s.T(), string(event.EventTypeBackchannelLogoutDelivered), events[0].Type)
}

func (s *DispatcherTestSuite) TestStopAbandonsAtDeadline() {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-release
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	defer close(release)

	cfg := testConfig()
	s.build(cfg)
	s.d.shutdownBudget = 100 * time.Millisecond
	s.withClient("app-1", srv.URL)
	s.d.Start(context.Background())

	s.d.OnEvent(context.Background(), terminated("app-1"))
	require.Eventually(s.T(), func() bool { return len(s.d.inFlight) == 1 }, time.Second, 5*time.Millisecond)

	start := time.Now()
	s.d.Stop()

	assert.Less(s.T(), time.Since(start), time.Second)
	events := s.waitFor(1)
	assert.Equal(s.T(), string(reasonShutdown), events[0].Data[event.DataKey.Error])
}

func (s *DispatcherTestSuite) TestStopRecordsPendingRetry() {
	srv, calls := s.statusServer(http.StatusServiceUnavailable)
	cfg := testConfig()
	s.build(cfg)
	s.d.retryDelay = time.Hour
	s.withClient("app-1", srv.URL)
	s.d.Start(context.Background())

	s.d.OnEvent(context.Background(), terminated("app-1"))
	require.Eventually(s.T(), func() bool {
		s.d.mu.RLock()
		defer s.d.mu.RUnlock()
		return len(s.d.pending) == 1
	}, time.Second, 5*time.Millisecond)

	s.d.Stop()

	events := s.snapshot()
	require.Len(s.T(), events, 1)
	assert.Equal(s.T(), string(reasonShutdown), events[0].Data[event.DataKey.Error])
	assert.Equal(s.T(), 2, events[0].Data[event.DataKey.AttemptNumber])
	assert.Equal(s.T(), int32(1), calls.Load())
}

// AC6.3: every attempt at an endpoint that never answers is cut off by request_timeout, and the
// delivery settles after max_attempts.
func (s *DispatcherTestSuite) TestTimeoutBoundsEachAttempt() {
	srv, calls := s.hangingServer()
	s.tokens.On("BuildLogoutToken", mock.Anything, mock.Anything).
		Return(&oauth2model.TokenDTO{Token: "logout-token"}, nil)
	s.d = newDispatcher(testConfig(), s.tokens, s.clients,
		syshttp.Initialize(true).NewHTTPClientWithoutRedirects(50*time.Millisecond), s.events, s.bus)
	s.d.retryDelay = time.Millisecond
	s.withClient("app-1", srv.URL)
	s.start()

	// The server never answers, so reaching the third attempt and settling as unreachable is only
	// possible if the client's timeout cut off each attempt; without it, waitFor would time out.
	s.d.OnEvent(context.Background(), terminated("app-1"))
	evt := s.waitFor(1)[0]

	assert.Equal(s.T(), string(reasonUnreachable), evt.Data[event.DataKey.Error])
	assert.Equal(s.T(), 3, evt.Data[event.DataKey.AttemptNumber])
	assert.Equal(s.T(), int32(3), calls.Load())
}

// AC6.6: the response body is drained to a fixed cap and never parsed; only the status code counts.
func (s *DispatcherTestSuite) TestResponseBodyIsDrainedToCapAndIgnored() {
	body := &endlessBody{}
	httpClient := httpmock.NewHTTPClientInterfaceMock(s.T())
	httpClient.On("Do", mock.Anything).Return(&http.Response{StatusCode: http.StatusOK, Body: body}, nil)
	s.tokens.On("BuildLogoutToken", mock.Anything, mock.Anything).
		Return(&oauth2model.TokenDTO{Token: "logout-token"}, nil)
	s.d = newDispatcher(testConfig(), s.tokens, s.clients, httpClient, s.events, s.bus)
	s.withClient("app-1", "https://rp.example.com/bcl")
	s.start()

	s.d.OnEvent(context.Background(), terminated("app-1"))
	evt := s.waitFor(1)[0]

	assert.Equal(s.T(), string(event.EventTypeBackchannelLogoutDelivered), evt.Type)
	assert.LessOrEqual(s.T(), body.read.Load(), int64(responseDrainLimit))
	assert.True(s.T(), body.closed.Load(), "the response body must be closed")
}

// AC7.3: a delivery that fails writes exactly one warning carrying the recorded fields, and a
// delivery that succeeds writes nothing at the default level.
func (s *DispatcherTestSuite) TestLogsOneWarningPerFailure() {
	rejecting, _ := s.statusServer(http.StatusBadRequest)
	accepting, _ := s.statusServer(http.StatusOK)
	s.build(testConfig())
	s.withClient("app-1", rejecting.URL)
	s.withClient("app-2", accepting.URL)
	s.start()

	out := testhelpers.CaptureLogs(s.T(), "INFO", func() {
		s.d.OnEvent(context.Background(), terminated("app-1", "app-2"))
		s.waitFor(2)
	})

	lines := strings.Split(strings.TrimSpace(out), "\n")
	s.Require().Len(lines, 1, "only the failure is logged: %s", out)
	for _, want := range []string{"level=WARN", "Back-channel logout delivery failed", "clientID=client-app-1",
		"appID=app-1", "sessionID=session-1", "attempt=1", "statusCode=400", "reason=rejected"} {
		assert.Contains(s.T(), lines[0], want)
	}
}

// AC7.4: neither events nor logs, at any level, carry the token, the URI query, a body, or the subject.
func (s *DispatcherTestSuite) TestRecordsCarryNoSecrets() {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
		} else {
			w.WriteHeader(http.StatusBadRequest)
		}
		_, _ = w.Write([]byte("body-secret"))
	}))
	defer srv.Close()
	s.build(testConfig())
	s.withClient("app-1", srv.URL+"/bcl?k=query-secret")
	s.start()

	out := testhelpers.CaptureLogs(s.T(), "DEBUG", func() {
		s.d.OnEvent(context.Background(), terminated("app-1"))
		s.waitFor(1)
	})

	recorded := out + fmt.Sprint(s.snapshot()[0].Data)
	s.Require().Contains(out, "retrying", "the debug retry line must be part of what is checked")
	for _, secret := range []string{"logout-token", "query-secret", "body-secret", "user-1"} {
		assert.NotContains(s.T(), recorded, secret)
	}
}

// AC7.4 for a connection error, whose message would otherwise repeat the URL and its query.
func (s *DispatcherTestSuite) TestConnectionErrorLogsNoURI() {
	srv := httptest.NewServer(http.NotFoundHandler())
	uri := srv.URL + "/bcl?k=query-secret"
	srv.Close()
	s.build(testConfig())
	s.withClient("app-1", uri)
	s.d.retryDelay = time.Millisecond
	s.start()

	out := testhelpers.CaptureLogs(s.T(), "DEBUG", func() {
		s.d.OnEvent(context.Background(), terminated("app-1"))
		s.waitFor(1)
	})

	s.Require().Contains(out, "connection refused", "the cause is still logged")
	assert.NotContains(s.T(), out, "query-secret")
	assert.NotContains(s.T(), out, "/bcl")
}

// Work still queued when the shutdown deadline passes is recorded as shutdown, not lost.
func (s *DispatcherTestSuite) TestStopRecordsQueuedEventsAtDeadline() {
	srv, _ := s.hangingServer()
	cfg := testConfig()
	cfg.MaxInFlight = 1
	s.build(cfg)
	s.d.workerCount = 1
	s.d.shutdownBudget = 100 * time.Millisecond
	for _, id := range []string{"app-1", "app-2", "app-3"} {
		s.withClient(id, srv.URL)
	}
	s.d.Start(context.Background())

	// app-1 holds the only permit, the worker waits for it with app-2, and app-3 stays queued.
	s.d.OnEvent(context.Background(), terminated("app-1"))
	s.Require().Eventually(func() bool { return len(s.d.inFlight) == 1 }, time.Second, 5*time.Millisecond)
	s.d.OnEvent(context.Background(), terminated("app-2"))
	s.Require().Eventually(func() bool { return len(s.d.intake) == 0 }, time.Second, 5*time.Millisecond)
	s.d.OnEvent(context.Background(), terminated("app-3"))
	s.Require().Len(s.d.intake, 1)

	s.d.Stop()

	events := s.waitFor(3)
	byApp := map[string]any{}
	for _, evt := range events {
		byApp[evt.Data[event.DataKey.EntityID].(string)] = evt.Data[event.DataKey.Error]
	}
	for _, id := range []string{"app-1", "app-2", "app-3"} {
		assert.Equal(s.T(), string(reasonShutdown), byApp[id], "%s should be recorded as shutdown", id)
	}
	assert.Empty(s.T(), s.d.intake)
}

// The shutdown paths below are exercised directly rather than through timing, so each runs on
// every test run.

// abandonQueued records whatever is left on both queues and in the backlog once the workers are gone.
func (s *DispatcherTestSuite) TestAbandonQueuedRecordsTheQueuesAndTheBacklog() {
	s.build(testConfig())
	s.d.ctx, s.d.cancel = context.WithCancel(context.Background())
	s.d.cancel()
	s.d.outstanding.Add(4)
	s.d.intake <- termination{sessionID: "session-1", jobs: []*job{{sessionID: "session-1", appID: "app-1"}}}
	s.d.retries <- &job{sessionID: "session-1", appID: "app-2", attempt: 2}
	s.d.hold(termination{sessionID: "session-2", jobs: []*job{{sessionID: "session-2", appID: "app-3"}}})
	s.d.hold(termination{sessionID: "session-3", jobs: []*job{{sessionID: "session-3", appID: "app-4"}}})

	s.d.abandonQueued()

	events := s.snapshot()
	s.Require().Len(events, 4)
	reasons := map[string]any{}
	for _, evt := range events {
		reasons[evt.Data[event.DataKey.EntityID].(string)] = evt.Data[event.DataKey.Error]
	}
	assert.Equal(s.T(), map[string]any{"app-1": string(reasonShutdown), "app-2": string(reasonShutdown),
		"app-3": string(reasonShutdown), "app-4": string(reasonShutdown)}, reasons)
	assert.Empty(s.T(), s.d.intake)
	assert.Empty(s.T(), s.d.retries)
	assert.Empty(s.T(), s.d.backlog)
	assert.True(s.T(), s.d.waitIdle(time.Second), "every abandoned item is accounted for")
}

// A retry timer that fires once Stop has begun records the job instead of handing it back.
func (s *DispatcherTestSuite) TestRetryAfterStopRecordsShutdown() {
	s.build(testConfig())
	s.d.ctx, s.d.cancel = context.WithCancel(context.Background())
	defer s.d.cancel()
	s.d.stopping = true
	j := &job{sessionID: "session-1", appID: "app-1", attempt: 2}
	s.d.pending[j] = nil
	s.d.outstanding.Add(1)

	s.d.retry(j)

	events := s.snapshot()
	s.Require().Len(events, 1)
	assert.Equal(s.T(), string(reasonShutdown), events[0].Data[event.DataKey.Error])
	assert.Equal(s.T(), 2, events[0].Data[event.DataKey.AttemptNumber])
	assert.NotContains(s.T(), s.d.pending, j)
	assert.Empty(s.T(), s.d.retries)
	assert.True(s.T(), s.d.waitIdle(time.Second))
}

// A retry timer that cannot hand its job back because the queue is full records it once the
// dispatcher is canceled, and no longer counts as requeueing.
func (s *DispatcherTestSuite) TestRetryWithFullQueueRecordsShutdownOnCancel() {
	cfg := testConfig()
	cfg.QueueSize = 1
	s.build(cfg)
	s.d.ctx, s.d.cancel = context.WithCancel(context.Background())
	s.d.retries <- &job{appID: "queued"}
	j := &job{sessionID: "session-1", appID: "app-1", attempt: 2}
	s.d.outstanding.Add(1)

	done := make(chan struct{})
	go func() {
		s.d.retry(j)
		close(done)
	}()
	s.d.cancel()
	s.Require().Eventually(func() bool {
		select {
		case <-done:
			return true
		default:
			return false
		}
	}, time.Second, 5*time.Millisecond)

	events := s.snapshot()
	s.Require().Len(events, 1)
	assert.Equal(s.T(), "app-1", events[0].Data[event.DataKey.EntityID])
	assert.Equal(s.T(), string(reasonShutdown), events[0].Data[event.DataKey.Error])
	s.d.requeueing.Wait()
	assert.True(s.T(), s.d.waitIdle(time.Second))
}

// A retry scheduled once Stop has begun is recorded at once, with the attempt it would have made.
func (s *DispatcherTestSuite) TestScheduleAfterStopRecordsShutdown() {
	s.build(testConfig())
	s.d.stopping = true
	j := &job{sessionID: "session-1", appID: "app-1", attempt: 1}

	s.d.schedule(j, time.Hour)

	events := s.snapshot()
	s.Require().Len(events, 1)
	assert.Equal(s.T(), string(reasonShutdown), events[0].Data[event.DataKey.Error])
	assert.Equal(s.T(), 2, events[0].Data[event.DataKey.AttemptNumber])
	assert.Empty(s.T(), s.d.pending)
	assert.True(s.T(), s.d.waitIdle(time.Second), "nothing was left outstanding")
}

func (s *DispatcherTestSuite) TestNextDelay() {
	d := &dispatcher{cfg: engineconfig.BackchannelLogoutConfig{MaxAttempts: 3}, retryDelay: 2 * time.Second}

	assert.Equal(s.T(), 2*time.Second, d.nextDelay(1, 0))
	assert.Equal(s.T(), 4*time.Second, d.nextDelay(2, 0))
	assert.Equal(s.T(), time.Second, d.nextDelay(1, time.Second), "Retry-After below the bound is honored")
	assert.Equal(s.T(), 4*time.Second, d.nextDelay(1, time.Hour), "Retry-After is bounded by the longest wait")
}

// At the largest settings validation allows, the doubled wait stays positive and bounds Retry-After.
func (s *DispatcherTestSuite) TestNextDelayAtConfigBounds() {
	d := newDispatcher(engineconfig.BackchannelLogoutConfig{
		RequestTimeout: 30, MaxAttempts: 10, RetryDelay: 60, MaxInFlight: 1, QueueSize: 1,
	}, s.tokens, s.clients, nil, s.events, s.bus)

	assert.Equal(s.T(), 60*time.Second<<8, d.nextDelay(9, 0), "the last wait of the schedule")
	assert.Equal(s.T(), 60*time.Second<<8, d.nextDelay(1, 1000*time.Hour), "Retry-After is bounded by it")
}

func (s *DispatcherTestSuite) TestParseRetryAfter() {
	assert.Equal(s.T(), 3*time.Second, parseRetryAfter("3"))
	assert.Equal(s.T(), 3*time.Second, parseRetryAfter(" 3 "))
	assert.Zero(s.T(), parseRetryAfter(""))
	assert.Zero(s.T(), parseRetryAfter("0"))
	assert.Zero(s.T(), parseRetryAfter("-1"))
	assert.Zero(s.T(), parseRetryAfter("soon"))

	future := time.Now().Add(time.Hour).UTC().Format(http.TimeFormat)
	past := time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat)
	assert.InDelta(s.T(), time.Hour, parseRetryAfter(future), float64(2*time.Second),
		"an HTTP date is a delay until it")
	assert.Zero(s.T(), parseRetryAfter(past), "a past date is absent")
}

// The dispatcher takes the deployment configuration as it is, reading its seconds as durations.
func (s *DispatcherTestSuite) TestNewDispatcherReadsDeploymentConfig() {
	d := newDispatcher(engineconfig.BackchannelLogoutConfig{
		RequestTimeout: 5,
		MaxAttempts:    3,
		RetryDelay:     2,
		MaxInFlight:    16,
		QueueSize:      1024,
	}, s.tokens, s.clients, nil, s.events, s.bus)

	assert.Equal(s.T(), 2*time.Second, d.retryDelay)
	assert.Equal(s.T(), defaultWorkers, d.workerCount)
	assert.Equal(s.T(), defaultShutdownBudget, d.shutdownBudget)
	assert.Equal(s.T(), 1024, cap(d.intake))
	assert.Equal(s.T(), 16, cap(d.inFlight))
	assert.Equal(s.T(), 4, d.clientLimit, "a quarter of max_in_flight")
}
