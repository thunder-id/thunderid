// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package flowexec

import (
	"github.com/thunder-id/thunderid/internal/system/error/apierror"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// Client error structs

// APIErrorFlowRequestJSONDecodeError defines the error response for json decode errors.
var APIErrorFlowRequestJSONDecodeError = apierror.ErrorResponse{
	Code: "FES-1001",
	Message: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.invalid_request_payload",
		DefaultValue: "Invalid request payload",
	},
	Description: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.invalid_request_payload_description",
		DefaultValue: "Failed to decode request payload",
	},
}

// APIErrorInvalidSessionData defines the error response for a sessionData entry missing its flow
// identifier or session handle.
var APIErrorInvalidSessionData = apierror.ErrorResponse{
	Code: "FES-1021",
	Message: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.invalid_session_data",
		DefaultValue: "Invalid session data",
	},
	Description: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.invalid_session_data_description",
		DefaultValue: "Each session data entry needs a flow identifier and a session handle",
	},
}

// APIErrorOUIDNotAllowed defines the error response for an organization unit named on a request that does
// not start a sign-in flow.
var APIErrorOUIDNotAllowed = apierror.ErrorResponse{
	Code: "FES-1026",
	Message: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.ou_id_not_allowed",
		DefaultValue: "Invalid request",
	},
	Description: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.ou_id_not_allowed_description",
		DefaultValue: "An organization unit can be named only on a request that starts a sign-in flow",
	},
}

// APIErrorMaxAgeNotAllowed defines the error response for a maxAge that is negative or named on a request that
// does not start a sign-in flow.
var APIErrorMaxAgeNotAllowed = apierror.ErrorResponse{
	Code: "FES-1033",
	Message: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.max_age_not_allowed",
		DefaultValue: "Invalid request",
	},
	Description: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.max_age_not_allowed_description",
		DefaultValue: "A maximum authentication age must be zero or more and can be given only to start a sign-in flow",
	},
}

// ErrorNodeResponse defines the error response for errors received from nodes.
var ErrorNodeResponse = tidcommon.ServiceError{
	Code: "FES-1002",
	Type: tidcommon.ClientErrorType,
	Error: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.invalid_node_response",
		DefaultValue: "Invalid node response",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.invalid_node_response_description",
		DefaultValue: "Error response received from the node",
	},
}

// ErrorInvalidAppID defines the error response for invalid app ID errors.
var ErrorInvalidAppID = tidcommon.ServiceError{
	Code: "FES-1003",
	Type: tidcommon.ClientErrorType,
	Error: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.invalid_app_id",
		DefaultValue: "Invalid request",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.invalid_app_id_description",
		DefaultValue: "Invalid app ID provided in the request",
	},
}

// ErrorInvalidExecutionID defines the error response for invalid execution ID errors.
var ErrorInvalidExecutionID = tidcommon.ServiceError{
	Code: "FES-1004",
	Type: tidcommon.ClientErrorType,
	Error: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.invalid_execution_id",
		DefaultValue: "Invalid request",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.invalid_execution_id_description",
		DefaultValue: "Invalid flow execution ID provided in the request",
	},
}

// ErrorInvalidFlowType defines the error response for invalid flow type errors.
var ErrorInvalidFlowType = tidcommon.ServiceError{
	Code: "FES-1005",
	Type: tidcommon.ClientErrorType,
	Error: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.invalid_flow_type",
		DefaultValue: "Invalid request",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.invalid_flow_type_description",
		DefaultValue: "Invalid flow type provided in the request",
	},
}

// ErrorRegistrationFlowDisabled defines the error response for registration flow disabled errors.
var ErrorRegistrationFlowDisabled = tidcommon.ServiceError{
	Code: "FES-1006",
	Type: tidcommon.ClientErrorType,
	Error: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.registration_not_allowed",
		DefaultValue: "Registration not allowed",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.registration_not_allowed_description",
		DefaultValue: "Registration flow is disabled for the application",
	},
}

// ErrorApplicationRetrievalClientError defines the error response for application retrieval client errors.
var ErrorApplicationRetrievalClientError = tidcommon.ServiceError{
	Code: "FES-1007",
	Type: tidcommon.ClientErrorType,
	Error: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.application_retrieval_error",
		DefaultValue: "Application retrieval error",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.application_retrieval_error_description",
		DefaultValue: "Error while retrieving application details",
	},
}

// ErrorInvalidFlowInitContext defines the error response for invalid flow init context.
var ErrorInvalidFlowInitContext = tidcommon.ServiceError{
	Code: "FES-1008",
	Type: tidcommon.ClientErrorType,
	Error: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.invalid_flow_init_context",
		DefaultValue: "Invalid request",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.invalid_flow_init_context_description",
		DefaultValue: "Invalid flow initialization context provided",
	},
}

// ErrorRecoveryFlowDisabled defines the error response for recovery flow disabled errors.
var ErrorRecoveryFlowDisabled = tidcommon.ServiceError{
	Code: "FES-1009",
	Type: tidcommon.ClientErrorType,
	Error: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.recovery_not_allowed",
		DefaultValue: "Recovery not allowed",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.recovery_not_allowed_description",
		DefaultValue: "Recovery flow is disabled for the application",
	},
}

// ErrorDeviceGrantFlowDisabled defines the error response when Device Grant is not configured.
var ErrorDeviceGrantFlowDisabled = tidcommon.ServiceError{
	Code: "FES-1024",
	Type: tidcommon.ClientErrorType,
	Error: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.device_grant_not_allowed",
		DefaultValue: "Device Grant not allowed",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.device_grant_not_allowed_description",
		DefaultValue: "Device Grant flow is not configured for the application",
	},
}

// ErrorDirectFlowInitiationNotPermitted defines the error for applications that do not allow
// direct flow initiation via the HTTP endpoint (e.g. authorization_code grant type apps).
var ErrorDirectFlowInitiationNotPermitted = tidcommon.ServiceError{
	Code: "FES-1010",
	Type: tidcommon.ClientErrorType,
	Error: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.direct_flow_initiation_not_permitted",
		DefaultValue: "Direct flow initiation not permitted",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.direct_flow_initiation_not_permitted_description",
		DefaultValue: "Direct flow initiation is not permitted for this application type",
	},
}

// ErrorFlowSecretRequired defines the error when a backend application initiates a new flow
// without providing its Flow Secret.
var ErrorFlowSecretRequired = tidcommon.ServiceError{
	Code: "FES-1011",
	Type: tidcommon.ClientErrorType,
	Error: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.flow_secret_required",
		DefaultValue: "Authentication required",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.flow_secret_required_description",
		DefaultValue: "Backend applications must provide a valid flow secret to initiate a new flow",
	},
}

// ErrorFlowSecretInvalid defines the error when a backend application provides an incorrect
// Flow Secret when initiating a new flow.
var ErrorFlowSecretInvalid = tidcommon.ServiceError{
	Code: "FES-1012",
	Type: tidcommon.ClientErrorType,
	Error: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.flow_secret_invalid",
		DefaultValue: "Authentication failed",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.flow_secret_invalid_description",
		DefaultValue: "The provided flow secret is invalid",
	},
}

// ErrorMaxCallDepthExceeded defines the error when the maximum allowed call depth is exceeded
// during flow execution.
var ErrorMaxCallDepthExceeded = tidcommon.ServiceError{
	Code: "FES-1013",
	Type: tidcommon.ClientErrorType,
	Error: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.max_call_depth_exceeded",
		DefaultValue: "Maximum call depth exceeded",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.max_call_depth_exceeded_description",
		DefaultValue: "The maximum allowed call depth has been exceeded during flow execution",
	},
}

// ErrorAttestationRequired defines the error when a mobile application initiates a new flow without
// presenting a platform attestation token.
var ErrorAttestationRequired = tidcommon.ServiceError{
	Code: "FES-1014",
	Type: tidcommon.ClientErrorType,
	Error: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.attestation_required",
		DefaultValue: "Authentication required",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.attestation_required_description",
		DefaultValue: "Mobile applications must present a valid attestation token to initiate a new flow",
	},
}

// ErrorAttestationInvalid defines the error when a mobile application presents an attestation token
// that fails verification.
var ErrorAttestationInvalid = tidcommon.ServiceError{
	Code: "FES-1015",
	Type: tidcommon.ClientErrorType,
	Error: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.attestation_invalid",
		DefaultValue: "Authentication failed",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.attestation_invalid_description",
		DefaultValue: "The provided attestation token is invalid",
	},
}

// ErrorAttestationNotConfigured defines the error when a mobile application initiates a flow but has
// no platform attestation configured. Mobile apps must configure attestation to access the flow APIs.
var ErrorAttestationNotConfigured = tidcommon.ServiceError{
	Code: "FES-1016",
	Type: tidcommon.ClientErrorType,
	Error: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.attestation_not_configured",
		DefaultValue: "Attestation not configured",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.attestation_not_configured_description",
		DefaultValue: "Mobile applications must configure platform attestation to initiate a flow",
	},
}

// ErrorFlowAuthenticationRequired defines the error returned when a flow that requires an
// authenticated caller is invoked without one.
var ErrorFlowAuthenticationRequired = tidcommon.ServiceError{
	Code: "FES-1017",
	Type: tidcommon.ClientErrorType,
	Error: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.administration_authentication_required",
		DefaultValue: "Authentication required",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.administration_authentication_required_description",
		DefaultValue: "This flow requires an authenticated caller",
	},
}

// ErrorFlowIDExecutionNotPermitted is returned when direct execution by ID targets a non-administrative flow.
var ErrorFlowIDExecutionNotPermitted = tidcommon.ServiceError{
	Code: "FES-1018",
	Type: tidcommon.ClientErrorType,
	Error: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.flow_id_execution_not_permitted",
		DefaultValue: "Flow execution not permitted",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.flow_id_execution_not_permitted_description",
		DefaultValue: "The selected flow cannot be executed directly by its ID",
	},
}

// ErrorAdministrationPermissionRequired defines the error returned when a flow that acts for its caller runs for
// a caller holding no system permission: the caller who sent the step, or the caller who started the flow,
// whom a step without a token runs as.
var ErrorAdministrationPermissionRequired = tidcommon.ServiceError{
	Code: "FES-1019",
	Type: tidcommon.ClientErrorType,
	Error: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.administration_permission_required",
		DefaultValue: "Insufficient permissions",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.administration_permission_required_description",
		DefaultValue: "This flow requires a caller holding a system permission",
	},
}

// ErrorFlowApplicationNotUsable is returned when the application driving a flow is suspended. It
// does not say why.
var ErrorFlowApplicationNotUsable = tidcommon.ServiceError{
	Code: "FES-1020",
	Type: tidcommon.ClientErrorType,
	Error: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.application_not_usable",
		DefaultValue: "Flow execution not permitted",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.application_not_usable_description",
		DefaultValue: "The flow cannot be executed for the requested application",
	},
}

// ErrorFlowConnectionNotSet is returned when a flow needs an identity provider that was never set for the
// organization unit of the application driving it.
var ErrorFlowConnectionNotSet = tidcommon.ServiceError{
	Code: "FES-1022",
	Type: tidcommon.ClientErrorType,
	Error: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.identity_provider_not_set",
		DefaultValue: "Identity provider not found",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key: "error.flowexecservice.identity_provider_not_set_description",
		DefaultValue: "No identity provider has been set up for your organization. " +
			"Contact your administrator",
	},
}

// ErrorInvalidOrganizationUnit is returned when a sign-in names an organization unit the application is
// not accessible from. It does not say whether the organization unit exists.
var ErrorInvalidOrganizationUnit = tidcommon.ServiceError{
	Code: "FES-1028",
	Type: tidcommon.ClientErrorType,
	Error: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.invalid_organization_unit",
		DefaultValue: "Invalid organization unit",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.invalid_organization_unit_description",
		DefaultValue: "The application cannot be used to sign in to the requested organization unit",
	},
}

// ErrorInvitationOUMissing is returned when an invitation flow is started with a token that names no
// organization unit.
var ErrorInvitationOUMissing = tidcommon.ServiceError{
	Code: "FES-1027",
	Type: tidcommon.ClientErrorType,
	Error: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.invitation_ou_missing",
		DefaultValue: "Organization unit required",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.invitation_ou_missing_description",
		DefaultValue: "An invitation flow requires a token issued for an organization unit",
	},
}

// ErrorFlowNotSharedWithOU is returned when an invitation flow is started from an organization unit that neither
// owns the flow nor was shared it.
var ErrorFlowNotSharedWithOU = tidcommon.ServiceError{
	Code: "FES-1029",
	Type: tidcommon.ClientErrorType,
	Error: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.flow_not_shared_with_ou",
		DefaultValue: "Flow not shared",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.flow_not_shared_with_ou_description",
		DefaultValue: "The flow is not shared with the organization unit the token was issued for",
	},
}

// ErrorFlowHandleRequired is returned when the start of a flow named by its handle names none.
var ErrorFlowHandleRequired = tidcommon.ServiceError{
	Code: "FES-1023",
	Type: tidcommon.ClientErrorType,
	Error: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.flow_handle_required",
		DefaultValue: "Invalid request",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.flow_handle_required_description",
		DefaultValue: "A flow handle is required to start this flow",
	},
}

// ErrorFlowHandleNotFound is returned when a requested flow handle does not resolve.
var ErrorFlowHandleNotFound = tidcommon.ServiceError{
	Code: "FES-1025",
	Type: tidcommon.ClientErrorType,
	Error: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.flow_handle_not_found",
		DefaultValue: "Flow not found",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.flow_handle_not_found_description",
		DefaultValue: "No flow matches the specified handle and flow type",
	},
}

// ErrorFlowStartedByAnotherCaller is returned when a caller continues a flow another caller started.
var ErrorFlowStartedByAnotherCaller = tidcommon.ServiceError{
	Code: "FES-1030",
	Type: tidcommon.ClientErrorType,
	Error: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.flow_started_by_another_caller",
		DefaultValue: "Flow not permitted",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.flow_started_by_another_caller_description",
		DefaultValue: "Only the caller who started this flow can continue it",
	},
}

// ErrorCallTargetNotPermitted is returned when a flow running with the system's authority calls a flow that
// acts for its caller.
var ErrorCallTargetNotPermitted = tidcommon.ServiceError{
	Code: "FES-1031",
	Type: tidcommon.ClientErrorType,
	Error: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.call_target_not_permitted",
		DefaultValue: "Call target not permitted",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.call_target_not_permitted_description",
		DefaultValue: "A flow that runs with the system's authority cannot call a flow that acts for its caller",
	},
}

// ErrorFlowRestartRequired is returned when a flow that acts for its caller has no recorded authority, because it
// was started before the server recorded one. No caller can continue it.
var ErrorFlowRestartRequired = tidcommon.ServiceError{
	Code: "FES-1032",
	Type: tidcommon.ClientErrorType,
	Error: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.flow_restart_required",
		DefaultValue: "Flow cannot be continued",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.flow_restart_required_description",
		DefaultValue: "This flow was started by an earlier server version. Start the flow again",
	},
}

// ErrorHandoffNotResumable is returned when a run cannot start from a handoff, because the flow or the node to
// start at is gone, or the flow cannot act for the caller the handoff recorded.
var ErrorHandoffNotResumable = tidcommon.ServiceError{
	Code: "FES-1034",
	Type: tidcommon.ClientErrorType,
	Error: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.handoff_not_resumable",
		DefaultValue: "Flow cannot be resumed",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.handoff_not_resumable_description",
		DefaultValue: "The flow that handed off, its step to start at, or the caller it acts for is gone",
	},
}

// ErrorHandoffReplayPaused is returned when a replayed handoff pauses for input before its end, such as when a step
// refuses and the flow goes back to a prompt. A replay has no one to continue it.
var ErrorHandoffReplayPaused = tidcommon.ServiceError{
	Code: "FES-1035",
	Type: tidcommon.ClientErrorType,
	Error: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.handoff_replay_paused",
		DefaultValue: "Flow cannot be run again",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key:          "error.flowexecservice.handoff_replay_paused_description",
		DefaultValue: "The flow stopped for input before its end, so it cannot run again without a user",
	},
}
