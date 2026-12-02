// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package set

const (
	adapterName         = "set"
	contentTypeSecEvent = "application/secevent+jwt"
	// maxChunkSize caps the entries in one SET, which keeps a large change within common request size limits.
	maxChunkSize = 1000
	// defaultRevocationEventType names the token revocation event when the dispatcher's settings don't.
	defaultRevocationEventType = "urn:thunderid:secevent:token-revocation:v1"

	claimAudience    = "aud"
	claimTransaction = "txn"
	claimEvents      = "events"

	formatJWTID            = "jwt_id"
	formatTokenFamily      = "token_family"
	formatSubject          = "subject"
	formatClientID         = "client_id"
	formatSubjectScope     = "subject_scope"
	formatSubjectScopeTree = "subject_scope_tree"
	formatScope            = "scope"
)
