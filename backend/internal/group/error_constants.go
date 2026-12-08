// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package group

import (
	"errors"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// Client errors for group management operations.
var (
	// ErrorInvalidRequestFormat is the error returned when the request format is invalid.
	ErrorInvalidRequestFormat = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GRP-1001",
		Error: tidcommon.I18nMessage{
			Key:          "error.groupservice.invalid_request_format",
			DefaultValue: "Invalid request format",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.groupservice.invalid_request_format_description",
			DefaultValue: "The request body is malformed or contains invalid data",
		},
	}
	// ErrorMissingGroupID is the error returned when group ID is missing.
	ErrorMissingGroupID = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GRP-1002",
		Error: tidcommon.I18nMessage{
			Key:          "error.groupservice.missing_group_id",
			DefaultValue: "Invalid request format",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.groupservice.missing_group_id_description",
			DefaultValue: "Group ID is required",
		},
	}
	// ErrorGroupNotFound is the error returned when a group is not found.
	ErrorGroupNotFound = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GRP-1003",
		Error: tidcommon.I18nMessage{
			Key:          "error.groupservice.group_not_found",
			DefaultValue: "Group not found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.groupservice.group_not_found_description",
			DefaultValue: "The group with the specified id does not exist",
		},
	}
	// ErrorGroupNameConflict is the error returned when a group name conflicts.
	ErrorGroupNameConflict = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GRP-1004",
		Error: tidcommon.I18nMessage{
			Key:          "error.groupservice.group_name_conflict",
			DefaultValue: "Group name conflict",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.groupservice.group_name_conflict_description",
			DefaultValue: "A group with the same name exists under the same parent",
		},
	}
	// ErrorInvalidOUID is the error returned when parent is not found.
	ErrorInvalidOUID = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GRP-1005",
		Error: tidcommon.I18nMessage{
			Key:          "error.groupservice.invalid_ou_id",
			DefaultValue: "Invalid OU ID",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.groupservice.invalid_ou_id_description",
			DefaultValue: "Organization unit does not exists",
		},
	}
	// ErrorInvalidMemberID is the error returned when a user or app member ID is invalid.
	ErrorInvalidMemberID = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GRP-1007",
		Error: tidcommon.I18nMessage{
			Key:          "error.groupservice.invalid_member_id",
			DefaultValue: "Invalid member ID",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.groupservice.invalid_member_id_description",
			DefaultValue: "One or more user or app member IDs in the request do not exist " +
				"or do not match the claimed type",
		},
	}
	// ErrorInvalidGroupMemberID is the error returned when group member ID is invalid.
	ErrorInvalidGroupMemberID = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GRP-1008",
		Error: tidcommon.I18nMessage{
			Key:          "error.groupservice.invalid_group_member_id",
			DefaultValue: "Invalid group member ID",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.groupservice.invalid_group_member_id_description",
			DefaultValue: "One or more group member IDs in the request do not exist",
		},
	}
	// ErrorInvalidLimit is the error returned when limit parameter is invalid.
	ErrorInvalidLimit = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GRP-1011",
		Error: tidcommon.I18nMessage{
			Key:          "error.groupservice.invalid_limit_parameter",
			DefaultValue: "Invalid limit parameter",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.groupservice.invalid_limit_parameter_description",
			DefaultValue: "The limit parameter must be a positive integer",
		},
	}
	// ErrorInvalidOffset is the error returned when offset parameter is invalid.
	ErrorInvalidOffset = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GRP-1012",
		Error: tidcommon.I18nMessage{
			Key:          "error.groupservice.invalid_offset_parameter",
			DefaultValue: "Invalid offset parameter",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.groupservice.invalid_offset_parameter_description",
			DefaultValue: "The offset parameter must be a non-negative integer",
		},
	}
	// ErrorEmptyMembers is the error returned when the members list is empty.
	ErrorEmptyMembers = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GRP-1013",
		Error: tidcommon.I18nMessage{
			Key:          "error.groupservice.empty_members_list",
			DefaultValue: "Empty members list",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.groupservice.empty_members_list_description",
			DefaultValue: "The members list cannot be empty",
		},
	}
	// ErrorInvalidMemberType is the error returned when a member type is not a valid API value.
	ErrorInvalidMemberType = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GRP-1014",
		Error: tidcommon.I18nMessage{
			Key:          "error.groupservice.invalid_member_type",
			DefaultValue: "Invalid member type",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.groupservice.invalid_member_type_description",
			DefaultValue: "The member type must be 'user', 'group', or 'app'",
		},
	}
	// ErrorGroupNestingTooDeep is the error returned when group members are nested beyond the supported depth.
	ErrorGroupNestingTooDeep = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GRP-1017",
		Error: tidcommon.I18nMessage{
			Key:          "error.groupservice.group_nesting_too_deep",
			DefaultValue: "Group nesting is too deep",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.groupservice.group_nesting_too_deep_description",
			DefaultValue: "The group's members are nested more than {{param(max)}} levels deep, " +
				"which cannot be expanded",
		},
	}
	// ErrorInvalidFilter is the error returned when a group listing carries a filter it cannot apply.
	ErrorInvalidFilter = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GRP-1018",
		Error: tidcommon.I18nMessage{
			Key:          "error.groupservice.invalid_filter_parameter",
			DefaultValue: "Invalid filter parameter",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.groupservice.invalid_filter_parameter_description",
			DefaultValue: "The filter must be a single ouId eq expression with a quoted organization unit ID",
		},
	}
	// ErrorInvalidIncludeAll is the error returned when a group listing carries an includeAll value that is not
	// a boolean.
	ErrorInvalidIncludeAll = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GRP-1026",
		Error: tidcommon.I18nMessage{
			Key:          "error.groupservice.invalid_include_all_parameter",
			DefaultValue: "Invalid includeAll parameter",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.groupservice.invalid_include_all_parameter_description",
			DefaultValue: "The includeAll parameter must be true or false",
		},
	}
	// ErrorMemberOUMismatch is the error returned when the group's organization unit neither owns a
	// member nor has the member shared with it.
	ErrorMemberOUMismatch = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GRP-1019",
		Error: tidcommon.I18nMessage{
			Key:          "error.groupservice.member_ou_mismatch",
			DefaultValue: "Member not available in the group's organization unit",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.groupservice.member_ou_mismatch_description",
			DefaultValue: "One or more members are neither owned by the group's organization unit " +
				"nor shared with it",
		},
	}
	// ErrorGroupOUChangeNotAllowed is the error returned when moving a group that has members,
	// belongs to other groups, or is assigned roles.
	ErrorGroupOUChangeNotAllowed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GRP-1020",
		Error: tidcommon.I18nMessage{
			Key:          "error.groupservice.group_ou_change_not_allowed",
			DefaultValue: "Cannot change the group's organization unit",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.groupservice.group_ou_change_not_allowed_description",
			DefaultValue: "The group has members, belongs to other groups, or is assigned roles. " +
				"Remove its members, its memberships in other groups and its role assignments before moving it",
		},
	}
	// ErrorInvalidProject is the error returned when a group names a project that does not exist.
	ErrorInvalidProject = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GRP-1021",
		Error: tidcommon.I18nMessage{
			Key:          "error.groupservice.invalid_project",
			DefaultValue: "Invalid project",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.groupservice.invalid_project_description",
			DefaultValue: "No project exists with the given project ID",
		},
	}
	// ErrorOUNotInProject is the error returned when a group names an organization unit outside the
	// project it names.
	ErrorOUNotInProject = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GRP-1022",
		Error: tidcommon.I18nMessage{
			Key:          "error.groupservice.ou_not_in_project",
			DefaultValue: "Organization unit not in project",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.groupservice.ou_not_in_project_description",
			DefaultValue: "A group in a project must be in the system organization unit " +
				"or in an organization unit of the project",
		},
	}
)

// Declarative mode errors for group management operations.
var (
	// ErrorImmutableGroup is the error returned when attempting to modify a declarative group.
	ErrorImmutableGroup = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GRP-1015",
		Error: tidcommon.I18nMessage{
			Key:          "error.groupservice.cannot_modify_declarative_group",
			DefaultValue: "Cannot modify declarative group",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.groupservice.cannot_modify_declarative_group_description",
			DefaultValue: "The group is defined in declarative configuration and cannot be modified",
		},
	}
	// ErrorDeclarativeModeGroupCreateNotAllowed is the error returned when attempting to create
	// a group in declarative-only mode.
	ErrorDeclarativeModeGroupCreateNotAllowed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GRP-1016",
		Error: tidcommon.I18nMessage{
			Key:          "error.groupservice.cannot_create_group_in_declarative_only_mode",
			DefaultValue: "Cannot create group in declarative-only mode",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.groupservice.cannot_create_group_in_declarative_only_mode_description",
			DefaultValue: "Group creation is not allowed when running in declarative-only mode. " +
				"Groups must be defined in declarative configuration files",
		},
	}
)

// Internal error constants for group management operations.
var (
	// ErrGroupNotFound is returned when the group is not found in the system.
	ErrGroupNotFound = errors.New("group not found")

	// ErrGroupNameConflict is returned when a group with the same name exists under the same parent.
	ErrGroupNameConflict = errors.New("a group with the same name exists under the same parent")

	// ErrGroupDataCorrupted is returned when group data in the declarative store is malformed.
	ErrGroupDataCorrupted = errors.New("group data is corrupted")

	// errResultLimitExceededInCompositeMode is returned when composite store results exceed the configured limit.
	errResultLimitExceededInCompositeMode = errors.New("result limit exceeded in composite mode")

	// errNilEventBus is returned when the service is initialized without the event bus it audits on.
	errNilEventBus = errors.New("the group service needs an event bus")
	// ErrorManagedGroup is the error returned when attempting to change a group a control plane
	// deployed. Only a deploy from the control plane changes or removes it.
	ErrorManagedGroup = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GRP-1023",
		Error: tidcommon.I18nMessage{
			Key:          "error.groupservice.cannot_modify_managed_group",
			DefaultValue: "Cannot modify a group deployed by the control plane",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.groupservice.cannot_modify_managed_group_description",
			DefaultValue: "The group was deployed by the control plane and can only be changed there",
		},
	}
	// ErrorManagedGroupMember is the error returned when attempting to remove a member a control plane
	// deployed to a group. Members added on this deployment stay removable.
	ErrorManagedGroupMember = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GRP-1024",
		Error: tidcommon.I18nMessage{
			Key:          "error.groupservice.cannot_remove_managed_member",
			DefaultValue: "Cannot remove a member deployed by the control plane",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.groupservice.cannot_remove_managed_member_description",
			DefaultValue: "The member was deployed to the group by the control plane and can only be removed there",
		},
	}
	// ErrorPersonalAgentNotAssignable is the error returned when a personal agent is added to a group.
	ErrorPersonalAgentNotAssignable = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GRP-1025",
		Error: tidcommon.I18nMessage{
			Key:          "error.groupservice.personal_agent_not_assignable",
			DefaultValue: "Personal agent cannot be added to groups",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.groupservice.personal_agent_not_assignable_description",
			DefaultValue: "A personal agent acts only on behalf of its owner, so it cannot be a member of a group",
		},
	}
)
