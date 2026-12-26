// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package preauthcode

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"time"
)

// Record is the stored state of a pre-authorized code. It is keyed by the SHA-256 digest of the code and does
// not hold it. The offer served by reference (OfferID) does carry the code in clear until it is redeemed,
// withdrawn or expired.
type Record struct {
	// UserID is the user the issuer backend identified before creating the offer; the credential
	// subject of every credential issued through this code.
	UserID string `json:"user_id"`
	// CredentialConfigurationIDs are the credential configuration handles the offer grants; the access
	// token issued for the code carries them as authorization details.
	CredentialConfigurationIDs []string `json:"credential_configuration_ids"`
	// ClientID, when set, restricts redemption to that wallet application.
	ClientID string `json:"client_id,omitempty"`
	// TxCodeHash is the SHA-256 digest of the transaction code the user must enter, empty when the
	// offer requires none. A transaction code is short, so its digest does not hide it from a reader of the
	// store: the limit on wrong attempts and the lifetime of the code are what protect it.
	TxCodeHash string `json:"tx_code_hash,omitempty"`
	// FailedAttempts counts wrong transaction codes presented for this code.
	FailedAttempts int `json:"failed_attempts,omitempty"`
	// MaxAttempts is the number of wrong transaction codes that withdraws this code, as the offer asked for it;
	// empty (a record without one) uses the server's limit, which it can never exceed.
	MaxAttempts int `json:"max_attempts,omitempty"`
	// OfferID is the credential offer served by reference that carries the code in clear (OpenID4VCI 1.0
	// §4.1.3). It is removed with the code's first redemption, when the wallet no longer needs it.
	OfferID string `json:"offer_id,omitempty"`
	// ExpiresAt is when the code can no longer be redeemed.
	ExpiresAt time.Time `json:"expires_at"`
}

// Digest returns the hex SHA-256 digest of a code, a transaction code or an offer id.
func Digest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// MatchesTxCode reports whether txCode is the transaction code the record requires, in constant time.
// A record that requires no transaction code matches only an empty one.
func (r *Record) MatchesTxCode(txCode string) bool {
	if r.TxCodeHash == "" {
		return txCode == ""
	}
	if txCode == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(Digest(txCode)), []byte(r.TxCodeHash)) == 1
}

// AttemptsAllowed returns how many wrong transaction codes withdraw the code: the number the offer asked for,
// or the server's limit when it asked for none or for more than the limit.
func (r *Record) AttemptsAllowed(serverLimit int) int {
	if r.MaxAttempts > 0 && r.MaxAttempts < serverLimit {
		return r.MaxAttempts
	}
	return serverLimit
}
