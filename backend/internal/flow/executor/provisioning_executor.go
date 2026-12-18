// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/thunder-id/thunderid/internal/entityprovider"
	"github.com/thunder-id/thunderid/internal/entitytype"
	entitytypemodel "github.com/thunder-id/thunderid/internal/entitytype/model"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/group"
	"github.com/thunder-id/thunderid/internal/role"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/security"
	systemutils "github.com/thunder-id/thunderid/internal/system/utils"
)

// entityRef locates where an entity is provisioned: its entity type within the category, and the
// organization unit that owns it.
type entityRef struct {
	entityType string
	ouID       string
}

// provisioningExecutor implements the ExecutorInterface for entity provisioning in a flow.
//
// The node's mode property names the entity category to provision. Only the create step is bound
// to that category; the steps around it take it as an argument.
type provisioningExecutor struct {
	providers.Executor
	identifyingExecutorInterface
	entityProvider        entityprovider.EntityProviderInterface
	userMgtProvider       providers.UserMgtProvider
	agentMgtProvider      providers.AgentMgtProvider
	groupService          group.GroupServiceInterface
	roleService           role.RoleServiceInterface
	roleAssignmentService role.RoleAssignmentServiceInterface
	entityTypeService     entitytype.EntityTypeServiceInterface
	authnProvider         providers.AuthnProviderManager
	logger                *log.Logger
}

var _ providers.Executor = (*provisioningExecutor)(nil)
var _ identifyingExecutorInterface = (*provisioningExecutor)(nil)
var _ agentMgtProviderConsumerInterface = (*provisioningExecutor)(nil)

// newProvisioningExecutor creates a new instance of ProvisioningExecutor.
func newProvisioningExecutor(
	flowFactory core.FlowFactoryInterface,
	groupService group.GroupServiceInterface,
	roleService role.RoleServiceInterface,
	roleAssignmentService role.RoleAssignmentServiceInterface,
	entityProvider entityprovider.EntityProviderInterface,
	userMgtProvider providers.UserMgtProvider,
	agentMgtProvider providers.AgentMgtProvider,
	entityTypeService entitytype.EntityTypeServiceInterface,
	authnProvider providers.AuthnProviderManager,
) *provisioningExecutor {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, ExecutorNameProvisioning),
		log.String(log.LoggerKeyExecutorName, ExecutorNameProvisioning))

	base := flowFactory.CreateExecutor(ExecutorNameProvisioning, providers.ExecutorTypeRegistration,
		[]providers.Input{}, []providers.Input{}, &providers.ExecutorMeta{
			SupportedFlowTypes: []providers.FlowType{
				providers.FlowTypeAuthentication,
				providers.FlowTypeRegistration,
				providers.FlowTypeUserOnboarding,
				providers.FlowTypeAdministration,
				providers.FlowTypeInvitation,
			},
			SupportedProperties: []providers.ExecutorSupportedProperties{
				{Property: propertyKeyDelegated},
				{Property: propertyKeyDynamicInputsIncludeOptional},
				{Property: propertyKeyDynamicInputsIncludeOptionalCredentials},
				{Property: propertyKeyMaxDynamicInputsPerPrompt},
				{Property: common.NodePropertyAssignGroup},
				{Property: common.NodePropertyAssignRole},
				{Property: common.NodePropertyAllowCrossOUProvisioning},
				{Property: propertyKeyProvisioningOU},
			},
		})

	identifyingExec := newIdentifyingExecutor(ExecutorNameProvisioning,
		[]providers.Input{}, []providers.Input{}, flowFactory, entityProvider, nil, nil)

	return &provisioningExecutor{
		Executor:                     base,
		identifyingExecutorInterface: identifyingExec,
		entityProvider:               entityProvider,
		userMgtProvider:              userMgtProvider,
		agentMgtProvider:             agentMgtProvider,
		groupService:                 groupService,
		roleService:                  roleService,
		roleAssignmentService:        roleAssignmentService,
		entityTypeService:            entityTypeService,
		authnProvider:                authnProvider,
		logger:                       logger,
	}
}

// setAgentMgtProvider injects the agent provider. See SetAgentMgtProvider.
func (p *provisioningExecutor) setAgentMgtProvider(provider providers.AgentMgtProvider) {
	p.agentMgtProvider = provider
}

// Execute provisions an entity of the node's category. It runs the category-independent
// preparation, hands the collected attributes to the category's create step, and finishes with the
// category-independent work that follows a create.
func (p *provisioningExecutor) Execute(ctx *providers.NodeContext) (*providers.ExecutorResponse, error) {
	logger := p.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))
	logger.Debug(ctx.Context, "Executing provisioning executor")

	execResp := &providers.ExecutorResponse{
		AdditionalData: make(map[string]string),
		RuntimeData:    make(map[string]string),
		AuthUser:       ctx.AuthUser,
	}

	category, err := categoryFromContext(ctx)
	if err != nil {
		return execResp, err
	}

	// An agent is created by an administrator, or registered by a user as a personal agent that acts
	// for them. Self-registration never creates an agent that acts with its own authority.
	if category == entitytype.TypeCategoryAgent && ctx.FlowType != providers.FlowTypeAdministration {
		if ctx.FlowType != providers.FlowTypeRegistration {
			return execResp, fmt.Errorf("agent provisioning is not supported in a %s flow", ctx.FlowType)
		}
		if providers.AgentKind(collectedValue(ctx, kindKey)) != providers.AgentKindPersonalAssistant {
			logger.Debug(ctx.Context, "Only a personal agent can be provisioned in a registration flow")
			execResp.Status = providers.ExecFailure
			execResp.Error = &ErrSelfRegNotSupportedForAgents

			return execResp, nil
		}
	}

	// A resolved user needs no provisioning. Checked before required inputs so the user is not
	// prompted for attributes they already have. Registration flows still apply the existing-user
	// rules.
	if ctx.FlowType == providers.FlowTypeAuthentication {
		if resolvedID := p.GetUserIDFromContext(ctx, execResp, p.authnProvider); resolvedID != "" {
			logger.Debug(ctx.Context, "User already exists, skipping provisioning")
			execResp.Status = providers.ExecComplete
			return execResp, nil
		}
		// Several users hold the federated identity's link and no Resolve User node picked one, so
		// provisioning would add yet another holder.
		if ctx.RuntimeData[common.RuntimeKeyEntityState] == entityStateAmbiguous {
			logger.Debug(ctx.Context, "Several users hold the federated identity's link, refusing to provision")
			execResp.Status = providers.ExecFailure
			execResp.Error = errForEntityCategory(ErrAmbiguousEntityIdentity, category)
			return execResp, nil
		}
	}

	// Unsettled linking candidates mean provisioning would duplicate one of those accounts. Checked
	// before the registration shortcut below, so an account a failed verification signed in does not
	// complete the registration.
	if ctx.RuntimeData[common.RuntimeKeyLinkingCandidateUserIDs] != "" {
		logger.Debug(ctx.Context, "Linking candidate was never verified, refusing to provision")
		execResp.Status = providers.ExecFailure
		execResp.Error = &ErrUnverifiedLinkingCandidate
		return execResp, nil
	}

	// A federated identity resolves users only through its recorded links, and no input can change
	// which users those are, so registration applies the existing-user rules to the link's holders
	// before prompting for attributes. With cross-OU provisioning, holders in other OUs do not count,
	// so registering into an OU where nobody holds the link provisions a new user with it. An agent is
	// never linked to a federated identity: one in the flow belongs to the user who signed in.
	if isSelfRegistering(ctx) && category != entitytype.TypeCategoryAgent {
		if federated := federatedIdentityFrom(ctx); federated != nil {
			holderIDs, err := p.registrationLinkHolders(ctx, category, federated, execResp)
			if err != nil {
				return nil, err
			}
			if len(holderIDs) > 0 {
				err = p.applyExistingLinkHolderRules(ctx, category, holderIDs, execResp, logger)
				if err != nil {
					return nil, err
				}
				return execResp, nil
			}
		}
	}

	// Authentication auto-provisions only an entity it marked eligible.
	if ctx.FlowType == providers.FlowTypeAuthentication {
		eligible, ok := ctx.RuntimeData[common.RuntimeKeyUserEligibleForProvisioning]
		if !ok || eligible != dataValueTrue {
			logger.Debug(ctx.Context, "Entity is not eligible for auto provisioning, skipping execution")
			execResp.Status = providers.ExecComplete
			return execResp, nil
		}
	}

	attributes, proceed, err := p.prepareProvisioning(ctx, category, execResp, logger)
	if err != nil {
		return nil, err
	}
	if !proceed {
		return execResp, nil
	}

	entityID, svcErr := p.createEntity(ctx, category, attributes, execResp, logger)
	if svcErr != nil {
		execResp.Status = providers.ExecFailure
		execResp.Error = svcErr
		return execResp, nil
	}
	if category == entitytype.TypeCategoryUser {
		execResp.RuntimeData[userAttributeUserID] = entityID
	}

	return p.completeProvisioning(ctx, category, entityID, execResp, logger), nil
}

// isSelfRegistering reports whether the flow registers the person running it: self-registration, or
// accepting an invitation.
func isSelfRegistering(ctx *providers.NodeContext) bool {
	return ctx.FlowType == providers.FlowTypeRegistration || ctx.FlowType == providers.FlowTypeUserOnboarding
}

// registrationLinkHolders returns the users holding the federated identity's link that count against
// registering it. With cross-OU provisioning only holders in the target OU count.
func (p *provisioningExecutor) registrationLinkHolders(ctx *providers.NodeContext,
	category entitytype.TypeCategory, federated *core.ExternalIdentity,
	execResp *providers.ExecutorResponse) ([]string, error) {
	holders, epErr := p.entityProvider.GetLinkedEntities(ctx.Context, federated.IdpID, federated.Sub)
	if epErr != nil {
		if epErr.Code != entityprovider.ErrorCodeNotImplemented {
			return nil, errors.New("failed to retrieve the users linked to the federated identity")
		}
		// An entity provider that cannot list the holders leaves the authentication provider's
		// resolution as the only answer.
		if resolvedID := p.GetUserIDFromContext(ctx, execResp, p.authnProvider); resolvedID != "" {
			return []string{resolvedID}, nil
		}
		return nil, nil
	}

	targetOUID := ""
	if isCrossOUProvisioningAllowed(ctx) {
		ref, err := p.getTargetEntityRef(ctx, category)
		if err != nil {
			return nil, err
		}
		targetOUID = ref.ouID
	}
	holderIDs := make([]string, 0, len(holders))
	for _, holder := range holders {
		if targetOUID == "" || holder.OUID == targetOUID {
			holderIDs = append(holderIDs, holder.ID)
		}
	}
	return holderIDs, nil
}

// applyExistingLinkHolderRules completes registration as the one user holding the link when
// registering an existing user is allowed, and fails it otherwise. It returns an error only for a
// server fault while binding the holder.
func (p *provisioningExecutor) applyExistingLinkHolderRules(ctx *providers.NodeContext,
	category entitytype.TypeCategory, holderIDs []string, execResp *providers.ExecutorResponse,
	logger *log.Logger) error {
	logger.Debug(ctx.Context, "Federated identity is already linked to a user",
		log.Int("holderCount", len(holderIDs)))
	if len(holderIDs) > 1 || !isAllowRegistrationWithExistingUserRuntimeFlagSet(ctx) {
		execResp.Status = providers.ExecFailure
		execResp.Error = errForEntityCategory(ErrEntityAlreadyExists, category)
		return nil
	}
	// Signing in the account holding the link picks it when several users hold the link, and runs the
	// deferred sync of the federated sign-in.
	if svcErr := authenticateEntityByID(ctx, p.authnProvider, holderIDs[0], execResp.AuthUser,
		execResp, false); svcErr != nil {
		if svcErr.Type == tidcommon.ServerErrorType {
			return fmt.Errorf("failed to bind the existing link holder: %s", svcErr.Code)
		}
		execResp.Status = providers.ExecFailure
		execResp.Error = cmp.Or(statedHold(svcErr), errForEntityCategory(ErrEntityAuthFailed, category))
		return nil
	}
	execResp.Status = providers.ExecComplete
	return nil
}

// categoryFromContext resolves the category a provisioning node works on: the one a type resolver
// put in the runtime data, or the default category when no resolver ran.
func categoryFromContext(ctx *providers.NodeContext) (entitytype.TypeCategory, error) {
	name := ctx.RuntimeData[categoryNameKey]
	if name == "" {
		return defaultProvisioningCategory, nil
	}
	category := entitytype.TypeCategory(name)
	if !category.IsValid() {
		return "", fmt.Errorf("invalid category: %s", name)
	}
	return category, nil
}

// prepareProvisioning runs everything that happens before an entity exists: input collection,
// attribute resolution against the entity type schema, and identification of an entity that
// already matches. It returns the attributes to create the entity with. A false proceed means
// execResp already carries the outcome of the node.
func (p *provisioningExecutor) prepareProvisioning(ctx *providers.NodeContext,
	category entitytype.TypeCategory, execResp *providers.ExecutorResponse, logger *log.Logger,
) (map[string]interface{}, bool, error) {
	if !p.hasRequiredInputs(ctx, category, execResp) {
		if execResp.Status == providers.ExecFailure {
			return nil, false, nil
		}

		logger.Debug(ctx.Context, "Required inputs for provisioning executor is not provided")
		execResp.Status = providers.ExecUserInputRequired
		return nil, false, nil
	}

	identifyingAttrs, credentialAttrs, err := p.getAttributesForProvisioning(ctx, category)
	if err != nil {
		return nil, false, err
	}
	// A federated sign-in creates the user even with no attribute to save, as when its connection keeps
	// the attributes to the session, so its link is kept.
	if len(identifyingAttrs) == 0 && len(credentialAttrs) == 0 &&
		!hasRecordValues(ctx, category) && (category != entitytype.TypeCategoryUser ||
		federatedIdentityFrom(ctx) == nil) {
		logger.Debug(ctx.Context, "No entity attributes provided for provisioning")
		execResp.Status = providers.ExecFailure
		execResp.Error = errForEntityCategory(ErrProvisioningAttrsMissing, category)
		return nil, false, nil
	}

	proceed, err := p.resolveExistingEntity(ctx, category, identifyingAttrs, execResp, logger)
	if err != nil || !proceed {
		return nil, false, err
	}

	// Merge identifying and credential attributes for entity creation
	attributes := make(map[string]interface{}, len(identifyingAttrs)+len(credentialAttrs))
	for k, v := range identifyingAttrs {
		attributes[k] = v
	}
	for k, v := range credentialAttrs {
		attributes[k] = v
	}
	return attributes, true, nil
}

// resolveExistingEntity identifies an entity that already matches the provisioning attributes and
// decides whether provisioning can still go ahead. A user this execution already resolved is the
// existing user. A false return means execResp already carries the outcome of the node.
//
// With no attributes to match on there is nothing to identify by, which is reachable whenever a
// schema declares every attribute optional and none is supplied. Identification is skipped rather
// than attempted, since an empty filter matches on nothing rather than on everything.
func (p *provisioningExecutor) resolveExistingEntity(ctx *providers.NodeContext,
	category entitytype.TypeCategory, identifyingAttrs map[string]interface{},
	execResp *providers.ExecutorResponse, logger *log.Logger,
) (bool, error) {
	if category == entitytype.TypeCategoryUser {
		if resolvedID := p.GetUserIDFromContext(ctx, execResp, p.authnProvider); resolvedID != "" {
			return p.handleExistingEntity(ctx, category, resolvedID, execResp, logger)
		}
		// A federated identity resolves an existing user only through its recorded link, so it is
		// never matched on attributes.
		if federatedIdentityFrom(ctx) != nil {
			return true, nil
		}
	}

	if len(identifyingAttrs) == 0 {
		logger.Debug(ctx.Context, "No identifying attributes provided, skipping identification")
		return true, nil
	}

	// The existence lookup is deployment-wide: a user outside a sign-in boundary must still be found,
	// or provisioning would attempt a duplicate create.
	identifyCtx := security.WithRuntimeContext(context.Background())
	entityID, err := p.IdentifyEntity(identifyCtx, identifyingAttrs, execResp, category)
	if err != nil {
		logger.Error(ctx.Context, "Failed to identify the entity", log.Error(err))
		execResp.Status = providers.ExecFailure
		execResp.Error = errForEntityCategory(ErrFailedToIdentifyEntity, category)
		return false, nil
	}
	if execResp.Status == providers.ExecFailure &&
		execResp.Error != nil && execResp.Error.Code == ErrAmbiguousEntityIdentity.Code &&
		isCrossOUProvisioningAllowed(ctx) {
		resolved, resolveErr := p.resolveAmbiguousEntityForProvisioning(ctx, category, identifyingAttrs)
		if resolveErr != nil {
			return false, resolveErr
		}
		entityID = resolved
		execResp.Status = ""
		execResp.Error = nil
	}
	if execResp.Status == providers.ExecFailure &&
		(execResp.Error == nil || execResp.Error.Code != ErrEntityNotFound.Code) {
		return false, nil
	}
	// clear execResp set by IdentifyEntity
	execResp.Status = ""
	execResp.Error = nil
	if entityID != nil && *entityID != "" {
		return p.handleExistingEntity(ctx, category, *entityID, execResp, logger)
	}

	return true, nil
}

// createEntity provisions the entity through the management service its category owns, and returns
// the identifier the store assigned.
func (p *provisioningExecutor) createEntity(ctx *providers.NodeContext, category entitytype.TypeCategory,
	attributes map[string]interface{}, execResp *providers.ExecutorResponse,
	logger *log.Logger) (string, *tidcommon.ServiceError) {
	var entityID string

	switch category {
	case entitytype.TypeCategoryUser:
		createdUser, svcErr := p.createUserInStore(ctx, attributes)
		if svcErr != nil {
			return "", p.handleCreateEntityError(ctx, category, svcErr, logger)
		}
		if createdUser != nil {
			entityID = createdUser.ID
		}
	case entitytype.TypeCategoryAgent:
		createdAgent, svcErr := p.createAgentInStore(ctx, attributes)
		if svcErr != nil {
			return "", p.handleCreateEntityError(ctx, category, svcErr, logger)
		}
		if createdAgent != nil {
			entityID = createdAgent.ID
			addAgentDataToResponse(execResp, createdAgent)
		}
	default:
		logger.Error(ctx.Context, "Provisioning is not supported for the entity category",
			log.String("category", string(category)))
		return "", errForEntityCategory(ErrProvisioningFailed, category)
	}

	if entityID == "" {
		logger.Error(ctx.Context, "Provisioned entity has no identifier")
		return "", errForEntityCategory(ErrProvisioningFailed, category)
	}

	logger.Debug(ctx.Context, "Entity created successfully",
		log.MaskedString(log.LoggerKeyEntityID, entityID))
	return entityID, nil
}

// completeProvisioning runs the steps that follow a create: group and role assignment,
// authentication as the provisioned entity, and the runtime flags the rest of the flow reads.
func (p *provisioningExecutor) completeProvisioning(ctx *providers.NodeContext,
	category entitytype.TypeCategory, entityID string, execResp *providers.ExecutorResponse,
	logger *log.Logger) *providers.ExecutorResponse {
	if err := p.assignGroupsAndRoles(ctx, category, entityID); err != nil {
		logger.Error(ctx.Context, "Failed to assign groups and roles to the provisioned entity",
			log.MaskedString(log.LoggerKeyEntityID, entityID),
			log.Error(err))
		execResp.Status = providers.ExecFailure
		execResp.Error = errForEntityCategory(ErrProvisioningAssignmentFailed, category)
		return execResp
	}

	// An agent is never the flow's signed-in entity: whoever created it, or the user who registered it,
	// stays signed in.
	if category != entitytype.TypeCategoryAgent {
		p.authenticateProvisionedEntity(ctx, category, entityID, execResp)
		if execResp.Status == providers.ExecFailure {
			return execResp
		}
	}

	execResp.Status = providers.ExecComplete

	// Record the auto-provisioning so later nodes can tell it from an ordinary sign-in.
	if ctx.FlowType == providers.FlowTypeAuthentication {
		execResp.RuntimeData[common.RuntimeKeyUserAutoProvisioned] = dataValueTrue
	}

	return execResp
}

<<<<<<< HEAD
// authenticateProvisionedEntity authenticates the newly provisioned entity and updates the
// executor response.
func (p *provisioningExecutor) authenticateProvisionedEntity(ctx *providers.NodeContext,
	category entitytype.TypeCategory, entityID string, execResp *providers.ExecutorResponse) {
	if svcErr := authenticateEntityByID(ctx, p.authnProvider, entityID, execResp.AuthUser, execResp,
		true); svcErr != nil {
=======
// skipsAuthenticationProvisioning reports whether an authentication flow skips provisioning: a
// resolved user needs none unless cross-OU provisioning creates one for them in the target OU, and
// only a user marked eligible is provisioned. The resolved user is checked before required inputs so
// the user is not prompted for attributes they already have.
func (p *provisioningExecutor) skipsAuthenticationProvisioning(ctx *providers.NodeContext,
	execResp *providers.ExecutorResponse, logger *log.Logger) (bool, error) {
	if resolvedID := p.GetUserIDFromContext(ctx, execResp, p.authnProvider); resolvedID != "" {
		outside, err := p.isOutsideCrossOUTarget(ctx, resolvedID)
		if err != nil {
			return false, err
		}
		if !outside {
			logger.Debug(ctx.Context, "User already exists, skipping provisioning")
			return true, nil
		}
		logger.Debug(ctx.Context, "Resolved user is outside the target OU, continuing with cross-OU provisioning")
	}

	if ctx.RuntimeData[common.RuntimeKeyUserEligibleForProvisioning] != dataValueTrue {
		logger.Debug(ctx.Context, "User is not eligible for provisioning, skipping execution")
		return true, nil
	}

	return false, nil
}

// isOutsideCrossOUTarget reports whether cross-OU provisioning applies to userID: it is allowed, a
// target OU is set, and the user is in another OU.
func (p *provisioningExecutor) isOutsideCrossOUTarget(ctx *providers.NodeContext, userID string) (bool, error) {
	if !isCrossOUProvisioningAllowed(ctx) {
		return false, nil
	}

	ref, err := p.getTargetEntityRef(ctx)
	if err != nil {
		return false, err
	}
	if ref.ouID == "" {
		return false, nil
	}

	user, getUserErr := p.entityProvider.GetEntity(ctx.Context, userID)
	if getUserErr != nil {
		return false, errors.New("failed to retrieve the resolved user")
	}

	return user.OUID != ref.ouID, nil
}

// authenticateProvisionedUser authenticates the newly provisioned user and updates the executor response.
func (p *provisioningExecutor) authenticateProvisionedUser(ctx *providers.NodeContext, userID string,
	execResp *providers.ExecutorResponse) {
	credential := map[string]interface{}{
		authnprovidercm.CredentialTypeProvisionedEntityID: userID,
	}
	authUser, authenticatedClaims, err := p.authnProvider.AuthenticateUser(ctx.Context, nil, credential,
		nil, nil, execResp.AuthUser)
	if !authUser.IsAuthenticated() || err != nil {
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		execResp.Status = providers.ExecFailure
		execResp.Error = cmp.Or(statedHold(svcErr), errForEntityCategory(ErrEntityAuthFailed, category))
	}
}

// handleNonProvisionableEntityInAuthentication sets the exec response when an existing entity is
// found during an authentication flow and provisioning cannot proceed.
// Provisioning is simply skipped and the flow continues with the existing entity.
func (p *provisioningExecutor) handleNonProvisionableEntityInAuthentication(ctx *providers.NodeContext,
	execResp *providers.ExecutorResponse) {
	p.logger.Debug(ctx.Context, "Skipping provisioning and continuing with the existing entity")
	execResp.Status = providers.ExecComplete
}

// handleNonProvisionableEntityInRegistration sets the exec response when an existing entity is
// found during a registration or onboarding flow and provisioning cannot proceed.
// It either allows the flow to skip provisioning, prompts for different input, or fails immediately.
func (p *provisioningExecutor) handleNonProvisionableEntityInRegistration(ctx *providers.NodeContext,
	execResp *providers.ExecutorResponse, existsErr *tidcommon.ServiceError) {
	if isAllowRegistrationWithExistingUserRuntimeFlagSet(ctx) {
		execResp.Status = providers.ExecComplete
		return
	}
	requiredInputs := p.GetRequiredInputs(ctx)
	if len(requiredInputs) > 0 {
		// Existing entity identified based on user input attributes.
		// Allow the user to input different attributes for registration.
		execResp.Status = providers.ExecUserInputRequired
		execResp.Inputs = requiredInputs
		execResp.Error = existsErr
		return
	}
	// Existing entity identified without user input attributes.
	// The user cannot recover from the error by changing input, so fail immediately.
	execResp.Status = providers.ExecFailure
	execResp.Error = existsErr
}

// handleExistingEntity handles the case where an entity with the given ID already exists.
// Returns true if provisioning should proceed (cross-OU case), false if execution should stop.
func (p *provisioningExecutor) handleExistingEntity(ctx *providers.NodeContext,
	category entitytype.TypeCategory, entityID string, execResp *providers.ExecutorResponse,
	logger *log.Logger) (bool, error) {
	logger.Debug(ctx.Context, "Entity already exists", log.MaskedString(log.LoggerKeyEntityID, entityID))

	if !isCrossOUProvisioningAllowed(ctx) {
		logger.Debug(ctx.Context, "Cross OU provisioning is not allowed")
		if ctx.FlowType == providers.FlowTypeAuthentication {
			p.handleNonProvisionableEntityInAuthentication(ctx, execResp)
			return false, nil
		}
		p.handleNonProvisionableEntityInRegistration(ctx, execResp,
			errForEntityCategory(ErrEntityAlreadyExists, category))
		return false, nil
	}

	// Cross-OU provisioning is allowed.
	ref, err := p.getTargetEntityRef(ctx, category)
	if err != nil {
		return false, err
	}
	targetOUID := ref.ouID
	if targetOUID == "" {
		logger.Debug(ctx.Context, "Target OU for cross-OU provisioning is not set")
		// Cross-OU provisioning is not intended.
		if ctx.FlowType == providers.FlowTypeAuthentication {
			p.handleNonProvisionableEntityInAuthentication(ctx, execResp)
			return false, nil
		}
		p.handleNonProvisionableEntityInRegistration(ctx, execResp,
			errForEntityCategory(ErrCrossOUProvisioningTargetMissing, category))
		return false, nil
	}

<<<<<<< HEAD
	existingEntity, getEntityErr := p.entityProvider.GetEntityProfile(ctx.Context, entityID)
	if getEntityErr != nil {
		return false, errors.New("failed to retrieve the existing entity")
=======
	existingUser, getUserErr := p.entityProvider.GetEntity(ctx.Context, userID)
	if getUserErr != nil {
		return false, errors.New("failed to retrieve existing user")
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	}

	if existingEntity.OUID == targetOUID {
		logger.Debug(ctx.Context, "Existing entity is in the target OU")
		// Cross-OU provisioning is not intended.
		if ctx.FlowType == providers.FlowTypeAuthentication {
			p.handleNonProvisionableEntityInAuthentication(ctx, execResp)
			return false, nil
		}
		p.handleNonProvisionableEntityInRegistration(ctx, execResp,
			errForEntityCategory(ErrEntityAlreadyExistsInTargetOU, category))
		return false, nil
	}

	logger.Debug(ctx.Context, "Existing entity is in a different OU, proceeding with cross-OU provisioning",
		log.String("existingOUID", existingEntity.OUID),
		log.String("targetOUID", targetOUID))
	return true, nil
}

// resolveAmbiguousEntityForProvisioning is called when IdentifyEntity reports ambiguity and cross-OU
// provisioning is allowed. It searches for all matching entities and returns the ID of the one in
// the target OU, or nil if none exists there.
func (p *provisioningExecutor) resolveAmbiguousEntityForProvisioning(ctx *providers.NodeContext,
	category entitytype.TypeCategory, identifyingAttrs map[string]interface{}) (*string, error) {
	logger := p.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))

<<<<<<< HEAD
	// Deployment-wide like the existence lookup: the holders may all be outside a sign-in boundary.
	matches, searchErr := p.entityProvider.SearchEntities(security.WithRuntimeContext(context.Background()),
		identifyingAttrs)
=======
	matches, searchErr := p.entityProvider.SearchEntities(ctx.Context, identifyingAttrs)
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	if searchErr != nil {
		return nil, fmt.Errorf("failed to search for matching entities: code=%s, description=%s",
			searchErr.Code, searchErr.Description)
	}

	targetRef, err := p.getTargetEntityRef(ctx, category)
	if err != nil {
		return nil, err
	}
	targetOUID := targetRef.ouID
	for _, m := range matches {
		if m == nil || m.OUID == "" {
			return nil, fmt.Errorf("ambiguous entity search returned an entity with missing OUID")
		}
		if m.OUID == targetOUID {
			logger.Debug(ctx.Context, "Ambiguous entity has a match in the target OU",
				log.MaskedString(log.LoggerKeyEntityID, m.ID))
			return &m.ID, nil
		}
	}

	logger.Debug(ctx.Context, "Ambiguous entity has no match in target OU",
		log.Int("matchCount", len(matches)))
	return nil, nil
}

// HasRequiredInputs satisfies the executor interface, which carries no category. Execute resolves
// the category once and calls hasRequiredInputs with it directly.
func (p *provisioningExecutor) HasRequiredInputs(ctx *providers.NodeContext,
	execResp *providers.ExecutorResponse) bool {
	category, err := categoryFromContext(ctx)
	if err != nil {
		p.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID)).
			Warn(ctx.Context, "Failed to resolve the provisioning category", log.Any("error", err))
		execResp.Status = providers.ExecFailure
		return false
	}
	return p.hasRequiredInputs(ctx, category, execResp)
}

// hasRequiredInputs checks whether all schema-driven provisioning inputs are satisfied and appends
// any missing promptable schema attrs to the executor response. Node inputs influence requiredness
// and prompt metadata for schema attrs, but schema-absent node inputs are ignored.
//
// Missing inputs are ordered as: required non-credentials -> optional non-credentials ->
// required credentials -> optional credentials and then each group sorted by attribute name.
// Attrs with a display order in the schema lead, lowest first and by attribute name for the same order.
// maxPerPrompt caps the forwarded prompt batch after this list is built.
// includeOptional only affects optional non-credential attrs.
func (p *provisioningExecutor) hasRequiredInputs(ctx *providers.NodeContext,
	category entitytype.TypeCategory, execResp *providers.ExecutorResponse) bool {
	logger := p.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))
	logger.Debug(ctx.Context, "Checking inputs for the provisioning executor")

	if execResp.RuntimeData == nil {
		execResp.RuntimeData = make(map[string]string)
	}

	// Build a lookup map of node-defined inputs for the required/optional override rule:
	// node can upgrade optional → required, but cannot lower schema-required to optional.
	nodeInputMap := make(map[string]providers.Input, len(ctx.NodeInputs))
	for _, inp := range ctx.NodeInputs {
		nodeInputMap[inp.Identifier] = inp
	}

	// Fetch all schema attributes (credential and non-credential) in a single call.
	allSchemaAttrs, err := p.fetchSchemaAttributes(ctx, category, true, true)
	if err != nil {
		logger.Warn(ctx.Context, "Failed to fetch schema attributes for provisioning", log.Any("error", err))
		execResp.Status = providers.ExecFailure
		return false
	}
	// Collected in the same prompt as the schema attrs rather than a pass of their own.
	missing := missingNonSchemaAttributes(ctx, category)

	if len(allSchemaAttrs) > 0 {
		credRequiredMissing, credOptionalMissing, ncRequiredMissing, ncOptionalMissing :=
			p.buildMissingInputs(ctx, allSchemaAttrs, nodeInputMap)

		// Build the full schema missing list: required non-creds first, then optional non-creds,
		// followed by required creds, then optional creds.
		// Node-defined inputs not present in the schema are ignored — provisioning is schema-driven
		// and can only store attributes defined by the entity type.
		schemaMissing := make([]providers.Input, 0,
			len(ncRequiredMissing)+len(credRequiredMissing)+len(ncOptionalMissing)+len(credOptionalMissing))
		schemaMissing = append(schemaMissing, ncRequiredMissing...)
		schemaMissing = append(schemaMissing, ncOptionalMissing...)
		schemaMissing = append(schemaMissing, credRequiredMissing...)
		schemaMissing = append(schemaMissing, credOptionalMissing...)
		orderByDisplayOrder(schemaMissing, allSchemaAttrs)

		// Schema attrs lead: a record field is asked for last so the prompt reads schema first.
		missing = append(schemaMissing, missing...)
	}

	if len(missing) == 0 {
		return true
	}

	// Apply maxPerPrompt to the forwarded prompt batch.
	toForward := missing
	if maxInputs := p.getMaxDynamicInputs(ctx); maxInputs > 0 && len(toForward) > maxInputs {
		toForward = toForward[:maxInputs]
	}

	execResp.Inputs = missing
	if execResp.ForwardedData == nil {
		execResp.ForwardedData = make(map[string]interface{})
	}
	execResp.ForwardedData[common.ForwardedDataKeyInputs] = toForward
	logger.Debug(ctx.Context, "Provisioning inputs are missing, requesting via prompt",
		log.Int("missingCount", len(missing)))
	return false
}

// buildMissingInputs categorizes all schema attributes into four missing-input buckets in a single
// pass. attr.Credential drives the input type (password vs text) and optional-inclusion rules.
func (p *provisioningExecutor) buildMissingInputs(
	ctx *providers.NodeContext,
	schemaAttrs []entitytype.AttributeInfo,
	nodeInputMap map[string]providers.Input,
) (credRequired, credOptional, ncRequired, ncOptional []providers.Input) {
	promptOptional := p.isPromptOptionalAttributesEnabled(ctx)
	promptOptionalCredentials := p.isPromptOptionalCredentialsEnabled(ctx)
	presentedOptionalInputs := core.GetPresentedOptionalInputs(ctx.RuntimeData)
	extIdentity := core.GetExternalIdentity(ctx.RuntimeData)

	sortedAttrs := slices.Clone(schemaAttrs)
	slices.SortFunc(sortedAttrs, func(a, b entitytype.AttributeInfo) int {
		return strings.Compare(a.Attribute, b.Attribute)
	})

	for _, attr := range sortedAttrs {
		if p.isAttrSatisfied(ctx, extIdentity, attr) {
			continue
		}
		nodeInp, inNodeInputs := nodeInputMap[attr.Attribute]
		effectiveRequired := p.isEffectivelyRequired(attr, ctx.NodeInputs)
		// An optional attribute the entity type hides on create is asked for only when the node
		// declares it.
		if !effectiveRequired && attr.HiddenOnCreate && !inNodeInputs {
			continue
		}

		if attr.Credential {
			if !effectiveRequired && !promptOptionalCredentials && !inNodeInputs {
				continue
			}
			if !effectiveRequired && core.IsOptionalInputPrompted(presentedOptionalInputs, attr.Attribute) {
				continue
			}
			input := providers.Input{
				Identifier:  attr.Attribute,
				Type:        providers.InputTypePassword,
				Required:    effectiveRequired,
				DisplayName: attr.DisplayName,
			}
			if effectiveRequired {
				credRequired = append(credRequired, input)
			} else {
				credOptional = append(credOptional, input)
			}
		} else {
			if !attr.Required && !promptOptional && !inNodeInputs {
				continue
			}
			if !effectiveRequired && core.IsOptionalInputPrompted(presentedOptionalInputs, attr.Attribute) {
				continue
			}
			input := providers.Input{
				Identifier:  attr.Attribute,
				Type:        inputTypeForSchemaType(attr.Type),
				DisplayName: attr.DisplayName,
			}
			if inNodeInputs {
				input = nodeInp
				input.Identifier = attr.Attribute
				if input.Type == "" {
					input.Type = inputTypeForSchemaType(attr.Type)
				}
				if input.DisplayName == "" {
					input.DisplayName = attr.DisplayName
				}
			}
			// An attribute restricted to a fixed set is offered as a choice rather than as free
			// text. A prompt node declaring the field itself is enriched with these options by
			// identifier, so the permitted values need not be repeated in the flow. A field the
			// prompt does not declare is rendered from a generated component, and clients attach
			// the options to a select by matching the input's ref to the component id, so the ref
			// is set to the identifier.
			if len(attr.Enum) > 0 {
				input.Type = providers.InputTypeSelect
				input.Options = attr.Enum
				if input.Ref == "" {
					input.Ref = attr.Attribute
				}
			}
			input.Required = effectiveRequired
			if effectiveRequired {
				ncRequired = append(ncRequired, input)
			} else {
				ncOptional = append(ncOptional, input)
			}
		}
	}
	return credRequired, credOptional, ncRequired, ncOptional
}

// fetchSchemaAttributes retrieves schema attributes from the entity type service for the target
// entity type of the given category. allowCredential and allowNonCredential control which
// attribute classes are returned.
func (p *provisioningExecutor) fetchSchemaAttributes(
	ctx *providers.NodeContext, category entitytype.TypeCategory, allowCredential, allowNonCredential bool,
) ([]entitytype.AttributeInfo, error) {
	if p.entityTypeService == nil {
		return nil, nil
	}
	targetRef, err := p.getTargetEntityRef(ctx, category)
	if err != nil {
		return nil, err
	}
	entityType := targetRef.entityType
	if entityType == "" {
		return nil, fmt.Errorf("entity type not found")
	}
	attrs, svcErr := p.entityTypeService.GetAttributes(ctx.Context,
		category, entityType,
		entitytype.AttributeFilter{AllowCredential: allowCredential, AllowNonCredential: allowNonCredential})
	if svcErr != nil {
		return nil, fmt.Errorf("failed to fetch schema attributes for entity type %q: %s",
			entityType, svcErr.Error.DefaultValue)
	}
	return attrs, nil
}

// isPromptOptionalAttributesEnabled reads the includeOptional node property.
// Returns false when the property is absent, preserving the default behavior of prompting only required attributes.
func (p *provisioningExecutor) isPromptOptionalAttributesEnabled(ctx *providers.NodeContext) bool {
	if val, ok := ctx.NodeProperties[propertyKeyDynamicInputsIncludeOptional]; ok {
		if boolVal, ok := val.(bool); ok {
			return boolVal
		}
	}
	return false
}

// isPromptOptionalCredentialsEnabled reads the includeOptionalCredentials node property.
// Returns false when the property is absent. Only the required credentials are prompted by default.
func (p *provisioningExecutor) isPromptOptionalCredentialsEnabled(ctx *providers.NodeContext) bool {
	if val, ok := ctx.NodeProperties[propertyKeyDynamicInputsIncludeOptionalCredentials]; ok {
		if boolVal, ok := val.(bool); ok {
			return boolVal
		}
	}
	return false
}

// getMaxDynamicInputs reads the maxPerPrompt node property.
// Returns 0 when absent, meaning all missing inputs are prompted at once (current default behavior).
func (p *provisioningExecutor) getMaxDynamicInputs(ctx *providers.NodeContext) int {
	if val, ok := ctx.NodeProperties[propertyKeyMaxDynamicInputsPerPrompt]; ok {
		switch v := val.(type) {
		case int:
			return v
		case float64:
			return int(v)
		}
	}
	return 0
}

// isEffectivelyRequired reports whether attr must have a value: the entity type requires it, or a node
// input raises it to required. A node input cannot lower a required attribute to optional.
func (p *provisioningExecutor) isEffectivelyRequired(attr entitytype.AttributeInfo,
	nodeInputs []providers.Input) bool {
	return attr.Required || slices.ContainsFunc(nodeInputs, func(inp providers.Input) bool {
		return inp.Identifier == attr.Attribute && inp.Required
	})
}

// isAttrSatisfied returns true if the attribute has a non-empty usable value in the user inputs, the
// runtime data or, for a non-credential attribute, the external identity's claims. Credentials are
// never taken from claims, so a claim never stands in for one.
func (p *provisioningExecutor) isAttrSatisfied(ctx *providers.NodeContext, extIdentity *core.ExternalIdentity,
	attr entitytype.AttributeInfo) bool {
	if val, ok := ctx.ConsumeInput(attr.Attribute); ok && val != "" {
		return true
	}
	if val, ok := ctx.RuntimeData[attr.Attribute]; ok && val != "" {
		return true
	}
	if attr.Credential {
		return false
	}
	// External claims are only a fallback and must never take priority over runtime data. A claim
	// satisfies the attribute only when it converts to the attribute's type, as it's stored then.
	if extIdentity == nil {
		return false
	}
	value, ok := entitytypemodel.ConvertReceivedValue(extIdentity.Claims[attr.Attribute], attr.Type)
	return ok && value != nil
}

// getAttributesForProvisioning collects entity attributes from context in a single schema pass,
// returning identifying (non-credential) and credential attributes as separate maps.
// Schema is the whitelist for both maps.
// Values are resolved from non-empty UserInputs then non-empty RuntimeData, and a non-credential value
// then from the external identity's claims. Non-credential values are converted to the type declared by
// the schema attribute.
func (p *provisioningExecutor) getAttributesForProvisioning(
	ctx *providers.NodeContext, category entitytype.TypeCategory,
) (identifyingAttrs map[string]interface{}, credentialAttrs map[string]interface{}, err error) {
	schemaAttrs, fetchErr := p.fetchSchemaAttributes(ctx, category, true, true)
	if fetchErr != nil {
		return nil, nil, fetchErr
	}

	identifyingAttrs = make(map[string]interface{})
	credentialAttrs = make(map[string]interface{})

	if len(schemaAttrs) == 0 {
		return identifyingAttrs, credentialAttrs, nil
	}

	extIdentity := core.GetExternalIdentity(ctx.RuntimeData)
	for _, a := range schemaAttrs {
		if a.Credential {
			if value, exists := ctx.ConsumeInput(a.Attribute); exists && value != "" {
				credentialAttrs[a.Attribute] = value
			} else if runtimeValue, exists := ctx.RuntimeData[a.Attribute]; exists && runtimeValue != "" {
				credentialAttrs[a.Attribute] = runtimeValue
			}
		} else {
			// External claims are only a fallback and must never take priority over runtime data.
			if value, exists := ctx.ConsumeInput(a.Attribute); exists && value != "" {
				identifyingAttrs[a.Attribute] = convertToSchemaType(value, a.Type)
			} else if runtimeValue, exists := ctx.RuntimeData[a.Attribute]; exists && runtimeValue != "" {
				identifyingAttrs[a.Attribute] = convertToSchemaType(runtimeValue, a.Type)
			} else if extIdentity != nil && (extIdentity.AttributesSync != providers.SyncModeSessionOnly ||
				p.isEffectivelyRequired(a, ctx.NodeInputs)) {
				// A connection that keeps the attributes to the session stores only the required ones.
				value, ok := entitytypemodel.ConvertReceivedValue(extIdentity.Claims[a.Attribute], a.Type)
				if !ok {
					p.logger.Debug(ctx.Context, "Skipping a claim that doesn't match the attribute type",
						log.String("attribute", a.Attribute))
				} else if value != nil {
					identifyingAttrs[a.Attribute] = value
				}
			}
		}
	}

	if err := applyPinnedValue(ctx, schemaAttrs, identifyingAttrs); err != nil {
		return nil, nil, err
	}
	return identifyingAttrs, credentialAttrs, nil
}

// createUserInStore provisions a user through the user management provider. The organization unit
// and user type carried on the request are validated by the user service, which owns those rules.
func (p *provisioningExecutor) createUserInStore(nodeCtx *providers.NodeContext,
	userAttributes map[string]interface{}) (*providers.User, *tidcommon.ServiceError) {
	logger := p.logger.With(log.String(log.LoggerKeyExecutionID, nodeCtx.ExecutionID))
	logger.Debug(nodeCtx.Context, "Creating the user account")

	if p.userMgtProvider == nil {
		logger.Error(nodeCtx.Context, "User management provider is not configured")
		return nil, errForEntityCategory(ErrProvisioningFailed, entitytype.TypeCategoryUser)
	}

	targetRef, err := p.getTargetEntityRef(nodeCtx, entitytype.TypeCategoryUser)
	if err != nil {
		logger.Error(nodeCtx.Context, "Failed to resolve the provisioning target", log.Error(err))
		return nil, errForEntityCategory(ErrProvisioningFailed, entitytype.TypeCategoryUser)
	}

	attributesJSON, err := json.Marshal(userAttributes)
	if err != nil {
		logger.Error(nodeCtx.Context, "Failed to marshal user attributes", log.Error(err))
		return nil, errForEntityCategory(ErrProvisioningFailed, entitytype.TypeCategoryUser)
	}

<<<<<<< HEAD
	user := &providers.User{
		OUID:       targetRef.ouID,
		ProjectID:  nodeCtx.RuntimeData[common.RuntimeKeyProjectID],
		Type:       targetRef.entityType,
		Attributes: attributesJSON,
	}
	// The user service records a federated sign-in's link in the same write that creates the user.
	if federated := federatedIdentityFrom(nodeCtx); federated != nil {
		user.LinkedAccount = &providers.LinkedAccount{IdpID: federated.IdpID, Sub: federated.Sub}
	}
	createdUser, svcErr := p.userMgtProvider.CreateUser(nodeCtx.Context, user)
=======
	retEntity, svcErr := p.entityProvider.CreateEntity(nodeCtx.Context, &newEntity, nil)
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	if svcErr != nil {
		return nil, svcErr
	}
	if createdUser != nil && createdUser.ID != "" {
		logger.Debug(nodeCtx.Context, "User account created successfully",
			log.MaskedString(log.LoggerKeyUserID, createdUser.ID))
	}

	return createdUser, nil
}

// createAgentInStore provisions an agent through the agent management provider. Description, logo
// and owner are carried on the agent record rather than as schema attributes, and are forwarded as
// collected: the agent service owns their validation. The name is a schema attribute and travels
// with the other attributes.
func (p *provisioningExecutor) createAgentInStore(nodeCtx *providers.NodeContext,
	agentAttributes map[string]interface{}) (*providers.Agent, *tidcommon.ServiceError) {
	logger := p.logger.With(log.String(log.LoggerKeyExecutionID, nodeCtx.ExecutionID))
	logger.Debug(nodeCtx.Context, "Creating the agent")

	if p.agentMgtProvider == nil {
		logger.Error(nodeCtx.Context, "Agent management provider is not configured")
		return nil, errForEntityCategory(ErrProvisioningFailed, entitytype.TypeCategoryAgent)
	}

	targetRef, err := p.getTargetEntityRef(nodeCtx, entitytype.TypeCategoryAgent)
	if err != nil {
		logger.Error(nodeCtx.Context, "Failed to resolve the provisioning target", log.Error(err))
		return nil, errForEntityCategory(ErrProvisioningFailed, entitytype.TypeCategoryAgent)
	}

	attributesJSON, err := json.Marshal(agentAttributes)
	if err != nil {
		logger.Error(nodeCtx.Context, "Failed to marshal agent attributes", log.Error(err))
		return nil, errForEntityCategory(ErrProvisioningFailed, entitytype.TypeCategoryAgent)
	}

	delegated, flagErr := agentDelegation(nodeCtx)
	if flagErr != nil {
		logger.Debug(nodeCtx.Context, "Delegation could not be read", log.String("key", delegatedKey))
		return nil, flagErr
	}

	// The flow shows the agent's client credentials, so an OAuth client is always requested. The
	// agent service fills in its grant types from Delegated and Kind. A key lets any agent authenticate
	// with private_key_jwt; the agent service checks the key.
	oauthConfig := &providers.OAuthConfigWithSecret{Certificate: collectedCertificate(nodeCtx)}
	if oauthConfig.Certificate != nil {
		oauthConfig.TokenEndpointAuthMethod = providers.TokenEndpointAuthMethodPrivateKeyJWT
	}
	agent := &providers.Agent{
		OUID:        targetRef.ouID,
		ProjectID:   nodeCtx.RuntimeData[common.RuntimeKeyProjectID],
		Type:        targetRef.entityType,
		Description: collectedValue(nodeCtx, descriptionKey),
		LogoURL:     collectedValue(nodeCtx, logoURLKey),
		Delegated:   delegated,
		Attributes:  attributesJSON,
		Kind:        providers.AgentKind(collectedValue(nodeCtx, kindKey)),
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{Type: providers.OAuthInboundAuthType, OAuthConfig: oauthConfig},
		},
	}
	if validUntil := collectedValue(nodeCtx, validUntilKey); validUntil != "" {
		agent.ValidUntil = &validUntil
	}
	// The callback URIs and login flow belong to an agent that acts for a signed-in user, so leftovers
	// from an earlier choice are not applied to one that acts on its own behalf. A delegated agent
	// requires them and its user type; a personal agent always acts for its owner. The service
	// validates them.
	if delegated || agent.Kind == providers.AgentKindPersonalAssistant {
		oauthConfig.RedirectURIs = splitTrimmed(collectedValue(nodeCtx, redirectURIsKey))
		agent.AuthFlowID = collectedValue(nodeCtx, authFlowIDKey)
		agent.AuthFlowHandle = collectedValue(nodeCtx, authFlowHandleKey)
	}
	if delegated {
		if handle := collectedValue(nodeCtx, allowedUserTypesKey); handle != "" {
			agent.AllowedUserTypes = []string{handle}
		}
	}
	// Whether consent is asked on every authorization is the caller's to choose; unset leaves the agent
	// service's default.
	if raw := collectedValue(nodeCtx, alwaysPromptConsentKey); raw != "" {
		alwaysPrompt, err := strconv.ParseBool(raw)
		if err != nil {
			return nil, errForAttribute(ErrInvalidFlagValue, alwaysPromptConsentKey)
		}
		agent.LoginConsent = &providers.LoginConsentConfig{AlwaysPrompt: &alwaysPrompt}
	}

	owner, svcErr := p.resolveAgentOwner(nodeCtx)
	if svcErr != nil {
		return nil, svcErr
	}
	agent.Owner = owner

	createdAgent, svcErr := p.agentMgtProvider.CreateAgent(nodeCtx.Context, agent)
	if svcErr != nil {
		return nil, svcErr
	}
	if createdAgent != nil && createdAgent.ID != "" {
		logger.Debug(nodeCtx.Context, "Agent created successfully",
			log.MaskedString(log.LoggerKeyEntityID, createdAgent.ID))
	}

	return createdAgent, nil
}

// agentDelegation resolves whether the agent acts on behalf of a signed-in user. The first value
// that is not empty wins: what an executor resolved, what the caller submitted, the node's
// delegated property, then false. Collected values arrive as strings and are parsed the way a
// boolean schema attribute is, accepting the casings and 1/0 forms a hand-authored flow may carry.
// A value that cannot be read is an error rather than a silent false, which would provision the
// agent in the shape the caller did not ask for.
func agentDelegation(ctx *providers.NodeContext) (bool, *tidcommon.ServiceError) {
	if raw := collectedValue(ctx, delegatedKey); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			return false, errForAttribute(ErrInvalidFlagValue, delegatedKey)
		}

		return parsed, nil
	}

	if property, ok := ctx.NodeProperties[propertyKeyDelegated]; ok && property != nil {
		fallback, isBool := property.(bool)
		if !isBool {
			return false, errForAttribute(ErrInvalidFlagValue, propertyKeyDelegated)
		}

		return fallback, nil
	}

	return false, nil
}

// collectedCertificate reads the key a caller supplied, as a JWKS URI or as a public key (a JWKS document),
// or nil. An agent holds one certificate, so a JWKS URI wins over a public key: the keys behind it can be
// rotated without updating the agent. The agent service checks the key.
func collectedCertificate(nodeCtx *providers.NodeContext) *providers.Certificate {
	if jwksURI := collectedValue(nodeCtx, jwksURIKey); jwksURI != "" {
		return &providers.Certificate{Type: providers.CertificateTypeJWKSURI, Value: jwksURI}
	}
	if publicKey := collectedValue(nodeCtx, publicKeyKey); publicKey != "" {
		return &providers.Certificate{Type: providers.CertificateTypeJWKS, Value: publicKey}
	}
	return nil
}

// resolveAgentOwner returns the local owner of an agent being created.
func (p *provisioningExecutor) resolveAgentOwner(nodeCtx *providers.NodeContext) (
	*providers.AgentOwner, *tidcommon.ServiceError) {
	var ownerID string
	if nodeCtx.FlowType == providers.FlowTypeAdministration {
		ownerID = nodeCtx.RuntimeData[ownerIDKey]
		if ownerID == "" {
			return nil, nil
		}
	} else {
		userID, svcErr := p.resolveRegisteringUserID(nodeCtx)
		if svcErr != nil {
			return nil, svcErr
		}
		ownerID = userID
	}

	return &providers.AgentOwner{ID: ownerID, IDType: providers.AgentOwnerIDTypeUUID,
		IsLocal: providers.AgentOwnerLocal}, nil
}

// resolveRegisteringUserID resolves the registering user. A user the flow signed in takes precedence;
// otherwise it is the subject of the request's token, so a caller with a signed-in user need not sign
// them in again. A delegated token is refused.
func (p *provisioningExecutor) resolveRegisteringUserID(nodeCtx *providers.NodeContext) (
	string, *tidcommon.ServiceError) {
	if nodeCtx.AuthUser.IsAuthenticated() {
		_, entityRef, svcErr := p.authnProvider.GetEntityReference(nodeCtx.Context, nodeCtx.AuthUser)
		if svcErr != nil || entityRef == nil || entityRef.EntityID == "" {
			return "", &ErrUserNotAuthenticated
		}
		return entityRef.EntityID, nil
	}
	if subject := security.GetSubject(nodeCtx.Context); subject != "" && !security.IsDelegated(nodeCtx.Context) &&
		tokenIssuedToApplication(nodeCtx) {
		return subject, nil
	}
	return "", &ErrUserNotAuthenticated
}

// tokenIssuedToApplication reports whether the request's token was issued to the OAuth client of the
// application running the flow. A token that names no client does not qualify.
func tokenIssuedToApplication(nodeCtx *providers.NodeContext) bool {
	clientID := security.GetClientID(nodeCtx.Context)
	if clientID == "" {
		return false
	}
	return slices.ContainsFunc(nodeCtx.Application.InboundAuthConfig,
		func(inbound providers.InboundAuthConfigWithSecret) bool {
			return inbound.OAuthConfig != nil && inbound.OAuthConfig.ClientID == clientID
		})
}

// collectedValue reads a value the flow collected for key, preferring what an executor resolved
// over what the caller submitted. Submitted values are unfiltered, so a resolved one wins. A constant
// input of the node is read first.
func collectedValue(ctx *providers.NodeContext, key string) string {
	if isConstantNodeInput(ctx, key) {
		if val, _ := ctx.ConsumeInput(key); val != "" {
			return val
		}
	}
	if val, ok := ctx.RuntimeData[key]; ok && val != "" {
		return val
	}
	if val, ok := ctx.ConsumeInput(key); ok && val != "" {
		return val
	}
	return ""
}

// addAgentDataToResponse publishes the provisioned agent's identifier and the client credentials the
// agent service generated. The secret is returned only on create, so the flow response is the one
// chance the caller has to read it.
func addAgentDataToResponse(execResp *providers.ExecutorResponse, agent *providers.Agent) {
	if execResp.AdditionalData == nil {
		execResp.AdditionalData = make(map[string]string)
	}
	execResp.AdditionalData[common.DataAgentID] = agent.ID
	for _, inboundAuth := range agent.InboundAuthConfig {
		if inboundAuth.OAuthConfig == nil {
			continue
		}
		if inboundAuth.OAuthConfig.ClientID != "" {
			execResp.AdditionalData[common.DataAgentClientID] = inboundAuth.OAuthConfig.ClientID
		}
		if inboundAuth.OAuthConfig.ClientSecret != "" {
			execResp.AdditionalData[common.DataAgentClientSecret] = inboundAuth.OAuthConfig.ClientSecret
		}
	}
}

// handleCreateEntityError surfaces a create failure to the flow. Errors raised by the management
// service are returned unchanged so the caller can tell an attribute clash it can retry from a
// configuration problem it cannot. Only the attribute conflict is rewritten, to keep the
// flow-facing wording it already had.
func (p *provisioningExecutor) handleCreateEntityError(
	ctx *providers.NodeContext,
	category entitytype.TypeCategory,
	svcErr *tidcommon.ServiceError,
	logger *log.Logger,
) *tidcommon.ServiceError {
	if svcErr == nil {
		return errForEntityCategory(ErrProvisioningFailed, category)
	}
	if svcErr.Code == traitsFor(category).attributeConflictCode {
		return errForEntityCategory(ErrProvisioningAttributeConflict, category)
	}
	logger.Error(ctx.Context, "Failed to create the entity in the store",
		log.String("errorCode", svcErr.Code), log.String("message", svcErr.Error.DefaultValue))
	return svcErr
}

// getTargetEntityRef retrieves the target entity reference (entity type and OU ID) for provisioning.
func (p *provisioningExecutor) getTargetEntityRef(ctx *providers.NodeContext,
	category entitytype.TypeCategory) (*entityRef, error) {
	ouID, err := p.getOUID(ctx)
	if err != nil {
		return nil, err
	}
	entityType := p.getEntityType(ctx)
	placement, _ := ctx.NodeProperties[propertyKeyProvisioningOU].(string)
	inUserTypeOU := provisioningOU(placement) == provisioningOUUserType
	// Without a type resolver's record, as in a sign-in flow, the user type's unit is the named type's own.
	if inUserTypeOU && ouID == "" && entityType != "" {
		if ouID, err = p.entityTypeOUID(ctx, category, entityType); err != nil {
			return nil, err
		}
	}

	if ouID == "" || entityType == "" {
		defaultEntityRef, err := p.getDefaultEntityRef(ctx, category)
		if err != nil {
			return nil, err
		}
		if defaultEntityRef != nil {
			if ouID == "" {
				ouID = defaultEntityRef.ouID
			}
			if entityType == "" {
				entityType = defaultEntityRef.entityType
			}
		}
	}

	if inUserTypeOU && ouID == "" {
		return nil, errors.New("the user type's organization unit is not resolved")
	}

	return &entityRef{
		entityType: entityType,
		ouID:       ouID,
	}, nil
}

// entityTypeOUID returns the organization unit that owns the named entity type.
func (p *provisioningExecutor) entityTypeOUID(ctx *providers.NodeContext, category entitytype.TypeCategory,
	handle string) (string, error) {
	if p.entityTypeService == nil {
		return "", errors.New("entity type service is not configured")
	}
	// Reading the type grants nothing; the entity provisioned into its unit is authorized on its own.
	entityType, svcErr := p.entityTypeService.GetEntityTypeByHandle(
		security.WithRuntimeContext(ctx.Context), category, handle)
	if svcErr != nil {
		return "", fmt.Errorf("failed to retrieve entity type %q in category %q: %s",
			handle, category, svcErr.Error.DefaultValue)
	}
	return entityType.OUID, nil
}

// getOUID retrieves the organization unit ID from runtime data.
// Priority: RuntimeData["ouId"] (set by OUResolverExecutor) > RuntimeData["defaultOUID"] (set by UserTypeResolver).
// With the provisioningOU property set to userType, only RuntimeData["defaultOUID"] is used; getTargetEntityRef
// falls back to the provisioned type's own unit when it is not set.
func (p *provisioningExecutor) getOUID(ctx *providers.NodeContext) (string, error) {
	placement, _ := ctx.NodeProperties[propertyKeyProvisioningOU].(string)
	switch provisioningOU(placement) {
	case "", provisioningOUResolved:
	case provisioningOUUserType:
		return ctx.RuntimeData[defaultOUIDKey], nil
	default:
		return "", fmt.Errorf("unsupported %s value %q", propertyKeyProvisioningOU, placement)
	}
	// Check for ouId in runtime data (e.g. from OUResolverExecutor).
	if val, ok := ctx.RuntimeData[ouIDKey]; ok && val != "" {
		return val, nil
	}
	// Fallback: check for defaultOUID in runtime data (set by UserTypeResolver).
	if val, ok := ctx.RuntimeData[defaultOUIDKey]; ok && val != "" {
		return val, nil
	}

	return "", nil
}

// getEntityType retrieves the entity type to provision into from runtime data, which a type
// resolver populates. An empty result leaves the target to be resolved from the application's
// configuration.
func (p *provisioningExecutor) getEntityType(ctx *providers.NodeContext) string {
	if val, ok := ctx.RuntimeData[categoryTypeKey]; ok && val != "" {
		return val
	}

	return ""
}

// assignGroupsAndRoles assigns the newly created entity to configured groups and roles.
// If no group or role is configured, the assignments are skipped.
func (p *provisioningExecutor) assignGroupsAndRoles(
	ctx *providers.NodeContext,
	category entitytype.TypeCategory,
	entityID string,
) error {
	logger := p.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))

	groupIDs := p.getGroupsToAssign(ctx)
	roleIDs := p.getRolesToAssign(ctx)

	if len(groupIDs) == 0 && len(roleIDs) == 0 {
		logger.Debug(ctx.Context, "No group or role configured for assignment, skipping")
		return nil
	}

	logger.Debug(ctx.Context, "Assigning groups and roles to the provisioned entity",
		log.MaskedString(log.LoggerKeyEntityID, entityID),
		log.String("groupIDs", strings.Join(groupIDs, ",")),
		log.String("roleIDs", strings.Join(roleIDs, ",")))

	if len(groupIDs) > 0 {
		if svcErr := p.groupService.AddMembersToGroups(ctx.Context,
			[]group.Member{{ID: entityID, Type: traitsFor(category).groupMemberType}}, groupIDs); svcErr != nil {
			return fmt.Errorf("group assignment failed: %s", svcErr.Error.DefaultValue)
		}
	}

	if len(roleIDs) > 0 {
		if svcErr := p.roleAssignmentService.AddAssigneesToRoles(ctx.Context,
			[]role.RoleAssignment{{ID: entityID, Type: traitsFor(category).roleAssigneeType}}, roleIDs); svcErr != nil {
			return fmt.Errorf("role assignment failed: %s", svcErr.Error.DefaultValue)
		}
	}

	logger.Debug(ctx.Context, "Successfully assigned groups and roles",
		log.MaskedString(log.LoggerKeyEntityID, entityID))
	return nil
}

// getGroupsToAssign parses the assignGroup node property into a slice of group IDs.
// The property value is a comma-separated string; a single ID produces a one-element slice.
func (p *provisioningExecutor) getGroupsToAssign(ctx *providers.NodeContext) []string {
	if len(ctx.NodeProperties) == 0 {
		return nil
	}
	val, ok := ctx.NodeProperties[common.NodePropertyAssignGroup]
	if !ok {
		return nil
	}
	strVal, ok := val.(string)
	if !ok {
		return nil
	}
	return splitTrimmed(strVal)
}

// getRolesToAssign parses the assignRole node property into a slice of role IDs.
// The property value is a comma-separated string; a single ID produces a one-element slice.
func (p *provisioningExecutor) getRolesToAssign(ctx *providers.NodeContext) []string {
	if len(ctx.NodeProperties) == 0 {
		return nil
	}
	val, ok := ctx.NodeProperties[common.NodePropertyAssignRole]
	if !ok {
		return nil
	}
	strVal, ok := val.(string)
	if !ok {
		return nil
	}
	return splitTrimmed(strVal)
}

// splitTrimmed splits s by commas and trims whitespace from each element, discarding empty entries.
func splitTrimmed(s string) []string {
	parts := strings.Split(s, ",")
	result := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			result = append(result, t)
		}
	}
	return result
}

// getDefaultEntityRef resolves the provisioning target when the flow put none in runtime data.
// A nil ref means the target could not be resolved automatically, which is not an error.
func (p *provisioningExecutor) getDefaultEntityRef(ctx *providers.NodeContext,
	category entitytype.TypeCategory) (*entityRef, error) {
	logger := p.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))
	logger.Debug(ctx.Context, "Resolving the entity type for automatic provisioning")

	candidates, err := p.selfRegistrableEntityTypes(ctx, category)
	if err != nil {
		return nil, err
	}

	if len(candidates) == 0 {
		logger.Debug(ctx.Context,
			"No entity type with self-registration enabled, cannot provision automatically")
		return nil, nil
	}

	if len(candidates) > 1 {
		logger.Debug(ctx.Context,
			"Multiple entity types with self-registration enabled, cannot resolve the target automatically")
		return nil, nil
	}

	return &entityRef{
		entityType: candidates[0].Handle,
		ouID:       candidates[0].OUID,
	}, nil
}

// selfRegistrableEntityTypes returns the types the node may provision into when none was named in
// runtime data: those the application admits for the category that also permit self-registration.
// An application admitting none provisions nothing, whichever category it is.
func (p *provisioningExecutor) selfRegistrableEntityTypes(ctx *providers.NodeContext,
	category entitytype.TypeCategory) ([]entitytype.EntityType, error) {
	logger := p.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))

	if p.entityTypeService == nil {
		return nil, nil
	}

	allowed := traitsFor(category).applicationAllowedTypes(ctx)
	if len(allowed) == 0 {
		logger.Debug(ctx.Context, "No allowed entity types configured for the application",
			log.String("category", string(category)))
		return nil, nil
	}

	types := make([]entitytype.EntityType, 0, len(allowed))
	for _, handle := range allowed {
		entityType, svcErr := p.entityTypeService.GetEntityTypeByHandle(ctx.Context, category, handle)
		if svcErr != nil {
			return nil, fmt.Errorf("failed to retrieve entity type %q in category %q: %s",
				handle, category, svcErr.Error.DefaultValue)
		}
		if entityType.AllowSelfRegistration {
			types = append(types, *entityType)
		}
	}
	return types, nil
}

// applyPinnedValue sets the value a verification pin made before the user existed holds. The flow proved that
// value, so a different one it collected since does not replace it.
func applyPinnedValue(ctx *providers.NodeContext, schemaAttrs []entitytype.AttributeInfo,
	identifyingAttrs map[string]interface{}) error {
	proof, err := pinnedVerificationEvidence(ctx)
	if err != nil || proof == nil || proof.Pin.Subject != "" {
		return err
	}

	pin := proof.Pin
	contactType := entitytypemodel.ContactTypeForChannel(pin.Channel)
	for _, a := range schemaAttrs {
		if a.Credential || a.Attribute != pin.Attribute {
			continue
		}
		collected := systemutils.ConvertInterfaceValueToString(identifyingAttrs[a.Attribute])
		if entitytypemodel.CanonicalContactValue(contactType, collected) != pin.Value {
			identifyingAttrs[a.Attribute] = convertToSchemaType(pin.Value, a.Type)
		}
	}
	return nil
}
