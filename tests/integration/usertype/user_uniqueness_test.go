// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package usertype

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/suite"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

// UserUniquenessTestSuite contains tests for user uniqueness validation
type UserUniquenessTestSuite struct {
	suite.Suite
	client         *http.Client
	createdSchemas []string // Track schemas for cleanup
	createdUsers   []string // Track users for cleanup
	createdOUs     []string // Track child organization units for cleanup
	oUID           string
}

var testUserUniquenessValidationOU = testutils.OrganizationUnit{
	Handle:      "test-user-uniqueness-validation-ou",
	Name:        "Test Organization Unit for User Uniqueness Validation",
	Description: "Organization unit created for user uniqueness validation testing",
	Parent:      nil,
}

func TestUserUniquenessTestSuite(t *testing.T) {
	suite.Run(t, new(UserUniquenessTestSuite))
}

func (ts *UserUniquenessTestSuite) SetupSuite() {
	ts.client = testutils.GetHTTPClient()
	ts.createdSchemas = []string{}
	ts.createdUsers = []string{}

	// Create organization unit for tests
	ouID, err := testutils.CreateOrganizationUnit(testUserUniquenessValidationOU)
	if err != nil {
		ts.T().Fatalf("Failed to create test organization unit: %v", err)
	}
	ts.oUID = ouID
}

func (ts *UserUniquenessTestSuite) TearDownSuite() {
	// Clean up created users first
	for _, userID := range ts.createdUsers {
		ts.deleteUser(userID)
	}
	// Then clean up created schemas
	for _, schemaID := range ts.createdSchemas {
		ts.deleteSchema(schemaID)
	}
	for _, ouID := range ts.createdOUs {
		if err := testutils.DeleteOrganizationUnit(ouID); err != nil {
			ts.T().Logf("Failed to delete child organization unit %s: %v", ouID, err)
		}
	}
	// Finally clean up created organization unit
	if ts.oUID != "" {
		if err := testutils.DeleteOrganizationUnit(ts.oUID); err != nil {
			ts.T().Logf("Failed to delete test organization unit %s: %v", ts.oUID, err)
		}
	}
}

// TestCreateUserWithUniqueConstraintViolation tests that creating a user with duplicate unique fields fails
func (ts *UserUniquenessTestSuite) TestCreateUserWithUniqueConstraintViolation() {
	// Create a schema with unique constraints
	uniqueSchemaID := ts.createSchemaWithUniqueFields()
	ts.createdSchemas = append(ts.createdSchemas, uniqueSchemaID)

	// Create first user - should succeed
	createUserReq1 := CreateUserRequest{
		OUID: ts.oUID,
		Type: "unique-employee",
		Attributes: json.RawMessage(`{
			"username": "john_doe",
			"email": "john.doe@company.com",
			"employeeId": "EMP001",
			"department": "Engineering"
		}`),
	}

	userID1 := ts.createUserAndExpectSuccess(createUserReq1)
	ts.createdUsers = append(ts.createdUsers, userID1)

	// Try to create second user with same username (unique field) - should fail
	createUserReq2 := CreateUserRequest{
		OUID: ts.oUID,
		Type: "unique-employee",
		Attributes: json.RawMessage(`{
			"username": "john_doe",
			"email": "jane.smith@company.com",
			"employeeId": "EMP002",
			"department": "Marketing"
		}`),
	}

	ts.createUserAndExpectError(createUserReq2, "USR-1014")

	// Try to create third user with same email (unique field) - should fail
	createUserReq3 := CreateUserRequest{
		OUID: ts.oUID,
		Type: "unique-employee",
		Attributes: json.RawMessage(`{
			"username": "alice_brown",
			"email": "john.doe@company.com",
			"employeeId": "EMP003",
			"department": "HR"
		}`),
	}

	ts.createUserAndExpectError(createUserReq3, "USR-1014")

	// Try to create fourth user with same employeeId (unique field) - should fail
	createUserReq4 := CreateUserRequest{
		OUID: ts.oUID,
		Type: "unique-employee",
		Attributes: json.RawMessage(`{
			"username": "bob_wilson",
			"email": "bob.wilson@company.com",
			"employeeId": "EMP001",
			"department": "Finance"
		}`),
	}

	ts.createUserAndExpectError(createUserReq4, "USR-1014")

	// Create user with all different unique values - should succeed
	createUserReq5 := CreateUserRequest{
		OUID: ts.oUID,
		Type: "unique-employee",
		Attributes: json.RawMessage(`{
			"username": "charlie_davis",
			"email": "charlie.davis@company.com",
			"employeeId": "EMP004",
			"department": "IT"
		}`),
	}

	userID5 := ts.createUserAndExpectSuccess(createUserReq5)
	ts.createdUsers = append(ts.createdUsers, userID5)
}

// A unique attribute is unique among users of the same type in the same organization unit, so another unit
// can reuse the value, and moving a user into a unit where the value is taken is refused.
func (ts *UserUniquenessTestSuite) TestSameUniqueValueInAnotherOrganizationUnit() {
	ts.createdSchemas = append(ts.createdSchemas, ts.createSchema(CreateUserTypeRequest{
		Handle:      "ou-scoped-employee",
		DisplayName: "OU Scoped Employee",
		OUID:        ts.oUID,
		Schema:      json.RawMessage(`{"username": {"type": "string", "unique": true}}`),
	}))
	childID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: "test-user-uniqueness-child-ou",
		Name:   "Child Organization Unit for User Uniqueness",
		Parent: &ts.oUID,
	})
	ts.Require().NoError(err, "Failed to create child organization unit")
	ts.createdOUs = append(ts.createdOUs, childID)
	user := func(ouID string) CreateUserRequest {
		return CreateUserRequest{OUID: ouID, Type: "ou-scoped-employee",
			Attributes: json.RawMessage(`{"username": "ou_scoped_user"}`)}
	}

	inParent := ts.createUserAndExpectSuccess(user(ts.oUID))
	ts.createdUsers = append(ts.createdUsers, inParent)
	inChild := ts.createUserAndExpectSuccess(user(childID))
	ts.createdUsers = append(ts.createdUsers, inChild)

	ts.createUserAndExpectError(user(ts.oUID), "USR-1014")
	ts.createUserAndExpectError(user(childID), "USR-1014")

	status, code := ts.updateUser(inChild, UpdateUserRequest{OUID: ts.oUID, Type: "ou-scoped-employee",
		Attributes: json.RawMessage(`{"username": "ou_scoped_user"}`)})
	ts.Equal(http.StatusConflict, status, "Moving the user into a unit where the value is taken should fail")
	ts.Equal("USR-1014", code)
}

// Two user types that both mark an attribute unique do not block each other.
func (ts *UserUniquenessTestSuite) TestSameUniqueValueInAnotherUserType() {
	for _, handle := range []string{"type-scoped-staff", "type-scoped-contractor"} {
		ts.createdSchemas = append(ts.createdSchemas, ts.createSchema(CreateUserTypeRequest{
			Handle:      handle,
			DisplayName: handle,
			OUID:        ts.oUID,
			Schema:      json.RawMessage(`{"username": {"type": "string", "unique": true}}`),
		}))
	}
	user := func(userType string) CreateUserRequest {
		return CreateUserRequest{OUID: ts.oUID, Type: userType,
			Attributes: json.RawMessage(`{"username": "type_scoped_user"}`)}
	}

	ts.createdUsers = append(ts.createdUsers, ts.createUserAndExpectSuccess(user("type-scoped-staff")))
	ts.createdUsers = append(ts.createdUsers, ts.createUserAndExpectSuccess(user("type-scoped-contractor")))

	ts.createUserAndExpectError(user("type-scoped-staff"), "USR-1014")
	ts.createUserAndExpectError(user("type-scoped-contractor"), "USR-1014")
}

// Helper methods

func (ts *UserUniquenessTestSuite) createSchemaWithUniqueFields() string {
	schema := CreateUserTypeRequest{
		Handle:      "unique-employee",
		DisplayName: "Unique Employee",
		OUID:        ts.oUID,
		Schema: json.RawMessage(`{
			"username": {"type": "string", "unique": true},
			"email": {"type": "string", "unique": true},
			"employeeId": {"type": "string", "unique": true},
			"department": {"type": "string"}
		}`),
	}

	return ts.createSchema(schema)
}

func (ts *UserUniquenessTestSuite) createSchema(schema CreateUserTypeRequest) string {
	jsonData, err := json.Marshal(schema)
	ts.Require().NoError(err, "Failed to marshal schema request")

	req, err := http.NewRequest("POST", testServerURL+"/user-types", bytes.NewBuffer(jsonData))
	ts.Require().NoError(err, "Failed to create schema request")
	req.Header.Set("Content-Type", "application/json")

	resp, err := ts.client.Do(req)
	ts.Require().NoError(err, "Failed to send schema request")
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	ts.Require().NoError(err, "Failed to read schema response body")

	if resp.StatusCode != 201 {
		ts.T().Logf("Schema creation failed with status %d: %s", resp.StatusCode, string(body))
	}
	ts.Require().Equal(201, resp.StatusCode, "Schema creation should succeed")

	var createdSchema UserType
	err = json.Unmarshal(body, &createdSchema)
	ts.Require().NoError(err, "Failed to unmarshal schema response")

	return createdSchema.ID
}

func (ts *UserUniquenessTestSuite) createUserAndExpectSuccess(createUserReq CreateUserRequest) string {
	jsonData, err := json.Marshal(createUserReq)
	ts.Require().NoError(err, "Failed to marshal user request")

	req, err := http.NewRequest("POST", testServerURL+"/users", bytes.NewBuffer(jsonData))
	ts.Require().NoError(err, "Failed to create user request")
	req.Header.Set("Content-Type", "application/json")

	resp, err := ts.client.Do(req)
	ts.Require().NoError(err, "Failed to send user request")
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	ts.Require().NoError(err, "Failed to read user response body")

	if resp.StatusCode != 201 {
		ts.T().Logf("User creation failed with status %d: %s", resp.StatusCode, string(body))
	}
	ts.Require().Equal(201, resp.StatusCode, "User creation should succeed")

	var createdUser testutils.User
	err = json.Unmarshal(body, &createdUser)
	ts.Require().NoError(err, "Failed to unmarshal user response")

	return createdUser.ID
}

func (ts *UserUniquenessTestSuite) createUserAndExpectError(createUserReq CreateUserRequest, expectedErrorCode string) {
	jsonData, err := json.Marshal(createUserReq)
	ts.Require().NoError(err, "Failed to marshal user request")

	req, err := http.NewRequest("POST", testServerURL+"/users", bytes.NewBuffer(jsonData))
	ts.Require().NoError(err, "Failed to create user request")
	req.Header.Set("Content-Type", "application/json")

	resp, err := ts.client.Do(req)
	ts.Require().NoError(err, "Failed to send user request")
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	ts.Require().NoError(err, "Failed to read user response body")

	ts.Require().Equal(409, resp.StatusCode, "User creation should fail with validation error")

	var errorResp ErrorResponse
	err = json.Unmarshal(body, &errorResp)
	ts.Require().NoError(err, "Failed to unmarshal error response")
	ts.Require().Equal(expectedErrorCode, errorResp.Code, "Error code should match expected")
}

// updateUser updates a user and returns the response status and, for an error, its code.
func (ts *UserUniquenessTestSuite) updateUser(userID string, updateUserReq UpdateUserRequest) (int, string) {
	jsonData, err := json.Marshal(updateUserReq)
	ts.Require().NoError(err, "Failed to marshal update user request")

	req, err := http.NewRequest("PUT", testServerURL+"/users/"+userID, bytes.NewBuffer(jsonData))
	ts.Require().NoError(err, "Failed to create update user request")
	req.Header.Set("Content-Type", "application/json")

	resp, err := ts.client.Do(req)
	ts.Require().NoError(err, "Failed to send update user request")
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	ts.Require().NoError(err, "Failed to read update user response body")
	if resp.StatusCode == http.StatusOK {
		return resp.StatusCode, ""
	}
	var errorResp ErrorResponse
	ts.Require().NoError(json.Unmarshal(body, &errorResp), "Failed to unmarshal error response")
	return resp.StatusCode, errorResp.Code
}

func (ts *UserUniquenessTestSuite) deleteUser(userID string) {
	req, err := http.NewRequest("DELETE", testServerURL+"/users/"+userID, nil)
	if err != nil {
		ts.T().Logf("Failed to create delete user request: %v", err)
		return
	}

	resp, err := ts.client.Do(req)
	if err != nil {
		ts.T().Logf("Failed to send delete user request: %v", err)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != 204 && resp.StatusCode != 404 {
		body, _ := io.ReadAll(resp.Body)
		ts.T().Logf("Failed to delete user %s: status %d, body: %s", userID, resp.StatusCode, string(body))
	}
}

func (ts *UserUniquenessTestSuite) deleteSchema(schemaID string) {
	req, err := http.NewRequest("DELETE", testServerURL+"/user-types/"+schemaID, nil)
	if err != nil {
		ts.T().Logf("Failed to create delete schema request: %v", err)
		return
	}

	resp, err := ts.client.Do(req)
	if err != nil {
		ts.T().Logf("Failed to send delete schema request: %v", err)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != 204 && resp.StatusCode != 404 {
		body, _ := io.ReadAll(resp.Body)
		ts.T().Logf("Failed to delete schema %s: status %d, body: %s", schemaID, resp.StatusCode, string(body))
	}
}
