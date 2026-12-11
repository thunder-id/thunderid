// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"crypto/rand"
	"fmt"
	"net/http"

	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

// newUUID returns a random version 4 UUID, for a document that names the ID of an entity the test does not create.
func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// ownerYAML is an agent document's owner, with its kind when the agent is a personal one.
func ownerYAML(kind, ownerID string, local bool) string {
	doc := ""
	if kind != "" {
		doc += "kind: " + kind + "\n"
	}
	if ownerID != "" {
		doc += fmt.Sprintf("owner:\n  id: %s\n  isLocal: %t\n", ownerID, local)
	}
	return doc
}

// oauthYAML is an agent document's OAuth inbound auth config, with a client ID when one is given.
func oauthYAML(clientID string) string {
	doc := "inboundAuthConfig:\n  - type: oauth2\n    config:\n"
	if clientID != "" {
		doc += "      clientId: " + clientID + "\n"
	}
	return doc + "      grantTypes: [authorization_code]\n      responseTypes: [code]\n" +
		"      redirectUris: [\"https://agent.example.com/callback\"]\n      pkceRequired: true\n"
}

// dryRun imports content as a dry run and returns its results.
func (s *AgentImportExportSuite) dryRun(content string) []agentImportItem {
	s.T().Helper()
	importResp, err := s.importAgents(agentImportRequest{
		Content: content,
		DryRun:  true,
		Options: agentImportOptions{Upsert: true, ContinueOnError: true, Target: "runtime"},
	})
	s.Require().NoError(err)
	return importResp.Results
}

// requireOutcome checks one result of a dry run: success when code is empty, otherwise a failure with that code.
func (s *AgentImportExportSuite) requireOutcome(result agentImportItem, code string) {
	s.T().Helper()
	if code == "" {
		s.Equal("success", result.Status, "result: %+v", result)
		return
	}
	s.Equal("failed", result.Status, "result: %+v", result)
	s.Equal(code, result.Code, result.Message)
}

// personUser returns a user document of the seeded person type, with the password given.
func (s *AgentImportExportSuite) personUser(userID, password string) string {
	s.T().Helper()
	userTypes, err := testutils.ListUserTypes()
	s.Require().NoError(err)
	for _, userType := range userTypes {
		if userType.Handle != "person" {
			continue
		}
		username := common.GenerateUniqueUsername("agent_dry_owner")
		return fmt.Sprintf("resource_type: user\nid: %s\ntype: person\nouId: %s\nattributes:\n"+
			"  username: %s\n  email: %s@example.com\ncredentials:\n  password: %q\n",
			userID, userType.OUID, username, username, password)
	}
	s.FailNow("the seeded person user type is missing")
	return ""
}

// A dry run refuses an owner that the create of the agent would refuse, and accepts one it would keep.
func (s *AgentImportExportSuite) TestImportAgent_DryRunChecksTheOwner() {
	userID := s.createOwnerUser()
	defer func() { _ = testutils.DeleteUser(userID) }()

	cases := map[string]struct{ extra, code string }{
		"external owner":                    {extra: ownerYAML("", newUUID(), false)},
		"local owner":                       {extra: ownerYAML("", userID, true)},
		"local owner that names no entity":  {extra: ownerYAML("", newUUID(), true), code: "AGT-1039"},
		"personal agent of a user":          {extra: ownerYAML("personal-assistant", userID, true) + oauthYAML("")},
		"personal agent without an owner":   {extra: ownerYAML("personal-assistant", "", false), code: "AGT-1039"},
		"personal agent of an external one": {extra: ownerYAML("personal-assistant", newUUID(), false), code: "AGT-1049"},
		"personal agent of no entity":       {extra: ownerYAML("personal-assistant", newUUID(), true), code: "AGT-1039"},
	}
	for name, tc := range cases {
		s.Run(name, func() {
			results := s.dryRun(s.agentDocument("", "Agent Dry Owner "+name+" "+s.handleSuffix, "", tc.extra))

			s.Require().Len(results, 1)
			s.requireOutcome(results[0], tc.code)
		})
	}
}

// A dry run counts an owner the request writes earlier as a user, as the real import would have created it, but
// not one it writes as an agent, which cannot own a personal agent.
func (s *AgentImportExportSuite) TestImportAgent_DryRunCountsAnOwnerTheRequestWritesFirst() {
	userID, agentID := newUUID(), newUUID()
	content := s.personUser(userID, "Owner-Pass1!"+s.handleSuffix) + "---\n" +
		s.agentDocument(agentID, "Agent Dry Written Owner "+s.handleSuffix, "", ownerYAML("", userID, true)) +
		"---\n" + s.agentDocument("", "Agent Dry Written Personal "+s.handleSuffix, "",
		ownerYAML("personal-assistant", userID, true)+oauthYAML("")) +
		"---\n" + s.agentDocument("", "Agent Dry Agent Owned "+s.handleSuffix, "",
		ownerYAML("personal-assistant", agentID, true))

	results := s.dryRun(content)

	s.Require().Len(results, 4, "results: %+v", results)
	s.Equal("user", results[0].ResourceType)
	s.requireOutcome(results[0], "")
	s.requireOutcome(results[1], "")
	s.requireOutcome(results[2], "")
	s.requireOutcome(results[3], "AGT-1039")
	s.Equal(http.StatusNotFound, s.send(http.MethodGet, "/users/"+userID, nil), "the dry run created the user")
}

// A dry run refuses a change of a personal agent's owner, as the update would.
func (s *AgentImportExportSuite) TestImportAgent_DryRunRefusesAPersonalAgentsNewOwner() {
	ownerID, otherID := s.createOwnerUser(), s.createOwnerUser()
	defer func() { _ = testutils.DeleteUser(ownerID) }()
	defer func() { _ = testutils.DeleteUser(otherID) }()
	agentName := "Agent Dry Owner Change " + s.handleSuffix
	created, err := s.importAgents(agentImportRequest{
		Content: s.agentDocument("", agentName, "", ownerYAML("personal-assistant", ownerID, true)+oauthYAML("")),
		Options: agentImportOptions{Upsert: true, ContinueOnError: false, Target: "runtime"},
	})
	s.Require().NoError(err)
	s.Require().Equal(1, created.Summary.Imported, "import results: %+v", created.Results)
	agentID := created.Results[0].ResourceID
	defer func() { _ = s.deleteAgent(agentID) }()

	same := s.dryRun(s.agentDocument(agentID, agentName, "", ownerYAML("personal-assistant", ownerID, true)+
		oauthYAML("")))
	changed := s.dryRun(s.agentDocument(agentID, agentName, "", ownerYAML("personal-assistant", otherID, true)+
		oauthYAML("")))

	s.Require().Len(same, 1)
	s.requireOutcome(same[0], "")
	s.Require().Len(changed, 1)
	s.requireOutcome(changed[0], "AGT-1064")
}

// A dry run refuses a client ID another agent holds, whether that agent exists or the request writes it first,
// and keeps the one an agent's own update names.
func (s *AgentImportExportSuite) TestImportAgent_DryRunChecksTheClientID() {
	clientID := "agent-dry-client-" + s.handleSuffix
	agentName := "Agent Dry Client " + s.handleSuffix
	created, err := s.importAgents(agentImportRequest{
		Content: s.agentDocument("", agentName, "", oauthYAML(clientID)),
		Options: agentImportOptions{Upsert: true, ContinueOnError: false, Target: "runtime"},
	})
	s.Require().NoError(err)
	s.Require().Equal(1, created.Summary.Imported, "import results: %+v", created.Results)
	agentID := created.Results[0].ResourceID
	defer func() { _ = s.deleteAgent(agentID) }()

	s.Run("held by an agent that exists", func() {
		results := s.dryRun(s.agentDocument("", agentName+" Other", "", oauthYAML(clientID)))
		s.Require().Len(results, 1)
		s.requireOutcome(results[0], "AGT-1037")
	})
	s.Run("named by the agent's own update", func() {
		results := s.dryRun(s.agentDocument(agentID, agentName, "", oauthYAML(clientID)))
		s.Require().Len(results, 1)
		s.requireOutcome(results[0], "")
	})
	s.Run("taken by an agent the request writes first", func() {
		fresh := clientID + "-fresh"
		results := s.dryRun(s.agentDocument("", agentName+" First", "", oauthYAML(fresh)) + "---\n" +
			s.agentDocument("", agentName+" Second", "", oauthYAML(fresh)))
		s.Require().Len(results, 2)
		s.requireOutcome(results[0], "")
		s.requireOutcome(results[1], "AGT-1037")
	})
}

// A dry run refuses a new user with an empty credential, which the create would refuse.
func (s *AgentImportExportSuite) TestImportUser_DryRunRefusesAnEmptyCredential() {
	results := s.dryRun(s.personUser(newUUID(), ""))

	s.Require().Len(results, 1)
	s.requireOutcome(results[0], "USR-1024")
}
