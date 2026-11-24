// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"errors"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// Client errors for agent operations. Codes follow the AGT-* convention from api/agent.yaml.
var (
	// ErrorInvalidRequestFormat is returned when the request body cannot be decoded.
	ErrorInvalidRequestFormat = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1001",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_request_format",
			DefaultValue: "Invalid request format",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_request_format_description",
			DefaultValue: "The request body is malformed or contains invalid data",
		},
	}

	// ErrorInvalidRedirectURI is returned when a redirect URI fails validation.
	ErrorInvalidRedirectURI = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1002",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_redirect_uri",
			DefaultValue: "Invalid redirect URI",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_redirect_uri_description",
			DefaultValue: "One or more redirect URIs are not valid",
		},
	}

	// ErrorInvalidGrantType is returned when an unsupported grant type is requested.
	ErrorInvalidGrantType = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1003",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_grant_type",
			DefaultValue: "Invalid grant type",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_grant_type_description",
			DefaultValue: "One or more grant types are not supported",
		},
	}

	// ErrorAgentNotFound is returned when no agent exists with the given identifier.
	ErrorAgentNotFound = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1004",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.agent_not_found",
			DefaultValue: "Agent not found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.agent_not_found_description",
			DefaultValue: "The agent with the specified id does not exist",
		},
	}

	// ErrorOrganizationUnitNotFound is returned when the target OU cannot be resolved.
	ErrorOrganizationUnitNotFound = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1005",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.organization_unit_not_found",
			DefaultValue: "Organization unit not found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.organization_unit_not_found_description",
			DefaultValue: "The specified organization unit does not exist",
		},
	}

	// ErrorMissingAgentID is returned when the path id is empty.
	ErrorMissingAgentID = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1008",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.missing_agent_id",
			DefaultValue: "Missing agent ID",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.missing_agent_id_description",
			DefaultValue: "The agent ID is required",
		},
	}

	// ErrorInvalidAgentType is returned when type is empty.
	ErrorInvalidAgentType = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1010",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_agent_type",
			DefaultValue: "Invalid agent type",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_agent_type_description",
			DefaultValue: "The agent type must be provided",
		},
	}

	// ErrorInvalidLimit is returned for invalid pagination limit.
	ErrorInvalidLimit = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1011",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_limit",
			DefaultValue: "Invalid pagination parameter",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_limit_description",
			DefaultValue: "The limit parameter must be between 1 and 100",
		},
	}

	// ErrorInvalidOffset is returned for invalid pagination offset.
	ErrorInvalidOffset = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1012",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_offset",
			DefaultValue: "Invalid pagination parameter",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_offset_description",
			DefaultValue: "The offset parameter must be a non-negative integer",
		},
	}

	// ErrorAttributeConflict is returned when a unique attribute clashes with another entity.
	ErrorAttributeConflict = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1014",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.attribute_conflict",
			DefaultValue: "Attribute conflict",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.attribute_conflict_description",
			DefaultValue: "An agent with the same unique attribute value already exists",
		},
	}

	// ErrorSchemaValidationFailed is returned when agent attributes fail schema validation.
	ErrorSchemaValidationFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1015",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.schema_validation_failed",
			DefaultValue: "Schema validation failed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.schema_validation_failed_description",
			DefaultValue: "The provided attributes failed schema validation",
		},
	}

	// ErrorInvalidCredential is returned when a supplied credential is invalid.
	ErrorInvalidCredential = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1016",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_credential",
			DefaultValue: "Invalid credential",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_credential_description",
			DefaultValue: "The provided credential is invalid",
		},
	}

	// ErrorInvalidFilter is returned when the filter query parameter is malformed.
	ErrorInvalidFilter = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1020",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_filter",
			DefaultValue: "Invalid filter parameter",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_filter_description",
			DefaultValue: "The filter format is invalid",
		},
	}

	// ErrorInvalidOAuthConfiguration is returned for generic OAuth configuration validation failures.
	ErrorInvalidOAuthConfiguration = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1021",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_oauth_configuration",
			DefaultValue: "Invalid OAuth configuration",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_oauth_configuration_description",
			DefaultValue: "The provided OAuth configuration is invalid",
		},
	}

	// ErrorInvalidTokenEndpointAuthMethod is returned when the token endpoint auth method is not supported.
	ErrorInvalidTokenEndpointAuthMethod = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1022",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_token_endpoint_auth_method",
			DefaultValue: "Invalid token endpoint authentication method",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_token_endpoint_auth_method_description",
			DefaultValue: "The provided token endpoint authentication method is not supported",
		},
	}

	// ErrorInvalidPublicClientConfiguration is returned for public client misconfiguration.
	ErrorInvalidPublicClientConfiguration = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1023",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_public_client_configuration",
			DefaultValue: "Invalid public client configuration",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_public_client_configuration_description",
			DefaultValue: "The public client configuration is invalid",
		},
	}

	// ErrorInvalidCertificateType is returned when the certificate type is not supported.
	ErrorInvalidCertificateType = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1024",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_certificate_type",
			DefaultValue: "Invalid certificate type",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_certificate_type_description",
			DefaultValue: "The provided certificate type is not supported",
		},
	}

	// ErrorInvalidCertificateValue is returned when the certificate value is malformed or missing.
	ErrorInvalidCertificateValue = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1025",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_certificate_value",
			DefaultValue: "Invalid certificate value",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_certificate_value_description",
			DefaultValue: "The provided certificate value is invalid or missing",
		},
	}

	// ErrorInvalidJWKSURI is returned when the JWKS URI is not a valid SSRF-safe HTTPS URL.
	ErrorInvalidJWKSURI = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1026",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_jwks_uri",
			DefaultValue: "Invalid JWKS URI",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_jwks_uri_description",
			DefaultValue: "The JWKS URI must be a publicly reachable HTTPS URL",
		},
	}

	// ErrorCannotModifyDeclarativeResource is returned when attempting to mutate a declaratively managed agent.
	ErrorCannotModifyDeclarativeResource = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1027",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.cannot_modify_declarative_resource",
			DefaultValue: "Cannot modify declarative resource",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.cannot_modify_declarative_resource_description",
			DefaultValue: "Declaratively managed agents cannot be modified via the API",
		},
	}

	// ErrorInvalidAuthFlowID is returned when the referenced auth flow does not exist.
	ErrorInvalidAuthFlowID = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1028",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_auth_flow_id",
			DefaultValue: "Invalid auth flow ID",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_auth_flow_id_description",
			DefaultValue: "The provided authentication flow ID is invalid",
		},
	}

	// ErrorInvalidRegistrationFlowID is returned when the referenced registration flow does not exist.
	ErrorInvalidRegistrationFlowID = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1029",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_registration_flow_id",
			DefaultValue: "Invalid registration flow ID",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_registration_flow_id_description",
			DefaultValue: "The provided registration flow ID is invalid",
		},
	}

	// ErrorWhileRetrievingFlowDefinition is returned when the flow definition cannot be fetched.
	ErrorWhileRetrievingFlowDefinition = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1030",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.error_retrieving_flow_definition",
			DefaultValue: "Error retrieving flow definition",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.error_retrieving_flow_definition_description",
			DefaultValue: "An error occurred while retrieving the flow definition",
		},
	}

	// ErrorInvalidUserType is returned when an allowed user type does not exist.
	ErrorInvalidUserType = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1031",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_user_type",
			DefaultValue: "Invalid user type",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_user_type_description",
			DefaultValue: "One or more specified allowed user types are invalid",
		},
	}

	// ErrorInvalidAllowedAgentType is returned when an allowed agent type does not exist.
	ErrorInvalidAllowedAgentType = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1043",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_allowed_agent_type",
			DefaultValue: "Invalid agent type",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_allowed_agent_type_description",
			DefaultValue: "One or more specified allowed agent types are invalid",
		},
	}

	// ErrorThemeNotFound is returned when the referenced theme does not exist.
	ErrorThemeNotFound = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1032",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.theme_not_found",
			DefaultValue: "Theme not found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.theme_not_found_description",
			DefaultValue: "The specified theme does not exist",
		},
	}

	// ErrorLayoutNotFound is returned when the referenced layout does not exist.
	ErrorLayoutNotFound = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1033",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.layout_not_found",
			DefaultValue: "Layout not found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.layout_not_found_description",
			DefaultValue: "The specified layout does not exist",
		},
	}

	// ErrorInvalidResponseType is returned when an unsupported response type is supplied.
	ErrorInvalidResponseType = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1034",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_response_type",
			DefaultValue: "Invalid response type",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_response_type_description",
			DefaultValue: "One or more provided response types are invalid",
		},
	}

	// ErrorCertificateClientError is returned when a certificate operation fails due to a client error.
	ErrorCertificateClientError = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1036",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.certificate_operation_failed",
			DefaultValue: "Certificate operation failed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.certificate_operation_failed_description",
			DefaultValue: "A certificate operation failed due to invalid input",
		},
	}

	// ErrorAgentAlreadyExistsWithClientID is returned when another entity already uses the supplied client ID.
	ErrorAgentAlreadyExistsWithClientID = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1037",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.agent_already_exists_with_client_id",
			DefaultValue: "Client ID already in use",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.agent_already_exists_with_client_id_description",
			DefaultValue: "An entity with the same client ID already exists",
		},
	}

	// ErrorMultipleOAuthConfigs is returned when more than one OAuth inbound auth config is supplied.
	ErrorMultipleOAuthConfigs = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1038",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.multiple_oauth_configs",
			DefaultValue: "Multiple OAuth inbound auth configs are not allowed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.multiple_oauth_configs_description",
			DefaultValue: "An entity may have at most one inbound auth config per protocol",
		},
	}

	// ErrorOwnerNotFound is returned when the supplied owner identifier does not resolve to a known entity.
	ErrorOwnerNotFound = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1039",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.owner_not_found",
			DefaultValue: "Owner not found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.owner_not_found_description",
			DefaultValue: "The specified owner does not match any known user, application, or agent",
		},
	}

	// ErrorInvalidUserAttribute is returned when a user attribute is not valid for any
	// of the agent's allowed user types.
	ErrorInvalidUserAttribute = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1040",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_user_attribute",
			DefaultValue: "Invalid user attribute",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_user_attribute_description",
			DefaultValue: "One or more user attributes are not valid for the configured allowed user types",
		},
	}

	// ErrorInvalidLogoURL is returned when the supplied logo URL fails validation.
	ErrorInvalidLogoURL = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1041",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_logo_url",
			DefaultValue: "Invalid logo URL",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_logo_url_description",
			DefaultValue: "The provided logo URL is not valid",
		},
	}

	// ErrorInvalidSubjectAttributeMapping is returned when the subject attribute mapping references an
	// attribute that is not unique, required, and string-typed in an allowed agent type.
	ErrorInvalidSubjectAttributeMapping = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1042",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_subject_attribute_mapping",
			DefaultValue: "Invalid subject attribute mapping",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.agentservice.invalid_subject_attribute_mapping_description",
			DefaultValue: "The subject attribute mapping must reference an attribute that is unique, required, " +
				"and string-typed in an allowed agent type",
		},
	}

	// ErrorMissingDelegationGrantType is returned when a delegated agent is given grant types beyond
	// client credentials but none that lets it act for a user.
	ErrorMissingDelegationGrantType = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1044",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.missing_delegation_grant_type",
			DefaultValue: "Missing required grant types for a delegated agent",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.missing_delegation_grant_type_description",
			DefaultValue: "A delegated agent needs at least one of these grant types: {{param(grantTypes)}}",
		},
	}

	// ErrorInvalidLifespan is returned when validUntil is not a valid RFC 3339 instant.
	ErrorInvalidLifespan = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1045",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_lifespan",
			DefaultValue: "Invalid lifespan",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_lifespan_description",
			DefaultValue: "validUntil must be an RFC 3339 date and time, or null for an agent that does not expire",
		},
	}

	// ErrorLifespanNotInFuture is returned when validUntil is not later than the current time.
	ErrorLifespanNotInFuture = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1046",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.lifespan_not_in_future",
			DefaultValue: "Lifespan must end in the future",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.lifespan_not_in_future_description",
			DefaultValue: "validUntil must be later than the current time",
		},
	}

	// ErrorInvalidProject is returned when an agent names a project that does not exist.
	ErrorInvalidProject = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1047",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_project",
			DefaultValue: "Invalid project",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_project_description",
			DefaultValue: "No project exists with the given project ID",
		},
	}

	// ErrorOUNotInProject is returned when an agent in a project names an organization unit that does not
	// exist.
	ErrorOUNotInProject = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1048",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.ou_not_in_project",
			DefaultValue: "Organization unit not found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.ou_not_in_project_description",
			DefaultValue: "The organization unit does not exist",
		},
	}

	// ErrorInvalidOwner is returned when an agent's owner is not an object, has a field of the wrong type, has no
	// ID, an ID that is too long or does not match its ID type, an unknown ID type, or is local but not identified
	// by its entity ID.
	ErrorInvalidOwner = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1049",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_owner",
			DefaultValue: "Invalid owner",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.agentservice.invalid_owner_description",
			DefaultValue: "The owner must be an object whose id is at most 256 characters and matches its idType, " +
				"with a uuid for a local owner",
		},
	}

	// ErrorProjectRequired is returned when an agent is created without a project.
	ErrorProjectRequired = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1050",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.project_required",
			DefaultValue: "Project required",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.project_required_description",
			DefaultValue: "Set projectId to the project the agent belongs to",
		},
	}

	// ErrorMissingClientID is returned when an agent is looked up by an empty client ID.
	ErrorMissingClientID = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1051",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.missing_client_id",
			DefaultValue: "Missing client ID",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.missing_client_id_description",
			DefaultValue: "A client ID is required to find an agent by its OAuth client",
		},
	}

	// ErrorClientSecretNotUsed is returned when a client secret is regenerated for an agent that does not
	// authenticate with one.
	ErrorClientSecretNotUsed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1052",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.client_secret_not_used",
			DefaultValue: "Agent has no client secret",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.client_secret_not_used_description",
			DefaultValue: "Only an agent that authenticates with a client secret can have its secret regenerated",
		},
	}

	// ErrorOrganizationUnitMismatch is returned when an agent's organization unit is outside the
	// organization unit tree of its agent type.
	ErrorOrganizationUnitMismatch = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1053",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.organization_unit_mismatch",
			DefaultValue: "Organization unit mismatch",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.agentservice.organization_unit_mismatch_description",
			DefaultValue: "The organization unit does not match the agent type configuration: it must be " +
				"the agent type's organization unit or one of its descendants",
		},
	}

	// ErrorAgentTypeNotFound is returned when the agent's type does not exist, or the caller cannot read it. Both
	// read the same, so the error reveals nothing about agent types out of the caller's reach.
	ErrorAgentTypeNotFound = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1054",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.agent_type_not_found",
			DefaultValue: "Agent type not found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.agent_type_not_found_description",
			DefaultValue: "No agent type with that handle exists, or the caller cannot view it",
		},
	}

	// ErrorAnyAgentTypeNotAlone is returned when * is combined with other entries in allowedAgentTypes.
	ErrorAnyAgentTypeNotAlone = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1055",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.any_agent_type_not_alone",
			DefaultValue: "Invalid allowed agent types",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.any_agent_type_not_alone_description",
			DefaultValue: "* must be the only entry in allowedAgentTypes",
		},
	}

	// ErrorGrantTypeNotAllowedForPersonalAgent is returned when a personal agent is given a grant type
	// outside the personal set.
	ErrorGrantTypeNotAllowedForPersonalAgent = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1056",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.grant_type_not_allowed_for_personal_agent",
			DefaultValue: "Grant type not allowed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.agentservice.grant_type_not_allowed_for_personal_agent_description",
			DefaultValue: "A personal agent can only use the authorization code, CIBA, device code, " +
				"and refresh token grants",
		},
	}

	// ErrorInvalidKind is returned when an agent names a kind that is not known.
	ErrorInvalidKind = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1057",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_kind",
			DefaultValue: "Invalid kind",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_kind_description",
			DefaultValue: "The agent kind is not a known kind",
		},
	}

	// ErrorInvalidPublicKey is returned when a personal agent's public key is not a JWKS document with at
	// least one key.
	ErrorInvalidPublicKey = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1058",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_public_key",
			DefaultValue: "Invalid public key",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_public_key_description",
			DefaultValue: "The public key must be a JWKS document with at least one key",
		},
	}

	// ErrorPersonalAgentSecretNotRegenerable is returned when a client secret is regenerated for a personal agent.
	ErrorPersonalAgentSecretNotRegenerable = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1059",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.personal_agent_secret_not_regenerable",
			DefaultValue: "Secret cannot be regenerated",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.personal_agent_secret_not_regenerable_description",
			DefaultValue: "A personal agent's client secret cannot be regenerated",
		},
	}

	// ErrorAuthenticationRequired is returned when a self-service request carries no authenticated caller.
	ErrorAuthenticationRequired = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1060",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.authentication_required",
			DefaultValue: "Authentication required",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.authentication_required_description",
			DefaultValue: "The request needs a user access token",
		},
	}

	// ErrorDelegatedTokenNotAllowed is returned when an owner's agents are managed with a delegated token, such as
	// an agent's own token for its owner.
	ErrorDelegatedTokenNotAllowed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1061",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.delegated_token_not_allowed",
			DefaultValue: "Delegated token not allowed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.delegated_token_not_allowed_description",
			DefaultValue: "A token issued to a client acting for the user cannot manage the user's agents",
		},
	}

	// ErrorOwnerSuspended is returned when creating a personal agent for a user whose account is suspended.
	ErrorOwnerSuspended = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1062",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.owner_suspended",
			DefaultValue: "Owner suspended",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.owner_suspended_description",
			DefaultValue: "A personal agent cannot be created for a user whose account is suspended",
		},
	}

	// ErrorManagedAgent is the error returned when attempting to change an agent a control plane deployed.
	// Only a deploy from the control plane changes or removes it.
	ErrorManagedAgent = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1063",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.managed_agent",
			DefaultValue: "Cannot modify an agent deployed by the control plane",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.managed_agent_description",
			DefaultValue: "The agent was deployed by the control plane and can only be changed there",
		},
	}

	// ErrorPersonalAgentOwnerImmutable is returned when an update names a different owner for a personal agent.
	ErrorPersonalAgentOwnerImmutable = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1064",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.personal_agent_owner_immutable",
			DefaultValue: "Owner cannot be changed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.personal_agent_owner_immutable_description",
			DefaultValue: "A personal agent keeps the owner it was registered for",
		},
	}

	// ErrorDeviceGrantFlowRequired is returned when Device Code is enabled without an assigned flow.
	ErrorDeviceGrantFlowRequired = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1065",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.device_grant_flow_required",
			DefaultValue: "Device Grant flow is required",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.device_grant_flow_required_description",
			DefaultValue: "Assign a Device Grant flow before enabling the Device Code grant type",
		},
	}

	// ErrorInvalidDeviceGrantFlowID is returned when an invalid Device Grant flow is assigned.
	ErrorInvalidDeviceGrantFlowID = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1066",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_device_grant_flow_id",
			DefaultValue: "Invalid Device Grant flow ID",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_device_grant_flow_id_description",
			DefaultValue: "The assigned flow must be a valid Device Grant flow",
		},
	}

	// ErrorAgentFlowMismatch is returned when a flow reached from an agent's configured flow
	// conflicts with the agent's flow assignment.
	ErrorAgentFlowMismatch = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1067",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.agent_flow_mismatch",
			DefaultValue: "Conflicting flow references",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.agentservice.agent_flow_mismatch_description",
			DefaultValue: "The {{param(sourceFlowType)}} flow references a different " +
				"{{param(flowType)}} flow than the one configured on the agent. " +
				"Both must point to the same {{param(flowType)}} flow.",
		},
	}

	// ErrorCredentialUpdateNotAllowed is returned when an update carries a credential attribute.
	ErrorCredentialUpdateNotAllowed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1068",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.credential_update_not_allowed",
			DefaultValue: "Credential update not allowed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.credential_update_not_allowed_description",
			DefaultValue: "The credential updates through this endpoint are not allowed",
		},
	}

	// ErrorPersonalAgentCredentialsNotUpdatable is returned when an administrator sets a personal agent's credentials.
	ErrorPersonalAgentCredentialsNotUpdatable = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1069",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.personal_agent_credentials_not_updatable",
			DefaultValue: "Credentials cannot be updated",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.personal_agent_credentials_not_updatable_description",
			DefaultValue: "A personal agent's credentials can only be set by its owner",
		},
	}

	// ErrorInvalidIncludeAll is returned when an agent listing carries an includeAll value that is not a boolean.
	ErrorInvalidIncludeAll = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1070",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_include_all_parameter",
			DefaultValue: "Invalid includeAll parameter",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_include_all_parameter_description",
			DefaultValue: "The includeAll parameter must be true or false",
		},
	}
	// errCIBAFlowRequired is returned when the CIBA grant is enabled without an assigned flow.
	errCIBAFlowRequired = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1071",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.ciba_flow_required",
			DefaultValue: "CIBA flow is required",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.ciba_flow_required_description",
			DefaultValue: "Assign a CIBA flow before enabling the CIBA grant type",
		},
	}
	// errInvalidCIBAFlowID is returned when an invalid CIBA flow is assigned.
	errInvalidCIBAFlowID = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1072",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_ciba_flow_id",
			DefaultValue: "Invalid CIBA flow ID",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.invalid_ciba_flow_id_description",
			DefaultValue: "The assigned flow must be a valid CIBA flow that calls this agent's Authentication flow",
		},
	}
	// errorOwnerAddressUnavailable is returned when a credential reset for an agent has no owner email address to
	// send its link to.
	errorOwnerAddressUnavailable = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1073",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.owner_address_unavailable",
			DefaultValue: "Owner email address unavailable",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.owner_address_unavailable_description",
			DefaultValue: "The agent has no owner with an email address to send the reset link to",
		},
	}
	// errorOwnerHeld is the client error returned when the reset link of an agent's credential would go to an
	// owner who is suspended or whose account has expired.
	errorOwnerHeld = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1074",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.owner_held",
			DefaultValue: "Agent owner is suspended or expired",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.owner_held_description",
			DefaultValue: "The agent's owner is suspended or expired, so they cannot reset its credential",
		},
	}
	// errorOwnerUnverified is returned when the reset link of an agent's credential would go to an external owner
	// who has not verified their email address.
	errorOwnerUnverified = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1075",
		Error: tidcommon.I18nMessage{
			Key:          "error.agentservice.owner_unverified",
			DefaultValue: "Agent owner is not verified",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.agentservice.owner_unverified_description",
			DefaultValue: "The agent's external owner must verify their email address before a reset link is sent",
		},
	}
)

// errInvalidDeclarativeLifespan is returned when a declarative agent's validUntil is not an RFC 3339
// date and time.
var errInvalidDeclarativeLifespan = errors.New("validUntil must be an RFC 3339 date and time")

// errNilEventBus is returned when the service is initialized without the event bus it audits on.
var errNilEventBus = errors.New("the agent service needs an event bus")
