// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package user

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	selfTOTPPath         = "/users/me/totp"
	selfTOTPStartPath    = "/users/me/totp/register/start"
	selfTOTPFinishPath   = "/users/me/totp/register/finish"
	selfTOTPClientID     = "self_totp_test_client"
	selfTOTPClientSecret = "self_totp_test_secret" // #nosec G101 -- test client secret
	selfTOTPPassword     = "SelfTotpP@ssw0rd!"
)

// UserSelfTOTPTestSuite covers the Self APIs through which a signed-in user reads, sets up and removes their own
// authenticator app.
type UserSelfTOTPTestSuite struct {
	suite.Suite
	ouID         string
	userTypeID   string
	userType     string
	appID        string
	userSequence int
	userIDs      []string
}

// selfTOTPSetup is what starting a setup returns.
type selfTOTPSetup struct {
	OTPAuthURI     string `json:"otpauthUri"`
	ManualEntryKey string `json:"manualEntryKey"`
	SessionToken   string `json:"sessionToken"`
	ExpiresIn      int64  `json:"expiresIn"`
}

// selfTOTPStatus is the authenticator app status the routes report.
type selfTOTPStatus struct {
	Enrolled   bool   `json:"enrolled"`
	EnrolledAt string `json:"enrolledAt"`
}

// selfTOTPReply is a response's status and body.
type selfTOTPReply struct {
	status int
	header http.Header
	body   []byte
}

func TestUserSelfTOTPTestSuite(t *testing.T) {
	suite.Run(t, new(UserSelfTOTPTestSuite))
}

func (s *UserSelfTOTPTestSuite) SetupSuite() {
	ouID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: "self-totp-ou",
		Name:   "Self TOTP OU",
	})
	s.Require().NoError(err)
	s.ouID = ouID

	s.userType = "self-totp-user-type"
	s.userTypeID, err = testutils.CreateUserType(testutils.UserType{
		Handle:      s.userType,
		DisplayName: "Self TOTP User Type",
		OUID:        ouID,
		Schema: map[string]interface{}{
			"username": map[string]interface{}{"type": "string", "required": true, "unique": true},
			"password": map[string]interface{}{"type": "string", "credential": true},
		},
	})
	s.Require().NoError(err)

	// A confidential client that also issues refresh tokens, so a test can show a removal keeps them working.
	s.appID, err = testutils.CreateApplication(testutils.Application{
		Name:             "Self TOTP Sign-in",
		OUID:             ouID,
		AllowedUserTypes: []string{s.userType},
		InboundAuthConfig: []map[string]interface{}{{
			"type": "oauth2",
			"config": map[string]interface{}{
				"clientId":                selfTOTPClientID,
				"clientSecret":            selfTOTPClientSecret,
				"redirectUris":            []string{testutils.OUSignInRedirectURI},
				"grantTypes":              []string{"authorization_code", "refresh_token"},
				"responseTypes":           []string{"code"},
				"tokenEndpointAuthMethod": "client_secret_post",
			},
		}},
	})
	s.Require().NoError(err)
}

func (s *UserSelfTOTPTestSuite) TearDownSuite() {
	if err := testutils.CleanupUsers(s.userIDs); err != nil {
		s.T().Logf("Failed to clean up users: %v", err)
	}
	if s.appID != "" {
		if err := testutils.DeleteApplication(s.appID); err != nil {
			s.T().Logf("Failed to delete the application: %v", err)
		}
	}
	if s.userTypeID != "" {
		if err := testutils.DeleteUserType(s.userTypeID); err != nil {
			s.T().Logf("Failed to delete the user type: %v", err)
		}
	}
	if s.ouID != "" {
		if err := testutils.DeleteOrganizationUnit(s.ouID); err != nil {
			s.T().Logf("Failed to delete the organization unit: %v", err)
		}
	}
}

// newUser creates a user no other test signs in as, so one test's app cannot decide another's outcome, and returns
// a fresh sign-in for them.
func (s *UserSelfTOTPTestSuite) newUser() *testutils.TokenResponse {
	s.userSequence++
	username := fmt.Sprintf("self.totp.user%d.%d", s.userSequence, time.Now().UnixNano())
	attrs, err := json.Marshal(map[string]string{"username": username, "password": selfTOTPPassword})
	s.Require().NoError(err)
	userID, err := testutils.CreateUser(testutils.User{OUID: s.ouID, Type: s.userType, Attributes: attrs})
	s.Require().NoError(err)
	s.userIDs = append(s.userIDs, userID)
	return s.signIn(username)
}

// signIn signs the user in through the suite's client and returns their tokens.
func (s *UserSelfTOTPTestSuite) signIn(username string) *testutils.TokenResponse {
	token, err := testutils.ObtainAccessTokenWithPassword(selfTOTPClientID, testutils.OUSignInRedirectURI,
		"openid", username, selfTOTPPassword, false, selfTOTPClientSecret)
	s.Require().NoError(err, "Failed to sign the user in")
	return token
}

// call sends a request with the user's access token.
func (s *UserSelfTOTPTestSuite) call(method, path, accessToken string, payload interface{}) selfTOTPReply {
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		s.Require().NoError(err)
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, testutils.TestServerURL+path, body)
	s.Require().NoError(err)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := testutils.GetHTTPClientWithToken(accessToken).Do(req)
	s.Require().NoError(err)
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	s.Require().NoError(err)
	return selfTOTPReply{status: resp.StatusCode, header: resp.Header, body: data}
}

// start starts a setup and returns what it returned.
func (s *UserSelfTOTPTestSuite) start(accessToken string) selfTOTPSetup {
	reply := s.call(http.MethodPost, selfTOTPStartPath, accessToken, nil)
	s.Require().Equal(http.StatusOK, reply.status, string(reply.body))
	var setup selfTOTPSetup
	s.Require().NoError(json.Unmarshal(reply.body, &setup))
	return setup
}

// finish finishes a setup with a code.
func (s *UserSelfTOTPTestSuite) finish(accessToken, sessionToken, code string) selfTOTPReply {
	return s.call(http.MethodPost, selfTOTPFinishPath, accessToken,
		map[string]string{"sessionToken": sessionToken, "code": code})
}

// code returns the code the user's authenticator app shows now for the setup's key.
func (s *UserSelfTOTPTestSuite) code(setup selfTOTPSetup) string {
	code, err := testutils.TOTPCode(setup.ManualEntryKey, time.Now())
	s.Require().NoError(err)
	return code
}

// status reads the user's authenticator app status.
func (s *UserSelfTOTPTestSuite) status(accessToken string) selfTOTPStatus {
	reply := s.call(http.MethodGet, selfTOTPPath, accessToken, nil)
	s.Require().Equal(http.StatusOK, reply.status, string(reply.body))
	var status selfTOTPStatus
	s.Require().NoError(json.Unmarshal(reply.body, &status))
	return status
}

// requireError checks a reply's status and error code.
func (s *UserSelfTOTPTestSuite) requireError(reply selfTOTPReply, status int, code string) {
	s.T().Helper()
	s.Require().Equal(status, reply.status, string(reply.body))
	var errResp struct {
		Code string `json:"code"`
	}
	s.Require().NoError(json.Unmarshal(reply.body, &errResp))
	s.Equal(code, errResp.Code)
}

// setUpApp sets up an authenticator app for the user and returns the setup it finished.
func (s *UserSelfTOTPTestSuite) setUpApp(accessToken string) selfTOTPSetup {
	testutils.AwaitTOTPStepMargin()
	setup := s.start(accessToken)
	reply := s.finish(accessToken, setup.SessionToken, s.code(setup))
	s.Require().Equal(http.StatusCreated, reply.status, string(reply.body))
	return setup
}

func (s *UserSelfTOTPTestSuite) TestAUserSetsUpAnAppAndReadsItsStatus() {
	token := s.newUser()
	s.Equal(selfTOTPStatus{}, s.status(token.AccessToken), "A user with no app is not enrolled")

	testutils.AwaitTOTPStepMargin()
	setup := s.start(token.AccessToken)
	s.Contains(setup.OTPAuthURI, "otpauth://totp/")
	s.Contains(setup.OTPAuthURI, "secret="+setup.ManualEntryKey)
	s.NotEmpty(setup.SessionToken)
	s.Positive(setup.ExpiresIn)

	reply := s.finish(token.AccessToken, setup.SessionToken, s.code(setup))
	s.Require().Equal(http.StatusCreated, reply.status, string(reply.body))
	var finished selfTOTPStatus
	s.Require().NoError(json.Unmarshal(reply.body, &finished))
	s.True(finished.Enrolled)
	s.NotEmpty(finished.EnrolledAt)

	status := s.status(token.AccessToken)
	s.True(status.Enrolled)
	s.Equal(finished.EnrolledAt, status.EnrolledAt)
	s.NotContains(string(s.call(http.MethodGet, selfTOTPPath, token.AccessToken, nil).body),
		setup.ManualEntryKey, "The status never returns the secret")
}

func (s *UserSelfTOTPTestSuite) TestAUserWithAnAppCannotStartAnotherSetup() {
	token := s.newUser()
	s.setUpApp(token.AccessToken)

	s.requireError(s.call(http.MethodPost, selfTOTPStartPath, token.AccessToken, nil), http.StatusConflict,
		"USR-1053")
}

// A wrong code counts an attempt but keeps the setup, so the user can still finish it with the right code.
func (s *UserSelfTOTPTestSuite) TestAWrongCodeKeepsTheSetup() {
	token := s.newUser()
	testutils.AwaitTOTPStepMargin()
	setup := s.start(token.AccessToken)
	wrong, err := testutils.WrongTOTPCode(setup.ManualEntryKey, time.Now())
	s.Require().NoError(err)

	s.requireError(s.finish(token.AccessToken, setup.SessionToken, wrong), http.StatusBadRequest, "USR-1051")

	reply := s.finish(token.AccessToken, setup.SessionToken, s.code(setup))
	s.Equal(http.StatusCreated, reply.status, string(reply.body))
}

func (s *UserSelfTOTPTestSuite) TestAMalformedFinishIsRefused() {
	token := s.newUser()

	s.requireError(s.finish(token.AccessToken, "", "123456"), http.StatusBadRequest, "USR-1001")
}

// Another user cannot finish a setup they did not start, and the setup stays for the user who started it (AC6.4).
func (s *UserSelfTOTPTestSuite) TestAnotherUsersSetupIsRefused() {
	owner := s.newUser()
	other := s.newUser()
	testutils.AwaitTOTPStepMargin()
	setup := s.start(owner.AccessToken)

	s.requireError(s.finish(other.AccessToken, setup.SessionToken, s.code(setup)), http.StatusBadRequest,
		"USR-1052")
	s.False(s.status(other.AccessToken).Enrolled, "The other user gets no app")

	reply := s.finish(owner.AccessToken, setup.SessionToken, s.code(setup))
	s.Equal(http.StatusCreated, reply.status, string(reply.body))
}

// Two setups of one user finishing at once store one app: one gets 201, the other 409 (AC6.5).
func (s *UserSelfTOTPTestSuite) TestSetupsFinishingAtOnceSetUpOneApp() {
	token := s.newUser()
	testutils.AwaitTOTPStepMargin()
	setups := []selfTOTPSetup{s.start(token.AccessToken), s.start(token.AccessToken)}
	codes := []string{s.code(setups[0]), s.code(setups[1])}

	statuses := make([]int, len(setups))
	var wg sync.WaitGroup
	for i := range setups {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			statuses[i] = s.finish(token.AccessToken, setups[i].SessionToken, codes[i]).status
		}(i)
	}
	wg.Wait()

	s.ElementsMatch([]int{http.StatusCreated, http.StatusConflict}, statuses)
	s.True(s.status(token.AccessToken).Enrolled)
}

// Removing the app signs no one out: the access token and the refresh token keep working.
func (s *UserSelfTOTPTestSuite) TestRemovalKeepsTheUserSignedIn() {
	token := s.newUser()
	s.setUpApp(token.AccessToken)

	reply := s.call(http.MethodDelete, selfTOTPPath, token.AccessToken, nil)

	s.Require().Equal(http.StatusNoContent, reply.status, string(reply.body))
	s.False(s.status(token.AccessToken).Enrolled, "The app is removed, read with the same access token")
	s.Require().NotEmpty(token.RefreshToken, "The client issues refresh tokens")
	refreshed, err := testutils.RefreshAccessTokenWithClientCredentialsInBody(selfTOTPClientID, selfTOTPClientSecret,
		token.RefreshToken)
	s.Require().NoError(err, "The refresh token keeps working after the removal")
	s.NotEmpty(refreshed.AccessToken)
}

// A user with no app has nothing to remove, which also succeeds.
func (s *UserSelfTOTPTestSuite) TestRemovingWithoutAnAppSucceeds() {
	token := s.newUser()

	reply := s.call(http.MethodDelete, selfTOTPPath, token.AccessToken, nil)

	s.Equal(http.StatusNoContent, reply.status, string(reply.body))
}

// A setup started before a removal cannot store its secret after it (AC8.5).
func (s *UserSelfTOTPTestSuite) TestASetupStartedBeforeARemovalIsRefused() {
	token := s.newUser()
	testutils.AwaitTOTPStepMargin()
	first := s.start(token.AccessToken)
	pending := s.start(token.AccessToken)
	reply := s.finish(token.AccessToken, first.SessionToken, s.code(first))
	s.Require().Equal(http.StatusCreated, reply.status, string(reply.body))
	removal := s.call(http.MethodDelete, selfTOTPPath, token.AccessToken, nil)
	s.Require().Equal(http.StatusNoContent, removal.status, string(removal.body))

	s.requireError(s.finish(token.AccessToken, pending.SessionToken, s.code(pending)), http.StatusBadRequest,
		"USR-1052")
	s.False(s.status(token.AccessToken).Enrolled, "No app is stored by the earlier setup")
}

// A removal with no app set up still ends a setup started before it.
func (s *UserSelfTOTPTestSuite) TestARemovalWithoutAnAppEndsAPendingSetup() {
	token := s.newUser()
	testutils.AwaitTOTPStepMargin()
	pending := s.start(token.AccessToken)
	removal := s.call(http.MethodDelete, selfTOTPPath, token.AccessToken, nil)
	s.Require().Equal(http.StatusNoContent, removal.status, string(removal.body))

	s.requireError(s.finish(token.AccessToken, pending.SessionToken, s.code(pending)), http.StatusBadRequest,
		"USR-1052")
	s.False(s.status(token.AccessToken).Enrolled, "No app is stored by the earlier setup")
}

// With a sign-in older than the maximum authentication age, starting a setup and removing the app get 401 with an
// RFC 9470 challenge. The server restarts with a one-second age.
func (s *UserSelfTOTPTestSuite) TestStartingAndRemovingNeedARecentSignIn() {
	t := s.T()
	token := s.newUser()
	restore, err := testutils.RestartWithConfigSection("user", func(section map[string]interface{}) {
		section["self_service"] = map[string]interface{}{"max_authentication_age_seconds": 1}
	})
	t.Cleanup(func() {
		if err := restore(); err != nil {
			t.Errorf("failed to restore the user config: %v", err)
		}
	})
	s.Require().NoError(err)
	time.Sleep(2 * time.Second)

	for _, tc := range []struct {
		name   string
		method string
		path   string
	}{
		{name: "start", method: http.MethodPost, path: selfTOTPStartPath},
		{name: "remove", method: http.MethodDelete, path: selfTOTPPath},
	} {
		s.Run(tc.name, func() {
			reply := s.call(tc.method, tc.path, token.AccessToken, nil)

			s.requireError(reply, http.StatusUnauthorized, "AUTH-4011")
			s.Contains(reply.header.Get("WWW-Authenticate"), `error="insufficient_user_authentication"`)
			s.Contains(reply.header.Get("WWW-Authenticate"), `max_age="1"`)
		})
	}
}
