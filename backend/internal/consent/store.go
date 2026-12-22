// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package consent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	dbmodel "github.com/thunder-id/thunderid/internal/system/database/model"
	"github.com/thunder-id/thunderid/internal/system/database/provider"
	"github.com/thunder-id/thunderid/internal/system/deployment"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// consentStoreInterface defines the persistence operations for consent records.
type consentStoreInterface interface {
	CreateConsent(ctx context.Context, consent *Consent) error
	GetConsent(ctx context.Context, id string) (*Consent, error)
	UpdateConsent(ctx context.Context, consent *Consent) error
	SearchConsents(ctx context.Context, filters ConsentFilter) ([]*Consent, error)
	DeleteConsentsByEntity(ctx context.Context, entityID string) (int64, error)
}

// consentStore is the default database-backed implementation of consentStoreInterface.
type consentStore struct {
	dbProvider provider.DBProviderInterface
}

// scope returns the deployment id this request acts for. The id is put on the context at the
// edge, so a request scopes by what it names; a context that never passed through the edge,
// such as a start-up task or a background job, falls back to the configured identifier.
func (s *consentStore) scope(ctx context.Context) string {
	return deployment.Resolve(ctx)
}

// newConsentStore creates a new consentStore along with a transactioner that callers can use to
// wrap the multi-table create and update operations in a single database transaction. Consent
// records are long-lived persistent state, so they are persisted to the runtime persistent datasource.
func newConsentStore() (consentStoreInterface, providers.Transactioner, error) {
	dbProvider := provider.GetDBProvider()

	transactioner, err := dbProvider.GetRuntimePersistentDBTransactioner()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get transactioner: %w", err)
	}

	return &consentStore{
		dbProvider: dbProvider,
	}, transactioner, nil
}

// CreateConsent persists a consent record and its authorization records.
func (s *consentStore) CreateConsent(ctx context.Context, consent *Consent) error {
	dbClient, err := s.dbProvider.GetRuntimePersistentDBClient()
	if err != nil {
		return fmt.Errorf("failed to get database client: %w", err)
	}

	purposes, err := marshalPurposes(consent.Purposes)
	if err != nil {
		return err
	}
	properties, err := marshalProperties(consent.Properties)
	if err != nil {
		return err
	}

	now := time.Now().UTC()
	_, err = dbClient.ExecuteContext(
		ctx,
		QueryCreateConsent,
		consent.ID,
		consent.GroupID,
		string(consent.Status),
		unixToNullableTime(consent.ValidityTime),
		purposes,
		properties,
		s.scope(ctx),
		now,
		now,
	)
	if err != nil {
		return fmt.Errorf("failed to create consent: %w", err)
	}

	return s.insertAuthorizations(ctx, dbClient, consent.ID, consent.Authorizations)
}

// GetConsent retrieves a consent record and its authorization records by id.
func (s *consentStore) GetConsent(ctx context.Context, id string) (*Consent, error) {
	dbClient, err := s.dbProvider.GetRuntimePersistentDBClient()
	if err != nil {
		return nil, fmt.Errorf("failed to get database client: %w", err)
	}

	results, err := dbClient.QueryContext(ctx, QueryGetConsentByID, id, s.scope(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to execute query: %w", err)
	}

	if len(results) == 0 {
		return nil, errConsentNotFound
	}

	consent, err := buildConsentFromResultRow(results[0])
	if err != nil {
		return nil, err
	}

	authorizationsByConsent, err := s.getAuthorizations(ctx, dbClient, []string{consent.ID})
	if err != nil {
		return nil, err
	}
	consent.Authorizations = authorizationsByConsent[consent.ID]

	return consent, nil
}

// UpdateConsent updates an existing consent record and replaces its authorization records.
func (s *consentStore) UpdateConsent(ctx context.Context, consent *Consent) error {
	dbClient, err := s.dbProvider.GetRuntimePersistentDBClient()
	if err != nil {
		return fmt.Errorf("failed to get database client: %w", err)
	}

	purposes, err := marshalPurposes(consent.Purposes)
	if err != nil {
		return err
	}
	properties, err := marshalProperties(consent.Properties)
	if err != nil {
		return err
	}

	rowsAffected, err := dbClient.ExecuteContext(
		ctx,
		QueryUpdateConsent,
		consent.ID,
		string(consent.Status),
		unixToNullableTime(consent.ValidityTime),
		purposes,
		properties,
		time.Now().UTC(),
		s.scope(ctx),
	)
	if err != nil {
		return fmt.Errorf("failed to update consent: %w", err)
	}

	if rowsAffected == 0 {
		return errConsentNotFound
	}

	if _, err := dbClient.ExecuteContext(
		ctx, QueryDeleteConsentAuthorizations, consent.ID, s.scope(ctx)); err != nil {
		return fmt.Errorf("failed to delete consent authorizations: %w", err)
	}

	return s.insertAuthorizations(ctx, dbClient, consent.ID, consent.Authorizations)
}

// SearchConsents retrieves consent records matching the given filters, each with its authorizations.
func (s *consentStore) SearchConsents(ctx context.Context, filters ConsentFilter) ([]*Consent, error) {
	dbClient, err := s.dbProvider.GetRuntimePersistentDBClient()
	if err != nil {
		return nil, fmt.Errorf("failed to get database client: %w", err)
	}

	query, args := buildSearchConsentsQuery(filters, s.scope(ctx))
	results, err := dbClient.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to execute search query: %w", err)
	}

	consents := make([]*Consent, 0, len(results))
	consentIDs := make([]string, 0, len(results))
	for _, row := range results {
		consent, err := buildConsentFromResultRow(row)
		if err != nil {
			return nil, err
		}
		consents = append(consents, consent)
		consentIDs = append(consentIDs, consent.ID)
	}

	if len(consents) == 0 {
		return consents, nil
	}

	authorizationsByConsent, err := s.getAuthorizations(ctx, dbClient, consentIDs)
	if err != nil {
		return nil, err
	}
	for _, consent := range consents {
		consent.Authorizations = authorizationsByConsent[consent.ID]
	}

	return consents, nil
}

// DeleteConsentsByEntity deletes the consent records given to an entity and those it authorized. A record that
// others also authorized is kept without the entity's authorization. It returns how many records and
// authorizations on kept records were deleted.
func (s *consentStore) DeleteConsentsByEntity(ctx context.Context, entityID string) (int64, error) {
	dbClient, err := s.dbProvider.GetRuntimePersistentDBClient()
	if err != nil {
		return 0, fmt.Errorf("failed to get database client: %w", err)
	}

	var deleted int64
	for _, query := range []dbmodel.DBQuery{
		queryDeleteConsentsByGroup, queryDeleteConsentsByUser, queryDeleteConsentAuthorizationsByUser,
	} {
		count, err := dbClient.ExecuteContext(ctx, query, entityID, s.scope(ctx))
		if err != nil {
			return 0, fmt.Errorf("failed to delete the consents of the entity with query %s: %w", query.ID, err)
		}
		deleted += count
	}

	return deleted, nil
}

func (s *consentStore) insertAuthorizations(
	ctx context.Context, dbClient provider.DBClientInterface, consentID string,
	authorizations []ConsentAuthorization,
) error {
	if len(authorizations) == 0 {
		return nil
	}

	query, args := buildInsertConsentAuthorizationsQuery(consentID, authorizations, s.scope(ctx))
	if _, err := dbClient.ExecuteContext(ctx, query, args...); err != nil {
		return fmt.Errorf("failed to create consent authorizations: %w", err)
	}
	return nil
}

// getAuthorizations retrieves the authorization records for the given consent IDs in a single query,
// grouped by consent ID.
func (s *consentStore) getAuthorizations(
	ctx context.Context, dbClient provider.DBClientInterface, consentIDs []string,
) (map[string][]ConsentAuthorization, error) {
	query, args := buildGetConsentAuthorizationsQuery(consentIDs, s.scope(ctx))
	results, err := dbClient.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to get consent authorizations: %w", err)
	}

	authorizationsByConsent := make(map[string][]ConsentAuthorization)
	for _, row := range results {
		consentID, err := parseStringColumn(row, "consent_id")
		if err != nil {
			return nil, err
		}
		authorization, err := buildAuthorizationFromResultRow(row)
		if err != nil {
			return nil, err
		}
		authorizationsByConsent[consentID] = append(authorizationsByConsent[consentID], authorization)
	}

	return authorizationsByConsent, nil
}

// buildConsentFromResultRow constructs a Consent (without authorizations) from a database result row.
func buildConsentFromResultRow(row map[string]interface{}) (*Consent, error) {
	id, err := parseStringColumn(row, "id")
	if err != nil {
		return nil, err
	}
	groupID, err := parseStringColumn(row, "group_id")
	if err != nil {
		return nil, err
	}
	status, err := parseStringColumn(row, "status")
	if err != nil {
		return nil, err
	}

	validityTime, err := parseUnixColumn(row, "validity_time")
	if err != nil {
		return nil, err
	}

	purposes, err := unmarshalPurposes(row["purposes"])
	if err != nil {
		return nil, err
	}

	return &Consent{
		ID:           id,
		GroupID:      groupID,
		Status:       ConsentStatus(status),
		ValidityTime: validityTime,
		Purposes:     purposes,
		Properties:   unmarshalProperties(row["properties"]),
	}, nil
}

// buildAuthorizationFromResultRow constructs a ConsentAuthorization from a database result row.
func buildAuthorizationFromResultRow(row map[string]interface{}) (ConsentAuthorization, error) {
	id, err := parseStringColumn(row, "id")
	if err != nil {
		return ConsentAuthorization{}, err
	}
	userID, err := parseStringColumn(row, "user_id")
	if err != nil {
		return ConsentAuthorization{}, err
	}
	authorizationType, err := parseStringColumn(row, "type")
	if err != nil {
		return ConsentAuthorization{}, err
	}
	status, err := parseStringColumn(row, "status")
	if err != nil {
		return ConsentAuthorization{}, err
	}

	updatedTime, err := parseUnixColumn(row, "updated_time")
	if err != nil {
		return ConsentAuthorization{}, err
	}

	return ConsentAuthorization{
		ID:          id,
		UserID:      userID,
		Type:        ConsentAuthorizationType(authorizationType),
		Status:      ConsentAuthorizationStatus(status),
		UpdatedTime: updatedTime,
	}, nil
}

// marshalPurposes serializes the per-element approval decisions for storage in the PURPOSES column.
func marshalPurposes(purposes []ConsentPurposeItem) (string, error) {
	data, err := json.Marshal(purposes)
	if err != nil {
		return "", fmt.Errorf("failed to marshal consent purposes: %w", err)
	}
	return string(data), nil
}

// unmarshalPurposes deserializes the PURPOSES column value into the consent purpose items.
func unmarshalPurposes(value interface{}) ([]ConsentPurposeItem, error) {
	var raw string
	switch v := value.(type) {
	case nil:
		return nil, nil
	case string:
		raw = v
	case []byte:
		raw = string(v)
	default:
		return nil, fmt.Errorf("failed to parse purposes as string")
	}

	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}

	var purposes []ConsentPurposeItem
	if err := json.Unmarshal([]byte(raw), &purposes); err != nil {
		return nil, fmt.Errorf("failed to unmarshal consent purposes: %w", err)
	}

	return purposes, nil
}

// marshalProperties encodes the properties for the PROPERTIES column, or NULL when none is set.
func marshalProperties(properties ConsentProperties) (interface{}, error) {
	if properties == (ConsentProperties{}) {
		return nil, nil
	}
	data, err := json.Marshal(properties)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal consent properties: %w", err)
	}
	return string(data), nil
}

// unmarshalProperties decodes the PROPERTIES column. NULL, from a consent recorded before the column existed,
// and a value that cannot be read both decode to empty properties: they are kept for audit only, so they must
// not stop the consent from being used.
func unmarshalProperties(value interface{}) ConsentProperties {
	var raw string
	switch v := value.(type) {
	case string:
		raw = v
	case []byte:
		raw = string(v)
	}

	var properties ConsentProperties
	if strings.TrimSpace(raw) == "" {
		return properties
	}
	if err := json.Unmarshal([]byte(raw), &properties); err != nil {
		return ConsentProperties{}
	}
	return properties
}

// parseStringColumn extracts a string column value from a database result row.
func parseStringColumn(row map[string]interface{}, column string) (string, error) {
	value, ok := row[column].(string)
	if !ok {
		return "", fmt.Errorf("failed to parse %s as string", column)
	}
	return value, nil
}

// parseUnixColumn extracts a nullable DATETIME column and returns it as a Unix timestamp.
// A NULL column value yields a zero timestamp.
func parseUnixColumn(row map[string]interface{}, column string) (int64, error) {
	value, exists := row[column]
	if !exists || value == nil {
		return 0, nil
	}

	t, err := sysutils.ParseDBTimeField(value, column)
	if err != nil {
		return 0, err
	}
	return t.Unix(), nil
}

// unixToNullableTime converts a Unix timestamp into a value suitable for a nullable DATETIME column,
// returning nil for a zero timestamp so the column stores NULL.
func unixToNullableTime(sec int64) interface{} {
	if sec == 0 {
		return nil
	}
	return time.Unix(sec, 0).UTC()
}
