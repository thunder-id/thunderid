// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	"github.com/thunder-id/thunderid/internal/entity"
	"github.com/thunder-id/thunderid/internal/entitytype"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
	"github.com/thunder-id/thunderid/internal/system/eventlistener"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/security"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/actorprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/entitymock"
	"github.com/thunder-id/thunderid/tests/mocks/entitytypemock"
	"github.com/thunder-id/thunderid/tests/mocks/eventbusmock"
	"github.com/thunder-id/thunderid/tests/mocks/transactionmock"
)

// testOtherFlowID is a flow other than the one under test, used to assert that a session grouped
// under a different flow is never reused.
const testOtherFlowID = "other-flow"

// testHandle is the session handle the suite's fixtures are keyed by.
const testHandle = "handle-abc"

// testTokenFamilyID is the token family the baseline load input offers for its grant.
const testTokenFamilyID = "tfid-1"

// testNewTokenFamilyID is the token family a save offers for a grant joining an existing session.
const testNewTokenFamilyID = "tfid-new"

type ServiceTestSuite struct {
	suite.Suite
}

func TestServiceTestSuite(t *testing.T) {
	suite.Run(t, new(ServiceTestSuite))
}

func (suite *ServiceTestSuite) SetupSuite() {
	security.InitDataPlanePermissions("")
}

func (suite *ServiceTestSuite) SetupTest() {
	suite.Require().NoError(config.InitializeServerRuntime(suite.T().TempDir(), &config.Config{}))
}

func (suite *ServiceTestSuite) TearDownTest() {
	config.ResetServerRuntime()
}

// serviceMocks bundles the generated mocks a service test wires together. The one
// store mock backs every persistence operation (sessions, contexts, participants) since the service
// depends on the single sessionStore interface.
type consentCriteriaRevokerAdapter struct {
	CriteriaRevoker
	revokeConsent func(context.Context, string, time.Duration) error
}

func (a consentCriteriaRevokerAdapter) RevokeConsentID(ctx context.Context, consentID string, tokenLifetime time.Duration) error {
	return a.revokeConsent(ctx, consentID, tokenLifetime)
}

type consentSessionStoreAdapter struct {
	sessionStore
	sessions []Session
	err      error
}

func (a consentSessionStoreAdapter) ListByConsentID(context.Context, string) ([]Session, error) {
	return a.sessions, a.err
}

type serviceMocks struct {
	store       *sessionStoreMock
	tx          *transactionmock.TransactionerMock
	entities    *entitymock.EntityServiceInterfaceMock
	entityTypes *entitytypemock.EntityTypeServiceInterfaceMock
	apps        *applicationProviderMock
	actors      *actorprovidermock.ActorProviderMock
}

func (suite *ServiceTestSuite) newService() (*service, *serviceMocks) {
	m := &serviceMocks{
		store:       newSessionStoreMock(suite.T()),
		tx:          transactionmock.NewTransactionerMock(suite.T()),
		entities:    entitymock.NewEntityServiceInterfaceMock(suite.T()),
		entityTypes: entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T()),
		apps:        newApplicationProviderMock(suite.T()),
		actors:      actorprovidermock.NewActorProviderMock(suite.T()),
	}
	svc := &service{
		store:            m.store,
		resolver:         newResolver(m.store, defaultTimeouts(suite.T())),
		transactioner:    m.tx,
		terminationTopic: eventlistener.NewTopic[TerminatedSession]("test"),
		timeouts:         defaultTimeouts(suite.T()),
		entities:         m.entities,
		entityTypes:      m.entityTypes,
		apps:             m.apps,
		actors:           m.actors,
		bus:              newDiscardingBus(suite.T()),
		logger:           log.GetLogger(),
	}
	return svc, m
}

// newDiscardingBus returns an event bus that accepts and drops every event, for a test the audit events do not
// matter to. A test of what the service audits uses newRecordingBus.
func newDiscardingBus(t *testing.T) eventbus.EventBusInterface {
	bus := eventbusmock.NewEventBusInterfaceMock(t)
	bus.EXPECT().Publish(mock.Anything, mock.Anything).Return(nil).Maybe()
	return bus
}

// defaultTimeouts returns a timeouts source that reads the built-in defaults. Most cases never reach
// the timeouts, so it need not be read; a case about them uses readTimeouts.
func defaultTimeouts(t *testing.T) timeoutsSource {
	source := newTimeoutsSourceMock(t)
	source.EXPECT().current(mock.Anything).Return(newTimeouts(Config{}, deploymentLimits{})).Maybe()
	return source
}

// readTimeouts returns a timeouts source with the built-in defaults that the case must read once.
func readTimeouts(t *testing.T) timeoutsSource {
	source := newTimeoutsSourceMock(t)
	source.EXPECT().current(mock.Anything).Return(newTimeouts(Config{}, deploymentLimits{})).Once()
	return source
}

// readTimeoutsTwice covers operations that read the same immutable timeout snapshot before and during session creation.
func readTimeoutsTwice(t *testing.T) timeoutsSource {
	source := newTimeoutsSourceMock(t)
	source.EXPECT().current(mock.Anything).Return(newTimeouts(Config{}, deploymentLimits{})).Twice()
	return source
}

// runTx makes the transaction mock execute the callback it is handed (commit-on-success semantics).
func runTx(m *serviceMocks) {
	m.tx.EXPECT().Transact(mock.Anything, mock.Anything).RunAndReturn(
		func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) })
}

// expectSessionLocked makes the store lock a session that still exists, as a participant write does first.
func expectSessionLocked(m *serviceMocks) {
	m.store.EXPECT().LockSession(mock.Anything, mock.Anything).Return(liveStoreSession(), nil)
}

func liveStoreSession() *Session {
	return &Session{
		SessionID: "sess-1", SubjectID: "user-1", HandleID: "handle-abc",
		FlowID: "flow-1", FlowVersion: 3, State: StateActive,
	}
}

// expiredStoreSession is the session as a lock that waited past its absolute deadline finds it.
func expiredStoreSession() *Session {
	sess := liveStoreSession()
	sess.AbsoluteExpiresAt = time.Now().UTC().Add(-time.Second)
	return sess
}

func (suite *ServiceTestSuite) TestAbsoluteTimeout() {
	svc, _ := suite.newService()
	svc.timeouts = readTimeouts(suite.T())

	suite.Equal(newTimeouts(Config{}, deploymentLimits{}).Absolute, svc.AbsoluteTimeout(context.Background()))
}

// --- Resolve ---

func (suite *ServiceTestSuite) TestResolve_Hit() {
	svc, m := suite.newService()
	m.store.EXPECT().GetByHandle(mock.Anything, "handle-abc").Return(liveStoreSession(), nil)

	got, err := svc.Resolve(context.Background(), "handle-abc", "flow-1", 3, time.Now().UTC())

	suite.Require().NoError(err)
	suite.Require().NotNil(got)
	suite.Equal("sess-1", got.SessionID)
}

func (suite *ServiceTestSuite) TestResolve_NoHandle() {
	svc, _ := suite.newService()

	got, err := svc.Resolve(context.Background(), "", "flow-1", 3, time.Now().UTC())

	suite.Require().NoError(err)
	suite.Nil(got)
}

func (suite *ServiceTestSuite) TestResolve_DifferentFlow() {
	svc, m := suite.newService()
	s := liveStoreSession()
	s.FlowID = testOtherFlowID
	m.store.EXPECT().GetByHandle(mock.Anything, mock.Anything).Return(s, nil)

	got, err := svc.Resolve(context.Background(), "handle-abc", "flow-1", 3, time.Now().UTC())

	suite.Require().NoError(err)
	suite.Nil(got, "a session from a different flow must not be reused")
}

func (suite *ServiceTestSuite) TestResolve_VersionMismatch() {
	svc, m := suite.newService()
	s := liveStoreSession()
	s.FlowVersion = 2
	m.store.EXPECT().GetByHandle(mock.Anything, mock.Anything).Return(s, nil)

	got, err := svc.Resolve(context.Background(), "handle-abc", "flow-1", 3, time.Now().UTC())

	suite.Require().NoError(err)
	suite.Nil(got, "an incompatible flow version must force full authentication")
}

func (suite *ServiceTestSuite) TestResolve_StoreError() {
	svc, m := suite.newService()
	m.store.EXPECT().GetByHandle(mock.Anything, mock.Anything).Return(nil, errors.New("store down"))

	_, err := svc.Resolve(context.Background(), "handle-abc", "flow-1", 3, time.Now().UTC())

	suite.Require().Error(err)
	suite.Contains(err.Error(), "failed to resolve SSO session")
}

// --- AbsoluteDeadlineForApp ---

func (suite *ServiceTestSuite) TestAbsoluteDeadlineForApp() {
	now := time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)
	withDeadlines := func(idle, absolute time.Time) *Session {
		s := liveStoreSession()
		s.IdleExpiresAt, s.AbsoluteExpiresAt = idle, absolute
		return s
	}
	ended := liveStoreSession()
	ended.State = StateEnded
	// The application takes part under an organization unit, which a refresh token may not record.
	joined := []Participant{{SessionID: "sess-1", AppID: "app-1", OUID: "ou-1"}}

	// A nil participants list means the case must not reach the participant lookup.
	cases := []struct {
		name         string
		stored       *Session
		participants []Participant
		expLive      bool
		expDeadline  time.Time
	}{
		{"within both deadlines", withDeadlines(now.Add(time.Hour), now.Add(8*time.Hour)), joined, true,
			now.Add(8 * time.Hour)},
		{"no deadlines set", liveStoreSession(), joined, true, time.Time{}},
		{"application left the session", liveStoreSession(), []Participant{{SessionID: "sess-1", AppID: "app-2"}},
			false, time.Time{}},
		{"past the idle deadline", withDeadlines(now.Add(-time.Second), now.Add(8*time.Hour)), nil, false,
			time.Time{}},
		{"at the idle deadline", withDeadlines(now, now.Add(8*time.Hour)), nil, false, time.Time{}},
		{"past the absolute deadline", withDeadlines(now.Add(time.Hour), now.Add(-time.Second)), nil, false,
			time.Time{}},
		{"not active", ended, nil, false, time.Time{}},
		{"unknown session", nil, nil, false, time.Time{}},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			svc, m := suite.newService()
			m.store.EXPECT().GetByID(mock.Anything, "sess-1").Return(tc.stored, nil)
			if tc.participants != nil {
				m.store.EXPECT().ListBySessionID(mock.Anything, "sess-1").Return(tc.participants, nil)
			}

			deadline, live, err := svc.AbsoluteDeadlineForApp(context.Background(), "sess-1", "app-1", now)

			suite.Require().NoError(err)
			suite.Equal(tc.expLive, live)
			suite.Equal(tc.expDeadline, deadline)
		})
	}
}

// A session within its stored deadlines is still not live once the timeouts in effect have ended it.
func (suite *ServiceTestSuite) TestAbsoluteDeadlineForApp_TimeoutsInEffect() {
	now := time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)
	timeouts := newTimeouts(Config{}, deploymentLimits{})
	timeouts.Idle, timeouts.Absolute = 30*time.Minute, time.Hour
	withTimes := func(lastActive, created time.Time) *Session {
		s := liveStoreSession()
		s.LastActiveAt, s.CreatedAt = lastActive, created
		return s
	}

	cases := []struct {
		name        string
		stored      *Session
		expLive     bool
		expDeadline time.Time
	}{
		{"within both timeouts", withTimes(now.Add(-time.Minute), now.Add(-59*time.Minute)), true,
			now.Add(time.Minute)},
		{"idle longer than the idle timeout", withTimes(now.Add(-31*time.Minute), now.Add(-31*time.Minute)), false,
			time.Time{}},
		{"older than the absolute timeout", withTimes(now.Add(-time.Minute), now.Add(-61*time.Minute)), false,
			time.Time{}},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			svc, m := suite.newService()
			source := newTimeoutsSourceMock(suite.T())
			source.EXPECT().current(mock.Anything).Return(timeouts).Once()
			svc.timeouts = source
			m.store.EXPECT().GetByID(mock.Anything, "sess-1").Return(tc.stored, nil)
			if tc.expLive {
				m.store.EXPECT().ListBySessionID(mock.Anything, "sess-1").
					Return([]Participant{{SessionID: "sess-1", AppID: "app-1"}}, nil)
			}

			deadline, live, err := svc.AbsoluteDeadlineForApp(context.Background(), "sess-1", "app-1", now)

			suite.Require().NoError(err)
			suite.Equal(tc.expLive, live)
			suite.Equal(tc.expDeadline, deadline)
		})
	}
}

func (suite *ServiceTestSuite) TestAbsoluteDeadlineForApp_StoreError() {
	svc, m := suite.newService()
	m.store.EXPECT().GetByID(mock.Anything, "sess-1").Return(nil, errors.New("store down"))

	_, live, err := svc.AbsoluteDeadlineForApp(context.Background(), "sess-1", "app-1", time.Now().UTC())

	suite.Require().Error(err)
	suite.False(live)
	suite.Contains(err.Error(), "failed to load session")
}

func (suite *ServiceTestSuite) TestAbsoluteDeadlineForApp_ParticipantStoreError() {
	svc, m := suite.newService()
	m.store.EXPECT().GetByID(mock.Anything, "sess-1").Return(liveStoreSession(), nil)
	m.store.EXPECT().ListBySessionID(mock.Anything, "sess-1").Return(nil, errors.New("store down"))

	_, live, err := svc.AbsoluteDeadlineForApp(context.Background(), "sess-1", "app-1", time.Now().UTC())

	suite.Require().Error(err)
	suite.False(live)
	suite.Contains(err.Error(), "failed to list session participants")
}

// --- AbsoluteDeadline ---

func (suite *ServiceTestSuite) TestAbsoluteDeadline() {
	now := time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)
	timeouts := newTimeouts(Config{}, deploymentLimits{})
	timeouts.Idle, timeouts.Absolute = 30*time.Minute, time.Hour
	withTimes := func(created, absolute time.Time) *Session {
		s := liveStoreSession()
		s.CreatedAt, s.LastActiveAt, s.AbsoluteExpiresAt = created, now, absolute
		return s
	}
	ended := liveStoreSession()
	ended.State = StateEnded

	cases := []struct {
		name          string
		stored        *Session
		readsTimeouts bool
		expLive       bool
		expDeadline   time.Time
	}{
		{"stored deadline first", withTimes(now.Add(-10*time.Minute), now.Add(20*time.Minute)), true, true,
			now.Add(20 * time.Minute)},
		{"absolute timeout first", withTimes(now.Add(-50*time.Minute), now.Add(8*time.Hour)), true, true,
			now.Add(10 * time.Minute)},
		{"not active", ended, false, false, time.Time{}},
		{"unknown session", nil, false, false, time.Time{}},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			svc, m := suite.newService()
			if tc.readsTimeouts {
				source := newTimeoutsSourceMock(suite.T())
				source.EXPECT().current(mock.Anything).Return(timeouts).Once()
				svc.timeouts = source
			}
			m.store.EXPECT().GetByID(mock.Anything, "sess-1").Return(tc.stored, nil)

			deadline, live, err := svc.AbsoluteDeadline(context.Background(), "sess-1", now)

			suite.Require().NoError(err)
			suite.Equal(tc.expLive, live)
			suite.Equal(tc.expDeadline, deadline)
		})
	}
}

func (suite *ServiceTestSuite) TestAbsoluteDeadline_StoreError() {
	svc, m := suite.newService()
	m.store.EXPECT().GetByID(mock.Anything, "sess-1").Return(nil, errors.New("store down"))

	_, live, err := svc.AbsoluteDeadline(context.Background(), "sess-1", time.Now().UTC())

	suite.Require().Error(err)
	suite.False(live)
	suite.Contains(err.Error(), "failed to load session")
}

// --- FindCheckpoint ---

// TestFindCheckpoint_Present also pins that the row itself is returned, not just its existence: the
// SSO-Check node forwards it to the Session node so the load path does not fetch it again.
func (suite *ServiceTestSuite) TestFindCheckpoint_Present() {
	svc, m := suite.newService()
	sc := &SessionContext{SessionID: "sess-1", CheckpointID: "session"}
	m.store.EXPECT().GetByCheckpoint(mock.Anything, "sess-1", "session").Return(sc, nil)

	got, err := svc.FindCheckpoint(context.Background(), &Session{SessionID: "sess-1"}, "session")
	suite.Require().NoError(err)
	suite.Same(sc, got)
}

func (suite *ServiceTestSuite) TestFindCheckpoint_Absent() {
	svc, m := suite.newService()
	m.store.EXPECT().GetByCheckpoint(mock.Anything, "sess-1", "session").Return(nil, nil)

	got, err := svc.FindCheckpoint(context.Background(), &Session{SessionID: "sess-1"}, "session")
	suite.Require().NoError(err)
	suite.Nil(got)
}

func (suite *ServiceTestSuite) TestFindCheckpoint_ReadError() {
	svc, m := suite.newService()
	m.store.EXPECT().GetByCheckpoint(mock.Anything, mock.Anything, mock.Anything).
		Return(nil, errors.New("store down"))

	_, err := svc.FindCheckpoint(context.Background(), &Session{SessionID: "sess-1"}, "session")

	suite.Require().Error(err)
	suite.Contains(err.Error(), "failed to read SSO session checkpoint")
}

// --- SaveCheckpoint ---

// boundaryContext returns a context inside a sign-in boundary of ouID, or one with no boundary when
// ouID is empty.
func boundaryContext(ouID string) context.Context {
	if ouID == "" {
		return context.Background()
	}
	return authnprovidercm.WithSignInBoundary(context.Background(),
		authnprovidercm.SignInBoundary{OUID: ouID, ApplicationID: "app-123"})
}

func saveInput() SaveCheckpointInput {
	return SaveCheckpointInput{
		SubjectID: "user-1", FlowID: "flow-1", FlowVersion: 3, ExecutionID: "exec-1",
		Checkpoint: "session", AuthUser: json.RawMessage(`{"entityReference":{"entityId":"user-1"}}`),
		RuntimeData: map[string]string{"email": "alice@example.com"}, AppID: "app-123",
		ClientInfo: ClientInfo{IP: "203.0.113.10", UserAgent: "Mozilla/5.0 (Macintosh) Chrome/140.0"},
	}
}

func (suite *ServiceTestSuite) TestSaveCheckpoint_Establishes() {
	svc, m := suite.newService()
	// Model the establish sequence: GetByExecutionID returns nil until Create persists the row, then
	// returns it (so the re-read finds this call's own session and reports Created).
	var created *Session
	m.store.EXPECT().GetByExecutionID(mock.Anything, mock.Anything).RunAndReturn(
		func(context.Context, string) (*Session, error) { return created, nil })
	m.store.EXPECT().Create(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, s Session) (bool, error) { created = &s; return true, nil })
	runTx(m)
	m.store.EXPECT().CreateContext(mock.Anything, mock.Anything).Return(nil)
	expectSessionLocked(m)
	m.store.EXPECT().Record(mock.Anything, mock.Anything).Return("", nil)

	res, err := svc.SaveCheckpoint(context.Background(), saveInput())
	suite.Require().NoError(err)

	suite.NotEmpty(res.Handle)
	suite.Require().NotNil(created)
	suite.Equal(created.AbsoluteExpiresAt, res.AbsoluteExpiresAt, "the result says when the new session ends")
	suite.True(res.AuthenticatedAtRefreshed, "a new session's authentication time is this sign-in's")
	suite.Equal(TypeSSO, created.Type)
	suite.Equal("user-1", created.SubjectID)
	suite.Equal("flow-1", created.FlowID)
	suite.Equal(3, created.FlowVersion)
	suite.Equal(StateActive, created.State)
	suite.True(created.IdleExpiresAt.After(created.CreatedAt))
	suite.True(created.AbsoluteExpiresAt.After(created.IdleExpiresAt))
	suite.Equal("Mozilla/5.0 (Macintosh) Chrome/140.0", created.Properties.UserAgent)
	suite.Equal("203.0.113.10", created.Properties.CreationIP, "a new session records the IP it was created from")
	suite.Equal("203.0.113.10", created.Properties.LastActiveIP, "a new session starts last active from that IP")
}

func (suite *ServiceTestSuite) TestSaveCheckpoint_AttachesToExisting() {
	svc, m := suite.newService()
	existing := liveStoreSession()
	existing.Properties = SessionProperties{
		UserAgent: "Mozilla/5.0 (Macintosh) Chrome/140.0", CreationIP: "192.0.2.1", LastActiveIP: "192.0.2.1",
	}
	existing.AbsoluteExpiresAt = time.Now().Add(2 * time.Hour).UTC()
	m.store.EXPECT().GetByHandle(mock.Anything, "handle-abc").Return(existing, nil)
	runTx(m)
	var savedCtx SessionContext
	m.store.EXPECT().CreateContext(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, c SessionContext) error { savedCtx = c; return nil })
	expectSessionLocked(m)
	m.store.EXPECT().Record(mock.Anything, mock.Anything).Return("", nil)
	// Saving a checkpoint into an existing session means the subject just authenticated again, so the
	// session's authentication time moves forward with it.
	var touchedAt, touchedIdle time.Time
	var touched SessionProperties
	m.store.EXPECT().TouchAuthenticatedAt(mock.Anything, "sess-1", mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ string, at, idle time.Time, properties SessionProperties) error {
			touchedAt, touchedIdle, touched = at, idle, properties
			return nil
		})

	in := saveInput()
	in.Checkpoint = "step_up"
	in.HandleHint = testHandle

	res, err := svc.SaveCheckpoint(context.Background(), in)
	suite.Require().NoError(err)

	m.store.AssertNotCalled(suite.T(), "Create", mock.Anything, mock.Anything)
	suite.Equal("handle-abc", res.Handle)
	suite.Equal(existing.AbsoluteExpiresAt, res.AbsoluteExpiresAt,
		"a joined session keeps the end it was created with")
	suite.Equal("sess-1", savedCtx.SessionID)
	suite.Equal("step_up", savedCtx.CheckpointID)
	suite.False(touchedAt.IsZero(), "the re-authentication must refresh the session's auth time")
	suite.Equal(touchedAt, res.AuthenticatedAt, "the result reports the refreshed auth time")
	suite.True(res.AuthenticatedAtRefreshed, "the result says the auth time is this sign-in's")
	suite.True(touchedIdle.After(touchedAt), "the idle deadline must slide past the new auth time")
	suite.Equal("203.0.113.10", touched.LastActiveIP, "the re-authentication records the client's IP as last active")
	suite.Equal("Mozilla/5.0 (Macintosh) Chrome/140.0", touched.UserAgent,
		"rewriting the properties must keep the recorded User-Agent")
	suite.Equal("192.0.2.1", touched.CreationIP, "rewriting the properties must keep the creation IP")
}

// The joining participant is recorded under the sign-in's organization unit, with its token family.
func (suite *ServiceTestSuite) TestSaveCheckpoint_RecordsTheParticipantUnderItsOU() {
	for name, ouID := range map[string]string{"bounded sign-in": "ou-x", "sign-in with no OU": ""} {
		suite.Run(name, func() {
			svc, m := suite.newService()
			svc.ouEligibility = suite.subjectMaySignIn(true)
			m.store.EXPECT().GetByHandle(mock.Anything, "handle-abc").Return(liveStoreSession(), nil)
			m.store.EXPECT().TouchAuthenticatedAt(mock.Anything, "sess-1", mock.Anything, mock.Anything, mock.Anything).
				Return(nil)
			runTx(m)
			m.store.EXPECT().CreateContext(mock.Anything, mock.Anything).Return(nil)
			var recorded Participant
			expectSessionLocked(m)
			m.store.EXPECT().Record(mock.Anything, mock.Anything).RunAndReturn(
				func(_ context.Context, p Participant) (string, error) { recorded = p; return p.TokenFamilyID, nil })
			in := saveInput()
			in.HandleHint = testHandle
			in.TokenFamilyID = "tfid-1"

			_, err := svc.SaveCheckpoint(boundaryContext(ouID), in)

			suite.Require().NoError(err)
			suite.Equal(Participant{SessionID: "sess-1", AppID: "app-123", OUID: ouID, TokenFamilyID: "tfid-1",
				FirstJoinedAt: recorded.FirstJoinedAt, LastActiveAt: recorded.LastActiveAt}, recorded)
		})
	}
}

// subjectMaySignIn returns an eligibility check that answers eligible for any organization unit it is asked about.
func (suite *ServiceTestSuite) subjectMaySignIn(eligible bool) *OUEligibilityMock {
	e := NewOUEligibilityMock(suite.T())
	e.EXPECT().IsEligibleOU(mock.Anything, mock.Anything).Return(eligible, nil).Maybe()
	return e
}

// A sign-in its assertion will refuse is recorded under no organization unit, keeping its token family, so it never
// becomes the session's last-used one.
func (suite *ServiceTestSuite) TestSaveCheckpoint_RecordsARefusedSignInUnderNoOU() {
	svc, m := suite.newService()
	svc.ouEligibility = suite.subjectMaySignIn(false)
	m.store.EXPECT().GetByHandle(mock.Anything, "handle-abc").Return(liveStoreSession(), nil)
	m.store.EXPECT().TouchAuthenticatedAt(mock.Anything, "sess-1", mock.Anything, mock.Anything, mock.Anything).
		Return(nil)
	runTx(m)
	m.store.EXPECT().CreateContext(mock.Anything, mock.Anything).Return(nil)
	var recorded Participant
	expectSessionLocked(m)
	m.store.EXPECT().Record(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, p Participant) (string, error) { recorded = p; return p.TokenFamilyID, nil })
	in := saveInput()
	in.HandleHint = testHandle
	in.TokenFamilyID = "tfid-1"

	_, err := svc.SaveCheckpoint(boundaryContext("ou-x"), in)

	suite.Require().NoError(err)
	suite.Empty(recorded.OUID)
	suite.Equal("tfid-1", recorded.TokenFamilyID)
}

// The organization unit is checked before the session is stored, so a failed check leaves no session behind, and
// no creation to audit.
func (suite *ServiceTestSuite) TestSaveCheckpoint_AFailedOUCheckStoresNoSession() {
	svc, m := suite.newService()
	e := NewOUEligibilityMock(suite.T())
	e.EXPECT().IsEligibleOU(mock.Anything, "ou-x").Return(false, &tidcommon.InternalServerError).Once()
	svc.ouEligibility = e
	m.store.EXPECT().GetByExecutionID(mock.Anything, "exec-1").Return(nil, nil).Once()

	_, err := svc.SaveCheckpoint(boundaryContext("ou-x"), saveInput())

	suite.Require().ErrorContains(err, "failed to check the participant's organization unit")
	m.store.AssertNotCalled(suite.T(), "Create", mock.Anything, mock.Anything)
}

// A sign-in of another subject than the session's is declined before the organization unit check, so a failed check
// can't stop the flow from clearing that session's id.
func (suite *ServiceTestSuite) TestSaveCheckpoint_DeclinesAnotherSubjectBeforeTheOUCheck() {
	svc, m := suite.newService()
	svc.ouEligibility = NewOUEligibilityMock(suite.T())
	other := liveStoreSession()
	other.SubjectID = "someone-else"
	in := saveInput()
	in.HandleHint = testHandle
	m.store.EXPECT().GetByHandle(mock.Anything, testHandle).Return(other, nil).Once()

	res, err := svc.SaveCheckpoint(boundaryContext("ou-x"), in)

	suite.Require().NoError(err)
	suite.True(res.Skipped)
}

// A sign-in bounded to an organization unit its subject cannot sign in to does not reuse the session, so nothing is
// recorded for it.
func (suite *ServiceTestSuite) TestLoadCheckpoint_RefusedInAnOUItsSubjectCannotSignInTo() {
	svc, m := suite.newService()
	svc.ouEligibility = suite.subjectMaySignIn(false)
	m.store.EXPECT().GetByHandle(mock.Anything, "handle-abc").Return(liveStoreSession(), nil)
	m.store.EXPECT().GetByCheckpoint(mock.Anything, "sess-1", "session").
		Return(&SessionContext{SessionID: "sess-1"}, nil)
	m.store.EXPECT().Update(mock.Anything, mock.Anything).Return(nil).Maybe()

	_, err := svc.LoadCheckpoint(boundaryContext("ou-x"), loadInput())

	suite.Require().Error(err)
	m.store.AssertNotCalled(suite.T(), "Record", mock.Anything, mock.Anything)
}

// The snapshot leaves out the flow's organization unit and its fixed mark, which are decided per sign-in, and the
// caller's runtime data is not modified.
func (suite *ServiceTestSuite) TestSaveCheckpoint_SnapshotDropsTheOrganizationUnit() {
	svc, m := suite.newService()
	m.store.EXPECT().GetByHandle(mock.Anything, "handle-abc").Return(liveStoreSession(), nil)
	m.store.EXPECT().TouchAuthenticatedAt(mock.Anything, "sess-1", mock.Anything, mock.Anything, mock.Anything).
		Return(nil)
	runTx(m)
	var savedCtx SessionContext
	m.store.EXPECT().CreateContext(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, c SessionContext) error { savedCtx = c; return nil })
	expectSessionLocked(m)
	m.store.EXPECT().Record(mock.Anything, mock.Anything).Return("", nil)
	in := saveInput()
	in.HandleHint = testHandle
	in.RuntimeData = map[string]string{
		common.RuntimeKeyOUID: "ou-old", common.RuntimeKeyOUFixed: "true", "email": "alice@example.com"}

	_, err := svc.SaveCheckpoint(context.Background(), in)

	suite.Require().NoError(err)
	suite.Equal(map[string]string{"email": "alice@example.com"}, savedCtx.RuntimeData)
	suite.Equal("ou-old", in.RuntimeData[common.RuntimeKeyOUID])
	suite.Equal("true", in.RuntimeData[common.RuntimeKeyOUFixed])
}

// TestSaveCheckpoint_ReauthRefreshFailureStillSaves pins the degradation: a failure to refresh the
// authentication time must not cost the user their login, since the checkpoint itself is still valid.
func (suite *ServiceTestSuite) TestSaveCheckpoint_ReauthRefreshFailureStillSaves() {
	svc, m := suite.newService()
	existing := liveStoreSession()
	existing.AuthenticatedAt = time.Unix(1700000000, 0).UTC()
	m.store.EXPECT().GetByHandle(mock.Anything, "handle-abc").Return(existing, nil)
	runTx(m)
	m.store.EXPECT().CreateContext(mock.Anything, mock.Anything).Return(nil)
	expectSessionLocked(m)
	m.store.EXPECT().Record(mock.Anything, mock.Anything).Return("", nil)
	m.store.EXPECT().TouchAuthenticatedAt(mock.Anything, "sess-1", mock.Anything, mock.Anything, mock.Anything).
		Return(errors.New("db down"))

	in := saveInput()
	in.HandleHint = testHandle

	res, err := svc.SaveCheckpoint(context.Background(), in)
	suite.Require().NoError(err, "a refresh failure must not fail the login")
	suite.False(res.Skipped, "the checkpoint should still be saved")
	suite.Equal("handle-abc", res.Handle)
	suite.Equal(existing.AuthenticatedAt, res.AuthenticatedAt, "the session keeps its earlier auth time")
	suite.False(res.AuthenticatedAtRefreshed, "the result must not present the earlier auth time as this sign-in's")
}

// TestSaveCheckpoint_NewSessionDoesNotTouch verifies the refresh is scoped to re-authentication: a
// freshly minted session already carries the right authentication time from establishSession.
func (suite *ServiceTestSuite) TestSaveCheckpoint_NewSessionDoesNotTouch() {
	svc, m := suite.newService()
	// Same establish sequence as TestSaveCheckpoint_Establishes: no session exists, so this call
	// mints one and re-reads its own row.
	var created *Session
	m.store.EXPECT().GetByExecutionID(mock.Anything, mock.Anything).RunAndReturn(
		func(context.Context, string) (*Session, error) { return created, nil })
	m.store.EXPECT().Create(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, s Session) (bool, error) { created = &s; return true, nil })
	runTx(m)
	m.store.EXPECT().CreateContext(mock.Anything, mock.Anything).Return(nil)
	expectSessionLocked(m)
	m.store.EXPECT().Record(mock.Anything, mock.Anything).Return("", nil)

	res, err := svc.SaveCheckpoint(context.Background(), saveInput())
	suite.Require().NoError(err)
	suite.Require().NotNil(created, "no existing session means this call minted one")
	suite.Equal(created.HandleID, res.Handle)
	m.store.AssertNotCalled(suite.T(), "TouchAuthenticatedAt",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func (suite *ServiceTestSuite) TestSaveCheckpoint_SubjectMismatchSkips() {
	svc, m := suite.newService()
	existing := liveStoreSession()
	existing.SubjectID = "someone-else"
	m.store.EXPECT().GetByHandle(mock.Anything, "handle-abc").Return(existing, nil)

	in := saveInput()
	in.HandleHint = testHandle

	res, err := svc.SaveCheckpoint(context.Background(), in)
	suite.Require().NoError(err)

	suite.True(res.Skipped, "a subject mismatch must not cross-attach")
}

func (suite *ServiceTestSuite) TestSaveCheckpoint_EstablishError() {
	svc, m := suite.newService()
	m.store.EXPECT().GetByExecutionID(mock.Anything, mock.Anything).Return(nil, nil)
	m.store.EXPECT().Create(mock.Anything, mock.Anything).Return(false, errors.New("insert failed"))

	_, err := svc.SaveCheckpoint(context.Background(), saveInput())

	suite.Require().Error(err)
}

func (suite *ServiceTestSuite) TestSaveCheckpoint_ContextWriteError() {
	svc, m := suite.newService()
	var created *Session
	m.store.EXPECT().GetByExecutionID(mock.Anything, mock.Anything).RunAndReturn(
		func(context.Context, string) (*Session, error) { return created, nil })
	m.store.EXPECT().Create(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, s Session) (bool, error) { created = &s; return true, nil })
	runTx(m)
	expectSessionLocked(m)
	m.store.EXPECT().CreateContext(mock.Anything, mock.Anything).Return(errors.New("db down"))

	_, err := svc.SaveCheckpoint(context.Background(), saveInput())

	suite.Require().Error(err)
}

// saveIntoExistingSession saves a grant offering testNewTokenFamilyID into sess-1, whose participant holds held.
func (suite *ServiceTestSuite) saveIntoExistingSession(svc *service, m *serviceMocks, held string) (
	SaveCheckpointResult, error) {
	m.store.EXPECT().GetByHandle(mock.Anything, "handle-abc").Return(liveStoreSession(), nil)
	m.store.EXPECT().TouchAuthenticatedAt(mock.Anything, "sess-1", mock.Anything, mock.Anything, mock.Anything).
		Return(nil)
	runTx(m)
	m.store.EXPECT().CreateContext(mock.Anything, mock.Anything).Return(nil)
	expectSessionLocked(m)
	m.store.EXPECT().Record(mock.Anything, mock.MatchedBy(func(p Participant) bool {
		return p.TokenFamilyID == testNewTokenFamilyID
	})).Return(held, nil)
	in := saveInput()
	in.HandleHint = testHandle
	in.TokenFamilyID = testNewTokenFamilyID
	return svc.SaveCheckpoint(context.Background(), in)
}

// A save's grant carries the held family unless it is revoked; a failed check or replacement keeps it.
func (suite *ServiceTestSuite) TestSaveCheckpoint_ReturnsTheParticipantsTokenFamily() {
	cases := []struct {
		name       string
		held       string
		revoked    bool
		checkErr   error
		replaceErr error
		want       string
	}{
		{name: "first join", held: testNewTokenFamilyID, want: testNewTokenFamilyID},
		{name: "rejoin keeps a live family", held: "tfid-existing", want: "tfid-existing"},
		{name: "rejoin replaces a revoked family", held: "tfid-existing", revoked: true, want: testNewTokenFamilyID},
		{name: "an unreadable deny list keeps the family", held: "tfid-existing", checkErr: errors.New("db down"),
			want: "tfid-existing"},
		{name: "a failed replacement keeps the revoked family", held: "tfid-existing", revoked: true,
			replaceErr: errors.New("db down"), want: "tfid-existing"},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			svc, m := suite.newService()
			revoker := NewCriteriaRevokerMock(suite.T())
			svc.criteriaRevoker = revoker
			if tc.held != testNewTokenFamilyID {
				revoker.EXPECT().IsTokenFamilyRevoked(mock.Anything, tc.held).Return(tc.revoked, tc.checkErr)
			}
			if tc.revoked {
				m.store.EXPECT().ReplaceTokenFamily(mock.Anything, mock.Anything, tc.held).
					Return(testNewTokenFamilyID, tc.replaceErr)
			}

			res, err := suite.saveIntoExistingSession(svc, m, tc.held)

			suite.Require().NoError(err)
			suite.Equal(tc.want, res.TokenFamilyID)
		})
	}
}

// A participant that a revocation removed before its family was settled joins again with the new family while the
// session lasts. Once the session has ended, the grant keeps the revoked family, which the code exchange refuses.
func (suite *ServiceTestSuite) TestSaveCheckpoint_RejoinsAParticipantRemovedBeforeItsFamilyIsSettled() {
	for _, tc := range []struct {
		name   string
		locked *Session
		want   string
	}{
		{"while the session lasts", liveStoreSession(), testNewTokenFamilyID},
		{"once the session has ended", nil, "tfid-existing"},
	} {
		suite.Run(tc.name, func() {
			svc, m := suite.newService()
			revoker := NewCriteriaRevokerMock(suite.T())
			svc.criteriaRevoker = revoker
			m.store.EXPECT().GetByHandle(mock.Anything, testHandle).Return(liveStoreSession(), nil)
			m.store.EXPECT().TouchAuthenticatedAt(mock.Anything, "sess-1", mock.Anything, mock.Anything,
				mock.Anything).Return(nil)
			runTx(m)
			m.store.EXPECT().CreateContext(mock.Anything, mock.Anything).Return(nil)
			m.store.EXPECT().LockSession(mock.Anything, "sess-1").Return(liveStoreSession(), nil).Once()
			m.store.EXPECT().Record(mock.Anything, mock.Anything).Return("tfid-existing", nil).Once()
			revoker.EXPECT().IsTokenFamilyRevoked(mock.Anything, "tfid-existing").Return(true, nil)
			m.store.EXPECT().ReplaceTokenFamily(mock.Anything, mock.Anything, "tfid-existing").Return("", nil)
			m.store.EXPECT().LockSession(mock.Anything, "sess-1").Return(tc.locked, nil).Once()
			if tc.locked != nil {
				m.store.EXPECT().Record(mock.Anything, mock.MatchedBy(func(p Participant) bool {
					return p.TokenFamilyID == testNewTokenFamilyID
				})).Return(testNewTokenFamilyID, nil).Once()
			}
			in := saveInput()
			in.HandleHint = testHandle
			in.TokenFamilyID = testNewTokenFamilyID

			res, err := svc.SaveCheckpoint(context.Background(), in)

			suite.Require().NoError(err)
			suite.Equal(tc.want, res.TokenFamilyID)
		})
	}
}

// txContextKey marks the context the transaction mock hands its callback.
type txContextKey struct{}

// The family is settled after the commit, since a failed read would abort a PostgreSQL transaction.
func (suite *ServiceTestSuite) TestSaveCheckpoint_SettlesTheTokenFamilyAfterTheCommit() {
	svc, m := suite.newService()
	committed := false
	m.tx.EXPECT().Transact(mock.Anything, mock.Anything).RunAndReturn(
		func(ctx context.Context, fn func(context.Context) error) error {
			err := fn(context.WithValue(ctx, txContextKey{}, true))
			committed = err == nil
			return err
		})
	insideTx := mock.MatchedBy(func(ctx context.Context) bool { return ctx.Value(txContextKey{}) != nil })
	afterCommit := mock.MatchedBy(func(ctx context.Context) bool {
		return committed && ctx.Value(txContextKey{}) == nil
	})
	m.store.EXPECT().GetByHandle(mock.Anything, "handle-abc").Return(liveStoreSession(), nil)
	m.store.EXPECT().TouchAuthenticatedAt(mock.Anything, "sess-1", mock.Anything, mock.Anything, mock.Anything).
		Return(nil)
	m.store.EXPECT().CreateContext(insideTx, mock.Anything).Return(nil)
	m.store.EXPECT().LockSession(insideTx, "sess-1").Return(liveStoreSession(), nil)
	m.store.EXPECT().Record(insideTx, mock.Anything).Return("tfid-existing", nil)
	revoker := NewCriteriaRevokerMock(suite.T())
	revoker.EXPECT().IsTokenFamilyRevoked(afterCommit, "tfid-existing").Return(true, nil)
	svc.criteriaRevoker = revoker
	m.store.EXPECT().ReplaceTokenFamily(afterCommit, mock.Anything, "tfid-existing").
		Return(testNewTokenFamilyID, nil)
	in := saveInput()
	in.HandleHint = testHandle
	in.TokenFamilyID = testNewTokenFamilyID

	res, err := svc.SaveCheckpoint(context.Background(), in)

	suite.Require().NoError(err)
	suite.Equal(testNewTokenFamilyID, res.TokenFamilyID)
}

// --- LoadCheckpoint ---

// loadInput is the baseline load input: a handle to resolve and nothing forwarded, so the service
// reads both rows itself. Tests override the fields they are exercising.
func loadInput() LoadCheckpointInput {
	return LoadCheckpointInput{
		Handle: "handle-abc", Checkpoint: "session", AppID: "app-456", TokenFamilyID: testTokenFamilyID,
	}
}

// noTFIDLoadInput is a load with no token family minted, where the participant write is best-effort.
func noTFIDLoadInput() LoadCheckpointInput {
	in := loadInput()
	in.TokenFamilyID = ""
	return in
}

func (suite *ServiceTestSuite) TestLoadCheckpoint_Success() {
	originalIdle := time.Unix(1700000600, 0).UTC()
	originalAbsolute := time.Unix(1700050000, 0).UTC()
	svc, m := suite.newService()
	m.store.EXPECT().GetByHandle(mock.Anything, "handle-abc").Return(&Session{
		SessionID: "sess-1", HandleID: "handle-abc", AuthenticatedAt: time.Unix(1700000000, 0).UTC(),
		IdleExpiresAt: originalIdle, AbsoluteExpiresAt: originalAbsolute, State: StateActive,
	}, nil)
	m.store.EXPECT().GetByCheckpoint(mock.Anything, "sess-1", "session").
		Return(&SessionContext{SessionID: "sess-1"}, nil)
	var updated *Session
	m.store.EXPECT().Update(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, s *Session) error { updated = s; return nil })
	var recorded Participant
	runTx(m)
	expectSessionLocked(m)
	m.store.EXPECT().Record(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, p Participant) (string, error) { recorded = p; return p.TokenFamilyID, nil })

	loaded, err := svc.LoadCheckpoint(context.Background(), loadInput())
	sess, sc := loaded.Session, loaded.Context
	suite.Require().NoError(err)

	suite.Require().NotNil(sess)
	suite.Require().NotNil(sc)
	// Activity refresh: last-active refreshed, idle slid forward, absolute unchanged.
	suite.Require().NotNil(updated)
	suite.False(updated.LastActiveAt.IsZero())
	suite.True(updated.IdleExpiresAt.After(originalIdle))
	suite.Equal(originalAbsolute, updated.AbsoluteExpiresAt)
	// The joining application is recorded.
	suite.Equal("app-456", recorded.AppID)
}

// An application joining one session under two organization units is recorded once under each, each
// with the token family of its own grant.
func (suite *ServiceTestSuite) TestLoadCheckpoint_RecordsEachOUOfAnApplication() {
	svc, m := suite.newService()
	svc.ouEligibility = suite.subjectMaySignIn(true)
	m.store.EXPECT().GetByHandle(mock.Anything, "handle-abc").Return(liveStoreSession(), nil)
	m.store.EXPECT().GetByCheckpoint(mock.Anything, "sess-1", "session").
		Return(&SessionContext{SessionID: "sess-1"}, nil)
	m.store.EXPECT().Update(mock.Anything, mock.Anything).Return(nil).Maybe()
	var recorded []Participant
	runTx(m)
	expectSessionLocked(m)
	m.store.EXPECT().Record(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, p Participant) (string, error) {
			recorded = append(recorded, p)
			return p.TokenFamilyID, nil
		})

	for ouID, tfid := range map[string]string{"ou-x": "tfid-x", "ou-y": "tfid-y"} {
		in := loadInput()
		in.TokenFamilyID = tfid
		_, err := svc.LoadCheckpoint(boundaryContext(ouID), in)
		suite.Require().NoError(err)
	}

	suite.Require().Len(recorded, 2)
	families := map[string]string{}
	for _, p := range recorded {
		suite.Equal("app-456", p.AppID)
		families[p.OUID] = p.TokenFamilyID
	}
	suite.Equal(map[string]string{"ou-x": "tfid-x", "ou-y": "tfid-y"}, families)
}

// TestLoadCheckpoint_UsesForwardedReads is the guard for the reuse-path read reduction: given the rows
// the SSO-Check node forwarded, the load path must issue neither read. No GetByHandle or
// GetByCheckpoint expectation is registered, so the mock fails the test if either query comes back.
func (suite *ServiceTestSuite) TestLoadCheckpoint_UsesForwardedReads() {
	svc, m := suite.newService()
	m.store.EXPECT().Update(mock.Anything, mock.Anything).Return(nil)
	runTx(m)
	expectSessionLocked(m)
	m.store.EXPECT().Record(mock.Anything, mock.Anything).Return(testTokenFamilyID, nil)

	in := loadInput()
	in.Session = liveStoreSession()
	in.Context = &SessionContext{SessionID: "sess-1", CheckpointID: "session"}

	loaded, err := svc.LoadCheckpoint(context.Background(), in)
	sess, sc := loaded.Session, loaded.Context

	suite.Require().NoError(err)
	suite.Same(in.Session, sess)
	suite.Same(in.Context, sc)
}

// TestLoadCheckpoint_ReadsWhenForwardedSessionIsAnotherHandle rejects a forwarded session that does
// not belong to the handle being loaded, rather than trusting whatever arrived.
func (suite *ServiceTestSuite) TestLoadCheckpoint_ReadsWhenForwardedSessionIsAnotherHandle() {
	svc, m := suite.newService()
	m.store.EXPECT().GetByHandle(mock.Anything, "handle-xyz").Return(&Session{
		SessionID: "sess-2", HandleID: "handle-xyz", State: StateActive,
	}, nil)
	m.store.EXPECT().GetByCheckpoint(mock.Anything, "sess-2", "session").
		Return(&SessionContext{SessionID: "sess-2", CheckpointID: "session"}, nil)
	m.store.EXPECT().Update(mock.Anything, mock.Anything).Return(nil)
	runTx(m)
	expectSessionLocked(m)
	m.store.EXPECT().Record(mock.Anything, mock.Anything).Return(testTokenFamilyID, nil)

	in := loadInput()
	in.Handle = "handle-xyz"
	in.Session = liveStoreSession() // handle-abc, not the handle being loaded
	in.Context = &SessionContext{SessionID: "sess-1", CheckpointID: "session"}

	loaded, err := svc.LoadCheckpoint(context.Background(), in)
	sess, sc := loaded.Session, loaded.Context

	suite.Require().NoError(err)
	suite.Equal("sess-2", sess.SessionID)
	suite.Equal("sess-2", sc.SessionID)
}

// TestLoadCheckpoint_ReadsWhenForwardedContextIsAnotherCheckpoint rejects a forwarded context that
// describes a different checkpoint, so a flow holding several checkpoints cannot cross-load them.
func (suite *ServiceTestSuite) TestLoadCheckpoint_ReadsWhenForwardedContextIsAnotherCheckpoint() {
	svc, m := suite.newService()
	m.store.EXPECT().GetByCheckpoint(mock.Anything, "sess-1", "step_up").
		Return(&SessionContext{SessionID: "sess-1", CheckpointID: "step_up"}, nil)
	m.store.EXPECT().Update(mock.Anything, mock.Anything).Return(nil)
	runTx(m)
	expectSessionLocked(m)
	m.store.EXPECT().Record(mock.Anything, mock.Anything).Return(testTokenFamilyID, nil)

	in := loadInput()
	in.Checkpoint = "step_up"
	in.Session = liveStoreSession()
	in.Context = &SessionContext{SessionID: "sess-1", CheckpointID: "session"}

	loaded, err := svc.LoadCheckpoint(context.Background(), in)
	sc := loaded.Context

	suite.Require().NoError(err)
	suite.Equal("step_up", sc.CheckpointID)
}

func (suite *ServiceTestSuite) TestLoadCheckpoint_NoHandle() {
	svc, _ := suite.newService()

	_, err := svc.LoadCheckpoint(context.Background(),
		LoadCheckpointInput{Checkpoint: "session", AppID: "app-456"})

	suite.Require().Error(err)
	suite.Contains(err.Error(), "no resolved session handle")
}

func (suite *ServiceTestSuite) TestLoadCheckpoint_MissingSession() {
	svc, m := suite.newService()
	m.store.EXPECT().GetByHandle(mock.Anything, mock.Anything).Return(nil, nil)

	_, err := svc.LoadCheckpoint(context.Background(), loadInput())

	suite.Require().Error(err)
	suite.Contains(err.Error(), "resolved session no longer exists")
}

func (suite *ServiceTestSuite) TestLoadCheckpoint_MissingContext() {
	svc, m := suite.newService()
	m.store.EXPECT().GetByHandle(mock.Anything, mock.Anything).
		Return(&Session{SessionID: "sess-1", HandleID: "handle-abc", State: StateActive}, nil)
	m.store.EXPECT().GetByCheckpoint(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil)

	_, err := svc.LoadCheckpoint(context.Background(), loadInput())

	suite.Require().Error(err)
	suite.Contains(err.Error(), "session context for checkpoint")
}

func (suite *ServiceTestSuite) TestLoadCheckpoint_ParticipantErrorWithTokenFamilyIsFatal() {
	svc, m := suite.newService()
	m.store.EXPECT().GetByHandle(mock.Anything, mock.Anything).
		Return(&Session{SessionID: "sess-1", HandleID: "handle-abc", State: StateActive}, nil)
	m.store.EXPECT().GetByCheckpoint(mock.Anything, mock.Anything, mock.Anything).
		Return(&SessionContext{SessionID: "sess-1"}, nil)
	m.store.EXPECT().Update(mock.Anything, mock.Anything).Return(nil)
	runTx(m)
	expectSessionLocked(m)
	m.store.EXPECT().Record(mock.Anything, mock.Anything).Return("", errors.New("db down"))

	loaded, err := svc.LoadCheckpoint(context.Background(), loadInput())
	sess, sc := loaded.Session, loaded.Context

	suite.Require().Error(err, "issuing a token family whose mapping cannot persist must fail the load")
	suite.Contains(err.Error(), "failed to record SSO session participant")
	suite.Nil(sess)
	suite.Nil(sc)
}

func (suite *ServiceTestSuite) TestLoadCheckpoint_ParticipantErrorWithoutTokenFamilyIsNonFatal() {
	svc, m := suite.newService()
	m.store.EXPECT().GetByHandle(mock.Anything, mock.Anything).
		Return(&Session{SessionID: "sess-1", HandleID: "handle-abc", State: StateActive}, nil)
	m.store.EXPECT().GetByCheckpoint(mock.Anything, mock.Anything, mock.Anything).
		Return(&SessionContext{SessionID: "sess-1"}, nil)
	m.store.EXPECT().Update(mock.Anything, mock.Anything).Return(nil)
	runTx(m)
	expectSessionLocked(m)
	m.store.EXPECT().Record(mock.Anything, mock.Anything).Return("", errors.New("db down"))

	loaded, err := svc.LoadCheckpoint(context.Background(), noTFIDLoadInput())
	sess, sc := loaded.Session, loaded.Context

	suite.Require().NoError(err, "with no token family there is nothing to revoke, so the load survives")
	suite.NotNil(sess)
	suite.NotNil(sc)
}

// loadWithParticipant loads sess-1 for a grant offering testTokenFamilyID, whose participant holds held.
func (suite *ServiceTestSuite) loadWithParticipant(svc *service, m *serviceMocks, held string) (string, error) {
	m.store.EXPECT().Update(mock.Anything, mock.Anything).Return(nil).Maybe()
	runTx(m)
	expectSessionLocked(m)
	m.store.EXPECT().Record(mock.Anything, mock.MatchedBy(func(p Participant) bool {
		return p.TokenFamilyID == testTokenFamilyID
	})).Return(held, nil)
	in := loadInput()
	in.Session = liveStoreSession()
	in.Context = &SessionContext{SessionID: "sess-1", CheckpointID: "session"}
	loaded, err := svc.LoadCheckpoint(context.Background(), in)
	tokenFamilyID := loaded.TokenFamilyID
	return tokenFamilyID, err
}

// A load's grant carries the held family unless it is revoked; a failed check or replacement keeps it.
func (suite *ServiceTestSuite) TestLoadCheckpoint_ReturnsTheParticipantsTokenFamily() {
	cases := []struct {
		name       string
		held       string
		noRevoker  bool
		revoked    bool
		checkErr   error
		replaced   string
		replaceErr error
		want       string
	}{
		{name: "first join", held: testTokenFamilyID, want: testTokenFamilyID},
		{name: "rejoin keeps a live family", held: "tfid-existing", want: "tfid-existing"},
		{name: "rejoin replaces a revoked family", held: "tfid-existing", revoked: true, replaced: testTokenFamilyID,
			want: testTokenFamilyID},
		{name: "a concurrent replacement wins", held: "tfid-existing", revoked: true, replaced: "tfid-other",
			want: "tfid-other"},
		{name: "an unreadable deny list keeps the family", held: "tfid-existing", checkErr: errors.New("db down"),
			want: "tfid-existing"},
		{name: "a failed replacement keeps the revoked family", held: "tfid-existing", revoked: true,
			replaceErr: errors.New("participant gone"), want: "tfid-existing"},
		{name: "no revoker keeps the family", held: "tfid-existing", noRevoker: true, want: "tfid-existing"},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			svc, m := suite.newService()
			if !tc.noRevoker {
				revoker := NewCriteriaRevokerMock(suite.T())
				svc.criteriaRevoker = revoker
				if tc.held != testTokenFamilyID {
					revoker.EXPECT().IsTokenFamilyRevoked(mock.Anything, tc.held).Return(tc.revoked, tc.checkErr)
				}
			}
			if tc.revoked {
				m.store.EXPECT().ReplaceTokenFamily(mock.Anything, mock.MatchedBy(func(p Participant) bool {
					return p.SessionID == "sess-1" && p.AppID == "app-456" && p.TokenFamilyID == testTokenFamilyID
				}), tc.held).Return(tc.replaced, tc.replaceErr)
			}

			tokenFamilyID, err := suite.loadWithParticipant(svc, m, tc.held)

			suite.Require().NoError(err)
			suite.Equal(tc.want, tokenFamilyID)
		})
	}
}

// Without an application id nothing is recorded, and the grant keeps the family it was given.
func (suite *ServiceTestSuite) TestLoadCheckpoint_WithoutAnApplicationKeepsTheGivenFamily() {
	svc, m := suite.newService()
	m.store.EXPECT().Update(mock.Anything, mock.Anything).Return(nil).Maybe()
	in := loadInput()
	in.AppID = ""
	in.Session = liveStoreSession()
	in.Context = &SessionContext{SessionID: "sess-1", CheckpointID: "session"}

	loaded, err := svc.LoadCheckpoint(context.Background(), in)
	tokenFamilyID := loaded.TokenFamilyID

	suite.Require().NoError(err)
	suite.Equal(testTokenFamilyID, tokenFamilyID)
	m.store.AssertNotCalled(suite.T(), "Record", mock.Anything, mock.Anything)
}

func (suite *ServiceTestSuite) TestLoadCheckpoint_ThrottledRefreshSkipsUpdate() {
	svc, m := suite.newService()
	// The last persisted activity refresh is within the activity-refresh window, so the idle-slide
	// UPDATE is skipped. No Update expectation is set: the store mock fails the test if the throttled
	// path writes.
	recent := time.Now().UTC()
	m.store.EXPECT().GetByHandle(mock.Anything, "handle-abc").Return(&Session{
		SessionID: "sess-1", HandleID: "handle-abc", State: StateActive, LastActiveAt: recent,
	}, nil)
	m.store.EXPECT().GetByCheckpoint(mock.Anything, "sess-1", "session").
		Return(&SessionContext{SessionID: "sess-1"}, nil)
	runTx(m)
	expectSessionLocked(m)
	m.store.EXPECT().Record(mock.Anything, mock.Anything).Return("", nil)

	loaded, err := svc.LoadCheckpoint(context.Background(), noTFIDLoadInput())
	sess, sc := loaded.Session, loaded.Context
	suite.Require().NoError(err)

	suite.Require().NotNil(sess)
	suite.Require().NotNil(sc)
	suite.Equal(recent, sess.LastActiveAt, "a throttled load must leave the persisted last-active untouched")
}

func (suite *ServiceTestSuite) TestLoadCheckpoint_WritesAfterRefreshWindow() {
	svc, m := suite.newService()
	// The last persisted activity refresh is older than the activity-refresh window, so the activity refresh persists.
	stale := time.Now().UTC().Add(-2 * defaultActivityRefreshInterval)
	originalIdle := stale.Add(time.Minute)
	m.store.EXPECT().GetByHandle(mock.Anything, "handle-abc").Return(&Session{
		SessionID: "sess-1", HandleID: "handle-abc", State: StateActive,
		LastActiveAt: stale, IdleExpiresAt: originalIdle,
	}, nil)
	m.store.EXPECT().GetByCheckpoint(mock.Anything, "sess-1", "session").
		Return(&SessionContext{SessionID: "sess-1"}, nil)
	var updated *Session
	m.store.EXPECT().Update(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, s *Session) error { updated = s; return nil })
	runTx(m)
	expectSessionLocked(m)
	m.store.EXPECT().Record(mock.Anything, mock.Anything).Return("", nil)

	_, err := svc.LoadCheckpoint(context.Background(), noTFIDLoadInput())
	suite.Require().NoError(err)

	suite.Require().NotNil(updated, "an activity refresh past the throttle window must persist")
	suite.True(updated.LastActiveAt.After(stale), "last-active slides forward")
	suite.True(updated.IdleExpiresAt.After(originalIdle), "idle deadline slides forward")
}

func (suite *ServiceTestSuite) TestLoadCheckpoint_RefreshRecordsClientIP() {
	svc, m := suite.newService()
	stale := time.Now().UTC().Add(-2 * defaultActivityRefreshInterval)
	m.store.EXPECT().GetByHandle(mock.Anything, "handle-abc").Return(&Session{
		SessionID: "sess-1", HandleID: "handle-abc", State: StateActive,
		LastActiveAt: stale,
		Properties: SessionProperties{
			UserAgent: "Mozilla/5.0 (Macintosh) Chrome/140.0", CreationIP: "203.0.113.10",
			LastActiveIP: "203.0.113.10",
		},
	}, nil)
	m.store.EXPECT().GetByCheckpoint(mock.Anything, "sess-1", "session").
		Return(&SessionContext{SessionID: "sess-1"}, nil)
	var updated *Session
	m.store.EXPECT().Update(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, s *Session) error { updated = s; return nil })
	runTx(m)
	expectSessionLocked(m)
	m.store.EXPECT().Record(mock.Anything, mock.Anything).Return("", nil)

	in := noTFIDLoadInput()
	in.ClientInfo = ClientInfo{IP: "198.51.100.7", UserAgent: "Mozilla/5.0 (iPhone) Safari/17.0"}
	_, err := svc.LoadCheckpoint(context.Background(), in)
	suite.Require().NoError(err)

	suite.Require().NotNil(updated)
	suite.Equal("198.51.100.7", updated.Properties.LastActiveIP,
		"the refresh records where the session was reused from")
	suite.Equal("Mozilla/5.0 (Macintosh) Chrome/140.0", updated.Properties.UserAgent, "the User-Agent is write-once")
	suite.Equal("203.0.113.10", updated.Properties.CreationIP, "the creation IP is write-once")
}

func (suite *ServiceTestSuite) TestLoadCheckpoint_RefreshKeepsKnownIPWhenClientHasNone() {
	svc, m := suite.newService()
	stale := time.Now().UTC().Add(-2 * defaultActivityRefreshInterval)
	m.store.EXPECT().GetByHandle(mock.Anything, "handle-abc").Return(&Session{
		SessionID: "sess-1", HandleID: "handle-abc", State: StateActive,
		LastActiveAt: stale, Properties: SessionProperties{LastActiveIP: "203.0.113.10"},
	}, nil)
	m.store.EXPECT().GetByCheckpoint(mock.Anything, "sess-1", "session").
		Return(&SessionContext{SessionID: "sess-1"}, nil)
	var updated *Session
	m.store.EXPECT().Update(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, s *Session) error { updated = s; return nil })
	runTx(m)
	expectSessionLocked(m)
	m.store.EXPECT().Record(mock.Anything, mock.Anything).Return("", nil)

	_, err := svc.LoadCheckpoint(context.Background(), noTFIDLoadInput())
	suite.Require().NoError(err)

	suite.Require().NotNil(updated)
	suite.Equal("203.0.113.10", updated.Properties.LastActiveIP,
		"a request without client info must not erase a known IP")
}

// --- RecordActivity ---

func (suite *ServiceTestSuite) TestRecordActivity_SlidesIdleUnderThrottle() {
	svc, m := suite.newService()
	svc.timeouts = readTimeouts(suite.T())
	m.store.EXPECT().GetByID(mock.Anything, "sess-1").Return(liveStoreSession(), nil)
	var slide idleSlide
	m.store.EXPECT().SlideIdleDeadline(mock.Anything, "sess-1", mock.Anything).
		RunAndReturn(func(_ context.Context, _ string, s idleSlide) error {
			slide = s
			return nil
		})

	suite.Require().NoError(svc.RecordActivity(context.Background(), "sess-1"))

	now := slide.now
	suite.Equal(now.Add(newTimeouts(Config{}, deploymentLimits{}).Idle), slide.idleExpiresAt,
		"idle deadline moves a full idle window past now")
	suite.Equal(now.Add(-newTimeouts(Config{}, deploymentLimits{}).ActivityRefresh), slide.refreshedBefore,
		"writes are throttled by the refresh window")
	suite.Equal(now.Add(-newTimeouts(Config{}, deploymentLimits{}).Idle), slide.activeAfter,
		"a session idle past the timeout in effect is not slid")
	suite.Equal(now.Add(-newTimeouts(Config{}, deploymentLimits{}).Absolute), slide.createdAfter,
		"a session older than the absolute timeout in effect is not slid")
}

func (suite *ServiceTestSuite) TestRecordActivity_EmptySessionIDIsNoop() {
	svc, _ := suite.newService()

	suite.NoError(svc.RecordActivity(context.Background(), ""))
}

func (suite *ServiceTestSuite) TestRecordActivity_StoreError() {
	svc, m := suite.newService()
	m.store.EXPECT().GetByID(mock.Anything, "sess-1").Return(liveStoreSession(), nil)
	m.store.EXPECT().SlideIdleDeadline(mock.Anything, "sess-1", mock.Anything).
		Return(errors.New("db down"))

	suite.Error(svc.RecordActivity(context.Background(), "sess-1"))
}

// --- Terminate ---

func (suite *ServiceTestSuite) TestTerminate_DeletesSessionAndPurges() {
	svc, m := suite.newService()
	m.store.EXPECT().GetByHandle(mock.Anything, "handle-abc").Return(liveStoreSession(), nil)
	runTx(m)
	m.store.EXPECT().DeleteSession(mock.Anything, "sess-1").Return(true, nil)
	m.store.EXPECT().Delete(mock.Anything, "sess-1").Return(nil)
	m.store.EXPECT().DeleteBySessionID(mock.Anything, "sess-1").Return(nil, nil)

	got, err := svc.Terminate(context.Background(), "handle-abc", "flow-1")

	suite.Require().NoError(err)
	suite.Require().NotNil(got)
	suite.Equal("sess-1", got.SessionID, "the terminated session is returned")
}

func (suite *ServiceTestSuite) TestTerminate_RevokesParticipantFamilies() {
	m := &serviceMocks{
		store: newSessionStoreMock(suite.T()),
		tx:    transactionmock.NewTransactionerMock(suite.T()),
	}
	revoker := NewCriteriaRevokerMock(suite.T())
	svc := &service{
		store:           m.store,
		resolver:        newResolver(m.store, defaultTimeouts(suite.T())),
		transactioner:   m.tx,
		criteriaRevoker: revoker,
		timeouts:        defaultTimeouts(suite.T()),
		bus:             newDiscardingBus(suite.T()),
		logger:          log.GetLogger(),
	}

	m.store.EXPECT().GetByHandle(mock.Anything, "handle-abc").Return(liveStoreSession(), nil)
	runTx(m)
	m.store.EXPECT().DeleteSession(mock.Anything, "sess-1").Return(true, nil)
	m.store.EXPECT().Delete(mock.Anything, "sess-1").Return(nil)
	// Families are revoked from the rows the participant delete returns, one per participant.
	m.store.EXPECT().DeleteBySessionID(mock.Anything, "sess-1").Return([]Participant{
		{SessionID: "sess-1", AppID: "app-1", TokenFamilyID: "tfid-a"},
		{SessionID: "sess-1", AppID: "app-2", TokenFamilyID: "tfid-b"},
	}, nil)
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-a").Return(nil)
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-b").Return(nil)

	got, err := svc.Terminate(context.Background(), "handle-abc", "flow-1")

	suite.Require().NoError(err)
	suite.Require().NotNil(got)
	revoker.AssertExpectations(suite.T())
}

// Sign-out revokes the family of every organization unit an application signed in under.
func (suite *ServiceTestSuite) TestTerminate_RevokesTheFamilyOfEveryOURow() {
	svc, m, revoker := suite.newServiceWithRevoker()
	m.store.EXPECT().GetByHandle(mock.Anything, "handle-abc").Return(liveStoreSession(), nil)
	runTx(m)
	m.store.EXPECT().DeleteSession(mock.Anything, "sess-1").Return(true, nil)
	m.store.EXPECT().Delete(mock.Anything, "sess-1").Return(nil)
	m.store.EXPECT().DeleteBySessionID(mock.Anything, "sess-1").Return([]Participant{
		{SessionID: "sess-1", AppID: "app-1", OUID: "ou-x", TokenFamilyID: "tfid-x"},
		{SessionID: "sess-1", AppID: "app-1", OUID: "ou-y", TokenFamilyID: "tfid-y"},
	}, nil)
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-x").Return(nil).Once()
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-y").Return(nil).Once()

	_, err := svc.Terminate(context.Background(), "handle-abc", "flow-1")

	suite.Require().NoError(err)
}

// A participant that joins after a read of the session's participants is still among the rows the delete
// removes, so it is revoked and notified too.
func (suite *ServiceTestSuite) TestTerminate_RevokesAndNotifiesAParticipantThatJoinedBeforeTheDelete() {
	revoker := NewCriteriaRevokerMock(suite.T())
	svc, m, listener := suite.newServiceWithListener(revoker)
	early := Participant{SessionID: "sess-1", AppID: "app-1", TokenFamilyID: "tfid-a"}
	late := Participant{SessionID: "sess-1", AppID: "app-2", TokenFamilyID: "tfid-late"}

	m.store.EXPECT().GetByHandle(mock.Anything, "handle-abc").Return(liveStoreSession(), nil)
	runTx(m)
	// A read taken before the delete sees only the early participant.
	m.store.EXPECT().ListBySessionID(mock.Anything, "sess-1").Return([]Participant{early}, nil).Maybe()
	m.store.EXPECT().DeleteSession(mock.Anything, "sess-1").Return(true, nil)
	m.store.EXPECT().Delete(mock.Anything, "sess-1").Return(nil)
	m.store.EXPECT().DeleteBySessionID(mock.Anything, "sess-1").Return([]Participant{early, late}, nil)
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-a").Return(nil).Once()
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-late").Return(nil).Once()
	listener.EXPECT().OnEvent(mock.Anything, TerminatedSession{
		SessionID:    "sess-1",
		SubjectID:    "user-1",
		Participants: []Participant{early, late},
		Reason:       TerminationReasonSignOut,
	}).Once()

	_, err := svc.Terminate(context.Background(), "handle-abc", "flow-1")

	suite.Require().NoError(err)
}

// Subject-wide termination deletes sessions without enumerating token families: the caller's subject
// criterion already covers them, so a per-application revocation here would only add redundant rows.
// The pairing is enforced at flow-creation time, not here.
func (suite *ServiceTestSuite) TestTerminateByConsentID_RevokesAndDeletesOfflineSessions() {
	svc, m := suite.newService()
	revoker := NewCriteriaRevokerMock(suite.T())
	consentRevoked := false
	svc.criteriaRevoker = consentCriteriaRevokerAdapter{
		CriteriaRevoker: revoker,
		revokeConsent: func(_ context.Context, consentID string, tokenLifetime time.Duration) error {
			suite.Equal("consent-1", consentID)
			suite.Equal(90*24*time.Hour, tokenLifetime)
			consentRevoked = true
			return nil
		},
	}
	offline := Session{SessionID: "offline-1", Type: TypeOffline, SubjectID: "user-1"}
	svc.store = consentSessionStoreAdapter{sessionStore: m.store, sessions: []Session{offline}}
	runTx(m)
	m.store.EXPECT().DeleteSession(mock.Anything, "offline-1").Run(func(_ context.Context, _ string) {
		suite.True(consentRevoked, "consent-wide token revocation must precede session deletion")
	}).Return(true, nil)
	m.store.EXPECT().Delete(mock.Anything, "offline-1").Return(nil)
	m.store.EXPECT().DeleteBySessionID(mock.Anything, "offline-1").Return([]Participant{
		{SessionID: "offline-1", AppID: "app-1", TokenFamilyID: "tfid-offline"},
	}, nil)
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-offline").Return(nil).Once()

	err := svc.TerminateByConsentID(context.Background(), "consent-1")

	suite.Require().NoError(err)
	suite.True(consentRevoked, "consent-wide token revocation must precede session deletion")
	revoker.AssertExpectations(suite.T())
}

func (suite *ServiceTestSuite) TestTerminateBySubject_DeletesAllSessionsInOneTransaction() {
	m := &serviceMocks{
		store: newSessionStoreMock(suite.T()),
		tx:    transactionmock.NewTransactionerMock(suite.T()),
	}
	revoker := NewCriteriaRevokerMock(suite.T())
	svc := &service{
		store:           m.store,
		resolver:        newResolver(m.store, defaultTimeouts(suite.T())),
		transactioner:   m.tx,
		criteriaRevoker: revoker,
		timeouts:        defaultTimeouts(suite.T()),
		bus:             newDiscardingBus(suite.T()),
		logger:          log.GetLogger(),
	}

	sessions := []Session{{SessionID: "sess-1", SubjectID: "user-1"}, {SessionID: "sess-2", SubjectID: "user-1"}}
	m.store.EXPECT().ListBySubject(mock.Anything, "user-1").Return(sessions, nil)
	// One transaction covers the revocation and every session's deletes.
	m.tx.EXPECT().Transact(mock.Anything, mock.Anything).RunAndReturn(
		func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }).Once()
	expectLocked(m, sessions...)
	for _, sessionID := range []string{"sess-1", "sess-2"} {
		m.store.EXPECT().DeleteSession(mock.Anything, sessionID).Return(true, nil)
		m.store.EXPECT().Delete(mock.Anything, sessionID).Return(nil)
		m.store.EXPECT().DeleteBySessionID(mock.Anything, sessionID).Return([]Participant{
			{SessionID: sessionID, AppID: "app-1", TokenFamilyID: "tfid-" + sessionID},
		}, nil)
	}

	err := svc.TerminateBySubject(context.Background(), "user-1")

	suite.Require().NoError(err)
	// No token-family sweep: two sessions must not mean two revocation writes.
	revoker.AssertNotCalled(suite.T(), "RevokeTokenFamily", mock.Anything, mock.Anything)
	m.store.AssertNotCalled(suite.T(), "ListBySessionID", mock.Anything, mock.Anything)
}

// A failed delete rolls the whole batch back rather than leaving some sessions terminated.
func (suite *ServiceTestSuite) TestTerminateBySubject_DeleteFailureRollsBackBatch() {
	m := &serviceMocks{
		store: newSessionStoreMock(suite.T()),
		tx:    transactionmock.NewTransactionerMock(suite.T()),
	}
	svc := &service{
		store:         m.store,
		resolver:      newResolver(m.store, defaultTimeouts(suite.T())),
		transactioner: m.tx,
		timeouts:      defaultTimeouts(suite.T()),
		bus:           newDiscardingBus(suite.T()),
		logger:        log.GetLogger(),
	}

	listed := Session{SessionID: "sess-1", SubjectID: "user-1"}
	m.store.EXPECT().ListBySubject(mock.Anything, "user-1").Return([]Session{listed}, nil)
	m.tx.EXPECT().Transact(mock.Anything, mock.Anything).RunAndReturn(
		func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }).Once()
	expectLocked(m, listed)
	m.store.EXPECT().DeleteSession(mock.Anything, "sess-1").Return(false, errors.New("db down"))

	err := svc.TerminateBySubject(context.Background(), "user-1")

	suite.Require().Error(err)
}

// No sessions means no transaction at all.
func (suite *ServiceTestSuite) TestTerminateBySubject_NoSessionsIsNoOp() {
	m := &serviceMocks{
		store: newSessionStoreMock(suite.T()),
		tx:    transactionmock.NewTransactionerMock(suite.T()),
	}
	revoker := NewCriteriaRevokerMock(suite.T())
	svc := &service{
		store:           m.store,
		resolver:        newResolver(m.store, defaultTimeouts(suite.T())),
		transactioner:   m.tx,
		criteriaRevoker: revoker,
		timeouts:        defaultTimeouts(suite.T()),
		bus:             newDiscardingBus(suite.T()),
		logger:          log.GetLogger(),
	}

	m.store.EXPECT().ListBySubject(mock.Anything, "user-1").Return(nil, nil)

	suite.Require().NoError(svc.TerminateBySubject(context.Background(), "user-1"))
	m.tx.AssertNotCalled(suite.T(), "Transact", mock.Anything, mock.Anything)
}

func (suite *ServiceTestSuite) TestTerminateBySubject_EmptySubjectIsNoOp() {
	svc, m := suite.newService()

	suite.Require().NoError(svc.TerminateBySubject(context.Background(), ""))
	m.store.AssertNotCalled(suite.T(), "ListBySubject", mock.Anything, mock.Anything)
}

func (suite *ServiceTestSuite) TestTerminate_NoHandle() {
	svc, _ := suite.newService()

	got, err := svc.Terminate(context.Background(), "", "flow-1")

	suite.Require().NoError(err)
	suite.Nil(got)
}

func (suite *ServiceTestSuite) TestTerminate_MissingSessionIsNoOp() {
	svc, m := suite.newService()
	m.store.EXPECT().GetByHandle(mock.Anything, "handle-abc").Return(nil, nil)

	got, err := svc.Terminate(context.Background(), "handle-abc", "flow-1")

	suite.Require().NoError(err, "terminating an absent session must be an idempotent no-op")
	suite.Nil(got)
}

func (suite *ServiceTestSuite) TestTerminate_DifferentFlowErrors() {
	svc, m := suite.newService()
	s := liveStoreSession()
	s.FlowID = testOtherFlowID
	m.store.EXPECT().GetByHandle(mock.Anything, "handle-abc").Return(s, nil)

	got, err := svc.Terminate(context.Background(), "handle-abc", "flow-1")

	suite.Require().Error(err, "a handle grouped under a different flow must be an error")
	suite.Contains(err.Error(), "belongs to flow")
	suite.Nil(got)
}

func (suite *ServiceTestSuite) TestTerminate_DeleteError() {
	svc, m := suite.newService()
	m.store.EXPECT().GetByHandle(mock.Anything, "handle-abc").Return(liveStoreSession(), nil)
	runTx(m)
	m.store.EXPECT().DeleteSession(mock.Anything, mock.Anything).Return(false, errors.New("store down"))

	_, err := svc.Terminate(context.Background(), "handle-abc", "flow-1")

	suite.Require().Error(err)
	suite.Contains(err.Error(), "failed to terminate session")
}

func (suite *ServiceTestSuite) TestLastUsedOUID_LatestRowWithAnOUWins() {
	svc, m := suite.newService()
	earlier := time.Unix(1700000000, 0).UTC()
	m.store.EXPECT().ListBySessionID(mock.Anything, "sess-1").Return([]Participant{
		{SessionID: "sess-1", AppID: "app-1", OUID: "ou-old", LastActiveAt: earlier},
		{SessionID: "sess-1", AppID: "app-2", OUID: "ou-new", LastActiveAt: earlier.Add(2 * time.Minute)},
		{SessionID: "sess-1", AppID: "app-1", OUID: "ou-mid", LastActiveAt: earlier.Add(time.Minute)},
		{SessionID: "sess-1", AppID: "app-3", LastActiveAt: earlier.Add(3 * time.Minute)},
	}, nil)

	ouID, err := svc.lastUsedOUID(context.Background(), "sess-1")

	suite.Require().NoError(err)
	suite.Equal("ou-new", ouID)
}

// Rows with an equal last-active time keep the first one joined.
func (suite *ServiceTestSuite) TestLastUsedOUID_TieKeepsTheFirstJoined() {
	svc, m := suite.newService()
	at := time.Unix(1700000000, 0).UTC()
	m.store.EXPECT().ListBySessionID(mock.Anything, "sess-1").Return([]Participant{
		{SessionID: "sess-1", AppID: "app-1", OUID: "ou-first", LastActiveAt: at},
		{SessionID: "sess-1", AppID: "app-2", OUID: "ou-second", LastActiveAt: at},
	}, nil)

	ouID, err := svc.lastUsedOUID(context.Background(), "sess-1")

	suite.Require().NoError(err)
	suite.Equal("ou-first", ouID)
}

func (suite *ServiceTestSuite) TestLastUsedOUID_EmptyWithoutARowWithAnOU() {
	for name, participants := range map[string][]Participant{
		"only rows without one": {{SessionID: "sess-1", AppID: "app-1", LastActiveAt: time.Now().UTC()}},
		"no rows":               nil,
	} {
		suite.Run(name, func() {
			svc, m := suite.newService()
			m.store.EXPECT().ListBySessionID(mock.Anything, "sess-1").Return(participants, nil)

			ouID, err := svc.lastUsedOUID(context.Background(), "sess-1")

			suite.Require().NoError(err)
			suite.Empty(ouID)
		})
	}
}

func (suite *ServiceTestSuite) TestLastUsedOUID_ListError() {
	svc, m := suite.newService()
	m.store.EXPECT().ListBySessionID(mock.Anything, "sess-1").Return(nil, errors.New("db down"))

	_, err := svc.lastUsedOUID(context.Background(), "sess-1")

	suite.Require().Error(err)
	suite.Contains(err.Error(), "db down")
}

// newServiceWithRevoker builds a service wired to a criteria revoker, for the paths that revoke token
// families as part of a session write.
// reuseCtx returns a context carrying the sign-in boundary of app-1 that has decided ouID.
func reuseCtx(ouID string) context.Context {
	return authnprovidercm.WithSignInBoundary(context.Background(),
		authnprovidercm.SignInBoundary{OUID: ouID, ApplicationID: "app-1"})
}

// reusedSession is a session user-2 signed in with.
func reusedSession() *Session {
	return &Session{SessionID: "sess-1", SubjectID: "user-2"}
}

// withLastUsedOU makes the session's only participant one that signed in to ou-last.
func withLastUsedOU(m *serviceMocks) {
	m.store.EXPECT().ListBySessionID(mock.Anything, "sess-1").Return([]Participant{
		{SessionID: "sess-1", AppID: "app-1", OUID: "ou-last", LastActiveAt: time.Now().UTC()},
	}, nil).Once()
}

// eligibilityAsked returns an eligibility check asked once whether user-2 may land in ou-last, inside the
// boundary with no organization unit, answering eligible and svcErr.
func (suite *ServiceTestSuite) eligibilityAsked(eligible bool, svcErr *tidcommon.ServiceError) *OUEligibilityMock {
	e := NewOUEligibilityMock(suite.T())
	e.EXPECT().IsEligibleOU(mock.MatchedBy(func(c context.Context) bool {
		b, ok := authnprovidercm.SignInBoundaryFrom(c)
		return ok && b == authnprovidercm.SignInBoundary{ApplicationID: "app-1", EntityID: "user-2"}
	}), "ou-last").Return(eligible, svcErr).Once()
	return e
}

func (suite *ServiceTestSuite) TestReuseOU_FollowsTheLastUsedOUWhileTheSubjectIsEligible() {
	for name, eligible := range map[string]bool{"eligible": true, "not eligible": false} {
		suite.Run(name, func() {
			svc, m := suite.newService()
			withLastUsedOU(m)
			svc.ouEligibility = suite.eligibilityAsked(eligible, nil)

			ouID, reusable, err := svc.reuseOU(reuseCtx(""), reusedSession())

			suite.Require().NoError(err)
			suite.Equal(eligible, reusable)
			if eligible {
				suite.Equal("ou-last", ouID)
				return
			}
			suite.Empty(ouID)
		})
	}
}

func (suite *ServiceTestSuite) TestReuseOU_AuthenticatesWithoutALastUsedOU() {
	svc, m := suite.newService()
	m.store.EXPECT().ListBySessionID(mock.Anything, "sess-1").Return(nil, nil).Once()

	ouID, reusable, err := svc.reuseOU(reuseCtx(""), reusedSession())

	suite.Require().NoError(err)
	suite.False(reusable)
	suite.Empty(ouID)
}

// An unbounded sign-in has nothing to decide and reuses the session.
func (suite *ServiceTestSuite) TestReuseOU_UnboundedReusesTheSession() {
	svc, _ := suite.newService()

	ouID, reusable, err := svc.reuseOU(context.Background(), reusedSession())

	suite.Require().NoError(err)
	suite.True(reusable)
	suite.Empty(ouID)
}

// fixedOUEligibilityAsked returns an eligibility check asked once whether user-2 may land in ou-fixed, the
// organization unit the boundary fixed, answering eligible and svcErr.
func (suite *ServiceTestSuite) fixedOUEligibilityAsked(eligible bool,
	svcErr *tidcommon.ServiceError) *OUEligibilityMock {
	e := NewOUEligibilityMock(suite.T())
	e.EXPECT().IsEligibleOU(mock.MatchedBy(func(c context.Context) bool {
		b, ok := authnprovidercm.SignInBoundaryFrom(c)
		return ok && b == authnprovidercm.SignInBoundary{OUID: "ou-fixed", ApplicationID: "app-1", EntityID: "user-2"}
	}), "ou-fixed").Return(eligible, svcErr).Once()
	return e
}

// An organization unit already decided is never overridden: the session is reused there only while its subject
// may sign in to it, and the sign-in authenticates otherwise.
func (suite *ServiceTestSuite) TestReuseOU_FixedOUReusesOnlyForAnEligibleSubject() {
	for name, eligible := range map[string]bool{"eligible": true, "not eligible": false} {
		suite.Run(name, func() {
			svc, _ := suite.newService()
			svc.ouEligibility = suite.fixedOUEligibilityAsked(eligible, nil)

			ouID, reusable, err := svc.reuseOU(reuseCtx("ou-fixed"), reusedSession())

			suite.Require().NoError(err)
			suite.Equal(eligible, reusable)
			suite.Empty(ouID)
		})
	}
}

func (suite *ServiceTestSuite) TestReuseOU_Failures() {
	suite.Run("last-used organization unit", func() {
		svc, m := suite.newService()
		m.store.EXPECT().ListBySessionID(mock.Anything, "sess-1").Return(nil, errors.New("db down")).Once()

		_, reusable, err := svc.reuseOU(reuseCtx(""), reusedSession())

		suite.Require().Error(err)
		suite.False(reusable)
	})
	suite.Run("eligibility", func() {
		svc, m := suite.newService()
		withLastUsedOU(m)
		svc.ouEligibility = suite.eligibilityAsked(false, &tidcommon.InternalServerError)

		_, reusable, err := svc.reuseOU(reuseCtx(""), reusedSession())

		suite.Require().Error(err)
		suite.False(reusable)
		suite.Contains(err.Error(), "last-used organization unit")
	})
	suite.Run("fixed organization unit", func() {
		svc, _ := suite.newService()
		svc.ouEligibility = suite.fixedOUEligibilityAsked(false, &tidcommon.InternalServerError)

		_, reusable, err := svc.reuseOU(reuseCtx("ou-fixed"), reusedSession())

		suite.Require().Error(err)
		suite.False(reusable)
	})
}

// A sign-in that cannot reuse the session finds no checkpoint, so it authenticates.
func (suite *ServiceTestSuite) TestFindCheckpoint_NoneWhenTheSignInCannotReuseTheSession() {
	svc, m := suite.newService()
	m.store.EXPECT().GetByCheckpoint(mock.Anything, "sess-1", "session").
		Return(&SessionContext{SessionID: "sess-1", CheckpointID: "session"}, nil)
	m.store.EXPECT().ListBySessionID(mock.Anything, "sess-1").Return(nil, nil).Once()

	got, err := svc.FindCheckpoint(reuseCtx(""), reusedSession(), "session")

	suite.Require().NoError(err)
	suite.Nil(got)
}

// A bounded sign-in with no organization unit loads the checkpoint under the one it follows: the participant row
// records it, and the returned snapshot carries it for the flow, leaving the saved snapshot as it was.
func (suite *ServiceTestSuite) TestLoadCheckpoint_FollowsTheLastUsedOU() {
	svc, m := suite.newService()
	live := liveStoreSession()
	live.SubjectID = "user-2"
	m.store.EXPECT().GetByHandle(mock.Anything, "handle-abc").Return(live, nil)
	saved := &SessionContext{SessionID: "sess-1", CheckpointID: "session", RuntimeData: map[string]string{"k": "v"}}
	m.store.EXPECT().GetByCheckpoint(mock.Anything, "sess-1", "session").Return(saved, nil)
	m.store.EXPECT().Update(mock.Anything, mock.Anything).Return(nil).Maybe()
	withLastUsedOU(m)
	svc.ouEligibility = suite.eligibilityAsked(true, nil)
	var recorded Participant
	runTx(m)
	expectSessionLocked(m)
	m.store.EXPECT().Record(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, p Participant) (string, error) { recorded = p; return p.TokenFamilyID, nil })

	loaded, err := svc.LoadCheckpoint(reuseCtx(""), loadInput())
	sc := loaded.Context

	suite.Require().NoError(err)
	suite.Equal(map[string]string{"k": "v", common.RuntimeKeyOUID: "ou-last"}, sc.RuntimeData)
	suite.Equal("ou-last", recorded.OUID)
	suite.Equal(map[string]string{"k": "v"}, saved.RuntimeData)
}

func (suite *ServiceTestSuite) TestLoadCheckpoint_RefusesASignInThatCanNoLongerReuseTheSession() {
	svc, m := suite.newService()
	live := liveStoreSession()
	live.SubjectID = "user-2"
	m.store.EXPECT().GetByHandle(mock.Anything, "handle-abc").Return(live, nil)
	m.store.EXPECT().GetByCheckpoint(mock.Anything, "sess-1", "session").
		Return(&SessionContext{SessionID: "sess-1", CheckpointID: "session"}, nil)
	m.store.EXPECT().Update(mock.Anything, mock.Anything).Return(nil).Maybe()
	withLastUsedOU(m)
	svc.ouEligibility = suite.eligibilityAsked(false, nil)

	_, err := svc.LoadCheckpoint(reuseCtx(""), loadInput())

	suite.Require().Error(err)
	m.store.AssertNotCalled(suite.T(), "Record", mock.Anything, mock.Anything)
}

func (suite *ServiceTestSuite) newServiceWithRevoker() (*service, *serviceMocks, *CriteriaRevokerMock) {
	m := &serviceMocks{
		store: newSessionStoreMock(suite.T()),
		tx:    transactionmock.NewTransactionerMock(suite.T()),
	}
	revoker := NewCriteriaRevokerMock(suite.T())
	svc := &service{
		store:           m.store,
		resolver:        newResolver(m.store, defaultTimeouts(suite.T())),
		transactioner:   m.tx,
		criteriaRevoker: revoker,
		timeouts:        defaultTimeouts(suite.T()),
		bus:             newDiscardingBus(suite.T()),
		logger:          log.GetLogger(),
	}
	return svc, m, revoker
}

// expectSessionDetached makes the store lock the session, which user-1 holds, list its participants, and delete those
// of appID.
func expectSessionDetached(m *serviceMocks, sessionID, appID string, participants ...Participant) {
	m.store.EXPECT().LockSessionForDelete(mock.Anything, sessionID).
		Return(&Session{SessionID: sessionID, SubjectID: "user-1"}, nil).Once()
	m.store.EXPECT().ListBySessionID(mock.Anything, sessionID).Return(participants, nil).Once()
	for _, p := range participants {
		if p.AppID == appID {
			m.store.EXPECT().DeleteParticipant(mock.Anything, sessionID, appID, p.OUID).
				Return([]Participant{p}, nil).Once()
		}
	}
}

func (suite *ServiceTestSuite) TestDetachApplication_DetachesWithoutEndingSharedSessions() {
	svc, m, revoker := suite.newServiceWithRevoker()
	doomed := Participant{SessionID: "sess-1", AppID: "app-doomed", TokenFamilyID: "tfid-a"}

	m.store.EXPECT().ListByAppID(mock.Anything, "app-doomed").Return([]Participant{doomed}, nil)
	runTx(m)
	expectSessionDetached(m, "sess-1", "app-doomed", doomed,
		Participant{SessionID: "sess-1", AppID: "app-survivor", TokenFamilyID: "tfid-b"})
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-a").Return(nil)

	err := svc.DetachApplication(context.Background(), "app-doomed", TerminationReasonApplicationRemoved)

	suite.Require().NoError(err)
	m.store.AssertNotCalled(suite.T(), "DeleteSession", mock.Anything, mock.Anything)
	revoker.AssertNotCalled(suite.T(), "RevokeTokenFamily", mock.Anything, "tfid-b")
}

func (suite *ServiceTestSuite) TestDetachApplication_DeletesSessionWhenLastParticipantGoes() {
	svc, m, revoker := suite.newServiceWithRevoker()
	only := Participant{SessionID: "sess-1", AppID: "app-only", TokenFamilyID: "tfid-a"}

	m.store.EXPECT().ListByAppID(mock.Anything, "app-only").Return([]Participant{only}, nil)
	runTx(m)
	expectSessionDetached(m, "sess-1", "app-only", only)
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-a").Return(nil)
	expectDeleted(m, "sess-1")

	err := svc.DetachApplication(context.Background(), "app-only", TerminationReasonApplicationRemoved)

	suite.Require().NoError(err)
	m.store.AssertNotCalled(suite.T(), "GetByID", mock.Anything, mock.Anything)
}

// A participant the session's delete still returns is revoked and named in the announced end, as in every other
// termination, though the session's lock keeps a sign-in from joining.
func (suite *ServiceTestSuite) TestDetachApplication_RevokesAndNamesAParticipantTheSessionDeleteReturns() {
	revoker := NewCriteriaRevokerMock(suite.T())
	svc, m, listener := suite.newServiceWithListener(revoker)
	only := Participant{SessionID: "sess-1", AppID: "app-only", TokenFamilyID: "tfid-a"}
	joined := Participant{SessionID: "sess-1", AppID: "app-late", TokenFamilyID: "tfid-late"}

	m.store.EXPECT().ListByAppID(mock.Anything, "app-only").Return([]Participant{only}, nil)
	runTx(m)
	expectSessionDetached(m, "sess-1", "app-only", only)
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-a").Return(nil).Once()
	expectDeleted(m, "sess-1", joined)
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-late").Return(nil).Once()
	listener.EXPECT().OnEvent(mock.Anything, terminatedEvent(TerminatedSession{
		SessionID: "sess-1", SubjectID: "user-1", Participants: []Participant{joined},
		Reason: TerminationReasonApplicationRemoved, Bulk: true,
	})).Once()

	err := svc.DetachApplication(context.Background(), "app-only", TerminationReasonApplicationRemoved)

	suite.Require().NoError(err)
}

// The session is locked before its participants are read and deleted, all in one transaction, so a sign-in rejoining
// it waits for the detachment.
func (suite *ServiceTestSuite) TestDetachApplication_LocksTheSessionBeforeDeletingItsParticipant() {
	svc, m, revoker := suite.newServiceWithRevoker()
	doomed := Participant{SessionID: "sess-1", AppID: "app-doomed", TokenFamilyID: "tfid-a"}
	var locked bool

	m.store.EXPECT().ListByAppID(mock.Anything, "app-doomed").Return([]Participant{doomed}, nil)
	m.tx.EXPECT().Transact(mock.Anything, mock.Anything).RunAndReturn(
		func(ctx context.Context, fn func(context.Context) error) error {
			return fn(context.WithValue(ctx, txContextKey{}, true))
		}).Once()
	insideTx := mock.MatchedBy(func(ctx context.Context) bool { return ctx.Value(txContextKey{}) != nil })
	m.store.EXPECT().LockSessionForDelete(insideTx, "sess-1").RunAndReturn(
		func(context.Context, string) (*Session, error) {
			locked = true
			return liveStoreSession(), nil
		}).Once()
	m.store.EXPECT().ListBySessionID(insideTx, "sess-1").RunAndReturn(
		func(context.Context, string) ([]Participant, error) {
			suite.True(locked, "the session is locked before its participants are read")
			return []Participant{doomed, {SessionID: "sess-1", AppID: "app-survivor"}}, nil
		}).Once()
	m.store.EXPECT().DeleteParticipant(insideTx, "sess-1", "app-doomed", "").RunAndReturn(
		func(context.Context, string, string, string) ([]Participant, error) {
			suite.True(locked, "the session is locked before its participant is deleted")
			return []Participant{doomed}, nil
		}).Once()
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-a").Return(nil)

	suite.Require().NoError(svc.DetachApplication(context.Background(), "app-doomed",
		TerminationReasonApplicationRemoved))
}

// Each session is detached in a transaction of its own, so a failure leaves the sessions detached before it committed,
// audited and announced, and stops before the next one.
func (suite *ServiceTestSuite) TestDetachApplication_DetachesEachSessionInItsOwnTransaction() {
	svc, m, listener := suite.newServiceWithListener(nil)
	first := Participant{SessionID: "sess-a", AppID: "app-doomed"}
	failing := Participant{SessionID: "sess-b", AppID: "app-doomed"}
	untouched := Participant{SessionID: "sess-c", AppID: "app-doomed"}
	var committed []string

	m.store.EXPECT().ListByAppID(mock.Anything, "app-doomed").Return([]Participant{first, failing, untouched}, nil)
	m.tx.EXPECT().Transact(mock.Anything, mock.Anything).RunAndReturn(
		func(ctx context.Context, fn func(context.Context) error) error {
			if err := fn(ctx); err != nil {
				return err
			}
			committed = append(committed, "tx")
			return nil
		}).Twice()
	expectSessionDetached(m, "sess-a", "app-doomed", first)
	expectDeleted(m, "sess-a")
	m.store.EXPECT().LockSessionForDelete(mock.Anything, "sess-b").Return(nil, errors.New("db down")).Once()
	listener.EXPECT().OnEvent(mock.Anything, mock.MatchedBy(func(ended TerminatedSession) bool {
		return ended.SessionID == "sess-a"
	})).Once()

	err := svc.DetachApplication(context.Background(), "app-doomed", TerminationReasonApplicationRemoved)

	suite.Require().ErrorContains(err, "failed to remove session for the application")
	suite.Len(committed, 1, "only the session detached before the failure committed")
	m.store.AssertNotCalled(suite.T(), "LockSessionForDelete", mock.Anything, "sess-c")
}

// A session that expiry had already ended is cleaned up as any other, but neither audited nor announced.
func (suite *ServiceTestSuite) TestDetachApplication_AnnouncesNothingForAnExpiredSession() {
	revoker := NewCriteriaRevokerMock(suite.T())
	svc, m, listener := suite.newServiceWithListener(revoker)
	expired := Participant{SessionID: "sess-1", AppID: "app-only", TokenFamilyID: "tfid-a"}

	m.store.EXPECT().ListByAppID(mock.Anything, "app-only").Return([]Participant{expired}, nil)
	runTx(m)
	m.store.EXPECT().LockSessionForDelete(mock.Anything, "sess-1").Return(&Session{SessionID: "sess-1",
		SubjectID: "user-1", IdleExpiresAt: time.Now().Add(-time.Minute)}, nil).Once()
	m.store.EXPECT().ListBySessionID(mock.Anything, "sess-1").Return([]Participant{expired}, nil).Once()
	m.store.EXPECT().DeleteParticipant(mock.Anything, "sess-1", "app-only", "").
		Return([]Participant{expired}, nil).Once()
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-a").Return(nil).Once()
	expectDeleted(m, "sess-1")

	suite.Require().NoError(svc.DetachApplication(context.Background(), "app-only",
		TerminationReasonApplicationRemoved))
	listener.AssertNotCalled(suite.T(), "OnEvent", mock.Anything, mock.Anything)
}

// A session a termination removed first, or a participant a revocation removed first, is left to that change, which
// revoked, audited and announced it: the detachment revokes nothing more for it and audits no removal.
func (suite *ServiceTestSuite) TestDetachApplication_LeavesWhatAConcurrentChangeRemovedFirst() {
	for _, tc := range []struct {
		name   string
		expect func(m *serviceMocks)
	}{
		{"the session is gone", func(m *serviceMocks) {
			m.store.EXPECT().LockSessionForDelete(mock.Anything, "sess-1").Return(nil, nil).Once()
		}},
		{"the participant is gone", func(m *serviceMocks) {
			m.store.EXPECT().LockSessionForDelete(mock.Anything, "sess-1").Return(liveStoreSession(), nil).Once()
			m.store.EXPECT().ListBySessionID(mock.Anything, "sess-1").
				Return([]Participant{{SessionID: "sess-1", AppID: "app-other"}}, nil).Once()
		}},
	} {
		suite.Run(tc.name, func() {
			revoker := NewCriteriaRevokerMock(suite.T())
			svc, m, listener := suite.newServiceWithListener(revoker)
			// No expectation is set, so an audit event fails the case.
			svc.bus = eventbusmock.NewEventBusInterfaceMock(suite.T())
			m.store.EXPECT().ListByAppID(mock.Anything, "app-only").Return([]Participant{
				{SessionID: "sess-1", AppID: "app-only", TokenFamilyID: "tfid-a"},
			}, nil)
			runTx(m)
			tc.expect(m)

			suite.Require().NoError(svc.DetachApplication(context.Background(), "app-only",
				TerminationReasonApplicationRemoved))
			revoker.AssertNotCalled(suite.T(), "RevokeTokenFamily", mock.Anything, mock.Anything)
			m.store.AssertNotCalled(suite.T(), "DeleteParticipant", mock.Anything, mock.Anything, mock.Anything,
				mock.Anything)
			m.store.AssertNotCalled(suite.T(), "DeleteSession", mock.Anything, mock.Anything)
			listener.AssertNotCalled(suite.T(), "OnEvent", mock.Anything, mock.Anything)
		})
	}
}

// A failed step aborts the whole detachment, so its transaction rolls back every removal.
func (suite *ServiceTestSuite) TestDetachApplication_AFailedStepAbortsTheDetachment() {
	only := Participant{SessionID: "sess-1", AppID: "app-only", TokenFamilyID: "tfid-a"}
	for _, tc := range []struct {
		name   string
		expect func(m *serviceMocks, revoker *CriteriaRevokerMock)
	}{
		{"the lock fails", func(m *serviceMocks, _ *CriteriaRevokerMock) {
			m.store.EXPECT().LockSessionForDelete(mock.Anything, "sess-1").Return(nil, errors.New("db down"))
		}},
		{"the list fails", func(m *serviceMocks, _ *CriteriaRevokerMock) {
			m.store.EXPECT().LockSessionForDelete(mock.Anything, "sess-1").Return(liveStoreSession(), nil)
			m.store.EXPECT().ListBySessionID(mock.Anything, "sess-1").Return(nil, errors.New("db down"))
		}},
		{"the participant's delete fails", func(m *serviceMocks, _ *CriteriaRevokerMock) {
			m.store.EXPECT().LockSessionForDelete(mock.Anything, "sess-1").Return(liveStoreSession(), nil)
			m.store.EXPECT().ListBySessionID(mock.Anything, "sess-1").Return([]Participant{only}, nil)
			m.store.EXPECT().DeleteParticipant(mock.Anything, "sess-1", "app-only", "").
				Return(nil, errors.New("db down"))
		}},
		{"the revocation fails", func(m *serviceMocks, revoker *CriteriaRevokerMock) {
			expectSessionDetached(m, "sess-1", "app-only", only)
			revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-a").Return(errors.New("deny list unavailable"))
		}},
		{"the session's delete fails", func(m *serviceMocks, revoker *CriteriaRevokerMock) {
			expectSessionDetached(m, "sess-1", "app-only", only)
			revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-a").Return(nil)
			m.store.EXPECT().DeleteSession(mock.Anything, "sess-1").Return(false, errors.New("db down"))
		}},
	} {
		suite.Run(tc.name, func() {
			svc, m, revoker := suite.newServiceWithRevoker()
			m.store.EXPECT().ListByAppID(mock.Anything, "app-only").Return([]Participant{only}, nil)
			runTx(m)
			tc.expect(m, revoker)

			suite.Require().ErrorContains(svc.DetachApplication(context.Background(), "app-only",
				TerminationReasonApplicationRemoved), "failed to remove session for the application")
		})
	}
}

// Each organization unit the application signed in under is its own row: one transaction drops every row of the
// session and revokes each family, and the session ends once no other participant is left.
func (suite *ServiceTestSuite) TestDetachApplication_DetachesEveryOURow() {
	svc, m, revoker := suite.newServiceWithRevoker()
	underX := Participant{SessionID: "sess-1", AppID: "app-1", OUID: "ou-x", TokenFamilyID: "tfid-x"}
	underY := Participant{SessionID: "sess-1", AppID: "app-1", OUID: "ou-y", TokenFamilyID: "tfid-y"}

	m.store.EXPECT().ListByAppID(mock.Anything, "app-1").Return([]Participant{underX, underY}, nil)
	m.tx.EXPECT().Transact(mock.Anything, mock.Anything).RunAndReturn(
		func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }).Once()
	expectSessionDetached(m, "sess-1", "app-1", underX, underY)
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-x").Return(nil).Once()
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-y").Return(nil).Once()
	expectDeleted(m, "sess-1")

	err := svc.DetachApplication(context.Background(), "app-1", TerminationReasonApplicationRemoved)

	suite.Require().NoError(err)
}

// A row the application recorded in the session since its participation was listed, under another organization unit,
// is read under the lock and goes with the rest.
func (suite *ServiceTestSuite) TestDetachApplication_DetachesARowRecordedSinceTheList() {
	svc, m, revoker := suite.newServiceWithRevoker()
	listed := Participant{SessionID: "sess-1", AppID: "app-1", OUID: "ou-x", TokenFamilyID: "tfid-x"}
	recorded := Participant{SessionID: "sess-1", AppID: "app-1", OUID: "ou-y", TokenFamilyID: "tfid-y"}

	m.store.EXPECT().ListByAppID(mock.Anything, "app-1").Return([]Participant{listed}, nil)
	runTx(m)
	expectSessionDetached(m, "sess-1", "app-1", listed, recorded,
		Participant{SessionID: "sess-1", AppID: "app-other", TokenFamilyID: "tfid-other"})
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-x").Return(nil).Once()
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-y").Return(nil).Once()

	suite.Require().NoError(svc.DetachApplication(context.Background(), "app-1", TerminationReasonApplicationRemoved))
	revoker.AssertNotCalled(suite.T(), "RevokeTokenFamily", mock.Anything, "tfid-other")
	m.store.AssertNotCalled(suite.T(), "DeleteSession", mock.Anything, mock.Anything)
}

func (suite *ServiceTestSuite) TestDetachApplication_DetachesParticipationWithNoTokenFamily() {
	svc, m, revoker := suite.newServiceWithRevoker()
	embedded := Participant{SessionID: "sess-1", AppID: "app-embedded"}

	m.store.EXPECT().ListByAppID(mock.Anything, "app-embedded").Return([]Participant{embedded}, nil)
	runTx(m)
	expectSessionDetached(m, "sess-1", "app-embedded", embedded, Participant{SessionID: "sess-1", AppID: "app-other"})
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, "").Return(nil)

	err := svc.DetachApplication(context.Background(), "app-embedded", TerminationReasonApplicationRemoved)

	suite.Require().NoError(err)
}

func (suite *ServiceTestSuite) TestDetachApplication_NoParticipationIsANoOp() {
	svc, m, _ := suite.newServiceWithRevoker()

	m.store.EXPECT().ListByAppID(mock.Anything, "app-unused").Return(nil, nil)

	suite.Require().NoError(svc.DetachApplication(context.Background(), "app-unused",
		TerminationReasonApplicationRemoved))
	m.tx.AssertNotCalled(suite.T(), "Transact", mock.Anything, mock.Anything)
}

func (suite *ServiceTestSuite) TestDetachApplication_EmptyAppIDIsANoOp() {
	svc, m, _ := suite.newServiceWithRevoker()

	suite.Require().NoError(svc.DetachApplication(context.Background(), "", TerminationReasonApplicationRemoved))
	m.store.AssertNotCalled(suite.T(), "ListByAppID", mock.Anything, mock.Anything)
}

// A suspended application is told about every session it left, after commit: one that continues and one it was the
// last participant of, whose end is announced as well.
func (suite *ServiceTestSuite) TestDetachApplication_ASuspendedApplicationIsToldAboutEachSessionItLeft() {
	revoker := NewCriteriaRevokerMock(suite.T())
	svc, m, listener := suite.newServiceWithListener(revoker)
	continuing := Participant{SessionID: "sess-1", AppID: "app-held", TokenFamilyID: "tfid-1"}
	ending := Participant{SessionID: "sess-2", AppID: "app-held", TokenFamilyID: "tfid-2"}

	m.store.EXPECT().ListByAppID(mock.Anything, "app-held").Return([]Participant{continuing, ending}, nil)
	committed := false
	m.tx.EXPECT().Transact(mock.Anything, mock.Anything).RunAndReturn(
		func(ctx context.Context, fn func(context.Context) error) error {
			committed = false
			err := fn(ctx)
			committed = err == nil
			return err
		}).Twice()
	expectSessionDetached(m, "sess-1", "app-held", continuing,
		Participant{SessionID: "sess-1", AppID: "app-other", TokenFamilyID: "tfid-other"})
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-1").Return(nil).Once()
	expectSessionDetached(m, "sess-2", "app-held", ending)
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-2").Return(nil).Once()
	expectDeleted(m, "sess-2")
	for _, want := range []TerminatedSession{
		{SessionID: "sess-1", SubjectID: "user-1", Participants: []Participant{continuing},
			Reason: TerminationReasonApplicationSuspended, Bulk: true},
		{SessionID: "sess-2", SubjectID: "user-1", Participants: []Participant{ending},
			Reason: TerminationReasonApplicationSuspended, Bulk: true},
		{SessionID: "sess-2", SubjectID: "user-1", Reason: TerminationReasonApplicationSuspended, Bulk: true},
	} {
		listener.EXPECT().OnEvent(mock.Anything, terminatedEvent(want)).Run(func(context.Context, TerminatedSession) {
			suite.True(committed, "the application is told after the detachment commits")
		}).Once()
	}

	suite.Require().NoError(svc.DetachApplication(context.Background(), "app-held",
		TerminationReasonApplicationSuspended))
	revoker.AssertNotCalled(suite.T(), "RevokeTokenFamily", mock.Anything, "tfid-other")
}

// An application signed in to one session under two organization units is told once about it, with both rows.
func (suite *ServiceTestSuite) TestDetachApplication_ASuspendedApplicationIsToldOncePerSession() {
	revoker := NewCriteriaRevokerMock(suite.T())
	svc, m, listener := suite.newServiceWithListener(revoker)
	rows := []Participant{
		{SessionID: "sess-1", AppID: "app-held", OUID: "ou-x", TokenFamilyID: "tfid-x"},
		{SessionID: "sess-1", AppID: "app-held", OUID: "ou-y", TokenFamilyID: "tfid-y"},
	}
	remaining := []Participant{{SessionID: "sess-1", AppID: "app-other", TokenFamilyID: "tfid-other"}}

	m.store.EXPECT().ListByAppID(mock.Anything, "app-held").Return(rows, nil)
	runTx(m)
	expectSessionDetached(m, "sess-1", "app-held", append(slices.Clone(rows), remaining...)...)
	for _, row := range rows {
		revoker.EXPECT().RevokeTokenFamily(mock.Anything, row.TokenFamilyID).Return(nil).Once()
	}
	listener.EXPECT().OnEvent(mock.Anything, terminatedEvent(TerminatedSession{
		SessionID: "sess-1", SubjectID: "user-1", Participants: rows,
		Reason: TerminationReasonApplicationSuspended, Bulk: true,
	})).Once()

	suite.Require().NoError(svc.DetachApplication(context.Background(), "app-held",
		TerminationReasonApplicationSuspended))
}

// A session or participant a concurrent change removed first is left to that change, which told every participant it
// removed, so the suspended application isn't told about it again.
func (suite *ServiceTestSuite) TestDetachApplication_ASuspendedApplicationIsNotToldAboutWhatIsGone() {
	for _, tc := range []struct {
		name   string
		expect func(m *serviceMocks)
	}{
		{"the session is gone", func(m *serviceMocks) {
			m.store.EXPECT().LockSessionForDelete(mock.Anything, "sess-1").Return(nil, nil).Once()
		}},
		{"the participant is gone", func(m *serviceMocks) {
			m.store.EXPECT().LockSessionForDelete(mock.Anything, "sess-1").Return(liveStoreSession(), nil).Once()
			m.store.EXPECT().ListBySessionID(mock.Anything, "sess-1").
				Return([]Participant{{SessionID: "sess-1", AppID: "app-other"}}, nil).Once()
		}},
	} {
		suite.Run(tc.name, func() {
			svc, m, listener := suite.newServiceWithListener(NewCriteriaRevokerMock(suite.T()))
			m.store.EXPECT().ListByAppID(mock.Anything, "app-held").Return([]Participant{
				{SessionID: "sess-1", AppID: "app-held", TokenFamilyID: "tfid-1"},
			}, nil)
			runTx(m)
			tc.expect(m)

			suite.Require().NoError(svc.DetachApplication(context.Background(), "app-held",
				TerminationReasonApplicationSuspended))
			listener.AssertNotCalled(suite.T(), "OnEvent", mock.Anything, mock.Anything)
		})
	}
}

// A removed application isn't told about the sessions that continue without it, since its registration is gone.
func (suite *ServiceTestSuite) TestDetachApplication_ARemovedApplicationIsNotTold() {
	revoker := NewCriteriaRevokerMock(suite.T())
	svc, m, listener := suite.newServiceWithListener(revoker)
	doomed := Participant{SessionID: "sess-1", AppID: "app-doomed", TokenFamilyID: "tfid-1"}

	m.store.EXPECT().ListByAppID(mock.Anything, "app-doomed").Return([]Participant{doomed}, nil)
	runTx(m)
	expectSessionDetached(m, "sess-1", "app-doomed", doomed,
		Participant{SessionID: "sess-1", AppID: "app-other", TokenFamilyID: "tfid-other"})
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-1").Return(nil).Once()

	suite.Require().NoError(svc.DetachApplication(context.Background(), "app-doomed",
		TerminationReasonApplicationRemoved))
	listener.AssertNotCalled(suite.T(), "OnEvent", mock.Anything, mock.Anything)
}

// --- Termination listener ---

// newServiceWithListener wires a service with the given revoker (nil allowed) and a listener mock.
func (suite *ServiceTestSuite) newServiceWithListener(revoker CriteriaRevoker) (
	*service, *serviceMocks, *TerminationListenerMock) {
	svc, m := suite.newService()
	svc.criteriaRevoker = revoker
	svc.familiesEnforced = true
	listener := NewTerminationListenerMock(suite.T())
	suite.Require().NoError(svc.terminationTopic.Hook().Add(listener))
	return svc, m, listener
}

// terminatedEvent matches the announced termination, which carries a recorder only for a revocation, the one
// termination that returns how each application was asked.
func terminatedEvent(want TerminatedSession) any {
	return mock.MatchedBy(func(got TerminatedSession) bool {
		if (got.Notifications != nil) != (want.Reason == TerminationReasonSessionRevocation) {
			return false
		}
		got.Notifications = nil
		return reflect.DeepEqual(want, got)
	})
}

func (suite *ServiceTestSuite) TestTerminate_NotifiesListenerAfterCommit() {
	revoker := NewCriteriaRevokerMock(suite.T())
	svc, m, listener := suite.newServiceWithListener(revoker)
	participants := []Participant{
		{SessionID: "sess-1", AppID: "app-1", TokenFamilyID: "tfid-a"},
		{SessionID: "sess-1", AppID: "app-2", TokenFamilyID: "tfid-b"},
	}

	m.store.EXPECT().GetByHandle(mock.Anything, "handle-abc").Return(liveStoreSession(), nil)
	committed := false
	m.tx.EXPECT().Transact(mock.Anything, mock.Anything).RunAndReturn(
		func(ctx context.Context, fn func(context.Context) error) error {
			err := fn(ctx)
			committed = err == nil
			return err
		}).Once()
	m.store.EXPECT().DeleteSession(mock.Anything, "sess-1").Return(true, nil)
	m.store.EXPECT().Delete(mock.Anything, "sess-1").Return(nil)
	// The rows the participant delete returns serve both the revoker and the listener.
	m.store.EXPECT().DeleteBySessionID(mock.Anything, "sess-1").Return(participants, nil).Once()
	for _, tfid := range []string{"tfid-a", "tfid-b"} {
		revoker.EXPECT().RevokeTokenFamily(mock.Anything, tfid).Return(nil).Run(func(context.Context, string) {
			suite.False(committed, "families are revoked inside the terminating transaction")
		}).Once()
	}
	listener.EXPECT().OnEvent(mock.Anything, terminatedEvent(TerminatedSession{
		SessionID:    "sess-1",
		SubjectID:    "user-1",
		Participants: participants,
		Reason:       TerminationReasonSignOut,
	})).Run(func(context.Context, TerminatedSession) {
		suite.True(committed, "the listener must run after the terminating transaction")
	}).Once()

	got, err := svc.Terminate(context.Background(), "handle-abc", "flow-1")

	suite.Require().NoError(err)
	suite.Require().NotNil(got)
}

func (suite *ServiceTestSuite) TestTerminate_ListenerWithoutRevokerStillGetsParticipants() {
	svc, m, listener := suite.newServiceWithListener(nil)
	participants := []Participant{{SessionID: "sess-1", AppID: "app-1"}}

	m.store.EXPECT().GetByHandle(mock.Anything, "handle-abc").Return(liveStoreSession(), nil)
	runTx(m)
	m.store.EXPECT().DeleteSession(mock.Anything, "sess-1").Return(true, nil)
	m.store.EXPECT().Delete(mock.Anything, "sess-1").Return(nil)
	m.store.EXPECT().DeleteBySessionID(mock.Anything, "sess-1").Return(participants, nil)
	listener.EXPECT().OnEvent(mock.Anything, mock.MatchedBy(func(ended TerminatedSession) bool {
		return ended.SessionID == "sess-1" && len(ended.Participants) == 1 &&
			ended.Reason == TerminationReasonSignOut
	})).Once()

	_, err := svc.Terminate(context.Background(), "handle-abc", "flow-1")

	suite.Require().NoError(err)
}

func (suite *ServiceTestSuite) TestTerminate_TransactionFailureDoesNotNotify() {
	svc, m, listener := suite.newServiceWithListener(nil)
	m.store.EXPECT().GetByHandle(mock.Anything, "handle-abc").Return(liveStoreSession(), nil)
	runTx(m)
	m.store.EXPECT().DeleteSession(mock.Anything, "sess-1").Return(false, errors.New("db down"))

	_, err := svc.Terminate(context.Background(), "handle-abc", "flow-1")

	suite.Require().Error(err)
	listener.AssertNotCalled(suite.T(), "OnEvent", mock.Anything, mock.Anything)
}

func (suite *ServiceTestSuite) TestTerminate_ParticipantDeleteErrorFailsTheTermination() {
	revoker := NewCriteriaRevokerMock(suite.T())
	svc, m, listener := suite.newServiceWithListener(revoker)
	m.store.EXPECT().GetByHandle(mock.Anything, "handle-abc").Return(liveStoreSession(), nil)
	runTx(m)
	m.store.EXPECT().DeleteSession(mock.Anything, "sess-1").Return(true, nil)
	m.store.EXPECT().Delete(mock.Anything, "sess-1").Return(nil)
	m.store.EXPECT().DeleteBySessionID(mock.Anything, "sess-1").Return(nil, errors.New("db down"))

	_, err := svc.Terminate(context.Background(), "handle-abc", "flow-1")

	suite.Require().Error(err)
	suite.Contains(err.Error(), "failed to terminate session")
	revoker.AssertNotCalled(suite.T(), "RevokeTokenFamily", mock.Anything, mock.Anything)
	listener.AssertNotCalled(suite.T(), "OnEvent", mock.Anything, mock.Anything)
}

// A family that cannot be revoked fails the transaction, so the deletes roll back with it.
func (suite *ServiceTestSuite) TestTerminate_RevocationFailureFailsTheTermination() {
	revoker := NewCriteriaRevokerMock(suite.T())
	svc, m, listener := suite.newServiceWithListener(revoker)
	m.store.EXPECT().GetByHandle(mock.Anything, "handle-abc").Return(liveStoreSession(), nil)
	runTx(m)
	m.store.EXPECT().DeleteSession(mock.Anything, "sess-1").Return(true, nil)
	m.store.EXPECT().Delete(mock.Anything, "sess-1").Return(nil)
	m.store.EXPECT().DeleteBySessionID(mock.Anything, "sess-1").Return([]Participant{
		{SessionID: "sess-1", AppID: "app-1", TokenFamilyID: "tfid-a"},
	}, nil)
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-a").Return(errors.New("deny list unavailable"))

	_, err := svc.Terminate(context.Background(), "handle-abc", "flow-1")

	suite.Require().Error(err)
	suite.Contains(err.Error(), "failed to terminate session")
	listener.AssertNotCalled(suite.T(), "OnEvent", mock.Anything, mock.Anything)
}

func (suite *ServiceTestSuite) TestTerminateBySubject_NotifiesOncePerSessionAfterCommit() {
	svc, m, listener := suite.newServiceWithListener(nil)
	sessions := []Session{{SessionID: "sess-1", SubjectID: "user-1"}, {SessionID: "sess-2", SubjectID: "user-1"}}
	m.store.EXPECT().ListBySubject(mock.Anything, "user-1").Return(sessions, nil)
	expectLocked(m, sessions...)
	committed := false
	m.tx.EXPECT().Transact(mock.Anything, mock.Anything).RunAndReturn(
		func(ctx context.Context, fn func(context.Context) error) error {
			err := fn(ctx)
			committed = err == nil
			return err
		}).Once()
	for _, sessionID := range []string{"sess-1", "sess-2"} {
		m.store.EXPECT().DeleteSession(mock.Anything, sessionID).Return(true, nil)
		m.store.EXPECT().Delete(mock.Anything, sessionID).Return(nil)
	}
	// Each session's participant delete returns the rows that session's notification lists.
	m.store.EXPECT().DeleteBySessionID(mock.Anything, "sess-1").Return([]Participant{
		{SessionID: "sess-1", AppID: "app-1", TokenFamilyID: "tfid-a"},
		{SessionID: "sess-1", AppID: "app-2", TokenFamilyID: "tfid-b"},
	}, nil).Once()
	m.store.EXPECT().DeleteBySessionID(mock.Anything, "sess-2").Return([]Participant{
		{SessionID: "sess-2", AppID: "app-1", TokenFamilyID: "tfid-c"},
	}, nil).Once()
	var notified []TerminatedSession
	listener.EXPECT().OnEvent(mock.Anything, mock.Anything).Run(
		func(_ context.Context, ended TerminatedSession) {
			suite.True(committed, "listeners must run after the transaction commits")
			notified = append(notified, ended)
		}).Times(2)

	err := svc.TerminateBySubject(context.Background(), "user-1")

	suite.Require().NoError(err)
	suite.Require().Len(notified, 2)
	suite.Equal("sess-1", notified[0].SessionID)
	suite.Equal("user-1", notified[0].SubjectID)
	suite.Equal(TerminationReasonSubjectRevocation, notified[0].Reason)
	suite.Len(notified[0].Participants, 2, "participants are grouped by session")
	suite.Equal("sess-2", notified[1].SessionID)
	suite.Len(notified[1].Participants, 1)
	suite.Equal("tfid-c", notified[1].Participants[0].TokenFamilyID)
	m.store.AssertNotCalled(suite.T(), "ListBySessionID", mock.Anything, mock.Anything)
	m.store.AssertNotCalled(suite.T(), "ListBySessionIDs", mock.Anything, mock.Anything)
}

// A participant that joins after a read of the sessions' participants is still among the rows the delete
// removes, so the notification names it.
func (suite *ServiceTestSuite) TestTerminateBySubject_NotifiesAParticipantThatJoinedBeforeTheDelete() {
	svc, m, listener := suite.newServiceWithListener(nil)
	early := Participant{SessionID: "sess-1", AppID: "app-1", TokenFamilyID: "tfid-a"}
	late := Participant{SessionID: "sess-1", AppID: "app-2", TokenFamilyID: "tfid-late"}
	listed := Session{SessionID: "sess-1", SubjectID: "user-1"}
	m.store.EXPECT().ListBySubject(mock.Anything, "user-1").Return([]Session{listed}, nil)
	expectLocked(m, listed)
	// A read taken before the delete sees only the early participant.
	m.store.EXPECT().ListBySessionIDs(mock.Anything, []string{"sess-1"}).Return([]Participant{early}, nil).Maybe()
	runTx(m)
	m.store.EXPECT().DeleteSession(mock.Anything, "sess-1").Return(true, nil)
	m.store.EXPECT().Delete(mock.Anything, "sess-1").Return(nil)
	m.store.EXPECT().DeleteBySessionID(mock.Anything, "sess-1").Return([]Participant{early, late}, nil)
	listener.EXPECT().OnEvent(mock.Anything, TerminatedSession{
		SessionID:    "sess-1",
		SubjectID:    "user-1",
		Participants: []Participant{early, late},
		Reason:       TerminationReasonSubjectRevocation,
		Bulk:         true,
	}).Once()

	err := svc.TerminateBySubject(context.Background(), "user-1")

	suite.Require().NoError(err)
}

func (suite *ServiceTestSuite) TestTerminateBySubject_ParticipantDeleteErrorFailsTheBatch() {
	svc, m, listener := suite.newServiceWithListener(nil)
	m.store.EXPECT().ListBySubject(mock.Anything, "user-1").Return([]Session{{SessionID: "sess-1"}}, nil)
	runTx(m)
	expectLocked(m, Session{SessionID: "sess-1"})
	m.store.EXPECT().DeleteSession(mock.Anything, "sess-1").Return(true, nil)
	m.store.EXPECT().Delete(mock.Anything, "sess-1").Return(nil)
	m.store.EXPECT().DeleteBySessionID(mock.Anything, "sess-1").Return(nil, errors.New("db down"))

	err := svc.TerminateBySubject(context.Background(), "user-1")

	suite.Require().Error(err)
	suite.Contains(err.Error(), "failed to terminate subject sessions")
	listener.AssertNotCalled(suite.T(), "OnEvent", mock.Anything, mock.Anything)
}

func (suite *ServiceTestSuite) TestTerminateBySubject_TransactionFailureDoesNotNotify() {
	svc, m, listener := suite.newServiceWithListener(nil)
	m.store.EXPECT().ListBySubject(mock.Anything, "user-1").Return([]Session{{SessionID: "sess-1"}}, nil)
	runTx(m)
	m.store.EXPECT().LockSessionForDelete(mock.Anything, "sess-1").Return(nil, errors.New("db down")).Once()

	err := svc.TerminateBySubject(context.Background(), "user-1")

	suite.Require().Error(err)
	listener.AssertNotCalled(suite.T(), "OnEvent", mock.Anything, mock.Anything)
}

// A concurrent termination removed the row first, so this node stays silent and the other notifies.
func (suite *ServiceTestSuite) TestTerminate_DoesNotNotifyWhenAnotherTerminationRemovedTheRow() {
	svc, m, listener := suite.newServiceWithListener(nil)
	m.store.EXPECT().GetByHandle(mock.Anything, "handle-abc").Return(liveStoreSession(), nil)
	runTx(m)
	m.store.EXPECT().DeleteSession(mock.Anything, "sess-1").Return(false, nil)
	m.store.EXPECT().Delete(mock.Anything, "sess-1").Return(nil)
	m.store.EXPECT().DeleteBySessionID(mock.Anything, "sess-1").Return(nil, nil)

	got, err := svc.Terminate(context.Background(), "handle-abc", "flow-1")

	suite.Require().NoError(err)
	suite.Require().NotNil(got)
	listener.AssertNotCalled(suite.T(), "OnEvent", mock.Anything, mock.Anything)
}

// Only the sessions this call actually removed are announced; one already removed elsewhere is skipped.
func (suite *ServiceTestSuite) TestTerminateBySubject_NotifiesOnlyForRowsItRemoved() {
	svc, m, listener := suite.newServiceWithListener(nil)
	remaining := Session{SessionID: "sess-2", SubjectID: "user-1"}
	m.store.EXPECT().ListBySubject(mock.Anything, "user-1").Return([]Session{
		{SessionID: "sess-1", SubjectID: "user-1"}, remaining,
	}, nil)
	runTx(m)
	m.store.EXPECT().LockSessionForDelete(mock.Anything, "sess-1").Return(nil, nil).Once()
	expectLocked(m, remaining)
	m.store.EXPECT().DeleteSession(mock.Anything, "sess-2").Return(true, nil)
	m.store.EXPECT().Delete(mock.Anything, "sess-2").Return(nil)
	m.store.EXPECT().DeleteBySessionID(mock.Anything, "sess-2").Return([]Participant{
		{SessionID: "sess-2", AppID: "app-1"},
	}, nil)
	listener.EXPECT().OnEvent(mock.Anything, mock.MatchedBy(func(ended TerminatedSession) bool {
		return ended.SessionID == "sess-2"
	})).Once()

	err := svc.TerminateBySubject(context.Background(), "user-1")

	suite.Require().NoError(err)
}

// An expired session is deleted without a notification, since expiry already ended it.
func (suite *ServiceTestSuite) TestTerminateBySubject_NotifiesOnlyForLiveSessions() {
	svc, m, listener := suite.newServiceWithListener(nil)
	now := time.Now()
	sessions := []Session{
		{SessionID: "live", IdleExpiresAt: now.Add(time.Hour), AbsoluteExpiresAt: now.Add(2 * time.Hour)},
		{SessionID: "idle", IdleExpiresAt: now.Add(-time.Minute), AbsoluteExpiresAt: now.Add(time.Hour)},
		{SessionID: "ended", IdleExpiresAt: now.Add(time.Hour), AbsoluteExpiresAt: now.Add(-time.Minute)},
		// Within its stored deadlines, but idle longer than the timeout in effect allows.
		{SessionID: "shortened", LastActiveAt: now.Add(-31 * 24 * time.Hour), IdleExpiresAt: now.Add(time.Hour),
			AbsoluteExpiresAt: now.Add(2 * time.Hour)},
	}
	m.store.EXPECT().ListBySubject(mock.Anything, "user-1").Return(sessions, nil)
	runTx(m)
	expectLocked(m, sessions...)
	for _, sessionID := range []string{"live", "idle", "ended", "shortened"} {
		m.store.EXPECT().DeleteSession(mock.Anything, sessionID).Return(true, nil)
		m.store.EXPECT().Delete(mock.Anything, sessionID).Return(nil)
		m.store.EXPECT().DeleteBySessionID(mock.Anything, sessionID).Return([]Participant{
			{SessionID: sessionID, AppID: "app-1"},
		}, nil)
	}
	listener.EXPECT().OnEvent(mock.Anything, mock.MatchedBy(func(ended TerminatedSession) bool {
		return ended.SessionID == "live"
	})).Once()

	err := svc.TerminateBySubject(context.Background(), "user-1")

	suite.Require().NoError(err)
}

// Expiry is judged at a time taken before the sessions are read, so a session whose deadline passes after that, live
// when it was read and deleted, is still notified. The deadline is set inside the read, after the service took its
// time, and has passed before the read returns, so the case doesn't hang on the scheduler.
func (suite *ServiceTestSuite) TestTerminateBySubject_JudgesExpiryBeforeTheRead() {
	svc, m, listener := suite.newServiceWithListener(nil)
	var listed Session
	m.store.EXPECT().ListBySubject(mock.Anything, "user-1").RunAndReturn(
		func(context.Context, string) ([]Session, error) {
			now := time.Now()
			listed = Session{SessionID: "sess-expiring", SubjectID: "user-1", LastActiveAt: now, CreatedAt: now,
				IdleExpiresAt: now.Add(time.Millisecond), AbsoluteExpiresAt: now.Add(time.Hour)}
			time.Sleep(2 * time.Millisecond)
			return []Session{listed}, nil
		})
	runTx(m)
	m.store.EXPECT().LockSessionForDelete(mock.Anything, "sess-expiring").RunAndReturn(
		func(context.Context, string) (*Session, error) { return &listed, nil }).Once()
	m.store.EXPECT().DeleteSession(mock.Anything, "sess-expiring").Return(true, nil)
	m.store.EXPECT().Delete(mock.Anything, "sess-expiring").Return(nil)
	m.store.EXPECT().DeleteBySessionID(mock.Anything, "sess-expiring").
		Return([]Participant{{SessionID: "sess-expiring", AppID: "app-1"}}, nil)
	listener.EXPECT().OnEvent(mock.Anything, mock.MatchedBy(func(ended TerminatedSession) bool {
		return ended.SessionID == "sess-expiring"
	})).Once()

	suite.Require().NoError(svc.TerminateBySubject(context.Background(), "user-1"))
}

// Expiry is judged on the row the delete removes, so a session that had idled out when it was read, and that a
// re-authentication revived before the delete, is notified.
func (suite *ServiceTestSuite) TestTerminateBySubject_JudgesExpiryOnTheRowItDeletes() {
	svc, m, listener := suite.newServiceWithListener(nil)
	now := time.Now()
	idled := Session{SessionID: "sess-revived", SubjectID: "user-1", IdleExpiresAt: now.Add(-time.Minute),
		AbsoluteExpiresAt: now.Add(time.Hour)}
	revived := idled
	revived.LastActiveAt, revived.IdleExpiresAt = now, now.Add(time.Hour)
	m.store.EXPECT().ListBySubject(mock.Anything, "user-1").Return([]Session{idled}, nil)
	runTx(m)
	expectLocked(m, revived)
	expectDeleted(m, "sess-revived", Participant{SessionID: "sess-revived", AppID: "app-1"})
	listener.EXPECT().OnEvent(mock.Anything, mock.MatchedBy(func(ended TerminatedSession) bool {
		return ended.SessionID == "sess-revived"
	})).Once()

	suite.Require().NoError(svc.TerminateBySubject(context.Background(), "user-1"))
}

// --- CreateOffline ---

func offlineInput() CreateOfflineInput {
	return CreateOfflineInput{
		SessionID: "offline-1", OriginSessionID: "interactive-1", SubjectID: "user-1",
		SubjectCategory: providers.EntityCategoryUser, AppID: "app-123", TokenFamilyID: "tfid-offline", ConsentID: "consent-1",
		ClientInfo: ClientInfo{IP: "203.0.113.11", UserAgent: "Offline client"},
	}
}

func (suite *ServiceTestSuite) TestCreateOffline_RecordsIndependentSessionAndParticipant() {
	svc, m := suite.newService()
	svc.timeouts = readTimeoutsTwice(suite.T())
	runTx(m)
	origin := Session{
		SessionID: "interactive-1", Type: TypeDirect, SubjectID: "user-1", FlowID: "flow-1", FlowVersion: 4,
		State: StateActive, IdleExpiresAt: time.Now().Add(time.Hour), AbsoluteExpiresAt: time.Now().Add(8 * time.Hour),
	}
	m.store.EXPECT().LockSessionForDelete(mock.Anything, "interactive-1").Return(&origin, nil)
	var created Session
	m.store.EXPECT().Create(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, sess Session) (bool, error) { created = sess; return true, nil })
	var recorded Participant
	m.store.EXPECT().Record(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, p Participant) (string, error) { recorded = p; return p.TokenFamilyID, nil })

	err := svc.CreateOffline(context.Background(), offlineInput())

	suite.Require().NoError(err)
	suite.Equal(TypeOffline, created.Type)
	suite.Equal("interactive-1", created.OriginSessionID)
	suite.Equal("consent-1", created.Properties.ConsentID)
	suite.Equal("user-1", created.SubjectID)
	suite.Equal("flow-1", created.FlowID)
	suite.Equal(4, created.FlowVersion)
	suite.True(created.AbsoluteExpiresAt.After(time.Now().Add(80 * 24 * time.Hour)))
	suite.Equal("offline-1", recorded.SessionID)
	suite.Equal("tfid-offline", recorded.TokenFamilyID)
}

func (suite *ServiceTestSuite) TestCreateOffline_CapsSessionAtConsentExpiry() {
	svc, m := suite.newService()
	svc.timeouts = readTimeoutsTwice(suite.T())
	runTx(m)
	now := time.Now().UTC()
	consentExpiry := now.Add(48 * time.Hour)
	origin := Session{
		SessionID: "interactive-1", Type: TypeDirect, SubjectID: "user-1", FlowID: "flow-1", FlowVersion: 4,
		State: StateActive, IdleExpiresAt: now.Add(time.Hour), AbsoluteExpiresAt: now.Add(8 * time.Hour),
	}
	m.store.EXPECT().LockSessionForDelete(mock.Anything, "interactive-1").Return(&origin, nil)
	var created Session
	m.store.EXPECT().Create(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, sess Session) (bool, error) { created = sess; return true, nil })
	m.store.EXPECT().Record(mock.Anything, mock.Anything).Return("tfid-offline", nil)

	in := offlineInput()
	in.ConsentExpiry = consentExpiry
	err := svc.CreateOffline(context.Background(), in)

	suite.Require().NoError(err)
	suite.WithinDuration(consentExpiry, created.AbsoluteExpiresAt, time.Second)
	suite.True(created.IdleExpiresAt.Before(created.AbsoluteExpiresAt) ||
		created.IdleExpiresAt.Equal(created.AbsoluteExpiresAt))
}

func (suite *ServiceTestSuite) TestCreateOffline_RejectsExpiredConsent() {
	svc, m := suite.newService()
	svc.timeouts = readTimeoutsTwice(suite.T())
	runTx(m)
	now := time.Now().UTC()
	origin := Session{
		SessionID: "interactive-1", Type: TypeDirect, SubjectID: "user-1", FlowID: "flow-1", FlowVersion: 4,
		State: StateActive, IdleExpiresAt: now.Add(time.Hour), AbsoluteExpiresAt: now.Add(8 * time.Hour),
	}
	m.store.EXPECT().LockSessionForDelete(mock.Anything, "interactive-1").Return(&origin, nil)

	in := offlineInput()
	in.ConsentExpiry = now.Add(-time.Second)
	err := svc.CreateOffline(context.Background(), in)

	suite.Error(err)
	m.store.AssertNotCalled(suite.T(), "Create", mock.Anything, mock.Anything)
}

func (suite *ServiceTestSuite) TestCreateOffline_RefusesNonInteractiveOrigin() {
	svc, m := suite.newService()
	svc.timeouts = readTimeouts(suite.T())
	runTx(m)
	origin := Session{
		SessionID: "interactive-1", Type: TypeOffline, SubjectID: "user-1", State: StateActive,
		IdleExpiresAt: time.Now().Add(time.Hour), AbsoluteExpiresAt: time.Now().Add(8 * time.Hour),
	}
	m.store.EXPECT().LockSessionForDelete(mock.Anything, "interactive-1").Return(&origin, nil)

	err := svc.CreateOffline(context.Background(), offlineInput())

	suite.Error(err)
	m.store.AssertNotCalled(suite.T(), "Create", mock.Anything, mock.Anything)
}

// --- CreateDirect ---

func directInput() CreateDirectInput {
	return CreateDirectInput{
		SessionID: "direct-1", SubjectID: "user-1", FlowID: "flow-1", FlowVersion: 3, AppID: "app-123",
		TokenFamilyID: "tfid-1",
		ClientInfo:    ClientInfo{IP: "203.0.113.10", UserAgent: "Mozilla/5.0 (Macintosh) Chrome/140.0"},
	}
}

func (suite *ServiceTestSuite) TestCreateDirect_RecordsTheSessionAndItsParticipant() {
	svc, m := suite.newService()
	svc.timeouts = readTimeouts(suite.T())
	runTx(m)
	var created Session
	m.store.EXPECT().Create(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, s Session) (bool, error) { created = s; return true, nil })
	var recorded Participant
	m.store.EXPECT().Record(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, p Participant) (string, error) { recorded = p; return p.TokenFamilyID, nil })

	err := svc.CreateDirect(context.Background(), directInput())

	suite.Require().NoError(err)
	suite.Equal("direct-1", created.SessionID)
	suite.Equal(TypeDirect, created.Type)
	suite.Equal("user-1", created.SubjectID)
	suite.Equal("flow-1", created.FlowID)
	suite.Equal(3, created.FlowVersion)
	suite.Empty(created.FlowExecutionID, "a direct session records no flow execution")
	suite.Empty(created.HandleID, "a direct session has no handle to resume it by")
	suite.Equal(StateActive, created.State)
	defaults := newTimeouts(Config{}, deploymentLimits{})
	suite.Equal(created.CreatedAt.Add(defaults.Idle), created.IdleExpiresAt)
	suite.Equal(created.CreatedAt.Add(defaults.Absolute), created.AbsoluteExpiresAt)
	suite.Equal("Mozilla/5.0 (Macintosh) Chrome/140.0", created.Properties.UserAgent)
	suite.Equal("203.0.113.10", created.Properties.CreationIP)
	suite.Equal("203.0.113.10", created.Properties.LastActiveIP)
	suite.Equal(Participant{SessionID: "direct-1", AppID: "app-123", TokenFamilyID: "tfid-1",
		FirstJoinedAt: created.CreatedAt, LastActiveAt: created.CreatedAt}, recorded)
}

func (suite *ServiceTestSuite) TestCreateDirect_RecordsTheParticipantUnderItsOU() {
	svc, m := suite.newService()
	svc.ouEligibility = suite.subjectMaySignIn(true)
	runTx(m)
	m.store.EXPECT().Create(mock.Anything, mock.Anything).Return(true, nil)
	var recorded Participant
	m.store.EXPECT().Record(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, p Participant) (string, error) { recorded = p; return p.TokenFamilyID, nil })

	err := svc.CreateDirect(boundaryContext("ou-x"), directInput())

	suite.Require().NoError(err)
	suite.Equal("ou-x", recorded.OUID)
}

func (suite *ServiceTestSuite) TestCreateDirect_FailsWhenTheOUCannotBeChecked() {
	svc, m := suite.newService()
	e := NewOUEligibilityMock(suite.T())
	e.EXPECT().IsEligibleOU(mock.Anything, "ou-x").Return(false, &tidcommon.InternalServerError).Once()
	svc.ouEligibility = e

	err := svc.CreateDirect(boundaryContext("ou-x"), directInput())

	suite.Error(err)
	m.store.AssertNotCalled(suite.T(), "Create", mock.Anything, mock.Anything)
}

func (suite *ServiceTestSuite) TestCreateDirect_FailsWhenTheSessionCannotBeWritten() {
	svc, m := suite.newService()
	runTx(m)
	m.store.EXPECT().Create(mock.Anything, mock.Anything).Return(false, errors.New("db down"))

	err := svc.CreateDirect(context.Background(), directInput())

	suite.Error(err)
	m.store.AssertNotCalled(suite.T(), "Record", mock.Anything, mock.Anything)
}

// A session whose participant can't be written would hold a grant no sign-out could revoke, so it fails.
func (suite *ServiceTestSuite) TestCreateDirect_FailsWhenTheParticipantCannotBeWritten() {
	svc, m := suite.newService()
	runTx(m)
	m.store.EXPECT().Create(mock.Anything, mock.Anything).Return(true, nil)
	m.store.EXPECT().Record(mock.Anything, mock.Anything).Return("", errors.New("db down"))

	err := svc.CreateDirect(context.Background(), directInput())

	suite.Error(err)
}

// noOU is the organization unit scope of a listing that reaches every unit.
var noOU *string

// listNow is the time the listing tests read live sessions at.
var listNow = time.Date(2026, 6, 16, 10, 0, 0, 0, time.UTC)

func liveListedSession(id string) Session {
	return Session{
		SessionID:         id,
		SubjectID:         "user-1",
		State:             StateActive,
		IdleExpiresAt:     listNow.Add(time.Minute),
		AbsoluteExpiresAt: listNow.Add(time.Hour),
	}
}

func (suite *ServiceTestSuite) TestListLiveBySubject_GroupsParticipantsBySession() {
	svc, m := suite.newService()
	ctx := context.Background()
	m.store.EXPECT().CountLiveBySubject(ctx, "user-1", noOU, listNow).Return(5, nil)
	m.store.EXPECT().ListLiveBySubject(ctx, "user-1", noOU, listNow, 2, 2).
		Return([]Session{liveListedSession("sess-2"), liveListedSession("sess-1")}, nil)
	m.store.EXPECT().ListBySessionIDs(ctx, []string{"sess-2", "sess-1"}).Return([]Participant{
		{SessionID: "sess-1", AppID: "app-a"},
		{SessionID: "sess-2", AppID: "app-b"},
		{SessionID: "sess-1", AppID: "app-c"},
	}, nil)

	page, err := svc.listLiveBySubject(ctx, "user-1", noOU, listNow, 2, 2)

	suite.NoError(err)
	suite.Equal(5, page.TotalResults)
	suite.Require().Len(page.Sessions, 2)
	suite.Equal("sess-2", page.Sessions[0].SessionID, "the store's order is kept")
	suite.Equal([]Participant{{SessionID: "sess-2", AppID: "app-b"}}, page.Sessions[0].Participants)
	suite.Equal([]Participant{{SessionID: "sess-1", AppID: "app-a"}, {SessionID: "sess-1", AppID: "app-c"}},
		page.Sessions[1].Participants)
}

// Under an organization unit, only the sessions and participants of that unit are listed.
func (suite *ServiceTestSuite) TestListLiveByApp_KeepsOnlyTheOUsParticipants() {
	svc, m := suite.newService()
	ctx := context.Background()
	m.store.EXPECT().CountLiveByApp(ctx, "app-2", new("ou-1"), listNow).Return(6, nil)
	m.store.EXPECT().ListLiveByApp(ctx, "app-2", new("ou-1"), listNow, 10, 5).
		Return([]Session{liveListedSession("sess-1")}, nil)
	m.store.EXPECT().ListBySessionIDs(ctx, []string{"sess-1"}).Return([]Participant{
		{SessionID: "sess-1", AppID: "app-2", OUID: "ou-1"},
		{SessionID: "sess-1", AppID: "app-2", OUID: "ou-2"},
		{SessionID: "sess-1", AppID: "app-1"},
	}, nil)

	page, err := svc.listLiveByApp(ctx, "app-2", new("ou-1"), listNow, 10, 5)

	suite.NoError(err)
	suite.Equal(6, page.TotalResults)
	suite.Require().Len(page.Sessions, 1)
	suite.Equal([]Participant{{SessionID: "sess-1", AppID: "app-2", OUID: "ou-1"}},
		page.Sessions[0].Participants)
}

// A scope of no organization unit keeps only the participants recorded under none.
func (suite *ServiceTestSuite) TestListLiveBySubject_NoOUScopeKeepsOnlyNoOUParticipants() {
	svc, m := suite.newService()
	ctx := context.Background()
	m.store.EXPECT().CountLiveBySubject(ctx, "user-2", new(""), listNow).Return(1, nil)
	m.store.EXPECT().ListLiveBySubject(ctx, "user-2", new(""), listNow, 30, 0).
		Return([]Session{liveListedSession("sess-1")}, nil)
	m.store.EXPECT().ListBySessionIDs(ctx, []string{"sess-1"}).Return([]Participant{
		{SessionID: "sess-1", AppID: "app-1"},
		{SessionID: "sess-1", AppID: "app-1", OUID: "ou-1"},
	}, nil)

	page, err := svc.listLiveBySubject(ctx, "user-2", new(""), listNow, 30, 0)

	suite.NoError(err)
	suite.Require().Len(page.Sessions, 1)
	suite.Equal([]Participant{{SessionID: "sess-1", AppID: "app-1"}}, page.Sessions[0].Participants)
}

// An offset at or past the total reads no page, so a deep offset costs only the count.
func (suite *ServiceTestSuite) TestListLive_OffsetPastTotalSkipsTheListing() {
	svc, m := suite.newService()
	ctx := context.Background()
	m.store.EXPECT().CountLiveByApp(ctx, "app-1", noOU, listNow).Return(0, nil)
	m.store.EXPECT().CountLiveBySubject(ctx, "user-1", noOU, listNow).Return(3, nil)

	empty, err := svc.listLiveByApp(ctx, "app-1", noOU, listNow, 30, 0)
	suite.NoError(err)
	suite.Zero(empty.TotalResults)
	suite.NotNil(empty.Sessions)
	suite.Empty(empty.Sessions)

	past, err := svc.listLiveBySubject(ctx, "user-1", noOU, listNow, 30, 1000000)
	suite.NoError(err)
	suite.Equal(3, past.TotalResults, "the total is still reported")
	suite.NotNil(past.Sessions)
	suite.Empty(past.Sessions)
}

func (suite *ServiceTestSuite) TestListLive_StoreErrors() {
	ctx := context.Background()
	storeErr := errors.New("db down")

	suite.Run("count by subject", func() {
		svc, m := suite.newService()
		m.store.EXPECT().CountLiveBySubject(ctx, "user-1", noOU, listNow).Return(0, storeErr)
		_, err := svc.listLiveBySubject(ctx, "user-1", noOU, listNow, 30, 0)
		suite.ErrorIs(err, storeErr)
	})
	suite.Run("list by subject", func() {
		svc, m := suite.newService()
		m.store.EXPECT().CountLiveBySubject(ctx, "user-1", noOU, listNow).Return(1, nil)
		m.store.EXPECT().ListLiveBySubject(ctx, "user-1", noOU, listNow, 30, 0).Return(nil, storeErr)
		_, err := svc.listLiveBySubject(ctx, "user-1", noOU, listNow, 30, 0)
		suite.ErrorIs(err, storeErr)
	})
	suite.Run("count by app", func() {
		svc, m := suite.newService()
		m.store.EXPECT().CountLiveByApp(ctx, "app-1", noOU, listNow).Return(0, storeErr)
		_, err := svc.listLiveByApp(ctx, "app-1", noOU, listNow, 30, 0)
		suite.ErrorIs(err, storeErr)
	})
	suite.Run("list by app", func() {
		svc, m := suite.newService()
		m.store.EXPECT().CountLiveByApp(ctx, "app-1", noOU, listNow).Return(1, nil)
		m.store.EXPECT().ListLiveByApp(ctx, "app-1", noOU, listNow, 30, 0).Return(nil, storeErr)
		_, err := svc.listLiveByApp(ctx, "app-1", noOU, listNow, 30, 0)
		suite.ErrorIs(err, storeErr)
	})
	suite.Run("participants", func() {
		svc, m := suite.newService()
		m.store.EXPECT().CountLiveByApp(ctx, "app-1", noOU, listNow).Return(1, nil)
		m.store.EXPECT().ListLiveByApp(ctx, "app-1", noOU, listNow, 30, 0).
			Return([]Session{liveListedSession("sess-1")}, nil)
		m.store.EXPECT().ListBySessionIDs(ctx, []string{"sess-1"}).Return(nil, storeErr)
		_, err := svc.listLiveByApp(ctx, "app-1", noOU, listNow, 30, 0)
		suite.ErrorIs(err, storeErr)
	})
}

func (suite *ServiceTestSuite) TestGetSubjectParticipantByTokenFamily() {
	svc, m := suite.newService()
	ctx := context.Background()
	want := &Participant{SessionID: "sess-1", AppID: "app-1", OUID: "ou-1", TokenFamilyID: "tfid-1"}
	m.store.EXPECT().GetSubjectParticipantByTokenFamily(ctx, "user-1", "tfid-1").Return(want, nil)
	m.store.EXPECT().GetSubjectParticipantByTokenFamily(ctx, "user-1", "tfid-2").Return(nil, errors.New("db down"))

	got, err := svc.getSubjectParticipantByTokenFamily(ctx, "user-1", "tfid-1")
	suite.NoError(err)
	suite.Equal(want, got)

	_, err = svc.getSubjectParticipantByTokenFamily(ctx, "user-1", "tfid-2")
	suite.ErrorContains(err, "failed to get participant by token family")
}

// listedSession is a live session of user-1, with every recorded property, that the store returns.
func listedSession(id string) Session {
	base := time.Date(2026, 6, 16, 10, 0, 0, 0, time.UTC)
	return Session{
		SessionID:         id,
		Type:              TypeSSO,
		SubjectID:         "user-1",
		FlowID:            "flow-1",
		HandleID:          "handle-secret",
		AuthenticatedAt:   base,
		CreatedAt:         base,
		LastActiveAt:      base.Add(time.Minute),
		IdleExpiresAt:     base.Add(31 * time.Minute),
		AbsoluteExpiresAt: base.Add(8 * time.Hour),
		Properties: SessionProperties{
			UserAgent:    "Mozilla/5.0",
			CreationIP:   "198.51.100.7",
			LastActiveIP: "203.0.113.10",
		},
		State: StateActive,
	}
}

// expectLivePage makes the store answer one page of live sessions, listed by subject or, when byApp is set,
// by application: the total, the sessions, and the participants read for them.
func expectLivePage(m *serviceMocks, byApp bool, key string, ouID *string, limit, offset, total int,
	sessions []Session, participants ...Participant) {
	sessionIDs := make([]string, 0, len(sessions))
	for _, sess := range sessions {
		sessionIDs = append(sessionIDs, sess.SessionID)
	}
	if byApp {
		m.store.EXPECT().CountLiveByApp(mock.Anything, key, ouID, mock.Anything).Return(total, nil)
		m.store.EXPECT().ListLiveByApp(mock.Anything, key, ouID, mock.Anything, limit, offset).Return(sessions, nil)
	} else {
		m.store.EXPECT().CountLiveBySubject(mock.Anything, key, ouID, mock.Anything).Return(total, nil)
		m.store.EXPECT().ListLiveBySubject(mock.Anything, key, ouID, mock.Anything, limit, offset).
			Return(sessions, nil)
	}
	m.store.EXPECT().ListBySessionIDs(mock.Anything, sessionIDs).Return(participants, nil)
}

// adminContext is an administrator holding the given permissions, under ouID when not empty.
func adminContext(ouID string, permissions ...string) context.Context {
	return security.WithSecurityContextTest(context.Background(),
		security.NewSecurityContextForTest("admin-1", ouID, "", permissions, nil))
}

// selfContext is the user user-1 whose token holds the token family tfid, when not empty.
func selfContext(tfid string) context.Context {
	attributes := map[string]interface{}{}
	if tfid != "" {
		attributes["tfid"] = tfid
	}
	return security.WithSecurityContextTest(context.Background(),
		security.NewSecurityContextForTest("user-1", "", "", nil, attributes))
}

func expectUserDisplay(m *serviceMocks) {
	m.entities.EXPECT().GetEntitiesByIDs(mock.Anything, []string{"user-1"}).Return([]providers.Entity{{
		ID: "user-1", Category: providers.EntityCategoryUser, Type: "employee",
		Attributes: json.RawMessage(`{"name":"Alice"}`),
	}}, nil).Once()
	m.entityTypes.EXPECT().GetDisplayAttributesByHandles(mock.Anything, entitytype.TypeCategoryUser,
		[]string{"employee"}).Return(map[string]string{"employee": "name"}, nil).Once()
}

// appEntity is an application's entity.
func appEntity(id string) providers.Entity {
	return providers.Entity{ID: id, Category: providers.EntityCategoryApp}
}

// agentEntity is an agent of the default type, whose display attribute is its name.
func agentEntity(id, name string) providers.Entity {
	return providers.Entity{
		ID: id, Category: providers.EntityCategoryAgent, Type: "default",
		Attributes: json.RawMessage(`{"name":"` + name + `"}`),
	}
}

// expectParticipants makes the participants' one entity read, as the runtime, return the entities.
func expectParticipants(m *serviceMocks, ids []string, entities ...providers.Entity) {
	m.entities.EXPECT().GetEntitiesByIDs(mock.MatchedBy(security.IsRuntimeContext), ids).Return(entities, nil).Once()
}

// expectOwnSubject makes the read of user-1, the caller whose own sessions are shown, find the user, whose name
// isn't resolved.
func expectOwnSubject(m *serviceMocks) {
	m.entities.EXPECT().GetEntityProfile(mock.Anything, "user-1").Return(&providers.Entity{
		ID: "user-1", Category: providers.EntityCategoryUser, Type: "employee",
	}, nil).Once()
}

// expectSubject makes the read of the subject a userId or agentId filter names find an entity of the category.
func expectSubject(m *serviceMocks, id string, category providers.EntityCategory) {
	m.entities.EXPECT().GetEntityProfile(mock.Anything, id).
		Return(&providers.Entity{ID: id, Category: category}, nil).Once()
}

// expectUserProfile makes the read of user-1, the subject a userId filter names, find the user with the display name.
func expectUserProfile(m *serviceMocks, display string) {
	m.entities.EXPECT().GetEntityProfile(mock.Anything, "user-1").Return(&providers.Entity{
		ID: "user-1", Category: providers.EntityCategoryUser, Type: "employee",
		Attributes: json.RawMessage(`{"name":"` + display + `"}`),
	}, nil).Once()
	m.entityTypes.EXPECT().GetDisplayAttributesByHandles(mock.Anything, entitytype.TypeCategoryUser,
		[]string{"employee"}).Return(map[string]string{"employee": "name"}, nil).Once()
}

// expectAgentProfile makes the read of agent-1, the subject an agentId filter names, find the agent with the display
// name.
func expectAgentProfile(m *serviceMocks, display string) {
	agent := agentEntity("agent-1", display)
	m.entities.EXPECT().GetEntityProfile(mock.Anything, "agent-1").Return(&agent, nil).Once()
	expectAgentTypeDisplay(m)
}

// agentSession is a live session of agent-1, which signed in as itself, as the store returns it.
func agentSession(id string) Session {
	sess := listedSession(id)
	sess.SubjectID = "agent-1"
	return sess
}

// expectApp makes the application read as the runtime return the application with the name.
func expectApp(m *serviceMocks, appID, name string) {
	m.apps.EXPECT().GetApplication(mock.MatchedBy(security.IsRuntimeContext), appID).
		Return(&providers.Application{Name: name}, nil).Once()
}

// expectAgentTypeDisplay makes the default agent type display its agents' name.
func expectAgentTypeDisplay(m *serviceMocks) {
	m.entityTypes.EXPECT().GetDisplayAttributesByHandles(mock.Anything, entitytype.TypeCategoryAgent,
		[]string{"default"}).Return(map[string]string{"default": "name"}, nil).Once()
}

// expectAgentLogo makes the agent's inbound client hold the logo.
func expectAgentLogo(m *serviceMocks, agentID, logoURL string) {
	m.actors.EXPECT().GetInboundClientByID(mock.Anything, agentID).
		Return(&providers.InboundClient{ID: agentID, Properties: map[string]any{"logo_url": logoURL}}, nil).
		Once()
}

// Participants are read in one entity read, and only applications go to the application service. An agent is named
// by its type's display attribute, with the logo its inbound client holds.
func (suite *ServiceTestSuite) TestListSessions_NamesAgentParticipants() {
	svc, m := suite.newService()
	expectUserProfile(m, "Alice")
	expectLivePage(m, false, "user-1", noOU, 30, 0, 2, []Session{listedSession("sess-1"), listedSession("sess-2")},
		Participant{SessionID: "sess-1", AppID: "app-a"}, Participant{SessionID: "sess-1", AppID: "agent-1"},
		Participant{SessionID: "sess-2", AppID: "agent-1"}, Participant{SessionID: "sess-2", AppID: "agent-2"})
	expectParticipants(m, []string{"app-a", "agent-1", "agent-2"}, appEntity("app-a"),
		agentEntity("agent-1", "Trip Planner"), agentEntity("agent-2", "Mail Assistant"))
	expectApp(m, "app-a", "App A")
	expectAgentTypeDisplay(m)
	expectAgentLogo(m, "agent-1", "https://example.com/agent-1.png")
	m.actors.EXPECT().GetInboundClientByID(mock.Anything, "agent-2").
		Return(&providers.InboundClient{ID: "agent-2"}, nil).Once()

	resp, svcErr := svc.ListSessions(adminContext("", "system"), "user-1", "", "", 30, 0)

	suite.Require().Nil(svcErr)
	suite.Require().Len(resp.Sessions, 2)
	planner := participantResponse{
		AppID: "agent-1", Type: providers.EntityCategoryAgent, AppName: "Trip Planner",
		AppLogoURL: "https://example.com/agent-1.png",
	}
	suite.Equal([]participantResponse{
		{AppID: "app-a", Type: providers.EntityCategoryApp, AppName: "App A"}, planner,
	}, resp.Sessions[0].Participants)
	suite.Equal([]participantResponse{
		planner, {AppID: "agent-2", Type: providers.EntityCategoryAgent, AppName: "Mail Assistant"},
	}, resp.Sessions[1].Participants, "an agent whose inbound client holds no logo is named without one")
}

// A participant that is neither an application nor an agent, or whose entity read fails, gets no type, name or
// logo, and the listing is still served.
func (suite *ServiceTestSuite) TestListSessions_UnresolvedParticipantIsListedWithoutAName() {
	cases := map[string]func(m *serviceMocks){
		"not found": func(m *serviceMocks) {
			expectParticipants(m, []string{"gone-1"})
		},
		"neither an application nor an agent": func(m *serviceMocks) {
			expectParticipants(m, []string{"gone-1"},
				providers.Entity{ID: "gone-1", Category: providers.EntityCategoryUser})
		},
		"failed read": func(m *serviceMocks) {
			m.entities.EXPECT().GetEntitiesByIDs(mock.Anything, []string{"gone-1"}).
				Return(nil, errors.New("db down")).Once()
		},
	}
	for name, expectEntities := range cases {
		suite.Run(name, func() {
			svc, m := suite.newService()
			expectLivePage(m, true, "gone-1", noOU, 30, 0, 1, []Session{listedSession("sess-1")},
				Participant{SessionID: "sess-1", AppID: "gone-1"})
			m.entities.EXPECT().GetEntitiesByIDs(mock.Anything, []string{"user-1"}).
				Return([]providers.Entity{}, nil).Once()
			expectEntities(m)

			resp, svcErr := svc.ListSessions(adminContext("", "system"), "", "", "gone-1", 30, 0)

			suite.Require().Nil(svcErr)
			suite.Require().Len(resp.Sessions, 1)
			suite.Equal([]participantResponse{{AppID: "gone-1"}}, resp.Sessions[0].Participants)
		})
	}
}

// A failed read of an agent's inbound client leaves only its logo out.
func (suite *ServiceTestSuite) TestListSessions_AgentLogoReadFails() {
	svc, m := suite.newService()
	expectLivePage(m, true, "agent-1", noOU, 30, 0, 1, []Session{listedSession("sess-1")},
		Participant{SessionID: "sess-1", AppID: "agent-1"})
	m.entities.EXPECT().GetEntitiesByIDs(mock.Anything, []string{"user-1"}).Return([]providers.Entity{}, nil).Once()
	expectParticipants(m, []string{"agent-1"}, agentEntity("agent-1", "Trip Planner"))
	expectAgentTypeDisplay(m)
	m.actors.EXPECT().GetInboundClientByID(mock.Anything, "agent-1").
		Return(nil, &tidcommon.InternalServerError).Once()

	resp, svcErr := svc.ListSessions(adminContext("", "system"), "", "", "agent-1", 30, 0)

	suite.Require().Nil(svcErr)
	suite.Equal([]participantResponse{{AppID: "agent-1", Type: providers.EntityCategoryAgent, AppName: "Trip Planner"}},
		resp.Sessions[0].Participants)
}

func (suite *ServiceTestSuite) TestListSessions_ByUser() {
	svc, m := suite.newService()
	expectUserProfile(m, "Alice")
	expectLivePage(m, false, "user-1", noOU, 30, 0, 1, []Session{listedSession("sess-1")},
		Participant{SessionID: "sess-1", AppID: "app-a", TokenFamilyID: "tfid-secret"},
		Participant{SessionID: "sess-1", AppID: "app-b"})
	// The caller may hold only the session permission, so participants and applications are read as the runtime.
	expectParticipants(m, []string{"app-a", "app-b"}, appEntity("app-a"), appEntity("app-b"))
	m.apps.EXPECT().GetApplication(mock.MatchedBy(security.IsRuntimeContext), "app-a").
		Return(&providers.Application{Name: "App A", LogoURL: "https://example.com/app-a.png"}, nil).Once()
	m.apps.EXPECT().GetApplication(mock.MatchedBy(security.IsRuntimeContext), "app-b").
		Return(nil, &tidcommon.InternalServerError).Once()

	resp, svcErr := svc.ListSessions(adminContext("", "system"), " user-1 ", "", "", 30, 0)

	suite.Require().Nil(svcErr)
	suite.Equal(1, resp.TotalResults)
	suite.Equal(1, resp.StartIndex)
	suite.Equal(1, resp.Count)
	suite.Require().Len(resp.Sessions, 1)
	got := resp.Sessions[0]
	suite.Equal("sess-1", got.ID)
	suite.Equal(TypeSSO, got.Type)
	suite.Equal(providers.EntityCategoryUser, got.SubjectType)
	suite.Equal("user-1", got.SubjectID)
	suite.Equal("Alice", got.SubjectDisplayName)
	suite.Equal("Mozilla/5.0", got.UserAgent)
	suite.Equal("198.51.100.7", got.CreationIP)
	suite.Equal("203.0.113.10", got.LastActiveIP)
	suite.Equal("2026-06-16T10:01:00Z", got.LastActiveAt)
	suite.Equal("2026-06-16T18:00:00Z", got.AbsoluteExpiresAt)
	suite.Nil(got.IsCurrent, "admin listings don't mark a current session")
	suite.Equal([]participantResponse{
		{
			AppID: "app-a", Type: providers.EntityCategoryApp, AppName: "App A",
			AppLogoURL: "https://example.com/app-a.png",
		},
		{AppID: "app-b", Type: providers.EntityCategoryApp},
	}, got.Participants, "an application whose read fails is listed without its name")
}

// An agent that signed in as itself owns its sessions, which are listed by agentId with the agent's type and name.
func (suite *ServiceTestSuite) TestListSessions_ByAgent() {
	svc, m := suite.newService()
	expectAgentProfile(m, "Report Bot")
	expectLivePage(m, false, "agent-1", noOU, 1, 0, 2, []Session{agentSession("sess-1")},
		Participant{SessionID: "sess-1", AppID: "app-a"})
	expectParticipants(m, []string{"app-a"}, appEntity("app-a"))
	expectApp(m, "app-a", "App A")

	resp, svcErr := svc.ListSessions(adminContext("", "system"), "", " agent-1 ", "", 1, 0)

	suite.Require().Nil(svcErr)
	suite.Equal(2, resp.TotalResults)
	suite.Require().Len(resp.Sessions, 1)
	got := resp.Sessions[0]
	suite.Equal(providers.EntityCategoryAgent, got.SubjectType)
	suite.Equal("agent-1", got.SubjectID)
	suite.Equal("Report Bot", got.SubjectDisplayName)
	suite.Contains(resp.Links, sysutils.Link{Href: "/sessions?offset=1&limit=1&agentId=agent-1", Rel: "next"})
}

// A user's direct sessions are listed with their SSO sessions, each with its type.
func (suite *ServiceTestSuite) TestListSessions_ListsDirectSessions() {
	svc, m := suite.newService()
	direct := listedSession("sess-2")
	direct.Type = TypeDirect
	expectUserProfile(m, "Alice")
	expectLivePage(m, false, "user-1", noOU, 30, 0, 2, []Session{listedSession("sess-1"), direct},
		Participant{SessionID: "sess-1", AppID: "app-a"}, Participant{SessionID: "sess-2", AppID: "app-b"})
	expectParticipants(m, []string{"app-a", "app-b"}, appEntity("app-a"), appEntity("app-b"))
	expectApp(m, "app-a", "App A")
	expectApp(m, "app-b", "App B")

	resp, svcErr := svc.ListSessions(adminContext("", "system"), "user-1", "", "", 30, 0)

	suite.Require().Nil(svcErr)
	suite.Equal(2, resp.TotalResults)
	suite.Require().Len(resp.Sessions, 2)
	suite.Equal(TypeSSO, resp.Sessions[0].Type)
	suite.Equal(TypeDirect, resp.Sessions[1].Type)
	suite.Equal([]participantResponse{{AppID: "app-b", Type: providers.EntityCategoryApp, AppName: "App B"}},
		resp.Sessions[1].Participants)
}

// Each filter names one kind of subject, so an ID that names another kind of entity lists no session.
func (suite *ServiceTestSuite) TestListSessions_ASubjectOfAnotherKindListsNone() {
	for name, tc := range map[string]struct {
		userID, agentID string
		category        providers.EntityCategory
	}{
		"userId naming an agent":       {userID: "subject-1", category: providers.EntityCategoryAgent},
		"agentId naming a user":        {agentID: "subject-1", category: providers.EntityCategoryUser},
		"userId naming an application": {userID: "subject-1", category: providers.EntityCategoryApp},
	} {
		suite.Run(name, func() {
			svc, m := suite.newService()
			expectSubject(m, "subject-1", tc.category)

			resp, svcErr := svc.ListSessions(adminContext("", "system"), tc.userID, tc.agentID, "", 30, 0)

			suite.Require().Nil(svcErr)
			suite.Zero(resp.TotalResults)
			suite.NotNil(resp.Sessions)
			suite.Empty(resp.Sessions)
			m.store.AssertNotCalled(suite.T(), "CountLiveBySubject", mock.Anything, mock.Anything, mock.Anything,
				mock.Anything)
		})
	}
}

// The sessions of a subject deleted since are still listed, without its type or name, so they can be ended.
func (suite *ServiceTestSuite) TestListSessions_ListsTheSessionsOfADeletedSubject() {
	svc, m := suite.newService()
	m.entities.EXPECT().GetEntityProfile(mock.Anything, "agent-1").Return(nil, entity.ErrEntityNotFound).Once()
	expectLivePage(m, false, "agent-1", noOU, 30, 0, 1, []Session{agentSession("sess-1")})

	resp, svcErr := svc.ListSessions(adminContext("", "system"), "", "agent-1", "", 30, 0)

	suite.Require().Nil(svcErr)
	suite.Require().Len(resp.Sessions, 1)
	suite.Empty(resp.Sessions[0].SubjectType)
	suite.Empty(resp.Sessions[0].SubjectDisplayName)
}

func (suite *ServiceTestSuite) TestListSessions_ByAppResolvesEachNameOnce() {
	svc, m := suite.newService()
	expectLivePage(m, true, "app-a", noOU, 20, 20, 45,
		[]Session{listedSession("sess-1"), listedSession("sess-2")},
		Participant{SessionID: "sess-1", AppID: "app-a"}, Participant{SessionID: "sess-2", AppID: "app-a"})
	m.entities.EXPECT().GetEntitiesByIDs(mock.Anything, []string{"user-1"}).Return(nil, errors.New("db down")).Once()
	expectParticipants(m, []string{"app-a"}, appEntity("app-a"))
	expectApp(m, "app-a", "App A")

	resp, svcErr := svc.ListSessions(adminContext("", "system"), "", "", "app-a", 20, 20)

	suite.Require().Nil(svcErr)
	suite.Equal(45, resp.TotalResults)
	suite.Equal(21, resp.StartIndex)
	suite.Equal(2, resp.Count)
	suite.Contains(resp.Links, sysutils.Link{Href: "/sessions?offset=40&limit=20&appId=app-a", Rel: "next"})
	suite.Empty(resp.Sessions[0].SubjectDisplayName, "a failed read leaves the name out")
	suite.Empty(resp.Sessions[0].SubjectType, "a failed read leaves the type out")
}

// Listing by application shows each session's subject, user or agent, with its type.
func (suite *ServiceTestSuite) TestListSessions_ByAppShowsEachSubjectsType() {
	svc, m := suite.newService()
	expectLivePage(m, true, "app-a", noOU, 30, 0, 2, []Session{listedSession("sess-1"), agentSession("sess-2")})
	m.entities.EXPECT().GetEntitiesByIDs(mock.Anything, []string{"user-1", "agent-1"}).Return([]providers.Entity{
		{ID: "user-1", Category: providers.EntityCategoryUser, Type: "employee"},
		{ID: "agent-1", Category: providers.EntityCategoryAgent, Type: "assistant"},
	}, nil).Once()
	m.entityTypes.EXPECT().GetDisplayAttributesByHandles(mock.Anything, mock.Anything, mock.Anything).
		Return(map[string]string{}, nil).Twice()

	resp, svcErr := svc.ListSessions(adminContext("", "system"), "", "", "app-a", 30, 0)

	suite.Require().Nil(svcErr)
	suite.Require().Len(resp.Sessions, 2)
	suite.Equal(providers.EntityCategoryUser, resp.Sessions[0].SubjectType)
	suite.Equal(providers.EntityCategoryAgent, resp.Sessions[1].SubjectType)
}

// An administrator holding only the org permission sees the sessions and applications of the organization
// unit its token names, each application with the unit it signed in under.
func (suite *ServiceTestSuite) TestListSessions_OrgAdminSeesItsOwnOU() {
	svc, m := suite.newService()
	m.entities.EXPECT().GetEntityProfile(mock.Anything, "user-1").Return(nil, entity.ErrEntityNotFound).Once()
	expectLivePage(m, false, "user-1", new("ou-1"), 30, 0, 1, []Session{listedSession("sess-1")},
		Participant{SessionID: "sess-1", AppID: "app-a", OUID: "ou-1"},
		Participant{SessionID: "sess-1", AppID: "app-b", OUID: "ou-2"})
	expectParticipants(m, []string{"app-a"}, appEntity("app-a"))
	expectApp(m, "app-a", "App A")

	resp, svcErr := svc.ListSessions(adminContext("ou-1", "org:session:view"), "user-1", "", "", 30, 0)

	suite.Require().Nil(svcErr)
	suite.Require().Len(resp.Sessions, 1)
	suite.Empty(resp.Sessions[0].SubjectDisplayName, "a subject that can't be found gets no name")
	suite.Equal([]participantResponse{
		{AppID: "app-a", OUID: "ou-1", Type: providers.EntityCategoryApp, AppName: "App A"},
	}, resp.Sessions[0].Participants)
}

// The system permission reaches every organization unit, whichever unit the token names.
func (suite *ServiceTestSuite) TestListSessions_SystemPermissionSeesEveryOU() {
	svc, m := suite.newService()
	m.store.EXPECT().CountLiveByApp(mock.Anything, "app-a", noOU, mock.Anything).Return(0, nil)

	resp, svcErr := svc.ListSessions(adminContext("ou-1", "system"), "", "", "app-a", 30, 0)

	suite.Require().Nil(svcErr)
	suite.Empty(resp.Sessions)
}

// The middleware refuses an org permission without a unit; the service refuses it too rather than reading
// the sessions of every unit.
func (suite *ServiceTestSuite) TestListSessions_OrgAdminWithoutAUnitIsRefused() {
	svc, _ := suite.newService()

	_, svcErr := svc.ListSessions(adminContext("", "org:session:view"), "user-1", "", "", 30, 0)

	suite.Equal(&tidcommon.ErrorUnauthorized, svcErr)
}

func (suite *ServiceTestSuite) TestListSessions_NeedsExactlyOneFilter() {
	svc, _ := suite.newService()
	for name, filter := range map[string][3]string{
		"no filter":         {"", "", ""},
		"blank filter":      {" ", "", ""},
		"user and app":      {"u", "", "a"},
		"user and agent":    {"u", "g", ""},
		"agent and app":     {"", "g", "a"},
		"all three filters": {"u", "g", "a"},
	} {
		suite.Run(name, func() {
			_, svcErr := svc.ListSessions(adminContext("", "system"), filter[0], filter[1], filter[2], 30, 0)
			suite.Equal(&ErrorInvalidListFilter, svcErr)
		})
	}
}

func (suite *ServiceTestSuite) TestListSessions_StoreError() {
	svc, m := suite.newService()
	expectSubject(m, "user-1", providers.EntityCategoryUser)
	m.store.EXPECT().CountLiveBySubject(mock.Anything, "user-1", noOU, mock.Anything).
		Return(0, errors.New("db down"))

	_, svcErr := svc.ListSessions(adminContext("", "system"), "user-1", "", "", 30, 0)

	suite.Equal(&tidcommon.InternalServerError, svcErr)
}

func (suite *ServiceTestSuite) TestListSessions_AppStoreError() {
	svc, m := suite.newService()
	m.store.EXPECT().CountLiveByApp(mock.Anything, "app-a", noOU, mock.Anything).Return(0, errors.New("db down"))

	_, svcErr := svc.ListSessions(adminContext("", "system"), "", "", "app-a", 30, 0)

	suite.Equal(&tidcommon.InternalServerError, svcErr)
}

func (suite *ServiceTestSuite) TestListSessions_SubjectReadError() {
	svc, m := suite.newService()
	m.entities.EXPECT().GetEntityProfile(mock.Anything, "agent-1").Return(nil, errors.New("db down")).Once()

	_, svcErr := svc.ListSessions(adminContext("", "system"), "", "agent-1", "", 30, 0)

	suite.Equal(&tidcommon.InternalServerError, svcErr)
	m.store.AssertNotCalled(suite.T(), "CountLiveBySubject", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything)
}

// The caller sees the sessions of the organization unit its own participant was recorded under, whatever its
// token's claims say, and the session that holds its token family is marked as current. Here that is a direct
// session, listed with the caller's SSO session.
func (suite *ServiceTestSuite) TestListOwnSessions_ScopedByTheTokensParticipant() {
	svc, m := suite.newService()
	m.store.EXPECT().GetSubjectParticipantByTokenFamily(mock.Anything, "user-1", "tfid-mine").
		Return(&Participant{SessionID: "sess-2", AppID: "app-a", OUID: "ou-1"}, nil)
	direct := listedSession("sess-2")
	direct.Type = TypeDirect
	expectLivePage(m, false, "user-1", new("ou-1"), 30, 0, 2,
		[]Session{listedSession("sess-1"), direct},
		Participant{SessionID: "sess-1", AppID: "app-a", OUID: "ou-1", TokenFamilyID: "tfid-other"},
		Participant{SessionID: "sess-2", AppID: "app-a", OUID: "ou-1", TokenFamilyID: "tfid-mine"})
	expectOwnSubject(m)
	expectParticipants(m, []string{"app-a"}, appEntity("app-a"))
	expectApp(m, "app-a", "App A")

	resp, svcErr := svc.ListOwnSessions(selfContext("tfid-mine"), 30, 0)

	suite.Require().Nil(svcErr)
	suite.Require().Len(resp.Sessions, 2)
	suite.Equal(TypeSSO, resp.Sessions[0].Type)
	suite.Equal(providers.EntityCategoryUser, resp.Sessions[0].SubjectType, "own sessions show the caller's type")
	suite.Require().NotNil(resp.Sessions[0].IsCurrent)
	suite.False(*resp.Sessions[0].IsCurrent)
	suite.Equal(TypeDirect, resp.Sessions[1].Type)
	suite.Require().NotNil(resp.Sessions[1].IsCurrent)
	suite.True(*resp.Sessions[1].IsCurrent)
	suite.Empty(resp.Sessions[1].SubjectDisplayName, "own sessions don't resolve the user's name")
	suite.Equal("App A", resp.Sessions[1].Participants[0].AppName)
	suite.Empty(resp.Links)
}

// A failed read of the caller, or a caller that no longer exists, still lists their own sessions, without a type.
func (suite *ServiceTestSuite) TestListOwnSessions_CallerUnread() {
	for name, readErr := range map[string]error{
		"failed read": errors.New("db down"), "not found": entity.ErrEntityNotFound,
	} {
		suite.Run(name, func() {
			svc, m := suite.newService()
			m.store.EXPECT().GetSubjectParticipantByTokenFamily(mock.Anything, "user-1", "tfid-mine").
				Return(&Participant{SessionID: "sess-1", AppID: "app-a", OUID: "ou-1"}, nil)
			expectLivePage(m, false, "user-1", new("ou-1"), 30, 0, 1, []Session{listedSession("sess-1")},
				Participant{SessionID: "sess-1", AppID: "app-a", OUID: "ou-1", TokenFamilyID: "tfid-mine"})
			m.entities.EXPECT().GetEntityProfile(mock.Anything, "user-1").Return(nil, readErr).Once()
			expectParticipants(m, []string{"app-a"}, appEntity("app-a"))
			expectApp(m, "app-a", "App A")

			resp, svcErr := svc.ListOwnSessions(selfContext("tfid-mine"), 30, 0)

			suite.Require().Nil(svcErr)
			suite.Require().Len(resp.Sessions, 1)
			suite.Empty(resp.Sessions[0].SubjectType)
		})
	}
}

// A user signed in to an agent sees the agent named in their own sessions.
func (suite *ServiceTestSuite) TestListOwnSessions_NamesAgentParticipant() {
	svc, m := suite.newService()
	m.store.EXPECT().GetSubjectParticipantByTokenFamily(mock.Anything, "user-1", "tfid-mine").
		Return(&Participant{SessionID: "sess-1", AppID: "agent-1", OUID: "ou-1"}, nil)
	expectLivePage(m, false, "user-1", new("ou-1"), 30, 0, 1, []Session{listedSession("sess-1")},
		Participant{SessionID: "sess-1", AppID: "agent-1", OUID: "ou-1", TokenFamilyID: "tfid-mine"})
	expectOwnSubject(m)
	expectParticipants(m, []string{"agent-1"}, agentEntity("agent-1", "Trip Planner"))
	expectAgentTypeDisplay(m)
	expectAgentLogo(m, "agent-1", "https://example.com/agent-1.png")

	resp, svcErr := svc.ListOwnSessions(selfContext("tfid-mine"), 30, 0)

	suite.Require().Nil(svcErr)
	suite.Require().Len(resp.Sessions, 1)
	suite.Equal([]participantResponse{{
		AppID: "agent-1", OUID: "ou-1", Type: providers.EntityCategoryAgent, AppName: "Trip Planner",
		AppLogoURL: "https://example.com/agent-1.png",
	}}, resp.Sessions[0].Participants)
}

// A participant recorded under no organization unit sees only the sessions with a participant under none.
func (suite *ServiceTestSuite) TestListOwnSessions_NoOUParticipant() {
	svc, m := suite.newService()
	m.store.EXPECT().GetSubjectParticipantByTokenFamily(mock.Anything, "user-1", "tfid-mine").
		Return(&Participant{SessionID: "sess-1", AppID: "app-a"}, nil)
	m.store.EXPECT().CountLiveBySubject(mock.Anything, "user-1", new(""), mock.Anything).Return(0, nil)

	resp, svcErr := svc.ListOwnSessions(selfContext("tfid-mine"), 30, 0)

	suite.Require().Nil(svcErr)
	suite.Empty(resp.Sessions)
}

// A token without a family, or one no participant holds, sees no session.
func (suite *ServiceTestSuite) TestListOwnSessions_TokenWithoutAParticipantSeesNothing() {
	svc, m := suite.newService()

	resp, svcErr := svc.ListOwnSessions(selfContext(""), 30, 0)
	suite.Require().Nil(svcErr)
	suite.Zero(resp.TotalResults)
	suite.NotNil(resp.Sessions)
	suite.Empty(resp.Sessions)

	m.store.EXPECT().GetSubjectParticipantByTokenFamily(mock.Anything, "user-1", "tfid-gone").Return(nil, nil)
	resp, svcErr = svc.ListOwnSessions(selfContext("tfid-gone"), 30, 0)
	suite.Require().Nil(svcErr)
	suite.Zero(resp.TotalResults)
	suite.Empty(resp.Sessions)
}

func (suite *ServiceTestSuite) TestListOwnSessions_Errors() {
	suite.Run("participant", func() {
		svc, m := suite.newService()
		m.store.EXPECT().GetSubjectParticipantByTokenFamily(mock.Anything, "user-1", "tfid-mine").
			Return(nil, errors.New("db down"))
		_, svcErr := svc.ListOwnSessions(selfContext("tfid-mine"), 30, 0)
		suite.Equal(&tidcommon.InternalServerError, svcErr)
	})
	suite.Run("listing", func() {
		svc, m := suite.newService()
		m.store.EXPECT().GetSubjectParticipantByTokenFamily(mock.Anything, "user-1", "tfid-mine").
			Return(&Participant{OUID: "ou-1"}, nil)
		m.store.EXPECT().CountLiveBySubject(mock.Anything, "user-1", new("ou-1"), mock.Anything).
			Return(0, errors.New("db down"))
		_, svcErr := svc.ListOwnSessions(selfContext("tfid-mine"), 30, 0)
		suite.Equal(&tidcommon.InternalServerError, svcErr)
	})
}

// --- Revoke through the session management API ---

// expectDeleted sets up the deletes terminateSessions makes for one session, the participant delete returning
// participants.
// expectLocked has each session's lock for a delete return the session as given.
func expectLocked(m *serviceMocks, sessions ...Session) {
	for i := range sessions {
		m.store.EXPECT().LockSessionForDelete(mock.Anything, sessions[i].SessionID).Return(&sessions[i], nil).Once()
	}
}

func expectDeleted(m *serviceMocks, sessionID string, participants ...Participant) {
	m.store.EXPECT().DeleteSession(mock.Anything, sessionID).Return(true, nil).Once()
	m.store.EXPECT().Delete(mock.Anything, sessionID).Return(nil).Once()
	m.store.EXPECT().DeleteBySessionID(mock.Anything, sessionID).Return(participants, nil).Once()
}

// ssoSession is a live SSO session of user-1 with the given ID.
func ssoSession(sessionID string) Session {
	return Session{SessionID: sessionID, Type: TypeSSO, SubjectID: "user-1", State: StateActive}
}

func (suite *ServiceTestSuite) TestRevokeSession_RevokesFamiliesAndNotifies() {
	revoker := NewCriteriaRevokerMock(suite.T())
	svc, m, listener := suite.newServiceWithListener(revoker)
	participants := []Participant{
		{SessionID: "sess-1", AppID: "app-1", TokenFamilyID: "tfid-a"},
		{SessionID: "sess-1", AppID: "app-2", TokenFamilyID: "tfid-b"},
	}

	m.store.EXPECT().GetByID(mock.Anything, "sess-1").Return(liveStoreSession(), nil)
	runTx(m)
	expectDeleted(m, "sess-1", participants...)
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-a").Return(nil).Once()
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-b").Return(nil).Once()
	listener.EXPECT().OnEvent(mock.Anything, terminatedEvent(TerminatedSession{
		SessionID:    "sess-1",
		SubjectID:    "user-1",
		Participants: participants,
		Reason:       TerminationReasonSessionRevocation,
	})).Once()

	ended, err := svc.revokeSession(context.Background(), "sess-1", "user-1", nil)

	suite.Require().NoError(err)
	suite.Require().Len(ended, 1)
	suite.Equal("sess-1", ended[0].SessionID)
	suite.Equal(participants, ended[0].Participants)
	suite.True(ended[0].familiesRevoked)
}

// A missing, expired or ended session, or another subject's, is left as it is.
func (suite *ServiceTestSuite) TestRevokeSession_RevokesNothingOutOfReach() {
	expiredSession := liveStoreSession()
	expiredSession.IdleExpiresAt = time.Now().Add(-time.Minute)
	endedSession := liveStoreSession()
	endedSession.State = "TERMINATED"
	tests := []struct {
		name  string
		sess  *Session
		owner string
	}{
		{"missing session", nil, ""},
		{"expired session", expiredSession, ""},
		{"ended session", endedSession, ""},
		{"another subject's session", liveStoreSession(), "user-2"},
	}
	for _, tc := range tests {
		suite.Run(tc.name, func() {
			svc, m, revoker := suite.newServiceWithRevoker()
			m.store.EXPECT().GetByID(mock.Anything, "sess-1").Return(tc.sess, nil)

			ended, err := svc.revokeSession(context.Background(), "sess-1", tc.owner, nil)
			suite.Require().NoError(err)
			suite.Empty(ended)
			m.tx.AssertNotCalled(suite.T(), "Transact", mock.Anything, mock.Anything)
			revoker.AssertNotCalled(suite.T(), "RevokeTokenFamily", mock.Anything, mock.Anything)
		})
	}
}

// A session within its stored deadlines is listed, so it is revoked even past a timeout lowered since: its tokens
// may still work, and only revoking its family stops them.
func (suite *ServiceTestSuite) TestRevokeSession_RevokesAListedSessionPastTheTimeoutsInEffect() {
	listed := func() *Session {
		sess := liveStoreSession()
		sess.IdleExpiresAt = time.Now().Add(time.Hour)
		sess.AbsoluteExpiresAt = time.Now().Add(time.Hour)
		return sess
	}
	idleSession := listed()
	idleSession.LastActiveAt = time.Now().Add(-defaultIdleTimeout - time.Minute)
	oldSession := listed()
	oldSession.CreatedAt = time.Now().Add(-defaultAbsoluteTimeout - time.Minute)
	for name, sess := range map[string]*Session{"past the idle timeout": idleSession,
		"past the absolute timeout": oldSession} {
		suite.Run(name, func() {
			svc, m, revoker := suite.newServiceWithRevoker()
			m.store.EXPECT().GetByID(mock.Anything, "sess-1").Return(sess, nil)
			runTx(m)
			expectDeleted(m, "sess-1", Participant{SessionID: "sess-1", AppID: "app-1", TokenFamilyID: "tfid-a"})
			revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-a").Return(nil).Once()

			ended, err := svc.revokeSession(context.Background(), "sess-1", "", nil)
			suite.Require().NoError(err)
			suite.Require().Len(ended, 1)
		})
	}
}

// Under an organization unit the whole session ends when an application signed in to it under that unit, and
// nothing is revoked otherwise. The unit is checked on a read inside the transaction, before the delete.
func (suite *ServiceTestSuite) TestRevokeSession_UnderAnOU() {
	participants := []Participant{
		{SessionID: "sess-1", AppID: "app-1", OUID: "ou-1", TokenFamilyID: "tfid-a"},
		{SessionID: "sess-1", AppID: "app-1", OUID: "ou-2", TokenFamilyID: "tfid-b"},
	}
	suite.Run("a participant under the unit", func() {
		svc, m, revoker := suite.newServiceWithRevoker()
		m.store.EXPECT().GetByID(mock.Anything, "sess-1").Return(liveStoreSession(), nil)
		runTx(m)
		m.store.EXPECT().ListBySessionIDs(mock.Anything, []string{"sess-1"}).Return(participants, nil).Once()
		expectDeleted(m, "sess-1", participants...)
		revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-a").Return(nil).Once()
		revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-b").Return(nil).Once()

		ended, err := svc.revokeSession(context.Background(), "sess-1", "", new("ou-2"))
		suite.Require().NoError(err)
		suite.Require().Len(ended, 1)
		suite.Equal(participants, ended[0].Participants, "the whole session ends, with every participant")
	})
	suite.Run("no participant under the unit", func() {
		svc, m, revoker := suite.newServiceWithRevoker()
		m.store.EXPECT().GetByID(mock.Anything, "sess-1").Return(liveStoreSession(), nil)
		runTx(m)
		m.store.EXPECT().ListBySessionIDs(mock.Anything, []string{"sess-1"}).Return(participants, nil).Once()

		ended, err := svc.revokeSession(context.Background(), "sess-1", "", new("ou-3"))
		suite.Require().NoError(err)
		suite.Empty(ended)
		m.store.AssertNotCalled(suite.T(), "DeleteSession", mock.Anything, mock.Anything)
		revoker.AssertNotCalled(suite.T(), "RevokeTokenFamily", mock.Anything, mock.Anything)
	})
	suite.Run("participant read fails", func() {
		svc, m := suite.newService()
		m.store.EXPECT().GetByID(mock.Anything, "sess-1").Return(liveStoreSession(), nil)
		runTx(m)
		m.store.EXPECT().ListBySessionIDs(mock.Anything, []string{"sess-1"}).
			Return(nil, errors.New("db down")).Once()

		_, err := svc.revokeSession(context.Background(), "sess-1", "", new("ou-1"))

		suite.Require().Error(err, "without the participants the unit can't be checked")
		m.store.AssertNotCalled(suite.T(), "DeleteSession", mock.Anything, mock.Anything)
	})
}

// A participant that joins after the unit check is among the rows the delete returns, so it is revoked too. The
// delete returns rows in no set order, and the session lists them oldest first.
func (suite *ServiceTestSuite) TestRevokeSession_RevokesAParticipantThatJoinedBeforeTheDelete() {
	svc, m, revoker := suite.newServiceWithRevoker()
	now := time.Now()
	early := Participant{SessionID: "sess-1", AppID: "app-1", OUID: "ou-1", TokenFamilyID: "tfid-a",
		FirstJoinedAt: now.Add(-time.Hour)}
	late := Participant{SessionID: "sess-1", AppID: "app-2", OUID: "ou-1", TokenFamilyID: "tfid-late",
		FirstJoinedAt: now}
	m.store.EXPECT().GetByID(mock.Anything, "sess-1").Return(liveStoreSession(), nil)
	runTx(m)
	m.store.EXPECT().ListBySessionIDs(mock.Anything, []string{"sess-1"}).Return([]Participant{early}, nil).Once()
	expectDeleted(m, "sess-1", late, early)
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-a").Return(nil).Once()
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-late").Return(nil).Once()

	ended, err := svc.revokeSession(context.Background(), "sess-1", "", new("ou-1"))

	suite.Require().NoError(err)
	suite.Require().Len(ended, 1)
	suite.Equal([]Participant{early, late}, ended[0].Participants)
}

func (suite *ServiceTestSuite) TestRevokeSession_Errors() {
	suite.Run("lookup fails", func() {
		svc, m := suite.newService()
		m.store.EXPECT().GetByID(mock.Anything, "sess-1").Return(nil, errors.New("db down"))

		_, err := svc.revokeSession(context.Background(), "sess-1", "", nil)

		suite.Require().Error(err)
		suite.Contains(err.Error(), "failed to load session for revocation")
	})
	suite.Run("revocation fails", func() {
		svc, m, revoker := suite.newServiceWithRevoker()
		m.store.EXPECT().GetByID(mock.Anything, "sess-1").Return(liveStoreSession(), nil)
		runTx(m)
		expectDeleted(m, "sess-1", Participant{SessionID: "sess-1", AppID: "app-1", TokenFamilyID: "tfid-a"})
		revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-a").Return(errors.New("deny list down"))

		ended, err := svc.revokeSession(context.Background(), "sess-1", "", nil)

		suite.Require().Error(err, "the transaction fails, so its deletes roll back")
		suite.Contains(err.Error(), "failed to revoke session")
		suite.Empty(ended)
	})
}

// The subject's live sessions, SSO and direct, are revoked in one transaction. The store reads the sessions within
// their stored deadlines, as the listing does.
func (suite *ServiceTestSuite) TestRevokeBySubject_RevokesEveryLiveSession() {
	svc, m, revoker := suite.newServiceWithRevoker()
	direct := ssoSession("sess-2")
	direct.Type = TypeDirect
	m.store.EXPECT().ListAllLiveBySubject(mock.Anything, "user-1", mock.AnythingOfType("time.Time")).
		Return([]Session{ssoSession("sess-1"), direct}, nil)
	m.tx.EXPECT().Transact(mock.Anything, mock.Anything).RunAndReturn(
		func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }).Once()
	expectDeleted(m, "sess-1", Participant{SessionID: "sess-1", AppID: "app-1", TokenFamilyID: "tfid-a"})
	expectDeleted(m, "sess-2", Participant{SessionID: "sess-2", AppID: "app-1", TokenFamilyID: "tfid-b"})
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-a").Return(nil).Once()
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-b").Return(nil).Once()

	ended, err := svc.revokeBySubject(context.Background(), "user-1", nil, "")
	suite.Require().NoError(err)
	suite.Require().Len(ended, 2)
	suite.Equal("sess-1", ended[0].SessionID)
	suite.Equal("sess-2", ended[1].SessionID)
}

// A revocation's response lists the participants the delete returns, so a failed participant delete fails it.
func (suite *ServiceTestSuite) TestRevokeBySubject_ParticipantDeleteErrorFailsTheRevocation() {
	svc, m, listener := suite.newServiceWithListener(nil)
	m.store.EXPECT().ListAllLiveBySubject(mock.Anything, "user-1", mock.Anything).
		Return([]Session{ssoSession("sess-1")}, nil)
	runTx(m)
	m.store.EXPECT().DeleteSession(mock.Anything, "sess-1").Return(true, nil).Once()
	m.store.EXPECT().Delete(mock.Anything, "sess-1").Return(nil).Once()
	m.store.EXPECT().DeleteBySessionID(mock.Anything, "sess-1").Return(nil, errors.New("db down")).Once()

	_, err := svc.revokeBySubject(context.Background(), "user-1", nil, "")

	suite.Require().Error(err)
	listener.AssertNotCalled(suite.T(), "OnEvent", mock.Anything, mock.Anything)
}

func (suite *ServiceTestSuite) TestRevokeBySubject_ParticipantReadErrorUnderAnOUFailsBeforeDeletes() {
	svc, m, listener := suite.newServiceWithListener(nil)
	m.store.EXPECT().ListAllLiveBySubject(mock.Anything, "user-1", mock.Anything).
		Return([]Session{ssoSession("sess-1")}, nil)
	runTx(m)
	m.store.EXPECT().ListBySessionIDs(mock.Anything, []string{"sess-1"}).Return(nil, errors.New("db down")).Once()
	ouID := "ou-1"

	_, err := svc.revokeBySubject(context.Background(), "user-1", &ouID, "")

	suite.Require().Error(err, "the organization unit filter can't run without the list, so the sessions must stay")
	m.store.AssertNotCalled(suite.T(), "DeleteSession", mock.Anything, mock.Anything)
	listener.AssertNotCalled(suite.T(), "OnEvent", mock.Anything, mock.Anything)
}

func (suite *ServiceTestSuite) TestRevokeBySubject_KeepsTheGivenSession() {
	svc, m, listener := suite.newServiceWithListener(nil)
	m.store.EXPECT().ListAllLiveBySubject(mock.Anything, "user-1", mock.Anything).Return([]Session{
		ssoSession("sess-1"),
		ssoSession("sess-2"),
	}, nil)
	runTx(m)
	participants := []Participant{{SessionID: "sess-2", AppID: "app-1", TokenFamilyID: "tfid-b"}}
	expectDeleted(m, "sess-2", participants...)
	listener.EXPECT().OnEvent(mock.Anything, terminatedEvent(TerminatedSession{
		SessionID:    "sess-2",
		SubjectID:    "user-1",
		Participants: participants,
		Reason:       TerminationReasonSessionRevocation,
		Bulk:         true,
	})).Once()

	ended, err := svc.revokeBySubject(context.Background(), "user-1", nil, "sess-1")
	suite.Require().NoError(err)
	suite.Require().Len(ended, 1)
	suite.Equal("sess-2", ended[0].SessionID)
	m.store.AssertNotCalled(suite.T(), "DeleteSession", mock.Anything, "sess-1")
}

// Under an organization unit only the sessions with an application signed in under it end.
func (suite *ServiceTestSuite) TestRevokeBySubject_UnderAnOU() {
	participants := []Participant{
		{SessionID: "sess-1", AppID: "app-1", OUID: "ou-1", TokenFamilyID: "tfid-a"},
		{SessionID: "sess-2", AppID: "app-1", OUID: "ou-1", TokenFamilyID: "tfid-b"},
		{SessionID: "sess-2", AppID: "app-2", OUID: "ou-2", TokenFamilyID: "tfid-c"},
		{SessionID: "sess-3", AppID: "app-2", OUID: "ou-2", TokenFamilyID: "tfid-d"},
	}
	svc, m, revoker := suite.newServiceWithRevoker()
	m.store.EXPECT().ListAllLiveBySubject(mock.Anything, "user-1", mock.Anything).Return([]Session{
		ssoSession("sess-1"), ssoSession("sess-2"), ssoSession("sess-3"),
	}, nil)
	runTx(m)
	m.store.EXPECT().ListBySessionIDs(mock.Anything, []string{"sess-1", "sess-2", "sess-3"}).
		Return(participants, nil).Once()
	expectDeleted(m, "sess-1", participants[0])
	expectDeleted(m, "sess-2", participants[1], participants[2])
	for _, tfid := range []string{"tfid-a", "tfid-b", "tfid-c"} {
		revoker.EXPECT().RevokeTokenFamily(mock.Anything, tfid).Return(nil).Once()
	}

	ended, err := svc.revokeBySubject(context.Background(), "user-1", new("ou-1"), "")
	suite.Require().NoError(err)
	suite.Len(ended, 2)
	m.store.AssertNotCalled(suite.T(), "DeleteSession", mock.Anything, "sess-3")
}

func (suite *ServiceTestSuite) TestRevokeBySubject_NothingToRevoke() {
	suite.Run("no sessions", func() {
		svc, m := suite.newService()
		m.store.EXPECT().ListAllLiveBySubject(mock.Anything, "user-1", mock.Anything).Return([]Session{}, nil)
		ended, err := svc.revokeBySubject(context.Background(), "user-1", new("ou-1"), "")
		suite.Require().NoError(err)
		suite.Empty(ended)
		m.tx.AssertNotCalled(suite.T(), "Transact", mock.Anything, mock.Anything)
	})
	suite.Run("only the kept session", func() {
		svc, m := suite.newService()
		m.store.EXPECT().ListAllLiveBySubject(mock.Anything, "user-1", mock.Anything).
			Return([]Session{ssoSession("sess-1")}, nil)
		ended, err := svc.revokeBySubject(context.Background(), "user-1", nil, "sess-1")
		suite.Require().NoError(err)
		suite.Empty(ended)
		m.tx.AssertNotCalled(suite.T(), "Transact", mock.Anything, mock.Anything)
	})
}

func (suite *ServiceTestSuite) TestRevokeBySubject_Errors() {
	suite.Run("listing sessions fails", func() {
		svc, m := suite.newService()
		m.store.EXPECT().ListAllLiveBySubject(mock.Anything, "user-1", mock.Anything).Return(nil, errors.New("db down"))
		_, err := svc.revokeBySubject(context.Background(), "user-1", nil, "")
		suite.Require().Error(err)
	})
	suite.Run("transaction fails", func() {
		svc, m := suite.newService()
		m.store.EXPECT().ListAllLiveBySubject(mock.Anything, "user-1", mock.Anything).
			Return([]Session{ssoSession("sess-1")}, nil)
		runTx(m)
		m.store.EXPECT().DeleteSession(mock.Anything, "sess-1").Return(false, errors.New("db down"))
		_, err := svc.revokeBySubject(context.Background(), "user-1", nil, "")
		suite.Require().Error(err)
		suite.Contains(err.Error(), "failed to revoke subject sessions")
	})
}

// An administrator holding the system permission reaches every session. One holding only the org permission
// revokes within the organization unit its token names, and is refused when the token names none.
func (suite *ServiceTestSuite) TestRevokeSessionAPI_ConfinesToTheTokenOU() {
	suite.Run("system permission", func() {
		svc, m := suite.newService()
		m.store.EXPECT().GetByID(mock.Anything, "sess-1").Return(liveStoreSession(), nil)
		runTx(m)
		expectDeleted(m, "sess-1")
		expectUserDisplay(m)

		resp, svcErr := svc.RevokeSession(adminContext("ou-1", "system"), "sess-1")

		suite.Require().Nil(svcErr)
		suite.Require().Len(resp.Sessions, 1)
		suite.Equal("sess-1", resp.Sessions[0].ID)
		suite.Equal(providers.EntityCategoryUser, resp.Sessions[0].SubjectType)
		suite.Equal("Alice", resp.Sessions[0].SubjectDisplayName)
	})
	suite.Run("org permission under a unit", func() {
		svc, m := suite.newService()
		m.store.EXPECT().GetByID(mock.Anything, "sess-1").Return(liveStoreSession(), nil)
		runTx(m)
		m.store.EXPECT().ListBySessionIDs(mock.Anything, []string{"sess-1"}).
			Return([]Participant{{SessionID: "sess-1", OUID: "ou-2"}}, nil)

		resp, svcErr := svc.RevokeSession(adminContext("ou-1", "org:session:delete"), "sess-1")

		suite.Nil(svcErr, "a session out of reach is not an error, as a gone one is not")
		suite.Require().NotNil(resp)
		suite.Empty(resp.Sessions)
		m.store.AssertNotCalled(suite.T(), "DeleteSession", mock.Anything, mock.Anything)
	})
	suite.Run("org permission without a unit", func() {
		svc, _ := suite.newService()
		resp, svcErr := svc.RevokeSession(adminContext("", "org:session:delete"), "sess-1")
		suite.Equal(&tidcommon.ErrorUnauthorized, svcErr)
		suite.Nil(resp)
	})
	suite.Run("store error", func() {
		svc, m := suite.newService()
		m.store.EXPECT().GetByID(mock.Anything, "sess-1").Return(nil, errors.New("db down"))
		_, svcErr := svc.RevokeSession(adminContext("", "system"), "sess-1")
		suite.Equal(&tidcommon.InternalServerError, svcErr)
	})
}

// The response shows each participant's credentials and how it was asked to sign out: as the listener recorded,
// or not supported for an application no listener asked.
func (suite *ServiceTestSuite) TestRevokeSessionAPI_ReportsWhatEndingItDidForEachApplication() {
	revoker := NewCriteriaRevokerMock(suite.T())
	svc, m, listener := suite.newServiceWithListener(revoker)
	m.store.EXPECT().GetByID(mock.Anything, "sess-1").Return(liveStoreSession(), nil)
	runTx(m)
	expectDeleted(m, "sess-1",
		Participant{SessionID: "sess-1", AppID: "app-1", TokenFamilyID: "tfid-a"},
		Participant{SessionID: "sess-1", AppID: "app-2", TokenFamilyID: "tfid-b"},
		Participant{SessionID: "sess-1", AppID: "app-3"})
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, mock.Anything).Return(nil).Times(3)
	listener.EXPECT().OnEvent(mock.Anything, mock.Anything).Run(func(_ context.Context, ended TerminatedSession) {
		ended.Notifications.Record("app-1", NotificationStatusRequested, NotificationChannelBackchannelLogout)
		ended.Notifications.Record("app-2", NotificationStatusFailed, NotificationChannelBackchannelLogout)
	}).Once()
	expectUserDisplay(m)
	expectParticipants(m, []string{"app-1", "app-2", "app-3"}, appEntity("app-1"), appEntity("app-2"),
		appEntity("app-3"))
	expectApp(m, "app-1", "App One")
	expectApp(m, "app-2", "App Two")
	expectApp(m, "app-3", "App Three")

	resp, svcErr := svc.RevokeSession(adminContext("", "system"), "sess-1")

	suite.Require().Nil(svcErr)
	suite.Require().Len(resp.Sessions, 1)
	got := resp.Sessions[0]
	suite.Nil(got.IsCurrent)
	wants := []participantResponse{
		{AppID: "app-1", AppName: "App One", Credentials: credentialsRevoked,
			Notification: NotificationStatusRequested, Channel: NotificationChannelBackchannelLogout},
		{AppID: "app-2", AppName: "App Two", Credentials: credentialsRevoked,
			Notification: NotificationStatusFailed, Channel: NotificationChannelBackchannelLogout},
		{AppID: "app-3", AppName: "App Three", Credentials: credentialsNoneHeld,
			Notification: NotificationStatusNotSupported},
	}
	suite.Require().Len(got.Participants, len(wants))
	for i, want := range wants {
		p := got.Participants[i]
		suite.Equal(want.AppID, p.AppID)
		suite.Equal(want.AppName, p.AppName)
		suite.Equal(want.Credentials, p.Credentials, want.AppID)
		suite.Equal(want.Notification, p.Notification, want.AppID)
		suite.Equal(want.Channel, p.Channel, want.AppID)
	}

	body, err := json.Marshal(resp)
	suite.Require().NoError(err)
	suite.Contains(string(body), `"credentials":"revoked","notification":"requested","channel":"backchannel_logout"`)
	suite.Contains(string(body), `"credentials":"none_held","notification":"not_supported"}`)
}

// An administrator confined to an organization unit sees only the applications signed in under it, though the
// whole session ends.
func (suite *ServiceTestSuite) TestRevokeSessionAPI_ShowsOnlyTheParticipantsUnderTheTokenOU() {
	svc, m := suite.newService()
	revoker := NewCriteriaRevokerMock(suite.T())
	svc.criteriaRevoker = revoker
	svc.familiesEnforced = true
	m.store.EXPECT().GetByID(mock.Anything, "sess-1").Return(liveStoreSession(), nil)
	runTx(m)
	participants := []Participant{
		{SessionID: "sess-1", AppID: "app-1", OUID: "ou-1", TokenFamilyID: "tfid-a"},
		{SessionID: "sess-1", AppID: "app-2", OUID: "ou-2", TokenFamilyID: "tfid-b"},
	}
	m.store.EXPECT().ListBySessionIDs(mock.Anything, []string{"sess-1"}).Return(participants, nil).Once()
	expectDeleted(m, "sess-1", participants...)
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-a").Return(nil).Once()
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-b").Return(nil).Once()
	expectUserDisplay(m)
	expectParticipants(m, []string{"app-1"}, appEntity("app-1"))
	expectApp(m, "app-1", "App One")

	resp, svcErr := svc.RevokeSession(adminContext("ou-1", "org:session:delete"), "sess-1")

	suite.Require().Nil(svcErr)
	suite.Require().Len(resp.Sessions, 1)
	suite.Require().Len(resp.Sessions[0].Participants, 1)
	got := resp.Sessions[0].Participants[0]
	suite.Equal("app-1", got.AppID)
	suite.Equal(credentialsRevoked, got.Credentials)
	suite.Equal(NotificationStatusNotSupported, got.Notification, "without a listener no application is asked")
}

// With token revocation off, the families are still revoked, so the tokens stop once it's turned on. Until then
// OAuth accepts them, so each application reports none_held.
func (suite *ServiceTestSuite) TestRevokeSessionAPI_RevocationOffStillRevokesFamilies() {
	svc, m := suite.newService()
	revoker := NewCriteriaRevokerMock(suite.T())
	svc.criteriaRevoker = revoker
	m.store.EXPECT().GetByID(mock.Anything, "sess-1").Return(liveStoreSession(), nil)
	runTx(m)
	participant := Participant{SessionID: "sess-1", AppID: "app-1", OUID: "ou-1", TokenFamilyID: "tfid-a"}
	m.store.EXPECT().ListBySessionIDs(mock.Anything, []string{"sess-1"}).Return([]Participant{participant}, nil).Once()
	expectDeleted(m, "sess-1", participant)
	revoker.EXPECT().RevokeTokenFamily(mock.Anything, "tfid-a").Return(nil).Once()
	expectUserDisplay(m)
	expectParticipants(m, []string{"app-1"}, appEntity("app-1"))
	expectApp(m, "app-1", "App One")

	resp, svcErr := svc.RevokeSession(adminContext("ou-1", "org:session:delete"), "sess-1")

	suite.Require().Nil(svcErr)
	suite.Require().Len(resp.Sessions, 1)
	suite.Require().Len(resp.Sessions[0].Participants, 1)
	suite.Equal(credentialsNoneHeld, resp.Sessions[0].Participants[0].Credentials)
}

// A revocation names an agent participant as the listings do.
func (suite *ServiceTestSuite) TestRevokeSessionAPI_NamesAgentParticipant() {
	svc, m := suite.newService()
	m.store.EXPECT().GetByID(mock.Anything, "sess-1").Return(liveStoreSession(), nil)
	runTx(m)
	expectDeleted(m, "sess-1", Participant{SessionID: "sess-1", AppID: "agent-1"})
	expectUserDisplay(m)
	expectParticipants(m, []string{"agent-1"}, agentEntity("agent-1", "Trip Planner"))
	expectAgentTypeDisplay(m)
	expectAgentLogo(m, "agent-1", "https://example.com/agent-1.png")

	resp, svcErr := svc.RevokeSession(adminContext("", "system"), "sess-1")

	suite.Require().Nil(svcErr)
	suite.Require().Len(resp.Sessions, 1)
	suite.Require().Len(resp.Sessions[0].Participants, 1)
	got := resp.Sessions[0].Participants[0]
	suite.Equal(providers.EntityCategoryAgent, got.Type)
	suite.Equal("Trip Planner", got.AppName)
	suite.Equal("https://example.com/agent-1.png", got.AppLogoURL)
}

func (suite *ServiceTestSuite) TestRevokeSubjectSessionsAPI() {
	suite.Run("user's sessions", func() {
		svc, m := suite.newService()
		expectUserProfile(m, "Bob")
		m.store.EXPECT().ListAllLiveBySubject(mock.Anything, "user-1", mock.Anything).
			Return([]Session{ssoSession("sess-1"), ssoSession("sess-2")}, nil)
		runTx(m)
		expectDeleted(m, "sess-1")
		expectDeleted(m, "sess-2")

		resp, svcErr := svc.RevokeSubjectSessions(adminContext("", "system"), " user-1 ", "")

		suite.Require().Nil(svcErr)
		suite.Require().Len(resp.Sessions, 2)
		suite.Equal("sess-1", resp.Sessions[0].ID)
		suite.Equal("sess-2", resp.Sessions[1].ID)
		suite.Equal(providers.EntityCategoryUser, resp.Sessions[1].SubjectType)
		suite.Equal("Bob", resp.Sessions[1].SubjectDisplayName)
	})
	suite.Run("agent's sessions", func() {
		svc, m := suite.newService()
		expectAgentProfile(m, "Report Bot")
		m.store.EXPECT().ListAllLiveBySubject(mock.Anything, "agent-1", mock.Anything).
			Return([]Session{agentSession("sess-1")}, nil)
		runTx(m)
		expectDeleted(m, "sess-1")

		resp, svcErr := svc.RevokeSubjectSessions(adminContext("", "system"), "", " agent-1 ")

		suite.Require().Nil(svcErr)
		suite.Require().Len(resp.Sessions, 1)
		suite.Equal(providers.EntityCategoryAgent, resp.Sessions[0].SubjectType)
		suite.Equal("Report Bot", resp.Sessions[0].SubjectDisplayName)
	})
	suite.Run("none to revoke", func() {
		svc, m := suite.newService()
		expectSubject(m, "user-1", providers.EntityCategoryUser)
		m.store.EXPECT().ListAllLiveBySubject(mock.Anything, "user-1", mock.Anything).Return([]Session{}, nil)
		resp, svcErr := svc.RevokeSubjectSessions(adminContext("", "system"), "user-1", "")
		suite.Require().Nil(svcErr)
		suite.NotNil(resp.Sessions)
		suite.Empty(resp.Sessions)
	})
	suite.Run("another kind of subject", func() {
		svc, m := suite.newService()
		expectSubject(m, "user-1", providers.EntityCategoryUser)
		resp, svcErr := svc.RevokeSubjectSessions(adminContext("", "system"), "", "user-1")
		suite.Require().Nil(svcErr)
		suite.NotNil(resp.Sessions)
		suite.Empty(resp.Sessions)
		m.store.AssertNotCalled(suite.T(), "ListAllLiveBySubject", mock.Anything, mock.Anything, mock.Anything)
	})
	suite.Run("a subject deleted since", func() {
		svc, m := suite.newService()
		m.entities.EXPECT().GetEntityProfile(mock.Anything, "agent-1").Return(nil, entity.ErrEntityNotFound).Once()
		m.store.EXPECT().ListAllLiveBySubject(mock.Anything, "agent-1", mock.Anything).
			Return([]Session{agentSession("sess-1")}, nil)
		runTx(m)
		expectDeleted(m, "sess-1")
		resp, svcErr := svc.RevokeSubjectSessions(adminContext("", "system"), "", "agent-1")
		suite.Require().Nil(svcErr)
		suite.Require().Len(resp.Sessions, 1, "its sessions can still be ended")
		suite.Empty(resp.Sessions[0].SubjectType)
	})
	for name, filter := range map[string][2]string{
		"no filter": {"", ""}, "blank filter": {" ", ""}, "user and agent": {"u", "g"},
	} {
		suite.Run(name, func() {
			svc, m := suite.newService()
			_, svcErr := svc.RevokeSubjectSessions(adminContext("", "system"), filter[0], filter[1])
			suite.Equal(&errorInvalidRevokeFilter, svcErr)
			m.store.AssertNotCalled(suite.T(), "ListAllLiveBySubject", mock.Anything, mock.Anything, mock.Anything)
		})
	}
	suite.Run("org permission without a unit", func() {
		svc, _ := suite.newService()
		_, svcErr := svc.RevokeSubjectSessions(adminContext("", "org:session:delete"), "user-1", "")
		suite.Equal(&tidcommon.ErrorUnauthorized, svcErr)
	})
	suite.Run("subject read error", func() {
		svc, m := suite.newService()
		m.entities.EXPECT().GetEntityProfile(mock.Anything, "user-1").Return(nil, errors.New("db down")).Once()
		_, svcErr := svc.RevokeSubjectSessions(adminContext("", "system"), "user-1", "")
		suite.Equal(&tidcommon.InternalServerError, svcErr)
		m.store.AssertNotCalled(suite.T(), "ListAllLiveBySubject", mock.Anything, mock.Anything, mock.Anything)
	})
	suite.Run("store error", func() {
		svc, m := suite.newService()
		expectSubject(m, "user-1", providers.EntityCategoryUser)
		m.store.EXPECT().ListAllLiveBySubject(mock.Anything, "user-1", mock.Anything).Return(nil, errors.New("db down"))
		_, svcErr := svc.RevokeSubjectSessions(adminContext("", "system"), "user-1", "")
		suite.Equal(&tidcommon.InternalServerError, svcErr)
	})
}

// The caller revokes only a session its own list shows: one with an application signed in under the unit
// its own sign-in was recorded under. Any other is left as it is, without an error.
func (suite *ServiceTestSuite) TestRevokeOwnSessionAPI() {
	mine := &Participant{SessionID: "sess-1", AppID: "app-1", OUID: "ou-1", TokenFamilyID: "tfid-mine"}
	other := &Session{SessionID: "sess-2", SubjectID: "user-1", State: StateActive}
	suite.Run("revoked", func() {
		svc, m := suite.newService()
		m.store.EXPECT().GetSubjectParticipantByTokenFamily(mock.Anything, "user-1", "tfid-mine").Return(mine, nil)
		m.store.EXPECT().GetByID(mock.Anything, "sess-2").Return(other, nil)
		runTx(m)
		theirs := Participant{SessionID: "sess-2", AppID: "app-1", OUID: "ou-1"}
		m.store.EXPECT().ListBySessionIDs(mock.Anything, []string{"sess-2"}).Return([]Participant{theirs}, nil)
		expectDeleted(m, "sess-2", theirs)
		expectOwnSubject(m)
		expectParticipants(m, []string{"app-1"}, appEntity("app-1"))
		expectApp(m, "app-1", "App One")

		resp, svcErr := svc.RevokeOwnSession(selfContext("tfid-mine"), "sess-2")

		suite.Require().Nil(svcErr)
		suite.Require().Len(resp.Sessions, 1)
		got := resp.Sessions[0]
		suite.Equal("sess-2", got.ID)
		suite.Equal(providers.EntityCategoryUser, got.SubjectType)
		suite.Empty(got.SubjectDisplayName, "the caller's own sessions carry no display name")
		suite.Require().NotNil(got.IsCurrent)
		suite.False(*got.IsCurrent)
	})
	suite.Run("another user's", func() {
		svc, m := suite.newService()
		m.store.EXPECT().GetSubjectParticipantByTokenFamily(mock.Anything, "user-1", "tfid-mine").Return(mine, nil)
		m.store.EXPECT().GetByID(mock.Anything, "sess-2").Return(&Session{SessionID: "sess-2",
			SubjectID: "user-2", State: StateActive}, nil)
		resp, svcErr := svc.RevokeOwnSession(selfContext("tfid-mine"), "sess-2")
		suite.Nil(svcErr)
		suite.Empty(resp.Sessions)
		m.tx.AssertNotCalled(suite.T(), "Transact", mock.Anything, mock.Anything)
	})
	suite.Run("token family no session holds", func() {
		svc, m := suite.newService()
		m.store.EXPECT().GetSubjectParticipantByTokenFamily(mock.Anything, "user-1", "tfid-gone").Return(nil, nil)
		resp, svcErr := svc.RevokeOwnSession(selfContext("tfid-gone"), "sess-1")
		suite.Nil(svcErr)
		suite.NotNil(resp.Sessions)
		suite.Empty(resp.Sessions)
		m.store.AssertNotCalled(suite.T(), "GetByID", mock.Anything, mock.Anything)
	})
	suite.Run("no token family", func() {
		svc, m := suite.newService()
		resp, svcErr := svc.RevokeOwnSession(selfContext(""), "sess-1")
		suite.Nil(svcErr)
		suite.Empty(resp.Sessions)
		m.store.AssertNotCalled(suite.T(), "GetByID", mock.Anything, mock.Anything)
	})
	suite.Run("participant read fails", func() {
		svc, m := suite.newService()
		m.store.EXPECT().GetSubjectParticipantByTokenFamily(mock.Anything, "user-1", "tfid-mine").
			Return(nil, errors.New("db down"))
		_, svcErr := svc.RevokeOwnSession(selfContext("tfid-mine"), "sess-1")
		suite.Equal(&tidcommon.InternalServerError, svcErr)
	})
	suite.Run("revocation fails", func() {
		svc, m := suite.newService()
		m.store.EXPECT().GetSubjectParticipantByTokenFamily(mock.Anything, "user-1", "tfid-mine").Return(mine, nil)
		m.store.EXPECT().GetByID(mock.Anything, "sess-1").Return(nil, errors.New("db down"))
		_, svcErr := svc.RevokeOwnSession(selfContext("tfid-mine"), "sess-1")
		suite.Equal(&tidcommon.InternalServerError, svcErr)
	})
}

func (suite *ServiceTestSuite) TestRevokeOwnSessionsAPI() {
	mine := &Participant{SessionID: "sess-1", AppID: "app-1", OUID: "ou-1", TokenFamilyID: "tfid-mine"}
	sessions := []Session{ssoSession("sess-1"), ssoSession("sess-2")}
	suite.Run("all under the caller's unit", func() {
		svc, m := suite.newService()
		m.store.EXPECT().GetSubjectParticipantByTokenFamily(mock.Anything, "user-1", "tfid-mine").Return(mine, nil)
		m.store.EXPECT().ListAllLiveBySubject(mock.Anything, "user-1", mock.Anything).
			Return(slices.Clone(sessions), nil)
		runTx(m)
		elsewhere := Participant{SessionID: "sess-1", AppID: "app-9", OUID: "ou-2"}
		second := Participant{SessionID: "sess-2", AppID: "app-1", OUID: "ou-1"}
		m.store.EXPECT().ListBySessionIDs(mock.Anything, []string{"sess-1", "sess-2"}).
			Return([]Participant{*mine, elsewhere, second}, nil)
		expectDeleted(m, "sess-1", *mine, elsewhere)
		expectDeleted(m, "sess-2", second)
		expectOwnSubject(m)
		expectParticipants(m, []string{"app-1"}, appEntity("app-1"))
		expectApp(m, "app-1", "App One")

		resp, svcErr := svc.RevokeOwnSessions(selfContext("tfid-mine"), false)

		suite.Require().Nil(svcErr)
		suite.Require().Len(resp.Sessions, 2)
		suite.True(*resp.Sessions[0].IsCurrent, "the session the caller's token came from ends too")
		suite.False(*resp.Sessions[1].IsCurrent)
		suite.Require().Len(resp.Sessions[0].Participants, 1, "only the applications under the caller's unit")
		suite.Equal("app-1", resp.Sessions[0].Participants[0].AppID)
	})
	suite.Run("excluding the current session", func() {
		svc, m, listener := suite.newServiceWithListener(nil)
		m.store.EXPECT().GetSubjectParticipantByTokenFamily(mock.Anything, "user-1", "tfid-mine").Return(mine, nil)
		m.store.EXPECT().ListAllLiveBySubject(mock.Anything, "user-1", mock.Anything).
			Return(slices.Clone(sessions), nil)
		runTx(m)
		second := Participant{SessionID: "sess-2", AppID: "app-1", OUID: "ou-1"}
		m.store.EXPECT().ListBySessionIDs(mock.Anything, []string{"sess-2"}).Return([]Participant{second}, nil)
		expectDeleted(m, "sess-2", second)
		expectOwnSubject(m)
		expectParticipants(m, []string{"app-1"}, appEntity("app-1"))
		expectApp(m, "app-1", "App One")
		// Only the revoked session is announced, so the kept one's applications get no logout.
		listener.EXPECT().OnEvent(mock.Anything, mock.MatchedBy(func(ended TerminatedSession) bool {
			return ended.SessionID == "sess-2" && ended.Reason == TerminationReasonSessionRevocation
		})).Once()

		resp, svcErr := svc.RevokeOwnSessions(selfContext("tfid-mine"), true)

		suite.Require().Nil(svcErr)
		suite.Require().Len(resp.Sessions, 1)
		suite.Equal("sess-2", resp.Sessions[0].ID)
		suite.False(*resp.Sessions[0].IsCurrent)
		m.store.AssertNotCalled(suite.T(), "DeleteSession", mock.Anything, "sess-1")
	})
	suite.Run("a token no session holds sees nothing to revoke", func() {
		svc, m := suite.newService()
		m.store.EXPECT().GetSubjectParticipantByTokenFamily(mock.Anything, "user-1", "tfid-gone").Return(nil, nil)
		resp, svcErr := svc.RevokeOwnSessions(selfContext("tfid-gone"), false)
		suite.Nil(svcErr)
		suite.Empty(resp.Sessions)
		m.store.AssertNotCalled(suite.T(), "ListAllLiveBySubject", mock.Anything, mock.Anything, mock.Anything)
	})
	suite.Run("excludeCurrent with a token no session holds", func() {
		svc, m := suite.newService()
		m.store.EXPECT().GetSubjectParticipantByTokenFamily(mock.Anything, "user-1", "tfid-gone").Return(nil, nil)
		resp, svcErr := svc.RevokeOwnSessions(selfContext("tfid-gone"), true)
		suite.Equal(&ErrorCurrentSessionUnknown, svcErr)
		suite.Nil(resp)
	})
	suite.Run("excludeCurrent without a token family", func() {
		svc, _ := suite.newService()
		_, svcErr := svc.RevokeOwnSessions(selfContext(""), true)
		suite.Equal(&ErrorCurrentSessionUnknown, svcErr)
	})
	suite.Run("participant read fails", func() {
		svc, m := suite.newService()
		m.store.EXPECT().GetSubjectParticipantByTokenFamily(mock.Anything, "user-1", "tfid-mine").
			Return(nil, errors.New("db down"))
		_, svcErr := svc.RevokeOwnSessions(selfContext("tfid-mine"), false)
		suite.Equal(&tidcommon.InternalServerError, svcErr)
	})
	suite.Run("revocation fails", func() {
		svc, m := suite.newService()
		m.store.EXPECT().GetSubjectParticipantByTokenFamily(mock.Anything, "user-1", "tfid-mine").Return(mine, nil)
		m.store.EXPECT().ListAllLiveBySubject(mock.Anything, "user-1", mock.Anything).Return(nil, errors.New("db down"))
		_, svcErr := svc.RevokeOwnSessions(selfContext("tfid-mine"), false)
		suite.Equal(&tidcommon.InternalServerError, svcErr)
	})
}

// --- Participant writes under the session row's lock ---

// A save into a session that a sign-out ended after it was resolved, or that expired while the lock waited, writes
// nothing: such a session ends the save without an error, for the flow to go on without it, and a failed lock fails it.
func (suite *ServiceTestSuite) TestSaveCheckpoint_WritesNothingWhenTheSessionEndedMeanwhile() {
	for _, tc := range []struct {
		name      string
		locked    *Session
		lockErr   error
		wantEnded bool
	}{
		{name: "the session is gone", wantEnded: true},
		{name: "the session expired while the lock waited", locked: expiredStoreSession(), wantEnded: true},
		{name: "the lock fails", lockErr: errors.New("db down")},
	} {
		suite.Run(tc.name, func() {
			svc, m := suite.newService()
			m.store.EXPECT().GetByHandle(mock.Anything, testHandle).Return(liveStoreSession(), nil)
			m.store.EXPECT().TouchAuthenticatedAt(mock.Anything, "sess-1", mock.Anything, mock.Anything,
				mock.Anything).Return(nil)
			runTx(m)
			m.store.EXPECT().LockSession(mock.Anything, "sess-1").Return(tc.locked, tc.lockErr).Once()
			in := saveInput()
			in.HandleHint = testHandle

			res, err := svc.SaveCheckpoint(context.Background(), in)

			if tc.wantEnded {
				suite.Require().NoError(err)
				suite.Equal(SaveCheckpointResult{Ended: true}, res)
			} else {
				suite.Require().Error(err)
			}
			m.store.AssertNotCalled(suite.T(), "CreateContext", mock.Anything, mock.Anything)
			m.store.AssertNotCalled(suite.T(), "Record", mock.Anything, mock.Anything)
		})
	}
}

// A load records its participant under the loaded session's lock, in one transaction.
func (suite *ServiceTestSuite) TestLoadCheckpoint_RecordsTheParticipantUnderTheSessionsLock() {
	svc, m := suite.newService()
	m.store.EXPECT().Update(mock.Anything, mock.Anything).Return(nil).Maybe()
	m.tx.EXPECT().Transact(mock.Anything, mock.Anything).RunAndReturn(
		func(ctx context.Context, fn func(context.Context) error) error {
			return fn(context.WithValue(ctx, txContextKey{}, true))
		}).Once()
	insideTx := mock.MatchedBy(func(ctx context.Context) bool { return ctx.Value(txContextKey{}) != nil })
	var locked bool
	m.store.EXPECT().LockSession(insideTx, "sess-1").RunAndReturn(
		func(context.Context, string) (*Session, error) {
			locked = true
			return liveStoreSession(), nil
		}).Once()
	m.store.EXPECT().Record(insideTx, mock.Anything).RunAndReturn(
		func(context.Context, Participant) (string, error) {
			suite.True(locked, "the participant is written after the lock")
			return testTokenFamilyID, nil
		}).Once()
	in := loadInput()
	in.Session = liveStoreSession()
	in.Context = &SessionContext{SessionID: "sess-1", CheckpointID: "session"}

	loaded, err := svc.LoadCheckpoint(context.Background(), in)

	suite.Require().NoError(err)
	suite.Equal(testTokenFamilyID, loaded.TokenFamilyID)
}

// A sign-out that ended the session after the SSO-Check node resolved it, or its deadline passing while the lock
// waited, fails the load, even for a grant with no token family, whose participant write is otherwise best-effort.
func (suite *ServiceTestSuite) TestLoadCheckpoint_FailsWhenTheSessionEndedMeanwhile() {
	for ended, locked := range map[string]*Session{"gone": nil, "expired while it waited": expiredStoreSession()} {
		for name, in := range map[string]LoadCheckpointInput{
			"with a token family": loadInput(), "without a token family": noTFIDLoadInput(),
		} {
			suite.Run(ended+", "+name, func() {
				svc, m := suite.newService()
				m.store.EXPECT().Update(mock.Anything, mock.Anything).Return(nil).Maybe()
				runTx(m)
				m.store.EXPECT().LockSession(mock.Anything, "sess-1").Return(locked, nil).Once()
				in.Session = liveStoreSession()
				in.Context = &SessionContext{SessionID: "sess-1", CheckpointID: "session"}

				loaded, err := svc.LoadCheckpoint(context.Background(), in)

				suite.Require().ErrorIs(err, errSessionEnded)
				suite.Nil(loaded.Session)
				m.store.AssertNotCalled(suite.T(), "Record", mock.Anything, mock.Anything)
			})
		}
	}
}

// --- RemoveParticipant ---

// removedParticipant is the participant of sess-1 that holds tfid-a.
func removedParticipant() Participant {
	return Participant{SessionID: "sess-1", AppID: "app-1", TokenFamilyID: "tfid-a"}
}

// expectRemovalFrom sets up the read RemoveParticipant makes before its transaction, for the participant of a
// session of the given type, and the transaction that locks the session against every writer and removes it.
func expectRemovalFrom(m *serviceMocks, sessionType Type) {
	p := removedParticipant()
	m.store.EXPECT().GetParticipantByTokenFamily(mock.Anything, "tfid-a").Return(&p, nil).Once()
	runTx(m)
	m.store.EXPECT().LockSessionForDelete(mock.Anything, "sess-1").
		Return(&Session{SessionID: "sess-1", Type: sessionType, SubjectID: "user-1"}, nil).Once()
	m.store.EXPECT().DeleteParticipantByTokenFamily(mock.Anything, "sess-1", "tfid-a").
		Return([]Participant{p}, nil).Once()
}

// Revoking the only grant of a direct session ends it, and the end is announced like any other termination.
func (suite *ServiceTestSuite) TestRemoveParticipant_EndsADirectSessionLeftWithNoParticipant() {
	svc, m, listener := suite.newServiceWithListener(nil)
	expectRemovalFrom(m, TypeDirect)
	m.store.EXPECT().ListBySessionID(mock.Anything, "sess-1").Return(nil, nil).Once()
	expectDeleted(m, "sess-1")
	listener.EXPECT().OnEvent(mock.Anything, terminatedEvent(TerminatedSession{
		SessionID: "sess-1", SubjectID: "user-1", Reason: TerminationReasonGrantRevoked,
	})).Once()

	suite.Require().NoError(svc.RemoveParticipant(context.Background(), "tfid-a", "app-1", audit.Actor{}))
}

// Revoking the last grant of a direct session that expiry had already ended deletes the session without announcing it.
func (suite *ServiceTestSuite) TestRemoveParticipant_AnnouncesNothingForAnExpiredSession() {
	svc, m, listener := suite.newServiceWithListener(nil)
	p := removedParticipant()
	m.store.EXPECT().GetParticipantByTokenFamily(mock.Anything, "tfid-a").Return(&p, nil).Once()
	runTx(m)
	m.store.EXPECT().LockSessionForDelete(mock.Anything, "sess-1").Return(&Session{SessionID: "sess-1",
		Type: TypeDirect, SubjectID: "user-1", IdleExpiresAt: time.Now().Add(-time.Minute)}, nil).Once()
	m.store.EXPECT().DeleteParticipantByTokenFamily(mock.Anything, "sess-1", "tfid-a").
		Return([]Participant{p}, nil).Once()
	m.store.EXPECT().ListBySessionID(mock.Anything, "sess-1").Return(nil, nil).Once()
	expectDeleted(m, "sess-1")

	suite.Require().NoError(svc.RemoveParticipant(context.Background(), "tfid-a", "app-1", audit.Actor{}))
	listener.AssertNotCalled(suite.T(), "OnEvent", mock.Anything, mock.Anything)
}

// A direct session another participant still takes part in continues.
func (suite *ServiceTestSuite) TestRemoveParticipant_KeepsADirectSessionWithAnotherParticipant() {
	svc, m := suite.newService()
	expectRemovalFrom(m, TypeDirect)
	m.store.EXPECT().ListBySessionID(mock.Anything, "sess-1").
		Return([]Participant{{SessionID: "sess-1", AppID: "app-1", OUID: "ou-2", TokenFamilyID: "tfid-b"}}, nil).
		Once()

	suite.Require().NoError(svc.RemoveParticipant(context.Background(), "tfid-a", "app-1", audit.Actor{}))
	m.store.AssertNotCalled(suite.T(), "DeleteSession", mock.Anything, mock.Anything)
}

// An SSO session continues without the participant, so the application can sign in again through it.
func (suite *ServiceTestSuite) TestRemoveParticipant_KeepsAnSSOSession() {
	svc, m := suite.newService()
	expectRemovalFrom(m, TypeSSO)

	suite.Require().NoError(svc.RemoveParticipant(context.Background(), "tfid-a", "app-1", audit.Actor{}))
	m.store.AssertNotCalled(suite.T(), "ListBySessionID", mock.Anything, mock.Anything)
	m.store.AssertNotCalled(suite.T(), "DeleteSession", mock.Anything, mock.Anything)
}

// Nothing is removed when no participant of the application holds the family, its session is gone, or the
// participant took a new family before the delete.
func (suite *ServiceTestSuite) TestRemoveParticipant_RemovesNothingThatNoLongerHoldsTheFamily() {
	suite.Run("no family", func() {
		svc, m := suite.newService()
		suite.NoError(svc.RemoveParticipant(context.Background(), "", "app-1", audit.Actor{}))
		m.store.AssertNotCalled(suite.T(), "GetParticipantByTokenFamily", mock.Anything, mock.Anything)
	})
	suite.Run("no application", func() {
		svc, m := suite.newService()
		suite.NoError(svc.RemoveParticipant(context.Background(), "tfid-a", "", audit.Actor{}))
		m.store.AssertNotCalled(suite.T(), "GetParticipantByTokenFamily", mock.Anything, mock.Anything)
	})
	suite.Run("no participant holds the family", func() {
		svc, m := suite.newService()
		m.store.EXPECT().GetParticipantByTokenFamily(mock.Anything, "tfid-a").Return(nil, nil)
		suite.NoError(svc.RemoveParticipant(context.Background(), "tfid-a", "app-1", audit.Actor{}))
	})
	suite.Run("another application's participant holds the family", func() {
		// A token exchange gives the client it issues to the subject token's family.
		svc, m := suite.newService()
		p := removedParticipant()
		m.store.EXPECT().GetParticipantByTokenFamily(mock.Anything, "tfid-a").Return(&p, nil)
		suite.NoError(svc.RemoveParticipant(context.Background(), "tfid-a", "app-exchanging", audit.Actor{}))
		m.store.AssertNotCalled(suite.T(), "LockSessionForDelete", mock.Anything, mock.Anything)
	})
	suite.Run("the session is gone when locked", func() {
		// A second revocation of the grant waits on the lock, and finds the session the first one ended.
		svc, m := suite.newService()
		p := removedParticipant()
		m.store.EXPECT().GetParticipantByTokenFamily(mock.Anything, "tfid-a").Return(&p, nil)
		runTx(m)
		m.store.EXPECT().LockSessionForDelete(mock.Anything, "sess-1").Return(nil, nil)
		suite.NoError(svc.RemoveParticipant(context.Background(), "tfid-a", "app-1", audit.Actor{}))
		m.store.AssertNotCalled(suite.T(), "DeleteParticipantByTokenFamily", mock.Anything, mock.Anything,
			mock.Anything)
	})
	suite.Run("the participant took a new family", func() {
		svc, m := suite.newService()
		p := removedParticipant()
		m.store.EXPECT().GetParticipantByTokenFamily(mock.Anything, "tfid-a").Return(&p, nil)
		runTx(m)
		m.store.EXPECT().LockSessionForDelete(mock.Anything, "sess-1").
			Return(&Session{SessionID: "sess-1", Type: TypeDirect}, nil)
		m.store.EXPECT().DeleteParticipantByTokenFamily(mock.Anything, "sess-1", "tfid-a").Return(nil, nil)
		suite.NoError(svc.RemoveParticipant(context.Background(), "tfid-a", "app-1", audit.Actor{}))
		m.store.AssertNotCalled(suite.T(), "DeleteSession", mock.Anything, mock.Anything)
	})
}

// A failed read or write is returned, and the transaction it ran in rolls back, so nothing is removed.
func (suite *ServiceTestSuite) TestRemoveParticipant_ReturnsAStoreFailure() {
	p := removedParticipant()
	suite.Run("the lookup fails", func() {
		svc, m := suite.newService()
		m.store.EXPECT().GetParticipantByTokenFamily(mock.Anything, "tfid-a").Return(nil, errors.New("db down"))
		suite.ErrorContains(svc.RemoveParticipant(context.Background(), "tfid-a", "app-1", audit.Actor{}),
			"failed to find the participant")
	})
	suite.Run("the lock fails", func() {
		svc, m := suite.newService()
		m.store.EXPECT().GetParticipantByTokenFamily(mock.Anything, "tfid-a").Return(&p, nil)
		runTx(m)
		m.store.EXPECT().LockSessionForDelete(mock.Anything, "sess-1").Return(nil, errors.New("db down"))
		suite.ErrorContains(svc.RemoveParticipant(context.Background(), "tfid-a", "app-1", audit.Actor{}),
			"failed to remove the session participant")
		m.store.AssertNotCalled(suite.T(), "DeleteParticipantByTokenFamily", mock.Anything, mock.Anything,
			mock.Anything)
	})
	suite.Run("the delete fails", func() {
		svc, m := suite.newService()
		m.store.EXPECT().GetParticipantByTokenFamily(mock.Anything, "tfid-a").Return(&p, nil)
		runTx(m)
		m.store.EXPECT().LockSessionForDelete(mock.Anything, "sess-1").
			Return(&Session{SessionID: "sess-1", Type: TypeDirect}, nil)
		m.store.EXPECT().DeleteParticipantByTokenFamily(mock.Anything, "sess-1", "tfid-a").
			Return(nil, errors.New("db down"))
		suite.ErrorContains(svc.RemoveParticipant(context.Background(), "tfid-a", "app-1", audit.Actor{}),
			"failed to remove the session participant")
	})
	suite.Run("reading the remaining participants fails", func() {
		svc, m := suite.newService()
		expectRemovalFrom(m, TypeDirect)
		m.store.EXPECT().ListBySessionID(mock.Anything, "sess-1").Return(nil, errors.New("db down")).Once()
		suite.ErrorContains(svc.RemoveParticipant(context.Background(), "tfid-a", "app-1", audit.Actor{}),
			"failed to remove the session participant")
		m.store.AssertNotCalled(suite.T(), "DeleteSession", mock.Anything, mock.Anything)
	})
	suite.Run("deleting the session fails", func() {
		svc, m := suite.newService()
		expectRemovalFrom(m, TypeDirect)
		m.store.EXPECT().ListBySessionID(mock.Anything, "sess-1").Return(nil, nil).Once()
		m.store.EXPECT().DeleteSession(mock.Anything, "sess-1").Return(false, errors.New("db down")).Once()
		suite.ErrorContains(svc.RemoveParticipant(context.Background(), "tfid-a", "app-1", audit.Actor{}),
			"failed to remove the session participant")
	})
}
