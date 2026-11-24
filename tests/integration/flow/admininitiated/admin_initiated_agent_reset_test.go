// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package admininitiated

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	adminAgentResetFlowHandle = "default-admin-agent-credential-reset-flow"
	// adminAgentResetCodeNoOwnerAddress is the agent service's refusal of an agent whose owner has no email address.
	adminAgentResetCodeNoOwnerAddress = "AGT-1073"
	// adminAgentResetCodeAgentNotFound is the agent service's refusal of an ID that is not an agent's.
	adminAgentResetCodeAgentNotFound = "AGT-1004"
	// adminAgentResetCodeOwnerHeld is the agent service's refusal of an agent whose owner is suspended or expired.
	adminAgentResetCodeOwnerHeld = "AGT-1074"
	// adminAgentResetCodeOwnerUnverified is the agent service's refusal of an agent whose external owner has not
	// verified their email address.
	adminAgentResetCodeOwnerUnverified = "AGT-1075"
	// adminAgentOwnerFlowHandle is the shipped flow an agent's external owner verifies their address through.
	adminAgentOwnerFlowHandle = "default-admin-agent-owner-verification-flow"
	// adminAgentOwnerConfirmAction is the action that confirms the verification link.
	adminAgentOwnerConfirmAction = "action_confirm"
	// adminAgentResetCodeOutsideUnit refuses an agent outside the administrator's organization unit.
	adminAgentResetCodeOutsideUnit = "SSE-4030"
	// adminAgentLockThreshold is the agent lock threshold the server ships with.
	adminAgentLockThreshold = 5
)

// resetAgent is an agent a test created, with what it signs in with.
type resetAgent struct {
	id       string
	name     string
	password string
	pin      string
	email    string
}

// An administrator resets an agent's password through the shipped agent flow. The link goes to the owner's email
// address, never to the agent's own, and the email names the agent and its ID. The agent's password stops working
// once it is sent, and the owner sets the new one from the link without signing in.
func (ts *AdminInitiatedResetTestSuite) TestTheOwnerResetsTheAgentsPasswordFromTheEmailedLink() {
	owner := ts.newUser("agent-owner", true)
	agent := ts.newAgent("owned", testutils.LocalAgentOwner(owner.id))

	started := ts.start(ts.adminToken(), ts.agentFlowHandle(), map[string]string{"subject": agent.id,
		"credential": "password"})

	ts.Require().NotNil(started.Step, "the start must be answered in the flow: %s", started.Body)
	ts.Require().Equal("INCOMPLETE", started.Step.FlowStatus, "the flow must wait once the link is sent: %s",
		started.Body)
	ts.Equal("true", started.Step.Data.AdditionalData["emailSent"], "the administrator must be told it was sent")
	link, body := ts.awaitEmailAt(owner.email)
	ts.Contains(body, agent.name, "the email must name the agent")
	ts.Contains(body, agent.id, "the email must give the agent's ID")
	ts.NotContains(string(started.Body), testutils.ExtractQueryParam(link, "inviteToken"),
		"the administrator must not get the link token")
	ts.NotContains(string(started.Body), owner.email, "the administrator must not get the owner's address")
	ts.False(ts.agentAuthenticates(agent, "password", agent.password),
		"the agent's old password must stop working once the link is sent")
	ts.True(ts.agentAuthenticates(agent, "pin", agent.pin), "the reset must leave the agent's PIN working")

	prompt := ts.openLink(link)
	ts.Require().Len(prompt.Data.Inputs, 1, "the owner must be asked for one credential")
	ts.Equal("password", prompt.Data.Inputs[0].Identifier, "the owner must be asked for the password")
	done := ts.submit(prompt, adminResetSubmitAction, map[string]string{"password": "Agent-New-Pass-1!"})

	ts.Require().NotNil(done.Step, "the new password must be answered in the flow: %s", done.Body)
	ts.Equal("COMPLETE", done.Step.FlowStatus, "setting the new password must complete the reset: %s", done.Body)
	ts.True(ts.agentAuthenticates(agent, "password", "Agent-New-Pass-1!"), "the new password must work")
	ts.False(ts.agentAuthenticates(agent, "password", agent.password), "the old password must stay blocked")
	ts.True(ts.authenticates(owner.username, "password", owner.password),
		"the owner's own password must be untouched")
}

// An owner managed in another identity system and identified by email receives the link at that address once they
// verified it.
func (ts *AdminInitiatedResetTestSuite) TestAnExternalOwnerIdentifiedByEmailReceivesTheLink() {
	address := "external_owner_" + ts.suffix + "@example.com"
	agent := ts.newAgent("external", testutils.ExternalAgentOwner(address, "email"))
	ts.verifyOwner(agent, address)

	started := ts.start(ts.adminToken(), ts.agentFlowHandle(), map[string]string{"subject": agent.id,
		"credential": "pin"})

	ts.Require().NotNil(started.Step, "the start must be answered in the flow: %s", started.Body)
	ts.Require().Equal("INCOMPLETE", started.Step.FlowStatus, "the flow must wait once the link is sent: %s",
		started.Body)
	link := ts.awaitLinkAt(address)
	ts.False(ts.agentAuthenticates(agent, "pin", agent.pin), "the chosen credential must be blocked")
	ts.True(ts.agentAuthenticates(agent, "password", agent.password), "the other credential must still work")

	done := ts.submit(ts.openLink(link), adminResetSubmitAction, map[string]string{"pin": "246801"})

	ts.Require().NotNil(done.Step, "the new PIN must be answered in the flow: %s", done.Body)
	ts.Equal("COMPLETE", done.Step.FlowStatus, "setting the new PIN must complete the reset: %s", done.Body)
	ts.True(ts.agentAuthenticates(agent, "pin", "246801"), "the new PIN must work")
}

// An external owner who has not verified their email address is sent no link, and the agent's credential keeps
// working.
func (ts *AdminInitiatedResetTestSuite) TestAnUnverifiedExternalOwnerIsRefusedBeforeDelivery() {
	agent := ts.newAgent("external-unverified",
		testutils.ExternalAgentOwner("unverified_owner_"+ts.suffix+"@example.com", "email"))

	refused := ts.start(ts.adminToken(), ts.agentFlowHandle(), map[string]string{"subject": agent.id,
		"credential": "password"})

	ts.requireRefused(refused, adminAgentResetCodeOwnerUnverified, "an external owner who is not verified")
	ts.requireNoEmail("nothing may be sent to an unverified address")
	ts.True(ts.agentAuthenticates(agent, "password", agent.password), "the password must keep working")
}

// Changing an external owner removes their verification, so a link sent before stays void when the same owner is
// named again and has not verified again.
func (ts *AdminInitiatedResetTestSuite) TestALinkIsVoidedWhenTheExternalOwnerIsNoLongerVerified() {
	address := "external_owner_restored_" + ts.suffix + "@example.com"
	external := testutils.ExternalAgentOwner(address, "email")
	agent := ts.newAgent("external-restored", external)
	ts.verifyOwner(agent, address)
	ts.start(ts.adminToken(), ts.agentFlowHandle(), map[string]string{"subject": agent.id, "credential": "password"})
	link := ts.awaitLinkAt(address)

	ts.setAgentOwner(agent, testutils.LocalAgentOwner(ts.newUser("agent-owner-between", true).id))
	ts.setAgentOwner(agent, external)

	ts.requireRefused(ts.openLinkRaw(link), adminResetCodeVoided, "a link whose owner is no longer verified")
}

// An agent whose owner has no usable email address is refused before anything is sent, even when the agent has
// an email address of its own, and its credential keeps working.
func (ts *AdminInitiatedResetTestSuite) TestAnAgentWhoseOwnerHasNoAddressIsRefusedBeforeDelivery() {
	ownerWithoutEmail := ts.newUser("agent-owner-no-email", false)
	ownerAgent := ts.newAgent("owner-agent", testutils.LocalAgentOwner(ownerWithoutEmail.id))
	for name, owner := range map[string]*testutils.AgentOwner{
		"a local owner without an email":          testutils.LocalAgentOwner(ownerWithoutEmail.id),
		"an owner that is an agent with an email": testutils.LocalAgentOwner(ownerAgent.id),
		"an external owner identified by mobile":  testutils.ExternalAgentOwner("+94771234567", "mobile"),
		"an external owner identified by an ID":   testutils.ExternalAgentOwner("ext-"+ts.suffix, "uuid"),
	} {
		ts.Run(name, func() {
			ts.smtp.ClearEmails()
			agent := ts.newAgent("no-address-"+strings.ReplaceAll(name, " ", "-"), owner)

			refused := ts.start(ts.adminToken(), ts.agentFlowHandle(), map[string]string{"subject": agent.id,
				"credential": "password"})

			ts.requireRefused(refused, adminAgentResetCodeNoOwnerAddress, "a reset the owner cannot receive")
			ts.requireNoEmail("nothing may be sent, to the agent's own address or anywhere else")
			ts.True(ts.agentAuthenticates(agent, "password", agent.password), "the password must keep working")
		})
	}
}

// An address in the start is not used: the link goes to the owner only.
func (ts *AdminInitiatedResetTestSuite) TestAnAddressInAnAgentResetStartIsNotUsed() {
	owner := ts.newUser("agent-owner-start-address", true)
	agent := ts.newAgent("start-address", testutils.LocalAgentOwner(owner.id))
	elsewhere := "elsewhere_" + ts.suffix + "@example.com"

	started := ts.start(ts.adminToken(), ts.agentFlowHandle(), map[string]string{"subject": agent.id,
		"credential": "password", "email": elsewhere})

	ts.Require().NotNil(started.Step, "the start must be answered in the flow: %s", started.Body)
	ts.Require().Equal("INCOMPLETE", started.Step.FlowStatus, "the flow must wait once the link is sent: %s",
		started.Body)
	ts.awaitLinkAt(owner.email)
	ts.requireNoEmail("the link must go to the owner only")
}

// A suspended agent, a personal agent, whose credentials only its owner sets, and a credential the agent's type
// does not declare are refused before anything is sent, and the agent's password keeps working.
func (ts *AdminInitiatedResetTestSuite) TestAnAgentResetTheServiceRefusesSendsNothing() {
	owner := ts.newUser("agent-owner-refused", true)
	for name, test := range map[string]struct {
		credential string
		suspend    bool
		personal   bool
		code       string
	}{
		"a suspended agent":        {credential: "password", suspend: true, code: adminResetCodeSuspended},
		"a personal agent":         {credential: "password", personal: true, code: "AGT-1069"},
		"an undeclared credential": {credential: "apiKey", code: "AGT-1016"},
	} {
		ts.Run(name, func() {
			ts.smtp.ClearEmails()
			var agent resetAgent
			if test.personal {
				agent = ts.newPersonalAgent(owner)
			} else {
				agent = ts.newAgent(fmt.Sprintf("refused-%t", test.suspend), testutils.LocalAgentOwner(owner.id))
			}
			if test.suspend {
				ts.suspendAgent(agent)
			}

			refused := ts.start(ts.adminToken(), ts.agentFlowHandle(), map[string]string{"subject": agent.id,
				"credential": test.credential})

			ts.requireRefused(refused, test.code, "a reset the agent service refuses")
			ts.requireNoEmail("nothing may be sent")
			if !test.suspend && !test.personal {
				ts.True(ts.agentAuthenticates(agent, "password", agent.password), "the password must keep working")
			}
		})
	}
}

// Each shipped flow resets only the kind of entity it was made for: the user flow refuses an agent's ID and the
// agent flow refuses a user's ID, before anything is sent, so neither emails the other kind's template.
func (ts *AdminInitiatedResetTestSuite) TestEachFlowRefusesTheOtherKindOfSubject() {
	owner := ts.newUser("agent-owner-mismatch", true)
	agent := ts.newAgent("mismatch", testutils.LocalAgentOwner(owner.id))

	refused := ts.start(ts.adminToken(), ts.flowHandle, map[string]string{"subject": agent.id,
		"credential": "password"})

	ts.requireRefused(refused, adminResetCodeUserNotFound, "the user flow given an agent's ID")
	ts.requireNoEmail("the user flow must send nothing for an agent")
	ts.True(ts.agentAuthenticates(agent, "password", agent.password), "the agent must keep its password")

	refused = ts.start(ts.adminToken(), ts.agentFlowHandle(), map[string]string{"subject": owner.id,
		"credential": "password"})

	ts.requireRefused(refused, adminAgentResetCodeAgentNotFound, "the agent flow given a user's ID")
	ts.requireNoEmail("the agent flow must send nothing for a user")
	ts.True(ts.authenticates(owner.username, "password", owner.password), "the user must keep the password")
}

// An agent whose local owner is suspended is refused before anything is sent, since the link would let the owner
// set the agent's credential without signing in, and its credential keeps working. An owner locked by failed
// sign-ins is not held: the link is sent and the owner completes the reset.
func (ts *AdminInitiatedResetTestSuite) TestAnAgentResetChecksTheOwnersHold() {
	ts.Run("a suspended owner", func() {
		owner := ts.newUser("agent-owner-suspended", true)
		agent := ts.newAgent("owner-suspended", testutils.LocalAgentOwner(owner.id))
		ts.suspend(owner)
		ts.smtp.ClearEmails()

		refused := ts.start(ts.adminToken(), ts.agentFlowHandle(), map[string]string{"subject": agent.id,
			"credential": "password"})

		ts.requireRefused(refused, adminAgentResetCodeOwnerHeld, "an agent whose owner is suspended")
		ts.requireNoEmail("nothing may be sent to a suspended owner")
		ts.True(ts.agentAuthenticates(agent, "password", agent.password), "the password must keep working")
	})
	ts.Run("a locked owner", func() {
		owner := ts.newUser("agent-owner-locked-user", true)
		agent := ts.newAgent("owner-locked", testutils.LocalAgentOwner(owner.id))
		for i := 0; i < adminResetLockThreshold; i++ {
			ts.False(ts.authenticates(owner.username, "password", "Wrong-Password-1!"))
		}
		ts.Require().Equal("LOCKED", ts.status(owner).Value, "precondition: failed sign-ins lock the owner")

		ts.start(ts.adminToken(), ts.agentFlowHandle(), map[string]string{"subject": agent.id,
			"credential": "password"})
		link := ts.awaitLinkAt(owner.email)
		done := ts.submit(ts.openLink(link), adminResetSubmitAction, map[string]string{"password": "Owner-Locked-1!"})

		ts.Require().NotNil(done.Step, "the reset must be answered in the flow: %s", done.Body)
		ts.Equal("COMPLETE", done.Step.FlowStatus, "a locked owner must complete the reset: %s", done.Body)
		ts.True(ts.agentAuthenticates(agent, "password", "Owner-Locked-1!"), "the new password must work")
	})
}

// A link is voided by a change after it was opened: its owner suspended, the agent given another owner, or the
// agent's credential set again. Only the owner it was sent to, while they still own the agent and are not held, can
// set the agent's credential from it, and a later change stands.
func (ts *AdminInitiatedResetTestSuite) TestAnAgentResetLinkIsVoidedByALaterChange() {
	for name, test := range map[string]struct {
		slug   string
		change func(agent resetAgent, owner, other resetUser)
		stands string
	}{
		"the owner suspended": {slug: "suspended", change: func(_ resetAgent, owner, _ resetUser) {
			ts.suspend(owner)
		}},
		"another owner": {slug: "owner", change: func(agent resetAgent, _, other resetUser) {
			ts.setAgentOwner(agent, testutils.LocalAgentOwner(other.id))
		}},
		"a credential change": {slug: "credential", change: func(agent resetAgent, _, _ resetUser) {
			ts.setAgentCredentials(agent, map[string]string{"password": "Set-By-Admin-1!"})
		}, stands: "Set-By-Admin-1!"},
	} {
		ts.Run(name, func() {
			owner := ts.newUser("agent-owner-voided-"+test.slug, true)
			// Created before the agent, so it is deleted after the agent it comes to own.
			other := ts.newUser("agent-owner-after-"+test.slug, true)
			agent := ts.newAgent("voided-"+test.slug, testutils.LocalAgentOwner(owner.id))
			ts.start(ts.adminToken(), ts.agentFlowHandle(), map[string]string{"subject": agent.id,
				"credential": "password"})
			prompt := ts.openLink(ts.awaitLinkAt(owner.email))

			test.change(agent, owner, other)

			refused := ts.submit(prompt, adminResetSubmitAction, map[string]string{"password": "Agent-New-Pass-1!"})
			ts.requireRefused(refused, adminResetCodeVoided, "a link a later change voided")
			ts.False(ts.agentAuthenticates(agent, "password", "Agent-New-Pass-1!"), "no new password may be set")
			if test.stands != "" {
				ts.True(ts.agentAuthenticates(agent, "password", test.stands), "the later change must stand")
			}
		})
	}
}

// A start whose email the mail server rejected can be continued. When the owner's address was corrected in between,
// the link that is then sent goes to the address the start checked, so it is voided and the agent keeps its credential.
func (ts *AdminInitiatedResetTestSuite) TestAContinuedAgentResetIsVoidedWhenTheOwnersAddressChanged() {
	server := testutils.NewRejectingMockSMTPServer(0)
	ts.Require().NoError(server.Start())
	ts.T().Cleanup(func() { _ = server.Stop() })
	sender, err := testutils.CreateSMTPEmailProvider("Agent Reset retried "+ts.suffix, "127.0.0.1", server.GetPort(),
		"noreply@thunderid.test")
	ts.Require().NoError(err, "create the sender whose mail server rejects the first email")
	ts.T().Cleanup(func() { _ = testutils.DeleteNotificationSender(sender) })
	handle := ts.copyAgentFlowSending("admin-agent-reset-retried-"+ts.suffix, "", sender)
	owner := ts.newUser("agent-owner-corrected", true)
	agent := ts.newAgent("continued", testutils.LocalAgentOwner(owner.id))
	started := ts.start(ts.adminToken(), handle, map[string]string{"subject": agent.id, "credential": "password"})
	ts.requireRefused(started, adminResetCodeNotSent, "precondition: the first email is rejected")

	server.Accept()
	owner.email = "corrected_" + owner.email
	ts.setEmail(owner)
	continued := ts.continueAs(ts.adminToken(), map[string]interface{}{
		"executionId": started.Step.ExecutionID, "verbose": true,
	})

	ts.requireRefused(continued, adminResetCodeNotDelivered, "a link the owner's current address did not get")
	ts.True(ts.agentAuthenticates(agent, "password", agent.password), "the password must keep working")
	sent := server.GetLastEmail()
	ts.Require().NotNil(sent, "precondition: the continued start sent a link")
	ts.requireRefused(ts.openLinkRaw(sent.ExtractRecoveryLink()), adminResetCodeNotDelivered, "the voided link")
	ts.True(ts.agentAuthenticates(agent, "password", agent.password), "the password must keep working")
}

// An owner given by ID alone is a user of this deployment, so the link goes to their primary email.
func (ts *AdminInitiatedResetTestSuite) TestAnOwnerGivenByIDAloneReceivesTheLinkAsALocalOwner() {
	owner := ts.newUser("agent-owner-id-only", true)
	agent := ts.newAgent("id-only", &testutils.AgentOwner{ID: owner.id})

	ts.start(ts.adminToken(), ts.agentFlowHandle(), map[string]string{"subject": agent.id, "credential": "password"})

	ts.awaitLinkAt(owner.email)
}

// Starting an agent's reset revokes the tokens issued to the agent, as removing its credential does.
func (ts *AdminInitiatedResetTestSuite) TestStartingAnAgentResetRevokesTheAgentsTokens() {
	owner := ts.newUser("agent-owner-tokens", true)
	agent, clientID, clientSecret := ts.newClientAgent(owner)
	token, err := testutils.RequestClientCredentialsToken(clientID, clientSecret, "", "")
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusOK, token.StatusCode, "precondition: the agent gets a token: %s", token.Body)
	ts.Require().NotNil(token.Token, "precondition: the agent gets a token: %s", token.Body)
	accessToken := token.Token.AccessToken
	ts.Require().True(ts.tokenActive(accessToken), "precondition: the agent's token is active before the reset")

	ts.start(ts.adminToken(), ts.agentFlowHandle(), map[string]string{"subject": agent.id, "credential": "password"})
	ts.awaitLinkAt(owner.email)

	ts.Eventually(func() bool { return !ts.tokenActive(accessToken) }, 10*time.Second, 250*time.Millisecond,
		"the agent's token must be revoked once the reset starts")
}

// A locked agent's owner completes the reset, and setting the new value releases the agent's lock, as it does a
// user's.
func (ts *AdminInitiatedResetTestSuite) TestALockedAgentIsUnlockedWhenTheResetCompletes() {
	owner := ts.newUser("agent-owner-locked", true)
	agent := ts.newAgent("locked", testutils.LocalAgentOwner(owner.id))
	for i := 0; i < adminAgentLockThreshold; i++ {
		ts.False(ts.agentAuthenticates(agent, "password", "Wrong-Agent-Pass-1!"))
	}
	ts.Require().Equal("LOCKED", ts.agentStatus(agent).Value, "precondition: failed sign-ins lock the agent")

	ts.start(ts.adminToken(), ts.agentFlowHandle(), map[string]string{"subject": agent.id, "credential": "password"})
	link := ts.awaitLinkAt(owner.email)
	ts.Equal("LOCKED", ts.agentStatus(agent).Value, "sending the link must not release the lock")
	done := ts.submit(ts.openLink(link), adminResetSubmitAction, map[string]string{"password": "Agent-Unlocked-1!"})

	ts.Require().NotNil(done.Step, "the reset must be answered in the flow: %s", done.Body)
	ts.Equal("COMPLETE", done.Step.FlowStatus, "a locked agent's owner must complete the reset: %s", done.Body)
	ts.Equal("ACTIVE", ts.agentStatus(agent).Value, "completing the reset must release the agent's lock")
	ts.True(ts.agentAuthenticates(agent, "password", "Agent-Unlocked-1!"), "the new password must work")
}

// An administrator confined to an organization unit resets an agent of its unit, and cannot reset an agent outside
// it: that start is refused before anything is sent, and the agent's password keeps working.
func (ts *AdminInitiatedResetTestSuite) TestAnOrganizationUnitAdministratorIsConfinedToItsUnitForAgents() {
	token, childOU := ts.ouAdministratorTokenFor("agent")
	handle := ts.copyAgentFlowIn("admin-agent-reset-ou-"+ts.suffix, childOU)
	owner := ts.newUser("agent-owner-ou", true)
	outside := ts.newAgent("ou-outside", testutils.LocalAgentOwner(owner.id))
	inside := ts.newAgentIn("ou-inside", childOU, testutils.LocalAgentOwner(owner.id))

	refused := ts.start(token, handle, map[string]string{"subject": outside.id, "credential": "password"})

	ts.requireRefused(refused, adminAgentResetCodeOutsideUnit, "an agent outside the unit")
	ts.requireNoEmail("nothing may be sent for an agent outside the unit")
	ts.True(ts.agentAuthenticates(outside, "password", outside.password), "the agent must keep its password")

	sent := ts.start(token, handle, map[string]string{"subject": inside.id, "credential": "password"})

	ts.Require().NotNil(sent.Step, "the start must run: %s", sent.Body)
	ts.Require().Equal("INCOMPLETE", sent.Step.FlowStatus, "an agent of the unit is reset: %s", sent.Body)
	link := ts.awaitLinkAt(owner.email)
	ts.False(ts.agentAuthenticates(inside, "password", inside.password), "the old password must be blocked")
	done := ts.submit(ts.openLink(link), adminResetSubmitAction, map[string]string{"password": "Unit-Agent-1!"})
	ts.Require().NotNil(done.Step, "the reset must be answered in the flow: %s", done.Body)
	ts.Equal("COMPLETE", done.Step.FlowStatus, "the owner must complete the reset an OU administrator started: %s",
		done.Body)
	ts.True(ts.agentAuthenticates(inside, "password", "Unit-Agent-1!"), "the new password must work")
}

// The link goes to the primary email the owner's user type names, not to an attribute called email, and an owner
// whose type names none is refused before anything is sent.
func (ts *AdminInitiatedResetTestSuite) TestTheLinkGoesToTheOwnersPrimaryEmail() {
	workOwner := ts.newOwnerOfType(ts.createOwnerType("work", "workEmail"), "work")
	agent := ts.newAgent("primary-work", testutils.LocalAgentOwner(workOwner.id))

	started := ts.start(ts.adminToken(), ts.agentFlowHandle(), map[string]string{"subject": agent.id,
		"credential": "password"})

	ts.Require().NotNil(started.Step, "the start must be answered in the flow: %s", started.Body)
	ts.Require().Equal("INCOMPLETE", started.Step.FlowStatus, "the flow must wait once the link is sent: %s",
		started.Body)
	ts.awaitLinkAt(workOwner.workEmail)
	ts.requireNoEmail("the link must go to the primary email only")

	unnamedOwner := ts.newOwnerOfType(ts.createOwnerType("none", ""), "none")
	refusedAgent := ts.newAgent("primary-none", testutils.LocalAgentOwner(unnamedOwner.id))

	refused := ts.start(ts.adminToken(), ts.agentFlowHandle(), map[string]string{"subject": refusedAgent.id,
		"credential": "password"})

	ts.requireRefused(refused, adminAgentResetCodeNoOwnerAddress, "an owner whose type names no primary email")
	ts.requireNoEmail("nothing may be sent")
	ts.True(ts.agentAuthenticates(refusedAgent, "password", refusedAgent.password), "the password must keep working")
}

// A link whose agent was deleted after it was sent is voided.
func (ts *AdminInitiatedResetTestSuite) TestALinkWhoseAgentWasDeletedIsVoided() {
	owner := ts.newUser("agent-owner-deleted-agent", true)
	agent := ts.newAgent("deleted-after-send", testutils.LocalAgentOwner(owner.id))
	ts.start(ts.adminToken(), ts.agentFlowHandle(), map[string]string{"subject": agent.id, "credential": "password"})
	link := ts.awaitLinkAt(owner.email)
	ts.Require().NoError(testutils.DeleteAgent(agent.id), "precondition: the agent is deleted")

	ts.requireRefused(ts.openLinkRaw(link), adminResetCodeVoided, "a link whose agent is gone")
}

// setupAgents copies the shipped agent flow, with the suite's sender, and creates the suite's agent type, both
// deleted when the suite ends.
func (ts *AdminInitiatedResetTestSuite) setupAgents() {
	ts.agentHandle = ts.copyAgentFlow()
	ts.agentTypeHandle = ts.createAgentType()
}

// agentFlowHandle returns the handle of the suite's copy of the shipped agent flow.
func (ts *AdminInitiatedResetTestSuite) agentFlowHandle() string {
	return ts.agentHandle
}

// copyAgentFlow copies the shipped agent flow with the suite's sender and returns its handle.
func (ts *AdminInitiatedResetTestSuite) copyAgentFlow() string {
	return ts.copyAgentFlowIn("admin-agent-reset-"+ts.suffix, "")
}

// copyAgentFlowIn copies the shipped agent flow under the handle given, owned by ouID or the default unit when
// empty, with the suite's sender, deletes it when the test ends, and returns its handle.
func (ts *AdminInitiatedResetTestSuite) copyAgentFlowIn(handle, ouID string) string {
	return ts.copyAgentFlowSending(handle, ouID, ts.senderID)
}

// copyAgentFlowSending is copyAgentFlowIn with the sender given.
func (ts *AdminInitiatedResetTestSuite) copyAgentFlowSending(handle, ouID, senderID string) string {
	t := ts.T()
	flowID, err := testutils.CopyFlowWithSendersInOU(adminAgentResetFlowHandle, adminInitiatedFlowType, handle, ouID,
		map[string]string{adminResetSendNode: senderID}, nil)
	ts.Require().NoError(err, "failed to copy the shipped administrator agent credential reset flow")
	t.Cleanup(func() {
		if err := testutils.DeleteFlow(flowID); err != nil {
			t.Logf("cleanup: failed to delete flow %s: %v", flowID, err)
		}
	})
	return handle
}

// verifyOwner has the agent's external owner verify the address given through a copy of the shipped owner
// verification flow, and clears the email it sent.
func (ts *AdminInitiatedResetTestSuite) verifyOwner(agent resetAgent, address string) {
	t := ts.T()
	handle := "admin-reset-owner-" + agent.id
	flowID, err := testutils.CopyFlowWithSendersInOU(adminAgentOwnerFlowHandle, adminInitiatedFlowType, handle, "",
		map[string]string{adminResetSendNode: ts.senderID}, nil)
	ts.Require().NoError(err, "failed to copy the shipped agent owner verification flow")
	t.Cleanup(func() {
		if err := testutils.DeleteFlow(flowID); err != nil {
			t.Logf("cleanup: failed to delete flow %s: %v", flowID, err)
		}
	})

	ts.start(ts.adminToken(), handle, map[string]string{"subject": agent.id})
	done := ts.submit(ts.openLink(ts.awaitLinkAt(address)), adminAgentOwnerConfirmAction, nil)
	ts.Require().NotNil(done.Step, "precondition: the owner is verified: %s", done.Body)
	ts.Require().Equal("COMPLETE", done.Step.FlowStatus, "precondition: the owner is verified: %s", done.Body)
	ts.smtp.ClearEmails()
}

// newAgent creates an agent of the suite's agent type with the owner given, a password, a PIN and an email of its
// own.
func (ts *AdminInitiatedResetTestSuite) newAgent(name string, owner *testutils.AgentOwner) resetAgent {
	return ts.newAgentIn(name, ts.ouID, owner)
}

// newAgentIn is newAgent in the unit given.
func (ts *AdminInitiatedResetTestSuite) newAgentIn(name, ouID string, owner *testutils.AgentOwner) resetAgent {
	t := ts.T()
	agent := resetAgent{name: fmt.Sprintf("reset-agent-%s-%s", name, ts.suffix), password: "Agent-Old-Pass-1!",
		pin: "975310"}
	agent.email = agent.name + "@agents.example.com"
	var err error
	agent.id, err = testutils.CreateAgent(testutils.Agent{OUID: ouID, Type: ts.agentTypeHandle, Owner: owner,
		Attributes: map[string]interface{}{"name": agent.name, "email": agent.email, "password": agent.password,
			"pin": agent.pin}})
	ts.Require().NoError(err, "failed to create agent %s", agent.name)
	t.Cleanup(func() {
		if err := testutils.DeleteAgent(agent.id); err != nil {
			t.Logf("cleanup: failed to delete agent %s: %v", agent.name, err)
		}
	})
	return agent
}

// createAgentType creates an agent type declaring a password, a PIN and an email of the agent's own, displayed by
// its name, and returns its handle.
func (ts *AdminInitiatedResetTestSuite) createAgentType() string {
	t := ts.T()
	handle := "admin_reset_agent_" + ts.suffix
	typeID, err := testutils.CreateNewAgentType(testutils.UserType{
		Handle: handle, DisplayName: "Admin Reset Agent", OUID: ts.ouID,
		SystemAttributes: &testutils.UserTypeSystemAttributes{Display: "name"},
		Schema: map[string]interface{}{
			"name":     map[string]interface{}{"type": "string", "required": true, "unique": true},
			"email":    map[string]interface{}{"type": "email"},
			"password": map[string]interface{}{"type": "string", "credential": true},
			"pin":      map[string]interface{}{"type": "string", "credential": true},
		},
	})
	ts.Require().NoError(err, "failed to create the agent type")
	t.Cleanup(func() {
		if err := testutils.DeleteAgentType(typeID); err != nil {
			t.Logf("cleanup: failed to delete the agent type: %v", err)
		}
	})
	return handle
}

// createOwnerType creates a user type with two email attributes, email and workEmail, naming primary as its
// primary email, or none when empty, and returns its handle.
func (ts *AdminInitiatedResetTestSuite) createOwnerType(name, primary string) string {
	t := ts.T()
	handle := "admin_reset_owner_" + name + "_" + ts.suffix
	var systemAttributes *testutils.UserTypeSystemAttributes
	if primary != "" {
		systemAttributes = &testutils.UserTypeSystemAttributes{PrimaryEmail: primary}
	}
	typeID, err := testutils.CreateUserType(testutils.UserType{
		Handle: handle, DisplayName: "Admin Reset Owner " + name, OUID: ts.ouID, SystemAttributes: systemAttributes,
		Schema: map[string]interface{}{
			"username":  map[string]interface{}{"type": "string", "required": true, "unique": true},
			"password":  map[string]interface{}{"type": "string", "credential": true},
			"email":     map[string]interface{}{"type": "email"},
			"workEmail": map[string]interface{}{"type": "email"},
		},
	})
	ts.Require().NoError(err, "failed to create the owner type %s", handle)
	t.Cleanup(func() {
		if err := testutils.DeleteUserType(typeID); err != nil {
			t.Logf("cleanup: failed to delete the owner type: %v", err)
		}
	})
	return handle
}

// newOwnerOfType creates a user of the type given with both an email and a work email.
func (ts *AdminInitiatedResetTestSuite) newOwnerOfType(userType, name string) resetUser {
	t := ts.T()
	owner := resetUser{username: fmt.Sprintf("reset_owner_%s_%s", name, ts.suffix), password: "Owner-Pass-1!"}
	owner.email = owner.username + "@example.com"
	owner.workEmail = "work_" + owner.username + "@example.com"
	raw, err := json.Marshal(map[string]interface{}{"username": owner.username, "password": owner.password,
		"email": owner.email, "workEmail": owner.workEmail})
	ts.Require().NoError(err)
	owner.id, err = testutils.CreateUser(testutils.User{OUID: ts.ouID, Type: userType, Attributes: raw})
	ts.Require().NoError(err, "failed to create owner %s", owner.username)
	t.Cleanup(func() {
		if err := testutils.DeleteUser(owner.id); err != nil {
			t.Logf("cleanup: failed to delete owner %s: %v", owner.username, err)
		}
	})
	return owner
}

// suspendAgent suspends the agent through the shipped suspension flow.
func (ts *AdminInitiatedResetTestSuite) suspendAgent(agent resetAgent) {
	flowID, err := testutils.GetFlowIDByHandle("default-agent-suspend-flow", "ADMINISTRATION")
	ts.Require().NoError(err)
	result := ts.continueAs(ts.adminToken(),
		map[string]interface{}{"flowId": flowID, "inputs": map[string]string{"subject": agent.id}})
	ts.Require().NotNil(result.Step, "precondition: the agent is suspended: %s", result.Body)
	ts.Require().Equal("COMPLETE", result.Step.FlowStatus, "precondition: the agent is suspended: %s", result.Body)
}

// agentAuthenticates reports whether the credential signs the agent in through the credentials endpoint.
func (ts *AdminInitiatedResetTestSuite) agentAuthenticates(agent resetAgent, credentialKey, value string) bool {
	ok, err := testutils.AuthenticateWithCredential("name", agent.name, credentialKey, value)
	ts.Require().NoError(err)
	return ok
}

// setAgentCredentials sets the agent's credentials, as an administrator does through the API.
func (ts *AdminInitiatedResetTestSuite) setAgentCredentials(agent resetAgent, credentials map[string]string) {
	body, err := json.Marshal(map[string]interface{}{"credentials": credentials})
	ts.Require().NoError(err)
	req, err := http.NewRequest(http.MethodPost, testutils.TestServerURL+"/agents/"+agent.id+"/update-credentials",
		bytes.NewReader(body))
	ts.Require().NoError(err)
	req.Header.Set("Content-Type", "application/json")
	resp, err := testutils.GetHTTPClient().Do(req)
	ts.Require().NoError(err)
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	ts.Require().Equal(http.StatusNoContent, resp.StatusCode, "failed to set the credentials of %s: %s", agent.name,
		respBody)
}

// newPersonalAgent creates a personal agent of the suite's agent type for the owner given.
func (ts *AdminInitiatedResetTestSuite) newPersonalAgent(owner resetUser) resetAgent {
	t := ts.T()
	agent := resetAgent{name: "reset-agent-personal-" + ts.suffix}
	var err error
	agent.id, err = testutils.CreateAgent(testutils.Agent{OUID: ts.ouID, Type: ts.agentTypeHandle,
		Kind: "personal-assistant", Owner: testutils.LocalAgentOwner(owner.id),
		Attributes: map[string]interface{}{"name": agent.name},
		InboundAuthConfig: []testutils.AgentInboundAuthConfig{{Type: "oauth2", Config: &testutils.AgentOAuthConfig{
			GrantTypes: []string{"authorization_code"}, ResponseTypes: []string{"code"},
			RedirectURIs: []string{adminResetRedirectURI}}}}})
	ts.Require().NoError(err, "failed to create the personal agent")
	t.Cleanup(func() {
		if err := testutils.DeleteAgent(agent.id); err != nil {
			t.Logf("cleanup: failed to delete agent %s: %v", agent.name, err)
		}
	})
	return agent
}

// newClientAgent creates an agent of the suite's agent type owned by owner, with a password and a client that
// gets tokens with its client credentials, and returns the agent and the client's ID and secret.
func (ts *AdminInitiatedResetTestSuite) newClientAgent(owner resetUser) (resetAgent, string, string) {
	t := ts.T()
	clientID := "admin_reset_agent_client_" + ts.suffix
	clientSecret := "admin_reset_agent_secret_" + ts.suffix // #nosec G101 -- test fixture
	agent := resetAgent{name: "reset-agent-client-" + ts.suffix, password: "Agent-Old-Pass-1!"}
	var err error
	agent.id, err = testutils.CreateAgent(testutils.Agent{OUID: ts.ouID, Type: ts.agentTypeHandle,
		Owner:      testutils.LocalAgentOwner(owner.id),
		Attributes: map[string]interface{}{"name": agent.name, "password": agent.password},
		InboundAuthConfig: []testutils.AgentInboundAuthConfig{{Type: "oauth2", Config: &testutils.AgentOAuthConfig{
			ClientID: clientID, ClientSecret: clientSecret, GrantTypes: []string{"client_credentials"},
			TokenEndpointAuthMethod: "client_secret_basic"}}}})
	ts.Require().NoError(err, "failed to create the agent with a client")
	t.Cleanup(func() {
		if err := testutils.DeleteAgent(agent.id); err != nil {
			t.Logf("cleanup: failed to delete agent %s: %v", agent.name, err)
		}
	})
	return agent, clientID, clientSecret
}

// setAgentOwner gives the agent another owner, as an administrator does through the API.
func (ts *AdminInitiatedResetTestSuite) setAgentOwner(agent resetAgent, owner *testutils.AgentOwner) {
	body, err := json.Marshal(testutils.Agent{OUID: ts.ouID, Type: ts.agentTypeHandle, Owner: owner,
		Attributes: map[string]interface{}{"name": agent.name, "email": agent.email}})
	ts.Require().NoError(err)
	req, err := http.NewRequest(http.MethodPut, testutils.TestServerURL+"/agents/"+agent.id, bytes.NewReader(body))
	ts.Require().NoError(err)
	req.Header.Set("Content-Type", "application/json")
	resp, err := testutils.GetHTTPClient().Do(req)
	ts.Require().NoError(err)
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	ts.Require().Equal(http.StatusOK, resp.StatusCode, "failed to change the owner of %s: %s", agent.name, respBody)
}

// agentStatus returns the agent's effective access status.
func (ts *AdminInitiatedResetTestSuite) agentStatus(agent resetAgent) *testutils.AccessStatus {
	status, err := testutils.GetAccessStatus("agents", agent.id)
	ts.Require().NoError(err)
	return status
}
