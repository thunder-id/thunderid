// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package dispatch

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/log/rollingfile"
)

type DispatcherTestSuite struct {
	suite.Suite
}

func TestDispatcherTestSuite(t *testing.T) {
	suite.Run(t, new(DispatcherTestSuite))
}

// dispatcherFor builds the one dispatcher of dc, rendering with renderer.
func (s *DispatcherTestSuite) dispatcherFor(dc config.EventDispatcherConfig,
	renderer RendererInterface) *dispatcher {
	adapter := NewAdapterInterfaceMock(s.T())
	adapter.On("Name").Return(testAdapter)
	adapter.On("Events").Return(map[string]eventbus.Category{testEvent: testCategory})
	adapter.On("CreateRenderer", mock.Anything, mock.Anything).Return(renderer, nil)
	dispatchers, err := buildDispatchers(enabled(dc), "", testClients, []AdapterInterface{adapter})
	s.Require().NoError(err)
	return dispatchers[0]
}

func envelope(name string) eventbus.Envelope {
	return eventbus.Envelope{ID: "event-1", Name: name, Category: testCategory}
}

func (s *DispatcherTestSuite) TestSendsTheAdaptersRequestWithTheReceiversCredentials() {
	server, received := recordingServer(s.T())
	renderer := NewRendererInterfaceMock(s.T())
	renderer.On("Build", mock.Anything, envelope(testEvent), testPayload{Value: "v"}).Return([]Request{
		{ContentType: "application/json", Body: []byte(`{"a":1}`), Key: "event-1/0"},
		{Body: []byte("second"), Key: "event-1/1"},
	}, nil)
	dc := dispatcherConfig("gw-a", server.URL+"/base")
	dc.Authentication = config.EventDispatcherAuthentication{Type: "api_key",
		Properties: map[string]string{"X-Receiver-Key": "secret"}}

	s.Require().NoError(s.dispatcherFor(dc, renderer).handle(context.Background(), envelope(testEvent),
		testPayload{Value: "v"}))

	first := <-received
	s.Equal(http.MethodPost, first.method)
	s.Equal("/base", first.path)
	s.Equal("application/json", first.header.Get("Content-Type"))
	s.Equal("application/json", first.header.Get("Accept"), "RFC 8935 section 2.1")
	s.Equal("secret", first.header.Get("X-Receiver-Key"))
	s.Equal(`{"a":1}`, first.body)
	second := <-received
	s.Equal(http.MethodPost, second.method)
	s.Equal("/base", second.path)
	s.Equal("second", second.body)
}

// A receiver that offers only TLS 1.2 is reached, whatever the server's own minimum, and a relative CA file is
// read from the server home.
func (s *DispatcherTestSuite) TestReachesATLS12ReceiverTrustedThroughItsCAFile() {
	received := make(chan string, 1)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received <- tls.VersionName(r.TLS.Version)
		w.WriteHeader(http.StatusAccepted)
	}))
	// #nosec G402 -- the receiver offers only TLS 1.2 on purpose, to check the dispatcher accepts it.
	server.TLS = &tls.Config{MinVersion: tls.VersionTLS12, MaxVersion: tls.VersionTLS12}
	server.StartTLS()
	s.T().Cleanup(server.Close)
	home := s.T().TempDir()
	s.Require().NoError(os.WriteFile(filepath.Join(home, "receiver-ca.pem"), pem.EncodeToMemory(
		&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0o600))
	dc := dispatcherConfig("gw-a", server.URL)
	dc.TLS.CAFile = "receiver-ca.pem"
	renderer := NewRendererInterfaceMock(s.T())
	adapter := NewAdapterInterfaceMock(s.T())
	adapter.On("Name").Return(testAdapter)
	adapter.On("Events").Return(map[string]eventbus.Category{testEvent: testCategory})
	adapter.On("CreateRenderer", mock.Anything, mock.Anything).Return(renderer, nil)
	dispatchers, err := buildDispatchers(enabled(dc), home, testClients, []AdapterInterface{adapter})
	s.Require().NoError(err)

	status, err := dispatchers[0].do(context.Background(), Request{Key: "k"})

	s.Require().NoError(err)
	s.Equal(http.StatusAccepted, status)
	s.Equal("TLS 1.2", <-received)
}

// A request with no answer reports its cause without the receiver URL, whose query can carry a credential.
func (s *DispatcherTestSuite) TestAnUnansweredRequestDoesNotNameTheURL() {
	unreachable := httptest.NewServer(http.NotFoundHandler())
	target := unreachable.URL + "/revocations?code=receiver-secret"
	unreachable.Close()
	renderer := NewRendererInterfaceMock(s.T())

	_, err := s.dispatcherFor(dispatcherConfig("gw-a", target), renderer).do(context.Background(), Request{Key: "k"})

	s.Require().Error(err)
	s.NotContains(err.Error(), "receiver-secret")
	s.NotContains(err.Error(), "/revocations")
}

// Every request is logged with the dispatcher id, event id, request key, status code and duration, delivered or
// not, and never with its body or credentials (AC5.5).
func (s *DispatcherTestSuite) TestLogsEachRequestWithoutItsBodyOrCredentials() {
	logFile := filepath.Join(s.T().TempDir(), "dispatch.log")
	logger := log.GetLogger()
	s.Require().NoError(logger.Configure(log.OutputOptions{FileEnabled: true, Format: "json",
		File: rollingfile.Config{Path: logFile}}))
	s.Require().NoError(logger.SetLevel("debug"))
	s.T().Cleanup(func() {
		_ = logger.SetLevel("info")
		_ = logger.Configure(log.OutputOptions{ConsoleEnabled: true})
	})
	statuses := []int{http.StatusAccepted, http.StatusInternalServerError}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(statuses[0])
		statuses = statuses[1:]
	}))
	s.T().Cleanup(server.Close)
	renderer := NewRendererInterfaceMock(s.T())
	renderer.On("Build", mock.Anything, mock.Anything, mock.Anything).Return([]Request{
		{Body: []byte("body-user-1"), Key: "event-1/0"}, {Body: []byte("body-client-1"), Key: "event-1/1"}}, nil)
	dc := dispatcherConfig("gw-a", server.URL)
	dc.Authentication = config.EventDispatcherAuthentication{Type: "api_key",
		Properties: map[string]string{"X-Receiver-Key": "receiver-secret"}}

	s.Require().NoError(s.dispatcherFor(dc, renderer).handle(context.Background(), envelope(testEvent),
		testPayload{}))

	written, err := os.ReadFile(filepath.Clean(logFile))
	s.Require().NoError(err)
	var lines []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(written)), "\n") {
		var record map[string]any
		s.Require().NoError(json.Unmarshal([]byte(line), &record), line)
		if record["dispatcherID"] == "gw-a" && record["request"] != nil {
			lines = append(lines, record)
		}
	}
	s.Require().Len(lines, 2)
	for i, want := range []float64{http.StatusAccepted, http.StatusInternalServerError} {
		s.Equal("event-1", lines[i]["eventID"])
		s.Equal(fmt.Sprintf("event-1/%d", i), lines[i]["request"])
		s.Equal(want, lines[i]["statusCode"])
		s.Contains(lines[i], "durationMs")
	}
	for _, secret := range []string{"body-user-1", "body-client-1", "receiver-secret", "X-Receiver-Key"} {
		s.NotContains(string(written), secret)
	}
}

// The bus delivers every event of the category; a dispatcher sends only its own.
func (s *DispatcherTestSuite) TestSkipsOtherEventsOfItsCategory() {
	renderer := NewRendererInterfaceMock(s.T())

	s.NoError(s.dispatcherFor(dispatcherConfig("gw-a", "https://gw-a.example.com"), renderer).handle(
		context.Background(), envelope("token.other"), otherPayload{}))

	renderer.AssertNotCalled(s.T(), "Build", mock.Anything, mock.Anything, mock.Anything)
}

// A failed request is logged and the next one is still sent; the event is not failed.
func (s *DispatcherTestSuite) TestAFailedRequestDoesNotStopTheNext() {
	statuses := make(chan int, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status := http.StatusInternalServerError
		if body, _ := io.ReadAll(r.Body); string(body) == "ok" {
			status = http.StatusNoContent
		}
		statuses <- status
		w.WriteHeader(status)
	}))
	defer server.Close()
	renderer := NewRendererInterfaceMock(s.T())
	renderer.On("Build", mock.Anything, mock.Anything, mock.Anything).Return([]Request{
		{Body: []byte("fail"), Key: "event-1/0"}, {Body: []byte("ok"), Key: "event-1/1"}}, nil)

	s.NoError(s.dispatcherFor(dispatcherConfig("gw-a", server.URL), renderer).handle(context.Background(),
		envelope(testEvent), testPayload{}))

	s.Equal(http.StatusInternalServerError, <-statuses)
	s.Equal(http.StatusNoContent, <-statuses)
}

// A request that gets no answer ends the event, so a receiver that is down costs one timeout per event.
func (s *DispatcherTestSuite) TestAnUnansweredRequestSkipsTheRestOfTheEvent() {
	release := make(chan struct{})
	requests := make(chan string, 3)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		requests <- string(body)
		if string(body) == "hang" {
			<-release
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	defer close(release)
	renderer := NewRendererInterfaceMock(s.T())
	renderer.On("Build", mock.Anything, mock.Anything, mock.Anything).Return([]Request{
		{Body: []byte("hang"), Key: "event-1/0"}, {Body: []byte("next"), Key: "event-1/1"},
		{Body: []byte("last"), Key: "event-1/2"}}, nil)
	d := s.dispatcherFor(dispatcherConfig("gw-a", server.URL), renderer)
	// The request is abandoned once the receiver has it, as a timeout would, without depending on timing.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	handled := make(chan error, 1)
	go func() { handled <- d.handle(ctx, envelope(testEvent), testPayload{}) }()

	select {
	case body := <-requests:
		s.Require().Equal("hang", body)
	case <-time.After(5 * time.Second):
		s.FailNow("the receiver never got the first request")
	}
	cancel()
	select {
	case err := <-handled:
		s.NoError(err)
	case <-time.After(5 * time.Second):
		s.FailNow("the dispatcher did not give up on the unanswered request")
	}
	s.Empty(requests)
}

// The next event is still sent after one that got no answer, so a receiver that comes back gets later events.
func (s *DispatcherTestSuite) TestAnUnansweredEventDoesNotStopTheNextEvent() {
	server, received := recordingServer(s.T())
	unreachable := httptest.NewServer(http.NotFoundHandler())
	unreachableURL := unreachable.URL
	unreachable.Close()
	renderer := NewRendererInterfaceMock(s.T())
	renderer.On("Build", mock.Anything, mock.Anything, mock.Anything).Return([]Request{{Key: "k"}}, nil)
	d := s.dispatcherFor(dispatcherConfig("gw-a", unreachableURL), renderer)

	s.NoError(d.handle(context.Background(), envelope(testEvent), testPayload{}))
	d.url, _ = url.Parse(server.URL)
	s.NoError(d.handle(context.Background(), envelope(testEvent), testPayload{}))

	s.Len(received, 1)
}

// A redirect is not followed, since it would carry the receiver's credentials elsewhere.
func (s *DispatcherTestSuite) TestDoesNotFollowRedirects() {
	elsewhere, received := recordingServer(s.T())
	redirecting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL, http.StatusFound)
	}))
	defer redirecting.Close()
	d := s.dispatcherFor(dispatcherConfig("gw-a", redirecting.URL), nil)

	status, err := d.do(context.Background(), Request{Key: "k"})

	s.Equal(http.StatusFound, status)
	s.Error(err)
	s.Empty(received)
}

func (s *DispatcherTestSuite) TestABuildFailureIsReturnedAndSendsNothing() {
	server, received := recordingServer(s.T())
	renderer := NewRendererInterfaceMock(s.T())
	renderer.On("Build", mock.Anything, mock.Anything, mock.Anything).Return(nil, errors.New("cannot sign"))

	err := s.dispatcherFor(dispatcherConfig("gw-a", server.URL), renderer).handle(context.Background(),
		envelope(testEvent), testPayload{})

	s.ErrorContains(err, "cannot sign")
	s.Empty(received)
}

// An event the receiver can act on nothing in sends nothing.
func (s *DispatcherTestSuite) TestZeroRequestsSendsNothing() {
	server, received := recordingServer(s.T())
	renderer := NewRendererInterfaceMock(s.T())
	renderer.On("Build", mock.Anything, mock.Anything, mock.Anything).Return(nil, nil)

	s.NoError(s.dispatcherFor(dispatcherConfig("gw-a", server.URL), renderer).handle(context.Background(),
		envelope(testEvent), testPayload{}))

	s.Empty(received)
}

func (s *DispatcherTestSuite) TestAnUnreachableReceiverIsAFailure() {
	server := httptest.NewServer(http.NotFoundHandler())
	unreachableURL := server.URL
	server.Close()
	d := s.dispatcherFor(dispatcherConfig("gw-a", unreachableURL), nil)

	status, err := d.do(context.Background(), Request{Key: "k"})

	s.Zero(status)
	s.Error(err)
}

// A receiver whose certificate comes from a private certificate authority is reached once the dispatcher
// trusts that authority through tls.ca_file, and refused without it.
func (s *DispatcherTestSuite) TestTrustsAPrivateCertificateAuthorityFromItsCAFile() {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	}))
	defer server.Close()
	caFile := filepath.Join(s.T().TempDir(), "receiver-ca.pem")
	s.Require().NoError(os.WriteFile(caFile,
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0o600))

	trusting := dispatcherConfig("gw-a", server.URL)
	trusting.TLS.CAFile = caFile
	status, err := s.dispatcherFor(trusting, nil).do(context.Background(), Request{Key: "k"})
	s.Require().NoError(err)
	s.Equal(http.StatusAccepted, status)

	status, err = s.dispatcherFor(dispatcherConfig("gw-b", server.URL), nil).do(context.Background(),
		Request{Key: "k"})
	s.Error(err, "a certificate from an authority the dispatcher does not trust must be refused")
	s.Zero(status)
}
