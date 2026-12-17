// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package webhookevent

import (
	"context"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
)

const userID = "01900000-0000-7000-8000-000000000042"

type PayloadTestSuite struct {
	suite.Suite
}

func TestPayloadTestSuite(t *testing.T) {
	suite.Run(t, new(PayloadTestSuite))
}

func auditPayload(outcome audit.Outcome, actor audit.Actor, details map[string]string) audit.Payload {
	target := audit.Ref{Type: audit.TargetTypeUser, ID: userID}
	return audit.NewPayload(context.Background(), target, audit.ActionUpdate, outcome).WithActor(actor).
		WithDetails(details)
}

func (s *PayloadTestSuite) TestASucceededUserChangeBecomesAPayloadWithoutAuditData() {
	payload, ok := FromAudit(audit.EventUserCredentialInvalidate, auditPayload(audit.OutcomeSucceeded,
		audit.Actor{Type: audit.ActorTypeUser, ID: "admin-1"},
		map[string]string{audit.DetailCredentialType: "password"}))

	s.True(ok)
	s.Equal(Payload{SubjectType: SubjectTypeUser, SubjectID: userID, Data: map[string]string{
		"subjectType": SubjectTypeUser, "subjectId": userID, "initiatingEntity": "admin",
		"credentialType": "password",
	}}, payload)
	s.Equal(Category, payload.Category())
}

func (s *PayloadTestSuite) TestALockCarriesItsScope() {
	payload, ok := FromAudit(audit.EventUserLock, auditPayload(audit.OutcomeSucceeded,
		audit.Actor{Type: audit.ActorTypeAnonymous}, map[string]string{audit.DetailAuthenticationMethod: "password"}))

	s.True(ok)
	s.Equal("password", payload.Data["scope"])
	s.Equal("policy", payload.Data["initiatingEntity"])
}

func (s *PayloadTestSuite) TestAFailedOrUnlistedChangeIsNotAWebhookEvent() {
	system := audit.Actor{Type: audit.ActorTypeSystem}
	_, ok := FromAudit(audit.EventUserDelete, auditPayload(audit.OutcomeFailed("usr_1003"), system, nil))
	s.False(ok)
	_, ok = FromAudit(audit.EventUserUpdate, auditPayload(audit.OutcomeSucceeded, system, nil))
	s.False(ok)
}

// receiver is a subscriber of the webhook category.
type receiver chan Payload

func (r receiver) Handle(_ context.Context, _ eventbus.Envelope, payload Payload) error {
	r <- payload
	return nil
}

func (s *PayloadTestSuite) TestAttachAddsThePayloadOnlyToAWebhookEvent() {
	ctx := context.Background()
	bus, registry, stopper := eventbus.Initialize()
	defer stopper.Stop()
	received := make(receiver, 2)
	s.Require().NoError(eventbus.Subscribe[Payload](registry, "test", received))
	system := audit.Actor{Type: audit.ActorTypeSystem}

	failed := auditPayload(audit.OutcomeFailed("usr_1003"), system, nil)
	s.Require().NoError(bus.Publish(ctx,
		Attach(eventbus.NewEvent(ctx, audit.EventUserDelete).With(failed), audit.EventUserDelete, failed)))
	succeeded := auditPayload(audit.OutcomeSucceeded, system, nil)
	s.Require().NoError(bus.Publish(ctx,
		Attach(eventbus.NewEvent(ctx, audit.EventUserDelete).With(succeeded), audit.EventUserDelete, succeeded)))

	payload := <-received
	s.Equal(userID, payload.SubjectID)
	s.Empty(received)
}

func (s *PayloadTestSuite) TestInitiatingEntity() {
	cases := []struct {
		name      string
		eventType string
		actor     audit.Actor
		want      string
	}{
		{"the user themselves", audit.EventUserCredentialUpdate,
			audit.Actor{Type: audit.ActorTypeUser, ID: userID}, initiatingEntityUser},
		{"self-registration", audit.EventUserCreate, audit.Actor{Type: audit.ActorTypeAnonymous}, initiatingEntityUser},
		{"another user", audit.EventUserDelete, audit.Actor{Type: audit.ActorTypeUser, ID: "admin-1"},
			initiatingEntityAdmin},
		{"an application", audit.EventUserSuspend, audit.Actor{Type: audit.ActorTypeApplication, ID: "app-1"},
			initiatingEntityAdmin},
		{"a lock after failed attempts", audit.EventUserLock, audit.Actor{Type: audit.ActorTypeAnonymous},
			initiatingEntityPolicy},
		{"the system", audit.EventUserDelete, audit.Actor{Type: audit.ActorTypeSystem}, initiatingEntitySystem},
	}
	for _, c := range cases {
		s.Equal(c.want, initiatingEntity(c.eventType, c.actor, userID), c.name)
	}
}
