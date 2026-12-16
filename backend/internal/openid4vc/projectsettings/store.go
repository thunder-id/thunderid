// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package projectsettings

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	dbmodel "github.com/thunder-id/thunderid/internal/system/database/model"
	"github.com/thunder-id/thunderid/internal/system/database/provider"
	"github.com/thunder-id/thunderid/internal/system/deployment"
)

// openID4VCSettingsStoreInterface defines the store operations of VC settings.
type openID4VCSettingsStoreInterface interface {
	GetSettingsListCount(ctx context.Context) (int, error)
	GetSettingsList(ctx context.Context, limit, offset int) ([]OpenID4VCSettings, error)
	CreateSettings(ctx context.Context, profile OpenID4VCSettings) error
	GetSettings(ctx context.Context, id string) (OpenID4VCSettings, error)
	// GetSettingsByProject returns the settings record of a project, or errSettingsNotFound when it has none.
	GetSettingsByProject(ctx context.Context, projectID string) (OpenID4VCSettings, error)
	IsSettingsExist(ctx context.Context, id string) (bool, error)
	UpdateSettings(ctx context.Context, id string, settings json.RawMessage) error
	DeleteSettings(ctx context.Context, id string) error
	IsSettingsDeclarative(ctx context.Context, id string) bool
}

// openID4VCSettingsStore is the database store of VC settings.
type openID4VCSettingsStore struct {
	dbProvider provider.DBProviderInterface
}

// newOpenID4VCSettingsStore creates the database store.
func newOpenID4VCSettingsStore() openID4VCSettingsStoreInterface {
	return &openID4VCSettingsStore{dbProvider: provider.GetDBProvider()}
}

// scope returns the deployment id this request acts for.
func (s *openID4VCSettingsStore) scope(ctx context.Context) string {
	return deployment.Resolve(ctx)
}

// GetSettingsListCount returns the number of settings records.
func (s *openID4VCSettingsStore) GetSettingsListCount(ctx context.Context) (int, error) {
	dbClient, err := s.getConfigDBClient()
	if err != nil {
		return 0, err
	}
	results, err := dbClient.Query(queryGetSettingsListCount, s.scope(ctx))
	if err != nil {
		return 0, fmt.Errorf("failed to execute count query: %w", err)
	}
	return parseCountResult(results)
}

// GetSettingsList returns a page of settings records.
func (s *openID4VCSettingsStore) GetSettingsList(ctx context.Context, limit, offset int) ([]OpenID4VCSettings, error) {
	dbClient, err := s.getConfigDBClient()
	if err != nil {
		return nil, err
	}
	results, err := dbClient.Query(queryGetSettingsList, limit, offset, s.scope(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to execute profile list query: %w", err)
	}
	profiles := make([]OpenID4VCSettings, 0, len(results))
	for _, row := range results {
		profile, err := buildSettingsFromResultRow(row)
		if err != nil {
			return nil, fmt.Errorf("failed to build profile from result row: %w", err)
		}
		profiles = append(profiles, profile)
	}
	return profiles, nil
}

// CreateSettings stores a settings record.
func (s *openID4VCSettingsStore) CreateSettings(ctx context.Context, profile OpenID4VCSettings) error {
	dbClient, err := s.getConfigDBClient()
	if err != nil {
		return err
	}
	if _, err := dbClient.Execute(queryCreateSettings, profile.ID, profile.ProjectID, string(profile.Settings),
		s.scope(ctx)); err != nil {
		return fmt.Errorf("failed to execute query: %w", err)
	}
	return nil
}

// GetSettings returns a settings record by ID.
func (s *openID4VCSettingsStore) GetSettings(ctx context.Context, id string) (OpenID4VCSettings, error) {
	return s.getOne(queryGetSettingsByID, id, s.scope(ctx))
}

// GetSettingsByProject returns the settings record of a project.
func (s *openID4VCSettingsStore) GetSettingsByProject(
	ctx context.Context, projectID string) (OpenID4VCSettings, error) {
	return s.getOne(queryGetSettingsByProject, projectID, s.scope(ctx))
}

// getOne runs a query that selects at most one settings record.
func (s *openID4VCSettingsStore) getOne(query dbmodel.DBQuery, args ...interface{}) (OpenID4VCSettings, error) {
	dbClient, err := s.getConfigDBClient()
	if err != nil {
		return OpenID4VCSettings{}, err
	}
	results, err := dbClient.Query(query, args...)
	if err != nil {
		return OpenID4VCSettings{}, fmt.Errorf("failed to execute query: %w", err)
	}
	if len(results) == 0 {
		return OpenID4VCSettings{}, errSettingsNotFound
	}
	if len(results) != 1 {
		return OpenID4VCSettings{}, fmt.Errorf("unexpected number of results: %d", len(results))
	}
	return buildSettingsFromResultRow(results[0])
}

// IsSettingsExist reports whether a settings record with the ID exists.
func (s *openID4VCSettingsStore) IsSettingsExist(ctx context.Context, id string) (bool, error) {
	dbClient, err := s.getConfigDBClient()
	if err != nil {
		return false, err
	}
	results, err := dbClient.Query(queryCheckSettingsExists, id, s.scope(ctx))
	if err != nil {
		return false, fmt.Errorf("failed to check profile existence: %w", err)
	}
	if len(results) == 0 {
		return false, nil
	}
	count, err := parseCountResult(results)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// UpdateSettings replaces the settings of a settings record.
func (s *openID4VCSettingsStore) UpdateSettings(ctx context.Context, id string, settings json.RawMessage) error {
	dbClient, err := s.getConfigDBClient()
	if err != nil {
		return err
	}
	if _, err := dbClient.Execute(queryUpdateSettings, string(settings), id, s.scope(ctx)); err != nil {
		return fmt.Errorf("failed to execute query: %w", err)
	}
	return nil
}

// DeleteSettings deletes a settings record.
func (s *openID4VCSettingsStore) DeleteSettings(ctx context.Context, id string) error {
	dbClient, err := s.getConfigDBClient()
	if err != nil {
		return err
	}
	if _, err := dbClient.Execute(queryDeleteSettings, id, s.scope(ctx)); err != nil {
		return fmt.Errorf("failed to execute query: %w", err)
	}
	return nil
}

// IsSettingsDeclarative reports false: a settings record in the database is mutable.
func (s *openID4VCSettingsStore) IsSettingsDeclarative(context.Context, string) bool {
	return false
}

// getConfigDBClient returns the config database client.
func (s *openID4VCSettingsStore) getConfigDBClient() (provider.DBClientInterface, error) {
	dbClient, err := s.dbProvider.GetConfigDBClient()
	if err != nil {
		return nil, fmt.Errorf("failed to get config database client: %w", err)
	}
	return dbClient, nil
}

// parseCountResult parses the result of a count query.
func parseCountResult(results []map[string]interface{}) (int, error) {
	if len(results) == 0 {
		return 0, fmt.Errorf("no results returned from count query")
	}
	totalInterface, exists := results[0]["total"]
	if !exists {
		return 0, fmt.Errorf("total field not found in result")
	}
	switch v := totalInterface.(type) {
	case int64:
		return int(v), nil
	case int:
		return v, nil
	default:
		return 0, fmt.Errorf("unexpected type for total: %T", totalInterface)
	}
}

// getTimestamp reads a timestamp of a result row as ISO 8601.
func getTimestamp(row map[string]interface{}, key string) (string, error) {
	switch v := row[key].(type) {
	case string:
		return v, nil
	case time.Time:
		return v.Format(time.RFC3339), nil
	default:
		return "", fmt.Errorf("%s field is missing or invalid", key)
	}
}

// buildSettingsFromResultRow builds a settings record from a result row.
func buildSettingsFromResultRow(row map[string]interface{}) (OpenID4VCSettings, error) {
	id, ok := row["id"].(string)
	if !ok {
		return OpenID4VCSettings{}, fmt.Errorf("id not found or invalid type")
	}
	projectID, ok := row["project_id"].(string)
	if !ok {
		return OpenID4VCSettings{}, fmt.Errorf("project_id not found or invalid type")
	}
	var settings json.RawMessage
	switch v := row["settings"].(type) {
	case string:
		settings = json.RawMessage(v)
	case []byte:
		settings = json.RawMessage(v)
	default:
		return OpenID4VCSettings{}, fmt.Errorf("unexpected type for settings: %T", row["settings"])
	}
	createdAt, err := getTimestamp(row, "created_at")
	if err != nil {
		return OpenID4VCSettings{}, fmt.Errorf("failed to extract created_at: %w", err)
	}
	updatedAt, err := getTimestamp(row, "updated_at")
	if err != nil {
		return OpenID4VCSettings{}, fmt.Errorf("failed to extract updated_at: %w", err)
	}
	return OpenID4VCSettings{
		ID:        id,
		ProjectID: projectID,
		Settings:  settings,
		CreatedAt: createdAt,
		UpdatedAt: updatedAt,
	}, nil
}
