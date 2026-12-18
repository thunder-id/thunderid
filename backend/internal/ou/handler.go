// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package ou

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/error/apierror"
	"github.com/thunder-id/thunderid/internal/system/filter"
	"github.com/thunder-id/thunderid/internal/system/log"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
)

const loggerComponentName = "OrganizationUnitHandler"

// organizationUnitHandler is the handler for organization unit management operations.
type organizationUnitHandler struct {
	service OrganizationUnitServiceInterface
}

// newOrganizationUnitHandler creates a new instance of organizationUnitHandler
func newOrganizationUnitHandler(service OrganizationUnitServiceInterface) *organizationUnitHandler {
	return &organizationUnitHandler{
		service: service,
	}
}

// HandleOUListRequest handles the list organization units request.
func (ouh *organizationUnitHandler) HandleOUListRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))

	limit, offset, svcErr := parsePaginationParams(r.URL.Query())
	if svcErr != nil {
		ouh.handleError(ctx, w, svcErr)
		return
	}

	if limit == 0 {
		limit = serverconst.DefaultPageSize
	}

	f, err := filter.ParseFilterParam(r.URL.Query())
	if err != nil {
		ouh.handleError(ctx, w, &ErrorInvalidFilter)
		return
	}

	// An empty projectId= still takes the project branch and lists no organization units, rather than every one.
	var ouListResponse *OrganizationUnitListResponse
	query := r.URL.Query()
	switch {
	case query.Has(projectIDQueryParam) && query.Get(placementQueryParam) == "true":
		// The placement listing leads with the system organization unit, which a filter could not page around.
		if f != nil {
			ouh.handleError(ctx, w, &ErrorPlacementWithFilter)
			return
		}
		ouListResponse, svcErr = ouh.service.GetOrganizationUnitPlacementList(ctx,
			sysutils.SanitizeString(query.Get(projectIDQueryParam)),
			sysutils.SanitizeString(query.Get(withinQueryParam)), limit, offset)
	case query.Has(projectIDQueryParam):
		ouListResponse, svcErr = ouh.service.GetOrganizationUnitListByProject(
			ctx, sysutils.SanitizeString(query.Get(projectIDQueryParam)), limit, offset, f)
	default:
		includeAll, parseErr := sysutils.ParseIncludeAllQueryParam(query)
		if parseErr != nil {
			ouh.handleError(ctx, w, &ErrorInvalidIncludeAll)
			return
		}
		ouListResponse, svcErr = ouh.service.GetOrganizationOUList(ctx, limit, offset, f, includeAll)
	}
	if svcErr != nil {
		ouh.handleError(ctx, w, svcErr)
		return
	}

	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, ouListResponse)

	logger.Debug(ctx, "Successfully listed organization units with pagination",
		log.Int("limit", limit), log.Int("offset", offset),
		log.Int("totalResults", ouListResponse.TotalResults),
		log.Int("count", ouListResponse.Count))
}

// HandleOUPostRequest handles the create organization unit request.
func (ouh *organizationUnitHandler) HandleOUPostRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))

	createRequest, err := sysutils.DecodeJSONBody[OrganizationUnitRequest](r)
	if err != nil {
		var valErr *sysutils.ValidationError
		if errors.As(err, &valErr) {
			sysutils.WriteStructuredErrorResponse(w, http.StatusBadRequest, "Validation Failed", valErr.Errors)
			return
		}
		sysutils.WriteErrorResponse(ctx, w, http.StatusBadRequest, apierror.ErrorResponse{
			Code:        ErrorInvalidRequestFormat.Code,
			Message:     ErrorInvalidRequestFormat.Error,
			Description: ErrorInvalidRequestFormat.ErrorDescription,
		})
		return
	}

	sanitizedRequest := ouh.sanitizeOrganizationUnitRequest(*createRequest)

	createdOU, svcErr := ouh.service.CreateOrganizationUnit(ctx, sanitizedRequest)
	if svcErr != nil {
		ouh.handleError(ctx, w, svcErr)
		return
	}

	sysutils.WriteSuccessResponse(ctx, w, http.StatusCreated, createdOU)

	logger.Debug(ctx, "Successfully created organization unit", log.String("ouID", createdOU.ID))
}

// HandleOUGetRequest handles the get organization unit by id request.
func (ouh *organizationUnitHandler) HandleOUGetRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))

	id, idValidateFailed := extractAndValidateID(w, r)
	if idValidateFailed {
		return
	}

	ou, svcErr := ouh.service.GetOrganizationUnit(ctx, id)
	if svcErr != nil {
		ouh.handleError(ctx, w, svcErr)
		return
	}

	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, ou)

	logger.Debug(ctx, "Successfully retrieved organization unit", log.String("ouID", id))
}

// HandleOUPutRequest handles the update organization unit request.
func (ouh *organizationUnitHandler) HandleOUPutRequest(w http.ResponseWriter, r *http.Request) { //nolint:dupl
	ctx := r.Context()
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))

	id, idValidateFailed := extractAndValidateID(w, r)
	if idValidateFailed {
		return
	}
	updateRequest, err := sysutils.DecodeJSONBody[OrganizationUnitRequest](r)
	if err != nil {
		var valErr *sysutils.ValidationError
		if errors.As(err, &valErr) {
			sysutils.WriteStructuredErrorResponse(w, http.StatusBadRequest, "Validation Failed", valErr.Errors)
			return
		}
		sysutils.WriteErrorResponse(ctx, w, http.StatusBadRequest, apierror.ErrorResponse{
			Code:        ErrorInvalidRequestFormat.Code,
			Message:     ErrorInvalidRequestFormat.Error,
			Description: ErrorInvalidRequestFormat.ErrorDescription,
		})
		return
	}
	sanitizedRequest := ouh.sanitizeOrganizationUnitRequest(*updateRequest)

	ou, svcErr := ouh.service.UpdateOrganizationUnit(ctx, id, sanitizedRequest)
	if svcErr != nil {
		ouh.handleError(ctx, w, svcErr)
		return
	}

	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, ou)

	logger.Debug(ctx, "Successfully updated organization unit", log.String("ouID", id))
}

// HandleOUDeleteRequest handles the delete organization unit request.
func (ouh *organizationUnitHandler) HandleOUDeleteRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))

	id, idValidateFailed := extractAndValidateID(w, r)
	if idValidateFailed {
		return
	}

	svcErr := ouh.service.DeleteOrganizationUnit(ctx, id)
	if svcErr != nil {
		ouh.handleError(ctx, w, svcErr)
		return
	}

	sysutils.WriteSuccessResponse(ctx, w, http.StatusNoContent, nil)
	logger.Debug(ctx, "Successfully deleted organization unit", log.String("ouID", id))
}

// HandleOUChildrenListRequest handles the list child organization units request.
func (ouh *organizationUnitHandler) HandleOUChildrenListRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	f, err := filter.ParseFilterParam(r.URL.Query())
	if err != nil {
		ouh.handleError(ctx, w, &ErrorInvalidFilter)
		return
	}
	ouh.handleResourceListRequest(w, r, "child organization units",
		func(id string, limit, offset int) (interface{}, *tidcommon.ServiceError) {
			return ouh.service.GetOrganizationUnitChildren(ctx, id, limit, offset, f)
		})
}

// HandleOUUsersListRequest handles the list users in organization unit request.
func (ouh *organizationUnitHandler) HandleOUUsersListRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	includeDisplay := r.URL.Query().Get(sysutils.QueryParamInclude) == sysutils.IncludeValueDisplay
	ouh.handleResourceListRequest(w, r, "users",
		func(id string, limit, offset int) (interface{}, *tidcommon.ServiceError) {
			return ouh.service.GetOrganizationUnitUsers(ctx, id, limit, offset, includeDisplay)
		})
}

// HandleOUGroupsListRequest handles the list groups in organization unit request.
func (ouh *organizationUnitHandler) HandleOUGroupsListRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ouh.handleResourceListRequest(w, r, "groups",
		func(id string, limit, offset int) (interface{}, *tidcommon.ServiceError) {
			return ouh.service.GetOrganizationUnitGroups(ctx, id, limit, offset)
		})
}

// HandleOURolesListRequest handles the list roles in organization unit request.
func (ouh *organizationUnitHandler) HandleOURolesListRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ouh.handleResourceListRequest(w, r, "roles",
		func(id string, limit, offset int) (interface{}, *tidcommon.ServiceError) {
			return ouh.service.GetOrganizationUnitRoles(ctx, id, limit, offset)
		})
}

// handleError handles service errors and returns appropriate HTTP responses.
func (
	ouh *organizationUnitHandler) handleError(ctx context.Context,
	w http.ResponseWriter,
	svcErr *tidcommon.ServiceError) {
	var statusCode int
	switch svcErr.Type {
	case tidcommon.ClientErrorType:
		statusCode = http.StatusBadRequest
		switch svcErr.Code {
		case ErrorOrganizationUnitNotFound.Code:
			statusCode = http.StatusNotFound
		case ErrorOrganizationUnitNameConflict.Code, ErrorOrganizationUnitHandleConflict.Code,
			ErrorOUAttributeConflict.Code:
			statusCode = http.StatusConflict
		case ErrorInvalidLimit.Code, ErrorInvalidOffset.Code, ErrorInvalidHandlePath.Code, ErrorInvalidFilter.Code,
			ErrorInvalidIncludeAll.Code:
			statusCode = http.StatusBadRequest
		case tidcommon.ErrorUnauthorized.Code:
			statusCode = http.StatusForbidden
		}
	default:
		statusCode = http.StatusInternalServerError
	}

	sysutils.WriteErrorResponse(ctx, w, statusCode, apierror.ErrorResponse{
		Code:        svcErr.Code,
		Message:     svcErr.Error,
		Description: svcErr.ErrorDescription,
	})
}

// sanitizeOrganizationUnitRequest sanitizes the create organization unit request input.
func (ouh *organizationUnitHandler) sanitizeOrganizationUnitRequest(
	request OrganizationUnitRequest,
) OrganizationUnitRequestWithID {
	return OrganizationUnitRequestWithID{
		Handle:                    sysutils.SanitizeString(request.Handle),
		Name:                      sysutils.SanitizeString(request.Name),
		Description:               sysutils.SanitizeString(request.Description),
		Parent:                    request.Parent,
		ProjectID:                 sysutils.SanitizeString(request.ProjectID),
		ThemeID:                   request.ThemeID,
		LayoutID:                  request.LayoutID,
		AuthFlowID:                request.AuthFlowID,
		RegistrationFlowID:        request.RegistrationFlowID,
		IsRegistrationFlowEnabled: request.IsRegistrationFlowEnabled,
		RecoveryFlowID:            request.RecoveryFlowID,
		IsRecoveryFlowEnabled:     request.IsRecoveryFlowEnabled,
		SignOutFlowID:             request.SignOutFlowID,
		UserOnboardingFlowID:      request.UserOnboardingFlowID,
		LogoURL:                   request.LogoURL,
		TosURI:                    request.TosURI,
		PolicyURI:                 request.PolicyURI,
		CookiePolicyURI:           request.CookiePolicyURI,
		Type:                      sysutils.SanitizeString(request.Type),
		Attributes:                request.Attributes,
	}
}

func extractAndValidateID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if id == "" {
		sysutils.WriteErrorResponse(r.Context(), w, http.StatusBadRequest, apierror.ErrorResponse{
			Code:        ErrorMissingOUID.Code,
			Message:     ErrorMissingOUID.Error,
			Description: ErrorMissingOUID.ErrorDescription,
		})
		return "", true
	}
	return id, false
}

// parsePaginationParams parses limit and offset query parameters from the request.
func parsePaginationParams(query url.Values) (int, int, *tidcommon.ServiceError) {
	limit := 0
	offset := 0

	if limitStr := query.Get("limit"); limitStr != "" {
		if parsedLimit, err := strconv.Atoi(limitStr); err != nil {
			return 0, 0, &ErrorInvalidLimit
		} else {
			limit = parsedLimit
		}
	}

	if offsetStr := query.Get("offset"); offsetStr != "" {
		if parsedOffset, err := strconv.Atoi(offsetStr); err != nil {
			return 0, 0, &ErrorInvalidOffset
		} else {
			offset = parsedOffset
		}
	}

	return limit, offset, nil
}

// handleResourceListRequest is a generic handler for listing resources under an organization unit.
func (ouh *organizationUnitHandler) handleResourceListRequest(
	w http.ResponseWriter, r *http.Request, resourceType string,
	serviceFunc func(string, int, int) (interface{}, *tidcommon.ServiceError),
) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))

	id, idValidateFailed := extractAndValidateID(w, r)
	if idValidateFailed {
		return
	}

	limit, offset, svcErr := parsePaginationParams(r.URL.Query())
	if svcErr != nil {
		ouh.handleError(r.Context(), w, svcErr)
		return
	}

	if limit == 0 {
		limit = serverconst.DefaultPageSize
	}

	response, svcErr := serviceFunc(id, limit, offset)
	if svcErr != nil {
		ouh.handleError(r.Context(), w, svcErr)
		return
	}

	sysutils.WriteSuccessResponse(r.Context(), w, http.StatusOK, response)

	// Extract pagination info for logging based on response type
	var totalResults, count int
	switch resp := response.(type) {
	case *OrganizationUnitListResponse:
		totalResults = resp.TotalResults
		count = resp.Count
	case *UserListResponse:
		totalResults = resp.TotalResults
		count = resp.Count
	case *GroupListResponse:
		totalResults = resp.TotalResults
		count = resp.Count
	case *RoleListResponse:
		totalResults = resp.TotalResults
		count = resp.Count
	}

	logger.Debug(r.Context(), "Successfully listed resources in organization unit",
		log.String("resourceType", resourceType),
		log.Int("limit", limit), log.Int("offset", offset),
		log.Int("totalResults", totalResults),
		log.Int("count", count))
}

// HandleOUGetByPathRequest handles the get organization unit by hierarchical handle path request.
func (ouh *organizationUnitHandler) HandleOUGetByPathRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))

	path, pathValidationFailed := extractAndValidatePath(w, r)
	if pathValidationFailed {
		return
	}

	ou, svcErr := ouh.service.GetOrganizationUnitByPath(ctx, path)
	if svcErr != nil {
		ouh.handleError(ctx, w, svcErr)
		return
	}

	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, ou)

	logger.Debug(ctx, "Successfully retrieved organization unit by path", log.String("path", path))
}

// HandleOUPutByPathRequest handles the update organization unit by hierarchical handle path request.
func (ouh *organizationUnitHandler) HandleOUPutByPathRequest(w http.ResponseWriter, r *http.Request) { //nolint:dupl
	ctx := r.Context()
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))

	path, pathValidationFailed := extractAndValidatePath(w, r)
	if pathValidationFailed {
		return
	}

	updateRequest, err := sysutils.DecodeJSONBody[OrganizationUnitRequest](r)
	if err != nil {
		var valErr *sysutils.ValidationError
		if errors.As(err, &valErr) {
			sysutils.WriteStructuredErrorResponse(w, http.StatusBadRequest, "Validation Failed", valErr.Errors)
			return
		}

		sysutils.WriteErrorResponse(ctx, w, http.StatusBadRequest, apierror.ErrorResponse{
			Code:        ErrorInvalidRequestFormat.Code,
			Message:     ErrorInvalidRequestFormat.Error,
			Description: ErrorInvalidRequestFormat.ErrorDescription,
		})
		return
	}
	sanitizedRequest := ouh.sanitizeOrganizationUnitRequest(*updateRequest)

	ou, svcErr := ouh.service.UpdateOrganizationUnitByPath(ctx, path, sanitizedRequest)
	if svcErr != nil {
		ouh.handleError(ctx, w, svcErr)
		return
	}

	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, ou)

	logger.Debug(ctx, "Successfully updated organization unit by path", log.String("path", path))
}

// HandleOUDeleteByPathRequest handles the delete organization unit by hierarchical handle path request.
func (ouh *organizationUnitHandler) HandleOUDeleteByPathRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))

	path, pathValidationFailed := extractAndValidatePath(w, r)
	if pathValidationFailed {
		return
	}

	svcErr := ouh.service.DeleteOrganizationUnitByPath(ctx, path)
	if svcErr != nil {
		ouh.handleError(ctx, w, svcErr)
		return
	}

	sysutils.WriteSuccessResponse(ctx, w, http.StatusNoContent, nil)
	logger.Debug(ctx, "Successfully deleted organization unit by path", log.String("path", path))
}

// handleResourceListByPathRequest is a generic handler for listing resources under an organization unit by path.
func (ouh *organizationUnitHandler) handleResourceListByPathRequest(
	w http.ResponseWriter, r *http.Request, resourceType string,
	serviceFunc func(string, int, int) (interface{}, *tidcommon.ServiceError),
) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))

	path, pathValidationFailed := extractAndValidatePath(w, r)
	if pathValidationFailed {
		return
	}

	limit, offset, svcErr := parsePaginationParams(r.URL.Query())
	if svcErr != nil {
		ouh.handleError(r.Context(), w, svcErr)
		return
	}

	if limit == 0 {
		limit = serverconst.DefaultPageSize
	}

	response, svcErr := serviceFunc(path, limit, offset)
	if svcErr != nil {
		ouh.handleError(r.Context(), w, svcErr)
		return
	}

	sysutils.WriteSuccessResponse(r.Context(), w, http.StatusOK, response)

	if logger.IsDebugEnabled() {
		var totalResults, count int
		switch resp := response.(type) {
		case *OrganizationUnitListResponse:
			totalResults = resp.TotalResults
			count = resp.Count
		case *UserListResponse:
			totalResults = resp.TotalResults
			count = resp.Count
		case *GroupListResponse:
			totalResults = resp.TotalResults
			count = resp.Count
		case *RoleListResponse:
			totalResults = resp.TotalResults
			count = resp.Count
		}

		logger.Debug(r.Context(), "Successfully listed resources in organization unit by path",
			log.String("resourceType", resourceType), log.String("path", path),
			log.Int("limit", limit), log.Int("offset", offset),
			log.Int("totalResults", totalResults), log.Int("count", count))
	}
}

// HandleOUChildrenListByPathRequest handles the list child organization units by path request.
func (ouh *organizationUnitHandler) HandleOUChildrenListByPathRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	f, err := filter.ParseFilterParam(r.URL.Query())
	if err != nil {
		ouh.handleError(ctx, w, &ErrorInvalidFilter)
		return
	}
	ouh.handleResourceListByPathRequest(w, r, "child organization units",
		func(path string, limit, offset int) (interface{}, *tidcommon.ServiceError) {
			return ouh.service.GetOrganizationUnitChildrenByPath(ctx, path, limit, offset, f)
		})
}

// HandleOUUsersListByPathRequest handles the list users in organization unit by path request.
func (ouh *organizationUnitHandler) HandleOUUsersListByPathRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	includeDisplay := r.URL.Query().Get(sysutils.QueryParamInclude) == sysutils.IncludeValueDisplay
	ouh.handleResourceListByPathRequest(w, r, "users",
		func(path string, limit, offset int) (interface{}, *tidcommon.ServiceError) {
			return ouh.service.GetOrganizationUnitUsersByPath(ctx, path, limit, offset, includeDisplay)
		})
}

// HandleOUGroupsListByPathRequest handles the list groups in organization unit by path request.
func (ouh *organizationUnitHandler) HandleOUGroupsListByPathRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ouh.handleResourceListByPathRequest(w, r, "groups",
		func(path string, limit, offset int) (interface{}, *tidcommon.ServiceError) {
			return ouh.service.GetOrganizationUnitGroupsByPath(ctx, path, limit, offset)
		})
}

// HandleOURolesListByPathRequest handles the list roles in organization unit by path request.
func (ouh *organizationUnitHandler) HandleOURolesListByPathRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ouh.handleResourceListByPathRequest(w, r, "roles",
		func(path string, limit, offset int) (interface{}, *tidcommon.ServiceError) {
			return ouh.service.GetOrganizationUnitRolesByPath(ctx, path, limit, offset)
		})
}

func extractAndValidatePath(w http.ResponseWriter, r *http.Request) (string, bool) {
	path := r.PathValue("path")
	if path == "" {
		sysutils.WriteErrorResponse(r.Context(), w, http.StatusBadRequest, apierror.ErrorResponse{
			Code:        ErrorInvalidHandlePath.Code,
			Message:     ErrorInvalidHandlePath.Error,
			Description: ErrorInvalidHandlePath.ErrorDescription,
		})
		return "", true
	}
	return path, false
}
