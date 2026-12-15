// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package usertype

import (
	"bytes"
	"encoding/json"
	"fmt"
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

// TestUniqueValueAcrossTypes tests that a value one type holds unique cannot be held by an entity of
// another type, whichever entity is created first, while a value no type holds unique can be shared.
func (ts *UserUniquenessTestSuite) TestUniqueValueAcrossTypes() {
	ts.createdSchemas = append(ts.createdSchemas,
		ts.createSchemaWithUsername("strict-member", true),
		ts.createSchemaWithUsername("loose-member", false))

	// The unique holder first, then a user of the other type.
	ts.createdUsers = append(ts.createdUsers, ts.createUserAndExpectSuccess(ts.member("strict-member", "ann")))
	ts.createUserAndExpectError(ts.member("loose-member", "ann"), "USR-1014")

	// The other type first, then the unique holder.
	ts.createdUsers = append(ts.createdUsers, ts.createUserAndExpectSuccess(ts.member("loose-member", "ben")))
	ts.createUserAndExpectError(ts.member("strict-member", "ben"), "USR-1014")

	// A value no type holds unique.
	ts.createdUsers = append(ts.createdUsers,
		ts.createUserAndExpectSuccess(ts.member("loose-member", "cat")),
		ts.createUserAndExpectSuccess(ts.member("loose-member", "cat")))
}

// TestUpdateKeepsAValueSharedBeforeItBecameUnique tests that users who shared a value before their type
// made it unique can still be edited, as long as they do not take that value again.
func (ts *UserUniquenessTestSuite) TestUpdateKeepsAValueSharedBeforeItBecameUnique() {
	schemaID := ts.createSchemaWithUsername("late-unique-member", false)
	ts.createdSchemas = append(ts.createdSchemas, schemaID)
	first := ts.createUserAndExpectSuccess(ts.member("late-unique-member", "dana"))
	second := ts.createUserAndExpectSuccess(ts.member("late-unique-member", "dana"))
	ts.createdUsers = append(ts.createdUsers, first, second)

	ts.send("PUT", "/user-types/"+schemaID, UpdateUserTypeRequest{
		Handle:      "late-unique-member",
		DisplayName: "late-unique-member",
		OUID:        ts.oUID,
		Schema:      usernameSchema(true),
	}, http.StatusOK, "")

	ts.send("PUT", "/users/"+first, UpdateUserRequest{OUID: ts.oUID, Type: "late-unique-member",
		Attributes: json.RawMessage(`{"username":"dana","department":"Finance"}`)}, http.StatusOK, "")
	ts.send("PUT", "/users/"+first, UpdateUserRequest{OUID: ts.oUID, Type: "late-unique-member",
		Attributes: json.RawMessage(`{"username":"dana-2","department":"Finance"}`)}, http.StatusOK, "")
	ts.send("PUT", "/users/"+first, UpdateUserRequest{OUID: ts.oUID, Type: "late-unique-member",
		Attributes: json.RawMessage(`{"username":"dana","department":"Finance"}`)}, http.StatusConflict, "USR-1014")
}

// TestEmptyUniqueValue tests that an empty string is a value like any other, so two users cannot both hold
// it in an attribute their type holds unique.
func (ts *UserUniquenessTestSuite) TestEmptyUniqueValue() {
	ts.createdSchemas = append(ts.createdSchemas, ts.createSchema(CreateUserTypeRequest{
		Handle:      "aliased-member",
		DisplayName: "Aliased Member",
		OUID:        ts.oUID,
		Schema: json.RawMessage(
			`{"username":{"type":"string","unique":true},"alias":{"type":"string","unique":true}}`),
	}))

	ts.createdUsers = append(ts.createdUsers, ts.createUserAndExpectSuccess(CreateUserRequest{OUID: ts.oUID,
		Type: "aliased-member", Attributes: json.RawMessage(`{"username":"empty-alias-1","alias":""}`)}))
	ts.createUserAndExpectError(CreateUserRequest{OUID: ts.oUID, Type: "aliased-member",
		Attributes: json.RawMessage(`{"username":"empty-alias-2","alias":""}`)}, "USR-1014")
}

// TestListItemDoesNotHoldAUniqueValue tests that a value given as an item of a list does not clash with the
// same value given on its own, whichever user is created first.
func (ts *UserUniquenessTestSuite) TestListItemDoesNotHoldAUniqueValue() {
	ts.createdSchemas = append(ts.createdSchemas,
		ts.createSchemaWithUsername("single-member", true),
		ts.createSchema(CreateUserTypeRequest{
			Handle:      "listed-member",
			DisplayName: "listed-member",
			OUID:        ts.oUID,
			Schema:      json.RawMessage(`{"username":{"type":"array","items":{"type":"string"}}}`),
		}))
	listed := func(username string) CreateUserRequest {
		return CreateUserRequest{OUID: ts.oUID, Type: "listed-member",
			Attributes: json.RawMessage(fmt.Sprintf(`{"username":[%q]}`, username))}
	}

	ts.createdUsers = append(ts.createdUsers,
		ts.createUserAndExpectSuccess(ts.member("single-member", "fay")),
		ts.createUserAndExpectSuccess(listed("fay")),
		ts.createUserAndExpectSuccess(listed("gus")),
		ts.createUserAndExpectSuccess(ts.member("single-member", "gus")))
}

// TestNameAcrossUsersAndApplications tests that an application's name, which applications hold unique,
// cannot be held by a user, whichever is created first.
func (ts *UserUniquenessTestSuite) TestNameAcrossUsersAndApplications() {
	ts.createdSchemas = append(ts.createdSchemas, ts.createSchema(CreateUserTypeRequest{
		Handle:      "named-member",
		DisplayName: "Named Member",
		OUID:        ts.oUID,
		Schema:      json.RawMessage(`{"username":{"type":"string","unique":true},"name":{"type":"string"}}`),
	}))

	appID, err := testutils.CreateApplication(testutils.Application{Name: "Uniqueness Probe App", OUID: ts.oUID})
	ts.Require().NoError(err)
	defer func() {
		if err := testutils.DeleteApplication(appID); err != nil {
			ts.T().Logf("Failed to delete application %s: %v", appID, err)
		}
	}()
	ts.createUserAndExpectError(CreateUserRequest{OUID: ts.oUID, Type: "named-member",
		Attributes: json.RawMessage(`{"username":"probe-1","name":"Uniqueness Probe App"}`)}, "USR-1014")

	ts.createdUsers = append(ts.createdUsers, ts.createUserAndExpectSuccess(CreateUserRequest{OUID: ts.oUID,
		Type: "named-member", Attributes: json.RawMessage(`{"username":"probe-2","name":"Uniqueness Probe Two"}`)}))
	_, err = testutils.CreateApplication(testutils.Application{Name: "Uniqueness Probe Two", OUID: ts.oUID})
	ts.Require().Error(err)
	ts.Contains(err.Error(), "APP-1020")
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

// usernameSchema returns a schema with a username, unique or not, and a department.
func usernameSchema(unique bool) json.RawMessage {
	return json.RawMessage(fmt.Sprintf(
		`{"username":{"type":"string","unique":%t},"department":{"type":"string"}}`, unique))
}

// createSchemaWithUsername creates a user type whose username is unique or not.
func (ts *UserUniquenessTestSuite) createSchemaWithUsername(handle string, unique bool) string {
	return ts.createSchema(CreateUserTypeRequest{
		Handle:      handle,
		DisplayName: handle,
		OUID:        ts.oUID,
		Schema:      usernameSchema(unique),
	})
}

// member returns a request to create a user of the given type with the given username.
func (ts *UserUniquenessTestSuite) member(userType, username string) CreateUserRequest {
	return CreateUserRequest{
		OUID:       ts.oUID,
		Type:       userType,
		Attributes: json.RawMessage(fmt.Sprintf(`{"username":%q,"department":"Engineering"}`, username)),
	}
}

// send sends body to path and checks the status, and the error code when one is given.
func (ts *UserUniquenessTestSuite) send(method, path string, body interface{}, status int, code string) {
	jsonData, err := json.Marshal(body)
	ts.Require().NoError(err)
	req, err := http.NewRequest(method, testServerURL+path, bytes.NewBuffer(jsonData))
	ts.Require().NoError(err)
	req.Header.Set("Content-Type", "application/json")

	resp, err := ts.client.Do(req)
	ts.Require().NoError(err)
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	ts.Require().NoError(err)

	ts.Require().Equal(status, resp.StatusCode, string(respBody))
	if code != "" {
		var errorResp ErrorResponse
		ts.Require().NoError(json.Unmarshal(respBody, &errorResp))
		ts.Equal(code, errorResp.Code)
	}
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
