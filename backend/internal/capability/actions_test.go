// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package capability

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/security"
)

type ActionsTestSuite struct {
	suite.Suite
}

func TestActionsTestSuite(t *testing.T) {
	suite.Run(t, new(ActionsTestSuite))
}

func (s *ActionsTestSuite) SetupTest() {
	security.InitControlPlanePermissions("")
}

// catalogActions reads each catalog resource and the permission of each action declared on it from the
// catalog permissions, such as "system:app:view" or "system:gateway:secret:view". A permission that
// another extends is a resource, not an action.
func catalogActions() map[security.ResourceType]map[string]string {
	perms := security.GetSystemPermissions().Catalog
	catalog := map[security.ResourceType]map[string]string{}
	for _, perm := range perms {
		if slices.ContainsFunc(perms, func(other string) bool { return strings.HasPrefix(other, perm+":") }) {
			continue
		}
		if parts := strings.Split(perm, ":"); len(parts) >= 3 {
			resource := security.ResourceType(parts[len(parts)-2])
			if catalog[resource] == nil {
				catalog[resource] = map[string]string{}
			}
			catalog[resource][parts[len(parts)-1]] = perm
		}
	}
	return catalog
}

// TestRequiredActionsMatchTheCatalog keeps the tables in step with the system permission catalog, so the
// response reports every catalog action and nothing else. A resource no system action covers is answered
// from its routes. Either way each action lists its own first, and no listed action needs the root
// permission.
func (s *ActionsTestSuite) TestRequiredActionsMatchTheCatalog() {
	catalog := catalogActions()
	s.Len(catalog, len(requiredActions)+len(requiredRoutes))
	for resource, names := range catalog {
		if routes, ok := requiredRoutes[resource]; ok {
			s.Len(routes, len(names), resource)
			for name, own := range names {
				if s.NotEmpty(routes[name], "%s:%s", resource, name) {
					permission, _ := security.ResolveAPIPermission(routes[name][0])
					s.Equal(own, permission,
						"the first route of %s:%s is not its own", resource, name)
				}
			}
			continue
		}
		s.Len(requiredActions[resource], len(names), resource)
		for name, own := range names {
			actions := requiredActions[resource][name]
			if !s.NotEmpty(actions, "%s:%s", resource, name) {
				continue
			}
			if resource != security.ResourceTypeI18n || name != "create" {
				s.Equal(own, security.ResolveActionPermission(actions[0]),
					"the first action of %s:%s is not its own", resource, name)
			}
			for _, action := range actions {
				s.NotEqual(security.GetSystemRootPermission(), security.ResolveActionPermission(action),
					"%s:%s needs %s, which falls back to root", resource, name, action)
			}
		}
	}
}

// TestRequiredRoutesAreListed keeps the route table in step with the API permission map, so each route
// resolves to the permission the server requires for it, and no route resource shadows a catalog one.
func (s *ActionsTestSuite) TestRequiredRoutesAreListed() {
	for resource, names := range requiredRoutes {
		s.NotContains(requiredActions, resource)
		s.NotEmpty(names, resource)
		for name, routes := range names {
			s.NotEmpty(routes, "%s:%s", resource, name)
			for _, route := range routes {
				_, ok := security.ResolveAPIPermission(route)
				s.True(ok, "%s:%s needs %q, which the API permission map doesn't list", resource, name, route)
			}
		}
	}
}
