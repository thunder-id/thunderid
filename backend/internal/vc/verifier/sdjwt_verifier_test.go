// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package verifier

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
	"encoding/pem"
	"math/big"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/jose/sdjwt"
	"github.com/thunder-id/thunderid/internal/vc/truststore"
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

const (
	testVCT      = "urn:eudi:pid:de:1"
	testIssuer   = "https://issuer.example"
	testAudience = "x509_hash:test-verifier"
	testNonce    = "n-0S6_WzA2Mj"
)

type SDJWTVerifierTestSuite struct {
	suite.Suite
}

func TestSDJWTVerifierTestSuite(t *testing.T) {
	suite.Run(t, new(SDJWTVerifierTestSuite))
}

// credentialBuilder mints SD-JWT VCs signed by an issuer certificate chaining to rootCert.
type credentialBuilder struct {
	t          *testing.T
	rootCert   *x509.Certificate
	issuerKey  *ecdsa.PrivateKey
	issuerCert *x509.Certificate
	holderKey  *ecdsa.PrivateKey
	issuer     string
	selective  map[string]interface{}
}

func newCredentialBuilder(t *testing.T) *credentialBuilder {
	t.Helper()
	rootKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	rootTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test-root"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(10 * time.Hour),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
		SubjectKeyId:          []byte{1, 2, 3, 4},
	}
	rootDER, err := x509.CreateCertificate(rand.Reader, rootTmpl, rootTmpl, &rootKey.PublicKey, rootKey)
	require.NoError(t, err)
	rootCert, err := x509.ParseCertificate(rootDER)
	require.NoError(t, err)

	issuerKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	issuerTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "test-issuer"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(10 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		DNSNames:     []string{"issuer.example"},
	}
	issuerDER, err := x509.CreateCertificate(rand.Reader, issuerTmpl, rootCert, &issuerKey.PublicKey, rootKey)
	require.NoError(t, err)
	issuerCert, err := x509.ParseCertificate(issuerDER)
	require.NoError(t, err)

	holderKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)

	return &credentialBuilder{
		t: t, rootCert: rootCert, issuerKey: issuerKey, issuerCert: issuerCert, holderKey: holderKey,
		issuer: testIssuer, selective: map[string]interface{}{"given_name": "Erika", "family_name": "Mustermann"},
	}
}

// trustStore returns a trust store holding rootCert under the name "test-root".
func (b *credentialBuilder) trustStore() truststore.TrustStoreInterface {
	b.t.Helper()
	path := filepath.Join(b.t.TempDir(), "root.pem")
	require.NoError(b.t, os.WriteFile(path,
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: b.rootCert.Raw}), 0o600))
	store, err := truststore.Initialize([]engineconfig.TrustedAnchorEntry{{Name: "test-root", CertFile: path}}, "")
	require.NoError(b.t, err)
	return store
}

// issue creates an SD-JWT VC with the given issuer header, without a key binding JWT.
func (b *credentialBuilder) issue(header map[string]interface{}) string {
	b.t.Helper()
	raw, err := b.holderKey.PublicKey.Bytes()
	require.NoError(b.t, err)
	cnf := map[string]interface{}{
		"kty": "EC", "crv": "P-256",
		"x": base64.RawURLEncoding.EncodeToString(raw[1:33]),
		"y": base64.RawURLEncoding.EncodeToString(raw[33:]),
	}
	combined, _, err := sdjwt.Issue(sdjwt.IssueParams{
		Header:          header,
		Issuer:          b.issuer,
		VCT:             testVCT,
		IssuedAt:        time.Now(),
		ExpiresAt:       time.Now().Add(time.Hour),
		SelectiveClaims: b.selective,
		AlwaysVisible: map[string]interface{}{
			"sub":      "sub-42",
			"personal": map[string]interface{}{"id": "P-1", "age": 42},
		},
		ConfirmationJWK: cnf,
	}, func(signingInput string) ([]byte, error) {
		return signES256(b.issuerKey, signingInput)
	})
	require.NoError(b.t, err)
	return combined
}

// defaultHeader returns an issuer header carrying the issuer certificate as x5c.
func (b *credentialBuilder) defaultHeader() map[string]interface{} {
	return map[string]interface{}{
		"alg": "ES256", "typ": "dc+sd-jwt",
		"x5c": []string{base64.StdEncoding.EncodeToString(b.issuerCert.Raw)},
	}
}

// build creates an SD-JWT VC presentation with a key binding JWT over testNonce.
func (b *credentialBuilder) build() string {
	b.t.Helper()
	combined := b.issue(b.defaultHeader())
	sdHash := sha256.Sum256([]byte(combined))
	kbHeader, err := json.Marshal(map[string]interface{}{"alg": "ES256", "typ": "kb+jwt"})
	require.NoError(b.t, err)
	kbPayload, err := json.Marshal(map[string]interface{}{
		"aud":     testAudience,
		"nonce":   testNonce,
		"iat":     time.Now().Unix(),
		"sd_hash": base64.RawURLEncoding.EncodeToString(sdHash[:]),
	})
	require.NoError(b.t, err)
	kbInput := base64.RawURLEncoding.EncodeToString(kbHeader) + "." +
		base64.RawURLEncoding.EncodeToString(kbPayload)
	sig, err := signES256(b.holderKey, kbInput)
	require.NoError(b.t, err)
	return combined + kbInput + "." + base64.RawURLEncoding.EncodeToString(sig)
}

// signES256 returns the raw R||S ES256 signature over input.
func signES256(key *ecdsa.PrivateKey, input string) ([]byte, error) {
	h := sha256.Sum256([]byte(input))
	r, s, err := ecdsa.Sign(rand.Reader, key, h[:])
	if err != nil {
		return nil, err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return sig, nil
}

func defaultParams() providers.VCVerifierParams {
	return providers.VCVerifierParams{
		CredentialQuery:      providers.DCQLCredentialQuery{Meta: &providers.DCQLMeta{VCTValues: []string{testVCT}}},
		Nonce:                testNonce,
		Audience:             testAudience,
		EnforceTrustedIssuer: true,
		EnforceKeyBinding:    true,
	}
}

func (suite *SDJWTVerifierTestSuite) TestVerifyHappyPath() {
	b := newCredentialBuilder(suite.T())
	v := newSDJWTVCVerifier(b.trustStore(), Config{})

	cred, err := v.Verify(context.Background(), b.build(), defaultParams())
	suite.Require().NoError(err)
	suite.Equal(FormatSDJWTVC, cred.Format)
	suite.Equal(testIssuer, cred.Issuer)
	suite.Equal([]string{testVCT}, cred.Type)
	suite.Equal("Erika", cred.Claims["given_name"])
	suite.Equal("sub-42", cred.Subject)
	suite.NotEmpty(cred.KeyBindingThumbprint)
}

func (suite *SDJWTVerifierTestSuite) TestVerifySubjectClaim() {
	b := newCredentialBuilder(suite.T())
	v := newSDJWTVCVerifier(b.trustStore(), Config{})

	cases := []struct {
		name         string
		subjectClaim string
		want         string
	}{
		{name: "top-level claim", subjectClaim: "given_name", want: "Erika"},
		{name: "nested claim", subjectClaim: "personal.id", want: "P-1"},
		{name: "sub claim", subjectClaim: "sub", want: "sub-42"},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			params := defaultParams()
			params.SubjectClaim = tc.subjectClaim
			cred, err := v.Verify(context.Background(), b.build(), params)
			suite.Require().NoError(err)
			suite.Equal(tc.want, cred.Subject)
		})
	}
}

func (suite *SDJWTVerifierTestSuite) TestVerifySubjectClaimMissing() {
	b := newCredentialBuilder(suite.T())
	v := newSDJWTVCVerifier(b.trustStore(), Config{})

	subjectClaims := []string{"tax_id", "personal.missing", "given_name.first", "personal", "personal.age"}
	for _, subjectClaim := range subjectClaims {
		suite.Run(subjectClaim, func() {
			params := defaultParams()
			params.SubjectClaim = subjectClaim
			_, err := v.Verify(context.Background(), b.build(), params)
			suite.ErrorIs(err, ErrMissingSubjectClaim)
		})
	}
}

func (suite *SDJWTVerifierTestSuite) TestResolveSubjectWithoutSubClaim() {
	subject, err := resolveSubject(map[string]interface{}{"given_name": "Erika"}, "")
	suite.NoError(err)
	suite.Empty(subject)
}

func (suite *SDJWTVerifierTestSuite) TestVerifyRejectsUnrequestedDisclosure() {
	b := newCredentialBuilder(suite.T())
	v := newSDJWTVCVerifier(b.trustStore(), Config{})

	params := defaultParams()
	params.CredentialQuery.Claims = []providers.DCQLClaimsQuery{{Path: []interface{}{"given_name"}}}
	_, err := v.Verify(context.Background(), b.build(), params)
	suite.ErrorIs(err, ErrUnrequestedClaim)
	suite.ErrorContains(err, "family_name")

	params.CredentialQuery.Claims = append(params.CredentialQuery.Claims,
		providers.DCQLClaimsQuery{Path: []interface{}{"family_name"}})
	_, err = v.Verify(context.Background(), b.build(), params)
	suite.NoError(err)
}

func (suite *SDJWTVerifierTestSuite) TestVerifyDisclosures() {
	query := providers.DCQLCredentialQuery{Claims: []providers.DCQLClaimsQuery{
		{Path: []interface{}{"given_name"}},
		{Path: []interface{}{"address"}},
		{Path: []interface{}{"birth", "place", "locality"}},
		{Path: []interface{}{"nationalities", nil}},
	}}
	for _, tc := range []struct {
		name      string
		disclosed []string
		ok        bool
	}{
		{"exact path", []string{"given_name"}, true},
		{"nested under a requested object", []string{"address", "address.locality"}, true},
		{"enclosing object of a requested claim", []string{"birth", "birth.place", "birth.place.locality"}, true},
		{"array element under a requested array", []string{"nationalities", "nationalities[0]"}, true},
		{"sibling of a requested nested claim", []string{"birth.date"}, false},
		{"name sharing a requested prefix", []string{"given_name_birth"}, false},
		{"unrequested top level claim", []string{"given_name", "email"}, false},
	} {
		suite.Run(tc.name, func() {
			err := verifyDisclosures(tc.disclosed, query)
			if tc.ok {
				suite.NoError(err)
				return
			}
			suite.ErrorIs(err, ErrUnrequestedClaim)
		})
	}
	suite.NoError(verifyDisclosures([]string{"email"}, providers.DCQLCredentialQuery{}))
}

// A disclosed object accepted only because it encloses a requested claim keeps just the requested
// members, so its other children do not reach the verified claims.
func (suite *SDJWTVerifierTestSuite) TestVerifyNonDisclosableClaims() {
	for _, tc := range []struct {
		name      string
		disclosed []string
		ok        bool
	}{
		{"no disclosures", nil, true},
		{"regular claims", []string{"given_name", "address.locality"}, true},
		{"name sharing a non-disclosable prefix", []string{"issuer", "status_note", "vct_label"}, true},
		{"nested claim named like a non-disclosable claim", []string{"address.status"}, true},
		{"iss", []string{"iss"}, false},
		{"nbf", []string{"nbf"}, false},
		{"exp", []string{"exp"}, false},
		{"cnf", []string{"cnf"}, false},
		{"cnf subclaim", []string{"cnf.jwk"}, false},
		{"vct", []string{"vct"}, false},
		{"vct#integrity", []string{"vct#integrity"}, false},
		{"aka_vcts element subclaim", []string{"aka_vcts[0].id"}, false},
		{"status subclaim", []string{"given_name", "status.status_list"}, false},
	} {
		suite.Run(tc.name, func() {
			err := verifyNonDisclosableClaims(tc.disclosed)
			if tc.ok {
				suite.NoError(err)
				return
			}
			suite.ErrorIs(err, ErrInvalidCredential)
		})
	}
}

func (suite *SDJWTVerifierTestSuite) TestVerifyRejectsDisclosedNonDisclosableClaim() {
	for _, claim := range []string{"nbf", "status", "aka_vcts", "vct#integrity"} {
		suite.Run(claim, func() {
			b := newCredentialBuilder(suite.T())
			b.selective = map[string]interface{}{"given_name": "Erika", claim: "abcd"}
			v := newSDJWTVCVerifier(b.trustStore(), Config{})

			_, err := v.Verify(context.Background(), b.build(), defaultParams())
			suite.ErrorIs(err, ErrInvalidCredential)
			suite.ErrorContains(err, claim)
		})
	}
}

func (suite *SDJWTVerifierTestSuite) TestPruneEnclosingDisclosures() {
	query := providers.DCQLCredentialQuery{Claims: []providers.DCQLClaimsQuery{
		{Path: []interface{}{"given_name"}},
		{Path: []interface{}{"address", "locality"}},
		{Path: []interface{}{"birth", "place", "locality"}},
		{Path: []interface{}{"contact"}},
	}}
	claims := map[string]interface{}{
		"given_name": "Erika",
		"address":    map[string]interface{}{"locality": "Berlin", "street": "Heidestrasse 17"},
		"birth": map[string]interface{}{
			"date":  "1984-01-26",
			"place": map[string]interface{}{"locality": "Berlin", "country": "DE"},
		},
		"contact": map[string]interface{}{"email": "erika@example.com", "phone": "+49"},
	}
	pruneEnclosingDisclosures(claims,
		[]string{"given_name", "address", "address.locality", "birth", "birth.place", "contact"}, query)

	suite.Equal(map[string]interface{}{
		"given_name": "Erika",
		"address":    map[string]interface{}{"locality": "Berlin"},
		"birth":      map[string]interface{}{"place": map[string]interface{}{"locality": "Berlin"}},
		"contact":    map[string]interface{}{"email": "erika@example.com", "phone": "+49"},
	}, claims)
}

// The members that lead to a requested claim but are not objects cannot hold it, so they are removed.
func (suite *SDJWTVerifierTestSuite) TestPruneEnclosingDisclosuresNonObjectMember() {
	query := providers.DCQLCredentialQuery{Claims: []providers.DCQLClaimsQuery{
		{Path: []interface{}{"birth", "place", "locality"}},
	}}
	claims := map[string]interface{}{"birth": map[string]interface{}{"place": "Berlin", "date": "1984"}}
	pruneEnclosingDisclosures(claims, []string{"birth"}, query)
	suite.Equal(map[string]interface{}{"birth": map[string]interface{}{}}, claims)
}

// Without requested claims, or when the disclosed path is not an object, nothing is removed.
func (suite *SDJWTVerifierTestSuite) TestPruneEnclosingDisclosuresNoop() {
	claims := map[string]interface{}{"address": map[string]interface{}{"street": "Heidestrasse 17"}}
	pruneEnclosingDisclosures(claims, []string{"address"}, providers.DCQLCredentialQuery{})
	suite.Equal(map[string]interface{}{"address": map[string]interface{}{"street": "Heidestrasse 17"}}, claims)

	query := providers.DCQLCredentialQuery{Claims: []providers.DCQLClaimsQuery{
		{Path: []interface{}{"address", "locality"}},
	}}
	claims = map[string]interface{}{"address": "Heidestrasse 17"}
	pruneEnclosingDisclosures(claims, []string{"address", "address.street.name"}, query)
	suite.Equal(map[string]interface{}{"address": "Heidestrasse 17"}, claims)
}

func (suite *SDJWTVerifierTestSuite) TestVerifyAllowedTrustedAuthority() {
	b := newCredentialBuilder(suite.T())
	v := newSDJWTVCVerifier(b.trustStore(), Config{})

	params := defaultParams()
	params.TrustedAuthorities = map[string]*x509.Certificate{"test-root-ski": b.rootCert}
	_, err := v.Verify(context.Background(), b.build(), params)
	suite.NoError(err)
}

func (suite *SDJWTVerifierTestSuite) TestVerifyFailures() {
	b := newCredentialBuilder(suite.T())
	v := newSDJWTVCVerifier(b.trustStore(), Config{})

	cases := []struct {
		name    string
		cred    func() string
		params  func(p *providers.VCVerifierParams)
		wantErr error
	}{
		{
			name:    "malformed credential",
			cred:    func() string { return "not-an-sd-jwt" },
			wantErr: ErrInvalidCredential,
		},
		{
			name:    "wrong nonce",
			params:  func(p *providers.VCVerifierParams) { p.Nonce = "other-nonce" },
			wantErr: ErrInvalidCredential,
		},
		{
			name: "unexpected vct",
			params: func(p *providers.VCVerifierParams) {
				p.CredentialQuery.Meta = &providers.DCQLMeta{VCTValues: []string{"urn:other"}}
			},
			wantErr: ErrUnexpectedCredentialType,
		},
		{
			name: "missing x5c",
			cred: func() string {
				return b.issue(map[string]interface{}{"alg": "ES256", "typ": "dc+sd-jwt"})
			},
			wantErr: ErrInvalidCredential,
		},
		{
			name: "malformed x5c entry",
			cred: func() string {
				return b.issue(map[string]interface{}{"alg": "ES256", "typ": "dc+sd-jwt", "x5c": []int{1}})
			},
			wantErr: ErrInvalidCredential,
		},
		{
			name: "x5c not base64",
			cred: func() string {
				return b.issue(map[string]interface{}{"alg": "ES256", "typ": "dc+sd-jwt", "x5c": []string{"%%%"}})
			},
			wantErr: ErrInvalidCredential,
		},
		{
			name: "x5c not a certificate",
			cred: func() string {
				return b.issue(map[string]interface{}{
					"alg": "ES256", "typ": "dc+sd-jwt",
					"x5c": []string{base64.StdEncoding.EncodeToString([]byte("junk"))},
				})
			},
			wantErr: ErrInvalidCredential,
		},
		{
			name: "trusted authority not allowed",
			params: func(p *providers.VCVerifierParams) {
				p.TrustedAuthorities = map[string]*x509.Certificate{
					"other-root-ski": newCredentialBuilder(suite.T()).rootCert,
				}
			},
			wantErr: truststore.ErrUntrustedIssuer,
		},
		{
			name: "missing typ",
			cred: func() string {
				header := b.defaultHeader()
				delete(header, "typ")
				return b.issue(header)
			},
			wantErr: ErrInvalidCredential,
		},
		{
			name: "legacy vc+sd-jwt typ",
			cred: func() string {
				header := b.defaultHeader()
				header["typ"] = "vc+sd-jwt"
				return b.issue(header)
			},
			wantErr: ErrInvalidCredential,
		},
		{
			name: "iss not bound to issuer certificate",
			cred: func() string {
				unbound := *b
				unbound.issuer = "https://other.example"
				return unbound.issue(b.defaultHeader())
			},
			wantErr: ErrInvalidCredential,
		},
		{
			name:    "empty nonce",
			params:  func(p *providers.VCVerifierParams) { p.Nonce = "" },
			wantErr: ErrInvalidCredential,
		},
		{
			name:    "key binding required but absent",
			cred:    func() string { return b.issue(b.defaultHeader()) },
			wantErr: ErrInvalidCredential,
		},
	}

	for _, tc := range cases {
		suite.Run(tc.name, func() {
			cred := b.build()
			if tc.cred != nil {
				cred = tc.cred()
			}
			params := defaultParams()
			if tc.params != nil {
				tc.params(&params)
			}
			_, err := v.Verify(context.Background(), cred, params)
			suite.ErrorIs(err, tc.wantErr)
		})
	}
}

func (suite *SDJWTVerifierTestSuite) TestVerifyUntrustedIssuer() {
	b := newCredentialBuilder(suite.T())
	other := newCredentialBuilder(suite.T())
	v := newSDJWTVCVerifier(other.trustStore(), Config{})

	_, err := v.Verify(context.Background(), b.build(), defaultParams())
	suite.ErrorIs(err, truststore.ErrUntrustedIssuer)

	// Without trust enforcement the x5c leaf key is still used to check the signature.
	params := defaultParams()
	params.EnforceTrustedIssuer = false
	_, err = v.Verify(context.Background(), b.build(), params)
	suite.NoError(err)
}

func (suite *SDJWTVerifierTestSuite) TestVerifyOptionalKeyBinding() {
	b := newCredentialBuilder(suite.T())
	v := newSDJWTVCVerifier(b.trustStore(), Config{})

	params := defaultParams()
	params.EnforceKeyBinding = false
	params.Nonce = ""
	cred, err := v.Verify(context.Background(), b.issue(b.defaultHeader()), params)
	suite.Require().NoError(err)
	suite.Equal(testIssuer, cred.Issuer)
}

func (suite *SDJWTVerifierTestSuite) TestVerifyNoVCTValuesSkipsTypeCheck() {
	b := newCredentialBuilder(suite.T())
	v := newSDJWTVCVerifier(b.trustStore(), Config{})

	params := defaultParams()
	params.CredentialQuery.Meta = nil
	cred, err := v.Verify(context.Background(), b.build(), params)
	suite.Require().NoError(err)
	suite.Equal([]string{testVCT}, cred.Type)
}

func (suite *SDJWTVerifierTestSuite) TestVerifyMissingVCT() {
	b := newCredentialBuilder(suite.T())
	v := newSDJWTVCVerifier(b.trustStore(), Config{})

	for _, tc := range []struct {
		name    string
		payload map[string]interface{}
	}{
		{"absent", map[string]interface{}{"iss": testIssuer, "sub": "sub-42"}},
		{"empty", map[string]interface{}{"iss": testIssuer, "sub": "sub-42", "vct": ""}},
		{"not a string", map[string]interface{}{"iss": testIssuer, "sub": "sub-42", "vct": 1}},
	} {
		suite.Run(tc.name, func() {
			headerJSON, err := json.Marshal(b.defaultHeader())
			suite.Require().NoError(err)
			payloadJSON, err := json.Marshal(tc.payload)
			suite.Require().NoError(err)
			input := base64.RawURLEncoding.EncodeToString(headerJSON) + "." +
				base64.RawURLEncoding.EncodeToString(payloadJSON)
			sig, err := signES256(b.issuerKey, input)
			suite.Require().NoError(err)

			params := defaultParams()
			params.EnforceKeyBinding = false
			params.CredentialQuery.Meta = nil
			_, err = v.Verify(context.Background(),
				input+"."+base64.RawURLEncoding.EncodeToString(sig)+"~", params)
			suite.ErrorIs(err, ErrInvalidCredential)
		})
	}
}

func (suite *SDJWTVerifierTestSuite) TestIssuerBoundToCertificate() {
	uri, err := url.Parse("urn:example:issuer")
	suite.Require().NoError(err)
	cert := &x509.Certificate{DNSNames: []string{"issuer.example"}, URIs: []*url.URL{uri}}

	for _, tc := range []struct {
		name string
		iss  string
		cert *x509.Certificate
		want bool
	}{
		{"URI SAN", "urn:example:issuer", cert, true},
		{"DNS SAN host", "https://issuer.example", cert, true},
		{"DNS SAN host with path", "https://issuer.example/tenant/abcd", cert, true},
		{"DNS SAN host case-insensitive", "https://ISSUER.example", cert, true},
		{"non-https scheme", "http://issuer.example", cert, false},
		{"other host", "https://other.example", cert, false},
		{"subdomain of DNS SAN", "https://foo.issuer.example", cert, false},
		{"bare host name", "issuer.example", cert, false},
		{"unparseable iss", "https://%zz", cert, false},
		{"no SAN", "https://issuer.example", &x509.Certificate{}, false},
	} {
		suite.Run(tc.name, func() {
			suite.Equal(tc.want, issuerBoundToCertificate(tc.iss, tc.cert))
		})
	}
}

func (suite *SDJWTVerifierTestSuite) TestInitializeRegistersSDJWTVerifier() {
	b := newCredentialBuilder(suite.T())
	registry := Initialize(b.trustStore(), Config{})

	got, err := registry.GetVerifier(FormatSDJWTVC)
	suite.Require().NoError(err)
	suite.IsType(&sdjwtVCVerifier{}, got)
}

// unsignedSDJWT assembles an SD-JWT with the given header and payload segments and a dummy signature.
func unsignedSDJWT(t *testing.T, header string, payload map[string]interface{}) string {
	t.Helper()
	payloadJSON, err := json.Marshal(payload)
	require.NoError(t, err)
	return header + "." + base64.RawURLEncoding.EncodeToString(payloadJSON) + ".c2ln~"
}

func (suite *SDJWTVerifierTestSuite) TestVerifyIssuerJWTFailures() {
	b := newCredentialBuilder(suite.T())
	v := newSDJWTVCVerifier(b.trustStore(), Config{})
	headerJSON, err := json.Marshal(b.defaultHeader())
	suite.Require().NoError(err)
	validHeader := base64.RawURLEncoding.EncodeToString(headerJSON)

	forged := *b
	forgedKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	suite.Require().NoError(err)
	forged.issuerKey = forgedKey

	withDuplicateDisclosure := func() string {
		combined := b.issue(b.defaultHeader())
		disclosure := strings.Split(combined, "~")[1]
		return combined + disclosure + "~"
	}

	for _, tc := range []struct {
		name string
		cred string
	}{
		{"missing iss", unsignedSDJWT(suite.T(), validHeader, map[string]interface{}{"vct": testVCT})},
		{"undecodable issuer header", unsignedSDJWT(suite.T(), "%%%", map[string]interface{}{"iss": testIssuer})},
		{"issuer signature mismatch", forged.issue(b.defaultHeader())},
		{"duplicate disclosure", withDuplicateDisclosure()},
	} {
		suite.Run(tc.name, func() {
			params := defaultParams()
			params.EnforceKeyBinding = false
			_, err := v.Verify(context.Background(), tc.cred, params)
			suite.ErrorIs(err, ErrInvalidCredential)
		})
	}
}
