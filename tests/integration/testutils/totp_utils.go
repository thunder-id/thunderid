// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package testutils

import (
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // RFC 6238 codes use HMAC-SHA1, as authenticator apps do.
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"strings"
	"time"
)

// TOTPPeriod is the length of one authenticator app time step.
const TOTPPeriod = 30 * time.Second

// totpStepMargin is how close to the end of a time step AwaitTOTPStepMargin refuses to start, so a code
// computed now is still in its step when the server checks it.
const totpStepMargin = 5 * time.Second

// TOTPCode computes the six-digit code an authenticator app shows at the given time for the base32 setup
// key the server returned, as RFC 6238 defines it.
func TOTPCode(setupKey string, at time.Time) (string, error) {
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(setupKey))
	if err != nil {
		return "", fmt.Errorf("the setup key is not base32: %w", err)
	}

	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(at.Unix())/uint64(TOTPPeriod/time.Second))
	mac := hmac.New(sha1.New, secret)
	mac.Write(counter[:])
	sum := mac.Sum(nil)

	offset := sum[len(sum)-1] & 0x0f
	value := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", value%1_000_000), nil
}

// WrongTOTPCode returns a well-formed code that matches none of the steps around the given time, so a
// test of a refused code never submits a valid one by chance.
func WrongTOTPCode(setupKey string, at time.Time) (string, error) {
	valid := map[string]bool{}
	for _, offset := range []time.Duration{-2 * TOTPPeriod, -TOTPPeriod, 0, TOTPPeriod} {
		code, err := TOTPCode(setupKey, at.Add(offset))
		if err != nil {
			return "", err
		}
		valid[code] = true
	}
	for candidate := 0; ; candidate++ {
		code := fmt.Sprintf("%06d", candidate)
		if !valid[code] {
			return code, nil
		}
	}
}

// AwaitTOTPStepMargin waits until the current time step has at least a few seconds left, so codes for
// the current and previous step stay valid while a test submits them.
func AwaitTOTPStepMargin() {
	if left := untilNextTOTPStep(); left < totpStepMargin {
		time.Sleep(left)
	}
}

// AwaitNextTOTPStep waits until a new time step starts, for a test that needs a code the server has not
// accepted yet.
func AwaitNextTOTPStep() {
	time.Sleep(untilNextTOTPStep())
}

// untilNextTOTPStep returns the exact time left in the current time step.
func untilNextTOTPStep() time.Duration {
	return TOTPPeriod - time.Duration(time.Now().UnixNano()%int64(TOTPPeriod))
}
