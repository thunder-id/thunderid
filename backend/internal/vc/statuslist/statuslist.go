// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package statuslist implements the Token Status List (draft-ietf-oauth-status-list): the compressed
// bit array an issuer publishes so verifiers can learn whether a credential it issued is still valid,
// revoked or suspended, without the issuer learning which credential is checked.
package statuslist

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"math"
)

// Status values (draft-ietf-oauth-status-list section 7.1).
const (
	Valid     uint8 = 0x00
	Invalid   uint8 = 0x01
	Suspended uint8 = 0x02
)

// Bits is the number of bits per status: two, to carry suspension as well as revocation.
const Bits = 2

// TokenType is the typ of a status list token (JWT).
const TokenType = "statuslist+jwt" //nolint:gosec // a media type, not a credential

// MediaType is the content type a status list token is served with.
const MediaType = "application/statuslist+jwt"

// CWTMediaType is the media type of a status list token in CWT form (section 6), the only form ISO/IEC
// 18013-5 section 12.3.6.3 accepts for the status of an mdoc. It is also the COSE typ header of that token.
const CWTMediaType = "application/statuslist+cwt"

// CWT claim keys of a status list token (draft-ietf-oauth-status-list section 6.1).
const (
	CWTClaimStatusList = 65533
	CWTClaimTTL        = 65534
)

// maxDecodedBytes bounds a decompressed list: 2^24 entries of 2 bits.
const maxDecodedBytes = 1 << 22

// ErrInvalid is returned for a malformed list or reference.
var ErrInvalid = errors.New("invalid status list")

// Reference is the status claim of a credential: where its status sits.
type Reference struct {
	Index int    `json:"idx"`
	URI   string `json:"uri"`
}

// Claim returns the status claim of an SD-JWT VC or the status entry of an mdoc MSO.
func (r Reference) Claim() map[string]interface{} {
	return map[string]interface{}{"status_list": map[string]interface{}{"idx": r.Index, "uri": r.URI}}
}

// ParseReference reads a status claim, {"status_list": {"idx": n, "uri": "..."}}. It returns nil when
// the claim names no status list.
func ParseReference(claim interface{}) (*Reference, error) {
	outer, ok := claim.(map[string]interface{})
	if !ok {
		return nil, nil
	}
	inner, ok := outer["status_list"].(map[string]interface{})
	if !ok {
		return nil, nil
	}
	uri, _ := inner["uri"].(string)
	idx, ok := toIndex(inner["idx"])
	if uri == "" || !ok {
		return nil, fmt.Errorf("%w: status_list needs idx and uri", ErrInvalid)
	}
	return &Reference{Index: idx, URI: uri}, nil
}

// toIndex reads a status list index. It is bounded by MaxInt32, far beyond any list Decode accepts, so
// that idx * bits cannot overflow when the status is read.
func toIndex(v interface{}) (int, bool) {
	switch n := v.(type) {
	case float64:
		if n < 0 || n > math.MaxInt32 || n != math.Trunc(n) {
			return 0, false
		}
		return int(n), true
	case int:
		return n, n >= 0 && n <= math.MaxInt32
	case int64:
		return int(n), n >= 0 && n <= math.MaxInt32
	case uint64:
		if n > math.MaxInt32 {
			return 0, false
		}
		return int(n), true
	}
	return 0, false
}

// Compress builds the compressed bit array of a list of size entries, all valid but those in statuses:
// the bit array (section 4.1, least significant bits first), ZLIB compressed. A CWT status list token
// carries these bytes as they are.
func Compress(size int, statuses map[int]uint8) ([]byte, error) {
	raw := make([]byte, (size*Bits+7)/8)
	for idx, status := range statuses {
		if idx < 0 || idx >= size {
			return nil, fmt.Errorf("%w: index %d outside list of %d", ErrInvalid, idx, size)
		}
		if status > 3 {
			return nil, fmt.Errorf("%w: status %d does not fit %d bits", ErrInvalid, status, Bits)
		}
		bit := idx * Bits
		raw[bit/8] |= status << (bit % 8)
	}
	var buf bytes.Buffer
	w, err := zlib.NewWriterLevel(&buf, zlib.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(raw); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Encode builds the lst value of a JWT status list token: the compressed list (see Compress), base64url
// encoded.
func Encode(size int, statuses map[int]uint8) (string, error) {
	compressed, err := Compress(size, statuses)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(compressed), nil
}

// List is a decoded status list.
type List struct {
	bits int
	raw  []byte
}

// Decode decodes the lst value of a list with the given bits per status.
func Decode(lst string, bits int) (*List, error) {
	if bits != 1 && bits != 2 && bits != 4 && bits != 8 {
		return nil, fmt.Errorf("%w: bits must be 1, 2, 4 or 8", ErrInvalid)
	}
	compressed, err := base64.RawURLEncoding.DecodeString(lst)
	if err != nil {
		return nil, fmt.Errorf("%w: lst encoding", ErrInvalid)
	}
	r, err := zlib.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, fmt.Errorf("%w: lst compression", ErrInvalid)
	}
	defer func() { _ = r.Close() }()
	raw, err := io.ReadAll(io.LimitReader(r, maxDecodedBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: lst compression", ErrInvalid)
	}
	if len(raw) > maxDecodedBytes {
		return nil, fmt.Errorf("%w: list too large", ErrInvalid)
	}
	return &List{bits: bits, raw: raw}, nil
}

// Status returns the status at idx. The index is compared with the list length before it is multiplied,
// so a huge index cannot overflow into a negative bit offset.
func (l *List) Status(idx int) (uint8, error) {
	if idx < 0 || idx >= len(l.raw)*8/l.bits {
		return 0, fmt.Errorf("%w: index %d outside the list", ErrInvalid, idx)
	}
	bit := idx * l.bits
	mask := byte(1<<l.bits) - 1
	return (l.raw[bit/8] >> (bit % 8)) & mask, nil
}
