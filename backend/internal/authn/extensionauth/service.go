// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package extensionauth implements the authentication service for an identity an organization's own
// service verified through an authentication endpoint or Identity Provider (Custom) connection.
package extensionauth

import (
	"context"
	"slices"
	"strconv"
	"strings"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/thunder-id/thunderid/internal/authn/common"
	authnoauth "github.com/thunder-id/thunderid/internal/authn/oauth"
	"github.com/thunder-id/thunderid/internal/connection/httpconnection"
	"github.com/thunder-id/thunderid/internal/idp"
	"github.com/thunder-id/thunderid/internal/system/log"
)

// FederationConnectionProvider resolves an Identity Provider (Custom) connection for an outbound call.
type FederationConnectionProvider interface {
	// GetResolvedFederationConnection returns both endpoints of the connection ready to call, or the HTTP
	// connection's not found error when it does not exist or is of another type.
	GetResolvedFederationConnection(ctx context.Context, id string) (*ResolvedFederationConnection,
		*tidcommon.ServiceError)
}

// ExtensionAuthnServiceInterface defines the contract for authenticating an identity an organization's service
// verified. It also resolves the connection's endpoints, so the extension executors read everything about the
// connection through one service.
type ExtensionAuthnServiceInterface interface {
	httpconnection.HTTPConnectionProvider
	FederationConnectionProvider
	Authenticate(ctx context.Context, credential *common.ExtensionVerifiedCredential) (
		*common.AuthnResult, *tidcommon.ServiceError)
}

// extensionAuthnService is the default implementation of ExtensionAuthnServiceInterface.
type extensionAuthnService struct {
	idpService providers.IDPProvider
	logger     *log.Logger
}

var _ ExtensionAuthnServiceInterface = (*extensionAuthnService)(nil)

// newExtensionAuthnService creates the extension authentication service.
func newExtensionAuthnService(idpService providers.IDPProvider) ExtensionAuthnServiceInterface {
	return &extensionAuthnService{
		idpService: idpService,
		logger:     log.GetLogger().With(log.String(log.LoggerKeyComponentName, "ExtensionAuthnService")),
	}
}

// GetResolvedConnection returns the connection's endpoint ready to call: its URL, its timeout and the
// authorization header of its credential. It answers with the HTTP connection's not found error, since the
// executor treats a missing connection the same way for either kind.
func (s *extensionAuthnService) GetResolvedConnection(ctx context.Context, id string) (
	*httpconnection.ResolvedHTTPConnection, *tidcommon.ServiceError) {
	connection, svcErr := s.getConnection(ctx, id, providers.IDPTypeExtensionAuthentication)
	if svcErr != nil {
		return nil, svcErr
	}
	return s.resolveEndpoint(ctx, connection, idp.PropEndpointURL)
}

// GetResolvedFederationConnection returns the Identity Provider (Custom) connection's two endpoints ready to
// call. The credential is applied to each against its own URL, so the transport guard of the credential holds
// for both.
func (s *extensionAuthnService) GetResolvedFederationConnection(ctx context.Context, id string) (
	*ResolvedFederationConnection, *tidcommon.ServiceError) {
	connection, svcErr := s.getConnection(ctx, id, providers.IDPTypeExtensionFederation)
	if svcErr != nil {
		return nil, svcErr
	}
	initiate, svcErr := s.resolveEndpoint(ctx, connection, idp.PropInitiateURL)
	if svcErr != nil {
		return nil, svcErr
	}
	authenticate, svcErr := s.resolveEndpoint(ctx, connection, idp.PropEndpointURL)
	if svcErr != nil {
		return nil, svcErr
	}
	return &ResolvedFederationConnection{Initiate: initiate, Authenticate: authenticate}, nil
}

// resolveEndpoint returns the endpoint the named URL property holds, with the connection's timeout and the
// authorization header of its credential for that URL.
func (s *extensionAuthnService) resolveEndpoint(ctx context.Context, connection *providers.IDPDTO,
	urlProperty string) (*httpconnection.ResolvedHTTPConnection, *tidcommon.ServiceError) {
	id := connection.ID
	endpoint := strings.TrimSpace(idp.GetPropertyValue(connection.Properties, urlProperty))
	if endpoint == "" {
		s.logger.Error(ctx, "Extension connection has no URL", log.String(log.LoggerKeyIDPID, id))
		return nil, &tidcommon.InternalServerError
	}
	timeoutMS := 0
	if raw := idp.GetPropertyValue(connection.Properties, idp.PropTimeoutMS); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 {
			s.logger.Error(ctx, "Extension connection has an unusable timeout",
				log.String(log.LoggerKeyIDPID, id))
			return nil, &tidcommon.InternalServerError
		}
		timeoutMS = parsed
	}
	resolved, err := httpconnection.ResolveEndpoint(ctx, endpoint, timeoutMS, connection.Properties, nil)
	if err != nil {
		s.logger.Error(ctx, "Failed to prepare the extension connection for a call", log.Error(err),
			log.String(log.LoggerKeyIDPID, id))
		return nil, &tidcommon.InternalServerError
	}
	return resolved, nil
}

// Authenticate builds the authentication result for the identity the service verified. The local user is
// resolved later through the connection's account-linking rules, as it is for any federated sign-in.
func (s *extensionAuthnService) Authenticate(ctx context.Context, credential *common.ExtensionVerifiedCredential) (
	*common.AuthnResult, *tidcommon.ServiceError) {
	if credential == nil || strings.TrimSpace(credential.ConnectionID) == "" {
		return nil, &authnoauth.ErrorEmptyIdpID
	}
	if strings.TrimSpace(credential.Subject) == "" {
		return nil, &common.ErrorSubClaimNotFound
	}
	connection, svcErr := s.getConnection(ctx, credential.ConnectionID, providers.IDPTypeExtensionAuthentication,
		providers.IDPTypeExtensionFederation)
	if svcErr != nil {
		return nil, svcErr
	}
	s.logger.Debug(ctx, "Building the authentication result for the verified identity",
		log.String(log.LoggerKeyIDPID, credential.ConnectionID), log.MaskedString("subject", credential.Subject))
	return common.BuildFederatedAuthResult(withDefaultAccountLinking(connection), credential.Subject,
		credential.Claims), nil
}

// withDefaultAccountLinking returns the connection to build the result from. One that configures no account
// linking matches on username, so the default is part of the linking filters and applies only then: a connection
// whose configured attributes yield no filter matches no one. The stored connection is not changed.
func withDefaultAccountLinking(connection *providers.IDPDTO) *providers.IDPDTO {
	config := connection.AttributeConfiguration
	if config != nil && config.AccountLinking != nil && len(config.AccountLinking.Attributes) > 0 {
		return connection
	}
	withDefault := *connection
	attributeConfig := providers.AttributeConfiguration{}
	if config != nil {
		attributeConfig = *config
	}
	attributeConfig.AccountLinking = &providers.AccountLinking{Attributes: []string{defaultLinkingAttribute}}
	withDefault.AttributeConfiguration = &attributeConfig
	return &withDefault
}

// getConnection loads the connection, which must be of one of the given types. A connection of another type is
// reported as not found, so a connection of one kind cannot be called as the other.
func (s *extensionAuthnService) getConnection(ctx context.Context, id string, types ...providers.IDPType) (
	*providers.IDPDTO, *tidcommon.ServiceError) {
	connection, svcErr := s.idpService.GetIdentityProvider(ctx, id)
	if svcErr != nil {
		if svcErr.Type == tidcommon.ClientErrorType {
			return nil, &httpconnection.ErrorNotFound
		}
		s.logger.Error(ctx, "Failed to retrieve the extension connection",
			log.String(log.LoggerKeyIDPID, id), log.String("errorCode", svcErr.Code))
		return nil, &tidcommon.InternalServerError
	}
	if connection == nil || !slices.Contains(types, connection.Type) {
		return nil, &httpconnection.ErrorNotFound
	}
	return connection, nil
}
