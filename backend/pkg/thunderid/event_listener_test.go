// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package thunderid

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/pkg/thunderid/events"
)

type EventListenerTestSuite struct {
	suite.Suite
}

func TestEventListenerTestSuite(t *testing.T) {
	suite.Run(t, new(EventListenerTestSuite))
}

func (s *EventListenerTestSuite) TestToPublicEvent() {
	now := time.Now().UTC()
	env := eventbus.Envelope{ID: "evt-1", Name: "application.create", Time: now, TraceID: "trace-1"}
	payload := audit.NewPayload(security.WithRuntimeContext(context.Background()),
		audit.Ref{Type: "application", ID: "app-1"}, audit.ActionCreate, audit.OutcomeFailed("app_1067")).
		WithDetails(map[string]string{"k": "v"})

	event := toPublicEvent(env, payload)

	s.Equal("evt-1", event.ID)
	s.Equal("application.create", event.Name)
	s.Equal(now, event.Time)
	s.Equal("trace-1", event.TraceID)
	s.Equal(events.Ref{Type: "application", ID: "app-1"}, event.Target)
	s.Equal("create", event.Action)
	s.Equal("failed", event.Result)
	s.Equal("app_1067", event.Reason)
	s.Equal(map[string]string{"k": "v"}, event.Details)
	s.NotEmpty(event.Actor.Type)
}

func (s *EventListenerTestSuite) TestHandlePassesTheConvertedEvent() {
	var got events.Event
	listenerErr := errors.New("listener failed")
	listener := eventListener{listener: func(_ context.Context, e events.Event) error {
		got = e
		return listenerErr
	}}

	err := listener.Handle(context.Background(), eventbus.Envelope{ID: "evt-2", Name: "user.create"},
		audit.NewPayload(context.Background(), audit.Ref{Type: "user", ID: "u-1"}, audit.ActionCreate,
			audit.OutcomeSucceeded))

	s.ErrorIs(err, listenerErr)
	s.Equal("evt-2", got.ID)
	s.Equal("succeeded", got.Result)
	s.Equal(events.Ref{Type: "user", ID: "u-1"}, got.Target)
}

func (s *EventListenerTestSuite) TestSubscribeEventListeners() {
	_, registry, stopper := eventbus.Initialize()
	defer stopper.Stop()
	noop := func(context.Context, events.Event) error { return nil }

	s.NoError(subscribeEventListeners(registry, map[string]events.Listener{"a": noop, "b": noop}))
	s.NoError(subscribeEventListeners(registry, nil))
}

func (s *EventListenerTestSuite) TestSubscribeEventListeners_NilListenerFails() {
	_, registry, stopper := eventbus.Initialize()
	defer stopper.Stop()

	s.Error(subscribeEventListeners(registry, map[string]events.Listener{"nil": nil}))
}
