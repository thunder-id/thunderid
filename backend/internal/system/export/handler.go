// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package export

import (
	"context"
	"net/http"
	"strings"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/error/apierror"
	"github.com/thunder-id/thunderid/internal/system/log"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
)

// exportHandler defines the handler for managing export API requests.
type exportHandler struct {
	service ExportServiceInterface
}

func newExportHandler(service ExportServiceInterface) *exportHandler {
	return &exportHandler{
		service: service,
	}
}

// HandleExportJSONRequest handles the export request and returns JSON with files.
func (eh *exportHandler) HandleExportRequest(w http.ResponseWriter, r *http.Request) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "ExportHandler"))

	exportRequest, err := sysutils.DecodeJSONBody[ExportRequest](r)
	if err != nil {
		errResp := apierror.ErrorResponse{
			Code:        ErrorInvalidRequest.Code,
			Message:     ErrorInvalidRequest.Error,
			Description: ErrorInvalidRequest.ErrorDescription,
		}
		sysutils.WriteErrorResponse(r.Context(), w, http.StatusBadRequest, errResp)
		return
	}

	// Export resources using the export service
	exportResponse, svcErr := eh.service.ExportResources(r.Context(), exportRequest)
	if svcErr != nil {
		if svcErr.Type == tidcommon.ServerErrorType {
			logger.Error(r.Context(), "Error exporting resources", log.Any("serviceError", svcErr))
		}
		eh.handleError(r.Context(), w, svcErr)
		return
	}

	jsonResponse := JSONExportResponse{EnvironmentVariables: ""}
	if exportRequest.Options != nil && exportRequest.Options.ValueReferences {
		jsonResponse.Files = exportResponse.Files
		jsonResponse.Summary = exportResponse.Summary
	} else {
		jsonResponse.Resources = buildCombinedResources(exportResponse.Files)
		// The resources that could not be exported are reported, so a caller can tell a partial export.
		if exportResponse.Summary != nil && len(exportResponse.Summary.Errors) > 0 {
			jsonResponse.Summary = exportResponse.Summary
		}
	}
	if exportResponse.EnvFile != nil {
		jsonResponse.EnvironmentVariables = exportResponse.EnvFile.Content
	}

	// The environment variables carry exported secrets in plain text, so no cache may keep them.
	w.Header().Set(serverconst.CacheControlHeaderName, serverconst.CacheControlNoStore)
	sysutils.WriteSuccessResponse(r.Context(), w, http.StatusOK, jsonResponse)
}

func buildCombinedResources(files []ExportFile) string {
	var builder strings.Builder

	for i, file := range files {
		if i > 0 {
			builder.WriteString("\n---\n")
		}
		builder.WriteString("# File: ")
		builder.WriteString(file.FileName)
		builder.WriteString("\n")
		builder.WriteString(file.Content)
	}

	return builder.String()
}

// combinedFileSeparator is what buildCombinedResources puts between two files and the start of the second.
const combinedFileSeparator = "\n---\n# File: "

// SplitCombinedResources reads the files of a combined export, as buildCombinedResources writes them,
// back into their names and contents.
func SplitCombinedResources(resources string) []ExportFile {
	if resources == "" {
		return nil
	}
	parts := strings.Split(strings.TrimPrefix(resources, "# File: "), combinedFileSeparator)
	files := make([]ExportFile, 0, len(parts))
	for _, part := range parts {
		name, content, _ := strings.Cut(part, "\n")
		files = append(files, ExportFile{FileName: name, Content: content, Size: int64(len(content))})
	}
	return files
}

// handleError handles service errors and sends appropriate HTTP responses.
func (eh *exportHandler) handleError(ctx context.Context, w http.ResponseWriter, svcErr *tidcommon.ServiceError) {
	statusCode := http.StatusInternalServerError
	switch {
	case svcErr.Code == ErrorValueReferencesNeedManagementKey.Code ||
		svcErr.Code == ErrorManagementKeyNeedsValueReferences.Code ||
		svcErr.Code == ErrorDefaultGatewayDeniedExport.Code:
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
