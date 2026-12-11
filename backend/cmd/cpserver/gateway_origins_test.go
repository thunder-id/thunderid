// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/gateway"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

type GatewayOriginsTestSuite struct {
	suite.Suite
}

func TestGatewayOriginsTestSuite(t *testing.T) {
	suite.Run(t, new(GatewayOriginsTestSuite))
}

// gatewayLister answers List and nothing else; the origins read no more of the gateway service.
type gatewayLister struct {
	gateway.ServiceInterface
	gateways []gateway.Gateway
	err      *common.ServiceError
}

func (l gatewayLister) List(context.Context) ([]gateway.Gateway, *common.ServiceError) {
	return l.gateways, l.err
}

func (s *GatewayOriginsTestSuite) TestNameEachRegisteredGatewaysOrigin() {
	origins := gatewayOrigins(gatewayLister{gateways: []gateway.Gateway{
		{BaseURL: "https://localhost:8090"},
		{BaseURL: "https://staging.example.com/thunderid/"},
		{BaseURL: "not a url"},
	}})

	s.Equal([]string{"https://localhost:8090", "https://staging.example.com"}, origins(context.Background()))
}

func (s *GatewayOriginsTestSuite) TestNameNoneWhenTheGatewaysCannotBeRead() {
	origins := gatewayOrigins(gatewayLister{err: &common.InternalServerError})

	s.Empty(origins(context.Background()))
}

func (s *GatewayOriginsTestSuite) TestAreKeptBetweenReads() {
	lister := &countingLister{gateways: []gateway.Gateway{{BaseURL: "https://localhost:8090"}}}
	origins := gatewayOrigins(lister)

	origins(context.Background())
	origins(context.Background())

	s.Equal(1, lister.reads)
}

// countingLister counts how often the gateways are read.
type countingLister struct {
	gateway.ServiceInterface
	gateways []gateway.Gateway
	reads    int
}

func (l *countingLister) List(context.Context) ([]gateway.Gateway, *common.ServiceError) {
	l.reads++
	return l.gateways, nil
}
