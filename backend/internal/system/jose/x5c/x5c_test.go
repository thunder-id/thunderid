// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package x5c

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// issue creates a certificate signed by parent (self-signed when parent is nil).
func issue(t *testing.T, tmpl *x509.Certificate, parent *x509.Certificate, parentKey *ecdsa.PrivateKey,
) (*x509.Certificate, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl.SerialNumber = big.NewInt(time.Now().UnixNano())
	tmpl.NotBefore = time.Now().Add(-time.Hour)
	tmpl.NotAfter = time.Now().Add(time.Hour)
	if parent == nil {
		parent, parentKey = tmpl, key
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, &key.PublicKey, parentKey)
	require.NoError(t, err)
	cert, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	return cert, key
}

func TestPrepare(t *testing.T) {
	root, rootKey := issue(t, &x509.Certificate{
		Subject: pkix.Name{CommonName: "Root"}, IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign,
	}, nil, nil)
	leaf, _ := issue(t, &x509.Certificate{Subject: pkix.Name{CommonName: "Leaf"}}, root, rootKey)
	selfSigned, _ := issue(t, &x509.Certificate{Subject: pkix.Name{CommonName: "Alone"}}, nil, nil)

	t.Run("LeafOnly", func(t *testing.T) {
		for _, strict := range []bool{true, false} {
			res, err := Prepare([][]byte{leaf.Raw}, strict)
			require.NoError(t, err)
			require.Equal(t, [][]byte{leaf.Raw}, res.Chain)
			require.Empty(t, res.Warnings)
		}
	})

	t.Run("RootIsLeftOutWhenStrict", func(t *testing.T) {
		res, err := Prepare([][]byte{leaf.Raw, root.Raw}, true)
		require.NoError(t, err)
		require.Equal(t, [][]byte{leaf.Raw}, res.Chain)
		require.Empty(t, res.Warnings)
	})

	t.Run("RootIsKeptWithAWarningWhenLenient", func(t *testing.T) {
		res, err := Prepare([][]byte{leaf.Raw, root.Raw}, false)
		require.NoError(t, err)
		require.Equal(t, [][]byte{leaf.Raw, root.Raw}, res.Chain)
		require.Len(t, res.Warnings, 1)
		require.Contains(t, res.Warnings[0], "trust anchor")
	})

	t.Run("SelfSignedSigningCertificate", func(t *testing.T) {
		_, err := Prepare([][]byte{selfSigned.Raw}, true)
		require.ErrorIs(t, err, ErrInvalidChain)
		require.ErrorContains(t, err, "self-signed")

		res, err := Prepare([][]byte{selfSigned.Raw}, false)
		require.NoError(t, err)
		require.Equal(t, [][]byte{selfSigned.Raw}, res.Chain)
		require.Len(t, res.Warnings, 1)
	})

	t.Run("SameSubjectIsNotSelfSigned", func(t *testing.T) {
		// A certificate whose issuer name equals its subject name but that another key signed is not a root.
		impostor, _ := issue(t, &x509.Certificate{Subject: pkix.Name{CommonName: "Root"}}, root, rootKey)
		res, err := Prepare([][]byte{impostor.Raw}, true)
		require.NoError(t, err)
		require.Equal(t, [][]byte{impostor.Raw}, res.Chain)
	})

	t.Run("Invalid", func(t *testing.T) {
		_, err := Prepare(nil, false)
		require.ErrorIs(t, err, ErrInvalidChain)
		_, err = Prepare([][]byte{{1, 2, 3}}, true)
		require.ErrorIs(t, err, ErrInvalidChain)

		res, err := Prepare([][]byte{{1, 2, 3}}, false)
		require.NoError(t, err, "a lenient server goes on")
		require.Len(t, res.Warnings, 1)
	})
}

func TestCoversIdentifier(t *testing.T) {
	uri, err := url.Parse("https://issuer.example/tenant")
	require.NoError(t, err)
	cert, _ := issue(t, &x509.Certificate{
		Subject: pkix.Name{CommonName: "Issuer"}, DNSNames: []string{"issuer.example", "*.wild.example"},
		URIs: []*url.URL{uri},
	}, nil, nil)
	noSAN, _ := issue(t, &x509.Certificate{Subject: pkix.Name{CommonName: "issuer.example"}}, nil, nil)

	require.True(t, CoversIdentifier(cert, "https://issuer.example"))
	require.True(t, CoversIdentifier(cert, "https://issuer.example/"))
	require.True(t, CoversIdentifier(cert, "https://issuer.example:8443"), "the port is not part of the host")
	require.True(t, CoversIdentifier(cert, "https://a.wild.example"))
	require.False(t, CoversIdentifier(cert, "https://other.example/tenant"), "the URI SAN has another host")
	require.True(t, CoversIdentifier(cert, "https://issuer.example/tenant"), "a URI SAN equal to it")
	require.False(t, CoversIdentifier(cert, "https://other.example"))
	require.False(t, CoversIdentifier(cert, "not a url"))
	require.False(t, CoversIdentifier(cert, ""))
	require.False(t, CoversIdentifier(noSAN, "https://issuer.example"), "a common name alone does not name the issuer")
}
