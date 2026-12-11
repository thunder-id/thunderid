// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package truststore

import (
	"crypto/sha1" //nolint:gosec // RFC 5280 key identifier method, not a security hash.
	"crypto/x509"
	"encoding/asn1"
	"encoding/base64"
	"fmt"

	"github.com/thunder-id/thunderid/pkg/thunderidengine/config"
)

// Initialize builds the trust store from the configured trust anchor entries,
// resolving relative certificate paths against serverHome.
func Initialize(entries []config.TrustedAnchorEntry, serverHome string) (TrustStoreInterface, error) {
	roots := x509.NewCertPool()
	anchors := make([]anchor, 0, len(entries))
	skiOwners := make(map[string]string, len(entries))
	for _, ta := range entries {
		if ta.Name == "" || ta.CertFile == "" {
			return nil, fmt.Errorf("%w: trust anchor requires name and cert_file", ErrInvalidConfig)
		}
		cert, err := loadCertificate(resolvePath(serverHome, ta.CertFile))
		if err != nil {
			return nil, fmt.Errorf("failed to load trust anchor %q: %w", ta.Name, err)
		}
		ski, err := subjectKeyID(cert)
		if err != nil {
			return nil, fmt.Errorf("failed to read key identifier of trust anchor %q: %w", ta.Name, err)
		}
		// Anchors are looked up by key identifier, so two anchors sharing one would shadow each other.
		if owner, ok := skiOwners[ski]; ok {
			return nil, fmt.Errorf("%w: trust anchors %q and %q have the same key identifier",
				ErrInvalidConfig, owner, ta.Name)
		}
		skiOwners[ski] = ta.Name
		roots.AddCert(cert)
		anchors = append(anchors, anchor{
			info: TrustAnchorInfo{
				Name:     ta.Name,
				Subject:  cert.Subject.String(),
				SKI:      ski,
				NotAfter: cert.NotAfter,
			},
			cert: cert,
		})
	}
	return &trustStore{roots: roots, anchors: anchors}, nil
}

// subjectKeyID returns the base64url SubjectKeyId of cert. A certificate without the extension gets
// the RFC 5280 section 4.2.1.2 method 1 identifier: the SHA-1 hash of its subjectPublicKey.
func subjectKeyID(cert *x509.Certificate) (string, error) {
	if len(cert.SubjectKeyId) > 0 {
		return base64.RawURLEncoding.EncodeToString(cert.SubjectKeyId), nil
	}
	var spki struct {
		Algorithm asn1.RawValue
		PublicKey asn1.BitString
	}
	if _, err := asn1.Unmarshal(cert.RawSubjectPublicKeyInfo, &spki); err != nil {
		return "", err
	}
	sum := sha1.Sum(spki.PublicKey.Bytes) //nolint:gosec // RFC 5280 key identifier method.
	return base64.RawURLEncoding.EncodeToString(sum[:]), nil
}
