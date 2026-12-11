// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package connection

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	vcIssuerPath = "/connections/vc-issuer"

	vcIssuerInvalidPropertyCode      = "IDP-1006"
	vcIssuerInvalidIssuerCode        = "IDP-1020"
	vcIssuerInvalidSubjectClaimCode  = "IDP-1021"
	vcIssuerInvalidCertificatesCode  = "IDP-1022"
	vcIssuerInvalidCertificateCode   = "IDP-1023"
	vcIssuerDuplicateCertificateCode = "IDP-1024"
	vcIssuerExpiredCertificateCode   = "IDP-1025"
	vcIssuerDeclarativeImmutableCode = "IDP-1010"
	vcIssuerOURequiredCode           = "IDP-1016"
	vcIssuerInUseCode                = "IDP-1013"
	vcIssuerImmutableCode            = "IDP-1017"
	vcIssuerMissingCertificateCode   = "IDP-1018"
	vcIssuerDeclarativeID            = "decl-vc-issuer-1"
	vcIssuerDeclarativeIssuer        = "https://decl-issuer.example.com"
	vcIssuerDeclarativeCertName      = "decl-issuer-ca"
	vcIssuerDeclarativeSubjectClaim  = "national_id"
	vcIssuerUsagesBlockedBehavior    = "restrict"
)

// vcIssuerResponse mirrors the response of the /connections/vc-issuer API.
type vcIssuerResponse struct {
	ID                  string `json:"id"`
	Name                string `json:"name"`
	Description         string `json:"description"`
	OUID                string `json:"ouId"`
	Type                string `json:"type"`
	CredentialIssuer    string `json:"credentialIssuer"`
	SubjectClaim        string `json:"subjectClaim"`
	IsOwnedByOU         bool   `json:"isOwnedByOU"`
	TrustedCertificates []struct {
		Name        string `json:"name"`
		Certificate string `json:"certificate"`
	} `json:"trustedCertificates"`
}

func (r vcIssuerResponse) certificateNames() []string {
	names := []string{}
	for _, certificate := range r.TrustedCertificates {
		names = append(names, certificate.Name)
	}
	return names
}

// VCIssuerConnectionAPITestSuite covers the /connections/vc-issuer management API.
type VCIssuerConnectionAPITestSuite struct {
	suite.Suite
	ouID        string
	certA       string
	certB       string
	certExpired string
	createdIDs  []string
}

func TestVCIssuerConnectionAPITestSuite(t *testing.T) {
	suite.Run(t, new(VCIssuerConnectionAPITestSuite))
}

func (s *VCIssuerConnectionAPITestSuite) SetupSuite() {
	ouID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: "vc-issuer-conn-api-ou", Name: "Credential Issuer Connection API OU",
	})
	s.Require().NoError(err, "failed to create organization unit")
	s.ouID = ouID

	valid := time.Now().Add(24 * time.Hour)
	s.certA, err = testutils.NewSelfSignedCertificatePEM("Credential Issuer Root A", valid)
	s.Require().NoError(err)
	s.certB, err = testutils.NewSelfSignedCertificatePEM("Credential Issuer Root B", valid)
	s.Require().NoError(err)
	s.certExpired, err = testutils.NewSelfSignedCertificatePEM("Credential Issuer Expired Root", time.Now().Add(-time.Hour))
	s.Require().NoError(err)
}

func (s *VCIssuerConnectionAPITestSuite) TearDownSuite() {
	for i := len(s.createdIDs) - 1; i >= 0; i-- {
		res, err := doRequest(http.MethodDelete, vcIssuerPath+"/"+s.createdIDs[i], nil)
		if err != nil || (res.status != http.StatusNoContent && res.status != http.StatusNotFound) {
			s.T().Logf("failed to delete credential issuer connection %s: %d %v", s.createdIDs[i], res.status, err)
		}
	}
	if s.ouID != "" {
		if err := testutils.DeleteOrganizationUnit(s.ouID); err != nil {
			s.T().Logf("failed to delete organization unit: %v", err)
		}
	}
}

// request returns a valid create or update request with the given name.
func (s *VCIssuerConnectionAPITestSuite) request(name string) testutils.VCIssuerConnection {
	return testutils.VCIssuerConnection{
		Name:             name,
		Description:      "Credential issuer connection for " + name,
		OUID:             s.ouID,
		CredentialIssuer: "https://" + name + ".thunderid.local",
		TrustedCertificates: []testutils.TrustedCertificate{
			{Name: "root-a", Certificate: s.certA},
		},
		SubjectClaim: "national_id",
	}
}

// post sends a create request and tracks what it created for teardown, whatever the test expected.
func (s *VCIssuerConnectionAPITestSuite) post(body interface{}) httpResult {
	s.T().Helper()
	res, err := doRequest(http.MethodPost, vcIssuerPath, body)
	s.Require().NoError(err, "create request failed")
	if res.status == http.StatusCreated {
		var created vcIssuerResponse
		if res.decode(&created) == nil && created.ID != "" {
			s.createdIDs = append(s.createdIDs, created.ID)
		}
	}
	return res
}

// create creates a connection and requires a 201.
func (s *VCIssuerConnectionAPITestSuite) create(req testutils.VCIssuerConnection) vcIssuerResponse {
	s.T().Helper()
	res := s.post(req)
	s.Require().Equal(http.StatusCreated, res.status, "create should return 201: %s", string(res.body))
	var created vcIssuerResponse
	s.Require().NoError(res.decode(&created))
	s.Require().NotEmpty(created.ID)
	return created
}

func (s *VCIssuerConnectionAPITestSuite) put(id string, body interface{}) httpResult {
	s.T().Helper()
	res, err := doRequest(http.MethodPut, vcIssuerPath+"/"+id, body)
	s.Require().NoError(err, "update request failed")
	return res
}

func (s *VCIssuerConnectionAPITestSuite) get(id string) httpResult {
	s.T().Helper()
	res, err := doRequest(http.MethodGet, vcIssuerPath+"/"+id, nil)
	s.Require().NoError(err, "get request failed")
	return res
}

func (s *VCIssuerConnectionAPITestSuite) TestCreateGetUpdateDelete() {
	req := s.request("vc-issuer-crud")
	createRes := s.post(req)
	s.Require().Equal(http.StatusCreated, createRes.status, string(createRes.body))
	var created vcIssuerResponse
	s.Require().NoError(createRes.decode(&created))
	s.Require().NotEmpty(created.ID)

	s.Equal("vc-issuer-crud", created.Name)
	s.Equal(req.Description, created.Description)
	s.Equal(s.ouID, created.OUID)
	s.Equal("vc-issuer", created.Type)
	s.Equal(req.CredentialIssuer, created.CredentialIssuer)
	s.Equal("national_id", created.SubjectClaim)
	s.Equal([]string{"root-a"}, created.certificateNames())
	s.NotContains(string(createRes.body), "BEGIN CERTIFICATE", "certificates are write-only")

	getRes := s.get(created.ID)
	s.Require().Equal(http.StatusOK, getRes.status, string(getRes.body))
	var fetched vcIssuerResponse
	s.Require().NoError(getRes.decode(&fetched))
	s.True(fetched.IsOwnedByOU)
	created.IsOwnedByOU = true
	s.Equal(created, fetched)
	s.NotContains(string(getRes.body), "BEGIN CERTIFICATE", "certificates are write-only")
	s.NotContains(string(getRes.body), `"certificate"`)

	listRes, err := doRequest(http.MethodGet, vcIssuerPath, nil)
	s.Require().NoError(err)
	s.Require().Equal(http.StatusOK, listRes.status, string(listRes.body))
	var summaries []connectionInstance
	s.Require().NoError(listRes.decode(&summaries))
	s.True(containsID(summaries, created.ID), "the vendor list should include the connection")

	update := req
	update.Description = "Updated description"
	update.SubjectClaim = "person.id"
	update.TrustedCertificates = []testutils.TrustedCertificate{
		{Name: "root-a"}, {Name: "root-b", Certificate: s.certB},
	}
	updateRes := s.put(created.ID, update)
	s.Require().Equal(http.StatusOK, updateRes.status, string(updateRes.body))
	var updated vcIssuerResponse
	s.Require().NoError(updateRes.decode(&updated))
	s.Equal("Updated description", updated.Description)
	s.Equal("person.id", updated.SubjectClaim)
	s.Equal([]string{"root-a", "root-b"}, updated.certificateNames())
	s.NotContains(string(updateRes.body), "BEGIN CERTIFICATE")

	deleteRes, err := doRequest(http.MethodDelete, vcIssuerPath+"/"+created.ID, nil)
	s.Require().NoError(err)
	s.Equal(http.StatusNoContent, deleteRes.status, string(deleteRes.body))
	s.Equal(http.StatusNotFound, s.get(created.ID).status)
}

// An update that names a trusted certificate without its PEM keeps the stored certificate of that name, drops the
// ones it leaves out, and fails when no certificate of that name is stored.
func (s *VCIssuerConnectionAPITestSuite) TestCertificatesCarryOverByName() {
	req := s.request("vc-issuer-carry-over")
	req.TrustedCertificates = []testutils.TrustedCertificate{
		{Name: "root-a", Certificate: s.certA}, {Name: "root-b", Certificate: s.certB},
	}
	created := s.create(req)

	req.TrustedCertificates = []testutils.TrustedCertificate{{Name: "root-a"}}
	res := s.put(created.ID, req)
	s.Require().Equal(http.StatusOK, res.status, string(res.body))
	var updated vcIssuerResponse
	s.Require().NoError(res.decode(&updated))
	s.Equal([]string{"root-a"}, updated.certificateNames())

	// root-b was dropped, so naming it without a certificate has nothing to keep.
	req.TrustedCertificates = []testutils.TrustedCertificate{{Name: "root-a"}, {Name: "root-b"}}
	res = s.put(created.ID, req)
	s.Equal(http.StatusBadRequest, res.status, string(res.body))
	s.Equal(vcIssuerMissingCertificateCode, res.errorCode())

	fetched := s.get(created.ID)
	s.Require().NoError(fetched.decode(&updated))
	s.Equal([]string{"root-a"}, updated.certificateNames(), "a refused update must leave the connection unchanged")
}

func (s *VCIssuerConnectionAPITestSuite) TestCredentialIssuerIsImmutable() {
	req := s.request("vc-issuer-immutable")
	created := s.create(req)

	req.CredentialIssuer = "https://another-issuer.thunderid.local"
	req.TrustedCertificates = []testutils.TrustedCertificate{{Name: "root-a"}}
	res := s.put(created.ID, req)
	s.Equal(http.StatusBadRequest, res.status, string(res.body))
	s.Equal(vcIssuerImmutableCode, res.errorCode())

	var fetched vcIssuerResponse
	s.Require().NoError(s.get(created.ID).decode(&fetched))
	s.Equal(created.CredentialIssuer, fetched.CredentialIssuer)
}

func (s *VCIssuerConnectionAPITestSuite) TestValidationErrors() {
	certificates := func(n int) []testutils.TrustedCertificate {
		result := make([]testutils.TrustedCertificate, 0, n)
		for i := 0; i < n; i++ {
			pem, err := testutils.NewSelfSignedCertificatePEM(fmt.Sprintf("Bulk Root %d", i),
				time.Now().Add(24*time.Hour))
			s.Require().NoError(err)
			result = append(result, testutils.TrustedCertificate{Name: fmt.Sprintf("root-%d", i), Certificate: pem})
		}
		return result
	}
	cases := []struct {
		name   string
		mutate func(*testutils.VCIssuerConnection)
		code   string
	}{
		{"http issuer", func(r *testutils.VCIssuerConnection) { r.CredentialIssuer = "http://issuer.example.com" },
			vcIssuerInvalidIssuerCode},
		{"issuer without a scheme", func(r *testutils.VCIssuerConnection) { r.CredentialIssuer = "issuer.example.com" },
			vcIssuerInvalidIssuerCode},
		{"uppercase issuer host", func(r *testutils.VCIssuerConnection) {
			r.CredentialIssuer = "https://Issuer.example.com"
		}, vcIssuerInvalidIssuerCode},
		{"missing issuer", func(r *testutils.VCIssuerConnection) { r.CredentialIssuer = "" },
			vcIssuerInvalidPropertyCode},
		{"colon in the subject claim", func(r *testutils.VCIssuerConnection) { r.SubjectClaim = "national:id" },
			vcIssuerInvalidSubjectClaimCode},
		{"missing subject claim", func(r *testutils.VCIssuerConnection) { r.SubjectClaim = "" },
			vcIssuerInvalidPropertyCode},
		{"no certificates", func(r *testutils.VCIssuerConnection) { r.TrustedCertificates = nil },
			vcIssuerInvalidPropertyCode},
		{"certificate that is not PEM", func(r *testutils.VCIssuerConnection) {
			r.TrustedCertificates = []testutils.TrustedCertificate{{Name: "root-a", Certificate: "not a pem"}}
		}, vcIssuerInvalidCertificateCode},
		{"certificate without a PEM on create", func(r *testutils.VCIssuerConnection) {
			r.TrustedCertificates = []testutils.TrustedCertificate{{Name: "root-a"}}
		}, vcIssuerInvalidCertificateCode},
		{"expired certificate", func(r *testutils.VCIssuerConnection) {
			r.TrustedCertificates = []testutils.TrustedCertificate{{Name: "old", Certificate: s.certExpired}}
		}, vcIssuerExpiredCertificateCode},
		{"certificate without a name", func(r *testutils.VCIssuerConnection) {
			r.TrustedCertificates = []testutils.TrustedCertificate{{Name: " ", Certificate: s.certA}}
		}, vcIssuerInvalidCertificatesCode},
		{"repeated certificate name", func(r *testutils.VCIssuerConnection) {
			r.TrustedCertificates = []testutils.TrustedCertificate{
				{Name: "root", Certificate: s.certA}, {Name: "root", Certificate: s.certB},
			}
		}, vcIssuerDuplicateCertificateCode},
		{"repeated certificate", func(r *testutils.VCIssuerConnection) {
			r.TrustedCertificates = []testutils.TrustedCertificate{
				{Name: "root-a", Certificate: s.certA}, {Name: "root-b", Certificate: s.certA},
			}
		}, vcIssuerDuplicateCertificateCode},
		{"more than ten certificates", func(r *testutils.VCIssuerConnection) { r.TrustedCertificates = certificates(11) },
			vcIssuerInvalidCertificatesCode},
	}
	for i, tc := range cases {
		s.Run(tc.name, func() {
			req := s.request(fmt.Sprintf("vc-issuer-invalid-%d", i))
			tc.mutate(&req)
			res := s.post(req)
			s.Equal(http.StatusBadRequest, res.status, string(res.body))
			s.Equal(tc.code, res.errorCode())
		})
	}

	s.Run("ten certificates are accepted", func() {
		req := s.request("vc-issuer-ten-certificates")
		req.TrustedCertificates = certificates(10)
		s.create(req)
	})

	s.Run("no organization unit", func() {
		req := s.request("vc-issuer-no-ou")
		req.OUID = ""
		res := s.post(req)
		s.Equal(http.StatusBadRequest, res.status, string(res.body))
		s.Equal(vcIssuerOURequiredCode, res.errorCode())
	})
}

func (s *VCIssuerConnectionAPITestSuite) TestDuplicateName() {
	req := s.request("vc-issuer-duplicate")
	s.create(req)

	res := s.post(req)
	s.Equal(http.StatusConflict, res.status, string(res.body))
}

func (s *VCIssuerConnectionAPITestSuite) TestUnknownConnection() {
	const unknown = "00000000-0000-0000-0000-000000000000"
	s.Equal(http.StatusNotFound, s.get(unknown).status)
	s.Equal(http.StatusNotFound, s.put(unknown, s.request("vc-issuer-unknown")).status)
	res, err := doRequest(http.MethodDelete, vcIssuerPath+"/"+unknown, nil)
	s.Require().NoError(err)
	s.Equal(http.StatusNotFound, res.status)
}

// A credential issuer is in the credential-issuer category only, never an identity provider.
func (s *VCIssuerConnectionAPITestSuite) TestCategoryFiltering() {
	created := s.create(s.request("vc-issuer-category"))

	res, err := doRequest(http.MethodGet, "/connections?category=credential-issuer&limit=100", nil)
	s.Require().NoError(err)
	s.Require().Equal(http.StatusOK, res.status, string(res.body))
	var issuers connectionListResponse
	s.Require().NoError(res.decode(&issuers))
	s.True(containsID(issuers.Connections, created.ID), "category=credential-issuer should list the connection")
	for _, instance := range issuers.Connections {
		s.Equal("vc-issuer", instance.Type, "category=credential-issuer should list only credential issuers")
		s.Equal([]string{"credential-issuer"}, instance.Categories)
	}

	res, err = doRequest(http.MethodGet, "/connections?category=identity-provider&limit=100", nil)
	s.Require().NoError(err)
	s.Require().Equal(http.StatusOK, res.status, string(res.body))
	var providers connectionListResponse
	s.Require().NoError(res.decode(&providers))
	s.False(containsID(providers.Connections, created.ID), "category=identity-provider must exclude the connection")
	for _, instance := range providers.Connections {
		s.NotEqual("vc-issuer", instance.Type)
	}

	res, err = doRequest(http.MethodGet, "/connections?limit=100", nil)
	s.Require().NoError(err)
	var all connectionListResponse
	s.Require().NoError(res.decode(&all))
	s.True(containsID(all.Connections, created.ID), "the unfiltered list should include the connection")
}

// A connection a presentation definition trusts cannot be deleted, and its usages name the definition.
func (s *VCIssuerConnectionAPITestSuite) TestDeleteRefusedWhileADefinitionReferencesIt() {
	created := s.create(s.request("vc-issuer-in-use"))
	definitionID, err := testutils.CreatePresentationDefinition(testutils.PresentationDefinition{
		Handle:         "vc_issuer_in_use_definition",
		OUID:           s.ouID,
		Name:           "Credential Issuer In Use",
		VCT:            "https://credentials.thunderid.local/InUse",
		TrustedIssuers: []string{created.ID},
	})
	s.Require().NoError(err)
	deleteDefinition := func() {
		if definitionID == "" {
			return
		}
		s.Require().NoError(testutils.DeletePresentationDefinition(definitionID))
		definitionID = ""
	}
	defer deleteDefinition()

	res, err := doRequest(http.MethodGet, vcIssuerPath+"/"+created.ID+"/usages", nil)
	s.Require().NoError(err)
	s.Require().Equal(http.StatusOK, res.status, string(res.body))
	var usages httpConnUsages
	s.Require().NoError(res.decode(&usages))
	s.Require().NotNil(usages.TotalResults)
	s.Equal(1, *usages.TotalResults)
	s.Require().Len(usages.Usages, 1)
	s.Equal(definitionID, usages.Usages[0].ID)
	s.Equal(vcIssuerUsagesBlockedBehavior, usages.Usages[0].BehaviorOnDelete)

	res, err = doRequest(http.MethodDelete, vcIssuerPath+"/"+created.ID, nil)
	s.Require().NoError(err)
	s.Equal(http.StatusConflict, res.status, string(res.body))
	s.Equal(vcIssuerInUseCode, res.errorCode())
	s.Equal(http.StatusOK, s.get(created.ID).status, "a refused delete must leave the connection in place")

	deleteDefinition()
	res, err = doRequest(http.MethodDelete, vcIssuerPath+"/"+created.ID, nil)
	s.Require().NoError(err)
	s.Equal(http.StatusNoContent, res.status, string(res.body))
}

func (s *VCIssuerConnectionAPITestSuite) TestUnusedConnectionHasNoUsages() {
	created := s.create(s.request("vc-issuer-unused"))
	res, err := doRequest(http.MethodGet, vcIssuerPath+"/"+created.ID+"/usages", nil)
	s.Require().NoError(err)
	s.Require().Equal(http.StatusOK, res.status, string(res.body))
	var usages httpConnUsages
	s.Require().NoError(res.decode(&usages))
	s.Require().NotNil(usages.TotalResults)
	s.Zero(*usages.TotalResults)
}

// A declarative connection reads without its certificates, is listed as a credential issuer, and cannot be
// changed through the API.
func (s *VCIssuerConnectionAPITestSuite) TestDeclarativeConnection() {
	res := s.get(vcIssuerDeclarativeID)
	s.Require().Equal(http.StatusOK, res.status, string(res.body))
	var declared vcIssuerResponse
	s.Require().NoError(res.decode(&declared))
	s.Equal(vcIssuerDeclarativeIssuer, declared.CredentialIssuer)
	s.Equal(vcIssuerDeclarativeSubjectClaim, declared.SubjectClaim)
	s.Equal([]string{vcIssuerDeclarativeCertName}, declared.certificateNames())
	s.False(strings.Contains(string(res.body), "BEGIN CERTIFICATE"))

	list, err := doRequest(http.MethodGet, "/connections?category=credential-issuer&limit=100", nil)
	s.Require().NoError(err)
	var issuers connectionListResponse
	s.Require().NoError(list.decode(&issuers))
	s.True(containsID(issuers.Connections, vcIssuerDeclarativeID))

	req := s.request("vc-issuer-declarative-update")
	req.OUID = ""
	req.CredentialIssuer = vcIssuerDeclarativeIssuer
	req.TrustedCertificates = []testutils.TrustedCertificate{{Name: vcIssuerDeclarativeCertName}}
	res = s.put(vcIssuerDeclarativeID, req)
	s.Equal(http.StatusBadRequest, res.status, string(res.body))
	s.Equal(vcIssuerDeclarativeImmutableCode, res.errorCode())

	// The declarative presentation definition trusts the connection, which refuses its delete as well.
	res, err = doRequest(http.MethodDelete, vcIssuerPath+"/"+vcIssuerDeclarativeID, nil)
	s.Require().NoError(err)
	s.NotEqual(http.StatusNoContent, res.status, string(res.body))
	s.Equal(http.StatusOK, s.get(vcIssuerDeclarativeID).status)
}
