// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/flow/session"
	"github.com/thunder-id/thunderid/internal/system/cache"
	"github.com/thunder-id/thunderid/internal/system/config"
	sysContext "github.com/thunder-id/thunderid/internal/system/context"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/authnprovider/managermock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/sessionmock"
)

// testExistingHandle is the handle a checkpoint saved earlier in the execution recorded.
const testExistingHandle = "existing-handle"

type SessionExecutorTestSuite struct {
	suite.Suite
}

func TestSessionExecutorTestSuite(t *testing.T) {
	suite.Run(t, new(SessionExecutorTestSuite))
}

func (suite *SessionExecutorTestSuite) SetupTest() {
	suite.Require().NoError(config.InitializeServerRuntime(suite.T().TempDir(), &config.Config{}))
}

func (suite *SessionExecutorTestSuite) TearDownTest() {
	config.ResetServerRuntime()
}

func (suite *SessionExecutorTestSuite) newExecutor(sso session.Service,
	authn providers.AuthnProviderManager) *sessionExecutor {
	flowFactory, _ := core.Initialize(cache.Initialize(config.GetServerRuntime().Config.Cache, "test-deployment"))
	return newSessionExecutor(flowFactory, sso, authn, newAccessGuard(admitAllAccess(suite.T())))
}

// saveAuthnMock returns a provider that resolves the fresh-save subject (user-1 / ou-1 / person).
// The expectation is optional so guard-short-circuit tests can reuse it.
func (suite *SessionExecutorTestSuite) saveAuthnMock() *managermock.AuthnProviderManagerMock {
	m := managermock.NewAuthnProviderManagerMock(suite.T())
	resolved := authenticatedAuthUser()
	m.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(resolved, &providers.EntityReference{EntityID: "user-1", EntityCategory: "user", OUID: "ou-1",
			EntityType: "person"}, nil).
		Maybe()
	return m
}

// authenticatedAuthUser returns an AuthUser that reports IsAuthenticated() == true. Its tokens
// are opaque; the resolved subject is supplied by the mocked provider in each test.
func authenticatedAuthUser() providers.AuthUser {
	var authUser providers.AuthUser
	if err := authUser.UnmarshalJSON(
		[]byte(`{"default":{"entityReferenceToken":"tok","attributeToken":"tok"}}`)); err != nil {
		panic("authenticatedAuthUser: malformed hardcoded JSON: " + err.Error())
	}
	return authUser
}

func freshCtx() *providers.NodeContext {
	return &providers.NodeContext{
		Context: session.WithSSOInputs(context.Background(),
			session.SSOInputs{FlowID: "flow-1", FlowVersion: 3}),
		ExecutionID:   "exec-1",
		CurrentNodeID: "session",
		RuntimeData: map[string]string{
			"email": "alice@example.com",
			// An attribute derived by an in-flow step: it must survive the snapshot verbatim so the
			// SSO path reproduces it without re-running the step.
			"department": "eng",
		},
		AuthUser: authenticatedAuthUser(),
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{
			// Control node: must be excluded from the auth-event facts.
			"sso_check": {NodeID: "sso_check", ExecutorName: "SSOCheckExecutor",
				ExecutorType: providers.ExecutorTypeUtility, Status: providers.FlowStatusComplete,
				EndTime: 1700000000000},
			// Completed authentication step: recorded with its completion time (ms → s).
			"basic_auth": {NodeID: "basic_auth", ExecutorName: "CredentialsAuthExecutor",
				ExecutorType: providers.ExecutorTypeAuthentication, Status: providers.FlowStatusComplete,
				EndTime: 1700000005000},
		},
		Application: providers.Application{ID: "app-123"},
	}
}

// captureSave configures the service mock to record the save input and return the given result.
func captureSave(sso *sessionmock.ServiceMock, captured *session.SaveCheckpointInput,
	result session.SaveCheckpointResult) {
	sso.EXPECT().SaveCheckpoint(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, in session.SaveCheckpointInput) (session.SaveCheckpointResult, error) {
			*captured = in
			return result, nil
		})
}

// TestFreshSave verifies the save path hands the SSO service a correctly-built snapshot and, on a
// freshly minted session, publishes the handle to the transport (EngineData) and the shared
// RuntimeData hints.
func (suite *SessionExecutorTestSuite) TestFreshSave() {
	sso := sessionmock.NewServiceMock(suite.T())
	var in session.SaveCheckpointInput
	captureSave(sso, &in, session.SaveCheckpointResult{Handle: "handle-xyz"})
	exec := suite.newExecutor(sso, suite.saveAuthnMock())

	resp, err := exec.Execute(freshCtx())
	suite.Require().NoError(err)

	// The executor resolved the subject and handed the service a complete save input.
	suite.Equal("user-1", in.SubjectID)
	suite.Equal(providers.EntityCategoryUser, in.SubjectCategory)
	suite.Equal("flow-1", in.FlowID)
	suite.Equal(3, in.FlowVersion)
	suite.Equal("exec-1", in.ExecutionID)
	suite.Equal("session", in.Checkpoint)
	suite.Equal("app-123", in.AppID)
	// RuntimeData snapshot carries the in-flow-derived attribute.
	suite.Equal("alice@example.com", in.RuntimeData["email"])
	suite.Equal("eng", in.RuntimeData["department"])
	// AuthUser is snapshotted as-is and round-trips to the authenticated subject.
	var snapAuthUser providers.AuthUser
	suite.Require().NoError(json.Unmarshal(in.AuthUser, &snapAuthUser))
	suite.True(snapAuthUser.IsAuthenticated())
	// Only the completed authentication step is recorded (control node excluded), ms → s.
	suite.Contains(in.CompletedSteps, "basic_auth")
	suite.NotContains(in.CompletedSteps, "sso_check")
	suite.Equal(int64(1700000005), in.CompletedSteps["basic_auth"].CompletedAt)

	// A minted session emits the handle to the transport (EngineData, never returned to the client)
	// and records it per-checkpoint for idempotency plus as the shared hint.
	suite.Equal("handle-xyz", resp.EngineData[common.RuntimeKeySSOSessionHandle])
	suite.Equal("handle-xyz",
		resp.RuntimeData[common.SSOCheckpointKey(common.RuntimeKeySSOSessionSaved, "session")])
	suite.Equal("handle-xyz", resp.RuntimeData[common.RuntimeKeySSOSessionHandle])
	// The already-authenticated subject is echoed back so the engine keeps it.
	suite.True(resp.AuthUser.IsAuthenticated())
}

// TestFreshSave_PublishesAuthTime covers the save path publishing the session's authentication
// time. Without it resolveAuthTime falls back to the clock, so the id_token minted by the login
// reports a different auth_time than a later authorization that reuses the same session.
func (suite *SessionExecutorTestSuite) TestFreshSave_PublishesAuthTime() {
	sso := sessionmock.NewServiceMock(suite.T())
	var in session.SaveCheckpointInput
	captureSave(sso, &in, session.SaveCheckpointResult{
		Handle:                   "handle-xyz",
		AuthenticatedAt:          time.Unix(1700000000, 0).UTC(),
		AuthenticatedAtRefreshed: true,
	})
	exec := suite.newExecutor(sso, suite.saveAuthnMock())

	resp, err := exec.Execute(freshCtx())
	suite.Require().NoError(err)

	suite.Equal("1700000000", resp.RuntimeData[common.RuntimeKeyAuthTime])
	// The subject signed in during this execution, which the max_age check reads.
	suite.Equal(dataValueTrue, resp.RuntimeData[common.RuntimeKeyAuthenticatedInExecution])
}

// TestFreshSave_UnrefreshedAuthTimeIsNotMarked covers a save whose session kept an earlier authentication
// time because refreshing it failed: that time is published but not marked as this execution's sign-in, so
// the max_age check compares it strictly rather than passing it.
func (suite *SessionExecutorTestSuite) TestFreshSave_UnrefreshedAuthTimeIsNotMarked() {
	sso := sessionmock.NewServiceMock(suite.T())
	var in session.SaveCheckpointInput
	captureSave(sso, &in, session.SaveCheckpointResult{
		Handle:          "handle-xyz",
		AuthenticatedAt: time.Unix(1600000000, 0).UTC(),
	})
	exec := suite.newExecutor(sso, suite.saveAuthnMock())
	ctx := freshCtx()
	// An earlier save in this execution marked its sign-in; this save's time is not that sign-in's.
	ctx.RuntimeData[common.RuntimeKeyAuthenticatedInExecution] = dataValueTrue

	resp, err := exec.Execute(ctx)
	suite.Require().NoError(err)

	suite.Equal("1600000000", resp.RuntimeData[common.RuntimeKeyAuthTime])
	suite.Equal("", resp.RuntimeData[common.RuntimeKeyAuthenticatedInExecution])
}

// TestFreshSave_NoAuthTimeWhenUnset covers a result carrying no authentication time: the key is
// left unset so resolveAuthTime keeps its own fallback rather than publishing a zero timestamp.
func (suite *SessionExecutorTestSuite) TestFreshSave_NoAuthTimeWhenUnset() {
	sso := sessionmock.NewServiceMock(suite.T())
	var in session.SaveCheckpointInput
	captureSave(sso, &in, session.SaveCheckpointResult{Handle: "handle-xyz"})
	exec := suite.newExecutor(sso, suite.saveAuthnMock())

	resp, err := exec.Execute(freshCtx())
	suite.Require().NoError(err)

	suite.NotContains(resp.RuntimeData, common.RuntimeKeyAuthTime)
}

// TestFreshSave_AttachReturnsHandle covers attaching to an existing session: the handle is emitted as a
// minted one is, with the session's end.
func (suite *SessionExecutorTestSuite) TestFreshSave_AttachReturnsHandle() {
	sso := sessionmock.NewServiceMock(suite.T())
	var in session.SaveCheckpointInput
	expiresAt := time.Date(2026, 11, 16, 18, 30, 0, 500, time.UTC)
	captureSave(sso, &in, session.SaveCheckpointResult{
		Handle: "handle-abc", AbsoluteExpiresAt: expiresAt,
	})
	exec := suite.newExecutor(sso, suite.saveAuthnMock())
	ctx := freshCtx()
	ctx.CurrentNodeID = "step_up"
	ctx.RuntimeData[common.RuntimeKeySSOSessionHandle] = "handle-abc"

	resp, err := exec.Execute(ctx)
	suite.Require().NoError(err)

	suite.Equal("handle-abc", in.HandleHint, "the shared handle hint is passed to the service")
	suite.Equal("handle-abc", resp.EngineData[common.RuntimeKeySSOSessionHandle])
	suite.Equal("handle-abc",
		resp.RuntimeData[common.SSOCheckpointKey(common.RuntimeKeySSOSessionSaved, "step_up")])
	// The joined session's end goes out with its handle, and stays for a re-executed join to emit again.
	suite.Equal(strconv.FormatInt(expiresAt.Unix(), 10), resp.EngineData[common.RuntimeKeySSOSessionExpiresAt])
	suite.Equal(strconv.FormatInt(expiresAt.Unix(), 10), resp.RuntimeData[common.RuntimeKeySSOSessionExpiresAt])
}

// TestFreshSave_SkippedNoEmission covers the service declining the save (subject conflict): nothing is
// emitted or recorded.
func (suite *SessionExecutorTestSuite) TestFreshSave_SkippedNoEmission() {
	sso := sessionmock.NewServiceMock(suite.T())
	sso.EXPECT().SaveCheckpoint(mock.Anything, mock.Anything).
		Return(session.SaveCheckpointResult{Skipped: true}, nil)
	exec := suite.newExecutor(sso, suite.saveAuthnMock())

	resp, err := exec.Execute(freshCtx())
	suite.Require().NoError(err)

	suite.Empty(resp.EngineData[common.RuntimeKeySSOSessionHandle])
	suite.Empty(resp.RuntimeData[common.SSOCheckpointKey(common.RuntimeKeySSOSessionSaved, "session")])
}

// TestFreshSave_SaveErrorIsNonFatal covers a service error on save: it degrades SSO without failing
// authentication.
func (suite *SessionExecutorTestSuite) TestFreshSave_SaveErrorIsNonFatal() {
	sso := sessionmock.NewServiceMock(suite.T())
	sso.EXPECT().SaveCheckpoint(mock.Anything, mock.Anything).
		Return(session.SaveCheckpointResult{}, errors.New("db down"))
	exec := suite.newExecutor(sso, suite.saveAuthnMock())

	resp, err := exec.Execute(freshCtx())

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Empty(resp.EngineData[common.RuntimeKeySSOSessionHandle])
}

// TestFreshSave_Idempotent covers a checkpoint already saved in this execution: the service is not called (no
// SaveCheckpoint expectation is set), and what the first save recorded is published again.
func (suite *SessionExecutorTestSuite) TestFreshSave_Idempotent() {
	cases := []struct {
		name        string
		carried     map[string]string
		wantEngine  map[string]string
		wantRuntime map[string]string
	}{
		{"the handle", nil,
			map[string]string{common.RuntimeKeySSOSessionHandle: testExistingHandle}, nil},
		{"the session's end", map[string]string{common.RuntimeKeySSOSessionExpiresAt: "1700028800"},
			map[string]string{common.RuntimeKeySSOSessionExpiresAt: "1700028800"}, nil},
		{"the session id", map[string]string{common.RuntimeKeySSOSessionID: "sess-earlier"},
			nil, map[string]string{common.RuntimeKeySSOSessionID: "sess-earlier"}},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			sso := sessionmock.NewServiceMock(suite.T())
			exec := suite.newExecutor(sso, suite.saveAuthnMock())
			ctx := freshCtx()
			ctx.RuntimeData[common.SSOCheckpointKey(common.RuntimeKeySSOSessionSaved, "session")] = testExistingHandle
			for key, value := range tc.carried {
				ctx.RuntimeData[key] = value
			}

			resp, err := exec.Execute(ctx)
			suite.Require().NoError(err)

			for key, want := range tc.wantEngine {
				suite.Equal(want, resp.EngineData[key], key)
			}
			for key, want := range tc.wantRuntime {
				suite.Equal(want, resp.RuntimeData[key], key)
			}
		})
	}
}

// TestFreshSave_Unauthenticated covers no authenticated subject: the service is never called.
func (suite *SessionExecutorTestSuite) TestFreshSave_Unauthenticated() {
	sso := sessionmock.NewServiceMock(suite.T())
	exec := suite.newExecutor(sso, suite.saveAuthnMock())
	ctx := freshCtx()
	ctx.AuthUser = providers.AuthUser{}

	resp, err := exec.Execute(ctx)
	suite.Require().NoError(err)

	suite.Empty(resp.EngineData[common.RuntimeKeySSOSessionHandle])
}

// TestFreshSave_ResolvesTheSubjectOnce verifies the hold check and the save share one resolution.
func (suite *SessionExecutorTestSuite) TestFreshSave_ResolvesTheSubjectOnce() {
	sso := sessionmock.NewServiceMock(suite.T())
	var in session.SaveCheckpointInput
	captureSave(sso, &in, session.SaveCheckpointResult{Handle: "h"})
	authn := suite.saveAuthnMock()
	exec := suite.newExecutor(sso, authn)

	resp, err := exec.Execute(freshCtx())

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	authn.AssertNumberOfCalls(suite.T(), "GetEntityReference", 1)
}

func (suite *SessionExecutorTestSuite) TestFreshSave_HeldSubjectSavesNothing() {
	cases := []struct {
		name     string
		decision providers.AccessDecision
		fault    *tidcommon.ServiceError
		wantCode string
	}{
		{name: "unstated", wantCode: ErrInvalidCredentials.Code},
		{name: "stated", decision: providers.AccessDecision{Reason: providers.AccessRefusalReasonSuspended},
			wantCode: ErrAccountSuspended.Code},
		{name: "fault", fault: &tidcommon.InternalServerError},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			sso := sessionmock.NewServiceMock(suite.T())
			exec := suite.newExecutor(sso, suite.saveAuthnMock())
			exec.accessGuard = newAccessGuard(expectAccess(suite.T(), "user-1", providers.AccessPlaneSession, "",
				tc.decision, tc.fault))

			resp, err := exec.Execute(freshCtx())

			if tc.wantCode == "" {
				suite.Error(err)
			} else {
				suite.Require().NoError(err)
				suite.Equal(providers.ExecFailure, resp.Status)
				suite.Equal(tc.wantCode, resp.Error.Code)
			}
			sso.AssertNotCalled(suite.T(), "SaveCheckpoint", mock.Anything, mock.Anything)
		})
	}
}

// TestFreshSave_EntityReferenceErrorIsNonFatal covers a subject-resolution failure: the save is
// skipped (service never called) without failing authentication.
func (suite *SessionExecutorTestSuite) TestFreshSave_EntityReferenceErrorIsNonFatal() {
	m := managermock.NewAuthnProviderManagerMock(suite.T())
	m.EXPECT().GetEntityReference(mock.Anything, mock.Anything).
		Return(authenticatedAuthUser(), nil, &ErrNoLiveSSOSession)
	sso := sessionmock.NewServiceMock(suite.T())
	exec := suite.newExecutor(sso, m)

	resp, err := exec.Execute(freshCtx())

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
}

// TestFreshSave_NoResolvedSubjectSkips covers a resolved reference with no entity id: the save is
// skipped without calling the service.
func (suite *SessionExecutorTestSuite) TestFreshSave_NoResolvedSubjectSkips() {
	m := managermock.NewAuthnProviderManagerMock(suite.T())
	m.EXPECT().GetEntityReference(mock.Anything, mock.Anything).
		Return(authenticatedAuthUser(), &providers.EntityReference{EntityID: ""}, nil)
	sso := sessionmock.NewServiceMock(suite.T())
	exec := suite.newExecutor(sso, m)

	resp, err := exec.Execute(freshCtx())

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
}

// TestFreshSave_SanitizesSnapshot verifies the input the executor hands the service excludes both the
// transient SSO control keys and the request-scoped keys.
func (suite *SessionExecutorTestSuite) TestFreshSave_SanitizesSnapshot() {
	sso := sessionmock.NewServiceMock(suite.T())
	var in session.SaveCheckpointInput
	captureSave(sso, &in, session.SaveCheckpointResult{Handle: "h"})
	exec := suite.newExecutor(sso, suite.saveAuthnMock())

	ctx := freshCtx()
	ctx.RuntimeData[common.RuntimeKeySSOSessionHandle] = "some-handle"
	ctx.RuntimeData[common.SSOCheckpointKey(common.RuntimeKeySSOSessionPresent, "other")] = dataValueTrue
	ctx.RuntimeData[common.SSOCheckpointKey(common.RuntimeKeySSOSessionSaved, "other")] = "h"
	ctx.RuntimeData[common.RuntimeKeyRequiredEssentialAttributes] = "email"
	ctx.RuntimeData[common.RuntimeKeyRequiredOptionalAttributes] = "phone"
	ctx.RuntimeData[common.RuntimeKeyUserAttributesCacheTTLSeconds] = "120"
	ctx.RuntimeData[common.RuntimeKeyRequiredLocales] = "en-US"
	ctx.RuntimeData[common.RuntimeKeyRequestedPermissions] = "openid profile"
	ctx.RuntimeData[common.RuntimeKeyResourceServerIdentifier] = "rs-a"
	ctx.RuntimeData["applicationId"] = "app-a"
	ctx.RuntimeData[common.RuntimeKeyClientID] = "sso_app_a"
	ctx.RuntimeData[common.RuntimeKeyAuthorizationRequestID] = "authz-req-1"
	ctx.RuntimeData[common.RuntimeKeyClientIDHost] = "client.example.com"
	ctx.RuntimeData[common.RuntimeKeyRedirectURIHost] = "127.0.0.1"
	ctx.RuntimeData[common.RuntimeKeyRequestedAuthorizationDetails] = `[{"type":"payment"}]`
	ctx.RuntimeData[common.RuntimeKeyConsentedAuthorizationDetails] = `[{"type":"payment"}]`
	ctx.RuntimeData[common.RuntimeKeyConsentSessionToken] = "consent.session.token"
	ctx.RuntimeData[common.RuntimeKeyInitiatorClientIP] = "203.0.113.30"
	ctx.RuntimeData[common.RuntimeKeyInitiatorUserAgent] = "curl/8.7.1"

	_, err := exec.Execute(ctx)
	suite.Require().NoError(err)

	rd := in.RuntimeData
	// Durable business data survives.
	suite.Equal("alice@example.com", rd["email"])
	suite.Equal("eng", rd["department"])
	// Transient SSO control keys are stripped.
	suite.NotContains(rd, common.RuntimeKeySSOSessionHandle)
	suite.NotContains(rd, common.SSOCheckpointKey(common.RuntimeKeySSOSessionPresent, "other"))
	suite.NotContains(rd, common.SSOCheckpointKey(common.RuntimeKeySSOSessionSaved, "other"))
	// Request-scoped keys are stripped so they cannot override a joining app's request.
	suite.NotContains(rd, common.RuntimeKeyRequiredEssentialAttributes)
	suite.NotContains(rd, common.RuntimeKeyRequiredOptionalAttributes)
	suite.NotContains(rd, common.RuntimeKeyUserAttributesCacheTTLSeconds)
	suite.NotContains(rd, common.RuntimeKeyRequiredLocales)
	suite.NotContains(rd, common.RuntimeKeyRequestedPermissions)
	suite.NotContains(rd, common.RuntimeKeyResourceServerIdentifier)
	suite.NotContains(rd, "applicationId")
	suite.NotContains(rd, common.RuntimeKeyClientID)
	suite.NotContains(rd, common.RuntimeKeyAuthorizationRequestID)
	suite.NotContains(rd, common.RuntimeKeyClientIDHost)
	suite.NotContains(rd, common.RuntimeKeyRedirectURIHost)
	suite.NotContains(rd, common.RuntimeKeyRequestedAuthorizationDetails)
	suite.NotContains(rd, common.RuntimeKeyConsentedAuthorizationDetails)
	suite.NotContains(rd, common.RuntimeKeyConsentSessionToken)
	suite.NotContains(rd, common.RuntimeKeyInitiatorClientIP)
	suite.NotContains(rd, common.RuntimeKeyInitiatorUserAgent)
}

func ssoLoadCtx() *providers.NodeContext {
	return &providers.NodeContext{
		Context: session.WithSSOInputs(context.Background(),
			session.SSOInputs{FlowID: "flow-1", FlowVersion: 3}),
		ExecutionID:   "exec-2",
		CurrentNodeID: "session",
		RuntimeData: map[string]string{
			common.SSOCheckpointKey(common.RuntimeKeySSOSessionPresent, "session"): dataValueTrue,
			common.RuntimeKeySSOSessionHandle:                                      "handle-abc",
		},
		Application: providers.Application{ID: "app-456"},
	}
}

// TestFreshSave_PassesClientInfo verifies the save path hands the request's client metadata to the
// service so a newly established session records its device and IP.
func (suite *SessionExecutorTestSuite) TestFreshSave_PassesClientInfo() {
	sso := sessionmock.NewServiceMock(suite.T())
	var in session.SaveCheckpointInput
	captureSave(sso, &in, session.SaveCheckpointResult{Handle: "handle-xyz"})
	exec := suite.newExecutor(sso, suite.saveAuthnMock())
	client := session.ClientInfo{IP: "203.0.113.10", UserAgent: "Mozilla/5.0 (Macintosh) Chrome/140.0"}
	ctx := freshCtx()
	ctx.Context = sysContext.WithRequestMetadata(ctx.Context,
		sysContext.RequestMetadata{ClientIP: client.IP, UserAgent: client.UserAgent})

	_, err := exec.Execute(ctx)
	suite.Require().NoError(err)

	suite.Equal(client, in.ClientInfo)
}

// TestFreshSave_PrefersInitiatingClient verifies a decoupled sign-in (CIBA, Device Grant) records the
// client that started it, not the device that approved it.
func (suite *SessionExecutorTestSuite) TestFreshSave_PrefersInitiatingClient() {
	cases := []struct {
		name  string
		setup func(ctx *providers.NodeContext)
	}{
		{"RuntimeData", func(ctx *providers.NodeContext) {
			ctx.RuntimeData[common.RuntimeKeyInitiatorClientIP] = "203.0.113.30"
			ctx.RuntimeData[common.RuntimeKeyInitiatorUserAgent] = "curl/8.7.1"
		}},
		{"SharedRuntimeData", func(ctx *providers.NodeContext) {
			ctx.SharedRuntimeData = map[string]string{
				common.RuntimeKeyInitiatorClientIP:  "203.0.113.30",
				common.RuntimeKeyInitiatorUserAgent: "curl/8.7.1",
			}
		}},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			sso := sessionmock.NewServiceMock(suite.T())
			var in session.SaveCheckpointInput
			captureSave(sso, &in, session.SaveCheckpointResult{Handle: "handle-xyz"})
			exec := suite.newExecutor(sso, suite.saveAuthnMock())
			ctx := freshCtx()
			ctx.Context = sysContext.WithRequestMetadata(ctx.Context,
				sysContext.RequestMetadata{ClientIP: "198.51.100.7", UserAgent: "Mozilla/5.0 (iPhone) Safari/17.0"})
			tc.setup(ctx)

			_, err := exec.Execute(ctx)
			suite.Require().NoError(err)

			suite.Equal(session.ClientInfo{IP: "203.0.113.30", UserAgent: "curl/8.7.1"}, in.ClientInfo)
		})
	}
}

// TestSSOLoad_PassesClientInfo verifies the load path hands the request's client metadata to the
// service so a reused session records where it was last active.
func (suite *SessionExecutorTestSuite) TestSSOLoad_PassesClientInfo() {
	client := session.ClientInfo{IP: "198.51.100.7", UserAgent: "Mozilla/5.0 (iPhone) Safari/17.0"}
	sso := sessionmock.NewServiceMock(suite.T())
	sso.EXPECT().LoadCheckpoint(mock.Anything, mock.MatchedBy(func(in session.LoadCheckpointInput) bool {
		return in.ClientInfo == client
	})).Return(session.LoadCheckpointResult{
		Session: &session.Session{SessionID: "sess-1", SubjectID: "user-2", HandleID: "handle-abc"},
		Context: &session.SessionContext{
			SessionID: "sess-1",
			AuthUser: json.RawMessage(
				`{"default":{"entityReference":{"entityId":"user-2","ouId":"ou-9","type":"person"}}}`),
			ContextVersion: 1,
		},
		TokenFamilyID: "tfid-1",
	}, nil)
	exec := suite.newExecutor(sso, managermock.NewAuthnProviderManagerMock(suite.T()))
	ctx := ssoLoadCtx()
	ctx.Context = sysContext.WithRequestMetadata(ctx.Context,
		sysContext.RequestMetadata{ClientIP: client.IP, UserAgent: client.UserAgent})

	_, err := exec.Execute(ctx)
	suite.Require().NoError(err)
}

// TestSSOLoadThenSave_MarksTheSignIn covers an execution that reuses a session and then signs in again,
// as a step-up does: the load clears the mark, and the later save sets it, so the assertion reads the
// step-up's sign-in as this execution's.
func (suite *SessionExecutorTestSuite) TestSSOLoadThenSave_MarksTheSignIn() {
	sso := sessionmock.NewServiceMock(suite.T())
	sso.EXPECT().LoadCheckpoint(mock.Anything, mock.Anything).Return(session.LoadCheckpointResult{
		Session: &session.Session{
			SessionID: "sess-1", SubjectID: "user-1", HandleID: "handle-abc",
			AuthenticatedAt: time.Unix(1600000000, 0).UTC(),
		},
		Context: &session.SessionContext{
			SessionID: "sess-1",
			AuthUser: json.RawMessage(
				`{"default":{"entityReference":{"entityId":"user-1","ouId":"ou-1","type":"person"}}}`),
			ContextVersion: 1,
		},
	}, nil)
	var in session.SaveCheckpointInput
	captureSave(sso, &in, session.SaveCheckpointResult{
		Handle:                   "handle-abc",
		AuthenticatedAt:          time.Unix(1700000000, 0).UTC(),
		AuthenticatedAtRefreshed: true,
	})
	exec := suite.newExecutor(sso, suite.saveAuthnMock())

	loaded, err := exec.Execute(ssoLoadCtx())
	suite.Require().NoError(err)
	suite.Equal("", loaded.RuntimeData[common.RuntimeKeyAuthenticatedInExecution])

	// The engine merges the load's RuntimeData into the execution before the step-up's Session node runs.
	ctx := freshCtx()
	ctx.CurrentNodeID = "step_up_session"
	maps.Copy(ctx.RuntimeData, loaded.RuntimeData)
	saved, err := exec.Execute(ctx)
	suite.Require().NoError(err)

	suite.Equal("1700000000", saved.RuntimeData[common.RuntimeKeyAuthTime])
	suite.Equal(dataValueTrue, saved.RuntimeData[common.RuntimeKeyAuthenticatedInExecution])
}

// TestSSOLoad verifies the load path rehydrates the subject from the service-returned context, replays
// the snapshotted RuntimeData, and overrides auth_time from the lean session.
func (suite *SessionExecutorTestSuite) TestSSOLoad() {
	snapAuthUser := `{"default":{"entityReference":{"entityId":"user-2","ouId":"ou-9","type":"person"},` +
		`"attributes":{"attributes":{"email":{"value":"bob@example.com"}}}}}`
	sso := sessionmock.NewServiceMock(suite.T())
	sso.EXPECT().LoadCheckpoint(mock.Anything, mock.MatchedBy(func(in session.LoadCheckpointInput) bool {
		return in.Handle == "handle-abc" && in.Checkpoint == "session" && in.AppID == "app-456"
	})).Return(session.LoadCheckpointResult{
		Session: &session.Session{
			SessionID: "sess-1", SubjectID: "user-2", HandleID: "handle-abc",
			AuthenticatedAt:   time.Unix(1700000000, 0).UTC(),
			AbsoluteExpiresAt: time.Unix(1700028800, 0).UTC(),
		},
		Context: &session.SessionContext{
			SessionID: "sess-1",
			RuntimeData: map[string]string{
				"email":      "bob@example.com",
				"department": "eng",
				// A stale auth_time in the snapshot must be overridden by the session's value on load.
				common.RuntimeKeyAuthTime: "1600000000",
				// A stale fresh-sign-in flag in the snapshot must not survive the load.
				common.RuntimeKeyAuthenticatedInExecution: dataValueTrue,
			},
			AuthUser:       json.RawMessage(snapAuthUser),
			ContextVersion: 1,
		},
		TokenFamilyID: "tfid-1",
	}, nil)
	// The load path rehydrates the subject from the snapshot and never calls the provider.
	exec := suite.newExecutor(sso, managermock.NewAuthnProviderManagerMock(suite.T()))

	resp, err := exec.Execute(ssoLoadCtx())
	suite.Require().NoError(err)

	// The AuthUser is rehydrated verbatim from the snapshot.
	suite.True(resp.AuthUser.IsAuthenticated())
	au := resp.AuthUser
	raw, marshalErr := json.Marshal(&au)
	suite.Require().NoError(marshalErr)
	rendered := string(raw)
	suite.True(strings.Contains(rendered, `"entityId":"user-2"`), rendered)
	suite.True(strings.Contains(rendered, "bob@example.com"), rendered)
	// The snapshotted RuntimeData is replayed, including the in-flow-derived attribute.
	suite.Equal("bob@example.com", resp.RuntimeData["email"])
	suite.Equal("eng", resp.RuntimeData["department"])
	// auth_time comes from the lean session and wins over the stale snapshot copy.
	suite.Equal("1700000000", resp.RuntimeData[common.RuntimeKeyAuthTime])
	// The subject did not sign in during this execution, so max_age is checked strictly.
	suite.Equal("", resp.RuntimeData[common.RuntimeKeyAuthenticatedInExecution])
	// The reused session's handle is emitted, so the response returns it, with the end the session was
	// created with.
	suite.Equal("handle-abc", resp.EngineData[common.RuntimeKeySSOSessionHandle])
	suite.Equal("1700028800", resp.EngineData[common.RuntimeKeySSOSessionExpiresAt])
}

// TestSSOLoad_PassesForwardedReadsToService is the executor half of the reuse-path read reduction: the
// rows the SSO-Check node put on ForwardedData must reach the service, which then skips both reads.
func (suite *SessionExecutorTestSuite) TestSSOLoad_PassesForwardedReadsToService() {
	forwardedSession := &session.Session{SessionID: "sess-1", HandleID: "handle-abc"}
	forwardedContext := &session.SessionContext{
		SessionID: "sess-1", CheckpointID: "session", AuthUser: json.RawMessage("{}"),
	}

	sso := sessionmock.NewServiceMock(suite.T())
	sso.EXPECT().LoadCheckpoint(mock.Anything, mock.MatchedBy(func(in session.LoadCheckpointInput) bool {
		return in.Session == forwardedSession && in.Context == forwardedContext
	})).Return(session.LoadCheckpointResult{
		Session:       forwardedSession,
		Context:       forwardedContext,
		TokenFamilyID: "tfid-1",
	}, nil)
	exec := suite.newExecutor(sso, managermock.NewAuthnProviderManagerMock(suite.T()))

	ctx := ssoLoadCtx()
	ctx.ForwardedData = map[string]interface{}{
		common.ForwardedDataKeySSOSession:        forwardedSession,
		common.ForwardedDataKeySSOSessionContext: forwardedContext,
	}

	_, err := exec.Execute(ctx)

	suite.Require().NoError(err)
}

// TestSSOLoad_ForwardsNothingWhenAbsent covers a Session node reached without the paired SSO-Check
// node's handover: the service is asked to read both rows itself rather than being handed junk.
func (suite *SessionExecutorTestSuite) TestSSOLoad_ForwardsNothingWhenAbsent() {
	sso := sessionmock.NewServiceMock(suite.T())
	sso.EXPECT().LoadCheckpoint(mock.Anything, mock.MatchedBy(func(in session.LoadCheckpointInput) bool {
		return in.Session == nil && in.Context == nil
	})).Return(session.LoadCheckpointResult{
		Session: &session.Session{SessionID: "sess-1", HandleID: "handle-abc"},
		Context: &session.SessionContext{
			SessionID: "sess-1", CheckpointID: "session", AuthUser: json.RawMessage("{}"),
		},
		TokenFamilyID: "tfid-1",
	}, nil)
	exec := suite.newExecutor(sso, managermock.NewAuthnProviderManagerMock(suite.T()))

	ctx := ssoLoadCtx()
	ctx.ForwardedData = map[string]interface{}{"unrelated": 42}

	_, err := exec.Execute(ctx)

	suite.Require().NoError(err)
}

// TestSSOLoad_ErrorFailsFlow covers a load failure surfacing as a server error so the task-execution
// node fails the flow (the credential steps were already skipped).
func (suite *SessionExecutorTestSuite) TestSSOLoad_ErrorFailsFlow() {
	sso := sessionmock.NewServiceMock(suite.T())
	sso.EXPECT().LoadCheckpoint(mock.Anything, mock.Anything).
		Return(session.LoadCheckpointResult{}, errors.New("resolved session no longer exists"))
	exec := suite.newExecutor(sso, managermock.NewAuthnProviderManagerMock(suite.T()))

	_, err := exec.Execute(ssoLoadCtx())

	suite.Require().Error(err)
	suite.Contains(err.Error(), "failed to load SSO checkpoint")
}

// TestSSOLoad_RehydrateErrorFailsFlow covers an unparseable AuthUser snapshot: the executor cannot
// reconstruct the subject, so the flow fails.
func (suite *SessionExecutorTestSuite) TestSSOLoad_RehydrateErrorFailsFlow() {
	sso := sessionmock.NewServiceMock(suite.T())
	sso.EXPECT().LoadCheckpoint(mock.Anything, mock.Anything).Return(session.LoadCheckpointResult{
		Session:       &session.Session{SessionID: "sess-1", HandleID: "handle-abc"},
		Context:       &session.SessionContext{SessionID: "sess-1", AuthUser: json.RawMessage("not-json")},
		TokenFamilyID: "tfid-1",
	}, nil)
	exec := suite.newExecutor(sso, managermock.NewAuthnProviderManagerMock(suite.T()))

	_, err := exec.Execute(ssoLoadCtx())

	suite.Require().Error(err)
	suite.Contains(err.Error(), "failed to load SSO checkpoint")
}

// TestSanitizeSnapshotRuntimeData_DropsRequestScopedReauthKeys pins that the two keys stating what
// the establishing app demanded of this authentication stay out of the durable snapshot. Replaying
// either onto a later join imposes that demand on an app that never asked: the snapshot is merged
// over the live request, so a stale force_reauth re-prompts every reuse and a stale max_age fails
// the assurance check now that auth_time comes from the session rather than the current time.
func (suite *SessionExecutorTestSuite) TestSanitizeSnapshotRuntimeData_DropsRequestScopedReauthKeys() {
	sanitized := sanitizeSnapshotRuntimeData(map[string]string{
		common.RuntimeKeyForceReauth:              "true",
		common.RuntimeKeyMaxAge:                   "60",
		common.RuntimeKeySilentAuthOnly:           "true",
		common.RuntimeKeyAuthenticatedInExecution: dataValueTrue,
		"keep_me": "value",
	})

	_, hasForceReauth := sanitized[common.RuntimeKeyForceReauth]
	suite.False(hasForceReauth, "force_reauth belongs to one request and must not be persisted")
	_, hasMaxAge := sanitized[common.RuntimeKeyMaxAge]
	suite.False(hasMaxAge, "max_age belongs to one request and must not be persisted")
	_, hasSilent := sanitized[common.RuntimeKeySilentAuthOnly]
	suite.False(hasSilent, "the silent marker belongs to one request and must not be persisted")
	_, hasFresh := sanitized[common.RuntimeKeyAuthenticatedInExecution]
	suite.False(hasFresh, "a sign-in in this execution must not read as fresh on a later reuse")
	suite.Equal("value", sanitized["keep_me"], "unrelated runtime data must still be snapshotted")
}

func (suite *SessionExecutorTestSuite) TestSanitizeSnapshotRuntimeData_DropsPendingFailureReason() {
	sanitized := sanitizeSnapshotRuntimeData(map[string]string{
		"failureReasonJSON": `{"code":"FET-1118"}`,
		"keep_me":           "value",
	})

	suite.NotContains(sanitized, "failureReasonJSON")
	suite.Equal("value", sanitized["keep_me"])
}

func (suite *SessionExecutorTestSuite) TestFreshSave_LeavesExtensionDataOutOfTheSnapshot() {
	ctx := freshCtx()
	ctx.RuntimeData["extension.risk_check.riskScore"] = "12"
	ctx.RuntimeData["extension.risk_check.email"] = "svc@example.com"
	ctx.RuntimeData[common.ExtensionAttemptCountKey("risk_check")] = "1"
	ctx.RuntimeData["failureReason"] = "flow-owned"
	sso := sessionmock.NewServiceMock(suite.T())
	var in session.SaveCheckpointInput
	captureSave(sso, &in, session.SaveCheckpointResult{Handle: "handle-xyz"})
	exec := suite.newExecutor(sso, suite.saveAuthnMock())

	_, err := exec.Execute(ctx)
	suite.Require().NoError(err)

	for key := range in.RuntimeData {
		suite.False(strings.HasPrefix(key, common.ExtensionDataKeyPrefix), "%s entered the snapshot", key)
	}
	suite.NotContains(in.RuntimeData, common.ExtensionAttemptCountKey("risk_check"))
	suite.Equal("alice@example.com", in.RuntimeData["email"], "the flow's own data is still snapshotted")
	suite.Equal("flow-owned", in.RuntimeData["failureReason"], "a key named failureReason is not special")
}

// TestFreshSave_PublishesSessionID verifies a save publishes the session id on RuntimeData, and not
// on the transport channel the handle uses.
func (suite *SessionExecutorTestSuite) TestFreshSave_PublishesSessionID() {
	sso := sessionmock.NewServiceMock(suite.T())
	var in session.SaveCheckpointInput
	captureSave(sso, &in, session.SaveCheckpointResult{Handle: "handle-xyz", SessionID: "sess-1"})
	exec := suite.newExecutor(sso, suite.saveAuthnMock())

	resp, err := exec.Execute(freshCtx())
	suite.Require().NoError(err)

	suite.Equal("sess-1", resp.RuntimeData[common.RuntimeKeySSOSessionID])
	suite.NotContains(resp.EngineData, common.RuntimeKeySSOSessionID)
}

// TestSSOLoad_PublishesSessionIDFromSessionNotSnapshot verifies the load path publishes the id of the
// session in force, overriding any copy replayed from the snapshot.
func (suite *SessionExecutorTestSuite) TestSSOLoad_PublishesSessionIDFromSessionNotSnapshot() {
	snapAuthUser := `{"default":{"entityReference":{"entityId":"user-2","ouId":"ou-9","type":"person"},` +
		`"attributes":{"attributes":{"email":{"value":"bob@example.com"}}}}}`
	sso := sessionmock.NewServiceMock(suite.T())
	sso.EXPECT().LoadCheckpoint(mock.Anything, mock.Anything).Return(session.LoadCheckpointResult{
		Session: &session.Session{
			SessionID: "sess-live", SubjectID: "user-2", HandleID: "handle-abc",
			AuthenticatedAt: time.Unix(1700000000, 0).UTC(),
		},
		Context: &session.SessionContext{
			SessionID: "sess-live",
			RuntimeData: map[string]string{
				"email":                       "bob@example.com",
				common.RuntimeKeySSOSessionID: "sess-stale",
			},
			AuthUser:       json.RawMessage(snapAuthUser),
			ContextVersion: 1,
		},
		TokenFamilyID: "tfid-1",
	}, nil)
	exec := suite.newExecutor(sso, managermock.NewAuthnProviderManagerMock(suite.T()))

	resp, err := exec.Execute(ssoLoadCtx())
	suite.Require().NoError(err)

	suite.Equal("sess-live", resp.RuntimeData[common.RuntimeKeySSOSessionID])
}

// TestSanitizeSnapshotRuntimeData_DropsSSOSessionKeys verifies the session id and the session's end never
// enter a snapshot, so a reuse publishes the values of the session it loads, not replayed copies.
func (suite *SessionExecutorTestSuite) TestSanitizeSnapshotRuntimeData_DropsSSOSessionKeys() {
	for _, key := range []string{common.RuntimeKeySSOSessionID, common.RuntimeKeySSOSessionExpiresAt} {
		suite.Run(key, func() {
			sanitized := sanitizeSnapshotRuntimeData(map[string]string{key: "value-1", "keep_me": "value"})

			suite.NotContains(sanitized, key)
			suite.Equal("value", sanitized["keep_me"])
		})
	}
}

func (suite *SessionExecutorTestSuite) TestSanitizeSnapshotRuntimeData_DropsRequestKeys() {
	for _, key := range []string{
		common.RuntimeKeyRequestedAuthClasses,
		common.RuntimeKeyForceConsentReprompt,
		common.RuntimeKeyCallbackType,
		common.RuntimeKeyBindingMessage,
		common.RuntimeKeyConsentedAttributes,
		common.RuntimeKeyConsentedPermissions,
		authorizedPermissionsKey,
		common.RuntimeKeyOUID,
		common.RuntimeKeyAuthTime,
		common.RuntimeKeyOIDCNonce,
		common.RuntimeKeyOTPAttemptCount,
		common.RuntimeKeyMagicLinkUsedJti,
		runtimePasskeyChallenge,
	} {
		suite.Run(key, func() {
			sanitized := sanitizeSnapshotRuntimeData(map[string]string{key: "value-1", "keep_me": "value"})

			suite.NotContains(sanitized, key)
			suite.Equal("value", sanitized["keep_me"])
		})
	}
}

func (suite *SessionExecutorTestSuite) TestSanitizeSnapshotRuntimeData_KeepsSessionAndFlowNamedKeys() {
	runtimeData := map[string]string{
		userAttributeUserID:                    "user-1",
		common.RuntimeKeySelectedAuthClass:     "class-a",
		common.RuntimeKeyExternalIdentity:      `{"claims":{"sub":"ext-1"}}`,
		common.RuntimeKeySessionAttributes:     `{"email":"alice@example.com"}`,
		common.RuntimeKeySessionGroupIDs:       "group-1 group-2",
		common.RuntimeKeySessionDirectGroupIDs: "group-1",
		common.RuntimeKeySessionRoleIDs:        "role-1",
		common.RuntimeKeyMappedPermissions:     `[]`,
		// Named by the flow: a verified contact under its attribute name, and an HTTP request output.
		common.AttributeMobileNumber: "+15550100",
		"riskScore":                  "12",
	}

	suite.Equal(runtimeData, sanitizeSnapshotRuntimeData(runtimeData))
}

// TestEveryRuntimeKeyHasASnapshotDecision fails on a RuntimeKey constant that is not in exactly one of
// sessionRuntimeKeys and requestRuntimeKeys, so a new key cannot be added without deciding whether a
// reused session carries it.
func (suite *SessionExecutorTestSuite) TestEveryRuntimeKeyHasASnapshotDecision() {
	file, err := parser.ParseFile(token.NewFileSet(), "../common/constants.go", nil, 0)
	suite.Require().NoError(err)

	var undecided []string
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			valueSpec, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range valueSpec.Names {
				if !strings.HasPrefix(name.Name, "RuntimeKey") || i >= len(valueSpec.Values) {
					continue
				}
				literal, ok := valueSpec.Values[i].(*ast.BasicLit)
				suite.Require().True(ok, "%s is not a string literal", name.Name)
				key, err := strconv.Unquote(literal.Value)
				suite.Require().NoError(err)
				_, inSession := sessionRuntimeKeys[key]
				_, inRequest := requestRuntimeKeys[key]
				if inSession == inRequest {
					undecided = append(undecided, name.Name)
				}
			}
		}
	}
	suite.Empty(undecided, "list each key in exactly one of sessionRuntimeKeys and requestRuntimeKeys")
	for key := range sessionRuntimeKeys {
		suite.NotContains(requestRuntimeKeys, key)
	}
}

// TestFreshSave_SkippedClearsCarriedSessionID covers a save declined for a subject mismatch: a session
// id carried from an earlier node is blanked (not dropped, since the engine merges by overwriting).
func (suite *SessionExecutorTestSuite) TestFreshSave_SkippedClearsCarriedSessionID() {
	sso := sessionmock.NewServiceMock(suite.T())
	sso.EXPECT().SaveCheckpoint(mock.Anything, mock.Anything).
		Return(session.SaveCheckpointResult{Skipped: true}, nil)
	exec := suite.newExecutor(sso, suite.saveAuthnMock())
	ctx := freshCtx()
	ctx.RuntimeData[common.RuntimeKeySSOSessionID] = "sess-other-subject"

	resp, err := exec.Execute(ctx)
	suite.Require().NoError(err)

	published, present := resp.RuntimeData[common.RuntimeKeySSOSessionID]
	suite.True(present, "the key must be republished so the merge overwrites the carried value")
	suite.Empty(published)
}

// TestFreshSave_TokenFamily covers the family each join offers and the one its grant carries.
func (suite *SessionExecutorTestSuite) TestFreshSave_TokenFamily() {
	held := session.SaveCheckpointResult{Handle: "handle-abc", TokenFamilyID: "tfid-held"}
	saveErr := errors.New("db down")
	cases := []struct {
		name          string
		earlierFamily string
		result        session.SaveCheckpointResult
		err           error
		wantFamily    string
		wantOffered   bool
	}{
		{name: "carries the held family", result: held, wantFamily: "tfid-held"},
		{name: "failed save carries the offered family", err: saveErr, wantOffered: true},
		{name: "later join carries the held family", earlierFamily: "tfid-earlier", result: held,
			wantFamily: "tfid-held"},
		{name: "later failed save keeps the earlier family", earlierFamily: "tfid-earlier", err: saveErr},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			sso := sessionmock.NewServiceMock(suite.T())
			var in session.SaveCheckpointInput
			sso.EXPECT().SaveCheckpoint(mock.Anything, mock.Anything).
				Run(func(_ context.Context, saveIn session.SaveCheckpointInput) { in = saveIn }).
				Return(tc.result, tc.err)
			exec := suite.newExecutor(sso, suite.saveAuthnMock())
			ctx := freshCtx()
			ctx.RuntimeData[common.RuntimeKeyTokenFamilyID] = tc.earlierFamily

			resp, err := exec.Execute(ctx)
			suite.Require().NoError(err)

			suite.NotEmpty(in.TokenFamilyID)
			suite.NotEqual(tc.earlierFamily, in.TokenFamilyID, "each join offers a fresh family")
			want := tc.wantFamily
			if tc.wantOffered {
				want = in.TokenFamilyID
			}
			// The engine merges by overwriting, so a join that publishes no family keeps the earlier one.
			family, published := resp.RuntimeData[common.RuntimeKeyTokenFamilyID]
			suite.Equal(want != "", published)
			suite.Equal(want, family)
		})
	}
}

// TestSSOLoad_PublishesTheParticipantsTokenFamily covers a reuse: the grant carries the participant's family.
func (suite *SessionExecutorTestSuite) TestSSOLoad_PublishesTheParticipantsTokenFamily() {
	sso := sessionmock.NewServiceMock(suite.T())
	sso.EXPECT().LoadCheckpoint(mock.Anything, mock.MatchedBy(func(in session.LoadCheckpointInput) bool {
		return in.TokenFamilyID != ""
	})).Return(session.LoadCheckpointResult{
		Session: &session.Session{SessionID: "sess-1", SubjectID: "user-2", HandleID: "handle-abc"},
		Context: &session.SessionContext{
			SessionID:      "sess-1",
			RuntimeData:    map[string]string{common.RuntimeKeyTokenFamilyID: "tfid-stale"},
			AuthUser:       json.RawMessage("{}"),
			ContextVersion: 1,
		},
		TokenFamilyID: "tfid-held",
	}, nil)
	exec := suite.newExecutor(sso, managermock.NewAuthnProviderManagerMock(suite.T()))

	resp, err := exec.Execute(ssoLoadCtx())
	suite.Require().NoError(err)

	suite.Equal("tfid-held", resp.RuntimeData[common.RuntimeKeyTokenFamilyID])
}
