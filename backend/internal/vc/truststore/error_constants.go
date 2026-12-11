// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package truststore

import "errors"

var (
	// ErrUntrustedIssuer is returned when an issuer certificate chain does not
	// terminate at an allowed trust anchor.
	ErrUntrustedIssuer = errors.New("truststore: untrusted credential issuer")
	// ErrUnknownAnchor is returned when a trust anchor name is not configured.
	ErrUnknownAnchor = errors.New("truststore: unknown trust anchor")
	// ErrInvalidConfig is returned when a configured trust anchor entry is incomplete.
	ErrInvalidConfig = errors.New("truststore: invalid trust anchor configuration")
)
