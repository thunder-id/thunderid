// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/flow/session"
	"github.com/thunder-id/thunderid/internal/system/log"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// sessionExecutor is the task behind a Session node, which sits at the join where the SSO and
// fresh-authentication branches converge. Its node id is the checkpoint id: on the fresh path it
// saves this checkpoint's session context (establishing the flow execution's session if needed) and
// emits the handle; on the SSO path it loads the checkpoint's saved context into the execution
// context so downstream nodes continue authenticated. A flow may hold several such checkpoints, all
// sharing one session per flow execution.
//
// It is an authentication-type executor: on the SSO path the engine only adopts the loaded
// authenticated user from an authentication executor. All session persistence is delegated to the
// SSO session service; this executor owns only the authn resolution and the flow-context glue.
type sessionExecutor struct {
	providers.Executor
	sso           session.Service
	authnProvider providers.AuthnProviderManager
	accessGuard   *accessGuard
	logger        *log.Logger
}

var _ providers.Executor = (*sessionExecutor)(nil)

// newSessionExecutor creates a new Session executor. The SSO session service wraps all session
// persistence; the authn provider resolves the subject's entity reference when saving and is the
// contract downstream nodes use to read the subject reconstructed on the SSO load path.
func newSessionExecutor(flowFactory core.FlowFactoryInterface, sso session.Service,
	authnProvider providers.AuthnProviderManager,
	accessGuard *accessGuard) *sessionExecutor {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "SessionExecutor"),
		log.String(log.LoggerKeyExecutorName, ExecutorNameSession))

	base := flowFactory.CreateExecutor(ExecutorNameSession, providers.ExecutorTypeAuthentication,
		[]providers.Input{}, []providers.Input{}, &providers.ExecutorMeta{
			SupportedFlowTypes: []providers.FlowType{providers.FlowTypeAuthentication},
		})

	return &sessionExecutor{
		Executor:      base,
		sso:           sso,
		authnProvider: authnProvider,
		accessGuard:   accessGuard,
		logger:        logger,
	}
}

// Execute saves or loads a checkpoint's session context depending on the SSO-Check decision for this
// join node. The checkpoint id is this node's own id; the paired SSO-Check node names it via
// NodePropertyCheckpointRef. The two paths handle failure asymmetrically:
//   - Save (fresh): the user authenticated through this stage's steps, so a save failure only
//     forfeits future reuse of this checkpoint — it degrades SSO but must not fail authentication.
//   - Load (SSO): SSO-Check committed to skipping this stage on the strength of the resolved
//     checkpoint, so the load is the authentication for this run. A load failure leaves no
//     authenticated subject and no fallback, so it fails the flow.
//
// All checkpoints of one flow execution share a single session (one handle, one cookie). The first
// join to establish it wins a database-level race keyed by the flow execution id; later joins — on
// any branch, in any request of the execution — attach their checkpoint to that same session.
func (e *sessionExecutor) Execute(ctx *providers.NodeContext) (*providers.ExecutorResponse, error) {
	logger := e.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))

	execResp := &providers.ExecutorResponse{
		Status:      providers.ExecComplete,
		RuntimeData: make(map[string]string),
	}

	checkpoint := ctx.CurrentNodeID
	if ctx.RuntimeData[common.SSOCheckpointKey(common.RuntimeKeySSOSessionPresent, checkpoint)] == dataValueTrue {
		// A load failure after SSO-Check already skipped the credential steps leaves no authenticated
		// subject, so the flow cannot proceed. Return it as a server error: the task-execution node
		// logs it and fails the flow.
		if err := e.loadCheckpoint(ctx, execResp, checkpoint, logger); err != nil {
			return execResp, fmt.Errorf("failed to load SSO checkpoint: %w", err)
		}
		return execResp, nil
	}

	// Checked before the save, which logs and drops its errors.
	entityRef, refErr := e.resolveEntityReference(ctx)
	svcErr, fault := e.refuseHeldSubject(ctx, entityRef, logger)
	if fault != nil {
		return nil, fault
	}
	if svcErr != nil {
		execResp.Status = providers.ExecFailure
		execResp.Error = svcErr
		return execResp, nil
	}

	tokenFamilyID, err := generateTokenFamilyID()
	if err != nil {
		return nil, err
	}
	if err = e.saveCheckpoint(ctx, execResp, checkpoint, tokenFamilyID, entityRef, refErr, logger); err != nil {
		logger.Error(ctx.Context, "Failed to save SSO checkpoint; continuing without SSO", log.Error(err))
	}
	return execResp, nil
}

// resolveEntityReference resolves the authenticated user's entity reference, or nil when there is none.
func (e *sessionExecutor) resolveEntityReference(ctx *providers.NodeContext) (
	*providers.EntityReference, *tidcommon.ServiceError) {
	if e.authnProvider == nil || !ctx.AuthUser.IsAuthenticated() {
		return nil, nil
	}
	_, entityRef, svcErr := e.authnProvider.GetEntityReference(ctx.Context, ctx.AuthUser)
	return entityRef, svcErr
}

// refuseHeldSubject returns the refusal for a held subject about to be saved into a session. An
// unresolved reference is left to the save.
func (e *sessionExecutor) refuseHeldSubject(ctx *providers.NodeContext, entityRef *providers.EntityReference,
	logger *log.Logger) (*tidcommon.ServiceError, error) {
	if entityRef == nil {
		logger.Debug(ctx.Context, "No resolved subject at the session join; nothing to check")
		return nil, nil
	}

	return e.accessGuard.refuseIfHeld(ctx.Context, entityRef.EntityID, providers.AccessPlaneSession, "", logger)
}

// saveCheckpoint resolves the authenticated subject, builds the snapshot from this join's runtime
// state, and hands it to the SSO session service to attach to the flow execution's session. It emits
// the session's handle for the transport layer, whether the service minted the session or attached to one.
func (e *sessionExecutor) saveCheckpoint(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	checkpoint, tokenFamilyID string, entityRef *providers.EntityReference, refErr *tidcommon.ServiceError,
	logger *log.Logger) error {
	// Always preserve the already-authenticated user; this executor does not change it on the save
	// path, but it is an authentication-type executor so it must echo the AuthUser back to keep the
	// engine's authenticated subject.
	execResp.AuthUser = ctx.AuthUser

	if e.authnProvider == nil || !ctx.AuthUser.IsAuthenticated() {
		logger.Debug(ctx.Context, "No authenticated subject; skipping checkpoint save")
		return nil
	}

	// Publish the generated family unless an earlier Session node did, so the grant has one if the save fails.
	if ctx.RuntimeData[common.RuntimeKeyTokenFamilyID] == "" {
		execResp.RuntimeData[common.RuntimeKeyTokenFamilyID] = tokenFamilyID
	}

	// Re-publish a session id resolved earlier in this execution, since a re-executed join returns at
	// the idempotency guard below without calling the service.
	if sessionID := ctx.RuntimeData[common.RuntimeKeySSOSessionID]; sessionID != "" {
		execResp.RuntimeData[common.RuntimeKeySSOSessionID] = sessionID
	}

	// Idempotency: if this checkpoint was already saved in this flow execution, re-emit its handle
	// instead of saving again.
	savedKey := common.SSOCheckpointKey(common.RuntimeKeySSOSessionSaved, checkpoint)
	if existing := ctx.RuntimeData[savedKey]; existing != "" {
		setHandleOut(execResp, existing, ctx.RuntimeData[common.RuntimeKeySSOSessionExpiresAt])
		return nil
	}

	// The subject's entity reference, resolved in Execute. Its entity id keys the session and drives the
	// cross-checkpoint subject-consistency check. The AuthUser is snapshotted as-is below; this executor
	// does not materialize attributes or otherwise change it.
	if refErr != nil {
		return fmt.Errorf("failed to resolve subject entity reference: %s", refErr.ErrorDescription.DefaultValue)
	}
	if entityRef == nil || entityRef.EntityID == "" {
		logger.Debug(ctx.Context, "No resolved subject id; skipping checkpoint save")
		return nil
	}

	// Snapshot the AuthUser exactly as this flow left it — resolved values stay resolved, lazy tokens
	// stay lazy — so the load path replays it verbatim. The RuntimeData snapshot is sanitized of the
	// SSO control keys and a small deny-list of request-scoped keys so a replay cannot override the
	// joining app's own per-request state (see sanitizeSnapshotRuntimeData).
	authUserJSON, err := json.Marshal(&ctx.AuthUser)
	if err != nil {
		return fmt.Errorf("failed to marshal AuthUser for snapshot: %w", err)
	}

	ssoIn := session.SSOInputsFrom(ctx.Context)
	result, err := e.sso.SaveCheckpoint(ctx.Context, session.SaveCheckpointInput{
		SubjectID:       entityRef.EntityID,
		SubjectCategory: providers.EntityCategory(entityRef.EntityCategory),
		FlowID:          ssoIn.FlowID,
		FlowVersion:     ssoIn.FlowVersion,
		ExecutionID:     ctx.ExecutionID,
		HandleHint:      ctx.RuntimeData[common.RuntimeKeySSOSessionHandle],
		Checkpoint:      checkpoint,
		AuthUser:        authUserJSON,
		RuntimeData:     sanitizeSnapshotRuntimeData(ctx.RuntimeData),
		CompletedSteps:  buildCompletedSteps(ctx.ExecutionHistory, voidedAttempts(ctx.RuntimeData)),
		AppID:           ctx.Application.ID,
		TokenFamilyID:   tokenFamilyID,
		ClientInfo:      sessionClientInfo(ctx),
	})
	if err != nil {
		return err
	}
	// The service declined the save because the freshly authenticated subject conflicts with the
	// existing session's subject; degrade SSO without failing authentication. A session id carried
	// from an earlier node belongs to that other subject's session, so clear it. Setting it empty is
	// what clears it, because the engine merges RuntimeData by overwriting.
	if result.Skipped {
		execResp.RuntimeData[common.RuntimeKeySSOSessionID] = ""
		return nil
	}
	// The session ended before this join: drop its id and the family carried from it, which its end may have revoked.
	if result.Ended {
		execResp.RuntimeData[common.RuntimeKeySSOSessionID] = ""
		execResp.RuntimeData[common.RuntimeKeyTokenFamilyID] = tokenFamilyID
		return nil
	}

	// The grant carries the participant's family, shared by the application's grants in this session.
	if result.TokenFamilyID != "" {
		execResp.RuntimeData[common.RuntimeKeyTokenFamilyID] = result.TokenFamilyID
	}

	// Publish the session's authentication time so the assertion reads auth_time from the session
	// on this path too. Without it resolveAuthTime falls back to the clock, which drifts past the
	// session's AuthenticatedAt whenever the two land either side of a second boundary, and a later
	// authorization that correctly reuses the session then reports an earlier auth_time than the
	// login that created it.
	if !result.AuthenticatedAt.IsZero() {
		execResp.RuntimeData[common.RuntimeKeyAuthTime] =
			strconv.FormatInt(result.AuthenticatedAt.Unix(), 10)
		// The time is this sign-in's only when the session recorded it; when refreshing an existing session's
		// time failed it names an earlier authentication, so max_age is checked strictly against it.
		inExecution := ""
		if result.AuthenticatedAtRefreshed {
			inExecution = dataValueTrue
		}
		execResp.RuntimeData[common.RuntimeKeyAuthenticatedInExecution] = inExecution
	}

	execResp.RuntimeData[savedKey] = result.Handle
	// Publish the session handle as the shared hint so later joins in this execution attach to the
	// same session directly.
	execResp.RuntimeData[common.RuntimeKeySSOSessionHandle] = result.Handle
	// Publish the session id so the auth-assertion node stamps it as the sid claim. Unlike the handle
	// this never leaves the server as a credential; it only names the session for logout.
	if result.SessionID != "" {
		execResp.RuntimeData[common.RuntimeKeySSOSessionID] = result.SessionID
	}
	expiresAt := formatSessionExpiry(result.AbsoluteExpiresAt)
	if expiresAt != "" {
		execResp.RuntimeData[common.RuntimeKeySSOSessionExpiresAt] = expiresAt
	}
	// Emit the handle only now that the checkpoint is durably saved, so a context-write failure never
	// leaves a credential for an empty session.
	setHandleOut(execResp, result.Handle, expiresAt)
	logger.Debug(ctx.Context, "Saved SSO checkpoint", log.String("checkpoint", checkpoint))
	return nil
}

// generateTokenFamilyID generates the token family id a join offers its participant.
func generateTokenFamilyID() (string, error) {
	tokenFamilyID, err := sysutils.GenerateUUIDv7()
	if err != nil {
		return "", fmt.Errorf("failed to generate token family id: %w", err)
	}
	return tokenFamilyID, nil
}

// setHandleOut records the session handle, and the session's end when known, on the response's
// EngineData channel — engine-only output that the flow engine lifts onto the flow step. Using a generic
// channel (not a dedicated field) keeps SSO concepts off the engine contract.
func setHandleOut(execResp *providers.ExecutorResponse, handle, expiresAt string) {
	if execResp.EngineData == nil {
		execResp.EngineData = make(map[string]string)
	}
	execResp.EngineData[common.RuntimeKeySSOSessionHandle] = handle
	if expiresAt != "" {
		execResp.EngineData[common.RuntimeKeySSOSessionExpiresAt] = expiresAt
	}
}

// formatSessionExpiry renders a session's end as Unix seconds for the RuntimeData and EngineData channels,
// or "" when the session records none.
func formatSessionExpiry(expiresAt time.Time) string {
	if expiresAt.IsZero() {
		return ""
	}
	return strconv.FormatInt(expiresAt.Unix(), 10)
}

// sessionClientInfo returns the client to record on the session: the one that started the sign-in when
// the flow names it (CIBA and the Device Grant), otherwise the client of the current request.
func sessionClientInfo(ctx *providers.NodeContext) session.ClientInfo {
	if userAgent, ok := runtimeDataOrSharedValue(ctx, common.RuntimeKeyInitiatorUserAgent); ok {
		ip, _ := runtimeDataOrSharedValue(ctx, common.RuntimeKeyInitiatorClientIP)
		return session.ClientInfo{IP: ip, UserAgent: userAgent}
	}
	return session.ClientInfoFrom(ctx.Context)
}

// runtimeDataOrSharedValue reads key from RuntimeData, then SharedRuntimeData, and reports whether it was set.
func runtimeDataOrSharedValue(ctx *providers.NodeContext, key string) (string, bool) {
	if value, ok := ctx.RuntimeData[key]; ok {
		return value, true
	}
	value, ok := ctx.SharedRuntimeData[key]
	return value, ok
}

// readForwardedSSOData returns the session and checkpoint context the paired SSO-Check node read and
// forwarded, or nils when this node was not reached directly from it. The service re-reads whatever it
// is not given, so a missing or partial handover costs a query rather than correctness.
func readForwardedSSOData(ctx *providers.NodeContext) (*session.Session, *session.SessionContext) {
	if ctx.ForwardedData == nil {
		return nil, nil
	}
	forwardedSession, _ := ctx.ForwardedData[common.ForwardedDataKeySSOSession].(*session.Session)
	forwardedContext, _ := ctx.ForwardedData[common.ForwardedDataKeySSOSessionContext].(*session.SessionContext)
	return forwardedSession, forwardedContext
}

// loadCheckpoint loads a checkpoint's saved flow state into the execution context so downstream
// nodes continue with the authenticated subject and claims. The SSO session service fetches the
// session and its checkpoint context (and refreshes the session's activity); this executor
// rehydrates the subject and replays the snapshotted runtime state.
func (e *sessionExecutor) loadCheckpoint(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	checkpoint string, logger *log.Logger) error {
	handle := ctx.RuntimeData[common.RuntimeKeySSOSessionHandle]
	// An SSO reuse still issues a grant, so offer the joining participant a token family id.
	tokenFamilyID, err := generateTokenFamilyID()
	if err != nil {
		return err
	}
	forwardedSession, forwardedContext := readForwardedSSOData(ctx)
	loaded, err := e.sso.LoadCheckpoint(ctx.Context, session.LoadCheckpointInput{
		Handle:        handle,
		Checkpoint:    checkpoint,
		AppID:         ctx.Application.ID,
		TokenFamilyID: tokenFamilyID,
		Session:       forwardedSession,
		Context:       forwardedContext,
		ClientInfo:    sessionClientInfo(ctx),
	})
	if err != nil {
		return err
	}
	ssoSession, snapshot := loaded.Session, loaded.Context

	// Rehydrate the AuthUser from the snapshot verbatim — it was stored as-is — so downstream nodes
	// continue with the same subject and attributes this session resolved when the checkpoint was saved.
	var authUser providers.AuthUser
	if err := json.Unmarshal(snapshot.AuthUser, &authUser); err != nil {
		return fmt.Errorf("failed to rehydrate subject reference from snapshot: %w", err)
	}
	execResp.AuthUser = authUser

	// Replay the snapshotted RuntimeData (the effective attribute set captured at save) so downstream
	// nodes see the same attributes the fresh path produced.
	for k, v := range snapshot.RuntimeData {
		execResp.RuntimeData[k] = v
	}
	// auth_time comes from the lean session, not the context. Set it after the RuntimeData replay so
	// the live, session-derived value wins over any stale snapshot copy.
	if !ssoSession.AuthenticatedAt.IsZero() {
		execResp.RuntimeData[common.RuntimeKeyAuthTime] =
			strconv.FormatInt(ssoSession.AuthenticatedAt.Unix(), 10)
	}
	// The subject did not sign in during this execution, so max_age is checked strictly against the
	// session's auth_time. Setting the key empty is what clears it, because the engine merges by overwriting.
	execResp.RuntimeData[common.RuntimeKeyAuthenticatedInExecution] = ""
	// Publish the participant's token family after the snapshot replay, so a stale copy never shadows it.
	if loaded.TokenFamilyID != "" {
		execResp.RuntimeData[common.RuntimeKeyTokenFamilyID] = loaded.TokenFamilyID
	}
	// Same for the session id: it comes from the session now in force, not from the replayed snapshot,
	// so the sid claim always names the session this grant actually belongs to.
	if ssoSession.SessionID != "" {
		execResp.RuntimeData[common.RuntimeKeySSOSessionID] = ssoSession.SessionID
	}
	// The reused session's handle is emitted as a new one's is, with the session's end.
	if handle != "" {
		setHandleOut(execResp, handle, formatSessionExpiry(ssoSession.AbsoluteExpiresAt))
	}

	logger.Debug(ctx.Context, "Loaded SSO checkpoint",
		log.String("flowID", session.SSOInputsFrom(ctx.Context).FlowID),
		log.String("checkpoint", checkpoint))
	return nil
}

// requestScopedSnapshotDenyList holds request-scoped RuntimeData keys that must not ride along in a
// checkpoint snapshot: they belong to the establishing app's authorization request and, if replayed
// onto a different app joining via SSO, override that app's own attribute/scope requirements (so the
// joining app releases only the establishing app's attributes). This is a local stopgap for the keys
// observed to break attribute release; it should move to a central place when the flow-context data
// classification is implemented.
var requestScopedSnapshotDenyList = map[string]struct{}{
	common.RuntimeKeyRequestedPermissions:          {},
	common.RuntimeKeyResourceServerIdentifier:      {},
	common.RuntimeKeyResourceServerID:              {},
	common.RuntimeKeyRequiredEssentialAttributes:   {},
	common.RuntimeKeyRequiredOptionalAttributes:    {},
	common.RuntimeKeyUserAttributesCacheTTLSeconds: {},
	common.RuntimeKeyRequiredLocales:               {},
	common.RuntimeKeyClientID:                      {},
	common.RuntimeKeyAuthorizationRequestID:        {},
	// The user the request names is the request's, not the session's.
	common.RuntimeKeyRequestedSubjectID: {},
	// The client and redirect hosts name the establishing client; a replayed copy would show them for
	// another client at its consent.
	common.RuntimeKeyClientIDHost:    {},
	common.RuntimeKeyRedirectURIHost: {},
	// The token family id comes from the joining participant, so it must not ride a reused snapshot.
	common.RuntimeKeyTokenFamilyID: {},
	// The SSO session id is resolved fresh per flow execution; a replayed copy could name another session.
	common.RuntimeKeySSOSessionID: {},
	// Same for the session's end, which comes from the session now in force.
	common.RuntimeKeySSOSessionExpiresAt: {},
	// The initiating client is a fact of this sign-in only; a later join comes from its own client.
	common.RuntimeKeyInitiatorClientIP:  {},
	common.RuntimeKeyInitiatorUserAgent: {},
	// force_reauth and max_age state what the establishing app's authorization request demanded of
	// this authentication. Replaying either onto a later join would impose that demand on an app that
	// never asked: a stale force_reauth re-prompts every reuse, and a stale max_age fails the
	// assurance check once auth_time is sourced from the session rather than the current time.
	common.RuntimeKeyForceReauth:    {},
	common.RuntimeKeyMaxAge:         {},
	common.RuntimeKeySilentAuthOnly: {},
	// Whether the subject signed in during an execution answers that execution only.
	common.RuntimeKeyAuthenticatedInExecution: {},
	// Authorization details and the consent prompt belong to the establishing authorization request.
	common.RuntimeKeyRequestedAuthorizationDetails: {},
	common.RuntimeKeyConsentedAuthorizationDetails: {},
	common.RuntimeKeyConsentSessionToken:           {},
	// applicationId has no shared constant (set as a raw literal in enrichRuntimeData).
	"applicationId": {},
	// failureReasonJSON is the engine's pending error for the next prompt in this execution (raw
	// literal in the task execution node); a replayed copy would show it to another app.
	"failureReasonJSON": {},
}

// sanitizeSnapshotRuntimeData copies RuntimeData for the durable snapshot, dropping the transient SSO
// control keys (the per-checkpoint present/saved flags and the shared handle hint) and the
// request-scoped keys in requestScopedSnapshotDenyList. Persisting the control keys would let a
// reused snapshot reinject a prior run's control state when its RuntimeData is replayed on load;
// persisting the request-scoped keys would override a joining app's own request. Extension data and
// attempt counts are dropped too, since they answer this application's flow only. RuntimeData is
// otherwise persisted in full pending the flow-context data-classification revisit. Returns nil when
// nothing durable remains.
func sanitizeSnapshotRuntimeData(rd map[string]string) map[string]string {
	if len(rd) == 0 {
		return nil
	}
	out := make(map[string]string, len(rd))
	for k, v := range rd {
		if _, denied := requestScopedSnapshotDenyList[k]; denied {
			continue
		}
		if k == common.RuntimeKeySSOSessionHandle ||
			strings.HasPrefix(k, common.RuntimeKeySSOSessionPresent+":") ||
			strings.HasPrefix(k, common.RuntimeKeySSOSessionSaved+":") ||
			strings.HasPrefix(k, common.ExtensionDataKeyPrefix) ||
			strings.HasPrefix(k, common.RuntimeKeyExtensionAttemptCount+":") {
			continue
		}
		out[k] = v
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// buildCompletedSteps projects the execution history into the bounded per-node step facts kept
// in the session context. Only completed authentication steps are recorded; control/utility nodes
// (START/END, SSO-Check, prompts, authorization) are not authentication-event facts.
// Attempts a linking retry voided are not recorded.
func buildCompletedSteps(history map[string]*providers.NodeExecutionRecord,
	voided map[string]int) map[string]session.StepFact {
	if len(history) == 0 {
		return nil
	}
	steps := make(map[string]session.StepFact)
	for nodeID, record := range history {
		if record == nil {
			continue
		}
		if record.ExecutorType != providers.ExecutorTypeAuthentication ||
			record.Status != providers.FlowStatusComplete || provesNoFactor(record) ||
			isVoidedAttempt(nodeID, record, voided) {
			continue
		}
		steps[nodeID] = session.StepFact{
			Executor:    record.ExecutorName,
			Status:      string(record.Status),
			CompletedAt: record.EndTime / 1000, // NodeExecutionRecord.EndTime is Unix millis.
		}
	}
	if len(steps) == 0 {
		return nil
	}
	return steps
}
