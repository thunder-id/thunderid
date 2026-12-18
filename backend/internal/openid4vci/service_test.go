// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vci

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/asn1"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/oauth/oauth2/preauthcode"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/tokenservice"
	"github.com/thunder-id/thunderid/internal/runtimestore/inmemory"
	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/cryptolib"
	"github.com/thunder-id/thunderid/internal/system/kmprovider/defaultkm"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
	"github.com/thunder-id/thunderid/internal/vc/credential"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/actorprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/crypto/cryptomock"
	"github.com/thunder-id/thunderid/tests/mocks/oauth/oauth2/tokenservicemock"
	"github.com/thunder-id/thunderid/tests/mocks/sysauthzmock"
	"github.com/thunder-id/thunderid/tests/mocks/usermock"
	"github.com/thunder-id/thunderid/tests/mocks/vc/credentialmock"
)

type ServiceTestSuite struct {
	suite.Suite
}

func TestServiceTestSuite(t *testing.T) {
	suite.Run(t, new(ServiceTestSuite))
}

func (s *ServiceTestSuite) TestNewOpenID4VCIService() {
	provider := cryptomock.NewRuntimeCryptoProviderMock(s.T())
	store := newOpenID4VCIStoreInterfaceMock(s.T())
	tokenVal := tokenservicemock.NewTokenValidatorInterfaceMock(s.T())
	userSvc := usermock.NewUserServiceInterfaceMock(s.T())
	creds := credentialmock.NewCredentialConfigurationServiceInterfaceMock(s.T())
	apps := actorprovidermock.NewActorProviderMock(s.T())
	authz := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(s.T())

	s.Run("Success", func() {
		svc, err := newOpenID4VCIService(
			serviceConfig{CredentialIssuer: testIssuer},
			provider, providers.KeyRef{}, "ES256", "", nil,
			store, tokenVal, userSvc, creds, apps, authz, nil, nil)
		s.Require().NoError(err)
		s.Require().NotNil(svc)
	})

	s.Run("MissingDependency", func() {
		svc, err := newOpenID4VCIService(
			serviceConfig{CredentialIssuer: testIssuer},
			nil, providers.KeyRef{}, "ES256", "", nil,
			store, tokenVal, userSvc, creds, apps, authz, nil, nil)
		s.ErrorIs(err, ErrPolicy)
		s.Nil(svc)
	})

	s.Run("MissingApplicationResolver", func() {
		svc, err := newOpenID4VCIService(
			serviceConfig{CredentialIssuer: testIssuer},
			provider, providers.KeyRef{}, "ES256", "", nil,
			store, tokenVal, userSvc, creds, nil, authz, nil, nil)
		s.ErrorIs(err, ErrPolicy)
		s.Nil(svc)
	})

	s.Run("MissingCredentialIssuer", func() {
		svc, err := newOpenID4VCIService(
			serviceConfig{},
			provider, providers.KeyRef{}, "ES256", "", nil,
			store, tokenVal, userSvc, creds, apps, authz, nil, nil)
		s.ErrorIs(err, ErrPolicy)
		s.Nil(svc)
	})
}

func (s *ServiceTestSuite) TestGetMetadata() {
	s.Run("Success", func() {
		creds := credentialmock.NewCredentialConfigurationServiceInterfaceMock(s.T())
		creds.EXPECT().ListCredentialConfigurations(inRuntimeContext).
			Return([]credential.CredentialConfigurationDTO{{Handle: "h", VCT: "v"}}, nil)
		svc := &openid4vciService{cfg: serviceConfig{CredentialIssuer: testIssuer, BaseURL: "https://i"}, creds: creds}

		md := svc.GetMetadata(context.Background())
		s.Equal(testIssuer, md["credential_issuer"])
		configs := md["credential_configurations_supported"].(map[string]interface{})
		s.Contains(configs, "h")
	})

	s.Run("ListError", func() {
		creds := credentialmock.NewCredentialConfigurationServiceInterfaceMock(s.T())
		creds.EXPECT().ListCredentialConfigurations(inRuntimeContext).
			Return(nil, &tidcommon.ServiceError{Code: "boom"})
		svc := &openid4vciService{cfg: serviceConfig{CredentialIssuer: testIssuer, BaseURL: "https://i"}, creds: creds}

		md := svc.GetMetadata(context.Background())
		s.Equal(testIssuer, md["credential_issuer"])
	})
}

func (s *ServiceTestSuite) TestGenerateNonce() {
	s.Run("Success", func() {
		store := newStatefulStore(s.T())
		svc := &openid4vciService{cfg: serviceConfig{NonceTTL: time.Minute}, store: store}
		nonce, err := svc.GenerateNonce(context.Background())
		s.Require().NoError(err)
		s.NotEmpty(nonce)
		rec, ok := store.GetNonce(context.Background(), nonce)
		s.True(ok)
		s.Require().NotNil(rec)
	})

	s.Run("SaveError", func() {
		store := newOpenID4VCIStoreInterfaceMock(s.T())
		store.EXPECT().SaveNonce(context.Background(), mock.Anything, mock.Anything).Return(errors.New("save failed"))
		svc := &openid4vciService{cfg: serviceConfig{NonceTTL: time.Minute}, store: store}
		_, err := svc.GenerateNonce(context.Background())
		s.Error(err)
	})
}

func (s *ServiceTestSuite) TestRandomToken() {
	a, err := randomToken()
	s.Require().NoError(err)
	b, err := randomToken()
	s.Require().NoError(err)
	s.NotEmpty(a)
	s.NotEqual(a, b)
}

type MetadataTestSuite struct {
	suite.Suite
}

func TestMetadataTestSuite(t *testing.T) {
	suite.Run(t, new(MetadataTestSuite))
}

func (s *MetadataTestSuite) TestBuildMetadataFull() {
	cfg := serviceConfig{
		CredentialIssuer:     testIssuer,
		BaseURL:              "https://issuer.example",
		AuthorizationServers: []string{"https://as.example"},
		BatchSize:            5,
	}
	creds := []credential.CredentialConfigurationDTO{
		{
			Handle: "eudi-pid",
			VCT:    "urn:eudi:pid:1",
			Format: "",
			Name:   "PID",
			Claims: []credential.ClaimMapping{
				{Name: "given_name", DisplayName: "Given Name"},
				{Name: "no_display"},
			},
			Display: &credential.CredentialDisplay{Locale: "en", LogoURI: "https://logo"},
		},
	}

	md := buildMetadata(cfg, creds, nil)
	s.Equal(testIssuer, md["credential_issuer"])
	s.Equal("https://issuer.example"+credentialPath, md["credential_endpoint"])
	s.Equal("https://issuer.example"+noncePath, md["nonce_endpoint"])
	s.Equal([]string{"https://as.example"}, md["authorization_servers"])
	s.Equal(map[string]interface{}{"batch_size": 5}, md["batch_credential_issuance"])

	configs := md["credential_configurations_supported"].(map[string]interface{})
	entry := configs["eudi-pid"].(map[string]interface{})
	s.Equal(credential.DefaultCredentialFormat, entry["format"])
	s.Equal("eudi-pid", entry["scope"])
	s.Equal("urn:eudi:pid:1", entry["vct"])
	// OID4VCI 1.0 Final carries display and claims in credential_metadata, not as direct members.
	cm, ok := entry["credential_metadata"].(map[string]interface{})
	s.Require().True(ok)
	s.NotNil(cm["display"])
	s.NotNil(cm["claims"])
	s.NotContains(entry, "display")
	s.NotContains(entry, "claims")
}

func (s *MetadataTestSuite) TestBuildMetadataMinimal() {
	cfg := serviceConfig{CredentialIssuer: testIssuer, BaseURL: "https://i", BatchSize: 1}
	creds := []credential.CredentialConfigurationDTO{
		{Handle: "h", VCT: "v", Format: "dc+sd-jwt"},
	}
	md := buildMetadata(cfg, creds, nil)
	_, hasAuth := md["authorization_servers"]
	s.False(hasAuth)
	_, hasBatch := md["batch_credential_issuance"]
	s.False(hasBatch)

	configs := md["credential_configurations_supported"].(map[string]interface{})
	entry := configs["h"].(map[string]interface{})
	s.NotContains(entry, "credential_metadata")
}

func (s *MetadataTestSuite) TestCredentialClaims() {
	out := credentialClaims([]credential.ClaimMapping{
		{Name: "given_name", DisplayName: "Given Name"},
		{Name: "no_display"},
	}, "", nil)
	s.Require().Len(out, 2)

	// Each entry identifies its claim with a Claims Path Pointer, not by being keyed on the
	// name, and carries display only when one is configured.
	first := out[0].(map[string]interface{})
	s.Equal([]interface{}{"given_name"}, first["path"])
	s.Equal([]interface{}{map[string]interface{}{"name": "Given Name"}}, first["display"])

	second := out[1].(map[string]interface{})
	s.Equal([]interface{}{"no_display"}, second["path"])
	s.NotContains(second, "display")

	// A claim with no name cannot be pointed at, so it is dropped.
	s.Nil(credentialClaims([]credential.ClaimMapping{{DisplayName: "orphan"}}, "", nil))
	s.Nil(credentialClaims(nil, "", nil))
}

func (s *MetadataTestSuite) TestCredentialClaimsLocalized() {
	out := credentialClaims([]credential.ClaimMapping{
		{Name: "given_name", DisplayName: "Given name",
			LocalizedDisplayNames: map[string]string{"fr-FR": "Prénom", "de-DE": "Vorname", "nl-NL": ""}},
		{Name: "only_localized", LocalizedDisplayNames: map[string]string{"fr-FR": "Seulement"}},
	}, "en-US", nil)
	s.Require().Len(out, 2)

	// The default name carries the credential's default locale, then the further locales follow in a
	// stable order; an empty translation is skipped.
	s.Equal([]interface{}{
		map[string]interface{}{"name": "Given name", "locale": "en-US"},
		map[string]interface{}{"name": "Vorname", "locale": "de-DE"},
		map[string]interface{}{"name": "Prénom", "locale": "fr-FR"},
	}, out[0].(map[string]interface{})["display"])
	s.Equal([]interface{}{map[string]interface{}{"name": "Seulement", "locale": "fr-FR"}},
		out[1].(map[string]interface{})["display"])
}

func (s *MetadataTestSuite) TestCredentialDisplay() {
	s.Nil(credentialDisplay("", "", nil))
	s.Nil(credentialDisplay("", "", &credential.CredentialDisplay{}))

	out := credentialDisplay(
		"PID", "A PID credential", &credential.CredentialDisplay{Locale: "en", LogoURI: "https://logo"},
	)
	s.Require().Len(out, 1)
	entry := out[0].(map[string]interface{})
	s.Equal("PID", entry["name"])
	s.Equal("A PID credential", entry["description"])
	s.Equal("en", entry["locale"])
	s.Equal(map[string]interface{}{"uri": "https://logo"}, entry["logo"])
}

func (s *MetadataTestSuite) TestCredentialDisplayLocalized() {
	out := credentialDisplay("Digital Identity", "National PID", &credential.CredentialDisplay{
		Locale: "en-US", LogoURI: "https://logo", LogoAltText: "Crest", BackgroundColor: "#12107c",
		BackgroundImageURI: "https://card", TextColor: "#FFFFFF",
		Localizations: []credential.LocalizedDisplay{
			{Locale: "fr-FR", Name: "Identité numérique"},
			{Locale: "", Name: "no locale"},
			{Locale: "de-DE", Name: ""},
		},
	})
	shared := map[string]interface{}{
		"logo":             map[string]interface{}{"uri": "https://logo", "alt_text": "Crest"},
		"background_color": "#12107c",
		"background_image": map[string]interface{}{"uri": "https://card"},
		"text_color":       "#FFFFFF",
	}
	withText := func(name, description, locale string) map[string]interface{} {
		e := map[string]interface{}{"name": name, "locale": locale}
		if description != "" {
			e["description"] = description
		}
		for k, v := range shared {
			e[k] = v
		}
		return e
	}
	// One entry per language, every one carrying the shared presentation; incomplete localizations are
	// left out.
	s.Equal([]interface{}{
		withText("Digital Identity", "National PID", "en-US"),
		withText("Identité numérique", "", "fr-FR"),
	}, out)
}

type OfferTestSuite struct {
	suite.Suite
}

func TestOfferTestSuite(t *testing.T) {
	suite.Run(t, new(OfferTestSuite))
}

func (s *OfferTestSuite) newOfferStore() *openID4VCIStoreInterfaceMock {
	m := newOpenID4VCIStoreInterfaceMock(s.T())
	offers := map[string]*offerRecord{}
	m.EXPECT().SaveOffer(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, id string, rec *offerRecord) error {
			offers[id] = rec
			return nil
		}).Maybe()
	m.EXPECT().GetOffer(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, id string) (*offerRecord, bool) {
			rec, ok := offers[id]
			return rec, ok
		}).Maybe()
	return m
}

func (s *OfferTestSuite) TestGenerateCredentialOfferSuccess() {
	ctx := context.Background()
	store := s.newOfferStore()
	creds := credentialmock.NewCredentialConfigurationServiceInterfaceMock(s.T())
	creds.EXPECT().GetCredentialConfigurationByHandle(inRuntimeContext, "eudi-pid").
		Return(&credential.CredentialConfigurationDTO{Handle: "eudi-pid", VCT: "v"}, nil)
	svc := &openid4vciService{
		cfg:   serviceConfig{CredentialIssuer: testIssuer, BaseURL: "https://issuer.example"},
		store: store,
		creds: creds,
	}

	offer, deepLink, err := svc.GenerateCredentialOffer(ctx, "eudi-pid")
	s.Require().NoError(err)
	s.Equal(testIssuer, offer["credential_issuer"])
	s.Equal([]string{"eudi-pid"}, offer["credential_configuration_ids"])
	s.Contains(deepLink, credentialOfferScheme)
	s.Contains(deepLink, "credential_offer_uri=")
}

func (s *OfferTestSuite) TestGenerateCredentialOfferUnknownConfig() {
	ctx := context.Background()
	creds := credentialmock.NewCredentialConfigurationServiceInterfaceMock(s.T())
	creds.EXPECT().GetCredentialConfigurationByHandle(inRuntimeContext, "missing").
		Return(nil, &tidcommon.ServiceError{Code: "not-found"})
	svc := &openid4vciService{cfg: serviceConfig{CredentialIssuer: testIssuer}, creds: creds}

	_, _, err := svc.GenerateCredentialOffer(ctx, "missing")
	s.ErrorIs(err, ErrUnsupportedCredential)
}

func (s *OfferTestSuite) TestGenerateCredentialOfferStoreError() {
	ctx := context.Background()
	store := newOpenID4VCIStoreInterfaceMock(s.T())
	store.EXPECT().SaveOffer(mock.Anything, mock.Anything, mock.Anything).Return(errors.New("store failed"))
	creds := credentialmock.NewCredentialConfigurationServiceInterfaceMock(s.T())
	creds.EXPECT().GetCredentialConfigurationByHandle(inRuntimeContext, "eudi-pid").
		Return(&credential.CredentialConfigurationDTO{Handle: "eudi-pid", VCT: "v"}, nil)
	svc := &openid4vciService{
		cfg:   serviceConfig{CredentialIssuer: testIssuer, BaseURL: "https://i"},
		store: store,
		creds: creds,
	}

	_, _, err := svc.GenerateCredentialOffer(ctx, "eudi-pid")
	s.ErrorIs(err, ErrIssuance)
}

func (s *OfferTestSuite) TestGetCredentialOffer() {
	ctx := context.Background()

	s.Run("Success", func() {
		store := newOpenID4VCIStoreInterfaceMock(s.T())
		store.EXPECT().GetOffer(ctx, "o1").Return(
			&offerRecord{
				Offer: map[string]interface{}{"k": "v"}, ExpiresAt: time.Now().Add(time.Minute),
			}, true)
		svc := &openid4vciService{store: store}
		offer, err := svc.GetCredentialOffer(ctx, "o1")
		s.Require().NoError(err)
		s.Equal("v", offer["k"])
	})

	s.Run("NotFound", func() {
		store := newOpenID4VCIStoreInterfaceMock(s.T())
		store.EXPECT().GetOffer(ctx, "missing").Return(nil, false)
		svc := &openid4vciService{store: store}
		_, err := svc.GetCredentialOffer(ctx, "missing")
		s.ErrorIs(err, ErrUnsupportedCredential)
	})

	s.Run("Expired", func() {
		store := newOpenID4VCIStoreInterfaceMock(s.T())
		store.EXPECT().GetOffer(ctx, "old").Return(
			&offerRecord{Offer: map[string]interface{}{}, ExpiresAt: time.Now().Add(-time.Minute)}, true)
		svc := &openid4vciService{store: store}
		_, err := svc.GetCredentialOffer(ctx, "old")
		s.ErrorIs(err, ErrUnsupportedCredential)
	})
}

const testIssuer = "https://issuer.example"

// newStatefulStore returns a openID4VCIStoreInterface mock backed by an in-memory
// map, so tests can seed nonces and observe consumption across a round-trip.
func newStatefulStore(t *testing.T) *openID4VCIStoreInterfaceMock {
	t.Helper()
	m := newOpenID4VCIStoreInterfaceMock(t)
	entries := map[string]*nonceRecord{}
	m.EXPECT().SaveNonce(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, nonce string, rec *nonceRecord) error {
			entries[nonce] = rec
			return nil
		}).Maybe()
	m.EXPECT().GetNonce(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, nonce string) (*nonceRecord, bool) {
			rec, ok := entries[nonce]
			return rec, ok
		}).Maybe()
	m.EXPECT().TakeNonce(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, nonce string) (*nonceRecord, bool, error) {
			rec, ok := entries[nonce]
			delete(entries, nonce)
			return rec, ok, nil
		}).Maybe()
	return m
}

// signProofJWT builds a signed OpenID4VCI holder proof JWT (typ
// openid4vci-proof+jwt) carrying key's public JWK in the header and the given
// audience/nonce/iat in the payload, signed ES256 in JWS P1363 form.
func signProofJWT(t *testing.T, key *ecdsa.PrivateKey, aud, nonce string, iat time.Time) string {
	t.Helper()
	jwk := validJWK(key)
	header := map[string]interface{}{"alg": "ES256", "typ": proofType, "jwk": jwk}
	payload := map[string]interface{}{"aud": aud, "nonce": nonce, "iat": iat.Unix()}

	hb, _ := json.Marshal(header)
	pb, _ := json.Marshal(payload)
	signingInput := base64.RawURLEncoding.EncodeToString(hb) + "." + base64.RawURLEncoding.EncodeToString(pb)

	p1363, err := cryptolib.Generate([]byte(signingInput), cryptolib.ECDSASHA256, key)
	if err != nil {
		t.Fatalf("sign proof: %v", err)
	}

	return signingInput + "." + base64.RawURLEncoding.EncodeToString(p1363)
}

func newTestService(t *testing.T, store openID4VCIStoreInterface) *openid4vciService {
	t.Helper()
	return &openid4vciService{
		cfg:            serviceConfig{CredentialIssuer: testIssuer, ProofMaxAge: time.Minute, BatchSize: 5},
		store:          store,
		cryptoProvider: newTestVerifyCryptoProvider(t),
	}
}

// newTestVerifyCryptoProvider returns a RuntimeCryptoProvider mock whose Verify method
// performs real cryptographic verification against the key carried in KeyRef.PublicKeyJWK.
func newTestVerifyCryptoProvider(t *testing.T) *cryptomock.RuntimeCryptoProviderMock {
	t.Helper()
	provider := cryptomock.NewRuntimeCryptoProviderMock(t)
	provider.EXPECT().Verify(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, keyRef providers.KeyRef, alg string, content, signature []byte) error {
			signAlg, err := cryptolib.SignAlgorithmFor(cryptolib.Algorithm(alg))
			if err != nil {
				return fmt.Errorf("%w: %q", providers.ErrUnsupportedAlgorithm, alg)
			}
			pubKey, err := defaultkm.JWKToPublicKey(keyRef.PublicKeyJWK)
			if err != nil {
				return fmt.Errorf("invalid JWK public key: %w", err)
			}
			return cryptolib.Verify(content, signature, signAlg, pubKey)
		}).Maybe()
	return provider
}

// testWalletClientID is the client_id carried by access tokens in issuance tests.
const testWalletClientID = "wallet-client"

// testSubject is the access-token subject used across issuance tests.
const testSubject = "u1"

// stubAccessToken returns an opaque token string plus a validator that accepts it and reports
// testSubject with the given client and scopes. Access-token shape (typ, issuer, required claims,
// revocation) is the OAuth token validator's contract and is covered by its own tests.
func stubAccessToken(t *testing.T, ctx context.Context, clientID string, scopes ...string,
) (string, *tokenservicemock.TokenValidatorInterfaceMock) {
	t.Helper()
	const token = "access-token"
	tv := tokenservicemock.NewTokenValidatorInterfaceMock(t)
	tv.EXPECT().ValidateAccessToken(ctx, token).
		Return(&tokenservice.AccessTokenClaims{Sub: testSubject, ClientID: clientID, Scopes: scopes}, nil)
	return token, tv
}

// stubBoundAccessToken is stubAccessToken for a DPoP-bound token (cnf.jkt).
func stubBoundAccessToken(t *testing.T, ctx context.Context, clientID string, scopes ...string,
) (string, *tokenservicemock.TokenValidatorInterfaceMock) {
	t.Helper()
	const token = "access-token"
	tv := tokenservicemock.NewTokenValidatorInterfaceMock(t)
	tv.EXPECT().ValidateAccessToken(ctx, token).Return(&tokenservice.AccessTokenClaims{
		Sub: testSubject, ClientID: clientID, Scopes: scopes,
		Claims: map[string]interface{}{"cnf": map[string]interface{}{"jkt": "thumbprint"}},
	}, nil)
	return token, tv
}

// walletApps returns an application resolver that resolves testWalletClientID to a wallet
// application, so issuance proceeds past the wallet-client check.
func walletApps(t *testing.T, ctx context.Context) *actorprovidermock.ActorProviderMock {
	t.Helper()
	apps := actorprovidermock.NewActorProviderMock(t)
	apps.EXPECT().GetOAuthClientByClientID(ctx, testWalletClientID).
		Return(&providers.OAuthClient{ID: "app-1", ClientID: testWalletClientID}, nil)
	apps.EXPECT().GetInboundClientByID(ctx, "app-1").
		Return(&providers.InboundClient{ID: "app-1", Properties: map[string]interface{}{"template": "wallet"}}, nil)
	return apps
}

// encodeJWT assembles a compact JWS from a header and payload, appending sig as
// the (already base64url-encoded) signature segment. Useful for crafting proofs
// whose header/payload exercise specific validation branches.
func encodeJWT(t *testing.T, header, payload map[string]interface{}, sig string) string {
	t.Helper()
	hb, _ := json.Marshal(header)
	pb, _ := json.Marshal(payload)
	return base64.RawURLEncoding.EncodeToString(hb) + "." +
		base64.RawURLEncoding.EncodeToString(pb) + "." + sig
}

func validJWK(key *ecdsa.PrivateKey) map[string]interface{} {
	// Uncompressed P-256 point: 0x04 || X (32 bytes) || Y (32 bytes).
	pub, _ := key.PublicKey.Bytes()
	return map[string]interface{}{
		"kty": "EC",
		"crv": "P-256",
		"x":   base64.RawURLEncoding.EncodeToString(pub[1:33]),
		"y":   base64.RawURLEncoding.EncodeToString(pub[33:]),
	}
}

type CredentialTestSuite struct {
	suite.Suite
}

func TestCredentialTestSuite(t *testing.T) {
	suite.Run(t, new(CredentialTestSuite))
}

func (s *CredentialTestSuite) TestScopeString() {
	s.Equal("a b", scopeString(map[string]interface{}{"scope": "a b"}))
	s.Equal("a b", scopeString(map[string]interface{}{"scope": []interface{}{"a", "b"}}))
	s.Equal("a", scopeString(map[string]interface{}{"scope": []interface{}{"a", 1}}))
	s.Equal("", scopeString(map[string]interface{}{"scope": 42}))
	s.Equal("", scopeString(map[string]interface{}{}))
}

func (s *CredentialTestSuite) TestDtoToCredentialConfig() {
	validity := 3600
	cfg := dtoToCredentialConfig(credential.CredentialConfigurationDTO{
		Format:          "",
		VCT:             "urn:v",
		Claims:          []credential.ClaimMapping{{Name: "given_name"}, {Name: "family_name"}},
		ValiditySeconds: &validity,
	})
	s.Equal(credential.DefaultCredentialFormat, cfg.Format)
	s.Equal("urn:v", cfg.VCT)
	s.Equal([]string{"given_name", "family_name"}, cfg.SDClaims)
	s.Equal(time.Hour, cfg.Validity)

	cfg = dtoToCredentialConfig(credential.CredentialConfigurationDTO{Format: "custom", VCT: "v"})
	s.Equal("custom", cfg.Format)
	s.Zero(cfg.Validity)
}

func (s *CredentialTestSuite) TestAuthorizedCredentialByConfigID() {
	ctx := context.Background()

	s.Run("Success", func() {
		creds := credentialmock.NewCredentialConfigurationServiceInterfaceMock(s.T())
		creds.EXPECT().GetCredentialConfigurationByHandle(inRuntimeContext, "eudi-pid").
			Return(&credential.CredentialConfigurationDTO{Handle: "eudi-pid", VCT: "v"}, nil)
		svc := &openid4vciService{cfg: serviceConfig{}, creds: creds}
		cfg, err := svc.authorizedCredential(ctx, "eudi-pid", nil, false)
		s.Require().NoError(err)
		s.Equal("v", cfg.VCT)
	})

	s.Run("Unknown", func() {
		creds := credentialmock.NewCredentialConfigurationServiceInterfaceMock(s.T())
		creds.EXPECT().GetCredentialConfigurationByHandle(inRuntimeContext, "missing").
			Return(nil, &tidcommon.ServiceError{Code: "x"})
		svc := &openid4vciService{cfg: serviceConfig{}, creds: creds}
		_, err := svc.authorizedCredential(ctx, "missing", nil, false)
		s.ErrorIs(err, ErrUnsupportedCredential)
	})

	s.Run("ScopeEnforcedNotAuthorized", func() {
		creds := credentialmock.NewCredentialConfigurationServiceInterfaceMock(s.T())
		creds.EXPECT().GetCredentialConfigurationByHandle(inRuntimeContext, "eudi-pid").
			Return(&credential.CredentialConfigurationDTO{Handle: "eudi-pid", VCT: "v"}, nil)
		svc := &openid4vciService{cfg: serviceConfig{EnforceScope: true}, creds: creds}
		_, err := svc.authorizedCredential(ctx, "eudi-pid", []string{"other"}, true)
		s.ErrorIs(err, ErrInvalidToken)
	})

	s.Run("ScopeEnforcedAuthorized", func() {
		creds := credentialmock.NewCredentialConfigurationServiceInterfaceMock(s.T())
		creds.EXPECT().GetCredentialConfigurationByHandle(inRuntimeContext, "eudi-pid").
			Return(&credential.CredentialConfigurationDTO{Handle: "eudi-pid", VCT: "v"}, nil)
		svc := &openid4vciService{cfg: serviceConfig{EnforceScope: true}, creds: creds}
		cfg, err := svc.authorizedCredential(ctx, "eudi-pid", []string{"eudi-pid"}, true)
		s.Require().NoError(err)
		s.Equal("v", cfg.VCT)
	})
}

func (s *CredentialTestSuite) TestAuthorizedCredentialByScope() {
	ctx := context.Background()

	s.Run("MatchesScope", func() {
		creds := credentialmock.NewCredentialConfigurationServiceInterfaceMock(s.T())
		creds.EXPECT().ListCredentialConfigurations(inRuntimeContext).Return([]credential.CredentialConfigurationDTO{
			{Handle: "a", VCT: "va"},
			{Handle: "b", VCT: "vb"},
		}, nil)
		svc := &openid4vciService{cfg: serviceConfig{}, creds: creds}
		cfg, err := svc.authorizedCredential(ctx, "", []string{"b"}, false)
		s.Require().NoError(err)
		s.Equal("vb", cfg.VCT)
	})

	s.Run("NoScopeMatch", func() {
		creds := credentialmock.NewCredentialConfigurationServiceInterfaceMock(s.T())
		creds.EXPECT().ListCredentialConfigurations(inRuntimeContext).Return([]credential.CredentialConfigurationDTO{
			{Handle: "a", VCT: "va"},
		}, nil)
		svc := &openid4vciService{cfg: serviceConfig{}, creds: creds}
		_, err := svc.authorizedCredential(ctx, "", []string{"z"}, false)
		s.ErrorIs(err, ErrInvalidToken)
	})

	s.Run("ListError", func() {
		creds := credentialmock.NewCredentialConfigurationServiceInterfaceMock(s.T())
		creds.EXPECT().ListCredentialConfigurations(inRuntimeContext).Return(nil, &tidcommon.ServiceError{Code: "x"})
		svc := &openid4vciService{cfg: serviceConfig{}, creds: creds}
		_, err := svc.authorizedCredential(ctx, "", []string{"a"}, false)
		s.ErrorIs(err, ErrIssuance)
	})
}

func (s *CredentialTestSuite) TestIssueCredentialErrors() {
	ctx := context.Background()
	svc := &openid4vciService{cfg: serviceConfig{BatchSize: 5}}

	s.Run("MissingToken", func() {
		_, err := svc.IssueCredential(ctx, "", nil)
		s.ErrorIs(err, ErrInvalidToken)
	})

	// A token the OAuth validator rejects (wrong typ, wrong issuer, revoked, missing claims)
	// never reaches issuance.
	s.Run("ValidationFails", func() {
		tokenVal := tokenservicemock.NewTokenValidatorInterfaceMock(s.T())
		tokenVal.EXPECT().ValidateAccessToken(ctx, "tok").Return(nil, errors.New("invalid token type"))
		svc := &openid4vciService{cfg: serviceConfig{BatchSize: 5}, tokenValidator: tokenVal}
		_, err := svc.IssueCredential(ctx, "tok", nil)
		s.ErrorIs(err, ErrInvalidToken)
	})

	// A token issued for an external identity provider's subject names no user of this deployment, so
	// no credential is issued for it and no user is looked up.
	s.Run("ExternalSubject", func() {
		tokenVal := tokenservicemock.NewTokenValidatorInterfaceMock(s.T())
		tokenVal.EXPECT().ValidateAccessToken(ctx, "tok").Return(&tokenservice.AccessTokenClaims{
			Sub: testSubject, ClientID: testWalletClientID, Scopes: []string{"eudi-pid"},
			Claims: map[string]interface{}{"idp": "https://partner.example.com"},
		}, nil)
		apps := actorprovidermock.NewActorProviderMock(s.T())
		svc := &openid4vciService{cfg: serviceConfig{BatchSize: 5}, tokenValidator: tokenVal, actors: apps}
		_, err := svc.IssueCredential(ctx, "tok", []byte("{}"))
		s.ErrorIs(err, ErrInvalidToken)
	})

	// Fail closed when the token carries no client to resolve a wallet application from.
	s.Run("EmptyClientID", func() {
		token, tokenVal := stubAccessToken(s.T(), ctx, "")
		apps := actorprovidermock.NewActorProviderMock(s.T())
		apps.EXPECT().GetOAuthClientByClientID(ctx, "").Return(nil, &tidcommon.ServiceError{Code: "x"})
		svc := &openid4vciService{cfg: serviceConfig{BatchSize: 5}, tokenValidator: tokenVal, actors: apps}
		_, err := svc.IssueCredential(ctx, token, []byte("{}"))
		s.ErrorIs(err, ErrInvalidToken)
	})

	s.Run("BadBody", func() {
		token, tokenVal := stubAccessToken(s.T(), ctx, testWalletClientID)
		svc := &openid4vciService{
			cfg: serviceConfig{BatchSize: 5}, tokenValidator: tokenVal, actors: walletApps(s.T(), ctx),
		}
		_, err := svc.IssueCredential(ctx, token, []byte("not-json"))
		s.ErrorIs(err, ErrInvalidRequest)
	})

	s.Run("MissingProof", func() {
		token, tokenVal := stubAccessToken(s.T(), ctx, testWalletClientID, "eudi-pid")
		creds := credentialmock.NewCredentialConfigurationServiceInterfaceMock(s.T())
		creds.EXPECT().GetCredentialConfigurationByHandle(inRuntimeContext, "eudi-pid").
			Return(&credential.CredentialConfigurationDTO{Handle: "eudi-pid", VCT: "v"}, nil)
		svc := &openid4vciService{
			cfg: serviceConfig{BatchSize: 5}, tokenValidator: tokenVal, creds: creds, actors: walletApps(s.T(), ctx),
		}
		body, _ := json.Marshal(CredentialRequest{CredentialConfigurationID: "eudi-pid"})
		_, err := svc.IssueCredential(ctx, token, body)
		s.ErrorIs(err, ErrInvalidProof)
	})

	s.Run("BatchSizeExceeded", func() {
		token, tokenVal := stubAccessToken(s.T(), ctx, testWalletClientID, "eudi-pid")
		creds := credentialmock.NewCredentialConfigurationServiceInterfaceMock(s.T())
		creds.EXPECT().GetCredentialConfigurationByHandle(inRuntimeContext, "eudi-pid").
			Return(&credential.CredentialConfigurationDTO{Handle: "eudi-pid", VCT: "v"}, nil)
		svc := &openid4vciService{
			cfg: serviceConfig{BatchSize: 1}, tokenValidator: tokenVal, creds: creds, actors: walletApps(s.T(), ctx),
		}
		body, _ := json.Marshal(CredentialRequest{
			CredentialConfigurationID: "eudi-pid",
			Proofs:                    &Proofs{JWT: []string{"a", "b"}},
		})
		_, err := svc.IssueCredential(ctx, token, body)
		s.ErrorIs(err, ErrInvalidRequest)
	})
}

// The credential endpoint is reserved for wallet applications: a token minted for any other
// registered client must not be usable to mint a credential.
func (s *CredentialTestSuite) TestIssueCredentialNonWalletClient() {
	ctx := context.Background()

	s.Run("NonWalletTemplate", func() {
		token, tokenVal := stubAccessToken(s.T(), ctx, testWalletClientID, "eudi-pid")
		apps := actorprovidermock.NewActorProviderMock(s.T())
		apps.EXPECT().GetOAuthClientByClientID(ctx, testWalletClientID).
			Return(&providers.OAuthClient{ID: "app-1", ClientID: testWalletClientID}, nil)
		apps.EXPECT().GetInboundClientByID(ctx, "app-1").
			Return(&providers.InboundClient{ID: "app-1", Properties: map[string]interface{}{"template": "react"}}, nil)
		svc := &openid4vciService{cfg: serviceConfig{BatchSize: 5}, tokenValidator: tokenVal, actors: apps}
		body, _ := json.Marshal(CredentialRequest{CredentialConfigurationID: "eudi-pid"})
		_, err := svc.IssueCredential(ctx, token, body)
		s.ErrorIs(err, ErrInvalidToken)
	})

	s.Run("UnknownClient", func() {
		token, tokenVal := stubAccessToken(s.T(), ctx, testWalletClientID, "eudi-pid")
		apps := actorprovidermock.NewActorProviderMock(s.T())
		apps.EXPECT().GetOAuthClientByClientID(ctx, testWalletClientID).
			Return(nil, &tidcommon.ServiceError{Code: "x"})
		svc := &openid4vciService{cfg: serviceConfig{BatchSize: 5}, tokenValidator: tokenVal, actors: apps}
		body, _ := json.Marshal(CredentialRequest{CredentialConfigurationID: "eudi-pid"})
		_, err := svc.IssueCredential(ctx, token, body)
		s.ErrorIs(err, ErrInvalidToken)
	})

	s.Run("EmbeddedWalletTemplateAccepted", func() {
		token, tokenVal := stubAccessToken(s.T(), ctx, testWalletClientID, "eudi-pid")
		apps := actorprovidermock.NewActorProviderMock(s.T())
		apps.EXPECT().GetOAuthClientByClientID(ctx, testWalletClientID).
			Return(&providers.OAuthClient{ID: "app-1", ClientID: testWalletClientID}, nil)
		apps.EXPECT().GetInboundClientByID(ctx, "app-1").
			Return(&providers.InboundClient{
				ID: "app-1", Properties: map[string]interface{}{"template": "wallet-embedded"},
			}, nil)
		creds := credentialmock.NewCredentialConfigurationServiceInterfaceMock(s.T())
		creds.EXPECT().GetCredentialConfigurationByHandle(inRuntimeContext, "eudi-pid").
			Return(&credential.CredentialConfigurationDTO{Handle: "eudi-pid", VCT: "v"}, nil)
		svc := &openid4vciService{
			cfg: serviceConfig{BatchSize: 5}, tokenValidator: tokenVal, creds: creds, actors: apps,
		}
		body, _ := json.Marshal(CredentialRequest{CredentialConfigurationID: "eudi-pid"})
		_, err := svc.IssueCredential(ctx, token, body)
		// Passes the wallet-client gate and fails later, on the absent holder proof.
		s.ErrorIs(err, ErrInvalidProof)
	})
}

// With HAIP strict mode on, a token of the authorization code flow is accepted only from a wallet application
// registered the way the profile has wallets behave; a pre-authorized token is not held to it.
func (s *CredentialTestSuite) TestIssueCredentialHAIPStrictWalletClient() {
	ctx := context.Background()
	haipClient := providers.OAuthClient{
		ID: "app-1", ClientID: testWalletClientID,
		TokenEndpointAuthMethod:            providers.TokenEndpointAuthMethodAttestJWTClientAuth,
		RequirePushedAuthorizationRequests: true,
		DPoPBoundAccessTokens:              true,
	}
	walletApp := &providers.InboundClient{
		ID: "app-1", Properties: map[string]interface{}{"template": "wallet-embedded"},
	}
	// A client's PAR requirement also reads the deployment-wide one, from the server runtime.
	config.ResetServerRuntime()
	s.Require().NoError(config.InitializeServerRuntime("", &config.Config{}))
	defer config.ResetServerRuntime()

	issue := func(client providers.OAuthClient) error {
		token, tokenVal := stubBoundAccessToken(s.T(), ctx, testWalletClientID, "eudi-pid")
		apps := actorprovidermock.NewActorProviderMock(s.T())
		apps.EXPECT().GetOAuthClientByClientID(ctx, testWalletClientID).Return(&client, nil)
		apps.EXPECT().GetInboundClientByID(ctx, "app-1").Return(walletApp, nil)
		creds := credentialmock.NewCredentialConfigurationServiceInterfaceMock(s.T())
		creds.EXPECT().GetCredentialConfigurationByHandle(inRuntimeContext, "eudi-pid").
			Return(&credential.CredentialConfigurationDTO{Handle: "eudi-pid", VCT: "v"}, nil).Maybe()
		svc := &openid4vciService{
			cfg: serviceConfig{BatchSize: 5, HAIPStrict: true}, tokenValidator: tokenVal, creds: creds, actors: apps,
		}
		body, _ := json.Marshal(CredentialRequest{CredentialConfigurationID: "eudi-pid"})
		_, err := svc.IssueCredential(ctx, token, body)
		return err
	}

	s.Run("ConformantWalletPasses", func() {
		// Passes the HAIP gate and fails later, on the absent holder proof.
		s.ErrorIs(issue(haipClient), ErrInvalidProof)
	})
	s.Run("WithoutAttestationRefused", func() {
		client := haipClient
		client.TokenEndpointAuthMethod = providers.TokenEndpointAuthMethodNone
		s.ErrorIs(issue(client), ErrInvalidToken)
	})
	s.Run("WithoutPARRefused", func() {
		client := haipClient
		client.RequirePushedAuthorizationRequests = false
		s.ErrorIs(issue(client), ErrInvalidToken)
	})
	s.Run("WithoutDPoPBindingRefused", func() {
		client := haipClient
		client.DPoPBoundAccessTokens = false
		s.ErrorIs(issue(client), ErrInvalidToken)
	})
}

// A credential configuration's conformance profile decides whether HAIP applies to its issuance, whatever the
// deployment default is: haip and eudi turn it on, openid turns it off.
func (s *CredentialTestSuite) TestIssueCredentialConformanceProfile() {
	ctx := context.Background()
	haipClient := providers.OAuthClient{
		ID: "app-1", ClientID: testWalletClientID,
		TokenEndpointAuthMethod:            providers.TokenEndpointAuthMethodAttestJWTClientAuth,
		RequirePushedAuthorizationRequests: true,
		DPoPBoundAccessTokens:              true,
	}
	walletApp := &providers.InboundClient{
		ID: "app-1", Properties: map[string]interface{}{"template": "wallet-embedded"},
	}
	config.ResetServerRuntime()
	s.Require().NoError(config.InitializeServerRuntime("", &config.Config{}))
	defer config.ResetServerRuntime()

	// issue sends a request for a configuration with the profile, under a deployment whose default is
	// deploymentHAIP, with a token bound to a DPoP key or not and from the plain wallet client or a HAIP one.
	issue := func(profile string, deploymentHAIP, bound bool, client providers.OAuthClient) error {
		stub := stubAccessToken
		if bound {
			stub = stubBoundAccessToken
		}
		token, tokenVal := stub(s.T(), ctx, testWalletClientID, "eudi-pid")
		apps := actorprovidermock.NewActorProviderMock(s.T())
		apps.EXPECT().GetOAuthClientByClientID(ctx, testWalletClientID).Return(&client, nil)
		apps.EXPECT().GetInboundClientByID(ctx, "app-1").Return(walletApp, nil)
		creds := credentialmock.NewCredentialConfigurationServiceInterfaceMock(s.T())
		creds.EXPECT().GetCredentialConfigurationByHandle(inRuntimeContext, "eudi-pid").Return(
			&credential.CredentialConfigurationDTO{Handle: "eudi-pid", VCT: "v", ConformanceProfile: profile}, nil)
		svc := &openid4vciService{
			cfg: serviceConfig{BatchSize: 5, HAIPStrict: deploymentHAIP}, tokenValidator: tokenVal, creds: creds,
			actors: apps,
		}
		body, _ := json.Marshal(CredentialRequest{CredentialConfigurationID: "eudi-pid"})
		_, err := svc.IssueCredential(ctx, token, body)
		return err
	}
	plain := providers.OAuthClient{ID: "app-1", ClientID: testWalletClientID}

	// Without HAIP the request goes on to the holder proof, which this request has none of.
	s.Run("OpenIDProfileTurnsHAIPOffOnAStrictDeployment", func() {
		s.ErrorIs(issue("openid", true, false, plain), ErrInvalidProof)
	})
	s.Run("NoProfileFollowsTheDeployment", func() {
		s.ErrorIs(issue("", false, false, plain), ErrInvalidProof)
		s.ErrorIs(issue("", true, false, plain), ErrInvalidToken)
	})
	for _, profile := range []string{"haip", "eudi"} {
		s.Run(profile+"TurnsHAIPOnForALenientDeployment", func() {
			s.ErrorIs(issue(profile, false, false, plain), ErrInvalidToken, "the wallet is not registered for HAIP")
			s.ErrorIs(issue(profile, false, false, haipClient), ErrInvalidDPoP, "the token is not DPoP-bound")
			s.ErrorIs(issue(profile, false, true, haipClient), ErrInvalidProof, "it passes HAIP, then lacks a proof")
		})
	}
}

func (s *CredentialTestSuite) TestIssueCredentialUnauthorizedCredential() {
	ctx := context.Background()
	token, tokenVal := stubAccessToken(s.T(), ctx, testWalletClientID, "missing")
	creds := credentialmock.NewCredentialConfigurationServiceInterfaceMock(s.T())
	creds.EXPECT().GetCredentialConfigurationByHandle(inRuntimeContext, "missing").
		Return(nil, &tidcommon.ServiceError{Code: "x"})
	svc := &openid4vciService{
		cfg: serviceConfig{BatchSize: 5}, tokenValidator: tokenVal, creds: creds, actors: walletApps(s.T(), ctx),
	}
	body, _ := json.Marshal(CredentialRequest{CredentialConfigurationID: "missing"})
	_, err := svc.IssueCredential(ctx, token, body)
	s.ErrorIs(err, ErrUnsupportedCredential)
}

// TestIssueCredentialPreAuthorizedTokenHoldsItsOfferOnly checks that a pre-authorized token cannot obtain a
// credential configuration its offer did not grant, even when scope enforcement is off.
func (s *CredentialTestSuite) TestIssueCredentialPreAuthorizedTokenHoldsItsOfferOnly() {
	ctx := context.Background()
	const token = "access-token"
	tokenVal := tokenservicemock.NewTokenValidatorInterfaceMock(s.T())
	tokenVal.EXPECT().ValidateAccessToken(ctx, token).Return(&tokenservice.AccessTokenClaims{
		Sub: testSubject, ClientID: testWalletClientID, Scopes: []string{"student"},
		Claims: map[string]interface{}{"grant_type": string(providers.GrantTypePreAuthorizedCode)},
	}, nil)
	creds := credentialmock.NewCredentialConfigurationServiceInterfaceMock(s.T())
	creds.EXPECT().GetCredentialConfigurationByHandle(inRuntimeContext, "eudi-pid").
		Return(&credential.CredentialConfigurationDTO{Handle: "eudi-pid", VCT: "v"}, nil)
	svc := &openid4vciService{
		cfg: serviceConfig{BatchSize: 5}, tokenValidator: tokenVal, creds: creds, actors: walletApps(s.T(), ctx),
	}
	body, _ := json.Marshal(CredentialRequest{CredentialConfigurationID: "eudi-pid"})
	_, err := svc.IssueCredential(ctx, token, body)
	s.ErrorIs(err, ErrInvalidToken)
}

func (s *CredentialTestSuite) TestIssueCredentialVerifyProofsError() {
	ctx := context.Background()
	store := newStatefulStore(s.T())
	token, tokenVal := stubAccessToken(s.T(), ctx, testWalletClientID, "eudi-pid")
	creds := credentialmock.NewCredentialConfigurationServiceInterfaceMock(s.T())
	creds.EXPECT().GetCredentialConfigurationByHandle(inRuntimeContext, "eudi-pid").
		Return(&credential.CredentialConfigurationDTO{Handle: "eudi-pid", VCT: "v"}, nil)
	svc := &openid4vciService{
		cfg:            serviceConfig{CredentialIssuer: testIssuer, ProofMaxAge: time.Minute, BatchSize: 5},
		store:          store,
		tokenValidator: tokenVal,
		creds:          creds,
		actors:         walletApps(s.T(), ctx),
		cryptoProvider: newTestVerifyCryptoProvider(s.T()),
	}

	holderKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	proofJWT := signProofJWT(s.T(), holderKey, testIssuer, "unknown-nonce", time.Now())
	body, _ := json.Marshal(CredentialRequest{
		CredentialConfigurationID: "eudi-pid",
		Proof:                     Proof{ProofType: "jwt", JWT: proofJWT},
	})
	_, err := svc.IssueCredential(ctx, token, body)
	s.ErrorIs(err, ErrInvalidNonce)
}

func (s *CredentialTestSuite) TestIssueCredentialResolveClaimsError() {
	ctx := context.Background()
	store := newStatefulStore(s.T())
	nonce := "n"
	s.Require().NoError(store.SaveNonce(ctx, nonce, &nonceRecord{ExpiresAt: time.Now().Add(time.Minute)}))
	token, tokenVal := stubAccessToken(s.T(), ctx, testWalletClientID, "eudi-pid")
	creds := credentialmock.NewCredentialConfigurationServiceInterfaceMock(s.T())
	creds.EXPECT().GetCredentialConfigurationByHandle(inRuntimeContext, "eudi-pid").
		Return(&credential.CredentialConfigurationDTO{Handle: "eudi-pid", VCT: "v"}, nil)
	userSvc := usermock.NewUserServiceInterfaceMock(s.T())
	userSvc.EXPECT().GetUser(ctx, "u1", false).Return(nil, &tidcommon.ServiceError{Code: "x"})
	svc := &openid4vciService{
		cfg:            serviceConfig{CredentialIssuer: testIssuer, ProofMaxAge: time.Minute, BatchSize: 5},
		store:          store,
		tokenValidator: tokenVal,
		userService:    userSvc,
		creds:          creds,
		actors:         walletApps(s.T(), ctx),
		cryptoProvider: newTestVerifyCryptoProvider(s.T()),
	}

	holderKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	proofJWT := signProofJWT(s.T(), holderKey, testIssuer, nonce, time.Now())
	body, _ := json.Marshal(CredentialRequest{
		CredentialConfigurationID: "eudi-pid",
		Proof:                     Proof{ProofType: "jwt", JWT: proofJWT},
	})
	_, err := svc.IssueCredential(ctx, token, body)
	s.ErrorIs(err, ErrUserNotFound)
}

func (s *CredentialTestSuite) TestIssueCredentialSignError() {
	ctx := context.Background()
	store := newStatefulStore(s.T())
	nonce := "n"
	s.Require().NoError(store.SaveNonce(ctx, nonce, &nonceRecord{ExpiresAt: time.Now().Add(time.Minute)}))
	token, tokenVal := stubAccessToken(s.T(), ctx, testWalletClientID, "eudi-pid")

	validity := 3600
	creds := credentialmock.NewCredentialConfigurationServiceInterfaceMock(s.T())
	creds.EXPECT().GetCredentialConfigurationByHandle(inRuntimeContext, "eudi-pid").
		Return(&credential.CredentialConfigurationDTO{
			Handle: "eudi-pid", VCT: "urn:v", Format: credential.DefaultCredentialFormat,
			ValiditySeconds: &validity,
		}, nil)
	userSvc := usermock.NewUserServiceInterfaceMock(s.T())
	attrs, _ := json.Marshal(map[string]interface{}{})
	userSvc.EXPECT().GetUser(ctx, "u1", false).Return(&providers.User{ID: "u1", Attributes: attrs}, nil)

	provider := newTestVerifyCryptoProvider(s.T())
	provider.EXPECT().Sign(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil, errors.New("sign failed"))

	svc := &openid4vciService{
		cfg:            serviceConfig{CredentialIssuer: testIssuer, ProofMaxAge: time.Minute, BatchSize: 5},
		cryptoProvider: provider,
		signingAlg:     "ES256",
		store:          store,
		tokenValidator: tokenVal,
		userService:    userSvc,
		creds:          creds,
		actors:         walletApps(s.T(), ctx),
	}

	holderKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	proofJWT := signProofJWT(s.T(), holderKey, testIssuer, nonce, time.Now())
	body, _ := json.Marshal(CredentialRequest{
		CredentialConfigurationID: "eudi-pid",
		Proof:                     Proof{ProofType: "jwt", JWT: proofJWT},
	})
	_, err := svc.IssueCredential(ctx, token, body)
	s.ErrorIs(err, ErrIssuance)
}

func (s *CredentialTestSuite) TestIssueCredentialSuccess() {
	ctx := context.Background()

	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	provider := newTestVerifyCryptoProvider(s.T())
	provider.EXPECT().Sign(mock.Anything, mock.Anything, "ES256", mock.Anything).
		RunAndReturn(func(_ context.Context, _ providers.KeyRef, _ string, content []byte) ([]byte, error) {
			digest := sha256.Sum256(content)
			return ecdsa.SignASN1(rand.Reader, key, digest[:])
		}).Maybe()

	store := newStatefulStore(s.T())
	nonce := "the-nonce"
	s.Require().NoError(store.SaveNonce(ctx, nonce, &nonceRecord{ExpiresAt: time.Now().Add(time.Minute)}))

	token, tokenVal := stubAccessToken(s.T(), ctx, testWalletClientID, "eudi-pid")

	creds := credentialmock.NewCredentialConfigurationServiceInterfaceMock(s.T())
	creds.EXPECT().GetCredentialConfigurationByHandle(inRuntimeContext, "eudi-pid").
		Return(&credential.CredentialConfigurationDTO{
			Handle: "eudi-pid", VCT: "urn:v", Format: credential.DefaultCredentialFormat,
			Claims: []credential.ClaimMapping{{Name: "given_name"}},
		}, nil)

	userSvc := usermock.NewUserServiceInterfaceMock(s.T())
	attrs, _ := json.Marshal(map[string]interface{}{"given_name": "Ada"})
	userSvc.EXPECT().GetUser(ctx, "u1", false).Return(&providers.User{ID: "u1", Attributes: attrs}, nil)

	svc := &openid4vciService{
		cfg:            serviceConfig{CredentialIssuer: testIssuer, ProofMaxAge: time.Minute, BatchSize: 5},
		cryptoProvider: provider,
		signingKeyRef:  providers.KeyRef{KeyID: "kid"},
		signingAlg:     "ES256",
		kid:            "kid",
		x5c:            []string{base64.StdEncoding.EncodeToString([]byte("cert"))},
		store:          store,
		tokenValidator: tokenVal,
		userService:    userSvc,
		creds:          creds,
		actors:         walletApps(s.T(), ctx),
	}

	holderKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	proofJWT := signProofJWT(s.T(), holderKey, testIssuer, nonce, time.Now())
	body, _ := json.Marshal(CredentialRequest{
		CredentialConfigurationID: "eudi-pid",
		Proof:                     Proof{ProofType: "jwt", JWT: proofJWT},
	})

	resp, err := svc.IssueCredential(ctx, token, body)
	s.Require().NoError(err)
	s.Require().NotNil(resp)
	s.Require().Len(resp.Credentials, 1)
	s.NotEmpty(resp.Credentials[0].Credential)
}

type ClaimsTestSuite struct {
	suite.Suite
}

func TestClaimsTestSuite(t *testing.T) {
	suite.Run(t, new(ClaimsTestSuite))
}

func (s *ClaimsTestSuite) TestResolveClaimsSelectsConfiguredClaims() {
	ctx := context.Background()
	userSvc := usermock.NewUserServiceInterfaceMock(s.T())
	attrs, _ := json.Marshal(map[string]interface{}{
		"given_name":  "Ada",
		"family_name": "Lovelace",
		"extra":       "ignored",
	})
	userSvc.EXPECT().GetUser(ctx, "u1", false).
		Return(&providers.User{ID: "u1", Attributes: attrs}, nil)
	svc := &openid4vciService{userService: userSvc}

	claims, err := svc.resolveClaims(ctx, "u1", []string{"given_name", "family_name", "missing"})
	s.Require().NoError(err)
	s.Equal("Ada", claims["given_name"])
	s.Equal("Lovelace", claims["family_name"])
	s.NotContains(claims, "extra")
	s.NotContains(claims, "missing")
}

func (s *ClaimsTestSuite) TestResolveClaimsUserNotFound() {
	ctx := context.Background()
	userSvc := usermock.NewUserServiceInterfaceMock(s.T())
	userSvc.EXPECT().GetUser(ctx, "u1", false).
		Return(nil, &tidcommon.ServiceError{Code: "not-found"})
	svc := &openid4vciService{userService: userSvc}

	_, err := svc.resolveClaims(ctx, "u1", []string{"given_name"})
	s.ErrorIs(err, ErrUserNotFound)
}

func (s *ClaimsTestSuite) TestResolveClaimsBadAttributes() {
	ctx := context.Background()
	userSvc := usermock.NewUserServiceInterfaceMock(s.T())
	userSvc.EXPECT().GetUser(ctx, "u1", false).
		Return(&providers.User{ID: "u1", Attributes: json.RawMessage("not-json")}, nil)
	svc := &openid4vciService{userService: userSvc}

	_, err := svc.resolveClaims(ctx, "u1", []string{"given_name"})
	s.ErrorIs(err, ErrIssuance)
}

func (s *ClaimsTestSuite) TestResolveClaimsNoAttributes() {
	ctx := context.Background()
	userSvc := usermock.NewUserServiceInterfaceMock(s.T())
	userSvc.EXPECT().GetUser(ctx, "u1", false).
		Return(&providers.User{ID: "u1"}, nil)
	svc := &openid4vciService{userService: userSvc}

	claims, err := svc.resolveClaims(ctx, "u1", []string{"given_name"})
	s.Require().NoError(err)
	s.Empty(claims)
}

func (s *CredentialTestSuite) TestECDSADERToJWS() {
	der, err := asn1.Marshal(struct{ R, S *big.Int }{big.NewInt(1234567), big.NewInt(7654321)})
	s.Require().NoError(err)

	s.Len(ecdsaDERToJWS(der, "ES256"), 64)
	s.Len(ecdsaDERToJWS(der, "ES384"), 96)
	s.Len(ecdsaDERToJWS(der, "ES512"), 132)

	raw := []byte("not-der-at-all")
	s.Equal(raw, ecdsaDERToJWS(raw, "ES256"))
	s.Equal(der, ecdsaDERToJWS(der, "unknown"))
}

type ProofTestSuite struct {
	suite.Suite
}

func TestProofTestSuite(t *testing.T) {
	suite.Run(t, new(ProofTestSuite))
}

// A batch of proofs (one per holder key) sharing a single c_nonce must yield one
// confirmation JWK per proof, and consume the shared nonce exactly once.
func (s *ProofTestSuite) TestVerifyProofsBatchConsumesSharedNonceOnce() {
	ctx := context.Background()
	store := newStatefulStore(s.T())
	nonce := "shared-nonce"
	s.Require().NoError(store.SaveNonce(ctx, nonce, &nonceRecord{ExpiresAt: time.Now().Add(time.Minute)}))
	svc := newTestService(s.T(), store)

	proofs := make([]Proof, 0, 3)
	for i := 0; i < 3; i++ {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		s.Require().NoError(err)
		proofs = append(proofs, Proof{
			ProofType: "jwt",
			JWT:       signProofJWT(s.T(), key, testIssuer, nonce, time.Now()),
		})
	}

	jwks, err := svc.verifyProofs(ctx, proofs, false)
	s.Require().NoError(err)
	s.Require().Len(jwks, 3)
	for i, jwk := range jwks {
		_, ok := jwk["x"].(string)
		s.True(ok, "proof %d: confirmation JWK missing x coordinate", i)
	}
	_, ok := store.GetNonce(ctx, nonce)
	s.False(ok, "shared c_nonce should have been consumed")
}

// An unknown c_nonce is rejected for the whole batch.
func (s *ProofTestSuite) TestVerifyProofsRejectsUnknownNonce() {
	ctx := context.Background()
	svc := newTestService(s.T(), newStatefulStore(s.T()))

	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	proofs := []Proof{{ProofType: "jwt", JWT: signProofJWT(s.T(), key, testIssuer, "never-issued", time.Now())}}

	_, err := svc.verifyProofs(ctx, proofs, false)
	s.Error(err, "expected error for unknown c_nonce")
}

func (s *ProofTestSuite) TestCheckProofErrors() {
	svc := newTestService(s.T(), newStatefulStore(s.T()))
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	jwk := validJWK(key)

	s.Run("NotJWTProofType", func() {
		_, _, _, err := svc.checkProof(context.Background(), Proof{ProofType: "cwt", JWT: "x"})
		s.ErrorIs(err, ErrInvalidProof)
	})

	s.Run("EmptyJWT", func() {
		_, _, _, err := svc.checkProof(context.Background(), Proof{ProofType: "jwt", JWT: ""})
		s.ErrorIs(err, ErrInvalidProof)
	})

	s.Run("UndecodableHeader", func() {
		_, _, _, err := svc.checkProof(context.Background(), Proof{ProofType: "jwt", JWT: "!!!.!!!.sig"})
		s.ErrorIs(err, ErrInvalidProof)
	})

	s.Run("WrongTyp", func() {
		jwt := encodeJWT(s.T(),
			map[string]interface{}{"alg": "ES256", "typ": "wrong", "jwk": jwk},
			map[string]interface{}{}, "AA")
		_, _, _, err := svc.checkProof(context.Background(), Proof{ProofType: "jwt", JWT: jwt})
		s.ErrorIs(err, ErrInvalidProof)
	})

	s.Run("MissingJWK", func() {
		jwt := encodeJWT(s.T(),
			map[string]interface{}{"alg": "ES256", "typ": proofType},
			map[string]interface{}{}, "AA")
		_, _, _, err := svc.checkProof(context.Background(), Proof{ProofType: "jwt", JWT: jwt})
		s.ErrorIs(err, ErrInvalidProof)
	})

	s.Run("BadSignature", func() {
		jwt := encodeJWT(s.T(),
			map[string]interface{}{"alg": "ES256", "typ": proofType, "jwk": jwk},
			map[string]interface{}{"aud": testIssuer, "nonce": "n", "iat": float64(time.Now().Unix())},
			base64.RawURLEncoding.EncodeToString(make([]byte, 64)))
		_, _, _, err := svc.checkProof(context.Background(), Proof{ProofType: "jwt", JWT: jwt})
		s.ErrorIs(err, ErrInvalidProof)
	})

	s.Run("AudienceMismatch", func() {
		jwt := signProofJWT(s.T(), key, "https://other", "n", time.Now())
		_, _, _, err := svc.checkProof(context.Background(), Proof{ProofType: "jwt", JWT: jwt})
		s.ErrorIs(err, ErrInvalidProof)
	})

	s.Run("BadIat", func() {
		jwt := signProofJWT(s.T(), key, testIssuer, "n", time.Now().Add(2*time.Minute))
		_, _, _, err := svc.checkProof(context.Background(), Proof{ProofType: "jwt", JWT: jwt})
		s.ErrorIs(err, ErrInvalidProof)
	})

	s.Run("MissingNonce", func() {
		jwt := signProofJWT(s.T(), key, testIssuer, "", time.Now())
		_, _, _, err := svc.checkProof(context.Background(), Proof{ProofType: "jwt", JWT: jwt})
		s.ErrorIs(err, ErrInvalidNonce)
	})
}

func (s *ProofTestSuite) TestCheckProofUndecodablePayload() {
	svc := newTestService(s.T(), newStatefulStore(s.T()))
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	jwk := validJWK(key)
	header := map[string]interface{}{"alg": "ES256", "typ": proofType, "jwk": jwk}
	hb, _ := json.Marshal(header)
	headerSeg := base64.RawURLEncoding.EncodeToString(hb)
	signingInput := headerSeg + "." + "!!!"
	p1363, err := cryptolib.Generate([]byte(signingInput), cryptolib.ECDSASHA256, key)
	s.Require().NoError(err)
	jwt := signingInput + "." + base64.RawURLEncoding.EncodeToString(p1363)

	_, _, _, err = svc.checkProof(context.Background(), Proof{ProofType: "jwt", JWT: jwt})
	s.ErrorIs(err, ErrInvalidProof)
}

func (s *ProofTestSuite) TestCheckProofIat() {
	svc := newTestService(s.T(), newStatefulStore(s.T()))

	s.Run("MissingIat", func() {
		s.ErrorIs(svc.checkProofIat(map[string]interface{}{}), ErrInvalidProof)
	})

	s.Run("Future", func() {
		payload := map[string]interface{}{"iat": float64(time.Now().Add(2 * time.Minute).Unix())}
		s.ErrorIs(svc.checkProofIat(payload), ErrInvalidProof)
	})

	s.Run("TooOld", func() {
		payload := map[string]interface{}{"iat": float64(time.Now().Add(-2 * time.Minute).Unix())}
		s.ErrorIs(svc.checkProofIat(payload), ErrInvalidProof)
	})

	s.Run("Valid", func() {
		payload := map[string]interface{}{"iat": float64(time.Now().Unix())}
		s.NoError(svc.checkProofIat(payload))
	})
}

func (s *ProofTestSuite) TestConsumeNonceExpired() {
	ctx := context.Background()
	store := newStatefulStore(s.T())
	s.Require().NoError(store.SaveNonce(ctx, "old", &nonceRecord{ExpiresAt: time.Now().Add(-time.Minute)}))
	svc := newTestService(s.T(), store)

	err := svc.consumeNonce(ctx, "old")
	s.ErrorIs(err, ErrInvalidNonce)
	_, ok := store.GetNonce(ctx, "old")
	s.False(ok, "expired nonce should still be deleted")
}

func (s *ProofTestSuite) TestVerifyProofsConsumeNonceError() {
	ctx := context.Background()
	store := newStatefulStore(s.T())
	svc := newTestService(s.T(), store)

	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	proofs := []Proof{{ProofType: "jwt", JWT: signProofJWT(s.T(), key, testIssuer, "unknown", time.Now())}}

	_, err := svc.verifyProofs(ctx, proofs, false)
	s.ErrorIs(err, ErrInvalidNonce)
}

func (s *ProofTestSuite) TestVerifyJWSWithJWKErrors() {
	ctx := context.Background()
	svc := newTestService(s.T(), newStatefulStore(s.T()))
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	jwk := validJWK(key)

	s.Run("BadFormat", func() {
		s.Error(svc.verifyJWSWithJWK(ctx, "a.b", jwk))
	})

	s.Run("UndecodableHeader", func() {
		s.Error(svc.verifyJWSWithJWK(ctx, "!!!.payload.sig", jwk))
	})

	s.Run("UnsupportedAlg", func() {
		jwt := encodeJWT(s.T(),
			map[string]interface{}{"alg": "none"},
			map[string]interface{}{}, "AA")
		s.Error(svc.verifyJWSWithJWK(ctx, jwt, jwk))
	})

	s.Run("OnlyES256", func() {
		for _, alg := range []string{"HS256", "ES384", "EdDSA"} {
			jwt := encodeJWT(s.T(), map[string]interface{}{"alg": alg}, map[string]interface{}{}, "AA")
			s.ErrorContains(svc.verifyJWSWithJWK(ctx, jwt, jwk), "unsupported proof algorithm", alg)
		}
	})

	s.Run("BadSignatureEncoding", func() {
		jwt := encodeJWT(s.T(),
			map[string]interface{}{"alg": "ES256"},
			map[string]interface{}{}, "!!!")
		s.Error(svc.verifyJWSWithJWK(ctx, jwt, jwk))
	})

	s.Run("ECKeyError", func() {
		jwt := encodeJWT(s.T(),
			map[string]interface{}{"alg": "ES256"},
			map[string]interface{}{}, base64.RawURLEncoding.EncodeToString(make([]byte, 64)))
		s.Error(svc.verifyJWSWithJWK(ctx, jwt, map[string]interface{}{"kty": "EC", "crv": "P-256"}))
	})

	s.Run("NonECKeyError", func() {
		jwt := encodeJWT(s.T(),
			map[string]interface{}{"alg": "RS256"},
			map[string]interface{}{}, base64.RawURLEncoding.EncodeToString(make([]byte, 8)))
		s.Error(svc.verifyJWSWithJWK(ctx, jwt, map[string]interface{}{"kty": "RSA"}))
	})
}

func (s *ProofTestSuite) TestHolderProofsPrefersBatchThenSingle() {
	tests := []struct {
		name string
		req  CredentialRequest
		want int
	}{
		{"batch", CredentialRequest{Proofs: &Proofs{JWT: []string{"a", "b", "c"}}}, 3},
		{"single", CredentialRequest{Proof: Proof{ProofType: "jwt", JWT: "a"}}, 1},
		{"batch over single", CredentialRequest{
			Proof:  Proof{ProofType: "jwt", JWT: "single"},
			Proofs: &Proofs{JWT: []string{"a", "b"}},
		}, 2},
		{"empty", CredentialRequest{}, 0},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, len(tc.req.holderProofs()))
		})
	}
}

// inRuntimeContext matches the runtime context the issuer reads credential configurations with.
var inRuntimeContext = mock.MatchedBy(security.IsRuntimeContext)

type PreAuthorizedOfferTestSuite struct {
	suite.Suite
	codes preauthcode.StoreInterface
	creds *credentialmock.CredentialConfigurationServiceInterfaceMock
	users *usermock.UserServiceInterfaceMock
	authz *sysauthzmock.SystemAuthorizationServiceInterfaceMock
	svc   *openid4vciService
}

func TestPreAuthorizedOfferTestSuite(t *testing.T) {
	suite.Run(t, new(PreAuthorizedOfferTestSuite))
}

func (s *PreAuthorizedOfferTestSuite) SetupTest() {
	runtime := inmemory.Initialize("test")
	s.codes = preauthcode.Initialize(runtime)
	s.creds = credentialmock.NewCredentialConfigurationServiceInterfaceMock(s.T())
	s.users = usermock.NewUserServiceInterfaceMock(s.T())
	s.authz = sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(s.T())
	s.svc = &openid4vciService{
		cfg: serviceConfig{CredentialIssuer: testIssuer, BaseURL: "https://issuer.example",
			PreAuthorizedCodeTTL: time.Minute},
		store:        newOpenID4VCIStore(runtime),
		creds:        s.creds,
		userService:  s.users,
		authz:        s.authz,
		preAuthCodes: s.codes,
	}
}

func (s *PreAuthorizedOfferTestSuite) knownCredential() {
	s.creds.EXPECT().GetCredentialConfigurationByHandle(inRuntimeContext, "pid").
		Return(&credential.CredentialConfigurationDTO{Handle: "pid", VCT: "v"}, nil)
}

// knownUser makes the user exist in the organization unit ou-1 and the caller allowed to issue there or not.
func (s *PreAuthorizedOfferTestSuite) knownUser(id string, allowed bool) {
	s.users.EXPECT().GetUser(inRuntimeContext, id, false).Return(&providers.User{ID: id, OUID: "ou-1"}, nil)
	s.authz.EXPECT().IsActionAllowed(mock.Anything, security.ActionIssueVC,
		&sysauthz.ActionContext{ResourceType: security.ResourceTypeVerifiableCredential, OUID: "ou-1"}).
		Return(allowed, nil)
}

// takeOfferCode returns the pre-authorized code of an offer, its grant object and the stored record.
func (s *PreAuthorizedOfferTestSuite) takeOfferCode(
	offer map[string]interface{},
) (string, map[string]interface{}, *preauthcode.Record) {
	grants := offer["grants"].(map[string]interface{})
	grant := grants[string(providers.GrantTypePreAuthorizedCode)].(map[string]interface{})
	code := grant["pre-authorized_code"].(string)
	rec, err := s.codes.Take(context.Background(), code)
	s.Require().NoError(err)
	return code, grant, rec
}

func (s *PreAuthorizedOfferTestSuite) TestCreatesOfferAndStoresCode() {
	ctx := context.Background()
	s.knownCredential()
	s.knownUser("user-1", true)

	resp, err := s.svc.CreatePreAuthorizedOffer(ctx, PreAuthorizedOfferRequest{
		CredentialConfigurationIDs: []string{"pid", "pid"}, UserID: "user-1"})
	s.Require().NoError(err)
	s.Equal(testIssuer, resp.CredentialOffer["credential_issuer"])
	s.Equal([]string{"pid"}, resp.CredentialOffer["credential_configuration_ids"])
	s.Empty(resp.TxCode)
	s.EqualValues(60, resp.ExpiresIn)

	// The deep link references the stored offer, which a wallet resolves.
	s.True(strings.HasPrefix(resp.CredentialOfferURI, credentialOfferScheme+"?credential_offer_uri="))
	ref, err := url.QueryUnescape(strings.SplitN(resp.CredentialOfferURI, "=", 2)[1])
	s.Require().NoError(err)
	stored, err := s.svc.GetCredentialOffer(ctx, ref[strings.LastIndex(ref, "/")+1:])
	s.Require().NoError(err)
	s.Equal(resp.CredentialOffer["grants"], stored["grants"])

	code, grant, rec := s.takeOfferCode(resp.CredentialOffer)
	s.Len(code, 43, "a 256-bit random code")
	s.NotContains(grant, "tx_code")
	s.Require().NotNil(rec)
	s.Equal("user-1", rec.UserID)
	s.Equal([]string{"pid"}, rec.CredentialConfigurationIDs)

	// The offer, which carries the code in clear, is linked to the code so that redeeming it removes the offer.
	s.Equal(ref[strings.LastIndex(ref, "/")+1:], rec.OfferID)
	s.Require().NoError(s.codes.RemoveOffer(ctx, rec))
	_, err = s.svc.GetCredentialOffer(ctx, rec.OfferID)
	s.Error(err)
}

func (s *PreAuthorizedOfferTestSuite) TestTxCode() {
	s.knownCredential()
	s.knownUser("user-1", true)

	resp, err := s.svc.CreatePreAuthorizedOffer(context.Background(), PreAuthorizedOfferRequest{
		CredentialConfigurationIDs: []string{"pid"}, UserID: "user-1",
		TxCode: &TxCodeRequest{Length: 8, InputMode: txCodeInputModeText, Description: "Sent by letter"}})
	s.Require().NoError(err)
	s.Len(resp.TxCode, 8)
	for _, c := range resp.TxCode {
		s.Contains(txCodeTextAlphabet, string(c))
	}

	_, grant, rec := s.takeOfferCode(resp.CredentialOffer)
	s.Equal(map[string]interface{}{"input_mode": txCodeInputModeText, "length": 8, "description": "Sent by letter"},
		grant["tx_code"])
	s.True(rec.MatchesTxCode(resp.TxCode))
	s.NotContains(rec.TxCodeHash, resp.TxCode, "only the digest is stored")
}

func (s *PreAuthorizedOfferTestSuite) TestRejectsMalformedRequests() {
	ctx := context.Background()
	tooMany := make([]string, maxOfferedCredentialConfigurations+1)
	for _, req := range []PreAuthorizedOfferRequest{
		{UserID: "user-1"},
		{CredentialConfigurationIDs: []string{"pid"}},
		{CredentialConfigurationIDs: tooMany, UserID: "user-1"},
	} {
		_, err := s.svc.CreatePreAuthorizedOffer(ctx, req)
		s.ErrorIs(err, ErrInvalidRequest)
	}

	s.creds.EXPECT().GetCredentialConfigurationByHandle(inRuntimeContext, "missing").
		Return(nil, &tidcommon.ServiceError{Code: "not-found"}).Once()
	_, err := s.svc.CreatePreAuthorizedOffer(ctx, PreAuthorizedOfferRequest{
		CredentialConfigurationIDs: []string{"missing"}, UserID: "user-1"})
	s.ErrorIs(err, ErrUnsupportedCredential)
}

func (s *PreAuthorizedOfferTestSuite) TestRejectsInvalidTxCodeRequests() {
	s.knownCredential()
	s.knownUser("user-1", true)
	for _, tx := range []TxCodeRequest{
		{Length: minTxCodeLength - 1},
		{Length: maxTxCodeLength + 1},
		{InputMode: "emoji"},
		{Description: strings.Repeat("é", maxTxCodeDescriptionLength+1)},
	} {
		_, err := s.svc.CreatePreAuthorizedOffer(context.Background(), PreAuthorizedOfferRequest{
			CredentialConfigurationIDs: []string{"pid"}, UserID: "user-1", TxCode: &tx})
		s.ErrorIs(err, ErrInvalidRequest)
	}
}

func (s *PreAuthorizedOfferTestSuite) TestUnknownAndForbiddenUsersReadTheSame() {
	ctx := context.Background()
	s.knownCredential()

	s.users.EXPECT().GetUser(inRuntimeContext, "ghost", false).Return(nil, &tidcommon.ServiceError{Code: "x"}).Once()
	_, err := s.svc.CreatePreAuthorizedOffer(ctx, PreAuthorizedOfferRequest{
		CredentialConfigurationIDs: []string{"pid"}, UserID: "ghost"})
	s.ErrorIs(err, ErrUnknownOfferUser)

	s.knownUser("elsewhere", false)
	_, err = s.svc.CreatePreAuthorizedOffer(ctx, PreAuthorizedOfferRequest{
		CredentialConfigurationIDs: []string{"pid"}, UserID: "elsewhere"})
	s.ErrorIs(err, ErrUnknownOfferUser)
}

func (s *PreAuthorizedOfferTestSuite) TestAuthorizationFailureIsAServerError() {
	s.knownCredential()
	s.users.EXPECT().GetUser(inRuntimeContext, "user-1", false).Return(&providers.User{ID: "user-1"}, nil)
	s.authz.EXPECT().IsActionAllowed(mock.Anything, security.ActionIssueVC, mock.Anything).
		Return(false, &tidcommon.InternalServerError)
	_, err := s.svc.CreatePreAuthorizedOffer(context.Background(), PreAuthorizedOfferRequest{
		CredentialConfigurationIDs: []string{"pid"}, UserID: "user-1"})
	s.ErrorIs(err, ErrIssuance)
}

func (s *PreAuthorizedOfferTestSuite) TestClientMustBeAWallet() {
	ctx := context.Background()
	s.knownCredential()
	s.knownUser("user-1", true)
	apps := actorprovidermock.NewActorProviderMock(s.T())
	apps.EXPECT().GetOAuthClientByClientID(ctx, "portal").
		Return(&providers.OAuthClient{ID: "app-2", ClientID: "portal"}, nil)
	apps.EXPECT().GetInboundClientByID(ctx, "app-2").
		Return(&providers.InboundClient{ID: "app-2", Properties: map[string]interface{}{"template": "m2m"}}, nil)
	s.svc.actors = apps

	_, err := s.svc.CreatePreAuthorizedOffer(ctx, PreAuthorizedOfferRequest{
		CredentialConfigurationIDs: []string{"pid"}, UserID: "user-1", ClientID: "portal"})
	s.ErrorIs(err, ErrInvalidRequest)
}

func (s *PreAuthorizedOfferTestSuite) TestNotServedWithoutTheGrant() {
	svc := &openid4vciService{}
	_, err := svc.CreatePreAuthorizedOffer(context.Background(), PreAuthorizedOfferRequest{})
	s.ErrorIs(err, ErrPolicy)
}
