// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	definitionAPIBasePath = "/openid4vp/presentation-definitions"

	// Handles are prefixed to keep this suite's fixtures distinct from the
	// verification suite's, which shares the same package and database.
	crudDefinitionHandle    = "pd_crud_primary"
	crudDefinitionAltHandle = "pd_crud_secondary"
	crudDefinitionVCT       = "https://credentials.thunderid.local/CrudTestPresentation"

	// Error codes returned by the presentation definition management API.
	codeDefinitionInvalidRequest    = "VP-2001"
	codeDefinitionNotFound          = "VP-2002"
	codeDefinitionAlreadyExists     = "VP-2003"
	codeDefinitionUnsupportedFormat = "VP-2004"
	codeDefinitionImmutable         = "VP-2005"
	codeDefinitionInvalidOU         = "VP-2007"
	codeDefinitionEmptyClaimName    = "VP-2008"
	codeDefinitionDuplicateClaim    = "VP-2009"

	codeDefinitionDuplicateTrustedIssuer  = "VP-2012"
	codeDefinitionTooManyTrustedIssuers   = "VP-2015"
	codeDefinitionNoTrustedIssuers        = "VP-2016"
	codeDefinitionInvalidTrustedIssuer    = "VP-2027"
	codeDefinitionTrustedIssuerNotVisible = "VP-2024"
	codeDefinitionMixedSubjectClaims      = "VP-2025"
	codeDefinitionDuplicateIssuer         = "VP-2026"

	// Declarative (file-backed) definitions seeded from
	// resources/declarative_resources/presentation_definitions. They are
	// immutable: the management API must reject updates and deletes.
	declDefinitionID     = "decl-presentation-def-1"
	declDefinitionHandle = "decl_presentation_def_1"
	declDefinitionOUID   = "decl-ou-1"
	declDefinitionVCT    = "https://credentials.thunderid.local/DeclarativeTestCredential"
	declIssuerID         = "decl-vc-issuer-1"
)

var crudDefinitionOU = testutils.OrganizationUnit{
	Handle:      "openid4vp-definition-crud-ou",
	Name:        "OpenID4VP Definition CRUD OU",
	Description: "Organization unit for presentation definition CRUD testing",
	Parent:      nil,
}

// PresentationDefinitionAPITestSuite exercises the presentation definition
// management API (CRUD, validation, and error mapping) against the live server.
type PresentationDefinitionAPITestSuite struct {
	suite.Suite
	ouID      string
	otherOUID string
	createdID []string
	issuerIDs []string
	// httpConnectionID is a connection that is not a credential issuer.
	httpConnectionID string
	// issuerA and issuerB are credential issuer connections of the suite's OU that identify the holder by
	// given_name, and issuerFamily one that identifies the holder by family_name. issuerElsewhere belongs to
	// another OU. issuerSameAsA names the credential issuer of issuerA.
	issuerA         string
	issuerB         string
	issuerFamily    string
	issuerElsewhere string
	issuerSameAsA   string
	certA           string
	certB           string
}

// TestPresentationDefinitionAPITestSuite is the single entrypoint that runs every Test* method.
func TestPresentationDefinitionAPITestSuite(t *testing.T) {
	suite.Run(t, new(PresentationDefinitionAPITestSuite))
}

func (ts *PresentationDefinitionAPITestSuite) SetupSuite() {
	ouID, err := testutils.CreateOrganizationUnit(crudDefinitionOU)
	ts.Require().NoError(err, "create test OU")
	ts.ouID = ouID

	ts.otherOUID, err = testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: "openid4vp-definition-crud-other-ou", Name: "OpenID4VP Definition CRUD Other OU",
	})
	ts.Require().NoError(err, "create other OU")

	validUntil := time.Now().Add(24 * time.Hour)
	ts.certA, err = testutils.NewSelfSignedCertificatePEM("Integration Root A", validUntil)
	ts.Require().NoError(err)
	ts.certB, err = testutils.NewSelfSignedCertificatePEM("Integration Root B", validUntil)
	ts.Require().NoError(err)

	ts.issuerA = ts.createIssuer("pd-crud-issuer-a", ts.ouID, "given_name", ts.certA)
	ts.issuerB = ts.createIssuer("pd-crud-issuer-b", ts.ouID, "given_name", ts.certB)
	ts.issuerFamily = ts.createIssuer("pd-crud-issuer-family", ts.ouID, "family_name", ts.certB)
	ts.issuerElsewhere = ts.createIssuer("pd-crud-issuer-elsewhere", ts.otherOUID, "given_name", ts.certA)
	ts.issuerSameAsA = ts.createIssuerFor("pd-crud-issuer-same-as-a", "https://pd-crud-issuer-a.thunderid.local",
		ts.ouID, "given_name", ts.certB)
}

// createIssuer creates a credential issuer connection named after its credential issuer and registers it for
// cleanup.
func (ts *PresentationDefinitionAPITestSuite) createIssuer(name, ouID, subjectClaim, certificate string) string {
	return ts.createIssuerFor(name, "https://"+name+".thunderid.local", ouID, subjectClaim, certificate)
}

// createIssuerFor creates a credential issuer connection for credentialIssuer and registers it for cleanup.
func (ts *PresentationDefinitionAPITestSuite) createIssuerFor(
	name, credentialIssuer, ouID, subjectClaim, certificate string,
) string {
	id, err := testutils.CreateVCIssuerConnection(testutils.VCIssuerConnection{
		Name:                name,
		OUID:                ouID,
		CredentialIssuer:    credentialIssuer,
		TrustedCertificates: []testutils.TrustedCertificate{{Name: "root", Certificate: certificate}},
		SubjectClaim:        subjectClaim,
	})
	ts.Require().NoError(err, "create credential issuer connection %s", name)
	ts.issuerIDs = append(ts.issuerIDs, id)
	return id
}

func (ts *PresentationDefinitionAPITestSuite) TearDownSuite() {
	for _, id := range ts.createdID {
		if err := testutils.DeletePresentationDefinition(id); err != nil {
			ts.T().Logf("Failed to delete presentation definition %s: %v", id, err)
		}
	}
	if ts.httpConnectionID != "" {
		if err := testutils.DeleteHTTPConnection(ts.httpConnectionID); err != nil {
			ts.T().Logf("Failed to delete HTTP connection: %v", err)
		}
	}
	for _, id := range ts.issuerIDs {
		if err := testutils.DeleteVCIssuerConnection(id); err != nil {
			ts.T().Logf("Failed to delete credential issuer connection %s: %v", id, err)
		}
	}
	for _, id := range []string{ts.ouID, ts.otherOUID} {
		if id == "" {
			continue
		}
		if err := testutils.DeleteOrganizationUnit(id); err != nil {
			ts.T().Logf("Failed to delete test organization unit: %v", err)
		}
	}
}

// definitionRequest issues a request against the definition API and returns the
// raw status and body so tests can assert on error codes.
func (ts *PresentationDefinitionAPITestSuite) definitionRequest(
	method, path string, body any,
) *testutils.VCHTTPResult {
	var reader io.Reader
	if body != nil {
		switch b := body.(type) {
		case string:
			reader = bytes.NewBufferString(b)
		default:
			raw, err := json.Marshal(b)
			ts.Require().NoError(err)
			reader = bytes.NewBuffer(raw)
		}
	}

	req, err := http.NewRequest(method, testutils.TestServerURL+path, reader)
	ts.Require().NoError(err)
	req.Header.Set("Content-Type", "application/json")

	resp, err := testutils.GetHTTPClient().Do(req)
	ts.Require().NoError(err)
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	ts.Require().NoError(err)
	return &testutils.VCHTTPResult{StatusCode: resp.StatusCode, Body: raw}
}

// createDefinition posts a definition and registers the created id for cleanup.
func (ts *PresentationDefinitionAPITestSuite) createDefinition(
	def testutils.PresentationDefinition,
) (*testutils.VCHTTPResult, map[string]any) {
	res := ts.definitionRequest(http.MethodPost, definitionAPIBasePath, def)
	if res.StatusCode != http.StatusCreated {
		return res, nil
	}
	parsed := ts.decode(res.Body)
	if id, ok := parsed["id"].(string); ok && id != "" {
		ts.createdID = append(ts.createdID, id)
	}
	return res, parsed
}

// decode parses a JSON object response body.
func (ts *PresentationDefinitionAPITestSuite) decode(body []byte) map[string]any {
	var parsed map[string]any
	ts.Require().NoErrorf(json.Unmarshal(body, &parsed), "decode body: %s", string(body))
	return parsed
}

// errorCodeOf extracts the "code" field from an API error body.
func (ts *PresentationDefinitionAPITestSuite) errorCodeOf(body []byte) string {
	var parsed map[string]any
	if err := json.Unmarshal(body, &parsed); err != nil {
		return ""
	}
	code, _ := parsed["code"].(string)
	return code
}

// baseDefinition returns a valid definition body owned by the suite's OU.
func (ts *PresentationDefinitionAPITestSuite) baseDefinition(handle string) testutils.PresentationDefinition {
	return testutils.PresentationDefinition{
		Handle:          handle,
		OUID:            ts.ouID,
		Name:            "CRUD Test Presentation",
		Description:     "Presentation definition for CRUD testing",
		VCT:             crudDefinitionVCT,
		Format:          "dc+sd-jwt",
		RequestedClaims: []string{"given_name", "family_name", "email"},
		MandatoryClaims: []string{"given_name"},
		OptionalClaims:  []string{"email"},
		ClaimValues:     map[string][]string{"country": {"LK", "US"}},
		TrustedIssuers:  []string{ts.issuerA},
	}
}

// TestCreateAndGet verifies a created definition round-trips through the
// single-resource read with every field intact.
func (ts *PresentationDefinitionAPITestSuite) TestCreateAndGet() {
	res, created := ts.createDefinition(ts.baseDefinition(crudDefinitionHandle))
	ts.Require().Equalf(http.StatusCreated, res.StatusCode, "create: %s", string(res.Body))
	ts.NotContains(string(res.Body), "BEGIN CERTIFICATE")

	id, _ := created["id"].(string)
	ts.Require().NotEmpty(id, "created id missing")

	getRes := ts.definitionRequest(http.MethodGet, definitionAPIBasePath+"/"+id, nil)
	ts.Require().Equalf(http.StatusOK, getRes.StatusCode, "get: %s", string(getRes.Body))

	fetched := ts.decode(getRes.Body)
	ts.Equal(id, fetched["id"])
	ts.Equal(crudDefinitionHandle, fetched["handle"])
	ts.Equal(crudDefinitionVCT, fetched["vct"])
	ts.Equal("dc+sd-jwt", fetched["format"])
	ts.Equal(ts.ouID, fetched["ouId"])
	ts.Equal("CRUD Test Presentation", fetched["name"])
	// The owning OU handle is resolved for display on read.
	ts.Equal(crudDefinitionOU.Handle, fetched["ouHandle"])
	// Issuer trust is always enforced, so the read does not report it.
	ts.NotContains(fetched, "enforceTrustedIssuer")

	requested, ok := fetched["requestedClaims"].([]any)
	ts.Require().Truef(ok, "requestedClaims missing: %s", string(getRes.Body))
	ts.Len(requested, 3)

	mandatory, ok := fetched["mandatoryClaims"].([]any)
	ts.Require().Truef(ok, "mandatoryClaims missing: %s", string(getRes.Body))
	ts.Equal([]any{"given_name"}, mandatory)

	ts.Equal([]any{ts.issuerA}, fetched["trustedIssuers"])
	ts.NotContains(string(getRes.Body), "BEGIN CERTIFICATE")
	ts.NotContains(fetched, "trustedAuthorities")
	ts.NotContains(fetched, "subjectClaim")
	// given_name is the issuer's subject claim and a mandatory claim, so the definition can sign users in.
	ts.Equal(true, fetched["canSignIn"])

	claimValues, ok := fetched["claimValues"].(map[string]any)
	ts.Require().Truef(ok, "claimValues missing: %s", string(getRes.Body))
	ts.Equal([]any{"LK", "US"}, claimValues["country"])
}

// TestDeclarativeExplicitOUIDLoads verifies startup accepts a declarative
// definition whose owning organization unit is specified directly by ID.
func (ts *PresentationDefinitionAPITestSuite) TestDeclarativeExplicitOUIDLoads() {
	resourcesPath := filepath.Join(ts.T().TempDir(), "resources.yaml")
	resources := `resource_type: organization_unit
id: declarative-ou-id-test
handle: declarative-ou-id-test
name: Declarative Explicit OU ID Test
---
` + testutils.DeclarativeVCIssuerYAML("declarative-ou-id-issuer", "declarative-ou-id-test") + `---
resource_type: presentation_definition
id: declarative-presentation-ou-id-test
handle: declarative_presentation_ou_id_test
ouId: declarative-ou-id-test
vct: https://credentials.thunderid.local/DeclarativeExplicitOUIDPresentation
format: dc+sd-jwt
requestedClaims:
  - given_name
trustedIssuers:
  - declarative-ou-id-issuer
`
	ts.Require().NoError(os.WriteFile(resourcesPath, []byte(resources), 0o600))
	defer func() {
		ts.Assert().NoError(testutils.RestartServer())
		ts.Assert().NoError(testutils.ObtainAdminAccessToken())
	}()

	ts.Require().NoError(testutils.RestartServerWithResourcesFile(resourcesPath))
	ts.Require().NoError(testutils.ObtainAdminAccessToken())

	res := ts.definitionRequest(http.MethodGet,
		definitionAPIBasePath+"/declarative-presentation-ou-id-test", nil)
	ts.Require().Equalf(http.StatusOK, res.StatusCode, "get declarative definition: %s", string(res.Body))
	fetched := ts.decode(res.Body)
	ts.Equal("declarative-ou-id-test", fetched["ouId"])
	ts.Equal("declarative-ou-id-test", fetched["ouHandle"])
}

func (ts *PresentationDefinitionAPITestSuite) TestDeclarativeInvalidOUHandleFailsStartup() {
	resourcesPath := filepath.Join(ts.T().TempDir(), "resources.yaml")
	resources := `resource_type: presentation_definition
id: declarative-presentation-invalid-ou
handle: declarative_presentation_invalid_ou
ouHandle: missing/declarative/ou
vct: https://credentials.thunderid.local/DeclarativeInvalidOU
trustedIssuers:
  - declarative-invalid-ou-issuer
`
	ts.Require().NoError(os.WriteFile(resourcesPath, []byte(resources), 0o600))
	defer func() {
		ts.Assert().NoError(testutils.RestartServer())
		ts.Assert().NoError(testutils.ObtainAdminAccessToken())
	}()

	ts.Require().NoError(testutils.StartServerExpectingExit(30*time.Second, "-resources="+resourcesPath),
		"the server must refuse the invalid resources file and exit")

	// The issuer is undeclared too, so the log shows that the organization unit is what was refused.
	serverLog, err := testutils.ReadServerLog()
	ts.Require().NoError(err)
	ts.Contains(serverLog, "organization unit with handle")
}

// TestStoreModesLoadDeclarativeDefinitions verifies each supported startup
// mode initializes the definition store and that declarative resources remain
// available when the file-backed store is selected.
func (ts *PresentationDefinitionAPITestSuite) TestStoreModesLoadDeclarativeDefinitions() {
	restore := func() {
		ts.Assert().NoError(testutils.PatchDeploymentConfig(map[string]interface{}{
			"openid4vp": map[string]interface{}{"store": "composite"},
		}))
		ts.Assert().NoError(testutils.RestartServer())
		ts.Assert().NoError(testutils.ObtainAdminAccessToken())
	}
	defer restore()

	ts.Require().NoError(testutils.PatchDeploymentConfig(map[string]interface{}{
		"openid4vp": map[string]interface{}{"store": "declarative"},
	}))
	ts.Require().NoError(testutils.RestartServer())
	ts.Require().NoError(testutils.ObtainAdminAccessToken())

	declarativeDefinition := ts.definitionRequest(http.MethodGet, definitionAPIBasePath+"/"+declDefinitionID, nil)
	ts.Require().Equalf(http.StatusOK, declarativeDefinition.StatusCode, "get declarative definition: %s", string(declarativeDefinition.Body))

	ts.Require().NoError(testutils.PatchDeploymentConfig(map[string]interface{}{
		"openid4vp": map[string]interface{}{"store": "mutable"},
	}))
	ts.Require().NoError(testutils.RestartServer())
	ts.Require().NoError(testutils.ObtainAdminAccessToken())

	mutableDefinition := ts.definitionRequest(http.MethodGet, definitionAPIBasePath+"/"+declDefinitionID, nil)
	ts.Equalf(http.StatusNotFound, mutableDefinition.StatusCode, "get declarative definition: %s", string(mutableDefinition.Body))
}

// TestList verifies the list endpoint returns the summary projection including
// the created definition.
func (ts *PresentationDefinitionAPITestSuite) TestList() {
	res, created := ts.createDefinition(ts.baseDefinition("pd_crud_listed"))
	ts.Require().Equalf(http.StatusCreated, res.StatusCode, "create: %s", string(res.Body))
	id, _ := created["id"].(string)

	listRes := ts.definitionRequest(http.MethodGet, definitionAPIBasePath, nil)
	ts.Require().Equalf(http.StatusOK, listRes.StatusCode, "list: %s", string(listRes.Body))

	var summaries []map[string]any
	ts.Require().NoErrorf(json.Unmarshal(listRes.Body, &summaries), "decode list: %s", string(listRes.Body))
	ts.Require().NotEmpty(summaries, "list returned no definitions")

	var found map[string]any
	for _, s := range summaries {
		if s["id"] == id {
			found = s
			break
		}
	}
	ts.Require().NotNilf(found, "created definition missing from list: %s", string(listRes.Body))
	ts.Equal("pd_crud_listed", found["handle"])
	ts.Equal(crudDefinitionVCT, found["vct"])
	ts.Equal("dc+sd-jwt", found["format"])
	// The list projection is a summary: per-claim detail is not included.
	ts.NotContains(found, "requestedClaims")
	ts.NotContains(found, "trustedIssuers")
}

// TestUpdate verifies an update persists and is reflected on a subsequent read.
func (ts *PresentationDefinitionAPITestSuite) TestUpdate() {
	res, created := ts.createDefinition(ts.baseDefinition("pd_crud_updatable"))
	ts.Require().Equalf(http.StatusCreated, res.StatusCode, "create: %s", string(res.Body))
	id, _ := created["id"].(string)

	updated := ts.baseDefinition("pd_crud_updated_handle")
	updated.Name = "Renamed Presentation"
	updated.RequestedClaims = []string{"email"}
	updated.MandatoryClaims = []string{"email"}
	updated.OptionalClaims = nil
	updated.TrustedIssuers = []string{ts.issuerA, ts.issuerB}

	updateRes := ts.definitionRequest(http.MethodPut, definitionAPIBasePath+"/"+id, updated)
	ts.Require().Equalf(http.StatusOK, updateRes.StatusCode, "update: %s", string(updateRes.Body))

	body := ts.decode(updateRes.Body)
	ts.Equal("pd_crud_updated_handle", body["handle"])
	ts.Equal("Renamed Presentation", body["name"])

	getRes := ts.definitionRequest(http.MethodGet, definitionAPIBasePath+"/"+id, nil)
	ts.Require().Equal(http.StatusOK, getRes.StatusCode)
	fetched := ts.decode(getRes.Body)
	ts.Equal("pd_crud_updated_handle", fetched["handle"])
	ts.Equal("Renamed Presentation", fetched["name"])

	requested, ok := fetched["requestedClaims"].([]any)
	ts.Require().True(ok, "requestedClaims missing after update")
	ts.Equal([]any{"email"}, requested)

	// Clearing optionalClaims must drop the field, not retain the previous value.
	ts.NotContains(fetched, "optionalClaims", "optionalClaims must be cleared by the update")

	ts.Equal([]any{ts.issuerA, ts.issuerB}, fetched["trustedIssuers"])
}

// TestUpdate_TrustedIssuers verifies the trusted issuers of a definition are replaced by an update, and that
// removing every one is rejected.
func (ts *PresentationDefinitionAPITestSuite) TestUpdate_TrustedIssuers() {
	def := ts.baseDefinition("pd_crud_trusted_issuers")
	def.TrustedIssuers = []string{ts.issuerA, ts.issuerB}
	res, created := ts.createDefinition(def)
	ts.Require().Equalf(http.StatusCreated, res.StatusCode, "create: %s", string(res.Body))
	path := definitionAPIBasePath + "/" + created["id"].(string)

	def.TrustedIssuers = []string{ts.issuerB}
	updateRes := ts.definitionRequest(http.MethodPut, path, def)
	ts.Require().Equalf(http.StatusOK, updateRes.StatusCode, "update: %s", string(updateRes.Body))
	ts.Equal([]any{ts.issuerB}, ts.decode(updateRes.Body)["trustedIssuers"])

	getRes := ts.definitionRequest(http.MethodGet, path, nil)
	ts.Require().Equal(http.StatusOK, getRes.StatusCode)
	ts.Equal([]any{ts.issuerB}, ts.decode(getRes.Body)["trustedIssuers"])

	def.TrustedIssuers = nil
	rejected := ts.definitionRequest(http.MethodPut, path, def)
	ts.Equalf(http.StatusBadRequest, rejected.StatusCode, "body: %s", string(rejected.Body))
	ts.Equal(codeDefinitionNoTrustedIssuers, ts.errorCodeOf(rejected.Body))

	def.TrustedIssuers = []string{ts.issuerElsewhere}
	rejected = ts.definitionRequest(http.MethodPut, path, def)
	ts.Equalf(http.StatusBadRequest, rejected.StatusCode, "body: %s", string(rejected.Body))
	ts.Equal(codeDefinitionTrustedIssuerNotVisible, ts.errorCodeOf(rejected.Body))
}

// TestUpdateCanChangeOUID verifies updates continue to validate and persist a
// new organization-unit ID, while the response exposes its resolved handle.
func (ts *PresentationDefinitionAPITestSuite) TestUpdateCanChangeOUID() {
	secondOU := testutils.OrganizationUnit{
		Handle: "vp-definition-update-ou",
		Name:   "OpenID4VP Update OU",
	}
	secondOUID, err := testutils.CreateOrganizationUnit(secondOU)
	ts.Require().NoError(err, "create second test OU")
	// The resource is deleted before the organization unit it moved to, which cannot be deleted while it
	// holds the resource.
	secondIssuerID, err := testutils.CreateTestVCIssuerConnection("pd-crud-second-ou-issuer", secondOUID)
	ts.Require().NoError(err, "create credential issuer connection in the second OU")
	var id string
	defer func() {
		if id != "" {
			ts.Require().NoError(testutils.DeletePresentationDefinition(id))
		}
		ts.Require().NoError(testutils.DeleteVCIssuerConnection(secondIssuerID))
		ts.Require().NoError(testutils.DeleteOrganizationUnit(secondOUID))
	}()

	res, created := ts.createDefinition(ts.baseDefinition("pd_crud_change_ou"))
	ts.Require().Equalf(http.StatusCreated, res.StatusCode, "create: %s", string(res.Body))
	id, _ = created["id"].(string)

	updated := ts.baseDefinition("pd_crud_change_ou")
	updated.OUID = secondOUID
	updated.TrustedIssuers = []string{secondIssuerID}
	updateRes := ts.definitionRequest(http.MethodPut, definitionAPIBasePath+"/"+id, updated)
	ts.Require().Equalf(http.StatusOK, updateRes.StatusCode, "update: %s", string(updateRes.Body))
	ts.Equal(secondOUID, ts.decode(updateRes.Body)["ouId"])

	getRes := ts.definitionRequest(http.MethodGet, definitionAPIBasePath+"/"+id, nil)
	ts.Require().Equalf(http.StatusOK, getRes.StatusCode, "get: %s", string(getRes.Body))
	fetched := ts.decode(getRes.Body)
	ts.Equal(secondOUID, fetched["ouId"])
	ts.Equal(secondOU.Handle, fetched["ouHandle"])
}

// TestUpdate_SameHandleAllowed verifies updating a definition while keeping its
// own handle is not treated as a handle conflict.
func (ts *PresentationDefinitionAPITestSuite) TestUpdate_SameHandleAllowed() {
	res, created := ts.createDefinition(ts.baseDefinition("pd_crud_same_handle"))
	ts.Require().Equalf(http.StatusCreated, res.StatusCode, "create: %s", string(res.Body))
	id, _ := created["id"].(string)

	same := ts.baseDefinition("pd_crud_same_handle")
	same.Description = "Description changed, handle retained"

	updateRes := ts.definitionRequest(http.MethodPut, definitionAPIBasePath+"/"+id, same)
	ts.Require().Equalf(http.StatusOK, updateRes.StatusCode, "update: %s", string(updateRes.Body))
	ts.Equal("Description changed, handle retained", ts.decode(updateRes.Body)["description"])
}

// TestCreate_DefaultsFormat verifies an omitted format defaults to dc+sd-jwt.
func (ts *PresentationDefinitionAPITestSuite) TestCreate_DefaultsFormat() {
	def := ts.baseDefinition("pd_crud_default_format")
	def.Format = ""

	res, created := ts.createDefinition(def)
	ts.Require().Equalf(http.StatusCreated, res.StatusCode, "create: %s", string(res.Body))
	ts.Equal("dc+sd-jwt", created["format"])
}

// TestCreate_RequiresOUID verifies that an output-only OU handle cannot select
// the owning OU for a REST create request.
func (ts *PresentationDefinitionAPITestSuite) TestCreate_RequiresOUID() {
	res := ts.definitionRequest(http.MethodPost, definitionAPIBasePath, map[string]any{
		"handle":         "pd_crud_without_ou_id",
		"vct":            crudDefinitionVCT,
		"ouHandle":       crudDefinitionOU.Handle,
		"trustedIssuers": []string{ts.issuerA},
	})

	ts.Equalf(http.StatusBadRequest, res.StatusCode, "create: %s", string(res.Body))
	ts.Equal(codeDefinitionInvalidOU, ts.errorCodeOf(res.Body))
}

// TestUpdate_RequiresOUID verifies that an output-only OU handle cannot select
// the owning OU for a REST update request.
func (ts *PresentationDefinitionAPITestSuite) TestUpdate_RequiresOUID() {
	res, created := ts.createDefinition(ts.baseDefinition("pd_crud_update_without_ou_id"))
	ts.Require().Equalf(http.StatusCreated, res.StatusCode, "create: %s", string(res.Body))
	id, _ := created["id"].(string)

	updateRes := ts.definitionRequest(http.MethodPut, definitionAPIBasePath+"/"+id, map[string]any{
		"handle":         "pd_crud_update_without_ou_id",
		"vct":            crudDefinitionVCT,
		"ouHandle":       crudDefinitionOU.Handle,
		"trustedIssuers": []string{ts.issuerA},
	})

	ts.Equalf(http.StatusBadRequest, updateRes.StatusCode, "update: %s", string(updateRes.Body))
	ts.Equal(codeDefinitionInvalidOU, ts.errorCodeOf(updateRes.Body))
}

// TestDelete verifies a deleted definition is no longer readable, and that
// deleting an absent definition succeeds idempotently.
func (ts *PresentationDefinitionAPITestSuite) TestDelete() {
	res, created := ts.createDefinition(ts.baseDefinition("pd_crud_deletable"))
	ts.Require().Equalf(http.StatusCreated, res.StatusCode, "create: %s", string(res.Body))
	id, _ := created["id"].(string)

	delRes := ts.definitionRequest(http.MethodDelete, definitionAPIBasePath+"/"+id, nil)
	ts.Require().Equalf(http.StatusNoContent, delRes.StatusCode, "delete: %s", string(delRes.Body))

	getRes := ts.definitionRequest(http.MethodGet, definitionAPIBasePath+"/"+id, nil)
	ts.Equal(http.StatusNotFound, getRes.StatusCode)

	// Deleting an already-absent definition is idempotent.
	repeatRes := ts.definitionRequest(http.MethodDelete, definitionAPIBasePath+"/"+id, nil)
	ts.Equal(http.StatusNoContent, repeatRes.StatusCode)
}

// TestCreate_DuplicateHandle rejects a second definition reusing a handle.
func (ts *PresentationDefinitionAPITestSuite) TestCreate_DuplicateHandle() {
	first, _ := ts.createDefinition(ts.baseDefinition(crudDefinitionAltHandle))
	ts.Require().Equalf(http.StatusCreated, first.StatusCode, "create: %s", string(first.Body))

	dup := ts.baseDefinition(crudDefinitionAltHandle)
	dup.Name = "Duplicate handle attempt"
	res, _ := ts.createDefinition(dup)
	ts.Equal(http.StatusConflict, res.StatusCode)
	ts.Equal(codeDefinitionAlreadyExists, ts.errorCodeOf(res.Body))
}

// TestUpdate_HandleConflict rejects renaming a definition onto a handle another
// definition already holds.
func (ts *PresentationDefinitionAPITestSuite) TestUpdate_HandleConflict() {
	occupied := "pd_crud_occupied"
	first, _ := ts.createDefinition(ts.baseDefinition(occupied))
	ts.Require().Equalf(http.StatusCreated, first.StatusCode, "create: %s", string(first.Body))

	second, created := ts.createDefinition(ts.baseDefinition("pd_crud_renamer"))
	ts.Require().Equalf(http.StatusCreated, second.StatusCode, "create: %s", string(second.Body))
	id, _ := created["id"].(string)

	clash := ts.baseDefinition(occupied)
	res := ts.definitionRequest(http.MethodPut, definitionAPIBasePath+"/"+id, clash)
	ts.Equal(http.StatusConflict, res.StatusCode)
	ts.Equal(codeDefinitionAlreadyExists, ts.errorCodeOf(res.Body))
}

// TestCreate_ValidationErrors rejects requests missing required fields or
// carrying unsupported values.
func (ts *PresentationDefinitionAPITestSuite) TestCreate_ValidationErrors() {
	cases := []struct {
		name     string
		mutate   func(*testutils.PresentationDefinition)
		wantCode string
	}{
		{
			name:     "missing handle",
			mutate:   func(d *testutils.PresentationDefinition) { d.Handle = "" },
			wantCode: codeDefinitionInvalidRequest,
		},
		{
			name:     "missing vct",
			mutate:   func(d *testutils.PresentationDefinition) { d.VCT = "" },
			wantCode: codeDefinitionInvalidRequest,
		},
		{
			name:     "unsupported format",
			mutate:   func(d *testutils.PresentationDefinition) { d.Format = "jwt_vc_json" },
			wantCode: codeDefinitionUnsupportedFormat,
		},
		{
			name: "unknown organization unit",
			mutate: func(d *testutils.PresentationDefinition) {
				d.OUID = "00000000-0000-0000-0000-000000000000"
			},
			wantCode: codeDefinitionInvalidOU,
		},
		{
			name: "missing organization unit",
			mutate: func(d *testutils.PresentationDefinition) {
				d.OUID = ""
			},
			wantCode: codeDefinitionInvalidOU,
		},
		{
			name: "empty claim name",
			mutate: func(d *testutils.PresentationDefinition) {
				d.MandatoryClaims = []string{"  "}
			},
			wantCode: codeDefinitionEmptyClaimName,
		},
		{
			name: "duplicate claim within a list",
			mutate: func(d *testutils.PresentationDefinition) {
				d.MandatoryClaims = []string{"given_name", "given_name"}
			},
			wantCode: codeDefinitionDuplicateClaim,
		},
		{
			name: "claim both mandatory and optional",
			mutate: func(d *testutils.PresentationDefinition) {
				d.MandatoryClaims = []string{"given_name"}
				d.OptionalClaims = []string{"given_name"}
			},
			wantCode: codeDefinitionDuplicateClaim,
		},
		{
			name: "empty requested claim name",
			mutate: func(d *testutils.PresentationDefinition) {
				d.RequestedClaims = []string{"  "}
			},
			wantCode: codeDefinitionEmptyClaimName,
		},
		{
			name: "duplicate requested claim",
			mutate: func(d *testutils.PresentationDefinition) {
				d.RequestedClaims = []string{"given_name", "given_name"}
			},
			wantCode: codeDefinitionDuplicateClaim,
		},
		{
			name: "duplicate trusted issuer",
			mutate: func(d *testutils.PresentationDefinition) {
				d.TrustedIssuers = []string{ts.issuerA, ts.issuerA}
			},
			wantCode: codeDefinitionDuplicateTrustedIssuer,
		},
		{
			name: "too many trusted issuers",
			mutate: func(d *testutils.PresentationDefinition) {
				d.TrustedIssuers = nil
				for i := 0; i < 11; i++ {
					d.TrustedIssuers = append(d.TrustedIssuers, fmt.Sprintf("issuer-%d", i))
				}
			},
			wantCode: codeDefinitionTooManyTrustedIssuers,
		},
		{
			name: "no trusted issuers",
			mutate: func(d *testutils.PresentationDefinition) {
				d.TrustedIssuers = nil
			},
			wantCode: codeDefinitionNoTrustedIssuers,
		},
		{
			name: "unknown trusted issuer",
			mutate: func(d *testutils.PresentationDefinition) {
				d.TrustedIssuers = []string{"00000000-0000-0000-0000-000000000000"}
			},
			wantCode: codeDefinitionInvalidTrustedIssuer,
		},
		{
			name: "trusted issuer that is another kind of connection",
			mutate: func(d *testutils.PresentationDefinition) {
				d.TrustedIssuers = []string{ts.otherKindOfConnection()}
			},
			wantCode: codeDefinitionInvalidTrustedIssuer,
		},
		{
			name: "trusted issuer of another organization unit",
			mutate: func(d *testutils.PresentationDefinition) {
				d.TrustedIssuers = []string{ts.issuerElsewhere}
			},
			wantCode: codeDefinitionTrustedIssuerNotVisible,
		},
		{
			name: "mixed subject claims with one mandatory",
			mutate: func(d *testutils.PresentationDefinition) {
				d.TrustedIssuers = []string{ts.issuerA, ts.issuerFamily}
			},
			wantCode: codeDefinitionMixedSubjectClaims,
		},
		{
			name: "two trusted issuers for one credential issuer",
			mutate: func(d *testutils.PresentationDefinition) {
				d.TrustedIssuers = []string{ts.issuerA, ts.issuerSameAsA}
			},
			wantCode: codeDefinitionDuplicateIssuer,
		},
	}

	for i, tc := range cases {
		ts.Run(tc.name, func() {
			def := ts.baseDefinition(fmt.Sprintf("pd_crud_invalid_%d", i))
			tc.mutate(&def)

			res, _ := ts.createDefinition(def)
			ts.Equalf(http.StatusBadRequest, res.StatusCode, "body: %s", string(res.Body))
			ts.Equal(tc.wantCode, ts.errorCodeOf(res.Body))
		})
	}
}

// otherKindOfConnection creates an HTTP connection in the suite's OU and returns its ID.
func (ts *PresentationDefinitionAPITestSuite) otherKindOfConnection() string {
	if ts.httpConnectionID == "" {
		id, err := testutils.CreateHTTPConnection(testutils.HTTPConnection{
			Name: "pd-crud-http", OUID: ts.ouID, URL: "https://pd-crud.example.com/extension",
		})
		ts.Require().NoError(err)
		ts.httpConnectionID = id
	}
	return ts.httpConnectionID
}

// TestSubjectClaimsAndCanSignIn verifies a definition whose mandatory claims include its issuers' one subject
// claim can sign users in, one that does not only verifies and may mix issuers, and canSignIn follows the
// connection's subject claim on every read.
func (ts *PresentationDefinitionAPITestSuite) TestSubjectClaimsAndCanSignIn() {
	canSignIn := func(id string) any {
		res := ts.definitionRequest(http.MethodGet, definitionAPIBasePath+"/"+id, nil)
		ts.Require().Equalf(http.StatusOK, res.StatusCode, "get: %s", string(res.Body))
		return ts.decode(res.Body)["canSignIn"]
	}

	signIn := ts.baseDefinition("pd_crud_can_sign_in")
	signIn.TrustedIssuers = []string{ts.issuerA, ts.issuerB}
	res, created := ts.createDefinition(signIn)
	ts.Require().Equalf(http.StatusCreated, res.StatusCode, "create: %s", string(res.Body))
	ts.Equal(true, created["canSignIn"])

	// The subject claim is not mandatory, so the definition verifies but cannot sign in.
	verifyOnly := ts.baseDefinition("pd_crud_verify_only")
	verifyOnly.MandatoryClaims = []string{"email"}
	verifyOnly.OptionalClaims = nil
	res, created = ts.createDefinition(verifyOnly)
	ts.Require().Equalf(http.StatusCreated, res.StatusCode, "create: %s", string(res.Body))
	ts.Equal(false, created["canSignIn"])

	// A definition that only verifies may trust issuers that name different subject claims.
	mixed := ts.baseDefinition("pd_crud_verify_only_mixed")
	mixed.MandatoryClaims = []string{"email"}
	mixed.OptionalClaims = nil
	mixed.TrustedIssuers = []string{ts.issuerA, ts.issuerFamily}
	res, created = ts.createDefinition(mixed)
	ts.Require().Equalf(http.StatusCreated, res.StatusCode, "create: %s", string(res.Body))
	ts.Equal(false, created["canSignIn"])

	// Changing the connection's subject claim changes what the definition can do, with no change to it.
	issuerID := ts.createIssuer("pd-crud-issuer-changing", ts.ouID, "given_name", ts.certA)
	changing := ts.baseDefinition("pd_crud_changing_subject")
	changing.TrustedIssuers = []string{issuerID}
	res, created = ts.createDefinition(changing)
	ts.Require().Equalf(http.StatusCreated, res.StatusCode, "create: %s", string(res.Body))
	definitionID := created["id"].(string)
	ts.Equal(true, canSignIn(definitionID))

	ts.Require().NoError(testutils.UpdateVCIssuerConnection(issuerID, testutils.VCIssuerConnection{
		Name: "pd-crud-issuer-changing", CredentialIssuer: "https://pd-crud-issuer-changing.thunderid.local",
		TrustedCertificates: []testutils.TrustedCertificate{{Name: "root"}}, SubjectClaim: "email",
	}))
	ts.Equal(false, canSignIn(definitionID), "an issuer whose subject claim is not mandatory cannot sign users in")
}

// TestCreate_MalformedBody rejects a request body that is not valid JSON.
func (ts *PresentationDefinitionAPITestSuite) TestCreate_MalformedBody() {
	res := ts.definitionRequest(http.MethodPost, definitionAPIBasePath, "{not-json")
	ts.Equal(http.StatusBadRequest, res.StatusCode)
	ts.Equal(codeDefinitionInvalidRequest, ts.errorCodeOf(res.Body))
}

// TestUnknownID returns not-found for reads, updates, and malformed bodies
// against an id that does not exist.
func (ts *PresentationDefinitionAPITestSuite) TestUnknownID() {
	unknown := definitionAPIBasePath + "/11111111-2222-3333-4444-555555555555"

	getRes := ts.definitionRequest(http.MethodGet, unknown, nil)
	ts.Equal(http.StatusNotFound, getRes.StatusCode)
	ts.Equal(codeDefinitionNotFound, ts.errorCodeOf(getRes.Body))

	putRes := ts.definitionRequest(http.MethodPut, unknown, ts.baseDefinition("pd_crud_ghost"))
	ts.Equal(http.StatusNotFound, putRes.StatusCode)
	ts.Equal(codeDefinitionNotFound, ts.errorCodeOf(putRes.Body))

	malformedRes := ts.definitionRequest(http.MethodPut, unknown, "{not-json")
	ts.Equal(http.StatusBadRequest, malformedRes.StatusCode)
	ts.Equal(codeDefinitionInvalidRequest, ts.errorCodeOf(malformedRes.Body))
}

// TestDeclarativeVisibility verifies a file-backed definition is readable
// through the management API in composite mode.
func (ts *PresentationDefinitionAPITestSuite) TestDeclarativeVisibility() {
	res := ts.definitionRequest(http.MethodGet, definitionAPIBasePath+"/"+declDefinitionID, nil)
	ts.Require().Equalf(http.StatusOK, res.StatusCode, "get declarative: %s", string(res.Body))

	fetched := ts.decode(res.Body)
	ts.Equal(declDefinitionID, fetched["id"])
	ts.Equal(declDefinitionHandle, fetched["handle"])
	ts.Equal(declDefinitionVCT, fetched["vct"])
	ts.Equal("dc+sd-jwt", fetched["format"])
	ts.Equal(declDefinitionOUID, fetched["ouId"], "the ouId declared in YAML must survive the load")

	requested, ok := fetched["requestedClaims"].([]any)
	ts.Require().Truef(ok, "requestedClaims missing: %s", string(res.Body))
	ts.Len(requested, 2)

	claimValues, ok := fetched["claimValues"].(map[string]any)
	ts.Require().Truef(ok, "claimValues missing: %s", string(res.Body))
	ts.Equal([]any{"LK", "US"}, claimValues["country"])

	// The declared trusted issuer loads. Its subject claim is not a mandatory claim, so the definition only verifies.
	ts.Equal([]any{declIssuerID}, fetched["trustedIssuers"])
	ts.Equal(false, fetched["canSignIn"])
	ts.NotContains(string(res.Body), "BEGIN CERTIFICATE")
}

// TestDeclarativeOUHandleResolvesToOUID verifies startup resolves the declarative
// fixture's ouHandle path and persists the resulting organization-unit ID.
func (ts *PresentationDefinitionAPITestSuite) TestDeclarativeOUHandleResolvesToOUID() {
	res := ts.definitionRequest(http.MethodGet, definitionAPIBasePath+"/"+declDefinitionID, nil)
	ts.Require().Equalf(http.StatusOK, res.StatusCode, "get declarative: %s", string(res.Body))

	fetched := ts.decode(res.Body)
	ts.Equal(declDefinitionOUID, fetched["ouId"])
	ts.Equal("decl-ou-1", fetched["ouHandle"])
}

// TestDeclarativeAppearsInList verifies declarative and runtime definitions are
// merged into a single listing.
func (ts *PresentationDefinitionAPITestSuite) TestDeclarativeAppearsInList() {
	res, created := ts.createDefinition(ts.baseDefinition("pd_crud_merged"))
	ts.Require().Equalf(http.StatusCreated, res.StatusCode, "create: %s", string(res.Body))
	runtimeID, _ := created["id"].(string)

	listRes := ts.definitionRequest(http.MethodGet, definitionAPIBasePath, nil)
	ts.Require().Equalf(http.StatusOK, listRes.StatusCode, "list: %s", string(listRes.Body))

	var summaries []map[string]any
	ts.Require().NoErrorf(json.Unmarshal(listRes.Body, &summaries), "decode list: %s", string(listRes.Body))

	ids := make(map[string]bool, len(summaries))
	for _, s := range summaries {
		if id, ok := s["id"].(string); ok {
			ts.False(ids[id], "duplicate id %q in merged listing", id)
			ids[id] = true
		}
	}
	ts.True(ids[declDefinitionID], "declarative definition missing from list")
	ts.True(ids[runtimeID], "runtime definition missing from list")
}

// TestDeclarativeUpdateReject verifies a file-backed definition cannot be
// modified through the management API.
func (ts *PresentationDefinitionAPITestSuite) TestDeclarativeUpdateReject() {
	update := ts.baseDefinition(declDefinitionHandle)
	update.Name = "Attempted rename of declarative definition"

	res := ts.definitionRequest(http.MethodPut, definitionAPIBasePath+"/"+declDefinitionID, update)
	ts.Equalf(http.StatusConflict, res.StatusCode, "update declarative: %s", string(res.Body))
	ts.Equal(codeDefinitionImmutable, ts.errorCodeOf(res.Body))

	// The definition must be unchanged.
	getRes := ts.definitionRequest(http.MethodGet, definitionAPIBasePath+"/"+declDefinitionID, nil)
	ts.Require().Equal(http.StatusOK, getRes.StatusCode)
	ts.Equal("Declarative Test Presentation", ts.decode(getRes.Body)["name"])
}

// TestDeclarativeDeleteReject verifies a file-backed definition cannot be
// deleted through the management API.
func (ts *PresentationDefinitionAPITestSuite) TestDeclarativeDeleteReject() {
	res := ts.definitionRequest(http.MethodDelete, definitionAPIBasePath+"/"+declDefinitionID, nil)
	ts.Equalf(http.StatusConflict, res.StatusCode, "delete declarative: %s", string(res.Body))
	ts.Equal(codeDefinitionImmutable, ts.errorCodeOf(res.Body))

	// The definition must still be readable.
	getRes := ts.definitionRequest(http.MethodGet, definitionAPIBasePath+"/"+declDefinitionID, nil)
	ts.Equal(http.StatusOK, getRes.StatusCode)
}

// TestDeclarativeHandleConflict rejects a runtime definition reusing a
// declarative definition's handle.
func (ts *PresentationDefinitionAPITestSuite) TestDeclarativeHandleConflict() {
	clash := ts.baseDefinition(declDefinitionHandle)
	res, _ := ts.createDefinition(clash)
	ts.Equalf(http.StatusConflict, res.StatusCode, "create clashing handle: %s", string(res.Body))
	ts.Equal(codeDefinitionAlreadyExists, ts.errorCodeOf(res.Body))
}

// TestDeclarativeUsableByVerifier verifies a file-backed definition can drive a
// verification session, not just the management API.
func (ts *PresentationDefinitionAPITestSuite) TestDeclarativeUsableByVerifier() {
	res, init, err := testutils.InitiateVP(declDefinitionHandle)
	ts.Require().NoError(err)
	ts.Require().Equalf(http.StatusOK, res.StatusCode, "initiate with declarative definition: %s", string(res.Body))
	ts.NotEmpty(init.TxnID, "txn_id missing")
}

// TestUnauthenticated rejects management requests carrying no access token.
func (ts *PresentationDefinitionAPITestSuite) TestUnauthenticated() {
	req, err := http.NewRequest(http.MethodGet, testutils.TestServerURL+definitionAPIBasePath, nil)
	ts.Require().NoError(err)

	resp, err := testutils.GetRawHTTPClient().Do(req)
	ts.Require().NoError(err)
	defer resp.Body.Close()

	ts.Equal(http.StatusUnauthorized, resp.StatusCode)
}

// TestProjectScope covers presentation definitions in projects on a server without projects: the server keeps
// the project unchecked and places a definition without an organization unit in the system one, lists a
// project's definitions, keeps or moves the project on update, and refuses a project ID longer than the column.
func (ts *PresentationDefinitionAPITestSuite) TestProjectScope() {
	const (
		projectA = "019a0000-0000-7000-8000-0000000000a1"
		projectB = "019a0000-0000-7000-8000-0000000000b2"
	)
	systemOUID, err := testutils.FindBootstrapOUID()
	ts.Require().NoError(err)

	trusted := []string{ts.createIssuer("pd-crud-issuer-system", systemOUID, "given_name", ts.certA)}
	def := testutils.PresentationDefinition{Handle: "it-vp-project-scoped", VCT: crudDefinitionVCT, ProjectID: projectA,
		TrustedIssuers: trusted}
	res, created := ts.createDefinition(def)
	ts.Require().Equalf(http.StatusCreated, res.StatusCode, "create: %s", string(res.Body))
	id, _ := created["id"].(string)
	ts.Equal(systemOUID, created["ouId"], "a definition in a project without an organization unit is in the system one")
	ts.Equal(projectA, created["projectId"])

	ts.Equal([]string{id}, ts.listIDs("?projectId="+projectA))
	ts.Empty(ts.listIDs("?projectId=" + projectB))
	ts.Empty(ts.listIDs("?projectId="), "an empty project lists no definition")

	def.ProjectID = ""
	res = ts.definitionRequest(http.MethodPut, definitionAPIBasePath+"/"+id, def)
	ts.Require().Equalf(http.StatusOK, res.StatusCode, "update: %s", string(res.Body))
	ts.Equal(projectA, ts.decode(res.Body)["projectId"], "an update without a project keeps it")

	def.ProjectID = projectB
	res = ts.definitionRequest(http.MethodPut, definitionAPIBasePath+"/"+id, def)
	ts.Require().Equalf(http.StatusOK, res.StatusCode, "update: %s", string(res.Body))
	ts.Equal(projectB, ts.decode(res.Body)["projectId"])
	ts.Equal([]string{id}, ts.listIDs("?projectId="+projectB))

	overlong := testutils.PresentationDefinition{Handle: "it-vp-project-overlong", VCT: crudDefinitionVCT,
		ProjectID: strings.Repeat("p", 37), TrustedIssuers: trusted}
	res, _ = ts.createDefinition(overlong)
	ts.Equal(http.StatusBadRequest, res.StatusCode)
	ts.Equal("VP-2018", ts.errorCodeOf(res.Body))
}

// listIDs lists presentation definitions with the given query and returns their IDs.
func (ts *PresentationDefinitionAPITestSuite) listIDs(query string) []string {
	res := ts.definitionRequest(http.MethodGet, definitionAPIBasePath+query, nil)
	ts.Require().Equalf(http.StatusOK, res.StatusCode, "list: %s", string(res.Body))
	var summaries []struct {
		ID string `json:"id"`
	}
	ts.Require().NoError(json.Unmarshal(res.Body, &summaries))
	ids := []string{}
	for _, summary := range summaries {
		ids = append(ids, summary.ID)
	}
	return ids
}
