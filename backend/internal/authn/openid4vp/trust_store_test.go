// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vp

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/idp"
	"github.com/thunder-id/thunderid/internal/system/cmodels"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

type OpenID4VPTrustStoreTestSuite struct {
	suite.Suite
}

func TestOpenID4VPTrustStoreTestSuite(t *testing.T) {
	suite.Run(t, new(OpenID4VPTrustStoreTestSuite))
}

// certPEM encodes a certificate as a PEM string.
func certPEM(cert *x509.Certificate) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw}))
}

// leafChainTo mints a leaf certificate signed by root and returns the leaf-first
// chain (leaf only; the root is the trust anchor and is not part of x5c).
func leafChainTo(t *testing.T, root *x509.Certificate, rootKey *ecdsa.PrivateKey) []*x509.Certificate {
	t.Helper()
	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber:   big.NewInt(2),
		Subject:        pkix.Name{CommonName: "test-issuer"},
		NotBefore:      time.Now().Add(-time.Hour),
		NotAfter:       time.Now().Add(24 * time.Hour),
		KeyUsage:       x509.KeyUsageDigitalSignature,
		SubjectKeyId:   []byte{0x11, 0x22, 0x33, 0x44},
		AuthorityKeyId: root.SubjectKeyId,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, root, &leafKey.PublicKey, rootKey)
	require.NoError(t, err)
	leaf, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	return []*x509.Certificate{leaf}
}

// caCertWithSKI mints a self-signed CA certificate carrying the given SubjectKeyId.
func caCertWithSKI(t *testing.T, ski []byte) *x509.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test-root-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		SubjectKeyId:          ski,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	cert, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	return cert
}

// newTestConnection builds a credential issuer connection trusting the certificates.
func newTestConnection(
	t *testing.T, id, issuer, subjectClaim string, certs ...*x509.Certificate,
) *providers.IDPDTO {
	t.Helper()
	entries := make([]idp.TrustedCertificate, 0, len(certs))
	for i, cert := range certs {
		entries = append(entries, idp.TrustedCertificate{Name: fmt.Sprintf("ca-%d", i), Certificate: certPEM(cert)})
	}
	encoded, err := json.Marshal(entries)
	require.NoError(t, err)
	props := make([]cmodels.Property, 0, 3)
	for name, value := range map[string]string{
		idp.PropCredentialIssuer:    issuer,
		idp.PropSubjectClaim:        subjectClaim,
		idp.PropTrustedCertificates: string(encoded),
	} {
		prop, err := cmodels.NewProperty(name, value, false)
		require.NoError(t, err)
		props = append(props, *prop)
	}
	return &providers.IDPDTO{ID: id, Name: id, Type: providers.IDPTypeVCIssuer, Properties: props}
}

func (suite *OpenID4VPTrustStoreTestSuite) TestNewIssuerTrustVerifiesChain() {
	t := suite.T()
	root, rootKey := newTestRootCA(t)

	trust, err := newIssuerTrust(newTestConnection(t, "issuer-1", testIssuer, "sub", root))
	suite.Require().NoError(err)
	suite.Equal("issuer-1", trust.connectionID)
	suite.Equal(testIssuer, trust.issuer)

	leaf, err := trust.store.verifyChain(leafChainTo(t, root, rootKey), time.Now())
	suite.Require().NoError(err)
	suite.NotNil(leaf)

	otherRoot, otherKey := newTestRootCA(t)
	_, err = trust.store.verifyChain(leafChainTo(t, otherRoot, otherKey), time.Now())
	suite.ErrorIs(err, ErrUntrustedIssuer)

	_, err = trust.store.verifyChain(nil, time.Now())
	suite.ErrorIs(err, ErrUntrustedIssuer)
}

func (suite *OpenID4VPTrustStoreTestSuite) TestNewIssuerTrustAcceptsPinnedIssuerCertificate() {
	t := suite.T()
	root, rootKey := newTestRootCA(t)
	chain := leafChainTo(t, root, rootKey)

	trust, err := newIssuerTrust(newTestConnection(t, "issuer-1", testIssuer, "sub", chain[0]))
	suite.Require().NoError(err)

	leaf, err := trust.store.verifyChain(chain, time.Now())
	suite.Require().NoError(err)
	suite.Equal(chain[0], leaf)
}

func (suite *OpenID4VPTrustStoreTestSuite) TestNewIssuerTrustRejectsInvalidCertificates() {
	conn := newTestConnection(suite.T(), "issuer-1", testIssuer, "sub")
	for i, prop := range conn.Properties {
		if prop.GetName() == idp.PropTrustedCertificates {
			broken, err := cmodels.NewProperty(idp.PropTrustedCertificates,
				`[{"name":"broken","certificate":"not pem"}]`, false)
			suite.Require().NoError(err)
			conn.Properties[i] = *broken
		}
	}
	_, err := newIssuerTrust(conn)
	suite.ErrorContains(err, "broken")

	malformed, err := cmodels.NewProperty(idp.PropTrustedCertificates, "{", false)
	suite.Require().NoError(err)
	_, err = newIssuerTrust(&providers.IDPDTO{ID: "issuer-1", Properties: []cmodels.Property{*malformed}})
	suite.Error(err)
}

// The cache reuses a connection's trust while its credential issuer and certificates are unchanged, and builds it
// again when either changes.
func (suite *OpenID4VPTrustStoreTestSuite) TestIssuerTrustCache() {
	t := suite.T()
	root, _ := newTestRootCA(t)
	otherRoot, _ := newTestRootCA(t)
	cache := newIssuerTrustCache()

	first, err := cache.trustOf(newTestConnection(t, "issuer-1", testIssuer, "sub", root))
	suite.Require().NoError(err)
	again, err := cache.trustOf(newTestConnection(t, "issuer-1", testIssuer, "sub", root))
	suite.Require().NoError(err)
	suite.Same(first, again)

	rotated, err := cache.trustOf(newTestConnection(t, "issuer-1", testIssuer, "sub", otherRoot))
	suite.Require().NoError(err)
	suite.NotSame(first, rotated)
	suite.Equal([]*x509.Certificate{otherRoot}, rotated.store.certs)

	renamed, err := cache.trustOf(newTestConnection(t, "issuer-1", "https://other.example", "sub", otherRoot))
	suite.Require().NoError(err)
	suite.NotSame(rotated, renamed)
	suite.Equal("https://other.example", renamed.issuer)

	other, err := cache.trustOf(newTestConnection(t, "issuer-2", "https://other.example", "sub", otherRoot))
	suite.Require().NoError(err)
	suite.NotSame(renamed, other)
	suite.Equal("issuer-2", other.connectionID)

	_, err = cache.trustOf(withProperty(newTestConnection(t, "issuer-3", testIssuer, "sub", root),
		mustProperty(t, idp.PropTrustedCertificates, "{")))
	suite.Error(err)
	suite.NotContains(cache.entries, "issuer-3")

	var none *issuerTrustCache
	built, err := none.trustOf(newTestConnection(t, "issuer-1", testIssuer, "sub", root))
	suite.Require().NoError(err)
	suite.Equal("issuer-1", built.connectionID)
}

func (suite *OpenID4VPTrustStoreTestSuite) TestKeyIDs() {
	rootA := caCertWithSKI(suite.T(), []byte{0xaa, 0x01})
	rootB := caCertWithSKI(suite.T(), []byte{0xbb, 0x02})
	skiA := base64.RawURLEncoding.EncodeToString(rootA.SubjectKeyId)
	skiB := base64.RawURLEncoding.EncodeToString(rootB.SubjectKeyId)

	suite.Run("deduplicated in order", func() {
		store := newTrustAnchorStore([]*x509.Certificate{rootB, rootA, rootB})
		suite.Equal([]string{skiB, skiA}, store.keyIDs())
	})

	suite.Run("nil when an anchor has no SubjectKeyId", func() {
		noSKI := caCertWithSKI(suite.T(), nil)
		noSKI.SubjectKeyId = nil
		store := newTrustAnchorStore([]*x509.Certificate{rootA, noSKI})
		suite.Nil(store.keyIDs())
	})
}
