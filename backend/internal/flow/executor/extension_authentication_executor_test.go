// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	authncm "github.com/thunder-id/thunderid/internal/authn/common"
	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	"github.com/thunder-id/thunderid/internal/connection/httpconnection"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/system/config"
	httpservice "github.com/thunder-id/thunderid/internal/system/http"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/authnprovider/managermock"
	"github.com/thunder-id/thunderid/tests/mocks/connection/httpconnectionmock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/coremock"
	"github.com/thunder-id/thunderid/tests/mocks/idpprovidermock"
)

const testAuthEndpointConnectionID = "conn-auth-endpoint"

type ExtensionAuthenticationExecutorTestSuite struct {
	suite.Suite
	executor    *extensionAuthenticationExecutor
	connections *httpconnectionmock.HTTPConnectionServiceInterfaceMock
	idpService  *idpprovidermock.IDPProviderMock
	authn       *managermock.AuthnProviderManagerMock
	server      *httptest.Server
	requests    []map[string]interface{}
}

func TestExtensionAuthenticationExecutorTestSuite(t *testing.T) {
	suite.Run(t, new(ExtensionAuthenticationExecutorTestSuite))
}

func (s *ExtensionAuthenticationExecutorTestSuite) SetupSuite() {
	s.Require().NoError(config.InitializeServerRuntime("test", &config.Config{}))
}

func (s *ExtensionAuthenticationExecutorTestSuite) TearDownSuite() {
	config.ResetServerRuntime()
}

func (s *ExtensionAuthenticationExecutorTestSuite) SetupTest() {
	s.connections = httpconnectionmock.NewHTTPConnectionServiceInterfaceMock(s.T())
	s.idpService = idpprovidermock.NewIDPProviderMock(s.T())
	s.authn = managermock.NewAuthnProviderManagerMock(s.T())

	factory := coremock.NewFlowFactoryInterfaceMock(s.T())
	factory.On("CreateExecutor", ExecutorNameExtensionAuthentication, providers.ExecutorTypeAuthentication,
		[]providers.Input{}, []providers.Input{}, mock.Anything).
		Return(newMockExecutor(ExecutorNameExtensionAuthentication, providers.ExecutorTypeAuthentication,
			[]providers.Input{}, []providers.Input{}))
	s.executor = newExtensionAuthenticationExecutor(factory, s.connections, s.idpService, s.authn,
		httpservice.Initialize(true).NewHTTPClientWithoutRedirects(0), nil)
}

func (s *ExtensionAuthenticationExecutorTestSuite) TearDownTest() {
	if s.server != nil {
		s.server.Close()
		s.server = nil
	}
}

// serve starts the organization's service answering every call with body, and resolves the connection to it.
func (s *ExtensionAuthenticationExecutorTestSuite) serve(body string) {
	s.requests = nil
	s.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var sent map[string]interface{}
		_ = json.Unmarshal(raw, &sent)
		s.requests = append(s.requests, sent)
		_, _ = w.Write([]byte(body))
	}))
	s.connections.EXPECT().GetResolvedConnection(mock.Anything, testAuthEndpointConnectionID).
		Return(&httpconnection.ResolvedHTTPConnection{URL: s.server.URL, Timeout: 2 * time.Second,
			Headers: http.Header{}}, nil)
}

func (s *ExtensionAuthenticationExecutorTestSuite) nodeContext() *providers.NodeContext {
	return &providers.NodeContext{
		Context:       context.Background(),
		ExecutionID:   "flow-123",
		FlowType:      providers.FlowTypeAuthentication,
		CurrentNodeID: "org_login",
		UserInputs:    map[string]string{"username": "alice"},
		RuntimeData:   map[string]string{},
		NodeProperties: map[string]interface{}{
			common.NodePropertyConnectionID: testAuthEndpointConnectionID,
		},
	}
}

func (s *ExtensionAuthenticationExecutorTestSuite) authenticatedUser() providers.AuthUser {
	return s.authenticatedUserWith("tok")
}

// authenticatedUserWith returns an authenticated user whose provider state carries token, so two users can be told
// apart by their state as well as by the entity reference the mocks give them.
func (s *ExtensionAuthenticationExecutorTestSuite) authenticatedUserWith(token string) providers.AuthUser {
	var authUser providers.AuthUser
	s.Require().NoError(authUser.UnmarshalJSON(
		[]byte(`{"default":{"entityReferenceToken":"` + token + `","attributeToken":"` + token + `"}}`)))
	return authUser
}

func (s *ExtensionAuthenticationExecutorTestSuite) expectConnection() {
	s.idpService.EXPECT().GetIdentityProvider(mock.Anything, testAuthEndpointConnectionID).
		Return(&providers.IDPDTO{ID: testAuthEndpointConnectionID, Type: providers.IDPTypeExtensionAuthentication},
			nil)
}

func (s *ExtensionAuthenticationExecutorTestSuite) TestSuccessAuthenticatesTheVerifiedUser() {
	s.serve(`{"actionStatus":"SUCCESS","authenticatedUser":{"subject":"ext-42",` +
		`"attributes":{"email":"alice@example.com","age":31}},"other":"kept"}`)
	s.expectConnection()
	authUser := s.authenticatedUser()
	s.authn.On("AuthenticateUser", mock.Anything, mock.Anything,
		mock.MatchedBy(func(credentials map[string]interface{}) bool {
			raw := credentials[authnprovidercm.CredentialTypeExtensionVerifiedEntityID]
			cred, ok := raw.(*authncm.ExtensionVerifiedCredential)
			return ok && len(credentials) == 1 && cred.ConnectionID == testAuthEndpointConnectionID &&
				cred.Subject == "ext-42" && cred.Claims["email"] == "alice@example.com" && cred.Claims["age"] == "31"
		}), mock.Anything, mock.Anything, mock.Anything).
		Return(authUser, providers.AuthenticatedClaims{"sub": "ext-42", "email": "alice@example.com"},
			(*tidcommon.ServiceError)(nil))
	expectEntityReferenceResolved(s.authn, authUser)
	ctx := s.nodeContext()
	ctx.NodeProperties[common.NodePropertyAllowAuthenticationWithoutLocalUser] = true

	execResp, err := s.executor.Execute(ctx)

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, execResp.Status)
	s.True(execResp.AuthUser.IsAuthenticated())
	s.Equal("alice@example.com", externalClaim(execResp.RuntimeData, "email"))
	s.Equal(dataValueTrue, execResp.RuntimeData[common.RuntimeKeyUserEligibleForProvisioning])
	s.Equal("kept", execResp.RuntimeData[common.ExtensionNamespace("org_login")+"other"])
	s.NotContains(execResp.RuntimeData, common.ExtensionNamespace("org_login")+extensionFieldAuthenticatedUser)
}

func (s *ExtensionAuthenticationExecutorTestSuite) TestSuccessWithoutAVerifiedUserFails() {
	for _, body := range []string{
		`{"actionStatus":"SUCCESS"}`,
		`{"actionStatus":"SUCCESS","authenticatedUser":"alice"}`,
		`{"actionStatus":"SUCCESS","authenticatedUser":{"attributes":{"email":"a@example.com"}}}`,
		`{"actionStatus":"SUCCESS","authenticatedUser":{"subject":"  "}}`,
	} {
		s.Run(body, func() {
			s.SetupTest()
			s.serve(body)

			execResp, err := s.executor.Execute(s.nodeContext())

			s.Require().NoError(err)
			s.Equal(providers.ExecFailure, execResp.Status)
			s.Equal(&ErrUserNotAuthenticated, execResp.Error)
			s.False(execResp.AuthUser.IsAuthenticated())
			s.server.Close()
		})
	}
}

func (s *ExtensionAuthenticationExecutorTestSuite) TestRedirectIsAContractError() {
	for _, redirectURL := range []string{"https://login.example.com/start", "javascript:alert(1)"} {
		s.Run(redirectURL, func() {
			s.SetupTest()
			s.serve(`{"actionStatus":"INCOMPLETE","redirectUrl":"` + redirectURL + `"}`)
			ctx := s.nodeContext()

			execResp, err := s.executor.Execute(ctx)

			s.Require().NoError(err)
			s.Equal(providers.ExecFailure, execResp.Status)
			s.Equal(&ErrExtensionCallFailed, execResp.Error)
			s.Empty(execResp.RedirectURL)
			s.NotContains(execResp.RuntimeData, extensionRedirectPendingKey("org_login"))
			s.NotContains(ctx.RuntimeData, extensionRedirectPendingKey("org_login"))
			s.authn.AssertNotCalled(s.T(), "AuthenticateUser", mock.Anything, mock.Anything, mock.Anything,
				mock.Anything, mock.Anything, mock.Anything)
			s.server.Close()
		})
	}
}

func (s *ExtensionAuthenticationExecutorTestSuite) TestIncompleteWithoutARedirectAsksAgain() {
	for _, body := range []string{
		`{"actionStatus":"INCOMPLETE","failureDescription":"Enter the code again"}`,
		`{"actionStatus":"INCOMPLETE","redirectUrl":"","failureReason":"invalid_credentials"}`,
		`{"actionStatus":"INCOMPLETE","redirectUrl":null}`,
	} {
		s.Run(body, func() {
			s.SetupTest()
			s.serve(body)

			execResp, err := s.executor.Execute(s.nodeContext())

			s.Require().NoError(err)
			s.Equal(providers.ExecUserInputRequired, execResp.Status)
			s.Equal("1", execResp.RuntimeData[extensionAttemptCountKey("org_login")])
			s.Empty(execResp.RedirectURL)
			s.NotContains(execResp.RuntimeData, extensionRedirectPendingKey("org_login"))
			s.server.Close()
		})
	}
}

func (s *ExtensionAuthenticationExecutorTestSuite) TestFirstFactorRequestCarriesOnlyTheSelectedInputs() {
	s.serve(`{"actionStatus":"FAILED"}`)
	ctx := s.nodeContext()
	ctx.Application = providers.Application{ID: "app-1", Name: "Shop", Type: "web", OUID: "ou-1"}
	ctx.UserInputs = map[string]string{"username": "alice", "password": "secret", "code": "abc"}
	ctx.RuntimeData = map[string]string{"clientId": "c", "extension.other.score": "9"}
	ctx.NodeProperties[common.NodePropertyInputKeys] = []interface{}{"username", "missing"}
	ctx.AuthUser = s.authenticatedUser()

	_, err := s.executor.Execute(ctx)

	s.Require().NoError(err)
	s.Equal([]map[string]interface{}{{
		"version":     "1",
		"application": map[string]interface{}{"id": "app-1"},
		"userInputs":  map[string]interface{}{"username": "alice"},
	}}, s.requests)
}

func (s *ExtensionAuthenticationExecutorTestSuite) TestSecondFactorRequestCarriesTheResolvedUser() {
	s.serve(`{"actionStatus":"FAILED"}`)
	ctx := s.nodeContext()
	ctx.Application = providers.Application{ID: "app-1", Name: "Shop"}
	ctx.UserInputs = map[string]string{"otp": "123456"}
	ctx.RuntimeData = map[string]string{userAttributeUserID: "user-7", "clientId": "c"}
	ctx.NodeProperties[common.NodePropertyInputKeys] = []interface{}{"otp"}
	ctx.NodeProperties[common.NodePropertyRuntimeDataKeys] = []interface{}{"userID"}

	_, err := s.executor.Execute(ctx)

	s.Require().NoError(err)
	s.Equal([]map[string]interface{}{{
		"version":     "1",
		"application": map[string]interface{}{"id": "app-1"},
		"user":        map[string]interface{}{"id": "user-7"},
		"userInputs":  map[string]interface{}{"otp": "123456"},
	}}, s.requests)
}

func (s *ExtensionAuthenticationExecutorTestSuite) TestRequestWithoutInputKeysHasEmptyUserInputs() {
	s.serve(`{"actionStatus":"FAILED"}`)

	_, err := s.executor.Execute(s.nodeContext())

	s.Require().NoError(err)
	s.Equal([]map[string]interface{}{{
		"version":     "1",
		"application": map[string]interface{}{},
		"userInputs":  map[string]interface{}{},
	}}, s.requests)
}

func (s *ExtensionAuthenticationExecutorTestSuite) TestRuntimeDataKeysIsNotASupportedProperty() {
	var supported []string
	factory := coremock.NewFlowFactoryInterfaceMock(s.T())
	factory.On("CreateExecutor", ExecutorNameExtensionAuthentication, providers.ExecutorTypeAuthentication,
		[]providers.Input{}, []providers.Input{}, mock.MatchedBy(func(meta *providers.ExecutorMeta) bool {
			for _, property := range meta.SupportedProperties {
				supported = append(supported, property.Property)
			}
			return true
		})).
		Return(newMockExecutor(ExecutorNameExtensionAuthentication, providers.ExecutorTypeAuthentication,
			[]providers.Input{}, []providers.Input{}))

	newExtensionAuthenticationExecutor(factory, s.connections, s.idpService, s.authn, nil, nil)

	s.ElementsMatch([]string{common.NodePropertyConnectionID, common.NodePropertyInputKeys,
		common.NodePropertyResponseKeys, common.NodePropertyMaxAttempts,
		common.NodePropertyAllowAuthenticationWithoutLocalUser,
		common.NodePropertyAllowRegistrationWithExistingUser}, supported)
}

func (s *ExtensionAuthenticationExecutorTestSuite) TestFailedAnswerPassesThroughWithoutAuthenticating() {
	s.serve(`{"actionStatus":"FAILED","failureReason":"invalid_credentials"}`)

	execResp, err := s.executor.Execute(s.nodeContext())

	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, execResp.Status)
	s.False(execResp.AuthUser.IsAuthenticated())
	s.authn.AssertNotCalled(s.T(), "AuthenticateUser", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything)
}

func (s *ExtensionAuthenticationExecutorTestSuite) TestRefusedAuthenticationFailsTheStep() {
	s.serve(`{"actionStatus":"SUCCESS","authenticatedUser":{"subject":"ext-42"}}`)
	s.authn.On("AuthenticateUser", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything).
		Return(providers.AuthUser{}, providers.AuthenticatedClaims(nil),
			&tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "AUTH-1"})

	execResp, err := s.executor.Execute(s.nodeContext())

	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, execResp.Status)
	s.Require().NotNil(execResp.Error)
	s.False(execResp.AuthUser.IsAuthenticated())
}

func (s *ExtensionAuthenticationExecutorTestSuite) TestProviderServerErrorIsReturned() {
	s.serve(`{"actionStatus":"SUCCESS","authenticatedUser":{"subject":"ext-42"}}`)
	s.authn.On("AuthenticateUser", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything).
		Return(providers.AuthUser{}, providers.AuthenticatedClaims(nil), &tidcommon.InternalServerError)

	execResp, err := s.executor.Execute(s.nodeContext())

	s.Error(err)
	s.Nil(execResp)
}

// expectEntityReference answers the next GetEntityReference call with the given user, or with none.
func (s *ExtensionAuthenticationExecutorTestSuite) expectEntityReference(authUser providers.AuthUser, entityID string) {
	var entityRef *providers.EntityReference
	if entityID != "" {
		entityRef = &providers.EntityReference{EntityID: entityID, EntityCategory: "user"}
	}
	s.authn.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, entityRef, (*tidcommon.ServiceError)(nil)).Once()
}

// secondFactor runs the step after alice (u1) signed in, with the service verifying an identity that resolves
// to resolvedUserID, or to no local user when it is empty.
func (s *ExtensionAuthenticationExecutorTestSuite) secondFactor(
	resolvedUserID string) *providers.ExecutorResponse {
	s.serve(`{"actionStatus":"SUCCESS","authenticatedUser":{"subject":"ext-42",` +
		`"attributes":{"username":"alice"}}}`)
	// The connection is read only once the identity has confirmed the signed-in user.
	if resolvedUserID == "u1" {
		s.expectConnection()
	}
	signedIn := s.authenticatedUserWith("tok-u1")
	s.expectEntityReference(signedIn, "u1")
	s.authn.On("GetUserAttributes", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(signedIn, &providers.AttributesResponse{Attributes: map[string]*providers.AttributeResponse{
			"username": {Value: "alice"},
		}}, (*tidcommon.ServiceError)(nil))
	resolved := providers.AuthUser{}
	if resolvedUserID != "" {
		resolved = s.authenticatedUserWith("tok-" + resolvedUserID)
		s.expectEntityReference(resolved, resolvedUserID)
	}
	// Like the provider manager, the mock records the resolved identity in the user it is given.
	s.authn.On("AuthenticateUser", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything).
		Run(func(args mock.Arguments) {
			given := args.Get(5).(providers.AuthUser)
			if state, ok := resolved.StateFor("default"); ok {
				given.SetStateFor("default", state)
			}
		}).
		Return(resolved, providers.AuthenticatedClaims{"sub": "ext-42", "username": "alice"},
			(*tidcommon.ServiceError)(nil))
	ctx := s.nodeContext()
	ctx.AuthUser = signedIn
	ctx.RuntimeData = map[string]string{userAttributeUserID: "u1"}

	execResp, err := s.executor.Execute(ctx)

	s.Require().NoError(err)
	return execResp
}

func (s *ExtensionAuthenticationExecutorTestSuite) TestSecondFactorRefusesAnotherUser() {
	execResp := s.secondFactor("u2")

	s.Equal(providers.ExecFailure, execResp.Status)
	s.Equal(&ErrInvalidFederatedUser, execResp.Error)
	s.Equal(s.authenticatedUserWith("tok-u1"), execResp.AuthUser, "the signed-in user's state is kept")
	s.NotEqual(s.authenticatedUserWith("tok-u2"), execResp.AuthUser, "the other user's state is not taken")
}

func (s *ExtensionAuthenticationExecutorTestSuite) TestSecondFactorRefusesAnIdentityWithNoLocalUser() {
	execResp := s.secondFactor("")

	s.Equal(providers.ExecFailure, execResp.Status)
	s.Equal(&ErrInvalidFederatedUser, execResp.Error)
	s.NotContains(execResp.RuntimeData, common.RuntimeKeyUserEligibleForProvisioning,
		"a second factor never leads to provisioning")
}

func (s *ExtensionAuthenticationExecutorTestSuite) TestSecondFactorConfirmsTheSignedInUser() {
	s.expectEntityReference(s.authenticatedUser(), "u1")

	execResp := s.secondFactor("u1")

	s.Equal(providers.ExecComplete, execResp.Status)
	s.Nil(execResp.Error)
	s.Equal(entityStateExists, execResp.RuntimeData[common.RuntimeKeyEntityState])
}

func (s *ExtensionAuthenticationExecutorTestSuite) TestVerifiedIdentityReadsSubjectAndAttributes() {
	subject, claims, ok := s.executor.verifiedIdentity(map[string]interface{}{
		extensionFieldAuthenticatedUser: map[string]interface{}{
			extensionFieldSubject:    " ext-1 ",
			extensionFieldAttributes: map[string]interface{}{"a": "b", "gone": nil},
		},
	})

	s.True(ok)
	s.Equal("ext-1", subject)
	s.Equal(map[string]interface{}{"a": "b"}, claims)
}
