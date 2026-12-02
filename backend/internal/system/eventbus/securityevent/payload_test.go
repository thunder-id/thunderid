// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package securityevent

import (
	"context"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/eventbus"
)

type PayloadTestSuite struct {
	suite.Suite
}

func TestPayloadTestSuite(t *testing.T) {
	suite.Run(t, new(PayloadTestSuite))
}

func (s *PayloadTestSuite) TestTokenRevocationIsInTheSecurityCategory() {
	s.Equal(CategorySecurity, TokenRevocation{}.Category())
}

// An entry is complete only with every claim value its kind matches on.
func (s *PayloadTestSuite) TestIsComplete() {
	full := RevocationEntry{JTI: "j", TokenFamily: "f", Subject: "u", ClientID: "c", Audience: "a", Scope: "s",
		ScopeDelimiter: ":"}
	for kind, required := range map[EntryKind][]func(*RevocationEntry){
		EntryKindToken:       {func(e *RevocationEntry) { e.JTI = "" }},
		EntryKindTokenFamily: {func(e *RevocationEntry) { e.TokenFamily = "" }},
		EntryKindSubject:     {func(e *RevocationEntry) { e.Subject = "" }},
		EntryKindClient:      {func(e *RevocationEntry) { e.ClientID = "" }},
		EntryKindScope:       {func(e *RevocationEntry) { e.Audience = "" }, func(e *RevocationEntry) { e.Scope = "" }},
		EntryKindSubjectScope: {func(e *RevocationEntry) { e.Subject = "" },
			func(e *RevocationEntry) { e.Audience = "" }, func(e *RevocationEntry) { e.Scope = "" }},
		EntryKindSubjectScopeSubtree: {func(e *RevocationEntry) { e.Subject = "" },
			func(e *RevocationEntry) { e.Audience = "" }, func(e *RevocationEntry) { e.Scope = "" },
			func(e *RevocationEntry) { e.ScopeDelimiter = "" }},
	} {
		entry := full
		entry.Kind = kind
		s.True(entry.IsComplete(), kind)
		for i, clear := range required {
			missing := entry
			clear(&missing)
			s.False(missing.IsComplete(), "%s without required value %d", kind, i)
		}
	}
	s.False(RevocationEntry{Kind: "unknown", JTI: "j"}.IsComplete())
}

// The event name and payload pass the bus's own checks, so a publisher's event is never refused.
func (s *PayloadTestSuite) TestTokenRevocationEventIsPublishable() {
	bus, registry, stopper := eventbus.Initialize()
	s.T().Cleanup(stopper.Stop)
	received := make(chan TokenRevocation, 1)
	s.Require().NoError(eventbus.Subscribe(registry, "test", subscriberFunc(func(payload TokenRevocation) {
		received <- payload
	})))

	payload := TokenRevocation{TransactionID: "txn-1",
		Entries: []RevocationEntry{{Kind: EntryKindToken, JTI: "jti-1"}}}
	s.Require().NoError(bus.Publish(context.Background(),
		eventbus.NewEvent(context.Background(), EventTokenRevocation).With(payload)))

	s.Equal(payload, <-received)
}

// subscriberFunc adapts a function to eventbus.Subscriber.
type subscriberFunc func(payload TokenRevocation)

func (f subscriberFunc) Handle(_ context.Context, _ eventbus.Envelope, payload TokenRevocation) error {
	f(payload)
	return nil
}
