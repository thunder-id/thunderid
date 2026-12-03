// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package users

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
)

// AttrMapperTestSuite groups the tests in attr_mapper_test.go.
type AttrMapperTestSuite struct {
	suite.Suite
}

// TestAttrMapperTestSuite runs AttrMapperTestSuite.
func TestAttrMapperTestSuite(t *testing.T) {
	suite.Run(t, new(AttrMapperTestSuite))
}

// --- mapToCoreAttrs ---

// TestMapToCoreAttrs_EmptyInput tests Map To Core Attrs for Empty Input.
func (suite *AttrMapperTestSuite) TestMapToCoreAttrs_EmptyInput() {
	t := suite.T()
	result := mapToCoreAttrs(nil)
	require.Nil(t, result)
}

// TestMapToCoreAttrs_InvalidJSON tests Map To Core Attrs for Invalid JSON.
func (suite *AttrMapperTestSuite) TestMapToCoreAttrs_InvalidJSON() {
	t := suite.T()
	result := mapToCoreAttrs(json.RawMessage(`not json`))
	require.Nil(t, result)
}

// TestMapToCoreAttrs_NoMatchingAttrs tests Map To Core Attrs for No Matching Attrs.
func (suite *AttrMapperTestSuite) TestMapToCoreAttrs_NoMatchingAttrs() {
	t := suite.T()
	result := mapToCoreAttrs(json.RawMessage(`{"foo":"bar"}`))
	require.Nil(t, result)
}

// TestMapToCoreAttrs_SimpleString tests Map To Core Attrs for Simple String.
func (suite *AttrMapperTestSuite) TestMapToCoreAttrs_SimpleString() {
	t := suite.T()
	result := mapToCoreAttrs(json.RawMessage(`{"username":"jdoe"}`))
	require.NotNil(t, result)
	require.JSONEq(t, `"jdoe"`, string(result["userName"]))
}

// TestMapToCoreAttrs_SimpleString_CaseInsensitiveCandidate tests Map To Core Attrs for Simple String Case
// Insensitive Candidate.
func (suite *AttrMapperTestSuite) TestMapToCoreAttrs_SimpleString_CaseInsensitiveCandidate() {
	t := suite.T()
	result := mapToCoreAttrs(json.RawMessage(`{"USERNAME":"jdoe"}`))
	require.NotNil(t, result)
	require.JSONEq(t, `"jdoe"`, string(result["userName"]))
}

// TestMapToCoreAttrs_SimpleString_EmptyValueSkipped tests Map To Core Attrs for Simple String Empty Value Skipped.
func (suite *AttrMapperTestSuite) TestMapToCoreAttrs_SimpleString_EmptyValueSkipped() {
	t := suite.T()
	result := mapToCoreAttrs(json.RawMessage(`{"username":""}`))
	require.Nil(t, result)
}

// TestMapToCoreAttrs_EmailPlainString tests Map To Core Attrs for Email Plain String.
func (suite *AttrMapperTestSuite) TestMapToCoreAttrs_EmailPlainString() {
	t := suite.T()
	result := mapToCoreAttrs(json.RawMessage(`{"email":"a@example.com"}`))
	require.NotNil(t, result)
	var emails []map[string]interface{}
	require.NoError(t, json.Unmarshal(result["emails"], &emails))
	require.Len(t, emails, 1)
	require.Equal(t, "a@example.com", emails[0]["value"])
	_, hasType := emails[0]["type"]
	require.False(t, hasType)
	require.Equal(t, true, emails[0]["primary"])
}

// TestMapToCoreAttrs_EmailArrayOfStrings tests Map To Core Attrs for Email Array Of Strings.
func (suite *AttrMapperTestSuite) TestMapToCoreAttrs_EmailArrayOfStrings() {
	t := suite.T()
	result := mapToCoreAttrs(json.RawMessage(`{"email":["a@example.com","b@example.com"]}`))
	var emails []map[string]interface{}
	require.NoError(t, json.Unmarshal(result["emails"], &emails))
	require.Len(t, emails, 2)
	require.Equal(t, true, emails[0]["primary"])
	require.Equal(t, false, emails[1]["primary"])
}

// TestMapToCoreAttrs_EmailArrayOfObjects tests Map To Core Attrs for Email Array Of Objects.
func (suite *AttrMapperTestSuite) TestMapToCoreAttrs_EmailArrayOfObjects() {
	t := suite.T()
	result := mapToCoreAttrs(json.RawMessage(`{"email":[{"value":"a@example.com","type":"home"}]}`))
	var emails []map[string]interface{}
	require.NoError(t, json.Unmarshal(result["emails"], &emails))
	require.Equal(t, "home", emails[0]["type"])
	require.Equal(t, true, emails[0]["primary"])
}

// TestMapToCoreAttrs_PhoneNumber tests Map To Core Attrs for Phone Number.
func (suite *AttrMapperTestSuite) TestMapToCoreAttrs_PhoneNumber() {
	t := suite.T()
	result := mapToCoreAttrs(json.RawMessage(`{"phone_number":"123456"}`))
	var phones []map[string]interface{}
	require.NoError(t, json.Unmarshal(result["phoneNumbers"], &phones))
	require.Equal(t, "123456", phones[0]["value"])
	_, hasType := phones[0]["type"]
	require.False(t, hasType)
}

// TestMapToCoreAttrs_Picture tests Map To Core Attrs for Picture.
func (suite *AttrMapperTestSuite) TestMapToCoreAttrs_Picture() {
	t := suite.T()
	result := mapToCoreAttrs(json.RawMessage(`{"picture":"http://x/y.png"}`))
	var photos []map[string]interface{}
	require.NoError(t, json.Unmarshal(result["photos"], &photos))
	_, hasType := photos[0]["type"]
	require.False(t, hasType)
}

// TestMapToCoreAttrs_NameSubAttrsMerged tests Map To Core Attrs for Name Sub Attrs Merged.
func (suite *AttrMapperTestSuite) TestMapToCoreAttrs_NameSubAttrsMerged() {
	t := suite.T()
	result := mapToCoreAttrs(json.RawMessage(`{
		"given_name":"John",
		"family_name":"Doe",
		"middle_name":"Q",
		"name":"John Q Doe"
	}`))
	require.NotNil(t, result)
	var name map[string]string
	require.NoError(t, json.Unmarshal(result["name"], &name))
	require.Equal(t, "John", name["givenName"])
	require.Equal(t, "Doe", name["familyName"])
	require.Equal(t, "Q", name["middleName"])
	require.Equal(t, "John Q Doe", name["formatted"])
}

// TestMapToCoreAttrs_AddressParts tests Map To Core Attrs for Address Parts.
func (suite *AttrMapperTestSuite) TestMapToCoreAttrs_AddressParts() {
	t := suite.T()
	result := mapToCoreAttrs(json.RawMessage(`{
		"street_address":"123 Main St",
		"locality":"Metropolis",
		"region":"NY",
		"postal_code":"10001",
		"country":"US"
	}`))
	var addrs []map[string]interface{}
	require.NoError(t, json.Unmarshal(result["addresses"], &addrs))
	require.Len(t, addrs, 1)
	require.Equal(t, "123 Main St", addrs[0]["streetAddress"])
	require.Equal(t, "Metropolis", addrs[0]["locality"])
	require.Equal(t, "NY", addrs[0]["region"])
	require.Equal(t, "10001", addrs[0]["postalCode"])
	require.Equal(t, "US", addrs[0]["country"])
	_, hasType := addrs[0]["type"]
	require.False(t, hasType)
	require.Equal(t, true, addrs[0]["primary"])
}

// TestMapToCoreAttrs_FormattedAddressAndPartsMerge guards against the
// kindMultiComplex "address" write and the kindMultiComplexPart merge both
// targeting result["addresses"]: when a usertype declares both a formatted
// "address" attribute and discrete street_address/locality/etc attributes,
// neither source should silently clobber the other.
// TestMapToCoreAttrs_FormattedAddressAndPartsMerge tests Map To Core Attrs for Formatted Address And Parts Merge.
func (suite *AttrMapperTestSuite) TestMapToCoreAttrs_FormattedAddressAndPartsMerge() {
	t := suite.T()
	result := mapToCoreAttrs(json.RawMessage(`{
		"address":"123 Main St, Metropolis, NY 10001, US",
		"street_address":"123 Main St",
		"locality":"Metropolis",
		"country":"US"
	}`))
	var addrs []map[string]interface{}
	require.NoError(t, json.Unmarshal(result["addresses"], &addrs))
	require.Len(t, addrs, 1)
	require.Equal(t, "123 Main St, Metropolis, NY 10001, US", addrs[0]["formatted"],
		"formatted address must survive alongside the discrete address parts")
	require.Equal(t, "123 Main St", addrs[0]["streetAddress"])
	require.Equal(t, "Metropolis", addrs[0]["locality"])
	require.Equal(t, "US", addrs[0]["country"])
}

// TestMapToCoreAttrs_PartialAddress tests Map To Core Attrs for Partial Address.
func (suite *AttrMapperTestSuite) TestMapToCoreAttrs_PartialAddress() {
	t := suite.T()
	result := mapToCoreAttrs(json.RawMessage(`{"country":"US"}`))
	var addrs []map[string]interface{}
	require.NoError(t, json.Unmarshal(result["addresses"], &addrs))
	require.Len(t, addrs, 1)
	require.Equal(t, "US", addrs[0]["country"])
	_, hasStreet := addrs[0]["streetAddress"]
	require.False(t, hasStreet)
}

// TestMapToCoreAttrs_AllSimpleFields tests Map To Core Attrs for All Simple Fields.
func (suite *AttrMapperTestSuite) TestMapToCoreAttrs_AllSimpleFields() {
	t := suite.T()
	result := mapToCoreAttrs(json.RawMessage(`{
		"title":"Engineer",
		"nickname":"Johnny",
		"locale":"en-US",
		"preferred_language":"en",
		"zoneinfo":"UTC",
		"profile":"http://profile",
		"display_name":"John"
	}`))
	require.JSONEq(t, `"Engineer"`, string(result["title"]))
	require.JSONEq(t, `"Johnny"`, string(result["nickName"]))
	require.JSONEq(t, `"en-US"`, string(result["locale"]))
	require.JSONEq(t, `"en"`, string(result["preferredLanguage"]))
	require.JSONEq(t, `"UTC"`, string(result["timezone"]))
	require.JSONEq(t, `"http://profile"`, string(result["profileUrl"]))
	require.JSONEq(t, `"John"`, string(result["displayName"]))
}

// --- reverseMapCoreAttrsForSchema ---

// TestReverseMapCoreAttrsForSchema_EmptyCoreAttrs tests Reverse Map Core Attrs For Schema for Empty Core Attrs.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_EmptyCoreAttrs() {
	t := suite.T()
	result, _, err := reverseMapCoreAttrsForSchema(nil, json.RawMessage(`{}`))
	require.NoError(t, err)
	require.Nil(t, result)
}

// TestReverseMapCoreAttrsForSchema_EmptySchema tests Reverse Map Core Attrs For Schema for Empty Schema.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_EmptySchema() {
	t := suite.T()
	coreAttrs := map[string]json.RawMessage{"userName": json.RawMessage(`"jdoe"`)}
	result, undeclared, err := reverseMapCoreAttrsForSchema(coreAttrs, nil)
	require.NoError(t, err)
	require.Nil(t, result)
	require.Equal(t, []string{"userName"}, undeclared)
}

// TestReverseMapCoreAttrsForSchema_NoProperties tests Reverse Map Core Attrs For Schema for a schema with no
// properties.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_NoProperties() {
	t := suite.T()
	coreAttrs := map[string]json.RawMessage{"userName": json.RawMessage(`"jdoe"`)}
	result, undeclared, err := reverseMapCoreAttrsForSchema(coreAttrs, json.RawMessage(`{}`))
	require.NoError(t, err)
	require.Nil(t, result)
	require.Equal(t, []string{"userName"}, undeclared)
}

// TestReverseMapCoreAttrsForSchema_InvalidSchemaJSON tests Reverse Map Core Attrs For Schema for Invalid Schema JSON.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_InvalidSchemaJSON() {
	t := suite.T()
	coreAttrs := map[string]json.RawMessage{"userName": json.RawMessage(`"jdoe"`)}
	result, _, err := reverseMapCoreAttrsForSchema(coreAttrs, json.RawMessage(`not json`))
	require.Error(t, err)
	require.Nil(t, result)
}

// TestReverseMapCoreAttrsForSchema_SimpleString tests Reverse Map Core Attrs For Schema for Simple String.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_SimpleString() {
	t := suite.T()
	schema := json.RawMessage(`{"username":{"type":"string"}}`)
	coreAttrs := map[string]json.RawMessage{"userName": json.RawMessage(`"jdoe"`)}
	result, _, err := reverseMapCoreAttrsForSchema(coreAttrs, schema)
	require.NoError(t, err)
	require.JSONEq(t, `"jdoe"`, string(result["username"]))
}

// TestReverseMapCoreAttrsForSchema_CaseInsensitivePropName tests Reverse Map Core Attrs For Schema for Case
// Insensitive Prop Name.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_CaseInsensitivePropName() {
	t := suite.T()
	schema := json.RawMessage(`{"UserName":{"type":"string"}}`)
	coreAttrs := map[string]json.RawMessage{"userName": json.RawMessage(`"jdoe"`)}
	result, _, err := reverseMapCoreAttrsForSchema(coreAttrs, schema)
	require.NoError(t, err)
	require.JSONEq(t, `"jdoe"`, string(result["UserName"]))
}

// TestReverseMapCoreAttrsForSchema_NoMatchingSchemaProp tests Reverse Map Core Attrs For Schema for No
// Matching Schema Prop.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_NoMatchingSchemaProp() {
	t := suite.T()
	schema := json.RawMessage(`{"foo":{"type":"string"}}`)
	coreAttrs := map[string]json.RawMessage{"userName": json.RawMessage(`"jdoe"`)}
	result, undeclared, err := reverseMapCoreAttrsForSchema(coreAttrs, schema)
	require.NoError(t, err)
	require.Nil(t, result)
	require.Equal(t, []string{"userName"}, undeclared)
}

// TestReverseMapCoreAttrsForSchema_MappedRuleWithoutSchemaProp tests that a core attribute with a rule but no
// matching schema property is reported as undeclared while the other attributes still map.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_MappedRuleWithoutSchemaProp() {
	t := suite.T()
	schema := json.RawMessage(`{"username":{"type":"string"}}`)
	coreAttrs := map[string]json.RawMessage{
		"userName": json.RawMessage(`"jdoe"`),
		"title":    json.RawMessage(`"Engineer"`),
	}
	result, undeclared, err := reverseMapCoreAttrsForSchema(coreAttrs, schema)
	require.NoError(t, err)
	require.JSONEq(t, `"jdoe"`, string(result["username"]))
	require.Equal(t, []string{"title"}, undeclared)
}

// TestReverseMapCoreAttrsForSchema_SubAttrWithoutSchemaProp tests that a complex core attribute none of whose
// sub-attributes has a schema property is reported as undeclared.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_SubAttrWithoutSchemaProp() {
	t := suite.T()
	schema := json.RawMessage(`{"username":{"type":"string"}}`)
	coreAttrs := map[string]json.RawMessage{
		"name": json.RawMessage(`{"givenName":"John","familyName":"Doe"}`),
	}
	result, undeclared, err := reverseMapCoreAttrsForSchema(coreAttrs, schema)
	require.NoError(t, err)
	require.Nil(t, result)
	require.Equal(t, []string{"name"}, undeclared)
}

// TestReverseMapCoreAttrsForSchema_SubAttrPartiallyMapped tests that a complex core attribute with at least one
// mapped sub-attribute is not reported as undeclared.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_SubAttrPartiallyMapped() {
	t := suite.T()
	schema := json.RawMessage(`{"given_name":{"type":"string"}}`)
	coreAttrs := map[string]json.RawMessage{
		"name": json.RawMessage(`{"givenName":"John","familyName":"Doe"}`),
	}
	result, undeclared, err := reverseMapCoreAttrsForSchema(coreAttrs, schema)
	require.NoError(t, err)
	require.JSONEq(t, `"John"`, string(result["given_name"]))
	require.Empty(t, undeclared)
}

// TestReverseMapCoreAttrsForSchema_UnrecognizedField tests Reverse Map Core Attrs For Schema for Unrecognized Field.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_UnrecognizedField() {
	t := suite.T()
	schema := json.RawMessage(`{"username":{"type":"string"}}`)
	coreAttrs := map[string]json.RawMessage{"active": json.RawMessage(`false`)}
	result, undeclared, err := reverseMapCoreAttrsForSchema(coreAttrs, schema)
	require.NoError(t, err)
	require.Nil(t, result)
	require.Equal(t, []string{"active"}, undeclared)
}

// TestReverseMapCoreAttrsForSchema_MixedRecognizedAndUnrecognized tests Reverse Map Core Attrs For Schema for
// Mixed Recognized And Unrecognized.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_MixedRecognizedAndUnrecognized() {
	t := suite.T()
	schema := json.RawMessage(`{"username":{"type":"string"}}`)
	coreAttrs := map[string]json.RawMessage{
		"userName": json.RawMessage(`"jdoe"`),
		"active":   json.RawMessage(`false`),
	}
	result, undeclared, err := reverseMapCoreAttrsForSchema(coreAttrs, schema)
	require.NoError(t, err)
	require.JSONEq(t, `"jdoe"`, string(result["username"]))
	require.Equal(t, []string{"active"}, undeclared)
}

// TestReverseMapCoreAttrsForSchema_MultiComplex_ArrayType tests Reverse Map Core Attrs For Schema for Multi
// Complex Array Type.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_MultiComplex_ArrayType() {
	t := suite.T()
	schema := json.RawMessage(`{"email":{"type":"array","items":{"type":"string"}}}`)
	coreAttrs := map[string]json.RawMessage{
		"emails": json.RawMessage(`[{"value":"a@example.com","type":"work","primary":true}]`),
	}
	result, _, err := reverseMapCoreAttrsForSchema(coreAttrs, schema)
	require.NoError(t, err)
	var got []string
	require.NoError(t, json.Unmarshal(result["email"], &got))
	require.Equal(t, []string{"a@example.com"}, got)
}

// TestReverseMapCoreAttrsForSchema_MultiComplex_StringType tests Reverse Map Core Attrs For Schema for Multi
// Complex String Type.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_MultiComplex_StringType() {
	t := suite.T()
	schema := json.RawMessage(`{"email":{"type":"string"}}`)
	coreAttrs := map[string]json.RawMessage{
		"emails": json.RawMessage(`[{"value":"a@example.com","type":"work","primary":true}]`),
	}
	result, _, err := reverseMapCoreAttrsForSchema(coreAttrs, schema)
	require.NoError(t, err)
	require.JSONEq(t, `"a@example.com"`, string(result["email"]))
}

// TestReverseMapCoreAttrsForSchema_MultiComplex_ArrayOfObjects_AllEntriesPreserved tests Reverse Map Core
// Attrs For Schema for Multi Complex Array Of Objects All Entries Preserved.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_MultiComplex_ArrayOfObjects_AllEntriesPreserved() {
	t := suite.T()
	schema := json.RawMessage(`{
		"email":{"type":"array","items":{"type":"object","properties":{
			"value":{"type":"string"},"type":{"type":"string"},"primary":{"type":"boolean"}
		}}}
	}`)
	coreAttrs := map[string]json.RawMessage{
		"emails": json.RawMessage(`[
			{"value":"a.work@example.com","type":"work","primary":true},
			{"value":"a.home@example.com","type":"home","primary":false}
		]`),
	}
	result, _, err := reverseMapCoreAttrsForSchema(coreAttrs, schema)
	require.NoError(t, err)
	var got []map[string]interface{}
	require.NoError(t, json.Unmarshal(result["email"], &got))
	require.Len(t, got, 2)
	require.Equal(t, "a.work@example.com", got[0]["value"])
	require.Equal(t, "work", got[0]["type"])
	require.Equal(t, true, got[0]["primary"])
	require.Equal(t, "a.home@example.com", got[1]["value"])
	require.Equal(t, "home", got[1]["type"])
	require.Equal(t, false, got[1]["primary"])
}

// TestReverseMapCoreAttrsForSchema_MultiComplex_SingleObject tests Reverse Map Core Attrs For Schema for
// Multi Complex Single Object.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_MultiComplex_SingleObject() {
	t := suite.T()
	schema := json.RawMessage(`{
		"email":{"type":"object","properties":{
			"value":{"type":"string"},"type":{"type":"string"},"primary":{"type":"boolean"}
		}}
	}`)
	coreAttrs := map[string]json.RawMessage{
		"emails": json.RawMessage(`[{"value":"a.work@example.com","type":"work","primary":true}]`),
	}
	result, _, err := reverseMapCoreAttrsForSchema(coreAttrs, schema)
	require.NoError(t, err)
	var got map[string]interface{}
	require.NoError(t, json.Unmarshal(result["email"], &got))
	require.Equal(t, "a.work@example.com", got["value"])
	require.Equal(t, "work", got["type"])
	require.Equal(t, true, got["primary"])
}

// TestReverseMapCoreAttrsForSchema_MultiComplex_SingleObject_TakesFirstEntry tests Reverse Map Core Attrs For
// Schema for Multi Complex Single Object Takes First Entry.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_MultiComplex_SingleObject_TakesFirstEntry() {
	t := suite.T()
	schema := json.RawMessage(`{
		"email":{"type":"object","properties":{
			"value":{"type":"string"},"type":{"type":"string"},"primary":{"type":"boolean"}
		}}
	}`)
	coreAttrs := map[string]json.RawMessage{
		"emails": json.RawMessage(`[
			{"value":"a.work@example.com","type":"work","primary":true},
			{"value":"a.home@example.com","type":"home","primary":false}
		]`),
	}
	result, _, err := reverseMapCoreAttrsForSchema(coreAttrs, schema)
	require.NoError(t, err)
	var got map[string]interface{}
	require.NoError(t, json.Unmarshal(result["email"], &got))
	require.Equal(t, "a.work@example.com", got["value"])
}

// TestReverseMapCoreAttrsForSchema_MultiComplex_ArrayOfStrings_AllEntriesPreserved tests Reverse Map Core
// Attrs For Schema for Multi Complex Array Of Strings All Entries Preserved.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_MultiComplex_ArrayOfStrings_AllEntriesPreserved() {
	t := suite.T()
	schema := json.RawMessage(`{"email":{"type":"array","items":{"type":"string"}}}`)
	coreAttrs := map[string]json.RawMessage{
		"emails": json.RawMessage(`[
			{"value":"a.work@example.com","type":"work","primary":true},
			{"value":"a.home@example.com","type":"home","primary":false}
		]`),
	}
	result, _, err := reverseMapCoreAttrsForSchema(coreAttrs, schema)
	require.NoError(t, err)
	var got []string
	require.NoError(t, json.Unmarshal(result["email"], &got))
	require.Equal(t, []string{"a.work@example.com", "a.home@example.com"}, got)
}

// TestReverseMapCoreAttrsForSchema_SubAttr tests Reverse Map Core Attrs For Schema for Sub Attr.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_SubAttr() {
	t := suite.T()
	schema := json.RawMessage(`{"given_name":{"type":"string"}}`)
	coreAttrs := map[string]json.RawMessage{
		"name": json.RawMessage(`{"givenName":"John","familyName":"Doe"}`),
	}
	result, _, err := reverseMapCoreAttrsForSchema(coreAttrs, schema)
	require.NoError(t, err)
	require.JSONEq(t, `"John"`, string(result["given_name"]))
}

// TestReverseMapCoreAttrsForSchema_SubAttr_MissingKey tests Reverse Map Core Attrs For Schema for Sub Attr Missing Key.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_SubAttr_MissingKey() {
	t := suite.T()
	schema := json.RawMessage(`{"given_name":{"type":"string"}}`)
	coreAttrs := map[string]json.RawMessage{
		"name": json.RawMessage(`{"familyName":"Doe"}`),
	}
	result, _, err := reverseMapCoreAttrsForSchema(coreAttrs, schema)
	require.NoError(t, err)
	require.Nil(t, result)
}

// TestReverseMapCoreAttrsForSchema_AddrPart tests Reverse Map Core Attrs For Schema for Addr Part.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_AddrPart() {
	t := suite.T()
	schema := json.RawMessage(`{"country":{"type":"string"}}`)
	coreAttrs := map[string]json.RawMessage{
		"addresses": json.RawMessage(`[{"country":"US","type":"work","primary":true}]`),
	}
	result, _, err := reverseMapCoreAttrsForSchema(coreAttrs, schema)
	require.NoError(t, err)
	require.JSONEq(t, `"US"`, string(result["country"]))
}

// TestMapToCoreAttrs_AddressObject tests Map To Core Attrs for Address Object.
func (suite *AttrMapperTestSuite) TestMapToCoreAttrs_AddressObject() {
	t := suite.T()
	result := mapToCoreAttrs(json.RawMessage(`{"address":{
		"street_address":"456 Tech Park","locality":"Colombo","postal_code":"00100"
	}}`))
	require.NotNil(t, result)
	var addrs []map[string]interface{}
	require.NoError(t, json.Unmarshal(result["addresses"], &addrs))
	require.Len(t, addrs, 1)
	require.Equal(t, "456 Tech Park", addrs[0]["streetAddress"])
	require.Equal(t, "Colombo", addrs[0]["locality"])
	require.Equal(t, "00100", addrs[0]["postalCode"])
	_, hasType := addrs[0]["type"]
	require.False(t, hasType)
	require.Equal(t, true, addrs[0]["primary"])
}

// TestMapToCoreAttrs_AddressObject_UnrecognizedSubAttrsDropped tests Map To Core Attrs for Address Object
// Unrecognized Sub Attrs Dropped.
func (suite *AttrMapperTestSuite) TestMapToCoreAttrs_AddressObject_UnrecognizedSubAttrsDropped() {
	t := suite.T()
	result := mapToCoreAttrs(json.RawMessage(`{"address":{"unknown_field":"456 Tech Park"}}`))
	require.Nil(t, result["addresses"])
}

// TestMapToCoreAttrs_AddressArray_AllEntriesMetaOnly_NoAddresses tests Map To Core Attrs for Address Array
// All Entries Meta Only No Addresses.
func (suite *AttrMapperTestSuite) TestMapToCoreAttrs_AddressArray_AllEntriesMetaOnly_NoAddresses() {
	t := suite.T()
	result := mapToCoreAttrs(json.RawMessage(`{"address":[{"type":"work"}]}`))
	require.Nil(t, result)
}

// TestReverseMapCoreAttrsForSchema_AddrPart_EmptyArray tests Reverse Map Core Attrs For Schema for Addr Part
// Empty Array.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_AddrPart_EmptyArray() {
	t := suite.T()
	schema := json.RawMessage(`{"country":{"type":"string"}}`)
	coreAttrs := map[string]json.RawMessage{
		"addresses": json.RawMessage(`[]`),
	}
	result, _, err := reverseMapCoreAttrsForSchema(coreAttrs, schema)
	require.NoError(t, err)
	require.Nil(t, result)
}

// TestReverseMapCoreAttrsForSchema_AddressObject tests Reverse Map Core Attrs For Schema for Address Object.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_AddressObject() {
	t := suite.T()
	schema := json.RawMessage(`{
		"address":{"type":"object","properties":{
			"street_address":{"type":"string"},"locality":{"type":"string"},"postal_code":{"type":"string"}
		}}
	}`)
	coreAttrs := map[string]json.RawMessage{
		"addresses": json.RawMessage(`[{
			"streetAddress":"456 Tech Park","locality":"Colombo","postalCode":"00100",
			"type":"work","primary":true
		}]`),
	}
	result, _, err := reverseMapCoreAttrsForSchema(coreAttrs, schema)
	require.NoError(t, err)
	var got map[string]interface{}
	require.NoError(t, json.Unmarshal(result["address"], &got))
	require.Equal(t, "456 Tech Park", got["street_address"])
	require.Equal(t, "Colombo", got["locality"])
	require.Equal(t, "00100", got["postal_code"])
}

// TestReverseMapCoreAttrsForSchema_AddressArrayOfObjects tests Reverse Map Core Attrs For Schema for Address
// Array Of Objects.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_AddressArrayOfObjects() {
	t := suite.T()
	schema := json.RawMessage(`{
		"address":{"type":"array","items":{"type":"object"}}
	}`)
	coreAttrs := map[string]json.RawMessage{
		"addresses": json.RawMessage(`[{"street":"456 Tech Park","city":"Colombo","type":"work","primary":true}]`),
	}
	result, _, err := reverseMapCoreAttrsForSchema(coreAttrs, schema)
	require.NoError(t, err)
	var got []map[string]interface{}
	require.NoError(t, json.Unmarshal(result["address"], &got))
	require.Len(t, got, 1)
	require.Equal(t, "456 Tech Park", got[0]["street"])
	require.Equal(t, "Colombo", got[0]["city"])
}

// --- findCandidateValue ---

// TestFindCandidateValue_Found tests Find Candidate Value for Found.
func (suite *AttrMapperTestSuite) TestFindCandidateValue_Found() {
	t := suite.T()
	m := map[string]json.RawMessage{"UserName": json.RawMessage(`"jdoe"`)}
	v := findCandidateValue(m, "username")
	require.Equal(t, json.RawMessage(`"jdoe"`), v)
}

// TestFindCandidateValue_NotFound tests Find Candidate Value for Not Found.
func (suite *AttrMapperTestSuite) TestFindCandidateValue_NotFound() {
	t := suite.T()
	m := map[string]json.RawMessage{"foo": json.RawMessage(`"bar"`)}
	v := findCandidateValue(m, "username")
	require.Nil(t, v)
}

// --- extractStringValue ---

// TestExtractStringValue_Empty tests Extract String Value for Empty.
func (suite *AttrMapperTestSuite) TestExtractStringValue_Empty() {
	t := suite.T()
	require.Equal(t, "", extractStringValue(nil, ""))
}

// TestExtractStringValue_PlainString tests Extract String Value for Plain String.
func (suite *AttrMapperTestSuite) TestExtractStringValue_PlainString() {
	t := suite.T()
	require.Equal(t, "jdoe", extractStringValue(json.RawMessage(`"jdoe"`), ""))
}

// TestExtractStringValue_ObjectWithTargetKey tests Extract String Value for Object With Target Key.
func (suite *AttrMapperTestSuite) TestExtractStringValue_ObjectWithTargetKey() {
	t := suite.T()
	require.Equal(t, "a@example.com", extractStringValue(json.RawMessage(`{"value":"a@example.com"}`), ""))
}

// TestExtractStringValue_ObjectWithCustomTargetKey tests Extract String Value for Object With Custom Target Key.
func (suite *AttrMapperTestSuite) TestExtractStringValue_ObjectWithCustomTargetKey() {
	t := suite.T()
	require.Equal(t, "x", extractStringValue(json.RawMessage(`{"custom":"x"}`), "custom"))
}

// TestExtractStringValue_ObjectFallbackToValue tests Extract String Value for Object Fallback To Value.
func (suite *AttrMapperTestSuite) TestExtractStringValue_ObjectFallbackToValue() {
	t := suite.T()
	require.Equal(t, "y", extractStringValue(json.RawMessage(`{"value":"y"}`), "custom"))
}

// TestExtractStringValue_ArrayRecursesFirstElem tests Extract String Value for Array Recurses First Elem.
func (suite *AttrMapperTestSuite) TestExtractStringValue_ArrayRecursesFirstElem() {
	t := suite.T()
	require.Equal(t, "first", extractStringValue(json.RawMessage(`["first","second"]`), ""))
}

// TestExtractStringValue_NoMatch tests Extract String Value for No Match.
func (suite *AttrMapperTestSuite) TestExtractStringValue_NoMatch() {
	t := suite.T()
	require.Equal(t, "", extractStringValue(json.RawMessage(`{"other":"x"}`), ""))
}

// TestExtractStringValue_EmptyArray tests Extract String Value for Empty Array.
func (suite *AttrMapperTestSuite) TestExtractStringValue_EmptyArray() {
	t := suite.T()
	require.Equal(t, "", extractStringValue(json.RawMessage(`[]`), ""))
}

// --- normalizeToMultiComplex ---

// TestNormalizeToMultiComplex_Empty tests Normalize To Multi Complex for Empty.
func (suite *AttrMapperTestSuite) TestNormalizeToMultiComplex_Empty() {
	t := suite.T()
	require.Nil(t, normalizeToMultiComplex(nil, "value"))
}

// TestNormalizeToMultiComplex_PlainString tests Normalize To Multi Complex for Plain String.
func (suite *AttrMapperTestSuite) TestNormalizeToMultiComplex_PlainString() {
	t := suite.T()
	out := normalizeToMultiComplex(json.RawMessage(`"a@example.com"`), "value")
	require.Len(t, out, 1)
	require.Equal(t, "a@example.com", out[0]["value"])
	_, hasType := out[0]["type"]
	require.False(t, hasType)
	require.Equal(t, true, out[0]["primary"])
}

// TestNormalizeToMultiComplex_EmptyValueKeyDefaultsToValue tests Normalize To Multi Complex for Empty Value
// Key Defaults To Value.
func (suite *AttrMapperTestSuite) TestNormalizeToMultiComplex_EmptyValueKeyDefaultsToValue() {
	t := suite.T()
	out := normalizeToMultiComplex(json.RawMessage(`"a@example.com"`), "")
	require.Equal(t, "a@example.com", out[0]["value"])
}

// TestNormalizeToMultiComplex_ArrayOfStrings tests Normalize To Multi Complex for Array Of Strings.
func (suite *AttrMapperTestSuite) TestNormalizeToMultiComplex_ArrayOfStrings() {
	t := suite.T()
	out := normalizeToMultiComplex(json.RawMessage(`["a","b"]`), "value")
	require.Len(t, out, 2)
	require.Equal(t, true, out[0]["primary"])
	require.Equal(t, false, out[1]["primary"])
}

// TestNormalizeToMultiComplex_ArrayOfObjects_NoTypeWhenMissing tests Normalize To Multi Complex for Array Of
// Objects No Type When Missing.
func (suite *AttrMapperTestSuite) TestNormalizeToMultiComplex_ArrayOfObjects_NoTypeWhenMissing() {
	t := suite.T()
	out := normalizeToMultiComplex(json.RawMessage(`[{"value":"a"}]`), "value")
	_, hasType := out[0]["type"]
	require.False(t, hasType)
	require.Equal(t, true, out[0]["primary"])
}

// TestNormalizeToMultiComplex_ArrayOfObjects_ExplicitType tests Normalize To Multi Complex for Array Of
// Objects Explicit Type.
func (suite *AttrMapperTestSuite) TestNormalizeToMultiComplex_ArrayOfObjects_ExplicitType() {
	t := suite.T()
	out := normalizeToMultiComplex(json.RawMessage(`[{"value":"a","type":"home"}]`), "value")
	require.Equal(t, "home", out[0]["type"])
}

// TestNormalizeToMultiComplex_ArrayOfObjects_SkipsMissingValue tests Normalize To Multi Complex for Array Of
// Objects Skips Missing Value.
func (suite *AttrMapperTestSuite) TestNormalizeToMultiComplex_ArrayOfObjects_SkipsMissingValue() {
	t := suite.T()
	out := normalizeToMultiComplex(json.RawMessage(`[{"type":"home"},{"value":"a"}]`), "value")
	require.Len(t, out, 1)
	require.Equal(t, "a", out[0]["value"])
}

// TestNormalizeToMultiComplex_ArrayOfObjects_PreservesExistingPrimary tests Normalize To Multi Complex for
// Array Of Objects Preserves Existing Primary.
func (suite *AttrMapperTestSuite) TestNormalizeToMultiComplex_ArrayOfObjects_PreservesExistingPrimary() {
	t := suite.T()
	out := normalizeToMultiComplex(
		json.RawMessage(`[{"value":"a","primary":false},{"value":"b","primary":true}]`), "value",
	)
	require.Equal(t, false, out[0]["primary"])
	require.Equal(t, true, out[1]["primary"])
}

// TestNormalizeToMultiComplex_SingleObject tests Normalize To Multi Complex for Single Object.
func (suite *AttrMapperTestSuite) TestNormalizeToMultiComplex_SingleObject() {
	t := suite.T()
	out := normalizeToMultiComplex(json.RawMessage(`{"value":"a"}`), "value")
	require.Len(t, out, 1)
	require.Equal(t, true, out[0]["primary"])
	_, hasType := out[0]["type"]
	require.False(t, hasType)
}

// TestNormalizeToMultiComplex_SingleObject_MissingValue tests Normalize To Multi Complex for Single Object
// Missing Value.
func (suite *AttrMapperTestSuite) TestNormalizeToMultiComplex_SingleObject_MissingValue() {
	t := suite.T()
	out := normalizeToMultiComplex(json.RawMessage(`{"type":"home"}`), "value")
	require.Nil(t, out)
}

// TestNormalizeToMultiComplex_SingleObject_Empty tests Normalize To Multi Complex for Single Object Empty.
func (suite *AttrMapperTestSuite) TestNormalizeToMultiComplex_SingleObject_Empty() {
	t := suite.T()
	require.Nil(t, normalizeToMultiComplex(json.RawMessage(`{}`), "value"))
}

// TestNormalizeToMultiComplex_ArrayOfObjects_SkipsEmptyObject tests Normalize To Multi Complex for Array Of
// Objects Skips Empty Object.
func (suite *AttrMapperTestSuite) TestNormalizeToMultiComplex_ArrayOfObjects_SkipsEmptyObject() {
	t := suite.T()
	out := normalizeToMultiComplex(json.RawMessage(`[{},{"value":"a"}]`), "value")
	require.Len(t, out, 1)
	require.Equal(t, "a", out[0]["value"])
}

// TestNormalizeToMultiComplex_ArrayOfObjects_CustomValueKeyFallback tests Normalize To Multi Complex for
// Array Of Objects Custom Value Key Fallback.
func (suite *AttrMapperTestSuite) TestNormalizeToMultiComplex_ArrayOfObjects_CustomValueKeyFallback() {
	t := suite.T()
	out := normalizeToMultiComplex(json.RawMessage(`[{"value":"a"}]`), "custom")
	require.Len(t, out, 1)
	require.Equal(t, "a", out[0]["custom"])
}

// TestNormalizeToMultiComplex_SingleObject_CustomValueKeyFallback tests Normalize To Multi Complex for Single
// Object Custom Value Key Fallback.
func (suite *AttrMapperTestSuite) TestNormalizeToMultiComplex_SingleObject_CustomValueKeyFallback() {
	t := suite.T()
	out := normalizeToMultiComplex(json.RawMessage(`{"value":"a"}`), "custom")
	require.Len(t, out, 1)
	require.Equal(t, "a", out[0]["custom"])
}

// TestNormalizeToMultiComplex_UnmatchedShape tests Normalize To Multi Complex for Unmatched Shape.
func (suite *AttrMapperTestSuite) TestNormalizeToMultiComplex_UnmatchedShape() {
	t := suite.T()
	require.Nil(t, normalizeToMultiComplex(json.RawMessage(`42`), "value"))
	require.Nil(t, normalizeToMultiComplex(json.RawMessage(`true`), "value"))
}

// --- hasPrimary ---

// TestHasPrimary_True tests Has Primary for True.
func (suite *AttrMapperTestSuite) TestHasPrimary_True() {
	t := suite.T()
	arr := []map[string]interface{}{{"primary": true}}
	require.True(t, hasPrimary(arr))
}

// TestHasPrimary_False tests Has Primary for False.
func (suite *AttrMapperTestSuite) TestHasPrimary_False() {
	t := suite.T()
	arr := []map[string]interface{}{{"primary": false}}
	require.False(t, hasPrimary(arr))
}

// TestHasPrimary_Missing tests Has Primary for Missing.
func (suite *AttrMapperTestSuite) TestHasPrimary_Missing() {
	t := suite.T()
	arr := []map[string]interface{}{{}}
	require.False(t, hasPrimary(arr))
}

// --- translateSCIMFilterAttr ---

// TestTranslateSCIMFilterAttr tests Translate SCIM Filter Attr.
func (suite *AttrMapperTestSuite) TestTranslateSCIMFilterAttr() {
	t := suite.T()
	tests := []struct {
		name string
		attr string
		want string
	}{
		{"simple string", "userName", "username"},
		{"sub-attribute", "name.givenName", "given_name"},
		{"multi-valued bare key", "emails", "email"},
		{"multi-valued value sub-key", "emails.value", "email"},
		{"address sub-attribute", "addresses.streetAddress", "street_address"},
		{"case insensitive", "USERNAME", "username"},
		{"unmapped passthrough", "active", "active"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, translateSCIMFilterAttr(tt.attr))
		})
	}
}

// --- isUnsupportedSCIMFilterAttr ---

// TestIsUnsupportedSCIMFilterAttr tests Is Unsupported SCIM Filter Attr.
func (suite *AttrMapperTestSuite) TestIsUnsupportedSCIMFilterAttr() {
	t := suite.T()
	tests := []struct {
		name string
		attr string
		want bool
	}{
		{"emails type sub-key", "emails.type", true},
		{"phoneNumbers type sub-key", "phoneNumbers.type", true},
		{"photos type sub-key", "photos.type", true},
		{"emails primary sub-key", "emails.primary", true},
		{"phoneNumbers primary sub-key", "phoneNumbers.primary", true},
		{"photos primary sub-key", "photos.primary", true},
		{"case insensitive type", "EMAILS.TYPE", true},
		{"case insensitive primary", "EMAILS.PRIMARY", true},
		{"active unsupported", "active", true},
		{"externalId unsupported", "externalId", true},
		{"userType unsupported", "userType", true},
		{"case insensitive active", "ACTIVE", true},
		{"emails value sub-key is supported", "emails.value", false},
		{"emails bare key is supported", "emails", false},
		{"unrelated attribute", "userName", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, isUnsupportedSCIMFilterAttr(tt.attr))
		})
	}
}

// --- mapToEnterpriseAttrs ---

func (suite *AttrMapperTestSuite) TestMapToEnterpriseAttrs_EmptyInput() {
	t := suite.T()
	result := mapToEnterpriseAttrs(nil, "https://example.com")
	require.Nil(t, result)
}

func (suite *AttrMapperTestSuite) TestMapToEnterpriseAttrs_InvalidJSON() {
	t := suite.T()
	result := mapToEnterpriseAttrs(json.RawMessage(`bad json`), "https://example.com")
	require.Nil(t, result)
}

func (suite *AttrMapperTestSuite) TestMapToEnterpriseAttrs_NoMatchingAttrs() {
	t := suite.T()
	result := mapToEnterpriseAttrs(json.RawMessage(`{"username":"jdoe"}`), "https://example.com")
	require.Nil(t, result)
}

func (suite *AttrMapperTestSuite) TestMapToEnterpriseAttrs_AllFields() {
	t := suite.T()
	attrs := json.RawMessage(`{
		"employee_number": "E123",
		"cost_center": "CC-456",
		"organization": "Acme Corp",
		"division": "Engineering",
		"department": "Security",
		"manager": "mgr-999"
	}`)
	result := mapToEnterpriseAttrs(attrs, "https://example.com")
	require.NotNil(t, result)

	var entMap map[string]interface{}
	require.NoError(t, json.Unmarshal(result, &entMap))

	require.Equal(t, "E123", entMap["employeeNumber"])
	require.Equal(t, "CC-456", entMap["costCenter"])
	require.Equal(t, "Acme Corp", entMap["organization"])
	require.Equal(t, "Engineering", entMap["division"])
	require.Equal(t, "Security", entMap["department"])

	mgr, ok := entMap["manager"].(map[string]interface{})
	require.True(t, ok)
	require.Equal(t, "mgr-999", mgr["value"])
	require.Equal(t, "https://example.com/scim/v2/Users/mgr-999", mgr["$ref"])
}

// --- reverseMapEnterpriseAttrsForSchema ---

func (suite *AttrMapperTestSuite) TestReverseMapEnterpriseAttrsForSchema_Success() {
	t := suite.T()
	schema := json.RawMessage(`{
		"employee_number": {"type": "string"},
		"cost_center": {"type": "string"},
		"department": {"type": "string"},
		"manager": {"type": "string"}
	}`)
	input := map[string]json.RawMessage{
		"employeeNumber": json.RawMessage(`"E123"`),
		"costCenter":     json.RawMessage(`"CC-456"`),
		"department":     json.RawMessage(`"Security"`),
		"manager":        json.RawMessage(`{"value": "mgr-999"}`),
	}

	mapped, undeclared, err := reverseMapEnterpriseAttrsForSchema(input, schema)
	require.NoError(t, err)
	require.Empty(t, undeclared)
	require.NotNil(t, mapped)

	require.JSONEq(t, `"E123"`, string(mapped["employee_number"]))
	require.JSONEq(t, `"CC-456"`, string(mapped["cost_center"]))
	require.JSONEq(t, `"Security"`, string(mapped["department"]))
	require.JSONEq(t, `"mgr-999"`, string(mapped["manager"]))
}

func (suite *AttrMapperTestSuite) TestReverseMapEnterpriseAttrsForSchema_ManagerScalarString() {
	t := suite.T()
	schema := json.RawMessage(`{
		"manager": {"type": "string"}
	}`)
	input := map[string]json.RawMessage{
		"manager": json.RawMessage(`"mgr-999"`),
	}

	mapped, undeclared, err := reverseMapEnterpriseAttrsForSchema(input, schema)
	require.NoError(t, err)
	require.Empty(t, undeclared)
	require.JSONEq(t, `"mgr-999"`, string(mapped["manager"]))
}

func (suite *AttrMapperTestSuite) TestReverseMapEnterpriseAttrsForSchema_UndeclaredInEnterpriseRule() {
	t := suite.T()
	schema := json.RawMessage(`{
		"employee_number": {"type": "string"}
	}`)
	input := map[string]json.RawMessage{
		"employeeNumber": json.RawMessage(`"E123"`),
		"unknownProp":    json.RawMessage(`"val"`),
	}

	mapped, undeclared, err := reverseMapEnterpriseAttrsForSchema(input, schema)
	require.NoError(t, err)
	require.Nil(t, mapped)
	require.Equal(t, []string{"unknownProp"}, undeclared)
}

func (suite *AttrMapperTestSuite) TestReverseMapEnterpriseAttrsForSchema_UndeclaredInTargetSchema() {
	t := suite.T()
	// Target schema does NOT declare cost_center
	schema := json.RawMessage(`{
		"employee_number": {"type": "string"}
	}`)
	input := map[string]json.RawMessage{
		"employeeNumber": json.RawMessage(`"E123"`),
		"costCenter":     json.RawMessage(`"CC-1"`),
	}

	mapped, undeclared, err := reverseMapEnterpriseAttrsForSchema(input, schema)
	require.NoError(t, err)
	require.Nil(t, mapped)
	require.Equal(t, []string{"costCenter"}, undeclared)
}

func (suite *AttrMapperTestSuite) TestTranslateSCIMFilterAttr_Enterprise() {
	t := suite.T()
	require.Equal(t, "employee_number", translateSCIMFilterAttr("employeeNumber"))
	require.Equal(t, "cost_center", translateSCIMFilterAttr("costCenter"))
	require.Equal(t, "organization", translateSCIMFilterAttr("organization"))
	require.Equal(t, "division", translateSCIMFilterAttr("division"))
	require.Equal(t, "department", translateSCIMFilterAttr("department"))
	require.Equal(t, "manager", translateSCIMFilterAttr("manager.value"))
}

func (suite *AttrMapperTestSuite) TestIsUnsupportedSCIMFilterAttr_Enterprise() {
	t := suite.T()
	require.True(t, isUnsupportedSCIMFilterAttr("manager.$ref"))
}

// TestReverseMapCoreAttrsForSchema_ScalarTakesPrimaryEntry tests that a scalar email attribute stores the value
// marked primary, not the first value.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_ScalarTakesPrimaryEntry() {
	t := suite.T()
	schema := json.RawMessage(`{"email":{"type":"email"}}`)
	coreAttrs := map[string]json.RawMessage{"emails": json.RawMessage(`[
		{"value":"home@example.com","type":"home"},
		{"value":"work@example.com","type":"work","primary":true}
	]`)}
	result, undeclared, err := reverseMapCoreAttrsForSchema(coreAttrs, schema)
	require.NoError(t, err)
	require.Empty(t, undeclared)
	require.JSONEq(t, `"work@example.com"`, string(result["email"]))
}

// TestReverseMapCoreAttrsForSchema_ScalarNoPrimaryTakesFirst tests that a scalar attribute stores the first
// value when no value is marked primary.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_ScalarNoPrimaryTakesFirst() {
	t := suite.T()
	schema := json.RawMessage(`{"phone_number":{"type":"mobile"}}`)
	coreAttrs := map[string]json.RawMessage{"phoneNumbers": json.RawMessage(`[
		{"value":"+94771234567","type":"mobile"},
		{"value":"+94112345678","type":"work"}
	]`)}
	result, _, err := reverseMapCoreAttrsForSchema(coreAttrs, schema)
	require.NoError(t, err)
	require.JSONEq(t, `"+94771234567"`, string(result["phone_number"]))
}

// TestReverseMapCoreAttrsForSchema_ObjectTakesPrimaryEntry tests that a single-object attribute stores the
// entry marked primary.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_ObjectTakesPrimaryEntry() {
	t := suite.T()
	schema := json.RawMessage(`{"email":{"type":"object","properties":{"value":{"type":"string"}}}}`)
	coreAttrs := map[string]json.RawMessage{"emails": json.RawMessage(`[
		{"value":"home@example.com"},
		{"value":"work@example.com","primary":true}
	]`)}
	result, _, err := reverseMapCoreAttrsForSchema(coreAttrs, schema)
	require.NoError(t, err)
	require.JSONEq(t, `{"value":"work@example.com","primary":true}`, string(result["email"]))
}

// TestReverseMapCoreAttrsForSchema_StringArrayPutsPrimaryFirst tests that a plain array attribute lists the
// primary value first, so it reads back as primary.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_StringArrayPutsPrimaryFirst() {
	t := suite.T()
	schema := json.RawMessage(`{"email":{"type":"array","items":{"type":"string"}}}`)
	coreAttrs := map[string]json.RawMessage{"emails": json.RawMessage(`[
		{"value":"a@example.com"},
		{"value":"b@example.com"},
		{"value":"c@example.com","primary":true}
	]`)}
	result, _, err := reverseMapCoreAttrsForSchema(coreAttrs, schema)
	require.NoError(t, err)
	require.JSONEq(t, `["c@example.com","a@example.com","b@example.com"]`, string(result["email"]))
}

// TestReverseMapCoreAttrsForSchema_AddressPartsFromPrimaryEntry tests that address parts come from the
// address marked primary.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_AddressPartsFromPrimaryEntry() {
	t := suite.T()
	schema := json.RawMessage(`{"locality":{"type":"string"}}`)
	coreAttrs := map[string]json.RawMessage{"addresses": json.RawMessage(`[
		{"locality":"Kandy"},
		{"locality":"Colombo","primary":true}
	]`)}
	result, _, err := reverseMapCoreAttrsForSchema(coreAttrs, schema)
	require.NoError(t, err)
	require.JSONEq(t, `"Colombo"`, string(result["locality"]))
}

// TestPrimaryFirst tests that primaryFirst moves the primary entry to the front and keeps the others in order.
func (suite *AttrMapperTestSuite) TestPrimaryFirst() {
	t := suite.T()
	arr := []map[string]interface{}{{"value": "a"}, {"value": "b"}, {"value": "c", "primary": true}}
	out := primaryFirst(arr)
	require.Equal(t, []string{"c", "a", "b"}, []string{
		out[0]["value"].(string), out[1]["value"].(string), out[2]["value"].(string)})
	require.Equal(t, "a", arr[0]["value"])

	noPrimary := []map[string]interface{}{{"value": "a"}, {"value": "b"}}
	require.Equal(t, noPrimary, primaryFirst(noPrimary))
}

// TestReverseMapCoreAttrsForSchema_ScalarSkipsEmptyPrimary tests that a primary entry with an empty value
// falls back to the next non-empty value instead of dropping the attribute.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_ScalarSkipsEmptyPrimary() {
	t := suite.T()
	schema := json.RawMessage(`{"email":{"type":"email"}}`)
	coreAttrs := map[string]json.RawMessage{"emails": json.RawMessage(`[
		{"value":"a@example.com"},
		{"value":"","primary":true}
	]`)}
	result, _, err := reverseMapCoreAttrsForSchema(coreAttrs, schema)
	require.NoError(t, err)
	require.JSONEq(t, `"a@example.com"`, string(result["email"]))
}

// TestAddressPartsRoundTripOnPrimaryEntry tests that address parts written from the primary address are read
// back into that address, leaving the other address untouched.
func (suite *AttrMapperTestSuite) TestAddressPartsRoundTripOnPrimaryEntry() {
	t := suite.T()
	schema := json.RawMessage(`{
		"address":{"type":"array","items":{"type":"object","properties":{"formatted":{"type":"string"}}}},
		"locality":{"type":"string"}
	}`)
	coreAttrs := map[string]json.RawMessage{"addresses": json.RawMessage(`[
		{"formatted":"K","locality":"Kandy"},
		{"formatted":"C","locality":"Colombo","primary":true}
	]`)}
	stored, undeclared, err := reverseMapCoreAttrsForSchema(coreAttrs, schema)
	require.NoError(t, err)
	require.Empty(t, undeclared)
	require.JSONEq(t, `"Colombo"`, string(stored["locality"]))

	storedJSON, err := json.Marshal(stored)
	require.NoError(t, err)
	out := mapToCoreAttrs(storedJSON)
	require.JSONEq(t, `[
		{"formatted":"K","locality":"Kandy"},
		{"formatted":"C","locality":"Colombo","primary":true}
	]`, string(out["addresses"]))
}

// TestReverseMapCoreAttrsForSchema_AddressPartsSkipContentlessPrimary tests that an address holding only
// "primary" is skipped, so the parts come from the address that has them.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_AddressPartsSkipContentlessPrimary() {
	t := suite.T()
	schema := json.RawMessage(`{"locality":{"type":"string"}}`)
	coreAttrs := map[string]json.RawMessage{"addresses": json.RawMessage(`[{"locality":"Kandy"},{"primary":true}]`)}
	result, _, err := reverseMapCoreAttrsForSchema(coreAttrs, schema)
	require.NoError(t, err)
	require.JSONEq(t, `"Kandy"`, string(result["locality"]))
}

// TestReverseMapCoreAttrsForSchema_PrimaryKeyCaseInsensitive tests that "Primary" in another case marks the
// stored value, since SCIM attribute names are case-insensitive (RFC 7643 section 2.1).
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_PrimaryKeyCaseInsensitive() {
	t := suite.T()
	schema := json.RawMessage(`{"email":{"type":"email"}}`)
	coreAttrs := map[string]json.RawMessage{"emails": json.RawMessage(`[
		{"value":"a@example.com"},
		{"value":"b@example.com","Primary":true}
	]`)}
	result, _, err := reverseMapCoreAttrsForSchema(coreAttrs, schema)
	require.NoError(t, err)
	require.JSONEq(t, `"b@example.com"`, string(result["email"]))
}

// TestReverseMapCoreAttrsForSchema_MetaKeysInAnyCase tests that "value", "type" and "primary" sent in another
// case are stored in lower case and pick the right entry.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_MetaKeysInAnyCase() {
	cases := []struct {
		name   string
		schema string
		attrs  map[string]string
		want   map[string]string
	}{
		{
			name:   "object attribute keeps one lower-case primary key",
			schema: `{"email":{"type":"object","properties":{"value":{"type":"string"}}}}`,
			attrs:  map[string]string{"emails": `[{"value":"a@example.com"},{"value":"b@example.com","Primary":true}]`},
			want:   map[string]string{"email": `{"value":"b@example.com","primary":true}`},
		},
		{
			name:   "value key in another case",
			schema: `{"email":{"type":"email"}}`,
			attrs:  map[string]string{"emails": `[{"Value":"a@example.com","primary":true},{"value":"b@example.com"}]`},
			want:   map[string]string{"email": `"a@example.com"`},
		},
		{
			name:   "address holding only Primary is skipped",
			schema: `{"locality":{"type":"string"}}`,
			attrs:  map[string]string{"addresses": `[{"locality":"Kandy"},{"Primary":true}]`},
			want:   map[string]string{"locality": `"Kandy"`},
		},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			t := suite.T()
			coreAttrs := map[string]json.RawMessage{}
			for k, v := range tc.attrs {
				coreAttrs[k] = json.RawMessage(v)
			}
			result, _, err := reverseMapCoreAttrsForSchema(coreAttrs, json.RawMessage(tc.schema))
			require.NoError(t, err)
			for k, v := range tc.want {
				require.JSONEq(t, v, string(result[k]))
			}
		})
	}
}

// TestReverseMapCoreAttrsForSchema_EmptyPrimarySkipped tests that a primary entry whose fields are all empty is
// skipped on every branch, so the next entry is stored.
func (suite *AttrMapperTestSuite) TestReverseMapCoreAttrsForSchema_EmptyPrimarySkipped() {
	cases := []struct {
		name   string
		schema string
		field  string
		values string
		attr   string
		want   string
	}{
		{
			name:   "single object",
			schema: `{"email":{"type":"object","properties":{"value":{"type":"string"}}}}`,
			field:  "emails",
			values: `[{"value":"a@example.com"},{"value":"","primary":true}]`,
			attr:   "email",
			want:   `{"value":"a@example.com","primary":true}`,
		},
		{
			name:   "address part",
			schema: `{"locality":{"type":"string"}}`,
			field:  "addresses",
			values: `[{"locality":"Kandy"},{"locality":"","primary":true}]`,
			attr:   "locality",
			want:   `"Kandy"`,
		},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			t := suite.T()
			coreAttrs := map[string]json.RawMessage{tc.field: json.RawMessage(tc.values)}
			result, _, err := reverseMapCoreAttrsForSchema(coreAttrs, json.RawMessage(tc.schema))
			require.NoError(t, err)
			require.JSONEq(t, tc.want, string(result[tc.attr]))
		})
	}
}
