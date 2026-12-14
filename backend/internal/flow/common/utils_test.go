// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package common

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

type UtilsTestSuite struct {
	suite.Suite
}

func TestUtilsTestSuite(t *testing.T) {
	suite.Run(t, new(UtilsTestSuite))
}

func (s *UtilsTestSuite) TestRuntimeDataOrShared() {
	s.Equal("local", RuntimeDataOrShared(map[string]string{"key": "local"},
		map[string]string{"key": "shared"}, "key"))
	s.Equal("shared", RuntimeDataOrShared(nil, map[string]string{"key": "shared"}, "key"))
	s.Empty(RuntimeDataOrShared(nil, nil, "missing"))
}

func (s *UtilsTestSuite) TestLookupRuntimeDataOrShared() {
	value, ok := LookupRuntimeDataOrShared(map[string]string{"key": "local"}, map[string]string{"key": "shared"}, "key")
	s.Equal("local", value)
	s.True(ok)

	value, ok = LookupRuntimeDataOrShared(map[string]string{"key": ""}, map[string]string{"key": "shared"}, "key")
	s.Empty(value, "an empty local value still wins over the shared one")
	s.True(ok)

	value, ok = LookupRuntimeDataOrShared(nil, map[string]string{"key": ""}, "key")
	s.Empty(value)
	s.True(ok, "a present but empty shared value is reported as present")

	_, ok = LookupRuntimeDataOrShared(nil, nil, "missing")
	s.False(ok)
}
