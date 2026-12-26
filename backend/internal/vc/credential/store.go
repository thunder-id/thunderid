// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package credential

import (
	"context"
	"encoding/json"
	"fmt"

	dbmodel "github.com/thunder-id/thunderid/internal/system/database/model"
	"github.com/thunder-id/thunderid/internal/system/database/provider"
	"github.com/thunder-id/thunderid/internal/system/deployment"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
)

// credentialStoreInterface persists managed credential configurations in configdb.
type credentialStoreInterface interface {
	CreateCredentialConfiguration(ctx context.Context, dto CredentialConfigurationDTO) error
	GetCredentialConfigurationByID(ctx context.Context, id string) (*CredentialConfigurationDTO, error)
	GetCredentialConfigurationByHandle(ctx context.Context, handle string) (*CredentialConfigurationDTO, error)
	ListCredentialConfigurations(ctx context.Context) ([]CredentialConfigurationDTO, error)
	ListCredentialConfigurationSummaries(ctx context.Context) ([]CredentialConfigurationList, error)
	ListCredentialConfigurationSummariesOutsideProjects(ctx context.Context) ([]CredentialConfigurationList, error)
	ListCredentialConfigurationSummariesByOUID(ctx context.Context, ouID string) ([]CredentialConfigurationList, error)
	ListCredentialConfigurationSummariesByProject(
		ctx context.Context, projectID string) ([]CredentialConfigurationList, error)
	CountCredentialConfigurationsByProject(ctx context.Context, projectID string) (int, error)
	UpdateCredentialConfiguration(ctx context.Context, dto CredentialConfigurationDTO) error
	DeleteCredentialConfiguration(ctx context.Context, id string) error
	IsCredentialConfigurationDeclarative(ctx context.Context, id string) (bool, error)
}

type credentialStore struct {
	dbProvider provider.DBProviderInterface
}

// newCredentialStore returns a configdb-backed credential-configuration store.
func newCredentialStore() credentialStoreInterface {
	return &credentialStore{
		dbProvider: provider.GetDBProvider(),
	}
}

// scope returns the deployment id this request acts for, falling back to the configured
// identifier for a context that never passed through the edge.
func (s *credentialStore) scope(ctx context.Context) string {
	return deployment.Resolve(ctx)
}

// CreateCredentialConfiguration persists a new credential configuration in the database.
func (s *credentialStore) CreateCredentialConfiguration(ctx context.Context, dto CredentialConfigurationDTO) error {
	dbClient, err := s.dbProvider.GetConfigDBClient()
	if err != nil {
		return fmt.Errorf("failed to get database client: %w", err)
	}
	claimsJSON, displayJSON, err := marshalConfiguration(dto)
	if err != nil {
		return err
	}
	_, err = dbClient.ExecuteContext(ctx, queryCreateConfiguration,
		configurationArgs(dto, claimsJSON, displayJSON, s.scope(ctx))...)
	if err != nil {
		return fmt.Errorf("failed to create credential configuration: %w", err)
	}
	return nil
}

// GetCredentialConfigurationByID retrieves a credential configuration from the database by its ID.
func (s *credentialStore) GetCredentialConfigurationByID(
	ctx context.Context, id string,
) (*CredentialConfigurationDTO, error) {
	return s.getOne(ctx, queryGetConfigurationByID, id)
}

// GetCredentialConfigurationByHandle retrieves a credential configuration from the database by its handle.
func (s *credentialStore) GetCredentialConfigurationByHandle(
	ctx context.Context, handle string,
) (*CredentialConfigurationDTO, error) {
	return s.getOne(ctx, queryGetConfigurationByHandle, handle)
}

// getOne executes the given query with the identifier and returns a single credential configuration, or ErrNotFound.
func (s *credentialStore) getOne(
	ctx context.Context, query dbmodel.DBQuery, identifier string,
) (*CredentialConfigurationDTO, error) {
	dbClient, err := s.dbProvider.GetConfigDBClient()
	if err != nil {
		return nil, fmt.Errorf("failed to get database client: %w", err)
	}
	results, err := dbClient.QueryContext(ctx, query, identifier, s.scope(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to query credential configuration: %w", err)
	}
	if len(results) == 0 {
		return nil, ErrNotFound
	}
	return buildConfigurationDTOFromRow(results[0])
}

// ListCredentialConfigurations retrieves all credential configurations from the database.
func (s *credentialStore) ListCredentialConfigurations(ctx context.Context) ([]CredentialConfigurationDTO, error) {
	dbClient, err := s.dbProvider.GetConfigDBClient()
	if err != nil {
		return nil, fmt.Errorf("failed to get database client: %w", err)
	}
	results, err := dbClient.QueryContext(ctx, queryListConfigurations, s.scope(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to list credential configurations: %w", err)
	}
	configs := make([]CredentialConfigurationDTO, 0, len(results))
	for _, row := range results {
		dto, err := buildConfigurationDTOFromRow(row)
		if err != nil {
			return nil, err
		}
		configs = append(configs, *dto)
	}
	return configs, nil
}

// ListCredentialConfigurationSummaries retrieves summary views of all credential configurations from the database.
func (s *credentialStore) ListCredentialConfigurationSummaries(
	ctx context.Context,
) ([]CredentialConfigurationList, error) {
	return s.listSummaries(ctx, queryListConfigurationSummaries, s.scope(ctx))
}

// ListCredentialConfigurationSummariesOutsideProjects returns summary rows for the credential configurations
// that belong to no project in the config database.
func (s *credentialStore) ListCredentialConfigurationSummariesOutsideProjects(
	ctx context.Context,
) ([]CredentialConfigurationList, error) {
	return s.listSummaries(ctx, queryListConfigurationSummariesOutsideProjects, s.scope(ctx))
}

// ListCredentialConfigurationSummariesByOUID returns summary rows for the credential configurations an
// organization unit owns in the config database.
func (s *credentialStore) ListCredentialConfigurationSummariesByOUID(
	ctx context.Context, ouID string,
) ([]CredentialConfigurationList, error) {
	return s.listSummaries(ctx, queryListConfigurationSummariesByOUID, ouID, s.scope(ctx))
}

// ListCredentialConfigurationSummariesByProject returns summary rows for the credential configurations of a
// project in the config database.
func (s *credentialStore) ListCredentialConfigurationSummariesByProject(
	ctx context.Context, projectID string,
) ([]CredentialConfigurationList, error) {
	return s.listSummaries(ctx, queryListConfigurationSummariesByProject, projectID, s.scope(ctx))
}

// CountCredentialConfigurationsByProject returns the number of credential configurations of a project in the config
// database.
func (s *credentialStore) CountCredentialConfigurationsByProject(ctx context.Context, projectID string) (int, error) {
	dbClient, err := s.dbProvider.GetConfigDBClient()
	if err != nil {
		return 0, fmt.Errorf("failed to get database client: %w", err)
	}
	results, err := dbClient.QueryContext(ctx, queryCountConfigurationsByProject, projectID, s.scope(ctx))
	if err != nil {
		return 0, fmt.Errorf("failed to count the credential configurations of a project: %w", err)
	}
	if len(results) == 0 {
		return 0, fmt.Errorf("no result from the count of the credential configurations of a project")
	}
	switch total := results[0]["total"].(type) {
	case int64:
		return int(total), nil
	case int:
		return total, nil
	case float64:
		return int(total), nil
	default:
		return 0, fmt.Errorf("unexpected count type %T", total)
	}
}

// UpdateCredentialConfiguration persists changes to an existing credential configuration in the database.
func (s *credentialStore) UpdateCredentialConfiguration(ctx context.Context, dto CredentialConfigurationDTO) error {
	dbClient, err := s.dbProvider.GetConfigDBClient()
	if err != nil {
		return fmt.Errorf("failed to get database client: %w", err)
	}
	claimsJSON, displayJSON, err := marshalConfiguration(dto)
	if err != nil {
		return err
	}
	_, err = dbClient.ExecuteContext(ctx, queryUpdateConfiguration,
		configurationArgs(dto, claimsJSON, displayJSON, s.scope(ctx))...)
	if err != nil {
		return fmt.Errorf("failed to update credential configuration: %w", err)
	}
	return nil
}

// DeleteCredentialConfiguration removes a credential configuration from the database by ID.
func (s *credentialStore) DeleteCredentialConfiguration(ctx context.Context, id string) error {
	dbClient, err := s.dbProvider.GetConfigDBClient()
	if err != nil {
		return fmt.Errorf("failed to get database client: %w", err)
	}
	if _, err := dbClient.ExecuteContext(ctx, queryDeleteConfiguration, id, s.scope(ctx)); err != nil {
		return fmt.Errorf("failed to delete credential configuration: %w", err)
	}
	return nil
}

// IsDeclarative reports whether the credential configuration is file-based.
// The database store only holds mutable resources, so this always returns false.
func (s *credentialStore) IsCredentialConfigurationDeclarative(_ context.Context, _ string) (bool, error) {
	return false, nil
}

// listSummaries runs a summary list query and maps its rows.
func (s *credentialStore) listSummaries(
	ctx context.Context, query dbmodel.DBQuery, args ...any,
) ([]CredentialConfigurationList, error) {
	dbClient, err := s.dbProvider.GetConfigDBClient()
	if err != nil {
		return nil, fmt.Errorf("failed to get database client: %w", err)
	}
	results, err := dbClient.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to list credential configuration summaries: %w", err)
	}
	summaries := make([]CredentialConfigurationList, 0, len(results))
	for _, row := range results {
		summaries = append(summaries, CredentialConfigurationList{
			ID:        columnString(row["id"]),
			Handle:    columnString(row["handle"]),
			OUID:      columnString(row["ou_id"]),
			ProjectID: columnString(row["project_id"]),
			Name:      columnString(row["name"]),
			Format:    columnString(row["format"]),
			VCT:       columnString(row["vct"]),
		})
	}
	return summaries, nil
}

// marshalConfiguration serializes the claims and display to JSON columns.
func marshalConfiguration(dto CredentialConfigurationDTO) (claims, display interface{}, err error) {
	if len(dto.Claims) > 0 {
		b, mErr := json.Marshal(dto.Claims)
		if mErr != nil {
			return nil, nil, fmt.Errorf("failed to marshal claims: %w", mErr)
		}
		claims = string(b)
	}
	if dto.Display != nil {
		b, mErr := json.Marshal(dto.Display)
		if mErr != nil {
			return nil, nil, fmt.Errorf("failed to marshal display: %w", mErr)
		}
		display = string(b)
	}
	return claims, display, nil
}

// nullableString stores an empty string as NULL.
func nullableString(value string) interface{} {
	if value == "" {
		return nil
	}
	return value
}

// nullableInt maps an optional int to its SQL value, preserving NULL.
func nullableInt(v *int) interface{} {
	if v == nil {
		return nil
	}
	return *v
}

// buildConfigurationDTOFromRow reconstructs a DTO from a result row.
func buildConfigurationDTOFromRow(row map[string]interface{}) (*CredentialConfigurationDTO, error) {
	dto := &CredentialConfigurationDTO{
		ID:          columnString(row["id"]),
		Handle:      columnString(row["handle"]),
		OUID:        columnString(row["ou_id"]),
		ProjectID:   columnString(row["project_id"]),
		Name:        columnString(row["name"]),
		Description: columnString(row["description"]),
		Format:      columnString(row["format"]),
		VCT:         columnString(row["vct"]),
	}
	if claimsBytes := columnBytes(row["claims"]); len(claimsBytes) > 0 {
		if err := json.Unmarshal(claimsBytes, &dto.Claims); err != nil {
			return nil, fmt.Errorf("failed to unmarshal claims: %w", err)
		}
	}
	if displayBytes := columnBytes(row["display"]); len(displayBytes) > 0 {
		var d CredentialDisplay
		if err := json.Unmarshal(displayBytes, &d); err != nil {
			return nil, fmt.Errorf("failed to unmarshal display: %w", err)
		}
		dto.Display = &d
	}
	dto.ValiditySeconds = columnNullableInt(row["validity_seconds"])
	txCode := columnString(row["tx_code"])
	dto.TxCode = &txCode
	// A value that is not a boolean allows pre-authorized offers, as the column default does.
	allowed, ok := sysutils.ToBool(row["pre_authorized_enabled"])
	if !ok {
		allowed = true
	}
	dto.PreAuthorizedEnabled = &allowed
	return dto, nil
}

// columnNullableInt coerces a result-row value to an optional int, tolerating the
// int64/[]byte/string representations returned by the supported drivers.
func columnNullableInt(v interface{}) *int {
	switch t := v.(type) {
	case nil:
		return nil
	case int64:
		i := int(t)
		return &i
	case int:
		return &t
	default:
		return nil
	}
}

// columnString coerces a result-row value to a string, tolerating string/[]byte.
func columnString(v interface{}) string {
	switch t := v.(type) {
	case string:
		return t
	case []byte:
		return string(t)
	default:
		return ""
	}
}

// columnBytes coerces a result-row value to bytes, tolerating []byte/string.
func columnBytes(v interface{}) []byte {
	switch t := v.(type) {
	case []byte:
		return t
	case string:
		return []byte(t)
	default:
		return nil
	}
}

// configurationArgs lists the values of a configuration in the order of the insert and update queries, which
// share it, ending with the deployment the configuration belongs to.
func configurationArgs(
	dto CredentialConfigurationDTO, claimsJSON, displayJSON, deploymentID interface{},
) []interface{} {
	return []interface{}{
		dto.ID, dto.Handle, dto.OUID, dto.Name, dto.Description, dto.Format, dto.VCT, claimsJSON, displayJSON,
		nullableInt(dto.ValiditySeconds), nullableString(dto.ProjectID), dto.TxCodeSetting(),
		dto.PreAuthorizedAllowed(), deploymentID,
	}
}
