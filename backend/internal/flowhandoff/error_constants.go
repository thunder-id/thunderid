// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package flowhandoff

import (
	"errors"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// errHandoffNotFound is returned by the store when no invitation has the ID.
var errHandoffNotFound = errors.New("invitation not found")

// Client errors for invitation operations.
var (
	// ErrorInvitationNotFound is the error returned when no invitation has the given ID.
	ErrorInvitationNotFound = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "INV-1001",
		Error: tidcommon.I18nMessage{
			Key:          "error.invitationservice.invitation_not_found",
			DefaultValue: "Invitation not found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.invitationservice.invitation_not_found_description",
			DefaultValue: "No invitation with the given ID exists in the organization units you can manage",
		},
	}
	// ErrorInvitationAlreadyPending is the error returned when the contact already has a pending invitation into
	// the organization unit from the same flow.
	ErrorInvitationAlreadyPending = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "INV-1002",
		Error: tidcommon.I18nMessage{
			Key:          "error.invitationservice.invitation_already_pending",
			DefaultValue: "Invitation already pending",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.invitationservice.invitation_already_pending_description",
			DefaultValue: "This contact already has a pending invitation into the organization unit from this flow. " +
				"Resend that invitation instead",
		},
	}
	// ErrorInvitationClosed is the error returned when an action needs an invitation that is not closed.
	ErrorInvitationClosed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "INV-1003",
		Error: tidcommon.I18nMessage{
			Key:          "error.invitationservice.invitation_closed",
			DefaultValue: "Invitation closed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.invitationservice.invitation_closed_description",
			DefaultValue: "The invitation was accepted, declined, revoked or replaced by a newer invitation, " +
				"so it can no longer be changed",
		},
	}
	// ErrorInvalidLimit is the error returned when the limit query parameter is not valid.
	ErrorInvalidLimit = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "INV-1004",
		Error: tidcommon.I18nMessage{
			Key:          "error.invitationservice.invalid_limit",
			DefaultValue: "Invalid limit",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.invitationservice.invalid_limit_description",
			DefaultValue: "The limit must be a number between 1 and {{param(max)}}",
		},
	}
	// ErrorInvalidOffset is the error returned when the offset query parameter is not valid.
	ErrorInvalidOffset = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "INV-1005",
		Error: tidcommon.I18nMessage{
			Key:          "error.invitationservice.invalid_offset",
			DefaultValue: "Invalid offset",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.invitationservice.invalid_offset_description",
			DefaultValue: "The offset must be a number of zero or more",
		},
	}
	// ErrorInvalidFilter is the error returned when the filter query parameter is not one the list supports.
	ErrorInvalidFilter = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "INV-1006",
		Error: tidcommon.I18nMessage{
			Key:          "error.invitationservice.invalid_filter",
			DefaultValue: "Invalid filter",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.invitationservice.invalid_filter_description",
			DefaultValue: "The filter joins ouId eq, status eq and contact.value eq or sw terms with and, " +
				"each at most once, with quoted values. " +
				"The status must be one of PENDING, ACCEPTED, DECLINED, REVOKED or EXPIRED",
		},
	}
	// ErrorInvitationNotUsable is the error returned when an invitation link can no longer be used.
	ErrorInvitationNotUsable = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "INV-1007",
		Error: tidcommon.I18nMessage{
			Key:          "error.invitationservice.invitation_not_usable",
			DefaultValue: "Invitation no longer valid",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.invitationservice.invitation_not_usable_description",
			DefaultValue: "The invitation has expired, was withdrawn, was already used, or was replaced by a newer " +
				"one. Ask for a new invitation",
		},
	}
	// ErrorInvitationSentRecently is the error returned when an invitation is resent too soon after its last send.
	ErrorInvitationSentRecently = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "INV-1008",
		Error: tidcommon.I18nMessage{
			Key:          "error.invitationservice.invitation_sent_recently",
			DefaultValue: "Invitation sent recently",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.invitationservice.invitation_sent_recently_description",
			DefaultValue: "The invitation was sent less than {{param(seconds)}} seconds ago. Try again later",
		},
	}
	// ErrorInvitationNotResendable is the error returned when the flow that sent an invitation cannot send it again.
	ErrorInvitationNotResendable = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "INV-1009",
		Error: tidcommon.I18nMessage{
			Key:          "error.invitationservice.invitation_not_resendable",
			DefaultValue: "Invitation cannot be resent",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.invitationservice.invitation_not_resendable_description",
			DefaultValue: "The invitation cannot be sent again from the flow that sent it. " +
				"Send a new invitation instead",
		},
	}
	// ErrorInvalidContact is the error returned when the contact an invitation is sent to is too long.
	ErrorInvalidContact = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "INV-1010",
		Error: tidcommon.I18nMessage{
			Key:          "error.invitationservice.invalid_contact",
			DefaultValue: "Invalid invitation contact",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.invitationservice.invalid_contact_description",
			DefaultValue: "The contact the invitation is sent to must be at most {{param(max)}} characters",
		},
	}
)
