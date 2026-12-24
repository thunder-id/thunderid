// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package flowmgt

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/suite"

	flowconfig "github.com/thunder-id/thunderid/internal/flow/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

type FlowConfigHandlerTestSuite struct {
	suite.Suite
	handler *FlowConfigHandler
}

func TestFlowConfigHandlerTestSuite(t *testing.T) {
	suite.Run(t, new(FlowConfigHandlerTestSuite))
}

func (s *FlowConfigHandlerTestSuite) SetupTest() {
	s.handler = NewFlowConfigHandler()
}

func (s *FlowConfigHandlerTestSuite) TestDecode_NilInput() {
	result, err := s.handler.Decode(nil)
	s.NoError(err)
	s.Equal(flowconfig.FlowSectionConfig{}, result)
}

func (s *FlowConfigHandlerTestSuite) TestDecode_EmptyBytes() {
	result, err := s.handler.Decode(json.RawMessage{})
	s.NoError(err)
	s.Equal(flowconfig.FlowSectionConfig{}, result)
}

func (s *FlowConfigHandlerTestSuite) TestDecode_ValidJSON() {
	raw := json.RawMessage(`{"authFlow":{"defaultHandle":"my-auth","expirySeconds":900}}`)

	result, err := s.handler.Decode(raw)
	s.Require().NoError(err)

	cfg, ok := result.(flowconfig.FlowSectionConfig)
	s.Require().True(ok)
	s.Equal("my-auth", cfg.AuthFlow.DefaultHandle)
	s.Equal(int64(900), cfg.AuthFlow.ExpirySeconds)
}

// A configuration written before the secret regeneration flow was removed still loads: the entry that
// named it is ignored and the rest of the section stands.
func (s *FlowConfigHandlerTestSuite) TestDecode_IgnoresRemovedSecretRegenerationFlow() {
	raw := json.RawMessage(`{"secretRegenerationFlow":{"defaultHandle":"default-secret-regeneration-flow"},` +
		`"agentOnboardingFlow":{"defaultHandle":"default-agent-onboarding-flow"}}`)

	result, err := s.handler.Decode(raw)
	s.Require().NoError(err)

	cfg, ok := result.(flowconfig.FlowSectionConfig)
	s.Require().True(ok)
	s.Equal(flowconfig.FlowSectionConfig{
		AgentOnboardingFlow: flowconfig.FlowTypeConfig{DefaultHandle: "default-agent-onboarding-flow"},
	}, cfg)
	s.Require().NoError(s.handler.Validate(context.Background(), cfg, nil, nil))
}

func (s *FlowConfigHandlerTestSuite) TestDecode_InvalidJSON() {
	_, err := s.handler.Decode(json.RawMessage(`{invalid`))
	s.Error(err)
}

func (s *FlowConfigHandlerTestSuite) TestValidate_WrongType() {
	err := s.handler.Validate(context.Background(), "not-a-config", nil, nil)
	s.Error(err)
}

func (s *FlowConfigHandlerTestSuite) TestValidate_NegativeExpiry() {
	cfg := flowconfig.FlowSectionConfig{
		AuthFlow: flowconfig.FlowTypeConfig{ExpirySeconds: -1},
	}
	err := s.handler.Validate(context.Background(), cfg, nil, nil)
	s.Error(err)
}

func (s *FlowConfigHandlerTestSuite) TestValidate_ValidConfig() {
	cfg := flowconfig.FlowSectionConfig{
		AuthFlow:         flowconfig.FlowTypeConfig{DefaultHandle: "", ExpirySeconds: 1800},
		RegistrationFlow: flowconfig.FlowTypeConfig{ExpirySeconds: 3600},
		RecoveryFlow:     flowconfig.FlowTypeConfig{ExpirySeconds: 1800},
		SignOutFlow:      flowconfig.FlowTypeConfig{ExpirySeconds: 1800},
	}
	err := s.handler.Validate(context.Background(), cfg, nil, nil)
	s.NoError(err)
}

func (s *FlowConfigHandlerTestSuite) TestValidate_DefaultReturnURL() {
	for _, value := range []string{"https://app.example.com", "https://app.example.com:8443/home"} {
		cfg := flowconfig.FlowSectionConfig{DefaultReturnURL: value}
		s.NoError(s.handler.Validate(context.Background(), cfg, nil, nil), value)
	}
}

func (s *FlowConfigHandlerTestSuite) TestValidate_DefaultReturnURLNotAbsolute() {
	for _, value := range []string{
		"/signin", "app.example.com", "https://", "https://:443", "javascript://example.com/%0aalert(1)",
		"data://example.com/text", "https://user:secret@app.example.com",
		"https://app.example.com:65536",
	} {
		cfg := flowconfig.FlowSectionConfig{DefaultReturnURL: value}
		s.Error(s.handler.Validate(context.Background(), cfg, nil, nil), value)
	}
}

func (s *FlowConfigHandlerTestSuite) TestValidate_HandleValidatorCalled() {
	called := false
	s.handler.SetHandleValidator(func(_ context.Context, handle string, _ providers.FlowType) bool {
		called = true
		return handle == "valid-handle"
	})

	cfg := flowconfig.FlowSectionConfig{
		AuthFlow: flowconfig.FlowTypeConfig{DefaultHandle: "valid-handle"},
	}
	err := s.handler.Validate(context.Background(), cfg, nil, nil)
	s.NoError(err)
	s.True(called)
}

func (s *FlowConfigHandlerTestSuite) TestValidate_HandleValidatorRejectsUnknown() {
	s.handler.SetHandleValidator(func(_ context.Context, _ string, _ providers.FlowType) bool {
		return false
	})

	cfg := flowconfig.FlowSectionConfig{
		SignOutFlow: flowconfig.FlowTypeConfig{DefaultHandle: "nonexistent"},
	}
	err := s.handler.Validate(context.Background(), cfg, nil, nil)
	s.Error(err)
}

// Each per-purpose entry names a flow of one type: the attribute verification, credential reset and agent owner
// verification entries administrator-initiated flows, not ADMINISTRATION, and the self attribute verification entry
// the SELF flow applications start for the signed-in user. Their handles are checked against that type.
func (s *FlowConfigHandlerTestSuite) TestValidate_PerPurposeEntriesCheckTheirFlowType() {
	for _, test := range []struct {
		key      string
		handle   string
		flowType providers.FlowType
		cfg      flowconfig.FlowSectionConfig
	}{
		{"adminAttributeVerificationFlow", "default-admin-attribute-verification-flow",
			providers.FlowTypeAdminInitiated,
			flowconfig.FlowSectionConfig{AdminAttributeVerificationFlow: flowconfig.FlowTypeConfig{
				DefaultHandle: "default-admin-attribute-verification-flow"}}},
		{"adminUserCredentialResetFlow", "default-admin-user-credential-reset-flow",
			providers.FlowTypeAdminInitiated,
			flowconfig.FlowSectionConfig{AdminUserCredentialResetFlow: flowconfig.FlowTypeConfig{
				DefaultHandle: "default-admin-user-credential-reset-flow"}}},
		{"adminAgentCredentialResetFlow", "default-admin-agent-credential-reset-flow",
			providers.FlowTypeAdminInitiated,
			flowconfig.FlowSectionConfig{AdminAgentCredentialResetFlow: flowconfig.FlowTypeConfig{
				DefaultHandle: "default-admin-agent-credential-reset-flow"}}},
		{"adminAgentOwnerVerificationFlow", "default-admin-agent-owner-verification-flow",
			providers.FlowTypeAdminInitiated,
			flowconfig.FlowSectionConfig{AdminAgentOwnerVerificationFlow: flowconfig.FlowTypeConfig{
				DefaultHandle: "default-admin-agent-owner-verification-flow"}}},
		{"selfAttributeVerificationFlow", "acme-self-attribute-verification",
			providers.FlowTypeSelf,
			flowconfig.FlowSectionConfig{SelfAttributeVerificationFlow: flowconfig.FlowTypeConfig{
				DefaultHandle: "acme-self-attribute-verification"}}},
	} {
		s.Run(test.key, func() {
			var gotHandle string
			var gotType providers.FlowType
			s.handler.SetHandleValidator(func(_ context.Context, handle string, flowType providers.FlowType) bool {
				gotHandle, gotType = handle, flowType
				return flowType == test.flowType
			})

			s.Require().NoError(s.handler.Validate(context.Background(), test.cfg, nil, nil))
			s.Equal(test.handle, gotHandle)
			s.Equal(test.flowType, gotType)

			s.handler.SetHandleValidator(func(_ context.Context, _ string, _ providers.FlowType) bool { return false })
			s.ErrorContains(s.handler.Validate(context.Background(), test.cfg, nil, nil), test.key+".defaultHandle")
		})
	}
}

// The self attribute verification flow expires on selfFlow.expirySeconds, so an expiry on its own entry is refused
// rather than stored unused.
func (s *FlowConfigHandlerTestSuite) TestValidate_SelfAttributeVerificationFlowRefusesExpiry() {
	cfg := flowconfig.FlowSectionConfig{SelfAttributeVerificationFlow: flowconfig.FlowTypeConfig{ExpirySeconds: 600}}

	s.ErrorContains(s.handler.Validate(context.Background(), cfg, nil, nil),
		"selfAttributeVerificationFlow.expirySeconds")
}

func (s *FlowConfigHandlerTestSuite) TestValidate_NoValidatorSkipsHandleCheck() {
	cfg := flowconfig.FlowSectionConfig{
		AuthFlow: flowconfig.FlowTypeConfig{DefaultHandle: "any-handle"},
	}
	err := s.handler.Validate(context.Background(), cfg, nil, nil)
	s.NoError(err)
}

func (s *FlowConfigHandlerTestSuite) TestMerge_WritableWins() {
	ro := flowconfig.FlowSectionConfig{
		AuthFlow: flowconfig.FlowTypeConfig{DefaultHandle: "ro-handle", ExpirySeconds: 1800},
	}
	wr := flowconfig.FlowSectionConfig{
		AuthFlow: flowconfig.FlowTypeConfig{DefaultHandle: "wr-handle", ExpirySeconds: 900},
	}

	result := s.handler.Merge(ro, wr).(flowconfig.FlowSectionConfig)
	s.Equal("wr-handle", result.AuthFlow.DefaultHandle)
	s.Equal(int64(900), result.AuthFlow.ExpirySeconds)
}

func (s *FlowConfigHandlerTestSuite) TestMerge_ReadOnlyFallsBackWhenWritableZero() {
	ro := flowconfig.FlowSectionConfig{
		AuthFlow: flowconfig.FlowTypeConfig{DefaultHandle: "ro-handle", ExpirySeconds: 1800},
	}
	wr := flowconfig.FlowSectionConfig{
		AuthFlow: flowconfig.FlowTypeConfig{DefaultHandle: "", ExpirySeconds: 0},
	}

	result := s.handler.Merge(ro, wr).(flowconfig.FlowSectionConfig)
	s.Equal("ro-handle", result.AuthFlow.DefaultHandle)
	s.Equal(int64(1800), result.AuthFlow.ExpirySeconds)
}

func (s *FlowConfigHandlerTestSuite) TestMerge_DefaultReturnURL() {
	ro := flowconfig.FlowSectionConfig{DefaultReturnURL: "https://ro.example.com"}

	result := s.handler.Merge(ro, flowconfig.FlowSectionConfig{}).(flowconfig.FlowSectionConfig)
	s.Equal("https://ro.example.com", result.DefaultReturnURL)

	wr := flowconfig.FlowSectionConfig{DefaultReturnURL: "https://wr.example.com"}
	result = s.handler.Merge(ro, wr).(flowconfig.FlowSectionConfig)
	s.Equal("https://wr.example.com", result.DefaultReturnURL)
}

func (s *FlowConfigHandlerTestSuite) TestMerge_NilInputsReturnZero() {
	result := s.handler.Merge(nil, nil).(flowconfig.FlowSectionConfig)
	s.Equal(flowconfig.FlowSectionConfig{}, result)
}

func (s *FlowConfigHandlerTestSuite) TestMergeFlowTypeConfig_WritableHandleWins() {
	ro := flowconfig.FlowTypeConfig{DefaultHandle: "ro", ExpirySeconds: 500}
	wr := flowconfig.FlowTypeConfig{DefaultHandle: "wr", ExpirySeconds: 0}

	merged := mergeFlowTypeConfig(ro, wr)
	s.Equal("wr", merged.DefaultHandle)
	s.Equal(int64(500), merged.ExpirySeconds)
}

func (s *FlowConfigHandlerTestSuite) TestMergeFlowTypeConfig_WritableExpiryWins() {
	ro := flowconfig.FlowTypeConfig{DefaultHandle: "ro", ExpirySeconds: 500}
	wr := flowconfig.FlowTypeConfig{DefaultHandle: "", ExpirySeconds: 900}

	merged := mergeFlowTypeConfig(ro, wr)
	s.Equal("ro", merged.DefaultHandle)
	s.Equal(int64(900), merged.ExpirySeconds)
}

// ---------------------------------------------------------------------------
// Administration flows
// ---------------------------------------------------------------------------

// Agent onboarding is an administration flow, so its handle is checked against the
// same flow type rather than against a registration or onboarding flow.
func (s *FlowConfigHandlerTestSuite) TestValidate_AgentOnboardingHandleCheckedAgainstAdministration() {
	var gotType providers.FlowType
	s.handler.SetHandleValidator(func(_ context.Context, _ string, flowType providers.FlowType) bool {
		gotType = flowType
		return true
	})
	cfg := flowconfig.FlowSectionConfig{
		AgentOnboardingFlow: flowconfig.FlowTypeConfig{DefaultHandle: "default-agent-onboarding-flow"},
	}

	s.Require().NoError(s.handler.Validate(context.Background(), cfg, nil, nil))
	s.Equal(providers.FlowTypeAdministration, gotType)
}

func (s *FlowConfigHandlerTestSuite) TestValidate_AgentOnboardingHandleRejectedWhenNotAdministration() {
	s.handler.SetHandleValidator(func(_ context.Context, _ string, _ providers.FlowType) bool {
		return false
	})
	cfg := flowconfig.FlowSectionConfig{
		AgentOnboardingFlow: flowconfig.FlowTypeConfig{DefaultHandle: "not-an-admin-flow"},
	}

	err := s.handler.Validate(context.Background(), cfg, nil, nil)

	s.Require().Error(err)
	s.Contains(err.Error(), "agentOnboardingFlow.defaultHandle")
}

func (s *FlowConfigHandlerTestSuite) TestValidate_LifecycleHandlesCheckedAgainstAdministration() {
	gotTypes := map[string]providers.FlowType{}
	s.handler.SetHandleValidator(func(_ context.Context, handle string, flowType providers.FlowType) bool {
		gotTypes[handle] = flowType
		return true
	})
	cfg := flowconfig.FlowSectionConfig{
		UserUnlockFlow:           flowconfig.FlowTypeConfig{DefaultHandle: "user-unlock"},
		UserSuspendFlow:          flowconfig.FlowTypeConfig{DefaultHandle: "user-suspend"},
		UserUnsuspendFlow:        flowconfig.FlowTypeConfig{DefaultHandle: "user-unsuspend"},
		AgentUnlockFlow:          flowconfig.FlowTypeConfig{DefaultHandle: "agent-unlock"},
		AgentSuspendFlow:         flowconfig.FlowTypeConfig{DefaultHandle: "agent-suspend"},
		AgentUnsuspendFlow:       flowconfig.FlowTypeConfig{DefaultHandle: "agent-unsuspend"},
		ApplicationSuspendFlow:   flowconfig.FlowTypeConfig{DefaultHandle: "application-suspend"},
		ApplicationUnsuspendFlow: flowconfig.FlowTypeConfig{DefaultHandle: "application-unsuspend"},
	}

	s.Require().NoError(s.handler.Validate(context.Background(), cfg, nil, nil))
	s.Equal(map[string]providers.FlowType{
		"user-unlock":           providers.FlowTypeAdministration,
		"user-suspend":          providers.FlowTypeAdministration,
		"user-unsuspend":        providers.FlowTypeAdministration,
		"agent-unlock":          providers.FlowTypeAdministration,
		"agent-suspend":         providers.FlowTypeAdministration,
		"agent-unsuspend":       providers.FlowTypeAdministration,
		"application-suspend":   providers.FlowTypeAdministration,
		"application-unsuspend": providers.FlowTypeAdministration,
	}, gotTypes)
}

// An operator can repoint agent onboarding at their own administration flow through the writable
// layer, and an empty writable layer leaves the declarative default standing.
func (s *FlowConfigHandlerTestSuite) TestMerge_AgentOnboardingHandleOverlays() {
	ro := flowconfig.FlowSectionConfig{
		AgentOnboardingFlow: flowconfig.FlowTypeConfig{DefaultHandle: "default-agent-onboarding-flow"},
	}

	overridden, ok := s.handler.Merge(ro, flowconfig.FlowSectionConfig{
		AgentOnboardingFlow: flowconfig.FlowTypeConfig{DefaultHandle: "acme-agent-onboarding"},
	}).(flowconfig.FlowSectionConfig)
	s.Require().True(ok)
	s.Equal("acme-agent-onboarding", overridden.AgentOnboardingFlow.DefaultHandle)

	kept, _ := s.handler.Merge(ro, flowconfig.FlowSectionConfig{}).(flowconfig.FlowSectionConfig)
	s.Equal("default-agent-onboarding-flow", kept.AgentOnboardingFlow.DefaultHandle)
}

// A self attribute verification flow set through the writable layer replaces the declarative one, and an empty
// writable layer leaves it standing.
func (s *FlowConfigHandlerTestSuite) TestMerge_SelfAttributeVerificationHandleOverlays() {
	ro := flowconfig.FlowSectionConfig{SelfAttributeVerificationFlow: flowconfig.FlowTypeConfig{
		DefaultHandle: "default-self-attribute-verification-flow"}}

	overridden, ok := s.handler.Merge(ro, flowconfig.FlowSectionConfig{
		SelfAttributeVerificationFlow: flowconfig.FlowTypeConfig{DefaultHandle: "acme-self-attribute-verification"},
	}).(flowconfig.FlowSectionConfig)
	s.Require().True(ok)
	s.Equal("acme-self-attribute-verification", overridden.SelfAttributeVerificationFlow.DefaultHandle)

	kept, _ := s.handler.Merge(ro, flowconfig.FlowSectionConfig{}).(flowconfig.FlowSectionConfig)
	s.Equal("default-self-attribute-verification-flow", kept.SelfAttributeVerificationFlow.DefaultHandle)
}

// everyAdministrationFlow names a handle, prefixed with prefix, for every administration flow.
func everyAdministrationFlow(prefix string) flowconfig.FlowSectionConfig {
	handle := func(name string) flowconfig.FlowTypeConfig {
		return flowconfig.FlowTypeConfig{DefaultHandle: prefix + "-" + name}
	}
	return flowconfig.FlowSectionConfig{
		AdminAttributeVerificationFlow:  handle("admin-attribute-verification"),
		AdminUserCredentialResetFlow:    handle("admin-user-credential-reset"),
		AdminAgentCredentialResetFlow:   handle("admin-agent-credential-reset"),
		AdminAgentOwnerVerificationFlow: handle("agent-owner-verification"),
		UserUnlockFlow:                  handle("user-unlock"),
		UserSuspendFlow:                 handle("user-suspend"),
		UserUnsuspendFlow:               handle("user-unsuspend"),
		AgentUnlockFlow:                 handle("agent-unlock"),
		AgentSuspendFlow:                handle("agent-suspend"),
		AgentUnsuspendFlow:              handle("agent-unsuspend"),
		ApplicationSuspendFlow:          handle("application-suspend"),
		ApplicationUnsuspendFlow:        handle("application-unsuspend"),
	}
}

func (s *FlowConfigHandlerTestSuite) TestMerge_CarriesEveryAdministrationFlow() {
	ro := everyAdministrationFlow("ro")

	merged, ok := s.handler.Merge(ro, flowconfig.FlowSectionConfig{}).(flowconfig.FlowSectionConfig)

	s.Require().True(ok)
	s.Equal(ro, merged)
}

func (s *FlowConfigHandlerTestSuite) TestMerge_WritableWinsForEveryAdministrationFlow() {
	wr := everyAdministrationFlow("wr")
	ro := everyAdministrationFlow("ro")

	merged, ok := s.handler.Merge(ro, wr).(flowconfig.FlowSectionConfig)

	s.Require().True(ok)
	s.Equal(wr, merged)
}

func (s *FlowConfigHandlerTestSuite) TestValidate_PassesRequestContextToHandleValidator() {
	type ctxKey struct{}
	var got context.Context
	s.handler.SetHandleValidator(func(ctx context.Context, _ string, _ providers.FlowType) bool {
		got = ctx
		return true
	})
	cfg := flowconfig.FlowSectionConfig{
		AuthFlow: flowconfig.FlowTypeConfig{DefaultHandle: "basic-login"},
	}
	ctx := context.WithValue(context.Background(), ctxKey{}, "org-deployment")

	s.Require().NoError(s.handler.Validate(ctx, cfg, nil, nil))
	s.Equal("org-deployment", got.Value(ctxKey{}))
}

// Self and administrator-initiated flows configure expiry only; each start names its flow.
func (s *FlowConfigHandlerTestSuite) TestHandleNamedFlowConfiguration() {
	for _, test := range []struct {
		key    string
		handle string
		with   func(flowconfig.FlowTypeConfig) flowconfig.FlowSectionConfig
		get    func(flowconfig.FlowSectionConfig) flowconfig.FlowTypeConfig
	}{
		{"selfFlow", "default-self-attribute-verification-flow",
			func(tc flowconfig.FlowTypeConfig) flowconfig.FlowSectionConfig {
				return flowconfig.FlowSectionConfig{SelfFlow: tc}
			},
			func(cfg flowconfig.FlowSectionConfig) flowconfig.FlowTypeConfig { return cfg.SelfFlow }},
		{"adminInitiatedFlow", "default-admin-attribute-verification-flow",
			func(tc flowconfig.FlowTypeConfig) flowconfig.FlowSectionConfig {
				return flowconfig.FlowSectionConfig{AdminInitiatedFlow: tc}
			},
			func(cfg flowconfig.FlowSectionConfig) flowconfig.FlowTypeConfig { return cfg.AdminInitiatedFlow }},
	} {
		s.Run(test.key, func() {
			decoded, err := s.handler.Decode(json.RawMessage(`{"` + test.key + `":{"expirySeconds":600}}`))
			s.Require().NoError(err)
			cfg := decoded.(flowconfig.FlowSectionConfig)
			s.Equal(int64(600), test.get(cfg).ExpirySeconds)
			s.NoError(s.handler.Validate(context.Background(), cfg, nil, nil))

			merged := s.handler.Merge(cfg, test.with(flowconfig.FlowTypeConfig{ExpirySeconds: 1200}))
			s.Equal(int64(1200), test.get(merged.(flowconfig.FlowSectionConfig)).ExpirySeconds)
			merged = s.handler.Merge(cfg, flowconfig.FlowSectionConfig{})
			s.Equal(int64(600), test.get(merged.(flowconfig.FlowSectionConfig)).ExpirySeconds)

			s.ErrorContains(s.handler.Validate(context.Background(),
				test.with(flowconfig.FlowTypeConfig{ExpirySeconds: -1}), nil, nil),
				test.key+".expirySeconds must be >= 0")
			s.ErrorContains(s.handler.Validate(context.Background(),
				test.with(flowconfig.FlowTypeConfig{DefaultHandle: test.handle}), nil, nil),
				test.key+".defaultHandle is not supported")
		})
	}
}
