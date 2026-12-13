// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package provider provides functionality for managing database connections and clients.
package provider

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"path"
	"sync"
	"time"

	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/database/model"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/transaction"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

const (
	dataSourceTypePostgres = "postgres"
	dataSourceTypeSQLite   = "sqlite"
)

// Names of the databases the provider serves, as used in transaction keys and SetExternalDB.
const (
	// DBNameConfig is the config database.
	DBNameConfig = "config"
	// DBNameRuntimeTransient is the runtime transient database.
	DBNameRuntimeTransient = "runtime_transient"
	// DBNameEntity is the entity database.
	DBNameEntity = "entity"
	// DBNameRuntimePersistent is the runtime persistent database.
	DBNameRuntimePersistent = "runtime_persistent"
)

// dbConfig represents the local database configuration.
type dbConfig struct {
	dsn        string
	driverName string
}

// DBProviderInterface defines the interface for getting database clients and transactioners.
type DBProviderInterface interface {
	GetConfigDBClient() (DBClientInterface, error)
	GetRuntimeTransientDBClient() (DBClientInterface, error)
	GetEntityDBClient() (DBClientInterface, error)
	GetRuntimePersistentDBClient() (DBClientInterface, error)
	GetConfigDBTransactioner() (providers.Transactioner, error)
	GetEntityDBTransactioner() (providers.Transactioner, error)
	GetRuntimeTransientDBTransactioner() (providers.Transactioner, error)
	GetRuntimePersistentDBTransactioner() (providers.Transactioner, error)
}

// DBProviderCloser is a separate interface for closing the provider.
// Only the lifecycle manager should use this interface.
type DBProviderCloser interface {
	Close() error
}

// dbProvider is the implementation of DBProviderInterface.
type dbProvider struct {
	configClient            DBClientInterface
	configMutex             sync.RWMutex
	runtimeTransientClient  DBClientInterface
	runtimeTransientMutex   sync.RWMutex
	entityClient            DBClientInterface
	entityMutex             sync.RWMutex
	runtimePersistentClient DBClientInterface
	runtimePersistentMutex  sync.RWMutex
	externalDBs             map[string]*sql.DB
}

var (
	instance      *dbProvider
	once          sync.Once
	externalDBs   = map[string]*sql.DB{}
	externalMutex sync.Mutex
)

// initDBProvider initializes the singleton instance of DBProvider.
func initDBProvider() {
	once.Do(func() {
		externalMutex.Lock()
		instance = &dbProvider{externalDBs: maps.Clone(externalDBs)}
		externalMutex.Unlock()
		instance.initializeAllClients()
	})
}

// SetExternalDB makes the provider use db, a connection pool its caller owns, for the named database
// instead of opening one from the server config. The datasource type in the server config must still
// match db, since it selects the SQL dialect. It must be called before the provider is first used.
// The provider applies no pool settings or connection options to db and never closes it.
func SetExternalDB(dbName string, db *sql.DB) error {
	if db == nil {
		return errors.New("external database is nil")
	}
	switch dbName {
	case DBNameConfig, DBNameRuntimeTransient, DBNameEntity, DBNameRuntimePersistent:
	default:
		return fmt.Errorf("unknown database %q", dbName)
	}

	externalMutex.Lock()
	defer externalMutex.Unlock()
	if instance != nil {
		return errors.New("database provider is already initialized")
	}
	externalDBs[dbName] = db
	return nil
}

// GetDBProvider returns the instance of DBProvider.
func GetDBProvider() DBProviderInterface {
	initDBProvider()
	return instance
}

// GetDBProviderCloser returns the DBProvider with closing capability.
// This should only be called from the main lifecycle manager.
func GetDBProviderCloser() DBProviderCloser {
	initDBProvider()
	return instance
}

// GetConfigDBClient returns a database client for config datasource.
// Not required to close the returned client manually since it manages its own connection pool.
func (d *dbProvider) GetConfigDBClient() (DBClientInterface, error) {
	configDBConfig := config.GetServerRuntime().Config.Database.Config
	return d.getOrInitClient(&d.configClient, &d.configMutex, configDBConfig, DBNameConfig)
}

// GetRuntimeTransientDBClient returns a database client for the runtime transient datasource.
// Not required to close the returned client manually since it manages its own connection pool.
func (d *dbProvider) GetRuntimeTransientDBClient() (DBClientInterface, error) {
	runtimeTransientDBConfig := config.GetServerRuntime().Config.Database.RuntimeTransient
	return d.getOrInitClient(
		&d.runtimeTransientClient, &d.runtimeTransientMutex, runtimeTransientDBConfig, DBNameRuntimeTransient)
}

// GetEntityDBClient returns a database client for the entity datasource.
// Not required to close the returned client manually since it manages its own connection pool.
func (d *dbProvider) GetEntityDBClient() (DBClientInterface, error) {
	entityDBConfig := config.GetServerRuntime().Config.Database.Entity
	return d.getOrInitClient(&d.entityClient, &d.entityMutex, entityDBConfig, DBNameEntity)
}

// GetRuntimePersistentDBClient returns a database client for the runtime persistent datasource.
// Not required to close the returned client manually since it manages its own connection pool.
func (d *dbProvider) GetRuntimePersistentDBClient() (DBClientInterface, error) {
	runtimePersistentDBConfig := config.GetServerRuntime().Config.Database.RuntimePersistent
	return d.getOrInitClient(
		&d.runtimePersistentClient, &d.runtimePersistentMutex, runtimePersistentDBConfig, DBNameRuntimePersistent)
}

// GetConfigDBTransactioner returns a transactioner for the config database.
// The transactioner manages database transactions with automatic nesting detection.
func (d *dbProvider) GetConfigDBTransactioner() (providers.Transactioner, error) {
	return d.getTransactioner(d.GetConfigDBClient, DBNameConfig)
}

// GetEntityDBTransactioner returns a transactioner for the entity database.
// The transactioner manages database transactions with automatic nesting detection.
func (d *dbProvider) GetEntityDBTransactioner() (providers.Transactioner, error) {
	return d.getTransactioner(d.GetEntityDBClient, DBNameEntity)
}

// GetRuntimeTransientDBTransactioner returns a transactioner for the runtime transient database.
func (d *dbProvider) GetRuntimeTransientDBTransactioner() (providers.Transactioner, error) {
	// When the runtime store is Redis, a no-op transactioner is returned since Redis does
	// not support SQL-style transactions.
	if config.GetServerRuntime().Config.Database.RuntimeTransient.Type == DataSourceTypeRedis {
		return transaction.NewNoOpTransactioner(), nil
	}
	return d.getTransactioner(d.GetRuntimeTransientDBClient, DBNameRuntimeTransient)
}

// GetRuntimePersistentDBTransactioner returns a transactioner for the runtime persistent database.
// The transactioner manages database transactions with automatic nesting detection.
func (d *dbProvider) GetRuntimePersistentDBTransactioner() (providers.Transactioner, error) {
	return d.getTransactioner(d.GetRuntimePersistentDBClient, DBNameRuntimePersistent)
}

// getTransactioner is a helper method that creates a transactioner for a given database client.
func (d *dbProvider) getTransactioner(
	clientGetter func() (DBClientInterface, error),
	dbName string,
) (providers.Transactioner, error) {
	client, err := clientGetter()
	if err != nil {
		return nil, fmt.Errorf("failed to get %s database client: %w", dbName, err)
	}

	return client.GetTransactioner()
}

// initializeAllClients initializes config, runtime, and entity database clients at startup.
func (d *dbProvider) initializeAllClients() {
	// This runs outside any request, so context.Background() is used (no request trace ID).
	ctx := context.Background()
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "DBProvider"))

	configDBConfig := config.GetServerRuntime().Config.Database.Config
	err := d.initializeClient(&d.configClient, configDBConfig, DBNameConfig)
	if err != nil {
		logger.Error(ctx, "Failed to initialize config database client", log.Error(err))
	}

	runtimeTransientDBConfig := config.GetServerRuntime().Config.Database.RuntimeTransient
	if runtimeTransientDBConfig.Type != DataSourceTypeRedis {
		err = d.initializeClient(&d.runtimeTransientClient, runtimeTransientDBConfig, DBNameRuntimeTransient)
		if err != nil {
			logger.Error(ctx, "Failed to initialize runtime transient database client", log.Error(err))
		}
	}

	entityDBConfig := config.GetServerRuntime().Config.Database.Entity
	err = d.initializeClient(&d.entityClient, entityDBConfig, DBNameEntity)
	if err != nil {
		logger.Error(ctx, "Failed to initialize entity database client", log.Error(err))
	}

	runtimePersistentDBConfig := config.GetServerRuntime().Config.Database.RuntimePersistent
	if runtimePersistentDBConfig.Type != "" {
		err = d.initializeClient(&d.runtimePersistentClient, runtimePersistentDBConfig, DBNameRuntimePersistent)
		if err != nil {
			logger.Error(ctx, "Failed to initialize runtime persistent database client", log.Error(err))
		}
	}
}

// getOrInitClient gets or initializes a DB client with locking.
func (d *dbProvider) getOrInitClient(
	clientPtr *DBClientInterface,
	mutex *sync.RWMutex,
	dataSource config.DataSource,
	dbName string,
) (DBClientInterface, error) {
	// Return error if database type is not configured
	if dataSource.Type == "" {
		return nil, fmt.Errorf("database type is not configured")
	}
	// Redis runtime stores bypass the SQL client entirely
	if dataSource.Type == DataSourceTypeRedis {
		return nil, fmt.Errorf("runtime transient database is configured as Redis; use RedisProvider instead")
	}

	mutex.RLock()
	if *clientPtr != nil {
		client := *clientPtr
		mutex.RUnlock()
		return client, nil
	}
	mutex.RUnlock()

	mutex.Lock()
	defer mutex.Unlock()

	if *clientPtr != nil {
		return *clientPtr, nil
	}

	if err := d.initializeClient(clientPtr, dataSource, dbName); err != nil {
		return nil, err
	}

	return *clientPtr, nil
}

// initializeClient initializes a database client and assigns it to the provided pointer. It uses the
// external connection pool registered for dbName when there is one, and opens its own otherwise.
func (d *dbProvider) initializeClient(clientPtr *DBClientInterface, dataSource config.DataSource, dbName string) error {
	dbConfig := d.getDBConfig(dataSource)

	db, external := d.externalDBs[dbName]
	if external {
		if err := db.Ping(); err != nil {
			return fmt.Errorf("failed to ping external database %s: %w", dbName, err)
		}
	} else {
		var err error
		if db, err = d.openDB(dataSource, dbConfig, dbName); err != nil {
			return err
		}
	}

	*clientPtr = NewDBClient(model.NewDB(db), dbConfig.driverName, dbName, d.getRetryConfig(dataSource))
	return nil
}

// openDB opens a connection pool for the data source, configures it from the server config, and
// checks that the database is reachable.
func (d *dbProvider) openDB(dataSource config.DataSource, dbConfig dbConfig, dbName string) (*sql.DB, error) {
	db, err := sql.Open(dbConfig.driverName, dbConfig.dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to database %s: %w", dbName, err)
	}

	// Configure connection pool using values from the type-specific sub-config.
	var maxOpenConns, maxIdleConns, connMaxLifetime int
	switch dataSource.Type {
	case dataSourceTypePostgres:
		maxOpenConns = dataSource.Postgres.MaxOpenConns
		maxIdleConns = dataSource.Postgres.MaxIdleConns
		connMaxLifetime = dataSource.Postgres.ConnMaxLifetime
	case dataSourceTypeSQLite:
		maxOpenConns = dataSource.SQLite.MaxOpenConns
		maxIdleConns = dataSource.SQLite.MaxIdleConns
		connMaxLifetime = dataSource.SQLite.ConnMaxLifetime
	}
	db.SetMaxOpenConns(maxOpenConns)
	db.SetMaxIdleConns(maxIdleConns)
	db.SetConnMaxLifetime(time.Duration(connMaxLifetime) * time.Second)

	// Test the database connection.
	if err := db.Ping(); err != nil {
		if closeErr := db.Close(); closeErr != nil {
			return nil, fmt.Errorf("failed to ping database %s: %w (close error: %w)", dbName, err, closeErr)
		}
		return nil, fmt.Errorf("failed to ping database %s: %w", dbName, err)
	}

	// Enable foreign key constraints for SQLite databases
	if dbConfig.driverName == dataSourceTypeSQLite {
		_, err := db.Exec("PRAGMA foreign_keys = ON;")
		if err != nil {
			if closeErr := db.Close(); closeErr != nil {
				return nil, fmt.Errorf("failed to enable foreign key constraints for %s: %w (close error: %w)",
					dbName, err, closeErr)
			}
			return nil, fmt.Errorf("failed to enable foreign key constraints for %s: %w", dbName, err)
		}
	}

	return db, nil
}

// getRetryConfig returns the query retry settings of the data source.
func (d *dbProvider) getRetryConfig(dataSource config.DataSource) retryConfig {
	var rc retryConfig
	switch dataSource.Type {
	case dataSourceTypePostgres:
		rc = retryConfig{
			MaxAttempts: dataSource.Postgres.MaxRetries,
			MinBackoff:  time.Duration(dataSource.Postgres.MinRetryBackoffMS) * time.Millisecond,
			MaxBackoff:  time.Duration(dataSource.Postgres.MaxRetryBackoffMS) * time.Millisecond,
		}
	case dataSourceTypeSQLite:
		rc = retryConfig{
			MaxAttempts: dataSource.SQLite.MaxRetries,
			MinBackoff:  time.Duration(dataSource.SQLite.MinRetryBackoffMS) * time.Millisecond,
			MaxBackoff:  time.Duration(dataSource.SQLite.MaxRetryBackoffMS) * time.Millisecond,
		}
	}
	return rc
}

// getDBConfig returns the database configuration based on the provided data source.
func (d *dbProvider) getDBConfig(dataSource config.DataSource) dbConfig {
	var dbConfig dbConfig

	switch dataSource.Type {
	case dataSourceTypePostgres:
		pg := dataSource.Postgres
		dbConfig.driverName = dataSourceTypePostgres
		dbConfig.dsn = fmt.Sprintf("host=%s port=%d user=%s password=%s dbname=%s sslmode=%s",
			pg.Hostname, pg.Port, pg.Username, pg.Password, pg.Name, pg.SSLMode)
	case dataSourceTypeSQLite:
		sl := dataSource.SQLite
		dbConfig.driverName = dataSourceTypeSQLite
		options := sl.Options
		if options != "" && options[0] != '?' {
			options = "?" + options
		}
		dbConfig.dsn = fmt.Sprintf("%s%s", path.Join(config.GetServerRuntime().ServerHome, sl.Path), options)
	}

	return dbConfig
}

// Close closes the database connections. This should only be called by the lifecycle manager during shutdown.
func (d *dbProvider) Close() error {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "DBProvider"))
	// DB shutdown runs outside any request.
	logger.Debug(context.Background(), "Closing database connections")

	configErr := d.closeClient(&d.configClient, &d.configMutex, DBNameConfig)
	runtimeTransientErr := d.closeClient(&d.runtimeTransientClient, &d.runtimeTransientMutex, DBNameRuntimeTransient)
	entityErr := d.closeClient(&d.entityClient, &d.entityMutex, DBNameEntity)
	runtimePersistentErr := d.closeClient(
		&d.runtimePersistentClient, &d.runtimePersistentMutex, DBNameRuntimePersistent)

	// Close the Redis runtime provider if it was initialized.
	var redisErr error
	if redisInstance != nil {
		redisErr = redisInstance.Close()
	}

	return errors.Join(configErr, runtimeTransientErr, entityErr, runtimePersistentErr, redisErr)
}

// closeClient is a helper to close a DB client with locking. An external connection pool is left
// open for its owner to close.
func (d *dbProvider) closeClient(clientPtr *DBClientInterface, mutex *sync.RWMutex, dbName string) error {
	mutex.Lock()
	defer mutex.Unlock()
	if *clientPtr != nil {
		_, external := d.externalDBs[dbName]
		if client, ok := (*clientPtr).(*DBClient); ok && !external {
			if err := client.close(); err != nil {
				return fmt.Errorf("failed to close %s client: %w", dbName, err)
			}
		}
		*clientPtr = nil
	}
	return nil
}
