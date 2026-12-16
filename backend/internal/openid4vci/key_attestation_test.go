// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vci

import (
	"context"
	"crypto/ecdsa"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/jose/attestation"
	"github.com/thunder-id/thunderid/internal/system/jose/attestation/attestationtest"
	"github.com/thunder-id/thunderid/internal/vc/credential"
)

type KeyAttestationTestSuite struct {
	suite.Suite
	provider *attestationtest.Provider
	policy   keyAttestationPolicy
	store    openID4VCIStoreInterface
	nonce    string
}

func TestKeyAttestationTestSuite(t *testing.T) {
	suite.Run(t, new(KeyAttestationTestSuite))
}

func (s *KeyAttestationTestSuite) SetupTest() {
	s.provider = attestationtest.NewProvider(s.T())
	anchors, err := attestation.ParseAnchors([]string{s.provider.CertPEM})
	s.Require().NoError(err)
	s.policy = keyAttestationPolicy{Anchors: anchors, RequiredFor: []string{"pid"}}
	s.store = newStatefulStore(s.T())
	s.nonce = "c-nonce"
	s.Require().NoError(s.store.SaveNonce(context.Background(), s.nonce,
		&nonceRecord{ExpiresAt: time.Now().Add(time.Minute)}))
}

func (s *KeyAttestationTestSuite) service() *openid4vciService {
	svc := newTestService(s.T(), s.store)
	svc.cfg.KeyAttestation = s.policy
	return svc
}

// proofWithAttestation signs a jwt proof with key, carrying a key attestation in its header.
func (s *KeyAttestationTestSuite) proofWithAttestation(key *ecdsa.PrivateKey, ka string, withJWK bool) string {
	header := map[string]interface{}{"alg": "ES256", "typ": proofType, keyAttestationHeader: ka}
	if withJWK {
		header["jwk"] = attestationtest.JWK(&key.PublicKey)
	}
	return attestationtest.Sign(s.T(), key, header, map[string]interface{}{
		"aud": testIssuer, "nonce": s.nonce, "iat": time.Now().Unix(),
	})
}

// A jwt proof carrying a key attestation covers every attested key: one credential per key.
func (s *KeyAttestationTestSuite) TestJWTProofWithKeyAttestationCoversAttestedKeys() {
	k1, k2 := attestationtest.NewKey(s.T()), attestationtest.NewKey(s.T())
	for _, withJWK := range []bool{true, false} {
		s.SetupTest()
		ka := s.provider.KeyAttestation(s.T(), []*ecdsa.PublicKey{&k1.PublicKey, &k2.PublicKey}, nil)
		keys, err := s.service().verifyProofs(context.Background(),
			[]Proof{{ProofType: proofTypeJWT, JWT: s.proofWithAttestation(k1, ka, withJWK)}}, true)
		s.Require().NoError(err)
		s.Len(keys, 2)
	}
}

func (s *KeyAttestationTestSuite) TestProofKeyMustBeAttested() {
	k1, other := attestationtest.NewKey(s.T()), attestationtest.NewKey(s.T())
	ka := s.provider.KeyAttestation(s.T(), []*ecdsa.PublicKey{&k1.PublicKey}, nil)
	for _, withJWK := range []bool{true, false} {
		_, err := s.service().verifyProofs(context.Background(),
			[]Proof{{ProofType: proofTypeJWT, JWT: s.proofWithAttestation(other, ka, withJWK)}}, false)
		s.ErrorIs(err, ErrInvalidProof)
	}
}

// A key attestation carried by a jwt proof must have been made for the proof's c_nonce, when it names one.
func (s *KeyAttestationTestSuite) TestJWTProofAttestationNonceMustMatch() {
	k1 := attestationtest.NewKey(s.T())
	ka := s.provider.KeyAttestation(s.T(), []*ecdsa.PublicKey{&k1.PublicKey},
		map[string]interface{}{"nonce": "another-nonce"})
	_, err := s.service().verifyProofs(context.Background(),
		[]Proof{{ProofType: proofTypeJWT, JWT: s.proofWithAttestation(k1, ka, true)}}, false)
	s.ErrorIs(err, ErrInvalidNonce)

	s.SetupTest()
	ka = s.provider.KeyAttestation(s.T(), []*ecdsa.PublicKey{&k1.PublicKey},
		map[string]interface{}{"nonce": s.nonce})
	_, err = s.service().verifyProofs(context.Background(),
		[]Proof{{ProofType: proofTypeJWT, JWT: s.proofWithAttestation(k1, ka, true)}}, false)
	s.NoError(err)
}

func (s *KeyAttestationTestSuite) TestAttestationProofType() {
	k1, k2 := attestationtest.NewKey(s.T()), attestationtest.NewKey(s.T())
	ka := s.provider.KeyAttestation(s.T(), []*ecdsa.PublicKey{&k1.PublicKey, &k2.PublicKey},
		map[string]interface{}{"nonce": s.nonce})
	req := CredentialRequest{Proofs: &Proofs{Attestation: []string{ka}}}
	keys, err := s.service().verifyProofs(context.Background(), req.holderProofs(), true)
	s.Require().NoError(err)
	s.Len(keys, 2)
	_, live := s.store.GetNonce(context.Background(), s.nonce)
	s.False(live, "the c_nonce is consumed")
}

func (s *KeyAttestationTestSuite) TestAttestationProofNeedsNonce() {
	k1 := attestationtest.NewKey(s.T())
	ka := s.provider.KeyAttestation(s.T(), []*ecdsa.PublicKey{&k1.PublicKey}, nil)
	_, err := s.service().verifyProofs(context.Background(),
		[]Proof{{ProofType: proofTypeAttestation, Attestation: ka}}, false)
	s.ErrorIs(err, ErrInvalidNonce)
}

func (s *KeyAttestationTestSuite) TestRequiredAttestationRefusesPlainProof() {
	key := attestationtest.NewKey(s.T())
	_, err := s.service().verifyProofs(context.Background(),
		[]Proof{{ProofType: proofTypeJWT, JWT: signProofJWT(s.T(), key, testIssuer, s.nonce, time.Now())}}, true)
	s.ErrorIs(err, ErrInvalidProof)
}

func (s *KeyAttestationTestSuite) TestUntrustedProviderRefused() {
	k1 := attestationtest.NewKey(s.T())
	stranger := attestationtest.NewProvider(s.T())
	ka := stranger.KeyAttestation(s.T(), []*ecdsa.PublicKey{&k1.PublicKey}, nil)
	_, err := s.service().verifyProofs(context.Background(),
		[]Proof{{ProofType: proofTypeJWT, JWT: s.proofWithAttestation(k1, ka, true)}}, false)
	s.ErrorIs(err, ErrInvalidProof)
}

func (s *KeyAttestationTestSuite) TestRequiredKeyStorage() {
	s.policy.KeyStorage = []string{"iso_18045_high"}
	k1 := attestationtest.NewKey(s.T())
	low := s.provider.KeyAttestation(s.T(), []*ecdsa.PublicKey{&k1.PublicKey},
		map[string]interface{}{"key_storage": []string{"iso_18045_basic"}})
	_, err := s.service().verifyProofs(context.Background(),
		[]Proof{{ProofType: proofTypeJWT, JWT: s.proofWithAttestation(k1, low, true)}}, true)
	s.ErrorIs(err, ErrInvalidProof)
}

func (s *KeyAttestationTestSuite) TestAttestationRefusedWhenNoProviderTrusted() {
	s.policy = keyAttestationPolicy{}
	k1 := attestationtest.NewKey(s.T())
	ka := s.provider.KeyAttestation(s.T(), []*ecdsa.PublicKey{&k1.PublicKey}, map[string]interface{}{"nonce": s.nonce})
	_, err := s.service().verifyProofs(context.Background(),
		[]Proof{{ProofType: proofTypeAttestation, Attestation: ka}}, false)
	s.ErrorIs(err, ErrInvalidProof)
}

func (s *KeyAttestationTestSuite) TestMetadataAdvertisesProofTypes() {
	s.policy.KeyStorage = []string{"iso_18045_high"}
	md := buildMetadata(serviceConfig{CredentialIssuer: testIssuer, KeyAttestation: s.policy},
		[]credential.CredentialConfigurationDTO{
			{Handle: "pid", VCT: "urn:eudi:pid:1"}, {Handle: "loyalty", VCT: "urn:x"},
		}, nil)
	configs := md["credential_configurations_supported"].(map[string]interface{})

	pid := configs["pid"].(map[string]interface{})["proof_types_supported"].(map[string]interface{})
	s.Contains(pid, proofTypeAttestation)
	required := pid[proofTypeJWT].(map[string]interface{})["key_attestations_required"].(map[string]interface{})
	s.Equal([]string{"iso_18045_high"}, required["key_storage"])

	loyalty := configs["loyalty"].(map[string]interface{})["proof_types_supported"].(map[string]interface{})
	s.Contains(loyalty, proofTypeAttestation, "an attestation is accepted while providers are trusted")
	s.NotContains(loyalty[proofTypeJWT], "key_attestations_required")

	plain := proofTypesSupported(keyAttestationPolicy{}, "pid")
	s.NotContains(plain, proofTypeAttestation)
}
