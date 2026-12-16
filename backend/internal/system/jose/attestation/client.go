// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package attestation

import (
	"fmt"
	"time"
)

// ClientParams holds what a client attestation and its proof of possession are checked against.
type ClientParams struct {
	// Anchors are the trusted wallet provider certificates, for an attestation carrying x5c.
	Anchors *Anchors
	// ProviderKeys, when set, resolves a wallet provider key by kid for an attestation without x5c,
	// such as one signed with a key the client registration lists.
	ProviderKeys func(kid string) (map[string]interface{}, error)
	// Audience is the authorization server's issuer identifier, the PoP's expected aud.
	Audience string
	// ClientID, when set, is the client the request names; the attestation's sub must equal it.
	ClientID string
	// Now is the verification time.
	Now time.Time
	// Leeway tolerates clock skew.
	Leeway time.Duration
	// MaxPoPAge bounds how old the PoP's iat may be.
	MaxPoPAge time.Duration
	// Nonce, when set, must be the PoP's nonce claim.
	Nonce string
}

// ClientAttestation is a verified client attestation.
type ClientAttestation struct {
	// ClientID is the attested client, the attestation's sub.
	ClientID string
	// Provider is the wallet provider, the attestation's iss.
	Provider string
	// ConfirmationKey is the instance key the PoP is signed with (cnf.jwk).
	ConfirmationKey map[string]interface{}
	// PoPJTI and PoPExpiry let the caller record the PoP against replay.
	PoPJTI    string
	PoPExpiry time.Time
}

// SubjectOf returns the client an undecoded attestation names, without verifying it.
func SubjectOf(attestation string) (string, error) {
	t, err := Decode(attestation)
	if err != nil {
		return "", err
	}
	sub := t.String("sub")
	if sub == "" {
		return "", fmt.Errorf("%w: missing sub", ErrInvalid)
	}
	return sub, nil
}

// VerifyClient verifies a client attestation and its proof of possession
// (draft-ietf-oauth-attestation-based-client-auth section 5): the attestation is signed by a trusted
// wallet provider, unexpired, names the client and carries the instance key; the PoP is signed by that
// key, issued by the client for this server, and fresh.
func VerifyClient(attestation, pop string, p ClientParams) (*ClientAttestation, error) {
	if attestation == "" || pop == "" {
		return nil, fmt.Errorf("%w: both %s and %s are required", ErrInvalid,
			HeaderClientAttestation, HeaderClientAttestationPoP)
	}
	att, err := Decode(attestation)
	if err != nil {
		return nil, err
	}
	if att.Typ() != TypClientAttestation {
		return nil, fmt.Errorf("%w: attestation typ %q", ErrInvalid, att.Typ())
	}
	if err := verifyProviderSignature(att, p.Anchors, p.ProviderKeys, p.Now); err != nil {
		return nil, err
	}
	if err := att.checkWindow(p.Now, p.Leeway, true); err != nil {
		return nil, err
	}
	sub := att.String("sub")
	if sub == "" || (p.ClientID != "" && sub != p.ClientID) {
		return nil, fmt.Errorf("%w: attestation sub does not name the client", ErrInvalid)
	}
	cnf, _ := att.Payload["cnf"].(map[string]interface{})
	jwk, _ := cnf["jwk"].(map[string]interface{})
	if len(jwk) == 0 {
		return nil, fmt.Errorf("%w: attestation has no cnf.jwk", ErrInvalid)
	}

	proof, err := Decode(pop)
	if err != nil {
		return nil, err
	}
	if proof.Typ() != TypClientAttestationPoP {
		return nil, fmt.Errorf("%w: PoP typ %q", ErrInvalid, proof.Typ())
	}
	if err := proof.VerifyWithJWK(jwk); err != nil {
		return nil, err
	}
	if proof.String("iss") != sub {
		return nil, fmt.Errorf("%w: PoP iss is not the client", ErrInvalid)
	}
	if !audienceContains(proof.Payload["aud"], p.Audience) {
		return nil, fmt.Errorf("%w: PoP aud is not this server", ErrInvalid)
	}
	jti := proof.String("jti")
	if jti == "" {
		return nil, fmt.Errorf("%w: PoP has no jti", ErrInvalid)
	}
	iat, ok := proof.Time("iat")
	if !ok {
		return nil, fmt.Errorf("%w: PoP has no iat", ErrInvalid)
	}
	if p.MaxPoPAge > 0 && iat.Before(p.Now.Add(-p.MaxPoPAge-p.Leeway)) {
		return nil, fmt.Errorf("%w: PoP is too old", ErrExpired)
	}
	if err := proof.checkWindow(p.Now, p.Leeway, false); err != nil {
		return nil, err
	}
	if p.Nonce != "" && proof.String("nonce") != p.Nonce {
		return nil, fmt.Errorf("%w: PoP nonce mismatch", ErrInvalid)
	}

	expiry := iat.Add(p.MaxPoPAge + p.Leeway)
	if exp, ok := proof.Time("exp"); ok && exp.Add(p.Leeway).After(expiry) {
		expiry = exp.Add(p.Leeway)
	}
	return &ClientAttestation{
		ClientID:        sub,
		Provider:        att.String("iss"),
		ConfirmationKey: jwk,
		PoPJTI:          jti,
		PoPExpiry:       expiry,
	}, nil
}

// verifyProviderSignature verifies a wallet provider's signature: with its x5c chain against the
// anchors, else with the key the resolver returns for its kid.
func verifyProviderSignature(
	t *Token, anchors *Anchors, keys func(string) (map[string]interface{}, error), now time.Time,
) error {
	if t.HasX5C() {
		_, err := t.VerifyX5C(anchors, now)
		return err
	}
	kid, _ := t.Header["kid"].(string)
	if keys == nil || kid == "" {
		return fmt.Errorf("%w: no x5c and no registered provider key", ErrUntrusted)
	}
	jwk, err := keys(kid)
	if err != nil || jwk == nil {
		return fmt.Errorf("%w: unknown provider key %q", ErrUntrusted, kid)
	}
	return t.VerifyWithJWK(jwk)
}

func audienceContains(aud interface{}, want string) bool {
	switch v := aud.(type) {
	case string:
		return v == want
	case []interface{}:
		for _, entry := range v {
			if s, ok := entry.(string); ok && s == want {
				return true
			}
		}
	}
	return false
}
