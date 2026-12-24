// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"slices"
	"strconv"
)

// newDiagnostic builds a diagnostic whose severity follows from its code.
func newDiagnostic(path string, code DiagnosticCode, params map[string]string) Diagnostic {
	severity := SeverityError
	if len(code) > 0 && code[0] == 'W' {
		severity = SeverityWarning
	}
	return Diagnostic{Path: path, Code: code, Severity: severity, Params: params}
}

// join appends a field name to a path.
func join(path, field string) string {
	if path == "" {
		return field
	}
	return path + "." + field
}

// index appends an array index to a path.
func index(path string, i int) string {
	return path + "[" + strconv.Itoa(i) + "]"
}

// hasErrors reports whether any diagnostic has severity ERROR.
func hasErrors(diagnostics []Diagnostic) bool {
	return slices.ContainsFunc(diagnostics, func(d Diagnostic) bool { return d.Severity == SeverityError })
}

// key appends a map key to a path, quoted so that dots and brackets in the key stay part of it.
func key(path, name string) string {
	return path + "[" + strconv.Quote(name) + "]"
}
