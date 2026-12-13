// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package provider

import (
	"database/sql"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/database/model"
)

type DBProviderTestSuite struct {
	suite.Suite
	mockDB sqlmock.Sqlmock
}

func TestDBProviderTestSuite(t *testing.T) {
	suite.Run(t, new(DBProviderTestSuite))
}

func (suite *DBProviderTestSuite) SetupTest() {
	_, mock, err := sqlmock.New()
	suite.Require().NoError(err)
	suite.mockDB = mock

	// Reset global config before each test
	config.ResetServerRuntime()

	// Initialize a dummy config
	dummyConfig := &config.Config{
		Database: config.DatabaseConfig{
			Config: config.DataSource{
				Type: "postgres", Postgres: config.PostgresDataSource{Name: "identity"},
			},
			RuntimeTransient: config.DataSource{
				Type: "postgres", Postgres: config.PostgresDataSource{Name: "runtime"},
			},
			Entity: config.DataSource{
				Type: "postgres", Postgres: config.PostgresDataSource{Name: "entity"},
			},
			RuntimePersistent: config.DataSource{
				Type: "postgres", Postgres: config.PostgresDataSource{Name: "operation"},
			},
		},
	}
	err = config.InitializeServerRuntime(".", dummyConfig)
	suite.Require().NoError(err)
}

func (suite *DBProviderTestSuite) TearDownTest() {
	config.ResetServerRuntime()
}

func (suite *DBProviderTestSuite) TestGetEntityDBTransactioner_Success() {
	// Create a mock DB connection
	db, _, err := sqlmock.New()
	suite.Require().NoError(err)
	defer func() {
		_ = db.Close()
	}()

	// Manually construct the provider with an initialized client
	provider := &dbProvider{
		entityClient: NewDBClient(model.NewDB(db), "postgres", "entity", retryConfig{}),
	}

	// Test getting the transactioner
	txer, err := provider.GetEntityDBTransactioner()
	suite.NoError(err)
	suite.NotNil(txer)
}

func (suite *DBProviderTestSuite) TestGetRuntimeTransientDBTransactioner_Success() {
	// Create a mock DB connection
	db, _, err := sqlmock.New()
	suite.Require().NoError(err)
	defer func() {
		_ = db.Close()
	}()

	// Manually construct the provider with an initialized client
	provider := &dbProvider{
		runtimeTransientClient: NewDBClient(model.NewDB(db), "postgres", "runtime", retryConfig{}),
	}

	// Test getting the transactioner
	txer, err := provider.GetRuntimeTransientDBTransactioner()
	suite.NoError(err)
	suite.NotNil(txer)
}

func (suite *DBProviderTestSuite) TestGetRuntimePersistentDBTransactioner_Success() {
	// Create a mock DB connection
	db, _, err := sqlmock.New()
	suite.Require().NoError(err)
	defer func() {
		_ = db.Close()
	}()

	// Manually construct the provider with an initialized client
	provider := &dbProvider{
		runtimePersistentClient: NewDBClient(model.NewDB(db), "postgres", "operation", retryConfig{}),
	}

	// Test getting the transactioner
	txer, err := provider.GetRuntimePersistentDBTransactioner()
	suite.NoError(err)
	suite.NotNil(txer)
}

func (suite *DBProviderTestSuite) newPingMonitoredDB() (*sql.DB, sqlmock.Sqlmock) {
	db, mock, err := sqlmock.New(sqlmock.MonitorPingsOption(true))
	suite.Require().NoError(err)
	return db, mock
}

func (suite *DBProviderTestSuite) TestInitializeClient_UsesExternalDB() {
	db, mock := suite.newPingMonitoredDB()
	mock.ExpectPing()
	provider := &dbProvider{externalDBs: map[string]*sql.DB{DBNameEntity: db}}

	var client DBClientInterface
	err := provider.initializeClient(&client, config.GetServerRuntime().Config.Database.Entity, DBNameEntity)

	suite.Require().NoError(err)
	dbClient, ok := client.(*DBClient)
	suite.Require().True(ok)
	suite.Same(db, dbClient.db.GetSQLDB())
	suite.NoError(mock.ExpectationsWereMet())
}

func (suite *DBProviderTestSuite) TestInitializeClient_ExternalDBPingFailureLeavesItOpen() {
	db, mock := suite.newPingMonitoredDB()
	mock.ExpectPing().WillReturnError(errors.New("unreachable"))
	provider := &dbProvider{externalDBs: map[string]*sql.DB{DBNameConfig: db}}

	var client DBClientInterface
	err := provider.initializeClient(&client, config.GetServerRuntime().Config.Database.Config, DBNameConfig)

	suite.Error(err)
	suite.Nil(client)
	// An unexpected Close would have failed ExpectationsWereMet.
	suite.NoError(mock.ExpectationsWereMet())
}

func (suite *DBProviderTestSuite) TestClose_LeavesExternalDBOpen() {
	externalDB, externalMock := suite.newPingMonitoredDB()
	ownedDB, ownedMock, err := sqlmock.New()
	suite.Require().NoError(err)
	ownedMock.ExpectClose()
	provider := &dbProvider{
		externalDBs:  map[string]*sql.DB{DBNameEntity: externalDB},
		entityClient: NewDBClient(model.NewDB(externalDB), "postgres", DBNameEntity, retryConfig{}),
		configClient: NewDBClient(model.NewDB(ownedDB), "postgres", DBNameConfig, retryConfig{}),
	}

	suite.NoError(provider.Close())

	suite.Nil(provider.entityClient)
	suite.Nil(provider.configClient)
	suite.NoError(externalMock.ExpectationsWereMet())
	suite.NoError(ownedMock.ExpectationsWereMet())
}

func (suite *DBProviderTestSuite) TestSetExternalDB() {
	db, _ := suite.newPingMonitoredDB()
	defer func() {
		externalDBs = map[string]*sql.DB{}
	}()

	suite.NoError(SetExternalDB(DBNameRuntimePersistent, db))
	suite.Same(db, externalDBs[DBNameRuntimePersistent])
}

func (suite *DBProviderTestSuite) TestSetExternalDB_RejectsInvalidInput() {
	db, _ := suite.newPingMonitoredDB()
	defer func() {
		externalDBs = map[string]*sql.DB{}
	}()

	suite.Error(SetExternalDB(DBNameConfig, nil))
	suite.Error(SetExternalDB("unknown", db))
	suite.Empty(externalDBs)
}

func (suite *DBProviderTestSuite) TestSetExternalDB_RejectsAfterInitialization() {
	db, _ := suite.newPingMonitoredDB()
	instance = &dbProvider{}
	defer func() {
		instance = nil
		externalDBs = map[string]*sql.DB{}
	}()

	suite.Error(SetExternalDB(DBNameConfig, db))
	suite.Empty(externalDBs)
}
