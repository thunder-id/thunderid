// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package truststore

import (
	"crypto/x509"
	"time"
)

// TrustAnchorInfo is the public view of a configured trust anchor.
type TrustAnchorInfo struct {
	Name     string    `json:"name"`
	Subject  string    `json:"subject"`
	SKI      string    `json:"ski"`
	NotAfter time.Time `json:"not_after"`
}

type anchor struct {
	info TrustAnchorInfo
	cert *x509.Certificate
}

type trustStore struct {
	roots   *x509.CertPool
	anchors []anchor
}
