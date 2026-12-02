// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package provider provides database client implementations for executing queries and managing transactions.
package provider

import (
	"context"
	"database/sql"
	"strings"

	"github.com/thunder-id/thunderid/internal/system/database/model"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/transaction"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	_ "github.com/lib/pq"
	_ "modernc.org/sqlite"
)

// DBClientInterface defines the interface for database operations.
type DBClientInterface interface {
	// Query executes a sql query that returns rows, typically a SELECT, and returns the result as a slice of maps.
	Query(query model.DBQuery, args ...interface{}) ([]map[string]interface{}, error)
	// QueryContext executes a sql query that returns rows with context support for transactions.
	QueryContext(ctx context.Context, query model.DBQuery, args ...interface{}) ([]map[string]interface{}, error)
	// Execute executes a sql query without returning data in any rows, and returns number of rows affected.
	Execute(query model.DBQuery, args ...interface{}) (int64, error)
	// ExecuteContext executes a sql query without returning data with context support for transactions.
	ExecuteContext(ctx context.Context, query model.DBQuery, args ...interface{}) (int64, error)
	// BeginTx starts a new database transaction.
	BeginTx() (model.TxInterface, error)
	// GetTransactioner returns the transactioner for this client.
	GetTransactioner() (providers.Transactioner, error)
	// OnCommit runs fn once the transaction a write through this client with ctx joins commits, and never
	// when it rolls back. With no such transaction the write has already taken effect, so fn runs at once.
	OnCommit(ctx context.Context, fn func())
}

// DBClient is the implementation of DBClientInterface.
type DBClient struct {
	db          model.DBInterface
	dbType      string
	dbName      string
	retryConfig retryConfig
}

// NewDBClient creates a new instance of DBClient with the provided database connection.
func NewDBClient(db model.DBInterface, dbType string, dbName string, rc retryConfig) DBClientInterface {
	return &DBClient{
		db:          db,
		dbType:      dbType,
		dbName:      dbName,
		retryConfig: normalizeRetryConfig(rc),
	}
}

// Query executes a sql query that returns rows, typically a SELECT, and returns the result as a slice of maps.
func (client *DBClient) Query(query model.DBQuery, args ...interface{}) ([]map[string]interface{}, error) {
	return client.QueryContext(context.Background(), query, args...)
}

// QueryContext executes a sql query that returns rows with context support for transactions.
// If a transaction exists in the context, it will be used automatically.
func (client *DBClient) QueryContext(
	ctx context.Context,
	query model.DBQuery,
	args ...interface{},
) ([]map[string]interface{}, error) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "DBClient"))
	logger.Debug(ctx, "Executing query", log.String("queryID", query.GetID()))

	sqlQuery := query.GetQuery(client.dbType)

	// Check if there's a transaction in the context for this database
	var rows *sql.Rows
	var err error
	if tx := transaction.KeyedTxFromContext(ctx, client.dbName); tx != nil {
		rows, err = tx.QueryContext(ctx, sqlQuery, args...)
	} else {
		err = withRetryDB(ctx, client.dbType, client.dbName, query.GetID(), client.retryConfig,
			func(execCtx context.Context) error {
				var queryErr error
				rows, queryErr = client.db.GetSQLDB().QueryContext(execCtx, sqlQuery, args...)
				return queryErr
			})
	}

	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			logger.Error(ctx, "Error closing rows", log.Error(closeErr))
		}
	}()

	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}

	var results []map[string]interface{}
	for rows.Next() {
		row := make([]interface{}, len(columns))
		rowPointers := make([]interface{}, len(columns))
		for i := range row {
			rowPointers[i] = &row[i]
		}

		if err := rows.Scan(rowPointers...); err != nil {
			return nil, err
		}

		result := map[string]interface{}{}
		for i, col := range columns {
			// Normalize column names to lowercase for consistency.
			result[strings.ToLower(col)] = row[i]
		}
		results = append(results, result)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return results, nil
}

// Execute executes a sql query without returning data in any rows, and returns number of rows affected.
func (client *DBClient) Execute(query model.DBQuery, args ...interface{}) (int64, error) {
	return client.ExecuteContext(context.Background(), query, args...)
}

// ExecuteContext executes a sql query without returning data with context support for transactions.
// If a transaction exists in the context, it will be used automatically.
func (client *DBClient) ExecuteContext(ctx context.Context, query model.DBQuery, args ...interface{}) (int64, error) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "DBClient"))
	logger.Debug(ctx, "Executing query", log.String("queryID", query.GetID()))

	sqlQuery := query.GetQuery(client.dbType)

	// Check if there's a transaction in the context for this database
	var res sql.Result
	var err error
	if tx := transaction.KeyedTxFromContext(ctx, client.dbName); tx != nil {
		res, err = tx.ExecContext(ctx, sqlQuery, args...)
	} else {
		res, err = client.db.GetSQLDB().ExecContext(ctx, sqlQuery, args...)
	}

	if err != nil {
		return 0, err
	}

	rowsAffected, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}

	return rowsAffected, nil
}

// BeginTx starts a new database transaction.
func (client *DBClient) BeginTx() (model.TxInterface, error) {
	tx, err := client.db.Begin()
	if err != nil {
		return nil, err
	}
	return model.NewTx(tx, client.dbType), nil
}

// GetTransactioner returns the transactioner for this client.
func (client *DBClient) GetTransactioner() (providers.Transactioner, error) {
	return transaction.NewTransactioner(client.db.GetSQLDB(), client.dbName), nil
}

// OnCommit implements DBClientInterface.
func (client *DBClient) OnCommit(ctx context.Context, fn func()) {
	transaction.OnTransactionCommit(ctx, client.dbName, fn)
}

// Close closes the database connection.
func (client *DBClient) close() error {
	return client.db.Close()
}
