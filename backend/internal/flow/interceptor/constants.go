// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package interceptor

const (
	// PriorityDefault is the priority for default (always-enforced) interceptors.
	PriorityDefault = 100

	// BasePriorityConfigurable is the base priority for configurable (flow-declared) interceptors.
	BasePriorityConfigurable = 200
)

// Interceptor name constants.
const (
	// ChallengeTokenInterceptor is the registered name of the challenge token interceptor.
	ChallengeTokenInterceptor = "ChallengeTokenInterceptor"
	// CaptchaInterceptor is the registered name of the captcha interceptor.
	CaptchaInterceptor = "CaptchaInterceptor"
)

// Interceptor property key constants.
const (
	// PropertyKeyConnectionID is the interceptor property that names the connection an interceptor uses.
	PropertyKeyConnectionID = "connectionId"
	// PropertyKeyTrigger is the interceptor property that says when the captcha interceptor checks a
	// token.
	PropertyKeyTrigger = "trigger"
	// CaptchaTriggerAlways checks a token on every attempt.
	CaptchaTriggerAlways = "always"
)

// captchaVerifiedKey is the request data key under which the captcha interceptor records the connection and
// action the request's token passed, so the other nodes checked the same way in the request pass without one.
const captchaVerifiedKey = "captchaVerified"

// captchaPromptDataKey is the prompt step additional data key under which the captcha interceptor gives the
// client its challenge, as a JSON object.
const captchaPromptDataKey = "captcha"

// Interceptor user input identifier constants.
const (
	// captchaTokenFieldKey is the user-input field that carries the captcha token.
	captchaTokenFieldKey = "captcha_token" //nolint:gosec // field key, not a credential
)

// Interceptor shared data key constants.
const (
	// sharedDataKeyChallengeTokenHash is the shared data key for the stored challenge token hash.
	sharedDataKeyChallengeTokenHash = "challengeTokenHash"
)
