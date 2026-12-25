// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package session provides the persistent SSO session model and relational store.
//
// A session is the unit that carries authenticated state across separate flow
// executions. It is grouped by flow: the flow ID is the group key, so only
// applications configured with the same flow can share a session (SSO). The
// session is referenced by an opaque handle, decoupled from the transport that
// carries it (a cookie is one such transport; see HandleTransportInterface).
package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"time"

	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	"github.com/thunder-id/thunderid/internal/entity"
	"github.com/thunder-id/thunderid/internal/entitytype"
	"github.com/thunder-id/thunderid/internal/flow/common"
	oauth2const "github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/cryptolib"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
	"github.com/thunder-id/thunderid/internal/system/eventlistener"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/security"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// Service is the SSO session capability. It wraps every session-store operation so callers (the
// flow executors) depend only on this interface and never touch the stores directly. Construct it
// with Initialize.
// OfflineSessionCreator creates a separately consented offline session through the existing session service.
// It is kept separate from Service so existing callers and mocks need not depend on offline grant issuance.
type OfflineSessionCreator interface {
	CreateOffline(ctx context.Context, in CreateOfflineInput) error
}

// OfflineSessionTerminator discards an offline session whose token issuance did not complete. It revokes
// the participant's family and deletes the session atomically through the existing termination path.
type consentSessionStore interface {
	ListByConsentID(ctx context.Context, consentID string) ([]Session, error)
}

type OfflineSessionTerminator interface {
	TerminateOffline(ctx context.Context, sessionID string) error
}

type Service interface {
	// Resolve returns the live session for the given flow, or nil when none applies: no or expired
	// session, a session from a different flow, or one established at an incompatible flow version.
	Resolve(ctx context.Context, handle, flowID string, flowVersion int, now time.Time) (*Session, error)

	// AbsoluteTimeout returns the longest a session started now lasts, read from the "session" section.
	AbsoluteTimeout(ctx context.Context) time.Duration

	// FindCheckpoint returns the resolved session's snapshot for the checkpoint, or (nil, nil) when
	// the session holds none or the sign-in on the context cannot reuse it. Callers deciding only whether a
	// checkpoint is available compare the result against nil; the SSO-Check node forwards it to the paired
	// Session node so the load path does not fetch the same row again.
	FindCheckpoint(ctx context.Context, sess *Session, checkpoint string) (*SessionContext, error)

	// SaveCheckpoint attaches the checkpoint to this flow execution's session — the one already
	// resolved (via HandleHint), one an earlier join minted, or a freshly established one — writing
	// the checkpoint context and the joining participant in a single transaction that first locks the
	// session row, so a session ended meanwhile fails the save. Result.Skipped is true when the
	// authenticated subject conflicts with the existing session's subject.
	SaveCheckpoint(ctx context.Context, in SaveCheckpointInput) (SaveCheckpointResult, error)

	// CreateDirect records a direct session for a login that established no SSO session: the session and the
	// signing-in application as its participant, written in one transaction. A direct session has no handle,
	// so no later login can reuse it.
	CreateDirect(ctx context.Context, in CreateDirectInput) error

	// LoadCheckpoint returns the session referenced by in.Handle and the checkpoint's context, refreshes
	// the session's last-active timestamp and idle deadline (throttled: skipped when the last refresh is
	// within the activity-refresh window), and records the joining application as a participant. It uses
	// the rows the SSO-Check node forwarded when they match what is being loaded, and reads whatever it
	// was not given. The activity refresh is best-effort, but recording the participant is not when
	// in.TokenFamilyID is set: a token family with no persisted mapping would be unrevocable, so that
	// failure aborts the load. It errors when a row it has to read no longer exists, or when the session
	// ends before the participant is recorded.
	LoadCheckpoint(ctx context.Context, in LoadCheckpointInput) (LoadCheckpointResult, error)

	// RecordActivity counts a use of the session outside the flow engine as activity: it refreshes the
	// last-active timestamp and slides the idle deadline under the same activity-refresh throttle as a
	// checkpoint load. The absolute deadline is unchanged, and an expired, terminated or unknown session
	// is left as it is without an error.
	RecordActivity(ctx context.Context, sessionID string) error

	// AbsoluteDeadlineForApp returns the absolute deadline of the session with the given id, SSO or direct, and
	// false when the session isn't live or the application no longer takes part in it. A live session is active
	// and within both the deadlines stored with it and the timeouts in effect at now. A terminated, expired or
	// unknown session, or one the application has left, is not an error; only a store failure is.
	AbsoluteDeadlineForApp(ctx context.Context, sessionID, appID string, now time.Time) (time.Time, bool, error)

	// AbsoluteDeadline returns the absolute deadline of the session with the given id, SSO or direct, under the
	// timeouts in effect, and false when the session has ended, expired or is unknown. Only a store failure is
	// an error.
	AbsoluteDeadline(ctx context.Context, sessionID string, now time.Time) (time.Time, bool, error)

	// Terminate ends the session referenced by handle: it revokes the token families of every
	// participating application (when a revoker is wired) and hard-deletes the session along with its
	// checkpoint contexts and participants, all in one transaction, so nothing is left that could back
	// SSO or hold live grants. When flowID is non-empty the handle must belong to that flow, guarding
	// against ending a session grouped under a different flow. It is idempotent, returning (nil, nil)
	// when no session matches the handle, and returns the deleted session on success.
	Terminate(ctx context.Context, handle, flowID string) (*Session, error)
	// TerminateBySubject ends every session belonging to the subject, SSO and direct, revoking the
	// subject's grants first so no session is deleted while its tokens remain live. It audits and notifies
	// only the sessions that had not expired, as one bulk call. It is idempotent, returning nil when the
	// subject holds no sessions.
	TerminateBySubject(ctx context.Context, subjectID string) error

	// DetachApplication detaches an application from every session it participates in, on its removal or its
	// suspension, which the reason names: for each organization unit it signed in under, it revokes that
	// participation's token family and drops its row, deleting the session itself only when the application was its
	// last participant. A suspended application keeps its registration, so it is also asked to sign each subject out.
	// It is idempotent, returning nil when the application participates in none.
	DetachApplication(ctx context.Context, appID string, reason TerminationReason) error

	// RemoveParticipant removes the application's participant that holds the token family, once the family is
	// revoked, so no session lists a grant the application ended. A direct session it leaves with no participant ends;
	// an SSO session continues, and the application can sign in again through it. actor is who revoked the grant. It
	// is idempotent, returning nil when no participant of the application holds the family.
	RemoveParticipant(ctx context.Context, tokenFamilyID, appID string, actor audit.Actor) error
}

// LoadCheckpointInput carries what a Session join needs to restore a checkpoint. Session and Context
// are the rows the SSO-Check node already read for this checkpoint, handed over so the load path does
// not repeat those two queries; either may be nil, in which case it is read from the store.
type LoadCheckpointInput struct {
	// Handle is the resolved session handle. It identifies the session to load when Session is nil,
	// and guards the handed-over Session against belonging to a different handle.
	Handle string
	// Checkpoint is the checkpoint id whose snapshot is being restored.
	Checkpoint string
	// AppID is the joining application, recorded as a session participant.
	AppID string
	// TokenFamilyID is the token family id (tfid) offered for this grant. Recording it is required when
	// non-empty: a tfid with no persisted mapping would be unrevocable.
	TokenFamilyID string
	// Session is the session the SSO-Check node resolved, or nil to read it by Handle.
	Session *Session
	// Context is the checkpoint context the SSO-Check node fetched, or nil to read it.
	Context *SessionContext
	// ClientInfo is the requesting client's metadata; its IP is recorded as the session's last-active
	// IP when the login flow reuses the session.
	ClientInfo ClientInfo
}

// LoadCheckpointResult is the outcome of a load.
type LoadCheckpointResult struct {
	Session *Session
	// Context is the checkpoint's context, to replay into the joining flow.
	Context *SessionContext
	// TokenFamilyID is the token family id the participant holds, which the grant carries.
	TokenFamilyID string
}

// SaveCheckpointInput carries the data a Session join needs to persist. The caller resolves the
// subject and builds the (already sanitized) snapshot; the service only stores it.
type SaveCheckpointInput struct {
	SubjectID string
	// SubjectCategory is the kind of entity the subject is, a user or an agent, which names it in the audit
	// record of a session this save establishes.
	SubjectCategory providers.EntityCategory
	FlowID          string
	FlowVersion     int
	ExecutionID     string
	HandleHint      string // shared handle for this execution, or "" to look up by execution id
	Checkpoint      string
	AuthUser        json.RawMessage
	RuntimeData     map[string]string
	CompletedSteps  map[string]StepFact
	AppID           string
	// TokenFamilyID is the token family id (tfid) offered for this grant, stored on a participant that holds
	// none or a revoked one. Empty leaves the participant's tfid unset.
	TokenFamilyID string
	// ClientInfo is the requesting client's metadata, recorded on a session this save establishes and
	// used to update the last-active IP of an existing one.
	ClientInfo ClientInfo
}

// CreateDirectInput carries what recording a direct session needs.
// CreateOfflineInput carries the authorization-code grant facts needed to establish an OFFLINE session.
type CreateOfflineInput struct {
	SessionID       string
	OriginSessionID string
	SubjectID       string
	SubjectCategory providers.EntityCategory
	AppID           string
	TokenFamilyID   string
	ConsentID       string
	ConsentExpiry   time.Time
	ClientInfo      ClientInfo
}

type CreateDirectInput struct {
	// SessionID is the id the login's assertion carries as sid.
	SessionID string
	SubjectID string
	// SubjectCategory is the kind of entity the subject is, a user or an agent, which names it in the session's
	// audit record.
	SubjectCategory providers.EntityCategory
	FlowID          string
	FlowVersion     int
	AppID           string
	// TokenFamilyID is the token family id (tfid) of the login's grant. It is stored on the participant so
	// ending the session revokes the grant.
	TokenFamilyID string
	// ClientInfo is the requesting client's metadata, recorded on the session.
	ClientInfo ClientInfo
}

// SaveCheckpointResult reports the outcome of a save. Handle is the session's handle and SessionID
// its id; Skipped is true when the save was declined because of a subject mismatch.
type SaveCheckpointResult struct {
	Handle    string
	SessionID string
	Skipped   bool
	// Ended reports that the session ended before this checkpoint could join it, so nothing was saved.
	Ended bool
	// AuthenticatedAt is when the subject authenticated for this session, as the session records
	// it. The caller publishes it so auth_time is read from the session on the fresh-login path
	// too, rather than being re-derived from the clock when the assertion is built.
	AuthenticatedAt time.Time
	// AuthenticatedAtRefreshed reports whether AuthenticatedAt is this sign-in's: the session was created
	// by it, or its authentication time was moved forward to it. It is false when that move failed, so
	// AuthenticatedAt still names an earlier authentication.
	AuthenticatedAtRefreshed bool
	// AbsoluteExpiresAt is when the session ends, as the session records it. A joined session keeps the
	// end it was created with.
	AbsoluteExpiresAt time.Time
	// TokenFamilyID is the token family id the participant holds, which the grant carries.
	TokenFamilyID string
}

// CriteriaRevoker revokes token families and reports whether one is revoked. It is injected so the session
// package does not depend on the OAuth revocation implementation. A nil revoker disables sign-out revocation.
type CriteriaRevoker interface {
	RevokeTokenFamily(ctx context.Context, tokenFamilyID string) error
	IsTokenFamilyRevoked(ctx context.Context, tokenFamilyID string) (bool, error)
}

// consentCriteriaRevoker permanently invalidates tokens carrying a withdrawn consent ID.
type consentCriteriaRevoker interface {
	RevokeConsentID(ctx context.Context, consentID string, tokenLifetime time.Duration) error
}

// service is the store-backed implementation of Service.
type service struct {
	store            sessionStore
	resolver         Resolver
	transactioner    providers.Transactioner
	criteriaRevoker  CriteriaRevoker
	familiesEnforced bool // OAuth refuses a revoked family's tokens. Families are revoked either way.
	ouEligibility    OUEligibility
	terminationTopic *eventlistener.Topic[TerminatedSession]
	timeouts         timeoutsSource
	entities         entity.EntityServiceInterface
	entityTypes      entitytype.EntityTypeServiceInterface
	apps             applicationProvider
	actors           providers.ActorProvider
	// bus takes the audit events of every session created, ended, or that loses a participant.
	bus    eventbus.EventBusInterface
	logger *log.Logger
}

// OUEligibility answers whether the sign-in on the context may land in an organization unit. The OU provider
// implements it.
type OUEligibility interface {
	IsEligibleOU(ctx context.Context, ouID string) (bool, *tidcommon.ServiceError)
}

var _ Service = (*service)(nil)

// AbsoluteTimeout implements Service.
func (s *service) AbsoluteTimeout(ctx context.Context) time.Duration {
	return s.timeouts.current(ctx).Absolute
}

// Resolve implements Service.
func (s *service) Resolve(ctx context.Context, handle, flowID string, flowVersion int,
	now time.Time) (*Session, error) {
	if handle == "" {
		return nil, nil
	}
	sess, err := s.resolver.Resolve(ctx, handle, now)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve SSO session: %w", err)
	}
	if sess == nil {
		return nil, nil
	}
	if sess.FlowID != flowID {
		s.logger.Debug(ctx, "Resolved session belongs to a different flow; ignoring")
		return nil, nil
	}
	if sess.FlowVersion != flowVersion {
		s.logger.Debug(ctx, "Resolved session has an incompatible flow version; forcing full authentication")
		return nil, nil
	}
	return sess, nil
}

// FindCheckpoint implements Service. Fetching the checkpoint context by its full primary key answers
// the availability question by itself, so this replaces listing every checkpoint id and matching in
// Go, and it returns the row for the caller to hand to LoadCheckpoint.
func (s *service) FindCheckpoint(ctx context.Context, sess *Session, checkpoint string) (*SessionContext, error) {
	snapshot, err := s.store.GetByCheckpoint(ctx, sess.SessionID, checkpoint)
	if err != nil {
		return nil, fmt.Errorf("failed to read SSO session checkpoint: %w", err)
	}
	if snapshot == nil {
		return nil, nil
	}
	if _, reusable, err := s.reuseOU(ctx, sess); err != nil || !reusable {
		return nil, err
	}
	return snapshot, nil
}

// SaveCheckpoint implements Service.
func (s *service) SaveCheckpoint(ctx context.Context, in SaveCheckpointInput) (SaveCheckpointResult, error) {
	target, err := s.existingSession(ctx, in.HandleHint, in.ExecutionID)
	if err != nil {
		return SaveCheckpointResult{}, err
	}
	// Declined before anything below can fail, since a failed save leaves the other subject's session id in the flow.
	if target != nil && s.belongsToAnother(ctx, target, in.SubjectID) {
		return SaveCheckpointResult{Skipped: true}, nil
	}
	// Resolved before a session is stored, so a failed lookup leaves no session behind.
	participantOU, err := s.participantOU(ctx, in.SubjectID, participantOUID(ctx))
	if err != nil {
		return SaveCheckpointResult{}, err
	}
	created := false
	if target == nil {
		if target, created, err = s.establishSession(ctx, in); err != nil {
			return SaveCheckpointResult{}, err
		}
		// A concurrent save of this execution may have established it, for another subject.
		if s.belongsToAnother(ctx, target, in.SubjectID) {
			return SaveCheckpointResult{Skipped: true}, nil
		}
	}

	// Reaching this point means the subject authenticated during this execution: the SSO-hit path
	// loads its checkpoint and never saves one. When that happens inside a session that already
	// existed, it was a re-authentication (prompt=login, or a max_age the previous authentication no
	// longer satisfied), so the session's authentication time has to move forward with it. Leaving it
	// stale would make the session claim an older authentication than actually took place, which
	// under-reports auth_time and makes a later max_age check reject a request it should allow.
	refreshed := created
	if !created {
		now := time.Now().UTC()
		properties := target.Properties
		properties.LastActiveIP = s.activeIP(in.ClientInfo, target)
		if err := s.store.TouchAuthenticatedAt(ctx, target.SessionID, now,
			now.Add(s.timeouts.current(ctx).Idle), properties); err != nil {
			// The checkpoint itself is still worth saving, so degrade rather than fail the login.
			s.logger.Error(ctx, "Failed to refresh session authentication time", log.Error(err))
		} else {
			target.AuthenticatedAt = now
			refreshed = true
			target.Properties = properties
		}
	}

	snapshot := SessionContext{
		SessionID:      target.SessionID,
		CheckpointID:   in.Checkpoint,
		RuntimeData:    snapshotRuntimeData(in.RuntimeData),
		AuthUser:       in.AuthUser,
		CompletedSteps: in.CompletedSteps,
		ContextVersion: 1,
	}

	// Write this checkpoint's context (upsert) and the joining participant in one transaction, under the session
	// row's lock.
	now := time.Now().UTC()
	participant := Participant{
		SessionID:     target.SessionID,
		AppID:         in.AppID,
		OUID:          participantOU,
		TokenFamilyID: in.TokenFamilyID,
		FirstJoinedAt: now,
		LastActiveAt:  now,
	}
	timeouts := s.timeouts.current(ctx)
	var held string
	txErr := s.transactioner.Transact(ctx, func(txCtx context.Context) error {
		if err := s.lockSession(txCtx, target.SessionID, timeouts); err != nil {
			return err
		}
		if err := s.store.CreateContext(txCtx, snapshot); err != nil {
			return err
		}
		var recordErr error
		held, recordErr = s.recordParticipant(txCtx, participant)
		return recordErr
	})
	// The session is stored either way, and a retry would join it as an existing one, so its creation is audited here,
	// naming the application only when it joined.
	if created {
		joined := participant
		if txErr != nil {
			joined = Participant{}
		}
		s.auditCreation(ctx, *target, in.SubjectCategory, joined)
	}
	if errors.Is(txErr, errSessionEnded) {
		s.logger.Debug(ctx, "SSO session ended before the checkpoint joined it; continuing without it")
		return SaveCheckpointResult{Ended: true}, nil
	}
	if txErr != nil {
		return SaveCheckpointResult{}, txErr
	}
	s.logger.Debug(ctx, "Saved SSO checkpoint", log.String("checkpoint", in.Checkpoint))
	return SaveCheckpointResult{
		Handle:                   target.HandleID,
		SessionID:                target.SessionID,
		AuthenticatedAt:          target.AuthenticatedAt,
		AuthenticatedAtRefreshed: refreshed,
		AbsoluteExpiresAt:        target.AbsoluteExpiresAt,
		TokenFamilyID:            s.settleTokenFamily(ctx, participant, held),
	}, nil
}

// CreateDirect implements Service.
func (s *service) CreateDirect(ctx context.Context, in CreateDirectInput) error {
	participantOU, err := s.participantOU(ctx, in.SubjectID, participantOUID(ctx))
	if err != nil {
		return err
	}

	now := time.Now().UTC()
	sess := s.newSession(ctx, TypeDirect, in.SessionID, in.SubjectID, in.FlowID, in.FlowVersion, in.ClientInfo,
		now)
	participant := Participant{
		SessionID:     in.SessionID,
		AppID:         in.AppID,
		OUID:          participantOU,
		TokenFamilyID: in.TokenFamilyID,
		FirstJoinedAt: now,
		LastActiveAt:  now,
	}
	if err := s.transactioner.Transact(ctx, func(txCtx context.Context) error {
		if _, err := s.store.Create(txCtx, sess); err != nil {
			return err
		}
		_, err := s.recordParticipant(txCtx, participant)
		return err
	}); err != nil {
		return fmt.Errorf("failed to record direct session: %w", err)
	}

	s.auditCreation(ctx, sess, in.SubjectCategory, participant)
	s.logger.Debug(ctx, "Recorded direct session", log.String("flowID", in.FlowID))
	return nil
}

// CreateOffline establishes an independent offline grant session while the interactive origin is still live.
// The origin row is locked for the whole transaction, so a concurrent sign-out either commits first and refuses
// this grant, or waits until the offline session and its revocable participant have been persisted.
func (s *service) CreateOffline(ctx context.Context, in CreateOfflineInput) error {
	if in.SessionID == "" || in.OriginSessionID == "" || in.SubjectID == "" || in.AppID == "" ||
		in.TokenFamilyID == "" || in.ConsentID == "" {
		return fmt.Errorf("offline session requires session, origin, subject, application, token-family and consent ids")
	}

	participantOU, err := s.participantOU(ctx, in.SubjectID, participantOUID(ctx))
	if err != nil {
		return err
	}

	now := time.Now().UTC()
	timeouts := s.timeouts.current(ctx)
	var created Session
	participant := Participant{
		SessionID:     in.SessionID,
		AppID:         in.AppID,
		OUID:          participantOU,
		TokenFamilyID: in.TokenFamilyID,
		FirstJoinedAt: now,
		LastActiveAt:  now,
	}
	if err := s.transactioner.Transact(ctx, func(txCtx context.Context) error {
		origin, lockErr := s.store.LockSessionForDelete(txCtx, in.OriginSessionID)
		if lockErr != nil {
			return fmt.Errorf("failed to lock offline grant origin session: %w", lockErr)
		}
		if origin == nil || origin.SubjectID != in.SubjectID ||
			(origin.Type != TypeSSO && origin.Type != TypeDirect) ||
			endedByExpiry(*origin, timeouts, now) {
			return fmt.Errorf("offline grant origin session is not a live interactive session for this subject")
		}

		created = s.newSession(ctx, TypeOffline, in.SessionID, in.SubjectID, origin.FlowID,
			origin.FlowVersion, in.ClientInfo, now)
		created.OriginSessionID = origin.SessionID
		created.Properties.ConsentID = in.ConsentID
		created.AbsoluteExpiresAt = now.Add(timeouts.OfflineAbsolute)
		if !in.ConsentExpiry.IsZero() {
			if !in.ConsentExpiry.After(now) {
				return fmt.Errorf("offline grant consent has expired")
			}
			if in.ConsentExpiry.Before(created.AbsoluteExpiresAt) {
				created.AbsoluteExpiresAt = in.ConsentExpiry
			}
		}
		created.IdleExpiresAt = now.Add(timeouts.OfflineIdle)
		if created.IdleExpiresAt.After(created.AbsoluteExpiresAt) {
			created.IdleExpiresAt = created.AbsoluteExpiresAt
		}

		if inserted, createErr := s.store.Create(txCtx, created); createErr != nil {
			return createErr
		} else if !inserted {
			return fmt.Errorf("offline session id already exists")
		}
		_, recordErr := s.recordParticipant(txCtx, participant)
		return recordErr
	}); err != nil {
		return fmt.Errorf("failed to create offline session: %w", err)
	}

	s.auditCreation(ctx, created, in.SubjectCategory, participant)
	s.logger.Debug(ctx, "Recorded offline session", log.String("originSessionID", in.OriginSessionID))
	return nil
}

// TerminateOffline discards an offline session through the existing transaction, family revocation,
// audit and termination-listener path. It is used when token issuance fails after the session was created.
func (s *service) TerminateOffline(ctx context.Context, sessionID string) error {
	if sessionID == "" {
		return nil
	}
	sess, err := s.store.GetByID(ctx, sessionID)
	if err != nil {
		return fmt.Errorf("failed to load offline session for cleanup: %w", err)
	}
	if sess == nil || sess.Type != TypeOffline {
		return nil
	}
	if _, err := s.terminateSessions(ctx, []Session{*sess}, nil, TerminationReasonGrantRevoked, false); err != nil {
		return fmt.Errorf("failed to discard offline session: %w", err)
	}
	return nil
}

// LoadCheckpoint implements Service.
func (s *service) LoadCheckpoint(ctx context.Context, in LoadCheckpointInput) (LoadCheckpointResult, error) {
	if in.Handle == "" {
		return LoadCheckpointResult{}, fmt.Errorf("no resolved session handle to load")
	}
	// The SSO-Check node resolved the session and read this checkpoint's context to decide routing, and
	// forwards both here, so this path re-reads neither. The resolver has already applied every liveness,
	// flow-identity and flow-version check. A concurrent sign-out that deleted the session in between is
	// noticed when the participant is recorded under the session row's lock, which fails the load.
	// ForwardedData reaches the immediate next node only, so anything not handed over is read here and a
	// load still works when the handover did not survive to this node.
	sess := in.Session
	if sess != nil && sess.HandleID != in.Handle {
		sess = nil // forwarded from a different handle; do not trust it
	}
	if sess == nil {
		loaded, err := s.store.GetByHandle(ctx, in.Handle)
		if err != nil {
			return LoadCheckpointResult{}, err
		}
		if loaded == nil {
			return LoadCheckpointResult{}, fmt.Errorf("resolved session no longer exists")
		}
		sess = loaded
	}

	// This checkpoint's durable context, read here only when the check node's row did not reach us.
	snapshot := in.Context
	if snapshot != nil && (snapshot.SessionID != sess.SessionID || snapshot.CheckpointID != in.Checkpoint) {
		snapshot = nil // forwarded for a different session or checkpoint; do not trust it
	}
	if snapshot == nil {
		loaded, err := s.store.GetByCheckpoint(ctx, sess.SessionID, in.Checkpoint)
		if err != nil {
			return LoadCheckpointResult{}, err
		}
		if loaded == nil {
			return LoadCheckpointResult{}, fmt.Errorf("session context for checkpoint %q no longer exists",
				in.Checkpoint)
		}
		snapshot = loaded
	}

	// Refresh last-active and slide the idle deadline under the optimistic-lock guard — touches
	// SESSION only. The absolute deadline is left unchanged so it keeps capping total lifetime. A
	// conflict here is non-fatal: the session loaded successfully.
	//
	// Throttle the write: within ActivityRefresh of the last persisted activity refresh, skip it. This
	// hot path fires on every session reuse, and an unthrottled UPDATE per reuse is the dominant write
	// load (and, on Postgres, the main source of dead tuples) on the session table. The persisted idle
	// deadline then lags real activity by at most ActivityRefresh, which stays below the idle window
	// so an active session is never skipped past its idle deadline.
	now := time.Now().UTC()
	timeouts := s.timeouts.current(ctx)
	if now.Sub(sess.LastActiveAt) >= timeouts.ActivityRefresh {
		sess.LastActiveAt = now
		sess.Properties.LastActiveIP = s.activeIP(in.ClientInfo, sess)
		sess.IdleExpiresAt = now.Add(timeouts.Idle)
		if updErr := s.store.Update(ctx, sess); updErr != nil {
			s.logger.Warn(ctx, "Failed to refresh session last-active timestamp", log.Error(updErr))
		}
	}

	// A sign-in that decided no organization unit follows the one the reuse does, which reaches the flow through
	// the replayed runtime data.
	followedOUID, reusable, err := s.reuseOU(ctx, sess)
	if err != nil {
		return LoadCheckpointResult{}, err
	}
	if !reusable {
		return LoadCheckpointResult{}, fmt.Errorf("the sign-in can no longer reuse the session")
	}
	if followedOUID != "" {
		followed := *snapshot
		followed.RuntimeData = maps.Clone(snapshot.RuntimeData)
		if followed.RuntimeData == nil {
			followed.RuntimeData = map[string]string{}
		}
		followed.RuntimeData[common.RuntimeKeyOUID] = followedOUID
		snapshot = &followed
	}

	// Record the joining application as a participant, unthrottled since this may be its first join. With a
	// token family, a failure fails the load, since logout revokes the families these rows record, and so does
	// a session that ended before the write, which would otherwise leave a grant no termination reaches.
	participantOU := followedOUID
	if fixed := participantOUID(ctx); fixed != "" {
		if participantOU, err = s.participantOU(ctx, sess.SubjectID, fixed); err != nil {
			return LoadCheckpointResult{}, err
		}
	}
	participant := Participant{
		SessionID:     sess.SessionID,
		AppID:         in.AppID,
		OUID:          participantOU,
		TokenFamilyID: in.TokenFamilyID,
		FirstJoinedAt: now,
		LastActiveAt:  now,
	}
	held, partErr := s.recordLiveParticipant(ctx, participant)
	if partErr != nil {
		if in.TokenFamilyID != "" || errors.Is(partErr, errSessionEnded) {
			return LoadCheckpointResult{}, fmt.Errorf("failed to record SSO session participant: %w", partErr)
		}
		s.logger.Warn(ctx, "Failed to record SSO session participant", log.Error(partErr))
	}

	return LoadCheckpointResult{
		Session:       sess,
		Context:       snapshot,
		TokenFamilyID: s.settleTokenFamily(ctx, participant, held),
	}, nil
}

// participantOUID returns the sign-in boundary's organization unit, the one the grant is signed in under,
// or "" outside a boundary.
func participantOUID(ctx context.Context) string {
	boundary, _ := authnprovidercm.SignInBoundaryFrom(ctx)
	return boundary.OUID
}

// participantOU returns the organization unit to record a participant under: ouID, while the subject may sign in
// there. A sign-in the assertion will refuse is recorded under none, so it never becomes the session's last-used
// organization unit.
func (s *service) participantOU(ctx context.Context, subjectID, ouID string) (string, error) {
	if ouID == "" {
		return "", nil
	}
	boundary, _ := authnprovidercm.SignInBoundaryFrom(ctx)
	boundary.EntityID = subjectID
	eligible, svcErr := s.ouEligibility.IsEligibleOU(authnprovidercm.WithSignInBoundary(ctx, boundary), ouID)
	if svcErr != nil {
		return "", fmt.Errorf("failed to check the participant's organization unit: %s", svcErr.Code)
	}
	if !eligible {
		s.logger.Debug(ctx, "Subject cannot sign in to the organization unit; recording the participant under none")
		return "", nil
	}
	return ouID, nil
}

// snapshotRuntimeData copies the runtime data for the snapshot without the organization unit and its fixed mark,
// which are decided per sign-in; a replayed copy would overwrite the joining flow's own.
func snapshotRuntimeData(runtimeData map[string]string) map[string]string {
	snapshot := maps.Clone(runtimeData)
	delete(snapshot, common.RuntimeKeyOUID)
	delete(snapshot, common.RuntimeKeyOUFixed)
	return snapshot
}

// reuseOU returns the organization unit a sign-in follows when it reuses the session. A sign-in bounded with no
// organization unit decided follows the one the session's subject last signed in to with it, while the subject may
// still sign in there. A sign-in bounded to a decided organization unit follows none, and reuses the session only
// while its subject may sign in to that unit. reusable is false otherwise, and the sign-in authenticates instead. An
// unbounded sign-in follows none and may reuse the session.
func (s *service) reuseOU(ctx context.Context, sess *Session) (string, bool, error) {
	boundary, bounded := authnprovidercm.SignInBoundaryFrom(ctx)
	if !bounded {
		return "", true, nil
	}
	if boundary.OUID != "" {
		boundary.EntityID = sess.SubjectID
		eligible, svcErr := s.ouEligibility.IsEligibleOU(authnprovidercm.WithSignInBoundary(ctx, boundary),
			boundary.OUID)
		if svcErr != nil {
			return "", false, fmt.Errorf("failed to check the session subject's organization unit: %s", svcErr.Code)
		}
		if !eligible {
			s.logger.Debug(ctx, "Session subject cannot sign in to the decided organization unit; authenticating")
		}
		return "", eligible, nil
	}
	lastUsed, err := s.lastUsedOUID(ctx, sess.SessionID)
	if err != nil {
		return "", false, err
	}
	if lastUsed == "" {
		s.logger.Debug(ctx, "Session has no last-used organization unit; authenticating")
		return "", false, nil
	}

	boundary.EntityID = sess.SubjectID
	eligible, svcErr := s.ouEligibility.IsEligibleOU(authnprovidercm.WithSignInBoundary(ctx, boundary), lastUsed)
	if svcErr != nil {
		return "", false, fmt.Errorf("failed to check the session subject's last-used organization unit: %s",
			svcErr.Code)
	}
	if !eligible {
		s.logger.Debug(ctx, "Session subject cannot sign in to its last-used organization unit; authenticating")
		return "", false, nil
	}
	return lastUsed, true, nil
}

// lastUsedOUID returns the organization unit of the session's most recently active participant that signed in
// under one, or "" when none did.
func (s *service) lastUsedOUID(ctx context.Context, sessionID string) (string, error) {
	participants, err := s.store.ListBySessionID(ctx, sessionID)
	if err != nil {
		return "", fmt.Errorf("failed to list session participants: %w", err)
	}
	var latest *Participant
	for i := range participants {
		p := &participants[i]
		if p.OUID != "" && (latest == nil || p.LastActiveAt.After(latest.LastActiveAt)) {
			latest = p
		}
	}
	if latest == nil {
		return "", nil
	}
	return latest.OUID, nil
}

// RecordActivity implements Service.
func (s *service) RecordActivity(ctx context.Context, sessionID string) error {
	if sessionID == "" {
		return nil
	}
	now := time.Now().UTC()
	timeouts := s.timeouts.current(ctx)
	sess, err := s.store.GetByID(ctx, sessionID)
	if err != nil {
		return fmt.Errorf("failed to load session activity target: %w", err)
	}
	if sess == nil {
		return nil
	}
	idleTimeout, absoluteTimeout := timeouts.Idle, timeouts.Absolute
	if sess.Type == TypeOffline {
		idleTimeout, absoluteTimeout = timeouts.OfflineIdle, timeouts.OfflineAbsolute
	}
	if endedByExpiry(*sess, timeouts, now) {
		return nil
	}
	idleExpiresAt := now.Add(idleTimeout)
	if !sess.AbsoluteExpiresAt.IsZero() && idleExpiresAt.After(sess.AbsoluteExpiresAt) {
		idleExpiresAt = sess.AbsoluteExpiresAt
	}
	if err := s.store.SlideIdleDeadline(ctx, sessionID, idleSlide{
		now:             now,
		idleExpiresAt:   idleExpiresAt,
		refreshedBefore: now.Add(-timeouts.ActivityRefresh),
		activeAfter:     now.Add(-idleTimeout),
		createdAfter:    now.Add(-absoluteTimeout),
	}); err != nil {
		return fmt.Errorf("failed to record session activity: %w", err)
	}
	return nil
}

// AbsoluteDeadline implements Service. It applies the same liveness rules as the resolver, to a session looked up
// by id rather than by handle.
func (s *service) AbsoluteDeadline(ctx context.Context, sessionID string, now time.Time) (time.Time, bool, error) {
	sess, err := s.store.GetByID(ctx, sessionID)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("failed to load session: %w", err)
	}
	if sess == nil {
		return time.Time{}, false, nil
	}
	deadline, live := liveDeadline(ctx, sess, s.timeouts, now)
	return deadline, live, nil
}

// AbsoluteDeadlineForApp implements Service. It checks the session with AbsoluteDeadline, then checks that the
// application takes part in it. The application may take part under any organization unit, since a token records
// its organization unit only when the application asks for it.
func (s *service) AbsoluteDeadlineForApp(ctx context.Context, sessionID, appID string,
	now time.Time) (time.Time, bool, error) {
	deadline, live, err := s.AbsoluteDeadline(ctx, sessionID, now)
	if err != nil || !live {
		return time.Time{}, false, err
	}
	participants, err := s.store.ListBySessionID(ctx, sessionID)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("failed to list session participants: %w", err)
	}
	if !slices.ContainsFunc(participants, func(p Participant) bool { return p.AppID == appID }) {
		return time.Time{}, false, nil
	}
	return deadline, true, nil
}

// Terminate implements Service.
func (s *service) Terminate(ctx context.Context, handle, flowID string) (*Session, error) {
	if handle == "" {
		return nil, nil
	}
	sess, err := s.store.GetByHandle(ctx, handle)
	if err != nil {
		return nil, fmt.Errorf("failed to load session for termination: %w", err)
	}
	if sess == nil {
		return nil, nil
	}
	// The handle must belong to the expected flow. A per-flow handle resolving to a session grouped
	// under a different flow should never happen; surface it as an error rather than silently skipping.
	if flowID != "" && sess.FlowID != flowID {
		return nil, fmt.Errorf("session handle belongs to flow %q, expected %q", sess.FlowID, flowID)
	}
	if _, err := s.terminateSessions(ctx, []Session{*sess}, nil, TerminationReasonSignOut, false); err != nil {
		return nil, fmt.Errorf("failed to terminate session: %w", err)
	}

	s.logger.Debug(ctx, "Terminated SSO session", log.String("flowID", sess.FlowID))
	return sess, nil
}

// TerminateBySubject ends every session belonging to the subject. Repeated calls are idempotent.
//
// Unlike Terminate, this does not revoke token families. Subject-wide termination is driven by a
// criteria revocation on the subject dimension, which already matches every token those sessions
// hold regardless of which application's family issued it, so enumerating families here would write
// one redundant deny-list row per participating application.
//
// That makes the criteria revocation a precondition, not an optimisation: the caller must have
// persisted the subject criterion before calling this, or sessions are deleted while their tokens
// stay live. In flows this is enforced at flow-creation time, where a flow containing
// SessionRevocationExecutor must also contain CriteriaRevocationExecutor.
//
// All deletions share one transaction, so a partial failure leaves every session intact rather than
// some subset terminated.
// TerminateByConsentID ends every offline session established by a consent record that the user withdrew.
// The participant token families are revoked in the same transaction as session deletion.
func (s *service) TerminateByConsentID(ctx context.Context, consentID string) error {
	if consentID == "" {
		return nil
	}
	revoker, ok := s.criteriaRevoker.(consentCriteriaRevoker)
	if !ok {
		return fmt.Errorf("offline consent revocation is unavailable")
	}
	if err := revoker.RevokeConsentID(ctx, consentID, s.timeouts.current(ctx).OfflineAbsolute); err != nil {
		return fmt.Errorf("failed to revoke tokens for withdrawn consent: %w", err)
	}
	store, ok := s.store.(consentSessionStore)
	if !ok {
		return fmt.Errorf("offline consent session lookup is unavailable")
	}
	sessions, err := store.ListByConsentID(ctx, consentID)
	if err != nil {
		return fmt.Errorf("failed to list offline sessions by consent: %w", err)
	}
	if len(sessions) == 0 {
		return nil
	}
	if _, err := s.terminateSessions(ctx, sessions, nil, TerminationReasonConsentRevoked, true); err != nil {
		return fmt.Errorf("failed to terminate offline sessions after consent withdrawal: %w", err)
	}
	return nil
}

func (s *service) TerminateBySubject(ctx context.Context, subjectID string) error {
	if subjectID == "" {
		return nil
	}
	// Expiry is judged on the row each delete removes, at a time taken before the read, so a session live when deleted
	// is never taken for an expired one, even one a re-authentication revived after the read.
	now := time.Now()
	sessions, err := s.store.ListBySubject(ctx, subjectID)
	if err != nil {
		return fmt.Errorf("failed to list sessions by subject: %w", err)
	}
	if len(sessions) == 0 {
		return nil
	}
	// The notification lists the participants each session's delete returns, as Terminate does.
	var deleted []Session
	participantsBySession := make(map[string][]Participant, len(sessions))
	if txErr := s.transactioner.Transact(ctx, func(txCtx context.Context) error {
		deleted = nil
		for _, listed := range sessions {
			sess, lockErr := s.store.LockSessionForDelete(txCtx, listed.SessionID)
			if lockErr != nil {
				return lockErr
			}
			if sess == nil {
				// A concurrent termination already removed this session, and audits and notifies for it.
				continue
			}
			_, participants, delErr := s.deleteSession(txCtx, sess.SessionID)
			if delErr != nil {
				return delErr
			}
			deleted = append(deleted, *sess)
			participantsBySession[sess.SessionID] = participants
		}
		return nil
	}); txErr != nil {
		return fmt.Errorf("failed to terminate subject sessions: %w", txErr)
	}

	s.logger.Debug(ctx, "Terminated all sessions for subject", log.Int("sessionCount", len(deleted)))
	timeouts := s.timeouts.current(ctx)
	for _, sess := range deleted {
		if endedByExpiry(sess, timeouts, now) {
			// Expiry already ended it, and sends no notice.
			continue
		}
		// The subject criterion the caller wrote first is what revokes these participants' grants.
		s.announceTermination(ctx, TerminatedSession{
			SessionID:    sess.SessionID,
			SubjectID:    sess.SubjectID,
			Type:         terminationSessionType(sess.Type),
			Participants: participantsBySession[sess.SessionID],
			Reason:       TerminationReasonSubjectRevocation,
			Bulk:         true,
		}, audit.Actor{})
	}
	return nil
}

// terminateSessions ends the sessions in one transaction. Each session is deleted with its checkpoint contexts and
// participants, and the token families of the participants the delete returns are revoked in the same transaction,
// so one that joined after the session was read is revoked too, and a crash never leaves live tokens for a deleted
// session. A non-nil ouID ends only the sessions with an application signed in under that organization unit.
// After commit, the sessions this call removed are audited and listeners are notified, as one bulk call when bulk
// is set, and they are returned with how each participating application was asked to sign the subject out.
func (s *service) terminateSessions(ctx context.Context, sessions []Session, ouID *string,
	reason TerminationReason, bulk bool) ([]endedSession, error) {
	var (
		participants map[string][]Participant
		ended        []Session
	)
	if txErr := s.transactioner.Transact(ctx, func(txCtx context.Context) error {
		ended = nil
		participants = make(map[string][]Participant, len(sessions))
		// A confined call reads the participants first, to end only the sessions its organization unit reaches.
		var reach map[string][]Participant
		if ouID != nil {
			var readErr error
			if reach, readErr = s.participantsBySession(txCtx, sessions); readErr != nil {
				return readErr
			}
		}

		for _, sess := range sessions {
			if ouID != nil && !slices.ContainsFunc(reach[sess.SessionID],
				func(p Participant) bool { return p.OUID == *ouID }) {
				continue
			}
			removed, deleted, delErr := s.deleteSession(txCtx, sess.SessionID)
			if delErr != nil {
				return delErr
			}
			if revErr := s.revokeFamilies(txCtx, deleted); revErr != nil {
				return revErr
			}
			// A concurrent termination already removed the row; only the call that removed it notifies.
			if removed {
				// The delete returns rows in no set order, so sort them oldest first, as the listing does.
				slices.SortStableFunc(deleted, func(a, b Participant) int {
					return a.FirstJoinedAt.Compare(b.FirstJoinedAt)
				})
				participants[sess.SessionID] = deleted
				ended = append(ended, sess)
			}
		}
		return nil
	}); txErr != nil {
		return nil, txErr
	}

	// Only a revocation returns how each application was asked, so only it has the listeners report it.
	revocation := reason == TerminationReasonSessionRevocation
	results := make([]endedSession, 0, len(ended))
	for _, sess := range ended {
		result := endedSession{
			sessionDetail:   sessionDetail{Session: sess, Participants: participants[sess.SessionID]},
			familiesRevoked: s.revokesFamilies(),
			notifications:   notifications{},
		}
		event := TerminatedSession{
			SessionID:    sess.SessionID,
			SubjectID:    sess.SubjectID,
			Type:         terminationSessionType(sess.Type),
			Participants: result.Participants,
			Reason:       reason,
			Bulk:         bulk,
		}
		if revocation {
			event.Notifications = result.notifications
		}
		s.announceTermination(ctx, event, audit.Actor{})
		results = append(results, result)
	}
	return results, nil
}

// DetachApplication detaches an application from every session it participates in. Narrower than
// Terminate: only this application's participation goes, and the session is deleted once nothing is left
// to participate. Each session is detached in a transaction of its own, so a sign-in to it waits for that session
// alone. It is locked against every other writer, and read, before the application's participants are deleted, so a
// sign-in rejoining it waits for the detachment rather than deadlocking with the session's delete, a session it
// ends is the one it read, and a row the application recorded in it since the list goes too. The token family of each
// participant removed is revoked in the same transaction, and a participant a concurrent change removed first is left
// to it. A session that ends is announced like any other termination, and a suspended application is told about each
// session it left. One that expiry had already ended is neither audited nor announced.
func (s *service) DetachApplication(ctx context.Context, appID string, reason TerminationReason) error {
	if appID == "" {
		return nil
	}
	// Expiry is judged at a time taken before the read, as TerminateBySubject judges it.
	now := time.Now()
	participations, err := s.store.ListByAppID(ctx, appID)
	if err != nil {
		return fmt.Errorf("failed to list session participation by application: %w", err)
	}
	if len(participations) == 0 {
		return nil
	}
	// One transaction per session, whichever organization units the application signed in to it under.
	detached := make(map[string]bool, len(participations))
	for _, participation := range participations {
		if detached[participation.SessionID] {
			continue
		}
		detached[participation.SessionID] = true
		if err := s.detachFromSession(ctx, participation.SessionID, appID, reason, now); err != nil {
			return fmt.Errorf("failed to remove session for the application: %w", err)
		}
	}

	s.logger.Debug(ctx, "Detached application from SSO sessions", log.Int("sessionCount", len(detached)))
	return nil
}

// detachFromSession takes every participant of the application out of one session in a transaction of its own, and
// after commit audits and announces what that changed, unless expiry had already ended the session at now.
func (s *service) detachFromSession(ctx context.Context, sessionID, appID string, reason TerminationReason,
	now time.Time) error {
	r, err := s.removeFromSession(ctx, sessionID, reason,
		func(txCtx context.Context, sess Session) ([]Participant, bool, error) {
			// Read under the lock a sign-in takes to join, so no row of the application is left behind.
			participants, listErr := s.store.ListBySessionID(txCtx, sess.SessionID)
			if listErr != nil {
				return nil, false, listErr
			}
			var removed []Participant
			others := 0
			for _, p := range participants {
				if p.AppID != appID {
					others++
					continue
				}
				rows, delErr := s.store.DeleteParticipant(txCtx, sess.SessionID, appID, p.OUID)
				if delErr != nil {
					return nil, false, delErr
				}
				removed = append(removed, rows...)
			}
			if len(removed) == 0 {
				return nil, false, nil
			}
			if revErr := s.revokeFamilies(txCtx, removed); revErr != nil {
				return nil, false, revErr
			}
			return removed, others == 0, nil
		})
	if err != nil {
		return err
	}
	s.announceRemoval(ctx, r, reason, audit.Actor{}, true, now)
	return nil
}

// RemoveParticipant implements Service. The participant is found by its token family, the one key every token of
// the grant carries: an access token names no session, a token names its organization unit only when the
// application asks for it, and its sub is the attribute the application maps the subject to, when it maps one. A
// token exchange gives another client's token the family too, so a participant of another application is left as
// it is. The session is locked against every other writer, and read, before the participant is deleted, as an
// application's removal does, so a second revocation of the grant waits for the first rather than deadlocking with
// its session delete. The delete keeps a participant that took a new family since. A direct session that ends is
// announced like any other termination. A session that expiry had already ended is neither audited nor announced.
func (s *service) RemoveParticipant(ctx context.Context, tokenFamilyID, appID string, actor audit.Actor) error {
	if tokenFamilyID == "" || appID == "" {
		return nil
	}
	// Expiry is judged at a time taken before the read, as TerminateBySubject judges it.
	now := time.Now()
	participant, err := s.store.GetParticipantByTokenFamily(ctx, tokenFamilyID)
	if err != nil {
		return fmt.Errorf("failed to find the participant holding the token family: %w", err)
	}
	if participant == nil || participant.AppID != appID {
		return nil
	}

	r, err := s.removeFromSession(ctx, participant.SessionID, TerminationReasonGrantRevoked,
		func(txCtx context.Context, sess Session) ([]Participant, bool, error) {
			removed, delErr := s.store.DeleteParticipantByTokenFamily(txCtx, sess.SessionID, tokenFamilyID)
			if delErr != nil || len(removed) == 0 || sess.Type != TypeDirect && sess.Type != TypeOffline {
				return removed, false, delErr
			}
			remaining, listErr := s.store.ListBySessionID(txCtx, sess.SessionID)
			return removed, len(remaining) == 0, listErr
		})
	if err != nil {
		return fmt.Errorf("failed to remove the session participant: %w", err)
	}
	s.announceRemoval(ctx, r, TerminationReasonGrantRevoked, actor, false, now)
	s.logger.Debug(ctx, "Removed the session participant of a revoked token family",
		log.Int("removed", len(r.removed)), log.Bool("sessionEnded", r.ended != nil))
	return nil
}

// sessionRemoval is what removeFromSession did: the session as it was locked, nil when it was gone, the participants
// it took out, and the session's termination when it ended.
type sessionRemoval struct {
	sess    *Session
	removed []Participant
	ended   *TerminatedSession
}

// removeFromSession takes participants out of one session in a transaction of its own. It locks the session against
// every other writer before take deletes them, and a sign-in waits for that lock to join, so a removal can't deadlock
// with a sign-in rejoining the session. take reports whether it left the session empty, and an empty session is
// deleted in the same transaction, its termination returned for the caller to announce after commit.
func (s *service) removeFromSession(ctx context.Context, sessionID string, reason TerminationReason,
	take func(txCtx context.Context, sess Session) (removed []Participant, empty bool, err error)) (
	sessionRemoval, error) {
	var r sessionRemoval
	err := s.transactioner.Transact(ctx, func(txCtx context.Context) error {
		r = sessionRemoval{}
		var lockErr error
		if r.sess, lockErr = s.store.LockSessionForDelete(txCtx, sessionID); lockErr != nil || r.sess == nil {
			return lockErr
		}
		var (
			empty   bool
			takeErr error
		)
		if r.removed, empty, takeErr = take(txCtx, *r.sess); takeErr != nil || !empty {
			return takeErr
		}
		var endErr error
		r.ended, endErr = s.endEmptySession(txCtx, *r.sess, reason)
		return endErr
	})
	if err != nil {
		return sessionRemoval{}, err
	}
	return r, nil
}

// announceRemoval audits the participants a removal took out, tells a suspended application it left the session, and
// announces the session's end when it ended, unless expiry had already ended the session at now, judged on the row it
// locked.
func (s *service) announceRemoval(ctx context.Context, r sessionRemoval, reason TerminationReason,
	actor audit.Actor, bulk bool, now time.Time) {
	if r.sess == nil || endedByExpiry(*r.sess, s.timeouts.current(ctx), now) {
		return
	}
	s.auditRemoval(ctx, r.removed, reason, actor)
	// A removed application has no registration left to deliver to, so only a suspended one is told.
	if reason == TerminationReasonApplicationSuspended && len(r.removed) > 0 {
		s.terminationTopic.Notify(ctx, TerminatedSession{SessionID: r.sess.SessionID, SubjectID: r.sess.SubjectID, Type: terminationSessionType(r.sess.Type),
			Participants: r.removed, Reason: reason, Bulk: bulk})
	}
	if r.ended != nil {
		r.ended.Bulk = bulk
		s.announceTermination(ctx, *r.ended, actor)
	}
}

// endEmptySession deletes a session its last participant has left, in the transaction ctx carries, and returns its
// termination, to be announced after commit. The session's lock keeps a sign-in from joining meanwhile, but a
// participant the delete still returns is revoked and named, as every termination does with its delete's rows.
func (s *service) endEmptySession(ctx context.Context, sess Session, reason TerminationReason) (
	*TerminatedSession, error) {
	_, joined, err := s.deleteSession(ctx, sess.SessionID)
	if err != nil {
		return nil, err
	}
	if err := s.revokeFamilies(ctx, joined); err != nil {
		return nil, err
	}
	return &TerminatedSession{SessionID: sess.SessionID, SubjectID: sess.SubjectID, Type: terminationSessionType(sess.Type), Participants: joined,
		Reason: reason}, nil
}

// listLiveBySubject returns one page of the subject's live sessions at now, most recently active first,
// each with the applications that have joined it. A non-nil ouID keeps only the sessions with an application
// signed in under that organization unit, and only those participants. The sessions carry the handle, so
// callers must never expose it.
func (s *service) listLiveBySubject(ctx context.Context, subjectID string, ouID *string, now time.Time,
	limit, offset int) (*sessionPage, error) {
	total, err := s.store.CountLiveBySubject(ctx, subjectID, ouID, now)
	if err != nil {
		return nil, fmt.Errorf("failed to count sessions by subject: %w", err)
	}
	if offset >= total {
		return &sessionPage{Sessions: []sessionDetail{}, TotalResults: total}, nil
	}
	sessions, err := s.store.ListLiveBySubject(ctx, subjectID, ouID, now, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("failed to list sessions by subject: %w", err)
	}
	return s.page(ctx, sessions, total, ouID)
}

// listLiveByApp returns one page of the live sessions at now that the application has joined, most
// recently active first, each with the applications that have joined it. A non-nil ouID keeps only the
// sessions the application joined under that organization unit, and only the participants signed in under it.
func (s *service) listLiveByApp(ctx context.Context, appID string, ouID *string, now time.Time,
	limit, offset int) (*sessionPage, error) {
	total, err := s.store.CountLiveByApp(ctx, appID, ouID, now)
	if err != nil {
		return nil, fmt.Errorf("failed to count sessions by application: %w", err)
	}
	if offset >= total {
		return &sessionPage{Sessions: []sessionDetail{}, TotalResults: total}, nil
	}
	sessions, err := s.store.ListLiveByApp(ctx, appID, ouID, now, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("failed to list sessions by application: %w", err)
	}
	return s.page(ctx, sessions, total, ouID)
}

// getSubjectParticipantByTokenFamily returns the participant of one of the subject's sessions, SSO or direct,
// that holds the token family, or nil when none does.
func (s *service) getSubjectParticipantByTokenFamily(ctx context.Context, subjectID, tokenFamilyID string) (
	*Participant, error) {
	participant, err := s.store.GetSubjectParticipantByTokenFamily(ctx, subjectID, tokenFamilyID)
	if err != nil {
		return nil, fmt.Errorf("failed to get participant by token family: %w", err)
	}
	return participant, nil
}

// ListSessions returns one page of the live sessions of a user (userID), of an agent (agentID) or of an
// application (appID). Exactly one of them must be given.
func (s *service) ListSessions(ctx context.Context, userID, agentID, appID string, limit, offset int) (
	*sessionListResponse, *tidcommon.ServiceError) {
	filters := sessionFilters(userID, agentID, appID)
	if len(filters) != 1 {
		return nil, &ErrorInvalidListFilter
	}
	filter := filters[0]
	ouID, svcErr := s.confinedOU(ctx)
	if svcErr != nil {
		return nil, svcErr
	}

	page, subjects, err := s.listLive(ctx, filter, ouID, time.Now().UTC(), limit, offset)
	if err != nil {
		s.logger.Error(ctx, "Failed to list sessions", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	// A session permission doesn't let the caller read participants, so they are read as the runtime.
	participants := s.participantDisplays(security.WithRuntimeContext(ctx), page.Sessions)
	sessions := make([]sessionResponse, 0, len(page.Sessions))
	for _, sess := range page.Sessions {
		sessions = append(sessions, toSessionResponse(sess, subjects, participants))
	}

	return s.buildListResponse(sessions, page.TotalResults, "/sessions", limit, offset,
		"&"+filter.param+"="+url.QueryEscape(filter.id)), nil
}

// listLive returns one page of the live sessions at now that the filter matches, with their subjects resolved: those
// an application has joined, or those of a subject. A subject filter whose ID names another kind matches none.
func (s *service) listLive(ctx context.Context, filter sessionFilter, ouID *string, now time.Time,
	limit, offset int) (*sessionPage, map[string]subjectDisplay, error) {
	if filter.category == "" {
		page, err := s.listLiveByApp(ctx, filter.id, ouID, now, limit, offset)
		if err != nil {
			return nil, nil, err
		}
		return page, s.subjectDisplays(ctx, page.Sessions), nil
	}
	subject, matches, err := s.filterSubject(ctx, filter)
	if err != nil {
		return nil, nil, err
	}
	if !matches {
		return &sessionPage{Sessions: []sessionDetail{}}, nil, nil
	}
	page, err := s.listLiveBySubject(ctx, filter.id, ouID, now, limit, offset)
	if err != nil {
		return nil, nil, err
	}
	return page, s.filterSubjectDisplays(ctx, subject, len(page.Sessions)), nil
}

// filterSubject reads the subject a userId or agentId filter names, which matches unless it's another kind of
// entity. A subject that no longer exists matches without an entity, so its sessions can still be ended.
func (s *service) filterSubject(ctx context.Context, filter sessionFilter) (*providers.Entity, bool, error) {
	subject, err := s.entities.GetEntityProfile(ctx, filter.id)
	if errors.Is(err, entity.ErrEntityNotFound) {
		return nil, true, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("failed to read the session subject: %w", err)
	}
	return subject, subject.Category == filter.category, nil
}

// ListOwnSessions returns one page of the authenticated caller's own live sessions, with the one behind the
// caller's access token marked as current.
func (s *service) ListOwnSessions(ctx context.Context, limit, offset int) (
	*sessionListResponse, *tidcommon.ServiceError) {
	subject := security.GetSubject(ctx)
	participant, tokenFamilyID, err := s.ownParticipant(ctx, subject)
	if err != nil {
		s.logger.Error(ctx, "Failed to read the caller's session participant", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	if participant == nil {
		return s.buildListResponse([]sessionResponse{}, 0, "/users/me/sessions", limit, offset, ""), nil
	}

	page, err := s.listLiveBySubject(ctx, subject, &participant.OUID, time.Now().UTC(), limit, offset)
	if err != nil {
		s.logger.Error(ctx, "Failed to list own sessions", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	// The caller may not be allowed to read the participants, so they are read as the runtime.
	subjects := s.ownSubjectDisplays(ctx, subject, len(page.Sessions))
	participants := s.participantDisplays(security.WithRuntimeContext(ctx), page.Sessions)
	sessions := make([]sessionResponse, 0, len(page.Sessions))
	for _, sess := range page.Sessions {
		resp := toSessionResponse(sess, subjects, participants)
		isCurrent := isCurrentSession(sess, tokenFamilyID)
		resp.IsCurrent = &isCurrent
		sessions = append(sessions, resp)
	}

	return s.buildListResponse(sessions, page.TotalResults, "/users/me/sessions", limit, offset, ""), nil
}

// RevokeSession ends the session with the given ID and returns it, with what ending it did for each participating
// application. A caller without the system permission ends it only when an application signed in to it under the
// organization unit its token names, and sees only those applications. A session that is gone or out of reach is
// not an error, and none is returned.
func (s *service) RevokeSession(ctx context.Context, sessionID string) (*sessionRevocationResponse,
	*tidcommon.ServiceError) {
	ouID, svcErr := s.confinedOU(ctx)
	if svcErr != nil {
		return nil, svcErr
	}

	ended, err := s.revokeSession(ctx, sessionID, "", ouID)
	if err != nil {
		s.logger.Error(ctx, "Failed to revoke session", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	return s.revocationResponse(ctx, ended, ouID, s.endedSubjectDisplays(ctx, ended)), nil
}

// RevokeSubjectSessions ends the live sessions, SSO and direct, of a user (userID) or an agent (agentID), confined and
// returned as RevokeSession does. Exactly one of them must be given.
func (s *service) RevokeSubjectSessions(ctx context.Context, userID, agentID string) (*sessionRevocationResponse,
	*tidcommon.ServiceError) {
	filters := sessionFilters(userID, agentID, "")
	if len(filters) != 1 {
		return nil, &errorInvalidRevokeFilter
	}
	ouID, svcErr := s.confinedOU(ctx)
	if svcErr != nil {
		return nil, svcErr
	}

	subject, matches, err := s.filterSubject(ctx, filters[0])
	if err != nil {
		s.logger.Error(ctx, "Failed to read the session subject", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	if !matches {
		return &sessionRevocationResponse{Sessions: []sessionResponse{}}, nil
	}
	ended, err := s.revokeBySubject(ctx, filters[0].id, ouID, "")
	if err != nil {
		s.logger.Error(ctx, "Failed to revoke subject sessions", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	return s.revocationResponse(ctx, ended, ouID, s.filterSubjectDisplays(ctx, subject, len(ended))), nil
}

// RevokeOwnSession ends one of the sessions the caller's own list shows and returns it, as that list shows it. Any
// other session is left as it is, without an error, and none is returned.
func (s *service) RevokeOwnSession(ctx context.Context, sessionID string) (*sessionRevocationResponse,
	*tidcommon.ServiceError) {
	subject := security.GetSubject(ctx)
	participant, tokenFamilyID, err := s.ownParticipant(ctx, subject)
	if err != nil {
		s.logger.Error(ctx, "Failed to read the caller's session participant", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	if participant == nil {
		return &sessionRevocationResponse{Sessions: []sessionResponse{}}, nil
	}

	ended, err := s.revokeSession(ctx, sessionID, subject, &participant.OUID)
	if err != nil {
		s.logger.Error(ctx, "Failed to revoke own session", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	return s.ownRevocationResponse(ctx, ended, participant.OUID, tokenFamilyID), nil
}

// RevokeOwnSessions ends every session the caller's own list shows, or with excludeCurrent every one but the
// session the caller's access token was issued in, and returns them as RevokeOwnSession does.
func (s *service) RevokeOwnSessions(ctx context.Context, excludeCurrent bool) (*sessionRevocationResponse,
	*tidcommon.ServiceError) {
	subject := security.GetSubject(ctx)
	participant, tokenFamilyID, err := s.ownParticipant(ctx, subject)
	if err != nil {
		s.logger.Error(ctx, "Failed to read the caller's session participant", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	if participant == nil {
		if excludeCurrent {
			return nil, &ErrorCurrentSessionUnknown
		}
		return &sessionRevocationResponse{Sessions: []sessionResponse{}}, nil
	}

	keepSessionID := ""
	if excludeCurrent {
		keepSessionID = participant.SessionID
	}
	ended, err := s.revokeBySubject(ctx, subject, &participant.OUID, keepSessionID)
	if err != nil {
		s.logger.Error(ctx, "Failed to revoke own sessions", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	return s.ownRevocationResponse(ctx, ended, participant.OUID, tokenFamilyID), nil
}

// confinedOU returns the organization unit an administrator's session request is confined to: nil when it
// holds the system permission, which reaches every unit, or else the unit its token names. The security
// middleware refuses a caller whose token names no unit, so that is reported as unauthorized.
func (s *service) confinedOU(ctx context.Context) (*string, *tidcommon.ServiceError) {
	if security.HasSystemPermission(security.GetPermissions(ctx)) {
		return nil, nil
	}
	ouID := security.GetOUID(ctx)
	if ouID == "" {
		return nil, &tidcommon.ErrorUnauthorized
	}
	return &ouID, nil
}

// ownParticipant returns the participant whose token family the caller's access token carries, and that token
// family. The caller sees only the sessions with an application signed in under the organization unit this
// participant signed in under, and only those applications, so an application in one unit can't see or end
// the user's sign-ins in another. The unit is read from the participant, not from the token's claims, which
// the application's token configuration decides. A token that no participant holds, such as one from a sign-in
// that recorded no session, gets a nil participant and sees no session.
func (s *service) ownParticipant(ctx context.Context, subject string) (*Participant, string, error) {
	tokenFamilyID, _ := security.GetAttribute(ctx, oauth2const.ClaimTokenFamilyID).(string)
	if tokenFamilyID == "" {
		return nil, "", nil
	}
	participant, err := s.getSubjectParticipantByTokenFamily(ctx, subject, tokenFamilyID)
	if err != nil {
		return nil, "", err
	}
	return participant, tokenFamilyID, nil
}

// revokeSession ends the live session with the given ID, SSO or direct, as Terminate does, and returns it if this
// call ended it. Live is as the listing decides it, within the stored deadlines, so a listed session can be revoked. A
// non-empty ownerSubjectID must own it, and a non-nil ouID must have an application signed in to it, though the
// whole session ends. Any other session is left as it is.
func (s *service) revokeSession(ctx context.Context, sessionID, ownerSubjectID string, ouID *string) (
	[]endedSession, error) {
	sess, err := s.store.GetByID(ctx, sessionID)
	if err != nil {
		return nil, fmt.Errorf("failed to load session for revocation: %w", err)
	}
	now := time.Now().UTC()
	if sess == nil || !sess.live(now) || (ownerSubjectID != "" && sess.SubjectID != ownerSubjectID) {
		return nil, nil
	}
	ended, err := s.terminateSessions(ctx, []Session{*sess}, ouID, TerminationReasonSessionRevocation, false)
	if err != nil {
		return nil, fmt.Errorf("failed to revoke session: %w", err)
	}
	s.logger.Debug(ctx, "Revoked session")
	return ended, nil
}

// revokeBySubject ends the subject's live sessions, SSO and direct, as Terminate does, live as revokeSession decides
// it, except keepSessionID when it is not empty, and returns the sessions this call ended. A non-nil ouID ends only
// those with an application signed in under it. Unlike TerminateBySubject it revokes only the sessions' grants,
// not every token the subject holds.
func (s *service) revokeBySubject(ctx context.Context, subjectID string, ouID *string, keepSessionID string) (
	[]endedSession, error) {
	sessions, err := s.store.ListAllLiveBySubject(ctx, subjectID, time.Now().UTC())
	if err != nil {
		return nil, fmt.Errorf("failed to list sessions by subject: %w", err)
	}

	sessions = slices.DeleteFunc(sessions, func(sess Session) bool {
		return sess.SessionID == keepSessionID
	})
	if len(sessions) == 0 {
		return nil, nil
	}

	ended, err := s.terminateSessions(ctx, sessions, ouID, TerminationReasonSessionRevocation, true)
	if err != nil {
		return nil, fmt.Errorf("failed to revoke subject sessions: %w", err)
	}
	s.logger.Debug(ctx, "Revoked sessions for subject", log.Int("sessionCount", len(ended)))
	return ended, nil
}

// revocationResponse builds the body of a revocation from the sessions it ended, with their subjects resolved. A
// non-nil ouID shows only the participants signed in under that organization unit, as the listing does.
func (s *service) revocationResponse(ctx context.Context, ended []endedSession, ouID *string,
	subjects map[string]subjectDisplay) *sessionRevocationResponse {
	shown := make([]endedSession, 0, len(ended))
	details := make([]sessionDetail, 0, len(ended))
	for _, result := range ended {
		if ouID != nil {
			result.Participants = slices.DeleteFunc(slices.Clone(result.Participants),
				func(p Participant) bool { return p.OUID != *ouID })
		}
		shown = append(shown, result)
		details = append(details, result.sessionDetail)
	}

	// The caller may not be allowed to read participants, so they are read as the runtime, as in the listing.
	participants := s.participantDisplays(security.WithRuntimeContext(ctx), details)
	sessions := make([]sessionResponse, 0, len(shown))
	for _, result := range shown {
		sessions = append(sessions, toRevokedSessionResponse(result, subjects, participants))
	}
	return &sessionRevocationResponse{Sessions: sessions}
}

// ownRevocationResponse builds the body of a revocation of the caller's own sessions as the caller's list shows
// them: only the participants signed in under the caller's organization unit, no display names, and the session
// the caller's access token was issued in marked as current.
func (s *service) ownRevocationResponse(ctx context.Context, ended []endedSession, ouID,
	tokenFamilyID string) *sessionRevocationResponse {
	resp := s.revocationResponse(ctx, ended, &ouID, s.ownSubjectDisplays(ctx, security.GetSubject(ctx), len(ended)))
	for i := range resp.Sessions {
		isCurrent := isCurrentSession(ended[i].sessionDetail, tokenFamilyID)
		resp.Sessions[i].IsCurrent = &isCurrent
	}
	return resp
}

// subjectDisplays resolves the type and display name of each distinct user or agent across the sessions in one read.
// A subject that can't be found, or a failed read, leaves both out.
func (s *service) subjectDisplays(ctx context.Context, sessions []sessionDetail) map[string]subjectDisplay {
	seen := make(map[string]bool, len(sessions))
	subjectIDs := make([]string, 0, len(sessions))
	for _, sess := range sessions {
		if !seen[sess.SubjectID] {
			seen[sess.SubjectID] = true
			subjectIDs = append(subjectIDs, sess.SubjectID)
		}
	}
	if len(subjectIDs) == 0 {
		return nil
	}
	subjects, err := s.entities.GetEntitiesByIDs(ctx, subjectIDs)
	if err != nil {
		s.logger.Warn(ctx, "Failed to read the session subjects for their types and display names", log.Error(err))
		return nil
	}
	return s.resolveSubjectDisplays(ctx, subjects, true)
}

// endedSubjectDisplays resolves the subjects of the sessions a revocation ended, as subjectDisplays does.
func (s *service) endedSubjectDisplays(ctx context.Context, ended []endedSession) map[string]subjectDisplay {
	details := make([]sessionDetail, 0, len(ended))
	for _, result := range ended {
		details = append(details, result.sessionDetail)
	}
	return s.subjectDisplays(ctx, details)
}

// ownSubjectDisplays resolves the type of the caller, the subject of every session of its own, without its name, once
// there are sessions to show. A caller that can't be read gets none.
func (s *service) ownSubjectDisplays(ctx context.Context, subjectID string, sessions int) map[string]subjectDisplay {
	if sessions == 0 {
		return nil
	}
	subject, err := s.entities.GetEntityProfile(ctx, subjectID)
	if err != nil {
		if !errors.Is(err, entity.ErrEntityNotFound) {
			s.logger.Warn(ctx, "Failed to read the caller for their type", log.Error(err))
		}
		return nil
	}
	return s.resolveSubjectDisplays(ctx, []providers.Entity{*subject}, false)
}

// filterSubjectDisplays resolves the type and display name of the subject a filter read, without reading it again,
// once it has sessions to show. A subject that no longer exists has none.
func (s *service) filterSubjectDisplays(ctx context.Context, subject *providers.Entity,
	sessions int) map[string]subjectDisplay {
	if subject == nil || sessions == 0 {
		return nil
	}
	return s.resolveSubjectDisplays(ctx, []providers.Entity{*subject}, true)
}

// resolveSubjectDisplays gives each user or agent among the subjects its type and, withNames, its display name.
func (s *service) resolveSubjectDisplays(ctx context.Context, subjects []providers.Entity,
	withNames bool) map[string]subjectDisplay {
	var names map[string]string
	if withNames {
		names = entitytype.ResolveEntityDisplays(ctx, subjects, s.entityTypes, s.logger)
	}
	displays := make(map[string]subjectDisplay, len(subjects))
	for _, subject := range subjects {
		if subject.Category == providers.EntityCategoryUser || subject.Category == providers.EntityCategoryAgent {
			displays[subject.ID] = subjectDisplay{category: subject.Category, name: names[subject.ID]}
		}
	}
	return displays
}

// participantDisplays resolves each participant's category, name and logo, reading them all in one entity read.
func (s *service) participantDisplays(ctx context.Context, sessions []sessionDetail) map[string]participantDisplay {
	var ids []string
	seen := make(map[string]bool)
	for _, sess := range sessions {
		for _, p := range sess.Participants {
			if !seen[p.AppID] {
				seen[p.AppID] = true
				ids = append(ids, p.AppID)
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	entities, err := s.entities.GetEntitiesByIDs(ctx, ids)
	if err != nil {
		s.logger.Warn(ctx, "Failed to read the session participants for their display names", log.Error(err))
		return nil
	}
	displays := make(map[string]participantDisplay, len(entities))
	var agents []providers.Entity
	for _, e := range entities {
		switch e.Category {
		case providers.EntityCategoryApp:
			displays[e.ID] = s.appDisplay(ctx, e.ID)
		case providers.EntityCategoryAgent:
			agents = append(agents, e)
		}
	}
	maps.Copy(displays, s.agentDisplays(ctx, agents))
	return displays
}

// appDisplay resolves an application's name and logo, which a failed read leaves out.
func (s *service) appDisplay(ctx context.Context, appID string) participantDisplay {
	a, svcErr := s.apps.GetApplication(ctx, appID)
	if svcErr != nil || a == nil {
		return participantDisplay{category: providers.EntityCategoryApp}
	}
	return participantDisplay{category: providers.EntityCategoryApp, name: a.Name, logoURL: a.LogoURL}
}

// agentDisplays names each agent by its type's display attribute, with the logo its inbound client holds.
func (s *service) agentDisplays(ctx context.Context, agents []providers.Entity) map[string]participantDisplay {
	if len(agents) == 0 {
		return nil
	}
	names := entitytype.ResolveEntityDisplays(ctx, agents, s.entityTypes, s.logger)
	displays := make(map[string]participantDisplay, len(agents))
	for _, agent := range agents {
		displays[agent.ID] = participantDisplay{
			category: providers.EntityCategoryAgent,
			name:     names[agent.ID],
			logoURL:  s.agentLogoURL(ctx, agent.ID),
		}
	}
	return displays
}

// agentLogoURL returns the logo the agent's inbound client holds, or "" when it holds none or can't be read.
func (s *service) agentLogoURL(ctx context.Context, agentID string) string {
	client, svcErr := s.actors.GetInboundClientByID(ctx, agentID)
	if svcErr != nil || client == nil {
		return ""
	}
	logoURL, _ := client.Properties[serverconst.LogoURLPropertyName].(string)
	return logoURL
}

// isCurrentSession reports whether the session issued the caller's access token: one of its participants
// holds the token's family.
func isCurrentSession(sess sessionDetail, tokenFamilyID string) bool {
	for _, p := range sess.Participants {
		if p.TokenFamilyID == tokenFamilyID {
			return true
		}
	}
	return false
}

// buildListResponse assembles the paginated list body. basePath is the route the pagination links point
// back to, and extraQuery carries the list filter into them.
func (s *service) buildListResponse(sessions []sessionResponse, total int, basePath string, limit, offset int,
	extraQuery string) *sessionListResponse {
	return &sessionListResponse{
		TotalResults: total,
		StartIndex:   offset + 1,
		Count:        len(sessions),
		Sessions:     sessions,
		Links:        sysutils.BuildPaginationLinks(basePath, limit, offset, total, extraQuery),
	}
}

// revokeFamilies revokes each participant's token family, so signing out drops all of the login's
// grants. It is a no-op when no revoker is wired; the revoker skips an empty tfid.
func (s *service) revokeFamilies(ctx context.Context, participants []Participant) error {
	if s.criteriaRevoker == nil {
		return nil
	}
	for _, p := range participants {
		if err := s.criteriaRevoker.RevokeTokenFamily(ctx, p.TokenFamilyID); err != nil {
			return err
		}
	}
	return nil
}

// participantsBySession reads the participants of the sessions in one query, grouped by session id.
func (s *service) participantsBySession(ctx context.Context, sessions []Session) (
	map[string][]Participant, error) {
	sessionIDs := make([]string, 0, len(sessions))
	for _, sess := range sessions {
		sessionIDs = append(sessionIDs, sess.SessionID)
	}
	participants, err := s.store.ListBySessionIDs(ctx, sessionIDs)
	if err != nil {
		return nil, err
	}

	grouped := make(map[string][]Participant, len(sessions))
	for _, p := range participants {
		grouped[p.SessionID] = append(grouped[p.SessionID], p)
	}
	return grouped, nil
}

// deleteSession deletes the session row with its checkpoint contexts and participants. It reports whether this
// call removed the row, and returns the participants it deleted.
func (s *service) deleteSession(ctx context.Context, sessionID string) (bool, []Participant, error) {
	removed, err := s.store.DeleteSession(ctx, sessionID)
	if err != nil {
		return false, nil, err
	}
	if err := s.store.Delete(ctx, sessionID); err != nil {
		return false, nil, err
	}
	participants, err := s.store.DeleteBySessionID(ctx, sessionID)
	if err != nil {
		return false, nil, err
	}
	return removed, participants, nil
}

// page attaches the participants to a page of sessions, reading them for the whole page in one query. A
// non-nil ouID keeps only the participants signed in under that organization unit.
func (s *service) page(ctx context.Context, sessions []Session, total int, ouID *string) (*sessionPage, error) {
	sessionIDs := make([]string, 0, len(sessions))
	for _, sess := range sessions {
		sessionIDs = append(sessionIDs, sess.SessionID)
	}
	participants, err := s.store.ListBySessionIDs(ctx, sessionIDs)
	if err != nil {
		return nil, fmt.Errorf("failed to list session participants: %w", err)
	}
	bySession := make(map[string][]Participant, len(sessions))
	for _, p := range participants {
		if ouID != nil && p.OUID != *ouID {
			continue
		}
		bySession[p.SessionID] = append(bySession[p.SessionID], p)
	}

	details := make([]sessionDetail, 0, len(sessions))
	for _, sess := range sessions {
		details = append(details, sessionDetail{Session: sess, Participants: bySession[sess.SessionID]})
	}
	return &sessionPage{Sessions: details, TotalResults: total}, nil
}

// existingSession returns the session already backing this execution: the one referenced by the
// shared handle hint, else the one recorded against this flow execution id. Returns (nil, nil) when
// none exists yet.
func (s *service) existingSession(ctx context.Context, handleHint, executionID string) (*Session, error) {
	if handleHint != "" {
		return s.store.GetByHandle(ctx, handleHint)
	}
	return s.store.GetByExecutionID(ctx, executionID)
}

// establishSession mints and inserts a new session for this flow execution. The insert is idempotent
// on the flow execution id, so under concurrency it re-reads and returns whichever session won the
// race; the returned bool is true only when this call minted the winner.
func (s *service) establishSession(ctx context.Context, in SaveCheckpointInput) (*Session, bool, error) {
	sessionID, err := sysutils.GenerateUUIDv7()
	if err != nil {
		return nil, false, fmt.Errorf("failed to generate session id: %w", err)
	}
	handle, err := cryptolib.GenerateSecureToken()
	if err != nil {
		return nil, false, fmt.Errorf("failed to generate session handle: %w", err)
	}

	newSession := s.newSession(ctx, TypeSSO, sessionID, in.SubjectID, in.FlowID, in.FlowVersion, in.ClientInfo,
		time.Now().UTC())
	newSession.FlowExecutionID = in.ExecutionID
	newSession.HandleID = handle
	inserted, err := s.store.Create(ctx, newSession)
	if err != nil {
		return nil, false, err
	}
	// This call's own row needs no read back, so a failed read can't leave a session it stored unaudited.
	if inserted {
		s.logger.Debug(ctx, "Established SSO session", log.String("flowID", in.FlowID))
		return &newSession, true, nil
	}

	// The insert is a no-op when a concurrent join already established this execution's session: read that one.
	established, err := s.store.GetByExecutionID(ctx, in.ExecutionID)
	if err != nil {
		return nil, false, err
	}
	if established == nil {
		return nil, false, fmt.Errorf("session establishment did not persist for execution %q", in.ExecutionID)
	}
	return established, false, nil
}

// belongsToAnother reports whether the session is another subject's than the one who authenticated, and logs it.
func (s *service) belongsToAnother(ctx context.Context, sess *Session, subjectID string) bool {
	if sess.SubjectID == subjectID {
		return false
	}
	s.logger.Warn(ctx, "Authenticated subject differs from the SSO session subject; not attaching checkpoint")
	return true
}

// newSession builds an active session of the given type, created at now under the timeouts in effect.
func (s *service) newSession(ctx context.Context, sessionType Type, sessionID, subjectID, flowID string,
	flowVersion int, client ClientInfo, now time.Time) Session {
	timeouts := s.timeouts.current(ctx)
	return Session{
		SessionID:       sessionID,
		Type:            sessionType,
		SubjectID:       subjectID,
		FlowID:          flowID,
		FlowVersion:     flowVersion,
		AuthenticatedAt: now,
		CreatedAt:       now,
		LastActiveAt:    now,
		// The idle deadline slides on each activity refresh; the absolute deadline is fixed here and
		// caps the session's total lifetime. The resolver rejects a session past either deadline.
		IdleExpiresAt:     now.Add(timeouts.Idle),
		AbsoluteExpiresAt: now.Add(timeouts.Absolute),
		Properties: SessionProperties{
			UserAgent:    client.UserAgent,
			CreationIP:   client.IP,
			LastActiveIP: client.IP,
		},
		State:   StateActive,
		Version: 1,
	}
}

// recordParticipant records the application as a participant of the session and returns the token family id it
// holds. With no application id it records nothing and returns p.TokenFamilyID.
func (s *service) recordParticipant(ctx context.Context, p Participant) (string, error) {
	if p.AppID == "" {
		return p.TokenFamilyID, nil
	}
	return s.store.Record(ctx, p)
}

// recordLiveParticipant records the participant as recordParticipant does, in a transaction that first locks the
// session row, so a termination either deletes the participant with the session or has already ended it, which
// returns errSessionEnded.
func (s *service) recordLiveParticipant(ctx context.Context, p Participant) (string, error) {
	if p.AppID == "" {
		return p.TokenFamilyID, nil
	}
	timeouts := s.timeouts.current(ctx)
	var held string
	err := s.transactioner.Transact(ctx, func(txCtx context.Context) error {
		if err := s.lockSession(txCtx, p.SessionID, timeouts); err != nil {
			return err
		}
		var recordErr error
		held, recordErr = s.store.Record(txCtx, p)
		return recordErr
	})
	return held, err
}

// lockSession locks the session row for the rest of the transaction ctx carries, and returns errSessionEnded when the
// session is gone, or expired by the time the lock is held, since the lock can wait for another writer's.
func (s *service) lockSession(ctx context.Context, sessionID string, timeouts resolvedTimeouts) error {
	sess, err := s.store.LockSession(ctx, sessionID)
	if err != nil {
		return err
	}
	if sess == nil || endedByExpiry(*sess, timeouts, time.Now().UTC()) {
		return errSessionEnded
	}
	return nil
}

// revokesFamilies reports whether revoking a participant's token family stops its tokens: a revoker is wired and
// OAuth refuses a revoked family's tokens.
func (s *service) revokesFamilies() bool {
	return s.criteriaRevoker != nil && s.familiesEnforced
}

// auditCreation publishes a session that its subject's sign-in created, with the subject as who created it and the
// application it signed in to. A subject that is neither a user nor an agent is left out, and the request names who
// acted.
func (s *service) auditCreation(ctx context.Context, sess Session, subjectCategory providers.EntityCategory,
	participant Participant) {
	details := map[string]string{audit.DetailSessionType: string(sess.Type)}
	addParticipantDetails(details, participant)
	payload := sessionPayload(ctx, sess.SessionID, audit.ActionCreate, details)
	if subjectCategory == providers.EntityCategoryUser || subjectCategory == providers.EntityCategoryAgent {
		subject := audit.PrincipalRef(ctx, string(subjectCategory), sess.SubjectID)
		payload = payload.WithActor(audit.Actor{Type: audit.ActorType(subject.Type), ID: subject.ID}).
			WithSubject(subject)
	}
	eventbus.TryPublish(ctx, s.bus, eventbus.NewEvent(ctx, audit.EventSessionCreate).With(payload))
}

// auditTermination publishes the end of a session: one event for each participant the termination removed, with
// what ending the session did to its grants, or one event when it removed none. A zero actor is who the request
// names.
func (s *service) auditTermination(ctx context.Context, sessionID string, participants []Participant,
	reason TerminationReason, actor audit.Actor) {
	if len(participants) == 0 {
		s.publishSessionEvent(ctx, audit.EventSessionTerminate, audit.ActionTerminate, sessionID, reason, nil, actor)
		return
	}
	for i := range participants {
		s.publishSessionEvent(ctx, audit.EventSessionTerminate, audit.ActionTerminate, sessionID, reason,
			&participants[i], actor)
	}
}

// auditRemoval publishes each participant taken off a session that continues, or ends without it, with what removing
// it did to its grants. A zero actor is who the request names.
func (s *service) auditRemoval(ctx context.Context, participants []Participant, reason TerminationReason,
	actor audit.Actor) {
	for i := range participants {
		s.publishSessionEvent(ctx, audit.EventSessionParticipantRemove, audit.ActionRemove,
			participants[i].SessionID, reason, &participants[i], actor)
	}
}

// announceTermination audits a session that ended, with the participants its delete returned, and announces it to the
// listeners, which ask each application to sign the subject out. A zero actor is who the request names.
func (s *service) announceTermination(ctx context.Context, ended TerminatedSession, actor audit.Actor) {
	s.auditTermination(ctx, ended.SessionID, ended.Participants, ended.Reason, actor)
	s.terminationTopic.Notify(ctx, ended)
}

// publishSessionEvent publishes one audit event about the session: what triggered it and, for a participant, what it
// did to the participant's grants. A zero actor is who the request names.
func (s *service) publishSessionEvent(ctx context.Context, name string, action audit.Action, sessionID string,
	reason TerminationReason, participant *Participant, actor audit.Actor) {
	details := map[string]string{audit.DetailTrigger: string(reason)}
	if participant != nil {
		addParticipantDetails(details, *participant)
		details[audit.DetailCredentials] = string(credentialsOf(*participant, s.revokesFamilies()))
	}
	payload := sessionPayload(ctx, sessionID, action, details)
	if actor.Type != "" {
		payload = payload.WithActor(actor)
	}
	eventbus.TryPublish(ctx, s.bus, eventbus.NewEvent(ctx, name).With(payload))
}

// settleTokenFamily returns the token family the grant carries: the held one, or p.TokenFamilyID in place of a
// revoked one. It runs after the commit, since a failed read aborts a PostgreSQL transaction. A participant that a
// revocation removed since it joined joins again with p.TokenFamilyID, while the session lasts. A failed check or
// write keeps the held family, which the code exchange refuses if it is revoked.
func (s *service) settleTokenFamily(ctx context.Context, p Participant, held string) string {
	if held == p.TokenFamilyID || p.TokenFamilyID == "" || s.criteriaRevoker == nil {
		return held
	}
	revoked, err := s.criteriaRevoker.IsTokenFamilyRevoked(ctx, held)
	if err != nil {
		s.logger.Warn(ctx, "Failed to check the session participant's token family; keeping it", log.Error(err))
		return held
	}
	if !revoked {
		return held
	}
	replaced, err := s.store.ReplaceTokenFamily(ctx, p, held)
	if err == nil && replaced == "" {
		replaced, err = s.recordLiveParticipant(ctx, p)
	}
	if err != nil {
		s.logger.Warn(ctx, "Failed to replace the session participant's token family; keeping it", log.Error(err))
		return held
	}
	return replaced
}

// activeIP returns the IP to record as the session's last-active IP: the requesting client's, or the
// one already recorded when the request carried none, so a request without an IP never erases a known
// address.
func (s *service) activeIP(client ClientInfo, sess *Session) string {
	if client.IP != "" {
		return client.IP
	}
	return sess.Properties.LastActiveIP
}
