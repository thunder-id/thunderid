// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package presentation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	dbmodel "github.com/thunder-id/thunderid/internal/system/database/model"
	"github.com/thunder-id/thunderid/internal/system/database/provider"
	"github.com/thunder-id/thunderid/internal/system/deployment"
)

// ErrNotFound is the store-level not-found sentinel.
var ErrNotFound = errors.New("openid4vp: presentation definition not found")

// claimsBlob is the JSON shape of the CLAIMS column.
type claimsBlob struct {
	Requested []string            `json:"requested,omitempty"`
	Mandatory []string            `json:"mandatory,omitempty"`
	Optional  []string            `json:"optional,omitempty"`
	Values    map[string][]string `json:"values,omitempty"`
}

// definitionStoreInterface persists managed presentation definitions in configdb.
type definitionStoreInterface interface {
	CreatePresentationDefinition(ctx context.Context, dto PresentationDefinitionDTO) error
	GetPresentationDefinitionByID(ctx context.Context, id string) (*PresentationDefinitionDTO, error)
	GetPresentationDefinitionByHandle(ctx context.Context, handle string) (*PresentationDefinitionDTO, error)
	ListPresentationDefinitions(ctx context.Context) ([]PresentationDefinitionDTO, error)
	ListPresentationDefinitionSummaries(ctx context.Context) ([]PresentationDefinitionList, error)
	ListPresentationDefinitionSummariesOutsideProjects(ctx context.Context) ([]PresentationDefinitionList, error)
	ListPresentationDefinitionSummariesByOUID(ctx context.Context, ouID string) ([]PresentationDefinitionList, error)
	ListPresentationDefinitionSummariesByProject(
		ctx context.Context, projectID string) ([]PresentationDefinitionList, error)
	CountPresentationDefinitionsByProject(ctx context.Context, projectID string) (int, error)
	ListPresentationDefinitionSummariesByTrustedIssuer(
		ctx context.Context, issuerID string) ([]PresentationDefinitionList, error)
	UpdatePresentationDefinition(ctx context.Context, dto PresentationDefinitionDTO) error
	DeletePresentationDefinition(ctx context.Context, id string) error
	IsPresentationDefinitionDeclarative(ctx context.Context, id string) (bool, error)
}

type definitionStore struct {
	dbProvider provider.DBProviderInterface
}

// newDefinitionStore returns a configdb-backed presentation-definition store.
func newDefinitionStore() definitionStoreInterface {
	return &definitionStore{
		dbProvider: provider.GetDBProvider(),
	}
}

// scope returns the deployment id this request acts for, falling back to the configured
// identifier for a context that never passed through the edge.
func (s *definitionStore) scope(ctx context.Context) string {
	return deployment.Resolve(ctx)
}

// CreatePresentationDefinition inserts a new presentation definition into the config database.
func (s *definitionStore) CreatePresentationDefinition(ctx context.Context, dto PresentationDefinitionDTO) error {
	dbClient, err := s.dbProvider.GetConfigDBClient()
	if err != nil {
		return fmt.Errorf("failed to get database client: %w", err)
	}
	claimsJSON, err := marshalClaims(dto)
	if err != nil {
		return err
	}
	issuersJSON, err := marshalTrustedIssuers(dto.TrustedIssuers)
	if err != nil {
		return err
	}
	_, err = dbClient.ExecuteContext(ctx, queryCreateDefinition,
		dto.ID, dto.Handle, dto.OUID, dto.Name, dto.Description, dto.VCT, dto.Format, claimsJSON,
		issuersJSON, nullableString(dto.ProjectID), s.scope(ctx))
	if err != nil {
		return fmt.Errorf("failed to create presentation definition: %w", err)
	}
	return nil
}

// GetPresentationDefinitionByID returns the presentation definition matching the given ID.
func (s *definitionStore) GetPresentationDefinitionByID(
	ctx context.Context, id string,
) (*PresentationDefinitionDTO, error) {
	return s.getOne(ctx, queryGetDefinitionByID, id)
}

// GetPresentationDefinitionByHandle returns the presentation definition matching the given handle.
func (s *definitionStore) GetPresentationDefinitionByHandle(
	ctx context.Context, handle string,
) (*PresentationDefinitionDTO, error) {
	return s.getOne(ctx, queryGetDefinitionByHandle, handle)
}

// getOne runs the given single-row query with the identifier and returns the resulting definition, or ErrNotFound.
func (s *definitionStore) getOne(
	ctx context.Context, query dbmodel.DBQuery, identifier string,
) (*PresentationDefinitionDTO, error) {
	dbClient, err := s.dbProvider.GetConfigDBClient()
	if err != nil {
		return nil, fmt.Errorf("failed to get database client: %w", err)
	}
	results, err := dbClient.QueryContext(ctx, query, identifier, s.scope(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to query presentation definition: %w", err)
	}
	if len(results) == 0 {
		return nil, ErrNotFound
	}
	return buildDefinitionDTOFromRow(results[0])
}

// ListPresentationDefinitions returns all presentation definitions stored in the config database.
func (s *definitionStore) ListPresentationDefinitions(ctx context.Context) ([]PresentationDefinitionDTO, error) {
	dbClient, err := s.dbProvider.GetConfigDBClient()
	if err != nil {
		return nil, fmt.Errorf("failed to get database client: %w", err)
	}
	results, err := dbClient.QueryContext(ctx, queryListDefinitions, s.scope(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to list presentation definitions: %w", err)
	}
	defs := make([]PresentationDefinitionDTO, 0, len(results))
	for _, row := range results {
		dto, err := buildDefinitionDTOFromRow(row)
		if err != nil {
			return nil, err
		}
		defs = append(defs, *dto)
	}
	return defs, nil
}

// ListPresentationDefinitionSummaries returns summary rows for all presentation definitions in the config database.
func (s *definitionStore) ListPresentationDefinitionSummaries(
	ctx context.Context,
) ([]PresentationDefinitionList, error) {
	return s.listSummaries(ctx, queryListDefinitionSummaries, s.scope(ctx))
}

// ListPresentationDefinitionSummariesOutsideProjects returns summary rows for the presentation definitions that
// belong to no project in the config database.
func (s *definitionStore) ListPresentationDefinitionSummariesOutsideProjects(
	ctx context.Context,
) ([]PresentationDefinitionList, error) {
	return s.listSummaries(ctx, queryListDefinitionSummariesOutsideProjects, s.scope(ctx))
}

// ListPresentationDefinitionSummariesByOUID returns summary rows for the presentation definitions an
// organization unit owns in the config database.
func (s *definitionStore) ListPresentationDefinitionSummariesByOUID(
	ctx context.Context, ouID string,
) ([]PresentationDefinitionList, error) {
	return s.listSummaries(ctx, queryListDefinitionSummariesByOUID, ouID, s.scope(ctx))
}

// ListPresentationDefinitionSummariesByProject returns summary rows for the presentation definitions of a
// project in the config database.
func (s *definitionStore) ListPresentationDefinitionSummariesByProject(
	ctx context.Context, projectID string,
) ([]PresentationDefinitionList, error) {
	return s.listSummaries(ctx, queryListDefinitionSummariesByProject, projectID, s.scope(ctx))
}

// ListPresentationDefinitionSummariesByTrustedIssuer returns summary rows for the presentation definitions that
// trust a credential issuer connection in the config database.
func (s *definitionStore) ListPresentationDefinitionSummariesByTrustedIssuer(
	ctx context.Context, issuerID string,
) ([]PresentationDefinitionList, error) {
	return s.listSummaries(ctx, queryListDefinitionSummariesByTrustedIssuer, issuerID, s.scope(ctx))
}

// CountPresentationDefinitionsByProject returns the number of presentation definitions of a project in the config
// database.
func (s *definitionStore) CountPresentationDefinitionsByProject(ctx context.Context, projectID string) (int, error) {
	dbClient, err := s.dbProvider.GetConfigDBClient()
	if err != nil {
		return 0, fmt.Errorf("failed to get database client: %w", err)
	}
	results, err := dbClient.QueryContext(ctx, queryCountDefinitionsByProject, projectID, s.scope(ctx))
	if err != nil {
		return 0, fmt.Errorf("failed to count the presentation definitions of a project: %w", err)
	}
	if len(results) == 0 {
		return 0, fmt.Errorf("no result from the count of the presentation definitions of a project")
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

// UpdatePresentationDefinition persists changes to an existing presentation definition in the config database.
func (s *definitionStore) UpdatePresentationDefinition(ctx context.Context, dto PresentationDefinitionDTO) error {
	dbClient, err := s.dbProvider.GetConfigDBClient()
	if err != nil {
		return fmt.Errorf("failed to get database client: %w", err)
	}
	claimsJSON, err := marshalClaims(dto)
	if err != nil {
		return err
	}
	issuersJSON, err := marshalTrustedIssuers(dto.TrustedIssuers)
	if err != nil {
		return err
	}
	_, err = dbClient.ExecuteContext(ctx, queryUpdateDefinition,
		dto.ID, dto.Handle, dto.OUID, dto.Name, dto.Description, dto.VCT, dto.Format, claimsJSON,
		issuersJSON, nullableString(dto.ProjectID), s.scope(ctx))
	if err != nil {
		return fmt.Errorf("failed to update presentation definition: %w", err)
	}
	return nil
}

// DeletePresentationDefinition removes the presentation definition with the given ID from the config database.
func (s *definitionStore) DeletePresentationDefinition(ctx context.Context, id string) error {
	dbClient, err := s.dbProvider.GetConfigDBClient()
	if err != nil {
		return fmt.Errorf("failed to get database client: %w", err)
	}
	if _, err := dbClient.ExecuteContext(ctx, queryDeleteDefinition, id, s.scope(ctx)); err != nil {
		return fmt.Errorf("failed to delete presentation definition: %w", err)
	}
	return nil
}

// IsDeclarative reports whether the presentation definition is file-based.
// The database store only holds mutable resources, so this always returns false.
func (s *definitionStore) IsPresentationDefinitionDeclarative(_ context.Context, _ string) (bool, error) {
	return false, nil
}

// listSummaries runs a summary list query and maps its rows.
func (s *definitionStore) listSummaries(
	ctx context.Context, query dbmodel.DBQuery, args ...any,
) ([]PresentationDefinitionList, error) {
	dbClient, err := s.dbProvider.GetConfigDBClient()
	if err != nil {
		return nil, fmt.Errorf("failed to get database client: %w", err)
	}
	results, err := dbClient.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to list presentation definition summaries: %w", err)
	}
	summaries := make([]PresentationDefinitionList, 0, len(results))
	for _, row := range results {
		summaries = append(summaries, PresentationDefinitionList{
			ID:        columnString(row["id"]),
			Handle:    columnString(row["handle"]),
			OUID:      columnString(row["ou_id"]),
			ProjectID: columnString(row["project_id"]),
			Name:      columnString(row["name"]),
			VCT:       columnString(row["vct"]),
			Format:    columnString(row["format"]),
		})
	}
	return summaries, nil
}

// marshalClaims serializes the claim sets to the CLAIMS JSON column.
func marshalClaims(dto PresentationDefinitionDTO) (string, error) {
	claimsBytes, err := json.Marshal(claimsBlob{
		Requested: dto.RequestedClaims,
		Mandatory: dto.MandatoryClaims,
		Optional:  dto.OptionalClaims,
		Values:    dto.ClaimValues,
	})
	if err != nil {
		return "", fmt.Errorf("failed to marshal claims: %w", err)
	}
	return string(claimsBytes), nil
}

// marshalTrustedIssuers serializes the trusted issuer IDs to a JSON array of strings, returning nil
// (SQL NULL) when none are configured. The TRUSTED_AUTHORITIES column holds them.
func marshalTrustedIssuers(issuers []string) (interface{}, error) {
	if len(issuers) == 0 {
		return nil, nil
	}
	b, err := json.Marshal(issuers)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal trusted issuers: %w", err)
	}
	return string(b), nil
}

// nullableString stores an empty string as NULL.
func nullableString(value string) interface{} {
	if value == "" {
		return nil
	}
	return value
}

// buildDefinitionDTOFromRow reconstructs a DTO from a result row.
func buildDefinitionDTOFromRow(row map[string]interface{}) (*PresentationDefinitionDTO, error) {
	dto := &PresentationDefinitionDTO{
		ID:          columnString(row["id"]),
		Handle:      columnString(row["handle"]),
		OUID:        columnString(row["ou_id"]),
		ProjectID:   columnString(row["project_id"]),
		Name:        columnString(row["name"]),
		Description: columnString(row["description"]),
		VCT:         columnString(row["vct"]),
		Format:      columnString(row["format"]),
	}
	if claimsBytes := columnBytes(row["claims"]); len(claimsBytes) > 0 {
		var cb claimsBlob
		if err := json.Unmarshal(claimsBytes, &cb); err != nil {
			return nil, fmt.Errorf("failed to unmarshal claims: %w", err)
		}
		dto.RequestedClaims = cb.Requested
		dto.MandatoryClaims = cb.Mandatory
		dto.OptionalClaims = cb.Optional
		dto.ClaimValues = cb.Values
	}
	if issuersBytes := columnBytes(row["trusted_authorities"]); len(issuersBytes) > 0 {
		// A row written before issuers became connections holds either certificate objects, which do not
		// decode as strings and read as no issuers, or trust anchor names, which read as issuer IDs that
		// name no connection. Either way the definition refuses requests until it references connections.
		var issuers []string
		if err := json.Unmarshal(issuersBytes, &issuers); err == nil {
			dto.TrustedIssuers = issuers
		}
	}
	return dto, nil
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
