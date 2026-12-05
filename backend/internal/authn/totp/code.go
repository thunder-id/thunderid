// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package totp

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // HMAC-SHA1 is required by RFC 6238 and read by every authenticator app
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// secretEncoding is unpadded base32, the form authenticator apps read.
var secretEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// generateSecret returns a new random secret.
func generateSecret() ([]byte, error) {
	secret := make([]byte, secretLength)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}
	return secret, nil
}

// encodeSecret returns the secret as the key a user types into an authenticator app.
func encodeSecret(secret []byte) string {
	return secretEncoding.EncodeToString(secret)
}

// timeStep returns the time step that contains the given time. A time before the Unix epoch is step 0.
func timeStep(now time.Time) uint64 {
	seconds := now.Unix()
	if seconds < 0 {
		return 0
	}
	return uint64(seconds) / periodSeconds
}

// computeCode returns the code for a time step (RFC 6238, HMAC-SHA1 with RFC 4226 truncation).
func computeCode(secret []byte, step uint64) string {
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], step)
	mac := hmac.New(sha1.New, secret)
	mac.Write(counter[:])
	sum := mac.Sum(nil)

	offset := sum[len(sum)-1] & truncationOffsetMask
	value := binary.BigEndian.Uint32(sum[offset:offset+4]) & truncationValueMask
	return fmt.Sprintf("%0*d", codeDigits, value%codeModulus)
}

// matchCode returns the time step a code belongs to, checking the current step first and then the accepted
// past steps. Each comparison is constant-time, so the response time does not show how many digits of a
// wrong code were right.
func matchCode(secret []byte, code string, now time.Time) (uint64, bool) {
	if !isWellFormedCode(code) {
		return 0, false
	}
	current := timeStep(now)
	for back := range uint64(acceptedPastSteps + 1) {
		if back > current {
			break
		}
		step := current - back
		if subtle.ConstantTimeCompare([]byte(computeCode(secret, step)), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}

// isWellFormedCode reports whether a code is exactly codeDigits ASCII digits.
func isWellFormedCode(code string) bool {
	if len(code) != codeDigits {
		return false
	}
	for i := range len(code) {
		if code[i] < '0' || code[i] > '9' {
			return false
		}
	}
	return true
}

// buildURI returns the otpauth URI an authenticator app reads from the enrollment QR code, in the Key Uri
// Format: the label is "issuer:account", and the issuer is repeated as a parameter. Without an account name the
// label is the issuer alone, since the format does not allow an empty account name after the colon. Without an
// issuer the label is the account alone and the issuer parameter is left out, since both are optional. A colon
// is removed from both parts, since the format reads it as the separator even when it is percent-encoded.
func buildURI(issuer, account string, secret []byte) string {
	issuer = strings.ReplaceAll(issuer, ":", "")
	account = strings.ReplaceAll(account, ":", "")
	label := escapeURIComponent(issuer)
	switch {
	case issuer == "":
		label = escapeURIComponent(account)
	case account != "":
		label += ":" + escapeURIComponent(account)
	}
	issuerParam := ""
	if issuer != "" {
		issuerParam = "&issuer=" + escapeURIComponent(issuer)
	}
	return fmt.Sprintf("otpauth://totp/%s?secret=%s%s&algorithm=%s&digits=%d&period=%d",
		label, encodeSecret(secret), issuerParam, uriAlgorithm, codeDigits, periodSeconds)
}

// escapeURIComponent percent-encodes a label part or parameter value. Spaces become %20, since some
// authenticator apps show a "+" literally.
func escapeURIComponent(value string) string {
	return strings.ReplaceAll(url.QueryEscape(value), "+", "%20")
}
