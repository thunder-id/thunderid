// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package truststore holds the configured trust anchors (root CAs) that root the
// X.509 chains presented by verifiable credential issuers.
package truststore

import (
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// TrustStoreInterface resolves and verifies against the configured trust anchors.
type TrustStoreInterface interface {
	// ListAnchors returns the configured trust anchors.
	ListAnchors() []TrustAnchorInfo
	// ValidateNames returns ErrUnknownAnchor if any name is not a configured trust anchor.
	ValidateNames(names []string) error
	// AnchorsFor returns the certificates of the named anchors keyed by their base64url
	// SubjectKeyId. It returns ErrUnknownAnchor if any name is not a configured trust anchor.
	AnchorsFor(names []string) (map[string]*x509.Certificate, error)
	// VerifyChain validates a leaf-first certificate chain against the trust anchors and
	// returns the verified leaf. When allowed is non-empty the chain must terminate at one
	// of the allowed certificates instead.
	VerifyChain(
		chain []*x509.Certificate, now time.Time, allowed map[string]*x509.Certificate,
	) (*x509.Certificate, error)
}

var _ TrustStoreInterface = (*trustStore)(nil)

// ListAnchors returns the configured trust anchors.
func (s *trustStore) ListAnchors() []TrustAnchorInfo {
	out := make([]TrustAnchorInfo, 0, len(s.anchors))
	for _, a := range s.anchors {
		out = append(out, a.info)
	}
	return out
}

// ValidateNames returns ErrUnknownAnchor if any name is not a configured trust anchor.
func (s *trustStore) ValidateNames(names []string) error {
	known := make(map[string]bool, len(s.anchors))
	for _, a := range s.anchors {
		known[a.info.Name] = true
	}
	var unknown []string
	for _, n := range names {
		if !known[n] {
			unknown = append(unknown, n)
		}
	}
	if len(unknown) > 0 {
		return fmt.Errorf("%w: %s", ErrUnknownAnchor, strings.Join(unknown, ", "))
	}
	return nil
}

// AnchorsFor returns the certificates of the named anchors keyed by their base64url SubjectKeyId.
func (s *trustStore) AnchorsFor(names []string) (map[string]*x509.Certificate, error) {
	if err := s.ValidateNames(names); err != nil {
		return nil, err
	}
	allow := make(map[string]bool, len(names))
	for _, n := range names {
		allow[n] = true
	}
	out := make(map[string]*x509.Certificate, len(names))
	for _, a := range s.anchors {
		if allow[a.info.Name] {
			out[a.info.SKI] = a.cert
		}
	}
	return out, nil
}

// VerifyChain validates a leaf-first certificate chain against the trust anchors.
func (s *trustStore) VerifyChain(
	chain []*x509.Certificate, now time.Time, allowed map[string]*x509.Certificate,
) (*x509.Certificate, error) {
	if len(s.anchors) == 0 {
		return nil, fmt.Errorf("%w: no trust anchors configured", ErrUntrustedIssuer)
	}
	if len(chain) == 0 {
		return nil, fmt.Errorf("%w: empty x5c chain", ErrUntrustedIssuer)
	}
	roots := s.roots
	if len(allowed) > 0 {
		roots = x509.NewCertPool()
		for _, cert := range allowed {
			roots.AddCert(cert)
		}
	}
	leaf := chain[0]
	inter := x509.NewCertPool()
	for _, c := range chain[1:] {
		inter.AddCert(c)
	}
	if _, err := leaf.Verify(x509.VerifyOptions{
		Roots:         roots,
		Intermediates: inter,
		CurrentTime:   now,
		KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
	}); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUntrustedIssuer, err)
	}
	return leaf, nil
}

// loadCertificate reads an X.509 certificate from a PEM CERTIFICATE file.
func loadCertificate(path string) (*x509.Certificate, error) {
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, fmt.Errorf("no PEM block found in %s", path)
	}
	if block.Type != "CERTIFICATE" {
		return nil, fmt.Errorf("unsupported PEM block type %q in %s", block.Type, path)
	}
	return x509.ParseCertificate(block.Bytes)
}

// resolvePath joins a relative path with the server home directory.
func resolvePath(serverHome, path string) string {
	if path == "" || filepath.IsAbs(path) || serverHome == "" {
		return path
	}
	return filepath.Join(serverHome, path)
}
