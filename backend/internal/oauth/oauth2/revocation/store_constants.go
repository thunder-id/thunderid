// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package revocation

import (
	"fmt"
	"strings"
	"time"

	sharedrevocation "github.com/thunder-id/thunderid/internal/revocation"
	dbmodel "github.com/thunder-id/thunderid/internal/system/database/model"
)

// boundaryReasonSQLList renders the boundary reasons as a SQL literal list for an IN predicate.
// The values are compile-time package constants from the revocation package, never caller input, so
// they cannot carry injected SQL. Reasons are validated against the same source before any write, so
// a value outside this set can never reach the column.
func boundaryReasonSQLList() string {
	reasons := sharedrevocation.BoundaryReasons()
	values := make([]string, 0, len(reasons))
	for _, reason := range reasons {
		values = append(values, fmt.Sprintf("'%s'", reason))
	}
	return strings.Join(values, ", ")
}

// queryInsertRevokedToken inserts a JTI into the deny list. The write is idempotent: a duplicate
// (DEPLOYMENT_ID, JTI) is a no-op, enforced by the unique index backing the conflict target, except
// that an explicit revocation replaces a refresh_rotation entry so the reuse grace period no longer
// applies to it.
var queryInsertRevokedToken = dbmodel.DBQuery{
	ID: "RVQ-RTS-01",
	Query: `INSERT INTO "REVOKED_TOKEN" (ID, JTI, REVOCATION_REASON, REVOKED_AT, EXPIRY_TIME, ` +
		`DEPLOYMENT_ID) VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (DEPLOYMENT_ID, JTI) DO UPDATE ` +
		`SET REVOCATION_REASON = EXCLUDED.REVOCATION_REASON, REVOKED_AT = EXCLUDED.REVOKED_AT ` +
		`WHERE "REVOKED_TOKEN".REVOCATION_REASON = 'refresh_rotation' AND EXCLUDED.REVOCATION_REASON = 'explicit'`,
}

// queryIsTokenRevoked checks whether a non-expired deny-list entry exists for the given JTI. A
// refresh_rotation entry recorded inside the reuse grace window, after the cutoff ($4) and not after
// now ($2), does not count yet. With no grace period the cutoff is now and the window is empty, and an
// entry stamped ahead of this node's clock always counts.
var queryIsTokenRevoked = dbmodel.DBQuery{
	ID: "RVQ-RTS-02",
	Query: `SELECT 1 FROM "REVOKED_TOKEN" WHERE JTI = $1 AND EXPIRY_TIME > $2 AND DEPLOYMENT_ID = $3 ` +
		`AND NOT (REVOCATION_REASON = 'refresh_rotation' AND REVOKED_AT > $4 AND REVOKED_AT <= $2)`,
}

// queryInsertRevocationCriterion records a criteria-based (many-token) revocation. The write is
// idempotent: re-revoking the same (deployment, type, value) refreshes the reason and time bounds
// rather than inserting a duplicate, enforced by the unique index backing the conflict target.
var queryInsertRevocationCriterion = dbmodel.DBQuery{
	ID: "RVQ-RCS-01",
	Query: `INSERT INTO "REVOCATION_CRITERIA" (ID, CRITERION_TYPE, CRITERION_VALUE, REASON, ` +
		`REVOKED_AT, EXPIRY_TIME, DEPLOYMENT_ID) VALUES ($1, $2, $3, $4, $5, $6, $7) ` +
		revocationCriteriaUpsertClause,
}

// revocationCriteriaUpsertClause never weakens a terminal reason, moves a cutoff back, or shortens an expiry.
var revocationCriteriaUpsertClause = fmt.Sprintf(
	`ON CONFLICT (DEPLOYMENT_ID, CRITERION_TYPE, CRITERION_VALUE) DO UPDATE SET `+
		`REASON = CASE WHEN "REVOCATION_CRITERIA".REASON NOT IN (%s) `+
		`THEN "REVOCATION_CRITERIA".REASON `+
		`ELSE excluded.REASON END, `+
		`REVOKED_AT = CASE WHEN "REVOCATION_CRITERIA".REASON NOT IN (%s) `+
		`OR "REVOCATION_CRITERIA".REVOKED_AT > excluded.REVOKED_AT `+
		`THEN "REVOCATION_CRITERIA".REVOKED_AT `+
		`ELSE excluded.REVOKED_AT END, `+
		`EXPIRY_TIME = CASE WHEN "REVOCATION_CRITERIA".EXPIRY_TIME > excluded.EXPIRY_TIME `+
		`THEN "REVOCATION_CRITERIA".EXPIRY_TIME ELSE excluded.EXPIRY_TIME END`,
	boundaryReasonSQLList(), boundaryReasonSQLList())

// criteriaRevokedQueryID identifies the criteria deny-list existence check. The query text varies
// with the number of criteria supplied, so it is built per call rather than declared as a constant.
const criteriaRevokedQueryID = "RVQ-RCS-02"

// buildCriteriaRevokedQuery returns an existence check covering every supplied criterion in one
// round trip, along with its arguments. Token validation is a hot path, so the dimensions are ORed
// into a single statement instead of issuing one query per criterion.
//
// A row matches when it has not expired and either carries a terminal reason or was recorded at or
// after the artifact's establishment time. Callers must supply at least one criterion with a
// non-empty value; an empty slice would render a query that matches nothing and is rejected upstream.
func buildCriteriaRevokedQuery(criteria []Criterion, establishedAt, now time.Time,
	deploymentID string) (dbmodel.DBQuery, []interface{}) {
	args := []interface{}{deploymentID, now, establishedAt}
	types := []CriterionType{}
	values := map[CriterionType][]string{}
	seen := map[Criterion]bool{}
	for _, criterion := range criteria {
		if seen[criterion] {
			continue
		}
		seen[criterion] = true
		if _, ok := values[criterion.Type]; !ok {
			types = append(types, criterion.Type)
		}
		values[criterion.Type] = append(values[criterion.Type], criterion.Value)
	}
	pairs := make([]string, 0, len(types))
	for _, kind := range types {
		typeIndex := len(args) + 1
		args = append(args, string(kind))
		placeholders := make([]string, 0, len(values[kind]))
		for _, value := range values[kind] {
			placeholders = append(placeholders, fmt.Sprintf("$%d", len(args)+1))
			args = append(args, value)
		}
		pairs = append(pairs, fmt.Sprintf("(CRITERION_TYPE = $%d AND CRITERION_VALUE IN (%s))",
			typeIndex, strings.Join(placeholders, ", ")))
	}

	query := fmt.Sprintf(`SELECT 1 FROM "REVOCATION_CRITERIA" `+
		`WHERE DEPLOYMENT_ID = $1 AND EXPIRY_TIME > $2 `+
		`AND (REASON NOT IN (%s) OR $3 <= REVOKED_AT) `+
		`AND (%s) LIMIT 1`, boundaryReasonSQLList(), strings.Join(pairs, " OR "))

	return dbmodel.DBQuery{ID: criteriaRevokedQueryID, Query: query}, args
}

// criteriaInsertColumns is the number of bound parameters per row of the bulk criteria insert.
const criteriaInsertColumns = 7

// maxCriteriaRowsPerStatement bounds the rows in one statement, well under the Postgres parameter limit.
const maxCriteriaRowsPerStatement = 500

// insertRevocationCriteriaQueryID identifies the bulk criteria insert, whose text varies with batch size.
const insertRevocationCriteriaQueryID = "RVQ-RCS-03"

// buildInsertRevocationCriteriaQuery builds the batched form of queryInsertRevocationCriterion for deduplicated rows.
func buildInsertRevocationCriteriaQuery(rows []revocationCriterion, deploymentID string) (
	dbmodel.DBQuery, []interface{}) {
	args := make([]interface{}, 0, len(rows)*criteriaInsertColumns)
	valueGroups := make([]string, 0, len(rows))
	paramIndex := 1
	for _, row := range rows {
		valueGroups = append(valueGroups, fmt.Sprintf("($%d, $%d, $%d, $%d, $%d, $%d, $%d)",
			paramIndex, paramIndex+1, paramIndex+2, paramIndex+3,
			paramIndex+4, paramIndex+5, paramIndex+6))
		args = append(args, row.ID, string(row.Type), row.Value, string(row.Reason),
			row.RevokedAt, row.ExpiryTime, deploymentID)
		paramIndex += criteriaInsertColumns
	}

	query := `INSERT INTO "REVOCATION_CRITERIA" (ID, CRITERION_TYPE, CRITERION_VALUE, REASON, ` +
		`REVOKED_AT, EXPIRY_TIME, DEPLOYMENT_ID) VALUES ` + strings.Join(valueGroups, ", ") + ` ` +
		revocationCriteriaUpsertClause

	return dbmodel.DBQuery{ID: insertRevocationCriteriaQueryID, Query: query}, args
}
