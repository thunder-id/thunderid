// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package presentation

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

type DefinitionHandlerTestSuite struct {
	suite.Suite
	service *PresentationDefinitionServiceInterfaceMock
	handler *definitionHandler
}

func TestDefinitionHandlerTestSuite(t *testing.T) {
	suite.Run(t, new(DefinitionHandlerTestSuite))
}

func (s *DefinitionHandlerTestSuite) SetupTest() {
	s.service = NewPresentationDefinitionServiceInterfaceMock(s.T())
	s.handler = newDefinitionHandler(s.service)
}

func (s *DefinitionHandlerTestSuite) TestNewDefinitionHandler() {
	s.NotNil(s.handler)
	s.Equal(s.service, s.handler.service)
}

func (s *DefinitionHandlerTestSuite) TestHandleCreateSuccess() {
	body := `{"handle":"eudi-pid","vct":"urn:eudi:pid:1","ouId":"ou-1"}`
	s.service.EXPECT().ResolveIssuers(mock.Anything, mock.Anything).Return(&ResolvedIssuers{CanSignIn: false}, nil)
	s.service.EXPECT().CreatePresentationDefinition(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, dto *PresentationDefinitionDTO) (
			*PresentationDefinitionDTO, *tidcommon.ServiceError,
		) {
			dto.ID = "def-1"
			return dto, nil
		})

	req := httptest.NewRequest(http.MethodPost, definitionsPath, strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.handler.HandleCreate(rec, req)

	s.Equal(http.StatusCreated, rec.Code)
	s.Contains(rec.Body.String(), "def-1")
}

// The definition is already stored, so a failed issuer lookup after the write does not report the write as failed.
func (s *DefinitionHandlerTestSuite) TestHandleCreateReportsTheWriteWhenTheIssuerLookupFails() {
	body := `{"handle":"eudi-pid","vct":"urn:eudi:pid:1","ouId":"ou-1"}`
	s.service.EXPECT().ResolveIssuers(mock.Anything, mock.Anything).Return(nil, &tidcommon.InternalServerError)
	s.service.EXPECT().CreatePresentationDefinition(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, dto *PresentationDefinitionDTO) (
			*PresentationDefinitionDTO, *tidcommon.ServiceError,
		) {
			dto.ID = "def-1"
			return dto, nil
		})

	req := httptest.NewRequest(http.MethodPost, definitionsPath, strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.handler.HandleCreate(rec, req)

	s.Equal(http.StatusCreated, rec.Code)
	s.Contains(rec.Body.String(), `"canSignIn":false`)
}

func (s *DefinitionHandlerTestSuite) TestHandleCreateInvalidBody() {
	req := httptest.NewRequest(http.MethodPost, definitionsPath, strings.NewReader("not-json"))
	rec := httptest.NewRecorder()
	s.handler.HandleCreate(rec, req)

	s.Equal(http.StatusBadRequest, rec.Code)
	s.Contains(rec.Body.String(), ErrorDefinitionInvalidRequest.Code)
}

// A create without ouId reaches the service, which places a definition in a project in the system organization
// unit and refuses one outside a project.
func (s *DefinitionHandlerTestSuite) TestHandleCreateWithoutOUIDIsLeftToTheService() {
	s.service.EXPECT().CreatePresentationDefinition(mock.Anything,
		mock.MatchedBy(func(dto *PresentationDefinitionDTO) bool { return dto.OUID == "" && dto.ProjectID == "" })).
		Return(nil, &ErrorDefinitionInvalidOU)

	req := httptest.NewRequest(http.MethodPost, definitionsPath,
		strings.NewReader(`{"handle":"eudi-pid","vct":"urn:eudi:pid:1","ouHandle":"default"}`))
	rec := httptest.NewRecorder()
	s.handler.HandleCreate(rec, req)

	s.Equal(http.StatusBadRequest, rec.Code)
	s.Contains(rec.Body.String(), ErrorDefinitionInvalidOU.Code)
}

func (s *DefinitionHandlerTestSuite) TestHandleCreatePassesTheProject() {
	s.service.EXPECT().ResolveIssuers(mock.Anything, mock.Anything).Return(&ResolvedIssuers{CanSignIn: false}, nil)
	s.service.EXPECT().CreatePresentationDefinition(mock.Anything,
		mock.MatchedBy(func(dto *PresentationDefinitionDTO) bool { return dto.ProjectID == "proj-1" })).
		Return(&PresentationDefinitionDTO{ID: "def-1", Handle: "h", VCT: "v", ProjectID: "proj-1"}, nil)

	req := httptest.NewRequest(http.MethodPost, definitionsPath,
		strings.NewReader(`{"handle":"h","vct":"v","projectId":"proj-1"}`))
	rec := httptest.NewRecorder()
	s.handler.HandleCreate(rec, req)

	s.Equal(http.StatusCreated, rec.Code)
	s.Contains(rec.Body.String(), `"projectId":"proj-1"`)
}

func (s *DefinitionHandlerTestSuite) TestHandleListByProject() {
	s.service.EXPECT().ListPresentationDefinitionSummariesByProject(mock.Anything, "proj-1").
		Return([]PresentationDefinitionList{{ID: "def-1", Handle: "h", ProjectID: "proj-1"}}, nil)

	req := httptest.NewRequest(http.MethodGet, definitionsPath+"?projectId=proj-1", nil)
	rec := httptest.NewRecorder()
	s.handler.HandleList(rec, req)

	s.Equal(http.StatusOK, rec.Code)
	s.Contains(rec.Body.String(), `"projectId":"proj-1"`)
}

func (s *DefinitionHandlerTestSuite) TestHandleCreateServiceError() {
	s.service.EXPECT().CreatePresentationDefinition(mock.Anything, mock.Anything).
		Return(nil, &ErrorDefinitionAlreadyExists)

	req := httptest.NewRequest(http.MethodPost, definitionsPath,
		strings.NewReader(`{"handle":"h","vct":"v","ouId":"ou-1"}`))
	rec := httptest.NewRecorder()
	s.handler.HandleCreate(rec, req)

	s.Equal(http.StatusConflict, rec.Code)
	s.Contains(rec.Body.String(), ErrorDefinitionAlreadyExists.Code)
}

func (s *DefinitionHandlerTestSuite) TestHandleListSuccess() {
	s.service.EXPECT().ListOrganizationPresentationDefinitionSummaries(mock.Anything, false).
		Return([]PresentationDefinitionList{{ID: "def-1", Handle: "h"}}, nil)

	req := httptest.NewRequest(http.MethodGet, definitionsPath, nil)
	rec := httptest.NewRecorder()
	s.handler.HandleList(rec, req)

	s.Equal(http.StatusOK, rec.Code)
	s.Contains(rec.Body.String(), "def-1")
}

func (s *DefinitionHandlerTestSuite) TestHandleListServiceError() {
	s.service.EXPECT().ListOrganizationPresentationDefinitionSummaries(mock.Anything, false).
		Return(nil, &tidcommon.InternalServerError)

	req := httptest.NewRequest(http.MethodGet, definitionsPath, nil)
	rec := httptest.NewRecorder()
	s.handler.HandleList(rec, req)

	s.Equal(http.StatusInternalServerError, rec.Code)
}

func (s *DefinitionHandlerTestSuite) TestHandleListIncludeAll() {
	cases := []struct {
		query      string
		includeAll bool
	}{
		{"?includeAll=true", true},
		{"?includeAll=false", false},
		{"?includeAll=TRUE", true},
		{"?includeAll=1", true},
		{"", false},
	}
	for _, tc := range cases {
		s.SetupTest()
		s.service.EXPECT().ListOrganizationPresentationDefinitionSummaries(mock.Anything, tc.includeAll).
			Return([]PresentationDefinitionList{}, nil).Once()

		rec := httptest.NewRecorder()
		s.handler.HandleList(rec, httptest.NewRequest(http.MethodGet, definitionsPath+tc.query, nil))

		s.Equal(http.StatusOK, rec.Code, tc.query)
		s.service.AssertExpectations(s.T())
	}
}

func (s *DefinitionHandlerTestSuite) TestHandleListInvalidIncludeAll() {
	rec := httptest.NewRecorder()
	s.handler.HandleList(rec, httptest.NewRequest(http.MethodGet, definitionsPath+"?includeAll=yes", nil))

	s.Equal(http.StatusBadRequest, rec.Code)
	s.Contains(rec.Body.String(), ErrorInvalidIncludeAll.Code)
	s.service.AssertNotCalled(s.T(), "ListOrganizationPresentationDefinitionSummaries", mock.Anything,
		mock.Anything)
}

func (s *DefinitionHandlerTestSuite) TestHandleGetSuccess() {
	s.service.EXPECT().ResolveIssuers(mock.Anything, mock.Anything).Return(&ResolvedIssuers{CanSignIn: true}, nil)
	s.service.EXPECT().GetPresentationDefinition(mock.Anything, "def-1").
		Return(&PresentationDefinitionDTO{ID: "def-1", Handle: "h", VCT: "v"}, nil)

	req := httptest.NewRequest(http.MethodGet, definitionsPath+"/def-1", nil)
	req.SetPathValue("id", "def-1")
	rec := httptest.NewRecorder()
	s.handler.HandleGet(rec, req)

	s.Equal(http.StatusOK, rec.Code)
	s.Contains(rec.Body.String(), "def-1")
	s.Contains(rec.Body.String(), `"canSignIn":true`)
}

func (s *DefinitionHandlerTestSuite) TestHandleGetReportsAFailedIssuerLookup() {
	s.service.EXPECT().GetPresentationDefinition(mock.Anything, "def-1").
		Return(&PresentationDefinitionDTO{ID: "def-1", Handle: "h", VCT: "v"}, nil)
	s.service.EXPECT().ResolveIssuers(mock.Anything, mock.Anything).Return(nil, &tidcommon.InternalServerError)

	req := httptest.NewRequest(http.MethodGet, definitionsPath+"/def-1", nil)
	req.SetPathValue("id", "def-1")
	rec := httptest.NewRecorder()
	s.handler.HandleGet(rec, req)

	s.Equal(http.StatusInternalServerError, rec.Code)
	s.NotContains(rec.Body.String(), "canSignIn")
}

func (s *DefinitionHandlerTestSuite) TestHandleGetMissingID() {
	req := httptest.NewRequest(http.MethodGet, definitionsPath+"/", nil)
	rec := httptest.NewRecorder()
	s.handler.HandleGet(rec, req)

	s.Equal(http.StatusBadRequest, rec.Code)
	s.Contains(rec.Body.String(), ErrorDefinitionInvalidRequest.Code)
}

func (s *DefinitionHandlerTestSuite) TestHandleGetNotFound() {
	s.service.EXPECT().GetPresentationDefinition(mock.Anything, "missing").
		Return(nil, &ErrorDefinitionNotFound)

	req := httptest.NewRequest(http.MethodGet, definitionsPath+"/missing", nil)
	req.SetPathValue("id", "missing")
	rec := httptest.NewRecorder()
	s.handler.HandleGet(rec, req)

	s.Equal(http.StatusNotFound, rec.Code)
}

func (s *DefinitionHandlerTestSuite) TestHandleUpdateSuccess() {
	s.service.EXPECT().ResolveIssuers(mock.Anything, mock.Anything).Return(&ResolvedIssuers{}, nil)
	s.service.EXPECT().UpdatePresentationDefinition(mock.Anything, "def-1", mock.Anything).RunAndReturn(
		func(_ context.Context, id string, dto *PresentationDefinitionDTO) (
			*PresentationDefinitionDTO, *tidcommon.ServiceError) {
			dto.ID = id
			return dto, nil
		})

	req := httptest.NewRequest(http.MethodPut, definitionsPath+"/def-1",
		strings.NewReader(`{"handle":"h","vct":"v","ouId":"ou-1"}`))
	req.SetPathValue("id", "def-1")
	rec := httptest.NewRecorder()
	s.handler.HandleUpdate(rec, req)

	s.Equal(http.StatusOK, rec.Code)
	s.Contains(rec.Body.String(), "def-1")
}

func (s *DefinitionHandlerTestSuite) TestHandleUpdateMissingID() {
	req := httptest.NewRequest(http.MethodPut, definitionsPath+"/", strings.NewReader(`{}`))
	rec := httptest.NewRecorder()
	s.handler.HandleUpdate(rec, req)

	s.Equal(http.StatusBadRequest, rec.Code)
}

func (s *DefinitionHandlerTestSuite) TestHandleUpdateInvalidBody() {
	req := httptest.NewRequest(http.MethodPut, definitionsPath+"/def-1", strings.NewReader("bad"))
	req.SetPathValue("id", "def-1")
	rec := httptest.NewRecorder()
	s.handler.HandleUpdate(rec, req)

	s.Equal(http.StatusBadRequest, rec.Code)
	s.Contains(rec.Body.String(), ErrorDefinitionInvalidRequest.Code)
}

func (s *DefinitionHandlerTestSuite) TestHandleUpdateServiceError() {
	s.service.EXPECT().UpdatePresentationDefinition(mock.Anything, "def-1", mock.Anything).
		Return(nil, &ErrorDefinitionImmutable)

	req := httptest.NewRequest(http.MethodPut, definitionsPath+"/def-1",
		strings.NewReader(`{"handle":"h","vct":"v","ouId":"ou-1"}`))
	req.SetPathValue("id", "def-1")
	rec := httptest.NewRecorder()
	s.handler.HandleUpdate(rec, req)

	s.Equal(http.StatusConflict, rec.Code)
}

func (s *DefinitionHandlerTestSuite) TestHandleDeleteSuccess() {
	s.service.EXPECT().DeletePresentationDefinition(mock.Anything, "def-1").Return(nil)

	req := httptest.NewRequest(http.MethodDelete, definitionsPath+"/def-1", nil)
	req.SetPathValue("id", "def-1")
	rec := httptest.NewRecorder()
	s.handler.HandleDelete(rec, req)

	s.Equal(http.StatusNoContent, rec.Code)
}

func (s *DefinitionHandlerTestSuite) TestHandleDeleteMissingID() {
	req := httptest.NewRequest(http.MethodDelete, definitionsPath+"/", nil)
	rec := httptest.NewRecorder()
	s.handler.HandleDelete(rec, req)

	s.Equal(http.StatusBadRequest, rec.Code)
}

func (s *DefinitionHandlerTestSuite) TestHandleDeleteServiceError() {
	s.service.EXPECT().DeletePresentationDefinition(mock.Anything, "def-1").
		Return(&ErrorDefinitionImmutable)

	req := httptest.NewRequest(http.MethodDelete, definitionsPath+"/def-1", nil)
	req.SetPathValue("id", "def-1")
	rec := httptest.NewRecorder()
	s.handler.HandleDelete(rec, req)

	s.Equal(http.StatusConflict, rec.Code)
}

func (s *DefinitionHandlerTestSuite) TestRequestToDTOSanitizes() {
	dto := requestToDTO(&presentationDefinitionRequest{
		Handle:          "  eudi-pid  ",
		OUID:            "ou-1",
		Name:            "  EUDI  ",
		VCT:             " v ",
		Format:          DefaultCredentialFormat,
		RequestedClaims: []string{" given_name ", "family_name"},
		MandatoryClaims: []string{"given_name"},
		ClaimValues:     map[string][]string{" address.country ": {" DE ", "", "AT"}, "  ": {"x"}, "empty": {""}},
		TrustedIssuers:  []string{" issuer-a ", "issuer-b"},
	})

	s.Equal("eudi-pid", dto.Handle)
	s.Equal("EUDI", dto.Name)
	s.Equal("v", dto.VCT)
	s.Equal([]string{"given_name", "family_name"}, dto.RequestedClaims)
	s.Equal([]string{"DE", "AT"}, dto.ClaimValues["address.country"])
	// Entry with blank path is dropped; entry with only-empty values is dropped.
	s.Len(dto.ClaimValues, 1)
	s.Equal([]string{"issuer-a", "issuer-b"}, dto.TrustedIssuers)
}

func (s *DefinitionHandlerTestSuite) TestSanitizeStrings() {
	s.Equal([]string{"a", "b"}, sanitizeStrings([]string{" a ", "b"}))
	s.Empty(sanitizeStrings(nil))
}

func (s *DefinitionHandlerTestSuite) TestSanitizeClaimValuesEmpty() {
	s.Nil(sanitizeClaimValues(nil))
	s.Nil(sanitizeClaimValues(map[string][]string{}))
	// Map that sanitizes down to nothing returns nil.
	s.Nil(sanitizeClaimValues(map[string][]string{"  ": {"x"}, "k": {""}}))
}

func (s *DefinitionHandlerTestSuite) TestWriteDefinitionErrorServerError() {
	rec := httptest.NewRecorder()
	writeDefinitionError(context.Background(), rec, &tidcommon.InternalServerError)
	s.Equal(http.StatusInternalServerError, rec.Code)
}
