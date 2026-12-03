// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package usertype

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

type CreateUserTypeTestSuite struct {
	suite.Suite
	client         *http.Client
	createdSchemas []string // Track schemas for cleanup
	oUID           string
}

var testUserTypeAPICreateOU = testutils.OrganizationUnit{
	Handle:      "test-user-type-api-create-ou",
	Name:        "Test Organization Unit for User Type API Create",
	Description: "Organization unit created for user type API create testing",
	Parent:      nil,
}

func TestCreateUserTypeTestSuite(t *testing.T) {
	suite.Run(t, new(CreateUserTypeTestSuite))
}

func (ts *CreateUserTypeTestSuite) SetupSuite() {
	ts.client = testutils.GetHTTPClient()
	ts.createdSchemas = []string{}

	// Create organization unit for tests
	ouID, err := testutils.CreateOrganizationUnit(testUserTypeAPICreateOU)
	if err != nil {
		ts.T().Fatalf("Failed to create test organization unit: %v", err)
	}
	ts.oUID = ouID
}

func (ts *CreateUserTypeTestSuite) TearDownSuite() {
	// Clean up created schemas
	for _, schemaID := range ts.createdSchemas {
		ts.deleteSchema(schemaID)
	}

	// Clean up created organization units
	if ts.oUID != "" {
		if err := testutils.DeleteOrganizationUnit(ts.oUID); err != nil {
			ts.T().Logf("Failed to delete test organization unit %s: %v", ts.oUID, err)
		}
	}
}

// TestCreateUserType tests POST /user-types with valid data
func (ts *CreateUserTypeTestSuite) TestCreateUserType() {
	schema := CreateUserTypeRequest{
		Handle:      "employee-schema-test",
		DisplayName: "Employee Schema Test",
		Schema: json.RawMessage(`{
            "given_name": {"type": "string"},
            "family_name": {"type": "string", "required": true},
            "email": {"type": "string", "required": true, "regex": "^[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\\.[a-zA-Z]{2,}$"},
            "department": {"type": "string"},
            "isManager": {"type": "boolean"}
        }`),
	}
	schema.OUID = ts.oUID

	jsonData, err := json.Marshal(schema)
	if err != nil {
		ts.T().Fatalf("Failed to marshal request: %v", err)
	}

	req, err := http.NewRequest("POST", testServerURL+"/user-types", bytes.NewBuffer(jsonData))
	if err != nil {
		ts.T().Fatalf("Failed to create request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := ts.client.Do(req)
	if err != nil {
		ts.T().Fatalf("Failed to send request: %v", err)
	}
	defer resp.Body.Close()

	ts.Assert().Equal(http.StatusCreated, resp.StatusCode, "Should return 201 Created")

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		ts.T().Fatalf("Failed to read response body: %v", err)
	}

	var createdSchema UserType
	err = json.Unmarshal(bodyBytes, &createdSchema)
	if err != nil {
		ts.T().Fatalf("Failed to unmarshal response: %v", err)
	}

	// Verify created schema according to API spec
	ts.Assert().NotEmpty(createdSchema.ID, "Created schema should have ID")
	ts.Assert().Equal(schema.Handle, createdSchema.Handle, "Handle should match")
	ts.Assert().Equal(schema.DisplayName, createdSchema.DisplayName, "Display name should match")
	ts.Assert().JSONEq(string(schema.Schema), string(createdSchema.Schema), "Schema data should match")

	// Track for cleanup
	ts.createdSchemas = append(ts.createdSchemas, createdSchema.ID)
}

// TestCreateUserTypeWithComplexSchema tests POST /user-types with complex JSON schema
func (ts *CreateUserTypeTestSuite) TestCreateUserTypeWithComplexSchema() {
	schema := CreateUserTypeRequest{
		Handle:      "complex-customer-schema",
		DisplayName: "Complex Customer Schema",
		Schema: json.RawMessage(`{
            "personalInfo": {
                "type": "object",
                "properties": {
                    "given_name": {"type": "string"},
                    "family_name": {"type": "string"},
                    "dateOfBirth": {"type": "string", "regex": "^\\d{4}-\\d{2}-\\d{2}$"}
                }
            },
            "contactInfo": {
                "type": "object",
                "properties": {
                    "email": {
                        "type": "string",
                        "required": true,
                        "regex": "^[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\\.[a-zA-Z]{2,}$"
                    },
                    "phone": {"type": "string"},
                    "addresses": {
                        "type": "array",
                        "items": {
                            "type": "object",
                            "properties": {
                                "street": {"type": "string"},
                                "city": {"type": "string", "required": true},
                                "zipCode": {"type": "string"}
                            }
                        }
                    }
                }
            },
            "preferences": {
                "type": "object",
                "properties": {
                    "newsletter": {"type": "boolean"},
                    "theme": {
                        "type": "string",
                        "enum": ["light", "dark", "auto"]
                    }
                }
            }
        }`),
	}
	schema.OUID = ts.oUID

	jsonData, err := json.Marshal(schema)
	if err != nil {
		ts.T().Fatalf("Failed to marshal request: %v", err)
	}

	req, err := http.NewRequest("POST", testServerURL+"/user-types", bytes.NewBuffer(jsonData))
	if err != nil {
		ts.T().Fatalf("Failed to create request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := ts.client.Do(req)
	if err != nil {
		ts.T().Fatalf("Failed to send request: %v", err)
	}
	defer resp.Body.Close()

	ts.Assert().Equal(http.StatusCreated, resp.StatusCode, "Should return 201 Created")

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		ts.T().Fatalf("Failed to read response body: %v", err)
	}

	var createdSchema UserType
	err = json.Unmarshal(bodyBytes, &createdSchema)
	if err != nil {
		ts.T().Fatalf("Failed to unmarshal response: %v", err)
	}

	// Verify complex schema was stored correctly
	ts.Assert().NotEmpty(createdSchema.ID, "Created schema should have ID")
	ts.Assert().Equal(schema.Handle, createdSchema.Handle, "Handle should match")
	ts.Assert().Equal(schema.DisplayName, createdSchema.DisplayName, "Display name should match")
	ts.Assert().JSONEq(string(schema.Schema), string(createdSchema.Schema), "Complex schema data should match")

	// Track for cleanup
	ts.createdSchemas = append(ts.createdSchemas, createdSchema.ID)
}

// TestCreateUserTypeWithDuplicateHandle tests POST /user-types with a duplicate handle
func (ts *CreateUserTypeTestSuite) TestCreateUserTypeWithDuplicateHandle() {
	// First create a schema
	schema1 := CreateUserTypeRequest{
		Handle:      "duplicate-handle-test",
		DisplayName: "Duplicate Handle Test",
		Schema:      json.RawMessage(`{"field1": {"type": "string"}}`),
	}
	schema1.OUID = ts.oUID

	createdID := ts.createSchemaHelper(schema1)
	ts.createdSchemas = append(ts.createdSchemas, createdID)

	// Try to create another schema with same handle and a different display name
	schema2 := CreateUserTypeRequest{
		Handle:      "duplicate-handle-test", // Same handle
		DisplayName: "Duplicate Handle Other Label",
		Schema:      json.RawMessage(`{"field2": {"type": "string"}}`),
	}
	schema2.OUID = ts.oUID

	jsonData, err := json.Marshal(schema2)
	if err != nil {
		ts.T().Fatalf("Failed to marshal request: %v", err)
	}

	req, err := http.NewRequest("POST", testServerURL+"/user-types", bytes.NewBuffer(jsonData))
	if err != nil {
		ts.T().Fatalf("Failed to create request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := ts.client.Do(req)
	if err != nil {
		ts.T().Fatalf("Failed to send request: %v", err)
	}
	defer resp.Body.Close()

	ts.Assert().Equal(http.StatusConflict, resp.StatusCode, "Should return 409 Conflict for duplicate handle")

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		ts.T().Fatalf("Failed to read response body: %v", err)
	}

	var errorResp ErrorResponse
	err = json.Unmarshal(bodyBytes, &errorResp)
	if err != nil {
		ts.T().Fatalf("Failed to unmarshal error response: %v", err)
	}

	ts.Assert().Equal("USRS-1003", errorResp.Code, "Error should be the handle conflict code")
	ts.Assert().NotEmpty(errorResp.Message.DefaultValue, "Error should have message")
}

// TestCreateUserTypesWithSharedOUID ensures multiple schemas can share the same OU.
func (ts *CreateUserTypeTestSuite) TestCreateUserTypesWithSharedOUID() {
	sharedOUID := ts.oUID

	firstSchema := CreateUserTypeRequest{
		Handle:      "shared-ou-schema-one",
		DisplayName: "Shared Ou Schema One",
		Schema:      json.RawMessage(`{"username": {"type": "string", "required": true}}`),
	}
	firstSchema.OUID = sharedOUID

	secondSchema := CreateUserTypeRequest{
		Handle:      "shared-ou-schema-two",
		DisplayName: "Shared Ou Schema Two",
		Schema: json.RawMessage(`{
            "email": {"type": "string", "required": true, "regex": "^[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\\.[a-zA-Z]{2,}$"},
            "enabled": {"type": "boolean"}
        }`),
	}
	secondSchema.OUID = sharedOUID

	firstID := ts.createSchemaHelper(firstSchema)
	ts.createdSchemas = append(ts.createdSchemas, firstID)

	secondID := ts.createSchemaHelper(secondSchema)
	ts.createdSchemas = append(ts.createdSchemas, secondID)

	req, err := http.NewRequest("GET", testServerURL+"/user-types/"+secondID, nil)
	if err != nil {
		ts.T().Fatalf("Failed to create schema retrieval request: %v", err)
	}

	resp, err := ts.client.Do(req)
	if err != nil {
		ts.T().Fatalf("Failed to retrieve schema: %v", err)
	}
	defer resp.Body.Close()

	ts.Assert().Equal(http.StatusOK, resp.StatusCode, "Should fetch newly created schema")

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		ts.T().Fatalf("Failed to read schema response body: %v", err)
	}

	var retrievedSchema UserType
	if err := json.Unmarshal(bodyBytes, &retrievedSchema); err != nil {
		ts.T().Fatalf("Failed to unmarshal schema response: %v", err)
	}

	ts.Assert().Equal(sharedOUID, retrievedSchema.OUID,
		"Schema should retain the shared OU ID")
}

// TestCreateUserTypeWithInvalidData tests POST /user-types with invalid request data
func (ts *CreateUserTypeTestSuite) TestCreateUserTypeWithInvalidData() {
	testCases := []struct {
		name        string
		requestBody string
	}{
		{
			name:        "empty handle",
			requestBody: `{"handle": "", "displayName": "Test Schema", "schema": {"field": {"type": "string"}}}`,
		},
		{
			name:        "missing handle",
			requestBody: `{"displayName": "Test Schema", "schema": {"field": {"type": "string"}}}`,
		},
		{
			name:        "empty display name",
			requestBody: `{"handle": "test-schema", "displayName": "", "schema": {"field": {"type": "string"}}}`,
		},
		{
			name:        "missing display name",
			requestBody: `{"handle": "test-schema", "schema": {"field": {"type": "string"}}}`,
		},
		{
			name:        "empty schema",
			requestBody: `{"handle": "test-schema", "displayName": "Test Schema", "schema": {}}`,
		},
		{
			name:        "missing schema",
			requestBody: `{"handle": "test-schema", "displayName": "Test Schema"}`,
		},
		{
			name:        "invalid JSON",
			requestBody: `{"handle": "test-schema", "displayName": "Test Schema", "schema": invalid}`,
		},
		{
			name:        "malformed JSON",
			requestBody: `{"handle": "test-schema", "displayName": "Test Schema"`,
		},
		{
			name: "non-boolean required flag",
			requestBody: `{"handle": "bad-required", "displayName": "Bad Required", ` +
				`"schema": {"email": {"type": "string", "required": "true"}}}`,
		},
	}

	for _, tc := range testCases {
		ts.T().Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequest("POST", testServerURL+"/user-types", bytes.NewBufferString(tc.requestBody))
			if err != nil {
				t.Fatalf("Failed to create request: %v", err)
			}
			req.Header.Set("Content-Type", "application/json")

			resp, err := ts.client.Do(req)
			if err != nil {
				t.Fatalf("Failed to send request: %v", err)
			}
			defer resp.Body.Close()

			ts.Assert().Equal(http.StatusBadRequest, resp.StatusCode, "Should return 400 Bad Request for: %s", tc.name)

			bodyBytes, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatalf("Failed to read response body: %v", err)
			}

			var errorResp ErrorResponse
			err = json.Unmarshal(bodyBytes, &errorResp)
			if err != nil {
				t.Fatalf("Failed to unmarshal error response: %v", err)
			}

			ts.Assert().NotEmpty(errorResp.Code, "Error should have code")
			ts.Assert().NotEmpty(errorResp.Message.DefaultValue, "Error should have message")
		})
	}
}

// TestCreateUserTypeWithInvalidHandle tests POST /user-types with a handle that has an invalid format
func (ts *CreateUserTypeTestSuite) TestCreateUserTypeWithInvalidHandle() {
	invalidHandles := map[string]string{
		"upper case":         "Invalid-Handle",
		"space":              "invalid handle",
		"leading hyphen":     "-invalid-handle",
		"trailing hyphen":    "invalid-handle-",
		"leading underscore": "_invalid_handle",
		"dot":                "invalid.handle",
		"longer than 100":    strings.Repeat("a", 101),
	}

	for name, handle := range invalidHandles {
		ts.T().Run(name, func(t *testing.T) {
			status, errorResp := ts.postUserType(CreateUserTypeRequest{
				Handle:      handle,
				DisplayName: "Invalid Handle",
				OUID:        ts.oUID,
				Schema:      json.RawMessage(`{"field": {"type": "string"}}`),
			})

			ts.Assert().Equal(http.StatusBadRequest, status, "Should return 400 Bad Request for: %s", name)
			if len(handle) <= 100 {
				ts.Assert().Equal("USRS-1016", errorResp.Code, "Error should be the invalid handle code")
			}
		})
	}
}

// TestCreateUserTypeWithTOTPCredential tests that a credential attribute named totp is refused, since an
// authenticator app is stored as the system-managed totp credential, while a totp attribute that is not a
// credential is accepted.
func (ts *CreateUserTypeTestSuite) TestCreateUserTypeWithTOTPCredential() {
	status, errorResp := ts.postUserType(CreateUserTypeRequest{
		Handle:      "totp-credential",
		DisplayName: "TOTP Credential",
		OUID:        ts.oUID,
		Schema:      json.RawMessage(`{"email": {"type": "string"}, "totp": {"type": "string", "credential": true}}`),
	})

	ts.Equal(http.StatusBadRequest, status)
	ts.Contains(errorResp.Description.DefaultValue, "reserved for authenticator apps")

	createdID := ts.createSchemaHelper(CreateUserTypeRequest{
		Handle:      "totp-attribute",
		DisplayName: "TOTP Attribute",
		Schema:      json.RawMessage(`{"totp": {"type": "string"}}`),
	})
	ts.createdSchemas = append(ts.createdSchemas, createdID)
}

// TestCreateUserTypesWithSameDisplayName tests that the display name is not unique
func (ts *CreateUserTypeTestSuite) TestCreateUserTypesWithSameDisplayName() {
	for _, handle := range []string{"same-display-name-1", "same-display-name-2"} {
		createdID := ts.createSchemaHelper(CreateUserTypeRequest{
			Handle:      handle,
			DisplayName: "Same Display Name",
			Schema:      json.RawMessage(`{"field": {"type": "string"}}`),
		})
		ts.createdSchemas = append(ts.createdSchemas, createdID)
	}
}

// TestCreateUserTypeWithAgentTypeHandle tests that a handle is unique only within its category, so a
// user type can take the handle of the `default` agent type.
func (ts *CreateUserTypeTestSuite) TestCreateUserTypeWithAgentTypeHandle() {
	createdID := ts.createSchemaHelper(CreateUserTypeRequest{
		Handle:      "default",
		DisplayName: "Default User Type",
		Schema:      json.RawMessage(`{"field": {"type": "string"}}`),
	})
	ts.createdSchemas = append(ts.createdSchemas, createdID)
}

// TestCreateUserTypeWithoutContentType tests POST /user-types without Content-Type header
func (ts *CreateUserTypeTestSuite) TestCreateUserTypeWithoutContentType() {
	schema := CreateUserTypeRequest{
		Handle:      "no-content-type-test",
		DisplayName: "No Content Type Test",
		Schema:      json.RawMessage(`{"field": {"type": "string"}}`),
	}
	schema.OUID = ts.oUID

	jsonData, err := json.Marshal(schema)
	if err != nil {
		ts.T().Fatalf("Failed to marshal request: %v", err)
	}

	req, err := http.NewRequest("POST", testServerURL+"/user-types", bytes.NewBuffer(jsonData))
	if err != nil {
		ts.T().Fatalf("Failed to create request: %v", err)
	}
	// Intentionally not setting Content-Type header

	resp, err := ts.client.Do(req)
	if err != nil {
		ts.T().Fatalf("Failed to send request: %v", err)
	}
	defer resp.Body.Close()

	// Should handle gracefully, either accept or reject with appropriate error
	ts.Assert().True(resp.StatusCode == http.StatusBadRequest ||
		resp.StatusCode == http.StatusCreated ||
		resp.StatusCode == http.StatusUnsupportedMediaType,
		"Should handle missing content-type appropriately, got status: %d", resp.StatusCode)

	// Clean up if created successfully
	if resp.StatusCode == http.StatusCreated {
		bodyBytes, _ := io.ReadAll(resp.Body)
		var createdSchema UserType
		if json.Unmarshal(bodyBytes, &createdSchema) == nil {
			ts.createdSchemas = append(ts.createdSchemas, createdSchema.ID)
		}
	}
}

// Helper function to create a schema and return its ID
func (ts *CreateUserTypeTestSuite) createSchemaHelper(schema CreateUserTypeRequest) string {
	if schema.OUID == "" {
		schema.OUID = ts.oUID
	}

	jsonData, err := json.Marshal(schema)
	if err != nil {
		ts.T().Fatalf("Failed to marshal request: %v", err)
	}

	req, err := http.NewRequest("POST", testServerURL+"/user-types", bytes.NewBuffer(jsonData))
	if err != nil {
		ts.T().Fatalf("Failed to create request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := ts.client.Do(req)
	if err != nil {
		ts.T().Fatalf("Failed to send request: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(resp.Body)
		ts.T().Fatalf("Expected status 201, got %d. Response: %s", resp.StatusCode, string(body))
	}

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		ts.T().Fatalf("Failed to read response body: %v", err)
	}

	var createdSchema UserType
	err = json.Unmarshal(bodyBytes, &createdSchema)
	if err != nil {
		ts.T().Fatalf("Failed to unmarshal response: %v", err)
	}

	return createdSchema.ID
}

// Helper function to delete a schema
func (ts *CreateUserTypeTestSuite) deleteSchema(schemaID string) {
	req, err := http.NewRequest("DELETE", testServerURL+"/user-types/"+schemaID, nil)
	if err != nil {
		return
	}

	resp, err := ts.client.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusNotFound {
		body, _ := io.ReadAll(resp.Body)
		ts.T().Logf("Failed to delete schema %s: status %d, body: %s", schemaID, resp.StatusCode, string(body))
	}
}

// postUserType posts a user type and returns the status code and the decoded error response.
func (ts *CreateUserTypeTestSuite) postUserType(schema CreateUserTypeRequest) (int, ErrorResponse) {
	jsonData, err := json.Marshal(schema)
	if err != nil {
		ts.T().Fatalf("Failed to marshal request: %v", err)
	}

	req, err := http.NewRequest("POST", testServerURL+"/user-types", bytes.NewBuffer(jsonData))
	if err != nil {
		ts.T().Fatalf("Failed to create request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := ts.client.Do(req)
	if err != nil {
		ts.T().Fatalf("Failed to send request: %v", err)
	}
	defer resp.Body.Close()

	var errorResp ErrorResponse
	if resp.StatusCode != http.StatusCreated {
		bodyBytes, err := io.ReadAll(resp.Body)
		if err != nil {
			ts.T().Fatalf("Failed to read response body: %v", err)
		}
		_ = json.Unmarshal(bodyBytes, &errorResp)
	}

	return resp.StatusCode, errorResp
}

// getUserType fetches a user type by ID.
func (ts *CreateUserTypeTestSuite) getUserType(schemaID string) UserType {
	resp, err := ts.client.Get(testServerURL + "/user-types/" + schemaID)
	ts.Require().NoError(err)
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusOK, resp.StatusCode, string(bodyBytes))

	var userType UserType
	ts.Require().NoError(json.Unmarshal(bodyBytes, &userType))
	return userType
}

// TestCreateUserTypeWithPrimaryContacts tests that explicit primary contact mappings are stored.
func (ts *CreateUserTypeTestSuite) TestCreateUserTypeWithPrimaryContacts() {
	attrs := &SystemAttributes{Display: "workEmail", PrimaryEmail: "recoveryEmail", PrimaryMobile: "phone"}
	schemaID := ts.createSchemaHelper(CreateUserTypeRequest{
		Handle:           "primary-contact-explicit",
		DisplayName:      "Primary Contact Explicit",
		SystemAttributes: attrs,
		Schema: json.RawMessage(`{
			"workEmail": {"type": "email", "required": true, "unique": true},
			"recoveryEmail": {"type": "email"},
			"phone": {"type": "mobile"}
		}`),
	})
	ts.createdSchemas = append(ts.createdSchemas, schemaID)

	ts.Equal(attrs, ts.getUserType(schemaID).SystemAttributes)
}

// TestCreateUserTypeDefaultsSolePrimaryContacts tests that omitted mappings default to the
// only top-level attribute of each contact type.
func (ts *CreateUserTypeTestSuite) TestCreateUserTypeDefaultsSolePrimaryContacts() {
	schemaID := ts.createSchemaHelper(CreateUserTypeRequest{
		Handle:      "primary-contact-default",
		DisplayName: "Primary Contact Default",
		Schema: json.RawMessage(`{
			"workEmail": {"type": "email"},
			"phone": {"type": "mobile"},
			"profile": {"type": "object", "properties": {"email": {"type": "email"}}}
		}`),
	})
	ts.createdSchemas = append(ts.createdSchemas, schemaID)

	ts.Equal(&SystemAttributes{PrimaryEmail: "workEmail", PrimaryMobile: "phone"},
		ts.getUserType(schemaID).SystemAttributes)
}

// TestCreateUserTypeLeavesAmbiguousPrimaryContactUnset tests that an omitted mapping stays unset
// when several top-level attributes share the contact type.
func (ts *CreateUserTypeTestSuite) TestCreateUserTypeLeavesAmbiguousPrimaryContactUnset() {
	schemaID := ts.createSchemaHelper(CreateUserTypeRequest{
		Handle:      "primary-contact-ambiguous",
		DisplayName: "Primary Contact Ambiguous",
		Schema: json.RawMessage(`{
			"workEmail": {"type": "email"},
			"recoveryEmail": {"type": "email"},
			"phone": {"type": "mobile"}
		}`),
	})
	ts.createdSchemas = append(ts.createdSchemas, schemaID)

	ts.Equal(&SystemAttributes{PrimaryMobile: "phone"}, ts.getUserType(schemaID).SystemAttributes)
}

// TestCreateUserTypeWithInvalidPrimaryContacts tests that each invalid mapping returns a distinct error.
func (ts *CreateUserTypeTestSuite) TestCreateUserTypeWithInvalidPrimaryContacts() {
	schema := json.RawMessage(`{
		"workEmail": {"type": "email"},
		"recoveryEmail": {"type": "email"},
		"phone": {"type": "mobile"},
		"profile": {"type": "object", "properties": {"email": {"type": "email"}}}
	}`)
	testCases := []struct {
		name         string
		attrs        *SystemAttributes
		expectedCode string
	}{
		{"unknown attribute", &SystemAttributes{PrimaryEmail: "missing"}, "USRS-1018"},
		{"nested attribute", &SystemAttributes{PrimaryEmail: "profile.email"}, "USRS-1018"},
		{"type mismatch", &SystemAttributes{PrimaryEmail: "phone"}, "USRS-1019"},
	}

	for _, tc := range testCases {
		ts.Run(tc.name, func() {
			status, errResp := ts.postUserType(CreateUserTypeRequest{
				Handle:           "primary-contact-invalid",
				DisplayName:      "Primary Contact Invalid",
				OUID:             ts.oUID,
				SystemAttributes: tc.attrs,
				Schema:           schema,
			})
			ts.Equal(http.StatusBadRequest, status)
			ts.Equal(tc.expectedCode, errResp.Code)
		})
	}
}

// TestCreateUserTypeWithContactEnum tests that enum is rejected on contact types, including array items.
func (ts *CreateUserTypeTestSuite) TestCreateUserTypeWithContactEnum() {
	for _, schema := range []string{
		`{"workEmail": {"type": "email", "enum": ["a@example.com"]}}`,
		`{"phones": {"type": "array", "items": {"type": "mobile", "enum": ["+123"]}}}`,
	} {
		status, errResp := ts.postUserType(CreateUserTypeRequest{
			Handle:      "contact-enum",
			DisplayName: "Contact Enum",
			OUID:        ts.oUID,
			Schema:      json.RawMessage(schema),
		})
		ts.Equal(http.StatusBadRequest, status, schema)
		ts.Equal("USRS-1004", errResp.Code, schema)
	}
}
