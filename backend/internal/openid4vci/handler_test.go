// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vci

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/vc/statuslist"

	"github.com/thunder-id/thunderid/internal/oauth/oauth2/dpop"
	"github.com/thunder-id/thunderid/tests/mocks/oauth/oauth2/dpopmock"
)

type OpenID4VCIHandlerTestSuite struct {
	suite.Suite
}

func TestOpenID4VCIHandlerTestSuite(t *testing.T) {
	suite.Run(t, new(OpenID4VCIHandlerTestSuite))
}

// errReader is an io.Reader that always fails, to exercise request-body read errors.
type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("read failed") }

func makeToken(t *testing.T, payload map[string]any) string {
	t.Helper()
	b, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return "e30." + base64.RawURLEncoding.EncodeToString(b) + ".sig"
}

func (s *OpenID4VCIHandlerTestSuite) TestNewOpenID4VCIHandler() {
	svc := NewOpenID4VCIServiceInterfaceMock(s.T())
	h := newOpenID4VCIHandler(svc, nil, "https://i/credential", time.Minute)
	s.Equal(svc, h.service)
	s.Equal("https://i/credential", h.credentialEndpoint)
}

func (s *OpenID4VCIHandlerTestSuite) TestBearerToken() {
	cases := []struct {
		header string
		want   string
	}{
		{"Bearer abc", "abc"},
		{"bearer abc", "abc"},
		{"DPoP xyz", "xyz"},
		{"Basic zzz", ""},
		{"", ""},
	}
	for _, c := range cases {
		req := httptest.NewRequest(http.MethodPost, "/openid4vci/credential", nil)
		if c.header != "" {
			req.Header.Set("Authorization", c.header)
		}
		s.Equal(c.want, bearerToken(req))
	}
}

func (s *OpenID4VCIHandlerTestSuite) TestHandleMetadata() {
	svc := NewOpenID4VCIServiceInterfaceMock(s.T())
	svc.EXPECT().GetMetadata(mock.Anything).Return(map[string]interface{}{"credential_issuer": "https://i"})
	h := newOpenID4VCIHandler(svc, nil, "", time.Minute)

	rr := httptest.NewRecorder()
	h.HandleMetadata(rr, httptest.NewRequest(http.MethodGet, metadataPath, nil))
	s.Equal(http.StatusOK, rr.Code)
	s.Contains(rr.Body.String(), "credential_issuer")
}

func (s *OpenID4VCIHandlerTestSuite) TestHandleMetadataSigned() {
	req := func() *http.Request {
		r := httptest.NewRequest(http.MethodGet, metadataPath, nil)
		r.Header.Set("Accept", "application/jwt")
		return r
	}

	s.Run("Signed", func() {
		svc := NewOpenID4VCIServiceInterfaceMock(s.T())
		svc.EXPECT().SignedMetadata(mock.Anything).Return("a.b.c", nil)
		h := newOpenID4VCIHandler(svc, nil, "", time.Minute)
		rr := httptest.NewRecorder()
		h.HandleMetadata(rr, req())
		s.Equal(http.StatusOK, rr.Code)
		s.Equal("application/jwt", rr.Header().Get("Content-Type"))
		s.Equal("a.b.c", rr.Body.String())
	})

	s.Run("SigningFails", func() {
		svc := NewOpenID4VCIServiceInterfaceMock(s.T())
		svc.EXPECT().SignedMetadata(mock.Anything).Return("", errors.New("no key"))
		h := newOpenID4VCIHandler(svc, nil, "", time.Minute)
		rr := httptest.NewRecorder()
		h.HandleMetadata(rr, req())
		s.Equal(http.StatusInternalServerError, rr.Code)
	})
}

func (s *OpenID4VCIHandlerTestSuite) TestHandleOffer() {
	s.Run("MissingConfig", func() {
		svc := NewOpenID4VCIServiceInterfaceMock(s.T())
		h := newOpenID4VCIHandler(svc, nil, "", time.Minute)
		rr := httptest.NewRecorder()
		h.HandleOffer(rr, httptest.NewRequest(http.MethodGet, offerPath, nil))
		s.Equal(http.StatusBadRequest, rr.Code)
	})

	s.Run("Success", func() {
		svc := NewOpenID4VCIServiceInterfaceMock(s.T())
		svc.EXPECT().GenerateCredentialOffer(mock.Anything, "eudi-pid").
			Return(map[string]interface{}{"credential_issuer": "https://i"}, "openid-credential-offer://x", nil)
		h := newOpenID4VCIHandler(svc, nil, "", time.Minute)
		rr := httptest.NewRecorder()
		h.HandleOffer(rr, httptest.NewRequest(http.MethodGet, offerPath+"?credential_configuration_id=eudi-pid", nil))
		s.Equal(http.StatusOK, rr.Code)
		s.Contains(rr.Body.String(), "credential_offer_uri")
	})

	s.Run("ServiceError", func() {
		svc := NewOpenID4VCIServiceInterfaceMock(s.T())
		svc.EXPECT().GenerateCredentialOffer(mock.Anything, "x").
			Return(nil, "", ErrUnsupportedCredential)
		h := newOpenID4VCIHandler(svc, nil, "", time.Minute)
		rr := httptest.NewRecorder()
		h.HandleOffer(rr, httptest.NewRequest(http.MethodGet, offerPath+"?credential_configuration_id=x", nil))
		s.Equal(http.StatusBadRequest, rr.Code)
	})
}

func (s *OpenID4VCIHandlerTestSuite) TestHandleCredentialOffer() {
	s.Run("MissingID", func() {
		svc := NewOpenID4VCIServiceInterfaceMock(s.T())
		h := newOpenID4VCIHandler(svc, nil, "", time.Minute)
		rr := httptest.NewRecorder()
		h.HandleCredentialOffer(rr, httptest.NewRequest(http.MethodGet, credentialOfferPath+"/", nil))
		s.Equal(http.StatusBadRequest, rr.Code)
	})

	s.Run("Success", func() {
		svc := NewOpenID4VCIServiceInterfaceMock(s.T())
		svc.EXPECT().GetCredentialOffer(mock.Anything, "o1").
			Return(map[string]interface{}{"credential_issuer": "https://i"}, nil)
		h := newOpenID4VCIHandler(svc, nil, "", time.Minute)
		req := httptest.NewRequest(http.MethodGet, credentialOfferPath+"/o1", nil)
		req.SetPathValue("id", "o1")
		rr := httptest.NewRecorder()
		h.HandleCredentialOffer(rr, req)
		s.Equal(http.StatusOK, rr.Code)
		s.Equal("no-store", rr.Header().Get("Cache-Control"))
	})

	s.Run("NotFound", func() {
		svc := NewOpenID4VCIServiceInterfaceMock(s.T())
		svc.EXPECT().GetCredentialOffer(mock.Anything, "missing").Return(nil, ErrUnsupportedCredential)
		h := newOpenID4VCIHandler(svc, nil, "", time.Minute)
		req := httptest.NewRequest(http.MethodGet, credentialOfferPath+"/missing", nil)
		req.SetPathValue("id", "missing")
		rr := httptest.NewRecorder()
		h.HandleCredentialOffer(rr, req)
		s.Equal(http.StatusBadRequest, rr.Code)
	})
}

func (s *OpenID4VCIHandlerTestSuite) TestHandleNonce() {
	s.Run("Success", func() {
		svc := NewOpenID4VCIServiceInterfaceMock(s.T())
		svc.EXPECT().GenerateNonce(mock.Anything).Return("the-nonce", nil)
		h := newOpenID4VCIHandler(svc, nil, "", time.Minute)
		rr := httptest.NewRecorder()
		h.HandleNonce(rr, httptest.NewRequest(http.MethodPost, noncePath, nil))
		s.Equal(http.StatusOK, rr.Code)
		s.Contains(rr.Body.String(), "the-nonce")
	})

	s.Run("Error", func() {
		svc := NewOpenID4VCIServiceInterfaceMock(s.T())
		svc.EXPECT().GenerateNonce(mock.Anything).Return("", errors.New("boom"))
		h := newOpenID4VCIHandler(svc, nil, "", time.Minute)
		rr := httptest.NewRecorder()
		h.HandleNonce(rr, httptest.NewRequest(http.MethodPost, noncePath, nil))
		s.Equal(http.StatusInternalServerError, rr.Code)
	})
}

func (s *OpenID4VCIHandlerTestSuite) TestHandleCredential() {
	token := makeToken(s.T(), map[string]any{"sub": "u1"})

	s.Run("AccessTokenInQuery", func() {
		svc := NewOpenID4VCIServiceInterfaceMock(s.T())
		h := newOpenID4VCIHandler(svc, nil, "", time.Minute)
		rr := httptest.NewRecorder()
		h.HandleCredential(rr, httptest.NewRequest(http.MethodPost, credentialPath+"?access_token=x", nil))
		s.Equal(http.StatusUnauthorized, rr.Code)
	})

	s.Run("MissingToken", func() {
		svc := NewOpenID4VCIServiceInterfaceMock(s.T())
		h := newOpenID4VCIHandler(svc, nil, "", time.Minute)
		rr := httptest.NewRecorder()
		h.HandleCredential(rr, httptest.NewRequest(http.MethodPost, credentialPath, nil))
		s.Equal(http.StatusUnauthorized, rr.Code)
	})

	s.Run("Success", func() {
		svc := NewOpenID4VCIServiceInterfaceMock(s.T())
		svc.EXPECT().OpenCredentialRequest(mock.Anything, mock.Anything, mock.Anything).
			RunAndReturn(func(_ context.Context, body []byte, _ string) ([]byte, *ResponseEncryption, error) {
				return body, nil, nil
			})
		svc.EXPECT().IssueCredential(mock.Anything, token, mock.Anything).
			Return(&CredentialResponse{Credentials: []IssuedCredential{{Credential: "vc"}}}, nil)
		h := newOpenID4VCIHandler(svc, nil, "", time.Minute)
		req := httptest.NewRequest(http.MethodPost, credentialPath, strings.NewReader("{}"))
		req.Header.Set("Authorization", "Bearer "+token)
		rr := httptest.NewRecorder()
		h.HandleCredential(rr, req)
		s.Equal(http.StatusOK, rr.Code)
		s.Contains(rr.Body.String(), "vc")
	})

	s.Run("IssueErrorAddsNonce", func() {
		svc := NewOpenID4VCIServiceInterfaceMock(s.T())
		svc.EXPECT().OpenCredentialRequest(mock.Anything, mock.Anything, mock.Anything).
			RunAndReturn(func(_ context.Context, body []byte, _ string) ([]byte, *ResponseEncryption, error) {
				return body, nil, nil
			})
		svc.EXPECT().IssueCredential(mock.Anything, token, mock.Anything).Return(nil, ErrInvalidProof)
		svc.EXPECT().GenerateNonce(mock.Anything).Return("fresh", nil)
		h := newOpenID4VCIHandler(svc, nil, "", time.Minute)
		req := httptest.NewRequest(http.MethodPost, credentialPath, strings.NewReader("{}"))
		req.Header.Set("Authorization", "Bearer "+token)
		rr := httptest.NewRecorder()
		h.HandleCredential(rr, req)
		s.Equal(http.StatusBadRequest, rr.Code)
		s.Contains(rr.Body.String(), "fresh")
	})

	s.Run("DPoPRequiredButMissing", func() {
		svc := NewOpenID4VCIServiceInterfaceMock(s.T())
		boundToken := makeToken(s.T(), map[string]any{"sub": "u1", "cnf": map[string]any{"jkt": "abc"}})
		h := newOpenID4VCIHandler(svc, nil, "https://i/credential", time.Minute)
		req := httptest.NewRequest(http.MethodPost, credentialPath, strings.NewReader("{}"))
		req.Header.Set("Authorization", "Bearer "+boundToken)
		rr := httptest.NewRecorder()
		h.HandleCredential(rr, req)
		s.Equal(http.StatusUnauthorized, rr.Code)
		s.Contains(rr.Header().Get("WWW-Authenticate"), "DPoP")
	})

	s.Run("BodyReadError", func() {
		svc := NewOpenID4VCIServiceInterfaceMock(s.T())
		h := newOpenID4VCIHandler(svc, nil, "", time.Minute)
		req := httptest.NewRequest(http.MethodPost, credentialPath, errReader{})
		req.Header.Set("Authorization", "Bearer "+token)
		rr := httptest.NewRecorder()
		h.HandleCredential(rr, req)
		s.Equal(http.StatusBadRequest, rr.Code)
	})

	s.Run("IssueErrorOther", func() {
		svc := NewOpenID4VCIServiceInterfaceMock(s.T())
		svc.EXPECT().OpenCredentialRequest(mock.Anything, mock.Anything, mock.Anything).
			RunAndReturn(func(_ context.Context, body []byte, _ string) ([]byte, *ResponseEncryption, error) {
				return body, nil, nil
			})
		svc.EXPECT().IssueCredential(mock.Anything, token, mock.Anything).Return(nil, ErrInvalidToken)
		h := newOpenID4VCIHandler(svc, nil, "", time.Minute)
		req := httptest.NewRequest(http.MethodPost, credentialPath, strings.NewReader("{}"))
		req.Header.Set("Authorization", "Bearer "+token)
		rr := httptest.NewRecorder()
		h.HandleCredential(rr, req)
		s.Equal(http.StatusUnauthorized, rr.Code)
	})
}

func (s *OpenID4VCIHandlerTestSuite) TestHandleCredentialEncryption() {
	token := makeToken(s.T(), map[string]any{"sub": "u1"})
	post := func(svc *OpenID4VCIServiceInterfaceMock) *httptest.ResponseRecorder {
		h := newOpenID4VCIHandler(svc, nil, "", time.Minute)
		req := httptest.NewRequest(http.MethodPost, credentialPath, strings.NewReader("a.b.c.d.e"))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/jwt")
		rr := httptest.NewRecorder()
		h.HandleCredential(rr, req)
		return rr
	}
	response := &CredentialResponse{Credentials: []IssuedCredential{{Credential: "vc"}}}
	to := &ResponseEncryption{JWK: map[string]interface{}{"kty": "EC"}, Enc: "A128GCM"}

	s.Run("SealedResponse", func() {
		svc := NewOpenID4VCIServiceInterfaceMock(s.T())
		svc.EXPECT().OpenCredentialRequest(mock.Anything, []byte("a.b.c.d.e"), "application/jwt").
			Return([]byte("{}"), to, nil)
		svc.EXPECT().IssueCredential(mock.Anything, token, []byte("{}")).Return(response, nil)
		svc.EXPECT().SealCredentialResponse(mock.Anything, response, to).Return("h.k.i.c.t", nil)
		rr := post(svc)
		s.Equal(http.StatusOK, rr.Code)
		s.Equal("application/jwt", rr.Header().Get("Content-Type"))
		s.Equal("no-store", rr.Header().Get("Cache-Control"))
		s.Equal("h.k.i.c.t", rr.Body.String())
	})

	s.Run("InvalidEncryptionParameters", func() {
		svc := NewOpenID4VCIServiceInterfaceMock(s.T())
		svc.EXPECT().OpenCredentialRequest(mock.Anything, mock.Anything, mock.Anything).
			Return(nil, nil, ErrInvalidEncryptionParameters)
		rr := post(svc)
		s.Equal(http.StatusBadRequest, rr.Code)
		s.Contains(rr.Body.String(), "invalid_encryption_parameters")
	})

	s.Run("SealFailureIsNotEncrypted", func() {
		svc := NewOpenID4VCIServiceInterfaceMock(s.T())
		svc.EXPECT().OpenCredentialRequest(mock.Anything, mock.Anything, mock.Anything).Return([]byte("{}"), to, nil)
		svc.EXPECT().IssueCredential(mock.Anything, token, mock.Anything).Return(response, nil)
		svc.EXPECT().SealCredentialResponse(mock.Anything, response, to).Return("", errors.New("boom"))
		rr := post(svc)
		s.Equal(http.StatusInternalServerError, rr.Code)
		s.NotEqual("application/jwt", rr.Header().Get("Content-Type"))
	})
}

func (s *OpenID4VCIHandlerTestSuite) TestWriteOID4VCIError() {
	s.Run("UnauthorizedBearer", func() {
		rr := httptest.NewRecorder()
		writeOID4VCIError(rr, oid4vciError{
			Status: http.StatusUnauthorized, Code: errCodeInvalidToken, Description: "d",
		})
		s.Equal(http.StatusUnauthorized, rr.Code)
		s.Contains(rr.Header().Get("WWW-Authenticate"), "Bearer")
		s.Equal("no-store", rr.Header().Get("Cache-Control"))
	})

	s.Run("UnauthorizedDPoP", func() {
		rr := httptest.NewRecorder()
		writeOID4VCIError(rr, oid4vciError{
			Status: http.StatusUnauthorized, Code: errCodeInvalidDPoPProof, Description: "d",
		})
		s.Contains(rr.Header().Get("WWW-Authenticate"), "DPoP")
	})

	s.Run("NonAuth", func() {
		rr := httptest.NewRecorder()
		writeOID4VCIError(rr, oid4vciError{Status: http.StatusBadRequest, Code: errCodeInvalidProof})
		s.Equal(http.StatusBadRequest, rr.Code)
		s.Empty(rr.Header().Get("WWW-Authenticate"))
	})
}

func (s *OpenID4VCIHandlerTestSuite) TestVerifyDPoPBearerTokenSkipped() {
	h := &openID4VCIHandler{}
	token := makeToken(s.T(), map[string]any{"sub": "u1"})
	req := httptest.NewRequest(http.MethodPost, "/openid4vci/credential", nil)
	s.NoError(h.verifyDPoP(req, token), "bearer (unbound) token should skip DPoP")
}

// A DPoP-bound request without the nonce the deployment requires is answered 401 with the nonce to use
// (RFC 9449 section 9).
func (s *OpenID4VCIHandlerTestSuite) TestHandleCredentialDPoPNonceChallenge() {
	verifier := dpopmock.NewVerifierInterfaceMock(s.T())
	verifier.EXPECT().Verify(mock.Anything, mock.MatchedBy(func(p dpop.VerifyParams) bool { return p.RequireNonce })).
		Return(nil, dpop.ErrUseNonce)
	verifier.EXPECT().IssueNonce(mock.Anything).Return("server-nonce", nil)
	h := &openID4VCIHandler{dpopVerifier: verifier, credentialEndpoint: "https://i/credential"}
	token := makeToken(s.T(), map[string]any{"sub": "u1", "cnf": map[string]any{"jkt": "abc"}})

	req := httptest.NewRequest(http.MethodPost, "/openid4vci/credential", nil)
	req.Header.Set("Authorization", "DPoP "+token)
	req.Header.Set("DPoP", "proof")
	rr := httptest.NewRecorder()
	h.HandleCredential(rr, req)

	s.Equal(http.StatusUnauthorized, rr.Code)
	s.Equal("server-nonce", rr.Header().Get("DPoP-Nonce"))
	s.Contains(rr.Header().Get("WWW-Authenticate"), `DPoP error="use_dpop_nonce"`)
}

func (s *OpenID4VCIHandlerTestSuite) TestVerifyDPoPBadCnfClaim() {
	h := &openID4VCIHandler{}
	token := makeToken(s.T(), map[string]any{"sub": "u1", "cnf": "not-an-object"})
	req := httptest.NewRequest(http.MethodPost, "/openid4vci/credential", nil)
	s.ErrorIs(h.verifyDPoP(req, token), ErrInvalidToken)
}

func (s *OpenID4VCIHandlerTestSuite) TestVerifyDPoPBoundTokenRequiresProof() {
	h := &openID4VCIHandler{}
	token := makeToken(s.T(), map[string]any{"sub": "u1", "cnf": map[string]any{"jkt": "abc"}})
	req := httptest.NewRequest(http.MethodPost, "/openid4vci/credential", nil)
	s.ErrorIs(h.verifyDPoP(req, token), ErrInvalidDPoP, "DPoP-bound token without proof should fail")
}

func (s *OpenID4VCIHandlerTestSuite) TestVerifyDPoPBadToken() {
	h := &openID4VCIHandler{}
	req := httptest.NewRequest(http.MethodPost, "/openid4vci/credential", nil)
	s.ErrorIs(h.verifyDPoP(req, "not-a-jwt"), ErrInvalidToken)
}

func (s *OpenID4VCIHandlerTestSuite) TestVerifyDPoPBoundTokenSuccess() {
	verifier := dpopmock.NewVerifierInterfaceMock(s.T())
	verifier.EXPECT().Verify(mock.Anything, mock.Anything).Return(&dpop.ProofResult{}, nil)
	h := &openID4VCIHandler{dpopVerifier: verifier, credentialEndpoint: "https://i/credential"}
	token := makeToken(s.T(), map[string]any{"sub": "u1", "cnf": map[string]any{"jkt": "abc"}})
	req := httptest.NewRequest(http.MethodPost, "/openid4vci/credential", nil)
	req.Header.Set("DPoP", "proof")
	s.NoError(h.verifyDPoP(req, token))
}

func (s *OpenID4VCIHandlerTestSuite) TestVerifyDPoPBoundTokenVerifyFails() {
	verifier := dpopmock.NewVerifierInterfaceMock(s.T())
	verifier.EXPECT().Verify(mock.Anything, mock.Anything).Return(nil, errors.New("bad proof"))
	h := &openID4VCIHandler{dpopVerifier: verifier, credentialEndpoint: "https://i/credential"}
	token := makeToken(s.T(), map[string]any{"sub": "u1", "cnf": map[string]any{"jkt": "abc"}})
	req := httptest.NewRequest(http.MethodPost, "/openid4vci/credential", nil)
	req.Header.Set("DPoP", "proof")
	s.ErrorIs(h.verifyDPoP(req, token), ErrInvalidDPoP)
}

func (s *OpenID4VCIHandlerTestSuite) TestHandleCreatePreAuthorizedOffer() {
	post := func(svc OpenID4VCIServiceInterface, body string) *httptest.ResponseRecorder {
		h := newOpenID4VCIHandler(svc, nil, "", time.Minute)
		rr := httptest.NewRecorder()
		h.HandleCreatePreAuthorizedOffer(rr, httptest.NewRequest(http.MethodPost, preAuthorizedOfferPath,
			strings.NewReader(body)))
		return rr
	}

	s.Run("Created", func() {
		svc := NewOpenID4VCIServiceInterfaceMock(s.T())
		svc.EXPECT().CreatePreAuthorizedOffer(mock.Anything, PreAuthorizedOfferRequest{
			CredentialConfigurationIDs: []string{"pid"}, UserID: "u1"}).
			Return(&PreAuthorizedOfferResponse{CredentialOfferURI: "openid-credential-offer://x", TxCode: "1234"}, nil)
		rr := post(svc, `{"credential_configuration_ids":["pid"],"user_id":"u1"}`)
		s.Equal(http.StatusCreated, rr.Code)
		s.Equal("no-store", rr.Header().Get("Cache-Control"))
		s.Contains(rr.Body.String(), `"tx_code":"1234"`)
	})

	s.Run("MalformedBody", func() {
		rr := post(NewOpenID4VCIServiceInterfaceMock(s.T()), "{")
		s.Equal(http.StatusBadRequest, rr.Code)
	})

	cases := []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"UnknownUser", ErrUnknownOfferUser, http.StatusBadRequest, errCodeInvalidRequest},
		{"InvalidRequest", ErrInvalidRequest, http.StatusBadRequest, errCodeInvalidRequest},
		{"UnknownCredential", ErrUnsupportedCredential, http.StatusBadRequest, errCodeUnsupportedCredentialType},
		{"ServerError", ErrIssuance, http.StatusInternalServerError, errCodeServerError},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			svc := NewOpenID4VCIServiceInterfaceMock(s.T())
			svc.EXPECT().CreatePreAuthorizedOffer(mock.Anything, mock.Anything).Return(nil, tc.err)
			rr := post(svc, `{}`)
			s.Equal(tc.status, rr.Code)
			s.Contains(rr.Body.String(), `"error":"`+tc.code+`"`)
		})
	}
}

func (s *OpenID4VCIHandlerTestSuite) TestHandleStatusListNegotiatesForm() {
	serve := func(svc *OpenID4VCIServiceInterfaceMock, accept string) *httptest.ResponseRecorder {
		h := newOpenID4VCIHandler(svc, nil, "", time.Minute)
		req := httptest.NewRequest(http.MethodGet, statusListPath+"/1", nil)
		req.SetPathValue("id", "1")
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		rr := httptest.NewRecorder()
		h.HandleStatusList(rr, req)
		return rr
	}

	s.Run("JWTByDefault", func() {
		for _, accept := range []string{"", "*/*", statuslist.MediaType} {
			svc := NewOpenID4VCIServiceInterfaceMock(s.T())
			svc.EXPECT().StatusListToken(mock.Anything, "1").Return("a.b.c", time.Minute, nil)
			rr := serve(svc, accept)
			s.Equal(http.StatusOK, rr.Code)
			s.Equal(statuslist.MediaType, rr.Header().Get("Content-Type"))
			s.Equal("a.b.c", rr.Body.String())
			s.Equal("public, max-age=60", rr.Header().Get("Cache-Control"))
		}
	})

	s.Run("CWTWhenAsked", func() {
		svc := NewOpenID4VCIServiceInterfaceMock(s.T())
		svc.EXPECT().StatusListTokenCWT(mock.Anything, "1").Return([]byte{0xd2, 0x84}, time.Minute, nil)
		rr := serve(svc, statuslist.CWTMediaType+", "+statuslist.MediaType+";q=0.5")
		s.Equal(http.StatusOK, rr.Code)
		s.Equal(statuslist.CWTMediaType, rr.Header().Get("Content-Type"))
		s.Equal([]byte{0xd2, 0x84}, rr.Body.Bytes())
		s.Equal("public, max-age=60", rr.Header().Get("Cache-Control"))
	})

	s.Run("CWTUnknownList", func() {
		svc := NewOpenID4VCIServiceInterfaceMock(s.T())
		svc.EXPECT().StatusListTokenCWT(mock.Anything, "1").Return(nil, time.Duration(0), ErrUnknownStatusList)
		s.Equal(http.StatusNotFound, serve(svc, statuslist.CWTMediaType).Code)
	})
}

func (s *OpenID4VCIHandlerTestSuite) TestAcceptsMediaType() {
	const cwt = "application/statuslist+cwt"
	s.True(acceptsMediaType("application/statuslist+cwt", cwt))
	s.True(acceptsMediaType("Application/StatusList+CWT; q=0.9", cwt))
	s.True(acceptsMediaType("application/json, application/statuslist+cwt", cwt))
	s.False(acceptsMediaType("", cwt))
	s.False(acceptsMediaType("*/*", cwt))
	s.False(acceptsMediaType("application/statuslist+jwt", cwt))
}
