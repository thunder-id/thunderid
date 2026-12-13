// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package thunderid

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

type ThunderIDTestSuite struct {
	suite.Suite
}

func TestThunderIDTestSuite(t *testing.T) {
	suite.Run(t, new(ThunderIDTestSuite))
}

func (s *ThunderIDTestSuite) TearDownTest() {
	started.Store(false)
}

func (s *ThunderIDTestSuite) TestNew_RequiresServerHome() {
	inst, err := New()

	s.Nil(inst)
	s.ErrorIs(err, errNoServerHome)
	s.False(started.Load())
}

func (s *ThunderIDTestSuite) TestNew_OnlyOncePerProcess() {
	started.Store(true)

	inst, err := New(WithServerHome(s.T().TempDir()))

	s.Nil(inst)
	s.ErrorIs(err, ErrAlreadyStarted)
}

func (s *ThunderIDTestSuite) TestNew_MissingConfigurationFails() {
	inst, err := New(WithServerHome(s.T().TempDir()))

	s.Nil(inst)
	s.Error(err)
	s.True(started.Load())
}

func (s *ThunderIDTestSuite) TestNewControlPlane_RequiresServerHome() {
	cp, err := NewControlPlane()

	s.Nil(cp)
	s.ErrorIs(err, errNoServerHome)
	s.False(started.Load())
}

func (s *ThunderIDTestSuite) TestNewControlPlane_RefusesFlowAndAuthnExtensions() {
	var interceptor FlowInterceptor
	for name, opt := range map[string]Option{
		"executor":    WithFlowExecutor("my-executor", nil),
		"interceptor": WithFlowInterceptor("my-interceptor", interceptor),
		"authn":       WithAuthnProvider("my-authn", providers.CustomAuthnProvider{}),
	} {
		s.Run(name, func() {
			cp, err := NewControlPlane(WithServerHome(s.T().TempDir()), opt)

			s.Nil(cp)
			s.ErrorIs(err, errControlPlaneExtensions)
			s.False(started.Load())
		})
	}
}

func (s *ThunderIDTestSuite) TestNewControlPlane_OnlyOncePerProcess() {
	started.Store(true)

	cp, err := NewControlPlane(WithServerHome(s.T().TempDir()))

	s.Nil(cp)
	s.ErrorIs(err, ErrAlreadyStarted)
}
