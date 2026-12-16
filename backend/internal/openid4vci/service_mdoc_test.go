// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vci

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"time"

	"github.com/stretchr/testify/mock"

	"github.com/thunder-id/thunderid/internal/vc/credential"
	"github.com/thunder-id/thunderid/internal/vc/mdoc"
	"github.com/thunder-id/thunderid/internal/vc/mdoc/mdoctest"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/usermock"
	"github.com/thunder-id/thunderid/tests/mocks/vc/credentialmock"
)

const pidDocType = "eu.europa.ec.eudi.pid.1"

// issueAndPresentMdoc issues an mdoc of the given configuration to a user with the given attributes, presents
// it with every element and returns what the verifier reads, and the issuer certificate.
func (s *CredentialTestSuite) issueAndPresentMdoc(
	handle, docType string, claims []credential.ClaimMapping, userAttrs map[string]interface{},
) (*mdoc.Verified, *x509.Certificate) {
	ctx := context.Background()

	issuerKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "issuer"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &issuerKey.PublicKey, issuerKey)
	s.Require().NoError(err)
	cert, _ := x509.ParseCertificate(der)

	provider := newTestVerifyCryptoProvider(s.T())
	provider.EXPECT().Sign(mock.Anything, mock.Anything, "ES256", mock.Anything).
		RunAndReturn(func(_ context.Context, _ providers.KeyRef, _ string, content []byte) ([]byte, error) {
			digest := sha256.Sum256(content)
			return ecdsa.SignASN1(rand.Reader, issuerKey, digest[:])
		})

	store := newStatefulStore(s.T())
	nonce := "the-nonce"
	s.Require().NoError(store.SaveNonce(ctx, nonce, &nonceRecord{ExpiresAt: time.Now().Add(time.Minute)}))
	token, tokenVal := stubAccessToken(s.T(), ctx, testWalletClientID, handle)

	creds := credentialmock.NewCredentialConfigurationServiceInterfaceMock(s.T())
	creds.EXPECT().GetCredentialConfigurationByHandle(inRuntimeContext, handle).
		Return(&credential.CredentialConfigurationDTO{
			Handle: handle, VCT: docType, Format: mdoc.Format, Claims: claims,
		}, nil)
	userSvc := usermock.NewUserServiceInterfaceMock(s.T())
	attrs, _ := json.Marshal(userAttrs)
	userSvc.EXPECT().GetUser(ctx, "u1", false).Return(&providers.User{ID: "u1", Attributes: attrs}, nil)

	svc := &openid4vciService{
		cfg: serviceConfig{
			CredentialIssuer: testIssuer, BaseURL: testIssuer, ProofMaxAge: time.Minute, BatchSize: 5,
			CredentialValidity: time.Hour, StatusList: statusListPolicy{ListSize: 1024, TTL: time.Minute},
		},
		statuses:       newMemoryStatusStore(),
		cryptoProvider: provider,
		signingKeyRef:  providers.KeyRef{KeyID: "kid"},
		signingAlg:     "ES256",
		x5c:            []string{base64.StdEncoding.EncodeToString(der)},
		store:          store,
		tokenValidator: tokenVal,
		userService:    userSvc,
		creds:          creds,
		actors:         walletApps(s.T(), ctx),
	}

	holderKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	proofJWT := signProofJWT(s.T(), holderKey, testIssuer, nonce, time.Now())
	body, _ := json.Marshal(CredentialRequest{
		CredentialConfigurationID: handle,
		Proof:                     Proof{ProofType: "jwt", JWT: proofJWT},
	})
	resp, err := svc.IssueCredential(ctx, token, body)
	s.Require().NoError(err)
	s.Require().Len(resp.Credentials, 1)

	transcript, err := mdoc.OpenID4VPSessionTranscript("x509_hash:v", "n", nil, "https://v.example/response")
	s.Require().NoError(err)
	presented, err := mdoctest.Present(resp.Credentials[0].Credential, docType, nil, transcript, holderKey)
	s.Require().NoError(err)
	verified, err := mdoc.VerifyDeviceResponse(presented, mdoc.VerifyParams{
		DocType: docType, SessionTranscript: transcript, Now: time.Now(),
		VerifyChain: func(chain []*x509.Certificate) (*x509.Certificate, error) { return chain[0], nil },
	})
	s.Require().NoError(err)
	return verified, cert
}

// An mdoc configuration issues an ISO/IEC 18013-5 document, bound to the proof key, that a verifier
// accepts with the issuer's certificate, and that carries no subject identifier.
func (s *CredentialTestSuite) TestIssueMdocCredential() {
	verified, cert := s.issueAndPresentMdoc("pid-mdoc", pidDocType,
		[]credential.ClaimMapping{{Name: "given_name"}, {Name: "birth_date"}},
		map[string]interface{}{"given_name": "Ada", "birth_date": "1815-12-10"})
	s.Equal(cert.Raw, verified.Issuer.Raw)
	s.Equal(map[string]interface{}{"given_name": "Ada", "birth_date": "1815-12-10"}, verified.Elements[pidDocType])
	s.Require().NotNil(verified.Status, "the MSO references the document's status list entry")
	s.Equal(testIssuer+statusListPath+"/1", verified.Status.URI)
}

// A proof of age of the EU age verification profile (doctype eu.europa.ec.av.1) carries age_over_18 derived
// from the birth date, and nothing else about the user.
func (s *CredentialTestSuite) TestIssueProofOfAge() {
	const avDocType = "eu.europa.ec.av.1"
	verified, _ := s.issueAndPresentMdoc("proof_of_age", avDocType,
		[]credential.ClaimMapping{{Name: "age_over_18"}},
		map[string]interface{}{"given_name": "Leo", "birthdate": "1990-05-01"})
	s.Equal(map[string]interface{}{"age_over_18": true}, verified.Elements[avDocType])
	s.Len(verified.Elements, 1, "one namespace only")
}

func (s *MetadataTestSuite) TestMdocMetadataEntry() {
	md := buildMetadata(serviceConfig{CredentialIssuer: testIssuer, BaseURL: testIssuer},
		[]credential.CredentialConfigurationDTO{{
			Handle: "pid-mdoc", VCT: pidDocType, Format: mdoc.Format,
			Claims: []credential.ClaimMapping{{Name: "given_name", DisplayName: "Given name"}},
		}}, nil)
	entry := md["credential_configurations_supported"].(map[string]interface{})["pid-mdoc"].(map[string]interface{})
	s.Equal(mdoc.Format, entry["format"])
	s.Equal(pidDocType, entry["doctype"])
	s.NotContains(entry, "vct")
	s.Equal([]string{"cose_key"}, entry["cryptographic_binding_methods_supported"])
	s.Equal([]int{-7}, entry["credential_signing_alg_values_supported"])
	claims := entry["credential_metadata"].(map[string]interface{})["claims"].([]interface{})
	s.Equal([]interface{}{pidDocType, "given_name"}, claims[0].(map[string]interface{})["path"])
}
