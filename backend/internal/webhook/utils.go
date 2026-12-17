// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package webhook

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	mrand "math/rand/v2"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// errInvalidSecret is returned for a signing secret that is not whsec_ followed by base64.
var errInvalidSecret = errors.New("signing secret is not in the whsec_ format")

// generateSecret returns a new signing secret: whsec_ followed by the base64 encoding of random bytes.
func generateSecret() (string, error) {
	key := make([]byte, secretBytes)
	if _, err := rand.Read(key); err != nil {
		return "", err
	}
	return secretPrefix + base64.StdEncoding.EncodeToString(key), nil
}

// signatureHeader returns the webhook-signature value: one v1 signature per secret, space separated.
// Each is the base64 HMAC-SHA256 of "id.timestamp.body", keyed with the secret's decoded bytes.
func signatureHeader(secrets []string, msgID string, timestamp int64, body []byte) (string, error) {
	content := make([]byte, 0, len(msgID)+len(body)+22)
	content = append(content, msgID...)
	content = append(content, '.')
	content = strconv.AppendInt(content, timestamp, 10)
	content = append(content, '.')
	content = append(content, body...)

	signatures := make([]string, 0, len(secrets))
	for _, secret := range secrets {
		key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, secretPrefix))
		if err != nil || !strings.HasPrefix(secret, secretPrefix) {
			return "", errInvalidSecret
		}
		mac := hmac.New(sha256.New, key)
		mac.Write(content)
		signatures = append(signatures, signatureVersion+","+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	}
	return strings.Join(signatures, " "), nil
}

// isValidEndpointURL reports whether raw is an absolute https URL with a host and no user information or
// fragment. An http URL is accepted only when private addresses are allowed, for local receivers.
func isValidEndpointURL(raw string, allowHTTP bool) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" {
		return false
	}
	return parsed.Scheme == "https" || (allowHTTP && parsed.Scheme == "http")
}

// withJitter returns delay with up to retryJitterFraction of it added at random.
func withJitter(delay time.Duration) time.Duration {
	return delay + time.Duration(mrand.Float64()*retryJitterFraction*float64(delay)) //nolint:gosec // not security
}

// renderBody returns the JSON body of an event.
func renderBody(event webhookEvent) ([]byte, error) {
	return json.Marshal(eventBody{
		Type:      event.eventType,
		Timestamp: event.timestamp.UTC().Format(time.RFC3339Nano),
		EventID:   event.eventID,
		Data:      event.data,
	})
}
