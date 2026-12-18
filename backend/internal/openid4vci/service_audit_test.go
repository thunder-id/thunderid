// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vci

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// recordedEvent is one audit event the service published.
type recordedEvent struct {
	name    string
	payload audit.Payload
}

// recordingSink keeps every audit event it is handed, in order.
type recordingSink struct {
	mu     sync.Mutex
	events []recordedEvent
}

func (r *recordingSink) Handle(_ context.Context, env eventbus.Envelope, payload audit.Payload) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, recordedEvent{name: env.Name, payload: payload})
	return nil
}

// newRecordingBus returns an event bus with a sink subscribed the way the binaries subscribe theirs, and a
// function that stops the bus and returns the audit events written, in order.
func newRecordingBus(t *testing.T) (eventbus.EventBusInterface, func() []recordedEvent) {
	bus, registry, stopper := eventbus.Initialize()
	t.Cleanup(stopper.Stop)
	sink := &recordingSink{}
	require.NoError(t, audit.Subscribe(registry, "openid4vci-service-test", sink))
	return bus, func() []recordedEvent {
		stopper.Stop()
		sink.mu.Lock()
		defer sink.mu.Unlock()
		return sink.events
	}
}

type PreAuthorizedOfferAuditTestSuite struct {
	PreAuthorizedOfferTestSuite
}

func TestPreAuthorizedOfferAuditTestSuite(t *testing.T) {
	suite.Run(t, new(PreAuthorizedOfferAuditTestSuite))
}

func (s *PreAuthorizedOfferAuditTestSuite) TestCreatedOfferNamesItsUserAndCredentialsOnly() {
	bus, events := newRecordingBus(s.T())
	s.svc.bus = bus
	s.knownCredential()
	s.knownUser("user-1", true)

	resp, err := s.svc.CreatePreAuthorizedOffer(context.Background(), PreAuthorizedOfferRequest{
		CredentialConfigurationIDs: []string{"pid"}, UserID: "user-1", TxCode: &TxCodeRequest{Length: 6}})
	s.Require().NoError(err)

	got := events()
	s.Require().Len(got, 1)
	s.Equal(audit.EventCredentialOfferCreate, got[0].name)
	p := got[0].payload
	s.Equal(audit.OutcomeSucceeded, p.Outcome())
	s.Equal(audit.Ref{Type: audit.TargetTypeCredentialOffer}, p.Target())
	s.Equal(audit.Ref{Type: audit.TargetTypeUser, ID: "user-1"}, p.Subject())
	s.Equal(map[string]string{audit.DetailCredentialConfigurationIDs: "pid"}, p.Details())

	// Neither the code, the transaction code nor the offer id, each of which redeems the offer, is recorded.
	code, _, _ := s.takeOfferCode(resp.CredentialOffer)
	offerID := resp.CredentialOfferURI[strings.LastIndex(resp.CredentialOfferURI, "%2F")+3:]
	for _, secret := range []string{code, resp.TxCode, offerID} {
		s.NotContains(p.Target().ID+p.Subject().ID+p.Details()[audit.DetailCredentialConfigurationIDs], secret)
	}
}

func (s *PreAuthorizedOfferAuditTestSuite) TestRefusedOfferIsDeniedWithoutItsUser() {
	bus, events := newRecordingBus(s.T())
	s.svc.bus = bus
	s.knownCredential()
	s.users.EXPECT().GetUser(inRuntimeContext, "ghost", false).Return(nil, &tidcommon.ServiceError{Code: "x"})

	_, err := s.svc.CreatePreAuthorizedOffer(context.Background(), PreAuthorizedOfferRequest{
		CredentialConfigurationIDs: []string{"pid"}, UserID: "ghost"})
	s.Require().ErrorIs(err, ErrUnknownOfferUser)

	got := events()
	s.Require().Len(got, 1)
	s.Equal(audit.OutcomeDenied("access_denied"), got[0].payload.Outcome())
	s.Empty(got[0].payload.Subject().ID, "an unchecked user id is not recorded")
	s.Empty(got[0].payload.Details())
}

func (s *PreAuthorizedOfferAuditTestSuite) TestMalformedOfferFails() {
	bus, events := newRecordingBus(s.T())
	s.svc.bus = bus

	_, err := s.svc.CreatePreAuthorizedOffer(context.Background(), PreAuthorizedOfferRequest{UserID: "user-1"})
	s.Require().ErrorIs(err, ErrInvalidRequest)

	got := events()
	s.Require().Len(got, 1)
	s.Equal(audit.OutcomeFailed("invalid_request"), got[0].payload.Outcome())
}
