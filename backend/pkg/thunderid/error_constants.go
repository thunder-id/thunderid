// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package thunderid

import "errors"

// ErrAlreadyStarted is returned by New and NewControlPlane when ThunderID has already been started in this
// process, as either plane. Only one instance can run per process, and it cannot be started again after
// Shutdown.
var ErrAlreadyStarted = errors.New("thunderid: an instance has already been started in this process")

// errNoServerHome is returned by New when WithServerHome is missing.
var errNoServerHome = errors.New("thunderid: the server home is required; set it with WithServerHome")

// errNilEventListener is returned by New when WithEventListener was given a nil listener.
var errNilEventListener = errors.New("thunderid: event listener is nil")

// errControlPlaneExtensions is returned by NewControlPlane when it is given a flow executor, flow interceptor or
// authentication provider: the Control Plane runs no flows and authenticates no one.
var errControlPlaneExtensions = errors.New(
	"thunderid: the Control Plane runs no flows; WithFlowExecutor, WithFlowInterceptor and WithAuthnProvider " +
		"apply to New only")
