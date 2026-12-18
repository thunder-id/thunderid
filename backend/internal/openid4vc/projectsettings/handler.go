// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package projectsettings

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/error/apierror"
	"github.com/thunder-id/thunderid/internal/system/log"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

const handlerLoggerComponentName = "OpenID4VCSettingsHandler"

// maxRequestBodyBytes caps a create or update body to bound memory use. It matches the VC settings
// server-config section's cap: a settings record holds at most that section's blocks.
const maxRequestBodyBytes = 1 << 20 // 1 MiB

// openID4VCSettingsHandler serves the VC settings API.
type openID4VCSettingsHandler struct {
	service OpenID4VCSettingsServiceInterface
	logger  *log.Logger
}

// newOpenID4VCSettingsHandler creates the handler.
func newOpenID4VCSettingsHandler(service OpenID4VCSettingsServiceInterface) *openID4VCSettingsHandler {
	return &openID4VCSettingsHandler{
		service: service,
		logger:  log.GetLogger().With(log.String(log.LoggerKeyComponentName, handlerLoggerComponentName)),
	}
}

// HandleListRequest lists the settings records, or the settings record of the project the projectId parameter names.
func (h *openID4VCSettingsHandler) HandleListRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	limit, offset, svcErr := parsePaginationParams(r.URL.Query())
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	var list *OpenID4VCSettingsList
	if query := r.URL.Query(); query.Has(projectIDQueryParam) {
		list, svcErr = h.service.GetSettingsListByProject(
			ctx, sysutils.SanitizeString(query.Get(projectIDQueryParam)), limit, offset)
	} else {
		list, svcErr = h.service.GetSettingsList(ctx, limit, offset)
	}
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	profiles := make([]OpenID4VCSettings, 0, len(list.OpenID4VCSettings))
	profiles = append(profiles, list.OpenID4VCSettings...)
	links := make([]LinkResponse, len(list.Links))
	for i, link := range list.Links {
		links[i] = LinkResponse(link)
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, &OpenID4VCSettingsListResponse{
		TotalResults:      list.TotalResults,
		StartIndex:        list.StartIndex,
		Count:             list.Count,
		OpenID4VCSettings: profiles,
		Links:             links,
	})
}

// HandlePostRequest creates a settings record.
func (h *openID4VCSettingsHandler) HandlePostRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
	req, err := sysutils.DecodeJSONBody[CreateOpenID4VCSettingsRequest](r)
	if err != nil {
		handleError(ctx, w, &ErrorInvalidData)
		return
	}
	created, svcErr := h.service.CreateSettings(ctx, CreateOpenID4VCSettingsRequestWithID{
		ProjectID: sysutils.SanitizeString(req.ProjectID),
		Settings:  req.Settings,
	})
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusCreated, created)
	h.logger.Debug(ctx, "Created VC settings", log.String("id", created.ID))
}

// HandleGetRequest returns a settings record.
func (h *openID4VCSettingsHandler) HandleGetRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	profile, svcErr := h.service.GetSettings(ctx, r.PathValue("id"))
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, profile)
}

// HandlePutRequest replaces the settings of a settings record.
func (h *openID4VCSettingsHandler) HandlePutRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
	req, err := sysutils.DecodeJSONBody[UpdateOpenID4VCSettingsRequest](r)
	if err != nil {
		handleError(ctx, w, &ErrorInvalidData)
		return
	}
	req.ProjectID = sysutils.SanitizeString(req.ProjectID)
	updated, svcErr := h.service.UpdateSettings(ctx, id, *req)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, updated)
	h.logger.Debug(ctx, "Updated VC settings", log.String("id", id))
}

// HandleDeleteRequest deletes a settings record.
func (h *openID4VCSettingsHandler) HandleDeleteRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if svcErr := h.service.DeleteSettings(ctx, r.PathValue("id")); svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusNoContent, nil)
}

// parsePaginationParams parses the limit and offset query parameters.
func parsePaginationParams(query url.Values) (int, int, *tidcommon.ServiceError) {
	limit, offset := 0, 0
	if limitStr := query.Get("limit"); limitStr != "" {
		parsed, err := strconv.Atoi(limitStr)
		if err != nil {
			return 0, 0, &ErrorInvalidLimitParam
		}
		limit = parsed
	}
	if offsetStr := query.Get("offset"); offsetStr != "" {
		parsed, err := strconv.Atoi(offsetStr)
		if err != nil {
			return 0, 0, &ErrorInvalidOffsetParam
		}
		offset = parsed
	}
	if limit == 0 {
		limit = serverconst.DefaultPageSize
	}
	return limit, offset, nil
}

// handleError writes the response of a service error.
func handleError(ctx context.Context, w http.ResponseWriter, svcErr *tidcommon.ServiceError) {
	statusCode := http.StatusInternalServerError
	if svcErr.Type == tidcommon.ClientErrorType {
		switch svcErr.Code {
		case ErrorNotFound.Code:
			statusCode = http.StatusNotFound
		case ErrorAlreadyExists.Code, ErrorProjectHasSettings.Code:
			statusCode = http.StatusConflict
		case tidcommon.ErrorUnauthorized.Code:
			statusCode = http.StatusForbidden
		default:
			statusCode = http.StatusBadRequest
		}
	}
	sysutils.WriteErrorResponse(ctx, w, statusCode, apierror.ErrorResponse{
		Code:        svcErr.Code,
		Message:     svcErr.Error,
		Description: svcErr.ErrorDescription,
	})
}
