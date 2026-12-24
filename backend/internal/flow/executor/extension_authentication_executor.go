// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	authncm "github.com/thunder-id/thunderid/internal/authn/common"
	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	"github.com/thunder-id/thunderid/internal/connection/httpconnection"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	httpservice "github.com/thunder-id/thunderid/internal/system/http"
	"github.com/thunder-id/thunderid/internal/system/log"
	systemutils "github.com/thunder-id/thunderid/internal/system/utils"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

const (
	// extensionFieldAuthenticatedUser is the field of the service's SUCCESS answer that names the user it
	// verified. It is a contract field, so it is never stored as data.
	extensionFieldAuthenticatedUser = "authenticatedUser"
	// extensionFieldSubject and extensionFieldAttributes are the fields of authenticatedUser: the subject the
	// service verified, and the attributes it returns for that subject.
	extensionFieldSubject    = "subject"
	extensionFieldAttributes = "attributes"
)

// extensionAuthenticationRequest is the body of the call to the organization's authentication endpoint: the
// application's ID, the user the flow has already resolved, if any, and the step's selected user inputs.
type extensionAuthenticationRequest struct {
	Version     string               `json:"version"`
	Application extensionApplication `json:"application"`
	User        *extensionUser       `json:"user,omitempty"`
	UserInputs  map[string]string    `json:"userInputs"`
}

// extensionUser is the user the flow has already resolved, as sent to the authentication endpoint.
type extensionUser struct {
	ID string `json:"id"`
}

// extensionAuthenticationExecutor extends the extension executor: it calls the organization's service
// through an authentication endpoint connection, and once the service answers SUCCESS with the user it
// verified, it authenticates that identity through the authn provider manager. The service never redirects the
// browser; that is the federation executor's part.
type extensionAuthenticationExecutor struct {
	*extensionExecutor
	idpService    providers.IDPProvider
	authnProvider providers.AuthnProviderManager
}

var _ providers.Executor = (*extensionAuthenticationExecutor)(nil)

// newExtensionAuthenticationExecutor creates an extension authentication executor.
func newExtensionAuthenticationExecutor(flowFactory core.FlowFactoryInterface,
	connectionProvider httpconnection.HTTPConnectionProvider, idpService providers.IDPProvider,
	authnProvider providers.AuthnProviderManager, client httpservice.HTTPClientInterface,
	observabilitySvc providers.ObservabilityProvider) *extensionAuthenticationExecutor {
	base := buildExtensionExecutorWithProperties(ExecutorNameExtensionAuthentication,
		providers.ExecutorTypeAuthentication, []providers.ExecutorSupportedProperties{
			{Property: common.NodePropertyConnectionID, IsRequired: true},
			{Property: common.NodePropertyInputKeys},
			{Property: common.NodePropertyResponseKeys},
			{Property: common.NodePropertyMaxAttempts},
			{Property: common.NodePropertyAllowAuthenticationWithoutLocalUser},
			{Property: common.NodePropertyAllowRegistrationWithExistingUser},
		}, flowFactory, connectionProvider, client, observabilitySvc)
	e := &extensionAuthenticationExecutor{
		extensionExecutor: base,
		idpService:        idpService,
		authnProvider:     authnProvider,
	}
	base.requestFor = e.buildAuthenticationRequest
	base.answerAccepted = e.acceptsAuthenticationAnswer
	return e
}

// buildAuthenticationRequest builds the body of the call: the application's ID, the user the flow has already
// resolved, which is how a second factor differs from a first, and the user inputs the step selects.
func (e *extensionAuthenticationExecutor) buildAuthenticationRequest(ctx *providers.NodeContext,
	props common.ExtensionProperties, _ string, _ bool) interface{} {
	request := extensionAuthenticationRequest{
		Version:     extensionContractVersion,
		Application: extensionApplication{ID: ctx.Application.ID},
		UserInputs:  e.selectPresent(ctx.UserInputs, props.InputKeys),
	}
	if userID := ctx.RuntimeData[userAttributeUserID]; userID != "" {
		request.User = &extensionUser{ID: userID}
	}
	return request
}

// acceptsAuthenticationAnswer reports whether the service may answer with outcome. An INCOMPLETE answer asks
// the user to try again, so one that names a redirect URL breaks the contract.
func (e *extensionAuthenticationExecutor) acceptsAuthenticationAnswer(outcome extensionOutcome,
	body map[string]interface{}, _ bool) bool {
	if outcome != extensionOutcomeIncomplete {
		return true
	}
	redirectURL := body[extensionFieldRedirectURL]
	return redirectURL == nil || redirectURL == ""
}

// Execute makes the extension call. While the service asks for input or fails, the answer is the
// extension executor's own; once it answers SUCCESS it authenticates the user it verified.
func (e *extensionAuthenticationExecutor) Execute(ctx *providers.NodeContext) (*providers.ExecutorResponse, error) {
	execResp, body, err := e.run(ctx)
	if err != nil || execResp == nil || execResp.Status != providers.ExecComplete {
		return execResp, err
	}
	// The identity is consumed here and not left in the step's stored answer.
	delete(execResp.RuntimeData, common.ExtensionNamespace(ctx.CurrentNodeID)+extensionFieldAuthenticatedUser)
	execResp.AuthUser = ctx.AuthUser
	return e.authenticate(ctx, execResp, body)
}

// authenticate signs in the identity the service verified, in the way a federated sign-in does: the
// connection's mapping and account-linking rules build the result, and the local user, if there is one, is
// resolved from it.
func (e *extensionAuthenticationExecutor) authenticate(ctx *providers.NodeContext,
	execResp *providers.ExecutorResponse, body map[string]interface{}) (*providers.ExecutorResponse, error) {
	logger := e.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))
	props, invalidProperty := common.ParseExtensionProperties(ctx.NodeProperties)
	if invalidProperty != "" {
		return nil, fmt.Errorf("extension authentication step property %s has an unusable value", invalidProperty)
	}
	subject, claims, ok := e.verifiedIdentity(body)
	if !ok {
		logger.Debug(ctx.Context, "The service answered SUCCESS without a verified user",
			log.String("connectionID", props.ConnectionID), log.String("nodeID", ctx.CurrentNodeID))
		execResp.Status = providers.ExecFailure
		execResp.Error = &ErrUserNotAuthenticated
		return execResp, nil
	}

	logger.Debug(ctx.Context, "Authenticating the identity the service verified",
		log.String("connectionID", props.ConnectionID), log.String("nodeID", ctx.CurrentNodeID),
		log.MaskedString("subject", subject), log.Any("attributeNames", slices.Sorted(maps.Keys(claims))),
		log.Bool("alreadySignedIn", execResp.AuthUser.IsAuthenticated()))

	signedIn := execResp.AuthUser
	signedInUserID := ""
	existingAttributes := make(map[string]interface{})
	if execResp.AuthUser.IsAuthenticated() {
		userID, idErr := e.entityIDOf(ctx.Context, execResp.AuthUser)
		if idErr != nil {
			return nil, idErr
		}
		signedInUserID = userID
		metadata := core.BuildGetAttributesMetadata(ctx)
		authUser, attributes, err := e.authnProvider.GetUserAttributes(ctx.Context, nil, metadata, execResp.AuthUser)
		if err != nil {
			logger.Warn(ctx.Context,
				"Failed to fetch user attributes for authenticated user, proceeding without attributes")
		} else {
			execResp.AuthUser = authUser
			for key, value := range attributes.Attributes {
				if value != nil {
					existingAttributes[key] = value.Value
				}
			}
		}
	}

	credentials := map[string]interface{}{
		authnprovidercm.CredentialTypeExtensionVerifiedEntityID: &authncm.ExtensionVerifiedCredential{
			ConnectionID: props.ConnectionID,
			Subject:      subject,
			Claims:       claims,
		},
	}
	// The provider records the identity in the user it is given. A detached copy keeps a refused identity out of the
	// signed-in user, whose copies share their state.
	authUser, federatedAttributes, svcErr := e.authnProvider.AuthenticateUser(
		ctx.Context, nil, credentials, nil, federatedSignInMetadata(ctx), detachedAuthUser(execResp.AuthUser))
	if svcErr != nil {
		if svcErr.Type == tidcommon.ClientErrorType {
			logger.Debug(ctx.Context, "The identity the service verified was refused",
				log.String("connectionID", props.ConnectionID), log.String("errorCode", svcErr.Code))
			execResp.Status = providers.ExecFailure
			execResp.Error = cmp.Or(statedHold(svcErr), svcErr)
			return execResp, nil
		}
		return nil, fmt.Errorf("extension authentication failed: %s", svcErr.Code)
	}
	if signedIn.IsAuthenticated() {
		resolvedUserID := ""
		if authUser.IsAuthenticated() {
			userID, idErr := e.entityIDOf(ctx.Context, authUser)
			if idErr != nil {
				return nil, idErr
			}
			resolvedUserID = userID
		}
		// A step after a first factor confirms the signed-in user and never replaces or provisions one.
		if signedInUserID == "" || resolvedUserID != signedInUserID {
			logger.Debug(ctx.Context, "The verified identity is not the user already signed in",
				log.String("connectionID", props.ConnectionID), log.Bool("resolved", resolvedUserID != ""))
			execResp.AuthUser = signedIn
			execResp.Status = providers.ExecFailure
			execResp.Error = &ErrInvalidFederatedUser
			return execResp, nil
		}
	}
	if err := writeSessionValues(execResp, takeSessionValues(federatedAttributes)); err != nil {
		return nil, err
	}

	connection, svcErr := e.idpService.GetIdentityProvider(ctx.Context, props.ConnectionID)
	if svcErr != nil {
		return nil, fmt.Errorf("failed to retrieve extension connection %s: %s",
			props.ConnectionID, svcErr.Code)
	}
	if !validateFederatedIdentifierConsistency(ctx, connection, federatedAttributes, existingAttributes) {
		logger.Debug(ctx.Context, "The verified identity does not match the user already signed in",
			log.String("connectionID", props.ConnectionID))
		execResp.Status = providers.ExecFailure
		execResp.Error = &ErrInvalidFederatedUser
		return execResp, nil
	}
	execResp.AuthUser = authUser

	sub := systemutils.ConvertInterfaceValueToString(federatedAttributes[claimSub])
	if err := setExternalIdentity(execResp, connection, sub, federatedAttributes); err != nil {
		return nil, err
	}
	setFederatedSignInState(ctx, execResp, e.authnProvider)
	logger.Debug(ctx.Context, "Extension authentication completed",
		log.String("connectionID", props.ConnectionID), log.String("nodeID", ctx.CurrentNodeID),
		log.String("entityState", execResp.RuntimeData[common.RuntimeKeyEntityState]),
		log.Bool("eligibleForProvisioning",
			execResp.RuntimeData[common.RuntimeKeyUserEligibleForProvisioning] == dataValueTrue))
	execResp.Status = providers.ExecComplete
	return execResp, nil
}

// entityIDOf returns the ID of the local user authUser names, or "" when it names none.
func (e *extensionAuthenticationExecutor) entityIDOf(ctx context.Context, authUser providers.AuthUser) (
	string, error) {
	_, entityRef, svcErr := e.authnProvider.GetEntityReference(ctx, authUser)
	if svcErr != nil {
		if svcErr.Type == tidcommon.ClientErrorType {
			return "", nil
		}
		return "", fmt.Errorf("failed to resolve the signed-in user: %s", svcErr.Code)
	}
	if entityRef == nil {
		return "", nil
	}
	return entityRef.EntityID, nil
}

// verifiedIdentity reads the user the service verified from its answer: a non-empty subject and the
// attributes it returns for it. Numbers are given as the JSON number they were sent as.
// detachedAuthUser returns a copy of authUser with its own state, so recording a state in the copy leaves authUser
// as it was.
func detachedAuthUser(authUser providers.AuthUser) providers.AuthUser {
	var detached providers.AuthUser
	for _, name := range authUser.ProviderNames() {
		if state, ok := authUser.StateFor(name); ok {
			detached.SetStateFor(name, state)
		}
	}
	return detached
}

func (e *extensionAuthenticationExecutor) verifiedIdentity(body map[string]interface{}) (string,
	map[string]interface{}, bool) {
	user, ok := body[extensionFieldAuthenticatedUser].(map[string]interface{})
	if !ok {
		return "", nil, false
	}
	subject, _ := user[extensionFieldSubject].(string)
	subject = strings.TrimSpace(subject)
	if subject == "" {
		return "", nil, false
	}
	claims := make(map[string]interface{})
	if attributes, ok := user[extensionFieldAttributes].(map[string]interface{}); ok {
		for name, value := range attributes {
			if value == nil {
				continue
			}
			if number, isNumber := value.(json.Number); isNumber {
				claims[name] = number.String()
				continue
			}
			claims[name] = value
		}
	}
	return subject, claims, true
}
