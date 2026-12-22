// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package idp provides the implementation for identity provider management operations.
package idp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	"github.com/thunder-id/thunderid/internal/entitytype"
	"github.com/thunder-id/thunderid/internal/group"
	"github.com/thunder-id/thunderid/internal/ou"
	"github.com/thunder-id/thunderid/internal/resource"
	"github.com/thunder-id/thunderid/internal/role"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/resourcedependency"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/system/utils"
	"github.com/thunder-id/thunderid/internal/system/valuecompare"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// IDPServiceInterface defines the interface for the IdP service.
type IDPServiceInterface interface {
	CreateIdentityProvider(ctx context.Context, idp *providers.IDPDTO) (*providers.IDPDTO, *tidcommon.ServiceError)
	GetIdentityProviderList(ctx context.Context) ([]BasicIDPDTO, *tidcommon.ServiceError)
	GetIdentityProvider(ctx context.Context, idpID string) (*providers.IDPDTO, *tidcommon.ServiceError)
	GetIdentityProviderByName(ctx context.Context, idpName string) (*providers.IDPDTO, *tidcommon.ServiceError)
	GetIdentityProvidersByProperty(ctx context.Context, propertyKey,
		propertyValue string) ([]providers.IDPDTO, *tidcommon.ServiceError)
	UpdateIdentityProvider(
		ctx context.Context,
		idpID string,
		idp *providers.IDPDTO,
	) (*providers.IDPDTO, *tidcommon.ServiceError)
	DeleteIdentityProvider(ctx context.Context, idpID string) *tidcommon.ServiceError
	GetIDPUsages(ctx context.Context, idpID string) (*resourcedependency.DependenciesResponse, *tidcommon.ServiceError)
	SetDependencyRegistry(r resourcedependency.Registry)
	ApplySchemaAwareDefaults(ctx context.Context, idp *providers.IDPDTO)
	ResolveIdentityProviderOU(ctx context.Context, idp *providers.IDPDTO) *tidcommon.ServiceError
	ValidateAuthorizationRuleMappingTargets(ctx context.Context, idp *providers.IDPDTO) *tidcommon.ServiceError
	ResolveDirectAuthorizationTargets(
		ctx context.Context, idp *providers.IDPDTO, claims map[string]interface{},
	) ([]providers.AuthorizationTarget, []providers.AuthorizationTarget, *tidcommon.ServiceError)
}

// ownerErrors are the errors given when the organization unit of an identity provider is refused.
var ownerErrors = ou.OwnerErrors{
	Required: ErrorIDPOURequired,
	NotFound: ErrorInvalidIDPOU,
	Changed:  ErrorIDPOUUpdateNotAllowed,
}

// idpService is the default implementation of the IdPServiceInterface.
type idpService struct {
	idpStore           idpStoreInterface
	entityTypeService  entitytype.EntityTypeServiceInterface
	roleService        role.RoleServiceInterface
	groupService       group.GroupServiceInterface
	resourceService    providers.ResourceServerProvider
	transactioner      providers.Transactioner
	ouService          ou.OrganizationUnitServiceInterface
	dependencyRegistry resourcedependency.Registry
	logger             *log.Logger
	uuidGenerator      func() (string, error)
	bus                eventbus.EventBusInterface
}

// userTypeAttributes holds a user type's non-credential schema attributes.
type userTypeAttributes struct {
	handle     string
	attributes []entitytype.AttributeInfo
}

// isUnique reports whether the user type declares attr as unique.
func (u userTypeAttributes) isUnique(attr string) bool {
	return slices.ContainsFunc(u.attributes, func(a entitytype.AttributeInfo) bool {
		return a.Attribute == attr && a.Unique
	})
}

// isRequired reports whether the user type declares attr as required.
func (u userTypeAttributes) isRequired(attr string) bool {
	return slices.ContainsFunc(u.attributes, func(a entitytype.AttributeInfo) bool {
		return a.Attribute == attr && a.Required
	})
}

// newIDPService creates a new instance of IdPService.
func newIDPService(idpStore idpStoreInterface, entityTypeService entitytype.EntityTypeServiceInterface,
	roleService role.RoleServiceInterface, groupService group.GroupServiceInterface,
	resourceService providers.ResourceServerProvider, transactioner providers.Transactioner,
	ouService ou.OrganizationUnitServiceInterface, bus eventbus.EventBusInterface) IDPServiceInterface {
	return &idpService{
		idpStore:          idpStore,
		entityTypeService: entityTypeService,
		roleService:       roleService,
		groupService:      groupService,
		resourceService:   resourceService,
		transactioner:     transactioner,
		ouService:         ouService,
		logger:            log.GetLogger().With(log.String(log.LoggerKeyComponentName, "IdPService")),
		uuidGenerator:     utils.GenerateUUIDv7,
		bus:               bus,
	}
}

// CreateIdentityProvider creates a new Identity Provider.
func (is *idpService) CreateIdentityProvider(
	ctx context.Context, idp *providers.IDPDTO) (*providers.IDPDTO, *tidcommon.ServiceError) {
	created, svcErr := is.createIdentityProvider(ctx, idp)
	var idpID string
	if svcErr == nil {
		idpID = created.ID
	}
	is.publishConnectionEvent(ctx, audit.EventConnectionCreate, audit.ActionCreate, idpID, svcErr)
	return created, svcErr
}

// createIdentityProvider creates a new Identity Provider without publishing its audit event.
func (is *idpService) createIdentityProvider(
	ctx context.Context, idp *providers.IDPDTO) (*providers.IDPDTO, *tidcommon.ServiceError) {
	logger := is.logger
	if isDeclarativeModeEnabled() {
		return nil, &declarativeresource.ErrorDeclarativeResourceCreateOperation
	}

	if svcErr := validateIDP(ctx, idp, logger); svcErr != nil {
		return nil, svcErr
	}
	// Seeded on create only: an update replaces the whole connection, so re-seeding there would
	// silently restore a section the administrator removed.
	is.ApplySchemaAwareDefaults(ctx, idp)
	if svcErr := is.validateAttributeConfiguration(ctx, idp); svcErr != nil {
		return nil, svcErr
	}
	if svcErr := is.ResolveIdentityProviderOU(ctx, idp); svcErr != nil {
		return nil, svcErr
	}
	if svcErr := is.ValidateAuthorizationRuleMappingTargets(ctx, idp); svcErr != nil {
		return nil, svcErr
	}

	if idp.ID == "" {
		id, genErr := is.uuidGenerator()
		if genErr != nil {
			logger.Error(ctx, "failed to generate ID for identity provider", log.Error(genErr))
			return nil, &tidcommon.InternalServerError
		}
		idp.ID = id
	}

	var (
		err    error
		svcErr *tidcommon.ServiceError
	)
	err = is.transactioner.Transact(ctx, func(txCtx context.Context) error {
		// Check if an identity provider with the same name already exists
		existingIDP, err := is.idpStore.GetIdentityProviderByName(txCtx, idp.Name)
		if err != nil && !errors.Is(err, ErrIDPNotFound) {
			return err
		}
		if existingIDP != nil {
			svcErr = &ErrorIDPAlreadyExists
			return errors.New("identity provider already exists")
		}

		// Create the IdP in the database.
		err = is.idpStore.CreateIdentityProvider(txCtx, *idp)
		if err != nil {
			return err
		}
		return nil
	})

	if svcErr != nil {
		return nil, svcErr
	}
	if err != nil {
		logger.Error(ctx, "Failed to create identity provider",
			log.Error(err), log.String("idpName", idp.Name))
		return nil, &tidcommon.InternalServerError
	}

	return idp, nil
}

// ResolveIdentityProviderOU sets the organization unit an identity provider is owned by. The owner is named by id or by
// handle, and a handle is resolved to the id of the unit it names; when both are given the id wins. An identity
// provider has to name an organization unit, and it has to exist. The owner is only recorded: nothing restricts what an
// organization unit can do with an identity provider it does not own.
func (is *idpService) ResolveIdentityProviderOU(
	ctx context.Context, idp *providers.IDPDTO,
) *tidcommon.ServiceError {
	ouID, svcErr := is.ouService.ResolveOwner(ctx, idp.OUID, idp.OUHandle, ownerErrors)
	if svcErr != nil {
		return svcErr
	}
	idp.OUID = ouID
	return nil
}

// GetIdentityProviderList retrieves the list of all Identity Providers.
func (is *idpService) GetIdentityProviderList(ctx context.Context) ([]BasicIDPDTO, *tidcommon.ServiceError) {
	logger := is.logger
	idps, err := is.idpStore.GetIdentityProviderList(ctx)
	if err != nil {
		if errors.Is(err, ErrResultLimitExceededInCompositeMode) {
			return nil, &ErrorResultLimitExceededInCompositeMode
		}
		logger.Error(ctx, "Failed to get identity provider list", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	return idps, nil
}

// GetIdentityProvider retrieves an identity provider by its ID.
func (is *idpService) GetIdentityProvider(
	ctx context.Context,
	idpID string,
) (*providers.IDPDTO, *tidcommon.ServiceError) {
	logger := is.logger
	if strings.TrimSpace(idpID) == "" {
		return nil, &ErrorInvalidIDPID
	}

	idp, err := is.idpStore.GetIdentityProvider(ctx, idpID)
	if err != nil {
		if errors.Is(err, ErrIDPNotFound) {
			return nil, &ErrorIDPNotFound
		}
		logger.Error(ctx, "Failed to get identity provider", log.String(log.LoggerKeyIDPID, idpID), log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	return idp, nil
}

// GetIdentityProviderByName retrieves an identity provider by its name.
func (is *idpService) GetIdentityProviderByName(ctx context.Context,
	idpName string) (*providers.IDPDTO, *tidcommon.ServiceError) {
	logger := is.logger
	if strings.TrimSpace(idpName) == "" {
		return nil, &ErrorInvalidIDPName
	}

	idp, err := is.idpStore.GetIdentityProviderByName(ctx, idpName)
	if err != nil {
		if errors.Is(err, ErrIDPNotFound) {
			return nil, &ErrorIDPNotFound
		}
		logger.Error(ctx, "Failed to get identity provider by name",
			log.String("idpName", idpName), log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	return idp, nil
}

// GetIdentityProvidersByProperty retrieves identity providers matching a given property key and value.
func (is *idpService) GetIdentityProvidersByProperty(ctx context.Context,
	propertyKey, propertyValue string) ([]providers.IDPDTO, *tidcommon.ServiceError) {
	logger := is.logger
	if strings.TrimSpace(propertyKey) == "" || strings.TrimSpace(propertyValue) == "" {
		return nil, &ErrorInvalidIDPID
	}

	idps, err := is.idpStore.GetIdentityProvidersByProperty(ctx, propertyKey, propertyValue)
	if err != nil {
		if errors.Is(err, ErrIDPNotFound) {
			return nil, &ErrorIDPNotFound
		}
		logger.Error(ctx, "Failed to get identity providers by property",
			log.String("propertyKey", propertyKey),
			log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	return idps, nil
}

// UpdateIdentityProvider updates an existing Identity Provider.
func (is *idpService) UpdateIdentityProvider(
	ctx context.Context,
	idpID string,
	idp *providers.IDPDTO,
) (*providers.IDPDTO,
	*tidcommon.ServiceError) {
	updated, svcErr := is.updateIdentityProvider(ctx, idpID, idp)
	is.publishConnectionEvent(ctx, audit.EventConnectionUpdate, audit.ActionUpdate, idpID, svcErr)
	return updated, svcErr
}

// updateIdentityProvider updates an existing Identity Provider without publishing its audit event.
func (is *idpService) updateIdentityProvider(
	ctx context.Context,
	idpID string,
	idp *providers.IDPDTO,
) (*providers.IDPDTO,
	*tidcommon.ServiceError) {
	logger := is.logger
	// Block updates only in declarative-only mode; allow in composite and mutable modes
	// In composite mode, the store will check if the resource is immutable and return appropriate error
	if isDeclarativeModeEnabled() {
		return nil, &declarativeresource.ErrorDeclarativeResourceUpdateOperation
	}

	if strings.TrimSpace(idpID) == "" {
		return nil, &ErrorInvalidIDPID
	}
	if svcErr := validateIDPDetails(ctx, idp, logger); svcErr != nil {
		return nil, svcErr
	}
	// Defaults are seeded on create only. An update replaces the whole connection, so an omitted
	// account-linking or mapping section is indistinguishable from one the administrator deliberately
	// removed; re-seeding here would silently undo that removal.
	if svcErr := is.validateAttributeConfiguration(ctx, idp); svcErr != nil {
		return nil, svcErr
	}

	idp.ID = idpID
	var svcErr *tidcommon.ServiceError
	err := is.transactioner.Transact(ctx, func(txCtx context.Context) error {
		// Check if the identity provider exists
		existingIDP, err := is.idpStore.GetIdentityProvider(txCtx, idpID)
		if err != nil {
			if errors.Is(err, ErrIDPNotFound) {
				svcErr = &ErrorIDPNotFound
				return err
			}
			return err
		}

		// Prevent changing the organization unit. Leaving it out keeps the one the identity provider has.
		ouID, ouErr := is.ouService.ResolveOwnerForUpdate(
			txCtx, idp.OUID, idp.OUHandle, existingIDP.OUID, ownerErrors)
		if ouErr != nil {
			svcErr = ouErr
			return errors.New("organization unit of an identity provider cannot be resolved")
		}
		idp.OUID = ouID

		if immutableErr := ValidateImmutableFields(idp, existingIDP); immutableErr != nil {
			svcErr = immutableErr
			return errors.New("identity provider update changes an immutable field")
		}

		if idp.Type == providers.IDPTypeVCIssuer {
			if vcErr := reconcileVCIssuerUpdate(txCtx, idp, existingIDP, logger); vcErr != nil {
				svcErr = vcErr
				return errors.New("credential issuer update is not allowed")
			}
		}

		if targetErr := is.ValidateAuthorizationRuleMappingTargets(txCtx, idp); targetErr != nil {
			svcErr = targetErr
			return errors.New("authorization rule mapping names an unavailable target")
		}

		// If the name is being updated, check whether another IdP with the same name exists
		if existingIDP.Name != idp.Name {
			existingIDPByName, err := is.idpStore.GetIdentityProviderByName(txCtx, idp.Name)
			if err != nil && !errors.Is(err, ErrIDPNotFound) {
				return err
			}
			if existingIDPByName != nil {
				svcErr = &ErrorIDPAlreadyExists
				return errors.New("identity provider already exists")
			}
		}

		err = is.idpStore.UpdateIdentityProvider(txCtx, idp)
		if err != nil {
			// Check if it's the immutable error from composite store
			if errors.Is(err, ErrIDPIsImmutable) {
				svcErr = &ErrorIDPDeclarativeReadOnly
				return err
			}
			return err
		}
		return nil
	})

	if svcErr != nil {
		return nil, svcErr
	}
	if err != nil {
		logger.Error(ctx, "Failed to update identity provider", log.Error(err), log.String(log.LoggerKeyIDPID, idpID))
		return nil, &tidcommon.InternalServerError
	}

	return idp, nil
}

// DeleteIdentityProvider deletes an identity provider.
func (is *idpService) DeleteIdentityProvider(ctx context.Context, idpID string) *tidcommon.ServiceError {
	svcErr := is.deleteIdentityProvider(ctx, idpID)
	// A delete that found nothing to remove succeeds without an event, so no caller can record a
	// deletion of an ID it made up.
	if svcErr == errIDPNotFoundNoop {
		return nil
	}
	is.publishConnectionEvent(ctx, audit.EventConnectionDelete, audit.ActionDelete, idpID, svcErr)
	return svcErr
}

// deleteIdentityProvider deletes an identity provider without publishing its audit event.
func (is *idpService) deleteIdentityProvider(ctx context.Context, idpID string) *tidcommon.ServiceError {
	logger := is.logger
	// Block deletes only in declarative-only mode; allow in composite and mutable modes
	// In composite mode, the store will check if the resource is immutable and return appropriate error
	if isDeclarativeModeEnabled() {
		return &declarativeresource.ErrorDeclarativeResourceDeleteOperation
	}

	if strings.TrimSpace(idpID) == "" {
		return &ErrorInvalidIDPID
	}

	// Refuse deletion while other resources block it (e.g. flows that reference the identity provider).
	if svcErr := is.ensureNoBlockingDependencies(ctx, idpID); svcErr != nil {
		return svcErr
	}

	var svcErr *tidcommon.ServiceError
	err := is.transactioner.Transact(ctx, func(txCtx context.Context) error {
		// Check if the identity provider exists
		_, err := is.idpStore.GetIdentityProvider(txCtx, idpID)
		if err != nil {
			if errors.Is(err, ErrIDPNotFound) {
				svcErr = errIDPNotFoundNoop
				return nil
			}
			return err
		}

		err = is.idpStore.DeleteIdentityProvider(txCtx, idpID)
		if err != nil {
			// Check if it's the immutable error from composite store
			if errors.Is(err, ErrIDPIsImmutable) {
				svcErr = &ErrorIDPDeclarativeReadOnly
				return err
			}
			return err
		}
		return nil
	})

	if svcErr != nil {
		return svcErr
	}
	if err != nil {
		logger.Error(ctx, "Failed to delete identity provider", log.Error(err), log.String(log.LoggerKeyIDPID, idpID))
		return &tidcommon.InternalServerError
	}

	return nil
}

// publishConnectionEvent publishes the audit event of an attempt on the identity provider connection with
// idpID, after the change committed or was refused. Properties, client secrets and keys are never
// recorded. A delete through the connection API that removes the identity provider but then fails to
// remove its sharing policies is recorded as succeeded: a known limitation.
func (is *idpService) publishConnectionEvent(ctx context.Context, name string, action audit.Action,
	idpID string, svcErr *tidcommon.ServiceError) {
	// A failed attempt keeps the ID the caller asked for, even one that matches no identity provider, as
	// forensic evidence of what was probed; the payload caps it and the sink escapes it.
	target := audit.Ref{Type: audit.TargetTypeConnection, ID: idpID}
	eventbus.TryPublish(ctx, is.bus,
		eventbus.NewEvent(ctx, name).With(audit.ChangePayload(ctx, target, action, svcErr)))
}

// ApplySchemaAwareDefaults seeds account-linking and username-mapping defaults derived from user-type
// schemas. Explicit configuration wins, and schema lookup failures leave the connection unchanged
// rather than blocking the operation. Entity-type reads are authorized against ctx and never elevated.
func (is *idpService) ApplySchemaAwareDefaults(ctx context.Context, idp *providers.IDPDTO) {
	if idp == nil || is.entityTypeService == nil {
		return
	}

	attributeConfig := idp.AttributeConfiguration
	needsAccountLinking := attributeConfig == nil || attributeConfig.AccountLinking == nil
	needsAttributeMappings := attributeConfig == nil || len(attributeConfig.UserTypeAttributeMappings) == 0
	if !needsAccountLinking && !needsAttributeMappings {
		return
	}

	// Every user type is a candidate: the per-type criteria the seeding helpers apply (a unique email,
	// a required username) decide what can actually be seeded. Self registration is deliberately not a
	// filter, because attribute mappings are read on login as well as during provisioning, so a type
	// that only ever receives manually created users still needs them.
	candidateUserTypes := is.loadCandidateUserTypes(ctx)
	if len(candidateUserTypes) == 0 {
		is.logger.Debug(ctx, "No user type to seed connection defaults from")
		return
	}

	// Linking is a flat attribute list with no user type attached, so it is seeded independently of
	// whether the mapping target can be decided.
	if needsAccountLinking {
		is.seedEmailAccountLinking(ctx, idp, candidateUserTypes)
	}
	if needsAttributeMappings {
		is.seedUserTypeDefaults(ctx, idp, candidateUserTypes)
	}
}

// loadCandidateUserTypes returns every user type visible to the caller with its non-credential
// attributes, or nil when any of it cannot be read. AttributeInfo carries both the required and the
// unique flag, so one read per type answers everything the seeding helpers ask. A partial read yields
// nothing rather than a subset, because seeding on an incomplete view of the deployment could pick a
// linking attribute that another type allows duplicates of.
func (is *idpService) loadCandidateUserTypes(ctx context.Context) []userTypeAttributes {
	response, svcErr := is.entityTypeService.GetEntityTypeList(
		ctx, entitytype.TypeCategoryUser, serverconst.MaxPageSize, 0, false)
	if svcErr != nil || response == nil {
		is.logger.Warn(ctx, "Could not list user types, skipping connection default seeding")
		return nil
	}

	candidates := make([]userTypeAttributes, 0, len(response.Types))
	for _, userType := range response.Types {
		attributes, attrErr := is.entityTypeService.GetAttributes(
			ctx, entitytype.TypeCategoryUser, userType.Handle,
			entitytype.AttributeFilter{AllowNonCredential: true})
		if attrErr != nil {
			is.logger.Warn(ctx, "Could not read user type attributes, skipping connection default seeding",
				log.String("userType", userType.Handle))
			return nil
		}
		candidates = append(candidates, userTypeAttributes{handle: userType.Handle, attributes: attributes})
	}
	return candidates
}

// seedEmailAccountLinking configures email as the account-linking attribute when the connection's
// scopes can yield one and email is unique on every candidate. Uniqueness on all of them matters
// because the linking list carries no user type: the lookup must identify a single user whichever
// type an identity provisions into.
func (is *idpService) seedEmailAccountLinking(
	ctx context.Context, idp *providers.IDPDTO, candidateUserTypes []userTypeAttributes,
) {
	scopes := utils.ParseStringArray(GetPropertyValue(idp.Properties, PropScopes), ",")
	if !scopesGrantEmail(idp.Type, scopes) {
		return
	}

	for _, userType := range candidateUserTypes {
		if !userType.isUnique(defaultAccountLinkingAttribute) {
			is.logger.Debug(ctx, "Email is not unique on a candidate user type, skipping linking default",
				log.String("userType", userType.handle))
			return
		}
	}

	ensureAttributeConfiguration(idp).AccountLinking = &providers.AccountLinking{
		Attributes: []string{defaultAccountLinkingAttribute},
	}
}

// seedUserTypeDefaults records which local user type an incoming identity resolves to, and maps a
// provider claim onto the local username for every candidate that requires one. Without the mapping,
// provisioning prompts for a username on every first federated sign-in, since no provider emits a
// claim under that name. The default must name a type the mappings cover, because GetAttributeMappings
// looks up the entry keyed to it; with nothing to map it names a type email can match instead.
func (is *idpService) seedUserTypeDefaults(
	ctx context.Context, idp *providers.IDPDTO, candidateUserTypes []userTypeAttributes,
) {
	sourceAttribute := defaultUsernameSourceAttribute(idp.Type)
	if sourceAttribute == "" {
		return
	}

	// Google and OIDC derive the username from the email claim, which a connection only receives when
	// its scopes ask for one. Seeding the mapping regardless would leave an entry that resolves to
	// nothing: provisioning would still prompt for a username while the connection looks configured.
	if sourceAttribute == emailClaim {
		scopes := utils.ParseStringArray(GetPropertyValue(idp.Properties, PropScopes), ",")
		if !scopesGrantEmail(idp.Type, scopes) {
			is.logger.Debug(ctx, "Scopes cannot yield an email, skipping username mapping default")
			return
		}
	}

	usernameRequiredUserTypes := make([]string, 0, len(candidateUserTypes))
	for _, userType := range candidateUserTypes {
		if userType.isRequired(localUsernameAttribute) {
			usernameRequiredUserTypes = append(usernameRequiredUserTypes, userType.handle)
		}
	}

	if len(usernameRequiredUserTypes) == 0 {
		emailMatchableUserType := firstUserTypeMatchableByEmail(candidateUserTypes)
		if emailMatchableUserType == "" {
			return
		}
		setDefaultUserType(ensureAttributeConfiguration(idp), emailMatchableUserType)
		return
	}

	mappings := make([]providers.UserTypeAttributeMapping, 0, len(usernameRequiredUserTypes))
	for _, userType := range usernameRequiredUserTypes {
		mappings = append(mappings, providers.UserTypeAttributeMapping{
			UserType: userType,
			Attributes: []providers.AttributeMapping{
				{ExternalAttribute: sourceAttribute, LocalAttribute: localUsernameAttribute},
			},
		})
	}

	attributeConfig := ensureAttributeConfiguration(idp)
	// Candidates arrive ordered by name, so taking the first is stable across restarts. This only
	// selects which mapping entry applies; the type provisioning targets is still decided by the flow.
	setDefaultUserType(attributeConfig, usernameRequiredUserTypes[0])
	attributeConfig.UserTypeAttributeMappings = mappings
}

// firstUserTypeMatchableByEmail returns the first candidate that email can identify a single user on,
// or "" when none can. Candidates arrive ordered by name, so the choice is stable across restarts.
func firstUserTypeMatchableByEmail(candidateUserTypes []userTypeAttributes) string {
	for _, userType := range candidateUserTypes {
		if userType.isUnique(defaultAccountLinkingAttribute) {
			return userType.handle
		}
	}
	return ""
}

// setDefaultUserType records the resolution default, leaving a claim-driven resolution the
// administrator already configured intact: replacing the whole value would drop their external
// attribute and value mapping.
func setDefaultUserType(attributeConfig *providers.AttributeConfiguration, userType string) {
	if attributeConfig.UserTypeResolution == nil {
		attributeConfig.UserTypeResolution = &providers.UserTypeResolution{}
	}
	if strings.TrimSpace(attributeConfig.UserTypeResolution.Default) == "" {
		attributeConfig.UserTypeResolution.Default = userType
	}
}

// SetDependencyRegistry injects the dependency registry. Called by servicemanager after the
// provider services are initialized to avoid a cyclic import.
func (is *idpService) SetDependencyRegistry(r resourcedependency.Registry) {
	is.dependencyRegistry = r
}

// GetIDPUsages returns the resources that reference this identity provider, such as flows that use
// it. It is informational — it drives the pre-delete confirmation dialog and does not gate deletion
// on the server (deletion is gated separately by ensureNoBlockingDependencies).
func (is *idpService) GetIDPUsages(
	ctx context.Context, idpID string,
) (*resourcedependency.DependenciesResponse, *tidcommon.ServiceError) {
	if strings.TrimSpace(idpID) == "" {
		return nil, &ErrorInvalidIDPID
	}

	if _, err := is.idpStore.GetIdentityProvider(ctx, idpID); err != nil {
		if errors.Is(err, ErrIDPNotFound) {
			return nil, &ErrorIDPNotFound
		}
		is.logger.Error(ctx, "Failed to retrieve identity provider", log.Error(err),
			log.String(log.LoggerKeyIDPID, idpID))
		return nil, &tidcommon.InternalServerError
	}

	if is.dependencyRegistry == nil {
		is.logger.Warn(ctx, "Dependency registry not set; returning unknown dependencies",
			log.String(log.LoggerKeyIDPID, idpID))
		return &resourcedependency.DependenciesResponse{
			TotalResults: nil,
			Count:        0,
			Summary:      nil,
			Usages:       []resourcedependency.ResourceDependency{},
		}, nil
	}

	result, err := is.dependencyRegistry.GetDependencies(ctx, resourcedependency.ResourceTypeIDP, idpID)
	if err != nil {
		is.logger.Error(ctx, "Failed to get identity provider usages", log.Error(err),
			log.String(log.LoggerKeyIDPID, idpID))
		return nil, &tidcommon.InternalServerError
	}

	return result, nil
}

// ensureNoBlockingDependencies refuses deletion when other resources depend on the identity provider
// in a way that forbids it (behaviorOnDelete == restrict), such as flows that reference it. Because
// deletion is destructive, it fails closed: if dependency data cannot be determined, the deletion is
// refused rather than allowed.
func (is *idpService) ensureNoBlockingDependencies(ctx context.Context, idpID string) *tidcommon.ServiceError {
	if is.dependencyRegistry == nil {
		is.logger.Error(ctx, "Dependency registry not set; refusing to delete identity provider",
			log.String(log.LoggerKeyIDPID, idpID))
		return &tidcommon.InternalServerError
	}

	deps, err := is.dependencyRegistry.GetDependencies(ctx, resourcedependency.ResourceTypeIDP, idpID)
	if err != nil {
		is.logger.Error(ctx, "Failed to evaluate identity provider dependencies",
			log.Error(err), log.String(log.LoggerKeyIDPID, idpID))
		return &tidcommon.InternalServerError
	}
	// Fail closed: nil TotalResults means a provider failed to report, so usage is unknown.
	if deps == nil || deps.TotalResults == nil {
		is.logger.Error(ctx, "Identity provider dependency data unavailable; refusing to delete",
			log.String(log.LoggerKeyIDPID, idpID))
		return &tidcommon.InternalServerError
	}

	blocking := resourcedependency.BlockingUsages(deps)
	if len(blocking) == 0 {
		return nil
	}

	is.logger.Debug(ctx, "Identity provider has blocking dependencies; deletion refused",
		log.String(log.LoggerKeyIDPID, idpID), log.Int("blockingCount", len(blocking)))
	return tidcommon.CustomServiceError(ErrorIDPHasBlockingDependencies, tidcommon.I18nMessage{
		Key: "error.idpservice.idp_has_blocking_dependencies_description",
		DefaultValue: fmt.Sprintf(
			"The identity provider cannot be deleted because %s depend on it. Remove or reassign them first.",
			resourcedependency.SummarizeBlockingUsages(blocking)),
	})
}

// validateAttributeConfiguration validates the IDP's attribute configuration: a default user type
// when user-type mappings are configured, mappings whose local claims are non-credential schema
// attributes, the user ID mapping per validateUserIDMapping, and account linking per
// validateAccountLinking. No-op when no profile is configured.
func (is *idpService) validateAttributeConfiguration(
	ctx context.Context,
	idp *providers.IDPDTO,
) *tidcommon.ServiceError {
	profile := idp.AttributeConfiguration
	if profile == nil {
		return nil
	}
	if len(profile.UserTypeAttributeMappings) > 0 &&
		(profile.UserTypeResolution == nil || strings.TrimSpace(profile.UserTypeResolution.Default) == "") {
		return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
			Key:          "error.idpservice.attribute_configuration_user_type_required_description",
			DefaultValue: "attribute configuration requires an user type",
		})
	}

	if svcErr := is.validateUserTypeResolution(ctx, profile.UserTypeResolution); svcErr != nil {
		return svcErr
	}

	var ruleMappings []providers.AuthorizationRuleMapping
	var directMappings []providers.AuthorizationDirectMapping
	if profile.AuthorizationMapping != nil {
		ruleMappings = profile.AuthorizationMapping.Rules
		directMappings = profile.AuthorizationMapping.Direct
	}

	if svcErr := validateAuthorizationRuleMappings(ruleMappings); svcErr != nil {
		return svcErr
	}
	if svcErr := is.validateAuthorizationDirectMappings(ctx, directMappings); svcErr != nil {
		return svcErr
	}

	seenUserTypes := make(map[string]bool, len(profile.UserTypeAttributeMappings))
	for i := range profile.UserTypeAttributeMappings {
		entry := profile.UserTypeAttributeMappings[i]
		if strings.TrimSpace(entry.UserType) == "" {
			return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
				Key:          "error.idpservice.attribute_configuration_entry_user_type_required_description",
				DefaultValue: "each user type attributes entry requires an user type",
			})
		}
		if seenUserTypes[entry.UserType] {
			return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
				Key:          "error.idpservice.attribute_configuration_duplicate_user_type_description",
				DefaultValue: "user type '{{param(userType)}}' is configured more than once",
				Params:       map[string]string{"userType": entry.UserType},
			})
		}
		seenUserTypes[entry.UserType] = true

		if len(entry.Attributes) > 0 {
			if svcErr := validateAttributeMappingShape(entry.Attributes); svcErr != nil {
				return svcErr
			}
		}

		// Local targets must be non-credential attributes defined in the user type's schema.
		attributes, svcErr := is.entityTypeService.GetAttributes(
			ctx, entitytype.TypeCategoryUser, entry.UserType, entitytype.AttributeFilter{AllowNonCredential: true})
		if svcErr != nil {
			return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
				Key: "error.idpservice.attribute_configuration_user_type_invalid_description",
				DefaultValue: fmt.Sprintf("invalid user type '%s' for attribute configuration: %s",
					entry.UserType, svcErr.ErrorDescription.DefaultValue),
			})
		}
		validTargets := make(map[string]bool, len(attributes))
		for _, attr := range attributes {
			validTargets[attr.Attribute] = true
		}
		for _, m := range entry.Attributes {
			if !validTargets[m.LocalAttribute] {
				return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
					Key: "error.idpservice.attribute_configuration_target_not_in_schema_description",
					DefaultValue: "local claim '{{param(claim)}}' is not an attribute of " +
						"user type '{{param(userType)}}'",
					Params: map[string]string{"claim": m.LocalAttribute, "userType": entry.UserType},
				})
			}
		}
	}
	if svcErr := validateUserIDMapping(idp); svcErr != nil {
		return svcErr
	}
	return validateAccountLinking(profile)
}

// validateUserTypeResolution validates claim-driven user-type resolution. A value mapping requires an
// external attribute to evaluate it against, but an external attribute may be configured on its own
// (every identity then resolves to Default until value mappings are added). No mapping entry may be
// empty, and every mapped local user type must be a valid user type. A no-op for static (default-only)
// resolution.
func (is *idpService) validateUserTypeResolution(
	ctx context.Context,
	resolution *providers.UserTypeResolution,
) *tidcommon.ServiceError {
	if resolution == nil {
		return nil
	}
	hasExternal := strings.TrimSpace(resolution.ExternalAttribute) != ""
	hasMapping := len(resolution.ValueMapping) > 0
	if !hasExternal && !hasMapping {
		return nil
	}
	if hasMapping && !hasExternal {
		return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
			Key:          "error.idpservice.attribute_configuration_resolution_mapping_without_external_description",
			DefaultValue: "user type resolution value mapping requires an external attribute",
		})
	}
	// A default user type is the required fallback when the claim is missing or its value is unmapped.
	if strings.TrimSpace(resolution.Default) == "" {
		return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
			Key: "error.idpservice.attribute_configuration_resolution_default_required_description",
			DefaultValue: "claim-driven user type resolution requires a default user type as the " +
				"fallback",
		})
	}

	for value, userType := range resolution.ValueMapping {
		trimmedUserType := strings.TrimSpace(userType)
		if strings.TrimSpace(value) == "" || trimmedUserType == "" {
			return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
				Key:          "error.idpservice.attribute_configuration_resolution_empty_mapping_description",
				DefaultValue: "user type resolution value mapping must not contain empty values",
			})
		}
		if _, svcErr := is.entityTypeService.GetAttributes(
			ctx, entitytype.TypeCategoryUser, trimmedUserType,
			entitytype.AttributeFilter{AllowNonCredential: true}); svcErr != nil {
			return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
				Key: "error.idpservice.attribute_configuration_resolution_target_invalid_description",
				DefaultValue: "user type resolution maps to invalid user type " +
					"'{{param(userType)}}'",
				Params: map[string]string{"userType": trimmedUserType},
			})
		}
	}
	return nil
}

// ResolveDirectAuthorizationTargets resolves the IDP's AuthorizationMapping.Direct entries for claims.
// Each claim value is looked up by exact name (role, group) or validated permission string
// (permission) against live data. A name matches only the roles the IDP's organization unit owns or
// has shared with it, and the groups it owns. A value that resolves to none is skipped. A value that
// resolves to more than one role or group isn't granted: its matches are returned as ambiguous instead.
func (is *idpService) ResolveDirectAuthorizationTargets(
	ctx context.Context, idp *providers.IDPDTO, claims map[string]interface{},
) ([]providers.AuthorizationTarget, []providers.AuthorizationTarget, *tidcommon.ServiceError) {
	if idp == nil || idp.AttributeConfiguration == nil || idp.AttributeConfiguration.AuthorizationMapping == nil {
		return nil, nil, nil
	}
	mappings := idp.AttributeConfiguration.AuthorizationMapping.Direct
	if len(mappings) == 0 {
		return nil, nil, nil
	}

	var targets, ambiguous []providers.AuthorizationTarget
	for _, mapping := range mappings {
		value, ok := utils.GetNestedValue(claims, mapping.Claim)
		if !ok {
			continue
		}
		tokens := normalizeClaimValueTokens(value, mapping.Delimiter)
		if len(tokens) == 0 {
			continue
		}

		switch mapping.TargetType {
		case providers.AuthorizationTargetRole:
			found, svcErr := is.roleService.GetRolesByNames(ctx, tokens, idp.OUID)
			if svcErr != nil {
				return nil, nil, svcErr
			}
			for _, token := range tokens {
				for _, match := range found[token] {
					target := providers.AuthorizationTarget{Type: providers.AuthorizationTargetRole, ID: match.ID}
					if len(found[token]) == 1 {
						targets = append(targets, target)
					} else {
						ambiguous = append(ambiguous, target)
					}
				}
			}
		case providers.AuthorizationTargetGroup:
			found, svcErr := is.groupService.GetGroupsByNames(ctx, tokens, idp.OUID)
			if svcErr != nil {
				return nil, nil, svcErr
			}
			for _, token := range tokens {
				for _, match := range found[token] {
					target := providers.AuthorizationTarget{Type: providers.AuthorizationTargetGroup, ID: match.ID}
					if len(found[token]) == 1 {
						targets = append(targets, target)
					} else {
						ambiguous = append(ambiguous, target)
					}
				}
			}
		case providers.AuthorizationTargetPermission:
			owned, svcErr := is.resourceServerOwnedByOU(ctx, mapping.ResourceServerID, idp.OUID)
			if svcErr != nil {
				return nil, nil, svcErr
			}
			if !owned {
				continue
			}
			invalid, svcErr := is.resourceService.ValidatePermissions(ctx, mapping.ResourceServerID, tokens)
			if svcErr != nil {
				return nil, nil, svcErr
			}
			for _, token := range tokens {
				if !slices.Contains(invalid, token) {
					targets = append(targets, providers.AuthorizationTarget{
						Type:             providers.AuthorizationTargetPermission,
						ResourceServerID: mapping.ResourceServerID,
						Permission:       token,
					})
				}
			}
		}
	}

	return dedupeAuthorizationTargets(targets), dedupeAuthorizationTargets(ambiguous), nil
}

// ValidateAuthorizationRuleMappingTargets verifies every named role, group, and permission exists, and
// that the IDP's organization unit can grant each of them: a role it owns or has shared with it, a group
// it owns, and a permission of a resource server it owns. A direct mapping's resource server must be one
// the unit owns as well. Structural shape is validated separately, by validateAuthorizationRuleMappings.
func (is *idpService) ValidateAuthorizationRuleMappingTargets(
	ctx context.Context,
	idp *providers.IDPDTO,
) *tidcommon.ServiceError {
	if idp.AttributeConfiguration == nil || idp.AttributeConfiguration.AuthorizationMapping == nil {
		return nil
	}
	mappings := idp.AttributeConfiguration.AuthorizationMapping.Rules

	for _, direct := range idp.AttributeConfiguration.AuthorizationMapping.Direct {
		if direct.TargetType != providers.AuthorizationTargetPermission {
			continue
		}
		owned, svcErr := is.resourceServerOwnedByOU(ctx, direct.ResourceServerID, idp.OUID)
		if svcErr != nil {
			return svcErr
		}
		if !owned {
			return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
				Key: "error.idpservice.authorization_direct_mapping_resource_server_not_in_ou_description",
				DefaultValue: "authorization direct mapping for claim '{{param(claim)}}' names a resource " +
					"server outside the identity provider's organization unit: '{{param(resourceServerId)}}'",
				Params: map[string]string{"claim": direct.Claim, "resourceServerId": direct.ResourceServerID},
			})
		}
	}

	roleIDs := make(map[string]bool)
	groupIDs := make(map[string]bool)
	permissionsByResourceServer := make(map[string][]string)
	for _, mapping := range mappings {
		for _, rule := range mapping.Values {
			for _, target := range rule.Targets {
				switch target.Type {
				case providers.AuthorizationTargetRole:
					roleIDs[target.ID] = true
				case providers.AuthorizationTargetGroup:
					groupIDs[target.ID] = true
				case providers.AuthorizationTargetPermission:
					permissionsByResourceServer[target.ResourceServerID] = append(
						permissionsByResourceServer[target.ResourceServerID], target.Permission)
				}
			}
		}
	}

	for roleID := range roleIDs {
		if _, svcErr := is.roleService.GetRoleInOU(security.WithRuntimeContext(ctx), roleID, idp.OUID); svcErr != nil {
			if svcErr.Type == tidcommon.ServerErrorType {
				return svcErr
			}
			if svcErr.Code == role.ErrorRoleNotSharedToOU.Code {
				return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
					Key: "error.idpservice.authorization_rule_mapping_role_not_in_ou_description",
					DefaultValue: "authorization rule mapping names a role the identity provider's organization " +
						"unit neither owns nor has shared with it: '{{param(roleId)}}'",
					Params: map[string]string{"roleId": roleID},
				})
			}
			return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
				Key: "error.idpservice.authorization_rule_mapping_role_not_found_description",
				DefaultValue: "authorization rule mapping names a role that does not exist: " +
					"'{{param(roleId)}}'",
				Params: map[string]string{"roleId": roleID},
			})
		}
	}

	if len(groupIDs) > 0 {
		ids := make([]string, 0, len(groupIDs))
		for id := range groupIDs {
			ids = append(ids, id)
		}
		found, svcErr := is.groupService.GetGroupsByIDs(ctx, ids)
		if svcErr != nil {
			return svcErr
		}
		for _, id := range ids {
			grp, ok := found[id]
			if !ok {
				return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
					Key: "error.idpservice.authorization_rule_mapping_group_not_found_description",
					DefaultValue: "authorization rule mapping names a group that does not exist: " +
						"'{{param(groupId)}}'",
					Params: map[string]string{"groupId": id},
				})
			}
			// Groups are never shared, so only a group the organization unit owns can be granted.
			if grp.OUID != idp.OUID {
				return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
					Key: "error.idpservice.authorization_rule_mapping_group_not_in_ou_description",
					DefaultValue: "authorization rule mapping names a group outside the identity provider's " +
						"organization unit: '{{param(groupId)}}'",
					Params: map[string]string{"groupId": id},
				})
			}
		}
	}

	for resourceServerID, permissions := range permissionsByResourceServer {
		owned, svcErr := is.resourceServerOwnedByOU(ctx, resourceServerID, idp.OUID)
		if svcErr != nil {
			return svcErr
		}
		if !owned {
			return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
				Key: "error.idpservice.authorization_rule_mapping_permission_not_in_ou_description",
				DefaultValue: "authorization rule mapping names a permission on a resource server outside the " +
					"identity provider's organization unit: '{{param(resourceServerId)}}'",
				Params: map[string]string{"resourceServerId": resourceServerID},
			})
		}
		invalid, svcErr := is.resourceService.ValidatePermissions(ctx, resourceServerID, permissions)
		if svcErr != nil {
			return svcErr
		}
		if len(invalid) > 0 {
			return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
				Key: "error.idpservice.authorization_rule_mapping_permission_not_found_description",
				DefaultValue: "authorization rule mapping names a permission that does not exist on " +
					"resource server '{{param(resourceServerId)}}': '{{param(permission)}}'",
				Params: map[string]string{"resourceServerId": resourceServerID, "permission": invalid[0]},
			})
		}
	}

	return nil
}

// resourceServerOwnedByOU reports whether the organization unit owns the resource server. Resource servers
// are never shared, so only the permissions of a resource server the unit owns can be granted. A resource
// server that does not exist is reported as owned, so the permission lookup reports it as missing.
func (is *idpService) resourceServerOwnedByOU(
	ctx context.Context, resourceServerID, ouID string,
) (bool, *tidcommon.ServiceError) {
	server, svcErr := is.resourceService.GetResourceServer(security.WithRuntimeContext(ctx), resourceServerID)
	if svcErr != nil {
		if svcErr.Code == resource.ErrorResourceServerNotFound.Code {
			return true, nil
		}
		return false, svcErr
	}
	return server.OUID == ouID, nil
}

// validateAuthorizationRuleMappings validates structural shape, independently of whether the named
// roles, groups, or permissions actually exist (see ValidateAuthorizationRuleMappingTargets).
func validateAuthorizationRuleMappings(mappings []providers.AuthorizationRuleMapping) *tidcommon.ServiceError {
	for _, mapping := range mappings {
		if strings.TrimSpace(mapping.Claim) == "" {
			return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
				Key:          "error.idpservice.authorization_rule_mapping_claim_required_description",
				DefaultValue: "authorization rule mapping requires a claim",
			})
		}
		if mapping.ValueType != "" && !mapping.ValueType.IsValid() {
			return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
				Key: "error.idpservice.authorization_rule_mapping_value_type_invalid_description",
				DefaultValue: "authorization rule mapping for claim '{{param(claim)}}' has an unsupported " +
					"value type '{{param(valueType)}}'",
				Params: map[string]string{"claim": mapping.Claim, "valueType": string(mapping.ValueType)},
			})
		}
		if mapping.Delimiter != "" && mapping.EffectiveValueType() != providers.AuthorizationValueTypeString {
			return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
				Key: "error.idpservice.authorization_rule_mapping_delimiter_requires_string_description",
				DefaultValue: "authorization rule mapping for claim '{{param(claim)}}' has a delimiter, " +
					"which is only meaningful for a string value type",
				Params: map[string]string{"claim": mapping.Claim},
			})
		}
		if len(mapping.Values) == 0 {
			return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
				Key: "error.idpservice.authorization_rule_mapping_values_required_description",
				DefaultValue: "authorization rule mapping for claim '{{param(claim)}}' requires at least " +
					"one value",
				Params: map[string]string{"claim": mapping.Claim},
			})
		}
		for _, rule := range mapping.Values {
			if svcErr := validateAuthorizationRule(mapping, rule); svcErr != nil {
				return svcErr
			}
		}
	}
	return nil
}

// validateAuthorizationRule validates a single rule: operator compatible with the mapping's shape
// and value type, a parseable value, and at least one well-formed target.
func validateAuthorizationRule(
	mapping providers.AuthorizationRuleMapping, rule providers.AuthorizationRule,
) *tidcommon.ServiceError {
	claim := mapping.Claim
	valueType := mapping.EffectiveValueType()

	if !rule.Operator.IsValid() {
		return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
			Key: "error.idpservice.authorization_rule_mapping_operator_invalid_description",
			DefaultValue: "authorization rule mapping for claim '{{param(claim)}}' has an unsupported " +
				"operator '{{param(operator)}}'",
			Params: map[string]string{"claim": claim, "operator": string(rule.Operator)},
		})
	}
	if rule.Operator.IsMembership() && !mapping.IsMultiValued() {
		return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
			Key: "error.idpservice.authorization_rule_mapping_membership_requires_multi_valued_description",
			DefaultValue: "authorization rule mapping for claim '{{param(claim)}}' uses operator " +
				"'{{param(operator)}}', which requires an array value type or a string value type " +
				"with a delimiter",
			Params: map[string]string{"claim": claim, "operator": string(rule.Operator)},
		})
	}
	if !rule.Operator.IsMembership() && mapping.IsMultiValued() {
		return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
			Key: "error.idpservice.authorization_rule_mapping_multi_valued_requires_membership_description",
			DefaultValue: "authorization rule mapping for claim '{{param(claim)}}' declares multiple " +
				"values, so its rules must use the includes or not_includes operator, not " +
				"'{{param(operator)}}'",
			Params: map[string]string{"claim": claim, "operator": string(rule.Operator)},
		})
	}
	if rule.Operator.IsOrdering() && valueType != providers.AuthorizationValueTypeNumber {
		return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
			Key: "error.idpservice.authorization_rule_mapping_operator_requires_number_description",
			DefaultValue: "authorization rule mapping for claim '{{param(claim)}}' uses operator " +
				"'{{param(operator)}}', which requires a number value type",
			Params: map[string]string{"claim": claim, "operator": string(rule.Operator)},
		})
	}
	if strings.TrimSpace(rule.Value) == "" {
		return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
			Key: "error.idpservice.authorization_rule_mapping_empty_value_description",
			DefaultValue: "authorization rule mapping for claim '{{param(claim)}}' must not contain an " +
				"empty value",
			Params: map[string]string{"claim": claim},
		})
	}
	if valueType == providers.AuthorizationValueTypeNumber {
		if err := valuecompare.Validate(strings.TrimSpace(rule.Value), valuecompare.TypeNumber); err != nil {
			return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
				Key: "error.idpservice.authorization_rule_mapping_value_not_number_description",
				DefaultValue: "authorization rule mapping for claim '{{param(claim)}}' has value " +
					"'{{param(value)}}', which is not a number",
				Params: map[string]string{"claim": claim, "value": rule.Value},
			})
		}
	}
	if valueType == providers.AuthorizationValueTypeBoolean {
		if err := valuecompare.Validate(strings.TrimSpace(rule.Value), valuecompare.TypeBoolean); err != nil {
			return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
				Key: "error.idpservice.authorization_rule_mapping_value_not_boolean_description",
				DefaultValue: "authorization rule mapping for claim '{{param(claim)}}' has value " +
					"'{{param(value)}}', which is not a boolean",
				Params: map[string]string{"claim": claim, "value": rule.Value},
			})
		}
	}
	if len(rule.Targets) == 0 {
		return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
			Key: "error.idpservice.authorization_rule_mapping_no_targets_description",
			DefaultValue: "authorization rule mapping value '{{param(value)}}' for claim " +
				"'{{param(claim)}}' requires at least one target",
			Params: map[string]string{"value": rule.Value, "claim": claim},
		})
	}
	for _, target := range rule.Targets {
		if svcErr := validateAuthorizationTarget(claim, rule.Value, target); svcErr != nil {
			return svcErr
		}
	}
	return nil
}

// validateAuthorizationDirectMappings validates each direct mapping's shape and, for a
// permission target, that the named resource server exists. Unlike the rule-based mode, the roles,
// groups, and permissions a mapping resolves to are not known until request time, so they cannot be
// validated to exist here.
func (is *idpService) validateAuthorizationDirectMappings(
	ctx context.Context, mappings []providers.AuthorizationDirectMapping,
) *tidcommon.ServiceError {
	for _, mapping := range mappings {
		if strings.TrimSpace(mapping.Claim) == "" {
			return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
				Key:          "error.idpservice.authorization_direct_mapping_claim_required_description",
				DefaultValue: "authorization direct mapping requires a claim",
			})
		}
		switch mapping.TargetType {
		case providers.AuthorizationTargetRole, providers.AuthorizationTargetGroup:
			if strings.TrimSpace(mapping.ResourceServerID) != "" {
				return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
					Key: "error.idpservice.authorization_direct_mapping_resource_server_not_allowed_description",
					DefaultValue: "authorization direct mapping for claim '{{param(claim)}}' has a " +
						"resource server, which is only meaningful for a permission target",
					Params: map[string]string{"claim": mapping.Claim},
				})
			}
		case providers.AuthorizationTargetPermission:
			if strings.TrimSpace(mapping.ResourceServerID) == "" {
				return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
					Key: "error.idpservice.authorization_direct_mapping_resource_server_required_description",
					DefaultValue: "authorization direct mapping for claim '{{param(claim)}}' requires " +
						"a resource server for a permission target",
					Params: map[string]string{"claim": mapping.Claim},
				})
			}
			// Only existence is checked here; the owner is not known yet, so ownership is checked afterwards.
			if _, svcErr := is.resourceService.GetResourceServer(
				security.WithRuntimeContext(ctx), mapping.ResourceServerID); svcErr != nil {
				if svcErr.Type == tidcommon.ServerErrorType {
					return svcErr
				}
				return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
					Key: "error.idpservice.authorization_direct_mapping_resource_server_not_found_description",
					DefaultValue: "authorization direct mapping for claim '{{param(claim)}}' names a " +
						"resource server that does not exist: '{{param(resourceServerId)}}'",
					Params: map[string]string{
						"claim": mapping.Claim, "resourceServerId": mapping.ResourceServerID,
					},
				})
			}
		default:
			return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
				Key: "error.idpservice.authorization_direct_mapping_target_type_invalid_description",
				DefaultValue: "authorization direct mapping for claim '{{param(claim)}}' has an " +
					"unsupported target type '{{param(type)}}'",
				Params: map[string]string{"claim": mapping.Claim, "type": string(mapping.TargetType)},
			})
		}
	}
	return nil
}

// validateAuthorizationTarget validates a single target's shape for its declared type.
func validateAuthorizationTarget(
	claim, value string, target providers.AuthorizationTarget,
) *tidcommon.ServiceError {
	switch target.Type {
	case providers.AuthorizationTargetRole, providers.AuthorizationTargetGroup:
		if strings.TrimSpace(target.ID) == "" {
			return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
				Key: "error.idpservice.authorization_rule_mapping_target_id_required_description",
				DefaultValue: "authorization rule mapping value '{{param(value)}}' for claim " +
					"'{{param(claim)}}' has a {{param(type)}} target with no id",
				Params: map[string]string{"value": value, "claim": claim, "type": string(target.Type)},
			})
		}
	case providers.AuthorizationTargetPermission:
		if strings.TrimSpace(target.ResourceServerID) == "" || strings.TrimSpace(target.Permission) == "" {
			return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
				Key: "error.idpservice.authorization_rule_mapping_permission_target_incomplete_description",
				DefaultValue: "authorization rule mapping value '{{param(value)}}' for claim " +
					"'{{param(claim)}}' has a permission target that requires both a resource " +
					"server and a permission",
				Params: map[string]string{"value": value, "claim": claim},
			})
		}
	default:
		return tidcommon.CustomServiceError(ErrorInvalidAttributeConfiguration, tidcommon.I18nMessage{
			Key: "error.idpservice.authorization_rule_mapping_target_type_invalid_description",
			DefaultValue: "authorization rule mapping value '{{param(value)}}' for claim " +
				"'{{param(claim)}}' has an unsupported target type '{{param(type)}}'",
			Params: map[string]string{"value": value, "claim": claim, "type": string(target.Type)},
		})
	}
	return nil
}
