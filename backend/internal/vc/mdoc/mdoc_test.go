// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package mdoc_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"errors"
	"math/big"
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"
	"github.com/stretchr/testify/require"

	"github.com/thunder-id/thunderid/internal/vc/mdoc"
	"github.com/thunder-id/thunderid/internal/vc/mdoc/mdoctest"
	"github.com/thunder-id/thunderid/internal/vc/statuslist"
)

const (
	pidDocType  = "eu.europa.ec.eudi.pid.1"
	clientID    = "x509_hash:abc"
	nonce       = "n-0S6_WzA2Mj"
	responseURI = "https://verifier.example/openid4vp/response"
)

type fixture struct {
	rootCert   *x509.Certificate
	issuerKey  *ecdsa.PrivateKey
	issuerCert *x509.Certificate
	deviceKey  *ecdsa.PrivateKey
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	rootKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	rootTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "root"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	rootDER, err := x509.CreateCertificate(rand.Reader, rootTmpl, rootTmpl, &rootKey.PublicKey, rootKey)
	require.NoError(t, err)
	rootCert, _ := x509.ParseCertificate(rootDER)

	issuerKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	issuerTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "issuer"},
		DNSNames:  []string{"issuer.example"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature,
	}
	issuerDER, err := x509.CreateCertificate(rand.Reader, issuerTmpl, rootCert, &issuerKey.PublicKey, rootKey)
	require.NoError(t, err)
	issuerCert, _ := x509.ParseCertificate(issuerDER)

	deviceKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	return &fixture{rootCert: rootCert, issuerKey: issuerKey, issuerCert: issuerCert, deviceKey: deviceKey}
}

func (f *fixture) sign(msg []byte) ([]byte, error) {
	digest := sha256.Sum256(msg)
	r, s, err := ecdsa.Sign(rand.Reader, f.issuerKey, digest[:])
	if err != nil {
		return nil, err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return sig, nil
}

func (f *fixture) issue(t *testing.T, validFrom, validUntil time.Time) string {
	t.Helper()
	issued, err := mdoc.Issue(mdoc.IssueParams{
		DocType:   pidDocType,
		Namespace: pidDocType,
		Elements: map[string]interface{}{
			"family_name": "Mustermann", "given_name": "Erika", "birth_date": "1984-01-26",
			"age_over_18": true, "nationality": []interface{}{"DE"}, "height": float64(170),
			"place_of_birth": map[string]interface{}{"locality": "Berlin"},
		},
		DeviceKey: &f.deviceKey.PublicKey,
		Signed:    time.Now(), ValidFrom: validFrom, ValidUntil: validUntil,
		X5Chain: [][]byte{f.issuerCert.Raw},
	}, f.sign)
	require.NoError(t, err)
	return issued
}

func (f *fixture) verifyChain(chain []*x509.Certificate) (*x509.Certificate, error) {
	roots := x509.NewCertPool()
	roots.AddCert(f.rootCert)
	opts := x509.VerifyOptions{Roots: roots, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny}}
	if _, err := chain[0].Verify(opts); err != nil {
		return nil, err
	}
	return chain[0], nil
}

func transcript(t *testing.T, n string) []byte {
	t.Helper()
	tr, err := mdoc.OpenID4VPSessionTranscript(clientID, n, []byte{1, 2, 3}, responseURI)
	require.NoError(t, err)
	return tr
}

func (f *fixture) params(t *testing.T) mdoc.VerifyParams {
	return mdoc.VerifyParams{
		DocType: pidDocType, SessionTranscript: transcript(t, nonce), Now: time.Now(),
		Leeway: 30 * time.Second, VerifyChain: f.verifyChain,
	}
}

func TestIssueAndVerifySelectiveDisclosure(t *testing.T) {
	f := newFixture(t)
	issued := f.issue(t, time.Now().Add(-time.Minute), time.Now().Add(time.Hour))
	presented, err := mdoctest.Present(issued, pidDocType,
		map[string][]string{pidDocType: {"given_name", "birth_date", "age_over_18", "nationality", "place_of_birth"}},
		transcript(t, nonce), f.deviceKey)
	require.NoError(t, err)

	v, err := mdoc.VerifyDeviceResponse(presented, f.params(t))
	require.NoError(t, err)
	el := v.Elements[pidDocType]
	require.Equal(t, "Erika", el["given_name"])
	require.Equal(t, "1984-01-26", el["birth_date"], "a full-date comes back as its string")
	require.Equal(t, true, el["age_over_18"])
	require.Equal(t, []interface{}{"DE"}, el["nationality"])
	require.Equal(t, map[string]interface{}{"locality": "Berlin"}, el["place_of_birth"])
	require.NotContains(t, el, "family_name", "undisclosed elements stay hidden")
	require.Equal(t, f.issuerCert.Raw, v.Issuer.Raw)
}

func TestIssuedEncoding(t *testing.T) {
	f := newFixture(t)
	raw, err := base64.RawURLEncoding.DecodeString(f.issue(t, time.Now(), time.Now().Add(time.Hour)))
	require.NoError(t, err)
	var doc map[string]cbor.RawMessage
	require.NoError(t, cbor.Unmarshal(raw, &doc))
	require.Contains(t, doc, "nameSpaces")
	require.Contains(t, doc, "issuerAuth")
}

func TestVerifyRejects(t *testing.T) {
	f := newFixture(t)
	valid := f.issue(t, time.Now().Add(-time.Minute), time.Now().Add(time.Hour))

	t.Run("wrong nonce", func(t *testing.T) {
		p, err := mdoctest.Present(valid, pidDocType, nil, transcript(t, "other"), f.deviceKey)
		require.NoError(t, err)
		_, err = mdoc.VerifyDeviceResponse(p, f.params(t))
		require.True(t, errors.Is(err, mdoc.ErrInvalidSignature), err)
	})
	t.Run("other device key", func(t *testing.T) {
		other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		p, err := mdoctest.Present(valid, pidDocType, nil, transcript(t, nonce), other)
		require.NoError(t, err)
		_, err = mdoc.VerifyDeviceResponse(p, f.params(t))
		require.True(t, errors.Is(err, mdoc.ErrInvalidSignature), err)
	})
	t.Run("expired", func(t *testing.T) {
		expired := f.issue(t, time.Now().Add(-2*time.Hour), time.Now().Add(-time.Hour))
		p, err := mdoctest.Present(expired, pidDocType, nil, transcript(t, nonce), f.deviceKey)
		require.NoError(t, err)
		_, err = mdoc.VerifyDeviceResponse(p, f.params(t))
		require.True(t, errors.Is(err, mdoc.ErrNotValid), err)
	})
	t.Run("untrusted issuer", func(t *testing.T) {
		other := newFixture(t)
		p, err := mdoctest.Present(valid, pidDocType, nil, transcript(t, nonce), f.deviceKey)
		require.NoError(t, err)
		params := f.params(t)
		params.VerifyChain = other.verifyChain
		_, err = mdoc.VerifyDeviceResponse(p, params)
		require.Error(t, err)
	})
	t.Run("wrong doctype", func(t *testing.T) {
		p, err := mdoctest.Present(valid, pidDocType, nil, transcript(t, nonce), f.deviceKey)
		require.NoError(t, err)
		params := f.params(t)
		params.DocType = "eu.europa.ec.av.1"
		_, err = mdoc.VerifyDeviceResponse(p, params)
		require.True(t, errors.Is(err, mdoc.ErrInvalidDocument), err)
	})
	t.Run("tampered value", func(t *testing.T) {
		p := tamper(t, valid, f)
		_, err := mdoc.VerifyDeviceResponse(p, f.params(t))
		require.True(t, errors.Is(err, mdoc.ErrInvalidSignature), err)
	})
}

// tamper rewrites the given_name item of an issued mdoc, keeping its digest ID, then presents it.
func tamper(t *testing.T, issued string, f *fixture) string {
	t.Helper()
	raw, _ := base64.RawURLEncoding.DecodeString(issued)
	var doc struct {
		NameSpaces map[string][]cbor.RawMessage `cbor:"nameSpaces"`
		IssuerAuth cbor.RawMessage              `cbor:"issuerAuth"`
	}
	require.NoError(t, cbor.Unmarshal(raw, &doc))
	for i, rawItem := range doc.NameSpaces[pidDocType] {
		var tag cbor.Tag
		require.NoError(t, cbor.Unmarshal(rawItem, &tag))
		var item map[string]interface{}
		require.NoError(t, cbor.Unmarshal(tag.Content.([]byte), &item))
		if item["elementIdentifier"] == "given_name" {
			item["elementValue"] = "Mallory"
			b, _ := cbor.Marshal(item)
			doc.NameSpaces[pidDocType][i], _ = cbor.Marshal(cbor.Tag{Number: 24, Content: b})
		}
	}
	out, _ := cbor.Marshal(doc)
	p, err := mdoctest.Present(base64.RawURLEncoding.EncodeToString(out), pidDocType, nil,
		transcript(t, nonce), f.deviceKey)
	require.NoError(t, err)
	return p
}

func TestSessionTranscriptShape(t *testing.T) {
	tr := transcript(t, nonce)
	var decoded []interface{}
	require.NoError(t, cbor.Unmarshal(tr, &decoded))
	require.Len(t, decoded, 3)
	require.Nil(t, decoded[0])
	require.Nil(t, decoded[1])
	handover := decoded[2].([]interface{})
	require.Equal(t, "OpenID4VPHandover", handover[0])
	require.Len(t, handover[1], 32)
}

func TestStatusReferenceRoundTrip(t *testing.T) {
	f := newFixture(t)
	ref := &statuslist.Reference{Index: 4242, URI: "https://issuer.example/openid4vci/status-lists/1"}
	issued, err := mdoc.Issue(mdoc.IssueParams{
		DocType: pidDocType, Namespace: pidDocType, Elements: map[string]interface{}{"given_name": "Erika"},
		DeviceKey: &f.deviceKey.PublicKey, Signed: time.Now(), ValidFrom: time.Now().Add(-time.Minute),
		ValidUntil: time.Now().Add(time.Hour), X5Chain: [][]byte{f.issuerCert.Raw}, Status: ref,
	}, f.sign)
	require.NoError(t, err)
	presented, err := mdoctest.Present(issued, pidDocType, nil, transcript(t, nonce), f.deviceKey)
	require.NoError(t, err)
	v, err := mdoc.VerifyDeviceResponse(presented, f.params(t))
	require.NoError(t, err)
	require.Equal(t, ref, v.Status)

	plain := f.issue(t, time.Now().Add(-time.Minute), time.Now().Add(time.Hour))
	presented, err = mdoctest.Present(plain, pidDocType, nil, transcript(t, nonce), f.deviceKey)
	require.NoError(t, err)
	v, err = mdoc.VerifyDeviceResponse(presented, f.params(t))
	require.NoError(t, err)
	require.Nil(t, v.Status)
}

func TestVerifyRejectsDuplicateMapKeys(t *testing.T) {
	f := newFixture(t)
	// {"status": 0, "status": 0}: a map that repeats a key is not valid CBOR (RFC 8949 section 5.6).
	dup := append([]byte{0xa2}, append(append([]byte{0x66}, "status"...), 0x00)...)
	dup = append(dup, append(append([]byte{0x66}, "status"...), 0x00)...)
	_, err := mdoc.VerifyDeviceResponse(base64.RawURLEncoding.EncodeToString(dup), f.params(t))
	require.ErrorIs(t, err, mdoc.ErrInvalidDocument)
	var dupErr *cbor.DupMapKeyError
	require.ErrorAs(t, err, &dupErr)
}

func TestOpenID4VPDCAPISessionTranscript(t *testing.T) {
	const origin = "https://login.example.com"
	thumbprint := []byte{1, 2, 3}

	raw, err := mdoc.OpenID4VPDCAPISessionTranscript(origin, nonce, thumbprint)
	require.NoError(t, err)

	// [null, null, ["OpenID4VPDCAPIHandover", sha256(cbor([origin, nonce, thumbprint]))]]
	var decoded []interface{}
	require.NoError(t, cbor.Unmarshal(raw, &decoded))
	require.Len(t, decoded, 3)
	require.Nil(t, decoded[0])
	require.Nil(t, decoded[1])
	handover := decoded[2].([]interface{})
	require.Equal(t, "OpenID4VPDCAPIHandover", handover[0])
	info, err := cbor.Marshal([]interface{}{origin, nonce, thumbprint})
	require.NoError(t, err)
	hash := sha256.Sum256(info)
	require.Equal(t, hash[:], handover[1])

	other, err := mdoc.OpenID4VPDCAPISessionTranscript("https://evil.example", nonce, thumbprint)
	require.NoError(t, err)
	require.NotEqual(t, raw, other, "the origin is bound")
	other, err = mdoc.OpenID4VPDCAPISessionTranscript(origin, "other-nonce", thumbprint)
	require.NoError(t, err)
	require.NotEqual(t, raw, other, "the nonce is bound")

	// Without a thumbprint (an unencrypted response) the third element is null.
	plain, err := mdoc.OpenID4VPDCAPISessionTranscript(origin, nonce, nil)
	require.NoError(t, err)
	info, err = cbor.Marshal([]interface{}{origin, nonce, nil})
	require.NoError(t, err)
	hash = sha256.Sum256(info)
	require.NoError(t, cbor.Unmarshal(plain, &decoded))
	require.Equal(t, hash[:], decoded[2].([]interface{})[1])

	redirect, err := mdoc.OpenID4VPSessionTranscript(clientID, nonce, thumbprint, responseURI)
	require.NoError(t, err)
	require.NotEqual(t, raw, redirect)
}
