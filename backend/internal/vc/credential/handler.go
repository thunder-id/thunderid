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
		Handle:          sysutils.SanitizeString(req.Handle),
		OUID:            sysutils.SanitizeString(req.OUID),
		ProjectID:       sysutils.SanitizeString(req.ProjectID),
		Name:            sysutils.SanitizeString(req.Name),
		Description:     sysutils.SanitizeString(req.Description),
		Format:          sysutils.SanitizeString(req.Format),
		VCT:             sysutils.SanitizeString(req.VCT),
		Claims:          sanitizeClaims(req.Claims),
		Display:         sanitizeDisplay(req.Display),
		ValiditySeconds: req.ValiditySeconds,
		// Parsed by the service, which refuses an unknown one.
		ConformanceProfile: sysutils.SanitizeString(req.ConformanceProfile),
		TxCode:             sysutils.SanitizeString(req.TxCode),
		TxCodeChannel:      sysutils.SanitizeString(req.TxCodeChannel),
	}
}

// sanitizeClaims trims claim names and display names, translations included. Entries left without a
// name are kept so that validation rejects them, rather than silently dropping part of the submitted
// configuration.
func sanitizeClaims(in []ClaimMapping) []ClaimMapping {
	if len(in) == 0 {
		return nil
	}
	out := make([]ClaimMapping, 0, len(in))
	for _, c := range in {
		out = append(out, ClaimMapping{
			Name:                  sysutils.SanitizeString(c.Name),
			DisplayName:           sysutils.SanitizeString(c.DisplayName),
			LocalizedDisplayNames: sanitizeLocalizedNames(c.LocalizedDisplayNames),
		})
	}
	return out
}

// sanitizeLocalizedNames trims each locale and name, returning nil when there are none. Empty entries
// are kept so that validation rejects them.
func sanitizeLocalizedNames(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for locale, name := range in {
		out[sysutils.SanitizeString(locale)] = sysutils.SanitizeString(name)
	}
	return out
}

// sanitizeDisplay trims the display fields, translations included, returning nil when all are empty.
func sanitizeDisplay(in *CredentialDisplay) *CredentialDisplay {
	if in == nil {
		return nil
	}
	d := CredentialDisplay{
		Locale:             sysutils.SanitizeString(in.Locale),
		LogoURI:            sysutils.SanitizeString(in.LogoURI),
		LogoAltText:        sysutils.SanitizeString(in.LogoAltText),
		BackgroundColor:    sysutils.SanitizeString(in.BackgroundColor),
		BackgroundImageURI: sysutils.SanitizeString(in.BackgroundImageURI),
		TextColor:          sysutils.SanitizeString(in.TextColor),
	}
	for _, loc := range in.Localizations {
		d.Localizations = append(d.Localizations, LocalizedDisplay{
			Locale:      sysutils.SanitizeString(loc.Locale),
			Name:        sysutils.SanitizeString(loc.Name),
			Description: sysutils.SanitizeString(loc.Description),
		})
	}
	if d.Locale == "" && d.LogoURI == "" && d.LogoAltText == "" && d.BackgroundColor == "" &&
		d.BackgroundImageURI == "" && d.TextColor == "" && len(d.Localizations) == 0 {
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
