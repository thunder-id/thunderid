// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package projectscope

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/managedresource"
	"github.com/thunder-id/thunderid/internal/system/security"
)

type TypesTestSuite struct {
	suite.Suite
}

func TestTypesTestSuite(t *testing.T) {
	suite.Run(t, new(TypesTestSuite))
}

// A project keeps its managed types in a fixed order.
func (suite *TypesTestSuite) TestManagedTypes() {
	suite.Equal([]security.ResourceType{
		security.ResourceTypeApplication, security.ResourceTypeAgent, security.ResourceTypeResourceServer,
		security.ResourceTypeAuthorizationDetailType, security.ResourceTypeRole, security.ResourceTypeFlow,
		security.ResourceTypeVerifiableCredential, security.ResourceTypeUser, security.ResourceTypeGroup,
		security.ResourceTypeOU, security.ResourceTypeDesign, security.ResourceTypeNotificationTemplate,
	}, ManagedTypes())
}

// Users, groups, roles and resource servers stay optional on a deployment that requires projects.
func (suite *TypesTestSuite) TestRequiredInProject() {
	for resourceType, expected := range map[security.ResourceType]bool{
		security.ResourceTypeApplication:             true,
		security.ResourceTypeAgent:                   true,
		security.ResourceTypeAuthorizationDetailType: true,
		security.ResourceTypeDesign:                  true,
		security.ResourceTypeFlow:                    true,
		security.ResourceTypeNotificationTemplate:    true,
		security.ResourceTypeOU:                      true,
		security.ResourceTypeVerifiableCredential:    true,
		security.ResourceTypeGroup:                   false,
		security.ResourceTypeUser:                    false,
		security.ResourceTypeRole:                    false,
		security.ResourceTypeResourceServer:          false,
		security.ResourceType("unknown"):             false,
	} {
		suite.Equal(expected, RequiredInProject(resourceType), resourceType)
	}
}

// Organization units stay out of the default project, as do the types that need no project.
func (suite *TypesTestSuite) TestDefaultProjectDocumentTypes() {
	suite.Equal(map[string]bool{
		managedresource.TypeApplication:             true,
		managedresource.TypeAgent:                   true,
		managedresource.TypeAuthorizationDetailType: true,
		managedresource.TypeFlow:                    true,
		managedresource.TypeCredentialConfiguration: true,
		managedresource.TypePresentationDefinition:  true,
		managedresource.TypeTheme:                   true,
		managedresource.TypeLayout:                  true,
		managedresource.TypeNotificationTemplate:    true,
	}, DefaultProjectDocumentTypes())
}

func (s *TypesTestSuite) TestProjectIDTooLong() {
	s.False(ProjectIDTooLong(""))
	s.False(ProjectIDTooLong(strings.Repeat("p", MaxProjectIDLength)))
	s.True(ProjectIDTooLong(strings.Repeat("p", MaxProjectIDLength+1)))
	s.False(ProjectIDTooLong(strings.Repeat("é", MaxProjectIDLength)), "counted in characters, not bytes")
	s.True(ProjectIDTooLong(strings.Repeat("é", MaxProjectIDLength+1)))
}
