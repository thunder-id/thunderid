// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vci

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/thunder-id/thunderid/internal/system/jose/jwe"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/crypto/cryptomock"
	"github.com/thunder-id/thunderid/tests/mocks/jose/jwemock"
)

// walletJWK returns a P-256 public JWK as a wallet sends it.
func walletJWK(t *testing.T) map[string]interface{} {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	require.NoError(t, err)
	point := key.PublicKey().Bytes()
	return map[string]interface{}{
		"kty": "EC", "crv": "P-256", "alg": "ECDH-ES", "use": "enc", "kid": "wallet-1",
		"x": base64.RawURLEncoding.EncodeToString(point[1:33]),
		"y": base64.RawURLEncoding.EncodeToString(point[33:]),
	}
}

// requestJWE returns a compact JWE with the given header, whose other parts are not read.
func requestJWE(t *testing.T, header map[string]interface{}) string {
	t.Helper()
	h, err := json.Marshal(header)
	require.NoError(t, err)
	return base64.RawURLEncoding.EncodeToString(h) + ".AAAA.AAAA.AAAA.AAAA"
}

func encryptionService(t *testing.T, mode string) (*openid4vciService, *jwemock.JWEServiceInterfaceMock) {
	t.Helper()
	jweSvc := jwemock.NewJWEServiceInterfaceMock(t)
	return &openid4vciService{
		cfg: serviceConfig{CredentialIssuer: testIssuer},
		encryption: &encryptionSettings{
			mode: mode, jwk: map[string]interface{}{"kid": "issuer-key", "kty": "EC"}, jwe: jweSvc,
		},
	}, jweSvc
}

func responseParam(t *testing.T, jwk map[string]interface{}, enc string) string {
	t.Helper()
	body, err := json.Marshal(map[string]interface{}{
		"credential_configuration_id":    "pid",
		"credential_response_encryption": map[string]interface{}{"jwk": jwk, "enc": enc},
	})
	require.NoError(t, err)
	return string(body)
}

func TestOpenCredentialRequestDisabled(t *testing.T) {
	svc := &openid4vciService{}
	plain, to, err := svc.OpenCredentialRequest(context.Background(), []byte(`{"a":1}`), "application/json")
	require.NoError(t, err)
	require.Equal(t, `{"a":1}`, string(plain))
	require.Nil(t, to)
}

func TestOpenCredentialRequestSupported(t *testing.T) {
	ctx := context.Background()
	good := requestJWE(t, map[string]interface{}{"alg": "ECDH-ES", "enc": "A256GCM", "kid": "issuer-key"})

	t.Run("UnencryptedPassesAsItIs", func(t *testing.T) {
		svc, _ := encryptionService(t, encryptionSupported)
		plain, to, err := svc.OpenCredentialRequest(ctx, []byte(`{"credential_configuration_id":"pid"}`),
			"application/json")
		require.NoError(t, err)
		require.Equal(t, `{"credential_configuration_id":"pid"}`, string(plain))
		require.Nil(t, to)
	})

	t.Run("EncryptedRequestWithoutResponseEncryption", func(t *testing.T) {
		svc, jweSvc := encryptionService(t, encryptionSupported)
		jweSvc.EXPECT().Decrypt(mock.Anything, good).Return([]byte(`{"credential_configuration_id":"pid"}`), nil)
		plain, to, err := svc.OpenCredentialRequest(ctx, []byte(good), "application/jwt; charset=utf-8")
		require.NoError(t, err)
		require.Contains(t, string(plain), "pid")
		require.Nil(t, to, "an encrypted request may ask for a plain response")
	})

	t.Run("EncryptedRequestAsksForEncryptedResponse", func(t *testing.T) {
		svc, jweSvc := encryptionService(t, encryptionSupported)
		jwk := walletJWK(t)
		jweSvc.EXPECT().Decrypt(mock.Anything, good).Return([]byte(responseParam(t, jwk, "A128GCM")), nil)
		_, to, err := svc.OpenCredentialRequest(ctx, []byte(good), "application/jwt")
		require.NoError(t, err)
		require.NotNil(t, to)
		require.Equal(t, "A128GCM", to.Enc)
		require.Equal(t, jwk, to.JWK)
	})

	t.Run("ResponseEncryptionNeedsAnEncryptedRequest", func(t *testing.T) {
		svc, _ := encryptionService(t, encryptionSupported)
		_, _, err := svc.OpenCredentialRequest(ctx, []byte(responseParam(t, walletJWK(t), "A128GCM")),
			"application/json")
		require.ErrorIs(t, err, ErrInvalidEncryptionParameters)
	})

	t.Run("DecryptionFailure", func(t *testing.T) {
		svc, jweSvc := encryptionService(t, encryptionSupported)
		jweSvc.EXPECT().Decrypt(mock.Anything, good).Return(nil, &tidcommon.InternalServerError)
		_, _, err := svc.OpenCredentialRequest(ctx, []byte(good), "application/jwt")
		require.ErrorIs(t, err, ErrInvalidEncryptionParameters)
	})

	t.Run("RefusedBeforeDecrypting", func(t *testing.T) {
		svc, _ := encryptionService(t, encryptionSupported)
		for name, header := range map[string]map[string]interface{}{
			"alg":        {"alg": "RSA-OAEP", "enc": "A128GCM"},
			"enc":        {"alg": "ECDH-ES", "enc": "A128CBC-HS256"},
			"anotherKey": {"alg": "ECDH-ES", "enc": "A128GCM", "kid": "other"},
			"noAlgNoEnc": {},
		} {
			_, _, err := svc.OpenCredentialRequest(ctx, []byte(requestJWE(t, header)), "application/jwt")
			require.ErrorIsf(t, err, ErrInvalidEncryptionParameters, name)
		}
		_, _, err := svc.OpenCredentialRequest(ctx, []byte("not a jwe"), "application/jwt")
		require.ErrorIs(t, err, ErrInvalidEncryptionParameters)
	})
}

func TestOpenCredentialRequestRequired(t *testing.T) {
	ctx := context.Background()
	good := requestJWE(t, map[string]interface{}{"alg": "ECDH-ES", "enc": "A128GCM"})

	t.Run("UnencryptedRefused", func(t *testing.T) {
		svc, _ := encryptionService(t, encryptionRequired)
		_, _, err := svc.OpenCredentialRequest(ctx, []byte(`{}`), "application/json")
		require.ErrorIs(t, err, ErrInvalidEncryptionParameters)
	})

	t.Run("EncryptedWithoutResponseEncryptionRefused", func(t *testing.T) {
		svc, jweSvc := encryptionService(t, encryptionRequired)
		jweSvc.EXPECT().Decrypt(mock.Anything, good).Return([]byte(`{"credential_configuration_id":"pid"}`), nil)
		_, _, err := svc.OpenCredentialRequest(ctx, []byte(good), "application/jwt")
		require.ErrorIs(t, err, ErrInvalidEncryptionParameters)
	})

	t.Run("EncryptedWithResponseEncryptionAccepted", func(t *testing.T) {
		svc, jweSvc := encryptionService(t, encryptionRequired)
		jweSvc.EXPECT().Decrypt(mock.Anything, good).Return([]byte(responseParam(t, walletJWK(t), "A256GCM")), nil)
		_, to, err := svc.OpenCredentialRequest(ctx, []byte(good), "application/jwt")
		require.NoError(t, err)
		require.Equal(t, "A256GCM", to.Enc)
	})
}

func TestParseResponseEncryption(t *testing.T) {
	good := walletJWK(t)
	with := func(change func(jwk map[string]interface{})) map[string]interface{} {
		jwk := map[string]interface{}{}
		for k, v := range good {
			jwk[k] = v
		}
		change(jwk)
		return jwk
	}
	parse := func(jwk map[string]interface{}, enc, zip string) error {
		param := map[string]interface{}{"jwk": jwk, "enc": enc}
		if zip != "" {
			param["zip"] = zip
		}
		raw, err := json.Marshal(param)
		require.NoError(t, err)
		_, err = parseResponseEncryption(raw)
		return err
	}

	require.NoError(t, parse(good, "A128GCM", ""))
	anonymous := with(func(j map[string]interface{}) { delete(j, "use"); delete(j, "kid") })
	require.NoError(t, parse(anonymous, "A256GCM", ""))

	for name, err := range map[string]error{
		"enc":      parse(good, "A128CBC-HS256", ""),
		"noEnc":    parse(good, "", ""),
		"zip":      parse(good, "A128GCM", "DEF"),
		"kty":      parse(with(func(j map[string]interface{}) { j["kty"] = "RSA" }), "A128GCM", ""),
		"private":  parse(with(func(j map[string]interface{}) { j["d"] = "x" }), "A128GCM", ""),
		"noAlg":    parse(with(func(j map[string]interface{}) { delete(j, "alg") }), "A128GCM", ""),
		"otherAlg": parse(with(func(j map[string]interface{}) { j["alg"] = "RSA-OAEP" }), "A128GCM", ""),
		"sig":      parse(with(func(j map[string]interface{}) { j["use"] = "sig" }), "A128GCM", ""),
		"curve":    parse(with(func(j map[string]interface{}) { j["crv"] = "P-384" }), "A128GCM", ""),
		"badX":     parse(with(func(j map[string]interface{}) { j["x"] = "AAAA" }), "A128GCM", ""),
		"offCurve": parse(with(func(j map[string]interface{}) { j["y"] = j["x"] }), "A128GCM", ""),
	} {
		require.ErrorIsf(t, err, ErrInvalidEncryptionParameters, name)
	}

	_, err := parseResponseEncryption(json.RawMessage(`"x"`))
	require.ErrorIs(t, err, ErrInvalidEncryptionParameters)
	_, err = parseResponseEncryption(json.RawMessage(`{"enc":"A128GCM"}`))
	require.ErrorIs(t, err, ErrInvalidEncryptionParameters, "no jwk")
}

func TestSealCredentialResponse(t *testing.T) {
	ctx := context.Background()
	svc, jweSvc := encryptionService(t, encryptionSupported)
	jwk := walletJWK(t)
	response := &CredentialResponse{Credentials: []IssuedCredential{{Credential: "vc"}}}

	jweSvc.EXPECT().Encrypt(mock.Anything, mock.Anything, mock.Anything, "ECDH-ES", jwe.A256GCM, "", "wallet-1").
		RunAndReturn(func(_ context.Context, payload []byte, to *providers.KeyRef, _ string,
			_ jwe.ContentEncAlgorithm, _, _ string, _ ...jwe.EncryptOption) (string, *tidcommon.ServiceError) {
			require.JSONEq(t, `{"credentials":[{"credential":"vc"}]}`, string(payload))
			require.Equal(t, jwk, to.PublicKeyJWK, "encrypted to the wallet's key")
			return "h.k.i.c.t", nil
		})
	token, err := svc.SealCredentialResponse(ctx, response, &ResponseEncryption{JWK: jwk, Enc: "A256GCM"})
	require.NoError(t, err)
	require.Equal(t, "h.k.i.c.t", token)

	jweSvc.EXPECT().Encrypt(mock.Anything, mock.Anything, mock.Anything, "ECDH-ES", jwe.A128GCM, "", "wallet-1").
		Return("", &tidcommon.InternalServerError)
	_, err = svc.SealCredentialResponse(ctx, response, &ResponseEncryption{JWK: jwk, Enc: "A128GCM"})
	require.Error(t, err)

	disabled := &openid4vciService{}
	_, err = disabled.SealCredentialResponse(ctx, response, &ResponseEncryption{JWK: jwk, Enc: "A128GCM"})
	require.Error(t, err)
}

func TestEncryptionMetadata(t *testing.T) {
	for mode, required := range map[string]bool{encryptionSupported: false, encryptionRequired: true} {
		svc, _ := encryptionService(t, mode)
		md := map[string]interface{}{}
		svc.encryption.addMetadata(md)

		request := md["credential_request_encryption"].(map[string]interface{})
		require.Equal(t, required, request["encryption_required"])
		require.Equal(t, []string{"A128GCM", "A256GCM"}, request["enc_values_supported"])
		keys := request["jwks"].(map[string]interface{})["keys"].([]interface{})
		require.Len(t, keys, 1)
		require.Equal(t, "issuer-key", keys[0].(map[string]interface{})["kid"])

		response := md["credential_response_encryption"].(map[string]interface{})
		require.Equal(t, required, response["encryption_required"])
		require.Equal(t, []string{"ECDH-ES"}, response["alg_values_supported"])
		require.Equal(t, []string{"A128GCM", "A256GCM"}, response["enc_values_supported"])
	}
}

func TestNewEncryptionSettings(t *testing.T) {
	ctx := context.Background()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	p384, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	require.NoError(t, err)
	jweFails := false
	newJWE := func(string) (jwe.JWEServiceInterface, error) {
		if jweFails {
			return nil, errors.New("no jwe")
		}
		return jwemock.NewJWEServiceInterfaceMock(t), nil
	}
	provider := func(keys ...providers.PublicKeyInfo) *cryptomock.RuntimeCryptoProviderMock {
		p := cryptomock.NewRuntimeCryptoProviderMock(t)
		p.EXPECT().GetPublicKeys(mock.Anything, providers.PublicKeyFilter{KeyID: "enc-key"}).Return(keys, nil).Maybe()
		return p
	}

	t.Run("Disabled", func(t *testing.T) {
		for _, mode := range []string{"", encryptionDisabled} {
			e, err := newEncryptionSettings(ctx, mode, "", "sig", nil, newJWE)
			require.NoError(t, err)
			require.Nil(t, e)
		}
	})

	t.Run("Enabled", func(t *testing.T) {
		e, err := newEncryptionSettings(ctx, encryptionRequired, "enc-key", "sig",
			provider(providers.PublicKeyInfo{KeyID: "enc-key", PublicKey: &key.PublicKey, Thumbprint: "thumb"}), newJWE)
		require.NoError(t, err)
		require.Equal(t, encryptionRequired, e.mode)
		require.Equal(t, "thumb", e.jwk["kid"])
		require.Equal(t, "enc", e.jwk["use"])
		require.Equal(t, "ECDH-ES", e.jwk["alg"])
		require.NoError(t, checkP256Point(e.jwk), "the published key is the crypto key's public point")
		ecdhKey, err := key.PublicKey.ECDH()
		require.NoError(t, err)
		x, _ := base64.RawURLEncoding.DecodeString(e.jwk["x"].(string))
		require.Equal(t, ecdhKey.Bytes()[1:33], x)
	})

	t.Run("KidDefaultsToKeyID", func(t *testing.T) {
		e, err := newEncryptionSettings(ctx, encryptionSupported, "enc-key", "sig",
			provider(providers.PublicKeyInfo{KeyID: "enc-key", PublicKey: &key.PublicKey}), newJWE)
		require.NoError(t, err)
		require.Equal(t, "enc-key", e.jwk["kid"])
	})

	t.Run("JWEServiceFailure", func(t *testing.T) {
		jweFails = true
		defer func() { jweFails = false }()
		_, err := newEncryptionSettings(ctx, encryptionSupported, "enc-key", "sig",
			provider(providers.PublicKeyInfo{KeyID: "enc-key", PublicKey: &key.PublicKey}), newJWE)
		require.Error(t, err)
	})

	t.Run("Refused", func(t *testing.T) {
		for name, tc := range map[string]struct {
			mode, key, signing string
			p                  *cryptomock.RuntimeCryptoProviderMock
		}{
			"unknownMode": {"maybe", "enc-key", "sig", nil},
			"noKey":       {encryptionSupported, "", "sig", nil},
			"signingKey":  {encryptionSupported, "sig", "sig", nil},
			"keyNotFound": {encryptionSupported, "enc-key", "sig", provider()},
			"wrongCurve": {encryptionSupported, "enc-key", "sig",
				provider(providers.PublicKeyInfo{KeyID: "enc-key", PublicKey: &p384.PublicKey})},
		} {
			_, err := newEncryptionSettings(ctx, tc.mode, tc.key, tc.signing, tc.p, newJWE)
			require.ErrorIsf(t, err, ErrPolicy, name)
		}
	})
}
