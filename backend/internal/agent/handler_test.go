// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/thunder-id/thunderid/internal/agent/model"
	inboundmodel "github.com/thunder-id/thunderid/internal/inboundclient/model"
	"github.com/thunder-id/thunderid/internal/system/error/apierror"
	"github.com/thunder-id/thunderid/internal/system/resourcedependency"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/system/utils"
	"github.com/thunder-id/thunderid/tests/mocks/agentmock"
)

type InlineStubAgentService struct {
	OnCreateAgent func(
		ctx context.Context, agent *providers.Agent,
	) (*model.AgentCompleteResponse, *tidcommon.ServiceError)
	OnUpdateAgent func(
		ctx context.Context, id string, req *model.UpdateAgentRequest,
	) (*model.AgentCompleteResponse, *tidcommon.ServiceError)
	OnGetAgent func(
		ctx context.Context, id string, inc bool,
	) (*model.AgentGetResponse, *tidcommon.ServiceError)
	OnDeleteAgent  func(ctx context.Context, id string) *tidcommon.ServiceError
	OnGetAgentList func(
		ctx context.Context, limit, offset int, filters map[string]interface{}, inc bool,
	) (*model.AgentListResponse, *tidcommon.ServiceError)
	OnGetOrganizationAgentList func(
		ctx context.Context, limit, offset int, filters map[string]interface{}, inc, includeAll bool,
	) (*model.AgentListResponse, *tidcommon.ServiceError)
	OnGetAgentListByProject func(
		ctx context.Context, projectID string, limit, offset int, filters map[string]interface{}, inc bool,
	) (*model.AgentListResponse, *tidcommon.ServiceError)
	OnGetAgentGroups func(
		ctx context.Context, id string, limit, offset int,
	) (*model.AgentGroupListResponse, *tidcommon.ServiceError)
	OnGetAgentRoles func(
		ctx context.Context, id string, limit, offset int,
	) (*model.AgentRoleListResponse, *tidcommon.ServiceError)
}

func (s *InlineStubAgentService) GetAgentByClientID(
	context.Context, string, bool) (*model.AgentGetResponse, *tidcommon.ServiceError) {
	return &model.AgentGetResponse{}, nil
}

func (s *InlineStubAgentService) GetAgentListByOwner(context.Context, string, int, int,
	map[string]interface{}, bool) (*model.AgentListResponse, *tidcommon.ServiceError) {
	return &model.AgentListResponse{}, nil
}

func (s *InlineStubAgentService) RegenerateAgentSecret(context.Context, string) (
	*model.ClientSecretResponse, *tidcommon.ServiceError) {
	return nil, nil
}

func (s *InlineStubAgentService) ValidateClientSecretRegeneration(context.Context,
	string) *tidcommon.ServiceError {
	return nil
}

func (s *InlineStubAgentService) CreateAgent(
	ctx context.Context, agent *providers.Agent) (*model.AgentCompleteResponse, *tidcommon.ServiceError) {
	if s.OnCreateAgent != nil {
		return s.OnCreateAgent(ctx, agent)
	}
	return &model.AgentCompleteResponse{}, nil
}

func (s *InlineStubAgentService) UpdateAgentCredentials(
	context.Context, string, json.RawMessage,
) *tidcommon.ServiceError {
	return nil
}

func (s *InlineStubAgentService) UpdateOwnedAgentCredentials(
	context.Context, string, string, providers.AgentKind, json.RawMessage,
) *tidcommon.ServiceError {
	return nil
}

func (s *InlineStubAgentService) ValidateRemoveAgentCredential(
	context.Context, string, string,
) (providers.AgentCredentialReset, *tidcommon.ServiceError) {
	return providers.AgentCredentialReset{}, nil
}

func (s *InlineStubAgentService) RemoveAgentCredential(
	context.Context, string, string,
) (string, *tidcommon.ServiceError) {
	return "", nil
}

func (s *InlineStubAgentService) IsAgentCredentialResetCurrent(
	context.Context, string, string, string,
) (bool, *tidcommon.ServiceError) {
	return false, nil
}

func (s *InlineStubAgentService) UpdateAgent(
	ctx context.Context, id string, req *model.UpdateAgentRequest,
) (*model.AgentCompleteResponse, *tidcommon.ServiceError) {
	if s.OnUpdateAgent != nil {
		return s.OnUpdateAgent(ctx, id, req)
	}
	return &model.AgentCompleteResponse{}, nil
}

func (s *InlineStubAgentService) GetAgent(
	ctx context.Context, id string, inc bool) (*model.AgentGetResponse, *tidcommon.ServiceError) {
	if s.OnGetAgent != nil {
		return s.OnGetAgent(ctx, id, inc)
	}
	return &model.AgentGetResponse{}, nil
}

func (s *InlineStubAgentService) DeleteAgent(
	ctx context.Context, id string) *tidcommon.ServiceError {
	if s.OnDeleteAgent != nil {
		return s.OnDeleteAgent(ctx, id)
	}
	return nil
}

func (s *InlineStubAgentService) GetAgentList(
	ctx context.Context, limit, offset int, filters map[string]interface{}, inc bool,
) (*model.AgentListResponse, *tidcommon.ServiceError) {
	if s.OnGetAgentList != nil {
		return s.OnGetAgentList(ctx, limit, offset, filters, inc)
	}
	return &model.AgentListResponse{Agents: []model.BasicAgentResponse{}, Links: []utils.Link{}}, nil
}

func (s *InlineStubAgentService) GetOrganizationAgentList(
	ctx context.Context, limit, offset int, filters map[string]interface{}, inc, includeAll bool,
) (*model.AgentListResponse, *tidcommon.ServiceError) {
	if s.OnGetOrganizationAgentList != nil {
		return s.OnGetOrganizationAgentList(ctx, limit, offset, filters, inc, includeAll)
	}
	return &model.AgentListResponse{Agents: []model.BasicAgentResponse{}, Links: []utils.Link{}}, nil
}

func (s *InlineStubAgentService) GetAgentListByProject(
	ctx context.Context, projectID string, limit, offset int, filters map[string]interface{}, inc bool,
) (*model.AgentListResponse, *tidcommon.ServiceError) {
	if s.OnGetAgentListByProject != nil {
		return s.OnGetAgentListByProject(ctx, projectID, limit, offset, filters, inc)
	}
	return &model.AgentListResponse{Agents: []model.BasicAgentResponse{}, Links: []utils.Link{}}, nil
}

func (s *InlineStubAgentService) GetAgentGroups(
	ctx context.Context, id string, limit, offset int) (*model.AgentGroupListResponse, *tidcommon.ServiceError) {
	if s.OnGetAgentGroups != nil {
		return s.OnGetAgentGroups(ctx, id, limit, offset)
	}
	return &model.AgentGroupListResponse{}, nil
}

func (s *InlineStubAgentService) GetAgentRoles(
	ctx context.Context, id string, limit, offset int) (*model.AgentRoleListResponse, *tidcommon.ServiceError) {
	if s.OnGetAgentRoles != nil {
		return s.OnGetAgentRoles(ctx, id, limit, offset)
	}
	return &model.AgentRoleListResponse{}, nil
}

func (s *InlineStubAgentService) ValidateAgent(
	ctx context.Context, agent *providers.Agent, flowID string,
) (string, string, inboundmodel.InboundClient, *tidcommon.ServiceError) {
	return "", "", inboundmodel.InboundClient{}, nil
}

func (s *InlineStubAgentService) GetResourceDependencies(
	ctx context.Context, resourceType, id string) ([]resourcedependency.ResourceDependency, error) {
	return nil, nil
}

func (s *InlineStubAgentService) SetDependencyRegistry(resourcedependency.Registry) {}

func (s *InlineStubAgentService) GetClientRules(
	ctx context.Context, agentID string,
) (*providers.ClientRules, *tidcommon.ServiceError) {
	return nil, nil
}

func (s *InlineStubAgentService) GetOwnedAgent(
	ctx context.Context, ownerID, agentID string, includeDisplay bool,
) (*model.AgentGetResponse, *tidcommon.ServiceError) {
	return nil, nil
}

func (s *InlineStubAgentService) GetOwnedAgents(
	ctx context.Context, ownerID string, kind providers.AgentKind, limit, offset int,
) (*model.AgentListResponse, *tidcommon.ServiceError) {
	return nil, nil
}

func (s *InlineStubAgentService) UpdateOwnedAgent(
	ctx context.Context, ownerID, agentID string, kind providers.AgentKind, req *model.UpdateOwnedAgentRequest,
) (*model.AgentCompleteResponse, *tidcommon.ServiceError) {
	return nil, nil
}

func (s *InlineStubAgentService) DeleteOwnedAgent(
	ctx context.Context, ownerID, agentID string, kind providers.AgentKind,
) *tidcommon.ServiceError {
	return nil
}

func (s *InlineStubAgentService) SuspendOwnedAgent(
	ctx context.Context, ownerID, agentID string, kind providers.AgentKind,
) *tidcommon.ServiceError {
	return nil
}

func (s *InlineStubAgentService) UnsuspendOwnedAgent(
	ctx context.Context, ownerID, agentID string, kind providers.AgentKind,
) *tidcommon.ServiceError {
	return nil
}

func (s *InlineStubAgentService) CascadeDeleteDependencies(
	ctx context.Context, resourceType, id string,
) (int, error) {
	return 0, nil
}

func (s *InlineStubAgentService) SuspendOwnedAgents(
	ctx context.Context, ownerID string, kind providers.AgentKind,
) (int, *tidcommon.ServiceError) {
	return 0, nil
}

func TestHandleAgentPostRequest_Success(t *testing.T) {
	stubService := &InlineStubAgentService{
		OnCreateAgent: func(
			ctx context.Context, agent *providers.Agent,
		) (*model.AgentCompleteResponse, *tidcommon.ServiceError) {
			return &model.AgentCompleteResponse{ID: "agent-123"}, nil
		},
	}
	handler := newAgentHandler(stubService)
	goodJSON := `{"ouId": "ou-123", "type": "worker", "attributes": {"name": "Valid Agent Name"},` +
		`"owner": {"id": "admin-id"}}`
	req := httptest.NewRequest(http.MethodPost, "/agents", bytes.NewBufferString(goodJSON))
	w := httptest.NewRecorder()

	handler.HandleAgentPostRequest(w, req)
	assert.Equal(t, http.StatusCreated, w.Code)
}

func TestHandleAgentPostRequest_PassesDelegatedToTheService(t *testing.T) {
	tests := []struct {
		name      string
		body      string
		delegated bool
	}{
		{"DelegatedSet", `{"ouId": "ou-123", "type": "worker", "delegated": true}`, true},
		{"DelegatedAbsent", `{"ouId": "ou-123", "type": "worker"}`, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var received *providers.Agent
			stubService := &InlineStubAgentService{
				OnCreateAgent: func(
					ctx context.Context, agent *providers.Agent,
				) (*model.AgentCompleteResponse, *tidcommon.ServiceError) {
					received = agent
					return &model.AgentCompleteResponse{ID: "agent-123"}, nil
				},
			}
			handler := newAgentHandler(stubService)
			req := httptest.NewRequest(http.MethodPost, "/agents", bytes.NewBufferString(tt.body))
			w := httptest.NewRecorder()

			handler.HandleAgentPostRequest(w, req)

			assert.Equal(t, http.StatusCreated, w.Code)
			if assert.NotNil(t, received) {
				assert.Equal(t, tt.delegated, received.Delegated)
			}
		})
	}
}

func TestHandleAgentPostRequest_PassesValidUntil(t *testing.T) {
	var received *string
	stubService := &InlineStubAgentService{
		OnCreateAgent: func(
			ctx context.Context, agent *providers.Agent,
		) (*model.AgentCompleteResponse, *tidcommon.ServiceError) {
			received = agent.ValidUntil
			return &model.AgentCompleteResponse{ID: "agent-123"}, nil
		},
	}
	handler := newAgentHandler(stubService)
	body := `{"ouId": "ou-123", "type": "worker", "validUntil": "2027-03-31T00:00:00Z"}`
	req := httptest.NewRequest(http.MethodPost, "/agents", bytes.NewBufferString(body))
	w := httptest.NewRecorder()

	handler.HandleAgentPostRequest(w, req)
	assert.Equal(t, http.StatusCreated, w.Code)
	if assert.NotNil(t, received) {
		assert.Equal(t, "2027-03-31T00:00:00Z", *received)
	}
}

func TestHandleAgentPutRequest_DistinguishesAbsentAndNullValidUntil(t *testing.T) {
	for body, want := range map[string]string{
		`{"type": "worker"}`:                     "",
		`{"type": "worker", "validUntil": null}`: "null",
	} {
		var received json.RawMessage
		stubService := &InlineStubAgentService{
			OnUpdateAgent: func(
				ctx context.Context, id string, req *model.UpdateAgentRequest,
			) (*model.AgentCompleteResponse, *tidcommon.ServiceError) {
				received = req.ValidUntil
				return &model.AgentCompleteResponse{ID: id}, nil
			},
		}
		handler := newAgentHandler(stubService)
		req := httptest.NewRequest(http.MethodPut, "/agents/agent-123", bytes.NewBufferString(body))
		req.SetPathValue("id", "agent-123")
		w := httptest.NewRecorder()

		handler.HandleAgentPutRequest(w, req)
		assert.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, want, string(received))
	}
}

func TestHandleAgentPostRequest_PassesTheProject(t *testing.T) {
	var received *providers.Agent
	stubService := &InlineStubAgentService{
		OnCreateAgent: func(
			ctx context.Context, agent *providers.Agent,
		) (*model.AgentCompleteResponse, *tidcommon.ServiceError) {
			received = agent
			return &model.AgentCompleteResponse{ID: "agent-123"}, nil
		},
	}
	handler := newAgentHandler(stubService)
	req := httptest.NewRequest(http.MethodPost, "/agents",
		bytes.NewBufferString(`{"projectId": "project-1", "type": "worker"}`))
	w := httptest.NewRecorder()

	handler.HandleAgentPostRequest(w, req)

	assert.Equal(t, http.StatusCreated, w.Code)
	if assert.NotNil(t, received) {
		assert.Equal(t, "project-1", received.ProjectID)
		assert.Empty(t, received.OUID)
	}
}

func TestHandleAgentPostRequest_ValidationError(t *testing.T) {
	stubService := &InlineStubAgentService{}
	handler := newAgentHandler(stubService)
	badJSON := `{"ouId": "ou-123", "attributes": {"name": "ab"}}`
	req := httptest.NewRequest(http.MethodPost, "/agents", bytes.NewBufferString(badJSON))
	w := httptest.NewRecorder()

	handler.HandleAgentPostRequest(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleAgentPostRequest_InvalidJSONFormat(t *testing.T) {
	stubService := &InlineStubAgentService{}
	handler := newAgentHandler(stubService)
	req := httptest.NewRequest(http.MethodPost, "/agents", bytes.NewBufferString(`{bad`))
	w := httptest.NewRecorder()

	handler.HandleAgentPostRequest(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleAgentPostRequest_OwnerOfTheWrongType(t *testing.T) {
	bodies := map[string]string{
		"owner is a string":      `{"ouId":"ou-123","attributes":{"name":"Agent"},"owner":"user-1"}`,
		"owner id is a number":   `{"ouId":"ou-123","attributes":{"name":"Agent"},"owner":{"id":1}}`,
		"owner idType is a list": `{"ouId":"ou-123","attributes":{"name":"Agent"},"owner":{"id":"user-1","idType":[]}}`,
		"isLocal is a number":    `{"ouId":"ou-123","attributes":{"name":"Agent"},"owner":{"id":"user-1","isLocal":1}}`,
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			handler := newAgentHandler(agentmock.NewAgentServiceInterfaceMock(t))
			req := httptest.NewRequest(http.MethodPost, "/agents", bytes.NewBufferString(body))
			w := httptest.NewRecorder()

			handler.HandleAgentPostRequest(w, req)

			assert.Equal(t, http.StatusBadRequest, w.Code)
			assert.Contains(t, w.Body.String(), ErrorInvalidOwner.Code)
		})
	}
}

func TestHandleAgentPostRequest_OtherFieldOfTheWrongType(t *testing.T) {
	handler := newAgentHandler(agentmock.NewAgentServiceInterfaceMock(t))
	body := `{"ouId":"ou-123","attributes":{"name":"Agent"},"delegated":"yes"}`
	req := httptest.NewRequest(http.MethodPost, "/agents", bytes.NewBufferString(body))
	w := httptest.NewRecorder()

	handler.HandleAgentPostRequest(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), ErrorInvalidRequestFormat.Code)
}

func TestHandleAgentPutRequest_Success(t *testing.T) {
	stubService := &InlineStubAgentService{}
	handler := newAgentHandler(stubService)
	goodJSON := `{"attributes": {"name": "Updated Valid Name"}}`
	req := httptest.NewRequest(http.MethodPut, "/agents/agent-123", bytes.NewBufferString(goodJSON))
	req.SetPathValue("id", "agent-123")
	w := httptest.NewRecorder()

	handler.HandleAgentPutRequest(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestHandleAgentPutRequest_ReportsTheDerivedStatus(t *testing.T) {
	mockSvc := agentmock.NewAgentServiceInterfaceMock(t)
	mockSvc.EXPECT().UpdateAgent(mock.Anything, "agent-123", mock.MatchedBy(func(req *model.UpdateAgentRequest) bool {
		return string(req.Attributes) == `{"name":"Updated Valid Name"}`
	})).Return(&model.AgentCompleteResponse{ID: "agent-123",
		Status: &providers.AccessStatusReport{Value: providers.AccessStatusActive}}, nil).Once()
	handler := newAgentHandler(mockSvc)
	body := `{"attributes":{"name":"Updated Valid Name"},"status":{"value":"SUSPENDED"}}`
	req := httptest.NewRequest(http.MethodPut, "/agents/agent-123", bytes.NewBufferString(body))
	req.SetPathValue("id", "agent-123")
	w := httptest.NewRecorder()

	handler.HandleAgentPutRequest(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	var response struct {
		Status json.RawMessage `json:"status"`
	}
	assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
	assert.JSONEq(t, `{"value":"ACTIVE"}`, string(response.Status))
}

func TestHandleAgentPutRequest_ValidationError(t *testing.T) {
	stubService := &InlineStubAgentService{
		OnUpdateAgent: func(
			ctx context.Context, id string, req *model.UpdateAgentRequest,
		) (*model.AgentCompleteResponse, *tidcommon.ServiceError) {
			return nil, &tidcommon.ServiceError{
				Code: "AGENT-4001",
				Type: tidcommon.ClientErrorType,
				Error: tidcommon.I18nMessage{
					Key:          "error.agent.validation_failed",
					DefaultValue: "Validation Failed",
				},
				ErrorDescription: tidcommon.I18nMessage{
					Key:          "error.agent.invalid_name_length",
					DefaultValue: "Agent name must be between 3 and 100 characters",
				},
			}
		},
	}
	handler := newAgentHandler(stubService)
	badJSON := `{"attributes": {"name": "a"}}`
	req := httptest.NewRequest(http.MethodPut, "/agents/agent-123", bytes.NewBufferString(badJSON))
	req.SetPathValue("id", "agent-123")
	w := httptest.NewRecorder()

	handler.HandleAgentPutRequest(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleAgentPutRequest_MissingID(t *testing.T) {
	stubService := &InlineStubAgentService{}
	handler := newAgentHandler(stubService)
	req := httptest.NewRequest(http.MethodPut, "/agents/", bytes.NewBufferString(`{}`))
	req.SetPathValue("id", "")
	w := httptest.NewRecorder()

	handler.HandleAgentPutRequest(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleAgentPutRequest_InvalidJSONFormat(t *testing.T) {
	stubService := &InlineStubAgentService{}
	handler := newAgentHandler(stubService)
	req := httptest.NewRequest(http.MethodPut, "/agents/agent-123", bytes.NewBufferString(`{bad`))
	req.SetPathValue("id", "agent-123")
	w := httptest.NewRecorder()

	handler.HandleAgentPutRequest(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleAgentPutRequest_OwnerOfTheWrongType(t *testing.T) {
	handler := newAgentHandler(agentmock.NewAgentServiceInterfaceMock(t))
	body := `{"attributes":{"name":"Agent"},"owner":"user-1"}`
	req := httptest.NewRequest(http.MethodPut, "/agents/agent-123", bytes.NewBufferString(body))
	req.SetPathValue("id", "agent-123")
	w := httptest.NewRecorder()

	handler.HandleAgentPutRequest(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), ErrorInvalidOwner.Code)
}

// The handler forwards the kind as given; the agent service refuses an unknown kind and applies the rules
// for a personal agent (an owner that is a user, and the personal grant types).
func TestHandleAgentPostRequest_KindForwarded(t *testing.T) {
	for _, kind := range []providers.AgentKind{providers.AgentKindPersonalAssistant, "personal_assistant"} {
		t.Run(string(kind), func(t *testing.T) {
			var forwarded providers.AgentKind
			stubService := &InlineStubAgentService{
				OnCreateAgent: func(
					ctx context.Context, agent *providers.Agent,
				) (*model.AgentCompleteResponse, *tidcommon.ServiceError) {
					forwarded = agent.Kind
					return &model.AgentCompleteResponse{}, nil
				},
			}
			handler := newAgentHandler(stubService)
			body := `{"ouId": "ou-123", "type": "worker", "attributes": {"name": "Valid Agent Name"},
				"kind": "` + string(kind) + `"}`
			req := httptest.NewRequest(http.MethodPost, "/agents", bytes.NewBufferString(body))
			w := httptest.NewRecorder()

			handler.HandleAgentPostRequest(w, req)
			assert.Equal(t, http.StatusCreated, w.Code)
			assert.Equal(t, kind, forwarded)
		})
	}
}

func TestHandleAgentGetRequest_Success(t *testing.T) {
	stubService := &InlineStubAgentService{}
	handler := newAgentHandler(stubService)
	req := httptest.NewRequest(http.MethodGet, "/agents/agent-123", nil)
	req.SetPathValue("id", "agent-123")
	w := httptest.NewRecorder()

	handler.HandleAgentGetRequest(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestHandleAgentGetRequest_MissingID(t *testing.T) {
	stubService := &InlineStubAgentService{}
	handler := newAgentHandler(stubService)
	req := httptest.NewRequest(http.MethodGet, "/agents/", nil)
	req.SetPathValue("id", "")
	w := httptest.NewRecorder()

	handler.HandleAgentGetRequest(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleAgentDeleteRequest_Success(t *testing.T) {
	stubService := &InlineStubAgentService{}
	handler := newAgentHandler(stubService)
	req := httptest.NewRequest(http.MethodDelete, "/agents/agent-123", nil)
	req.SetPathValue("id", "agent-123")
	w := httptest.NewRecorder()

	handler.HandleAgentDeleteRequest(w, req)
	assert.Equal(t, http.StatusNoContent, w.Code)
}

func TestHandleAgentDeleteRequest_MissingID(t *testing.T) {
	stubService := &InlineStubAgentService{}
	handler := newAgentHandler(stubService)
	req := httptest.NewRequest(http.MethodDelete, "/agents/", nil)
	req.SetPathValue("id", "")
	w := httptest.NewRecorder()

	handler.HandleAgentDeleteRequest(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

// The new secret is returned once, and the response is never cached.
func TestHandleClientSecretRegenerateRequest_ReturnsTheSecret(t *testing.T) {
	service := agentmock.NewAgentServiceInterfaceMock(t)
	service.EXPECT().RegenerateAgentSecret(mock.Anything, "agent-123").
		Return(&model.ClientSecretResponse{ClientSecret: "fresh", RevocationIncomplete: true}, nil).Once()
	handler := newAgentHandler(service)
	req := httptest.NewRequest(http.MethodPost, "/agents/agent-123/client-secret/regenerate", nil)
	req.SetPathValue("id", "agent-123")
	w := httptest.NewRecorder()

	handler.HandleClientSecretRegenerateRequest(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	assert.JSONEq(t, `{"clientSecret":"fresh","revocationIncomplete":true}`, w.Body.String())
}

// A refusal is reported with the service's status, and no secret.
func TestHandleClientSecretRegenerateRequest_ReportsARefusal(t *testing.T) {
	service := agentmock.NewAgentServiceInterfaceMock(t)
	service.EXPECT().RegenerateAgentSecret(mock.Anything, "agent-123").
		Return(nil, &ErrorClientSecretNotUsed).Once()
	handler := newAgentHandler(service)
	req := httptest.NewRequest(http.MethodPost, "/agents/agent-123/client-secret/regenerate", nil)
	req.SetPathValue("id", "agent-123")
	w := httptest.NewRecorder()

	handler.HandleClientSecretRegenerateRequest(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), ErrorClientSecretNotUsed.Code)
	assert.NotContains(t, w.Body.String(), "clientSecret")
}

func TestHandleClientSecretRegenerateRequest_MissingID(t *testing.T) {
	handler := newAgentHandler(&InlineStubAgentService{})
	req := httptest.NewRequest(http.MethodPost, "/agents//client-secret/regenerate", nil)
	req.SetPathValue("id", "")
	w := httptest.NewRecorder()

	handler.HandleClientSecretRegenerateRequest(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleAgentCredentialUpdateRequest_UpdatesTheCredentials(t *testing.T) {
	service := agentmock.NewAgentServiceInterfaceMock(t)
	service.EXPECT().UpdateAgentCredentials(mock.Anything, "agent-123", json.RawMessage(`{"password":"s3cret"}`)).
		Return(nil).Once()
	req := httptest.NewRequest(http.MethodPost, "/agents/agent-123/update-credentials",
		strings.NewReader(`{"credentials":{"password":"s3cret"}}`))
	req.SetPathValue("id", "agent-123")
	w := httptest.NewRecorder()

	newAgentHandler(service).HandleAgentCredentialUpdateRequest(w, req)

	assert.Equal(t, http.StatusNoContent, w.Code)
	assert.Empty(t, w.Body.String())
}

// A body without credentials is passed on, and the service refuses it.
func TestHandleAgentCredentialUpdateRequest_ReportsARefusal(t *testing.T) {
	service := agentmock.NewAgentServiceInterfaceMock(t)
	service.EXPECT().UpdateAgentCredentials(mock.Anything, "agent-123", json.RawMessage(nil)).
		Return(&ErrorInvalidRequestFormat).Once()
	req := httptest.NewRequest(http.MethodPost, "/agents/agent-123/update-credentials", strings.NewReader(`{}`))
	req.SetPathValue("id", "agent-123")
	w := httptest.NewRecorder()

	newAgentHandler(service).HandleAgentCredentialUpdateRequest(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), ErrorInvalidRequestFormat.Code)
}

// An administrator's request for a personal agent is refused.
func TestHandleAgentCredentialUpdateRequest_RefusesAPersonalAgent(t *testing.T) {
	service := agentmock.NewAgentServiceInterfaceMock(t)
	service.EXPECT().UpdateAgentCredentials(mock.Anything, "agent-123", mock.Anything).
		Return(&ErrorPersonalAgentCredentialsNotUpdatable).Once()
	req := httptest.NewRequest(http.MethodPost, "/agents/agent-123/update-credentials",
		strings.NewReader(`{"credentials":{"password":"s3cret"}}`))
	req.SetPathValue("id", "agent-123")
	w := httptest.NewRecorder()

	newAgentHandler(service).HandleAgentCredentialUpdateRequest(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), ErrorPersonalAgentCredentialsNotUpdatable.Code)
}

func TestHandleAgentCredentialUpdateRequest_ReportsAServiceError(t *testing.T) {
	service := agentmock.NewAgentServiceInterfaceMock(t)
	service.EXPECT().UpdateAgentCredentials(mock.Anything, "agent-123", mock.Anything).
		Return(&ErrorAgentNotFound).Once()
	req := httptest.NewRequest(http.MethodPost, "/agents/agent-123/update-credentials",
		strings.NewReader(`{"credentials":{"password":"s3cret"}}`))
	req.SetPathValue("id", "agent-123")
	w := httptest.NewRecorder()

	newAgentHandler(service).HandleAgentCredentialUpdateRequest(w, req)

	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Contains(t, w.Body.String(), ErrorAgentNotFound.Code)
}

func TestHandleAgentCredentialUpdateRequest_InvalidBody(t *testing.T) {
	handler := newAgentHandler(agentmock.NewAgentServiceInterfaceMock(t))
	req := httptest.NewRequest(http.MethodPost, "/agents/agent-123/update-credentials", strings.NewReader(`{`))
	req.SetPathValue("id", "agent-123")
	w := httptest.NewRecorder()

	handler.HandleAgentCredentialUpdateRequest(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), ErrorInvalidRequestFormat.Code)
}

func TestHandleAgentCredentialUpdateRequest_MissingID(t *testing.T) {
	handler := newAgentHandler(agentmock.NewAgentServiceInterfaceMock(t))
	req := httptest.NewRequest(http.MethodPost, "/agents//update-credentials",
		strings.NewReader(`{"credentials":{"password":"s3cret"}}`))
	req.SetPathValue("id", "")
	w := httptest.NewRecorder()

	handler.HandleAgentCredentialUpdateRequest(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleOwnedAgentCredentialUpdateRequest_UpdatesTheCredentials(t *testing.T) {
	service := agentmock.NewAgentServiceInterfaceMock(t)
	service.EXPECT().UpdateOwnedAgentCredentials(mock.Anything, "user-1", "agent-123",
		providers.AgentKindPersonalAssistant, json.RawMessage(`{"password":"s3cret"}`)).Return(nil).Once()
	req := ownerRequestWithBody(http.MethodPost, "/users/me/agents/agent-123/update-credentials",
		`{"attributes":{"password":"s3cret"}}`, "user-1", false)
	req.SetPathValue("id", "agent-123")
	w := httptest.NewRecorder()

	newAgentHandler(service).HandleOwnedAgentCredentialUpdateRequest(w, req)

	assert.Equal(t, http.StatusNoContent, w.Code)
	assert.Empty(t, w.Body.String())
}

// A body without credentials is passed on, and the service refuses it.
func TestHandleOwnedAgentCredentialUpdateRequest_ReportsARefusal(t *testing.T) {
	service := agentmock.NewAgentServiceInterfaceMock(t)
	service.EXPECT().UpdateOwnedAgentCredentials(mock.Anything, "user-1", "agent-123",
		providers.AgentKindPersonalAssistant, json.RawMessage(nil)).Return(&ErrorInvalidRequestFormat).Once()
	req := ownerRequestWithBody(http.MethodPost, "/users/me/agents/agent-123/update-credentials", `{}`,
		"user-1", false)
	req.SetPathValue("id", "agent-123")
	w := httptest.NewRecorder()

	newAgentHandler(service).HandleOwnedAgentCredentialUpdateRequest(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), ErrorInvalidRequestFormat.Code)
}

// An agent that is not the caller's personal agent is not found.
func TestHandleOwnedAgentCredentialUpdateRequest_ReportsAServiceError(t *testing.T) {
	service := agentmock.NewAgentServiceInterfaceMock(t)
	service.EXPECT().UpdateOwnedAgentCredentials(mock.Anything, "user-1", "agent-123",
		providers.AgentKindPersonalAssistant, mock.Anything).Return(&ErrorAgentNotFound).Once()
	req := ownerRequestWithBody(http.MethodPost, "/users/me/agents/agent-123/update-credentials",
		`{"attributes":{"password":"s3cret"}}`, "user-1", false)
	req.SetPathValue("id", "agent-123")
	w := httptest.NewRecorder()

	newAgentHandler(service).HandleOwnedAgentCredentialUpdateRequest(w, req)

	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Contains(t, w.Body.String(), ErrorAgentNotFound.Code)
}

func TestHandleOwnedAgentCredentialUpdateRequest_InvalidBody(t *testing.T) {
	handler := newAgentHandler(agentmock.NewAgentServiceInterfaceMock(t))
	req := ownerRequestWithBody(http.MethodPost, "/users/me/agents/agent-123/update-credentials", `{`, "user-1", false)
	req.SetPathValue("id", "agent-123")
	w := httptest.NewRecorder()

	handler.HandleOwnedAgentCredentialUpdateRequest(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), ErrorInvalidRequestFormat.Code)
}

// A refusal for an old sign-in is answered 401 with the RFC 9470 challenge.
func TestHandleOwnedAgentCredentialUpdateRequest_RecentAuthenticationRequired(t *testing.T) {
	service := agentmock.NewAgentServiceInterfaceMock(t)
	service.EXPECT().UpdateOwnedAgentCredentials(mock.Anything, "user-1", "agent-123",
		providers.AgentKindPersonalAssistant, mock.Anything).Return(apierror.ErrRecentAuthenticationRequired.
		WithParams(map[string]string{apierror.ErrorParamMaxAge: "300"})).Once()
	req := ownerRequestWithBody(http.MethodPost, "/users/me/agents/agent-123/update-credentials",
		`{"attributes":{"password":"s3cret"}}`, "user-1", false)
	req.SetPathValue("id", "agent-123")
	w := httptest.NewRecorder()

	newAgentHandler(service).HandleOwnedAgentCredentialUpdateRequest(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Contains(t, w.Header().Get("WWW-Authenticate"), `max_age="300"`)
	assert.Contains(t, w.Body.String(), apierror.ErrRecentAuthenticationRequired.Code)
}

// No token is 401 and a delegated token is 403, and neither reaches the service.
func TestHandleOwnedAgentCredentialUpdateRequest_CallerGuards(t *testing.T) {
	handler := newAgentHandler(agentmock.NewAgentServiceInterfaceMock(t))
	cases := []struct {
		name      string
		subject   string
		delegated bool
		want      int
	}{
		{name: "no token", want: http.StatusUnauthorized},
		{name: "delegated token", subject: "user-1", delegated: true, want: http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := ownerRequestWithBody(http.MethodPost, "/users/me/agents/agent-123/update-credentials",
				`{"attributes":{"password":"s3cret"}}`, tc.subject, tc.delegated)
			req.SetPathValue("id", "agent-123")
			w := httptest.NewRecorder()

			handler.HandleOwnedAgentCredentialUpdateRequest(w, req)

			assert.Equal(t, tc.want, w.Code)
		})
	}
}

func TestHandleAgentListRequest_Success(t *testing.T) {
	stubService := &InlineStubAgentService{}
	handler := newAgentHandler(stubService)
	req := httptest.NewRequest(http.MethodGet, "/agents", nil)
	w := httptest.NewRecorder()

	handler.HandleAgentListRequest(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestHandleAgentListRequest_WithOrganizationUnitFilter(t *testing.T) {
	var gotFilters map[string]interface{}
	stubService := &InlineStubAgentService{
		OnGetOrganizationAgentList: func(
			ctx context.Context, limit, offset int, filters map[string]interface{}, inc, includeAll bool,
		) (*model.AgentListResponse, *tidcommon.ServiceError) {
			gotFilters = filters
			return &model.AgentListResponse{}, nil
		},
	}
	handler := newAgentHandler(stubService)
	req := httptest.NewRequest(http.MethodGet, `/agents?filter=ouId+eq+%22ou-1%22`, nil)
	w := httptest.NewRecorder()

	handler.HandleAgentListRequest(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, map[string]interface{}{"ouId": "ou-1"}, gotFilters)
}

func TestHandleAgentListRequest_WithProject(t *testing.T) {
	var gotProjectID string
	var gotFilters map[string]interface{}
	stubService := &InlineStubAgentService{
		OnGetOrganizationAgentList: func(
			ctx context.Context, limit, offset int, filters map[string]interface{}, inc, includeAll bool,
		) (*model.AgentListResponse, *tidcommon.ServiceError) {
			t.Fatal("GetOrganizationAgentList must not be called when a project is given")
			return nil, nil
		},
		OnGetAgentListByProject: func(
			ctx context.Context, projectID string, limit, offset int, filters map[string]interface{}, inc bool,
		) (*model.AgentListResponse, *tidcommon.ServiceError) {
			gotProjectID = projectID
			gotFilters = filters
			return &model.AgentListResponse{}, nil
		},
	}
	handler := newAgentHandler(stubService)
	req := httptest.NewRequest(http.MethodGet, `/agents?projectId=project-1&filter=ouId+eq+%22ou-1%22`, nil)
	w := httptest.NewRecorder()

	handler.HandleAgentListRequest(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "project-1", gotProjectID)
	assert.Equal(t, map[string]interface{}{"ouId": "ou-1"}, gotFilters)
}

func TestHandleAgentListRequest_IncludeAll(t *testing.T) {
	for name, tc := range map[string]struct {
		query      string
		includeAll bool
	}{
		"not given":      {query: "", includeAll: false},
		"true":           {query: "?includeAll=true", includeAll: true},
		"false":          {query: "?includeAll=false", includeAll: false},
		"uppercase true": {query: "?includeAll=TRUE", includeAll: true},
		"one":            {query: "?includeAll=1", includeAll: true},
	} {
		t.Run(name, func(t *testing.T) {
			var gotIncludeAll *bool
			stubService := &InlineStubAgentService{
				OnGetOrganizationAgentList: func(
					ctx context.Context, limit, offset int, filters map[string]interface{}, inc, includeAll bool,
				) (*model.AgentListResponse, *tidcommon.ServiceError) {
					gotIncludeAll = &includeAll
					return &model.AgentListResponse{}, nil
				},
			}
			handler := newAgentHandler(stubService)
			req := httptest.NewRequest(http.MethodGet, "/agents"+tc.query, nil)
			w := httptest.NewRecorder()

			handler.HandleAgentListRequest(w, req)
			assert.Equal(t, http.StatusOK, w.Code)
			require.NotNil(t, gotIncludeAll)
			assert.Equal(t, tc.includeAll, *gotIncludeAll)
		})
	}
}

// An includeAll value that is not a boolean is refused.
func TestHandleAgentListRequest_InvalidIncludeAll(t *testing.T) {
	stubService := &InlineStubAgentService{
		OnGetOrganizationAgentList: func(
			ctx context.Context, limit, offset int, filters map[string]interface{}, inc, includeAll bool,
		) (*model.AgentListResponse, *tidcommon.ServiceError) {
			t.Fatal("GetOrganizationAgentList must not be called with an invalid includeAll")
			return nil, nil
		},
	}
	handler := newAgentHandler(stubService)
	req := httptest.NewRequest(http.MethodGet, "/agents?includeAll=yes", nil)
	w := httptest.NewRecorder()

	handler.HandleAgentListRequest(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), ErrorInvalidIncludeAll.Code)
}

// A project listing ignores includeAll.
func TestHandleAgentListRequest_WithProjectIgnoresIncludeAll(t *testing.T) {
	called := false
	stubService := &InlineStubAgentService{
		OnGetAgentListByProject: func(
			ctx context.Context, projectID string, limit, offset int, filters map[string]interface{}, inc bool,
		) (*model.AgentListResponse, *tidcommon.ServiceError) {
			called = true
			return &model.AgentListResponse{}, nil
		},
	}
	handler := newAgentHandler(stubService)
	req := httptest.NewRequest(http.MethodGet, "/agents?projectId=project-1&includeAll=yes", nil)
	w := httptest.NewRecorder()

	handler.HandleAgentListRequest(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.True(t, called)
}

func TestHandleAgentListRequest_InvalidFilter(t *testing.T) {
	stubService := &InlineStubAgentService{}
	handler := newAgentHandler(stubService)
	req := httptest.NewRequest(http.MethodGet, "/agents?filter=invalidfilter", nil)
	w := httptest.NewRecorder()

	handler.HandleAgentListRequest(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), ErrorInvalidFilter.Code)
}

// ownerRequest returns a GET request whose token is for subject, delegated to an actor when delegated is set.
func ownerRequest(target, subject string, delegated bool) *http.Request {
	return ownerRequestWithBody(http.MethodGet, target, "", subject, delegated)
}

// ownerRequestWithBody returns a request with the given method and JSON body whose token is for subject,
// delegated to an actor when delegated is set.
func ownerRequestWithBody(method, target, body, subject string, delegated bool) *http.Request {
	var attributes map[string]interface{}
	if delegated {
		attributes = map[string]interface{}{"act": map[string]interface{}{"sub": "agent-1"}}
	}
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if subject == "" {
		return req
	}
	return req.WithContext(security.WithSecurityContextTest(req.Context(),
		security.NewSecurityContextForTest(subject, "", "token", nil, attributes)))
}

// The owner routes need a user's own token: none is 401, and a delegated one, such as an agent's token for its
// owner, is 403. Neither reaches the service.
func TestHandleOwnedAgentRequests_CallerGuards(t *testing.T) {
	handler := newAgentHandler(agentmock.NewAgentServiceInterfaceMock(t))
	cases := []struct {
		name      string
		subject   string
		delegated bool
		status    int
		code      string
	}{
		{"no token", "", false, http.StatusUnauthorized, ErrorAuthenticationRequired.Code},
		{"delegated token", "user-1", true, http.StatusForbidden, ErrorDelegatedTokenNotAllowed.Code},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			handler.HandleOwnedAgentListRequest(w, ownerRequest("/users/me/agents",
				tc.subject, tc.delegated))
			assert.Equal(t, tc.status, w.Code)
			assert.Contains(t, w.Body.String(), tc.code)

			w = httptest.NewRecorder()
			req := ownerRequest("/users/me/agents/agent-1", tc.subject, tc.delegated)
			req.SetPathValue("id", "agent-1")
			handler.HandleOwnedAgentGetRequest(w, req)
			assert.Equal(t, tc.status, w.Code)
			assert.Contains(t, w.Body.String(), tc.code)
		})
	}
}

// The owner routes serve the caller's personal agents: the caller is the owner and the kind is fixed.
func TestHandleOwnedAgentRequests_PassTheCallerAndKind(t *testing.T) {
	svc := agentmock.NewAgentServiceInterfaceMock(t)
	svc.EXPECT().GetOwnedAgents(mock.Anything, "user-1", providers.AgentKindPersonalAssistant, 5, 10).
		Return(&model.AgentListResponse{TotalResults: 1}, nil).Once()
	svc.EXPECT().GetOwnedAgent(mock.Anything, "user-1", "agent-1", false).
		Return(&model.AgentGetResponse{ID: "agent-1"}, nil).Once()
	handler := newAgentHandler(svc)

	w := httptest.NewRecorder()
	handler.HandleOwnedAgentListRequest(w,
		ownerRequest("/users/me/agents?limit=5&offset=10&kind=personal-assistant", "user-1", false))
	assert.Equal(t, http.StatusOK, w.Code)

	w = httptest.NewRecorder()
	req := ownerRequest("/users/me/agents/agent-1", "user-1", false)
	req.SetPathValue("id", "agent-1")
	handler.HandleOwnedAgentGetRequest(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"id":"agent-1"`)
}

// The owner's update passes the body through; a field outside the editable set is refused before the service.
func TestHandleOwnedAgentPutRequest(t *testing.T) {
	svc := agentmock.NewAgentServiceInterfaceMock(t)
	svc.EXPECT().UpdateOwnedAgent(mock.Anything, "user-1", "agent-1", providers.AgentKindPersonalAssistant,
		mock.MatchedBy(func(req *model.UpdateOwnedAgentRequest) bool {
			return req.Description == "new" &&
				slices.Equal(req.GrantTypes, []providers.GrantType{providers.GrantTypeAuthorizationCode})
		})).Return(&model.AgentCompleteResponse{ID: "agent-1"}, nil).Once()
	handler := newAgentHandler(svc)

	req := ownerRequestWithBody(http.MethodPut, "/users/me/agents/agent-1",
		`{"description":"new","attributes":{"name":"x"},"grantTypes":["authorization_code"],`+
			`"redirectUris":["https://a.example.com/cb"]}`, "user-1", false)
	req.SetPathValue("id", "agent-1")
	w := httptest.NewRecorder()
	handler.HandleOwnedAgentPutRequest(w, req)
	assert.Equal(t, http.StatusOK, w.Code)

	for _, body := range []string{`{"authFlowId":"flow-1"}`, `{"owner":"user-2"}`, `not json`} {
		req = ownerRequestWithBody(http.MethodPut, "/users/me/agents/agent-1", body, "user-1", false)
		req.SetPathValue("id", "agent-1")
		w = httptest.NewRecorder()
		handler.HandleOwnedAgentPutRequest(w, req)
		assert.Equal(t, http.StatusBadRequest, w.Code, body)
	}

	req = ownerRequestWithBody(http.MethodPut, "/users/me/agents/agent-1", `{"description":"x"}`, "user-1", true)
	req.SetPathValue("id", "agent-1")
	w = httptest.NewRecorder()
	handler.HandleOwnedAgentPutRequest(w, req)
	assert.Equal(t, http.StatusForbidden, w.Code)
}

// The owner's delete answers 204, and a delegated token never reaches the service.
func TestHandleOwnedAgentDeleteRequest(t *testing.T) {
	svc := agentmock.NewAgentServiceInterfaceMock(t)
	svc.EXPECT().DeleteOwnedAgent(mock.Anything, "user-1", "agent-1", providers.AgentKindPersonalAssistant).
		Return(nil).Once()
	handler := newAgentHandler(svc)

	req := ownerRequestWithBody(http.MethodDelete, "/users/me/agents/agent-1", "", "user-1", false)
	req.SetPathValue("id", "agent-1")
	w := httptest.NewRecorder()
	handler.HandleOwnedAgentDeleteRequest(w, req)
	assert.Equal(t, http.StatusNoContent, w.Code)

	req = ownerRequestWithBody(http.MethodDelete, "/users/me/agents/agent-1", "", "user-1", true)
	req.SetPathValue("id", "agent-1")
	w = httptest.NewRecorder()
	handler.HandleOwnedAgentDeleteRequest(w, req)
	assert.Equal(t, http.StatusForbidden, w.Code)
}

// The owner's list passes the kind it is asked for, or none for every kind, and refuses an unknown kind.
func TestHandleOwnedAgentListRequest_Kind(t *testing.T) {
	svc := agentmock.NewAgentServiceInterfaceMock(t)
	svc.EXPECT().GetOwnedAgents(mock.Anything, "user-1", providers.AgentKind(""), 0, 0).
		Return(&model.AgentListResponse{}, nil).Once()
	handler := newAgentHandler(svc)

	w := httptest.NewRecorder()
	handler.HandleOwnedAgentListRequest(w, ownerRequest("/users/me/agents", "user-1", false))
	assert.Equal(t, http.StatusOK, w.Code)

	w = httptest.NewRecorder()
	handler.HandleOwnedAgentListRequest(w, ownerRequest("/users/me/agents?kind=personal_assistant", "user-1", false))
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), ErrorInvalidKind.Code)
}

// A refused page or a service failure on the owner routes is written as the error.
func TestHandleOwnedAgentRequests_Errors(t *testing.T) {
	svc := agentmock.NewAgentServiceInterfaceMock(t)
	svc.EXPECT().GetOwnedAgents(mock.Anything, "user-1", providers.AgentKind(""), 30, 0).
		Return(nil, &tidcommon.InternalServerError).Once()
	svc.EXPECT().UpdateOwnedAgent(mock.Anything, "user-1", "agent-1", providers.AgentKindPersonalAssistant,
		mock.Anything).Return(nil, &ErrorAgentNotFound).Once()
	svc.EXPECT().DeleteOwnedAgent(mock.Anything, "user-1", "agent-1", providers.AgentKindPersonalAssistant).
		Return(&ErrorAgentNotFound).Once()
	handler := newAgentHandler(svc)

	w := httptest.NewRecorder()
	handler.HandleOwnedAgentListRequest(w, ownerRequest("/users/me/agents?limit=-1", "user-1", false))
	assert.Equal(t, http.StatusBadRequest, w.Code)

	w = httptest.NewRecorder()
	handler.HandleOwnedAgentListRequest(w, ownerRequest("/users/me/agents?limit=30", "user-1", false))
	assert.Equal(t, http.StatusInternalServerError, w.Code)

	req := ownerRequestWithBody(http.MethodPut, "/users/me/agents/agent-1",
		`{"attributes":{"name":"x"},"grantTypes":[],"redirectUris":[]}`, "user-1", false)
	req.SetPathValue("id", "agent-1")
	w = httptest.NewRecorder()
	handler.HandleOwnedAgentPutRequest(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code)

	req = ownerRequestWithBody(http.MethodDelete, "/users/me/agents/agent-1", "", "user-1", false)
	req.SetPathValue("id", "agent-1")
	w = httptest.NewRecorder()
	handler.HandleOwnedAgentDeleteRequest(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

// The owner routes answer a browser's preflight.
func TestOwnedAgentRoutes_Preflight(t *testing.T) {
	mux := http.NewServeMux()
	registerRoutes(mux, newAgentHandler(agentmock.NewAgentServiceInterfaceMock(t)))
	for _, path := range []string{"/users/me/agents", "/users/me/agents/agent-1"} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodOptions, path, nil))
		assert.Equal(t, http.StatusNoContent, w.Code, path)
	}
}

// The owner's read answers the service's refusal, such as an agent that is not one of the caller's agents.
func TestHandleOwnedAgentGetRequest_NotFound(t *testing.T) {
	svc := agentmock.NewAgentServiceInterfaceMock(t)
	svc.EXPECT().GetOwnedAgent(mock.Anything, "user-1", "agent-2", true).
		Return(nil, &ErrorAgentNotFound).Once()
	req := ownerRequest("/users/me/agents/agent-2?include=display", "user-1", false)
	req.SetPathValue("id", "agent-2")
	w := httptest.NewRecorder()

	newAgentHandler(svc).HandleOwnedAgentGetRequest(w, req)

	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Contains(t, w.Body.String(), ErrorAgentNotFound.Code)
}

func TestParseFilterParams(t *testing.T) {
	accepted := []struct {
		name   string
		filter string
		want   map[string]interface{}
	}{
		{"a schema attribute", `name eq "x"`, map[string]interface{}{"name": "x"}},
		{"any schema attribute alone", `software eq "assistant-x"`, map[string]interface{}{"software": "assistant-x"}},
		{"the kind", `kind eq "personal-assistant"`, map[string]interface{}{"kind": "personal-assistant"}},
		{"the owner", `owner eq "user-1"`, map[string]interface{}{"owner": "user-1"}},
		{"the kind and the name", `kind eq "personal-assistant" and name eq "x"`,
			map[string]interface{}{"kind": "personal-assistant", "name": "x"}},
		{"all three, an and inside quotes", `kind eq "personal-assistant" AND owner eq "user-1" and name eq "a and b"`,
			map[string]interface{}{"kind": "personal-assistant", "owner": "user-1", "name": "a and b"}},
	}
	for _, tc := range accepted {
		t.Run(tc.name, func(t *testing.T) {
			filters, svcErr := parseFilterParams(url.Values{"filter": {tc.filter}})
			require.Nil(t, svcErr)
			assert.Equal(t, tc.want, filters)
		})
	}

	filters, svcErr := parseFilterParams(url.Values{})
	require.Nil(t, svcErr)
	assert.Empty(t, filters, "no filter parameter means no filter")

	refused := map[string]string{
		"empty":                       ``,
		"no operator":                 `invalidfilter`,
		"unquoted value":              `name eq x`,
		"a number":                    `name eq 5`,
		"an empty value":              `name eq ""`,
		"another operator":            `name sw "x"`,
		"or":                          `kind eq "personal-assistant" or name eq "x"`,
		"a duplicate":                 `name eq "a" and name eq "b"`,
		"another attribute in an and": `kind eq "personal-assistant" and software eq "x"`,
	}
	for name, filter := range refused {
		t.Run("refuses "+name, func(t *testing.T) {
			_, svcErr := parseFilterParams(url.Values{"filter": {filter}})
			require.NotNil(t, svcErr)
			assert.Equal(t, ErrorInvalidFilter.Code, svcErr.Code)
		})
	}
}

func TestHandleAgentListRequest_ServiceError(t *testing.T) {
	stubService := &InlineStubAgentService{
		OnGetOrganizationAgentList: func(
			ctx context.Context, limit, offset int, filters map[string]interface{}, inc, includeAll bool,
		) (*model.AgentListResponse, *tidcommon.ServiceError) {
			return nil, &tidcommon.InternalServerError
		},
	}
	handler := newAgentHandler(stubService)
	req := httptest.NewRequest(http.MethodGet, "/agents", nil)
	w := httptest.NewRecorder()

	handler.HandleAgentListRequest(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestHandleAgentGroupsRequest_Success(t *testing.T) {
	stubService := &InlineStubAgentService{}
	handler := newAgentHandler(stubService)
	req := httptest.NewRequest(http.MethodGet, "/agents/agent-123/groups", nil)
	req.SetPathValue("id", "agent-123")
	w := httptest.NewRecorder()

	handler.HandleAgentGroupsRequest(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestHandleAgentGroupsRequest_MissingID(t *testing.T) {
	stubService := &InlineStubAgentService{}
	handler := newAgentHandler(stubService)
	req := httptest.NewRequest(http.MethodGet, "/agents//groups", nil)
	req.SetPathValue("id", "")
	w := httptest.NewRecorder()

	handler.HandleAgentGroupsRequest(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), ErrorMissingAgentID.Code)
}

func TestHandleAgentGroupsRequest_InvalidLimit(t *testing.T) {
	stubService := &InlineStubAgentService{}
	handler := newAgentHandler(stubService)
	req := httptest.NewRequest(http.MethodGet, "/agents/agent1/groups?limit=abc", nil)
	req.SetPathValue("id", "agent1")
	w := httptest.NewRecorder()

	handler.HandleAgentGroupsRequest(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), ErrorInvalidLimit.Code)
}

func TestHandleAgentGroupsRequest_ServiceError(t *testing.T) {
	stubService := &InlineStubAgentService{
		OnGetAgentGroups: func(
			ctx context.Context, id string, limit, offset int,
		) (*model.AgentGroupListResponse, *tidcommon.ServiceError) {
			return nil, &ErrorAgentNotFound
		},
	}
	handler := newAgentHandler(stubService)
	req := httptest.NewRequest(http.MethodGet, "/agents/agent1/groups", nil)
	req.SetPathValue("id", "agent1")
	w := httptest.NewRecorder()

	handler.HandleAgentGroupsRequest(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Contains(t, w.Body.String(), ErrorAgentNotFound.Code)
}

func TestHandleAgentRolesRequest_Success(t *testing.T) {
	stubService := &InlineStubAgentService{}
	handler := newAgentHandler(stubService)
	req := httptest.NewRequest(http.MethodGet, "/agents/agent-123/roles", nil)
	req.SetPathValue("id", "agent-123")
	w := httptest.NewRecorder()

	handler.HandleAgentRolesRequest(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestHandleAgentRolesRequest_MissingID(t *testing.T) {
	stubService := &InlineStubAgentService{}
	handler := newAgentHandler(stubService)
	req := httptest.NewRequest(http.MethodGet, "/agents//roles", nil)
	req.SetPathValue("id", "")
	w := httptest.NewRecorder()

	handler.HandleAgentRolesRequest(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), ErrorMissingAgentID.Code)
}

func TestHandleAgentRolesRequest_InvalidLimit(t *testing.T) {
	stubService := &InlineStubAgentService{}
	handler := newAgentHandler(stubService)
	req := httptest.NewRequest(http.MethodGet, "/agents/agent1/roles?limit=abc", nil)
	req.SetPathValue("id", "agent1")
	w := httptest.NewRecorder()

	handler.HandleAgentRolesRequest(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), ErrorInvalidLimit.Code)
}

func TestHandleAgentRolesRequest_ServiceError(t *testing.T) {
	stubService := &InlineStubAgentService{
		OnGetAgentRoles: func(
			ctx context.Context, id string, limit, offset int,
		) (*model.AgentRoleListResponse, *tidcommon.ServiceError) {
			return nil, &ErrorAgentNotFound
		},
	}
	handler := newAgentHandler(stubService)
	req := httptest.NewRequest(http.MethodGet, "/agents/agent1/roles", nil)
	req.SetPathValue("id", "agent1")
	w := httptest.NewRecorder()

	handler.HandleAgentRolesRequest(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Contains(t, w.Body.String(), ErrorAgentNotFound.Code)
}

// The owner's suspension routes pass the caller and the fixed kind, answer 204 for one agent and the count for
// all, and refuse a delegated token before the service.
func TestHandleOwnedAgentSuspensionRequests(t *testing.T) {
	svc := agentmock.NewAgentServiceInterfaceMock(t)
	svc.EXPECT().SuspendOwnedAgent(mock.Anything, "user-1", "agent-1", providers.AgentKindPersonalAssistant).
		Return(nil).Once()
	svc.EXPECT().UnsuspendOwnedAgent(mock.Anything, "user-1", "agent-1", providers.AgentKindPersonalAssistant).
		Return(nil).Once()
	svc.EXPECT().SuspendOwnedAgents(mock.Anything, "user-1", providers.AgentKindPersonalAssistant).
		Return(2, nil).Once()
	handler := newAgentHandler(svc)

	for name, handle := range map[string]http.HandlerFunc{
		"suspend":   handler.HandleOwnedAgentSuspendRequest,
		"unsuspend": handler.HandleOwnedAgentUnsuspendRequest,
	} {
		req := ownerRequestWithBody(http.MethodPost, "/users/me/agents/agent-1/"+name, "", "user-1", false)
		req.SetPathValue("id", "agent-1")
		w := httptest.NewRecorder()
		handle(w, req)
		assert.Equal(t, http.StatusNoContent, w.Code, name)

		req = ownerRequestWithBody(http.MethodPost, "/users/me/agents/agent-1/"+name, "", "user-1", true)
		req.SetPathValue("id", "agent-1")
		w = httptest.NewRecorder()
		handle(w, req)
		assert.Equal(t, http.StatusForbidden, w.Code, name)
	}

	w := httptest.NewRecorder()
	handler.HandleOwnedAgentsSuspendRequest(w,
		ownerRequestWithBody(http.MethodPost, "/users/me/agents/suspend", "", "user-1", false))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"suspendedCount":2}`, w.Body.String())

	w = httptest.NewRecorder()
	handler.HandleOwnedAgentsSuspendRequest(w,
		ownerRequestWithBody(http.MethodPost, "/users/me/agents/suspend", "", "", false))
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

// A service refusal is answered as the service says.
func TestHandleOwnedAgentSuspendRequest_NotFound(t *testing.T) {
	svc := agentmock.NewAgentServiceInterfaceMock(t)
	svc.EXPECT().SuspendOwnedAgent(mock.Anything, "user-1", "agent-1", providers.AgentKindPersonalAssistant).
		Return(&ErrorAgentNotFound).Once()

	req := ownerRequestWithBody(http.MethodPost, "/users/me/agents/agent-1/suspend", "", "user-1", false)
	req.SetPathValue("id", "agent-1")
	w := httptest.NewRecorder()
	newAgentHandler(svc).HandleOwnedAgentSuspendRequest(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

// A service failure on unsuspending one agent or suspending all is answered as the service says.
func TestHandleOwnedAgentSuspensionRequests_ServiceErrors(t *testing.T) {
	svc := agentmock.NewAgentServiceInterfaceMock(t)
	svc.EXPECT().UnsuspendOwnedAgent(mock.Anything, "user-1", "agent-1", providers.AgentKindPersonalAssistant).
		Return(&ErrorAgentNotFound).Once()
	svc.EXPECT().SuspendOwnedAgents(mock.Anything, "user-1", providers.AgentKindPersonalAssistant).
		Return(0, &tidcommon.InternalServerError).Once()
	handler := newAgentHandler(svc)

	req := ownerRequestWithBody(http.MethodPost, "/users/me/agents/agent-1/unsuspend", "", "user-1", false)
	req.SetPathValue("id", "agent-1")
	w := httptest.NewRecorder()
	handler.HandleOwnedAgentUnsuspendRequest(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code)

	w = httptest.NewRecorder()
	handler.HandleOwnedAgentsSuspendRequest(w,
		ownerRequestWithBody(http.MethodPost, "/users/me/agents/suspend", "", "user-1", false))
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}
