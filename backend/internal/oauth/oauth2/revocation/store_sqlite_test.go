// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package revocation

import (
	"database/sql"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

// openSQLiteRuntimePersistentDB opens an in-memory SQLite database with the runtime persistent schema.
func openSQLiteRuntimePersistentDB(t *testing.T) *sql.DB {
	t.Helper()
	schema, err := os.ReadFile("../../../../dbscripts/runtime_persistent/sqlite.sql")
	require.NoError(t, err)
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	// One connection, so every statement sees the same in-memory database.
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	_, err = db.Exec(string(schema))
	require.NoError(t, err)
	return db
}

func insertRevokedTokenOnSQLite(t *testing.T, db *sql.DB, id, jti string, reason RevocationReason,
	revokedAt, expiry time.Time) {
	t.Helper()
	_, err := db.Exec(queryInsertRevokedToken.Query, id, jti, string(reason), revokedAt, expiry, testDeploymentID)
	require.NoError(t, err)
}

func isTokenRevokedOnSQLite(t *testing.T, db *sql.DB, jti string, now time.Time, grace time.Duration) bool {
	t.Helper()
	rows, err := db.Query(queryIsTokenRevoked.Query, jti, now, testDeploymentID, now.Add(-grace))
	require.NoError(t, err)
	defer func() { require.NoError(t, rows.Close()) }()
	revoked := rows.Next()
	require.NoError(t, rows.Err())
	return revoked
}

// A refresh token rotated inside the grace window is still accepted; one rotated before it, one
// stamped ahead of this node's clock, an explicitly revoked one and one of another deployment are not
// affected, and without a grace period every rotated token is revoked as before.
func TestSQLiteIsTokenRevokedHonoursTheReuseGracePeriod(t *testing.T) {
	db := openSQLiteRuntimePersistentDB(t)
	now := time.Now().UTC()
	expiry := now.Add(time.Hour)
	rotation, explicit := RevocationReasonRefreshRotation, RevocationReasonExplicit
	insertRevokedTokenOnSQLite(t, db, "1", "rotated-recently", rotation, now.Add(-3*time.Second), expiry)
	insertRevokedTokenOnSQLite(t, db, "2", "rotated-long-ago", rotation, now.Add(-30*time.Second), expiry)
	insertRevokedTokenOnSQLite(t, db, "3", "rotated-ahead", rotation, now.Add(2*time.Second), expiry)
	insertRevokedTokenOnSQLite(t, db, "4", "explicit-recently", explicit, now.Add(-3*time.Second), expiry)
	insertRevokedTokenOnSQLite(t, db, "5", "rotated-expired", rotation, now.Add(-30*time.Second),
		now.Add(-time.Second))

	cases := []struct {
		jti     string
		grace   time.Duration
		revoked bool
	}{
		{"rotated-recently", 10 * time.Second, false},
		{"rotated-recently", 0, true},
		{"rotated-long-ago", 10 * time.Second, true},
		{"rotated-ahead", 10 * time.Second, true},
		{"rotated-ahead", 0, true},
		{"explicit-recently", 10 * time.Second, true},
		{"rotated-expired", 10 * time.Second, false},
		{"unknown", 10 * time.Second, false},
	}
	for _, c := range cases {
		require.Equal(t, c.revoked, isTokenRevokedOnSQLite(t, db, c.jti, now, c.grace),
			"%s grace %s", c.jti, c.grace)
	}
}

// Rotating a token again keeps the first rotation's time, so the window never slides; an explicit
// revocation replaces the rotation entry and is enforced at once.
func TestSQLiteInsertRevokedTokenKeepsTheFirstRotationAndLetsExplicitWin(t *testing.T) {
	db := openSQLiteRuntimePersistentDB(t)
	now := time.Now().UTC()
	expiry := now.Add(time.Hour)
	insertRevokedTokenOnSQLite(t, db, "1", "jti", RevocationReasonRefreshRotation, now.Add(-20*time.Second), expiry)
	insertRevokedTokenOnSQLite(t, db, "2", "jti", RevocationReasonRefreshRotation, now.Add(-time.Second), expiry)
	require.True(t, isTokenRevokedOnSQLite(t, db, "jti", now, 10*time.Second))

	insertRevokedTokenOnSQLite(t, db, "3", "other", RevocationReasonRefreshRotation, now.Add(-time.Second), expiry)
	require.False(t, isTokenRevokedOnSQLite(t, db, "other", now, 10*time.Second))
	insertRevokedTokenOnSQLite(t, db, "4", "other", RevocationReasonExplicit, now, expiry)
	require.True(t, isTokenRevokedOnSQLite(t, db, "other", now, 10*time.Second))

	insertRevokedTokenOnSQLite(t, db, "5", "other", RevocationReasonRefreshRotation, now, expiry)
	var reason string
	require.NoError(t, db.QueryRow(`SELECT REVOCATION_REASON FROM "REVOKED_TOKEN" WHERE JTI = 'other'`).Scan(&reason))
	require.Equal(t, string(RevocationReasonExplicit), reason)
}
