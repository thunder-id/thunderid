// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	"github.com/thunder-id/thunderid/internal/authzen"
	"github.com/thunder-id/thunderid/internal/connection/authzenpdp"
	"github.com/thunder-id/thunderid/internal/group"
	"github.com/thunder-id/thunderid/internal/role"
	"github.com/thunder-id/thunderid/internal/system/config"
	httpservice "github.com/thunder-id/thunderid/internal/system/http"
	"github.com/thunder-id/thunderid/internal/system/outboundauth"
	"github.com/thunder-id/thunderid/internal/system/outboundauth/httpauth"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/tests/mocks/groupmock"
	"github.com/thunder-id/thunderid/tests/mocks/httpmock"
	"github.com/thunder-id/thunderid/tests/mocks/rolemock"
)

type legacyAuthZENPDP struct {
	*authZENPDPEngine
	service *legacyAuthZENPDPService
}

type AuthZENPDPEngineTestSuite struct {
	suite.Suite
}

func TestAuthZENPDPEngineTestSuite(t *testing.T) {
	suite.Run(t, new(AuthZENPDPEngineTestSuite))
}

func (suite *AuthZENPDPEngineTestSuite) TestAuthZENPDPPostAppliesAuthentication() {
	tests := []struct {
		name   string
		config outboundauth.Config
		assert func(*http.Request)
	}{
		{
			name: "none", config: outboundauth.Config{Type: outboundauth.TypeNone},
			assert: func(req *http.Request) { suite.Empty(req.Header.Get("Authorization")) },
		},
		{
			name: "bearer", config: outboundauth.Config{
				Type: outboundauth.TypeBearer, Properties: map[string]string{"token": "token"},
			},
			assert: func(req *http.Request) { suite.Equal("Bearer token", req.Header.Get("Authorization")) },
		},
		{
			name: "basic", config: outboundauth.Config{
				Type: outboundauth.TypeBasic, Properties: map[string]string{"username": "client", "password": "secret"},
			},
			assert: func(req *http.Request) {
				suite.Equal("Basic Y2xpZW50OnNlY3JldA==", req.Header.Get("Authorization"))
			},
		},
		{
			name: "multiple API keys", config: outboundauth.Config{
				Type: outboundauth.TypeAPIKey,
				Properties: map[string]string{
					"X-First-Key":  "first-secret",
					"X-Second-Key": "second-secret",
				},
			},
			assert: func(req *http.Request) {
				suite.Equal("first-secret", req.Header.Get("X-First-Key"))
				suite.Equal("second-secret", req.Header.Get("X-Second-Key"))
			},
		},
	}

	for _, test := range tests {
		suite.Run(test.name, func() {
			client := httpmock.NewHTTPClientInterfaceMock(suite.T())
			client.EXPECT().Do(mock.Anything).Run(test.assert).Return(&http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"decision": true}`)),
			}, nil).Once()
			authenticator, err := httpauth.New(test.config)
			suite.Require().NoError(err)
			engine := &authZENPDPEngine{client: client}
			var result authzen.AccessEvaluationResponse
			err = engine.post(context.Background(), &authZENPDPSettings{
				timeout:       time.Second,
				authenticator: authenticator,
			}, "https://pdp.example.com/access/v1/evaluation", []byte(`{}`), &result)
			suite.Require().NoError(err)
			suite.True(result.Decision)
		})
	}
}

type legacyAuthZENPDPService struct {
	authzenpdp.AuthZENPDPServiceInterface
	mu          sync.RWMutex
	connections map[string]authzenpdp.AuthZENPDPConnection
}

func (s *legacyAuthZENPDPService) GetAuthZENPDP(
	_ context.Context, id string,
) (*authzenpdp.AuthZENPDPConnection, *tidcommon.ServiceError) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	connection := s.connections[id]
	return &connection, nil
}

func newLegacyAuthZENPDP(client httpservice.HTTPClientInterface) *legacyAuthZENPDP {
	return newLegacyAuthZENPDPWithMemberships(client, nil, nil)
}

func newLegacyAuthZENPDPWithMemberships(
	client httpservice.HTTPClientInterface,
	roleService role.RoleServiceInterface,
	groupService group.GroupServiceInterface,
) *legacyAuthZENPDP {
	service := &legacyAuthZENPDPService{connections: map[string]authzenpdp.AuthZENPDPConnection{}}
	pdpEngine, ok := newAuthZENPDPEngine(service, roleService, groupService, client).(*authZENPDPEngine)
	if !ok {
		panic("unexpected AuthZEN PDP engine type")
	}
	return &legacyAuthZENPDP{authZENPDPEngine: pdpEngine, service: service}
}

func (p *legacyAuthZENPDP) EvaluateAccess(
	ctx context.Context, config AuthZENPDPConfig, request AccessEvaluationRequest,
) (*AccessEvaluationResponse, error) {
	p.configure(config, &request.ResourceServer)
	return p.authZENPDPEngine.EvaluateAccess(ctx, request)
}

func (p *legacyAuthZENPDP) EvaluateAccessBatch(
	ctx context.Context, config AuthZENPDPConfig, request AccessEvaluationsRequest,
) (*AccessEvaluationsResponse, error) {
	for index := range request.Evaluations {
		p.configure(config, &request.Evaluations[index].ResourceServer)
	}
	return p.authZENPDPEngine.EvaluateAccessBatch(ctx, request)
}

func (p *legacyAuthZENPDP) configure(config AuthZENPDPConfig, resourceServer *ResourceServer) {
	connectionID := config.ResourceType
	if connectionID == "" {
		connectionID = "test-pdp"
	}
	connection := authzenpdp.AuthZENPDPConnection{
		ID: connectionID, Endpoint: config.Endpoint, BatchEndpoint: config.BatchEndpoint,
		TimeoutMS: int(config.Timeout.Milliseconds()), RetryCount: config.RetryCount,
		SubjectAttributeMappings: config.SubjectAttributeMappings,
	}
	p.service.mu.Lock()
	p.service.connections[connectionID] = connection
	p.service.mu.Unlock()
	if resourceServer.Properties == nil {
		resourceServer.Properties = map[string]interface{}{}
	}
	resourceServer.Identifier = config.ResourceType
	resourceServer.Engine.Properties.PDPConnectionID = connectionID
}

func TestMain(m *testing.M) {
	data, err := os.ReadFile("../../../cmd/server/config/default.json")
	if err != nil {
		panic(err)
	}
	var cfg config.Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		panic(err)
	}
	if err := config.InitializeServerRuntime("", &cfg); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

func (suite *AuthZENPDPEngineTestSuite) TestAuthZENPDPConcurrentConfigurations() {
	t := suite.T()
	server := newAuthZENTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request authzen.AccessEvaluationsRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		if len(request.Evaluations) != 1 {
			t.Errorf("expected one evaluation, got %d", len(request.Evaluations))
			http.Error(w, "invalid batch", http.StatusBadRequest)
			return
		}
		evaluation := request.Evaluations[0]
		name := r.URL.Path[1:]
		if evaluation.Resource.Type != name || evaluation.Subject.Properties[name] != "engineering" {
			t.Errorf("configuration crossed requests: path=%s evaluation=%+v", name, evaluation)
		}
		_, _ = w.Write([]byte(`{"evaluations":[{"decision":true}]}`))
	}))
	t.Cleanup(server.Close)
	pdp := newLegacyAuthZENPDP(server.Client())
	for _, name := range []string{"first", "second"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			settings := AuthZENPDPConfig{
				ResourceType:  name,
				Endpoint:      server.URL + "/" + name,
				BatchEndpoint: server.URL + "/" + name,
				Timeout:       time.Second,
				SubjectAttributeMappings: []authzenpdp.SubjectAttributeMapping{{
					EntityType: "user",
					Attributes: []authzenpdp.SubjectAttributeRow{{Attribute: "department", PDPAttribute: name}},
				}},
			}
			for i := 0; i < 10; i++ {
				response, err := pdp.EvaluateAccessBatch(context.Background(), settings, AccessEvaluationsRequest{
					Evaluations: []AccessEvaluationRequest{{
						Subject: Subject{
							Category: "user", ID: "user", Type: "user",
							Properties: map[string]interface{}{"department": "engineering"},
						},
					}},
				})
				require.NoError(t, err)
				require.Len(t, response.Evaluations, 1)
				require.True(t, response.Evaluations[0].Decision)
			}
		})
	}
}

func (suite *AuthZENPDPEngineTestSuite) TestAuthZENPDPEvaluateAccess() {
	t := suite.T()
	server := newAuthZENTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/access/v1/evaluations", r.URL.Path)
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "application/json", r.Header.Get("Content-Type"))

		var request authzen.AccessEvaluationsRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		require.Len(t, request.Evaluations, 1)
		evaluation := request.Evaluations[0]
		require.Equal(t, "user", evaluation.Subject.Type)
		require.Equal(t, "user-1", evaluation.Subject.ID)
		require.Equal(t, "finance", evaluation.Subject.Properties["department_name"])
		require.Equal(t, []interface{}{"Travel Agents"}, evaluation.Subject.Properties["group_names"])
		require.NotContains(t, evaluation.Subject.Properties, "department")
		require.NotContains(t, evaluation.Subject.Properties, "email")
		require.NotContains(t, evaluation.Subject.Properties, subjectGroupsProperty)
		require.Equal(t, "external-resource", evaluation.Resource.Type)
		require.Equal(t, "read", evaluation.Action.Name)
		require.Equal(t, "authorization_code", evaluation.Context["grant_type"])

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"evaluations":[{"decision":true,"context":{"policy":"allow-read"}}]}`))
	}))
	defer server.Close()

	settings := AuthZENPDPConfig{
		ResourceType:  "external-resource",
		Endpoint:      evaluationEndpoint(server),
		BatchEndpoint: batchEndpoint(server),
		SubjectAttributeMappings: []authzenpdp.SubjectAttributeMapping{{
			EntityType: "user",
			Attributes: []authzenpdp.SubjectAttributeRow{
				{Attribute: "department", PDPAttribute: "department_name"},
				{Attribute: subjectGroupsProperty, PDPAttribute: "group_names"},
			},
		}},
	}
	groupService := groupmock.NewGroupServiceInterfaceMock(t)
	groupService.EXPECT().GetGroupsByIDs(mock.Anything, []string{"travel-agent"}).Return(map[string]*group.Group{
		"travel-agent": {ID: "travel-agent", Name: "Travel Agents"},
	}, nil).Once()
	engine := newLegacyAuthZENPDPWithMemberships(server.Client(), nil, groupService)

	response, err := engine.EvaluateAccess(context.Background(), settings, AccessEvaluationRequest{
		Subject: Subject{
			Category: "user", Type: "user",
			ID:       "user-1",
			GroupIDs: []string{"travel-agent"},
			Properties: map[string]interface{}{
				"department": "finance",
				"email":      "user@example.com",
			},
		},
		ResourceServer: ResourceServer{ID: "resource-server-1"},
		Permission:     Permission{Name: "read"},
		Context:        map[string]interface{}{"grant_type": "authorization_code"},
	})
	require.NoError(t, err)
	require.True(t, response.Decision)
	require.Equal(t, "allow-read", response.Context["policy"])
}

func (suite *AuthZENPDPEngineTestSuite) TestAuthZENPDPEvaluateAccessDeny() {
	t := suite.T()
	server := newAuthZENTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/access/v1/evaluation", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"decision":false,"context":{"reason":"denied"}}`))
	}))
	defer server.Close()

	settings := AuthZENPDPConfig{Endpoint: evaluationEndpoint(server)}
	engine := newLegacyAuthZENPDP(server.Client())

	response, err := engine.EvaluateAccess(context.Background(), settings, AccessEvaluationRequest{
		Subject:        Subject{ID: "user-1"},
		ResourceServer: ResourceServer{ID: "resource-server-1"},
		Permission:     Permission{Name: "delete"},
	})
	require.NoError(t, err)
	require.False(t, response.Decision)
	require.Equal(t, "denied", response.Context["reason"])
}

func (suite *AuthZENPDPEngineTestSuite) TestAuthZENPDPDoesNotSendUnconfiguredSubjectProperties() {
	t := suite.T()
	server := newAuthZENTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/access/v1/evaluation", r.URL.Path)
		var request authzen.AccessEvaluationRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		require.Nil(t, request.Subject.Properties)
		require.NotContains(t, request.Subject.Properties, "department")
		require.NotContains(t, request.Subject.Properties, "email")
		require.NotContains(t, request.Subject.Properties, subjectGroupsProperty)

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"decision":true}`))
	}))
	defer server.Close()

	settings := AuthZENPDPConfig{Endpoint: evaluationEndpoint(server)}
	engine := newLegacyAuthZENPDP(server.Client())

	response, err := engine.EvaluateAccess(context.Background(), settings, AccessEvaluationRequest{
		Subject: Subject{
			Category: "user",
			ID:       "user-1",
			GroupIDs: []string{"travel-agent"},
			Properties: map[string]interface{}{
				"department": "finance",
				"email":      "user@example.com",
			},
		},
		ResourceServer: ResourceServer{ID: "resource-server-1"},
		Permission:     Permission{Name: "read"},
	})
	require.NoError(t, err)
	require.True(t, response.Decision)
}

func (suite *AuthZENPDPEngineTestSuite) TestAuthZENPDPEvaluateAccessUsesEntityTypeAttributeMapping() {
	t := suite.T()
	server := newAuthZENTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/access/v1/evaluation", r.URL.Path)
		var request authzen.AccessEvaluationRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		require.Equal(t, "user", request.Subject.Type)
		require.Equal(t, "active", request.Subject.Properties["customer_status"])
		require.NotContains(t, request.Subject.Properties, "agent_status")
		require.NotContains(t, request.Subject.Properties, "status")

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"decision":true}`))
	}))
	defer server.Close()

	settings := AuthZENPDPConfig{
		Endpoint: evaluationEndpoint(server),
		SubjectAttributeMappings: []authzenpdp.SubjectAttributeMapping{{
			EntityType: "Customer",
			Attributes: []authzenpdp.SubjectAttributeRow{{
				Attribute: "status", PDPAttribute: "customer_status",
			}},
		}},
	}
	engine := newLegacyAuthZENPDP(server.Client())

	response, err := engine.EvaluateAccess(context.Background(), settings, AccessEvaluationRequest{
		Subject: Subject{
			Category:   "user",
			Type:       "Customer",
			ID:         "customer-1",
			Properties: map[string]interface{}{"status": "active"},
		},
		ResourceServer: ResourceServer{ID: "resource-server-1"},
		Permission:     Permission{Name: "read"},
	})
	require.NoError(t, err)
	require.True(t, response.Decision)
}

func (suite *AuthZENPDPEngineTestSuite) TestAuthZENPDPEvaluateAccessBatch() {
	t := suite.T()
	server := newAuthZENTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/access/v1/evaluations", r.URL.Path)

		var request authzen.AccessEvaluationsRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		require.Len(t, request.Evaluations, 2)
		require.Equal(t, "read", request.Evaluations[0].Action.Name)
		require.Equal(t, "cancel", request.Evaluations[1].Action.Name)

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"evaluations":[{"decision":true},{"decision":false}]}`))
	}))
	defer server.Close()

	settings := authZENPDPConfig(server)
	pdp := newLegacyAuthZENPDP(server.Client())

	response, err := pdp.EvaluateAccessBatch(context.Background(), settings, AccessEvaluationsRequest{
		Evaluations: []AccessEvaluationRequest{
			{Subject: Subject{ID: "user-1"}, ResourceServer: ResourceServer{ID: "resource-1"},
				Permission: Permission{Name: "read"}},
			{Subject: Subject{ID: "user-1"}, ResourceServer: ResourceServer{ID: "resource-1"},
				Permission: Permission{Name: "cancel"}},
		},
	})
	require.NoError(t, err)
	require.Len(t, response.Evaluations, 2)
	require.True(t, response.Evaluations[0].Decision)
	require.False(t, response.Evaluations[1].Decision)
}

func (suite *AuthZENPDPEngineTestSuite) TestAuthZENPDPEvaluateAccessBatchSendsOnlyEvaluations() {
	t := suite.T()
	server := newAuthZENTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		require.Contains(t, request, "evaluations")
		require.Len(t, request, 1)

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"evaluations":[{"decision":true}]}`))
	}))
	defer server.Close()

	settings := authZENPDPConfig(server)
	pdp := newLegacyAuthZENPDP(server.Client())

	response, err := pdp.EvaluateAccessBatch(context.Background(), settings, AccessEvaluationsRequest{
		Evaluations: []AccessEvaluationRequest{
			{Subject: Subject{ID: "user-1"}, ResourceServer: ResourceServer{ID: "resource-1"},
				Permission: Permission{Name: "read"}},
		},
	})
	require.NoError(t, err)
	require.Len(t, response.Evaluations, 1)
}

func (suite *AuthZENPDPEngineTestSuite) TestAuthZENPDPEvaluateAccessBatchFallsBackToSingleEndpoint() {
	t := suite.T()
	server := newAuthZENTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/access/v1/evaluation", r.URL.Path)
		var request authzen.AccessEvaluationRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(fmt.Appendf(nil, `{"decision":%t}`, request.Action.Name == "read"))
	}))
	defer server.Close()

	pdp := newLegacyAuthZENPDP(server.Client())
	response, err := pdp.EvaluateAccessBatch(context.Background(), AuthZENPDPConfig{
		Endpoint: evaluationEndpoint(server),
	}, AccessEvaluationsRequest{
		Evaluations: []AccessEvaluationRequest{
			{Subject: Subject{ID: "user-1"}, ResourceServer: ResourceServer{ID: "resource-1"},
				Permission: Permission{Name: "read"}},
			{Subject: Subject{ID: "user-1"}, ResourceServer: ResourceServer{ID: "resource-1"},
				Permission: Permission{Name: "cancel"}},
		},
	})

	require.NoError(t, err)
	require.Len(t, response.Evaluations, 2)
	require.True(t, response.Evaluations[0].Decision)
	require.False(t, response.Evaluations[1].Decision)
}

const testPDPAuthorizationDetails = `[{"type":"payment_initiation","instructedAmount":{"amount":"10"}}]`

func authorizationDetailsInPDPContext(t *testing.T, evaluation json.RawMessage) string {
	t.Helper()
	var decoded struct {
		Context map[string]json.RawMessage `json:"context"`
	}
	require.NoError(t, json.Unmarshal(evaluation, &decoded))
	details, ok := decoded.Context["authorization_details"]
	require.True(t, ok)
	return string(details)
}

func (suite *AuthZENPDPEngineTestSuite) TestAuthZENPDPEvaluateAccessBatchForwardsAuthorizationDetails() {
	t := suite.T()
	server := newAuthZENTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/access/v1/evaluations", r.URL.Path)
		var request struct {
			Evaluations []json.RawMessage `json:"evaluations"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		require.Len(t, request.Evaluations, 2)
		for _, evaluation := range request.Evaluations {
			require.JSONEq(t, testPDPAuthorizationDetails, authorizationDetailsInPDPContext(t, evaluation))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"evaluations":[{"decision":true},{"decision":false}]}`))
	}))
	defer server.Close()

	details := []json.RawMessage{json.RawMessage(`{"type":"payment_initiation","instructedAmount":{"amount":"10"}}`)}
	evaluationContext := map[string]interface{}{"authorization_details": details}
	pdp := newLegacyAuthZENPDP(server.Client())
	response, err := pdp.EvaluateAccessBatch(context.Background(), authZENPDPConfig(server),
		AccessEvaluationsRequest{
			Evaluations: []AccessEvaluationRequest{
				{Subject: Subject{ID: "user-1"}, ResourceServer: ResourceServer{ID: "resource-1"},
					Permission: Permission{Name: "read"}, Context: evaluationContext},
				{Subject: Subject{ID: "user-1"}, ResourceServer: ResourceServer{ID: "resource-1"},
					Permission: Permission{Name: "cancel"}, Context: evaluationContext},
			},
		})

	require.NoError(t, err)
	require.Len(t, response.Evaluations, 2)
}

func (suite *AuthZENPDPEngineTestSuite) TestAuthZENPDPSingleEndpointForwardsAuthorizationDetails() {
	t := suite.T()
	server := newAuthZENTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/access/v1/evaluation", r.URL.Path)
		var evaluation json.RawMessage
		require.NoError(t, json.NewDecoder(r.Body).Decode(&evaluation))
		require.JSONEq(t, testPDPAuthorizationDetails, authorizationDetailsInPDPContext(t, evaluation))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"decision":true}`))
	}))
	defer server.Close()

	pdp := newLegacyAuthZENPDP(server.Client())
	response, err := pdp.EvaluateAccessBatch(context.Background(), AuthZENPDPConfig{
		Endpoint: evaluationEndpoint(server),
	}, AccessEvaluationsRequest{
		Evaluations: []AccessEvaluationRequest{{
			Subject: Subject{ID: "user-1"}, ResourceServer: ResourceServer{ID: "resource-1"},
			Permission: Permission{Name: "read"},
			Context: map[string]interface{}{
				"authorization_details": json.RawMessage(testPDPAuthorizationDetails),
			},
		}},
	})

	require.NoError(t, err)
	require.Len(t, response.Evaluations, 1)
	require.True(t, response.Evaluations[0].Decision)
}

func (suite *AuthZENPDPEngineTestSuite) TestAuthZENPDPEvaluateAccessBatchEmpty() {
	t := suite.T()
	settings := AuthZENPDPConfig{
		Endpoint:      "http://localhost:9000/access/v1/evaluation",
		BatchEndpoint: "http://localhost:9000/access/v1/evaluations",
	}
	pdp := newLegacyAuthZENPDP(http.DefaultClient)

	response, err := pdp.EvaluateAccessBatch(context.Background(), settings, AccessEvaluationsRequest{})
	require.NoError(t, err)
	require.Empty(t, response.Evaluations)
}

func (suite *AuthZENPDPEngineTestSuite) TestAuthZENPDPDeniesSubjectlessEvaluationWithoutCallingPDP() {
	t := suite.T()
	server := newAuthZENTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("PDP called for an evaluation with no subject: %s", r.URL.Path)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	pdp := newLegacyAuthZENPDP(server.Client())
	response, err := pdp.EvaluateAccess(context.Background(), authZENPDPConfig(server), AccessEvaluationRequest{
		Subject:        Subject{GroupIDs: []string{"group-1"}, RoleIDs: []string{"role-1"}},
		ResourceServer: ResourceServer{ID: "resource-1"},
		Permission:     Permission{Name: "read"},
	})

	require.NoError(t, err)
	require.False(t, response.Decision)
}

func (suite *AuthZENPDPEngineTestSuite) TestAuthZENPDPEvaluateAccessBatchSendsOnlyEvaluationsWithSubject() {
	t := suite.T()
	server := newAuthZENTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request authzen.AccessEvaluationsRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		require.Len(t, request.Evaluations, 1)
		require.Equal(t, "user-1", request.Evaluations[0].Subject.ID)
		require.Equal(t, "cancel", request.Evaluations[0].Action.Name)

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"evaluations":[{"decision":true}]}`))
	}))
	defer server.Close()

	pdp := newLegacyAuthZENPDP(server.Client())
	response, err := pdp.EvaluateAccessBatch(context.Background(), authZENPDPConfig(server), AccessEvaluationsRequest{
		Evaluations: []AccessEvaluationRequest{
			{Subject: Subject{ID: " ", GroupIDs: []string{"group-1"}}, ResourceServer: ResourceServer{ID: "resource-1"},
				Permission: Permission{Name: "read"}},
			{Subject: Subject{ID: "user-1"}, ResourceServer: ResourceServer{ID: "resource-1"},
				Permission: Permission{Name: "cancel"}},
		},
	})

	require.NoError(t, err)
	require.Len(t, response.Evaluations, 2)
	require.False(t, response.Evaluations[0].Decision)
	require.True(t, response.Evaluations[1].Decision)
}

func (suite *AuthZENPDPEngineTestSuite) TestAuthZENPDPEvaluateAccessBatchRejectsMismatchedResponse() {
	t := suite.T()
	server := newAuthZENTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"evaluations":[]}`))
	}))
	defer server.Close()

	settings := authZENPDPConfig(server)
	pdp := newLegacyAuthZENPDP(server.Client())

	_, err := pdp.EvaluateAccessBatch(context.Background(), settings, AccessEvaluationsRequest{
		Evaluations: []AccessEvaluationRequest{{
			Subject:        Subject{ID: "user-1"},
			ResourceServer: ResourceServer{ID: "resource-1"},
			Permission:     Permission{Name: "read"},
		}},
	})
	require.EqualError(t, err, "AuthZEN PDP returned 0 evaluations for 1 requests")
}

func (suite *AuthZENPDPEngineTestSuite) TestAuthZENPDPEvaluateAccessBatchUsesConfiguredBatchEndpoint() {
	t := suite.T()
	server := newAuthZENTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/authzen/custom-batch", r.URL.Path)
		require.Equal(t, http.MethodPost, r.Method)
		var request authzen.AccessEvaluationsRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		require.Len(t, request.Evaluations, 2)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"evaluations":[{"decision":true},{"decision":false}]}`))
	}))
	defer server.Close()

	settings := AuthZENPDPConfig{
		Endpoint:      evaluationEndpoint(server),
		BatchEndpoint: server.URL + "/authzen/custom-batch",
	}
	pdp := newLegacyAuthZENPDP(server.Client())

	response, err := pdp.EvaluateAccessBatch(context.Background(), settings, AccessEvaluationsRequest{
		Evaluations: []AccessEvaluationRequest{
			{Subject: Subject{ID: "user-1"}, ResourceServer: ResourceServer{ID: "resource-1"},
				Permission: Permission{Name: "read"}},
			{Subject: Subject{ID: "user-1"}, ResourceServer: ResourceServer{ID: "resource-1"},
				Permission: Permission{Name: "cancel"}},
		},
	})

	require.NoError(t, err)
	require.Len(t, response.Evaluations, 2)
	require.True(t, response.Evaluations[0].Decision)
	require.False(t, response.Evaluations[1].Decision)
}

func (suite *AuthZENPDPEngineTestSuite) TestAuthZENPDPSendsRoleNames() {
	t := suite.T()
	server := newAuthZENTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request authzen.AccessEvaluationRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		require.Equal(t, []interface{}{"admin", "auditor", "editor"}, request.Subject.Properties["roles"])
		require.NotContains(t, request.Subject.Properties, subjectGroupsProperty)

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"decision":true}`))
	}))
	defer server.Close()

	settings := AuthZENPDPConfig{
		Endpoint: evaluationEndpoint(server),
		SubjectAttributeMappings: []authzenpdp.SubjectAttributeMapping{{
			EntityType: "Customer",
			Attributes: []authzenpdp.SubjectAttributeRow{{Attribute: subjectRolesProperty}},
		}},
	}
	roleService := rolemock.NewRoleServiceInterfaceMock(t)
	roleService.EXPECT().GetUserRoles(mock.Anything, "user-1", []string{"group-1"}, "ou-1").
		Return([]string{"editor", "admin", "editor"}, nil).Once()
	roleService.EXPECT().GetRolesByIDs(mock.Anything, []string{"role-3", "role-4"}).
		Return(map[string]*role.Role{"role-3": {ID: "role-3", Name: "auditor", OUID: "ou-2"}}, nil).Once()
	engine := newLegacyAuthZENPDPWithMemberships(server.Client(), roleService, nil)

	response, err := engine.EvaluateAccess(context.Background(), settings, AccessEvaluationRequest{
		Subject: Subject{
			Category: "user", Type: "Customer", ID: "user-1",
			GroupIDs: []string{"group-1"}, RoleIDs: []string{"role-3", "role-4"},
		},
		ResourceServer: ResourceServer{ID: "resource-server-1"},
		Permission:     Permission{Name: "read"},
		OUID:           "ou-1",
	})
	require.NoError(t, err)
	require.True(t, response.Decision)
}

func (suite *AuthZENPDPEngineTestSuite) TestAuthZENPDPResolvesRoleNamesPerOrganizationUnit() {
	t := suite.T()
	server := newAuthZENTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request authzen.AccessEvaluationsRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		require.Len(t, request.Evaluations, 2)
		require.Equal(t, []interface{}{"admin"}, request.Evaluations[0].Subject.Properties["roles"])
		require.Equal(t, []interface{}{"viewer"}, request.Evaluations[1].Subject.Properties["roles"])

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"evaluations":[{"decision":true},{"decision":false}]}`))
	}))
	defer server.Close()

	settings := AuthZENPDPConfig{
		Endpoint:      evaluationEndpoint(server),
		BatchEndpoint: batchEndpoint(server),
		SubjectAttributeMappings: []authzenpdp.SubjectAttributeMapping{{
			EntityType: "Customer",
			Attributes: []authzenpdp.SubjectAttributeRow{{Attribute: subjectRolesProperty}},
		}},
	}
	roleService := rolemock.NewRoleServiceInterfaceMock(t)
	roleService.EXPECT().GetUserRoles(mock.Anything, "user-1", []string(nil), "ou-1").
		Return([]string{"admin"}, nil).Once()
	roleService.EXPECT().GetUserRoles(mock.Anything, "user-1", []string(nil), "ou-2").
		Return([]string{"viewer"}, nil).Once()
	engine := newLegacyAuthZENPDPWithMemberships(server.Client(), roleService, nil)

	subject := Subject{Category: "user", Type: "Customer", ID: "user-1"}
	response, err := engine.EvaluateAccessBatch(context.Background(), settings, AccessEvaluationsRequest{
		Evaluations: []AccessEvaluationRequest{
			{Subject: subject, ResourceServer: ResourceServer{ID: "resource-1"}, Permission: Permission{Name: "read"},
				OUID: "ou-1"},
			{Subject: subject, ResourceServer: ResourceServer{ID: "resource-1"}, Permission: Permission{Name: "read"},
				OUID: "ou-2"},
		},
	})
	require.NoError(t, err)
	require.True(t, response.Evaluations[0].Decision)
	require.False(t, response.Evaluations[1].Decision)
}

func (suite *AuthZENPDPEngineTestSuite) TestAuthZENPDPSendsOnlyGroupsInTheEvaluationOU() {
	t := suite.T()
	server := newAuthZENTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request authzen.AccessEvaluationRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		require.Equal(t, []interface{}{"Admins", "Travel Agents"}, request.Subject.Properties["groups"])

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"decision":true}`))
	}))
	defer server.Close()

	settings := AuthZENPDPConfig{
		Endpoint: evaluationEndpoint(server),
		SubjectAttributeMappings: []authzenpdp.SubjectAttributeMapping{{
			EntityType: "Customer",
			Attributes: []authzenpdp.SubjectAttributeRow{{Attribute: subjectGroupsProperty}},
		}},
	}
	groupIDs := []string{"group-1", "group-2", "group-3"}
	groupService := groupmock.NewGroupServiceInterfaceMock(t)
	groupService.EXPECT().GetGroupsByIDs(mock.Anything, groupIDs).Return(map[string]*group.Group{
		"group-1": {ID: "group-1", Name: "Admins", OUID: "ou-1"},
		"group-2": {ID: "group-2", Name: "Auditors", OUID: "ou-2"},
		"group-3": {ID: "group-3", Name: "Travel Agents", OUID: "ou-1"},
	}, nil).Once()
	engine := newLegacyAuthZENPDPWithMemberships(server.Client(), nil, groupService)

	response, err := engine.EvaluateAccess(context.Background(), settings, AccessEvaluationRequest{
		Subject:        Subject{Category: "user", Type: "Customer", ID: "user-1", GroupIDs: groupIDs},
		ResourceServer: ResourceServer{ID: "resource-server-1"},
		Permission:     Permission{Name: "read"},
		OUID:           "ou-1",
	})
	require.NoError(t, err)
	require.True(t, response.Decision)
}

func (suite *AuthZENPDPEngineTestSuite) TestAuthZENPDPScopesGroupsToTheSignInBoundary() {
	t := suite.T()
	server := newAuthZENTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request authzen.AccessEvaluationRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		require.Equal(t, []interface{}{"Admins"}, request.Subject.Properties["groups"])

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"decision":true}`))
	}))
	defer server.Close()

	settings := AuthZENPDPConfig{
		Endpoint: evaluationEndpoint(server),
		SubjectAttributeMappings: []authzenpdp.SubjectAttributeMapping{{
			EntityType: "Customer",
			Attributes: []authzenpdp.SubjectAttributeRow{{Attribute: subjectGroupsProperty}},
		}},
	}
	groupIDs := []string{"group-1", "group-2"}
	groupService := groupmock.NewGroupServiceInterfaceMock(t)
	groupService.EXPECT().GetGroupsByIDs(mock.Anything, groupIDs).Return(map[string]*group.Group{
		"group-1": {ID: "group-1", Name: "Admins", OUID: "ou-1"},
		"group-2": {ID: "group-2", Name: "Auditors", OUID: "ou-2"},
	}, nil).Once()
	engine := newLegacyAuthZENPDPWithMemberships(server.Client(), nil, groupService)

	ctx := authnprovidercm.WithSignInBoundary(context.Background(), authnprovidercm.SignInBoundary{OUID: "ou-1"})
	response, err := engine.EvaluateAccess(ctx, settings, AccessEvaluationRequest{
		Subject:        Subject{Category: "user", Type: "Customer", ID: "user-1", GroupIDs: groupIDs},
		ResourceServer: ResourceServer{ID: "resource-server-1"},
		Permission:     Permission{Name: "read"},
	})
	require.NoError(t, err)
	require.True(t, response.Decision)
}

func (suite *AuthZENPDPEngineTestSuite) TestAuthZENPDPResolvesMembershipsOncePerSubjectInBatch() {
	t := suite.T()
	server := newAuthZENTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request authzen.AccessEvaluationsRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		require.Len(t, request.Evaluations, 2)
		for _, evaluation := range request.Evaluations {
			require.Equal(t, []interface{}{"Admins", "Travel Agents"}, evaluation.Subject.Properties["memberOf"])
			require.Equal(t, []interface{}{"editor"}, evaluation.Subject.Properties["roles"])
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"evaluations":[{"decision":true},{"decision":false}]}`))
	}))
	defer server.Close()

	settings := AuthZENPDPConfig{
		Endpoint:      evaluationEndpoint(server),
		BatchEndpoint: batchEndpoint(server),
		SubjectAttributeMappings: []authzenpdp.SubjectAttributeMapping{{
			EntityType: "Customer",
			Attributes: []authzenpdp.SubjectAttributeRow{
				{Attribute: subjectGroupsProperty, PDPAttribute: "memberOf"},
				{Attribute: subjectRolesProperty},
			},
		}},
	}
	groupService := groupmock.NewGroupServiceInterfaceMock(t)
	groupService.EXPECT().GetGroupsByIDs(mock.Anything, []string{"group-2", "group-1"}).Return(map[string]*group.Group{
		"group-1": {ID: "group-1", Name: "Travel Agents"},
		"group-2": {ID: "group-2", Name: "Admins"},
	}, nil).Once()
	roleService := rolemock.NewRoleServiceInterfaceMock(t)
	roleService.EXPECT().GetUserRoles(mock.Anything, "user-1", []string{"group-2", "group-1"}, "").
		Return([]string{"editor"}, nil).Once()
	engine := newLegacyAuthZENPDPWithMemberships(server.Client(), roleService, groupService)

	subject := Subject{Category: "user", Type: "Customer", ID: "user-1", GroupIDs: []string{"group-2", "group-1"}}
	response, err := engine.EvaluateAccessBatch(context.Background(), settings, AccessEvaluationsRequest{
		Evaluations: []AccessEvaluationRequest{
			{Subject: subject, ResourceServer: ResourceServer{ID: "resource-1"}, Permission: Permission{Name: "read"}},
			{Subject: subject, ResourceServer: ResourceServer{ID: "resource-1"}, Permission: Permission{Name: "write"}},
		},
	})
	require.NoError(t, err)
	require.True(t, response.Evaluations[0].Decision)
	require.False(t, response.Evaluations[1].Decision)
}

func (suite *AuthZENPDPEngineTestSuite) TestAuthZENPDPSendsEmptyMembershipsAsEmptyArrays() {
	t := suite.T()
	server := newAuthZENTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request authzen.AccessEvaluationRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		require.Equal(t, []interface{}{}, request.Subject.Properties[subjectGroupsProperty])
		require.Equal(t, []interface{}{}, request.Subject.Properties["roleNames"])

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"decision":true}`))
	}))
	defer server.Close()

	settings := AuthZENPDPConfig{
		Endpoint: evaluationEndpoint(server),
		SubjectAttributeMappings: []authzenpdp.SubjectAttributeMapping{{
			EntityType: "Customer",
			Attributes: []authzenpdp.SubjectAttributeRow{
				{Attribute: subjectGroupsProperty},
				{Attribute: subjectRolesProperty, PDPAttribute: "roleNames"},
			},
		}},
	}
	roleService := rolemock.NewRoleServiceInterfaceMock(t)
	roleService.EXPECT().GetUserRoles(mock.Anything, "user-1", mock.Anything, mock.Anything).
		Return([]string{}, nil).Once()
	engine := newLegacyAuthZENPDPWithMemberships(
		server.Client(), roleService, groupmock.NewGroupServiceInterfaceMock(t))

	response, err := engine.EvaluateAccess(context.Background(), settings, AccessEvaluationRequest{
		Subject:        Subject{Category: "user", Type: "Customer", ID: "user-1"},
		ResourceServer: ResourceServer{ID: "resource-server-1"},
		Permission:     Permission{Name: "read"},
	})
	require.NoError(t, err)
	require.True(t, response.Decision)
}

func (suite *AuthZENPDPEngineTestSuite) TestMapAuthZENSubjectPropertiesMembershipOverridesEntityAttribute() {
	t := suite.T()
	properties := mapAuthZENSubjectProperties(
		Subject{
			Type: "Customer",
			Properties: map[string]interface{}{
				"groups": "entity-groups",
				"title":  "entity-title",
			},
		},
		[]authzenpdp.SubjectAttributeMapping{{
			EntityType: "Customer",
			Attributes: []authzenpdp.SubjectAttributeRow{
				{Attribute: "title", PDPAttribute: "roles"},
				{Attribute: subjectGroupsProperty, PDPAttribute: subjectGroupsProperty},
				{Attribute: subjectRolesProperty, PDPAttribute: subjectRolesProperty},
			},
		}},
		subjectMemberships{groups: []string{"admins"}},
	)

	require.Equal(t, map[string]interface{}{
		"groups": []string{"admins"},
		"roles":  []string{},
	}, properties)
}

func (suite *AuthZENPDPEngineTestSuite) TestMapAuthZENSubjectPropertiesReleasesMappedOUID() {
	t := suite.T()
	properties := mapAuthZENSubjectProperties(
		Subject{
			Type:       "Customer",
			Properties: map[string]interface{}{"ouId": "ou-1", "email": "user@example.com"},
		},
		[]authzenpdp.SubjectAttributeMapping{{
			EntityType: "Customer",
			Attributes: []authzenpdp.SubjectAttributeRow{{Attribute: "ouId", PDPAttribute: "organization"}},
		}},
		subjectMemberships{},
	)

	require.Equal(t, map[string]interface{}{"organization": "ou-1"}, properties)
}

func (suite *AuthZENPDPEngineTestSuite) TestAuthZENPDPSkipsMembershipLookupsForUnmappedSubjectType() {
	t := suite.T()
	server := newAuthZENTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request authzen.AccessEvaluationRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		require.Nil(t, request.Subject.Properties)

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"decision":true}`))
	}))
	defer server.Close()

	settings := AuthZENPDPConfig{
		Endpoint: evaluationEndpoint(server),
		SubjectAttributeMappings: []authzenpdp.SubjectAttributeMapping{{
			EntityType: "Customer",
			Attributes: []authzenpdp.SubjectAttributeRow{
				{Attribute: subjectGroupsProperty},
				{Attribute: subjectRolesProperty},
			},
		}},
	}
	engine := newLegacyAuthZENPDPWithMemberships(server.Client(),
		rolemock.NewRoleServiceInterfaceMock(t), groupmock.NewGroupServiceInterfaceMock(t))

	response, err := engine.EvaluateAccess(context.Background(), settings, AccessEvaluationRequest{
		Subject:        Subject{Category: "user", Type: "Staff", ID: "user-1", GroupIDs: []string{"group-1"}},
		ResourceServer: ResourceServer{ID: "resource-server-1"},
		Permission:     Permission{Name: "read"},
	})
	require.NoError(t, err)
	require.True(t, response.Decision)
}

func (suite *AuthZENPDPEngineTestSuite) TestAuthZENPDPFailsWhenMembershipLookupFails() {
	settings := AuthZENPDPConfig{
		Endpoint: "http://127.0.0.1:1/access/v1/evaluation",
		SubjectAttributeMappings: []authzenpdp.SubjectAttributeMapping{{
			EntityType: "Customer",
			Attributes: []authzenpdp.SubjectAttributeRow{
				{Attribute: subjectGroupsProperty},
				{Attribute: subjectRolesProperty},
			},
		}},
	}
	request := AccessEvaluationRequest{
		Subject:        Subject{Category: "user", Type: "Customer", ID: "user-1", GroupIDs: []string{"group-1"}},
		ResourceServer: ResourceServer{ID: "resource-server-1"},
		Permission:     Permission{Name: "read"},
	}
	client := httpmock.NewHTTPClientInterfaceMock(suite.T())

	suite.Run("groups", func() {
		groupService := groupmock.NewGroupServiceInterfaceMock(suite.T())
		groupService.EXPECT().GetGroupsByIDs(mock.Anything, []string{"group-1"}).
			Return(nil, &tidcommon.InternalServerError).Once()
		engine := newLegacyAuthZENPDPWithMemberships(client, nil, groupService)

		_, err := engine.EvaluateAccess(context.Background(), settings, request)
		suite.ErrorContains(err, "failed to resolve subject groups")
	})

	suite.Run("roles", func() {
		groupService := groupmock.NewGroupServiceInterfaceMock(suite.T())
		groupService.EXPECT().GetGroupsByIDs(mock.Anything, []string{"group-1"}).
			Return(map[string]*group.Group{}, nil).Once()
		roleService := rolemock.NewRoleServiceInterfaceMock(suite.T())
		roleService.EXPECT().GetUserRoles(mock.Anything, "user-1", []string{"group-1"}, "").
			Return(nil, &tidcommon.InternalServerError).Once()
		engine := newLegacyAuthZENPDPWithMemberships(client, roleService, groupService)

		_, err := engine.EvaluateAccess(context.Background(), settings, request)
		suite.ErrorContains(err, "failed to resolve subject roles")
	})

	suite.Run("missing services", func() {
		engine := newLegacyAuthZENPDPWithMemberships(client, nil, nil)

		_, err := engine.EvaluateAccess(context.Background(), settings, request)
		suite.ErrorContains(err, "group service is required")
	})
}

func (suite *AuthZENPDPEngineTestSuite) TestNormalizeSubjectAttributeMappings() {
	t := suite.T()
	result := normalizeSubjectAttributeMappings([]authzenpdp.SubjectAttributeMapping{
		{EntityType: " Customer ", Attributes: []authzenpdp.SubjectAttributeRow{
			{Attribute: " email ", PDPAttribute: " mail "},
			{Attribute: " groups "},
			{Attribute: "   "},
		}},
		{EntityType: "Empty", Attributes: []authzenpdp.SubjectAttributeRow{{Attribute: " "}}},
	})

	require.Equal(t, []authzenpdp.SubjectAttributeMapping{{
		EntityType: "Customer",
		Attributes: []authzenpdp.SubjectAttributeRow{
			{Attribute: "email", PDPAttribute: "mail"},
			{Attribute: "groups", PDPAttribute: "groups"},
		},
	}}, result)
}

func (suite *AuthZENPDPEngineTestSuite) TestAuthZENPDPRequestRetries() {
	t := suite.T()
	var attemptsMu sync.Mutex
	attempts := 0
	server := newAuthZENTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/access/v1/evaluation", r.URL.Path)
		attemptsMu.Lock()
		attempts++
		currentAttempt := attempts
		attemptsMu.Unlock()
		if currentAttempt < 3 {
			http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"decision":true}`))
	}))
	defer server.Close()

	settings := AuthZENPDPConfig{
		Endpoint:   evaluationEndpoint(server),
		RetryCount: 2,
	}
	pdp := newLegacyAuthZENPDP(server.Client())

	response, err := pdp.EvaluateAccess(context.Background(), settings, AccessEvaluationRequest{
		Subject:        Subject{ID: "user-1"},
		ResourceServer: ResourceServer{ID: "resource-1"},
		Permission:     Permission{Name: "read"},
	})
	require.NoError(t, err)
	require.True(t, response.Decision)
	attemptsMu.Lock()
	totalAttempts := attempts
	attemptsMu.Unlock()
	require.Equal(t, 3, totalAttempts)
}

func (suite *AuthZENPDPEngineTestSuite) TestAuthZENPDPRejectsPDPError() {
	t := suite.T()
	server := newAuthZENTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/access/v1/evaluation", r.URL.Path)
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer server.Close()

	settings := AuthZENPDPConfig{Endpoint: evaluationEndpoint(server)}
	engine := newLegacyAuthZENPDP(server.Client())

	_, err := engine.EvaluateAccess(context.Background(), settings, AccessEvaluationRequest{
		Subject: Subject{ID: "user-1"},
	})
	require.ErrorContains(t, err, "HTTP 503")
}

func (suite *AuthZENPDPEngineTestSuite) TestNewAuthZENPDPRejectsInvalidEndpoint() {
	t := suite.T()
	_, err := prepareAuthZENPDPSettings(AuthZENPDPConfig{Endpoint: "not-a-url"})
	require.Error(t, err)
}

func (suite *AuthZENPDPEngineTestSuite) TestNewAuthZENPDPAppliesDefaultTimeout() {
	t := suite.T()
	pdp, err := prepareAuthZENPDPSettings(AuthZENPDPConfig{
		Endpoint:      "http://localhost:9000/access/v1/evaluation",
		BatchEndpoint: "http://localhost:9000/access/v1/evaluations",
	})
	require.NoError(t, err)

	require.Equal(t, time.Second, pdp.timeout)
}

func (suite *AuthZENPDPEngineTestSuite) TestNewAuthZENPDPRequiresHTTPClient() {
	t := suite.T()
	_, err := newLegacyAuthZENPDP(nil).EvaluateAccess(context.Background(), AuthZENPDPConfig{
		Endpoint:      "http://localhost:9000/access/v1/evaluation",
		BatchEndpoint: "http://localhost:9000/access/v1/evaluations",
	}, AccessEvaluationRequest{})
	require.EqualError(t, err, "HTTP client is required")
}

func (suite *AuthZENPDPEngineTestSuite) TestNewAuthZENPDPRejectsInvalidBatchEndpoint() {
	t := suite.T()
	_, err := prepareAuthZENPDPSettings(AuthZENPDPConfig{
		Endpoint:      "http://localhost:9000/access/v1/evaluation",
		BatchEndpoint: "not-a-url",
	})
	require.EqualError(t, err, "invalid AuthZEN access evaluations endpoint: endpoint must be an absolute URL")
}

func (suite *AuthZENPDPEngineTestSuite) TestNewAuthZENPDPAcceptsMissingBatchEndpoint() {
	t := suite.T()
	settings, err := prepareAuthZENPDPSettings(AuthZENPDPConfig{
		Endpoint: "http://localhost:9000/access/v1/evaluation",
	})
	require.NoError(t, err)
	require.Empty(t, settings.batchEndpoint)
}

func (suite *AuthZENPDPEngineTestSuite) TestToAuthZENEvaluationRequestPreservesProxyResource() {
	t := suite.T()
	request := toAuthZENEvaluationRequest(AccessEvaluationRequest{
		Subject: Subject{Category: "user", ID: "user-1"},
		ResourceServer: ResourceServer{
			ID: "resource-server-1",
			Properties: map[string]interface{}{
				DelegatedResourceIDProperty: "booking-123",
				"status":                    "confirmed",
			},
		},
		Permission: Permission{Name: "booking:cancel"},
	}, "travel-booking-api", nil, subjectMemberships{})

	require.Equal(t, "travel-booking-api", request.Resource.Type)
	require.Equal(t, "booking-123", request.Resource.ID)
	require.Equal(t, "confirmed", request.Resource.Properties["status"])
	require.NotContains(t, request.Resource.Properties, DelegatedResourceIDProperty)
}

func (suite *AuthZENPDPEngineTestSuite) TestEvaluationRequestDefaultsResourceFields() {
	t := suite.T()
	request := toAuthZENEvaluationRequest(AccessEvaluationRequest{
		Subject:        Subject{Category: "user", ID: "user-1"},
		ResourceServer: ResourceServer{ID: "resource-server-1"},
		Permission:     Permission{Name: "read"},
	}, "", nil, subjectMemberships{})

	require.Equal(t, "resource-server-1", request.Resource.Type)
	require.Equal(t, "resource-server-1", request.Resource.ID)
}

func evaluationEndpoint(server *httptest.Server) string {
	return server.URL + "/access/v1/evaluation"
}

func batchEndpoint(server *httptest.Server) string {
	return server.URL + "/access/v1/evaluations"
}

func authZENPDPConfig(server *httptest.Server) AuthZENPDPConfig {
	return AuthZENPDPConfig{
		Endpoint:      evaluationEndpoint(server),
		BatchEndpoint: batchEndpoint(server),
	}
}

func newAuthZENTestServer(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)

	server := httptest.NewUnstartedServer(handler)
	server.Listener = listener
	server.Start()
	t.Cleanup(server.Close)
	return server
}

func (suite *AuthZENPDPEngineTestSuite) TestAuthZENPDPPostRefusesPrivateAddressesUnlessAllowed() {
	server := newAuthZENTestServer(suite.T(), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"decision": true}`))
	}))
	post := func(allowPrivate bool, endpoint string) error {
		engine := &authZENPDPEngine{
			client: httpservice.Initialize(allowPrivate).NewHTTPClientWithoutRedirects(0),
		}
		var result authzen.AccessEvaluationResponse
		return engine.post(context.Background(), &authZENPDPSettings{timeout: time.Second}, endpoint, []byte(`{}`),
			&result)
	}
	loopback := strings.Replace(evaluationEndpoint(server), "127.0.0.1", "localhost", 1)

	for _, endpoint := range []string{evaluationEndpoint(server), loopback,
		"http://10.0.0.1:8080/access/v1/evaluation", "http://169.254.169.254/access/v1/evaluation"} {
		suite.ErrorIs(post(false, endpoint), httpservice.ErrPrivateAddress, "reached %s", endpoint)
	}
	for _, endpoint := range []string{evaluationEndpoint(server), loopback} {
		suite.NoError(post(true, endpoint), "refused %s", endpoint)
	}
}
