// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package oauth

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/tests/integration/pack/packtest"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const loginRedirectURI = "https://localhost:3000/pack-callback"

type OAuthTestSuite struct {
	packtest.Suite
}

func TestOAuthTestSuite(t *testing.T) {
	suite.Run(t, new(OAuthTestSuite))
}

func (ts *OAuthTestSuite) TestAnApplicationAuthoredOnTheDefaultGatewayIssuesATokenOnAnotherGateway() {
	clientID := packtest.Unique("pack-client")
	clientSecret := packtest.Unique("pack-secret")
	appID, values := ts.CreateClientCredentialsApp(clientID, clientSecret)

	status, raw := ts.Call(ts.Staging, http.MethodGet, "/applications/"+appID, nil, nil)
	ts.Require().Equal(http.StatusNotFound, status, "the staging gateway held the application before a deploy: %s", raw)

	ts.Deploy(map[string]any{"applications": []string{appID}}, values...)

	status, raw = ts.Call(ts.Staging, http.MethodGet, "/applications/"+appID, nil, nil)
	ts.Require().Equal(http.StatusOK, status, "the application did not reach the staging gateway: %s", raw)

	token := ts.requestClientCredentialsToken(clientID, clientSecret)
	ts.NotEmpty(token, "the staging gateway issued no access token for the deployed client")
}

// requestClientCredentialsToken asks the staging gateway for a token as a client.
func (ts *OAuthTestSuite) requestClientCredentialsToken(clientID, clientSecret string) string {
	ts.T().Helper()
	req, err := http.NewRequest(http.MethodPost, testutils.PackStagingURL()+"/oauth2/token", nil)
	ts.Require().NoError(err)
	req.SetBasicAuth(clientID, clientSecret)
	status, raw, err := testutils.PackAnonymous(testutils.PackStagingURL()).PostForm("/oauth2/token",
		url.Values{"grant_type": {"client_credentials"}}, map[string]string{"Authorization": req.Header.Get("Authorization")})
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	var issued struct {
		AccessToken string `json:"access_token"`
	}
	ts.Require().NoError(json.Unmarshal(raw, &issued))
	return issued.AccessToken
}

// A person and the application they sign in through are authored on the default gateway and deployed to
// another gateway. The password is a secret the operator sets on that gateway before the deploy, as the
// version holds a reference to it and never the value.
func (ts *OAuthTestSuite) TestAPersonSignsInOnAnotherGatewayWithAPasswordSetThere() {
	clientID := packtest.Unique("pack-login")
	username := packtest.Unique("pack-person")
	password := "Pack-" + packtest.Unique("password")

	var app struct {
		ID string `json:"id"`
	}
	status, raw := ts.Call(ts.DP, http.MethodPost, "/applications", map[string]any{
		"name":                      clientID,
		"description":               "Sign-in application created on the default gateway by the pack suite",
		"type":                      "browser",
		"ouId":                      packtest.DefaultOUID,
		"projectId":                 packtest.DefaultProjectID,
		"authFlowId":                packtest.DefaultAuthFlowID,
		"isRegistrationFlowEnabled": false,
		"allowedUserTypes":          []string{"person"},
		"inboundAuthConfig": []map[string]any{{
			"type": "oauth2",
			"config": map[string]any{
				"clientId":                clientID,
				"redirectUris":            []string{loginRedirectURI},
				"grantTypes":              []string{"authorization_code"},
				"responseTypes":           []string{"code"},
				"pkceRequired":            true,
				"publicClient":            true,
				"tokenEndpointAuthMethod": "none",
			},
		}},
	}, &app)
	ts.Require().Equal(http.StatusCreated, status, string(raw))
	ts.RemoveOnCleanup("/applications/" + app.ID)

	var user struct {
		ID string `json:"id"`
	}
	status, raw = ts.Call(ts.DP, http.MethodPost, "/users", map[string]any{
		"type": "person",
		"ouId": packtest.DefaultOUID,
		"attributes": map[string]any{
			"username": username,
			"email":    username + "@example.com",
			"password": password,
		},
	}, &user)
	ts.Require().Equal(http.StatusCreated, status, string(raw))
	ts.RemoveOnCleanup("/users/" + user.ID)

	ts.Deploy(map[string]any{"applications": []string{app.ID}, "users": []string{user.ID}},
		testutils.PackValue{Name: testutils.PackExportVariable("application", app.ID, "CLIENT_ID"), Value: clientID},
		testutils.PackValue{Name: testutils.PackExportVariable("application", app.ID, "REDIRECT_URIS"),
			Value: `["` + loginRedirectURI + `"]`},
		testutils.PackValue{Name: testutils.PackExportVariable("user", user.ID, "PASSWORD"), Value: password,
			Secret: true})

	token, err := testutils.PackStagingLoginAs(clientID, loginRedirectURI, "openid", username, password)
	ts.Require().NoError(err, "the person could not sign in on the staging gateway")
	ts.NotEmpty(token.AccessToken)

	_, err = testutils.PackStagingLoginAs(clientID, loginRedirectURI, "openid", username, "not-"+password)
	ts.Error(err, "the staging gateway signed the person in with the wrong password")
}
