// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package common

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

type SubjectTypeConstraintsTestSuite struct {
	suite.Suite
}

func TestSubjectTypeConstraintsTestSuite(t *testing.T) {
	suite.Run(t, new(SubjectTypeConstraintsTestSuite))
}

func (suite *SubjectTypeConstraintsTestSuite) TestPermitsSubject() {
	constraints := SubjectTypeConstraints{
		AllowedUserTypes:  []string{"customer"},
		AllowedAgentTypes: []string{"default"},
	}

	testCases := []struct {
		name        string
		constraints SubjectTypeConstraints
		category    providers.EntityCategory
		entityType  string
		expected    bool
	}{
		{"listed user type", constraints, providers.EntityCategoryUser, "customer", true},
		{"unlisted user type", constraints, providers.EntityCategoryUser, "employee", false},
		{
			"empty user list accepts every user type",
			SubjectTypeConstraints{AllowedAgentTypes: []string{"default"}},
			providers.EntityCategoryUser, "employee", true,
		},
		{"listed agent type", constraints, providers.EntityCategoryAgent, "default", true},
		{"unlisted agent type", constraints, providers.EntityCategoryAgent, "privileged", false},
		{
			"empty agent list accepts no agent",
			SubjectTypeConstraints{}, providers.EntityCategoryAgent, "default", false,
		},
		{
			"any agent type accepts every agent type",
			SubjectTypeConstraints{AllowedAgentTypes: []string{providers.AnyAgentType}},
			providers.EntityCategoryAgent, "privileged", true,
		},
		{
			"any agent type with another entry is not a wildcard",
			SubjectTypeConstraints{AllowedAgentTypes: []string{providers.AnyAgentType, "default"}},
			providers.EntityCategoryAgent, "privileged", false,
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			assert.Equal(suite.T(), tc.expected,
				tc.constraints.PermitsSubject(tc.category, tc.entityType))
		})
	}
}

func (suite *SubjectTypeConstraintsTestSuite) TestPermitsSubjectID() {
	required := SubjectTypeConstraints{RequiredSubjectID: "owner-1"}

	assert.True(suite.T(), required.PermitsSubjectID("owner-1"))
	assert.False(suite.T(), required.PermitsSubjectID("user-2"))
	assert.False(suite.T(), required.PermitsSubjectID(""))
	assert.True(suite.T(), SubjectTypeConstraints{}.PermitsSubjectID("user-2"),
		"no required subject leaves the subject to the type constraints")
}

func (suite *SubjectTypeConstraintsTestSuite) TestContextRoundTrip() {
	in := SubjectTypeConstraints{
		AllowedUserTypes:  []string{"customer"},
		AllowedAgentTypes: []string{"default"},
	}

	out, ok := SubjectTypeConstraintsFrom(WithSubjectTypeConstraints(context.Background(), in))

	assert.True(suite.T(), ok)
	assert.Equal(suite.T(), in, out)
}

func (suite *SubjectTypeConstraintsTestSuite) TestContextWithoutConstraints() {
	out, ok := SubjectTypeConstraintsFrom(context.Background())

	assert.False(suite.T(), ok)
	assert.Equal(suite.T(), SubjectTypeConstraints{}, out)
}
