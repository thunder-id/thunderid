// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executormeta

import (
	"fmt"
	"slices"

	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// catalog is the static metadata of every built-in executor, keyed by name.
//
// It mirrors what each executor reports from GetMeta at runtime, so a build that only validates
// flow definitions can read it without constructing an executor and thereby linking the runtime
// services those constructors need. TestCatalogMatchesRegistry in the executor package holds the
// two together: it registers the real executors and fails on any difference.
var catalog = map[string]providers.ExecutorMeta{
	ExecutorNameAccountLinking: {
		SupportedFlowTypes: []providers.FlowType{"AUTHENTICATION", "REGISTRATION"},
	},
	ExecutorNameApplicationActionValidator: {
		SupportedModes:     []string{ExecutorModeRevokeBeforeRemoval},
		SupportedFlowTypes: []providers.FlowType{"ADMINISTRATION", "SYSTEM"},
	},
	ExecutorNameAttributeCollect:             {},
	ExecutorNameAttributeUniquenessValidator: {},
	ExecutorNameAttributeVerification: {
		SupportedModes: []string{ExecutorModePrepare, ExecutorModeRecord},
	},
	ExecutorNameAuthAssert: {
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "callbackType"},
		},
	},
	ExecutorNameAuthorization: {},
	ExecutorNameAuthorizationDetail: {
		SupportedFlowTypes: []providers.FlowType{"AUTHENTICATION"},
	},
	ExecutorNameConsent: {
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "timeout"},
			{Property: "failOnDeny"},
			{Property: "promptValidityPeriod"},
		},
	},
	ExecutorNameCredentialSetter: {
		DefaultMode:    ExecutorModeSet,
		SupportedModes: []string{ExecutorModeInvalidate, ExecutorModeSet, ExecutorModeValidate},
	},
	ExecutorNameCredentialsAuth: {
		Outputs: AuthenticatesUser(),
	},
	ExecutorNameDeviceCode: {
		SupportedFlowTypes: []providers.FlowType{providers.FlowTypeDeviceGrant},
	},
	ExecutorNameCriteriaRevocation: {
		DefaultMode:        ExecutorModeRevoke,
		SupportedModes:     []string{ExecutorModeAdvanceCutoff, ExecutorModeRevoke},
		SupportedFlowTypes: []providers.FlowType{"ADMINISTRATION", "SYSTEM"},
	},
	ExecutorNameEmailExecutor: {
		SupportedModes: []string{"send"},
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "emailTemplate", IsRequired: true},
			{Property: "senderId"},
			{Property: "bestEffort"},
		},
	},
	ExecutorNameExtension: {
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "connectionId", IsRequired: true},
			{Property: "inputKeys"},
			{Property: "runtimeDataKeys"},
			{Property: "responseKeys"},
			{Property: "maxAttempts"},
			{Property: "outputs"},
		},
	},
	ExecutorNameGitHubAuth: {
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "idpId", IsRequired: true},
			{Property: "allowAuthenticationWithoutLocalUser"},
			{Property: "allowRegistrationWithExistingUser"},
		},
		Outputs: AuthenticatesUser(),
	},
	ExecutorNameGoogleAuth: {
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "idpId", IsRequired: true},
			{Property: "allowAuthenticationWithoutLocalUser"},
			{Property: "allowRegistrationWithExistingUser"},
		},
		Outputs: AuthenticatesUser(),
	},
	ExecutorNameHTTPRequest: {
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "url", IsRequired: true},
			{Property: "method"},
			{Property: "headers"},
			{Property: "body"},
			{Property: "timeout"},
			{Property: "responseMapping"},
			{Property: "errorHandling"},
		},
	},
	ExecutorNameIdentifying: {
		DefaultMode:    "identify",
		SupportedModes: []string{"identify", "resolve", "check_state"},
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "loginHintAttribute"},
			{Property: "boundToUserType"},
			{Property: "continueOnNoMatch"},
		},
		Outputs: IdentifiesUser(ExecutorModeIdentify, ExecutorModeResolve),
	},
	ExecutorNameIdentityGovernance: {
		SupportedModes:     []string{ExecutorModeUnlock, ExecutorModeSuspend, ExecutorModeUnsuspend},
		SupportedFlowTypes: []providers.FlowType{"ADMINISTRATION", "RECOVERY", "ADMIN_INITIATED"},
	},
	ExecutorNameInviteExecutor: {
		SupportedModes: []string{"generate", "verify"},
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "inviteBaseURL"},
			{Property: "exposeInviteLink"},
		},
	},
	ExecutorNameMagicLink: {
		SupportedModes: []string{"generate", "verify"},
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "tokenExpiry"},
			{Property: "magicLinkURL"},
		},
		Outputs: AuthenticatesUser(ExecutorModeVerify),
	},
	ExecutorNameOAuth: {
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "idpId", IsRequired: true},
			{Property: "allowAuthenticationWithoutLocalUser"},
			{Property: "allowRegistrationWithExistingUser"},
		},
		Outputs: AuthenticatesUser(),
	},
	ExecutorNameOIDCAuth: {
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "idpId", IsRequired: true},
			{Property: "allowAuthenticationWithoutLocalUser"},
			{Property: "allowRegistrationWithExistingUser"},
		},
		Outputs: AuthenticatesUser(),
	},
	ExecutorNameOTPExecutor: {
		SupportedModes: []string{"generate", "verify"},
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "maxAttempts"},
			{Property: "otpLength"},
			{Property: "otpUseNumericOnly"},
			{Property: "otpValidityPeriodSeconds"},
		},
		Outputs: AuthenticatesUser(ExecutorModeVerify),
	},
	ExecutorNameOUCreation: {
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "parentOuId"},
			{Property: "generateOuHandle"},
		},
	},
	ExecutorNameOUResolver: {
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "resolveFrom"},
			{Property: "parentOuId"},
			{Property: "directChildrenOnly"},
		},
	},
	ExecutorNameOpenID4VPVerify: {
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "presentation_definition_id", IsRequired: true},
			{Property: "allowAuthenticationWithoutLocalUser"},
		},
		Outputs: AuthenticatesUser(),
	},
	ExecutorNameTOTPAuth: {
		SupportedModes:     []string{"challenge", "verify", "register"},
		SupportedFlowTypes: []providers.FlowType{"AUTHENTICATION"},
	},
	ExecutorNamePasskeyAuth: {
		SupportedModes: []string{"challenge", "verify", "register_start", "register_finish"},
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "relyingPartyId", ApplicableModes: []string{"challenge", "register_start"}},
			{Property: "relyingPartyName"},
			{Property: "authenticatorSelection"},
			{Property: "attestation"},
		},
		Outputs: AuthenticatesUser(ExecutorModeVerify),
	},
	ExecutorNamePermissionValidator: {
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "requiredScopes"},
		},
	},
	ExecutorNamePreRevocation: {
		SupportedModes: []string{ExecutorModeClientRemoval, ExecutorModeClientSecretRotation,
			ExecutorModeCredentialUpdate, ExecutorModeEntityUnshare, ExecutorModeIdentityDeletion},
		SupportedFlowTypes: []providers.FlowType{"SYSTEM"},
	},
	ExecutorNamePreSuspend: {
		SupportedFlowTypes: []providers.FlowType{"ADMINISTRATION"},
	},
	ExecutorNameProvisioning: {
		SupportedFlowTypes: []providers.FlowType{
			"AUTHENTICATION", "REGISTRATION", "USER_ONBOARDING", "ADMINISTRATION", "INVITATION",
		},
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "delegated"},
			{Property: "includeOptional"},
			{Property: "includeOptionalCredentials"},
			{Property: "maxPerPrompt"},
			{Property: "assignGroup"},
			{Property: "assignRole"},
			{Property: "allowCrossOUProvisioning"},
			{Property: "provisioningOU"},
		},
		Outputs: IdentifiesUser(),
	},
	ExecutorNameSMSExecutor: {
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "senderId", IsRequired: true},
			{Property: "smsTemplate", IsRequired: true},
		},
	},
	ExecutorNameSSOCheck: {
		SupportedFlowTypes: []providers.FlowType{"AUTHENTICATION"},
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "checkpointRef", IsRequired: true},
		},
		Outputs: append(AuthenticatesUser(), RecordsSessionAuthTime()),
	},
	ExecutorNameSession: {
		SupportedFlowTypes: []providers.FlowType{"AUTHENTICATION"},
		Outputs:            []providers.ExecutorOutput{RecordsSessionAuthTime()},
	},
	ExecutorNameSessionRevocation: {
		SupportedFlowTypes: []providers.FlowType{"ADMINISTRATION", "SYSTEM"},
	},
	ExecutorNameSessionSignOut: {
		SupportedFlowTypes: []providers.FlowType{"SIGNOUT"},
	},
	ExecutorNameUserTypeResolver: {
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "allowedUserTypes"},
		},
	},
	ExecutorNameAgentTypeResolver: {
		SupportedFlowTypes: []providers.FlowType{"ADMINISTRATION", "AUTHENTICATION", "REGISTRATION"},
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "allowedAgentTypes"},
		},
	},
	ExecutorNameOwnerResolver: {
		SupportedFlowTypes: []providers.FlowType{"ADMINISTRATION", "REGISTRATION"},
	},
	ExecutorNameAccessChangeValidator: {
		SupportedModes: []string{
			ExecutorModeActionDeletion,
			ExecutorModeGroupDeletion,
			ExecutorModeGroupMembershipRemoval,
			ExecutorModeMandateRemoval,
			ExecutorModeResourceServerUnshare,
			ExecutorModeRoleAssignmentRemoval,
			ExecutorModeRoleDeletion,
			ExecutorModeRolePermissionRemoval,
			ExecutorModeRoleUnshare,
		},
		SupportedFlowTypes: []providers.FlowType{"ADMINISTRATION", "SYSTEM"},
	},
	ExecutorNameRole: {
		SupportedModes:     []string{ExecutorModeRoleAssignment, ExecutorModeRoleSelection},
		SupportedFlowTypes: []providers.FlowType{"INVITATION", "REGISTRATION"},
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "roles"},
		},
	},
	ExecutorNameSharing: {
		SupportedModes:     []string{ExecutorModeShare, ExecutorModeValidate},
		SupportedFlowTypes: []providers.FlowType{"INVITATION", "AUTHENTICATION", "REGISTRATION"},
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "resourceType", IsRequired: true},
			{Property: "resourceId"},
			{Property: "owningOuId"},
			{Property: "targetOuId", IsRequired: true},
		},
	},
}

// Names returns the names of every executor in the catalog, sorted.
func Names() []string {
	names := make([]string, 0, len(catalog))
	for name := range catalog {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// cloneMeta returns a copy of meta that shares no backing array with the catalog. The catalog is a
// package-level value handed to every caller, so returning it by value still aliases its slices: a
// caller appending to or writing through one would change what every later lookup reports.
func cloneMeta(meta providers.ExecutorMeta) providers.ExecutorMeta {
	meta.SupportedModes = slices.Clone(meta.SupportedModes)
	meta.SupportedFlowTypes = slices.Clone(meta.SupportedFlowTypes)
	meta.SupportedProperties = slices.Clone(meta.SupportedProperties)
	for i := range meta.SupportedProperties {
		meta.SupportedProperties[i].ApplicableModes = slices.Clone(meta.SupportedProperties[i].ApplicableModes)
	}
	meta.Outputs = slices.Clone(meta.Outputs)
	for i := range meta.Outputs {
		meta.Outputs[i].Modes = slices.Clone(meta.Outputs[i].Modes)
	}
	return meta
}

// MetaFor returns the static metadata for the named executor, reporting whether it is known.
func MetaFor(name string) (providers.ExecutorMeta, bool) {
	meta, ok := catalog[name]
	if !ok {
		return providers.ExecutorMeta{}, false
	}
	return cloneMeta(meta), true
}

// registry answers the metadata questions flow validation asks, from the static catalog alone.
type registry struct {
	names map[string]struct{}
}

// NewRegistry builds a metadata-only executor registry over the named executors. An unknown name is
// an error rather than a silently absent executor, so a misconfigured executor list fails at
// startup instead of at the first flow that names it. An empty list enables the whole catalog.
func NewRegistry(names []string) (*registry, error) {
	enabled := make(map[string]struct{}, len(names))
	if len(names) == 0 {
		for name := range catalog {
			enabled[name] = struct{}{}
		}
		return &registry{names: enabled}, nil
	}
	for _, name := range names {
		if _, ok := catalog[name]; !ok {
			return nil, fmt.Errorf("unknown executor %q", name)
		}
		enabled[name] = struct{}{}
	}
	return &registry{names: enabled}, nil
}

// IsRegistered reports whether the named executor is enabled on this server.
func (r *registry) IsRegistered(name string) bool {
	_, ok := r.names[name]
	return ok
}

// GetExecutorMeta returns the static metadata of an enabled executor.
func (r *registry) GetExecutorMeta(name string) (*providers.ExecutorMeta, error) {
	if _, ok := r.names[name]; !ok {
		return nil, fmt.Errorf("executor %q is not registered", name)
	}
	meta := cloneMeta(catalog[name])
	return &meta, nil
}
