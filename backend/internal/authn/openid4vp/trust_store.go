// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vp

import (
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"sync"
	"time"

	"github.com/thunder-id/thunderid/internal/idp"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// trustAnchorStore holds the trusted certificates of a credential issuer connection, used to validate x5c chains.
type trustAnchorStore struct {
	roots *x509.CertPool
	certs []*x509.Certificate
}

// newTrustAnchorStore builds a trust anchor store from trusted issuer certificates.
func newTrustAnchorStore(certs []*x509.Certificate) *trustAnchorStore {
	roots := x509.NewCertPool()
	for _, cert := range certs {
		roots.AddCert(cert)
	}
	return &trustAnchorStore{roots: roots, certs: certs}
}

// verifyChain validates an x5c chain (leaf-first) against the trust anchors.
func (s *trustAnchorStore) verifyChain(chain []*x509.Certificate, now time.Time) (*x509.Certificate, error) {
	if len(chain) == 0 {
		return nil, fmt.Errorf("%w: empty x5c chain", ErrUntrustedIssuer)
	}
	leaf := chain[0]
	inter := x509.NewCertPool()
	for _, c := range chain[1:] {
		inter.AddCert(c)
	}
	if _, err := leaf.Verify(x509.VerifyOptions{
		Roots:         s.roots,
		Intermediates: inter,
		CurrentTime:   now,
		KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
	}); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUntrustedIssuer, err)
	}
	return leaf, nil
}

// keyIDs returns the deduplicated base64url SubjectKeyId of each trust anchor. It returns nil when
// any anchor has no SubjectKeyId, since a partial list would make wallets drop credentials that verify.
func (s *trustAnchorStore) keyIDs() []string {
	out := make([]string, 0, len(s.certs))
	seen := make(map[string]bool, len(s.certs))
	for _, cert := range s.certs {
		if len(cert.SubjectKeyId) == 0 {
			return nil
		}
		ski := base64.RawURLEncoding.EncodeToString(cert.SubjectKeyId)
		if seen[ski] {
			continue
		}
		seen[ski] = true
		out = append(out, ski)
	}
	return out
}

// newIssuerTrust builds the trust of a credential issuer connection from its trusted certificates.
func newIssuerTrust(conn *providers.IDPDTO) (*issuerTrust, error) {
	entries, err := idp.TrustedCertificates(conn)
	if err != nil {
		return nil, fmt.Errorf("failed to read the trusted certificates of connection %q: %w", conn.ID, err)
	}
	certs := make([]*x509.Certificate, 0, len(entries))
	for _, entry := range entries {
		cert, err := idp.ParseTrustedCertificate(entry.Certificate)
		if err != nil {
			return nil, fmt.Errorf("failed to load trusted certificate %q of connection %q: %w",
				entry.Name, conn.ID, err)
		}
		certs = append(certs, cert)
	}
	return &issuerTrust{
		connectionID: conn.ID,
		issuer:       idp.GetPropertyValue(conn.Properties, idp.PropCredentialIssuer),
		store:        newTrustAnchorStore(certs),
	}, nil
}

// issuerTrustCache keeps the trust built for each credential issuer connection, so a sign-in, which resolves its
// definition at initiation, at the request object and at the response, parses each certificate once. An entry is
// used only while the connection's credential issuer and trusted certificates are unchanged.
type issuerTrustCache struct {
	mu      sync.Mutex
	entries map[string]cachedIssuerTrust
}

// cachedIssuerTrust is the trust built from a connection's credential issuer and raw trusted certificates.
type cachedIssuerTrust struct {
	issuer       string
	certificates string
	trust        *issuerTrust
}

// newIssuerTrustCache returns an empty issuer trust cache.
func newIssuerTrustCache() *issuerTrustCache {
	return &issuerTrustCache{entries: make(map[string]cachedIssuerTrust)}
}

// trustOf returns the trust of a credential issuer connection, building it when the cache has none for the
// connection as it is now. A nil cache builds it every time.
func (c *issuerTrustCache) trustOf(conn *providers.IDPDTO) (*issuerTrust, error) {
	if c == nil {
		return newIssuerTrust(conn)
	}
	issuer := idp.GetPropertyValue(conn.Properties, idp.PropCredentialIssuer)
	certificates := idp.GetPropertyValue(conn.Properties, idp.PropTrustedCertificates)
	c.mu.Lock()
	entry, ok := c.entries[conn.ID]
	c.mu.Unlock()
	if ok && entry.issuer == issuer && entry.certificates == certificates {
		return entry.trust, nil
	}
	trust, err := newIssuerTrust(conn)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.entries[conn.ID] = cachedIssuerTrust{issuer: issuer, certificates: certificates, trust: trust}
	c.mu.Unlock()
	return trust, nil
}
