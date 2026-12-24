// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package interceptor

import (
	"regexp"

	"github.com/thunder-id/thunderid/internal/flow/common"
)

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
	// DeviceProfilingInterceptor is the registered name of the device profiling interceptor.
	DeviceProfilingInterceptor = "DeviceProfilingInterceptor"
)

// Interceptor user input identifier constants.
const (
	// captchaTokenFieldKey is the user-input field that carries the captcha token.
	captchaTokenFieldKey = "captcha_token" //nolint:gosec // field key, not a credential
	// deviceSessionIDFieldKey is the hidden user-input field that carries the session ID a client's vendor SDK
	// created.
	deviceSessionIDFieldKey = "device_session_id"
)

// Interceptor shared data key constants.
const (
	// sharedDataKeyChallengeTokenHash is the shared data key for the stored challenge token hash.
	sharedDataKeyChallengeTokenHash = "challengeTokenHash"
)

// Properties of the device profiling interceptor.
const (
	// DeviceProfilingPropertySessionIDSource tells where the session ID comes from.
	DeviceProfilingPropertySessionIDSource = "sessionIdSource"
	// DeviceProfilingPropertySessionIDParam names the query parameter that carries the session ID in the profiling
	// script URL.
	DeviceProfilingPropertySessionIDParam = "sessionIdParam"
	// DeviceProfilingPropertyConnectionID names the HTTP connection whose URL is the profiling script.
	DeviceProfilingPropertyConnectionID = "connectionId"
)

// DeviceProfilingSessionIDSource is where the device profiling interceptor obtains its session ID.
type DeviceProfilingSessionIDSource string

const (
	// DeviceProfilingSessionIDSourceServer has the interceptor generate the session ID.
	DeviceProfilingSessionIDSourceServer DeviceProfilingSessionIDSource = "server"
	// DeviceProfilingSessionIDSourceClient has the client send the session ID its vendor SDK created.
	DeviceProfilingSessionIDSourceClient DeviceProfilingSessionIDSource = "client"
)

// deviceProfilingSessionIDParamPattern is the form of the session ID query parameter name.
var deviceProfilingSessionIDParamPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

// deviceProfilingSessionIDKey returns the runtime-data key that holds the session ID joining a vendor's device
// profile to a later risk assessment, scoped to the node the interceptor ran on. It is extension data, so an
// extension step can send it to a risk service.
func deviceProfilingSessionIDKey(nodeID string) string {
	return common.ExtensionDataKeyPrefix + nodeID + ".deviceProfiling.sessionId"
}
