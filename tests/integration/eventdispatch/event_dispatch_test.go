// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package eventdispatch

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	eventDispatchConfigKey = "event_dispatch"
	clientID               = "event_dispatch_client"
	clientSecret           = "event_dispatch_secret"
	removedClientID        = "event_dispatch_removed_client"
	receiverKey            = "receiver-key"
	setEventType           = "urn:thunderid:secevent:token-revocation:v1"
	waitForDelivery        = 10 * time.Second
)

// EventDispatchTestSuite runs the server with a set dispatcher of token.revocation sending to a receiver in
// this test process, and revokes real tokens.
type EventDispatchTestSuite struct {
	suite.Suite
	receiver   *httptest.Server
	received   chan receivedRequest
	ouID       string
	authFlowID string
}

// receivedRequest is one request the receiver saw.
type receivedRequest struct {
	path   string
	header http.Header
	body   []byte
}

func TestEventDispatchTestSuite(t *testing.T) {
	suite.Run(t, new(EventDispatchTestSuite))
}

func (ts *EventDispatchTestSuite) SetupSuite() {
	ts.received = make(chan receivedRequest, 32)
	ts.receiver = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		ts.received <- receivedRequest{path: r.URL.Path, header: r.Header.Clone(), body: body}
		w.WriteHeader(http.StatusAccepted)
	}))
	t := ts.T()
	// Teardown is registered as each resource is acquired, since a failing SetupSuite skips TearDownSuite but
	// never a cleanup. Cleanups run in reverse: the fixtures go first, then the configuration is restored, and
	// the receiver closes last.
	t.Cleanup(ts.receiver.Close)

	original, err := testutils.ReadDeploymentConfigKey(eventDispatchConfigKey)
	ts.Require().NoError(err)
	t.Cleanup(func() { restore(t, original) })

	ts.Require().NoError(testutils.PatchDeploymentConfig(map[string]interface{}{
		eventDispatchConfigKey: map[string]interface{}{
			"enabled":         true,
			"request_timeout": 5,
			"dispatchers": []map[string]interface{}{
				{
					"id": "it-set", "event": "token.revocation", "adapter": "set",
					"url": ts.receiver.URL + "/set",
					"authentication": map[string]interface{}{"type": "api_key",
						"properties": map[string]string{"X-Receiver-Key": receiverKey}},
				},
			},
		},
	}))
	ts.Require().NoError(testutils.RestartServer(), "the server did not start with event dispatch")
	ts.Require().NoError(testutils.ObtainAdminAccessToken())

	ouID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: "event-dispatch-test-ou", Name: "Event Dispatch Test OU",
		Description: "Organization unit for event dispatch integration tests",
	})
	ts.Require().NoError(err)
	ts.ouID = ouID
	t.Cleanup(func() {
		if err := testutils.DeleteOrganizationUnit(ouID); err != nil {
			t.Logf("Failed to delete the test organization unit: %v", err)
		}
	})
	appID, err := testutils.CreateApplication(testutils.Application{
		Name: "Event Dispatch Client", Description: "Application for event dispatch integration tests",
		OUID: ts.ouID,
		InboundAuthConfig: []map[string]interface{}{{
			"type": "oauth2",
			"config": map[string]interface{}{
				"clientId": clientID, "clientSecret": clientSecret,
				"grantTypes":              []string{"client_credentials"},
				"tokenEndpointAuthMethod": "client_secret_basic",
			},
		}},
	})
	ts.Require().NoError(err)
	t.Cleanup(func() {
		if err := testutils.DeleteApplication(appID); err != nil {
			t.Logf("Failed to delete the test application: %v", err)
		}
	})

	// The default agent type is shared with every other suite, so it is pointed at this suite's unit only
	// for the suite's length.
	snapshot, err := testutils.SnapshotAgentType()
	ts.Require().NoError(err)
	// Registered after the unit's deletion, so it runs first: the agent type must not point at a deleted unit.
	t.Cleanup(func() {
		if err := testutils.RestoreAgentType(snapshot); err != nil {
			t.Errorf("Failed to restore the default agent type: %v", err)
		}
	})
	_, err = testutils.CreateAgentType(testutils.UserType{
		DisplayName: "Default", OUID: ts.ouID,
		Schema: map[string]interface{}{"name": map[string]interface{}{"type": "string", "required": true,
			"unique": true}},
	})
	ts.Require().NoError(err)
	ts.authFlowID, err = testutils.GetFlowIDByHandle("default-flow", "AUTHENTICATION")
	ts.Require().NoError(err)
}

// restore puts the event_dispatch section back and restarts the server. A failure fails the suite, since the
// server would keep sending to a receiver that is gone, for every suite after this one.
func restore(t *testing.T, original interface{}) {
	if err := testutils.PatchDeploymentConfig(map[string]interface{}{eventDispatchConfigKey: original}); err != nil {
		t.Errorf("Failed to restore event_dispatch: %v", err)
		return
	}
	if err := testutils.RestartServer(); err != nil {
		t.Errorf("The server did not restart after restoring event_dispatch: %v", err)
		return
	}
	if err := testutils.ObtainAdminAccessToken(); err != nil {
		t.Errorf("Failed to obtain the admin token after restoring event_dispatch: %v", err)
	}
}

// TestRevokedTokenReachesTheSETReceiver revokes an access token and checks the receiver got a signed SET
// with an entry for it.
func (ts *EventDispatchTestSuite) TestRevokedTokenReachesTheSETReceiver() {
	token := ts.accessToken()
	claims, err := testutils.DecodeJWTPayloadMap(token)
	ts.Require().NoError(err)
	ts.Require().NotEmpty(claims["jti"])

	ts.revoke(token)

	ts.assertSET(ts.awaitRequests(1)["/set"], claims)
}

// TestTheContractRuleRejectsOnlyTheRevokedToken applies the receiver rule of the generic contract, as a
// gateway would, to the revoked token and to a token issued after it.
func (ts *EventDispatchTestSuite) TestTheContractRuleRejectsOnlyTheRevokedToken() {
	revoked := ts.accessToken()
	ts.revoke(revoked)
	set := ts.awaitRequests(1)["/set"]
	entries := ts.setEntries(set)

	fresh := ts.accessToken()
	revokedClaims, err := testutils.DecodeJWTPayloadMap(revoked)
	ts.Require().NoError(err)
	freshClaims, err := testutils.DecodeJWTPayloadMap(fresh)
	ts.Require().NoError(err)

	ts.True(rejects(entries, revokedClaims), "the revoked token must be rejected")
	ts.False(rejects(entries, freshClaims), "a token issued after the revocation must pass")
}

// TestDeletedApplicationReachesTheSETReceiver deletes an application, which revokes its client's tokens
// through a criteria revocation written by the deletion flow, and checks the receiver hears of it once the
// deletion has taken effect: a client_id entry with revoked_at.
func (ts *EventDispatchTestSuite) TestDeletedApplicationReachesTheSETReceiver() {
	appID, err := testutils.CreateApplication(testutils.Application{
		Name: "Event Dispatch Removed Client", Description: "Application deleted by an event dispatch test",
		OUID: ts.ouID,
		InboundAuthConfig: []map[string]interface{}{{
			"type": "oauth2",
			"config": map[string]interface{}{
				"clientId": removedClientID, "clientSecret": clientSecret,
				"grantTypes":              []string{"client_credentials"},
				"tokenEndpointAuthMethod": "client_secret_basic",
			},
		}},
	})
	ts.Require().NoError(err)
	ts.settle()

	ts.Require().NoError(testutils.DeleteApplication(appID))

	found, _ := ts.awaitSETEntries(map[string]func(map[string]any) bool{
		"client_id": formatWithValue("client_id", "client_id", removedClientID),
	})
	ts.Contains(found["client_id"], "revoked_at", "an application removal revokes only tokens issued before it")
}

// TestRevokingATokenAgainSendsNothing revokes one access token twice: the second call finds it on the deny list
// and announces nothing, so a client cannot fill the receivers' queues by repeating it (AC2.7).
func (ts *EventDispatchTestSuite) TestRevokingATokenAgainSendsNothing() {
	token := ts.accessToken()
	claims, err := testutils.DecodeJWTPayloadMap(token)
	ts.Require().NoError(err)
	jti, _ := claims["jti"].(string)
	ts.revoke(token)
	ts.assertSET(ts.awaitRequests(1)["/set"], claims)

	ts.Require().NoError(revokeAtEndpoint(token))

	for _, request := range ts.collectUntilSettled() {
		ts.False(carriesJTI(request, jti), "the second revocation of %s was announced", jti)
	}
}

// TestNoRequestWithoutARevocation checks that issuing a token sends nothing.
func (ts *EventDispatchTestSuite) TestNoRequestWithoutARevocation() {
	ts.settle()
	ts.accessToken()
	select {
	case request := <-ts.received:
		ts.Failf("unexpected request", "path %s", request.path)
	case <-time.After(time.Second):
	}
}

// accessToken issues a client_credentials access token.
func (ts *EventDispatchTestSuite) accessToken() string {
	result, err := testutils.RequestClientCredentialsToken(clientID, clientSecret, "", "")
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusOK, result.StatusCode, string(result.Body))
	ts.Require().NotNil(result.Token)
	return result.Token.AccessToken
}

// revoke revokes token through the RFC 7009 endpoint, once every earlier event has arrived, so none is taken
// for this revocation's.
func (ts *EventDispatchTestSuite) revoke(token string) {
	ts.settle()
	ts.Require().NoError(revokeAtEndpoint(token))
}

// revokeAtEndpoint revokes token through the RFC 7009 endpoint as the suite's client.
func revokeAtEndpoint(token string) error {
	req, err := http.NewRequest(http.MethodPost, testutils.TestServerURL+"/oauth2/revoke",
		strings.NewReader("token="+token))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(clientID, clientSecret)
	resp, err := testutils.GetHTTPClient().Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the revoke endpoint answered %d", resp.StatusCode)
	}
	return nil
}

// settle waits until every event sent before it has reached the receiver, and discards them, so a delivery
// still in flight from an earlier test, such as a second event of an application deletion, is not taken for
// this test's. It revokes a marker token and reads until the marker's SET arrives: the dispatcher sends its
// events one at a time, in order, so every earlier event has arrived by then. It reports a failure without
// stopping the test, since it also runs in cleanups.
func (ts *EventDispatchTestSuite) settle() {
	ts.collectUntilSettled()
}

// collectUntilSettled settles, as settle does, and returns the requests that arrived before the marker.
func (ts *EventDispatchTestSuite) collectUntilSettled() []receivedRequest {
	t := ts.T()
	jti, err := revokeMarker()
	if err != nil {
		t.Errorf("Failed to revoke the settle marker: %v", err)
		return nil
	}
	var earlier []receivedRequest
	deadline := time.After(waitForDelivery)
	for {
		select {
		case request := <-ts.received:
			if carriesJTI(request, jti) {
				return earlier
			}
			earlier = append(earlier, request)
		case <-deadline:
			t.Errorf("The settle marker %s did not reach the receiver", jti)
			return earlier
		}
	}
}

// revokeMarker issues the suite's client a token, revokes it, and returns its jti.
func revokeMarker() (string, error) {
	result, err := testutils.RequestClientCredentialsToken(clientID, clientSecret, "", "")
	if err != nil {
		return "", err
	}
	if result.StatusCode != http.StatusOK || result.Token == nil {
		return "", fmt.Errorf("the token endpoint answered %d", result.StatusCode)
	}
	claims, err := testutils.DecodeJWTPayloadMap(result.Token.AccessToken)
	if err != nil {
		return "", err
	}
	jti, _ := claims["jti"].(string)
	if jti == "" {
		return "", errors.New("the marker token has no jti")
	}
	return jti, revokeAtEndpoint(result.Token.AccessToken)
}

// carriesJTI reports whether the request is a SET with an entry for the token jti.
func carriesJTI(request receivedRequest, jti string) bool {
	claims, err := testutils.DecodeJWTPayloadMap(string(request.body))
	if err != nil {
		return false
	}
	event, _ := claims["events"].(map[string]any)[setEventType].(map[string]any)
	revoked, _ := event["revoked"].([]any)
	for _, raw := range revoked {
		if entry, _ := raw.(map[string]any); entry["format"] == "jwt_id" && entry["jti"] == jti {
			return true
		}
	}
	return false
}

// awaitRequests waits for n requests and returns them by path.
func (ts *EventDispatchTestSuite) awaitRequests(n int) map[string]receivedRequest {
	byPath := make(map[string]receivedRequest, n)
	deadline := time.After(waitForDelivery)
	for len(byPath) < n {
		select {
		case request := <-ts.received:
			byPath[request.path] = request
		case <-deadline:
			ts.FailNowf("timed out", "received %d of %d requests", len(byPath), n)
		}
	}
	return byPath
}

// assertSET checks the generic contract: credentials, media type, a JWS verified with the server's JWKS,
// the SET claims, and an entry matching the revoked token's jti.
func (ts *EventDispatchTestSuite) assertSET(request receivedRequest, tokenClaims map[string]any) {
	ts.Equal(receiverKey, request.header.Get("X-Receiver-Key"))
	ts.Equal("application/secevent+jwt", request.header.Get("Content-Type"))

	header, err := testutils.DecodeJWTHeaderMap(string(request.body))
	ts.Require().NoError(err)
	ts.Equal("secevent+jwt", header["typ"])
	ts.Require().NoError(verifyWithJWKS(string(request.body)), "the SET must verify with the server's JWKS")

	claims, err := testutils.DecodeJWTPayloadMap(string(request.body))
	ts.Require().NoError(err)
	ts.Equal(tokenClaims["iss"], claims["iss"])
	ts.Equal(ts.receiver.URL+"/set", claims["aud"])
	ts.NotEmpty(claims["jti"])
	ts.NotEmpty(claims["txn"])
	ts.NotContains(claims, "exp", "a SET states that an event happened and does not expire")

	var tokenEntry map[string]any
	for _, entry := range ts.setEntries(request) {
		if entry["format"] == "jwt_id" && entry["jti"] == tokenClaims["jti"] {
			tokenEntry = entry
		}
	}
	ts.Require().NotNil(tokenEntry, "the SET has a jwt_id entry for the revoked token")
	ts.NotContains(tokenEntry, "revoked_at", "an explicit revocation is terminal")
	exp, _ := tokenClaims["exp"].(float64)
	ts.GreaterOrEqual(tokenEntry["expires_at"], exp, "the entry outlives the token")
}

// setEntries returns the revoked entries of a SET as a receiver stores them: each with the iss of the SET that
// carried it, since an entry does not repeat it.
func (ts *EventDispatchTestSuite) setEntries(request receivedRequest) []map[string]any {
	claims, err := testutils.DecodeJWTPayloadMap(string(request.body))
	ts.Require().NoError(err)
	events, ok := claims["events"].(map[string]any)
	ts.Require().True(ok)
	event, ok := events[setEventType].(map[string]any)
	ts.Require().True(ok, "the SET carries the token revocation event")
	raw, err := json.Marshal(event["revoked"])
	ts.Require().NoError(err)
	var entries []map[string]any
	ts.Require().NoError(json.Unmarshal(raw, &entries))
	ts.Require().NotEmpty(entries)
	for _, entry := range entries {
		ts.Require().NotContains(entry, "iss", "an entry takes its issuer from the SET")
		entry["iss"] = claims["iss"]
	}
	return entries
}

// formatClaims names the entry fields each format matches, by the token claim of the same name. The scope
// formats are matched apart, in scopeMatches.
var formatClaims = map[string][]string{"jwt_id": {"jti"}, "token_family": {"tfid"}, "subject": {"sub"},
	"client_id": {"client_id"}, "subject_scope": {"sub"}, "subject_scope_tree": {"sub"}, "scope": {}}

// rejects applies the generic contract's receiver rule to a token's claims: an entry rejects a token of its
// issuer whose claims named by the format have the entry's values, issued in the entry's unit when it names
// one, and issued at or before revoked_at when the entry has one.
func rejects(entries []map[string]any, token map[string]any) bool {
	iat, hasIat := token["iat"].(float64)
	for _, entry := range entries {
		format, _ := entry["format"].(string)
		claims, known := formatClaims[format]
		if !known || entry["iss"] != token["iss"] || !claimsMatch(claims, entry, token) ||
			!scopeMatches(format, entry, token) {
			continue
		}
		if ouID, limited := entry["ou_id"]; limited && token["ouId"] != ouID {
			continue
		}
		revokedAt, hasRevokedAt := entry["revoked_at"].(float64)
		if !hasRevokedAt || !hasIat || iat <= revokedAt {
			return true
		}
	}
	return false
}

func claimsMatch(claims []string, entry, token map[string]any) bool {
	for _, claim := range claims {
		if token[claim] == nil || token[claim] != entry[claim] {
			return false
		}
	}
	return true
}

// scopeMatches reports whether a token for the entry's audience carries the entry's scope, or for
// subject_scope_tree a scope at or under it. Other formats match on their claims alone.
func scopeMatches(format string, entry, token map[string]any) bool {
	if format != "subject_scope" && format != "subject_scope_tree" && format != "scope" {
		return true
	}
	if !hasAudience(token["aud"], entry["aud"]) {
		return false
	}
	scope, _ := entry["scope"].(string)
	scopes, _ := token["scope"].(string)
	for _, carried := range strings.Fields(scopes) {
		if carried == scope {
			return true
		}
		if delimiter, _ := entry["scope_delimiter"].(string); format == "subject_scope_tree" &&
			strings.HasPrefix(carried, scope+delimiter) {
			return true
		}
	}
	return false
}

func hasAudience(aud, want any) bool {
	if audiences, ok := aud.([]any); ok {
		for _, audience := range audiences {
			if audience == want {
				return true
			}
		}
		return false
	}
	return aud != nil && aud == want
}

// verifyWithJWKS verifies a JWS against the key the server publishes under its kid.
func verifyWithJWKS(token string) error {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return fmt.Errorf("not a JWS")
	}
	header, err := testutils.DecodeJWTHeaderMap(token)
	if err != nil {
		return err
	}
	resp, err := testutils.GetHTTPClient().Get(testutils.TestServerURL + "/oauth2/jwks")
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	var jwks struct {
		Keys []map[string]any `json:"keys"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&jwks); err != nil {
		return err
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return err
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	for _, published := range jwks.Keys {
		key := make(map[string]string, len(published))
		for name, value := range published {
			if text, ok := value.(string); ok {
				key[name] = text
			}
		}
		if key["kid"] != header["kid"] {
			continue
		}
		switch header["alg"] {
		case "RS256":
			return rsa.VerifyPKCS1v15(rsaKey(key), crypto.SHA256, digest[:], signature)
		case "PS256":
			return rsa.VerifyPSS(rsaKey(key), crypto.SHA256, digest[:], signature, nil)
		case "ES256":
			half := len(signature) / 2
			if !ecdsa.Verify(ecKey(key), digest[:], new(big.Int).SetBytes(signature[:half]),
				new(big.Int).SetBytes(signature[half:])) {
				return fmt.Errorf("invalid ES256 signature")
			}
			return nil
		default:
			return fmt.Errorf("algorithm %v is not handled by this test", header["alg"])
		}
	}
	return fmt.Errorf("no published key has kid %v", header["kid"])
}

func rsaKey(jwk map[string]string) *rsa.PublicKey {
	n, _ := base64.RawURLEncoding.DecodeString(jwk["n"])
	e, _ := base64.RawURLEncoding.DecodeString(jwk["e"])
	return &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
}

func ecKey(jwk map[string]string) *ecdsa.PublicKey {
	x, _ := base64.RawURLEncoding.DecodeString(jwk["x"])
	y, _ := base64.RawURLEncoding.DecodeString(jwk["y"])
	key, _ := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), append(append([]byte{4}, x...), y...))
	return key
}
