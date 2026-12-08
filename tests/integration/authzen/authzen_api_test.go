// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package authzen

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	authzenOUHandle                 = "authzen-test-ou"
	authzenUserTypeName             = "authzen-person"
	authzenResourceIdentifier       = "authzen-booking-api"
	authzenBookingApprovePermission = "booking:approve"
	authzenBookingPermission        = "booking"
	authzenFlatResourceIdentifier   = "authzen-flat-api"
	authzenOtherResourceIdentifier  = "authzen-invoice-api"
)

var authzenServerURL = testutils.TestServerURL

type AuthZENAPITestSuite struct {
	suite.Suite

	ouID             string
	userTypeID       string
	userID           string
	deniedUserID     string
	resourceServerID string
	otherServerID    string
	resourceID       string
	roleID           string

	subtreeUserID string
	subtreeRoleID string

	flatServerID   string
	flatResourceID string
	flatRoleID     string
	flatPermission string

	readPermission    string
	writePermission   string
	approvePermission string
	otherPermission   string
}

func TestAuthZENAPITestSuite(t *testing.T) {
	suite.Run(t, new(AuthZENAPITestSuite))
}

func (ts *AuthZENAPITestSuite) SetupSuite() {
	ouID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle:      authzenOUHandle,
		Name:        "AuthZEN Test OU",
		Description: "Organization unit for AuthZEN integration tests",
	})
	ts.Require().NoError(err, "create AuthZEN test OU")
	ts.ouID = ouID

	userTypeID, err := testutils.CreateUserType(testutils.UserType{
		Handle:      authzenUserTypeName,
		DisplayName: "Authzen Person",
		OUID:        ts.ouID,
		Schema: map[string]interface{}{
			"username": map[string]interface{}{"type": "string"},
		},
	})
	ts.Require().NoError(err, "create AuthZEN user type")
	ts.userTypeID = userTypeID

	userID, err := testutils.CreateUser(testutils.User{
		Type:       authzenUserTypeName,
		OUID:       ts.ouID,
		Attributes: json.RawMessage(`{"username": "authzen-user"}`),
	})
	ts.Require().NoError(err, "create AuthZEN subject user")
	ts.userID = userID

	deniedUserID, err := testutils.CreateUser(testutils.User{
		Type:       authzenUserTypeName,
		OUID:       ts.ouID,
		Attributes: json.RawMessage(`{"username": "authzen-denied-user"}`),
	})
	ts.Require().NoError(err, "create AuthZEN denied subject user")
	ts.deniedUserID = deniedUserID

	resourceServer, err := createResourceServer(testutils.ResourceServer{
		Name:                    "AuthZEN Booking API",
		Description:             "Resource server for AuthZEN integration tests",
		Identifier:              authzenResourceIdentifier,
		OUID:                    ts.ouID,
		HierarchicalPermissions: true,
	})
	ts.Require().NoError(err, "create AuthZEN resource server")
	ts.resourceServerID = resourceServer.ID

	otherServer, err := createResourceServer(testutils.ResourceServer{
		Name:        "AuthZEN Invoice API",
		Description: "Second resource server for AuthZEN integration tests",
		Identifier:  authzenOtherResourceIdentifier,
		OUID:        ts.ouID,
	})
	ts.Require().NoError(err, "create second AuthZEN resource server")
	ts.otherServerID = otherServer.ID

	readAction, err := createAction(
		ts.resourceServerID,
		"",
		testutils.Action{Name: "Read bookings", Handle: "read", Description: "Read bookings"},
	)
	ts.Require().NoError(err, "create read action")
	ts.readPermission = readAction.Permission

	writeAction, err := createAction(
		ts.resourceServerID,
		"",
		testutils.Action{Name: "Write bookings", Handle: "write", Description: "Write bookings"},
	)
	ts.Require().NoError(err, "create write action")
	ts.writePermission = writeAction.Permission

	otherAction, err := createAction(
		ts.otherServerID,
		"",
		testutils.Action{Name: "Read invoices", Handle: "invoice-read", Description: "Read invoices"},
	)
	ts.Require().NoError(err, "create invoice read action")
	ts.otherPermission = otherAction.Permission

	resource, err := createResource(ts.resourceServerID, createResourceRequest{
		Name:        "Booking",
		Handle:      "booking",
		Description: "Booking resource",
	})
	ts.Require().NoError(err, "create AuthZEN resource")
	ts.resourceID = resource.ID

	approveAction, err := createAction(
		ts.resourceServerID,
		ts.resourceID,
		testutils.Action{Name: "Approve booking", Handle: "approve", Description: "Approve booking"},
	)
	ts.Require().NoError(err, "create approve action")
	ts.approvePermission = approveAction.Permission

	roleID, err := testutils.CreateRole(testutils.Role{
		Name:        "AuthZEN Booking Reader",
		Description: "Role granting selected AuthZEN permissions",
		OUID:        ts.ouID,
		Permissions: []testutils.ResourcePermissions{
			{
				ResourceServerID: ts.resourceServerID,
				Permissions:      []string{ts.readPermission, ts.approvePermission},
			},
		},
		Assignments: []testutils.Assignment{
			{ID: ts.userID, Type: "user"},
		},
	})
	ts.Require().NoError(err, "create AuthZEN test role")
	ts.roleID = roleID

	// A second subject granted the booking resource itself rather than any action beneath it. The
	// resource carries a permission of its own, and granting it grants what it contains.
	subtreeUserID, err := testutils.CreateUser(testutils.User{
		Type:       authzenUserTypeName,
		OUID:       ts.ouID,
		Attributes: json.RawMessage(`{"username": "authzen-subtree-user"}`),
	})
	ts.Require().NoError(err, "create AuthZEN subtree subject user")
	ts.subtreeUserID = subtreeUserID

	subtreeRoleID, err := testutils.CreateRole(testutils.Role{
		Name:        "AuthZEN Booking Manager",
		Description: "Role granting the booking resource rather than its actions",
		OUID:        ts.ouID,
		Permissions: []testutils.ResourcePermissions{
			{
				ResourceServerID: ts.resourceServerID,
				Permissions:      []string{resource.Permission},
			},
		},
		Assignments: []testutils.Assignment{
			{ID: ts.subtreeUserID, Type: "user"},
		},
	})
	ts.Require().NoError(err, "create AuthZEN subtree role")
	ts.subtreeRoleID = subtreeRoleID

	// A resource server that has not declared its permissions hierarchical. The same shape of grant
	// must authorize nothing but itself there, since what a scope string means belongs to the
	// resource server rather than to the way the string happens to be built.
	flatServer, err := createResourceServer(testutils.ResourceServer{
		Name:        "AuthZEN Flat API",
		Description: "Resource server that does not declare hierarchical permissions",
		Identifier:  authzenFlatResourceIdentifier,
		OUID:        ts.ouID,
	})
	ts.Require().NoError(err, "create flat resource server")
	ts.flatServerID = flatServer.ID

	flatResource, err := createResource(ts.flatServerID, createResourceRequest{
		Name:        "Booking",
		Handle:      "booking",
		Description: "Booking resource on a non-hierarchical server",
	})
	ts.Require().NoError(err, "create flat resource")
	ts.flatResourceID = flatResource.ID

	flatApprove, err := createAction(
		ts.flatServerID,
		ts.flatResourceID,
		testutils.Action{Name: "Approve booking", Handle: "approve", Description: "Approve booking"},
	)
	ts.Require().NoError(err, "create flat approve action")
	ts.flatPermission = flatApprove.Permission

	flatRoleID, err := testutils.CreateRole(testutils.Role{
		Name:        "AuthZEN Flat Booking Manager",
		Description: "Grants the booking resource on a non-hierarchical server",
		OUID:        ts.ouID,
		Permissions: []testutils.ResourcePermissions{
			{ResourceServerID: ts.flatServerID, Permissions: []string{flatResource.Permission}},
		},
		Assignments: []testutils.Assignment{
			{ID: ts.subtreeUserID, Type: "user"},
		},
	})
	ts.Require().NoError(err, "create flat role")
	ts.flatRoleID = flatRoleID
}

func (ts *AuthZENAPITestSuite) TearDownSuite() {
	if ts.flatRoleID != "" {
		_ = testutils.DeleteRole(ts.flatRoleID)
	}
	if ts.subtreeRoleID != "" {
		_ = testutils.DeleteRole(ts.subtreeRoleID)
	}
	if ts.roleID != "" {
		_ = testutils.DeleteRole(ts.roleID)
	}
	if ts.resourceServerID != "" {
		ts.NoError(testutils.DeleteResourceServerWithChildren(ts.resourceServerID))
	}
	if ts.otherServerID != "" {
		ts.NoError(testutils.DeleteResourceServerWithChildren(ts.otherServerID))
	}
	if ts.flatServerID != "" {
		ts.NoError(testutils.DeleteResourceServerWithChildren(ts.flatServerID))
	}
	if ts.subtreeUserID != "" {
		ts.NoError(testutils.DeleteUser(ts.subtreeUserID))
	}
	if ts.deniedUserID != "" {
		_ = testutils.DeleteUser(ts.deniedUserID)
	}
	if ts.userID != "" {
		_ = testutils.DeleteUser(ts.userID)
	}
	if ts.userTypeID != "" {
		_ = testutils.DeleteUserType(ts.userTypeID)
	}
	if ts.ouID != "" {
		_ = testutils.DeleteOrganizationUnit(ts.ouID)
	}
}

func (ts *AuthZENAPITestSuite) TestMetadataDiscovery() {
	resp, body := ts.doRequest(http.MethodGet, "/.well-known/authzen-configuration", nil)
	ts.Require().Equal(http.StatusOK, resp.StatusCode, string(body))

	var metadata metadataResponse
	ts.Require().NoError(json.Unmarshal(body, &metadata))
	ts.Equal(authzenServerURL, metadata.PolicyDecisionPoint)
	ts.Equal(authzenServerURL+"/access/v1/evaluation", metadata.AccessEvaluationEndpoint)
	ts.Equal(authzenServerURL+"/access/v1/evaluations", metadata.AccessEvaluationsEndpoint)
	ts.Equal(authzenServerURL+"/access/v1/search/action", metadata.SearchActionEndpoint)
}

func (ts *AuthZENAPITestSuite) TestMetadataDiscoveryDoesNotRequireDirectAuthSecret() {
	resp, body := ts.doUnauthenticatedRequest(http.MethodGet, "/.well-known/authzen-configuration", nil, nil)
	ts.Require().Equal(http.StatusOK, resp.StatusCode, string(body))

	var metadata metadataResponse
	ts.Require().NoError(json.Unmarshal(body, &metadata))
	ts.Equal(authzenServerURL, metadata.PolicyDecisionPoint)
}

func (ts *AuthZENAPITestSuite) TestAccessEndpointsRequireDirectAuthSecret() {
	accessEndpoints := []struct {
		name string
		path string
		body []byte
	}{
		{
			name: "single evaluation",
			path: "/access/v1/evaluation",
			body: mustJSON(evaluationRequest{
				Subject:  subject{Type: "user", ID: ts.userID},
				Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
				Action:   action{Name: ts.readPermission},
			}),
		},
		{
			name: "batch evaluations",
			path: "/access/v1/evaluations",
			body: mustJSON(evaluationsRequest{
				Evaluations: []evaluationRequest{
					{
						Subject:  subject{Type: "user", ID: ts.userID},
						Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
						Action:   action{Name: ts.readPermission},
					},
				},
			}),
		},
		{
			name: "action search",
			path: "/access/v1/search/action",
			body: mustJSON(searchActionRequest{
				Subject:  subject{Type: "user", ID: ts.userID},
				Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
			}),
		},
	}

	for _, endpoint := range accessEndpoints {
		ts.Run(endpoint.name+" missing secret", func() {
			resp, body := ts.doUnauthenticatedRequest(http.MethodPost, endpoint.path, endpoint.body, nil)
			ts.Require().Equal(http.StatusUnauthorized, resp.StatusCode, string(body))

			var errResp testutils.ErrorResponse
			ts.Require().NoError(json.Unmarshal(body, &errResp))
			ts.Equal("AUTH-4010", errResp.Code)
		})

		ts.Run(endpoint.name+" wrong secret", func() {
			resp, body := ts.doUnauthenticatedRequest(http.MethodPost, endpoint.path, endpoint.body, map[string]string{
				testutils.DirectAuthHeaderName: "wrong-secret",
			})
			ts.Require().Equal(http.StatusUnauthorized, resp.StatusCode, string(body))

			var errResp testutils.ErrorResponse
			ts.Require().NoError(json.Unmarshal(body, &errResp))
			ts.Equal("AUTH-4010", errResp.Code)
		})

		ts.Run(endpoint.name+" valid secret", func() {
			resp, body := ts.doUnauthenticatedRequest(http.MethodPost, endpoint.path, endpoint.body, map[string]string{
				testutils.DirectAuthHeaderName: testutils.DirectAuthHeaderValue,
			})
			ts.Require().Equal(http.StatusOK, resp.StatusCode, string(body))
		})
	}
}

func (ts *AuthZENAPITestSuite) TestEvaluateAccessAllowedAndDenied() {
	allowed := ts.evaluate(evaluationRequest{
		Subject: subject{Type: "user", ID: ts.userID},
		Resource: resource{
			Type: authzenResourceIdentifier,
			ID:   ts.resourceID,
		},
		Action: action{Name: ts.readPermission},
	})
	ts.True(allowed.Decision)
	ts.Empty(allowed.Context)

	denied := ts.evaluate(evaluationRequest{
		Subject: subject{Type: "user", ID: ts.userID},
		Resource: resource{
			Type: authzenResourceIdentifier,
			ID:   ts.resourceID,
		},
		Action: action{Name: ts.writePermission},
	})
	ts.False(denied.Decision)
	ts.Equal("Subject is not authorized to perform the requested action", denied.Context["reason"])
}

func (ts *AuthZENAPITestSuite) TestEvaluateAccessDeniedUser() {
	denied := ts.evaluate(evaluationRequest{
		Subject:  subject{Type: "user", ID: ts.deniedUserID},
		Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
		Action:   action{Name: ts.readPermission},
	})
	ts.False(denied.Decision)
	ts.Equal("Subject is not authorized to perform the requested action", denied.Context["reason"])

	unknownAction := ts.evaluate(evaluationRequest{
		Subject:  subject{Type: "user", ID: ts.deniedUserID},
		Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
		Action:   action{Name: "archive"},
	})
	ts.False(unknownAction.Decision)
	ts.Equal(
		"Action archive is not registered on the resource server",
		errorMessage(unknownAction.Context),
	)
}

func (ts *AuthZENAPITestSuite) TestEvaluateAccessResourceIDDoesNotScopeCurrentDecisions() {
	tests := []struct {
		name       string
		resourceID string
	}{
		{
			name:       "created resource id",
			resourceID: ts.resourceID,
		},
		{
			name:       "generic resource id",
			resourceID: "booking-1",
		},
		{
			name:       "different resource id",
			resourceID: "booking-2",
		},
		{
			name:       "empty resource id",
			resourceID: "",
		},
	}

	for _, tc := range tests {
		ts.Run(tc.name, func() {
			result := ts.evaluate(evaluationRequest{
				Subject:  subject{Type: "user", ID: ts.userID},
				Resource: resource{Type: authzenResourceIdentifier, ID: tc.resourceID},
				Action:   action{Name: ts.approvePermission},
			})
			ts.True(result.Decision)
		})
	}
}

func (ts *AuthZENAPITestSuite) TestEvaluateAccessRejectsCrossResourceServerPermission() {
	tests := []struct {
		name         string
		resourceType string
		permission   string
	}{
		{
			name:         "invoice permission against booking server",
			resourceType: authzenResourceIdentifier,
			permission:   ts.otherPermission,
		},
		{
			name:         "booking permission against invoice server",
			resourceType: authzenOtherResourceIdentifier,
			permission:   ts.readPermission,
		},
	}

	for _, tc := range tests {
		ts.Run(tc.name, func() {
			result := ts.evaluate(evaluationRequest{
				Subject:  subject{Type: "user", ID: ts.userID},
				Resource: resource{Type: tc.resourceType, ID: "resource-1"},
				Action:   action{Name: tc.permission},
			})
			ts.False(result.Decision)
			ts.Contains(errorMessage(result.Context), "is not registered on the resource server")
		})
	}
}

func (ts *AuthZENAPITestSuite) TestEvaluateAccessRejectsUnknownSubject() {
	resp, body := ts.doRequest(http.MethodPost, "/access/v1/evaluation", mustJSON(evaluationRequest{
		Subject:  subject{Type: "user", ID: "00000000-0000-0000-0000-000000000000"},
		Resource: resource{Type: authzenResourceIdentifier, ID: "booking-1"},
		Action:   action{Name: ts.readPermission},
	}))
	ts.Require().Equal(http.StatusBadRequest, resp.StatusCode, string(body))

	var errResp errorResponse
	ts.Require().NoError(json.Unmarshal(body, &errResp))
	ts.Equal("Invalid subject", errResp.Error)
}

func (ts *AuthZENAPITestSuite) TestEvaluateAccessReturnsDecisionForUnknownResourceAndAction() {
	unknownResource := ts.evaluate(evaluationRequest{
		Subject:  subject{Type: "user", ID: ts.userID},
		Resource: resource{Type: "authzen-unknown", ID: "booking-1"},
		Action:   action{Name: "authzen-unknown:read"},
	})
	ts.False(unknownResource.Decision)
	ts.Equal("Resource not found", errorMessage(unknownResource.Context))

	unknownAction := ts.evaluate(evaluationRequest{
		Subject:  subject{Type: "user", ID: ts.userID},
		Resource: resource{Type: authzenResourceIdentifier, ID: "booking-1"},
		Action:   action{Name: "archive"},
	})
	ts.False(unknownAction.Decision)
	ts.Equal(
		"Action archive is not registered on the resource server",
		errorMessage(unknownAction.Context),
	)
}

func (ts *AuthZENAPITestSuite) TestEvaluateAccessValidationErrors() {
	tests := []struct {
		name  string
		body  string
		error string
	}{
		{
			name:  "malformed JSON",
			body:  `{`,
			error: "Invalid request format",
		},
		{
			name:  "empty request body",
			body:  ``,
			error: "Invalid request format",
		},
		{
			name: "wrong subject data type",
			body: fmt.Sprintf(`{"subject":"%s","resource":{"type":%q,"id":"booking-1"},"action":{"name":%q}}`,
				ts.userID, authzenResourceIdentifier, ts.readPermission),
			error: "Invalid request format",
		},
		{
			name: "empty subject id",
			body: fmt.Sprintf(`{"subject":{"type":"user","id":""},"resource":{"type":%q,"id":"booking-1"},"action":{"name":%q}}`,
				authzenResourceIdentifier, ts.readPermission),
			error: "Missing subject",
		},
		{
			name: "missing subject",
			body: fmt.Sprintf(`{"resource":{"type":%q,"id":"booking-1"},"action":{"name":%q}}`,
				authzenResourceIdentifier, ts.readPermission),
			error: "Missing subject",
		},
		{
			name: "empty resource type",
			body: fmt.Sprintf(`{"subject":{"type":"user","id":%q},"resource":{"type":"","id":"booking-1"},"action":{"name":%q}}`,
				ts.userID, ts.readPermission),
			error: "Missing resource",
		},
		{
			name: "missing resource",
			body: fmt.Sprintf(`{"subject":{"type":"user","id":%q},"action":{"name":%q}}`,
				ts.userID, ts.readPermission),
			error: "Missing resource",
		},
		{
			name: "empty action name",
			body: fmt.Sprintf(`{"subject":{"type":"user","id":%q},"resource":{"type":%q,"id":"booking-1"},"action":{"name":""}}`,
				ts.userID, authzenResourceIdentifier),
			error: "Missing action",
		},
		{
			name: "missing action",
			body: fmt.Sprintf(`{"subject":{"type":"user","id":%q},"resource":{"type":%q,"id":"booking-1"}}`,
				ts.userID, authzenResourceIdentifier),
			error: "Missing action",
		},
	}

	for _, tc := range tests {
		ts.Run(tc.name, func() {
			resp, body := ts.doRequest(http.MethodPost, "/access/v1/evaluation", []byte(tc.body))
			ts.Equal(http.StatusBadRequest, resp.StatusCode, string(body))

			var errResp errorResponse
			ts.Require().NoError(json.Unmarshal(body, &errResp))
			ts.Equal(tc.error, errResp.Error)
		})
	}
}

func (ts *AuthZENAPITestSuite) TestEvaluateAccessIgnoresUnknownJSONFields() {
	body := fmt.Sprintf(`{
		"subject": {"type": "user", "id": %q, "tenant": "ignored"},
		"resource": {"type": %q, "id": %q, "owner": "ignored"},
		"action": {"name": %q, "risk": "ignored"},
		"unknown": "ignored"
	}`, ts.userID, authzenResourceIdentifier, ts.resourceID, ts.readPermission)

	resp, payload := ts.doRequest(http.MethodPost, "/access/v1/evaluation", []byte(body))
	ts.Require().Equal(http.StatusOK, resp.StatusCode, string(payload))

	var result evaluationResponse
	ts.Require().NoError(json.Unmarshal(payload, &result))
	ts.True(result.Decision)
}

func (ts *AuthZENAPITestSuite) TestEvaluateAccessContentTypeIsNotEnforced() {
	payload := mustJSON(evaluationRequest{
		Subject:  subject{Type: "user", ID: ts.userID},
		Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
		Action:   action{Name: ts.readPermission},
	})

	tests := []struct {
		name        string
		contentType *string
	}{
		{
			name: "without content type",
		},
		{
			name:        "text plain content type",
			contentType: stringPtr("text/plain"),
		},
	}

	for _, tc := range tests {
		ts.Run(tc.name, func() {
			resp, body := ts.doRawRequest(http.MethodPost, "/access/v1/evaluation", payload, tc.contentType)
			ts.Require().Equal(http.StatusOK, resp.StatusCode, string(body))

			var result evaluationResponse
			ts.Require().NoError(json.Unmarshal(body, &result))
			ts.True(result.Decision)
		})
	}
}

func (ts *AuthZENAPITestSuite) TestEvaluateAccessFieldCombinations() {
	tests := []struct {
		name           string
		request        evaluationRequest
		expectedStatus int
		expectedError  string
		expectedAllow  bool
	}{
		{
			name: "subject with type",
			request: evaluationRequest{
				Subject:  subject{Type: "user", ID: ts.userID},
				Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
				Action:   action{Name: ts.readPermission},
			},
			expectedStatus: http.StatusOK,
			expectedAllow:  true,
		},
		{
			name: "subject without type",
			request: evaluationRequest{
				Subject:  subject{ID: ts.userID},
				Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
				Action:   action{Name: ts.readPermission},
			},
			expectedStatus: http.StatusOK,
			expectedAllow:  true,
		},
		{
			name: "subject without id",
			request: evaluationRequest{
				Subject:  subject{Type: "user"},
				Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
				Action:   action{Name: ts.readPermission},
			},
			expectedStatus: http.StatusBadRequest,
			expectedError:  "Missing subject",
		},
		{
			name: "subject without type or id",
			request: evaluationRequest{
				Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
				Action:   action{Name: ts.readPermission},
			},
			expectedStatus: http.StatusBadRequest,
			expectedError:  "Missing subject",
		},
		{
			name: "resource with type and id",
			request: evaluationRequest{
				Subject:  subject{Type: "user", ID: ts.userID},
				Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
				Action:   action{Name: ts.readPermission},
			},
			expectedStatus: http.StatusOK,
			expectedAllow:  true,
		},
		{
			name: "resource without id",
			request: evaluationRequest{
				Subject:  subject{Type: "user", ID: ts.userID},
				Resource: resource{Type: authzenResourceIdentifier},
				Action:   action{Name: ts.readPermission},
			},
			expectedStatus: http.StatusOK,
			expectedAllow:  true,
		},
		{
			name: "resource without type",
			request: evaluationRequest{
				Subject:  subject{Type: "user", ID: ts.userID},
				Resource: resource{ID: ts.resourceID},
				Action:   action{Name: ts.readPermission},
			},
			expectedStatus: http.StatusBadRequest,
			expectedError:  "Missing resource",
		},
		{
			name: "resource without type or id",
			request: evaluationRequest{
				Subject: subject{Type: "user", ID: ts.userID},
				Action:  action{Name: ts.readPermission},
			},
			expectedStatus: http.StatusBadRequest,
			expectedError:  "Missing resource",
		},
		{
			name: "action with name",
			request: evaluationRequest{
				Subject:  subject{Type: "user", ID: ts.userID},
				Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
				Action:   action{Name: ts.readPermission},
			},
			expectedStatus: http.StatusOK,
			expectedAllow:  true,
		},
		{
			name: "action without name",
			request: evaluationRequest{
				Subject:  subject{Type: "user", ID: ts.userID},
				Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
			},
			expectedStatus: http.StatusBadRequest,
			expectedError:  "Missing action",
		},
	}

	for _, tc := range tests {
		ts.Run(tc.name, func() {
			resp, body := ts.doRequest(http.MethodPost, "/access/v1/evaluation", mustJSON(tc.request))
			ts.Require().Equal(tc.expectedStatus, resp.StatusCode, string(body))

			if tc.expectedStatus == http.StatusOK {
				var result evaluationResponse
				ts.Require().NoError(json.Unmarshal(body, &result))
				ts.Equal(tc.expectedAllow, result.Decision)
				return
			}

			var errResp errorResponse
			ts.Require().NoError(json.Unmarshal(body, &errResp))
			ts.Equal(tc.expectedError, errResp.Error)
		})
	}
}

func (ts *AuthZENAPITestSuite) TestEvaluateAccessBatchPreservesOrderAndItemErrors() {
	resp, body := ts.doRequest(http.MethodPost, "/access/v1/evaluations", mustJSON(evaluationsRequest{
		Evaluations: []evaluationRequest{
			{
				Subject:  subject{Type: "user", ID: ts.userID},
				Resource: resource{Type: authzenResourceIdentifier, ID: "booking-1"},
				Action:   action{Name: ts.readPermission},
			},
			{
				Subject:  subject{Type: "user", ID: ts.userID},
				Resource: resource{Type: authzenResourceIdentifier, ID: "booking-1"},
				Action:   action{Name: ts.writePermission},
			},
			{
				Subject:  subject{Type: "user", ID: ts.userID},
				Resource: resource{Type: authzenResourceIdentifier, ID: "booking-1"},
				Action:   action{Name: "archive"},
			},
			{
				Subject:  subject{Type: "agent", ID: ts.userID},
				Resource: resource{Type: authzenResourceIdentifier, ID: "booking-1"},
				Action:   action{Name: ts.readPermission},
			},
		},
	}))
	ts.Require().Equal(http.StatusOK, resp.StatusCode, string(body))

	var result evaluationsResponse
	ts.Require().NoError(json.Unmarshal(body, &result))
	ts.Require().Len(result.Evaluations, 4)
	ts.True(result.Evaluations[0].Decision)
	ts.False(result.Evaluations[1].Decision)
	ts.Equal("Subject is not authorized to perform the requested action", result.Evaluations[1].Context["reason"])
	ts.False(result.Evaluations[2].Decision)
	ts.Equal("Action archive is not registered on the resource server",
		errorMessage(result.Evaluations[2].Context))
	ts.False(result.Evaluations[3].Decision)
	ts.Equal("Invalid subject", errorMessage(result.Evaluations[3].Context))
}

func (ts *AuthZENAPITestSuite) TestEvaluateAccessBatchCombinations() {
	tests := []struct {
		name      string
		request   evaluationsRequest
		decisions []bool
	}{
		{
			name: "one evaluation only",
			request: evaluationsRequest{
				Evaluations: []evaluationRequest{
					{
						Subject:  subject{Type: "user", ID: ts.userID},
						Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
						Action:   action{Name: ts.readPermission},
					},
				},
			},
			decisions: []bool{true},
		},
		{
			name: "multiple evaluations all allowed",
			request: evaluationsRequest{
				Evaluations: []evaluationRequest{
					{
						Subject:  subject{Type: "user", ID: ts.userID},
						Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
						Action:   action{Name: ts.readPermission},
					},
					{
						Subject:  subject{Type: "user", ID: ts.userID},
						Resource: resource{Type: authzenResourceIdentifier, ID: "booking-2"},
						Action:   action{Name: ts.approvePermission},
					},
				},
			},
			decisions: []bool{true, true},
		},
		{
			name: "multiple evaluations all denied",
			request: evaluationsRequest{
				Evaluations: []evaluationRequest{
					{
						Subject:  subject{Type: "user", ID: ts.deniedUserID},
						Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
						Action:   action{Name: ts.readPermission},
					},
					{
						Subject:  subject{Type: "user", ID: ts.userID},
						Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
						Action:   action{Name: ts.writePermission},
					},
				},
			},
			decisions: []bool{false, false},
		},
		{
			name: "duplicate evaluations",
			request: evaluationsRequest{
				Evaluations: []evaluationRequest{
					{
						Subject:  subject{Type: "user", ID: ts.userID},
						Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
						Action:   action{Name: ts.readPermission},
					},
					{
						Subject:  subject{Type: "user", ID: ts.userID},
						Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
						Action:   action{Name: ts.readPermission},
					},
				},
			},
			decisions: []bool{true, true},
		},
		{
			name: "different resources and actions",
			request: evaluationsRequest{
				Evaluations: []evaluationRequest{
					{
						Subject:  subject{Type: "user", ID: ts.userID},
						Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
						Action:   action{Name: ts.readPermission},
					},
					{
						Subject:  subject{Type: "user", ID: ts.userID},
						Resource: resource{Type: authzenResourceIdentifier, ID: "booking-2"},
						Action:   action{Name: ts.writePermission},
					},
					{
						Subject:  subject{Type: "user", ID: ts.userID},
						Resource: resource{Type: authzenResourceIdentifier, ID: "booking-3"},
						Action:   action{Name: ts.approvePermission},
					},
				},
			},
			decisions: []bool{true, false, true},
		},
	}

	for _, tc := range tests {
		ts.Run(tc.name, func() {
			resp, body := ts.doRequest(http.MethodPost, "/access/v1/evaluations", mustJSON(tc.request))
			ts.Require().Equal(http.StatusOK, resp.StatusCode, string(body))

			var result evaluationsResponse
			ts.Require().NoError(json.Unmarshal(body, &result))
			ts.Require().Len(result.Evaluations, len(tc.decisions))
			for i, expectedDecision := range tc.decisions {
				ts.Equal(expectedDecision, result.Evaluations[i].Decision)
			}
		})
	}
}

func (ts *AuthZENAPITestSuite) TestEvaluateAccessBatchReturnsPerItemFieldValidationErrors() {
	resp, body := ts.doRequest(http.MethodPost, "/access/v1/evaluations", mustJSON(evaluationsRequest{
		Evaluations: []evaluationRequest{
			{
				Subject:  subject{Type: "user", ID: ts.userID},
				Resource: resource{Type: authzenResourceIdentifier, ID: "booking-1"},
				Action:   action{Name: ts.readPermission},
			},
			{
				Subject:  subject{Type: "user", ID: ts.userID},
				Resource: resource{Type: authzenResourceIdentifier, ID: "booking-1"},
			},
			{
				Resource: resource{Type: authzenResourceIdentifier, ID: "booking-1"},
				Action:   action{Name: ts.readPermission},
			},
			{
				Subject: subject{Type: "user", ID: ts.userID},
				Action:  action{Name: ts.readPermission},
			},
		},
	}))
	ts.Require().Equal(http.StatusOK, resp.StatusCode, string(body))

	var result evaluationsResponse
	ts.Require().NoError(json.Unmarshal(body, &result))
	ts.Require().Len(result.Evaluations, 4)
	ts.True(result.Evaluations[0].Decision)
	ts.False(result.Evaluations[1].Decision)
	ts.Equal("Missing action", errorMessage(result.Evaluations[1].Context))
	ts.False(result.Evaluations[2].Decision)
	ts.Equal("Missing subject", errorMessage(result.Evaluations[2].Context))
	ts.False(result.Evaluations[3].Decision)
	ts.Equal("Missing resource", errorMessage(result.Evaluations[3].Context))
}

func (ts *AuthZENAPITestSuite) TestEvaluateAccessBatchKeepsDecisionsSeparateForDifferentSubjects() {
	resp, body := ts.doRequest(http.MethodPost, "/access/v1/evaluations", mustJSON(evaluationsRequest{
		Evaluations: []evaluationRequest{
			{
				Subject:  subject{Type: "user", ID: ts.userID},
				Resource: resource{Type: authzenResourceIdentifier, ID: "booking-1"},
				Action:   action{Name: ts.readPermission},
			},
			{
				Subject:  subject{Type: "user", ID: ts.deniedUserID},
				Resource: resource{Type: authzenResourceIdentifier, ID: "booking-1"},
				Action:   action{Name: ts.readPermission},
			},
			{
				Subject:  subject{Type: "user", ID: ts.userID},
				Resource: resource{Type: authzenResourceIdentifier, ID: "booking-1"},
				Action:   action{Name: ts.approvePermission},
			},
		},
	}))
	ts.Require().Equal(http.StatusOK, resp.StatusCode, string(body))

	var result evaluationsResponse
	ts.Require().NoError(json.Unmarshal(body, &result))
	ts.Require().Len(result.Evaluations, 3)
	ts.True(result.Evaluations[0].Decision)
	ts.False(result.Evaluations[1].Decision)
	ts.True(result.Evaluations[2].Decision)
}

func (ts *AuthZENAPITestSuite) TestEvaluateAccessBatchAppliesTopLevelDefaults() {
	resp, body := ts.doRequest(http.MethodPost, "/access/v1/evaluations", mustJSON(evaluationsRequest{
		Subject:  &subject{Type: "user", ID: ts.userID},
		Resource: &resource{Type: authzenResourceIdentifier, ID: "booking-1"},
		Action:   &action{Name: ts.readPermission},
		Evaluations: []evaluationRequest{
			{},
			{Action: action{Name: ts.writePermission}},
			{Subject: subject{Type: "user", ID: ts.deniedUserID}},
		},
	}))
	ts.Require().Equal(http.StatusOK, resp.StatusCode, string(body))

	var result evaluationsResponse
	ts.Require().NoError(json.Unmarshal(body, &result))
	ts.Require().Len(result.Evaluations, 3)
	ts.True(result.Evaluations[0].Decision)
	ts.False(result.Evaluations[1].Decision)
	ts.False(result.Evaluations[2].Decision)
}

func (ts *AuthZENAPITestSuite) TestEvaluateAccessBatchEmptyMemberDoesNotTakeDefault() {
	resp, body := ts.doRequest(http.MethodPost, "/access/v1/evaluations", []byte(`{
		"subject": {"type": "user", "id": "`+ts.userID+`"},
		"resource": {"type": "`+authzenResourceIdentifier+`", "id": "booking-1"},
		"action": {"name": "`+ts.readPermission+`"},
		"evaluations": [{}, {"subject": {}}]
	}`))
	ts.Require().Equal(http.StatusOK, resp.StatusCode, string(body))

	var result evaluationsResponse
	ts.Require().NoError(json.Unmarshal(body, &result))
	ts.Require().Len(result.Evaluations, 2)
	ts.True(result.Evaluations[0].Decision)
	ts.False(result.Evaluations[1].Decision)
	ts.Equal("Missing subject", errorMessage(result.Evaluations[1].Context))
}

func (ts *AuthZENAPITestSuite) TestEvaluateAccessBatchEvaluationsSemantic() {
	evaluations := []evaluationRequest{
		{Action: action{Name: ts.readPermission}},
		{Action: action{Name: ts.writePermission}},
		{Action: action{Name: ts.approvePermission}},
	}
	tests := []struct {
		semantic  string
		decisions []bool
	}{
		{semantic: "execute_all", decisions: []bool{true, false, true}},
		{semantic: "deny_on_first_deny", decisions: []bool{true, false}},
		{semantic: "permit_on_first_permit", decisions: []bool{true}},
	}

	for _, tc := range tests {
		ts.Run(tc.semantic, func() {
			resp, body := ts.doRequest(http.MethodPost, "/access/v1/evaluations", mustJSON(evaluationsRequest{
				Subject:     &subject{Type: "user", ID: ts.userID},
				Resource:    &resource{Type: authzenResourceIdentifier, ID: "booking-1"},
				Evaluations: evaluations,
				Options:     &evaluationsOptions{EvaluationsSemantic: tc.semantic},
			}))
			ts.Require().Equal(http.StatusOK, resp.StatusCode, string(body))

			var result evaluationsResponse
			ts.Require().NoError(json.Unmarshal(body, &result))
			ts.Require().Len(result.Evaluations, len(tc.decisions))
			for i, expectedDecision := range tc.decisions {
				ts.Equal(expectedDecision, result.Evaluations[i].Decision)
			}
		})
	}

	resp, body := ts.doRequest(http.MethodPost, "/access/v1/evaluations", mustJSON(evaluationsRequest{
		Subject:     &subject{Type: "user", ID: ts.userID},
		Resource:    &resource{Type: authzenResourceIdentifier, ID: "booking-1"},
		Evaluations: evaluations,
		Options:     &evaluationsOptions{EvaluationsSemantic: "bogus_value"},
	}))
	ts.Require().Equal(http.StatusBadRequest, resp.StatusCode, string(body))
}

func (ts *AuthZENAPITestSuite) TestEvaluateAccessEchoesXRequestID() {
	resp, body := ts.doRequestWithHeaders(http.MethodPost, "/access/v1/evaluation", mustJSON(evaluationRequest{
		Subject:  subject{Type: "user", ID: ts.userID},
		Resource: resource{Type: authzenResourceIdentifier, ID: "booking-1"},
		Action:   action{Name: ts.readPermission},
	}), map[string]string{"X-Request-ID": "authzen-request-1"})
	ts.Require().Equal(http.StatusOK, resp.StatusCode, string(body))
	ts.Equal("authzen-request-1", resp.Header.Get("X-Request-ID"))
}

func (ts *AuthZENAPITestSuite) TestEvaluateAccessBatchRejectsEmptyEvaluations() {
	resp, body := ts.doRequest(http.MethodPost, "/access/v1/evaluations", mustJSON(evaluationsRequest{}))
	ts.Require().Equal(http.StatusBadRequest, resp.StatusCode, string(body))

	var errResp errorResponse
	ts.Require().NoError(json.Unmarshal(body, &errResp))
	ts.Equal("Missing evaluations", errResp.Error)
}

func (ts *AuthZENAPITestSuite) TestSearchActionReturnsAllowedActionsOnly() {
	resp, body := ts.doRequest(http.MethodPost, "/access/v1/search/action", mustJSON(searchActionRequest{
		Subject:  subject{Type: "user", ID: ts.userID},
		Resource: resource{Type: authzenResourceIdentifier, ID: "booking-1"},
	}))
	ts.Require().Equal(http.StatusOK, resp.StatusCode, string(body))

	var result searchActionResponse
	ts.Require().NoError(json.Unmarshal(body, &result))
	ts.ElementsMatch([]action{
		{Name: ts.readPermission},
		{Name: authzenBookingApprovePermission},
	}, result.Results)
}

func (ts *AuthZENAPITestSuite) TestSearchActionDeniedUserReturnsEmptyResults() {
	resp, body := ts.doRequest(http.MethodPost, "/access/v1/search/action", mustJSON(searchActionRequest{
		Subject:  subject{Type: "user", ID: ts.deniedUserID},
		Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
	}))
	ts.Require().Equal(http.StatusOK, resp.StatusCode, string(body))

	var result searchActionResponse
	ts.Require().NoError(json.Unmarshal(body, &result))
	ts.Empty(result.Results)
}

// A suspended subject is denied whatever its roles allow, in a single evaluation, a batch and an
// action search. The lock an unsuspend leaves is not a denial, and a decision on a subject with no
// stored account state creates none.
// An agent whose lifespan has ended is denied whatever its roles allow, as a suspended subject is, and
// the denial names the ended lifespan.
func (ts *AuthZENAPITestSuite) TestAnExpiredAgentIsDenied() {
	// An agent is placed within its agent type's organization unit tree, so it is of a type of the suite's
	// unit.
	agentTypeID, err := testutils.CreateNewAgentType(testutils.UserType{
		Handle: "authzen-expiring-agents", DisplayName: "AuthZEN Expiring Agents", OUID: ts.ouID,
		Schema: map[string]interface{}{"name": map[string]interface{}{"type": "string", "required": true}},
	})
	ts.Require().NoError(err, "create the expiring agent's type")
	ts.T().Cleanup(func() { _ = testutils.DeleteAgentType(agentTypeID) })
	validUntil := time.Now().UTC().Add(4 * time.Second).Truncate(time.Second)
	agentID, err := testutils.CreateAgent(testutils.Agent{
		OUID:       ts.ouID,
		Type:       "authzen-expiring-agents",
		Attributes: map[string]interface{}{"name": "authzen-expiring-agent"},
		ValidUntil: validUntil.Format(time.RFC3339),
	})
	ts.Require().NoError(err, "create the expiring agent")
	ts.T().Cleanup(func() { _ = testutils.DeleteAgent(agentID) })
	roleID, err := testutils.CreateRole(testutils.Role{
		Name:        "AuthZEN Expiring Agent Reader",
		Description: "Role granting the expiring agent the read permission",
		OUID:        ts.ouID,
		Permissions: []testutils.ResourcePermissions{
			{ResourceServerID: ts.resourceServerID, Permissions: []string{ts.readPermission}},
		},
		Assignments: []testutils.Assignment{{ID: agentID, Type: "agent"}},
	})
	ts.Require().NoError(err, "create the expiring agent's role")
	ts.T().Cleanup(func() { _ = testutils.DeleteRole(roleID) })

	read := evaluationRequest{
		Subject:  subject{Type: "agent", ID: agentID},
		Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
		Action:   action{Name: ts.readPermission},
	}
	ts.True(ts.evaluate(read).Decision, "an agent within its lifespan must be decided by its roles")

	time.Sleep(time.Until(validUntil) + time.Second)

	denied := ts.evaluate(read)
	ts.False(denied.Decision, "an expired agent must be denied whatever its roles allow")
	ts.Equal("Subject's lifespan has ended", denied.Context["reason"])

	resp, body := ts.doRequest(http.MethodPost, "/access/v1/search/action", mustJSON(searchActionRequest{
		Subject:  subject{Type: "agent", ID: agentID},
		Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
	}))
	ts.Require().Equal(http.StatusOK, resp.StatusCode, string(body))
	var search searchActionResponse
	ts.Require().NoError(json.Unmarshal(body, &search))
	ts.Empty(search.Results, "an expired agent must have no allowed actions")
}

func (ts *AuthZENAPITestSuite) TestASuspendedSubjectIsDeniedAndALockIsNot() {
	heldUserID, err := testutils.CreateUser(testutils.User{
		Type:       authzenUserTypeName,
		OUID:       ts.ouID,
		Attributes: json.RawMessage(`{"username": "authzen-held-user"}`),
	})
	ts.Require().NoError(err, "create the held subject")
	ts.T().Cleanup(func() { _ = testutils.DeleteUser(heldUserID) })
	roleID, err := testutils.CreateRole(testutils.Role{
		Name:        "AuthZEN Held Reader",
		Description: "Role granting the held subject the read permission",
		OUID:        ts.ouID,
		Permissions: []testutils.ResourcePermissions{
			{ResourceServerID: ts.resourceServerID, Permissions: []string{ts.readPermission}},
		},
		Assignments: []testutils.Assignment{{ID: heldUserID, Type: "user"}},
	})
	ts.Require().NoError(err, "create the held subject's role")
	ts.T().Cleanup(func() { _ = testutils.DeleteRole(roleID) })

	read := func(subjectID string) evaluationRequest {
		return evaluationRequest{
			Subject:  subject{Type: "user", ID: subjectID},
			Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
			Action:   action{Name: ts.readPermission},
		}
	}

	ts.Require().NoError(testutils.DeleteRuntimeRow(heldUserID))
	ts.True(ts.evaluate(read(heldUserID)).Decision, "a subject with no stored state must be decided as active")
	rows, err := testutils.QueryRuntimeDB(fmt.Sprintf(
		`SELECT COUNT(*) FROM "ENTITY_RUNTIME_DATA" WHERE ENTITY_ID = '%s';`, heldUserID))
	ts.Require().NoError(err)
	ts.Equal("0", rows, "a decision must create no account state")

	adminFlowID, err := testutils.GetFlowIDByHandle("default-user-suspend-flow", "ADMINISTRATION")
	ts.Require().NoError(err)
	flowResult, err := common.ExecuteAdministrationFlow(adminFlowID, map[string]string{"subject": heldUserID}, true)
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusOK, flowResult.StatusCode, "%+v", flowResult.Error)
	ts.Require().Equal("COMPLETE", flowResult.Step.FlowStatus, "the subject must be suspended")

	denied := ts.evaluate(read(heldUserID))
	ts.False(denied.Decision, "a suspended subject must be denied whatever its roles allow")
	ts.Equal("Subject is suspended", denied.Context["reason"])

	resp, body := ts.doRequest(http.MethodPost, "/access/v1/evaluations", mustJSON(evaluationsRequest{
		Evaluations: []evaluationRequest{read(heldUserID), read(ts.userID)},
	}))
	ts.Require().Equal(http.StatusOK, resp.StatusCode, string(body))
	var batch evaluationsResponse
	ts.Require().NoError(json.Unmarshal(body, &batch))
	ts.Require().Len(batch.Evaluations, 2)
	ts.False(batch.Evaluations[0].Decision, "the suspended subject must be denied in a batch")
	ts.Equal("Subject is suspended", batch.Evaluations[0].Context["reason"])
	ts.True(batch.Evaluations[1].Decision, "another subject in the batch must be decided as usual")

	resp, body = ts.doRequest(http.MethodPost, "/access/v1/search/action", mustJSON(searchActionRequest{
		Subject:  subject{Type: "user", ID: heldUserID},
		Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
	}))
	ts.Require().Equal(http.StatusOK, resp.StatusCode, string(body))
	var search searchActionResponse
	ts.Require().NoError(json.Unmarshal(body, &search))
	ts.Empty(search.Results, "a suspended subject must have no allowed actions")

	adminFlowID, err = testutils.GetFlowIDByHandle("default-user-unsuspend-flow", "ADMINISTRATION")
	ts.Require().NoError(err)
	flowResult, err = common.ExecuteAdministrationFlow(adminFlowID, map[string]string{"subject": heldUserID}, true)
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusOK, flowResult.StatusCode, "%+v", flowResult.Error)
	ts.Require().Equal("COMPLETE", flowResult.Step.FlowStatus, "the subject must be unsuspended")
	access, err := testutils.GetAccessStatus("users", heldUserID)
	ts.Require().NoError(err)
	ts.Require().Equal("LOCKED", access.Value, "an unsuspended user must be left under a lock")
	ts.True(ts.evaluate(read(heldUserID)).Decision, "a lock must not deny")
}

func (ts *AuthZENAPITestSuite) TestSearchActionResourceIDDoesNotScopeCurrentResults() {
	tests := []struct {
		name       string
		resourceID string
	}{
		{
			name:       "created resource id",
			resourceID: ts.resourceID,
		},
		{
			name:       "nonexistent resource id",
			resourceID: "missing-booking",
		},
	}

	for _, tc := range tests {
		ts.Run(tc.name, func() {
			resp, body := ts.doRequest(http.MethodPost, "/access/v1/search/action", mustJSON(searchActionRequest{
				Subject:  subject{Type: "user", ID: ts.userID},
				Resource: resource{Type: authzenResourceIdentifier, ID: tc.resourceID},
			}))
			ts.Require().Equal(http.StatusOK, resp.StatusCode, string(body))

			var result searchActionResponse
			ts.Require().NoError(json.Unmarshal(body, &result))
			ts.ElementsMatch([]action{
				{Name: ts.readPermission},
				{Name: authzenBookingApprovePermission},
			}, result.Results)
		})
	}
}

func (ts *AuthZENAPITestSuite) TestSearchActionUnknownResourceReturnsBadRequest() {
	resp, body := ts.doRequest(http.MethodPost, "/access/v1/search/action", mustJSON(searchActionRequest{
		Subject:  subject{Type: "user", ID: ts.userID},
		Resource: resource{Type: "authzen-unknown", ID: "booking-1"},
	}))
	ts.Require().Equal(http.StatusBadRequest, resp.StatusCode, string(body))

	var errResp errorResponse
	ts.Require().NoError(json.Unmarshal(body, &errResp))
	ts.Equal("Invalid resource", errResp.Error)
}

func (ts *AuthZENAPITestSuite) TestSearchActionValidationErrors() {
	resp, body := ts.doRequest(http.MethodPost, "/access/v1/search/action", mustJSON(searchActionRequest{
		Resource: resource{Type: authzenResourceIdentifier, ID: "booking-1"},
	}))
	ts.Require().Equal(http.StatusBadRequest, resp.StatusCode, string(body))

	var errResp errorResponse
	ts.Require().NoError(json.Unmarshal(body, &errResp))
	ts.Equal("Missing subject", errResp.Error)

	resp, body = ts.doRequest(http.MethodPost, "/access/v1/search/action", mustJSON(searchActionRequest{
		Subject: subject{Type: "user", ID: ts.userID},
	}))
	ts.Require().Equal(http.StatusBadRequest, resp.StatusCode, string(body))
	ts.Require().NoError(json.Unmarshal(body, &errResp))
	ts.Equal("Missing resource", errResp.Error)
}

func (ts *AuthZENAPITestSuite) TestWrongMethodsReturnMethodNotAllowed() {
	tests := []struct {
		name   string
		method string
		path   string
	}{
		{
			name:   "get single evaluation",
			method: http.MethodGet,
			path:   "/access/v1/evaluation",
		},
		{
			name:   "delete search action",
			method: http.MethodDelete,
			path:   "/access/v1/search/action",
		},
		{
			name:   "post metadata",
			method: http.MethodPost,
			path:   "/.well-known/authzen-configuration",
		},
	}

	for _, tc := range tests {
		ts.Run(tc.name, func() {
			resp, body := ts.doRequest(tc.method, tc.path, nil)
			ts.Require().Equal(http.StatusMethodNotAllowed, resp.StatusCode, string(body))
		})
	}
}

func (ts *AuthZENAPITestSuite) TestSearchActionFieldCombinations() {
	tests := []struct {
		name           string
		request        searchActionRequest
		expectedStatus int
		expectedError  string
	}{
		{
			name: "subject with type",
			request: searchActionRequest{
				Subject:  subject{Type: "user", ID: ts.userID},
				Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
			},
			expectedStatus: http.StatusOK,
		},
		{
			name: "subject without type",
			request: searchActionRequest{
				Subject:  subject{ID: ts.userID},
				Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
			},
			expectedStatus: http.StatusOK,
		},
		{
			name: "subject without id",
			request: searchActionRequest{
				Subject:  subject{Type: "user"},
				Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
			},
			expectedStatus: http.StatusBadRequest,
			expectedError:  "Missing subject",
		},
		{
			name: "resource with type and id",
			request: searchActionRequest{
				Subject:  subject{Type: "user", ID: ts.userID},
				Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
			},
			expectedStatus: http.StatusOK,
		},
		{
			name: "resource without id",
			request: searchActionRequest{
				Subject:  subject{Type: "user", ID: ts.userID},
				Resource: resource{Type: authzenResourceIdentifier},
			},
			expectedStatus: http.StatusOK,
		},
		{
			name: "resource without type",
			request: searchActionRequest{
				Subject:  subject{Type: "user", ID: ts.userID},
				Resource: resource{ID: ts.resourceID},
			},
			expectedStatus: http.StatusBadRequest,
			expectedError:  "Missing resource",
		},
	}

	for _, tc := range tests {
		ts.Run(tc.name, func() {
			resp, body := ts.doRequest(http.MethodPost, "/access/v1/search/action", mustJSON(tc.request))
			ts.Require().Equal(tc.expectedStatus, resp.StatusCode, string(body))

			if tc.expectedStatus == http.StatusOK {
				var result searchActionResponse
				ts.Require().NoError(json.Unmarshal(body, &result))
				ts.NotEmpty(result.Results)
				return
			}

			var errResp errorResponse
			ts.Require().NoError(json.Unmarshal(body, &errResp))
			ts.Equal(tc.expectedError, errResp.Error)
		})
	}
}

func (ts *AuthZENAPITestSuite) TestOptionsRequests() {
	tests := []struct {
		name string
		path string
	}{
		{
			name: "single evaluation",
			path: "/access/v1/evaluation",
		},
		{
			name: "batch evaluations",
			path: "/access/v1/evaluations",
		},
		{
			name: "search action",
			path: "/access/v1/search/action",
		},
		{
			name: "metadata",
			path: "/.well-known/authzen-configuration",
		},
	}

	for _, tc := range tests {
		ts.Run(tc.name, func() {
			resp, body := ts.doRequest(http.MethodOptions, tc.path, nil)
			ts.Require().Equal(http.StatusNoContent, resp.StatusCode, string(body))
		})
	}
}

func (ts *AuthZENAPITestSuite) evaluate(request evaluationRequest) evaluationResponse {
	resp, body := ts.doRequest(http.MethodPost, "/access/v1/evaluation", mustJSON(request))
	ts.Require().Equal(http.StatusOK, resp.StatusCode, string(body))

	var result evaluationResponse
	ts.Require().NoError(json.Unmarshal(body, &result))
	return result
}

func (ts *AuthZENAPITestSuite) doRequest(method string, path string, body []byte) (*http.Response, []byte) {
	return ts.doRequestWithHeaders(method, path, body, nil)
}

func (ts *AuthZENAPITestSuite) doRawRequest(
	method string,
	path string,
	body []byte,
	contentType *string,
) (*http.Response, []byte) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, authzenServerURL+path, reader)
	ts.Require().NoError(err)
	if contentType != nil {
		req.Header.Set("Content-Type", *contentType)
	}

	resp, err := testutils.GetHTTPClient().Do(req)
	ts.Require().NoError(err)
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	ts.Require().NoError(err)
	return resp, respBody
}

func (ts *AuthZENAPITestSuite) doRequestWithHeaders(
	method string,
	path string,
	body []byte,
	headers map[string]string,
) (*http.Response, []byte) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, authzenServerURL+path, reader)
	ts.Require().NoError(err)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}

	resp, err := testutils.GetHTTPClient().Do(req)
	ts.Require().NoError(err)
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	ts.Require().NoError(err)
	return resp, respBody
}

func (ts *AuthZENAPITestSuite) doUnauthenticatedRequest(
	method string,
	path string,
	body []byte,
	headers map[string]string,
) (*http.Response, []byte) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, authzenServerURL+path, reader)
	ts.Require().NoError(err)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}

	resp, err := testutils.GetRawHTTPClient().Do(req)
	ts.Require().NoError(err)
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	ts.Require().NoError(err)
	return resp, respBody
}

func createResourceServer(request testutils.ResourceServer) (*testutils.ResourceServer, error) {
	var response testutils.ResourceServer
	if err := doJSON(http.MethodPost, "/resource-servers", request, http.StatusCreated, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

func createResource(resourceServerID string, request createResourceRequest) (*resourceResponse, error) {
	var response resourceResponse
	if err := doJSON(http.MethodPost, fmt.Sprintf("/resource-servers/%s/resources", resourceServerID),
		request, http.StatusCreated, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

func createAction(resourceServerID string, resourceID string, request testutils.Action) (*testutils.Action, error) {
	path := fmt.Sprintf("/resource-servers/%s/actions", resourceServerID)
	if resourceID != "" {
		path = fmt.Sprintf("/resource-servers/%s/resources/%s/actions", resourceServerID, resourceID)
	}

	var response testutils.Action
	if err := doJSON(http.MethodPost, path, request, http.StatusCreated, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

func doJSON(method string, path string, request interface{}, expectedStatus int, response interface{}) error {
	payload, err := json.Marshal(request)
	if err != nil {
		return err
	}

	req, err := http.NewRequest(method, authzenServerURL+path, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := testutils.GetHTTPClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode != expectedStatus {
		return fmt.Errorf("expected status %d, got %d. Response: %s", expectedStatus, resp.StatusCode, string(body))
	}
	if err := json.Unmarshal(body, response); err != nil {
		return fmt.Errorf("failed to parse response body: %w. Response: %s", err, string(body))
	}
	return nil
}

func mustJSON(value interface{}) []byte {
	payload, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return payload
}

func errorMessage(context map[string]interface{}) string {
	errContext, ok := context["error"].(map[string]interface{})
	if !ok {
		return ""
	}
	message, _ := errContext["message"].(string)
	return message
}

func stringPtr(value string) *string {
	return &value
}

// A role granting a resource authorizes the actions beneath it, without those being granted
// individually, and still refuses anything the resource does not contain.
func (ts *AuthZENAPITestSuite) TestEvaluateAccessGrantedThroughTheResourceItself() {
	beneath := ts.evaluate(evaluationRequest{
		Subject:  subject{Type: "user", ID: ts.subtreeUserID},
		Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
		Action:   action{Name: ts.approvePermission},
	})
	ts.True(beneath.Decision, "booking:approve is beneath the granted booking resource")

	itself := ts.evaluate(evaluationRequest{
		Subject:  subject{Type: "user", ID: ts.subtreeUserID},
		Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
		Action:   action{Name: authzenBookingPermission},
	})
	ts.True(itself.Decision, "the granted resource permission authorizes itself")

	// A server-level action is a sibling of the booking resource, not something it contains.
	sibling := ts.evaluate(evaluationRequest{
		Subject:  subject{Type: "user", ID: ts.subtreeUserID},
		Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
		Action:   action{Name: ts.readPermission},
	})
	ts.False(sibling.Decision, "read is not beneath booking")
}

// Holding an action never confers the resource it sits under, which would carry every other action
// beneath it as well.
func (ts *AuthZENAPITestSuite) TestEvaluateAccessDoesNotGrantTheResourceFromAnActionBeneathIt() {
	result := ts.evaluate(evaluationRequest{
		Subject:  subject{Type: "user", ID: ts.userID},
		Resource: resource{Type: authzenResourceIdentifier, ID: ts.resourceID},
		Action:   action{Name: authzenBookingPermission},
	})
	ts.False(result.Decision, "booking:approve must not confer booking")
}

// The relation applies only where the resource server declared it. The same grant of the booking
// resource, on a server that did not, authorizes the resource itself and nothing beneath it.
func (ts *AuthZENAPITestSuite) TestEvaluateAccessIsExactWhenTheServerIsNotHierarchical() {
	beneath := ts.evaluate(evaluationRequest{
		Subject:  subject{Type: "user", ID: ts.subtreeUserID},
		Resource: resource{Type: authzenFlatResourceIdentifier, ID: ts.flatResourceID},
		Action:   action{Name: ts.flatPermission},
	})
	ts.False(beneath.Decision, "booking:approve is not conferred where permissions do not nest")

	itself := ts.evaluate(evaluationRequest{
		Subject:  subject{Type: "user", ID: ts.subtreeUserID},
		Resource: resource{Type: authzenFlatResourceIdentifier, ID: ts.flatResourceID},
		Action:   action{Name: authzenBookingPermission},
	})
	ts.True(itself.Decision, "the granted permission still authorizes itself")
}
