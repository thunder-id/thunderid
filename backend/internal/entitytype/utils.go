// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package entitytype

import "github.com/thunder-id/thunderid/internal/entitytype/model"

// DeclaresStringCredential reports whether declared, the credential attributes of an entity type, holds name as a
// string credential.
func DeclaresStringCredential(declared []AttributeInfo, name string) bool {
	for _, info := range declared {
		if info.Attribute == name && info.Type == model.TypeString {
			return true
		}
	}
	return false
}
