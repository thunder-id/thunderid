// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package credential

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

type ConfigurationHandlerTestSuite struct {
	suite.Suite
	service *CredentialConfigurationServiceInterfaceMock
	handler *configurationHandler
}

func TestConfigurationHandlerTestSuite(t *testing.T) {
	suite.Run(t, new(ConfigurationHandlerTestSuite))
}

func (s *ConfigurationHandlerTestSuite) SetupTest() {
	s.service = NewCredentialConfigurationServiceInterfaceMock(s.T())
	s.handler = newConfigurationHandler(s.service)
}

func (s *ConfigurationHandlerTestSuite) TestHandleCreate_Success() {
	dto := &CredentialConfigurationDTO{ID: "cfg-1", Handle: "eudi-pid", VCT: "v", Format: DefaultCredentialFormat}
	s.service.EXPECT().CreateCredentialConfiguration(mock.Anything, mock.Anything).Return(dto, nil)

	req := httptest.NewRequest(http.MethodPost, configurationsPath,
		strings.NewReader(`{"handle":"eudi-pid","vct":"v","ouId":"ou-1"}`))
	rec := httptest.NewRecorder()
	s.handler.HandleCreate(rec, req)

	s.Equal(http.StatusCreated, rec.Code)
}

func (s *ConfigurationHandlerTestSuite) TestHandleCreate_InvalidBody() {
	req := httptest.NewRequest(http.MethodPost, configurationsPath, strings.NewReader("not json"))
	rec := httptest.NewRecorder()
	s.handler.HandleCreate(rec, req)

	s.Equal(http.StatusBadRequest, rec.Code)
}

func (s *ConfigurationHandlerTestSuite) TestHandleCreate_WithoutOUIDIsLeftToTheService() {
	s.service.EXPECT().CreateCredentialConfiguration(mock.Anything,
		mock.MatchedBy(func(dto *CredentialConfigurationDTO) bool { return dto.OUID == "" && dto.ProjectID == "" })).
		Return(nil, &ErrorConfigurationInvalidOU)

	req := httptest.NewRequest(http.MethodPost, configurationsPath,
		strings.NewReader(`{"handle":"eudi-pid","vct":"v","ouHandle":"default"}`))
	rec := httptest.NewRecorder()
	s.handler.HandleCreate(rec, req)

	s.Equal(http.StatusBadRequest, rec.Code)
	s.Contains(rec.Body.String(), ErrorConfigurationInvalidOU.Code)
}

func (s *ConfigurationHandlerTestSuite) TestHandleCreate_PassesTheProject() {
	s.service.EXPECT().CreateCredentialConfiguration(mock.Anything,
		mock.MatchedBy(func(dto *CredentialConfigurationDTO) bool { return dto.ProjectID == "proj-1" })).
		Return(&CredentialConfigurationDTO{ID: "cfg-1", Handle: "h", VCT: "v", ProjectID: "proj-1"}, nil)

	req := httptest.NewRequest(http.MethodPost, configurationsPath,
		strings.NewReader(`{"handle":"h","vct":"v","projectId":"proj-1"}`))
	rec := httptest.NewRecorder()
	s.handler.HandleCreate(rec, req)

	s.Equal(http.StatusCreated, rec.Code)
	s.Contains(rec.Body.String(), `"projectId":"proj-1"`)
}

func (s *ConfigurationHandlerTestSuite) TestHandleList_ByProject() {
	s.service.EXPECT().ListCredentialConfigurationSummariesByProject(mock.Anything, "proj-1").
		Return([]CredentialConfigurationList{{ID: "cfg-1", Handle: "h", ProjectID: "proj-1"}}, nil)

	req := httptest.NewRequest(http.MethodGet, configurationsPath+"?projectId=proj-1", nil)
	rec := httptest.NewRecorder()
	s.handler.HandleList(rec, req)

	s.Equal(http.StatusOK, rec.Code)
	s.Contains(rec.Body.String(), `"projectId":"proj-1"`)
}

func (s *ConfigurationHandlerTestSuite) TestHandleCreate_ServiceError() {
	s.service.EXPECT().CreateCredentialConfiguration(mock.Anything, mock.Anything).
		Return(nil, &ErrorConfigurationAlreadyExists)

	req := httptest.NewRequest(http.MethodPost, configurationsPath,
		strings.NewReader(`{"handle":"eudi-pid","vct":"v","ouId":"ou-1"}`))
	rec := httptest.NewRecorder()
	s.handler.HandleCreate(rec, req)

	s.Equal(http.StatusConflict, rec.Code)
}

func (s *ConfigurationHandlerTestSuite) TestHandleList_Success() {
	s.service.EXPECT().ListOrganizationCredentialConfigurationSummaries(mock.Anything, false).
		Return([]CredentialConfigurationList{{ID: "cfg-1", Handle: "h"}}, nil)

	req := httptest.NewRequest(http.MethodGet, configurationsPath, nil)
	rec := httptest.NewRecorder()
	s.handler.HandleList(rec, req)

	s.Equal(http.StatusOK, rec.Code)
}

func (s *ConfigurationHandlerTestSuite) TestHandleList_ServiceError() {
	s.service.EXPECT().ListOrganizationCredentialConfigurationSummaries(mock.Anything, false).
		Return(nil, &tidcommon.InternalServerError)

	req := httptest.NewRequest(http.MethodGet, configurationsPath, nil)
	rec := httptest.NewRecorder()
	s.handler.HandleList(rec, req)

	s.Equal(http.StatusInternalServerError, rec.Code)
}

func (s *ConfigurationHandlerTestSuite) TestHandleList_IncludeAll() {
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
		s.service.EXPECT().ListOrganizationCredentialConfigurationSummaries(mock.Anything, tc.includeAll).
			Return([]CredentialConfigurationList{}, nil).Once()

		rec := httptest.NewRecorder()
		s.handler.HandleList(rec, httptest.NewRequest(http.MethodGet, configurationsPath+tc.query, nil))

		s.Equal(http.StatusOK, rec.Code, tc.query)
		s.service.AssertExpectations(s.T())
	}
}

func (s *ConfigurationHandlerTestSuite) TestHandleList_InvalidIncludeAll() {
	rec := httptest.NewRecorder()
	s.handler.HandleList(rec, httptest.NewRequest(http.MethodGet, configurationsPath+"?includeAll=yes", nil))

	s.Equal(http.StatusBadRequest, rec.Code)
	s.Contains(rec.Body.String(), ErrorInvalidIncludeAll.Code)
	s.service.AssertNotCalled(s.T(), "ListOrganizationCredentialConfigurationSummaries", mock.Anything,
		mock.Anything)
}

func (s *ConfigurationHandlerTestSuite) TestHandleGet_Success() {
	dto := &CredentialConfigurationDTO{ID: "cfg-1", Handle: "h", VCT: "v", Format: DefaultCredentialFormat}
	s.service.EXPECT().GetCredentialConfiguration(mock.Anything, "cfg-1").Return(dto, nil)

	req := httptest.NewRequest(http.MethodGet, configurationsPath+"/cfg-1", nil)
	req.SetPathValue("id", "cfg-1")
	rec := httptest.NewRecorder()
	s.handler.HandleGet(rec, req)

	s.Equal(http.StatusOK, rec.Code)
}

func (s *ConfigurationHandlerTestSuite) TestHandleGet_MissingID() {
	req := httptest.NewRequest(http.MethodGet, configurationsPath+"/", nil)
	rec := httptest.NewRecorder()
	s.handler.HandleGet(rec, req)

	s.Equal(http.StatusBadRequest, rec.Code)
}

func (s *ConfigurationHandlerTestSuite) TestHandleGet_NotFound() {
	s.service.EXPECT().GetCredentialConfiguration(mock.Anything, "missing").
		Return(nil, &ErrorConfigurationNotFound)

	req := httptest.NewRequest(http.MethodGet, configurationsPath+"/missing", nil)
	req.SetPathValue("id", "missing")
	rec := httptest.NewRecorder()
	s.handler.HandleGet(rec, req)

	s.Equal(http.StatusNotFound, rec.Code)
}

func (s *ConfigurationHandlerTestSuite) TestHandleUpdate_Success() {
	dto := &CredentialConfigurationDTO{ID: "cfg-1", Handle: "h", VCT: "v", Format: DefaultCredentialFormat}
	s.service.EXPECT().UpdateCredentialConfiguration(mock.Anything, "cfg-1", mock.Anything).Return(dto, nil)

	req := httptest.NewRequest(http.MethodPut, configurationsPath+"/cfg-1",
		strings.NewReader(`{"handle":"h","vct":"v","ouId":"ou-1"}`))
	req.SetPathValue("id", "cfg-1")
	rec := httptest.NewRecorder()
	s.handler.HandleUpdate(rec, req)

	s.Equal(http.StatusOK, rec.Code)
}

func (s *ConfigurationHandlerTestSuite) TestHandleUpdate_MissingID() {
	req := httptest.NewRequest(http.MethodPut, configurationsPath+"/", strings.NewReader(`{}`))
	rec := httptest.NewRecorder()
	s.handler.HandleUpdate(rec, req)

	s.Equal(http.StatusBadRequest, rec.Code)
}

func (s *ConfigurationHandlerTestSuite) TestHandleUpdate_InvalidBody() {
	req := httptest.NewRequest(http.MethodPut, configurationsPath+"/cfg-1", strings.NewReader("not json"))
	req.SetPathValue("id", "cfg-1")
	rec := httptest.NewRecorder()
	s.handler.HandleUpdate(rec, req)

	s.Equal(http.StatusBadRequest, rec.Code)
}

func (s *ConfigurationHandlerTestSuite) TestHandleUpdate_Immutable() {
	s.service.EXPECT().UpdateCredentialConfiguration(mock.Anything, "cfg-1", mock.Anything).
		Return(nil, &ErrorConfigurationImmutable)

	req := httptest.NewRequest(http.MethodPut, configurationsPath+"/cfg-1",
		strings.NewReader(`{"handle":"h","vct":"v","ouId":"ou-1"}`))
	req.SetPathValue("id", "cfg-1")
	rec := httptest.NewRecorder()
	s.handler.HandleUpdate(rec, req)

	s.Equal(http.StatusConflict, rec.Code)
}

func (s *ConfigurationHandlerTestSuite) TestHandleDelete_Success() {
	s.service.EXPECT().DeleteCredentialConfiguration(mock.Anything, "cfg-1").Return(nil)

	req := httptest.NewRequest(http.MethodDelete, configurationsPath+"/cfg-1", nil)
	req.SetPathValue("id", "cfg-1")
	rec := httptest.NewRecorder()
	s.handler.HandleDelete(rec, req)

	s.Equal(http.StatusNoContent, rec.Code)
}

func (s *ConfigurationHandlerTestSuite) TestHandleDelete_MissingID() {
	req := httptest.NewRequest(http.MethodDelete, configurationsPath+"/", nil)
	rec := httptest.NewRecorder()
	s.handler.HandleDelete(rec, req)

	s.Equal(http.StatusBadRequest, rec.Code)
}

func (s *ConfigurationHandlerTestSuite) TestHandleDelete_ServiceError() {
	s.service.EXPECT().DeleteCredentialConfiguration(mock.Anything, "cfg-1").
		Return(&tidcommon.InternalServerError)

	req := httptest.NewRequest(http.MethodDelete, configurationsPath+"/cfg-1", nil)
	req.SetPathValue("id", "cfg-1")
	rec := httptest.NewRecorder()
	s.handler.HandleDelete(rec, req)

	s.Equal(http.StatusInternalServerError, rec.Code)
}

func (s *ConfigurationHandlerTestSuite) TestRequestToDTOSanitizes() {
	validity := 120
	req := &credentialConfigurationRequest{
		Handle:      "  eudi-pid  ",
		OUID:        " ou-1 ",
		Name:        " EUDI PID ",
		Description: " A PID credential ",
		Format:      " dc+sd-jwt ",
		VCT:         " v ",
		Claims: []ClaimMapping{
			{Name: "  given_name  ", DisplayName: "  Given Name  "},
			{Name: "   ", DisplayName: "  unnamed  "},
		},
		Display:         &CredentialDisplay{Locale: " en-US ", LogoURI: " uri "},
		ValiditySeconds: &validity,
	}

	dto := requestToDTO(req)
	s.Equal("eudi-pid", dto.Handle)
	s.Equal("ou-1", dto.OUID)
	s.Equal("EUDI PID", dto.Name)
	s.Equal("A PID credential", dto.Description)
	s.Equal("dc+sd-jwt", dto.Format)
	s.Equal("v", dto.VCT)
	s.Require().Len(dto.Claims, 2)
	s.Equal("given_name", dto.Claims[0].Name)
	s.Equal("Given Name", dto.Claims[0].DisplayName)
	// The unnamed claim is trimmed but retained, so validation can reject it.
	s.Equal("", dto.Claims[1].Name)
	s.Equal("unnamed", dto.Claims[1].DisplayName)
	s.Require().NotNil(dto.Display)
	s.Equal("en-US", dto.Display.Locale)
	s.Equal(120, *dto.ValiditySeconds)
}

func (s *ConfigurationHandlerTestSuite) TestSanitizeClaimsKeepsUnnamedForValidation() {
	out := sanitizeClaims([]ClaimMapping{{Name: "   "}})
	s.Require().Len(out, 1)
	s.Equal("", out[0].Name)
}

func (s *ConfigurationHandlerTestSuite) TestSanitizeClaimsNilWhenAbsent() {
	s.Nil(sanitizeClaims(nil))
}

func (s *ConfigurationHandlerTestSuite) TestSanitizeDisplayNil() {
	s.Nil(sanitizeDisplay(nil))
}

func (s *ConfigurationHandlerTestSuite) TestSanitizeDisplayAllEmpty() {
	s.Nil(sanitizeDisplay(&CredentialDisplay{Locale: " ", LogoURI: " "}))
}

func (s *ConfigurationHandlerTestSuite) TestSanitizeDisplayKeepsColorsAndTranslations() {
	out := sanitizeDisplay(&CredentialDisplay{
		Locale:             " en-US ",
		LogoAltText:        " Crest ",
		BackgroundColor:    " #0b2a4a ",
		BackgroundImageURI: " https://example.com/bg.png ",
		TextColor:          " #FFFFFF ",
		Localizations:      []LocalizedDisplay{{Locale: " fr-FR ", Name: " Identité ", Description: " PID "}},
	})
	s.Require().NotNil(out)
	s.Equal(CredentialDisplay{
		Locale:             "en-US",
		LogoAltText:        "Crest",
		BackgroundColor:    "#0b2a4a",
		BackgroundImageURI: "https://example.com/bg.png",
		TextColor:          "#FFFFFF",
		Localizations:      []LocalizedDisplay{{Locale: "fr-FR", Name: "Identité", Description: "PID"}},
	}, *out)
}

func (s *ConfigurationHandlerTestSuite) TestSanitizeDisplayOnlyTranslations() {
	out := sanitizeDisplay(&CredentialDisplay{Localizations: []LocalizedDisplay{{Locale: "fr-FR", Name: "Identité"}}})
	s.Require().NotNil(out)
	s.Len(out.Localizations, 1)
}

func (s *ConfigurationHandlerTestSuite) TestSanitizeClaimsKeepsTranslations() {
	out := sanitizeClaims([]ClaimMapping{
		{Name: "given_name", LocalizedDisplayNames: map[string]string{" fr-FR ": " Prénom "}},
	})
	s.Require().Len(out, 1)
	s.Equal(map[string]string{"fr-FR": "Prénom"}, out[0].LocalizedDisplayNames)
	s.Nil(sanitizeLocalizedNames(nil))
}

func (s *ConfigurationHandlerTestSuite) TestWriteConfigurationErrorServerError() {
	rec := httptest.NewRecorder()
	writeConfigurationError(context.Background(), rec, &tidcommon.InternalServerError)
	s.Equal(http.StatusInternalServerError, rec.Code)
}
