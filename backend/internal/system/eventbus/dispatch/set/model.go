// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package set

// settings are a dispatcher's settings for the "set" adapter.
type settings struct {
	// ChunkSize is the most entries one SET carries, from 1 to 1,000. Zero means 1,000.
	ChunkSize int `yaml:"chunk_size"`
}

// eventBody is the token revocation event inside a SET.
type eventBody struct {
	Revoked []entry `json:"revoked"`
}

// entry is one revocation: the tokens of one issuer whose claims, named by Format, have the given values, and,
// when OUID is set, whose ouId claim is OUID.
type entry struct {
	Format   string `json:"format"`
	Iss      string `json:"iss"`
	JTI      string `json:"jti,omitempty"`
	TFID     string `json:"tfid,omitempty"`
	Sub      string `json:"sub,omitempty"`
	ClientID string `json:"client_id,omitempty"`
	// Aud is the resource server the scope belongs to, for the scope formats.
	Aud string `json:"aud,omitempty"`
	// Scope is the revoked scope, or for the subject_scope_tree format the root of the revoked subtree.
	Scope string `json:"scope,omitempty"`
	// ScopeDelimiter separates the levels of the subtree, for the subject_scope_tree format.
	ScopeDelimiter string `json:"scope_delimiter,omitempty"`
	// OUID, when set, limits the entry to tokens issued in that organization unit, by their ouId claim.
	OUID string `json:"ou_id,omitempty"`
	// RevokedAt, when set, limits the entry to tokens whose iat is at or before it, in epoch seconds.
	RevokedAt int64 `json:"revoked_at,omitempty"`
	// ExpiresAt is when a receiver may forget the entry, in epoch seconds.
	ExpiresAt int64 `json:"expires_at"`
}
