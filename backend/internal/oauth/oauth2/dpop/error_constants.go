// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package dpop

import "errors"

// ErrInvalidProof indicates the supplied DPoP proof failed validation. All failure
// modes wrap into this single sentinel so callers can map to the invalid_dpop_proof
// error code without inspecting the underlying cause.
var ErrInvalidProof = errors.New("invalid DPoP proof")

// ErrReplayedProof indicates a DPoP proof's jti was already accepted within the window.
var ErrReplayedProof = errors.New("DPoP proof replayed")

// ErrJktMismatch indicates the proof's computed jkt does not match the expected jkt.
var ErrJktMismatch = errors.New("DPoP proof jkt does not match expected jkt")

// ErrUseNonce indicates the proof carries no valid server-provided nonce, so the client has to
// retry with a fresh one (RFC 9449 section 8). The nonce to use comes from IssueNonce.
var ErrUseNonce = errors.New("DPoP proof requires a server-provided nonce")
