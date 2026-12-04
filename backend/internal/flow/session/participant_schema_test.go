// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	_ "modernc.org/sqlite"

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

// An application's removal locks the session with a write and reads it in the same statement, while it exists.
func (s *ParticipantSchemaTestSuite) TestLockSessionForDeleteReturnsTheSessionWhileItExists() {
	db := s.openSharedDB()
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
		s.NoError(rows.Close())
	}
}

func (s *ParticipantSchemaTestSuite) TestDeleteParticipantByTokenFamilyKeepsAParticipantThatTookANewFamily() {
	joined := time.Unix(1700000000, 0).UTC()
	s.record("ou-x", "tfid-x", joined)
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
// timeout, so two connections can run transactions on it at once, and records sess-1.
func (s *ParticipantSchemaTestSuite) openSharedDB() *sql.DB {
	schema, err := os.ReadFile(filepath.Join("..", "..", "..", "dbscripts", "runtime_persistent", "sqlite.sql"))
	s.Require().NoError(err)
	db, err := sql.Open("sqlite", filepath.Join(s.T().TempDir(), "runtime_persistent.db")+
		"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)")
	s.Require().NoError(err)
	s.T().Cleanup(func() { s.NoError(db.Close()) })
	_, err = db.Exec(string(schema))
	s.Require().NoError(err)
	now := time.Unix(1700000000, 0).UTC()
	_, err = db.Exec(queryCreateSession.Query, "sess-1", string(TypeSSO), "user-1", "flow-1", 1, "exec-1",
		"handle-1", now, now, now, now.Add(time.Hour), now.Add(time.Hour), nil, string(StateActive), 1,
		testDeploymentID)
	s.Require().NoError(err)
	return db
}

// lockAndRecord locks sess-1 in the transaction and, while the session exists, records app-1 as its participant,
// and reports whether it found the session. It returns its error rather than failing the test, since it also runs
// off the test's goroutine.
func lockAndRecord(tx *sql.Tx) (bool, error) {
	rows, err := tx.Query(queryLockSession.SQLiteQuery, "sess-1", testDeploymentID)
	if err != nil {
		return false, err
	}
	exists := rows.Next()
	if err := rows.Close(); err != nil || !exists {
		return false, err
	}
	joined := time.Unix(1700000000, 0).UTC()
	_, err = tx.Exec(queryUpsertParticipant.Query, "sess-1", testDeploymentID, "app-1", "", joined, joined,
		"tfid-late")
	return err == nil, err
}

// terminate deletes sess-1 and its participants in one transaction, as a termination does, and returns the token
// families of the participants the delete removed. It returns its error rather than failing the test, since it runs
// off the test's goroutine.
func terminate(db *sql.DB) ([]string, error) {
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
	if err := rows.Close(); err != nil {
		return nil, errors.Join(err, tx.Rollback())
	}
	return families, tx.Commit()
}

// A participant written under the session's lock before a termination deletes the session is deleted with it, so
// the termination revokes its family. The termination waits for the write to commit.
func (s *ParticipantSchemaTestSuite) TestATerminationWaitsForALockedParticipantWrite() {
	db := s.openSharedDB()
	write, err := db.Begin()
	s.Require().NoError(err)
	exists, err := lockAndRecord(write)
	s.Require().NoError(err)
	s.Require().True(exists)

	type result struct {
		families []string
		err      error
	}
	removed := make(chan result, 1)
	go func() {
		families, terminateErr := terminate(db)
		removed <- result{families: families, err: terminateErr}
	}()
	select {
	case <-removed:
		s.FailNow("the termination ran while the participant write held the lock")
	case <-time.After(200 * time.Millisecond):
	}
	s.Require().NoError(write.Commit())

	select {
	case got := <-removed:
		s.Require().NoError(got.err)
		s.Equal([]string{"tfid-late"}, got.families, "the termination removes the participant written before it")
	case <-time.After(5 * time.Second):
		s.FailNow("the termination did not finish")
	}
}

// A participant write that waits on a termination's delete finds the session gone and records nothing, so no
// participant is left that the termination never revoked.
func (s *ParticipantSchemaTestSuite) TestALockedParticipantWriteAfterATerminationRecordsNothing() {
	db := s.openSharedDB()
	terminating, err := db.Begin()
	s.Require().NoError(err)
	_, err = terminating.Exec(queryDeleteSession.Query, "sess-1", testDeploymentID)
	s.Require().NoError(err)

	type result struct {
		exists bool
		err    error
	}
	found := make(chan result, 1)
	go func() {
		write, beginErr := db.Begin()
		if beginErr != nil {
			found <- result{err: beginErr}
			return
		}
		exists, recordErr := lockAndRecord(write)
		found <- result{exists: exists, err: errors.Join(recordErr, write.Commit())}
	}()
	select {
	case <-found:
		s.FailNow("the participant write ran while the termination held the lock")
	case <-time.After(200 * time.Millisecond):
	}
	s.Require().NoError(terminating.Commit())

	select {
	case got := <-found:
		s.Require().NoError(got.err)
		s.False(got.exists, "the write finds the session gone")
	case <-time.After(5 * time.Second):
		s.FailNow("the participant write did not finish")
	}
	var count int
	s.Require().NoError(db.QueryRow(`SELECT COUNT(*) FROM "SESSION_PARTICIPANT"`).Scan(&count))
	s.Zero(count, "no participant is recorded for the ended session")
}
