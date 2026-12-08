// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package resource

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/thunder-id/thunderid/internal/sharing"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/error/apierror"
	"github.com/thunder-id/thunderid/internal/system/filter"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
)

// resourceHandler handles HTTP requests for resource management.
type resourceHandler struct {
	resourceService ResourceServiceInterface
}

// newResourceHandler creates a new resource handler.
func newResourceHandler(resourceService ResourceServiceInterface) *resourceHandler {
	return &resourceHandler{
		resourceService: resourceService,
	}
}

// Resource Server Handlers

// HandleResourceServerListRequest handles listing resource servers.
func (h *resourceHandler) HandleResourceServerListRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	limit, offset, svcErr := parsePaginationParams(r.URL.Query())
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	ouID, svcErr := parseOUFilter(r.URL.Query())
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	// With a project, the list is of the project's resource servers, narrowed to the ones an organization
	// unit owns when the filter names one. With only an organization unit filter, the list is of the resource
	// servers it owns. Without either, it is the organization-view listing.
	var result *ResourceServerList
	if query := r.URL.Query(); query.Has(projectIDQueryParam) {
		result, svcErr = h.resourceService.GetResourceServerListByProject(
			ctx, sysutils.SanitizeString(query.Get(projectIDQueryParam)), ouID, limit, offset)
	} else if ouID != "" {
		result, svcErr = h.resourceService.GetResourceServerListByOUID(ctx, ouID, limit, offset)
	} else {
		includeAll, parseErr := sysutils.ParseIncludeAllQueryParam(query)
		if parseErr != nil {
			handleError(ctx, w, &ErrorInvalidIncludeAll)
			return
		}
		result, svcErr = h.resourceService.GetOrganizationResourceServerList(
			ctx, limit, offset, includeAll)
	}
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	response := toResourceServerListResponse(result)
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, response)
}

// HandleResourceServerPostRequest handles creating a resource server.
func (h *resourceHandler) HandleResourceServerPostRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	req, err := sysutils.DecodeJSONBody[CreateResourceServerRequest](r)
	if err != nil {
		var valErr *sysutils.ValidationError
		if errors.As(err, &valErr) {
			sysutils.WriteStructuredErrorResponse(w, http.StatusBadRequest, "Validation Failed", valErr.Errors)
			return
		}
		handleError(ctx, w, &ErrorInvalidRequestFormat)
		return
	}

	sanitized := sanitizeCreateResourceServerRequest(req)
	serviceReq := providers.ResourceServer{
		Name:                    sanitized.Name,
		Description:             sanitized.Description,
		Identifier:              sanitized.Identifier,
		Type:                    sanitized.Type,
		OUID:                    sanitized.OUID,
		ProjectID:               sanitized.ProjectID,
		Delimiter:               sanitized.Delimiter,
		HierarchicalPermissions: sanitized.HierarchicalPermissions,
	}

	result, svcErr := h.resourceService.CreateResourceServer(ctx, serviceReq)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	response := toResourceServerResponse(result)
	sysutils.WriteSuccessResponse(ctx, w, http.StatusCreated, response)
}

// HandleResourceServerGetRequest handles getting a resource server.
func (h *resourceHandler) HandleResourceServerGetRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	result, svcErr := h.resourceService.GetResourceServer(ctx, id)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	response := toResourceServerResponse(result)
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, response)
}

// HandleResourceServerPutRequest handles updating a resource server.
func (h *resourceHandler) HandleResourceServerPutRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	req, err := sysutils.DecodeJSONBody[UpdateResourceServerRequest](r)
	if err != nil {
		var valErr *sysutils.ValidationError
		if errors.As(err, &valErr) {
			sysutils.WriteStructuredErrorResponse(w, http.StatusBadRequest, "Validation Failed", valErr.Errors)
			return
		}
		handleError(ctx, w, &ErrorInvalidRequestFormat)
		return
	}

	sanitized := sanitizeUpdateResourceServerRequest(req)
	serviceReq := providers.ResourceServer{
		Name:                sanitized.Name,
		Description:         sanitized.Description,
		Identifier:          sanitized.Identifier,
		OUID:                sanitized.OUID,
		ProjectID:           sanitized.ProjectID,
		AuthorizationEngine: sanitized.AuthorizationEngine,
	}

	result, svcErr := h.resourceService.UpdateResourceServer(ctx, id, serviceReq)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	response := toResourceServerResponse(result)
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, response)
}

// HandleResourceServerDeleteRequest handles deleting a resource server.
func (h *resourceHandler) HandleResourceServerDeleteRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	svcErr := h.resourceService.DeleteResourceServer(ctx, id)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// Resource Handlers

// HandleResourceListRequest handles listing resources.
func (h *resourceHandler) HandleResourceListRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rsID := r.PathValue("rsId")
	limit, offset, svcErr := parsePaginationParams(r.URL.Query())
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	// Parse parentId parameter (can be empty string for top-level, or UUID for children)
	// If parentId not in query, parentID remains nil (all resources)
	var parentID *string
	if r.URL.Query().Has("parentId") {
		parentParam := r.URL.Query().Get("parentId")
		parentID = &parentParam
	}

	result, svcErr := h.resourceService.GetResourceList(ctx, rsID, parentID, limit, offset)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	response := toResourceListResponse(result)
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, response)
}

// HandleResourcePostRequest handles creating a resource.
func (h *resourceHandler) HandleResourcePostRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rsID := r.PathValue("rsId")
	req, err := sysutils.DecodeJSONBody[CreateResourceRequest](r)
	if err != nil {
		var valErr *sysutils.ValidationError
		if errors.As(err, &valErr) {
			sysutils.WriteStructuredErrorResponse(w, http.StatusBadRequest, "Validation Failed", valErr.Errors)
			return
		}
		handleError(ctx, w, &ErrorInvalidRequestFormat)
		return
	}

	sanitized := sanitizeCreateResourceRequest(req)
	serviceReq := providers.Resource{
		Name:        sanitized.Name,
		Handle:      sanitized.Handle,
		Description: sanitized.Description,
		Parent:      nil,
	}
	if sanitized.Parent != nil {
		serviceReq.Parent = sanitized.Parent
	}

	result, svcErr := h.resourceService.CreateResource(ctx, rsID, serviceReq)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	response := toResourceResponse(result)
	sysutils.WriteSuccessResponse(ctx, w, http.StatusCreated, response)
}

// HandleResourceGetRequest handles getting a resource.
func (h *resourceHandler) HandleResourceGetRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rsID := r.PathValue("rsId")
	id := r.PathValue("id")

	result, svcErr := h.resourceService.GetResource(ctx, rsID, id)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	response := toResourceResponse(result)
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, response)
}

// HandleResourcePutRequest handles updating a resource.
func (h *resourceHandler) HandleResourcePutRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rsID := r.PathValue("rsId")
	id := r.PathValue("id")

	req, err := sysutils.DecodeJSONBody[UpdateResourceRequest](r)
	if err != nil {
		var valErr *sysutils.ValidationError
		if errors.As(err, &valErr) {
			sysutils.WriteStructuredErrorResponse(w, http.StatusBadRequest, "Validation Failed", valErr.Errors)
			return
		}

		handleError(ctx, w, &ErrorInvalidRequestFormat)
		return
	}

	sanitized := sanitizeUpdateResourceRequest(req)
	serviceReq := providers.Resource{
		Name:        sanitized.Name,
		Description: sanitized.Description,
	}

	result, svcErr := h.resourceService.UpdateResource(ctx, rsID, id, serviceReq)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	response := toResourceResponse(result)
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, response)
}

// HandleResourceDeleteRequest handles deleting a resource.
func (h *resourceHandler) HandleResourceDeleteRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rsID := r.PathValue("rsId")
	id := r.PathValue("id")

	svcErr := h.resourceService.DeleteResource(ctx, rsID, id)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// Action Handlers (Resource Server Level)

// HandleActionListAtResourceServerRequest handles listing actions at resource server level.
func (h *resourceHandler) HandleActionListAtResourceServerRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rsID := r.PathValue("rsId")
	limit, offset, svcErr := parsePaginationParams(r.URL.Query())
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	kind, svcErr := parseActionKindParam(r.URL.Query())
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	result, svcErr := h.resourceService.GetActionList(ctx, rsID, nil, kind, limit, offset)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	response := toActionListResponse(result)
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, response)
}

// HandleActionPostAtResourceServerRequest handles creating an action at resource server level.
func (h *resourceHandler) HandleActionPostAtResourceServerRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rsID := r.PathValue("rsId")
	req, err := sysutils.DecodeJSONBody[CreateActionRequest](r)
	if err != nil {
		var valErr *sysutils.ValidationError
		if errors.As(err, &valErr) {
			sysutils.WriteStructuredErrorResponse(w, http.StatusBadRequest, "Validation Failed", valErr.Errors)
			return
		}
		handleError(ctx, w, &ErrorInvalidRequestFormat)
		return
	}

	sanitized := sanitizeCreateActionRequest(req)
	serviceReq := providers.Action{
		Name:        sanitized.Name,
		Handle:      sanitized.Handle,
		Description: sanitized.Description,
		Kind:        sanitized.Kind,
	}

	result, svcErr := h.resourceService.CreateAction(ctx, rsID, nil, serviceReq)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	response := toActionResponse(result)
	sysutils.WriteSuccessResponse(ctx, w, http.StatusCreated, response)
}

// HandleActionGetAtResourceServerRequest handles getting an action at resource server level.
func (h *resourceHandler) HandleActionGetAtResourceServerRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rsID := r.PathValue("rsId")
	id := r.PathValue("id")

	result, svcErr := h.resourceService.GetAction(ctx, rsID, nil, id)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	response := toActionResponse(result)
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, response)
}

// HandleActionPutAtResourceServerRequest handles updating an action at resource server level.
func (h *resourceHandler) HandleActionPutAtResourceServerRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rsID := r.PathValue("rsId")
	id := r.PathValue("id")

	req, err := sysutils.DecodeJSONBody[UpdateActionRequest](r)
	if err != nil {
		var valErr *sysutils.ValidationError
		if errors.As(err, &valErr) {
			sysutils.WriteStructuredErrorResponse(w, http.StatusBadRequest, "Validation Failed", valErr.Errors)
			return
		}
		handleError(ctx, w, &ErrorInvalidRequestFormat)
		return
	}

	sanitized := sanitizeUpdateActionRequest(req)
	serviceReq := providers.Action{
		Name:        sanitized.Name,
		Description: sanitized.Description,
	}

	result, svcErr := h.resourceService.UpdateAction(ctx, rsID, nil, id, serviceReq)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	response := toActionResponse(result)
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, response)
}

// HandleActionDeleteAtResourceServerRequest handles deleting an action at resource server level.
func (h *resourceHandler) HandleActionDeleteAtResourceServerRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rsID := r.PathValue("rsId")
	id := r.PathValue("id")

	svcErr := h.resourceService.DeleteAction(ctx, rsID, nil, id)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// Action Handlers (Resource Level)

// HandleActionListAtResourceRequest handles listing actions at resource level.
func (h *resourceHandler) HandleActionListAtResourceRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rsID := r.PathValue("rsId")
	resourceID := r.PathValue("resourceId")
	limit, offset, svcErr := parsePaginationParams(r.URL.Query())
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	kind, svcErr := parseActionKindParam(r.URL.Query())
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	result, svcErr := h.resourceService.GetActionList(ctx, rsID, &resourceID, kind, limit, offset)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	response := toActionListResponse(result)
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, response)
}

// HandleActionPostAtResourceRequest handles creating an action at resource level.
func (h *resourceHandler) HandleActionPostAtResourceRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rsID := r.PathValue("rsId")
	resourceID := r.PathValue("resourceId")

	req, err := sysutils.DecodeJSONBody[CreateActionRequest](r)
	if err != nil {
		var valErr *sysutils.ValidationError
		if errors.As(err, &valErr) {
			sysutils.WriteStructuredErrorResponse(w, http.StatusBadRequest, "Validation Failed", valErr.Errors)
			return
		}
		handleError(ctx, w, &ErrorInvalidRequestFormat)
		return
	}

	sanitized := sanitizeCreateActionRequest(req)
	serviceReq := providers.Action{
		Name:        sanitized.Name,
		Handle:      sanitized.Handle,
		Description: sanitized.Description,
		Kind:        sanitized.Kind,
	}

	result, svcErr := h.resourceService.CreateAction(ctx, rsID, &resourceID, serviceReq)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	response := toActionResponse(result)
	sysutils.WriteSuccessResponse(ctx, w, http.StatusCreated, response)
}

// HandleActionGetAtResourceRequest handles getting an action at resource level.
func (h *resourceHandler) HandleActionGetAtResourceRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rsID := r.PathValue("rsId")
	resourceID := r.PathValue("resourceId")
	id := r.PathValue("id")

	result, svcErr := h.resourceService.GetAction(ctx, rsID, &resourceID, id)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	response := toActionResponse(result)
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, response)
}

// HandleActionPutAtResourceRequest handles updating an action at resource level.
func (h *resourceHandler) HandleActionPutAtResourceRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rsID := r.PathValue("rsId")
	resourceID := r.PathValue("resourceId")
	id := r.PathValue("id")

	req, err := sysutils.DecodeJSONBody[UpdateActionRequest](r)
	if err != nil {
		handleError(ctx, w, &ErrorInvalidRequestFormat)
		return
	}

	sanitized := sanitizeUpdateActionRequest(req)
	serviceReq := providers.Action{
		Name:        sanitized.Name,
		Description: sanitized.Description,
	}

	result, svcErr := h.resourceService.UpdateAction(ctx, rsID, &resourceID, id, serviceReq)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	response := toActionResponse(result)
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, response)
}

// HandleActionDeleteAtResourceRequest handles deleting an action at resource level.
func (h *resourceHandler) HandleActionDeleteAtResourceRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rsID := r.PathValue("rsId")
	resourceID := r.PathValue("resourceId")
	id := r.PathValue("id")

	svcErr := h.resourceService.DeleteAction(ctx, rsID, &resourceID, id)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// Helper functions

// parsePaginationParams parses 'limit' and 'offset' query parameters.
func parsePaginationParams(query url.Values) (int, int, *tidcommon.ServiceError) {
	limit := serverconst.DefaultPageSize
	offset := 0

	if limitStr := query.Get("limit"); limitStr != "" {
		parsedLimit, err := strconv.Atoi(limitStr)
		if err != nil || parsedLimit < 1 {
			return 0, 0, &ErrorInvalidLimit
		}
		limit = parsedLimit
	}

	if offsetStr := query.Get("offset"); offsetStr != "" {
		parsedOffset, err := strconv.Atoi(offsetStr)
		if err != nil || parsedOffset < 0 {
			return 0, 0, &ErrorInvalidOffset
		}
		offset = parsedOffset
	}

	return limit, offset, nil
}

// parseOUFilter reads the organization unit a listing is narrowed to from an `ouId eq` filter, the only
// filter expression a resource server listing supports. It returns "" without a filter.
func parseOUFilter(query url.Values) (string, *tidcommon.ServiceError) {
	filters, err := filter.ParseEqualityFilterParam(query)
	if err != nil {
		return "", &ErrorInvalidFilter
	}
	ouID, rest, err := filter.SplitOUIDFilter(filters)
	if err != nil || len(rest) > 0 {
		return "", &ErrorInvalidFilter
	}
	return sysutils.SanitizeString(ouID), nil
}

// parseActionKindParam parses the optional 'kind' query parameter for action-list endpoints.
// An omitted parameter yields an empty kind (no filter); any value other than the supported action
// kinds (tool|resource) is rejected with ErrorInvalidRequestFormat.
func parseActionKindParam(query url.Values) (providers.ActionKind, *tidcommon.ServiceError) {
	if !query.Has("kind") {
		return "", nil
	}
	kind := providers.ActionKind(query.Get("kind"))
	if !kind.IsValid() {
		return "", &ErrorInvalidRequestFormat
	}
	return kind, nil
}

// Sharing Policy Handlers

// HandleSharingPolicyPostRequest records a sharing policy on a resource server.
func (h *resourceHandler) HandleSharingPolicyPostRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	wire, ok := sharing.DecodePolicyBody[sharing.PolicyCreateBody](ctx, w, r, ErrorInvalidRequestFormat)
	if !ok {
		return
	}
	req := wire.ToPolicyRequest()
	// A reach not bounded by where the issuer sits is a deployment decision, so this API leaves it to a
	// resource file or an import. An edit may still restate such a section to move its exclusions, and the
	// framework refuses any edit that would introduce one.
	if req.IsDeploymentWide() {
		handleError(ctx, w, &ErrorDeploymentWideSharingNotAllowed)
		return
	}

	policy, svcErr := h.resourceService.CreateSharingPolicy(ctx, r.PathValue("id"), req)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusCreated, sharing.ToPolicyResponse(policy))
}

// HandleSharingPolicyListRequest returns one page of a resource server's sharing policies.
func (h *resourceHandler) HandleSharingPolicyListRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	limit, offset, svcErr := parsePaginationParams(r.URL.Query())
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	resourceServerID := r.PathValue("id")
	list, svcErr := h.resourceService.ListSharingPolicies(ctx, resourceServerID, limit, offset)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}

	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, sharing.ToPolicyListResponse(
		list, "/resource-servers/"+resourceServerID+"/sharing-policies", limit, offset))
}

// HandleSharingPolicyGetRequest returns one of a resource server's sharing policies.
func (h *resourceHandler) HandleSharingPolicyGetRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	policy, svcErr := h.resourceService.GetSharingPolicy(ctx, r.PathValue("id"), r.PathValue("policyId"))
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, sharing.ToPolicyResponse(policy))
}

// HandleSharingPolicyPutRequest replaces a sharing policy's contents.
func (h *resourceHandler) HandleSharingPolicyPutRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	wire, ok := sharing.DecodePolicyBody[sharing.PolicyUpdateBody](ctx, w, r, ErrorInvalidRequestFormat)
	if !ok {
		return
	}

	policy, svcErr := h.resourceService.UpdateSharingPolicy(
		ctx, r.PathValue("id"), r.PathValue("policyId"), wire.ToPolicyRequest())
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, sharing.ToPolicyResponse(policy))
}

// HandleSharingPolicyDeleteRequest removes a sharing policy.
func (h *resourceHandler) HandleSharingPolicyDeleteRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	if svcErr := h.resourceService.DeleteSharingPolicy(
		ctx, r.PathValue("id"), r.PathValue("policyId")); svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// HandleOverlayRuleGetRequest answers whether the organization unit named in ouId owns the resource server or
// is shared it, and which policies reached it.
func (h *resourceHandler) HandleOverlayRuleGetRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	overlay, svcErr := h.resourceService.ResolveSharingOverlay(
		ctx, r.PathValue("id"), r.URL.Query().Get("ouId"))
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, sharing.ToResolvedOverlayResponse(overlay))
}

// handleError writes an error response based on the provided service error.
func handleError(ctx context.Context, w http.ResponseWriter, svcErr *tidcommon.ServiceError) {
	statusCode := http.StatusInternalServerError
	if svcErr.Type == tidcommon.ClientErrorType {
		switch svcErr.Code {
		case ErrorResourceServerNotFound.Code, ErrorResourceNotFound.Code, ErrorActionNotFound.Code,
			ErrorSharingPolicyNotFound.Code, ErrorResourceServerNotSharedToOU.Code:
			statusCode = http.StatusNotFound
		case ErrorNameConflict.Code, ErrorHandleConflict.Code, ErrorIdentifierConflict.Code,
			ErrorSharingPolicyExists.Code, ErrorSharingPolicyVersionMismatch.Code:
			statusCode = http.StatusConflict
		case tidcommon.ErrorUnauthorized.Code:
			statusCode = http.StatusForbidden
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

// Sanitization functions

// sanitizeCreateResourceServerRequest sanitizes input for creating a resource server.
func sanitizeCreateResourceServerRequest(req *CreateResourceServerRequest) CreateResourceServerRequest {
	return CreateResourceServerRequest{
		Name:                    sysutils.SanitizeString(req.Name),
		Description:             sysutils.SanitizeString(req.Description),
		Identifier:              sysutils.SanitizeString(req.Identifier),
		Type:                    req.Type,
		OUID:                    sysutils.SanitizeString(req.OUID),
		ProjectID:               sysutils.SanitizeString(req.ProjectID),
		Delimiter:               sysutils.SanitizeString(req.Delimiter),
		HierarchicalPermissions: req.HierarchicalPermissions,
	}
}

// sanitizeUpdateResourceServerRequest sanitizes input for updating a resource server.
func sanitizeUpdateResourceServerRequest(req *UpdateResourceServerRequest) UpdateResourceServerRequest {
	return UpdateResourceServerRequest{
		Name:                sysutils.SanitizeString(req.Name),
		Description:         sysutils.SanitizeString(req.Description),
		Identifier:          sysutils.SanitizeString(req.Identifier),
		OUID:                sysutils.SanitizeString(req.OUID),
		ProjectID:           sysutils.SanitizeString(req.ProjectID),
		AuthorizationEngine: sanitizeAuthorizationEngine(req.AuthorizationEngine),
	}
}

// sanitizeAuthorizationEngine sanitizes user-controlled authorization engine identifiers.
func sanitizeAuthorizationEngine(engine providers.AuthorizationEngineConfig) providers.AuthorizationEngineConfig {
	engine.Type = sysutils.SanitizeString(engine.Type)
	engine.Properties.PDPConnectionID = sysutils.SanitizeString(engine.Properties.PDPConnectionID)
	return engine
}

// sanitizeCreateResourceRequest sanitizes input for creating a resource.
func sanitizeCreateResourceRequest(req *CreateResourceRequest) CreateResourceRequest {
	sanitized := CreateResourceRequest{
		Name:        sysutils.SanitizeString(req.Name),
		Handle:      sysutils.SanitizeString(req.Handle),
		Description: sysutils.SanitizeString(req.Description),
		Parent:      nil,
	}

	if req.Parent != nil {
		sanitizedParent := sysutils.SanitizeString(*req.Parent)
		sanitized.Parent = &sanitizedParent
	}

	return sanitized
}

// sanitizeUpdateResourceRequest sanitizes input for updating a resource.
func sanitizeUpdateResourceRequest(req *UpdateResourceRequest) UpdateResourceRequest {
	return UpdateResourceRequest{
		Name:        sysutils.SanitizeString(req.Name),
		Description: sysutils.SanitizeString(req.Description),
	}
}

// sanitizeCreateActionRequest sanitizes input for creating an action.
func sanitizeCreateActionRequest(req *CreateActionRequest) CreateActionRequest {
	return CreateActionRequest{
		Name:        sysutils.SanitizeString(req.Name),
		Handle:      sysutils.SanitizeString(req.Handle),
		Description: sysutils.SanitizeString(req.Description),
		Kind:        req.Kind,
	}
}

// sanitizeUpdateActionRequest sanitizes input for updating an action.
func sanitizeUpdateActionRequest(req *UpdateActionRequest) UpdateActionRequest {
	return UpdateActionRequest{
		Name:        sysutils.SanitizeString(req.Name),
		Description: sysutils.SanitizeString(req.Description),
	}
}

// Response transformation functions

// toResourceServerResponse transforms a providers.ResourceServer to ResourceServerResponse.
func toResourceServerResponse(rs *providers.ResourceServer) *ResourceServerResponse {
	resType := rs.Type
	if resType == "" {
		resType = providers.ResourceServerTypeCustom
	}
	return &ResourceServerResponse{
		ID:                      rs.ID,
		Name:                    rs.Name,
		Description:             rs.Description,
		Identifier:              rs.Identifier,
		Type:                    resType,
		OUID:                    rs.OUID,
		ProjectID:               rs.ProjectID,
		Delimiter:               rs.Delimiter,
		HierarchicalPermissions: rs.HierarchicalPermissions,
		AuthorizationEngine:     rs.AuthorizationEngine,
		IsReadOnly:              rs.IsReadOnly,
		IsOwnedByOU:             rs.IsOwnedByOU,
	}
}

// toResourceServerListResponse transforms a ResourceServerList to ResourceServerListResponse.
func toResourceServerListResponse(list *ResourceServerList) *ResourceServerListResponse {
	resourceServers := make([]ResourceServerResponse, len(list.ResourceServers))
	for i, rs := range list.ResourceServers {
		resourceServers[i] = *toResourceServerResponse(&rs)
	}

	links := make([]LinkResponse, len(list.Links))
	for i, link := range list.Links {
		links[i] = LinkResponse(link)
	}

	return &ResourceServerListResponse{
		TotalResults:    list.TotalResults,
		StartIndex:      list.StartIndex,
		Count:           list.Count,
		ResourceServers: resourceServers,
		Links:           links,
	}
}

// toResourceResponse transforms a providers.Resource to ResourceResponse.
func toResourceResponse(res *providers.Resource) *ResourceResponse {
	return &ResourceResponse{
		ID:          res.ID,
		Name:        res.Name,
		Handle:      res.Handle,
		Description: res.Description,
		Parent:      res.Parent,
		Permission:  res.Permission,
	}
}

// toResourceListResponse transforms a ResourceList to ResourceListResponse.
func toResourceListResponse(list *ResourceList) *ResourceListResponse {
	resources := make([]ResourceResponse, len(list.Resources))
	for i, res := range list.Resources {
		resources[i] = *toResourceResponse(&res)
	}

	links := make([]LinkResponse, len(list.Links))
	for i, link := range list.Links {
		links[i] = LinkResponse(link)
	}

	return &ResourceListResponse{
		TotalResults: list.TotalResults,
		StartIndex:   list.StartIndex,
		Count:        list.Count,
		Resources:    resources,
		Links:        links,
	}
}

// toActionResponse transforms an providers.Action to ActionResponse.
func toActionResponse(action *providers.Action) *ActionResponse {
	return &ActionResponse{
		ID:          action.ID,
		Name:        action.Name,
		Handle:      action.Handle,
		Description: action.Description,
		Permission:  action.Permission,
		Kind:        action.Kind,
	}
}

// toActionListResponse transforms an ActionList to ActionListResponse.
func toActionListResponse(list *ActionList) *ActionListResponse {
	actions := make([]ActionResponse, len(list.Actions))
	for i, action := range list.Actions {
		actions[i] = *toActionResponse(&action)
	}

	links := make([]LinkResponse, len(list.Links))
	for i, link := range list.Links {
		links[i] = LinkResponse(link)
	}

	return &ActionListResponse{
		TotalResults: list.TotalResults,
		StartIndex:   list.StartIndex,
		Count:        list.Count,
		Actions:      actions,
		Links:        links,
	}
}
