// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package thunderid

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/pkg/thunderid/events"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

type OptionsTestSuite struct {
	suite.Suite
}

func TestOptionsTestSuite(t *testing.T) {
	suite.Run(t, new(OptionsTestSuite))
}

func (s *OptionsTestSuite) apply(opts ...Option) *options {
	o := &options{}
	for _, opt := range opts {
		opt(o)
	}
	return o
}

func (s *OptionsTestSuite) TestServerHome() {
	o := s.apply(WithServerHome("/srv/tid"))

	s.Equal("/srv/tid", o.serverHome)
}

func (s *OptionsTestSuite) TestWithDatabase_OneDatasource() {
	db := &sql.DB{}

	o := s.apply(WithDatabase(DatasourceEntity, db))

	s.Equal(map[Datasource]*sql.DB{DatasourceEntity: db}, o.databases)
}

func (s *OptionsTestSuite) TestWithDatabase_AllDatasources() {
	db := &sql.DB{}

	o := s.apply(WithDatabase(AllDatasources, db))

	s.Equal(map[Datasource]*sql.DB{
		DatasourceConfig: db, DatasourceEntity: db, DatasourceRuntimeTransient: db, DatasourceRuntimePersistent: db,
	}, o.databases)
}

func (s *OptionsTestSuite) TestWithEventListener() {
	listener := func(context.Context, events.Event) error { return nil }

	o := s.apply(WithEventListener("audit-copy", listener))

	s.Len(o.listeners, 1)
	s.NotNil(o.listeners["audit-copy"])
}

func (s *OptionsTestSuite) TestExtensions() {
	var executor providers.Executor
	var interceptor FlowInterceptor
	authn := providers.CustomAuthnProvider{Creds: []string{"pin"}}

	o := s.apply(
		WithFlowExecutor("my-executor", executor),
		WithFlowInterceptor("my-interceptor", interceptor),
		WithAuthnProvider("my-authn", authn),
	)

	s.Contains(o.extensions.executors, "my-executor")
	s.Contains(o.extensions.interceptors, "my-interceptor")
	s.Equal(authn, o.extensions.authnProviders["my-authn"])
}
