// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package user

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	flowcommon "github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	selfTOTPPath         = "/users/me/totp"
	selfTOTPStartPath    = "/users/me/totp/register/start"
	selfTOTPFinishPath   = "/users/me/totp/register/finish"
	selfTOTPClientID     = "self_totp_test_client"
	selfTOTPClientSecret = "self_totp_test_secret" // #nosec G101 -- test client secret
	selfTOTPPassword     = "SelfTotpP@ssw0rd!"
	userSuspendFlowName  = "default-user-suspend-flow"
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
	OTPAuthURI string `json:"otpauthUri"`
	Secret     string `json:"secret"`
	ExpiresIn  int64  `json:"expiresIn"`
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
	reply, err := send(method, path, accessToken, payload)
	s.Require().NoError(err)
	return reply
}

// send sends a request with the user's access token. It asserts nothing, so a goroutine can call it.
func send(method, path, accessToken string, payload interface{}) (selfTOTPReply, error) {
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return selfTOTPReply{}, err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, testutils.TestServerURL+path, body)
	if err != nil {
		return selfTOTPReply{}, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := testutils.GetHTTPClientWithToken(accessToken).Do(req)
	if err != nil {
		return selfTOTPReply{}, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return selfTOTPReply{}, err
	}
	return selfTOTPReply{status: resp.StatusCode, header: resp.Header, body: data}, nil
}

// start starts a setup and returns what it returned.
func (s *UserSelfTOTPTestSuite) start(accessToken string) selfTOTPSetup {
	reply := s.call(http.MethodPost, selfTOTPStartPath, accessToken, nil)
	s.Require().Equal(http.StatusOK, reply.status, string(reply.body))
	var setup selfTOTPSetup
	s.Require().NoError(json.Unmarshal(reply.body, &setup))
	return setup
}

// finish finishes the user's setup with a code.
func (s *UserSelfTOTPTestSuite) finish(accessToken, code string) selfTOTPReply {
	return s.call(http.MethodPost, selfTOTPFinishPath, accessToken, map[string]string{"code": code})
}

// code returns the code the user's authenticator app shows now for the setup's key.
func (s *UserSelfTOTPTestSuite) code(setup selfTOTPSetup) string {
	code, err := testutils.TOTPCode(setup.Secret, time.Now())
	s.Require().NoError(err)
	return code
}

// accepts reports whether the server can accept code for setup now: its code of this time step or the one before.
func (s *UserSelfTOTPTestSuite) accepts(setup selfTOTPSetup, code string) bool {
	for _, at := range []time.Time{time.Now(), time.Now().Add(-testutils.TOTPPeriod)} {
		accepted, err := testutils.TOTPCode(setup.Secret, at)
		s.Require().NoError(err)
		if accepted == code {
			return true
		}
	}
	return false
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

// suspend suspends the user through the shipped suspension flow.
func (s *UserSelfTOTPTestSuite) suspend(userID string) {
	flowID, err := testutils.GetFlowIDByHandle(userSuspendFlowName, "ADMINISTRATION")
	s.Require().NoError(err)
	result, err := flowcommon.ExecuteAdministrationFlow(flowID, map[string]string{"subject": userID}, true)
	s.Require().NoError(err)
	s.Require().Equal(http.StatusOK, result.StatusCode, "%+v", result.Error)
	s.Require().Equal("COMPLETE", result.Step.FlowStatus, "The user is suspended")
}

// setUpApp sets up an authenticator app for the user and returns the setup it finished.
func (s *UserSelfTOTPTestSuite) setUpApp(accessToken string) selfTOTPSetup {
	testutils.AwaitTOTPStepMargin()
	setup := s.start(accessToken)
	reply := s.finish(accessToken, s.code(setup))
	s.Require().Equal(http.StatusCreated, reply.status, string(reply.body))
	return setup
}

func (s *UserSelfTOTPTestSuite) TestAUserSetsUpAnAppAndReadsItsStatus() {
	token := s.newUser()
	s.Equal(selfTOTPStatus{}, s.status(token.AccessToken), "A user with no app is not enrolled")

	testutils.AwaitTOTPStepMargin()
	setup := s.start(token.AccessToken)
	s.Contains(setup.OTPAuthURI, "otpauth://totp/")
	s.Contains(setup.OTPAuthURI, "secret="+setup.Secret)
	s.Positive(setup.ExpiresIn)

	reply := s.finish(token.AccessToken, s.code(setup))
	s.Require().Equal(http.StatusCreated, reply.status, string(reply.body))
	var finished selfTOTPStatus
	s.Require().NoError(json.Unmarshal(reply.body, &finished))
	s.True(finished.Enrolled)
	s.NotEmpty(finished.EnrolledAt)

	status := s.status(token.AccessToken)
	s.True(status.Enrolled)
	s.Equal(finished.EnrolledAt, status.EnrolledAt)
	s.NotContains(string(s.call(http.MethodGet, selfTOTPPath, token.AccessToken, nil).body),
		setup.Secret, "The status never returns the secret")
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
	wrong, err := testutils.WrongTOTPCode(setup.Secret, time.Now())
	s.Require().NoError(err)

	s.requireError(s.finish(token.AccessToken, wrong), http.StatusBadRequest, "USR-1051")

	reply := s.finish(token.AccessToken, s.code(setup))
	s.Equal(http.StatusCreated, reply.status, string(reply.body))
}

// The last allowed wrong code ends the setup, so the right code is refused after it.
func (s *UserSelfTOTPTestSuite) TestRunningOutOfAttemptsEndsTheSetup() {
	token := s.newUser()
	testutils.AwaitTOTPStepMargin()
	setup := s.start(token.AccessToken)
	wrong, err := testutils.WrongTOTPCode(setup.Secret, time.Now())
	s.Require().NoError(err)

	for attempt := 1; attempt < testutils.TOTPEnrollmentMaxAttempts; attempt++ {
		s.requireError(s.finish(token.AccessToken, wrong), http.StatusBadRequest, "USR-1051")
	}
	s.requireError(s.finish(token.AccessToken, wrong), http.StatusBadRequest, "USR-1052")
	s.requireError(s.finish(token.AccessToken, s.code(setup)), http.StatusBadRequest, "USR-1052")
}

// A user suspended after starting a setup can neither finish it nor start another. Suspension also revokes the
// token, and the server learns of it when its revocation cache next syncs; a request after that is refused as
// unsigned in.
func (s *UserSelfTOTPTestSuite) TestASuspendedUserCannotSetUpAnApp() {
	token := s.newUser()
	userID := s.userIDs[len(s.userIDs)-1]
	testutils.AwaitTOTPStepMargin()
	setup := s.start(token.AccessToken)
	s.suspend(userID)

	for _, reply := range []selfTOTPReply{
		s.finish(token.AccessToken, s.code(setup)),
		s.call(http.MethodPost, selfTOTPStartPath, token.AccessToken, nil),
	} {
		if reply.status == http.StatusUnauthorized {
			continue
		}
		s.requireError(reply, http.StatusForbidden, "USR-1054")
	}
}

func (s *UserSelfTOTPTestSuite) TestAMalformedFinishIsRefused() {
	token := s.newUser()

	s.requireError(s.finish(token.AccessToken, ""), http.StatusBadRequest, "USR-1001")
}

// A setup is kept for the user who started it: another user with its code has no setup to finish, and the setup
// stays for its user (AC6.4).
func (s *UserSelfTOTPTestSuite) TestAUserFinishesOnlyTheirOwnSetup() {
	owner := s.newUser()
	other := s.newUser()
	testutils.AwaitTOTPStepMargin()
	setup := s.start(owner.AccessToken)

	s.requireError(s.finish(other.AccessToken, s.code(setup)), http.StatusBadRequest, "USR-1052")
	s.False(s.status(other.AccessToken).Enrolled, "The other user gets no app")

	reply := s.finish(owner.AccessToken, s.code(setup))
	s.Equal(http.StatusCreated, reply.status, string(reply.body))
}

// Starting again replaces a setup that is not finished: the code of the first secret no longer matches.
func (s *UserSelfTOTPTestSuite) TestStartingAgainReplacesTheSetup() {
	token := s.newUser()
	testutils.AwaitTOTPStepMargin()
	first := s.start(token.AccessToken)
	firstCode := s.code(first)
	second := s.start(token.AccessToken)
	// A new secret can accept the first code by chance; starting again draws another.
	for s.accepts(second, firstCode) {
		second = s.start(token.AccessToken)
	}
	s.Require().NotEqual(first.Secret, second.Secret)

	s.requireError(s.finish(token.AccessToken, firstCode), http.StatusBadRequest, "USR-1051")

	reply := s.finish(token.AccessToken, s.code(second))
	s.Equal(http.StatusCreated, reply.status, string(reply.body))
}

// Two finishes of one setup at once store one app (AC6.5). The other finds the app stored (409), or the setup
// already ended by the first (400).
func (s *UserSelfTOTPTestSuite) TestFinishesAtOnceSetUpOneApp() {
	token := s.newUser()
	testutils.AwaitTOTPStepMargin()
	code := s.code(s.start(token.AccessToken))

	replies := make([]selfTOTPReply, 2)
	errs := make([]error, len(replies))
	var wg sync.WaitGroup
	for i := range replies {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			replies[i], errs[i] = send(http.MethodPost, selfTOTPFinishPath, token.AccessToken,
				map[string]string{"code": code})
		}(i)
	}
	wg.Wait()

	s.Require().NoError(errors.Join(errs...))
	created := 0
	for _, reply := range replies {
		if reply.status == http.StatusCreated {
			created++
			continue
		}
		s.Contains([]int{http.StatusConflict, http.StatusBadRequest}, reply.status, string(reply.body))
	}
	s.Equal(1, created, "Exactly one finish stores the app")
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

// A removal ends a setup started before it, even when no app was set up: any code sent for it is refused as ended,
// and nothing is stored (AC8.5).
func (s *UserSelfTOTPTestSuite) TestARemovalEndsAPendingSetup() {
	token := s.newUser()
	testutils.AwaitTOTPStepMargin()
	pending := s.start(token.AccessToken)
	removal := s.call(http.MethodDelete, selfTOTPPath, token.AccessToken, nil)
	s.Require().Equal(http.StatusNoContent, removal.status, string(removal.body))

	wrong, err := testutils.WrongTOTPCode(pending.Secret, time.Now())
	s.Require().NoError(err)
	s.requireError(s.finish(token.AccessToken, wrong), http.StatusBadRequest, "USR-1052")
	s.requireError(s.finish(token.AccessToken, s.code(pending)), http.StatusBadRequest, "USR-1052")
	s.False(s.status(token.AccessToken).Enrolled, "No app is stored by the earlier setup")
}
