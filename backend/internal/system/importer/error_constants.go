// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package importer provides functionality for importing resources into the server.
package importer

import (
	"errors"

	"github.com/thunder-id/thunderid/internal/agent"
	"github.com/thunder-id/thunderid/internal/application"
	authzdetailmgt "github.com/thunder-id/thunderid/internal/authzdetail/mgt"
	"github.com/thunder-id/thunderid/internal/connection/httpconnection"
	layoutmgt "github.com/thunder-id/thunderid/internal/design/layout/mgt"
	thememgt "github.com/thunder-id/thunderid/internal/design/theme/mgt"
	"github.com/thunder-id/thunderid/internal/entitytype"
	flowmgt "github.com/thunder-id/thunderid/internal/flow/mgt"
	"github.com/thunder-id/thunderid/internal/group"
	"github.com/thunder-id/thunderid/internal/idp"
	"github.com/thunder-id/thunderid/internal/notification"
	"github.com/thunder-id/thunderid/internal/notificationtemplate"
	"github.com/thunder-id/thunderid/internal/openid4vc/projectsettings"
	"github.com/thunder-id/thunderid/internal/ou"
	"github.com/thunder-id/thunderid/internal/resource"
	"github.com/thunder-id/thunderid/internal/role"
	"github.com/thunder-id/thunderid/internal/user"
	"github.com/thunder-id/thunderid/internal/vc/credential"
	"github.com/thunder-id/thunderid/internal/vc/presentation"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// notFoundErrorCodes is the set of service error codes that represent a resource-not-found condition
// across all domain packages used by the importer. Used to distinguish upsert fallback (create after
// update-not-found) from other update errors.
var notFoundErrorCodes = map[string]struct{}{
	application.ErrorApplicationNotFound.Code:       {},
	idp.ErrorIDPNotFound.Code:                       {},
	notification.ErrorSenderNotFound.Code:           {},
	flowmgt.ErrorFlowNotFound.Code:                  {},
	ou.ErrorOrganizationUnitNotFound.Code:           {},
	entitytype.ErrorEntityTypeNotFound.Code:         {},
	role.ErrorRoleNotFound.Code:                     {},
	group.ErrorGroupNotFound.Code:                   {},
	resource.ErrorResourceServerNotFound.Code:       {},
	authzdetailmgt.ErrorTypeNotFound.Code:           {},
	thememgt.ErrorThemeNotFound.Code:                {},
	layoutmgt.ErrorLayoutNotFound.Code:              {},
	projectsettings.ErrorNotFound.Code:              {},
	user.ErrorUserNotFound.Code:                     {},
	agent.ErrorAgentNotFound.Code:                   {},
	presentation.ErrorDefinitionNotFound.Code:       {},
	credential.ErrorConfigurationNotFound.Code:      {},
	notificationtemplate.ErrorTemplateNotFound.Code: {},
	httpconnection.ErrorNotFound.Code:               {},
}

var (
	// ErrorInvalidImportRequest represents malformed import requests.
	ErrorInvalidImportRequest = tidcommon.ServiceError{
		Type:  tidcommon.ClientErrorType,
		Code:  "IMP-1001",
		Error: tidcommon.I18nMessage{Key: "error.import.invalidRequest", DefaultValue: "Invalid import request"},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.import.invalidRequest.description",
			DefaultValue: "The provided import request is invalid or malformed",
		},
	}

	// ErrorInvalidYAMLContent represents invalid YAML payloads.
	ErrorInvalidYAMLContent = tidcommon.ServiceError{
		Type:  tidcommon.ClientErrorType,
		Code:  "IMP-1002",
		Error: tidcommon.I18nMessage{Key: "error.import.invalidYaml", DefaultValue: "Invalid YAML content"},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.import.invalidYaml.description",
			DefaultValue: "The provided YAML content cannot be parsed",
		},
	}

	// ErrorTemplateResolutionFailed represents template resolution failures.
	ErrorTemplateResolutionFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IMP-1003",
		Error: tidcommon.I18nMessage{
			Key:          "error.import.templateResolutionFailed",
			DefaultValue: "Template resolution failed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.import.templateResolutionFailed.description",
			DefaultValue: "Failed to resolve one or more template variables in YAML content",
		},
	}

	// ErrorAdapterNotConfigured represents missing runtime adapter wiring.
	ErrorAdapterNotConfigured = tidcommon.ServiceError{
		Type:  tidcommon.ClientErrorType,
		Code:  "IMP-1004",
		Error: tidcommon.I18nMessage{Key: "error.import.adapterNotConfigured", DefaultValue: "Adapter not configured"},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.import.adapterNotConfigured.description",
			DefaultValue: "The required resource adapter is not configured",
		},
	}

	// ErrorDeleteNotSupported represents a deletion requested for a resource type that cannot be
	// removed at runtime.
	ErrorDeleteNotSupported = tidcommon.ServiceError{
		Type:  tidcommon.ClientErrorType,
		Code:  "IMP-1005",
		Error: tidcommon.I18nMessage{Key: "error.import.deleteNotSupported", DefaultValue: "Deletion not supported"},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.import.deleteNotSupported.description",
			DefaultValue: "The requested resource type does not support runtime deletion",
		},
	}

	// ErrorUnresolvedReference represents a document referring to a variable or secret this deployment
	// holds no value for.
	ErrorUnresolvedReference = tidcommon.ServiceError{
		Type:  tidcommon.ClientErrorType,
		Code:  "IMP-1006",
		Error: tidcommon.I18nMessage{Key: "error.import.unresolvedReference", DefaultValue: "Unresolved reference"},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.import.unresolvedReference.description",
			DefaultValue: "The resource refers to a variable or secret this deployment holds no value for",
		},
	}
	// ErrorMisplacedSecret represents a document referring to a secret from a field that is not a
	// credential, where its value could be read back.
	ErrorMisplacedSecret = tidcommon.ServiceError{
		Type:  tidcommon.ClientErrorType,
		Code:  "IMP-1007",
		Error: tidcommon.I18nMessage{Key: "error.import.misplacedSecret", DefaultValue: "Misplaced secret reference"},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.import.misplacedSecret.description",
			DefaultValue: "A secret reference may only stand in a field that holds a credential",
		},
	}

	// ErrorManagedImportNotAllowed refuses the managed import to any caller but the management API
	// key, which is how a control plane deploys to this data plane.
	ErrorManagedImportNotAllowed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IMP-1008",
		Error: tidcommon.I18nMessage{
			Key:          "error.import.managedImportNotAllowed",
			DefaultValue: "Managed import not allowed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.import.managedImportNotAllowed.description",
			DefaultValue: "Only the management API key may deploy resources through the managed import",
		},
	}

	// ErrorUnmanagedHandleMatch refuses a managed import taking over a resource that already holds the
	// handle on this data plane and was not deployed by a control plane.
	ErrorUnmanagedHandleMatch = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IMP-1009",
		Error: tidcommon.I18nMessage{
			Key:          "error.import.unmanagedHandleMatch",
			DefaultValue: "Handle already in use",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.import.unmanagedHandleMatch.description",
			DefaultValue: "A resource with this handle exists on this data plane and the control plane did not " +
				"deploy it. Rename or remove it here",
		},
	}

	// ErrorProjectNotFound is returned when an import names a project that does not exist.
	ErrorProjectNotFound = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IMP-1010",
		Error: tidcommon.I18nMessage{
			Key:          "error.import.projectNotFound",
			DefaultValue: "Project not found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.import.projectNotFound.description",
			DefaultValue: "The project the import is for does not exist",
		},
	}

	// ErrorProjectImportNotServed is returned when an import for a project is made to a deployment that
	// does not import into projects.
	ErrorProjectImportNotServed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IMP-1011",
		Error: tidcommon.I18nMessage{
			Key:          "error.import.projectImportNotServed",
			DefaultValue: "Project imports are not served",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.import.projectImportNotServed.description",
			DefaultValue: "Import into a project through the Control Plane",
		},
	}

	// ErrorControlPlaneResourceInProject is returned when an import for a project carries a resource a project
	// never holds, such as a project or a translation.
	ErrorControlPlaneResourceInProject = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IMP-1012",
		Error: tidcommon.I18nMessage{
			Key:          "error.import.controlPlaneResourceInProject",
			DefaultValue: "Resource cannot be imported into a project",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.import.controlPlaneResourceInProject.description",
			DefaultValue: "An import into a project cannot carry a project, gateway, connection, user type, agent " +
				"type, translation or server configuration. Remove it from the content",
		},
	}

	// ErrorDeletionInProjectImport is returned for an import into a project that deletes resources.
	ErrorDeletionInProjectImport = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IMP-1013",
		Error: tidcommon.I18nMessage{
			Key:          "error.import.deletionInProjectImport",
			DefaultValue: "An import into a project cannot delete resources",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.import.deletionInProjectImport.description",
			DefaultValue: "An import into a project cannot carry deletions. " +
				"Delete the resources from the project instead",
		},
	}

	// ErrorForwardingNeedsToken is returned when an import asks for the default gateway on a call
	// without the caller's bearer token, such as one with the management API key: the default gateway
	// is reached as the caller.
	ErrorForwardingNeedsToken = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IMP-1014",
		Error: tidcommon.I18nMessage{
			Key:          "error.import.forwardingNeedsToken",
			DefaultValue: "The default gateway is reached with a bearer token only",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.import.forwardingNeedsToken.description",
			DefaultValue: "Import through the default gateway with a bearer token, " +
				"or leave throughDefaultGateway unset to import to the Control Plane's own store",
		},
	}

	// errNilEventBus is returned when the service is initialized without the event bus it audits on.
	errNilEventBus = errors.New("the import service needs an event bus")
)
