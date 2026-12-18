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

// ExtensionNamespace returns the prefix of the runtime-data keys the extension step nodeID stores.
func ExtensionNamespace(nodeID string) string {
	return ExtensionDataKeyPrefix + nodeID + "."
}
