// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package idp

import (
	"errors"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// ErrIDPNotFound is returned when the IdP is not found in the system.
var ErrIDPNotFound = errors.New("IdP not found")

// ErrResultLimitExceededInCompositeMode is the internal sentinel error for composite mode limit exceeded.
var ErrResultLimitExceededInCompositeMode = errors.New("result limit exceeded in composite mode")

// Client errors for identity provider operations.
var (
	// ErrorIDPNotFound is the error returned when an identity provider is not found.
	ErrorIDPNotFound = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IDP-1001",
		Error: tidcommon.I18nMessage{
			Key:          "error.idpservice.idp_not_found",
			DefaultValue: "Identity provider not found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.idpservice.idp_not_found_description",
			DefaultValue: "The requested identity provider could not be found",
		},
	}
	// ErrorInvalidIDPID is the error returned when an invalid identity provider ID is provided.
	ErrorInvalidIDPID = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IDP-1002",
		Error: tidcommon.I18nMessage{
			Key:          "error.idpservice.invalid_idp_id",
			DefaultValue: "Invalid identity provider ID",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.idpservice.invalid_idp_id_description",
			DefaultValue: "The provided identity provider ID is invalid or empty",
		},
	}
	// ErrorInvalidIDPName is the error returned when an invalid identity provider name is provided.
	ErrorInvalidIDPName = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IDP-1003",
		Error: tidcommon.I18nMessage{
			Key:          "error.idpservice.invalid_idp_name",
			DefaultValue: "Invalid identity provider name",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.idpservice.invalid_idp_name_description",
			DefaultValue: "The provided identity provider name is invalid or empty",
		},
	}
	// ErrorInvalidIDPType is the error returned when an invalid identity provider type is provided.
	ErrorInvalidIDPType = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IDP-1004",
		Error: tidcommon.I18nMessage{
			Key:          "error.idpservice.invalid_idp_type",
			DefaultValue: "Invalid identity provider type",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.idpservice.invalid_idp_type_description",
			DefaultValue: "The provided identity provider type is invalid or empty",
		},
	}
	// ErrorIDPAlreadyExists is the error returned when an identity provider with the same name already exists.
	ErrorIDPAlreadyExists = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IDP-1005",
		Error: tidcommon.I18nMessage{
			Key:          "error.idpservice.idp_already_exists",
			DefaultValue: "Identity provider already exists",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.idpservice.idp_already_exists_description",
			DefaultValue: "An identity provider with the same name already exists",
		},
	}
	// ErrorInvalidIDPProperty is the error returned when an invalid identity provider property is provided.
	ErrorInvalidIDPProperty = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IDP-1006",
		Error: tidcommon.I18nMessage{
			Key:          "error.idpservice.invalid_idp_property",
			DefaultValue: "Invalid identity provider property",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.idpservice.invalid_idp_property_description",
			DefaultValue: "One or more identity provider properties are invalid or empty",
		},
	}
	// ErrorUnsupportedIDPProperty is the error returned when an unsupported identity provider property is provided.
	ErrorUnsupportedIDPProperty = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IDP-1007",
		Error: tidcommon.I18nMessage{
			Key:          "error.idpservice.unsupported_idp_property",
			DefaultValue: "Unsupported identity provider property",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.idpservice.unsupported_idp_property_description",
			DefaultValue: "One or more identity provider properties are not supported",
		},
	}
	// ErrorIDPNil is the error returned when the identity provider object is nil.
	ErrorIDPNil = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IDP-1008",
		Error: tidcommon.I18nMessage{
			Key:          "error.idpservice.idp_nil",
			DefaultValue: "Identity provider cannot be null",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.idpservice.idp_nil_description",
			DefaultValue: "The identity provider object cannot be null or empty",
		},
	}
	// ErrorInvalidRequestFormat is the error returned when the request format is invalid.
	ErrorInvalidRequestFormat = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IDP-1009",
		Error: tidcommon.I18nMessage{
			Key:          "error.idpservice.invalid_request_format",
			DefaultValue: "Invalid request format",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.idpservice.invalid_request_format_description",
			DefaultValue: "The request body is malformed or contains invalid data",
		},
	}
	// ErrorIDPDeclarativeReadOnly is the error returned when attempting to modify a declarative (immutable) IDP.
	ErrorIDPDeclarativeReadOnly = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IDP-1010",
		Error: tidcommon.I18nMessage{
			Key:          "error.idpservice.idp_declarative_read_only",
			DefaultValue: "Identity provider is immutable",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.idpservice.idp_declarative_read_only_description",
			DefaultValue: "The requested identity provider is declarative and cannot be modified or deleted",
		},
	}
	// ErrorResultLimitExceededInCompositeMode is the error returned when the total number of records exceeds
	ErrorResultLimitExceededInCompositeMode = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IDP-1011",
		Error: tidcommon.I18nMessage{
			Key:          "error.idpservice.result_limit_exceeded",
			DefaultValue: "Result limit exceeded in composite mode",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.idpservice.result_limit_exceeded_description",
			DefaultValue: "The total number of records exceeds the maximum limit in composite mode",
		},
	}
	// ErrorInvalidAttributeConfiguration is the error returned when the identity provider's
	// attribute configuration is invalid.
	ErrorInvalidAttributeConfiguration = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IDP-1012",
		Error: tidcommon.I18nMessage{
			Key:          "error.idpservice.invalid_attribute_configuration",
			DefaultValue: "Invalid attribute configuration",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.idpservice.invalid_attribute_configuration_description",
			DefaultValue: "The identity provider's attribute configuration is invalid",
		},
	}
	// ErrorIDPHasBlockingDependencies is returned when an identity provider cannot be deleted because
	// other resources depend on it in a way that forbids deletion (e.g. flows that reference it).
	ErrorIDPHasBlockingDependencies = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IDP-1013",
		Error: tidcommon.I18nMessage{
			Key:          "error.idpservice.idp_has_blocking_dependencies",
			DefaultValue: "Identity provider cannot be deleted",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.idpservice.idp_has_blocking_dependencies_description",
			DefaultValue: "The identity provider cannot be deleted because other resources depend on it. " +
				"Remove or reassign them first.",
		},
	}
	// ErrorInvalidIDPOU is the error returned when the organization unit given for an identity provider does not
	// exist.
	ErrorInvalidIDPOU = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IDP-1014",
		Error: tidcommon.I18nMessage{
			Key:          "error.idpservice.invalid_idp_ou",
			DefaultValue: "Invalid organization unit",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.idpservice.invalid_idp_ou_description",
			DefaultValue: "The organization unit given for the identity provider does not exist",
		},
	}
	// ErrorIDPOUUpdateNotAllowed is the error returned when attempting to change the organization unit of an
	// identity provider.
	ErrorIDPOUUpdateNotAllowed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IDP-1015",
		Error: tidcommon.I18nMessage{
			Key:          "error.idpservice.idp_ou_update_not_allowed",
			DefaultValue: "Organization unit update not allowed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.idpservice.idp_ou_update_not_allowed_description",
			DefaultValue: "The organization unit of an identity provider cannot be changed",
		},
	}
	// ErrorIDPOURequired is the error returned when an identity provider is created without an organization unit.
	ErrorIDPOURequired = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IDP-1016",
		Error: tidcommon.I18nMessage{
			Key:          "error.idpservice.idp_ou_required",
			DefaultValue: "Organization unit required",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.idpservice.idp_ou_required_description",
			DefaultValue: "An identity provider needs an organization unit. Give its ouId in the request",
		},
	}
	// ErrorIDPCredentialIssuerImmutable is the error returned when an update changes the credential issuer of a
	// credential issuer connection.
	ErrorIDPCredentialIssuerImmutable = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IDP-1017",
		Error: tidcommon.I18nMessage{
			Key:          "error.idpservice.idp_credential_issuer_immutable",
			DefaultValue: "Credential issuer update not allowed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.idpservice.idp_credential_issuer_immutable_description",
			DefaultValue: "The credential issuer of a connection cannot be changed. Create a new connection instead",
		},
	}
	// ErrorIDPTrustedCertificateMissing is the error returned when an update names a trusted certificate without
	// its PEM and the connection has no stored certificate of that name.
	ErrorIDPTrustedCertificateMissing = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IDP-1018",
		Error: tidcommon.I18nMessage{
			Key:          "error.idpservice.idp_trusted_certificate_missing",
			DefaultValue: "Trusted certificate missing",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.idpservice.idp_trusted_certificate_missing_description",
			DefaultValue: "Trusted certificate '{{param(name)}}' has no certificate and the connection has no " +
				"stored certificate of that name",
		},
	}
	// ErrorIDPTypeImmutable is the error returned when an update changes the type of a connection to or from a
	// credential issuer.
	ErrorIDPTypeImmutable = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IDP-1019",
		Error: tidcommon.I18nMessage{
			Key:          "error.idpservice.idp_type_immutable",
			DefaultValue: "Connection type update not allowed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.idpservice.idp_type_immutable_description",
			DefaultValue: "The type of a connection cannot be changed. Create a new connection instead",
		},
	}
	// ErrorIDPInvalidCredentialIssuer is the error returned when a credential issuer connection's credential
	// issuer is not a valid issuer identifier.
	ErrorIDPInvalidCredentialIssuer = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IDP-1020",
		Error: tidcommon.I18nMessage{
			Key:          "error.idpservice.idp_invalid_credential_issuer",
			DefaultValue: "Invalid credential issuer",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.idpservice.idp_invalid_credential_issuer_description",
			DefaultValue: "The credential issuer must be an absolute https URL with a lowercase scheme and host, " +
				"and no user info, query or fragment",
		},
	}
	// ErrorIDPInvalidSubjectClaim is the error returned when a credential issuer connection's subject claim is
	// not a claim name.
	ErrorIDPInvalidSubjectClaim = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IDP-1021",
		Error: tidcommon.I18nMessage{
			Key:          "error.idpservice.idp_invalid_subject_claim",
			DefaultValue: "Invalid subject claim",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.idpservice.idp_invalid_subject_claim_description",
			DefaultValue: "The subject claim must be a dotted claim path, such as person.id, without ':'",
		},
	}
	// ErrorIDPInvalidTrustedCertificates is the error returned when a credential issuer connection's trusted
	// certificates are not a list of named certificates within the supported count.
	ErrorIDPInvalidTrustedCertificates = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IDP-1022",
		Error: tidcommon.I18nMessage{
			Key:          "error.idpservice.idp_invalid_trusted_certificates",
			DefaultValue: "Invalid trusted certificates",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.idpservice.idp_invalid_trusted_certificates_description",
			DefaultValue: "Provide a JSON array of 1 to {{param(max)}} trusted certificates, each with a name",
		},
	}
	// ErrorIDPInvalidTrustedCertificate is the error returned when a trusted certificate is not a single
	// PEM-encoded X.509 certificate.
	ErrorIDPInvalidTrustedCertificate = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IDP-1023",
		Error: tidcommon.I18nMessage{
			Key:          "error.idpservice.idp_invalid_trusted_certificate",
			DefaultValue: "Invalid trusted certificate",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.idpservice.idp_invalid_trusted_certificate_description",
			DefaultValue: "Trusted certificate '{{param(name)}}' is not a single PEM-encoded X.509 certificate",
		},
	}
	// ErrorIDPDuplicateTrustedCertificate is the error returned when a trusted certificate repeats the name or
	// the certificate of another one.
	ErrorIDPDuplicateTrustedCertificate = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IDP-1024",
		Error: tidcommon.I18nMessage{
			Key:          "error.idpservice.idp_duplicate_trusted_certificate",
			DefaultValue: "Duplicate trusted certificate",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.idpservice.idp_duplicate_trusted_certificate_description",
			DefaultValue: "Trusted certificate '{{param(name)}}' repeats the name or the certificate of another one",
		},
	}
	// ErrorIDPTrustedCertificateExpired is the error returned when a trusted certificate has expired.
	ErrorIDPTrustedCertificateExpired = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "IDP-1025",
		Error: tidcommon.I18nMessage{
			Key:          "error.idpservice.idp_trusted_certificate_expired",
			DefaultValue: "Expired trusted certificate",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.idpservice.idp_trusted_certificate_expired_description",
			DefaultValue: "Trusted certificate '{{param(name)}}' has expired. Replace it with a current one",
		},
	}
)

// errInvalidCertificatePEM is returned when a trusted certificate is not a single PEM-encoded X.509 certificate.
var errInvalidCertificatePEM = errors.New("certificate is not a single PEM-encoded X.509 certificate")

// errNilEventBus is returned when the service is initialized without the event bus it audits on.
var errNilEventBus = errors.New("the identity provider service needs an event bus")

// errIDPNotFoundNoop is returned by deleteIdentityProvider when the identity provider does not exist.
// DeleteIdentityProvider turns it into a success, so it never reaches a caller.
var errIDPNotFoundNoop = &tidcommon.ServiceError{
	Type: tidcommon.ClientErrorType,
	Code: ErrorIDPNotFound.Code,
}

// Reasons an authentication endpoint or Identity Provider (Custom) connection property is refused.
var (
	// errExtensionEndpointURLInvalid is the reason an authentication endpoint connection's URL is refused.
	errExtensionEndpointURLInvalid = tidcommon.I18nMessage{
		Key: "error.idpservice.extension_endpoint_url_invalid_description",
		DefaultValue: "the endpoint URL must be an absolute http or https URL " +
			"with a valid host and without a user name or password",
	}
	// errExtensionInitiateURLInvalid is the reason an Identity Provider (Custom) connection's initiate URL is refused.
	errExtensionInitiateURLInvalid = tidcommon.I18nMessage{
		Key: "error.idpservice.extension_initiate_url_invalid_description",
		DefaultValue: "the initiate URL must be an absolute http or https URL " +
			"with a valid host and without a user name or password",
	}
	// errExtensionAuthenticateURLInvalid is the reason an Identity Provider (Custom) connection's authenticate
	// URL is refused.
	errExtensionAuthenticateURLInvalid = tidcommon.I18nMessage{
		Key: "error.idpservice.extension_authenticate_url_invalid_description",
		DefaultValue: "the authenticate URL must be an absolute http or https URL " +
			"with a valid host and without a user name or password",
	}
	// errExtensionURLOtherOrigin is the reason an authenticate URL on another origin than the initiate URL is refused.
	errExtensionURLOtherOrigin = tidcommon.I18nMessage{
		Key:          "error.idpservice.extension_url_other_origin_description",
		DefaultValue: "the authenticate URL must share the origin of the initiate URL",
	}
	// errExtensionAuthenticationUnreadable is the reason an authentication that cannot be read is refused.
	errExtensionAuthenticationUnreadable = tidcommon.I18nMessage{
		Key:          "error.idpservice.extension_authentication_unreadable_description",
		DefaultValue: "the authentication cannot be read",
	}
	// errExtensionAuthenticationUnsupported is the reason an authentication method the connection cannot present
	// is refused.
	errExtensionAuthenticationUnsupported = tidcommon.I18nMessage{
		Key:          "error.idpservice.extension_authentication_unsupported_description",
		DefaultValue: "the authentication method is not supported",
	}
	// errExtensionBasicUsernameColon is the reason a basic authentication user name with a colon is refused.
	errExtensionBasicUsernameColon = tidcommon.I18nMessage{
		Key:          "error.idpservice.extension_basic_username_colon_description",
		DefaultValue: "the user name must not contain a colon",
	}
	// errExtensionCredentialInClear is the reason a credential over plain http is refused.
	errExtensionCredentialInClear = tidcommon.I18nMessage{
		Key:          "error.idpservice.extension_credential_in_clear_description",
		DefaultValue: "the endpoint must use https when it carries a credential",
	}
	// errExtensionAuthenticationInvalid is the reason an authentication that its method does not accept is refused.
	errExtensionAuthenticationInvalid = tidcommon.I18nMessage{
		Key:          "error.idpservice.extension_authentication_invalid_description",
		DefaultValue: "the authentication is not valid for its method",
	}
	// errExtensionTimeoutInvalid is the reason a timeout out of bounds is refused.
	errExtensionTimeoutInvalid = tidcommon.I18nMessage{
		Key:          "error.idpservice.extension_timeout_invalid_description",
		DefaultValue: "the timeout must be between 1 and 20000 milliseconds",
	}
	// ErrExtensionCredentialTargetChanged is the reason an update that moves an extension
	// connection's credential target without supplying the secret again is refused.
	ErrExtensionCredentialTargetChanged = tidcommon.I18nMessage{
		Key:          "error.idpservice.extension_credential_target_changed_description",
		DefaultValue: "the authentication secret must be supplied again because the credential target changed",
	}
)
