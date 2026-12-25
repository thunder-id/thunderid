// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/thunder-id/thunderid/internal/system/database/model"
)

// ParticipantSchemaTestSuite runs the participant queries against the runtime persistent SQLite schema, so
// the table's key is under test and not only the arguments the store passes.
type ParticipantSchemaTestSuite struct {
	suite.Suite
	db *sql.DB
}

func TestParticipantSchemaSuite(t *testing.T) {
	suite.Run(t, new(ParticipantSchemaTestSuite))
}

func (s *ParticipantSchemaTestSuite) SetupTest() {
	schema, err := os.ReadFile(filepath.Join("..", "..", "..", "dbscripts", "runtime_persistent", "sqlite.sql"))
	s.Require().NoError(err)
	db, err := sql.Open("sqlite", ":memory:")
	s.Require().NoError(err)
	// Every connection to :memory: is a database of its own.
	db.SetMaxOpenConns(1)
	s.T().Cleanup(func() { s.NoError(db.Close()) })
	_, err = db.Exec(string(schema))
	s.Require().NoError(err)
	s.db = db
}

// record runs the participant upsert for app-1 in sess-1 and returns the token family it reports.
func (s *ParticipantSchemaTestSuite) record(ouID, tokenFamilyID string, at time.Time) string {
	var held sql.NullString
	s.Require().NoError(s.db.QueryRow(queryUpsertParticipant.Query,
		"sess-1", testDeploymentID, "app-1", ouID, at, at, tokenFamilyID).Scan(&held))
	return held.String
}

// replace runs the guarded token family replacement for app-1 in sess-1 and returns the family it reports.
func (s *ParticipantSchemaTestSuite) replace(ouID, currentTokenFamilyID, tokenFamilyID string) string {
	var held sql.NullString
	s.Require().NoError(s.db.QueryRow(queryReplaceParticipantTokenFamily.Query,
		currentTokenFamilyID, tokenFamilyID, "sess-1", "app-1", ouID, testDeploymentID).Scan(&held))
	return held.String
}

// list runs a participant listing and maps its rows as the store does.
func (s *ParticipantSchemaTestSuite) list(query model.DBQuery, args ...interface{}) []Participant {
	rows, err := s.db.Query(query.Query, args...)
	s.Require().NoError(err)
	defer func() { s.NoError(rows.Close()) }()
	columns, err := rows.Columns()
	s.Require().NoError(err)

	var result []Participant
	for rows.Next() {
		values := make([]interface{}, len(columns))
		pointers := make([]interface{}, len(columns))
		for i := range values {
			pointers[i] = &values[i]
		}
		s.Require().NoError(rows.Scan(pointers...))
		row := map[string]interface{}{}
		for i, column := range columns {
			row[strings.ToLower(column)] = values[i]
		}
		p, err := buildParticipantFromRow(row)
		s.Require().NoError(err)
		result = append(result, p)
	}
	s.Require().NoError(rows.Err())
	return result
}

func (s *ParticipantSchemaTestSuite) TestAnApplicationUnderTwoOUsIsTwoParticipants() {
	joined := time.Unix(1700000000, 0).UTC()
	s.record("ou-x", "tfid-x", joined)
	s.record("ou-y", "tfid-y", joined.Add(time.Minute))

	got := s.list(queryListParticipantsBySessionID, "sess-1", testDeploymentID)

	s.Require().Len(got, 2)
	s.Equal("app-1", got[0].AppID)
	s.Equal("ou-x", got[0].OUID)
	s.Equal("tfid-x", got[0].TokenFamilyID)
	s.Equal("app-1", got[1].AppID)
	s.Equal("ou-y", got[1].OUID)
	s.Equal("tfid-y", got[1].TokenFamilyID)
}

func (s *ParticipantSchemaTestSuite) TestRejoiningUnderTheSameOUKeepsItsTokenFamily() {
	joined := time.Unix(1700000000, 0).UTC()
	rejoined := joined.Add(time.Hour)
	s.Equal("tfid-1", s.record("ou-x", "tfid-1", joined))

	held := s.record("ou-x", "tfid-2", rejoined)

	s.Equal("tfid-1", held, "the rejoin reports the family the participant already holds")
	got := s.list(queryListParticipantsBySessionID, "sess-1", testDeploymentID)
	s.Require().Len(got, 1)
	s.Equal("tfid-1", got[0].TokenFamilyID, "a later grant must not replace the earlier grant's family")
	s.True(got[0].FirstJoinedAt.Equal(joined), "the first join time is kept")
	s.True(got[0].LastActiveAt.Equal(rejoined))
}

func (s *ParticipantSchemaTestSuite) TestAnEmptyTokenFamilyIsFilledByTheNextJoin() {
	joined := time.Unix(1700000000, 0).UTC()
	s.record("ou-x", "", joined)

	held := s.record("ou-x", "tfid-2", joined.Add(time.Minute))

	s.Equal("tfid-2", held)
	got := s.list(queryListParticipantsBySessionID, "sess-1", testDeploymentID)
	s.Require().Len(got, 1)
	s.Equal("tfid-2", got[0].TokenFamilyID)
}

func (s *ParticipantSchemaTestSuite) TestReplaceTokenFamilyMovesOnlyFromTheExpectedFamily() {
	joined := time.Unix(1700000000, 0).UTC()
	s.record("ou-x", "tfid-1", joined)

	s.Equal("tfid-2", s.replace("ou-x", "tfid-1", "tfid-2"))
	// A concurrent join that also found tfid-1 revoked converges on the first replacement.
	s.Equal("tfid-2", s.replace("ou-x", "tfid-1", "tfid-3"))

	got := s.list(queryListParticipantsBySessionID, "sess-1", testDeploymentID)
	s.Require().Len(got, 1)
	s.Equal("tfid-2", got[0].TokenFamilyID)
	s.True(got[0].FirstJoinedAt.Equal(joined), "the first join time is kept")
}

func (s *ParticipantSchemaTestSuite) TestASignInWithNoOUIsItsOwnParticipant() {
	joined := time.Unix(1700000000, 0).UTC()
	s.record("", "tfid-none", joined)
	s.record("ou-x", "tfid-x", joined.Add(time.Minute))

	got := s.list(queryListParticipantsByAppID, "app-1", testDeploymentID)

	s.Require().Len(got, 2)
	s.Empty(got[0].OUID)
	s.Equal("tfid-none", got[0].TokenFamilyID)
	s.Equal("ou-x", got[1].OUID)
}

func (s *ParticipantSchemaTestSuite) TestDeleteBySessionIDReturnsTheRowsItRemoves() {
	joined := time.Unix(1700000000, 0).UTC()
	s.record("ou-x", "tfid-x", joined)
	s.record("ou-y", "tfid-y", joined.Add(time.Minute))
	_, err := s.db.Exec(queryUpsertParticipant.Query, "sess-2", testDeploymentID, "app-1", "ou-x", joined, joined,
		"tfid-other-session")
	s.Require().NoError(err)
	_, err = s.db.Exec(queryUpsertParticipant.Query, "sess-1", "other-deployment", "app-1", "ou-x", joined, joined,
		"tfid-other-deployment")
	s.Require().NoError(err)

	removed := s.list(queryDeleteParticipantsBySessionID, "sess-1", testDeploymentID)

	s.Require().Len(removed, 2)
	s.ElementsMatch([]Participant{
		{SessionID: "sess-1", AppID: "app-1", OUID: "ou-x", TokenFamilyID: "tfid-x", FirstJoinedAt: joined,
			LastActiveAt: joined},
		{SessionID: "sess-1", AppID: "app-1", OUID: "ou-y", TokenFamilyID: "tfid-y",
			FirstJoinedAt: joined.Add(time.Minute), LastActiveAt: joined.Add(time.Minute)},
	}, removed)
	s.Empty(s.list(queryListParticipantsBySessionID, "sess-1", testDeploymentID))
	s.Len(s.list(queryListParticipantsBySessionID, "sess-2", testDeploymentID), 1)
	s.Len(s.list(queryListParticipantsBySessionID, "sess-1", "other-deployment"), 1)
	s.Empty(s.list(queryDeleteParticipantsBySessionID, "sess-1", testDeploymentID), "a repeated delete removes nothing")
}

func (s *ParticipantSchemaTestSuite) TestDeleteParticipantRemovesOneOU() {
	joined := time.Unix(1700000000, 0).UTC()
	s.record("ou-x", "tfid-x", joined)
	s.record("ou-y", "tfid-y", joined.Add(time.Minute))

	removed := s.list(queryDeleteParticipant, "sess-1", "app-1", "ou-x", testDeploymentID)

	s.Require().Len(removed, 1)
	s.Equal("tfid-x", removed[0].TokenFamilyID)
	got := s.list(queryListParticipantsBySessionID, "sess-1", testDeploymentID)
	s.Require().Len(got, 1)
	s.Equal("ou-y", got[0].OUID)
	s.Empty(s.list(queryDeleteParticipant, "sess-1", "app-1", "ou-x", testDeploymentID),
		"a participant already removed is not returned again")
}

// An application's removal locks the session with a write and reads it in the same statement, while it exists, so a
// sign-in's lock on the session waits for the removal, and one that doesn't wait is refused.
func (s *ParticipantSchemaTestSuite) TestLockSessionForDeleteReturnsTheSessionWhileItExists() {
	db, noWait := s.openSharedDB()
	tx, err := db.Begin()
	s.Require().NoError(err)
	defer func() { s.NoError(tx.Rollback()) }()

	for _, tc := range []struct {
		sessionID string
		want      bool
	}{{"sess-1", true}, {"sess-gone", false}} {
		rows, err := tx.Query(queryLockSessionForDelete.SQLiteQuery, tc.sessionID, testDeploymentID)
		s.Require().NoError(err)
		s.Equal(tc.want, rows.Next(), tc.sessionID)
		s.NoError(rows.Err(), "a missing session is no row, not a failed read")
		s.NoError(rows.Close())
	}

	signIn, err := noWait.Begin()
	s.Require().NoError(err)
	defer s.rollbackOnExit(signIn)
	_, err = s.takeSignInLock(signIn)
	s.True(s.busy(err), "a sign-in's lock is refused while the removal holds the session, got %v", err)
}

func (s *ParticipantSchemaTestSuite) TestDeleteParticipantByTokenFamilyKeepsAParticipantThatTookANewFamily() {
	joined := time.Unix(1700000000, 0).UTC()
	s.record("ou-x", "tfid-revoked", joined)
	s.Require().Equal("tfid-x", s.replace("ou-x", "tfid-revoked", "tfid-x"))
	s.record("ou-y", "tfid-y", joined)

	s.Empty(s.list(queryDeleteParticipantByTokenFamily, "sess-1", "tfid-revoked", testDeploymentID))
	removed := s.list(queryDeleteParticipantByTokenFamily, "sess-1", "tfid-x", testDeploymentID)

	s.Require().Len(removed, 1)
	s.Equal("ou-x", removed[0].OUID)
	got := s.list(queryListParticipantsBySessionID, "sess-1", testDeploymentID)
	s.Require().Len(got, 1)
	s.Equal("tfid-y", got[0].TokenFamilyID)
}

// openSharedDB opens the runtime persistent schema in a file with the options the server uses, WAL and a busy
// timeout, and records sess-1. It opens the file a second time with no busy timeout, where a statement that needs a
// lock another transaction holds is refused at once with SQLITE_BUSY instead of waiting for it.
func (s *ParticipantSchemaTestSuite) openSharedDB() (db, noWait *sql.DB) {
	schema, err := os.ReadFile(filepath.Join("..", "..", "..", "dbscripts", "runtime_persistent", "sqlite.sql"))
	s.Require().NoError(err)
	path := filepath.Join(s.T().TempDir(), "runtime_persistent.db")
	open := func(busyTimeout int) *sql.DB {
		conn, openErr := sql.Open("sqlite", fmt.Sprintf(
			"%s?_pragma=busy_timeout(%d)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)", path, busyTimeout))
		s.Require().NoError(openErr)
		s.T().Cleanup(func() { s.NoError(conn.Close()) })
		return conn
	}
	db = open(5000)
	_, err = db.Exec(string(schema))
	s.Require().NoError(err)
	now := time.Unix(1700000000, 0).UTC()
	_, err = db.Exec(queryCreateSession.Query, "sess-1", string(TypeSSO), "user-1", "flow-1", 1, "exec-1", nil,
		"handle-1", now, now, now, now.Add(time.Hour), now.Add(time.Hour), nil, string(StateActive), 1,
		testDeploymentID)
	s.Require().NoError(err)
	return db, open(0)
}

func (s *ParticipantSchemaTestSuite) TestOfflineSessionRequiresAnOriginAndPersistsIt() {
	now := time.Unix(1700000000, 0).UTC()
	args := []interface{}{
		"offline-1", string(TypeOffline), "user-1", "flow-1", 1, nil, "origin-1", nil,
		now, now, now, now.Add(24 * time.Hour), now.Add(90 * 24 * time.Hour), nil,
		string(StateActive), 1, testDeploymentID,
	}
	_, err := s.db.Exec(queryCreateSession.Query, args...)
	s.Require().NoError(err)

	var origin string
	s.Require().NoError(s.db.QueryRow(
		`SELECT ORIGIN_SESSION_ID FROM "SESSION" WHERE SESSION_ID = ? AND DEPLOYMENT_ID = ?`,
		"offline-1", testDeploymentID).Scan(&origin))
	s.Equal("origin-1", origin)

	badArgs := []interface{}{
		"offline-no-origin", string(TypeOffline), "user-1", "flow-1", 1, nil, nil, nil,
		now, now, now, now.Add(24 * time.Hour), now.Add(90 * 24 * time.Hour), nil,
		string(StateActive), 1, testDeploymentID,
	}
	_, err = s.db.Exec(queryCreateSession.Query, badArgs...)
	s.Error(err, "an offline session without an origin must be rejected")
}

// busy reports whether err is SQLite refusing a statement because another transaction holds the lock it needs.
func (s *ParticipantSchemaTestSuite) busy(err error) bool {
	var sqliteErr *sqlite.Error
	return errors.As(err, &sqliteErr) && sqliteErr.Code()&0xff == sqlite3.SQLITE_BUSY
}

// rollbackOnExit rolls tx back when a test ends before it does, and does nothing after a commit or a rollback.
func (s *ParticipantSchemaTestSuite) rollbackOnExit(tx *sql.Tx) {
	if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		s.NoError(err)
	}
}

// takeSignInLock takes a sign-in's lock on sess-1 in the transaction and reports whether the session exists. It returns
// its error, so a refused lock isn't taken for a missing session.
func (s *ParticipantSchemaTestSuite) takeSignInLock(tx *sql.Tx) (bool, error) {
	rows, err := tx.Query(queryLockSession.SQLiteQuery, "sess-1", testDeploymentID)
	if err != nil {
		return false, err
	}
	exists := rows.Next()
	return exists, errors.Join(rows.Err(), rows.Close())
}

// recordLate records app-1 as a participant of sess-1 in the transaction.
func (s *ParticipantSchemaTestSuite) recordLate(tx *sql.Tx) error {
	joined := time.Unix(1700000000, 0).UTC()
	_, err := tx.Exec(queryUpsertParticipant.Query, "sess-1", testDeploymentID, "app-1", "", joined, joined,
		"tfid-late")
	return err
}

// lockAndRecord locks sess-1 in the transaction and, while the session exists, records app-1 as its participant,
// and reports whether it found the session.
func (s *ParticipantSchemaTestSuite) lockAndRecord(tx *sql.Tx) (bool, error) {
	exists, err := s.takeSignInLock(tx)
	if err != nil || !exists {
		return false, err
	}
	return true, s.recordLate(tx)
}

// terminate deletes sess-1 and its participants in one transaction, as a termination does, and returns the token
// families of the participants the delete removed. It rolls back on any failure, and returns the error, so a refused
// lock can be told apart.
func (s *ParticipantSchemaTestSuite) terminate(db *sql.DB) ([]string, error) {
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(queryDeleteSession.Query, "sess-1", testDeploymentID); err != nil {
		return nil, errors.Join(err, tx.Rollback())
	}
	rows, err := tx.Query(queryDeleteParticipantsBySessionID.Query, "sess-1", testDeploymentID)
	if err != nil {
		return nil, errors.Join(err, tx.Rollback())
	}
	var families []string
	for rows.Next() {
		var sessionID, appID, ouID, tfid string
		var firstJoinedAt, lastActiveAt interface{}
		if err := rows.Scan(&sessionID, &appID, &ouID, &firstJoinedAt, &lastActiveAt, &tfid); err != nil {
			return nil, errors.Join(err, rows.Close(), tx.Rollback())
		}
		families = append(families, tfid)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, errors.Join(err, tx.Rollback())
	}
	return families, tx.Commit()
}

// A termination can't delete the session while a participant write holds its lock, even before the write records
// anything: the server's connections wait for the write, and one that doesn't wait is refused. Once the write commits,
// the termination deletes that participant with the session, so it revokes its family.
func (s *ParticipantSchemaTestSuite) TestATerminationWaitsForALockedParticipantWrite() {
	db, noWait := s.openSharedDB()
	write, err := db.Begin()
	s.Require().NoError(err)
	defer s.rollbackOnExit(write)
	exists, err := s.takeSignInLock(write)
	s.Require().NoError(err)
	s.Require().True(exists)

	_, err = s.terminate(noWait)
	s.Require().True(s.busy(err), "the termination is refused while the write holds the lock, got %v", err)

	s.Require().NoError(s.recordLate(write))
	s.Require().NoError(write.Commit())
	families, err := s.terminate(noWait)
	s.Require().NoError(err)
	s.Equal([]string{"tfid-late"}, families, "the termination removes the participant written before it")
}

// A participant write can't take the session's lock while a termination's delete holds it. Once the delete commits,
// the write finds the session gone and records nothing, so no participant is left that the termination never
// revoked.
func (s *ParticipantSchemaTestSuite) TestALockedParticipantWriteAfterATerminationRecordsNothing() {
	db, noWait := s.openSharedDB()
	terminating, err := db.Begin()
	s.Require().NoError(err)
	defer s.rollbackOnExit(terminating)
	_, err = terminating.Exec(queryDeleteSession.Query, "sess-1", testDeploymentID)
	s.Require().NoError(err)

	refused, err := noWait.Begin()
	s.Require().NoError(err)
	defer s.rollbackOnExit(refused)
	_, err = s.takeSignInLock(refused)
	s.Require().True(s.busy(err), "the sign-in's lock is refused while the termination holds it, got %v", err)
	s.Require().NoError(refused.Rollback())

	s.Require().NoError(terminating.Commit())
	write, err := noWait.Begin()
	s.Require().NoError(err)
	defer s.rollbackOnExit(write)
	exists, err := s.lockAndRecord(write)
	s.Require().NoError(err)
	s.False(exists, "the write finds the session gone")
	s.Require().NoError(write.Commit())
	var count int
	s.Require().NoError(db.QueryRow(`SELECT COUNT(*) FROM "SESSION_PARTICIPANT"`).Scan(&count))
	s.Zero(count, "no participant is recorded for the ended session")
}
