// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package mdoc

import (
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"math"
	"math/big"
	"sort"
	"time"

	"github.com/fxamacker/cbor/v2"

	"github.com/thunder-id/thunderid/internal/vc/statuslist"
)

// Signer signs the COSE Sig_structure bytes with the issuer key, returning a raw r||s ES256 signature.
type Signer func(toBeSigned []byte) ([]byte, error)

// IssueParams describes one mdoc to issue.
type IssueParams struct {
	// DocType is the document type, such as eu.europa.ec.eudi.pid.1.
	DocType string
	// Namespace holds every element. The EU PID and proof of age rulebooks use the doctype.
	Namespace string
	// Elements maps each element identifier to its value. A string holding an RFC 3339 full-date is
	// encoded as a CBOR full-date; integral numbers are encoded as integers.
	Elements map[string]interface{}
	// DeviceKey is the holder key the wallet proved possession of.
	DeviceKey *ecdsa.PublicKey
	Signed    time.Time
	// ValidFrom and ValidUntil bound the document's validity.
	ValidFrom  time.Time
	ValidUntil time.Time
	// X5Chain is the issuer certificate chain, leaf first, in DER.
	X5Chain [][]byte
	// Status, when set, references the document's entry in a status list.
	Status *statuslist.Reference
}

// Issue builds the IssuerSigned structure of an mdoc and returns it base64url-encoded without padding,
// as an OpenID4VCI credential response carries it.
func Issue(p IssueParams, sign Signer) (string, error) {
	if p.DocType == "" || p.Namespace == "" || len(p.X5Chain) == 0 || sign == nil {
		return "", fmt.Errorf("%w: doctype, namespace, certificate chain and signer are required", ErrInvalidDocument)
	}
	if !p.ValidUntil.After(p.ValidFrom) {
		return "", fmt.Errorf("%w: validUntil must follow validFrom", ErrInvalidDocument)
	}
	deviceKey, err := coseKeyFromECDSA(p.DeviceKey)
	if err != nil {
		return "", err
	}

	// Digest IDs are a random permutation, so that the IDs of disclosed elements say nothing about which
	// elements are undisclosed (ISO/IEC 18013-5 section 9.1.2.5). Each item also gets a fresh random salt so
	// that a digest reveals nothing about an undisclosed value.
	names := make([]string, 0, len(p.Elements))
	for name := range p.Elements {
		names = append(names, name)
	}
	sort.Strings(names)
	ids, err := randomPermutation(len(names))
	if err != nil {
		return "", err
	}
	items := make([]interface{}, 0, len(names))
	digests := make(map[uint64][]byte, len(names))
	for i, name := range names {
		id := ids[i]
		salt := make([]byte, randomLength)
		if _, err := rand.Read(salt); err != nil {
			return "", fmt.Errorf("failed to generate salt: %w", err)
		}
		itemBytes, err := encMode.Marshal(issuerSignedItem{
			DigestID:          id,
			Random:            salt,
			ElementIdentifier: name,
			ElementValue:      toCBORValue(p.Elements[name]),
		})
		if err != nil {
			return "", fmt.Errorf("%w: element %q: %w", ErrInvalidDocument, name, err)
		}
		wrapped, err := encMode.Marshal(encodedCBOR(itemBytes))
		if err != nil {
			return "", err
		}
		digest := sha256.Sum256(wrapped)
		digests[id] = digest[:]
		items = append(items, encodedCBOR(itemBytes))
	}

	msoBytes, err := encMode.Marshal(mobileSecurityObject{
		Version:         msoVersion,
		DigestAlgorithm: digestAlgorithm,
		ValueDigests:    map[string]map[uint64][]byte{p.Namespace: digests},
		DeviceKeyInfo:   deviceKeyInfo{DeviceKey: deviceKey},
		DocType:         p.DocType,
		ValidityInfo: validityInfo{
			Signed:     tdate(p.Signed),
			ValidFrom:  tdate(p.ValidFrom),
			ValidUntil: tdate(p.ValidUntil),
		},
		Status: toMSOStatus(p.Status),
	})
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidDocument, err)
	}
	payload, err := encMode.Marshal(encodedCBOR(msoBytes))
	if err != nil {
		return "", err
	}
	issuerAuth, err := signCOSE(payload, p.X5Chain, sign)
	if err != nil {
		return "", err
	}

	out, err := encMode.Marshal(map[string]interface{}{
		"nameSpaces": map[string]interface{}{p.Namespace: items},
		"issuerAuth": issuerAuth,
	})
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(out), nil
}

// signCOSE builds a COSE_Sign1 over payload with the ES256 algorithm in the protected header and the
// certificate chain in the unprotected x5chain header (RFC 9360): one certificate as a byte string,
// several as an array.
func signCOSE(payload []byte, chain [][]byte, sign Signer) (coseSign1, error) {
	return signCOSEWithHeaders(map[int]interface{}{coseHeaderAlg: coseAlgES256}, payload, chain, sign)
}

// signCOSEWithHeaders is signCOSE with the given protected header, which must carry the algorithm.
func signCOSEWithHeaders(
	protectedHeader map[int]interface{}, payload []byte, chain [][]byte, sign Signer,
) (coseSign1, error) {
	protected, err := encMode.Marshal(protectedHeader)
	if err != nil {
		return coseSign1{}, err
	}
	var x5chain interface{} = chain[0]
	if len(chain) > 1 {
		certs := make([]interface{}, 0, len(chain))
		for _, c := range chain {
			certs = append(certs, c)
		}
		x5chain = certs
	}
	toBeSigned, err := sigStructure(protected, payload)
	if err != nil {
		return coseSign1{}, err
	}
	sig, err := sign(toBeSigned)
	if err != nil {
		return coseSign1{}, err
	}
	if len(sig) != es256SigLength {
		return coseSign1{}, fmt.Errorf("%w: signer returned %d bytes, want %d",
			ErrInvalidSignature, len(sig), es256SigLength)
	}
	return coseSign1{
		Protected:   protected,
		Unprotected: map[int]interface{}{coseHeaderX5Chain: x5chain},
		Payload:     payload,
		Signature:   sig,
	}, nil
}

// SignCWT signs a CBOR Web Token (RFC 8392) with the ES256 algorithm: a tagged COSE_Sign1 whose payload is
// the claims map, whose protected header names the token's media type (RFC 9596 typ) and the SHA-256
// thumbprint of the signing certificate (RFC 9360 x5t), and whose unprotected header carries the
// certificate chain (x5chain). The thumbprint binds the chain, which sits outside the signature, to what
// is signed. It builds the status list token of an mdoc, which ISO/IEC 18013-5 section 12.3.6.3 requires
// in CWT form.
func SignCWT(claims map[int]interface{}, mediaType string, chain [][]byte, sign Signer) ([]byte, error) {
	if len(chain) == 0 {
		return nil, fmt.Errorf("%w: a certificate chain is required", ErrInvalidSignature)
	}
	payload, err := encMode.Marshal(claims)
	if err != nil {
		return nil, err
	}
	thumbprint := sha256.Sum256(chain[0])
	sign1, err := signCOSEWithHeaders(map[int]interface{}{
		coseHeaderAlg:  coseAlgES256,
		coseHeaderType: mediaType,
		coseHeaderX5T:  []interface{}{coseAlgSHA256, thumbprint[:]},
	}, payload, chain, sign)
	if err != nil {
		return nil, err
	}
	return encMode.Marshal(cbor.Tag{Number: tagCOSESign1, Content: sign1})
}

// toCBORValue converts a JSON-decoded attribute value to its CBOR form.
func toCBORValue(v interface{}) interface{} {
	switch t := v.(type) {
	case string:
		if fullDatePattern.MatchString(t) {
			return cbor.Tag{Number: tagFullDate, Content: t}
		}
		return t
	case float64:
		if t == math.Trunc(t) && math.Abs(t) < 1<<53 {
			return int64(t)
		}
		return t
	case map[string]interface{}:
		out := make(map[string]interface{}, len(t))
		for k, val := range t {
			out[k] = toCBORValue(val)
		}
		return out
	case []interface{}:
		out := make([]interface{}, 0, len(t))
		for _, val := range t {
			out = append(out, toCBORValue(val))
		}
		return out
	default:
		return v
	}
}

func toMSOStatus(ref *statuslist.Reference) *msoStatus {
	if ref == nil {
		return nil
	}
	return &msoStatus{StatusList: &msoStatusList{Idx: uint64(ref.Index), URI: ref.URI}} //nolint:gosec // idx >= 0
}

// randomPermutation returns 0..n-1 in an order drawn from crypto/rand (Fisher-Yates).
func randomPermutation(n int) ([]uint64, error) {
	ids := make([]uint64, n)
	for i := range ids {
		ids[i] = uint64(i)
	}
	for i := n - 1; i > 0; i-- {
		j, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return nil, fmt.Errorf("failed to draw digest IDs: %w", err)
		}
		ids[i], ids[j.Int64()] = ids[j.Int64()], ids[i]
	}
	return ids, nil
}
