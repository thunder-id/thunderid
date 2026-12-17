// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package ciba

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/actorprovider"
	authzdetailexec "github.com/thunder-id/thunderid/internal/authzdetail/exec"
	flowcm "github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/executor"
	"github.com/thunder-id/thunderid/internal/flow/flowexec"
	oauth2const "github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/system/config"
	sysContext "github.com/thunder-id/thunderid/internal/system/context"
	httpservice "github.com/thunder-id/thunderid/internal/system/http"
	"github.com/thunder-id/thunderid/internal/system/jose/jwt"
	"github.com/thunder-id/thunderid/tests/mocks/authnprovider/managermock"
	"github.com/thunder-id/thunderid/tests/mocks/authzdetailprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/entityprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/flowexecmock"
	"github.com/thunder-id/thunderid/tests/mocks/identitygovernanceprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/inboundclientmock"
	"github.com/thunder-id/thunderid/tests/mocks/jose/jwtmock"
	"github.com/thunder-id/thunderid/tests/mocks/resourcemock"
	"github.com/thunder-id/thunderid/tests/testhelpers"
)

const testUserID = "user-1"

const testAttributeCacheID = "cache-1"

type CIBAServiceTestSuite struct {
	suite.Suite
	mockStore          *CIBARequestStoreInterfaceMock
	mockFlowExec       *flowexecmock.FlowExecServiceInterfaceMock
	mockJWTService     *jwtmock.JWTServiceInterfaceMock
	mockInboundClient  *inboundclientmock.InboundClientServiceInterfaceMock
	mockEntityProvider *entityprovidermock.EntityProviderInterfaceMock
	mockResourceSvc    *resourcemock.ResourceServiceInterfaceMock
	mockAuthzDetails   *authzdetailprovidermock.AuthorizationDetailProviderMock
	service            CIBAServiceInterface
	oauthApp           *providers.OAuthClient
}

func TestCIBAServiceTestSuite(t *testing.T) {
	suite.Run(t, new(CIBAServiceTestSuite))
}

func (suite *CIBAServiceTestSuite) SetupTest() {
	testConfig := &config.Config{}
	_ = config.InitializeServerRuntime("test", testConfig)

	suite.mockStore = NewCIBARequestStoreInterfaceMock(suite.T())
	suite.mockFlowExec = flowexecmock.NewFlowExecServiceInterfaceMock(suite.T())
	suite.mockJWTService = jwtmock.NewJWTServiceInterfaceMock(suite.T())
	suite.mockInboundClient = inboundclientmock.NewInboundClientServiceInterfaceMock(suite.T())
	suite.mockEntityProvider = entityprovidermock.NewEntityProviderInterfaceMock(suite.T())
	suite.mockResourceSvc = resourcemock.NewResourceServiceInterfaceMock(suite.T())
	suite.mockAuthzDetails = authzdetailprovidermock.NewAuthorizationDetailProviderMock(suite.T())
	actorProv := actorprovider.Initialize(
		suite.mockInboundClient, suite.mockEntityProvider, noopAuthnMgr(), nil, nil, nil)
	suite.service = newCIBAService(suite.mockStore, suite.mockFlowExec,
		suite.mockJWTService, actorProv, suite.mockResourceSvc, nil, suite.mockAuthzDetails,
		testhelpers.OAuthConfig())
	suite.oauthApp = &providers.OAuthClient{
		ID:         "app-1",
		ClientID:   "client-1",
		GrantTypes: []providers.GrantType{providers.GrantTypeCIBA},
		ScopeClaims: map[string][]string{
			"openid":  {"sub"},
			"profile": {"name", "given_name", "family_name", "picture"},
			"email":   {"email", "email_verified"},
		},
	}
}

func (suite *CIBAServiceTestSuite) TearDownTest() {
	config.ResetServerRuntime()
}

func (suite *CIBAServiceTestSuite) expectFlowInitiateSuccess() {
	suite.mockFlowExec.EXPECT().InitiateAndExecute(mock.Anything, mock.Anything).
		Return(&flowexec.FlowStep{
			ExecutionID: "exec-1",
			Status:      providers.FlowStatusIncomplete,
		}, nil)
}

func (suite *CIBAServiceTestSuite) expectStoreAddSuccess() {
	suite.mockStore.EXPECT().Add(mock.Anything, mock.MatchedBy(func(r *CIBAAuthRequest) bool {
		return r.ClientID == "client-1" && r.State == CIBAStatePending && r.UserID == ""
	})).Return(nil)
}

// expectDefaultResourceServer stubs the resolver path for a request without an explicit resource:
// the configured default resolves to the given RS and its permissions validate as requested.
func (suite *CIBAServiceTestSuite) expectDefaultResourceServer(rsID, identifier string) {
	suite.mockResourceSvc.EXPECT().GetResourceServerByIdentifier(mock.Anything, "").
		Return(&providers.ResourceServer{ID: rsID, Identifier: identifier}, nil)
	suite.mockResourceSvc.EXPECT().ValidatePermissions(mock.Anything, rsID, mock.Anything).
		Return([]string{}, nil)
}

// -------------------------------------------------------------------
// InitiateBackchannelAuth tests
// -------------------------------------------------------------------

func (suite *CIBAServiceTestSuite) TestInitiate_Success() {
	suite.expectFlowInitiateSuccess()
	suite.mockStore.EXPECT().Add(mock.Anything, mock.MatchedBy(func(r *CIBAAuthRequest) bool {
		return r.ClientID == "client-1" &&
			r.State == CIBAStatePending &&
			r.UserID == "" &&
			r.StandardScopes == "openid profile"
	})).Return(nil)

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "alice",
		Scope:     "openid profile",
	}, suite.oauthApp)

	suite.Nil(cibaErr)
	suite.NotNil(resp)
	suite.NotEmpty(resp.AuthReqID)
	suite.Equal(int64(oauth2const.CIBADefaultExpiresInSeconds), resp.ExpiresIn)
	suite.Equal(int64(oauth2const.CIBADefaultIntervalSeconds), resp.Interval)
}

func (suite *CIBAServiceTestSuite) TestInitiate_StripsSensitiveParamsFromInitiatorRequest() {
	var captured *flowexec.FlowInitContext
	suite.mockFlowExec.EXPECT().InitiateAndExecute(mock.Anything, mock.Anything).
		Run(func(_ context.Context, ic *flowexec.FlowInitContext) { captured = ic }).
		Return(&flowexec.FlowStep{ExecutionID: "exec-1", Status: providers.FlowStatusIncomplete}, nil)
	suite.expectStoreAddSuccess()

	_, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "alice",
		Scope:     "openid",
		Headers: map[string][]string{
			"User-Agent":    {"curl/8.0"},
			"Authorization": {"Bearer secret"},
		},
		QueryParams: map[string][]string{
			"client_secret": {"supersecret"},
			"login_hint":    {"alice"},
		},
	}, suite.oauthApp)

	suite.Nil(cibaErr)
	suite.Require().NotNil(captured)
	suite.Require().NotNil(captured.InitiatorRequest)
	// Credential query params and headers must not surface through the captured initiator request.
	suite.NotContains(captured.InitiatorRequest.QueryParams, "client_secret")
	suite.Empty(http.Header(captured.InitiatorRequest.Headers).Get("Authorization"))
	// Non-sensitive values are preserved.
	suite.Equal("curl/8.0", http.Header(captured.InitiatorRequest.Headers).Get("User-Agent"))
	suite.Contains(captured.InitiatorRequest.QueryParams, "login_hint")
}

func (suite *CIBAServiceTestSuite) TestInitiate_ExpirySecondsMatchesResolvedExpiry() {
	// ExpirySeconds in FlowInitContext must equal the computed expiresIn so the
	// flow context and the CIBA auth_req_id expire at the same time.
	suite.mockFlowExec.EXPECT().InitiateAndExecute(mock.Anything, mock.MatchedBy(
		func(initCtx *flowexec.FlowInitContext) bool {
			return initCtx.ExpirySeconds == oauth2const.CIBADefaultExpiresInSeconds
		})).Return(&flowexec.FlowStep{ExecutionID: "exec-1", Status: providers.FlowStatusIncomplete}, nil)
	suite.expectStoreAddSuccess()

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "alice",
		Scope:     "openid",
	}, suite.oauthApp)

	suite.Nil(cibaErr)
	suite.Equal(int64(oauth2const.CIBADefaultExpiresInSeconds), resp.ExpiresIn)
}

func (suite *CIBAServiceTestSuite) TestInitiate_CustomExpiryPassedToFlow() {
	const customExpiry = "300"
	suite.mockFlowExec.EXPECT().InitiateAndExecute(mock.Anything, mock.MatchedBy(
		func(initCtx *flowexec.FlowInitContext) bool {
			return initCtx.ExpirySeconds == 300
		})).Return(&flowexec.FlowStep{ExecutionID: "exec-1", Status: providers.FlowStatusIncomplete}, nil)
	suite.expectStoreAddSuccess()

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint:       "alice",
		Scope:           "openid",
		RequestedExpiry: customExpiry,
	}, suite.oauthApp)

	suite.Nil(cibaErr)
	suite.Equal(int64(300), resp.ExpiresIn)
}

func (suite *CIBAServiceTestSuite) TestInitiate_AuthReqIDInjectedIntoSharedRuntimeData() {
	var capturedAuthReqID string
	suite.mockFlowExec.EXPECT().InitiateAndExecute(mock.Anything, mock.MatchedBy(
		func(initCtx *flowexec.FlowInitContext) bool {
			capturedAuthReqID = initCtx.SharedRuntimeData[flowcm.RuntimeKeyAuthorizationRequestID]
			return capturedAuthReqID != ""
		})).Return(&flowexec.FlowStep{ExecutionID: "exec-1", Status: providers.FlowStatusIncomplete}, nil)
	suite.mockStore.EXPECT().Add(mock.Anything, mock.MatchedBy(func(r *CIBAAuthRequest) bool {
		return r.AuthReqID == capturedAuthReqID
	})).Return(nil)

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "alice",
		Scope:     "openid",
	}, suite.oauthApp)

	suite.Nil(cibaErr)
	suite.Equal(capturedAuthReqID, resp.AuthReqID)
}

func (suite *CIBAServiceTestSuite) TestInitiate_SharesOnlyWhatTheCalledFlowReads() {
	suite.mockFlowExec.EXPECT().InitiateAndExecute(mock.Anything, mock.MatchedBy(
		func(initCtx *flowexec.FlowInitContext) bool {
			shared := initCtx.SharedRuntimeData
			for _, key := range []string{
				flowcm.RuntimeKeyAuthorizationRequestID,
				flowcm.RuntimeKeyBindingMessage,
				flowcm.RuntimeKeyUserAttributesCacheTTLSeconds,
			} {
				if shared[key] == "" {
					return false
				}
			}
			_, essentialPresent := shared[flowcm.RuntimeKeyRequiredEssentialAttributes]
			_, optionalPresent := shared[flowcm.RuntimeKeyRequiredOptionalAttributes]
			_, clientIDShared := shared[flowcm.RuntimeKeyClientID]
			return initCtx.FlowType == string(providers.FlowTypeCIBA) &&
				shared[flowcm.RuntimeKeyCallbackType] == string(providers.GrantTypeCIBA) &&
				shared[flowcm.RuntimeKeyForceConsentReprompt] == "true" &&
				essentialPresent && optionalPresent && !clientIDShared &&
				initCtx.RuntimeData[flowcm.RuntimeKeyClientID] != ""
		})).Return(&flowexec.FlowStep{ExecutionID: "exec-1", Status: providers.FlowStatusIncomplete}, nil)
	suite.mockStore.EXPECT().Add(mock.Anything, mock.Anything).Return(nil)

	_, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "alice",
		Scope:     "openid",
	}, suite.oauthApp)

	suite.Nil(cibaErr)
}

func (suite *CIBAServiceTestSuite) TestInitiate_LoginHintInInitialInputs() {
	suite.mockFlowExec.EXPECT().InitiateAndExecute(mock.Anything, mock.MatchedBy(
		func(initCtx *flowexec.FlowInitContext) bool {
			return initCtx.InitialInputs[oauth2const.RequestParamLoginHint] == "alice"
		})).Return(&flowexec.FlowStep{ExecutionID: "exec-1", Status: providers.FlowStatusIncomplete}, nil)
	suite.expectStoreAddSuccess()

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "alice",
		Scope:     "openid",
	}, suite.oauthApp)

	suite.Nil(cibaErr)
	suite.NotNil(resp)
}

func (suite *CIBAServiceTestSuite) TestInitiate_ACRValuesPassedToRuntime() {
	suite.mockFlowExec.EXPECT().InitiateAndExecute(mock.Anything, mock.MatchedBy(
		func(initCtx *flowexec.FlowInitContext) bool {
			return initCtx.SharedRuntimeData[flowcm.RuntimeKeyRequestedAuthClasses] == "urn:acr:silver"
		})).Return(&flowexec.FlowStep{ExecutionID: "exec-1", Status: providers.FlowStatusIncomplete}, nil)
	suite.expectStoreAddSuccess()

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "alice",
		Scope:     "openid",
		ACRValues: "urn:acr:silver",
	}, suite.oauthApp)

	suite.Nil(cibaErr)
	suite.NotNil(resp)
}

func (suite *CIBAServiceTestSuite) TestInitiate_ACRValuesOmittedFromRuntimeWhenEmpty() {
	suite.mockFlowExec.EXPECT().InitiateAndExecute(mock.Anything, mock.MatchedBy(
		func(initCtx *flowexec.FlowInitContext) bool {
			_, present := initCtx.SharedRuntimeData[flowcm.RuntimeKeyRequestedAuthClasses]
			return !present
		})).Return(&flowexec.FlowStep{ExecutionID: "exec-1", Status: providers.FlowStatusIncomplete}, nil)
	suite.expectStoreAddSuccess()

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "alice",
		Scope:     "openid",
	}, suite.oauthApp)

	suite.Nil(cibaErr)
	suite.NotNil(resp)
}

func (suite *CIBAServiceTestSuite) TestInitiate_ForceConsentRepromptAlwaysSet() {
	suite.mockFlowExec.EXPECT().InitiateAndExecute(mock.Anything, mock.MatchedBy(
		func(initCtx *flowexec.FlowInitContext) bool {
			return initCtx.SharedRuntimeData[flowcm.RuntimeKeyForceConsentReprompt] == "true"
		})).Return(&flowexec.FlowStep{ExecutionID: "exec-1", Status: providers.FlowStatusIncomplete}, nil)
	suite.expectStoreAddSuccess()

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "alice",
		Scope:     "openid",
	}, suite.oauthApp)

	suite.Nil(cibaErr)
	suite.NotNil(resp)
}

func (suite *CIBAServiceTestSuite) TestInitiate_SharesInitiatingClientWithTheCalledFlowOnly() {
	suite.mockFlowExec.EXPECT().InitiateAndExecute(mock.Anything, mock.MatchedBy(
		func(initCtx *flowexec.FlowInitContext) bool {
			_, ipInRuntime := initCtx.RuntimeData[flowcm.RuntimeKeyInitiatorClientIP]
			_, agentInRuntime := initCtx.RuntimeData[flowcm.RuntimeKeyInitiatorUserAgent]
			return !ipInRuntime && !agentInRuntime &&
				initCtx.SharedRuntimeData[flowcm.RuntimeKeyInitiatorClientIP] == "203.0.113.30" &&
				initCtx.SharedRuntimeData[flowcm.RuntimeKeyInitiatorUserAgent] == "smart-tv/1.0"
		})).Return(&flowexec.FlowStep{ExecutionID: "exec-1", Status: providers.FlowStatusIncomplete}, nil)
	suite.expectStoreAddSuccess()
	ctx := sysContext.WithRequestMetadata(context.Background(),
		sysContext.RequestMetadata{ClientIP: "203.0.113.30", UserAgent: "smart-tv/1.0"})

	resp, cibaErr := suite.service.InitiateBackchannelAuth(ctx, &BackchannelAuthRequest{
		LoginHint: "alice",
		Scope:     "openid",
	}, suite.oauthApp)

	suite.Nil(cibaErr)
	suite.NotNil(resp)
}

func (suite *CIBAServiceTestSuite) TestInitiate_StripsStandardScopesFromRuntime() {
	suite.expectDefaultResourceServer("rs-1", "https://default.example.com")
	suite.mockFlowExec.EXPECT().InitiateAndExecute(mock.Anything, mock.MatchedBy(
		func(initCtx *flowexec.FlowInitContext) bool {
			perms := strings.Fields(initCtx.SharedRuntimeData[flowcm.RuntimeKeyRequestedPermissions])
			return len(perms) == 2 &&
				slices.Contains(perms, "read") && slices.Contains(perms, "write") &&
				!slices.Contains(perms, "openid") && !slices.Contains(perms, "profile") &&
				!slices.Contains(perms, "email")
		})).Return(&flowexec.FlowStep{ExecutionID: "exec-1", Status: providers.FlowStatusIncomplete}, nil)
	suite.mockStore.EXPECT().Add(mock.Anything, mock.MatchedBy(func(r *CIBAAuthRequest) bool {
		return r.StandardScopes == "openid profile email"
	})).Return(nil)

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "alice",
		Scope:     "openid profile email read write",
	}, suite.oauthApp)

	suite.Nil(cibaErr)
	suite.NotNil(resp)
}

func (suite *CIBAServiceTestSuite) TestInitiate_ExplicitResourceBindsAndDownscopes() {
	suite.mockResourceSvc.EXPECT().GetResourceServerByIdentifier(mock.Anything, "https://api.example.com").
		Return(&providers.ResourceServer{ID: "rs-1", Identifier: "https://api.example.com"}, nil)
	suite.mockResourceSvc.EXPECT().ValidatePermissions(mock.Anything, "rs-1", mock.Anything).
		Return([]string{}, nil)
	suite.expectFlowInitiateSuccess()

	var stored *CIBAAuthRequest
	suite.mockStore.EXPECT().Add(mock.Anything, mock.MatchedBy(func(r *CIBAAuthRequest) bool {
		stored = r
		return true
	})).Return(nil)

	_, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "alice",
		Scope:     "openid read:things",
		Resources: []string{"https://api.example.com"},
	}, suite.oauthApp)

	suite.Nil(cibaErr)
	suite.Equal([]string{"https://api.example.com"}, stored.Resources)
}

func (suite *CIBAServiceTestSuite) TestInitiate_SetsResourceServerIDInSharedRuntimeData() {
	suite.mockResourceSvc.EXPECT().GetResourceServerByIdentifier(mock.Anything, "https://api.example.com").
		Return(&providers.ResourceServer{ID: "rs-1", Identifier: "https://api.example.com"}, nil)
	suite.mockResourceSvc.EXPECT().ValidatePermissions(mock.Anything, "rs-1", mock.Anything).
		Return([]string{}, nil)
	suite.mockFlowExec.EXPECT().InitiateAndExecute(mock.Anything, mock.MatchedBy(
		func(initCtx *flowexec.FlowInitContext) bool {
			return initCtx.SharedRuntimeData[flowcm.RuntimeKeyResourceServerIdentifier] == "https://api.example.com"
		})).Return(&flowexec.FlowStep{ExecutionID: "exec-1", Status: providers.FlowStatusIncomplete}, nil)
	suite.expectStoreAddSuccess()

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "alice",
		Scope:     "openid read:things",
		Resources: []string{"https://api.example.com"},
	}, suite.oauthApp)

	suite.Nil(cibaErr)
	suite.NotNil(resp)
}

func (suite *CIBAServiceTestSuite) TestInitiate_OIDCOnlyLeavesResourceServerIDEmpty() {
	suite.mockFlowExec.EXPECT().InitiateAndExecute(mock.Anything, mock.MatchedBy(
		func(initCtx *flowexec.FlowInitContext) bool {
			return initCtx.SharedRuntimeData[flowcm.RuntimeKeyResourceServerIdentifier] == ""
		})).Return(&flowexec.FlowStep{ExecutionID: "exec-1", Status: providers.FlowStatusIncomplete}, nil)
	suite.expectStoreAddSuccess()

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "alice",
		Scope:     "openid profile",
	}, suite.oauthApp)

	suite.Nil(cibaErr)
	suite.NotNil(resp)
}

func (suite *CIBAServiceTestSuite) TestInitiate_MissingResourceWithPermissionUsesDefault() {
	suite.expectDefaultResourceServer("rs-1", "https://default.example.com")
	suite.expectFlowInitiateSuccess()

	var stored *CIBAAuthRequest
	suite.mockStore.EXPECT().Add(mock.Anything, mock.MatchedBy(func(r *CIBAAuthRequest) bool {
		stored = r
		return true
	})).Return(nil)

	_, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "alice",
		Scope:     "openid read:things",
	}, suite.oauthApp)

	suite.Nil(cibaErr)
	suite.Equal([]string{"https://default.example.com"}, stored.Resources)
}

func (suite *CIBAServiceTestSuite) TestInitiate_MissingResourceNoDefaultRejects() {
	suite.mockResourceSvc.EXPECT().GetResourceServerByIdentifier(mock.Anything, "").
		Return(nil, &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "RES-1003"})

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "alice",
		Scope:     "openid read:things",
	}, suite.oauthApp)

	suite.Nil(resp)
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorInvalidTarget, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestInitiate_UnknownResourceRejects() {
	suite.mockResourceSvc.EXPECT().GetResourceServerByIdentifier(mock.Anything, "https://nope.example.com").
		Return(nil, &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "RS-1001"})

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "alice",
		Scope:     "openid read:things",
		Resources: []string{"https://nope.example.com"},
	}, suite.oauthApp)

	suite.Nil(resp)
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorInvalidTarget, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestInitiate_MultipleResourcesRejected() {
	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "alice",
		Scope:     "openid read:things",
		Resources: []string{"https://a.example.com", "https://a.example.com"},
	}, suite.oauthApp)

	suite.Nil(resp)
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorInvalidTarget, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestInitiate_OIDCOnlyNoResourceUnbound() {
	suite.expectFlowInitiateSuccess()

	var stored *CIBAAuthRequest
	suite.mockStore.EXPECT().Add(mock.Anything, mock.MatchedBy(func(r *CIBAAuthRequest) bool {
		stored = r
		return true
	})).Return(nil)

	_, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "alice",
		Scope:     "openid profile",
	}, suite.oauthApp)

	suite.Nil(cibaErr)
	suite.Empty(stored.Resources)
}

func (suite *CIBAServiceTestSuite) TestInitiate_InjectsRequiredAttributes() {
	app := &providers.OAuthClient{
		ID:         "app-1",
		ClientID:   "client-1",
		GrantTypes: []providers.GrantType{providers.GrantTypeCIBA},
		Token: &providers.OAuthTokenConfig{
			AccessToken: &providers.AccessTokenConfig{
				UserConfig: &providers.AccessTokenSubConfig{
					Attributes: []string{"email", "given_name", "family_name", "name"},
				},
			},
		},
		UserInfo: &providers.UserInfoConfig{
			UserAttributes: []string{"email", "given_name", "family_name", "name"},
		},
	}

	suite.mockFlowExec.EXPECT().InitiateAndExecute(mock.Anything, mock.AnythingOfType("*flowexec.FlowInitContext")).
		Run(func(_ context.Context, initCtx *flowexec.FlowInitContext) {
			suite.Empty(strings.Fields(initCtx.SharedRuntimeData[flowcm.RuntimeKeyRequiredEssentialAttributes]))
			suite.ElementsMatch([]string{"email", "given_name", "family_name", "name"},
				strings.Fields(initCtx.SharedRuntimeData[flowcm.RuntimeKeyRequiredOptionalAttributes]))
		}).Return(&flowexec.FlowStep{ExecutionID: "exec-1", Status: providers.FlowStatusIncomplete}, nil)
	suite.mockStore.EXPECT().Add(mock.Anything, mock.Anything).Return(nil)

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "alice",
		Scope:     "openid profile email",
	}, app)

	suite.Nil(cibaErr)
	suite.NotNil(resp)
}

func (suite *CIBAServiceTestSuite) TestInitiate_RequestedExpiryClamped() {
	suite.expectFlowInitiateSuccess()
	suite.expectStoreAddSuccess()

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint:       "alice",
		Scope:           "openid",
		RequestedExpiry: "100000",
	}, suite.oauthApp)

	suite.Nil(cibaErr)
	suite.Equal(int64(oauth2const.CIBAMaxExpiresInSeconds), resp.ExpiresIn)
}

func (suite *CIBAServiceTestSuite) TestInitiate_UnauthorizedClient() {
	app := &providers.OAuthClient{
		ID:         "app-1",
		ClientID:   "client-1",
		GrantTypes: []providers.GrantType{providers.GrantTypeAuthorizationCode},
	}
	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "alice",
		Scope:     "openid",
	}, app)

	suite.Nil(resp)
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorUnauthorizedClient, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestInitiate_PublicClientRefused() {
	app := &providers.OAuthClient{
		ID:                      "app-1",
		ClientID:                "client-1",
		GrantTypes:              []providers.GrantType{providers.GrantTypeAuthorizationCode, providers.GrantTypeCIBA},
		PublicClient:            true,
		TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodNone,
	}
	// The refusal comes before the request is validated, so a request without a hint is refused the same way.
	cases := []struct {
		name    string
		request *BackchannelAuthRequest
	}{
		{"with login hint", &BackchannelAuthRequest{LoginHint: "alice", Scope: "openid"}},
		{"without login hint", &BackchannelAuthRequest{Scope: "openid"}},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), tc.request, app)

			suite.Nil(resp)
			suite.Require().NotNil(cibaErr)
			suite.Equal(oauth2const.ErrorInvalidClient, cibaErr.Code)
		})
	}
}

func (suite *CIBAServiceTestSuite) TestInitiate_AuthenticatingClientMethodsAccepted() {
	methods := []providers.TokenEndpointAuthMethod{
		providers.TokenEndpointAuthMethodClientSecretBasic,
		providers.TokenEndpointAuthMethodClientSecretPost,
		providers.TokenEndpointAuthMethodPrivateKeyJWT,
	}
	for _, method := range methods {
		suite.Run(string(method), func() {
			suite.oauthApp.TokenEndpointAuthMethod = method
			suite.expectFlowInitiateSuccess()
			suite.expectStoreAddSuccess()

			resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
				LoginHint: "alice",
				Scope:     "openid",
			}, suite.oauthApp)

			suite.Nil(cibaErr)
			suite.NotNil(resp)
		})
	}
}

func (suite *CIBAServiceTestSuite) TestInitiate_MissingLoginHint() {
	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		Scope: "openid",
	}, suite.oauthApp)

	suite.Nil(resp)
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorInvalidRequest, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestInitiate_MissingScope() {
	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "alice",
	}, suite.oauthApp)

	suite.Nil(resp)
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorInvalidRequest, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestInitiate_ScopeMissingOpenID() {
	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "alice",
		Scope:     "profile",
	}, suite.oauthApp)

	suite.Nil(resp)
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorInvalidScope, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestInitiate_BindingMessageTooLong() {
	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint:      "alice",
		Scope:          "openid",
		BindingMessage: strings.Repeat("a", cibaMaxBindingMessageLength+1),
	}, suite.oauthApp)

	suite.Nil(resp)
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorInvalidBindingMessage, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestInitiate_BindingMessageNonPrintable() {
	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint:      "alice",
		Scope:          "openid",
		BindingMessage: "bad\x07message",
	}, suite.oauthApp)

	suite.Nil(resp)
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorInvalidBindingMessage, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestInitiate_FlowInitiationFails() {
	suite.mockFlowExec.EXPECT().InitiateAndExecute(mock.Anything, mock.Anything).Return(nil,
		&tidcommon.ServiceError{Code: "FLOW-1"})

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "alice",
		Scope:     "openid",
	}, suite.oauthApp)

	suite.Nil(resp)
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorServerError, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestInitiate_FlowErrorMapsToUnknownUser() {
	suite.mockFlowExec.EXPECT().InitiateAndExecute(mock.Anything, mock.Anything).Return(
		&flowexec.FlowStep{Status: providers.FlowStatusError, Error: &tidcommon.ServiceError{
			Code:  executor.ErrEntityNotFound.Code,
			Error: tidcommon.I18nMessage{DefaultValue: "The user could not be found"},
		}}, nil)

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "ghost",
		Scope:     "openid",
	}, suite.oauthApp)

	suite.Nil(resp)
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorUnknownUserID, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestInitiate_FlowErrorAmbiguousUserMapsToUnknownUser() {
	suite.mockFlowExec.EXPECT().InitiateAndExecute(mock.Anything, mock.Anything).Return(
		&flowexec.FlowStep{Status: providers.FlowStatusError, Error: &tidcommon.ServiceError{
			Code:  executor.ErrAmbiguousEntityIdentity.Code,
			Error: tidcommon.I18nMessage{DefaultValue: "Ambiguous user identity"},
		}}, nil)

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "common",
		Scope:     "openid",
	}, suite.oauthApp)

	suite.Nil(resp)
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorUnknownUserID, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestInitiate_FlowErrorGenericMapsToServerError() {
	suite.mockFlowExec.EXPECT().InitiateAndExecute(mock.Anything, mock.Anything).Return(
		&flowexec.FlowStep{Status: providers.FlowStatusError, Error: &tidcommon.ServiceError{
			Error: tidcommon.I18nMessage{DefaultValue: "something else"},
		}}, nil)

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "alice",
		Scope:     "openid",
	}, suite.oauthApp)

	suite.Nil(resp)
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorServerError, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestInitiate_StorePersistenceFails() {
	suite.expectFlowInitiateSuccess()
	suite.mockStore.EXPECT().Add(mock.Anything, mock.Anything).Return(errors.New("db error"))

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "alice",
		Scope:     "openid",
	}, suite.oauthApp)

	suite.Nil(resp)
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorServerError, cibaErr.Code)
}

// -------------------------------------------------------------------
// resolveExpiresIn tests
// -------------------------------------------------------------------

func (suite *CIBAServiceTestSuite) TestResolveExpiresIn_Empty() {
	suite.Equal(int64(oauth2const.CIBADefaultExpiresInSeconds), resolveExpiresIn(""))
}

func (suite *CIBAServiceTestSuite) TestResolveExpiresIn_InvalidString() {
	suite.Equal(int64(oauth2const.CIBADefaultExpiresInSeconds), resolveExpiresIn("not-a-number"))
}

func (suite *CIBAServiceTestSuite) TestResolveExpiresIn_NegativeValue() {
	suite.Equal(int64(oauth2const.CIBADefaultExpiresInSeconds), resolveExpiresIn("-1"))
}

func (suite *CIBAServiceTestSuite) TestResolveExpiresIn_ZeroValue() {
	suite.Equal(int64(oauth2const.CIBADefaultExpiresInSeconds), resolveExpiresIn("0"))
}

func (suite *CIBAServiceTestSuite) TestResolveExpiresIn_ValidWithinBounds() {
	suite.Equal(int64(60), resolveExpiresIn("60"))
}

func (suite *CIBAServiceTestSuite) TestResolveExpiresIn_ExceedsMax() {
	suite.Equal(int64(oauth2const.CIBAMaxExpiresInSeconds), resolveExpiresIn("999999"))
}

func (suite *CIBAServiceTestSuite) TestResolveExpiresIn_WithWhitespace() {
	suite.Equal(int64(30), resolveExpiresIn("  30  "))
}

// -------------------------------------------------------------------
// resolveExpectedAudience tests
// -------------------------------------------------------------------

func (suite *CIBAServiceTestSuite) TestResolveExpectedAudience_NilApp() {
	suite.mockInboundClient.EXPECT().GetOAuthClientByClientID(mock.Anything, "client-1").
		Return(nil, nil)

	assertion := buildTestAssertion(map[string]interface{}{
		"sub":                      testUserID,
		"authorization_request_id": "auth-req-1",
		"iat":                      float64(time.Now().Unix()),
	})
	suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(suite.pendingRecord(), nil)
	suite.mockJWTService.EXPECT().VerifyJWT(mock.Anything, assertion, "", "").Return(nil)
	suite.mockStore.EXPECT().MarkAuthenticated(mock.Anything, "auth-req-1", mock.MatchedBy(func(a *CIBAApproval) bool {
		return a.UserID == testUserID && a.AttributeCacheID == "" && a.CompletedACR == "" && a.SessionID == ""
	})).Return(nil)

	cibaErr := suite.service.HandleCallback(context.Background(), "auth-req-1", assertion)
	suite.Nil(cibaErr)
}

// A held application refuses the callback before the assertion is verified or the request changes.
func (suite *CIBAServiceTestSuite) TestResolveExpectedAudience_HeldApplicationRefusesTheCallback() {
	suite.mockInboundClient.EXPECT().GetOAuthClientByClientID(mock.Anything, "client-1").
		Return(suite.oauthApp, nil).Once()
	governance := identitygovernanceprovidermock.NewIdentityGovernanceProviderMock(suite.T())
	governance.EXPECT().EvaluateAccess(mock.Anything, "app-1", providers.AccessPlaneApplication,
		providers.AuthenticationMethod("")).Return(providers.AccessDecision{
		Reason: providers.AccessRefusalReasonSuspended}, nil)
	suite.service.(*cibaService).governance = governance
	suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(suite.pendingRecord(), nil)
	assertion := buildTestAssertion(map[string]interface{}{
		"sub":                      testUserID,
		"authorization_request_id": "auth-req-1",
		"iat":                      float64(time.Now().Unix()),
	})

	cibaErr := suite.service.HandleCallback(context.Background(), "auth-req-1", assertion)

	suite.Require().NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorUnauthorizedClient, cibaErr.Code)
	suite.mockJWTService.AssertNotCalled(suite.T(), "VerifyJWT", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything)
}

func (suite *CIBAServiceTestSuite) TestResolveExpectedAudience_GovernanceFaultIsAServerError() {
	suite.mockInboundClient.EXPECT().GetOAuthClientByClientID(mock.Anything, "client-1").
		Return(suite.oauthApp, nil).Once()
	governance := identitygovernanceprovidermock.NewIdentityGovernanceProviderMock(suite.T())
	governance.EXPECT().EvaluateAccess(mock.Anything, "app-1", providers.AccessPlaneApplication,
		providers.AuthenticationMethod("")).Return(providers.AccessDecision{}, &tidcommon.InternalServerError)
	suite.service.(*cibaService).governance = governance

	aud, cibaErr := suite.service.(*cibaService).resolveExpectedAudience(context.Background(), "client-1")

	suite.Empty(aud)
	suite.Require().NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorServerError, cibaErr.Code)
}

// -------------------------------------------------------------------
// getRequiredOptionalAttributes tests
// -------------------------------------------------------------------

func (suite *CIBAServiceTestSuite) TestGetRequiredOptionalAttributes_NilApp() {
	suite.Empty(getRequiredOptionalAttributes([]string{"openid", "profile"}, nil))
}

func (suite *CIBAServiceTestSuite) TestGetRequiredOptionalAttributes_AccessTokenAttributesOnly() {
	app := &providers.OAuthClient{
		Token: &providers.OAuthTokenConfig{
			AccessToken: &providers.AccessTokenConfig{
				UserConfig: &providers.AccessTokenSubConfig{Attributes: []string{"user_id", "role"}},
			},
		},
	}
	suite.ElementsMatch([]string{"user_id", "role"}, strings.Fields(getRequiredOptionalAttributes([]string{}, app)))
}

func (suite *CIBAServiceTestSuite) TestGetRequiredOptionalAttributes_ScopeDerivedFilteredByUserInfo() {
	app := &providers.OAuthClient{
		ScopeClaims: map[string][]string{
			"openid":  {"sub"},
			"email":   {"email", "email_verified"},
			"profile": {"name", "picture"},
		},
		Token: &providers.OAuthTokenConfig{
			AccessToken: &providers.AccessTokenConfig{
				UserConfig: &providers.AccessTokenSubConfig{Attributes: []string{"user_id"}},
			},
		},
		UserInfo: &providers.UserInfoConfig{
			UserAttributes: []string{"email", "name"},
		},
	}
	optional := getRequiredOptionalAttributes([]string{"openid", "email", "profile"}, app)
	suite.ElementsMatch([]string{"user_id", "email", "name"}, strings.Fields(optional))
}

func (suite *CIBAServiceTestSuite) TestGetRequiredOptionalAttributes_ScopeDerivedFromIDTokenAllowList() {
	// Regression: a scope attribute allow-listed only for the ID token (and not for UserInfo) must
	// still be resolved and cached so the CIBA-issued ID token can surface it.
	app := &providers.OAuthClient{
		ScopeClaims: map[string][]string{"openid": {"sub"}, "email": {"email", "email_verified"}},
		Token: &providers.OAuthTokenConfig{
			IDToken: &providers.IDTokenConfig{
				UserAttributes: []string{"email", "email_verified"},
			},
		},
	}
	optional := getRequiredOptionalAttributes([]string{"openid", "email"}, app)
	suite.ElementsMatch([]string{"email", "email_verified"}, strings.Fields(optional))
}

func (suite *CIBAServiceTestSuite) TestGetRequiredOptionalAttributes_ScopeDerivedSkippedWithoutOpenID() {
	app := &providers.OAuthClient{
		UserInfo: &providers.UserInfoConfig{
			UserAttributes: []string{"email", "name"},
		},
	}
	suite.Empty(getRequiredOptionalAttributes([]string{"profile", "email"}, app))
}

func (suite *CIBAServiceTestSuite) TestGetRequiredOptionalAttributes_UsesAppScopeClaimsMapping() {
	app := &providers.OAuthClient{
		UserInfo: &providers.UserInfoConfig{
			UserAttributes: []string{"custom_attr"},
		},
		ScopeClaims: map[string][]string{
			"profile": {"custom_attr"},
		},
	}
	suite.ElementsMatch([]string{"custom_attr"},
		strings.Fields(getRequiredOptionalAttributes([]string{"openid", "profile"}, app)))
}

// -------------------------------------------------------------------
// HandleCallback tests
// -------------------------------------------------------------------

func (suite *CIBAServiceTestSuite) expectAudienceResolution() {
	suite.mockInboundClient.EXPECT().GetOAuthClientByClientID(mock.Anything, "client-1").
		Return(&providers.OAuthClient{ID: "app-1", ClientID: "client-1"}, nil)
}

func (suite *CIBAServiceTestSuite) pendingRecord() *CIBAAuthRequest {
	return &CIBAAuthRequest{
		AuthReqID:  "auth-req-1",
		ClientID:   "client-1",
		State:      CIBAStatePending,
		ExpiryTime: time.Now().Add(2 * time.Minute),
	}
}

func (suite *CIBAServiceTestSuite) TestCallback_Success() {
	iat := time.Now().Unix()
	assertion := buildTestAssertion(map[string]interface{}{
		"sub":                      testUserID,
		"aci":                      "cache-1",
		"completed_auth_class":     "urn:acr:pwd",
		"authorization_request_id": "auth-req-1",
		"iat":                      float64(iat),
	})
	suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(suite.pendingRecord(), nil)
	suite.expectAudienceResolution()
	suite.mockJWTService.EXPECT().VerifyJWT(mock.Anything, assertion, "app-1", "").Return(nil)
	suite.mockStore.EXPECT().MarkAuthenticated(mock.Anything, "auth-req-1", mock.MatchedBy(func(a *CIBAApproval) bool {
		return a.UserID == testUserID && a.AttributeCacheID == testAttributeCacheID &&
			a.CompletedACR == "urn:acr:pwd" && a.SessionID == "" && a.AuthTime.Unix() == iat
	})).Return(nil)

	cibaErr := suite.service.HandleCallback(context.Background(), "auth-req-1", assertion)
	suite.Nil(cibaErr)
}

// The assertion's session and token family are recorded so the tokens issued for this request carry them.
func (suite *CIBAServiceTestSuite) TestCallback_RecordsSessionAndTokenFamily() {
	assertion := buildTestAssertion(map[string]interface{}{
		"sub":                      testUserID,
		"aci":                      "cache-1",
		"sid":                      "sess-1",
		"tfid":                     "tfid-1",
		"authorization_request_id": "auth-req-1",
	})
	suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(suite.pendingRecord(), nil)
	suite.expectAudienceResolution()
	suite.mockJWTService.EXPECT().VerifyJWT(mock.Anything, assertion, "app-1", "").Return(nil)
	suite.mockStore.EXPECT().MarkAuthenticated(mock.Anything, "auth-req-1", mock.MatchedBy(func(a *CIBAApproval) bool {
		return a.UserID == testUserID && a.AttributeCacheID == testAttributeCacheID && a.CompletedACR == "" &&
			a.SessionID == "sess-1" && a.TokenFamilyID == "tfid-1"
	})).Return(nil)

	cibaErr := suite.service.HandleCallback(context.Background(), "auth-req-1", assertion)
	suite.Nil(cibaErr)
}

func (suite *CIBAServiceTestSuite) TestCallback_GivesALoginWithoutASessionItsOwnTokenFamily() {
	assertion := buildTestAssertion(map[string]interface{}{
		"sub":                      testUserID,
		"authorization_request_id": "auth-req-1",
	})
	suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(suite.pendingRecord(), nil)
	suite.expectAudienceResolution()
	suite.mockJWTService.EXPECT().VerifyJWT(mock.Anything, assertion, "app-1", "").Return(nil)
	suite.mockStore.EXPECT().MarkAuthenticated(mock.Anything, "auth-req-1", mock.MatchedBy(func(a *CIBAApproval) bool {
		return a.UserID == testUserID && a.AttributeCacheID == "" && a.CompletedACR == "" && a.SessionID == "" &&
			a.TokenFamilyID != ""
	})).Return(nil)

	cibaErr := suite.service.HandleCallback(context.Background(), "auth-req-1", assertion)
	suite.Nil(cibaErr)
}

// The authenticated entity's resource ID and category are recorded, so the token issued for the
// request names its subject without resolving it again.
func (suite *CIBAServiceTestSuite) TestCallback_RecordsSubjectIdentity() {
	assertion := buildTestAssertion(map[string]interface{}{
		"sub":                      testUserID,
		"sub_id":                   "entity-1",
		"sub_type":                 "user",
		"aci":                      "cache-1",
		"authorization_request_id": "auth-req-1",
	})
	suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(suite.pendingRecord(), nil)
	suite.expectAudienceResolution()
	suite.mockJWTService.EXPECT().VerifyJWT(mock.Anything, assertion, "app-1", "").Return(nil)
	suite.mockStore.EXPECT().MarkAuthenticated(mock.Anything, "auth-req-1", mock.MatchedBy(func(a *CIBAApproval) bool {
		return a.UserID == testUserID && a.SubjectID == "entity-1" && a.SubjectCategory == "user" &&
			a.AttributeCacheID == testAttributeCacheID && a.CompletedACR == "" && a.SessionID == ""
	})).Return(nil)

	cibaErr := suite.service.HandleCallback(context.Background(), "auth-req-1", assertion)
	suite.Nil(cibaErr)
}

func (suite *CIBAServiceTestSuite) TestCallback_SubMissing() {
	assertion := buildTestAssertion(map[string]interface{}{
		"aci":                      "cache-1",
		"authorization_request_id": "auth-req-1",
		"iat":                      float64(time.Now().Unix()),
	})
	suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(suite.pendingRecord(), nil)
	suite.expectAudienceResolution()
	suite.mockJWTService.EXPECT().VerifyJWT(mock.Anything, assertion, "app-1", "").Return(nil)

	cibaErr := suite.service.HandleCallback(context.Background(), "auth-req-1", assertion)
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorAccessDenied, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestCallback_BindingMismatch() {
	assertion := buildTestAssertion(map[string]interface{}{
		"sub":                      testUserID,
		"aci":                      "cache-1",
		"authorization_request_id": "other-req",
		"iat":                      float64(time.Now().Unix()),
	})
	suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(suite.pendingRecord(), nil)
	suite.expectAudienceResolution()
	suite.mockJWTService.EXPECT().VerifyJWT(mock.Anything, assertion, "app-1", "").Return(nil)

	cibaErr := suite.service.HandleCallback(context.Background(), "auth-req-1", assertion)
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorAccessDenied, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestCallback_BindingClaimMissing() {
	assertion := buildTestAssertion(map[string]interface{}{
		"sub": testUserID,
		"aci": "cache-1",
		"iat": float64(time.Now().Unix()),
	})
	suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(suite.pendingRecord(), nil)
	suite.expectAudienceResolution()
	suite.mockJWTService.EXPECT().VerifyJWT(mock.Anything, assertion, "app-1", "").Return(nil)

	cibaErr := suite.service.HandleCallback(context.Background(), "auth-req-1", assertion)
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorAccessDenied, cibaErr.Code)
}

// A failed client lookup refuses the callback, since the client's governance cannot be checked.
func (suite *CIBAServiceTestSuite) TestCallback_AudienceResolutionFailureIsAServerError() {
	assertion := buildTestAssertion(map[string]interface{}{
		"sub":                      testUserID,
		"aci":                      "cache-1",
		"authorization_request_id": "auth-req-1",
		"iat":                      float64(time.Now().Unix()),
	})
	suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(suite.pendingRecord(), nil)
	suite.mockInboundClient.EXPECT().GetOAuthClientByClientID(mock.Anything, "client-1").
		Return(nil, errors.New("lookup failed"))

	cibaErr := suite.service.HandleCallback(context.Background(), "auth-req-1", assertion)

	suite.Require().NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorServerError, cibaErr.Code)
	suite.mockJWTService.AssertNotCalled(suite.T(), "VerifyJWT", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything)
	suite.mockStore.AssertNotCalled(suite.T(), "MarkAuthenticated", mock.Anything, mock.Anything, mock.Anything)
}

// With server errors reported, a failed client lookup also fails the request, so the polling client
// gets server_error instead of waiting for expiry. The assertion must verify without the audience and
// be bound to the request.
func (suite *CIBAServiceTestSuite) TestCallback_AudienceResolutionFailureFailsTheRequest() {
	cases := []struct {
		name      string
		boundTo   string
		reporting bool
		verified  bool
		fails     bool
	}{
		{name: "verified", boundTo: "auth-req-1", reporting: true, verified: true, fails: true},
		{name: "unverified", boundTo: "auth-req-1", reporting: true, verified: false, fails: false},
		{name: "bound to another request", boundTo: "auth-req-2", reporting: true, verified: true, fails: false},
		{name: "server errors not reported", boundTo: "auth-req-1", reporting: false, fails: false},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			suite.SetupTest()
			assertion := buildErrorAssertion(tc.boundTo, flowcm.FlowErrorTypeServer, "flow failed")
			suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(suite.pendingRecord(), nil)
			suite.mockInboundClient.EXPECT().GetOAuthClientByClientID(mock.Anything, "client-1").
				Return(nil, errors.New("lookup failed"))
			if tc.reporting {
				if tc.verified {
					suite.mockJWTService.EXPECT().VerifyJWT(mock.Anything, assertion, "", "").Return(nil)
				} else {
					suite.mockJWTService.EXPECT().VerifyJWT(mock.Anything, assertion, "", "").
						Return(&jwt.ErrorInvalidTokenSignature)
				}
			}
			if tc.fails {
				suite.mockStore.EXPECT().UpdateState(mock.Anything, "auth-req-1", CIBAStateFailed).Return(nil)
			}

			cibaErr := suite.serviceWithServerErrorReporting(tc.reporting).
				HandleCallback(context.Background(), "auth-req-1", assertion)

			suite.Require().NotNil(cibaErr)
			suite.Equal(oauth2const.ErrorServerError, cibaErr.Code)
			if !tc.fails {
				suite.mockStore.AssertNotCalled(suite.T(), "UpdateState", mock.Anything, mock.Anything, mock.Anything)
			}
		})
	}
}

func (suite *CIBAServiceTestSuite) TestCallback_MissingParams() {
	cibaErr := suite.service.HandleCallback(context.Background(), "", "assertion")
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorInvalidRequest, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestCallback_RequestNotFound() {
	suite.mockStore.EXPECT().GetByID(mock.Anything, "missing").Return(nil, ErrCIBARequestNotFound)

	cibaErr := suite.service.HandleCallback(context.Background(), "missing", "assertion")
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorInvalidRequest, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestCallback_NotPending() {
	suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(&CIBAAuthRequest{
		AuthReqID:  "auth-req-1",
		State:      CIBAStateConsumed,
		ExpiryTime: time.Now().Add(2 * time.Minute),
	}, nil)

	cibaErr := suite.service.HandleCallback(context.Background(), "auth-req-1", "assertion")
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorInvalidRequest, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestCallback_Expired() {
	suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(&CIBAAuthRequest{
		AuthReqID:  "auth-req-1",
		State:      CIBAStatePending,
		ExpiryTime: time.Now().Add(-1 * time.Minute),
	}, nil)

	cibaErr := suite.service.HandleCallback(context.Background(), "auth-req-1", "assertion")
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorExpiredToken, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestCallback_BadSignature() {
	suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(&CIBAAuthRequest{
		AuthReqID:  "auth-req-1",
		ClientID:   "client-1",
		State:      CIBAStatePending,
		ExpiryTime: time.Now().Add(2 * time.Minute),
	}, nil)
	suite.expectAudienceResolution()
	suite.mockJWTService.EXPECT().VerifyJWT(mock.Anything, "bad-assertion", "app-1", "").Return(
		&tidcommon.ServiceError{Code: "JWT-1"})

	cibaErr := suite.service.HandleCallback(context.Background(), "auth-req-1", "bad-assertion")
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorInvalidRequest, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestCallback_DecodeError() {
	suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(&CIBAAuthRequest{
		AuthReqID:  "auth-req-1",
		ClientID:   "client-1",
		State:      CIBAStatePending,
		ExpiryTime: time.Now().Add(2 * time.Minute),
	}, nil)
	suite.expectAudienceResolution()
	suite.mockJWTService.EXPECT().VerifyJWT(mock.Anything, "not-a-jwt", "app-1", "").Return(nil)

	cibaErr := suite.service.HandleCallback(context.Background(), "auth-req-1", "not-a-jwt")
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorServerError, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestCallback_StoreLookupError() {
	suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(nil, errors.New("db error"))

	cibaErr := suite.service.HandleCallback(context.Background(), "auth-req-1", "assertion")
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorServerError, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestCallback_MarkAuthenticatedError() {
	assertion := buildTestAssertion(map[string]interface{}{
		"sub":                      testUserID,
		"aci":                      "cache-1",
		"authorization_request_id": "auth-req-1",
		"iat":                      float64(time.Now().Unix()),
	})
	suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(suite.pendingRecord(), nil)
	suite.expectAudienceResolution()
	suite.mockJWTService.EXPECT().VerifyJWT(mock.Anything, assertion, "app-1", "").Return(nil)
	suite.mockStore.EXPECT().MarkAuthenticated(mock.Anything, "auth-req-1", mock.MatchedBy(func(a *CIBAApproval) bool {
		return a.UserID == testUserID && a.AttributeCacheID == testAttributeCacheID && a.CompletedACR == "" &&
			a.SessionID == ""
	})).Return(errors.New("db error"))

	cibaErr := suite.service.HandleCallback(context.Background(), "auth-req-1", assertion)
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorServerError, cibaErr.Code)
}

// buildTestAssertion builds a JWT-shaped string (header.payload.signature) for decode-path testing.
// Signature verification is mocked, so the signature segment is a placeholder.
func buildTestAssertion(claims map[string]interface{}) string {
	header, _ := json.Marshal(map[string]interface{}{"alg": "RS256", "typ": "JWT"})
	payload, _ := json.Marshal(claims)
	enc := base64.RawURLEncoding
	return enc.EncodeToString(header) + "." + enc.EncodeToString(payload) + "." + enc.EncodeToString([]byte("sig"))
}

const testIssuer = "https://thunder.example.com"
const testEntityID = "entity-abc-123"

func (suite *CIBAServiceTestSuite) withIssuer() {
	cfg := testhelpers.OAuthConfig()
	cfg.JWT.Issuer = testIssuer
	actorProv := actorprovider.Initialize(
		suite.mockInboundClient, suite.mockEntityProvider, noopAuthnMgr(), nil, nil, nil)
	suite.service = newCIBAService(suite.mockStore, suite.mockFlowExec,
		suite.mockJWTService, actorProv, suite.mockResourceSvc, nil, suite.mockAuthzDetails, cfg)
}

func (suite *CIBAServiceTestSuite) validIDTokenHint() string {
	return buildTestAssertion(map[string]interface{}{
		"iss": testIssuer,
		"aud": "client-1",
		"sub": testEntityID,
		"exp": float64(time.Now().Add(10 * time.Minute).Unix()),
	})
}

func (suite *CIBAServiceTestSuite) TestInitiate_WithIDTokenHint_Success() {
	suite.withIssuer()
	hint := suite.validIDTokenHint()
	suite.mockJWTService.EXPECT().VerifyJWTSignature(mock.Anything, hint).Return(nil)
	suite.mockFlowExec.EXPECT().InitiateAndExecute(mock.Anything, mock.MatchedBy(
		func(initCtx *flowexec.FlowInitContext) bool {
			return initCtx.InitialInputs[oauth2const.RequestParamLoginHint] == testEntityID
		})).Return(&flowexec.FlowStep{ExecutionID: "exec-1", Status: providers.FlowStatusIncomplete}, nil)
	suite.expectStoreAddSuccess()

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		IDTokenHint: hint,
		Scope:       "openid",
	}, suite.oauthApp)

	suite.Nil(cibaErr)
	suite.NotNil(resp)
}

func (suite *CIBAServiceTestSuite) TestInitiate_WithIDTokenHint_InvalidJWT() {
	suite.withIssuer()

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		IDTokenHint: "not.a.valid.jwt.at.all",
		Scope:       "openid",
	}, suite.oauthApp)

	suite.Nil(resp)
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorInvalidRequest, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestInitiate_WithIDTokenHint_WrongIssuer() {
	suite.withIssuer()
	hint := buildTestAssertion(map[string]interface{}{
		"iss": "https://foreign.example.com",
		"aud": "client-1",
		"sub": testEntityID,
		"exp": float64(time.Now().Add(10 * time.Minute).Unix()),
	})

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		IDTokenHint: hint,
		Scope:       "openid",
	}, suite.oauthApp)

	suite.Nil(resp)
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorInvalidRequest, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestInitiate_WithIDTokenHint_AudNotChecked() {
	suite.withIssuer()
	hint := buildTestAssertion(map[string]interface{}{
		"iss": testIssuer,
		"aud": "some-other-client",
		"sub": testEntityID,
		"exp": float64(time.Now().Add(10 * time.Minute).Unix()),
	})
	suite.mockJWTService.EXPECT().VerifyJWTSignature(mock.Anything, hint).Return(nil)
	suite.mockFlowExec.EXPECT().InitiateAndExecute(mock.Anything, mock.Anything).
		Return(&flowexec.FlowStep{ExecutionID: "exec-1", Status: providers.FlowStatusIncomplete}, nil)
	suite.expectStoreAddSuccess()

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		IDTokenHint: hint,
		Scope:       "openid",
	}, suite.oauthApp)

	suite.Nil(cibaErr)
	suite.NotNil(resp)
}

func (suite *CIBAServiceTestSuite) TestInitiate_WithIDTokenHint_SubMissing() {
	suite.withIssuer()
	hint := buildTestAssertion(map[string]interface{}{
		"iss": testIssuer,
		"aud": "client-1",
		"exp": float64(time.Now().Add(10 * time.Minute).Unix()),
	})

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		IDTokenHint: hint,
		Scope:       "openid",
	}, suite.oauthApp)

	suite.Nil(resp)
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorInvalidRequest, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestInitiate_WithIDTokenHint_ExpMissing() {
	suite.withIssuer()
	hint := buildTestAssertion(map[string]interface{}{
		"iss": testIssuer,
		"aud": "client-1",
		"sub": testEntityID,
	})
	suite.mockJWTService.EXPECT().VerifyJWTSignature(mock.Anything, hint).Return(nil)

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		IDTokenHint: hint,
		Scope:       "openid",
	}, suite.oauthApp)

	suite.Nil(resp)
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorInvalidRequest, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestInitiate_WithIDTokenHint_SignatureFailed() {
	suite.withIssuer()
	hint := suite.validIDTokenHint()
	suite.mockJWTService.EXPECT().VerifyJWTSignature(mock.Anything, hint).
		Return(&tidcommon.ServiceError{Code: "JWT-1004"})

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		IDTokenHint: hint,
		Scope:       "openid",
	}, suite.oauthApp)

	suite.Nil(resp)
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorInvalidRequest, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestInitiate_WithIDTokenHint_KeyNotFound() {
	suite.withIssuer()
	hint := suite.validIDTokenHint()
	suite.mockJWTService.EXPECT().VerifyJWTSignature(mock.Anything, hint).
		Return(&tidcommon.ServiceError{Code: "JWT-1006"})

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		IDTokenHint: hint,
		Scope:       "openid",
	}, suite.oauthApp)

	suite.Nil(resp)
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorInvalidRequest, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestInitiate_WithIDTokenHint_ExpiredBeyondThreshold() {
	suite.withIssuer()
	pastExp := time.Now().Unix() - cibaIDTokenHintDefaultMaxAgeDays*24*60*60 - 1
	hint := buildTestAssertion(map[string]interface{}{
		"iss": testIssuer,
		"aud": "client-1",
		"sub": testEntityID,
		"exp": float64(pastExp),
	})
	suite.mockJWTService.EXPECT().VerifyJWTSignature(mock.Anything, hint).Return(nil)

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		IDTokenHint: hint,
		Scope:       "openid",
	}, suite.oauthApp)

	suite.Nil(resp)
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorInvalidRequest, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestInitiate_WithIDTokenHint_ExpiredWithinThreshold() {
	suite.withIssuer()
	recentPastExp := time.Now().Unix() - (cibaIDTokenHintDefaultMaxAgeDays * 24 * 60 * 60 / 2)
	hint := buildTestAssertion(map[string]interface{}{
		"iss": testIssuer,
		"aud": "client-1",
		"sub": testEntityID,
		"exp": float64(recentPastExp),
	})
	suite.mockJWTService.EXPECT().VerifyJWTSignature(mock.Anything, hint).Return(nil)
	suite.mockFlowExec.EXPECT().InitiateAndExecute(mock.Anything, mock.Anything).
		Return(&flowexec.FlowStep{ExecutionID: "exec-1", Status: providers.FlowStatusIncomplete}, nil)
	suite.expectStoreAddSuccess()

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		IDTokenHint: hint,
		Scope:       "openid",
	}, suite.oauthApp)

	suite.Nil(cibaErr)
	suite.NotNil(resp)
}

// noopAuthnMgr returns an authentication-provider mock with no expectations, for tests that
// build a real actor provider but never exercise actor authentication.
func noopAuthnMgr() *managermock.AuthnProviderManagerMock {
	return &managermock.AuthnProviderManagerMock{}
}

// -------------------------------------------------------------------
// HandleFailedCallback tests
// -------------------------------------------------------------------

// buildErrorAssertion builds a flow error assertion bound to authReqID.
func buildErrorAssertion(authReqID, errorType, description string) string {
	claims := map[string]interface{}{
		flowcm.ClaimAuthorizationRequestID: authReqID,
		flowcm.ClaimFlowErrorType:          errorType,
	}
	if description != "" {
		claims[flowcm.ClaimFlowErrorDescription] = description
	}
	return buildTestAssertion(claims)
}

// TestHandleCallback_ClassifiesByFlowErrorTypeClaim is the core of the single-field callback
// contract: success and failure assertions arrive in the same argument, and the flow error type claim
// alone decides which branch runs. The claim is covered by the signature, which loadPendingRequestForCallback
// verifies first, so a caller cannot steer an assertion into the other branch.
func (suite *CIBAServiceTestSuite) TestHandleCallback_ClassifiesByFlowErrorTypeClaim() {
	suite.Run("AssertionWithFlowErrorTypeIsAFailure", func() {
		suite.SetupTest()
		assertion := buildErrorAssertion("auth-req-1", flowcm.FlowErrorTypeEndUser, "user denied consent")
		suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(suite.pendingRecord(), nil)
		suite.expectAudienceResolution()
		suite.mockJWTService.EXPECT().VerifyJWT(mock.Anything, assertion, "app-1", "").Return(nil)
		suite.mockStore.EXPECT().MarkFailed(mock.Anything, "auth-req-1", CIBAStateDenied, "").
			Return(nil)

		suite.Nil(suite.service.HandleCallback(context.Background(), "auth-req-1", assertion))
		// The failure branch never authenticates the request.
		suite.mockStore.AssertNotCalled(suite.T(), "MarkAuthenticated")
	})

	suite.Run("AssertionWithoutFlowErrorTypeIsASuccess", func() {
		suite.SetupTest()
		assertion := buildTestAssertion(map[string]interface{}{
			"sub":                      testUserID,
			"authorization_request_id": "auth-req-1",
			"iat":                      float64(time.Now().Unix()),
		})
		suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(suite.pendingRecord(), nil)
		suite.expectAudienceResolution()
		suite.mockJWTService.EXPECT().VerifyJWT(mock.Anything, assertion, "app-1", "").Return(nil)
		suite.mockStore.EXPECT().MarkAuthenticated(mock.Anything, "auth-req-1",
			mock.MatchedBy(func(a *CIBAApproval) bool {
				return a.UserID == testUserID && a.AttributeCacheID == "" && a.CompletedACR == "" && a.SessionID == ""
			})).Return(nil)

		suite.Nil(suite.service.HandleCallback(context.Background(), "auth-req-1", assertion))
		// The success branch never transitions the request out of PENDING.
		suite.mockStore.AssertNotCalled(suite.T(), "MarkFailed", mock.Anything, mock.Anything, mock.Anything,
			mock.Anything)
	})
}

func (suite *CIBAServiceTestSuite) TestHandleCallback_Failure_TransitionsStateByErrorType() {
	tests := []struct {
		name                string
		errorType           string
		expectedState       CIBARequestState
		expectedDescription string
	}{
		{"EndUserErrorDenies", flowcm.FlowErrorTypeEndUser, CIBAStateDenied, ""},
		{"ServerErrorFails", flowcm.FlowErrorTypeServer, CIBAStateFailed, ""},
		{"ClientErrorFails", flowcm.FlowErrorTypeClient, CIBAStateFailed, ""},
		{"UnknownTypeFails", "totally_unknown", CIBAStateFailed, ""},
	}

	for _, tt := range tests {
		suite.Run(tt.name, func() {
			suite.SetupTest()
			assertion := buildErrorAssertion("auth-req-1", tt.errorType, "flow failed")
			suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(suite.pendingRecord(), nil)
			suite.expectAudienceResolution()
			suite.mockJWTService.EXPECT().VerifyJWT(mock.Anything, assertion, "app-1", "").Return(nil)
			suite.mockStore.EXPECT().MarkFailed(mock.Anything, "auth-req-1", tt.expectedState,
				tt.expectedDescription).Return(nil)

			svc := suite.serviceWithServerErrorReporting(true)
			cibaErr := svc.HandleCallback(context.Background(), "auth-req-1", assertion)

			// A nil return means the callback op succeeded; the client's outcome comes from the state.
			suite.Nil(cibaErr)
		})
	}
}

// serviceWithServerErrorReporting rebuilds the service under test with
// oauth.send_server_errors_to_client set explicitly.
func (suite *CIBAServiceTestSuite) serviceWithServerErrorReporting(enabled bool) CIBAServiceInterface {
	cfg := testhelpers.OAuthConfig()
	cfg.OAuth.SendServerErrorsToClient = &enabled
	actorProv := actorprovider.Initialize(
		suite.mockInboundClient, suite.mockEntityProvider, noopAuthnMgr(), nil, nil, nil)
	return newCIBAService(suite.mockStore, suite.mockFlowExec,
		suite.mockJWTService, actorProv, suite.mockResourceSvc, nil, suite.mockAuthzDetails, cfg)
}

// TestHandleCallback_Failure_ServerErrorsNotReported verifies that with
// oauth.send_server_errors_to_client disabled, a server-side flow failure leaves the request PENDING
// so the polling client times out rather than being told the authorization server failed. There is
// no error page to fall back to on this path, unlike the authorization code flow.
func (suite *CIBAServiceTestSuite) TestHandleCallback_Failure_ServerErrorsNotReported() {
	for _, errorType := range []string{flowcm.FlowErrorTypeServer, flowcm.FlowErrorTypeClient, "totally_unknown"} {
		suite.Run(errorType, func() {
			suite.SetupTest()
			assertion := buildErrorAssertion("auth-req-1", errorType, "flow failed")
			suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(suite.pendingRecord(), nil)
			suite.expectAudienceResolution()
			suite.mockJWTService.EXPECT().VerifyJWT(mock.Anything, assertion, "app-1", "").Return(nil)

			svc := suite.serviceWithServerErrorReporting(false)
			cibaErr := svc.HandleCallback(context.Background(), "auth-req-1", assertion)

			suite.Nil(cibaErr)
			suite.mockStore.AssertNotCalled(suite.T(), "MarkFailed", mock.Anything, mock.Anything, mock.Anything,
				mock.Anything)
		})
	}
}

// TestHandleCallback_Failure_DenialReportedRegardlessOfToggle verifies the toggle does not reach denials: an
// end-user failure still transitions to DENIED so the client gets access_denied on the next poll.
func (suite *CIBAServiceTestSuite) TestHandleCallback_Failure_DenialReportedRegardlessOfToggle() {
	assertion := buildErrorAssertion("auth-req-1", flowcm.FlowErrorTypeEndUser, "user denied consent")
	suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(suite.pendingRecord(), nil)
	suite.expectAudienceResolution()
	suite.mockJWTService.EXPECT().VerifyJWT(mock.Anything, assertion, "app-1", "").Return(nil)
	suite.mockStore.EXPECT().MarkFailed(mock.Anything, "auth-req-1", CIBAStateDenied, "").
		Return(nil)

	svc := suite.serviceWithServerErrorReporting(false)
	cibaErr := svc.HandleCallback(context.Background(), "auth-req-1", assertion)

	suite.Nil(cibaErr)
}

// TestHandleCallback_Failure_RequestNoLongerPending verifies a failure that loses the race to another
// transition is reported as a request that is not pending, not as a server error.
func (suite *CIBAServiceTestSuite) TestHandleCallback_Failure_RequestNoLongerPending() {
	assertion := buildErrorAssertion("auth-req-1", flowcm.FlowErrorTypeEndUser, "user denied consent")
	suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(suite.pendingRecord(), nil)
	suite.expectAudienceResolution()
	suite.mockJWTService.EXPECT().VerifyJWT(mock.Anything, assertion, "app-1", "").Return(nil)
	suite.mockStore.EXPECT().MarkFailed(mock.Anything, "auth-req-1", CIBAStateDenied, "").
		Return(fmt.Errorf("CIBA request auth-req-1: %w", ErrCIBARequestNotPending))

	cibaErr := suite.service.HandleCallback(context.Background(), "auth-req-1", assertion)

	suite.Require().NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorInvalidRequest, cibaErr.Code)
	suite.Equal("Backchannel authentication request is not pending", cibaErr.Message)
}

// TestHandleCallback_Failure_UnsetToggleLeavesRequestPending verifies the default
func (suite *CIBAServiceTestSuite) TestHandleCallback_Failure_UnsetToggleLeavesRequestPending() {
	assertion := buildErrorAssertion("auth-req-1", flowcm.FlowErrorTypeServer, "flow failed")
	suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(suite.pendingRecord(), nil)
	suite.expectAudienceResolution()
	suite.mockJWTService.EXPECT().VerifyJWT(mock.Anything, assertion, "app-1", "").Return(nil)

	// testhelpers.OAuthConfig() leaves SendServerErrorsToClient nil, which must default to suppressing.
	suite.Require().Nil(testhelpers.OAuthConfig().OAuth.SendServerErrorsToClient)
	cibaErr := suite.service.HandleCallback(context.Background(), "auth-req-1", assertion)

	suite.Nil(cibaErr)
	suite.mockStore.AssertNotCalled(suite.T(), "UpdateState", mock.Anything, mock.Anything, mock.Anything)
	suite.mockStore.AssertNotCalled(suite.T(), "MarkFailed", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func (suite *CIBAServiceTestSuite) TestHandleCallback_Failure_InvalidSignature_NoStateChange() {
	assertion := buildErrorAssertion("auth-req-1", flowcm.FlowErrorTypeEndUser, "")
	suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(suite.pendingRecord(), nil)
	suite.expectAudienceResolution()
	suite.mockJWTService.EXPECT().
		VerifyJWT(mock.Anything, assertion, "app-1", "").Return(&jwt.ErrorInvalidTokenSignature)

	cibaErr := suite.service.HandleCallback(context.Background(), "auth-req-1", assertion)

	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorInvalidRequest, cibaErr.Code)
	suite.mockStore.AssertNotCalled(suite.T(), "UpdateState", mock.Anything, mock.Anything, mock.Anything)
	suite.mockStore.AssertNotCalled(suite.T(), "MarkFailed", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func (suite *CIBAServiceTestSuite) TestHandleCallback_Failure_BindingMismatch_NoStateChange() {
	assertion := buildErrorAssertion("other-req", flowcm.FlowErrorTypeEndUser, "")
	suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(suite.pendingRecord(), nil)
	suite.expectAudienceResolution()
	suite.mockJWTService.EXPECT().VerifyJWT(mock.Anything, assertion, "app-1", "").Return(nil)

	cibaErr := suite.service.HandleCallback(context.Background(), "auth-req-1", assertion)

	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorInvalidRequest, cibaErr.Code)
	suite.mockStore.AssertNotCalled(suite.T(), "UpdateState", mock.Anything, mock.Anything, mock.Anything)
	suite.mockStore.AssertNotCalled(suite.T(), "MarkFailed", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func (suite *CIBAServiceTestSuite) TestHandleCallback_Failure_NotPending_NoStateChange() {
	assertion := buildErrorAssertion("auth-req-1", flowcm.FlowErrorTypeEndUser, "")
	record := suite.pendingRecord()
	record.State = CIBAStateDenied
	suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(record, nil)

	cibaErr := suite.service.HandleCallback(context.Background(), "auth-req-1", assertion)

	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorInvalidRequest, cibaErr.Code)
	suite.mockStore.AssertNotCalled(suite.T(), "UpdateState", mock.Anything, mock.Anything, mock.Anything)
	suite.mockStore.AssertNotCalled(suite.T(), "MarkFailed", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func (suite *CIBAServiceTestSuite) TestHandleCallback_Failure_Expired_NoStateChange() {
	assertion := buildErrorAssertion("auth-req-1", flowcm.FlowErrorTypeEndUser, "")
	record := suite.pendingRecord()
	record.ExpiryTime = time.Now().Add(-time.Minute)
	suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(record, nil)

	cibaErr := suite.service.HandleCallback(context.Background(), "auth-req-1", assertion)

	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorExpiredToken, cibaErr.Code)
	suite.mockStore.AssertNotCalled(suite.T(), "UpdateState", mock.Anything, mock.Anything, mock.Anything)
	suite.mockStore.AssertNotCalled(suite.T(), "MarkFailed", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func (suite *CIBAServiceTestSuite) TestHandleCallback_Failure_MissingParams() {
	cibaErr := suite.service.HandleCallback(context.Background(), "", "assertion")
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorInvalidRequest, cibaErr.Code)

	cibaErr = suite.service.HandleCallback(context.Background(), "auth-req-1", "")
	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorInvalidRequest, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestHandleCallback_Failure_RequestNotFound() {
	assertion := buildErrorAssertion("missing", flowcm.FlowErrorTypeEndUser, "")
	suite.mockStore.EXPECT().GetByID(mock.Anything, "missing").Return(nil, ErrCIBARequestNotFound)

	cibaErr := suite.service.HandleCallback(context.Background(), "missing", assertion)

	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorInvalidRequest, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestHandleCallback_Failure_UpdateStateFailure_ReturnsServerError() {
	assertion := buildErrorAssertion("auth-req-1", flowcm.FlowErrorTypeEndUser, "")
	suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(suite.pendingRecord(), nil)
	suite.expectAudienceResolution()
	suite.mockJWTService.EXPECT().VerifyJWT(mock.Anything, assertion, "app-1", "").Return(nil)
	suite.mockStore.EXPECT().MarkFailed(mock.Anything, "auth-req-1", CIBAStateDenied, mock.Anything).
		Return(errors.New("db down"))

	cibaErr := suite.service.HandleCallback(context.Background(), "auth-req-1", assertion)

	suite.NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorServerError, cibaErr.Code)
}

// A hint must be an ID token: another JWT this server signs, such as an access or logout token, is refused.
func (suite *CIBAServiceTestSuite) TestInitiate_WithIDTokenHint_NotAnIDToken() {
	for _, typ := range []string{"at+jwt", "logout+jwt"} {
		suite.Run(typ, func() {
			suite.withIssuer()
			header, _ := json.Marshal(map[string]interface{}{"alg": "RS256", "typ": typ})
			payload, _ := json.Marshal(map[string]interface{}{
				"iss": testIssuer,
				"aud": "client-1",
				"sub": testEntityID,
				"exp": float64(time.Now().Add(10 * time.Minute).Unix()),
			})
			enc := base64.RawURLEncoding
			hint := enc.EncodeToString(header) + "." + enc.EncodeToString(payload) + "." +
				enc.EncodeToString([]byte("sig"))

			resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
				IDTokenHint: hint,
				Scope:       "openid",
			}, suite.oauthApp)

			suite.Nil(resp)
			suite.Require().NotNil(cibaErr)
			suite.Equal(oauth2const.ErrorInvalidRequest, cibaErr.Code)
			suite.Equal("id_token_hint is not an ID token", cibaErr.Message)
		})
	}
}

// A refresh token minted before rt+jwt shares the generic type with ID tokens and is told apart by its
// access_token_sub claim.
func (suite *CIBAServiceTestSuite) TestInitiate_WithIDTokenHint_LegacyRefreshToken() {
	suite.withIssuer()
	hint := buildTestAssertion(map[string]interface{}{
		"iss":              testIssuer,
		"aud":              "client-1",
		"sub":              testEntityID,
		"access_token_sub": testEntityID,
		"exp":              float64(time.Now().Add(10 * time.Minute).Unix()),
	})

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		IDTokenHint: hint,
		Scope:       "openid",
	}, suite.oauthApp)

	suite.Nil(resp)
	suite.Require().NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorInvalidRequest, cibaErr.Code)
	suite.Equal("id_token_hint is not an ID token", cibaErr.Message)
}

// Authorization details tests

const (
	testDetailsRaw = `[{"type":"payment_initiation","instructedAmount":{"amount":45,"currency":"EUR"}}]`
	testRSIdent    = "https://bank.example.com"
)

func (suite *CIBAServiceTestSuite) TestInitiate_AuthorizationDetailsTravelByValue() {
	suite.mockAuthzDetails.EXPECT().PrepareAuthorizationDetails(mock.Anything, json.RawMessage(testDetailsRaw)).
		Return(testPreparedDetails(), nil).Once()
	suite.mockResourceSvc.EXPECT().GetResourceServerByIdentifier(mock.Anything, "").
		Return(&providers.ResourceServer{ID: "rs-1", Identifier: testRSIdent}, nil)
	carriesDetails := func(c *flowexec.FlowInitContext) bool {
		var seeded []providers.AuthorizationDetail
		err := json.Unmarshal([]byte(c.SharedRuntimeData[flowcm.RuntimeKeyRequestedAuthorizationDetails]), &seeded)
		return err == nil &&
			c.SharedRuntimeData[flowcm.RuntimeKeyRequestedAuthorizationDetails] == encodedPreparedDetails()
	}
	suite.mockFlowExec.EXPECT().InitiateAndExecute(mock.Anything, mock.MatchedBy(carriesDetails)).
		Return(&flowexec.FlowStep{ExecutionID: "exec-1", Status: providers.FlowStatusIncomplete}, nil)
	var stored *CIBAAuthRequest
	suite.mockStore.EXPECT().Add(mock.Anything, mock.MatchedBy(func(r *CIBAAuthRequest) bool {
		stored = r
		return true
	})).Return(nil)

	_, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "alice", Scope: "openid", AuthorizationDetails: testDetailsRaw,
	}, suite.oauthApp)

	suite.Require().Nil(cibaErr)
	suite.Equal(testPreparedDetails(), stored.AuthorizationDetails,
		"the request holds the prepared details until the user decides on them")
	suite.Equal([]string{testRSIdent}, stored.Resources,
		"details without a resource bind the request to the default resource server")
}

func (suite *CIBAServiceTestSuite) TestInitiate_AuthorizationDetailsNoDefaultResourceServerRejects() {
	suite.mockAuthzDetails.EXPECT().PrepareAuthorizationDetails(mock.Anything, json.RawMessage(testDetailsRaw)).
		Return(testPreparedDetails(), nil).Once()
	suite.mockResourceSvc.EXPECT().GetResourceServerByIdentifier(mock.Anything, "").
		Return(nil, &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "RES-1003"})

	resp, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "alice", Scope: "openid", AuthorizationDetails: testDetailsRaw,
	}, suite.oauthApp)

	suite.Nil(resp)
	suite.Require().NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorInvalidTarget, cibaErr.Code)
	suite.mockFlowExec.AssertNotCalled(suite.T(), "InitiateAndExecute", mock.Anything, mock.Anything)
}

func (suite *CIBAServiceTestSuite) TestInitiate_InvalidAuthorizationDetailsAreRefusedBeforeTheUser() {
	suite.mockAuthzDetails.EXPECT().PrepareAuthorizationDetails(mock.Anything, json.RawMessage(testDetailsRaw)).
		Return(nil, &authzdetailexec.ErrorUnknownAuthorizationDetailType).Once()

	_, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "alice", Scope: "openid", AuthorizationDetails: testDetailsRaw,
	}, suite.oauthApp)

	suite.Require().NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorInvalidAuthorizationDetails, cibaErr.Code)
	suite.Equal(authzdetailexec.ErrorUnknownAuthorizationDetailType.ErrorDescription.DefaultValue, cibaErr.Message)
	suite.mockFlowExec.AssertNotCalled(suite.T(), "InitiateAndExecute", mock.Anything, mock.Anything)
}

func (suite *CIBAServiceTestSuite) TestInitiate_AuthorizationDetailsUnsupported() {
	service := newCIBAService(suite.mockStore, suite.mockFlowExec, suite.mockJWTService, nil, suite.mockResourceSvc,
		nil, authzdetailexec.Initialize(nil, time.Second, httpservice.Initialize(false)),
		suite.service.(*cibaService).cfg)

	_, cibaErr := service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "alice", Scope: "openid", AuthorizationDetails: testDetailsRaw,
	}, suite.oauthApp)

	suite.Require().NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorInvalidAuthorizationDetails, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestInitiate_AuthorizationDetailsPrepareFailure() {
	suite.mockAuthzDetails.EXPECT().PrepareAuthorizationDetails(mock.Anything, mock.Anything).
		Return(nil, &tidcommon.InternalServerError).Once()

	_, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "alice", Scope: "openid", AuthorizationDetails: testDetailsRaw,
	}, suite.oauthApp)

	suite.Require().NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorServerError, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestInitiate_UnencodablePreparedDetails() {
	suite.mockAuthzDetails.EXPECT().PrepareAuthorizationDetails(mock.Anything, mock.Anything).
		Return([]providers.AuthorizationDetail{{ID: "d-1", Value: json.RawMessage(`not-json`)}}, nil).Once()

	_, cibaErr := suite.service.InitiateBackchannelAuth(context.Background(), &BackchannelAuthRequest{
		LoginHint: "alice", Scope: "openid", AuthorizationDetails: testDetailsRaw,
	}, suite.oauthApp)

	suite.Require().NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorServerError, cibaErr.Code)
	suite.mockFlowExec.AssertNotCalled(suite.T(), "InitiateAndExecute", mock.Anything, mock.Anything)
}

func (suite *CIBAServiceTestSuite) detailsCallback(claims map[string]interface{}) *CIBAError {
	payload := map[string]interface{}{
		"sub": testUserID, "authorization_request_id": "auth-req-1", "iat": float64(time.Now().Unix()),
	}
	for k, v := range claims {
		payload[k] = v
	}
	assertion := buildTestAssertion(payload)
	record := suite.pendingRecord()
	record.AuthorizationDetails = testPreparedDetails()
	suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(record, nil)
	suite.expectAudienceResolution()
	suite.mockJWTService.EXPECT().VerifyJWT(mock.Anything, assertion, "app-1", "").Return(nil)
	return suite.service.HandleCallback(context.Background(), "auth-req-1", assertion)
}

func (suite *CIBAServiceTestSuite) TestCallback_RecordsTheGrantedAuthorizationDetails() {
	value := `{"type":"payment_initiation","instructedAmount":{"amount":35,"currency":"EUR"}}`
	approved := testPreparedDetails()
	approved[0].Value = json.RawMessage(value)
	approved[0].Admitted = true
	suite.mockStore.EXPECT().MarkAuthenticated(mock.Anything, "auth-req-1", mock.MatchedBy(func(a *CIBAApproval) bool {
		return a.UserID == testUserID && reflect.DeepEqual(a.AuthorizationDetails, approved)
	})).Return(nil).Once()

	suite.Nil(suite.detailsCallback(map[string]interface{}{
		oauth2const.ClaimGrantedAuthorizationDetails: approved,
	}))
}

func (suite *CIBAServiceTestSuite) TestCallback_NoApprovedDetailsGrantsNone() {
	suite.mockStore.EXPECT().MarkAuthenticated(mock.Anything, "auth-req-1", mock.MatchedBy(func(a *CIBAApproval) bool {
		return a.UserID == testUserID && len(a.AuthorizationDetails) == 0
	})).Return(nil).Once()

	suite.Nil(suite.detailsCallback(map[string]interface{}{
		oauth2const.ClaimGrantedAuthorizationDetails: []providers.AuthorizationDetail{},
	}))
}

func (suite *CIBAServiceTestSuite) TestCallback_UndecidedDetailsDenyTheRequest() {
	suite.mockStore.EXPECT().MarkFailed(mock.Anything, "auth-req-1", CIBAStateDenied,
		"Authorization details were not approved").Return(nil).Once()

	cibaErr := suite.detailsCallback(nil)

	suite.Require().NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorAccessDenied, cibaErr.Code)
}

func (suite *CIBAServiceTestSuite) TestCallback_UndecidedDetailsDenyTheRequestWhenItIsNoLongerPending() {
	suite.mockStore.EXPECT().MarkFailed(mock.Anything, "auth-req-1", CIBAStateDenied,
		"Authorization details were not approved").Return(errors.New("CIBA request auth-req-1 is not pending")).Once()

	cibaErr := suite.detailsCallback(nil)

	suite.Require().NotNil(cibaErr)
	suite.Equal(oauth2const.ErrorAccessDenied, cibaErr.Code)
	suite.mockStore.AssertNotCalled(suite.T(), "MarkAuthenticated", mock.Anything, mock.Anything, mock.Anything)
}

// A denial of a request carrying authorization details does not pass the flow's reason to the client.
func (suite *CIBAServiceTestSuite) TestCallback_DenialWithDetailsKeepsTheGenericDescription() {
	assertion := buildErrorAssertion("auth-req-1", flowcm.FlowErrorTypeEndUser,
		"The requested authorization details were refused: over limit")
	record := suite.pendingRecord()
	record.AuthorizationDetails = testPreparedDetails()
	suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(record, nil)
	suite.expectAudienceResolution()
	suite.mockJWTService.EXPECT().VerifyJWT(mock.Anything, assertion, "app-1", "").Return(nil)
	suite.mockStore.EXPECT().MarkFailed(mock.Anything, "auth-req-1", CIBAStateDenied, "").Return(nil).Once()

	suite.Nil(suite.service.HandleCallback(context.Background(), "auth-req-1", assertion))
}

// A denial of a request without authorization details keeps the generic description.
func (suite *CIBAServiceTestSuite) TestCallback_DenialWithoutDetailsKeepsTheGenericDescription() {
	assertion := buildErrorAssertion("auth-req-1", flowcm.FlowErrorTypeEndUser, "user denied consent")
	suite.mockStore.EXPECT().GetByID(mock.Anything, "auth-req-1").Return(suite.pendingRecord(), nil)
	suite.expectAudienceResolution()
	suite.mockJWTService.EXPECT().VerifyJWT(mock.Anything, assertion, "app-1", "").Return(nil)
	suite.mockStore.EXPECT().MarkFailed(mock.Anything, "auth-req-1", CIBAStateDenied, "").Return(nil).Once()

	suite.Nil(suite.service.HandleCallback(context.Background(), "auth-req-1", assertion))
}

func testPreparedDetails() []providers.AuthorizationDetail {
	return []providers.AuthorizationDetail{{ID: "d-1", Type: "payment_initiation", TypeID: "type-2",
		TypeVersion: 2, Requested: json.RawMessage(`{"type":"payment_initiation"}`),
		Value: json.RawMessage(`{"type":"payment_initiation"}`)}}
}

func encodedPreparedDetails() string {
	encoded, _ := json.Marshal(testPreparedDetails())
	return string(encoded)
}
