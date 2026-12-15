// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"errors"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

var (
	// ErrorInvalidGatewayID is returned when no usable gateway id is supplied.
	ErrorInvalidGatewayID = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1001",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.invalid_gateway_id",
			DefaultValue: "Invalid gateway ID",
		},
	}
	// ErrorGatewayNotFound is returned when no gateway of this deployment has that id.
	ErrorGatewayNotFound = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1002",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.gateway_not_found",
			DefaultValue: "Gateway not found",
		},
	}
	// ErrorGatewayNameRequired is returned when a registration carries no name.
	ErrorGatewayNameRequired = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1003",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.name_required",
			DefaultValue: "A gateway name is required",
		},
	}
	// ErrorGatewayNameTaken is returned when the deployment already has a gateway of that name.
	ErrorGatewayNameTaken = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1004",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.name_taken",
			DefaultValue: "Another gateway is already registered under that name",
		},
	}

	// ErrorInvalidBaseURL is returned when a base URL is not an absolute https URL without
	// credentials in it.
	ErrorInvalidBaseURL = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1009",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.invalid_base_url",
			DefaultValue: "Invalid base URL",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.gatewayservice.invalid_base_url_description",
			DefaultValue: "A base URL must be an absolute https URL with no credentials in it, " +
				"such as https://dp.example.com:8090",
		},
	}
	// ErrorPrivateBaseURL is returned when a base URL names a loopback, link-local or private address
	// and the deployment does not allow those.
	ErrorPrivateBaseURL = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1027",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.private_base_url",
			DefaultValue: "A base URL may not name a private address",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.gatewayservice.private_base_url_description",
			DefaultValue: "This deployment reaches gateways on public addresses only; " +
				"set gateway.allow_private_addresses to register one on a loopback, link-local or private address",
		},
	}
	// ErrorInvalidGatewayName is returned when a name is longer than a name may be, or holds a
	// character a name may not.
	ErrorInvalidGatewayName = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1028",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.invalid_name",
			DefaultValue: "Invalid gateway name",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.gatewayservice.invalid_name_description",
			DefaultValue: "A gateway name is at most 64 characters of letters, digits, spaces, " +
				"hyphens, underscores and dots",
		},
	}

	// ErrorGatewayAlreadyRegistered is returned when a gateway already answers at that address.
	ErrorGatewayAlreadyRegistered = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1008",
		Error: tidcommon.I18nMessage{
			Key:          "error.gateway.already_registered",
			DefaultValue: "Gateway already registered",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.gateway.already_registered_description",
			DefaultValue: "Another gateway is already registered at that address",
		},
	}
	// ErrorGatewayConnectionRequired is returned when a registration is missing what it takes to
	// reach the gateway.
	ErrorGatewayConnectionRequired = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1005",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.connection_required",
			DefaultValue: "A base URL is required to reach the gateway",
		},
	}
	// ErrorGatewayLimitReached is returned when the deployment already holds as many gateways as it
	// is configured to administer.
	ErrorGatewayLimitReached = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1006",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.limit_reached",
			DefaultValue: "This deployment already administers as many gateways as it is configured to allow",
		},
	}
	// ErrorNothingToUpdate is returned when an update names no field to change.
	ErrorNothingToUpdate = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1011",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.nothing_to_update",
			DefaultValue: "The request changes nothing: name, baseUrl, caCertificate or key is required",
		},
	}
	// ErrorInvalidRegistrationBody is returned when the request body is not readable.
	ErrorInvalidRegistrationBody = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1007",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.invalid_request_body",
			DefaultValue: "The request body is not valid JSON",
		},
	}
	// ErrorGatewayKeyRequired is returned when an edit names a key with nothing in it. Omitting the
	// field keeps the stored key; sending an empty one asks for a credential that cannot be
	// presented, which is a mistake rather than a way to clear it.
	ErrorGatewayKeyRequired = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1010",
		Error: tidcommon.I18nMessage{
			Key:          "error.gateway.key_required",
			DefaultValue: "A key cannot be empty",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.gateway.key_required.description",
			DefaultValue: "Omit the key to keep the one this gateway already holds, or send the " +
				"value the gateway expects.",
		},
	}

	// ErrorGatewayIsDeclarative is returned when an edit or a removal is aimed at a gateway that a
	// file declared. The file is read again on every start, so a change made here would be undone
	// by the next one: refusing is the honest answer rather than appearing to succeed.
	ErrorGatewayIsDeclarative = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1012",
		Error: tidcommon.I18nMessage{
			Key:          "error.gateway.is_declarative",
			DefaultValue: "This gateway is declared in a file",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.gateway.is_declarative.description",
			DefaultValue: "A gateway declared in a file is managed by that file. Change the file " +
				"and restart, or register a separate gateway through the API.",
		},
	}

	// errNilEventBus is returned when the service is initialized without the event bus it audits on.
	errNilEventBus = errors.New("the gateway service needs an event bus")

	// errMaxRuntimesReadOnly refuses a section value that sets maxRuntimes, which only
	// gateway.max_gateways sets.
	errMaxRuntimesReadOnly = errors.New("maxRuntimes is read only: set gateway.max_gateways instead")
)
