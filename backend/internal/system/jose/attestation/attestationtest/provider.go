// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package attestationtest mints wallet provider attestations for tests.
package attestationtest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"testing"
	"time"
)

// Provider is a test wallet provider with a self-signed certificate.
type Provider struct {
	Key     *ecdsa.PrivateKey
	Cert    *x509.Certificate
	CertPEM string
}

// NewProvider creates a wallet provider.
func NewProvider(t testing.TB) *Provider {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: "Test Wallet Provider"},
		NotBefore:    time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		BasicConstraintsValid: true, IsCA: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	return &Provider{
		Key: key, Cert: cert,
		CertPEM: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
	}
}

// NewKey returns a P-256 key.
func NewKey(t testing.TB) *ecdsa.PrivateKey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// JWK returns the public JWK of a P-256 key.
func JWK(pub *ecdsa.PublicKey) map[string]interface{} {
	raw, _ := pub.Bytes()
	return map[string]interface{}{
		"kty": "EC", "crv": "P-256",
		"x": base64.RawURLEncoding.EncodeToString(raw[1:33]),
		"y": base64.RawURLEncoding.EncodeToString(raw[33:]),
	}
}

// ClientAttestation mints a client attestation for clientID bound to instance, valid until exp.
func (p *Provider) ClientAttestation(
	t testing.TB, clientID string, instance *ecdsa.PublicKey, exp time.Time,
) string {
	t.Helper()
	return Sign(t, p.Key, map[string]interface{}{
		"typ": "oauth-client-attestation+jwt", "alg": "ES256",
		"x5c": []string{base64.StdEncoding.EncodeToString(p.Cert.Raw)},
	}, map[string]interface{}{
		"iss": "https://wallet-provider.example", "sub": clientID,
		"iat": time.Now().Unix(), "exp": exp.Unix(),
		"cnf": map[string]interface{}{"jwk": JWK(instance)},
	})
}

// PoP mints a client attestation proof of possession.
func PoP(t testing.TB, instance *ecdsa.PrivateKey, clientID, aud, jti string, iat time.Time) string {
	t.Helper()
	return Sign(t, instance, map[string]interface{}{
		"typ": "oauth-client-attestation-pop+jwt", "alg": "ES256",
	}, map[string]interface{}{"iss": clientID, "aud": aud, "jti": jti, "iat": iat.Unix()})
}

// KeyAttestation mints a key attestation for keys, with extra claims such as nonce or key_storage.
func (p *Provider) KeyAttestation(
	t testing.TB, keys []*ecdsa.PublicKey, extra map[string]interface{},
) string {
	t.Helper()
	attested := make([]interface{}, 0, len(keys))
	for _, k := range keys {
		attested = append(attested, JWK(k))
	}
	claims := map[string]interface{}{
		"iss": "https://wallet-provider.example", "iat": time.Now().Unix(),
		"exp": time.Now().Add(time.Hour).Unix(), "attested_keys": attested,
	}
	for k, v := range extra {
		claims[k] = v
	}
	return Sign(t, p.Key, map[string]interface{}{
		"typ": "key-attestation+jwt", "alg": "ES256",
		"x5c": []string{base64.StdEncoding.EncodeToString(p.Cert.Raw)},
	}, claims)
}

// Sign signs a compact ES256 JWS.
func Sign(t testing.TB, key *ecdsa.PrivateKey, header, payload map[string]interface{}) string {
	t.Helper()
	h, _ := json.Marshal(header)
	c, _ := json.Marshal(payload)
	input := base64.RawURLEncoding.EncodeToString(h) + "." + base64.RawURLEncoding.EncodeToString(c)
	digest := sha256.Sum256([]byte(input))
	r, s, err := ecdsa.Sign(rand.Reader, key, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}
