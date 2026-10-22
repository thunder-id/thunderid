// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package entitytype

import (
	"encoding/json"

	flowcm "github.com/thunder-id/thunderid/internal/flow/common"
)

// reservedRuntimeAttribute returns the first top-level attribute named after flow state in RuntimeData,
// or "" if there is none. The attribute collector writes attributes into RuntimeData under their own
// names, so such an attribute would overwrite that state. The schema must already compile.
func reservedRuntimeAttribute(schema json.RawMessage) string {
	var properties map[string]json.RawMessage
	if err := json.Unmarshal(schema, &properties); err != nil {
		return ""
	}
	for name := range properties {
		if flowcm.IsReservedRuntimeKey(name) {
			return name
		}
	}
	return ""
}
