// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package resource

import (
	"context"
	"fmt"

	"github.com/thunder-id/thunderid/internal/serverconfig"
	"github.com/thunder-id/thunderid/internal/system/resourcedependency"
)

// defaultResourceServerDependencyProvider reports and clears the default resource server setting of a resource server.
type defaultResourceServerDependencyProvider struct {
	serverConfigService serverconfig.ServerConfigService
}

// NewDefaultResourceServerDependencyProvider creates the dependency provider for the default resource server setting.
func NewDefaultResourceServerDependencyProvider(
	serverConfigService serverconfig.ServerConfigService,
) resourcedependency.Provider {
	if serverConfigService == nil {
		panic("default resource server dependency provider requires a non-nil server config service")
	}
	return &defaultResourceServerDependencyProvider{serverConfigService: serverConfigService}
}

// GetResourceDependencies implements resourcedependency.Provider. A declared default blocks the deletion of the
// resource server it names, and a runtime default is cleared with it.
func (p *defaultResourceServerDependencyProvider) GetResourceDependencies(
	ctx context.Context, resourceType, id string) ([]resourcedependency.ResourceDependency, error) {
	if resourceType != resourcedependency.ResourceTypeResourceServer {
		return nil, nil
	}
	readOnly, writable, err := p.defaultLayers(ctx)
	if err != nil {
		return nil, err
	}

	behavior := ""
	switch {
	case readOnly.ResourceServerID != "":
		if readOnly.ResourceServerID == id {
			behavior = resourcedependency.BehaviorRestrict
		}
	case writable.ResourceServerID == id:
		behavior = resourcedependency.BehaviorCascade
	}
	if behavior == "" {
		return nil, nil
	}
	return []resourcedependency.ResourceDependency{{
		ResourceType:     resourcedependency.ResourceTypeServerConfig,
		ID:               string(serverconfig.ConfigNameDefaultResourceServer),
		DisplayName:      string(serverconfig.ConfigNameDefaultResourceServer),
		BehaviorOnDelete: behavior,
	}}, nil
}

// CascadeDeleteDependencies implements resourcedependency.CascadeDeleter. It clears the runtime default when it names
// the deleted resource server, and returns how many settings it cleared.
func (p *defaultResourceServerDependencyProvider) CascadeDeleteDependencies(
	ctx context.Context, resourceType, id string) (int, error) {
	if resourceType != resourcedependency.ResourceTypeResourceServer {
		return 0, nil
	}
	readOnly, writable, err := p.defaultLayers(ctx)
	if err != nil {
		return 0, err
	}
	if readOnly.ResourceServerID != "" || writable.ResourceServerID != id {
		return 0, nil
	}

	clearing := &clearDefaultResourceServer{resourceServerID: id}
	if svcErr := p.serverConfigService.UpdateConfig(ctx, serverconfig.ConfigNameDefaultResourceServer,
		clearing); svcErr != nil {
		return 0, fmt.Errorf("failed to clear the default resource server: %s", svcErr.Error.DefaultValue)
	}
	if clearing.cleared {
		return 1, nil
	}
	return 0, nil
}

// defaultLayers reads the declared and runtime layers of the default resource server setting.
func (p *defaultResourceServerDependencyProvider) defaultLayers(
	ctx context.Context) (DefaultResourceServerConfig, DefaultResourceServerConfig, error) {
	section, svcErr := p.serverConfigService.GetConfig(ctx, serverconfig.ConfigNameDefaultResourceServer)
	if svcErr != nil {
		return DefaultResourceServerConfig{}, DefaultResourceServerConfig{},
			fmt.Errorf("failed to read the default resource server: %s", svcErr.Error.DefaultValue)
	}
	readOnly, _ := section.ReadOnly.(DefaultResourceServerConfig)
	writable, _ := section.Writable.(DefaultResourceServerConfig)
	return readOnly, writable, nil
}

// clearDefaultResourceServer empties the runtime default while it still names the resource server.
type clearDefaultResourceServer struct {
	resourceServerID string
	cleared          bool
}

// Update implements serverconfig.ConfigUpdater.
func (u *clearDefaultResourceServer) Update(current any) (any, error) {
	cfg, ok := current.(DefaultResourceServerConfig)
	if !ok {
		return nil, fmt.Errorf("unexpected default resource server section %T", current)
	}
	u.cleared = cfg.ResourceServerID == u.resourceServerID
	if u.cleared {
		return DefaultResourceServerConfig{}, nil
	}
	return cfg, nil
}
