// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"gopkg.in/yaml.v3"

	"github.com/thunder-id/thunderid/internal/agent/model"
	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	"github.com/thunder-id/thunderid/internal/entity"
	"github.com/thunder-id/thunderid/internal/inboundclient"
	inboundmodel "github.com/thunder-id/thunderid/internal/inboundclient/model"
	"github.com/thunder-id/thunderid/internal/sharing"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/security"
)

const (
	resourceTypeAgent = "agent"
	paramTypeAgent    = "Agent"
)

// ownerVariables are the owner's values an export refers to by name.
var ownerVariables = []string{"Owner.ID", "Owner.IDType", "Owner.IsLocal"}

// agentExporter implements declarativeresource.ResourceExporter for agents.
type agentExporter struct {
	service        AgentServiceInterface
	entityService  entity.EntityServiceInterface
	sharingService sharing.SharingServiceInterface
	inboundClient  inboundclient.InboundClientServiceInterface
	logger         *log.Logger
	// references writes a credential as a secret reference rather than a template placeholder, as a
	// control plane's export does for every other credential.
	references bool
}

var _ declarativeresource.ProjectScopedExporter = (*agentExporter)(nil)

func newAgentExporter(service AgentServiceInterface, entityService entity.EntityServiceInterface,
	sharingService sharing.SharingServiceInterface) *agentExporter {
	return &agentExporter{service: service, entityService: entityService, sharingService: sharingService,
		logger: log.GetLogger().With(log.String(log.LoggerKeyComponentName, "AgentExporter"))}
}

// NewAgentExporterForTest exposes the exporter constructor for test packages.
func NewAgentExporterForTest(service AgentServiceInterface,
	entityService entity.EntityServiceInterface, sharingService sharing.SharingServiceInterface) *agentExporter {
	if !testing.Testing() {
		panic("only for tests!")
	}
	return newAgentExporter(service, entityService, sharingService)
}

// WriteValueReferences sets whether credentials are written as references or as placeholders.
func (e *agentExporter) WriteValueReferences(references bool) {
	e.references = references
}

// GetResourceType returns the resource type identifier for agents.
func (e *agentExporter) GetResourceType() string {
	return resourceTypeAgent
}

// GetParameterizerType returns the parameterizer type name for agents.
func (e *agentExporter) GetParameterizerType() string {
	return paramTypeAgent
}

// GetAllResourceIDs returns IDs of all mutable (non-declarative) agents.
// In composite mode declarative agents are excluded so they are not re-exported.
func (e *agentExporter) GetAllResourceIDs(ctx context.Context) ([]string, *tidcommon.ServiceError) {
	return mutableAgentIDs(func(limit, offset int) (*model.AgentListResponse, *tidcommon.ServiceError) {
		return e.service.GetAgentList(ctx, limit, offset, nil, false)
	})
}

// GetProjectResourceIDs returns the IDs of the project's agents, leaving out declarative ones as
// GetAllResourceIDs does.
func (e *agentExporter) GetProjectResourceIDs(ctx context.Context,
	projectID string) ([]string, *tidcommon.ServiceError) {
	return mutableAgentIDs(func(limit, offset int) (*model.AgentListResponse, *tidcommon.ServiceError) {
		return e.service.GetAgentListByProject(ctx, projectID, limit, offset, nil, false)
	})
}

// mutableAgentIDs pages through an agent list and returns the IDs of its database-backed agents.
func mutableAgentIDs(
	list func(limit, offset int) (*model.AgentListResponse, *tidcommon.ServiceError),
) ([]string, *tidcommon.ServiceError) {
	offset := 0
	limit := serverconst.MaxPageSize
	ids := []string{}

	for {
		agents, err := list(limit, offset)
		if err != nil {
			return nil, err
		}

		for _, a := range agents.Agents {
			if !a.IsReadOnly {
				ids = append(ids, a.ID)
			}
		}

		offset += len(agents.Agents)
		if len(agents.Agents) == 0 {
			break
		}
	}

	return ids, nil
}

// GetResourceProjectID returns the project an exported agent belongs to.
func (e *agentExporter) GetResourceProjectID(resource interface{}) string {
	if a, ok := resource.(*model.AgentGetResponse); ok {
		return a.ProjectID
	}
	return ""
}

// GetResourceByID retrieves an agent by its ID for export.
func (e *agentExporter) GetResourceByID(
	ctx context.Context, id string) (interface{}, string, *tidcommon.ServiceError) {
	a, err := e.service.GetAgent(ctx, id, true)
	if err != nil {
		return nil, "", err
	}
	// Decode Attributes from json.RawMessage into a map so the YAML marshaler can
	// serialize them correctly (json.RawMessage would encode as base64 in YAML).
	if len(a.Attributes) > 0 {
		var attrs map[string]interface{}
		if jsonErr := json.Unmarshal(a.Attributes, &attrs); jsonErr == nil {
			a.AttributesYAML = attrs
		}
	}
	// An unbounded lifespan is written as its sentinel rather than left out, since an import reads an
	// absent validUntil as leaving the target agent's lifespan unchanged.
	if a.Lifespan != nil && a.Lifespan.Phase == model.LifespanPhaseUnbounded {
		a.ValidUntil = authnprovidercm.UnboundedValidUntil
	}
	// A credential the agent has not set is left out rather than exported empty, since an import would
	// otherwise demand a value for something the agent never had.
	held, heldErr := e.entityService.GetHeldCredentialTypes(ctx, id)
	if heldErr != nil {
		if mapped := mapEntityError(heldErr); mapped != nil {
			return nil, "", mapped
		}
		e.logger.Error(ctx, "Failed to read an agent's credentials for export",
			log.MaskedString("agentID", id), log.Error(heldErr))
		return nil, "", &tidcommon.InternalServerError
	}
	if len(held) > 0 {
		a.Credentials = declarativeresource.CredentialPlaceholders(resourceTypeAgent, a.ID, held,
			e.references || declarativeresource.WritesValueReferences(ctx))
	}
	e.dropDeletedDesign(ctx, a)
	// An export that silently lost the agent's sharing would declare an agent no other unit can use, so
	// a failure to read it fails the export.
	replayable, sharingErr := e.sharingService.ExportPolicies(ctx, agentSharingType, id)
	if sharingErr != nil {
		return nil, "", &tidcommon.InternalServerError
	}
	for _, r := range replayable {
		a.SharingPolicies = append(a.SharingPolicies, r.Request)
	}
	return a, a.Display, nil
}

// dropDeletedDesign leaves out a theme or layout deleted since the agent chose it, which a read falls back to the
// default for and an import would refuse.
func (e *agentExporter) dropDeletedDesign(ctx context.Context, a *model.AgentGetResponse) {
	if e.inboundClient != nil {
		a.ThemeID, a.LayoutID = e.inboundClient.DropDeletedDesign(ctx, a.ThemeID, a.LayoutID)
	}
}

// GetResourceID returns the ID of an exported agent.
func (e *agentExporter) GetResourceID(resource interface{}) string {
	if a, ok := resource.(*model.AgentGetResponse); ok {
		return a.ID
	}
	return ""
}

// ValidateResource validates an agent resource prior to export.
func (e *agentExporter) ValidateResource(ctx context.Context,
	resource interface{}, id string, logger *log.Logger,
) (string, *declarativeresource.ExportError) {
	a, ok := resource.(*model.AgentGetResponse)
	if !ok {
		return "", declarativeresource.CreateTypeError(resourceTypeAgent, id)
	}

	if err := declarativeresource.ValidateResourceName(ctx,
		a.Display, resourceTypeAgent, id, "AGT_VALIDATION_ERROR", logger); err != nil {
		return "", err
	}

	return a.Display, nil
}

// ViewResource shows an exported agent as a read of it returns it. The read carries the agent's
// client ID at its top level and never its client secret, so the view does the same. It also reports
// the lifespan as a read does: the unbounded sentinel export writes is shown as an unbounded phase with
// no date.
func (e *agentExporter) ViewResource(_ context.Context, document *yaml.Node) (interface{}, error) {
	return declarativeresource.DecodeView(document, func(a *model.AgentGetResponse) (interface{}, error) {
		if a.ValidUntil != "" {
			if end, svcErr := parseLifespanEnd(a.ValidUntil); svcErr == nil {
				a.ValidUntil, a.Lifespan = lifespanView(&end, time.Now())
			}
		}
		var err error
		if len(a.AttributesYAML) > 0 {
			a.Attributes, err = json.Marshal(a.AttributesYAML)
		}
		for _, inbound := range a.InboundAuthConfig {
			if inbound.OAuthConfig == nil {
				continue
			}
			a.ClientID = inbound.OAuthConfig.ClientID
			inbound.OAuthConfig.ClientSecret = ""
		}
		return a, err
	})
}

// SecretFields names where an exported agent holds a secret: its client secret, and every key of its
// credentials map, since which credentials an agent has is its type's to say.
func (e *agentExporter) SecretFields() []string {
	return []string{"inboundAuthConfig[].config.clientSecret", "credentials.*"}
}

// GetResourceRules returns parameterization rules for agents with OAuth.
func (e *agentExporter) GetResourceRules() *declarativeresource.ResourceRules {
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
		DynamicPropertyFields: []string{"Credentials"},
	}
}

// GetResourceRulesForResource returns per-resource parameterization rules.
// Clients without a client secret (public, private_key_jwt or none) omit ClientSecret. RedirectURIs
// are only parameterized when present (e.g. M2M agents using client_credentials have no redirect URIs).
// A control plane's export refers to the owner, so that each gateway names its own, except a personal
// agent's, which is the user the agent acts for. A template export writes the owner as it is: a template
// is filled in as text, which an owner's ID, being free text, could break.
func (e *agentExporter) GetResourceRulesForResource(ctx context.Context,
	resource interface{}) *declarativeresource.ResourceRules {
	a, ok := resource.(*model.AgentGetResponse)
	if !ok {
		return e.GetResourceRules()
	}

	hasNoClientSecret := false
	hasRedirectURIs := false
	for _, inbound := range a.InboundAuthConfig {
		if inbound.OAuthConfig == nil {
			continue
		}
		if !inboundclient.UsesClientSecret(inbound.OAuthConfig) {
			hasNoClientSecret = true
		}
		if len(inbound.OAuthConfig.RedirectURIs) > 0 {
			hasRedirectURIs = true
		}
	}

	variables := []string{"InboundAuthConfig[].OAuthConfig.ClientID"}
	if (e.references || declarativeresource.WritesValueReferences(ctx)) && a.Owner != nil &&
		a.Kind != providers.AgentKindPersonalAssistant {
		variables = append(variables, ownerVariables...)
	}
	var secrets []string
	if !hasNoClientSecret {
		secrets = append(secrets, "InboundAuthConfig[].OAuthConfig.ClientSecret")
	}

	rules := &declarativeresource.ResourceRules{Variables: variables, SecretVariables: secrets,
		DynamicPropertyFields: []string{"Credentials"}}
	if hasRedirectURIs {
		rules.ArrayVariables = []string{"InboundAuthConfig[].OAuthConfig.RedirectURIs"}
	}
	return rules
}

// makeAgentDeclarativeConfig returns the entity loader configuration for agents.
func makeAgentDeclarativeConfig(agentSvc AgentServiceInterface) entity.DeclarativeLoaderConfig {
	return entity.DeclarativeLoaderConfig{
		Directory: "agents",
		Category:  providers.EntityCategoryAgent,
		Parser:    makeAgentEntityParser(agentSvc),
	}
}

// makeAgentSharingConfig returns the loader configuration the sharing framework reads an agent's declared
// policies with. A policy is carried inside the agent document that declares it.
func makeAgentSharingConfig(agentSvc AgentServiceInterface) sharing.DeclarativeLoaderConfig {
	return sharing.DeclarativeLoaderConfig{
		ResourceType:  agentSharingType,
		DirectoryName: "agents",
		Parser:        makeAgentSharingParser(agentSvc),
	}
}

// agentSharingDocument is the part of an agent document the sharing framework reads.
type agentSharingDocument struct {
	ID              string                  `yaml:"id"`
	SharingPolicies []sharing.PolicyRequest `yaml:"sharingPolicies,omitempty"`
}

// makeAgentSharingParser returns a parser that reads the sharing half of one agent document. The policies
// are declared against the unit the agent was loaded into, which the document may name by handle.
func makeAgentSharingParser(
	agentSvc AgentServiceInterface,
) func([]byte) (*sharing.DeclaredResourcePolicies, error) {
	return func(data []byte) (*sharing.DeclaredResourcePolicies, error) {
		var doc agentSharingDocument
		if err := yaml.Unmarshal(data, &doc); err != nil {
			return nil, fmt.Errorf("failed to parse agent YAML: %w", err)
		}
		if len(doc.SharingPolicies) == 0 {
			return &sharing.DeclaredResourcePolicies{ResourceID: doc.ID}, nil
		}

		a, svcErr := agentSvc.GetAgent(security.WithRuntimeContext(context.Background()), doc.ID, true)
		if svcErr != nil {
			return nil, fmt.Errorf("failed to read agent '%s' for its sharing policies: %s",
				doc.ID, svcErr.Error.DefaultValue)
		}
		name := a.Display
		if name == "" {
			name = a.ID
		}
		return &sharing.DeclaredResourcePolicies{
			ResourceID:   a.ID,
			ResourceName: name,
			OwningOUID:   a.OUID,
			Policies:     doc.SharingPolicies,
		}, nil
	}
}

// makeAgentEntityParser returns a parser that converts agent YAML into an providers.Entity.
func makeAgentEntityParser(
	agentSvc AgentServiceInterface,
) func([]byte) (*providers.Entity, json.RawMessage, json.RawMessage, error) {
	return func(data []byte) (*providers.Entity, json.RawMessage, json.RawMessage, error) {
		if agentSvc == nil {
			return nil, nil, nil, fmt.Errorf("agent service is required for declarative entity parsing")
		}

		var req model.AgentRequestWithID
		if err := yaml.Unmarshal(data, &req); err != nil {
			return nil, nil, nil, fmt.Errorf("failed to parse agent YAML: %w", err)
		}

		var attributesJSON json.RawMessage
		if len(req.Attributes) > 0 {
			raw, err := json.Marshal(req.Attributes)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("failed to marshal agent attributes: %w", err)
			}
			attributesJSON = raw
		}

		agent := &providers.Agent{
			ID:          req.ID,
			OUID:        req.OUID,
			OUHandle:    req.OUHandle,
			ProjectID:   req.ProjectID,
			Type:        req.Type,
			Description: req.Description,
			LogoURL:     req.LogoURL,
			Owner:       req.Owner,
			Attributes:  attributesJSON,
			Kind:        req.Kind,
			InboundAuthProfile: providers.InboundAuthProfile{
				AuthFlowID:                req.AuthFlowID,
				AuthFlowHandle:            req.AuthFlowHandle,
				DeviceGrantFlowID:         req.DeviceGrantFlowID,
				DeviceGrantFlowHandle:     req.DeviceGrantFlowHandle,
				CIBAFlowID:                req.CIBAFlowID,
				CIBAFlowHandle:            req.CIBAFlowHandle,
				RegistrationFlowID:        req.RegistrationFlowID,
				RegistrationFlowHandle:    req.RegistrationFlowHandle,
				IsRegistrationFlowEnabled: req.IsRegistrationFlowEnabled,
				RecoveryFlowID:            req.RecoveryFlowID,
				RecoveryFlowHandle:        req.RecoveryFlowHandle,
				IsRecoveryFlowEnabled:     req.IsRecoveryFlowEnabled,
				SignOutFlowID:             req.SignOutFlowID,
				SignOutFlowHandle:         req.SignOutFlowHandle,
				ThemeID:                   req.ThemeID,
				LayoutID:                  req.LayoutID,
				Assertion:                 req.Assertion,
				LoginConsent:              req.LoginConsent,
				AllowedUserTypes:          req.AllowedUserTypes,
				AllowedAgentTypes:         req.AllowedAgentTypes,
				PasskeyAllowedOrigins:     req.PasskeyAllowedOrigins,
				Attestation:               req.Attestation,
			},
			InboundAuthConfig: req.InboundAuthConfig,
		}
		clientID, clientSecret, _, svcErr := agentSvc.ValidateAgent(
			security.WithRuntimeContext(context.Background()), agent, req.ID)
		if svcErr != nil {
			return nil, nil, nil, fmt.Errorf("failed to validate agent '%s': %v", req.ID, svcErr)
		}

		validUntil, err := resolveDeclarativeValidUntil(req.ValidUntil)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("failed to validate agent '%s': %w", req.ID, err)
		}

		// agent.OUID may have been resolved from OUHandle by ValidateAgent.
		e, sysCredsJSON, buildErr := buildAgentEntity(
			req.ID, req.Type, agent.OUID, attributesJSON,
			model.AgentSystemAttributes{
				Description: req.Description,
				Owner:       agent.Owner,
				ClientID:    clientID,
				Kind:        req.Kind,
			},
			clientSecret, validUntil,
		)
		if buildErr != nil {
			return nil, nil, nil, fmt.Errorf("failed to build agent entity for '%s': %w", req.ID, buildErr)
		}
		sysCredsJSON, buildErr = withDeclarativeCredentials(sysCredsJSON, req.Credentials)
		if buildErr != nil {
			return nil, nil, nil, fmt.Errorf("failed to read the credentials of agent '%s': %w", req.ID, buildErr)
		}
		e.ProjectID = agent.ProjectID

		return e, nil, sysCredsJSON, nil
	}
}

// withDeclarativeCredentials adds a declarative agent's credentials to its system credentials, each as
// the plaintext value the loader hashes. A credential is a string. None may be one the system sets
// itself, such as the client secret or a passkey, since the entity layer verifies a credential by its
// name whichever column holds it.
func withDeclarativeCredentials(sysCreds json.RawMessage,
	credentials map[string]interface{}) (json.RawMessage, error) {
	if len(credentials) == 0 {
		return sysCreds, nil
	}
	merged := map[string]interface{}{}
	if len(sysCreds) > 0 {
		if err := json.Unmarshal(sysCreds, &merged); err != nil {
			return nil, err
		}
	}
	for credType, value := range credentials {
		if slices.Contains(authnprovidercm.SystemCredentialTypes, credType) ||
			slices.Contains(authnprovidercm.InternalCredentialTypes, credType) {
			return nil, fmt.Errorf("%q is set by the system, not declared", credType)
		}
		text, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("credential %q is not a string", credType)
		}
		merged[credType] = text
	}
	return json.Marshal(merged)
}

// makeAgentInboundConfig returns the inbound client loader configuration for agents.
func makeAgentInboundConfig(agentSvc AgentServiceInterface) inboundmodel.DeclarativeLoaderConfig {
	return inboundmodel.DeclarativeLoaderConfig{
		ResourceType:  "Agent",
		DirectoryName: "agents",
		Parser:        makeAgentInboundParser(agentSvc),
		Validator: func(p *inboundmodel.InboundClient) error {
			if p == nil {
				return fmt.Errorf("parsed inbound client is nil")
			}
			return nil
		},
	}
}

// makeAgentInboundParser returns a parser that converts agent YAML into an InboundClient.
func makeAgentInboundParser(agentSvc AgentServiceInterface) func([]byte) (*inboundmodel.InboundClient, error) {
	return func(data []byte) (*inboundmodel.InboundClient, error) {
		var req model.AgentRequestWithID
		if err := yaml.Unmarshal(data, &req); err != nil {
			return nil, fmt.Errorf("failed to parse agent YAML: %w", err)
		}

		agent := &providers.Agent{
			ID:          req.ID,
			OUID:        req.OUID,
			OUHandle:    req.OUHandle,
			Type:        req.Type,
			Description: req.Description,
			LogoURL:     req.LogoURL,
			Owner:       req.Owner,
			Kind:        req.Kind,
			InboundAuthProfile: providers.InboundAuthProfile{
				AuthFlowID:                req.AuthFlowID,
				AuthFlowHandle:            req.AuthFlowHandle,
				DeviceGrantFlowID:         req.DeviceGrantFlowID,
				DeviceGrantFlowHandle:     req.DeviceGrantFlowHandle,
				CIBAFlowID:                req.CIBAFlowID,
				CIBAFlowHandle:            req.CIBAFlowHandle,
				RegistrationFlowID:        req.RegistrationFlowID,
				RegistrationFlowHandle:    req.RegistrationFlowHandle,
				IsRegistrationFlowEnabled: req.IsRegistrationFlowEnabled,
				RecoveryFlowID:            req.RecoveryFlowID,
				RecoveryFlowHandle:        req.RecoveryFlowHandle,
				IsRecoveryFlowEnabled:     req.IsRecoveryFlowEnabled,
				SignOutFlowID:             req.SignOutFlowID,
				SignOutFlowHandle:         req.SignOutFlowHandle,
				ThemeID:                   req.ThemeID,
				LayoutID:                  req.LayoutID,
				Assertion:                 req.Assertion,
				LoginConsent:              req.LoginConsent,
				AllowedUserTypes:          req.AllowedUserTypes,
				AllowedAgentTypes:         req.AllowedAgentTypes,
				PasskeyAllowedOrigins:     req.PasskeyAllowedOrigins,
				Attestation:               req.Attestation,
			},
			InboundAuthConfig: req.InboundAuthConfig,
		}
		_, _, resolvedClient, svcErr := agentSvc.ValidateAgent(
			security.WithRuntimeContext(context.Background()), agent, req.ID)
		if svcErr != nil {
			return nil, fmt.Errorf("failed to validate agent '%s': %v", req.ID, svcErr)
		}

		resolvedClient.ID = req.ID
		resolvedClient.IsReadOnly = true
		setLogoProperty(&resolvedClient, req.LogoURL)

		// ValidateAgent may have completed the OAuth config (a personal agent's setup), so it is read back.
		oauthProfile := buildOAuthProfile(agent.InboundAuthConfig)
		if oauthProfile != nil {
			if resolvedClient.Properties == nil {
				resolvedClient.Properties = make(map[string]interface{})
			}
			resolvedClient.Properties[inboundclient.PropOAuthProfile] = *oauthProfile
		}

		return &resolvedClient, nil
	}
}
