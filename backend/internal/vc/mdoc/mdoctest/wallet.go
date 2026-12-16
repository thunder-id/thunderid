// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package mdoctest plays the wallet in tests: it turns an issued mdoc into the device response a wallet
// presents over OpenID4VP, disclosing only the requested elements.
package mdoctest

import (
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"

	"github.com/fxamacker/cbor/v2"
)

type issuedDocument struct {
	NameSpaces map[string][]cbor.RawMessage `cbor:"nameSpaces"`
	IssuerAuth cbor.RawMessage              `cbor:"issuerAuth"`
}

type issuedItem struct {
	ElementIdentifier string `cbor:"elementIdentifier"`
}

// Present builds a base64url DeviceResponse from an issued mdoc, keeping only the listed elements of each
// namespace (all of them when disclose is nil), and signs DeviceAuthentication over the session
// transcript with the device key.
func Present(issued, docType string, disclose map[string][]string, transcript []byte,
	deviceKey *ecdsa.PrivateKey) (string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(issued)
	if err != nil {
		return "", err
	}
	var doc issuedDocument
	if err := cbor.Unmarshal(raw, &doc); err != nil {
		return "", err
	}
	nameSpaces := make(map[string][]cbor.RawMessage, len(doc.NameSpaces))
	for ns, items := range doc.NameSpaces {
		for _, rawItem := range items {
			var tag cbor.Tag
			if err := cbor.Unmarshal(rawItem, &tag); err != nil {
				return "", err
			}
			var item issuedItem
			if err := cbor.Unmarshal(tag.Content.([]byte), &item); err != nil {
				return "", err
			}
			if disclose == nil || contains(disclose[ns], item.ElementIdentifier) {
				nameSpaces[ns] = append(nameSpaces[ns], rawItem)
			}
		}
	}

	emptyNameSpaces, _ := cbor.Marshal(map[string]interface{}{})
	deviceNameSpaces, _ := cbor.Marshal(cbor.Tag{Number: 24, Content: emptyNameSpaces})
	authentication, err := cbor.Marshal([]interface{}{
		"DeviceAuthentication", cbor.RawMessage(transcript), docType, cbor.RawMessage(deviceNameSpaces),
	})
	if err != nil {
		return "", err
	}
	authenticationBytes, _ := cbor.Marshal(cbor.Tag{Number: 24, Content: authentication})
	protected, _ := cbor.Marshal(map[int]interface{}{1: -7})
	toBeSigned, _ := cbor.Marshal([]interface{}{"Signature1", protected, []byte{}, authenticationBytes})
	digest := sha256.Sum256(toBeSigned)
	r, s, err := ecdsa.Sign(rand.Reader, deviceKey, digest[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])

	response, err := cbor.Marshal(map[string]interface{}{
		"version": "1.0",
		"documents": []interface{}{map[string]interface{}{
			"docType": docType,
			"issuerSigned": map[string]interface{}{
				"nameSpaces": nameSpaces,
				"issuerAuth": doc.IssuerAuth,
			},
			"deviceSigned": map[string]interface{}{
				"nameSpaces": cbor.RawMessage(deviceNameSpaces),
				"deviceAuth": map[string]interface{}{
					"deviceSignature": []interface{}{protected, map[int]interface{}{}, nil, sig},
				},
			},
		}},
		"status": 0,
	})
	if err != nil {
		return "", fmt.Errorf("failed to encode device response: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(response), nil
}

func contains(list []string, v string) bool {
	for _, entry := range list {
		if entry == v {
			return true
		}
	}
	return false
}
