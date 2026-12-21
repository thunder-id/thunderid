// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package ou

import (
	"errors"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
)

// Client errors for organization unit management operations.
var (
	// ErrorInvalidRequestFormat is the error returned when the request format is invalid.
	ErrorInvalidRequestFormat = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OU-1001",
		Error: tidcommon.I18nMessage{
			Key:          "error.ouservice.invalid_request_format",
			DefaultValue: "Invalid request format",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.ouservice.invalid_request_format_description",
			DefaultValue: "The request body is malformed, contains invalid data, or required fields are missing/empty",
		},
	}
	// ErrorMissingOUID is the error returned when organization unit ID is missing.
	ErrorMissingOUID = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OU-1002",
		Error: tidcommon.I18nMessage{
			Key:          "error.ouservice.missing_ou_id",
			DefaultValue: "Invalid request format",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.ouservice.missing_ou_id_description",
			DefaultValue: "Organization unit ID is required",
		},
	}
	// ErrorOrganizationUnitNotFound is the error returned when an organization unit is not found.
	ErrorOrganizationUnitNotFound = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OU-1003",
		Error: tidcommon.I18nMessage{
			Key:          "error.ouservice.organization_unit_not_found",
			DefaultValue: "Organization unit not found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.ouservice.organization_unit_not_found_description",
			DefaultValue: "The organization unit with the specified id does not exist",
		},
	}
	// ErrorOrganizationUnitNameConflict is the error returned when an organization unit name
	// conflicts. Defined by the provider contract, since the flow engine branches on its code.
	ErrorOrganizationUnitNameConflict = providers.ErrorOrganizationUnitNameConflict
	// ErrorParentOrganizationUnitNotFound is the error returned when parent organization unit is not found.
	ErrorParentOrganizationUnitNotFound = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OU-1005",
		Error: tidcommon.I18nMessage{
			Key:          "error.ouservice.parent_organization_unit_not_found",
			DefaultValue: "Parent organization unit not found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.ouservice.parent_organization_unit_not_found_description",
			DefaultValue: "Parent organization unit not found",
		},
	}
	// ErrorCannotDeleteOrganizationUnit is the error returned when organization unit cannot be deleted.
	ErrorCannotDeleteOrganizationUnit = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OU-1006",
		Error: tidcommon.I18nMessage{
			Key:          "error.ouservice.organization_unit_has_children",
			DefaultValue: "Organization unit has children",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.ouservice.organization_unit_has_children_description",
			DefaultValue: "Cannot delete an organization unit while other resources, such as child organization " +
				"units, users, groups, roles or applications, belong to it or refer to it",
		},
	}
	// ErrorCircularDependency is the error returned when a circular dependency is detected.
	ErrorCircularDependency = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OU-1007",
		Error: tidcommon.I18nMessage{
			Key:          "error.ouservice.circular_dependency_detected",
			DefaultValue: "Circular dependency detected",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.ouservice.circular_dependency_detected_description",
			DefaultValue: "Setting this parent would create a circular dependency",
		},
	}
	// ErrorOrganizationUnitHandleConflict is the error returned when an organization unit handle
	// conflicts. Defined by the provider contract, since the flow engine branches on its code.
	ErrorOrganizationUnitHandleConflict = providers.ErrorOrganizationUnitHandleConflict
	// ErrorInvalidHandlePath is the error returned when handle path is invalid.
	ErrorInvalidHandlePath = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OU-1009",
		Error: tidcommon.I18nMessage{
			Key:          "error.ouservice.invalid_handle_path",
			DefaultValue: "Invalid handle path",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.ouservice.invalid_handle_path_description",
			DefaultValue: "The specified handle path does not exist",
		},
	}
	// ErrorInvalidLimit is the error returned when limit parameter is invalid.
	ErrorInvalidLimit = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OU-1010",
		Error: tidcommon.I18nMessage{
			Key:          "error.ouservice.invalid_limit_parameter",
			DefaultValue: "Invalid limit parameter",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.ouservice.invalid_limit_parameter_description",
			DefaultValue: "The limit parameter must be a positive integer",
		},
	}
	// ErrorInvalidOffset is the error returned when offset parameter is invalid.
	ErrorInvalidOffset = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OU-1011",
		Error: tidcommon.I18nMessage{
			Key:          "error.ouservice.invalid_offset_parameter",
			DefaultValue: "Invalid offset parameter",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.ouservice.invalid_offset_parameter_description",
			DefaultValue: "The offset parameter must be a non-negative integer",
		},
	}
	// ErrorCannotModifyDeclarativeResource is the error returned when trying to modify a declarative resource.
	ErrorCannotModifyDeclarativeResource = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OU-1012",
		Error: tidcommon.I18nMessage{
			Key:          "error.ouservice.cannot_modify_declarative_resource",
			DefaultValue: "Cannot modify declarative resource",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.ouservice.cannot_modify_declarative_resource_description",
			DefaultValue: "The organization unit is declarative and cannot be modified or deleted",
		},
	}
	// ErrorResultLimitExceeded is the error returned when the result limit is exceeded in composite mode.
	ErrorResultLimitExceeded = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OU-1013",
		Error: tidcommon.I18nMessage{
			Key:          "error.ouservice.result_limit_exceeded",
			DefaultValue: "Result limit exceeded",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.ouservice.result_limit_exceeded_description",
			DefaultValue: serverconst.CompositeStoreLimitWarning,
		},
	}
	// ErrorInvalidFilter is the error returned when the filter parameter is invalid.
	ErrorInvalidFilter = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OU-1014",
		Error: tidcommon.I18nMessage{
			Key:          "error.ouservice.invalid_filter",
			DefaultValue: "Invalid filter parameter",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.ouservice.invalid_filter_description",
			DefaultValue: "The filter parameter is invalid. Use format: attribute (eq|gt|lt) \"value\"",
		},
	}
	// ErrorSignedInUserRequired is the error returned when the organization units a sign-in may land in are
	// asked for without a signed-in user the entity store holds.
	ErrorSignedInUserRequired = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OU-1020",
		Error: tidcommon.I18nMessage{
			Key:          "error.ouservice.signed_in_user_required",
			DefaultValue: "Signed-in user required",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.ouservice.signed_in_user_required_description",
			DefaultValue: "Organization units are listed only for a signed-in user",
		},
	}
	// ErrorCannotDeleteSystemOU is the error returned when the system organization unit is deleted.
	ErrorCannotDeleteSystemOU = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OU-1021",
		Error: tidcommon.I18nMessage{
			Key:          "error.ouservice.cannot_delete_system_ou",
			DefaultValue: "System organization unit cannot be deleted",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.ouservice.cannot_delete_system_ou_description",
			DefaultValue: "The deployment configuration names this organization unit in server.system_ou_id",
		},
	}
	// ErrorInvalidProject is returned when an organization unit names a project that does not exist.
	ErrorInvalidProject = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OU-1022",
		Error: tidcommon.I18nMessage{
			Key:          "error.ouservice.invalid_project",
			DefaultValue: "Invalid project",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.ouservice.invalid_project_description",
			DefaultValue: "No project exists with the given project ID",
		},
	}
	// ErrorProjectRequired is returned when an organization unit is created without a project on a deployment
	// that requires one.
	ErrorProjectRequired = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OU-1023",
		Error: tidcommon.I18nMessage{
			Key:          "error.ouservice.project_required",
			DefaultValue: "Project required",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.ouservice.project_required_description",
			DefaultValue: "An organization unit must belong to a project. " +
				"Set projectId to the project it belongs to",
		},
	}
	// ErrorParentInAnotherProject is returned when an organization unit names a parent that is not in its project.
	ErrorParentInAnotherProject = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OU-1024",
		Error: tidcommon.I18nMessage{
			Key:          "error.ouservice.parent_in_another_project",
			DefaultValue: "Parent in another project",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.ouservice.parent_in_another_project_description",
			DefaultValue: "An organization unit must be in the same project as its parent, " +
				"unless its parent is the system organization unit",
		},
	}
	// ErrorSystemOUInProject is returned when the system organization unit names a project.
	ErrorSystemOUInProject = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OU-1025",
		Error: tidcommon.I18nMessage{
			Key:          "error.ouservice.system_ou_in_project",
			DefaultValue: "System organization unit in a project",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.ouservice.system_ou_in_project_description",
			DefaultValue: "The system organization unit is shared by every project and cannot belong to one",
		},
	}
	// ErrorProjectMoveWithResources is returned when an organization unit moves to another project while it, or an
	// organization unit beneath it, still holds resources.
	ErrorProjectMoveWithResources = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OU-1027",
		Error: tidcommon.I18nMessage{
			Key:          "error.ouservice.project_move_with_resources",
			DefaultValue: "Organization unit holds resources",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.ouservice.project_move_with_resources_description",
			DefaultValue: "An organization unit can move to another project only while it and the organization " +
				"units beneath it hold no resources",
		},
	}
	// ErrorPlacementWithFilter is the error returned when a placement listing is asked for with a filter. The
	// listing leads with the system organization unit, which a filter could not page around.
	ErrorPlacementWithFilter = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OU-1028",
		Error: tidcommon.I18nMessage{
			Key:          "error.ouservice.placement_with_filter",
			DefaultValue: "Filter not supported with placement",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.ouservice.placement_with_filter_description",
			DefaultValue: "The placement listing cannot be filtered. Remove the filter parameter or the placement " +
				"parameter",
		},
	}
	// ErrorInvalidIncludeAll is the error returned when an organization unit listing carries an includeAll value
	// that is not a boolean.
	ErrorInvalidIncludeAll = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OU-1029",
		Error: tidcommon.I18nMessage{
			Key:          "error.ouservice.invalid_include_all_parameter",
			DefaultValue: "Invalid includeAll parameter",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.ouservice.invalid_include_all_parameter_description",
			DefaultValue: "The includeAll parameter must be true or false",
		},
	}
	// ErrorInvalidOUType is the error returned when an organization unit names a type that does not exist.
	ErrorInvalidOUType = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OU-1030",
		Error: tidcommon.I18nMessage{
			Key:          "error.ouservice.invalid_ou_type",
			DefaultValue: "Invalid organization unit type",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.ouservice.invalid_ou_type_description",
			DefaultValue: "No organization unit type has the given handle",
		},
	}
	// ErrorInvalidOUAttributes is the error returned when the attributes of an organization unit do not match
	// the schema of its type.
	ErrorInvalidOUAttributes = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OU-1031",
		Error: tidcommon.I18nMessage{
			Key:          "error.ouservice.invalid_ou_attributes",
			DefaultValue: "Invalid organization unit attributes",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.ouservice.invalid_ou_attributes_description",
			DefaultValue: "The attributes do not match the schema of the organization unit type",
		},
	}
	// ErrorOUAttributeConflict is the error returned when a unique attribute of an organization unit has a value
	// that is already in use.
	ErrorOUAttributeConflict = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OU-1032",
		Error: tidcommon.I18nMessage{
			Key:          "error.ouservice.ou_attribute_conflict",
			DefaultValue: "Attribute value already in use",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.ouservice.ou_attribute_conflict_description",
			DefaultValue: "A unique attribute of the organization unit type already has this value. Use another value",
		},
	}
	// ErrorOUTypeNotAllowed is the error returned when an organization unit names a type that is not owned by one
	// of its ancestors.
	ErrorOUTypeNotAllowed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OU-1033",
		Error: tidcommon.I18nMessage{
			Key:          "error.ouservice.ou_type_not_allowed",
			DefaultValue: "Organization unit type not allowed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.ouservice.ou_type_not_allowed_description",
			DefaultValue: "The organization unit type must be owned by an ancestor of the organization unit. " +
				"Use a type of a parent organization unit or the default type",
		},
	}
)

// Error variables
var (
	// ErrOrganizationUnitNotFound is returned when the organization unit is not found in the system.
	ErrOrganizationUnitNotFound = errors.New("organization unit not found")
	// ErrCannotUpdateDeclarativeOU is returned when attempting to update a declarative organization unit.
	ErrCannotUpdateDeclarativeOU = errors.New("cannot update declarative organization unit")
	// ErrCannotDeleteDeclarativeOU is returned when attempting to delete a declarative organization unit.
	ErrCannotDeleteDeclarativeOU = errors.New("cannot delete declarative organization unit")
	// ErrResultLimitExceededInCompositeMode is returned when the result limit is exceeded in composite mode.
	ErrResultLimitExceededInCompositeMode = errors.New("result limit exceeded in composite mode")

	// ErrorManagedOrganizationUnit is the error returned when attempting to change an organization unit a
	// control plane deployed. Only a deploy from the control plane changes or removes it.
	ErrorManagedOrganizationUnit = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OU-1026",
		Error: tidcommon.I18nMessage{
			Key:          "error.ouservice.cannot_modify_managed_resource",
			DefaultValue: "Cannot modify an organization unit deployed by the control plane",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.ouservice.cannot_modify_managed_resource_description",
			DefaultValue: "The organization unit was deployed by the control plane and can only be changed there",
		},
	}

	// errNilEventBus is returned when the service is initialized without the event bus it audits on.
	errNilEventBus = errors.New("the organization unit service needs an event bus")
)
