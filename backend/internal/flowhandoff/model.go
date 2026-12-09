// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package flowhandoff

import (
	"time"

	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// HandoffRecord is the record of a flow's handoff, kept apart from the flow execution that recorded it. A record of
// type MEMBER is an invitation.
type HandoffRecord struct {
	ID   string
	OUID string
	// FlowID is the flow that sent the record. A contact has at most one pending record into a unit per flow.
	FlowID           string
	UserType         string
	ContactAttribute string
	ContactValue     string
	Channel          string
	// FlowType is the type of the flow that sent the record.
	FlowType providers.FlowType
	// InitiatorType and InitiatorID are who started that flow: a user, an application or an agent, by its entity
	// category and ID. The type is empty when the initiator is not an entity, such as the management API key.
	InitiatorType string
	InitiatorID   string
	// Handoff is the encrypted handoff the next person's run starts from.
	Handoff  string
	Status   Status
	Revision int64
	// TokenHash verifies the link token; the token itself is not kept.
	TokenHash string
	// OriginExecutionID is the run that recorded the handoff.
	OriginExecutionID string
	// ResumedExecutionID is the run last started from the record.
	ResumedExecutionID string
	SentAt             time.Time
	ExpiresAt          time.Time
	ResendCount        int
	ClosedAt           time.Time
	AcceptedUserID     string
	CreatedAt          time.Time
	// ExpiryTime is when the row may be purged.
	ExpiryTime time.Time
}

// EffectiveStatus returns the status the record presents at now: a pending record past its validity is expired.
func (i *HandoffRecord) EffectiveStatus(now time.Time) Status {
	if i.Status == StatusPending && !now.Before(i.ExpiresAt) {
		return StatusExpired
	}
	return i.Status
}

// IssueRequest describes the link a flow sends, and to whom.
type IssueRequest struct {
	OUID             string
	UserType         string
	ContactAttribute string
	ContactValue     string
	// Channel is ChannelEmail or ChannelSMS, as the contact attribute's input type says; empty for a shown link.
	Channel       string
	InitiatorType string
	InitiatorID   string
	FlowID        string
	FlowType      providers.FlowType
}

// ListFilter narrows an invitation list.
type ListFilter struct {
	OUID   string
	Status Status
	// Contact matches the contact value, as a prefix when ContactPrefix is set.
	Contact       string
	ContactPrefix bool
	Limit         int
	Offset        int
}

// storeListFilter is the filter the store applies: the caller's units, a status, a contact and a page.
type storeListFilter struct {
	// OUIDs limits the list to these units. Nil means every unit.
	OUIDs         []string
	Status        Status
	Contact       string
	ContactPrefix bool
	Now           time.Time
	Limit         int
	Offset        int
}

// HandoffPage is a page of invitations.
type HandoffPage struct {
	TotalResults int
	Invitations  []HandoffRecord
}

// ContactResponse is the contact an invitation was sent to.
type ContactResponse struct {
	Attribute string `json:"attribute"`
	Value     string `json:"value"`
	Channel   string `json:"channel"`
}

// InvitationResponse is an invitation as the API returns it. It never carries the link token or carried data.
// The top level holds what every invitation has; what a flow adds is in Properties.
type InvitationResponse struct {
	ID          string            `json:"id"`
	OUID        string            `json:"ouId"`
	Status      Status            `json:"status"`
	Contact     ContactResponse   `json:"contact"`
	SentAt      string            `json:"sentAt"`
	ExpiresAt   string            `json:"expiresAt"`
	ResendCount int               `json:"resendCount"`
	ClosedAt    string            `json:"closedAt,omitempty"`
	Properties  map[string]string `json:"properties"`
}

// InvitationListResponse is a page of invitations as the API returns it.
type InvitationListResponse struct {
	TotalResults int                  `json:"totalResults"`
	StartIndex   int                  `json:"startIndex"`
	Count        int                  `json:"count"`
	Invitations  []InvitationResponse `json:"invitations"`
	Links        []sysutils.Link      `json:"links"`
}

// ResumeRequest starts the next person's run with the link's token.
type ResumeRequest struct {
	Token string `json:"token"`
}

// ResumeResponse names the next person's run, which is continued with the flow execution API, and the challenge
// token its first request must carry.
type ResumeResponse struct {
	ExecutionID    string `json:"executionId"`
	ChallengeToken string `json:"challengeToken,omitempty"`
}

// ResendResponse is the result of resending an invitation. InviteLink is set only when the link could not be
// sent, or the flow shares it by hand.
type ResendResponse struct {
	Invitation InvitationResponse `json:"invitation"`
	InviteLink string             `json:"inviteLink,omitempty"`
}
