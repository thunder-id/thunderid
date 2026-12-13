// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package frontendapp serves ThunderID's single-page frontend applications, the Console and the Gate, from the
// apps directory of the server home. The data plane server, the Control Plane server and the library all serve
// them through this package, so the routes sit behind the server middleware and index.html gets the request's
// CSP nonce in every build.
package frontendapp

import (
	"context"
	"mime"
	"net/http"
	"path"

	"github.com/thunder-id/thunderid/internal/system/log"
)

// Register serves each named application at /<app>/ on mux, from <serverHome>/apps/<app>. An application whose
// directory cannot be opened is skipped with a warning, so a distribution without it still starts.
func Register(ctx context.Context, logger *log.Logger, mux *http.ServeMux, serverHome string, apps ...string) {
	// Override the OS-level MIME mapping so .js/.mjs files are served as
	// application/javascript. Most proxies (Envoy, NGINX, Cloudflare) only
	// compress application/javascript in their default allowlists, not
	// text/javascript, which is Go's default on some systems.
	_ = mime.AddExtensionType(".js", "application/javascript; charset=utf-8")
	_ = mime.AddExtensionType(".mjs", "application/javascript; charset=utf-8")

	for _, app := range apps {
		routePrefix := "/" + app + "/"
		directory := path.Join(serverHome, "apps", app)
		handler, err := newHandler(routePrefix, directory, logger)
		if err != nil {
			logger.Warn(ctx, "Frontend application not registered", log.String("application", app),
				log.String("directory", directory), log.Error(err))
			continue
		}
		logger.Debug(ctx, "Registering static file handler for frontend application",
			log.String("application", app), log.String("path", routePrefix), log.String("directory", directory))
		mux.Handle(routePrefix, handler)
	}
}
