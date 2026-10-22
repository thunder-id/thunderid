// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/system/config"
	sysContext "github.com/thunder-id/thunderid/internal/system/context"
	httpservice "github.com/thunder-id/thunderid/internal/system/http"
	"github.com/thunder-id/thunderid/tests/mocks/authnprovider/managermock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/coremock"
	"github.com/thunder-id/thunderid/tests/mocks/ouprovidermock"
)

type HTTPRequestExecutorTestSuite struct {
	suite.Suite
	mockAuthnProvider *managermock.AuthnProviderManagerMock
	executor          *httpRequestExecutor
	mockServer        *httptest.Server
}

func TestHTTPRequestExecutorTestSuite(t *testing.T) {
	suite.Run(t, new(HTTPRequestExecutorTestSuite))
}

func (suite *HTTPRequestExecutorTestSuite) SetupSuite() {
	_ = config.InitializeServerRuntime("test", &config.Config{})
}

func (suite *HTTPRequestExecutorTestSuite) TearDownSuite() {
	config.ResetServerRuntime()
}

func (suite *HTTPRequestExecutorTestSuite) SetupTest() {
	suite.mockAuthnProvider = managermock.NewAuthnProviderManagerMock(suite.T())
	mockFlowFactory := coremock.NewFlowFactoryInterfaceMock(suite.T())
	mockFlowFactory.On("CreateExecutor", ExecutorNameHTTPRequest, providers.ExecutorTypeUtility,
		[]providers.Input{}, []providers.Input{}, mock.Anything).
		Return(newMockExecutor(ExecutorNameHTTPRequest, providers.ExecutorTypeUtility,
			[]providers.Input{}, []providers.Input{}))
	suite.executor = newHTTPRequestExecutor(mockFlowFactory, nil, suite.mockAuthnProvider,
		httpservice.Initialize(true))
}

func newHTTPRequestAuthUser() providers.AuthUser {
	var authUser providers.AuthUser
	_ = authUser.UnmarshalJSON([]byte(`{"default":{"entityReferenceToken":"tok","attributeToken":"tok"}}`))
	return authUser
}

func (suite *HTTPRequestExecutorTestSuite) TearDownTest() {
	if suite.mockServer != nil {
		suite.mockServer.Close()
		suite.mockServer = nil
	}
}

func (suite *HTTPRequestExecutorTestSuite) TestResolvePlaceholdersInConfig() {
	var receivedURL string
	var receivedHeaders http.Header
	var receivedBody map[string]interface{}

	suite.mockServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedURL = r.URL.Path
		receivedHeaders = r.Header
		err := json.NewDecoder(r.Body).Decode(&receivedBody)
		if err != nil {
			receivedBody = nil
		}
		w.WriteHeader(http.StatusOK)
	}))

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs: map[string]string{
			"username": "testuser",
			"email":    "test@example.com",
		},
		RuntimeData: map[string]string{
			"sessionId": "session-123",
			"orgId":     "org-456",
		},
		NodeProperties: map[string]interface{}{
			"url":    suite.mockServer.URL + "/api/users/{{ctx(username)}}",
			"method": "POST",
			"headers": map[string]interface{}{
				"X-Session-Id": "{{ctx(sessionId)}}",
				"X-Org-Id":     "{{ctx(orgId)}}",
			},
			"body": map[string]interface{}{
				"user":  "{{ctx(username)}}",
				"email": "{{ctx(email)}}",
			},
		},
	}

	execResp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, execResp.Status)

	// Verify URL placeholder was resolved
	assert.Equal(suite.T(), "/api/users/testuser", receivedURL)

	// Verify header placeholders were resolved
	assert.Equal(suite.T(), "session-123", receivedHeaders.Get("X-Session-Id"))
	assert.Equal(suite.T(), "org-456", receivedHeaders.Get("X-Org-Id"))

	// Verify body placeholders were resolved
	assert.Equal(suite.T(), "testuser", receivedBody["user"])
	assert.Equal(suite.T(), "test@example.com", receivedBody["email"])
}

func (suite *HTTPRequestExecutorTestSuite) TestResolveRequestPlaceholdersInConfig() {
	var receivedURL string
	var receivedHeaders http.Header
	var receivedBody map[string]interface{}

	suite.mockServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedURL = r.URL.RequestURI()
		receivedHeaders = r.Header
		err := json.NewDecoder(r.Body).Decode(&receivedBody)
		if err != nil {
			receivedBody = nil
		}
		w.WriteHeader(http.StatusOK)
	}))

	ctx := &providers.NodeContext{
		Context: common.WithCurrentRequest(context.Background(), &providers.CurrentRequest{
			Headers: map[string][]string{"User-Agent": {"step-agent"}},
		}),
		ExecutionID: "test-flow",
		NodeProperties: map[string]interface{}{
			"url":    suite.mockServer.URL + "/collect?src={{request(init.query.utm_source)}}",
			"method": "POST",
			"headers": map[string]interface{}{
				"X-Forwarded-Agent": "{{request(init.header.User-Agent)}}",
				"X-Step-Agent":      "{{request(current.header.User-Agent)}}",
			},
			"body": map[string]interface{}{
				"host":   "{{request(init.header.Host)}}",
				"source": "{{request(init.query.utm_source)}}",
			},
		},
	}
	ctx.SetInitiatorRequest(&providers.InitiatorRequest{
		Headers:     map[string][]string{"User-Agent": {"init-agent"}, "Host": {"id.example.com"}},
		QueryParams: map[string][]string{"utm_source": {"newsletter"}},
	})

	execResp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, execResp.Status)

	assert.Equal(suite.T(), "/collect?src=newsletter", receivedURL)
	assert.Equal(suite.T(), "init-agent", receivedHeaders.Get("X-Forwarded-Agent"))
	assert.Equal(suite.T(), "step-agent", receivedHeaders.Get("X-Step-Agent"))
	assert.Equal(suite.T(), "id.example.com", receivedBody["host"])
	assert.Equal(suite.T(), "newsletter", receivedBody["source"])
}

func (suite *HTTPRequestExecutorTestSuite) TestResolvePlaceholderUserIDSpecialHandling() {
	var receivedBody map[string]interface{}

	suite.mockServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := json.NewDecoder(r.Body).Decode(&receivedBody)
		if err != nil {
			receivedBody = nil
		}
		w.WriteHeader(http.StatusOK)
	}))

	authUser := newHTTPRequestAuthUser()
	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: "auth-user-456"}, nil)

	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "test-flow",
		UserInputs: map[string]string{
			"userId": "input-user-id",
		},
		RuntimeData: map[string]string{},
		AuthUser:    authUser,
		NodeProperties: map[string]interface{}{
			"url":    suite.mockServer.URL + "/api/user",
			"method": "POST",
			"body": map[string]interface{}{
				"userId": "{{ctx(userId)}}",
			},
		},
	}

	execResp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, execResp.Status)

	// userId should be resolved from GetEntityReference, not from UserInputs
	assert.Equal(suite.T(), "auth-user-456", receivedBody["userId"])
}

func (suite *HTTPRequestExecutorTestSuite) TestResolvePlaceholderRuntimeDataPrecedence() {
	// Test that RuntimeData takes precedence over UserInputs
	var receivedBody map[string]interface{}

	suite.mockServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := json.NewDecoder(r.Body).Decode(&receivedBody)
		if err != nil {
			receivedBody = nil
		}
		w.WriteHeader(http.StatusOK)
	}))

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs: map[string]string{
			"key": "user-input-value",
		},
		RuntimeData: map[string]string{
			"key": "runtime-value",
		},
		NodeProperties: map[string]interface{}{
			"url":    suite.mockServer.URL + "/api/test",
			"method": "POST",
			"body": map[string]interface{}{
				"value": "{{ctx(key)}}",
			},
		},
	}

	execResp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, execResp.Status)

	// RuntimeData should take precedence
	assert.Equal(suite.T(), "runtime-value", receivedBody["value"])
}

func (suite *HTTPRequestExecutorTestSuite) TestResolvePlaceholderNonExistentKey() {
	// Test that non-existent keys keep the placeholder as-is
	var receivedBody map[string]interface{}

	suite.mockServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := json.NewDecoder(r.Body).Decode(&receivedBody)
		if err != nil {
			receivedBody = nil
		}
		w.WriteHeader(http.StatusOK)
	}))

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{},
		NodeProperties: map[string]interface{}{
			"url":    suite.mockServer.URL + "/api/test",
			"method": "POST",
			"body": map[string]interface{}{
				"value": "{{ctx(nonexistent)}}",
			},
		},
	}

	execResp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, execResp.Status)

	// Non-existent key should keep placeholder
	assert.Equal(suite.T(), "{{ctx(nonexistent)}}", receivedBody["value"])
}

func (suite *HTTPRequestExecutorTestSuite) TestResolveMapPlaceholders() {
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs: map[string]string{
			"username": "testuser",
			"email":    "test@example.com",
		},
		RuntimeData: map[string]string{
			"orgId": "org-123",
		},
	}

	input := map[string]interface{}{
		"user": map[string]interface{}{
			"name":  "{{ctx(username)}}",
			"email": "{{ctx(email)}}",
			"metadata": map[string]interface{}{
				"orgId":  "{{ctx(orgId)}}",
				"static": "value",
			},
		},
		"items": []interface{}{
			"{{ctx(username)}}",
			"static",
			map[string]interface{}{
				"nested": "{{ctx(email)}}",
			},
		},
	}

	execResp := &providers.ExecutorResponse{}
	result := suite.executor.resolveMapPlaceholders(ctx, input, execResp)

	expected := map[string]interface{}{
		"user": map[string]interface{}{
			"name":  "testuser",
			"email": "test@example.com",
			"metadata": map[string]interface{}{
				"orgId":  "org-123",
				"static": "value",
			},
		},
		"items": []interface{}{
			"testuser",
			"static",
			map[string]interface{}{
				"nested": "test@example.com",
			},
		},
	}

	assert.Equal(suite.T(), expected, result)
}

func (suite *HTTPRequestExecutorTestSuite) TestExecute_SuccessfulGETRequest() {
	// Setup mock server
	suite.mockServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(suite.T(), "GET", r.Method)
		assert.Equal(suite.T(), "/api/users/123", r.URL.Path)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		err := json.NewEncoder(w).Encode(map[string]interface{}{
			"id":   "123",
			"name": "Test User",
		})
		assert.NoError(suite.T(), err, "Failed to encode mock response")
	}))

	responseMappingJSON := `{"id": "response.data.id", "name": "response.data.name"}`

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		NodeProperties: map[string]interface{}{
			"url":             suite.mockServer.URL + "/api/users/123",
			"method":          "GET",
			"responseMapping": responseMappingJSON,
		},
		UserInputs:  make(map[string]string),
		RuntimeData: make(map[string]string),
	}

	execResp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, execResp.Status)
	assert.Equal(suite.T(), "123", execResp.RuntimeData["id"])
	assert.Equal(suite.T(), "Test User", execResp.RuntimeData["name"])
}

func (suite *HTTPRequestExecutorTestSuite) TestExecute_SuccessfulPOSTRequest() {
	var receivedBody map[string]interface{}
	var receivedHeaders http.Header

	suite.mockServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(suite.T(), "POST", r.Method)

		receivedHeaders = r.Header
		err := json.NewDecoder(r.Body).Decode(&receivedBody)
		assert.NoError(suite.T(), err, "Failed to decode request body")

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		err = json.NewEncoder(w).Encode(map[string]interface{}{
			"status": "created",
			"userId": "new-user-123",
		})
		assert.NoError(suite.T(), err, "Failed to encode mock response")
	}))

	bodyJSON := `{"username": "{{ctx(username)}}", "email": "{{ctx(email)}}"}`
	headersJSON := `{"Authorization": "Bearer token123", "X-Custom-Header": "{{ctx(customValue)}}"}`
	responseMappingJSON := `{"status": "response.data.status", "userId": "response.data.userId"}`

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		NodeProperties: map[string]interface{}{
			"url":             suite.mockServer.URL + "/api/users",
			"method":          "POST",
			"body":            bodyJSON,
			"headers":         headersJSON,
			"responseMapping": responseMappingJSON,
		},
		UserInputs: map[string]string{
			"username":    "newuser",
			"email":       "newuser@example.com",
			"customValue": "custom123",
		},
		RuntimeData: make(map[string]string),
	}

	execResp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, execResp.Status)
	assert.Equal(suite.T(), "created", execResp.RuntimeData["status"])
	assert.Equal(suite.T(), "new-user-123", execResp.RuntimeData["userId"])

	// Verify received body
	assert.Equal(suite.T(), "newuser", receivedBody["username"])
	assert.Equal(suite.T(), "newuser@example.com", receivedBody["email"])

	// Verify headers
	assert.Equal(suite.T(), "Bearer token123", receivedHeaders.Get("Authorization"))
	assert.Equal(suite.T(), "custom123", receivedHeaders.Get("X-Custom-Header"))
}

func (suite *HTTPRequestExecutorTestSuite) TestExecute_PropagatesCorrelationID() {
	var receivedHeaders http.Header
	suite.mockServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedHeaders = r.Header
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"ok": true})
	}))

	ctx := &providers.NodeContext{
		Context:     sysContext.WithTraceID(context.Background(), "trace-xyz"),
		ExecutionID: "test-flow",
		NodeProperties: map[string]interface{}{
			"url":    suite.mockServer.URL + "/api",
			"method": "GET",
		},
		UserInputs:  make(map[string]string),
		RuntimeData: make(map[string]string),
	}

	_, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "trace-xyz", receivedHeaders.Get("X-Correlation-ID"))
}

func (suite *HTTPRequestExecutorTestSuite) TestExecute_DoesNotOverrideConfiguredCorrelationID() {
	var receivedHeaders http.Header
	suite.mockServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedHeaders = r.Header
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"ok": true})
	}))

	ctx := &providers.NodeContext{
		Context:     sysContext.WithTraceID(context.Background(), "trace-xyz"),
		ExecutionID: "test-flow",
		NodeProperties: map[string]interface{}{
			"url":     suite.mockServer.URL + "/api",
			"method":  "GET",
			"headers": `{"X-Correlation-ID": "explicit-id"}`,
		},
		UserInputs:  make(map[string]string),
		RuntimeData: make(map[string]string),
	}

	_, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "explicit-id", receivedHeaders.Get("X-Correlation-ID"))
}

func (suite *HTTPRequestExecutorTestSuite) TestExecute_ResponseMapping() {
	suite.mockServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		err := json.NewEncoder(w).Encode(map[string]interface{}{
			"data": map[string]interface{}{
				"userId":     "user-789",
				"profileUrl": "https://example.com/profile",
			},
			"metadata": map[string]interface{}{
				"timestamp": "2025-11-12T10:00:00Z",
			},
		})
		assert.NoError(suite.T(), err, "Failed to encode mock response")
	}))

	responseMappingJSON := `{"externalUserId": "response.data.data.userId", 
	"profileUrl": "response.data.data.profileUrl", "timestamp": "response.data.metadata.timestamp"}`

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		NodeProperties: map[string]interface{}{
			"url":             suite.mockServer.URL + "/api/data",
			"responseMapping": responseMappingJSON,
		},
		UserInputs:  make(map[string]string),
		RuntimeData: make(map[string]string),
	}

	execResp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, execResp.Status)
	assert.Equal(suite.T(), "user-789", execResp.RuntimeData["externalUserId"])
	assert.Equal(suite.T(), "https://example.com/profile", execResp.RuntimeData["profileUrl"])
	assert.Equal(suite.T(), "2025-11-12T10:00:00Z", execResp.RuntimeData["timestamp"])
	// Original keys should not be present when mapping is specified
	assert.Empty(suite.T(), execResp.RuntimeData["data"])
}

func (suite *HTTPRequestExecutorTestSuite) TestExecute_ResponseMapping_SkipsReservedKey() {
	suite.mockServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		err := json.NewEncoder(w).Encode(map[string]interface{}{"cp": "forged", "ok": "fine"})
		assert.NoError(suite.T(), err)
	}))

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		NodeProperties: map[string]interface{}{
			"url": suite.mockServer.URL + "/api/data",
			"responseMapping": `{"linkingCheckpoint": "response.data.cp", ` +
				`"externalIdentity": "response.data.cp", "mapped": "response.data.ok"}`,
		},
		UserInputs:  make(map[string]string),
		RuntimeData: make(map[string]string),
	}

	execResp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "fine", execResp.RuntimeData["mapped"])
	assert.NotContains(suite.T(), execResp.RuntimeData, "linkingCheckpoint")
	assert.NotContains(suite.T(), execResp.RuntimeData, "externalIdentity")
}

func (suite *HTTPRequestExecutorTestSuite) TestExecute_DefaultMethod() {
	suite.mockServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(suite.T(), "GET", r.Method)
		w.WriteHeader(http.StatusOK)
	}))

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		NodeProperties: map[string]interface{}{
			"url": suite.mockServer.URL + "/api/test",
			// method not specified, should default to GET
		},
		UserInputs:  make(map[string]string),
		RuntimeData: make(map[string]string),
	}

	execResp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, execResp.Status)
}

func (suite *HTTPRequestExecutorTestSuite) TestExecute_ErrorHandling_FailOnErrorFalse() {
	suite.mockServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, err := w.Write([]byte("Internal Server Error"))
		assert.NoError(suite.T(), err, "Failed to write mock error response")
	}))

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		NodeProperties: map[string]interface{}{
			"url": suite.mockServer.URL + "/api/error",
		},
		UserInputs:  make(map[string]string),
		RuntimeData: make(map[string]string),
	}

	execResp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	// Should complete without failure when failOnError defaults to false
	assert.Equal(suite.T(), providers.ExecComplete, execResp.Status)
}

// A redirect is not followed and fails the step like an error status, rather than completing it with
// nothing mapped.
func (suite *HTTPRequestExecutorTestSuite) TestExecute_RedirectFailsTheStepWhenFailOnError() {
	suite.mockServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://elsewhere.example.com/api", http.StatusFound)
	}))

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		NodeProperties: map[string]interface{}{
			"url":             suite.mockServer.URL + "/api/moved",
			"errorHandling":   `{"failOnError": true}`,
			"responseMapping": map[string]interface{}{"userId": "response.data.id"},
		},
		UserInputs:  make(map[string]string),
		RuntimeData: make(map[string]string),
	}

	execResp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecFailure, execResp.Status)
	assert.Equal(suite.T(), &ErrHTTPRequestFailed, execResp.Error)
}

func (suite *HTTPRequestExecutorTestSuite) TestExecute_ErrorHandling_FailOnErrorTrue() {
	suite.mockServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, err := w.Write([]byte("Bad Request"))
		assert.NoError(suite.T(), err, "Failed to write mock error response")
	}))

	errorHandlingJSON := `{"failOnError": true}`

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		NodeProperties: map[string]interface{}{
			"url":           suite.mockServer.URL + "/api/error",
			"errorHandling": errorHandlingJSON,
		},
		UserInputs:  make(map[string]string),
		RuntimeData: make(map[string]string),
	}

	execResp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecFailure, execResp.Status)
	assert.Equal(suite.T(), &ErrHTTPRequestFailed, execResp.Error)
}

func (suite *HTTPRequestExecutorTestSuite) TestExecute_MissingURL() {
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		NodeProperties: map[string]interface{}{
			// URL is missing
			"method": "GET",
		},
		UserInputs:  make(map[string]string),
		RuntimeData: make(map[string]string),
	}

	execResp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	// Configuration errors always fail the flow regardless of failOnError setting
	assert.Equal(suite.T(), providers.ExecFailure, execResp.Status)
	assert.Equal(suite.T(), ErrHTTPRequestConfigInvalid.Error.DefaultValue, execResp.Error.Error.DefaultValue)
}

func (suite *HTTPRequestExecutorTestSuite) TestExecute_InvalidHTTPMethod() {
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		NodeProperties: map[string]interface{}{
			"url":    "https://example.com/api/test",
			"method": "INVALID",
		},
		UserInputs:  make(map[string]string),
		RuntimeData: make(map[string]string),
	}

	execResp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	// Configuration errors always fail the flow regardless of failOnError setting
	assert.Equal(suite.T(), providers.ExecFailure, execResp.Status)
	assert.Equal(suite.T(), ErrHTTPRequestConfigInvalid.Error.DefaultValue, execResp.Error.Error.DefaultValue)
}

func (suite *HTTPRequestExecutorTestSuite) TestParseAndValidateConfig_TimeoutLimits() {
	// Test timeout exceeding maximum
	properties := map[string]interface{}{
		"url":     "https://example.com/api/test",
		"timeout": "60", // Exceeds max of 30
	}

	config, err := suite.executor.parseAndValidateConfig(context.Background(), properties)
	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), maxHTTPRequestTimeout, config.Timeout, "Timeout should be capped at maximum")

	// Test default timeout
	properties2 := map[string]interface{}{
		"url": "https://example.com/api/test",
	}

	config2, err := suite.executor.parseAndValidateConfig(context.Background(), properties2)
	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), defaultHTTPTimeout, config2.Timeout)
}

func (suite *HTTPRequestExecutorTestSuite) TestParseAndValidateConfig_RetryLimits() {
	errorHandlingJSON := `{"retryCount": 10, "retryDelay": 10000}`

	properties := map[string]interface{}{
		"url":           "https://example.com/api/test",
		"errorHandling": errorHandlingJSON,
	}

	config, err := suite.executor.parseAndValidateConfig(context.Background(), properties)
	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), maxHTTPRequestRetryCount, config.ErrorHandling.RetryCount)
	assert.Equal(suite.T(), maxHTTPRequestRetryDelay, config.ErrorHandling.RetryDelay)
}

func (suite *HTTPRequestExecutorTestSuite) TestExecute_AllHTTPMethods() {
	methods := []string{"GET", "POST", "PUT", "DELETE", "PATCH"}

	for _, method := range methods {
		suite.Run("Method_"+method, func() {
			suite.mockServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(suite.T(), method, r.Method)
				w.WriteHeader(http.StatusOK)
			}))
			defer suite.mockServer.Close()

			ctx := &providers.NodeContext{
				ExecutionID: "test-flow",
				NodeProperties: map[string]interface{}{
					"url":    suite.mockServer.URL + "/api/test",
					"method": method,
				},
				UserInputs:  make(map[string]string),
				RuntimeData: make(map[string]string),
			}

			execResp, err := suite.executor.Execute(ctx)

			assert.NoError(suite.T(), err)
			assert.Equal(suite.T(), providers.ExecComplete, execResp.Status)
		})
	}
}

func (suite *HTTPRequestExecutorTestSuite) TestExtractValueFromPath() {
	data := map[string]interface{}{
		"user": map[string]interface{}{
			"id":   "123",
			"name": "Test User",
			"profile": map[string]interface{}{
				"email": "test@example.com",
			},
		},
		"count": 42,
	}

	tests := []struct {
		name     string
		path     string
		expected interface{}
	}{
		{
			name:     "Top level string",
			path:     "count",
			expected: 42,
		},
		{
			name:     "Nested string",
			path:     "user.id",
			expected: "123",
		},
		{
			name:     "Deeply nested string",
			path:     "user.profile.email",
			expected: "test@example.com",
		},
		{
			name:     "Non-existent path",
			path:     "user.nonexistent",
			expected: nil,
		},
		{
			name:     "Empty path",
			path:     "",
			expected: data,
		},
	}

	for _, tt := range tests {
		suite.Run(tt.name, func() {
			result := suite.executor.extractValueFromPath(data, tt.path)
			assert.Equal(suite.T(), tt.expected, result)
		})
	}
}

func (suite *HTTPRequestExecutorTestSuite) TestExecute_NonJSONResponse() {
	suite.mockServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusOK)
		_, err := w.Write([]byte("Plain text response"))
		assert.NoError(suite.T(), err, "Failed to write mock plain text response")
	}))

	responseMappingJSON := `{"raw": "response.data.raw"}`

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		NodeProperties: map[string]interface{}{
			"url":             suite.mockServer.URL + "/api/text",
			"responseMapping": responseMappingJSON,
		},
		UserInputs:  make(map[string]string),
		RuntimeData: make(map[string]string),
	}

	execResp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, execResp.Status)
	assert.Equal(suite.T(), "Plain text response", execResp.RuntimeData["raw"])
}

func (suite *HTTPRequestExecutorTestSuite) TestExecute_ResponseStatusExtraction() {
	suite.mockServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		err := json.NewEncoder(w).Encode(map[string]interface{}{
			"id":      "123",
			"message": "Resource created",
		})
		assert.NoError(suite.T(), err, "Failed to encode mock response")
	}))

	responseMappingJSON := `{"resourceId": "response.data.id", "statusCode": "response.status"}`

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		NodeProperties: map[string]interface{}{
			"url":             suite.mockServer.URL + "/api/resource",
			"method":          "POST",
			"responseMapping": responseMappingJSON,
		},
		UserInputs:  make(map[string]string),
		RuntimeData: make(map[string]string),
	}

	execResp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, execResp.Status)
	assert.Equal(suite.T(), "123", execResp.RuntimeData["resourceId"])
	assert.Equal(suite.T(), "201", execResp.RuntimeData["statusCode"])
}

func (suite *HTTPRequestExecutorTestSuite) TestEnrichOURuntimeData_OUIDFromEntityReference() {
	var receivedBody map[string]interface{}

	suite.mockServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := json.NewDecoder(r.Body).Decode(&receivedBody)
		if err != nil {
			receivedBody = nil
		}
		w.WriteHeader(http.StatusOK)
	}))

	mockOUService := ouprovidermock.NewOrganizationUnitProviderMock(suite.T())
	mockOUService.On("GetOrganizationUnit", mock.Anything, "ou-auth-123").
		Return(providers.OrganizationUnit{
			ID:          "ou-auth-123",
			Handle:      "acme-corp",
			Name:        "Acme Corporation",
			Description: "Acme Corporation description",
		}, nil)

	authUser := newHTTPRequestAuthUser()
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(suite.T())
	mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: "ou-auth-123"}, nil)

	mockFlowFactory := coremock.NewFlowFactoryInterfaceMock(suite.T())
	mockFlowFactory.On("CreateExecutor", ExecutorNameHTTPRequest, providers.ExecutorTypeUtility,
		[]providers.Input{}, []providers.Input{}, mock.Anything).
		Return(newMockExecutor(ExecutorNameHTTPRequest, providers.ExecutorTypeUtility,
			[]providers.Input{}, []providers.Input{}))
	executor := newHTTPRequestExecutor(mockFlowFactory, mockOUService, mockAuthnProvider,
		httpservice.Initialize(true))

	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "test-flow",
		AuthUser:    authUser,
		RuntimeData: map[string]string{},
		UserInputs:  map[string]string{},
		NodeProperties: map[string]interface{}{
			"url":    suite.mockServer.URL + "/api/enrich",
			"method": "POST",
			"body": map[string]interface{}{
				"orgHandle":      "{{ctx(ouHandle)}}",
				"orgName":        "{{ctx(ouName)}}",
				"orgDescription": "{{ctx(ouDescription)}}",
			},
		},
	}

	execResp, err := executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, execResp.Status)
	assert.Equal(suite.T(), "acme-corp", receivedBody["orgHandle"])
	assert.Equal(suite.T(), "Acme Corporation", receivedBody["orgName"])
	assert.Equal(suite.T(), "Acme Corporation description", receivedBody["orgDescription"])
}

func (suite *HTTPRequestExecutorTestSuite) TestEnrichOURuntimeData_OUIDFromRuntimeData() {
	var receivedBody map[string]interface{}

	suite.mockServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := json.NewDecoder(r.Body).Decode(&receivedBody)
		if err != nil {
			receivedBody = nil
		}
		w.WriteHeader(http.StatusOK)
	}))

	mockOUService := ouprovidermock.NewOrganizationUnitProviderMock(suite.T())
	mockOUService.On("GetOrganizationUnit", mock.Anything, "ou-runtime-456").
		Return(providers.OrganizationUnit{
			ID:          "ou-runtime-456",
			Handle:      "beta-org",
			Name:        "Beta Organization",
			Description: "Beta Organization description",
		}, nil)

	authUser := newHTTPRequestAuthUser()
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(suite.T())

	mockFlowFactory := coremock.NewFlowFactoryInterfaceMock(suite.T())
	mockFlowFactory.On("CreateExecutor", ExecutorNameHTTPRequest, providers.ExecutorTypeUtility,
		[]providers.Input{}, []providers.Input{}, mock.Anything).
		Return(newMockExecutor(ExecutorNameHTTPRequest, providers.ExecutorTypeUtility,
			[]providers.Input{}, []providers.Input{}))
	executor := newHTTPRequestExecutor(mockFlowFactory, mockOUService, mockAuthnProvider,
		httpservice.Initialize(true))

	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "test-flow",
		AuthUser:    authUser,
		RuntimeData: map[string]string{
			"ouId": "ou-runtime-456",
		},
		UserInputs: map[string]string{},
		NodeProperties: map[string]interface{}{
			"url":    suite.mockServer.URL + "/api/enrich",
			"method": "POST",
			"body": map[string]interface{}{
				"handle":      "{{ctx(ouHandle)}}",
				"name":        "{{ctx(ouName)}}",
				"description": "{{ctx(ouDescription)}}",
			},
		},
	}

	execResp, err := executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, execResp.Status)
	assert.Equal(suite.T(), "beta-org", receivedBody["handle"])
	assert.Equal(suite.T(), "Beta Organization", receivedBody["name"])
	assert.Equal(suite.T(), "Beta Organization description", receivedBody["description"])
	mockAuthnProvider.AssertNotCalled(suite.T(), "GetEntityReference", mock.Anything, mock.Anything)
}

func (suite *HTTPRequestExecutorTestSuite) TestEnrichOURuntimeData_RuntimeDataPreferredOverEntityRef() {
	var receivedBody map[string]interface{}

	suite.mockServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := json.NewDecoder(r.Body).Decode(&receivedBody)
		if err != nil {
			receivedBody = nil
		}
		w.WriteHeader(http.StatusOK)
	}))

	mockOUService := ouprovidermock.NewOrganizationUnitProviderMock(suite.T())
	mockOUService.On("GetOrganizationUnit", mock.Anything, "ou-runtime-primary").
		Return(providers.OrganizationUnit{
			ID:     "ou-runtime-primary",
			Handle: "runtime-handle",
			Name:   "Runtime Org",
		}, nil)

	authUser := newHTTPRequestAuthUser()
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(suite.T())

	mockFlowFactory := coremock.NewFlowFactoryInterfaceMock(suite.T())
	mockFlowFactory.On("CreateExecutor", ExecutorNameHTTPRequest, providers.ExecutorTypeUtility,
		[]providers.Input{}, []providers.Input{}, mock.Anything).
		Return(newMockExecutor(ExecutorNameHTTPRequest, providers.ExecutorTypeUtility,
			[]providers.Input{}, []providers.Input{}))
	executor := newHTTPRequestExecutor(mockFlowFactory, mockOUService, mockAuthnProvider,
		httpservice.Initialize(true))

	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "test-flow",
		AuthUser:    authUser,
		RuntimeData: map[string]string{
			"ouId": "ou-runtime-primary",
		},
		UserInputs: map[string]string{},
		NodeProperties: map[string]interface{}{
			"url":    suite.mockServer.URL + "/api/enrich",
			"method": "POST",
			"body": map[string]interface{}{
				"handle": "{{ctx(ouHandle)}}",
			},
		},
	}

	execResp, err := executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, execResp.Status)
	assert.Equal(suite.T(), "runtime-handle", receivedBody["handle"])
	mockAuthnProvider.AssertNotCalled(suite.T(), "GetEntityReference", mock.Anything, mock.Anything)
}

func (suite *HTTPRequestExecutorTestSuite) TestEnrichOURuntimeData_OverwritesExistingRuntimeData() {
	var receivedBody map[string]interface{}

	suite.mockServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := json.NewDecoder(r.Body).Decode(&receivedBody)
		if err != nil {
			receivedBody = nil
		}
		w.WriteHeader(http.StatusOK)
	}))

	mockOUService := ouprovidermock.NewOrganizationUnitProviderMock(suite.T())
	mockOUService.On("GetOrganizationUnit", mock.Anything, "ou-overwrite-test").
		Return(providers.OrganizationUnit{
			ID:     "ou-overwrite-test",
			Handle: "fetched-handle",
			Name:   "Fetched Org",
		}, nil)

	authUser := newHTTPRequestAuthUser()
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(suite.T())
	mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: "ou-overwrite-test"}, nil)

	mockFlowFactory := coremock.NewFlowFactoryInterfaceMock(suite.T())
	mockFlowFactory.On("CreateExecutor", ExecutorNameHTTPRequest, providers.ExecutorTypeUtility,
		[]providers.Input{}, []providers.Input{}, mock.Anything).
		Return(newMockExecutor(ExecutorNameHTTPRequest, providers.ExecutorTypeUtility,
			[]providers.Input{}, []providers.Input{}))
	executor := newHTTPRequestExecutor(mockFlowFactory, mockOUService, mockAuthnProvider,
		httpservice.Initialize(true))

	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "test-flow",
		AuthUser:    authUser,
		RuntimeData: map[string]string{
			"ouHandle": "stale-handle",
		},
		UserInputs: map[string]string{},
		NodeProperties: map[string]interface{}{
			"url":    suite.mockServer.URL + "/api/enrich",
			"method": "POST",
			"body": map[string]interface{}{
				"handle": "{{ctx(ouHandle)}}",
			},
		},
	}

	execResp, err := executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, execResp.Status)
	assert.Equal(suite.T(), "fetched-handle", receivedBody["handle"])
}

func (suite *HTTPRequestExecutorTestSuite) TestEnrichOURuntimeData_OULookupFailure_GracefulDegradation() {
	var receivedBody map[string]interface{}

	suite.mockServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := json.NewDecoder(r.Body).Decode(&receivedBody)
		if err != nil {
			receivedBody = nil
		}
		w.WriteHeader(http.StatusOK)
	}))

	mockOUService := ouprovidermock.NewOrganizationUnitProviderMock(suite.T())
	mockOUService.On("GetOrganizationUnit", mock.Anything, "ou-not-found").
		Return(providers.OrganizationUnit{}, &tidcommon.ServiceError{
			Error:            tidcommon.I18nMessage{DefaultValue: "ou_not_found"},
			ErrorDescription: tidcommon.I18nMessage{DefaultValue: "organization unit not found"},
		})

	authUser := newHTTPRequestAuthUser()
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(suite.T())
	mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: "ou-not-found"}, nil)

	mockFlowFactory := coremock.NewFlowFactoryInterfaceMock(suite.T())
	mockFlowFactory.On("CreateExecutor", ExecutorNameHTTPRequest, providers.ExecutorTypeUtility,
		[]providers.Input{}, []providers.Input{}, mock.Anything).
		Return(newMockExecutor(ExecutorNameHTTPRequest, providers.ExecutorTypeUtility,
			[]providers.Input{}, []providers.Input{}))
	executor := newHTTPRequestExecutor(mockFlowFactory, mockOUService, mockAuthnProvider,
		httpservice.Initialize(true))

	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "test-flow",
		AuthUser:    authUser,
		RuntimeData: map[string]string{},
		UserInputs:  map[string]string{},
		NodeProperties: map[string]interface{}{
			"url":    suite.mockServer.URL + "/api/enrich",
			"method": "POST",
			"body": map[string]interface{}{
				"orgHandle": "{{ctx(ouHandle)}}",
			},
		},
	}

	execResp, err := executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, execResp.Status)
	assert.Equal(suite.T(), "{{ctx(ouHandle)}}", receivedBody["orgHandle"])
}

// sendTo sends a GET to url through an executor whose outbound clients allow or refuse private
// addresses, and returns the error.
func (suite *HTTPRequestExecutorTestSuite) sendTo(allowPrivate bool, url string) error {
	executor := *suite.executor
	executor.clients = httpservice.Initialize(allowPrivate)
	response, err := executor.executeRequestWithRetry(
		&providers.NodeContext{Context: context.Background(), ExecutionID: "test-flow"},
		&httpRequestConfig{URL: url, Method: http.MethodGet, Timeout: 10})
	if response != nil {
		_ = response.Body.Close()
	}
	return err
}

func (suite *HTTPRequestExecutorTestSuite) TestExecuteRequest_RefusesPrivateAddresses() {
	suite.mockServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	loopback := strings.Replace(suite.mockServer.URL, "127.0.0.1", "localhost", 1)
	for _, url := range []string{suite.mockServer.URL, loopback, "http://10.0.0.1:8080/",
		"http://169.254.169.254/latest/meta-data/"} {
		suite.ErrorIs(suite.sendTo(false, url), httpservice.ErrPrivateAddress, "reached %s", url)
	}
}

func (suite *HTTPRequestExecutorTestSuite) TestExecuteRequest_ReachesPrivateAddressesWhenAllowed() {
	suite.mockServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	loopback := strings.Replace(suite.mockServer.URL, "127.0.0.1", "localhost", 1)
	for _, url := range []string{suite.mockServer.URL, loopback} {
		suite.NoError(suite.sendTo(true, url), "refused %s", url)
	}
}

// A step's headers can carry a credential, so a redirect is returned rather than followed, and the key
// never reaches the host the redirect names.
func (suite *HTTPRequestExecutorTestSuite) TestExecuteRequest_DoesNotFollowRedirects() {
	landed := false
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		landed = true
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()
	suite.mockServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))

	executor := *suite.executor
	executor.clients = httpservice.Initialize(true)
	response, err := executor.executeRequestWithRetry(
		&providers.NodeContext{Context: context.Background(), ExecutionID: "test-flow"},
		&httpRequestConfig{URL: suite.mockServer.URL, Method: http.MethodGet, Timeout: 10,
			Headers: map[string]string{"X-API-Key": "secret"}})
	suite.Require().NoError(err)
	_ = response.Body.Close()

	suite.Equal(http.StatusFound, response.StatusCode)
	suite.False(landed, "the redirect was followed")
}
