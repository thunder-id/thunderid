// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package x5c prepares the certificate chain a signer publishes in the x5c header of a JWS or the x5chain
// header of a COSE_Sign1: the signing certificate first, followed by the intermediate certificates, and no
// trust anchor. OpenID4VC HAIP 1.0 forbids the trust anchor in the chain, as it tells a verifier nothing it
// can trust, and a self-signed signing certificate has none to chain to.
package x5c

import (
	"bytes"
	"crypto/x509"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// ErrInvalidChain is returned for a chain that cannot be published.
var ErrInvalidChain = errors.New("invalid certificate chain")

// Result is a prepared chain.
type Result struct {
	// Chain is the DER chain to publish, the signing certificate first.
	Chain [][]byte
	// Warnings are the problems of a chain published as it is: the lenient mode reports them and goes on.
	Warnings []string
}

// Prepare checks a signer's certificate chain, the signing certificate first. With strict set it publishes
// the chain without its trust anchor and refuses a signing certificate that is its own trust anchor
// (self-signed). Without it the chain is published as it is, and each such problem is a warning.
func Prepare(chain [][]byte, strict bool) (*Result, error) {
	if len(chain) == 0 {
		return nil, fmt.Errorf("%w: no certificate", ErrInvalidChain)
	}
	result := &Result{Chain: chain}
	certs := make([]*x509.Certificate, 0, len(chain))
	for i, der := range chain {
		cert, err := x509.ParseCertificate(der)
		if err != nil {
			problem := fmt.Sprintf("certificate %d of the chain cannot be parsed: %v", i, err)
			if strict {
				return nil, fmt.Errorf("%w: %s", ErrInvalidChain, problem)
			}
			result.Warnings = append(result.Warnings, problem)
			return result, nil
		}
		certs = append(certs, cert)
	}

	switch {
	case len(certs) == 1 && isSelfSigned(certs[0]):
		const problem = "the signing certificate is self-signed, so it is its own trust anchor: " +
			"verifiers have no certificate to chain it to"
		if strict {
			return nil, fmt.Errorf("%w: %s", ErrInvalidChain, problem)
		}
		result.Warnings = append(result.Warnings, problem)
	case len(certs) > 1 && isSelfSigned(certs[len(certs)-1]):
		if strict {
			result.Chain = chain[:len(chain)-1]
		} else {
			result.Warnings = append(result.Warnings,
				"the chain ends with its trust anchor, which HAIP 1.0 leaves out of x5c")
		}
	}
	return result, nil
}

// CoversIdentifier reports whether a certificate names an issuer identifier, an HTTPS URL: through a dNSName
// subject alternative name covering its host, or a uniformResourceIdentifier equal to it (SD-JWT VC, for a
// credential signed with an x5c header). A wallet that checks it refuses credentials signed under a
// certificate that does not.
func CoversIdentifier(cert *x509.Certificate, identifier string) bool {
	u, err := url.Parse(identifier)
	if err != nil || u.Hostname() == "" {
		return false
	}
	if cert.VerifyHostname(u.Hostname()) == nil {
		return true
	}
	want := strings.TrimRight(identifier, "/")
	for _, uri := range cert.URIs {
		if strings.TrimRight(uri.String(), "/") == want {
			return true
		}
	}
	return false
}

// isSelfSigned reports whether a certificate is signed by its own key. It checks the signature directly:
// CheckSignatureFrom would refuse a signer that is not a CA, which a self-signed signing certificate usually is.
func isSelfSigned(cert *x509.Certificate) bool {
	return bytes.Equal(cert.RawSubject, cert.RawIssuer) &&
		cert.CheckSignature(cert.SignatureAlgorithm, cert.RawTBSCertificate, cert.Signature) == nil
}
