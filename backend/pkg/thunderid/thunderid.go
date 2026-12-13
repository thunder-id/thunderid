// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package thunderid runs ThunderID inside a host Go program. New builds every service the ThunderID server
// runs, and NewControlPlane every service the ThunderID Control Plane runs. The host reaches ThunderID through
// HTTP only: Handler serves the management APIs, the runtime endpoints and the frontend applications behind the
// same middleware as the server, and ServerSettings and TLSConfig give the host what it needs to run its HTTP
// server. ThunderID's services are not exposed in Go.
//
// Only one instance can run per process, and it is configured once: the configuration, logger and
// database connections are process-wide.
package thunderid

import (
	"context"
	"net/http"
	"sync/atomic"

	"github.com/thunder-id/thunderid/internal/system/cache"
	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/frontendapp"
	"github.com/thunder-id/thunderid/internal/system/middleware"
	"github.com/thunder-id/thunderid/internal/system/security"
)

// started reports whether New or NewControlPlane has run in this process.
var started atomic.Bool

// Instance is ThunderID running inside the host process.
type Instance struct {
	*base
	services *registeredServices
}

// New builds and starts ThunderID: it loads the configuration, connects to the databases, builds every
// service, and starts the background workers. It returns ErrAlreadyStarted if ThunderID has already been
// started in this process. If New fails, ThunderID cannot be started again in the same process.
func New(opts ...Option) (*Instance, error) {
	o := newOptions(opts)
	var svcs *registeredServices
	c, err := start(o, plane{
		mode:            config.ServerModeDataPlane,
		initPermissions: security.InitDataPlanePermissions,
		frontendApps:    []string{frontendapp.Gate, frontendapp.Console},
		middleware:      middleware.WithServerMiddleware,
		register: func(mux *http.ServeMux, cacheManager cache.CacheManagerInterface,
			bus eventbus.EventBusInterface) (*planeServices, error) {
			var err error
			svcs, err = registerServices(mux, cacheManager, bus, o.extensions)
			if err != nil {
				return nil, err
			}
			return svcs.planeServices(), nil
		},
	})
	if err != nil {
		return nil, err
	}
	return &Instance{base: c, services: svcs}, nil
}

// planeServices returns what starting the Data Plane keeps, with its backchannel logout dispatcher, account
// lock notifier and gateway sweeps as the background workers.
func (s *registeredServices) planeServices() *planeServices {
	return &planeServices{
		jwtService:       s.jwtService,
		runtimeCryptoSvc: s.runtimeCryptoSvc,
		mcpServer:        s.mcpServer,
		importService:    s.importService,
		observabilitySvc: s.observabilitySvc,
		start: func(ctx context.Context) {
			if s.dispatcher != nil {
				s.dispatcher.Start(ctx)
			}
		},
		stop: func() {
			if s.dispatcher != nil {
				s.dispatcher.Stop()
			}
			if s.lockNotifier != nil {
				s.lockNotifier.Stop()
			}
			if s.gatewayStopper != nil {
				s.gatewayStopper.Stop()
			}
		},
	}
}
