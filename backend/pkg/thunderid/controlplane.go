// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package thunderid

import (
	"net/http"

	"github.com/thunder-id/thunderid/internal/system/cache"
	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/frontendapp"
	"github.com/thunder-id/thunderid/internal/system/middleware"
	"github.com/thunder-id/thunderid/internal/system/security"
)

// ControlPlane is ThunderID's Control Plane running inside the host process. The Control Plane is where
// configuration is authored and validated, and from where it reaches the gateways it administers: it serves
// the management APIs and the Console, and no runtime traffic, so no token issuance, sign-in or flow execution.
type ControlPlane struct {
	*base
	services *controlPlaneServices
}

// NewControlPlane builds and starts ThunderID's Control Plane, as the ThunderID Control Plane server does: it
// loads the configuration, connects to the databases, builds every management service, and starts the
// background workers. The options are New's, except that WithFlowExecutor, WithFlowInterceptor and
// WithAuthnProvider are refused, since the Control Plane runs no flows. It returns ErrAlreadyStarted if
// ThunderID has already been started in this process, as either plane. If it fails, ThunderID cannot be
// started again in the same process.
func NewControlPlane(opts ...Option) (*ControlPlane, error) {
	o := newOptions(opts)
	if !o.extensions.isEmpty() {
		return nil, errControlPlaneExtensions
	}
	var svcs *controlPlaneServices
	c, err := start(o, plane{
		mode:            config.ServerModeControlPlane,
		initPermissions: security.InitControlPlanePermissions,
		// The Gate login application belongs to a data plane.
		frontendApps: []string{frontendapp.Console},
		middleware:   middleware.WithControlPlaneMiddleware,
		register: func(mux *http.ServeMux, cacheManager cache.CacheManagerInterface,
			bus eventbus.EventBusInterface) (*planeServices, error) {
			var err error
			svcs, err = registerControlPlaneServices(mux, cacheManager, bus)
			if err != nil {
				return nil, err
			}
			return svcs.planeServices(), nil
		},
	})
	if err != nil {
		return nil, err
	}
	return &ControlPlane{base: c, services: svcs}, nil
}

// planeServices returns what starting the Control Plane keeps. A successful change to the configuration is
// captured as the current version once it is answered, so the change capture wraps the routes inside the
// middleware, for the user it authenticated, and is flushed first at shutdown. The gateway sweeps are the
// background workers.
func (s *controlPlaneServices) planeServices() *planeServices {
	return &planeServices{
		jwtService:       s.jwtService,
		runtimeCryptoSvc: s.runtimeCryptoSvc,
		mcpServer:        s.mcpServer,
		importService:    s.importService,
		observabilitySvc: s.observabilitySvc,
		routes:           s.changeCapture.Middleware,
		flush:            s.changeCapture.Flush,
		stop: func() {
			if s.gatewayStopper != nil {
				s.gatewayStopper.Stop()
			}
		},
	}
}
