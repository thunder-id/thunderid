// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package mdoc

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"math"
	"time"

	"github.com/fxamacker/cbor/v2"

	"github.com/thunder-id/thunderid/internal/vc/statuslist"
)

// ChainVerifier verifies an issuer certificate chain, leaf first, against the trust anchors and returns
// the trusted leaf.
type ChainVerifier func(chain []*x509.Certificate) (*x509.Certificate, error)

// VerifyParams describes what a presented mdoc must satisfy.
type VerifyParams struct {
	DocType string
	// SessionTranscript is the CBOR-encoded session transcript the device signature covers.
	SessionTranscript []byte
	Now               time.Time
	Leeway            time.Duration
	VerifyChain       ChainVerifier
}

// Verified is a presented mdoc whose issuer and device signatures, digests and validity verified.
type Verified struct {
	DocType string
	// Elements maps namespace to element identifier to the disclosed value, converted to JSON types:
	// dates as strings, byte strings as base64url strings.
	Elements map[string]map[string]interface{}
	// Issuer is the trusted leaf certificate that signed the MSO.
	Issuer *x509.Certificate
	// Status, when the MSO references a status list, is where the document's status sits.
	Status *statuslist.Reference
}

type deviceResponse struct {
	Version   string         `cbor:"version"`
	Documents []presentedDoc `cbor:"documents"`
	Status    uint64         `cbor:"status"`
}

type presentedDoc struct {
	DocType      string       `cbor:"docType"`
	IssuerSigned issuerSigned `cbor:"issuerSigned"`
	DeviceSigned deviceSigned `cbor:"deviceSigned"`
}

type issuerSigned struct {
	NameSpaces map[string][]cbor.RawMessage `cbor:"nameSpaces"`
	IssuerAuth coseSign1                    `cbor:"issuerAuth"`
}

type deviceSigned struct {
	NameSpaces cbor.RawMessage `cbor:"nameSpaces"`
	DeviceAuth struct {
		DeviceSignature *coseSign1      `cbor:"deviceSignature"`
		DeviceMac       cbor.RawMessage `cbor:"deviceMac"`
	} `cbor:"deviceAuth"`
}

// VerifyDeviceResponse verifies a base64url-encoded DeviceResponse holding one document of the expected
// type: the issuer signature and certificate chain, the MSO validity and every disclosed item's digest,
// and the device signature over the session transcript, which binds the presentation to this request.
func VerifyDeviceResponse(encoded string, p VerifyParams) (*Verified, error) {
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidDocument, err)
	}
	var resp deviceResponse
	if err := decMode.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidDocument, err)
	}
	if resp.Status != 0 || len(resp.Documents) != 1 {
		return nil, fmt.Errorf("%w: expected one document and status 0", ErrInvalidDocument)
	}
	doc := resp.Documents[0]
	if doc.DocType != p.DocType {
		return nil, fmt.Errorf("%w: got doctype %q, want %q", ErrInvalidDocument, doc.DocType, p.DocType)
	}

	leaf, mso, err := verifyIssuerAuth(doc.IssuerSigned.IssuerAuth, p.VerifyChain)
	if err != nil {
		return nil, err
	}
	if mso.DocType != doc.DocType || mso.DigestAlgorithm != digestAlgorithm {
		return nil, fmt.Errorf("%w: MSO doctype or digest algorithm mismatch", ErrInvalidDocument)
	}
	if err := checkValidity(mso.ValidityInfo, p.Now, p.Leeway); err != nil {
		return nil, err
	}
	elements, err := verifyItems(doc.IssuerSigned.NameSpaces, mso.ValueDigests)
	if err != nil {
		return nil, err
	}
	deviceKey, err := ecdsaFromCOSEKey(mso.DeviceKeyInfo.DeviceKey)
	if err != nil {
		return nil, err
	}
	if err := verifyDeviceAuth(doc, p.SessionTranscript, deviceKey); err != nil {
		return nil, err
	}
	verified := &Verified{DocType: doc.DocType, Elements: elements, Issuer: leaf}
	if mso.Status != nil && mso.Status.StatusList != nil {
		if mso.Status.StatusList.URI == "" || mso.Status.StatusList.Idx > math.MaxInt32 {
			return nil, fmt.Errorf("%w: malformed status", ErrInvalidDocument)
		}
		verified.Status = &statuslist.Reference{Index: int(mso.Status.StatusList.Idx), URI: mso.Status.StatusList.URI}
	}
	return verified, nil
}

// verifyIssuerAuth checks the MSO's COSE_Sign1: ES256, the x5chain against the trust anchors, and the
// signature, then decodes the MSO.
func verifyIssuerAuth(sign1 coseSign1, verifyChain ChainVerifier) (*x509.Certificate, *mobileSecurityObject, error) {
	var protected map[int]interface{}
	if err := decMode.Unmarshal(sign1.Protected, &protected); err != nil {
		return nil, nil, fmt.Errorf("%w: protected header: %w", ErrInvalidDocument, err)
	}
	if toInt(protected[coseHeaderAlg]) != coseAlgES256 {
		return nil, nil, fmt.Errorf("%w: issuer signature must use ES256", ErrInvalidSignature)
	}
	x5chain, ok := sign1.Unprotected[coseHeaderX5Chain]
	if !ok {
		x5chain, ok = protected[coseHeaderX5Chain]
	}
	if !ok {
		return nil, nil, fmt.Errorf("%w: missing x5chain", ErrInvalidDocument)
	}
	chain, err := parseX5Chain(x5chain)
	if err != nil {
		return nil, nil, err
	}
	if verifyChain == nil {
		return nil, nil, fmt.Errorf("%w: no trust anchors", ErrInvalidSignature)
	}
	leaf, err := verifyChain(chain)
	if err != nil {
		return nil, nil, err
	}
	pub, ok := leaf.PublicKey.(*ecdsa.PublicKey)
	if !ok {
		return nil, nil, fmt.Errorf("%w: issuer key is not ECDSA", ErrInvalidSignature)
	}
	toBeSigned, err := sigStructure(sign1.Protected, sign1.Payload)
	if err != nil {
		return nil, nil, err
	}
	if !verifyES256(pub, toBeSigned, sign1.Signature) {
		return nil, nil, fmt.Errorf("%w: issuer signature does not verify", ErrInvalidSignature)
	}

	var wrapped cbor.Tag
	if err := decMode.Unmarshal(sign1.Payload, &wrapped); err != nil || wrapped.Number != tagEncodedCBOR {
		return nil, nil, fmt.Errorf("%w: MSO is not encoded CBOR", ErrInvalidDocument)
	}
	msoBytes, ok := wrapped.Content.([]byte)
	if !ok {
		return nil, nil, fmt.Errorf("%w: MSO is not a byte string", ErrInvalidDocument)
	}
	var mso mobileSecurityObject
	if err := decMode.Unmarshal(msoBytes, &mso); err != nil {
		return nil, nil, fmt.Errorf("%w: MSO: %w", ErrInvalidDocument, err)
	}
	return leaf, &mso, nil
}

func parseX5Chain(v interface{}) ([]*x509.Certificate, error) {
	var ders [][]byte
	switch t := v.(type) {
	case []byte:
		ders = [][]byte{t}
	case []interface{}:
		for _, entry := range t {
			der, ok := entry.([]byte)
			if !ok {
				return nil, fmt.Errorf("%w: malformed x5chain", ErrInvalidDocument)
			}
			ders = append(ders, der)
		}
	default:
		return nil, fmt.Errorf("%w: malformed x5chain", ErrInvalidDocument)
	}
	chain := make([]*x509.Certificate, 0, len(ders))
	for _, der := range ders {
		cert, err := x509.ParseCertificate(der)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidDocument, err)
		}
		chain = append(chain, cert)
	}
	return chain, nil
}

func checkValidity(v validityInfo, now time.Time, leeway time.Duration) error {
	from, err := parseTDate(v.ValidFrom)
	if err != nil {
		return err
	}
	until, err := parseTDate(v.ValidUntil)
	if err != nil {
		return err
	}
	if now.Add(leeway).Before(from) || !now.Before(until.Add(leeway)) {
		return fmt.Errorf("%w: valid from %s until %s", ErrNotValid,
			from.UTC().Format(time.RFC3339), until.UTC().Format(time.RFC3339))
	}
	return nil
}

// verifyItems checks every disclosed item against the MSO digest of its namespace and digest ID, and
// returns the disclosed values.
func verifyItems(
	namespaces map[string][]cbor.RawMessage, digests map[string]map[uint64][]byte,
) (map[string]map[string]interface{}, error) {
	out := make(map[string]map[string]interface{}, len(namespaces))
	for ns, items := range namespaces {
		expected, ok := digests[ns]
		if !ok {
			return nil, fmt.Errorf("%w: namespace %q is not in the MSO", ErrInvalidDocument, ns)
		}
		values := make(map[string]interface{}, len(items))
		for _, rawItem := range items {
			digest := sha256.Sum256(rawItem)
			var wrapped cbor.Tag
			if err := decMode.Unmarshal(rawItem, &wrapped); err != nil || wrapped.Number != tagEncodedCBOR {
				return nil, fmt.Errorf("%w: item is not encoded CBOR", ErrInvalidDocument)
			}
			itemBytes, ok := wrapped.Content.([]byte)
			if !ok {
				return nil, fmt.Errorf("%w: item is not a byte string", ErrInvalidDocument)
			}
			var item issuerSignedItem
			if err := decMode.Unmarshal(itemBytes, &item); err != nil {
				return nil, fmt.Errorf("%w: item: %w", ErrInvalidDocument, err)
			}
			want, ok := expected[item.DigestID]
			if !ok || !bytes.Equal(want, digest[:]) {
				return nil, fmt.Errorf("%w: digest mismatch for %q", ErrInvalidSignature, item.ElementIdentifier)
			}
			if _, dup := values[item.ElementIdentifier]; dup {
				return nil, fmt.Errorf("%w: element %q disclosed twice", ErrInvalidDocument, item.ElementIdentifier)
			}
			values[item.ElementIdentifier] = fromCBORValue(item.ElementValue)
		}
		out[ns] = values
	}
	return out, nil
}

// verifyDeviceAuth checks the device signature over DeviceAuthentication (ISO/IEC 18013-5 section
// 9.1.3.4), with the payload detached. Device-signed elements and MAC authentication are not accepted.
func verifyDeviceAuth(doc presentedDoc, transcript []byte, deviceKey *ecdsa.PublicKey) error {
	sig := doc.DeviceSigned.DeviceAuth.DeviceSignature
	if sig == nil {
		return fmt.Errorf("%w: device signature required", ErrInvalidSignature)
	}
	// DeviceAuth holds either a signature or a MAC (ISO/IEC 18013-5 section 9.1.3); both is malformed.
	if len(doc.DeviceSigned.DeviceAuth.DeviceMac) > 0 {
		return fmt.Errorf("%w: device auth carries both a signature and a MAC", ErrInvalidDocument)
	}
	var wrapped cbor.Tag
	if err := decMode.Unmarshal(doc.DeviceSigned.NameSpaces, &wrapped); err != nil || wrapped.Number != tagEncodedCBOR {
		return fmt.Errorf("%w: device namespaces are not encoded CBOR", ErrInvalidDocument)
	}
	content, ok := wrapped.Content.([]byte)
	if !ok {
		return fmt.Errorf("%w: device namespaces are not a byte string", ErrInvalidDocument)
	}
	var deviceNameSpaces map[string]interface{}
	if err := decMode.Unmarshal(content, &deviceNameSpaces); err != nil || len(deviceNameSpaces) > 0 {
		return fmt.Errorf("%w: device-signed elements are not accepted", ErrInvalidDocument)
	}
	var protected map[int]interface{}
	err := decMode.Unmarshal(sig.Protected, &protected)
	if err != nil || toInt(protected[coseHeaderAlg]) != coseAlgES256 {
		return fmt.Errorf("%w: device signature must use ES256", ErrInvalidSignature)
	}
	authentication, err := encMode.Marshal([]interface{}{
		"DeviceAuthentication", cbor.RawMessage(transcript), doc.DocType, doc.DeviceSigned.NameSpaces,
	})
	if err != nil {
		return err
	}
	authenticationBytes, err := encMode.Marshal(encodedCBOR(authentication))
	if err != nil {
		return err
	}
	toBeSigned, err := sigStructure(sig.Protected, authenticationBytes)
	if err != nil {
		return err
	}
	if !verifyES256(deviceKey, toBeSigned, sig.Signature) {
		return fmt.Errorf("%w: device signature does not verify", ErrInvalidSignature)
	}
	return nil
}

// fromCBORValue converts a decoded element value to JSON types.
func fromCBORValue(v interface{}) interface{} {
	switch t := v.(type) {
	case cbor.Tag:
		return fromCBORValue(t.Content)
	case time.Time:
		return t.UTC().Format(time.RFC3339)
	case []byte:
		return base64.RawURLEncoding.EncodeToString(t)
	case map[interface{}]interface{}:
		out := make(map[string]interface{}, len(t))
		for k, val := range t {
			out[fmt.Sprint(k)] = fromCBORValue(val)
		}
		return out
	case []interface{}:
		out := make([]interface{}, 0, len(t))
		for _, val := range t {
			out = append(out, fromCBORValue(val))
		}
		return out
	default:
		return v
	}
}

// OpenID4VPDCAPISessionTranscript returns the CBOR session transcript of an OpenID4VP presentation over the
// Digital Credentials API (OpenID4VP 1.0 appendix B.2.6.2): [null, null, ["OpenID4VPDCAPIHandover",
// sha256(handoverInfo)]], where handoverInfo is [origin, nonce, jwkThumbprint], origin is the web origin the
// browser reports for the verifier's page, without an "origin:" prefix, and jwkThumbprint is the RFC 7638
// SHA-256 thumbprint of the verifier's response encryption key, or null when the response is not encrypted.
func OpenID4VPDCAPISessionTranscript(origin, nonce string, jwkThumbprint []byte) ([]byte, error) {
	var thumbprint interface{}
	if len(jwkThumbprint) > 0 {
		thumbprint = jwkThumbprint
	}
	info, err := encMode.Marshal([]interface{}{origin, nonce, thumbprint})
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256(info)
	return encMode.Marshal([]interface{}{nil, nil, []interface{}{"OpenID4VPDCAPIHandover", hash[:]}})
}

// OpenID4VPSessionTranscript returns the CBOR session transcript of an OpenID4VP presentation over a
// redirect (OpenID4VP 1.0 appendix B.2.6.1): [null, null, ["OpenID4VPHandover", sha256(handoverInfo)]],
// where handoverInfo is [client_id, nonce, jwkThumbprint, response_uri] and jwkThumbprint is the RFC 7638
// SHA-256 thumbprint of the verifier's response encryption key, or null when the response is not
// encrypted.
func OpenID4VPSessionTranscript(clientID, nonce string, jwkThumbprint []byte, responseURI string) ([]byte, error) {
	var thumbprint interface{}
	if len(jwkThumbprint) > 0 {
		thumbprint = jwkThumbprint
	}
	info, err := encMode.Marshal([]interface{}{clientID, nonce, thumbprint, responseURI})
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256(info)
	return encMode.Marshal([]interface{}{nil, nil, []interface{}{"OpenID4VPHandover", hash[:]}})
}
