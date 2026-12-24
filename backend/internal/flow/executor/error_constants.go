// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"errors"
	"fmt"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	"github.com/thunder-id/thunderid/internal/entitytype"
)

var (
	// ErrEntityNotFound is returned when the entity is not found in the system.
	// Raise through errForEntityCategory.
	ErrEntityNotFound = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1001",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.entity_not_found",
			DefaultValue: "The {{param(entity)}} could not be found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.entity_not_found_desc",
			DefaultValue: "The {{param(entity)}} could not be found in the system",
		},
	}

	// ErrFailedToIdentifyEntity is returned when the entity cannot be identified.
	// Raise through errForEntityCategory.
	ErrFailedToIdentifyEntity = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1002",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.failed_to_identify_entity",
			DefaultValue: "Failed to identify {{param(entity)}}",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.failed_to_identify_entity_desc",
			DefaultValue: "Unable to identify the {{param(entity)}} with the provided information",
		},
	}

	// ErrAmbiguousEntityIdentity is returned when the entity identity is ambiguous.
	// Raise through errForEntityCategory.
	ErrAmbiguousEntityIdentity = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1003",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.ambiguous_entity_identity",
			DefaultValue: "Ambiguous {{param(entity)}} identity",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.ambiguous_entity_identity_desc",
			DefaultValue: "The {{param(entity)}} identity is ambiguous and cannot be determined",
		},
	}

	// ErrUserNotAuthenticated is returned when the user is not authenticated.
	ErrUserNotAuthenticated = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1004",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.user_not_authenticated",
			DefaultValue: "User is not authenticated",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.user_not_authenticated_desc",
			DefaultValue: "The user has not been authenticated in this flow",
		},
	}

	// ErrInvalidCredentials is returned when the provided credentials are invalid.
	ErrInvalidCredentials = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1005",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invalid_credentials",
			DefaultValue: "Invalid credentials provided",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invalid_credentials_desc",
			DefaultValue: "The credentials provided are invalid",
		},
	}

	// ErrEntityAuthFailed is returned when authenticating the entity fails.
	// Raise through errForEntityCategory.
	ErrEntityAuthFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1006",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.entity_auth_failed",
			DefaultValue: "Failed to authenticate the {{param(entity)}}",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.entity_auth_failed_desc",
			DefaultValue: "An error occurred while authenticating the {{param(entity)}}",
		},
	}

	// ErrEntityAlreadyExists is returned when an entity already exists in the system.
	// Raise through errForEntityCategory.
	ErrEntityAlreadyExists = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1007",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.entity_already_exists",
			DefaultValue: "The {{param(entity)}} already exists",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.entity_already_exists_desc",
			DefaultValue: "The provided attributes already belong to an existing {{param(entity)}}",
		},
	}

	// ErrInvalidOTP is returned when the provided OTP is invalid.
	ErrInvalidOTP = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1008",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invalid_otp",
			DefaultValue: "Invalid OTP provided",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invalid_otp_desc",
			DefaultValue: "The one-time password provided is invalid or has expired",
		},
	}

	// ErrMaxOTPAttemptsReached is returned when the maximum OTP attempts are reached.
	ErrMaxOTPAttemptsReached = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1009",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.max_otp_attempts_reached",
			DefaultValue: "Maximum OTP attempts reached",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.max_otp_attempts_reached_desc",
			DefaultValue: "The maximum number of OTP verification attempts has been reached",
		},
	}

	// ErrInvalidMagicLinkToken is returned when the magic link token is invalid.
	ErrInvalidMagicLinkToken = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1010",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invalid_magic_link_token",
			DefaultValue: "Invalid magic link token",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invalid_magic_link_token_desc",
			DefaultValue: "The magic link token is invalid or has expired",
		},
	}

	// ErrMagicLinkGeneration is returned when generating a magic link fails due to a client error.
	ErrMagicLinkGeneration = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1011",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.magic_link_generation_failed",
			DefaultValue: "Magic link generation failed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.magic_link_generation_failed_desc",
			DefaultValue: "Failed to generate the magic link",
		},
	}

	// ErrInvalidOAuthState is returned when the OAuth state parameter is invalid.
	ErrInvalidOAuthState = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1012",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invalid_oauth_state",
			DefaultValue: "Invalid OAuth state parameter",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invalid_oauth_state_desc",
			DefaultValue: "The OAuth state parameter is invalid or does not match the expected value",
		},
	}

	// ErrInvalidOAuthCode is returned when the identity provider rejects the authorization code exchange.
	ErrInvalidOAuthCode = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1013",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invalid_oauth_code",
			DefaultValue: "Invalid OAuth authorization code",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invalid_oauth_code_desc",
			DefaultValue: "The OAuth authorization code is invalid or could not be exchanged for tokens",
		},
	}

	// ErrInvalidFederatedUser is returned when the federated account does not match the user the flow already holds.
	ErrInvalidFederatedUser = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1014",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invalid_federated_user",
			DefaultValue: "Signed in with a different account",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invalid_federated_user_desc",
			DefaultValue: "The account you signed in with is not the one expected here.",
		},
	}

	// ErrInvalidPasskey is returned when the passkey credentials are invalid.
	ErrInvalidPasskey = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1015",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invalid_passkey",
			DefaultValue: "Invalid passkey credentials",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invalid_passkey_desc",
			DefaultValue: "The passkey credentials provided are invalid",
		},
	}

	// ErrNoRegisteredPasskeys is returned when no registered passkeys are found for the user.
	ErrNoRegisteredPasskeys = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1016",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.no_registered_passkeys",
			DefaultValue: "No registered passkeys found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.no_registered_passkeys_desc",
			DefaultValue: "No registered passkeys were found for the user",
		},
	}

	// ErrUserIDRequiredForPasskeyReg is returned when user ID is missing for passkey registration.
	ErrUserIDRequiredForPasskeyReg = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1017",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.user_id_required_for_passkey_reg",
			DefaultValue: "User ID missing for passkey registration",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.user_id_required_for_passkey_reg_desc",
			DefaultValue: "A user ID is required to register a passkey",
		},
	}

	// ErrPasskeyRegistrationFailed is returned when passkey registration fails.
	ErrPasskeyRegistrationFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1018",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.passkey_registration_failed",
			DefaultValue: "Passkey registration failed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.passkey_registration_failed_desc",
			DefaultValue: "An error occurred while registering the passkey",
		},
	}

	// ErrPasskeyAuthFailed is returned when passkey authentication fails.
	ErrPasskeyAuthFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1019",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.passkey_auth_failed",
			DefaultValue: "Passkey authentication failed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.passkey_auth_failed_desc",
			DefaultValue: "An error occurred while authenticating with the passkey",
		},
	}

	// ErrProvisioningAttrsMissing is returned when no attributes are provided for provisioning.
	// Raise through errForEntityCategory.
	ErrProvisioningAttrsMissing = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1020",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.provisioning_attrs_missing",
			DefaultValue: "No {{param(entity)}} attributes provided for provisioning",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.provisioning_attrs_missing_desc",
			DefaultValue: "Attributes are required to provision a new {{param(entity)}}",
		},
	}

	// ErrProvisioningFailed is returned when provisioning the entity fails.
	// Raise through errForEntityCategory.
	ErrProvisioningFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1021",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.provisioning_failed",
			DefaultValue: "Failed to provision the {{param(entity)}}",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.provisioning_failed_desc",
			DefaultValue: "An error occurred while provisioning the {{param(entity)}}",
		},
	}

	// ErrProvisioningAssignmentFailed is returned when group or role assignment fails during provisioning.
	ErrProvisioningAssignmentFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1022",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.provisioning_assignment_failed",
			DefaultValue: "Failed to assign groups and roles",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "flows.executor.errors.provisioning_assignment_failed_desc",
			DefaultValue: "An error occurred while assigning groups and roles to the provisioned " +
				"{{param(entity)}}",
		},
	}

	// ErrCrossOUProvisioningTargetMissing is returned when target OU is missing for cross-OU provisioning.
	// Raise through errForEntityCategory.
	ErrCrossOUProvisioningTargetMissing = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1023",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.cross_ou_provisioning_target_missing",
			DefaultValue: "Target OU is not set for cross-OU provisioning",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.cross_ou_provisioning_target_missing_desc",
			DefaultValue: "A target organization unit must be specified for cross-OU {{param(entity)}} provisioning",
		},
	}

	// ErrEntityAlreadyExistsInTargetOU is returned when the entity already exists in the target
	// organization. Raise through errForEntityCategory.
	ErrEntityAlreadyExistsInTargetOU = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1024",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.entity_already_exists_in_target_ou",
			DefaultValue: "The {{param(entity)}} already exists in the target organization",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "flows.executor.errors.entity_already_exists_in_target_ou_desc",
			DefaultValue: "An existing {{param(entity)}} with the same identity is already in the " +
				"target organization unit",
		},
	}

	// ErrCannotProvisionAutomatically is returned when the user cannot be provisioned automatically.
	ErrCannotProvisionAutomatically = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1025",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.cannot_provision_automatically",
			DefaultValue: "Cannot provision user automatically",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.cannot_provision_automatically_desc",
			DefaultValue: "The user cannot be provisioned automatically with the provided information",
		},
	}

	// ErrSelfRegistrationDisabled is returned when self-registration is not enabled.
	ErrSelfRegistrationDisabled = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1026",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.self_registration_disabled",
			DefaultValue: "Self-registration not enabled",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.self_registration_disabled_desc",
			DefaultValue: "Self-registration is not enabled for this application or user type",
		},
	}

	// ErrInsufficientPermissions is returned when the user lacks required permissions.
	ErrInsufficientPermissions = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1027",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.insufficient_permissions",
			DefaultValue: "Insufficient permissions",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.insufficient_permissions_desc",
			DefaultValue: "The user does not have sufficient permissions to perform this action",
		},
	}

	// ErrAuthorizationFailed is returned when authorization validation fails.
	ErrAuthorizationFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1028",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.authorization_failed",
			DefaultValue: "Authorization validation failed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.authorization_failed_desc",
			DefaultValue: "Authorization validation failed for the current user",
		},
	}

	// ErrInvalidOU is returned when the selected organization unit is invalid.
	ErrInvalidOU = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1029",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invalid_ou",
			DefaultValue: "Selected organization unit is invalid",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invalid_ou_desc",
			DefaultValue: "The selected organization unit is not valid for this operation",
		},
	}

	// ErrOUNotFound is returned when the organization unit is not found.
	ErrOUNotFound = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1030",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.ou_not_found",
			DefaultValue: "Organization unit not found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.ou_not_found_desc",
			DefaultValue: "The selected organization unit does not exist",
		},
	}

	// ErrOUNameConflict is returned when an organization unit with the same name already exists.
	ErrOUNameConflict = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1031",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.ou_name_conflict",
			DefaultValue: "Organization unit with the same name already exists",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.ou_name_conflict_desc",
			DefaultValue: "An organization unit with the same name already exists in this context",
		},
	}

	// ErrOUHandleConflict is returned when an organization unit with the same handle already exists.
	ErrOUHandleConflict = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1032",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.ou_handle_conflict",
			DefaultValue: "Organization unit with the same handle already exists",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.ou_handle_conflict_desc",
			DefaultValue: "An organization unit with the same handle already exists in this context",
		},
	}

	// ErrOUCreationPrereqFailed is returned when prerequisites validation fails for OU creation.
	ErrOUCreationPrereqFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1033",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.ou_creation_prereq_failed",
			DefaultValue: "Prerequisites validation failed for OU creation",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.ou_creation_prereq_failed_desc",
			DefaultValue: "The prerequisites for creating an organization unit have not been met",
		},
	}

	// ErrOUResolutionFailed is returned when the organization unit cannot be resolved.
	ErrOUResolutionFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1034",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.ou_resolution_failed",
			DefaultValue: "Failed to resolve organization unit",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.ou_resolution_failed_desc",
			DefaultValue: "Unable to resolve the organization unit for the current context",
		},
	}

	// ErrOUCreationFailed is returned when organization unit creation fails.
	ErrOUCreationFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1035",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.ou_creation_failed",
			DefaultValue: "Organization unit creation failed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.ou_creation_failed_desc",
			DefaultValue: "An error occurred while creating the organization unit",
		},
	}

	// ErrEmailRecipientMissing is returned when the email recipient is not provided.
	ErrEmailRecipientMissing = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1037",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.email_recipient_missing",
			DefaultValue: "Email recipient is required",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.email_recipient_missing_desc",
			DefaultValue: "An email recipient must be provided to send the notification",
		},
	}

	// ErrEmailProviderNotConfigured is returned when no email provider is configured.
	ErrEmailProviderNotConfigured = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1038",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.email_provider_not_configured",
			DefaultValue: "Email provider is not configured",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.email_provider_not_configured_desc",
			DefaultValue: "The email notification provider has not been configured",
		},
	}

	// ErrSMSRecipientMissing is returned when the SMS recipient is not provided.
	ErrSMSRecipientMissing = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1039",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.sms_recipient_missing",
			DefaultValue: "SMS recipient is required",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.sms_recipient_missing_desc",
			DefaultValue: "An SMS recipient must be provided to send the notification",
		},
	}

	// ErrSMSInvalidPhone is returned when the SMS recipient phone number is invalid.
	ErrSMSInvalidPhone = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1040",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.sms_invalid_phone",
			DefaultValue: "SMS recipient is not a valid phone number",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.sms_invalid_phone_desc",
			DefaultValue: "The provided SMS recipient is not a valid phone number",
		},
	}

	// ErrSMSTemplateMissing is returned when the SMS template is not provided.
	ErrSMSTemplateMissing = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1041",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.sms_template_missing",
			DefaultValue: "SMS template is required",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.sms_template_missing_desc",
			DefaultValue: "An SMS template must be provided to send the notification",
		},
	}

	// ErrSMSProviderNotConfigured is returned when the SMS provider is not configured.
	ErrSMSProviderNotConfigured = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1042",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.sms_provider_not_configured",
			DefaultValue: "SMS notification provider is not configured",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.sms_provider_not_configured_desc",
			DefaultValue: "The SMS notification provider has not been configured or is erroneous",
		},
	}

	// ErrPrerequisitesFailed is returned when prerequisites validation fails.
	ErrPrerequisitesFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1043",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.prerequisites_failed",
			DefaultValue: "Prerequisites validation failed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.prerequisites_failed_desc",
			DefaultValue: "The prerequisites for this operation have not been met",
		},
	}

	// ErrUserIDMissingInContext is returned when the user ID is not found in the flow context.
	ErrUserIDMissingInContext = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1044",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.user_id_missing_in_context",
			DefaultValue: "User ID not found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.user_id_missing_in_context_desc",
			DefaultValue: "The user ID could not be resolved from the current flow context",
		},
	}

	// ErrCredentialInputMissing is returned when no credential input is configured.
	ErrCredentialInputMissing = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1045",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.credential_input_missing",
			DefaultValue: "No credential input configured",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.credential_input_missing_desc",
			DefaultValue: "No credential input has been configured for the credential setter",
		},
	}

	// ErrCredentialInputInvalid is returned when the credential input configuration is invalid.
	ErrCredentialInputInvalid = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1046",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.credential_input_invalid",
			DefaultValue: "Invalid credential input configuration",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.credential_input_invalid_desc",
			DefaultValue: "The credential input configuration is invalid for the credential setter",
		},
	}

	// ErrCredentialValueEmpty is returned when the credential value is empty.
	ErrCredentialValueEmpty = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1047",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.credential_value_empty",
			DefaultValue: "Credential value is empty",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.credential_value_empty_desc",
			DefaultValue: "The credential value must not be empty for the credential setter",
		},
	}

	// ErrCredentialSetFailed is returned when setting credentials fails.
	ErrCredentialSetFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1048",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.credential_set_failed",
			DefaultValue: "Failed to set credentials",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.credential_set_failed_desc",
			DefaultValue: "An error occurred while setting the user credentials",
		},
	}

	// ErrAttributeCollectFailed is returned when updating user attributes fails.
	ErrAttributeCollectFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1049",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.attribute_collect_failed",
			DefaultValue: "Failed to update user attributes",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.attribute_collect_failed_desc",
			DefaultValue: "An error occurred while updating the user attributes",
		},
	}

	// ErrHTTPRequestConfigInvalid is returned when the HTTP request executor configuration is invalid.
	ErrHTTPRequestConfigInvalid = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1050",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.http_request_config_invalid",
			DefaultValue: "Configuration error",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.http_request_config_invalid_desc",
			DefaultValue: "The HTTP request executor configuration is invalid",
		},
	}

	// ErrAuthNotAvailableForApp is returned when authentication is not available for the application.
	ErrAuthNotAvailableForApp = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1051",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.auth_not_available_for_app",
			DefaultValue: "Authentication not available for this application",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.auth_not_available_for_app_desc",
			DefaultValue: "The requested authentication method is not available for this application",
		},
	}

	// ErrSelfRegNotAvailableForApp is returned when self-registration is not available for the application.
	ErrSelfRegNotAvailableForApp = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1052",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.self_reg_not_available_for_app",
			DefaultValue: "Self-registration not available for this application",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.self_reg_not_available_for_app_desc",
			DefaultValue: "Self-registration is not available for this application",
		},
	}

	// ErrNoValidUserTypes is returned when no valid user types are available for the flow.
	ErrNoValidUserTypes = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1053",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.no_valid_user_types",
			DefaultValue: "No valid {{param(entity)}} types available",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.no_valid_user_types_desc",
			DefaultValue: "There are no valid {{param(entity)}} types configured for this flow",
		},
	}

	// ErrUserTypeNotAllowed is returned when the user type is not allowed for the flow.
	ErrUserTypeNotAllowed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1054",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.user_type_not_allowed",
			DefaultValue: "The {{param(entity)}} type is not allowed for this flow",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.user_type_not_allowed_desc",
			DefaultValue: "The selected {{param(entity)}} type is not allowed for this flow",
		},
	}

	// ErrInvalidUserType is returned when the user type is invalid.
	ErrInvalidUserType = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1055",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invalid_user_type",
			DefaultValue: "Invalid {{param(entity)}} type",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invalid_user_type_desc",
			DefaultValue: "The provided {{param(entity)}} type is not valid",
		},
	}

	// ErrNoUserTypesAvailable is returned when no user types are available.
	ErrNoUserTypesAvailable = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1056",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.no_user_types_available",
			DefaultValue: "No {{param(entity)}} types available",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.no_user_types_available_desc",
			DefaultValue: "No {{param(entity)}} types are currently available",
		},
	}

	// ErrUserTypeRetrievalFailed is returned when user type retrieval fails.
	ErrUserTypeRetrievalFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1057",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.user_type_retrieval_failed",
			DefaultValue: "Failed to retrieve {{param(entity)}} types",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.user_type_retrieval_failed_desc",
			DefaultValue: "An error occurred while retrieving available {{param(entity)}} types",
		},
	}

	// ErrUserTypeNotValidForOU is returned when the user type is not valid for the selected OU.
	ErrUserTypeNotValidForOU = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1058",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.user_type_not_valid_for_ou",
			DefaultValue: "The {{param(entity)}} type is not valid",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.user_type_not_valid_for_ou_desc",
			DefaultValue: "The selected {{param(entity)}} type is not valid for the chosen organization unit",
		},
	}

	// ErrSelfRegDisabledForUserType is returned when self-registration is disabled for a specific user type.
	ErrSelfRegDisabledForUserType = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1059",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.self_reg_disabled_for_user_type",
			DefaultValue: "Self-registration is disabled for the user type",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.self_reg_disabled_for_user_type_desc",
			DefaultValue: "Self-registration is not enabled for the selected user type",
		},
	}

	// ErrAttributeNotFoundForUser is returned when a required attribute is not found for the user.
	ErrAttributeNotFoundForUser = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1060",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.attribute_not_found_for_user",
			DefaultValue: "Required attribute not found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.attribute_not_found_for_user_desc",
			DefaultValue: "A required attribute was not found for the user",
		},
	}

	// ErrAttributeNotUnique is returned when an attribute value already exists.
	// Raise through errAttributeNotUniqueFor.
	ErrAttributeNotUnique = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1061",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.attribute_not_unique",
			DefaultValue: "Another {{param(entity)}} already exists with the provided {{param(attribute)}}",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "flows.executor.errors.attribute_not_unique_desc",
			DefaultValue: "The provided {{param(attribute)}} is already associated with another" +
				" {{param(entity)}} and expects a unique value",
		},
	}

	// ErrAttributeRetrievalFailed is returned when user attribute retrieval fails.
	ErrAttributeRetrievalFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1062",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.attribute_retrieval_failed",
			DefaultValue: "Failed to retrieve user attributes",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.attribute_retrieval_failed_desc",
			DefaultValue: "An error occurred while retrieving user attributes",
		},
	}

	// ErrCredentialProcessingFailed is returned when credential processing fails.
	ErrCredentialProcessingFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1063",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.credential_processing_failed",
			DefaultValue: "Failed to process credentials",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.credential_processing_failed_desc",
			DefaultValue: "An error occurred while processing the credentials",
		},
	}

	// ErrInvalidAction is returned when an invalid action is provided to a prompt node.
	ErrInvalidAction = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1064",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invalid_action",
			DefaultValue: "Invalid action provided",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invalid_action_desc",
			DefaultValue: "The action provided is not valid for the current flow step",
		},
	}

	// ErrConsentPrereqFailed is returned when prerequisites validation fails for consent.
	ErrConsentPrereqFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1065",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.consent_prereq_failed",
			DefaultValue: "Prerequisites validation failed for consent",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.consent_prereq_failed_desc",
			DefaultValue: "The prerequisites for the consent executor have not been met",
		},
	}

	// ErrConsentDenied is returned when the user denies consent.
	ErrConsentDenied = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1066",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.consent_denied",
			DefaultValue: "User denied consent",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.consent_denied_desc",
			DefaultValue: "The user has denied the required consent",
		},
	}

	// ErrConsentDecisionsMissing is returned when consent decisions input is missing.
	ErrConsentDecisionsMissing = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1067",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.consent_decisions_missing",
			DefaultValue: "Consent decisions input is missing or empty",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.consent_decisions_missing_desc",
			DefaultValue: "The consent decisions input is missing or empty",
		},
	}

	// ErrConsentDecisionsParseFail is returned when consent decisions cannot be parsed.
	ErrConsentDecisionsParseFail = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1068",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.consent_decisions_parse",
			DefaultValue: "Failed to parse consent decisions",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.consent_decisions_parse_desc",
			DefaultValue: "The consent decisions input could not be parsed",
		},
	}

	// ErrConsentPromptTimedOut is returned when the consent prompt times out.
	ErrConsentPromptTimedOut = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1069",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.consent_prompt_timed_out",
			DefaultValue: "Consent prompt has timed out",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.consent_prompt_timed_out_desc",
			DefaultValue: "The consent prompt has timed out without a response",
		},
	}

	// ErrConsentRecordFailed is returned when recording consent fails.
	ErrConsentRecordFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1070",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.consent_record_failed",
			DefaultValue: "Failed to record consent",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.consent_record_failed_desc",
			DefaultValue: "An error occurred while recording the user consent",
		},
	}

	// ErrConsentResolutionFailed is returned when resolving consent fails.
	ErrConsentResolutionFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1071",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.consent_resolution_failed",
			DefaultValue: "Failed to resolve consent",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.consent_resolution_failed_desc",
			DefaultValue: "An error occurred while resolving the user consent requirements",
		},
	}

	// ErrHTTPRequestFailed is returned when the HTTP request executor fails.
	ErrHTTPRequestFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1072",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.http_request_failed",
			DefaultValue: "HTTP request executor failed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.http_request_failed_desc",
			DefaultValue: "The HTTP request executor failed to complete the request",
		},
	}

	// ErrInvalidInviteToken is returned when the invite token is invalid.
	ErrInvalidInviteToken = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1073",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invalid_invite_token",
			DefaultValue: "Invalid invite token",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invalid_invite_token_desc",
			DefaultValue: "The provided invite token is invalid or has expired",
		},
	}

	// ErrInviteTokenGenerationFailed is returned when generating an invite token fails.
	ErrInviteTokenGenerationFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1074",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invite_token_generation_failed",
			DefaultValue: "Failed to generate invite token",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invite_token_generation_failed_desc",
			DefaultValue: "An error occurred while generating the invite token",
		},
	}

	// ErrOUNotValidForUserType is returned when the selected OU is not valid for the chosen user type.
	ErrOUNotValidForUserType = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1075",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.ou_not_valid_for_user_type",
			DefaultValue: "The selected organization unit is not valid for the chosen user type.",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.ou_not_valid_for_user_type_desc",
			DefaultValue: "The selected organization unit is not valid for the chosen user type",
		},
	}

	// ErrOpenID4VPDefinitionNotConfigured is returned when the OpenID4VP node has no presentation_definition_id.
	ErrOpenID4VPDefinitionNotConfigured = tidcommon.ServiceError{
		Type: tidcommon.ServerErrorType,
		Code: "FET-1076",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.openid4vp_definition_not_configured",
			DefaultValue: "OpenID4VP presentation definition is not configured",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.openid4vp_definition_not_configured_desc",
			DefaultValue: "The OpenID4VP node is missing the presentation_definition_id property",
		},
	}

	// ErrOpenID4VPInitiateFailed is returned when initiating the OpenID4VP request fails.
	ErrOpenID4VPInitiateFailed = tidcommon.ServiceError{
		Type: tidcommon.ServerErrorType,
		Code: "FET-1077",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.openid4vp_initiate_failed",
			DefaultValue: "Failed to initiate the OpenID4VP request",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.openid4vp_initiate_failed_desc",
			DefaultValue: "An error occurred while initiating the OpenID4VP presentation request",
		},
	}

	// ErrOpenID4VPExpired is returned when the OpenID4VP request expires before a response is received.
	ErrOpenID4VPExpired = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1078",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.openid4vp_expired",
			DefaultValue: "The OpenID4VP request expired before a response was received",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.openid4vp_expired_desc",
			DefaultValue: "The OpenID4VP presentation request expired before the wallet submitted a response",
		},
	}

	// ErrOpenID4VPVerificationFailed is returned when the OpenID4VP presentation verification fails.
	ErrOpenID4VPVerificationFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1079",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.openid4vp_verification_failed",
			DefaultValue: "OpenID4VP presentation verification failed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.openid4vp_verification_failed_desc",
			DefaultValue: "The OpenID4VP presentation verification failed",
		},
	}

	// ErrProvisioningAttributeConflict is returned when user provisioning fails due to an attribute conflict.
	ErrProvisioningAttributeConflict = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1080",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.provisioning_attribute_conflict",
			DefaultValue: "An existing {{param(entity)}} already uses the provided attributes",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "flows.executor.errors.provisioning_attribute_conflict_desc",
			DefaultValue: "Provisioning the {{param(entity)}} failed because one or more unique " +
				"attribute values are already taken",
		},
	}

	// ErrNoLiveSSOSession is returned by the SSO-Check node when no live, compatible session is
	// available for the current flow. It is not a hard failure: it routes the node's "Unavailable"
	// (onFailure) outcome to the full-authentication path.
	ErrNoLiveSSOSession = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1081",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.no_live_sso_session",
			DefaultValue: "No live SSO session",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.no_live_sso_session_desc",
			DefaultValue: "No live, compatible SSO session exists for this flow; full authentication is required",
		},
	}

	// ErrInteractionRequired is returned when the assurance accumulated in this execution does
	// not satisfy the request's acr_values / max_age, so user interaction (step-up or
	// re-authentication) is required before an assertion can be issued. Its code maps to the
	// OAuth2 `interaction_required` error.
	// TODO(sso): wire this to an OAuth2 `interaction_required` authorize-error redirect and
	// drive step-up re-authentication.
	ErrInteractionRequired = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1082",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.interaction_required",
			DefaultValue: "Interaction required",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "flows.executor.errors.interaction_required_desc",
			DefaultValue: "The accumulated authentication assurance does not satisfy the requested " +
				"acr_values or max_age",
		},
	}

	// ErrApplicationDeletionNotAllowed is returned when the target application cannot be deleted.
	ErrApplicationDeletionNotAllowed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1086",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.application_deletion_not_allowed",
			DefaultValue: "Application deletion not allowed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.application_deletion_not_allowed_desc",
			DefaultValue: "The application cannot be deleted in the current state",
		},
	}

	// ErrOwnerNotFound is returned when the selected owner does not resolve to a known user.
	ErrOwnerNotFound = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1090",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.owner_not_found",
			DefaultValue: "Owner not found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.owner_not_found_desc",
			DefaultValue: "The selected owner does not exist",
		},
	}

	// ErrInvalidFlagValue is returned when a collected boolean carries a value that cannot be
	// read as one.
	ErrInvalidFlagValue = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1092",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invalid_flag_value",
			DefaultValue: "Invalid value for {{param(attribute)}}",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invalid_flag_value_desc",
			DefaultValue: "{{param(attribute)}} accepts only true or false",
		},
	}

	// ErrSelfRegNotSupportedForAgents is returned when a registration flow provisions an agent that is not
	// a personal agent. Any other agent is provisioned on an administrator's behalf, never by itself.
	ErrSelfRegNotSupportedForAgents = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1091",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.self_reg_not_supported_for_agents",
			DefaultValue: "Self-registration is not supported for agents",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.self_reg_not_supported_for_agents_desc",
			DefaultValue: "A registration flow can register only a personal agent",
		},
	}

	// ErrNonCandidateVerified is returned when the entity that completed a verification step is not
	// one of the candidates the linking executor sent to it.
	ErrNonCandidateVerified = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1093",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.non_candidate_verified",
			DefaultValue: "Verification completed by a different account",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.non_candidate_verified_desc",
			DefaultValue: "The account that verified is not the account being linked",
		},
	}

	// ErrVerificationNotCompleted is returned when the linking executor is reached a second time
	// with nobody authenticated.
	ErrVerificationNotCompleted = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1094",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.verification_not_completed",
			DefaultValue: "Account verification was not completed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.verification_not_completed_desc",
			DefaultValue: "The account being linked was not verified, so nothing was linked",
		},
	}

	// ErrUnverifiedLinkingCandidate is returned when provisioning is reached with a linking
	// candidate resolved and nobody authenticated.
	ErrUnverifiedLinkingCandidate = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1095",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.unverified_linking_candidate",
			DefaultValue: "Account verification is required",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.unverified_linking_candidate_desc",
			DefaultValue: "An existing account matched this identity but was not verified",
		},
	}

	// ErrLinkingWriteFailed is returned when recording the federated identity against the account
	// the linking executor settled on fails.
	ErrLinkingWriteFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1096",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.linking_write_failed",
			DefaultValue: "Failed to link the account",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.linking_write_failed_desc",
			DefaultValue: "The federated identity could not be recorded against the account",
		},
	}

	// ErrRoleAssignmentRemovalNotAllowed is returned when the role assignment cannot be removed.
	ErrRoleAssignmentRemovalNotAllowed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1098",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.role_assignment_removal_not_allowed",
			DefaultValue: "Role assignment removal not allowed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.role_assignment_removal_not_allowed_desc",
			DefaultValue: "The role or the assignee may not exist, or the caller may not change who holds the role",
		},
	}

	// ErrRoleDeletionNotAllowed is returned when the role cannot be deleted.
	ErrRoleDeletionNotAllowed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1100",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.role_deletion_not_allowed",
			DefaultValue: "Role deletion not allowed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.role_deletion_not_allowed_desc",
			DefaultValue: "The role is declarative, immutable, or no longer exists",
		},
	}

	// ErrRolePermissionRemovalNotAllowed is returned when the role's permissions cannot be changed.
	ErrRolePermissionRemovalNotAllowed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1102",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.role_permission_removal_not_allowed",
			DefaultValue: "Role permission change not allowed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "flows.executor.errors.role_permission_removal_not_allowed_desc",
			DefaultValue: "The role is declarative or no longer exists, or the caller may not grant the new " +
				"permissions",
		},
	}

	// ErrGroupDeletionNotAllowed is returned when the group cannot be deleted.
	ErrGroupDeletionNotAllowed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1104",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.group_deletion_not_allowed",
			DefaultValue: "Group deletion not allowed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.group_deletion_not_allowed_desc",
			DefaultValue: "The group is read-only or no longer exists, or the caller may not delete it",
		},
	}

	// ErrGroupMembershipRemovalNotAllowed is returned when the member cannot be removed from the group.
	ErrGroupMembershipRemovalNotAllowed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1106",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.group_membership_removal_not_allowed",
			DefaultValue: "Group membership removal not allowed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "flows.executor.errors.group_membership_removal_not_allowed_desc",
			DefaultValue: "The principal is not a direct member, the group is read-only, or the caller may not " +
				"change its members",
		},
	}

	// ErrActionDeletionNotAllowed is returned when the action cannot be deleted.
	ErrActionDeletionNotAllowed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1108",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.action_deletion_not_allowed",
			DefaultValue: "Action deletion not allowed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "flows.executor.errors.action_deletion_not_allowed_desc",
			DefaultValue: "The resource server is declarative, or the resource server, resource or action no " +
				"longer exists",
		},
	}

	// ErrInvalidRolePermissions is returned when the permission set for a role permission change is malformed.
	ErrInvalidRolePermissions = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1110",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invalid_role_permissions",
			DefaultValue: "Invalid role permissions",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invalid_role_permissions_desc",
			DefaultValue: "The permissions supplied for the role could not be read",
		},
	}

	// ErrRequiredInputEmpty is returned when a required input is supplied with an empty value.
	ErrRequiredInputEmpty = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1111",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.required_input_empty",
			DefaultValue: "Required input is empty",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.required_input_empty_desc",
			DefaultValue: "The {{param(input)}} input is required and must not be empty",
		},
	}

	// ErrIdentityGovernanceFailed is returned when a lifecycle operation is refused. It names no cause.
	ErrIdentityGovernanceFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1112",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.identity_governance_failed",
			DefaultValue: "Operation failed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.identity_governance_failed_description",
			DefaultValue: "Check that the account exists and that the operation applies to its current state",
		},
	}

	// ErrAccountLocked is returned when a lock refuses a step.
	ErrAccountLocked = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1113",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.account_locked",
			DefaultValue: "Account locked",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.account_locked_description",
			DefaultValue: "Sign-in is locked. Try again later or contact an administrator.",
		},
	}

	// ErrAccountSuspended is returned when a suspension refuses a step.
	ErrAccountSuspended = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1114",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.account_suspended",
			DefaultValue: "Account suspended",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.account_suspended_description",
			DefaultValue: "This account is suspended. Contact an administrator",
		},
	}

	// ErrExtensionCallFailed is returned when an extension's service does not give a usable answer:
	// it times out, cannot be reached, answers with a non-2xx status, a body outside the contract or
	// ERROR. It carries nothing from the service's answer.
	ErrExtensionCallFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1115",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.extension_call_failed",
			DefaultValue: "Extension call failed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.extension_call_failed_desc",
			DefaultValue: "The step could not get a valid answer from the external service",
		},
	}

	// ErrExtensionActionFailed is returned when an extension answers FAILED with a reason other than a
	// credential failure.
	ErrExtensionActionFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1116",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.extension_action_failed",
			DefaultValue: "Request rejected",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.extension_action_failed_desc",
			DefaultValue: "The external service rejected the request",
		},
	}

	// ErrExtensionInputRequired is returned when an extension answers INCOMPLETE with a message for
	// the user.
	ErrExtensionInputRequired = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1117",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.extension_input_required",
			DefaultValue: "Additional input required",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.extension_input_required_desc",
			DefaultValue: "The external service needs more information to continue",
		},
	}

	// ErrExtensionAttemptsExceeded is returned when an extension step has had maxAttempts FAILED and
	// INCOMPLETE answers in this flow execution. No call is made.
	ErrExtensionAttemptsExceeded = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1118",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.extension_attempts_exceeded",
			DefaultValue: "Too many attempts",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.extension_attempts_exceeded_desc",
			DefaultValue: "The maximum number of attempts for this step has been reached",
		},
	}

	// ErrFederatedUserSyncFailed is returned when a federated user cannot be updated with
	// the attributes received from the identity provider.
	ErrFederatedUserSyncFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1120",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.federated_user_sync_failed",
			DefaultValue: "Failed to sync user",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.federated_user_sync_failed_desc",
			DefaultValue: "The account could not be updated with the details from the identity provider",
		},
	}

	// ErrOUNotDirectChild is returned when the selected OU is not a direct child of the OU being selected from.
	ErrOUNotDirectChild = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1121",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.ou_not_direct_child",
			DefaultValue: "The selected organization unit is not a direct child of the parent organization unit.",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "flows.executor.errors.ou_not_direct_child_desc",
			DefaultValue: "Only organization units directly under the parent organization unit can be " +
				"selected. Choose one of those.",
		},
	}

	// ErrExtensionReturnNotVerified is returned when the flow resumes after an extension step sent the
	// user to its service's page, without the code the page returned.
	ErrExtensionReturnNotVerified = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1126",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.extension_return_not_verified",
			DefaultValue: "Return not verified",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.extension_return_not_verified_desc",
			DefaultValue: "Continue where the external service's page was completed",
		},
	}

	// ErrAuthorizationDetailsRefused is returned when the processor of an authorization details type
	// refuses the requested details.
	ErrAuthorizationDetailsRefused = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1127",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.authorization_details_refused",
			DefaultValue: "Authorization details refused",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.authorization_details_refused_desc",
			DefaultValue: "The requested authorization details were refused",
		},
	}

	// errAuthorizationDetailsRefusedReason is the description of a refusal the processor gave a reason for.
	errAuthorizationDetailsRefusedReason = tidcommon.I18nMessage{
		Key:          "flows.executor.errors.authorization_details_refused_reason_desc",
		DefaultValue: "The requested authorization details were refused: {{param(reason)}}",
	}

	// ErrAuthorizationDetailsUnavailable is returned when the processor of an authorization details type
	// cannot be reached or answers with a change it may not make.
	ErrAuthorizationDetailsUnavailable = tidcommon.ServiceError{
		Type: tidcommon.ServerErrorType,
		Code: "FET-1128",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.authorization_details_unavailable",
			DefaultValue: "Authorization details could not be checked",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.authorization_details_unavailable_desc",
			DefaultValue: "The requested authorization details could not be checked. Try again later",
		},
	}

	// ErrAuthorizationDetailsChangeRefused is returned when the user changes an authorization detail in a
	// way its type does not allow.
	ErrAuthorizationDetailsChangeRefused = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1129",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.authorization_details_change_refused",
			DefaultValue: "Authorization details change refused",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.authorization_details_change_refused_desc",
			DefaultValue: "The change made to the authorization details is not allowed",
		},
	}

	// ErrAuthorizationDetailsNotChecked is returned when authorization details reach consent without the
	// processor their type declares, because the flow does not run the authorization detail executor.
	ErrAuthorizationDetailsNotChecked = tidcommon.ServiceError{
		Type: tidcommon.ServerErrorType,
		Code: "FET-1130",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.authorization_details_not_checked",
			DefaultValue: "Authorization details were not checked",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.authorization_details_not_checked_desc",
			DefaultValue: "The sign-in flow does not run the checks the requested authorization details need",
		},
	}

	// ErrApplicationNotInOU is returned when the application cannot be used from the organization unit the user picked.
	ErrApplicationNotInOU = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1123",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.application_not_in_ou",
			DefaultValue: "This application isn't available in that organization",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.application_not_in_ou_desc",
			DefaultValue: "Check the organization name and try again",
		},
	}

	// ErrNoAccessToApplication is returned when the user is in no organization unit the application can be used from,
	// or a bounded sign-in reaches its assertion in an organization unit its user cannot sign in to.
	ErrNoAccessToApplication = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1122",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.no_access_to_application",
			DefaultValue: "You don't have access to this application",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.no_access_to_application_desc",
			DefaultValue: "None of your organization units can use this application",
		},
	}

	// ErrOrganizationNotResolved is returned when a bounded sign-in reaches its assertion without deciding the
	// organization unit it signs in to.
	ErrOrganizationNotResolved = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1124",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.organization_not_resolved",
			DefaultValue: "Organization unit not resolved",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.organization_not_resolved_desc",
			DefaultValue: "The sign-in did not determine an organization unit to sign in to",
		},
	}

	// ErrShareNotAuthorized is returned when a share was not authorized earlier in the same flow, or is
	// authorized by someone other than the caller who started it.
	ErrShareNotAuthorized = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1137",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.share_not_authorized",
			DefaultValue: "Sharing not authorized",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.share_not_authorized_desc",
			DefaultValue: "The share was not authorized by the caller who started this flow",
		},
	}

	// ErrShareFailed is returned when a share is refused.
	ErrShareFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1132",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.share_failed",
			DefaultValue: "Sharing failed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.share_failed_desc",
			DefaultValue: "The resource could not be shared into the organization unit",
		},
	}

	// ErrRoleNotAssignable is returned when a selected role is not one the caller may assign in the flow's
	// organization unit.
	ErrRoleNotAssignable = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1133",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.role_not_assignable",
			DefaultValue: "Role not assignable",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.role_not_assignable_desc",
			DefaultValue: "A selected role cannot be assigned in this organization unit",
		},
	}

	// ErrRoleAssignmentFailed is returned when a role an invitation flow recorded could not be assigned.
	ErrRoleAssignmentFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1134",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.role_assignment_failed",
			DefaultValue: "Role assignment failed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.role_assignment_failed_desc",
			DefaultValue: "The share was applied, but the selected roles could not be assigned",
		},
	}

	// ErrInvitationEntityTypeNotNamed is returned when an invitation flow does not name exactly one entity type.
	ErrInvitationEntityTypeNotNamed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1135",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invitation_entity_type_not_named",
			DefaultValue: "The {{param(entity)}} type is not configured",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invitation_entity_type_not_named_desc",
			DefaultValue: "An invitation flow must name exactly one {{param(entity)}} type",
		},
	}

	// ErrNotTheInviter is returned when an invitation step that acts for the admin is reached by anyone but the
	// admin who started the flow, presenting their own token.
	ErrNotTheInviter = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1136",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.not_the_inviter",
			DefaultValue: "Not the inviter",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.not_the_inviter_desc",
			DefaultValue: "Only the admin who started this invitation can complete this step",
		},
	}

	// ErrInvalidDeviceUserCode is returned when a submitted Device Grant user code cannot be used.
	ErrInvalidDeviceUserCode = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1131",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invalid_device_user_code",
			DefaultValue: "This code is invalid or no longer available. Try again.",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invalid_device_user_code_desc",
			DefaultValue: "The submitted user code is invalid or can no longer be used for this application.",
		},
	}

	// ErrVerificationChannelUnavailable is returned when a contact cannot be verified where it is asked
	// because the flow has no user to verify.
	ErrVerificationChannelUnavailable = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1132",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.verification_channel_unavailable",
			DefaultValue: "Verification not available",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.verification_channel_unavailable_description",
			DefaultValue: "This contact cannot be verified here",
		},
	}

	// ErrCredentialValueInvalid is returned when a new credential value does not meet the schema
	// requirements. Raise through errForAttribute.
	ErrCredentialValueInvalid = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1133",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.credential_value_invalid",
			DefaultValue: "The provided {{param(attribute)}} does not meet the requirements",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.credential_value_invalid_desc",
			DefaultValue: "The provided {{param(attribute)}} does not match the required format",
		},
	}

	// ErrOUHandleNotGenerated is returned when no organization unit handle can be generated from the name.
	ErrOUHandleNotGenerated = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1138",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.ou_handle_not_generated",
			DefaultValue: "Organization unit handle required",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.ou_handle_not_generated_desc",
			DefaultValue: "A handle could not be created from the organization unit name. Enter a handle",
		},
	}

	// ErrCredentialResetNotDelivered is returned when a credential is to be invalidated before its reset
	// link was delivered.
	ErrCredentialResetNotDelivered = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1139",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.credential_reset_not_delivered",
			DefaultValue: "Reset link not delivered",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.credential_reset_not_delivered_desc",
			DefaultValue: "The credential is invalidated only after its reset link is sent to the user",
		},
	}

	// ErrCredentialInvalidationFailed is returned when a credential reset fails after its link was sent.
	ErrCredentialInvalidationFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1140",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.credential_invalidation_failed",
			DefaultValue: "Credential reset failed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "flows.executor.errors.credential_invalidation_failed_desc",
			DefaultValue: "The current credential may already be removed, and the link sent to the user will not " +
				"work. Start the reset again",
		},
	}
	// ErrRoleUnshareNotAllowed is returned when the role an unshare names cannot be revoked from.
	ErrRoleUnshareNotAllowed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1141",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.role_unshare_not_allowed",
			DefaultValue: "Role unshare not allowed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.role_unshare_not_allowed_desc",
			DefaultValue: "The role no longer exists",
		},
	}
	// ErrCredentialReadOnly is returned when the user's credentials can't be set on this server, as for a
	// user declared in a resource file or deployed from a control plane.
	ErrCredentialReadOnly = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1142",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.credential_read_only",
			DefaultValue: "This account's credentials can't be changed here. Contact your administrator.",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.credential_read_only_description",
			DefaultValue: "The user is managed outside this server, so its credentials can't be set in a flow",
		},
	}

	// errCredentialReadOnly reports that the user's credentials can't be set on this server.
	errCredentialReadOnly = errors.New("credentials are read-only")

	// ErrOpenID4VPDefinitionNotForSignIn is returned when the presentation definition cannot sign users in:
	// its issuers share no single subject claim that it requires.
	ErrOpenID4VPDefinitionNotForSignIn = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1143",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.openid4vp_definition_not_for_sign_in",
			DefaultValue: "The presentation definition is not set up for sign-in",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.openid4vp_definition_not_for_sign_in_desc",
			DefaultValue: "Every issuer connection must share one subject claim, and it must be a mandatory claim",
		},
	}

	// ErrOpenID4VPDefinitionWithoutTrustedIssuers is returned when the presentation definition trusts no
	// issuer certificate, so every presentation would fail verification.
	ErrOpenID4VPDefinitionWithoutTrustedIssuers = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1144",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.openid4vp_definition_without_trusted_issuers",
			DefaultValue: "The presentation definition trusts no issuer",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "flows.executor.errors.openid4vp_definition_without_trusted_issuers_desc",
			DefaultValue: "Point the presentation definition at credential issuer connections its " +
				"organization unit can use",
		},
	}
	// errResourceServerUnshareNotAllowed is returned when a resource server unshare cannot be planned.
	errResourceServerUnshareNotAllowed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1145",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.resource_server_unshare_not_allowed",
			DefaultValue: "Resource server unshare not allowed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.resource_server_unshare_not_allowed_description",
			DefaultValue: "The tokens the organization units lose with the resource server could not be found",
		},
	}

	// ErrEmailDeliveryFailed is returned when the email provider could not deliver the email.
	ErrEmailDeliveryFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1146",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.email_delivery_failed",
			DefaultValue: "Email could not be delivered",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.email_delivery_failed_description",
			DefaultValue: "The email provider did not accept the email. Try again later",
		},
	}

	// errSMSSendFailed is returned when the SMS provider fails to deliver the message.
	errSMSSendFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1147",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.sms_send_failed",
			DefaultValue: "SMS could not be sent",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.sms_send_failed_description",
			DefaultValue: "The SMS provider could not deliver the message",
		},
	}

	// ErrInvalidTOTPCode is returned when an authenticator app code is wrong or was already used.
	ErrInvalidTOTPCode = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1148",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invalid_totp_code",
			DefaultValue: "Invalid code",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.invalid_totp_code_desc",
			DefaultValue: "The code is incorrect. Enter the current code from your authenticator app",
		},
	}
	// ErrTOTPFirstFactorRequired is returned when the authenticator app step runs before another step has
	// authenticated the user, or when the authenticated user has no local account, as after a federated sign-in
	// that allows one.
	ErrTOTPFirstFactorRequired = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1149",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.totp_first_factor_required",
			DefaultValue: "First factor required",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.totp_first_factor_required_desc",
			DefaultValue: "An authenticator app code can only be used by a local user signed in with another method",
		},
	}
	// ErrTOTPEnrollmentRestarted is returned with a new QR code when the previous enrollment expired or ran
	// out of attempts, so the user replaces the entry they added for the old one.
	ErrTOTPEnrollmentRestarted = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1150",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.totp_enrollment_restarted",
			DefaultValue: "Set up your authenticator app again",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "flows.executor.errors.totp_enrollment_restarted_desc",
			DefaultValue: "The previous setup can no longer be used. Delete the entry you added for it " +
				"from your authenticator app, then add this one",
		},
	}
	// ErrTOTPAlreadyEnrolled is returned when an enrollment cannot start because the user has an authenticator
	// app by then, as when another enrollment finished meanwhile.
	ErrTOTPAlreadyEnrolled = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1151",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.totp_already_enrolled",
			DefaultValue: "Authenticator app already set up",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.totp_already_enrolled_desc",
			DefaultValue: "An authenticator app was set up for this account meanwhile. Sign in again to use it",
		},
	}
	// ErrTOTPDeclarativeUser is returned when the user has no authenticator app and is declared in a resource
	// file, so no app can be set up for them.
	ErrTOTPDeclarativeUser = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1152",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.totp_declarative_user",
			DefaultValue: "Authenticator app not available",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.totp_declarative_user_desc",
			DefaultValue: "An authenticator app cannot be set up for this account. Contact your administrator",
		},
	}

	// ErrExtensionConfigInvalid is returned when an extension step runs without a usable connection: none is
	// configured, the one named does not exist or is of another type, or the server has no way to call it.
	ErrExtensionConfigInvalid = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "FET-1153",
		Error: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.extension_config_invalid",
			DefaultValue: "Configuration error",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "flows.executor.errors.extension_config_invalid_desc",
			DefaultValue: "The step is not configured correctly",
		},
	}
)

// errForEntityCategory returns a copy of err whose messages name the entity category they are
// raised for. Errors whose DefaultValue carries an "{{param(entity)}}" placeholder must be raised
// through this, otherwise the placeholder reaches the caller unsubstituted.
func errForEntityCategory(err tidcommon.ServiceError,
	category entitytype.TypeCategory) *tidcommon.ServiceError {
	params := map[string]string{"entity": string(category)}
	e := err
	e.Error.Params = params
	e.ErrorDescription.Params = params
	return &e
}

// errAttributeNotUniqueFor returns a ServiceError naming the attribute that is not unique and the
// entity category it is raised for.
func errAttributeNotUniqueFor(attrName string,
	category entitytype.TypeCategory) *tidcommon.ServiceError {
	params := map[string]string{"attribute": attrName, "entity": string(category)}
	e := ErrAttributeNotUnique
	e.Error.Params = params
	e.ErrorDescription.Params = params
	return &e
}

// errForAttribute returns a copy of err whose messages name the attribute they are raised for.
// Errors whose DefaultValue carries an "{{param(attribute)}}" placeholder must be raised through this.
func errForAttribute(err tidcommon.ServiceError, attrName string) *tidcommon.ServiceError {
	params := map[string]string{"attribute": attrName}
	e := err
	e.Error.Params = params
	e.ErrorDescription.Params = params
	return &e
}

// errMaxOTPAttemptsReachedFor returns a ServiceError for reaching the maximum OTP attempts.
func errMaxOTPAttemptsReachedFor(count int) *tidcommon.ServiceError {
	e := ErrMaxOTPAttemptsReached
	e.ErrorDescription.DefaultValue = fmt.Sprintf(
		"The maximum number of OTP verification attempts (%d) has been reached", count)
	return &e
}
