// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package set

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/dispatch"
	"github.com/thunder-id/thunderid/internal/system/eventbus/securityevent"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/tests/mocks/jose/jwtmock"
)

const (
	testReceiverURL = "https://gw-a.example.com/revocations"
	testEventType   = "urn:thunderid:secevent:token-revocation:v1"
)

type AdapterTestSuite struct {
	suite.Suite
	jwtService *jwtmock.JWTServiceInterfaceMock
	signed     []map[string]interface{}
}

func TestAdapterTestSuite(t *testing.T) {
	suite.Run(t, new(AdapterTestSuite))
}

func (s *AdapterTestSuite) SetupTest() {
	s.jwtService = jwtmock.NewJWTServiceInterfaceMock(s.T())
	s.signed = nil
}

// signsEverything makes the JWT service sign every token, recording its claims.
func (s *AdapterTestSuite) signsEverything() {
	s.jwtService.On("GenerateSecurityEventToken", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			s.signed = append(s.signed, args.Get(1).(map[string]interface{}))
		}).Return("signed.set.token", nil)
}

func (s *AdapterTestSuite) renderer(settings map[string]interface{}) dispatch.RendererInterface {
	r, err := Initialize(s.jwtService).CreateRenderer(
		dispatch.Receiver{DispatcherID: "gw-a", URL: testReceiverURL}, settings)
	s.Require().NoError(err)
	return r
}

func envelope() eventbus.Envelope {
	return eventbus.Envelope{ID: "event-1", Name: securityevent.EventTokenRevocation}
}

// entriesOf returns the entries of the i-th signed SET.
func (s *AdapterTestSuite) entriesOf(i int) []entry {
	events := s.signed[i][claimEvents].(map[string]interface{})
	return events[testEventType].(eventBody).Revoked
}

func (s *AdapterTestSuite) TestRendersTheTokenRevocationEventInTheSecurityCategory() {
	adapter := Initialize(s.jwtService)
	s.Equal("set", adapter.Name())
	s.Equal(map[string]eventbus.Category{securityevent.EventTokenRevocation: securityevent.CategorySecurity},
		adapter.Events())
}

func (s *AdapterTestSuite) TestSettings() {
	adapter := Initialize(s.jwtService)
	receiver := dispatch.Receiver{URL: testReceiverURL}
	for name, tc := range map[string]struct {
		settings map[string]interface{}
		valid    bool
	}{
		"none":            {nil, true},
		"smallest chunk":  {map[string]interface{}{"chunk_size": 1}, true},
		"largest chunk":   {map[string]interface{}{"chunk_size": 1000}, true},
		"chunk too large": {map[string]interface{}{"chunk_size": 1001}, false},
		"negative chunk":  {map[string]interface{}{"chunk_size": -1}, false},
		"zero chunk":      {map[string]interface{}{"chunk_size": 0}, false},
		"unknown key":     {map[string]interface{}{"chunksize": 10}, false},
	} {
		_, err := adapter.CreateRenderer(receiver, tc.settings)
		s.Equal(tc.valid, err == nil, name)
	}
}

// The event type comes from the dispatcher's settings; a value that is not an absolute URI stops the dispatcher.
func (s *AdapterTestSuite) TestEventType() {
	adapter := Initialize(s.jwtService)
	receiver := dispatch.Receiver{URL: testReceiverURL}
	for eventType, valid := range map[string]bool{
		"urn:thunderid:secevent:token-revocation:v1":        true,
		"https://thunderid.dev/secevent/tokens-revoked/v1":  true,
		"tag:thunderid.dev,2026:secevent/tokens-revoked/v1": true,
		"":                        false,
		"token-revocation":        false,
		"/secevent/token-revoked": false,
	} {
		_, err := adapter.CreateRenderer(receiver, map[string]interface{}{"token_revocation_event_type": eventType})
		s.Equal(valid, err == nil, eventType)
	}
}

// A dispatcher that names an event type sends it; one that doesn't sends the default.
func (s *AdapterTestSuite) TestEventTypeNamesTheEvent() {
	s.signsEverything()
	custom := "https://thunderid.dev/secevent/tokens-revoked/v1"
	revocation := securityevent.TokenRevocation{TransactionID: "txn-1", Entries: []securityevent.RevocationEntry{
		{Kind: securityevent.EntryKindToken, JTI: "jti-1", ExpiresAt: time.Unix(1793840430, 0)},
	}}
	adapter := Initialize(s.jwtService)
	receiver := dispatch.Receiver{DispatcherID: "gw-a", URL: testReceiverURL}
	for i, settings := range []map[string]interface{}{nil, {"token_revocation_event_type": custom}} {
		r, err := adapter.CreateRenderer(receiver, settings)
		s.Require().NoError(err)
		_, err = r.Build(context.Background(), envelope(), revocation)
		s.Require().NoError(err)
		events := s.signed[i][claimEvents].(map[string]interface{})
		s.Len(events, 1)
		s.Contains(events, []string{defaultRevocationEventType, custom}[i])
	}
}

// Every entry names its format and the claims it matches, and the organization unit when it is limited to one;
// a boundary entry has revoked_at. An entry missing a claim it needs is left out. A cutoff is rounded down and
// an expiry up.
func (s *AdapterTestSuite) TestWritesOneEntryPerFormat() {
	s.signsEverything()
	cutoff := time.Unix(1793754000, 600_000_000)
	expires := time.Unix(1793840430, 200_000_000)
	api := "https://api.example.com"
	revocation := securityevent.TokenRevocation{TransactionID: "txn-1", Entries: []securityevent.RevocationEntry{
		{Kind: securityevent.EntryKindToken, JTI: "jti-1", Subject: "user-1", ClientID: "client-1", ExpiresAt: expires},
		{Kind: securityevent.EntryKindTokenFamily, TokenFamily: "tfid-1", ExpiresAt: expires},
		{Kind: securityevent.EntryKindSubject, Subject: "user-1", Cutoff: cutoff, ExpiresAt: expires},
		{Kind: securityevent.EntryKindClient, ClientID: "client-1", Cutoff: cutoff, ExpiresAt: expires},
		{Kind: securityevent.EntryKindSubjectScope, Subject: "user-2", Audience: api, Scope: "orders:read",
			Cutoff: cutoff, ExpiresAt: expires},
		{Kind: securityevent.EntryKindSubjectScopeSubtree, Subject: "user-2", Audience: api, Scope: "orders",
			ScopeDelimiter: ":", Cutoff: cutoff, ExpiresAt: expires},
		{Kind: securityevent.EntryKindScope, Audience: api, Scope: "orders:write", Cutoff: cutoff, ExpiresAt: expires},
		{Kind: securityevent.EntryKindSubject, Subject: "user-1", OUID: "ou-a", Cutoff: cutoff, ExpiresAt: expires},
		{Kind: securityevent.EntryKindClient, ClientID: "client-1", OUID: "ou-a", Cutoff: cutoff, ExpiresAt: expires},
		{Kind: securityevent.EntryKindSubjectScope, Subject: "user-2", Audience: api, Scope: "orders:read",
			OUID: "ou-a", Cutoff: cutoff, ExpiresAt: expires},
		{Kind: securityevent.EntryKindToken},
		{Kind: securityevent.EntryKindClient, Cutoff: cutoff, ExpiresAt: expires},
		{Kind: securityevent.EntryKindSubjectScope, Subject: "user-2", Scope: "orders:read", ExpiresAt: expires},
		{Kind: securityevent.EntryKindSubjectScopeSubtree, Subject: "user-2", Audience: api, Scope: "orders",
			ExpiresAt: expires},
		{Kind: securityevent.EntryKindScope, Audience: api, ExpiresAt: expires},
	}}

	requests, err := s.renderer(nil).Build(context.Background(), envelope(), revocation)

	s.Require().NoError(err)
	s.Require().Len(requests, 1)
	s.Equal(dispatch.Request{ContentType: "application/secevent+jwt", Body: []byte("signed.set.token"),
		Key: "event-1/0"}, requests[0])
	s.Equal(testReceiverURL, s.signed[0][claimAudience])
	s.Equal("txn-1", s.signed[0][claimTransaction])
	s.Equal([]entry{
		{Format: "jwt_id", JTI: "jti-1", ExpiresAt: 1793840431},
		{Format: "token_family", TFID: "tfid-1", ExpiresAt: 1793840431},
		{Format: "subject", Sub: "user-1", RevokedAt: 1793754000, ExpiresAt: 1793840431},
		{Format: "client_id", ClientID: "client-1", RevokedAt: 1793754000,
			ExpiresAt: 1793840431},
		{Format: "subject_scope", Sub: "user-2", Aud: api, Scope: "orders:read",
			RevokedAt: 1793754000, ExpiresAt: 1793840431},
		{Format: "subject_scope_tree", Sub: "user-2", Aud: api, Scope: "orders",
			ScopeDelimiter: ":", RevokedAt: 1793754000, ExpiresAt: 1793840431},
		{Format: "scope", Aud: api, Scope: "orders:write", RevokedAt: 1793754000,
			ExpiresAt: 1793840431},
		{Format: "subject", Sub: "user-1", OUID: "ou-a", RevokedAt: 1793754000,
			ExpiresAt: 1793840431},
		{Format: "client_id", ClientID: "client-1", OUID: "ou-a", RevokedAt: 1793754000,
			ExpiresAt: 1793840431},
		{Format: "subject_scope", Sub: "user-2", Aud: api, Scope: "orders:read", OUID: "ou-a",
			RevokedAt: 1793754000, ExpiresAt: 1793840431},
	}, s.entriesOf(0))
}

// The event body is the agreed wire shape.
func (s *AdapterTestSuite) TestEventBodyJSON() {
	body, err := json.Marshal(eventBody{Revoked: []entry{
		{Format: "jwt_id", JTI: "jti-1", ExpiresAt: 200},
		{Format: "client_id", ClientID: "orders-app", RevokedAt: 100, ExpiresAt: 200},
		{Format: "subject_scope_tree", Sub: "user-2", Aud: "orders-api", Scope: "orders",
			ScopeDelimiter: ":", OUID: "ou-a", RevokedAt: 100, ExpiresAt: 200},
	}})

	s.Require().NoError(err)
	s.JSONEq(`{"revoked":[
		{"format":"jwt_id","jti":"jti-1","expires_at":200},
		{"format":"client_id","client_id":"orders-app","revoked_at":100,
		 "expires_at":200},
		{"format":"subject_scope_tree","sub":"user-2","aud":"orders-api",
		 "scope":"orders","scope_delimiter":":","ou_id":"ou-a","revoked_at":100,"expires_at":200}]}`, string(body))
}

// A large change is split into SETs of at most chunk_size entries, all with the same transaction id.
func (s *AdapterTestSuite) TestSplitsIntoChunks() {
	s.signsEverything()
	entries := make([]securityevent.RevocationEntry, 5)
	for i := range entries {
		entries[i] = securityevent.RevocationEntry{Kind: securityevent.EntryKindTokenFamily,
			TokenFamily: string(rune('a' + i)), ExpiresAt: time.Unix(100, 0)}
	}

	requests, err := s.renderer(map[string]interface{}{"chunk_size": 2}).Build(context.Background(),
		envelope(), securityevent.TokenRevocation{TransactionID: "txn-1", Entries: entries})

	s.Require().NoError(err)
	s.Require().Len(requests, 3)
	s.Equal([]string{"event-1/0", "event-1/1", "event-1/2"},
		[]string{requests[0].Key, requests[1].Key, requests[2].Key})
	s.Len(s.entriesOf(0), 2)
	s.Len(s.entriesOf(2), 1)
	for _, claims := range s.signed {
		s.Equal("txn-1", claims[claimTransaction])
	}
}

func (s *AdapterTestSuite) TestNothingExpressibleSendsNothing() {
	requests, err := s.renderer(nil).Build(context.Background(), envelope(), securityevent.TokenRevocation{
		Entries: []securityevent.RevocationEntry{{Kind: securityevent.EntryKindSubject},
			{Kind: securityevent.EntryKindScope, Scope: "orders:write"}, {Kind: "unknown", Subject: "user-1"}}})

	s.NoError(err)
	s.Empty(requests)
}

func (s *AdapterTestSuite) TestASigningFailureIsAnError() {
	s.jwtService.On("GenerateSecurityEventToken", mock.Anything, mock.Anything).
		Return("", &tidcommon.InternalServerError)

	_, err := s.renderer(nil).Build(context.Background(), envelope(), securityevent.TokenRevocation{
		Entries: []securityevent.RevocationEntry{{Kind: securityevent.EntryKindToken, JTI: "jti-1"}}})

	s.ErrorContains(err, "failed to sign")
}

func (s *AdapterTestSuite) TestAnotherPayloadIsAnError() {
	_, err := s.renderer(nil).Build(context.Background(), envelope(), otherPayload{})

	s.ErrorContains(err, "unsupported payload")
}

type otherPayload struct{}

func (otherPayload) Category() eventbus.Category { return securityevent.CategorySecurity }
