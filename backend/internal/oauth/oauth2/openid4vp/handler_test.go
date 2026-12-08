// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

const (
	resultRedirectURIBase = "https://verifier.example/result"
)

type OpenID4VPHandlerTestSuite struct {
	suite.Suite
}

func TestOpenID4VPHandlerTestSuite(t *testing.T) {
	suite.Run(t, new(OpenID4VPHandlerTestSuite))
}

func (suite *OpenID4VPHandlerTestSuite) TestHandleRequestObject() {
	t := suite.T()
	b := newPIDBuilder(t)
	svc, _ := newTestService(t, b)
	h := newOpenID4VPHandler(svc)

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)

	suite.Run("success", func() {
		req := httptest.NewRequest(http.MethodGet, "/openid4vp/request?state="+url.QueryEscape(init.State), nil)
		rec := httptest.NewRecorder()
		h.HandleRequestObject(rec, req)

		suite.Equal(http.StatusOK, rec.Code)
		suite.Equal(requestObjectContentType, rec.Header().Get("Content-Type"))
		suite.Equal("no-store", rec.Header().Get("Cache-Control"))
		suite.Len(strings.Split(rec.Body.String(), "."), 3)
	})

	suite.Run("missing state", func() {
		req := httptest.NewRequest(http.MethodGet, "/openid4vp/request", nil)
		rec := httptest.NewRecorder()
		h.HandleRequestObject(rec, req)
		suite.Equal(http.StatusBadRequest, rec.Code)
		suite.Equal(ErrorInvalidRequest.Code, decodeErrorCode(suite.T(), rec))
	})

	suite.Run("unknown state", func() {
		req := httptest.NewRequest(http.MethodGet, "/openid4vp/request?state=nope", nil)
		rec := httptest.NewRecorder()
		h.HandleRequestObject(rec, req)
		suite.Equal(http.StatusNotFound, rec.Code)
		suite.Equal(ErrorUnknownState.Code, decodeErrorCode(suite.T(), rec))
	})
}

func (suite *OpenID4VPHandlerTestSuite) TestHandleResponse() {
	t := suite.T()
	b := newPIDBuilder(t)
	svc, store := newTestService(t, b)
	svc.cfg.ResultRedirectURI = resultRedirectURIBase
	h := newOpenID4VPHandler(svc)

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)
	store[init.State].Status = StatusStarted
	rs := store[init.State]

	presentation := b.build(rs.Nonce, map[string]interface{}{
		"given_name": "Erika", "family_name": "Mustermann", "birthdate": "1984-01-26",
	})
	body, err := json.Marshal(map[string]interface{}{
		"state":    init.State,
		"vp_token": map[string]interface{}{credentialID: []string{presentation}},
	})
	suite.Require().NoError(err)
	jweToken := fabricateResponseJWE(t, &rs.EphemeralKey.PublicKey, body)

	suite.Run("success returns redirect_uri", func() {
		form := url.Values{"state": {init.State}, "response": {jweToken}}
		rec := postForm(h, form)
		suite.Equal(http.StatusOK, rec.Code)

		var resp map[string]string
		suite.Require().NoError(json.Unmarshal(rec.Body.Bytes(), &resp))
		suite.Contains(resp["redirect_uri"], "state=")
	})

	suite.Run("missing fields", func() {
		rec := postForm(h, url.Values{"state": {init.State}})
		suite.Equal(http.StatusBadRequest, rec.Code)
		suite.Equal(ErrorInvalidRequest.Code, decodeErrorCode(suite.T(), rec))
	})
}

func (suite *OpenID4VPHandlerTestSuite) TestHandleResponseDirectPost() {
	t := suite.T()
	b := newPIDBuilder(t)
	svc, store, defs := newTestServiceWithDefs(t, b)
	cfg := testVerifierConfig("given_name")
	cfg.ResponseMode = providers.ResponseModeDirectPost
	defs[testDefinitionID] = cfg
	h := newOpenID4VPHandler(svc)

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)
	store[init.State].Status = StatusStarted
	vpToken, err := json.Marshal(map[string]interface{}{
		credentialID: []string{b.build(store[init.State].Nonce, map[string]interface{}{"given_name": "Erika"})},
	})
	suite.Require().NoError(err)

	rec := postForm(h, url.Values{"state": {init.State}, "vp_token": {string(vpToken)}})
	suite.Equal(http.StatusOK, rec.Code)
	suite.Equal(StatusCompleted, store[init.State].Status)
}

func (suite *OpenID4VPHandlerTestSuite) TestHandleResponseVerificationFailure() {
	t := suite.T()
	b := newPIDBuilder(t)
	svc, store := newTestService(t, b)
	h := newOpenID4VPHandler(svc)

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)
	store[init.State].Status = StatusStarted
	rs := store[init.State]

	// Presentation bound to the wrong nonce -> verification fails.
	presentation := b.build("wrong-nonce", map[string]interface{}{"given_name": "Erika", "family_name": "M"})
	body, err := json.Marshal(map[string]interface{}{
		"state":    init.State,
		"vp_token": map[string]interface{}{credentialID: []string{presentation}},
	})
	suite.Require().NoError(err)
	jweToken := fabricateResponseJWE(t, &rs.EphemeralKey.PublicKey, body)

	rec := postForm(h, url.Values{"state": {init.State}, "response": {jweToken}})
	suite.Equal(http.StatusBadRequest, rec.Code)
	suite.Equal(ErrorVerificationFailed.Code, decodeErrorCode(suite.T(), rec))
}

func (suite *OpenID4VPHandlerTestSuite) TestHandleRequestObjectWriteError() {
	t := suite.T()
	b := newPIDBuilder(t)
	svc, _ := newTestService(t, b)
	h := newOpenID4VPHandler(svc)

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)

	req := httptest.NewRequest(http.MethodGet, "/openid4vp/request?state="+url.QueryEscape(init.State), nil)
	rec := &failingResponseWriter{header: http.Header{}}
	h.HandleRequestObject(rec, req)

	suite.Equal(http.StatusOK, rec.status)
	suite.True(rec.writeCalled)
}

func (suite *OpenID4VPHandlerTestSuite) TestHandleResponseParseFormError() {
	t := suite.T()
	b := newPIDBuilder(t)
	svc, _ := newTestService(t, b)
	h := newOpenID4VPHandler(svc)

	req := httptest.NewRequest(http.MethodPost, "/openid4vp/response", strings.NewReader("%zz"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.HandleResponse(rec, req)

	suite.Equal(http.StatusBadRequest, rec.Code)
	suite.Equal(ErrorInvalidRequest.Code, decodeErrorCode(suite.T(), rec))
}

// failingResponseWriter records the written status code and fails every Write.
type failingResponseWriter struct {
	header      http.Header
	status      int
	writeCalled bool
}

func (w *failingResponseWriter) Header() http.Header { return w.header }

func (w *failingResponseWriter) Write([]byte) (int, error) {
	w.writeCalled = true
	return 0, errors.New("write failed")
}

func (w *failingResponseWriter) WriteHeader(code int) { w.status = code }

func (suite *OpenID4VPHandlerTestSuite) TestHandleResponseCode() {
	post := func(h *openID4VPHandler, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/openid4vp/response-code", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.HandleResponseCode(rec, req)
		return rec
	}
	validBody := `{"state":"s1","response_code":"rc","binding":"bd"}`

	suite.Run("same device completes", func() {
		walletSvc := newWalletInterfaceMock(suite.T())
		walletSvc.EXPECT().ExchangeResponseCode(mock.Anything, "s1", "rc", "bd").
			Return(&ResponseCodeExchange{Completed: true}, nil)
		rec := post(newOpenID4VPHandler(walletSvc), validBody)
		suite.Equal(http.StatusOK, rec.Code)
		suite.Equal("no-store", rec.Header().Get("Cache-Control"))
		suite.JSONEq(`{"completed":true}`, rec.Body.String())
	})

	suite.Run("cross device returns user code", func() {
		walletSvc := newWalletInterfaceMock(suite.T())
		walletSvc.EXPECT().ExchangeResponseCode(mock.Anything, "s1", "rc", "").
			Return(&ResponseCodeExchange{UserCode: "123456", ExpiresIn: 120}, nil)
		rec := post(newOpenID4VPHandler(walletSvc), `{"state":"s1","response_code":"rc"}`)
		suite.Equal(http.StatusOK, rec.Code)
		suite.JSONEq(`{"user_code":"123456","expires_in":120}`, rec.Body.String())
	})

	suite.Run("service error", func() {
		walletSvc := newWalletInterfaceMock(suite.T())
		walletSvc.EXPECT().ExchangeResponseCode(mock.Anything, "s1", "rc", "bd").
			Return(nil, &ErrorInvalidResponseCode)
		rec := post(newOpenID4VPHandler(walletSvc), validBody)
		suite.Equal(http.StatusBadRequest, rec.Code)
		suite.Equal(ErrorInvalidResponseCode.Code, decodeErrorCode(suite.T(), rec))
	})

	for name, body := range map[string]string{
		"malformed json":        `{`,
		"missing state":         `{"response_code":"rc"}`,
		"missing response code": `{"state":"s1"}`,
	} {
		suite.Run(name, func() {
			rec := post(newOpenID4VPHandler(newWalletInterfaceMock(suite.T())), body)
			suite.Equal(http.StatusBadRequest, rec.Code)
			suite.Equal(ErrorInvalidRequest.Code, decodeErrorCode(suite.T(), rec))
		})
	}
}

func postForm(h *openID4VPHandler, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/openid4vp/response", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.HandleResponse(rec, req)
	return rec
}

func (suite *OpenID4VPHandlerTestSuite) TestHandleRequestObjectPost() {
	t := suite.T()
	b := newPIDBuilder(t)
	svc, _ := newTestService(t, b)
	h := newOpenID4VPHandler(svc)

	init, svcErr := svc.Initiate(context.Background(), testDefinitionID, false)
	suite.Require().Nil(svcErr)
	target := "/openid4vp/request?state=" + url.QueryEscape(init.State)

	suite.Run("success echoes wallet_nonce", func() {
		form := url.Values{
			"wallet_metadata": {`{"vp_formats_supported":{"dc+sd-jwt":{}}}`},
			"wallet_nonce":    {"qPmxiNFCR3QTm19POc8u"},
		}
		rec := postRequestObject(h, target, form.Encode())

		suite.Require().Equal(http.StatusOK, rec.Code)
		suite.Equal(requestObjectContentType, rec.Header().Get("Content-Type"))
		suite.Equal("no-store", rec.Header().Get("Cache-Control"))
		parts := strings.Split(rec.Body.String(), ".")
		suite.Require().Len(parts, 3)
		payload, err := base64.RawURLEncoding.DecodeString(parts[1])
		suite.Require().NoError(err)
		var claims map[string]interface{}
		suite.Require().NoError(json.Unmarshal(payload, &claims))
		suite.Equal("qPmxiNFCR3QTm19POc8u", claims["wallet_nonce"])
		suite.Equal(init.State, claims["state"])
	})

	suite.Run("success without body", func() {
		rec := httptest.NewRecorder()
		h.HandleRequestObjectPost(rec, httptest.NewRequest(http.MethodPost, target, nil))
		suite.Equal(http.StatusOK, rec.Code)
	})

	suite.Run("state in body is ignored", func() {
		rec := postRequestObject(h, "/openid4vp/request", url.Values{"state": {init.State}}.Encode())
		suite.Equal(http.StatusBadRequest, rec.Code)
		suite.Equal(ErrorInvalidRequest.Code, decodeErrorCode(suite.T(), rec))
	})

	suite.Run("malformed wallet_metadata", func() {
		rec := postRequestObject(h, target, url.Values{"wallet_metadata": {"not-json"}}.Encode())
		suite.Equal(http.StatusBadRequest, rec.Code)
		suite.Equal(ErrorInvalidRequest.Code, decodeErrorCode(suite.T(), rec))
	})

	suite.Run("malformed form", func() {
		rec := postRequestObject(h, target, "%zz")
		suite.Equal(http.StatusBadRequest, rec.Code)
		suite.Equal(ErrorInvalidRequest.Code, decodeErrorCode(suite.T(), rec))
	})

	suite.Run("unknown state", func() {
		rec := postRequestObject(h, "/openid4vp/request?state=nope", "")
		suite.Equal(http.StatusNotFound, rec.Code)
		suite.Equal(ErrorUnknownState.Code, decodeErrorCode(suite.T(), rec))
	})
}

func (suite *OpenID4VPHandlerTestSuite) TestRegisterRoutesHonoursRequestURIMethod() {
	t := suite.T()
	b := newPIDBuilder(t)
	svc, _ := newTestService(t, b)
	init, svcErr := svc.Initiate(context.Background(), testDefinitionID, false)
	suite.Require().Nil(svcErr)
	target := "/openid4vp/request?state=" + url.QueryEscape(init.State)

	cases := []struct {
		method         string
		wantGetStatus  int
		wantPostStatus int
	}{
		{RequestURIMethodGet, http.StatusOK, http.StatusMethodNotAllowed},
		{RequestURIMethodPost, http.StatusMethodNotAllowed, http.StatusOK},
	}
	for _, tc := range cases {
		suite.Run(tc.method, func() {
			mux := http.NewServeMux()
			registerRoutes(mux, newOpenID4VPHandler(svc), tc.method)

			getRec := httptest.NewRecorder()
			mux.ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, target, nil))
			suite.Equal(tc.wantGetStatus, getRec.Code)

			postReq := httptest.NewRequest(http.MethodPost, target, nil)
			postReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			postRec := httptest.NewRecorder()
			mux.ServeHTTP(postRec, postReq)
			suite.Equal(tc.wantPostStatus, postRec.Code)
		})
	}
}

func postRequestObject(h *openID4VPHandler, target, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.HandleRequestObjectPost(rec, req)
	return rec
}

func decodeErrorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var resp struct {
		Code string `json:"code"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	return resp.Code
}

func (suite *OpenID4VPHandlerTestSuite) TestHandleResponseMissingState() {
	b := newPIDBuilder(suite.T())
	svc, _ := newTestService(suite.T(), b)
	h := newOpenID4VPHandler(svc)

	rec := postForm(h, url.Values{"response": {"jwe"}})
	suite.Equal(http.StatusBadRequest, rec.Code)
	suite.Equal(ErrorInvalidRequest.Code, decodeErrorCode(suite.T(), rec))
}

func (suite *OpenID4VPHandlerTestSuite) TestHandleResponseWalletError() {
	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T(), b)
	h := newOpenID4VPHandler(svc)

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)

	suite.Run("recorded", func() {
		rec := postForm(h, url.Values{
			"state": {init.State}, "error": {"access_denied"}, "error_description": {"User declined"},
		})
		suite.Equal(http.StatusOK, rec.Code)
		suite.JSONEq(`{}`, rec.Body.String())
		suite.Equal(StatusFailed, store[init.State].Status)
		suite.Contains(store[init.State].FailureReason, "access_denied: User declined")
	})

	suite.Run("unknown state", func() {
		rec := postForm(h, url.Values{"state": {"nope"}, "error": {"access_denied"}})
		suite.Equal(http.StatusNotFound, rec.Code)
		suite.Equal(ErrorUnknownState.Code, decodeErrorCode(suite.T(), rec))
	})
}
