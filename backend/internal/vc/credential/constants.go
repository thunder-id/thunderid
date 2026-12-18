// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package credential

import "regexp"

// Limits on the wallet-facing display of a credential configuration. They bound the size of the issuer
// metadata document every wallet downloads.
const (
	maxDisplayTextLength        = 256
	maxDisplayDescriptionLength = 1024
	maxDisplayURILength         = 2048
	maxDisplayLocalizations     = 64
)

// displayColorPattern matches the CSS hexadecimal color notations (#RGB, #RGBA, #RRGGBB, #RRGGBBAA).
var displayColorPattern = regexp.MustCompile(`^#([0-9A-Fa-f]{3,4}|[0-9A-Fa-f]{6}|[0-9A-Fa-f]{8})$`)
