// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/database/model"

	"github.com/thunder-id/thunderid/tests/mocks/database/providermock"
)

type ParticipantStoreTestSuite struct {
	suite.Suite
	mockDBProvider *providermock.DBProviderInterfaceMock
	mockDBClient   *providermock.DBClientInterfaceMock
	store          *store
}

func TestParticipantStoreSuite(t *testing.T) {
	suite.Run(t, new(ParticipantStoreTestSuite))
}

func (s *ParticipantStoreTestSuite) SetupTest() {
	s.mockDBProvider = &providermock.DBProviderInterfaceMock{}
	s.mockDBClient = &providermock.DBClientInterfaceMock{}
	s.store = &store{
		dbProvider:   s.mockDBProvider,
		deploymentID: testDeploymentID,
	}
}

func (s *ParticipantStoreTestSuite) TestRecord_Upserts() {
	now := time.Unix(1700000000, 0).UTC()
	p := Participant{
		SessionID: "sess-1", AppID: "app-1", OUID: "ou-1", TokenFamilyID: "tfid-1", FirstJoinedAt: now,
		LastActiveAt: now,
	}

	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryUpsertParticipant,
		"sess-1", testDeploymentID, "app-1", "ou-1", now, now, "tfid-1").
		Return([]map[string]interface{}{{"tfid": "tfid-1"}}, nil)

	tokenFamilyID, err := s.store.Record(context.Background(), p)

	s.NoError(err)
	s.Equal("tfid-1", tokenFamilyID)
	// DEPLOYMENT_ID is the second positional parameter, matching the SSO query convention.
	s.mockDBClient.AssertExpectations(s.T())
}

func (s *ParticipantStoreTestSuite) TestRecord_ReturnsTheFamilyTheParticipantHolds() {
	now := time.Unix(1700000000, 0).UTC()
	p := Participant{
		SessionID: "sess-1", AppID: "app-1", OUID: "ou-1", TokenFamilyID: "tfid-new", FirstJoinedAt: now,
		LastActiveAt: now,
	}

	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryUpsertParticipant,
		"sess-1", testDeploymentID, "app-1", "ou-1", now, now, "tfid-new").
		Return([]map[string]interface{}{{"tfid": []byte("tfid-existing")}}, nil)

	tokenFamilyID, err := s.store.Record(context.Background(), p)

	s.NoError(err)
	s.Equal("tfid-existing", tokenFamilyID)
}

func (s *ParticipantStoreTestSuite) TestRecord_DBError() {
	now := time.Unix(1700000000, 0).UTC()
	p := Participant{
		SessionID: "sess-1", AppID: "app-1", OUID: "ou-1", TokenFamilyID: "tfid-1", FirstJoinedAt: now,
		LastActiveAt: now,
	}

	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryUpsertParticipant,
		"sess-1", testDeploymentID, "app-1", "ou-1", now, now, "tfid-1").
		Return(nil, errors.New("db down"))

	tokenFamilyID, err := s.store.Record(context.Background(), p)

	s.Error(err)
	s.Contains(err.Error(), "failed to record session participant")
	s.Empty(tokenFamilyID)
}

func (s *ParticipantStoreTestSuite) TestRecord_NoRowReturned() {
	now := time.Unix(1700000000, 0).UTC()
	p := Participant{SessionID: "sess-1", AppID: "app-1", TokenFamilyID: "tfid-1", FirstJoinedAt: now,
		LastActiveAt: now}

	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryUpsertParticipant,
		"sess-1", testDeploymentID, "app-1", "", now, now, "tfid-1").
		Return([]map[string]interface{}{}, nil)

	_, err := s.store.Record(context.Background(), p)

	s.Error(err)
	s.Contains(err.Error(), "unexpected number of results")
}

func (s *ParticipantStoreTestSuite) TestReplaceTokenFamily() {
	p := Participant{SessionID: "sess-1", AppID: "app-1", OUID: "ou-1", TokenFamilyID: "tfid-new"}

	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryReplaceParticipantTokenFamily,
		"tfid-revoked", "tfid-new", "sess-1", "app-1", "ou-1", testDeploymentID).
		Return([]map[string]interface{}{{"tfid": "tfid-new"}}, nil)

	tokenFamilyID, err := s.store.ReplaceTokenFamily(context.Background(), p, "tfid-revoked")

	s.NoError(err)
	s.Equal("tfid-new", tokenFamilyID)
	s.mockDBClient.AssertExpectations(s.T())
}

// A participant that is gone holds no family, so the replacement returns none.
func (s *ParticipantStoreTestSuite) TestReplaceTokenFamily_ReturnsNoneForAParticipantThatIsGone() {
	p := Participant{SessionID: "sess-1", AppID: "app-1", OUID: "ou-1", TokenFamilyID: "tfid-new"}
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryReplaceParticipantTokenFamily,
		"tfid-revoked", "tfid-new", "sess-1", "app-1", "ou-1", testDeploymentID).
		Return([]map[string]interface{}{}, nil)

	tokenFamilyID, err := s.store.ReplaceTokenFamily(context.Background(), p, "tfid-revoked")

	s.NoError(err)
	s.Empty(tokenFamilyID)
}

func (s *ParticipantStoreTestSuite) TestReplaceTokenFamily_Errors() {
	cases := []struct {
		name    string
		rows    []map[string]interface{}
		err     error
		wantErr string
	}{
		{name: "query error", err: errors.New("db down"),
			wantErr: "failed to replace session participant token family"},
		{name: "more than one row", rows: []map[string]interface{}{{"tfid": "tfid-a"}, {"tfid": "tfid-b"}},
			wantErr: "unexpected number of results"},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			s.SetupTest()
			p := Participant{SessionID: "sess-1", AppID: "app-1", OUID: "ou-1", TokenFamilyID: "tfid-new"}
			s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
			s.mockDBClient.On("QueryContext", context.Background(), queryReplaceParticipantTokenFamily,
				"tfid-revoked", "tfid-new", "sess-1", "app-1", "ou-1", testDeploymentID).
				Return(tc.rows, tc.err)

			tokenFamilyID, err := s.store.ReplaceTokenFamily(context.Background(), p, "tfid-revoked")

			s.Require().Error(err)
			s.Contains(err.Error(), tc.wantErr)
			s.Empty(tokenFamilyID)
		})
	}
}

func (s *ParticipantStoreTestSuite) TestListBySessionID() {
	first := time.Unix(1700000000, 0).UTC()
	second := time.Unix(1700000100, 0).UTC()
	rows := []map[string]interface{}{
		{"session_id": "sess-1", "app_id": "app-1", "ou_id": "ou-1", "tfid": "tfid-1",
			"first_joined_at": first, "last_active_at": first},
		{"session_id": "sess-1", "app_id": "app-2", "ou_id": "", "first_joined_at": second, "last_active_at": second},
	}
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryListParticipantsBySessionID,
		"sess-1", testDeploymentID).
		Return(rows, nil)

	got, err := s.store.ListBySessionID(context.Background(), "sess-1")

	s.NoError(err)
	s.Require().Len(got, 2)
	s.Equal("app-1", got[0].AppID)
	s.Equal("app-2", got[1].AppID)
	s.Equal("ou-1", got[0].OUID)
	s.Empty(got[1].OUID)
	s.Equal(first, got[0].FirstJoinedAt)
	s.Equal("tfid-1", got[0].TokenFamilyID)
	s.Empty(got[1].TokenFamilyID)
}

func (s *ParticipantStoreTestSuite) TestListByAppID_ReturnsEveryOrganizationUnit() {
	joined := time.Unix(1700000000, 0).UTC()
	rows := []map[string]interface{}{
		{"session_id": "sess-1", "app_id": "app-1", "ou_id": "ou-1", "tfid": "tfid-1",
			"first_joined_at": joined, "last_active_at": joined},
		{"session_id": "sess-1", "app_id": "app-1", "ou_id": "ou-2", "tfid": "tfid-2",
			"first_joined_at": joined, "last_active_at": joined},
	}
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryListParticipantsByAppID,
		"app-1", testDeploymentID).
		Return(rows, nil)

	got, err := s.store.ListByAppID(context.Background(), "app-1")

	s.NoError(err)
	s.Require().Len(got, 2)
	s.Equal("ou-1", got[0].OUID)
	s.Equal("tfid-1", got[0].TokenFamilyID)
	s.Equal("ou-2", got[1].OUID)
	s.Equal("tfid-2", got[1].TokenFamilyID)
}

func (s *ParticipantStoreTestSuite) TestDeleteParticipant_RemovesOneOrganizationUnit() {
	joined := time.Unix(1700000000, 0).UTC()
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryDeleteParticipant,
		"sess-1", "app-1", "ou-1", testDeploymentID).
		Return([]map[string]interface{}{{"session_id": "sess-1", "app_id": "app-1", "ou_id": "ou-1",
			"tfid": "tfid-1", "first_joined_at": joined, "last_active_at": joined}}, nil)

	removed, err := s.store.DeleteParticipant(context.Background(), "sess-1", "app-1", "ou-1")

	s.NoError(err)
	s.Require().Len(removed, 1)
	s.Equal("tfid-1", removed[0].TokenFamilyID)
	s.mockDBClient.AssertExpectations(s.T())
}

func (s *ParticipantStoreTestSuite) TestDeleteParticipant_Errors() {
	s.Run("the delete fails", func() {
		s.SetupTest()
		s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
		s.mockDBClient.On("QueryContext", context.Background(), queryDeleteParticipant,
			"sess-1", "app-1", "ou-1", testDeploymentID).Return(nil, errors.New("db down"))

		removed, err := s.store.DeleteParticipant(context.Background(), "sess-1", "app-1", "ou-1")

		s.ErrorContains(err, "failed to delete session participant")
		s.Nil(removed)
	})
	s.Run("a row can't be read", func() {
		s.SetupTest()
		s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
		s.mockDBClient.On("QueryContext", context.Background(), queryDeleteParticipant,
			"sess-1", "app-1", "ou-1", testDeploymentID).
			Return([]map[string]interface{}{{"session_id": 7}}, nil)

		removed, err := s.store.DeleteParticipant(context.Background(), "sess-1", "app-1", "ou-1")

		s.Error(err)
		s.Nil(removed)
	})
}

func (s *ParticipantStoreTestSuite) TestListBySessionID_Empty() {
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryListParticipantsBySessionID,
		"sess-1", testDeploymentID).
		Return([]map[string]interface{}{}, nil)

	got, err := s.store.ListBySessionID(context.Background(), "sess-1")

	s.NoError(err)
	s.Empty(got)
}

func (s *ParticipantStoreTestSuite) TestDeleteBySessionID_ReturnsTheRemovedParticipants() {
	joined := time.Unix(1700000000, 0).UTC()
	rows := []map[string]interface{}{
		{"session_id": "sess-1", "app_id": "app-1", "ou_id": "ou-1", "tfid": "tfid-1",
			"first_joined_at": joined, "last_active_at": joined},
		{"session_id": "sess-1", "app_id": "app-2", "ou_id": "", "tfid": "tfid-2",
			"first_joined_at": joined, "last_active_at": joined},
	}
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryDeleteParticipantsBySessionID,
		"sess-1", testDeploymentID).
		Return(rows, nil)

	got, err := s.store.DeleteBySessionID(context.Background(), "sess-1")

	s.NoError(err)
	s.Require().Len(got, 2)
	s.Equal(Participant{SessionID: "sess-1", AppID: "app-1", OUID: "ou-1", TokenFamilyID: "tfid-1",
		FirstJoinedAt: joined, LastActiveAt: joined}, got[0])
	s.Equal("app-2", got[1].AppID)
	s.Equal("tfid-2", got[1].TokenFamilyID)
	s.mockDBClient.AssertExpectations(s.T())
}

func (s *ParticipantStoreTestSuite) TestDeleteBySessionID_NoneRemoved() {
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryDeleteParticipantsBySessionID,
		"sess-1", testDeploymentID).
		Return([]map[string]interface{}{}, nil)

	got, err := s.store.DeleteBySessionID(context.Background(), "sess-1")

	s.NoError(err)
	s.Empty(got)
}

func (s *ParticipantStoreTestSuite) TestDeleteBySessionID_BuildError() {
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryDeleteParticipantsBySessionID,
		"sess-1", testDeploymentID).
		Return([]map[string]interface{}{{"session_id": 42}}, nil)

	got, err := s.store.DeleteBySessionID(context.Background(), "sess-1")

	s.Error(err)
	s.Nil(got)
}

func (s *ParticipantStoreTestSuite) TestListBySessionID_ClientError() {
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(nil, errors.New("no client"))

	got, err := s.store.ListBySessionID(context.Background(), "sess-1")

	s.Error(err)
	s.Nil(got)
}

func (s *ParticipantStoreTestSuite) TestListBySessionID_QueryError() {
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryListParticipantsBySessionID,
		"sess-1", testDeploymentID).
		Return(nil, errors.New("query failed"))

	got, err := s.store.ListBySessionID(context.Background(), "sess-1")

	s.Error(err)
	s.Nil(got)
}

func (s *ParticipantStoreTestSuite) TestListBySessionID_BuildError() {
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryListParticipantsBySessionID,
		"sess-1", testDeploymentID).
		Return([]map[string]interface{}{{"session_id": 42}}, nil) // non-string id fails buildParticipantFromRow

	got, err := s.store.ListBySessionID(context.Background(), "sess-1")

	s.Error(err)
	s.Nil(got)
}

func (s *ParticipantStoreTestSuite) TestDeleteBySessionID_DBError() {
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryDeleteParticipantsBySessionID,
		"sess-1", testDeploymentID).
		Return(nil, errors.New("db down"))

	got, err := s.store.DeleteBySessionID(context.Background(), "sess-1")

	s.Error(err)
	s.Contains(err.Error(), "failed to delete session participants")
	s.Nil(got)
}

func (s *ParticipantStoreTestSuite) TestBuildParticipantFromRow_BadFields() {
	now := time.Unix(1700000000, 0).UTC()
	valid := func() map[string]interface{} {
		return map[string]interface{}{
			"session_id": "sess-1", "app_id": "app-1", "ou_id": "", "first_joined_at": now, "last_active_at": now,
		}
	}
	_, err := buildParticipantFromRow(valid())
	s.Require().NoError(err)

	for _, f := range []string{"session_id", "app_id", "ou_id"} {
		row := valid()
		row[f] = 42
		_, buildErr := buildParticipantFromRow(row)
		s.Error(buildErr, "expected error for bad %s", f)
	}
	for _, f := range []string{"first_joined_at", "last_active_at"} {
		row := valid()
		row[f] = 42
		_, buildErr := buildParticipantFromRow(row)
		s.Error(buildErr, "expected error for bad %s", f)
	}
}

// participantsBySessionIDsQuery matches the bulk participant query built for n session ids.
func participantsBySessionIDsQuery(n int) interface{} {
	return mock.MatchedBy(func(q model.DBQuery) bool {
		return q.ID == "SEQ-SESS-17" &&
			strings.Contains(q.Query, "SESSION_ID IN ("+placeholderList(n)+")") &&
			strings.Contains(q.Query, "DEPLOYMENT_ID = $"+strconv.Itoa(n+1))
	})
}

func placeholderList(n int) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = "$" + strconv.Itoa(i+1)
	}
	return strings.Join(parts, ", ")
}

func (s *ParticipantStoreTestSuite) TestListBySessionIDs() {
	joined := time.Unix(1700000000, 0).UTC()
	rows := []map[string]interface{}{
		{"session_id": "sess-1", "app_id": "app-1", "ou_id": "", "tfid": "tfid-1",
			"first_joined_at": joined, "last_active_at": joined},
		{"session_id": "sess-2", "app_id": "app-1", "ou_id": "", "tfid": "tfid-2",
			"first_joined_at": joined, "last_active_at": joined},
	}
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), participantsBySessionIDsQuery(2),
		"sess-1", "sess-2", testDeploymentID).
		Return(rows, nil)

	got, err := s.store.ListBySessionIDs(context.Background(), []string{"sess-1", "sess-2"})

	s.NoError(err)
	s.Require().Len(got, 2)
	s.Equal("sess-1", got[0].SessionID)
	s.Equal("sess-2", got[1].SessionID)
	s.Equal("tfid-2", got[1].TokenFamilyID)
}

func (s *ParticipantStoreTestSuite) TestListBySessionIDs_EmptyInputSkipsDatabase() {
	got, err := s.store.ListBySessionIDs(context.Background(), nil)

	s.NoError(err)
	s.Nil(got)
	s.mockDBProvider.AssertNotCalled(s.T(), "GetRuntimePersistentDBClient")
}

func (s *ParticipantStoreTestSuite) TestListBySessionIDs_ChunksAtTheParameterCap() {
	total := participantsBySessionIDsChunkSize + 1
	ids := make([]string, total)
	for i := range ids {
		ids[i] = "sess-" + strconv.Itoa(i)
	}
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)

	// First call carries a full chunk of ids plus the deployment id.
	fullArgs := []interface{}{context.Background(), participantsBySessionIDsQuery(participantsBySessionIDsChunkSize)}
	for i := 0; i < participantsBySessionIDsChunkSize; i++ {
		fullArgs = append(fullArgs, ids[i])
	}
	fullArgs = append(fullArgs, testDeploymentID)
	earlier := time.Unix(1700000000, 0).UTC()
	later := earlier.Add(time.Minute)
	s.mockDBClient.On("QueryContext", fullArgs...).Return([]map[string]interface{}{
		{"session_id": ids[5], "app_id": "app-0", "ou_id": "", "first_joined_at": earlier, "last_active_at": earlier},
		{"session_id": ids[5], "app_id": "app-1", "ou_id": "", "first_joined_at": later, "last_active_at": later},
	}, nil).Once()
	// Second call carries the single remaining id.
	s.mockDBClient.On("QueryContext", context.Background(), participantsBySessionIDsQuery(1),
		ids[total-1], testDeploymentID).Return([]map[string]interface{}{
		{"session_id": ids[total-1], "app_id": "app-2", "ou_id": "", "first_joined_at": earlier,
			"last_active_at": earlier},
	}, nil).Once()

	original := append([]string(nil), ids...)
	got, err := s.store.ListBySessionIDs(context.Background(), ids)

	s.NoError(err)
	s.Require().Len(got, 3)
	s.Equal(ids[5], got[0].SessionID)
	s.Equal("app-0", got[0].AppID, "a session's participants keep their join order")
	s.Equal("app-1", got[1].AppID)
	s.Equal(ids[total-1], got[2].SessionID, "the remaining chunk's rows follow")
	s.Equal(original, ids, "the caller's slice is not reordered")
	s.mockDBClient.AssertExpectations(s.T())
}

func (s *ParticipantStoreTestSuite) TestListBySessionIDs_QueryError() {
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), participantsBySessionIDsQuery(1),
		"sess-1", testDeploymentID).Return(nil, errors.New("db down"))

	got, err := s.store.ListBySessionIDs(context.Background(), []string{"sess-1"})

	s.Error(err)
	s.Nil(got)
}

func (s *ParticipantStoreTestSuite) TestDeleteParticipantByTokenFamily_ReturnsTheRemovedParticipant() {
	joined := time.Unix(1700000000, 0).UTC()
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryDeleteParticipantByTokenFamily,
		"sess-1", "tfid-1", testDeploymentID).
		Return([]map[string]interface{}{{"session_id": "sess-1", "app_id": "app-1", "ou_id": "ou-1",
			"tfid": "tfid-1", "first_joined_at": joined, "last_active_at": joined}}, nil)

	got, err := s.store.DeleteParticipantByTokenFamily(context.Background(), "sess-1", "tfid-1")

	s.NoError(err)
	s.Equal([]Participant{{SessionID: "sess-1", AppID: "app-1", OUID: "ou-1", TokenFamilyID: "tfid-1",
		FirstJoinedAt: joined, LastActiveAt: joined}}, got)
}

func (s *ParticipantStoreTestSuite) TestDeleteParticipantByTokenFamily_Errors() {
	s.Run("query", func() {
		s.SetupTest()
		s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
		s.mockDBClient.On("QueryContext", context.Background(), queryDeleteParticipantByTokenFamily,
			"sess-1", "tfid-1", testDeploymentID).Return(nil, errors.New("db down"))

		_, err := s.store.DeleteParticipantByTokenFamily(context.Background(), "sess-1", "tfid-1")

		s.ErrorContains(err, "failed to delete session participant by token family")
	})
	s.Run("row", func() {
		s.SetupTest()
		s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
		s.mockDBClient.On("QueryContext", context.Background(), queryDeleteParticipantByTokenFamily,
			"sess-1", "tfid-1", testDeploymentID).Return([]map[string]interface{}{{"session_id": 7}}, nil)

		_, err := s.store.DeleteParticipantByTokenFamily(context.Background(), "sess-1", "tfid-1")

		s.Error(err)
	})
	s.Run("client", func() {
		s.SetupTest()
		s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(nil, errors.New("no client"))

		_, err := s.store.DeleteParticipantByTokenFamily(context.Background(), "sess-1", "tfid-1")

		s.ErrorContains(err, "failed to get database client")
	})
}

// The participant holding a token family is found in a session of any subject, or nil when none holds it.
func (s *ParticipantStoreTestSuite) TestGetParticipantByTokenFamily() {
	joined := time.Unix(1700000000, 0).UTC()
	s.Run("found", func() {
		s.SetupTest()
		s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
		s.mockDBClient.On("QueryContext", context.Background(), queryGetParticipantByTokenFamily,
			"tfid-1", testDeploymentID).
			Return([]map[string]interface{}{{"session_id": "sess-1", "app_id": "app-1", "ou_id": "",
				"tfid": "tfid-1", "first_joined_at": joined, "last_active_at": joined}}, nil)

		got, err := s.store.GetParticipantByTokenFamily(context.Background(), "tfid-1")

		s.NoError(err)
		s.Equal(&Participant{SessionID: "sess-1", AppID: "app-1", TokenFamilyID: "tfid-1",
			FirstJoinedAt: joined, LastActiveAt: joined}, got)
	})
	s.Run("none", func() {
		s.SetupTest()
		s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
		s.mockDBClient.On("QueryContext", context.Background(), queryGetParticipantByTokenFamily,
			"tfid-1", testDeploymentID).Return([]map[string]interface{}{}, nil)

		got, err := s.store.GetParticipantByTokenFamily(context.Background(), "tfid-1")

		s.NoError(err)
		s.Nil(got)
	})
	s.Run("query", func() {
		s.SetupTest()
		s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
		s.mockDBClient.On("QueryContext", context.Background(), queryGetParticipantByTokenFamily,
			"tfid-1", testDeploymentID).Return(nil, errors.New("db down"))

		_, err := s.store.GetParticipantByTokenFamily(context.Background(), "tfid-1")

		s.ErrorContains(err, "failed to get participant by token family")
	})
	s.Run("row", func() {
		s.SetupTest()
		s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
		s.mockDBClient.On("QueryContext", context.Background(), queryGetParticipantByTokenFamily,
			"tfid-1", testDeploymentID).Return([]map[string]interface{}{{"session_id": 7}}, nil)

		_, err := s.store.GetParticipantByTokenFamily(context.Background(), "tfid-1")

		s.Error(err)
	})
	s.Run("client", func() {
		s.SetupTest()
		s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(nil, errors.New("no client"))

		_, err := s.store.GetParticipantByTokenFamily(context.Background(), "tfid-1")

		s.ErrorContains(err, "failed to get database client")
	})
}

func (s *ParticipantStoreTestSuite) TestLockSession_ReturnsTheSessionWhileItExists() {
	base := time.Unix(1700000000, 0).UTC()
	for _, tc := range []struct {
		name string
		rows []map[string]interface{}
		want bool
	}{
		{"exists", []map[string]interface{}{liveSessionRow("sess-1", base)}, true},
		{"gone", []map[string]interface{}{}, false},
	} {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
			s.mockDBClient.On("QueryContext", context.Background(), queryLockSession, "sess-1", testDeploymentID).
				Return(tc.rows, nil)

			sess, err := s.store.LockSession(context.Background(), "sess-1")

			s.Require().NoError(err)
			if !tc.want {
				s.Nil(sess)
				return
			}
			s.Require().NotNil(sess)
			s.Equal("sess-1", sess.SessionID)
			s.Equal(base.Add(8*time.Hour), sess.AbsoluteExpiresAt, "the lock returns the deadlines it's judged by")
		})
	}
}

func (s *ParticipantStoreTestSuite) TestLockSessionForDelete_ReturnsTheSessionWhileItExists() {
	for _, tc := range []struct {
		name string
		rows []map[string]interface{}
		want bool
	}{
		{"exists", []map[string]interface{}{liveSessionRow("sess-1", time.Unix(1700000000, 0).UTC())}, true},
		{"gone", []map[string]interface{}{}, false},
	} {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
			s.mockDBClient.On("QueryContext", context.Background(), queryLockSessionForDelete, "sess-1",
				testDeploymentID).Return(tc.rows, nil)

			sess, err := s.store.LockSessionForDelete(context.Background(), "sess-1")

			s.Require().NoError(err)
			if !tc.want {
				s.Nil(sess)
				return
			}
			s.Require().NotNil(sess)
			s.Equal("user-1", sess.SubjectID)
		})
	}
}

func (s *ParticipantStoreTestSuite) TestLockSessionForDelete_DBError() {
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryLockSessionForDelete, "sess-1", testDeploymentID).
		Return(nil, errors.New("db down"))

	sess, err := s.store.LockSessionForDelete(context.Background(), "sess-1")

	s.ErrorContains(err, "failed to lock session for delete")
	s.Nil(sess)
}

func (s *ParticipantStoreTestSuite) TestLockSession_DBError() {
	s.mockDBProvider.On("GetRuntimePersistentDBClient").Return(s.mockDBClient, nil)
	s.mockDBClient.On("QueryContext", context.Background(), queryLockSession, "sess-1", testDeploymentID).
		Return(nil, errors.New("db down"))

	sess, err := s.store.LockSession(context.Background(), "sess-1")

	s.ErrorContains(err, "failed to lock session")
	s.Nil(sess)
}
