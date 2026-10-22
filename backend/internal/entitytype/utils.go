// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package entitytype

import (
	"github.com/thunder-id/thunderid/internal/entitytype/model"
	flowcm "github.com/thunder-id/thunderid/internal/flow/common"
)

// reservedRuntimeAttribute returns a top-level attribute named after flow state in RuntimeData, or ""
// if there is none. The attribute collector writes attributes into RuntimeData under their own names,
// so such an attribute would overwrite that state.
func reservedRuntimeAttribute(schema *model.Schema) string {
	filter := model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}
	for _, attr := range schema.GetAttributes(filter) {
		if flowcm.IsReservedRuntimeKey(attr.Attribute) {
			return attr.Attribute
		}
	}
	return ""
}
