// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"context"
	"time"

	"github.com/thunder-id/thunderid/internal/system/eventlistener"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// State represents the lifecycle state of a session.
type State string

const (
	// StateActive indicates the session is live and may back an SSO decision.
	StateActive State = "ACTIVE"
	// StateRevoked indicates the session was explicitly revoked and must not be resumed.
	StateRevoked State = "REVOKED"
	// StateEnded indicates the session ended (e.g. logout) and must not be resumed.
	StateEnded State = "ENDED"
)

// Type is the kind of session.
type Type string

const (
	// TypeSSO is a session a Session node established, which later logins can reuse.
	TypeSSO Type = "SSO"
	// TypeDirect is the session of one login through a flow without a Session node.
	TypeDirect Type = "DIRECT"
	// TypeOffline is a non-reusable session that keeps refresh-token grants alive beyond an interactive session.
	TypeOffline Type = "OFFLINE"
)

// TerminationReason names the path that ended a session, or that removed a participant from one.
type TerminationReason string

const (
	// TerminationReasonSignOut is a sign-out of one session.
	TerminationReasonSignOut TerminationReason = "sign_out"
	// TerminationReasonSubjectRevocation is an administrative termination of all the subject's sessions.
	TerminationReasonSubjectRevocation TerminationReason = "subject_revocation"
	// TerminationReasonSessionRevocation is a revocation of sessions through the session management API.
	TerminationReasonSessionRevocation TerminationReason = "session_revocation"
	// TerminationReasonConsentRevoked is withdrawal of the user consent that established an offline grant.
	TerminationReasonConsentRevoked TerminationReason = "consent_revoked"
	// TerminationReasonGrantRevoked is a participant's grant revoked by its token family, which removes the
	// participant and ends a direct session it leaves with none.
	TerminationReasonGrantRevoked TerminationReason = "grant_revoked"
	// TerminationReasonApplicationRemoved is an application detached from every session it signed in to, which ends
	// a session it leaves with no participant.
	TerminationReasonApplicationRemoved TerminationReason = "application_removed"
	// TerminationReasonApplicationSuspended is a suspended application or agent detached from every session it
	// signed in to, as on its removal.
	TerminationReasonApplicationSuspended TerminationReason = "application_suspended"
)

// NotificationStatus is how a participating application was asked to sign the subject out when its session ended.
type NotificationStatus string

const (
	// NotificationStatusRequested is a sign-out request queued for delivery to the application.
	NotificationStatusRequested NotificationStatus = "requested"
	// NotificationStatusNotSupported is an application that takes no sign-out request.
	NotificationStatusNotSupported NotificationStatus = "not_supported"
	// NotificationStatusFailed is a sign-out request that could not be queued for the application.
	NotificationStatusFailed NotificationStatus = "failed"
)

// NotificationChannel names how an application is asked to sign the subject out.
type NotificationChannel string

// NotificationChannelBackchannelLogout is OpenID Connect Back-Channel Logout.
const NotificationChannelBackchannelLogout NotificationChannel = "backchannel_logout"

// credentialsStatus is what ending a session did to a participant's grants.
type credentialsStatus string

const (
	// credentialsRevoked is a participant whose token family was revoked.
	credentialsRevoked credentialsStatus = "revoked"
	// credentialsNoneHeld is a participant that held no token family to revoke.
	credentialsNoneHeld credentialsStatus = "none_held"
)

// TerminatedSession describes a session that ended for the participants it names: the rows a termination deleted, or
// those of a suspended application detached from a session that continues. It is the only remaining record of them.
type TerminatedSession struct {
	SessionID    string
	SubjectID    string
	Type         Type
	Participants []Participant
	Reason       TerminationReason
	// Bulk marks a session ended with others in one call, such as all of a subject's sessions. A listener that
	// queues work for it holds what its queue has no room for rather than dropping it, so a call that ends more
	// sessions than a queue holds loses none.
	Bulk bool
	// Notifications, when not nil, takes how each participating application was asked to sign the subject
	// out. A listener records to it before it returns, never afterwards.
	Notifications NotificationRecorderInterface
}

// TerminationListener is told about every terminated session, and each session a suspended application leaves,
// after the transaction that ended it or took the application out commits. The contract is the eventlistener package's.
type TerminationListener = eventlistener.Listener[TerminatedSession]

// TerminationHook registers termination listeners. Initialize hands it to the composition root.
type TerminationHook = eventlistener.Hook[TerminatedSession]

// Session is the lean, hot-path SSO session entity. It carries only operational fields plus
// authenticated_at (used by the max_age policy check), so the resolve, SSO-check, and
// activity-touch paths never load the durable session context.
//
// The write-once auth-event facts (completed steps + sanitized claim snapshot) live in the
// sibling SessionContext (SESSION_AUTH_CONTEXT, 1:1 by session id), loaded only on the SSO path.
type Session struct {
	// SessionID is the primary key and the session's public identifier: every application in the
	// session receives the same value. Unlike HandleID it is not a credential. It is a UUIDv7, so it
	// carries the session's creation time, and changing what is published would need a migration.
	SessionID string
	// Type is the kind of session. A direct session has no flow execution or handle.
	Type Type
	// SubjectID is the authenticated subject (user) the session belongs to.
	SubjectID string
	// FlowID is the flow this session is grouped under (the SSO group key).
	FlowID string
	// FlowVersion is the flow definition version the session was established at.
	FlowVersion int
	// FlowExecutionID is the id of the flow execution that established this session. It is unique per
	// session (enforced by a DB constraint), so concurrent joins within one execution converge on a
	// single session instead of minting duplicates. It is set once at establishment and never changes
	// on reuse by later executions.
	FlowExecutionID string
	// OriginSessionID identifies the interactive session whose authentication established this offline session.
	// It is provenance only and never makes the origin session reusable or extends its lifetime.
	OriginSessionID string

	// HandleID is the opaque handle that references this session (the cookie value). It has no
	// expiry of its own; session lifetime is governed by the idle and absolute deadlines.
	HandleID string

	// AuthenticatedAt is when the subject most recently authenticated for this session.
	AuthenticatedAt time.Time
	// CreatedAt is when the session row was created.
	CreatedAt time.Time
	// LastActiveAt is refreshed each time the session backs a flow execution.
	LastActiveAt time.Time

	// IdleExpiresAt slides forward on each activity touch; AbsoluteExpiresAt is fixed at creation.
	// Both are enforced by the resolver, which rejects a session past either deadline.
	IdleExpiresAt     time.Time
	AbsoluteExpiresAt time.Time

	// Properties is the client metadata recorded on the session, stored as JSON in the PROPERTIES column.
	Properties SessionProperties

	// State is the lifecycle state of the session.
	State State
	// Version is the optimistic-lock token, incremented on every successful update.
	Version int
}

// live reports whether the session is active and neither of its deadlines has been reached at now.
func (s *Session) live(now time.Time) bool {
	return s.State == StateActive && !expired(s.IdleExpiresAt, now) && !expired(s.AbsoluteExpiresAt, now)
}

// idleSlide is one refresh of a session's idle deadline: where it moves the deadline, and the bounds a
// session must be within to be moved.
type idleSlide struct {
	// now is the session's new last-active time.
	now time.Time
	// idleExpiresAt is the session's new idle deadline.
	idleExpiresAt time.Time
	// refreshedBefore throttles writes: a session refreshed after it is not moved.
	refreshedBefore time.Time
	// activeAfter and createdAfter keep the idle and absolute timeouts in effect now: a session last
	// active, or created, before them has ended.
	activeAfter  time.Time
	createdAfter time.Time
}

// Participant records an application that has used (joined) an SSO session. A session is shared
// across the applications that authenticate through its flow; each such application is tracked so
// the session's audience is known — the basis for logout and subject-scoped revocation. An application
// signed in under several organization units is one participant per unit, each with its own token family.
type Participant struct {
	// SessionID is the owning session's internal id.
	SessionID string
	// AppID is the participating application's id.
	AppID string
	// OUID is the organization unit the application signed in under, or empty when the sign-in had none.
	OUID string
	// TokenFamilyID is the token family id (tfid) the application's grants in the session share under this
	// organization unit, until it is revoked. Empty for participants recorded before tfid was introduced.
	TokenFamilyID string
	// FirstJoinedAt is when the application first joined the session (write-once).
	FirstJoinedAt time.Time
	// LastActiveAt is refreshed each time the application reuses the session.
	LastActiveAt time.Time
}

// SSOInputs are the transient, request-scoped inputs the SSO-Check, Session and auth assert nodes need to
// resolve or record a session: the inbound handle for the current flow and the flow's identity/version
// (the SSO group key). They are carried on the Go context.Context rather than a NodeContext field, so
// they never persist with the flow context and never enter the reusable engine's public contract.
type SSOInputs struct {
	// Handle is the inbound session handle carried for the current flow (empty if none).
	Handle string
	// FlowID is the current flow's id (the SSO group key).
	FlowID string
	// FlowVersion is the current active version of the flow definition.
	FlowVersion int
}

type ssoInputsContextKey struct{}

// WithSSOInputs returns a context carrying the SSO inputs for the current flow execution.
func WithSSOInputs(ctx context.Context, in SSOInputs) context.Context {
	return context.WithValue(ctx, ssoInputsContextKey{}, in)
}

// SSOInputsFrom returns the SSO inputs carried on the context, or the zero value if none were set.
func SSOInputsFrom(ctx context.Context) SSOInputs {
	if in, ok := ctx.Value(ssoInputsContextKey{}).(SSOInputs); ok {
		return in
	}
	return SSOInputs{}
}

// SessionProperties is the client metadata recorded on a session so it can be recognized later. It is
// stored as one JSON document, so a new field needs no schema change.
type SessionProperties struct {
	// ConsentID links an OFFLINE session to the user decision that authorized its grant.
	ConsentID string `json:"consentId,omitempty"`
	// UserAgent is the User-Agent of the client that established the session, recorded once at creation.
	UserAgent string `json:"userAgent,omitempty"`
	// CreationIP is the client IP address the session was established from, recorded once at creation.
	CreationIP string `json:"creationIp,omitempty"`
	// LastActiveIP is the client IP address the session was last used from: recorded at creation, and
	// refreshed when a login flow reuses the session or the subject authenticates again inside it.
	LastActiveIP string `json:"lastActiveIp,omitempty"`
}

// ClientInfo is the request-scoped client metadata recorded on a session so it can be recognized
// later (the device and the network location it was used from).
type ClientInfo struct {
	// IP is the client IP address.
	IP string
	// UserAgent is the client's User-Agent header.
	UserAgent string
}

// sessionDetail is a live session together with the applications that have joined it.
type sessionDetail struct {
	Session
	Participants []Participant
}

// sessionPage is one page of a session listing, with the total number of live sessions that match.
type sessionPage struct {
	Sessions     []sessionDetail
	TotalResults int
}

// endedSession is a session one termination removed, with the participants it had and how each participating
// application was asked to sign the subject out.
type endedSession struct {
	sessionDetail
	// familiesRevoked reports whether revoking the participants' token families stopped their tokens.
	familiesRevoked bool
	notifications   notifications
}

// notification is how one application was asked to sign the subject out.
type notification struct {
	status  NotificationStatus
	channel NotificationChannel
}

// notifications holds, by application id, how the participants of one terminated session were asked to sign the
// subject out. It implements NotificationRecorderInterface.
type notifications map[string]notification

// Record implements NotificationRecorderInterface.
func (n notifications) Record(appID string, status NotificationStatus, channel NotificationChannel) {
	n[appID] = notification{status: status, channel: channel}
}

// participantResponse is an application or an agent that has joined a session under an organization unit. OUID
// is omitted when the sign-in had none, and Type, AppName and AppLogoURL when they can't be resolved. Credentials,
// Notification and Channel are set only on the sessions a revocation returns, and Channel only when a sign-out
// request was made.
type participantResponse struct {
	AppID         string                   `json:"appId"`
	OUID          string                   `json:"ouId,omitempty"`
	Type          providers.EntityCategory `json:"type,omitempty"`
	AppName       string                   `json:"appName,omitempty"`
	AppLogoURL    string                   `json:"appLogoUrl,omitempty"`
	FirstJoinedAt string                   `json:"firstJoinedAt"`
	LastActiveAt  string                   `json:"lastActiveAt"`
	Credentials   credentialsStatus        `json:"credentials,omitempty"`
	Notification  NotificationStatus       `json:"notification,omitempty"`
	Channel       NotificationChannel      `json:"channel,omitempty"`
}

// sessionResponse is the API view of a live session. It never carries the session handle, the
// checkpoint contexts or the token family ids. SubjectType and SubjectDisplayName are omitted when they can't be
// resolved, and SubjectDisplayName on the caller's own sessions. IsCurrent is set only on the caller's own sessions.
type sessionResponse struct {
	ID                 string                   `json:"id"`
	Type               Type                     `json:"type"`
	SubjectType        providers.EntityCategory `json:"subjectType,omitempty"`
	SubjectID          string                   `json:"subjectId"`
	SubjectDisplayName string                   `json:"subjectDisplayName,omitempty"`
	UserAgent          string                   `json:"userAgent,omitempty"`
	CreationIP         string                   `json:"creationIp,omitempty"`
	LastActiveIP       string                   `json:"lastActiveIp,omitempty"`
	AuthenticatedAt    string                   `json:"authenticatedAt"`
	CreatedAt          string                   `json:"createdAt"`
	LastActiveAt       string                   `json:"lastActiveAt"`
	IdleExpiresAt      string                   `json:"idleExpiresAt,omitempty"`
	AbsoluteExpiresAt  string                   `json:"absoluteExpiresAt,omitempty"`
	IsCurrent          *bool                    `json:"isCurrent,omitempty"`
	Participants       []participantResponse    `json:"participants"`
}

// sessionListResponse is the paginated body of GET /sessions and GET /users/me/sessions.
type sessionListResponse struct {
	TotalResults int               `json:"totalResults"`
	StartIndex   int               `json:"startIndex"`
	Count        int               `json:"count"`
	Sessions     []sessionResponse `json:"sessions"`
	Links        []sysutils.Link   `json:"links"`
}

// sessionRevocationResponse is the body of the DELETE /sessions and DELETE /users/me/sessions routes: the
// sessions the call ended.
type sessionRevocationResponse struct {
	Sessions []sessionResponse `json:"sessions"`
}

// participantDisplay is a participant's category, name and logo, shown with the session.
type participantDisplay struct {
	category providers.EntityCategory
	name     string
	logoURL  string
}

// subjectDisplay is the type of a session's subject, a user or an agent, and its display name, shown with the
// session.
type subjectDisplay struct {
	category providers.EntityCategory
	name     string
}

// sessionFilter is the query parameter a session listing or revocation is filtered by: param names it and id is
// its value.
type sessionFilter struct {
	param string
	id    string
	// category is the kind of subject a userId or agentId filter names, and empty for an appId filter.
	category providers.EntityCategory
}
