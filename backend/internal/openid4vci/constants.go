// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vci

import "time"

// Pre-authorized credential offer limits.
const (
	// defaultPreAuthorizedCodeTTL bounds how long a pre-authorized code can be redeemed when the deployment
	// configures no lifetime.
	defaultPreAuthorizedCodeTTL = 5 * time.Minute
	// defaultTxCodeLength is the transaction code length when the request asks for one without a length.
	defaultTxCodeLength = 6
	// minTxCodeLength and maxTxCodeLength bound the transaction code length a request may ask for.
	minTxCodeLength = 4
	maxTxCodeLength = 12
	// maxTxCodeDescriptionLength is the longest transaction code description, in characters (OpenID4VCI 1.0
	// section 4.1.1).
	maxTxCodeDescriptionLength = 300
	// maxOfferedCredentialConfigurations bounds how many credential configurations one offer grants.
	maxOfferedCredentialConfigurations = 16
	// maxPreAuthorizedOfferRequestBytes bounds the request body size.
	maxPreAuthorizedOfferRequestBytes = 64 << 10
)

// Transaction code input modes (OpenID4VCI 1.0 section 4.1.1) and the characters each draws from. The text
// alphabet leaves out look-alike characters, since the user copies the code by hand.
const (
	txCodeInputModeNumeric = "numeric"
	txCodeInputModeText    = "text"
	txCodeNumericAlphabet  = "0123456789"
	txCodeTextAlphabet     = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
)

// mdocAlgES256 is the COSE algorithm identifier of ES256, which mso_mdoc metadata lists.
const mdocAlgES256 = -7

// Proof types (OpenID4VCI 1.0 Appendix F).
const (
	proofTypeJWT         = "jwt"
	proofTypeAttestation = "attestation"
	// keyAttestationHeader is the proof JWT header carrying a key attestation (Appendix F.1).
	keyAttestationHeader = "key_attestation"
)
