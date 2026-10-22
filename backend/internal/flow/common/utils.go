// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package common

// RuntimeDataOrShared returns a frame-local runtime value when it is present, otherwise the
// corresponding cross-frame shared value.
func RuntimeDataOrShared(runtimeData, sharedRuntimeData map[string]string, key string) string {
	value, _ := LookupRuntimeDataOrShared(runtimeData, sharedRuntimeData, key)
	return value
}

// LookupRuntimeDataOrShared is RuntimeDataOrShared that also reports whether either map holds the key,
// for a key whose presence matters even when its value is empty.
func LookupRuntimeDataOrShared(runtimeData, sharedRuntimeData map[string]string, key string) (string, bool) {
	if value, ok := runtimeData[key]; ok {
		return value, true
	}
	value, ok := sharedRuntimeData[key]
	return value, ok
}

// IsReservedRuntimeKey reports whether key names RuntimeData state that only its own executors may
// write. Configuration must not name it as a key an executor writes, such as a user schema attribute
// the attribute collector copies or an HTTP request response mapping target.
func IsReservedRuntimeKey(key string) bool {
	return key == RuntimeKeyExternalIdentity || key == RuntimeKeyLinkingCheckpoint ||
		key == RuntimeKeyLinkingVerificationRequested || key == RuntimeKeyLinkingCandidateUserIDs
}
