// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"context"
	"strings"

	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// terminationSessionType carries only the distinction needed by listeners to exempt OFFLINE sessions.
// Keeping interactive types empty preserves the established termination-event contract.
func terminationSessionType(sessionType Type) Type {
	if sessionType == TypeOffline {
		return TypeOffline
	}
	return ""
}

// sessionFilters returns the filters among userId, agentId and appId that are given, with surrounding spaces
// trimmed.
func sessionFilters(userID, agentID, appID string) []sessionFilter {
	var given []sessionFilter
	for _, filter := range []sessionFilter{
		{param: "userId", id: userID, category: providers.EntityCategoryUser},
		{param: "agentId", id: agentID, category: providers.EntityCategoryAgent},
		{param: "appId", id: appID},
	} {
		if filter.id = strings.TrimSpace(filter.id); filter.id != "" {
			given = append(given, filter)
		}
	}
	return given
}

// toSessionResponse maps a session and its participants to the API view, filling in the resolved subject type,
// names, logos and participant categories. A value missing from subjects or participantDisplays is left out.
func toSessionResponse(sess sessionDetail, subjects map[string]subjectDisplay,
	participantDisplays map[string]participantDisplay) sessionResponse {
	participants := make([]participantResponse, 0, len(sess.Participants))
	for _, p := range sess.Participants {
		participants = append(participants, participantResponse{
			AppID:         p.AppID,
			OUID:          p.OUID,
			Type:          participantDisplays[p.AppID].category,
			AppName:       participantDisplays[p.AppID].name,
			AppLogoURL:    participantDisplays[p.AppID].logoURL,
			FirstJoinedAt: sysutils.FormatRFC3339(p.FirstJoinedAt),
			LastActiveAt:  sysutils.FormatRFC3339(p.LastActiveAt),
		})
	}
	return sessionResponse{
		ID:                 sess.SessionID,
		Type:               sess.Type,
		SubjectType:        subjects[sess.SubjectID].category,
		SubjectID:          sess.SubjectID,
		SubjectDisplayName: subjects[sess.SubjectID].name,
		UserAgent:          sess.Properties.UserAgent,
		CreationIP:         sess.Properties.CreationIP,
		LastActiveIP:       sess.Properties.LastActiveIP,
		AuthenticatedAt:    sysutils.FormatRFC3339(sess.AuthenticatedAt),
		CreatedAt:          sysutils.FormatRFC3339(sess.CreatedAt),
		LastActiveAt:       sysutils.FormatRFC3339(sess.LastActiveAt),
		IdleExpiresAt:      sysutils.FormatRFC3339(sess.IdleExpiresAt),
		AbsoluteExpiresAt:  sysutils.FormatRFC3339(sess.AbsoluteExpiresAt),
		Participants:       participants,
	}
}

// toRevokedSessionResponse maps a session a revocation ended to the API view, as toSessionResponse does, and
// reports for each participant what ending it did to its grants and how it was asked to sign the subject out. An
// application no listener asked takes no sign-out request.
func toRevokedSessionResponse(ended endedSession, subjects map[string]subjectDisplay,
	participantDisplays map[string]participantDisplay) sessionResponse {
	resp := toSessionResponse(ended.sessionDetail, subjects, participantDisplays)
	for i, p := range ended.Participants {
		resp.Participants[i].Credentials = credentialsOf(p, ended.familiesRevoked)
		n, asked := ended.notifications[p.AppID]
		if !asked {
			n = notification{status: NotificationStatusNotSupported}
		}
		resp.Participants[i].Notification = n.status
		resp.Participants[i].Channel = n.channel
	}
	return resp
}

// credentialsOf reports what ending a session, or removing the participant from one, did to the participant's
// grants: revoked when revoking its token family stops its tokens, and none held otherwise.
func credentialsOf(p Participant, familiesRevoked bool) credentialsStatus {
	if familiesRevoked && p.TokenFamilyID != "" {
		return credentialsRevoked
	}
	return credentialsNoneHeld
}

// sessionPayload builds the audit payload of a completed change to the session, which it names by its id, never by
// its handle. It records no client, since the request that signs a user in or out comes from the session's own
// device, whose data no audit event carries. The access log keeps the request's peer under the same trace id.
func sessionPayload(ctx context.Context, sessionID string, action audit.Action,
	details map[string]string) audit.Payload {
	return audit.NewPayload(ctx, audit.Ref{Type: audit.TargetTypeSession, ID: sessionID}, action,
		audit.OutcomeSucceeded).WithoutClient().WithDetails(details)
}

// addParticipantDetails names the participant in an audit event's details: the application, and the organization
// unit it signed in under when it signed in under one.
func addParticipantDetails(details map[string]string, p Participant) {
	if p.AppID == "" {
		return
	}
	details[audit.DetailParticipant] = p.AppID
	if p.OUID != "" {
		details[audit.DetailParticipantOU] = p.OUID
	}
}
