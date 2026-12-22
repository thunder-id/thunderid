// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package authentication

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/suite"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	consentDeletionUserType    = "consent-deletion-person"
	consentDeletionAgentType   = "consent-deletion-agent"
	consentDeletionPassword    = "SecurePass123!"
	consentDeletionSecret      = "consent_deletion_secret"
	consentDeletionRedirectURI = "https://localhost:3000"

	// The user and application that every case leaves in place, and whose consent must outlive it.
	consentDeletionKeptUser   = "consent_deletion_kept_user"
	consentDeletionKeptClient = "consent_deletion_kept_client"
)

// ConsentDeletionTestSuite covers what happens to consents when a user, application or agent they
// involve is deleted. Resources are created through an import, which is how one can be created again
// with the ID of a deleted one.
type ConsentDeletionTestSuite struct {
	suite.Suite
	ouID        string
	userTypeID  string
	agentTypeID string
	flowID      string
	keptUserID  string
	keptAppID   string
}

func TestConsentDeletionTestSuite(t *testing.T) {
	suite.Run(t, new(ConsentDeletionTestSuite))
}

func (ts *ConsentDeletionTestSuite) SetupSuite() {
	var err error
	ts.ouID, err = testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: "consent-deletion-ou", Name: "Consent Deletion OU",
		Description: "Organization unit for consent deletion testing",
	})
	ts.Require().NoError(err, "Failed to create test organization unit")

	ts.userTypeID, err = testutils.CreateUserType(testutils.UserType{
		Handle: consentDeletionUserType, DisplayName: "Consent Deletion Person", OUID: ts.ouID,
		Schema: map[string]interface{}{
			"username": map[string]interface{}{"type": "string", "unique": true},
			"password": map[string]interface{}{"type": "string", "credential": true},
			"email":    map[string]interface{}{"type": "string"},
		},
	})
	ts.Require().NoError(err, "Failed to create test user type")

	ts.agentTypeID, err = testutils.CreateNewAgentType(testutils.UserType{
		Handle: consentDeletionAgentType, DisplayName: "Consent Deletion Agent", OUID: ts.ouID,
		Schema: map[string]interface{}{
			"name":     map[string]interface{}{"type": "string", "required": true},
			"username": map[string]interface{}{"type": "string", "unique": true},
			"password": map[string]interface{}{"type": "string", "credential": true},
			"email":    map[string]interface{}{"type": "string"},
		},
	})
	ts.Require().NoError(err, "Failed to create test agent type")

	ts.flowID, err = testutils.CreateFlow(testutils.Flow{
		Name: "Consent Deletion Test Auth Flow", FlowType: "AUTHENTICATION",
		Handle: "auth_flow_consent_deletion_test", Nodes: consentFlowNodes(nil),
	})
	ts.Require().NoError(err, "Failed to create test flow")

	ts.keptUserID, err = testutils.ImportResource("user",
		ts.userDocument("0199a1b2-7c3d-7e4f-9a8b-00000000c001", consentDeletionKeptUser), false)
	ts.Require().NoError(err, "Failed to import the kept user")
	ts.keptAppID, err = testutils.ImportResource("application",
		ts.applicationDocument("0199a1b2-7c3d-7e4f-9a8b-00000000c002", consentDeletionKeptClient), false)
	ts.Require().NoError(err, "Failed to import the kept application")
	ts.approveConsent(consentDeletionKeptClient, consentDeletionKeptUser)
}

func (ts *ConsentDeletionTestSuite) TearDownSuite() {
	for _, resource := range []struct {
		id     string
		remove func(string) error
	}{
		{ts.keptAppID, testutils.DeleteApplication},
		{ts.keptUserID, testutils.DeleteUser},
		{ts.flowID, testutils.DeleteFlow},
		{ts.agentTypeID, testutils.DeleteAgentType},
		{ts.userTypeID, testutils.DeleteUserType},
		{ts.ouID, testutils.DeleteOrganizationUnit},
	} {
		if resource.id == "" {
			continue
		}
		if err := resource.remove(resource.id); err != nil {
			ts.T().Logf("Failed to delete %s during teardown: %v", resource.id, err)
		}
	}
}

// A consent belongs to the user or agent that gave it and the application or agent it was given to.
// Deleting either one deletes the consent, whichever API deletes it, so one created later with the
// same ID is asked again.
func (ts *ConsentDeletionTestSuite) TestConsentIsAskedAgainWhenADeletedIDIsReused() {
	removeWithImport := func(resourceType string) func(string) error {
		return func(id string) error { return testutils.DeleteImportedResource(resourceType, id) }
	}
	testCases := []struct {
		name         string
		resourceType string
		document     func(id, handle string) map[string]interface{}
		// isClient is set when the deleted resource is what the consent was given to.
		isClient bool
		remove   func(id string) error
	}{
		{"UserThroughUsers", "user", ts.userDocument, false, testutils.DeleteUser},
		{"UserThroughImport", "user", ts.userDocument, false, removeWithImport("user")},
		{"ApplicationThroughApplications", "application", ts.applicationDocument, true, testutils.DeleteApplication},
		{"ApplicationThroughImport", "application", ts.applicationDocument, true, removeWithImport("application")},
		{"AgentAsClientThroughAgents", "agent", ts.agentClientDocument, true, testutils.DeleteAgent},
		{"AgentAsClientThroughImport", "agent", ts.agentClientDocument, true, removeWithImport("agent")},
		{"AgentAsSubjectThroughAgents", "agent", ts.agentSubjectDocument, false, testutils.DeleteAgent},
		{"AgentAsSubjectThroughImport", "agent", ts.agentSubjectDocument, false, removeWithImport("agent")},
	}

	for i, tc := range testCases {
		ts.Run(tc.name, func() {
			handle := fmt.Sprintf("consent_deletion_%d", i)
			document := tc.document(fmt.Sprintf("0199a1b2-7c3d-7e4f-9a8b-00000000d%03d", i), handle)
			clientID, username := consentDeletionKeptClient, handle
			if tc.isClient {
				clientID, username = handle, consentDeletionKeptUser
			}

			id, err := testutils.ImportResource(tc.resourceType, document, false)
			ts.Require().NoError(err, "Failed to import the resource")
			ts.approveConsent(clientID, username)
			ts.requireConsentRemembered(clientID, username)
			ts.Require().Equal("1", ts.consentCount(id), "The approval must be recorded for the resource")

			ts.Require().NoError(tc.remove(id), "Failed to delete the resource")
			ts.Equal("0", ts.consentCount(id), "No consent may outlive the resource")
			ts.requireConsentRemembered(consentDeletionKeptClient, consentDeletionKeptUser)

			reusedID, err := testutils.ImportResource(tc.resourceType, document, false)
			ts.Require().NoError(err, "Failed to import a resource with the deleted ID")
			defer func() { ts.NoError(tc.remove(reusedID), "Failed to delete the second resource") }()
			ts.Require().Equal(id, reusedID, "The second resource must reuse the ID")
			ts.requireConsentPrompt(ts.signIn(clientID, username))
		})
	}
}

// Nothing in the APIs lets two people authorize one consent, or creates one in another deployment, so those
// are stored directly. A deletion must leave both alone and take only the deleted user's authorization away.
func (ts *ConsentDeletionTestSuite) TestConsentsOfOthersAreKept() {
	const (
		username         = "consent_deletion_shared"
		clientID         = "consent_deletion_other_deployment"
		otherUserID      = "0199a1b2-7c3d-7e4f-9a8b-00000000e003"
		sharedConsentID  = "0199a1b2-7c3d-7e4f-9a8b-00000000e004"
		foreignConsentID = "0199a1b2-7c3d-7e4f-9a8b-00000000e005"
	)
	userID, err := testutils.ImportResource("user",
		ts.userDocument("0199a1b2-7c3d-7e4f-9a8b-00000000e001", username), false)
	ts.Require().NoError(err, "Failed to import the user")
	appID, err := testutils.ImportResource("application",
		ts.applicationDocument("0199a1b2-7c3d-7e4f-9a8b-00000000e002", clientID), false)
	ts.Require().NoError(err, "Failed to import the application")
	ts.storeConsent(ts.deploymentID(), sharedConsentID, ts.keptAppID, userID, otherUserID)
	ts.storeConsent("other-deployment", foreignConsentID, appID, userID)

	ts.Require().NoError(testutils.DeleteUser(userID), "Failed to delete the user")
	ts.Require().NoError(testutils.DeleteApplication(appID), "Failed to delete the application")

	ts.Equal(otherUserID, ts.authorizedBy(sharedConsentID), "Only the deleted user's authorization may go")
	ts.Equal(userID, ts.authorizedBy(foreignConsentID), "A consent of another deployment must stay")
}

// Deleting a user deletes the personal agents it owns, and a consent given to one of them goes too, even
// when somebody else authorized it.
func (ts *ConsentDeletionTestSuite) TestConsentOfAPersonalAgentIsDeletedWithItsOwner() {
	ownerID, err := testutils.ImportResource("user",
		ts.userDocument("0199a1b2-7c3d-7e4f-9a8b-00000000f001", "consent_deletion_owner"), false)
	ts.Require().NoError(err, "Failed to import the owner")
	document := ts.agentClientDocument("0199a1b2-7c3d-7e4f-9a8b-00000000f002", "consent_deletion_personal")
	document["kind"] = "personal-assistant"
	document["owner"] = testutils.LocalAgentOwner(ownerID)
	document["inboundAuthConfig"].([]map[string]interface{})[0]["config"].(map[string]interface{})["pkceRequired"] = true
	agentID, err := testutils.ImportResource("agent", document, false)
	ts.Require().NoError(err, "Failed to import the personal agent")
	ts.storeConsent(ts.deploymentID(), "0199a1b2-7c3d-7e4f-9a8b-00000000f003", agentID, ts.keptUserID)
	ts.Require().Equal("1", ts.consentCount(agentID))

	ts.Require().NoError(testutils.DeleteUser(ownerID), "Failed to delete the owner")

	ts.Equal("0", ts.consentCount(agentID), "No consent may outlive the personal agent")
	ts.requireConsentRemembered(consentDeletionKeptClient, consentDeletionKeptUser)
}

// userDocument returns the import document of a user signing in as username.
func (ts *ConsentDeletionTestSuite) userDocument(id, username string) map[string]interface{} {
	return map[string]interface{}{
		"id": id, "ouId": ts.ouID, "type": consentDeletionUserType,
		"attributes":  map[string]interface{}{"username": username, "email": username + "@example.com"},
		"credentials": map[string]interface{}{"password": consentDeletionPassword},
	}
}

// applicationDocument returns the import document of an application that asks for consent.
func (ts *ConsentDeletionTestSuite) applicationDocument(id, clientID string) map[string]interface{} {
	document := ts.withSignIn(map[string]interface{}{
		"id": id, "ouId": ts.ouID, "type": "fullstack", "name": clientID,
	}, clientID)
	document["allowedAgentTypes"] = []string{consentDeletionAgentType}
	return document
}

// agentClientDocument returns the import document of an agent users sign in to, which asks for consent.
func (ts *ConsentDeletionTestSuite) agentClientDocument(id, clientID string) map[string]interface{} {
	return ts.withSignIn(map[string]interface{}{
		"id": id, "ouId": ts.ouID, "type": consentDeletionAgentType,
		"attributes": map[string]interface{}{"name": clientID},
	}, clientID)
}

// agentSubjectDocument returns the import document of an agent that itself signs in as username.
func (ts *ConsentDeletionTestSuite) agentSubjectDocument(id, username string) map[string]interface{} {
	return map[string]interface{}{
		"id": id, "ouId": ts.ouID, "type": consentDeletionAgentType,
		"attributes": map[string]interface{}{
			"name": username, "username": username, "email": username + "@example.com",
		},
		"credentials": map[string]interface{}{"password": consentDeletionPassword},
	}
}

// withSignIn adds to document an OAuth client that signs users in with the consent flow and requests
// an attribute, which is what makes consent apply.
func (ts *ConsentDeletionTestSuite) withSignIn(
	document map[string]interface{}, clientID string) map[string]interface{} {
	document["authFlowId"] = ts.flowID
	document["allowedUserTypes"] = []string{consentDeletionUserType}
	document["assertion"] = map[string]interface{}{"userAttributes": []string{"email"}}
	document["inboundAuthConfig"] = []map[string]interface{}{{
		"type": "oauth2",
		"config": map[string]interface{}{
			"clientId":                clientID,
			"clientSecret":            consentDeletionSecret,
			"redirectUris":            []string{consentDeletionRedirectURI},
			"grantTypes":              []string{"authorization_code"},
			"responseTypes":           []string{"code"},
			"tokenEndpointAuthMethod": "client_secret_basic",
		},
	}}
	return document
}

// signIn submits the credentials of username to the client's sign-in and returns the step after it.
func (ts *ConsentDeletionTestSuite) signIn(clientID, username string) *testutils.FlowStep {
	ts.T().Helper()

	resp, err := testutils.InitiateAuthorizationFlow(
		clientID, consentDeletionRedirectURI, "code", "openid", "consent-deletion-state")
	ts.Require().NoError(err, "Failed to start the authorization")
	defer resp.Body.Close()
	ts.Require().Equal(http.StatusFound, resp.StatusCode)
	_, executionID, err := testutils.ExtractAuthData(resp.Header.Get("Location"))
	ts.Require().NoError(err, "Failed to read the flow from %s", resp.Header.Get("Location"))

	step, err := testutils.ExecuteAuthenticationFlow(executionID, nil, "")
	ts.Require().NoError(err, "Failed to start the sign-in")
	step, err = testutils.ExecuteAuthenticationFlow(executionID, map[string]string{
		"username": username, "password": consentDeletionPassword,
	}, "action_001", step.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit credentials")
	return step
}

// requireConsentPrompt asserts the step asks for consent and returns the purposes it asks about.
func (ts *ConsentDeletionTestSuite) requireConsentPrompt(step *testutils.FlowStep) []consentPurposePrompt {
	ts.T().Helper()

	ts.Require().Equal("INCOMPLETE", step.FlowStatus, "The sign-in must stop for consent: %+v", step.Error)
	ts.Require().NotNil(step.Data)
	prompt, ok := step.Data.AdditionalData[consentPromptDataKey].(string)
	ts.Require().True(ok, "The step must carry the consent prompt")
	var purposes []consentPurposePrompt
	ts.Require().NoError(json.Unmarshal([]byte(prompt), &purposes))
	ts.Require().NotEmpty(purposes, "At least one purpose must be prompted")
	return purposes
}

// approveConsent signs username in to the client and approves everything it is asked for.
func (ts *ConsentDeletionTestSuite) approveConsent(clientID, username string) {
	ts.T().Helper()

	step := ts.signIn(clientID, username)
	purposes := ts.requireConsentPrompt(step)
	step, err := testutils.ExecuteAuthenticationFlow(step.ExecutionID, map[string]string{
		consentInputIdentifier: decisionsFor(purposes, true, ""),
	}, consentApproveAction, step.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit the approval")
	ts.Require().Equal("COMPLETE", step.FlowStatus, "Approving must complete the sign-in")
}

// requireConsentRemembered asserts username signs in to the client without being asked for consent.
func (ts *ConsentDeletionTestSuite) requireConsentRemembered(clientID, username string) {
	ts.T().Helper()
	ts.Require().Equal("COMPLETE", ts.signIn(clientID, username).FlowStatus,
		"An earlier approval must complete the sign-in without a prompt")
}

// consentCount returns how many stored approvals the ID gave or was given.
func (ts *ConsentDeletionTestSuite) consentCount(id string) string {
	ts.T().Helper()

	return ts.queryRuntimeDB(fmt.Sprintf(`SELECT COUNT(*) FROM "CONSENT" C `+
		`LEFT JOIN "CONSENT_AUTHORIZATION" A ON A.CONSENT_ID = C.ID WHERE C.GROUP_ID = '%[1]s' OR A.USER_ID = '%[1]s';`,
		id))
}

// queryRuntimeDB runs a statement on the runtime persistent database and returns its output.
func (ts *ConsentDeletionTestSuite) queryRuntimeDB(statement string) string {
	ts.T().Helper()

	output, err := testutils.QueryRuntimeDB(statement)
	ts.Require().NoError(err, "Failed to run a statement on the consent records")
	return output
}

// deploymentID returns the deployment the server stores consents under.
func (ts *ConsentDeletionTestSuite) deploymentID() string {
	ts.T().Helper()
	return ts.queryRuntimeDB(fmt.Sprintf(
		`SELECT DISTINCT DEPLOYMENT_ID FROM "CONSENT" WHERE GROUP_ID = '%s';`, ts.keptAppID))
}

// storeConsent stores a consent given to groupID and authorized by each of userIDs, until the test ends.
func (ts *ConsentDeletionTestSuite) storeConsent(deploymentID, id, groupID string, userIDs ...string) {
	ts.T().Helper()

	ts.queryRuntimeDB(fmt.Sprintf(`INSERT INTO "CONSENT" (DEPLOYMENT_ID, ID, GROUP_ID, STATUS) `+
		`VALUES ('%s', '%s', '%s', 'ACTIVE');`, deploymentID, id, groupID))
	ts.T().Cleanup(func() {
		ts.queryRuntimeDB(fmt.Sprintf(`DELETE FROM "CONSENT_AUTHORIZATION" WHERE CONSENT_ID = '%s';`, id))
		ts.queryRuntimeDB(fmt.Sprintf(`DELETE FROM "CONSENT" WHERE ID = '%s';`, id))
	})
	for i, userID := range userIDs {
		ts.queryRuntimeDB(fmt.Sprintf(`INSERT INTO "CONSENT_AUTHORIZATION" `+
			`(DEPLOYMENT_ID, ID, CONSENT_ID, USER_ID, TYPE, STATUS) `+
			`VALUES ('%s', '%s', '%s', '%s', 'AUTHORIZATION', 'APPROVED');`,
			deploymentID, fmt.Sprintf("%d%s", i+1, id[1:]), id, userID))
	}
}

// authorizedBy returns who authorized a stored consent.
func (ts *ConsentDeletionTestSuite) authorizedBy(consentID string) string {
	ts.T().Helper()
	return ts.queryRuntimeDB(fmt.Sprintf(`SELECT A.USER_ID FROM "CONSENT" C `+
		`JOIN "CONSENT_AUTHORIZATION" A ON A.CONSENT_ID = C.ID WHERE C.ID = '%s';`, consentID))
}
