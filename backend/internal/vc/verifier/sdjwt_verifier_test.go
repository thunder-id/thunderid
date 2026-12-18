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
	issuerURI, err := url.Parse(testIssuer)
	require.NoError(t, err)
	issuerTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "test-issuer"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(10 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		URIs:         []*url.URL{issuerURI},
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

// issuePayload signs payload as an issuer JWT under the default header, without disclosures or a
// key binding JWT. An exp an hour ahead is added when payload has none; an exp set to nil is removed.
func (b *credentialBuilder) issuePayload(payload map[string]any) string {
	b.t.Helper()
	if exp, ok := payload["exp"]; !ok {
		payload["exp"] = time.Now().Add(time.Hour).Unix()
	} else if exp == nil {
		delete(payload, "exp")
	}
	headerJSON, err := json.Marshal(b.defaultHeader())
	require.NoError(b.t, err)
	payloadJSON, err := json.Marshal(payload)
	require.NoError(b.t, err)
	input := base64.RawURLEncoding.EncodeToString(headerJSON) + "." +
		base64.RawURLEncoding.EncodeToString(payloadJSON)
	sig, err := signES256(b.issuerKey, input)
	require.NoError(b.t, err)
	return input + "." + base64.RawURLEncoding.EncodeToString(sig) + "~"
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

// jsonString returns s as the JSON string a vp_token carries it as.
func jsonString(s string) json.RawMessage {
	return json.RawMessage(`"` + s + `"`)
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

func (suite *SDJWTVerifierTestSuite) TestVPFormatParams() {
	v := newSDJWTVCVerifier(newCredentialBuilder(suite.T()).trustStore(), Config{})
	suite.Equal(map[string]interface{}{
		"sd-jwt_alg_values": []string{"ES256", "EdDSA"},
		"kb-jwt_alg_values": []string{"ES256", "EdDSA"},
	}, v.VPFormatParams())
}

func (suite *SDJWTVerifierTestSuite) TestVerifyHappyPath() {
	b := newCredentialBuilder(suite.T())
	v := newSDJWTVCVerifier(b.trustStore(), Config{})

	cred, err := v.Verify(context.Background(), jsonString(b.build()), defaultParams())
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
			cred, err := v.Verify(context.Background(), jsonString(b.build()), params)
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
			_, err := v.Verify(context.Background(), jsonString(b.build()), params)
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
	_, err := v.Verify(context.Background(), jsonString(b.build()), params)
	suite.ErrorIs(err, ErrUnrequestedClaim)
	suite.ErrorContains(err, "family_name")

	params.CredentialQuery.Claims = append(params.CredentialQuery.Claims,
		providers.DCQLClaimsQuery{Path: []interface{}{"family_name"}})
	_, err = v.Verify(context.Background(), jsonString(b.build()), params)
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

func (suite *SDJWTVerifierTestSuite) TestVerifyRejectsDisallowedClaimValue() {
	b := newCredentialBuilder(suite.T())
	v := newSDJWTVCVerifier(b.trustStore(), Config{})

	params := defaultParams()
	params.CredentialQuery.Claims = []providers.DCQLClaimsQuery{
		{Path: []interface{}{"given_name"}, Values: []interface{}{"Max"}},
		{Path: []interface{}{"family_name"}},
	}
	_, err := v.Verify(context.Background(), jsonString(b.build()), params)
	suite.ErrorIs(err, ErrUnexpectedClaimValue)
	suite.ErrorContains(err, "given_name")

	params.CredentialQuery.Claims[0].Values = []interface{}{"Max", "Erika"}
	cred, err := v.Verify(context.Background(), jsonString(b.build()), params)
	suite.Require().NoError(err)
	suite.Equal("Erika", cred.Claims["given_name"])
}

func (suite *SDJWTVerifierTestSuite) TestVerifyClaimValues() {
	claims := map[string]interface{}{
		"given_name":    "Erika",
		"over_18":       true,
		"age":           float64(42),
		"salary":        float64(1234567),
		"address":       map[string]interface{}{"country": "DE"},
		"nationalities": []interface{}{"DE", "FR"},
	}
	for _, tc := range []struct {
		name  string
		claim providers.DCQLClaimsQuery
		ok    bool
	}{
		{"no values", providers.DCQLClaimsQuery{Path: []interface{}{"given_name"}}, true},
		{"matching string", providers.DCQLClaimsQuery{
			Path: []interface{}{"given_name"}, Values: []interface{}{"Max", "Erika"}}, true},
		{"non-matching string", providers.DCQLClaimsQuery{
			Path: []interface{}{"given_name"}, Values: []interface{}{"Max"}}, false},
		{"string differing only in case", providers.DCQLClaimsQuery{
			Path: []interface{}{"given_name"}, Values: []interface{}{"erika"}}, false},
		{"matching boolean", providers.DCQLClaimsQuery{
			Path: []interface{}{"over_18"}, Values: []interface{}{true}}, true},
		{"non-matching boolean", providers.DCQLClaimsQuery{
			Path: []interface{}{"over_18"}, Values: []interface{}{false}}, false},
		{"boolean against its string form", providers.DCQLClaimsQuery{
			Path: []interface{}{"over_18"}, Values: []interface{}{"true"}}, true},
		{"boolean against another string", providers.DCQLClaimsQuery{
			Path: []interface{}{"over_18"}, Values: []interface{}{"false"}}, false},
		{"matching int", providers.DCQLClaimsQuery{
			Path: []interface{}{"age"}, Values: []interface{}{42}}, true},
		{"matching int64", providers.DCQLClaimsQuery{
			Path: []interface{}{"age"}, Values: []interface{}{int64(42)}}, true},
		{"matching json.Number", providers.DCQLClaimsQuery{
			Path: []interface{}{"age"}, Values: []interface{}{json.Number("42")}}, true},
		{"non-matching number", providers.DCQLClaimsQuery{
			Path: []interface{}{"age"}, Values: []interface{}{float64(41)}}, false},
		{"number against its string form", providers.DCQLClaimsQuery{
			Path: []interface{}{"age"}, Values: []interface{}{"42"}}, true},
		{"number against another string", providers.DCQLClaimsQuery{
			Path: []interface{}{"age"}, Values: []interface{}{"41"}}, false},
		{"large number against its string form", providers.DCQLClaimsQuery{
			Path: []interface{}{"salary"}, Values: []interface{}{"1234567"}}, true},
		{"string against a boolean", providers.DCQLClaimsQuery{
			Path: []interface{}{"given_name"}, Values: []interface{}{true}}, false},
		{"unsupported value type", providers.DCQLClaimsQuery{
			Path: []interface{}{"age"}, Values: []interface{}{[]interface{}{42}}}, false},
		{"malformed json.Number", providers.DCQLClaimsQuery{
			Path: []interface{}{"age"}, Values: []interface{}{json.Number("x")}}, false},
		{"matching nested claim", providers.DCQLClaimsQuery{
			Path: []interface{}{"address", "country"}, Values: []interface{}{"DE"}}, true},
		{"non-matching nested claim", providers.DCQLClaimsQuery{
			Path: []interface{}{"address", "country"}, Values: []interface{}{"FR"}}, false},
		{"object claim", providers.DCQLClaimsQuery{
			Path: []interface{}{"address"}, Values: []interface{}{"DE"}}, false},
		{"matching array index", providers.DCQLClaimsQuery{
			Path: []interface{}{"nationalities", 1}, Values: []interface{}{"FR"}}, true},
		{"matching float array index", providers.DCQLClaimsQuery{
			Path: []interface{}{"nationalities", float64(0)}, Values: []interface{}{"DE"}}, true},
		{"non-matching array index", providers.DCQLClaimsQuery{
			Path: []interface{}{"nationalities", 0}, Values: []interface{}{"FR"}}, false},
		{"absent claim", providers.DCQLClaimsQuery{
			Path: []interface{}{"email"}, Values: []interface{}{"erika@example.com"}}, true},
		{"array index out of range", providers.DCQLClaimsQuery{
			Path: []interface{}{"nationalities", 5}, Values: []interface{}{"DE"}}, true},
		{"negative array index", providers.DCQLClaimsQuery{
			Path: []interface{}{"nationalities", -1}, Values: []interface{}{"DE"}}, true},
		{"fractional array index", providers.DCQLClaimsQuery{
			Path: []interface{}{"nationalities", 0.5}, Values: []interface{}{"DE"}}, true},
		{"wildcard array segment", providers.DCQLClaimsQuery{
			Path: []interface{}{"nationalities", nil}, Values: []interface{}{"US"}}, true},
		{"array index on an object", providers.DCQLClaimsQuery{
			Path: []interface{}{"address", 0}, Values: []interface{}{"DE"}}, true},
		{"matching json.Number array index", providers.DCQLClaimsQuery{
			Path: []interface{}{"nationalities", json.Number("1")}, Values: []interface{}{"FR"}}, true},
		{"malformed json.Number array index", providers.DCQLClaimsQuery{
			Path: []interface{}{"nationalities", json.Number("x")}, Values: []interface{}{"US"}}, true},
		{"string segment on an array", providers.DCQLClaimsQuery{
			Path: []interface{}{"nationalities", "first"}, Values: []interface{}{"US"}}, true},
		{"empty path", providers.DCQLClaimsQuery{Path: []interface{}{}, Values: []interface{}{"DE"}}, true},
	} {
		suite.Run(tc.name, func() {
			err := verifyClaimValues(claims, providers.DCQLCredentialQuery{
				Claims: []providers.DCQLClaimsQuery{tc.claim},
			})
			if tc.ok {
				suite.NoError(err)
				return
			}
			suite.ErrorIs(err, ErrUnexpectedClaimValue)
		})
	}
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

			_, err := v.Verify(context.Background(), jsonString(b.build()), defaultParams())
			suite.ErrorIs(err, ErrInvalidCredential)
			suite.ErrorContains(err, claim)
		})
	}
}

func (suite *SDJWTVerifierTestSuite) TestVerifyArrayElementDisclosure() {
	b := newCredentialBuilder(suite.T())
	v := newSDJWTVCVerifier(b.trustStore(), Config{})

	for _, tc := range []struct {
		name    string
		claim   string
		query   []providers.DCQLClaimsQuery
		wantErr error
	}{
		{"requested array element", "nationalities",
			[]providers.DCQLClaimsQuery{{Path: []any{"nationalities", nil}}}, nil},
		{"unrequested array element", "nationalities",
			[]providers.DCQLClaimsQuery{{Path: []any{"given_name"}}}, ErrUnrequestedClaim},
		{"aka_vcts element", "aka_vcts", nil, ErrInvalidCredential},
	} {
		suite.Run(tc.name, func() {
			encoded, err := json.Marshal([]any{"abcd", "urn:example:foo"})
			suite.Require().NoError(err)
			disclosure := base64.RawURLEncoding.EncodeToString(encoded)
			sum := sha256.Sum256([]byte(disclosure))
			cred := b.issuePayload(map[string]any{
				"iss": testIssuer, "vct": testVCT, "sub": "sub-42", "_sd_alg": "sha-256",
				tc.claim: []any{map[string]any{"...": base64.RawURLEncoding.EncodeToString(sum[:])}},
			}) + disclosure + "~"

			params := defaultParams()
			params.EnforceKeyBinding = false
			params.CredentialQuery.Claims = tc.query
			_, err = v.Verify(context.Background(), jsonString(cred), params)
			if tc.wantErr == nil {
				suite.NoError(err)
				return
			}
			suite.ErrorIs(err, tc.wantErr)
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
	_, err := v.Verify(context.Background(), jsonString(b.build()), params)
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
			params:  func(p *providers.VCVerifierParams) { p.EnforceKeyBinding = false },
			wantErr: ErrInvalidCredential,
		},
		{
			name: "legacy vc+sd-jwt typ",
			cred: func() string {
				header := b.defaultHeader()
				header["typ"] = "vc+sd-jwt"
				return b.issue(header)
			},
			params:  func(p *providers.VCVerifierParams) { p.EnforceKeyBinding = false },
			wantErr: ErrInvalidCredential,
		},
		{
			name: "iss not bound to issuer certificate",
			cred: func() string {
				unbound := *b
				unbound.issuer = "https://other.example"
				return unbound.issue(b.defaultHeader())
			},
			params:  func(p *providers.VCVerifierParams) { p.EnforceKeyBinding = false },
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
			_, err := v.Verify(context.Background(), jsonString(cred), params)
			suite.ErrorIs(err, tc.wantErr)
		})
	}
}

func (suite *SDJWTVerifierTestSuite) TestVerifyRejectsNonStringPresentation() {
	b := newCredentialBuilder(suite.T())
	v := newSDJWTVCVerifier(b.trustStore(), Config{})

	for _, presentation := range []string{`{"proof":{}}`, `null`, ``} {
		suite.Run(presentation, func() {
			_, err := v.Verify(context.Background(), json.RawMessage(presentation), defaultParams())
			suite.ErrorIs(err, ErrInvalidCredential)
		})
	}
}

func (suite *SDJWTVerifierTestSuite) TestVerifyUntrustedIssuer() {
	b := newCredentialBuilder(suite.T())
	other := newCredentialBuilder(suite.T())
	v := newSDJWTVCVerifier(other.trustStore(), Config{})

	_, err := v.Verify(context.Background(), jsonString(b.build()), defaultParams())
	suite.ErrorIs(err, truststore.ErrUntrustedIssuer)

	// Without trust enforcement the x5c leaf key is still used to check the signature.
	params := defaultParams()
	params.EnforceTrustedIssuer = false
	_, err = v.Verify(context.Background(), jsonString(b.build()), params)
	suite.NoError(err)
}

func (suite *SDJWTVerifierTestSuite) TestVerifyOptionalKeyBinding() {
	b := newCredentialBuilder(suite.T())
	v := newSDJWTVCVerifier(b.trustStore(), Config{})

	params := defaultParams()
	params.EnforceKeyBinding = false
	params.Nonce = ""
	cred, err := v.Verify(context.Background(), jsonString(b.issue(b.defaultHeader())), params)
	suite.Require().NoError(err)
	suite.Equal(testIssuer, cred.Issuer)
}

func (suite *SDJWTVerifierTestSuite) TestVerifyMissingExpectedNonceOrAudience() {
	b := newCredentialBuilder(suite.T())
	v := newSDJWTVCVerifier(b.trustStore(), Config{})

	for _, tc := range []struct {
		name   string
		mutate func(p *providers.VCVerifierParams)
	}{
		{"empty nonce", func(p *providers.VCVerifierParams) { p.Nonce = "" }},
		{"empty audience", func(p *providers.VCVerifierParams) { p.Audience = "" }},
	} {
		suite.Run(tc.name, func() {
			params := defaultParams()
			tc.mutate(&params)
			_, err := v.Verify(context.Background(), jsonString(b.build()), params)
			suite.ErrorIs(err, sdjwt.ErrInvalidVerifyOptions)
			suite.NotErrorIs(err, ErrInvalidCredential)
		})
	}
}

func (suite *SDJWTVerifierTestSuite) TestVerifyNoVCTValuesSkipsTypeCheck() {
	b := newCredentialBuilder(suite.T())
	v := newSDJWTVCVerifier(b.trustStore(), Config{})

	params := defaultParams()
	params.CredentialQuery.Meta = nil
	cred, err := v.Verify(context.Background(), jsonString(b.build()), params)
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
			params := defaultParams()
			params.EnforceKeyBinding = false
			params.CredentialQuery.Meta = nil
			_, err := v.Verify(context.Background(), jsonString(b.issuePayload(tc.payload)), params)
			suite.ErrorIs(err, ErrInvalidCredential)
		})
	}
}

func (suite *SDJWTVerifierTestSuite) TestVerifyValidityPeriod() {
	b := newCredentialBuilder(suite.T())
	now := time.Now()
	const outsideValidity = "credential is outside its validity period"

	for _, tc := range []struct {
		name       string
		claims     map[string]interface{}
		requireExp bool
		wantErr    string
	}{
		{"no exp", map[string]interface{}{"exp": nil}, false, ""},
		{"no exp when required", map[string]interface{}{"exp": nil}, true, outsideValidity},
		{"exp ahead", map[string]interface{}{"exp": now.Add(time.Hour).Unix()}, false, ""},
		{"exp ahead when required", map[string]interface{}{"exp": now.Add(time.Hour).Unix()}, true, ""},
		{"exp passed within leeway", map[string]interface{}{"exp": now.Add(-30 * time.Second).Unix()}, false, ""},
		{"exp passed", map[string]interface{}{"exp": now.Add(-time.Hour).Unix()}, false, outsideValidity},
		{"exp not a number", map[string]interface{}{"exp": "tomorrow"}, false, outsideValidity},
		{"nbf passed", map[string]interface{}{"nbf": now.Add(-time.Hour).Unix()}, false, ""},
		{"nbf ahead within leeway", map[string]interface{}{"nbf": now.Add(30 * time.Second).Unix()}, false, ""},
		{"nbf ahead", map[string]interface{}{"nbf": now.Add(time.Hour).Unix()}, false, outsideValidity},
		{"nbf not a number", map[string]interface{}{"nbf": true}, false, outsideValidity},
	} {
		suite.Run(tc.name, func() {
			v := newSDJWTVCVerifier(b.trustStore(), Config{Leeway: time.Minute, RequireExpClaim: tc.requireExp})
			payload := map[string]interface{}{"iss": testIssuer, "sub": "sub-42", "vct": testVCT}
			for k, val := range tc.claims {
				payload[k] = val
			}
			params := defaultParams()
			params.EnforceKeyBinding = false
			_, err := v.Verify(context.Background(), jsonString(b.issuePayload(payload)), params)
			if tc.wantErr == "" {
				suite.NoError(err)
				return
			}
			suite.ErrorIs(err, ErrInvalidCredential)
			suite.ErrorContains(err, tc.wantErr)
		})
	}
}

func (suite *SDJWTVerifierTestSuite) TestVerifyIssuer() {
	b := newCredentialBuilder(suite.T())
	v := newSDJWTVCVerifier(b.trustStore(), Config{})
	params := defaultParams()
	params.EnforceKeyBinding = false

	suite.Run("iss absent is inferred from the issuer certificate", func() {
		cred, err := v.Verify(context.Background(),
			jsonString(b.issuePayload(map[string]any{"vct": testVCT, "sub": "sub-42"})), params)
		suite.Require().NoError(err)
		suite.Equal(testIssuer, cred.Issuer)
	})

	for _, tc := range []struct {
		name string
		iss  any
	}{
		{"empty iss", ""},
		{"non-string iss", 1},
	} {
		suite.Run(tc.name, func() {
			_, err := v.Verify(context.Background(),
				jsonString(b.issuePayload(map[string]any{"iss": tc.iss, "vct": testVCT})), params)
			suite.ErrorIs(err, ErrInvalidCredential)
		})
	}
}

func (suite *SDJWTVerifierTestSuite) TestResolveIssuer() {
	uri, err := url.Parse("urn:example:issuer")
	suite.Require().NoError(err)

	for _, tc := range []struct {
		name    string
		claims  map[string]any
		cert    *x509.Certificate
		want    string
		wantErr bool
	}{
		{"iss bound to URI SAN", map[string]any{"iss": "urn:example:issuer"},
			&x509.Certificate{URIs: []*url.URL{uri}}, "urn:example:issuer", false},
		{"inferred from URI SAN before DNS SAN", map[string]any{},
			&x509.Certificate{
				URIs:     []*url.URL{uri},
				DNSNames: []string{"issuer.example"},
			}, "urn:example:issuer", false},
		{"inferred from DNS SAN", map[string]any{},
			&x509.Certificate{DNSNames: []string{"issuer.example", "other.example"}}, "dns:issuer.example", false},
		{"not inferable without SAN", map[string]any{}, &x509.Certificate{}, "", true},
		{"iss null", map[string]any{"iss": nil}, &x509.Certificate{URIs: []*url.URL{uri}}, "", true},
		{"iss not bound", map[string]any{"iss": "urn:example:other"},
			&x509.Certificate{URIs: []*url.URL{uri}}, "", true},
	} {
		suite.Run(tc.name, func() {
			got, err := resolveIssuer(tc.claims, tc.cert)
			if tc.wantErr {
				suite.ErrorIs(err, ErrInvalidCredential)
				return
			}
			suite.Require().NoError(err)
			suite.Equal(tc.want, got)
		})
	}
}

func (suite *SDJWTVerifierTestSuite) TestIssuerBoundToCertificate() {
	uri, err := url.Parse("urn:example:issuer")
	suite.Require().NoError(err)
	httpsURI, err := url.Parse("https://issuer.example/tenant/abcd")
	suite.Require().NoError(err)
	cert := &x509.Certificate{DNSNames: []string{"issuer.example"}, URIs: []*url.URL{uri, httpsURI}}

	for _, tc := range []struct {
		name string
		iss  string
		cert *x509.Certificate
		want bool
	}{
		{"URI SAN", "urn:example:issuer", cert, true},
		{"https URI SAN", "https://issuer.example/tenant/abcd", cert, true},
		{"dns URI matches DNS SAN", "dns:issuer.example", cert, true},
		{"dns URI with authority", "dns://192.0.2.1/issuer.example", cert, true},
		{"dns URI case-insensitive", "DNS:ISSUER.example", cert, true},
		{"dns URI with trailing root dot", "dns:issuer.example.", cert, true},
		{"dns URI with query", "dns:issuer.example?type=A", cert, true},
		{"dns URI with escaped name", "dns:issuer%2Eexample", cert, true},
		{"DNS SAN with trailing root dot", "dns:issuer.example",
			&x509.Certificate{DNSNames: []string{"issuer.example."}}, true},
		{"https iss with only a DNS SAN", "https://issuer.example", cert, false},
		{"URI SAN prefix", "https://issuer.example/tenant", cert, false},
		{"dns URI not matched against URI SAN", "dns:issuer.example",
			&x509.Certificate{URIs: []*url.URL{{Scheme: "dns", Opaque: "issuer.example"}}}, false},
		{"dns URI other host", "dns:other.example", cert, false},
		{"dns URI subdomain of DNS SAN", "dns:foo.issuer.example", cert, false},
		{"dns URI without name", "dns:", cert, false},
		{"dns URI with bad escape", "dns:issuer%zz", cert, false},
		{"bare host name", "issuer.example", cert, false},
		{"unparseable iss", "https://%zz", cert, false},
		{"no SAN", "dns:issuer.example", &x509.Certificate{}, false},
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
		{"undecodable issuer header", unsignedSDJWT(suite.T(), "%%%", map[string]interface{}{"iss": testIssuer})},
		{"issuer signature mismatch", forged.issue(b.defaultHeader())},
		{"duplicate disclosure", withDuplicateDisclosure()},
	} {
		suite.Run(tc.name, func() {
			params := defaultParams()
			params.EnforceKeyBinding = false
			_, err := v.Verify(context.Background(), jsonString(tc.cred), params)
			suite.ErrorIs(err, ErrInvalidCredential)
		})
	}
}
