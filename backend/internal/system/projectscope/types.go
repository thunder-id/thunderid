// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package projectscope holds the resource types a project can manage, and the project error codes other
// services match. It is apart from the project package, which only the Control Plane links.
package projectscope

import (
	"github.com/thunder-id/thunderid/internal/system/managedresource"
	"github.com/thunder-id/thunderid/internal/system/security"
)

// projectLevelType is a resource type a project can manage.
type projectLevelType struct {
	resourceType security.ResourceType
	// requiredInProject is set when a resource of the type must be created in a project on a deployment that
	// requires projects.
	requiredInProject bool
	// defaultProjectDocuments are the bundle document types of the type that bootstrap places in the default
	// project on a deployment that requires projects.
	defaultProjectDocuments []string
}

// projectLevelTypes lists the resource types a project can manage, in the order a project keeps them.
// Organization units are left out of the default project: the default organization unit is shared by every
// project.
var projectLevelTypes = []projectLevelType{
	{security.ResourceTypeApplication, true, []string{managedresource.TypeApplication}},
	{security.ResourceTypeAgent, true, []string{managedresource.TypeAgent}},
	{security.ResourceTypeResourceServer, false, nil},
	{security.ResourceTypeAuthorizationDetailType, true, []string{managedresource.TypeAuthorizationDetailType}},
	{security.ResourceTypeRole, false, nil},
	{security.ResourceTypeFlow, true, []string{managedresource.TypeFlow}},
	{security.ResourceTypeVerifiableCredential, true,
		[]string{managedresource.TypeCredentialConfiguration, managedresource.TypePresentationDefinition}},
	{security.ResourceTypeUser, false, nil},
	{security.ResourceTypeGroup, false, nil},
	{security.ResourceTypeOU, true, nil},
	{security.ResourceTypeDesign, true, []string{managedresource.TypeTheme, managedresource.TypeLayout}},
	{security.ResourceTypeNotificationTemplate, true, []string{managedresource.TypeNotificationTemplate}},
}

// ManagedTypes returns the resource types a project can manage, in the order a project keeps them.
func ManagedTypes() []security.ResourceType {
	types := make([]security.ResourceType, 0, len(projectLevelTypes))
	for _, entry := range projectLevelTypes {
		types = append(types, entry.resourceType)
	}
	return types
}

// RequiredInProject reports whether a resource of the given type must be created in a project on a
// deployment that requires projects.
func RequiredInProject(resourceType security.ResourceType) bool {
	for _, entry := range projectLevelTypes {
		if entry.resourceType == resourceType {
			return entry.requiredInProject
		}
	}
	return false
}

// DefaultProjectDocumentTypes returns the bundle document types that bootstrap places in the default project
// on a deployment that requires projects.
func DefaultProjectDocumentTypes() map[string]bool {
	documentTypes := map[string]bool{}
	for _, entry := range projectLevelTypes {
		for _, documentType := range entry.defaultProjectDocuments {
			documentTypes[documentType] = true
		}
	}
	return documentTypes
}
