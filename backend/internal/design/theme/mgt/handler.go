// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package thememgt

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/error/apierror"
	"github.com/thunder-id/thunderid/internal/system/log"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
)

const handlerLoggerComponentName = "ThemeMgtHandler"

// themeMgtHandler is the handler for theme management operations.
type themeMgtHandler struct {
	themeMgtService ThemeMgtServiceInterface
	logger          *log.Logger
}

// newThemeMgtHandler creates a new instance of themeMgtHandler
func newThemeMgtHandler(themeMgtService ThemeMgtServiceInterface) *themeMgtHandler {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, handlerLoggerComponentName))
	return &themeMgtHandler{
		themeMgtService: themeMgtService,
		logger:          logger,
	}
}

// HandleThemeListRequest handles the list theme configurations request.
func (th *themeMgtHandler) HandleThemeListRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	limit, offset, svcErr := parsePaginationParams(r.URL.Query())
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	// An empty projectId= still lists by project, and so returns no themes rather than every theme.
	var themeList *ThemeList
	if query := r.URL.Query(); query.Has(projectIDQueryParam) {
		themeList, svcErr = th.themeMgtService.GetThemeListByProject(
			ctx, sysutils.SanitizeString(query.Get(projectIDQueryParam)), limit, offset)
	} else {
		includeAll, parseErr := sysutils.ParseIncludeAllQueryParam(query)
		if parseErr != nil {
			handleError(ctx, w, &ErrorInvalidIncludeAll)
			return
		}
		themeList, svcErr = th.themeMgtService.GetOrganizationThemeList(ctx, limit, offset, includeAll)
	}
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	themes := make([]ThemeListItem, 0, len(themeList.Themes))
	for _, theme := range themeList.Themes {
		defaultColorScheme, primaryColor := extractThemeColorInfo(theme.Theme)
		themes = append(themes, ThemeListItem{
			ID:                 theme.ID,
			Handle:             theme.Handle,
			DisplayName:        theme.DisplayName,
			Description:        theme.Description,
			ProjectID:          theme.ProjectID,
			DefaultColorScheme: defaultColorScheme,
			PrimaryColor:       primaryColor,
			CreatedAt:          theme.CreatedAt,
			UpdatedAt:          theme.UpdatedAt,
			IsReadOnly:         theme.IsReadOnly,
		})
	}

	themeListResponse := &ThemeListResponse{
		TotalResults: themeList.TotalResults,
		StartIndex:   themeList.StartIndex,
		Count:        themeList.Count,
		Themes:       themes,
		Links:        toHTTPLinks(themeList.Links),
	}

	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, themeListResponse)

	th.logger.Debug(ctx, "Successfully listed theme configurations with pagination",
		log.Int("limit", limit), log.Int("offset", offset),
		log.Int("totalResults", themeListResponse.TotalResults),
		log.Int("count", themeListResponse.Count))
}

// HandleThemePostRequest handles the create theme configuration request.
func (th *themeMgtHandler) HandleThemePostRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	createRequest, err := sysutils.DecodeJSONBody[CreateThemeRequest](r)
	if err != nil {
		handleError(ctx, w, &ErrorInvalidThemeData)
		return
	}

	createdTheme, svcErr := th.themeMgtService.CreateTheme(ctx, CreateThemeRequestWithID{
		Handle:      createRequest.Handle,
		DisplayName: createRequest.DisplayName,
		Description: createRequest.Description,
		ProjectID:   sysutils.SanitizeString(createRequest.ProjectID),
		Theme:       createRequest.Theme,
	})
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	themeResponse := Theme{
		ID:          createdTheme.ID,
		Handle:      createdTheme.Handle,
		DisplayName: createdTheme.DisplayName,
		Description: createdTheme.Description,
		ProjectID:   createdTheme.ProjectID,
		Theme:       createdTheme.Theme,
		CreatedAt:   createdTheme.CreatedAt,
		UpdatedAt:   createdTheme.UpdatedAt,
	}

	sysutils.WriteSuccessResponse(ctx, w, http.StatusCreated, themeResponse)

	th.logger.Debug(ctx, "Successfully created theme configuration",
		log.String("id", createdTheme.ID))
}

// HandleThemeGetRequest handles the get theme configuration request.
func (th *themeMgtHandler) HandleThemeGetRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	theme, svcErr := th.themeMgtService.GetTheme(ctx, id)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, toThemeGetResponse(theme))

	th.logger.Debug(ctx, "Successfully retrieved theme configuration", log.String("id", id))
}

// HandleThemePutRequest handles the update theme configuration request.
func (th *themeMgtHandler) HandleThemePutRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	updateRequest, err := sysutils.DecodeJSONBody[UpdateThemeRequest](r)
	if err != nil {
		handleError(ctx, w, &ErrorInvalidThemeData)
		return
	}

	updateRequest.ProjectID = sysutils.SanitizeString(updateRequest.ProjectID)
	updatedTheme, svcErr := th.themeMgtService.UpdateTheme(ctx, id, *updateRequest)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	themeResponse := Theme{
		ID:          updatedTheme.ID,
		Handle:      updatedTheme.Handle,
		DisplayName: updatedTheme.DisplayName,
		Description: updatedTheme.Description,
		ProjectID:   updatedTheme.ProjectID,
		Theme:       updatedTheme.Theme,
		CreatedAt:   updatedTheme.CreatedAt,
		UpdatedAt:   updatedTheme.UpdatedAt,
	}

	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, themeResponse)

	th.logger.Debug(ctx, "Successfully updated theme configuration", log.String("id", id))
}

// HandleThemeUsagesGetRequest handles the get theme usages request.
func (th *themeMgtHandler) HandleThemeUsagesGetRequest(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	limit, offset, svcErr := parsePaginationParams(r.URL.Query())
	if svcErr != nil {
		handleError(r.Context(), w, svcErr)
		return
	}

	result, svcErr := th.themeMgtService.GetThemeUsages(r.Context(), id, limit, offset)
	if svcErr != nil {
		handleError(r.Context(), w, svcErr)
		return
	}

	sysutils.WriteSuccessResponse(r.Context(), w, http.StatusOK, result)
	th.logger.Debug(r.Context(), "Successfully retrieved theme usages", log.String("id", id))
}

// HandleThemeDeleteRequest handles the delete theme configuration request.
func (th *themeMgtHandler) HandleThemeDeleteRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	svcErr := th.themeMgtService.DeleteTheme(ctx, id)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	sysutils.WriteSuccessResponse(ctx, w, http.StatusNoContent, nil)
	th.logger.Debug(ctx, "Successfully deleted theme configuration", log.String("id", id))
}

// parsePaginationParams parses limit and offset query parameters from the request.
func parsePaginationParams(query url.Values) (int, int, *tidcommon.ServiceError) {
	limit := 0
	offset := 0

	if limitStr := query.Get("limit"); limitStr != "" {
		if parsedLimit, err := strconv.Atoi(limitStr); err != nil {
			return 0, 0, &ErrorInvalidLimitParam
		} else {
			limit = parsedLimit
		}
	}

	if offsetStr := query.Get("offset"); offsetStr != "" {
		if parsedOffset, err := strconv.Atoi(offsetStr); err != nil {
			return 0, 0, &ErrorInvalidOffsetParam
		} else {
			offset = parsedOffset
		}
	}

	if limit == 0 {
		limit = serverconst.DefaultPageSize
	}

	return limit, offset, nil
}

// toHTTPLinks converts service layer Links to HTTP LinkResponses.
func toHTTPLinks(links []Link) []LinkResponse {
	httpLinks := make([]LinkResponse, len(links))
	for i, link := range links {
		httpLinks[i] = LinkResponse(link)
	}
	return httpLinks
}

// handleError handles service errors and returns appropriate HTTP responses.
func handleError(ctx context.Context, w http.ResponseWriter, svcErr *tidcommon.ServiceError) {
	statusCode := http.StatusInternalServerError
	switch {
	case svcErr == &ErrorThemeNotFound:
		statusCode = http.StatusNotFound
	case svcErr.Code == tidcommon.ErrorUnauthorized.Code:
		statusCode = http.StatusForbidden
	case svcErr.Type == tidcommon.ClientErrorType:
		statusCode = http.StatusBadRequest
	}

	errResp := apierror.ErrorResponse{
		Code:        svcErr.Code,
		Message:     svcErr.Error,
		Description: svcErr.ErrorDescription,
	}

	sysutils.WriteErrorResponse(ctx, w, statusCode, errResp)
}

// toThemeGetResponse builds the body a read of a theme returns.
func toThemeGetResponse(theme *Theme) Theme {
	return Theme{
		ID:          theme.ID,
		Handle:      theme.Handle,
		DisplayName: theme.DisplayName,
		Description: theme.Description,
		ProjectID:   theme.ProjectID,
		Theme:       theme.Theme,
		CreatedAt:   theme.CreatedAt,
		UpdatedAt:   theme.UpdatedAt,
	}
}
