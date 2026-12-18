// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package clientauth

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/thunder-id/thunderid/internal/cert"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/jti"
	"github.com/thunder-id/thunderid/internal/openid4vc"
	"github.com/thunder-id/thunderid/internal/system/jose/attestation"
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// attestationJTINamespace identifies client attestation proofs of possession in the JTI replay store.
const attestationJTINamespace = "client_attestation_pop"

// defaultMaxPoPAge bounds the age of a client attestation proof of possession when none is configured.
const defaultMaxPoPAge = 5 * time.Minute

// validateClientAttestation authenticates a wallet instance by its client attestation and proof of
// possession (draft-ietf-oauth-attestation-based-client-auth): the attestation chains to a wallet provider
// trusted for the client's project, or is signed with a key the client registration lists; it names the
// client; the proof is signed with the attested instance key, addressed to this server and used once.
func validateClientAttestation(ctx context.Context,
	oauthApp *providers.OAuthClient,
	jtiStore jti.JTIStoreInterface,
	issuer, clientID, clientAttestation, pop string,
	assertionCfg engineconfig.ClientAssertionConfig,
	jwtLeeway int64,
) error {
	// The wallet client's project decides which wallet providers it trusts: its own list when the
	// project sets one, otherwise the deployment's. A project's providers never apply to another's client.
	anchors, fromSettings, err := openid4vc.WalletProviderAnchorsForProject(ctx, openid4vc.ProjectOfOU(ctx,
		oauthApp.OUID))
	if !fromSettings {
		anchors, err = attestation.ParseAnchors(assertionCfg.Attestation.TrustedCertificates)
	}
	if err != nil {
		return fmt.Errorf("wallet provider trust anchors: %w", err)
	}
	maxAge := defaultMaxPoPAge
	if assertionCfg.Attestation.MaxPoPAge > 0 {
		maxAge = time.Duration(assertionCfg.Attestation.MaxPoPAge) * time.Second
	}

	verified, err := attestation.VerifyClient(clientAttestation, pop, attestation.ClientParams{
		Anchors:      anchors,
		ProviderKeys: registeredProviderKeys(oauthApp),
		Audience:     issuer,
		ClientID:     clientID,
		Now:          time.Now(),
		Leeway:       time.Duration(jwtLeeway) * time.Second,
		MaxPoPAge:    maxAge,
	})
	if err != nil {
		return err
	}

	inserted, err := jtiStore.RecordJTI(ctx, attestationJTINamespace, clientID+":"+verified.PoPJTI,
		verified.PoPExpiry)
	if err != nil {
		return fmt.Errorf("failed to record client attestation PoP jti: %w", err)
	}
	if !inserted {
		return fmt.Errorf("client attestation PoP replay detected")
	}
	return nil
}

// registeredProviderKeys resolves a wallet provider key by kid from the inline JWKS of the client
// registration, for attestations without x5c. A client without an inline JWKS has none.
func registeredProviderKeys(oauthApp *providers.OAuthClient) func(string) (map[string]interface{}, error) {
	if oauthApp.Certificate == nil || oauthApp.Certificate.Type != cert.CertificateTypeJWKS {
		return nil
	}
	return func(kid string) (map[string]interface{}, error) {
		var jwks struct {
			Keys []map[string]interface{} `json:"keys"`
		}
		if err := json.Unmarshal([]byte(oauthApp.Certificate.Value), &jwks); err != nil {
			return nil, fmt.Errorf("invalid JWKS certificate format: %w", err)
		}
		for _, key := range jwks.Keys {
			if k, _ := key["kid"].(string); k == kid {
				return key, nil
			}
		}
		return nil, nil
	}
}
