// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package idp

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/cmodels"
	"github.com/thunder-id/thunderid/internal/system/log"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

const (
	testCredentialIssuer = "https://issuer.example.com"
	testVCIssuerID       = "idp-1"
)

// newTestCertificatePEM mints a self-signed certificate valid until notAfter and returns it as PEM.
func newTestCertificatePEM(t *testing.T, commonName string, notAfter time.Time) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	serial, err := rand.Int(rand.Reader, big.NewInt(1<<62))
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: commonName},
		NotBefore:             notAfter.Add(-48 * time.Hour),
		NotAfter:              notAfter,
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	return string(pem.EncodeToMemory(&pem.Block{Type: pemBlockTypeCertificate, Bytes: der}))
}

func validTestCertificatePEM(t *testing.T, commonName string) string {
	t.Helper()
	return newTestCertificatePEM(t, commonName, time.Now().Add(24*time.Hour))
}

func vcIssuerTestProperties(t *testing.T, issuer string, certs []TrustedCertificate,
	subjectClaim string) []cmodels.Property {
	t.Helper()
	encoded, err := json.Marshal(certs)
	require.NoError(t, err)
	var props []cmodels.Property
	for name, value := range map[string]string{
		PropCredentialIssuer:    issuer,
		PropTrustedCertificates: string(encoded),
		PropSubjectClaim:        subjectClaim,
	} {
		if value == "" {
			continue
		}
		prop, propErr := cmodels.NewProperty(name, value, false)
		require.NoError(t, propErr)
		props = append(props, *prop)
	}
	return props
}

type VCIssuerValidationTestSuite struct {
	suite.Suite
	logger *log.Logger
}

func TestVCIssuerValidationTestSuite(t *testing.T) {
	suite.Run(t, new(VCIssuerValidationTestSuite))
}

func (s *VCIssuerValidationTestSuite) SetupTest() {
	s.logger = log.GetLogger()
}

func (s *VCIssuerValidationTestSuite) validate(issuer string, certs []TrustedCertificate,
	subjectClaim string) *tidcommon.ServiceError {
	return validateIDP(context.Background(), &providers.IDPDTO{Name: "wallet", Type: providers.IDPTypeVCIssuer,
		Properties: vcIssuerTestProperties(s.T(), issuer, certs, subjectClaim)}, s.logger)
}

func (s *VCIssuerValidationTestSuite) oneCert() []TrustedCertificate {
	return []TrustedCertificate{{Name: "ca", Certificate: validTestCertificatePEM(s.T(), "ca")}}
}

func (s *VCIssuerValidationTestSuite) TestValid() {
	s.Nil(s.validate(testCredentialIssuer, s.oneCert(), "email"))
}

func (s *VCIssuerValidationTestSuite) TestMissingRequiredProperties() {
	_, svcErr := validateIDPProperties(context.Background(), providers.IDPTypeVCIssuer, nil, s.logger)
	s.NotNil(svcErr)
	s.Equal(ErrorInvalidIDPProperty.Code, svcErr.Code)
}

func (s *VCIssuerValidationTestSuite) TestCredentialIssuer() {
	for _, issuer := range []string{"http://issuer.example.com", "issuer.example.com", "https://", "::bad",
		"https://issuer.example.com?tenant=a", "https://issuer.example.com#x", "https://user@issuer.example.com"} {
		svcErr := s.validate(issuer, s.oneCert(), "email")
		s.Require().NotNil(svcErr, issuer)
		s.Equal(ErrorIDPInvalidCredentialIssuer.Code, svcErr.Code)
	}
}

func (s *VCIssuerValidationTestSuite) TestSubjectClaim() {
	cases := map[string]tidcommon.ServiceError{
		"a:b":  ErrorIDPInvalidSubjectClaim,
		"a..b": ErrorIDPInvalidSubjectClaim,
		".a":   ErrorIDPInvalidSubjectClaim,
		"a.":   ErrorIDPInvalidSubjectClaim,
		".":    ErrorIDPInvalidSubjectClaim,
		"   ":  ErrorInvalidIDPProperty,
	}
	for claim, want := range cases {
		svcErr := s.validate(testCredentialIssuer, s.oneCert(), claim)
		s.Require().NotNil(svcErr, claim)
		s.Equal(want.Code, svcErr.Code, claim)
	}
}

func (s *VCIssuerValidationTestSuite) TestTrustedCertificatesRules() {
	good := validTestCertificatePEM(s.T(), "good")
	other := validTestCertificatePEM(s.T(), "other")
	expired := newTestCertificatePEM(s.T(), "old", time.Now().Add(-time.Hour))
	tooMany := make([]TrustedCertificate, maxTrustedCertificates+1)
	for i := range tooMany {
		tooMany[i] = TrustedCertificate{Name: string(rune('a' + i)), Certificate: validTestCertificatePEM(s.T(), "c")}
	}
	cases := map[string]struct {
		certs []TrustedCertificate
		want  tidcommon.ServiceError
		name  string
	}{
		"none":     {[]TrustedCertificate{}, ErrorIDPInvalidTrustedCertificates, ""},
		"too many": {tooMany, ErrorIDPInvalidTrustedCertificates, ""},
		"unnamed":  {[]TrustedCertificate{{Name: " ", Certificate: good}}, ErrorIDPInvalidTrustedCertificates, ""},
		"duplicate name": {[]TrustedCertificate{{Name: "a", Certificate: good}, {Name: "a", Certificate: other}},
			ErrorIDPDuplicateTrustedCertificate, "a"},
		"duplicate cert": {[]TrustedCertificate{{Name: "a", Certificate: good}, {Name: "b", Certificate: good}},
			ErrorIDPDuplicateTrustedCertificate, "b"},
		"not pem":   {[]TrustedCertificate{{Name: "a", Certificate: "nope"}}, ErrorIDPInvalidTrustedCertificate, "a"},
		"blank pem": {[]TrustedCertificate{{Name: "a", Certificate: ""}}, ErrorIDPInvalidTrustedCertificate, "a"},
		"two blocks": {[]TrustedCertificate{{Name: "a", Certificate: good + other}},
			ErrorIDPInvalidTrustedCertificate, "a"},
		"not certificate": {[]TrustedCertificate{{Name: "a",
			Certificate: "-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n"}},
			ErrorIDPInvalidTrustedCertificate, "a"},
		"expired": {[]TrustedCertificate{{Name: "a", Certificate: expired}}, ErrorIDPTrustedCertificateExpired, "a"},
	}
	for name, tc := range cases {
		svcErr := s.validate(testCredentialIssuer, tc.certs, "email")
		s.Require().NotNil(svcErr, name)
		s.Equal(tc.want.Code, svcErr.Code, name)
		if tc.name != "" {
			s.Equal(tc.name, svcErr.ErrorDescription.Params["name"], name)
		} else {
			s.Equal("10", svcErr.ErrorDescription.Params["max"], name)
		}
	}
}

func (s *VCIssuerValidationTestSuite) TestExpiredCertificateAcceptedWhenLoadingExisting() {
	expired := []TrustedCertificate{{Name: "old", Certificate: newTestCertificatePEM(s.T(), "old",
		time.Now().Add(-time.Hour))}}

	svcErr := validateTrustedCertificates(context.Background(), expired, nil, s.logger)
	s.Require().NotNil(svcErr)
	s.Equal(ErrorIDPTrustedCertificateExpired.Code, svcErr.Code)

	s.Nil(validateTrustedCertificates(WithExpiredCertificatesAllowed(context.Background()), expired, nil, s.logger))
	s.Nil(validateTrustedCertificates(context.Background(), expired, map[string]bool{"old": true}, s.logger))
	dto := &providers.IDPDTO{Name: "wallet", Type: providers.IDPTypeVCIssuer,
		Properties: vcIssuerTestProperties(s.T(), testCredentialIssuer, expired, "email")}
	s.NoError(ValidateIDP(dto))
}

func (s *VCIssuerValidationTestSuite) TestPropertiesAreStoredTrimmed() {
	props := vcIssuerTestProperties(s.T(), "  "+testCredentialIssuer+" ", s.oneCert(), " email ")
	s.Nil(validateVCIssuerProperties(props))
	s.Equal(testCredentialIssuer, GetPropertyValue(props, PropCredentialIssuer))
	s.Equal("email", GetPropertyValue(props, PropSubjectClaim))
}

func (s *VCIssuerValidationTestSuite) TestCredentialIssuerMustBeLowercaseSchemeAndHost() {
	for _, issuer := range []string{"HTTPS://issuer.example.com", "https://Issuer.example.com"} {
		svcErr := s.validate(issuer, s.oneCert(), "email")
		s.Require().NotNil(svcErr, issuer)
		s.Equal(ErrorIDPInvalidCredentialIssuer.Code, svcErr.Code)
	}
	s.Nil(s.validate("https://issuer.example.com/Tenant-A", s.oneCert(), "email"))
}

func (s *VCIssuerValidationTestSuite) TestMalformedTrustedCertificatesJSON() {
	props := vcIssuerTestProperties(s.T(), testCredentialIssuer, s.oneCert(), "email")
	for i := range props {
		if props[i].GetName() == PropTrustedCertificates {
			bad, _ := cmodels.NewProperty(PropTrustedCertificates, "{not json", false)
			props[i] = *bad
		}
	}
	svcErr := validateIDP(context.Background(),
		&providers.IDPDTO{Name: "wallet", Type: providers.IDPTypeVCIssuer, Properties: props}, s.logger)
	s.Require().NotNil(svcErr)
	s.Equal(ErrorIDPInvalidTrustedCertificates.Code, svcErr.Code)
}

func (s *VCIssuerValidationTestSuite) TestOnlyCreateChecksCertificatesUpfront() {
	dto := &providers.IDPDTO{Name: "wallet", Type: providers.IDPTypeVCIssuer,
		Properties: vcIssuerTestProperties(s.T(), testCredentialIssuer, []TrustedCertificate{{Name: "ca"}}, "email")}
	s.Nil(validateIDPDetails(context.Background(), dto, s.logger))

	svcErr := validateIDP(context.Background(), dto, s.logger)
	s.Require().NotNil(svcErr)
	s.Equal(ErrorIDPInvalidTrustedCertificate.Code, svcErr.Code)
}

func (s *VCIssuerValidationTestSuite) TestNoOIDCDefaultsApplied() {
	props, svcErr := validateIDPProperties(context.Background(), providers.IDPTypeVCIssuer,
		vcIssuerTestProperties(s.T(), testCredentialIssuer, s.oneCert(), "email"), s.logger)
	s.Nil(svcErr)
	s.Len(props, 3)
	s.Empty(GetPropertyValue(props, PropScopes))
}

func (s *VCIssuerValidationTestSuite) TestValidateIDPAcceptsType() {
	dto := &providers.IDPDTO{
		Name: "wallet", Type: providers.IDPTypeVCIssuer,
		Properties: vcIssuerTestProperties(s.T(), testCredentialIssuer, s.oneCert(), "email"),
	}
	s.NoError(ValidateIDP(dto))
}

func (s *VCIssuerValidationTestSuite) TestTrustedCertificatesHelper() {
	certs, err := TrustedCertificates(nil)
	s.NoError(err)
	s.Nil(certs)

	certs, err = TrustedCertificates(&providers.IDPDTO{})
	s.NoError(err)
	s.Nil(certs)

	want := s.oneCert()
	certs, err = TrustedCertificates(&providers.IDPDTO{
		Properties: vcIssuerTestProperties(s.T(), testCredentialIssuer, want, "email")})
	s.NoError(err)
	s.Equal(want, certs)

	bad, _ := cmodels.NewProperty(PropTrustedCertificates, "oops", false)
	_, err = TrustedCertificates(&providers.IDPDTO{Properties: []cmodels.Property{*bad}})
	s.Error(err)
}

func (s *VCIssuerValidationTestSuite) TestParseTrustedCertificate() {
	pemValue := validTestCertificatePEM(s.T(), "x")
	cert, err := ParseTrustedCertificate(pemValue)
	s.NoError(err)
	s.Equal("x", cert.Subject.CommonName)
	_, err = ParseTrustedCertificate("")
	s.Error(err)
	_, err = ParseTrustedCertificate(pemValue + pemValue)
	s.Error(err)
}

func (s *IDPServiceTestSuite) vcIssuerDTO(issuer string, certs []TrustedCertificate) *providers.IDPDTO {
	return &providers.IDPDTO{
		Name: "wallet", Type: providers.IDPTypeVCIssuer, OUID: "ou-1",
		Properties: vcIssuerTestProperties(s.T(), issuer, certs, "email"),
	}
}

func (s *IDPServiceTestSuite) TestCreateVCIssuer() {
	dto := s.vcIssuerDTO(testCredentialIssuer,
		[]TrustedCertificate{{Name: "ca", Certificate: validTestCertificatePEM(s.T(), "ca")}})
	s.mockStore.On("GetIdentityProviderByName", mock.Anything, "wallet").
		Return((*providers.IDPDTO)(nil), ErrIDPNotFound)
	s.mockStore.On("CreateIdentityProvider", mock.Anything, mock.Anything).Return(nil)

	created, svcErr := s.idpService.CreateIdentityProvider(context.Background(), dto)
	s.Nil(svcErr)
	s.Equal(providers.IDPTypeVCIssuer, created.Type)
}

func (s *IDPServiceTestSuite) TestCreateVCIssuerExpiredCertificate() {
	expired := []TrustedCertificate{{Name: "old", Certificate: newTestCertificatePEM(s.T(), "old",
		time.Now().Add(-time.Hour))}}

	s.Run("management API refuses it", func() {
		_, svcErr := s.idpService.CreateIdentityProvider(context.Background(),
			s.vcIssuerDTO(testCredentialIssuer, expired))
		s.Require().NotNil(svcErr)
		s.Equal(ErrorIDPTrustedCertificateExpired.Code, svcErr.Code)
	})

	s.Run("import accepts it", func() {
		s.mockStore.On("GetIdentityProviderByName", mock.Anything, "wallet").
			Return((*providers.IDPDTO)(nil), ErrIDPNotFound)
		s.mockStore.On("CreateIdentityProvider", mock.Anything, mock.Anything).Return(nil)

		created, svcErr := s.idpService.CreateIdentityProvider(
			WithExpiredCertificatesAllowed(context.Background()), s.vcIssuerDTO(testCredentialIssuer, expired))
		s.Nil(svcErr)
		s.NotNil(created)
	})
}

func (s *IDPServiceTestSuite) TestUpdateVCIssuerExpiredCertificate() {
	expired := []TrustedCertificate{{Name: "old", Certificate: newTestCertificatePEM(s.T(), "old",
		time.Now().Add(-time.Hour))}}
	existing := s.vcIssuerDTO(testCredentialIssuer, expired)
	existing.ID = testVCIssuerID
	s.mockStore.On("GetIdentityProvider", mock.Anything, testVCIssuerID).Return(existing, nil).Maybe()
	s.mockStore.On("GetIdentityProviderByName", mock.Anything, mock.Anything).Return(existing, nil).Maybe()
	s.mockStore.On("UpdateIdentityProvider", mock.Anything, mock.Anything).Return(nil).Maybe()

	s.Run("a new expired PEM from the API is refused", func() {
		_, svcErr := s.idpService.UpdateIdentityProvider(context.Background(), testVCIssuerID,
			s.vcIssuerDTO(testCredentialIssuer, expired))
		s.Require().NotNil(svcErr)
		s.Equal(ErrorIDPTrustedCertificateExpired.Code, svcErr.Code)
	})

	s.Run("a blank PEM keeps the stored expired certificate", func() {
		_, svcErr := s.idpService.UpdateIdentityProvider(context.Background(), testVCIssuerID,
			s.vcIssuerDTO(testCredentialIssuer, []TrustedCertificate{{Name: "old"}}))
		s.Nil(svcErr)
	})

	s.Run("an import accepts an expired PEM", func() {
		_, svcErr := s.idpService.UpdateIdentityProvider(
			WithExpiredCertificatesAllowed(context.Background()), testVCIssuerID,
			s.vcIssuerDTO(testCredentialIssuer, expired))
		s.Nil(svcErr)
	})
}

func (s *IDPServiceTestSuite) TestUpdateRefusesATypeChange() {
	cases := map[string]struct {
		existingType providers.IDPType
	}{
		"out of a credential issuer": {providers.IDPTypeVCIssuer},
		"between other types":        {providers.IDPTypeGoogle},
	}
	for name, tc := range cases {
		s.Run(name, func() {
			dto := &providers.IDPDTO{Name: "o", OUID: "ou-1", Type: providers.IDPTypeOIDC,
				Properties: createOIDCProperties()}
			existing := &providers.IDPDTO{ID: testVCIssuerID, Name: "o", OUID: "ou-1", Type: tc.existingType}
			s.mockStore.ExpectedCalls = nil
			s.mockStore.On("GetIdentityProvider", mock.Anything, testVCIssuerID).Return(existing, nil)

			_, svcErr := s.idpService.UpdateIdentityProvider(context.Background(), testVCIssuerID, dto)
			s.Require().NotNil(svcErr)
			s.Equal(ErrorIDPTypeImmutable.Code, svcErr.Code)
			s.mockStore.AssertNotCalled(s.T(), "UpdateIdentityProvider", mock.Anything, mock.Anything)
		})
	}
}

func (s *IDPServiceTestSuite) TestUpdateVCIssuerCarriesStoredCertificate() {
	stored := []TrustedCertificate{
		{Name: "ca", Certificate: validTestCertificatePEM(s.T(), "ca")},
		{Name: "old", Certificate: validTestCertificatePEM(s.T(), "old")},
	}
	existing := s.vcIssuerDTO(testCredentialIssuer, stored)
	existing.ID = testVCIssuerID
	newCert := validTestCertificatePEM(s.T(), "new")
	dto := s.vcIssuerDTO(testCredentialIssuer, []TrustedCertificate{
		{Name: "ca"}, {Name: "new", Certificate: newCert}})

	s.mockStore.On("GetIdentityProvider", mock.Anything, testVCIssuerID).Return(existing, nil)
	s.mockStore.On("GetIdentityProviderByName", mock.Anything, mock.Anything).Return(existing, nil).Maybe()
	s.mockStore.On("UpdateIdentityProvider", mock.Anything, mock.Anything).Return(nil)

	updated, svcErr := s.idpService.UpdateIdentityProvider(context.Background(), testVCIssuerID, dto)
	s.Nil(svcErr)
	certs, err := TrustedCertificates(updated)
	s.NoError(err)
	s.Equal([]TrustedCertificate{{Name: "ca", Certificate: stored[0].Certificate},
		{Name: "new", Certificate: newCert}}, certs)
}

func (s *IDPServiceTestSuite) TestUpdateVCIssuerRejectsMissingStoredCertificate() {
	existing := s.vcIssuerDTO(testCredentialIssuer,
		[]TrustedCertificate{{Name: "ca", Certificate: validTestCertificatePEM(s.T(), "ca")}})
	existing.ID = testVCIssuerID
	dto := s.vcIssuerDTO(testCredentialIssuer, []TrustedCertificate{{Name: "unknown"}})
	s.mockStore.On("GetIdentityProvider", mock.Anything, testVCIssuerID).Return(existing, nil)

	_, svcErr := s.idpService.UpdateIdentityProvider(context.Background(), testVCIssuerID, dto)
	s.NotNil(svcErr)
	s.Equal(ErrorIDPTrustedCertificateMissing.Code, svcErr.Code)
	s.Equal("unknown", svcErr.ErrorDescription.Params["name"])
}

func (s *IDPServiceTestSuite) TestUpdateVCIssuerFailsOnUnreadableStoredCertificates() {
	existing := s.vcIssuerDTO(testCredentialIssuer, nil)
	existing.ID = testVCIssuerID
	bad, err := cmodels.NewProperty(PropTrustedCertificates, "{not json", false)
	s.Require().NoError(err)
	for i := range existing.Properties {
		if existing.Properties[i].GetName() == PropTrustedCertificates {
			existing.Properties[i] = *bad
		}
	}
	dto := s.vcIssuerDTO(testCredentialIssuer,
		[]TrustedCertificate{{Name: "ca", Certificate: validTestCertificatePEM(s.T(), "ca")}})
	s.mockStore.On("GetIdentityProvider", mock.Anything, testVCIssuerID).Return(existing, nil)

	_, svcErr := s.idpService.UpdateIdentityProvider(context.Background(), testVCIssuerID, dto)
	s.Require().NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (s *IDPServiceTestSuite) TestUpdateVCIssuerRejectsIssuerChange() {
	certs := []TrustedCertificate{{Name: "ca", Certificate: validTestCertificatePEM(s.T(), "ca")}}
	existing := s.vcIssuerDTO(testCredentialIssuer, certs)
	existing.ID = testVCIssuerID
	dto := s.vcIssuerDTO("https://other.example.com", certs)
	s.mockStore.On("GetIdentityProvider", mock.Anything, testVCIssuerID).Return(existing, nil)

	_, svcErr := s.idpService.UpdateIdentityProvider(context.Background(), testVCIssuerID, dto)
	s.NotNil(svcErr)
	s.Equal(ErrorIDPCredentialIssuerImmutable.Code, svcErr.Code)
}

func (s *IDPServiceTestSuite) TestUpdateVCIssuerRejectsDuplicateAfterCarryOver() {
	pemValue := validTestCertificatePEM(s.T(), "ca")
	existing := s.vcIssuerDTO(testCredentialIssuer, []TrustedCertificate{{Name: "ca", Certificate: pemValue}})
	existing.ID = testVCIssuerID
	dto := s.vcIssuerDTO(testCredentialIssuer, []TrustedCertificate{
		{Name: "ca"}, {Name: "copy", Certificate: pemValue}})
	s.mockStore.On("GetIdentityProvider", mock.Anything, testVCIssuerID).Return(existing, nil)

	_, svcErr := s.idpService.UpdateIdentityProvider(context.Background(), testVCIssuerID, dto)
	s.Require().NotNil(svcErr)
	s.Equal(ErrorIDPDuplicateTrustedCertificate.Code, svcErr.Code)
	s.Equal("copy", svcErr.ErrorDescription.Params["name"])
}

func (s *IDPServiceTestSuite) TestUpdateVCIssuerRefusesInvalidRequestedCertificates() {
	existing := s.vcIssuerDTO(testCredentialIssuer,
		[]TrustedCertificate{{Name: "ca", Certificate: validTestCertificatePEM(s.T(), "ca")}})
	existing.ID = testVCIssuerID
	malformed := s.vcIssuerDTO(testCredentialIssuer, nil)
	bad, err := cmodels.NewProperty(PropTrustedCertificates, "{not json", false)
	s.Require().NoError(err)
	for i := range malformed.Properties {
		if malformed.Properties[i].GetName() == PropTrustedCertificates {
			malformed.Properties[i] = *bad
		}
	}
	cases := map[string]struct {
		dto  *providers.IDPDTO
		want tidcommon.ServiceError
	}{
		"not a JSON array": {malformed, ErrorIDPInvalidTrustedCertificates},
		"unnamed without PEM": {s.vcIssuerDTO(testCredentialIssuer, []TrustedCertificate{{Name: " "}}),
			ErrorIDPInvalidTrustedCertificates},
		"none": {s.vcIssuerDTO(testCredentialIssuer, []TrustedCertificate{}), ErrorIDPInvalidTrustedCertificates},
		"not PEM": {s.vcIssuerDTO(testCredentialIssuer, []TrustedCertificate{{Name: "ca", Certificate: "nope"}}),
			ErrorIDPInvalidTrustedCertificate},
	}
	for name, tc := range cases {
		s.Run(name, func() {
			s.mockStore.ExpectedCalls = nil
			s.mockStore.On("GetIdentityProvider", mock.Anything, testVCIssuerID).Return(existing, nil)

			_, svcErr := s.idpService.UpdateIdentityProvider(context.Background(), testVCIssuerID, tc.dto)
			s.Require().NotNil(svcErr)
			s.Equal(tc.want.Code, svcErr.Code)
			s.mockStore.AssertNotCalled(s.T(), "UpdateIdentityProvider", mock.Anything, mock.Anything)
		})
	}
}

func (s *IDPServiceTestSuite) TestUpdateIntoVCIssuerFromOtherTypeIsRejected() {
	existing := &providers.IDPDTO{ID: testVCIssuerID, Name: "o", OUID: "ou-1", Type: providers.IDPTypeOIDC,
		Properties: createOIDCProperties()}
	dto := s.vcIssuerDTO(testCredentialIssuer, []TrustedCertificate{{Name: "ca"}})
	s.mockStore.On("GetIdentityProvider", mock.Anything, testVCIssuerID).Return(existing, nil)

	_, svcErr := s.idpService.UpdateIdentityProvider(context.Background(), testVCIssuerID, dto)
	s.NotNil(svcErr)
	s.Equal(ErrorIDPTypeImmutable.Code, svcErr.Code)
}

func (s *IDPServiceTestSuite) TestApplySchemaAwareDefaultsLeavesVCIssuerAlone() {
	dto := s.vcIssuerDTO(testCredentialIssuer, nil)
	s.idpService.ApplySchemaAwareDefaults(context.Background(), dto)
	s.Nil(dto.AttributeConfiguration)
}
