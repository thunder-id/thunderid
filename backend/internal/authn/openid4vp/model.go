// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package openid4vp implements an OpenID4VP verifier and the authentication service for authentication via OpenID4VP.
package openid4vp

import (
	"crypto/ecdsa"
	"slices"
	"time"

	"github.com/thunder-id/thunderid/internal/vc/presentation"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// policy is the verification policy applied to a presentation.
type policy struct {
	ExpectedVCT     string
	Audience        string
	RequestedClaims []string
	MandatoryClaims []string
	Leeway          time.Duration
	// KeyBindingMaxAge rejects KB-JWTs older than this (replay protection). 0 = disabled.
	KeyBindingMaxAge time.Duration
	// EnforceKeyBinding requires a Key Binding JWT proving holder possession.
	EnforceKeyBinding bool
	// ClaimValues constrains specific claims to an allowed set of values.
	ClaimValues map[string][]string
}

// verifiedCredential is the raw output of an SD-JWT VC verification, before policy enforcement.
type verifiedCredential struct {
	// ConnectionID is the credential issuer connection whose certificates and issuer matched.
	ConnectionID   string
	Issuer         string
	VCT            string
	Claims         map[string]interface{}
	DisclosedPaths []string
}

// VerifiedPresentation is the result of a successful presentation verification.
type VerifiedPresentation struct {
	// DefinitionID is the stable uuid of the presentation definition that was verified.
	DefinitionID string
	// ConnectionID is the credential issuer connection that authenticated the credential.
	ConnectionID string
	// Issuer is the credential issuer of that connection.
	Issuer string
	// SubjectClaim names the claim whose value is Subject. It is empty when the definition cannot sign users in.
	SubjectClaim string
	// Subject is the value of the subject claim, the holder's identifier within Issuer.
	Subject string
	Claims  map[string]interface{}
}

// LinkedSubject returns the subject a link records for a holder. The claim name keeps the values of one
// subject claim from matching links recorded under another when a connection's subject claim changes.
func LinkedSubject(claim, value string) string {
	return claim + ":" + value
}

// issuerTrust is a credential issuer connection the definition trusts.
type issuerTrust struct {
	connectionID string
	// issuer is the connection's credential issuer identifier, which the leaf certificate must name and a
	// credential's iss, when present, must equal.
	issuer string
	store  *trustAnchorStore
}

// presentationDefinition describes a single, named presentation request the verifier can serve.
// Optional fields fall back to the engine defaults supplied by the Service.
type presentationDefinition struct {
	handle string
	id     string
	// canSignIn reports whether the definition can sign users in, with subjectClaim naming the claim that
	// identifies the holder.
	canSignIn    bool
	subjectClaim string
	DCQL         dcqlConfig
	policy       policy
	// issuers are the resolved issuer connections; complete reports whether every trusted issuer resolved.
	issuers  []issuerTrust
	complete bool
}

// dtoToDefinition converts a managed presentation definition DTO and its resolved issuers into the verifier
// engine's representation, building the trust of each issuer with trustOf.
func dtoToDefinition(
	dto presentation.PresentationDefinitionDTO, resolved *presentation.ResolvedIssuers,
	trustOf func(*providers.IDPDTO) (*issuerTrust, error), clientID string, enforceKB bool,
) (*presentationDefinition, error) {
	issuers := make([]issuerTrust, 0, len(resolved.Issuers))
	var keyIDs []string
	keyIDsComplete := true
	for _, conn := range resolved.Issuers {
		trust, err := trustOf(conn)
		if err != nil {
			return nil, err
		}
		issuers = append(issuers, *trust)
		ids := trust.store.keyIDs()
		if ids == nil {
			keyIDsComplete = false
		}
		for _, id := range ids {
			if !slices.Contains(keyIDs, id) {
				keyIDs = append(keyIDs, id)
			}
		}
	}
	if !keyIDsComplete {
		keyIDs = nil
	}
	allClaims := dto.RequestedClaims
	if len(allClaims) == 0 {
		allClaims = slices.Concat(dto.MandatoryClaims, dto.OptionalClaims)
	}
	return &presentationDefinition{
		handle:       dto.Handle,
		id:           dto.ID,
		canSignIn:    resolved.CanSignIn,
		subjectClaim: resolved.SubjectClaim,
		DCQL: dcqlConfig{
			CredentialID:           dto.Handle,
			VCT:                    dto.VCT,
			Claims:                 allClaims,
			ClaimValues:            dto.ClaimValues,
			TrustedAuthorityKeyIDs: keyIDs,
		},
		policy: policy{
			ExpectedVCT:       dto.VCT,
			Audience:          clientID,
			RequestedClaims:   allClaims,
			MandatoryClaims:   dto.MandatoryClaims,
			EnforceKeyBinding: enforceKB,
			ClaimValues:       dto.ClaimValues,
		},
		issuers:  issuers,
		complete: resolved.Complete,
	}, nil
}

// dcqlConfig describes the credential query to build.
type dcqlConfig struct {
	CredentialID string
	VCT          string
	Claims       []string
	// ClaimValues maps a claim path to its allowed values (DCQL "values").
	ClaimValues map[string][]string
	// TrustedAuthorityKeyIDs holds the trust anchors' base64url SubjectKeyIds, emitted as DCQL trusted_authorities.
	TrustedAuthorityKeyIDs []string
}

// dcqlQuery is the OpenID4VP Digital Credentials Query Language query object.
type dcqlQuery struct {
	Credentials []dcqlCredential `json:"credentials"`
}

// dcqlCredential is a single credential query.
type dcqlCredential struct {
	ID                 string             `json:"id"`
	Format             string             `json:"format"`
	Meta               *dcqlMeta          `json:"meta,omitempty"`
	Claims             []dcqlClaim        `json:"claims,omitempty"`
	TrustedAuthorities []trustedAuthority `json:"trusted_authorities,omitempty"`
}

// trustedAuthority is a per-credential-query trust constraint (OpenID4VP 1.0).
type trustedAuthority struct {
	Type   string   `json:"type"`
	Values []string `json:"values"`
}

// dcqlMeta carries format-specific matching metadata.
type dcqlMeta struct {
	VCTValues []string `json:"vct_values,omitempty"`
}

// dcqlClaim selects a single claim by its path.
type dcqlClaim struct {
	Path   []interface{} `json:"path"`
	Values []interface{} `json:"values,omitempty"`
}

// requestConfig is the static (config-driven) part of the OpenID4VP request.
type requestConfig struct {
	ClientID          string
	ResponseURI       string
	ResponseMode      string
	Audience          string
	Validity          time.Duration
	DCQL              dcqlConfig
	ResponseEncValues []string
	// VerifierInfo is passed through opaquely; obtaining it is part of RP onboarding.
	VerifierInfo []interface{}
}

// requestParams is the per-request dynamic input to the request object builder.
type requestParams struct {
	Nonce          string
	State          string
	EphemeralKey   *ecdsa.PublicKey
	EphemeralKeyID string
	IssuedAt       time.Time
}

// authorizationResponse is the decrypted direct_post.jwt body returned by the wallet.
type authorizationResponse struct {
	State         string
	Presentations map[string][]string
}

// serviceConfig is the engine-level configuration of the OpenID4VP verifier.
// Credential-specific values live on the presentationDefinition.
type serviceConfig struct {
	RequestURIBase        string
	ResponseURIBase       string
	EphemeralKeyID        string
	ResponseEncValues     []string
	RequestAudience       string
	RequestValidity       time.Duration
	TTL                   time.Duration
	Leeway                time.Duration
	KeyBindingMaxAge      time.Duration
	ResultRedirectURIBase string
	ResultTokenValidity   time.Duration
	// VerifierInfo is attached to every signed request object (e.g. a registration certificate JWT).
	VerifierInfo      []interface{}
	EnforceKeyBinding bool
}

// Initiation is what the client needs to render the QR / deep link.
type Initiation struct {
	State      string
	ClientID   string
	RequestURI string
	// WalletURI is the pre-computed openid4vp:// deep link for the wallet.
	WalletURI string
	// ExpiresAt is when the request state expires.
	ExpiresAt time.Time
}

// Status is the lifecycle status of an OpenID4VP request.
type Status string

// Status values reported by the engine and consumed by callers (flow executor,
// RP-facing status endpoint).
const (
	StatusPending   Status = "PENDING"
	StatusCompleted Status = "COMPLETED"
	StatusFailed    Status = "FAILED"
	StatusExpired   Status = "EXPIRED"
)

// RequestState is the short-lived per-request state correlated by State.
type RequestState struct {
	State         string
	DefinitionID  string
	Nonce         string
	EphemeralKey  *ecdsa.PrivateKey
	ClientID      string
	RequestURI    string
	Status        Status
	Result        *VerifiedPresentation
	FailureReason string
	ExpiresAt     time.Time
	// ResultToken is a signed JWT result token, set by GetResult when Status==StatusCompleted.
	ResultToken string
}
