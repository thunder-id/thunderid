// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package credential

import (
	"context"
	"net/http"
	"strings"

	"github.com/thunder-id/thunderid/internal/system/error/apierror"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

const (
	configurationsPath = "/openid4vci/credential-configurations"
	// projectIDQueryParam is the list query parameter that names a project.
	projectIDQueryParam = "projectId"
)

// configurationHandler serves the management API for credential configurations.
type configurationHandler struct {
	service CredentialConfigurationServiceInterface
}

// newConfigurationHandler builds the credential-configuration management handler.
func newConfigurationHandler(service CredentialConfigurationServiceInterface) *configurationHandler {
	return &configurationHandler{service: service}
}

// HandleCreate creates a credential configuration.
func (h *configurationHandler) HandleCreate(w http.ResponseWriter, r *http.Request) {
	req, err := sysutils.DecodeJSONBody[credentialConfigurationRequest](r)
	if err != nil {
		writeConfigurationError(r.Context(), w, &ErrorConfigurationInvalidRequest)
		return
	}
	created, svcErr := h.service.CreateCredentialConfiguration(r.Context(), requestToDTO(req))
	if svcErr != nil {
		writeConfigurationError(r.Context(), w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(r.Context(), w, http.StatusCreated, toResponse(*created))
}

// HandleList returns a minimal summary of the credential configurations for the organization view, or of a
// project's when the projectId query parameter names one.
func (h *configurationHandler) HandleList(w http.ResponseWriter, r *http.Request) {
	var summaries []CredentialConfigurationList
	var svcErr *tidcommon.ServiceError
	if query := r.URL.Query(); query.Has(projectIDQueryParam) {
		summaries, svcErr = h.service.ListCredentialConfigurationSummariesByProject(r.Context(),
			sysutils.SanitizeString(query.Get(projectIDQueryParam)))
	} else {
		includeAll, parseErr := sysutils.ParseIncludeAllQueryParam(query)
		if parseErr != nil {
			writeConfigurationError(r.Context(), w, &ErrorInvalidIncludeAll)
			return
		}
		summaries, svcErr = h.service.ListOrganizationCredentialConfigurationSummaries(r.Context(), includeAll)
	}
	if svcErr != nil {
		writeConfigurationError(r.Context(), w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(r.Context(), w, http.StatusOK, summaries)
}

// HandleGet returns a single credential configuration.
func (h *configurationHandler) HandleGet(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeConfigurationError(r.Context(), w, &ErrorConfigurationInvalidRequest)
		return
	}
	dto, svcErr := h.service.GetCredentialConfiguration(r.Context(), id)
	if svcErr != nil {
		writeConfigurationError(r.Context(), w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(r.Context(), w, http.StatusOK, toResponse(*dto))
}

// HandleUpdate updates a credential configuration.
func (h *configurationHandler) HandleUpdate(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeConfigurationError(r.Context(), w, &ErrorConfigurationInvalidRequest)
		return
	}
	req, err := sysutils.DecodeJSONBody[credentialConfigurationRequest](r)
	if err != nil {
		writeConfigurationError(r.Context(), w, &ErrorConfigurationInvalidRequest)
		return
	}
	updated, svcErr := h.service.UpdateCredentialConfiguration(r.Context(), id, requestToDTO(req))
	if svcErr != nil {
		writeConfigurationError(r.Context(), w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(r.Context(), w, http.StatusOK, toResponse(*updated))
}

// HandleDelete deletes a credential configuration.
func (h *configurationHandler) HandleDelete(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeConfigurationError(r.Context(), w, &ErrorConfigurationInvalidRequest)
		return
	}
	if svcErr := h.service.DeleteCredentialConfiguration(r.Context(), id); svcErr != nil {
		writeConfigurationError(r.Context(), w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(r.Context(), w, http.StatusNoContent, nil)
}

// requestToDTO maps and sanitizes an API request to a managed DTO.
func requestToDTO(req *credentialConfigurationRequest) *CredentialConfigurationDTO {
	return &CredentialConfigurationDTO{
		Handle:               sysutils.SanitizeString(req.Handle),
		OUID:                 sysutils.SanitizeString(req.OUID),
		ProjectID:            sysutils.SanitizeString(req.ProjectID),
		Name:                 sysutils.SanitizeString(req.Name),
		Description:          sysutils.SanitizeString(req.Description),
		Format:               sysutils.SanitizeString(req.Format),
		VCT:                  sysutils.SanitizeString(req.VCT),
		Claims:               sanitizeClaims(req.Claims),
		Display:              sanitizeDisplay(req.Display),
		ValiditySeconds:      req.ValiditySeconds,
		TxCode:               sanitizeTxCode(req.TxCode),
		PreAuthorizedEnabled: req.PreAuthorizedEnabled,
	}
}

// sanitizeTxCode sanitizes the transaction code setting, keeping an absent one absent.
func sanitizeTxCode(txCode *string) *string {
	if txCode == nil {
		return nil
	}
	sanitized := sysutils.SanitizeString(*txCode)
	return &sanitized
}

// sanitizeClaims trims claim names and display names. Entries left without a name are kept so
// that validation rejects them, rather than silently dropping part of the submitted configuration.
func sanitizeClaims(in []ClaimMapping) []ClaimMapping {
	if len(in) == 0 {
		return nil
	}
	out := make([]ClaimMapping, 0, len(in))
	for _, c := range in {
		out = append(out, ClaimMapping{
			Name:        sysutils.SanitizeString(c.Name),
			DisplayName: sysutils.SanitizeString(c.DisplayName),
		})
	}
	return out
}

// sanitizeDisplay trims the display fields, returning nil when all are empty.
func sanitizeDisplay(in *CredentialDisplay) *CredentialDisplay {
	if in == nil {
		return nil
	}
	d := CredentialDisplay{
		Locale:  sysutils.SanitizeString(in.Locale),
		LogoURI: sysutils.SanitizeString(in.LogoURI),
	}
	if d.Locale == "" && d.LogoURI == "" {
		return nil
	}
	return &d
}

// writeConfigurationError writes a service error to the response with the appropriate HTTP status code.
func writeConfigurationError(ctx context.Context, w http.ResponseWriter, svcErr *tidcommon.ServiceError) {
	status := http.StatusInternalServerError
	if svcErr.Type == tidcommon.ClientErrorType {
		status = configurationClientErrorStatus(svcErr.Code)
	}
	sysutils.WriteErrorResponse(ctx, w, status, apierror.ErrorResponse{
		Code:        svcErr.Code,
		Message:     svcErr.Error,
		Description: svcErr.ErrorDescription,
	})
}
