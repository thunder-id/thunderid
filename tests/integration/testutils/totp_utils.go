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

const (
	// TOTPCodeAction submits a code at the code prompt of TOTPFlowNodes.
	TOTPCodeAction = "action_totp"
	// TOTPEnrollAction submits the first code at the QR code prompt of TOTPFlowNodes.
	TOTPEnrollAction = "action_totp_enroll"

	// TOTPEnrollmentMaxAttempts and TOTPEnrollmentValiditySeconds are the enrollment limits in default.json.
	TOTPEnrollmentMaxAttempts     = 5
	TOTPEnrollmentValiditySeconds = 300
)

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

// TOTPFlowNodes are the authenticator app steps of a sign-in flow and what follows them, starting at the
// totp_challenge node a first factor moves to. The challenge sends a user who has an app to the code prompt, and
// starts an enrollment for one who has none and sends them to its QR code. Its failures have no prompt, so they
// end the sign-in with their error.
func TOTPFlowNodes() []map[string]interface{} {
	codeInput := map[string]interface{}{
		"ref": "input_totp", "identifier": "totp", "type": "OTP_INPUT", "required": true,
	}
	task := func(id, mode, onSuccess, onIncomplete string) map[string]interface{} {
		return map[string]interface{}{
			"id":           id,
			"type":         "TASK_EXECUTION",
			"executor":     map[string]interface{}{"name": "TOTPAuthExecutor", "mode": mode},
			"onSuccess":    onSuccess,
			"onIncomplete": onIncomplete,
		}
	}
	prompt := func(id, action, next string) map[string]interface{} {
		return map[string]interface{}{
			"id":   id,
			"type": "PROMPT",
			"prompts": []map[string]interface{}{{
				"inputs": []map[string]interface{}{codeInput},
				"action": map[string]interface{}{"ref": action, "nextNode": next},
			}},
		}
	}
	return []map[string]interface{}{
		task("totp_challenge", "challenge", "prompt_totp", "prompt_totp_enroll"),
		task("totp_verify", "verify", "auth_assert", "prompt_totp"),
		prompt("prompt_totp", TOTPCodeAction, "totp_verify"),
		task("totp_register", "register", "auth_assert", "prompt_totp_enroll"),
		prompt("prompt_totp_enroll", TOTPEnrollAction, "totp_register"),
		{
			"id":        "auth_assert",
			"type":      "TASK_EXECUTION",
			"executor":  map[string]interface{}{"name": "AuthAssertExecutor"},
			"onSuccess": "end",
		},
		{"id": "end", "type": "END"},
	}
}

// UnusedTOTPCode returns the code for the step offset steps from now, waiting for another time step while it has
// the digits of the used code, which the server refuses at any later step.
func UnusedTOTPCode(setupKey, used string, offset int) (string, error) {
	for {
		AwaitTOTPStepMargin()
		code, err := TOTPCode(setupKey, time.Now().Add(time.Duration(offset)*TOTPPeriod))
		if err != nil || code != used {
			return code, err
		}
		AwaitNextTOTPStep()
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
