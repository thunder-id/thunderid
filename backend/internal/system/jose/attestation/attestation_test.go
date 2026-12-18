// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package attestation_test

import (
	"crypto/ecdsa"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/jose/attestation"
	"github.com/thunder-id/thunderid/internal/system/jose/attestation/attestationtest"
)

const (
	testClient = "wallet-solution"
	testAS     = "https://as.example"
)

type AttestationTestSuite struct {
	suite.Suite
	provider *attestationtest.Provider
	anchors  *attestation.Anchors
	instance *ecdsa.PrivateKey
}

func TestAttestationTestSuite(t *testing.T) {
	suite.Run(t, new(AttestationTestSuite))
}

func (s *AttestationTestSuite) SetupTest() {
	s.provider = attestationtest.NewProvider(s.T())
	anchors, err := attestation.ParseAnchors([]string{s.provider.CertPEM})
	s.Require().NoError(err)
	s.anchors = anchors
	s.instance = attestationtest.NewKey(s.T())
}

func (s *AttestationTestSuite) params() attestation.ClientParams {
	return attestation.ClientParams{
		Anchors: s.anchors, Audience: testAS, ClientID: testClient, Now: time.Now(),
		Leeway: 30 * time.Second, MaxPoPAge: 5 * time.Minute,
	}
}

func (s *AttestationTestSuite) wia() string {
	return s.provider.ClientAttestation(s.T(), testClient, &s.instance.PublicKey, time.Now().Add(time.Hour))
}

func (s *AttestationTestSuite) TestValidClientAttestation() {
	pop := attestationtest.PoP(s.T(), s.instance, testClient, testAS, "j1", time.Now())
	got, err := attestation.VerifyClient(s.wia(), pop, s.params())
	s.Require().NoError(err)
	s.Equal(testClient, got.ClientID)
	s.Equal("j1", got.PoPJTI)
	s.True(got.PoPExpiry.After(time.Now()))
}

func (s *AttestationTestSuite) TestClientAttestationRejections() {
	other := attestationtest.NewKey(s.T())
	stranger := attestationtest.NewProvider(s.T())
	cases := map[string]struct {
		wia, pop string
		mutate   func(*attestation.ClientParams)
	}{
		"missing PoP": {wia: s.wia()},
		"PoP signed by another key": {
			wia: s.wia(), pop: attestationtest.PoP(s.T(), other, testClient, testAS, "j", time.Now()),
		},
		"PoP for another server": {
			wia: s.wia(), pop: attestationtest.PoP(s.T(), s.instance, testClient, "https://other", "j", time.Now()),
		},
		"PoP issued by another client": {
			wia: s.wia(), pop: attestationtest.PoP(s.T(), s.instance, "someone", testAS, "j", time.Now()),
		},
		"stale PoP": {
			wia: s.wia(), pop: attestationtest.PoP(s.T(), s.instance, testClient, testAS, "j",
				time.Now().Add(-time.Hour)),
		},
		"untrusted provider": {
			wia: stranger.ClientAttestation(s.T(), testClient, &s.instance.PublicKey, time.Now().Add(time.Hour)),
			pop: attestationtest.PoP(s.T(), s.instance, testClient, testAS, "j", time.Now()),
		},
		"expired attestation": {
			wia: s.provider.ClientAttestation(s.T(), testClient, &s.instance.PublicKey, time.Now().Add(-time.Hour)),
			pop: attestationtest.PoP(s.T(), s.instance, testClient, testAS, "j", time.Now()),
		},
		"attestation for another client": {
			wia: s.provider.ClientAttestation(s.T(), "someone", &s.instance.PublicKey, time.Now().Add(time.Hour)),
			pop: attestationtest.PoP(s.T(), s.instance, "someone", testAS, "j", time.Now()),
		},
		"no anchors": {
			wia: s.wia(), pop: attestationtest.PoP(s.T(), s.instance, testClient, testAS, "j", time.Now()),
			mutate: func(p *attestation.ClientParams) { p.Anchors = nil },
		},
		"nonce required": {
			wia: s.wia(), pop: attestationtest.PoP(s.T(), s.instance, testClient, testAS, "j", time.Now()),
			mutate: func(p *attestation.ClientParams) { p.Nonce = "server-nonce" },
		},
	}
	for name, c := range cases {
		p := s.params()
		if c.mutate != nil {
			c.mutate(&p)
		}
		_, err := attestation.VerifyClient(c.wia, c.pop, p)
		s.Truef(errors.Is(err, attestation.ErrInvalid), "%s: %v", name, err)
	}
}

func (s *AttestationTestSuite) TestProviderKeyWithoutX5C() {
	wia := attestationtest.Sign(s.T(), s.provider.Key,
		map[string]interface{}{"typ": attestation.TypClientAttestation, "alg": "ES256", "kid": "wp-1"},
		map[string]interface{}{
			"iss": "wp", "sub": testClient, "exp": time.Now().Add(time.Hour).Unix(),
			"cnf": map[string]interface{}{"jwk": attestationtest.JWK(&s.instance.PublicKey)},
		})
	pop := attestationtest.PoP(s.T(), s.instance, testClient, testAS, "j", time.Now())
	p := s.params()
	p.Anchors = nil
	p.ProviderKeys = func(kid string) (map[string]interface{}, error) {
		if kid == "wp-1" {
			return attestationtest.JWK(&s.provider.Key.PublicKey), nil
		}
		return nil, nil
	}
	_, err := attestation.VerifyClient(wia, pop, p)
	s.Require().NoError(err)
}

func (s *AttestationTestSuite) TestKeyAttestation() {
	k1, k2 := attestationtest.NewKey(s.T()), attestationtest.NewKey(s.T())
	token := s.provider.KeyAttestation(s.T(), []*ecdsa.PublicKey{&k1.PublicKey, &k2.PublicKey},
		map[string]interface{}{"nonce": "n", "key_storage": []string{"iso_18045_high"}})
	ka, err := attestation.VerifyKey(token, attestation.KeyParams{
		Anchors: s.anchors, Now: time.Now(), RequiredKeyStorage: []string{"iso_18045_high"},
	})
	s.Require().NoError(err)
	s.Len(ka.AttestedKeys, 2)
	s.Equal("n", ka.Nonce)
	s.True(ka.Attests(attestationtest.JWK(&k2.PublicKey)))
	s.False(ka.Attests(attestationtest.JWK(&s.instance.PublicKey)))

	_, err = attestation.VerifyKey(token, attestation.KeyParams{
		Anchors: s.anchors, Now: time.Now(), RequiredKeyStorage: []string{"iso_18045_moderate_plus"},
	})
	s.Error(err, "a storage level not attested is refused")

	stranger := attestationtest.NewProvider(s.T())
	_, err = attestation.VerifyKey(stranger.KeyAttestation(s.T(), []*ecdsa.PublicKey{&k1.PublicKey}, nil),
		attestation.KeyParams{Anchors: s.anchors, Now: time.Now()})
	s.ErrorIs(err, attestation.ErrUntrusted)
}

func (s *AttestationTestSuite) TestParseAnchors() {
	a, err := attestation.ParseAnchors(nil)
	s.Require().NoError(err)
	s.True(a.Empty())
	_, err = attestation.ParseAnchors([]string{"not a certificate"})
	s.Error(err)
}

func (s *AttestationTestSuite) TestParseCertificates() {
	block, _ := pem.Decode([]byte(s.provider.CertPEM))
	s.Require().NotNil(block)
	certs, err := attestation.ParseCertificates([]string{s.provider.CertPEM, " ",
		base64.StdEncoding.EncodeToString(block.Bytes)})
	s.Require().NoError(err)
	s.Require().Len(certs, 2)
	s.True(certs[0].Equal(certs[1]))
	_, err = attestation.ParseCertificates([]string{"-----BEGIN PUBLIC KEY-----\nAAAA\n-----END PUBLIC KEY-----"})
	s.Error(err)
}

func (s *AttestationTestSuite) TestChain() {
	block, _ := pem.Decode([]byte(s.provider.CertPEM))
	s.Require().NotNil(block)
	tok := &attestation.Token{Header: map[string]interface{}{
		"x5c": []interface{}{base64.StdEncoding.EncodeToString(block.Bytes)}}}
	chain, err := tok.Chain()
	s.Require().NoError(err)
	s.Len(chain, 1)
	for _, x5c := range []interface{}{nil, []interface{}{}, []interface{}{1}, []interface{}{"%%"},
		[]interface{}{base64.StdEncoding.EncodeToString([]byte("not der"))}} {
		_, err = (&attestation.Token{Header: map[string]interface{}{"x5c": x5c}}).Chain()
		s.ErrorIs(err, attestation.ErrInvalid)
	}
}
