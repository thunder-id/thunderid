// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package importexport

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
	"gopkg.in/yaml.v3"
)

type exportRequest struct {
	Applications      []string `json:"applications,omitempty"`
	OrganizationUnits []string `json:"organizationUnits,omitempty"`
	Flows             []string `json:"flows,omitempty"`
	Themes            []string `json:"themes,omitempty"`
	Layouts           []string `json:"layouts,omitempty"`
	ServerConfigs     []string `json:"serverConfigs,omitempty"`
	Connections       []string `json:"connections,omitempty"`
	ResourceServers   []string `json:"resourceServers,omitempty"`

	PresentationDefinitions []string `json:"presentationDefinitions,omitempty"`
}

type createThemeRequest struct {
	Handle      string                 `json:"handle"`
	DisplayName string                 `json:"displayName"`
	Description string                 `json:"description,omitempty"`
	Theme       map[string]interface{} `json:"theme"`
}

type createLayoutRequest struct {
	Handle      string                 `json:"handle"`
	DisplayName string                 `json:"displayName"`
	Description string                 `json:"description,omitempty"`
	Layout      map[string]interface{} `json:"layout"`
}

type exportFile struct {
	FileName string `json:"fileName"`
	Content  string `json:"content"`
}

type ImportExportFreshPackSuite struct {
	suite.Suite
}

func TestImportExportFreshPackSuite(t *testing.T) {
	suite.Run(t, new(ImportExportFreshPackSuite))
}

func (suite *ImportExportFreshPackSuite) SetupSuite() {
	if os.Getenv("SERVER_EXTRACTED_HOME") == "" {
		suite.T().Skip("requires integration harness context (SERVER_EXTRACTED_HOME is not set)")
	}
}

func (suite *ImportExportFreshPackSuite) TearDownSuite() {
	if os.Getenv("SERVER_EXTRACTED_HOME") == "" {
		return
	}
	if testutils.GetDBType() != "sqlite" {
		return
	}

	err := suite.resetToFreshPack()
	if err != nil {
		suite.T().Logf("failed to restore fresh pack in teardown: %v", err)
	}
}

// TestServerConfigExportImportRoundTrip sets the writable CORS layer, exports it, clears it, then imports
// the exported document and verifies the writable layer is restored. Import targets the writable (db)
// layer via the same SetConfig path the API uses, so the round-trip is independent of the declarative layer.
func (suite *ImportExportFreshPackSuite) TestServerConfigExportImportRoundTrip() {
	origin := "https://roundtrip.example.com"

	suite.putServerConfigCORS(fmt.Sprintf(`[%q]`, origin))

	exported, err := suite.exportResources(exportRequest{ServerConfigs: []string{"cors"}})
	suite.Require().NoError(err)
	suite.Require().Contains(exported, origin)

	// Clear the writable layer; the origin must be gone before import.
	suite.putServerConfigCORS(`[]`)
	suite.Require().NotContains(suite.getServerConfigCORS(), origin)

	importResp, err := suite.importResources(testutils.ImportRequest{
		Content: exported,
		Options: testutils.ImportOptions{Upsert: true, ContinueOnError: true, Target: "runtime"},
	})
	suite.Require().NoError(err)

	var serverConfigResult *testutils.ImportItem
	for i := range importResp.Results {
		if importResp.Results[i].ResourceType == "server_config" {
			serverConfigResult = &importResp.Results[i]
			break
		}
	}
	suite.Require().NotNil(serverConfigResult, "import results should include a server_config item")
	suite.Equal("success", serverConfigResult.Status)

	// The writable layer is restored.
	suite.Require().Contains(suite.getServerConfigCORS(), origin)

	// Leave the section clean for other tests.
	suite.putServerConfigCORS(`[]`)
}

// TestAccountAccessExportImportRoundTrip exports the accountAccess section, clears its writable layer,
// imports the export and checks the effective policy is the one exported, the lock email templates
// included. The field set is inert, since last-login recording is off by default.
func (suite *ImportExportFreshPackSuite) TestAccountAccessExportImportRoundTrip() {
	const section = "accountAccess"
	original, err := testutils.GetWritableServerConfig(section)
	suite.Require().NoError(err)
	defer func() {
		suite.Require().NoError(testutils.PutWritableServerConfig(section, original))
	}()

	suite.Require().NoError(testutils.PutWritableServerConfig(section,
		[]byte(`{"user":{"lastLoginResolutionSeconds":1234,"notifications":{"onLock":{"email":{"templates":{`+
			`"temporary":"authentication-method-locked","permanent":"authentication-method-locked-permanent",`+
			`"methods":{"otp":{"temporary":"account-locked"}}}}}}}}`)))
	exportedPolicy := suite.getMergedServerConfig(section)
	written := decodeAccountAccess(suite.T(), exportedPolicy)
	suite.Require().Equal(1234, written.User.LastLoginResolutionSeconds)
	suite.Require().Equal("authentication-method-locked", written.User.Notifications.OnLock.Email.Templates.Temporary)
	suite.Require().Equal("account-locked",
		written.User.Notifications.OnLock.Email.Templates.Methods["otp"].Temporary)

	exported, err := suite.exportResources(exportRequest{ServerConfigs: []string{section}})
	suite.Require().NoError(err)
	suite.Require().Equal(written, suite.exportedServerConfig(exported, section),
		"the export must carry the effective policy")

	suite.Require().NoError(testutils.PutWritableServerConfig(section, []byte(`{}`)))
	cleared := decodeAccountAccess(suite.T(), suite.getMergedServerConfig(section))
	suite.Require().NotEqual(1234, cleared.User.LastLoginResolutionSeconds)
	suite.Require().Empty(cleared.User.Notifications.OnLock.Email.Templates.Temporary)

	importResp, err := suite.importResources(testutils.ImportRequest{
		Content: exported,
		Options: testutils.ImportOptions{Upsert: true, ContinueOnError: true, Target: "runtime"},
	})
	suite.Require().NoError(err)
	suite.Require().Len(importResp.Results, 1)
	suite.Equal("server_config", importResp.Results[0].ResourceType)
	suite.Equal("success", importResp.Results[0].Status, importResp.Results[0].Message)

	suite.JSONEq(string(exportedPolicy), string(suite.getMergedServerConfig(section)))
}

func (suite *ImportExportFreshPackSuite) TestApplicationImportReportsIgnoredState() {
	result, err := suite.importResources(testutils.ImportRequest{
		Content: fmt.Sprintf(`resource_type: application
name: Ignored state import %d
type: custom
ouHandle: default
state: SUSPENDED
`, time.Now().UnixNano()),
		Options: testutils.ImportOptions{Upsert: true, ContinueOnError: true, Target: "runtime"},
	})
	suite.Require().NoError(err)
	suite.Require().Len(result.Results, 1)
	item := result.Results[0]
	suite.Require().Equal("success", item.Status, item.Message)
	suite.T().Cleanup(func() {
		suite.NoError(testutils.DeleteApplication(item.ResourceID))
	})
	suite.Contains(item.Message, "State in the document was ignored")
	suite.Contains(item.Message, "a new identity starts ACTIVE")
}

// accountAccessPolicy is the part of the accountAccess policy the round trip sets.
type accountAccessPolicy struct {
	User struct {
		LastLoginResolutionSeconds int `json:"lastLoginResolutionSeconds"`
		Notifications              struct {
			OnLock struct {
				Email struct {
					Templates struct {
						Temporary string `json:"temporary"`
						Permanent string `json:"permanent"`
						Methods   map[string]struct {
							Temporary string `json:"temporary"`
						} `json:"methods"`
					} `json:"templates"`
				} `json:"email"`
			} `json:"onLock"`
		} `json:"notifications"`
	} `json:"user"`
}

// decodeAccountAccess reads the accountAccess fields the round trip sets from a JSON value.
func decodeAccountAccess(t *testing.T, raw []byte) accountAccessPolicy {
	t.Helper()
	var policy accountAccessPolicy
	require.NoError(t, json.Unmarshal(raw, &policy), "unreadable accountAccess value: %s", string(raw))
	return policy
}

// exportedServerConfig finds the named server-config document in an export and reads its value.
func (suite *ImportExportFreshPackSuite) exportedServerConfig(exported, name string) accountAccessPolicy {
	decoder := yaml.NewDecoder(strings.NewReader(exported))
	for {
		var document map[string]interface{}
		err := decoder.Decode(&document)
		if errors.Is(err, io.EOF) {
			break
		}
		suite.Require().NoError(err, "unreadable export: %s", exported)
		if document["name"] != name {
			continue
		}
		value, err := json.Marshal(document["value"])
		suite.Require().NoError(err)
		return decodeAccountAccess(suite.T(), value)
	}
	suite.FailNow("the export carries no server config named "+name, exported)
	return accountAccessPolicy{}
}

// getMergedServerConfig returns the effective value of a server-config section.
func (suite *ImportExportFreshPackSuite) getMergedServerConfig(section string) json.RawMessage {
	req, err := http.NewRequest(http.MethodGet, testutils.TestServerURL+"/server-config/"+section, nil)
	suite.Require().NoError(err)

	resp, err := testutils.GetHTTPClient().Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err)
	suite.Require().Equal(http.StatusOK, resp.StatusCode, string(body))

	var layers struct {
		Merged json.RawMessage `json:"merged"`
	}
	suite.Require().NoError(json.Unmarshal(body, &layers))
	return layers.Merged
}

// putServerConfigCORS sets the cors writable layer through an import with the management API key.
func (suite *ImportExportFreshPackSuite) putServerConfigCORS(allowedOrigins string) {
	suite.Require().NoError(testutils.PutWritableServerConfig("cors",
		[]byte(`{"allowedOrigins":`+allowedOrigins+`}`)))
}

func (suite *ImportExportFreshPackSuite) getServerConfigCORS() string {
	req, err := http.NewRequest(http.MethodGet, testutils.TestServerURL+"/server-config/cors", nil)
	suite.Require().NoError(err)

	resp, err := testutils.GetHTTPClient().Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err)
	suite.Require().Equal(http.StatusOK, resp.StatusCode)
	return string(body)
}

func (suite *ImportExportFreshPackSuite) TestDefaultResourceServerExportImportRoundTrip() {
	const resourceServerID = "01900000-0000-7000-8000-000000000020"

	suite.putServerConfigDefaultResourceServer(resourceServerID)

	exported, err := suite.exportResources(exportRequest{ServerConfigs: []string{"defaultResourceServer"}})
	suite.Require().NoError(err)
	suite.Require().Contains(exported, resourceServerID)

	suite.putServerConfigDefaultResourceServer("")
	suite.Require().NotContains(suite.getServerConfigDefaultResourceServer(), resourceServerID)

	importResp, err := suite.importResources(testutils.ImportRequest{
		Content: exported,
		Options: testutils.ImportOptions{Upsert: true, ContinueOnError: true, Target: "runtime"},
	})
	suite.Require().NoError(err)

	var serverConfigResult *testutils.ImportItem
	for i := range importResp.Results {
		if importResp.Results[i].ResourceType == "server_config" {
			serverConfigResult = &importResp.Results[i]
			break
		}
	}
	suite.Require().NotNil(serverConfigResult, "import results should include a server_config item")
	suite.Equal("success", serverConfigResult.Status)

	suite.Require().Contains(suite.getServerConfigDefaultResourceServer(), resourceServerID)

	suite.putServerConfigDefaultResourceServer("")
}

// putServerConfigDefaultResourceServer sets the defaultResourceServer writable layer through an import
// with the management API key.
func (suite *ImportExportFreshPackSuite) putServerConfigDefaultResourceServer(resourceServerID string) {
	suite.Require().NoError(testutils.PutWritableServerConfig("defaultResourceServer",
		[]byte(`{"resourceServerId":"`+resourceServerID+`"}`)))
}

func (suite *ImportExportFreshPackSuite) getServerConfigDefaultResourceServer() string {
	req, err := http.NewRequest(http.MethodGet,
		testutils.TestServerURL+"/server-config/defaultResourceServer", nil)
	suite.Require().NoError(err)

	resp, err := testutils.GetHTTPClient().Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err)
	suite.Require().Equal(http.StatusOK, resp.StatusCode)
	return string(body)
}

func (suite *ImportExportFreshPackSuite) TestExportImportAcrossFreshPack() {
	if testutils.GetDBType() != "sqlite" {
		suite.T().Skip("fresh-pack reset integration test currently supports sqlite only")
	}

	now := time.Now().UnixNano()
	handleSuffix := fmt.Sprintf("%d", now)

	flowID, err := testutils.CreateFlow(testutils.Flow{
		Name:     "Import Export Auth Flow " + handleSuffix,
		FlowType: "AUTHENTICATION",
		Handle:   "import-export-auth-flow-" + handleSuffix,
		Nodes: []map[string]interface{}{
			{
				"id":        "start",
				"type":      "START",
				"onSuccess": "auth_assert",
			},
			{
				"id":   "auth_assert",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "AuthAssertExecutor",
					"inputs": []map[string]interface{}{
						{
							"identifier":   "locale",
							"type":         "TEXT_INPUT",
							"required":     false,
							"defaultValue": "en-US",
							"constant":     true,
						},
					},
				},
				"onSuccess": "end",
			},
			{
				"id":   "end",
				"type": "END",
			},
		},
	})
	suite.Require().NoError(err)

	themeID, err := suite.createTheme(createThemeRequest{
		Handle:      "import-export-theme-" + handleSuffix,
		DisplayName: "Import Export Theme " + handleSuffix,
		Description: "Theme for export/import fresh-pack test",
		Theme: map[string]interface{}{
			"palette": map[string]interface{}{
				"primary": "#0F766E",
				"accent":  "#FB923C",
			},
		},
	})
	suite.Require().NoError(err)

	layoutID, err := suite.createLayout(createLayoutRequest{
		Handle:      "import-export-layout-" + handleSuffix,
		DisplayName: "Import Export Layout " + handleSuffix,
		Description: "Layout for export/import fresh-pack test",
		Layout: map[string]interface{}{
			"layout": map[string]interface{}{
				"version": 1,
			},
		},
	})
	suite.Require().NoError(err)

	ouID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle:      "import-export-ou-" + handleSuffix,
		Name:        "Import Export OU " + handleSuffix,
		Description: "OU for export/import fresh-pack test",
		Parent:      nil,
	})
	suite.Require().NoError(err)

	yamlContent, err := suite.exportResources(exportRequest{
		OrganizationUnits: []string{ouID},
		Flows:             []string{flowID},
		Themes:            []string{themeID},
		Layouts:           []string{layoutID},
	})
	suite.Require().NoError(err)
	suite.Require().NotEmpty(yamlContent)

	err = suite.resetToFreshPack()
	suite.Require().NoError(err)

	suite.assertNotFound("/organization-units/" + ouID)
	suite.assertNotFound("/flows/" + flowID)
	suite.assertNotFound("/design/themes/" + themeID)
	suite.assertNotFound("/design/layouts/" + layoutID)

	importResp, err := suite.importResources(testutils.ImportRequest{
		Content: yamlContent,
		DryRun:  false,
		Options: testutils.ImportOptions{
			Upsert:          false,
			ContinueOnError: true,
			Target:          "runtime",
		},
		Vars: map[string]interface{}{},
	})
	suite.Require().NoError(err)
	suite.Require().NotNil(importResp)

	suite.Equal(4, importResp.Summary.TotalDocuments)
	suite.Equal(4, importResp.Summary.Imported)
	suite.Equal(0, importResp.Summary.Failed)
	suite.Len(importResp.Results, 4)

	resourceTypeToPath := map[string]string{
		"organization_unit": "/organization-units/%s",
		"flow":              "/flows/%s",
		"theme":             "/design/themes/%s",
		"layout":            "/design/layouts/%s",
	}

	seenTypes := map[string]bool{}
	for _, result := range importResp.Results {
		suite.Equal("success", result.Status)
		suite.Equal("create", result.Operation)
		suite.NotEmpty(result.ResourceType)
		suite.NotEmpty(result.ResourceID)

		pathPattern, ok := resourceTypeToPath[result.ResourceType]
		suite.True(ok, "unexpected resourceType in import response: %s", result.ResourceType)
		suite.assertFound(fmt.Sprintf(pathPattern, result.ResourceID))
		seenTypes[result.ResourceType] = true
	}

	suite.True(seenTypes["organization_unit"])
	suite.True(seenTypes["flow"])
	suite.True(seenTypes["theme"])
	suite.True(seenTypes["layout"])

	expectedInputs := []map[string]interface{}{{
		"identifier":   "locale",
		"type":         "TEXT_INPUT",
		"required":     false,
		"defaultValue": "en-US",
		"constant":     true,
	}}
	for _, result := range importResp.Results {
		if result.ResourceType == "flow" {
			suite.Equal(expectedInputs, suite.flowExecutorInputs(result.ResourceID, "auth_assert"),
				"the imported flow must keep the input default and constant")
		}
	}
}

// TestPresentationDefinitionTrustedIssuerRoundTrip exports a presentation definition that trusts a credential
// issuer connection, deletes it, imports the export, and verifies a credential from that issuer against the
// restored definition. The export names the connection and carries no certificate.
func (suite *ImportExportFreshPackSuite) TestPresentationDefinitionTrustedIssuerRoundTrip() {
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	ouID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: "import-vp-trust-ou-" + suffix,
		Name:   "Import VP Trust OU " + suffix,
	})
	suite.Require().NoError(err)
	defer func() {
		if err := testutils.DeleteOrganizationUnit(ouID); err != nil {
			suite.T().Logf("failed to delete VP trust import OU %s: %v", ouID, err)
		}
	}()

	wallet, err := testutils.NewVPWallet()
	suite.Require().NoError(err)
	issuerID, err := testutils.CreateVCIssuerConnection(wallet.Connection("import-vp-trust-issuer-"+suffix, ouID,
		"given_name"))
	suite.Require().NoError(err)
	defer suite.deleteIssuer(issuerID)

	handle := "import_vp_trust_" + suffix
	id, err := testutils.CreatePresentationDefinition(testutils.PresentationDefinition{
		Handle:          handle,
		OUID:            ouID,
		VCT:             "https://credentials.thunderid.local/ImportTrustedPresentation",
		Format:          "dc+sd-jwt",
		RequestedClaims: []string{"given_name", "family_name"},
		MandatoryClaims: []string{"given_name"},
		TrustedIssuers:  []string{issuerID},
	})
	suite.Require().NoError(err)
	defer func() {
		if err := testutils.DeletePresentationDefinition(id); err != nil {
			suite.T().Logf("failed to delete presentation definition %s: %v", id, err)
		}
	}()

	exported, err := suite.exportResources(exportRequest{PresentationDefinitions: []string{id}})
	suite.Require().NoError(err)
	suite.Contains(exported, issuerID, "the export must name the trusted issuer connection")
	suite.NotContains(exported, "BEGIN CERTIFICATE", "the export must not carry issuer certificates")

	suite.Require().NoError(testutils.DeletePresentationDefinition(id))
	suite.assertNotFound("/openid4vp/presentation-definitions/" + id)

	response, err := suite.importResources(testutils.ImportRequest{
		Content: exported,
		Options: testutils.ImportOptions{Upsert: true, ContinueOnError: true, Target: "runtime"},
	})
	suite.Require().NoError(err)
	suite.Require().Equalf(1, response.Summary.Imported, "import results: %+v", response.Results)
	suite.assertFound("/openid4vp/presentation-definitions/" + id)

	result, err := testutils.RunVPVerification(handle, wallet,
		map[string]any{"given_name": "Ada", "family_name": "Lovelace"})
	suite.Require().NoError(err)
	suite.Equalf("COMPLETED", result.Status.Status, "error=%q", result.Status.Error)
}

// TestCredentialIssuerConnectionRoundTrip exports a credential issuer connection, deletes it, imports the export,
// and verifies a credential against the restored connection: the export carries the trusted certificates.
func (suite *ImportExportFreshPackSuite) TestCredentialIssuerConnectionRoundTrip() {
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	ouID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: "import-vc-issuer-ou-" + suffix,
		Name:   "Import VC Issuer OU " + suffix,
	})
	suite.Require().NoError(err)
	defer func() {
		if err := testutils.DeleteOrganizationUnit(ouID); err != nil {
			suite.T().Logf("failed to delete credential issuer import OU %s: %v", ouID, err)
		}
	}()

	wallet, err := testutils.NewVPWallet()
	suite.Require().NoError(err)
	issuerID, err := testutils.CreateVCIssuerConnection(wallet.Connection("import-vc-issuer-"+suffix, ouID,
		"given_name"))
	suite.Require().NoError(err)
	defer func() {
		if err := testutils.DeleteVCIssuerConnection(issuerID); err != nil {
			suite.T().Logf("failed to delete credential issuer connection %s: %v", issuerID, err)
		}
	}()

	exported, err := suite.exportResources(exportRequest{Connections: []string{issuerID}})
	suite.Require().NoError(err)
	suite.Contains(exported, "type: vc-issuer")
	suite.Contains(exported, "credentialIssuer: "+wallet.Issuer())
	suite.Contains(exported, "subjectClaim: given_name")
	suite.Contains(exported, "BEGIN CERTIFICATE", "the export must carry the trusted certificates")

	suite.Require().NoError(testutils.DeleteVCIssuerConnection(issuerID))
	suite.assertNotFound("/connections/vc-issuer/" + issuerID)

	response, err := suite.importResources(testutils.ImportRequest{
		Content: exported,
		Options: testutils.ImportOptions{Upsert: true, ContinueOnError: true, Target: "runtime"},
	})
	suite.Require().NoError(err)
	suite.Require().Equalf(1, response.Summary.Imported, "import results: %+v", response.Results)
	suite.assertFound("/connections/vc-issuer/" + issuerID)

	handle := "import_vc_issuer_" + suffix
	id, err := testutils.CreatePresentationDefinition(testutils.PresentationDefinition{
		Handle:          handle,
		OUID:            ouID,
		VCT:             "https://credentials.thunderid.local/ImportIssuerPresentation",
		Format:          "dc+sd-jwt",
		RequestedClaims: []string{"given_name"},
		MandatoryClaims: []string{"given_name"},
		TrustedIssuers:  []string{issuerID},
	})
	suite.Require().NoError(err)
	defer func() {
		if err := testutils.DeletePresentationDefinition(id); err != nil {
			suite.T().Logf("failed to delete presentation definition %s: %v", id, err)
		}
	}()
	result, err := testutils.RunVPVerification(handle, wallet, map[string]any{"given_name": "Ada"})
	suite.Require().NoError(err)
	suite.Equalf("COMPLETED", result.Status.Status, "error=%q", result.Status.Error)
}

// TestImportRefusesChangingACredentialIssuerConnectionType verifies an import that names an existing credential
// issuer connection with another type is refused, in a dry run and when applied, and leaves the connection as it was.
func (suite *ImportExportFreshPackSuite) TestImportRefusesChangingACredentialIssuerConnectionType() {
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	ouID := suite.createVCImportOU("import-vc-type-ou-" + suffix)
	issuerID := suite.createIssuer("import-vc-type-"+suffix, ouID)
	defer suite.deleteIssuer(issuerID)

	document := fmt.Sprintf(`resource_type: connection
id: %s
type: google
name: import-vc-type-%s
ouId: %s
clientId: import-type-client
clientSecret: import-type-secret
redirectUri: https://localhost:3000/callback
`, issuerID, suffix, ouID)
	for _, dryRun := range []bool{true, false} {
		response, err := suite.importResources(testutils.ImportRequest{
			Content: document,
			DryRun:  dryRun,
			Options: testutils.ImportOptions{Upsert: true, ContinueOnError: true, Target: "runtime"},
		})
		suite.Require().NoError(err)
		suite.Require().Lenf(response.Results, 1, "dry run %t", dryRun)
		suite.Equalf("failed", response.Results[0].Status, "dry run %t", dryRun)
		suite.Equalf("IDP-1019", response.Results[0].Code, "dry run %t", dryRun)
	}
	suite.assertFound("/connections/vc-issuer/" + issuerID)
}

// TestImportAcceptsAnExpiredTrustedCertificate verifies an import carries a credential issuer connection whose
// trusted certificate has expired, which the management API refuses, since the connection already exists elsewhere.
func (suite *ImportExportFreshPackSuite) TestImportAcceptsAnExpiredTrustedCertificate() {
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	ouID := suite.createVCImportOU("import-vc-expired-ou-" + suffix)
	expired, err := testutils.NewSelfSignedCertificatePEM("Import Expired Root", time.Now().Add(-time.Hour))
	suite.Require().NoError(err)
	connection := testutils.VCIssuerConnection{
		Name:                "import-vc-expired-" + suffix,
		OUID:                ouID,
		CredentialIssuer:    "https://expired-issuer.thunderid.local",
		TrustedCertificates: []testutils.TrustedCertificate{{Name: "old", Certificate: expired}},
		SubjectClaim:        "national_id",
	}
	_, err = testutils.CreateVCIssuerConnection(connection)
	suite.Require().Error(err, "the management API must refuse an expired trusted certificate")

	// The connection ID column holds 36 characters.
	issuerID := "vc-expired-" + suffix
	response, err := suite.importResources(testutils.ImportRequest{
		Content: fmt.Sprintf(`resource_type: connection
id: %s
type: vc-issuer
name: %s
ouId: %s
credentialIssuer: %s
subjectClaim: %s
trustedCertificates:
  - name: old
    certificate: |
      %s
`, issuerID, connection.Name, ouID, connection.CredentialIssuer, connection.SubjectClaim,
			strings.ReplaceAll(strings.TrimSpace(expired), "\n", "\n      ")),
		Options: testutils.ImportOptions{Upsert: true, ContinueOnError: true, Target: "runtime"},
	})
	suite.Require().NoError(err)
	defer suite.deleteIssuer(issuerID)
	suite.Require().Equalf(1, response.Summary.Imported, "import results: %+v", response.Results)
	suite.assertFound("/connections/vc-issuer/" + issuerID)
}

// createVCImportOU creates an organization unit with the handle and deletes it when the test ends.
func (suite *ImportExportFreshPackSuite) createVCImportOU(handle string) string {
	ouID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{Handle: handle, Name: handle})
	suite.Require().NoError(err)
	suite.T().Cleanup(func() {
		if err := testutils.DeleteOrganizationUnit(ouID); err != nil {
			suite.T().Logf("failed to delete credential issuer import OU %s: %v", ouID, err)
		}
	})
	return ouID
}

// TestImportVCResourcesResolveOUHandle verifies runtime imports resolve a full
// ouHandle path before calling the VC management services.
func (suite *ImportExportFreshPackSuite) TestImportVCResourcesResolveOUHandle() {
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	ouID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: "import-vc-ou-" + suffix,
		Name:   "Import VC OU " + suffix,
	})
	suite.Require().NoError(err)
	defer func() {
		if err := testutils.DeleteOrganizationUnit(ouID); err != nil {
			suite.T().Logf("failed to delete VC import OU %s: %v", ouID, err)
		}
	}()
	issuerID := suite.createIssuer("import-vc-issuer-"+suffix, ouID)
	defer suite.deleteIssuer(issuerID)
	issuerYAML := trustedIssuersYAML(issuerID)

	credentialID := "import-vci-" + suffix
	presentationID := "import-vp-" + suffix
	validContent := fmt.Sprintf(`resource_type: credential_configuration
id: %s
handle: import-vci-%s
ouId: %s
vct: https://credentials.thunderid.local/ImportCredential
---
resource_type: presentation_definition
id: %s
handle: import-vp-%s
ouId: %s
vct: https://credentials.thunderid.local/ImportPresentation
`, credentialID, suffix, ouID, presentationID, suffix, ouID) + issuerYAML

	response, err := suite.importResources(testutils.ImportRequest{
		Content: validContent,
		Options: testutils.ImportOptions{Upsert: false, ContinueOnError: true, Target: "runtime"},
	})
	suite.Require().NoError(err)
	defer func() {
		if err := testutils.DeleteCredentialConfiguration(credentialID); err != nil {
			suite.T().Logf("failed to delete imported credential configuration %s: %v", credentialID, err)
		}
		if err := testutils.DeletePresentationDefinition(presentationID); err != nil {
			suite.T().Logf("failed to delete imported presentation definition %s: %v", presentationID, err)
		}
	}()
	suite.Equal(2, response.Summary.Imported)
	suite.Equal(0, response.Summary.Failed)
	suite.Len(response.Results, 2)
	for _, result := range response.Results {
		suite.Equal("success", result.Status)
		suite.Equal("create", result.Operation)
	}
	suite.assertFound("/openid4vci/credential-configurations/" + credentialID)
	suite.assertFound("/openid4vp/presentation-definitions/" + presentationID)

	takenIDContent := fmt.Sprintf(`resource_type: credential_configuration
id: %s
handle: import-vci-taken-id-%s
ouId: %s
vct: https://credentials.thunderid.local/ImportCredential
---
resource_type: presentation_definition
id: %s
handle: import-vp-taken-id-%s
ouId: %s
vct: https://credentials.thunderid.local/ImportPresentation
`, credentialID, suffix, ouID, presentationID, suffix, ouID) + issuerYAML
	response, err = suite.importResources(testutils.ImportRequest{
		Content: takenIDContent,
		Options: testutils.ImportOptions{Upsert: false, ContinueOnError: true, Target: "runtime"},
	})
	suite.Require().NoError(err)
	suite.Equal(0, response.Summary.Imported)
	suite.Equal(2, response.Summary.Failed)
	codes := make([]string, 0, len(response.Results))
	for _, result := range response.Results {
		suite.Equal("failed", result.Status)
		codes = append(codes, result.Code)
	}
	suite.ElementsMatch([]string{"VCI-2012", "VP-2017"}, codes)

	// The IDs of the declarative fixtures under resources/declarative_resources, which the composite
	// stores load: the database must not take an ID a declarative item holds.
	declaredIDContent := fmt.Sprintf(`resource_type: credential_configuration
id: decl-credential-config-1
handle: import-vci-declared-id-%s
ouId: %s
vct: https://credentials.thunderid.local/ImportCredential
---
resource_type: presentation_definition
id: decl-presentation-def-1
handle: import-vp-declared-id-%s
ouId: %s
vct: https://credentials.thunderid.local/ImportPresentation
`, suffix, ouID, suffix, ouID) + issuerYAML
	response, err = suite.importResources(testutils.ImportRequest{
		Content: declaredIDContent,
		Options: testutils.ImportOptions{Upsert: false, ContinueOnError: true, Target: "runtime"},
	})
	suite.Require().NoError(err)
	suite.Equal(0, response.Summary.Imported)
	suite.Equal(2, response.Summary.Failed)
	codes = codes[:0]
	for _, result := range response.Results {
		suite.Equal("failed", result.Status)
		codes = append(codes, result.Code)
	}
	suite.ElementsMatch([]string{"VCI-2012", "VP-2017"}, codes)

	updatedContent := fmt.Sprintf(`resource_type: credential_configuration
id: %s
handle: import-vci-%s
ouId: %s
name: Updated imported credential
vct: https://credentials.thunderid.local/ImportCredential
---
resource_type: presentation_definition
id: %s
handle: import-vp-%s
ouId: %s
name: Updated imported presentation
vct: https://credentials.thunderid.local/ImportPresentation
`, credentialID, suffix, ouID, presentationID, suffix, ouID) + issuerYAML
	response, err = suite.importResources(testutils.ImportRequest{
		Content: updatedContent,
		Options: testutils.ImportOptions{Upsert: true, ContinueOnError: true, Target: "runtime"},
	})
	suite.Require().NoError(err)
	suite.Equal(2, response.Summary.Imported)
	suite.Equal(0, response.Summary.Failed)
	for _, result := range response.Results {
		suite.Equal("success", result.Status)
		suite.Equal("update", result.Operation)
	}

	handleContent := fmt.Sprintf(`resource_type: credential_configuration
id: %s
handle: import-vci-with-handle-%s
ouHandle: import-vc-ou-%s
vct: https://credentials.thunderid.local/ImportCredential
---
resource_type: presentation_definition
id: %s
handle: import-vp-with-handle-%s
ouHandle: import-vc-ou-%s
vct: https://credentials.thunderid.local/ImportPresentation
`, credentialID, suffix, suffix, presentationID, suffix, suffix) + issuerYAML

	response, err = suite.importResources(testutils.ImportRequest{
		Content: handleContent,
		Options: testutils.ImportOptions{Upsert: true, ContinueOnError: true, Target: "runtime"},
	})
	suite.Require().NoError(err)
	suite.Equal(2, response.Summary.Imported)
	suite.Equal(0, response.Summary.Failed)
	suite.Len(response.Results, 2)
	for _, result := range response.Results {
		suite.Equal("success", result.Status)
		suite.Equal("update", result.Operation)
	}
}

func (suite *ImportExportFreshPackSuite) TestImportVCResourcesRejectInvalidOUHandle() {
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	issuerYAML := trustedIssuersYAML("unresolved-issuer")
	content := fmt.Sprintf(`resource_type: credential_configuration
id: vci-invalid-ou-%s
handle: import_vci_invalid_ou_%s
ouHandle: missing-import-ou-%s
vct: urn:import:invalid-ou
---
resource_type: presentation_definition
id: vp-invalid-ou-%s
handle: import_vp_invalid_ou_%s
ouHandle: missing-import-ou-%s
vct: urn:import:invalid-ou
`, suffix, suffix, suffix, suffix, suffix, suffix) + issuerYAML

	response, err := suite.importResources(testutils.ImportRequest{
		Content: content,
		Options: testutils.ImportOptions{ContinueOnError: true, Target: "runtime"},
	})
	suite.Require().NoError(err)
	suite.Equal(0, response.Summary.Imported)
	suite.Equal(2, response.Summary.Failed)
	suite.Len(response.Results, 2)
	for _, result := range response.Results {
		suite.Equal("failed", result.Status)
		suite.NotEmpty(result.Code)
	}
}

// TestImportPresentationDefinitionWithoutTrustedIssuers verifies an imported presentation definition
// that trusts no credential issuer is refused with VP-2016, like one created through the API.
func (suite *ImportExportFreshPackSuite) TestImportPresentationDefinitionWithoutTrustedIssuers() {
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	ouID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: "import-vp-untrusted-ou-" + suffix,
		Name:   "Import VP Untrusted OU " + suffix,
	})
	suite.Require().NoError(err)
	defer func() {
		if err := testutils.DeleteOrganizationUnit(ouID); err != nil {
			suite.T().Logf("failed to delete VP import OU %s: %v", ouID, err)
		}
	}()

	presentationID := "import-vp-untrusted-" + suffix
	response, err := suite.importResources(testutils.ImportRequest{
		Content: fmt.Sprintf(`resource_type: presentation_definition
id: %s
handle: import-vp-untrusted-%s
ouId: %s
vct: https://credentials.thunderid.local/ImportPresentation
`, presentationID, suffix, ouID),
		Options: testutils.ImportOptions{ContinueOnError: true, Target: "runtime"},
	})
	suite.Require().NoError(err)
	suite.Equal(0, response.Summary.Imported)
	suite.Equal(1, response.Summary.Failed)
	suite.Require().Len(response.Results, 1)
	suite.Equal("failed", response.Results[0].Status)
	suite.Equal("VP-2016", response.Results[0].Code)
	suite.assertNotFound("/openid4vp/presentation-definitions/" + presentationID)
}

// trustedIssuersYAML is a top-level trustedIssuers block that trusts the connection.
func trustedIssuersYAML(issuerID string) string {
	return "trustedIssuers:\n  - " + issuerID + "\n"
}

// createIssuer creates a credential issuer connection in the organization unit and returns its ID. The caller
// defers deleting it after the definitions that trust it and before the organization unit.
func (suite *ImportExportFreshPackSuite) createIssuer(name, ouID string) string {
	id, err := testutils.CreateTestVCIssuerConnection(name, ouID)
	suite.Require().NoError(err)
	return id
}

func (suite *ImportExportFreshPackSuite) deleteIssuer(id string) {
	if err := testutils.DeleteVCIssuerConnection(id); err != nil {
		suite.T().Logf("failed to delete credential issuer connection %s: %v", id, err)
	}
}

func (suite *ImportExportFreshPackSuite) exportResources(reqBody exportRequest) (string, error) {
	return postExport(reqBody)
}

// postExport sends an export request to the server and returns the exported YAML.
func postExport(reqBody exportRequest) (string, error) {
	payload, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("failed to marshal export request: %w", err)
	}

	req, err := http.NewRequest(
		http.MethodPost,
		testutils.TestServerURL+"/export",
		bytes.NewReader(payload),
	)
	if err != nil {
		return "", fmt.Errorf("failed to create export request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/x-yaml")

	resp, err := testutils.GetHTTPClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to send export request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read export response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("export request failed with status %d: %s", resp.StatusCode, string(body))
	}

	var exportResp struct {
		Resources string       `json:"resources"`
		Files     []exportFile `json:"files"`
	}
	if err := json.Unmarshal(body, &exportResp); err != nil {
		return "", fmt.Errorf("failed to parse export response: %w", err)
	}

	if exportResp.Resources != "" {
		return exportResp.Resources, nil
	}

	if len(exportResp.Files) > 0 {
		combined := ""
		for i, file := range exportResp.Files {
			if i > 0 {
				combined += "\n---\n"
			}
			combined += "# File: " + file.FileName + "\n" + file.Content
		}
		return combined, nil
	}

	return "", fmt.Errorf("export response does not contain resources or files")
}

func (suite *ImportExportFreshPackSuite) importResources(
	reqBody testutils.ImportRequest) (*testutils.ImportResponse, error) {
	return postImport(reqBody)
}

// postImport sends an import request to the server and returns the parsed report.
func postImport(reqBody testutils.ImportRequest) (*testutils.ImportResponse, error) {
	payload, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal import request: %w", err)
	}

	req, err := http.NewRequest(
		http.MethodPost,
		testutils.TestServerURL+"/import",
		bytes.NewReader(payload),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create import request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	// A deployment pipeline imports into a data plane with the management API key, which is what lets
	// the import create root organization units.
	resp, err := testutils.GetManagementAPIKeyHTTPClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to send import request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read import response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("import request failed with status %d: %s", resp.StatusCode, string(body))
	}

	var parsed testutils.ImportResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("failed to parse import response: %w", err)
	}

	return &parsed, nil
}

// createTheme imports a theme with the management API key and returns its id.
func (suite *ImportExportFreshPackSuite) createTheme(request createThemeRequest) (string, error) {
	return testutils.ImportResource("theme", request, false)
}

// createLayout imports a layout with the management API key and returns its id.
func (suite *ImportExportFreshPackSuite) createLayout(request createLayoutRequest) (string, error) {
	return testutils.ImportResource("layout", request, false)
}

func (suite *ImportExportFreshPackSuite) assertFound(path string) {
	req, err := http.NewRequest(http.MethodGet, testutils.TestServerURL+path, nil)
	suite.Require().NoError(err)

	resp, err := testutils.GetHTTPClient().Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusOK, resp.StatusCode, "expected resource at %s", path)
}

func (suite *ImportExportFreshPackSuite) assertNotFound(path string) {
	req, err := http.NewRequest(http.MethodGet, testutils.TestServerURL+path, nil)
	suite.Require().NoError(err)

	resp, err := testutils.GetHTTPClient().Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusNotFound, resp.StatusCode, "expected resource to be absent at %s", path)
}

// flowExecutorInputs returns the inputs of a flow node's executor, as the flow API reports them.
func (suite *ImportExportFreshPackSuite) flowExecutorInputs(flowID, nodeID string) []map[string]interface{} {
	req, err := http.NewRequest(http.MethodGet, testutils.TestServerURL+"/flows/"+flowID, nil)
	suite.Require().NoError(err)

	resp, err := testutils.GetHTTPClient().Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()
	suite.Require().Equal(http.StatusOK, resp.StatusCode)

	var flow struct {
		Nodes []struct {
			ID       string `json:"id"`
			Executor *struct {
				Inputs []map[string]interface{} `json:"inputs"`
			} `json:"executor"`
		} `json:"nodes"`
	}
	suite.Require().NoError(json.NewDecoder(resp.Body).Decode(&flow))

	for _, node := range flow.Nodes {
		if node.ID == nodeID && node.Executor != nil {
			return node.Executor.Inputs
		}
	}
	return nil
}

func (suite *ImportExportFreshPackSuite) resetToFreshPack() error {
	testutils.StopServer()

	if err := testutils.RunInitScript(testutils.GetZipFilePattern()); err != nil {
		return fmt.Errorf("failed to run init script: %w", err)
	}

	if err := testutils.RunSetupScript(); err != nil {
		return fmt.Errorf("failed to run setup script: %w", err)
	}

	if err := testutils.RestartServer(); err != nil {
		return fmt.Errorf("failed to restart server: %w", err)
	}

	if err := testutils.ObtainAdminAccessToken(); err != nil {
		return fmt.Errorf("failed to re-obtain admin token: %w", err)
	}

	return nil
}

// TestImportVCResourcesPreferOUID verifies an explicit ouId wins when an
// import document also contains an ouHandle.
func (suite *ImportExportFreshPackSuite) TestImportVCResourcesPreferOUID() {
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	firstOU, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: "import-vc-primary-ou-" + suffix,
		Name:   "Import VC Primary OU " + suffix,
	})
	suite.Require().NoError(err)
	defer func() {
		if err := testutils.DeleteOrganizationUnit(firstOU); err != nil {
			suite.T().Logf("failed to delete primary VC import OU %s: %v", firstOU, err)
		}
	}()

	secondOU, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: "import-vc-secondary-ou-" + suffix,
		Name:   "Import VC Secondary OU " + suffix,
	})
	suite.Require().NoError(err)
	defer func() {
		if err := testutils.DeleteOrganizationUnit(secondOU); err != nil {
			suite.T().Logf("failed to delete secondary VC import OU %s: %v", secondOU, err)
		}
	}()
	issuerID := suite.createIssuer("import-vc-prefer-issuer-"+suffix, firstOU)
	defer suite.deleteIssuer(issuerID)
	issuerYAML := trustedIssuersYAML(issuerID)

	credentialID := "vci-prefer-" + suffix
	presentationID := "vp-prefer-" + suffix
	content := fmt.Sprintf(`resource_type: credential_configuration
id: %s
handle: import_vci_prefer_id_%s
ouId: %s
ouHandle: import-vc-secondary-ou-%s
format: dc+sd-jwt
vct: urn:import:prefer-id
claims:
  - name: email
---
resource_type: presentation_definition
id: %s
handle: import_vp_prefer_id_%s
ouId: %s
ouHandle: import-vc-secondary-ou-%s
format: dc+sd-jwt
vct: urn:import:prefer-id
requestedClaims:
  - email
`, credentialID, suffix, firstOU, suffix, presentationID, suffix, firstOU, suffix) + issuerYAML

	response, err := suite.importResources(testutils.ImportRequest{
		Content: content,
		Options: testutils.ImportOptions{ContinueOnError: true, Target: "runtime"},
	})
	suite.Require().NoError(err)
	suite.Equal(2, response.Summary.Imported)
	suite.Equal(0, response.Summary.Failed)

	suite.assertFound("/openid4vci/credential-configurations/" + credentialID)
	suite.assertFound("/openid4vp/presentation-definitions/" + presentationID)
	defer func() {
		if err := testutils.DeleteCredentialConfiguration(credentialID); err != nil {
			suite.T().Logf("failed to delete imported credential configuration %s: %v", credentialID, err)
		}
		if err := testutils.DeletePresentationDefinition(presentationID); err != nil {
			suite.T().Logf("failed to delete imported presentation definition %s: %v", presentationID, err)
		}
	}()
}

// groupRoleExportRequest is a superset export request that includes groups and roles.
type groupRoleExportRequest struct {
	Groups          []string `json:"groups,omitempty"`
	Roles           []string `json:"roles,omitempty"`
	ResourceServers []string `json:"resourceServers,omitempty"`
}

// resourceItem is a minimal representation of a resource returned by the list endpoint.
type resourceItem struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Handle string `json:"handle"`
}

// GroupRoleResourceImportExportSuite tests export and import of groups, roles, and resource
// servers including the features introduced in commits 7c9ff551 and 97672e591:
//   - Group export (with members) via the group exporter
//   - Group import with members (AddGroupMembers called on create and update paths)
//   - Role import with assignments (Assignments forwarded on create; AddAssignments on update)
//   - Resource server import with nested resources (parent resolved via handle map)
type GroupRoleResourceImportExportSuite struct {
	suite.Suite
	ouID         string
	userTypeID   string
	userID       string
	handleSuffix string
}

func TestGroupRoleResourceImportExportSuite(t *testing.T) {
	suite.Run(t, new(GroupRoleResourceImportExportSuite))
}

func (s *GroupRoleResourceImportExportSuite) SetupSuite() {
	s.handleSuffix = fmt.Sprintf("%d", time.Now().UnixNano())

	ouID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle:      "grr-ie-ou-" + s.handleSuffix,
		Name:        "GRR Import Export OU " + s.handleSuffix,
		Description: "OU for group/role/resource import-export tests",
		Parent:      nil,
	})
	s.Require().NoError(err)
	s.ouID = ouID

	userTypeID, err := testutils.CreateUserType(testutils.UserType{
		Handle:      "grr-person-" + s.handleSuffix,
		DisplayName: "Grr Person",
		OUID:        s.ouID,
		Schema: map[string]interface{}{
			"email": map[string]interface{}{
				"type": "string",
			},
			"password": map[string]interface{}{
				"type":       "string",
				"credential": true,
			},
		},
	})
	s.Require().NoError(err)
	s.userTypeID = userTypeID

	userID, err := testutils.CreateUser(testutils.User{
		Type: "grr-person-" + s.handleSuffix,
		OUID: s.ouID,
		Attributes: json.RawMessage(`{
			"email": "grr-test-` + s.handleSuffix + `@example.com",
			"password": "TestPassword123!"
		}`),
	})
	s.Require().NoError(err)
	s.userID = userID
}

func (s *GroupRoleResourceImportExportSuite) TearDownSuite() {
	if s.userID != "" {
		_ = testutils.DeleteUser(s.userID)
	}
	if s.userTypeID != "" {
		_ = testutils.DeleteUserType(s.userTypeID)
	}
	if s.ouID != "" {
		_ = testutils.DeleteOrganizationUnit(s.ouID)
	}
}

// TestGroupExportIncludesMembers creates a group with a member, exports it,
// and verifies the exported YAML contains the group fields and member data.
func (s *GroupRoleResourceImportExportSuite) TestGroupExportIncludesMembers() {
	groupID, err := testutils.CreateGroup(testutils.Group{
		Name:        "Export Members Group " + s.handleSuffix,
		Description: "Group with a member for export test",
		OUID:        s.ouID,
	})
	s.Require().NoError(err)
	defer testutils.DeleteGroup(groupID)

	// Add a member to the group
	s.Require().NoError(s.addGroupMember(groupID, s.userID, "user"))

	// Export this group
	yamlContent, err := s.exportGroups([]string{groupID})
	s.Require().NoError(err)
	s.Require().NotEmpty(yamlContent)

	// Verify exported YAML contains expected group fields
	s.Assert().Contains(yamlContent, "name: Export Members Group "+s.handleSuffix)
	s.Assert().Contains(yamlContent, "ouId: "+s.ouID)
	s.Assert().Contains(yamlContent, "members:")
	s.Assert().Contains(yamlContent, "id: "+s.userID)
	s.Assert().Contains(yamlContent, "type: user")
}

// TestGroupExportNoMembers verifies that a group without members is exported without
// a members field (omitempty).
func (s *GroupRoleResourceImportExportSuite) TestGroupExportNoMembers() {
	groupID, err := testutils.CreateGroup(testutils.Group{
		Name:        "Export No Members Group " + s.handleSuffix,
		Description: "Group without members for export test",
		OUID:        s.ouID,
	})
	s.Require().NoError(err)
	defer testutils.DeleteGroup(groupID)

	yamlContent, err := s.exportGroups([]string{groupID})
	s.Require().NoError(err)
	s.Require().NotEmpty(yamlContent)

	s.Assert().Contains(yamlContent, "name: Export No Members Group "+s.handleSuffix)
	// Members should be omitted when empty
	s.Assert().NotContains(yamlContent, "members:")
}

// TestGroupExportMultipleGroups verifies that multiple groups are all included in a
// single export response.
func (s *GroupRoleResourceImportExportSuite) TestGroupExportMultipleGroups() {
	groupID1, err := testutils.CreateGroup(testutils.Group{
		Name: "Multi Group 1 " + s.handleSuffix,
		OUID: s.ouID,
	})
	s.Require().NoError(err)
	defer testutils.DeleteGroup(groupID1)

	groupID2, err := testutils.CreateGroup(testutils.Group{
		Name: "Multi Group 2 " + s.handleSuffix,
		OUID: s.ouID,
	})
	s.Require().NoError(err)
	defer testutils.DeleteGroup(groupID2)

	yamlContent, err := s.exportGroups([]string{groupID1, groupID2})
	s.Require().NoError(err)
	s.Require().NotEmpty(yamlContent)

	s.Assert().Contains(yamlContent, "name: Multi Group 1 "+s.handleSuffix)
	s.Assert().Contains(yamlContent, "name: Multi Group 2 "+s.handleSuffix)
}

// TestImportGroupWithMembers imports a group YAML containing members and verifies
// the group is created and members are attached.
func (s *GroupRoleResourceImportExportSuite) TestImportGroupWithMembers() {
	groupName := "Import Members Group " + s.handleSuffix

	yamlContent := fmt.Sprintf(`resource_type: group
name: %s
description: Imported group with a member
ouId: %s
members:
  - id: %s
    type: user
`, groupName, s.ouID, s.userID)

	resp, err := s.importResources(testutils.ImportRequest{
		Content: yamlContent,
		Options: testutils.ImportOptions{
			Upsert:          false,
			ContinueOnError: false,
			Target:          "runtime",
		},
	})
	s.Require().NoError(err)
	s.Require().NotNil(resp)
	s.Require().Equal(1, resp.Summary.TotalDocuments)
	s.Require().Equal(1, resp.Summary.Imported)
	s.Require().Equal(0, resp.Summary.Failed)

	result := resp.Results[0]
	s.Equal("success", result.Status)
	s.Equal("create", result.Operation)
	s.NotEmpty(result.ResourceID)

	defer testutils.DeleteGroup(result.ResourceID)

	// Verify members were added
	members, err := testutils.GetGroupMembers(result.ResourceID)
	s.Require().NoError(err)
	s.Require().Len(members, 1)
	s.Equal(s.userID, members[0].ID)
	s.Equal("user", members[0].Type)
}

// TestImportGroupWithoutMembers imports a group YAML without members and verifies
// the group is created successfully with no members.
func (s *GroupRoleResourceImportExportSuite) TestImportGroupWithoutMembers() {
	groupName := "Import No Members Group " + s.handleSuffix

	yamlContent := fmt.Sprintf(`resource_type: group
name: %s
description: Imported group without members
ouId: %s
`, groupName, s.ouID)

	resp, err := s.importResources(testutils.ImportRequest{
		Content: yamlContent,
		Options: testutils.ImportOptions{
			Upsert:          false,
			ContinueOnError: false,
			Target:          "runtime",
		},
	})
	s.Require().NoError(err)
	s.Require().NotNil(resp)
	s.Equal(1, resp.Summary.Imported)
	s.Equal(0, resp.Summary.Failed)

	result := resp.Results[0]
	s.Equal("success", result.Status)
	s.Equal("create", result.Operation)

	defer testutils.DeleteGroup(result.ResourceID)

	members, err := testutils.GetGroupMembers(result.ResourceID)
	s.Require().NoError(err)
	s.Empty(members)
}

// TestImportGroupUpsertUpdateWithMembers imports a group with a known ID twice (upsert).
// The first import creates it; the second import updates it and should attach members.
func (s *GroupRoleResourceImportExportSuite) TestImportGroupUpsertUpdateWithMembers() {
	groupID, err := testutils.CreateGroup(testutils.Group{
		Name: "Upsert Members Group " + s.handleSuffix,
		OUID: s.ouID,
	})
	s.Require().NoError(err)
	defer testutils.DeleteGroup(groupID)

	// Second import (update path) with the same ID and members
	yamlContent := fmt.Sprintf(`resource_type: group
id: %s
name: Upsert Members Group %s
description: Updated via import
ouId: %s
members:
  - id: %s
    type: user
`, groupID, s.handleSuffix, s.ouID, s.userID)

	resp, err := s.importResources(testutils.ImportRequest{
		Content: yamlContent,
		Options: testutils.ImportOptions{
			Upsert:          true,
			ContinueOnError: false,
			Target:          "runtime",
		},
	})
	s.Require().NoError(err)
	s.Require().NotNil(resp)
	s.Equal(1, resp.Summary.Imported)
	s.Equal(0, resp.Summary.Failed)

	result := resp.Results[0]
	s.Equal("success", result.Status)
	s.Equal("update", result.Operation)
	s.Equal(groupID, result.ResourceID)

	// Verify members were added on the update path
	members, err := testutils.GetGroupMembers(groupID)
	s.Require().NoError(err)
	s.Require().Len(members, 1)
	s.Equal(s.userID, members[0].ID)
}

// TestImportRoleWithAssignmentsCreate imports a new role with group assignments and
// verifies assignments are attached after creation.
func (s *GroupRoleResourceImportExportSuite) TestImportRoleWithAssignmentsCreate() {
	// Create a group to assign
	groupID, err := testutils.CreateGroup(testutils.Group{
		Name: "Role Assignment Group " + s.handleSuffix,
		OUID: s.ouID,
	})
	s.Require().NoError(err)
	defer testutils.DeleteGroup(groupID)

	roleName := "Import Role With Assignments " + s.handleSuffix

	yamlContent := fmt.Sprintf(`resource_type: role
name: %s
description: Imported role with group assignment
ouId: %s
permissions: []
assignments:
  - id: %s
    type: group
`, roleName, s.ouID, groupID)

	resp, err := s.importResources(testutils.ImportRequest{
		Content: yamlContent,
		Options: testutils.ImportOptions{
			Upsert:          false,
			ContinueOnError: false,
			Target:          "runtime",
		},
	})
	s.Require().NoError(err)
	s.Require().NotNil(resp)
	s.Equal(1, resp.Summary.Imported)
	s.Equal(0, resp.Summary.Failed)

	result := resp.Results[0]
	s.Equal("success", result.Status)
	s.Equal("create", result.Operation)
	s.NotEmpty(result.ResourceID)

	defer testutils.DeleteRole(result.ResourceID)

	// Verify the group assignment was applied
	assignments, err := testutils.GetRoleAssignments(result.ResourceID)
	s.Require().NoError(err)
	found := false
	for _, a := range assignments {
		if a.ID == groupID && a.Type == "group" {
			found = true
			break
		}
	}
	s.True(found, "expected group %s to be assigned to the imported role", groupID)
}

// TestImportRoleWithAssignmentsUpdate imports a role that already exists (upsert update path)
// with assignments and verifies AddAssignments is called.
func (s *GroupRoleResourceImportExportSuite) TestImportRoleWithAssignmentsUpdate() {
	// Create the role and group first
	groupID, err := testutils.CreateGroup(testutils.Group{
		Name: "Role Upsert Group " + s.handleSuffix,
		OUID: s.ouID,
	})
	s.Require().NoError(err)
	defer testutils.DeleteGroup(groupID)

	roleID, err := testutils.CreateRole(testutils.Role{
		Name: "Upsert Role " + s.handleSuffix,
		OUID: s.ouID,
	})
	s.Require().NoError(err)
	defer testutils.DeleteRole(roleID)

	yamlContent := fmt.Sprintf(`resource_type: role
id: %s
name: Upsert Role %s
description: Updated via import with assignment
ouId: %s
permissions: []
assignments:
  - id: %s
    type: group
`, roleID, s.handleSuffix, s.ouID, groupID)

	resp, err := s.importResources(testutils.ImportRequest{
		Content: yamlContent,
		Options: testutils.ImportOptions{
			Upsert:          true,
			ContinueOnError: false,
			Target:          "runtime",
		},
	})
	s.Require().NoError(err)
	s.Require().NotNil(resp)
	s.Equal(1, resp.Summary.Imported)
	s.Equal(0, resp.Summary.Failed)

	result := resp.Results[0]
	s.Equal("success", result.Status)
	s.Equal("update", result.Operation)
	s.Equal(roleID, result.ResourceID)

	// Verify the assignment was added on the update path
	assignments, err := testutils.GetRoleAssignments(roleID)
	s.Require().NoError(err)
	found := false
	for _, a := range assignments {
		if a.ID == groupID && a.Type == "group" {
			found = true
			break
		}
	}
	s.True(found, "expected group assignment to be present after upsert-update import")
}

// TestImportRoleNoAssignments imports a role without assignments and verifies it succeeds
// with an empty assignment list.
func (s *GroupRoleResourceImportExportSuite) TestImportRoleNoAssignments() {
	roleName := "Import Role No Assignments " + s.handleSuffix

	yamlContent := fmt.Sprintf(`resource_type: role
name: %s
description: Imported role without assignments
ouId: %s
permissions: []
`, roleName, s.ouID)

	resp, err := s.importResources(testutils.ImportRequest{
		Content: yamlContent,
		Options: testutils.ImportOptions{
			Upsert:          false,
			ContinueOnError: false,
			Target:          "runtime",
		},
	})
	s.Require().NoError(err)
	s.Require().NotNil(resp)
	s.Equal(1, resp.Summary.Imported)
	s.Equal(0, resp.Summary.Failed)

	result := resp.Results[0]
	s.Equal("success", result.Status)
	s.Equal("create", result.Operation)

	defer testutils.DeleteRole(result.ResourceID)

	assignments, err := testutils.GetRoleAssignments(result.ResourceID)
	s.Require().NoError(err)
	s.Empty(assignments)
}

// TestImportResourceServerWithNestedResources imports a resource server that has a
// parent-child resource hierarchy. Verifies the child resource is created with the
// correct parent (resolved via the handle map) and actions are attached.
func (s *GroupRoleResourceImportExportSuite) TestImportResourceServerWithNestedResources() {
	identifier := "nested-rs-" + s.handleSuffix

	yamlContent := fmt.Sprintf(`resource_type: resource_server
name: Nested Resource Server %s
description: Resource server with nested resources
identifier: %s
ouId: %s
delimiter: ":"
resources:
  - name: Parent Resource
    handle: parent-%s
    description: A top-level resource
    actions:
      - name: Read Parent
        handle: read-parent
  - name: Child Resource
    handle: child-%s
    parent: parent-%s
    description: A child of the parent resource
    actions:
      - name: Read Child
        handle: read-child
`, s.handleSuffix, identifier, s.ouID,
		s.handleSuffix, s.handleSuffix, s.handleSuffix)

	resp, err := s.importResources(testutils.ImportRequest{
		Content: yamlContent,
		Options: testutils.ImportOptions{
			Upsert:          false,
			ContinueOnError: false,
			Target:          "runtime",
		},
	})
	s.Require().NoError(err)
	s.Require().NotNil(resp)
	s.Equal(1, resp.Summary.TotalDocuments)
	s.Equal(1, resp.Summary.Imported)
	s.Equal(0, resp.Summary.Failed)

	result := resp.Results[0]
	s.Equal("success", result.Status)
	s.Equal("create", result.Operation)
	s.NotEmpty(result.ResourceID)

	defer testutils.DeleteResourceServer(result.ResourceID)

	rsID := result.ResourceID

	// Retrieve resources and verify parent-child relationship
	topLevelResources, err := s.getResourcesForServer(rsID, "")
	s.Require().NoError(err)
	s.Require().Len(topLevelResources, 1, "expected one top-level resource")

	parentResource := topLevelResources[0]
	s.Equal("Parent Resource", parentResource.Name)
	s.Equal("parent-"+s.handleSuffix, parentResource.Handle)

	childResources, err := s.getResourcesForServer(rsID, parentResource.ID)
	s.Require().NoError(err)
	s.Require().Len(childResources, 1, "expected one child resource under parent")

	childResource := childResources[0]
	s.Equal("Child Resource", childResource.Name)
	s.Equal("child-"+s.handleSuffix, childResource.Handle)
}

// TestImportMCPResourceServerRequiresURLIdentifier imports an MCP resource server whose identifier is
// not an http or https URL, which the import rejects, and then the same server with a URL identifier.
func (s *GroupRoleResourceImportExportSuite) TestImportMCPResourceServerRequiresURLIdentifier() {
	buildYAML := func(identifier string) string {
		return fmt.Sprintf(`resource_type: resource_server
name: Import MCP Server %s
identifier: %s
type: MCP
ouId: %s
delimiter: ":"
`, s.handleSuffix, identifier, s.ouID)
	}
	options := testutils.ImportOptions{ContinueOnError: true, Target: "runtime"}

	resp, err := s.importResources(testutils.ImportRequest{Content: buildYAML("my-mcp-server"), Options: options})
	s.Require().NoError(err)
	s.Equal(0, resp.Summary.Imported)
	s.Equal(1, resp.Summary.Failed)
	s.Require().Len(resp.Results, 1)
	s.Equal("failed", resp.Results[0].Status)
	s.Equal("RES-1024", resp.Results[0].Code)

	resp, err = s.importResources(testutils.ImportRequest{
		Content: buildYAML("https://import-mcp-" + s.handleSuffix + ".example.com/mcp"),
		Options: options,
	})
	s.Require().NoError(err)
	s.Equal(1, resp.Summary.Imported)
	s.Equal(0, resp.Summary.Failed)
	s.Require().Len(resp.Results, 1)
	s.NotEmpty(resp.Results[0].ResourceID)
	_ = testutils.DeleteResourceServer(resp.Results[0].ResourceID)
}

// TestImportResourceServerUpsertNestedResources re-imports a resource server that
// already exists (upsert path). The nested resources also already exist so conflict
// recovery must use the scoped parent ID when looking up the existing child resource.
func (s *GroupRoleResourceImportExportSuite) TestImportResourceServerUpsertNestedResources() {
	identifier := "upsert-rs-" + s.handleSuffix

	// readDescription marks the parent's Read action; the upsert changes it, as a deploy does.
	buildYAML := func(id, readDescription string) string {
		idLine := ""
		if id != "" {
			idLine = "id: " + id + "\n"
		}
		return fmt.Sprintf(`resource_type: resource_server
%sname: Upsert Resource Server %s
description: Resource server for upsert test
identifier: %s
ouId: %s
delimiter: ":"
resources:
  - name: Upsert Parent
    handle: upsert-parent-%s
    actions:
      - name: Read
        handle: read
        description: %s
  - name: Upsert Child
    handle: upsert-child-%s
    parent: upsert-parent-%s
    actions:
      - name: Write
        handle: write
`, idLine, s.handleSuffix, identifier, s.ouID,
			s.handleSuffix, readDescription, s.handleSuffix, s.handleSuffix)
	}

	// First import — creates the resource server and resources (no id in YAML).
	resp, err := s.importResources(testutils.ImportRequest{
		Content: buildYAML("", "Reads the parent"),
		Options: testutils.ImportOptions{
			Upsert:          false,
			ContinueOnError: false,
			Target:          "runtime",
		},
	})
	s.Require().NoError(err)
	s.Equal(1, resp.Summary.Imported)
	s.Equal(0, resp.Summary.Failed)
	rsID := resp.Results[0].ResourceID
	defer testutils.DeleteResourceServer(rsID)

	// Second import (upsert) — include the ID so the upsert path triggers an update.
	resp2, err := s.importResources(testutils.ImportRequest{
		Content: buildYAML(rsID, "Reads the parent resource"),
		Options: testutils.ImportOptions{
			Upsert:          true,
			ContinueOnError: false,
			Target:          "runtime",
		},
	})
	s.Require().NoError(err)
	s.Require().NotNil(resp2)
	s.Equal(1, resp2.Summary.Imported)
	s.Equal(0, resp2.Summary.Failed)

	result := resp2.Results[0]
	s.Equal("success", result.Status)

	// Parent and child resources must still exist under the server
	topLevel, err := s.getResourcesForServer(rsID, "")
	s.Require().NoError(err)
	s.Require().Len(topLevel, 1)
	s.Equal("Upsert Parent", topLevel[0].Name)

	children, err := s.getResourcesForServer(rsID, topLevel[0].ID)
	s.Require().NoError(err)
	s.Require().Len(children, 1)
	s.Equal("Upsert Child", children[0].Name)

	// The upsert gives the existing Read action the document's description.
	actions, err := s.getActionsForResource(rsID, topLevel[0].ID)
	s.Require().NoError(err)
	s.Require().Len(actions, 1)
	s.Equal("read", actions[0].Handle)
	s.Equal("Reads the parent resource", actions[0].Description)
}

func (s *GroupRoleResourceImportExportSuite) importResources(reqBody testutils.ImportRequest) (*testutils.ImportResponse, error) {
	payload, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal import request: %w", err)
	}

	req, err := http.NewRequest(http.MethodPost, testutils.TestServerURL+"/import", bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("failed to create import request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	// A deployment pipeline imports into a data plane with the management API key, which is what lets
	// the import create root organization units.
	resp, err := testutils.GetManagementAPIKeyHTTPClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to send import request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read import response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("import request failed with status %d: %s", resp.StatusCode, string(body))
	}

	var parsed testutils.ImportResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("failed to parse import response: %w", err)
	}

	return &parsed, nil
}

func (s *GroupRoleResourceImportExportSuite) exportGroups(groupIDs []string) (string, error) {
	reqBody := groupRoleExportRequest{
		Groups: groupIDs,
	}

	payload, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("failed to marshal export request: %w", err)
	}

	req, err := http.NewRequest(http.MethodPost, testutils.TestServerURL+"/export", bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("failed to create export request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := testutils.GetHTTPClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to send export request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read export response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("export request failed with status %d: %s", resp.StatusCode, string(body))
	}

	var exportResp struct {
		Resources string `json:"resources"`
	}
	if err := json.Unmarshal(body, &exportResp); err != nil {
		return "", fmt.Errorf("failed to parse export response: %w", err)
	}

	return exportResp.Resources, nil
}

// addGroupMember adds a single member to a group via the members API.
func (s *GroupRoleResourceImportExportSuite) addGroupMember(groupID, memberID, memberType string) error {
	reqBody := map[string]interface{}{
		"members": []map[string]interface{}{
			{"id": memberID, "type": memberType},
		},
	}

	payload, err := json.Marshal(reqBody)
	if err != nil {
		return fmt.Errorf("failed to marshal add members request: %w", err)
	}

	req, err := http.NewRequest(
		http.MethodPost,
		testutils.TestServerURL+"/groups/"+groupID+"/members/add",
		bytes.NewReader(payload),
	)
	if err != nil {
		return fmt.Errorf("failed to create add members request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := testutils.GetHTTPClient().Do(req)
	if err != nil {
		return fmt.Errorf("failed to add group member: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusNoContent {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("add group member failed with status %d: %s", resp.StatusCode, string(body))
	}

	return nil
}

// getResourcesForServer lists resources under a resource server, optionally scoped to a parent.
func (s *GroupRoleResourceImportExportSuite) getActionsForResource(
	serverID, resourceID string,
) ([]testutils.Action, error) {
	req, err := http.NewRequest(http.MethodGet,
		testutils.TestServerURL+"/resource-servers/"+serverID+"/resources/"+resourceID+"/actions", nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create action list request: %w", err)
	}

	resp, err := testutils.GetHTTPClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to list actions: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read action list response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("list actions failed with status %d: %s", resp.StatusCode, string(body))
	}

	var listResp struct {
		Actions []testutils.Action `json:"actions"`
	}
	if err := json.Unmarshal(body, &listResp); err != nil {
		return nil, fmt.Errorf("failed to parse action list response: %w", err)
	}
	return listResp.Actions, nil
}

func (s *GroupRoleResourceImportExportSuite) getResourcesForServer(serverID, parentID string) ([]resourceItem, error) {
	url := testutils.TestServerURL + "/resource-servers/" + serverID + "/resources"
	if parentID != "" {
		url += "?parentId=" + parentID
	}

	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create resource list request: %w", err)
	}

	resp, err := testutils.GetHTTPClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to list resources: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read resource list response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("list resources failed with status %d: %s", resp.StatusCode, string(body))
	}

	var listResp struct {
		Resources []resourceItem `json:"resources"`
	}
	if err := json.Unmarshal(body, &listResp); err != nil {
		return nil, fmt.Errorf("failed to parse resource list response: %w", err)
	}

	return listResp.Resources, nil
}
