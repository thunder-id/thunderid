// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	authncommon "github.com/thunder-id/thunderid/internal/authn/common"
<<<<<<< HEAD
	"github.com/thunder-id/thunderid/internal/authn/openid4vp"
	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	authnprovidermgr "github.com/thunder-id/thunderid/internal/authnprovider/manager"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
=======
	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/openid4vp"
>>>>>>> 349806008 (Fixes #5734)
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/authn/openid4vpmock"
	"github.com/thunder-id/thunderid/tests/mocks/authnprovider/managermock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/coremock"
)

<<<<<<< HEAD
type OpenID4VPVerifierTestSuite struct {
	suite.Suite
	service       *openid4vpmock.OpenID4VPServiceInterfaceMock
	authnProvider *managermock.AuthnProviderManagerMock
	executor      providers.Executor
}

func TestOpenID4VPVerifierTestSuite(t *testing.T) {
	suite.Run(t, new(OpenID4VPVerifierTestSuite))
}

func (s *OpenID4VPVerifierTestSuite) SetupTest() {
	s.service = openid4vpmock.NewOpenID4VPServiceInterfaceMock(s.T())
	s.authnProvider = managermock.NewAuthnProviderManagerMock(s.T())
	factory := coremock.NewFlowFactoryInterfaceMock(s.T())
	base := coremock.NewExecutorInterfaceMock(s.T())
	factory.On("CreateExecutor", ExecutorNameOpenID4VPVerify, providers.ExecutorTypeAuthentication,
		[]providers.Input{}, []providers.Input{}, mock.Anything).Return(base).Maybe()
	s.executor = newOpenID4VPVerifier(factory, s.service, s.authnProvider)
}

func (s *OpenID4VPVerifierTestSuite) SetupSubTest() {
	s.SetupTest()
=======
// fakeOpenID4VPService is a test double for openid4vp.OpenID4VPServiceInterface.
type fakeOpenID4VPService struct {
	initiate  func(ctx context.Context, definitionID string) (*openid4vp.Initiation, *tidcommon.ServiceError)
	getResult func(ctx context.Context, state string) (*openid4vp.RequestState, *tidcommon.ServiceError)
	confirm   func(ctx context.Context, state, userCode string) (*openid4vp.RequestState, *tidcommon.ServiceError)

	requireUserCodeConfirmation bool
	client                      openid4vp.RequestingClient
}

func (f *fakeOpenID4VPService) Initiate(
	ctx context.Context, req openid4vp.InitiateRequest,
) (*openid4vp.Initiation, *tidcommon.ServiceError) {
	f.requireUserCodeConfirmation = req.RequireUserCodeConfirmation
	f.client = req.Client
	return f.initiate(ctx, req.VerifierID)
}

func (f *fakeOpenID4VPService) GetResult(
	ctx context.Context, state string,
) (*openid4vp.RequestState, *tidcommon.ServiceError) {
	return f.getResult(ctx, state)
}

func (f *fakeOpenID4VPService) ConfirmUserCode(
	ctx context.Context, state, userCode string,
) (*openid4vp.RequestState, *tidcommon.ServiceError) {
	return f.confirm(ctx, state, userCode)
}

func (f *fakeOpenID4VPService) Authenticate(
	_ context.Context, _ *authncommon.OpenID4VPCredential,
) (*authncommon.AuthnResult, *tidcommon.ServiceError) {
	return nil, nil
}

func (f *fakeOpenID4VPService) PollInterval(status openid4vp.Status) time.Duration {
	switch status {
	case openid4vp.StatusPending:
		return 5 * time.Second
	case openid4vp.StatusUserCodeIssued:
		return 0
	default:
		return 2 * time.Second
	}
}

func newTestOpenID4VPExecutor(t *testing.T, service openid4vp.OpenID4VPServiceInterface) providers.Executor {
	t.Helper()
	return newTestOpenID4VPExecutorWithProvider(t, service, nil)
}

func newTestOpenID4VPExecutorWithProvider(t *testing.T, service openid4vp.OpenID4VPServiceInterface,
	authnProvider providers.AuthnProviderManager) providers.Executor {
	t.Helper()
	factory := coremock.NewFlowFactoryInterfaceMock(t)
	base := coremock.NewExecutorInterfaceMock(t)
	factory.On("CreateExecutor", ExecutorNameOpenID4VPVerify, providers.ExecutorTypeAuthentication,
		mock.MatchedBy(func(inputs []providers.Input) bool {
			return len(inputs) == 1 && inputs[0].Identifier == userInputUserCode && inputs[0].OneTimeUse
		}), []providers.Input{}, mock.Anything).Return(base).Maybe()
	base.On("GetDefaultInputs").Return([]providers.Input{testUserCodeInput}).Maybe()
	return newOpenID4VPVerifier(factory, service, authnProvider)
>>>>>>> 349806008 (Fixes #5734)
}

var testUserCodeInput = providers.Input{
	Identifier: userInputUserCode, Type: providers.InputTypeOTP, Required: true, OneTimeUse: true,
}

func openid4vpNodeContext(runtime map[string]string, properties map[string]interface{}) *providers.NodeContext {
	if runtime == nil {
		runtime = map[string]string{}
	}
	return &providers.NodeContext{
		Context:        context.Background(),
		ExecutionID:    "exec-1",
		FlowType:       providers.FlowTypeAuthentication,
		RuntimeData:    runtime,
		NodeProperties: properties,
	}
}

<<<<<<< HEAD
func (s *OpenID4VPVerifierTestSuite) TestInitiates() {
	s.service.EXPECT().Initiate(mock.Anything, "custom-def", true).Return(&openid4vp.Initiation{
		State:      "state-123",
		ClientID:   "x509_hash:abc",
		RequestURI: "https://verifier.example/openid4vp/request?state=state-123",
		WalletURI: "openid4vp://authorize?client_id=x509_hash%3Aabc" +
			"&request_uri=https%3A%2F%2Fverifier.example%2Fopenid4vp%2Frequest%3Fstate%3Dstate-123",
	}, nil)

	props := map[string]interface{}{propertyKeyPresentationDefinitionID: "custom-def"}
	resp, err := s.executor.Execute(openid4vpNodeContext(nil, props))
	s.Require().NoError(err)
	s.Equal(providers.ExecUserInputRequired, resp.Status)
	s.Equal("state-123", resp.RuntimeData[common.RuntimeKeyOpenID4VPState])
	s.Equal("x509_hash:abc", resp.AdditionalData[common.DataOpenID4VPClientID])
	s.Contains(resp.AdditionalData[common.DataOpenID4VPRequestURI], "state-123")
	s.Contains(resp.AdditionalData[common.DataOpenID4VPWalletURI], "openid4vp://")
=======
func TestOpenID4VPExecutorInitiates(t *testing.T) {
	var seenDefID string
	expiresAt := time.Date(2026, 1, 2, 8, 34, 5, 0, time.FixedZone("IST", 19800))
	svc := &fakeOpenID4VPService{
		initiate: func(_ context.Context, defID string) (*openid4vp.Initiation, *tidcommon.ServiceError) {
			seenDefID = defID
			return &openid4vp.Initiation{
				State:      "state-123",
				ClientID:   "x509_hash:abc",
				RequestURI: "https://verifier.example/openid4vp/request?state=state-123",
				ExpiresAt:  expiresAt,
				WalletURI: "openid4vp://authorize?client_id=x509_hash%3Aabc" +
					"&request_uri=https%3A%2F%2Fverifier.example%2Fopenid4vp%2Frequest%3Fstate%3Dstate-123",
			}, nil
		},
	}
	exec := newTestOpenID4VPExecutor(t, svc)

	props := map[string]interface{}{propertyKeyPresentationDefinitionID: "custom-def"}
	nodeCtx := openid4vpNodeContext(nil, props)
	nodeCtx.Application = providers.Application{Name: "Shop", LogoURL: "https://shop.example/logo.png"}
	resp, err := exec.Execute(nodeCtx)
	require.NoError(t, err)
	assert.Equal(t, "custom-def", seenDefID, "executor must pass the configured definition id")
	assert.Equal(t, openid4vp.RequestingClient{Name: "Shop", LogoURI: "https://shop.example/logo.png"}, svc.client)
	assert.Equal(t, providers.ExecUserInputRequired, resp.Status)
	assert.Equal(t, "state-123", resp.RuntimeData[common.RuntimeKeyOpenID4VPState])
	assert.Equal(t, string(openid4vp.StatusPending), resp.AdditionalData[common.DataOpenID4VPRequestStatus])
	assert.Equal(t, "x509_hash:abc", resp.AdditionalData[common.DataOpenID4VPClientID])
	assert.Contains(t, resp.AdditionalData[common.DataOpenID4VPRequestURI], "state-123")
	assert.Contains(t, resp.AdditionalData[common.DataOpenID4VPWalletURI], "openid4vp://")
	assert.NotContains(t, resp.AdditionalData, common.DataOpenID4VPBinding)
	assert.Equal(t, "2026-01-02T03:04:05Z", resp.AdditionalData[common.DataOpenID4VPRequestURIExpiresAt])
	assert.Equal(t, "5", resp.AdditionalData[common.DataOpenID4VPPollIntervalSeconds])
}

// Each poll reports the request expiry and the interval for the current request status.
func TestOpenID4VPExecutorPollReportsIntervalAndExpiry(t *testing.T) {
	expiresAt := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	tests := []struct {
		status   openid4vp.Status
		interval string
	}{
		{status: openid4vp.StatusPending, interval: "5"},
		{status: openid4vp.StatusStarted, interval: "2"},
	}
	for _, tc := range tests {
		t.Run(string(tc.status), func(t *testing.T) {
			svc := &fakeOpenID4VPService{
				getResult: func(_ context.Context, _ string) (*openid4vp.RequestState, *tidcommon.ServiceError) {
					return &openid4vp.RequestState{Status: tc.status, ExpiresAt: expiresAt}, nil
				},
			}
			exec := newTestOpenID4VPExecutor(t, svc)

			resp, err := exec.Execute(openid4vpNodeContext(
				map[string]string{common.RuntimeKeyOpenID4VPState: "state-123"}, nil))
			require.NoError(t, err)
			assert.Equal(t, providers.ExecUserInputRequired, resp.Status)
			assert.Equal(t, tc.interval, resp.AdditionalData[common.DataOpenID4VPPollIntervalSeconds])
			assert.Equal(t, "2026-01-02T03:04:05Z", resp.AdditionalData[common.DataOpenID4VPRequestURIExpiresAt])
		})
	}
}

// The binding secret is handed to the browser that started the request.
func TestOpenID4VPExecutorInitiateReturnsBinding(t *testing.T) {
	svc := &fakeOpenID4VPService{
		initiate: func(_ context.Context, _ string) (*openid4vp.Initiation, *tidcommon.ServiceError) {
			return &openid4vp.Initiation{State: "s", ClientID: "x509_hash:abc", RequestURI: "https://x",
				WalletURI: "openid4vp://authorize", Binding: "binding-secret"}, nil
		},
	}
	exec := newTestOpenID4VPExecutor(t, svc)

	resp, err := exec.Execute(openid4vpNodeContext(nil, map[string]interface{}{
		propertyKeyPresentationDefinitionID:    "custom-def",
		propertyKeyRequireUserCodeConfirmation: true,
	}))
	require.NoError(t, err)
	assert.Equal(t, providers.ExecUserInputRequired, resp.Status)
	assert.Equal(t, "binding-secret", resp.AdditionalData[common.DataOpenID4VPBinding])
>>>>>>> 349806008 (Fixes #5734)
}

// The service mock has no Initiate expectation, so a call to it fails the test.
func (s *OpenID4VPVerifierTestSuite) TestMissingDefinitionID() {
	resp, err := s.executor.Execute(openid4vpNodeContext(nil, nil))
	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, resp.Status)
	s.Equal(ErrOpenID4VPDefinitionNotConfigured.Code, resp.Error.Code)
}

func (s *OpenID4VPVerifierTestSuite) TestInitiateFailure() {
	cases := []struct {
		name     string
		svcErr   *tidcommon.ServiceError
		wantCode string
	}{
		{name: "a server fault", svcErr: &tidcommon.InternalServerError, wantCode: ErrOpenID4VPInitiateFailed.Code},
		{name: "a definition not set up for sign-in", svcErr: &openid4vp.ErrorDefinitionNotForSignIn,
			wantCode: ErrOpenID4VPDefinitionNotForSignIn.Code},
		{name: "a definition without trusted issuers", svcErr: &openid4vp.ErrorDefinitionWithoutTrustedIssuers,
			wantCode: ErrOpenID4VPDefinitionWithoutTrustedIssuers.Code},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			s.service.EXPECT().Initiate(mock.Anything, "custom-def", true).Return(nil, tc.svcErr)

			resp, err := s.executor.Execute(openid4vpNodeContext(nil, map[string]interface{}{
				propertyKeyPresentationDefinitionID: "custom-def",
			}))
			s.Require().NoError(err)
			s.Equal(providers.ExecFailure, resp.Status)
			s.Equal(tc.wantCode, resp.Error.Code)
		})
	}
}

<<<<<<< HEAD
func (s *OpenID4VPVerifierTestSuite) TestPollPending() {
	s.service.EXPECT().GetResult(mock.Anything, "state-123").Return(&openid4vp.RequestState{
		Status:     openid4vp.StatusPending,
		ClientID:   "x509_hash:abc",
		RequestURI: "https://verifier.example/openid4vp/request?state=state-123",
	}, nil)

	runtime := map[string]string{common.RuntimeKeyOpenID4VPState: "state-123"}
	resp, err := s.executor.Execute(openid4vpNodeContext(runtime, nil))
	s.Require().NoError(err)
	s.Equal(providers.ExecUserInputRequired, resp.Status)
	s.Equal("state-123", resp.RuntimeData[common.RuntimeKeyOpenID4VPState])
	// QR data must persist across polls so the wait view keeps rendering it.
	s.Equal("x509_hash:abc", resp.AdditionalData[common.DataOpenID4VPClientID])
	s.Contains(resp.AdditionalData[common.DataOpenID4VPRequestURI], "state-123")
	s.Contains(resp.AdditionalData[common.DataOpenID4VPWalletURI], "openid4vp://")
}

func (s *OpenID4VPVerifierTestSuite) TestPollCompleted() {
	s.service.EXPECT().GetResult(mock.Anything, "state-123").Return(&openid4vp.RequestState{
		Status: openid4vp.StatusCompleted,
		Result: &openid4vp.VerifiedPresentation{
			DefinitionID:  "def-1",
			Issuer:        "https://issuer.example",
			IssuerTrusted: true,
			SubjectClaim:  "national_id",
			Subject:       "sub-1",
			Claims: map[string]interface{}{
				"given_name":  "Erika",
				"family_name": "Mustermann",
			},
=======
func TestOpenID4VPExecutorInitiatePassesUserCodeConfirmation(t *testing.T) {
	tests := []struct {
		name     string
		require  interface{}
		expected bool
	}{
		{name: "property missing", require: nil, expected: false},
		{name: "require true", require: true, expected: true},
		{name: "require false", require: false, expected: false},
		{name: "non bool value", require: "true", expected: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeOpenID4VPService{
				initiate: func(_ context.Context, _ string) (*openid4vp.Initiation, *tidcommon.ServiceError) {
					return &openid4vp.Initiation{State: "s", ClientID: "x509_hash:abc", RequestURI: "https://x",
						WalletURI: "openid4vp://authorize"}, nil
				},
			}
			exec := newTestOpenID4VPExecutor(t, svc)

			props := map[string]interface{}{propertyKeyPresentationDefinitionID: "custom-def"}
			if tc.require != nil {
				props[propertyKeyRequireUserCodeConfirmation] = tc.require
			}
			resp, err := exec.Execute(openid4vpNodeContext(nil, props))
			require.NoError(t, err)
			assert.Equal(t, providers.ExecUserInputRequired, resp.Status)
			assert.Equal(t, tc.expected, svc.requireUserCodeConfirmation)
		})
	}
}

func TestOpenID4VPExecutorPollPending(t *testing.T) {
	svc := &fakeOpenID4VPService{
		getResult: func(_ context.Context, state string) (*openid4vp.RequestState, *tidcommon.ServiceError) {
			return &openid4vp.RequestState{
				Status:     openid4vp.StatusPending,
				ClientID:   "x509_hash:abc",
				RequestURI: "https://verifier.example/openid4vp/request?state=" + state,
				WalletURI:  "haip://?client_id=x509_hash%3Aabc",
			}, nil
		},
	}
	exec := newTestOpenID4VPExecutor(t, svc)

	runtime := map[string]string{common.RuntimeKeyOpenID4VPState: "state-123"}
	resp, err := exec.Execute(openid4vpNodeContext(runtime, nil))
	require.NoError(t, err)
	assert.Equal(t, providers.ExecUserInputRequired, resp.Status)
	assert.Equal(t, string(openid4vp.StatusPending), resp.AdditionalData[common.DataOpenID4VPRequestStatus])
	// QR data must persist across polls so the wait view keeps rendering it.
	assert.Equal(t, "x509_hash:abc", resp.AdditionalData[common.DataOpenID4VPClientID])
	assert.Contains(t, resp.AdditionalData[common.DataOpenID4VPRequestURI], "state-123")
	assert.Equal(t, "haip://?client_id=x509_hash%3Aabc", resp.AdditionalData[common.DataOpenID4VPWalletURI])
}

func TestOpenID4VPExecutorPollCompleted(t *testing.T) {
	svc := &fakeOpenID4VPService{
		getResult: func(_ context.Context, _ string) (*openid4vp.RequestState, *tidcommon.ServiceError) {
			return &openid4vp.RequestState{
				Status: openid4vp.StatusCompleted,
				Result: &openid4vp.VerifiedPresentation{
					Claims: map[string]interface{}{
						"given_name":  "Erika",
						"family_name": "Mustermann",
					},
				},
			}, nil
>>>>>>> 349806008 (Fixes #5734)
		},
	}, nil)
	s.authnProvider.On("AuthenticateUser",
		mock.Anything, mock.Anything, mock.MatchedBy(func(creds map[string]interface{}) bool {
			cred, ok := creds[authnprovidercm.CredentialTypeOpenID4VP].(*authncommon.OpenID4VPCredential)
			return ok && cred.DefinitionID == "def-1" && cred.Issuer == "https://issuer.example" &&
				cred.IssuerTrusted && cred.Subject == "national_id:sub-1"
		}), mock.Anything, mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, providers.AuthenticatedClaims{
			"given_name":  "Erika",
			"family_name": "Mustermann",
			claimSub:      "sub-1",
		}, nil)

	runtime := map[string]string{common.RuntimeKeyOpenID4VPState: "state-123"}
	resp, err := s.executor.Execute(openid4vpNodeContext(runtime, map[string]interface{}{
		common.NodePropertyAllowAuthenticationWithoutLocalUser: true,
	}))
	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
	// The external identity names the link scoped to the definition and issuer, so provisioning records it,
	// and the subject is kept out of the claims so it never lands in the profile.
	identity := core.GetExternalIdentity(resp.RuntimeData)
	s.Require().NotNil(identity)
	s.Equal("openid4vp:def-1:https://issuer.example", identity.IdpID)
	s.Equal("national_id:sub-1", identity.Sub)
	s.NotContains(identity.Claims, claimSub)
	s.Equal("Erika", externalClaim(resp.RuntimeData, "given_name"))
	// AuthUser is not authenticated (no entity reference resolved), so eligible for provisioning
	s.Equal(dataValueTrue, resp.RuntimeData[common.RuntimeKeyUserEligibleForProvisioning])
}

<<<<<<< HEAD
// An unverified issuer's iss and sub are attacker-chosen, so the step fails with the reason before the
// provider is asked, and no link is recorded: one would resolve the real holder to whoever minted it.
func (s *OpenID4VPVerifierTestSuite) TestPollCompletedUntrustedIssuerFails() {
	s.service.EXPECT().GetResult(mock.Anything, "state-123").Return(&openid4vp.RequestState{
		Status: openid4vp.StatusCompleted,
		Result: &openid4vp.VerifiedPresentation{
			DefinitionID: "def-1",
			Issuer:       "https://issuer.example",
			SubjectClaim: "national_id",
			Subject:      "sub-1",
=======
func TestOpenID4VPExecutorPollCompletedPassesCredential(t *testing.T) {
	svc := &fakeOpenID4VPService{
		getResult: func(_ context.Context, _ string) (*openid4vp.RequestState, *tidcommon.ServiceError) {
			return &openid4vp.RequestState{
				Status:      openid4vp.StatusCompleted,
				VerifierID:  "eudi-pid",
				ValidatedVP: json.RawMessage(`"vp-token"`),
				Result: &openid4vp.VerifiedPresentation{
					Format:               "dc+sd-jwt",
					Issuer:               "https://issuer.example",
					Type:                 []string{"urn:eudi:pid:1"},
					Claims:               map[string]interface{}{"given_name": "Erika"},
					KeyBindingThumbprint: "jkt-1",
				},
			}, nil
		},
	}

	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	mockAuthnProvider.On("AuthenticateUser", mock.Anything, mock.Anything,
		mock.MatchedBy(func(credentials map[string]interface{}) bool {
			cred, ok := credentials[authnprovidercm.CredentialTypeOpenID4VP].(*authncommon.OpenID4VPCredential)
			return ok && cred.VerifierID == "eudi-pid" && cred.Format == "dc+sd-jwt" &&
				cred.Issuer == "https://issuer.example" && len(cred.Type) == 1 && cred.Type[0] == "urn:eudi:pid:1" &&
				cred.KeyBindingThumbprint == "jkt-1" && string(cred.ValidatedVP) == `"vp-token"`
		}), mock.Anything, mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, providers.AuthenticatedClaims{userAttributeSub: "sub-1"}, nil)

	exec := newTestOpenID4VPExecutorWithProvider(t, svc, mockAuthnProvider)

	runtime := map[string]string{common.RuntimeKeyOpenID4VPState: "state-123"}
	resp, err := exec.Execute(openid4vpNodeContext(runtime, map[string]interface{}{
		common.NodePropertyAllowAuthenticationWithoutLocalUser: true,
	}))
	require.NoError(t, err)
	assert.Equal(t, providers.ExecComplete, resp.Status)
	mockAuthnProvider.AssertExpectations(t)
}

// The authn provider gets the same provider metadata as the credentials executor gives it (runtime
// provider_ext_* keys and initiator request data), not nil: providers resolve the requesting
// application from it.
func TestOpenID4VPExecutorPollCompletedPassesProviderMetadata(t *testing.T) {
	svc := &fakeOpenID4VPService{
		getResult: func(_ context.Context, _ string) (*openid4vp.RequestState, *tidcommon.ServiceError) {
			return &openid4vp.RequestState{
				Status:      openid4vp.StatusCompleted,
				ValidatedVP: json.RawMessage(`"vp-token"`),
				Result:      &openid4vp.VerifiedPresentation{Subject: "holder-1"},
			}, nil
		},
	}

	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	mockAuthnProvider.On("AuthenticateUser", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.MatchedBy(func(metadata *providers.AuthnMetadata) bool {
			return metadata != nil &&
				slices.Equal(metadata.RuntimeMetadata["provider_ext_client"], []string{"client-1"})
		}), mock.Anything).
		Return(providers.AuthUser{}, providers.AuthenticatedClaims{userAttributeSub: "sub-1"}, nil)

	exec := newTestOpenID4VPExecutorWithProvider(t, svc, mockAuthnProvider)

	runtime := map[string]string{
		common.RuntimeKeyOpenID4VPState: "state-123",
		"provider_ext_client":           "client-1",
	}
	resp, err := exec.Execute(openid4vpNodeContext(runtime, nil))
	require.NoError(t, err)
	assert.Equal(t, providers.ExecComplete, resp.Status)
	mockAuthnProvider.AssertExpectations(t)
}

func userCodeIssuedResult(_ context.Context, _ string) (*openid4vp.RequestState, *tidcommon.ServiceError) {
	return &openid4vp.RequestState{
		State:  "state-123",
		Status: openid4vp.StatusUserCodeIssued,
		Result: &openid4vp.VerifiedPresentation{KeyBindingThumbprint: "jkt-1"},
	}, nil
}

// A verified presentation whose response_code is not exchanged yet keeps waiting, without asking for
// a user code or consuming one, since a same-device return completes without it.
func TestOpenID4VPExecutorPollVerifiedKeepsWaiting(t *testing.T) {
	svc := &fakeOpenID4VPService{
		getResult: func(_ context.Context, _ string) (*openid4vp.RequestState, *tidcommon.ServiceError) {
			return &openid4vp.RequestState{
				State:      "state-123",
				Status:     openid4vp.StatusVerified,
				ClientID:   "x509_hash:abc",
				RequestURI: "https://verifier.example/openid4vp/request?state=state-123",
			}, nil
		},
		confirm: func(context.Context, string, string) (*openid4vp.RequestState, *tidcommon.ServiceError) {
			t.Fatal("ConfirmUserCode must not be called before a user code is issued")
			return nil, nil
		},
	}
	exec := newTestOpenID4VPExecutor(t, svc)

	runtime := map[string]string{common.RuntimeKeyOpenID4VPState: "state-123"}
	ctx := openid4vpNodeContext(runtime, nil)
	ctx.UserInputs = map[string]string{userInputUserCode: "123456"}
	resp, err := exec.Execute(ctx)
	require.NoError(t, err)
	assert.Equal(t, providers.ExecUserInputRequired, resp.Status)
	assert.Nil(t, resp.Error)
	assert.NotContains(t, resp.AdditionalData, common.DataOpenID4VPUserCodeRequired)
	assert.Equal(t, "x509_hash:abc", resp.AdditionalData[common.DataOpenID4VPClientID])
	assert.Equal(t, string(openid4vp.StatusVerified), resp.AdditionalData[common.DataOpenID4VPRequestStatus])
	assert.NotContains(t, ctx.GetConsumedInputs(), userInputUserCode)
}

// An issued user code is requested from the browser, keeping the request state.
func TestOpenID4VPExecutorPollUserCodeIssuedRequestsUserCode(t *testing.T) {
	svc := &fakeOpenID4VPService{getResult: userCodeIssuedResult}
	exec := newTestOpenID4VPExecutor(t, svc)

	runtime := map[string]string{common.RuntimeKeyOpenID4VPState: "state-123"}
	resp, err := exec.Execute(openid4vpNodeContext(runtime, nil))
	require.NoError(t, err)
	assert.Equal(t, providers.ExecUserInputRequired, resp.Status)
	assert.Nil(t, resp.Error)
	assert.Equal(t, []providers.Input{testUserCodeInput}, resp.Inputs)
	assert.Equal(t, dataValueTrue, resp.AdditionalData[common.DataOpenID4VPUserCodeRequired])
	assert.Equal(t, "0", resp.AdditionalData[common.DataOpenID4VPPollIntervalSeconds])
	assert.Equal(t, string(openid4vp.StatusUserCodeIssued), resp.AdditionalData[common.DataOpenID4VPRequestStatus])
}

// A confirmed user code authenticates the verified holder and completes the node.
func TestOpenID4VPExecutorPollUserCodeIssuedConfirmsUserCode(t *testing.T) {
	var seenState, seenCode string
	svc := &fakeOpenID4VPService{
		getResult: userCodeIssuedResult,
		confirm: func(_ context.Context, state, userCode string) (*openid4vp.RequestState, *tidcommon.ServiceError) {
			seenState, seenCode = state, userCode
			return &openid4vp.RequestState{
				Status:      openid4vp.StatusCompleted,
				Result:      &openid4vp.VerifiedPresentation{KeyBindingThumbprint: "jkt-1"},
				ValidatedVP: json.RawMessage(`"vp-token"`),
			}, nil
		},
	}
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	mockAuthnProvider.On("AuthenticateUser",
		mock.Anything, mock.Anything, mock.MatchedBy(func(creds map[string]interface{}) bool {
			cred, ok := creds["openid4vp"].(*authncommon.OpenID4VPCredential)
			return ok && cred.KeyBindingThumbprint == "jkt-1" && string(cred.ValidatedVP) == `"vp-token"`
		}), mock.Anything, mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, providers.AuthenticatedClaims{userAttributeSub: "sub-1"}, nil)
	exec := newTestOpenID4VPExecutorWithProvider(t, svc, mockAuthnProvider)

	runtime := map[string]string{common.RuntimeKeyOpenID4VPState: "state-123"}
	ctx := openid4vpNodeContext(runtime, nil)
	ctx.UserInputs = map[string]string{userInputUserCode: "123456"}
	resp, err := exec.Execute(ctx)
	require.NoError(t, err)
	assert.Equal(t, providers.ExecComplete, resp.Status)
	assert.Equal(t, "state-123", seenState)
	assert.Equal(t, "123456", seenCode)
	assert.Equal(t, "sub-1", resp.RuntimeData[userAttributeSub])
	assert.Contains(t, ctx.GetConsumedInputs(), userInputUserCode)
	assert.NotContains(t, ctx.RuntimeData, common.RuntimeKeyOpenID4VPState)
	mockAuthnProvider.AssertExpectations(t)
}

func TestOpenID4VPExecutorPollUserCodeIssuedErrors(t *testing.T) {
	tests := []struct {
		name           string
		svcErr         *tidcommon.ServiceError
		expectedStatus providers.ExecutorStatus
		expectedError  string
	}{
		{"wrong code", &openid4vp.ErrorInvalidUserCode, providers.ExecUserInputRequired,
			ErrOpenID4VPInvalidUserCode.Code},
		{"attempts exhausted or expired", &openid4vp.ErrorUserCodeRejected, providers.ExecFailure,
			ErrOpenID4VPUserCodeRejected.Code},
		{"request gone", &openid4vp.ErrorUnknownState, providers.ExecFailure,
			ErrOpenID4VPUserCodeRejected.Code},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeOpenID4VPService{
				getResult: userCodeIssuedResult,
				confirm: func(context.Context, string, string) (*openid4vp.RequestState, *tidcommon.ServiceError) {
					return nil, tc.svcErr
				},
			}
			exec := newTestOpenID4VPExecutor(t, svc)

			runtime := map[string]string{common.RuntimeKeyOpenID4VPState: "state-123"}
			ctx := openid4vpNodeContext(runtime, nil)
			ctx.UserInputs = map[string]string{userInputUserCode: "000000"}
			resp, err := exec.Execute(ctx)
			require.NoError(t, err)
			assert.Equal(t, tc.expectedStatus, resp.Status)
			require.NotNil(t, resp.Error)
			assert.Equal(t, tc.expectedError, resp.Error.Code)
			if tc.expectedStatus == providers.ExecUserInputRequired {
				assert.Equal(t, []providers.Input{testUserCodeInput}, resp.Inputs)
				assert.Equal(t, "0", resp.AdditionalData[common.DataOpenID4VPPollIntervalSeconds])
				assert.Equal(t, string(openid4vp.StatusUserCodeIssued),
					resp.AdditionalData[common.DataOpenID4VPRequestStatus])
			}
		})
	}
}

func TestOpenID4VPExecutorPollFailed(t *testing.T) {
	svc := &fakeOpenID4VPService{
		getResult: func(_ context.Context, _ string) (*openid4vp.RequestState, *tidcommon.ServiceError) {
			return &openid4vp.RequestState{
				Status: openid4vp.StatusFailed, FailureReason: "nonce mismatch",
			}, nil
>>>>>>> 349806008 (Fixes #5734)
		},
	}, nil)

	runtime := map[string]string{common.RuntimeKeyOpenID4VPState: "state-123"}
	resp, err := s.executor.Execute(openid4vpNodeContext(runtime, nil))
	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, resp.Status)
	s.Equal(ErrOpenID4VPVerificationFailed.Code, resp.Error.Code)
	s.Contains(resp.Error.ErrorDescription.String(),
		openid4vp.ErrorUntrustedHolderIssuer.ErrorDescription.DefaultValue)
	s.Nil(core.GetExternalIdentity(resp.RuntimeData))
}

// Failing to store the presented claims is a server fault, so it surfaces as an error rather than as a
// failed presentation.
func (s *OpenID4VPVerifierTestSuite) TestPollCompletedStoreClaimsFails() {
	s.service.EXPECT().GetResult(mock.Anything, "state-123").Return(&openid4vp.RequestState{
		Status: openid4vp.StatusCompleted,
		Result: &openid4vp.VerifiedPresentation{DefinitionID: "def-1", IssuerTrusted: true, Subject: "sub-1"},
	}, nil)
	s.authnProvider.On("AuthenticateUser",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, providers.AuthenticatedClaims{"unencodable": make(chan int)}, nil)

	runtime := map[string]string{common.RuntimeKeyOpenID4VPState: "state-123"}
	resp, err := s.executor.Execute(openid4vpNodeContext(runtime, nil))
	s.Require().Error(err)
	s.Nil(resp)
}

// A hold the provider states fails the step with its own code; another refusal is a failed
// presentation, and a server fault surfaces as an error.
func (s *OpenID4VPVerifierTestSuite) TestPollCompletedProviderRefuses() {
	cases := []struct {
		name     string
		svcErr   *tidcommon.ServiceError
		wantCode string
	}{
		{name: "a stated lock", svcErr: &authnprovidermgr.ErrorAccountLocked, wantCode: ErrAccountLocked.Code},
		{name: "a stated suspension", svcErr: &authnprovidermgr.ErrorAccountSuspended,
			wantCode: ErrAccountSuspended.Code},
		{name: "another refusal", svcErr: &authnprovidermgr.ErrorAuthenticationFailed,
			wantCode: ErrOpenID4VPVerificationFailed.Code},
		{name: "a server fault", svcErr: &tidcommon.InternalServerError},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			s.service.EXPECT().GetResult(mock.Anything, "state-123").Return(&openid4vp.RequestState{
				Status: openid4vp.StatusCompleted,
				Result: &openid4vp.VerifiedPresentation{DefinitionID: "def-1", IssuerTrusted: true, Subject: "sub-1"},
			}, nil)
			s.authnProvider.On("AuthenticateUser",
				mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Return(providers.AuthUser{}, providers.AuthenticatedClaims(nil), tc.svcErr)

			runtime := map[string]string{common.RuntimeKeyOpenID4VPState: "state-123"}
			resp, err := s.executor.Execute(openid4vpNodeContext(runtime, nil))
			if tc.wantCode == "" {
				s.Require().Error(err)
				s.Nil(resp)
				return
			}
			s.Require().NoError(err)
			s.Equal(providers.ExecFailure, resp.Status)
			s.Equal(tc.wantCode, resp.Error.Code)
		})
	}
}

func (s *OpenID4VPVerifierTestSuite) TestPollFailed() {
	s.service.EXPECT().GetResult(mock.Anything, "state-123").Return(&openid4vp.RequestState{
		Status: openid4vp.StatusFailed, FailureReason: "nonce mismatch",
	}, nil)

	runtime := map[string]string{common.RuntimeKeyOpenID4VPState: "state-123"}
	resp, err := s.executor.Execute(openid4vpNodeContext(runtime, nil))
	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, resp.Status)
	s.Equal(ErrOpenID4VPVerificationFailed.Code, resp.Error.Code)
	s.Contains(resp.Error.ErrorDescription.String(), "nonce mismatch")
}

func (s *OpenID4VPVerifierTestSuite) TestPollExpired() {
	s.service.EXPECT().GetResult(mock.Anything, "gone").Return(nil, &tidcommon.InternalServerError)

	runtime := map[string]string{common.RuntimeKeyOpenID4VPState: "gone"}
	resp, err := s.executor.Execute(openid4vpNodeContext(runtime, nil))
	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, resp.Status)
	s.Equal(ErrOpenID4VPExpired.Code, resp.Error.Code)
}

// A request reported as expired fails the node.
func TestOpenID4VPExecutorPollExpiredStatus(t *testing.T) {
	svc := &fakeOpenID4VPService{
		getResult: func(_ context.Context, _ string) (*openid4vp.RequestState, *tidcommon.ServiceError) {
			return &openid4vp.RequestState{Status: openid4vp.StatusExpired}, nil
		},
	}
	exec := newTestOpenID4VPExecutor(t, svc)

	resp, err := exec.Execute(openid4vpNodeContext(
		map[string]string{common.RuntimeKeyOpenID4VPState: "state-123"}, nil))
	require.NoError(t, err)
	assert.Equal(t, providers.ExecFailure, resp.Status)
	require.NotNil(t, resp.Error)
	assert.Equal(t, ErrOpenID4VPExpired.Code, resp.Error.Code)
	assert.NotContains(t, resp.AdditionalData, common.DataOpenID4VPPollIntervalSeconds)
}

// A completed request without a result fails the node without calling the authn provider.
func TestOpenID4VPExecutorPollCompletedWithoutResult(t *testing.T) {
	svc := &fakeOpenID4VPService{
		getResult: func(_ context.Context, _ string) (*openid4vp.RequestState, *tidcommon.ServiceError) {
			return &openid4vp.RequestState{Status: openid4vp.StatusCompleted}, nil
		},
	}
	exec := newTestOpenID4VPExecutorWithProvider(t, svc, managermock.NewAuthnProviderManagerMock(t))

	resp, err := exec.Execute(openid4vpNodeContext(
		map[string]string{common.RuntimeKeyOpenID4VPState: "state-123"}, nil))
	require.NoError(t, err)
	assert.Equal(t, providers.ExecFailure, resp.Status)
	require.NotNil(t, resp.Error)
	assert.Equal(t, ErrOpenID4VPVerificationFailed.Code, resp.Error.Code)
}

// A holder rejected by the authn provider fails the node, with or without user code confirmation.
func TestOpenID4VPExecutorAuthnProviderFailure(t *testing.T) {
	completed := func() (*openid4vp.RequestState, *tidcommon.ServiceError) {
		return &openid4vp.RequestState{
			Status: openid4vp.StatusCompleted,
			Result: &openid4vp.VerifiedPresentation{Subject: "sub-1"},
		}, nil
	}
	tests := []struct {
		name string
		svc  *fakeOpenID4VPService
	}{
		{"completed request", &fakeOpenID4VPService{
			getResult: func(context.Context, string) (*openid4vp.RequestState, *tidcommon.ServiceError) {
				return completed()
			},
		}},
		{"confirmed user code", &fakeOpenID4VPService{
			getResult: userCodeIssuedResult,
			confirm: func(context.Context, string, string) (*openid4vp.RequestState, *tidcommon.ServiceError) {
				return completed()
			},
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			authnProvider := managermock.NewAuthnProviderManagerMock(t)
			authnProvider.On("AuthenticateUser", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
				mock.Anything, mock.Anything).
				Return(providers.AuthUser{}, nil, &tidcommon.InternalServerError).Once()
			exec := newTestOpenID4VPExecutorWithProvider(t, tc.svc, authnProvider)

			ctx := openid4vpNodeContext(map[string]string{common.RuntimeKeyOpenID4VPState: "state-123"}, nil)
			ctx.UserInputs = map[string]string{userInputUserCode: "123456"}
			resp, err := exec.Execute(ctx)
			require.NoError(t, err)
			assert.Equal(t, providers.ExecFailure, resp.Status)
			require.NotNil(t, resp.Error)
			assert.Equal(t, ErrOpenID4VPVerificationFailed.Code, resp.Error.Code)
		})
	}
}
