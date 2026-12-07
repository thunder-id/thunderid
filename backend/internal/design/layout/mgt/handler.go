// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package layoutmgt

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

const handlerLoggerComponentName = "LayoutMgtHandler"

// layoutMgtHandler is the handler for layout management operations.
type layoutMgtHandler struct {
	layoutMgtService LayoutMgtServiceInterface
	logger           *log.Logger
}

// newLayoutMgtHandler creates a new instance of layoutMgtHandler
func newLayoutMgtHandler(layoutMgtService LayoutMgtServiceInterface) *layoutMgtHandler {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, handlerLoggerComponentName))
	return &layoutMgtHandler{
		layoutMgtService: layoutMgtService,
		logger:           logger,
	}
}

// HandleLayoutListRequest handles the list layout configurations request.
func (lh *layoutMgtHandler) HandleLayoutListRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	limit, offset, svcErr := parsePaginationParams(r.URL.Query())
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	// With a project, the list is of the project's layouts. Without one, it is of the organization's layouts.
	var layoutList *LayoutList
	if query := r.URL.Query(); query.Has(projectIDQueryParam) {
		layoutList, svcErr = lh.layoutMgtService.GetLayoutListByProject(
			ctx, sysutils.SanitizeString(query.Get(projectIDQueryParam)), limit, offset)
	} else {
		includeAll, parseErr := sysutils.ParseIncludeAllQueryParam(query)
		if parseErr != nil {
			handleError(ctx, w, &ErrorInvalidIncludeAll)
			return
		}
		layoutList, svcErr = lh.layoutMgtService.GetOrganizationLayoutList(ctx, limit, offset, includeAll)
	}
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	layouts := make([]LayoutListItem, 0, len(layoutList.Layouts))
	for _, layout := range layoutList.Layouts {
		layouts = append(layouts, LayoutListItem{
			ID:          layout.ID,
			Handle:      layout.Handle,
			DisplayName: layout.DisplayName,
			Description: layout.Description,
			ProjectID:   layout.ProjectID,
			CreatedAt:   layout.CreatedAt,
			UpdatedAt:   layout.UpdatedAt,
			IsReadOnly:  layout.IsReadOnly,
		})
	}

	layoutListResponse := &LayoutListResponse{
		TotalResults: layoutList.TotalResults,
		StartIndex:   layoutList.StartIndex,
		Count:        layoutList.Count,
		Layouts:      layouts,
		Links:        toHTTPLinks(layoutList.Links),
	}

	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, layoutListResponse)

	lh.logger.Debug(ctx, "Successfully listed layout configurations with pagination",
		log.Int("limit", limit), log.Int("offset", offset),
		log.Int("totalResults", layoutListResponse.TotalResults),
		log.Int("count", layoutListResponse.Count))
}

// HandleLayoutPostRequest handles the create layout configuration request.
func (lh *layoutMgtHandler) HandleLayoutPostRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	createRequest, err := sysutils.DecodeJSONBody[CreateLayoutRequest](r)
	if err != nil {
		handleError(ctx, w, &ErrorInvalidLayoutData)
		return
	}

	createdLayout, svcErr := lh.layoutMgtService.CreateLayout(ctx, CreateLayoutRequestWithID{
		Handle:      createRequest.Handle,
		DisplayName: createRequest.DisplayName,
		Description: createRequest.Description,
		ProjectID:   sysutils.SanitizeString(createRequest.ProjectID),
		Layout:      createRequest.Layout,
	})
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	layoutResponse := Layout{
		ID:          createdLayout.ID,
		Handle:      createdLayout.Handle,
		DisplayName: createdLayout.DisplayName,
		Description: createdLayout.Description,
		ProjectID:   createdLayout.ProjectID,
		Layout:      createdLayout.Layout,
		CreatedAt:   createdLayout.CreatedAt,
		UpdatedAt:   createdLayout.UpdatedAt,
		IsReadOnly:  createdLayout.IsReadOnly,
	}

	sysutils.WriteSuccessResponse(ctx, w, http.StatusCreated, layoutResponse)

	lh.logger.Debug(ctx, "Successfully created layout configuration",
		log.String("id", createdLayout.ID))
}

// HandleLayoutGetRequest handles the get layout configuration request.
func (lh *layoutMgtHandler) HandleLayoutGetRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	layout, svcErr := lh.layoutMgtService.GetLayout(ctx, id)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, toLayoutGetResponse(layout))

	lh.logger.Debug(ctx, "Successfully retrieved layout configuration", log.String("id", id))
}

// HandleLayoutPutRequest handles the update layout configuration request.
func (lh *layoutMgtHandler) HandleLayoutPutRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	updateRequest, err := sysutils.DecodeJSONBody[UpdateLayoutRequest](r)
	if err != nil {
		handleError(ctx, w, &ErrorInvalidLayoutData)
		return
	}

	updateRequest.ProjectID = sysutils.SanitizeString(updateRequest.ProjectID)
	updatedLayout, svcErr := lh.layoutMgtService.UpdateLayout(ctx, id, *updateRequest)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	layoutResponse := Layout{
		ID:          updatedLayout.ID,
		Handle:      updatedLayout.Handle,
		DisplayName: updatedLayout.DisplayName,
		Description: updatedLayout.Description,
		ProjectID:   updatedLayout.ProjectID,
		Layout:      updatedLayout.Layout,
		CreatedAt:   updatedLayout.CreatedAt,
		UpdatedAt:   updatedLayout.UpdatedAt,
		IsReadOnly:  updatedLayout.IsReadOnly,
	}

	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, layoutResponse)

	lh.logger.Debug(ctx, "Successfully updated layout configuration", log.String("id", id))
}

// HandleLayoutDeleteRequest handles the delete layout configuration request.
func (lh *layoutMgtHandler) HandleLayoutDeleteRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	svcErr := lh.layoutMgtService.DeleteLayout(ctx, id)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	sysutils.WriteSuccessResponse(ctx, w, http.StatusNoContent, nil)
	lh.logger.Debug(ctx, "Successfully deleted layout configuration", log.String("id", id))
}

// HandleLayoutUsagesGetRequest handles the get layout usages request.
func (lh *layoutMgtHandler) HandleLayoutUsagesGetRequest(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	limit, offset, svcErr := parsePaginationParams(r.URL.Query())
	if svcErr != nil {
		handleError(r.Context(), w, svcErr)
		return
	}

	result, svcErr := lh.layoutMgtService.GetLayoutUsages(r.Context(), id, limit, offset)
	if svcErr != nil {
		handleError(r.Context(), w, svcErr)
		return
	}

	sysutils.WriteSuccessResponse(r.Context(), w, http.StatusOK, result)
	lh.logger.Debug(r.Context(), "Successfully retrieved layout usages", log.String("id", id))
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
	if svcErr.Type == tidcommon.ClientErrorType {
		switch svcErr.Code {
		case ErrorLayoutNotFound.Code:
			statusCode = http.StatusNotFound
		case ErrorLayoutAlreadyExists.Code:
			statusCode = http.StatusConflict
		case tidcommon.ErrorUnauthorized.Code:
			statusCode = http.StatusForbidden
		case ErrorInvalidLayoutID.Code, ErrorInvalidLayoutData.Code, ErrorInvalidIncludeAll.Code:
			statusCode = http.StatusBadRequest
		default:
			statusCode = http.StatusBadRequest
		}
	}

	errResp := apierror.ErrorResponse{
		Code:        svcErr.Code,
		Message:     svcErr.Error,
		Description: svcErr.ErrorDescription,
	}

	sysutils.WriteErrorResponse(ctx, w, statusCode, errResp)
}

// toLayoutGetResponse builds the body a read of a layout returns.
func toLayoutGetResponse(layout *Layout) Layout {
	return Layout{
		ID:          layout.ID,
		Handle:      layout.Handle,
		DisplayName: layout.DisplayName,
		Description: layout.Description,
		ProjectID:   layout.ProjectID,
		Layout:      layout.Layout,
		CreatedAt:   layout.CreatedAt,
		UpdatedAt:   layout.UpdatedAt,
		IsReadOnly:  layout.IsReadOnly,
	}
}
