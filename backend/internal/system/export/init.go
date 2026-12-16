// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package export provides functionality for exporting various resource configurations.
package export

import (
	"net/http"

	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/middleware"
)

// Initialize initializes the export service and registers its routes.
//
// style is the plane's, and is why there are two call sites rather than a configured value: a data
// plane holds its own configuration and exports it with the values alongside, while a control plane
// holds only references to values a data plane keeps and has nothing to put beside the document.
//
// bus is required: the service publishes the audit event of every export request on it. projects checks the
// project an export is limited to; a deployment that serves no projects passes nil, and refuses such an
// export.
func Initialize(mux *http.ServeMux, exporters []declarativeresource.ResourceExporter,
	style PlaceholderStyle, bus eventbus.EventBusInterface, projects projectChecker,
	runtime RuntimeSource) (ExportServiceInterface, error) {
	if bus == nil {
		return nil, errNilEventBus
	}
	parameterizerInstance := newParameterizer(templatingRules{}, style)
	for _, exporter := range exporters {
		if writer, ok := exporter.(declarativeresource.ReferenceWriter); ok {
			writer.WriteValueReferences(style == ValueReferences)
		}
	}

	// Create the export service with exporters
	exportService := newExportService(exporters, parameterizerInstance, bus, projects, runtime)

	// Create the handler
	exportHandler := newExportHandler(exportService)

	// Register routes
	registerRoutes(mux, exportHandler)

	return exportService, nil
}

func registerRoutes(mux *http.ServeMux, exportHandler *exportHandler) {
	opts := middleware.CORSOptions{
		AllowedMethods:   []string{"POST"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}

	// JSON export endpoint
	mux.HandleFunc(middleware.WithCORS("POST /export",
		exportHandler.HandleExportRequest, opts))

	mux.HandleFunc(middleware.WithCORS("OPTIONS /export",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, opts))
}
