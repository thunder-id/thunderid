// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vci

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/thunder-id/thunderid/internal/system/database/model"
	"github.com/thunder-id/thunderid/internal/system/database/provider"
	"github.com/thunder-id/thunderid/internal/system/deployment"
)

// Credential statuses as stored.
const (
	credentialStatusValid     = "valid"
	credentialStatusInvalid   = "invalid"
	credentialStatusSuspended = "suspended"
)

// IssuedCredentialStatus is an issued credential's status record: where its status sits in a status list.
type IssuedCredentialStatus struct {
	ID            string    `json:"id"`
	ListID        string    `json:"listId"`
	Index         int       `json:"-"`
	SubjectID     string    `json:"userId"`
	Configuration string    `json:"credentialConfigurationId"`
	Status        string    `json:"status"`
	IssuedAt      time.Time `json:"issuedAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
	ExpiresAt     time.Time `json:"expiresAt"`
}

var (
	queryInsertIssuedCredential = model.DBQuery{
		ID: "VCS-01",
		Query: `INSERT INTO "ISSUED_CREDENTIAL" (ID, LIST_ID, LIST_INDEX, SUBJECT_ID, CREDENTIAL_CONFIGURATION, ` +
			`STATUS, ISSUED_AT, UPDATED_AT, EXPIRY_TIME, DEPLOYMENT_ID) ` +
			`VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) ` +
			`ON CONFLICT (DEPLOYMENT_ID, LIST_ID, LIST_INDEX) DO NOTHING`,
	}
	queryListStatuses = model.DBQuery{
		ID: "VCS-02",
		Query: `SELECT LIST_INDEX, STATUS FROM "ISSUED_CREDENTIAL" WHERE LIST_ID = $1 AND STATUS <> 'valid' ` +
			`AND EXPIRY_TIME > $2 AND DEPLOYMENT_ID = $3`,
	}
	queryListIssuedBySubject = model.DBQuery{
		ID: "VCS-03",
		Query: `SELECT ID, LIST_ID, LIST_INDEX, SUBJECT_ID, CREDENTIAL_CONFIGURATION, STATUS, ISSUED_AT, ` +
			`UPDATED_AT, EXPIRY_TIME FROM "ISSUED_CREDENTIAL" WHERE SUBJECT_ID = $1 AND EXPIRY_TIME > $2 ` +
			`AND DEPLOYMENT_ID = $3 ORDER BY ISSUED_AT DESC LIMIT 500`,
	}
	queryGetIssuedCredential = model.DBQuery{
		ID: "VCS-04",
		Query: `SELECT ID, LIST_ID, LIST_INDEX, SUBJECT_ID, CREDENTIAL_CONFIGURATION, STATUS, ISSUED_AT, ` +
			`UPDATED_AT, EXPIRY_TIME FROM "ISSUED_CREDENTIAL" WHERE ID = $1 AND DEPLOYMENT_ID = $2`,
	}
	// queryUpdateCredentialStatus never brings an invalid (revoked) credential back.
	queryUpdateCredentialStatus = model.DBQuery{
		ID: "VCS-05",
		Query: `UPDATE "ISSUED_CREDENTIAL" SET STATUS = $1, UPDATED_AT = $2 WHERE ID = $3 ` +
			`AND STATUS <> 'invalid' AND DEPLOYMENT_ID = $4`,
	}
)

// statusStoreInterface persists issued credentials' statuses.
type statusStoreInterface interface {
	// insert records an issued credential; false when its list position is taken.
	insert(ctx context.Context, c IssuedCredentialStatus) (bool, error)
	// statuses returns the non-valid statuses of a list's unexpired credentials, by index.
	statuses(ctx context.Context, listID string, now time.Time) (map[int]string, error)
	// bySubject returns a subject's unexpired credentials, newest first.
	bySubject(ctx context.Context, subjectID string, now time.Time) ([]IssuedCredentialStatus, error)
	// get returns an issued credential, or nil.
	get(ctx context.Context, id string) (*IssuedCredentialStatus, error)
	// setStatus changes a credential's status unless it is invalid; false when nothing changed.
	setStatus(ctx context.Context, id, status string, now time.Time) (bool, error)
}

type statusStore struct {
	dbProvider provider.DBProviderInterface
}

func newStatusStore() statusStoreInterface {
	return &statusStore{dbProvider: provider.GetDBProvider()}
}

func (s *statusStore) client() (provider.DBClientInterface, error) {
	client, err := s.dbProvider.GetRuntimePersistentDBClient()
	if err != nil {
		return nil, fmt.Errorf("failed to get runtime persistent database client: %w", err)
	}
	return client, nil
}

func (s *statusStore) insert(ctx context.Context, c IssuedCredentialStatus) (bool, error) {
	client, err := s.client()
	if err != nil {
		return false, err
	}
	rows, err := client.ExecuteContext(ctx, queryInsertIssuedCredential, c.ID, c.ListID, c.Index, c.SubjectID,
		c.Configuration, c.Status, c.IssuedAt.UTC(), c.UpdatedAt.UTC(), c.ExpiresAt.UTC(), deployment.Resolve(ctx))
	if err != nil {
		return false, fmt.Errorf("failed to record issued credential: %w", err)
	}
	return rows > 0, nil
}

func (s *statusStore) statuses(ctx context.Context, listID string, now time.Time) (map[int]string, error) {
	client, err := s.client()
	if err != nil {
		return nil, err
	}
	rows, err := client.QueryContext(ctx, queryListStatuses, listID, now.UTC(), deployment.Resolve(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to read status list: %w", err)
	}
	out := make(map[int]string, len(rows))
	for _, row := range rows {
		out[asInt(row["list_index"])] = asString(row["status"])
	}
	return out, nil
}

func (s *statusStore) bySubject(
	ctx context.Context, subjectID string, now time.Time,
) ([]IssuedCredentialStatus, error) {
	client, err := s.client()
	if err != nil {
		return nil, err
	}
	rows, err := client.QueryContext(ctx, queryListIssuedBySubject, subjectID, now.UTC(), deployment.Resolve(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to list issued credentials: %w", err)
	}
	out := make([]IssuedCredentialStatus, 0, len(rows))
	for _, row := range rows {
		out = append(out, rowToIssuedCredential(row))
	}
	return out, nil
}

func (s *statusStore) get(ctx context.Context, id string) (*IssuedCredentialStatus, error) {
	client, err := s.client()
	if err != nil {
		return nil, err
	}
	rows, err := client.QueryContext(ctx, queryGetIssuedCredential, id, deployment.Resolve(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to read issued credential: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	c := rowToIssuedCredential(rows[0])
	return &c, nil
}

func (s *statusStore) setStatus(ctx context.Context, id, status string, now time.Time) (bool, error) {
	client, err := s.client()
	if err != nil {
		return false, err
	}
	rows, err := client.ExecuteContext(ctx, queryUpdateCredentialStatus, status, now.UTC(), id, deployment.Resolve(ctx))
	if err != nil {
		return false, fmt.Errorf("failed to update credential status: %w", err)
	}
	return rows > 0, nil
}

func rowToIssuedCredential(row map[string]interface{}) IssuedCredentialStatus {
	return IssuedCredentialStatus{
		ID:            asString(row["id"]),
		ListID:        asString(row["list_id"]),
		Index:         asInt(row["list_index"]),
		SubjectID:     asString(row["subject_id"]),
		Configuration: asString(row["credential_configuration"]),
		Status:        asString(row["status"]),
		IssuedAt:      asTime(row["issued_at"]),
		UpdatedAt:     asTime(row["updated_at"]),
		ExpiresAt:     asTime(row["expiry_time"]),
	}
}

func asString(v interface{}) string {
	switch t := v.(type) {
	case string:
		return t
	case []byte:
		return string(t)
	}
	return ""
}

func asInt(v interface{}) int {
	switch t := v.(type) {
	case int64:
		return int(t)
	case int:
		return t
	case float64:
		return int(t)
	case []byte:
		n, _ := strconv.Atoi(string(t))
		return n
	case string:
		n, _ := strconv.Atoi(t)
		return n
	}
	return 0
}

func asTime(v interface{}) time.Time {
	switch t := v.(type) {
	case time.Time:
		return t.UTC()
	case []byte:
		return asTime(string(t))
	case string:
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999-07:00",
			"2006-01-02 15:04:05.999999999 -0700 MST", "2006-01-02 15:04:05"} {
			if parsed, err := time.Parse(layout, t); err == nil {
				return parsed.UTC()
			}
		}
	}
	return time.Time{}
}
