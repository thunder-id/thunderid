// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package attestation

import (
	"fmt"
	"slices"
	"time"

	"github.com/thunder-id/thunderid/internal/system/jose/jws"
)

// maxAttestedKeys bounds the keys one key attestation may carry.
const maxAttestedKeys = 64

// KeyParams holds what a key attestation is checked against.
type KeyParams struct {
	Anchors *Anchors
	Now     time.Time
	Leeway  time.Duration
	// MaxAge, when set, bounds how old iat may be.
	MaxAge time.Duration
	// RequiredKeyStorage, when set, requires one of these key_storage values.
	RequiredKeyStorage []string
	// RequiredUserAuthentication, when set, requires one of these user_authentication values.
	RequiredUserAuthentication []string
}

// KeyAttestation is a verified key attestation (OpenID4VCI 1.0 Appendix D.1).
type KeyAttestation struct {
	Provider           string
	AttestedKeys       []map[string]interface{}
	KeyStorage         []string
	UserAuthentication []string
	Nonce              string
	thumbprints        []string
}

// VerifyKey verifies a key attestation signed by a trusted wallet provider.
func VerifyKey(token string, p KeyParams) (*KeyAttestation, error) {
	t, err := Decode(token)
	if err != nil {
		return nil, err
	}
	if t.Typ() != TypKeyAttestation {
		return nil, fmt.Errorf("%w: key attestation typ %q", ErrInvalid, t.Typ())
	}
	if _, err := t.VerifyX5C(p.Anchors, p.Now); err != nil {
		return nil, err
	}
	iat, ok := t.Time("iat")
	if !ok {
		return nil, fmt.Errorf("%w: key attestation has no iat", ErrInvalid)
	}
	if p.MaxAge > 0 && iat.Before(p.Now.Add(-p.MaxAge-p.Leeway)) {
		return nil, fmt.Errorf("%w: key attestation is too old", ErrExpired)
	}
	if err := t.checkWindow(p.Now, p.Leeway, false); err != nil {
		return nil, err
	}

	raw, ok := t.Payload["attested_keys"].([]interface{})
	if !ok || len(raw) == 0 || len(raw) > maxAttestedKeys {
		return nil, fmt.Errorf("%w: missing or oversized attested_keys", ErrInvalid)
	}
	ka := &KeyAttestation{
		Provider:           t.String("iss"),
		KeyStorage:         stringList(t.Payload["key_storage"]),
		UserAuthentication: stringList(t.Payload["user_authentication"]),
		Nonce:              t.String("nonce"),
	}
	seen := map[string]bool{}
	for _, entry := range raw {
		jwk, ok := entry.(map[string]interface{})
		if !ok {
			return nil, fmt.Errorf("%w: malformed attested key", ErrInvalid)
		}
		if _, private := jws.ContainsPrivateMember(jwk); private {
			return nil, fmt.Errorf("%w: attested key carries private members", ErrInvalid)
		}
		jkt, err := thumbprint(jwk)
		if err != nil {
			return nil, err
		}
		if seen[jkt] {
			continue
		}
		seen[jkt] = true
		ka.AttestedKeys = append(ka.AttestedKeys, jwk)
		ka.thumbprints = append(ka.thumbprints, jkt)
	}
	if len(p.RequiredKeyStorage) > 0 && !intersects(ka.KeyStorage, p.RequiredKeyStorage) {
		return nil, fmt.Errorf("%w: key storage does not meet the requirement", ErrInvalid)
	}
	if len(p.RequiredUserAuthentication) > 0 && !intersects(ka.UserAuthentication, p.RequiredUserAuthentication) {
		return nil, fmt.Errorf("%w: user authentication does not meet the requirement", ErrInvalid)
	}
	return ka, nil
}

// Attests reports whether jwk is one of the attested keys.
func (k *KeyAttestation) Attests(jwk map[string]interface{}) bool {
	jkt, err := thumbprint(jwk)
	return err == nil && slices.Contains(k.thumbprints, jkt)
}

func stringList(v interface{}) []string {
	raw, _ := v.([]interface{})
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		if s, ok := entry.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func intersects(have, want []string) bool {
	for _, w := range want {
		if slices.Contains(have, w) {
			return true
		}
	}
	return false
}
