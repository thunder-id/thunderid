// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package entitytype

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/thunder-id/thunderid/internal/system/database/model"
)

type buildQueryFunc func([]string) model.DBQuery

func runBuildEntityTypeQueryTests(t *testing.T, cases []struct {
	name  string
	ouIDs []string
	want  string
}, fn buildQueryFunc, expectedID string) {
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			query := fn(tc.ouIDs)
			assert.Equal(t, expectedID, query.ID)
			assert.Equal(t, tc.want, query.GetQuery("postgres"))
			assert.Equal(t, tc.want, query.GetQuery("sqlite"))
		})
	}
}

func TestBuildGetEntityTypeListByOUIDsQuery(t *testing.T) {
	testCases := []struct {
		name  string
		ouIDs []string
		want  string
	}{
		{
			name:  "Empty OUIDs",
			ouIDs: []string{},
			want: `SELECT ID, CATEGORY, HANDLE, NAME, OU_ID, ALLOW_SELF_REGISTRATION, ` +
				`SYSTEM_ATTRIBUTES FROM "ENTITY_TYPES" ` +
				`WHERE 1=0 AND CATEGORY = $1 AND DEPLOYMENT_ID = $2 ORDER BY NAME, HANDLE LIMIT $3 OFFSET $4`,
		},
		{
			name:  "Single OUID",
			ouIDs: []string{"ou-1"},
			want: `SELECT ID, CATEGORY, HANDLE, NAME, OU_ID, ALLOW_SELF_REGISTRATION, ` +
				`SYSTEM_ATTRIBUTES FROM "ENTITY_TYPES" ` +
				`WHERE OU_ID IN ($1) AND CATEGORY = $2 AND DEPLOYMENT_ID = $3 ` +
				`ORDER BY NAME, HANDLE LIMIT $4 OFFSET $5`,
		},
		{
			name:  "Multiple OUIDs",
			ouIDs: []string{"ou-1", "ou-2", "ou-3"},
			want: `SELECT ID, CATEGORY, HANDLE, NAME, OU_ID, ALLOW_SELF_REGISTRATION, ` +
				`SYSTEM_ATTRIBUTES FROM "ENTITY_TYPES" ` +
				`WHERE OU_ID IN ($1, $2, $3) AND CATEGORY = $4 AND DEPLOYMENT_ID = $5 ` +
				`ORDER BY NAME, HANDLE LIMIT $6 OFFSET $7`,
		},
	}
	runBuildEntityTypeQueryTests(t, testCases, buildGetEntityTypeListByOUIDsQuery, "ASQ-ENTITY_TYPE-008")
}

func TestBuildGetEntityTypeCountByOUIDsQuery(t *testing.T) {
	testCases := []struct {
		name  string
		ouIDs []string
		want  string
	}{
		{
			name:  "Empty OUIDs",
			ouIDs: []string{},
			want: `SELECT COUNT(*) AS total FROM "ENTITY_TYPES" ` +
				`WHERE 1=0 AND CATEGORY = $1 AND DEPLOYMENT_ID = $2`,
		},
		{
			name:  "Single OUID",
			ouIDs: []string{"ou-1"},
			want: `SELECT COUNT(*) AS total FROM "ENTITY_TYPES" ` +
				`WHERE OU_ID IN ($1) AND CATEGORY = $2 AND DEPLOYMENT_ID = $3`,
		},
		{
			name:  "Multiple OUIDs",
			ouIDs: []string{"ou-1", "ou-2", "ou-3"},
			want: `SELECT COUNT(*) AS total FROM "ENTITY_TYPES" ` +
				`WHERE OU_ID IN ($1, $2, $3) AND CATEGORY = $4 AND DEPLOYMENT_ID = $5`,
		},
	}
	runBuildEntityTypeQueryTests(t, testCases, buildGetEntityTypeCountByOUIDsQuery, "ASQ-ENTITY_TYPE-009")
}

func TestBuildGetDisplayAttributesByHandlesQuery(t *testing.T) {
	testCases := []struct {
		name  string
		ouIDs []string
		want  string
	}{
		{
			name:  "Empty handles",
			ouIDs: []string{},
			want: `SELECT HANDLE, SYSTEM_ATTRIBUTES FROM "ENTITY_TYPES" WHERE 1=0 ` +
				`AND CATEGORY = $1 AND DEPLOYMENT_ID = $2`,
		},
		{
			name:  "Single handle",
			ouIDs: []string{"schema-a"},
			want: `SELECT HANDLE, SYSTEM_ATTRIBUTES FROM "ENTITY_TYPES" ` +
				`WHERE HANDLE IN ($1) AND CATEGORY = $2 AND DEPLOYMENT_ID = $3`,
		},
		{
			name:  "Multiple handles",
			ouIDs: []string{"schema-a", "schema-b", "schema-c"},
			want: `SELECT HANDLE, SYSTEM_ATTRIBUTES FROM "ENTITY_TYPES" ` +
				`WHERE HANDLE IN ($1, $2, $3) AND CATEGORY = $4 AND DEPLOYMENT_ID = $5`,
		},
	}
	runBuildEntityTypeQueryTests(t, testCases, buildGetDisplayAttributesByHandlesQuery, "ASQ-ENTITY_TYPE-010")
}
