// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package credential

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/suite"
	"gopkg.in/yaml.v3"
)

type ModelTestSuite struct {
	suite.Suite
}

func TestModelTestSuite(t *testing.T) {
	suite.Run(t, new(ModelTestSuite))
}

func (s *ModelTestSuite) TestToResponse() {
	validity := 3600
	dto := CredentialConfigurationDTO{
		ID:       "cfg-1",
		Handle:   "eudi-pid",
		OUID:     "ou-1",
		OUHandle: "default",
		Format:   DefaultCredentialFormat,
		VCT:      "urn:eudi:pid:de:1",
		Claims:   []ClaimMapping{{Name: "given_name", DisplayName: "Given Name"}},
		Display: &CredentialDisplay{
			Locale: "en-US", LogoURI: "https://example.com/logo.png",
		},
		ValiditySeconds: &validity,
	}

	resp := toResponse(dto)
	s.Equal("cfg-1", resp.ID)
	s.Equal("eudi-pid", resp.Handle)
	s.Equal("ou-1", resp.OUID)
	s.Equal("default", resp.OUHandle)
	s.Equal(DefaultCredentialFormat, resp.Format)
	s.Equal("urn:eudi:pid:de:1", resp.VCT)
	s.Require().Len(resp.Claims, 1)
	s.Require().NotNil(resp.Display)
	s.Equal("en-US", resp.Display.Locale)
	s.Require().NotNil(resp.ValiditySeconds)
	s.Equal(3600, *resp.ValiditySeconds)
}

func (s *ModelTestSuite) TestToConfigSummaryWithDisplay() {
	dto := CredentialConfigurationDTO{
		ID:       "cfg-1",
		Handle:   "eudi-pid",
		OUID:     "ou-1",
		OUHandle: "default",
		Name:     "EUDI PID",
		Format:   DefaultCredentialFormat,
		VCT:      "urn:eudi:pid:de:1",
	}

	summary := toConfigSummary(dto)
	s.Equal("cfg-1", summary.ID)
	s.Equal("eudi-pid", summary.Handle)
	s.Equal("ou-1", summary.OUID)
	s.Equal("default", summary.OUHandle)
	s.Equal(DefaultCredentialFormat, summary.Format)
	s.Equal("urn:eudi:pid:de:1", summary.VCT)
	s.Equal("EUDI PID", summary.Name)
}

func (s *ModelTestSuite) TestToConfigSummaryWithoutName() {
	summary := toConfigSummary(CredentialConfigurationDTO{ID: "cfg-2", Handle: "h", VCT: "v"})
	s.Equal("cfg-2", summary.ID)
	s.Empty(summary.Name)
}

func (s *ModelTestSuite) TestPreAuthorizedEnabledDefaultsToTrueAndKeepsFalse() {
	s.True(CredentialConfigurationDTO{}.PreAuthorizedAllowed())
	off := false
	s.False(CredentialConfigurationDTO{PreAuthorizedEnabled: &off}.PreAuthorizedAllowed())

	resp := toResponse(CredentialConfigurationDTO{ID: "c", Handle: "h", VCT: "v"})
	s.Require().NotNil(resp.PreAuthorizedEnabled)
	s.True(*resp.PreAuthorizedEnabled)
	resp = toResponse(CredentialConfigurationDTO{ID: "c", Handle: "h", VCT: "v", PreAuthorizedEnabled: &off})
	s.False(*resp.PreAuthorizedEnabled)
	body, err := json.Marshal(resp)
	s.Require().NoError(err)
	s.Contains(string(body), `"preAuthorizedEnabled":false`)

	absent, err := parseToConfigurationDTOWrapper([]byte("id: c\nhandle: h\nvct: v\n"))
	s.Require().NoError(err)
	s.Nil(absent.(*CredentialConfigurationDTO).PreAuthorizedEnabled)
	explicit, err := parseToConfigurationDTOWrapper([]byte("id: c\nhandle: h\nvct: v\npreAuthorizedEnabled: false\n"))
	s.Require().NoError(err)
	s.False(explicit.(*CredentialConfigurationDTO).PreAuthorizedAllowed())

	// In a request that creates a configuration, absent and null mean true, and an explicit false is kept.
	for body, want := range map[string]bool{
		`{"handle":"h","vct":"v"}`: true, `{"handle":"h","vct":"v","preAuthorizedEnabled":null}`: true,
		`{"handle":"h","vct":"v","preAuthorizedEnabled":true}`:  true,
		`{"handle":"h","vct":"v","preAuthorizedEnabled":false}`: false,
	} {
		var req credentialConfigurationRequest
		s.Require().NoError(json.Unmarshal([]byte(body), &req))
		s.Equal(want, requestToDTO(&req).PreAuthorizedAllowed(), body)
	}

	// An explicit false survives the export of the configuration and a reload.
	exported, err := yaml.Marshal(
		CredentialConfigurationDTO{ID: "c", Handle: "h", VCT: "v", PreAuthorizedEnabled: &off})
	s.Require().NoError(err)
	s.Contains(string(exported), "preAuthorizedEnabled: false")

	// Validation leaves an absent value absent: an update keeps the stored one.
	dto := &CredentialConfigurationDTO{Handle: "h", VCT: "v"}
	s.Nil(validateConfiguration(dto))
	s.Nil(dto.PreAuthorizedEnabled)
	s.Nil(dto.TxCode)
}

func (s *ModelTestSuite) TestTxCodeSettingInResponseAndDocument() {
	resp := toResponse(CredentialConfigurationDTO{ID: "c", Handle: "h", VCT: "v", TxCode: strPtr(TxCodeNone)})
	s.Require().NotNil(resp.TxCode)
	s.Equal(TxCodeNone, *resp.TxCode)
	resp = toResponse(CredentialConfigurationDTO{ID: "c", Handle: "h", VCT: "v", TxCode: strPtr("")})
	s.Nil(resp.TxCode, "a configuration that follows the server says nothing")

	parsed, err := parseToConfigurationDTOWrapper([]byte("id: c\nhandle: h\nvct: v\ntxCode: required\n"))
	s.Require().NoError(err)
	s.Equal(TxCodeRequired, parsed.(*CredentialConfigurationDTO).TxCodeSetting())
}

// strPtr returns a pointer to value.
func strPtr(value string) *string { return &value }
