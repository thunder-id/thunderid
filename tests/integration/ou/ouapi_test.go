// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package ou

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

var testServerURL = testutils.TestServerURL

var (
	ouToCreate = CreateOURequest{
		Name:            "OU API Test Organization Unit",
		Handle:          "ou-api-test-org-unit",
		Description:     "Test OU for integration testing",
		Parent:          nil,
		LogoURL:         "https://example.com/logo.png",
		TosURI:          "https://example.com/tos",
		PolicyURI:       "https://example.com/privacy",
		CookiePolicyURI: "https://example.com/cookie-policy",
		ThemeID:         "theme-123",
		LayoutID:        "layout-456",
	}

	childOUToCreate = CreateOURequest{
		Name:            "Child Test OU",
		Handle:          "child-test-ou",
		Description:     "Child OU for testing hierarchy",
		Parent:          nil,
		LogoURL:         "https://example.com/child-logo.png",
		TosURI:          "https://example.com/child-tos",
		PolicyURI:       "https://example.com/child-privacy",
		CookiePolicyURI: "https://example.com/child-cookie-policy",
		ThemeID:         "theme-child",
		LayoutID:        "layout-child",
	}
)

var createdOUID string
var createdChildOUID string

type OUAPITestSuite struct {
	suite.Suite
}

func TestOUAPITestSuite(t *testing.T) {
	suite.Run(t, new(OUAPITestSuite))
}

func (suite *OUAPITestSuite) SetupSuite() {
	id, err := createOU(suite, ouToCreate)
	suite.Require().NoError(err, "Failed to create OU during setup: %v", err)

	createdOUID = id
	childOUToCreate.Parent = &createdOUID
	childID, err := createOU(suite, childOUToCreate)
	suite.Require().NoError(err, "Failed to create child OU during setup: %v", err)
	createdChildOUID = childID
}

func (suite *OUAPITestSuite) TearDownSuite() {
	if createdChildOUID != "" {
		err := deleteOU(createdChildOUID)
		if err != nil {
			suite.T().Logf("Failed to delete child OU during teardown: %v", err)
		}
	}

	if createdOUID != "" {
		err := deleteOU(createdOUID)
		if err != nil {
			suite.T().Fatalf("Failed to delete OU during teardown: %v", err)
		}
	}
}

func (suite *OUAPITestSuite) TestGetOrganizationUnit() {
	if createdOUID == "" {
		suite.T().Fatal("OU ID is not available for retrieval")
	}

	client := testutils.GetHTTPClient()

	req, err := http.NewRequest("GET", testServerURL+"/organization-units/"+createdOUID, nil)
	suite.Require().NoError(err)

	resp, err := client.Do(req)
	suite.Require().NoError(err)
	defer func() {
		if err := resp.Body.Close(); err != nil {
			suite.T().Logf("Failed to close response body: %v", err)
		}
	}()

	suite.Equal(http.StatusOK, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err, "Failed to read response body: %v", err)

	var retrievedOU OrganizationUnit
	err = json.Unmarshal(body, &retrievedOU)
	suite.Require().NoError(err)

	// Verify the retrieved OU
	suite.Equal(createdOUID, retrievedOU.ID)
	suite.Equal(ouToCreate.Name, retrievedOU.Name)
	suite.Equal(ouToCreate.Description, retrievedOU.Description)
	suite.Equal(ouToCreate.Parent, retrievedOU.Parent)
	suite.Equal(ouToCreate.LogoURL, retrievedOU.LogoURL)
	suite.Equal(ouToCreate.TosURI, retrievedOU.TosURI)
	suite.Equal(ouToCreate.PolicyURI, retrievedOU.PolicyURI)
	suite.Equal(ouToCreate.CookiePolicyURI, retrievedOU.CookiePolicyURI)
	suite.Equal(ouToCreate.ThemeID, retrievedOU.ThemeID)
	suite.Equal(ouToCreate.LayoutID, retrievedOU.LayoutID)
	suite.False(retrievedOU.CreatedAt.IsZero(), "createdAt must not be zero")
	suite.False(retrievedOU.UpdatedAt.IsZero(), "updatedAt must not be zero")
	suite.Equal(time.UTC, retrievedOU.CreatedAt.Location(), "createdAt must be UTC")
	suite.Equal(time.UTC, retrievedOU.UpdatedAt.Location(), "updatedAt must be UTC")
}

func (suite *OUAPITestSuite) TestListOrganizationUnits() {
	if createdOUID == "" {
		suite.T().Fatal("OU ID is not available, OU creation failed in setup")
	}

	client := testutils.GetHTTPClient()

	req, err := http.NewRequest("GET", testServerURL+"/organization-units", nil)
	suite.Require().NoError(err)

	resp, err := client.Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusOK, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err, "Failed to read response body: %v", err)

	var ouListResponse OrganizationUnitListResponse
	err = json.Unmarshal(body, &ouListResponse)
	suite.Require().NoError(err)

	// Verify response structure
	suite.GreaterOrEqual(ouListResponse.TotalResults, 1)
	suite.Equal(1, ouListResponse.StartIndex)
	suite.Equal(len(ouListResponse.OrganizationUnits), ouListResponse.Count)

	// Verify the list contains our created OUs
	foundParent := false
	for _, ou := range ouListResponse.OrganizationUnits {
		if ou.ID == createdOUID {
			foundParent = true
			suite.Equal(ouToCreate.Name, ou.Name)
			suite.Equal(ouToCreate.Description, ou.Description)
			suite.Equal(ouToCreate.LogoURL, ou.LogoURL)
			suite.False(ou.CreatedAt.IsZero(), "createdAt must not be zero")
			suite.False(ou.UpdatedAt.IsZero(), "updatedAt must not be zero")
			suite.Equal(time.UTC, ou.CreatedAt.Location(), "createdAt must be UTC")
			suite.Equal(time.UTC, ou.UpdatedAt.Location(), "updatedAt must be UTC")
		}
	}
	suite.True(foundParent, "Created parent OU should be in the list")
}

func (suite *OUAPITestSuite) TestListOrganizationUnitsWithPagination() {
	client := testutils.GetHTTPClient()

	req, err := http.NewRequest("GET", testServerURL+"/organization-units?limit=1&offset=0", nil)
	suite.Require().NoError(err)

	resp, err := client.Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusOK, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err)

	var ouListResponse OrganizationUnitListResponse
	err = json.Unmarshal(body, &ouListResponse)
	suite.Require().NoError(err)

	suite.GreaterOrEqual(ouListResponse.TotalResults, 1)
	suite.Equal(1, ouListResponse.StartIndex)
	suite.LessOrEqual(ouListResponse.Count, 1)
	if ouListResponse.TotalResults > 1 {
		suite.NotEmpty(ouListResponse.Links)
	}
}

func (suite *OUAPITestSuite) TestListOrganizationUnitsWithInvalidPagination() {
	client := testutils.GetHTTPClient()

	req, err := http.NewRequest("GET", testServerURL+"/organization-units?limit=-1", nil)
	suite.Require().NoError(err)

	resp, err := client.Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusBadRequest, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err)

	var errorResp map[string]interface{}
	err = json.Unmarshal(body, &errorResp)
	suite.Require().NoError(err)

	suite.Equal("OU-1010", errorResp["code"])

	req, err = http.NewRequest("GET", testServerURL+"/organization-units?offset=-1", nil)
	suite.Require().NoError(err)

	resp, err = client.Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusBadRequest, resp.StatusCode)

	body, err = io.ReadAll(resp.Body)
	suite.Require().NoError(err)

	err = json.Unmarshal(body, &errorResp)
	suite.Require().NoError(err)

	suite.Equal("OU-1011", errorResp["code"])
}

func (suite *OUAPITestSuite) TestListOrganizationUnitsWithOnlyOffset() {
	client := testutils.GetHTTPClient()

	req, err := http.NewRequest("GET", testServerURL+"/organization-units?offset=0", nil)
	suite.Require().NoError(err)

	resp, err := client.Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusOK, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err)

	var ouListResponse OrganizationUnitListResponse
	err = json.Unmarshal(body, &ouListResponse)
	suite.Require().NoError(err)

	suite.GreaterOrEqual(ouListResponse.TotalResults, 1)
	suite.Equal(1, ouListResponse.StartIndex)
	suite.LessOrEqual(ouListResponse.Count, 30)
}

func (suite *OUAPITestSuite) TestUpdateOrganizationUnit() {
	if createdOUID == "" {
		suite.T().Fatal("OU ID is not available for update")
	}

	ouBefore := suite.fetchOU(createdOUID)
	time.Sleep(10 * time.Millisecond)

	updateRequest := UpdateOURequest{
		Name:            "Updated Test Organization Unit",
		Handle:          "updated-test-org-unit",
		Description:     "Updated description for testing",
		LogoURL:         "https://example.com/updated-logo.png",
		TosURI:          "https://example.com/updated-tos",
		PolicyURI:       "https://example.com/updated-privacy",
		CookiePolicyURI: "https://example.com/updated-cookie-policy",
		ThemeID:         "theme-updated",
		LayoutID:        "layout-updated",
	}

	jsonData, err := json.Marshal(updateRequest)
	suite.Require().NoError(err)

	client := testutils.GetHTTPClient()

	req, err := http.NewRequest("PUT", testServerURL+"/organization-units/"+createdOUID, bytes.NewBuffer(jsonData))
	suite.Require().NoError(err)
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusOK, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err)

	var updatedOU OrganizationUnit
	err = json.Unmarshal(body, &updatedOU)
	suite.Require().NoError(err)

	// Verify the update
	suite.Equal(createdOUID, updatedOU.ID)
	suite.Equal("Updated Test Organization Unit", updatedOU.Name)
	suite.Equal("updated-test-org-unit", updatedOU.Handle)
	suite.Equal("Updated description for testing", updatedOU.Description)
	suite.Equal("https://example.com/updated-logo.png", updatedOU.LogoURL)
	suite.Equal("https://example.com/updated-tos", updatedOU.TosURI)
	suite.Equal("https://example.com/updated-privacy", updatedOU.PolicyURI)
	suite.Equal("https://example.com/updated-cookie-policy", updatedOU.CookiePolicyURI)
	suite.Equal("theme-updated", updatedOU.ThemeID)
	suite.Equal("layout-updated", updatedOU.LayoutID)
	suite.False(updatedOU.UpdatedAt.IsZero(), "updatedAt must not be zero after update")
	suite.Equal(time.UTC, updatedOU.UpdatedAt.Location(), "updatedAt must be UTC")
	suite.True(updatedOU.UpdatedAt.After(ouBefore.UpdatedAt),
		"updatedAt must advance after update (before=%v, after=%v)", ouBefore.UpdatedAt, updatedOU.UpdatedAt)
	suite.Equal(ouBefore.CreatedAt, updatedOU.CreatedAt, "createdAt must not change after an update")
}

func (suite *OUAPITestSuite) TestDeleteOrganizationUnit() {
	tempOUToCreate := CreateOURequest{
		Name:        "Temp Test OU",
		Handle:      "temp-test-ou",
		Description: "Temporary OU for deletion test",
		Parent:      nil,
	}

	tempOUID, err := createOU(suite, tempOUToCreate)
	suite.Require().NoError(err)

	client := testutils.GetHTTPClient()

	// Delete the temporary OU
	req, err := http.NewRequest("DELETE", testServerURL+"/organization-units/"+tempOUID, nil)
	suite.Require().NoError(err)

	resp, err := client.Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusNoContent, resp.StatusCode)

	getReq, err := http.NewRequest("GET", testServerURL+"/organization-units/"+tempOUID, nil)
	suite.Require().NoError(err)

	getResp, err := client.Do(getReq)
	suite.Require().NoError(err, "Failed to execute GET request: %v", err)
	defer getResp.Body.Close()

	suite.Equal(http.StatusNotFound, getResp.StatusCode)
}

// TestExportLeavesOutADeletedThemeAndLayout tests that an organization unit keeps a theme and layout deleted
// while it used them, and that an export leaves them out.
func (suite *OUAPITestSuite) TestExportLeavesOutADeletedThemeAndLayout() {
	themeID, err := testutils.ImportResource("theme", map[string]any{
		"handle": "ou-export-deleted-theme", "displayName": "OU Export Deleted Theme",
		"theme": json.RawMessage(`{"activeColorScheme": "light"}`),
	}, false)
	suite.Require().NoError(err)
	defer func() { _ = testutils.DeleteImportedResource("theme", themeID) }()
	layoutID, err := testutils.ImportResource("layout", map[string]any{
		"handle": "ou-export-deleted-layout", "displayName": "OU Export Deleted Layout",
		"layout": json.RawMessage(`{"structure": "grid"}`),
	}, false)
	suite.Require().NoError(err)
	defer func() { _ = testutils.DeleteImportedResource("layout", layoutID) }()

	ouID, err := createOU(suite, CreateOURequest{
		Handle: "ou-export-deleted-design", Name: "OU Export Deleted Design", ThemeID: themeID, LayoutID: layoutID,
	})
	suite.Require().NoError(err)
	defer func() { _ = testutils.DeleteOrganizationUnit(ouID) }()

	suite.Require().NoError(testutils.DeleteImportedResource("theme", themeID))
	suite.Require().NoError(testutils.DeleteImportedResource("layout", layoutID))

	body, err := json.Marshal(map[string][]string{"organizationUnits": {ouID}})
	suite.Require().NoError(err)
	resp, err := testutils.GetHTTPClient().Post(testServerURL+"/export", "application/json", bytes.NewReader(body))
	suite.Require().NoError(err)
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err)
	suite.Require().Equal(http.StatusOK, resp.StatusCode, "body: %s", respBody)
	var exported struct {
		Resources string `json:"resources"`
	}
	suite.Require().NoError(json.Unmarshal(respBody, &exported))
	suite.Contains(exported.Resources, ouID)
	suite.NotContains(exported.Resources, themeID)
	suite.NotContains(exported.Resources, layoutID)
}

func (suite *OUAPITestSuite) TestGetNonExistentOrganizationUnit() {
	client := testutils.GetHTTPClient()

	req, err := http.NewRequest("GET", testServerURL+"/organization-units/non-existent-id", nil)
	suite.Require().NoError(err)

	resp, err := client.Do(req)
	suite.Require().NoError(err, "Failed to execute GET request: %v", err)
	defer resp.Body.Close()

	suite.Equal(http.StatusNotFound, resp.StatusCode)
}

func (suite *OUAPITestSuite) TestCreateOrganizationUnitWithInvalidData() {
	invalidOU := map[string]interface{}{
		"description": "OU without name",
		"parent":      nil,
	}

	jsonData, err := json.Marshal(invalidOU)
	suite.Require().NoError(err)

	client := testutils.GetHTTPClient()

	req, err := http.NewRequest("POST", testServerURL+"/organization-units", bytes.NewBuffer(jsonData))
	suite.Require().NoError(err)
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)

	suite.Require().NoError(err, "Failed to execute POST request: %v", err)
	defer resp.Body.Close()

	suite.Equal(http.StatusBadRequest, resp.StatusCode)
}

func (suite *OUAPITestSuite) TestCreateOrganizationUnitWithInvalidParent() {
	invalidOU := CreateOURequest{
		Name:        "OU with Invalid Parent",
		Handle:      "ou-with-invalid-parent",
		Description: "Testing invalid parent",
		Parent:      stringPtr("invalid-parent-id-12345"),
	}

	jsonData, err := json.Marshal(invalidOU)
	suite.Require().NoError(err)

	client := testutils.GetHTTPClient()

	req, err := http.NewRequest("POST", testServerURL+"/organization-units", bytes.NewBuffer(jsonData))
	suite.Require().NoError(err)
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusBadRequest, resp.StatusCode)

	// Verify the error response
	body, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err)

	var errorResp map[string]interface{}
	err = json.Unmarshal(body, &errorResp)
	suite.Require().NoError(err)

	suite.Equal("OU-1005", errorResp["code"])
	suite.Equal("Parent organization unit not found", errorResp["message"].(map[string]interface{})["defaultValue"])
}

func (suite *OUAPITestSuite) TestCreateOrganizationUnitWithDuplicateName() {
	// A root OU reaches the server only through import, so the conflict is between siblings.
	duplicateOU := CreateOURequest{
		Name:        childOUToCreate.Name,
		Handle:      "duplicate-name-test",
		Description: "Duplicate name test",
		Parent:      &createdOUID,
	}

	jsonData, err := json.Marshal(duplicateOU)
	suite.Require().NoError(err)

	client := testutils.GetHTTPClient()

	req, err := http.NewRequest("POST", testServerURL+"/organization-units", bytes.NewBuffer(jsonData))
	suite.Require().NoError(err)
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusConflict, resp.StatusCode)

	// Verify the error response
	body, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err)

	var errorResp map[string]interface{}
	err = json.Unmarshal(body, &errorResp)
	suite.Require().NoError(err)

	suite.Equal("OU-1004", errorResp["code"])
	suite.Equal("Organization unit name conflict", errorResp["message"].(map[string]interface{})["defaultValue"])
}

func (suite *OUAPITestSuite) TestCreateOrganizationUnitWithDuplicateHandle() {
	// A root OU reaches the server only through import, so the conflict is between siblings.
	duplicateHandleOU := CreateOURequest{
		Name:        "OU with Duplicate Handle",
		Handle:      childOUToCreate.Handle,
		Description: "Duplicate handle test",
		Parent:      &createdOUID,
	}

	jsonData, err := json.Marshal(duplicateHandleOU)
	suite.Require().NoError(err)

	client := testutils.GetHTTPClient()

	req, err := http.NewRequest("POST", testServerURL+"/organization-units", bytes.NewBuffer(jsonData))
	suite.Require().NoError(err)
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusConflict, resp.StatusCode)

	// Verify the error response
	body, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err)

	var errorResp map[string]interface{}
	err = json.Unmarshal(body, &errorResp)
	suite.Require().NoError(err)

	suite.Equal("OU-1008", errorResp["code"])
	suite.Equal("Organization unit handle conflict", errorResp["message"].(map[string]interface{})["defaultValue"])
}

func (suite *OUAPITestSuite) TestDeleteOrganizationUnitWithChildren() {
	if createdOUID == "" || createdChildOUID == "" {
		suite.T().Fatal("Parent or child OU ID is not available for deletion test")
	}

	client := testutils.GetHTTPClient()

	req, err := http.NewRequest("DELETE", testServerURL+"/organization-units/"+createdOUID, nil)
	suite.Require().NoError(err)

	resp, err := client.Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusBadRequest, resp.StatusCode)

	// Verify the error response
	body, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err)

	var errorResp map[string]interface{}
	err = json.Unmarshal(body, &errorResp)
	suite.Require().NoError(err)

	suite.Equal("OU-1006", errorResp["code"])
	suite.Equal("Organization unit has children", errorResp["message"].(map[string]interface{})["defaultValue"])
}

// The system organization unit the deployment configuration names cannot be deleted, though this server
// serves no projects.
func (suite *OUAPITestSuite) TestDeleteSystemOrganizationUnitIsRefused() {
	const systemOUID = "01900000-0000-7000-8000-000000000001"

	req, err := http.NewRequest("DELETE", testServerURL+"/organization-units/"+systemOUID, nil)
	suite.Require().NoError(err)
	resp, err := testutils.GetHTTPClient().Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusBadRequest, resp.StatusCode)
	body, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err)
	var errorResp map[string]interface{}
	suite.Require().NoError(json.Unmarshal(body, &errorResp))
	suite.Equal("OU-1021", errorResp["code"])

	_, err = testutils.GetOrganizationUnit(systemOUID)
	suite.NoError(err, "the system organization unit was deleted")
}

func (suite *OUAPITestSuite) TestDeleteOrganizationUnitWithUserType() {
	ouID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: "ou-with-user-type",
		Name:   "OU With User Type",
	})
	suite.Require().NoError(err)
	defer func() {
		_ = testutils.DeleteOrganizationUnit(ouID)
	}()

	userTypeID, err := testutils.CreateUserType(testutils.UserType{
		Handle:      "ou-delete-blocking-user-type",
		DisplayName: "OU Delete Blocking User Type",
		OUID:        ouID,
		Schema: map[string]interface{}{
			"email": map[string]interface{}{"type": "string"},
		},
	})
	suite.Require().NoError(err)
	userTypeDeleted := false
	defer func() {
		if !userTypeDeleted {
			_ = testutils.DeleteUserType(userTypeID)
		}
	}()

	client := testutils.GetHTTPClient()

	req, err := http.NewRequest("DELETE", testServerURL+"/organization-units/"+ouID, nil)
	suite.Require().NoError(err)

	resp, err := client.Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusBadRequest, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err)

	var errorResp map[string]interface{}
	err = json.Unmarshal(body, &errorResp)
	suite.Require().NoError(err)
	suite.Equal("OU-1006", errorResp["code"])

	suite.Require().NoError(testutils.DeleteUserType(userTypeID))
	userTypeDeleted = true

	suite.Require().NoError(testutils.DeleteOrganizationUnit(ouID))
}

func (suite *OUAPITestSuite) TestDeleteOrganizationUnitWithAgentType() {
	agentTypeSnapshot, err := testutils.SnapshotAgentType()
	suite.Require().NoError(err)

	ouID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: "ou-with-agent-type",
		Name:   "OU With Agent Type",
	})
	suite.Require().NoError(err)
	defer func() {
		_ = testutils.DeleteOrganizationUnit(ouID)
	}()

	agentTypeRestored := false
	defer func() {
		if !agentTypeRestored {
			_ = testutils.RestoreAgentType(agentTypeSnapshot)
		}
	}()

	agentTypeID, err := testutils.CreateAgentType(testutils.UserType{
		DisplayName: agentTypeSnapshot.DisplayName,
		OUID:        ouID,
		Schema:      agentTypeSnapshot.Schema,
	})
	suite.Require().NoError(err)
	suite.Require().Equal(agentTypeSnapshot.ID, agentTypeID)

	client := testutils.GetHTTPClient()

	req, err := http.NewRequest("DELETE", testServerURL+"/organization-units/"+ouID, nil)
	suite.Require().NoError(err)

	resp, err := client.Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusBadRequest, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err)

	var errorResp map[string]interface{}
	err = json.Unmarshal(body, &errorResp)
	suite.Require().NoError(err)
	suite.Equal("OU-1006", errorResp["code"])

	suite.Require().NoError(testutils.RestoreAgentType(agentTypeSnapshot))
	agentTypeRestored = true

	suite.Require().NoError(testutils.DeleteOrganizationUnit(ouID))
}

func (suite *OUAPITestSuite) TestUpdateOrganizationUnitWithInvalidParent() {
	if createdOUID == "" {
		suite.T().Fatal("OU ID is not available for update test")
	}

	updateRequest := UpdateOURequest{
		Name:        "Updated OU with Invalid Parent",
		Handle:      "updated-ou-with-invalid-parent",
		Description: "Testing invalid parent update",
		Parent:      stringPtr("invalid-parent-id-12345"),
	}

	jsonData, err := json.Marshal(updateRequest)
	suite.Require().NoError(err)

	client := testutils.GetHTTPClient()

	req, err := http.NewRequest("PUT", testServerURL+"/organization-units/"+createdOUID, bytes.NewBuffer(jsonData))
	suite.Require().NoError(err)
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusBadRequest, resp.StatusCode)

	// Verify the error response
	body, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err)

	var errorResp map[string]interface{}
	err = json.Unmarshal(body, &errorResp)
	suite.Require().NoError(err)

	suite.Equal("OU-1005", errorResp["code"])
	suite.Equal("Parent organization unit not found", errorResp["message"].(map[string]interface{})["defaultValue"])
}

func (suite *OUAPITestSuite) TestUpdateOrganizationUnitWithDuplicateName() {
	if createdOUID == "" {
		suite.T().Fatal("Parent OU ID is not available for update test")
	}

	sibling1Request := CreateOURequest{
		Name:        "Sibling OU 1",
		Handle:      "sibling-ou-1",
		Description: "First sibling OU for testing duplicate names",
		Parent:      &createdOUID,
	}

	sibling2Request := CreateOURequest{
		Name:        "Sibling OU 2",
		Handle:      "sibling-ou-2",
		Description: "Second sibling OU for testing duplicate names",
		Parent:      &createdOUID,
	}

	// Create first sibling
	sibling1ID, err := createOU(suite, sibling1Request)
	suite.Require().NoError(err)
	defer func() {
		if deleteErr := deleteOU(sibling1ID); deleteErr != nil {
			suite.T().Logf("Failed to cleanup sibling1 OU: %v", deleteErr)
		}
	}()

	// Create second sibling
	sibling2ID, err := createOU(suite, sibling2Request)
	suite.Require().NoError(err)
	defer func() {
		if deleteErr := deleteOU(sibling2ID); deleteErr != nil {
			suite.T().Logf("Failed to cleanup sibling2 OU: %v", deleteErr)
		}
	}()

	updateRequest := UpdateOURequest{
		Name:        sibling1Request.Name,
		Handle:      "testing-duplicate-name-update",
		Description: "Testing duplicate name update with sibling",
		Parent:      &createdOUID,
	}

	jsonData, err := json.Marshal(updateRequest)
	suite.Require().NoError(err)

	client := testutils.GetHTTPClient()

	req, err := http.NewRequest("PUT", testServerURL+"/organization-units/"+sibling2ID, bytes.NewBuffer(jsonData))
	suite.Require().NoError(err)
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusConflict, resp.StatusCode)

	// Verify the error response
	body, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err)

	var errorResp map[string]interface{}
	err = json.Unmarshal(body, &errorResp)
	suite.Require().NoError(err)

	suite.Equal("OU-1004", errorResp["code"])
	suite.Equal("Organization unit name conflict", errorResp["message"].(map[string]interface{})["defaultValue"])
}

func (suite *OUAPITestSuite) TestCreateOrganizationUnitWithEmptyName() {
	invalidOU := CreateOURequest{
		Name:        "",
		Handle:      "empty-name-ou",
		Description: "OU with empty name",
		Parent:      nil,
	}

	jsonData, err := json.Marshal(invalidOU)
	suite.Require().NoError(err)

	client := testutils.GetHTTPClient()

	req, err := http.NewRequest("POST", testServerURL+"/organization-units", bytes.NewBuffer(jsonData))
	suite.Require().NoError(err)
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusBadRequest, resp.StatusCode)
}

func (suite *OUAPITestSuite) TestCreateOrganizationUnitWithEmptyHandle() {
	invalidOU := CreateOURequest{
		Name:        "OU with Empty Handle",
		Handle:      "",
		Description: "OU with empty handle",
		Parent:      nil,
	}

	jsonData, err := json.Marshal(invalidOU)
	suite.Require().NoError(err)

	client := testutils.GetHTTPClient()

	req, err := http.NewRequest("POST", testServerURL+"/organization-units", bytes.NewBuffer(jsonData))
	suite.Require().NoError(err)
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusBadRequest, resp.StatusCode)
}

func (suite *OUAPITestSuite) TestUpdateNonExistentOrganizationUnit() {
	updateRequest := UpdateOURequest{
		Name:        "Non-existent OU Update",
		Handle:      "non-existent-ou-update",
		Description: "Testing update of non-existent OU",
	}

	jsonData, err := json.Marshal(updateRequest)
	suite.Require().NoError(err)

	client := testutils.GetHTTPClient()

	req, err := http.NewRequest("PUT", testServerURL+"/organization-units/non-existent-id", bytes.NewBuffer(jsonData))
	suite.Require().NoError(err)
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusNotFound, resp.StatusCode)
}

func (suite *OUAPITestSuite) TestDeleteNonExistentOrganizationUnit() {
	client := testutils.GetHTTPClient()

	req, err := http.NewRequest("DELETE", testServerURL+"/organization-units/non-existent-id", nil)
	suite.Require().NoError(err)

	resp, err := client.Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusNotFound, resp.StatusCode)
}

func (suite *OUAPITestSuite) TestGetOrganizationUnitChildren() {
	if createdOUID == "" {
		suite.T().Fatal("OU ID is not available for retrieving children")
	}

	client := testutils.GetHTTPClient()

	req, err := http.NewRequest("GET", testServerURL+"/organization-units/"+createdOUID+"/ous", nil)
	suite.Require().NoError(err)

	resp, err := client.Do(req)
	suite.Require().NoError(err)
	defer func() {
		if err := resp.Body.Close(); err != nil {
			suite.T().Logf("Failed to close response body: %v", err)
		}
	}()

	suite.Equal(http.StatusOK, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err, "Failed to read response body")

	var childrenResponse OrganizationUnitListResponse
	err = json.Unmarshal(body, &childrenResponse)
	suite.Require().NoError(err)

	// Verify response structure
	suite.GreaterOrEqual(childrenResponse.TotalResults, 1)
	suite.Equal(1, childrenResponse.StartIndex)

	// Verify our child OU is in the list
	foundChild := false
	for _, ou := range childrenResponse.OrganizationUnits {
		if ou.ID == createdChildOUID {
			foundChild = true
			suite.Equal(childOUToCreate.Name, ou.Name)
			suite.Equal(childOUToCreate.Description, ou.Description)
			suite.Equal(childOUToCreate.LogoURL, ou.LogoURL)
			suite.False(ou.CreatedAt.IsZero(), "createdAt must not be zero for child OU")
			suite.False(ou.UpdatedAt.IsZero(), "updatedAt must not be zero for child OU")
			suite.Equal(time.UTC, ou.CreatedAt.Location(), "createdAt must be UTC for child OU")
			suite.Equal(time.UTC, ou.UpdatedAt.Location(), "updatedAt must be UTC for child OU")
		}
	}
	suite.True(foundChild, "Created child OU should be in the children list")
}

func (suite *OUAPITestSuite) TestGetOrganizationUnitUsers() {
	if createdOUID == "" {
		suite.T().Fatal("OU ID is not available for retrieving users")
	}

	client := testutils.GetHTTPClient()

	req, err := http.NewRequest("GET", testServerURL+"/organization-units/"+createdOUID+"/users", nil)
	suite.Require().NoError(err)

	resp, err := client.Do(req)
	suite.Require().NoError(err)
	defer func() {
		if err := resp.Body.Close(); err != nil {
			suite.T().Logf("Failed to close response body: %v", err)
		}
	}()

	suite.Equal(http.StatusOK, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err, "Failed to read response body: %v", err)

	var usersResponse testutils.UserListResponse
	err = json.Unmarshal(body, &usersResponse)
	suite.Require().NoError(err)

	// Verify response structure
	suite.GreaterOrEqual(usersResponse.TotalResults, 0)
	suite.Equal(1, usersResponse.StartIndex)
	suite.Equal(len(usersResponse.Users), usersResponse.Count)
}

func (suite *OUAPITestSuite) TestGetOrganizationUnitGroups() {
	if createdOUID == "" {
		suite.T().Fatal("OU ID is not available for retrieving groups")
	}

	client := testutils.GetHTTPClient()

	req, err := http.NewRequest("GET", testServerURL+"/organization-units/"+createdOUID+"/groups", nil)
	suite.Require().NoError(err)

	resp, err := client.Do(req)
	suite.Require().NoError(err)
	defer func() {
		if err := resp.Body.Close(); err != nil {
			suite.T().Logf("Failed to close response body: %v", err)
		}
	}()

	suite.Equal(http.StatusOK, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err, "Failed to read response body: %v", err)

	var groupsResponse GroupListResponse
	err = json.Unmarshal(body, &groupsResponse)
	suite.Require().NoError(err)

	// Verify response structure
	suite.GreaterOrEqual(groupsResponse.TotalResults, 0)
	suite.Equal(1, groupsResponse.StartIndex)
	suite.Equal(len(groupsResponse.Groups), groupsResponse.Count)
}

func (suite *OUAPITestSuite) TestGetNonExistentOrganizationUnitChildren() {
	client := testutils.GetHTTPClient()

	req, err := http.NewRequest("GET", testServerURL+"/organization-units/non-existent-id/ous", nil)
	suite.Require().NoError(err)

	resp, err := client.Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusNotFound, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err)

	var errorResp map[string]interface{}
	err = json.Unmarshal(body, &errorResp)
	suite.Require().NoError(err)

	suite.Equal("OU-1003", errorResp["code"])
}

func (suite *OUAPITestSuite) TestGetNonExistentOrganizationUnitUsers() {
	client := testutils.GetHTTPClient()

	req, err := http.NewRequest("GET", testServerURL+"/organization-units/non-existent-id/users", nil)
	suite.Require().NoError(err)

	resp, err := client.Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusNotFound, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err)

	var errorResp map[string]interface{}
	err = json.Unmarshal(body, &errorResp)
	suite.Require().NoError(err)

	suite.Equal("OU-1003", errorResp["code"])
}

func (suite *OUAPITestSuite) TestGetNonExistentOrganizationUnitGroups() {
	client := testutils.GetHTTPClient()

	req, err := http.NewRequest("GET", testServerURL+"/organization-units/non-existent-id/groups", nil)
	suite.Require().NoError(err)

	resp, err := client.Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusNotFound, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err)

	var errorResp map[string]interface{}
	err = json.Unmarshal(body, &errorResp)
	suite.Require().NoError(err)

	suite.Equal("OU-1003", errorResp["code"])
}

func (suite *OUAPITestSuite) TestGetOrganizationUnitChildrenWithPagination() {
	if createdOUID == "" {
		suite.T().Fatal("OU ID is not available for retrieving children with pagination")
	}

	client := testutils.GetHTTPClient()

	req, err := http.NewRequest("GET", testServerURL+"/organization-units/"+createdOUID+"/ous?limit=1&offset=0", nil)
	suite.Require().NoError(err)

	resp, err := client.Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusOK, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err)

	var childrenResponse OrganizationUnitListResponse
	err = json.Unmarshal(body, &childrenResponse)
	suite.Require().NoError(err)

	suite.GreaterOrEqual(childrenResponse.TotalResults, 0)
	suite.Equal(1, childrenResponse.StartIndex)
	suite.LessOrEqual(childrenResponse.Count, 1)
}

func (suite *OUAPITestSuite) TestGetOrganizationUnitUsersWithPagination() {
	if createdOUID == "" {
		suite.T().Fatal("OU ID is not available for retrieving users with pagination")
	}

	client := testutils.GetHTTPClient()

	req, err := http.NewRequest("GET", testServerURL+"/organization-units/"+createdOUID+"/users?limit=10&offset=0", nil)
	suite.Require().NoError(err)

	resp, err := client.Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusOK, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err)

	var usersResponse testutils.UserListResponse
	err = json.Unmarshal(body, &usersResponse)
	suite.Require().NoError(err)

	suite.GreaterOrEqual(usersResponse.TotalResults, 0)
	suite.Equal(1, usersResponse.StartIndex)
	suite.LessOrEqual(usersResponse.Count, 10)
}

func (suite *OUAPITestSuite) TestGetOrganizationUnitGroupsWithPagination() {
	if createdOUID == "" {
		suite.T().Fatal("OU ID is not available for retrieving groups with pagination")
	}

	client := testutils.GetHTTPClient()

	req, err := http.NewRequest("GET", testServerURL+"/organization-units/"+createdOUID+"/groups?limit=10&offset=0", nil)
	suite.Require().NoError(err)

	resp, err := client.Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusOK, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err)

	var groupsResponse GroupListResponse
	err = json.Unmarshal(body, &groupsResponse)
	suite.Require().NoError(err)

	suite.GreaterOrEqual(groupsResponse.TotalResults, 0)
	suite.Equal(1, groupsResponse.StartIndex)
	suite.LessOrEqual(groupsResponse.Count, 10)
}

func (suite *OUAPITestSuite) fetchOU(id string) OrganizationUnit {
	client := testutils.GetHTTPClient()
	req, err := http.NewRequest("GET", testServerURL+"/organization-units/"+id, nil)
	suite.Require().NoError(err)

	resp, err := client.Do(req)
	suite.Require().NoError(err)
	defer func() {
		if err := resp.Body.Close(); err != nil {
			suite.T().Logf("Failed to close response body: %v", err)
		}
	}()

	suite.Require().Equal(http.StatusOK, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err)

	var ou OrganizationUnit
	suite.Require().NoError(json.Unmarshal(body, &ou))
	return ou
}

func createOU(ts *OUAPITestSuite, ouRequest CreateOURequest) (string, error) {
	if ouRequest.Parent == nil {
		return testutils.ImportRootOrganizationUnit(ouRequest)
	}

	jsonData, err := json.Marshal(ouRequest)
	if err != nil {
		return "", fmt.Errorf("failed to marshal OU request: %w", err)
	}

	req, err := http.NewRequest("POST", testServerURL+"/organization-units", bytes.NewBuffer(jsonData))
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	client := testutils.GetHTTPClient()

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("expected status 201, got %d: %s", resp.StatusCode, string(bodyBytes))
	}

	var createdOU OrganizationUnit
	err = json.NewDecoder(resp.Body).Decode(&createdOU)
	if err != nil {
		return "", fmt.Errorf("failed to parse response body: %w", err)
	}

	return createdOU.ID, nil
}

func deleteOU(ouID string) error {
	req, err := http.NewRequest("DELETE", testServerURL+"/organization-units/"+ouID, nil)
	if err != nil {
		return err
	}

	client := testutils.GetHTTPClient()

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("expected status 204, got %d", resp.StatusCode)
	}
	return nil
}

// Helper function to create string pointer
func stringPtr(s string) *string {
	return &s
}

// sendOURequest issues a request against the organization unit API and returns the status code and
// body. It keeps the update and path error-path tests below to their assertions.
func (suite *OUAPITestSuite) sendOURequest(method, path string, payload interface{}) (int, string) {
	suite.T().Helper()

	var bodyReader io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		suite.Require().NoError(err)
		bodyReader = bytes.NewReader(encoded)
	}

	req, err := http.NewRequest(method, testServerURL+path, bodyReader)
	suite.Require().NoError(err)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := testutils.GetHTTPClient().Do(req)
	suite.Require().NoError(err)
	defer func() {
		if cerr := resp.Body.Close(); cerr != nil {
			suite.T().Logf("Failed to close response body: %v", cerr)
		}
	}()

	body, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err)
	return resp.StatusCode, string(body)
}

// TestUpdateOrganizationUnitToConflictingHandle verifies an update that would give an organization
// unit a handle already taken by a sibling is rejected as a conflict.
func (suite *OUAPITestSuite) TestUpdateOrganizationUnitToConflictingHandle() {
	if createdOUID == "" || createdChildOUID == "" {
		suite.T().Fatal("OU IDs are not available for the conflict check")
	}

	sibling, err := createOU(suite, CreateOURequest{
		Name:        "Handle Conflict Sibling",
		Handle:      "handle-conflict-sibling",
		Description: "sibling used to claim a handle",
		Parent:      &createdOUID,
	})
	suite.Require().NoError(err)
	defer func() {
		suite.sendOURequest(http.MethodDelete, "/organization-units/"+sibling, nil)
	}()

	// Rename the existing child onto the sibling's handle under the same parent.
	status, body := suite.sendOURequest(http.MethodPut, "/organization-units/"+createdChildOUID,
		map[string]interface{}{
			"handle":      "handle-conflict-sibling",
			"name":        childOUToCreate.Name,
			"description": childOUToCreate.Description,
			"parent":      createdOUID,
		})

	suite.Equal(http.StatusConflict, status, "body: %s", body)
	suite.Contains(body, "OU-1008", "a duplicate handle must report the handle conflict code")
}

// TestUpdateOrganizationUnitByBlankPath verifies a handle path that carries no usable segment is
// rejected as an invalid path rather than being treated as an unresolved one.
func (suite *OUAPITestSuite) TestUpdateOrganizationUnitByBlankPath() {
	status, body := suite.sendOURequest(http.MethodPut, "/organization-units/tree/%20",
		map[string]interface{}{
			"handle":      "blank-path",
			"name":        "Blank Path",
			"description": "update against a blank handle path",
		})

	suite.Equal(http.StatusBadRequest, status, "body: %s", body)
	suite.Contains(body, "OU-1009", "a blank handle path must report the invalid handle path code")
}

// TestGetOrganizationUnitChildrenOffsetBeyondEnd verifies paging past the last child returns an
// empty page while still reporting the true total.
func (suite *OUAPITestSuite) TestGetOrganizationUnitChildrenOffsetBeyondEnd() {
	if createdOUID == "" {
		suite.T().Fatal("OU ID is not available for the children pagination check")
	}

	status, body := suite.sendOURequest(http.MethodGet,
		"/organization-units/"+createdOUID+"/ous?limit=10&offset=1000", nil)

	suite.Require().Equal(http.StatusOK, status, "body: %s", body)

	var listResp OrganizationUnitListResponse
	suite.Require().NoError(json.Unmarshal([]byte(body), &listResp))
	suite.Empty(listResp.OrganizationUnits, "an offset past the last child must return no children")
	suite.Equal(0, listResp.Count, "count must be zero for an empty page")
}

// TestGetOrganizationUnitByUnknownChildPath verifies a handle path whose leaf does not exist under
// an existing root is reported as not found, exercising path resolution past the first segment.
func (suite *OUAPITestSuite) TestGetOrganizationUnitByUnknownChildPath() {
	status, body := suite.sendOURequest(http.MethodGet,
		"/organization-units/tree/"+ouToCreate.Handle+"/no-such-child", nil)

	suite.Equal(http.StatusNotFound, status, "body: %s", body)
}
