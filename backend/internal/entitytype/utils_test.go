// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package entitytype

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/entitytype/model"
)

type UtilsTestSuite struct {
	suite.Suite
}

func TestUtilsTestSuite(t *testing.T) {
	suite.Run(t, new(UtilsTestSuite))
}

func (s *UtilsTestSuite) TestDeclaresStringCredential() {
	declared := []AttributeInfo{
		{Attribute: "password", Type: model.TypeString},
		{Attribute: "pin", Type: model.TypeNumber},
	}

	s.True(DeclaresStringCredential(declared, "password"))
	s.False(DeclaresStringCredential(declared, "pin"), "a number credential is not a string one")
	s.False(DeclaresStringCredential(declared, "secret"), "an undeclared credential")
	s.False(DeclaresStringCredential(nil, "password"), "no declared credentials")
}
