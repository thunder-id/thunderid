// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package regcerttest issues registration certificates (EUDI WRPRC) for tests: a registrar CA, a signer
// it certified, and compact JWS certificates signed with ES256.
package regcerttest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Subject is the sub of the certificates Issue signs by default.
const Subject = "NTRSE-123456"

// Registrar is a provider of registration certificates.
type Registrar struct {
	CA        *x509.Certificate
	Signer    *x509.Certificate
	SignerKey *ecdsa.PrivateKey
}

// NewRegistrar creates a registrar CA and a signer.
func NewRegistrar(t *testing.T) *Registrar {
	t.Helper()
	caKey := newKey(t)
	ca := NewCertificate(t, pkix.Name{CommonName: "Test Registrar CA"}, &caKey.PublicKey, nil, caKey, true)
	key := newKey(t)
	signer := NewCertificate(t, pkix.Name{CommonName: "Test Registrar"}, &key.PublicKey, ca, caKey, false)
	return &Registrar{CA: ca, Signer: signer, SignerKey: key}
}

// CAPEM returns the CA certificate as PEM.
func (r *Registrar) CAPEM() string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: r.CA.Raw}))
}

// VerifierPayload returns the payload of a verifier's certificate registering the PID given_name and
// family_name (SD-JWT VC, vct urn:eudi:pid:1).
func VerifierPayload() map[string]interface{} {
	return map[string]interface{}{
		"sub":          Subject,
		"name":         "Bank of Asgard",
		"sub_ln":       "Bank of Asgard AB",
		"country":      "SE",
		"entitlements": []interface{}{"https://uri.etsi.org/19475/Entitlement/Service_Provider"},
		"purpose":      []interface{}{map[string]interface{}{"lang": "en", "value": "Open an account"}},
		"credentials": []interface{}{map[string]interface{}{
			"format": "dc+sd-jwt",
			"meta":   map[string]interface{}{"vct_values": []interface{}{"urn:eudi:pid:1"}},
			"claim": []interface{}{
				map[string]interface{}{"path": []interface{}{"given_name"}},
				map[string]interface{}{"path": []interface{}{"family_name"}},
			},
		}},
		"intended_use_id": "account-opening",
		"iat":             time.Now().Add(-time.Hour).Unix(),
		"exp":             time.Now().Add(30 * 24 * time.Hour).Unix(),
	}
}

// Issue signs a certificate with payload; edit, when set, changes the header or payload first.
func (r *Registrar) Issue(
	t *testing.T, payload map[string]interface{}, edit func(header, payload map[string]interface{}),
) string {
	t.Helper()
	header := map[string]interface{}{
		"alg": "ES256", "typ": "rc-wrp+jwt",
		"x5c": []string{base64.StdEncoding.EncodeToString(r.Signer.Raw)},
	}
	if edit != nil {
		edit(header, payload)
	}
	h, err := json.Marshal(header)
	require.NoError(t, err)
	p, err := json.Marshal(payload)
	require.NoError(t, err)
	input := base64.RawURLEncoding.EncodeToString(h) + "." + base64.RawURLEncoding.EncodeToString(p)
	digest := sha256.Sum256([]byte(input))
	rs, ss, err := ecdsa.Sign(rand.Reader, r.SignerKey, digest[:])
	require.NoError(t, err)
	sig := make([]byte, 64)
	rs.FillBytes(sig[:32])
	ss.FillBytes(sig[32:])
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}

// NewAccessCertificate returns a self-signed certificate whose subject carries organizationIdentifier
// orgID, as a verifier's or issuer's signing certificate does.
func NewAccessCertificate(t *testing.T, orgID string) *x509.Certificate {
	t.Helper()
	key := newKey(t)
	name := pkix.Name{CommonName: "Access", ExtraNames: []pkix.AttributeTypeAndValue{
		{Type: asn1.ObjectIdentifier{2, 5, 4, 97}, Value: orgID},
	}}
	return NewCertificate(t, name, &key.PublicKey, nil, key, false)
}

// NewCertificate issues a certificate; a nil parent makes it self-signed.
func NewCertificate(t *testing.T, subject pkix.Name, pub *ecdsa.PublicKey, parent *x509.Certificate,
	parentKey *ecdsa.PrivateKey, isCA bool) *x509.Certificate {
	t.Helper()
	serial, err := rand.Int(rand.Reader, big.NewInt(1<<62))
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber: serial, Subject: subject,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		BasicConstraintsValid: true, IsCA: isCA,
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
	}
	if parent == nil {
		parent = tmpl
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, pub, parentKey)
	require.NoError(t, err)
	cert, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	return cert
}

func newKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	return key
}
