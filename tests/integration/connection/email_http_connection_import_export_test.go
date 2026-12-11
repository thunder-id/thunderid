// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package connection

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const emailHTTPExportedToken = "email-http-export-bearer-secret"

// exportConnection exports one connection and returns the YAML bundle and the parsed .env entries.
func (s *EmailHTTPConnectionAPITestSuite) exportConnection(id string) (string, map[string]string) {
	s.T().Helper()
	res, err := doRequest(http.MethodPost, "/export", map[string][]string{"connections": {id}})
	s.Require().NoError(err, "Export request failed")
	s.Require().Equal(http.StatusOK, res.status, "Export of connection %s should succeed: %s", id, string(res.body))
	var exported httpConnExportResponse
	s.Require().NoError(res.decode(&exported), "Export response should decode")
	s.Require().NotEmpty(exported.Resources, "Export should return the connection document")

	env := map[string]string{}
	for _, line := range strings.Split(exported.EnvironmentVariables, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		name, value, ok := strings.Cut(line, "=")
		s.Require().True(ok, "Every .env line should be NAME=value: %q", line)
		env[name] = value
	}
	return exported.Resources, env
}

// exportedDocument decodes the exported document of the given connection, with each secret
// placeholder replaced by __redacted__, since a bare {{.VAR}} is not valid YAML.
func (s *EmailHTTPConnectionAPITestSuite) exportedDocument(bundle, id string) map[string]interface{} {
	s.T().Helper()
	decoder := yaml.NewDecoder(strings.NewReader(httpConnExportPlaceholder.ReplaceAllString(bundle, "__redacted__")))
	for {
		var document map[string]interface{}
		err := decoder.Decode(&document)
		if errors.Is(err, io.EOF) {
			break
		}
		s.Require().NoError(err, "Exported YAML should decode: %s", bundle)
		if documentID, _ := document["id"].(string); documentID == id {
			return document
		}
	}
	s.Require().Fail("The export did not contain connection "+id, bundle)
	return nil
}

// importConnection posts an import of one document and returns its outcome, tracking a created
// provider for teardown.
func (s *EmailHTTPConnectionAPITestSuite) importConnection(content string, variables map[string]string) testutils.ImportItem {
	s.T().Helper()
	vars := make(map[string]interface{}, len(variables))
	for name, value := range variables {
		vars[name] = value
	}
	res, err := doRequest(http.MethodPost, "/import", testutils.ImportRequest{
		Content: content,
		Options: testutils.ImportOptions{ContinueOnError: true, Target: "runtime"},
		Vars:    vars,
	})
	s.Require().NoError(err, "Import request failed")
	s.Require().Equal(http.StatusOK, res.status, "Import should be processed: %s", string(res.body))
	s.NotContains(string(res.body), emailHTTPExportedToken, "The import response must not carry a secret")
	var imported testutils.ImportResponse
	s.Require().NoError(res.decode(&imported), "Import response should decode")
	s.Require().Len(imported.Results, 1, "One connection document was imported: %s", string(res.body))
	outcome := imported.Results[0]
	if outcome.Status == httpConnImportStatusSuccess && outcome.Operation == httpConnImportOperationCreate &&
		outcome.ResourceID != "" {
		s.createdIDs = append(s.createdIDs, outcome.ResourceID)
	}
	return outcome
}

func (s *EmailHTTPConnectionAPITestSuite) TestExportWritesTheCredentialOnlyAsAVariable() {
	created := s.create(emailHTTPConnectionRequest{
		Name: "HTTP Email Export", URL: emailHTTPURL,
		Headers: []httpConnHeader{{Name: "Accept", Value: "application/json, text/plain"}},
		Authentication: &outboundAuthentication{Type: "bearer", Properties: map[string]string{
			"token": emailHTTPExportedToken,
		}},
		FromAddress: "no-reply@example.com", FromName: "Example",
	})

	resources, env := s.exportConnection(created.ID)
	s.NotContains(resources, emailHTTPExportedToken, "The exported YAML must not contain the token")
	s.NotContains(resources, maskedSecretValue, "The exported YAML must not carry the mask")
	tokenVariable := testutils.ExportVariableName("CONNECTION", created.ID, "TOKEN")
	s.Equal(map[string]string{tokenVariable: emailHTTPExportedToken}, env,
		"The .env should carry the token, and only the token")

	document := s.exportedDocument(resources, created.ID)
	s.Equal("email-http", document["type"])
	s.Equal(emailHTTPURL, document["url"])
	s.Equal([]interface{}{map[string]interface{}{"name": "Accept", "value": "application/json, text/plain"}},
		document["headers"], "Headers are exported as written")
	s.Equal("no-reply@example.com", document["fromAddress"])
	s.Equal("Example", document["fromName"])
	for _, field := range []string{"httpHeaders", "httpMethod", "contentType"} {
		s.NotContains(document, field, "An email-http document must not carry the SMS gateway's %s", field)
	}
	auth, ok := document["authentication"].(map[string]interface{})
	s.Require().True(ok, "The export should carry the authentication: %v", document)
	s.Equal("bearer", auth["type"])
	s.Equal(map[string]interface{}{"token": "__redacted__"}, auth["properties"],
		"The token is exported only as a placeholder")
}

// AC3.6: a basic password and every api_key header value leave the export only through the .env.
func (s *EmailHTTPConnectionAPITestSuite) TestExportWritesEverySecretOnlyAsAVariable() {
	for _, tc := range []struct {
		name           string
		authentication *outboundAuthentication
		env            func(id string) map[string]string
	}{
		{
			name:           "basic",
			authentication: basicAuth("relay-user", "email-http-export-password"),
			env: func(id string) map[string]string {
				return map[string]string{
					testutils.ExportVariableName("CONNECTION", id, "PASSWORD"): "email-http-export-password",
				}
			},
		},
		{
			name: "api_key",
			authentication: &outboundAuthentication{Type: "api_key", Properties: map[string]string{
				"X-Tenant-Key": "email-http-export-key-1", "X-Region-Key": "email-http-export-key-2",
			}},
			env: func(id string) map[string]string {
				return map[string]string{
					testutils.ExportVariableName("CONNECTION", id, "X_TENANT_KEY"): "email-http-export-key-1",
					testutils.ExportVariableName("CONNECTION", id, "X_REGION_KEY"): "email-http-export-key-2",
				}
			},
		},
	} {
		s.Run(tc.name, func() {
			created := s.create(emailHTTPConnectionRequest{
				Name: "HTTP Email Export " + tc.name, URL: emailHTTPURL, Authentication: tc.authentication,
			})

			resources, env := s.exportConnection(created.ID)
			want := tc.env(created.ID)
			s.Equal(want, env, "The .env should carry every secret, and only the secrets")
			for name, secret := range want {
				s.NotContains(resources, secret, "The exported YAML must not contain a secret")
				s.Contains(resources, "{{."+name+"}}", "The YAML should reference %s", name)
			}
			s.NotContains(resources, maskedSecretValue, "The exported YAML must not carry the mask")
		})
	}
}

func (s *EmailHTTPConnectionAPITestSuite) TestImportOfTheExportRecreatesTheProvider() {
	created := s.create(emailHTTPConnectionRequest{
		Name: "HTTP Email Import Round Trip", URL: emailHTTPURL,
		Headers: []httpConnHeader{{Name: "X-Tenant", Value: "acme"}},
		Authentication: &outboundAuthentication{Type: "bearer", Properties: map[string]string{
			"token": emailHTTPExportedToken,
		}},
		FromAddress: "no-reply@example.com",
	})
	before := s.get(created.ID)
	resources, env := s.exportConnection(created.ID)

	res, err := doRequest(http.MethodDelete, emailHTTPPath+"/"+created.ID, nil)
	s.Require().NoError(err)
	s.Require().Equal(http.StatusNoContent, res.status, string(res.body))

	outcome := s.importConnection(resources, env)
	s.Require().Equal(httpConnImportStatusSuccess, outcome.Status, "Import should succeed: %s", outcome.Message)
	s.Equal(httpConnImportOperationCreate, outcome.Operation)
	s.Require().Equal(created.ID, outcome.ResourceID, "Import should keep the exported id")
	s.Equal(before, s.get(created.ID), "The imported provider should read as the exported one")
}

func (s *EmailHTTPConnectionAPITestSuite) TestImportRefusesTheSMSGatewayFields() {
	for field, line := range map[string]string{
		"httpHeaders": "httpHeaders: \"X-Tenant: acme\"",
		"httpMethod":  "httpMethod: POST",
		"contentType": "contentType: JSON",
	} {
		s.Run(field, func() {
			id := "email-http-import-refuses-" + strings.ToLower(field)
			document := fmt.Sprintf(`resource_type: connection
id: %s
type: email-http
name: HTTP Email Import %s
ouId: %s
url: %s
%s
`, id, field, s.ouID, emailHTTPURL, line)

			outcome := s.importConnection(document, nil)
			s.Equal(httpConnImportStatusFailed, outcome.Status, "A document with %s must be refused", field)
			s.Contains(outcome.Message, field, "The refusal should name the field")
			res, err := doRequest(http.MethodGet, emailHTTPPath+"/"+id, nil)
			s.Require().NoError(err)
			s.Equal(http.StatusNotFound, res.status, "A refused document must store no provider")
		})
	}
}
