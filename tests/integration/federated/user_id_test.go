// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package federated

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

/*
A connection can take the ID of the users it creates from an external attribute. The assertion's subject
is the user ID, and registerEntity reads the user back under it, so the returned user carries the ID the
account really has.
*/

const (
	userIDUnusableCode = "FET-1154"
	userIDConflictCode = "FET-1155"
)

// userIDFrom returns a configuration that supplies every required attribute and takes the user ID from
// the named external attribute.
func userIDFrom(attribute, prefix string) *testutils.AttributeConfiguration {
	config := mapping(fedPersonType.Handle, pair("email", "username"))
	config.UserID = &testutils.UserIDMapping{ExternalAttribute: attribute, Prefix: prefix}
	return config
}

// uniqueNumber returns a whole number no other test in the run uses.
func (s *FederatedMappingSuite) uniqueNumber() int {
	s.subCounter++
	return testutils.GetServerPID()*1000 + s.subCounter
}

// requireFlowError asserts the flow ended with the given error.
func (s *FederatedMappingSuite) requireFlowError(step *common.FlowStep, code string) {
	s.T().Helper()
	s.Require().Equal("ERROR", step.FlowStatus, "expected the flow to fail, got %+v", step)
	s.Require().NotNil(step.Error)
	s.Equal(code, step.Error.Code)
}

func (s *FederatedMappingSuite) TestUserIDTakenFromTheSubject() {
	user := s.baseUser(s.nextSubject())

	s.Equal(user.Sub, s.registerEntity(userIDFrom("sub", ""), user).ID)
}

func (s *FederatedMappingSuite) TestUserIDTakenFromANestedNumberWithAPrefix() {
	user := s.baseUser(s.nextSubject())
	number := s.uniqueNumber()
	user.Custom["employee"] = map[string]interface{}{"number": number}

	s.Equal("emp-"+strconv.Itoa(number), s.registerEntity(userIDFrom("employee.number", "emp-"), user).ID)
}

func (s *FederatedMappingSuite) TestUserIDGeneratedWithoutTheSetting() {
	user := s.baseUser(s.nextSubject())

	s.NotEqual(user.Sub, s.registerEntity(mapping(fedPersonType.Handle, pair("email", "username")), user).ID)
}

// Without a usable value no account is created, and the user is not asked for the attributes the account
// would need: the configuration maps nothing onto the required username, so provisioning would prompt.
func (s *FederatedMappingSuite) TestUserIDWithoutAUsableValueFailsBeforeAnyPrompt() {
	for name, value := range map[string]interface{}{
		"missing":             nil,
		"empty":               "",
		"too_long":            strings.Repeat("a", 37),
		"unsupported":         "first last",
		"path_separator":      "a/b",
		"fraction":            1.5,
		"list":                []string{"a"},
		"reserved_by_the_api": "me",
		"management_api_key":  "management-api-key",
	} {
		s.Run(name, func() {
			user := s.baseUser(s.nextSubject())
			if value != nil {
				user.Custom["oid"] = value
			}
			config := mapping(fedPersonType.Handle)
			config.UserID = &testutils.UserIDMapping{ExternalAttribute: "oid"}

			s.requireFlowError(s.registerExpectingPrompt(config, user), userIDUnusableCode)
		})
	}
}

// An ID that another account holds refuses the sign-in, and does not hand that account over.
func (s *FederatedMappingSuite) TestUserIDAlreadyInUseFailsTheSignIn() {
	id := s.nextSubject()
	holder := s.baseUser(s.nextSubject())
	holder.Custom["oid"] = id
	s.Require().Equal(id, s.registerEntity(userIDFrom("oid", ""), holder).ID)

	other := s.baseUser(s.nextSubject())
	other.Custom["oid"] = id

	s.requireFlowError(s.registerExpectingPrompt(userIDFrom("oid", ""), other), userIDConflictCode)
}

// A user who was deleted and registers again gets the same ID back.
func (s *FederatedMappingSuite) TestUserIDIsReusedAfterDeletion() {
	user := s.baseUser(s.nextSubject())
	first := s.registerEntity(userIDFrom("sub", ""), user)
	s.Require().NoError(testutils.DeleteUser(first.ID))

	s.Equal(first.ID, s.registerWithAppliedConfig(user).ID)
}

// Cross-OU provisioning gives a person who has an account in another organization unit a second one. Under
// the setting both would get the same ID, so the second is refused. A value that gives no valid ID is
// refused too, before the user is asked for the username the configuration does not map.
func (s *FederatedMappingSuite) TestUserIDWithCrossOUProvisioning() {
	user := s.baseUser(s.nextSubject())
	created := s.registerEntity(userIDFrom("sub", ""), user)
	appID := s.createCrossOURegistrationApp()

	// The account moves away, with attributes that leave the ID as the only thing the two would share.
	moved := user.Sub + "-moved"
	payload, err := json.Marshal(map[string]interface{}{
		"ouId": s.createSyncOU().ID, "type": fedPersonType.Handle,
		"attributes": map[string]interface{}{"username": moved, "email": moved + "@example.com"},
	})
	s.Require().NoError(err)
	req, err := http.NewRequest(http.MethodPut, testutils.TestServerURL+"/users/"+created.ID, bytes.NewReader(payload))
	s.Require().NoError(err)
	req.Header.Set("Content-Type", "application/json")
	resp, err := testutils.GetHTTPClient().Do(req)
	s.Require().NoError(err)
	defer resp.Body.Close()
	s.Require().Equal(http.StatusOK, resp.StatusCode, "failed to move the user to another organization unit")

	s.requireFlowError(s.registerAt(appID, user), userIDConflictCode)

	unusable := mapping(fedPersonType.Handle)
	unusable.UserID = &testutils.UserIDMapping{ExternalAttribute: "oid"}
	s.applyConfig(unusable)
	s.requireFlowError(s.registerAt(appID, user), userIDUnusableCode)
}

// createCrossOURegistrationApp creates an application whose registration flow provisions a user who has an
// account in another organization unit. It is torn down after the test.
func (s *FederatedMappingSuite) createCrossOURegistrationApp() string {
	s.T().Helper()
	flowID, err := testutils.CreateFlow(testutils.Flow{
		Name:     "Federated Cross OU User ID Registration Flow",
		FlowType: "REGISTRATION",
		Handle:   "fed_cross_ou_user_id",
		Nodes: []map[string]interface{}{
			{"id": "start", "type": "START", "onSuccess": "user_type_resolver"},
			{
				"id": "user_type_resolver", "type": "TASK_EXECUTION",
				"executor": map[string]interface{}{"name": "UserTypeResolver"}, "onSuccess": "oidc_auth",
			},
			{
				"id":   "oidc_auth",
				"type": "TASK_EXECUTION",
				"properties": map[string]interface{}{
					"idpId": s.idpID, "allowRegistrationWithExistingUser": true,
				},
				"executor":  map[string]interface{}{"name": "OIDCAuthExecutor"},
				"onSuccess": "provisioning",
			},
			{
				"id": "provisioning", "type": "TASK_EXECUTION",
				"properties": map[string]interface{}{"allowCrossOUProvisioning": true},
				"executor":   map[string]interface{}{"name": "ProvisioningExecutor"}, "onSuccess": "end",
			},
			{"id": "end", "type": "END"},
		},
	})
	s.Require().NoError(err, "failed to create the cross-OU registration flow")
	s.perTestFlowIDs = append(s.perTestFlowIDs, flowID)
	authFlowID, err := testutils.CreateIsolatedAuthFlow("fed-cross-ou-user-id-auth")
	s.Require().NoError(err, "failed to create the isolated authentication flow")
	s.perTestFlowIDs = append(s.perTestFlowIDs, authFlowID)

	appID, err := testutils.CreateApplication(testutils.Application{
		Name:                      "Federated Cross OU User ID App",
		ClientID:                  "fed-cross-ou-user-id",
		ClientSecret:              "fed-cross-ou-user-id-secret",
		RedirectURIs:              []string{"http://localhost:3000/callback"},
		AllowedUserTypes:          []string{fedPersonType.Handle},
		OUID:                      s.ouID,
		AuthFlowID:                authFlowID,
		IsRegistrationFlowEnabled: true,
		RegistrationFlowID:        flowID,
	})
	s.Require().NoError(err, "failed to create the cross-OU registration application")
	s.perTestAppIDs = append(s.perTestAppIDs, appID)
	return appID
}

// An account keeps its ID once created, and signing in to it does not need the attribute.
func (s *FederatedMappingSuite) TestExistingUserKeepsTheirID() {
	user := s.baseUser(s.nextSubject())
	created := s.registerEntity(mapping(fedPersonType.Handle, pair("email", "username")), user)

	s.applyConfig(userIDFrom("oid", ""))
	step, err := s.authenticateFlow(s.authAppID, user.Sub)
	s.Require().NoError(err)
	s.Require().Equal("COMPLETE", step.FlowStatus, "the sign-in should not need the attribute, got %+v", step)
	signedIn, err := testutils.GetUserFromAssertion(step.Assertion)
	s.Require().NoError(err)

	s.Equal(created.ID, signedIn.ID)
}

// A sign-in that creates the account applies the setting too, here through the generic OAuth connection,
// which reads the subject from the profile rather than an ID token.
func (s *FederatedMappingSuite) TestUserIDTakenAtAnOAuthSignIn() {
	flow := fedAuthFlow
	flow.Name = "Federated OAuth User ID Flow"
	flow.Handle = "fed_oauth_user_id"
	flow.Nodes = []map[string]interface{}{
		{"id": "start", "type": "START", "onSuccess": "oauth"},
		{
			"id":   "oauth",
			"type": "TASK_EXECUTION",
			"properties": map[string]interface{}{
				"idpId": s.oauthIDPID, "allowAuthenticationWithoutLocalUser": true,
			},
			"executor":  map[string]interface{}{"name": "OAuthExecutor"},
			"onSuccess": "provisioning",
		},
		{
			"id": "provisioning", "type": "TASK_EXECUTION",
			"executor": map[string]interface{}{"name": "ProvisioningExecutor"}, "onSuccess": "auth_assert",
		},
		{
			"id": "auth_assert", "type": "TASK_EXECUTION",
			"executor": map[string]interface{}{"name": "AuthAssertExecutor"}, "onSuccess": "end",
		},
		{"id": "end", "type": "END"},
	}
	appID := s.createScenarioApp(flow, "fed-oauth-user-id")
	sub := s.nextSubject()
	s.mockOAuth.AddUser(&testutils.OAuthUserInfo{Sub: sub, Email: sub + "@example.com", Name: "OAuth User"})
	s.applyConfigTo("oauth", s.oauthIDPID, userIDFrom("sub", "oauth-"))

	step, err := s.authenticateFlow(appID, sub)
	s.Require().NoError(err)
	s.Require().Equal("COMPLETE", step.FlowStatus, "expected the sign-in to create the account, got %+v", step)
	created, err := testutils.GetUserFromAssertion(step.Assertion)
	s.Require().NoError(err)
	s.config.CreatedUserIDs = append(s.config.CreatedUserIDs, created.ID)

	s.Equal("oauth-"+sub, created.ID)
}
