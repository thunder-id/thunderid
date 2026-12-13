// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package middleware

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/jose/jwt"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/security"
)

// WithServerMiddleware wraps handler, the server's route mux, in the middleware every request to the
// server passes through, including the security middleware that authenticates and authorizes API calls.
//
// Request flow: CorrelationID (outermost) -> RequestMetadata -> Client -> DeploymentID -> SecurityHeaders ->
// AccessLog -> Security -> handler (innermost).
func WithServerMiddleware(ctx context.Context, logger *log.Logger, cfg *config.Config, handler http.Handler,
	jwtService jwt.JWTServiceInterface, revocationEnforcer security.RevocationEnforcerInterface,
) (http.Handler, error) {
	return withMiddleware(ctx, logger, cfg, handler, jwtService, revocationEnforcer, true,
		[]string{"/gate/", "/console/"})
}

// WithControlPlaneMiddleware wraps handler, the Control Plane's routes, in the middleware every request to the
// Control Plane passes through, including the security middleware that authenticates and authorizes API calls.
// It is the server chain without DeploymentID, and the access log leaves out only the Console, the one frontend
// application the Control Plane serves.
//
// Request flow: CorrelationID (outermost) -> RequestMetadata -> Client -> SecurityHeaders -> AccessLog ->
// Security -> handler (innermost).
func WithControlPlaneMiddleware(ctx context.Context, logger *log.Logger, cfg *config.Config, handler http.Handler,
	jwtService jwt.JWTServiceInterface, revocationEnforcer security.RevocationEnforcerInterface,
) (http.Handler, error) {
	return withMiddleware(ctx, logger, cfg, handler, jwtService, revocationEnforcer, false, []string{"/console/"})
}

// withMiddleware builds the chain both servers share. withDeploymentID adds the DeploymentID middleware, and
// frontendPaths are the frontend application prefixes the access log always leaves out.
func withMiddleware(ctx context.Context, logger *log.Logger, cfg *config.Config, handler http.Handler,
	jwtService jwt.JWTServiceInterface, revocationEnforcer security.RevocationEnforcerInterface,
	withDeploymentID bool, frontendPaths []string,
) (http.Handler, error) {
	// Record which posture is in force, so it is not inferred from a missing config key. Info, not
	// Warn: leaving the audience unchecked is the documented default, and config validation already
	// rejects the one value that would be a mistake.
	expectedAud := ""
	if restAudience := cfg.Server.SecurityConfig.REST.Audience; restAudience != nil {
		expectedAud = *restAudience
		logger.Info(ctx, "REST API audience validation enabled")
	} else {
		logger.Info(ctx, "REST API audience validation not enabled, accepting tokens for any audience")
	}

	securityMiddleware, err := security.Initialize(jwtService, revocationEnforcer, expectedAud,
		cfg.Server.SecurityConfig.ManagementAPIKeyHash)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize security middleware: %w", err)
	}

	// Middlewares are wrapped in reverse order: the last added runs first. The frontend paths are always
	// excluded from the access log to keep it focused on API traffic.
	wrapped := log.AccessLogHandler(logger, accessLogExcludePaths(frontendPaths, cfg.Log.Access.ExcludePaths),
		securityMiddleware(handler))
	wrapped = SecurityHeadersMiddleware()(wrapped)
	if withDeploymentID {
		// Outside the security layer, so that every request carries the deployment id it acts for by the
		// time any store is reached.
		wrapped = DeploymentIDMiddleware(wrapped)
	}
	// Records the client every audit event a service publishes for the request carries.
	wrapped = ClientMiddleware(wrapped)
	requestMetadataMiddleware, err := RequestMetadataMiddleware(cfg.Server.TrustedProxies)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize request metadata middleware: %w", err)
	}
	wrapped = requestMetadataMiddleware(wrapped)
	return CorrelationIDMiddleware(wrapped), nil
}

// accessLogExcludePaths returns the path prefixes excluded from the access log: the always-excluded
// frontend paths plus any configured extras. Empty and root ("/") entries are
// dropped because they match every request and would silently disable all access logging.
func accessLogExcludePaths(frontendPaths, configured []string) []string {
	paths := slices.Clone(frontendPaths)
	for _, prefix := range configured {
		if prefix != "" && prefix != "/" {
			paths = append(paths, prefix)
		}
	}
	return paths
}
