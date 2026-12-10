// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/export"
	"github.com/thunder-id/thunderid/internal/system/log"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// IDs of the resources a data plane bootstraps, defined in cmd/server/bootstrap/01-default-resources.yaml.
const (
	bootstrapAdminUserID          = "01900000-0000-7000-8000-000000000030"
	bootstrapAdministratorsGroup  = "01900000-0000-7000-8000-000000000040"
	bootstrapAdministratorRoleID  = "01900000-0000-7000-8000-000000000050"
	bootstrapConsoleApplicationID = "01900000-0000-7000-8000-000000000060"
	// quickstartConsoleApplicationID is the Admin Console application the quickstart's data plane adds,
	// defined in quickstart/bootstrap/dp/04-quickstart-admin-console.yaml.
	quickstartConsoleApplicationID = "01900000-0000-7000-8000-0000000000f1"
)

// IDs of the resources a default gateway signs operators in to the control plane with. The resource server
// is defined in cmd/cpserver/idp-bootstrap, the application and role in quickstart/bootstrap/cp-sign-in.
const (
	controlPlaneResourceServerID     = "01900000-0000-7000-8000-000000000021"
	controlPlaneConsoleApplicationID = "01900000-0000-7000-8000-0000000000f2"
	controlPlaneAdministratorRoleID  = "01900000-0000-7000-8000-0000000000f6"
)

// deploymentAdministrationIDs are the resources every data plane bootstraps to administer itself: the
// System resource server, the admin user, the Administrators group, the Administrator role and the
// Console application, and the quickstart's Admin Console application. Each gateway keeps its own, so a
// version never carries them, and a resource that names one resolves on a gateway to that gateway's own
// copy.
var deploymentAdministrationIDs = map[string]bool{
	constants.SystemResourceServerID: true,
	bootstrapAdminUserID:             true,
	bootstrapAdministratorsGroup:     true,
	bootstrapAdministratorRoleID:     true,
	bootstrapConsoleApplicationID:    true,
	quickstartConsoleApplicationID:   true,
}

// controlPlaneSignInIDs are the resources a default gateway signs operators in to the control plane
// with: the Control Plane resource server, the Control Plane Console application and the Control Plane
// Administrator role. No other gateway has them, so a version never carries them or anything naming one.
var controlPlaneSignInIDs = map[string]bool{
	controlPlaneResourceServerID:     true,
	controlPlaneConsoleApplicationID: true,
	controlPlaneAdministratorRoleID:  true,
}

// keepOutOfVersions leaves out of an export the resources no version carries, and names each kept
// resource that names a Control Plane sign-in resource, which no other gateway could resolve.
func keepOutOfVersions(exported *export.ExportResponse) (*export.ExportResponse, []string) {
	kept := *exported
	kept.Files = make([]export.ExportFile, 0, len(exported.Files))
	var namesSignIn []string
	for _, file := range exported.Files {
		if deploymentAdministrationIDs[file.ResourceID] || controlPlaneSignInIDs[file.ResourceID] {
			continue
		}
		kept.Files = append(kept.Files, file)
		for id := range controlPlaneSignInIDs {
			if strings.Contains(file.Content, id) {
				namesSignIn = append(namesSignIn, file.ResourceType+"/"+file.ResourceID)
				break
			}
		}
	}
	return &kept, namesSignIn
}

// signInNamedError is the refusal of a capture that would carry resources naming a Control Plane
// sign-in resource, each named.
func signInNamedError(places []string) *tidcommon.ServiceError {
	return ErrorCaptureNamesSignIn.WithParams(map[string]string{"places": strings.Join(places, ", ")})
}

// gatewayExportClientInterface reads a gateway's configuration through its export, presenting its key.
type gatewayExportClientInterface interface {
	// Export asks the gateway for the resources the request names and answers with each one's document.
	Export(ctx context.Context, gw *Gateway, key string, req *export.ExportRequest) (*export.ExportResponse, error)
}

// defaultGatewayReader reads the configuration a version captures from the default gateway, where it is
// authored, through the gateway's export of value references.
type defaultGatewayReader struct {
	gateways storeInterface
	client   gatewayExportClientInterface
	logger   *log.Logger
}

// newDefaultGatewayReader reads the configuration a version captures from the default gateway among
// gateways, calling it through client.
func newDefaultGatewayReader(gateways storeInterface, client gatewayExportClientInterface) *defaultGatewayReader {
	return &defaultGatewayReader{gateways: gateways, client: client,
		logger: log.GetLogger().With(log.String(log.LoggerKeyComponentName, "DefaultGatewayReader"))}
}

// ReadResources exports the resources a request names from the default gateway, each value written as a
// reference.
func (r *defaultGatewayReader) ReadResources(ctx context.Context, request *export.ExportRequest) (
	*export.ExportResponse, *tidcommon.ServiceError) {
	gw, svcErr := r.source(ctx)
	if svcErr != nil {
		return nil, svcErr
	}
	key, svcErr := reveal(ctx, r.logger, gw.Key)
	if svcErr != nil {
		return nil, svcErr
	}
	asked := *request
	options := export.ExportOptions{}
	if request.Options != nil {
		options = *request.Options
	}
	options.ValueReferences = true
	asked.Options = &options

	exported, err := r.client.Export(ctx, gw, key, &asked)
	if err != nil {
		var refusal *exportRefusal
		switch {
		case errors.Is(err, errExportTooLarge):
			r.logger.Warn(ctx, "The default gateway's export is larger than a version may hold",
				log.String("gatewayID", gw.ID))
			return nil, &ErrorExportTooLarge
		case errors.As(err, &refusal):
			return nil, r.refused(ctx, gw, refusal)
		}
		r.logger.Error(ctx, "Failed to export from the default gateway", log.String("gatewayID", gw.ID),
			log.Error(err))
		return nil, unreachable(err)
	}
	return exported, nil
}

// refused reads what the default gateway answered an export with. Only a refusal of the key is the
// source's refusal; a selection the gateway could not export is the caller's to correct, and any other
// answer is the gateway failing, as an import to one is reported.
func (r *defaultGatewayReader) refused(ctx context.Context, gw *Gateway,
	refusal *exportRefusal) *tidcommon.ServiceError {
	r.logger.Warn(ctx, "The default gateway refused the export a version is captured from",
		log.String("gatewayID", gw.ID), log.Int("status", refusal.status), log.String("code", refusal.code))
	switch {
	case refusal.status == http.StatusUnauthorized || refusal.status == http.StatusForbidden:
		return ErrorSourceRefusedExport.WithParams(map[string]string{"reason": refusal.Error()})
	case refusal.code == export.ErrorNoResourcesFound.Code:
		return &ErrorNothingToCapture
	case refusal.status >= http.StatusBadRequest && refusal.status < http.StatusInternalServerError:
		return ErrorSourceRejectedSelection.WithParams(map[string]string{"reason": refusal.Error()})
	}
	return &ErrorGatewayUnreachable
}

// source reads the default gateway with its stored key.
func (r *defaultGatewayReader) source(ctx context.Context) (*Gateway, *tidcommon.ServiceError) {
	gateways, err := r.gateways.List(ctx)
	if err != nil {
		r.logger.Error(ctx, "Failed to read the gateways", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	for _, gw := range gateways {
		if gw.IsDefault {
			return findGateway(ctx, r.gateways, r.logger, gw.ID)
		}
	}
	return nil, &ErrorNoSourceGateway
}
