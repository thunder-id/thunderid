// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package importexport

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

// Users, agents and applications share one ID space, so a document whose ID another of them already has
// is refused with the conflict of its own kind.
func (suite *ImportExportErrorSuite) TestImportRefusesAnIDInUseByAnotherEntity() {
	ouID, err := testutils.DefaultOUID()
	suite.Require().NoError(err)
	userDoc := func(id string) string {
		return fmt.Sprintf("resource_type: user\nid: %s\ntype: person\nouId: %s\nattributes:\n"+
			"  username: %s\n  email: %s@example.com\n", id, ouID, id, id)
	}
	agentDoc := func(id string) string {
		return fmt.Sprintf("resource_type: agent\nid: %s\nouId: %s\ntype: default\nattributes:\n  name: agent-%s\n",
			id, ouID, id)
	}
	applicationDoc := func(id string) string {
		return fmt.Sprintf("resource_type: application\nid: %s\nname: app-%s\ntype: custom\nouHandle: default\n",
			id, id)
	}

	for _, tc := range []struct {
		name, code      string
		holder, refused func(id string) string
		deleteTheHolder func(id string) error
	}{
		{"user", "USR-1053", applicationDoc, userDoc, testutils.DeleteApplication},
		{"agent", "AGT-1073", userDoc, agentDoc, testutils.DeleteUser},
		{"application", "APP-1074", userDoc, applicationDoc, testutils.DeleteUser},
	} {
		suite.Run(tc.name, func() {
			id := newImportUUID(suite)
			held := suite.importOne(tc.holder(id))
			suite.Require().Equal("success", held.Status, "%+v", held)
			defer func() { suite.NoError(tc.deleteTheHolder(id)) }()

			refused := suite.importOne(tc.refused(id))

			suite.Equal("failed", refused.Status)
			suite.Equal(tc.code, refused.Code, "%+v", refused)
		})
	}
}

// importOne imports a single document and returns its outcome.
func (suite *ImportExportErrorSuite) importOne(content string) testutils.ImportItem {
	status, body := suite.postJSON(suite.client, "/import",
		suite.importBody(testutils.ImportRequest{Content: content, Options: runtimeOptions()}))
	suite.Require().Equal(http.StatusOK, status, "body: %s", body)
	var resp testutils.ImportResponse
	suite.Require().NoError(json.Unmarshal(body, &resp))
	suite.Require().Len(resp.Results, 1, "body: %s", body)
	return resp.Results[0]
}
