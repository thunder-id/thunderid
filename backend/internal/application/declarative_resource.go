// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/thunder-id/thunderid/internal/application/model"
	"github.com/thunder-id/thunderid/internal/entity"
	"github.com/thunder-id/thunderid/internal/inboundclient"
	inboundmodel "github.com/thunder-id/thunderid/internal/inboundclient/model"
	"github.com/thunder-id/thunderid/internal/sharing"
	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/security"

	"gopkg.in/yaml.v3"
)

const (
	resourceTypeApplication = "application"
	paramTypApplication     = "Application"
)

// applicationExporter implements declarativeresource.ResourceExporter for applications.
type applicationExporter struct {
	service        ApplicationServiceInterface
	entityService  entity.EntityServiceInterface
	sharingService sharing.SharingServiceInterface
	inboundClient  inboundclient.InboundClientServiceInterface
	logger         *log.Logger
}

var _ declarativeresource.ProjectScopedExporter = (*applicationExporter)(nil)

// newApplicationExporter creates a new application exporter. The entity service tells whether an
// application holds a Flow Secret, and the sharing service supplies the policies an exported
// application carries.
func newApplicationExporter(service ApplicationServiceInterface, entityService entity.EntityServiceInterface,
	sharingService sharing.SharingServiceInterface) *applicationExporter {
	return &applicationExporter{service: service, entityService: entityService, sharingService: sharingService,
		logger: log.GetLogger().With(log.String(log.LoggerKeyComponentName, "ApplicationExporter"))}
}

// NewApplicationExporterForTest creates a new application exporter for testing purposes.
func NewApplicationExporterForTest(service ApplicationServiceInterface,
	entityService entity.EntityServiceInterface, sharingService sharing.SharingServiceInterface,
) *applicationExporter {
	if !testing.Testing() {
		panic("only for tests!")
	}
	return newApplicationExporter(service, entityService, sharingService)
}

// GetResourceType returns the resource type for applications.
func (e *applicationExporter) GetResourceType() string {
	return resourceTypeApplication
}

// GetParameterizerType returns the parameterizer type for applications.
func (e *applicationExporter) GetParameterizerType() string {
	return paramTypApplication
}

// GetAllResourceIDs retrieves all application IDs.
// In composite mode, this excludes declarative (YAML-based) applications.
func (e *applicationExporter) GetAllResourceIDs(ctx context.Context) ([]string, *tidcommon.ServiceError) {
	apps, err := e.service.GetApplicationList(ctx, nil)
	if err != nil {
		return nil, &tidcommon.InternalServerError
	}
	return mutableApplicationIDs(apps), nil
}

// GetProjectResourceIDs returns the IDs of the project's applications, leaving out declarative ones as
// GetAllResourceIDs does.
func (e *applicationExporter) GetProjectResourceIDs(ctx context.Context,
	projectID string) ([]string, *tidcommon.ServiceError) {
	apps, err := e.service.GetApplicationListByProject(ctx, projectID, nil)
	if err != nil {
		return nil, &tidcommon.InternalServerError
	}
	return mutableApplicationIDs(apps), nil
}

// GetResourceProjectID returns the project an exported application belongs to.
func (e *applicationExporter) GetResourceProjectID(resource interface{}) string {
	app, ok := applicationOf(resource)
	if !ok {
		return ""
	}
	return app.ProjectID
}

// mutableApplicationIDs returns the IDs of the database-backed applications in a list.
func mutableApplicationIDs(apps *model.ApplicationListResponse) []string {
	ids := make([]string, 0, len(apps.Applications))
	for _, app := range apps.Applications {
		if !app.IsReadOnly {
			ids = append(ids, app.ID)
		}
	}
	return ids
}

// applicationDeclarativeResource is an application as an export writes it, with the sharing
// policies that govern it carried alongside.
type applicationDeclarativeResource struct {
	providers.Application `yaml:",inline"`
	// FlowSecret is where the export refers to the application's Flow Secret. It is kept here rather
	// than on the application, so no read of an application carries it. A stored Flow Secret is
	// hashed, so an export leaves it empty and refers to it by name; only a capture, handed what a
	// write still holds, carries the value.
	FlowSecret      string                  `yaml:"flowSecret,omitempty" json:"flowSecret,omitempty"`
	SharingPolicies []sharing.PolicyRequest `yaml:"sharingPolicies,omitempty" json:"sharingPolicies,omitempty"`
	// holdsFlowSecret records that the exported application holds a Flow Secret.
	holdsFlowSecret bool
}

// refersToFlowSecret reports whether the document refers to a Flow Secret: one the application holds,
// or one a write has just set.
func (r *applicationDeclarativeResource) refersToFlowSecret() bool {
	return r.holdsFlowSecret || r.FlowSecret != ""
}

// applicationOf reads the application out of either shape the export pipeline hands around:
// the document this package writes, and the bare application PlaceholderValues is called with.
func applicationOf(resource interface{}) (*providers.Application, bool) {
	switch v := resource.(type) {
	case *applicationDeclarativeResource:
		return &v.Application, true
	case *providers.Application:
		return v, true
	default:
		return nil, false
	}
}

// GetResourceByID retrieves an application by its ID, with the sharing policies recorded for it.
func (e *applicationExporter) GetResourceByID(ctx context.Context, id string) (
	interface{}, string, *tidcommon.ServiceError,
) {
	app, err := e.service.GetApplication(ctx, id)
	if err != nil {
		return nil, "", err
	}

	// A document that silently lost its sharing would re-import as an application nobody can act
	// for, so this fails the export rather than thinning it.
	replayable, sharingErr := e.sharingService.ExportPolicies(ctx, ApplicationSharingType, id)
	if sharingErr != nil {
		return nil, "", translateSharingError(sharingErr)
	}
	policies := make([]sharing.PolicyRequest, 0, len(replayable))
	for _, r := range replayable {
		policies = append(policies, r.Request)
	}

	holdsFlowSecret, svcErr := e.holdsFlowSecret(ctx, app)
	if svcErr != nil {
		return nil, "", svcErr
	}
	e.dropDeletedDesign(ctx, app)

	exported := &applicationDeclarativeResource{Application: *app, holdsFlowSecret: holdsFlowSecret}
	if len(policies) > 0 {
		exported.SharingPolicies = policies
	}
	return exported, app.Name, nil
}

// dropDeletedDesign leaves out a theme or layout deleted since the application chose it, which a read falls back
// to the default for and an import would refuse.
func (e *applicationExporter) dropDeletedDesign(ctx context.Context, app *providers.Application) {
	if e.inboundClient != nil {
		app.ThemeID, app.LayoutID = e.inboundClient.DropDeletedDesign(ctx, app.ThemeID, app.LayoutID)
	}
}

// holdsFlowSecret reports whether an application holds a Flow Secret its export must refer to. An
// application that may hold one but was never given one, such as one an update made eligible, is
// reported as holding none, since an import would otherwise demand a value nothing holds. So is one
// with no entity, which a read of the application allows.
func (e *applicationExporter) holdsFlowSecret(ctx context.Context, app *providers.Application) (
	bool, *tidcommon.ServiceError) {
	oauthConfig, svcErr := getOAuthInboundAuthConfigDTO(app.InboundAuthConfig)
	if svcErr != nil {
		return false, svcErr
	}
	if !isFlowSecretEligible(model.ApplicationType(app.Type), oauthConfig) {
		return false, nil
	}
	held, err := e.entityService.GetCredentialsByType(ctx, app.ID, fieldFlowSecret)
	if errors.Is(err, entity.ErrEntityNotFound) {
		return false, nil
	}
	if err != nil {
		e.logger.Error(ctx, "Failed to read an application's Flow Secret for export",
			log.String("appID", app.ID), log.Error(err))
		return false, &tidcommon.InternalServerError
	}
	return len(held) > 0, nil
}

// ValidateResource validates an application resource.
func (e *applicationExporter) ValidateResource(ctx context.Context,
	resource interface{}, id string, logger *log.Logger,
) (string, *declarativeresource.ExportError) {
	app, ok := applicationOf(resource)
	if !ok {
		return "", declarativeresource.CreateTypeError(resourceTypeApplication, id)
	}

	if err := declarativeresource.ValidateResourceName(ctx,
		app.Name, resourceTypeApplication, id, "APP_VALIDATION_ERROR", logger); err != nil {
		return "", err
	}

	return app.Name, nil
}

// GetResourceID returns the ID of an exported application.
func (e *applicationExporter) GetResourceID(resource interface{}) string {
	if app, ok := applicationOf(resource); ok {
		return app.ID
	}
	return ""
}

// ViewResource shows an exported application as a read of it returns it.
func (e *applicationExporter) ViewResource(ctx context.Context, document *yaml.Node) (interface{}, error) {
	return declarativeresource.DecodeView(document, func(app *providers.Application) (interface{}, error) {
		view, svcErr := toApplicationGetResponse(ctx, app)
		if svcErr != nil {
			return nil, errors.New(svcErr.Error.DefaultValue)
		}
		return view, nil
	})
}

// makeAppInboundConfig creates the inbound client declarative loader config for applications.
func makeAppInboundConfig(appService ApplicationServiceInterface) inboundmodel.DeclarativeLoaderConfig {
	return inboundmodel.DeclarativeLoaderConfig{
		ResourceType:  "Application",
		DirectoryName: "applications",
		Parser:        makeAppInboundParser(appService),
		Validator: func(p *inboundmodel.InboundClient) error {
			if p == nil {
				return fmt.Errorf("parsed profile is nil")
			}
			return nil
		},
	}
}

// makeAppInboundParser returns a parser that converts application YAML bytes into an InboundClient.
func makeAppInboundParser(appService ApplicationServiceInterface) func([]byte) (*inboundmodel.InboundClient, error) {
	return func(data []byte) (*inboundmodel.InboundClient, error) {
		appDTO, err := parseToApplicationDTO(data)
		if err != nil {
			return nil, err
		}
		validatedApp, _, svcErr := appService.ValidateApplication(
			security.WithRuntimeContext(context.Background()), appDTO)
		if svcErr != nil {
			return nil, fmt.Errorf("error validating application '%s': %v", appDTO.Name, svcErr)
		}

		profile := toInboundClient(validatedApp)

		for _, inbound := range validatedApp.InboundAuthConfig {
			if oauthProfile := buildOAuthProfileFromProcessed(inbound); oauthProfile != nil {
				if profile.Properties == nil {
					profile.Properties = make(map[string]interface{})
				}
				profile.Properties[inboundclient.PropOAuthProfile] = *oauthProfile
				break
			}
		}
		return &profile, nil
	}
}

// parseToApplicationDTO unmarshals YAML bytes into an ApplicationDTO.
// Handle fields (ou_handle) are preserved in the DTO for the service layer to resolve.
func parseToApplicationDTO(data []byte) (*model.ApplicationDTO, error) {
	var appRequest model.ApplicationRequestWithID
	err := yaml.Unmarshal(data, &appRequest)
	if err != nil {
		return nil, err
	}

	appDTO := model.ApplicationDTO{
		ID:          appRequest.ID,
		OUID:        appRequest.OUID,
		OUHandle:    appRequest.OUHandle,
		ProjectID:   appRequest.ProjectID,
		Name:        appRequest.Name,
		Description: appRequest.Description,
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID:                appRequest.AuthFlowID,
			AuthFlowHandle:            appRequest.AuthFlowHandle,
			DeviceGrantFlowID:         appRequest.DeviceGrantFlowID,
			DeviceGrantFlowHandle:     appRequest.DeviceGrantFlowHandle,
			CIBAFlowID:                appRequest.CIBAFlowID,
			CIBAFlowHandle:            appRequest.CIBAFlowHandle,
			RegistrationFlowID:        appRequest.RegistrationFlowID,
			RegistrationFlowHandle:    appRequest.RegistrationFlowHandle,
			IsRegistrationFlowEnabled: appRequest.IsRegistrationFlowEnabled,
			RecoveryFlowID:            appRequest.RecoveryFlowID,
			RecoveryFlowHandle:        appRequest.RecoveryFlowHandle,
			IsRecoveryFlowEnabled:     appRequest.IsRecoveryFlowEnabled,
			SignOutFlowID:             appRequest.SignOutFlowID,
			SignOutFlowHandle:         appRequest.SignOutFlowHandle,
			ThemeID:                   appRequest.ThemeID,
			LayoutID:                  appRequest.LayoutID,
			Assertion:                 appRequest.Assertion,
			LoginConsent:              appRequest.LoginConsent,
			AllowedUserTypes:          appRequest.AllowedUserTypes,
			AllowedAgentTypes:         appRequest.AllowedAgentTypes,
			PasskeyAllowedOrigins:     appRequest.PasskeyAllowedOrigins,
			Attestation:               appRequest.Attestation,
		},
		Type:            appRequest.Type,
		Template:        appRequest.Template,
		FlowSecret:      appRequest.FlowSecret,
		URL:             appRequest.URL,
		LogoURL:         appRequest.LogoURL,
		TosURI:          appRequest.TosURI,
		PolicyURI:       appRequest.PolicyURI,
		Contacts:        appRequest.Contacts,
		Metadata:        appRequest.Metadata,
		SharingPolicies: appRequest.SharingPolicies,
	}
	if len(appRequest.InboundAuthConfig) > 0 {
		inboundAuthConfigDTOs := make([]providers.InboundAuthConfigWithSecret, 0)
		for _, config := range appRequest.InboundAuthConfig {
			if config.Type != providers.OAuthInboundAuthType || config.OAuthConfig == nil {
				continue
			}

			inboundAuthConfigDTO := providers.InboundAuthConfigWithSecret{
				Type: config.Type,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					ClientID:                           config.OAuthConfig.ClientID,
					ClientSecret:                       config.OAuthConfig.ClientSecret,
					RedirectURIs:                       config.OAuthConfig.RedirectURIs,
					PostLogoutRedirectURIs:             config.OAuthConfig.PostLogoutRedirectURIs,
					BackchannelLogoutURI:               config.OAuthConfig.BackchannelLogoutURI,
					GrantTypes:                         config.OAuthConfig.GrantTypes,
					ResponseTypes:                      config.OAuthConfig.ResponseTypes,
					TokenEndpointAuthMethod:            config.OAuthConfig.TokenEndpointAuthMethod,
					PKCERequired:                       config.OAuthConfig.PKCERequired,
					PublicClient:                       config.OAuthConfig.PublicClient,
					RequirePushedAuthorizationRequests: config.OAuthConfig.RequirePushedAuthorizationRequests,
					DPoPBoundAccessTokens:              config.OAuthConfig.DPoPBoundAccessTokens,
					IncludeActClaim:                    config.OAuthConfig.IncludeActClaim,
					ClientIDMetadataDocument:           config.OAuthConfig.ClientIDMetadataDocument,
					Token:                              config.OAuthConfig.Token,
					Scopes:                             config.OAuthConfig.Scopes,
					UserInfo:                           config.OAuthConfig.UserInfo,
					ScopeClaims:                        config.OAuthConfig.ScopeClaims,
					Certificate:                        config.OAuthConfig.Certificate,
				},
			}
			inboundAuthConfigDTOs = append(inboundAuthConfigDTOs, inboundAuthConfigDTO)
		}
		appDTO.InboundAuthConfig = inboundAuthConfigDTOs
	}
	return &appDTO, nil
}

// SecretFields names where an exported application holds a secret: its client secret and its Flow
// Secret.
func (e *applicationExporter) SecretFields() []string {
	return []string{"inboundAuthConfig[].config.clientSecret", "flowSecret"}
}

// GetResourceRules returns the parameterization rules for applications.
func (e *applicationExporter) GetResourceRules() *declarativeresource.ResourceRules {
	return &declarativeresource.ResourceRules{
		Variables: []string{
			"InboundAuthConfig[].OAuthConfig.ClientID",
		},
		SecretVariables: []string{
			"InboundAuthConfig[].OAuthConfig.ClientSecret",
		},
		ArrayVariables: []string{
			"InboundAuthConfig[].OAuthConfig.RedirectURIs",
		},
	}
}

// GetResourceRulesForResource returns parameterization rules tailored to the specific application
// instance. Public clients and clients using private_key_jwt or none do not have a client secret, so
// the ClientSecret variable is excluded from their export to avoid injecting an empty or invalid
// placeholder into the YAML template. The FlowSecret variable is included only for a document that
// refers to a Flow Secret, as a field a rule names is written even when it is empty.
func (e *applicationExporter) GetResourceRulesForResource(ctx context.Context,
	resource interface{}) *declarativeresource.ResourceRules {
	rules := e.GetResourceRules()
	app, ok := applicationOf(resource)
	if !ok {
		return rules
	}

	for _, inbound := range app.InboundAuthConfig {
		if inbound.OAuthConfig != nil && !inboundclient.UsesClientSecret(inbound.OAuthConfig) {
			rules.SecretVariables = nil
			break
		}
	}
	if doc, isDocument := resource.(*applicationDeclarativeResource); isDocument && doc.refersToFlowSecret() {
		rules.SecretVariables = append(rules.SecretVariables, "FlowSecret")
	}

	return rules
}

// makeAppDeclarativeConfig creates the declarative loader config for loading application
// identity data into the entity file store.
func makeAppDeclarativeConfig(appService ApplicationServiceInterface) entity.DeclarativeLoaderConfig {
	return entity.DeclarativeLoaderConfig{
		Directory: "applications",
		Category:  providers.EntityCategoryApp,
		Parser:    makeAppEntityParser(appService),
	}
}

// makeAppSharingConfig creates the loader config the sharing framework reads an application's
// declared policies with. It names the applications directory, because a policy is carried inside
// the application that declares it rather than in a document of its own.
func makeAppSharingConfig(appService ApplicationServiceInterface) sharing.DeclarativeLoaderConfig {
	return sharing.DeclarativeLoaderConfig{
		ResourceType:  ApplicationSharingType,
		DirectoryName: "applications",
		Parser:        makeAppSharingParser(appService),
	}
}

// makeAppSharingParser returns a parser that reads the sharing half of one application document.
//
// It validates through the service because a document may name its organization unit by handle,
// and only the service resolves that to the id a policy is declared against.
func makeAppSharingParser(
	appService ApplicationServiceInterface,
) func([]byte) (*sharing.DeclaredResourcePolicies, error) {
	return func(data []byte) (*sharing.DeclaredResourcePolicies, error) {
		appDTO, err := parseToApplicationDTO(data)
		if err != nil {
			return nil, fmt.Errorf("failed to parse application YAML: %w", err)
		}
		// Most documents declare no policy, and validating one that has nothing to declare would be
		// a third pass for an answer already known.
		if len(appDTO.SharingPolicies) == 0 {
			return &sharing.DeclaredResourcePolicies{ResourceID: appDTO.ID}, nil
		}

		validatedApp, _, svcErr := appService.ValidateApplication(
			security.WithRuntimeContext(context.Background()), appDTO)
		if svcErr != nil {
			return nil, fmt.Errorf("error validating application '%s': %v", appDTO.Name, svcErr)
		}

		return &sharing.DeclaredResourcePolicies{
			ResourceID:   validatedApp.ID,
			ResourceName: validatedApp.Name,
			OwningOUID:   validatedApp.OUID,
			Policies:     appDTO.SharingPolicies,
		}, nil
	}
}

// makeAppEntityParser creates a parser that converts application YAML into an entity.
func makeAppEntityParser(
	appService ApplicationServiceInterface,
) func(data []byte) (*providers.Entity, json.RawMessage, json.RawMessage, error) {
	return func(data []byte) (*providers.Entity, json.RawMessage, json.RawMessage, error) {
		if appService == nil {
			return nil, nil, nil, fmt.Errorf("application service is required for declarative entity parsing")
		}

		appDTO, err := parseToApplicationDTO(data)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("failed to parse application YAML: %w", err)
		}

		_, inboundAuthConfig, svcErr := appService.ValidateApplication(
			security.WithRuntimeContext(context.Background()), appDTO)
		if svcErr != nil {
			return nil, nil, nil, fmt.Errorf("error validating application '%s': %v", appDTO.Name, svcErr)
		}

		var clientID, clientSecret string
		if inboundAuthConfig != nil && inboundAuthConfig.OAuthConfig != nil {
			clientID = inboundAuthConfig.OAuthConfig.ClientID
			clientSecret = inboundAuthConfig.OAuthConfig.ClientSecret
		}

		sysAttrsJSON, err := buildSystemAttributes(appDTO, clientID)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("failed to build system attributes: %w", err)
		}

		// Declarative resources do not get an auto-generated Flow Secret; an explicitly declared
		// value is honored to keep declarative definitions deterministic.
		sysCredsJSON, err := buildSystemCredentials(clientSecret, appDTO.FlowSecret)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("failed to build system credentials: %w", err)
		}

		e := &providers.Entity{
			ID:               appDTO.ID,
			Category:         providers.EntityCategoryApp,
			Type:             "application",
			State:            providers.EntityStateActive,
			OUID:             appDTO.OUID,
			ProjectID:        appDTO.ProjectID,
			SystemAttributes: sysAttrsJSON,
		}

		return e, nil, sysCredsJSON, nil
	}
}
