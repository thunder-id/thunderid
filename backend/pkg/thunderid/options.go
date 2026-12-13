// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package thunderid

import (
	"database/sql"

	dbprovider "github.com/thunder-id/thunderid/internal/system/database/provider"
	"github.com/thunder-id/thunderid/pkg/thunderid/events"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// Option configures ThunderID as New or NewControlPlane builds it.
type Option func(*options)

// options holds what New is configured with.
type options struct {
	serverHome string
	databases  map[Datasource]*sql.DB
	listeners  map[string]events.Listener
	extensions extensions
}

// extensions holds the host's additions to the services New builds.
type extensions struct {
	executors      map[string]providers.Executor
	interceptors   map[string]FlowInterceptor
	authnProviders map[string]providers.CustomAuthnProvider
}

// newOptions applies opts.
func newOptions(opts []Option) *options {
	o := &options{}
	for _, opt := range opts {
		opt(o)
	}
	return o
}

// isEmpty reports whether the host added nothing.
func (e extensions) isEmpty() bool {
	return len(e.executors) == 0 && len(e.interceptors) == 0 && len(e.authnProviders) == 0
}

// Datasource names one of the databases ThunderID uses.
type Datasource string

const (
	// DatasourceConfig is the database of configuration resources.
	DatasourceConfig Datasource = dbprovider.DBNameConfig
	// DatasourceEntity is the database of users, agents, groups and other entities.
	DatasourceEntity Datasource = dbprovider.DBNameEntity
	// DatasourceRuntimeTransient is the database of short-lived runtime state such as flow sessions.
	DatasourceRuntimeTransient Datasource = dbprovider.DBNameRuntimeTransient
	// DatasourceRuntimePersistent is the database of long-lived runtime state such as SSO sessions.
	DatasourceRuntimePersistent Datasource = dbprovider.DBNameRuntimePersistent
	// AllDatasources stands for every datasource, for WithDatabase.
	AllDatasources Datasource = "all"
)

// datasources lists every datasource AllDatasources stands for.
var datasources = []Datasource{
	DatasourceConfig, DatasourceEntity, DatasourceRuntimeTransient, DatasourceRuntimePersistent,
}

// WithServerHome sets the directory ThunderID treats as its home: it holds deployment.yaml,
// config/default.json, and anything the configuration refers to by a relative path, such as SQLite
// files and keys. Required.
func WithServerHome(dir string) Option {
	return func(o *options) { o.serverHome = dir }
}

// WithDatabase makes ThunderID use db, a connection pool the host owns, for datasource, or for every
// datasource with AllDatasources, instead of opening its own. The datasource type in the configuration
// must match db, since it selects the SQL dialect, and the ThunderID schema must already exist in it.
// ThunderID applies no pool settings or connection options to db and never closes it.
func WithDatabase(datasource Datasource, db *sql.DB) Option {
	return func(o *options) {
		if o.databases == nil {
			o.databases = map[Datasource]*sql.DB{}
		}
		if datasource == AllDatasources {
			for _, ds := range datasources {
				o.databases[ds] = db
			}
			return
		}
		o.databases[datasource] = db
	}
}

// WithEventListener registers listener, under id, for every event the instance publishes. IDs must be
// unique; a listener registered again under the same ID replaces the earlier one.
func WithEventListener(id string, listener events.Listener) Option {
	return func(o *options) {
		if o.listeners == nil {
			o.listeners = map[string]events.Listener{}
		}
		o.listeners[id] = listener
	}
}

// WithFlowExecutor registers executor under name, so flow definitions can use it as a step. A name a
// built-in executor uses replaces that executor.
func WithFlowExecutor(name string, executor providers.Executor) Option {
	return func(o *options) {
		if o.extensions.executors == nil {
			o.extensions.executors = map[string]providers.Executor{}
		}
		o.extensions.executors[name] = executor
	}
}

// WithFlowInterceptor registers interceptor under name, so flow definitions can run it around their steps.
// A name a built-in interceptor uses replaces that interceptor.
func WithFlowInterceptor(name string, interceptor FlowInterceptor) Option {
	return func(o *options) {
		if o.extensions.interceptors == nil {
			o.extensions.interceptors = map[string]FlowInterceptor{}
		}
		o.extensions.interceptors[name] = interceptor
	}
}

// WithAuthnProvider registers a custom authentication provider under name, for the credential types it
// lists, beside the built-in ones.
func WithAuthnProvider(name string, provider providers.CustomAuthnProvider) Option {
	return func(o *options) {
		if o.extensions.authnProviders == nil {
			o.extensions.authnProviders = map[string]providers.CustomAuthnProvider{}
		}
		o.extensions.authnProviders[name] = provider
	}
}
