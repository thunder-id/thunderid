// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package security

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
