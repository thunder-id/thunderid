// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vp

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	authncommon "github.com/thunder-id/thunderid/internal/authn/common"
	"github.com/thunder-id/thunderid/internal/idp"
	"github.com/thunder-id/thunderid/internal/system/cmodels"
	"github.com/thunder-id/thunderid/internal/system/cryptolib"
	"github.com/thunder-id/thunderid/internal/system/jose/sdjwt"
	"github.com/thunder-id/thunderid/internal/vc/presentation"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/crypto/cryptomock"
	"github.com/thunder-id/thunderid/tests/mocks/idp/idpmock"
	"github.com/thunder-id/thunderid/tests/mocks/jose/jwtmock"
	"github.com/thunder-id/thunderid/tests/mocks/vc/presentationmock"
)

type OpenID4VPServiceTestSuite struct {
	suite.Suite
}

func TestOpenID4VPServiceTestSuite(t *testing.T) {
	suite.Run(t, new(OpenID4VPServiceTestSuite))
}

// newStatefulStore returns an openID4VPStoreInterface mock backed by entries, so
// round-trip tests can read back the service-generated request state.
func newStatefulStore(t *testing.T, entries map[string]*RequestState) *openID4VPStoreInterfaceMock {
	t.Helper()
	m := newOpenID4VPStoreInterfaceMock(t)
	m.EXPECT().SaveRequestState(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, st *RequestState) error {
			entries[st.State] = st
			return nil
		}).Maybe()
	m.EXPECT().GetRequestState(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, state string) (*RequestState, bool) {
			st, ok := entries[state]
			return st, ok
		}).Maybe()
	m.EXPECT().DeleteRequestState(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, state string) error {
			delete(entries, state)
			return nil
		}).Maybe()
	return m
}

// newStatefulDefinitionReader returns a PresentationDefinitionServiceInterface mock backed by
// byHandle, returning ErrorDefinitionNotFound for unseeded handles.
func newStatefulDefinitionReader(
	t *testing.T, byHandle map[string]presentation.PresentationDefinitionDTO, conns map[string]*providers.IDPDTO,
) *presentationmock.PresentationDefinitionServiceInterfaceMock {
	t.Helper()
	m := presentationmock.NewPresentationDefinitionServiceInterfaceMock(t)
	m.EXPECT().GetPresentationDefinitionByHandle(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, handle string) (*presentation.PresentationDefinitionDTO, *tidcommon.ServiceError) {
			dto, ok := byHandle[handle]
			if !ok {
				return nil, &presentation.ErrorDefinitionNotFound
			}
			return &dto, nil
		}).Maybe()
	m.EXPECT().ResolveIssuers(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, dto *presentation.PresentationDefinitionDTO,
		) (*presentation.ResolvedIssuers, *tidcommon.ServiceError) {
			return resolveFrom(conns, dto), nil
		}).Maybe()
	return m
}

// resolveFrom mimics the definition service: it resolves the trusted issuers that are credential issuer
// connections in conns, and lets the definition sign in when every one resolved and they share a subject claim
// that the definition requires.
func resolveFrom(
	conns map[string]*providers.IDPDTO, dto *presentation.PresentationDefinitionDTO,
) *presentation.ResolvedIssuers {
	resolved := &presentation.ResolvedIssuers{}
	claims := map[string]bool{}
	for _, id := range dto.TrustedIssuers {
		if conn, ok := conns[id]; ok {
			resolved.Issuers = append(resolved.Issuers, conn)
			claims[idp.GetPropertyValue(conn.Properties, idp.PropSubjectClaim)] = true
		}
	}
	resolved.Complete = len(dto.TrustedIssuers) > 0 && len(resolved.Issuers) == len(dto.TrustedIssuers)
	if resolved.Complete && len(claims) == 1 {
		for claim := range claims {
			if slices.Contains(dto.MandatoryClaims, claim) {
				resolved.CanSignIn, resolved.SubjectClaim = true, claim
			}
		}
	}
	return resolved
}

// newTestCryptoProvider returns a mock RuntimeCryptoProvider that signs with key (ES256).
func newTestCryptoProvider(t *testing.T, key *ecdsa.PrivateKey) providers.RuntimeCryptoProvider {
	t.Helper()
	if key == nil {
		var err error
		key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		require.NoError(t, err)
	}
	provider := cryptomock.NewRuntimeCryptoProviderMock(t)
	provider.EXPECT().Sign(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ providers.KeyRef, _ string, data []byte) ([]byte, error) {
			h := sha256.Sum256(data)
			return ecdsa.SignASN1(rand.Reader, key, h[:])
		}).Maybe()
	return provider
}

// fabricateResponseJWE encrypts plaintext to recipientPub as an ECDH-ES/A128GCM
// JWE, mirroring what an OpenID4VP wallet posts to response_uri.
func fabricateResponseJWE(t *testing.T, recipientPub *ecdsa.PublicKey, plaintext []byte) string {
	t.Helper()
	params := cryptolib.AlgorithmParams{
		Algorithm: cryptolib.AlgorithmECDHES,
		ECDHES:    cryptolib.ECDHESParams{ContentEncryptionAlgorithm: cryptolib.Algorithm("A128GCM")},
	}
	encryptedKey, details, err := cryptolib.Encrypt(recipientPub, &params, nil)
	require.NoError(t, err)

	epk := details.EPK.(*ecdh.PublicKey)
	raw := epk.Bytes()
	require.Len(t, raw, 65)
	header := map[string]interface{}{
		"typ": "JWE", "alg": "ECDH-ES", "enc": "A128GCM",
		"epk": map[string]interface{}{
			"kty": "EC", "crv": "P-256",
			"x": base64.RawURLEncoding.EncodeToString(raw[1:33]),
			"y": base64.RawURLEncoding.EncodeToString(raw[33:]),
		},
	}
	headerJSON, err := json.Marshal(header)
	require.NoError(t, err)
	headerB64 := base64.RawURLEncoding.EncodeToString(headerJSON)

	block, err := aes.NewCipher(details.CEK)
	require.NoError(t, err)
	gcm, err := cipher.NewGCM(block)
	require.NoError(t, err)
	iv := make([]byte, gcm.NonceSize())
	_, err = rand.Read(iv)
	require.NoError(t, err)
	sealed := gcm.Seal(nil, iv, plaintext, []byte(headerB64))
	ciphertext := sealed[:len(sealed)-gcm.Overhead()]
	tag := sealed[len(sealed)-gcm.Overhead():]

	return strings.Join([]string{
		headerB64,
		base64.RawURLEncoding.EncodeToString(encryptedKey),
		base64.RawURLEncoding.EncodeToString(iv),
		base64.RawURLEncoding.EncodeToString(ciphertext),
		base64.RawURLEncoding.EncodeToString(tag),
	}, ".")
}

func newTestService(t *testing.T) (*openid4vpService, map[string]*RequestState) {
	t.Helper()
	svc, store, _, _ := newTestServiceWithDefs(t)
	return svc, store
}

// newTestServiceWithDefs is newTestService plus the live definition map, so tests
// can mutate the seeded definition before initiating (the reader mock reads the
// map at call time).
func newTestServiceWithDefs(
	t *testing.T,
) (*openid4vpService, map[string]*RequestState, map[string]presentation.PresentationDefinitionDTO,
	map[string]*providers.IDPDTO) {
	t.Helper()
	signerKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	stateEntries := map[string]*RequestState{}
	store := newStatefulStore(t, stateEntries)
	rootCert, _ := sharedTestRoot(t)
	cfg := serviceConfig{
		RequestURIBase:    "https://verifier.example/openid4vp/request",
		ResponseURIBase:   "https://verifier.example/openid4vp/response",
		EphemeralKeyID:    "enc-key-1",
		EnforceKeyBinding: true,
		TTL:               5 * time.Minute,
	}
	byHandle := map[string]presentation.PresentationDefinitionDTO{
		testDefinitionID: {
			ID:              testDefinitionID,
			Handle:          testDefinitionID,
			Name:            "Test PID",
			VCT:             testVCT,
			Format:          presentation.DefaultCredentialFormat,
			RequestedClaims: []string{"given_name", "family_name", "birthdate"},
			MandatoryClaims: []string{"given_name", "family_name"},
			TrustedIssuers:  []string{testConnectionID},
		},
	}
	// The connection's subject claim is none the definition requires, so it verifies but cannot sign in.
	conns := map[string]*providers.IDPDTO{
		testConnectionID: newTestConnection(t, testConnectionID, testIssuer, "national_id", rootCert),
	}
	defStore := newStatefulDefinitionReader(t, byHandle, conns)
	provider := newTestCryptoProvider(t, signerKey)
	svc, err := newOpenID4VPService(cfg, store, testAudience,
		provider, providers.KeyRef{KeyID: "test-key"}, "ES256", nil,
		defStore, idpmock.NewIDPServiceInterfaceMock(t), nil, "")
	require.NoError(t, err)
	return svc, stateEntries, byHandle, conns
}

// testDefinitionID is the definition handle, which in the management model also
// serves as the DCQL credential id the wallet keys its vp_token by.
const testDefinitionID = credentialID

// testConnectionID is the credential issuer connection the default test definition trusts.
const testConnectionID = "issuer-1"

// signInClaim makes the default definition able to sign users in, with family_name identifying the holder.
func signInClaim(conns map[string]*providers.IDPDTO) {
	conns[testConnectionID] = withSubjectClaim(conns[testConnectionID], "family_name")
}

// withSubjectClaim returns the connection with its subject claim replaced.
func withSubjectClaim(conn *providers.IDPDTO, claim string) *providers.IDPDTO {
	prop, _ := cmodels.NewProperty(idp.PropSubjectClaim, claim, false)
	return withProperty(conn, *prop)
}

// withProperty returns the connection with the property of that name replaced.
func withProperty(conn *providers.IDPDTO, prop cmodels.Property) *providers.IDPDTO {
	out := *conn
	out.Properties = slices.Clone(conn.Properties)
	for i, existing := range out.Properties {
		if existing.GetName() == prop.GetName() {
			out.Properties[i] = prop
		}
	}
	return &out
}

func (suite *OpenID4VPServiceTestSuite) TestNewServiceValidation() {
	provider := newTestCryptoProvider(suite.T(), nil)
	store := newOpenID4VPStoreInterfaceMock(suite.T())
	defStore := presentationmock.NewPresentationDefinitionServiceInterfaceMock(suite.T())
	idpSvc := idpmock.NewIDPServiceInterfaceMock(suite.T())
	valid := serviceConfig{
		RequestURIBase:  "https://x/req",
		ResponseURIBase: "https://x/resp",
		TTL:             5 * time.Minute,
	}
	keyRef := providers.KeyRef{KeyID: "test-key"}

	_, err := newOpenID4VPService(valid, nil, "x509_hash:x", provider, keyRef, "ES256", nil, defStore, idpSvc, nil, "")
	suite.ErrorIs(err, ErrPolicy)

	_, err = newOpenID4VPService(valid, store, "", provider, keyRef, "ES256", nil, defStore, idpSvc, nil, "")
	suite.ErrorIs(err, ErrPolicy)

	_, err = newOpenID4VPService(valid, store, "x509_hash:x", nil, keyRef, "ES256", nil, defStore, idpSvc, nil, "")
	suite.ErrorIs(err, ErrPolicy)

	_, err = newOpenID4VPService(valid, store, "x509_hash:x", provider, keyRef, "ES256", nil, nil, idpSvc, nil, "")
	suite.ErrorIs(err, ErrPolicy)

	_, err = newOpenID4VPService(valid, store, "x509_hash:x", provider, keyRef, "ES256", nil, defStore, nil, nil, "")
	suite.ErrorIs(err, ErrPolicy)

	_, err = newOpenID4VPService(serviceConfig{}, store, "x509_hash:x", provider, keyRef, "ES256",
		nil, defStore, idpSvc, nil, "")
	suite.ErrorIs(err, ErrPolicy)

	svc, err := newOpenID4VPService(valid, store, "x509_hash:x", provider, keyRef, "ES256", nil, defStore,
		idpSvc, nil, "")
	suite.Require().NoError(err)
	suite.Equal(5*time.Minute, svc.cfg.TTL)
	suite.Equal("x509_hash:x", svc.clientID)
}

func (suite *OpenID4VPServiceTestSuite) TestInitiateStoresPendingState() {
	svc, store := newTestService(suite.T())

	init, svcErr := svc.Initiate(context.Background(), testDefinitionID, false)
	suite.Require().Nil(svcErr)

	suite.NotEmpty(init.State)
	suite.Equal(testAudience, init.ClientID)
	suite.Contains(init.RequestURI, "state=")

	rs := store[init.State]
	suite.Require().NotNil(rs)
	suite.Equal(StatusPending, rs.Status)
	suite.NotEmpty(rs.Nonce)
	suite.NotNil(rs.EphemeralKey)
}

func (suite *OpenID4VPServiceTestSuite) TestRequestObjectBuildsSignedJAR() {
	svc, store := newTestService(suite.T())

	init, svcErr := svc.Initiate(context.Background(), testDefinitionID, false)
	suite.Require().Nil(svcErr)

	jar, svcErr := svc.GetRequestObject(context.Background(), init.State)
	suite.Require().Nil(svcErr)

	parts := strings.Split(jar, ".")
	suite.Require().Len(parts, 3)
	payloadJSON, err := base64.RawURLEncoding.DecodeString(parts[1])
	suite.Require().NoError(err)
	var claims map[string]interface{}
	suite.Require().NoError(json.Unmarshal(payloadJSON, &claims))

	suite.Equal(ResponseModeDirectPostJWT, claims["response_mode"])
	suite.Equal(testAudience, claims["client_id"])
	suite.Equal(init.State, claims["state"])
	suite.Equal(store[init.State].Nonce, claims["nonce"])
	suite.Contains(claims["response_uri"], "state=")
	suite.Contains(claims, "dcql_query")
	suite.Contains(claims, "client_metadata")
}

func (suite *OpenID4VPServiceTestSuite) TestRequestObjectUnknownState() {
	svc, _ := newTestService(suite.T())
	_, svcErr := svc.GetRequestObject(context.Background(), "nope")
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorUnknownState.Code, svcErr.Code)
}

func (suite *OpenID4VPServiceTestSuite) TestSubmitResponseHappyPath() {
	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T())
	svc.jwtSvc = stubResultTokenIssuer(suite.T())
	svc.issuerURL = testIssuerURL

	init, svcErr := svc.Initiate(context.Background(), testDefinitionID, false)
	suite.Require().Nil(svcErr)
	rs := store[init.State]

	presentation := b.build(rs.Nonce, map[string]interface{}{
		"given_name": "Erika", "family_name": "Mustermann", "birthdate": "1984-01-26",
	})
	body, err := json.Marshal(map[string]interface{}{
		"state":    init.State,
		"vp_token": map[string]interface{}{credentialID: []string{presentation}},
	})
	suite.Require().NoError(err)
	jweToken := fabricateResponseJWE(suite.T(), &rs.EphemeralKey.PublicKey, body)

	pid, _, svcErr := svc.SubmitResponse(context.Background(), init.State, []byte(jweToken))
	suite.Require().Nil(svcErr)
	suite.Equal("Erika", pid.Claims["given_name"])
	suite.Equal(testIssuer, pid.Issuer)

	stored := store[init.State]
	suite.Equal(StatusCompleted, stored.Status)
	suite.NotNil(stored.Result)

	// Result polling reflects completion.
	res, svcErr := svc.GetResult(context.Background(), init.State)
	suite.Require().Nil(svcErr)
	suite.Equal(StatusCompleted, res.Status)
}

// A holder may return several matching credentials for one query; verification
// must accept the first that satisfies the policy rather than failing as ambiguous.
func (suite *OpenID4VPServiceTestSuite) TestSubmitResponseAcceptsFirstValidOfMany() {
	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T())

	init, svcErr := svc.Initiate(context.Background(), testDefinitionID, false)
	suite.Require().Nil(svcErr)
	rs := store[init.State]

	valid := b.build(rs.Nonce, map[string]interface{}{
		"given_name": "Erika", "family_name": "Mustermann", "birthdate": "1984-01-26",
	})
	body, err := json.Marshal(map[string]interface{}{
		"state":    init.State,
		"vp_token": map[string]interface{}{credentialID: []string{"not-a-valid-sd-jwt", valid}},
	})
	suite.Require().NoError(err)
	jweToken := fabricateResponseJWE(suite.T(), &rs.EphemeralKey.PublicKey, body)

	pid, _, svcErr := svc.SubmitResponse(context.Background(), init.State, []byte(jweToken))
	suite.Require().Nil(svcErr)
	suite.Equal("Erika", pid.Claims["given_name"])
	suite.Equal(StatusCompleted, store[init.State].Status)
}

// submitPresentation initiates a request, answers it with a presentation of claims built by b, and returns the
// outcome.
func (suite *OpenID4VPServiceTestSuite) submitPresentation(
	svc *openid4vpService, store map[string]*RequestState, b *pidBuilder, claims map[string]interface{},
	forSignIn bool,
) (*VerifiedPresentation, *tidcommon.ServiceError, string) {
	init, svcErr := svc.Initiate(context.Background(), testDefinitionID, forSignIn)
	suite.Require().Nil(svcErr)
	rs := store[init.State]
	body := responseBody(suite.T(), b.build(rs.Nonce, claims), init.State)
	jweToken := fabricateResponseJWE(suite.T(), &rs.EphemeralKey.PublicKey, body)

	vp, _, svcErr := svc.SubmitResponse(context.Background(), init.State, []byte(jweToken))
	return vp, svcErr, init.State
}

// The request object and the response reuse the issuer trust the initiation built.
func (suite *OpenID4VPServiceTestSuite) TestSignInReusesIssuerTrust() {
	svc, _, _, _ := newTestServiceWithDefs(suite.T())

	init, svcErr := svc.Initiate(context.Background(), testDefinitionID, false)
	suite.Require().Nil(svcErr)
	suite.Require().Contains(svc.trustCache.entries, testConnectionID)
	built := svc.trustCache.entries[testConnectionID].trust

	_, svcErr = svc.GetRequestObject(context.Background(), init.State)
	suite.Require().Nil(svcErr)
	suite.Len(svc.trustCache.entries, 1)
	suite.Same(built, svc.trustCache.entries[testConnectionID].trust)
}

func (suite *OpenID4VPServiceTestSuite) TestSubmitResponseRestrictsTrustedAuthority() {
	b := newPIDBuilder(suite.T())
	svc, store, _, conns := newTestServiceWithDefs(suite.T())

	// The connection pins an anchor the credential's leaf does NOT chain to.
	unrelatedRoot, _ := newTestRootCA(suite.T())
	conns[testConnectionID] = newTestConnection(suite.T(), testConnectionID, testIssuer, "national_id", unrelatedRoot)

	_, svcErr, state := suite.submitPresentation(svc, store, b,
		map[string]interface{}{"given_name": "Erika", "family_name": "M"}, false)
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorVerificationFailed.Code, svcErr.Code)
	suite.Equal(StatusFailed, store[state].Status)
}

func (suite *OpenID4VPServiceTestSuite) TestSubmitResponseAcceptsCorrectTrustedAuthority() {
	b := newPIDBuilder(suite.T())
	svc, store, byHandle, _ := newTestServiceWithDefs(suite.T())

	pid, svcErr, _ := suite.submitPresentation(svc, store, b,
		map[string]interface{}{"given_name": "Erika", "family_name": "M"}, false)
	suite.Require().Nil(svcErr)
	suite.Equal("Erika", pid.Claims["given_name"])
	suite.Equal(byHandle[testDefinitionID].ID, pid.DefinitionID)
	suite.Equal(testConnectionID, pid.ConnectionID)
	suite.Equal(testIssuer, pid.Issuer)
	// The definition cannot sign users in, so no subject is derived.
	suite.Empty(pid.SubjectClaim)
	suite.Empty(pid.Subject)
}

func (suite *OpenID4VPServiceTestSuite) TestRequestObjectEmitsTrustedAuthorityAKI() {
	b := newPIDBuilder(suite.T())
	svc, _ := newTestService(suite.T())

	init, svcErr := svc.Initiate(context.Background(), testDefinitionID, false)
	suite.Require().Nil(svcErr)

	jar, svcErr := svc.GetRequestObject(context.Background(), init.State)
	suite.Require().Nil(svcErr)

	parts := strings.Split(jar, ".")
	suite.Require().Len(parts, 3)
	payloadJSON, err := base64.RawURLEncoding.DecodeString(parts[1])
	suite.Require().NoError(err)
	var claims map[string]interface{}
	suite.Require().NoError(json.Unmarshal(payloadJSON, &claims))

	dcql := claims["dcql_query"].(map[string]interface{})
	cred := dcql["credentials"].([]interface{})[0].(map[string]interface{})
	authorities := cred["trusted_authorities"].([]interface{})
	suite.Require().Len(authorities, 1)
	entry := authorities[0].(map[string]interface{})
	suite.Equal("aki", entry["type"])

	ski := base64.RawURLEncoding.EncodeToString(b.rootCert.SubjectKeyId)
	suite.Equal([]interface{}{ski}, entry["values"])
}

// A definition with no issuers, or one that no longer resolves, shows no request for any use.
func (suite *OpenID4VPServiceTestSuite) TestInitiateWithoutResolvedIssuersIsRefused() {
	cases := map[string]func(def *presentation.PresentationDefinitionDTO, conns map[string]*providers.IDPDTO){
		"no issuers": func(def *presentation.PresentationDefinitionDTO, _ map[string]*providers.IDPDTO) {
			def.TrustedIssuers = nil
		},
		"issuer deleted": func(_ *presentation.PresentationDefinitionDTO, conns map[string]*providers.IDPDTO) {
			delete(conns, testConnectionID)
		},
		"one of two deleted": func(def *presentation.PresentationDefinitionDTO, _ map[string]*providers.IDPDTO) {
			def.TrustedIssuers = []string{testConnectionID, "gone"}
		},
	}
	for name, change := range cases {
		suite.Run(name, func() {
			svc, store, byHandle, conns := newTestServiceWithDefs(suite.T())
			signInClaim(conns)
			def := byHandle[testDefinitionID]
			change(&def, conns)
			byHandle[testDefinitionID] = def

			for _, forSignIn := range []bool{false, true} {
				_, svcErr := svc.Initiate(context.Background(), testDefinitionID, forSignIn)
				suite.Require().NotNil(svcErr)
				suite.Equal(ErrorDefinitionWithoutTrustedIssuers.Code, svcErr.Code)
			}
			suite.Empty(store)
		})
	}
}

// An issuer gone by the time the wallet acts leaves a definition no pending request may use, even when the
// issuer that remains would verify the credential.
func (suite *OpenID4VPServiceTestSuite) TestPendingRequestWithoutResolvedIssuersIsRefused() {
	for name, twoIssuers := range map[string]bool{"only issuer deleted": false, "one of two deleted": true} {
		suite.Run(name, func() {
			b := newPIDBuilder(suite.T())
			svc, store, byHandle, conns := newTestServiceWithDefs(suite.T())
			gone := testConnectionID
			if twoIssuers {
				rootCert, _ := sharedTestRoot(suite.T())
				gone = "issuer-2"
				conns[gone] = newTestConnection(suite.T(), gone, "https://other.example.com", "national_id", rootCert)
				def := byHandle[testDefinitionID]
				def.TrustedIssuers = []string{testConnectionID, gone}
				byHandle[testDefinitionID] = def
			}

			init, svcErr := svc.Initiate(context.Background(), testDefinitionID, false)
			suite.Require().Nil(svcErr)
			rs := store[init.State]
			delete(conns, gone)

			_, svcErr = svc.GetRequestObject(context.Background(), init.State)
			suite.Require().NotNil(svcErr)
			suite.Equal(ErrorDefinitionWithoutTrustedIssuers.Code, svcErr.Code)
			suite.Equal(StatusFailed, store[init.State].Status)

			jweToken := fabricateResponseJWE(suite.T(), &rs.EphemeralKey.PublicKey,
				responseBody(suite.T(),
					b.build(rs.Nonce, map[string]interface{}{"given_name": "Erika", "family_name": "M"}), init.State))
			_, _, svcErr = svc.SubmitResponse(context.Background(), init.State, []byte(jweToken))
			suite.Require().NotNil(svcErr)
			suite.Equal(ErrorDefinitionWithoutTrustedIssuers.Code, svcErr.Code)
			suite.Equal(StatusFailed, store[init.State].Status)
		})
	}
}

func (suite *OpenID4VPServiceTestSuite) TestInitiateFailsOnCorruptTrustedCertificate() {
	svc, _, _, conns := newTestServiceWithDefs(suite.T())

	broken, err := cmodels.NewProperty(idp.PropTrustedCertificates, `[{"name":"broken","certificate":"not pem"}]`,
		false)
	suite.Require().NoError(err)
	conns[testConnectionID] = withProperty(conns[testConnectionID], *broken)

	_, svcErr := svc.Initiate(context.Background(), testDefinitionID, false)
	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *OpenID4VPServiceTestSuite) TestInitiateFailsWhenIssuersCannotBeResolved() {
	svc, _ := newTestService(suite.T())
	defStore := presentationmock.NewPresentationDefinitionServiceInterfaceMock(suite.T())
	defStore.EXPECT().GetPresentationDefinitionByHandle(mock.Anything, mock.Anything).Return(
		&presentation.PresentationDefinitionDTO{Handle: testDefinitionID}, nil)
	defStore.EXPECT().ResolveIssuers(mock.Anything, mock.Anything).Return(nil, &tidcommon.InternalServerError)
	svc.defStore = defStore

	_, svcErr := svc.Initiate(context.Background(), testDefinitionID, false)
	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *OpenID4VPServiceTestSuite) TestSubmitResponseWrongNonceMarksFailed() {
	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T())

	init, svcErr := svc.Initiate(context.Background(), testDefinitionID, false)
	suite.Require().Nil(svcErr)
	rs := store[init.State]

	// Presentation bound to a different nonce than the one issued.
	presentation := b.build("attacker-nonce", map[string]interface{}{"given_name": "Erika", "family_name": "M"})
	body, err := json.Marshal(map[string]interface{}{
		"state":    init.State,
		"vp_token": map[string]interface{}{credentialID: []string{presentation}},
	})
	suite.Require().NoError(err)
	jweToken := fabricateResponseJWE(suite.T(), &rs.EphemeralKey.PublicKey, body)

	_, _, svcErr = svc.SubmitResponse(context.Background(), init.State, []byte(jweToken))
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorVerificationFailed.Code, svcErr.Code)
	suite.Equal(StatusFailed, store[init.State].Status)
	suite.NotEmpty(store[init.State].FailureReason)
}

// An issuer credential outside its validity period, or without exp, must not
// complete the transaction, even with a fresh holder proof.
func (suite *OpenID4VPServiceTestSuite) TestSubmitResponseRejectsCredentialOutsideValidity() {
	now := time.Now()
	tests := []struct {
		name          string
		iat, exp, nbf time.Time
	}{
		{name: "expired", iat: now.Add(-2 * time.Hour), exp: now.Add(-time.Hour)},
		{name: "not yet valid", iat: now, exp: now.Add(2 * time.Hour), nbf: now.Add(time.Hour)},
		{name: "issued in the future", iat: now.Add(time.Hour), exp: now.Add(2 * time.Hour)},
		{name: "no expiry", iat: now},
	}
	for _, tc := range tests {
		suite.Run(tc.name, func() {
			b := newPIDBuilder(suite.T())
			svc, store := newTestService(suite.T())

			init, svcErr := svc.Initiate(context.Background(), testDefinitionID, false)
			suite.Require().Nil(svcErr)
			rs := store[init.State]

			presentation := b.buildWithValidity(rs.Nonce, map[string]interface{}{
				"given_name": "Erika", "family_name": "Mustermann",
			}, tc.iat, tc.exp, tc.nbf)
			body, err := json.Marshal(map[string]interface{}{
				"state":    init.State,
				"vp_token": map[string]interface{}{credentialID: []string{presentation}},
			})
			suite.Require().NoError(err)
			jweToken := fabricateResponseJWE(suite.T(), &rs.EphemeralKey.PublicKey, body)

			pid, _, svcErr := svc.SubmitResponse(context.Background(), init.State, []byte(jweToken))
			suite.Require().NotNil(svcErr)
			suite.Nil(pid)
			suite.Equal(ErrorVerificationFailed.Code, svcErr.Code)
			suite.Equal(StatusFailed, store[init.State].Status)
			suite.Nil(store[init.State].Result)
			suite.Contains(store[init.State].FailureReason, "credential is outside its validity period")
		})
	}
}

func (suite *OpenID4VPServiceTestSuite) TestSubmitResponseStateMismatch() {
	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T())

	init, svcErr := svc.Initiate(context.Background(), testDefinitionID, false)
	suite.Require().Nil(svcErr)
	rs := store[init.State]

	presentation := b.build(rs.Nonce, map[string]interface{}{"given_name": "Erika", "family_name": "M"})
	body, err := json.Marshal(map[string]interface{}{
		"state":    "a-different-state",
		"vp_token": map[string]interface{}{credentialID: []string{presentation}},
	})
	suite.Require().NoError(err)
	jweToken := fabricateResponseJWE(suite.T(), &rs.EphemeralKey.PublicKey, body)

	_, _, svcErr = svc.SubmitResponse(context.Background(), init.State, []byte(jweToken))
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorVerificationFailed.Code, svcErr.Code)
}

func (suite *OpenID4VPServiceTestSuite) TestSubmitResponseUndecryptable() {
	svc, _ := newTestService(suite.T())

	init, svcErr := svc.Initiate(context.Background(), testDefinitionID, false)
	suite.Require().Nil(svcErr)

	// JWE encrypted to an unrelated key cannot be decrypted by the stored key.
	other, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	suite.Require().NoError(err)
	jweToken := fabricateResponseJWE(suite.T(), &other.PublicKey, []byte(`{"state":"x"}`))

	_, _, svcErr = svc.SubmitResponse(context.Background(), init.State, []byte(jweToken))
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorVerificationFailed.Code, svcErr.Code)
}

func (suite *OpenID4VPServiceTestSuite) TestSubmitResponseUnknownState() {
	svc, _ := newTestService(suite.T())
	_, _, err := svc.SubmitResponse(context.Background(), "nope", []byte("x.y.z.a.b"))
	suite.Require().NotNil(err)
	suite.Equal(ErrorUnknownState.Code, err.Code)
}

func (suite *OpenID4VPServiceTestSuite) TestSubmitErrorMarksFailed() {
	svc, store := newTestService(suite.T())

	init, svcErr := svc.Initiate(context.Background(), testDefinitionID, false)
	suite.Require().Nil(svcErr)

	svcErr = svc.SubmitError(context.Background(), init.State,
		"access_denied", "The End-User did not give consent")
	suite.Require().Nil(svcErr)

	rs := store[init.State]
	suite.Equal(StatusFailed, rs.Status)
	suite.Contains(rs.FailureReason, "access_denied")
	suite.Contains(rs.FailureReason, "did not give consent")
}

func (suite *OpenID4VPServiceTestSuite) TestSubmitErrorUnknownState() {
	svc, _ := newTestService(suite.T())
	err := svc.SubmitError(context.Background(), "nope", "access_denied", "")
	suite.Require().NotNil(err)
	suite.Equal(ErrorUnknownState.Code, err.Code)
}

func (suite *OpenID4VPServiceTestSuite) TestExpiredStateRejected() {
	svc, store := newTestService(suite.T())

	init, svcErr := svc.Initiate(context.Background(), testDefinitionID, false)
	suite.Require().Nil(svcErr)

	// Force expiry.
	store[init.State].ExpiresAt = time.Now().Add(-time.Minute)

	// GetResult returns StatusExpired without error and deletes the entry.
	rs, svcErr := svc.GetResult(context.Background(), init.State)
	suite.Require().Nil(svcErr)
	suite.Equal(StatusExpired, rs.Status)
	_, ok := store[init.State]
	suite.False(ok, "expired entry must be deleted by GetResult")
}

func (suite *OpenID4VPServiceTestSuite) TestWalletAuthorizationURI() {
	uri := WalletAuthorizationURI("x509_hash:abc", "https://v/req?state=s")
	suite.Contains(uri, "openid4vp://?")
	suite.Contains(uri, "client_id=x509_hash%3Aabc")
	suite.Contains(uri, "request_uri=https")
}

func (suite *OpenID4VPServiceTestSuite) TestSubmitResponseRedirectURI() {
	submitVP := func(svc *openid4vpService, store map[string]*RequestState, b *pidBuilder) (
		string, *tidcommon.ServiceError,
	) {
		init, svcErr := svc.Initiate(context.Background(), testDefinitionID, false)
		suite.Require().Nil(svcErr)
		rs := store[init.State]
		presentation := b.build(rs.Nonce, map[string]interface{}{
			"given_name": "Erika", "family_name": "Mustermann", "birthdate": "1984-01-26",
		})
		body, err := json.Marshal(map[string]interface{}{
			"state":    init.State,
			"vp_token": map[string]interface{}{credentialID: []string{presentation}},
		})
		suite.Require().NoError(err)
		jweToken := fabricateResponseJWE(suite.T(), &rs.EphemeralKey.PublicKey, body)
		_, redirect, svcErr := svc.SubmitResponse(context.Background(), init.State, []byte(jweToken))
		return redirect, svcErr
	}

	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T())

	// Unconfigured base => no redirect.
	redirect, svcErr := submitVP(svc, store, b)
	suite.Nil(svcErr)
	suite.Empty(redirect)

	// Plain base URL => state appended with ?.
	svc.cfg.ResultRedirectURIBase = resultRedirectURIBase
	svc, store = newTestService(suite.T())
	svc.cfg.ResultRedirectURIBase = resultRedirectURIBase
	redirect, svcErr = submitVP(svc, store, b)
	suite.Nil(svcErr)
	suite.Contains(redirect, "state=")
	suite.Contains(redirect, resultRedirectURIBase)

	// Base URL with existing query param => state appended with &.
	svc, store = newTestService(suite.T())
	svc.cfg.ResultRedirectURIBase = "https://verifier.example/result?ui=qr"
	redirect, svcErr = submitVP(svc, store, b)
	suite.Nil(svcErr)
	suite.Contains(redirect, "ui=qr&state=")
}

func (suite *OpenID4VPServiceTestSuite) TestInitiateRejectsUnknownDefinition() {
	svc, _ := newTestService(suite.T())

	_, err := svc.Initiate(context.Background(), "no-such-def", false)
	suite.Require().NotNil(err)
	suite.Equal(ErrorUnknownDefinition.Code, err.Code)
}

func (suite *OpenID4VPServiceTestSuite) TestInitiateForSignInRequiresASignInDefinition() {
	svc, store, _, conns := newTestServiceWithDefs(suite.T())

	_, err := svc.Initiate(context.Background(), testDefinitionID, true)
	suite.Require().NotNil(err)
	suite.Equal(ErrorDefinitionNotForSignIn.Code, err.Code)
	suite.Empty(store)

	// Verification alone does not need one.
	_, err = svc.Initiate(context.Background(), testDefinitionID, false)
	suite.Require().Nil(err)

	signInClaim(conns)
	_, err = svc.Initiate(context.Background(), testDefinitionID, true)
	suite.Require().Nil(err)
}

func (suite *OpenID4VPServiceTestSuite) TestSubmitResponseSubjectClaim() {
	cases := map[string]struct {
		claims      map[string]interface{}
		wantSubject string
		wantErr     bool
	}{
		"string value identifies the holder": {
			claims:      map[string]interface{}{"given_name": "Erika", "family_name": "M", "birthdate": "1984-01-26"},
			wantSubject: "M",
		},
		"empty value fails": {
			claims:  map[string]interface{}{"given_name": "Erika", "family_name": ""},
			wantErr: true,
		},
		"non-string value fails": {
			claims:  map[string]interface{}{"given_name": "Erika", "family_name": 1984},
			wantErr: true,
		},
	}
	for name, c := range cases {
		suite.Run(name, func() {
			b := newPIDBuilder(suite.T())
			svc, store, _, conns := newTestServiceWithDefs(suite.T())
			signInClaim(conns)

			pid, svcErr, state := suite.submitPresentation(svc, store, b, c.claims, true)
			if c.wantErr {
				suite.Require().NotNil(svcErr)
				suite.Equal(ErrorVerificationFailed.Code, svcErr.Code)
				suite.Equal(StatusFailed, store[state].Status)
				suite.Contains(store[state].FailureReason, ErrInvalidSubjectClaim.Error())
				return
			}
			suite.Require().Nil(svcErr)
			suite.Equal("family_name", pid.SubjectClaim)
			suite.Equal(c.wantSubject, pid.Subject)
			suite.Equal(testConnectionID, pid.ConnectionID)
		})
	}
}

func (suite *OpenID4VPServiceTestSuite) TestWithState() {
	suite.Equal("https://x/req?state=abc", withState("https://x/req", "abc"))
	suite.Equal("https://x/req?foo=bar&state=abc", withState("https://x/req?foo=bar", "abc"))
	suite.Contains(withState("https://x/req", "a b"), "state=a+b")
}

func (suite *OpenID4VPServiceTestSuite) TestRandomTokenIsRandomAndBase64URL() {
	a, err := randomToken()
	suite.Require().NoError(err)
	bb, err := randomToken()
	suite.Require().NoError(err)

	suite.NotEqual(a, bb)
	// 32 raw bytes base64url-encoded == 43 chars (no padding).
	suite.Len(a, 43)

	decoded, err := base64.RawURLEncoding.DecodeString(a)
	suite.Require().NoError(err)
	suite.Len(decoded, 32)
}

func (suite *OpenID4VPServiceTestSuite) TestAuthenticate_NilCredential() {
	svc, _ := newTestService(suite.T())
	result, err := svc.Authenticate(context.Background(), nil)
	suite.Nil(result)
	suite.NotNil(err)
}

func (suite *OpenID4VPServiceTestSuite) TestAuthenticate_FederatedResult() {
	svc, _ := newTestService(suite.T())
	conn := newTestConnection(suite.T(), "issuer-1", testIssuer, "national_id")
	conn.AttributeConfiguration = &providers.AttributeConfiguration{
		UserTypeResolution: &providers.UserTypeResolution{Default: "person"},
		UserTypeAttributeMappings: []providers.UserTypeAttributeMapping{{
			UserType: "person",
			Attributes: []providers.AttributeMapping{
				{ExternalAttribute: "given_name", LocalAttribute: "firstName"},
			},
		}},
		AccountLinking: &providers.AccountLinking{Attributes: []string{"firstName"}},
	}
	idpSvc := idpmock.NewIDPServiceInterfaceMock(suite.T())
	idpSvc.EXPECT().GetIdentityProvider(mock.Anything, "issuer-1").Return(conn, nil)
	svc.idpService = idpSvc

	cred := &authncommon.OpenID4VPCredential{
		ConnectionID: "issuer-1",
		Subject:      "national_id:sub-42",
		Claims:       map[string]interface{}{"given_name": "Ada", "national_id": "sub-42"},
	}
	result, err := svc.Authenticate(context.Background(), cred)
	suite.Require().Nil(err)
	suite.Require().NotNil(result)

	// The token names the connection and the subject prefixed with its claim, like a federated sign-in, and
	// carries the connection's account-linking lookups.
	suite.Equal("issuer-1", result.Token["federatedIdpId"])
	suite.Equal("national_id:sub-42", result.Token["sub"])
	suite.Equal([]map[string]interface{}{{"firstName": "Ada"}}, result.Token["accountLinkingFilters"])
	// Claims are mapped to local attributes, and sub always carries the verified subject.
	suite.Equal("Ada", result.AuthenticatedClaims["firstName"])
	suite.Equal("national_id:sub-42", result.AuthenticatedClaims["sub"])
	suite.Equal(cred.Claims, result.ReceivedClaims)
}

func (suite *OpenID4VPServiceTestSuite) TestLinkedSubject() {
	suite.Equal("national_id:DE123", LinkedSubject("national_id", "DE123"))
}

func (suite *OpenID4VPServiceTestSuite) TestAuthenticate_MissingConnection() {
	svc, _ := newTestService(suite.T())
	result, err := svc.Authenticate(context.Background(),
		&authncommon.OpenID4VPCredential{Subject: "sub-42", Claims: map[string]interface{}{"given_name": "Ada"}})
	suite.Nil(result)
	suite.Require().NotNil(err)
	suite.Equal(ErrorUntrustedHolderIssuer.Code, err.Code)

	_, err = svc.Authenticate(context.Background(), &authncommon.OpenID4VPCredential{})
	suite.Require().NotNil(err)
	suite.Equal(ErrorUntrustedHolderIssuer.Code, err.Code)
}

func (suite *OpenID4VPServiceTestSuite) TestAuthenticate_NoSubject() {
	svc, _ := newTestService(suite.T())
	cred := &authncommon.OpenID4VPCredential{
		ConnectionID: "issuer-1",
		Claims:       map[string]interface{}{"given_name": "Ada"},
	}
	result, err := svc.Authenticate(context.Background(), cred)
	// Nothing identifies the holder, so no user is resolved or provisioned for the presentation.
	suite.Nil(result)
	suite.Require().NotNil(err)
	suite.Equal(ErrorNoHolderIdentifier.Code, err.Code)
}

func (suite *OpenID4VPServiceTestSuite) TestAuthenticate_ConnectionErrors() {
	social := &providers.IDPDTO{ID: "social", Type: providers.IDPTypeGoogle}
	cases := map[string]struct {
		conn     *providers.IDPDTO
		svcErr   *tidcommon.ServiceError
		wantCode string
	}{
		"unknown connection": {nil, &idp.ErrorIDPNotFound, ErrorUntrustedHolderIssuer.Code},
		"other connection type": {
			social, nil, ErrorUntrustedHolderIssuer.Code,
		},
		"no connection": {nil, nil, ErrorUntrustedHolderIssuer.Code},
		"server error":  {nil, &tidcommon.InternalServerError, tidcommon.InternalServerError.Code},
	}
	for name, c := range cases {
		suite.Run(name, func() {
			svc, _ := newTestService(suite.T())
			idpSvc := idpmock.NewIDPServiceInterfaceMock(suite.T())
			idpSvc.EXPECT().GetIdentityProvider(mock.Anything, "issuer-1").Return(c.conn, c.svcErr)
			svc.idpService = idpSvc

			result, err := svc.Authenticate(context.Background(),
				&authncommon.OpenID4VPCredential{ConnectionID: "issuer-1", Subject: "national_id:1"})
			suite.Nil(result)
			suite.Require().NotNil(err)
			suite.Equal(c.wantCode, err.Code)
		})
	}
}

// A verify-only definition has no subject, and the result token carries none: nothing stands in for it.
func (suite *OpenID4VPServiceTestSuite) TestGetResult_VerifyOnlyIssuesTokenWithoutSub() {
	svc, store := newTestService(suite.T())
	svc.jwtSvc = stubResultTokenIssuer(suite.T())
	svc.issuerURL = testIssuerURL

	init, svcErr := svc.Initiate(context.Background(), testDefinitionID, false)
	suite.Require().Nil(svcErr)
	store[init.State].Status = StatusCompleted
	store[init.State].Result = &VerifiedPresentation{ConnectionID: testConnectionID, Issuer: "https://issuer.example"}

	rs, svcErr := svc.GetResult(context.Background(), init.State)
	suite.Require().Nil(svcErr)
	suite.Require().NotEmpty(rs.ResultToken)
	claims := decodeFakeToken(suite.T(), rs.ResultToken)
	suite.NotContains(claims, "sub")
	suite.NotContains(claims, "subject")
	suite.Equal("https://issuer.example", claims["credential_issuer"])
}

func (suite *OpenID4VPServiceTestSuite) TestGetResultDeletesOnCompleted() {
	svc, store := newTestService(suite.T())
	svc.jwtSvc = stubResultTokenIssuer(suite.T())
	svc.issuerURL = testIssuerURL

	init, svcErr := svc.Initiate(context.Background(), testDefinitionID, false)
	suite.Require().Nil(svcErr)
	store[init.State].Status = StatusCompleted
	store[init.State].Result = &VerifiedPresentation{Subject: "sub-1"}

	rs, svcErr := svc.GetResult(context.Background(), init.State)
	suite.Require().Nil(svcErr)
	suite.Equal(StatusCompleted, rs.Status)
	suite.NotNil(rs.Result)
	_, ok := store[init.State]
	suite.False(ok, "completed entry must be deleted by GetResult")
}

func (suite *OpenID4VPServiceTestSuite) TestGetResultDeletesOnFailed() {
	svc, store := newTestService(suite.T())

	init, svcErr := svc.Initiate(context.Background(), testDefinitionID, false)
	suite.Require().Nil(svcErr)
	store[init.State].Status = StatusFailed
	store[init.State].FailureReason = "nonce mismatch"

	rs, svcErr := svc.GetResult(context.Background(), init.State)
	suite.Require().Nil(svcErr)
	suite.Equal(StatusFailed, rs.Status)
	_, ok := store[init.State]
	suite.False(ok, "failed entry must be deleted by GetResult")
}

func testRequestConfig() requestConfig {
	return requestConfig{
		ClientID:    "x509_hash:abc123",
		ResponseURI: "https://verifier.example/openid4vp/response",
		DCQL: dcqlConfig{
			CredentialID: "pid-sd-jwt",
			VCT:          "urn:eudi:pid:de:1",
			Claims:       []string{"given_name", "family_name", "birthdate"},
		},
	}
}

func testRequestParams(t *testing.T) requestParams {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	return requestParams{
		Nonce:          "nonce-abc",
		State:          "state-xyz",
		EphemeralKey:   &key.PublicKey,
		EphemeralKeyID: "enc-key-1",
		IssuedAt:       time.Unix(1_700_000_000, 0),
	}
}

func (suite *OpenID4VPServiceTestSuite) TestBuildRequestObjectHappyPath() {
	params := testRequestParams(suite.T())
	req, err := buildRequestObject(testRequestConfig(), params)
	suite.Require().NoError(err)

	suite.Equal(ResponseTypeVPToken, req["response_type"])
	suite.Equal(ResponseModeDirectPostJWT, req["response_mode"])
	suite.Equal("x509_hash:abc123", req["client_id"])
	suite.Equal("https://verifier.example/openid4vp/response", req["response_uri"])
	suite.Equal("nonce-abc", req["nonce"])
	suite.Equal("state-xyz", req["state"])
	suite.NotContains(req, "aud") // aud is omitted when no audience is configured
	suite.Equal(int64(1_700_000_000), req["iat"])
	suite.Equal(int64(1_700_000_000)+int64(defaultRequestValidity.Seconds()), req["exp"])
	suite.NotContains(req, "verifier_info")

	_, ok := req["dcql_query"].(*dcqlQuery)
	suite.True(ok)
}

func (suite *OpenID4VPServiceTestSuite) TestBuildRequestObjectClientMetadata() {
	params := testRequestParams(suite.T())
	req, err := buildRequestObject(testRequestConfig(), params)
	suite.Require().NoError(err)

	meta := req["client_metadata"].(map[string]interface{})
	suite.Equal([]string{DefaultResponseEncValue}, meta["encrypted_response_enc_values_supported"])

	formats := meta["vp_formats_supported"].(map[string]interface{})
	suite.Contains(formats, FormatSDJWTVC)

	jwks := meta["jwks"].(map[string]interface{})
	keys := jwks["keys"].([]interface{})
	suite.Require().Len(keys, 1)
	jwk := keys[0].(map[string]interface{})
	suite.Equal("EC", jwk["kty"])
	suite.Equal("P-256", jwk["crv"])
	suite.Equal("enc", jwk["use"])
	suite.Equal("ECDH-ES", jwk["alg"])
	suite.Equal("enc-key-1", jwk["kid"])
	suite.NotEmpty(jwk["x"])
	suite.NotEmpty(jwk["y"])
}

func (suite *OpenID4VPServiceTestSuite) TestBuildRequestObjectEphemeralKeyMatchesInput() {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	suite.Require().NoError(err)
	params := requestParams{
		Nonce: "n", State: "s", EphemeralKey: &key.PublicKey, EphemeralKeyID: "k",
	}
	req, err := buildRequestObject(testRequestConfig(), params)
	suite.Require().NoError(err)

	clientMetadata := req["client_metadata"].(map[string]interface{})
	jwks := clientMetadata["jwks"].(map[string]interface{})
	jwk := jwks["keys"].([]interface{})[0].(map[string]interface{})

	// The advertised JWK coordinates must match the EC public key the wallet
	// will encrypt to.
	raw, err := key.PublicKey.Bytes()
	suite.Require().NoError(err)
	suite.Require().Len(raw, 65)
	suite.Equal(base64.RawURLEncoding.EncodeToString(raw[1:33]), jwk["x"])
	suite.Equal(base64.RawURLEncoding.EncodeToString(raw[33:]), jwk["y"])
}

func (suite *OpenID4VPServiceTestSuite) TestBuildRequestObjectVerifierInfoAndOverrides() {
	cfg := testRequestConfig()
	cfg.Audience = "https://wallet.example"
	cfg.Validity = 10 * time.Minute
	cfg.ResponseEncValues = []string{"A128GCM", "A256GCM"}
	cfg.VerifierInfo = []interface{}{map[string]interface{}{"registration": "cert"}}

	params := testRequestParams(suite.T())
	req, err := buildRequestObject(cfg, params)
	suite.Require().NoError(err)

	suite.Equal("https://wallet.example", req["aud"])
	suite.Equal(int64(1_700_000_000)+int64((10*time.Minute).Seconds()), req["exp"])
	suite.Contains(req, "verifier_info")

	meta := req["client_metadata"].(map[string]interface{})
	suite.Equal([]string{"A128GCM", "A256GCM"}, meta["encrypted_response_enc_values_supported"])
}

func (suite *OpenID4VPServiceTestSuite) TestBuildRequestObjectValidation() {
	valid := testRequestParams(suite.T())
	tests := map[string]struct {
		cfg    requestConfig
		params requestParams
	}{
		"missing client_id":    {requestConfig{ResponseURI: "https://x"}, valid},
		"missing response_uri": {requestConfig{ClientID: "x509_hash:x"}, valid},
		"missing nonce":        {testRequestConfig(), requestParams{State: "s", EphemeralKey: valid.EphemeralKey}},
		"missing ephemeral":    {testRequestConfig(), requestParams{Nonce: "n", State: "s"}},
	}
	for name, tc := range tests {
		suite.Run(name, func() {
			_, err := buildRequestObject(tc.cfg, tc.params)
			suite.ErrorIs(err, ErrPolicy)
		})
	}
}

func (suite *OpenID4VPServiceTestSuite) TestEcdsaPublicKeyToEncJWKCurves() {
	cases := []struct {
		name     string
		curve    elliptic.Curve
		expected string
	}{
		{"P-256", elliptic.P256(), "P-256"},
		{"P-384", elliptic.P384(), "P-384"},
		{"P-521", elliptic.P521(), "P-521"},
	}
	for _, c := range cases {
		suite.Run(c.name, func() {
			key, err := ecdsa.GenerateKey(c.curve, rand.Reader)
			suite.Require().NoError(err)
			jwk, err := ecdsaPublicKeyToEncJWK(&key.PublicKey, "kid-1")
			suite.Require().NoError(err)
			suite.Equal("EC", jwk["kty"])
			suite.Equal(c.expected, jwk["crv"])
			suite.Equal("kid-1", jwk["kid"])
			suite.NotEmpty(jwk["x"])
			suite.NotEmpty(jwk["y"])
		})
	}
}

func (suite *OpenID4VPServiceTestSuite) TestEcdsaPublicKeyToEncJWKOmitsEmptyKid() {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	suite.Require().NoError(err)
	jwk, err := ecdsaPublicKeyToEncJWK(&key.PublicKey, "")
	suite.Require().NoError(err)
	_, ok := jwk["kid"]
	suite.False(ok)
}

func (suite *OpenID4VPServiceTestSuite) TestEcdsaPublicKeyToEncJWKUnsupportedCurve() {
	key, err := ecdsa.GenerateKey(elliptic.P224(), rand.Reader)
	suite.Require().NoError(err)
	_, err = ecdsaPublicKeyToEncJWK(&key.PublicKey, "kid")
	suite.ErrorIs(err, ErrPolicy)
}

func (suite *OpenID4VPServiceTestSuite) TestBuildRequestObjectSerialises() {
	params := testRequestParams(suite.T())
	req, err := buildRequestObject(testRequestConfig(), params)
	suite.Require().NoError(err)

	raw, err := json.Marshal(req)
	suite.Require().NoError(err)
	suite.Contains(string(raw), `"dcql_query"`)
	suite.Contains(string(raw), `"response_mode":"direct_post.jwt"`)
}

// credentialID is the DCQL credential query id used across the package's tests
// (not a credential or secret — gosec false positive).
const credentialID = "pid-sd-jwt" //nolint:gosec // DCQL query id, not a credential

const (
	testVCT       = "urn:eudi:pid:de:1"
	testNonce     = "n-0S6_WzA2Mj"
	testIssuer    = "https://pid.bundesdruckerei.de"
	testAudience  = "x509_hash:test-verifier"
	testIssuerURL = "https://verifier.example"
)

// pidBuilder assembles valid SD-JWT PID credentials backed by a generated
// root CA and issuer certificate, for use as test fixtures.
type pidBuilder struct {
	t          *testing.T
	issuer     string
	issuerKey  *ecdsa.PrivateKey
	issuerCert *x509.Certificate
	holderKey  *ecdsa.PrivateKey
	rootCert   *x509.Certificate
	rootKey    *ecdsa.PrivateKey
}

var (
	sharedRootOnce sync.Once
	sharedRootCert *x509.Certificate
	sharedRootKey  *ecdsa.PrivateKey
)

// sharedTestRoot returns the root CA every pidBuilder's issuer chains to, which the default test definition
// trusts, since every definition verifies presentations against its trusted authorities.
func sharedTestRoot(t *testing.T) (*x509.Certificate, *ecdsa.PrivateKey) {
	t.Helper()
	sharedRootOnce.Do(func() { sharedRootCert, sharedRootKey = newTestRootCA(t) })
	return sharedRootCert, sharedRootKey
}

func newPIDBuilder(t *testing.T) *pidBuilder {
	t.Helper()
	rootCert, rootKey := sharedTestRoot(t)

	issuerKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	holderKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)

	b := &pidBuilder{
		t:         t,
		issuer:    testIssuer,
		issuerKey: issuerKey,
		holderKey: holderKey,
		rootCert:  rootCert,
		rootKey:   rootKey,
	}
	return b.reissue([]string{"pid.bundesdruckerei.de"})
}

// reissue replaces the issuer certificate with one, signed by the root, that names the DNS and URI SANs.
func (b *pidBuilder) reissue(dnsNames []string, uris ...string) *pidBuilder {
	b.t.Helper()
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(2),
		Subject:               pkix.Name{CommonName: "test-issuer"},
		DNSNames:              dnsNames,
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(10 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		SubjectKeyId:          []byte{5, 6, 7, 8},
	}
	for _, raw := range uris {
		parsed, err := url.Parse(raw)
		require.NoError(b.t, err)
		tmpl.URIs = append(tmpl.URIs, parsed)
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, b.rootCert, &b.issuerKey.PublicKey, b.rootKey)
	require.NoError(b.t, err)
	b.issuerCert, err = x509.ParseCertificate(der)
	require.NoError(b.t, err)
	return b
}

func (b *pidBuilder) trustStore() *trustAnchorStore {
	b.t.Helper()
	return newTrustAnchorStore([]*x509.Certificate{b.rootCert})
}

// build creates a valid SD-JWT PID presentation disclosing claims, with a Key
// Binding JWT signed by the holder key using the given nonce.
func (b *pidBuilder) build(nonce string, claims map[string]interface{}) string {
	b.t.Helper()
	now := time.Now()
	return b.buildWithValidity(nonce, claims, now, now.Add(time.Hour), time.Time{})
}

// buildWithValidity is build with explicit issuer iat and exp, and nbf when non-zero.
// A zero exp omits the claim. The Key Binding JWT is always fresh.
func (b *pidBuilder) buildWithValidity(
	nonce string, claims map[string]interface{}, iat, exp, nbf time.Time,
) string {
	b.t.Helper()

	raw, err := b.holderKey.PublicKey.Bytes()
	require.NoError(b.t, err)
	require.Len(b.t, raw, 65)
	cnf := map[string]interface{}{
		"kty": "EC", "crv": "P-256",
		"x": base64.RawURLEncoding.EncodeToString(raw[1:33]),
		"y": base64.RawURLEncoding.EncodeToString(raw[33:]),
	}
	var alwaysVisible map[string]interface{}
	if !nbf.IsZero() {
		alwaysVisible = map[string]interface{}{"nbf": nbf.Unix()}
	}

	combined, _, err := sdjwt.Issue(sdjwt.IssueParams{
		Header: map[string]interface{}{
			"alg": "ES256", "typ": "dc+sd-jwt",
			"x5c": []string{base64.StdEncoding.EncodeToString(b.issuerCert.Raw)},
		},
		Issuer:          b.issuer,
		VCT:             testVCT,
		IssuedAt:        iat,
		ExpiresAt:       exp,
		SelectiveClaims: claims,
		AlwaysVisible:   alwaysVisible,
		ConfirmationJWK: cnf,
	}, func(signingInput string) ([]byte, error) {
		h := sha256.Sum256([]byte(signingInput))
		r, s, signErr := ecdsa.Sign(rand.Reader, b.issuerKey, h[:])
		if signErr != nil {
			return nil, signErr
		}
		sig := make([]byte, 64)
		r.FillBytes(sig[:32])
		s.FillBytes(sig[32:])
		return sig, nil
	})
	require.NoError(b.t, err)

	sdHash := sha256.Sum256([]byte(combined))
	kbHeader, _ := json.Marshal(map[string]interface{}{"alg": "ES256", "typ": "kb+jwt"})
	kbPayload, _ := json.Marshal(map[string]interface{}{
		"aud":     testAudience,
		"nonce":   nonce,
		"iat":     time.Now().Unix(),
		"sd_hash": base64.RawURLEncoding.EncodeToString(sdHash[:]),
	})
	kbInput := base64.RawURLEncoding.EncodeToString(kbHeader) + "." +
		base64.RawURLEncoding.EncodeToString(kbPayload)
	h := sha256.Sum256([]byte(kbInput))
	r, s, err := ecdsa.Sign(rand.Reader, b.holderKey, h[:])
	require.NoError(b.t, err)
	kbSig := make([]byte, 64)
	r.FillBytes(kbSig[:32])
	s.FillBytes(kbSig[32:])

	return combined + kbInput + "." + base64.RawURLEncoding.EncodeToString(kbSig)
}

// testVerifier wraps the verification path for use in table-driven tests.
type testVerifier struct {
	issuers []issuerTrust
	policy  policy
}

func newTestVerifier(t *testing.T, b *pidBuilder, p policy) *testVerifier {
	t.Helper()
	return &testVerifier{
		issuers: []issuerTrust{{connectionID: testConnectionID, issuer: testIssuer, store: b.trustStore()}},
		policy:  p,
	}
}

func (v *testVerifier) verifyResponse(body []byte, credID, nonce string) (*VerifiedPresentation, error) {
	resp, err := parseAuthorizationResponse(body)
	if err != nil {
		return nil, err
	}
	presentations, err := resp.presentationsFor(credID)
	if err != nil {
		return nil, err
	}
	if len(presentations) == 0 {
		return nil, fmt.Errorf("no presentations found for %q", credID)
	}
	cred, err := verifySDJWTPresentation(
		presentations[0], v.issuers, v.policy.Audience, nonce,
		v.policy.Leeway, v.policy.KeyBindingMaxAge,
		v.policy.EnforceKeyBinding)
	if err != nil {
		return nil, err
	}
	return finalizePresentation(cred, v.policy)
}

func defaultPolicy() policy {
	return policy{
		ExpectedVCT:       testVCT,
		Audience:          testAudience,
		RequestedClaims:   []string{"given_name", "family_name", "birthdate"},
		MandatoryClaims:   []string{"given_name", "family_name"},
		EnforceKeyBinding: true,
	}
}

// responseBody wraps a presentation in a DCQL OpenID4VP authorization response.
func responseBody(t *testing.T, presentation, state string) []byte {
	t.Helper()
	body, err := json.Marshal(map[string]interface{}{
		"state":    state,
		"vp_token": map[string]interface{}{credentialID: []string{presentation}},
	})
	require.NoError(t, err)
	return body
}

func (suite *OpenID4VPServiceTestSuite) TestParseAuthorizationResponse_ArrayAndStringForms() {
	arrayForm := []byte(`{"state":"st","vp_token":{"pid-sd-jwt":["pres-a"]}}`)
	resp, err := parseAuthorizationResponse(arrayForm)
	suite.Require().NoError(err)
	suite.Equal("st", resp.State)
	suite.Equal([]string{"pres-a"}, resp.Presentations[credentialID])

	stringForm := []byte(`{"vp_token":{"pid-sd-jwt":"pres-b"}}`)
	resp, err = parseAuthorizationResponse(stringForm)
	suite.Require().NoError(err)
	suite.Equal([]string{"pres-b"}, resp.Presentations[credentialID])
}

func (suite *OpenID4VPServiceTestSuite) TestParseAuthorizationResponse_Errors() {
	cases := map[string][]byte{
		"not json":         []byte(`{not-json`),
		"missing vp_token": []byte(`{"state":"st"}`),
		"bad presentation": []byte(`{"vp_token":{"pid-sd-jwt":123}}`),
		"vp_token number":  []byte(`{"vp_token":123}`),
	}
	for name, body := range cases {
		suite.Run(name, func() {
			_, err := parseAuthorizationResponse(body)
			suite.ErrorIs(err, ErrInvalidResponse)
		})
	}
}

// A Presentation Exchange response carries a single, un-keyed presentation
// string; it is parsed and resolvable for the requested credential id.
func (suite *OpenID4VPServiceTestSuite) TestParseAuthorizationResponse_RejectsNonDCQL() {
	// A non-keyed vp_token (a bare presentation string, as the removed DIF
	// Presentation Exchange format used) is rejected: OpenID4VP 1.0 requires a
	// DCQL object keyed by credential id.
	_, err := parseAuthorizationResponse([]byte(`{"state":"st","vp_token":"sd-jwt~disc~kb~"}`))
	suite.Require().Error(err)
	suite.ErrorIs(err, ErrInvalidResponse)
}

func (suite *OpenID4VPServiceTestSuite) TestPresentationLookup() {
	resp := &authorizationResponse{Presentations: map[string][]string{
		credentialID: {"only-one"},
		"ambiguous":  {"a", "b"},
		"empty":      {},
	}}

	got, err := resp.presentationsFor(credentialID)
	suite.Require().NoError(err)
	suite.Equal([]string{"only-one"}, got)

	// Multiple matching credentials are returned as-is; the verifier tries each.
	multi, err := resp.presentationsFor("ambiguous")
	suite.Require().NoError(err)
	suite.Equal([]string{"a", "b"}, multi)

	_, err = resp.presentationsFor("missing")
	suite.ErrorIs(err, ErrInvalidResponse)

	_, err = resp.presentationsFor("empty")
	suite.ErrorIs(err, ErrInvalidResponse)
}

func (suite *OpenID4VPServiceTestSuite) TestVerifyResponse_HappyPath() {
	b := newPIDBuilder(suite.T())
	v := newTestVerifier(suite.T(), b, defaultPolicy())
	presentation := b.build(testNonce, map[string]interface{}{
		"given_name":  "Erika",
		"family_name": "Mustermann",
		"birthdate":   "1984-01-26",
	})
	body := responseBody(suite.T(), presentation, "state-123")

	pid, err := v.verifyResponse(body, credentialID, testNonce)
	suite.Require().NoError(err)
	suite.Equal("Erika", pid.Claims["given_name"])
	suite.Equal(testConnectionID, pid.ConnectionID)
	suite.Equal(testIssuer, pid.Issuer)
}

func (suite *OpenID4VPServiceTestSuite) TestVerifyResponse_PropagatesVerificationFailure() {
	b := newPIDBuilder(suite.T())
	v := newTestVerifier(suite.T(), b, defaultPolicy())
	presentation := b.build("issued-nonce", map[string]interface{}{"given_name": "Erika", "family_name": "M"})
	body := responseBody(suite.T(), presentation, "state-123")

	_, err := v.verifyResponse(body, credentialID, "expected-nonce")
	suite.ErrorIs(err, ErrInvalidPresentation)
}

func (suite *OpenID4VPServiceTestSuite) TestVerifyResponse_MissingCredential() {
	b := newPIDBuilder(suite.T())
	v := newTestVerifier(suite.T(), b, defaultPolicy())
	presentation := b.build(testNonce, map[string]interface{}{"given_name": "Erika", "family_name": "M"})
	body := responseBody(suite.T(), presentation, "state-123")

	_, err := v.verifyResponse(body, "other-credential", testNonce)
	suite.ErrorIs(err, ErrInvalidResponse)
}

// A credential whose iss is not the connection's credential issuer is refused, even under a trusted
// certificate: one trusted issuer could otherwise assert another's iss.
func (suite *OpenID4VPServiceTestSuite) TestVerifyResponse_IssuerNotTheConnectionsIsRefused() {
	b := newPIDBuilder(suite.T())
	b.issuer = "https://other-issuer.example"
	claims := map[string]interface{}{"given_name": "Erika", "family_name": "M"}

	v := newTestVerifier(suite.T(), b, defaultPolicy())
	_, err := v.verifyResponse(
		responseBody(suite.T(), b.build(testNonce, claims), "state-123"), credentialID, testNonce)
	suite.ErrorIs(err, ErrUntrustedIssuer)
}

func (suite *OpenID4VPServiceTestSuite) TestVerifyResponse_IssuerNotInCertificateIsRefused() {
	b := newPIDBuilder(suite.T())
	b.issuer = "https://other-issuer.example"
	claims := map[string]interface{}{"given_name": "Erika", "family_name": "M"}

	// The connection names the issuer the credential claims, but the certificate does not carry it.
	v := newTestVerifier(suite.T(), b, defaultPolicy())
	v.issuers[0].issuer = b.issuer
	_, err := v.verifyResponse(
		responseBody(suite.T(), b.build(testNonce, claims), "state-123"), credentialID, testNonce)
	suite.ErrorIs(err, ErrUntrustedIssuer)
}

func (suite *OpenID4VPServiceTestSuite) TestVerifyResponse_WildcardSANIsRefused() {
	b := newPIDBuilder(suite.T()).reissue([]string{"*.bundesdruckerei.de"})
	b.issuer = "https://*.bundesdruckerei.de"
	claims := map[string]interface{}{"given_name": "Erika", "family_name": "M"}

	v := newTestVerifier(suite.T(), b, defaultPolicy())
	v.issuers[0].issuer = b.issuer
	_, err := v.verifyResponse(
		responseBody(suite.T(), b.build(testNonce, claims), "state-123"), credentialID, testNonce)
	suite.ErrorIs(err, ErrUntrustedIssuer)
}

func (suite *OpenID4VPServiceTestSuite) TestVerifyResponse_URISANIssuerIsAccepted() {
	b := newPIDBuilder(suite.T()).reissue(nil, "https://issuer.example/tenant-a")
	b.issuer = "https://issuer.example/tenant-a"
	claims := map[string]interface{}{"given_name": "Erika", "family_name": "M"}

	v := newTestVerifier(suite.T(), b, defaultPolicy())
	v.issuers[0].issuer = b.issuer
	pid, err := v.verifyResponse(
		responseBody(suite.T(), b.build(testNonce, claims), "state-123"), credentialID, testNonce)
	suite.Require().NoError(err)
	suite.Equal("https://issuer.example/tenant-a", pid.Issuer)
}

// An iss that is present but not a non-empty string is malformed and refused, not treated as absent.
func (suite *OpenID4VPServiceTestSuite) TestVerifySDJWTPresentation_MalformedIssIsRefused() {
	b := newPIDBuilder(suite.T())
	claims := map[string]interface{}{"given_name": "Erika", "family_name": "M"}
	parts := strings.Split(b.build(testNonce, claims), "~")
	jwtParts := strings.Split(parts[0], ".")
	payload, err := base64.RawURLEncoding.DecodeString(jwtParts[1])
	suite.Require().NoError(err)

	resign := func(iss interface{}) string {
		var decoded map[string]interface{}
		suite.Require().NoError(json.Unmarshal(payload, &decoded))
		decoded["iss"] = iss
		raw, err := json.Marshal(decoded)
		suite.Require().NoError(err)
		input := jwtParts[0] + "." + base64.RawURLEncoding.EncodeToString(raw)
		h := sha256.Sum256([]byte(input))
		r, sv, err := ecdsa.Sign(rand.Reader, b.issuerKey, h[:])
		suite.Require().NoError(err)
		sig := make([]byte, 64)
		r.FillBytes(sig[:32])
		sv.FillBytes(sig[32:])
		return input + "." + base64.RawURLEncoding.EncodeToString(sig) +
			"~" + strings.Join(parts[1:len(parts)-1], "~") + "~"
	}

	for name, iss := range map[string]interface{}{
		"number": 42, "object": map[string]interface{}{"x": 1}, "empty string": "",
	} {
		suite.Run(name, func() {
			_, err := verifySDJWTPresentation(resign(iss), []issuerTrust{{
				connectionID: testConnectionID, issuer: testIssuer, store: b.trustStore(),
			}}, testAudience, testNonce, 0, 0, false)
			suite.ErrorIs(err, ErrInvalidPresentation)
			suite.ErrorContains(err, "iss must be a non-empty string")
		})
	}
}

// SD-JWT VC makes iss optional: a credential without one matches the connection whose credential issuer its
// leaf certificate names.
func (suite *OpenID4VPServiceTestSuite) TestMatchIssuer_MissingIss() {
	const otherIssuer = "https://other.example"
	const tenantIssuer = "https://issuer.example/tenant-a"
	cases := []struct {
		name      string
		dnsNames  []string
		uris      []string
		issuers   []string
		wantMatch string
	}{
		{name: "URI SAN", uris: []string{tenantIssuer},
			issuers: []string{otherIssuer, tenantIssuer}, wantMatch: tenantIssuer},
		{name: "DNS SAN origin", dnsNames: []string{"pid.bundesdruckerei.de"},
			issuers: []string{otherIssuer, testIssuer}, wantMatch: testIssuer},
		{name: "no connection named", dnsNames: []string{"pid.bundesdruckerei.de"},
			issuers: []string{otherIssuer}},
		{name: "two connections named", dnsNames: []string{"pid.bundesdruckerei.de"}, uris: []string{otherIssuer},
			issuers: []string{otherIssuer, testIssuer}},
	}
	for _, c := range cases {
		suite.Run(c.name, func() {
			b := newPIDBuilder(suite.T()).reissue(c.dnsNames, c.uris...)
			chain := []*x509.Certificate{b.issuerCert}
			issuers := make([]issuerTrust, 0, len(c.issuers))
			for i, iss := range c.issuers {
				issuers = append(issuers, issuerTrust{
					connectionID: fmt.Sprintf("conn-%d", i), issuer: iss, store: b.trustStore()})
			}

			matched, leaf, err := matchIssuer(issuers, chain, "")
			if c.wantMatch == "" {
				suite.ErrorIs(err, ErrUntrustedIssuer)
				suite.Nil(matched)
				return
			}
			suite.Require().NoError(err)
			suite.Equal(c.wantMatch, matched.issuer)
			suite.Equal(b.issuerCert, leaf)
		})
	}
}

func (suite *OpenID4VPServiceTestSuite) TestMatchIssuer_NoIssuers() {
	b := newPIDBuilder(suite.T())
	matched, leaf, err := matchIssuer(nil, []*x509.Certificate{b.issuerCert}, testIssuer)
	suite.Nil(matched)
	suite.Nil(leaf)
	suite.ErrorIs(err, ErrUntrustedIssuer)
}

// Each issuer connection verifies against its own certificates only.
func (suite *OpenID4VPServiceTestSuite) TestVerifyResponse_ChainIsVerifiedPerIssuer() {
	b := newPIDBuilder(suite.T())
	claims := map[string]interface{}{"given_name": "Erika", "family_name": "M"}
	otherRoot, _ := newTestRootCA(suite.T())
	other := newTrustAnchorStore([]*x509.Certificate{otherRoot})

	v := newTestVerifier(suite.T(), b, defaultPolicy())
	v.issuers[0].store = other
	_, err := v.verifyResponse(
		responseBody(suite.T(), b.build(testNonce, claims), "state-123"), credentialID, testNonce)
	suite.ErrorIs(err, ErrUntrustedIssuer)

	// Another connection trusting the right root but naming another issuer does not vouch for it either.
	v.issuers = append(v.issuers, issuerTrust{connectionID: "issuer-2", issuer: "https://other.example",
		store: b.trustStore()})
	_, err = v.verifyResponse(
		responseBody(suite.T(), b.build(testNonce, claims), "state-123"), credentialID, testNonce)
	suite.ErrorIs(err, ErrUntrustedIssuer)
}

// Connections sharing a CA are told apart by the issuer they name, and exactly one must match.
func (suite *OpenID4VPServiceTestSuite) TestVerifyResponse_ExactlyOneConnectionMatches() {
	b := newPIDBuilder(suite.T())
	claims := map[string]interface{}{"given_name": "Erika", "family_name": "M"}
	build := func() []byte {
		return responseBody(suite.T(), b.build(testNonce, claims), "state-123")
	}

	suite.Run("distinct issuers on a shared CA", func() {
		v := newTestVerifier(suite.T(), b, defaultPolicy())
		v.issuers = []issuerTrust{
			{connectionID: "issuer-2", issuer: "https://other.example", store: b.trustStore()},
			v.issuers[0],
		}
		pid, err := v.verifyResponse(build(), credentialID, testNonce)
		suite.Require().NoError(err)
		suite.Equal(testConnectionID, pid.ConnectionID)
	})

	suite.Run("same issuer on a shared CA is ambiguous", func() {
		v := newTestVerifier(suite.T(), b, defaultPolicy())
		v.issuers = append(v.issuers,
			issuerTrust{connectionID: "issuer-2", issuer: testIssuer, store: b.trustStore()})
		_, err := v.verifyResponse(build(), credentialID, testNonce)
		suite.ErrorIs(err, ErrUntrustedIssuer)
	})

	suite.Run("no connection", func() {
		v := newTestVerifier(suite.T(), b, defaultPolicy())
		v.issuers = nil
		_, err := v.verifyResponse(build(), credentialID, testNonce)
		suite.ErrorIs(err, ErrUntrustedIssuer)
	})
}

func (suite *OpenID4VPServiceTestSuite) TestDtoToDefinitionTrustedAuthorityKeyIDUnion() {
	rootA := caCertWithSKI(suite.T(), []byte{0xaa, 0x01})
	rootB := caCertWithSKI(suite.T(), []byte{0xbb, 0x02})
	noSKI := certWithoutSKI(suite.T())
	skiA := base64.RawURLEncoding.EncodeToString(rootA.SubjectKeyId)
	skiB := base64.RawURLEncoding.EncodeToString(rootB.SubjectKeyId)
	dto := presentation.PresentationDefinitionDTO{
		Handle: "h", VCT: testVCT, MandatoryClaims: []string{"given_name"}, TrustedIssuers: []string{"a", "b"},
	}
	resolve := func(conns ...*providers.IDPDTO) *presentation.ResolvedIssuers {
		return &presentation.ResolvedIssuers{Issuers: conns, Complete: len(conns) == len(dto.TrustedIssuers)}
	}

	suite.Run("deduplicated union across issuers", func() {
		def, err := dtoToDefinition(dto, resolve(
			newTestConnection(suite.T(), "a", "https://a.example", "sub", rootA, rootB),
			newTestConnection(suite.T(), "b", "https://b.example", "sub", rootB)), newIssuerTrust, testAudience, true)
		suite.Require().NoError(err)
		suite.Equal([]string{skiA, skiB}, def.DCQL.TrustedAuthorityKeyIDs)
		suite.True(def.complete)
		suite.Len(def.issuers, 2)
	})

	suite.Run("none when any anchor has no SubjectKeyId", func() {
		def, err := dtoToDefinition(dto, resolve(
			newTestConnection(suite.T(), "a", "https://a.example", "sub", rootA),
			newTestConnection(suite.T(), "b", "https://b.example", "sub", noSKI)), newIssuerTrust, testAudience, true)
		suite.Require().NoError(err)
		suite.Empty(def.DCQL.TrustedAuthorityKeyIDs)
	})

	suite.Run("incomplete when an issuer did not resolve", func() {
		def, err := dtoToDefinition(dto, resolve(
			newTestConnection(suite.T(), "a", "https://a.example", "sub", rootA)), newIssuerTrust, testAudience, true)
		suite.Require().NoError(err)
		suite.False(def.complete)
	})

	suite.Run("sign-in comes from the resolved issuers", func() {
		def, err := dtoToDefinition(dto, &presentation.ResolvedIssuers{
			Issuers:   []*providers.IDPDTO{newTestConnection(suite.T(), "a", "https://a.example", "sub", rootA)},
			CanSignIn: true, SubjectClaim: "given_name",
		}, newIssuerTrust, testAudience, true)
		suite.Require().NoError(err)
		suite.True(def.canSignIn)
		suite.Equal("given_name", def.subjectClaim)
	})

	suite.Run("corrupt certificate", func() {
		conn := newTestConnection(suite.T(), "a", "https://a.example", "sub", rootA)
		conn = withProperty(conn, mustProperty(suite.T(), idp.PropTrustedCertificates, "{"))
		_, err := dtoToDefinition(dto, resolve(conn), newIssuerTrust, testAudience, true)
		suite.Error(err)
	})
}

func mustProperty(t *testing.T, name, value string) cmodels.Property {
	t.Helper()
	prop, err := cmodels.NewProperty(name, value, false)
	require.NoError(t, err)
	return *prop
}

func (suite *OpenID4VPServiceTestSuite) TestIssuerMatchesCertificate() {
	uri, err := url.Parse("https://issuer.example/tenant-a")
	suite.Require().NoError(err)
	leaf := &x509.Certificate{DNSNames: []string{"pid.example", "*.wild.example"}, URIs: []*url.URL{uri}}
	portURI, err := url.Parse("https://h:8090/")
	suite.Require().NoError(err)
	slashLeaf := &x509.Certificate{URIs: []*url.URL{portURI}}
	bareURI, err := url.Parse("https://h:8090")
	suite.Require().NoError(err)
	bareLeaf := &x509.Certificate{URIs: []*url.URL{bareURI}}
	pathURI, err := url.Parse("https://h:8090/a")
	suite.Require().NoError(err)
	pathLeaf := &x509.Certificate{URIs: []*url.URL{pathURI}}

	cases := map[string]struct {
		iss  string
		want bool
	}{
		"https origin matches DNS SAN":     {"https://pid.example", true},
		"DNS SAN match ignores case":       {"https://PID.example", true},
		"path under DNS SAN host":          {"https://pid.example/tenant-a", false},
		"trailing slash under DNS SAN":     {"https://pid.example/", false},
		"port on DNS SAN host":             {"https://pid.example:8443", false},
		"query on DNS SAN origin":          {"https://pid.example?tenant=a", false},
		"wildcard SAN as written":          {"https://*.wild.example", false},
		"host under wildcard SAN":          {"https://a.wild.example", false},
		"iss equals URI SAN":               {"https://issuer.example/tenant-a", true},
		"iss under URI SAN host only":      {"https://issuer.example/tenant-b", false},
		"host not in SANs":                 {"https://other.example", false},
		"http scheme not matched to DNS":   {"http://pid.example", false},
		"non-URL issuer":                   {"pid.example", false},
		"subdomain of DNS SAN not matched": {"https://sub.pid.example", false},
	}
	for name, c := range cases {
		suite.Run(name, func() {
			suite.Equal(c.want, issuerMatchesCertificate(c.iss, leaf))
		})
	}

	suite.Run("issuer without slash, URI SAN with slash", func() {
		suite.True(issuerMatchesCertificate("https://h:8090", slashLeaf))
	})
	suite.Run("issuer with slash, URI SAN without slash", func() {
		suite.True(issuerMatchesCertificate("https://h:8090/", bareLeaf))
	})
	suite.Run("URI SAN path differs from issuer", func() {
		suite.False(issuerMatchesCertificate("https://h:8090/b", pathLeaf))
		suite.False(issuerMatchesCertificate("https://h:8090", pathLeaf))
		suite.False(issuerMatchesCertificate("https://h:8090/a", slashLeaf))
	})
}

// policyWithValues returns the default policy with claim value constraints added.
func policyWithValues(cv map[string][]string) policy {
	p := defaultPolicy()
	p.ClaimValues = cv
	return p
}

// A disclosed claim whose value is in the allowed set passes; one outside it is
// rejected; an undisclosed constrained (optional) claim is not enforced.
func (suite *OpenID4VPServiceTestSuite) TestVerifyResponse_ClaimValueConstraint() {
	b := newPIDBuilder(suite.T())
	build := func() string {
		return b.build(testNonce, map[string]interface{}{
			"given_name": "Erika", "family_name": "Mustermann", "birthdate": "1984-01-26",
		})
	}

	suite.Run("allowed value passes", func() {
		v := newTestVerifier(suite.T(), b, policyWithValues(map[string][]string{"given_name": {"Erika", "Max"}}))
		_, err := v.verifyResponse(responseBody(suite.T(), build(), "s"), credentialID, testNonce)
		suite.Require().NoError(err)
	})

	suite.Run("disallowed value rejected", func() {
		v := newTestVerifier(suite.T(), b, policyWithValues(map[string][]string{"given_name": {"Max"}}))
		_, err := v.verifyResponse(responseBody(suite.T(), build(), "s"), credentialID, testNonce)
		suite.ErrorIs(err, ErrClaimValueNotAllowed)
	})

	suite.Run("undisclosed constrained claim ignored", func() {
		v := newTestVerifier(suite.T(), b, policyWithValues(map[string][]string{"nationality": {"DE"}}))
		_, err := v.verifyResponse(responseBody(suite.T(), build(), "s"), credentialID, testNonce)
		suite.Require().NoError(err)
	})
}

// stubResultTokenIssuer returns a mock JWT service that emits an unsigned JWT, so
// API tests can decode and assert on the payload without standing up a real signer.
// Like the real service, it sets iss, and sets sub only when one is given.
func stubResultTokenIssuer(t *testing.T) *jwtmock.JWTServiceInterfaceMock {
	t.Helper()
	jwtSvc := jwtmock.NewJWTServiceInterfaceMock(t)
	jwtSvc.EXPECT().GenerateJWT(mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, sub string, iss string, _ int64,
			claims map[string]interface{}, _ string, _ string) (string, int64, *tidcommon.ServiceError) {
			body := map[string]interface{}{"iss": iss}
			if sub != "" {
				body["sub"] = sub
			}
			for k, v := range claims {
				body[k] = v
			}
			payload, _ := json.Marshal(body)
			header, _ := json.Marshal(map[string]string{"alg": "none", "typ": "JWT"})
			token := base64.RawURLEncoding.EncodeToString(header) + "." +
				base64.RawURLEncoding.EncodeToString(payload) + "."
			return token, 0, nil
		}).Maybe()
	return jwtSvc
}

// failingResultTokenIssuer returns a mock JWT service whose GenerateJWT always fails.
func failingResultTokenIssuer(t *testing.T) *jwtmock.JWTServiceInterfaceMock {
	t.Helper()
	jwtSvc := jwtmock.NewJWTServiceInterfaceMock(t)
	jwtSvc.EXPECT().GenerateJWT(mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).
		Return("", int64(0), &tidcommon.InternalServerError).Maybe()
	return jwtSvc
}

// decodeFakeToken decodes the payload of a token produced by stubResultTokenIssuer.
func decodeFakeToken(t *testing.T, token string) map[string]interface{} {
	t.Helper()
	parts := strings.Split(token, ".")
	require.Len(t, parts, 3)
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	require.NoError(t, err)
	var claims map[string]interface{}
	require.NoError(t, json.Unmarshal(payload, &claims))
	return claims
}

func (suite *OpenID4VPServiceTestSuite) TestGetStatusUnknownTxn() {
	svc, _ := newTestService(suite.T())

	ts, svcErr := svc.GetResult(context.Background(), "no-such-txn")
	suite.Nil(ts)
	suite.NotNil(svcErr)
}

func (suite *OpenID4VPServiceTestSuite) TestGetStatusPending() {
	svc, _ := newTestService(suite.T())

	init, svcErr := svc.Initiate(context.Background(), testDefinitionID, false)
	suite.Require().Nil(svcErr)

	ts, svcErr := svc.GetResult(context.Background(), init.State)
	suite.Require().Nil(svcErr)
	suite.Equal(StatusPending, ts.Status)
	suite.Empty(ts.ResultToken)
}

func (suite *OpenID4VPServiceTestSuite) TestGetStatusFailed() {
	svc, store := newTestService(suite.T())

	init, svcErr := svc.Initiate(context.Background(), testDefinitionID, false)
	suite.Require().Nil(svcErr)

	store[init.State].Status = StatusFailed
	store[init.State].FailureReason = "untrusted_issuer"

	ts, svcErr := svc.GetResult(context.Background(), init.State)
	suite.Require().Nil(svcErr)
	suite.Equal(StatusFailed, ts.Status)
	suite.Equal("untrusted_issuer", ts.FailureReason)
}

func (suite *OpenID4VPServiceTestSuite) TestGetStatusExpired() {
	svc, store := newTestService(suite.T())

	init, svcErr := svc.Initiate(context.Background(), testDefinitionID, false)
	suite.Require().Nil(svcErr)

	store[init.State].ExpiresAt = time.Now().Add(-time.Minute)

	ts, svcErr := svc.GetResult(context.Background(), init.State)
	suite.Require().Nil(svcErr)
	suite.Equal(StatusExpired, ts.Status)
}

func (suite *OpenID4VPServiceTestSuite) TestGetStatusCompletedWithIssuer() {
	t := suite.T()
	svc, store := newTestService(t)
	svc.jwtSvc = stubResultTokenIssuer(t)
	svc.issuerURL = testIssuerURL

	init, svcErr := svc.Initiate(context.Background(), testDefinitionID, false)
	suite.Require().Nil(svcErr)

	store[init.State].Status = StatusCompleted
	store[init.State].Result = &VerifiedPresentation{
		ConnectionID: testConnectionID,
		Issuer:       "https://issuer.example",
		Subject:      "sub",
		Claims:       map[string]interface{}{"given_name": "Erika"},
	}

	ts, svcErr := svc.GetResult(context.Background(), init.State)
	suite.Require().Nil(svcErr)
	suite.Equal(StatusCompleted, ts.Status)
	suite.NotEmpty(ts.ResultToken)

	claims := decodeFakeToken(t, ts.ResultToken)
	suite.Equal(testIssuerURL, claims["iss"])
	suite.Equal("sub", claims["sub"])
	suite.Equal("sub", claims["subject"])
	suite.Equal("https://issuer.example", claims["credential_issuer"])
	suite.Equal(testIssuerURL, claims["aud"])
	suite.Equal(init.State, claims["jti"])
	suite.Equal(init.State, claims["txn"])
}

func (suite *OpenID4VPServiceTestSuite) TestGetStatusCompletedNoIssuer() {
	svc, store := newTestService(suite.T())

	init, svcErr := svc.Initiate(context.Background(), testDefinitionID, false)
	suite.Require().Nil(svcErr)

	store[init.State].Status = StatusCompleted
	store[init.State].Result = &VerifiedPresentation{Subject: "sub"}

	ts, svcErr := svc.GetResult(context.Background(), init.State)
	suite.Nil(ts)
	suite.NotNil(svcErr)
}

func (suite *OpenID4VPServiceTestSuite) TestGetStatusCompletedIssuerError() {
	t := suite.T()
	svc, store := newTestService(t)
	svc.jwtSvc = failingResultTokenIssuer(t)
	svc.issuerURL = testIssuerURL

	init, svcErr := svc.Initiate(context.Background(), testDefinitionID, false)
	suite.Require().Nil(svcErr)

	store[init.State].Status = StatusCompleted
	store[init.State].Result = &VerifiedPresentation{Subject: "sub"}

	ts, svcErr := svc.GetResult(context.Background(), init.State)
	suite.Nil(ts)
	suite.NotNil(svcErr)
}

func (suite *OpenID4VPServiceTestSuite) TestGetStatusUnknownStatusValue() {
	svc, store := newTestService(suite.T())

	init, svcErr := svc.Initiate(context.Background(), testDefinitionID, false)
	suite.Require().Nil(svcErr)

	store[init.State].Status = Status("BOGUS")

	// GetResult passes unknown status values through without erroring.
	ts, svcErr := svc.GetResult(context.Background(), init.State)
	suite.Nil(svcErr)
	suite.Equal(Status("BOGUS"), ts.Status)
}

// newTestRootCA generates a self-signed root CA certificate and returns the cert and key.
func newTestRootCA(t *testing.T) (*x509.Certificate, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test-root"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(10 * time.Hour),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		SubjectKeyId:          []byte{1, 2, 3, 4},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	cert, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	return cert, key
}

// certWithoutSKI mints a self-signed certificate that is no CA, so it carries no SubjectKeyId.
func certWithoutSKI(t *testing.T) *x509.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(3),
		Subject:      pkix.Name{CommonName: "no-ski"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(10 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	cert, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	require.Empty(t, cert.SubjectKeyId)
	return cert
}
