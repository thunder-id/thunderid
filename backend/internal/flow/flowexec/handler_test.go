// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package flowexec

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/session"
	oauth2const "github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	sysContext "github.com/thunder-id/thunderid/internal/system/context"
	"github.com/thunder-id/thunderid/internal/system/projectscope"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"
)

const testFlowExecRequestBody = `{"applicationId":"app-1","flowType":"AUTHENTICATION","action":"submit"}`

type HandlerTestSuite struct {
	suite.Suite
}

func TestHandlerTestSuite(t *testing.T) {
	suite.Run(t, new(HandlerTestSuite))
}

// hourLongSessions returns a source that reports an SSO session lasts an hour.
func hourLongSessions(t *testing.T) sessionLifetime {
	source := newSessionLifetimeMock(t)
	source.EXPECT().AbsoluteTimeout(mock.Anything).Return(time.Hour)
	return source
}

// unreadSessions returns a source that fails the test if the SSO session lifetime is read, for a request
// that writes no SSO handle cookie.
func unreadSessions(t *testing.T) sessionLifetime {
	return newSessionLifetimeMock(t)
}

func (s *HandlerTestSuite) TestNewFlowExecutionHandler() {
	t := s.T()
	mockSvc := NewFlowExecServiceInterfaceMock(t)
	h := newFlowExecutionHandler(mockSvc,
		session.NewHandleTransport(session.TransportConfig{SecureCookies: false}), nil)
	s.NotNil(h)
	s.Equal(mockSvc, h.flowExecService)
}

func (s *HandlerTestSuite) TestHandleFlowError_ClientError_Returns400() {
	w := httptest.NewRecorder()
	svcErr := &tidcommon.ServiceError{
		Code: "FES-4001",
		Type: tidcommon.ClientErrorType,
		Error: tidcommon.I18nMessage{
			Key:          "client.error",
			DefaultValue: "bad request",
		},
	}
	handleFlowError(context.Background(), w, svcErr, nil)
	s.Equal(http.StatusBadRequest, w.Code)
}

func (s *HandlerTestSuite) TestHandleFlowError_ForbiddenError_Returns403() {
	w := httptest.NewRecorder()
	handleFlowError(context.Background(), w, &ErrorDirectFlowInitiationNotPermitted, nil)
	s.Equal(http.StatusForbidden, w.Code)
}

func (s *HandlerTestSuite) TestHandleFlowError_ApplicationNotUsable_Returns403() {
	w := httptest.NewRecorder()
	handleFlowError(context.Background(), w, &ErrorFlowApplicationNotUsable, nil)
	s.Equal(http.StatusForbidden, w.Code)
}

func (s *HandlerTestSuite) TestHandleFlowError_InvitationOUMissing_Returns403() {
	w := httptest.NewRecorder()
	handleFlowError(context.Background(), w, &ErrorInvitationOUMissing, nil)
	s.Equal(http.StatusForbidden, w.Code)
}

func (s *HandlerTestSuite) TestHandleFlowError_FlowNotSharedWithOU_Returns403() {
	w := httptest.NewRecorder()
	handleFlowError(context.Background(), w, &ErrorFlowNotSharedWithOU, nil)
	s.Equal(http.StatusForbidden, w.Code)
}

func (s *HandlerTestSuite) TestHandleFlowError_ServerError_Returns500() {
	w := httptest.NewRecorder()
	svcErr := &tidcommon.ServiceError{
		Code: "FES-5001",
		Type: tidcommon.ServerErrorType,
		Error: tidcommon.I18nMessage{
			Key:          "server.error",
			DefaultValue: "internal error",
		},
	}
	handleFlowError(context.Background(), w, svcErr, nil)
	s.Equal(http.StatusInternalServerError, w.Code)
}

func (s *HandlerTestSuite) TestConvertToAPIError() {
	svcErr := &tidcommon.ServiceError{
		Code: "FES-1234",
		Error: tidcommon.I18nMessage{
			Key:          "test.error",
			DefaultValue: "test message",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "test.error.desc",
			DefaultValue: "test description",
		},
	}
	resp := convertToAPIError(svcErr)
	s.Equal("FES-1234", resp.Code)
}

func (s *HandlerTestSuite) TestHandleFlowExecutionRequest_InvalidJSON() {
	t := s.T()
	mockSvc := NewFlowExecServiceInterfaceMock(t)
	h := newFlowExecutionHandler(mockSvc,
		session.NewHandleTransport(session.TransportConfig{SecureCookies: false}), nil)

	req := httptest.NewRequest(http.MethodPost, "/flow/execute", bytes.NewBufferString("not-json"))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.HandleFlowExecutionRequest(w, req)
	s.Equal(http.StatusBadRequest, w.Code)
}

func (s *HandlerTestSuite) TestHandleFlowExecutionRequest_ServiceError() {
	t := s.T()
	mockSvc := NewFlowExecServiceInterfaceMock(t)
	mockSvc.EXPECT().Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything).
		Return(nil, &ErrorDirectFlowInitiationNotPermitted)

	h := newFlowExecutionHandler(mockSvc,
		session.NewHandleTransport(session.TransportConfig{SecureCookies: false}), nil)
	req := httptest.NewRequest(http.MethodPost, "/flow/execute", bytes.NewBufferString(testFlowExecRequestBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.HandleFlowExecutionRequest(w, req)
	s.Equal(http.StatusForbidden, w.Code)
}

func (s *HandlerTestSuite) TestHandleFlowExecutionRequest_ByFlowID() {
	t := s.T()
	mockSvc := NewFlowExecServiceInterfaceMock(t)
	mockSvc.EXPECT().ExecuteByID(mock.Anything, "administration-1", "", true,
		"", mock.Anything, "", []SessionData{{FlowIdentifier: "identifier-1", SessionHandle: "body-handle"}}).
		Return(&FlowStep{
			ExecutionID: "execution-1", Status: providers.FlowStatusComplete,
		}, nil)
	h := newFlowExecutionHandler(mockSvc,
		session.NewHandleTransport(session.TransportConfig{SecureCookies: false}), nil)
	req := httptest.NewRequest(http.MethodPost, "/flow/execute",
		bytes.NewBufferString(`{"flowId":"administration-1","verbose":true,`+
			`"sessionData":[{"flowIdentifier":"identifier-1","sessionHandle":" body-handle "}]}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.HandleFlowExecutionRequest(w, req)
	s.Equal(http.StatusOK, w.Code)
}

func (s *HandlerTestSuite) TestHandleFlowExecutionRequest_Success() {
	t := s.T()
	mockSvc := NewFlowExecServiceInterfaceMock(t)
	flowStep := &FlowStep{
		ExecutionID: "exec-1",
		Status:      providers.FlowStatusIncomplete,
	}
	mockSvc.EXPECT().Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything).
		Return(flowStep, (*tidcommon.ServiceError)(nil))

	h := newFlowExecutionHandler(mockSvc,
		session.NewHandleTransport(session.TransportConfig{SecureCookies: false}), nil)
	req := httptest.NewRequest(http.MethodPost, "/flow/execute", bytes.NewBufferString(testFlowExecRequestBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.HandleFlowExecutionRequest(w, req)
	s.Equal(http.StatusOK, w.Code)
}

func (s *HandlerTestSuite) TestHandleFlowExecutionRequest_DataOmittedOnlyWhenEmpty() {
	cases := []struct {
		name     string
		step     *FlowStep
		expected string
	}{
		{
			name:     "complete without data",
			step:     &FlowStep{ExecutionID: "exec-1", Status: providers.FlowStatusComplete, Assertion: "jwt"},
			expected: `{"executionId":"exec-1","flowStatus":"COMPLETE","assertion":"jwt"}`,
		},
		{
			name: "complete with additional data",
			step: &FlowStep{ExecutionID: "exec-1", Status: providers.FlowStatusComplete, Assertion: "jwt",
				Data: FlowData{AdditionalData: map[string]string{"inviteLink": "https://localhost/invite"}}},
			expected: `{"executionId":"exec-1","flowStatus":"COMPLETE",` +
				`"data":{"additionalData":{"inviteLink":"https://localhost/invite"}},"assertion":"jwt"}`,
		},
		{
			name: "incomplete with redirect URL",
			step: &FlowStep{ExecutionID: "exec-1", Status: providers.FlowStatusIncomplete,
				Type: common.StepTypeView, Data: FlowData{RedirectURL: "https://localhost/next"}},
			expected: `{"executionId":"exec-1","flowStatus":"INCOMPLETE","type":"VIEW",` +
				`"data":{"redirectURL":"https://localhost/next"}}`,
		},
	}

	for _, tc := range cases {
		s.Run(tc.name, func() {
			mockSvc := NewFlowExecServiceInterfaceMock(s.T())
			mockSvc.EXPECT().Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
				mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
				mock.Anything).
				Return(tc.step, (*tidcommon.ServiceError)(nil))
			h := newFlowExecutionHandler(mockSvc, nil, nil)
			req := httptest.NewRequest(http.MethodPost, "/flow/execute", bytes.NewBufferString(testFlowExecRequestBody))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			h.HandleFlowExecutionRequest(w, req)

			s.Equal(http.StatusOK, w.Code)
			s.JSONEq(tc.expected, w.Body.String())
		})
	}
}

// TestHandleFlowExecutionRequest_PropagatesInboundSSOCookie verifies the inbound per-flow SSO
// cookie is read off the request and propagated onto the context handed to the flow service.
func (s *HandlerTestSuite) TestHandleFlowExecutionRequest_PropagatesInboundSSOCookie() {
	t := s.T()
	mockSvc := NewFlowExecServiceInterfaceMock(t)

	var gotInbound session.InboundHandleInterface
	var gotOK bool
	transport := session.NewHandleTransport(session.TransportConfig{SecureCookies: false})
	mockSvc.EXPECT().Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything).
		Run(func(ctx context.Context, _ string, _ string, _ string, _ string, _ bool, _ string,
			_ map[string]string, _ string, _ string, _ string,
			_ []SessionData) {
			gotInbound, gotOK = session.InboundFrom(ctx)
		}).
		Return(&FlowStep{ExecutionID: "exec-1", Status: providers.FlowStatusIncomplete},
			(*tidcommon.ServiceError)(nil))

	h := newFlowExecutionHandler(mockSvc, transport, nil)
	req := httptest.NewRequest(http.MethodPost, "/flow/execute", bytes.NewBufferString(testFlowExecRequestBody))
	req.Header.Set("Content-Type", "application/json")
	// Obtain the per-flow cookie from the transport itself, as a browser would from an earlier response.
	issued := httptest.NewRecorder()
	transport.Write(&session.Exchange{Response: issued}, "flow-1", "inbound-handle", time.Hour)
	for _, ck := range issued.Result().Cookies() {
		req.AddCookie(ck)
	}
	w := httptest.NewRecorder()

	h.HandleFlowExecutionRequest(w, req)

	s.Equal(http.StatusOK, w.Code)
	s.Require().True(gotOK, "inbound SSO transport inputs must be propagated onto the service context")
	s.Equal("inbound-handle", gotInbound.HandleFor("flow-1"))
}

// TestHandleFlowExecutionRequest_CapturesCurrentRequest verifies the current step's request headers
// and query params are captured onto the service context, with credential headers stripped.
func (s *HandlerTestSuite) TestHandleFlowExecutionRequest_CapturesCurrentRequest() {
	t := s.T()
	mockSvc := NewFlowExecServiceInterfaceMock(t)

	var gotRequest *providers.CurrentRequest
	mockSvc.EXPECT().Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything).
		Run(func(ctx context.Context, _ string, _ string, _ string, _ string, _ bool, _ string,
			_ map[string]string, _ string, _ string, _ string,
			_ []SessionData) {
			gotRequest = common.CurrentRequestFrom(ctx)
		}).
		Return(&FlowStep{ExecutionID: "exec-1", Status: providers.FlowStatusIncomplete},
			(*tidcommon.ServiceError)(nil))

	h := newFlowExecutionHandler(mockSvc,
		session.NewHandleTransport(session.TransportConfig{SecureCookies: false}), nil)
	req := httptest.NewRequest(http.MethodPost, "/flow/execute?utm_source=newsletter&client_secret=supersecret",
		bytes.NewBufferString(testFlowExecRequestBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "curl/8.0")
	req.Header.Set("Authorization", "Bearer secret")
	w := httptest.NewRecorder()

	h.HandleFlowExecutionRequest(w, req)

	s.Equal(http.StatusOK, w.Code)
	s.Require().NotNil(gotRequest, "current request must be captured onto the service context")
	s.Equal("curl/8.0", http.Header(gotRequest.Headers).Get("User-Agent"))
	s.Empty(http.Header(gotRequest.Headers).Get("Authorization"), "credential headers must be stripped")
	// The inbound host is folded in under Host so {{request(current.header.Host)}} resolves.
	s.Equal("example.com", http.Header(gotRequest.Headers).Get("Host"))
	s.Require().Contains(gotRequest.QueryParams, "utm_source")
	s.Equal("newsletter", gotRequest.QueryParams["utm_source"][0])
	// client_secret is a credential query param and must be stripped at capture.
	s.NotContains(gotRequest.QueryParams, "client_secret", "credential query params must be stripped")
}

// TestHandleFlowExecutionRequest_WritesSSOHandleCookie verifies a minted handle is emitted as the
// per-flow cookie with the configured TTL and secure/http-only transport settings, and that a handle the
// request presented is not set again.
func (s *HandlerTestSuite) TestHandleFlowExecutionRequest_WritesSSOHandleCookie() {
	for _, tc := range []struct {
		name   string
		reused bool
	}{
		{"a minted handle", false},
		{"the presented handle", true},
	} {
		s.Run(tc.name, func() {
			t := s.T()
			mockSvc := NewFlowExecServiceInterfaceMock(t)
			flowStep := &FlowStep{
				ExecutionID:     "exec-1",
				Status:          providers.FlowStatusComplete,
				SSOHandleOut:    "the-handle",
				SSOFlowID:       "flow-1",
				SSOHandleReused: tc.reused,
			}
			mockSvc.EXPECT().Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
				mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
				mock.Anything).
				Return(flowStep, (*tidcommon.ServiceError)(nil))

			// secure=true and a non-zero TTL so the emitted cookie carries the expected transport settings.
			transport := session.NewHandleTransport(session.TransportConfig{SecureCookies: true})
			// A presented handle is not written again, so its session's lifetime is not read.
			sessions := unreadSessions(t)
			if !tc.reused {
				sessions = hourLongSessions(t)
			}
			h := newFlowExecutionHandler(mockSvc, transport, sessions)
			req := httptest.NewRequest(http.MethodPost, "/flow/execute",
				bytes.NewBufferString(testFlowExecRequestBody))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			h.HandleFlowExecutionRequest(w, req)

			s.Equal(http.StatusOK, w.Code)
			cookies := w.Result().Cookies()
			if tc.reused {
				s.Empty(cookies)
				return
			}
			s.Require().Len(cookies, 1, "expected the per-flow SSO handle cookie to be set")
			ssoCookie := cookies[0]
			// Read the cookie back through the transport to prove it is keyed by the step's SSO flow ID.
			next := httptest.NewRequest(http.MethodPost, "/flow/execute", nil)
			next.AddCookie(ssoCookie)
			s.Equal("the-handle", transport.Read(&session.Exchange{Request: next}).HandleFor("flow-1"))
			s.Equal("the-handle", ssoCookie.Value)
			s.Equal(int(time.Hour.Seconds()), ssoCookie.MaxAge)
			s.Positive(ssoCookie.MaxAge, "cookie TTL must be non-zero")
			s.True(ssoCookie.Secure)
			s.True(ssoCookie.HttpOnly)
		})
	}
}

// TestHandleFlowExecutionRequest_ReturnsSessionData verifies the sessions a step started and ended
// reach the response body.
func (s *HandlerTestSuite) TestHandleFlowExecutionRequest_ReturnsSessionData() {
	issued := []IssuedSessionData{{
		SessionData: SessionData{FlowIdentifier: "identifier-1", SessionHandle: "minted-handle"},
		ExpiresIn:   3600,
	}}
	cleared := []string{"identifier-2"}
	mockSvc := NewFlowExecServiceInterfaceMock(s.T())
	mockSvc.EXPECT().Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything).
		Return(&FlowStep{
			ExecutionID:     "exec-1",
			Status:          providers.FlowStatusComplete,
			SessionData:     issued,
			ClearedSessions: cleared,
		}, (*tidcommon.ServiceError)(nil))

	h := newFlowExecutionHandler(mockSvc, session.NewHandleTransport(session.TransportConfig{}),
		unreadSessions(s.T()))
	req := httptest.NewRequest(http.MethodPost, "/flow/execute", bytes.NewBufferString(testFlowExecRequestBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.HandleFlowExecutionRequest(w, req)

	s.Equal(http.StatusOK, w.Code)
	var resp FlowResponse
	s.Require().NoError(json.Unmarshal(w.Body.Bytes(), &resp))
	s.Equal(issued, resp.SessionData)
	s.Equal(cleared, resp.ClearedSessions)
}

func (s *HandlerTestSuite) TestHandleFlowExecutionRequest_ReturnsExpiresIn() {
	testCases := []struct {
		name      string
		expiresAt time.Time
		expected  int64
	}{
		{name: "paused execution", expiresAt: time.Now().Add(10 * time.Minute), expected: 600},
		{name: "no expiry", expiresAt: time.Time{}},
		{name: "already expired", expiresAt: time.Now().Add(-time.Second)},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			mockSvc := NewFlowExecServiceInterfaceMock(s.T())
			mockSvc.EXPECT().Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything,
				mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
				mock.Anything, mock.Anything).
				Return(&FlowStep{
					ExecutionID: "exec-1",
					Status:      providers.FlowStatusIncomplete,
					ExpiresAt:   tc.expiresAt,
				}, (*tidcommon.ServiceError)(nil))

			h := newFlowExecutionHandler(mockSvc, session.NewHandleTransport(session.TransportConfig{}), nil)
			req := httptest.NewRequest(http.MethodPost, "/flow/execute",
				bytes.NewBufferString(testFlowExecRequestBody))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			h.HandleFlowExecutionRequest(w, req)

			s.Equal(http.StatusOK, w.Code)
			if tc.expected == 0 {
				s.NotContains(w.Body.String(), "expiresIn")
				return
			}
			var resp FlowResponse
			s.Require().NoError(json.Unmarshal(w.Body.Bytes(), &resp))
			s.InDelta(tc.expected, resp.ExpiresIn, 1)
		})
	}
}

// TestHandleFlowExecutionRequest_PassesRequestSessionData verifies the session data a caller sends in the
// request body reaches the flow service sanitized.
func (s *HandlerTestSuite) TestHandleFlowExecutionRequest_PassesRequestSessionData() {
	mockSvc := NewFlowExecServiceInterfaceMock(s.T())
	mockSvc.EXPECT().Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, []SessionData{
			{FlowIdentifier: "identifier-1", SessionHandle: "body-handle"},
			{FlowIdentifier: "identifier-2", SessionHandle: "other-handle"},
		}).
		Return(&FlowStep{ExecutionID: "exec-1", Status: providers.FlowStatusComplete},
			(*tidcommon.ServiceError)(nil))

	h := newFlowExecutionHandler(mockSvc, session.NewHandleTransport(session.TransportConfig{}),
		unreadSessions(s.T()))
	body := `{"applicationId":"app-1","flowType":"AUTHENTICATION","sessionData":[` +
		`{"flowIdentifier":" identifier-1 ","sessionHandle":" body-handle "},` +
		`{"flowIdentifier":"identifier-2","sessionHandle":"other-handle"}]}`
	req := httptest.NewRequest(http.MethodPost, "/flow/execute", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.HandleFlowExecutionRequest(w, req)

	s.Equal(http.StatusOK, w.Code)
}

func (s *HandlerTestSuite) TestHandleFlowExecutionRequest_RejectsIncompleteSessionData() {
	cases := []struct {
		name  string
		entry string
	}{
		{"no flow identifier", `{"sessionHandle":"body-handle"}`},
		{"no session handle", `{"flowIdentifier":"identifier-1"}`},
		{"a blank session handle", `{"flowIdentifier":"identifier-1","sessionHandle":"  "}`},
	}

	for _, tc := range cases {
		s.Run(tc.name, func() {
			mockSvc := NewFlowExecServiceInterfaceMock(s.T())
			h := newFlowExecutionHandler(mockSvc, session.NewHandleTransport(session.TransportConfig{}),
				unreadSessions(s.T()))
			body := `{"applicationId":"app-1","flowType":"AUTHENTICATION","sessionData":[` + tc.entry + `]}`
			req := httptest.NewRequest(http.MethodPost, "/flow/execute", bytes.NewBufferString(body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			h.HandleFlowExecutionRequest(w, req)

			s.Equal(http.StatusBadRequest, w.Code)
			s.Contains(w.Body.String(), APIErrorInvalidSessionData.Code)
		})
	}
}

// A sign-in start carries the organization unit it names on the service context; none named carries none.
func (s *HandlerTestSuite) TestHandleFlowExecutionRequest_PutsOUIDOnTheContext() {
	cases := []struct {
		name     string
		ouID     string
		wantOUID string
	}{
		{"named", `"ouId":" ou-1 ",`, "ou-1"},
		{"blank", `"ouId":"  ",`, ""},
		{"absent", "", ""},
	}

	for _, tc := range cases {
		s.Run(tc.name, func() {
			mockSvc := NewFlowExecServiceInterfaceMock(s.T())
			gotOUID := "unset"
			mockSvc.EXPECT().Execute(mock.Anything, "app-1", "", string(providers.FlowTypeAuthentication),
				mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
				mock.Anything, mock.Anything).
				Run(func(ctx context.Context, _ string, _ string, _ string, _ string, _ bool, _ string,
					_ map[string]string, _ string, _ string, _ string, _ []SessionData) {
					gotOUID = sysContext.GetAccessingOUID(ctx)
				}).
				Return(&FlowStep{ExecutionID: "exec-1", Status: providers.FlowStatusIncomplete},
					(*tidcommon.ServiceError)(nil)).Once()

			h := newFlowExecutionHandler(mockSvc, nil, nil)
			body := `{` + tc.ouID + `"applicationId":"app-1","flowType":"AUTHENTICATION"}`
			req := httptest.NewRequest(http.MethodPost, "/flow/execute", bytes.NewBufferString(body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			h.HandleFlowExecutionRequest(w, req)

			s.Equal(http.StatusOK, w.Code)
			s.Equal(tc.wantOUID, gotOUID)
		})
	}
}

// An organization unit is accepted only on a request that starts a sign-in; anywhere else it is refused
// before the service is called.
func (s *HandlerTestSuite) TestHandleFlowExecutionRequest_RejectsOUIDOutsideASignInStart() {
	cases := []struct {
		name string
		body string
	}{
		{"a continued flow", `{"executionId":"exec-1","action":"submit","ouId":"ou-1"}`},
		{"a continued sign-in", `{"executionId":"exec-1","flowType":"AUTHENTICATION","ouId":"ou-1"}`},
		{"a registration start", `{"applicationId":"app-1","flowType":"REGISTRATION","ouId":"ou-1"}`},
		{"a sign-out start", `{"applicationId":"app-1","flowType":"SIGNOUT","ouId":"ou-1"}`},
		{"no flow type", `{"applicationId":"app-1","ouId":"ou-1"}`},
		{"a flow selected by ID", `{"flowId":"administration-1","ouId":"ou-1"}`},
		{"a flow selected by ID as a sign-in", `{"flowId":"admin-1","flowType":"AUTHENTICATION","ouId":"ou-1"}`},
	}

	for _, tc := range cases {
		s.Run(tc.name, func() {
			h := newFlowExecutionHandler(NewFlowExecServiceInterfaceMock(s.T()), nil, nil)
			req := httptest.NewRequest(http.MethodPost, "/flow/execute", bytes.NewBufferString(tc.body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			h.HandleFlowExecutionRequest(w, req)

			s.Equal(http.StatusBadRequest, w.Code)
			s.Contains(w.Body.String(), APIErrorOUIDNotAllowed.Code)
		})
	}
}

// A sign-in start carries the maximum authentication age it names on the service context; none named carries none.
func (s *HandlerTestSuite) TestHandleFlowExecutionRequest_PutsMaxAgeOnTheContext() {
	cases := []struct {
		name      string
		maxAge    string
		wantAge   int64
		wantGiven bool
	}{
		{"named", `"maxAge":180,`, 180, true},
		{"zero", `"maxAge":0,`, 0, true},
		{"absent", "", 0, false},
	}

	for _, tc := range cases {
		s.Run(tc.name, func() {
			mockSvc := NewFlowExecServiceInterfaceMock(s.T())
			var gotAge int64
			var gotGiven bool
			mockSvc.EXPECT().Execute(mock.Anything, "app-1", "", string(providers.FlowTypeAuthentication),
				mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
				mock.Anything, mock.Anything).
				Run(func(ctx context.Context, _ string, _ string, _ string, _ string, _ bool, _ string,
					_ map[string]string, _ string, _ string, _ string, _ []SessionData) {
					gotAge, gotGiven = requestedMaxAge(ctx)
				}).
				Return(&FlowStep{ExecutionID: "exec-1", Status: providers.FlowStatusIncomplete},
					(*tidcommon.ServiceError)(nil)).Once()

			h := newFlowExecutionHandler(mockSvc, nil, nil)
			body := `{` + tc.maxAge + `"applicationId":"app-1","flowType":"AUTHENTICATION"}`
			req := httptest.NewRequest(http.MethodPost, "/flow/execute", bytes.NewBufferString(body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			h.HandleFlowExecutionRequest(w, req)

			s.Equal(http.StatusOK, w.Code)
			s.Equal(tc.wantGiven, gotGiven)
			s.Equal(tc.wantAge, gotAge)
		})
	}
}

// A maximum authentication age is accepted only as zero or more seconds on a request that starts a sign-in;
// anything else is refused before the service is called.
func (s *HandlerTestSuite) TestHandleFlowExecutionRequest_RejectsMaxAgeOutsideASignInStart() {
	cases := []struct {
		name string
		body string
	}{
		{"a negative age", `{"applicationId":"app-1","flowType":"AUTHENTICATION","maxAge":-1}`},
		{"a continued sign-in", `{"executionId":"exec-1","flowType":"AUTHENTICATION","maxAge":180}`},
		{"a registration start", `{"applicationId":"app-1","flowType":"REGISTRATION","maxAge":180}`},
		{"no flow type", `{"applicationId":"app-1","maxAge":180}`},
		{"a flow selected by ID as a sign-in", `{"flowId":"admin-1","flowType":"AUTHENTICATION","maxAge":180}`},
	}

	for _, tc := range cases {
		s.Run(tc.name, func() {
			h := newFlowExecutionHandler(NewFlowExecServiceInterfaceMock(s.T()), nil, nil)
			req := httptest.NewRequest(http.MethodPost, "/flow/execute", bytes.NewBufferString(tc.body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			h.HandleFlowExecutionRequest(w, req)

			s.Equal(http.StatusBadRequest, w.Code)
			s.Contains(w.Body.String(), APIErrorMaxAgeNotAllowed.Code)
		})
	}
}

// A user onboarding start carries the project it names on the service context; one that names none carries none.
func (s *HandlerTestSuite) TestHandleFlowExecutionRequest_PutsProjectIDOnTheContext() {
	cases := []struct {
		name    string
		project string
		want    string
	}{
		{"named", `"projectId":"project-1",`, "project-1"},
		{"exactly as long as the column", `"projectId":"` + strings.Repeat("p", projectscope.MaxProjectIDLength) + `",`,
			strings.Repeat("p", projectscope.MaxProjectIDLength)},
		{"multi-byte characters within the column", `"projectId":"` +
			strings.Repeat("é", projectscope.MaxProjectIDLength) + `",`,
			strings.Repeat("é", projectscope.MaxProjectIDLength)},
		{"absent", "", ""},
	}

	for _, tc := range cases {
		s.Run(tc.name, func() {
			mockSvc := NewFlowExecServiceInterfaceMock(s.T())
			var got string
			mockSvc.EXPECT().Execute(mock.Anything, "app-1", "", string(providers.FlowTypeUserOnboarding),
				mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
				mock.Anything, mock.Anything).
				Run(func(ctx context.Context, _ string, _ string, _ string, _ string, _ bool, _ string,
					_ map[string]string, _ string, _ string, _ string, _ []SessionData) {
					got = requestedProjectID(ctx)
				}).
				Return(&FlowStep{ExecutionID: "exec-1", Status: providers.FlowStatusIncomplete},
					(*tidcommon.ServiceError)(nil)).Once()

			h := newFlowExecutionHandler(mockSvc, nil, nil)
			body := `{` + tc.project + `"applicationId":"app-1","flowType":"USER_ONBOARDING"}`
			req := httptest.NewRequest(http.MethodPost, "/flow/execute", bytes.NewBufferString(body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			h.HandleFlowExecutionRequest(w, req)

			s.Equal(http.StatusOK, w.Code)
			s.Equal(tc.want, got)
		})
	}
}

// A flow selected by its ID is started in the project the request names.
func (s *HandlerTestSuite) TestHandleFlowExecutionRequest_PutsProjectIDOnTheContextOfAFlowIDStart() {
	mockSvc := NewFlowExecServiceInterfaceMock(s.T())
	var got string
	mockSvc.EXPECT().ExecuteByID(mock.Anything, "flow-1", "", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything).
		Run(func(ctx context.Context, _ string, _ string, _ bool, _ string, _ map[string]string, _ string,
			_ []SessionData) {
			got = requestedProjectID(ctx)
		}).
		Return(&FlowStep{ExecutionID: "exec-1", Status: providers.FlowStatusIncomplete},
			(*tidcommon.ServiceError)(nil)).Once()

	h := newFlowExecutionHandler(mockSvc, nil, nil)
	body := `{"flowId":"flow-1","projectId":"` + strings.Repeat("p", projectscope.MaxProjectIDLength) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/flow/execute", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.HandleFlowExecutionRequest(w, req)

	s.Equal(http.StatusOK, w.Code)
	s.Equal(strings.Repeat("p", projectscope.MaxProjectIDLength), got)
}

// A project is accepted only to start a user onboarding flow or a flow selected by its ID, and only as long as
// the column that holds it; anything else is refused before the service is called.
func (s *HandlerTestSuite) TestHandleFlowExecutionRequest_RejectsProjectIDOutsideAnOnboardingStart() {
	cases := []struct {
		name string
		body string
	}{
		{"a continued flow", `{"executionId":"exec-1","flowType":"USER_ONBOARDING","projectId":"project-1"}`},
		{"a sign-in start", `{"applicationId":"app-1","flowType":"AUTHENTICATION","projectId":"project-1"}`},
		{"a registration start", `{"applicationId":"app-1","flowType":"REGISTRATION","projectId":"project-1"}`},
		{"a project ID too long", `{"applicationId":"app-1","flowType":"USER_ONBOARDING","projectId":"` +
			strings.Repeat("p", projectscope.MaxProjectIDLength+1) + `"}`},
		{"a multi-byte project ID too long", `{"applicationId":"app-1","flowType":"USER_ONBOARDING","projectId":"` +
			strings.Repeat("é", projectscope.MaxProjectIDLength+1) + `"}`},
	}

	for _, tc := range cases {
		s.Run(tc.name, func() {
			h := newFlowExecutionHandler(NewFlowExecServiceInterfaceMock(s.T()), nil, nil)
			req := httptest.NewRequest(http.MethodPost, "/flow/execute", bytes.NewBufferString(tc.body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			h.HandleFlowExecutionRequest(w, req)

			s.Equal(http.StatusBadRequest, w.Code)
			s.Contains(w.Body.String(), APIErrorProjectIDNotAllowed.Code)
		})
	}
}

func (s *HandlerTestSuite) TestHandleFlowError_InvalidOrganizationUnit_Returns400() {
	w := httptest.NewRecorder()
	handleFlowError(context.Background(), w, &ErrorInvalidOrganizationUnit, nil)
	s.Equal(http.StatusBadRequest, w.Code)
	s.Contains(w.Body.String(), ErrorInvalidOrganizationUnit.Code)
}

// TestHandleFlowExecutionRequest_NilSSOTransport verifies a deployment without an SSO handle transport
// attaches no inbound handle, emits no SSO cookie, and still serves the request.
func (s *HandlerTestSuite) TestHandleFlowExecutionRequest_NilSSOTransport() {
	t := s.T()
	mockSvc := NewFlowExecServiceInterfaceMock(t)
	flowStep := &FlowStep{
		ExecutionID:    "exec-1",
		Status:         providers.FlowStatusComplete,
		SSOHandleOut:   "minted-handle",
		SSOFlowID:      "flow-1",
		SSOClearFlowID: "flow-2",
	}
	gotOK := true
	mockSvc.EXPECT().Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything).
		Run(func(ctx context.Context, _ string, _ string, _ string, _ string, _ bool, _ string,
			_ map[string]string, _ string, _ string, _ string,
			_ []SessionData) {
			_, gotOK = session.InboundFrom(ctx)
		}).
		Return(flowStep, (*tidcommon.ServiceError)(nil))

	h := newFlowExecutionHandler(mockSvc, nil, unreadSessions(s.T()))
	req := httptest.NewRequest(http.MethodPost, "/flow/execute", bytes.NewBufferString(testFlowExecRequestBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.HandleFlowExecutionRequest(w, req)

	s.Equal(http.StatusOK, w.Code)
	s.False(gotOK, "no inbound SSO handle must be attached without a transport")
	s.Empty(w.Result().Cookies(), "no SSO cookie must be emitted without a transport")
}

// TestHandleFlowExecutionRequest_ClearsSSOHandleCookie verifies a terminated session expires the
// per-flow cookie of the step's SSO clear flow ID.
func (s *HandlerTestSuite) TestHandleFlowExecutionRequest_ClearsSSOHandleCookie() {
	t := s.T()
	mockSvc := NewFlowExecServiceInterfaceMock(t)
	flowStep := &FlowStep{
		ExecutionID:    "exec-1",
		Status:         providers.FlowStatusComplete,
		SSOClearFlowID: "flow-1",
	}
	mockSvc.EXPECT().Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything).
		Return(flowStep, (*tidcommon.ServiceError)(nil))

	transport := session.NewHandleTransport(session.TransportConfig{SecureCookies: false})
	h := newFlowExecutionHandler(mockSvc, transport, unreadSessions(s.T()))
	req := httptest.NewRequest(http.MethodPost, "/flow/execute", bytes.NewBufferString(testFlowExecRequestBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.HandleFlowExecutionRequest(w, req)

	s.Equal(http.StatusOK, w.Code)
	cookies := w.Result().Cookies()
	s.Require().Len(cookies, 1, "expected the per-flow SSO handle cookie to be cleared")
	s.Equal(-1, cookies[0].MaxAge)
	s.Equal("", cookies[0].Value)

	// The cleared cookie must carry the same name the transport issues for the flow.
	issued := httptest.NewRecorder()
	transport.Write(&session.Exchange{Response: issued}, "flow-1", "handle", time.Hour)
	s.Equal(issued.Result().Cookies()[0].Name, cookies[0].Name)
}

// The Attestation-Token request header must be read and forwarded to the service layer as the
// attestation token argument.
func (s *HandlerTestSuite) TestHandleFlowExecutionRequest_AttestationTokenHeaderForwarded() {
	t := s.T()
	mockSvc := NewFlowExecServiceInterfaceMock(t)
	mockSvc.EXPECT().Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, "play-integrity-token",
		mock.Anything).
		Return(&FlowStep{ExecutionID: "exec-1", Status: providers.FlowStatusIncomplete},
			(*tidcommon.ServiceError)(nil))

	h := newFlowExecutionHandler(mockSvc,
		session.NewHandleTransport(session.TransportConfig{SecureCookies: false}), nil)
	req := httptest.NewRequest(http.MethodPost, "/flow/execute", bytes.NewBufferString(testFlowExecRequestBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Attestation-Token", "play-integrity-token")
	w := httptest.NewRecorder()

	h.HandleFlowExecutionRequest(w, req)
	s.Equal(http.StatusOK, w.Code)
}

func (s *HandlerTestSuite) TestHandleFlowExecutionRequest_StepWithError() {
	t := s.T()
	mockSvc := NewFlowExecServiceInterfaceMock(t)
	stepErr := &tidcommon.ServiceError{
		Code: "FES-9999",
		Error: tidcommon.I18nMessage{
			Key:          "step.error",
			DefaultValue: "step failed",
		},
	}
	flowStep := &FlowStep{
		ExecutionID: "exec-1",
		Status:      providers.FlowStatusError,
		Error:       stepErr,
	}
	mockSvc.EXPECT().Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything).
		Return(flowStep, (*tidcommon.ServiceError)(nil))

	h := newFlowExecutionHandler(mockSvc,
		session.NewHandleTransport(session.TransportConfig{SecureCookies: false}), nil)
	req := httptest.NewRequest(http.MethodPost, "/flow/execute", bytes.NewBufferString(testFlowExecRequestBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.HandleFlowExecutionRequest(w, req)
	s.Equal(http.StatusOK, w.Code)
}

func (s *HandlerTestSuite) TestHandleFlowError_WithErrorAssertion_IncludesAssertionInBody() {
	w := httptest.NewRecorder()
	svcErr := &tidcommon.ServiceError{
		Code: "FES-1013",
		Type: tidcommon.ClientErrorType,
		Error: tidcommon.I18nMessage{
			Key:          "client.error",
			DefaultValue: "bad request",
		},
	}

	handleFlowError(context.Background(), w, svcErr, &FlowStep{ErrorAssertion: "signed-error-assertion"})

	s.Equal(http.StatusBadRequest, w.Code)

	var body map[string]interface{}
	s.Require().NoError(json.Unmarshal(w.Body.Bytes(), &body))
	s.Equal("FES-1013", body["code"])
	s.Equal("signed-error-assertion", body["errorAssertion"])
	s.NotNil(body["message"])
}

func (s *HandlerTestSuite) TestHandleFlowError_WithDeviceGrantCallbackData_IncludesData() {
	w := httptest.NewRecorder()
	svcErr := &tidcommon.ServiceError{
		Code:  "FES-5000",
		Type:  tidcommon.ServerErrorType,
		Error: tidcommon.I18nMessage{Key: "server.error", DefaultValue: "internal error"},
	}
	flowStep := &FlowStep{
		ErrorAssertion: "signed-error-assertion",
		Data: FlowData{AdditionalData: map[string]string{
			oauth2const.AuthID:      "device-request-1",
			common.DataCallbackType: string(providers.GrantTypeDeviceCode),
		}},
	}

	handleFlowError(context.Background(), w, svcErr, flowStep)

	s.Equal(http.StatusInternalServerError, w.Code)
	var body struct {
		ErrorAssertion string `json:"errorAssertion"`
		Data           struct {
			AdditionalData map[string]string `json:"additionalData"`
		} `json:"data"`
	}
	s.Require().NoError(json.Unmarshal(w.Body.Bytes(), &body))
	s.Equal("signed-error-assertion", body.ErrorAssertion)
	s.Equal("device-request-1", body.Data.AdditionalData[oauth2const.AuthID])
	s.Equal(string(providers.GrantTypeDeviceCode), body.Data.AdditionalData[common.DataCallbackType])
}

func (s *HandlerTestSuite) TestHandleFlowError_WithoutErrorAssertion_OmitsAssertionField() {
	w := httptest.NewRecorder()
	svcErr := &tidcommon.ServiceError{
		Code: "FES-4001",
		Type: tidcommon.ClientErrorType,
		Error: tidcommon.I18nMessage{
			Key:          "client.error",
			DefaultValue: "bad request",
		},
	}

	handleFlowError(context.Background(), w, svcErr, nil)

	s.Equal(http.StatusBadRequest, w.Code)

	var body map[string]interface{}
	s.Require().NoError(json.Unmarshal(w.Body.Bytes(), &body))
	s.Equal("FES-4001", body["code"])
	_, hasAssertion := body["errorAssertion"]
	s.False(hasAssertion)
}

func (s *HandlerTestSuite) TestHandleFlowError_FlowAuthenticationRequired_Returns401() {
	w := httptest.NewRecorder()
	handleFlowError(context.Background(), w, &ErrorFlowAuthenticationRequired, nil)
	s.Equal(http.StatusUnauthorized, w.Code)
}

// The handle of the request body is forwarded to the service, which decides whether the flow type uses it.
func (s *HandlerTestSuite) TestHandleFlowExecutionRequest_HandleForwarded() {
	t := s.T()
	mockSvc := NewFlowExecServiceInterfaceMock(t)
	mockSvc.EXPECT().Execute(mock.Anything, "", "", "SELF", "self-flow", true, "",
		map[string]string{"attribute": "email"}, "", "", "", mock.Anything).
		Return(&FlowStep{ExecutionID: "exec-1", Status: providers.FlowStatusIncomplete},
			(*tidcommon.ServiceError)(nil))

	h := newFlowExecutionHandler(mockSvc, nil, nil)
	req := httptest.NewRequest(http.MethodPost, "/flow/execute", bytes.NewBufferString(
		`{"flowType":"SELF","handle":"self-flow","inputs":{"attribute":"email"},"verbose":true}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.HandleFlowExecutionRequest(w, req)
	s.Equal(http.StatusOK, w.Code)
}
