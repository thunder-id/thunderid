// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/google/uuid"

	dbmodel "github.com/thunder-id/thunderid/internal/system/database/model"
	dbprovider "github.com/thunder-id/thunderid/internal/system/database/provider"
	"github.com/thunder-id/thunderid/internal/system/deployment"
)

var (
	// queryInsertVersion captures a version, numbered one past the deployment's latest. The number is
	// taken inside the statement, so it cannot be read stale; two captures at the same moment collide
	// on the unique number instead, and the second is refused.
	queryInsertVersion = dbmodel.DBQuery{
		ID: "GTV_MGT-01",
		Query: `INSERT INTO "CONFIGURATION_VERSION" (ID, SEQ, HASH, NAME, RESOURCES, VARIABLES, NOTE, IS_CURRENT, ` +
			`CREATED_BY, DEPLOYMENT_ID) ` +
			`SELECT $1, COALESCE(MAX(SEQ), 0) + 1, $2, $3, $4, $5, $6, $7, $8, $9 ` +
			`FROM "CONFIGURATION_VERSION" WHERE DEPLOYMENT_ID = $10 RETURNING SEQ, CREATED_AT`,
	}
	// queryReplaceCurrentVersion puts a configuration in place of the current version: the newest one,
	// when it was captured as current and no gateway holds it or could be reverted to it. The checks
	// are part of the statement, so an apply recording the version at the same moment either sees the
	// old content and is refused for its hash, or the replacement finds the version held and leaves it.
	// '1' is currentYes: only a version replaced in place is replaced again.
	queryReplaceCurrentVersion = dbmodel.DBQuery{
		ID: "GTV_MGT-14",
		Query: `UPDATE "CONFIGURATION_VERSION" SET HASH = $1, NAME = $2, RESOURCES = $3, VARIABLES = $4, ` +
			`NOTE = $5, CREATED_BY = $6, CREATED_AT = NOW() ` +
			`WHERE DEPLOYMENT_ID = $7 AND IS_CURRENT = '1' ` +
			`AND SEQ = (SELECT MAX(SEQ) FROM "CONFIGURATION_VERSION" WHERE DEPLOYMENT_ID = $8) ` +
			`AND SEQ NOT IN (SELECT APPLIED_SEQ FROM "GATEWAY_APPLIED_VERSION" WHERE DEPLOYMENT_ID = $9) ` +
			`AND SEQ NOT IN (SELECT PREVIOUS_SEQ FROM "GATEWAY_APPLIED_VERSION" ` +
			`WHERE PREVIOUS_SEQ IS NOT NULL AND DEPLOYMENT_ID = $10) RETURNING SEQ, CREATED_AT`,
		SQLiteQuery: `UPDATE "CONFIGURATION_VERSION" SET HASH = $1, NAME = $2, RESOURCES = $3, VARIABLES = $4, ` +
			`NOTE = $5, CREATED_BY = $6, CREATED_AT = datetime('now') ` +
			`WHERE DEPLOYMENT_ID = $7 AND IS_CURRENT = '1' ` +
			`AND SEQ = (SELECT MAX(SEQ) FROM "CONFIGURATION_VERSION" WHERE DEPLOYMENT_ID = $8) ` +
			`AND SEQ NOT IN (SELECT APPLIED_SEQ FROM "GATEWAY_APPLIED_VERSION" WHERE DEPLOYMENT_ID = $9) ` +
			`AND SEQ NOT IN (SELECT PREVIOUS_SEQ FROM "GATEWAY_APPLIED_VERSION" ` +
			`WHERE PREVIOUS_SEQ IS NOT NULL AND DEPLOYMENT_ID = $10) RETURNING SEQ, CREATED_AT`,
	}
	// querySettleVersion keeps a version as it is from now on. A current version stays current, marked
	// kept, until a later capture, but a capture no longer replaces it in place. It matches the hash an
	// apply read, so a version replaced or removed since is not settled.
	// '1' is currentYes and '2' currentKept: a version replaced in place becomes kept as it is.
	querySettleVersion = dbmodel.DBQuery{
		ID: "GTV_MGT-15",
		Query: `UPDATE "CONFIGURATION_VERSION" SET IS_CURRENT = CASE WHEN IS_CURRENT = '1' THEN '2' ` +
			`ELSE IS_CURRENT END WHERE SEQ = $1 AND HASH = $2 AND DEPLOYMENT_ID = $3`,
	}
	// queryListVersions lists the deployment's versions, newest first, without their content.
	queryListVersions = dbmodel.DBQuery{
		ID: "GTV_MGT-02",
		Query: `SELECT SEQ, HASH, NAME, NOTE, IS_CURRENT, CREATED_AT, CREATED_BY FROM "CONFIGURATION_VERSION" ` +
			`WHERE DEPLOYMENT_ID = $1 ORDER BY SEQ DESC`,
	}
	// queryGetVersion reads one version with its content.
	queryGetVersion = dbmodel.DBQuery{
		ID: "GTV_MGT-03",
		Query: `SELECT SEQ, HASH, NAME, RESOURCES, VARIABLES, NOTE, CREATED_AT, CREATED_BY ` +
			`FROM "CONFIGURATION_VERSION" WHERE SEQ = $1 AND DEPLOYMENT_ID = $2`,
	}
	// queryLatestVersion reads the deployment's newest version number.
	queryLatestVersion = dbmodel.DBQuery{
		ID:    "GTV_MGT-04",
		Query: `SELECT COALESCE(MAX(SEQ), 0) AS latest FROM "CONFIGURATION_VERSION" WHERE DEPLOYMENT_ID = $1`,
	}
	// queryPrunableVersions lists the versions up to the retention bound that no gateway holds or could be
	// reverted to. Those a kept master pins are left out in code (see Prune).
	queryPrunableVersions = dbmodel.DBQuery{
		ID: "GTV_MGT-05",
		Query: `SELECT SEQ, HASH FROM "CONFIGURATION_VERSION" WHERE SEQ <= $1 ` +
			`AND SEQ NOT IN (SELECT APPLIED_SEQ FROM "GATEWAY_APPLIED_VERSION" WHERE DEPLOYMENT_ID = $2) ` +
			`AND SEQ NOT IN (SELECT PREVIOUS_SEQ FROM "GATEWAY_APPLIED_VERSION" ` +
			`WHERE PREVIOUS_SEQ IS NOT NULL AND DEPLOYMENT_ID = $3) ` +
			`AND DEPLOYMENT_ID = $4`,
	}
	// queryPruneVersion removes one version, unless a gateway came to hold it, or could come to revert
	// to it, since it was listed.
	queryPruneVersion = dbmodel.DBQuery{
		ID: "GTV_MGT-18",
		Query: `DELETE FROM "CONFIGURATION_VERSION" WHERE SEQ = $1 AND HASH = $2 ` +
			`AND SEQ NOT IN (SELECT APPLIED_SEQ FROM "GATEWAY_APPLIED_VERSION" WHERE DEPLOYMENT_ID = $3) ` +
			`AND SEQ NOT IN (SELECT PREVIOUS_SEQ FROM "GATEWAY_APPLIED_VERSION" ` +
			`WHERE PREVIOUS_SEQ IS NOT NULL AND DEPLOYMENT_ID = $4) ` +
			`AND DEPLOYMENT_ID = $5`,
	}
	// queryUnsettleVersion gives a version back its place as the current one after an apply settled
	// it and then wrote nothing to the gateway. Only the version as settled is touched: by number and
	// hash, still the newest, and run or reverted from by no gateway, so a later capture or apply is
	// never undone.
	queryUnsettleVersion = dbmodel.DBQuery{
		ID: "GTV_MGT-16",
		Query: `UPDATE "CONFIGURATION_VERSION" SET IS_CURRENT = '1' ` +
			`WHERE SEQ = $1 AND HASH = $2 AND DEPLOYMENT_ID = $3 AND IS_CURRENT = '2' ` +
			`AND SEQ = (SELECT MAX(SEQ) FROM "CONFIGURATION_VERSION" WHERE DEPLOYMENT_ID = $4) ` +
			`AND SEQ NOT IN (SELECT APPLIED_SEQ FROM "GATEWAY_APPLIED_VERSION" WHERE DEPLOYMENT_ID = $5) ` +
			`AND SEQ NOT IN (SELECT PREVIOUS_SEQ FROM "GATEWAY_APPLIED_VERSION" ` +
			`WHERE PREVIOUS_SEQ IS NOT NULL AND DEPLOYMENT_ID = $6)`,
	}
	// appliedStateUpdate sets how far the apply took the gateway towards the version it records.
	appliedStateUpdate = `COMPLETE = excluded.COMPLETE, MASTER_SEQ = excluded.MASTER_SEQ, ` +
		`MASTER_HASH = excluded.MASTER_HASH, PREVIOUS_MASTER_SEQ = excluded.PREVIOUS_MASTER_SEQ, ` +
		`RESOURCES_HELD = excluded.RESOURCES_HELD, RESOURCES_TOTAL = excluded.RESOURCES_TOTAL `
	// queryGetAppliedVersion reads what a gateway holds.
	queryGetAppliedVersion = dbmodel.DBQuery{
		ID: "GTV_MGT-06",
		Query: `SELECT A.APPLIED_SEQ, A.PREVIOUS_SEQ, A.APPLIED_AT, A.APPLIED_BY, A.HELD_VALUES, ` +
			`A.COMPLETE, A.MASTER_SEQ, A.MASTER_HASH, A.PREVIOUS_MASTER_SEQ, A.RESOURCES_HELD, A.RESOURCES_TOTAL, ` +
			`V.HASH AS APPLIED_HASH, ` +
			`P.HASH AS PREVIOUS_HASH FROM "GATEWAY_APPLIED_VERSION" A ` +
			`LEFT JOIN "CONFIGURATION_VERSION" V ON V.SEQ = A.APPLIED_SEQ AND V.DEPLOYMENT_ID = A.DEPLOYMENT_ID ` +
			`LEFT JOIN "CONFIGURATION_VERSION" P ON P.SEQ = A.PREVIOUS_SEQ AND P.DEPLOYMENT_ID = A.DEPLOYMENT_ID ` +
			`WHERE A.GATEWAY_ID = $1 AND A.DEPLOYMENT_ID = $2`,
	}
	// queryUpsertAppliedVersion records what a gateway now holds, only while that version is still kept,
	// the gateway still holds the version the apply worked from, and the apply still holds the
	// gateway's lease: one superseded after a take-over records nothing.
	//
	// A capture can prune the version an apply is writing; recording it anyway would leave the gateway
	// holding a version no longer kept, and the next apply could not work out what to remove. Two
	// applies to one gateway can also run at once, each working out its deletions from the same held
	// version; the update applies only where the row still holds it, so the one that finishes second is
	// refused rather than recording a state its own import did not leave.
	queryUpsertAppliedVersion = dbmodel.DBQuery{
		ID: "GTV_MGT-07",
		Query: `INSERT INTO "GATEWAY_APPLIED_VERSION" (GATEWAY_ID, APPLIED_SEQ, PREVIOUS_SEQ, APPLIED_BY, ` +
			`DEPLOYMENT_ID, HELD_VALUES, COMPLETE, MASTER_SEQ, MASTER_HASH, PREVIOUS_MASTER_SEQ, RESOURCES_HELD, ` +
			`RESOURCES_TOTAL) ` +
			`SELECT CAST($1 AS VARCHAR(36)), CAST($2 AS INTEGER), CAST($3 AS INTEGER), ` +
			`CAST($4 AS VARCHAR(255)), CAST($5 AS VARCHAR(255)), CAST($11 AS TEXT), CAST($12 AS BOOLEAN), ` +
			`CAST($13 AS INTEGER), CAST($14 AS VARCHAR(64)), CAST($15 AS INTEGER), CAST($16 AS INTEGER), ` +
			`CAST($17 AS INTEGER) ` +
			`WHERE EXISTS (SELECT 1 FROM "CONFIGURATION_VERSION" ` +
			`WHERE SEQ = $6 AND HASH = $7 AND DEPLOYMENT_ID = $8) ` +
			`AND EXISTS (SELECT 1 FROM "GATEWAY_APPLY_LEASE" ` +
			`WHERE GATEWAY_ID = $1 AND DEPLOYMENT_ID = $5 AND TOKEN = $10) ` +
			`ON CONFLICT (GATEWAY_ID, DEPLOYMENT_ID) DO UPDATE SET ` +
			`APPLIED_SEQ = excluded.APPLIED_SEQ, PREVIOUS_SEQ = excluded.PREVIOUS_SEQ, APPLIED_AT = NOW(), ` +
			`APPLIED_BY = excluded.APPLIED_BY, HELD_VALUES = excluded.HELD_VALUES, ` + appliedStateUpdate +
			`WHERE "GATEWAY_APPLIED_VERSION".APPLIED_SEQ = $9`,
		SQLiteQuery: `INSERT INTO "GATEWAY_APPLIED_VERSION" (GATEWAY_ID, APPLIED_SEQ, PREVIOUS_SEQ, APPLIED_BY, ` +
			`DEPLOYMENT_ID, HELD_VALUES, COMPLETE, MASTER_SEQ, MASTER_HASH, PREVIOUS_MASTER_SEQ, RESOURCES_HELD, ` +
			`RESOURCES_TOTAL) ` +
			`SELECT $1, $2, $3, $4, $5, $11, $12, $13, $14, $15, $16, $17 ` +
			`WHERE EXISTS (SELECT 1 FROM "CONFIGURATION_VERSION" ` +
			`WHERE SEQ = $6 AND HASH = $7 AND DEPLOYMENT_ID = $8) ` +
			`AND EXISTS (SELECT 1 FROM "GATEWAY_APPLY_LEASE" ` +
			`WHERE GATEWAY_ID = $1 AND DEPLOYMENT_ID = $5 AND TOKEN = $10) ` +
			`ON CONFLICT (GATEWAY_ID, DEPLOYMENT_ID) DO UPDATE SET ` +
			`APPLIED_SEQ = excluded.APPLIED_SEQ, PREVIOUS_SEQ = excluded.PREVIOUS_SEQ, ` +
			`APPLIED_AT = datetime('now'), APPLIED_BY = excluded.APPLIED_BY, HELD_VALUES = excluded.HELD_VALUES, ` +
			appliedStateUpdate + `WHERE "GATEWAY_APPLIED_VERSION".APPLIED_SEQ = $9`,
	}
	// queryFindVersions finds the versions whose hash starts with a prefix, newest first, the newest of
	// each hash alone: versions that hold the same configuration are named by it as the newest of them.
	// Two are enough to tell a prefix that names one configuration from one that names several.
	queryFindVersions = dbmodel.DBQuery{
		ID: "GTV_MGT-13",
		Query: `SELECT MAX(SEQ) AS SEQ FROM "CONFIGURATION_VERSION" WHERE HASH LIKE $1 AND DEPLOYMENT_ID = $2 ` +
			`GROUP BY HASH ORDER BY MAX(SEQ) DESC LIMIT 2`,
	}
	// queryDeleteAppliedVersion forgets what a removed gateway held.
	queryDeleteAppliedVersion = dbmodel.DBQuery{
		ID:    "GTV_MGT-08",
		Query: `DELETE FROM "GATEWAY_APPLIED_VERSION" WHERE GATEWAY_ID = $1 AND DEPLOYMENT_ID = $2`,
	}
	// queryGetExcluded reads the resources a gateway was set to leave alone before masters were
	// recorded, which is read once, when the gateway is given its first master.
	queryGetExcluded = dbmodel.DBQuery{
		ID: "GTV_MGT-09",
		Query: `SELECT RESOURCE_KEY, RESOURCE_TYPE, RESOURCE_ID, RESOURCE_NAME, ONCE ` +
			`FROM "GATEWAY_EXCLUDED_RESOURCE" WHERE GATEWAY_ID = $1 AND DEPLOYMENT_ID = $2 ORDER BY RESOURCE_KEY`,
	}
	// queryHoldBack sets a gateway to leave a resource out of applies until one selects it.
	queryHoldBack = dbmodel.DBQuery{
		ID: "GTV_MGT-10",
		Query: `INSERT INTO "GATEWAY_EXCLUDED_RESOURCE" (GATEWAY_ID, RESOURCE_KEY, RESOURCE_TYPE, RESOURCE_ID, ` +
			`RESOURCE_NAME, DEPLOYMENT_ID, ONCE) VALUES ($1, $2, $3, $4, $5, $6, FALSE) ` +
			`ON CONFLICT (DEPLOYMENT_ID, GATEWAY_ID, RESOURCE_KEY) DO UPDATE SET ONCE = FALSE`,
		SQLiteQuery: `INSERT INTO "GATEWAY_EXCLUDED_RESOURCE" (GATEWAY_ID, RESOURCE_KEY, RESOURCE_TYPE, ` +
			`RESOURCE_ID, RESOURCE_NAME, DEPLOYMENT_ID, ONCE) VALUES ($1, $2, $3, $4, $5, $6, 0) ` +
			`ON CONFLICT (DEPLOYMENT_ID, GATEWAY_ID, RESOURCE_KEY) DO UPDATE SET ONCE = 0`,
	}
	// queryRelease stops holding a resource back from a gateway.
	queryRelease = dbmodel.DBQuery{
		ID: "GTV_MGT-11",
		Query: `DELETE FROM "GATEWAY_EXCLUDED_RESOURCE" WHERE GATEWAY_ID = $1 AND RESOURCE_KEY = $2 ` +
			`AND DEPLOYMENT_ID = $3`,
	}
	// queryDeleteExcluded forgets what a removed gateway was set to leave alone.
	queryDeleteExcluded = dbmodel.DBQuery{
		ID:    "GTV_MGT-12",
		Query: `DELETE FROM "GATEWAY_EXCLUDED_RESOURCE" WHERE GATEWAY_ID = $1 AND DEPLOYMENT_ID = $2`,
	}
)

// versionStoreInterface is the persistence the versions need.
type versionStoreInterface interface {
	// Add captures a version. Its hash is unique within the deployment, so capturing a hash already
	// kept fails.
	Add(ctx context.Context, version Version) (*Version, error)
	// ReplaceCurrent puts a version in place of the current one, and returns nil when there is none to
	// replace: the newest version was not captured as current, an apply sent it, or a gateway holds it.
	ReplaceCurrent(ctx context.Context, version Version) (*Version, error)
	// Settle keeps a version as it is from now on, so it is never replaced in place, and reports false
	// when the deployment has no version with that number and hash.
	Settle(ctx context.Context, seq int, hash string) (bool, error)
	// Unsettle makes a settled version current again, when it is still the newest and no gateway runs
	// or reverted from it, and reports whether it did.
	Unsettle(ctx context.Context, seq int, hash string) (bool, error)
	List(ctx context.Context) ([]Version, error)
	// Get reads one version with its content, or nil when the deployment has no such version.
	Get(ctx context.Context, seq int) (*Version, error)
	Latest(ctx context.Context) (int, error)
	// Find returns the places of up to two versions whose hash starts with prefix, newest first, the
	// newest of each hash alone.
	Find(ctx context.Context, prefix string) ([]int, error)
	// Prune removes versions numbered up to and including through, except those a gateway holds or
	// could be reverted to, and those a kept master records a deployed resource as coming from.
	Prune(ctx context.Context, through int) error
	// GetApplied reads what a gateway holds, or nil when nothing has been applied to it.
	GetApplied(ctx context.Context, gatewayID string) (*AppliedVersion, error)
	// SetApplied records what a gateway now holds, provided the applied version still has the hash the
	// apply wrote, the gateway still holds held, the version the apply worked out its deletions from
	// (0 for none), and token still holds the gateway's lease. By is who applied it, and state how far
	// the apply took the gateway towards the version.
	SetApplied(ctx context.Context, gatewayID string, applied int, hash string, previous, held int,
		by *Actor, values, token string, state appliedState) error
	DeleteApplied(ctx context.Context, gatewayID string) error
	// ClaimLease takes the gateway's lease for token when none holds it, or when the apply holding it
	// took it longer ago than an apply can run, and reports whether it did.
	ClaimLease(ctx context.Context, gatewayID, token string) (bool, error)
	// HoldsLease reports whether token still holds the gateway's lease.
	HoldsLease(ctx context.Context, gatewayID, token string) (bool, error)
	// ReleaseLease gives the lease back, when token holds it.
	ReleaseLease(ctx context.Context, gatewayID, token string) error
	// MarkPendingLatest asks for the latest version to be applied again after the apply holding the
	// lease, for by, and reports false when none holds it.
	MarkPendingLatest(ctx context.Context, gatewayID string, by *Actor) (bool, error)
	// TakePendingLatest clears that ask and reports whether there was one and for whom.
	TakePendingLatest(ctx context.Context, gatewayID string) (*Actor, bool, error)
	// DeleteLease forgets a removed gateway's lease.
	DeleteLease(ctx context.Context, gatewayID string) error
	// GetExcluded reads the resources a gateway was set to leave alone by applies made before masters
	// were recorded, sorted by key.
	GetExcluded(ctx context.Context, gatewayID string) ([]excludedResource, error)
	DeleteExcluded(ctx context.Context, gatewayID string) error
	// SetHeldBack releases the release keys and holds back the hold resources, in the transaction ctx
	// carries: an apply records what it holds back with its master, so neither is kept without the other.
	SetHeldBack(ctx context.Context, gatewayID string, hold []excludedResource, release []string) error
	// AddMaster records a gateway's new master, numbered one past its latest. With a token it is
	// recorded only while that token holds the gateway's lease, and errLeaseLost otherwise.
	AddMaster(ctx context.Context, master Master, token string) (*Master, error)
	// GetMaster reads the master a gateway holds now, with its resources, or nil when it has none.
	GetMaster(ctx context.Context, gatewayID string) (*Master, error)
	// GetMasterAt reads one of a gateway's masters by its number, with its resources, or nil when it
	// is no longer kept.
	GetMasterAt(ctx context.Context, gatewayID string, seq int) (*Master, error)
	// ListMasters reads a gateway's masters, newest first, with their entries but not their resources.
	ListMasters(ctx context.Context, gatewayID string) ([]Master, error)
	// PruneMasters removes a gateway's masters numbered up to and including through, except those
	// numbered in keep.
	PruneMasters(ctx context.Context, gatewayID string, through int, keep []int) error
	DeleteMasters(ctx context.Context, gatewayID string) error
	// Transact runs work in one transaction, rolled back when work returns an error.
	Transact(ctx context.Context, work func(txCtx context.Context) error) error
}

// versionStore keeps versions in the configuration database. It is used whatever the gateway store
// mode is: a gateway declared in a file is held in memory, but what is applied to it is not.
type versionStore struct {
	dbProvider dbprovider.DBProviderInterface
	// pruned spares Prune a read of the masters when nothing changed since it last kept every version.
	pruned pruneMemo
}

func newVersionStore() versionStoreInterface {
	return &versionStore{
		dbProvider: dbprovider.GetDBProvider(),
	}
}

func (s *versionStore) query(ctx context.Context, q dbmodel.DBQuery,
	args ...interface{}) ([]map[string]interface{}, error) {
	dbClient, err := s.dbProvider.GetConfigDBClient()
	if err != nil {
		return nil, fmt.Errorf("failed to get database client: %w", err)
	}
	return dbClient.QueryContext(ctx, q, args...)
}

func (s *versionStore) execute(ctx context.Context, q dbmodel.DBQuery, args ...interface{}) error {
	dbClient, err := s.dbProvider.GetConfigDBClient()
	if err != nil {
		return fmt.Errorf("failed to get database client: %w", err)
	}
	_, err = dbClient.ExecuteContext(ctx, q, args...)
	return err
}

func (s *versionStore) Add(ctx context.Context, version Version) (*Version, error) {
	rows, err := s.query(ctx, queryInsertVersion, uuid.New().String(), version.Hash, version.Name,
		version.Resources, version.variables, version.Note, flag(version.Current), actorColumn(version.CreatedBy),
		deployment.Resolve(ctx), deployment.Resolve(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to capture the version: %w", err)
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("capturing the version returned no row")
	}
	added := version
	added.Seq = asInt(rows[0]["seq"])
	added.CreatedAt = asTime(rows[0]["created_at"])
	added.variables = ""
	return &added, nil
}

func (s *versionStore) ReplaceCurrent(ctx context.Context, version Version) (*Version, error) {
	deploymentID := deployment.Resolve(ctx)
	rows, err := s.query(ctx, queryReplaceCurrentVersion, version.Hash, version.Name, version.Resources,
		version.variables, version.Note, actorColumn(version.CreatedBy), deploymentID, deploymentID,
		deploymentID, deploymentID)
	if err != nil {
		return nil, fmt.Errorf("failed to replace the current version: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	replaced := version
	replaced.Seq = asInt(rows[0]["seq"])
	replaced.CreatedAt = asTime(rows[0]["created_at"])
	replaced.Current = true
	replaced.variables = ""
	return &replaced, nil
}

func (s *versionStore) Settle(ctx context.Context, seq int, hash string) (bool, error) {
	dbClient, err := s.dbProvider.GetConfigDBClient()
	if err != nil {
		return false, fmt.Errorf("failed to get database client: %w", err)
	}
	settled, err := dbClient.ExecuteContext(ctx, querySettleVersion, seq, hash, deployment.Resolve(ctx))
	if err != nil {
		return false, fmt.Errorf("failed to settle the version: %w", err)
	}
	return settled > 0, nil
}

func (s *versionStore) Unsettle(ctx context.Context, seq int, hash string) (bool, error) {
	dbClient, err := s.dbProvider.GetConfigDBClient()
	if err != nil {
		return false, fmt.Errorf("failed to get database client: %w", err)
	}
	deploymentID := deployment.Resolve(ctx)
	restored, err := dbClient.ExecuteContext(ctx, queryUnsettleVersion, seq, hash, deploymentID, deploymentID,
		deploymentID, deploymentID)
	if err != nil {
		return false, fmt.Errorf("failed to make the version current again: %w", err)
	}
	return restored > 0, nil
}

// How IS_CURRENT keeps whether a version was captured as current: not current, current and replaced
// in place by the next capture, or current and kept as it is because an apply sent it, which
// querySettleVersion sets.
const (
	currentNo   = "0"
	currentYes  = "1"
	currentKept = "2"
)

// isCurrent reads IS_CURRENT: a version replaced in place and one kept as it is are both current.
func isCurrent(value string) bool {
	return value == currentYes || value == currentKept
}

// flag is how a capture keeps whether it is the current version.
func flag(current bool) string {
	if current {
		return currentYes
	}
	return currentNo
}

func (s *versionStore) List(ctx context.Context) ([]Version, error) {
	rows, err := s.query(ctx, queryListVersions, deployment.Resolve(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to list the versions: %w", err)
	}
	versions := make([]Version, 0, len(rows))
	for _, row := range rows {
		versions = append(versions, Version{
			Seq:       asInt(row["seq"]),
			Hash:      asString(row["hash"]),
			Name:      asString(row["name"]),
			Note:      asString(row["note"]),
			Current:   isCurrent(asString(row["is_current"])),
			CreatedAt: asTime(row["created_at"]),
			CreatedBy: actorFrom(row["created_by"]),
		})
	}
	return versions, nil
}

func (s *versionStore) Get(ctx context.Context, seq int) (*Version, error) {
	rows, err := s.query(ctx, queryGetVersion, seq, deployment.Resolve(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to read the version: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &Version{
		Seq:       asInt(rows[0]["seq"]),
		Hash:      asString(rows[0]["hash"]),
		Name:      asString(rows[0]["name"]),
		Resources: asString(rows[0]["resources"]),
		variables: asString(rows[0]["variables"]),
		Note:      asString(rows[0]["note"]),
		CreatedAt: asTime(rows[0]["created_at"]),
		CreatedBy: actorFrom(rows[0]["created_by"]),
	}, nil
}

func (s *versionStore) Latest(ctx context.Context) (int, error) {
	rows, err := s.query(ctx, queryLatestVersion, deployment.Resolve(ctx))
	if err != nil {
		return 0, fmt.Errorf("failed to read the latest version: %w", err)
	}
	if len(rows) == 0 {
		return 0, nil
	}
	return asInt(rows[0]["latest"]), nil
}

func (s *versionStore) Find(ctx context.Context, prefix string) ([]int, error) {
	rows, err := s.query(ctx, queryFindVersions, prefix+"%", deployment.Resolve(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to find the version: %w", err)
	}
	found := make([]int, 0, len(rows))
	for _, row := range rows {
		found = append(found, asInt(row["seq"]))
	}
	return found, nil
}

// Prune removes the versions numbered up to through that no gateway holds or could be reverted to, and
// that no kept master pins (see pinnedSources). The masters are read only while there is something to
// decide: not when no version is listed, and not when the listed versions and the masters are as the
// last call on this node left them, since it would keep the same versions again.
func (s *versionStore) Prune(ctx context.Context, through int) error {
	if through <= 0 {
		return nil
	}
	id := deployment.Resolve(ctx)
	rows, err := s.query(ctx, queryPrunableVersions, through, id, id, id)
	if err != nil {
		return fmt.Errorf("failed to list old versions: %w", err)
	}
	if len(rows) == 0 {
		return nil
	}
	listed := make([]string, 0, len(rows))
	for _, row := range rows {
		listed = append(listed, asString(row["hash"]))
	}
	mark, err := s.mastersMark(ctx)
	if err != nil {
		return err
	}
	settled := strings.Join(listed, ",") + "|" + mark
	if s.pruned.settledAs(id, settled) {
		return nil
	}
	pinned, err := s.pinnedVersions(ctx)
	if err != nil {
		return err
	}
	kept := 0
	for _, row := range rows {
		hash := asString(row["hash"])
		if _, pin := pinned[hash]; pin {
			kept++
			continue
		}
		if err := s.execute(ctx, queryPruneVersion, asInt(row["seq"]), hash, id, id, id); err != nil {
			return fmt.Errorf("failed to remove an old version: %w", err)
		}
	}
	// Only a pass that removed nothing leaves the listing as it was read, so only that one is remembered.
	if kept == len(rows) {
		s.pruned.settle(id, settled)
	}
	return nil
}

// pruneMemo remembers, per deployment, the listed versions and masters the last pruning kept whole. It
// only spares a read: a node that remembers nothing, or something stale, reads the masters again.
type pruneMemo struct {
	mu      sync.Mutex
	settled map[string]string
}

func (m *pruneMemo) settledAs(deploymentID, state string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.settled[deploymentID] == state
}

func (m *pruneMemo) settle(deploymentID, state string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.settled == nil {
		m.settled = map[string]string{}
	}
	m.settled[deploymentID] = state
}

func (s *versionStore) GetApplied(ctx context.Context, gatewayID string) (*AppliedVersion, error) {
	rows, err := s.query(ctx, queryGetAppliedVersion, gatewayID, deployment.Resolve(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to read what the gateway holds: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	appliedAt := asTime(rows[0]["applied_at"])
	return &AppliedVersion{
		GatewayID:       gatewayID,
		AppliedVersion:  asInt(rows[0]["applied_seq"]),
		PreviousVersion: asInt(rows[0]["previous_seq"]),
		Applied:         asString(rows[0]["applied_hash"]),
		Previous:        asString(rows[0]["previous_hash"]),
		AppliedAt:       &appliedAt,
		AppliedBy:       actorFrom(rows[0]["applied_by"]),
		heldValues:      asString(rows[0]["held_values"]),
		// A row recorded before applies could be partial holds its version whole.
		Complete:          rows[0]["complete"] == nil || asBool(rows[0]["complete"]),
		MasterSeq:         asInt(rows[0]["master_seq"]),
		Master:            asString(rows[0]["master_hash"]),
		PreviousMasterSeq: asInt(rows[0]["previous_master_seq"]),
		ResourcesHeld:     asInt(rows[0]["resources_held"]),
		ResourcesTotal:    asInt(rows[0]["resources_total"]),
	}, nil
}

func (s *versionStore) SetApplied(ctx context.Context, gatewayID string, applied int, hash string,
	previous, held int, by *Actor, values, token string, state appliedState) error {
	var previousSeq interface{}
	if previous > 0 {
		previousSeq = previous
	}
	nonZero := func(n int) interface{} {
		if n > 0 {
			return n
		}
		return nil
	}
	dbClient, err := s.dbProvider.GetConfigDBClient()
	if err != nil {
		return fmt.Errorf("failed to get database client: %w", err)
	}
	// A held version of 0 never matches a recorded one, since versions are numbered from 1, so a
	// first apply is refused when another apply recorded the gateway first.
	recorded, err := dbClient.ExecuteContext(ctx, queryUpsertAppliedVersion,
		gatewayID, applied, previousSeq, actorColumn(by), deployment.Resolve(ctx), applied, hash,
		deployment.Resolve(ctx), held, token, nullable(values), state.complete, nonZero(state.masterSeq),
		nullable(state.master), nonZero(state.previousMasterSeq), state.held, state.total)
	if err != nil {
		return fmt.Errorf("failed to record what the gateway holds: %w", err)
	}
	if recorded > 0 {
		return nil
	}
	kept, err := s.Get(ctx, applied)
	if err != nil {
		return err
	}
	if kept == nil || kept.Hash != hash {
		return errVersionRemoved
	}
	return errAppliedChanged
}

func (s *versionStore) DeleteApplied(ctx context.Context, gatewayID string) error {
	if err := s.execute(ctx, queryDeleteAppliedVersion, gatewayID, deployment.Resolve(ctx)); err != nil {
		return fmt.Errorf("failed to forget what the gateway held: %w", err)
	}
	return nil
}

func (s *versionStore) GetExcluded(ctx context.Context, gatewayID string) ([]excludedResource, error) {
	rows, err := s.query(ctx, queryGetExcluded, gatewayID, deployment.Resolve(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to read what the gateway leaves alone: %w", err)
	}
	excluded := make([]excludedResource, 0, len(rows))
	for _, row := range rows {
		key, _ := row["resource_key"].(string)
		resourceType, _ := row["resource_type"].(string)
		id, _ := row["resource_id"].(string)
		name, _ := row["resource_name"].(string)
		excluded = append(excluded, excludedResource{Key: key, Type: resourceType, ID: id, Name: name,
			Once: asBool(row["once"])})
	}
	return excluded, nil
}

// nullable stores an empty string as NULL.
func nullable(value string) interface{} {
	if value == "" {
		return nil
	}
	return value
}

func (s *versionStore) SetHeldBack(ctx context.Context, gatewayID string, hold []excludedResource,
	release []string) error {
	for _, key := range release {
		if err := s.execute(ctx, queryRelease, gatewayID, key, deployment.Resolve(ctx)); err != nil {
			return fmt.Errorf("failed to stop holding a resource back: %w", err)
		}
	}
	for _, resource := range hold {
		if err := s.execute(ctx, queryHoldBack, gatewayID, resource.Key, resource.Type,
			nullable(resource.ID), nullable(resource.Name), deployment.Resolve(ctx)); err != nil {
			return fmt.Errorf("failed to hold a resource back: %w", err)
		}
	}
	return nil
}

func (s *versionStore) DeleteExcluded(ctx context.Context, gatewayID string) error {
	if err := s.execute(ctx, queryDeleteExcluded, gatewayID, deployment.Resolve(ctx)); err != nil {
		return fmt.Errorf("failed to forget what the gateway left alone: %w", err)
	}
	return nil
}

// errVersionRemoved reports that the version being recorded was removed, or replaced as the current
// version, while it was applied.
var errVersionRemoved = errors.New("the version was removed while it was applied")

// errApplyNotRecorded rolls back the transaction an apply records its outcome in, when a write in it
// was refused.
var errApplyNotRecorded = errors.New("the apply's outcome was not recorded")

// errAppliedChanged reports that another apply recorded the gateway after this one read it.
var errAppliedChanged = errors.New("another apply to the gateway finished first")

// asInt reads an integer column, which PostgreSQL and SQLite both return as int64. A NULL reads as 0.
func asInt(v interface{}) int {
	number, _ := v.(int64)
	return int(number)
}
