// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package thunderid

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/thunder-id/thunderid/internal/system/bootstrap"
	"github.com/thunder-id/thunderid/internal/system/cache"
	"github.com/thunder-id/thunderid/internal/system/config"
	dbprovider "github.com/thunder-id/thunderid/internal/system/database/provider"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/defaultaudit"
	"github.com/thunder-id/thunderid/internal/system/frontendapp"
	"github.com/thunder-id/thunderid/internal/system/importer"
	"github.com/thunder-id/thunderid/internal/system/jose/jwt"
	"github.com/thunder-id/thunderid/internal/system/kmprovider"
	kmcommon "github.com/thunder-id/thunderid/internal/system/kmprovider/common"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/mcp"
	"github.com/thunder-id/thunderid/internal/system/observability"
	"github.com/thunder-id/thunderid/internal/system/revocationcache"
	"github.com/thunder-id/thunderid/internal/system/security"
)

// ServerSettings is what the host needs from ThunderID's configuration to run the HTTP server it mounts Handler
// on. The values are resolved as the ThunderID server resolves them: deployment.yaml over config/default.json,
// with placeholders filled in and file:// references read.
type ServerSettings struct {
	// Address is the host:port to listen on, from server.hostname and server.port.
	Address string
	// URL is the URL clients reach ThunderID on: server.public_url, or one built from the address.
	URL string
	// HTTPOnly reports that the server runs without TLS, from server.http_only.
	HTTPOnly bool
	// ReadHeaderTimeout, WriteTimeout and IdleTimeout are the server timeouts, with the shipped defaults for
	// the ones that are not set.
	ReadHeaderTimeout time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
}

// plane is how the Data Plane and the Control Plane differ while they start: the mode the runtime runs in,
// the permissions it activates, the frontend applications it serves, its middleware chain, and its services.
type plane struct {
	mode            config.ServerMode
	initPermissions func(handle string)
	frontendApps    []string
	middleware      func(context.Context, *log.Logger, *config.Config, http.Handler, jwt.JWTServiceInterface,
		security.RevocationEnforcerInterface) (http.Handler, error)
	register func(*http.ServeMux, cache.CacheManagerInterface, eventbus.EventBusInterface) (*planeServices, error)
}

// planeServices is what starting a plane keeps from building its services.
type planeServices struct {
	jwtService       jwt.JWTServiceInterface
	runtimeCryptoSvc kmprovider.RuntimeCryptoProvider
	mcpServer        *mcpsdk.Server
	importService    importer.ImportServiceInterface
	observabilitySvc observability.ObservabilityServiceInterface
	// routes wraps the plane's mux inside the middleware. Nil leaves the mux as it is.
	routes func(http.Handler) http.Handler
	// start starts the plane's own background workers once the token revocation cache runs. Nil starts none.
	start func(context.Context)
	// flush runs first at shutdown, while the stores are still open. Nil does nothing.
	flush func(context.Context)
	// stop stops the plane's own background workers, before the event bus stops. Nil stops none.
	stop func()
}

// base is what a running Instance and a running ControlPlane share: the handler the host mounts, the server
// settings, and what Shutdown flushes, stops and closes.
type base struct {
	handler          http.Handler
	services         *planeServices
	cacheManager     cache.CacheManagerInterface
	busStopper       eventbus.StopperInterface
	revocationSyncer revocationcache.Syncer
	serverSettings   ServerSettings
	logger           *log.Logger
	shutdownOnce     sync.Once
	shutdownErr      error
}

// start loads the configuration, connects to the databases, builds the plane's services, starts the background
// workers and builds the handler, in the order the ThunderID servers do. It is the startup New and
// NewControlPlane share.
func start(o *options, p plane) (*base, error) {
	if o.serverHome == "" {
		return nil, errNoServerHome
	}
	if !started.CompareAndSwap(false, true) {
		return nil, ErrAlreadyStarted
	}

	// Startup runs outside any request.
	ctx := context.Background()
	logger := log.GetLogger()

	cfg, err := config.LoadConfig(filepath.Join(o.serverHome, "deployment.yaml"),
		filepath.Join(o.serverHome, "config", "default.json"), o.serverHome)
	if err != nil {
		return nil, fmt.Errorf("thunderid: failed to load the configuration: %w", err)
	}
	if err := config.InitializeServerRuntime(o.serverHome, cfg, config.WithMode(p.mode)); err != nil {
		return nil, fmt.Errorf("thunderid: failed to initialize the server runtime: %w", err)
	}
	// Only the level is applied: where log records go stays as the host configured it.
	if cfg.Log.Level != "" {
		if err := logger.SetLevel(cfg.Log.Level); err != nil {
			return nil, fmt.Errorf("thunderid: invalid log level in the configuration: %w", err)
		}
	}

	if err := dbprovider.InitRedisProvider(); err != nil {
		return nil, fmt.Errorf("thunderid: %w", err)
	}

	for ds, db := range o.databases {
		if err := dbprovider.SetExternalDB(string(ds), db); err != nil {
			return nil, fmt.Errorf("thunderid: failed to use the database given for %s: %w", ds, err)
		}
	}

	// The event bus and its audit sink come before any service, so nothing that publishes starts without them.
	bus, registry, busStopper := eventbus.Initialize()
	if err := defaultaudit.Initialize(cfg.Audit, registry); err != nil {
		busStopper.Stop()
		return nil, fmt.Errorf("thunderid: failed to initialize audit: %w", err)
	}
	if err := subscribeEventListeners(registry, o.listeners); err != nil {
		busStopper.Stop()
		return nil, fmt.Errorf("thunderid: failed to register an event listener: %w", err)
	}

	cacheManager := cache.Initialize(cfg.Cache, cfg.Server.Identifier)
	p.initPermissions(cfg.Server.SecurityConfig.SystemPermissionPrefix)

	mux := http.NewServeMux()
	svcs, err := p.register(mux, cacheManager, bus)
	if err != nil {
		busStopper.Stop()
		cacheManager.Close()
		return nil, fmt.Errorf("thunderid: %w", err)
	}

	rc := cfg.Server.SecurityConfig.TokenRevocation
	revocationEnforcer, revocationSyncer, err := revocationcache.Initialize(revocationcache.Config{
		Enabled:      rc.IsEnabled(),
		Source:       rc.Source,
		SyncInterval: time.Duration(rc.SyncIntervalSeconds) * time.Second,
	})
	c := &base{
		services:     svcs,
		cacheManager: cacheManager,
		busStopper:   busStopper,
		serverSettings: ServerSettings{
			Address:           fmt.Sprintf("%s:%d", cfg.Server.Hostname, cfg.Server.Port),
			URL:               config.GetServerURL(&cfg.Server),
			HTTPOnly:          cfg.Server.HTTPOnly,
			ReadHeaderTimeout: cfg.Server.Timeouts.ReadHeader(),
			WriteTimeout:      cfg.Server.Timeouts.Write(),
			IdleTimeout:       cfg.Server.Timeouts.Idle(),
		},
		logger: logger,
	}
	if err != nil {
		return nil, errors.Join(
			fmt.Errorf("thunderid: failed to initialize the token revocation cache: %w", err), c.Shutdown(ctx))
	}
	c.revocationSyncer = revocationSyncer
	revocationSyncer.Start(ctx)
	if svcs.start != nil {
		svcs.start(ctx)
	}

	// The MCP routes need the revocation enforcer, so they are mounted after it exists.
	mcpGuard, mcpResourceMeta := mcp.DefaultGuard(svcs.jwtService, revocationEnforcer)
	mcp.Initialize(mux, svcs.mcpServer, mcpGuard, mcpResourceMeta)
	frontendapp.Register(ctx, logger, mux, o.serverHome, p.frontendApps...)

	routes := http.Handler(mux)
	if svcs.routes != nil {
		routes = svcs.routes(mux)
	}
	handler, err := p.middleware(ctx, logger, cfg, routes, svcs.jwtService, revocationEnforcer)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("thunderid: %w", err), c.Shutdown(ctx))
	}
	c.handler = handler
	return c, nil
}

// Handler returns the handler that serves ThunderID's HTTP APIs behind the server's middleware, including
// authentication and authorization of API calls, and the frontend applications from the apps directory of the
// server home when it has them. Mount it at "/": ThunderID's routes are absolute paths.
func (c *base) Handler() http.Handler {
	return c.handler
}

// ServerSettings returns the address, URL, TLS mode and timeouts the host's HTTP server should use.
func (c *base) ServerSettings() ServerSettings {
	return c.serverSettings
}

// TLSConfig returns the TLS configuration for the host's HTTP server, with the server certificate from
// ThunderID's key manager, as the ThunderID server loads it. It returns nil when ServerSettings reports
// HTTPOnly.
func (c *base) TLSConfig(ctx context.Context) (*tls.Config, error) {
	if c.serverSettings.HTTPOnly {
		return nil, nil
	}
	provider, ok := c.services.runtimeCryptoSvc.(kmcommon.TLSConfigProvider)
	if !ok {
		return nil, errors.New("thunderid: the runtime crypto provider does not supply TLS material")
	}
	material, err := provider.GetTLSMaterial(ctx)
	if err != nil {
		return nil, fmt.Errorf("thunderid: failed to load the TLS material: %w", err)
	}
	// #nosec G402 -- MinVersion is set to TLS 1.2 or higher by GetTLSMaterial
	return &tls.Config{Certificates: []tls.Certificate{material.Certificate}, MinVersion: material.MinVersion}, nil
}

// Bootstrap creates ThunderID's default resources, such as the system organization unit, the admin user and
// the Console application, from the resource definitions in defaultsDir, as the server's bootstrap command
// does. A new database needs it once before use. Placeholders in the definitions are read from environment
// variables, which the host sets: the bundle shipped with the server uses ADMIN_USERNAME, ADMIN_PASSWORD,
// PUBLIC_URL and CONSOLE_REDIRECT_URIS_<n>. Running it again resets the default resources to the bundle,
// including the admin's password, which revokes the admin's tokens; run it at install time, not on every start.
func (c *base) Bootstrap(ctx context.Context, defaultsDir string) error {
	if err := bootstrap.Run(ctx, c.services.importService, bootstrap.Options{DefaultsDir: defaultsDir}); err != nil {
		return fmt.Errorf("thunderid: bootstrap failed: %w", err)
	}
	return nil
}

// Shutdown stops the background workers and closes the database connections and caches ThunderID opened,
// in the order the ThunderID server does. Databases given with WithDatabase are left open. Calling it
// again returns the first result.
func (c *base) Shutdown(ctx context.Context) error {
	c.shutdownOnce.Do(func() {
		if c.services.flush != nil {
			c.services.flush(ctx)
		}
		if c.revocationSyncer != nil {
			c.revocationSyncer.Stop()
		}
		if c.services.stop != nil {
			c.services.stop()
		}
		c.busStopper.Stop()
		c.services.observabilitySvc.Shutdown()

		var errs []error
		if err := dbprovider.GetDBProviderCloser().Close(); err != nil {
			errs = append(errs, fmt.Errorf("thunderid: failed to close the database connections: %w", err))
		}
		c.cacheManager.Close()
		c.shutdownErr = errors.Join(errs...)
		c.logger.Debug(ctx, "ThunderID shut down")
	})
	return c.shutdownErr
}
