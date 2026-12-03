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

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	authncm "github.com/thunder-id/thunderid/internal/authn/common"
	"github.com/thunder-id/thunderid/internal/authn/extensionauth"
	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	"github.com/thunder-id/thunderid/internal/connection/httpconnection"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/idp"
	"github.com/thunder-id/thunderid/internal/system/cmodels"
	"github.com/thunder-id/thunderid/internal/system/config"
	httpservice "github.com/thunder-id/thunderid/internal/system/http"
	"github.com/thunder-id/thunderid/internal/system/outboundauth"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/authn/extensionauthmock"
	"github.com/thunder-id/thunderid/tests/mocks/authnprovider/managermock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/coremock"
	"github.com/thunder-id/thunderid/tests/mocks/idpprovidermock"
)

const (
	testFederationConnectionID = "conn-directory"
	testFederationNodeID       = "directory_login"
	testFederationPageURL      = "https://directory.example.com/signin?exec=019a1b2c"
	testFederationInitiateAuth = "Basic initiate-credential"
	testFederationVerifyAuth   = "Basic authenticate-credential"
)

// recordedFederationRequest is one request the fake service received.
type recordedFederationRequest struct {
	path   string
	header http.Header
	body   []byte
}

type ExtensionFederationExecutorTestSuite struct {
	suite.Suite
	executor    *extensionFederationExecutor
	connections *extensionauthmock.FederationConnectionProviderMock
	idpService  *idpprovidermock.IDPProviderMock
	authn       *managermock.AuthnProviderManagerMock
	server      *httptest.Server

	mu       sync.Mutex
	requests []recordedFederationRequest
}

func TestExtensionFederationExecutorTestSuite(t *testing.T) {
	suite.Run(t, new(ExtensionFederationExecutorTestSuite))
}

func (s *ExtensionFederationExecutorTestSuite) SetupSuite() {
	s.Require().NoError(config.InitializeServerRuntime("test", &config.Config{}))
}

func (s *ExtensionFederationExecutorTestSuite) TearDownSuite() {
	config.ResetServerRuntime()
}

func (s *ExtensionFederationExecutorTestSuite) SetupTest() {
	s.requests = nil
	s.connections = extensionauthmock.NewFederationConnectionProviderMock(s.T())
	s.idpService = idpprovidermock.NewIDPProviderMock(s.T())
	s.authn = managermock.NewAuthnProviderManagerMock(s.T())

	s.executor = s.newExecutor(s.connections)
}

func (s *ExtensionFederationExecutorTestSuite) newExecutor(
	provider extensionauth.FederationConnectionProvider) *extensionFederationExecutor {
	factory := coremock.NewFlowFactoryInterfaceMock(s.T())
	factory.On("CreateExecutor", ExecutorNameExtensionFederation, providers.ExecutorTypeAuthentication,
		[]providers.Input{}, []providers.Input{}, mock.Anything).
		Return(newMockExecutor(ExecutorNameExtensionFederation, providers.ExecutorTypeAuthentication,
			[]providers.Input{}, []providers.Input{}))
	return newExtensionFederationExecutor(factory, provider, s.idpService, s.authn,
		httpservice.Initialize(true).NewHTTPClientWithoutRedirects(0), nil)
}

func (s *ExtensionFederationExecutorTestSuite) TearDownTest() {
	if s.server != nil {
		s.server.Close()
		s.server = nil
	}
}

// serve starts the organization's service, which answers the call to its initiate URL with initiateBody and the
// call to its URL with authenticateBody, and resolves the connection to the two. Each endpoint carries a
// credential of its own, so a header taken from the wrong one is told apart.
func (s *ExtensionFederationExecutorTestSuite) serve(initiateBody, authenticateBody string) {
	s.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.requests = append(s.requests, recordedFederationRequest{path: r.URL.Path, header: r.Header.Clone(),
			body: body})
		s.mu.Unlock()
		if r.URL.Path == "/start" {
			_, _ = w.Write([]byte(initiateBody))
			return
		}
		_, _ = w.Write([]byte(authenticateBody))
	}))
	s.connections.EXPECT().GetResolvedFederationConnection(mock.Anything, testFederationConnectionID).
		Return(&extensionauth.ResolvedFederationConnection{
			Initiate: &httpconnection.ResolvedHTTPConnection{URL: s.server.URL + "/start", Timeout: 2 * time.Second,
				Headers: http.Header{"Authorization": {testFederationInitiateAuth}}},
			Authenticate: &httpconnection.ResolvedHTTPConnection{URL: s.server.URL + "/authenticate",
				Timeout: 2 * time.Second, Headers: http.Header{"Authorization": {testFederationVerifyAuth}}},
		}, (*tidcommon.ServiceError)(nil))
}

func (s *ExtensionFederationExecutorTestSuite) nodeContext() *providers.NodeContext {
	return &providers.NodeContext{
		Context:       context.Background(),
		ExecutionID:   "019a1b2c-3d4e-7f60-8a9b-0c1d2e3f4a5b",
		FlowType:      providers.FlowTypeAuthentication,
		CurrentNodeID: testFederationNodeID,
		Application:   providers.Application{ID: "app-1", OUID: "ou-1", Name: "Console", Type: "web"},
		UserInputs:    map[string]string{"username": "alice"},
		RuntimeData:   map[string]string{userAttributeUserID: "user-1"},
		NodeProperties: map[string]interface{}{
			common.NodePropertyConnectionID: testFederationConnectionID,
		},
	}
}

// returning makes the step wait for the browser's return from the service's page, which brings back the code.
func (s *ExtensionFederationExecutorTestSuite) returning(ctx *providers.NodeContext, code string) {
	ctx.RuntimeData[extensionRedirectPendingKey(testFederationNodeID)] = testFederationPageURL
	ctx.UserInputs = map[string]string{userInputCode: code}
}

func (s *ExtensionFederationExecutorTestSuite) sentBody(index int) map[string]interface{} {
	s.T().Helper()
	s.Require().Greater(len(s.requests), index)
	var body map[string]interface{}
	s.Require().NoError(json.Unmarshal(s.requests[index].body, &body))
	return body
}

func (s *ExtensionFederationExecutorTestSuite) authenticatedUser() providers.AuthUser {
	var authUser providers.AuthUser
	s.Require().NoError(authUser.UnmarshalJSON(
		[]byte(`{"default":{"entityReferenceToken":"tok","attributeToken":"tok"}}`)))
	return authUser
}

func (s *ExtensionFederationExecutorTestSuite) TestFirstRunStartsTheSignInWithExactlyTheContractFields() {
	s.serve(`{"actionStatus":"INCOMPLETE","redirectUrl":"`+testFederationPageURL+`"}`, `{}`)
	ctx := s.nodeContext()

	execResp, err := s.executor.Execute(ctx)

	s.Require().NoError(err)
	s.Equal(providers.ExecExternalRedirection, execResp.Status)
	s.Equal(testFederationPageURL, execResp.RedirectURL)
	s.Equal(testFederationPageURL, execResp.RuntimeData[extensionRedirectPendingKey(testFederationNodeID)])
	s.Nil(execResp.Error, "a redirect carries no decision")
	s.NotContains(execResp.RuntimeData, extensionAttemptCountKey(testFederationNodeID))

	s.Require().Len(s.requests, 1)
	s.Equal("/start", s.requests[0].path)
	s.Equal(map[string]interface{}{
		"version":     "1",
		"application": map[string]interface{}{"id": "app-1"},
		"executionId": ctx.ExecutionID,
	}, s.sentBody(0), "no user input, runtime data, user reference or other application field may leave")
}

func (s *ExtensionFederationExecutorTestSuite) TestReturnRunAuthenticatesTheSignInWithExactlyTheContractFields() {
	s.serve(`{}`, `{"actionStatus":"FAILED","failureReason":"denied"}`)
	ctx := s.nodeContext()
	s.returning(ctx, "a1b2c3d4")

	_, err := s.executor.Execute(ctx)

	s.Require().NoError(err)
	s.Require().Len(s.requests, 1)
	s.Equal("/authenticate", s.requests[0].path)
	s.Equal(map[string]interface{}{
		"version":     "1",
		"executionId": ctx.ExecutionID,
		"code":        "a1b2c3d4",
	}, s.sentBody(0))
	s.NotContains(ctx.UserInputs, userInputCode, "the returned code reaches no later step")
}

func (s *ExtensionFederationExecutorTestSuite) TestEachCallCarriesTheCredentialOfItsOwnEndpointAndTheCorrelationID() {
	s.serve(`{"actionStatus":"INCOMPLETE","redirectUrl":"`+testFederationPageURL+`"}`,
		`{"actionStatus":"FAILED"}`)
	ctx := s.nodeContext()

	first, err := s.executor.Execute(ctx)
	s.Require().NoError(err)
	ctx.RuntimeData = mergeRuntime(ctx.RuntimeData, first.RuntimeData)
	ctx.UserInputs = map[string]string{userInputCode: "a1b2c3d4"}
	_, err = s.executor.Execute(ctx)
	s.Require().NoError(err)

	s.Require().Len(s.requests, 2)
	s.Equal("/start", s.requests[0].path)
	s.Equal(testFederationInitiateAuth, s.requests[0].header.Get("Authorization"))
	s.Equal("/authenticate", s.requests[1].path)
	s.Equal(testFederationVerifyAuth, s.requests[1].header.Get("Authorization"))
	for _, sent := range s.requests {
		s.Equal("application/json", sent.header.Get("Content-Type"))
		s.NotEmpty(sent.header.Get("X-Correlation-ID"))
	}
}

func (s *ExtensionFederationExecutorTestSuite) TestSuccessOnTheReturnRunAuthenticatesTheVerifiedUser() {
	s.serve(`{}`, `{"actionStatus":"SUCCESS","authenticatedUser":{"subject":"ext-42",`+
		`"attributes":{"email":"alice@example.com","age":31}}}`)
	authUser := s.authenticatedUser()
	s.authn.On("AuthenticateUser", mock.Anything, mock.Anything,
		mock.MatchedBy(func(credentials map[string]interface{}) bool {
			raw := credentials[authnprovidercm.CredentialTypeExtensionVerifiedEntityID]
			cred, ok := raw.(*authncm.ExtensionVerifiedCredential)
			return ok && len(credentials) == 1 && cred.ConnectionID == testFederationConnectionID &&
				cred.Subject == "ext-42" && cred.Claims["email"] == "alice@example.com" && cred.Claims["age"] == "31"
		}), mock.Anything, mock.MatchedBy(func(metadata *providers.AuthnMetadata) bool {
			return metadata != nil
		}), mock.Anything).
		Return(authUser, providers.AuthenticatedClaims{"sub": "ext-42", "email": "alice@example.com"},
			(*tidcommon.ServiceError)(nil))
	s.idpService.EXPECT().GetIdentityProvider(mock.Anything, testFederationConnectionID).
		Return(&providers.IDPDTO{ID: testFederationConnectionID, Type: providers.IDPTypeExtensionFederation}, nil)
	expectEntityReferenceResolved(s.authn, authUser)
	ctx := s.nodeContext()
	ctx.NodeProperties[common.NodePropertyAllowAuthenticationWithoutLocalUser] = true
	s.returning(ctx, "a1b2c3d4")

	execResp, err := s.executor.Execute(ctx)

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, execResp.Status)
	s.True(execResp.AuthUser.IsAuthenticated())
	s.Equal("alice@example.com", externalClaim(execResp.RuntimeData, "email"))
	s.Equal(dataValueTrue, execResp.RuntimeData[common.RuntimeKeyUserEligibleForProvisioning])
	s.NotContains(execResp.RuntimeData,
		common.ExtensionNamespace(testFederationNodeID)+extensionFieldAuthenticatedUser)
	s.NotContains(ctx.RuntimeData, extensionRedirectPendingKey(testFederationNodeID))
}

func (s *ExtensionFederationExecutorTestSuite) TestSuccessWithoutASubjectFails() {
	s.serve(`{}`, `{"actionStatus":"SUCCESS","authenticatedUser":{"attributes":{"email":"a@example.com"}}}`)
	ctx := s.nodeContext()
	s.returning(ctx, "a1b2c3d4")

	execResp, err := s.executor.Execute(ctx)

	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, execResp.Status)
	s.Equal(&ErrUserNotAuthenticated, execResp.Error)
	s.authn.AssertNotCalled(s.T(), "AuthenticateUser", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything)
}

func (s *ExtensionFederationExecutorTestSuite) TestFailedOnTheReturnRunFailsTheStep() {
	s.serve(`{}`, `{"actionStatus":"FAILED","failureReason":"invalid_credentials"}`)
	ctx := s.nodeContext()
	s.returning(ctx, "a1b2c3d4")

	execResp, err := s.executor.Execute(ctx)

	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, execResp.Status)
	s.Equal(&ErrInvalidCredentials, execResp.Error, "a credential-failure reason shows the generic error")
	s.False(execResp.AuthUser.IsAuthenticated())
	s.Equal("1", execResp.RuntimeData[extensionAttemptCountKey(testFederationNodeID)])
}

func (s *ExtensionFederationExecutorTestSuite) TestFailedOnTheFirstRunFailsTheStep() {
	s.serve(`{"actionStatus":"FAILED","failureReason":"directory_down"}`, `{}`)

	execResp, err := s.executor.Execute(s.nodeContext())

	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, execResp.Status)
	s.Require().NotNil(execResp.Error)
	s.Equal(ErrExtensionActionFailed.Code, execResp.Error.Code)
	s.Equal("directory_down", execResp.Error.ErrorDescription.Params[extensionParamReason])
}

func (s *ExtensionFederationExecutorTestSuite) TestAnswersOutsideTheContractOfTheCallAreRefused() {
	cases := []struct {
		name         string
		returning    bool
		initiate     string
		authenticate string
	}{
		{"INCOMPLETE on the return run", true, `{}`,
			`{"actionStatus":"INCOMPLETE","redirectUrl":"` + testFederationPageURL + `"}`},
		{"INCOMPLETE on the return run without a redirect", true, `{}`, `{"actionStatus":"INCOMPLETE"}`},
		{"INCOMPLETE without a redirect URL on the first run", false, `{"actionStatus":"INCOMPLETE"}`, `{}`},
		{"INCOMPLETE with a null redirect URL on the first run", false,
			`{"actionStatus":"INCOMPLETE","redirectUrl":null}`, `{}`},
		{"INCOMPLETE with a script URL on the first run", false,
			`{"actionStatus":"INCOMPLETE","redirectUrl":"javascript:alert(1)"}`, `{}`},
		{"INCOMPLETE with a relative URL on the first run", false,
			`{"actionStatus":"INCOMPLETE","redirectUrl":"/signin"}`, `{}`},
		{"SUCCESS on the first run", false,
			`{"actionStatus":"SUCCESS","authenticatedUser":{"subject":"ext-42"}}`, `{}`},
		{"an unknown status", false, `{"actionStatus":"MAYBE"}`, `{}`},
		{"no status", true, `{}`, `{"authenticatedUser":{"subject":"ext-42"}}`},
		{"ERROR from the service", false, `{"actionStatus":"ERROR"}`, `{}`},
		{"a body that is not an object", true, `{}`, `["SUCCESS"]`},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			s.SetupTest()
			defer s.TearDownTest()
			s.serve(tc.initiate, tc.authenticate)
			ctx := s.nodeContext()
			if tc.returning {
				s.returning(ctx, "a1b2c3d4")
			}

			execResp, err := s.executor.Execute(ctx)

			s.Require().NoError(err)
			s.Equal(providers.ExecFailure, execResp.Status)
			s.Equal(&ErrExtensionCallFailed, execResp.Error)
			s.False(execResp.AuthUser.IsAuthenticated())
			s.NotContains(execResp.RuntimeData, extensionRedirectPendingKey(testFederationNodeID))
			s.authn.AssertNotCalled(s.T(), "AuthenticateUser", mock.Anything, mock.Anything, mock.Anything,
				mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

func (s *ExtensionFederationExecutorTestSuite) TestAReturnWithoutACodeGoesBackToTheServicePageWithoutACall() {
	ctx := s.nodeContext()
	s.returning(ctx, "")

	execResp, err := s.executor.Execute(ctx)

	s.Require().NoError(err)
	s.Equal(providers.ExecExternalRedirection, execResp.Status)
	s.Equal(testFederationPageURL, execResp.RedirectURL)
	s.Equal(&ErrExtensionReturnNotVerified, execResp.Error)
	s.Empty(s.requests, "no call may be made without the code")
}

func (s *ExtensionFederationExecutorTestSuite) TestACodeBeforeTheServicePageWasShownStartsTheSignInInstead() {
	s.serve(`{"actionStatus":"INCOMPLETE","redirectUrl":"`+testFederationPageURL+`"}`, `{}`)
	ctx := s.nodeContext()
	ctx.UserInputs = map[string]string{userInputCode: "forged"}

	execResp, err := s.executor.Execute(ctx)

	s.Require().NoError(err)
	s.Equal(providers.ExecExternalRedirection, execResp.Status)
	s.Require().Len(s.requests, 1)
	s.Equal("/start", s.requests[0].path)
	s.NotContains(string(s.requests[0].body), "forged")
}

func (s *ExtensionFederationExecutorTestSuite) TestUnresolvableConnectionsEndTheStepWithoutACall() {
	s.Run("missing", func() {
		s.SetupTest()
		s.connections.EXPECT().GetResolvedFederationConnection(mock.Anything, testFederationConnectionID).
			Return(nil, &extensionauth.ErrorConnectionNotFound)

		execResp, err := s.executor.Execute(s.nodeContext())

		s.Require().NoError(err)
		s.Equal(providers.ExecFailure, execResp.Status)
		s.Equal(&ErrExtensionConfigInvalid, execResp.Error)
		s.Empty(s.requests)
	})
	s.Run("not usable", func() {
		s.SetupTest()
		s.connections.EXPECT().GetResolvedFederationConnection(mock.Anything, testFederationConnectionID).
			Return(nil, &tidcommon.InternalServerError)

		execResp, err := s.executor.Execute(s.nodeContext())

		s.Error(err)
		s.Nil(execResp)
		s.Empty(s.requests)
	})
}

func (s *ExtensionFederationExecutorTestSuite) TestAnUnusableConnectionIDIsAConfigurationError() {
	ctx := s.nodeContext()
	ctx.NodeProperties[common.NodePropertyConnectionID] = " "

	execResp, err := s.executor.Execute(ctx)

	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, execResp.Status)
	s.Equal(&ErrExtensionConfigInvalid, execResp.Error)
}

func (s *ExtensionFederationExecutorTestSuite) TestACredentialOverPlainHTTPIsNeverSent() {
	property := func(name, value string) cmodels.Property {
		prop, err := cmodels.NewProperty(name, value, false)
		s.Require().NoError(err)
		return *prop
	}
	authenticationKey := func(field string) string {
		return strings.TrimSuffix(outboundauth.PropertyKeyType, "type") + field
	}
	s.idpService.EXPECT().GetIdentityProvider(mock.Anything, testFederationConnectionID).
		Return(&providers.IDPDTO{ID: testFederationConnectionID, Type: providers.IDPTypeExtensionFederation,
			Properties: []cmodels.Property{
				property(idp.PropInitiateURL, "http://directory.example.com/start"),
				property(idp.PropEndpointURL, "http://directory.example.com/authenticate"),
				property(outboundauth.PropertyKeyType, string(outboundauth.TypeBasic)),
				property(authenticationKey(outboundauth.FieldBasicUsername), "svc"),
				property(authenticationKey(outboundauth.FieldBasicPassword), "s3cret"),
			}}, (*tidcommon.ServiceError)(nil))
	executor := s.newExecutor(extensionauth.Initialize(s.idpService))

	execResp, err := executor.Execute(s.nodeContext())

	s.Error(err)
	s.Nil(execResp)
}

func mergeRuntime(base, add map[string]string) map[string]string {
	merged := make(map[string]string, len(base)+len(add))
	for key, value := range base {
		merged[key] = value
	}
	for key, value := range add {
		merged[key] = value
	}
	return merged
}
