// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package flowhandoff

import (
	"time"
)

// Status is the lifecycle status of a handoff record.
type Status string

const (
	// StatusPending is a record whose link was sent and can still be used.
	StatusPending Status = "PENDING"
	// StatusAccepted is a record whose next person completed the flow.
	StatusAccepted Status = "ACCEPTED"
	// StatusDeclined is a record the next person declined.
	StatusDeclined Status = "DECLINED"
	// StatusRevoked is a record an administrator withdrew.
	StatusRevoked Status = "REVOKED"
	// StatusExpired is a pending record whose validity has passed. It is derived when read, and stored only when a
	// newer record replaces it.
	StatusExpired Status = "EXPIRED"
	// statusDraft is a record whose link or handoff the flow has not recorded yet. The API never shows it.
	statusDraft Status = "DRAFT"
)

const (
	// resendCooldown is how soon after the last renewal a record may be sent again.
	resendCooldown = time.Minute
	// defaultRetention is how long a closed record is kept when the flow section sets no retention.
	defaultRetention = 30 * 24 * time.Hour
	// maxContactLength is the longest contact value a record holds.
	maxContactLength = 255
	// ChannelEmail is the channel of a link sent by email.
	ChannelEmail = "EMAIL"
	// ChannelSMS is the channel of a link sent by SMS.
	ChannelSMS = "SMS"
	// filterAttributeStatus filters an invitation list by status.
	filterAttributeStatus = "status"
	// filterAttributeContact filters an invitation list by contact value, exactly or by prefix.
	filterAttributeContact = "contact.value"
	// invitationsPath is the path of the invitation list, which its page links name.
	invitationsPath = "/users/invitations"
)

// Keys of an invitation's properties: what the flow that sent it added.
const (
	propertyFlowType       = "flowType"
	propertyInvitedByID    = "invitedById"
	propertyInvitedByType  = "invitedByType"
	propertyUserType       = "userType"
	propertyAcceptedUserID = "acceptedUserId"
)
