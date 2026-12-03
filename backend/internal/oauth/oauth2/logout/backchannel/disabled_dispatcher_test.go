// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package backchannel

import (
	"context"

	syscontext "github.com/thunder-id/thunderid/internal/system/context"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
)

// With back-channel logout disabled, no application is asked to sign out, so each application of an ended session is
// audited once as not supported, under the terminating request's trace id, with the deployment as the actor and no
// channel.
func (s *DispatcherTestSuite) TestDisabledDispatcherAuditsEachApplicationAsNotSupported() {
	d := &disabledDispatcher{bus: s.bus}
	d.Start(context.Background())
	defer d.Stop()
	ended := terminated("app-1", "app-1", "app-2")
	ended.Participants[1].OUID = "ou-2"

	d.OnEvent(syscontext.WithTraceID(context.Background(), "trace-1"), ended)

	audits := s.waitForAudits(2)
	s.Require().Len(audits, 2, "each application is audited once, for all its organization units")
	for _, app := range []string{"app-1", "app-2"} {
		e := audits[app]
		s.Equal(audit.EventSessionParticipantNotify, e.name)
		s.Equal("trace-1", e.traceID)
		s.Equal(audit.Ref{Type: audit.TargetTypeSession, ID: "session-1"}, e.payload.Target())
		s.Equal(audit.OutcomeSucceeded, e.payload.Outcome())
		s.Equal(audit.Actor{Type: audit.ActorTypeSystem}, e.payload.Actor())
		s.Equal(map[string]string{"trigger": "sign_out", "participant": app, "notification": "not_supported"},
			e.payload.Details())
	}
}
