// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package inboundclient

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	inboundmodel "github.com/thunder-id/thunderid/internal/inboundclient/model"
	dbmodel "github.com/thunder-id/thunderid/internal/system/database/model"
	"github.com/thunder-id/thunderid/internal/system/database/provider"
	"github.com/thunder-id/thunderid/internal/system/deployment"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/resourcedependency"
	"github.com/thunder-id/thunderid/internal/system/utils"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// inboundClientJSONBlob is the internal structure for marshaling/unmarshaling the
// PROPERTIES column.
type inboundClientJSONBlob struct {
	Assertion             *inboundmodel.AssertionConfig    `json:"assertion,omitempty"`
	LoginConsent          *inboundmodel.LoginConsentConfig `json:"loginConsent,omitempty"`
	AllowedUserTypes      []string                         `json:"allowedUserTypes,omitempty"`
	AllowedAgentTypes     []string                         `json:"allowedAgentTypes,omitempty"`
	SubjectAttribute      map[string]string                `json:"subjectAttribute,omitempty"`
	PasskeyAllowedOrigins []string                         `json:"passkeyAllowedOrigins,omitempty"`
	Attestation           *providers.AttestationConfig     `json:"attestation,omitempty"`
	Properties            map[string]interface{}           `json:"properties,omitempty"`
}

// inboundClientStoreInterface defines persistence operations for inbound clients.
// All operations are keyed by entity ID so the same store serves applications, agents, and
// any future principal category. OAuth methods accept typed OAuthProfile; the store
// handles JSON marshaling internally so callers never need to know the wire format.
type inboundClientStoreInterface interface {
	CreateInboundClient(ctx context.Context, client providers.InboundClient) error
	CreateOAuthProfile(ctx context.Context, entityID string, oauthProfile *providers.OAuthProfile) error
	GetInboundClientByEntityID(ctx context.Context, entityID string) (*providers.InboundClient, error)
	GetOAuthProfileByEntityID(ctx context.Context, entityID string) (*providers.OAuthProfile, error)
	GetInboundClientList(ctx context.Context, limit int) ([]providers.InboundClient, error)
	GetInboundClientsByEntityIDs(ctx context.Context, entityIDs []string) ([]providers.InboundClient, error)
	GetEntityIDsByReference(ctx context.Context, refType, refID string, limit, offset int) ([]string, int, error)
	GetTotalInboundClientCount(ctx context.Context) (int, error)
	UpdateInboundClient(ctx context.Context, client providers.InboundClient) error
	UpdateOAuthProfile(ctx context.Context, entityID string, oauthProfile *providers.OAuthProfile) error
	DeleteInboundClient(ctx context.Context, entityID string) error
	DeleteOAuthProfile(ctx context.Context, entityID string) error
	InboundClientExists(ctx context.Context, entityID string) (bool, error)
	// IsDeclarative reports whether the inbound client with the given entity ID is sourced
	// from a declarative (YAML) resource and therefore immutable. DB-backed stores always
	// return false; file-based stores return true when the inbound client exists in their
	// in-memory set.
	IsDeclarative(ctx context.Context, entityID string) bool
}

// store implements inboundClientStoreInterface using the configured config database.
type store struct {
	dbProvider provider.DBProviderInterface
}

// getDBProvider is a package-level indirection to allow test override.
var getDBProvider = provider.GetDBProvider

// newStore returns a database-backed inbound client store along with its transactioner.
func newStore() (inboundClientStoreInterface, providers.Transactioner, error) {
	dbProvider := getDBProvider()
	client, err := dbProvider.GetConfigDBClient()
	if err != nil {
		return nil, nil, err
	}

	transactioner, err := dbProvider.GetConfigDBTransactioner()
	if err != nil {
		return nil, nil, err
	}

	// Table verification runs at start-up, outside any request, so this resolves to the configured
	// identifier.
	deploymentID := deployment.Resolve(context.Background())
	if _, err := client.QueryContext(context.Background(), queryGetInboundClientCount, deploymentID); err != nil {
		return nil, nil, fmt.Errorf("failed to verify inbound client table: %w", err)
	}

	return &store{
		dbProvider: dbProvider,
	}, transactioner, nil
}

// marshalInboundClient marshals the JSON fields of an InboundClient and returns the prepared
// values ready for a SQL statement.
func marshalInboundClient(c inboundmodel.InboundClient) (
	propertiesBytes interface{},
	isRegistrationEnabledStr string,
	isRecoveryEnabledStr string,
	deviceGrantFlowID, cibaFlowID, recoveryFlowID, signOutFlowID, registrationFlowID, themeID, layoutID interface{},
	err error,
) {
	blob := inboundClientJSONBlob{
		Assertion:             c.Assertion,
		LoginConsent:          c.LoginConsent,
		AllowedUserTypes:      c.AllowedUserTypes,
		AllowedAgentTypes:     c.AllowedAgentTypes,
		SubjectAttribute:      c.SubjectAttribute,
		PasskeyAllowedOrigins: c.PasskeyAllowedOrigins,
		Attestation:           c.Attestation,
		Properties:            c.Properties,
	}
	propertiesBytes, err = marshalNullableJSON(blob)
	if err != nil {
		return nil, "", "", nil, nil, nil, nil, nil, nil, nil, fmt.Errorf("failed to marshal properties: %w", err)
	}

	isRegistrationEnabledStr = utils.BoolToNumString(c.IsRegistrationFlowEnabled)
	isRecoveryEnabledStr = utils.BoolToNumString(c.IsRecoveryFlowEnabled)

	if c.DeviceGrantFlowID != "" {
		deviceGrantFlowID = c.DeviceGrantFlowID
	}
	if c.CIBAFlowID != "" {
		cibaFlowID = c.CIBAFlowID
	}
	if c.RecoveryFlowID != "" {
		recoveryFlowID = c.RecoveryFlowID
	}
	if c.SignOutFlowID != "" {
		signOutFlowID = c.SignOutFlowID
	}
	if c.RegistrationFlowID != "" {
		registrationFlowID = c.RegistrationFlowID
	}
	if c.ThemeID != "" {
		themeID = c.ThemeID
	}
	if c.LayoutID != "" {
		layoutID = c.LayoutID
	}

	return propertiesBytes, isRegistrationEnabledStr, isRecoveryEnabledStr,
		deviceGrantFlowID, cibaFlowID, recoveryFlowID, signOutFlowID, registrationFlowID, themeID, layoutID, nil
}

// scope returns the deployment id this request acts for, falling back to the configured
// identifier for a context that never passed through the edge.
func (st *store) scope(ctx context.Context) string {
	return deployment.Resolve(ctx)
}

// CreateInboundClient creates a new inbound client entry.
func (st *store) CreateInboundClient(ctx context.Context, client inboundmodel.InboundClient) error {
	dbClient, err := st.dbProvider.GetConfigDBClient()
	if err != nil {
		return fmt.Errorf("failed to get database client: %w", err)
	}

	propsBytes, isRegEnabledStr, isRecoveryEnabledStr, deviceGrantFlowID, cibaFlowID, recoveryFlowID,
		signOutFlowID, registrationFlowID, themeID, layoutID, marshalErr :=
		marshalInboundClient(client)
	if marshalErr != nil {
		return marshalErr
	}

	_, err = dbClient.ExecuteContext(ctx, queryCreateInboundClient,
		client.ID, client.AuthFlowID, deviceGrantFlowID, cibaFlowID, registrationFlowID, isRegEnabledStr,
		recoveryFlowID, isRecoveryEnabledStr, signOutFlowID,
		themeID, layoutID, propsBytes, st.scope(ctx))
	if err != nil {
		return fmt.Errorf("failed to insert inbound client: %w", err)
	}
	return nil
}

// CreateOAuthProfile creates a new OAuth inbound profile entry. The typed profile is
// marshaled to JSON internally.
func (st *store) CreateOAuthProfile(ctx context.Context, entityID string,
	oauthProfile *providers.OAuthProfile) error {
	dbClient, err := st.dbProvider.GetConfigDBClient()
	if err != nil {
		return fmt.Errorf("failed to get database client: %w", err)
	}

	profileJSON, err := marshalOAuthProfile(oauthProfile)
	if err != nil {
		return err
	}

	_, err = dbClient.ExecuteContext(ctx, queryCreateOAuthProfile, entityID, profileJSON, st.scope(ctx))
	if err != nil {
		return fmt.Errorf("failed to insert OAuth profile: %w", err)
	}
	return nil
}

// GetInboundClientByEntityID retrieves an inbound client by entity ID.
func (st *store) GetInboundClientByEntityID(ctx context.Context, entityID string) (*inboundmodel.InboundClient, error) {
	dbClient, err := st.dbProvider.GetConfigDBClient()
	if err != nil {
		return nil, fmt.Errorf("failed to get database client: %w", err)
	}

	results, err := dbClient.QueryContext(ctx, queryGetInboundClientByEntityID, entityID, st.scope(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to execute query: %w", err)
	}
	if len(results) == 0 {
		return nil, ErrInboundClientNotFound
	}
	return buildInboundClientFromRow(ctx, results[0])
}

// GetOAuthProfileByEntityID retrieves an OAuth profile by entity ID.
func (st *store) GetOAuthProfileByEntityID(ctx context.Context, entityID string) (*providers.OAuthProfile, error) {
	dbClient, err := st.dbProvider.GetConfigDBClient()
	if err != nil {
		return nil, fmt.Errorf("failed to get database client: %w", err)
	}

	results, err := dbClient.QueryContext(ctx, queryGetOAuthProfileByEntityID, entityID, st.scope(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to execute query: %w", err)
	}
	if len(results) == 0 {
		return nil, ErrInboundClientNotFound
	}
	return buildOAuthProfileFromRow(results[0])
}

// GetInboundClientList retrieves all inbound clients.
func (st *store) GetInboundClientList(ctx context.Context, limit int) ([]providers.InboundClient, error) {
	dbClient, err := st.dbProvider.GetConfigDBClient()
	if err != nil {
		return nil, fmt.Errorf("failed to get database client: %w", err)
	}

	results, err := dbClient.QueryContext(ctx, queryGetInboundClientList, st.scope(ctx), limit)
	if err != nil {
		return nil, fmt.Errorf("failed to execute query: %w", err)
	}

	clients := make([]inboundmodel.InboundClient, 0, len(results))
	for _, row := range results {
		c, err := buildInboundClientFromRow(ctx, row)
		if err != nil {
			return nil, fmt.Errorf("failed to build inbound client from result row: %w", err)
		}
		clients = append(clients, *c)
	}
	return clients, nil
}

// inboundClientIDBatchSize bounds the number of IDs in one IN clause so the query stays within
// the parameter limits of both database engines.
const inboundClientIDBatchSize = 100

// GetInboundClientsByEntityIDs retrieves the inbound clients for the given entity IDs, looking only
// at the requested rows instead of the whole deployment.
func (st *store) GetInboundClientsByEntityIDs(
	ctx context.Context, entityIDs []string,
) ([]providers.InboundClient, error) {
	if len(entityIDs) == 0 {
		return []providers.InboundClient{}, nil
	}

	dbClient, err := st.dbProvider.GetConfigDBClient()
	if err != nil {
		return nil, fmt.Errorf("failed to get database client: %w", err)
	}

	clients := make([]inboundmodel.InboundClient, 0, len(entityIDs))
	scope := st.scope(ctx)
	for start := 0; start < len(entityIDs); start += inboundClientIDBatchSize {
		end := min(start+inboundClientIDBatchSize, len(entityIDs))
		query, args, queryErr := buildGetInboundClientsByEntityIDsQuery(entityIDs[start:end], scope)
		if queryErr != nil {
			return nil, queryErr
		}
		results, queryExecErr := dbClient.QueryContext(ctx, query, args...)
		if queryExecErr != nil {
			return nil, fmt.Errorf("failed to execute query: %w", queryExecErr)
		}
		for _, row := range results {
			c, buildErr := buildInboundClientFromRow(ctx, row)
			if buildErr != nil {
				return nil, fmt.Errorf("failed to build inbound client from result row: %w", buildErr)
			}
			clients = append(clients, *c)
		}
	}
	return clients, nil
}

// buildGetInboundClientsByEntityIDsQuery builds the dialect-specific query listing the inbound
// clients of the given entity IDs. The deployment ID is the last argument.
func buildGetInboundClientsByEntityIDsQuery(
	entityIDs []string, deploymentID string,
) (dbmodel.DBQuery, []interface{}, error) {
	if len(entityIDs) == 0 {
		return dbmodel.DBQuery{}, nil, fmt.Errorf("entityIDs list cannot be empty")
	}

	args := make([]interface{}, len(entityIDs)+1)
	postgresPlaceholders := make([]string, len(entityIDs))
	sqlitePlaceholders := make([]string, len(entityIDs))
	for i, entityID := range entityIDs {
		postgresPlaceholders[i] = fmt.Sprintf("$%d", i+1)
		sqlitePlaceholders[i] = "?"
		args[i] = entityID
	}
	args[len(entityIDs)] = deploymentID

	postgresQuery := fmt.Sprintf(getInboundClientsByEntityIDsQueryTemplate,
		strings.Join(postgresPlaceholders, ", "), fmt.Sprintf("$%d", len(entityIDs)+1))
	sqliteQuery := fmt.Sprintf(getInboundClientsByEntityIDsQueryTemplate,
		strings.Join(sqlitePlaceholders, ", "), "?")

	return dbmodel.DBQuery{
		ID:            "ASQ-INBC_MGT-21",
		Query:         postgresQuery,
		PostgresQuery: postgresQuery,
		SQLiteQuery:   sqliteQuery,
	}, args, nil
}

// GetEntityIDsByReference retrieves paginated entity IDs for inbound clients referencing the resource
// identified by (refType, refID). Unknown reference types resolve to no usages, since an inbound client
// cannot reference a resource type it has no column for.
func (st *store) GetEntityIDsByReference(
	ctx context.Context, refType, refID string, limit, offset int) ([]string, int, error) {
	countQuery, listQuery, filterArgs, ok := referenceQueries(refType, refID, st.scope(ctx))
	if !ok {
		return []string{}, 0, nil
	}

	dbClient, err := st.dbProvider.GetConfigDBClient()
	if err != nil {
		return nil, 0, fmt.Errorf("failed to get database client: %w", err)
	}

	countResults, err := dbClient.QueryContext(ctx, countQuery, filterArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to execute count query: %w", err)
	}
	total := 0
	if len(countResults) > 0 {
		if v, ok := countResults[0]["total"].(int64); ok {
			total = int(v)
		}
	}

	results, err := dbClient.QueryContext(ctx, listQuery, append(filterArgs, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to execute query: %w", err)
	}

	ids := make([]string, 0, len(results))
	for _, row := range results {
		id, ok := row["entity_id"].(string)
		if !ok {
			return nil, 0, fmt.Errorf("entity_id field missing or invalid type")
		}
		ids = append(ids, id)
	}
	return ids, total, nil
}

// referenceQueries maps a reference resource type to its count/list queries and the leading filter
// arguments (the reference ID repeated per column slot, followed by the deployment ID). The boolean
// is false when the reference type is not tracked by the inbound-client store.
func referenceQueries(refType, refID, deploymentID string) (
	dbmodel.DBQuery, dbmodel.DBQuery, []interface{}, bool) {
	switch refType {
	case resourcedependency.ResourceTypeTheme:
		return queryGetEntityIDsByThemeIDCount, queryGetEntityIDsByThemeID,
			[]interface{}{refID, deploymentID}, true
	case resourcedependency.ResourceTypeLayout:
		return queryGetEntityIDsByLayoutIDCount, queryGetEntityIDsByLayoutID,
			[]interface{}{refID, deploymentID}, true
	case resourcedependency.ResourceTypeFlow:
		return queryGetEntityIDsByFlowIDCount, queryGetEntityIDsByFlowID,
			[]interface{}{refID, refID, refID, refID, refID, refID, deploymentID}, true
	case resourcedependency.ResourceTypeAgentType:
		return queryGetEntityIDsByAllowedAgentTypeCount, queryGetEntityIDsByAllowedAgentType,
			[]interface{}{refID, deploymentID}, true
	default:
		return dbmodel.DBQuery{}, dbmodel.DBQuery{}, nil, false
	}
}

// clientReferences reports whether the inbound client references the resource identified by
// (refType, refID). It mirrors referenceQueries for the in-memory (file-based) store.
func clientReferences(c *inboundmodel.InboundClient, refType, refID string) bool {
	switch refType {
	case resourcedependency.ResourceTypeTheme:
		return c.ThemeID == refID
	case resourcedependency.ResourceTypeLayout:
		return c.LayoutID == refID
	case resourcedependency.ResourceTypeFlow:
		return c.AuthFlowID == refID || c.DeviceGrantFlowID == refID || c.CIBAFlowID == refID ||
			c.RegistrationFlowID == refID || c.RecoveryFlowID == refID || c.SignOutFlowID == refID
	case resourcedependency.ResourceTypeAgentType:
		return slices.Contains(c.AllowedAgentTypes, refID)
	default:
		return false
	}
}

// GetTotalInboundClientCount retrieves the total count of inbound clients.
func (st *store) GetTotalInboundClientCount(ctx context.Context) (int, error) {
	dbClient, err := st.dbProvider.GetConfigDBClient()
	if err != nil {
		return 0, fmt.Errorf("failed to get database client: %w", err)
	}

	results, err := dbClient.QueryContext(ctx, queryGetInboundClientCount, st.scope(ctx))
	if err != nil {
		return 0, fmt.Errorf("failed to execute query: %w", err)
	}

	if len(results) > 0 {
		if total, ok := results[0]["total"].(int64); ok {
			return int(total), nil
		}
		return 0, fmt.Errorf("failed to parse total count")
	}
	return 0, nil
}

// UpdateInboundClient updates an inbound client.
func (st *store) UpdateInboundClient(ctx context.Context, client inboundmodel.InboundClient) error {
	dbClient, err := st.dbProvider.GetConfigDBClient()
	if err != nil {
		return fmt.Errorf("failed to get database client: %w", err)
	}

	propsBytes, isRegEnabledStr, isRecoveryEnabledStr, deviceGrantFlowID, cibaFlowID, recoveryFlowID,
		signOutFlowID, registrationFlowID, themeID, layoutID, marshalErr :=
		marshalInboundClient(client)
	if marshalErr != nil {
		return marshalErr
	}

	rowsAffected, err := dbClient.ExecuteContext(ctx, queryUpdateInboundClientByEntityID,
		client.ID, client.AuthFlowID, deviceGrantFlowID, cibaFlowID, registrationFlowID, isRegEnabledStr,
		recoveryFlowID, isRecoveryEnabledStr, signOutFlowID,
		themeID, layoutID, propsBytes, st.scope(ctx))
	if err != nil {
		return fmt.Errorf("failed to update inbound client: %w", err)
	}
	if rowsAffected == 0 {
		return ErrInboundClientNotFound
	}
	return nil
}

// UpdateOAuthProfile updates an OAuth profile for an entity. The typed profile is marshaled
// to JSON internally.
func (st *store) UpdateOAuthProfile(ctx context.Context, entityID string,
	oauthProfile *providers.OAuthProfile) error {
	dbClient, err := st.dbProvider.GetConfigDBClient()
	if err != nil {
		return fmt.Errorf("failed to get database client: %w", err)
	}

	profileJSON, err := marshalOAuthProfile(oauthProfile)
	if err != nil {
		return err
	}

	rowsAffected, err := dbClient.ExecuteContext(ctx, queryUpdateOAuthProfileByEntityID,
		entityID, profileJSON, st.scope(ctx))
	if err != nil {
		return fmt.Errorf("failed to update OAuth profile: %w", err)
	}
	if rowsAffected == 0 {
		return ErrInboundClientNotFound
	}
	return nil
}

// marshalOAuthProfile serializes an OAuthProfile to the OAUTH_CONFIG JSON format.
// Returns nil bytes for nil input.
func marshalOAuthProfile(p *providers.OAuthProfile) (json.RawMessage, error) {
	if p == nil {
		return nil, nil
	}
	data, err := json.Marshal(p)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal OAuth profile JSON: %w", err)
	}
	return data, nil
}

// DeleteInboundClient deletes an inbound client by entity ID. Cascades to OAuth profile.
func (st *store) DeleteInboundClient(ctx context.Context, entityID string) error {
	dbClient, err := st.dbProvider.GetConfigDBClient()
	if err != nil {
		return fmt.Errorf("failed to get database client: %w", err)
	}

	_, err = dbClient.ExecuteContext(ctx, queryDeleteInboundClientByEntityID, entityID, st.scope(ctx))
	if err != nil {
		return fmt.Errorf("failed to delete inbound client: %w", err)
	}
	return nil
}

// DeleteOAuthProfile deletes an OAuth profile by entity ID.
func (st *store) DeleteOAuthProfile(ctx context.Context, entityID string) error {
	dbClient, err := st.dbProvider.GetConfigDBClient()
	if err != nil {
		return fmt.Errorf("failed to get database client: %w", err)
	}

	_, err = dbClient.ExecuteContext(ctx, queryDeleteOAuthProfileByEntityID, entityID, st.scope(ctx))
	if err != nil {
		return fmt.Errorf("failed to delete OAuth profile: %w", err)
	}
	return nil
}

// InboundClientExists checks if an inbound client exists by entity ID.
func (st *store) InboundClientExists(ctx context.Context, entityID string) (bool, error) {
	dbClient, err := st.dbProvider.GetConfigDBClient()
	if err != nil {
		return false, fmt.Errorf("failed to get database client: %w", err)
	}

	results, err := dbClient.QueryContext(ctx, queryCheckInboundClientExistsByEntityID, entityID, st.scope(ctx))
	if err != nil {
		return false, fmt.Errorf("failed to execute existence check query: %w", err)
	}

	return parseBoolFromCount(results)
}

// IsDeclarative returns false for the DB-backed store since all DB-backed inbound clients are mutable.
func (st *store) IsDeclarative(_ context.Context, _ string) bool {
	return false
}

// --- Helper functions ---

// buildInboundClientFromRow constructs an InboundClient from a database result row.
func buildInboundClientFromRow(ctx context.Context, row map[string]interface{}) (*inboundmodel.InboundClient, error) {
	entityID, ok := row["entity_id"].(string)
	if !ok {
		return nil, fmt.Errorf("failed to parse entity_id as string")
	}

	authFlowID := parseStringColumn(row, "auth_flow_id")
	deviceGrantFlowID := parseStringColumn(row, "device_grant_flow_id")
	cibaFlowID := parseStringColumn(row, "ciba_flow_id")
	regFlowID := parseStringColumn(row, "registration_flow_id")
	recoveryFlowID := parseStringColumn(row, "recovery_flow_id")
	signOutFlowID := parseStringColumn(row, "signout_flow_id")
	themeID := parseStringColumn(row, "theme_id")
	layoutID := parseStringColumn(row, "layout_id")

	isRegistrationFlowEnabled := false
	if val := parseStringOrBytesColumn(row, "is_registration_flow_enabled"); val != "" {
		isRegistrationFlowEnabled = utils.NumStringToBool(val)
	}

	isRecoveryFlowEnabled := false
	if val := parseStringOrBytesColumn(row, "is_recovery_flow_enabled"); val != "" {
		isRecoveryFlowEnabled = utils.NumStringToBool(val)
	}

	client := &inboundmodel.InboundClient{
		ID:                        entityID,
		AuthFlowID:                authFlowID,
		DeviceGrantFlowID:         deviceGrantFlowID,
		CIBAFlowID:                cibaFlowID,
		RegistrationFlowID:        regFlowID,
		IsRegistrationFlowEnabled: isRegistrationFlowEnabled,
		RecoveryFlowID:            recoveryFlowID,
		IsRecoveryFlowEnabled:     isRecoveryFlowEnabled,
		SignOutFlowID:             signOutFlowID,
		ThemeID:                   themeID,
		LayoutID:                  layoutID,
	}

	if blobStr := parseJSONColumnString(row, "properties"); blobStr != "" {
		var blob inboundClientJSONBlob
		if err := json.Unmarshal([]byte(blobStr), &blob); err != nil {
			log.GetLogger().Debug(ctx, "Failed to unmarshal properties", log.Error(err))
		} else {
			client.Assertion = blob.Assertion
			client.LoginConsent = blob.LoginConsent
			client.AllowedUserTypes = blob.AllowedUserTypes
			client.AllowedAgentTypes = blob.AllowedAgentTypes
			client.SubjectAttribute = blob.SubjectAttribute
			client.PasskeyAllowedOrigins = blob.PasskeyAllowedOrigins
			client.Attestation = blob.Attestation
			client.Properties = blob.Properties
		}
	}

	return client, nil
}

// buildOAuthProfileFromRow constructs an OAuthProfile from a database result row.
// Returns nil when the row has no oauth_config payload.
func buildOAuthProfileFromRow(row map[string]interface{}) (*providers.OAuthProfile, error) {
	profileStr := parseJSONColumnString(row, "oauth_config")
	if profileStr == "" {
		return nil, nil
	}
	var p providers.OAuthProfile
	if err := json.Unmarshal([]byte(profileStr), &p); err != nil {
		return nil, fmt.Errorf("failed to unmarshal OAuth profile JSON: %w", err)
	}
	return &p, nil
}

// marshalNullableJSON marshals a value to JSON, returning nil for nil/empty input.
func marshalNullableJSON(v interface{}) (interface{}, error) {
	if v == nil {
		return nil, nil
	}
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if string(data) == "null" {
		return nil, nil
	}
	return data, nil
}

// parseStringColumn safely extracts a string from a result row, returning "" for nil.
func parseStringColumn(row map[string]interface{}, key string) string {
	if row[key] == nil {
		return ""
	}
	if s, ok := row[key].(string); ok {
		return s
	}
	return ""
}

// parseStringOrBytesColumn handles columns that may come as string or []byte.
func parseStringOrBytesColumn(row map[string]interface{}, key string) string {
	if row[key] == nil {
		return ""
	}
	switch v := row[key].(type) {
	case string:
		return v
	case []byte:
		return string(v)
	default:
		return ""
	}
}

// parseJSONColumnString extracts a JSON column value as a string.
func parseJSONColumnString(row map[string]interface{}, column string) string {
	val, exists := row[column]
	if !exists || val == nil {
		return ""
	}
	switch v := val.(type) {
	case string:
		return v
	case []byte:
		return string(v)
	default:
		return ""
	}
}

// parseBoolFromCount parses a boolean from a COUNT(*) query result.
func parseBoolFromCount(results []map[string]interface{}) (bool, error) {
	if len(results) == 0 {
		return false, nil
	}
	count, ok := results[0]["count"].(int64)
	if !ok {
		return false, fmt.Errorf("failed to parse count from query result")
	}
	return count > 0, nil
}
