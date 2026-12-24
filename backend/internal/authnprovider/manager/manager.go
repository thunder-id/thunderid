// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package manager manages authentication providers and their interactions.
package manager

import (
	"context"
	"fmt"
	"maps"
	"slices"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	"github.com/thunder-id/thunderid/internal/authnprovider/defaultprovider"
	"github.com/thunder-id/thunderid/internal/authnprovider/federatedsync"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
	"github.com/thunder-id/thunderid/internal/system/log"
	systemutils "github.com/thunder-id/thunderid/internal/system/utils"
)

const defaultProviderName = defaultprovider.Name

// authnProviderManager dispatches authentication requests across one or more
// registered providers, choosing the provider for a given request based on the
// credential key supplied.
type authnProviderManager struct {
	authnProviders        map[string]providers.AuthnProviderInterface
	logger                *log.Logger
	credToProviderMapping map[string]string
	bus                   eventbus.EventBusInterface
	federatedSync         federatedsync.FederatedSyncServiceInterface
}

// newAuthnProviderManager creates a new authnProviderManager from the default provider
// and the optional custom providers.
func newAuthnProviderManager(defaultProvider providers.AuthnProviderInterface,
	customProviders map[string]providers.CustomAuthnProvider, bus eventbus.EventBusInterface,
	federatedSync federatedsync.FederatedSyncServiceInterface) (providers.AuthnProviderManager, error) {
	if defaultProvider == nil {
		return nil, fmt.Errorf("authn provider manager: default provider must not be nil")
	}

	providerMap := make(map[string]providers.AuthnProviderInterface, len(customProviders)+1)
	providerMap[defaultProviderName] = defaultProvider
	for name, ap := range customProviders {
		if name == defaultProviderName {
			return nil, fmt.Errorf("authn provider manager: %q is reserved for the default provider", name)
		}
		if ap.Instance == nil {
			return nil, fmt.Errorf("authn provider manager: provider %q is nil", name)
		}
		providerMap[name] = ap.Instance
	}

	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "AuthnProviderManager"))

	credMap, err := buildCredentialRouting(customProviders)
	if err != nil {
		return nil, err
	}

	return &authnProviderManager{
		authnProviders:        providerMap,
		logger:                logger,
		credToProviderMapping: credMap,
		bus:                   bus,
		federatedSync:         federatedSync,
	}, nil
}

// buildCredentialRouting derives the credential-key -> provider-name routing table from
// the custom providers' declared credential keys. Keys not present in the table are routed
// to the default provider at request time. Two custom providers claiming the same key is
// an error.
func buildCredentialRouting(customProviders map[string]providers.CustomAuthnProvider) (map[string]string, error) {
	routing := map[string]string{}
	for name, p := range customProviders {
		for _, credKey := range p.Creds {
			if prev, dup := routing[credKey]; dup {
				return nil, fmt.Errorf("authn provider manager: credential %q is claimed by "+
					"multiple providers (%q and %q)", credKey, prev, name)
			}
			routing[credKey] = name
		}
	}
	return routing, nil
}

// InitiateAuthentication routes an authentication-initiation request
// to the provider that handles the given credential type.
func (m *authnProviderManager) InitiateAuthentication(ctx context.Context, credentialType string,
	initData any, metadata *providers.AuthnMetadata) (any, *tidcommon.ServiceError) {
	_, selectedProvider, svcErr := m.selectProvider(ctx, []string{credentialType})
	if svcErr != nil {
		return nil, svcErr
	}
	return selectedProvider.InitiateAuthentication(ctx, credentialType, initData, metadata)
}

// AuthenticateUser routes a credential to the matching provider and merges the
// provider's auth result into the AuthUser under the provider's name.
func (m *authnProviderManager) AuthenticateUser(ctx context.Context, identifiers, credentials map[string]interface{},
	requestedAttributes *providers.RequestedAttributes,
	metadata *providers.AuthnMetadata,
	authUser providers.AuthUser) (providers.AuthUser, providers.AuthenticatedClaims, *tidcommon.ServiceError) {
	if len(credentials) == 0 {
		m.logger.Debug(ctx, "no credentials provided for authentication")
		return authUser, nil, &ErrorAuthenticationFailed
	}

	selectedProviderName, selectedProvider, svcErr := m.selectProvider(ctx, slices.Sorted(maps.Keys(credentials)))
	if svcErr != nil {
		return authUser, nil, svcErr
	}

	authResult, svcErr := selectedProvider.Authenticate(ctx, identifiers, credentials, metadata)
	if svcErr != nil {
		if svcErr.Type == tidcommon.ServerErrorType {
			m.logger.Error(ctx, "provider returned server error during authentication",
				log.String("error", svcErr.ErrorDescription.DefaultValue))
			return authUser, nil, &tidcommon.InternalServerError
		}
		switch svcErr.Code {
		case authnprovidercm.ErrorCodeUserNotFound:
			m.logger.Debug(ctx, "authentication failed with user not found error from provider",
				log.String("errorDescription", svcErr.ErrorDescription.DefaultValue))
			return authUser, nil, &ErrorUserNotFound
		case authnprovidercm.ErrorCodeInvalidRequest:
			m.logger.Debug(ctx, "authentication failed with invalid request error from provider",
				log.String("errorDescription", svcErr.ErrorDescription.DefaultValue))
			return authUser, nil, &ErrorInvalidRequest
		case authnprovidercm.ErrorCodeAmbiguousUser:
			if authnprovidercm.IsFederatedCredential(credentials) {
				// Two entities hold the recorded link. Reported as such so the caller does not read it as
				// a failed exchange with the connection.
				m.logger.Debug(ctx, "federated authentication resolved an ambiguous link",
					log.String("errorDescription", svcErr.ErrorDescription.DefaultValue))
				return authUser, nil, &ErrorAmbiguousUser
			}
		case authnprovidercm.ErrorCodeAccountLocked:
			m.logger.Debug(ctx, "authentication refused a locked account")
			return authUser, nil, &ErrorAccountLocked
		case authnprovidercm.ErrorCodeAccountSuspended:
			m.logger.Debug(ctx, "authentication refused a suspended account")
			return authUser, nil, &ErrorAccountSuspended
		case authnprovidercm.ErrorCodeTokenRequestRejected:
			m.logger.Debug(ctx, "the identity provider rejected the token request")
			return authUser, nil, &ErrorTokenRequestRejected
		}
		m.logger.Debug(ctx, "authentication failed with client error from provider",
			log.String("errorDescription", svcErr.ErrorDescription.DefaultValue))
		return authUser, nil, &ErrorAuthenticationFailed
	}
	if svcErr := m.checkSubjectAllowed(ctx, authResult.EntityReference); svcErr != nil {
		return authUser, nil, svcErr
	}

	authUser, svcErr = m.updateAuthUser(ctx, authResult, authUser, selectedProviderName)
	if svcErr != nil {
		return authUser, nil, svcErr
	}

	values, svcErr := m.settleFederatedSync(ctx, credentials, metadata, authResult, &authUser,
		selectedProviderName)
	if svcErr != nil {
		return authUser, nil, svcErr
	}
	if values != nil {
		return authUser, withSessionValues(authResult.AuthenticatedClaims, values), nil
	}
	return authUser, authResult.AuthenticatedClaims, nil
}

// settleFederatedSync syncs the federated sign-in the provider just verified to the one account holding its
// link, unless the caller defers it, or runs the deferred sync of the identity pending on any provider in
// authUser when an authentication by entity ID signs in the account holding its link. A synced identity is
// cleared from the provider state that held it. It returns what the sign-in keeps to the session, or nil
// when nothing was synced.
func (m *authnProviderManager) settleFederatedSync(ctx context.Context, credentials map[string]interface{},
	metadata *providers.AuthnMetadata, authResult *providers.AuthnResult, authUser *providers.AuthUser,
	providerName string) (*authnprovidercm.SessionValues, *tidcommon.ServiceError) {
	owner, identity := providerName, authResult.FederatedIdentity
	created := false
	if identity != nil {
		if metadata != nil && metadata.DeferSync {
			return nil, nil
		}
	} else if _, provisioned := credentials[authnprovidercm.CredentialTypeProvisionedEntityID]; provisioned {
		owner, identity = findPendingIdentity(*authUser)
		created = metadata != nil && metadata.Created
	}
	if identity == nil || authResult.EntityReference == nil || m.federatedSync == nil {
		return nil, nil
	}

	values, synced, svcErr := m.federatedSync.SyncAccount(ctx, *authResult.EntityReference, identity, created)
	if svcErr != nil {
		if svcErr.Type == tidcommon.ClientErrorType {
			return nil, &ErrorFederatedSyncFailed
		}
		return nil, &tidcommon.InternalServerError
	}
	if !synced {
		return nil, nil
	}
	state, _ := authUser.StateFor(owner)
	state.PendingIdentity = nil
	authUser.SetStateFor(owner, state)
	return values, nil
}

// GetEntityReference resolves a single entity reference across all providers
// in the AuthUser. Each provider's pending entity-reference token is resolved
// through that provider; the resolved references must agree or the call fails.
func (m *authnProviderManager) GetEntityReference(ctx context.Context, authUser providers.AuthUser) (
	providers.AuthUser, *providers.EntityReference, *tidcommon.ServiceError) {
	if !authUser.IsAuthenticated() {
		m.logger.Error(ctx, "GetEntityReference called with unauthenticated authUser")
		return authUser, nil, &tidcommon.InternalServerError
	}

	var entityRef *providers.EntityReference
	seen := false

	for _, name := range authUser.ProviderNames() {
		state, _ := authUser.StateFor(name)
		var providerEntityRef *providers.EntityReference
		if state.EntityReferenceToken == nil {
			providerEntityRef = state.EntityReference
		} else {
			p, ok := m.authnProviders[name]
			if !ok || p == nil {
				m.logger.Error(ctx, "no provider registered for authUser state entry",
					log.String("providerName", name))
				return authUser, nil, &tidcommon.InternalServerError
			}
			resolved, err := p.GetEntityReference(ctx, state.EntityReferenceToken)
			if err != nil {
				if err.Type == tidcommon.ServerErrorType {
					m.logger.Error(ctx, "provider returned server error while fetching entity reference",
						log.String("error", err.ErrorDescription.DefaultValue))
					return authUser, nil, &tidcommon.InternalServerError
				}
				switch err.Code {
				case authnprovidercm.ErrorCodeUserNotFound:
					m.logger.Debug(ctx, "entity reference resolution failed: user not found",
						log.String("errorDescription", err.ErrorDescription.DefaultValue))
					return authUser, nil, &ErrorUserNotFound
				case authnprovidercm.ErrorCodeAmbiguousUser:
					m.logger.Debug(ctx, "entity reference resolution failed: ambiguous user",
						log.String("errorDescription", err.ErrorDescription.DefaultValue))
					return authUser, nil, &ErrorAmbiguousUser
				default:
					return authUser, nil, tidcommon.CustomServiceError(
						ErrorGetEntityReferenceClientError,
						tidcommon.I18nMessage{
							Key:          "error.authnmgrservice.get_entity_reference_client_error_description",
							DefaultValue: err.ErrorDescription.DefaultValue,
						})
				}
			}
			providerEntityRef = resolved
			state.EntityReference = resolved
			state.EntityReferenceToken = nil
			authUser.SetStateFor(name, state)
		}
		if seen && !isEntityRefsEqual(entityRef, providerEntityRef) {
			m.logger.Debug(ctx,
				"entity reference resolution failed: multiple providers returned different entity references")
			return authUser, nil, &tidcommon.InternalServerError
		}
		entityRef = providerEntityRef
		seen = true
	}

	if svcErr := m.checkSubjectAllowed(ctx, entityRef); svcErr != nil {
		return authUser, nil, svcErr
	}

	return authUser, entityRef, nil
}

// checkSubjectAllowed rejects a resolved subject whose category and type the application/ agent driving the
// current authentication does not accept, or that is not the one subject it requires. A nil reference means
// the subject is not resolved yet (the provider returned an entity reference token for an entity it has not
// provisioned), and the check applies once GetEntityReference resolves it.
func (m *authnProviderManager) checkSubjectAllowed(
	ctx context.Context, entityRef *providers.EntityReference) *tidcommon.ServiceError {
	if authnprovidercm.SubjectAllowed(ctx, entityRef) {
		return nil
	}
	m.logger.Debug(ctx, "resolved subject is not allowed for the application",
		log.MaskedString(log.LoggerKeyEntityID, entityRef.EntityID),
		log.String("entityCategory", entityRef.EntityCategory),
		log.String("entityType", entityRef.EntityType))
	return &ErrorSubjectNotAllowed
}

// ResolveLinkCandidates returns the entities the pending identity's
// account-linking attributes name, with the values they matched on, or nil when the AuthUser
// carries no pending identity or nothing matches it. A match is not a proof of
// ownership, so the AuthUser is left unchanged.
func (m *authnProviderManager) ResolveLinkCandidates(ctx context.Context,
	authUser providers.AuthUser) (*providers.LinkCandidates, *tidcommon.ServiceError) {
	for _, name := range authUser.ProviderNames() {
		state, _ := authUser.StateFor(name)
		filters := accountLinkingFilters(state.EntityReferenceToken)
		if len(filters) == 0 {
			continue
		}
		p, ok := m.authnProviders[name]
		if !ok || p == nil {
			m.logger.Error(ctx, "no provider registered for authUser state entry",
				log.String("providerName", name))
			return nil, &tidcommon.InternalServerError
		}
		return m.matchAccountLinkingFilters(ctx, p, filters)
	}
	return nil, nil
}

// GetUserAvailableAttributes returns the merged attributes available across
// every provider's state in the AuthUser, loading each provider's pending attribute token first.
func (m *authnProviderManager) GetUserAvailableAttributes(ctx context.Context,
	authUser providers.AuthUser) (*providers.AttributesResponse, *tidcommon.ServiceError) {
	_, available, svcErr := m.GetUserAttributes(ctx, nil, nil, authUser)
	return available, svcErr
}

// GetUserAttributes resolves and merges attributes across every provider in
// the AuthUser. Each provider's pending attribute token is fetched through
// that provider; already-resolved attributes pass through unchanged.
func (m *authnProviderManager) GetUserAttributes(ctx context.Context,
	requestedAttributes *providers.RequestedAttributes,
	metadata *providers.GetAttributesMetadata,
	authUser providers.AuthUser) (providers.AuthUser, *providers.AttributesResponse, *tidcommon.ServiceError) {
	if !authUser.IsAuthenticated() {
		m.logger.Error(ctx, "GetUserAttributes called with unauthenticated authUser")
		return authUser, nil, &tidcommon.InternalServerError
	}

	attributes := newAttributesResponse()
	for _, name := range authUser.ProviderNames() {
		state, _ := authUser.StateFor(name)
		if state.AttributeToken == nil {
			mergeAttributes(attributes, state.Attributes)
			continue
		}
		p, ok := m.authnProviders[name]
		if !ok || p == nil {
			m.logger.Error(ctx, "no provider registered for authUser state entry",
				log.String("providerName", name))
			return authUser, nil, &tidcommon.InternalServerError
		}
		fetched, err := p.GetAttributes(ctx, state.AttributeToken, requestedAttributes, metadata)
		if err != nil {
			if err.Type == tidcommon.ServerErrorType {
				m.logger.Error(ctx, "provider returned server error while fetching attributes",
					log.String("error", err.ErrorDescription.DefaultValue))
				return authUser, nil, &tidcommon.InternalServerError
			}
			return authUser, nil, tidcommon.CustomServiceError(ErrorGetAttributesClientError, tidcommon.I18nMessage{
				Key:          "error.authnprovider.get_attributes_client_error_description",
				DefaultValue: err.ErrorDescription.DefaultValue,
			})
		}
		mergeAttributes(attributes, fetched)
		state.Attributes = fetched
		state.AttributeToken = nil
		authUser.SetStateFor(name, state)
	}
	return authUser, attributes, nil
}

// InitiateEnrollment routes an enrollment-initiation request to the provider that handles the given credential type.
func (m *authnProviderManager) InitiateEnrollment(ctx context.Context, credentialType string,
	initData any, metadata *providers.AuthnMetadata) (any, *tidcommon.ServiceError) {
	_, selectedProvider, svcErr := m.selectProvider(ctx, []string{credentialType})
	if svcErr != nil {
		return nil, svcErr
	}
	result, svcErr := selectedProvider.InitiateEnrollment(ctx, credentialType, initData, metadata)
	if stated := statedHold(svcErr); stated != nil {
		m.logger.Debug(ctx, "enrollment initiation refused by a suspension", log.String("errorCode", stated.Code))
		return nil, stated
	}
	return result, svcErr
}

// Enroll routes a credential to the matching provider to complete enrollment and merges
// the provider's result into the AuthUser under the provider's name.
func (m *authnProviderManager) Enroll(ctx context.Context, identifiers, credentials map[string]interface{},
	requestedAttributes *providers.RequestedAttributes,
	metadata *providers.AuthnMetadata,
	authUser providers.AuthUser) (providers.AuthUser, providers.AuthenticatedClaims, *tidcommon.ServiceError) {
	var stored *providers.AuthnResult
	authUser, claims, svcErr := m.enroll(ctx, identifiers, credentials, metadata, authUser, &stored)
	m.publishEnrollment(ctx, credentials, stored, svcErr)
	return authUser, claims, svcErr
}

// enroll completes the enrollment without publishing its audit event, and sets stored to the provider's
// result once the provider has stored the credential.
func (m *authnProviderManager) enroll(ctx context.Context, identifiers, credentials map[string]interface{},
	metadata *providers.AuthnMetadata, authUser providers.AuthUser, stored **providers.AuthnResult) (
	providers.AuthUser, providers.AuthenticatedClaims, *tidcommon.ServiceError) {
	selectedProviderName, selectedProvider, svcErr := m.selectProvider(ctx, slices.Sorted(maps.Keys(credentials)))
	if svcErr != nil {
		return authUser, nil, svcErr
	}

	authResult, svcErr := selectedProvider.Enroll(ctx, identifiers, credentials, metadata)
	if svcErr != nil {
		if svcErr.Type == tidcommon.ServerErrorType {
			m.logger.Error(ctx, "provider returned server error during enrollment",
				log.String("error", svcErr.ErrorDescription.DefaultValue))
			return authUser, nil, &tidcommon.InternalServerError
		}
		if stated := statedHold(svcErr); stated != nil {
			m.logger.Debug(ctx, "enrollment refused by a suspension", log.String("errorCode", stated.Code))
			return authUser, nil, stated
		}
		switch svcErr.Code {
		case authnprovidercm.ErrorCodeUserNotFound:
			m.logger.Debug(ctx, "enrollment failed with user not found error from provider",
				log.String("errorDescription", svcErr.ErrorDescription.DefaultValue))
			return authUser, nil, &ErrorUserNotFound
		case authnprovidercm.ErrorCodeInvalidRequest:
			m.logger.Debug(ctx, "enrollment failed with invalid request error from provider",
				log.String("errorDescription", svcErr.ErrorDescription.DefaultValue))
			return authUser, nil, &ErrorInvalidRequest
		default:
			m.logger.Debug(ctx, "enrollment failed with client error from provider",
				log.String("errorDescription", svcErr.ErrorDescription.DefaultValue))
			return authUser, nil, &ErrorEnrollmentFailed
		}
	}
	*stored = authResult
	if svcErr := m.checkSubjectAllowed(ctx, authResult.EntityReference); svcErr != nil {
		return authUser, nil, svcErr
	}

	authUser, svcErr = m.updateAuthUser(ctx, authResult, authUser, selectedProviderName)
	if svcErr != nil {
		return authUser, nil, svcErr
	}

	return authUser, authResult.AuthenticatedClaims, nil
}

// publishEnrollment publishes the audit event of an attempt to enroll a credential. A credential the
// provider stored is recorded as enrolled even when the call then fails, since the credential stays.
// The actor is set here rather than read from the request, since the enrollment endpoints are public: it
// is the enrolled user once a credential is stored, and anonymous otherwise. A request that names one credential
// type records it, as a credential removal does.
func (m *authnProviderManager) publishEnrollment(ctx context.Context, credentials map[string]interface{},
	stored *providers.AuthnResult, svcErr *tidcommon.ServiceError) {
	target := audit.Ref{Type: audit.TargetTypeUser}
	actor := audit.Actor{Type: audit.ActorTypeAnonymous}
	if stored != nil {
		svcErr = nil
		if stored.EntityReference != nil {
			target.ID = stored.EntityReference.EntityID
			actor = audit.Actor{Type: audit.ActorTypeUser, ID: target.ID}
		}
	}
	payload := audit.ChangePayload(ctx, target, audit.ActionEnroll, svcErr)
	if svcErr != nil && svcErr.Code == ErrorAccountSuspended.Code {
		payload = audit.NewPayload(ctx, target, audit.ActionEnroll, audit.OutcomeDenied(auditReasonAccountSuspended))
	}
	if len(credentials) == 1 {
		for credentialType := range credentials {
			payload = payload.WithDetails(map[string]string{audit.DetailCredentialType: credentialType})
		}
	}
	eventbus.TryPublish(ctx, m.bus,
		eventbus.NewEvent(ctx, audit.EventUserCredentialEnroll).With(payload.WithActor(actor)))
}

// LinkAccount records a linked account against the user this AuthUser names, on the provider
// that authenticated them.
func (m *authnProviderManager) LinkAccount(ctx context.Context, authUser providers.AuthUser,
	idpID, sub string) *tidcommon.ServiceError {
	if idpID == "" || sub == "" {
		m.logger.Debug(ctx, "link requested without a connection id or subject")
		return &ErrorInvalidRequest
	}

	providerName, ok := m.linkTargetProvider(authUser)
	if !ok {
		m.logger.Debug(ctx, "link requested but the authUser carries no provider state")
		return &ErrorAuthenticationFailed
	}

	selectedProvider, ok := m.authnProviders[providerName]
	if !ok || selectedProvider == nil {
		m.logger.Error(ctx, "authUser state names a provider that is not registered",
			log.String("providerName", providerName))
		return &tidcommon.InternalServerError
	}

	state, _ := authUser.StateFor(providerName)
	token := state.EntityReferenceToken
	if token == nil {
		// GetEntityReference replaces a resolved token with the reference itself.
		if state.EntityReference == nil || state.EntityReference.EntityID == "" {
			m.logger.Debug(ctx, "link requested but the provider state names no entity")
			return &ErrorInvalidRequest
		}
		token = map[string]interface{}{authnprovidercm.UserAttributeUserID: state.EntityReference.EntityID}
	}

	svcErr := selectedProvider.StoreAccountLink(ctx, token, idpID, sub)
	if svcErr == nil {
		m.publishLink(ctx, state.EntityReference, idpID, nil)
		return nil
	}
	if svcErr.Type == tidcommon.ServerErrorType {
		m.logger.Error(ctx, "provider returned server error while linking an account",
			log.String("error", svcErr.ErrorDescription.DefaultValue))
		m.publishLink(ctx, state.EntityReference, idpID, &tidcommon.InternalServerError)
		return &tidcommon.InternalServerError
	}
	if svcErr.Code == authnprovidercm.ErrorCodeNotImplemented {
		// The provider does not store account links. There is nothing to record, and failing the
		// sign-in over it would break every sign-in through that provider that needs a link.
		m.logger.Debug(ctx, "provider does not store account links",
			log.String("providerName", providerName))
		return nil
	}
	m.logger.Debug(ctx, "provider rejected the account link",
		log.String("errorDescription", svcErr.ErrorDescription.DefaultValue))
	m.publishLink(ctx, state.EntityReference, idpID, &ErrorLinkAccountFailed)
	return &ErrorLinkAccountFailed
}

// publishLink publishes the audit event of a link the provider was asked to store. It names the
// connection, never the subject at that connection. The actor is the account the link is written to,
// which proved its credentials in the flow: the flow endpoints are public, so the request never decides it.
func (m *authnProviderManager) publishLink(ctx context.Context, entityRef *providers.EntityReference,
	idpID string, svcErr *tidcommon.ServiceError) {
	target := audit.Ref{Type: audit.TargetTypeUser}
	actor := audit.Actor{Type: audit.ActorTypeAnonymous}
	if entityRef != nil {
		target.ID = entityRef.EntityID
		actor = audit.Actor{Type: audit.ActorTypeUser, ID: entityRef.EntityID}
	}
	payload := audit.ChangePayload(ctx, target, audit.ActionUpdate, svcErr).
		WithDetails(map[string]string{audit.DetailConnectionID: idpID}).WithActor(actor)
	eventbus.TryPublish(ctx, m.bus, eventbus.NewEvent(ctx, audit.EventUserLinkedAccountCreate).With(payload))
}

// linkTargetProvider picks the provider that should store an account link. With one provider in
// the AuthUser it is that one. With several, which happens once a password authentication follows
// the first, it is whichever provider claimed the credential the linked identity signed in with.
func (m *authnProviderManager) linkTargetProvider(authUser providers.AuthUser) (string, bool) {
	names := authUser.ProviderNames()
	switch len(names) {
	case 0:
		return "", false
	case 1:
		return names[0], true
	}

	linkOwner, ok := m.credToProviderMapping[authnprovidercm.CredentialTypeFederated]
	if !ok {
		linkOwner, ok = m.credToProviderMapping[authnprovidercm.CredentialTypeOpenID4VP]
	}
	if !ok {
		linkOwner = defaultProviderName
	}
	if _, present := authUser.StateFor(linkOwner); present {
		return linkOwner, true
	}
	return names[0], true
}

// matchAccountLinkingFilters resolves each account-linking filter through the provider and returns
// the entities they name, with the attribute values that matched.
func (m *authnProviderManager) matchAccountLinkingFilters(ctx context.Context,
	p providers.AuthnProviderInterface, filters []map[string]interface{},
) (*providers.LinkCandidates, *tidcommon.ServiceError) {
	// Saving a connection rejects a configuration this large, so only one that skipped that
	// validation reaches here.
	if len(filters) > authnprovidercm.MaxAccountLinkingFilters {
		m.logger.Error(ctx, "account linking attributes combine into more lookups than allowed",
			log.Int("filterCount", len(filters)))
		return nil, &tidcommon.InternalServerError
	}

	var candidates *providers.LinkCandidates
	for _, filter := range filters {
		// A filter carries no link keys, so the provider resolves it the way it resolves any
		// other attribute token: as a lookup on indexed attributes.
		refs, svcErr := m.matchAccountLinkingFilter(ctx, p, filter)
		if svcErr != nil {
			return nil, svcErr
		}
		if len(refs) == 0 {
			continue
		}

		if candidates == nil {
			candidates = &providers.LinkCandidates{MatchedAttributes: map[string]string{}}
		}
		for _, ref := range refs {
			if !slices.Contains(candidates.EntityIDs, ref.EntityID) {
				candidates.EntityIDs = append(candidates.EntityIDs, ref.EntityID)
			}
			if ref.EntityType != "" && !slices.Contains(candidates.EntityTypes, ref.EntityType) {
				candidates.EntityTypes = append(candidates.EntityTypes, ref.EntityType)
			}
		}
		// Later filters only add candidates, so the remaining lookups cannot bring the count back.
		if len(candidates.EntityIDs) > maxLinkingCandidates {
			m.logger.Debug(ctx, "account linking attributes match too many users",
				log.Int("candidateCount", len(candidates.EntityIDs)))
			return nil, &ErrorAmbiguousUser
		}
		for attr, value := range filter {
			candidates.MatchedAttributes[attr] = systemutils.ConvertInterfaceValueToString(value)
		}
	}
	if candidates == nil {
		m.logger.Debug(ctx, "no user matches the account linking attributes")
		return nil, nil
	}
	slices.Sort(candidates.EntityIDs)
	return candidates, nil
}

// matchAccountLinkingFilter returns the entities one account-linking filter names. The provider
// resolves the filter as it resolves any lookup, and only an ambiguous answer is listed through
// the provider's search, which leaves a lookup that names one entity or none exactly as it was.
func (m *authnProviderManager) matchAccountLinkingFilter(ctx context.Context,
	p providers.AuthnProviderInterface, filter map[string]interface{},
) ([]providers.EntityReference, *tidcommon.ServiceError) {
	ref, svcErr := p.GetEntityReference(ctx, filter)
	if svcErr == nil {
		if ref == nil || ref.EntityID == "" {
			return nil, nil
		}
		return []providers.EntityReference{*ref}, nil
	}
	if svcErr.Type == tidcommon.ServerErrorType {
		m.logger.Error(ctx, "provider returned server error while matching account linking attributes",
			log.String("error", svcErr.ErrorDescription.DefaultValue))
		return nil, &tidcommon.InternalServerError
	}
	switch svcErr.Code {
	case authnprovidercm.ErrorCodeUserNotFound:
		return nil, nil
	case authnprovidercm.ErrorCodeAmbiguousUser:
		return m.listAmbiguousMatch(ctx, p, filter)
	default:
		m.logger.Error(ctx, "provider rejected the account linking attribute lookup",
			log.String("errorCode", svcErr.Code),
			log.String("errorDescription", svcErr.ErrorDescription.DefaultValue))
		return nil, &tidcommon.InternalServerError
	}
}

// listAmbiguousMatch lists the entities a lookup the provider found ambiguous matches. A provider
// that cannot list them, or a search that does not find several, leaves nothing to verify against,
// and the lookup fails closed.
func (m *authnProviderManager) listAmbiguousMatch(ctx context.Context,
	p providers.AuthnProviderInterface, filter map[string]interface{},
) ([]providers.EntityReference, *tidcommon.ServiceError) {
	refs, svcErr := p.SearchEntityReferences(ctx, filter)
	if svcErr != nil && svcErr.Code == authnprovidercm.ErrorCodeNotImplemented {
		m.logger.Debug(ctx, "an account linking attribute matches more than one user")
		return nil, &ErrorAmbiguousUser
	}
	if svcErr != nil {
		m.logger.Error(ctx, "provider failed to list the users an account linking attribute matches",
			log.String("errorCode", svcErr.Code))
		return nil, &tidcommon.InternalServerError
	}
	listed := make([]providers.EntityReference, 0, len(refs))
	for _, ref := range refs {
		if ref.EntityID != "" {
			listed = append(listed, ref)
		}
	}
	if len(listed) < 2 {
		m.logger.Debug(ctx, "an ambiguous account linking attribute did not list several users",
			log.Int("candidateCount", len(listed)))
		return nil, &ErrorAmbiguousUser
	}
	return listed, nil
}

// accountLinkingFilters returns the account-linking filters carried by an unresolved
// token, or nil when it carries none. A token decoded from JSON holds them as []interface{}.
func accountLinkingFilters(entityReferenceToken any) []map[string]interface{} {
	if !authnprovidercm.IsFederatedToken(entityReferenceToken) {
		return nil
	}
	token, _ := entityReferenceToken.(map[string]interface{})

	switch raw := token[authnprovidercm.AccountLinkingFiltersKey].(type) {
	case []map[string]interface{}:
		return raw
	case []interface{}:
		filters := make([]map[string]interface{}, 0, len(raw))
		for _, entry := range raw {
			if filter, ok := entry.(map[string]interface{}); ok && len(filter) > 0 {
				filters = append(filters, filter)
			}
		}
		return filters
	default:
		return nil
	}
}

// updateAuthUser records a provider's authentication or enrollment result in the AuthUser
// under the selected provider's name. A federated sign-in the provider verified becomes the provider's
// pending identity; otherwise the provider keeps the one it had.
func (m *authnProviderManager) updateAuthUser(ctx context.Context, authResult *providers.AuthnResult,
	authUser providers.AuthUser, selectedProviderName string) (providers.AuthUser, *tidcommon.ServiceError) {
	if (authResult.AttributeToken == nil && authResult.Attributes == nil) ||
		(authResult.EntityReferenceToken == nil && authResult.EntityReference == nil) {
		m.logger.Error(ctx, "provider result is missing a required entity reference or attribute value")
		return authUser, &tidcommon.InternalServerError
	}

	state := providers.AuthState{PendingIdentity: authResult.FederatedIdentity}
	if previous, ok := authUser.StateFor(selectedProviderName); ok && state.PendingIdentity == nil {
		state.PendingIdentity = previous.PendingIdentity
	}
	if authResult.EntityReferenceToken != nil {
		state.EntityReferenceToken = authResult.EntityReferenceToken
	} else {
		state.EntityReference = authResult.EntityReference
	}
	if authResult.AttributeToken != nil {
		state.AttributeToken = authResult.AttributeToken
	} else {
		state.Attributes = authResult.Attributes
	}
	authUser.SetStateFor(selectedProviderName, state)
	return authUser, nil
}

// selectProvider resolves the supplied credential keys to a single provider. The request is valid as long
// as every key resolves to the same provider; keys that fan out to different providers are ambiguous
// and treated as an internal fault. At least one key must be supplied.
func (m *authnProviderManager) selectProvider(ctx context.Context, credentialTypes []string) (
	string, providers.AuthnProviderInterface, *tidcommon.ServiceError) {
	if len(credentialTypes) == 0 {
		m.logger.Error(ctx, "no credential keys supplied; cannot select a provider")
		return "", nil, &tidcommon.InternalServerError
	}

	selectedProviderName := ""
	for i, credentialType := range credentialTypes {
		providerName, ok := m.credToProviderMapping[credentialType]
		if !ok {
			// Credentials not claimed by a custom provider fall through to the default provider.
			providerName = defaultProviderName
		}
		if i == 0 {
			selectedProviderName = providerName
		} else if providerName != selectedProviderName {
			m.logger.Error(ctx, "credential keys map to multiple providers; rejecting ambiguous request",
				log.Any("credentialKeys", credentialTypes))
			return "", nil, &tidcommon.InternalServerError
		}
	}

	selectedProvider, ok := m.authnProviders[selectedProviderName]
	if !ok || selectedProvider == nil {
		m.logger.Error(ctx, "credential key mapped to a provider that is not registered",
			log.String("providerName", selectedProviderName))
		return "", nil, &tidcommon.InternalServerError
	}
	return selectedProviderName, selectedProvider, nil
}

func newAttributesResponse() *providers.AttributesResponse {
	return &providers.AttributesResponse{
		Attributes:    map[string]*providers.AttributeResponse{},
		Verifications: map[string]*providers.VerificationResponse{},
	}
}

func mergeAttributes(dst, src *providers.AttributesResponse) {
	if src == nil {
		return
	}
	for k, v := range src.Attributes {
		dst.Attributes[k] = v
	}
	for k, v := range src.Verifications {
		dst.Verifications[k] = v
	}
}

func isEntityRefsEqual(ref1, ref2 *providers.EntityReference) bool {
	if ref1 == nil && ref2 == nil {
		return true
	}
	if ref1 == nil || ref2 == nil {
		return false
	}
	if ref1.EntityID != ref2.EntityID {
		return false
	}
	if ref1.EntityType != ref2.EntityType {
		return false
	}
	if ref1.OUID != ref2.OUID {
		return false
	}
	// EntityCategory is intentionally excluded — it's optional and may be missing.
	return true
}

// statedHold maps a provider's suspension code to this package's error, or returns nil for any other
// error. Only a suspension is stated on enrolment.
func statedHold(svcErr *tidcommon.ServiceError) *tidcommon.ServiceError {
	if svcErr == nil || svcErr.Type != tidcommon.ClientErrorType ||
		svcErr.Code != authnprovidercm.ErrorCodeAccountSuspended {
		return nil
	}
	return &ErrorAccountSuspended
}
