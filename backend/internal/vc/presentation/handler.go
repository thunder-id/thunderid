// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package presentation

import (
	"context"
	"net/http"
	"strings"

	"github.com/thunder-id/thunderid/internal/system/error/apierror"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

const (
	definitionsPath = "/openid4vp/presentation-definitions"
	// projectIDQueryParam is the list query parameter that names a project.
	projectIDQueryParam = "projectId"
)

// definitionHandler serves the management API for presentation definitions.
type definitionHandler struct {
	service PresentationDefinitionServiceInterface
}

// newDefinitionHandler builds the presentation-definition management HTTP handler.
func newDefinitionHandler(service PresentationDefinitionServiceInterface) *definitionHandler {
	return &definitionHandler{service: service}
}

// detail builds the response of a presentation definition, with whether it can sign users in.
func (h *definitionHandler) detail(ctx context.Context, dto *PresentationDefinitionDTO) (
	presentationDefinitionResponse, *tidcommon.ServiceError) {
	resolved, svcErr := h.service.ResolveIssuers(ctx, dto)
	if svcErr != nil {
		return presentationDefinitionResponse{}, svcErr
	}
	return toResponse(*dto, resolved.CanSignIn), nil
}

// writtenDetail builds the response of a presentation definition that was just created or updated. The write has
// already succeeded, so a failed issuer lookup reports canSignIn false rather than an error that reads as a failed
// write. A read reports the failure.
func (h *definitionHandler) writtenDetail(ctx context.Context,
	dto *PresentationDefinitionDTO) presentationDefinitionResponse {
	if response, svcErr := h.detail(ctx, dto); svcErr == nil {
		return response
	}
	return toResponse(*dto, false)
}

// HandleCreate creates a presentation definition.
func (h *definitionHandler) HandleCreate(w http.ResponseWriter, r *http.Request) {
	req, err := sysutils.DecodeJSONBody[presentationDefinitionRequest](r)
	if err != nil {
		writeDefinitionError(r.Context(), w, &ErrorDefinitionInvalidRequest)
		return
	}
	created, svcErr := h.service.CreatePresentationDefinition(r.Context(), requestToDTO(req))
	if svcErr != nil {
		writeDefinitionError(r.Context(), w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(r.Context(), w, http.StatusCreated, h.writtenDetail(r.Context(), created))
}

// HandleList returns a minimal summary of the presentation definitions for the organization view, or of a
// project's when the projectId query parameter names one.
func (h *definitionHandler) HandleList(w http.ResponseWriter, r *http.Request) {
	var summaries []PresentationDefinitionList
	var svcErr *tidcommon.ServiceError
	if query := r.URL.Query(); query.Has(projectIDQueryParam) {
		summaries, svcErr = h.service.ListPresentationDefinitionSummariesByProject(r.Context(),
			sysutils.SanitizeString(query.Get(projectIDQueryParam)))
	} else {
		includeAll, parseErr := sysutils.ParseIncludeAllQueryParam(query)
		if parseErr != nil {
			writeDefinitionError(r.Context(), w, &ErrorInvalidIncludeAll)
			return
		}
		summaries, svcErr = h.service.ListOrganizationPresentationDefinitionSummaries(r.Context(), includeAll)
	}
	if svcErr != nil {
		writeDefinitionError(r.Context(), w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(r.Context(), w, http.StatusOK, summaries)
}

// HandleGet returns a single presentation definition.
func (h *definitionHandler) HandleGet(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeDefinitionError(r.Context(), w, &ErrorDefinitionInvalidRequest)
		return
	}
	dto, svcErr := h.service.GetPresentationDefinition(r.Context(), id)
	if svcErr != nil {
		writeDefinitionError(r.Context(), w, svcErr)
		return
	}
	response, svcErr := h.detail(r.Context(), dto)
	if svcErr != nil {
		writeDefinitionError(r.Context(), w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(r.Context(), w, http.StatusOK, response)
}

// HandleUpdate updates a presentation definition.
func (h *definitionHandler) HandleUpdate(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeDefinitionError(r.Context(), w, &ErrorDefinitionInvalidRequest)
		return
	}
	req, err := sysutils.DecodeJSONBody[presentationDefinitionRequest](r)
	if err != nil {
		writeDefinitionError(r.Context(), w, &ErrorDefinitionInvalidRequest)
		return
	}
	updated, svcErr := h.service.UpdatePresentationDefinition(r.Context(), id, requestToDTO(req))
	if svcErr != nil {
		writeDefinitionError(r.Context(), w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(r.Context(), w, http.StatusOK, h.writtenDetail(r.Context(), updated))
}

// HandleDelete deletes a presentation definition.
func (h *definitionHandler) HandleDelete(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeDefinitionError(r.Context(), w, &ErrorDefinitionInvalidRequest)
		return
	}
	if svcErr := h.service.DeletePresentationDefinition(r.Context(), id); svcErr != nil {
		writeDefinitionError(r.Context(), w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(r.Context(), w, http.StatusNoContent, nil)
}

// requestToDTO maps and sanitizes an API request to a managed DTO.
func requestToDTO(req *presentationDefinitionRequest) *PresentationDefinitionDTO {
	return &PresentationDefinitionDTO{
		Handle:          sysutils.SanitizeString(req.Handle),
		OUID:            sysutils.SanitizeString(req.OUID),
		ProjectID:       sysutils.SanitizeString(req.ProjectID),
		Name:            sysutils.SanitizeString(req.Name),
		Description:     sysutils.SanitizeString(req.Description),
		VCT:             sysutils.SanitizeString(req.VCT),
		Format:          sysutils.SanitizeString(req.Format),
		RequestedClaims: sanitizeStrings(req.RequestedClaims),
		MandatoryClaims: sanitizeStrings(req.MandatoryClaims),
		OptionalClaims:  sanitizeStrings(req.OptionalClaims),
		ClaimValues:     sanitizeClaimValues(req.ClaimValues),
		TrustedIssuers:  sanitizeStrings(req.TrustedIssuers),
	}
}

// sanitizeStrings returns a new slice with each input string sanitized.
func sanitizeStrings(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		out = append(out, sysutils.SanitizeString(s))
	}
	return out
}

// sanitizeClaimValues sanitizes claim path keys and their allowed values,
// dropping empty values and any entry left with no path or no values.
func sanitizeClaimValues(in map[string][]string) map[string][]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string][]string, len(in))
	for path, values := range in {
		cleanPath := sysutils.SanitizeString(path)
		if cleanPath == "" {
			continue
		}
		cleanValues := make([]string, 0, len(values))
		for _, v := range values {
			if s := sysutils.SanitizeString(v); s != "" {
				cleanValues = append(cleanValues, s)
			}
		}
		if len(cleanValues) > 0 {
			out[cleanPath] = cleanValues
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// writeDefinitionError maps a service error to an HTTP status and writes the corresponding error response.
func writeDefinitionError(ctx context.Context, w http.ResponseWriter, svcErr *tidcommon.ServiceError) {
	status := http.StatusInternalServerError
	if svcErr.Type == tidcommon.ClientErrorType {
		status = definitionClientErrorStatus(svcErr.Code)
	}
	sysutils.WriteErrorResponse(ctx, w, status, apierror.ErrorResponse{
		Code:        svcErr.Code,
		Message:     svcErr.Error,
		Description: svcErr.ErrorDescription,
	})
}
