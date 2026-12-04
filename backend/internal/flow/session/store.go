// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/thunder-id/thunderid/internal/system/database/model"
	"github.com/thunder-id/thunderid/internal/system/database/provider"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
)

// store is the single runtime-persistent-DB-backed persistence implementation for SSO sessions. It satisfies
// the sessionStore interface — session rows, per-checkpoint contexts, and participants all back onto
// the same runtime persistent datasource, so they share one struct rather than duplicating the provider and
// deployment id across parallel stores.
type store struct {
	dbProvider   provider.DBProviderInterface
	deploymentID string
}

// newStore creates the session store backed by the given runtime persistent DB provider. It returns the
// concrete type so Initialize can hand the one instance to each of the store interfaces the service
// depends on.
func newStore(dbProvider provider.DBProviderInterface, deploymentID string) *store {
	return &store{
		dbProvider:   dbProvider,
		deploymentID: deploymentID,
	}
}

// Create persists a new session.
func (st *store) Create(ctx context.Context, s Session) error {
	properties, encodeErr := marshalProperties(s.Properties)
	if encodeErr != nil {
		return encodeErr
	}
	return withRuntimePersistentDBClient(st.dbProvider, func(dbClient provider.DBClientInterface) error {
		_, err := dbClient.ExecuteContext(ctx, queryCreateSession,
			s.SessionID, string(s.Type), s.SubjectID, s.FlowID, s.FlowVersion,
			nullableString(s.FlowExecutionID), nullableString(s.HandleID),
			s.AuthenticatedAt, s.CreatedAt, s.LastActiveAt,
			nullableTime(s.IdleExpiresAt), nullableTime(s.AbsoluteExpiresAt),
			properties,
			string(s.State), s.Version, st.deploymentID)
		if err != nil {
			return fmt.Errorf("failed to create session: %w", err)
		}
		return nil
	})
}

// GetByHandle fetches a session by its opaque handle ID.
func (st *store) GetByHandle(ctx context.Context, handleID string) (*Session, error) {
	return st.getSingle(ctx, queryGetSessionByHandle, handleID)
}

// GetByExecutionID fetches the session established by the given flow execution.
func (st *store) GetByExecutionID(ctx context.Context, flowExecutionID string) (*Session, error) {
	return st.getSingle(ctx, queryGetSessionByExecutionID, flowExecutionID)
}

// GetByID fetches a session by its id.
func (st *store) GetByID(ctx context.Context, sessionID string) (*Session, error) {
	return st.getSingle(ctx, queryGetSessionByID, sessionID)
}

// ListBySubject returns every session owned by the subject.
func (st *store) ListBySubject(ctx context.Context, subjectID string) ([]Session, error) {
	return st.querySessions(ctx, "sessions by subject", queryListSessionsBySubject, subjectID, st.deploymentID)
}

// getSingle runs a single-key lookup query and maps the at-most-one row into a Session, returning
// (nil, nil) when no row matches.
func (st *store) getSingle(ctx context.Context, query model.DBQuery, key string) (*Session, error) {
	var result *Session

	err := withRuntimePersistentDBClient(st.dbProvider, func(dbClient provider.DBClientInterface) error {
		results, err := dbClient.QueryContext(ctx, query, key, st.deploymentID)
		if err != nil {
			return fmt.Errorf("failed to execute query: %w", err)
		}
		if len(results) == 0 {
			return nil
		}
		if len(results) != 1 {
			return fmt.Errorf("unexpected number of results: %d", len(results))
		}

		s, buildErr := buildSessionFromRow(results[0])
		if buildErr != nil {
			return buildErr
		}
		result = s
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// Update writes the mutable fields of an existing session under an optimistic-lock guard. It
// touches only SESSION — never the auth context — so an activity touch stays lean.
func (st *store) Update(ctx context.Context, s *Session) error {
	properties, encodeErr := marshalProperties(s.Properties)
	if encodeErr != nil {
		return encodeErr
	}
	return withRuntimePersistentDBClient(st.dbProvider, func(dbClient provider.DBClientInterface) error {
		rowsAffected, err := dbClient.ExecuteContext(ctx, queryUpdateSession,
			s.FlowVersion, s.HandleID,
			s.LastActiveAt, properties,
			nullableTime(s.IdleExpiresAt), nullableTime(s.AbsoluteExpiresAt), string(s.State),
			s.SessionID, st.deploymentID, s.Version)
		if err != nil {
			return fmt.Errorf("failed to update session: %w", err)
		}
		if rowsAffected == 0 {
			return errVersionConflict
		}
		s.Version++
		return nil
	})
}

// TouchAuthenticatedAt records that the subject authenticated again inside an existing session, and the
// session's properties with the IP it authenticated from, sliding the idle deadline along with it. Unlike
// Update it carries no version guard: the write records an authentication that already happened, so a
// concurrent liveness slide must not cause it to be dropped.
func (st *store) TouchAuthenticatedAt(ctx context.Context, sessionID string, authenticatedAt,
	idleExpiresAt time.Time, properties SessionProperties) error {
	encoded, encodeErr := marshalProperties(properties)
	if encodeErr != nil {
		return encodeErr
	}
	return withRuntimePersistentDBClient(st.dbProvider, func(dbClient provider.DBClientInterface) error {
		_, err := dbClient.ExecuteContext(ctx, queryTouchAuthenticatedAt,
			authenticatedAt, authenticatedAt, encoded, nullableTime(idleExpiresAt),
			sessionID, st.deploymentID)
		if err != nil {
			return fmt.Errorf("failed to refresh session authentication time: %w", err)
		}
		return nil
	})
}

// SlideIdleDeadline implements sessionStore.
func (st *store) SlideIdleDeadline(ctx context.Context, sessionID string, slide idleSlide) error {
	return withRuntimePersistentDBClient(st.dbProvider, func(dbClient provider.DBClientInterface) error {
		_, err := dbClient.ExecuteContext(ctx, querySlideIdleDeadline,
			slide.now, nullableTime(slide.idleExpiresAt), sessionID, string(StateActive), slide.refreshedBefore,
			slide.activeAfter, slide.createdAfter, st.deploymentID)
		if err != nil {
			return fmt.Errorf("failed to slide session idle deadline: %w", err)
		}
		return nil
	})
}

// CreateContext persists the session context. It rejects payloads exceeding MaxSessionContextBytes.
func (st *store) CreateContext(ctx context.Context, c SessionContext) error {
	payload, err := c.serializePayload()
	if err != nil {
		return err
	}
	if len(payload) > MaxSessionContextBytes {
		return errSessionContextTooLarge
	}

	return withRuntimePersistentDBClient(st.dbProvider, func(dbClient provider.DBClientInterface) error {
		_, execErr := dbClient.ExecuteContext(ctx, queryCreateSessionContext,
			c.SessionID, st.deploymentID, c.CheckpointID, payload, c.ContextVersion)
		if execErr != nil {
			return fmt.Errorf("failed to create session context: %w", execErr)
		}
		return nil
	})
}

// GetByCheckpoint fetches one checkpoint's session context.
func (st *store) GetByCheckpoint(ctx context.Context, sessionID,
	checkpointID string) (*SessionContext, error) {
	var result *SessionContext

	err := withRuntimePersistentDBClient(st.dbProvider, func(dbClient provider.DBClientInterface) error {
		results, queryErr := dbClient.QueryContext(ctx, queryGetSessionContextByCheckpoint,
			sessionID, st.deploymentID, checkpointID)
		if queryErr != nil {
			return fmt.Errorf("failed to execute query: %w", queryErr)
		}
		if len(results) == 0 {
			return nil
		}
		if len(results) != 1 {
			return fmt.Errorf("unexpected number of results: %d", len(results))
		}

		c, buildErr := st.buildSessionContextFromRow(results[0])
		if buildErr != nil {
			return buildErr
		}
		result = c
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// Delete removes a session's session context.
func (st *store) Delete(ctx context.Context, sessionID string) error {
	return withRuntimePersistentDBClient(st.dbProvider, func(dbClient provider.DBClientInterface) error {
		_, err := dbClient.ExecuteContext(ctx, queryDeleteSessionContext, sessionID, st.deploymentID)
		if err != nil {
			return fmt.Errorf("failed to delete session context: %w", err)
		}
		return nil
	})
}

// DeleteSession removes the session row itself and reports whether a row was removed.
func (st *store) DeleteSession(ctx context.Context, sessionID string) (bool, error) {
	var removed bool
	err := withRuntimePersistentDBClient(st.dbProvider, func(dbClient provider.DBClientInterface) error {
		affected, err := dbClient.ExecuteContext(ctx, queryDeleteSession, sessionID, st.deploymentID)
		if err != nil {
			return fmt.Errorf("failed to delete session: %w", err)
		}
		removed = affected > 0
		return nil
	})
	return removed, err
}

// buildSessionContextFromRow parses a result row into an SessionContext.
func (st *store) buildSessionContextFromRow(row map[string]interface{}) (*SessionContext, error) {
	sessionID, err := parseString(row["session_id"], "session_id")
	if err != nil {
		return nil, err
	}
	checkpointID, err := parseString(row["checkpoint_id"], "checkpoint_id")
	if err != nil {
		return nil, err
	}
	contextVersion, err := parseInt(row["context_version"], "context_version")
	if err != nil {
		return nil, err
	}
	payload, err := parseSessionContextPayload(parseNullableString(row["context"]))
	if err != nil {
		return nil, err
	}

	return &SessionContext{
		SessionID:      sessionID,
		CheckpointID:   checkpointID,
		RuntimeData:    payload.RuntimeData,
		AuthUser:       payload.AuthUser,
		CompletedSteps: payload.CompletedSteps,
		ContextVersion: contextVersion,
	}, nil
}

// Record upserts a participant and returns the token family id it holds.
func (st *store) Record(ctx context.Context, p Participant) (string, error) {
	var tokenFamilyID string
	err := withRuntimePersistentDBClient(st.dbProvider, func(dbClient provider.DBClientInterface) error {
		results, err := dbClient.QueryContext(ctx, queryUpsertParticipant,
			p.SessionID, st.deploymentID, p.AppID, p.OUID, p.FirstJoinedAt, p.LastActiveAt, p.TokenFamilyID)
		if err != nil {
			return fmt.Errorf("failed to record session participant: %w", err)
		}
		if len(results) != 1 {
			return fmt.Errorf("unexpected number of results: %d", len(results))
		}
		tokenFamilyID = parseNullableString(results[0]["tfid"])
		return nil
	})
	return tokenFamilyID, err
}

// ReplaceTokenFamily moves the participant from currentTokenFamilyID to p.TokenFamilyID.
func (st *store) ReplaceTokenFamily(ctx context.Context, p Participant, currentTokenFamilyID string) (
	string, error) {
	var tokenFamilyID string
	err := withRuntimePersistentDBClient(st.dbProvider, func(dbClient provider.DBClientInterface) error {
		results, err := dbClient.QueryContext(ctx, queryReplaceParticipantTokenFamily,
			currentTokenFamilyID, p.TokenFamilyID, p.SessionID, p.AppID, p.OUID, st.deploymentID)
		if err != nil {
			return fmt.Errorf("failed to replace session participant token family: %w", err)
		}
		if len(results) != 1 {
			return fmt.Errorf("unexpected number of results: %d", len(results))
		}
		tokenFamilyID = parseNullableString(results[0]["tfid"])
		return nil
	})
	return tokenFamilyID, err
}

// ListBySessionID returns the participants of a session, oldest first.
func (st *store) ListBySessionID(ctx context.Context, sessionID string) ([]Participant, error) {
	var result []Participant

	err := withRuntimePersistentDBClient(st.dbProvider, func(dbClient provider.DBClientInterface) error {
		results, queryErr := dbClient.QueryContext(ctx, queryListParticipantsBySessionID, sessionID, st.deploymentID)
		if queryErr != nil {
			return fmt.Errorf("failed to execute query: %w", queryErr)
		}
		for _, row := range results {
			p, buildErr := buildParticipantFromRow(row)
			if buildErr != nil {
				return buildErr
			}
			result = append(result, p)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// ListBySessionIDs returns the participants of all the given sessions, each session's participants
// oldest first. Ids are queried in chunks to stay under the bind-parameter limit.
func (st *store) ListBySessionIDs(ctx context.Context, sessionIDs []string) ([]Participant, error) {
	if len(sessionIDs) == 0 {
		return nil, nil
	}
	var result []Participant

	err := withRuntimePersistentDBClient(st.dbProvider, func(dbClient provider.DBClientInterface) error {
		for start := 0; start < len(sessionIDs); start += participantsBySessionIDsChunkSize {
			end := min(start+participantsBySessionIDsChunkSize, len(sessionIDs))
			chunk := sessionIDs[start:end]
			args := make([]interface{}, 0, len(chunk)+1)
			for _, id := range chunk {
				args = append(args, id)
			}
			args = append(args, st.deploymentID)
			results, queryErr := dbClient.QueryContext(ctx, buildListParticipantsBySessionIDsQuery(len(chunk)), args...)
			if queryErr != nil {
				return fmt.Errorf("failed to execute query: %w", queryErr)
			}
			for _, row := range results {
				p, buildErr := buildParticipantFromRow(row)
				if buildErr != nil {
					return buildErr
				}
				result = append(result, p)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// DeleteBySessionID removes all participants of a session and returns the ones it removed.
func (st *store) DeleteBySessionID(ctx context.Context, sessionID string) ([]Participant, error) {
	var result []Participant

	err := withRuntimePersistentDBClient(st.dbProvider, func(dbClient provider.DBClientInterface) error {
		results, err := dbClient.QueryContext(ctx, queryDeleteParticipantsBySessionID, sessionID, st.deploymentID)
		if err != nil {
			return fmt.Errorf("failed to delete session participants: %w", err)
		}
		for _, row := range results {
			p, buildErr := buildParticipantFromRow(row)
			if buildErr != nil {
				return buildErr
			}
			result = append(result, p)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// ListByAppID returns every participation of the application, across sessions, oldest first.
func (st *store) ListByAppID(ctx context.Context, appID string) ([]Participant, error) {
	var result []Participant

	err := withRuntimePersistentDBClient(st.dbProvider, func(dbClient provider.DBClientInterface) error {
		results, queryErr := dbClient.QueryContext(ctx, queryListParticipantsByAppID, appID, st.deploymentID)
		if queryErr != nil {
			return fmt.Errorf("failed to execute query: %w", queryErr)
		}
		for _, row := range results {
			p, buildErr := buildParticipantFromRow(row)
			if buildErr != nil {
				return buildErr
			}
			result = append(result, p)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// DeleteParticipant removes one application's participation in one session under one organization unit, and returns
// the participants it removed.
func (st *store) DeleteParticipant(ctx context.Context, sessionID, appID, ouID string) ([]Participant, error) {
	var result []Participant
	err := withRuntimePersistentDBClient(st.dbProvider, func(dbClient provider.DBClientInterface) error {
		rows, err := dbClient.QueryContext(ctx, queryDeleteParticipant, sessionID, appID, ouID, st.deploymentID)
		if err != nil {
			return fmt.Errorf("failed to delete session participant: %w", err)
		}
		for _, row := range rows {
			p, buildErr := buildParticipantFromRow(row)
			if buildErr != nil {
				return buildErr
			}
			result = append(result, p)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// DeleteParticipantByTokenFamily removes the session's participant while it holds the token family, and returns the
// participants it removed.
func (st *store) DeleteParticipantByTokenFamily(ctx context.Context, sessionID, tokenFamilyID string) (
	[]Participant, error) {
	var result []Participant
	err := withRuntimePersistentDBClient(st.dbProvider, func(dbClient provider.DBClientInterface) error {
		rows, err := dbClient.QueryContext(ctx, queryDeleteParticipantByTokenFamily, sessionID, tokenFamilyID,
			st.deploymentID)
		if err != nil {
			return fmt.Errorf("failed to delete session participant by token family: %w", err)
		}
		for _, row := range rows {
			p, buildErr := buildParticipantFromRow(row)
			if buildErr != nil {
				return buildErr
			}
			result = append(result, p)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// LockSession locks the session row for the rest of the transaction ctx carries and reports whether it exists.
func (st *store) LockSession(ctx context.Context, sessionID string) (bool, error) {
	var exists bool
	err := withRuntimePersistentDBClient(st.dbProvider, func(dbClient provider.DBClientInterface) error {
		rows, err := dbClient.QueryContext(ctx, queryLockSession, sessionID, st.deploymentID)
		if err != nil {
			return fmt.Errorf("failed to lock session: %w", err)
		}
		exists = len(rows) > 0
		return nil
	})
	return exists, err
}

// LockSessionForDelete locks the session row against every other writer for the rest of the transaction ctx carries,
// and returns the session, or nil when it is gone.
func (st *store) LockSessionForDelete(ctx context.Context, sessionID string) (*Session, error) {
	sess, err := st.getSingle(ctx, queryLockSessionForDelete, sessionID)
	if err != nil {
		return nil, fmt.Errorf("failed to lock session for delete: %w", err)
	}
	return sess, nil
}

// ListLiveBySubject returns one page of the subject's live sessions, most recently active first.
func (st *store) ListLiveBySubject(ctx context.Context, subjectID string, ouID *string, now time.Time,
	limit, offset int) ([]Session, error) {
	if ouID != nil {
		return st.listLive(ctx, queryListLiveSessionsBySubjectInOU, now, limit, offset, subjectID, *ouID)
	}
	return st.listLive(ctx, queryListLiveSessionsBySubject, now, limit, offset, subjectID)
}

// ListAllLiveBySubject returns every live session of the subject at now, SSO and direct.
func (st *store) ListAllLiveBySubject(ctx context.Context, subjectID string, now time.Time) ([]Session, error) {
	return st.querySessions(ctx, "live sessions by subject", queryListAllLiveSessionsBySubject, subjectID, now,
		st.deploymentID)
}

// CountLiveBySubject counts the subject's live sessions.
func (st *store) CountLiveBySubject(ctx context.Context, subjectID string, ouID *string,
	now time.Time) (int, error) {
	if ouID != nil {
		return st.countLive(ctx, queryCountLiveSessionsBySubjectInOU, now, subjectID, *ouID)
	}
	return st.countLive(ctx, queryCountLiveSessionsBySubject, now, subjectID)
}

// ListLiveByApp returns one page of the live sessions the application has joined, most recently
// active first.
func (st *store) ListLiveByApp(ctx context.Context, appID string, ouID *string, now time.Time,
	limit, offset int) ([]Session, error) {
	if ouID != nil {
		return st.listLive(ctx, queryListLiveSessionsByAppInOU, now, limit, offset, appID, *ouID)
	}
	return st.listLive(ctx, queryListLiveSessionsByApp, now, limit, offset, appID)
}

// CountLiveByApp counts the live sessions the application has joined.
func (st *store) CountLiveByApp(ctx context.Context, appID string, ouID *string, now time.Time) (int, error) {
	if ouID != nil {
		return st.countLive(ctx, queryCountLiveSessionsByAppInOU, now, appID, *ouID)
	}
	return st.countLive(ctx, queryCountLiveSessionsByApp, now, appID)
}

// GetParticipantByTokenFamily returns the participant that holds the token family, in a session of any subject,
// or nil when none does.
func (st *store) GetParticipantByTokenFamily(ctx context.Context, tokenFamilyID string) (*Participant, error) {
	var participant *Participant
	err := withRuntimePersistentDBClient(st.dbProvider, func(dbClient provider.DBClientInterface) error {
		rows, err := dbClient.QueryContext(ctx, queryGetParticipantByTokenFamily, tokenFamilyID, st.deploymentID)
		if err != nil {
			return fmt.Errorf("failed to get participant by token family: %w", err)
		}
		if len(rows) == 0 {
			return nil
		}
		p, buildErr := buildParticipantFromRow(rows[0])
		if buildErr != nil {
			return buildErr
		}
		participant = &p
		return nil
	})
	if err != nil {
		return nil, err
	}
	return participant, nil
}

// GetSubjectParticipantByTokenFamily returns the participant of one of the subject's sessions, SSO or direct,
// that holds the token family, or nil when none does.
func (st *store) GetSubjectParticipantByTokenFamily(ctx context.Context, subjectID, tokenFamilyID string) (
	*Participant, error) {
	var participant *Participant
	err := withRuntimePersistentDBClient(st.dbProvider, func(dbClient provider.DBClientInterface) error {
		rows, err := dbClient.QueryContext(ctx, queryGetSubjectParticipantByTokenFamily, tokenFamilyID, subjectID,
			st.deploymentID)
		if err != nil {
			return fmt.Errorf("failed to get participant by token family: %w", err)
		}
		if len(rows) == 0 {
			return nil
		}
		p, buildErr := buildParticipantFromRow(rows[0])
		if buildErr != nil {
			return buildErr
		}
		participant = &p
		return nil
	})
	if err != nil {
		return nil, err
	}
	return participant, nil
}

// listLive runs a paginated live-session query. keys are its leading arguments: the subject or application
// id, then the organization unit id for a query confined to one.
func (st *store) listLive(ctx context.Context, query model.DBQuery, now time.Time, limit, offset int,
	keys ...string) ([]Session, error) {
	args := make([]any, 0, len(keys)+4)
	for _, key := range keys {
		args = append(args, key)
	}
	args = append(args, now, limit, offset, st.deploymentID)
	return st.querySessions(ctx, "live sessions", query, args...)
}

// querySessions runs a query that selects whole session rows and builds a session from each. what names the
// sessions in the error of a failed query.
func (st *store) querySessions(ctx context.Context, what string, query model.DBQuery, args ...any) (
	[]Session, error) {
	result := make([]Session, 0)
	err := withRuntimePersistentDBClient(st.dbProvider, func(dbClient provider.DBClientInterface) error {
		rows, err := dbClient.QueryContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("failed to list %s: %w", what, err)
		}
		for _, row := range rows {
			sess, buildErr := buildSessionFromRow(row)
			if buildErr != nil {
				return buildErr
			}
			result = append(result, *sess)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// countLive runs a live-session count query. keys are its leading arguments, as in listLive.
func (st *store) countLive(ctx context.Context, query model.DBQuery, now time.Time, keys ...string) (int, error) {
	total := 0
	err := withRuntimePersistentDBClient(st.dbProvider, func(dbClient provider.DBClientInterface) error {
		args := make([]any, 0, len(keys)+2)
		for _, key := range keys {
			args = append(args, key)
		}
		args = append(args, now, st.deploymentID)
		rows, err := dbClient.QueryContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("failed to count live sessions: %w", err)
		}
		if len(rows) != 1 {
			return fmt.Errorf("unexpected number of results: %d", len(rows))
		}
		parsed, parseErr := parseInt(rows[0]["total"], "total")
		if parseErr != nil {
			return parseErr
		}
		total = parsed
		return nil
	})
	if err != nil {
		return 0, err
	}
	return total, nil
}

// buildParticipantFromRow maps a database result row into a Participant.
func buildParticipantFromRow(row map[string]interface{}) (Participant, error) {
	sessionID, err := parseString(row["session_id"], "session_id")
	if err != nil {
		return Participant{}, err
	}
	appID, err := parseString(row["app_id"], "app_id")
	if err != nil {
		return Participant{}, err
	}
	firstJoinedAt, err := sysutils.ParseDBTimeField(row["first_joined_at"], "first_joined_at")
	if err != nil {
		return Participant{}, err
	}
	lastActiveAt, err := sysutils.ParseDBTimeField(row["last_active_at"], "last_active_at")
	if err != nil {
		return Participant{}, err
	}
	ouID, err := parseString(row["ou_id"], "ou_id")
	if err != nil {
		return Participant{}, err
	}
	return Participant{
		SessionID:     sessionID,
		AppID:         appID,
		OUID:          ouID,
		TokenFamilyID: parseNullableString(row["tfid"]),
		FirstJoinedAt: firstJoinedAt,
		LastActiveAt:  lastActiveAt,
	}, nil
}

// withRuntimePersistentDBClient runs fn with an runtime persistent database client. SSO sessions are persistent
// state that must survive a runtime database flush, so they live in the runtime persistent datasource.
func withRuntimePersistentDBClient(dbProvider provider.DBProviderInterface,
	fn func(provider.DBClientInterface) error) error {
	dbClient, err := dbProvider.GetRuntimePersistentDBClient()
	if err != nil {
		return fmt.Errorf("failed to get database client: %w", err)
	}
	return fn(dbClient)
}

// nullableTime returns nil for a zero time so nullable columns store NULL, otherwise the time.
func nullableTime(t time.Time) interface{} {
	if t.IsZero() {
		return nil
	}
	return t
}

// nullableString returns nil for an empty string so nullable columns store NULL, otherwise the string.
func nullableString(s string) interface{} {
	if s == "" {
		return nil
	}
	return s
}

// marshalProperties encodes a session's properties for the PROPERTIES column, or NULL when it has none.
func marshalProperties(p SessionProperties) (interface{}, error) {
	if p == (SessionProperties{}) {
		return nil, nil
	}
	data, err := json.Marshal(p)
	if err != nil {
		return nil, fmt.Errorf("failed to encode session properties: %w", err)
	}
	return string(data), nil
}

// parseProperties decodes the PROPERTIES column. NULL, from a session recorded without properties, and
// an unreadable value both decode to empty properties: they are only displayed, so they must not block
// SSO or sign-out.
func parseProperties(value interface{}) SessionProperties {
	var p SessionProperties
	raw := parseNullableString(value)
	if raw == "" {
		return p
	}
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return SessionProperties{}
	}
	return p
}

// buildSessionFromRow maps a database result row into a Session.
func buildSessionFromRow(row map[string]interface{}) (*Session, error) {
	sessionID, err := parseString(row["session_id"], "session_id")
	if err != nil {
		return nil, err
	}
	subjectID, err := parseString(row["subject_id"], "subject_id")
	if err != nil {
		return nil, err
	}
	flowID, err := parseString(row["flow_id"], "flow_id")
	if err != nil {
		return nil, err
	}
	flowVersion, err := parseInt(row["flow_version"], "flow_version")
	if err != nil {
		return nil, err
	}
	authenticatedAt, err := sysutils.ParseDBTimeField(row["authenticated_at"], "authenticated_at")
	if err != nil {
		return nil, err
	}
	createdAt, err := sysutils.ParseDBTimeField(row["created_at"], "created_at")
	if err != nil {
		return nil, err
	}
	lastActiveAt, err := sysutils.ParseDBTimeField(row["last_active_at"], "last_active_at")
	if err != nil {
		return nil, err
	}
	version, err := parseInt(row["version"], "version")
	if err != nil {
		return nil, err
	}

	return &Session{
		SessionID:         sessionID,
		Type:              Type(parseNullableString(row["type"])),
		SubjectID:         subjectID,
		FlowID:            flowID,
		FlowVersion:       flowVersion,
		FlowExecutionID:   parseNullableString(row["flow_execution_id"]),
		HandleID:          parseNullableString(row["handle_id"]),
		AuthenticatedAt:   authenticatedAt,
		CreatedAt:         createdAt,
		LastActiveAt:      lastActiveAt,
		IdleExpiresAt:     parseNullableTime(row["idle_expires_at"]),
		AbsoluteExpiresAt: parseNullableTime(row["absolute_expires_at"]),
		Properties:        parseProperties(row["properties"]),
		State:             State(parseNullableString(row["state"])),
		Version:           version,
	}, nil
}

// parseString parses a required string column.
func parseString(value interface{}, field string) (string, error) {
	if s := parseNullableStringPtr(value); s != nil {
		return *s, nil
	}
	return "", fmt.Errorf("failed to parse %s as string", field)
}

// parseNullableString parses an optional string column, returning "" when null.
func parseNullableString(value interface{}) string {
	if s := parseNullableStringPtr(value); s != nil {
		return *s
	}
	return ""
}

// parseNullableStringPtr parses a string column, handling the []byte form some drivers return.
func parseNullableStringPtr(value interface{}) *string {
	switch v := value.(type) {
	case string:
		return &v
	case []byte:
		s := string(v)
		return &s
	default:
		return nil
	}
}

// parseInt parses an integer column across the numeric forms drivers may return.
func parseInt(value interface{}, field string) (int, error) {
	switch v := value.(type) {
	case int:
		return v, nil
	case int32:
		return int(v), nil
	case int64:
		return int(v), nil
	case float64:
		return int(v), nil
	default:
		return 0, fmt.Errorf("failed to parse %s as int: got %T", field, value)
	}
}

// parseNullableTime parses an optional time column, returning the zero time when null or
// unparseable.
func parseNullableTime(value interface{}) time.Time {
	if value == nil {
		return time.Time{}
	}
	t, err := sysutils.ParseDBTimeField(value, "")
	if err != nil {
		return time.Time{}
	}
	return t
}
