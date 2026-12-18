// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package provider provides functionality for managing database connections and clients.
package provider

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path"
	"slices"
	"strings"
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

	dbNameConfig            = "config"
	dbNameRuntimeTransient  = "runtime_transient"
	dbNameEntity            = "entity"
	dbNameRuntimePersistent = "runtime_persistent"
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
}

var (
	instance *dbProvider
	once     sync.Once
)

// initDBProvider initializes the singleton instance of DBProvider.
func initDBProvider() {
	once.Do(func() {
		instance = &dbProvider{}
		instance.initializeAllClients()
	})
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
	return d.getOrInitClient(&d.configClient, &d.configMutex, configDBConfig, dbNameConfig)
}

// GetRuntimeTransientDBClient returns a database client for the runtime transient datasource.
// Not required to close the returned client manually since it manages its own connection pool.
func (d *dbProvider) GetRuntimeTransientDBClient() (DBClientInterface, error) {
	runtimeTransientDBConfig := config.GetServerRuntime().Config.Database.RuntimeTransient
	return d.getOrInitClient(
		&d.runtimeTransientClient, &d.runtimeTransientMutex, runtimeTransientDBConfig, dbNameRuntimeTransient)
}

// GetEntityDBClient returns a database client for the entity datasource.
// Not required to close the returned client manually since it manages its own connection pool.
func (d *dbProvider) GetEntityDBClient() (DBClientInterface, error) {
	entityDBConfig := config.GetServerRuntime().Config.Database.Entity
	return d.getOrInitClient(&d.entityClient, &d.entityMutex, entityDBConfig, dbNameEntity)
}

// GetRuntimePersistentDBClient returns a database client for the runtime persistent datasource.
// Not required to close the returned client manually since it manages its own connection pool.
func (d *dbProvider) GetRuntimePersistentDBClient() (DBClientInterface, error) {
	runtimePersistentDBConfig := config.GetServerRuntime().Config.Database.RuntimePersistent
	return d.getOrInitClient(
		&d.runtimePersistentClient, &d.runtimePersistentMutex, runtimePersistentDBConfig, dbNameRuntimePersistent)
}

// GetConfigDBTransactioner returns a transactioner for the config database.
// The transactioner manages database transactions with automatic nesting detection.
func (d *dbProvider) GetConfigDBTransactioner() (providers.Transactioner, error) {
	return d.getTransactioner(d.GetConfigDBClient, dbNameConfig)
}

// GetEntityDBTransactioner returns a transactioner for the entity database.
// The transactioner manages database transactions with automatic nesting detection.
func (d *dbProvider) GetEntityDBTransactioner() (providers.Transactioner, error) {
	return d.getTransactioner(d.GetEntityDBClient, dbNameEntity)
}

// GetRuntimeTransientDBTransactioner returns a transactioner for the runtime transient database.
func (d *dbProvider) GetRuntimeTransientDBTransactioner() (providers.Transactioner, error) {
	// When the runtime store is Redis, a no-op transactioner is returned since Redis does
	// not support SQL-style transactions.
	if config.GetServerRuntime().Config.Database.RuntimeTransient.Type == DataSourceTypeRedis {
		return transaction.NewNoOpTransactioner(), nil
	}
	return d.getTransactioner(d.GetRuntimeTransientDBClient, dbNameRuntimeTransient)
}

// GetRuntimePersistentDBTransactioner returns a transactioner for the runtime persistent database.
// The transactioner manages database transactions with automatic nesting detection.
func (d *dbProvider) GetRuntimePersistentDBTransactioner() (providers.Transactioner, error) {
	return d.getTransactioner(d.GetRuntimePersistentDBClient, dbNameRuntimePersistent)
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
	err := d.initializeClient(&d.configClient, configDBConfig, dbNameConfig)
	if err != nil {
		logger.Error(ctx, "Failed to initialize config database client", log.Error(err))
	}

	runtimeTransientDBConfig := config.GetServerRuntime().Config.Database.RuntimeTransient
	if runtimeTransientDBConfig.Type != DataSourceTypeRedis {
		err = d.initializeClient(&d.runtimeTransientClient, runtimeTransientDBConfig, dbNameRuntimeTransient)
		if err != nil {
			logger.Error(ctx, "Failed to initialize runtime transient database client", log.Error(err))
		}
	}

	entityDBConfig := config.GetServerRuntime().Config.Database.Entity
	err = d.initializeClient(&d.entityClient, entityDBConfig, dbNameEntity)
	if err != nil {
		logger.Error(ctx, "Failed to initialize entity database client", log.Error(err))
	}

	runtimePersistentDBConfig := config.GetServerRuntime().Config.Database.RuntimePersistent
	if runtimePersistentDBConfig.Type != "" {
		err = d.initializeClient(&d.runtimePersistentClient, runtimePersistentDBConfig, dbNameRuntimePersistent)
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

// initializeClient initializes a database client and assigns it to the provided pointer.
func (d *dbProvider) initializeClient(clientPtr *DBClientInterface, dataSource config.DataSource, dbName string) error {
	dbConfig := d.getDBConfig(dataSource)

	db, err := sql.Open(dbConfig.driverName, dbConfig.dsn)
	if err != nil {
		return fmt.Errorf("failed to connect to database %s: %w", dbName, err)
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
			return fmt.Errorf("failed to ping database %s: %w (close error: %w)", dbName, err, closeErr)
		}
		return fmt.Errorf("failed to ping database %s: %w", dbName, err)
	}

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

	*clientPtr = NewDBClient(model.NewDB(db), dbConfig.driverName, dbName, rc)
	return nil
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
		dbConfig.dsn = sqliteDSN(path.Join(config.GetServerRuntime().ServerHome, sl.Path), sl.Options)
	}

	return dbConfig
}

// sqliteForeignKeysPragma turns foreign key enforcement on for a connection, as a DSN parameter.
const sqliteForeignKeysPragma = "_pragma=foreign_keys(1)"

// sqliteDSN joins a database path, the configured options and foreign key enforcement into one DSN.
// The path may carry a query of its own, as "file::memory:?cache=shared" does.
//
// SQLite keeps foreign keys off unless each connection turns them on, and the schema relies on them:
// deleting an inbound client, for one, removes its OAuth profile by ON DELETE CASCADE. Turning them on
// with a statement after opening reaches only the one pooled connection that ran it; any other the
// pool opens, or opens again once a connection's lifetime ends, would delete the parent and leave the
// child behind. A DSN parameter is applied to every connection the driver opens.
func sqliteDSN(dbPath, configured string) string {
	filePath, pathParameters, _ := strings.Cut(dbPath, "?")
	parameters := []string{pathParameters, strings.TrimPrefix(configured, "?")}
	if !setsForeignKeysPragma(parameters[0]) && !setsForeignKeysPragma(parameters[1]) {
		parameters = append(parameters, sqliteForeignKeysPragma)
	}
	// The query is never empty: either a parameter sets the pragma or the pragma is added.
	return filePath + "?" + strings.Join(slices.DeleteFunc(parameters, func(p string) bool { return p == "" }), "&")
}

// setsForeignKeysPragma reports whether a DSN's query string sets the foreign_keys pragma, among its
// parameters rather than anywhere in the text, so a path that happens to spell it is not taken for one.
// A query that does not parse is read as far as it does.
func setsForeignKeysPragma(query string) bool {
	values, _ := url.ParseQuery(query)
	return slices.ContainsFunc(values["_pragma"], isForeignKeysSetting)
}

// isForeignKeysSetting reports whether a pragma sets foreign_keys, as foreign_keys(<value>) or
// foreign_keys=<value>. The bare name only reads the setting, and a longer name is another pragma, so
// neither counts.
func isForeignKeysSetting(pragma string) bool {
	rest, found := strings.CutPrefix(strings.ToLower(strings.TrimSpace(pragma)), "foreign_keys")
	rest = strings.TrimSpace(rest)
	return found && (strings.HasPrefix(rest, "(") || strings.HasPrefix(rest, "="))
}

// Close closes the database connections. This should only be called by the lifecycle manager during shutdown.
func (d *dbProvider) Close() error {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "DBProvider"))
	// DB shutdown runs outside any request.
	logger.Debug(context.Background(), "Closing database connections")

	configErr := d.closeClient(&d.configClient, &d.configMutex, "config")
	runtimeTransientErr := d.closeClient(&d.runtimeTransientClient, &d.runtimeTransientMutex, "runtimeTransient")
	entityErr := d.closeClient(&d.entityClient, &d.entityMutex, "entity")
	runtimePersistentErr := d.closeClient(&d.runtimePersistentClient, &d.runtimePersistentMutex, "runtimePersistent")

	// Close the Redis runtime provider if it was initialized.
	var redisErr error
	if redisInstance != nil {
		redisErr = redisInstance.Close()
	}

	return errors.Join(configErr, runtimeTransientErr, entityErr, runtimePersistentErr, redisErr)
}

// closeClient is a helper to close a DB client with locking.
func (d *dbProvider) closeClient(clientPtr *DBClientInterface, mutex *sync.RWMutex, clientName string) error {
	mutex.Lock()
	defer mutex.Unlock()
	if *clientPtr != nil {
		if client, ok := (*clientPtr).(*DBClient); ok {
			if err := client.close(); err != nil {
				return fmt.Errorf("failed to close %s client: %w", clientName, err)
			}
		}
		*clientPtr = nil
	}
	return nil
}
