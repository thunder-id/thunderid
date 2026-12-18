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

func (s *ModelTestSuite) TestLocalizedDisplayYAMLAndJSONKeys() {
	src := []byte(`
locale: en-US
backgroundColor: "#12107c"
textColor: "#FFFFFF"
backgroundImageUri: https://card
logoAltText: Crest
localizations:
  - locale: fr-FR
    name: Identité
    description: Identité nationale
`)
	var d CredentialDisplay
	s.Require().NoError(yaml.Unmarshal(src, &d))
	s.Equal("#12107c", d.BackgroundColor)
	s.Equal("#FFFFFF", d.TextColor)
	s.Equal("https://card", d.BackgroundImageURI)
	s.Equal("Crest", d.LogoAltText)
	s.Equal([]LocalizedDisplay{{Locale: "fr-FR", Name: "Identité", Description: "Identité nationale"}}, d.Localizations)

	var c ClaimMapping
	s.Require().NoError(yaml.Unmarshal([]byte("name: given_name\nlocalizedDisplayNames:\n  fr-FR: Prénom\n"), &c))
	s.Equal(map[string]string{"fr-FR": "Prénom"}, c.LocalizedDisplayNames)

	// The stored JSON keeps the same camelCase keys as the API.
	b, err := json.Marshal(d)
	s.Require().NoError(err)
	s.Contains(string(b), `"backgroundColor":"#12107c"`)
	s.Contains(string(b), `"localizations":[{"locale":"fr-FR"`)
}

func (s *ModelTestSuite) TestConformanceProfileInResponseAndDocument() {
	dto := CredentialConfigurationDTO{ID: "c", Handle: "h", VCT: "v", ConformanceProfile: "eudi"}
	s.Equal("eudi", toResponse(dto).ConformanceProfile)

	parsed, err := parseToConfigurationDTOWrapper([]byte("id: c\nhandle: h\nvct: v\nconformanceProfile: haip\n"))
	s.Require().NoError(err)
	s.Equal("haip", parsed.(*CredentialConfigurationDTO).ConformanceProfile)
}
