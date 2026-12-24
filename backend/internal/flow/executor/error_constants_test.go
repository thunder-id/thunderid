// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"testing"

	"github.com/stretchr/testify/suite"
)

type ErrorConstantsTestSuite struct {
	suite.Suite
}

func TestErrorConstantsTestSuite(t *testing.T) {
	suite.Run(t, new(ErrorConstantsTestSuite))
}

// TestErrorCodesAreUnique checks that every error declared in error_constants.go has its own code, so a
// client can tell the errors apart by code.
func (s *ErrorConstantsTestSuite) TestErrorCodesAreUnique() {
	file, err := parser.ParseFile(token.NewFileSet(), "error_constants.go", nil, 0)
	s.Require().NoError(err)

	declaredBy := map[string]string{}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.VAR {
			continue
		}
		for _, spec := range gen.Specs {
			valueSpec := spec.(*ast.ValueSpec)
			for i, value := range valueSpec.Values {
				code, found := errorCode(value)
				if !found {
					continue
				}
				name := valueSpec.Names[i].Name
				if other, taken := declaredBy[code]; taken {
					s.Failf("duplicate error code", "%s is declared by both %s and %s", code, other, name)
					continue
				}
				declaredBy[code] = name
			}
		}
	}
	s.NotEmpty(declaredBy, "no error codes found in error_constants.go")
}

// errorCode returns the string literal assigned to the Code field of a composite literal.
func errorCode(expr ast.Expr) (string, bool) {
	lit, ok := expr.(*ast.CompositeLit)
	if !ok {
		return "", false
	}
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok || key.Name != "Code" {
			continue
		}
		basic, ok := kv.Value.(*ast.BasicLit)
		if !ok || basic.Kind != token.STRING {
			return "", false
		}
		code, err := strconv.Unquote(basic.Value)
		return code, err == nil
	}
	return "", false
}
