// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package export

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/thunder-id/thunderid/internal/sharing"
	"github.com/thunder-id/thunderid/internal/system/cmodels"
	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	kmprovider "github.com/thunder-id/thunderid/internal/system/kmprovider/common"
	"github.com/thunder-id/thunderid/internal/system/valueref"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// Helper to convert local resourceRules to declarativeresource.ResourceRules for testing
func toDeclarativeResourceRules(r *resourceRules) *declarativeresource.ResourceRules {
	if r == nil {
		return nil
	}
	return &declarativeresource.ResourceRules{
		Variables:             r.Variables,
		ArrayVariables:        r.ArrayVariables,
		DynamicPropertyFields: r.DynamicPropertyFields,
	}
}

// Test struct with omitempty tags
type TestApp struct {
	Name        string     `yaml:"name"`
	ClientID    string     `yaml:"clientId,omitempty"`
	RedirectURI string     `yaml:"redirectUri,omitempty"`
	OAuth       *TestOAuth `yaml:"oauth,omitempty"`
	Scopes      []string   `yaml:"scopes,omitempty"`
}

type TestOAuth struct {
	GrantTypes   []string `yaml:"grantTypes,omitempty"`
	ClientSecret string   `yaml:"clientSecret,omitempty"`
}

func TestToParameterizedYAML_WithOmitemptyFields(t *testing.T) {
	// Test struct with empty/nil fields that have omitempty tags
	app := &TestApp{
		Name:        "TestApp",
		ClientID:    "", // Empty - would normally be omitted
		RedirectURI: "", // Empty - would normally be omitted
		OAuth: &TestOAuth{
			GrantTypes:   nil, // Nil slice - would normally be omitted
			ClientSecret: "",  // Empty - would normally be omitted
		},
		Scopes: nil, // Nil slice - would normally be omitted
	}

	rules := templatingRules{
		Application: &resourceRules{
			Variables: []string{
				"ClientID",
				"RedirectURI",
				"OAuth.ClientSecret",
			},
			ArrayVariables: []string{
				"OAuth.GrantTypes",
				"Scopes",
			},
		},
	}

	parameterizer := newParameterizer(rules, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(),
		app, "Application", testResourceID, toDeclarativeResourceRules(rules.Application))

	require.NoError(t, err)
	require.NotEmpty(t, result)

	// Verify that omitempty fields are included and parameterized
	assert.Contains(t, result, "clientId:", "ClientID field should be present even though it's empty")
	assert.Contains(t, result, "{{."+tv("APPLICATION", "CLIENT_ID")+"}}",
		"ClientID should be parameterized")

	assert.Contains(t, result, "redirectUri:", "RedirectURI field should be present even though it's empty")
	assert.Contains(t, result, "{{."+tv("APPLICATION", "REDIRECT_URI")+"}}",
		"RedirectURI should be parameterized")

	assert.Contains(t, result, "clientSecret:", "ClientSecret field should be present even though it's empty")
	assert.Contains(t, result, "{{."+tv("APPLICATION", "CLIENT_SECRET")+"}}",
		"ClientSecret should be parameterized")

	// Verify array parameterization
	assert.Contains(t, result, "grantTypes:", "GrantTypes field should be present")
	assert.Contains(t, result, "{{- range ."+tv("APPLICATION", "GRANT_TYPES")+"}}",
		"GrantTypes should have range template")

	assert.Contains(t, result, "scopes:", "Scopes field should be present")
	assert.Contains(t, result, "{{- range ."+tv("APPLICATION", "SCOPES")+"}}",
		"Scopes should have range template")
}

func TestToParameterizedYAML_WithPopulatedFields(t *testing.T) {
	// Test struct with populated fields
	app := &TestApp{
		Name:        "TestApp",
		ClientID:    "test-client-id",
		RedirectURI: "https://example.com/callback",
		OAuth: &TestOAuth{
			GrantTypes:   []string{"authorization_code", "refresh_token"},
			ClientSecret: "secret123",
		},
		Scopes: []string{"openid", "profile"},
	}

	rules := templatingRules{
		Application: &resourceRules{
			Variables: []string{
				"ClientID",
				"RedirectURI",
				"OAuth.ClientSecret",
			},
			ArrayVariables: []string{
				"OAuth.GrantTypes",
				"Scopes",
			},
		},
	}

	parameterizer := newParameterizer(rules, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(),
		app, "Application", testResourceID, toDeclarativeResourceRules(rules.Application))

	require.NoError(t, err)
	require.NotEmpty(t, result)

	// Verify parameterization replaced actual values
	assert.Contains(t, result, "{{."+tv("APPLICATION", "CLIENT_ID")+"}}",
		"ClientID should be parameterized")
	assert.NotContains(t, result, "test-client-id", "Original ClientID value should be replaced")

	assert.Contains(t, result, "{{."+tv("APPLICATION", "REDIRECT_URI")+"}}",
		"RedirectURI should be parameterized")
	assert.NotContains(t, result, "https://example.com/callback", "Original RedirectURI should be replaced")

	assert.Contains(t, result, "{{."+tv("APPLICATION", "CLIENT_SECRET")+"}}",
		"ClientSecret should be parameterized")
	assert.NotContains(t, result, "secret123", "Original ClientSecret should be replaced")

	// Verify array parameterization
	assert.Contains(t, result, "{{- range ."+tv("APPLICATION", "GRANT_TYPES")+"}}",
		"GrantTypes should have range template")
	assert.NotContains(t, result, "authorization_code", "Original grant type should be replaced")

	assert.Contains(t, result, "{{- range ."+tv("APPLICATION", "SCOPES")+"}}",
		"Scopes should have range template")
	assert.NotContains(t, result, "openid", "Original scope should be replaced")
}

func TestToParameterizedYAML_MixedEmptyAndPopulated(t *testing.T) {
	// Test with mix of empty and populated fields
	app := &TestApp{
		Name:        "TestApp",
		ClientID:    "populated-client-id",
		RedirectURI: "", // Empty
		OAuth: &TestOAuth{
			GrantTypes:   []string{"authorization_code"}, // Populated
			ClientSecret: "",                             // Empty
		},
		Scopes: nil, // Nil
	}

	rules := templatingRules{
		Application: &resourceRules{
			Variables: []string{
				"ClientID",
				"RedirectURI",
				"OAuth.ClientSecret",
			},
			ArrayVariables: []string{
				"OAuth.GrantTypes",
				"Scopes",
			},
		},
	}

	parameterizer := newParameterizer(rules, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(),
		app, "Application", testResourceID, toDeclarativeResourceRules(rules.Application))

	require.NoError(t, err)
	require.NotEmpty(t, result)

	// All fields should be parameterized regardless of whether they were empty
	assert.Contains(t, result, "clientId:", "ClientID field should be present")
	assert.Contains(t, result, "{{."+tv("APPLICATION", "CLIENT_ID")+"}}",
		"ClientID should be parameterized")

	assert.Contains(t, result, "redirectUri:", "RedirectURI field should be present even though empty")
	assert.Contains(t, result, "{{."+tv("APPLICATION", "REDIRECT_URI")+"}}",
		"RedirectURI should be parameterized")

	assert.Contains(t, result, "clientSecret:", "ClientSecret field should be present even though empty")
	assert.Contains(t, result, "{{."+tv("APPLICATION", "CLIENT_SECRET")+"}}",
		"ClientSecret should be parameterized")

	assert.Contains(t, result, "grantTypes:", "GrantTypes should be present")
	assert.Contains(t, result, "{{- range ."+tv("APPLICATION", "GRANT_TYPES")+"}}",
		"GrantTypes should have range template")

	assert.Contains(t, result, "scopes:", "Scopes should be present even though nil")
	assert.Contains(t, result, "{{- range ."+tv("APPLICATION", "SCOPES")+"}}",
		"Scopes should have range template")
}

func TestStructToMapIgnoringOmitempty(t *testing.T) {
	app := &TestApp{
		Name:        "TestApp",
		ClientID:    "",
		RedirectURI: "",
		OAuth: &TestOAuth{
			GrantTypes:   nil,
			ClientSecret: "",
		},
		Scopes: nil,
	}

	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders)
	result, err := parameterizer.structToMapIgnoringOmitempty(app)

	require.NoError(t, err)
	require.NotNil(t, result)

	// All fields should be present in the map, even if empty
	assert.Contains(t, result, "name")
	assert.Contains(t, result, "clientId")
	assert.Contains(t, result, "redirectUri")
	assert.Contains(t, result, "oauth")
	assert.Contains(t, result, "scopes")

	// Check nested struct
	oauth, ok := result["oauth"].(map[string]interface{})
	require.True(t, ok, "oauth should be a map")
	assert.Contains(t, oauth, "grantTypes")
	assert.Contains(t, oauth, "clientSecret")
}

func TestConvertFieldToInterface_NestedStructs(t *testing.T) {
	app := &TestApp{
		Name: "TestApp",
		OAuth: &TestOAuth{
			GrantTypes:   []string{"code"},
			ClientSecret: "secret",
		},
	}

	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders)
	result, err := parameterizer.structToMapIgnoringOmitempty(app)

	require.NoError(t, err)

	oauth, ok := result["oauth"].(map[string]interface{})
	require.True(t, ok)

	grantTypes, ok := oauth["grantTypes"].([]interface{})
	require.True(t, ok)
	assert.Len(t, grantTypes, 1)
	assert.Equal(t, "code", grantTypes[0])

	clientSecret, ok := oauth["clientSecret"].(string)
	require.True(t, ok)
	assert.Equal(t, "secret", clientSecret)
}

func TestPathToVariableName(t *testing.T) {
	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders).
		forResource("Application", testResourceID)

	tests := []struct {
		path     string
		expected string
	}{
		{"ClientID", tv("APPLICATION", "CLIENT_ID")},
		{"RedirectURI", tv("APPLICATION", "REDIRECT_URI")},
		{"OAuth.ClientSecret", tv("APPLICATION", "CLIENT_SECRET")},
		{"OAuth.GrantTypes", tv("APPLICATION", "GRANT_TYPES")},
		{"InboundAuthConfig.OAuth.ClientID", tv("APPLICATION", "CLIENT_ID")},
		{"simpleField", tv("APPLICATION", "SIMPLE_FIELD")},
		{"ALLCAPS", tv("APPLICATION", "ALLCAPS")},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			result := parameterizer.pathToVariableName(tt.path)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestGeneratePropertyVarName(t *testing.T) {
	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders).
		forResource("IdentityProvider", testResourceID)
	expected := tv("IDENTITY_PROVIDER", "CLIENT_ID")

	for _, propertyName := range []string{"client_id", "client-id", "ClientID"} {
		t.Run(propertyName, func(t *testing.T) {
			assert.Equal(t, expected, parameterizer.generatePropertyVarName(propertyName))
		})
	}
}

// A field named by a rule and a dynamic property are named by different code, and a value captured
// for one must find the name the export wrote for it, so they must agree.
func TestFieldAndPropertyNamesAgree(t *testing.T) {
	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders).
		forResource("Application", testResourceID)

	assert.Equal(t, parameterizer.pathToVariableName("ClientID"),
		parameterizer.generatePropertyVarName("client_id"))
}

// Two resources of one type must not share a variable for one field.
func TestVariableNamesOfTwoResourcesDiffer(t *testing.T) {
	base := newParameterizer(templatingRules{}, TemplatePlaceholders)
	victim := base.forResource("User", testResourceID).generatePropertyVarName("password")
	attacker := base.forResource("User", "0198f3a1-7c2e-7b10-9a44-5d3e8f21c6b8").
		generatePropertyVarName("password")

	assert.NotEqual(t, victim, attacker)
}

func TestToParameterizedYAMLRefusesAResourceWithoutAnID(t *testing.T) {
	app := &TestApp{Name: "TestApp", ClientID: "client"}
	rules := &declarativeresource.ResourceRules{Variables: []string{"ClientID"}}

	_, _, _, err := newParameterizer(templatingRules{}, TemplatePlaceholders).
		ToParameterizedYAML(context.Background(), app, "Application", "", rules)

	assert.ErrorIs(t, err, errResourceHasNoID)
}

func TestToParameterizedYAMLWithoutRulesNeedsNoID(t *testing.T) {
	app := &TestApp{Name: "TestApp"}

	_, _, _, err := newParameterizer(templatingRules{}, TemplatePlaceholders).
		ToParameterizedYAML(context.Background(), app, "Application", "", nil)

	assert.NoError(t, err)
}

// =============================================================================
// Phase 2: Omitempty Behavior Tests
// =============================================================================

// TestOmitempty_EmptyFieldsWithoutRules tests that empty fields with omitempty
// are omitted when they're NOT in parameterization rules
func TestOmitempty_EmptyFieldsWithoutRules(t *testing.T) {
	app := &TestApp{
		Name:        "TestApp",
		ClientID:    "", // Empty with omitempty - should be omitted
		RedirectURI: "", // Empty with omitempty - should be omitted
		OAuth: &TestOAuth{
			GrantTypes:   nil, // Nil slice with omitempty - should be omitted
			ClientSecret: "",  // Empty with omitempty - should be omitted
		},
		Scopes: nil, // Nil slice with omitempty - should be omitted
	}

	// No parameterization rules - omitempty should work normally
	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(), app, "Application", testResourceID,
		nil)

	require.NoError(t, err)
	require.NotEmpty(t, result)

	// Verify omitempty fields are NOT present
	assert.NotContains(t, result, "clientId:", "Empty ClientID should be omitted")
	assert.NotContains(t, result, "redirectUri:", "Empty RedirectURI should be omitted")
	assert.NotContains(t, result, "grantTypes:", "Nil GrantTypes should be omitted")
	assert.NotContains(t, result, "clientSecret:", "Empty ClientSecret should be omitted")
	assert.NotContains(t, result, "scopes:", "Nil Scopes should be omitted")

	// Verify non-omitempty fields are present
	assert.Contains(t, result, "name: TestApp", "Name field should be present")
}

// TestOmitempty_EmptyArraysOmitted verifies empty arrays with omitempty are not in output
func TestOmitempty_EmptyArraysOmitted(t *testing.T) {
	app := &TestApp{
		Name: "TestApp",
		OAuth: &TestOAuth{
			GrantTypes: []string{}, // Empty array - should be omitted
		},
		Scopes: []string{}, // Empty array - should be omitted
	}

	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(), app, "Application", testResourceID,
		nil)

	require.NoError(t, err)
	assert.NotContains(t, result, "grantTypes:", "Empty GrantTypes array should be omitted")
	assert.NotContains(t, result, "scopes:", "Empty Scopes array should be omitted")
}

// TestOmitempty_NilSlicesOmitted verifies nil slices with omitempty are not in output
func TestOmitempty_NilSlicesOmitted(t *testing.T) {
	app := &TestApp{
		Name: "TestApp",
		OAuth: &TestOAuth{
			GrantTypes: nil, // Nil slice
		},
		Scopes: nil, // Nil slice
	}

	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(), app, "Application", testResourceID,
		nil)

	require.NoError(t, err)
	assert.NotContains(t, result, "grantTypes:", "Nil GrantTypes should be omitted")
	assert.NotContains(t, result, "scopes:", "Nil Scopes should be omitted")
}

// TestOmitempty_NilPointersOmitted verifies nil pointers with omitempty are not in output
func TestOmitempty_NilPointersOmitted(t *testing.T) {
	app := &TestApp{
		Name:  "TestApp",
		OAuth: nil, // Nil pointer - should be omitted
	}

	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(), app, "Application", testResourceID,
		nil)

	require.NoError(t, err)
	assert.NotContains(t, result, "oauth:", "Nil OAuth pointer should be omitted")
	assert.Contains(t, result, "name: TestApp")
}

// =============================================================================
// Phase 3: Parameterization Override Tests
// =============================================================================

// TestParameterization_OverridesOmitemptyForVariables verifies that empty string
// fields in parameterization rules are included despite omitempty
func TestParameterization_OverridesOmitemptyForVariables(t *testing.T) {
	app := &TestApp{
		Name:        "TestApp",
		ClientID:    "", // Empty but in rules - should be included and parameterized
		RedirectURI: "", // Empty but in rules - should be included and parameterized
	}

	rules := templatingRules{
		Application: &resourceRules{
			Variables: []string{
				"ClientID",
				"RedirectURI",
			},
		},
	}

	parameterizer := newParameterizer(rules, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(),
		app, "Application", testResourceID, toDeclarativeResourceRules(rules.Application))

	require.NoError(t, err)

	// These fields should be present and parameterized despite being empty
	assert.Contains(t, result, "clientId:", "ClientID should be present (in rules)")
	assert.Contains(t, result, "{{."+tv("APPLICATION", "CLIENT_ID")+"}}",
		"ClientID should be parameterized")

	assert.Contains(t, result, "redirectUri:", "RedirectURI should be present (in rules)")
	assert.Contains(t, result, "{{."+tv("APPLICATION", "REDIRECT_URI")+"}}",
		"RedirectURI should be parameterized")
}

// TestParameterization_OverridesOmitemptyForArrays verifies that empty array
// fields in parameterization rules are included despite omitempty
func TestParameterization_OverridesOmitemptyForArrays(t *testing.T) {
	app := &TestApp{
		Name:   "TestApp",
		Scopes: nil, // Nil but in rules - should be included and parameterized
	}

	rules := templatingRules{
		Application: &resourceRules{
			ArrayVariables: []string{
				"Scopes",
			},
		},
	}

	parameterizer := newParameterizer(rules, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(),
		app, "Application", testResourceID, toDeclarativeResourceRules(rules.Application))

	require.NoError(t, err)

	// Scopes should be present and parameterized despite being nil
	assert.Contains(t, result, "scopes:", "Scopes should be present (in rules)")
	assert.Contains(t, result, "{{- range ."+tv("APPLICATION", "SCOPES")+"}}",
		"Scopes should be parameterized")
}

// TestParameterization_NestedFieldsWithOmitempty verifies nested empty fields
// in parameterization are included
func TestParameterization_NestedFieldsWithOmitempty(t *testing.T) {
	app := &TestApp{
		Name: "TestApp",
		OAuth: &TestOAuth{
			ClientSecret: "",  // Empty but in rules
			GrantTypes:   nil, // Nil but in rules
		},
	}

	rules := templatingRules{
		Application: &resourceRules{
			Variables: []string{
				"OAuth.ClientSecret",
			},
			ArrayVariables: []string{
				"OAuth.GrantTypes",
			},
		},
	}

	parameterizer := newParameterizer(rules, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(),
		app, "Application", testResourceID, toDeclarativeResourceRules(rules.Application))

	require.NoError(t, err)

	// Nested fields should be present and parameterized
	assert.Contains(t, result, "oauth:", "OAuth should be present")
	assert.Contains(t, result, "clientSecret:", "ClientSecret should be present (in rules)")
	assert.Contains(t, result, "{{."+tv("APPLICATION", "CLIENT_SECRET")+"}}",
		"ClientSecret should be parameterized")
	assert.Contains(t, result, "grantTypes:", "GrantTypes should be present (in rules)")
	assert.Contains(t, result, "{{- range ."+tv("APPLICATION", "GRANT_TYPES")+"}}",
		"GrantTypes should be parameterized")
}

// TestParameterization_MixedRulesAndOmitempty verifies correct behavior when
// some fields are in rules and some are not
func TestParameterization_MixedRulesAndOmitempty(t *testing.T) {
	app := &TestApp{
		Name:        "TestApp",
		ClientID:    "Id", // Empty AND in rules - should be included
		RedirectURI: "",   // Empty but NOT in rules - should be omitted
		OAuth: &TestOAuth{
			ClientSecret: "",  // Empty AND in rules - should be included
			GrantTypes:   nil, // Nil but NOT in rules - should be omitted
		},
		Scopes: nil, // Nil but NOT in rules - should be omitted
	}

	rules := templatingRules{
		Application: &resourceRules{
			Variables: []string{
				"ClientID",
				"oauth.ClientSecret",
			},
		},
	}

	parameterizer := newParameterizer(rules, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(),
		app, "Application", testResourceID, toDeclarativeResourceRules(rules.Application))

	require.NoError(t, err)

	// Fields in rules should be present
	assert.Contains(t, result, "clientId:", "ClientID should be present (in rules)")
	assert.Contains(t, result, "{{."+tv("APPLICATION", "CLIENT_ID")+"}}",
		"ClientID should be parameterized")
	assert.Contains(t, result, "clientSecret:", "ClientSecret should be present (in rules)")
	assert.Contains(t, result, "{{."+tv("APPLICATION", "CLIENT_SECRET")+"}}",
		"ClientSecret should be parameterized")

	// Fields NOT in rules should be omitted
	assert.NotContains(t, result, "redirectUri:", "RedirectURI should be omitted (not in rules)")
	assert.NotContains(t, result, "grantTypes:", "GrantTypes should be omitted (not in rules)")
	assert.NotContains(t, result, "scopes:", "Scopes should be omitted (not in rules)")
}

// =============================================================================
// Phase 4: Field Order Preservation Tests
// =============================================================================

type OrderTestStruct struct {
	FieldA string `yaml:"fieldA"`
	FieldB string `yaml:"fieldB"`
	FieldC string `yaml:"fieldC,omitempty"`
	FieldD string `yaml:"fieldD"`
	FieldE string `yaml:"fieldE,omitempty"`
}

// TestFieldOrder_TopLevelFieldsPreserved verifies top-level fields maintain struct order
func TestFieldOrder_TopLevelFieldsPreserved(t *testing.T) {
	obj := &OrderTestStruct{
		FieldA: "valueA",
		FieldB: "valueB",
		FieldC: "valueC",
		FieldD: "valueD",
		FieldE: "valueE",
	}

	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(), obj, "Application", testResourceID,
		nil)

	require.NoError(t, err)

	// Check that fields appear in order
	indexA := indexOf(result, "fieldA:")
	indexB := indexOf(result, "fieldB:")
	indexC := indexOf(result, "fieldC:")
	indexD := indexOf(result, "fieldD:")
	indexE := indexOf(result, "fieldE:")

	assert.True(t, indexA < indexB, "FieldA should come before FieldB")
	assert.True(t, indexB < indexC, "FieldB should come before FieldC")
	assert.True(t, indexC < indexD, "FieldC should come before FieldD")
	assert.True(t, indexD < indexE, "FieldD should come before FieldE")
}

// TestFieldOrder_WithOmittedFields verifies remaining fields maintain relative order after omission
func TestFieldOrder_WithOmittedFields(t *testing.T) {
	obj := &OrderTestStruct{
		FieldA: "valueA",
		FieldB: "valueB",
		FieldC: "", // Empty with omitempty - will be omitted
		FieldD: "valueD",
		FieldE: "", // Empty with omitempty - will be omitted
	}

	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(), obj, "Application", testResourceID,
		nil)

	require.NoError(t, err)

	// Check that remaining fields maintain order
	indexA := indexOf(result, "fieldA:")
	indexB := indexOf(result, "fieldB:")
	indexD := indexOf(result, "fieldD:")

	assert.True(t, indexA < indexB, "FieldA should come before FieldB")
	assert.True(t, indexB < indexD, "FieldB should come before FieldD")

	// Verify omitted fields are not present
	assert.NotContains(t, result, "fieldC:")
	assert.NotContains(t, result, "fieldE:")
}

// TestFieldOrder_MapKeysSorted verifies map keys are emitted in sorted order, so a re-export of
// unchanged data yields the same document. Go randomizes map iteration, so with this many keys
// and repeated exports an unsorted emitter would fail almost every run.
func TestFieldOrder_MapKeysSorted(t *testing.T) {
	keys := []string{"kilo", "alpha", "juliet", "charlie", "india", "bravo", "hotel", "delta", "golf", "echo"}
	values := make(map[string]string, len(keys))
	for _, key := range keys {
		values[key] = "value-" + key
	}
	obj := &MapTestStruct{StringMap: values}

	sortedKeys := slices.Clone(keys)
	slices.Sort(sortedKeys)

	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders)
	var firstResult string
	for attempt := 0; attempt < 20; attempt++ {
		result, _, _, err := parameterizer.ToParameterizedYAML(
			context.Background(), obj, "Application", testResourceID, nil)
		require.NoError(t, err)

		for index := 1; index < len(sortedKeys); index++ {
			previous := indexOf(result, sortedKeys[index-1]+":")
			current := indexOf(result, sortedKeys[index]+":")
			require.GreaterOrEqual(t, previous, 0, "key %s missing from export", sortedKeys[index-1])
			require.Less(t, previous, current, "%s should come before %s", sortedKeys[index-1], sortedKeys[index])
		}

		if attempt == 0 {
			firstResult = result
			continue
		}
		require.Equal(t, firstResult, result, "re-export of unchanged data changed the document")
	}
}

type NestedOrderStruct struct {
	Name   string           `yaml:"name"`
	Config *NestedConfigObj `yaml:"config"`
	Extra  string           `yaml:"extra"`
}

type NestedConfigObj struct {
	Setting1 string `yaml:"setting1"`
	Setting2 string `yaml:"setting2"`
	Setting3 string `yaml:"setting3"`
}

// TestFieldOrder_NestedFieldsPreserved verifies nested struct fields maintain order
func TestFieldOrder_NestedFieldsPreserved(t *testing.T) {
	obj := &NestedOrderStruct{
		Name: "test",
		Config: &NestedConfigObj{
			Setting1: "val1",
			Setting2: "val2",
			Setting3: "val3",
		},
		Extra: "extra",
	}

	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(), obj, "Application", testResourceID,
		nil)

	require.NoError(t, err)

	// Check top-level order
	indexName := indexOf(result, "name:")
	indexConfig := indexOf(result, "config:")
	indexExtra := indexOf(result, "extra:")

	assert.True(t, indexName < indexConfig, "name should come before config")
	assert.True(t, indexConfig < indexExtra, "config should come before extra")

	// Check nested order
	indexSetting1 := indexOf(result, "setting1:")
	indexSetting2 := indexOf(result, "setting2:")
	indexSetting3 := indexOf(result, "setting3:")

	assert.True(t, indexSetting1 < indexSetting2, "setting1 should come before setting2")
	assert.True(t, indexSetting2 < indexSetting3, "setting2 should come before setting3")
}

// =============================================================================
// Phase 5: Edge Case Tests
// =============================================================================

type DeeplyNestedStruct struct {
	Level1 *Level1Struct `yaml:"level1,omitempty"`
}

type Level1Struct struct {
	Name   string        `yaml:"name"`
	Level2 *Level2Struct `yaml:"level2,omitempty"`
}

type Level2Struct struct {
	Name   string        `yaml:"name"`
	Level3 *Level3Struct `yaml:"level3,omitempty"`
}

type Level3Struct struct {
	Name  string   `yaml:"name"`
	Items []string `yaml:"items,omitempty"`
}

// TestEdgeCase_DeeplyNestedStructures tests 3+ level nested structures
func TestEdgeCase_DeeplyNestedStructures(t *testing.T) {
	obj := &DeeplyNestedStruct{
		Level1: &Level1Struct{
			Name: "L1",
			Level2: &Level2Struct{
				Name: "L2",
				Level3: &Level3Struct{
					Name:  "L3",
					Items: []string{"item1", "item2"},
				},
			},
		},
	}

	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(), obj, "Application", testResourceID,
		nil)

	require.NoError(t, err)
	assert.Contains(t, result, "level1:")
	assert.Contains(t, result, "level2:")
	assert.Contains(t, result, "level3:")
	assert.Contains(t, result, "items:")
	assert.Contains(t, result, "- item1")
	assert.Contains(t, result, "- item2")
}

type ArrayOfStructsTest struct {
	Name  string       `yaml:"name"`
	Items []ItemStruct `yaml:"items"`
}

type ItemStruct struct {
	ID    string `yaml:"id"`
	Value string `yaml:"value,omitempty"`
}

// TestEdgeCase_ArraysOfStructs tests arrays containing struct elements
func TestEdgeCase_ArraysOfStructs(t *testing.T) {
	obj := &ArrayOfStructsTest{
		Name: "TestArray",
		Items: []ItemStruct{
			{ID: "1", Value: "val1"},
			{ID: "2", Value: ""},
		},
	}

	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(), obj, "Application", testResourceID,
		nil)

	require.NoError(t, err)
	assert.Contains(t, result, "items:")
	assert.Contains(t, result, "id: \"1\"")
	assert.Contains(t, result, "id: \"2\"")
	assert.Contains(t, result, "value: val1")
	// Second item's value should be omitted due to omitempty
	// Count occurrences of "value:" - should only be 1
	valueCount := countOccurrences(result, "value:")
	assert.Equal(t, 1, valueCount, "Only first item should have value field")
}

// TestEdgeCase_EmptyStructWithOmitempty tests struct with all empty fields
func TestEdgeCase_EmptyStructWithOmitempty(t *testing.T) {
	app := &TestApp{
		Name:  "TestApp",
		OAuth: &TestOAuth{
			// All fields empty with omitempty
		},
	}

	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(), app, "Application", testResourceID,
		nil)

	require.NoError(t, err)

	// OAuth should still be present (not nil), but its fields should be omitted
	assert.Contains(t, result, "oauth:")
	assert.NotContains(t, result, "grantTypes:")
	assert.NotContains(t, result, "clientSecret:")
}

// =============================================================================
// Helper Functions
// =============================================================================

// indexOf returns the index of substr in str, or -1 if not found
func indexOf(str, substr string) int {
	for i := 0; i <= len(str)-len(substr); i++ {
		if str[i:i+len(substr)] == substr {
			return i
		}
	}
	return -1
}

// countOccurrences counts how many times substr appears in str
func countOccurrences(str, substr string) int {
	count := 0
	for i := 0; i <= len(str)-len(substr); i++ {
		if str[i:i+len(substr)] == substr {
			count++
			i += len(substr) - 1
		}
	}
	return count
}

// =============================================================================
// Additional Coverage Tests for isEmptyValue
// =============================================================================

type NumericTestStruct struct {
	IntField     int     `yaml:"intField,omitempty"`
	Int8Field    int8    `yaml:"int8Field,omitempty"`
	Int16Field   int16   `yaml:"int16Field,omitempty"`
	Int32Field   int32   `yaml:"int32Field,omitempty"`
	Int64Field   int64   `yaml:"int64Field,omitempty"`
	UintField    uint    `yaml:"uintField,omitempty"`
	Uint8Field   uint8   `yaml:"uint8Field,omitempty"`
	Uint16Field  uint16  `yaml:"uint16Field,omitempty"`
	Uint32Field  uint32  `yaml:"uint32Field,omitempty"`
	Uint64Field  uint64  `yaml:"uint64Field,omitempty"`
	Float32Field float32 `yaml:"float32Field,omitempty"`
	Float64Field float64 `yaml:"float64Field,omitempty"`
	BoolField    bool    `yaml:"boolField,omitempty"`
}

// TestIsEmptyValue_IntegerTypes tests integer type detection
func TestIsEmptyValue_IntegerTypes(t *testing.T) {
	obj := &NumericTestStruct{
		IntField:   0,
		Int8Field:  0,
		Int16Field: 0,
		Int32Field: 0,
		Int64Field: 0,
	}

	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(), obj, "Application", testResourceID,
		nil)

	require.NoError(t, err)

	// All zero integer fields should be omitted
	assert.NotContains(t, result, "intField:")
	assert.NotContains(t, result, "int8Field:")
	assert.NotContains(t, result, "int16Field:")
	assert.NotContains(t, result, "int32Field:")
	assert.NotContains(t, result, "int64Field:")
}

// TestIsEmptyValue_UnsignedIntegerTypes tests unsigned integer type detection
func TestIsEmptyValue_UnsignedIntegerTypes(t *testing.T) {
	obj := &NumericTestStruct{
		UintField:   0,
		Uint8Field:  0,
		Uint16Field: 0,
		Uint32Field: 0,
		Uint64Field: 0,
	}

	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(), obj, "Application", testResourceID,
		nil)

	require.NoError(t, err)

	// All zero unsigned integer fields should be omitted
	assert.NotContains(t, result, "uintField:")
	assert.NotContains(t, result, "uint8Field:")
	assert.NotContains(t, result, "uint16Field:")
	assert.NotContains(t, result, "uint32Field:")
	assert.NotContains(t, result, "uint64Field:")
}

// TestIsEmptyValue_FloatTypes tests float type detection
func TestIsEmptyValue_FloatTypes(t *testing.T) {
	obj := &NumericTestStruct{
		Float32Field: 0.0,
		Float64Field: 0.0,
	}

	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(), obj, "Application", testResourceID,
		nil)

	require.NoError(t, err)

	// All zero float fields should be omitted
	assert.NotContains(t, result, "float32Field:")
	assert.NotContains(t, result, "float64Field:")
}

// TestIsEmptyValue_BoolType tests bool type detection
func TestIsEmptyValue_BoolType(t *testing.T) {
	obj := &NumericTestStruct{
		BoolField: false,
	}

	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(), obj, "Application", testResourceID,
		nil)

	require.NoError(t, err)

	// False bool field should be omitted
	assert.NotContains(t, result, "boolField:")
}

// TestIsEmptyValue_NonZeroValues tests that non-zero values are NOT omitted
func TestIsEmptyValue_NonZeroValues(t *testing.T) {
	obj := &NumericTestStruct{
		IntField:     42,
		UintField:    99,
		Float32Field: 3.14,
		Float64Field: 2.718,
		BoolField:    true,
	}

	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(), obj, "Application", testResourceID,
		nil)

	require.NoError(t, err)

	// Non-zero fields should be present
	assert.Contains(t, result, "intField: 42")
	assert.Contains(t, result, "uintField: 99")
	assert.Contains(t, result, "float32Field: 3.14")
	assert.Contains(t, result, "float64Field: 2.718")
	assert.Contains(t, result, "boolField: true")
}

// =============================================================================
// Additional Coverage Tests for convertFieldToInterface
// =============================================================================

type MapTestStruct struct {
	StringMap map[string]string      `yaml:"stringMap"`
	IntMap    map[string]int         `yaml:"intMap"`
	NestedMap map[string]interface{} `yaml:"nestedMap,omitempty"`
}

// TestConvertFieldToInterface_Maps tests map conversion
func TestConvertFieldToInterface_Maps(t *testing.T) {
	obj := &MapTestStruct{
		StringMap: map[string]string{
			"key1": "value1",
			"key2": "value2",
		},
		IntMap: map[string]int{
			"count": 42,
		},
	}

	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders)
	result, err := parameterizer.structToMapIgnoringOmitempty(obj)

	require.NoError(t, err)
	require.NotNil(t, result)

	// Check maps are converted
	stringMap, ok := result["stringMap"].(map[string]interface{})
	require.True(t, ok)
	assert.Equal(t, "value1", stringMap["key1"])
	assert.Equal(t, "value2", stringMap["key2"])

	intMap, ok := result["intMap"].(map[string]interface{})
	require.True(t, ok)
	assert.Equal(t, 42, intMap["count"])
}

// TestConvertFieldToInterface_EmptyMap tests empty map handling
func TestConvertFieldToInterface_EmptyMap(t *testing.T) {
	obj := &MapTestStruct{
		StringMap: map[string]string{},
		IntMap:    nil,
	}

	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders)
	result, err := parameterizer.structToMapIgnoringOmitempty(obj)

	require.NoError(t, err)
	require.NotNil(t, result)

	// Empty map should still be in result
	stringMap, ok := result["stringMap"].(map[string]interface{})
	require.True(t, ok)
	assert.Empty(t, stringMap)
}

// TestHandleMapNode_EmitsKeysInSortedOrder tests that map keys are emitted in a stable order
func TestHandleMapNode_EmitsKeysInSortedOrder(t *testing.T) {
	data := map[string]string{
		"delta":   "4",
		"alpha":   "1",
		"echo":    "5",
		"charlie": "3",
		"bravo":   "2",
	}

	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders)
	for i := 0; i < 10; i++ {
		node, err := parameterizer.handleMapNode(reflect.ValueOf(data), &resourceRules{}, "")
		require.NoError(t, err)

		keys := make([]string, 0, len(node.Content)/2)
		for j := 0; j < len(node.Content); j += 2 {
			keys = append(keys, node.Content[j].Value)
		}
		assert.Equal(t, []string{"alpha", "bravo", "charlie", "delta", "echo"}, keys)
	}
}

type PrimitiveArrayStruct struct {
	IntArray     []int     `yaml:"intArray"`
	BoolArray    []bool    `yaml:"boolArray"`
	Float64Array []float64 `yaml:"float64Array"`
}

// TestConvertFieldToInterface_PrimitiveArrays tests arrays of primitive types
func TestConvertFieldToInterface_PrimitiveArrays(t *testing.T) {
	obj := &PrimitiveArrayStruct{
		IntArray:     []int{1, 2, 3},
		BoolArray:    []bool{true, false, true},
		Float64Array: []float64{1.1, 2.2, 3.3},
	}

	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders)
	result, err := parameterizer.structToMapIgnoringOmitempty(obj)

	require.NoError(t, err)
	require.NotNil(t, result)

	// Check int array
	intArray, ok := result["intArray"].([]interface{})
	require.True(t, ok)
	assert.Len(t, intArray, 3)
	assert.Equal(t, 1, intArray[0])
	assert.Equal(t, 2, intArray[1])
	assert.Equal(t, 3, intArray[2])

	// Check bool array
	boolArray, ok := result["boolArray"].([]interface{})
	require.True(t, ok)
	assert.Len(t, boolArray, 3)
	assert.Equal(t, true, boolArray[0])
	assert.Equal(t, false, boolArray[1])

	// Check float array
	floatArray, ok := result["float64Array"].([]interface{})
	require.True(t, ok)
	assert.Len(t, floatArray, 3)
	assert.Equal(t, 1.1, floatArray[0])
}

// =============================================================================
// Additional Coverage Tests for renderNode edge cases
// =============================================================================

type ComplexRenderStruct struct {
	Name           string                `yaml:"name"`
	TemplateField  string                `yaml:"templateField"`
	NestedTemplate *NestedTemplateStruct `yaml:"nestedTemplate"`
	ArrayOfMaps    []map[string]string   `yaml:"arrayOfMaps,omitempty"`
}

type NestedTemplateStruct struct {
	Value       string   `yaml:"value"`
	TemplateArr []string `yaml:"templateArr"`
}

// TestRenderNode_ComplexTemplateStructures tests complex rendering scenarios
func TestRenderNode_ComplexTemplateStructures(t *testing.T) {
	obj := &ComplexRenderStruct{
		Name:          "ComplexTest",
		TemplateField: "original_value",
		NestedTemplate: &NestedTemplateStruct{
			Value:       "nested_value",
			TemplateArr: []string{"item1", "item2"},
		},
	}

	rules := templatingRules{
		Application: &resourceRules{
			Variables: []string{
				"TemplateField",
				"NestedTemplate.Value",
			},
			ArrayVariables: []string{
				"NestedTemplate.TemplateArr",
			},
		},
	}

	parameterizer := newParameterizer(rules, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(),
		obj, "Application", testResourceID, toDeclarativeResourceRules(rules.Application))

	require.NoError(t, err)

	// Check template replacements
	assert.Contains(t, result, "{{."+tv("APPLICATION", "TEMPLATE_FIELD")+"}}")
	assert.Contains(t, result, "{{."+tv("APPLICATION", "VALUE")+"}}")
	assert.Contains(t, result, "{{- range ."+tv("APPLICATION", "TEMPLATE_ARR")+"}}")
	assert.Contains(t, result, "{{- end}}")
}

// TestRenderNode_ArrayOfMaps tests rendering arrays containing maps
func TestRenderNode_ArrayOfMaps(t *testing.T) {
	obj := &ComplexRenderStruct{
		Name: "MapArrayTest",
		ArrayOfMaps: []map[string]string{
			{"key1": "value1", "key2": "value2"},
			{"key3": "value3"},
		},
	}

	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(), obj, "Application", testResourceID,
		nil)

	require.NoError(t, err)

	// Check array of maps is rendered
	assert.Contains(t, result, "arrayOfMaps:")
	assert.Contains(t, result, "key1: value1")
	assert.Contains(t, result, "key2: value2")
	assert.Contains(t, result, "key3: value3")
}

// TestToParameterizedYAML_NilRules tests behavior with nil rules
func TestToParameterizedYAML_NilRules(t *testing.T) {
	obj := &TestApp{
		Name:     "TestApp",
		ClientID: "test-client-id",
	}

	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(), obj, "Application", testResourceID,
		nil)

	require.NoError(t, err)
	require.NotEmpty(t, result)

	// With nil rules, fields should just be serialized normally without parameterization
	assert.Contains(t, result, "name: TestApp")
	assert.Contains(t, result, "clientId: test-client-id")
	assert.NotContains(t, result, "{{.") // No template variables
}

// TestToParameterizedYAML_NilRulesWithOmitempty tests behavior with nil rules and omitempty fields
func TestToParameterizedYAML_NilRulesWithOmitempty(t *testing.T) {
	obj := &TestApp{
		Name:     "TestApp",
		ClientID: "test-client",
	}

	rules := templatingRules{
		Application: nil, // Nil rules
	}

	parameterizer := newParameterizer(rules, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(),
		obj, "Application", testResourceID, toDeclarativeResourceRules(rules.Application))

	require.NoError(t, err)
	require.NotEmpty(t, result)

	// Without rules, should just output normal YAML
	assert.Contains(t, result, "name: TestApp")
	assert.Contains(t, result, "clientId: test-client")
	assert.NotContains(t, result, "{{.")
}

// TestStructToMapIgnoringOmitempty_NonStructInput tests error handling for non-struct input
func TestStructToMapIgnoringOmitempty_NonStructInput(t *testing.T) {
	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders)

	// Test with string
	_, err := parameterizer.structToMapIgnoringOmitempty("not a struct")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "expected struct")

	// Test with int
	_, err = parameterizer.structToMapIgnoringOmitempty(123)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "expected struct")
}

type ComplexNestedArrayStruct struct {
	Name  string                `yaml:"name"`
	Items []NestedItemWithArray `yaml:"items"`
}

type NestedItemWithArray struct {
	ID     string   `yaml:"id"`
	Values []string `yaml:"values"`
}

// TestRenderNode_NestedArraysInSequence tests rendering nested arrays in sequence items
func TestRenderNode_NestedArraysInSequence(t *testing.T) {
	obj := &ComplexNestedArrayStruct{
		Name: "NestedArrayTest",
		Items: []NestedItemWithArray{
			{
				ID:     "item1",
				Values: []string{"val1", "val2"},
			},
		},
	}

	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(), obj, "Application", testResourceID,
		nil)

	require.NoError(t, err)

	// Check nested array rendering
	assert.Contains(t, result, "items:")
	assert.Contains(t, result, "id: item1")
	assert.Contains(t, result, "values:")
	assert.Contains(t, result, "- val1")
	assert.Contains(t, result, "- val2")
}

// TestFieldToNode_NilPointer tests nil pointer handling in fieldToNode
func TestFieldToNode_NilPointer(t *testing.T) {
	obj := &TestApp{
		Name:  "TestApp",
		OAuth: nil, // Nil pointer
	}

	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(), obj, "Application", testResourceID,
		nil)

	require.NoError(t, err)

	// Nil OAuth pointer should be omitted due to omitempty
	assert.NotContains(t, result, "oauth:")
}

// TestConvertPathToYAMLPath_NonStructType tests path conversion with non-struct types
func TestConvertPathToYAMLPath_NonStructType(t *testing.T) {
	obj := &TestApp{
		Name:   "TestApp",
		Scopes: []string{"scope1"}, // Scopes is a slice, not a struct
	}

	rules := templatingRules{
		Application: &resourceRules{
			Variables: []string{
				"Scopes.InvalidPath", // This path tries to access a field on a slice
			},
		},
	}

	parameterizer := newParameterizer(rules, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(),
		obj, "Application", testResourceID, toDeclarativeResourceRules(rules.Application))

	require.NoError(t, err)
	// Should still generate output, even though path doesn't fully resolve
	assert.Contains(t, result, "name: TestApp")
}

// TestFindFieldByNameCaseInsensitive_NotFound tests field lookup when field doesn't exist
func TestFindFieldByNameCaseInsensitive_NotFound(t *testing.T) {
	obj := &TestApp{
		Name: "TestApp",
	}

	rules := templatingRules{
		Application: &resourceRules{
			Variables: []string{
				"NonExistentField", // Field that doesn't exist
			},
		},
	}

	parameterizer := newParameterizer(rules, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(),
		obj, "Application", testResourceID, toDeclarativeResourceRules(rules.Application))

	require.NoError(t, err)
	// Should generate output without the non-existent field
	assert.Contains(t, result, "name: TestApp")
}

// TestToParameterizedYAML_InvalidStruct tests error when passing non-struct type.
func TestToParameterizedYAML_InvalidStruct(t *testing.T) {
	p := newParameterizer(templatingRules{
		Application: &resourceRules{
			Variables: []string{"Name"},
		},
	}, TemplatePlaceholders)

	// Pass non-struct type
	var notAStruct int = 42

	_, _, _, err := p.ToParameterizedYAML(context.Background(), notAStruct, "Application", testResourceID, nil)

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "failed to convert object to node")
	assert.Contains(t, err.Error(), "expected struct")
}

// TestHandleInterfaceValue_WithComplexObject tests handleInterfaceValue with complex nested objects
func TestHandleInterfaceValue_WithComplexObject(t *testing.T) {
	p := newParameterizer(templatingRules{}, TemplatePlaceholders)

	// Create a complex interface{} value
	complexData := map[string]interface{}{
		"title":       "Login Page",
		"description": "Please enter your credentials",
		"components": []interface{}{
			map[string]interface{}{
				"id":       "username_field",
				"type":     "TEXT_INPUT",
				"label":    "Username",
				"required": true,
			},
			map[string]interface{}{
				"id":       "password_field",
				"type":     "PASSWORD_INPUT",
				"label":    "Password",
				"required": true,
			},
		},
		"theme": map[string]interface{}{
			"primaryColor":   "#0066cc",
			"secondaryColor": "#6c757d",
			"fonts": map[string]interface{}{
				"heading": "Arial",
				"body":    "Helvetica",
			},
		},
	}

	// Wrap in interface{} to get the right reflect type
	var interfaceValue interface{} = complexData
	reflectValue := reflect.ValueOf(&interfaceValue).Elem()

	node := p.handleInterfaceValue(reflectValue)

	require.NotNil(t, node)
	assert.Equal(t, yaml.ScalarNode, node.Kind)
	assert.Equal(t, "!!str", node.Tag)

	// Verify it's valid JSON
	var parsed interface{}
	err := json.Unmarshal([]byte(node.Value), &parsed)
	require.NoError(t, err)

	// Verify structure is preserved
	parsedMap, ok := parsed.(map[string]interface{})
	require.True(t, ok)
	assert.Equal(t, "Login Page", parsedMap["title"])
	assert.Equal(t, "Please enter your credentials", parsedMap["description"])

	components, ok := parsedMap["components"].([]interface{})
	require.True(t, ok)
	assert.Len(t, components, 2)

	theme, ok := parsedMap["theme"].(map[string]interface{})
	require.True(t, ok)
	assert.Equal(t, "#0066cc", theme["primaryColor"])
}

// TestHandleInterfaceValue_WithNilInterface tests handleInterfaceValue with nil interface
func TestHandleInterfaceValue_WithNilInterface(t *testing.T) {
	p := newParameterizer(templatingRules{}, TemplatePlaceholders)

	var nilInterface interface{}
	reflectValue := reflect.ValueOf(&nilInterface).Elem()

	node := p.handleInterfaceValue(reflectValue)

	require.NotNil(t, node)
	assert.Equal(t, yaml.ScalarNode, node.Kind)
	assert.Equal(t, "!!null", node.Tag)
	assert.Equal(t, "null", node.Value)
}

// TestHandleInterfaceValue_WithPrimitiveTypes tests handleInterfaceValue with various primitive types
func TestHandleInterfaceValue_WithPrimitiveTypes(t *testing.T) {
	p := newParameterizer(templatingRules{}, TemplatePlaceholders)

	testCases := []struct {
		name          string
		value         interface{}
		expectedValue string
	}{
		{
			name:          "string value",
			value:         "test string",
			expectedValue: `"test string"`,
		},
		{
			name:          "integer value",
			value:         42,
			expectedValue: "42",
		},
		{
			name:          "float value",
			value:         3.14,
			expectedValue: "3.14",
		},
		{
			name:          "boolean true",
			value:         true,
			expectedValue: "true",
		},
		{
			name:          "boolean false",
			value:         false,
			expectedValue: "false",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Wrap in interface{} to get the right reflect type
			var interfaceValue interface{} = tc.value
			reflectValue := reflect.ValueOf(&interfaceValue).Elem()

			node := p.handleInterfaceValue(reflectValue)

			require.NotNil(t, node)
			assert.Equal(t, yaml.ScalarNode, node.Kind)
			assert.Equal(t, "!!str", node.Tag)
			assert.Equal(t, tc.expectedValue, node.Value)
		})
	}
}

// TestHandleInterfaceValue_WithArrays tests handleInterfaceValue with arrays
func TestHandleInterfaceValue_WithArrays(t *testing.T) {
	p := newParameterizer(templatingRules{}, TemplatePlaceholders)

	testCases := []struct {
		name  string
		value interface{}
	}{
		{
			name:  "string array",
			value: []string{"one", "two", "three"},
		},
		{
			name:  "integer array",
			value: []int{1, 2, 3, 4, 5},
		},
		{
			name: "mixed array",
			value: []interface{}{
				"string",
				42,
				true,
				map[string]interface{}{"key": "value"},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Wrap in interface{} to get the right reflect type
			var interfaceValue interface{} = tc.value
			reflectValue := reflect.ValueOf(&interfaceValue).Elem()

			node := p.handleInterfaceValue(reflectValue)

			require.NotNil(t, node)
			assert.Equal(t, yaml.ScalarNode, node.Kind)
			assert.Equal(t, "!!str", node.Tag)

			// Verify it's valid JSON
			var parsed interface{}
			err := json.Unmarshal([]byte(node.Value), &parsed)
			require.NoError(t, err, "Should produce valid JSON")
		})
	}
}

// TestHandleInterfaceValue_WithNestedStructures tests handleInterfaceValue with deeply nested structures
func TestHandleInterfaceValue_WithNestedStructures(t *testing.T) {
	p := newParameterizer(templatingRules{}, TemplatePlaceholders)

	deeplyNested := map[string]interface{}{
		"level1": map[string]interface{}{
			"level2": map[string]interface{}{
				"level3": map[string]interface{}{
					"level4": map[string]interface{}{
						"level5": "deep value",
						"array": []interface{}{
							map[string]interface{}{
								"nested_key": "nested_value",
							},
						},
					},
				},
			},
		},
	}

	// Wrap in interface{} to get the right reflect type
	var interfaceValue interface{} = deeplyNested
	reflectValue := reflect.ValueOf(&interfaceValue).Elem()

	node := p.handleInterfaceValue(reflectValue)

	require.NotNil(t, node)
	assert.Equal(t, yaml.ScalarNode, node.Kind)
	assert.Equal(t, "!!str", node.Tag)

	// Verify it's valid JSON and structure is preserved
	var parsed map[string]interface{}
	err := json.Unmarshal([]byte(node.Value), &parsed)
	require.NoError(t, err)

	// Navigate to the deep value
	level1, ok := parsed["level1"].(map[string]interface{})
	require.True(t, ok)
	level2, ok := level1["level2"].(map[string]interface{})
	require.True(t, ok)
	level3, ok := level2["level3"].(map[string]interface{})
	require.True(t, ok)
	level4, ok := level3["level4"].(map[string]interface{})
	require.True(t, ok)
	assert.Equal(t, "deep value", level4["level5"])
}

// TestHandleInterfaceValue_WithEmptyStructures tests handleInterfaceValue with empty containers
func TestHandleInterfaceValue_WithEmptyStructures(t *testing.T) {
	p := newParameterizer(templatingRules{}, TemplatePlaceholders)

	testCases := []struct {
		name  string
		value interface{}
	}{
		{
			name:  "empty map",
			value: map[string]interface{}{},
		},
		{
			name:  "empty slice",
			value: []interface{}{},
		},
		{
			name:  "empty string slice",
			value: []string{},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Wrap in interface{} to get the right reflect type
			var interfaceValue interface{} = tc.value
			reflectValue := reflect.ValueOf(&interfaceValue).Elem()

			node := p.handleInterfaceValue(reflectValue)

			require.NotNil(t, node)
			assert.Equal(t, yaml.ScalarNode, node.Kind)
			assert.Equal(t, "!!str", node.Tag)

			// Verify it's valid JSON
			var parsed interface{}
			err := json.Unmarshal([]byte(node.Value), &parsed)
			require.NoError(t, err)
		})
	}
}

// TestHandleInterfaceValue_WithUnmarshallableType tests fallback to fmt.Sprintf when JSON marshaling fails
func TestHandleInterfaceValue_WithUnmarshallableType(t *testing.T) {
	p := newParameterizer(templatingRules{}, TemplatePlaceholders)

	// Create a type that json.Marshal cannot handle but doesn't panic
	// Use a map with non-string keys (json.Marshal will fail for this)
	type customKey struct {
		ID int
	}

	problemMap := map[customKey]string{
		{ID: 1}: "value1",
		{ID: 2}: "value2",
	}

	// Wrap in interface{} to get the right reflect type
	var interfaceValue interface{} = problemMap
	reflectValue := reflect.ValueOf(&interfaceValue).Elem()

	node := p.handleInterfaceValue(reflectValue)

	require.NotNil(t, node)
	assert.Equal(t, yaml.ScalarNode, node.Kind)
	assert.Equal(t, "!!str", node.Tag)

	// Verify it uses the fmt.Sprintf fallback (should contain "map[")
	assert.Contains(t, node.Value, "map[")

	// Verify it's NOT valid JSON (because it used the fallback)
	var parsed interface{}
	err := json.Unmarshal([]byte(node.Value), &parsed)
	assert.Error(t, err, "Should not be valid JSON since it used fmt.Sprintf fallback")
}

// TestFieldToNode_JSONRawMessage tests that json.RawMessage fields are properly converted to JSON strings.
func TestFieldToNode_JSONRawMessage(t *testing.T) {
	p := newParameterizer(templatingRules{}, TemplatePlaceholders)

	// Test with a JSON object - should be exported as a JSON string
	jsonObj := json.RawMessage(
		`{"username":{"type":"string","required":true},"email":{"type":"string","required":true}}`)
	v := reflect.ValueOf(jsonObj)
	node, err := p.fieldToNode(v, nil, "")

	require.NoError(t, err)
	require.NotNil(t, node)
	assert.Equal(t, yaml.ScalarNode, node.Kind)
	assert.Equal(t, "!!str", node.Tag)

	// Verify it's a valid JSON string
	assert.JSONEq(t,
		`{"username":{"type":"string","required":true},"email":{"type":"string","required":true}}`, node.Value)
}

// TestFieldToNode_JSONRawMessageArray tests that json.RawMessage with JSON array is properly converted to JSON string.
func TestFieldToNode_JSONRawMessageArray(t *testing.T) {
	p := newParameterizer(templatingRules{}, TemplatePlaceholders)

	// Test with a JSON array - should be exported as a JSON string
	jsonArr := json.RawMessage(`["item1","item2","item3"]`)
	v := reflect.ValueOf(jsonArr)
	node, err := p.fieldToNode(v, nil, "")

	require.NoError(t, err)
	require.NotNil(t, node)
	assert.Equal(t, yaml.ScalarNode, node.Kind)
	assert.Equal(t, "!!str", node.Tag)

	// Verify it's a valid JSON string
	assert.JSONEq(t, `["item1","item2","item3"]`, node.Value)
}

// TestFieldToNode_JSONRawMessageEmpty tests that empty json.RawMessage is handled correctly.
func TestFieldToNode_JSONRawMessageEmpty(t *testing.T) {
	p := newParameterizer(templatingRules{}, TemplatePlaceholders)

	// Test with empty JSON
	jsonEmpty := json.RawMessage(``)
	v := reflect.ValueOf(jsonEmpty)
	node, err := p.fieldToNode(v, nil, "")

	require.NoError(t, err)
	require.NotNil(t, node)
	assert.Equal(t, yaml.ScalarNode, node.Kind)
	// Empty json.RawMessage should return null
	assert.Equal(t, "!!null", node.Tag)
	assert.Equal(t, "null", node.Value)
}

// TestFieldToNode_JSONRawMessageNil tests that nil json.RawMessage is handled correctly.
func TestFieldToNode_JSONRawMessageNil(t *testing.T) {
	p := newParameterizer(templatingRules{}, TemplatePlaceholders)

	// Test with nil json.RawMessage (nil slice)
	var jsonNil json.RawMessage // nil slice
	v := reflect.ValueOf(jsonNil)
	node, err := p.fieldToNode(v, nil, "")

	require.NoError(t, err)
	require.NotNil(t, node)
	assert.Equal(t, yaml.ScalarNode, node.Kind)
	// Nil json.RawMessage (nil slice with Len() == 0) should return null
	assert.Equal(t, "!!null", node.Tag)
	assert.Equal(t, "null", node.Value)
}

// TestFieldToNode_JSONRawMessageInvalid tests that invalid JSON in RawMessage returns an error.
func TestFieldToNode_JSONRawMessageInvalid(t *testing.T) {
	p := newParameterizer(templatingRules{}, TemplatePlaceholders)

	// Test with invalid JSON
	jsonInvalid := json.RawMessage(`{invalid json}`)
	v := reflect.ValueOf(jsonInvalid)
	node, err := p.fieldToNode(v, nil, "")

	// Should return an error for invalid JSON
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid JSON in RawMessage")
	assert.Nil(t, node)
}

// TestToParameterizedYAML_JSONRawMessageInvalid tests that ToParameterizedYAML propagates
// errors when a struct contains invalid json.RawMessage
func TestToParameterizedYAML_JSONRawMessageInvalid(t *testing.T) {
	type TestSchema struct {
		ID     string          `yaml:"id"`
		Name   string          `yaml:"name"`
		Schema json.RawMessage `yaml:"schema"`
	}

	p := newParameterizer(templatingRules{}, TemplatePlaceholders)

	// Create a schema with invalid JSON
	schema := TestSchema{
		ID:     "test-id",
		Name:   "TestSchema",
		Schema: json.RawMessage(`{invalid json}`),
	}

	// Should return an error
	result, _, _, err := p.ToParameterizedYAML(context.Background(), schema, "EntityType", testResourceID,
		nil)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid JSON in RawMessage")
	assert.Empty(t, result)
}

// TestToParameterizedYAML_NestedStructWithInvalidJSON tests error propagation
// when a nested struct contains invalid json.RawMessage
func TestToParameterizedYAML_NestedStructWithInvalidJSON(t *testing.T) {
	type NestedConfig struct {
		Name   string          `yaml:"name"`
		Config json.RawMessage `yaml:"config"`
	}

	type OuterStruct struct {
		ID     string        `yaml:"id"`
		Nested *NestedConfig `yaml:"nested"`
	}

	p := newParameterizer(templatingRules{}, TemplatePlaceholders)

	// Create a struct with nested invalid JSON
	obj := OuterStruct{
		ID: "test-id",
		Nested: &NestedConfig{
			Name:   "NestedConfig",
			Config: json.RawMessage(`{corrupted: json without quotes}`),
		},
	}

	// Should return an error from the nested structure
	result, _, _, err := p.ToParameterizedYAML(context.Background(), obj, "Config", testResourceID, nil)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid JSON in RawMessage")
	assert.Empty(t, result)
}

// =============================================================================
// User Type Import/Export Symmetry Tests
// =============================================================================

// TestEntityTypeImportExportSymmetry verifies that exported entity types can be re-imported
// This test ensures alignment between the export format and the import format used in
// entitytype.EntityTypeRequestWithID
func TestEntityTypeImportExportSymmetry(t *testing.T) {
	// Define the export format (EntityType struct)
	type EntityType struct {
		ID                    string          `yaml:"id"`
		Name                  string          `yaml:"name"`
		OUID                  string          `yaml:"ouId"`
		AllowSelfRegistration bool            `yaml:"allowSelfRegistration,omitempty"`
		Schema                json.RawMessage `yaml:"schema"`
	}

	// Define the import format (EntityTypeRequestWithID struct)
	type EntityTypeRequestWithID struct {
		ID                    string `yaml:"id"`
		Name                  string `yaml:"name"`
		OUID                  string `yaml:"ouId"`
		AllowSelfRegistration bool   `yaml:"allowSelfRegistration,omitempty"`
		Schema                string `yaml:"schema"` // Note: This is a string, not json.RawMessage
	}

	// Original schema with json.RawMessage
	originalSchema := EntityType{
		ID:                    "93e861d5-531a-4495-b373-e3db5250e76a",
		Name:                  "Person",
		OUID:                  "14abcc09-4a7f-417e-be47-88e332148a82",
		AllowSelfRegistration: true,
		Schema: json.RawMessage(
			`{"username":{"type":"string","required":true,"unique":true},"email":{"type":"string","required":true}}`),
	}

	// Export using the parameterizer
	p := newParameterizer(templatingRules{}, TemplatePlaceholders)
	yamlOutput, _, _, err := p.ToParameterizedYAML(context.Background(), originalSchema, "EntityType", testResourceID,
		nil)
	require.NoError(t, err)

	t.Logf("Exported YAML:\n%s", yamlOutput)

	// Parse the exported YAML back as if importing (using EntityTypeRequestWithID format)
	var importedSchema EntityTypeRequestWithID
	err = yaml.Unmarshal([]byte(yamlOutput), &importedSchema)
	require.NoError(t, err)

	// Verify the imported values match the original
	assert.Equal(t, originalSchema.ID, importedSchema.ID)
	assert.Equal(t, originalSchema.Name, importedSchema.Name)
	assert.Equal(t, originalSchema.OUID, importedSchema.OUID)
	assert.Equal(t, originalSchema.AllowSelfRegistration, importedSchema.AllowSelfRegistration)

	// Verify the schema is a string (as required by import format)
	assert.IsType(t, "", importedSchema.Schema)

	// Verify the schema string contains valid JSON
	assert.True(t, json.Valid([]byte(importedSchema.Schema)), "Schema should be valid JSON")

	// Verify the JSON content is equivalent
	var originalJSON, importedJSON map[string]interface{}
	err = json.Unmarshal(originalSchema.Schema, &originalJSON)
	require.NoError(t, err)
	err = json.Unmarshal([]byte(importedSchema.Schema), &importedJSON)
	require.NoError(t, err)

	assert.Equal(t, originalJSON, importedJSON, "Schema JSON content should match")

	// Verify the schema is NOT an array (the original bug)
	var yamlParsed map[string]interface{}
	err = yaml.Unmarshal([]byte(yamlOutput), &yamlParsed)
	require.NoError(t, err)

	_, isArray := yamlParsed["schema"].([]interface{})
	assert.False(t, isArray, "Schema should NOT be exported as an array of bytes")

	_, isString := yamlParsed["schema"].(string)
	assert.True(t, isString, "Schema should be exported as a string")
}

// TestEntityTypeExportFormat verifies the exact export format
// TestRenderNode_I18nRefsInSequenceItemAreQuoted tests that i18n template references
// (e.g. {{ t(key) }}) in sequence-item mapping values are quoted in the exported YAML
// so that the output is valid YAML and can be re-imported without parse errors.
// Regression test for: message field in flow PROMPT nodes exported without quotes.
func TestRenderNode_I18nRefsInSequenceItemAreQuoted(t *testing.T) {
	type Node struct {
		ID      string `yaml:"id"`
		Type    string `yaml:"type"`
		Message string `yaml:"message,omitempty"`
		Next    string `yaml:"next,omitempty"`
	}
	type Flow struct {
		Name  string `yaml:"name"`
		Nodes []Node `yaml:"nodes"`
	}

	obj := &Flow{
		Name: "User Onboarding Flow",
		Nodes: []Node{
			{
				ID:      "invite_email_service_unavailable",
				Type:    "PROMPT",
				Message: "{{ t(onboarding:forms.invite_email_unavailable.title) }}",
				Next:    "invite_link_status",
			},
			{
				ID:      "invite_link_status",
				Type:    "PROMPT",
				Message: "The invite link is ready to share",
				Next:    "invite_verify",
			},
		},
	}

	p := newParameterizer(templatingRules{}, TemplatePlaceholders)
	// Use empty (non-nil) rules to exercise the custom renderNode path (same as flows)
	result, _, _, err := p.ToParameterizedYAML(context.Background(),
		obj, "Flow", testResourceID,
		toDeclarativeResourceRules(&resourceRules{}))
	require.NoError(t, err)

	// The i18n reference must be single-quoted so the output is valid YAML.
	assert.Contains(t, result, `message: '{{ t(onboarding:forms.invite_email_unavailable.title) }}'`,
		"i18n reference in message field should be quoted in exported YAML")

	// Plain string messages must remain unquoted.
	assert.Contains(t, result, "message: The invite link is ready to share",
		"plain string message should remain unquoted")

	// Verify the output parses as valid YAML and round-trips correctly.
	var parsed Flow
	require.NoError(t, yaml.Unmarshal([]byte(result), &parsed),
		"exported YAML must be parseable")
	assert.Equal(t, "{{ t(onboarding:forms.invite_email_unavailable.title) }}",
		parsed.Nodes[0].Message)
	assert.Equal(t, "The invite link is ready to share", parsed.Nodes[1].Message)
}

// TestRenderMappingValue_I18nRefsAreQuoted tests that i18n refs at the mapping level
// are also quoted, distinguishing them from real parameterization variables.
func TestRenderMappingValue_I18nRefsAreQuoted(t *testing.T) {
	type Resource struct {
		Name    string `yaml:"name"`
		Message string `yaml:"message,omitempty"`
		// A real parameterization variable placeholder (written unquoted)
		Callback string `yaml:"callbackUrl,omitempty"`
	}

	obj := &Resource{
		Name:     "Test",
		Message:  "{{ t(signup:forms.credentials.title) }}",
		Callback: "{{." + tv("APPLICATION", "CALLBACK_URL") + "}}",
	}

	p := newParameterizer(templatingRules{}, TemplatePlaceholders)
	result, _, _, err := p.ToParameterizedYAML(context.Background(),
		obj, "Application", testResourceID,
		toDeclarativeResourceRules(&resourceRules{Variables: []string{"Callback"}}))
	require.NoError(t, err)

	// i18n reference must be single-quoted.
	assert.Contains(t, result, `message: '{{ t(signup:forms.credentials.title) }}'`)
	// Real parameterization variable must remain unquoted (Go template syntax).
	assert.Contains(t, result, `callbackUrl: {{.`+tv("APPLICATION", "CALLBACK_URL")+`}}`)
}

func TestEntityTypeExportFormat(t *testing.T) {
	type EntityType struct {
		ID                    string          `yaml:"id"`
		Name                  string          `yaml:"name"`
		OUID                  string          `yaml:"ouId"`
		AllowSelfRegistration bool            `yaml:"allowSelfRegistration,omitempty"`
		Schema                json.RawMessage `yaml:"schema"`
	}

	schema := EntityType{
		ID:                    "test-id",
		Name:                  "TestSchema",
		OUID:                  "test-ou",
		AllowSelfRegistration: false,
		Schema:                json.RawMessage(`{"field1":"value1"}`),
	}

	p := newParameterizer(templatingRules{}, TemplatePlaceholders)
	yamlOutput, _, _, err := p.ToParameterizedYAML(context.Background(), schema, "EntityType", testResourceID, nil)
	require.NoError(t, err)

	// Verify the schema field is a plain string in the YAML, not a structured object
	// This ensures it can be imported using the string type in EntityTypeRequestWithID
	assert.Contains(t, yamlOutput, `schema: '{"field1":"value1"}'`,
		"Schema should be exported as a quoted JSON string")
	assert.NotContains(t, yamlOutput, "schema:\n  field1:",
		"Schema should NOT be exported as a nested YAML structure")
	assert.NotContains(t, yamlOutput, "schema:\n  - ",
		"Schema should NOT be exported as a YAML array")
}

// =============================================================================
// Resource Server Export Scenario Tests
// =============================================================================

// resourceServerRules mirrors the resource server exporter's rules.
var resourceServerRules = &declarativeresource.ResourceRules{Variables: []string{"Identifier"}}

// exportableResourceServer returns a resource server whose delimiter and descriptions hold characters
// plain YAML cannot read.
func exportableResourceServer(delimiter string) *providers.ResourceServer {
	return &providers.ResourceServer{
		ID:          "019ddcf3-c67c-7521-a3a1-6744abb241a7",
		Name:        "Orders API",
		Description: "Orders: read and write",
		Identifier:  "https://orders.example.com",
		OUID:        "019ddcf3-c5d8-7375-80e3-c5bf524257c8",
		Delimiter:   delimiter,
		Resources: []providers.Resource{
			{
				Name: "Orders", Handle: "orders", Description: "all: every order",
				Actions: []providers.Action{{Name: "Read", Handle: "read", Description: "read: one order"}},
			},
			{Name: "Lines", Handle: "lines", ParentHandle: "orders"},
		},
	}
}

// The identifier is parameterized, in each style, and nothing else a resource server holds is.
func TestResourceServerExport_IdentifierIsParameterized(t *testing.T) {
	rs := exportableResourceServer(":")

	p := newParameterizer(templatingRules{}, TemplatePlaceholders)
	result, vars, secrets, err := p.ToParameterizedYAML(context.Background(), rs, "ResourceServer", testResourceID,
		resourceServerRules)
	require.NoError(t, err)
	assert.Contains(t, result, "identifier: {{."+tv("RESOURCE_SERVER", "IDENTIFIER")+"}}\n")
	assert.Contains(t, result, "ouId: 019ddcf3-c5d8-7375-80e3-c5bf524257c8\n")
	assert.Equal(t, map[string]string{tv("RESOURCE_SERVER", "IDENTIFIER"): "https://orders.example.com"},
		vars)
	assert.Empty(t, secrets)

	p = newParameterizer(templatingRules{}, ValueReferences)
	result, _, _, err = p.ToParameterizedYAML(context.Background(), rs, "ResourceServer", testResourceID,
		resourceServerRules)
	require.NoError(t, err)
	assert.Contains(t, result, "identifier: var:"+tv("RESOURCE_SERVER", "IDENTIFIER")+"\n")
}

// A stored reference is written out as it stands rather than named again, so a resource server
// imported into a control plane exports the name it was imported with, even one an earlier naming scheme gave it.
func TestResourceServerExport_KeepsAStoredIdentifierReference(t *testing.T) {
	const stored = "RESOURCE_SERVER_OLD_API_IDENTIFIER"
	rs := exportableResourceServer(":")
	rs.Identifier = valueref.VariableReference(stored)

	p := newParameterizer(templatingRules{}, ValueReferences)
	result, _, secrets, err := p.ToParameterizedYAML(context.Background(), rs, "ResourceServer", testResourceID,
		resourceServerRules)
	require.NoError(t, err)
	assert.Contains(t, result, "identifier: var:"+stored+"\n")
	assert.NotContains(t, result, testResourceIDSegment)
	assert.Empty(t, secrets)
}

// Every delimiter a resource server accepts stays quoted with the identifier parameterized
// (yamlfmt:"quoted"), and the export reads back as the resource server it was made from, its
// resources and actions untouched.
func TestResourceServerExport_DelimiterIsQuoted(t *testing.T) {
	for _, delimiter := range strings.Split("._:-/", "") {
		t.Run(delimiter, func(t *testing.T) {
			rs := exportableResourceServer(delimiter)
			for _, style := range []PlaceholderStyle{TemplatePlaceholders, ValueReferences} {
				p := newParameterizer(templatingRules{}, style)
				result, _, _, err := p.ToParameterizedYAML(context.Background(), rs, "ResourceServer", testResourceID,
					resourceServerRules)
				require.NoError(t, err)
				assert.Contains(t, result, "delimiter: "+strconv.Quote(delimiter)+"\n")

				// A template placeholder is filled before the document is read.
				result = strings.ReplaceAll(result, "{{."+tv("RESOURCE_SERVER", "IDENTIFIER")+"}}",
					"https://orders.example.com")
				var parsed providers.ResourceServer
				require.NoError(t, yaml.Unmarshal([]byte(result), &parsed), result)
				assert.Equal(t, delimiter, parsed.Delimiter)
				assert.Equal(t, rs.Description, parsed.Description)
				assert.Equal(t, rs.Resources, parsed.Resources)
			}
		})
	}
}

// Without rules, the delimiter is quoted by the encoder as it always was.
func TestResourceServerExport_DelimiterIsQuotedWithoutRules(t *testing.T) {
	rs := exportableResourceServer(":")

	p := newParameterizer(templatingRules{}, TemplatePlaceholders)
	result, vars, _, err := p.ToParameterizedYAML(context.Background(), rs, "ResourceServer", testResourceID,
		nil)
	require.NoError(t, err)
	assert.Contains(t, result, `delimiter: ":"`)
	assert.Contains(t, result, "identifier: https://orders.example.com")
	assert.Empty(t, vars)
}

// A scalar is written as it is unless its field asks to be quoted or plain YAML cannot read it back
// as the same value.
func TestScalarText(t *testing.T) {
	str := func(value string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value} }
	cases := []struct {
		node *yaml.Node
		want string
	}{
		{str("plain"), "plain"},
		{str("https://example.com/a"), "https://example.com/a"},
		{str(""), ""},
		{str("var:NAME"), "var:NAME"},
		{str("{{.NAME}}"), "{{.NAME}}"},
		{str(":"), `":"`},
		{str("a: b"), `"a: b"`},
		// A JSON string literal, as a user's attributes hold, reads back as the same string.
		{str(`"json-string"`), `"json-string"`},
		{str(`"a # b"`), `"a # b"`},
		{str("true"), "true"},
		{str("x\ny: z"), `"x\ny: z"`},
		{str("line\nbreak"), `"line\nbreak"`},
		// Read back as different text, part of it would be lost.
		{str("Orders # archived"), `"Orders # archived"`},
		{str("#tag"), `"#tag"`},
		// Read back as something other than text, with the rest dropped as a comment.
		{str("true # archived"), `"true # archived"`},
		{str("42 # count"), `"42 # count"`},
		{str("42"), "42"},
		{str("null"), "null"},
		// Read back as something other than text, which is written as YAML on purpose.
		{str(`{"a": 1}`), `{"a": 1}`},
		{str("[a, b]"), "[a, b]"},
		// Read back as a list or a mapping, with the rest dropped as a comment.
		{str("[draft] # pending"), `"[draft] # pending"`},
		{str(`{"a": 1} # note`), `"{\"a\": 1} # note"`},
		{&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "x", Style: yaml.DoubleQuotedStyle}, `"x"`},
		{&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"}, "true"},
	}
	for _, c := range cases {
		assert.Equal(t, c.want, scalarText(c.node), c.node.Value)
	}
}

// A value whose tail YAML would drop as a comment reads back whole once written, whatever the rest
// of it reads as.
func TestScalarTextKeepsACommentTailOnRoundTrip(t *testing.T) {
	for _, value := range []string{"Orders # archived", "true # archived", "[draft] # pending", `{"a": 1} # note`} {
		written := scalarText(&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value})

		var read map[string]string
		require.NoError(t, yaml.Unmarshal([]byte("value: "+written), &read), value)
		assert.Equal(t, value, read["value"], "written as %s", written)
	}
}

// --- Tests for `yaml:",inline"` handling in the parameterizer ---

type inlineInner struct {
	A string   `yaml:"a,omitempty"`
	B string   `yaml:"b,omitempty"`
	C []string `yaml:"c,omitempty"`
}

type inlineTopParent struct {
	Name  string      `yaml:"name"`
	Inner inlineInner `yaml:",inline"`
	Tail  string      `yaml:"tail,omitempty"`
}

// TestInlineEmbed_TopLevelFlattensFields verifies a top-level `yaml:",inline"` embedded
// struct has its fields flattened into the parent mapping (not nested under an empty key)
// and that per-field omitempty is still applied to each flattened field.
func TestInlineEmbed_TopLevelFlattensFields(t *testing.T) {
	obj := &inlineTopParent{
		Name:  "MyApp",
		Inner: inlineInner{A: "alpha", B: "", C: []string{"x", "y"}},
		Tail:  "end",
	}

	p := newParameterizer(templatingRules{}, TemplatePlaceholders)
	out, _, _, err := p.ToParameterizedYAML(context.Background(), obj, "Application", testResourceID, nil)
	require.NoError(t, err)

	// Bug signature: a bare-colon line (empty key holding the embedded struct).
	assert.NotContains(t, out, "\n:\n", "embedded fields must not nest under an empty key")
	// Inline fields appear at the parent's indent level.
	assert.Contains(t, out, "name: MyApp")
	assert.Contains(t, out, "\na: alpha")
	assert.Contains(t, out, "\nc:")
	assert.Contains(t, out, "\ntail: end")
	// B is empty + omitempty + not in rules -> omitted.
	assert.NotContains(t, out, "\nb:")
}

type inlinePtrParent struct {
	Name  string       `yaml:"name"`
	Inner *inlineInner `yaml:",inline"`
}

// TestInlineEmbed_NilPointerSkipped verifies a nil `yaml:",inline"` pointer is skipped
// without emitting anything for it.
func TestInlineEmbed_NilPointerSkipped(t *testing.T) {
	obj := &inlinePtrParent{Name: "App", Inner: nil}
	p := newParameterizer(templatingRules{}, TemplatePlaceholders)
	out, _, _, err := p.ToParameterizedYAML(context.Background(), obj, "Application", testResourceID, nil)
	require.NoError(t, err)

	assert.Contains(t, out, "name: App")
	assert.NotContains(t, out, "\na:")
	assert.NotContains(t, out, "\nb:")
	assert.NotContains(t, out, "\nc:")
}

// TestInlineEmbed_PointerDereferenced verifies a non-nil `yaml:",inline"` pointer is
// dereferenced and its fields flattened.
func TestInlineEmbed_PointerDereferenced(t *testing.T) {
	obj := &inlinePtrParent{Name: "App", Inner: &inlineInner{A: "alpha"}}
	p := newParameterizer(templatingRules{}, TemplatePlaceholders)
	out, _, _, err := p.ToParameterizedYAML(context.Background(), obj, "Application", testResourceID, nil)
	require.NoError(t, err)

	assert.NotContains(t, out, "\n:\n")
	assert.Contains(t, out, "name: App")
	assert.Contains(t, out, "a: alpha")
}

type recInner struct {
	Deep string `yaml:"deep,omitempty"`
}

type recMiddle struct {
	Inner recInner `yaml:",inline"`
	Mid   string   `yaml:"mid,omitempty"`
}

type recParent struct {
	Name string    `yaml:"name"`
	Mid  recMiddle `yaml:",inline"`
}

// TestInlineEmbed_RecursivelyFlattensNestedInline verifies an inline embed that itself
// contains an inline embed is recursively flattened into the parent mapping.
func TestInlineEmbed_RecursivelyFlattensNestedInline(t *testing.T) {
	obj := &recParent{Name: "App", Mid: recMiddle{Inner: recInner{Deep: "value"}, Mid: "middle"}}
	p := newParameterizer(templatingRules{}, TemplatePlaceholders)
	out, _, _, err := p.ToParameterizedYAML(context.Background(), obj, "Application", testResourceID, nil)
	require.NoError(t, err)

	assert.NotContains(t, out, "\n:\n")
	assert.Contains(t, out, "name: App")
	assert.Contains(t, out, "deep: value")
	assert.Contains(t, out, "mid: middle")
}

// TestInlineEmbed_RuleOverridesOmitemptyForInlineField verifies that an empty
// inline-embedded field referenced by parameterization rules is still emitted, exercising
// the rule-based omitempty bypass in appendInlineStructFields.
func TestInlineEmbed_RuleOverridesOmitemptyForInlineField(t *testing.T) {
	obj := &inlineTopParent{Name: "App", Inner: inlineInner{A: "", B: "", C: nil}}
	rules := &resourceRules{Variables: []string{"A"}}

	p := newParameterizer(templatingRules{Application: rules}, TemplatePlaceholders)
	out, _, _, err := p.ToParameterizedYAML(
		context.Background(),
		obj,
		"Application", testResourceID,
		toDeclarativeResourceRules(rules))
	require.NoError(t, err)

	// A is empty but referenced by rules -> emitted (omitempty bypassed).
	assert.Contains(t, out, "\na:")
	// B is empty + omitempty + not in rules -> omitted.
	assert.NotContains(t, out, "\nb:")
}

type inlineQuotedInner struct {
	Delim string `yaml:"delim,omitempty" yamlfmt:"quoted"`
}

type inlineQuotedParent struct {
	Name  string            `yaml:"name"`
	Inner inlineQuotedInner `yaml:",inline"`
}

// TestInlineEmbed_QuotedFieldHonored verifies that `yamlfmt:"quoted"` on a field of
// an inline embed is honored (the value is wrapped in double quotes in the output).
func TestInlineEmbed_QuotedFieldHonored(t *testing.T) {
	obj := &inlineQuotedParent{Name: "App", Inner: inlineQuotedInner{Delim: ":"}}
	p := newParameterizer(templatingRules{}, TemplatePlaceholders)
	out, _, _, err := p.ToParameterizedYAML(context.Background(), obj, "Application", testResourceID, nil)
	require.NoError(t, err)

	assert.Contains(t, out, `delim: ":"`)
}

type bogusInlineParent struct {
	Name string `yaml:"name"`
	// Tagging a non-struct field with `yaml:",inline"` is invalid; the parameterizer
	// must skip it gracefully rather than panic.
	Foo int `yaml:",inline"`
}

// TestInlineEmbed_NonStructValueSkipped verifies that a non-struct field marked
// `yaml:",inline"` is skipped without panicking.
func TestInlineEmbed_NonStructValueSkipped(t *testing.T) {
	obj := &bogusInlineParent{Name: "App", Foo: 42}
	p := newParameterizer(templatingRules{}, TemplatePlaceholders)
	out, _, _, err := p.ToParameterizedYAML(context.Background(), obj, "Application", testResourceID, nil)
	require.NoError(t, err)

	assert.Contains(t, out, "name: App")
	assert.NotContains(t, out, "42")
}

type skipFieldInner struct {
	Visible string `yaml:"visible,omitempty"`
	Skipped string `yaml:"-"`
	NoTag   string
}

type skipFieldParent struct {
	Name  string         `yaml:"name"`
	Inner skipFieldInner `yaml:",inline"`
}

// TestInlineEmbed_HiddenAndUntaggedFieldsSkipped verifies that within an inline embed,
// fields with `yaml:"-"` or no yaml tag at all are skipped.
func TestInlineEmbed_HiddenAndUntaggedFieldsSkipped(t *testing.T) {
	obj := &skipFieldParent{
		Name:  "App",
		Inner: skipFieldInner{Visible: "yes", Skipped: "secret", NoTag: "untagged"},
	}
	p := newParameterizer(templatingRules{}, TemplatePlaceholders)
	out, _, _, err := p.ToParameterizedYAML(context.Background(), obj, "Application", testResourceID, nil)
	require.NoError(t, err)

	assert.Contains(t, out, "visible: yes")
	assert.NotContains(t, out, "secret")
	assert.NotContains(t, out, "untagged")
}

type nestedInlineChild struct {
	Y     string      `yaml:"y,omitempty"`
	Inner inlineInner `yaml:",inline"`
}

type nestedInlineParent struct {
	Name  string            `yaml:"name"`
	Child nestedInlineChild `yaml:"child"`
}

// TestInlineEmbed_InsideNestedStructFlattened verifies the inline detection in the
// nested-struct walker (handleStructNode): an inline embed inside a non-inline child
// struct is also flattened into the child's mapping.
func TestInlineEmbed_InsideNestedStructFlattened(t *testing.T) {
	obj := &nestedInlineParent{
		Name:  "App",
		Child: nestedInlineChild{Y: "outer", Inner: inlineInner{A: "alpha"}},
	}
	p := newParameterizer(templatingRules{}, TemplatePlaceholders)
	out, _, _, err := p.ToParameterizedYAML(context.Background(), obj, "Application", testResourceID, nil)
	require.NoError(t, err)

	// No empty-key nesting inside the child mapping.
	assert.NotContains(t, out, "\n  :\n")
	assert.Contains(t, out, "child:")
	assert.Contains(t, out, "y: outer")
	assert.Contains(t, out, "a: alpha")
}

// A field named under SecretVariables is parameterized exactly as an ordinary one, and additionally
// reported as a credential. This is what lets a caller place it where a read cannot return it.
func TestSecretVariablesAreReportedAsCredentials(t *testing.T) {
	type oauth struct {
		ClientID     string `yaml:"clientId"`
		ClientSecret string `yaml:"clientSecret"`
	}
	type app struct {
		Name  string `yaml:"name"`
		OAuth *oauth `yaml:"oauth"`
	}

	p := newParameterizer(templatingRules{}, TemplatePlaceholders)
	doc, values, secrets, err := p.ToParameterizedYAML(context.Background(),
		&app{Name: "My App", OAuth: &oauth{ClientID: "the-id", ClientSecret: "the-secret"}},
		"Application", testResourceID,
		&declarativeresource.ResourceRules{
			Variables:       []string{"OAuth.ClientID"},
			SecretVariables: []string{"OAuth.ClientSecret"},
		})
	if err != nil {
		t.Fatalf("parameterizing failed: %v", err)
	}

	var idVar, secretVar = tv("APPLICATION", "CLIENT_ID"), tv("APPLICATION", "CLIENT_SECRET")

	// Both are parameterized: the secret one is not treated differently in the document.
	for _, name := range []string{idVar, secretVar} {
		if !strings.Contains(doc, "{{."+name+"}}") {
			t.Fatalf("%s was not parameterized:\n%s", name, doc)
		}
	}
	if values[idVar] != "the-id" || values[secretVar] != "the-secret" {
		t.Fatalf("values did not carry both originals: %v", values)
	}

	// Only the secret one is reported as a credential.
	if !secrets[secretVar] {
		t.Errorf("%s was not reported as a credential", secretVar)
	}
	if secrets[idVar] {
		t.Errorf("%s was reported as a credential", idVar)
	}
}

// Nothing is reported as a credential when no rule says so, so a resource with no secrets does not
// send an ordinary value where a read cannot reach it.
func TestNoSecretVariablesReportsNoCredentials(t *testing.T) {
	type app struct {
		Name string `yaml:"name"`
		Home string `yaml:"home"`
	}

	p := newParameterizer(templatingRules{}, TemplatePlaceholders)
	_, _, secrets, err := p.ToParameterizedYAML(context.Background(),
		&app{Name: "My App", Home: "https://app.test"},
		"Application", testResourceID,
		&declarativeresource.ResourceRules{Variables: []string{"Home"}})
	if err != nil {
		t.Fatalf("parameterizing failed: %v", err)
	}
	if len(secrets) != 0 {
		t.Fatalf("expected no credentials, got %v", secrets)
	}
}

// A control plane writes references rather than template placeholders, and says which collection
// each value is held in. A data plane's export is unchanged by any of this.
func TestTheTwoPlanesWriteDifferentPlaceholders(t *testing.T) {
	type oauth struct {
		ClientID     string `yaml:"clientId"`
		ClientSecret string `yaml:"clientSecret"`
	}
	type app struct {
		Name  string `yaml:"name"`
		OAuth *oauth `yaml:"oauth"`
	}
	rules := &declarativeresource.ResourceRules{
		Variables:       []string{"OAuth.ClientID"},
		SecretVariables: []string{"OAuth.ClientSecret"},
	}
	resource := func() *app {
		return &app{Name: "My App", OAuth: &oauth{ClientID: "the-id", ClientSecret: "the-secret"}}
	}

	dataPlane, _, _, err := newParameterizer(templatingRules{}, TemplatePlaceholders).
		ToParameterizedYAML(context.Background(), resource(), "Application", testResourceID, rules)
	require.NoError(t, err)

	controlPlane, _, _, err := newParameterizer(templatingRules{}, ValueReferences).
		ToParameterizedYAML(context.Background(), resource(), "Application", testResourceID, rules)
	require.NoError(t, err)

	// The data plane exports exactly as it did.
	assert.Contains(t, dataPlane, "{{."+tv("APPLICATION", "CLIENT_ID")+"}}")
	assert.Contains(t, dataPlane, "{{."+tv("APPLICATION", "CLIENT_SECRET")+"}}")

	// The control plane names where each value is held, and the prefix is what says which.
	assert.Contains(t, controlPlane, "var:"+tv("APPLICATION", "CLIENT_ID"))
	assert.Contains(t, controlPlane, "sec:"+tv("APPLICATION", "CLIENT_SECRET"))
	assert.NotContains(t, controlPlane, "{{.", "a reference export carried a template placeholder")

	// Neither carries the value it replaced.
	for _, doc := range []string{dataPlane, controlPlane} {
		assert.NotContains(t, doc, "the-secret")
		assert.NotContains(t, doc, "the-id")
	}
}

// An export that writes references reports no values beside it: the control plane does not hold
// them, so a .env would be empty or, worse, wrong.
func TestAReferenceExportReportsNoEnvFile(t *testing.T) {
	svc := &exportService{parameterizer: newParameterizer(templatingRules{}, ValueReferences)}

	envFile := svc.generateEnvFile([]ExportFile{{
		Content: "clientId: var:" + tv("APPLICATION", "CLIENT_ID") + "\nclientSecret: sec:" +
			tv("APPLICATION", "CLIENT_SECRET") + "\n",
	}}, map[string]string{tv("APPLICATION", "CLIENT_ID"): "the-id"})

	assert.Nil(t, envFile, "a reference export produced a .env")
}

// A value already held as a reference is written out as it stands, not derived again.
//
// The name in a reference is where the value actually went. Deriving a new one would rewrite a name an
// earlier naming scheme gave it, and the document would then point at a value the data plane has never
// held. So the reference here has an old-format name, which only a kept reference can still carry.
func TestAStoredReferenceKeepsItsName(t *testing.T) {
	type oauth struct {
		ClientID     string `yaml:"clientId"`
		ClientSecret string `yaml:"clientSecret"`
	}
	type app struct {
		Name  string `yaml:"name"`
		OAuth *oauth `yaml:"oauth"`
	}

	const storedClientID, storedClientSecret = "APPLICATION_OLD_NAME_CLIENT_ID", "APPLICATION_OLD_NAME_CLIENT_SECRET"
	stored := &app{Name: "New Name", OAuth: &oauth{
		ClientID:     "var:" + storedClientID,
		ClientSecret: "sec:" + storedClientSecret,
	}}
	rules := &declarativeresource.ResourceRules{
		Variables:       []string{"OAuth.ClientID"},
		SecretVariables: []string{"OAuth.ClientSecret"},
	}

	doc, _, secrets, err := newParameterizer(templatingRules{}, ValueReferences).
		ToParameterizedYAML(context.Background(), stored, "Application", testResourceID, rules)
	require.NoError(t, err)

	assert.Contains(t, doc, "var:"+storedClientID)
	assert.Contains(t, doc, "sec:"+storedClientSecret)
	assert.NotContains(t, doc, testResourceIDSegment, "a stored reference was derived again")

	// The credential is still reported as one, under the name it is actually held by.
	assert.True(t, secrets[storedClientSecret], "the stored credential was not reported as one")
	assert.False(t, secrets[tv("APPLICATION", "CLIENT_SECRET")],
		"the credential was also reported under a derived name")
}

// A value that is not yet a reference is still parameterized, so this only preserves what was
// already placed rather than stopping anything from being placed.
func TestAValueThatIsNotAReferenceIsStillParameterized(t *testing.T) {
	type oauth struct {
		ClientSecret string `yaml:"clientSecret"`
	}
	type app struct {
		Name  string `yaml:"name"`
		OAuth *oauth `yaml:"oauth"`
	}

	doc, _, _, err := newParameterizer(templatingRules{}, ValueReferences).
		ToParameterizedYAML(context.Background(),
			&app{Name: "My App", OAuth: &oauth{ClientSecret: "a-literal-secret"}},
			"Application", testResourceID,
			&declarativeresource.ResourceRules{SecretVariables: []string{"OAuth.ClientSecret"}})
	require.NoError(t, err)

	assert.Contains(t, doc, "sec:"+tv("APPLICATION", "CLIENT_SECRET"))
	assert.NotContains(t, doc, "a-literal-secret")
}

// connectionWithProperties mirrors the shape a resource carrying dynamic properties has: a named
// slice of cmodels.Property whose entries are parameterized one by one.
type connectionWithProperties struct {
	Name       string             `yaml:"name"`
	Properties []cmodels.Property `yaml:"properties"`
}

// propertySpec is one property to build, named so a test reads as what it declares.
type propertySpec struct {
	name     string
	value    string
	isSecret bool
}

// newProperties builds the property slice, failing the test rather than the export if a secret
// cannot be encrypted.
func newProperties(t *testing.T, specs ...propertySpec) []cmodels.Property {
	t.Helper()

	properties := make([]cmodels.Property, 0, len(specs))
	for _, spec := range specs {
		property, err := cmodels.NewProperty(spec.name, spec.value, spec.isSecret)
		require.NoError(t, err, "building property %q", spec.name)
		properties = append(properties, *property)
	}
	return properties
}

// A dynamic property is parameterized the same way a named field is: the control plane writes a
// reference naming where the value is held, and the data plane writes a template placeholder.
func TestADynamicPropertyIsParameterizedInBothStyles(t *testing.T) {
	rules := &declarativeresource.ResourceRules{DynamicPropertyFields: []string{"Properties"}}
	resource := func() *connectionWithProperties {
		return &connectionWithProperties{
			Name: "My Connection",
			Properties: newProperties(t,
				propertySpec{name: "host", value: "https://idp.test", isSecret: false},
				propertySpec{name: "apiKey", value: "the-key", isSecret: true},
			),
		}
	}

	dataPlane, _, dataPlaneSecrets, err := newParameterizer(templatingRules{}, TemplatePlaceholders).
		ToParameterizedYAML(context.Background(), resource(), "Connection", testResourceID, rules)
	require.NoError(t, err)

	controlPlane, _, controlPlaneSecrets, err := newParameterizer(templatingRules{}, ValueReferences).
		ToParameterizedYAML(context.Background(), resource(), "Connection", testResourceID, rules)
	require.NoError(t, err)

	assert.Contains(t, dataPlane, "{{."+tv("CONNECTION", "HOST")+"}}")
	assert.Contains(t, dataPlane, "{{."+tv("CONNECTION", "API_KEY")+"}}")

	assert.Contains(t, controlPlane, "var:"+tv("CONNECTION", "HOST"))
	assert.Contains(t, controlPlane, "sec:"+tv("CONNECTION", "API_KEY"))
	assert.NotContains(t, controlPlane, "{{.", "a reference export carried a template placeholder")

	// The credential is reported as one either way, and neither document carries a value.
	for _, secrets := range []map[string]bool{dataPlaneSecrets, controlPlaneSecrets} {
		assert.True(t, secrets[tv("CONNECTION", "API_KEY")],
			"the property marked secret was not reported as a credential")
		assert.False(t, secrets[tv("CONNECTION", "HOST")],
			"an ordinary property was reported as a credential")
	}
	for _, doc := range []string{dataPlane, controlPlane} {
		assert.NotContains(t, doc, "https://idp.test")
		assert.NotContains(t, doc, "the-key")
	}
}

// A dynamic property already holding a reference keeps it, for the same reason a named field does:
// the name in it is where the value actually went, and a name derived now could disagree with it,
// as one stored under an earlier naming scheme does.
func TestAStoredReferenceInADynamicPropertyKeepsItsName(t *testing.T) {
	storedHost, storedKey := "CONNECTION_OLD_NAME_HOST", "CONNECTION_OLD_NAME_API_KEY"
	stored := &connectionWithProperties{
		Name: "New Name",
		Properties: newProperties(t,
			propertySpec{name: "host", value: valueref.VariableReference(storedHost)},
			propertySpec{name: "apiKey", value: valueref.SecretReference(storedKey), isSecret: true},
		),
	}

	doc, _, secrets, err := newParameterizer(templatingRules{}, ValueReferences).
		ToParameterizedYAML(context.Background(), stored, "Connection", testResourceID,
			&declarativeresource.ResourceRules{DynamicPropertyFields: []string{"Properties"}})
	require.NoError(t, err)

	assert.Contains(t, doc, "var:"+storedHost)
	assert.Contains(t, doc, "sec:"+storedKey)
	assert.NotContains(t, doc, testResourceIDSegment, "a stored reference was re-derived")

	// The credential is reported under the name it is actually held by, not the derived one.
	assert.True(t, secrets[storedKey], "the stored credential was not reported under its stored name")
	assert.False(t, secrets[tv("CONNECTION", "API_KEY")],
		"the credential was also reported under a name nothing holds")
}

// A data plane regenerates its placeholders every export, so a stored reference is not something it
// preserves: the value travels in the .env beside the document and the name is derived afresh.
func TestADataPlaneDoesNotPreserveAStoredReferenceInADynamicProperty(t *testing.T) {
	stored := &connectionWithProperties{
		Name: "New Name",
		Properties: newProperties(t,
			propertySpec{name: "host", value: valueref.VariableReference(tv("CONNECTION", "HOST"))}),
	}

	doc, _, _, err := newParameterizer(templatingRules{}, TemplatePlaceholders).
		ToParameterizedYAML(context.Background(), stored, "Connection", testResourceID,
			&declarativeresource.ResourceRules{DynamicPropertyFields: []string{"Properties"}})
	require.NoError(t, err)

	assert.Contains(t, doc, "{{."+tv("CONNECTION", "HOST")+"}}")
	assert.NotContains(t, doc, "var:", "a template export carried a reference")
}

// A property whose value cannot be read is parameterized under its derived name rather than left
// carrying whatever the read returned. A secret is encrypted at rest, so without a crypto provider
// the read fails, which is the case this covers.
func TestADynamicPropertyWhoseValueCannotBeReadIsStillParameterized(t *testing.T) {
	unreadable := &connectionWithProperties{
		Name:       "My Connection",
		Properties: []cmodels.Property{propertyThatCannotBeRead(t)},
	}

	doc, _, secrets, err := newParameterizer(templatingRules{}, ValueReferences).
		ToParameterizedYAML(context.Background(), unreadable, "Connection", testResourceID,
			&declarativeresource.ResourceRules{DynamicPropertyFields: []string{"Properties"}})
	require.NoError(t, err)

	assert.Contains(t, doc, "sec:"+tv("CONNECTION", "API_KEY"))
	assert.True(t, secrets[tv("CONNECTION", "API_KEY")],
		"an unreadable credential was not reported as one")
}

// propertyThatCannotBeRead builds a secret property holding ciphertext no provider can decrypt, so
// GetValue fails when the export reads it.
func propertyThatCannotBeRead(t *testing.T) cmodels.Property {
	t.Helper()

	dto := cmodels.PropertyDTO{Name: "apiKey", Value: "not-ciphertext", IsSecret: true}
	property, err := dto.ToProperty()
	require.NoError(t, err)
	return *property
}

// inboundApp mirrors the shape that makes a path reach more than one value: a list of inbound
// configurations, each carrying its own client credentials.
type inboundOAuth struct {
	ClientID     string `yaml:"clientId"`
	ClientSecret string `yaml:"clientSecret"`
}

type inboundConfig struct {
	OAuthConfig *inboundOAuth `yaml:"config"`
}

type inboundApp struct {
	Name              string          `yaml:"name"`
	InboundAuthConfig []inboundConfig `yaml:"inboundAuthConfig"`
}

var inboundRules = &declarativeresource.ResourceRules{
	Variables:       []string{"InboundAuthConfig[].OAuthConfig.ClientID"},
	SecretVariables: []string{"InboundAuthConfig[].OAuthConfig.ClientSecret"},
}

// A path through a list reaches one value per element, and each element keeps its own reference or
// is replaced on its own. Deciding once for the whole path, from whichever element was read first,
// would leave a literal credential in a later element in the clear because an earlier one was
// already a reference.
func TestEachElementOfAListIsJudgedOnItsOwn(t *testing.T) {
	app := &inboundApp{Name: "My App", InboundAuthConfig: []inboundConfig{
		{OAuthConfig: &inboundOAuth{
			ClientID:     valueref.VariableReference(tv("APPLICATION", "PLACED_CLIENT_ID")),
			ClientSecret: valueref.SecretReference(tv("APPLICATION", "PLACED_CLIENT_SECRET")),
		}},
		{OAuthConfig: &inboundOAuth{ClientID: "a-literal-id", ClientSecret: "a-literal-secret"}},
	}}

	doc, _, secrets, err := newParameterizer(templatingRules{}, ValueReferences).
		ToParameterizedYAML(context.Background(), app, "Application", testResourceID, inboundRules)
	require.NoError(t, err)

	// The literals in the second element are replaced, not carried through.
	assert.NotContains(t, doc, "a-literal-secret", "a literal credential was exported in the clear")
	assert.NotContains(t, doc, "a-literal-id", "a literal value was exported rather than referenced")
	assert.Contains(t, doc, "sec:"+tv("APPLICATION", "CLIENT_SECRET"))
	assert.Contains(t, doc, "var:"+tv("APPLICATION", "CLIENT_ID"))

	// And the references already placed in the first element are kept as they are.
	assert.Contains(t, doc, "sec:"+tv("APPLICATION", "PLACED_CLIENT_SECRET"))
	assert.Contains(t, doc, "var:"+tv("APPLICATION", "PLACED_CLIENT_ID"))

	// Both credentials are reported, each under the name it is held by.
	assert.True(t, secrets[tv("APPLICATION", "PLACED_CLIENT_SECRET")], "the kept credential was not reported")
	assert.True(t, secrets[tv("APPLICATION", "CLIENT_SECRET")], "the replaced credential was not reported")
}

// The order of the elements must not matter: a literal ahead of a reference is replaced just the
// same, and the reference behind it is still kept.
func TestALiteralAheadOfAReferenceIsStillReplaced(t *testing.T) {
	app := &inboundApp{Name: "My App", InboundAuthConfig: []inboundConfig{
		{OAuthConfig: &inboundOAuth{ClientSecret: "a-literal-secret"}},
		{OAuthConfig: &inboundOAuth{ClientSecret: valueref.SecretReference(tv("APPLICATION", "PLACED_CLIENT_SECRET"))}},
	}}

	doc, _, _, err := newParameterizer(templatingRules{}, ValueReferences).
		ToParameterizedYAML(context.Background(), app, "Application", testResourceID, inboundRules)
	require.NoError(t, err)

	assert.NotContains(t, doc, "a-literal-secret")
	assert.Contains(t, doc, "sec:"+tv("APPLICATION", "CLIENT_SECRET"))
	assert.Contains(t, doc, "sec:"+tv("APPLICATION", "PLACED_CLIENT_SECRET"))
}

// A stored credential reference is reported under the name it is held by and no other. Reporting the
// name derived from the resource as it is now as well would, after a rename, report a credential
// under a name nothing holds.
func TestARenamedCredentialIsReportedOnlyUnderItsStoredName(t *testing.T) {
	type oauth struct {
		ClientSecret string `yaml:"clientSecret"`
	}
	type app struct {
		Name  string `yaml:"name"`
		OAuth *oauth `yaml:"oauth"`
	}

	_, _, secrets, err := newParameterizer(templatingRules{}, ValueReferences).
		ToParameterizedYAML(context.Background(),
			&app{Name: "New Name", OAuth: &oauth{
				ClientSecret: valueref.SecretReference(tv("APPLICATION", "CLIENT_SECRET")),
			}},
			"Application", testResourceID,
			&declarativeresource.ResourceRules{SecretVariables: []string{"OAuth.ClientSecret"}})
	require.NoError(t, err)

	assert.Equal(t, map[string]bool{tv("APPLICATION", "CLIENT_SECRET"): true}, secrets)
}

// A value designated a credential that refers to an ordinary variable is refused. A variable is
// what a read returns, so exporting it would point the credential at a collection a read reaches,
// and rewriting the prefix would name a secret that was never stored.
func TestACredentialReferringToAVariableIsRefused(t *testing.T) {
	type oauth struct {
		ClientSecret string `yaml:"clientSecret"`
	}
	type app struct {
		Name  string `yaml:"name"`
		OAuth *oauth `yaml:"oauth"`
	}

	doc, _, _, err := newParameterizer(templatingRules{}, ValueReferences).
		ToParameterizedYAML(context.Background(),
			&app{Name: "My App", OAuth: &oauth{
				ClientSecret: valueref.VariableReference(tv("APPLICATION", "CLIENT_SECRET")),
			}},
			"Application", testResourceID,
			&declarativeresource.ResourceRules{SecretVariables: []string{"OAuth.ClientSecret"}})

	require.Error(t, err)
	assert.True(t, errors.Is(err, errCredentialHeldAsVariable), "unexpected error: %v", err)
	assert.Empty(t, doc)
}

// The same holds for a dynamic property marked secret.
func TestASecretPropertyReferringToAVariableIsRefused(t *testing.T) {
	stored := &connectionWithProperties{
		Name: "My Connection",
		Properties: newProperties(t,
			propertySpec{
				name: "apiKey", value: valueref.VariableReference(tv("CONNECTION", "API_KEY")),
				isSecret: true,
			}),
	}

	_, _, _, err := newParameterizer(templatingRules{}, ValueReferences).
		ToParameterizedYAML(context.Background(), stored, "Connection", testResourceID,
			&declarativeresource.ResourceRules{DynamicPropertyFields: []string{"Properties"}})

	require.Error(t, err)
	assert.True(t, errors.Is(err, errCredentialHeldAsVariable), "unexpected error: %v", err)
}

// A data plane writes placeholders and never keeps a stored value, so the refusal is a control-plane
// concern only: the same resource exports as it always has.
func TestADataPlaneExportsACredentialReferringToAVariable(t *testing.T) {
	type oauth struct {
		ClientSecret string `yaml:"clientSecret"`
	}
	type app struct {
		Name  string `yaml:"name"`
		OAuth *oauth `yaml:"oauth"`
	}

	doc, _, _, err := newParameterizer(templatingRules{}, TemplatePlaceholders).
		ToParameterizedYAML(context.Background(),
			&app{Name: "My App", OAuth: &oauth{ClientSecret: valueref.VariableReference("SOMETHING")}},
			"Application", testResourceID,
			&declarativeresource.ResourceRules{SecretVariables: []string{"OAuth.ClientSecret"}})
	require.NoError(t, err)
	assert.Contains(t, doc, "{{."+tv("APPLICATION", "CLIENT_SECRET")+"}}")
}

// A variable field whose stored reference is into the secret collection names a credential, and is
// reported as one whatever the field is designated.
func TestAKeptSecretReferenceInAVariableIsReported(t *testing.T) {
	type app struct {
		Name string `yaml:"name"`
		Home string `yaml:"home"`
	}

	_, _, secrets, err := newParameterizer(templatingRules{}, ValueReferences).
		ToParameterizedYAML(context.Background(),
			&app{Name: "My App", Home: valueref.SecretReference(tv("APPLICATION", "HOME"))},
			"Application", testResourceID,
			&declarativeresource.ResourceRules{Variables: []string{"Home"}})
	require.NoError(t, err)
	assert.True(t, secrets[tv("APPLICATION", "HOME")])
}

// countingCrypto delegates to the real provider and counts decrypts, each a round trip to whatever
// backs the provider in a deployment.
type countingCrypto struct {
	kmprovider.ConfigCryptoProvider
	decrypts int
}

func (c *countingCrypto) Decrypt(ctx context.Context, content []byte) ([]byte, error) {
	c.decrypts++
	return c.ConfigCryptoProvider.Decrypt(ctx, content)
}

// An export decrypts each secret property once. A template export needs the value for its .env and a
// reference export needs it to see whether a reference is already stored, but neither needs both.
func TestAnExportDecryptsEachSecretPropertyOnce(t *testing.T) {
	rules := &declarativeresource.ResourceRules{DynamicPropertyFields: []string{"Properties"}}
	for name, style := range map[string]PlaceholderStyle{
		"template": TemplatePlaceholders, "reference": ValueReferences,
	} {
		t.Run(name, func(t *testing.T) {
			resource := &connectionWithProperties{
				Name:       "My Connection",
				Properties: newProperties(t, propertySpec{name: "apiKey", value: "the-key", isSecret: true}),
			}
			counter := &countingCrypto{ConfigCryptoProvider: testConfigCrypto}
			cmodels.SetConfigCryptoProvider(counter)
			t.Cleanup(func() { cmodels.SetConfigCryptoProvider(testConfigCrypto) })

			_, _, _, err := newParameterizer(templatingRules{}, style).
				ToParameterizedYAML(context.Background(), resource, "Connection", testResourceID,
					rules)

			require.NoError(t, err)
			assert.Equal(t, 1, counter.decrypts, "the secret property was decrypted more than once")
		})
	}
}

// A credential is free-form, so one can begin with a reference prefix by coincidence. A reference
// export must not take it for a reference and write it out: only a well-formed reference is kept.
func TestACredentialThatLooksLikeAReferenceIsNotExported(t *testing.T) {
	const credential = "sec:a1b2-c3d4e5" //nolint:gosec // a made-up credential, not a real one
	resource := &connectionWithProperties{
		Name:       "My Connection",
		Properties: newProperties(t, propertySpec{name: "apiKey", value: credential, isSecret: true}),
	}
	rules := &declarativeresource.ResourceRules{DynamicPropertyFields: []string{"Properties"}}

	doc, _, secrets, err := newParameterizer(templatingRules{}, ValueReferences).
		ToParameterizedYAML(context.Background(), resource, "Connection", testResourceID, rules)

	require.NoError(t, err)
	assert.NotContains(t, doc, credential, "a credential was written into the document")
	assert.Contains(t, doc, "sec:"+tv("CONNECTION", "API_KEY"))
	assert.True(t, secrets[tv("CONNECTION", "API_KEY")])
}

// Go randomizes map iteration, so map keys must be emitted in sorted order for a re-export of
// unchanged data to produce the same document. With 26 keys, an unsorted emission landing in
// sorted order by chance is practically impossible, so reverting the sort fails this test.
func TestToParameterizedYAML_SortsMapKeys(t *testing.T) {
	type withMap struct {
		Labels map[string]string `yaml:"labels"`
	}
	labels := make(map[string]string, 26)
	for letter := 'a'; letter <= 'z'; letter++ {
		labels[string(letter)+"-key"] = "value"
	}

	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders)
	export := func() string {
		result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(),
			&withMap{Labels: labels}, "Application", testResourceID, &declarativeresource.ResourceRules{})
		require.NoError(t, err)
		return result
	}

	first := export()
	var document yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(first), &document))
	require.Len(t, document.Content, 1)
	root := document.Content[0]
	require.Len(t, root.Content, 2)
	labelsNode := root.Content[1]

	keys := make([]string, 0, len(labelsNode.Content)/2)
	for i := 0; i < len(labelsNode.Content); i += 2 {
		keys = append(keys, labelsNode.Content[i].Value)
	}
	require.Len(t, keys, 26)
	assert.True(t, slices.IsSorted(keys), "map keys must be emitted in sorted order: %v", keys)

	for range 5 {
		assert.Equal(t, first, export(), "a re-export of unchanged data must be identical")
	}
}

type listOAuth struct {
	RedirectURIs []string `yaml:"redirectUris"`
}

type listConfig struct {
	OAuthConfig *listOAuth `yaml:"config"`
}

// listApp carries an address list, the shape array variables parameterize.
type listApp struct {
	Name              string       `yaml:"name"`
	InboundAuthConfig []listConfig `yaml:"inboundAuthConfig"`
}

var listRules = &declarativeresource.ResourceRules{
	ArrayVariables: []string{"InboundAuthConfig[].OAuthConfig.RedirectURIs"},
}

// A control plane writes a list as a list of one reference, so each gateway supplies its own
// addresses, however many it has. A data plane still writes a template that ranges over them.
func TestAListBecomesAReferenceToTheVariableHoldingIt(t *testing.T) {
	resource := func() *listApp {
		return &listApp{Name: "My App", InboundAuthConfig: []listConfig{{OAuthConfig: &listOAuth{
			RedirectURIs: []string{"https://one.test/cb", "https://two.test/cb"},
		}}}}
	}

	controlPlane, _, secrets, err := newParameterizer(templatingRules{}, ValueReferences).
		ToParameterizedYAML(context.Background(), resource(), "Application", testResourceID, listRules)
	require.NoError(t, err)
	dataPlane, _, _, err := newParameterizer(templatingRules{}, TemplatePlaceholders).
		ToParameterizedYAML(context.Background(), resource(), "Application", testResourceID, listRules)
	require.NoError(t, err)

	var exported listApp
	require.NoError(t, yaml.Unmarshal([]byte(controlPlane), &exported))
	assert.Equal(t, []string{"var:" + tv("APPLICATION", "REDIRECT_URIS")},
		exported.InboundAuthConfig[0].OAuthConfig.RedirectURIs)
	assert.NotContains(t, controlPlane, "one.test", "an address was exported rather than referenced")
	assert.Empty(t, secrets, "an address list was reported as a credential")

	assert.Contains(t, dataPlane, "{{- range ."+tv("APPLICATION", "REDIRECT_URIS")+"}}")
}

// A list that already holds a reference keeps it, so a resource written from an import exports the
// reference it was written with rather than one derived now.
func TestAListHoldingAReferenceKeepsIt(t *testing.T) {
	stored := "APPLICATION_OLD_NAME_REDIRECT_URIS"
	app := &listApp{Name: "Renamed", InboundAuthConfig: []listConfig{{OAuthConfig: &listOAuth{
		RedirectURIs: []string{valueref.VariableReference(stored)},
	}}}}

	doc, _, _, err := newParameterizer(templatingRules{}, ValueReferences).
		ToParameterizedYAML(context.Background(), app, "Application", testResourceID, listRules)
	require.NoError(t, err)

	assert.Contains(t, doc, "var:"+stored)
	assert.NotContains(t, doc, tv("APPLICATION", "REDIRECT_URIS"))
}

// A list holding a secret reference keeps it as a list holding a variable reference does: rewriting it
// would lose the secret, and refer to a variable the capture never fills, since it leaves the list out.
func TestAListHoldingASecretReferenceKeepsIt(t *testing.T) {
	app := &listApp{Name: "Sealed", InboundAuthConfig: []listConfig{{OAuthConfig: &listOAuth{
		RedirectURIs: []string{valueref.SecretReference(tv("APPLICATION", "REDIRECT_URI")),
			"https://kept.test/cb"},
	}}}}

	doc, _, _, err := newParameterizer(templatingRules{}, ValueReferences).
		ToParameterizedYAML(context.Background(), app, "Application", testResourceID, listRules)
	require.NoError(t, err)

	assert.Contains(t, doc, "sec:"+tv("APPLICATION", "REDIRECT_URI"))
	assert.Contains(t, doc, "https://kept.test/cb")
	assert.NotContains(t, doc, "var:"+tv("APPLICATION", "REDIRECT_URIS"))
}

// A list mixing a reference with literal items keeps both, so an import expands the reference beside
// the literal items rather than losing them.
func TestAListMixingAReferenceWithLiteralsKeepsThem(t *testing.T) {
	app := &listApp{Name: "Mixed", InboundAuthConfig: []listConfig{{OAuthConfig: &listOAuth{
		RedirectURIs: []string{valueref.VariableReference(tv("APPLICATION", "REDIRECT_URIS")),
			"https://kept.test/cb"},
	}}}}

	doc, _, _, err := newParameterizer(templatingRules{}, ValueReferences).
		ToParameterizedYAML(context.Background(), app, "Application", testResourceID, listRules)
	require.NoError(t, err)

	assert.Contains(t, doc, "var:"+tv("APPLICATION", "REDIRECT_URIS"))
	assert.Contains(t, doc, "https://kept.test/cb")
}

// An inline JWKS is JSON, which plain YAML reads as a mapping, so the certificate value must be
// exported quoted, or the import fails to decode the mapping into the string field.
func TestInlineJWKSCertificateIsExportedAsString(t *testing.T) {
	jwks := "{\n  \"keys\": [\n    {\n      \"kty\": \"EC\",\n" +
		"      \"x\": \"5PkEQvr9kLEhxsuZ6JRIZ5am9IIIx5c8AOlqHixi90I\",\n" +
		"      \"y\": \"wYwunkRd_IFq75vYP_xcmmXNaHi_AfeWQ1YlWmAk3tU\",\n" +
		"      \"crv\": \"P-256\",\n      \"kid\": \"k1\",\n      \"alg\": \"ES256\",\n      \"use\": \"sig\"\n" +
		"    }\n  ]\n}"
	type app struct {
		Name              string                                  `yaml:"name"`
		InboundAuthConfig []providers.InboundAuthConfigWithSecret `yaml:"inboundAuthConfig"`
	}
	in := app{Name: "My App", InboundAuthConfig: []providers.InboundAuthConfigWithSecret{{
		Type: providers.OAuthInboundAuthType,
		OAuthConfig: &providers.OAuthConfigWithSecret{
			ClientID:                "client-id",
			TokenEndpointAuthMethod: "private_key_jwt",
			Certificate:             &providers.Certificate{Type: providers.CertificateTypeJWKS, Value: jwks},
		},
	}}}
	rules := &declarativeresource.ResourceRules{Variables: []string{"InboundAuthConfig[].OAuthConfig.ClientID"}}

	for _, style := range []PlaceholderStyle{ValueReferences, TemplatePlaceholders} {
		doc, _, _, err := newParameterizer(templatingRules{}, style).
			ToParameterizedYAML(context.Background(), in, "Application", testResourceID, rules)
		require.NoError(t, err)
		doc = templateVariablePattern.ReplaceAllString(doc, "value")

		var out app
		require.NoError(t, yaml.Unmarshal([]byte(doc), &out), doc)
		require.Len(t, out.InboundAuthConfig, 1)
		require.NotNil(t, out.InboundAuthConfig[0].OAuthConfig.Certificate)
		assert.Equal(t, jwks, out.InboundAuthConfig[0].OAuthConfig.Certificate.Value)
	}
}

// testResourceID is the ID the parameterizer tests give the resource they export, and
// testResourceIDSegment is how a variable name spells it.
const (
	testResourceID        = "0198f3a1-7c2e-7b10-9a44-5d3e8f21c6b7"
	testResourceIDSegment = "0198F3A17C2E7B109A445D3E8F21C6B7"
)

// tv is the variable name an export gives a field of the resource these tests export: its type, the
// test ID and the field.
func tv(resourceType, field string) string {
	return resourceType + "__" + testResourceIDSegment + "__" + field
}

type testSharedDocument struct {
	ID              string                  `yaml:"id"`
	Identifier      string                  `yaml:"identifier"`
	Section         *testEmptySection       `yaml:"section,omitempty"`
	SharingPolicies []sharing.PolicyRequest `yaml:"sharingPolicies,omitempty"`
}

type testEmptySection struct {
	ExcludedIDs []string `yaml:"excludedIds,omitempty"`
}

// A policy stating allUnits and nothing else has to read back stating it: written as a bare key,
// the importer reads it as a policy that states no section and refuses it.
func TestToParameterizedYAML_KeepsAnEmptyAllUnits(t *testing.T) {
	doc := testSharedDocument{
		ID:              testResourceID,
		Identifier:      "https://api.example.com",
		SharingPolicies: []sharing.PolicyRequest{{ID: "policy-1", AllUnits: &sharing.AllUnitsRequest{}}},
	}

	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(), doc, "ResourceServer",
		testResourceID, &declarativeresource.ResourceRules{Variables: []string{"Identifier"}})
	require.NoError(t, err)

	assert.Contains(t, result, "    allUnits: {}\n")
	var read testSharedDocument
	require.NoError(t, yaml.Unmarshal([]byte(templateVariablePattern.ReplaceAllString(result, "value")), &read),
		result)
	require.Len(t, read.SharingPolicies, 1, result)
	assert.Equal(t, "policy-1", read.SharingPolicies[0].ID)
	assert.NotNil(t, read.SharingPolicies[0].AllUnits, result)
}

func TestToParameterizedYAML_KeepsAllUnitsExclusions(t *testing.T) {
	doc := testSharedDocument{
		ID:         testResourceID,
		Identifier: "https://api.example.com",
		SharingPolicies: []sharing.PolicyRequest{
			{ID: "policy-1", AllUnits: &sharing.AllUnitsRequest{ExcludedOUIDs: []string{"ou-1"}}}},
	}

	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(), doc, "ResourceServer",
		testResourceID, &declarativeresource.ResourceRules{Variables: []string{"Identifier"}})
	require.NoError(t, err)

	var read testSharedDocument
	require.NoError(t, yaml.Unmarshal([]byte(templateVariablePattern.ReplaceAllString(result, "value")), &read),
		result)
	require.Len(t, read.SharingPolicies, 1, result)
	require.NotNil(t, read.SharingPolicies[0].AllUnits, result)
	assert.Equal(t, []string{"ou-1"}, read.SharingPolicies[0].AllUnits.ExcludedOUIDs)
}

// Only a field tagged yamlfmt:"keepempty" writes an empty mapping as {}; any other is left as it was.
func TestToParameterizedYAML_LeavesAnUntaggedEmptyMappingBare(t *testing.T) {
	doc := testSharedDocument{ID: testResourceID, Identifier: "https://api.example.com", Section: &testEmptySection{}}

	parameterizer := newParameterizer(templatingRules{}, TemplatePlaceholders)
	result, _, _, err := parameterizer.ToParameterizedYAML(context.Background(), doc, "ResourceServer",
		testResourceID, &declarativeresource.ResourceRules{Variables: []string{"Identifier"}})
	require.NoError(t, err)

	assert.Contains(t, result, "\nsection:\n")
	assert.NotContains(t, result, "{}")
}
