// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package mdoc issues and verifies ISO/IEC 18013-5 mobile documents (mdoc) in the mso_mdoc format of
// OpenID4VCI 1.0 and OpenID4VP 1.0: issuer-signed items, the Mobile Security Object (MSO) signed with
// COSE_Sign1, and the device response a wallet presents, authenticated over an OpenID4VP session
// transcript. Only ES256 on P-256 and SHA-256 digests are supported, as HAIP 1.0 requires.
package mdoc

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"time"

	"github.com/fxamacker/cbor/v2"
)

// Format is the OpenID4VC credential format identifier of an mdoc.
const Format = "mso_mdoc"

// COSE and CBOR constants (RFC 9052, RFC 9053, RFC 9360, RFC 9596, RFC 8949, RFC 8943, ISO/IEC 18013-5).
const (
	coseAlgES256      = -7
	coseHeaderAlg     = 1
	coseHeaderType    = 16
	coseHeaderX5Chain = 33
	coseHeaderX5T     = 34
	coseAlgSHA256     = -16
	coseKeyKty        = 1
	coseKeyCrv        = -1
	coseKeyX          = -2
	coseKeyY          = -3
	coseKtyEC2        = 2
	coseCrvP256       = 1

	tagEncodedCBOR = 24
	tagTDate       = 0
	tagCOSESign1   = 18
	tagFullDate    = 1004

	msoVersion      = "1.0"
	digestAlgorithm = "SHA-256"
	sigContext      = "Signature1"
	p256CoordLength = 32
	es256SigLength  = 64
	// randomLength is the salt length of an issuer-signed item; ISO/IEC 18013-5 requires at least 16 bytes.
	randomLength = 24
)

// Errors returned by the package.
var (
	ErrInvalidDocument  = errors.New("mdoc: invalid document")
	ErrInvalidSignature = errors.New("mdoc: invalid signature")
	ErrNotValid         = errors.New("mdoc: document expired or not yet valid")
)

// fullDatePattern matches an RFC 3339 full-date, which is encoded as a CBOR full-date (tag 1004).
var fullDatePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

var (
	encMode cbor.EncMode
	decMode cbor.DecMode
)

func init() {
	var err error
	if encMode, err = cbor.CoreDetEncOptions().EncMode(); err != nil {
		panic(err)
	}
	// Duplicate map keys are refused (RFC 8949 section 5.6): a presentation must not decode to values
	// other than those an issuer or device signed.
	if decMode, err = (cbor.DecOptions{
		DupMapKey:        cbor.DupMapKeyEnforcedAPF,
		MaxNestedLevels:  32,
		MaxArrayElements: 4096,
		MaxMapPairs:      4096,
	}).DecMode(); err != nil {
		panic(err)
	}
}

// issuerSignedItem is one issuer-signed data element (ISO/IEC 18013-5 section 8.3.2.1.2.2).
type issuerSignedItem struct {
	DigestID          uint64      `cbor:"digestID"`
	Random            []byte      `cbor:"random"`
	ElementIdentifier string      `cbor:"elementIdentifier"`
	ElementValue      interface{} `cbor:"elementValue"`
}

// mobileSecurityObject is the issuer-signed MSO (ISO/IEC 18013-5 section 9.1.2.4).
type mobileSecurityObject struct {
	Version         string                       `cbor:"version"`
	DigestAlgorithm string                       `cbor:"digestAlgorithm"`
	ValueDigests    map[string]map[uint64][]byte `cbor:"valueDigests"`
	DeviceKeyInfo   deviceKeyInfo                `cbor:"deviceKeyInfo"`
	DocType         string                       `cbor:"docType"`
	ValidityInfo    validityInfo                 `cbor:"validityInfo"`
	// Status references the document's entry in a Token Status List (draft-ietf-oauth-status-list
	// section 6.3), when the issuer publishes one.
	Status *msoStatus `cbor:"status,omitempty"`
}

type msoStatus struct {
	StatusList *msoStatusList `cbor:"status_list,omitempty"`
}

type msoStatusList struct {
	Idx uint64 `cbor:"idx"`
	URI string `cbor:"uri"`
}

type deviceKeyInfo struct {
	DeviceKey map[int]interface{} `cbor:"deviceKey"`
}

type validityInfo struct {
	Signed     interface{} `cbor:"signed"`
	ValidFrom  interface{} `cbor:"validFrom"`
	ValidUntil interface{} `cbor:"validUntil"`
}

// coseSign1 is an untagged COSE_Sign1 structure (RFC 9052 section 4.2).
type coseSign1 struct {
	_           struct{} `cbor:",toarray"` //nolint:revive // fxamacker/cbor reads toarray from the blank field
	Protected   []byte
	Unprotected map[int]interface{}
	Payload     []byte
	Signature   []byte
}

// tdate encodes a time as a CBOR tdate (tag 0) without fractional seconds, as ISO/IEC 18013-5 requires.
func tdate(t time.Time) cbor.Tag {
	return cbor.Tag{Number: tagTDate, Content: t.UTC().Truncate(time.Second).Format(time.RFC3339)}
}

// parseTDate reads a tdate, accepting the time the decoder may already have produced.
func parseTDate(v interface{}) (time.Time, error) {
	switch t := v.(type) {
	case time.Time:
		return t, nil
	case cbor.Tag:
		if s, ok := t.Content.(string); ok && t.Number == tagTDate {
			return time.Parse(time.RFC3339, s)
		}
	case string:
		return time.Parse(time.RFC3339, t)
	}
	return time.Time{}, fmt.Errorf("%w: malformed tdate", ErrInvalidDocument)
}

// encodedCBOR wraps CBOR bytes in tag 24 (encoded CBOR data item).
func encodedCBOR(b []byte) cbor.Tag {
	return cbor.Tag{Number: tagEncodedCBOR, Content: b}
}

// sigStructure returns the bytes signed by a COSE_Sign1 (RFC 9052 section 4.4).
func sigStructure(protected, payload []byte) ([]byte, error) {
	return encMode.Marshal([]interface{}{sigContext, protected, []byte{}, payload})
}

// coseKeyFromECDSA encodes a P-256 public key as a COSE_Key.
func coseKeyFromECDSA(pub *ecdsa.PublicKey) (map[int]interface{}, error) {
	if pub == nil || pub.Curve != elliptic.P256() {
		return nil, fmt.Errorf("%w: device key must be P-256", ErrInvalidDocument)
	}
	raw, err := pub.ECDH()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidDocument, err)
	}
	b := raw.Bytes() // 0x04 || X || Y
	return map[int]interface{}{
		coseKeyKty: coseKtyEC2,
		coseKeyCrv: coseCrvP256,
		coseKeyX:   b[1 : 1+p256CoordLength],
		coseKeyY:   b[1+p256CoordLength:],
	}, nil
}

// ecdsaFromCOSEKey decodes a P-256 COSE_Key.
func ecdsaFromCOSEKey(key map[int]interface{}) (*ecdsa.PublicKey, error) {
	if toInt(key[coseKeyKty]) != coseKtyEC2 || toInt(key[coseKeyCrv]) != coseCrvP256 {
		return nil, fmt.Errorf("%w: device key must be an EC2 P-256 key", ErrInvalidDocument)
	}
	x, okX := key[coseKeyX].([]byte)
	y, okY := key[coseKeyY].([]byte)
	if !okX || !okY || len(x) != p256CoordLength || len(y) != p256CoordLength {
		return nil, fmt.Errorf("%w: malformed device key", ErrInvalidDocument)
	}
	pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), append(append([]byte{4}, x...), y...))
	if err != nil {
		return nil, fmt.Errorf("%w: device key is not on P-256: %w", ErrInvalidDocument, err)
	}
	return pub, nil
}

func toInt(v interface{}) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case uint64:
		if n <= 1<<62 {
			return int64(n)
		}
	case int:
		return int64(n)
	}
	return 0
}

// verifyES256 verifies a raw r||s ES256 signature over msg.
func verifyES256(pub *ecdsa.PublicKey, msg, sig []byte) bool {
	if len(sig) != es256SigLength {
		return false
	}
	digest := sha256.Sum256(msg)
	r := new(big.Int).SetBytes(sig[:es256SigLength/2])
	s := new(big.Int).SetBytes(sig[es256SigLength/2:])
	return ecdsa.Verify(pub, digest[:], r, s)
}
