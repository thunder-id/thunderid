// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package federated

import (
	"maps"
	"net/http"
	"net/url"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const providerErrorRedirectURI = "http://localhost:3000/callback"

// TestProviderErrorEndsAuthorizationRequest checks that an identity provider answering the callback with
// an error fails the flow, and that the authorization request ends with access_denied at the client.
func (s *FederatedMappingSuite) TestProviderErrorEndsAuthorizationRequest() {
	for _, tc := range []struct {
		name  string
		flow  testutils.Flow
		idpID string
	}{
		{name: "OIDC", flow: fedStrictAuthFlow, idpID: s.idpID},
		{name: "OAuth", flow: fedOAuthFlow, idpID: s.oauthIDPID},
	} {
		s.Run(tc.name, func() {
			clientID := s.createProviderErrorApp(tc.flow, tc.idpID)
			resp, err := testutils.InitiateAuthorizationFlow(clientID, providerErrorRedirectURI, "code", "openid",
				"provider_error_state")
			s.Require().NoError(err, "failed to initiate the authorization request")
			defer resp.Body.Close()
			s.Require().Equal(http.StatusFound, resp.StatusCode, "expected a redirect from the authorization endpoint")
			authID, executionID, err := testutils.ExtractAuthData(resp.Header.Get("Location"))
			s.Require().NoError(err, "failed to read the authorization redirect %s", resp.Header.Get("Location"))

			step, err := testutils.ExecuteAuthenticationFlow(executionID, nil, "")
			s.Require().NoError(err, "failed to start the authentication flow")
			s.Require().Equal("REDIRECTION", step.Type, "expected a redirection to the identity provider, got %+v", step)
			redirect, err := url.Parse(step.Data.RedirectURL)
			s.Require().NoError(err, "failed to parse the identity provider redirect")

			step, err = testutils.ExecuteAuthenticationFlow(executionID, map[string]string{
				"error":             "access_denied",
				"error_description": "The user cancelled the sign-in",
				"state":             redirect.Query().Get("state"),
			}, "", step.ChallengeToken)
			s.Require().NoError(err, "failed to submit the provider error")
			s.Require().Equal("ERROR", step.FlowStatus, "the provider error should fail the flow, got %+v", step)
			s.Require().NotNil(step.Error, "expected the failed step to carry its error, got %+v", step)
			s.Equal("FET-1153", step.Error.Code, "expected the provider error failure, got %+v", step.Error)
			s.NotEqual("REDIRECTION", step.Type, "the flow must not send the user to the identity provider again")
			s.Require().NotEmpty(step.ErrorAssertion, "the failed flow should carry an error assertion")

			authz, err := testutils.CompleteAuthorization(authID, step.ErrorAssertion)
			s.Require().NoError(err, "the callback should answer with the client redirect")
			parsed, err := url.Parse(authz.RedirectURI)
			s.Require().NoError(err, "failed to parse the client redirect")
			s.Equal("access_denied", parsed.Query().Get("error"))
			s.Equal("provider_error_state", parsed.Query().Get("state"))
			s.Empty(parsed.Query().Get("code"), "no authorization code may be issued for a failed flow")
		})
	}
}

// createProviderErrorApp creates a copy of flow on the connection idpID and an authorization code
// application that runs it, both removed after the test, and returns the application's client ID.
func (s *FederatedMappingSuite) createProviderErrorApp(flow testutils.Flow, idpID string) string {
	s.T().Helper()
	suffix := s.nextSubject()
	flow.Name += " " + suffix
	flow.Handle += "_provider_error_" + suffix
	nodes := make([]map[string]interface{}, 0, len(flow.Nodes.([]map[string]interface{})))
	for _, node := range flow.Nodes.([]map[string]interface{}) {
		if node["id"] == "oidc_auth" {
			node = maps.Clone(node)
			properties := maps.Clone(node["properties"].(map[string]interface{}))
			properties["idpId"] = idpID
			node["properties"] = properties
		}
		nodes = append(nodes, node)
	}
	flow.Nodes = nodes
	flowID, err := testutils.CreateFlow(flow)
	s.Require().NoError(err, "failed to create flow %s", flow.Handle)
	s.perTestFlowIDs = append(s.perTestFlowIDs, flowID)

	clientID := "provider-error-" + suffix
	regFlowID, err := testutils.CreateIsolatedRegistrationFlow(clientID + "-reg")
	s.Require().NoError(err, "failed to create the isolated registration flow")
	s.perTestFlowIDs = append(s.perTestFlowIDs, regFlowID)

	appID, err := testutils.CreateApplication(testutils.Application{
		Name:               "Provider Error App " + suffix,
		OUID:               s.ouID,
		AuthFlowID:         flowID,
		RegistrationFlowID: regFlowID,
		AllowedUserTypes:   []string{fedPersonType.Handle},
		InboundAuthConfig: []map[string]interface{}{{
			"type": "oauth2",
			"config": map[string]interface{}{
				"clientId":                clientID,
				"clientSecret":            clientID + "-secret",
				"redirectUris":            []string{providerErrorRedirectURI},
				"grantTypes":              []string{"authorization_code"},
				"responseTypes":           []string{"code"},
				"tokenEndpointAuthMethod": "client_secret_basic",
			},
		}},
	})
	s.Require().NoError(err, "failed to create the provider error application")
	s.perTestAppIDs = append(s.perTestAppIDs, appID)
	return clientID
}
