// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vci

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/thunder-id/thunderid/internal/system/jose/jwe"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// Credential encryption modes (openid4vci.credential_encryption).
const (
	// encryptionDisabled leaves the credential endpoint unencrypted and advertises nothing.
	encryptionDisabled = "disabled"
	// encryptionSupported lets a wallet encrypt its credential request and ask for an encrypted response.
	encryptionSupported = "supported"
	// encryptionRequired makes the credential endpoint refuse a request that is not encrypted or does not ask
	// for an encrypted response.
	encryptionRequired = "required"
)

const (
	// encryptionKeyAlg is the JWE alg of the issuer's request encryption key and of the wallet's response key.
	encryptionKeyAlg = string(jwe.ECDHES)
	// encryptionCurve is the curve of both keys: HAIP 1.0 and ARF wallets use P-256.
	encryptionCurve = "P-256"
	// jwtMediaType is the media type of an encrypted credential request and response.
	jwtMediaType = "application/jwt"
	// responseEncryptionParameter is the credential request member that asks for an encrypted response.
	responseEncryptionParameter = "credential_response_encryption"
)

// encryptionEncValues are the JWE content encryptions the endpoint accepts and uses, HAIP 1.0's choice.
var encryptionEncValues = []string{string(jwe.A128GCM), string(jwe.A256GCM)}

// ErrInvalidEncryptionParameters indicates a credential request whose encryption, or the encryption it asks
// for the response, is missing where required, invalid or unsupported.
var ErrInvalidEncryptionParameters = errors.New("openid4vci: invalid encryption parameters")

// ResponseEncryption holds what a wallet asked the credential response to be encrypted with (OpenID4VCI 1.0
// section 8.2): its public key and the JWE content encryption.
type ResponseEncryption struct {
	// JWK is the wallet's public key.
	JWK map[string]interface{}
	// Enc is the JWE enc value.
	Enc string
}

// encryptionSettings is the issuer's credential encryption: its mode, the key wallets encrypt requests to and
// the JWE service that decrypts them with it and encrypts responses.
type encryptionSettings struct {
	mode string
	// jwk is the public key of the request encryption key, as published in the issuer metadata.
	jwk map[string]interface{}
	jwe jwe.JWEServiceInterface
}

// newEncryptionSettings prepares the credential encryption for the issuer's configuration: nil when disabled.
// The request encryption key is a P-256 key of the crypto provider, other than the signing key, so a key that
// signs credentials never decrypts requests.
func newEncryptionSettings(
	ctx context.Context, mode, keyID, signingKeyID string, cryptoProvider providers.RuntimeCryptoProvider,
	jweSvc func(keyID string) (jwe.JWEServiceInterface, error),
) (*encryptionSettings, error) {
	switch mode {
	case "", encryptionDisabled:
		return nil, nil
	case encryptionSupported, encryptionRequired:
	default:
		return nil, fmt.Errorf("%w: credential_encryption must be %s, %s or %s",
			ErrPolicy, encryptionDisabled, encryptionSupported, encryptionRequired)
	}
	if keyID == "" {
		return nil, fmt.Errorf("%w: encryption_key_id is required when credential_encryption is %s", ErrPolicy, mode)
	}
	if keyID == signingKeyID {
		return nil, fmt.Errorf("%w: encryption_key_id must not be the signing key", ErrPolicy)
	}
	keys, err := cryptoProvider.GetPublicKeys(ctx, providers.PublicKeyFilter{KeyID: keyID})
	if err != nil {
		return nil, fmt.Errorf("failed to load encryption key %q: %w", keyID, err)
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("%w: no encryption key found for key id %q", ErrPolicy, keyID)
	}
	pub, ok := keys[0].PublicKey.(*ecdsa.PublicKey)
	if !ok || pub.Curve.Params().Name != encryptionCurve {
		return nil, fmt.Errorf("%w: encryption key %q must be a P-256 key", ErrPolicy, keyID)
	}
	kid := keys[0].Thumbprint
	if kid == "" {
		kid = keyID
	}
	ecdhKey, err := pub.ECDH()
	if err != nil {
		return nil, fmt.Errorf("%w: encryption key %q: %w", ErrPolicy, keyID, err)
	}
	// An uncompressed point is 0x04 || X || Y.
	point := ecdhKey.Bytes()
	jweService, err := jweSvc(keyID)
	if err != nil {
		return nil, err
	}
	return &encryptionSettings{
		mode: mode,
		jwk: map[string]interface{}{
			"kty": "EC", "crv": encryptionCurve, "use": "enc", "alg": encryptionKeyAlg, "kid": kid,
			"x": base64.RawURLEncoding.EncodeToString(point[1 : 1+len(point)/2]),
			"y": base64.RawURLEncoding.EncodeToString(point[1+len(point)/2:]),
		},
		jwe: jweService,
	}, nil
}

// addMetadata publishes the encryption the credential endpoint supports (OpenID4VCI 1.0 section 12.2.4).
func (e *encryptionSettings) addMetadata(metadata map[string]interface{}) {
	required := e.mode == encryptionRequired
	metadata["credential_request_encryption"] = map[string]interface{}{
		"jwks":                 map[string]interface{}{"keys": []interface{}{e.jwk}},
		"enc_values_supported": encryptionEncValues,
		"encryption_required":  required,
	}
	metadata[responseEncryptionParameter] = map[string]interface{}{
		"alg_values_supported": []string{encryptionKeyAlg},
		"enc_values_supported": encryptionEncValues,
		"encryption_required":  required,
	}
}

// OpenCredentialRequest decrypts a credential request that arrives encrypted (media type application/jwt) and
// reads what it asks for the response. A request that is not encrypted passes as it is. The request must be
// encrypted whenever it asks for an encrypted response, so that an attacker cannot substitute the key
// (OpenID4VCI 1.0 section 8.2), and, with credential_encryption required, always.
func (s *openid4vciService) OpenCredentialRequest(
	ctx context.Context, body []byte, contentType string,
) ([]byte, *ResponseEncryption, error) {
	e := s.encryption
	if e == nil {
		return body, nil, nil
	}
	encrypted := acceptsMediaType(contentType, jwtMediaType)
	plain := body
	if encrypted {
		var err error
		if plain, err = e.decrypt(ctx, string(body)); err != nil {
			return nil, nil, err
		}
	} else if e.mode == encryptionRequired {
		return nil, nil, fmt.Errorf("%w: the credential request must be encrypted", ErrInvalidEncryptionParameters)
	}

	var request struct {
		Encryption json.RawMessage `json:"credential_response_encryption"`
	}
	if json.Unmarshal(plain, &request) != nil {
		// Not a credential request: IssueCredential reports it.
		return plain, nil, nil
	}
	if len(request.Encryption) == 0 || string(request.Encryption) == "null" {
		if e.mode == encryptionRequired {
			return nil, nil, fmt.Errorf("%w: %s is required", ErrInvalidEncryptionParameters,
				responseEncryptionParameter)
		}
		return plain, nil, nil
	}
	if !encrypted {
		return nil, nil, fmt.Errorf("%w: a request that asks for an encrypted response must be encrypted",
			ErrInvalidEncryptionParameters)
	}
	response, err := parseResponseEncryption(request.Encryption)
	if err != nil {
		return nil, nil, err
	}
	return plain, response, nil
}

// decrypt decrypts a credential request JWE with the request encryption key, after checking it is one the
// issuer published: ECDH-ES with a supported content encryption, addressed to its key.
func (e *encryptionSettings) decrypt(ctx context.Context, token string) ([]byte, error) {
	header, _, _, _, _, _, err := jwe.DecodeJWE(token)
	if err != nil {
		return nil, fmt.Errorf("%w: the request is not a JWE", ErrInvalidEncryptionParameters)
	}
	if alg, _ := header["alg"].(string); alg != encryptionKeyAlg {
		return nil, fmt.Errorf("%w: unsupported JWE alg", ErrInvalidEncryptionParameters)
	}
	if enc, _ := header["enc"].(string); !slices.Contains(encryptionEncValues, enc) {
		return nil, fmt.Errorf("%w: unsupported JWE enc", ErrInvalidEncryptionParameters)
	}
	if kid, ok := header["kid"].(string); ok && kid != e.jwk["kid"] {
		return nil, fmt.Errorf("%w: the request is encrypted to another key", ErrInvalidEncryptionParameters)
	}
	plain, svcErr := e.jwe.Decrypt(ctx, token)
	if svcErr != nil {
		return nil, fmt.Errorf("%w: the request cannot be decrypted", ErrInvalidEncryptionParameters)
	}
	return plain, nil
}

// parseResponseEncryption reads and checks the credential_response_encryption member of a request: a P-256
// public JWK whose alg is ECDH-ES, and a supported enc. Compression is not offered, so a zip is refused.
func parseResponseEncryption(raw json.RawMessage) (*ResponseEncryption, error) {
	var param struct {
		JWK map[string]interface{} `json:"jwk"`
		Enc string                 `json:"enc"`
		Zip string                 `json:"zip"`
	}
	if err := json.Unmarshal(raw, &param); err != nil || param.JWK == nil {
		return nil, fmt.Errorf("%w: %s needs a jwk and an enc", ErrInvalidEncryptionParameters,
			responseEncryptionParameter)
	}
	if param.Zip != "" {
		return nil, fmt.Errorf("%w: compression is not supported", ErrInvalidEncryptionParameters)
	}
	if !slices.Contains(encryptionEncValues, param.Enc) {
		return nil, fmt.Errorf("%w: unsupported enc", ErrInvalidEncryptionParameters)
	}
	jwk := param.JWK
	if kty, _ := jwk["kty"].(string); kty != "EC" {
		return nil, fmt.Errorf("%w: the jwk must be an EC key", ErrInvalidEncryptionParameters)
	}
	if _, private := jwk["d"]; private {
		return nil, fmt.Errorf("%w: the jwk must be a public key", ErrInvalidEncryptionParameters)
	}
	if alg, _ := jwk["alg"].(string); alg != encryptionKeyAlg {
		return nil, fmt.Errorf("%w: the jwk needs alg %s", ErrInvalidEncryptionParameters, encryptionKeyAlg)
	}
	if use, ok := jwk["use"].(string); ok && use != "enc" {
		return nil, fmt.Errorf("%w: the jwk is not an encryption key", ErrInvalidEncryptionParameters)
	}
	if err := checkP256Point(jwk); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidEncryptionParameters, err)
	}
	return &ResponseEncryption{JWK: jwk, Enc: param.Enc}, nil
}

// checkP256Point checks that a JWK is a point of the P-256 curve.
func checkP256Point(jwk map[string]interface{}) error {
	if crv, _ := jwk["crv"].(string); crv != encryptionCurve {
		return errors.New("the jwk must be on curve " + encryptionCurve)
	}
	x, _ := jwk["x"].(string)
	y, _ := jwk["y"].(string)
	xb, errX := base64.RawURLEncoding.DecodeString(x)
	yb, errY := base64.RawURLEncoding.DecodeString(y)
	if errX != nil || errY != nil || len(xb) != 32 || len(yb) != 32 {
		return errors.New("the jwk has an invalid x or y")
	}
	if _, err := ecdh.P256().NewPublicKey(append([]byte{0x04}, append(xb, yb...)...)); err != nil {
		return errors.New("the jwk is not a point of the curve")
	}
	return nil
}

// SealCredentialResponse encrypts a credential response to the key the wallet asked for: ECDH-ES with its
// alg and kid, as a JWE the endpoint serves as application/jwt (OpenID4VCI 1.0 section 10).
func (s *openid4vciService) SealCredentialResponse(
	ctx context.Context, response *CredentialResponse, to *ResponseEncryption,
) (string, error) {
	if s.encryption == nil || to == nil {
		return "", fmt.Errorf("%w: credential encryption is not enabled", ErrPolicy)
	}
	payload, err := json.Marshal(response)
	if err != nil {
		return "", fmt.Errorf("failed to encode the credential response: %w", err)
	}
	kid, _ := to.JWK["kid"].(string)
	token, svcErr := s.encryption.jwe.Encrypt(ctx, payload, &providers.KeyRef{PublicKeyJWK: to.JWK},
		encryptionKeyAlg, jwe.ContentEncAlgorithm(to.Enc), "", kid)
	if svcErr != nil {
		return "", fmt.Errorf("failed to encrypt the credential response: %s", svcErr.Code)
	}
	return token, nil
}
