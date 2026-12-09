// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package flowconfig

// Built-in lifetimes of a paused flow, in seconds, used when the flow section sets none for its type.
const (
	defaultAuthFlowExpiry           int64 = 3600  // 60 minutes in seconds
	defaultRegistrationFlowExpiry   int64 = 3600  // 60 minutes in seconds
	defaultUserOnboardingFlowExpiry int64 = 86400 // 24 hours in seconds
	defaultSelfFlowExpiry           int64 = 1800  // 30 minutes in seconds
	defaultAdminInitiatedFlowExpiry int64 = 21600 // 6 hours in seconds
	defaultRecoveryFlowExpiry       int64 = 1800  // 30 minutes in seconds
	defaultSignOutFlowExpiry        int64 = 1800  // 30 minutes in seconds
)
