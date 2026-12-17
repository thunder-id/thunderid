// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package deliverystore

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/config"
	dbmodel "github.com/thunder-id/thunderid/internal/system/database/model"
	"github.com/thunder-id/thunderid/internal/system/database/provider"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
)

const (
	deploymentID = "test-deployment"
	subscriberID = "webhook-fanout"
	workerA      = "worker-a"
	workerB      = "worker-b"
)

// StoreTestSuite runs the store against a SQLite runtime persistent database built from the schema script.
type StoreTestSuite struct {
	suite.Suite
	store eventbus.DeliveryStore
	now   time.Time
}

func TestStoreTestSuite(t *testing.T) {
	suite.Run(t, new(StoreTestSuite))
}

func (s *StoreTestSuite) SetupSuite() {
	config.ResetServerRuntime()
	s.Require().NoError(config.InitializeServerRuntime(s.T().TempDir(), &config.Config{
		Database: config.DatabaseConfig{
			Config:            sqlite("config.db"),
			RuntimeTransient:  sqlite("runtime_transient.db"),
			Entity:            sqlite("entity.db"),
			RuntimePersistent: sqlite("runtime_persistent.db"),
		},
	}))
	client, err := provider.GetDBProvider().GetRuntimePersistentDBClient()
	s.Require().NoError(err)
	for _, statement := range eventDeliverySchema(s.T()) {
		_, err := client.Execute(dbmodel.DBQuery{ID: "TEST-SCHEMA", Query: statement})
		s.Require().NoError(err)
	}
	s.store = New()
}

func (s *StoreTestSuite) TearDownSuite() {
	config.ResetServerRuntime()
}

func (s *StoreTestSuite) SetupTest() {
	client, err := provider.GetDBProvider().GetRuntimePersistentDBClient()
	s.Require().NoError(err)
	_, err = client.Execute(dbmodel.DBQuery{ID: "TEST-CLEAN", Query: `DELETE FROM "EVENT_DELIVERY"`})
	s.Require().NoError(err)
	s.now = time.Now().UTC().Truncate(time.Second)
}

// sqlite returns a SQLite data source at path under the server home.
func sqlite(path string) config.DataSource {
	return config.DataSource{Type: "sqlite", SQLite: config.SQLiteDataSource{Path: path}}
}

// eventDeliverySchema returns the EVENT_DELIVERY statements of the SQLite schema script.
func eventDeliverySchema(t *testing.T) []string {
	script, err := os.ReadFile("../../../../dbscripts/runtime_persistent/sqlite.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, text, found := strings.Cut(string(script), `-- Table to store at-least-once event deliveries`)
	if !found {
		t.Fatal("EVENT_DELIVERY is not in the schema script")
	}
	_, text, _ = strings.Cut(text, "\n"+"CREATE TABLE")
	text = "CREATE TABLE" + text
	var statements []string
	for _, statement := range strings.Split(text, ";") {
		if statement = strings.TrimSpace(statement); statement != "" && !strings.HasPrefix(statement, "--") {
			statements = append(statements, statement)
		}
		if strings.Contains(statement, "idx_event_delivery_due") {
			break
		}
	}
	return statements
}

func (s *StoreTestSuite) insert(id string) {
	s.Require().NoError(s.store.Insert(context.Background(), deploymentID, []eventbus.DeliveryRow{{
		ID: id, EventID: "event-" + id, SubscriberID: subscriberID,
		Envelope: []byte(`{"id":"event-` + id + `"}`), Payload: []byte(`{"value":"` + id + `"}`),
	}}, s.now))
}

func (s *StoreTestSuite) claim(worker string, at time.Time) *eventbus.DeliveryRow {
	row, err := s.store.Claim(context.Background(), deploymentID, subscriberID, worker, at, at.Add(time.Minute))
	s.Require().NoError(err)
	return row
}

func (s *StoreTestSuite) TestARecordedRowIsClaimedOnceAndRemoved() {
	s.insert("r1")

	row := s.claim(workerA, s.now)
	s.Require().NotNil(row)
	s.Equal(eventbus.DeliveryRow{ID: "r1", EventID: "event-r1", SubscriberID: subscriberID,
		Envelope: []byte(`{"id":"event-r1"}`), Payload: []byte(`{"value":"r1"}`), Attempts: 1}, *row)
	s.Nil(s.claim(workerB, s.now), "a live claim is not claimed again")

	s.Require().NoError(s.store.Remove(context.Background(), deploymentID, "r1", workerA))
	s.Nil(s.claim(workerB, s.now.Add(time.Hour)))
}

func (s *StoreTestSuite) TestTheOldestDueRowIsClaimedFirst() {
	s.insert("r1")
	s.now = s.now.Add(time.Second)
	s.insert("r2")

	s.Equal("r1", s.claim(workerA, s.now).ID)
	s.Equal("r2", s.claim(workerA, s.now).ID)
}

func (s *StoreTestSuite) TestAnExpiredClaimIsClaimedByAnotherWorker() {
	s.insert("r1")
	s.Require().NotNil(s.claim(workerA, s.now))

	row := s.claim(workerB, s.now.Add(2*time.Minute))

	s.Require().NotNil(row)
	s.Equal(2, row.Attempts)
	s.Require().NoError(s.store.Remove(context.Background(), deploymentID, "r1", workerA))
	s.NotNil(s.claim(workerB, s.now.Add(10*time.Minute)), "a stale worker cannot remove a row it lost")
}

func (s *StoreTestSuite) TestAReleasedRowIsDueAtItsNextAttempt() {
	s.insert("r1")
	s.Require().NotNil(s.claim(workerA, s.now))

	s.Require().NoError(s.store.Release(context.Background(), deploymentID, "r1", workerA,
		s.now.Add(time.Minute), "receiver unavailable"))

	s.Nil(s.claim(workerB, s.now.Add(30*time.Second)))
	s.NotNil(s.claim(workerB, s.now.Add(time.Minute)))
}

func (s *StoreTestSuite) TestAFailedRowIsNeverClaimedAgain() {
	s.insert("r1")
	s.Require().NotNil(s.claim(workerA, s.now))

	s.Require().NoError(s.store.Fail(context.Background(), deploymentID, "r1", workerA, strings.Repeat("x", 2000)))

	s.Nil(s.claim(workerB, s.now.Add(time.Hour)))
}

func (s *StoreTestSuite) TestRowsAreScopedToTheirDeploymentAndSubscriber() {
	s.insert("r1")

	row, err := s.store.Claim(context.Background(), "other-deployment", subscriberID, workerA, s.now, s.now)
	s.Require().NoError(err)
	s.Nil(row)
	row, err = s.store.Claim(context.Background(), deploymentID, "audit-store", workerA, s.now, s.now)
	s.Require().NoError(err)
	s.Nil(row)
}
