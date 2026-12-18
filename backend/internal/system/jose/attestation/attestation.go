// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package attestation verifies the attestations a wallet provider issues about a wallet: the client
// attestation of OAuth 2.0 Attestation-Based Client Authentication (draft-ietf-oauth-attestation-based-client-auth)
// and the key attestation of OpenID for Verifiable Credential Issuance 1.0 (Appendix D). Both are JWTs signed
// by the wallet provider, whose certificate chain (x5c) is verified against configured trust anchors.
package attestation

import (
	"crypto"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/thunder-id/thunderid/internal/system/cryptolib"
	"github.com/thunder-id/thunderid/internal/system/jose/jws"
	"github.com/thunder-id/thunderid/internal/system/kmprovider/defaultkm"
)

// JWT types (typ header values).
const (
	TypClientAttestation    = "oauth-client-attestation+jwt"
	TypClientAttestationPoP = "oauth-client-attestation-pop+jwt"
	TypKeyAttestation       = "key-attestation+jwt"
)

// HTTP headers of attestation-based client authentication.
const (
	HeaderClientAttestation    = "OAuth-Client-Attestation"
	HeaderClientAttestationPoP = "OAuth-Client-Attestation-PoP"
)

// maxChainLength bounds the x5c chain a token may carry.
const maxChainLength = 5

// Errors returned by verification. Every error wraps ErrInvalid.
var (
	ErrInvalid   = errors.New("invalid attestation")
	ErrUntrusted = fmt.Errorf("%w: untrusted wallet provider", ErrInvalid)
	ErrExpired   = fmt.Errorf("%w: expired or not yet valid", ErrInvalid)
)

// Anchors holds the trusted wallet provider certificates.
type Anchors struct {
	roots *x509.CertPool
	count int
}

// ParseAnchors parses trusted certificates, each PEM text (one or more CERTIFICATE blocks) or
// base64 DER. An empty list gives empty anchors, which trust nothing.
func ParseAnchors(certs []string) (*Anchors, error) {
	parsed, err := ParseCertificates(certs)
	if err != nil {
		return nil, err
	}
	a := &Anchors{roots: x509.NewCertPool()}
	for _, c := range parsed {
		a.roots.AddCert(c)
		a.count++
	}
	return a, nil
}

// ParseCertificates parses certificates, each PEM text (one or more CERTIFICATE blocks) or base64 DER.
// Empty entries are skipped. Other trust lists of the VC settings, such as the providers of registration
// certificates, are written the same way.
func ParseCertificates(certs []string) ([]*x509.Certificate, error) {
	var out []*x509.Certificate
	for _, entry := range certs {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		parsed, err := parseCertificates(entry)
		if err != nil {
			return nil, err
		}
		out = append(out, parsed...)
	}
	return out, nil
}

// Empty reports whether no certificate is trusted.
func (a *Anchors) Empty() bool {
	return a == nil || a.count == 0
}

func parseCertificates(entry string) ([]*x509.Certificate, error) {
	if strings.HasPrefix(entry, "-----BEGIN") {
		var out []*x509.Certificate
		rest := []byte(entry)
		for {
			var block *pem.Block
			block, rest = pem.Decode(rest)
			if block == nil {
				break
			}
			if block.Type != "CERTIFICATE" {
				continue
			}
			c, err := x509.ParseCertificate(block.Bytes)
			if err != nil {
				return nil, fmt.Errorf("invalid trusted certificate: %w", err)
			}
			out = append(out, c)
		}
		if len(out) == 0 {
			return nil, errors.New("invalid trusted certificate: no CERTIFICATE block")
		}
		return out, nil
	}
	der, err := base64.StdEncoding.DecodeString(entry)
	if err != nil {
		return nil, fmt.Errorf("invalid trusted certificate: %w", err)
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, fmt.Errorf("invalid trusted certificate: %w", err)
	}
	return []*x509.Certificate{c}, nil
}

// Token is a decoded, not yet verified, compact JWS.
type Token struct {
	Raw     string
	Header  map[string]interface{}
	Payload map[string]interface{}
}

// Decode decodes a compact JWS without verifying it.
func Decode(token string) (*Token, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, fmt.Errorf("%w: not a compact JWS", ErrInvalid)
	}
	header, err := jws.DecodeHeader(token)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, fmt.Errorf("%w: payload: %w", ErrInvalid, err)
	}
	var payload map[string]interface{}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("%w: payload: %w", ErrInvalid, err)
	}
	return &Token{Raw: token, Header: header, Payload: payload}, nil
}

// Typ returns the typ header.
func (t *Token) Typ() string {
	typ, _ := t.Header["typ"].(string)
	return typ
}

// HasX5C reports whether the token carries a certificate chain.
func (t *Token) HasX5C() bool {
	_, ok := t.Header["x5c"]
	return ok
}

// Chain returns the token's x5c certificate chain, leaf first, without verifying it.
func (t *Token) Chain() ([]*x509.Certificate, error) {
	raw, ok := t.Header["x5c"].([]interface{})
	if !ok || len(raw) == 0 || len(raw) > maxChainLength {
		return nil, fmt.Errorf("%w: missing or malformed x5c", ErrInvalid)
	}
	chain := make([]*x509.Certificate, 0, len(raw))
	for _, entry := range raw {
		encoded, ok := entry.(string)
		if !ok {
			return nil, fmt.Errorf("%w: malformed x5c entry", ErrInvalid)
		}
		der, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			return nil, fmt.Errorf("%w: malformed x5c entry", ErrInvalid)
		}
		c, err := x509.ParseCertificate(der)
		if err != nil {
			return nil, fmt.Errorf("%w: malformed x5c entry", ErrInvalid)
		}
		chain = append(chain, c)
	}
	return chain, nil
}

// VerifyX5C verifies the token's signature with the leaf of its x5c chain, and the chain against
// anchors at now. It returns the leaf certificate.
func (t *Token) VerifyX5C(anchors *Anchors, now time.Time) (*x509.Certificate, error) {
	if anchors.Empty() {
		return nil, fmt.Errorf("%w: no trusted wallet providers configured", ErrUntrusted)
	}
	chain, err := t.Chain()
	if err != nil {
		return nil, err
	}
	inter := x509.NewCertPool()
	for _, c := range chain[1:] {
		inter.AddCert(c)
	}
	if _, err := chain[0].Verify(x509.VerifyOptions{
		Roots: anchors.roots, Intermediates: inter, CurrentTime: now,
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
	}); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUntrusted, err)
	}
	if err := t.VerifyWithKey(chain[0].PublicKey); err != nil {
		return nil, err
	}
	return chain[0], nil
}

// VerifyWithJWK verifies the token's signature with a public JWK.
func (t *Token) VerifyWithJWK(jwk map[string]interface{}) error {
	if _, private := jws.ContainsPrivateMember(jwk); private {
		return fmt.Errorf("%w: key carries private members", ErrInvalid)
	}
	key, err := defaultkm.JWKToPublicKey(jwk)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return t.VerifyWithKey(key)
}

// VerifyWithKey verifies the token's signature with a public key. "none" and symmetric algorithms
// are refused.
func (t *Token) VerifyWithKey(key crypto.PublicKey) error {
	alg, _ := t.Header["alg"].(string)
	if alg == "" || alg == "none" || strings.HasPrefix(alg, "HS") {
		return fmt.Errorf("%w: unsupported alg %q", ErrInvalid, alg)
	}
	signAlg, err := cryptolib.SignAlgorithmFor(cryptolib.Algorithm(alg))
	if err != nil {
		return fmt.Errorf("%w: unsupported alg %q", ErrInvalid, alg)
	}
	parts := strings.Split(t.Raw, ".")
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return fmt.Errorf("%w: signature encoding", ErrInvalid)
	}
	if err := cryptolib.Verify([]byte(parts[0]+"."+parts[1]), sig, signAlg, key); err != nil {
		return fmt.Errorf("%w: signature: %w", ErrInvalid, err)
	}
	return nil
}

// String returns a string claim.
func (t *Token) String(name string) string {
	v, _ := t.Payload[name].(string)
	return v
}

// Time returns a NumericDate claim, and whether it is present and numeric.
func (t *Token) Time(name string) (time.Time, bool) {
	v, ok := t.Payload[name].(float64)
	if !ok {
		return time.Time{}, false
	}
	return time.Unix(int64(v), 0), true
}

// checkWindow refuses a token past exp or before nbf, with leeway. requireExp makes exp mandatory.
func (t *Token) checkWindow(now time.Time, leeway time.Duration, requireExp bool) error {
	exp, hasExp := t.Time("exp")
	if _, present := t.Payload["exp"]; present && !hasExp {
		return fmt.Errorf("%w: exp is not a number", ErrInvalid)
	}
	if requireExp && !hasExp {
		return fmt.Errorf("%w: missing exp", ErrInvalid)
	}
	if hasExp && now.After(exp.Add(leeway)) {
		return ErrExpired
	}
	if nbf, ok := t.Time("nbf"); ok && now.Add(leeway).Before(nbf) {
		return ErrExpired
	}
	if iat, ok := t.Time("iat"); ok && now.Add(leeway).Before(iat) {
		return fmt.Errorf("%w: iat in the future", ErrInvalid)
	}
	return nil
}

// thumbprint returns the RFC 7638 thumbprint of a public JWK.
func thumbprint(jwk map[string]interface{}) (string, error) {
	jkt, err := jws.ComputeJKT(jwk)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return jkt, nil
}
