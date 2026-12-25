// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package application

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	inboundmodel "github.com/thunder-id/thunderid/internal/inboundclient/model"

	"github.com/thunder-id/thunderid/internal/application/model"
	"github.com/thunder-id/thunderid/internal/sharing"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/error/apierror"
	"github.com/thunder-id/thunderid/internal/system/filter"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
)

// ApplicationHandler defines the handler for managing application API requests.
type applicationHandler struct {
	service ApplicationServiceInterface
}

func newApplicationHandler(service ApplicationServiceInterface) *applicationHandler {
	return &applicationHandler{
		service: service,
	}
}

// HandleApplicationPostRequest handles the application request.
func (ah *applicationHandler) HandleApplicationPostRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "ApplicationHandler"))

	appRequest, err := sysutils.DecodeJSONBody[model.ApplicationRequest](r)
	if err != nil {
		var valErr *sysutils.ValidationError
		if errors.As(err, &valErr) {
			sysutils.WriteStructuredErrorResponse(w, http.StatusBadRequest, "Validation Failed", valErr.Errors)
			return
		}
		errResp := apierror.ErrorResponse{
			Code:        ErrorInvalidRequestFormat.Code,
			Message:     ErrorInvalidRequestFormat.Error,
			Description: ErrorInvalidRequestFormat.ErrorDescription,
		}
		sysutils.WriteErrorResponse(ctx, w, http.StatusBadRequest, errResp)
		return
	}

	appDTO := model.ApplicationDTO{
		OUID:        appRequest.OUID,
		ProjectID:   appRequest.ProjectID,
		Name:        appRequest.Name,
		Description: appRequest.Description,
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID:                appRequest.AuthFlowID,
			DeviceGrantFlowHandle:     appRequest.DeviceGrantFlowHandle,
			DeviceGrantFlowID:         appRequest.DeviceGrantFlowID,
			CIBAFlowHandle:            appRequest.CIBAFlowHandle,
			CIBAFlowID:                appRequest.CIBAFlowID,
			RegistrationFlowID:        appRequest.RegistrationFlowID,
			IsRegistrationFlowEnabled: appRequest.IsRegistrationFlowEnabled,
			RecoveryFlowID:            appRequest.RecoveryFlowID,
			IsRecoveryFlowEnabled:     appRequest.IsRecoveryFlowEnabled,
			SignOutFlowID:             appRequest.SignOutFlowID,
			ThemeID:                   appRequest.ThemeID,
			LayoutID:                  appRequest.LayoutID,
			Assertion:                 appRequest.Assertion,
			LoginConsent:              appRequest.LoginConsent,
			AllowedUserTypes:          appRequest.AllowedUserTypes,
			AllowedAgentTypes:         appRequest.AllowedAgentTypes,
			PasskeyAllowedOrigins:     appRequest.PasskeyAllowedOrigins,
			Attestation:               appRequest.Attestation,
		},
		Type:       appRequest.Type,
		Template:   appRequest.Template,
		FlowSecret: appRequest.FlowSecret,
		URL:        appRequest.URL,
		LogoURL:    appRequest.LogoURL,
		TosURI:     appRequest.TosURI,
		PolicyURI:  appRequest.PolicyURI,
		Contacts:   appRequest.Contacts,
		Metadata:   appRequest.Metadata,
	}
	appDTO.InboundAuthConfig = ah.processInboundAuthConfigFromRequest(appRequest.InboundAuthConfig)

	// Create the app using the application service.
	createdAppDTO, svcErr := ah.service.CreateApplication(ctx, &appDTO)
	if svcErr != nil {
		ah.handleError(ctx, w, r, svcErr)
		return
	}

	returnApp := applicationCompleteResponseFromDTO(createdAppDTO, true)

	// TODO: Need to refactor when supporting other/multiple inbound auth types.
	if len(createdAppDTO.InboundAuthConfig) > 0 {
		success := ah.processInboundAuthConfig(ctx, logger, createdAppDTO, &returnApp)
		if !success {
			errResp := apierror.ErrorResponse{
				Code:        tidcommon.InternalServerError.Code,
				Message:     tidcommon.InternalServerError.Error,
				Description: tidcommon.InternalServerError.ErrorDescription,
			}
			sysutils.WriteErrorResponse(ctx, w, http.StatusInternalServerError, errResp)
			return
		}
	}

	sysutils.WriteSuccessResponse(ctx, w, http.StatusCreated, returnApp)
}

// HandleApplicationListRequest handles the application request.
func (ah *applicationHandler) HandleApplicationListRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	query := r.URL.Query()
	filters, err := filter.ParseEqualityFilterParam(query)
	if err != nil {
		ah.handleError(ctx, w, r, &ErrorInvalidFilter)
		return
	}

	var listResponse *model.ApplicationListResponse
	var svcErr *tidcommon.ServiceError
	if query.Has(projectIDQueryParam) {
		listResponse, svcErr = ah.service.GetApplicationListByProject(ctx, query.Get(projectIDQueryParam), filters)
	} else {
		includeAll, parseErr := sysutils.ParseIncludeAllQueryParam(query)
		if parseErr != nil {
			ah.handleError(ctx, w, r, &ErrorInvalidIncludeAll)
			return
		}
		listResponse, svcErr = ah.service.GetOrganizationApplicationList(ctx, filters, includeAll)
	}
	if svcErr != nil {
		ah.handleError(ctx, w, r, svcErr)
		return
	}

	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, listResponse)
}

// HandleApplicationGetRequest handles the application request.
func (ah *applicationHandler) HandleApplicationGetRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	id := r.PathValue("id")
	if id == "" {
		errResp := apierror.ErrorResponse{
			Code:        ErrorInvalidApplicationID.Code,
			Message:     ErrorInvalidApplicationID.Error,
			Description: ErrorInvalidApplicationID.ErrorDescription,
		}
		sysutils.WriteErrorResponse(ctx, w, http.StatusBadRequest, errResp)
		return
	}

	appDTO, svcErr := ah.service.GetApplication(ctx, id)
	var returnApp *model.ApplicationGetResponse
	if svcErr == nil {
		returnApp, svcErr = toApplicationGetResponse(ctx, appDTO)
	}
	if svcErr != nil {
		ah.handleError(ctx, w, r, svcErr)
		return
	}

	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, returnApp)
}

// toApplicationGetResponse builds what a read of the application returns. An application whose
// inbound authentication is not OAuth, or has no OAuth configuration, cannot be shown.
func toApplicationGetResponse(ctx context.Context, appDTO *providers.Application) (
	*model.ApplicationGetResponse, *tidcommon.ServiceError) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "ApplicationHandler"))

	returnApp := &model.ApplicationGetResponse{
		ID:          appDTO.ID,
		OUID:        appDTO.OUID,
		ProjectID:   appDTO.ProjectID,
		Name:        appDTO.Name,
		Description: appDTO.Description,
		InboundAuthProfileReq: inboundmodel.InboundAuthProfileReq{
			AuthFlowID:                appDTO.AuthFlowID,
			DeviceGrantFlowID:         appDTO.DeviceGrantFlowID,
			CIBAFlowID:                appDTO.CIBAFlowID,
			RegistrationFlowID:        appDTO.RegistrationFlowID,
			IsRegistrationFlowEnabled: appDTO.IsRegistrationFlowEnabled,
			RecoveryFlowID:            appDTO.RecoveryFlowID,
			IsRecoveryFlowEnabled:     appDTO.IsRecoveryFlowEnabled,
			SignOutFlowID:             appDTO.SignOutFlowID,
			ThemeID:                   appDTO.ThemeID,
			LayoutID:                  appDTO.LayoutID,
			Assertion:                 appDTO.Assertion,
			LoginConsent:              appDTO.LoginConsent,
			AllowedUserTypes:          appDTO.AllowedUserTypes,
			AllowedAgentTypes:         appDTO.AllowedAgentTypes,
			PasskeyAllowedOrigins:     appDTO.PasskeyAllowedOrigins,
			Attestation:               appDTO.Attestation,
		},
		Status:    appDTO.Status,
		Type:      model.ApplicationType(appDTO.Type),
		Template:  appDTO.Template,
		URL:       appDTO.URL,
		LogoURL:   appDTO.LogoURL,
		TosURI:    appDTO.TosURI,
		PolicyURI: appDTO.PolicyURI,
		Contacts:  appDTO.Contacts,
		Metadata:  appDTO.Metadata,

		IsOwnedByOU: appDTO.IsOwnedByOU,
		IsReadOnly:  appDTO.IsReadOnly,
	}

	// TODO: Need to refactor when supporting other/multiple inbound auth types.
	if len(appDTO.InboundAuthConfig) > 0 {
		if appDTO.InboundAuthConfig[0].Type != providers.OAuthInboundAuthType {
			logger.Error(ctx, "Unsupported inbound authentication type returned",
				log.String("type", string(appDTO.InboundAuthConfig[0].Type)))

			return nil, &tidcommon.InternalServerError
		}

		if appDTO.InboundAuthConfig[0].OAuthConfig == nil {
			logger.Error(ctx, "OAuth application configuration is nil")

			return nil, &tidcommon.InternalServerError
		}

		returnInboundAuthConfigs := make([]inboundmodel.InboundAuthConfig, 0, len(appDTO.InboundAuthConfig))
		for _, config := range appDTO.InboundAuthConfig {
			if config.OAuthConfig == nil {
				logger.Error(ctx, "OAuth application configuration is nil")
				return nil, &tidcommon.InternalServerError
			}
			redirectURIs := config.OAuthConfig.RedirectURIs
			if len(redirectURIs) == 0 {
				redirectURIs = []string{}
			}
			grantTypes := config.OAuthConfig.GrantTypes
			if len(grantTypes) == 0 {
				grantTypes = []providers.GrantType{}
			}
			responseTypes := config.OAuthConfig.ResponseTypes
			if len(responseTypes) == 0 {
				responseTypes = []providers.ResponseType{}
			}
			oAuthAppConfig := inboundmodel.OAuthConfig{
				ClientID:                           config.OAuthConfig.ClientID,
				RedirectURIs:                       redirectURIs,
				PostLogoutRedirectURIs:             config.OAuthConfig.PostLogoutRedirectURIs,
				BackchannelLogoutURI:               config.OAuthConfig.BackchannelLogoutURI,
				AllowOfflineAccess:                 config.OAuthConfig.AllowOfflineAccess,
				GrantTypes:                         grantTypes,
				ResponseTypes:                      responseTypes,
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
				AcrValues:                          config.OAuthConfig.AcrValues,
			}
			returnInboundAuthConfigs = append(returnInboundAuthConfigs, inboundmodel.InboundAuthConfig{
				Type:        config.Type,
				OAuthConfig: &oAuthAppConfig,
			})
		}
		returnApp.InboundAuthConfig = returnInboundAuthConfigs
		returnApp.ClientID = appDTO.InboundAuthConfig[0].OAuthConfig.ClientID
	}

	return returnApp, nil
}

// HandleApplicationPutRequest handles the application request.
func (ah *applicationHandler) HandleApplicationPutRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "ApplicationHandler"))

	id := r.PathValue("id")
	if id == "" {
		errResp := apierror.ErrorResponse{
			Code:        ErrorInvalidApplicationID.Code,
			Message:     ErrorInvalidApplicationID.Error,
			Description: ErrorInvalidApplicationID.ErrorDescription,
		}
		sysutils.WriteErrorResponse(ctx, w, http.StatusBadRequest, errResp)
		return
	}

	appRequest, err := sysutils.DecodeJSONBody[model.ApplicationRequest](r)
	if err != nil {
		var valErr *sysutils.ValidationError
		if errors.As(err, &valErr) {
			sysutils.WriteStructuredErrorResponse(w, http.StatusBadRequest, "Validation Failed", valErr.Errors)
			return
		}
		errResp := apierror.ErrorResponse{
			Code:        ErrorInvalidRequestFormat.Code,
			Message:     ErrorInvalidRequestFormat.Error,
			Description: ErrorInvalidRequestFormat.ErrorDescription,
		}
		sysutils.WriteErrorResponse(ctx, w, http.StatusBadRequest, errResp)
		return
	}

	updateReqAppDTO := model.ApplicationDTO{
		ID:          id,
		OUID:        appRequest.OUID,
		ProjectID:   appRequest.ProjectID,
		Name:        appRequest.Name,
		Description: appRequest.Description,
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID:                appRequest.AuthFlowID,
			DeviceGrantFlowHandle:     appRequest.DeviceGrantFlowHandle,
			DeviceGrantFlowID:         appRequest.DeviceGrantFlowID,
			CIBAFlowHandle:            appRequest.CIBAFlowHandle,
			CIBAFlowID:                appRequest.CIBAFlowID,
			RegistrationFlowID:        appRequest.RegistrationFlowID,
			IsRegistrationFlowEnabled: appRequest.IsRegistrationFlowEnabled,
			RecoveryFlowID:            appRequest.RecoveryFlowID,
			IsRecoveryFlowEnabled:     appRequest.IsRecoveryFlowEnabled,
			SignOutFlowID:             appRequest.SignOutFlowID,
			ThemeID:                   appRequest.ThemeID,
			LayoutID:                  appRequest.LayoutID,
			Assertion:                 appRequest.Assertion,
			LoginConsent:              appRequest.LoginConsent,
			AllowedUserTypes:          appRequest.AllowedUserTypes,
			AllowedAgentTypes:         appRequest.AllowedAgentTypes,
			PasskeyAllowedOrigins:     appRequest.PasskeyAllowedOrigins,
			Attestation:               appRequest.Attestation,
		},
		Type:       appRequest.Type,
		Template:   appRequest.Template,
		FlowSecret: appRequest.FlowSecret,
		URL:        appRequest.URL,
		LogoURL:    appRequest.LogoURL,
		TosURI:     appRequest.TosURI,
		PolicyURI:  appRequest.PolicyURI,
		Contacts:   appRequest.Contacts,
		Metadata:   appRequest.Metadata,
	}
	updateReqAppDTO.InboundAuthConfig = ah.processInboundAuthConfigFromRequest(appRequest.InboundAuthConfig)

	// Update the application using the application service.
	updatedAppDTO, svcErr := ah.service.UpdateApplication(ctx, id, &updateReqAppDTO)
	if svcErr != nil {
		ah.handleError(ctx, w, r, svcErr)
		return
	}

	returnApp := applicationCompleteResponseFromDTO(updatedAppDTO, false)

	// TODO: Need to refactor when supporting other/multiple inbound auth types.
	if len(updatedAppDTO.InboundAuthConfig) > 0 {
		success := ah.processInboundAuthConfig(ctx, logger, updatedAppDTO, &returnApp)
		if !success {
			errResp := apierror.ErrorResponse{
				Code:        tidcommon.InternalServerError.Code,
				Message:     tidcommon.InternalServerError.Error,
				Description: tidcommon.InternalServerError.ErrorDescription,
			}
			sysutils.WriteErrorResponse(ctx, w, http.StatusInternalServerError, errResp)
			return
		}
	}

	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, returnApp)
}

// HandleApplicationDeleteRequest handles the application request.
func (ah *applicationHandler) HandleApplicationDeleteRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	if id == "" {
		errResp := apierror.ErrorResponse{
			Code:        ErrorInvalidApplicationID.Code,
			Message:     ErrorInvalidApplicationID.Error,
			Description: ErrorInvalidApplicationID.ErrorDescription,
		}
		sysutils.WriteErrorResponse(ctx, w, http.StatusBadRequest, errResp)
		return
	}

	svcErr := ah.service.DeleteApplication(ctx, id)
	if svcErr != nil {
		ah.handleError(ctx, w, r, svcErr)
		return
	}

	sysutils.WriteSuccessResponse(ctx, w, http.StatusNoContent, nil)
}

// HandleClientSecretRegenerateRequest handles a request to regenerate an application's client secret.
// The new secret is in the response, the only time it can be read.
func (ah *applicationHandler) HandleClientSecretRegenerateRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	if id == "" {
		errResp := apierror.ErrorResponse{
			Code:        ErrorInvalidApplicationID.Code,
			Message:     ErrorInvalidApplicationID.Error,
			Description: ErrorInvalidApplicationID.ErrorDescription,
		}
		sysutils.WriteErrorResponse(ctx, w, http.StatusBadRequest, errResp)
		return
	}

	regenerated, svcErr := ah.service.RegenerateClientSecret(ctx, id)
	if svcErr != nil {
		ah.handleError(ctx, w, r, svcErr)
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, regenerated)
}

// processInboundAuthConfig prepares the response for OAuth app configuration.
func (ah *applicationHandler) processInboundAuthConfig(
	ctx context.Context, logger *log.Logger, appDTO *model.ApplicationDTO,
	returnApp *model.ApplicationCompleteResponse) bool {
	if len(appDTO.InboundAuthConfig) > 0 {
		if appDTO.InboundAuthConfig[0].Type != providers.OAuthInboundAuthType {
			logger.Error(ctx, "Unsupported inbound authentication type returned",
				log.String("type", string(appDTO.InboundAuthConfig[0].Type)))

			return false
		}

		if appDTO.InboundAuthConfig[0].OAuthConfig == nil {
			logger.Error(ctx, "OAuth application configuration is nil")
			return false
		}

		returnInboundAuthConfigs := make([]providers.InboundAuthConfigWithSecret, 0, len(appDTO.InboundAuthConfig))
		for _, config := range appDTO.InboundAuthConfig {
			if config.OAuthConfig == nil {
				logger.Error(ctx, "OAuth application configuration is nil")
				return false
			}
			redirectURIs := config.OAuthConfig.RedirectURIs
			if len(redirectURIs) == 0 {
				redirectURIs = []string{}
			}
			grantTypes := config.OAuthConfig.GrantTypes
			if len(grantTypes) == 0 {
				grantTypes = []providers.GrantType{}
			}
			responseTypes := config.OAuthConfig.ResponseTypes
			if len(responseTypes) == 0 {
				responseTypes = []providers.ResponseType{}
			}
			oAuthAppConfig := providers.OAuthConfigWithSecret{
				ClientID:                           config.OAuthConfig.ClientID,
				ClientSecret:                       config.OAuthConfig.ClientSecret,
				RedirectURIs:                       redirectURIs,
				PostLogoutRedirectURIs:             config.OAuthConfig.PostLogoutRedirectURIs,
				BackchannelLogoutURI:               config.OAuthConfig.BackchannelLogoutURI,
				AllowOfflineAccess:                 config.OAuthConfig.AllowOfflineAccess,
				GrantTypes:                         grantTypes,
				ResponseTypes:                      responseTypes,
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
				AcrValues:                          config.OAuthConfig.AcrValues,
			}
			returnInboundAuthConfigs = append(returnInboundAuthConfigs, providers.InboundAuthConfigWithSecret{
				Type:        config.Type,
				OAuthConfig: &oAuthAppConfig,
			})
		}
		returnApp.InboundAuthConfig = returnInboundAuthConfigs
		returnApp.ClientID = appDTO.InboundAuthConfig[0].OAuthConfig.ClientID
	}

	return true
}

// handleError handles service errors and returns appropriate HTTP responses.
// When the resolved status is 500, the error is logged with request context.
func (ah *applicationHandler) handleError(ctx context.Context, w http.ResponseWriter, r *http.Request,
	svcErr *tidcommon.ServiceError) {
	errResp := apierror.ErrorResponse{
		Code:        svcErr.Code,
		Message:     svcErr.Error,
		Description: svcErr.ErrorDescription,
	}

	statusCode := http.StatusInternalServerError
	if svcErr.Type == tidcommon.ClientErrorType {
		switch svcErr.Code {
		case tidcommon.ErrorUnauthorized.Code, sysauthz.ErrorGrantNotPermitted.Code,
			ErrorSharedApplicationReadOnly.Code:
			statusCode = http.StatusForbidden
		case ErrorApplicationNotFound.Code, ErrorSharingPolicyNotFound.Code,
			ErrorApplicationNotSharedToOU.Code:
			statusCode = http.StatusNotFound
		case ErrorSharingPolicyExists.Code, ErrorSharingPolicyVersionMismatch.Code:
			// Both are conflicts with state the caller has not seen, not malformed requests.
			statusCode = http.StatusConflict
		default:
			statusCode = http.StatusBadRequest
		}
	}

	if statusCode == http.StatusInternalServerError {
		logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "ApplicationHandler"))
		logger.Error(ctx, "Internal server error processing application request",
			log.String("method", r.Method),
			log.String("path", r.URL.Path),
			log.String("error_code", svcErr.Code),
			log.String("error", svcErr.Error.DefaultValue),
		)
	}

	sysutils.WriteErrorResponse(ctx, w, statusCode, errResp)
}

// processInboundAuthConfigFromRequest processes inbound auth config from request to DTO.
func (ah *applicationHandler) processInboundAuthConfigFromRequest(
	configs []providers.InboundAuthConfigWithSecret) []providers.InboundAuthConfigWithSecret {
	if len(configs) == 0 {
		return nil
	}

	inboundAuthConfigDTOs := make([]providers.InboundAuthConfigWithSecret, 0)
	for _, config := range configs {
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
				AllowOfflineAccess:                 config.OAuthConfig.AllowOfflineAccess,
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
				AcrValues:                          config.OAuthConfig.AcrValues,
			},
		}
		inboundAuthConfigDTOs = append(inboundAuthConfigDTOs, inboundAuthConfigDTO)
	}
	return inboundAuthConfigDTOs
}

// HandleSharingPolicyPostRequest records a sharing policy on an application.
func (ah *applicationHandler) HandleSharingPolicyPostRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	wire, ok := sharing.DecodePolicyBody[sharing.PolicyCreateBody](ctx, w, r, ErrorInvalidRequestFormat)
	if !ok {
		return
	}
	req := wire.ToPolicyRequest()
	// A reach not bounded by where the issuer sits is a deployment decision, so this API leaves it
	// to a resource file or an import. An edit may still restate such a section to move its
	// exclusions, and the framework refuses any edit that would introduce one.
	if req.IsDeploymentWide() {
		errResp := apierror.ErrorResponse{
			Code:        ErrorDeploymentWideSharingNotAllowed.Code,
			Message:     ErrorDeploymentWideSharingNotAllowed.Error,
			Description: ErrorDeploymentWideSharingNotAllowed.ErrorDescription,
		}
		sysutils.WriteErrorResponse(ctx, w, http.StatusBadRequest, errResp)
		return
	}

	policy, svcErr := ah.service.CreateSharingPolicy(ctx, r.PathValue("id"), req)
	if svcErr != nil {
		ah.handleError(ctx, w, r, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusCreated, sharing.ToPolicyResponse(policy))
}

// HandleSharingPolicyListRequest returns one page of an application's sharing policies.
func (ah *applicationHandler) HandleSharingPolicyListRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	limit, offset, svcErr := parsePaginationParams(r.URL.Query())
	if svcErr != nil {
		ah.handleError(ctx, w, r, svcErr)
		return
	}

	appID := r.PathValue("id")
	list, svcErr := ah.service.ListSharingPolicies(ctx, appID, limit, offset)
	if svcErr != nil {
		ah.handleError(ctx, w, r, svcErr)
		return
	}

	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, sharing.ToPolicyListResponse(
		list, "/applications/"+appID+"/sharing-policies", limit, offset))
}

// HandleSharingPolicyGetRequest returns one of an application's sharing policies.
func (ah *applicationHandler) HandleSharingPolicyGetRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	policy, svcErr := ah.service.GetSharingPolicy(ctx, r.PathValue("id"), r.PathValue("policyId"))
	if svcErr != nil {
		ah.handleError(ctx, w, r, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, sharing.ToPolicyResponse(policy))
}

// HandleSharingPolicyPutRequest replaces a sharing policy's contents.
func (ah *applicationHandler) HandleSharingPolicyPutRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	wire, ok := sharing.DecodePolicyBody[sharing.PolicyUpdateBody](ctx, w, r, ErrorInvalidRequestFormat)
	if !ok {
		return
	}

	policy, svcErr := ah.service.UpdateSharingPolicy(
		ctx, r.PathValue("id"), r.PathValue("policyId"), wire.ToPolicyRequest())
	if svcErr != nil {
		ah.handleError(ctx, w, r, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, sharing.ToPolicyResponse(policy))
}

// HandleSharingPolicyDeleteRequest removes a sharing policy.
func (ah *applicationHandler) HandleSharingPolicyDeleteRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	if svcErr := ah.service.DeleteSharingPolicy(
		ctx, r.PathValue("id"), r.PathValue("policyId")); svcErr != nil {
		ah.handleError(ctx, w, r, svcErr)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// HandleOverlayRuleGetRequest answers what the organization unit named in ouId may do with the
// application.
func (ah *applicationHandler) HandleOverlayRuleGetRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	overlay, svcErr := ah.service.ResolveSharingOverlay(
		ctx, r.PathValue("id"), r.URL.Query().Get("ouId"))
	if svcErr != nil {
		ah.handleError(ctx, w, r, svcErr)
		return
	}

	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, sharing.ToResolvedOverlayResponse(overlay))
}

// parsePaginationParams reads limit and offset. An absent or zero limit is the default page size,
// as in the other listings; any other value is passed on for the service to bound.
func parsePaginationParams(query url.Values) (int, int, *tidcommon.ServiceError) {
	limit, offset := 0, 0
	if raw := query.Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			return 0, 0, &ErrorInvalidLimit
		}
		limit = parsed
	}
	if raw := query.Get("offset"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			return 0, 0, &ErrorInvalidOffset
		}
		offset = parsed
	}
	if limit == 0 {
		limit = serverconst.DefaultPageSize
	}
	return limit, offset, nil
}

func applicationCompleteResponseFromDTO(
	dto *model.ApplicationDTO, includeFlowSecret bool,
) model.ApplicationCompleteResponse {
	response := model.ApplicationCompleteResponse{
		ID:          dto.ID,
		OUID:        dto.OUID,
		ProjectID:   dto.ProjectID,
		Name:        dto.Name,
		Description: dto.Description,
		InboundAuthProfileReq: inboundmodel.InboundAuthProfileReq{
			AuthFlowID:                dto.AuthFlowID,
			DeviceGrantFlowID:         dto.DeviceGrantFlowID,
			CIBAFlowID:                dto.CIBAFlowID,
			RegistrationFlowID:        dto.RegistrationFlowID,
			IsRegistrationFlowEnabled: dto.IsRegistrationFlowEnabled,
			RecoveryFlowID:            dto.RecoveryFlowID,
			IsRecoveryFlowEnabled:     dto.IsRecoveryFlowEnabled,
			SignOutFlowID:             dto.SignOutFlowID,
			ThemeID:                   dto.ThemeID,
			LayoutID:                  dto.LayoutID,
			Assertion:                 dto.Assertion,
			LoginConsent:              dto.LoginConsent,
			AllowedUserTypes:          dto.AllowedUserTypes,
			AllowedAgentTypes:         dto.AllowedAgentTypes,
			PasskeyAllowedOrigins:     dto.PasskeyAllowedOrigins,
			Attestation:               dto.Attestation,
		},
		Type:      dto.Type,
		Template:  dto.Template,
		URL:       dto.URL,
		LogoURL:   dto.LogoURL,
		TosURI:    dto.TosURI,
		PolicyURI: dto.PolicyURI,
		Contacts:  dto.Contacts,
		Status:    dto.Status,
		Metadata:  dto.Metadata,
	}
	if includeFlowSecret {
		response.FlowSecret = dto.FlowSecret
	}
	return response
}
