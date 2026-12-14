// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	appmodel "github.com/thunder-id/thunderid/internal/application/model"
	"github.com/thunder-id/thunderid/internal/attributecache"
	"github.com/thunder-id/thunderid/internal/authn/assert"
	"github.com/thunder-id/thunderid/internal/authn/github"
	"github.com/thunder-id/thunderid/internal/authn/google"
	"github.com/thunder-id/thunderid/internal/authn/magiclink"
	"github.com/thunder-id/thunderid/internal/authn/oauth"
	"github.com/thunder-id/thunderid/internal/authn/oidc"
	"github.com/thunder-id/thunderid/internal/authn/openid4vp"
	"github.com/thunder-id/thunderid/internal/authn/otp"
	"github.com/thunder-id/thunderid/internal/connection/httpconnection"
	"github.com/thunder-id/thunderid/internal/entityprovider"
	"github.com/thunder-id/thunderid/internal/entitytype"
	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/flow/session"
	"github.com/thunder-id/thunderid/internal/group"
	"github.com/thunder-id/thunderid/internal/notification"
	"github.com/thunder-id/thunderid/internal/notificationtemplate"
	"github.com/thunder-id/thunderid/internal/resource"
	"github.com/thunder-id/thunderid/internal/revocation"
	"github.com/thunder-id/thunderid/internal/role"
	"github.com/thunder-id/thunderid/internal/sharing"
	httpservice "github.com/thunder-id/thunderid/internal/system/http"
	"github.com/thunder-id/thunderid/internal/system/jose/jwt"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/security"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// notificationTemplateRenderer is the narrow renderer surface the email and SMS executors consume.
type notificationTemplateRenderer interface {
	Resolve(
		ctx context.Context, channel notificationtemplate.ChannelType, handle string,
		in notificationtemplate.RenderInput,
	) (*notificationtemplate.ResolvedContent, *tidcommon.ServiceError)
}

// ExecutorRegistryInterface defines registry operations for executors.
type ExecutorRegistryInterface interface {
	GetExecutor(name string) (providers.Executor, error)
	RegisterExecutor(name string, ex providers.Executor)
	IsRegistered(name string) bool
	GetExecutorMeta(name string) (*providers.ExecutorMeta, error)
}

// executorRegistry is the default implementation of ExecutorRegistryInterface.
type executorRegistry struct {
	mu        sync.RWMutex
	executors map[string]providers.Executor
}

// newExecutorRegistry creates a new instance of executorRegistry.
func newExecutorRegistry() ExecutorRegistryInterface {
	return &executorRegistry{
		executors: make(map[string]providers.Executor),
	}
}

// appProviderConsumerInterface is implemented by the executors that act on applications. They are
// built before the application service exists, so it reaches them in a second phase.
type appProviderConsumerInterface interface {
	setApplicationProvider(provider applicationAdminProvider)
}

// SetApplicationProvider injects the application service into every registered executor that acts on
// applications. The service is constructed after the executors and sits behind them in the import graph
// (executor -> application -> inboundclient -> flowmgt -> executor), so it cannot be passed to their
// constructors. Called once during startup, before the server serves.
//
// It is a package function rather than a method on ExecutorRegistryInterface so the provider contract
// stays internal to this package. A registry that cannot accept the injection is reported rather than
// skipped, so a wiring mistake cannot leave the executors without a provider.
func SetApplicationProvider(reg ExecutorRegistryInterface, provider applicationAdminProvider) error {
	registry, ok := reg.(*executorRegistry)
	if !ok {
		return fmt.Errorf("executor registry does not support application provider injection")
	}
	registry.setApplicationProvider(provider)
	return nil
}

func (r *executorRegistry) setApplicationProvider(provider applicationAdminProvider) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, ex := range r.executors {
		if consumer, ok := ex.(appProviderConsumerInterface); ok {
			consumer.setApplicationProvider(provider)
		}
	}
}

// actorProviderConsumerInterface is implemented by the executors that resolve the OAuth client an actor
// acts through. The server builds the actor provider after the executors, so it reaches them in a
// second phase.
type actorProviderConsumerInterface interface {
	setActorProvider(provider providers.ActorProvider)
}

// SetActorProvider injects the actor provider into every registered executor that resolves an actor's
// OAuth client. Called once during startup, before the server serves. A registry that cannot accept the
// injection is reported, as in SetApplicationProvider.
func SetActorProvider(reg ExecutorRegistryInterface, provider providers.ActorProvider) error {
	registry, ok := reg.(*executorRegistry)
	if !ok {
		return fmt.Errorf("executor registry does not support actor provider injection")
	}
	registry.setActorProvider(provider)
	return nil
}

func (r *executorRegistry) setActorProvider(provider providers.ActorProvider) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, ex := range r.executors {
		if consumer, ok := ex.(actorProviderConsumerInterface); ok {
			consumer.setActorProvider(provider)
		}
	}
}

// agentMgtProviderConsumerInterface is implemented by the executors that provision agents.
type agentMgtProviderConsumerInterface interface {
	setAgentMgtProvider(provider providers.AgentMgtProvider)
}

// SetAgentMgtProvider injects the agent provider into every registered executor that provisions
// agents. The agent service behind it is built after the executors (agent -> inboundclient ->
// flowmgt -> executor), so it cannot be passed to their constructors.
func SetAgentMgtProvider(reg ExecutorRegistryInterface, provider providers.AgentMgtProvider) error {
	registry, ok := reg.(*executorRegistry)
	if !ok {
		return fmt.Errorf("executor registry does not support agent provider injection")
	}
	registry.setAgentMgtProvider(provider)
	return nil
}

func (r *executorRegistry) setAgentMgtProvider(provider providers.AgentMgtProvider) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, ex := range r.executors {
		if consumer, ok := ex.(agentMgtProviderConsumerInterface); ok {
			consumer.setAgentMgtProvider(provider)
		}
	}
}

// RegisterExecutor registers an executor instance.
func (r *executorRegistry) RegisterExecutor(name string, exec providers.Executor) {
	// Executors are registered at server startup, outside any request,
	// so there is no request context (or trace ID) to propagate.
	ctx := context.Background()
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "ExecutorRegistry"))

	if exec == nil {
		logger.Warn(ctx, "Skipping registration of nil executor")
		return
	}
	if name == "" {
		logger.Warn(ctx, "Skipping registration of executor with empty name")
		return
	}

	logger.Debug(ctx, "Registering executor", log.String(log.LoggerKeyExecutorName, name))

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.executors[name]; ok {
		logger.Warn(ctx, "Executor already registered", log.String(log.LoggerKeyExecutorName, name))
		return
	}
	r.executors[name] = exec
}

// GetExecutor retrieves executor instance from the executor registry.
func (r *executorRegistry) GetExecutor(name string) (providers.Executor, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	ex, ok := r.executors[name]
	if !ok {
		return nil, fmt.Errorf("executor '%s' not found", name)
	}
	return ex, nil
}

// IsRegistered checks if an executor with the given name is registered.
func (r *executorRegistry) IsRegistered(name string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.executors[name]
	return ok
}

// GetExecutorMeta retrieves the ExecutorMeta for the named executor.
func (r *executorRegistry) GetExecutorMeta(name string) (*providers.ExecutorMeta, error) {
	exec, err := r.GetExecutor(name)
	if err != nil {
		return nil, err
	}
	return exec.GetMeta(), nil
}

// artifactLifetimeResolver reports how long an artifact issued to the given OAuth client can remain valid.
type artifactLifetimeResolver func(client *providers.OAuthClient) time.Duration

// ExecutorDependencies holds service dependencies required to construct built-in executors.
type ExecutorDependencies struct {
	FlowFactory            core.FlowFactoryInterface
	OUService              providers.OrganizationUnitProvider
	IDPService             providers.IDPProvider
	NotifSenderSvc         notification.NotificationSenderServiceInterface
	JWTService             jwt.JWTServiceInterface
	AuthAssertGen          assert.AuthAssertGeneratorInterface
	ConsentEnforcer        providers.ConsentProvider
	AuthnProvider          providers.AuthnProviderManager
	OTPService             otp.OTPAuthnServiceInterface
	MagicLinkService       magiclink.MagicLinkAuthnServiceInterface
	AuthZService           providers.AuthorizationProvider
	EntityTypeService      entitytype.EntityTypeServiceInterface
	GroupService           group.GroupServiceInterface
	RoleService            role.RoleServiceInterface
	RoleAssignmentService  role.RoleAssignmentServiceInterface
	EntityProvider         entityprovider.EntityProviderInterface
	UserMgtProvider        providers.UserMgtProvider
	AgentMgtProvider       providers.AgentMgtProvider
	AttributeCacheSvc      attributecache.AttributeCacheServiceInterface
	TemplateRenderer       notificationtemplate.TemplateRendererInterface
	OAuthSvc               oauth.OAuthAuthnServiceInterface
	OIDCSvc                oidc.OIDCAuthnServiceInterface
	GithubSvc              github.GithubOAuthAuthnServiceInterface
	GoogleSvc              google.GoogleOIDCAuthnServiceInterface
	OpenID4VPVerifierSvc   openid4vp.OpenID4VPServiceInterface
	SessionService         session.Service
	ResourceService        providers.ResourceServerProvider
	CriteriaRevoker        revocation.CriteriaRevoker
	ResourceMgtService     resource.ResourceServiceInterface
	HTTPConnectionProvider httpconnection.HTTPConnectionProvider
	ObservabilitySvc       providers.ObservabilityProvider
	IdentityGovernance     providers.IdentityGovernanceProvider
	AttributeVerification  providers.AttributeVerificationProvider
	ArtifactLifetime       artifactLifetimeResolver
	AuthzDetailProvider    providers.AuthorizationDetailProvider
	SharingService         sharing.SharingServiceInterface
	PermissionResolver     entityPermissionResolver
	tokenLeeway            time.Duration
	gateHostname           string
	sessionTracking        bool
	DeviceCodeVerifier     providers.DeviceCodeVerifier

	// OutboundClients builds the clients HTTP request and extension steps reach their configured
	// endpoints with. Neither executor is registered without it.
	OutboundClients httpservice.OutboundClientFactoryInterface
}

type builtInExecutorRegistrar func(ExecutorRegistryInterface, ExecutorDependencies)

// newBuiltInExecutorRegistrars creates a new map of built-in executor registrars.
func newBuiltInExecutorRegistrars() map[string]builtInExecutorRegistrar {
	return map[string]builtInExecutorRegistrar{
		ExecutorNameDeviceCode: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameDeviceCode,
				newDeviceCodeExecutor(deps.FlowFactory, deps.DeviceCodeVerifier))
		},
		ExecutorNameCredentialsAuth: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameCredentialsAuth, newCredentialsAuthExecutor(
				ExecutorNameCredentialsAuth, deps.FlowFactory, deps.EntityProvider, deps.AuthnProvider,
				providers.ExecutorInstanceConfig{}))
		},
		ExecutorNamePasskeyAuth: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNamePasskeyAuth, newPasskeyAuthExecutor(
				deps.FlowFactory, deps.AuthnProvider, newAccessGuard(deps.IdentityGovernance), deps.gateHostname))
		},
		ExecutorNameTOTPAuth: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameTOTPAuth, newTOTPAuthExecutor(
				deps.FlowFactory, deps.AuthnProvider, newAccessGuard(deps.IdentityGovernance)))
		},
		ExecutorNameMagicLink: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameMagicLink, newMagicLinkExecutor(
				deps.FlowFactory, deps.MagicLinkService, deps.AuthnProvider, deps.EntityProvider,
				newAccessGuard(deps.IdentityGovernance)))
		},
		ExecutorNameOAuth: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameOAuth, newOAuthExecutor(
				"", []providers.Input{}, []providers.Input{}, deps.FlowFactory, deps.IDPService,
				deps.OAuthSvc, deps.AuthnProvider, providers.IDPTypeOAuth))
		},
		ExecutorNameOIDCAuth: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameOIDCAuth, newOIDCAuthExecutor(
				"", []providers.Input{}, []providers.Input{}, deps.FlowFactory, deps.IDPService,
				deps.OIDCSvc, deps.AuthnProvider, providers.IDPTypeOIDC))
		},
		ExecutorNameGitHubAuth: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameGitHubAuth, newGithubOAuthExecutor(
				deps.FlowFactory, deps.IDPService, deps.GithubSvc, deps.AuthnProvider))
		},
		ExecutorNameGoogleAuth: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameGoogleAuth, newGoogleOIDCAuthExecutor(
				deps.FlowFactory, deps.IDPService, deps.GoogleSvc, deps.AuthnProvider))
		},
		ExecutorNameProvisioning: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameProvisioning, newProvisioningExecutor(
				deps.FlowFactory, deps.GroupService, deps.RoleService, deps.RoleAssignmentService,
				deps.EntityProvider, deps.UserMgtProvider, deps.AgentMgtProvider, deps.EntityTypeService,
				deps.AuthnProvider))
		},
		ExecutorNameOUCreation: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameOUCreation, newOUExecutor(deps.FlowFactory, deps.OUService,
				deps.AuthnProvider, deps.EntityTypeService))
		},
		ExecutorNameAttributeCollect: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameAttributeCollect, newAttributeCollector(
				deps.FlowFactory, deps.EntityProvider, deps.AuthnProvider))
		},
		ExecutorNameAuthAssert: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameAuthAssert, newAuthAssertExecutor(deps.FlowFactory, deps.JWTService,
				deps.OUService, deps.AuthAssertGen, deps.AuthnProvider, deps.EntityProvider,
				deps.AttributeCacheSvc, deps.RoleService, deps.GroupService, deps.EntityTypeService,
				deps.ResourceService, newAccessGuard(deps.IdentityGovernance), deps.SessionService,
				deps.sessionTracking))
		},
		ExecutorNameAuthorization: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameAuthorization, newAuthorizationExecutor(
				deps.FlowFactory, deps.AuthZService, deps.EntityProvider, deps.AuthnProvider,
				deps.ResourceService, deps.RoleAssignmentService))
		},
		ExecutorNameAuthorizationDetail: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameAuthorizationDetail, newAuthorizationDetailExecutor(
				deps.FlowFactory, deps.AuthzDetailProvider, deps.AuthnProvider))
		},
		ExecutorNameHTTPRequest: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			// Without outbound clients a step could not send its request, so the executor is left
			// unregistered and registration fails rather than the first HTTP step.
			if deps.OutboundClients == nil {
				return
			}
			reg.RegisterExecutor(ExecutorNameHTTPRequest, newHTTPRequestExecutor(deps.FlowFactory, deps.OUService,
				deps.AuthnProvider, deps.OutboundClients))
		},
		ExecutorNameUserTypeResolver: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameUserTypeResolver, newUserTypeResolver(
				deps.FlowFactory, deps.EntityTypeService, deps.OUService))
		},
		ExecutorNameInviteExecutor: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameInviteExecutor, newInviteExecutor(deps.FlowFactory))
		},
		ExecutorNameEmailExecutor: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameEmailExecutor, newEmailExecutor(
				deps.FlowFactory, deps.NotifSenderSvc, deps.TemplateRenderer, deps.EntityProvider,
				deps.AuthnProvider))
		},
		ExecutorNameCredentialSetter: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameCredentialSetter, newCredentialSetter(
				deps.FlowFactory, deps.EntityProvider, deps.UserMgtProvider, deps.AuthnProvider,
				newAccessGuard(deps.IdentityGovernance), deps.EntityTypeService))
		},
		ExecutorNamePermissionValidator: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNamePermissionValidator, newPermissionValidator(deps.FlowFactory))
		},
		ExecutorNameIdentifying: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			identifyingInputs := []providers.Input{
				{Identifier: userAttributeUsername, Type: "string", Required: true},
			}
			reg.RegisterExecutor(ExecutorNameIdentifying, newIdentifyingExecutor(
				"", identifyingInputs, []providers.Input{}, deps.FlowFactory, deps.EntityProvider,
				deps.AuthnProvider, newAccessGuard(deps.IdentityGovernance)))
		},
		ExecutorNameConsent: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameConsent, newConsentExecutor(
				deps.FlowFactory, deps.ConsentEnforcer, deps.AuthnProvider, deps.EntityTypeService))
		},
		ExecutorNameOUResolver: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameOUResolver, newOUResolverExecutor(deps.FlowFactory, deps.OUService))
		},
		ExecutorNameAttributeUniquenessValidator: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameAttributeUniquenessValidator, newAttributeUniquenessValidator(
				deps.FlowFactory, deps.EntityTypeService, deps.EntityProvider, deps.AuthnProvider))
		},
		ExecutorNameSMSExecutor: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameSMSExecutor, newSMSExecutor(
				deps.FlowFactory, deps.NotifSenderSvc, deps.TemplateRenderer, deps.EntityProvider,
				deps.AuthnProvider))
		},
		ExecutorNameOpenID4VPVerify: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameOpenID4VPVerify, newOpenID4VPVerifier(
				deps.FlowFactory, deps.OpenID4VPVerifierSvc, deps.IDPService, deps.AuthnProvider))
		},
		ExecutorNameSSOCheck: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameSSOCheck, newSSOCheckExecutor(deps.FlowFactory, deps.SessionService))
		},
		ExecutorNameSession: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameSession, newSessionExecutor(
				deps.FlowFactory, deps.SessionService, deps.AuthnProvider,
				newAccessGuard(deps.IdentityGovernance)))
		},
		ExecutorNameSessionSignOut: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameSessionSignOut, newSessionSignOutExecutor(
				deps.FlowFactory, deps.SessionService))
		},
		ExecutorNameOTPExecutor: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameOTPExecutor, newOTPExecutor(
				deps.FlowFactory, deps.OTPService, deps.AuthnProvider, deps.EntityProvider,
				newAccessGuard(deps.IdentityGovernance)))
		},
		ExecutorNamePreRevocation: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNamePreRevocation,
				newPreRevocationExecutor(deps.FlowFactory, deps.ArtifactLifetime, deps.EntityProvider))
		},
		ExecutorNameCriteriaRevocation: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameCriteriaRevocation,
				newCriteriaRevocationExecutor(deps.FlowFactory, deps.CriteriaRevoker))
		},
		ExecutorNameAccessChangeValidator: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameAccessChangeValidator,
				newAccessChangeValidator(deps.FlowFactory, deps.RoleService, deps.RoleAssignmentService,
					deps.ResourceMgtService))
		},
		ExecutorNameRole: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameRole,
				newRoleExecutor(deps.FlowFactory, deps.RoleAssignmentService,
					deps.PermissionResolver))
		},
		ExecutorNameSessionRevocation: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameSessionRevocation,
				newSessionRevocationExecutor(deps.FlowFactory, deps.SessionService))
		},
		ExecutorNameAgentTypeResolver: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameAgentTypeResolver, newAgentTypeResolver(
				deps.FlowFactory, deps.EntityTypeService, deps.OUService))
		},
		ExecutorNameOwnerResolver: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameOwnerResolver, newOwnerResolver(
				deps.FlowFactory, deps.EntityProvider))
		},
		ExecutorNameAttributeVerification: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameAttributeVerification, newAttributeVerificationExecutor(
				deps.FlowFactory, deps.AttributeVerification, deps.AuthnProvider,
				newAccessGuard(deps.IdentityGovernance)))
		},
		ExecutorNameIdentityGovernance: func(reg ExecutorRegistryInterface,
			deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameIdentityGovernance,
				newIdentityGovernanceExecutor(deps.FlowFactory, deps.IdentityGovernance))
		},
		ExecutorNamePreSuspend: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNamePreSuspend,
				newPreSuspendExecutor(deps.FlowFactory, deps.IdentityGovernance, deps.tokenLeeway,
					deps.ArtifactLifetime))
		},
		ExecutorNameApplicationActionValidator: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameApplicationActionValidator,
				newApplicationActionValidator(deps.FlowFactory))
		},
		ExecutorNameExtension: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			if deps.OutboundClients == nil {
				return
			}
			// The request carries the connection's credentials, so a redirect is not followed: it could
			// resend them to another host. The connection's own timeout bounds each call.
			reg.RegisterExecutor(ExecutorNameExtension,
				newExtensionExecutor(deps.FlowFactory, deps.HTTPConnectionProvider,
					deps.OutboundClients.NewHTTPClientWithoutRedirects(0), deps.ObservabilitySvc))
		},
		ExecutorNameSharing: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameSharing, newSharingExecutor(deps.FlowFactory, deps.SharingService))
		},
		ExecutorNameAccountLinking: func(reg ExecutorRegistryInterface, deps ExecutorDependencies) {
			reg.RegisterExecutor(ExecutorNameAccountLinking,
				newAccountLinkingExecutor(deps.FlowFactory, deps.AuthnProvider, deps.EntityTypeService))
		},
	}
}

// defaultBuiltInExecutorNames returns the names of all built-in executors.
func defaultBuiltInExecutorNames() []string {
	return sortedMapKeys(newBuiltInExecutorRegistrars())
}

// sortedMapKeys returns the keys of a map sorted alphabetically.
func sortedMapKeys(m map[string]builtInExecutorRegistrar) []string {
	names := slices.Collect(maps.Keys(m))
	slices.Sort(names)
	return names
}

// registerBuiltInExecutors registers the requested built-in executors on reg.
// When names is empty, all built-in executors are registered.
func registerBuiltInExecutors(reg ExecutorRegistryInterface, deps ExecutorDependencies, names []string) error {
	catalog := newBuiltInExecutorRegistrars()
	resolved, err := resolveBuiltInExecutorNames(catalog, names)
	if err != nil {
		return err
	}
	for _, name := range resolved {
		if err := registerBuiltInExecutor(reg, catalog, deps, name); err != nil {
			return err
		}
	}
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "ExecutorRegistry"))
	logger.Debug(context.Background(), "Registered built-in flow executors",
		log.Int("count", len(resolved)),
		log.Any("executors", resolved))
	return nil
}

// resolveBuiltInExecutorNames resolves the names of the built-in executors.
func resolveBuiltInExecutorNames(catalog map[string]builtInExecutorRegistrar, names []string) ([]string, error) {
	if len(names) == 0 {
		return sortedMapKeys(catalog), nil
	}
	names = dedupeExecutorNames(names)
	for _, name := range names {
		if _, ok := catalog[name]; !ok {
			return nil, fmt.Errorf("unknown built-in executor: %q", name)
		}
	}
	return names, nil
}

// dedupeExecutorNames deduplicates the names of the built-in executors.
func dedupeExecutorNames(names []string) []string {
	seen := make(map[string]struct{}, len(names))
	out := make([]string, 0, len(names))
	for _, name := range names {
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	return out
}

// registerBuiltInExecutor registers a built-in executor on reg.
func registerBuiltInExecutor(
	reg ExecutorRegistryInterface,
	catalog map[string]builtInExecutorRegistrar,
	deps ExecutorDependencies,
	name string,
) error {
	register, ok := catalog[name]
	if !ok {
		return fmt.Errorf("unhandled built-in executor: %q", name)
	}
	register(reg, deps)
	if !reg.IsRegistered(name) {
		return fmt.Errorf("failed to register built-in executor: %q", name)
	}
	return nil
}

<<<<<<< HEAD
// applicationAdminProvider is the application seam the administration executors consume. It is declared
// here rather than in pkg so it stays internal: the application service satisfies it structurally.
type applicationAdminProvider interface {
	ValidateDeleteApplication(ctx context.Context, appID string) (
		*appmodel.ApplicationArtifactProfile, *tidcommon.ServiceError)
}

// roleAdminProvider is the role seam the access change validator and the role executor consume.
type roleAdminProvider interface {
	ValidateDeleteRole(ctx context.Context, id string) (*revocation.AccessRevocationTarget, *tidcommon.ServiceError)
	ValidateUpdateRolePermissions(ctx context.Context, id string, permissions []role.ResourcePermissions) (
		*revocation.AccessRevocationTarget, *tidcommon.ServiceError)
	ValidateGroupDeletion(ctx context.Context, groupID string) (
		*revocation.AccessRevocationTarget, *tidcommon.ServiceError)
	ValidateGroupMembershipRemoval(ctx context.Context, groupID, memberID string) (
		*revocation.AccessRevocationTarget, *tidcommon.ServiceError)
	GetUnshareRevocationTarget(ctx context.Context, id, ouID string) (
		*revocation.AccessRevocationTarget, *tidcommon.ServiceError)
}

// entityPermissionResolver resolves the permissions an entity holds now, directly and through its groups.
type entityPermissionResolver interface {
	ResolveForEntity(ctx context.Context, entityID string) (security.PermissionSet, error)
}

// roleAssignmentAdminProvider is the assignment seam the access change validator and role executor consume.
type roleAssignmentAdminProvider interface {
	ValidateRemoveAssignment(ctx context.Context, id, ouID, assigneeID string) (
		*revocation.AccessRevocationTarget, *tidcommon.ServiceError)
	GetMandateRemovalRevocationTarget(ctx context.Context, id, ouID, assigneeID string) (
		*revocation.AccessRevocationTarget, *tidcommon.ServiceError)
	ListAssignableRoles(ctx context.Context, ouID string) ([]role.Role, *tidcommon.ServiceError)
	AddAssigneesToRoles(ctx context.Context, assignments []role.RoleAssignment,
		roleIDs []string) *tidcommon.ServiceError
}

// sharingAdminProvider is the sharing seam the sharing executor consumes.
type sharingAdminProvider interface {
	ValidateShareIntoChildOU(ctx context.Context, rt sharing.ResourceType,
		resourceID, owningOUID, targetOUID string) *tidcommon.ServiceError
	ShareIntoChildOU(ctx context.Context, rt sharing.ResourceType,
		resourceID, targetOUID string) *tidcommon.ServiceError
}

// resourceAdminProvider is the resource seam the action deletion validator consumes.
type resourceAdminProvider interface {
	ValidateDeleteAction(ctx context.Context, resourceServerID string, resourceID *string, id string) (
		*revocation.AccessRevocationTarget, *tidcommon.ServiceError)
	GetUnshareRevocationTarget(ctx context.Context, resourceServerID string) (
		*revocation.AccessRevocationTarget, *tidcommon.ServiceError)
=======
// extensibleExecutor describes a base executor that executor instances can extend.
type extensibleExecutor struct {
	// validate returns an error when the instance configuration is not valid for the base executor.
	validate func(config providers.ExecutorInstanceConfig) error
	// build creates an executor instance, named name, from the executor dependencies and the instance
	// configuration.
	build func(deps ExecutorDependencies, name string, config providers.ExecutorInstanceConfig) providers.Executor
}

// newExtensibleExecutors creates the catalog of base executors that executor instances can extend.
func newExtensibleExecutors() map[string]extensibleExecutor {
	return map[string]extensibleExecutor{
		ExecutorNameCredentialsAuth: {
			validate: func(config providers.ExecutorInstanceConfig) error {
				if strings.TrimSpace(config.CredentialType) == "" {
					return errors.New("credential type is required")
				}
				return nil
			},
			build: func(deps ExecutorDependencies, name string,
				config providers.ExecutorInstanceConfig) providers.Executor {
				return newCredentialsAuthExecutor(name, deps.FlowFactory, deps.EntityProvider, deps.AuthnProvider,
					config)
			},
		},
	}
}

// registerExtendedExecutors builds the executor instances from their base executors and registers
// them on reg. Nothing is registered when any instance is invalid.
func registerExtendedExecutors(reg ExecutorRegistryInterface, deps ExecutorDependencies,
	extendedExecutors []providers.ExtendedExecutor) error {
	if len(extendedExecutors) == 0 {
		return nil
	}
	catalog := newExtensibleExecutors()
	if err := validateExtendedExecutors(reg, catalog, extendedExecutors); err != nil {
		return err
	}
	names := make([]string, 0, len(extendedExecutors))
	for _, extended := range extendedExecutors {
		reg.RegisterExecutor(extended.Name, catalog[extended.Extends].build(deps, extended.Name, extended.Config))
		names = append(names, extended.Name)
	}
	log.GetLogger().With(log.String(log.LoggerKeyComponentName, "ExecutorRegistry")).Debug(context.Background(),
		"Registered extended flow executors", log.Int("count", len(names)), log.Any("executors", names))
	return nil
}

// validateExtendedExecutors returns an error for the first executor instance that has an empty,
// built-in or already registered name, extends an unknown base executor, or has a configuration
// the base executor rejects.
func validateExtendedExecutors(reg ExecutorRegistryInterface, catalog map[string]extensibleExecutor,
	extendedExecutors []providers.ExtendedExecutor) error {
	builtIns := newBuiltInExecutorRegistrars()
	seen := make(map[string]struct{}, len(extendedExecutors))
	for _, extended := range extendedExecutors {
		name := extended.Name
		if strings.TrimSpace(name) == "" {
			return errors.New("extended executor name is empty")
		}
		if _, ok := builtIns[name]; ok {
			return fmt.Errorf("extended executor %q uses a built-in executor name", name)
		}
		if _, ok := seen[name]; ok || reg.IsRegistered(name) {
			return fmt.Errorf("extended executor %q is already registered", name)
		}
		seen[name] = struct{}{}

		base, ok := catalog[extended.Extends]
		if !ok {
			return fmt.Errorf("extended executor %q extends %q, which is not an extensible executor",
				name, extended.Extends)
		}
		if err := base.validate(extended.Config); err != nil {
			return fmt.Errorf("extended executor %q has an invalid configuration: %w", name, err)
		}
	}
	return nil
>>>>>>> d989d0d56 (added credential type metadata to CredentialAuthExecutor)
}
