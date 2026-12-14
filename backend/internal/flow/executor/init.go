// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
<<<<<<< HEAD
	flowconfig "github.com/thunder-id/thunderid/internal/flow/config"
=======
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
>>>>>>> d989d0d56 (added credential type metadata to CredentialAuthExecutor)
)

// Initialize creates an executor registry and registers built-in executors.
// When flowConfig.Flow.Executors is empty, all built-in executors are registered.
// When non-empty, only the listed executors are registered; flows using other executors
// will fail validation until those executors are included or the list is cleared.
<<<<<<< HEAD
func Initialize(deps ExecutorDependencies, flowConfig flowconfig.Config) (ExecutorRegistryInterface, error) {
=======
// The extended executors are then built from their extensible base executors, whether or not
// the base executor is in flowConfig.Executors.
func Initialize(deps ExecutorDependencies, flowConfig engineconfig.FlowConfig,
	extendedExecutors []providers.ExtendedExecutor) (ExecutorRegistryInterface, error) {
>>>>>>> d989d0d56 (added credential type metadata to CredentialAuthExecutor)
	reg := newExecutorRegistry()
	deps.tokenLeeway = flowConfig.TokenLeeway
	deps.gateHostname = flowConfig.GateHostname
	deps.sessionTracking = flowConfig.SessionTracking
	names := flowConfig.Flow.Executors
	if err := registerBuiltInExecutors(reg, deps, names); err != nil {
		return nil, err
	}
	if err := registerExtendedExecutors(reg, deps, extendedExecutors); err != nil {
		return nil, err
	}
	return reg, nil
}
