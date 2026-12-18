// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package ou

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	typedOUTypeHandle = "typed-ou-partner"

	invalidOUTypeCode       = "OU-1030"
	invalidOUAttributesCode = "OU-1031"
	ouAttributeConflictCode = "OU-1032"
	ouTypeNotAllowedCode    = "OU-1033"
)

// typedOURequest is the body for creating an organization unit with a type.
type typedOURequest struct {
	Handle     string          `json:"handle"`
	Name       string          `json:"name"`
	Parent     *string         `json:"parent"`
	Type       string          `json:"type,omitempty"`
	Attributes json.RawMessage `json:"attributes,omitempty"`
}

// typedOU is an organization unit with its type and attributes.
type typedOU struct {
	ID         string          `json:"id"`
	Type       string          `json:"type"`
	Attributes json.RawMessage `json:"attributes"`
}

// OUTypeAttributesTestSuite covers creating organization units with a type and attributes. The suite's root
// organization unit holds the owner of the organization unit type and a sibling of it, and every organization
// unit a test creates is deleted by the test.
type OUTypeAttributesTestSuite struct {
	suite.Suite
	rootID    string
	ownerID   string
	siblingID string
	ouTypeID  string
}

func TestOUTypeAttributesTestSuite(t *testing.T) {
	suite.Run(t, new(OUTypeAttributesTestSuite))
}

func (s *OUTypeAttributesTestSuite) SetupSuite() {
	rootID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: "typed-ou-root",
		Name:   "Typed OU Root",
	})
	s.Require().NoError(err)
	s.rootID = rootID

	ownerID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: "typed-ou-owner",
		Name:   "Typed OU Owner",
		Parent: &s.rootID,
	})
	s.Require().NoError(err)
	s.ownerID = ownerID

	siblingID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: "typed-ou-sibling",
		Name:   "Typed OU Sibling",
		Parent: &s.rootID,
	})
	s.Require().NoError(err)
	s.siblingID = siblingID

	resp := s.do(http.MethodPost, "/organization-unit-types", map[string]any{
		"handle":      typedOUTypeHandle,
		"displayName": "Typed OU Partner",
		"ouId":        s.ownerID,
		"schema": json.RawMessage(`{
			"registrationNo": {"type": "string", "required": true, "unique": true},
			"tier": {"type": "string", "enum": ["silver", "gold"]}
		}`),
	})
	body := s.readBody(resp)
	s.Require().Equal(http.StatusCreated, resp.StatusCode, "body: %s", string(body))
	var created struct {
		ID string `json:"id"`
	}
	s.Require().NoError(json.Unmarshal(body, &created))
	s.ouTypeID = created.ID
}

func (s *OUTypeAttributesTestSuite) TearDownSuite() {
	if s.ouTypeID != "" {
		resp := s.do(http.MethodDelete, "/organization-unit-types/"+s.ouTypeID, nil)
		s.readBody(resp)
		s.Equal(http.StatusNoContent, resp.StatusCode, "teardown: delete OU type")
	}
	for _, id := range []string{s.siblingID, s.ownerID, s.rootID} {
		if id != "" {
			s.NoError(testutils.DeleteOrganizationUnit(id), "teardown: delete OU %s", id)
		}
	}
}

// do sends a request with the admin client and returns the response.
func (s *OUTypeAttributesTestSuite) do(method, path string, body any) *http.Response {
	s.T().Helper()

	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		s.Require().NoError(err)
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequest(method, testutils.TestServerURL+path, reader)
	s.Require().NoError(err)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := testutils.GetHTTPClient().Do(req)
	s.Require().NoError(err)
	return resp
}

// readBody reads and closes a response body.
func (s *OUTypeAttributesTestSuite) readBody(resp *http.Response) []byte {
	s.T().Helper()
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	s.Require().NoError(err)
	return body
}

// create creates an organization unit, registers its deletion and returns it.
func (s *OUTypeAttributesTestSuite) create(request typedOURequest) typedOU {
	s.T().Helper()

	resp := s.do(http.MethodPost, "/organization-units", request)
	body := s.readBody(resp)
	s.Require().Equal(http.StatusCreated, resp.StatusCode, "body: %s", string(body))
	var created typedOU
	s.Require().NoError(json.Unmarshal(body, &created))
	s.T().Cleanup(func() {
		resp := s.do(http.MethodDelete, "/organization-units/"+created.ID, nil)
		s.readBody(resp)
	})
	return created
}

// requireCreateError asserts that creating an organization unit fails with the status and error code.
func (s *OUTypeAttributesTestSuite) requireCreateError(request typedOURequest, status int, code string) {
	s.T().Helper()

	resp := s.do(http.MethodPost, "/organization-units", request)
	body := s.readBody(resp)
	s.Require().Equal(status, resp.StatusCode, "body: %s", string(body))
	var errResp struct {
		Code string `json:"code"`
	}
	s.Require().NoError(json.Unmarshal(body, &errResp), "body: %s", string(body))
	s.Equal(code, errResp.Code, "body: %s", string(body))
}

func (s *OUTypeAttributesTestSuite) TestCreateWithTypeAndAttributes() {
	created := s.create(typedOURequest{
		Handle:     "typed-ou-partner-a",
		Name:       "Partner A",
		Parent:     &s.ownerID,
		Type:       typedOUTypeHandle,
		Attributes: json.RawMessage(`{"registrationNo": "TYPED-OU-REG-A", "tier": "gold"}`),
	})

	s.Equal(typedOUTypeHandle, created.Type)
	s.JSONEq(`{"registrationNo": "TYPED-OU-REG-A", "tier": "gold"}`, string(created.Attributes))
}

func (s *OUTypeAttributesTestSuite) TestCreateUnderADescendantOfTheOwner() {
	child := s.create(typedOURequest{Handle: "typed-ou-child", Name: "Child", Parent: &s.ownerID})

	created := s.create(typedOURequest{
		Handle:     "typed-ou-grandchild",
		Name:       "Grandchild",
		Parent:     &child.ID,
		Type:       typedOUTypeHandle,
		Attributes: json.RawMessage(`{"registrationNo": "TYPED-OU-REG-GRANDCHILD"}`),
	})

	s.Equal(typedOUTypeHandle, created.Type)
}

func (s *OUTypeAttributesTestSuite) TestCreateWithDefaultType() {
	created := s.create(typedOURequest{
		Handle: "typed-ou-default",
		Name:   "Default Typed",
		Parent: &s.siblingID,
		Type:   "default",
	})

	s.Equal("default", created.Type)
	s.JSONEq(`{}`, string(created.Attributes))
}

func (s *OUTypeAttributesTestSuite) TestCreateWithoutTypeHasNoAttributes() {
	resp := s.do(http.MethodPost, "/organization-units", typedOURequest{
		Handle: "typed-ou-untyped",
		Name:   "Untyped",
		Parent: &s.ownerID,
	})
	body := s.readBody(resp)
	s.Require().Equal(http.StatusCreated, resp.StatusCode, "body: %s", string(body))
	var created map[string]any
	s.Require().NoError(json.Unmarshal(body, &created))
	s.T().Cleanup(func() {
		s.NoError(testutils.DeleteOrganizationUnit(created["id"].(string)))
	})

	s.NotContains(created, "type")
	s.NotContains(created, "attributes")
}

func (s *OUTypeAttributesTestSuite) TestCreateRejected() {
	cases := []struct {
		name    string
		request typedOURequest
		status  int
		code    string
	}{
		{
			name: "attributes without a type",
			request: typedOURequest{Handle: "typed-ou-rejected", Name: "Rejected", Parent: &s.ownerID,
				Attributes: json.RawMessage(`{"registrationNo": "TYPED-OU-REG-REJECTED"}`)},
			status: http.StatusBadRequest,
			code:   invalidOUAttributesCode,
		},
		{
			name: "unknown type",
			request: typedOURequest{Handle: "typed-ou-rejected", Name: "Rejected", Parent: &s.ownerID,
				Type: "typed-ou-unknown"},
			status: http.StatusBadRequest,
			code:   invalidOUTypeCode,
		},
		{
			name: "missing required attribute",
			request: typedOURequest{Handle: "typed-ou-rejected", Name: "Rejected", Parent: &s.ownerID,
				Type: typedOUTypeHandle, Attributes: json.RawMessage(`{"tier": "gold"}`)},
			status: http.StatusBadRequest,
			code:   invalidOUAttributesCode,
		},
		{
			name: "no attributes for a type that requires one",
			request: typedOURequest{Handle: "typed-ou-rejected", Name: "Rejected", Parent: &s.ownerID,
				Type: typedOUTypeHandle},
			status: http.StatusBadRequest,
			code:   invalidOUAttributesCode,
		},
		{
			name: "value outside the enum",
			request: typedOURequest{Handle: "typed-ou-rejected", Name: "Rejected", Parent: &s.ownerID,
				Type:       typedOUTypeHandle,
				Attributes: json.RawMessage(`{"registrationNo": "TYPED-OU-REG-REJECTED", "tier": "bronze"}`)},
			status: http.StatusBadRequest,
			code:   invalidOUAttributesCode,
		},
		{
			name: "undeclared attribute on the default type",
			request: typedOURequest{Handle: "typed-ou-rejected", Name: "Rejected", Parent: &s.ownerID,
				Type: "default", Attributes: json.RawMessage(`{"region": "EU"}`)},
			status: http.StatusBadRequest,
			code:   invalidOUAttributesCode,
		},
		{
			name: "type owned by a sibling",
			request: typedOURequest{Handle: "typed-ou-rejected", Name: "Rejected", Parent: &s.siblingID,
				Type: typedOUTypeHandle, Attributes: json.RawMessage(`{"registrationNo": "TYPED-OU-REG-REJECTED"}`)},
			status: http.StatusBadRequest,
			code:   ouTypeNotAllowedCode,
		},
		{
			name: "type owned by a descendant of the parent",
			request: typedOURequest{Handle: "typed-ou-rejected", Name: "Rejected", Parent: &s.rootID,
				Type: typedOUTypeHandle, Attributes: json.RawMessage(`{"registrationNo": "TYPED-OU-REG-REJECTED"}`)},
			status: http.StatusBadRequest,
			code:   ouTypeNotAllowedCode,
		},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			s.requireCreateError(tc.request, tc.status, tc.code)
		})
	}
}

// TestUniqueValueInUse checks that a value in use is refused, that the refused organization unit is not stored,
// and that deleting an organization unit frees its values.
func (s *OUTypeAttributesTestSuite) TestUniqueValueInUse() {
	attributes := json.RawMessage(`{"registrationNo": "TYPED-OU-REG-TAKEN"}`)
	first := s.create(typedOURequest{
		Handle: "typed-ou-first", Name: "First", Parent: &s.ownerID, Type: typedOUTypeHandle, Attributes: attributes,
	})

	second := typedOURequest{
		Handle: "typed-ou-second", Name: "Second", Parent: &s.ownerID, Type: typedOUTypeHandle, Attributes: attributes,
	}
	s.requireCreateError(second, http.StatusConflict, ouAttributeConflictCode)

	s.Require().NoError(testutils.DeleteOrganizationUnit(first.ID))
	created := s.create(second)
	s.Equal(typedOUTypeHandle, created.Type)
}
