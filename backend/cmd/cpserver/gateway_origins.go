// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"net/url"
	"sync"
	"time"

	"github.com/thunder-id/thunderid/internal/gateway"
	"github.com/thunder-id/thunderid/internal/system/csp"
	"github.com/thunder-id/thunderid/internal/system/deployment"
	"github.com/thunder-id/thunderid/internal/system/log"
)

// gatewayOriginsTTL is how long the origins read are kept. A gateway registered, changed or removed
// shows in the pages' policy within this time, and the pages do not read the registry on every response.
const gatewayOriginsTTL = 10 * time.Second

// readOrigins is the origins read for one deployment, and when.
type readOrigins struct {
	origins []string
	readAt  time.Time
}

// gatewayOrigins reports the origin of each registered gateway, so a gateway registered since is reached
// too once the origins read are older than gatewayOriginsTTL. They are kept per deployment, as every
// cache entry of the server is. A gateway list that cannot be read is logged and adds none.
func gatewayOrigins(gateways gateway.ServiceInterface) csp.ConnectSources {
	var (
		mu     sync.Mutex
		kept   = map[string]readOrigins{}
		logger = log.GetLogger().With(log.String(log.LoggerKeyComponentName, "CSP"))
	)
	return func(ctx context.Context) []string {
		deploymentID := deployment.Resolve(ctx)
		mu.Lock()
		defer mu.Unlock()
		if read, ok := kept[deploymentID]; ok && time.Since(read.readAt) < gatewayOriginsTTL {
			return read.origins
		}
		registered, svcErr := gateways.List(ctx)
		if svcErr != nil {
			logger.Warn(ctx, "Failed to read the gateways to allow their pages to connect",
				log.String("code", svcErr.Code))
			return nil
		}
		origins := make([]string, 0, len(registered))
		for _, registration := range registered {
			parsed, err := url.Parse(registration.BaseURL)
			if err != nil || parsed.Scheme == "" || parsed.Host == "" {
				continue
			}
			origins = append(origins, parsed.Scheme+"://"+parsed.Host)
		}
		kept[deploymentID] = readOrigins{origins: origins, readAt: time.Now()}
		return origins
	}
}
