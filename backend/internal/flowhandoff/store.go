// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package flowhandoff

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/thunder-id/thunderid/internal/system/database/model"
	"github.com/thunder-id/thunderid/internal/system/database/provider"
	"github.com/thunder-id/thunderid/internal/system/deployment"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// handoffStoreInterface persists handoff records.
type handoffStoreInterface interface {
	CreateHandoff(ctx context.Context, inv *HandoffRecord) error
	GetHandoff(ctx context.Context, id string) (*HandoffRecord, error)
	GetPendingHandoff(ctx context.Context, ouID, contactKey, flowID string) (*HandoffRecord, error)
	UpdateHandoff(ctx context.Context, inv *HandoffRecord, revision int64) (bool, error)
	WriteDraft(ctx context.Context, inv *HandoffRecord) (bool, error)
	ListHandoffs(ctx context.Context, filter storeListFilter) ([]HandoffRecord, int, error)
}

// handoffStore keeps handoff records in the runtime persistent database. A value is a column when an index, a
// write's condition, the list order or the purge uses it; the rest is one JSON document.
type handoffStore struct {
	dbProvider provider.DBProviderInterface
}

// handoffData is the part of a record stored as JSON.
type handoffData struct {
	FlowType         string     `json:"flowType,omitempty"`
	InitiatorType    string     `json:"initiatorType,omitempty"`
	InitiatorID      string     `json:"initiatorId,omitempty"`
	UserType         string     `json:"userType,omitempty"`
	ContactAttribute string     `json:"contactAttribute,omitempty"`
	ContactValue     string     `json:"contactValue,omitempty"`
	Channel          string     `json:"channel,omitempty"`
	TokenHash        string     `json:"tokenHash,omitempty"`
	OriginExecution  string     `json:"originExecutionId,omitempty"`
	ResumedExecution string     `json:"resumedExecutionId,omitempty"`
	SentAt           time.Time  `json:"sentAt"`
	ResendCount      int        `json:"resendCount,omitempty"`
	ClosedAt         *time.Time `json:"closedAt,omitempty"`
	AcceptedUserID   string     `json:"acceptedUserId,omitempty"`
}

// newHandoffStore creates a handoff store.
func newHandoffStore() handoffStoreInterface {
	return &handoffStore{dbProvider: provider.GetDBProvider()}
}

// CreateHandoff inserts a record with the handoff it starts from.
func (s *handoffStore) CreateHandoff(ctx context.Context, inv *HandoffRecord) error {
	dbClient, err := s.dbProvider.GetRuntimePersistentDBClient()
	if err != nil {
		return fmt.Errorf("failed to get runtime persistent database client: %w", err)
	}
	data, err := marshalData(inv)
	if err != nil {
		return err
	}
	_, err = dbClient.ExecuteContext(ctx, queryCreateHandoff, inv.ID, inv.OUID, inv.FlowID, string(inv.Status),
		inv.Revision, inv.ExpiresAt, inv.CreatedAt, inv.ExpiryTime, data,
		contactKey(inv.ContactAttribute, inv.ContactValue), inv.Handoff, deployment.Resolve(ctx))
	if err != nil {
		return fmt.Errorf("failed to insert record: %w", err)
	}
	return nil
}

// GetHandoff reads a record, with its stored state, by ID.
func (s *handoffStore) GetHandoff(ctx context.Context, id string) (*HandoffRecord, error) {
	return s.getOne(ctx, queryGetHandoff, id, deployment.Resolve(ctx))
}

// GetPendingHandoff reads the pending record of a contact into an organization unit from a flow.
func (s *handoffStore) GetPendingHandoff(ctx context.Context, ouID, contactKey, flowID string) (
	*HandoffRecord, error) {
	return s.getOne(ctx, queryGetPendingHandoff, ouID, contactKey, flowID, deployment.Resolve(ctx))
}

// UpdateHandoff writes inv over the pending record it was read from at revision. It reports whether one was
// written.
func (s *handoffStore) UpdateHandoff(ctx context.Context, inv *HandoffRecord, revision int64) (bool, error) {
	dbClient, err := s.dbProvider.GetRuntimePersistentDBClient()
	if err != nil {
		return false, fmt.Errorf("failed to get runtime persistent database client: %w", err)
	}
	data, err := marshalData(inv)
	if err != nil {
		return false, err
	}
	query := queryUpdateHandoff
	if inv.Status != StatusPending {
		query = queryCloseHandoff
	}
	rows, err := dbClient.ExecuteContext(ctx, query, inv.ID, string(inv.Status), inv.ExpiresAt,
		inv.ExpiryTime, data, revision, deployment.Resolve(ctx))
	if err != nil {
		return false, fmt.Errorf("failed to update record: %w", err)
	}
	return rows > 0, nil
}

// WriteDraft writes inv, its handoff included, over the draft it was read from: a draft again, or the record its
// flow sent. It reports whether one was written.
func (s *handoffStore) WriteDraft(ctx context.Context, inv *HandoffRecord) (bool, error) {
	dbClient, err := s.dbProvider.GetRuntimePersistentDBClient()
	if err != nil {
		return false, fmt.Errorf("failed to get runtime persistent database client: %w", err)
	}
	data, err := marshalData(inv)
	if err != nil {
		return false, err
	}
	rows, err := dbClient.ExecuteContext(ctx, queryWriteDraft, inv.ID, inv.OUID, inv.FlowID, string(inv.Status),
		contactKey(inv.ContactAttribute, inv.ContactValue), inv.ExpiresAt, inv.ExpiryTime, data, inv.Handoff,
		deployment.Resolve(ctx))
	if err != nil {
		return false, fmt.Errorf("failed to write record draft: %w", err)
	}
	return rows > 0, nil
}

// ListHandoffs returns a page of records, without their stored state, and the total that match the filter,
// newest first.
func (s *handoffStore) ListHandoffs(ctx context.Context, filter storeListFilter) ([]HandoffRecord, int, error) {
	dbClient, err := s.dbProvider.GetRuntimePersistentDBClient()
	if err != nil {
		return nil, 0, fmt.Errorf("failed to get runtime persistent database client: %w", err)
	}

	where, args := buildListCondition(filter, deployment.Resolve(ctx))
	countRows, err := dbClient.QueryContext(ctx, queryCountHandoffs(where), args...)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to count records: %w", err)
	}
	total := 0
	if len(countRows) > 0 {
		if total, err = parseInt(countRows[0]["total"]); err != nil {
			return nil, 0, err
		}
	}

	rows, err := dbClient.QueryContext(ctx, queryListHandoffs(where, len(args)+1),
		append(args, filter.Limit, filter.Offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to list records: %w", err)
	}
	records := make([]HandoffRecord, 0, len(rows))
	for _, row := range rows {
		inv, err := buildHandoff(row)
		if err != nil {
			return nil, 0, err
		}
		records = append(records, *inv)
	}
	return records, total, nil
}

// getOne reads at most one record with the query.
func (s *handoffStore) getOne(ctx context.Context, query model.DBQuery, args ...interface{}) (
	*HandoffRecord, error) {
	dbClient, err := s.dbProvider.GetRuntimePersistentDBClient()
	if err != nil {
		return nil, fmt.Errorf("failed to get runtime persistent database client: %w", err)
	}
	rows, err := dbClient.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to read record: %w", err)
	}
	if len(rows) == 0 {
		return nil, errHandoffNotFound
	}
	return buildHandoff(rows[0])
}

// buildListCondition returns the WHERE condition and arguments of a list, with the deployment last.
func buildListCondition(filter storeListFilter, deploymentID string) (string, []interface{}) {
	conditions := []string{typeCondition}
	args := make([]interface{}, 0, len(filter.OUIDs)+5)
	next := func(value interface{}) string {
		args = append(args, value)
		return "$" + strconv.Itoa(len(args))
	}

	if filter.OUIDs != nil {
		placeholders := make([]string, 0, len(filter.OUIDs))
		for _, id := range filter.OUIDs {
			placeholders = append(placeholders, next(id))
		}
		conditions = append(conditions, "OU_ID IN ("+strings.Join(placeholders, ", ")+")")
	}
	if filter.Contact != "" {
		pattern := "%:" + escapeLike(filter.Contact)
		if filter.ContactPrefix {
			pattern += "%"
		}
		conditions = append(conditions, "LOWER(CONTACT_KEY) LIKE "+next(pattern)+` ESCAPE '\'`)
	}
	switch filter.Status {
	case "":
		conditions = append(conditions, "STATUS <> '"+string(statusDraft)+"'")
	case StatusPending:
		conditions = append(conditions, "STATUS = 'PENDING' AND EXPIRES_AT > "+next(filter.Now))
	case StatusExpired:
		conditions = append(conditions, "(STATUS = 'EXPIRED' OR (STATUS = 'PENDING' AND EXPIRES_AT <= "+
			next(filter.Now)+"))")
	default:
		conditions = append(conditions, "STATUS = "+next(string(filter.Status)))
	}
	conditions = append(conditions, "DEPLOYMENT_ID = "+next(deploymentID))
	return strings.Join(conditions, " AND "), args
}

// escapeLike escapes the LIKE wildcards in value, so they match themselves.
func escapeLike(value string) string {
	return strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(value)
}

// marshalData returns the JSON part of a record.
func marshalData(inv *HandoffRecord) (string, error) {
	data, err := json.Marshal(handoffData{
		FlowType: string(inv.FlowType), InitiatorType: inv.InitiatorType, InitiatorID: inv.InitiatorID,
		UserType: inv.UserType, ContactAttribute: inv.ContactAttribute, ContactValue: inv.ContactValue,
		Channel: inv.Channel, TokenHash: inv.TokenHash, OriginExecution: inv.OriginExecutionID,
		ResumedExecution: inv.ResumedExecutionID, SentAt: inv.SentAt, ResendCount: inv.ResendCount,
		ClosedAt: timeOrNil(inv.ClosedAt), AcceptedUserID: inv.AcceptedUserID,
	})
	if err != nil {
		return "", fmt.Errorf("failed to marshal record data: %w", err)
	}
	return string(data), nil
}

// buildHandoff reads a record from a result row.
func buildHandoff(row map[string]interface{}) (*HandoffRecord, error) {
	var data handoffData
	if err := json.Unmarshal([]byte(stringColumn(row["data"])), &data); err != nil {
		return nil, fmt.Errorf("failed to read record data: %w", err)
	}
	inv := &HandoffRecord{
		ID:                 stringColumn(row["id"]),
		OUID:               stringColumn(row["ou_id"]),
		FlowID:             stringColumn(row["flow_id"]),
		Status:             Status(stringColumn(row["status"])),
		Handoff:            stringColumn(row["context"]),
		FlowType:           providers.FlowType(data.FlowType),
		InitiatorType:      data.InitiatorType,
		InitiatorID:        data.InitiatorID,
		UserType:           data.UserType,
		ContactAttribute:   data.ContactAttribute,
		ContactValue:       data.ContactValue,
		Channel:            data.Channel,
		TokenHash:          data.TokenHash,
		OriginExecutionID:  data.OriginExecution,
		ResumedExecutionID: data.ResumedExecution,
		SentAt:             data.SentAt,
		ResendCount:        data.ResendCount,
		AcceptedUserID:     data.AcceptedUserID,
	}
	if inv.Status != statusDraft && !isKnownStatus(inv.Status) {
		return nil, fmt.Errorf("unknown record status %q", inv.Status)
	}
	if data.ClosedAt != nil {
		inv.ClosedAt = *data.ClosedAt
	}
	revision, err := parseInt(row["revision"])
	if err != nil {
		return nil, err
	}
	inv.Revision = int64(revision)
	if inv.ExpiresAt, err = sysutils.ParseDBTimeField(row["expires_at"], "expires_at"); err != nil {
		return nil, err
	}
	if inv.CreatedAt, err = sysutils.ParseDBTimeField(row["created_at"], "created_at"); err != nil {
		return nil, err
	}
	if inv.ExpiryTime, err = sysutils.ParseDBTimeField(row["expiry_time"], "expiry_time"); err != nil {
		return nil, err
	}
	return inv, nil
}

// contactKey returns the value the database matches the records of one contact by, or empty when there is no
// contact.
func contactKey(attribute, value string) string {
	if value == "" {
		return ""
	}
	return attribute + ":" + value
}

// timeOrNil returns nil for the zero time.
func timeOrNil(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// stringColumn reads a string column, accepting the []byte form some drivers return.
func stringColumn(value interface{}) string {
	switch v := value.(type) {
	case string:
		return v
	case []byte:
		return string(v)
	default:
		return ""
	}
}

// parseInt reads an integer column across the numeric forms drivers return.
func parseInt(value interface{}) (int, error) {
	switch v := value.(type) {
	case int:
		return v, nil
	case int32:
		return int(v), nil
	case int64:
		return int(v), nil
	case float64:
		return int(v), nil
	default:
		return 0, fmt.Errorf("failed to read an integer column: got %T", value)
	}
}
