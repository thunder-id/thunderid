// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package execution

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	invitationUserType  = "invitation-type"
	invitationOtherType = "invitation-other-type"
	invitationPassword  = "Invitation@123"
	// invitationTemplates is the designer's template file, so the flow under test is the shipped sample.
	invitationTemplates = "../../../../frontend/packages/configure-flows/src/data/templates.json"

	errCodeInvitationAuthRequired      = "FES-1017"
	errCodeInvitationPermission        = "FES-1019"
	errCodeTargetNotDirectChild        = "SHR-1030"
	errCodeFlowNotShared               = "FES-1029"
	errCodeNotTheInviter               = "FET-1136"
	errCodeInvitationOUMissing         = "FES-1027"
	errCodeInvitedRoleNotAllowed       = "FET-1133"
	errCodeInvitedTypeNotAllowed       = "FET-1054"
	errCodeInvitationInsufficientPerms = "FET-1027"
	errCodeExecutionNotFound           = "FES-1004"
	errCodeInvitationPending           = "FET-1145"
	errCodeInvitationClosed            = "INV-1003"
	errCodeInvitationNotUsable         = "INV-1007"

	// The template's two branches, which suffix the actions each one prompts with.
	branchExisting = "existing"
	branchNew      = "new"
)

// InvitationTestSuite runs the sample invitation flow. The user type lives in parent; the admins
// hold the org permission through a role in their own unit, and their tokens carry that unit as ouId.
type InvitationTestSuite struct {
	suite.Suite

	smtp     *testutils.MockSMTPServer
	senderID string
	// The admins live outside the default OU, and a sign-in is bounded to its application's OU.
	signIn testutils.OUSignInApps
	// flowID is the flow the parent owns and shares with the child's subtree; unsharedFlowID it shares with no one.
	flowID         string
	unsharedFlowID string

	parentOUID     string
	childOUID      string
	grandchildOUID string
	// siblingOUID is another child of the parent, which the flow's sharing policy does not name.
	siblingOUID string
	userTypeID  string
	otherTypeID string

	childAdminToken      string
	grandchildAdminToken string
	siblingAdminToken    string
	limitedAdminToken    string
	// childRSID is the resource server the child admin's org permission and ownedRoleID's permission are on.
	childRSID string

	ownedRoleID  string
	closedRoleID string
	// inviteTokens holds the token each emailed invite carries, by invitation.
	inviteTokens map[string]string

	userIDs []string
	roleIDs []string
	rsIDs   []string
}

func TestInvitationTestSuite(t *testing.T) {
	suite.Run(t, new(InvitationTestSuite))
}

func (ts *InvitationTestSuite) SetupSuite() {
	ts.inviteTokens = map[string]string{}
	var err error
	ts.smtp = testutils.NewMockSMTPServer(0)
	ts.Require().NoError(ts.smtp.Start(), "start the mock SMTP server")
	ts.senderID, err = testutils.CreateSMTPEmailProvider("User Invitation Test Provider",
		"localhost", ts.smtp.GetPort(), "noreply@thunderid.test")
	ts.Require().NoError(err, "create the SMTP email provider")

	ts.parentOUID, err = testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: "invitation-parent", Name: "User Invitation Parent",
	})
	ts.Require().NoError(err, "create parent OU")
	ts.childOUID, err = testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: "invitation-child", Name: "User Invitation Child", Parent: &ts.parentOUID,
	})
	ts.Require().NoError(err, "create child OU")
	ts.grandchildOUID, err = testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: "invitation-grandchild", Name: "User Invitation Grandchild", Parent: &ts.childOUID,
	})
	ts.Require().NoError(err, "create grandchild OU")
	ts.siblingOUID, err = testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: "invitation-sibling", Name: "User Invitation Sibling", Parent: &ts.parentOUID,
	})
	ts.Require().NoError(err, "create sibling OU")

	ts.userTypeID, err = testutils.CreateUserType(testutils.UserType{
		Handle:      invitationUserType,
		DisplayName: "User Invitation Test Type",
		OUID:        ts.parentOUID,
		Schema: map[string]interface{}{
			"username": map[string]interface{}{"type": "string"},
			"email":    map[string]interface{}{"type": "string"},
			"password": map[string]interface{}{"type": "string", "credential": true},
		},
	})
	ts.Require().NoError(err, "create user type")
	ts.otherTypeID, err = testutils.CreateUserType(testutils.UserType{
		Handle: invitationOtherType, DisplayName: "User Invitation Other Type", OUID: ts.parentOUID,
		Schema: map[string]interface{}{"email": map[string]interface{}{"type": "string"}},
	})
	ts.Require().NoError(err, "create the other user type")

	childAdmin := ts.adminToken(ts.childOUID, "child", []string{"org"})
	ts.childAdminToken = childAdmin.token
	ts.childRSID = childAdmin.rsID
	ts.grandchildAdminToken = ts.adminToken(ts.grandchildOUID, "grandchild", []string{"org"}).token
	ts.siblingAdminToken = ts.adminToken(ts.siblingOUID, "sibling", []string{"org"}).token
	ts.limitedAdminToken = ts.adminToken(ts.childOUID, "limited", []string{"org:user"}).token

	s := &ts.Suite
	ts.ownedRoleID = createRole(s, &ts.roleIDs, ts.childOUID, childAdmin.rsID, "User Invitation Viewer",
		[]string{"org:user:view"})
	ts.closedRoleID = createRole(s, &ts.roleIDs, ts.parentOUID, "", "User Invitation Closed", nil)
	status, raw := ts.request(testutils.GetHTTPClient(), http.MethodPost,
		"/roles/"+ts.closedRoleID+"/sharing-policies", map[string]interface{}{
			"childUnits": map[string]interface{}{"mode": "selected", "units": []map[string]interface{}{{
				"ouId": ts.childOUID, "reach": "unit",
				"overlayRules": map[string]interface{}{"assignments": map[string]interface{}{"editable": false}},
			}}},
		})
	ts.Require().Equal(http.StatusCreated, status, "share the closed role: %s", raw)

	ts.flowID, err = testutils.CreateFlow(testutils.Flow{
		Name: "User Invitation Test Flow", FlowType: "INVITATION", Handle: "invitation-test-flow",
		Nodes: ts.templateNodes(), OUID: ts.parentOUID,
	})
	ts.Require().NoError(err, "create the flow from the designer template")
	status, raw = ts.request(testutils.GetHTTPClient(), http.MethodPost,
		"/flows/"+ts.flowID+"/sharing-policies", map[string]interface{}{
			"childUnits": map[string]interface{}{"mode": "selected", "units": []map[string]interface{}{{
				"ouId": ts.childOUID, "reach": "subtree",
			}}},
		})
	ts.Require().Equal(http.StatusCreated, status, "share the flow with the child's subtree: %s", raw)
	ts.unsharedFlowID, err = testutils.CreateFlow(testutils.Flow{
		Name: "User Invitation Unshared Flow", FlowType: "INVITATION", Handle: "invitation-unshared-flow",
		Nodes: ts.templateNodes(), OUID: ts.parentOUID,
	})
	ts.Require().NoError(err, "create the flow shared with no one")
}

func (ts *InvitationTestSuite) SetupTest() {
	ts.smtp.ClearEmails()
}

func (ts *InvitationTestSuite) TearDownSuite() {
	if err := ts.signIn.DeleteAll(); err != nil {
		ts.T().Logf("teardown: delete sign-in applications: %v", err)
	}
	for _, id := range []string{ts.flowID, ts.unsharedFlowID} {
		if id != "" {
			if err := testutils.DeleteFlow(id); err != nil {
				ts.T().Logf("teardown: delete flow %s: %v", id, err)
			}
		}
	}
	for _, id := range ts.roleIDs {
		if err := testutils.DeleteRole(id); err != nil {
			ts.T().Logf("teardown: delete role %s: %v", id, err)
		}
	}
	for _, id := range ts.userIDs {
		if err := testutils.DeleteUser(id); err != nil {
			ts.T().Logf("teardown: delete user %s: %v", id, err)
		}
	}
	for _, id := range ts.rsIDs {
		if err := testutils.DeleteResourceServerWithChildren(id); err != nil {
			ts.T().Logf("teardown: delete resource server %s: %v", id, err)
		}
	}
	for _, id := range []string{ts.userTypeID, ts.otherTypeID} {
		if id != "" {
			if err := testutils.DeleteUserType(id); err != nil {
				ts.T().Logf("teardown: delete user type %s: %v", id, err)
			}
		}
	}
	for _, id := range []string{ts.grandchildOUID, ts.childOUID, ts.siblingOUID, ts.parentOUID} {
		if id != "" {
			if err := testutils.DeleteOrganizationUnit(id); err != nil {
				ts.T().Logf("teardown: delete OU %s: %v", id, err)
			}
		}
	}
	if ts.senderID != "" {
		if err := testutils.DeleteNotificationSender(ts.senderID); err != nil {
			ts.T().Logf("teardown: delete email provider: %v", err)
		}
	}
	if ts.smtp != nil {
		if err := ts.smtp.Stop(); err != nil {
			ts.T().Logf("teardown: stop the mock SMTP server: %v", err)
		}
	}
}

// An existing user accepts: the parent shares them into the child, and the role is assigned there as the
// admin, although the acceptance carries no token.
func (ts *InvitationTestSuite) TestExistingUser_AcceptSharesIntoAAndAssignsRoles() {
	email := "invitation-existing@thunderid.test"
	userID := ts.createUser(ts.parentOUID, "invitation-existing", email)

	invitationID := ts.invite(ts.childAdminToken, email, ts.ownedRoleID, branchExisting)
	ts.Empty(ts.policyUnits(userID), "nothing is shared before acceptance")
	ts.Equal("PENDING", ts.invitation(invitationID).Status)

	step := ts.accept(invitationID, "action_accept_"+branchExisting)

	ts.NotEqual("ERROR", step.FlowStatus, "%+v", step)
	ts.Contains(ts.policyUnits(userID), ts.childOUID)
	ts.Contains(ts.assigneesInChild(ts.ownedRoleID), userID)
	ts.Equal("ACCEPTED", ts.invitation(invitationID).Status)
}

// An admin who loses the org permission after inviting assigns no roles: the roles were selected with a copy
// of their token, which acceptance checks against what they hold now. The share, on the owner's authority, stays.
func (ts *InvitationTestSuite) TestAdminWhoLostTheOrgPermission_AssignsNoRoles() {
	// The admin holds the org permission on the resource server the owned role grants on, as an organization's
	// admins all hold it on the System resource server.
	admin := ts.adminTokenOn(ts.childOUID, "revoked", []string{"org"}, ts.childRSID, invitationRSIdentifier("child"))
	email := "invitation-revoked@thunderid.test"
	userID := ts.createUser(ts.parentOUID, "invitation-revoked", email)
	invitationID := ts.invite(admin.token, email, ts.ownedRoleID, branchExisting)

	ts.Require().NoError(testutils.RemoveRoleAssignments(admin.roleID,
		[]testutils.Assignment{{ID: admin.userID, Type: "user"}}), "revoke the admin's org permission")
	step := ts.accept(invitationID, "action_accept_"+branchExisting)

	ts.NotEqual("ERROR", step.FlowStatus, "%+v", step)
	ts.Contains(ts.policyUnits(userID), ts.childOUID)
	ts.NotContains(ts.assigneesInChild(ts.ownedRoleID), userID)
}

// A new user is created at acceptance in the user type's unit, then shared into the child with the role. The
// type's unit is the child's parent, which only the deployment-wide permission reaches.
func (ts *InvitationTestSuite) TestNewUser_CreatedAtAcceptanceInTheRoot() {
	username, email := "invitation-new", "invitation-new@thunderid.test"
	admin := ts.adminTokenOn(ts.childOUID, "new-user", []string{"system"}, ts.childRSID,
		invitationRSIdentifier("child"))

	invitationID := ts.invite(admin.token, email, ts.ownedRoleID, branchNew)
	ts.Nil(ts.findUser(username), "no user exists before acceptance")

	step := ts.accept(invitationID, "action_accept_"+branchNew)
	ts.Require().Equal("INCOMPLETE", step.FlowStatus, "%+v", step)
	step = ts.continueAsInvitee(step.ExecutionID, step.ChallengeToken, "action_user_details",
		map[string]string{"username": username, "password": invitationPassword})
	ts.NotEqual("ERROR", step.FlowStatus, "%+v", step)

	user := ts.findUser(username)
	ts.Require().NotNil(user, "the user is created at acceptance")
	ts.userIDs = append(ts.userIDs, user.ID)
	ts.Equal(ts.parentOUID, user.OUID)
	ts.Contains(ts.policyUnits(user.ID), ts.childOUID)
	ts.Contains(ts.assigneesInChild(ts.ownedRoleID), user.ID)
	record := ts.invitation(invitationID)
	ts.Equal("ACCEPTED", record.Status)
	ts.Equal(user.ID, record.acceptedUserID())
}

// The resume endpoint returns the challenge token of the run's first request, so the execution ID alone does not
// take the first step.
func (ts *InvitationTestSuite) TestResume_TheLinkTokenProvesTheFirstRequestOnly() {
	email := "invitation-first-request@thunderid.test"
	admin := ts.adminTokenOn(ts.childOUID, "first-request", []string{"system"}, ts.childRSID,
		invitationRSIdentifier("child"))
	invitationID := ts.invite(admin.token, email, ts.ownedRoleID, branchNew)
	token := ts.inviteTokens[invitationID]
	status, run, errResp := ts.resumeLink(invitationID, token)
	ts.Require().Equal(http.StatusOK, status, "%+v", errResp)

	// Verify Invite takes the link's token in place of a challenge token.
	status, step, errResp := ts.execute("", map[string]interface{}{
		"executionId": run.ExecutionID, "inputs": map[string]string{"inviteToken": token}, "verbose": true,
	})
	ts.Require().Equal(http.StatusOK, status, "%+v", errResp)
	ts.Require().Nil(step.Error, "%+v", step)
	ts.Equal("INCOMPLETE", step.FlowStatus, "%+v", step)
	ts.Require().NotEmpty(step.ChallengeToken)

	for name, challengeToken := range map[string]string{"none": "", "the one resume returned": run.ChallengeToken} {
		body := map[string]interface{}{"executionId": run.ExecutionID, "action": "action_accept_" + branchNew}
		if challengeToken != "" {
			body["challengeToken"] = challengeToken
		}
		status, refused, errResp := ts.execute("", body)
		ts.Require().Equal(http.StatusOK, status, "%+v", errResp)
		ts.Equal("ERROR", refused.FlowStatus, "a later step with %s is refused: %+v", name, refused)
		ts.Require().NotNil(refused.Error, name)
		ts.Equal("ICS-1002", refused.Error.Code, name)
	}

	step = ts.continueAsInvitee(run.ExecutionID, step.ChallengeToken, "action_accept_"+branchNew, nil)
	ts.NotEqual("ERROR", step.FlowStatus, "the latest challenge token continues: %+v", step)
}

func (ts *InvitationTestSuite) TestInviteeInputs_CannotChangeTheInvitedEmail() {
	username, email := "invitation-own-email", "invitation-own-email@thunderid.test"
	admin := ts.adminTokenOn(ts.childOUID, "own-email", []string{"system"}, ts.childRSID,
		invitationRSIdentifier("child"))
	invitationID := ts.invite(admin.token, email, ts.ownedRoleID, branchNew)

	token := ts.inviteTokens[invitationID]
	status, run, errResp := ts.resumeLink(invitationID, token)
	ts.Require().Equal(http.StatusOK, status, "%+v", errResp)
	status, step, errResp := ts.execute("", map[string]interface{}{
		"executionId": run.ExecutionID, "challengeToken": run.ChallengeToken, "verbose": true,
		"inputs": map[string]string{"inviteToken": token, "email": "someone-else@thunderid.test"},
	})
	ts.Require().Equal(http.StatusOK, status, "%+v", errResp)
	ts.Require().Nil(step.Error, "%+v", step)
	step = ts.continueAsInvitee(step.ExecutionID, step.ChallengeToken, "action_accept_"+branchNew, nil)
	step = ts.continueAsInvitee(step.ExecutionID, step.ChallengeToken, "action_user_details",
		map[string]string{"username": username, "password": invitationPassword})
	ts.NotEqual("ERROR", step.FlowStatus, "%+v", step)

	user := ts.findUser(username)
	ts.Require().NotNil(user, "the user is created at acceptance")
	ts.userIDs = append(ts.userIDs, user.ID)
	var attributes map[string]interface{}
	ts.Require().NoError(json.Unmarshal(user.Attributes, &attributes))
	ts.Equal(email, attributes["email"], "the account keeps the invited email")
}

func (ts *InvitationTestSuite) TestUndeliveredInvite_LinkGoesToTheAdmin() {
	nodes := ts.templateNodes()
	for _, node := range nodes {
		if id, _ := node["id"].(string); strings.HasPrefix(id, "send_invite_email_") {
			delete(node["properties"].(map[string]interface{}), "senderId")
		}
	}
	flowID, err := testutils.CreateFlow(testutils.Flow{
		Name: "User Invitation No Provider Flow", FlowType: "INVITATION", Handle: "invitation-no-provider-flow",
		Nodes: nodes, OUID: ts.parentOUID,
	})
	ts.Require().NoError(err, "create the flow without an email provider")
	defer func() {
		if err := testutils.DeleteFlow(flowID); err != nil {
			ts.T().Logf("delete the flow without an email provider: %v", err)
		}
	}()
	status, raw := ts.request(testutils.GetHTTPClient(), http.MethodPost,
		"/flows/"+flowID+"/sharing-policies", map[string]interface{}{
			"childUnits": map[string]interface{}{"mode": "selected", "units": []map[string]interface{}{{
				"ouId": ts.childOUID, "reach": "subtree",
			}}},
		})
	ts.Require().Equal(http.StatusCreated, status, "share the flow with the child's subtree: %s", raw)

	status, step, errResp := ts.execute(ts.childAdminToken, map[string]interface{}{
		"flowId": flowID, "action": "action_submit_email",
		"inputs": map[string]string{"email": "invitation-undelivered@thunderid.test"},
	})
	ts.Require().Equal(http.StatusOK, status, "%+v", errResp)
	step = ts.continueAsAdmin(ts.childAdminToken, step, "action_invite_new", nil)
	ts.Require().Nil(step.Error, "%+v", step)
	step = ts.continueAsAdmin(ts.childAdminToken, step, "action_roles_"+branchNew,
		map[string]string{"roles": ts.ownedRoleID})

	ts.NotEmpty(step.Data.AdditionalData["inviteLink"], "the admin gets the link the email could not carry")
	ts.Empty(ts.smtp.GetEmails(), "no invite is emailed")
}

// An invitation's admin could accept for an existing user with the link, so a Generate Invite step that sets
// exposeInviteLink still leaves it to the email.
func (ts *InvitationTestSuite) TestExposeInviteLink_IgnoredInInvitation() {
	nodes := ts.templateNodes()
	generateNodes := 0
	for _, node := range nodes {
		executor, _ := node["executor"].(map[string]interface{})
		if executor["name"] != "InviteExecutor" || executor["mode"] != "generate" {
			continue
		}
		properties, _ := node["properties"].(map[string]interface{})
		if properties == nil {
			properties = map[string]interface{}{}
		}
		properties["exposeInviteLink"] = true
		node["properties"] = properties
		generateNodes++
	}
	ts.Require().Positive(generateNodes, "the template has a Generate Invite step to set exposeInviteLink on")
	flowID, err := testutils.CreateFlow(testutils.Flow{
		Name: "User Invitation Exposed Link Flow", FlowType: "INVITATION", Handle: "invitation-exposed-link-flow",
		Nodes: nodes, OUID: ts.parentOUID,
	})
	ts.Require().NoError(err, "create the flow that asks to expose the link")
	defer func() {
		if err := testutils.DeleteFlow(flowID); err != nil {
			ts.T().Logf("delete the flow that asks to expose the link: %v", err)
		}
	}()
	status, raw := ts.request(testutils.GetHTTPClient(), http.MethodPost,
		"/flows/"+flowID+"/sharing-policies", map[string]interface{}{
			"childUnits": map[string]interface{}{"mode": "selected", "units": []map[string]interface{}{{
				"ouId": ts.childOUID, "reach": "subtree",
			}}},
		})
	ts.Require().Equal(http.StatusCreated, status, "share the flow with the child's subtree: %s", raw)

	status, step, errResp := ts.execute(ts.childAdminToken, map[string]interface{}{
		"flowId": flowID, "action": "action_submit_email",
		"inputs": map[string]string{"email": "invitation-exposed@thunderid.test"},
	})
	ts.Require().Equal(http.StatusOK, status, "%+v", errResp)
	step = ts.continueAsAdmin(ts.childAdminToken, step, "action_invite_new", nil)
	ts.Require().Nil(step.Error, "%+v", step)
	step = ts.continueAsAdmin(ts.childAdminToken, step, "action_roles_"+branchNew,
		map[string]string{"roles": ts.ownedRoleID})
	ts.Require().Nil(step.Error, "%+v", step)

	ts.Empty(step.Data.AdditionalData["inviteLink"], "the admin gets no link to accept with")
	ts.Len(ts.smtp.GetEmails(), 1, "the invite is emailed")
}

func (ts *InvitationTestSuite) TestDecline_WritesNothing() {
	email := "invitation-declines@thunderid.test"
	userID := ts.createUser(ts.parentOUID, "invitation-declines", email)
	invitationID := ts.invite(ts.childAdminToken, email, ts.ownedRoleID, branchExisting)

	step := ts.accept(invitationID, "action_decline_"+branchExisting)

	ts.Nil(step.Error, "%+v", step)
	ts.Equal("Invitation declined", step.Data.AdditionalData["message"], "the flow reaches the declined screen")
	ts.Empty(ts.policyUnits(userID))
	ts.NotContains(ts.assigneesInChild(ts.ownedRoleID), userID)
	ts.Equal("DECLINED", ts.invitation(invitationID).Status)
}

// The admin's execution ends at the status screen: the invitation carries the invitee's part.
func (ts *InvitationTestSuite) TestAdminExecution_EndsAtTheStatusScreen() {
	email := "invitation-handoff@thunderid.test"
	ts.createUser(ts.parentOUID, "invitation-handoff", email)
	step := ts.start(ts.childAdminToken, email)
	step = ts.continueAsAdmin(ts.childAdminToken, step, "action_roles_"+branchExisting,
		map[string]string{"roles": ts.ownedRoleID})
	ts.Require().Nil(step.Error, "%+v", step)
	ts.Equal("COMPLETE", step.FlowStatus, "%+v", step)
	ts.Require().Len(ts.smtp.GetEmails(), 1, "one invite is emailed")

	status, _, errResp := ts.execute(ts.childAdminToken, map[string]interface{}{
		"executionId": step.ExecutionID, "challengeToken": step.ChallengeToken})

	ts.Require().Equal(http.StatusBadRequest, status, "the admin's execution is not kept")
	ts.Equal(errCodeExecutionNotFound, errResp.Code)
}

// A second invitation of a contact with a pending one into the unit is refused before anything is sent, and the
// first stays usable.
func (ts *InvitationTestSuite) TestSecondInvitation_Refused() {
	email := "invitation-twice@thunderid.test"
	userID := ts.createUser(ts.parentOUID, "invitation-twice", email)
	invitationID := ts.invite(ts.childAdminToken, email, ts.ownedRoleID, branchExisting)
	ts.smtp.ClearEmails()

	step := ts.start(ts.childAdminToken, email)
	step = ts.continueAsAdmin(ts.childAdminToken, step, "action_roles_"+branchExisting,
		map[string]string{"roles": ts.ownedRoleID})

	ts.Require().NotNil(step.Error, "the admin is told and asked for another email: %+v", step)
	ts.Equal(errCodeInvitationPending, step.Error.Code)
	ts.Equal("INCOMPLETE", step.FlowStatus, "the admin can enter another email")
	ts.Empty(ts.smtp.GetEmails(), "no second invite is emailed")
	ts.Equal("PENDING", ts.invitation(invitationID).Status)
	accepted := ts.accept(invitationID, "action_accept_"+branchExisting)
	ts.Equal("COMPLETE", accepted.FlowStatus, "%+v", accepted)
	ts.Contains(ts.policyUnits(userID), ts.childOUID)
}

// After a refused contact, the admin enters another email in the same execution. The invitation goes to that
// person and carries what the execution holds now, not what it held when the contact was refused.
func (ts *InvitationTestSuite) TestRefusedContact_AnotherEmailIsInvitedInstead() {
	first := "invitation-retry-first@thunderid.test"
	ts.createUser(ts.parentOUID, "invitation-retry-first", first)
	ts.invite(ts.childAdminToken, first, ts.ownedRoleID, branchExisting)
	ts.smtp.ClearEmails()
	second := "invitation-retry-second@thunderid.test"
	secondID := ts.createUser(ts.parentOUID, "invitation-retry-second", second)

	step := ts.start(ts.childAdminToken, first)
	step = ts.continueAsAdmin(ts.childAdminToken, step, "action_roles_"+branchExisting,
		map[string]string{"roles": ts.ownedRoleID})
	ts.Require().NotNil(step.Error, "%+v", step)
	ts.Require().Equal(errCodeInvitationPending, step.Error.Code)
	step = ts.continueAsAdmin(ts.childAdminToken, step, "action_submit_email", map[string]string{"email": second})
	ts.Require().Nil(step.Error, "%+v", step)
	ts.Equal("COMPLETE", step.FlowStatus, "the roles picked before are kept, so the invite is sent: %+v", step)

	emails := ts.smtp.GetEmails()
	ts.Require().Len(emails, 1, "one invite is emailed")
	ts.Contains(emails[0].To, second)
	link := emails[0].ExtractRecoveryLink()
	invitationID := testutils.ExtractQueryParam(link, "invitationId")
	ts.inviteTokens[invitationID] = testutils.ExtractQueryParam(link, "inviteToken")
	accepted := ts.accept(invitationID, "action_accept_"+branchExisting)
	ts.Equal("COMPLETE", accepted.FlowStatus, "%+v", accepted)
	ts.Contains(ts.policyUnits(secondID), ts.childOUID, "the second person joins")
	ts.Equal(secondID, ts.invitation(invitationID).acceptedUserID())
}

// Resending emails a new link, which stops the one sent before, and restarts the validity, at most once a minute. An
// execution the old link opened before the resend still finishes.
func (ts *InvitationTestSuite) TestResend_SendsANewLink() {
	email := "invitation-resend@thunderid.test"
	userID := ts.createUser(ts.parentOUID, "invitation-resend", email)
	invitationID := ts.invite(ts.childAdminToken, email, ts.ownedRoleID, branchExisting)
	token := ts.inviteTokens[invitationID]
	openedBefore := ts.open(invitationID)
	ts.Require().Nil(openedBefore.Error, "%+v", openedBefore)
	ts.smtp.ClearEmails()

	status, raw := ts.requestAs(ts.childAdminToken, http.MethodPost, "/users/invitations/"+invitationID+"/resend")
	ts.Require().Equal(http.StatusTooManyRequests, status, "a resend right after sending waits: %s", raw)
	ts.Contains(string(raw), `"code":"INV-1008"`)
	ts.backdateSend(invitationID)

	status, raw = ts.requestAs(ts.childAdminToken, http.MethodPost, "/users/invitations/"+invitationID+"/resend")
	ts.Require().Equal(http.StatusOK, status, "resend: %s", raw)
	var resent struct {
		Invitation invitationRecord `json:"invitation"`
		InviteLink string           `json:"inviteLink"`
	}
	ts.Require().NoError(json.Unmarshal(raw, &resent))
	ts.Equal("PENDING", resent.Invitation.Status)
	ts.Equal(1, resent.Invitation.ResendCount)
	ts.Empty(resent.InviteLink, "an invitation's admin gets no link when the email is sent")
	emails := ts.smtp.GetEmails()
	ts.Require().Len(emails, 1, "the resent invite is emailed")
	link := emails[0].ExtractRecoveryLink()
	ts.Equal(invitationID, testutils.ExtractQueryParam(link, "invitationId"))
	newToken := testutils.ExtractQueryParam(link, "inviteToken")
	ts.Require().NotEmpty(newToken)
	ts.NotEqual(token, newToken, "a new link is sent")
	ts.inviteTokens[invitationID] = newToken
	status, _, errResp := ts.resumeLink(invitationID, token)
	ts.Require().Equal(http.StatusBadRequest, status, "the link sent before no longer opens")
	ts.Equal(errCodeInvitationNotUsable, errResp.Code)

	step := ts.continueAsInvitee(openedBefore.ExecutionID, openedBefore.ChallengeToken,
		"action_accept_"+branchExisting, nil)
	ts.Equal("COMPLETE", step.FlowStatus, "the execution opened before the resend finishes: %+v", step)
	ts.Contains(ts.policyUnits(userID), ts.childOUID)
	ts.Equal("ACCEPTED", ts.invitation(invitationID).Status)
}

// Revoking an invitation ends the execution the invitee opened, before anything is written, and its link no longer
// opens. A closed invitation cannot be revoked or resent again.
func (ts *InvitationTestSuite) TestRevoke_StopsTheInviteeMidway() {
	email := "invitation-revoked-midway@thunderid.test"
	userID := ts.createUser(ts.parentOUID, "invitation-revoked-midway", email)
	invitationID := ts.invite(ts.childAdminToken, email, ts.ownedRoleID, branchExisting)
	opened := ts.open(invitationID)
	ts.Require().Nil(opened.Error, "%+v", opened)

	status, raw := ts.requestAs(ts.childAdminToken, http.MethodPost, "/users/invitations/"+invitationID+"/revoke")
	ts.Require().Equal(http.StatusOK, status, "revoke: %s", raw)
	status, _, errResp := ts.execute("", map[string]interface{}{
		"executionId": opened.ExecutionID, "challengeToken": opened.ChallengeToken,
		"action": "action_accept_" + branchExisting})

	ts.Require().Equal(http.StatusBadRequest, status, "the invitee's execution ended")
	ts.Equal(errCodeExecutionNotFound, errResp.Code)
	ts.Empty(ts.policyUnits(userID), "nothing is shared")
	ts.Equal("REVOKED", ts.invitation(invitationID).Status)

	status, _, errResp = ts.resumeLink(invitationID, ts.inviteTokens[invitationID])
	ts.Require().Equal(http.StatusBadRequest, status, "the revoked link no longer opens")
	ts.Equal(errCodeInvitationNotUsable, errResp.Code)
	for _, action := range []string{"revoke", "resend"} {
		status, raw = ts.requestAs(ts.childAdminToken, http.MethodPost, "/users/invitations/"+invitationID+"/"+action)
		ts.Equal(http.StatusConflict, status, "%s a revoked invitation: %s", action, raw)
		ts.Contains(string(raw), errCodeInvitationClosed)
	}
}

// A used link does not open again.
func (ts *InvitationTestSuite) TestAcceptedLink_DoesNotOpenAgain() {
	email := "invitation-used@thunderid.test"
	ts.createUser(ts.parentOUID, "invitation-used", email)
	invitationID := ts.invite(ts.childAdminToken, email, ts.ownedRoleID, branchExisting)
	step := ts.accept(invitationID, "action_accept_"+branchExisting)
	ts.Require().Equal("COMPLETE", step.FlowStatus, "%+v", step)

	status, _, errResp := ts.resumeLink(invitationID, ts.inviteTokens[invitationID])

	ts.Require().Equal(http.StatusBadRequest, status)
	ts.Equal(errCodeInvitationNotUsable, errResp.Code)
}

// Opening the link again ends the execution it opened before; the newer one finishes.
func (ts *InvitationTestSuite) TestOpeningAgain_EndsTheEarlierExecution() {
	email := "invitation-reopened@thunderid.test"
	userID := ts.createUser(ts.parentOUID, "invitation-reopened", email)
	invitationID := ts.invite(ts.childAdminToken, email, ts.ownedRoleID, branchExisting)
	first := ts.open(invitationID)
	ts.Require().Nil(first.Error, "%+v", first)

	second := ts.open(invitationID)
	ts.Require().Nil(second.Error, "%+v", second)
	ts.NotEqual(first.ExecutionID, second.ExecutionID)

	status, _, errResp := ts.execute("", map[string]interface{}{
		"executionId": first.ExecutionID, "challengeToken": first.ChallengeToken,
		"action": "action_accept_" + branchExisting})
	ts.Require().Equal(http.StatusBadRequest, status, "the earlier execution ended")
	ts.Equal(errCodeExecutionNotFound, errResp.Code)
	step := ts.continueAsInvitee(second.ExecutionID, second.ChallengeToken, "action_accept_"+branchExisting, nil)
	ts.Equal("COMPLETE", step.FlowStatus, "%+v", step)
	ts.Contains(ts.policyUnits(userID), ts.childOUID)
}

// A link opens only with its own token, and an unknown invitation does not open.
func (ts *InvitationTestSuite) TestResumeRequest_Refused() {
	email := "invitation-wrong-token@thunderid.test"
	ts.createUser(ts.parentOUID, "invitation-wrong-token", email)
	invitationID := ts.invite(ts.childAdminToken, email, ts.ownedRoleID, branchExisting)

	for name, tc := range map[string]struct{ invitationID, token string }{
		"a wrong token":         {invitationID: invitationID, token: "not-the-token"},
		"no token":              {invitationID: invitationID},
		"an unknown invitation": {invitationID: "01a0c3f2-7c1e-7b10-9e5a-3f1d2c4b5a69", token: "token"},
	} {
		ts.Run(name, func() {
			status, _, errResp := ts.resumeLink(tc.invitationID, tc.token)

			ts.Require().Equal(http.StatusBadRequest, status)
			ts.Equal(errCodeInvitationNotUsable, errResp.Code)
		})
	}
	ts.Equal("PENDING", ts.invitation(invitationID).Status, "a refused link changes nothing")
}

// An admin lists, reads, resends and revokes the invitations of their own unit only.
func (ts *InvitationTestSuite) TestManagement_KeepsToTheAdminsUnit() {
	email := "invitation-listed@thunderid.test"
	ts.createUser(ts.parentOUID, "invitation-listed", email)
	invitationID := ts.invite(ts.childAdminToken, email, ts.ownedRoleID, branchExisting)

	status, raw := ts.requestAs(ts.childAdminToken, http.MethodGet, listPath(`status eq "PENDING"`))
	ts.Require().Equal(http.StatusOK, status, "%s", raw)
	ts.Contains(ts.listedIDs(raw), invitationID)
	status, raw = ts.requestAs(ts.childAdminToken, http.MethodGet, listPath(`status eq "ACCEPTED"`))
	ts.Require().Equal(http.StatusOK, status, "%s", raw)
	ts.NotContains(ts.listedIDs(raw), invitationID, "the status filter applies")
	status, raw = ts.requestAs(ts.childAdminToken, http.MethodGet,
		listPath(`contact.value sw "INVITATION-LISTED@" and status eq "PENDING"`))
	ts.Require().Equal(http.StatusOK, status, "%s", raw)
	ts.Equal([]string{invitationID}, ts.listedIDs(raw), "the contact search ignores case")
	status, raw = ts.requestAs(ts.childAdminToken, http.MethodGet, listPath(`contact.value eq "invitation-listed"`))
	ts.Require().Equal(http.StatusOK, status, "%s", raw)
	ts.Empty(ts.listedIDs(raw), "an exact contact match needs the whole value")
	status, raw = ts.requestAs(ts.childAdminToken, http.MethodGet, listPath(`contact.value sw "invitation_listed"`))
	ts.Require().Equal(http.StatusOK, status, "%s", raw)
	ts.Empty(ts.listedIDs(raw), "an underscore in the search is a character, not a wildcard")
	status, raw = ts.requestAs(ts.childAdminToken, http.MethodGet, listPath(`flowType eq "INVITATION"`))
	ts.Equal(http.StatusBadRequest, status, "the list has no flow type filter: %s", raw)

	status, raw = ts.requestAs(ts.siblingAdminToken, http.MethodGet, "/users/invitations")
	ts.Require().Equal(http.StatusOK, status, "%s", raw)
	ts.NotContains(ts.listedIDs(raw), invitationID, "another unit's admin does not list it")
	status, raw = ts.requestAs(ts.siblingAdminToken, http.MethodGet, listPath(`ouId eq "`+ts.childOUID+`"`))
	ts.Require().Equal(http.StatusOK, status, "%s", raw)
	ts.Empty(ts.listedIDs(raw), "a unit the admin cannot list users in has none")
	for _, call := range []struct{ method, path string }{
		{http.MethodGet, "/users/invitations/" + invitationID},
		{http.MethodPost, "/users/invitations/" + invitationID + "/resend"},
		{http.MethodPost, "/users/invitations/" + invitationID + "/revoke"},
	} {
		status, raw = ts.requestAs(ts.siblingAdminToken, call.method, call.path)
		ts.Equal(http.StatusNotFound, status, "%s %s by another unit's admin: %s", call.method, call.path, raw)
	}

	status, raw = ts.requestAs(ts.childAdminToken, http.MethodGet, "/users/invitations/"+invitationID)
	ts.Require().Equal(http.StatusOK, status, "%s", raw)
	ts.Equal("PENDING", ts.invitation(invitationID).Status, "nothing the other admin sent changed it")
}

// An invitation past its validity reads as expired and its link is refused. A resend restarts the validity with a new
// link, which opens; the expired link stays refused.
func (ts *InvitationTestSuite) TestExpired_RefusedUntilResent() {
	email := "invitation-expired@thunderid.test"
	ts.createUser(ts.parentOUID, "invitation-expired", email)
	invitationID := ts.invite(ts.childAdminToken, email, ts.ownedRoleID, branchExisting)
	ts.expire(invitationID)

	ts.Equal("EXPIRED", ts.invitation(invitationID).Status)
	status, raw := ts.requestAs(ts.childAdminToken, http.MethodGet, listPath(`status eq "EXPIRED"`))
	ts.Require().Equal(http.StatusOK, status, "%s", raw)
	ts.Contains(ts.listedIDs(raw), invitationID, "the status filter finds an expired invitation")
	status, _, errResp := ts.resumeLink(invitationID, ts.inviteTokens[invitationID])
	ts.Require().Equal(http.StatusBadRequest, status, "an expired link does not open")
	ts.Equal(errCodeInvitationNotUsable, errResp.Code)

	ts.backdateSend(invitationID)
	expiredToken := ts.inviteTokens[invitationID]
	ts.smtp.ClearEmails()
	status, raw = ts.requestAs(ts.childAdminToken, http.MethodPost, "/users/invitations/"+invitationID+"/resend")
	ts.Require().Equal(http.StatusOK, status, "an expired invitation can be resent: %s", raw)
	ts.Equal("PENDING", ts.invitation(invitationID).Status)
	status, _, errResp = ts.resumeLink(invitationID, expiredToken)
	ts.Require().Equal(http.StatusBadRequest, status, "the expired link stays refused")
	ts.Equal(errCodeInvitationNotUsable, errResp.Code)
	emails := ts.smtp.GetEmails()
	ts.Require().Len(emails, 1, "the resent invite is emailed")
	ts.inviteTokens[invitationID] = testutils.ExtractQueryParam(emails[0].ExtractRecoveryLink(), "inviteToken")
	step := ts.open(invitationID)
	ts.Nil(step.Error, "the new link opens: %+v", step)
}

// A new invitation to a contact whose earlier one expired replaces it: the earlier one stays expired, marked
// closed, and can no longer be resent.
func (ts *InvitationTestSuite) TestExpired_ReplacedByANewInvitation() {
	email := "invitation-replaced@thunderid.test"
	ts.createUser(ts.parentOUID, "invitation-replaced", email)
	first := ts.invite(ts.childAdminToken, email, ts.ownedRoleID, branchExisting)
	ts.expire(first)
	ts.smtp.ClearEmails()

	second := ts.invite(ts.childAdminToken, email, ts.ownedRoleID, branchExisting)

	ts.NotEqual(first, second)
	status, raw := ts.requestAs(ts.childAdminToken, http.MethodGet, "/users/invitations/"+first)
	ts.Require().Equal(http.StatusOK, status, "%s", raw)
	var replaced struct {
		Status   string `json:"status"`
		ClosedAt string `json:"closedAt"`
	}
	ts.Require().NoError(json.Unmarshal(raw, &replaced))
	ts.Equal("EXPIRED", replaced.Status)
	ts.NotEmpty(replaced.ClosedAt, "a replaced invitation is marked closed")
	ts.backdateSend(first)
	status, raw = ts.requestAs(ts.childAdminToken, http.MethodPost, "/users/invitations/"+first+"/resend")
	ts.Equal(http.StatusConflict, status, "a replaced invitation cannot be resent: %s", raw)
	ts.Contains(string(raw), `"code":"INV-1003"`)
	ts.Equal("PENDING", ts.invitation(second).Status)
}

// An invitation whose flow was deleted can no longer be resent, and its link no longer opens.
func (ts *InvitationTestSuite) TestDeletedFlow_NotResendable() {
	flowID, err := testutils.CreateFlow(testutils.Flow{
		Name: "User Invitation Deleted Flow", FlowType: "INVITATION", Handle: "invitation-deleted-flow",
		Nodes: ts.templateNodes(), OUID: ts.parentOUID,
	})
	ts.Require().NoError(err, "create the flow to delete")
	status, raw := ts.request(testutils.GetHTTPClient(), http.MethodPost,
		"/flows/"+flowID+"/sharing-policies", map[string]interface{}{
			"childUnits": map[string]interface{}{"mode": "selected", "units": []map[string]interface{}{{
				"ouId": ts.childOUID, "reach": "subtree",
			}}},
		})
	ts.Require().Equal(http.StatusCreated, status, "share the flow with the child's subtree: %s", raw)
	email := "invitation-deleted-flow@thunderid.test"
	ts.createUser(ts.parentOUID, "invitation-deleted-flow", email)
	status, step, errResp := ts.execute(ts.childAdminToken, map[string]interface{}{
		"flowId": flowID, "action": "action_submit_email", "inputs": map[string]string{"email": email},
	})
	ts.Require().Equal(http.StatusOK, status, "%+v", errResp)
	step = ts.continueAsAdmin(ts.childAdminToken, step, "action_roles_"+branchExisting,
		map[string]string{"roles": ts.ownedRoleID})
	ts.Require().Nil(step.Error, "%+v", step)
	emails := ts.smtp.GetEmails()
	ts.Require().Len(emails, 1, "one invite is emailed")
	link := emails[0].ExtractRecoveryLink()
	invitationID := testutils.ExtractQueryParam(link, "invitationId")
	ts.Require().NotEmpty(invitationID)
	ts.Require().NoError(testutils.DeleteFlow(flowID))

	ts.backdateSend(invitationID)
	status, raw = ts.requestAs(ts.childAdminToken, http.MethodPost, "/users/invitations/"+invitationID+"/resend")
	ts.Equal(http.StatusConflict, status, "%s", raw)
	ts.Contains(string(raw), `"code":"INV-1009"`)
	status, _, errResp = ts.resumeLink(invitationID, testutils.ExtractQueryParam(link, "inviteToken"))
	ts.Equal(http.StatusBadRequest, status, "the link no longer opens")
	ts.Equal(errCodeInvitationNotUsable, errResp.Code)
	ts.Equal("PENDING", ts.invitation(invitationID).Status, "the invitation itself is unchanged")
	ts.requestAs(ts.childAdminToken, http.MethodPost, "/users/invitations/"+invitationID+"/revoke")
}

// An invitation flow whose Handoff has no onResend sends nothing on a resend: the validity restarts, and the link,
// which can accept for an existing account, is not returned. The link sent before still opens.
func (ts *InvitationTestSuite) TestResend_WithoutOnResendReturnsNoLink() {
	nodes := ts.templateNodes()
	for _, node := range nodes {
		if executor, ok := node["executor"].(map[string]interface{}); ok && executor["name"] == "HandoffExecutor" {
			delete(node, "onResend")
		}
	}
	flowID, err := testutils.CreateFlow(testutils.Flow{
		Name: "User Invitation No Resend Flow", FlowType: "INVITATION", Handle: "invitation-no-resend-flow",
		Nodes: nodes, OUID: ts.parentOUID,
	})
	ts.Require().NoError(err, "create the flow without onResend")
	defer func() { ts.NoError(testutils.DeleteFlow(flowID)) }()
	status, raw := ts.request(testutils.GetHTTPClient(), http.MethodPost,
		"/flows/"+flowID+"/sharing-policies", map[string]interface{}{
			"childUnits": map[string]interface{}{"mode": "selected", "units": []map[string]interface{}{{
				"ouId": ts.childOUID, "reach": "subtree",
			}}},
		})
	ts.Require().Equal(http.StatusCreated, status, "share the flow with the child's subtree: %s", raw)
	email := "invitation-no-resend@thunderid.test"
	ts.createUser(ts.parentOUID, "invitation-no-resend", email)
	status, step, errResp := ts.execute(ts.childAdminToken, map[string]interface{}{
		"flowId": flowID, "action": "action_submit_email", "inputs": map[string]string{"email": email},
	})
	ts.Require().Equal(http.StatusOK, status, "%+v", errResp)
	step = ts.continueAsAdmin(ts.childAdminToken, step, "action_roles_"+branchExisting,
		map[string]string{"roles": ts.ownedRoleID})
	ts.Require().Nil(step.Error, "%+v", step)
	emails := ts.smtp.GetEmails()
	ts.Require().Len(emails, 1, "one invite is emailed")
	link := emails[0].ExtractRecoveryLink()
	invitationID := testutils.ExtractQueryParam(link, "invitationId")
	ts.Require().NotEmpty(invitationID)
	ts.smtp.ClearEmails()

	ts.backdateSend(invitationID)
	status, raw = ts.requestAs(ts.childAdminToken, http.MethodPost, "/users/invitations/"+invitationID+"/resend")
	ts.Require().Equal(http.StatusOK, status, "resend: %s", raw)
	var resent struct {
		Invitation invitationRecord `json:"invitation"`
		InviteLink string           `json:"inviteLink"`
	}
	ts.Require().NoError(json.Unmarshal(raw, &resent))
	ts.Equal(1, resent.Invitation.ResendCount)
	ts.Empty(resent.InviteLink, "an invitation flow's link is not returned")
	ts.Empty(ts.smtp.GetEmails(), "nothing is sent")
	status, _, errResp = ts.resumeLink(invitationID, testutils.ExtractQueryParam(link, "inviteToken"))
	ts.Equal(http.StatusOK, status, "the link sent before still opens: %+v", errResp)
	ts.requestAs(ts.childAdminToken, http.MethodPost, "/users/invitations/"+invitationID+"/revoke")
}

// The management routes need a token, and one that may read or create users.
func (ts *InvitationTestSuite) TestManagement_NeedsTheUsersPermissions() {
	email := "invitation-permissions@thunderid.test"
	ts.createUser(ts.parentOUID, "invitation-permissions", email)
	invitationID := ts.invite(ts.childAdminToken, email, ts.ownedRoleID, branchExisting)
	identifier := invitationRSIdentifier("groups")
	rsID, err := testutils.CreateOrgScopedResourceServer(ts.childOUID, "User Invitation groups RS", identifier, "group")
	ts.Require().NoError(err)
	ts.rsIDs = append(ts.rsIDs, rsID)
	groupAdminToken := ts.adminTokenOn(ts.childOUID, "groups", []string{"org:group"}, rsID, identifier).token
	viewerToken := ts.adminToken(ts.childOUID, "viewer", []string{"org:user:view"}).token

	for _, call := range []struct {
		method, path string
		viewer       int
	}{
		{http.MethodGet, "/users/invitations", http.StatusOK},
		{http.MethodGet, "/users/invitations/" + invitationID, http.StatusOK},
		{http.MethodPost, "/users/invitations/" + invitationID + "/resend", http.StatusForbidden},
		{http.MethodPost, "/users/invitations/" + invitationID + "/revoke", http.StatusForbidden},
	} {
		req, err := http.NewRequest(call.method, testutils.TestServerURL+call.path, nil)
		ts.Require().NoError(err)
		resp, err := testutils.GetRawHTTPClient().Do(req)
		ts.Require().NoError(err)
		_ = resp.Body.Close()
		ts.Equal(http.StatusUnauthorized, resp.StatusCode, "%s %s without a token", call.method, call.path)

		status, raw := ts.requestAs(groupAdminToken, call.method, call.path)
		ts.Equal(http.StatusForbidden, status, "%s %s without the users' permissions: %s", call.method, call.path,
			raw)

		status, raw = ts.requestAs(viewerToken, call.method, call.path)
		ts.Equal(call.viewer, status, "%s %s with the permission to view users only: %s", call.method, call.path, raw)
	}
	ts.Equal("PENDING", ts.invitation(invitationID).Status)
}

// A token that names no organization unit names none for the invitation to act for.
func (ts *InvitationTestSuite) TestTokenWithoutAnOU_Refused() {
	const clientID = "invitation_no_ou_sign_in"
	appID, err := testutils.CreateApplication(testutils.Application{
		Name: "Invitation No OU Sign-in", OUID: ts.childOUID, Type: "browser",
		InboundAuthConfig: []map[string]interface{}{{
			"type": "oauth2",
			"config": map[string]interface{}{
				"clientId": clientID, "redirectUris": []string{testutils.OUSignInRedirectURI},
				"grantTypes": []string{"authorization_code"}, "responseTypes": []string{"code"},
				"pkceRequired": true, "tokenEndpointAuthMethod": "none", "publicClient": true,
			},
		}},
	})
	ts.Require().NoError(err, "create a sign-in application whose tokens carry no ouId")
	defer func() {
		if err := testutils.DeleteApplication(appID); err != nil {
			ts.T().Logf("delete application %s: %v", appID, err)
		}
	}()
	token, err := testutils.ObtainAccessTokenWithPassword(clientID, testutils.OUSignInRedirectURI,
		"org org:user", "invitation-child-admin", invitationPassword, true, "",
		invitationRSIdentifier("child"))
	ts.Require().NoError(err, "sign the child admin in")

	status, _, errResp := ts.execute(token.AccessToken, map[string]interface{}{"flowId": ts.flowID})

	ts.Equal(http.StatusForbidden, status)
	ts.Require().NotNil(errResp)
	ts.Equal(errCodeInvitationOUMissing, errResp.Code)
}

// What the invitee submits with the accept action cannot choose the roles or the unit: both come from the admin's
// half, recorded in the flow.
func (ts *InvitationTestSuite) TestInviteeInputs_CannotChooseRolesOrUnit() {
	email := "invitation-tampered@thunderid.test"
	userID := ts.createUser(ts.parentOUID, "invitation-tampered", email)
	invitationID := ts.invite(ts.childAdminToken, email, ts.ownedRoleID, branchExisting)
	opened := ts.open(invitationID)
	ts.Require().Nil(opened.Error, "%+v", opened)

	step := ts.continueAsInvitee(opened.ExecutionID, opened.ChallengeToken, "action_accept_"+branchExisting,
		map[string]string{"roles": ts.closedRoleID, "ouId": ts.siblingOUID})

	ts.Nil(step.Error, "%+v", step)
	ts.Equal([]string{ts.childOUID}, ts.policyUnits(userID))
	ts.Contains(ts.assigneesInChild(ts.ownedRoleID), userID)
	ts.NotContains(ts.assigneesInChild(ts.closedRoleID), userID)
}

func (ts *InvitationTestSuite) TestAnonymousStart_Refused() {
	status, _, errResp := ts.execute("", map[string]interface{}{"flowId": ts.flowID})

	ts.Equal(http.StatusUnauthorized, status)
	ts.Require().NotNil(errResp)
	ts.Equal(errCodeInvitationAuthRequired, errResp.Code)
}

// The template requires the org permission, so an admin holding only the user permission is refused at the start.
func (ts *InvitationTestSuite) TestNarrowAdmin_RefusedByTheTemplatesValidator() {
	step := ts.start(ts.limitedAdminToken, "invitation-narrow@thunderid.test")

	ts.Require().NotNil(step.Error, "%+v", step)
	ts.Equal(errCodeInvitationInsufficientPerms, step.Error.Code)
	ts.Empty(ts.smtp.GetEmails(), "no invite is sent")
}

// An admin's half of the flow is theirs alone: another admin of the same unit cannot send its next step.
func (ts *InvitationTestSuite) TestAnotherAdmin_CannotContinueTheInvitersSteps() {
	email := "invitation-hijacked@thunderid.test"
	ts.createUser(ts.parentOUID, "invitation-hijacked", email)
	step := ts.start(ts.childAdminToken, email)
	ts.Require().Nil(step.Error, "%+v", step)

	step = ts.continueAsAdmin(ts.limitedAdminToken, step, "action_roles_"+branchExisting,
		map[string]string{"roles": ts.ownedRoleID})

	ts.Require().NotNil(step.Error, "%+v", step)
	ts.Equal(errCodeNotTheInviter, step.Error.Code)
	ts.Empty(ts.smtp.GetEmails(), "no invite is sent")
}

// The child's admin holds the org permission, but runs only a flow its unit owns or was shared.
func (ts *InvitationTestSuite) TestFlowNotSharedWithTheAdminsUnit_Refused() {
	status, _, errResp := ts.execute(ts.childAdminToken, map[string]interface{}{"flowId": ts.unsharedFlowID})

	ts.Equal(http.StatusForbidden, status)
	ts.Require().NotNil(errResp)
	ts.Equal(errCodeFlowNotShared, errResp.Code)
}

// The flow is shared with the child's subtree only, so the admin of the child's sibling cannot run it.
func (ts *InvitationTestSuite) TestAdminOfAUnitTheFlowIsNotSharedWith_Refused() {
	status, _, errResp := ts.execute(ts.siblingAdminToken, map[string]interface{}{"flowId": ts.flowID})

	ts.Equal(http.StatusForbidden, status)
	ts.Require().NotNil(errResp)
	ts.Equal(errCodeFlowNotShared, errResp.Code)
}

// A role shared with the child whose assignments it may not change is neither offered nor accepted.
func (ts *InvitationTestSuite) TestRoleNotAssignable_NotOffered() {
	email := "invitation-closed-role@thunderid.test"
	ts.createUser(ts.parentOUID, "invitation-closed-role", email)

	step := ts.start(ts.childAdminToken, email)
	var options []struct {
		ID string `json:"id"`
	}
	ts.Require().NoError(json.Unmarshal([]byte(step.Data.AdditionalData["roleOptions"]), &options), "%+v", step)
	ids := make([]string, 0, len(options))
	for _, o := range options {
		ids = append(ids, o.ID)
	}
	ts.Contains(ids, ts.ownedRoleID)
	ts.NotContains(ids, ts.closedRoleID)

	step = ts.continueAsAdmin(ts.childAdminToken, step, "action_roles_"+branchExisting,
		map[string]string{"roles": ts.closedRoleID})
	ts.Require().NotNil(step.Error, "%+v", step)
	ts.Equal(errCodeInvitedRoleNotAllowed, step.Error.Code)
	ts.Empty(ts.smtp.GetEmails(), "no invite is sent")
}

// An admin who may invite but not change role assignments in their unit is offered no role, and the invite
// is still sent.
func (ts *InvitationTestSuite) TestAdminWhoMayNotAssignRoles_InvitesWithoutARole() {
	nodes := ts.templateNodes()
	for _, node := range nodes {
		if node["id"] == "permission_validator" {
			node["properties"].(map[string]interface{})["requiredScopes"] = []string{"org:user"}
		}
	}
	flowID, err := testutils.CreateFlow(testutils.Flow{
		Name: "User Invitation User Admin Flow", FlowType: "INVITATION", Handle: "invitation-user-admin-flow",
		Nodes: nodes, OUID: ts.parentOUID,
	})
	ts.Require().NoError(err, "create the flow requiring only the user permission")
	ts.T().Cleanup(func() { ts.NoError(testutils.DeleteFlow(flowID)) })
	status, raw := ts.request(testutils.GetHTTPClient(), http.MethodPost,
		"/flows/"+flowID+"/sharing-policies", map[string]interface{}{
			"childUnits": map[string]interface{}{"mode": "selected", "units": []map[string]interface{}{{
				"ouId": ts.childOUID, "reach": "subtree",
			}}},
		})
	ts.Require().Equal(http.StatusCreated, status, "share the flow with the child's subtree: %s", raw)
	email := "invitation-no-roles@thunderid.test"
	ts.createUser(ts.parentOUID, "invitation-no-roles", email)

	status, step, errResp := ts.execute(ts.limitedAdminToken, map[string]interface{}{
		"flowId": flowID, "action": "action_submit_email", "inputs": map[string]string{"email": email},
	})

	ts.Require().Equal(http.StatusOK, status, "%+v", errResp)
	ts.Require().Nil(step.Error, "%+v", step)
	ts.Empty(step.Data.AdditionalData["roleOptions"], "no role is offered")
	emails := ts.smtp.GetEmails()
	ts.Require().Len(emails, 1, "one invite is emailed")
	ts.Contains(emails[0].To, email)
}

// The flow is bound to its user type, so a user of another type with the email is not invited.
func (ts *InvitationTestSuite) TestUserOfAnotherType_Refused() {
	email := "invitation-other-type@thunderid.test"
	id, err := testutils.CreateUser(testutils.User{
		Type: invitationOtherType, OUID: ts.parentOUID, Attributes: json.RawMessage(fmt.Sprintf(`{"email": %q}`, email)),
	})
	ts.Require().NoError(err, "create the user of the other type")
	ts.userIDs = append(ts.userIDs, id)

	step := ts.start(ts.childAdminToken, email)

	ts.Require().NotNil(step.Error, "%+v", step)
	ts.Equal(errCodeInvitedTypeNotAllowed, step.Error.Code)
	ts.Empty(ts.smtp.GetEmails(), "no invite is sent")
}

// A grandchild's admin cannot pull a user of the parent in: the share must go to a direct child.
func (ts *InvitationTestSuite) TestGrandchildAdmin_Refused() {
	email := "invitation-grandchild@thunderid.test"
	ts.createUser(ts.parentOUID, "invitation-grandchild", email)

	step := ts.start(ts.grandchildAdminToken, email)

	ts.Require().NotNil(step.Error, "%+v", step)
	ts.Equal(errCodeTargetNotDirectChild, step.Error.Code)
	ts.Empty(ts.smtp.GetEmails(), "no invite is sent")
}

// invitationAdmin is an admin of one unit: their token, the resource server their role grants on, the role
// and the admin user.
type invitationAdmin struct {
	token  string
	rsID   string
	roleID string
	userID string
}

// adminToken makes a user of ouID hold permissions there through a role on a resource server of its own,
// and returns them with their token, issued with ouID as its ouId, with that resource server.
func (ts *InvitationTestSuite) adminToken(ouID, name string, permissions []string) invitationAdmin {
	identifier := invitationRSIdentifier(name)
	rsID, err := testutils.CreateOrgScopedResourceServer(ouID, "User Invitation "+name+" RS", identifier, "user")
	ts.Require().NoError(err, "create resource server for %s", name)
	ts.rsIDs = append(ts.rsIDs, rsID)
	return ts.adminTokenOn(ouID, name, permissions, rsID, identifier)
}

// adminTokenOn makes a user of ouID hold permissions there through a role on the resource server rsID, identified
// by identifier, and returns them with their token, issued with ouID as its ouId, with that resource server.
func (ts *InvitationTestSuite) adminTokenOn(ouID, name string, permissions []string, rsID,
	identifier string) invitationAdmin {
	username := "invitation-" + name + "-admin"
	userID := ts.createUser(ouID, username, username+"@thunderid.test")
	roleID := createRole(&ts.Suite, &ts.roleIDs, ouID, rsID, "User Invitation "+name+" Admin", permissions,
		testutils.Assignment{ID: userID, Type: "user"})

	token, err := ts.signIn.ObtainAccessToken(ouID, strings.Join(permissions, " "), username, invitationPassword,
		identifier)
	ts.Require().NoError(err, "obtain token for %s", name)
	return invitationAdmin{token: token.AccessToken, rsID: rsID, roleID: roleID, userID: userID}
}

func (ts *InvitationTestSuite) createUser(ouID, username, email string) string {
	id, err := testutils.CreateUser(testutils.User{
		Type: invitationUserType,
		OUID: ouID,
		Attributes: json.RawMessage(fmt.Sprintf(`{"username": %q, "email": %q, "password": %q}`,
			username, email, invitationPassword)),
	})
	ts.Require().NoError(err, "create user %s", username)
	ts.userIDs = append(ts.userIDs, id)
	return id
}

// templateNodes reads the designer's invitation template, names the suite's user type, and points the
// email node at the mock sender, as an admin does in the designer.
func (ts *InvitationTestSuite) templateNodes() []map[string]interface{} {
	raw, err := os.ReadFile(invitationTemplates)
	ts.Require().NoError(err, "read the designer templates")
	var templates []struct {
		Type     string `json:"type"`
		FlowType string `json:"flowType"`
		Config   struct {
			Nodes []map[string]interface{} `json:"nodes"`
		} `json:"config"`
	}
	ts.Require().NoError(json.Unmarshal(raw, &templates))
	for _, t := range templates {
		if t.FlowType != "INVITATION" || t.Type != "DEFAULT" {
			continue
		}
		for _, node := range t.Config.Nodes {
			id, _ := node["id"].(string)
			switch {
			case id == "resolve_user_type":
				node["properties"].(map[string]interface{})["allowedUserTypes"] = []string{invitationUserType}
			case strings.HasPrefix(id, "send_invite_email_"):
				node["properties"].(map[string]interface{})["senderId"] = ts.senderID
			}
		}
		return t.Config.Nodes
	}
	ts.FailNow("the designer has no INVITATION template")
	return nil
}

// start begins the flow as the admin with the invitee's email and returns the step that follows it.
func (ts *InvitationTestSuite) start(token, email string) *common.FlowStep {
	status, step, errResp := ts.execute(token, map[string]interface{}{
		"flowId": ts.flowID, "action": "action_submit_email", "inputs": map[string]string{"email": email},
	})
	ts.Require().Equal(http.StatusOK, status, "%+v", errResp)
	return step
}

// invite runs the admin's half down the branch the email leads to: it picks the role and returns the invitation
// the emailed link names.
func (ts *InvitationTestSuite) invite(token, email, roleID, branch string) string {
	step := ts.start(token, email)
	ts.Require().Nil(step.Error, "%+v", step)
	if branch == branchNew {
		// No account has the email, so the admin confirms inviting a new user.
		step = ts.continueAsAdmin(token, step, "action_invite_new", nil)
		ts.Require().Nil(step.Error, "%+v", step)
	}
	// An admin who may assign no role in the unit is not asked for one.
	if roleID != "" {
		step = ts.continueAsAdmin(token, step, "action_roles_"+branch, map[string]string{"roles": roleID})
		ts.Require().Nil(step.Error, "%+v", step)
	}
	ts.Empty(step.Data.AdditionalData["inviteLink"], "the admin gets no link to accept with when the email is sent")

	emails := ts.smtp.GetEmails()
	ts.Require().Len(emails, 1, "one invite is emailed")
	ts.Contains(emails[0].To, email)
	ts.Contains(emails[0].Body, "invited you to join their organization", "the invitation invite, not the sign-up one")
	link := emails[0].ExtractRecoveryLink()
	ts.Require().NotEmpty(link, "the invite email carries a link")
	ts.Empty(testutils.ExtractQueryParam(link, "executionId"), "the link names the invitation, not an execution")
	invitationID := testutils.ExtractQueryParam(link, "invitationId")
	ts.Require().NotEmpty(invitationID, "the link names the invitation")
	ts.inviteTokens[invitationID] = testutils.ExtractQueryParam(link, "inviteToken")
	return invitationID
}

// open opens the invite link as the invitee, with no bearer token, as the Gate does: the resume endpoint starts
// the invitee's execution, and the first flow request continues it with the link's token.
func (ts *InvitationTestSuite) open(invitationID string) *common.FlowStep {
	token := ts.inviteTokens[invitationID]
	status, run, errResp := ts.resumeLink(invitationID, token)
	ts.Require().Equal(http.StatusOK, status, "%+v", errResp)
	status, step, errResp := ts.execute("", map[string]interface{}{
		"executionId": run.ExecutionID, "challengeToken": run.ChallengeToken,
		"inputs": map[string]string{"inviteToken": token}, "verbose": true,
	})
	ts.Require().Equal(http.StatusOK, status, "%+v", errResp)
	ts.Equal(run.ExecutionID, step.ExecutionID)
	return step
}

// resumedRun is the invitee's execution the resume endpoint started, and the challenge token of its first request.
type resumedRun struct {
	ExecutionID    string `json:"executionId"`
	ChallengeToken string `json:"challengeToken"`
}

// resumeLink posts an invite link's token to the resume endpoint, with no bearer token, and returns the status and
// the execution it started, or the error.
func (ts *InvitationTestSuite) resumeLink(invitationID, token string) (int, resumedRun, *common.ErrorResponse) {
	raw, err := json.Marshal(map[string]string{"token": token})
	ts.Require().NoError(err)
	req, err := http.NewRequest(http.MethodPost, testutils.TestServerURL+"/flow/handoffs/"+invitationID+"/resume",
		bytes.NewReader(raw))
	ts.Require().NoError(err)
	req.Header.Set("Content-Type", "application/json")
	resp, err := testutils.GetRawHTTPClient().Do(req)
	ts.Require().NoError(err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	ts.Require().NoError(err)
	if resp.StatusCode != http.StatusOK {
		var errResp common.ErrorResponse
		ts.Require().NoError(json.Unmarshal(body, &errResp), string(body))
		return resp.StatusCode, resumedRun{}, &errResp
	}
	var run resumedRun
	ts.Require().NoError(json.Unmarshal(body, &run), string(body))
	ts.Require().NotEmpty(run.ChallengeToken, "the first request of the run needs a challenge token")
	return resp.StatusCode, run, nil
}

// accept opens the invite link as the invitee and answers the prompt with action.
func (ts *InvitationTestSuite) accept(invitationID, action string) *common.FlowStep {
	step := ts.open(invitationID)
	ts.Require().Nil(step.Error, "%+v", step)
	return ts.continueAsInvitee(step.ExecutionID, step.ChallengeToken, action, nil)
}

// expire moves an invitation's validity to its creation time, so it reads as expired.
func (ts *InvitationTestSuite) expire(invitationID string) {
	_, err := testutils.QueryRuntimeDB(fmt.Sprintf(
		`UPDATE "FLOW_HANDOFF" SET EXPIRES_AT = CREATED_AT WHERE ID = '%s';`, invitationID))
	ts.Require().NoError(err)
}

// backdateSend moves an invitation's last send two minutes back, past the resend cooldown.
func (ts *InvitationTestSuite) backdateSend(invitationID string) {
	common.BackdateInvitationSend(ts.Require(), invitationID)
}

// invitationRecord is an invitation as the API returns it.
type invitationRecord struct {
	ID          string            `json:"id"`
	Status      string            `json:"status"`
	ResendCount int               `json:"resendCount"`
	Properties  map[string]string `json:"properties"`
}

// acceptedUserID returns the account that accepted the invitation.
func (r invitationRecord) acceptedUserID() string {
	return r.Properties["acceptedUserId"]
}

// listPath returns the invitation list path with a filter.
func listPath(expression string) string {
	return "/users/invitations?filter=" + url.QueryEscape(expression)
}

// invitation reads an invitation as the deployment's administrator.
func (ts *InvitationTestSuite) invitation(invitationID string) invitationRecord {
	status, raw := ts.request(testutils.GetHTTPClient(), http.MethodGet, "/users/invitations/"+invitationID, nil)
	ts.Require().Equal(http.StatusOK, status, "read the invitation: %s", raw)
	var inv invitationRecord
	ts.Require().NoError(json.Unmarshal(raw, &inv))
	return inv
}

// listedIDs returns the IDs of the invitations an invitation list response holds.
func (ts *InvitationTestSuite) listedIDs(raw []byte) []string {
	var list struct {
		Invitations []invitationRecord `json:"invitations"`
	}
	ts.Require().NoError(json.Unmarshal(raw, &list), string(raw))
	ids := make([]string, 0, len(list.Invitations))
	for _, inv := range list.Invitations {
		ids = append(ids, inv.ID)
	}
	return ids
}

// requestAs sends a management request with the token as a bearer token.
func (ts *InvitationTestSuite) requestAs(token, method, path string) (int, []byte) {
	req, err := http.NewRequest(method, testutils.TestServerURL+path, nil)
	ts.Require().NoError(err)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := testutils.GetRawHTTPClient().Do(req)
	ts.Require().NoError(err)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	ts.Require().NoError(err)
	return resp.StatusCode, raw
}

func (ts *InvitationTestSuite) continueAsAdmin(token string, step *common.FlowStep, action string,
	inputs map[string]string) *common.FlowStep {
	return ts.continueAs(token, step.ExecutionID, step.ChallengeToken, action, inputs)
}

func (ts *InvitationTestSuite) continueAsInvitee(executionID, challengeToken, action string,
	inputs map[string]string) *common.FlowStep {
	return ts.continueAs("", executionID, challengeToken, action, inputs)
}

func (ts *InvitationTestSuite) continueAs(token, executionID, challengeToken, action string,
	inputs map[string]string) *common.FlowStep {
	body := map[string]interface{}{"executionId": executionID, "challengeToken": challengeToken}
	if action != "" {
		body["action"] = action
	}
	if inputs != nil {
		body["inputs"] = inputs
	}
	status, step, errResp := ts.execute(token, body)
	ts.Require().Equal(http.StatusOK, status, "%+v", errResp)
	return step
}

// execute sends a flow request, with the token as a bearer token when one is given.
func (ts *InvitationTestSuite) execute(token string, body map[string]interface{}) (
	int, *common.FlowStep, *common.ErrorResponse) {
	raw, err := json.Marshal(body)
	ts.Require().NoError(err)
	req, err := http.NewRequest(http.MethodPost, testutils.TestServerURL+"/flow/execute", bytes.NewReader(raw))
	ts.Require().NoError(err)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := testutils.GetRawHTTPClient().Do(req)
	ts.Require().NoError(err)
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	ts.Require().NoError(err)

	if resp.StatusCode != http.StatusOK {
		var errResp common.ErrorResponse
		ts.Require().NoError(json.Unmarshal(respBody, &errResp), string(respBody))
		return resp.StatusCode, nil, &errResp
	}
	var step common.FlowStep
	ts.Require().NoError(json.Unmarshal(respBody, &step), string(respBody))
	return resp.StatusCode, &step, nil
}

// policyUnits lists the units the user's sharing policies name.
func (ts *InvitationTestSuite) policyUnits(userID string) []string {
	status, raw := ts.request(testutils.GetHTTPClient(), http.MethodGet, "/users/"+userID+"/sharing-policies", nil)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	var list struct {
		Policies []struct {
			ChildUnits struct {
				Units []struct {
					OUID string `json:"ouId"`
				} `json:"units"`
			} `json:"childUnits"`
		} `json:"policies"`
	}
	ts.Require().NoError(json.Unmarshal(raw, &list), string(raw))
	var units []string
	for _, p := range list.Policies {
		for _, u := range p.ChildUnits.Units {
			units = append(units, u.OUID)
		}
	}
	return units
}

// assigneesInChild lists who holds the role through an assignment made in the child.
func (ts *InvitationTestSuite) assigneesInChild(roleID string) []string {
	path := "/roles/" + roleID + "/assignments?filter=" + url.QueryEscape(`ouId eq "`+ts.childOUID+`"`)
	status, raw := ts.request(testutils.GetHTTPClient(), http.MethodGet, path, nil)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	var list struct {
		Assignments []struct {
			ID string `json:"id"`
		} `json:"assignments"`
	}
	ts.Require().NoError(json.Unmarshal(raw, &list), string(raw))
	var ids []string
	for _, a := range list.Assignments {
		ids = append(ids, a.ID)
	}
	return ids
}

func (ts *InvitationTestSuite) findUser(username string) *testutils.User {
	path := "/users?filter=" + url.QueryEscape(`username eq "`+username+`"`)
	status, raw := ts.request(testutils.GetHTTPClient(), http.MethodGet, path, nil)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	var list struct {
		Users []testutils.User `json:"users"`
	}
	ts.Require().NoError(json.Unmarshal(raw, &list), string(raw))
	idx := slices.IndexFunc(list.Users, func(u testutils.User) bool { return u.Type == invitationUserType })
	if idx < 0 {
		return nil
	}
	return &list.Users[idx]
}

func (ts *InvitationTestSuite) request(client *http.Client, method, path string, body interface{}) (
	int, []byte) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		ts.Require().NoError(err)
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, testutils.TestServerURL+path, reader)
	ts.Require().NoError(err)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	ts.Require().NoError(err)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	ts.Require().NoError(err)
	return resp.StatusCode, raw
}

// invitationRSIdentifier is the identifier of the resource server the admin named name holds permissions on.
func invitationRSIdentifier(name string) string {
	return "https://invitation-test.example.com/" + name
}
