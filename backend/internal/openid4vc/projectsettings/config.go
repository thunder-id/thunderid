// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package projectsettings

import (
	"context"
	"strings"

	"github.com/thunder-id/thunderid/internal/system/config"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/log"
)

// getStoreMode determines the store mode for VC settings.
//
// Resolution order:
//  1. If OpenID4VCSettings.Store is explicitly configured, use it
//  2. Otherwise, fall back to global DeclarativeResources.Enabled:
//     - If enabled: return "declarative"
//     - If disabled: return "mutable"
//
// Returns normalized store mode: "mutable", "declarative", or "composite"
func getStoreMode() serverconst.StoreMode {
	cfg := config.GetServerRuntime().Config
	if cfg.OpenID4VCSettings.Store != "" {
		mode := serverconst.StoreMode(strings.ToLower(strings.TrimSpace(cfg.OpenID4VCSettings.Store)))
		switch mode {
		case serverconst.StoreModeMutable, serverconst.StoreModeDeclarative, serverconst.StoreModeComposite:
			return mode
		default:
			logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "OpenID4VCSettingsConfig"))
			// Store mode is resolved at server startup, outside any request.
			logger.Warn(context.Background(), "Unrecognized openid4vc_settings store configuration value",
				log.String("raw_value", cfg.OpenID4VCSettings.Store),
				log.String("normalized_value", string(mode)),
				log.String("fallback", "global declarative_resources setting"))
		}
	}

	if declarativeresource.IsDeclarativeModeEnabled() {
		return serverconst.StoreModeDeclarative
	}

	return serverconst.StoreModeMutable
}

// isDeclarativeModeEnabled checks if immutable-only store mode is enabled for VC settings.
func isDeclarativeModeEnabled() bool {
	return getStoreMode() == serverconst.StoreModeDeclarative
}
