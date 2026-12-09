// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package flowhandoff

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/config"
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/database/providermock"
)

const testDeploymentID = "test-deployment"

type HandoffStoreTestSuite struct {
	suite.Suite
	client *providermock.DBClientInterfaceMock
	store  *handoffStore
	now    time.Time
}

func TestHandoffStoreTestSuite(t *testing.T) {
	suite.Run(t, new(HandoffStoreTestSuite))
}

func (s *HandoffStoreTestSuite) SetupTest() {
	config.ResetServerRuntime()
	s.Require().NoError(config.InitializeServerRuntime("/tmp/test", &config.Config{
		Server: engineconfig.ServerConfig{Identifier: testDeploymentID}}))
	s.T().Cleanup(config.ResetServerRuntime)
	s.client = providermock.NewDBClientInterfaceMock(s.T())
	dbProvider := providermock.NewDBProviderInterfaceMock(s.T())
	dbProvider.On("GetRuntimePersistentDBClient").Return(s.client, nil).Maybe()
	s.store = &handoffStore{dbProvider: dbProvider}
	s.now = time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
}

func (s *HandoffStoreTestSuite) row() map[string]interface{} {
	return map[string]interface{}{
		"id": "inv-1", "ou_id": testOUID, "flow_id": testFlowID, "status": "PENDING", "revision": int64(3),
		"expires_at": s.now.Add(time.Hour), "created_at": s.now,
		"expiry_time": s.now.Add(2 * time.Hour), "context": "sealed",
		"data": []byte(`{"flowType":"INVITATION","initiatorType":"user","initiatorId":"admin",` +
			`"userType":"person","contactAttribute":"email",` +
			`"contactValue":"` + testContact +
			`","channel":"EMAIL","tokenHash":"hash","originExecutionId":"exec-0",` +
			`"resumedExecutionId":"exec-1","sentAt":"2026-11-30T09:00:00Z","resendCount":1}`),
	}
}

func (s *HandoffStoreTestSuite) invitation() *HandoffRecord {
	return &HandoffRecord{
		ID: "inv-1", OUID: testOUID, FlowID: testFlowID, UserType: "person", ContactAttribute: "email",
		ContactValue: testContact,
		Channel:      "EMAIL", InitiatorType: "user", InitiatorID: "admin", FlowType: providers.FlowTypeInvitation,
		Handoff: "sealed", Status: StatusPending, Revision: 3, TokenHash: "hash", OriginExecutionID: "exec-0",
		ResumedExecutionID: "exec-1",
		SentAt:             s.now, ExpiresAt: s.now.Add(time.Hour), ResendCount: 1, CreatedAt: s.now,
		ExpiryTime: s.now.Add(2 * time.Hour),
	}
}

func (s *HandoffStoreTestSuite) TestGetHandoff_ReadsColumnsAndData() {
	s.client.On("QueryContext", mock.Anything, queryGetHandoff, "inv-1", testDeploymentID).
		Return([]map[string]interface{}{s.row()}, nil).Once()

	inv, err := s.store.GetHandoff(context.Background(), "inv-1")

	s.Require().NoError(err)
	s.Equal(s.invitation(), inv)
}

func (s *HandoffStoreTestSuite) TestGetHandoff_NotFound() {
	s.client.On("QueryContext", mock.Anything, queryGetHandoff, "inv-1", testDeploymentID).
		Return([]map[string]interface{}{}, nil).Once()

	_, err := s.store.GetHandoff(context.Background(), "inv-1")

	s.ErrorIs(err, errHandoffNotFound)
}

func (s *HandoffStoreTestSuite) TestGetHandoff_RefusesABadRow() {
	for name, change := range map[string]func(map[string]interface{}){
		"revision": func(row map[string]interface{}) { row["revision"] = "three" },
		"data":     func(row map[string]interface{}) { row["data"] = "{" },
		"status":   func(row map[string]interface{}) { row["status"] = "ARCHIVED" },
	} {
		s.Run(name, func() {
			s.SetupTest()
			row := s.row()
			change(row)
			s.client.On("QueryContext", mock.Anything, queryGetHandoff, "inv-1", testDeploymentID).
				Return([]map[string]interface{}{row}, nil).Once()

			_, err := s.store.GetHandoff(context.Background(), "inv-1")

			s.Error(err)
		})
	}
}

func (s *HandoffStoreTestSuite) TestGetPendingHandoff_MatchesTheContactKeyAndFlow() {
	s.client.On("QueryContext", mock.Anything, queryGetPendingHandoff, testOUID, "email:"+testContact,
		testFlowID, testDeploymentID).Return([]map[string]interface{}{s.row()}, nil).Once()

	inv, err := s.store.GetPendingHandoff(context.Background(), testOUID, contactKey("email", testContact),
		testFlowID)

	s.Require().NoError(err)
	s.Equal("inv-1", inv.ID)
	s.Equal(testFlowID, inv.FlowID)
}

func (s *HandoffStoreTestSuite) TestCreateHandoff_KeepsIndexedFieldsAsColumnsAndTheRestAsData() {
	var data string
	s.client.On("ExecuteContext", mock.Anything, queryCreateHandoff, "inv-1", testOUID, testFlowID, "PENDING",
		int64(3), s.now.Add(time.Hour), s.now, s.now.Add(2*time.Hour), mock.Anything, "email:"+testContact, "sealed",
		testDeploymentID).
		Run(func(args mock.Arguments) { data = args.String(10) }).Return(int64(1), nil).Once()

	s.Require().NoError(s.store.CreateHandoff(context.Background(), s.invitation()))

	s.JSONEq(`{"flowType":"INVITATION","initiatorType":"user","initiatorId":"admin",`+
		`"userType":"person","contactAttribute":"email",`+
		`"contactValue":"`+testContact+`","channel":"EMAIL",`+
		`"tokenHash":"hash","originExecutionId":"exec-0",`+
		`"resumedExecutionId":"exec-1","sentAt":"2026-11-30T09:00:00Z","resendCount":1}`, data)
}

func (s *HandoffStoreTestSuite) TestCreateHandoff_ALinkWithNoContactHasNoContactKey() {
	inv := s.invitation()
	inv.ContactAttribute, inv.ContactValue = "", ""
	s.client.On("ExecuteContext", append(append([]interface{}{mock.Anything, queryCreateHandoff},
		anyArgs(9)...), "", "sealed", testDeploymentID)...).Return(int64(1), nil).Once()

	s.NoError(s.store.CreateHandoff(context.Background(), inv))
}

func (s *HandoffStoreTestSuite) TestUpdateHandoff_KeepsTheStateOfAPendingInvitation() {
	renewed := s.invitation()
	s.client.On("ExecuteContext", append([]interface{}{mock.Anything, queryUpdateHandoff, "inv-1", "PENDING"},
		anyArgs(5)...)...).Return(int64(1), nil).Once()

	written, err := s.store.UpdateHandoff(context.Background(), renewed, 3)

	s.Require().NoError(err)
	s.True(written)
}

func (s *HandoffStoreTestSuite) TestUpdateHandoff_ClosingDropsTheHandoff() {
	closed := s.invitation()
	closed.Status = StatusRevoked
	closed.ClosedAt = s.now
	for name, rows := range map[string]int64{"written": 1, "changed meanwhile": 0} {
		s.Run(name, func() {
			s.SetupTest()
			s.client.On("ExecuteContext", mock.Anything, queryCloseHandoff, "inv-1", "REVOKED",
				s.now.Add(time.Hour), s.now.Add(2*time.Hour), mock.MatchedBy(func(data string) bool {
					return strings.Contains(data, `"closedAt":"2026-11-30T09:00:00Z"`)
				}), int64(3), testDeploymentID).Return(rows, nil).Once()

			written, err := s.store.UpdateHandoff(context.Background(), closed, 3)

			s.Require().NoError(err)
			s.Equal(rows == 1, written)
		})
	}
}

func (s *HandoffStoreTestSuite) TestListHandoffs_FiltersAndPages() {
	where := typeCondition + " AND OU_ID IN ($1, $2) AND STATUS = 'PENDING' AND EXPIRES_AT > $3 " +
		"AND DEPLOYMENT_ID = $4"
	row := s.row()
	delete(row, "context")
	s.client.On("QueryContext", mock.Anything, queryCountHandoffs(where), "ou-1", "ou-2", s.now,
		testDeploymentID).Return([]map[string]interface{}{{"total": int64(7)}}, nil).Once()
	s.client.On("QueryContext", mock.Anything, queryListHandoffs(where, 5), "ou-1", "ou-2", s.now,
		testDeploymentID, 2, 4).Return([]map[string]interface{}{row}, nil).Once()

	invitations, total, err := s.store.ListHandoffs(context.Background(), storeListFilter{
		OUIDs: []string{"ou-1", "ou-2"}, Status: StatusPending, Now: s.now, Limit: 2, Offset: 4})

	s.Require().NoError(err)
	s.Equal(7, total)
	s.Require().Len(invitations, 1)
	s.Empty(invitations[0].Handoff, "a list does not read the handoff")
}

func (s *HandoffStoreTestSuite) TestBuildListCondition() {
	for name, tc := range map[string]struct {
		filter storeListFilter
		where  string
		args   []interface{}
	}{
		"every unit, any status but draft": {
			where: typeCondition + " AND STATUS <> 'DRAFT' AND DEPLOYMENT_ID = $1",
			args:  []interface{}{testDeploymentID},
		},
		"expired": {
			filter: storeListFilter{Status: StatusExpired, Now: s.now},
			where: typeCondition + " AND (STATUS = 'EXPIRED' OR (STATUS = 'PENDING' AND " +
				"EXPIRES_AT <= $1)) AND DEPLOYMENT_ID = $2",
			args: []interface{}{s.now, testDeploymentID},
		},
		"a closed status in one unit": {
			filter: storeListFilter{OUIDs: []string{"ou-1"}, Status: StatusRevoked},
			where:  typeCondition + " AND OU_ID IN ($1) AND STATUS = $2 AND DEPLOYMENT_ID = $3",
			args:   []interface{}{"ou-1", "REVOKED", testDeploymentID},
		},
		"a contact": {
			filter: storeListFilter{Contact: "alex@example.com"},
			where: typeCondition + ` AND LOWER(CONTACT_KEY) LIKE $1 ESCAPE '\' AND STATUS <> 'DRAFT' ` +
				"AND DEPLOYMENT_ID = $2",
			args: []interface{}{"%:alex@example.com", testDeploymentID},
		},
		"a contact prefix with wildcards in it": {
			filter: storeListFilter{Contact: `a_b%c\`, ContactPrefix: true},
			where: typeCondition + ` AND LOWER(CONTACT_KEY) LIKE $1 ESCAPE '\' AND STATUS <> 'DRAFT' ` +
				"AND DEPLOYMENT_ID = $2",
			args: []interface{}{`%:a\_b\%c\\%`, testDeploymentID},
		},
	} {
		s.Run(name, func() {
			where, args := buildListCondition(tc.filter, testDeploymentID)

			s.Equal(tc.where, where)
			s.Equal(tc.args, args)
		})
	}
}

func (s *HandoffStoreTestSuite) TestWriteDraft_WritesTheStatusAndHandoff() {
	for name, rows := range map[string]int64{"written": 1, "sent meanwhile": 0} {
		s.Run(name, func() {
			s.SetupTest()
			s.client.On("ExecuteContext", mock.Anything, queryWriteDraft, "inv-1", testOUID, testFlowID,
				"PENDING", "email:"+testContact, s.now.Add(time.Hour),
				s.now.Add(2*time.Hour), mock.Anything, "sealed", testDeploymentID).Return(rows, nil).Once()

			written, err := s.store.WriteDraft(context.Background(), s.invitation())

			s.Require().NoError(err)
			s.Equal(rows == 1, written)
		})
	}
}

func (s *HandoffStoreTestSuite) TestWriteDraft_AStoreFailureIsReported() {
	s.client.On("ExecuteContext", append([]interface{}{mock.Anything, queryWriteDraft}, anyArgs(10)...)...).
		Return(int64(0), errors.New("down")).Once()

	_, err := s.store.WriteDraft(context.Background(), s.invitation())

	s.Error(err)
}

func (s *HandoffStoreTestSuite) TestGetHandoff_ReadsADraft() {
	row := s.row()
	row["status"] = "DRAFT"
	s.client.On("QueryContext", mock.Anything, queryGetHandoff, "inv-1", testDeploymentID).
		Return([]map[string]interface{}{row}, nil).Once()

	inv, err := s.store.GetHandoff(context.Background(), "inv-1")

	s.Require().NoError(err)
	s.Equal(statusDraft, inv.Status)
}

// anyArgs returns n argument matchers that match anything.
func anyArgs(n int) []interface{} {
	args := make([]interface{}, n)
	for i := range args {
		args[i] = mock.Anything
	}
	return args
}
