// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package mdoc

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"math/big"
	"testing"

	"github.com/fxamacker/cbor/v2"
	"github.com/stretchr/testify/require"
)

func TestRandomPermutationCoversEveryID(t *testing.T) {
	ids, err := randomPermutation(20)
	require.NoError(t, err)
	seen := make(map[uint64]bool, len(ids))
	for _, id := range ids {
		require.Less(t, id, uint64(20))
		seen[id] = true
	}
	require.Len(t, seen, 20)

	none, err := randomPermutation(0)
	require.NoError(t, err)
	require.Empty(t, none)
}

func TestSignCWT(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	sign := func(toBeSigned []byte) ([]byte, error) {
		digest := sha256.Sum256(toBeSigned)
		r, s, err := ecdsa.Sign(rand.Reader, key, digest[:])
		if err != nil {
			return nil, err
		}
		out := make([]byte, es256SigLength)
		r.FillBytes(out[:es256SigLength/2])
		s.FillBytes(out[es256SigLength/2:])
		return out, nil
	}
	chain := [][]byte{{1, 2, 3}}

	claimsIn := map[int]interface{}{2: "https://i/list/1", 65534: 300}
	token, err := SignCWT(claimsIn, "application/statuslist+cwt", chain, sign)
	require.NoError(t, err)

	var tagged cbor.Tag
	require.NoError(t, cbor.Unmarshal(token, &tagged))
	require.EqualValues(t, tagCOSESign1, tagged.Number)
	parts := tagged.Content.([]interface{})
	require.Len(t, parts, 4)

	var protected map[int]interface{}
	require.NoError(t, cbor.Unmarshal(parts[0].([]byte), &protected))
	require.EqualValues(t, coseAlgES256, protected[coseHeaderAlg])
	require.Equal(t, "application/statuslist+cwt", protected[coseHeaderType])
	thumbprint := sha256.Sum256(chain[0])
	wantX5T := []interface{}{int64(coseAlgSHA256), thumbprint[:]}
	require.Equal(t, wantX5T, protected[coseHeaderX5T], "x5t binds the chain")
	require.Equal(t, []byte{1, 2, 3}, parts[1].(map[interface{}]interface{})[uint64(coseHeaderX5Chain)])

	var claims map[int]interface{}
	require.NoError(t, cbor.Unmarshal(parts[2].([]byte), &claims))
	require.Equal(t, "https://i/list/1", claims[2])

	toBeSigned, err := sigStructure(parts[0].([]byte), parts[2].([]byte))
	require.NoError(t, err)
	digest := sha256.Sum256(toBeSigned)
	sig := parts[3].([]byte)
	r, s := new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])
	require.True(t, ecdsa.Verify(&key.PublicKey, digest[:], r, s))

	_, err = SignCWT(nil, "x", nil, sign)
	require.ErrorIs(t, err, ErrInvalidSignature, "a chain is required")
	_, err = SignCWT(nil, "x", chain, func([]byte) ([]byte, error) { return []byte{1}, nil })
	require.ErrorIs(t, err, ErrInvalidSignature, "the signature must be 64 bytes")
}
