// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package selftotp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	authncommon "github.com/thunder-id/thunderid/internal/authn/common"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/error/apierror"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/user"
)

type SelfTOTPHandlerTestSuite struct {
	suite.Suite
	service *selfTOTPServiceInterfaceMock
	handler *selfTOTPHandler
}

func TestSelfTOTPHandlerTestSuite(t *testing.T) {
	suite.Run(t, new(SelfTOTPHandlerTestSuite))
}

func (s *SelfTOTPHandlerTestSuite) SetupTest() {
	s.service = newSelfTOTPServiceInterfaceMock(s.T())
	s.handler = newSelfTOTPHandler(s.service)
}

// selfTOTPRequest builds a request carrying a token for the given subject, delegated when an act claim is given.
func selfTOTPRequest(method, path, subject string, attributes map[string]any) *http.Request {
	return selfTOTPRequestWithBody(method, path, subject, attributes, "")
}

// selfTOTPRequestWithBody builds a request as selfTOTPRequest does, with a body.
func selfTOTPRequestWithBody(method, path, subject string, attributes map[string]any, body string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	return req.WithContext(security.WithSecurityContextTest(context.Background(),
		security.NewSecurityContextForTest(subject, "", "token", nil, attributes)))
}

// errorCode decodes the error code of an error response.
func (s *SelfTOTPHandlerTestSuite) errorCode(rr *httptest.ResponseRecorder) string {
	var errResp apierror.ErrorResponse
	s.Require().NoError(json.NewDecoder(rr.Body).Decode(&errResp))
	return errResp.Code
}

func (s *SelfTOTPHandlerTestSuite) TestRefusesTokensThatCannotChangeTheUsersCredentials() {
	routes := []struct {
		name   string
		method string
		path   string
		serve  func(http.ResponseWriter, *http.Request)
	}{
		{name: "get", method: http.MethodGet, path: "/users/me/totp", serve: s.handler.HandleGetRequest},
		{name: "register start", method: http.MethodPost, path: "/users/me/totp/register/start",
			serve: s.handler.HandleRegisterStartRequest},
		{name: "register finish", method: http.MethodPost, path: "/users/me/totp/register/finish",
			serve: s.handler.HandleRegisterFinishRequest},
		{name: "delete", method: http.MethodDelete, path: "/users/me/totp", serve: s.handler.HandleDeleteRequest},
	}
	tokens := []struct {
		name       string
		subject    string
		attributes map[string]any
		wantStatus int
		wantErr    string
	}{
		{name: "no subject", wantStatus: http.StatusUnauthorized, wantErr: user.ErrorAuthenticationFailed.Code},
		{
			name: "delegated", subject: testUserID,
			attributes: map[string]any{"act": map[string]any{"sub": "agent-1"}},
			wantStatus: http.StatusForbidden, wantErr: user.ErrorDelegatedTokenNotAllowed.Code,
		},
	}
	for _, route := range routes {
		for _, token := range tokens {
			s.Run(route.name+" with "+token.name, func() {
				rr := httptest.NewRecorder()

				route.serve(rr, selfTOTPRequest(route.method, route.path, token.subject, token.attributes))

				s.Equal(token.wantStatus, rr.Code)
				s.Equal(token.wantErr, s.errorCode(rr))
			})
		}
	}
}

func (s *SelfTOTPHandlerTestSuite) TestHandleGetRequest() {
	s.service.On("GetEnrollment", mock.Anything, testUserID).Return(
		&TOTPEnrollmentResponse{Enrolled: true, EnrolledAt: "2026-11-20T08:15:00Z"},
		(*tidcommon.ServiceError)(nil)).Once()
	rr := httptest.NewRecorder()

	s.handler.HandleGetRequest(rr, selfTOTPRequest(http.MethodGet, "/users/me/totp", testUserID, nil))

	s.Equal(http.StatusOK, rr.Code)
	s.JSONEq(`{"enrolled":true,"enrolledAt":"2026-11-20T08:15:00Z"}`, rr.Body.String())
}

func (s *SelfTOTPHandlerTestSuite) TestHandleGetRequest_NotEnrolled() {
	s.service.On("GetEnrollment", mock.Anything, testUserID).Return(
		&TOTPEnrollmentResponse{}, (*tidcommon.ServiceError)(nil)).Once()
	rr := httptest.NewRecorder()

	s.handler.HandleGetRequest(rr, selfTOTPRequest(http.MethodGet, "/users/me/totp", testUserID, nil))

	s.Equal(http.StatusOK, rr.Code)
	s.JSONEq(`{"enrolled":false}`, rr.Body.String())
}

func (s *SelfTOTPHandlerTestSuite) TestHandleRegisterStartRequest() {
	s.service.On("StartEnrollment", mock.Anything, testUserID).Return(&TOTPEnrollmentStartResponse{
		OTPAuthURI: "otpauth://totp/Acme:alice?secret=KEY", ManualEntryKey: "KEY", SessionToken: "session-1",
		ExpiresIn: 300,
	}, (*tidcommon.ServiceError)(nil)).Once()
	rr := httptest.NewRecorder()

	s.handler.HandleRegisterStartRequest(rr,
		selfTOTPRequest(http.MethodPost, "/users/me/totp/register/start", testUserID, nil))

	s.Equal(http.StatusOK, rr.Code)
	s.JSONEq(`{"otpauthUri":"otpauth://totp/Acme:alice?secret=KEY","manualEntryKey":"KEY",`+
		`"sessionToken":"session-1","expiresIn":300}`, rr.Body.String())
}

func (s *SelfTOTPHandlerTestSuite) TestHandleRegisterStartRequest_Refused() {
	tests := []struct {
		name       string
		svcErr     *tidcommon.ServiceError
		wantStatus int
	}{
		{name: "already enrolled", svcErr: &user.ErrorTOTPAlreadyEnrolled, wantStatus: http.StatusConflict},
		{name: "suspended", svcErr: &authncommon.ErrorAccountSuspended, wantStatus: http.StatusForbidden},
		{name: "expired", svcErr: &authncommon.ErrorAccountExpired, wantStatus: http.StatusForbidden},
		{name: "declarative user", svcErr: &user.ErrorCannotModifyDeclarativeResource,
			wantStatus: http.StatusBadRequest},
		{name: "server error", svcErr: &tidcommon.InternalServerError,
			wantStatus: http.StatusInternalServerError},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.service.On("StartEnrollment", mock.Anything, testUserID).
				Return((*TOTPEnrollmentStartResponse)(nil), tc.svcErr).Once()
			rr := httptest.NewRecorder()

			s.handler.HandleRegisterStartRequest(rr,
				selfTOTPRequest(http.MethodPost, "/users/me/totp/register/start", testUserID, nil))

			s.Equal(tc.wantStatus, rr.Code)
			s.Equal(tc.svcErr.Code, s.errorCode(rr))
		})
	}
}

// A sign-in that is too old gets the challenge that tells the client to sign the user in again.
func (s *SelfTOTPHandlerTestSuite) TestHandleRegisterStartRequest_SignInTooOld() {
	s.service.On("StartEnrollment", mock.Anything, testUserID).
		Return((*TOTPEnrollmentStartResponse)(nil),
			apierror.ErrRecentAuthenticationRequired.WithParams(map[string]string{apierror.ErrorParamMaxAge: "180"})).
		Once()
	rr := httptest.NewRecorder()

	s.handler.HandleRegisterStartRequest(rr,
		selfTOTPRequest(http.MethodPost, "/users/me/totp/register/start", testUserID, nil))

	s.Equal(http.StatusUnauthorized, rr.Code)
	s.Contains(rr.Header().Get(serverconst.WWWAuthenticateHeaderName), "insufficient_user_authentication")
	s.Equal(apierror.ErrRecentAuthenticationRequired.Code, s.errorCode(rr))
}

const selfTOTPFinishPath = "/users/me/totp/register/finish"

func (s *SelfTOTPHandlerTestSuite) TestHandleRegisterFinishRequest() {
	s.service.On("FinishEnrollment", mock.Anything, testUserID,
		TOTPEnrollmentFinishRequest{SessionToken: "session-1", Code: "492039"}).
		Return(&TOTPEnrollmentResponse{Enrolled: true, EnrolledAt: "2026-11-26T10:42:07Z"},
			(*tidcommon.ServiceError)(nil)).Once()
	rr := httptest.NewRecorder()

	s.handler.HandleRegisterFinishRequest(rr, selfTOTPRequestWithBody(http.MethodPost, selfTOTPFinishPath,
		testUserID, nil, `{"sessionToken":"session-1","code":"492039"}`))

	s.Equal(http.StatusCreated, rr.Code)
	s.JSONEq(`{"enrolled":true,"enrolledAt":"2026-11-26T10:42:07Z"}`, rr.Body.String())
}

func (s *SelfTOTPHandlerTestSuite) TestHandleRegisterFinishRequest_MalformedBody() {
	rr := httptest.NewRecorder()

	s.handler.HandleRegisterFinishRequest(rr, selfTOTPRequestWithBody(http.MethodPost, selfTOTPFinishPath,
		testUserID, nil, `{"sessionToken":`))

	s.Equal(http.StatusBadRequest, rr.Code)
	s.Equal(user.ErrorInvalidRequestFormat.Code, s.errorCode(rr))
}

func (s *SelfTOTPHandlerTestSuite) TestHandleRegisterFinishRequest_Refused() {
	tests := []struct {
		name       string
		svcErr     *tidcommon.ServiceError
		wantStatus int
	}{
		{name: "wrong code", svcErr: &user.ErrorInvalidTOTPCode, wantStatus: http.StatusBadRequest},
		{name: "setup ended", svcErr: &user.ErrorInvalidTOTPEnrollmentSession, wantStatus: http.StatusBadRequest},
		{name: "app set up meanwhile", svcErr: &user.ErrorTOTPAlreadyEnrolled, wantStatus: http.StatusConflict},
		{name: "incomplete request", svcErr: &user.ErrorInvalidRequestFormat, wantStatus: http.StatusBadRequest},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.service.On("FinishEnrollment", mock.Anything, testUserID, mock.Anything).
				Return((*TOTPEnrollmentResponse)(nil), tc.svcErr).Once()
			rr := httptest.NewRecorder()

			s.handler.HandleRegisterFinishRequest(rr, selfTOTPRequestWithBody(http.MethodPost, selfTOTPFinishPath,
				testUserID, nil, `{"sessionToken":"session-1","code":"000000"}`))

			s.Equal(tc.wantStatus, rr.Code)
			s.Equal(tc.svcErr.Code, s.errorCode(rr))
		})
	}
}

func (s *SelfTOTPHandlerTestSuite) TestHandleDeleteRequest() {
	s.service.On("RemoveEnrollment", mock.Anything, testUserID).Return((*tidcommon.ServiceError)(nil)).Once()
	rr := httptest.NewRecorder()

	s.handler.HandleDeleteRequest(rr, selfTOTPRequest(http.MethodDelete, "/users/me/totp", testUserID, nil))

	s.Equal(http.StatusNoContent, rr.Code)
	s.Empty(rr.Body.String())
}

func (s *SelfTOTPHandlerTestSuite) TestHandleDeleteRequest_Refused() {
	tests := []struct {
		name       string
		svcErr     *tidcommon.ServiceError
		wantStatus int
	}{
		{name: "declarative user", svcErr: &user.ErrorCannotModifyDeclarativeResource,
			wantStatus: http.StatusBadRequest},
		{name: "server error", svcErr: &tidcommon.InternalServerError, wantStatus: http.StatusInternalServerError},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.service.On("RemoveEnrollment", mock.Anything, testUserID).Return(tc.svcErr).Once()
			rr := httptest.NewRecorder()

			s.handler.HandleDeleteRequest(rr,
				selfTOTPRequest(http.MethodDelete, "/users/me/totp", testUserID, nil))

			s.Equal(tc.wantStatus, rr.Code)
			s.Equal(tc.svcErr.Code, s.errorCode(rr))
		})
	}
}

// A sign-in that is too old gets the challenge that tells the client to sign the user in again.
func (s *SelfTOTPHandlerTestSuite) TestHandleDeleteRequest_SignInTooOld() {
	challenge := apierror.ErrRecentAuthenticationRequired.WithParams(
		map[string]string{apierror.ErrorParamMaxAge: "180"})
	s.service.On("RemoveEnrollment", mock.Anything, testUserID).Return(challenge).Once()
	rr := httptest.NewRecorder()

	s.handler.HandleDeleteRequest(rr, selfTOTPRequest(http.MethodDelete, "/users/me/totp", testUserID, nil))

	s.Equal(http.StatusUnauthorized, rr.Code)
	s.Contains(rr.Header().Get(serverconst.WWWAuthenticateHeaderName), "insufficient_user_authentication")
}

// Each error the routes can return gets the status the API spec documents.
func (s *SelfTOTPHandlerTestSuite) TestErrorStatuses() {
	tests := []struct {
		name       string
		svcErr     *tidcommon.ServiceError
		wantStatus int
	}{
		{name: "user not found", svcErr: &user.ErrorUserNotFound, wantStatus: http.StatusNotFound},
		{name: "already enrolled", svcErr: &user.ErrorTOTPAlreadyEnrolled, wantStatus: http.StatusConflict},
		{name: "no user in the token", svcErr: &user.ErrorAuthenticationFailed, wantStatus: http.StatusUnauthorized},
		{name: "caller may not change the user", svcErr: &tidcommon.ErrorUnauthorized,
			wantStatus: http.StatusForbidden},
		{name: "shared user", svcErr: &user.ErrorSharedUserReadOnly, wantStatus: http.StatusForbidden},
		{name: "delegated token", svcErr: &user.ErrorDelegatedTokenNotAllowed, wantStatus: http.StatusForbidden},
		{name: "suspended", svcErr: &authncommon.ErrorAccountSuspended, wantStatus: http.StatusForbidden},
		{name: "expired", svcErr: &authncommon.ErrorAccountExpired, wantStatus: http.StatusForbidden},
		{name: "wrong code", svcErr: &user.ErrorInvalidTOTPCode, wantStatus: http.StatusBadRequest},
		{name: "managed user", svcErr: &user.ErrorManagedUser, wantStatus: http.StatusBadRequest},
		{name: "server error", svcErr: &tidcommon.InternalServerError, wantStatus: http.StatusInternalServerError},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			rr := httptest.NewRecorder()

			handleError(context.Background(), rr, tc.svcErr)

			s.Equal(tc.wantStatus, rr.Code)
			s.Equal(tc.svcErr.Code, s.errorCode(rr))
		})
	}
}
