// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"github.com/thunder-id/thunderid/internal/authn/extensionauth"
	"github.com/thunder-id/thunderid/internal/connection/httpconnection"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	httpservice "github.com/thunder-id/thunderid/internal/system/http"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// extensionFederationStartRequest is the body of the call that starts a sign-in at the organization's service.
type extensionFederationStartRequest struct {
	Version     string               `json:"version"`
	Application extensionApplication `json:"application"`
	ExecutionID string               `json:"executionId"`
}

// extensionFederationReturnRequest is the body of the call that authenticates the sign-in once the browser is back.
// The flow execution ID ties it to the start call.
type extensionFederationReturnRequest struct {
	Version     string `json:"version"`
	ExecutionID string `json:"executionId"`
	Code        string `json:"code"`
}

// extensionFederationExecutor signs a user in through an Identity Provider (Custom) connection. The first call
// goes to the connection's initiate URL and the service answers with where to send the browser; when the browser
// returns with a code, the second call goes to the connection's URL and the service answers with the user it
// verified, who is authenticated as the extension authentication executor does.
type extensionFederationExecutor struct {
	*extensionAuthenticationExecutor
	federationProvider extensionauth.FederationConnectionProvider
}

var _ providers.Executor = (*extensionFederationExecutor)(nil)

// newExtensionFederationExecutor creates an extension federation executor.
func newExtensionFederationExecutor(flowFactory core.FlowFactoryInterface,
	federationProvider extensionauth.FederationConnectionProvider, idpService providers.IDPProvider,
	authnProvider providers.AuthnProviderManager, client httpservice.HTTPClientInterface,
	observabilitySvc providers.ObservabilityProvider) *extensionFederationExecutor {
	base := buildExtensionExecutorWithProperties(ExecutorNameExtensionFederation, providers.ExecutorTypeAuthentication,
		[]providers.ExecutorSupportedProperties{
			{Property: common.NodePropertyConnectionID, IsRequired: true},
			{Property: common.NodePropertyAllowAuthenticationWithoutLocalUser},
			{Property: common.NodePropertyAllowRegistrationWithExistingUser},
		}, flowFactory, nil, client, observabilitySvc)
	e := &extensionFederationExecutor{
		extensionAuthenticationExecutor: &extensionAuthenticationExecutor{
			extensionExecutor: base,
			idpService:        idpService,
			authnProvider:     authnProvider,
		},
		federationProvider: federationProvider,
	}
	base.connectionFor = e.resolveEndpoint
	base.requestFor = e.buildFederationRequest
	base.answerAccepted = e.acceptsAnswer
	return e
}

// resolveEndpoint returns the endpoint the call goes to: the connection's initiate URL until the browser
// returns, and its URL after.
func (e *extensionFederationExecutor) resolveEndpoint(ctx *providers.NodeContext, connectionID string,
	returning bool, call *extensionCall) (*httpconnection.ResolvedHTTPConnection, error) {
	if e.federationProvider == nil || e.client == nil {
		return nil, e.unavailable(call)
	}
	connection, svcErr := e.federationProvider.GetResolvedFederationConnection(ctx.Context, connectionID)
	if svcErr != nil {
		return nil, e.resolutionError(connectionID, svcErr, call)
	}
	if returning {
		return connection.Authenticate, nil
	}
	return connection.Initiate, nil
}

// buildFederationRequest builds the body of the call from the flow execution alone: no user input, runtime data
// or user reference leaves the server, only the application's ID, the execution ID and the returned code.
func (e *extensionFederationExecutor) buildFederationRequest(ctx *providers.NodeContext,
	_ common.ExtensionProperties, returnCode string, returning bool) interface{} {
	if returning {
		return extensionFederationReturnRequest{
			Version:     extensionContractVersion,
			ExecutionID: ctx.ExecutionID,
			Code:        returnCode,
		}
	}
	return extensionFederationStartRequest{
		Version:     extensionContractVersion,
		Application: extensionApplication{ID: ctx.Application.ID},
		ExecutionID: ctx.ExecutionID,
	}
}

// acceptsAnswer reports whether the service may answer the call with outcome. Only the call that follows the
// browser's return can sign the user in, and only the call before it can send the browser to the service's page,
// which it must do with a redirect URL.
func (e *extensionFederationExecutor) acceptsAnswer(outcome extensionOutcome, body map[string]interface{},
	returning bool) bool {
	switch outcome {
	case extensionOutcomeSuccess:
		return returning
	case extensionOutcomeIncomplete:
		_, ok := e.browserRedirectURL(body[extensionFieldRedirectURL])
		return ok && !returning
	}
	return true
}
