// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package presentation

import (
	"errors"
	"net/http"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// Internal sentinel errors for the composite presentation-definition store.
var (
	// ErrDefinitionIsImmutable is returned when trying to modify or delete an
	// immutable (file-based) presentation definition.
	ErrDefinitionIsImmutable = errors.New("presentation definition is immutable")

	// ErrResultLimitExceededInCompositeMode is the internal sentinel error returned
	// when composite store results exceed the configured limit.
	ErrResultLimitExceededInCompositeMode = errors.New("result limit exceeded in composite mode")

	// ErrDefinitionDataCorrupted is returned when declarative store data is malformed.
	ErrDefinitionDataCorrupted = errors.New("presentation definition data is corrupted")
)

// Client-facing API errors for the presentation-definition management endpoints.
var (
	// ErrorDefinitionInvalidRequest indicates a malformed create/update request.
	ErrorDefinitionInvalidRequest = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "VP-2001",
		Error: tidcommon.I18nMessage{
			Key:          "error.vp.definition_invalid_request",
			DefaultValue: "Invalid request",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.vp.definition_invalid_request_description",
			DefaultValue: "The presentation definition request is missing required fields or is malformed",
		},
	}

	// ErrorDefinitionNotFound indicates the presentation definition does not exist.
	ErrorDefinitionNotFound = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "VP-2002",
		Error: tidcommon.I18nMessage{
			Key:          "error.vp.definition_not_found",
			DefaultValue: "Presentation definition not found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.vp.definition_not_found_description",
			DefaultValue: "No presentation definition exists for the supplied identifier",
		},
	}

	// ErrorDefinitionAlreadyExists indicates the handle is already in use.
	ErrorDefinitionAlreadyExists = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "VP-2003",
		Error: tidcommon.I18nMessage{
			Key:          "error.vp.definition_already_exists",
			DefaultValue: "Presentation definition already exists",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.vp.definition_already_exists_description",
			DefaultValue: "A presentation definition with the supplied handle already exists",
		},
	}

	// ErrorDefinitionUnsupportedFormat indicates an unsupported credential format.
	ErrorDefinitionUnsupportedFormat = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "VP-2004",
		Error: tidcommon.I18nMessage{
			Key:          "error.vp.definition_unsupported_format",
			DefaultValue: "Unsupported credential format",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.vp.definition_unsupported_format_description",
			DefaultValue: "Only the dc+sd-jwt credential format is supported",
		},
	}

	// ErrorDefinitionImmutable indicates the presentation definition is declarative
	// (file-based) and cannot be modified or deleted via the management API.
	ErrorDefinitionImmutable = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "VP-2005",
		Error: tidcommon.I18nMessage{
			Key:          "error.vp.definition_immutable",
			DefaultValue: "Presentation definition is immutable",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.vp.definition_immutable_description",
			DefaultValue: "The presentation definition is defined in declarative configuration " +
				"and cannot be modified or deleted",
		},
	}

	// ErrorDefinitionResultLimitExceeded indicates the merged composite-store result
	// set exceeds the supported maximum.
	ErrorDefinitionResultLimitExceeded = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "VP-2006",
		Error: tidcommon.I18nMessage{
			Key:          "error.vp.definition_result_limit_exceeded",
			DefaultValue: "Result limit exceeded",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.vp.definition_result_limit_exceeded_description",
			DefaultValue: "The number of presentation definitions exceeds the supported limit in " +
				"hybrid mode. Use search for larger datasets",
		},
	}

	// ErrorDefinitionInvalidOU indicates the organization unit is missing or does not exist.
	ErrorDefinitionInvalidOU = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "VP-2007",
		Error: tidcommon.I18nMessage{
			Key:          "error.vp.definition_invalid_ou",
			DefaultValue: "Invalid organization unit",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.vp.definition_invalid_ou_description",
			DefaultValue: "A valid organization unit (ouId or ouHandle) is required",
		},
	}

	// ErrorDefinitionEmptyClaimName indicates a requested claim was declared without a name.
	ErrorDefinitionEmptyClaimName = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "VP-2008",
		Error: tidcommon.I18nMessage{
			Key:          "error.vp.definition_empty_claim_name",
			DefaultValue: "Invalid claim",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.vp.definition_empty_claim_name_description",
			DefaultValue: "Claim names must not be empty",
		},
	}

	// ErrorDefinitionDuplicateClaim indicates the same claim name was requested more than once,
	// either twice within a list or as both a mandatory and an optional claim.
	ErrorDefinitionDuplicateClaim = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "VP-2009",
		Error: tidcommon.I18nMessage{
			Key:          "error.vp.definition_duplicate_claim",
			DefaultValue: "Duplicate claim",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.vp.definition_duplicate_claim_description",
			DefaultValue: "Claim name '{{param(claim)}}' is requested more than once",
		},
	}

	// ErrorDefinitionDeclarativeModeCreateNotAllowed indicates a create was attempted while
	// the store is in declarative-only mode, where definitions come from files.
	ErrorDefinitionDeclarativeModeCreateNotAllowed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "VP-2010",
		Error: tidcommon.I18nMessage{
			Key:          "error.vp.definition_declarative_mode_create_not_allowed",
			DefaultValue: "Cannot create presentation definition in declarative-only mode",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.vp.definition_declarative_mode_create_not_allowed_description",
			DefaultValue: "Presentation definition creation is not allowed when running in " +
				"declarative-only mode. Definitions must be defined in declarative configuration files",
		},
	}

	// ErrorDefinitionDuplicateTrustedIssuer indicates a trusted issuer appears more than once in the same
	// presentation definition.
	ErrorDefinitionDuplicateTrustedIssuer = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "VP-2012",
		Error: tidcommon.I18nMessage{
			Key:          "error.vp.definition_duplicate_trusted_issuer",
			DefaultValue: "Duplicate trusted issuer",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.vp.definition_duplicate_trusted_issuer_description",
			DefaultValue: "Trusted issuer '{{param(id)}}' is listed more than once on this presentation definition",
		},
	}

	// ErrorDefinitionTooManyTrustedIssuers indicates more trusted issuers were supplied than allowed.
	ErrorDefinitionTooManyTrustedIssuers = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "VP-2015",
		Error: tidcommon.I18nMessage{
			Key:          "error.vp.definition_too_many_trusted_issuers",
			DefaultValue: "Too many trusted issuers",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.vp.definition_too_many_trusted_issuers_description",
			DefaultValue: "A presentation definition supports at most {{param(max)}} trusted issuers",
		},
	}

	// ErrorDefinitionNoTrustedIssuers indicates a presentation definition has no trusted issuers, so no
	// presentation could verify against it.
	ErrorDefinitionNoTrustedIssuers = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "VP-2016",
		Error: tidcommon.I18nMessage{
			Key:          "error.vp.definition_no_trusted_issuers",
			DefaultValue: "No trusted issuers",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.vp.definition_no_trusted_issuers_description",
			DefaultValue: "Add at least one credential issuer connection to trustedIssuers",
		},
	}

	// ErrorDefinitionIDConflict indicates a create named an ID that another presentation definition already holds.
	ErrorDefinitionIDConflict = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "VP-2017",
		Error: tidcommon.I18nMessage{
			Key:          "error.vp.definition_id_conflict",
			DefaultValue: "Presentation definition ID conflict",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.vp.definition_id_conflict_description",
			DefaultValue: "A presentation definition with the specified ID already exists",
		},
	}

	// ErrorDefinitionInvalidProject is returned when a presentation definition names a project that does not exist.
	ErrorDefinitionInvalidProject = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "VP-2018",
		Error: tidcommon.I18nMessage{
			Key:          "error.vp.definition_invalid_project",
			DefaultValue: "Invalid project",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.vp.definition_invalid_project_description",
			DefaultValue: "No project exists with the given project ID",
		},
	}

	// ErrorDefinitionOUNotInProject is returned when a presentation definition names an organization unit outside
	// its project.
	ErrorDefinitionOUNotInProject = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "VP-2019",
		Error: tidcommon.I18nMessage{
			Key:          "error.vp.definition_ou_not_in_project",
			DefaultValue: "Organization unit not in project",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.vp.definition_ou_not_in_project_description",
			DefaultValue: "The organization unit must belong to the project",
		},
	}

	// ErrorDefinitionProjectRequired is returned when a presentation definition is created without a project on a
	// deployment that requires one.
	ErrorDefinitionProjectRequired = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "VP-2020",
		Error: tidcommon.I18nMessage{
			Key:          "error.vp.definition_project_required",
			DefaultValue: "Project required",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.vp.definition_project_required_description",
			DefaultValue: "A presentation definition must belong to a project. " +
				"Set projectId to the project it belongs to",
		},
	}

	// ErrorManagedDefinition is returned when attempting to change a presentation definition a control plane deployed.
	// Only a deploy from the control plane changes or removes it.
	ErrorManagedDefinition = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "VP-2021",
		Error: tidcommon.I18nMessage{
			Key:          "error.vp.definition_managed",
			DefaultValue: "Cannot modify a presentation definition deployed by the control plane",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.vp.definition_managed_description",
			DefaultValue: "The presentation definition was deployed by the control plane and can only be " +
				"changed there",
		},
	}

	// ErrorDefinitionInvalidTrustedIssuer is returned when a trusted issuer is not a credential issuer connection.
	ErrorDefinitionInvalidTrustedIssuer = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "VP-2027",
		Error: tidcommon.I18nMessage{
			Key:          "error.vp.definition_invalid_trusted_issuer",
			DefaultValue: "Invalid trusted issuer",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.vp.definition_invalid_trusted_issuer_description",
			DefaultValue: "Trusted issuer '{{param(id)}}' does not name an existing credential issuer " +
				"connection",
		},
	}

	// ErrorDefinitionTrustedIssuerNotVisible is returned when a trusted issuer is a connection the definition's
	// organization unit neither owns nor was shared.
	ErrorDefinitionTrustedIssuerNotVisible = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "VP-2024",
		Error: tidcommon.I18nMessage{
			Key:          "error.vp.definition_trusted_issuer_not_visible",
			DefaultValue: "Trusted issuer not available",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.vp.definition_trusted_issuer_not_visible_description",
			DefaultValue: "Trusted issuer '{{param(id)}}' is a connection the organization unit of the " +
				"presentation definition neither owns nor was shared",
		},
	}

	// ErrorDefinitionMixedSubjectClaims is returned when a definition that signs users in trusts issuers that
	// identify the holder by different subject claims.
	ErrorDefinitionMixedSubjectClaims = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "VP-2025",
		Error: tidcommon.I18nMessage{
			Key:          "error.vp.definition_mixed_subject_claims",
			DefaultValue: "Mixed subject claims",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.vp.definition_mixed_subject_claims_description",
			DefaultValue: "The trusted issuers use different subject claims and one of them is a mandatory claim. " +
				"Trust issuers that share one subject claim, or make none of their subject claims mandatory",
		},
	}

	// ErrorDefinitionDuplicateCredentialIssuer is returned when two trusted issuers of a definition name the same
	// credential issuer, so a credential from it could match both and no presentation would verify.
	ErrorDefinitionDuplicateCredentialIssuer = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "VP-2026",
		Error: tidcommon.I18nMessage{
			Key:          "error.vp.definition_duplicate_credential_issuer",
			DefaultValue: "Duplicate credential issuer",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.vp.definition_duplicate_credential_issuer_description",
			DefaultValue: "Trusted issuers '{{param(first)}}' and '{{param(second)}}' name the same credential " +
				"issuer. Trust one connection per credential issuer",
		},
	}

	// ErrorInvalidIncludeAll is returned when a presentation definition listing carries an includeAll value that
	// is not a boolean.
	ErrorInvalidIncludeAll = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "VP-2023",
		Error: tidcommon.I18nMessage{
			Key:          "error.vp.invalid_include_all_parameter",
			DefaultValue: "Invalid includeAll parameter",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.vp.invalid_include_all_parameter_description",
			DefaultValue: "The includeAll parameter must be true or false",
		},
	}
)

// definitionClientErrorStatus maps a client-facing definition error to its HTTP status.
func definitionClientErrorStatus(code string) int {
	switch code {
	case ErrorDefinitionNotFound.Code:
		return http.StatusNotFound
	case ErrorDefinitionAlreadyExists.Code, ErrorDefinitionImmutable.Code, ErrorManagedDefinition.Code,
		ErrorDefinitionIDConflict.Code:
		return http.StatusConflict
	case tidcommon.ErrorUnauthorized.Code:
		return http.StatusForbidden
	default:
		return http.StatusBadRequest
	}
}
