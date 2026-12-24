// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package totp

import (
	"testing"

	"github.com/stretchr/testify/suite"

	authnconfig "github.com/thunder-id/thunderid/internal/authn/config"
	"github.com/thunder-id/thunderid/tests/mocks/crypto/cryptomock"
	"github.com/thunder-id/thunderid/tests/mocks/entitymock"
	"github.com/thunder-id/thunderid/tests/mocks/entitytypemock"
	"github.com/thunder-id/thunderid/tests/mocks/identitygovernancemock"
	"github.com/thunder-id/thunderid/tests/mocks/runtimestoreprovidermock"
)

type InitTestSuite struct {
	suite.Suite
}

func TestInitTestSuite(t *testing.T) {
	suite.Run(t, new(InitTestSuite))
}

func (s *InitTestSuite) TestInitialize() {
	svc := Initialize(entitymock.NewEntityServiceInterfaceMock(s.T()),
		entitytypemock.NewEntityTypeServiceInterfaceMock(s.T()),
		runtimestoreprovidermock.NewRuntimeStoreProviderMock(s.T()),
		cryptomock.NewRuntimeCryptoProviderMock(s.T()),
		identitygovernancemock.NewIdentityGovernanceServiceInterfaceMock(s.T()), authnconfig.TOTPConfig{})

	s.IsType(&totpService{}, svc)
}
