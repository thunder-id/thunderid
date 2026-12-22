// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package dispatch

const (
	// subscriptionIDPrefix starts the event bus subscription id of every dispatcher.
	subscriptionIDPrefix = "dispatch."
	// responseDrainLimit caps how much of a response is read before it is discarded.
	responseDrainLimit = 4 << 10
	// minRequestTimeoutSeconds and maxRequestTimeoutSeconds bound event_dispatch.request_timeout.
	minRequestTimeoutSeconds = 1
	maxRequestTimeoutSeconds = 30
	maxDispatcherIDLen       = 64
)
