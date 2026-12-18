// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package connection

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"gopkg.in/yaml.v3"

	"github.com/thunder-id/thunderid/internal/idp"
	"github.com/thunder-id/thunderid/internal/system/cmodels"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

const (
	testVCIssuerURL = "https://issuer.example.com"
	testVCIssuerID  = "vc-1"
)

// newVCIssuerTestCertificate mints a self-signed certificate valid for a day and returns it as PEM.
func newVCIssuerTestCertificate(t *testing.T, commonName string) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	serial, err := rand.Int(rand.Reader, big.NewInt(1<<62))
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: commonName},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

type VCIssuerTestSuite struct {
	suite.Suite
}

func TestVCIssuerSuite(t *testing.T) {
	suite.Run(t, new(VCIssuerTestSuite))
}

func (s *VCIssuerTestSuite) request() vcIssuerConnectionRequest {
	return vcIssuerConnectionRequest{
		Name: "Wallet issuer", OUID: "ou-1", CredentialIssuer: testVCIssuerURL, SubjectClaim: "email",
		TrustedCertificates: []idp.TrustedCertificate{
			{Name: "ca", Certificate: newVCIssuerTestCertificate(s.T(), "ca")}},
	}
}

func (s *VCIssuerTestSuite) TestToIDPDTOMapsProperties() {
	req := s.request()
	dto, err := vcIssuerToIDPDTO(req)
	s.Require().NoError(err)
	s.Equal(providers.IDPTypeVCIssuer, dto.Type)

	values, err := propertyValues(dto.Properties)
	s.Require().NoError(err)
	s.Equal(testVCIssuerURL, values[idp.PropCredentialIssuer])
	s.Equal("email", values[idp.PropSubjectClaim])
	s.Require().NoError(idp.ValidateIDP(dto))

	certs, err := idp.TrustedCertificates(dto)
	s.Require().NoError(err)
	s.Equal(req.TrustedCertificates, certs)
}

func (s *VCIssuerTestSuite) TestToIDPDTOWithoutCertificatesLeavesPropertyOut() {
	req := s.request()
	req.TrustedCertificates = nil
	dto, err := vcIssuerToIDPDTO(req)
	s.Require().NoError(err)
	s.Empty(idp.GetPropertyValue(dto.Properties, idp.PropTrustedCertificates))
	s.Error(idp.ValidateIDP(dto))
}

func (s *VCIssuerTestSuite) TestResponseNeverCarriesCertificates() {
	req := s.request()
	req.AttributeConfiguration = &providers.AttributeConfiguration{
		UserTypeResolution: &providers.UserTypeResolution{Default: "Person"}}
	dto, err := vcIssuerToIDPDTO(req)
	s.Require().NoError(err)
	dto.ID = testVCIssuerID

	resp, err := vcIssuerFromIDPDTO(*dto)
	s.Require().NoError(err)
	s.Equal("vc-issuer", resp.Type)
	s.Equal(testVCIssuerURL, resp.CredentialIssuer)
	s.Equal("email", resp.SubjectClaim)
	s.Equal([]vcIssuerTrustedCertificateResponse{{Name: "ca"}}, resp.TrustedCertificates)
	s.Equal(req.AttributeConfiguration, resp.AttributeConfiguration)

	body, err := json.Marshal(resp)
	s.Require().NoError(err)
	s.NotContains(string(body), "BEGIN CERTIFICATE")
	s.NotContains(string(body), `"certificate"`)
	s.Contains(string(body), `"trustedCertificates":[{"name":"ca"}]`)
}

func (s *VCIssuerTestSuite) TestFromIDPDTORejectsMalformedCertificates() {
	bad := mustProperty(s.T(), idp.PropTrustedCertificates, "oops", false)
	dto := providers.IDPDTO{Properties: []cmodels.Property{bad}}
	_, err := vcIssuerFromIDPDTO(dto)
	s.Error(err)
}

func (s *VCIssuerTestSuite) TestCreateRouteReturnsResponseWithoutCertificates() {
	handler, mockIDP, _ := newConnectionTestHandler(s.T())
	mockIDP.On("CreateIdentityProvider", mock.Anything, mock.MatchedBy(func(dto *providers.IDPDTO) bool {
		return dto.Type == providers.IDPTypeVCIssuer
	})).Return(func(_ context.Context, dto *providers.IDPDTO) (*providers.IDPDTO, *tidcommon.ServiceError) {
		dto.ID = testVCIssuerID
		return dto, nil
	})

	body, err := json.Marshal(s.request())
	s.Require().NoError(err)
	req := httptest.NewRequest(http.MethodPost, "/connections/vc-issuer", bytes.NewReader(body))
	rr := httptest.NewRecorder()
	createHandler(handler, vcIssuerToIDPDTO, vcIssuerFromIDPDTO)(rr, req)

	s.Equal(http.StatusCreated, rr.Code)
	s.NotContains(rr.Body.String(), "BEGIN CERTIFICATE")
	var resp vcIssuerConnectionResponse
	s.Require().NoError(json.Unmarshal(rr.Body.Bytes(), &resp))
	s.Equal(testVCIssuerID, resp.ID)
	s.Equal("vc-issuer", resp.Type)
}

func (s *VCIssuerTestSuite) TestVendorIsRegistered() {
	name, ok := idpVendorName(providers.IDPTypeVCIssuer)
	s.True(ok)
	s.Equal("vc-issuer", name)
	_, isIDP := idpBackedVendorByName("vc-issuer")
	s.True(isIDP)
	s.Equal(categoryCredentialIssuer, idpCategory(providers.IDPTypeVCIssuer))
	s.Equal(categoryIdentityProvider, idpCategory(providers.IDPTypeOIDC))
	category, ok := parseConnectionCategory("credential-issuer")
	s.True(ok)
	s.Equal(categoryCredentialIssuer, category)
}

func (s *VCIssuerTestSuite) TestDeclarativeRoundTripKeepsCertificates() {
	req := s.request()
	dto, err := vcIssuerToIDPDTO(req)
	s.Require().NoError(err)
	dto.ID = testVCIssuerID

	model, err := connectionModelFromIDPDTO(*dto)
	s.Require().NoError(err)
	s.Equal("vc-issuer", model.Type)
	s.Equal(testVCIssuerURL, model.CredentialIssuer)
	s.Equal("email", model.SubjectClaim)
	s.Equal(req.TrustedCertificates, model.TrustedCertificates)

	doc, err := yaml.Marshal(model)
	s.Require().NoError(err)
	s.Contains(string(doc), "credentialIssuer: "+testVCIssuerURL)
	s.Contains(string(doc), "subjectClaim: email")
	s.Contains(string(doc), "trustedCertificates:")
	s.Contains(string(doc), "BEGIN CERTIFICATE")

	var node yaml.Node
	s.Require().NoError(yaml.Unmarshal(doc, &node))
	resource, err := ParseConnectionFromNode(node.Content[0])
	s.Require().NoError(err)
	imported, ok := resource.(*providers.IDPDTO)
	s.Require().True(ok)
	s.Equal(providers.IDPTypeVCIssuer, imported.Type)
	s.Require().NoError(idp.ValidateIDP(imported))
	certs, err := idp.TrustedCertificates(imported)
	s.Require().NoError(err)
	s.Equal(req.TrustedCertificates, certs)

	view, err := viewIDPConnection(*imported)
	s.Require().NoError(err)
	s.IsType(vcIssuerConnectionResponse{}, view)
}

func (s *ServiceTestSuite) listCredentialIssuerFixtures() {
	s.mockIDP.On("GetIdentityProviderList", mock.Anything).Return([]idp.BasicIDPDTO{
		{ID: "g", Name: "Google", Type: providers.IDPTypeGoogle},
		{ID: "v", Name: "Wallet", Type: providers.IDPTypeVCIssuer},
	}, (*tidcommon.ServiceError)(nil))
}

func (s *ServiceTestSuite) TestIdentityProviderCategoryExcludesCredentialIssuers() {
	s.listCredentialIssuerFixtures()
	got, svcErr := s.svc.listInstances(context.Background(), categoryIdentityProvider, "",
		serverconst.DefaultPageSize, 0)
	s.Nil(svcErr)
	s.Require().Len(got.Connections, 1)
	s.Equal("g", got.Connections[0].ID)
}

func (s *ServiceTestSuite) TestCredentialIssuerCategoryListsOnlyThem() {
	s.listCredentialIssuerFixtures()
	got, svcErr := s.svc.listInstances(context.Background(), categoryCredentialIssuer, "",
		serverconst.DefaultPageSize, 0)
	s.Nil(svcErr)
	s.Require().Len(got.Connections, 1)
	s.Equal("v", got.Connections[0].ID)
	s.Equal("vc-issuer", got.Connections[0].Type)
	s.Equal([]connectionCategory{categoryCredentialIssuer}, got.Connections[0].Categories)
}

func (s *ServiceTestSuite) TestListByTypeUsesCredentialIssuerCategory() {
	s.listCredentialIssuerFixtures()
	got, svcErr := s.svc.listByType(context.Background(), providers.IDPTypeVCIssuer)
	s.Nil(svcErr)
	s.Require().Len(got, 1)
	s.Equal("v", got[0].ID)
}
