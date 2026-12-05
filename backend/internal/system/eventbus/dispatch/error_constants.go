// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package dispatch

import "errors"

// Startup errors. Each stops the server, since a dispatcher silently left out would stop its receiver's
// events without anyone noticing.
var (
	errInvalidRequestTimeout = errors.New("event_dispatch.request_timeout must be from 1 to 30 seconds")
	errInvalidDispatcherID   = errors.New(
		"a dispatcher id is required: lowercase letters, digits, '-' and '_', at most 64 characters")
	errDuplicateDispatcherID = errors.New("dispatcher ids must be unique")
	errUnknownAdapter        = errors.New("no adapter has this name")
	errDuplicateAdapter      = errors.New("two adapters have the same name")
	errUnsupportedEvent      = errors.New("the adapter does not render this event")
	errInvalidURL            = errors.New(
		"the url must be an absolute https URL, or an http URL to a loopback host")
	errInvalidCAFile = errors.New("tls.ca_file must name a readable PEM file of certificates")
)
