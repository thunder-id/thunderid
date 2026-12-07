// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package thememgt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/thunder-id/thunderid/internal/system/database/provider"
	"github.com/thunder-id/thunderid/internal/system/deployment"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
)

var errThemeNotFound = errors.New("theme not found")

// themeMgtStoreInterface defines the interface for theme management store operations.
type themeMgtStoreInterface interface {
	GetThemeListCount(ctx context.Context) (int, error)
	GetThemeList(ctx context.Context, limit, offset int) ([]Theme, error)
	GetThemeListCountByProject(ctx context.Context, projectID string) (int, error)
	GetThemeListByProject(ctx context.Context, projectID string, limit, offset int) ([]Theme, error)
	GetThemeListCountOutsideProjects(ctx context.Context) (int, error)
	GetThemeListOutsideProjects(ctx context.Context, limit, offset int) ([]Theme, error)
	CreateTheme(ctx context.Context, id string, theme CreateThemeRequest) error
	GetTheme(ctx context.Context, id string) (Theme, error)
	IsThemeExist(ctx context.Context, id string) (bool, error)
	UpdateTheme(ctx context.Context, id string, theme UpdateThemeRequest) error
	DeleteTheme(ctx context.Context, id string) error
	IsThemeDeclarative(ctx context.Context, id string) bool
	IsThemeHandleConflict(ctx context.Context, handle string, excludeID string) (bool, error)
}

// themeMgtStore is the default implementation of themeMgtStoreInterface.
type themeMgtStore struct {
	dbProvider provider.DBProviderInterface
}

// scope returns the deployment id this request acts for. The id is put on the context at the
// edge, so a request scopes by what it names; a context that never passed through the edge,
// such as a start-up task or a background job, falls back to the configured identifier.
func (s *themeMgtStore) scope(ctx context.Context) string {
	return deployment.Resolve(ctx)
}

// newThemeMgtStore creates a new instance of themeMgtStore.
func newThemeMgtStore() themeMgtStoreInterface {
	return &themeMgtStore{
		dbProvider: provider.GetDBProvider(),
	}
}

// GetThemeListCount retrieves the total count of theme configurations.
func (s *themeMgtStore) GetThemeListCount(ctx context.Context) (int, error) {
	dbClient, err := s.getConfigDBClient()
	if err != nil {
		return 0, err
	}

	countResults, err := dbClient.Query(queryGetThemeListCount, s.scope(ctx))
	if err != nil {
		return 0, fmt.Errorf("failed to execute count query: %w", err)
	}

	return parseCountResult(countResults)
}

// GetThemeList retrieves theme configurations with pagination.
func (s *themeMgtStore) GetThemeList(ctx context.Context, limit, offset int) ([]Theme, error) {
	dbClient, err := s.getConfigDBClient()
	if err != nil {
		return nil, err
	}

	results, err := dbClient.Query(queryGetThemeList, limit, offset, s.scope(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to execute theme list query: %w", err)
	}

	return s.buildThemeListFromResultRows(results)
}

// GetThemeListCountByProject retrieves the number of themes of a project.
func (s *themeMgtStore) GetThemeListCountByProject(ctx context.Context, projectID string) (int, error) {
	dbClient, err := s.getConfigDBClient()
	if err != nil {
		return 0, err
	}

	countResults, err := dbClient.Query(queryGetThemeListCountByProject, projectID, s.scope(ctx))
	if err != nil {
		return 0, fmt.Errorf("failed to execute count query: %w", err)
	}

	return parseCountResult(countResults)
}

// GetThemeListByProject retrieves a page of the themes of a project.
func (s *themeMgtStore) GetThemeListByProject(ctx context.Context, projectID string, limit, offset int) (
	[]Theme, error) {
	dbClient, err := s.getConfigDBClient()
	if err != nil {
		return nil, err
	}

	results, err := dbClient.Query(queryGetThemeListByProject, limit, offset, projectID, s.scope(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to execute theme list query: %w", err)
	}

	return s.buildThemeListFromResultRows(results)
}

// GetThemeListCountOutsideProjects retrieves the number of themes that belong to no project.
func (s *themeMgtStore) GetThemeListCountOutsideProjects(ctx context.Context) (int, error) {
	dbClient, err := s.getConfigDBClient()
	if err != nil {
		return 0, err
	}

	countResults, err := dbClient.Query(queryGetThemeListCountOutsideProjects, s.scope(ctx))
	if err != nil {
		return 0, fmt.Errorf("failed to execute count query: %w", err)
	}

	return parseCountResult(countResults)
}

// GetThemeListOutsideProjects retrieves a page of the themes that belong to no project.
func (s *themeMgtStore) GetThemeListOutsideProjects(ctx context.Context, limit, offset int) ([]Theme, error) {
	dbClient, err := s.getConfigDBClient()
	if err != nil {
		return nil, err
	}

	results, err := dbClient.Query(queryGetThemeListOutsideProjects, limit, offset, s.scope(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to execute theme list query: %w", err)
	}

	return s.buildThemeListFromResultRows(results)
}

// buildThemeListFromResultRows builds the themes of a list from its database result rows.
func (s *themeMgtStore) buildThemeListFromResultRows(results []map[string]any) ([]Theme, error) {
	themes := make([]Theme, 0, len(results))
	for _, row := range results {
		theme, err := s.buildThemeListItemFromResultRow(row)
		if err != nil {
			return nil, fmt.Errorf("failed to build theme from result row: %w", err)
		}
		themes = append(themes, theme)
	}

	return themes, nil
}

// CreateTheme creates a new theme configuration in the database.
func (s *themeMgtStore) CreateTheme(ctx context.Context, id string, theme CreateThemeRequest) error {
	dbClient, err := s.getConfigDBClient()
	if err != nil {
		return err
	}

	themeJSON, err := json.Marshal(theme.Theme)
	if err != nil {
		return fmt.Errorf("failed to marshal theme: %w", err)
	}

	_, err = dbClient.Execute(queryCreateTheme, id, theme.Handle, theme.DisplayName, theme.Description,
		themeJSON, sysutils.NullableString(theme.ProjectID), s.scope(ctx))
	if err != nil {
		return fmt.Errorf("failed to execute query: %w", err)
	}

	return nil
}

// GetTheme retrieves a theme configuration by its id.
func (s *themeMgtStore) GetTheme(ctx context.Context, id string) (Theme, error) {
	dbClient, err := s.getConfigDBClient()
	if err != nil {
		return Theme{}, err
	}

	results, err := dbClient.Query(queryGetThemeByID, id, s.scope(ctx))
	if err != nil {
		return Theme{}, fmt.Errorf("failed to execute query: %w", err)
	}

	if len(results) == 0 {
		return Theme{}, errThemeNotFound
	}

	if len(results) != 1 {
		return Theme{}, fmt.Errorf("unexpected number of results: %d", len(results))
	}

	return s.buildThemeFromResultRow(results[0])
}

// IsThemeExist checks if a theme configuration exists by its ID.
func (s *themeMgtStore) IsThemeExist(ctx context.Context, id string) (bool, error) {
	dbClient, err := s.getConfigDBClient()
	if err != nil {
		return false, err
	}

	results, err := dbClient.Query(queryCheckThemeExists, id, s.scope(ctx))
	if err != nil {
		return false, fmt.Errorf("failed to check theme existence: %w", err)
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

// UpdateTheme updates a theme configuration.
func (s *themeMgtStore) UpdateTheme(ctx context.Context, id string, theme UpdateThemeRequest) error {
	dbClient, err := s.getConfigDBClient()
	if err != nil {
		return err
	}

	themeJSON, err := json.Marshal(theme.Theme)
	if err != nil {
		return fmt.Errorf("failed to marshal theme: %w", err)
	}

	_, err = dbClient.Execute(queryUpdateTheme, theme.DisplayName, theme.Description, themeJSON,
		sysutils.NullableString(theme.ProjectID), id, s.scope(ctx))
	if err != nil {
		return fmt.Errorf("failed to execute query: %w", err)
	}

	return nil
}

// DeleteTheme deletes a theme configuration.
func (s *themeMgtStore) DeleteTheme(ctx context.Context, id string) error {
	dbClient, err := s.getConfigDBClient()
	if err != nil {
		return err
	}

	_, err = dbClient.Execute(queryDeleteTheme, id, s.scope(ctx))
	if err != nil {
		return fmt.Errorf("failed to execute query: %w", err)
	}

	return nil
}

// IsThemeDeclarative checks if a theme is immutable (in database store, all themes are mutable).
func (s *themeMgtStore) IsThemeDeclarative(ctx context.Context, id string) bool {
	return false
}

// getConfigDBClient retrieves the config database client.
func (s *themeMgtStore) getConfigDBClient() (provider.DBClientInterface, error) {
	dbClient, err := s.dbProvider.GetConfigDBClient()
	if err != nil {
		return nil, fmt.Errorf("failed to get config database client: %w", err)
	}
	return dbClient, nil
}

// parseCountResult parses count query results.
func parseCountResult(results []map[string]interface{}) (int, error) {
	if len(results) == 0 {
		return 0, fmt.Errorf("no results returned from count query")
	}

	// Try "total" first, fall back to "count"
	countVal, exists := results[0]["total"]
	if !exists {
		countVal, exists = results[0]["count"]
		if !exists {
			return 0, fmt.Errorf("count field not found in result (tried 'total' and 'count')")
		}
	}

	var count int
	switch v := countVal.(type) {
	case int64:
		count = int(v)
	case int:
		count = v
	case float64:
		count = int(v)
	default:
		return 0, fmt.Errorf("unexpected type for count: %T", countVal)
	}

	return count, nil
}

// projectIDFromRow reads the project ID of a database result row. A theme in no project has none.
func projectIDFromRow(row map[string]any) string {
	projectID, _ := row["project_id"].(string)
	return projectID
}

// getTimestamp safely extracts a timestamp value from a database row and formats it as ISO 8601.
func (s *themeMgtStore) getTimestamp(row map[string]interface{}, key string) (string, error) {
	val := row[key]
	switch v := val.(type) {
	case string:
		return v, nil
	case time.Time:
		// Convert time.Time to RFC3339 format for consistency
		return v.Format(time.RFC3339), nil
	default:
		return "", fmt.Errorf("%s field is missing or invalid", key)
	}
}

// buildThemeListItemFromResultRow builds a Theme from a database result row (list view).
func (s *themeMgtStore) buildThemeListItemFromResultRow(row map[string]interface{}) (Theme, error) {
	id, ok := row["id"].(string)
	if !ok {
		return Theme{}, fmt.Errorf("id not found or invalid type")
	}

	handle, ok := row["handle"].(string)
	if !ok {
		return Theme{}, fmt.Errorf("handle not found or invalid type")
	}

	displayName, ok := row["display_name"].(string)
	if !ok {
		return Theme{}, fmt.Errorf("display_name not found or invalid type")
	}

	description, ok := row["description"].(string)
	if !ok {
		return Theme{}, fmt.Errorf("description not found or invalid type")
	}

	createdAt, err := s.getTimestamp(row, "created_at")
	if err != nil {
		return Theme{}, fmt.Errorf("failed to extract created_at: %w", err)
	}

	updatedAt, err := s.getTimestamp(row, "updated_at")
	if err != nil {
		return Theme{}, fmt.Errorf("failed to extract updated_at: %w", err)
	}

	var themeJSON json.RawMessage
	if themeInterface, ok := row["theme"]; ok {
		switch v := themeInterface.(type) {
		case string:
			themeJSON = json.RawMessage(v)
		case []byte:
			themeJSON = json.RawMessage(v)
		}
	}

	return Theme{
		ID:          id,
		Handle:      handle,
		DisplayName: displayName,
		Description: description,
		ProjectID:   projectIDFromRow(row),
		Theme:       themeJSON,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
	}, nil
}

// buildThemeFromResultRow builds a Theme from a database result row (detail view).
func (s *themeMgtStore) buildThemeFromResultRow(row map[string]interface{}) (Theme, error) {
	id, ok := row["id"].(string)
	if !ok {
		return Theme{}, fmt.Errorf("id not found or invalid type")
	}

	handle := ""
	if h, ok := row["handle"].(string); ok {
		handle = h
	}

	displayName, ok := row["display_name"].(string)
	if !ok {
		return Theme{}, fmt.Errorf("display_name not found or invalid type")
	}

	description := ""
	if desc, ok := row["description"].(string); ok {
		description = desc
	}

	themeInterface, ok := row["theme"]
	if !ok {
		return Theme{}, fmt.Errorf("theme not found")
	}

	var theme json.RawMessage
	switch v := themeInterface.(type) {
	case string:
		theme = json.RawMessage(v)
	case []byte:
		theme = json.RawMessage(v)
	default:
		return Theme{}, fmt.Errorf("unexpected type for theme: %T", themeInterface)
	}

	createdAt, err := s.getTimestamp(row, "created_at")
	if err != nil {
		return Theme{}, fmt.Errorf("failed to extract created_at: %w", err)
	}

	updatedAt, err := s.getTimestamp(row, "updated_at")
	if err != nil {
		return Theme{}, fmt.Errorf("failed to extract updated_at: %w", err)
	}

	return Theme{
		ID:          id,
		Handle:      handle,
		DisplayName: displayName,
		Description: description,
		ProjectID:   projectIDFromRow(row),
		Theme:       theme,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
	}, nil
}

// IsThemeHandleConflict checks if a theme handle already exists for the deployment, excluding a specific ID.
func (s *themeMgtStore) IsThemeHandleConflict(ctx context.Context, handle string, excludeID string) (bool, error) {
	dbClient, err := s.getConfigDBClient()
	if err != nil {
		return false, err
	}

	results, err := dbClient.Query(queryCheckThemeHandleConflict, handle, s.scope(ctx), excludeID)
	if err != nil {
		return false, fmt.Errorf("failed to check theme handle conflict: %w", err)
	}

	count, err := parseCountResult(results)
	if err != nil {
		return false, err
	}

	return count > 0, nil
}
