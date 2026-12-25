// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/tests/mocks/database/providermock"
)

const testDeploymentID = "test-deployment-id"

type StoreTestSuite struct {
	suite.Suite
	mockDBProvider *providermock.DBProviderInterfaceMock
	mockDBClient   *providermock.DBClientInterfaceMock
	store          *store
}

func TestStoreTestSuite(t *testing.T) {
	suite.Run(t, new(StoreTestSuite))
}

func (s *StoreTestSuite) SetupTest() {
	s.mockDBProvider = &providermock.DBProviderInterfaceMock{}
	s.mockDBClient = &providermock.DBClientInterfaceMock{}
	s.store = &store{
		dbProvider:   s.mockDBProvider,
		deploymentID: testDeploymentID,
	}
}

func (s *StoreTestSuite) sampleSession() Session {
	base := time.Date(2026, 6, 16, 10, 0, 0, 0, time.UTC)
	return Session{
		SessionID:       "sess-1",
		Type:            TypeSSO,
		SubjectID:       "user-1",
		FlowID:          "flow-1",
		FlowVersion:     2,
		FlowExecutionID: "exec-1",
		HandleID:        "handle-abc",
		AuthenticatedAt: base,
		CreatedAt:       base,
		LastActiveAt:    base,
		// IdleExpiresAt left zero on purpose to exercise the nullable path.
		AbsoluteExpiresAt: base.Add(8 * time.Hour),
		Properties: SessionProperties{
			UserAgent:    "Mozilla/5.0 (Macintosh) Chrome/140.0",
			LastActiveIP: "203.0.113.24",
		},
		State:   StateActive,
		Version: 1,
	}
}

// sampleProperties is sampleSession's properties as stored in the PROPERTIES column.
const sampleProperties = `{"userAgent":"Mozilla/5.0 (Macintosh) Chrome/140.0","lastActiveIp":"203.0.113.24"}`

func (s *StoreTestSuite) TestNewStore() {
	st := newStore(s.mockDBProvider, testDeploymentID)
	s.NotNil(st)
	s.Implements((*sessionStore)(nil), st)
}

func (s *StoreTestSuite) TestCreate_Success() {
	sess := s.sampleSession()

	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("ExecuteContext", context.Background(), queryCreateSession,
		sess.SessionID, string(TypeSSO), sess.SubjectID, sess.FlowID, sess.FlowVersion,
		sess.FlowExecutionID, nullableString(sess.OriginSessionID), sess.HandleID,
		sess.AuthenticatedAt, sess.CreatedAt, sess.LastActiveAt,
		nil, sess.AbsoluteExpiresAt, sampleProperties,
		string(sess.State), sess.Version, testDeploymentID).
		Return(int64(1), nil)

	inserted, err := s.store.Create(context.Background(), sess)

	s.NoError(err)
	s.True(inserted)
	s.mockDBProvider.AssertExpectations(s.T())
	s.mockDBClient.AssertExpectations(s.T())
}

func (s *StoreTestSuite) TestCreate_DBError() {
	sess := s.sampleSession()

	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("ExecuteContext", context.Background(), queryCreateSession,
		sess.SessionID, string(TypeSSO), sess.SubjectID, sess.FlowID, sess.FlowVersion,
		sess.FlowExecutionID, nullableString(sess.OriginSessionID), sess.HandleID,
		sess.AuthenticatedAt, sess.CreatedAt, sess.LastActiveAt,
		nil, sess.AbsoluteExpiresAt, sampleProperties,
		string(sess.State), sess.Version, testDeploymentID).
		Return(int64(0), errors.New("db down"))

	_, err := s.store.Create(context.Background(), sess)

	s.Error(err)
	s.Contains(err.Error(), "failed to create session")
}

// An insert the flow execution's existing session turns into a no-op reports that it inserted nothing.
func (s *StoreTestSuite) TestCreate_ReportsAnInsertThatChangedNothing() {
	sess := s.sampleSession()

	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("ExecuteContext", context.Background(), queryCreateSession,
		sess.SessionID, string(TypeSSO), sess.SubjectID, sess.FlowID, sess.FlowVersion,
		sess.FlowExecutionID, nullableString(sess.OriginSessionID), sess.HandleID,
		sess.AuthenticatedAt, sess.CreatedAt, sess.LastActiveAt,
		nil, sess.AbsoluteExpiresAt, sampleProperties,
		string(sess.State), sess.Version, testDeploymentID).
		Return(int64(0), nil)

	inserted, err := s.store.Create(context.Background(), sess)

	s.NoError(err)
	s.False(inserted)
}

func (s *StoreTestSuite) TestGetByHandle_Hit() {
	base := time.Date(2026, 6, 16, 10, 0, 0, 0, time.UTC)
	row := map[string]interface{}{
		"session_id":          "sess-1",
		"subject_id":          "user-1",
		"flow_id":             "flow-1",
		"flow_version":        int64(2),
		"flow_execution_id":   "exec-1",
		"origin_session_id":   nil,
		"handle_id":           "handle-abc",
		"handle_issued_at":    base,
		"handle_expires_at":   base.Add(time.Hour),
		"authenticated_at":    base,
		"created_at":          base,
		"last_active_at":      base,
		"idle_expires_at":     nil,
		"absolute_expires_at": base.Add(8 * time.Hour),
		"properties":          []byte(`{"lastActiveIp":"203.0.113.10"}`),
		"state":               "ACTIVE",
		"version":             int64(3),
	}

	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryGetSessionByHandle,
		"handle-abc", testDeploymentID).
		Return([]map[string]interface{}{row}, nil)

	got, err := s.store.GetByHandle(context.Background(), "handle-abc")

	s.NoError(err)
	s.Require().NotNil(got)
	s.Equal("sess-1", got.SessionID)
	s.Equal("user-1", got.SubjectID)
	s.Equal("flow-1", got.FlowID)
	s.Equal(2, got.FlowVersion)
	s.Equal("handle-abc", got.HandleID)
	s.Equal(StateActive, got.State)
	s.Equal(3, got.Version)
	s.True(got.AbsoluteExpiresAt.Equal(base.Add(8 * time.Hour)))
	s.True(got.IdleExpiresAt.IsZero())
	s.Empty(got.Properties.UserAgent, "a key missing from the properties maps to an empty string")
	s.Equal("203.0.113.10", got.Properties.LastActiveIP)
}

func (s *StoreTestSuite) TestBuildSessionFromRow_Properties() {
	base := time.Date(2026, 6, 16, 10, 0, 0, 0, time.UTC)
	row := func(properties interface{}) map[string]interface{} {
		return map[string]interface{}{
			"session_id": "sess-1", "subject_id": "user-1", "flow_id": "flow-1", "flow_version": int64(2),
			"flow_execution_id": "exec-1", "handle_id": "handle-abc", "authenticated_at": base,
			"created_at": base, "last_active_at": base, "state": "ACTIVE", "version": int64(1),
			"properties": properties,
		}
	}

	got, err := buildSessionFromRow(row(nil))
	s.Require().NoError(err)
	s.Equal(SessionProperties{}, got.Properties, "a session recorded without properties has none")

	got, err = buildSessionFromRow(row(sampleProperties))
	s.Require().NoError(err)
	s.Equal(s.sampleSession().Properties, got.Properties)

	got, err = buildSessionFromRow(row("{not json"))
	s.Require().NoError(err, "unreadable properties don't fail the session load")
	s.Equal(SessionProperties{}, got.Properties)
}

func (s *StoreTestSuite) TestGetByHandle_Miss() {
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryGetSessionByHandle,
		"missing", testDeploymentID).
		Return([]map[string]interface{}{}, nil)

	got, err := s.store.GetByHandle(context.Background(), "missing")

	s.NoError(err)
	s.Nil(got)
}

func (s *StoreTestSuite) TestGetByExecutionID_Hit() {
	base := time.Date(2026, 6, 16, 10, 0, 0, 0, time.UTC)
	row := map[string]interface{}{
		"session_id":          "sess-1",
		"subject_id":          "user-1",
		"flow_id":             "flow-1",
		"flow_version":        int64(2),
		"flow_execution_id":   "exec-1",
		"handle_id":           "handle-abc",
		"authenticated_at":    base,
		"created_at":          base,
		"last_active_at":      base,
		"idle_expires_at":     nil,
		"absolute_expires_at": base.Add(8 * time.Hour),
		"state":               "ACTIVE",
		"version":             int64(1),
	}

	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryGetSessionByExecutionID,
		"exec-1", testDeploymentID).
		Return([]map[string]interface{}{row}, nil)

	got, err := s.store.GetByExecutionID(context.Background(), "exec-1")

	s.NoError(err)
	s.Require().NotNil(got)
	s.Equal("sess-1", got.SessionID)
	s.Equal("exec-1", got.FlowExecutionID)
}

func (s *StoreTestSuite) TestGetByExecutionID_Miss() {
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryGetSessionByExecutionID,
		"missing", testDeploymentID).
		Return([]map[string]interface{}{}, nil)

	got, err := s.store.GetByExecutionID(context.Background(), "missing")

	s.NoError(err)
	s.Nil(got)
}

// GetByID finds a direct session too, so a refresh token from a login without a Session node is checked.
func (s *StoreTestSuite) TestGetByID_Hit() {
	base := time.Date(2026, 6, 16, 10, 0, 0, 0, time.UTC)
	row := map[string]interface{}{
		"session_id": "sess-1", "type": "DIRECT", "subject_id": "user-1", "flow_id": "flow-1",
		"flow_version": int64(2), "flow_execution_id": nil, "origin_session_id": nil, "handle_id": nil,
		"authenticated_at": base, "created_at": base, "last_active_at": base,
		"idle_expires_at": base.Add(2 * time.Hour), "absolute_expires_at": base.Add(8 * time.Hour),
		"state": "ACTIVE", "version": int64(1),
	}
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryGetSessionByID,
		"sess-1", testDeploymentID).Return([]map[string]interface{}{row}, nil)

	got, err := s.store.GetByID(context.Background(), "sess-1")

	s.NoError(err)
	s.Require().NotNil(got)
	s.Equal("sess-1", got.SessionID)
	s.Equal(TypeDirect, got.Type)
	s.Equal(base.Add(2*time.Hour), got.IdleExpiresAt)
	s.Equal(base.Add(8*time.Hour), got.AbsoluteExpiresAt)
}

func (s *StoreTestSuite) TestGetByID_OfflineSessionIncludesOrigin() {
	base := time.Date(2026, 6, 16, 10, 0, 0, 0, time.UTC)
	row := map[string]interface{}{
		"session_id": "offline-1", "type": "OFFLINE", "subject_id": "user-1", "flow_id": "flow-1",
		"flow_version": int64(2), "flow_execution_id": nil, "origin_session_id": "interactive-1", "handle_id": nil,
		"authenticated_at": base, "created_at": base, "last_active_at": base,
		"idle_expires_at": base.Add(24 * time.Hour), "absolute_expires_at": base.Add(90 * 24 * time.Hour),
		"state": "ACTIVE", "version": int64(1),
	}
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryGetSessionByID,
		"offline-1", testDeploymentID).Return([]map[string]interface{}{row}, nil)

	got, err := s.store.GetByID(context.Background(), "offline-1")

	s.NoError(err)
	s.Require().NotNil(got)
	s.Equal(TypeOffline, got.Type)
	s.Equal("interactive-1", got.OriginSessionID)
	s.Empty(got.FlowExecutionID)
	s.Empty(got.HandleID)
}

func (s *StoreTestSuite) TestGetByID_Miss() {
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryGetSessionByID,
		"missing", testDeploymentID).Return([]map[string]interface{}{}, nil)

	got, err := s.store.GetByID(context.Background(), "missing")

	s.NoError(err)
	s.Nil(got)
}

func (s *StoreTestSuite) TestGetByID_QueryError() {
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryGetSessionByID,
		"sess-1", testDeploymentID).Return(nil, errors.New("db down"))

	got, err := s.store.GetByID(context.Background(), "sess-1")

	s.Error(err)
	s.Nil(got)
}

func (s *StoreTestSuite) TestListByConsentID_ScopesToDeployment() {
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryListSessionsByConsentID,
		"consent-1", testDeploymentID).Return([]map[string]interface{}{}, nil)

	got, err := s.store.ListByConsentID(context.Background(), "consent-1")

	s.NoError(err)
	s.Empty(got)
	s.mockDBClient.AssertExpectations(s.T())
}

func (s *StoreTestSuite) TestListBySubject() {
	base := time.Date(2026, 6, 16, 10, 0, 0, 0, time.UTC)
	row := map[string]interface{}{
		"session_id": "sess-1", "subject_id": "user-1", "flow_id": "flow-1",
		"flow_version": int64(2), "flow_execution_id": "exec-1", "origin_session_id": nil, "handle_id": "handle-abc",
		"authenticated_at": base, "created_at": base, "last_active_at": base,
		"idle_expires_at": nil, "absolute_expires_at": base.Add(8 * time.Hour),
		"state": "ACTIVE", "version": int64(1),
	}
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryListSessionsBySubject,
		"user-1", testDeploymentID).Return([]map[string]interface{}{row}, nil)

	got, err := s.store.ListBySubject(context.Background(), "user-1")

	s.NoError(err)
	s.Require().Len(got, 1)
	s.Equal("sess-1", got[0].SessionID)
	s.Equal("user-1", got[0].SubjectID)
}

func (s *StoreTestSuite) TestUpdate_Success() {
	sess := s.sampleSession()

	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("ExecuteContext", context.Background(), queryUpdateSession,
		sess.FlowVersion, sess.HandleID,
		sess.LastActiveAt, sampleProperties, nil, sess.AbsoluteExpiresAt,
		string(sess.State), sess.SessionID, testDeploymentID, sess.Version).
		Return(int64(1), nil)

	err := s.store.Update(context.Background(), &sess)

	s.NoError(err)
	s.Equal(2, sess.Version) // optimistic version bumped in memory
	s.mockDBClient.AssertExpectations(s.T())
}

// TestTouchAuthenticatedAt_Success pins the parameter order of the refresh statement. The query
// binds the new authentication time twice (AUTHENTICATED_AT and LAST_ACTIVE_AT) and the properties
// before the idle deadline, so a reordering here would silently write the wrong column rather than fail.
func (s *StoreTestSuite) TestTouchAuthenticatedAt_Success() {
	sess := s.sampleSession()
	authAt := sess.LastActiveAt.Add(time.Hour)
	idleAt := authAt.Add(30 * time.Minute)

	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("ExecuteContext", context.Background(), queryTouchAuthenticatedAt,
		authAt, authAt, sampleProperties, idleAt, sess.SessionID, testDeploymentID).
		Return(int64(1), nil)

	err := s.store.TouchAuthenticatedAt(context.Background(), sess.SessionID, authAt, idleAt, sess.Properties)

	s.NoError(err)
	s.mockDBClient.AssertExpectations(s.T())
}

// TestTouchAuthenticatedAt_NoRowsIsNotAnError verifies the deliberate absence of a version guard: a
// session deleted concurrently matches no row, and that is not a failure worth surfacing, unlike
// Update where a zero row count means a lost optimistic-lock race.
func (s *StoreTestSuite) TestTouchAuthenticatedAt_NoRowsIsNotAnError() {
	sess := s.sampleSession()
	authAt := sess.LastActiveAt

	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("ExecuteContext", context.Background(), queryTouchAuthenticatedAt,
		authAt, authAt, nil, authAt, sess.SessionID, testDeploymentID).
		Return(int64(0), nil)

	err := s.store.TouchAuthenticatedAt(context.Background(), sess.SessionID, authAt, authAt, SessionProperties{})

	s.NoError(err, "a vanished session must not fail the refresh")
	s.mockDBClient.AssertExpectations(s.T())
}

// TestTouchAuthenticatedAt_IsMonotonic covers two re-authentications whose writes reach the
// database in the reverse order to their timestamps. The statement is monotonic in
// AUTHENTICATED_AT, so the older write matches no row and the newer authentication stands; both
// calls report success, since in each case the column ends up at least as fresh as the value
// written. Without the predicate the late-arriving older write would move the authentication
// backwards, under-reporting auth_time and failing a max_age the subject actually satisfies.
func (s *StoreTestSuite) TestTouchAuthenticatedAt_IsMonotonic() {
	sess := s.sampleSession()
	older := sess.LastActiveAt.Add(time.Minute)
	newer := older.Add(time.Minute)

	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	// The newer authentication lands first and updates the row.
	s.mockDBClient.On("ExecuteContext", context.Background(), queryTouchAuthenticatedAt,
		newer, newer, nil, newer, sess.SessionID, testDeploymentID).
		Return(int64(1), nil)
	// The older one arrives second; the predicate excludes the row, so nothing is overwritten.
	s.mockDBClient.On("ExecuteContext", context.Background(), queryTouchAuthenticatedAt,
		older, older, nil, older, sess.SessionID, testDeploymentID).
		Return(int64(0), nil)

	s.Require().NoError(s.store.TouchAuthenticatedAt(context.Background(), sess.SessionID, newer, newer,
		SessionProperties{}))
	s.NoError(s.store.TouchAuthenticatedAt(context.Background(), sess.SessionID, older, older, SessionProperties{}),
		"an out-of-order touch that changes nothing is still a success")

	s.mockDBClient.AssertExpectations(s.T())
}

// TestTouchAuthenticatedAt_QueryGuardsMonotonicity pins the predicate itself, so removing it from
// the statement fails here rather than silently reintroducing the backwards-write race.
func (s *StoreTestSuite) TestTouchAuthenticatedAt_QueryGuardsMonotonicity() {
	s.Contains(queryTouchAuthenticatedAt.Query, "AUTHENTICATED_AT <= $1",
		"the refresh must not move a session's authentication time backwards")
}

// TestTouchAuthenticatedAt_ExecuteError surfaces a genuine database failure to the caller, which
// degrades it to a log rather than failing the login.
func (s *StoreTestSuite) TestTouchAuthenticatedAt_ExecuteError() {
	sess := s.sampleSession()
	authAt := sess.LastActiveAt

	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("ExecuteContext", context.Background(), queryTouchAuthenticatedAt,
		authAt, authAt, nil, authAt, sess.SessionID, testDeploymentID).
		Return(int64(0), errors.New("db down"))

	err := s.store.TouchAuthenticatedAt(context.Background(), sess.SessionID, authAt, authAt, SessionProperties{})

	s.Error(err)
	s.mockDBClient.AssertExpectations(s.T())
}

// TestSlideIdleDeadline_Success pins the parameter order of the slide statement, since a reordering
// would write the wrong column or compare against the wrong cutoff rather than fail.
// slideAllAt returns a slide whose every time is at.
func slideAllAt(at time.Time) idleSlide {
	return idleSlide{now: at, idleExpiresAt: at, refreshedBefore: at, activeAfter: at, createdAfter: at}
}

func (s *StoreTestSuite) TestSlideIdleDeadline_Success() {
	now := time.Now().UTC()
	idleAt := now.Add(30 * time.Minute)
	cutoff := now.Add(-time.Minute)
	activeAfter := now.Add(-30 * time.Minute)
	createdAfter := now.Add(-8 * time.Hour)

	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("ExecuteContext", context.Background(), querySlideIdleDeadline,
		now, idleAt, "sess-1", string(StateActive), cutoff, activeAfter, createdAfter, testDeploymentID).
		Return(int64(1), nil)

	err := s.store.SlideIdleDeadline(context.Background(), "sess-1", idleSlide{
		now: now, idleExpiresAt: idleAt, refreshedBefore: cutoff, activeAfter: activeAfter, createdAfter: createdAfter,
	})

	s.NoError(err)
	s.mockDBClient.AssertExpectations(s.T())
}

// TestSlideIdleDeadline_NoRowsIsNotAnError covers a throttled, expired or vanished session, which
// the statement leaves untouched without that being a failure.
func (s *StoreTestSuite) TestSlideIdleDeadline_NoRowsIsNotAnError() {
	now := time.Now().UTC()

	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("ExecuteContext", context.Background(), querySlideIdleDeadline,
		now, now, "sess-1", string(StateActive), now, now, now, testDeploymentID).
		Return(int64(0), nil)

	s.NoError(s.store.SlideIdleDeadline(context.Background(), "sess-1", slideAllAt(now)))
}

func (s *StoreTestSuite) TestSlideIdleDeadline_ExecuteError() {
	now := time.Now().UTC()

	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("ExecuteContext", context.Background(), querySlideIdleDeadline,
		now, now, "sess-1", string(StateActive), now, now, now, testDeploymentID).
		Return(int64(0), errors.New("db down"))

	s.Error(s.store.SlideIdleDeadline(context.Background(), "sess-1", slideAllAt(now)))
}

// TestSlideIdleDeadline_QueryDoesNotReviveExpiredSessions pins the guards that keep a refresh from
// extending a session that has already expired or been terminated.
func (s *StoreTestSuite) TestSlideIdleDeadline_QueryDoesNotReviveExpiredSessions() {
	s.Contains(querySlideIdleDeadline.Query, "STATE = $4")
	s.Contains(querySlideIdleDeadline.Query, "IDLE_EXPIRES_AT > $1")
	s.Contains(querySlideIdleDeadline.Query, "ABSOLUTE_EXPIRES_AT > $1")
	s.Contains(querySlideIdleDeadline.Query, "LAST_ACTIVE_AT <= $5")
	s.Contains(querySlideIdleDeadline.Query, "LAST_ACTIVE_AT > $6")
	s.Contains(querySlideIdleDeadline.Query, "CREATED_AT > $7")
	s.NotContains(querySlideIdleDeadline.Query, "ABSOLUTE_EXPIRES_AT =",
		"the absolute deadline must never move")
}

func (s *StoreTestSuite) TestUpdate_VersionConflict() {
	sess := s.sampleSession()

	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("ExecuteContext", context.Background(), queryUpdateSession,
		sess.FlowVersion, sess.HandleID,
		sess.LastActiveAt, sampleProperties, nil, sess.AbsoluteExpiresAt,
		string(sess.State), sess.SessionID, testDeploymentID, sess.Version).
		Return(int64(0), nil)

	err := s.store.Update(context.Background(), &sess)

	s.ErrorIs(err, errVersionConflict)
	s.Equal(1, sess.Version) // version unchanged on conflict
}

func (s *StoreTestSuite) TestGetByHandle_ClientError() {
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(nil, errors.New("no client"))

	got, err := s.store.GetByHandle(context.Background(), "handle-abc")

	s.Error(err)
	s.Nil(got)
}

func (s *StoreTestSuite) TestGetByHandle_QueryError() {
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryGetSessionByHandle,
		"handle-abc", testDeploymentID).
		Return(nil, errors.New("query failed"))

	got, err := s.store.GetByHandle(context.Background(), "handle-abc")

	s.Error(err)
	s.Nil(got)
}

// TestBuildSessionFromRow_DriverVariants exercises the []byte / string-time / integer
// forms different drivers return for the same logical columns.
func (s *StoreTestSuite) TestBuildSessionFromRow_DriverVariants() {
	row := map[string]interface{}{
		"session_id":          []byte("sess-1"),
		"subject_id":          "user-1",
		"flow_id":             "flow-1",
		"flow_version":        int32(2),
		"flow_execution_id":   "exec-1",
		"handle_id":           "handle-abc",
		"handle_issued_at":    "2026-06-16 10:00:00",
		"handle_expires_at":   "2026-06-16T11:00:00Z",
		"authenticated_at":    "2026-06-16 10:00:00",
		"created_at":          "2026-06-16 10:00:00",
		"last_active_at":      "2026-06-16 10:00:00",
		"idle_expires_at":     "2026-06-16 10:30:00",
		"absolute_expires_at": "2026-06-16 18:00:00",
		"state":               "ACTIVE",
		"version":             3,
	}

	got, err := buildSessionFromRow(row)

	s.NoError(err)
	s.Require().NotNil(got)
	s.Equal("sess-1", got.SessionID)
	s.Equal(2, got.FlowVersion)
	s.Equal(3, got.Version)
	s.False(got.IdleExpiresAt.IsZero())
}

func (s *StoreTestSuite) TestBuildSessionFromRow_BadField() {
	row := map[string]interface{}{"session_id": 42}

	got, err := buildSessionFromRow(row)

	s.Error(err)
	s.Nil(got)
}

func (s *StoreTestSuite) TestBuildSessionFromRow_BadIntField() {
	row := map[string]interface{}{
		"session_id":   "sess-1",
		"subject_id":   "user-1",
		"flow_id":      "flow-1",
		"flow_version": "not-an-int",
	}

	got, err := buildSessionFromRow(row)

	s.Error(err)
	s.Nil(got)
}

func (s *StoreTestSuite) TestGetByHandle_MultipleRows() {
	row := map[string]interface{}{"session_id": "sess-1"}
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryGetSessionByHandle,
		"handle-abc", testDeploymentID).
		Return([]map[string]interface{}{row, row}, nil)

	got, err := s.store.GetByHandle(context.Background(), "handle-abc")

	s.Error(err)
	s.Nil(got)
	s.Contains(err.Error(), "unexpected number of results")
}

func (s *StoreTestSuite) TestGetByHandle_BuildError() {
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryGetSessionByHandle,
		"handle-abc", testDeploymentID).
		Return([]map[string]interface{}{{"session_id": 42}}, nil) // non-string id fails buildSessionFromRow

	got, err := s.store.GetByHandle(context.Background(), "handle-abc")

	s.Error(err)
	s.Nil(got)
}

func (s *StoreTestSuite) TestGetByExecutionID_QueryError() {
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryGetSessionByExecutionID,
		"exec-1", testDeploymentID).
		Return(nil, errors.New("query failed"))

	got, err := s.store.GetByExecutionID(context.Background(), "exec-1")

	s.Error(err)
	s.Nil(got)
}

func (s *StoreTestSuite) TestUpdate_DBError() {
	sess := s.sampleSession()
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("ExecuteContext", context.Background(), queryUpdateSession,
		sess.FlowVersion, sess.HandleID, sess.LastActiveAt, sampleProperties, nil, sess.AbsoluteExpiresAt,
		string(sess.State), sess.SessionID, testDeploymentID, sess.Version).
		Return(int64(0), errors.New("db down"))

	err := s.store.Update(context.Background(), &sess)

	s.Error(err)
	s.Contains(err.Error(), "failed to update session")
}

func (s *StoreTestSuite) TestBuildSessionFromRow_BadRequiredFields() {
	base := time.Date(2026, 6, 16, 10, 0, 0, 0, time.UTC)
	valid := func() map[string]interface{} {
		return map[string]interface{}{
			"session_id": "sess-1", "subject_id": "user-1", "flow_id": "flow-1",
			"flow_version": int64(1), "flow_execution_id": "exec-1", "handle_id": "handle-abc",
			"authenticated_at": base, "created_at": base, "last_active_at": base,
			"absolute_expires_at": base, "state": "ACTIVE", "version": int64(1),
		}
	}
	// Sanity: a complete row builds cleanly.
	_, err := buildSessionFromRow(valid())
	s.Require().NoError(err)

	// Each required string field errors when non-string.
	for _, f := range []string{"session_id", "subject_id", "flow_id"} {
		row := valid()
		row[f] = 42
		_, buildErr := buildSessionFromRow(row)
		s.Error(buildErr, "expected error for bad %s", f)
	}
	// Each required time field errors when non-time.
	for _, f := range []string{"authenticated_at", "created_at", "last_active_at"} {
		row := valid()
		row[f] = 42
		_, buildErr := buildSessionFromRow(row)
		s.Error(buildErr, "expected error for bad %s", f)
	}
	// Version errors when non-numeric.
	row := valid()
	row["version"] = "nope"
	_, err = buildSessionFromRow(row)
	s.Error(err)
}

func (s *StoreTestSuite) TestParseInt_Variants() {
	for _, v := range []interface{}{int(1), int32(1), int64(1), float64(1)} {
		got, err := parseInt(v, "n")
		s.NoError(err)
		s.Equal(1, got)
	}
	_, err := parseInt("nope", "n")
	s.Error(err)
}

func (s *StoreTestSuite) TestParseNullableTime_Variants() {
	s.True(parseNullableTime(nil).IsZero())
	s.True(parseNullableTime(42).IsZero()) // unparseable falls back to zero
	base := time.Date(2026, 6, 16, 10, 0, 0, 0, time.UTC)
	s.Equal(base, parseNullableTime(base))
}

func (s *StoreTestSuite) TestParseNullableString_Variants() {
	s.Equal("x", parseNullableString([]byte("x")))
	s.Empty(parseNullableString(nil))
}

func (s *StoreTestSuite) TestDeleteSession_ReportsWhetherARowWasRemoved() {
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("ExecuteContext", context.Background(), queryDeleteSession, "sess-1", testDeploymentID).
		Return(int64(1), nil).Once()
	s.mockDBClient.On("ExecuteContext", context.Background(), queryDeleteSession, "sess-2", testDeploymentID).
		Return(int64(0), nil).Once()

	removed, err := s.store.DeleteSession(context.Background(), "sess-1")
	s.NoError(err)
	s.True(removed)

	removed, err = s.store.DeleteSession(context.Background(), "sess-2")
	s.NoError(err)
	s.False(removed, "a row another termination already deleted is reported as not removed")
}

func (s *StoreTestSuite) TestDeleteSession_PropagatesTheError() {
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("ExecuteContext", context.Background(), queryDeleteSession, "sess-1", testDeploymentID).
		Return(int64(0), errors.New("db down")).Once()

	removed, err := s.store.DeleteSession(context.Background(), "sess-1")

	s.Error(err)
	s.False(removed)
}

// A direct session stores NULL for the flow execution and handle it doesn't have.
func (s *StoreTestSuite) TestCreate_DirectSession() {
	sess := s.sampleSession()
	sess.Type = TypeDirect
	sess.FlowExecutionID = ""
	sess.HandleID = ""
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("ExecuteContext", context.Background(), queryCreateSession,
		sess.SessionID, string(TypeDirect), sess.SubjectID, sess.FlowID, sess.FlowVersion,
		nil, nil, nil,
		sess.AuthenticatedAt, sess.CreatedAt, sess.LastActiveAt,
		nil, sess.AbsoluteExpiresAt, sampleProperties,
		string(sess.State), sess.Version, testDeploymentID).
		Return(int64(1), nil)

	inserted, err := s.store.Create(context.Background(), sess)

	s.NoError(err)
	s.True(inserted)
}

// A direct session row has no flow execution or handle, and still builds.
func (s *StoreTestSuite) TestBuildSessionFromRow_DirectSession() {
	base := time.Date(2026, 6, 16, 10, 0, 0, 0, time.UTC)

	got, err := buildSessionFromRow(map[string]interface{}{
		"session_id": "sess-1", "type": "DIRECT", "subject_id": "user-1", "flow_id": "flow-1",
		"flow_version": int64(2), "flow_execution_id": nil, "handle_id": nil,
		"authenticated_at": base, "created_at": base, "last_active_at": base,
		"idle_expires_at": base, "absolute_expires_at": base, "state": "ACTIVE", "version": int64(1),
	})

	s.Require().NoError(err)
	s.Equal(TypeDirect, got.Type)
	s.Empty(got.FlowExecutionID)
	s.Empty(got.HandleID)
	s.Equal(2, got.FlowVersion)
}

func liveSessionRow(sessionID string, base time.Time) map[string]interface{} {
	return map[string]interface{}{
		"session_id": sessionID, "type": "SSO", "subject_id": "user-1", "flow_id": "flow-1",
		"flow_version": int64(2), "flow_execution_id": "exec-" + sessionID, "handle_id": "handle-" + sessionID,
		"authenticated_at": base, "created_at": base, "last_active_at": base,
		"idle_expires_at": base.Add(30 * time.Minute), "absolute_expires_at": base.Add(8 * time.Hour),
		"properties": `{"userAgent":"Mozilla/5.0","lastActiveIp":"203.0.113.10"}`,
		"state":      "ACTIVE", "version": int64(1),
	}
}

func (s *StoreTestSuite) TestListLiveBySubject() {
	base := time.Date(2026, 6, 16, 10, 0, 0, 0, time.UTC)
	now := base.Add(time.Minute)
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryListLiveSessionsBySubject,
		"user-1", now, 30, 10, testDeploymentID).
		Return([]map[string]interface{}{liveSessionRow("sess-2", base), liveSessionRow("sess-1", base)}, nil)

	got, err := s.store.ListLiveBySubject(context.Background(), "user-1", noOU, now, 30, 10)

	s.NoError(err)
	s.Require().Len(got, 2)
	s.Equal("sess-2", got[0].SessionID, "the query's order is kept")
	s.Equal("sess-1", got[1].SessionID)
	s.Equal(TypeSSO, got[0].Type)
	s.mockDBClient.AssertExpectations(s.T())
}

func (s *StoreTestSuite) TestListAllLiveBySubject() {
	base := time.Date(2026, 6, 16, 10, 0, 0, 0, time.UTC)
	now := base.Add(time.Minute)
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryListAllLiveSessionsBySubject,
		"user-1", now, testDeploymentID).
		Return([]map[string]interface{}{liveSessionRow("sess-1", base)}, nil)

	got, err := s.store.ListAllLiveBySubject(context.Background(), "user-1", now)

	s.NoError(err)
	s.Require().Len(got, 1)
	s.Equal("sess-1", got[0].SessionID)
	s.mockDBClient.AssertExpectations(s.T())
	s.NotContains(queryListAllLiveSessionsBySubject.Query, "TYPE =",
		"a user's direct sessions are revoked with their SSO sessions")
	s.NotContains(queryListAllLiveSessionsBySubject.Query, "LAST_ACTIVE_AT >",
		"revoking reaches every session the listing shows, which the timeouts in effect don't narrow")
}

func (s *StoreTestSuite) TestListAllLiveBySubject_QueryError() {
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	now := time.Date(2026, 6, 16, 10, 0, 0, 0, time.UTC)
	s.mockDBClient.On("QueryContext", context.Background(), queryListAllLiveSessionsBySubject,
		"user-1", now, testDeploymentID).
		Return(nil, errors.New("db down"))

	_, err := s.store.ListAllLiveBySubject(context.Background(), "user-1", now)

	s.ErrorContains(err, "failed to list live sessions by subject")
}

func (s *StoreTestSuite) TestListLiveByApp() {
	base := time.Date(2026, 6, 16, 10, 0, 0, 0, time.UTC)
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryListLiveSessionsByApp,
		"app-1", base, 5, 0, testDeploymentID).Return([]map[string]interface{}{}, nil)

	got, err := s.store.ListLiveByApp(context.Background(), "app-1", noOU, base, 5, 0)

	s.NoError(err)
	s.NotNil(got, "an empty page is an empty slice, not nil")
	s.Empty(got)
}

func (s *StoreTestSuite) TestListLive_UnderAnOU() {
	now := time.Date(2026, 6, 16, 10, 0, 0, 0, time.UTC)
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryListLiveSessionsBySubjectInOU,
		"user-1", "ou-1", now, 30, 0, testDeploymentID).
		Return([]map[string]interface{}{liveSessionRow("sess-1", now)}, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryListLiveSessionsByAppInOU,
		"app-1", "ou-1", now, 30, 0, testDeploymentID).Return([]map[string]interface{}{}, nil)

	bySubject, err := s.store.ListLiveBySubject(context.Background(), "user-1", new("ou-1"), now, 30, 0)
	s.NoError(err)
	s.Len(bySubject, 1)
	byApp, err := s.store.ListLiveByApp(context.Background(), "app-1", new("ou-1"), now, 30, 0)
	s.NoError(err)
	s.Empty(byApp)
	s.mockDBClient.AssertExpectations(s.T())
}

func (s *StoreTestSuite) TestCountLive_UnderAnOU() {
	now := time.Date(2026, 6, 16, 10, 0, 0, 0, time.UTC)
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryCountLiveSessionsBySubjectInOU,
		"user-1", "ou-1", now, testDeploymentID).Return([]map[string]interface{}{{"total": int64(2)}}, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryCountLiveSessionsByAppInOU,
		"app-1", "ou-1", now, testDeploymentID).Return([]map[string]interface{}{{"total": int64(1)}}, nil)

	bySubject, err := s.store.CountLiveBySubject(context.Background(), "user-1", new("ou-1"), now)
	s.NoError(err)
	s.Equal(2, bySubject)
	byApp, err := s.store.CountLiveByApp(context.Background(), "app-1", new("ou-1"), now)
	s.NoError(err)
	s.Equal(1, byApp)
}

func (s *StoreTestSuite) TestListLive_QueryError() {
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryListLiveSessionsBySubject,
		"user-1", time.Time{}, 30, 0, testDeploymentID).Return(nil, errors.New("db down"))

	got, err := s.store.ListLiveBySubject(context.Background(), "user-1", noOU, time.Time{}, 30, 0)

	s.ErrorContains(err, "failed to list live sessions")
	s.Nil(got)
}

func (s *StoreTestSuite) TestListLive_BuildError() {
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryListLiveSessionsByApp,
		"app-1", time.Time{}, 30, 0, testDeploymentID).
		Return([]map[string]interface{}{{"session_id": 42}}, nil)

	got, err := s.store.ListLiveByApp(context.Background(), "app-1", noOU, time.Time{}, 30, 0)

	s.Error(err)
	s.Nil(got)
}

func (s *StoreTestSuite) TestCountLiveBySubject() {
	now := time.Date(2026, 6, 16, 10, 0, 0, 0, time.UTC)
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryCountLiveSessionsBySubject,
		"user-1", now, testDeploymentID).Return([]map[string]interface{}{{"total": int64(3)}}, nil)

	got, err := s.store.CountLiveBySubject(context.Background(), "user-1", noOU, now)

	s.NoError(err)
	s.Equal(3, got)
}

func (s *StoreTestSuite) TestCountLiveByApp() {
	now := time.Date(2026, 6, 16, 10, 0, 0, 0, time.UTC)
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryCountLiveSessionsByApp,
		"app-1", now, testDeploymentID).Return([]map[string]interface{}{{"total": int64(0)}}, nil)

	got, err := s.store.CountLiveByApp(context.Background(), "app-1", noOU, now)

	s.NoError(err)
	s.Equal(0, got)
}

func (s *StoreTestSuite) TestCountLive_Errors() {
	cases := []struct {
		name    string
		rows    []map[string]interface{}
		err     error
		wantErr string
	}{
		{"query error", nil, errors.New("db down"), "failed to count live sessions"},
		{"no rows", []map[string]interface{}{}, nil, "unexpected number of results"},
		{"bad total", []map[string]interface{}{{"total": "three"}}, nil, "failed to parse total"},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
			s.mockDBClient.On("QueryContext", context.Background(), queryCountLiveSessionsBySubject,
				"user-1", time.Time{}, testDeploymentID).Return(tc.rows, tc.err)

			got, err := s.store.CountLiveBySubject(context.Background(), "user-1", noOU, time.Time{})

			s.ErrorContains(err, tc.wantErr)
			s.Zero(got)
		})
	}
}

func (s *StoreTestSuite) TestGetSubjectParticipantByTokenFamily() {
	joined := time.Date(2026, 6, 16, 10, 0, 0, 0, time.UTC)
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryGetSubjectParticipantByTokenFamily,
		"tfid-1", "user-1", testDeploymentID).Return([]map[string]interface{}{{
		"session_id": "sess-1", "app_id": "app-1", "ou_id": "ou-1",
		"first_joined_at": joined, "last_active_at": joined, "tfid": "tfid-1",
	}}, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryGetSubjectParticipantByTokenFamily,
		"tfid-none", "user-1", testDeploymentID).Return([]map[string]interface{}{}, nil)

	got, err := s.store.GetSubjectParticipantByTokenFamily(context.Background(), "user-1", "tfid-1")
	s.NoError(err)
	s.Require().NotNil(got)
	s.Equal("sess-1", got.SessionID)
	s.Equal("ou-1", got.OUID)

	none, err := s.store.GetSubjectParticipantByTokenFamily(context.Background(), "user-1", "tfid-none")
	s.NoError(err)
	s.Nil(none, "a token family no participant holds is not found")
}

func (s *StoreTestSuite) TestGetSubjectParticipantByTokenFamily_Errors() {
	s.Run("query error", func() {
		s.SetupTest()
		s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
		s.mockDBClient.On("QueryContext", context.Background(), queryGetSubjectParticipantByTokenFamily,
			"tfid-1", "user-1", testDeploymentID).Return(nil, errors.New("db down"))

		got, err := s.store.GetSubjectParticipantByTokenFamily(context.Background(), "user-1", "tfid-1")
		s.ErrorContains(err, "failed to get participant by token family")
		s.Nil(got)
	})
	s.Run("build error", func() {
		s.SetupTest()
		s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
		s.mockDBClient.On("QueryContext", context.Background(), queryGetSubjectParticipantByTokenFamily,
			"tfid-1", "user-1", testDeploymentID).Return([]map[string]interface{}{{"session_id": 42}}, nil)

		got, err := s.store.GetSubjectParticipantByTokenFamily(context.Background(), "user-1", "tfid-1")
		s.Error(err)
		s.Nil(got)
	})
}
