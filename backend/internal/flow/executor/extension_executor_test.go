// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/connection/httpconnection"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/system/config"
	sysContext "github.com/thunder-id/thunderid/internal/system/context"
	httpservice "github.com/thunder-id/thunderid/internal/system/http"
	"github.com/thunder-id/thunderid/internal/system/observability/event"
	"github.com/thunder-id/thunderid/internal/system/outboundauth"
	"github.com/thunder-id/thunderid/internal/system/outboundauth/httpauth"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/connection/httpconnectionmock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/coremock"
	"github.com/thunder-id/thunderid/tests/mocks/observabilityprovidermock"
)

const (
	testExtensionConnectionID = "conn-risk"
	testExtensionPassword     = "svc-password-value"
	testExtensionPageURL      = "https://pin.example.com/entry"
)

// recordedExtensionRequest is one request the fake service received.
type recordedExtensionRequest struct {
	method string
	header http.Header
	body   []byte
}

type ExtensionExecutorTestSuite struct {
	suite.Suite
	executor    *extensionExecutor
	connections *httpconnectionmock.HTTPConnectionServiceInterfaceMock
	events      *observabilityprovidermock.ObservabilityProviderMock
	server      *httptest.Server

	mu        sync.Mutex
	requests  []recordedExtensionRequest
	published []*providers.Event
}

func (s *ExtensionExecutorTestSuite) TestLoggableEndpointDropsCredentialsAndQuery() {
	s.Equal("https://svc.example.com:9100/verify",
		s.executor.loggableEndpoint("https://user:secret@svc.example.com:9100/verify?token=abc"))
	s.Equal("", s.executor.loggableEndpoint("not a url"))
}

func TestExtensionExecutorTestSuite(t *testing.T) {
	suite.Run(t, new(ExtensionExecutorTestSuite))
}

func (s *ExtensionExecutorTestSuite) SetupSuite() {
	s.Require().NoError(config.InitializeServerRuntime("test", &config.Config{}))
}

func (s *ExtensionExecutorTestSuite) TearDownSuite() {
	config.ResetServerRuntime()
}

func (s *ExtensionExecutorTestSuite) SetupTest() {
	s.requests = nil
	s.published = nil
	s.connections = httpconnectionmock.NewHTTPConnectionServiceInterfaceMock(s.T())
	s.events = observabilityprovidermock.NewObservabilityProviderMock(s.T())
	s.events.EXPECT().IsEnabled().Return(true).Maybe()
	s.events.EXPECT().PublishEvent(mock.Anything, mock.Anything).Run(func(_ context.Context, evt *providers.Event) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.published = append(s.published, evt)
	}).Maybe()
	s.executor = newExtensionExecutor(s.flowFactory(), s.connections, s.client(), s.events)
}

func (s *ExtensionExecutorTestSuite) TearDownTest() {
	if s.server != nil {
		s.server.Close()
		s.server = nil
	}
}

func (s *ExtensionExecutorTestSuite) flowFactory() *coremock.FlowFactoryInterfaceMock {
	factory := coremock.NewFlowFactoryInterfaceMock(s.T())
	factory.On("CreateExecutor", ExecutorNameExtension, providers.ExecutorTypeUtility,
		[]providers.Input{}, []providers.Input{}, mock.Anything).
		Return(newMockExecutor(ExecutorNameExtension, providers.ExecutorTypeUtility,
			[]providers.Input{}, []providers.Input{}))
	return factory
}

// client returns the client the server injects into the executor, allowed to reach the loopback
// service the tests start.
func (s *ExtensionExecutorTestSuite) client() httpservice.HTTPClientInterface {
	return httpservice.Initialize(true).NewHTTPClientWithoutRedirects(0)
}

// serve starts the fake service with handler and records every request it receives.
func (s *ExtensionExecutorTestSuite) serve(handler http.HandlerFunc) {
	s.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.requests = append(s.requests, recordedExtensionRequest{method: r.Method, header: r.Header.Clone(),
			body: body})
		s.mu.Unlock()
		handler(w, r)
	}))
}

// answer starts the fake service answering every request with status and body.
func (s *ExtensionExecutorTestSuite) answer(status int, body string) {
	s.serve(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	})
}

// resolveTo makes the connection resolve to url with the headers a real basic-authenticated
// connection carries.
func (s *ExtensionExecutorTestSuite) resolveTo(url string, timeout time.Duration) {
	headers := http.Header{"X-Tenant": {"acme"}}
	authenticator, err := httpauth.New(outboundauth.Config{Type: outboundauth.TypeBasic,
		Properties: map[string]string{
			outboundauth.FieldBasicUsername: "svc-extension", outboundauth.FieldBasicPassword: testExtensionPassword,
		}})
	s.Require().NoError(err)
	req := httptest.NewRequest(http.MethodPost, "https://extension.example.com/", nil)
	req.Header = headers
	s.Require().NoError(authenticator.Authenticate(context.Background(), req))
	s.connections.EXPECT().GetResolvedConnection(mock.Anything, testExtensionConnectionID).
		Return(&httpconnection.ResolvedHTTPConnection{URL: url, Timeout: timeout, Headers: headers}, nil)
}

// nodeContext is a sign-in step after password authentication, holding a password input and a mix
// of runtime data.
func (s *ExtensionExecutorTestSuite) nodeContext() *providers.NodeContext {
	return &providers.NodeContext{
		Context:       context.Background(),
		ExecutionID:   "019a1b2c-3d4e-7f60-8a9b-0c1d2e3f4a5b",
		FlowType:      providers.FlowTypeAuthentication,
		CurrentNodeID: "risk_check",
		UserInputs:    map[string]string{"username": "alice", "password": "alice-password"},
		RuntimeData: map[string]string{
			"applicationId":              "app-1",
			userAttributeUserID:          "user-1",
			common.RuntimeKeyClientID:    "client-1",
			"riskTier":                   "gold",
			"extension.earlier.riskTier": "silver",
		},
		NodeProperties: map[string]interface{}{common.NodePropertyConnectionID: testExtensionConnectionID},
	}
}

// run serves body with status 200, executes the step and returns the response.
func (s *ExtensionExecutorTestSuite) run(ctx *providers.NodeContext, body string) *providers.ExecutorResponse {
	s.answer(http.StatusOK, body)
	s.resolveTo(s.server.URL, 2*time.Second)
	execResp, err := s.executor.Execute(ctx)
	s.Require().NoError(err)
	return execResp
}

// answerInTurn starts the fake service answering each request with the next body, repeating the
// last, and resolves the step's connection to it.
func (s *ExtensionExecutorTestSuite) answerInTurn(bodies ...string) {
	next := 0
	s.serve(func(w http.ResponseWriter, _ *http.Request) {
		s.mu.Lock()
		body := bodies[min(next, len(bodies)-1)]
		next++
		s.mu.Unlock()
		_, _ = w.Write([]byte(body))
	})
	s.resolveTo(s.server.URL, 2*time.Second)
}

// arrive executes the step as the engine does each time the flow reaches it, merging the response's
// runtime data into the flow's.
func (s *ExtensionExecutorTestSuite) arrive(ctx *providers.NodeContext) *providers.ExecutorResponse {
	execResp, err := s.executor.Execute(ctx)
	s.Require().NoError(err)
	ctx.RuntimeData = sysutils.MergeStringMaps(ctx.RuntimeData, execResp.RuntimeData)
	return execResp
}

// sentBody returns the JSON body of the only request the service received.
func (s *ExtensionExecutorTestSuite) sentBody() map[string]json.RawMessage {
	s.Require().Len(s.requests, 1)
	var body map[string]json.RawMessage
	s.Require().NoError(json.Unmarshal(s.requests[0].body, &body))
	return body
}

func (s *ExtensionExecutorTestSuite) assertCallFailed(execResp *providers.ExecutorResponse) {
	s.T().Helper()
	s.Equal(providers.ExecFailure, execResp.Status)
	s.Require().NotNil(execResp.Error)
	s.Equal(ErrExtensionCallFailed, *execResp.Error)
	s.Equal(tidcommon.ClientErrorType, execResp.Error.Type)
	s.Empty(execResp.RuntimeData)
}

// assertInternalFailureWithoutCall checks that the step returned an error, sent no request and
// published the outcome.
func (s *ExtensionExecutorTestSuite) assertInternalFailureWithoutCall(execResp *providers.ExecutorResponse,
	err error, outcome extensionOutcome, kind extensionErrorKind) {
	s.T().Helper()
	s.Error(err)
	s.Nil(execResp)
	s.Empty(s.requests, "no request may be sent")
	evt := s.onlyEvent()
	s.Equal(string(outcome), evt.Data[event.DataKey.Outcome])
	if kind == "" {
		s.NotContains(evt.Data, event.DataKey.ErrorKind)
	} else {
		s.Equal(string(kind), evt.Data[event.DataKey.ErrorKind])
	}
}

// assertConfigInvalidWithoutCall checks that the step failed with the configuration error, sent nothing, and
// recorded a CONFIG_ERROR execution.
func (s *ExtensionExecutorTestSuite) assertConfigInvalidWithoutCall(execResp *providers.ExecutorResponse,
	err error) {
	s.T().Helper()
	s.Require().NoError(err)
	s.Require().NotNil(execResp)
	s.Equal(providers.ExecFailure, execResp.Status)
	s.Equal(&ErrExtensionConfigInvalid, execResp.Error)
	s.Empty(execResp.RuntimeData, "a configuration error stores nothing")
	s.Empty(s.requests, "no request may be sent")
	evt := s.onlyEvent()
	s.Equal(string(extensionOutcomeConfigError), evt.Data[event.DataKey.Outcome])
	s.NotContains(evt.Data, event.DataKey.ErrorKind)
}

func (s *ExtensionExecutorTestSuite) onlyEvent() *providers.Event {
	s.T().Helper()
	s.Require().Len(s.published, 1, "exactly one audit event per execution")
	return s.published[0]
}

// R1

func (s *ExtensionExecutorTestSuite) TestExecute_PostsToTheConnectionWithItsHeaders() {
	execResp := s.run(s.nodeContext(), `{"actionStatus":"SUCCESS"}`)

	s.Equal(providers.ExecComplete, execResp.Status)
	s.Require().Len(s.requests, 1)
	sent := s.requests[0]
	s.Equal(http.MethodPost, sent.method)
	s.Equal("application/json", sent.header.Get("Content-Type"))
	s.Equal("acme", sent.header.Get("X-Tenant"))
	username, password, ok := (&http.Request{Header: sent.header}).BasicAuth()
	s.True(ok)
	s.Equal("svc-extension", username)
	s.Equal(testExtensionPassword, password)
	s.NotEmpty(sent.header.Get("X-Correlation-ID"))
}

func (s *ExtensionExecutorTestSuite) TestExecute_SendsTheFlowTraceIDAsCorrelationID() {
	ctx := s.nodeContext()
	ctx.Context = sysContext.WithTraceID(context.Background(), "trace-123")

	s.run(ctx, `{"actionStatus":"SUCCESS"}`)

	s.Equal("trace-123", s.requests[0].header.Get("X-Correlation-ID"))
}

func (s *ExtensionExecutorTestSuite) TestExecute_KeepsACorrelationIDTheConnectionSets() {
	s.answer(http.StatusOK, `{"actionStatus":"SUCCESS"}`)
	s.connections.EXPECT().GetResolvedConnection(mock.Anything, testExtensionConnectionID).
		Return(&httpconnection.ResolvedHTTPConnection{URL: s.server.URL, Timeout: time.Second,
			Headers: http.Header{"X-Correlation-Id": {"fixed"}}}, nil)

	_, err := s.executor.Execute(s.nodeContext())

	s.Require().NoError(err)
	s.Equal("fixed", s.requests[0].header.Get("X-Correlation-ID"))
}

func (s *ExtensionExecutorTestSuite) TestExecute_TimeoutFromTheConnectionIsNotRetried() {
	s.serve(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
	})
	s.resolveTo(s.server.URL, 100*time.Millisecond)

	execResp, err := s.executor.Execute(s.nodeContext())

	s.Require().NoError(err)
	s.assertCallFailed(execResp)
	s.Len(s.requests, 1)
	s.Equal(string(extensionErrorKindTimeout), s.onlyEvent().Data[event.DataKey.ErrorKind])
}

func (s *ExtensionExecutorTestSuite) TestExecute_NoConnectionIsAConfigurationErrorBeforeAnyCall() {
	s.answer(http.StatusOK, `{"actionStatus":"SUCCESS"}`)
	for name, properties := range map[string]map[string]interface{}{
		"absent":     {},
		"empty":      {common.NodePropertyConnectionID: " "},
		"not string": {common.NodePropertyConnectionID: 42},
	} {
		s.Run(name, func() {
			s.published = nil
			ctx := s.nodeContext()
			ctx.NodeProperties = properties

			execResp, err := s.executor.Execute(ctx)

			s.assertConfigInvalidWithoutCall(execResp, err)
		})
	}
	s.connections.AssertNotCalled(s.T(), "GetResolvedConnection", mock.Anything, mock.Anything)
}

func (s *ExtensionExecutorTestSuite) TestExecute_DeletedConnectionIsAConfigurationErrorBeforeAnyCall() {
	s.answer(http.StatusOK, `{"actionStatus":"SUCCESS"}`)
	s.connections.EXPECT().GetResolvedConnection(mock.Anything, testExtensionConnectionID).
		Return(nil, &httpconnection.ErrorNotFound)

	execResp, err := s.executor.Execute(s.nodeContext())

	s.assertConfigInvalidWithoutCall(execResp, err)
	s.Equal(testExtensionConnectionID, s.onlyEvent().Data[event.DataKey.ConnectionID])
}

func (s *ExtensionExecutorTestSuite) TestExecute_UnresolvableConnectionIsAnInternalError() {
	s.answer(http.StatusOK, `{"actionStatus":"SUCCESS"}`)
	s.connections.EXPECT().GetResolvedConnection(mock.Anything, testExtensionConnectionID).
		Return(nil, &tidcommon.InternalServerError)

	execResp, err := s.executor.Execute(s.nodeContext())

	s.assertInternalFailureWithoutCall(execResp, err, extensionOutcomeError, extensionErrorKindInternal)
}

func (s *ExtensionExecutorTestSuite) TestExecute_WithoutAProviderOrClientIsAConfigurationError() {
	for name, executor := range map[string]*extensionExecutor{
		"no provider": newExtensionExecutor(s.flowFactory(), nil, s.client(), s.events),
		"no client":   newExtensionExecutor(s.flowFactory(), s.connections, nil, s.events),
	} {
		s.Run(name, func() {
			s.published = nil

			execResp, err := executor.Execute(s.nodeContext())

			s.assertConfigInvalidWithoutCall(execResp, err)
		})
	}
	s.connections.AssertNotCalled(s.T(), "GetResolvedConnection", mock.Anything, mock.Anything)
}

// R4

func (s *ExtensionExecutorTestSuite) TestExecute_SuccessCompletes() {
	execResp := s.run(s.nodeContext(), `{"actionStatus":"SUCCESS"}`)

	s.Equal(providers.ExecComplete, execResp.Status)
	s.Nil(execResp.Error)
	s.False(execResp.AuthUser.IsAuthenticated(), "an extension never sets the authenticated user")
}

func (s *ExtensionExecutorTestSuite) TestExecute_FailedFailsWithDescriptionAndReason() {
	execResp := s.run(s.nodeContext(),
		`{"actionStatus":"FAILED","failureReason":"high_risk","failureDescription":"Sign-in blocked."}`)

	s.Equal(providers.ExecFailure, execResp.Status)
	s.Require().NotNil(execResp.Error)
	s.Equal(ErrExtensionActionFailed.Code, execResp.Error.Code)
	s.Equal(tidcommon.ClientErrorType, execResp.Error.Type)
	s.Equal("Request rejected", execResp.Error.Error.DefaultValue)
	s.Equal(ErrExtensionActionFailed.ErrorDescription.Key, execResp.Error.ErrorDescription.Key)
	s.Equal("Sign-in blocked.", execResp.Error.ErrorDescription.String())
	s.Equal(map[string]string{"reason": "high_risk"}, execResp.Error.ErrorDescription.Params)
	s.Equal(map[string]string{extensionAttemptCountKey("risk_check"): "1"}, execResp.RuntimeData,
		"the failure fields are not stored as runtime data")
}

func (s *ExtensionExecutorTestSuite) TestExecute_IncompleteRequestsInputWithDescription() {
	execResp := s.run(s.nodeContext(), `{"actionStatus":"INCOMPLETE","failureReason":"otp_required",`+
		`"failureDescription":"Enter the code we sent you.","challengeId":"c-1"}`)

	s.Equal(providers.ExecUserInputRequired, execResp.Status)
	s.Require().NotNil(execResp.Error)
	s.Equal(ErrExtensionInputRequired.Code, execResp.Error.Code)
	s.Equal("Additional input required", execResp.Error.Error.DefaultValue)
	s.Equal("Enter the code we sent you.", execResp.Error.ErrorDescription.String())
	s.Equal(map[string]string{"reason": "otp_required"}, execResp.Error.ErrorDescription.Params)
	s.Equal(map[string]string{
		"extension.risk_check.challengeId":     "c-1",
		extensionAttemptCountKey("risk_check"): "1",
	}, execResp.RuntimeData)
}

func (s *ExtensionExecutorTestSuite) TestExecute_IncompleteWithoutDescriptionReturnsNoError() {
	execResp := s.run(s.nodeContext(), `{"actionStatus":"INCOMPLETE","redirectUrl":null}`)

	s.Equal(providers.ExecUserInputRequired, execResp.Status)
	s.Nil(execResp.Error)
}

func (s *ExtensionExecutorTestSuite) TestExecute_AnswersOutsideTheContractAreErrors() {
	const marker = "BODY-TEXT-MARKER"
	cases := []struct {
		name   string
		status int
		body   string
		kind   extensionErrorKind
	}{
		{"service ERROR", 200,
			`{"actionStatus":"ERROR","failureReason":"x","failureDescription":"` + marker + `"}`, ""},
		{"missing actionStatus", 200, `{"note":"` + marker + `"}`, extensionErrorKindContract},
		{"non-string actionStatus", 200, `{"actionStatus":1,"note":"` + marker + `"}`, extensionErrorKindContract},
		{"unknown actionStatus", 200, `{"actionStatus":"OK","note":"` + marker + `"}`, extensionErrorKindContract},
		{"lower-case actionStatus", 200, `{"actionStatus":"success"}`, extensionErrorKindContract},
		{"executor-only outcome", 200, `{"actionStatus":"CONFIG_ERROR"}`, extensionErrorKindContract},
		{"server error", 500, `{"actionStatus":"SUCCESS","note":"` + marker + `"}`, extensionErrorKindStatus},
		{"client error", 400, `{"actionStatus":"SUCCESS"}`, extensionErrorKindStatus},
		{"empty body", 200, ``, extensionErrorKindBody},
		{"blank body", 200, "  \n", extensionErrorKindBody},
		{"array body", 200, `["` + marker + `"]`, extensionErrorKindBody},
		{"string body", 200, `"` + marker + `"`, extensionErrorKindBody},
		{"null body", 200, `null`, extensionErrorKindBody},
		{"malformed body", 200, `{"actionStatus":"SUCCESS"`, extensionErrorKindBody},
		{"trailing data", 200, `{"actionStatus":"SUCCESS"} {"x":1}`, extensionErrorKindBody},
		{"over the cap", 200, `{"actionStatus":"SUCCESS","pad":"` + strings.Repeat("a", 65536) + `"}`,
			extensionErrorKindBody},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			s.SetupTest()
			defer s.TearDownTest()
			s.answer(tc.status, tc.body)
			s.resolveTo(s.server.URL, time.Second)

			execResp, err := s.executor.Execute(s.nodeContext())

			s.Require().NoError(err)
			s.assertCallFailed(execResp)
			encoded, err := json.Marshal(execResp.Error)
			s.Require().NoError(err)
			s.NotContains(string(encoded), marker)
			evt := s.onlyEvent()
			s.Equal(string(extensionOutcomeError), evt.Data[event.DataKey.Outcome])
			if tc.kind == "" {
				s.NotContains(evt.Data, event.DataKey.ErrorKind)
			} else {
				s.Equal(string(tc.kind), evt.Data[event.DataKey.ErrorKind])
			}
		})
	}
}

func (s *ExtensionExecutorTestSuite) TestExecute_RedirectIsNeverFollowed() {
	targetCalls := 0
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		targetCalls++
		_, _ = w.Write([]byte(`{"actionStatus":"SUCCESS"}`))
	}))
	defer target.Close()
	s.serve(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	})
	s.resolveTo(s.server.URL, time.Second)

	execResp, err := s.executor.Execute(s.nodeContext())

	s.Require().NoError(err)
	s.assertCallFailed(execResp)
	s.Zero(targetCalls, "a redirect target is never called")
	s.Equal(string(extensionErrorKindStatus), s.onlyEvent().Data[event.DataKey.ErrorKind])
	s.Equal(http.StatusTemporaryRedirect, s.onlyEvent().Data[event.DataKey.HTTPStatus])
}

func (s *ExtensionExecutorTestSuite) TestExecute_UnreachableServiceIsATransportError() {
	s.answer(http.StatusOK, `{"actionStatus":"SUCCESS"}`)
	url := s.server.URL
	s.server.Close()
	s.server = nil
	s.resolveTo(url, time.Second)

	execResp, err := s.executor.Execute(s.nodeContext())

	s.Require().NoError(err)
	s.assertCallFailed(execResp)
	evt := s.onlyEvent()
	s.Equal(string(extensionErrorKindTransport), evt.Data[event.DataKey.ErrorKind])
	s.NotContains(evt.Data, event.DataKey.HTTPStatus)
}

func (s *ExtensionExecutorTestSuite) TestExecute_PrivateAddressIsRefusedAsATransportError() {
	s.answer(http.StatusOK, `{"actionStatus":"SUCCESS"}`)
	refusing := httpservice.Initialize(false).NewHTTPClientWithoutRedirects(0)

	for _, url := range []string{s.server.URL, strings.Replace(s.server.URL, "127.0.0.1", "localhost", 1),
		"http://10.0.0.1:8080/", "http://169.254.169.254/"} {
		s.Run(url, func() {
			s.published = nil
			s.connections = httpconnectionmock.NewHTTPConnectionServiceInterfaceMock(s.T())
			executor := newExtensionExecutor(s.flowFactory(), s.connections, refusing, s.events)
			s.resolveTo(url, time.Second)

			execResp, err := executor.Execute(s.nodeContext())

			s.Require().NoError(err)
			s.assertCallFailed(execResp)
			s.Equal(string(extensionErrorKindTransport), s.onlyEvent().Data[event.DataKey.ErrorKind])
		})
	}
	s.Empty(s.requests, "the service was reached")
}

func (s *ExtensionExecutorTestSuite) TestExecute_BodyOfExactlyTheCapIsRead() {
	prefix, suffix := `{"actionStatus":"SUCCESS","pad":"`, `"}`
	body := prefix + strings.Repeat("a", extensionMaxResponseBytes-len(prefix)-len(suffix)) + suffix
	s.Require().Len(body, 65536)

	execResp := s.run(s.nodeContext(), body)

	s.Equal(providers.ExecComplete, execResp.Status)
}

func (s *ExtensionExecutorTestSuite) TestExecute_IncompleteWithARedirectURLSendsTheBrowserThere() {
	for _, redirectURL := range []string{"https://pin.example.com/entry?flowId=1", "http://localhost:3000/pin"} {
		s.Run(redirectURL, func() {
			s.SetupTest()
			defer s.TearDownTest()

			execResp := s.run(s.nodeContext(), `{"actionStatus":"INCOMPLETE","redirectUrl":"`+redirectURL+
				`","failureDescription":"Enter your PIN.","challengeId":"c-1"}`)

			s.Equal(providers.ExecExternalRedirection, execResp.Status)
			s.Equal(redirectURL, execResp.RedirectURL)
			s.Nil(execResp.Error, "a redirect shows no error")
			s.Equal(map[string]string{
				"extension.risk_check.challengeId":        "c-1",
				extensionRedirectPendingKey("risk_check"): redirectURL,
			}, execResp.RuntimeData,
				"the answer's fields are stored, redirectUrl is not, and the redirect is not counted")
			evt := s.onlyEvent()
			s.Equal(string(extensionOutcomeIncomplete), evt.Data[event.DataKey.Outcome])
			s.NotContains(evt.Data, event.DataKey.ErrorKind)
		})
	}
}

func (s *ExtensionExecutorTestSuite) TestExecute_UnsafeRedirectURLIsAnError() {
	for _, redirectURL := range []string{`"javascript:alert(1)"`, `"data:text/html,x"`, `"/relative"`,
		`"//pin.example.com/entry"`, `"pin.example.com/entry"`, `"https://"`, `"ftp://pin.example.com"`,
		`"https://pin.example.com/%zz"`, `42`, `true`, `{"url":"https://pin.example.com"}`,
		`["https://pin.example.com"]`} {
		s.Run(redirectURL, func() {
			s.SetupTest()
			defer s.TearDownTest()

			execResp := s.run(s.nodeContext(), `{"actionStatus":"INCOMPLETE","redirectUrl":`+redirectURL+`}`)

			s.assertCallFailed(execResp)
			s.Empty(execResp.RedirectURL)
			s.Equal(string(extensionErrorKindContract), s.onlyEvent().Data[event.DataKey.ErrorKind])
		})
	}
}

func (s *ExtensionExecutorTestSuite) TestExecute_EmptyRedirectURLIsAnIncompleteWithoutRedirect() {
	execResp := s.run(s.nodeContext(), `{"actionStatus":"INCOMPLETE","redirectUrl":""}`)

	s.Equal(providers.ExecUserInputRequired, execResp.Status)
	s.Empty(execResp.RedirectURL)
}

func (s *ExtensionExecutorTestSuite) TestExecute_RedirectURLIsIgnoredWithAnotherStatus() {
	for _, body := range []string{`{"actionStatus":"SUCCESS","redirectUrl":"javascript:alert(1)"}`,
		`{"actionStatus":"FAILED","redirectUrl":"https://pin.example.com"}`} {
		s.Run(body, func() {
			s.SetupTest()
			defer s.TearDownTest()

			execResp := s.run(s.nodeContext(), body)

			s.NotEqual(providers.ExecExternalRedirection, execResp.Status)
			s.Empty(execResp.RedirectURL)
			s.NotEqual(string(extensionOutcomeError), s.onlyEvent().Data[event.DataKey.Outcome])
		})
	}
}

func (s *ExtensionExecutorTestSuite) TestExecute_RedirectWaitsForTheBrowserToReturn() {
	execResp := s.run(s.nodeContext(), `{"actionStatus":"INCOMPLETE","redirectUrl":"https://pin.example.com/entry"}`)

	s.Equal(providers.ExecExternalRedirection, execResp.Status)
	s.Equal("https://pin.example.com/entry", execResp.RuntimeData[extensionRedirectPendingKey("risk_check")])
}

func (s *ExtensionExecutorTestSuite) TestExecute_ReturnFromTheRedirectForwardsItsCodeToTheSameExecution() {
	cases := []struct {
		name      string
		inputKeys []interface{}
	}{
		{name: "code not named"},
		{name: "code named", inputKeys: []interface{}{"code"}},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			s.SetupTest()
			defer s.TearDownTest()
			s.answerInTurn(`{"actionStatus":"INCOMPLETE","redirectUrl":"https://pin.example.com/entry"}`,
				`{"actionStatus":"SUCCESS","verifiedUserId":"user-7"}`)
			ctx := s.nodeContext()
			ctx.UserInputs = map[string]string{}
			if tc.inputKeys != nil {
				ctx.NodeProperties[common.NodePropertyInputKeys] = tc.inputKeys
			}
			s.Equal(providers.ExecExternalRedirection, s.arrive(ctx).Status)

			ctx.UserInputs = map[string]string{"code": "pin-ok"}
			execResp := s.arrive(ctx)

			s.Equal(providers.ExecComplete, execResp.Status)
			s.Equal("user-7", ctx.RuntimeData["extension.risk_check.verifiedUserId"])
			s.NotContains(ctx.RuntimeData, extensionRedirectPendingKey("risk_check"),
				"the answer to the return ends the wait")
			s.NotContains(ctx.UserInputs, "code", "the returned code reaches no later step")
			s.Require().Len(s.requests, 2)
			var first, second extensionRequest
			s.Require().NoError(json.Unmarshal(s.requests[0].body, &first))
			s.Require().NoError(json.Unmarshal(s.requests[1].body, &second))
			s.Equal(first.ExecutionID, second.ExecutionID)
			s.Equal(map[string]string{}, first.UserInputs)
			s.Equal(map[string]string{"code": "pin-ok"}, second.UserInputs,
				"the service gets the code to check it issued it to the browser that completed its page")
		})
	}
}

func (s *ExtensionExecutorTestSuite) TestExecute_ReturnWithoutACodeIsRefusedWithoutACall() {
	for name, inputs := range map[string]map[string]string{
		"no code":    {},
		"empty code": {"code": ""},
	} {
		s.Run(name, func() {
			s.SetupTest()
			defer s.TearDownTest()
			s.answer(http.StatusOK, `{"actionStatus":"SUCCESS"}`)
			ctx := s.nodeContext()
			ctx.UserInputs = inputs
			ctx.RuntimeData[extensionRedirectPendingKey("risk_check")] = testExtensionPageURL

			execResp, err := s.executor.Execute(ctx)

			s.Require().NoError(err)
			s.Equal(providers.ExecExternalRedirection, execResp.Status)
			s.Equal(testExtensionPageURL, execResp.RedirectURL, "the browser is sent back to the service's page")
			s.Equal(&ErrExtensionReturnNotVerified, execResp.Error)
			s.Empty(s.requests, "the service is not asked for the outcome")
			s.Equal(map[string]string{extensionAttemptCountKey("risk_check"): "1"}, execResp.RuntimeData,
				"a refused return counts as an attempt")
			s.Equal(testExtensionPageURL, ctx.RuntimeData[extensionRedirectPendingKey("risk_check")],
				"the step still waits for the browser that left")
			s.Equal(string(extensionOutcomeReturnRefused), s.onlyEvent().Data[event.DataKey.Outcome])
		})
	}
}

func (s *ExtensionExecutorTestSuite) TestExecute_ACodeHeldBeforeTheRedirectDoesNotVerifyTheReturn() {
	s.answerInTurn(`{"actionStatus":"INCOMPLETE","redirectUrl":"` + testExtensionPageURL + `"}`)
	ctx := s.nodeContext()
	ctx.UserInputs = map[string]string{"code": "from-an-earlier-prompt"}
	s.Equal(providers.ExecExternalRedirection, s.arrive(ctx).Status)
	s.NotContains(ctx.UserInputs, "code", "the redirect drops the code the flow already held")

	s.published = nil
	execResp := s.arrive(ctx)

	s.Equal(providers.ExecExternalRedirection, execResp.Status)
	s.Equal(&ErrExtensionReturnNotVerified, execResp.Error)
	s.Len(s.requests, 1, "the return without its own code is not sent to the service")
	s.Equal(string(extensionOutcomeReturnRefused), s.onlyEvent().Data[event.DataKey.Outcome])
}

func (s *ExtensionExecutorTestSuite) TestExecute_ReturnsWithoutACodeThatUseUpTheAttemptsEndTheFlow() {
	s.answerInTurn(`{"actionStatus":"INCOMPLETE","redirectUrl":"`+testExtensionPageURL+`"}`,
		`{"actionStatus":"SUCCESS"}`)
	ctx := s.nodeContext()
	ctx.UserInputs = map[string]string{}
	ctx.NodeProperties[common.NodePropertyMaxAttempts] = float64(2)
	s.Equal(providers.ExecExternalRedirection, s.arrive(ctx).Status)
	for range 2 {
		ctx.UserInputs = map[string]string{}
		s.Equal(providers.ExecExternalRedirection, s.arrive(ctx).Status)
	}
	s.published = nil
	ctx.UserInputs = map[string]string{"code": "pin-ok"}

	execResp, err := s.executor.Execute(ctx)

	s.Error(err, "the limit reached by returns without the code is not a failure an onFailure route forwards")
	s.Nil(execResp)
	s.Len(s.requests, 1, "not even a valid code is checked once the limit is reached")
	s.Equal(string(extensionOutcomeAttemptsExceeded), s.onlyEvent().Data[event.DataKey.Outcome])
}

func (s *ExtensionExecutorTestSuite) TestExecute_ValidCodeIsCheckedWhileAttemptsRemain() {
	s.answerInTurn(`{"actionStatus":"INCOMPLETE","redirectUrl":"`+testExtensionPageURL+`"}`,
		`{"actionStatus":"SUCCESS","verifiedUserId":"user-7"}`)
	ctx := s.nodeContext()
	ctx.UserInputs = map[string]string{}
	ctx.NodeProperties[common.NodePropertyMaxAttempts] = float64(2)
	s.arrive(ctx)
	ctx.UserInputs = map[string]string{}
	s.Equal(&ErrExtensionReturnNotVerified, s.arrive(ctx).Error)
	ctx.UserInputs = map[string]string{"code": "pin-ok"}

	execResp := s.arrive(ctx)

	s.Equal(providers.ExecComplete, execResp.Status, "a stray return does not lock out the browser that holds the code")
	s.Equal("user-7", ctx.RuntimeData["extension.risk_check.verifiedUserId"])
	s.Len(s.requests, 2)
}

func (s *ExtensionExecutorTestSuite) TestExecute_ReturnWithoutAnAnswerKeepsWaiting() {
	s.answer(http.StatusOK, `{"actionStatus":"SUCCESS"}`)
	url := s.server.URL
	s.server.Close()
	s.server = nil
	s.resolveTo(url, time.Second)
	ctx := s.nodeContext()
	ctx.UserInputs = map[string]string{"code": "pin-ok"}
	ctx.RuntimeData[extensionRedirectPendingKey("risk_check")] = testExtensionPageURL

	execResp, err := s.executor.Execute(ctx)

	s.Require().NoError(err)
	s.assertCallFailed(execResp)
	s.Equal(testExtensionPageURL, ctx.RuntimeData[extensionRedirectPendingKey("risk_check")])
}

func (s *ExtensionExecutorTestSuite) TestExecute_RedirectIsNotCountedAsAnAttempt() {
	s.answerInTurn(`{"actionStatus":"INCOMPLETE","redirectUrl":"https://pin.example.com/entry"}`,
		`{"actionStatus":"INCOMPLETE","redirectUrl":"https://pin.example.com/entry"}`, `{"actionStatus":"FAILED"}`)
	ctx := s.nodeContext()
	ctx.NodeProperties[common.NodePropertyMaxAttempts] = float64(1)
	s.arrive(ctx)
	ctx.UserInputs = map[string]string{"code": "pin-1"}
	s.arrive(ctx)
	ctx.UserInputs = map[string]string{"code": "pin-2"}

	execResp := s.arrive(ctx)

	s.Len(s.requests, 3, "redirects do not use up the attempts")
	s.Equal(ErrExtensionActionFailed.Code, execResp.Error.Code)
}

func (s *ExtensionExecutorTestSuite) TestExecute_RedirectURLIsNeverStored() {
	execResp := s.run(s.nodeContext(), `{"actionStatus":"SUCCESS","redirectUrl":"https://x.example.com","risk":"1"}`)

	s.Equal(providers.ExecComplete, execResp.Status)
	s.Equal(map[string]string{"extension.risk_check.risk": "1"}, execResp.RuntimeData)
}

func (s *ExtensionExecutorTestSuite) TestExecute_StopsWithoutACallOnceMaxAttemptsAreUsed() {
	s.answerInTurn(`{"actionStatus":"FAILED","failureReason":"wrong_pin"}`,
		`{"actionStatus":"INCOMPLETE","failureDescription":"Try again."}`, `{"actionStatus":"FAILED"}`)
	ctx := s.nodeContext()
	ctx.NodeProperties[common.NodePropertyMaxAttempts] = float64(3)
	for range 3 {
		s.arrive(ctx)
	}
	s.published = nil

	execResp := s.arrive(ctx)

	s.Len(s.requests, 3, "the service is not called once the limit is reached")
	s.Equal(providers.ExecFailure, execResp.Status)
	s.Require().NotNil(execResp.Error)
	s.Equal(ErrExtensionAttemptsExceeded, *execResp.Error)
	s.Empty(execResp.RuntimeData)
	evt := s.onlyEvent()
	s.Equal(string(extensionOutcomeAttemptsExceeded), evt.Data[event.DataKey.Outcome])
	s.Equal(testExtensionConnectionID, evt.Data[event.DataKey.ConnectionID])
	s.NotContains(evt.Data, event.DataKey.HTTPStatus)
}

func (s *ExtensionExecutorTestSuite) TestExecute_DefaultLimitIsFiveFailedAnswers() {
	s.answerInTurn(`{"actionStatus":"FAILED"}`)
	ctx := s.nodeContext()
	for range 5 {
		s.Equal(ErrExtensionActionFailed.Code, s.arrive(ctx).Error.Code)
	}

	execResp := s.arrive(ctx)

	s.Len(s.requests, 5)
	s.Equal(ErrExtensionAttemptsExceeded.Code, execResp.Error.Code)
}

func (s *ExtensionExecutorTestSuite) TestExecute_SuccessAndErrorAnswersAreNotCounted() {
	s.answerInTurn(`{"actionStatus":"SUCCESS"}`, `{"actionStatus":"ERROR"}`, `{"note":"outside the contract"}`,
		`{"actionStatus":"FAILED"}`, `{"actionStatus":"SUCCESS"}`)
	ctx := s.nodeContext()
	ctx.NodeProperties[common.NodePropertyMaxAttempts] = float64(1)
	for range 4 {
		s.arrive(ctx)
	}
	s.Equal("1", ctx.RuntimeData[extensionAttemptCountKey("risk_check")])

	execResp := s.arrive(ctx)

	s.Len(s.requests, 4)
	s.Equal(ErrExtensionAttemptsExceeded.Code, execResp.Error.Code)
}

func (s *ExtensionExecutorTestSuite) TestExecute_EachStepCountsItsOwnAttempts() {
	s.answerInTurn(`{"actionStatus":"FAILED"}`)
	ctx := s.nodeContext()
	ctx.NodeProperties[common.NodePropertyMaxAttempts] = float64(1)
	s.arrive(ctx)
	ctx.CurrentNodeID = "pin_check"

	execResp := s.arrive(ctx)

	s.Equal(ErrExtensionActionFailed.Code, execResp.Error.Code, "another step's answers do not count")
	s.Len(s.requests, 2)
}

func (s *ExtensionExecutorTestSuite) TestExecute_UnreadableAttemptCountIsAnErrorBeforeAnyCall() {
	for _, count := range []string{"two", "-1"} {
		s.Run(count, func() {
			s.SetupTest()
			defer s.TearDownTest()
			s.answer(http.StatusOK, `{"actionStatus":"SUCCESS"}`)
			ctx := s.nodeContext()
			ctx.RuntimeData[extensionAttemptCountKey("risk_check")] = count

			execResp, err := s.executor.Execute(ctx)

			s.assertInternalFailureWithoutCall(execResp, err, extensionOutcomeError, extensionErrorKindInternal)
			s.connections.AssertNotCalled(s.T(), "GetResolvedConnection", mock.Anything, mock.Anything)
		})
	}
}

func (s *ExtensionExecutorTestSuite) TestExecute_AnswerCannotSetEngineState() {
	attemptKey := extensionAttemptCountKey("risk_check")
	ctx := s.nodeContext()
	ctx.RuntimeData[attemptKey] = "2"

	execResp := s.run(ctx, `{"actionStatus":"INCOMPLETE","userID":"u-9","groups":"[\"admins\"]",`+
		`"password":"p","`+attemptKey+`":"0"}`)

	s.Equal(providers.ExecUserInputRequired, execResp.Status)
	s.Equal(map[string]string{
		"extension.risk_check.userID":        "u-9",
		"extension.risk_check.groups":        `["admins"]`,
		"extension.risk_check.password":      "p",
		"extension.risk_check." + attemptKey: "0",
		attemptKey:                           "3",
	}, execResp.RuntimeData)
}

// R5

func (s *ExtensionExecutorTestSuite) TestExecute_SendsNoUserInputsWithoutInputKeys() {
	s.run(s.nodeContext(), `{"actionStatus":"SUCCESS"}`)

	s.JSONEq(`{}`, string(s.sentBody()["userInputs"]))
	s.NotContains(string(s.requests[0].body), "alice-password")
}

func (s *ExtensionExecutorTestSuite) TestExecute_SendsOnlyNamedInputsThatArePresent() {
	ctx := s.nodeContext()
	ctx.NodeProperties[common.NodePropertyInputKeys] = []interface{}{"username", "password", "otp"}

	s.run(ctx, `{"actionStatus":"SUCCESS"}`)

	s.JSONEq(`{"username":"alice","password":"alice-password"}`, string(s.sentBody()["userInputs"]))
}

func (s *ExtensionExecutorTestSuite) TestExecute_UnusablePropertyValueFailsBeforeAnyCallAndStoresNothing() {
	for name, properties := range map[string]map[string]interface{}{
		"input keys as a string":        {common.NodePropertyInputKeys: "username,password"},
		"runtime data keys as a string": {common.NodePropertyRuntimeDataKeys: "riskTier"},
		"empty input keys":              {common.NodePropertyInputKeys: []interface{}{}},
		"blank runtime data key":        {common.NodePropertyRuntimeDataKeys: []interface{}{" "}},
		"empty response keys":           {common.NodePropertyResponseKeys: []interface{}{}},
		"non-string response key":       {common.NodePropertyResponseKeys: []interface{}{"riskScore", 1}},
		"blank response key in string":  {common.NodePropertyResponseKeys: "riskScore,"},
		"max attempts zero":             {common.NodePropertyMaxAttempts: float64(0)},
		"max attempts over the bound":   {common.NodePropertyMaxAttempts: float64(21)},
	} {
		s.Run(name, func() {
			s.SetupTest()
			defer s.TearDownTest()
			s.answer(http.StatusOK, `{"actionStatus":"SUCCESS","riskScore":"1"}`)
			ctx := s.nodeContext()
			ctx.RuntimeData["extension.risk_check.riskScore"] = "earlier"
			for key, value := range properties {
				ctx.NodeProperties[key] = value
			}

			execResp, err := s.executor.Execute(ctx)

			s.assertConfigInvalidWithoutCall(execResp, err)
			s.Equal("earlier", ctx.RuntimeData["extension.risk_check.riskScore"])
			s.connections.AssertNotCalled(s.T(), "GetResolvedConnection", mock.Anything, mock.Anything)
		})
	}
}

func (s *ExtensionExecutorTestSuite) TestExecute_RuntimeDataKeysOutsideTheAllowListIsAConfigErrorBeforeAnyCall() {
	for _, key := range []string{common.RuntimeKeyClientID, "applicationId", userAttributePassword,
		common.RuntimeKeyOTPSessionToken, common.RuntimeKeyProvenSubject, extensionAttemptCountKey("risk_check"),
		"riskTier", "userId", "extensionData"} {
		s.Run(key, func() {
			s.SetupTest()
			defer s.TearDownTest()
			s.answer(http.StatusOK, `{"actionStatus":"SUCCESS"}`)
			ctx := s.nodeContext()
			ctx.RuntimeData[key] = "SECRET-MARKER"
			ctx.NodeProperties[common.NodePropertyRuntimeDataKeys] = []interface{}{userAttributeUserID, key}

			execResp, err := s.executor.Execute(ctx)

			s.assertConfigInvalidWithoutCall(execResp, err)
		})
	}
}

func (s *ExtensionExecutorTestSuite) TestExecute_DefaultRuntimeDataIsUserIDOnly() {
	s.run(s.nodeContext(), `{"actionStatus":"SUCCESS"}`)

	s.JSONEq(`{"userID":"user-1"}`, string(s.sentBody()["runtimeData"]))
}

func (s *ExtensionExecutorTestSuite) TestExecute_RuntimeDataKeysRestrictsToNamedKeysThatArePresent() {
	ctx := s.nodeContext()
	ctx.NodeProperties[common.NodePropertyRuntimeDataKeys] = []interface{}{"extension.earlier.riskTier",
		"extension.earlier.riskScore"}

	s.run(ctx, `{"actionStatus":"SUCCESS"}`)

	s.JSONEq(`{"extension.earlier.riskTier":"silver"}`, string(s.sentBody()["runtimeData"]))
}

func (s *ExtensionExecutorTestSuite) TestExecute_SendsFlowContextWithoutSecrets() {
	ctx := s.nodeContext()
	ctx.CurrentAction = "submit"
	ctx.Application = providers.Application{
		ID: "app-1", OUID: "ou-1", Name: "Sample App", Type: "browser",
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{{
			OAuthConfig: &providers.OAuthConfigWithSecret{ClientID: "client-1", ClientSecret: "client-secret-value"},
		}},
	}
	ctx.AuthUser.SetStateFor("default", providers.AuthState{
		EntityReference: &providers.EntityReference{
			EntityID: "user-1", EntityCategory: "user", EntityType: "customer", OUID: "ou-1"},
		EntityReferenceToken: "entity-reference-token-value",
		AttributeToken:       "attribute-token-value",
		Attributes: &providers.AttributesResponse{
			Attributes: map[string]*providers.AttributeResponse{"email": {Value: "alice@example.com"}}},
	})

	s.run(ctx, `{"actionStatus":"SUCCESS"}`)

	s.JSONEq(`{
		"version": "1",
		"executionId": "019a1b2c-3d4e-7f60-8a9b-0c1d2e3f4a5b",
		"flowType": "AUTHENTICATION",
		"currentAction": "submit",
		"currentNodeId": "risk_check",
		"userInputs": {},
		"runtimeData": {"userID": "user-1"},
		"application": {"id": "app-1", "ouId": "ou-1", "name": "Sample App", "type": "browser"},
		"authUser": {"default": {"entityReference": {"entityId": "user-1", "entityCategory": "user",
			"entityType": "customer", "ouId": "ou-1"}}}
	}`, string(s.requests[0].body))
	for _, secret := range []string{"client-secret-value", "entity-reference-token-value", "attribute-token-value",
		"alice@example.com"} {
		s.NotContains(string(s.requests[0].body), secret)
	}
}

func (s *ExtensionExecutorTestSuite) TestExecute_SendsEmptyAuthUserBeforeAuthentication() {
	ctx := s.nodeContext()
	delete(ctx.RuntimeData, userAttributeUserID)

	s.run(ctx, `{"actionStatus":"SUCCESS"}`)

	body := s.sentBody()
	s.JSONEq(`{}`, string(body["authUser"]))
	s.JSONEq(`{}`, string(body["runtimeData"]))
	s.NotContains(body, "currentAction")
}

// R6

func (s *ExtensionExecutorTestSuite) TestExecute_StoresTextNumbersBooleansAndJSON() {
	execResp := s.run(s.nodeContext(), `{"actionStatus":"SUCCESS","risk":"low","score":12.50,`+
		`"big":12345678901234567890,`+
		`"trusted":true,"claims":{"tier":"gold","levels":[1, 2]},"skipped":null}`)

	s.Equal(map[string]string{
		"extension.risk_check.risk": "low", "extension.risk_check.score": "12.50",
		"extension.risk_check.big": "12345678901234567890", "extension.risk_check.trusted": "true",
		"extension.risk_check.claims": `{"levels":[1,2],"tier":"gold"}`,
	}, execResp.RuntimeData)
}

func (s *ExtensionExecutorTestSuite) TestExecute_ResponseKeysAllowlist() {
	for name, responseKeys := range map[string]interface{}{
		"array":        []interface{}{"username"},
		"comma string": "username",
	} {
		s.Run(name, func() {
			s.SetupTest()
			defer s.TearDownTest()
			ctx := s.nodeContext()
			ctx.NodeProperties[common.NodePropertyResponseKeys] = responseKeys

			execResp := s.run(ctx, `{"actionStatus":"SUCCESS","username":"jdoe","accessToken":"upstream-token"}`)

			s.Equal(map[string]string{"extension.risk_check.username": "jdoe"}, execResp.RuntimeData)
		})
	}
}

func (s *ExtensionExecutorTestSuite) TestExecute_ProfileAttributesAndServiceDataAreStorable() {
	execResp := s.run(s.nodeContext(), `{"actionStatus":"SUCCESS","username":"jdoe","email":"j@example.com",`+
		`"given_name":"J","family_name":"Doe","riskTier":"gold","score":1,"enabled":true,"claims":{},`+
		`"tags":[],"serviceRef":"r","accessToken":"t","riskScore":"2","challengeId":"c"}`)

	s.Equal(providers.ExecComplete, execResp.Status)
	s.Len(execResp.RuntimeData, 13)
	for key := range execResp.RuntimeData {
		s.True(strings.HasPrefix(key, "extension.risk_check."), key)
	}
}

func (s *ExtensionExecutorTestSuite) TestExecute_SuccessAfterAFailureStoresNoFailureFields() {
	s.answerInTurn(`{"actionStatus":"FAILED","failureReason":"high_risk","failureDescription":"No."}`,
		`{"actionStatus":"SUCCESS"}`)
	ctx := s.nodeContext()
	s.arrive(ctx)

	succeeded := s.arrive(ctx)

	s.Empty(succeeded.RuntimeData)
	s.NotContains(ctx.RuntimeData, "failureReason")
	s.NotContains(ctx.RuntimeData, "failureDescription")
}

func (s *ExtensionExecutorTestSuite) TestExecute_EachCallReplacesTheStepNamespace() {
	s.answerInTurn(`{"actionStatus":"INCOMPLETE","failureDescription":"Enter the code.","challengeId":"c-1",`+
		`"riskScore":"40"}`, `{"actionStatus":"SUCCESS","riskScore":"12"}`)
	ctx := s.nodeContext()
	ctx.RuntimeData["extension.pin_check.verifiedUserId"] = "u-9"
	ctx.NodeProperties[common.NodePropertyRuntimeDataKeys] = []interface{}{"extension.risk_check.challengeId"}
	s.arrive(ctx)
	s.Equal("c-1", ctx.RuntimeData["extension.risk_check.challengeId"])

	s.arrive(ctx)

	s.Require().Len(s.requests, 2)
	var second map[string]json.RawMessage
	s.Require().NoError(json.Unmarshal(s.requests[1].body, &second))
	s.JSONEq(`{"extension.risk_check.challengeId":"c-1"}`, string(second["runtimeData"]),
		"the request is built before the namespace is replaced")
	s.NotContains(ctx.RuntimeData, "extension.risk_check.challengeId")
	s.Equal("12", ctx.RuntimeData["extension.risk_check.riskScore"])
	s.Equal("u-9", ctx.RuntimeData["extension.pin_check.verifiedUserId"], "another step's namespace is kept")
}

func (s *ExtensionExecutorTestSuite) TestExecute_ErrorAnswerClearsTheStepNamespace() {
	ctx := s.nodeContext()
	ctx.RuntimeData["extension.risk_check.riskScore"] = "12"

	execResp := s.run(ctx, `{"actionStatus":"ERROR"}`)

	s.assertCallFailed(execResp)
	s.NotContains(ctx.RuntimeData, "extension.risk_check.riskScore")
}

func (s *ExtensionExecutorTestSuite) TestExecute_NoAnswerKeepsTheStepNamespace() {
	s.answer(http.StatusOK, `{"actionStatus":"SUCCESS"}`)
	url := s.server.URL
	s.server.Close()
	s.server = nil
	s.resolveTo(url, time.Second)
	ctx := s.nodeContext()
	ctx.RuntimeData["extension.risk_check.riskScore"] = "12"

	execResp, err := s.executor.Execute(ctx)

	s.Require().NoError(err)
	s.assertCallFailed(execResp)
	s.Equal("12", ctx.RuntimeData["extension.risk_check.riskScore"])
}

// R7

func (s *ExtensionExecutorTestSuite) TestExecute_FailureDescriptionIsCleanedAndCut() {
	description := "Blocked\u0000 by\t\tpolicy\r\n\u0007" + strings.Repeat("é", 300)
	encoded, err := json.Marshal(description)
	s.Require().NoError(err)

	execResp := s.run(s.nodeContext(), `{"actionStatus":"FAILED","failureDescription":`+string(encoded)+`}`)

	shown := execResp.Error.ErrorDescription.String()
	s.LessOrEqual(len([]rune(shown)), 256)
	s.True(strings.HasPrefix(shown, "Blocked by policy "), shown)
	for _, r := range shown {
		s.False(r < 0x20 || r == 0x7f, "control character %q left in the description", r)
	}
}

func (s *ExtensionExecutorTestSuite) TestExecute_FailureDescriptionDropsFormatCharacters() {
	execResp := s.run(s.nodeContext(),
		`{"actionStatus":"FAILED","failureDescription":"Call \u202eegnahc\u202c support\u200b now\ufeff"}`)

	shown := execResp.Error.ErrorDescription.String()
	s.Equal("Call egnahc support now", shown)
	for _, r := range shown {
		s.False(unicode.Is(unicode.Cf, r), "format character %U left in the description", r)
	}
}

func (s *ExtensionExecutorTestSuite) TestExecute_CredentialFailureReasonsReturnTheNativeCredentialError() {
	for _, reason := range []string{"invalid_credentials", "user_not_found"} {
		for _, status := range []string{"FAILED", "INCOMPLETE"} {
			s.Run(reason+"/"+status, func() {
				s.SetupTest()
				defer s.TearDownTest()

				execResp := s.run(s.nodeContext(), `{"actionStatus":"`+status+`","failureReason":"`+reason+
					`","failureDescription":"No account for alice@example.com"}`)

				s.Require().NotNil(execResp.Error)
				s.Equal(ErrInvalidCredentials, *execResp.Error, "the same error the built-in steps return")
				encoded, err := json.Marshal(execResp)
				s.Require().NoError(err)
				s.NotContains(string(encoded), "alice@example.com")
				s.Equal(reason, s.onlyEvent().Data[event.DataKey.FailureReason])
			})
		}
	}
}

func (s *ExtensionExecutorTestSuite) TestExecute_FailedWithoutDescriptionUsesDefault() {
	execResp := s.run(s.nodeContext(), `{"actionStatus":"FAILED","failureDescription":" \n "}`)

	s.Equal(ErrExtensionActionFailed, *execResp.Error)
	s.Equal("The external service rejected the request", execResp.Error.ErrorDescription.String())
}

func (s *ExtensionExecutorTestSuite) TestExecute_InvalidFailureReasonIsDropped() {
	for _, reason := range []string{`"high risk"`, `"<script>"`, `"` + strings.Repeat("a", 65) + `"`, `7`} {
		s.Run(reason, func() {
			s.SetupTest()
			defer s.TearDownTest()

			execResp := s.run(s.nodeContext(), `{"actionStatus":"FAILED","failureReason":`+reason+`}`)

			s.NotContains(execResp.Error.ErrorDescription.Params, "reason")
			s.Empty(execResp.RuntimeData["failureReason"])
			s.NotContains(s.onlyEvent().Data, event.DataKey.FailureReason)
		})
	}
	s.Run("64 characters is kept", func() {
		s.SetupTest()
		defer s.TearDownTest()
		reason := strings.Repeat("a", 64)

		execResp := s.run(s.nodeContext(), `{"actionStatus":"FAILED","failureReason":"`+reason+`"}`)

		s.Equal(reason, execResp.Error.ErrorDescription.Params["reason"])
	})
}

// R8

func (s *ExtensionExecutorTestSuite) TestExecute_PublishesOneAuditEventPerExecution() {
	s.run(s.nodeContext(), `{"actionStatus":"FAILED","failureReason":"high_risk"}`)

	evt := s.onlyEvent()
	s.Equal(string(event.EventTypeExtensionCall), evt.Type)
	category, err := event.GetCategory(event.EventTypeExtensionCall)
	s.Require().NoError(err)
	s.Equal(event.CategoryFlows, category)
	s.Equal(providers.StatusFailure, evt.Status)
	s.Equal("019a1b2c-3d4e-7f60-8a9b-0c1d2e3f4a5b", evt.Data[event.DataKey.ExecutionID])
	s.Equal("risk_check", evt.Data[event.DataKey.NodeID])
	s.Equal(string(providers.FlowTypeAuthentication), evt.Data[event.DataKey.FlowType])
	s.Equal(testExtensionConnectionID, evt.Data[event.DataKey.ConnectionID])
	s.Equal(string(extensionOutcomeFailed), evt.Data[event.DataKey.Outcome])
	s.Equal("high_risk", evt.Data[event.DataKey.FailureReason])
	s.Equal(http.StatusOK, evt.Data[event.DataKey.HTTPStatus])
	s.Contains(evt.Data, event.DataKey.DurationMs)
	s.NotContains(evt.Data, event.DataKey.ErrorKind)
}

func (s *ExtensionExecutorTestSuite) TestExecute_ConfigErrorPublishesAConfigErrorEvent() {
	ctx := s.nodeContext()
	ctx.NodeProperties = map[string]interface{}{}

	_, err := s.executor.Execute(ctx)

	s.Require().NoError(err)
	evt := s.onlyEvent()
	s.Equal(string(extensionOutcomeConfigError), evt.Data[event.DataKey.Outcome])
	s.NotContains(evt.Data, event.DataKey.HTTPStatus)
}

func (s *ExtensionExecutorTestSuite) TestExecute_AuditEventCarriesNoSensitiveValues() {
	s.answer(http.StatusOK, `{"actionStatus":"INCOMPLETE","failureReason":"otp_required",`+
		`"failureDescription":"DESCRIPTION-MARKER","bodyField":"RESPONSE-MARKER"}`)
	s.connections.EXPECT().GetResolvedConnection(mock.Anything, testExtensionConnectionID).
		Return(&httpconnection.ResolvedHTTPConnection{URL: s.server.URL + "/URL-MARKER?q=QUERY-MARKER",
			Timeout: time.Second, Headers: http.Header{"X-Api-Key": {"HEADER-MARKER"}}}, nil)
	ctx := s.nodeContext()
	ctx.UserInputs["password"] = "INPUT-MARKER"
	ctx.RuntimeData["extension.earlier.riskTier"] = "RUNTIME-MARKER"
	ctx.NodeProperties[common.NodePropertyInputKeys] = []interface{}{"password"}
	ctx.NodeProperties[common.NodePropertyRuntimeDataKeys] = []interface{}{"extension.earlier.riskTier"}

	_, err := s.executor.Execute(ctx)

	s.Require().NoError(err)
	encoded, err := json.Marshal(s.onlyEvent())
	s.Require().NoError(err)
	for _, marker := range []string{"DESCRIPTION-MARKER", "RESPONSE-MARKER", "URL-MARKER", "QUERY-MARKER",
		"HEADER-MARKER", "INPUT-MARKER", "RUNTIME-MARKER", s.server.URL, testExtensionPassword} {
		s.NotContains(string(encoded), marker)
	}
}

func (s *ExtensionExecutorTestSuite) TestExecute_NoEventWhenObservabilityIsDisabled() {
	events := observabilityprovidermock.NewObservabilityProviderMock(s.T())
	events.EXPECT().IsEnabled().Return(false)
	executor := newExtensionExecutor(s.flowFactory(), s.connections, s.client(), events)
	ctx := s.nodeContext()
	ctx.NodeProperties = map[string]interface{}{}

	execResp, err := executor.Execute(ctx)

	s.Require().NoError(err)
	s.Equal(&ErrExtensionConfigInvalid, execResp.Error)
	events.AssertNotCalled(s.T(), "PublishEvent", mock.Anything, mock.Anything)
}
