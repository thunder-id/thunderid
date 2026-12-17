// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"errors"
	"net/http"

	"github.com/thunder-id/thunderid/internal/system/export"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/security"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// defaultGatewayClientInterface calls the default gateway's export, import and lists as the operator.
type defaultGatewayClientInterface interface {
	ExportAs(ctx context.Context, gw *Gateway, token string, req *export.ExportRequest) (
		*export.JSONExportResponse, error)
	ImportAs(ctx context.Context, gw *Gateway, token string, body []byte) ([]byte, error)
	CountAs(ctx context.Context, gw *Gateway, token, path string) (int, error)
}

// defaultGatewayRuntime exports from and imports to the default gateway, where a control plane's
// configuration is authored, on behalf of the operator who asked. The call presents the operator's own
// token, so the gateway checks what they may do and records them as the actor, as it does when the
// console calls it directly.
type defaultGatewayRuntime struct {
	gateways storeInterface
	client   defaultGatewayClientInterface
	logger   *log.Logger
}

// newDefaultGatewayRuntime calls the default gateway among gateways through client.
func newDefaultGatewayRuntime(gateways storeInterface, client defaultGatewayClientInterface) *defaultGatewayRuntime {
	return &defaultGatewayRuntime{gateways: gateways, client: client,
		logger: log.GetLogger().With(log.String(log.LoggerKeyComponentName, "DefaultGatewayRuntime"))}
}

// DefaultGatewayInterface exports from and imports to the default gateway, presenting the caller's own
// token. Initialize returns it only where the default gateway is where the configuration is authored.
type DefaultGatewayInterface interface {
	// ExportFromDefault exports what a request names from the default gateway. A selection that names
	// nothing the gateway holds is export.ErrorNoResourcesFound.
	ExportFromDefault(ctx context.Context, req *export.ExportRequest) (*export.ExportResponse,
		*tidcommon.ServiceError)
	// DefaultImporter finds the default gateway and the caller's token, and returns what sends import
	// bodies to that gateway. Every body goes to the gateway found, at the address it had, so a dry run and
	// the import it precedes reach the same gateway however the gateways change meanwhile.
	DefaultImporter(ctx context.Context) (ImportSenderInterface, *tidcommon.ServiceError)
	// ProjectHasResources reports whether the default gateway holds a resource of one of the given types
	// that belongs to the project.
	ProjectHasResources(ctx context.Context, projectID string, resourceTypes []security.ResourceType) (bool,
		*tidcommon.ServiceError)
}

// ImportSenderInterface sends import bodies to the gateway it was made for, as the caller, and answers
// with the gateway's answer to a request it accepted.
type ImportSenderInterface interface {
	Send(ctx context.Context, body []byte) ([]byte, *tidcommon.ServiceError)
}

// pinnedImporter sends import bodies to one gateway, as it was registered when found.
type pinnedImporter struct {
	runtime *defaultGatewayRuntime
	gateway Gateway
	token   string
}

// Send sends an import body to the gateway as the caller.
func (p *pinnedImporter) Send(ctx context.Context, body []byte) ([]byte, *tidcommon.ServiceError) {
	return p.runtime.importTo(ctx, &p.gateway, p.token, body)
}

// DefaultImporter finds the default gateway and the caller's token, and returns what sends import bodies
// to that gateway.
func (r *defaultGatewayRuntime) DefaultImporter(ctx context.Context) (ImportSenderInterface,
	*tidcommon.ServiceError) {
	gw, token, svcErr := r.target(ctx)
	if svcErr != nil {
		return nil, svcErr
	}
	return &pinnedImporter{runtime: r, gateway: *gw, token: token}, nil
}

// ExportFromDefault exports the resources a request names from the default gateway as the caller.
func (r *defaultGatewayRuntime) ExportFromDefault(ctx context.Context, req *export.ExportRequest) (
	*export.ExportResponse, *tidcommon.ServiceError) {
	gw, token, svcErr := r.target(ctx)
	if svcErr != nil {
		return nil, svcErr
	}
	exported, err := r.client.ExportAs(ctx, gw, token, req)
	if err != nil {
		var refusal *exportRefusal
		if errors.As(err, &refusal) && refusal.code == export.ErrorNoResourcesFound.Code {
			return nil, &export.ErrorNoResourcesFound
		}
		return nil, r.failed(ctx, gw, "export", err, &export.ErrorDefaultGatewayDeniedExport)
	}
	response := &export.ExportResponse{Files: export.SplitCombinedResources(exported.Resources)}
	if exported.EnvironmentVariables != "" {
		response.EnvFile = &export.EnvironmentFile{Content: exported.EnvironmentVariables}
	}
	if exported.Summary != nil {
		response.Summary = &export.ExportSummary{Errors: exported.Summary.Errors}
	}
	return response, nil
}

// importTo sends an import body to a gateway as the operator.
func (r *defaultGatewayRuntime) importTo(ctx context.Context, gw *Gateway, token string, body []byte) (
	[]byte, *tidcommon.ServiceError) {
	answer, err := r.client.ImportAs(ctx, gw, token, body)
	if err != nil {
		return nil, r.failed(ctx, gw, "import", err, &ErrorDefaultGatewayDeniedImport)
	}
	return answer, nil
}

// target reads the default gateway and the operator's token.
func (r *defaultGatewayRuntime) target(ctx context.Context) (*Gateway, string, *tidcommon.ServiceError) {
	token, svcErr := r.operatorToken(ctx)
	if svcErr != nil {
		return nil, "", svcErr
	}
	gw, svcErr := r.defaultGateway(ctx)
	return gw, token, svcErr
}

// operatorToken reads the operator's token, which every call to the default gateway presents.
func (r *defaultGatewayRuntime) operatorToken(ctx context.Context) (string, *tidcommon.ServiceError) {
	token := security.GetToken(ctx)
	if token == "" {
		r.logger.Error(ctx, "A call to the default gateway was asked for without the operator's token")
		return "", &tidcommon.InternalServerError
	}
	return token, nil
}

// defaultGateway reads the default gateway, or ErrorNoSourceGateway when none is registered.
func (r *defaultGatewayRuntime) defaultGateway(ctx context.Context) (*Gateway, *tidcommon.ServiceError) {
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

// failed reads why a call to the default gateway did not succeed. An answer that refuses the request is
// the operator's to put right, and one that denies the operator the call is denied, which is returned; anything
// else is the gateway failing.
func (r *defaultGatewayRuntime) failed(ctx context.Context, gw *Gateway, call string,
	err error, denied *tidcommon.ServiceError) *tidcommon.ServiceError {
	var refusal *exportRefusal
	switch {
	case errors.Is(err, errExportTooLarge):
		r.logger.Warn(ctx, "The default gateway's export is too large to read", log.String("gatewayID", gw.ID))
		return &ErrorExportTooLarge
	case errors.As(err, &refusal) && refusal.status == http.StatusForbidden:
		r.logger.Debug(ctx, "The default gateway denied the caller the call", log.String("call", call),
			log.String("gatewayID", gw.ID), log.String("code", refusal.code))
		return denied
	case errors.As(err, &refusal) &&
		refusal.status >= http.StatusBadRequest && refusal.status < http.StatusInternalServerError:
		r.logger.Debug(ctx, "The default gateway refused the call", log.String("call", call),
			log.String("gatewayID", gw.ID), log.Int("status", refusal.status), log.String("code", refusal.code))
		return ErrorDefaultGatewayRefused.WithParams(map[string]string{"reason": refusal.Error()})
	}
	r.logger.Error(ctx, "Failed to call the default gateway", log.String("call", call),
		log.String("gatewayID", gw.ID), log.Error(err))
	return unreachable(err)
}
