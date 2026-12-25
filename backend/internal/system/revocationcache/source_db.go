// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package revocationcache

import (
	"context"
	"fmt"
	"time"

	"github.com/thunder-id/thunderid/internal/revocation"
	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/database/provider"
	"github.com/thunder-id/thunderid/internal/system/utils"
)

const (
	columnNameJTI            = "jti"
	columnNameCriterionType  = "criterion_type"
	columnNameCriterionValue = "criterion_value"
	columnNameExpiryTime     = "expiry_time"
	columnNameRevokedAt      = "revoked_at"
	columnNameReason         = "reason"
	// The criterion types this source reads, shared with the write path.
	criterionTypeTokenFamily        = string(revocation.CriterionTypeTokenFamily)
	criterionTypeSubject            = string(revocation.CriterionTypeSubject)
	criterionTypeConsent             = string(revocation.CriterionTypeConsent)
	criterionTypeAppKey             = string(revocation.CriterionTypeApplicationKey)
	criterionTypeEntityScope        = string(revocation.CriterionTypeEntityScope)
	criterionTypeEntityScopeSubtree = string(revocation.CriterionTypeEntityScopeSubtree)
	criterionTypeScope              = string(revocation.CriterionTypeScope)
	// The organization unit scoped criterion types.
	criterionTypeSubjectOU            = string(revocation.CriterionTypeSubjectOU)
	criterionTypeAppKeyOU             = string(revocation.CriterionTypeApplicationKeyOU)
	criterionTypeEntityScopeOU        = string(revocation.CriterionTypeEntityScopeOU)
	criterionTypeEntityScopeSubtreeOU = string(revocation.CriterionTypeEntityScopeSubtreeOU)
	criterionTypeAudienceOU           = string(revocation.CriterionTypeAudienceOU)
)

// boundedCriterionTypes are the criterion types read with their reason and cutoff, all in one query.
var boundedCriterionTypes = []string{
	criterionTypeSubject, criterionTypeAppKey, criterionTypeConsent, criterionTypeEntityScope, criterionTypeEntityScopeSubtree,
	criterionTypeScope, criterionTypeSubjectOU, criterionTypeAppKeyOU, criterionTypeEntityScopeOU,
	criterionTypeEntityScopeSubtreeOU, criterionTypeAudienceOU,
}

// dbSource reads the deny-list snapshot from the runtime persistent database. It is the only source today; it
// issues a single read-only bulk query per sync and never writes.
type dbSource struct {
	dbProvider   provider.DBProviderInterface
	deploymentID string
}

// newDBSource creates a dbSource bound to the runtime persistent database and this deployment's identifier.
func newDBSource() syncSource {
	return &dbSource{
		dbProvider:   provider.GetDBProvider(),
		deploymentID: config.GetServerRuntime().Config.Server.Identifier,
	}
}

// Snapshot returns the non-expired deny-list entries enforced by the Resource Server.
func (s *dbSource) Snapshot(ctx context.Context) (revokedSnapshot, error) {
	dbClient, err := s.dbProvider.GetRuntimePersistentDBClient()
	if err != nil {
		return revokedSnapshot{}, fmt.Errorf("failed to get runtime persistent database client: %w", err)
	}

	now := time.Now().UTC()

	tokenRows, err := dbClient.QueryContext(ctx, querySnapshotRevokedTokens, now, s.deploymentID)
	if err != nil {
		return revokedSnapshot{}, fmt.Errorf("error reading revoked token snapshot: %w", err)
	}
	tokens, err := parseEntries(tokenRows, columnNameJTI)
	if err != nil {
		return revokedSnapshot{}, err
	}

	tokenFamilyRows, err := dbClient.QueryContext(ctx, querySnapshotRevokedTokenFamilies,
		criterionTypeTokenFamily, now, s.deploymentID)
	if err != nil {
		return revokedSnapshot{}, fmt.Errorf("error reading revoked token family snapshot: %w", err)
	}
	families, err := parseEntries(tokenFamilyRows, columnNameCriterionValue)
	if err != nil {
		return revokedSnapshot{}, err
	}

	bounded, err := s.boundedSnapshot(ctx, dbClient, now)
	if err != nil {
		return revokedSnapshot{}, err
	}
	return revokedSnapshot{
		Tokens: tokens, Families: families, Consents: bounded[criterionTypeConsent],
		Subjects: bounded[criterionTypeSubject], AppKeys: bounded[criterionTypeAppKey],
		EntityScopes: bounded[criterionTypeEntityScope], EntityScopeSubtrees: bounded[criterionTypeEntityScopeSubtree],
		Scopes: bounded[criterionTypeScope], SubjectOUs: bounded[criterionTypeSubjectOU],
		AppKeyOUs: bounded[criterionTypeAppKeyOU], EntityScopeOUs: bounded[criterionTypeEntityScopeOU],
		EntityScopeSubtreeOUs: bounded[criterionTypeEntityScopeSubtreeOU],
		AudienceOUs:           bounded[criterionTypeAudienceOU],
	}, nil
}

// boundedSnapshot reads every bounded criterion type in one query and returns their entries by type.
func (s *dbSource) boundedSnapshot(ctx context.Context, dbClient provider.DBClientInterface, now time.Time) (
	map[string][]revokedEntry, error) {
	args := make([]interface{}, 0, len(boundedCriterionTypes)+2)
	for _, criterionType := range boundedCriterionTypes {
		args = append(args, criterionType)
	}
	rows, err := dbClient.QueryContext(ctx, querySnapshotBoundedCriteria, append(args, now, s.deploymentID)...)
	if err != nil {
		return nil, fmt.Errorf("error reading revoked criteria snapshot: %w", err)
	}
	rowsByType := make(map[string][]map[string]interface{}, len(boundedCriterionTypes))
	for _, row := range rows {
		criterionType, _ := row[columnNameCriterionType].(string)
		rowsByType[criterionType] = append(rowsByType[criterionType], row)
	}
	bounded := make(map[string][]revokedEntry, len(boundedCriterionTypes))
	for _, criterionType := range boundedCriterionTypes {
		if bounded[criterionType], err = parseBoundedEntries(rowsByType[criterionType]); err != nil {
			return nil, err
		}
	}
	return bounded, nil
}

// parseBoundedEntries maps criteria of one dimension and retains their establishment cutoff, so a
// bounded reason rejects only artifacts established at or before it.
func parseBoundedEntries(rows []map[string]interface{}) ([]revokedEntry, error) {
	entries, err := parseEntries(rows, columnNameCriterionValue)
	if err != nil {
		return nil, err
	}
	for i, row := range rows {
		revokedAt, parseErr := utils.ParseDBTimeField(row[columnNameRevokedAt], columnNameRevokedAt)
		if parseErr != nil {
			return nil, fmt.Errorf("error parsing revocation snapshot: %w", parseErr)
		}
		entries[i].RevokedAt = revokedAt
		reason, ok := row[columnNameReason].(string)
		if !ok || reason == "" {
			return nil, fmt.Errorf("invalid or missing %s in revocation snapshot", columnNameReason)
		}
		entries[i].Boundary = revocation.IsBoundaryReason(revocation.Reason(reason))
	}
	return entries, nil
}

// parseEntries maps deny-list rows into revoked entries, reading the lookup value from valueColumn and
// the expiry from the standard expiry-time column.
func parseEntries(rows []map[string]interface{}, valueColumn string) ([]revokedEntry, error) {
	entries := make([]revokedEntry, 0, len(rows))
	for _, row := range rows {
		value, ok := row[valueColumn].(string)
		if !ok || value == "" {
			return nil, fmt.Errorf("invalid or missing %s in revocation snapshot", valueColumn)
		}
		expiryTime, err := utils.ParseDBTimeField(row[columnNameExpiryTime], columnNameExpiryTime)
		if err != nil {
			return nil, fmt.Errorf("error parsing revocation snapshot: %w", err)
		}
		entries = append(entries, revokedEntry{Value: value, ExpiryTime: expiryTime})
	}
	return entries, nil
}
