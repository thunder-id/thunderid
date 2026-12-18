// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package statuslist

import (
	"encoding/base64"
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRoundTrip(t *testing.T) {
	lst, err := Encode(1<<17, map[int]uint8{0: Invalid, 3: Suspended, 1000: Invalid, 131071: Suspended})
	require.NoError(t, err)
	require.Less(t, len(lst), 200, "a sparse list compresses well")

	l, err := Decode(lst, Bits)
	require.NoError(t, err)
	want := map[int]uint8{0: Invalid, 1: Valid, 2: Valid, 3: Suspended, 1000: Invalid, 131071: Suspended}
	for idx, want := range want {
		got, err := l.Status(idx)
		require.NoError(t, err)
		require.Equalf(t, want, got, "idx %d", idx)
	}
	_, err = l.Status(1 << 17)
	require.ErrorIs(t, err, ErrInvalid)
	// An index whose bit offset overflows int must be refused, not panic.
	_, err = l.Status(math.MaxInt64/Bits + 1)
	require.ErrorIs(t, err, ErrInvalid)
}

// The draft's 1-bit example (section 4.1): statuses 1,0,0,1,1,1,0,1 / 1,1,0,0,0,1,0,1 encode as
// bytes 0xB9 0xA3, lst "eNrbuRgAAhcBXQ".
func TestDraftExampleOneBit(t *testing.T) {
	l, err := Decode("eNrbuRgAAhcBXQ", 1)
	require.NoError(t, err)
	want := []uint8{1, 0, 0, 1, 1, 1, 0, 1, 1, 1, 0, 0, 0, 1, 0, 1}
	for idx, w := range want {
		got, err := l.Status(idx)
		require.NoError(t, err)
		require.Equalf(t, w, got, "idx %d", idx)
	}
}

func TestReference(t *testing.T) {
	ref := Reference{Index: 42, URI: "https://issuer.example/statuslists/1"}
	claim := map[string]interface{}{"status_list": map[string]interface{}{"idx": float64(42), "uri": ref.URI}}
	got, err := ParseReference(claim)
	require.NoError(t, err)
	require.Equal(t, &ref, got)

	none, err := ParseReference(nil)
	require.NoError(t, err)
	require.Nil(t, none)

	for _, idx := range []interface{}{-1, float64(1 << 62), 1.5, int64(math.MaxInt32) + 1, uint64(math.MaxUint64)} {
		_, err = ParseReference(map[string]interface{}{"status_list": map[string]interface{}{"idx": idx, "uri": "x"}})
		require.ErrorIsf(t, err, ErrInvalid, "idx %v", idx)
	}
}

func TestEncodeRejects(t *testing.T) {
	_, err := Encode(8, map[int]uint8{8: Invalid})
	require.ErrorIs(t, err, ErrInvalid)
	_, err = Decode("!!", 2)
	require.ErrorIs(t, err, ErrInvalid)
	_, err = Decode("eNrbuRgAAhcBXQ", 3)
	require.ErrorIs(t, err, ErrInvalid)
}

// Compress gives the bytes a CWT token carries, Encode their base64url form for a JWT.
func TestCompressMatchesEncode(t *testing.T) {
	statuses := map[int]uint8{0: Invalid, 7: Suspended, 4095: Invalid}
	compressed, err := Compress(4096, statuses)
	require.NoError(t, err)
	lst, err := Encode(4096, statuses)
	require.NoError(t, err)
	require.Equal(t, base64.RawURLEncoding.EncodeToString(compressed), lst)

	_, err = Compress(8, map[int]uint8{8: Invalid})
	require.ErrorIs(t, err, ErrInvalid)
	_, err = Compress(8, map[int]uint8{0: 4})
	require.ErrorIs(t, err, ErrInvalid)
}
