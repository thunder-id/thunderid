// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/config"
	syscontext "github.com/thunder-id/thunderid/internal/system/context"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
	"github.com/thunder-id/thunderid/internal/system/eventlistener"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/eventbusmock"
	"github.com/thunder-id/thunderid/tests/mocks/transactionmock"
)

// ServiceAuditTestSuite checks the audit events the service publishes for the sessions it creates and ends, and the
// participants it takes off them.
type ServiceAuditTestSuite struct {
	suite.Suite
}

func TestServiceAuditTestSuite(t *testing.T) {
	suite.Run(t, new(ServiceAuditTestSuite))
}

func (s *ServiceAuditTestSuite) SetupSuite() {
	security.InitDataPlanePermissions("")
}

func (s *ServiceAuditTestSuite) SetupTest() {
	s.Require().NoError(config.InitializeServerRuntime(s.T().TempDir(), &config.Config{}))
}

func (s *ServiceAuditTestSuite) TearDownTest() {
	config.ResetServerRuntime()
}

// auditedEvent is one audit event the service published.
type auditedEvent struct {
	name    string
	payload audit.Payload
}

// newRecordingBus returns an event bus with a sink subscribed the way the binaries subscribe theirs, so an event audit
// refuses never reaches it, and a function that stops the bus and returns the events in order.
func newRecordingBus(t *testing.T) (eventbus.EventBusInterface, func() []auditedEvent) {
	bus, registry, stopper := eventbus.Initialize()
	t.Cleanup(stopper.Stop)
	var (
		mu     sync.Mutex
		events []auditedEvent
	)
	sink := eventbusmock.NewSubscriberMock[audit.Payload](t)
	sink.EXPECT().Handle(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, env eventbus.Envelope, payload audit.Payload) error {
			mu.Lock()
			defer mu.Unlock()
			events = append(events, auditedEvent{name: env.Name, payload: payload})
			return nil
		}).Maybe()
	require.NoError(t, audit.Subscribe(registry, "session-service-test", sink))
	return bus, func() []auditedEvent {
		stopper.Stop()
		mu.Lock()
		defer mu.Unlock()
		return events
	}
}

// newAuditedService builds the service over fresh mocks, auditing on a recording bus, with a revoker whose revoked
// families OAuth refuses.
func (s *ServiceAuditTestSuite) newAuditedService() (*service, *serviceMocks, func() []auditedEvent) {
	bus, events := newRecordingBus(s.T())
	m := &serviceMocks{
		store: newSessionStoreMock(s.T()),
		tx:    transactionmock.NewTransactionerMock(s.T()),
	}
	revoker := NewCriteriaRevokerMock(s.T())
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, mock.Anything).Return(nil).Maybe()
	svc := &service{
		store:            m.store,
		resolver:         newResolver(m.store, defaultTimeouts(s.T())),
		transactioner:    m.tx,
		criteriaRevoker:  revoker,
		familiesEnforced: true,
		terminationTopic: eventlistener.NewTopic[TerminatedSession]("test"),
		timeouts:         defaultTimeouts(s.T()),
		bus:              bus,
		logger:           log.GetLogger(),
	}
	return svc, m, events
}

// carriesNone asserts the event names none of the values, such as the session's handle, its device data or a token
// family, in its target, subject, actor or details.
func (s *ServiceAuditTestSuite) carriesNone(e auditedEvent, values ...string) {
	details := e.payload.Details()
	fields := make([]string, 0, 3+len(details))
	fields = append(fields, e.payload.Target().ID, e.payload.Subject().ID, e.payload.Actor().ID)
	for _, detail := range details {
		fields = append(fields, detail)
	}
	for _, field := range fields {
		for _, value := range values {
			s.NotContains(field, value, e.name)
		}
	}
}

// A direct session is audited as created by the subject who signed in, with the application it signed in to.
func (s *ServiceAuditTestSuite) TestCreateDirectAuditsTheSessionItRecords() {
	for _, tc := range []struct {
		name     string
		category providers.EntityCategory
		actor    audit.Actor
		subject  audit.Ref
	}{
		{"a user", providers.EntityCategoryUser, audit.Actor{Type: audit.ActorTypeUser, ID: "user-1"},
			audit.Ref{Type: audit.TargetTypeUser, ID: "user-1"}},
		{"an agent", providers.EntityCategoryAgent, audit.Actor{Type: audit.ActorTypeAgent, ID: "user-1"},
			audit.Ref{Type: audit.TargetTypeAgent, ID: "user-1"}},
		{"a subject of no known kind", "", audit.Actor{Type: audit.ActorTypeAnonymous}, audit.Ref{}},
	} {
		s.Run(tc.name, func() {
			svc, m, events := s.newAuditedService()
			runTx(m)
			m.store.EXPECT().Create(mock.Anything, mock.Anything).Return(true, nil)
			m.store.EXPECT().Record(mock.Anything, mock.Anything).Return("tfid-1", nil)

			s.Require().NoError(svc.CreateDirect(context.Background(), CreateDirectInput{
				SessionID: "sess-1", SubjectID: "user-1", SubjectCategory: tc.category, FlowID: "flow-1",
				AppID: "app-1", TokenFamilyID: "tfid-1",
				ClientInfo: ClientInfo{IP: "203.0.113.10", UserAgent: "Mozilla/5.0 (Macintosh)"},
			}))

			published := events()
			s.Require().Len(published, 1)
			got := published[0]
			s.Equal(audit.EventSessionCreate, got.name)
			s.Equal(audit.Ref{Type: audit.TargetTypeSession, ID: "sess-1"}, got.payload.Target())
			s.Equal(audit.ActionCreate, got.payload.Action())
			s.Equal(audit.OutcomeSucceeded, got.payload.Outcome())
			s.Equal(tc.actor, got.payload.Actor())
			s.Equal(tc.subject, got.payload.Subject())
			s.Equal(map[string]string{"session_type": "DIRECT", "participant": "app-1"}, got.payload.Details())
			s.carriesNone(got, "203.0.113.10", "Mozilla/5.0", "tfid-1")
		})
	}
}

// An SSO session is audited once, when a save establishes it. A save into a session that exists creates none.
func (s *ServiceAuditTestSuite) TestSaveCheckpointAuditsOnlyTheSessionItEstablishes() {
	s.Run("established", func() {
		svc, m, events := s.newAuditedService()
		var created *Session
		m.store.EXPECT().GetByExecutionID(mock.Anything, mock.Anything).RunAndReturn(
			func(context.Context, string) (*Session, error) { return created, nil })
		m.store.EXPECT().Create(mock.Anything, mock.Anything).RunAndReturn(
			func(_ context.Context, sess Session) (bool, error) { created = &sess; return true, nil })
		runTx(m)
		expectSessionLocked(m)
		m.store.EXPECT().CreateContext(mock.Anything, mock.Anything).Return(nil)
		m.store.EXPECT().Record(mock.Anything, mock.Anything).Return("", nil)
		in := saveInput()
		in.SubjectCategory = providers.EntityCategoryUser

		_, err := svc.SaveCheckpoint(context.Background(), in)
		s.Require().NoError(err)

		published := events()
		s.Require().Len(published, 1)
		got := published[0]
		s.Equal(audit.EventSessionCreate, got.name)
		s.Equal(audit.Ref{Type: audit.TargetTypeSession, ID: created.SessionID}, got.payload.Target())
		s.Equal(audit.Ref{Type: audit.TargetTypeUser, ID: "user-1"}, got.payload.Subject())
		s.Equal(map[string]string{"session_type": "SSO", "participant": "app-123"}, got.payload.Details())
		s.carriesNone(got, created.HandleID, "203.0.113.10", "Mozilla/5.0", "alice@example.com")
	})
	s.Run("established, and its checkpoint fails", func() {
		// The session is stored before the checkpoint, and a retry would join it, so its creation is still audited,
		// without the application the failed transaction didn't record.
		svc, m, events := s.newAuditedService()
		var created *Session
		m.store.EXPECT().GetByExecutionID(mock.Anything, mock.Anything).RunAndReturn(
			func(context.Context, string) (*Session, error) { return created, nil })
		m.store.EXPECT().Create(mock.Anything, mock.Anything).RunAndReturn(
			func(_ context.Context, sess Session) (bool, error) { created = &sess; return true, nil })
		runTx(m)
		expectSessionLocked(m)
		m.store.EXPECT().CreateContext(mock.Anything, mock.Anything).Return(errors.New("db down"))
		in := saveInput()
		in.SubjectCategory = providers.EntityCategoryUser

		_, err := svc.SaveCheckpoint(context.Background(), in)
		s.Require().ErrorContains(err, "db down")

		published := events()
		s.Require().Len(published, 1)
		s.Equal(audit.EventSessionCreate, published[0].name)
		s.Equal(audit.Ref{Type: audit.TargetTypeSession, ID: created.SessionID}, published[0].payload.Target())
		s.Equal(map[string]string{"session_type": "SSO"}, published[0].payload.Details())
	})
	s.Run("established, when a read back would fail", func() {
		// The insert reports its own row, so no read after it can lose the session's creation.
		svc, m, events := s.newAuditedService()
		m.store.EXPECT().GetByExecutionID(mock.Anything, mock.Anything).Return(nil, nil).Once()
		m.store.EXPECT().GetByExecutionID(mock.Anything, mock.Anything).Return(nil, errors.New("db down")).Maybe()
		var created *Session
		m.store.EXPECT().Create(mock.Anything, mock.Anything).RunAndReturn(
			func(_ context.Context, sess Session) (bool, error) { created = &sess; return true, nil })
		runTx(m)
		expectSessionLocked(m)
		m.store.EXPECT().CreateContext(mock.Anything, mock.Anything).Return(nil)
		m.store.EXPECT().Record(mock.Anything, mock.Anything).Return("", nil)

		res, err := svc.SaveCheckpoint(context.Background(), saveInput())
		s.Require().NoError(err)

		s.Equal(created.SessionID, res.SessionID)
		published := events()
		s.Require().Len(published, 1)
		s.Equal(audit.EventSessionCreate, published[0].name)
	})
	s.Run("lost the race to establish", func() {
		// A concurrent join of the same execution inserted first, so this call joins that session and audits nothing.
		svc, m, events := s.newAuditedService()
		racer := liveStoreSession()
		m.store.EXPECT().GetByExecutionID(mock.Anything, mock.Anything).Return(nil, nil).Once()
		m.store.EXPECT().Create(mock.Anything, mock.Anything).Return(false, nil)
		m.store.EXPECT().GetByExecutionID(mock.Anything, mock.Anything).Return(racer, nil).Once()
		m.store.EXPECT().TouchAuthenticatedAt(mock.Anything, racer.SessionID, mock.Anything, mock.Anything,
			mock.Anything).Return(nil)
		runTx(m)
		expectSessionLocked(m)
		m.store.EXPECT().CreateContext(mock.Anything, mock.Anything).Return(nil)
		m.store.EXPECT().Record(mock.Anything, mock.Anything).Return("", nil)

		res, err := svc.SaveCheckpoint(context.Background(), saveInput())
		s.Require().NoError(err)

		s.Equal(racer.SessionID, res.SessionID)
		s.Empty(events())
	})
	s.Run("lost the race to another subject's session", func() {
		// A concurrent save of the same execution established it for someone else, so this save is declined.
		svc, m, events := s.newAuditedService()
		racer := liveStoreSession()
		racer.SubjectID = "user-other"
		m.store.EXPECT().GetByExecutionID(mock.Anything, mock.Anything).Return(nil, nil).Once()
		m.store.EXPECT().Create(mock.Anything, mock.Anything).Return(false, nil)
		m.store.EXPECT().GetByExecutionID(mock.Anything, mock.Anything).Return(racer, nil).Once()

		res, err := svc.SaveCheckpoint(context.Background(), saveInput())
		s.Require().NoError(err)

		s.Equal(SaveCheckpointResult{Skipped: true}, res)
		s.Empty(events())
		m.store.AssertNotCalled(s.T(), "CreateContext", mock.Anything, mock.Anything)
	})
	s.Run("joined", func() {
		svc, m, events := s.newAuditedService()
		m.store.EXPECT().GetByHandle(mock.Anything, testHandle).Return(liveStoreSession(), nil)
		m.store.EXPECT().TouchAuthenticatedAt(mock.Anything, "sess-1", mock.Anything, mock.Anything, mock.Anything).
			Return(nil)
		runTx(m)
		expectSessionLocked(m)
		m.store.EXPECT().CreateContext(mock.Anything, mock.Anything).Return(nil)
		m.store.EXPECT().Record(mock.Anything, mock.Anything).Return("", nil)
		in := saveInput()
		in.HandleHint = testHandle

		_, err := svc.SaveCheckpoint(context.Background(), in)
		s.Require().NoError(err)

		s.Empty(events())
	})
}

// A sign-out audits the end of the session once for each participant, with what ending it did to the participant's
// grants: revoked for one that held a family, none held for one that held none. An unauthenticated sign-out names
// no actor.
func (s *ServiceAuditTestSuite) TestTerminateAuditsEachParticipant() {
	svc, m, events := s.newAuditedService()
	sess := liveStoreSession()
	sess.Properties = SessionProperties{UserAgent: "Mozilla/5.0 (Macintosh)", CreationIP: "203.0.113.10",
		LastActiveIP: "203.0.113.11"}
	m.store.EXPECT().GetByHandle(mock.Anything, testHandle).Return(sess, nil)
	runTx(m)
	expectDeleted(m, "sess-1",
		Participant{SessionID: "sess-1", AppID: "app-1", OUID: "ou-1", TokenFamilyID: "tfid-a"},
		Participant{SessionID: "sess-1", AppID: "app-2"})

	_, err := svc.Terminate(context.Background(), testHandle, "flow-1")
	s.Require().NoError(err)

	published := events()
	s.Require().Len(published, 2)
	for _, e := range published {
		s.Equal(audit.EventSessionTerminate, e.name)
		s.Equal(audit.Ref{Type: audit.TargetTypeSession, ID: "sess-1"}, e.payload.Target())
		s.Equal(audit.ActionTerminate, e.payload.Action())
		s.Equal(audit.OutcomeSucceeded, e.payload.Outcome())
		s.Equal(audit.Actor{Type: audit.ActorTypeAnonymous}, e.payload.Actor())
		s.carriesNone(e, testHandle, "Mozilla/5.0", "203.0.113.10", "203.0.113.11", "tfid-a")
	}
	s.Equal(map[string]string{"trigger": "sign_out", "participant": "app-1", "participant_ou": "ou-1",
		"credentials": "revoked"}, published[0].payload.Details())
	s.Equal(map[string]string{"trigger": "sign_out", "participant": "app-2", "credentials": "none_held"},
		published[1].payload.Details())
}

// A participant with no application, as a sign-in with none records, adds nothing to an event's details.
func (s *ServiceAuditTestSuite) TestAParticipantWithoutAnApplicationAddsNoDetails() {
	details := map[string]string{audit.DetailTrigger: "sign_out"}

	addParticipantDetails(details, Participant{SessionID: "sess-1", OUID: "ou-1"})

	s.Equal(map[string]string{audit.DetailTrigger: "sign_out"}, details)
}

// A sign-out comes from the session's own device, so its request's client, which the audit trail records for other
// events, is left out of the session's events.
func (s *ServiceAuditTestSuite) TestSessionEventsRecordNoClient() {
	svc, m, events := s.newAuditedService()
	m.store.EXPECT().GetByHandle(mock.Anything, testHandle).Return(liveStoreSession(), nil)
	runTx(m)
	expectDeleted(m, "sess-1", Participant{SessionID: "sess-1", AppID: "app-1", TokenFamilyID: "tfid-a"})
	ctx := syscontext.WithClient(context.Background(), "203.0.113.50", "Mozilla/5.0 (iPhone)")

	_, err := svc.Terminate(ctx, testHandle, "flow-1")
	s.Require().NoError(err)

	published := events()
	s.Require().Len(published, 1)
	s.Equal(audit.Client{}, published[0].payload.Client())
}

// While OAuth doesn't refuse a revoked family's tokens, no participant's grants are reported as revoked.
func (s *ServiceAuditTestSuite) TestTerminationReportsNoGrantRevokedWhileFamiliesAreNotEnforced() {
	svc, m, events := s.newAuditedService()
	svc.familiesEnforced = false
	m.store.EXPECT().GetByHandle(mock.Anything, testHandle).Return(liveStoreSession(), nil)
	runTx(m)
	expectDeleted(m, "sess-1", Participant{SessionID: "sess-1", AppID: "app-1", TokenFamilyID: "tfid-a"})

	_, err := svc.Terminate(context.Background(), testHandle, "flow-1")
	s.Require().NoError(err)

	published := events()
	s.Require().Len(published, 1)
	s.Equal("none_held", published[0].payload.Details()[audit.DetailCredentials])
}

// A revocation through the session management API names the administrator who made it.
func (s *ServiceAuditTestSuite) TestRevokeSessionNamesTheAdministrator() {
	svc, m, events := s.newAuditedService()
	m.store.EXPECT().GetByID(mock.Anything, "sess-1").Return(liveStoreSession(), nil)
	runTx(m)
	expectDeleted(m, "sess-1", Participant{SessionID: "sess-1", AppID: "app-1", TokenFamilyID: "tfid-a"})

	_, err := svc.revokeSession(adminContext(""), "sess-1", "", nil)
	s.Require().NoError(err)

	published := events()
	s.Require().Len(published, 1)
	s.Equal(audit.Actor{Type: audit.ActorTypeUser, ID: "admin-1"}, published[0].payload.Actor())
	s.Equal(map[string]string{"trigger": "session_revocation", "participant": "app-1", "credentials": "revoked"},
		published[0].payload.Details())
}

// A session that had no participant is audited as ended once, naming no participant.
func (s *ServiceAuditTestSuite) TestASessionWithoutParticipantsIsAuditedOnce() {
	svc, m, events := s.newAuditedService()
	m.store.EXPECT().GetByID(mock.Anything, "sess-1").Return(liveStoreSession(), nil)
	runTx(m)
	expectDeleted(m, "sess-1")

	_, err := svc.revokeSession(adminContext(""), "sess-1", "", nil)
	s.Require().NoError(err)

	published := events()
	s.Require().Len(published, 1)
	s.Equal(audit.EventSessionTerminate, published[0].name)
	s.Equal(map[string]string{"trigger": "session_revocation"}, published[0].payload.Details())
}

// Ending all of a subject's sessions audits the ones that were live. One that expiry had already ended is deleted
// without an event, as it is without a notification.
func (s *ServiceAuditTestSuite) TestTerminateBySubjectAuditsOnlyTheLiveSessions() {
	svc, m, events := s.newAuditedService()
	expired := Session{SessionID: "sess-old", SubjectID: "user-1", State: StateActive,
		IdleExpiresAt: time.Now().Add(-time.Minute)}
	m.store.EXPECT().ListBySubject(mock.Anything, "user-1").Return([]Session{ssoSession("sess-1"), expired}, nil)
	runTx(m)
	expectLocked(m, ssoSession("sess-1"), expired)
	expectDeleted(m, "sess-1", Participant{SessionID: "sess-1", AppID: "app-1", TokenFamilyID: "tfid-a"})
	expectDeleted(m, "sess-old", Participant{SessionID: "sess-old", AppID: "app-1", TokenFamilyID: "tfid-b"})

	s.Require().NoError(svc.TerminateBySubject(context.Background(), "user-1"))

	published := events()
	s.Require().Len(published, 1)
	s.Equal(audit.Ref{Type: audit.TargetTypeSession, ID: "sess-1"}, published[0].payload.Target())
	s.Equal(map[string]string{"trigger": "subject_revocation", "participant": "app-1", "credentials": "revoked"},
		published[0].payload.Details())
}

// Detaching an application audits its removal from each session, and the end of each session it was the last
// participant of.
func (s *ServiceAuditTestSuite) TestDetachApplicationAuditsEachRemovalAndEachSessionItEnds() {
	svc, m, events := s.newAuditedService()
	m.store.EXPECT().ListByAppID(mock.Anything, "app-1").Return([]Participant{
		{SessionID: "sess-shared", AppID: "app-1", TokenFamilyID: "tfid-a"},
		{SessionID: "sess-alone", AppID: "app-1", OUID: "ou-1", TokenFamilyID: "tfid-b"},
	}, nil)
	runTx(m)
	m.store.EXPECT().LockSessionForDelete(mock.Anything, "sess-shared").
		Return(&Session{SessionID: "sess-shared", Type: TypeSSO, SubjectID: "user-1"}, nil)
	m.store.EXPECT().ListBySessionID(mock.Anything, "sess-shared").Return([]Participant{
		{SessionID: "sess-shared", AppID: "app-1", TokenFamilyID: "tfid-a"},
		{SessionID: "sess-shared", AppID: "app-2"},
	}, nil)
	m.store.EXPECT().DeleteParticipant(mock.Anything, "sess-shared", "app-1", "").
		Return([]Participant{{SessionID: "sess-shared", AppID: "app-1", TokenFamilyID: "tfid-a"}}, nil)
	m.store.EXPECT().LockSessionForDelete(mock.Anything, "sess-alone").
		Return(&Session{SessionID: "sess-alone", Type: TypeSSO, SubjectID: "user-1"}, nil)
	m.store.EXPECT().ListBySessionID(mock.Anything, "sess-alone").Return([]Participant{
		{SessionID: "sess-alone", AppID: "app-1", OUID: "ou-1", TokenFamilyID: "tfid-b"},
	}, nil)
	m.store.EXPECT().DeleteParticipant(mock.Anything, "sess-alone", "app-1", "ou-1").
		Return([]Participant{{SessionID: "sess-alone", AppID: "app-1", OUID: "ou-1", TokenFamilyID: "tfid-b"}}, nil)
	expectDeleted(m, "sess-alone")

	s.Require().NoError(svc.DetachApplication(adminContext(""), "app-1", TerminationReasonApplicationRemoved))

	published := events()
	s.Require().Len(published, 3)
	for _, e := range published {
		s.Equal(audit.Actor{Type: audit.ActorTypeUser, ID: "admin-1"}, e.payload.Actor())
		s.carriesNone(e, "tfid-a", "tfid-b")
	}
	s.Equal(audit.EventSessionParticipantRemove, published[0].name)
	s.Equal(audit.Ref{Type: audit.TargetTypeSession, ID: "sess-shared"}, published[0].payload.Target())
	s.Equal(audit.ActionRemove, published[0].payload.Action())
	s.Equal(map[string]string{"trigger": "application_removed", "participant": "app-1", "credentials": "revoked"},
		published[0].payload.Details())
	s.Equal(audit.EventSessionParticipantRemove, published[1].name)
	s.Equal(audit.Ref{Type: audit.TargetTypeSession, ID: "sess-alone"}, published[1].payload.Target())
	s.Equal(map[string]string{"trigger": "application_removed", "participant": "app-1", "participant_ou": "ou-1",
		"credentials": "revoked"}, published[1].payload.Details())
	s.Equal(audit.EventSessionTerminate, published[2].name)
	s.Equal(audit.Ref{Type: audit.TargetTypeSession, ID: "sess-alone"}, published[2].payload.Target())
	s.Equal(map[string]string{"trigger": "application_removed"}, published[2].payload.Details())
}

// Detaching an application from a session that expiry had already ended audits nothing, as expiry writes nothing.
func (s *ServiceAuditTestSuite) TestDetachApplicationAuditsNothingForAnExpiredSession() {
	svc, m, events := s.newAuditedService()
	m.store.EXPECT().ListByAppID(mock.Anything, "app-1").Return([]Participant{
		{SessionID: "sess-old", AppID: "app-1", TokenFamilyID: "tfid-a"},
	}, nil)
	runTx(m)
	m.store.EXPECT().LockSessionForDelete(mock.Anything, "sess-old").Return(&Session{SessionID: "sess-old",
		SubjectID: "user-1", AbsoluteExpiresAt: time.Now().Add(-time.Minute)}, nil)
	m.store.EXPECT().ListBySessionID(mock.Anything, "sess-old").
		Return([]Participant{{SessionID: "sess-old", AppID: "app-1", TokenFamilyID: "tfid-a"}}, nil)
	m.store.EXPECT().DeleteParticipant(mock.Anything, "sess-old", "app-1", "").
		Return([]Participant{{SessionID: "sess-old", AppID: "app-1", TokenFamilyID: "tfid-a"}}, nil)
	expectDeleted(m, "sess-old")

	s.Require().NoError(svc.DetachApplication(adminContext(""), "app-1", TerminationReasonApplicationRemoved))

	s.Empty(events())
}

// A suspended application's removal from a session that continues is audited with its own trigger.
func (s *ServiceAuditTestSuite) TestDetachingASuspendedApplicationAuditsItsRemoval() {
	svc, m, events := s.newAuditedService()
	m.store.EXPECT().ListByAppID(mock.Anything, "app-1").Return([]Participant{
		{SessionID: "sess-shared", AppID: "app-1", TokenFamilyID: "tfid-a"},
	}, nil)
	runTx(m)
	m.store.EXPECT().LockSessionForDelete(mock.Anything, "sess-shared").
		Return(&Session{SessionID: "sess-shared", Type: TypeSSO, SubjectID: "user-1"}, nil)
	m.store.EXPECT().ListBySessionID(mock.Anything, "sess-shared").Return([]Participant{
		{SessionID: "sess-shared", AppID: "app-1", TokenFamilyID: "tfid-a"},
		{SessionID: "sess-shared", AppID: "app-2"},
	}, nil)
	m.store.EXPECT().DeleteParticipant(mock.Anything, "sess-shared", "app-1", "").
		Return([]Participant{{SessionID: "sess-shared", AppID: "app-1", TokenFamilyID: "tfid-a"}}, nil)

	s.Require().NoError(svc.DetachApplication(adminContext(""), "app-1", TerminationReasonApplicationSuspended))

	published := events()
	s.Require().Len(published, 1)
	s.Equal(audit.EventSessionParticipantRemove, published[0].name)
	s.Equal(map[string]string{"trigger": "application_suspended", "participant": "app-1", "credentials": "revoked"},
		published[0].payload.Details())
}

// Revoking a direct session's last grant audits the participant's removal and the end of the session, naming the
// client that revoked it. An SSO session only loses the participant.
func (s *ServiceAuditTestSuite) TestRemoveParticipantAuditsTheRemovalAndTheSessionItEnds() {
	client := audit.Actor{Type: audit.ActorTypeApplication, ID: "app-1"}
	removed := Participant{SessionID: "sess-1", AppID: "app-1", TokenFamilyID: "tfid-a"}
	for _, tc := range []struct {
		name        string
		sessionType Type
		want        []string
	}{
		{"direct", TypeDirect, []string{audit.EventSessionParticipantRemove, audit.EventSessionTerminate}},
		{"sso", TypeSSO, []string{audit.EventSessionParticipantRemove}},
	} {
		s.Run(tc.name, func() {
			svc, m, events := s.newAuditedService()
			m.store.EXPECT().GetParticipantByTokenFamily(mock.Anything, "tfid-a").Return(&removed, nil)
			runTx(m)
			m.store.EXPECT().LockSessionForDelete(mock.Anything, "sess-1").
				Return(&Session{SessionID: "sess-1", Type: tc.sessionType, SubjectID: "user-1"}, nil)
			m.store.EXPECT().DeleteParticipantByTokenFamily(mock.Anything, "sess-1", "tfid-a").
				Return([]Participant{removed}, nil)
			if tc.sessionType == TypeDirect {
				m.store.EXPECT().ListBySessionID(mock.Anything, "sess-1").Return(nil, nil)
				expectDeleted(m, "sess-1")
			}

			s.Require().NoError(svc.RemoveParticipant(context.Background(), "tfid-a", "app-1", client))

			published := events()
			s.Require().Len(published, len(tc.want))
			for i, e := range published {
				s.Equal(tc.want[i], e.name)
				s.Equal(audit.Ref{Type: audit.TargetTypeSession, ID: "sess-1"}, e.payload.Target())
				s.Equal(client, e.payload.Actor())
				s.carriesNone(e, "tfid-a")
			}
			s.Equal(map[string]string{"trigger": "grant_revoked", "participant": "app-1", "credentials": "revoked"},
				published[0].payload.Details())
			if tc.sessionType == TypeDirect {
				s.Equal(map[string]string{"trigger": "grant_revoked"}, published[1].payload.Details())
			}
		})
	}
}

// Revoking the last grant of a direct session that expiry had already ended audits nothing, as expiry writes nothing.
func (s *ServiceAuditTestSuite) TestRemoveParticipantAuditsNothingForAnExpiredSession() {
	svc, m, events := s.newAuditedService()
	removed := Participant{SessionID: "sess-old", AppID: "app-1", TokenFamilyID: "tfid-a"}
	m.store.EXPECT().GetParticipantByTokenFamily(mock.Anything, "tfid-a").Return(&removed, nil)
	runTx(m)
	m.store.EXPECT().LockSessionForDelete(mock.Anything, "sess-old").Return(&Session{SessionID: "sess-old",
		Type: TypeDirect, SubjectID: "user-1", IdleExpiresAt: time.Now().Add(-time.Minute)}, nil)
	m.store.EXPECT().DeleteParticipantByTokenFamily(mock.Anything, "sess-old", "tfid-a").
		Return([]Participant{removed}, nil)
	m.store.EXPECT().ListBySessionID(mock.Anything, "sess-old").Return(nil, nil)
	expectDeleted(m, "sess-old")

	s.Require().NoError(svc.RemoveParticipant(context.Background(), "tfid-a", "app-1",
		audit.Actor{Type: audit.ActorTypeApplication, ID: "app-1"}))

	s.Empty(events())
}
