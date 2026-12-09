// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package flowhandoff

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

type InvitationHandlerTestSuite struct {
	suite.Suite
	service *FlowHandoffServiceInterfaceMock
	handler *invitationHandler
}

func TestInvitationHandlerTestSuite(t *testing.T) {
	suite.Run(t, new(InvitationHandlerTestSuite))
}

func (s *InvitationHandlerTestSuite) SetupTest() {
	s.service = NewFlowHandoffServiceInterfaceMock(s.T())
	s.handler = newInvitationHandler(s.service)
}

// errorBody decodes an error response.
func (s *InvitationHandlerTestSuite) errorBody(w *httptest.ResponseRecorder) map[string]interface{} {
	var body map[string]interface{}
	s.Require().NoError(json.Unmarshal(w.Body.Bytes(), &body))
	return body
}

func (s *InvitationHandlerTestSuite) TestHandleListRequest_PassesTheFilter() {
	expression := `ouId eq "ou-1" and status eq "PENDING" and contact.value sw "Alex@"`
	s.service.EXPECT().List(mock.Anything, ListFilter{OUID: "ou-1", Status: StatusPending, Contact: "alex@",
		ContactPrefix: true, Limit: 5, Offset: 10}).
		Return(&InvitationListResponse{TotalResults: 1, StartIndex: 11, Count: 1,
			Invitations: []InvitationResponse{{ID: "inv-1"}}}, nil).Once()
	w := httptest.NewRecorder()

	s.handler.HandleListRequest(w, httptest.NewRequest(http.MethodGet,
		"/users/invitations?filter="+url.QueryEscape(expression)+"&limit=5&offset=10", nil))

	s.Equal(http.StatusOK, w.Code)
	var resp InvitationListResponse
	s.Require().NoError(json.Unmarshal(w.Body.Bytes(), &resp))
	s.Equal("inv-1", resp.Invitations[0].ID)
}

func (s *InvitationHandlerTestSuite) TestHandleListRequest_MatchesAContactExactly() {
	expression := `contact.value eq "alex@example.com"`
	s.service.EXPECT().List(mock.Anything, ListFilter{Contact: "alex@example.com"}).
		Return(&InvitationListResponse{Invitations: []InvitationResponse{}}, nil).Once()
	w := httptest.NewRecorder()

	s.handler.HandleListRequest(w, httptest.NewRequest(http.MethodGet,
		"/users/invitations?filter="+url.QueryEscape(expression), nil))

	s.Equal(http.StatusOK, w.Code)
}

func (s *InvitationHandlerTestSuite) TestHandleListRequest_RefusesABadFilter() {
	for name, query := range map[string]string{
		"an attribute the list has no filter for": `filter=` + url.QueryEscape(`flowType eq "INVITATION"`),
		"a property":                     `filter=` + url.QueryEscape(`properties.invitedByType eq "agent"`),
		"an operator ouId does not take": `filter=` + url.QueryEscape(`ouId sw "ou"`),
		"terms joined with or":           `filter=` + url.QueryEscape(`status eq "PENDING" or status eq "EXPIRED"`),
		"an attribute twice":             `filter=` + url.QueryEscape(`status eq "PENDING" and status eq "EXPIRED"`),
		"a value that is not text":       `filter=` + url.QueryEscape(`status eq 5`),
		"not an expression":              `filter=status`,
		"a unit of only spaces":          `filter=` + url.QueryEscape(`ouId eq " "`),
		"a status of only spaces":        `filter=` + url.QueryEscape(`status eq " "`),
		"a contact of only spaces":       `filter=` + url.QueryEscape(`contact.value sw " "`),
		"two filter parameters": `filter=` + url.QueryEscape(`status eq "PENDING"`) +
			`&filter=` + url.QueryEscape(`ouId eq "ou-1"`),
	} {
		s.Run(name, func() {
			w := httptest.NewRecorder()

			s.handler.HandleListRequest(w, httptest.NewRequest(http.MethodGet, "/users/invitations?"+query, nil))

			s.Equal(http.StatusBadRequest, w.Code)
			s.Equal(ErrorInvalidFilter.Code, s.errorBody(w)["code"])
		})
	}
}

func (s *InvitationHandlerTestSuite) TestHandleListRequest_RefusesABadPage() {
	cases := []struct {
		name  string
		query string
		code  string
		text  string
	}{
		{"limit not a number", "limit=abc", ErrorInvalidLimit.Code, "between 1 and 100"},
		{"limit zero", "limit=0", ErrorInvalidLimit.Code, "between 1 and 100"},
		{"offset not a number", "offset=x", ErrorInvalidOffset.Code, ""},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			w := httptest.NewRecorder()

			s.handler.HandleListRequest(w, httptest.NewRequest(http.MethodGet, "/users/invitations?"+tc.query, nil))

			s.Equal(http.StatusBadRequest, w.Code)
			body := s.errorBody(w)
			s.Equal(tc.code, body["code"])
			if tc.text != "" {
				description, ok := body["description"].(map[string]interface{})
				s.Require().True(ok)
				s.Contains(description["defaultValue"], tc.text)
			}
		})
	}
}

func (s *InvitationHandlerTestSuite) TestHandlers_MapServiceErrorsToStatus() {
	cases := []struct {
		name   string
		err    *tidcommon.ServiceError
		status int
	}{
		{"not found", &ErrorInvitationNotFound, http.StatusNotFound},
		{"already pending", &ErrorInvitationAlreadyPending, http.StatusConflict},
		{"closed", &ErrorInvitationClosed, http.StatusConflict},
		{"not resendable", &ErrorInvitationNotResendable, http.StatusConflict},
		{"other client error", &ErrorInvalidFilter, http.StatusBadRequest},
		{"server error", &tidcommon.InternalServerError, http.StatusInternalServerError},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.service.EXPECT().Get(mock.Anything, "inv-1").Return(nil, tc.err)
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodGet, "/users/invitations/inv-1", nil)
			r.SetPathValue("id", "inv-1")

			s.handler.HandleGetRequest(w, r)

			s.Equal(tc.status, w.Code)
			s.Equal(tc.err.Code, s.errorBody(w)["code"])
		})
	}
}

func (s *InvitationHandlerTestSuite) TestHandleGetRequest_ReturnsTheInvitation() {
	s.service.EXPECT().Get(mock.Anything, "inv-1").Return(&InvitationResponse{ID: "inv-1"}, nil)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/users/invitations/inv-1", nil)
	r.SetPathValue("id", "inv-1")

	s.handler.HandleGetRequest(w, r)

	s.Equal(http.StatusOK, w.Code)
	s.Contains(w.Body.String(), `"id":"inv-1"`)
}

func (s *InvitationHandlerTestSuite) TestHandleResendRequest() {
	s.service.EXPECT().Resend(mock.Anything, "inv-1").Return(&ResendResponse{
		Invitation: InvitationResponse{ID: "inv-1", ResendCount: 1}, InviteLink: "https://gate/invite"}, nil)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/users/invitations/inv-1/resend", nil)
	r.SetPathValue("id", "inv-1")

	s.handler.HandleResendRequest(w, r)

	s.Equal(http.StatusOK, w.Code)
	var resp ResendResponse
	s.Require().NoError(json.Unmarshal(w.Body.Bytes(), &resp))
	s.Equal(1, resp.Invitation.ResendCount)
	s.Equal("https://gate/invite", resp.InviteLink)
}

func (s *InvitationHandlerTestSuite) TestHandleResendRequest_Refused() {
	s.service.EXPECT().Resend(mock.Anything, "inv-1").Return(nil, &ErrorInvitationNotResendable)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/users/invitations/inv-1/resend", nil)
	r.SetPathValue("id", "inv-1")

	s.handler.HandleResendRequest(w, r)

	s.Equal(http.StatusConflict, w.Code)
}

func (s *InvitationHandlerTestSuite) TestHandleResendRequest_SentRecently() {
	s.service.EXPECT().Resend(mock.Anything, "inv-1").Return(nil, &ErrorInvitationSentRecently)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/users/invitations/inv-1/resend", nil)
	r.SetPathValue("id", "inv-1")

	s.handler.HandleResendRequest(w, r)

	s.Equal(http.StatusTooManyRequests, w.Code)
}

func (s *InvitationHandlerTestSuite) TestHandleRevokeRequest() {
	s.service.EXPECT().Revoke(mock.Anything, "inv-1").Return(&InvitationResponse{ID: "inv-1",
		Status: StatusRevoked}, nil)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/users/invitations/inv-1/revoke", nil)
	r.SetPathValue("id", "inv-1")

	s.handler.HandleRevokeRequest(w, r)

	s.Equal(http.StatusOK, w.Code)
	s.Contains(w.Body.String(), `"status":"REVOKED"`)
}

func (s *InvitationHandlerTestSuite) TestHandleRevokeRequest_Closed() {
	s.service.EXPECT().Revoke(mock.Anything, "inv-1").Return(nil, &ErrorInvitationClosed)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/users/invitations/inv-1/revoke", nil)
	r.SetPathValue("id", "inv-1")

	s.handler.HandleRevokeRequest(w, r)

	s.Equal(http.StatusConflict, w.Code)
}

func (s *InvitationHandlerTestSuite) TestHandleResumeRequest_StartsTheNextPersonsRun() {
	s.service.EXPECT().Resume(mock.Anything, "inv-1", "token").
		Return(&ResumeResponse{ExecutionID: "exec-1", ChallengeToken: "ct-1"}, nil)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/flow/handoffs/inv-1/resume", strings.NewReader(`{"token":"token"}`))
	r.SetPathValue("id", "inv-1")

	s.handler.HandleResumeRequest(w, r)

	s.Equal(http.StatusOK, w.Code)
	s.JSONEq(`{"executionId":"exec-1","challengeToken":"ct-1"}`, w.Body.String())
}

func (s *InvitationHandlerTestSuite) TestHandleResumeRequest_Refused() {
	cases := []struct {
		name    string
		body    string
		service bool
	}{
		{name: "a body that is not JSON", body: "{"},
		{name: "a link that is not usable", body: `{"token":"other"}`, service: true},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			s.SetupTest()
			if tc.service {
				s.service.EXPECT().Resume(mock.Anything, "inv-1", "other").
					Return(nil, &ErrorInvitationNotUsable)
			}
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodPost, "/flow/handoffs/inv-1/resume", strings.NewReader(tc.body))
			r.SetPathValue("id", "inv-1")

			s.handler.HandleResumeRequest(w, r)

			s.Equal(http.StatusBadRequest, w.Code)
			s.Equal(ErrorInvitationNotUsable.Code, s.errorBody(w)["code"])
		})
	}
}
