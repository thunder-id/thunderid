// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package providers

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/suite"
	"gopkg.in/yaml.v3"
)

type ModelTestSuite struct {
	suite.Suite
}

func TestModelSuite(t *testing.T) {
	suite.Run(t, new(ModelTestSuite))
}

func (suite *ModelTestSuite) TestAccessEvaluationResponse_AlternativesAreNotJSON() {
	response := AccessEvaluationResponse{
		Decision:       false,
		Context:        map[string]interface{}{"reason": "narrower permission"},
		GrantedInstead: []string{"reports:view"},
	}
	encoded, err := json.Marshal(response)
	suite.Require().NoError(err)
	suite.JSONEq(`{"decision":false,"context":{"reason":"narrower permission"}}`, string(encoded))

	var decoded AccessEvaluationResponse
	err = json.Unmarshal([]byte(`{"decision":false,"GrantedInstead":["admin"],
		"grantedInstead":["admin"],"granted_instead":["admin"],
		"context":{"granted_instead":["admin"]}}`), &decoded)
	suite.Require().NoError(err)
	suite.Empty(decoded.GrantedInstead)
	suite.Contains(decoded.Context, "granted_instead")
}

func (suite *ModelTestSuite) TestSubjectJSONFields() {
	payload, err := json.Marshal(Subject{Category: "user", Type: "Customer", ID: "user-1"})
	suite.Require().NoError(err)

	var fields map[string]interface{}
	suite.Require().NoError(json.Unmarshal(payload, &fields))
	suite.Equal("user", fields["category"])
	suite.Equal("Customer", fields["type"])
}

// AuthUser tests live in auth_user_test.go — the multi-provider AuthUser API
// (ProviderNames / StateFor / SetStateFor) is exercised there.

// ----- NodeDefinition YAML -----

func (suite *ModelTestSuite) TestNodeDefinition_MarshalYAML_NoMeta() {
	nd := NodeDefinition{ID: "start", Type: "START"}
	out, err := yaml.Marshal(&nd)
	suite.Require().NoError(err)
	assert.Contains(suite.T(), string(out), "start")
}

func (suite *ModelTestSuite) TestNodeDefinition_YAML_RoundTrip_WithMeta() {
	meta := map[string]interface{}{"key": "value", "count": float64(3)}
	nd := NodeDefinition{ID: "node1", Type: "PROMPT", Meta: meta}

	out, err := yaml.Marshal(&nd)
	suite.Require().NoError(err)

	var restored NodeDefinition
	suite.Require().NoError(yaml.Unmarshal(out, &restored))

	assert.Equal(suite.T(), nd.ID, restored.ID)
	assert.Equal(suite.T(), nd.Type, restored.Type)
	restoredMeta, ok := restored.Meta.(map[string]interface{})
	suite.Require().True(ok)
	assert.Equal(suite.T(), "value", restoredMeta["key"])
}

func (suite *ModelTestSuite) TestNodeDefinition_UnmarshalYAML_InvalidMetaJSON() {
	raw := `id: node1
type: PROMPT
meta: "not-valid-json{{"`
	var nd NodeDefinition
	suite.Require().NoError(yaml.Unmarshal([]byte(raw), &nd))
	assert.Equal(suite.T(), "node1", nd.ID)
}

// ----- GetDuration -----

func (suite *ModelTestSuite) TestNodeExecutionRecord_GetDuration() {
	suite.T().Run("zero times returns 0", func(t *testing.T) {
		assert.Equal(t, int64(0), (&NodeExecutionRecord{}).GetDuration())
	})

	suite.T().Run("only start time returns 0", func(t *testing.T) {
		assert.Equal(t, int64(0), (&NodeExecutionRecord{StartTime: 1000}).GetDuration())
	})

	suite.T().Run("calculates duration in ms", func(t *testing.T) {
		r := &NodeExecutionRecord{StartTime: 1000, EndTime: 1002}
		assert.Equal(t, int64(2000), r.GetDuration())
	})
}

func (suite *ModelTestSuite) TestExecutionAttempt_GetDuration() {
	suite.T().Run("zero times returns 0", func(t *testing.T) {
		assert.Equal(t, int64(0), (&ExecutionAttempt{}).GetDuration())
	})

	suite.T().Run("calculates duration in ms", func(t *testing.T) {
		e := &ExecutionAttempt{StartTime: 500, EndTime: 503}
		assert.Equal(t, int64(3000), e.GetDuration())
	})
}

// ----- Input.IsSensitive -----

func (suite *ModelTestSuite) TestInput_IsSensitive() {
	sensitive := []string{InputTypePassword, InputTypeOTP}
	for _, typ := range sensitive {
		assert.True(suite.T(), Input{Type: typ}.IsSensitive(), "expected %q to be sensitive", typ)
	}

	notSensitive := []string{InputTypeText, InputTypeEmail, InputTypePhone, InputTypeHidden, InputTypeSelect}
	for _, typ := range notSensitive {
		assert.False(suite.T(), Input{Type: typ}.IsSensitive(), "expected %q to not be sensitive", typ)
	}
}

// ----- InputDefinition default and constant -----

func (suite *ModelTestSuite) TestInputDefinition_IsSensitive() {
	for _, typ := range []string{InputTypePassword, InputTypeOTP} {
		assert.True(suite.T(), InputDefinition{Type: typ}.IsSensitive(), "expected %q to be sensitive", typ)
	}

	for _, typ := range []string{InputTypeText, InputTypeEmail, InputTypeBoolean, InputTypeSelect} {
		assert.False(suite.T(), InputDefinition{Type: typ}.IsSensitive(), "expected %q to not be sensitive", typ)
	}
}

func (suite *ModelTestSuite) TestInputDefinition_DefaultAndConstant_OmittedWhenUnset() {
	def := InputDefinition{Type: InputTypeText, Identifier: "locale"}

	jsonOut, err := json.Marshal(def)
	suite.Require().NoError(err)
	yamlOut, err := yaml.Marshal(def)
	suite.Require().NoError(err)

	for _, out := range []string{string(jsonOut), string(yamlOut)} {
		assert.NotContains(suite.T(), out, "default")
		assert.NotContains(suite.T(), out, "constant")
	}
}

func (suite *ModelTestSuite) TestInputDefinition_DefaultAndConstant_RoundTrip() {
	def := InputDefinition{Type: InputTypeText, Identifier: "locale", DefaultValue: "en-US", Constant: true}

	jsonOut, err := json.Marshal(def)
	suite.Require().NoError(err)
	var fromJSON InputDefinition
	suite.Require().NoError(json.Unmarshal(jsonOut, &fromJSON))
	suite.Equal(def, fromJSON)

	yamlOut, err := yaml.Marshal(def)
	suite.Require().NoError(err)
	var fromYAML InputDefinition
	suite.Require().NoError(yaml.Unmarshal(yamlOut, &fromYAML))
	suite.Equal(def, fromYAML)
}

func (suite *ModelTestSuite) TestInput_ConstantIsNotSerialized() {
	out, err := json.Marshal(Input{Identifier: "locale", Type: InputTypeText, DefaultValue: "en-US", Constant: true})

	suite.Require().NoError(err)
	assert.Contains(suite.T(), string(out), `"defaultValue":"en-US"`)
	assert.NotContains(suite.T(), string(out), "constant")
}

func (suite *ModelTestSuite) TestInput_DefaultValue_IsSerializedOnlyWhenSet() {
	withoutValue, err := json.Marshal(Input{Identifier: "department", Type: InputTypeText})

	suite.Require().NoError(err)
	assert.NotContains(suite.T(), string(withoutValue), "defaultValue")
}

// ----- Event -----

func (suite *ModelTestSuite) TestEvent_WithStatus() {
	evt := &Event{}
	assert.Same(suite.T(), evt, evt.WithStatus("success"))
	assert.Equal(suite.T(), "success", evt.Status)
}

func (suite *ModelTestSuite) TestEvent_WithData() {
	evt := &Event{}
	assert.Same(suite.T(), evt, evt.WithData("user_id", "u-1"))
	assert.Equal(suite.T(), "u-1", evt.Data["user_id"])

	evt.WithData("client_id", "c-1")
	assert.Equal(suite.T(), "c-1", evt.Data["client_id"])
}

func (suite *ModelTestSuite) TestEvent_WithDataMap() {
	evt := &Event{Data: map[string]interface{}{"existing": true}}
	evt.WithDataMap(map[string]interface{}{
		"user_id":  "u-1",
		"existing": false,
	})
	assert.Equal(suite.T(), false, evt.Data["existing"])
	assert.Equal(suite.T(), "u-1", evt.Data["user_id"])
}

func (suite *ModelTestSuite) TestEvent_Validate() {
	now := time.Now()

	suite.T().Run("nil event fails", func(t *testing.T) {
		var evt *Event
		assert.ErrorContains(t, evt.Validate(), "event is nil")
	})

	suite.T().Run("valid event passes", func(t *testing.T) {
		evt := &Event{
			TraceID:   "trace-1",
			EventID:   "event-1",
			Type:      "user.login",
			Component: "auth",
			Timestamp: now,
		}
		assert.NoError(t, evt.Validate())
	})

	suite.T().Run("missing required fields fail", func(t *testing.T) {
		base := Event{
			TraceID:   "trace-1",
			EventID:   "event-1",
			Type:      "user.login",
			Component: "auth",
			Timestamp: now,
		}

		cases := []struct {
			name    string
			mutate  func(*Event)
			contain string
		}{
			{"trace_id", func(e *Event) { e.TraceID = "" }, "trace_id"},
			{"event_id", func(e *Event) { e.EventID = "" }, "event_id"},
			{"type", func(e *Event) { e.Type = "" }, "type"},
			{"component", func(e *Event) { e.Component = "" }, "component"},
			{"timestamp", func(e *Event) { e.Timestamp = time.Time{} }, "timestamp"},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				evt := base
				tc.mutate(&evt)
				assert.ErrorContains(t, evt.Validate(), tc.contain)
			})
		}
	})
}

// ----- NodeContext consumed inputs -----

func (suite *ModelTestSuite) TestNodeContext_ConsumeInput_RecordsAndReturnsValue() {
	nc := &NodeContext{UserInputs: map[string]string{"captcha": "abc"}}

	v, ok := nc.ConsumeInput("captcha")

	assert.True(suite.T(), ok)
	assert.Equal(suite.T(), "abc", v)
	assert.Equal(suite.T(), []string{"captcha"}, nc.GetConsumedInputs())
}

func (suite *ModelTestSuite) TestNodeContext_ConsumeInput_MissingKeyDoesNotRecord() {
	nc := &NodeContext{UserInputs: map[string]string{"other": "x"}}

	v, ok := nc.ConsumeInput("captcha")

	assert.False(suite.T(), ok)
	assert.Equal(suite.T(), "", v)
	assert.Empty(suite.T(), nc.GetConsumedInputs())
}

func (suite *ModelTestSuite) TestNodeContext_AppendConsumedInputs_AppendsWithoutReading() {
	nc := &NodeContext{UserInputs: map[string]string{"a": "1"}}

	nc.AppendConsumedInputs([]string{"a", "b"})

	assert.Equal(suite.T(), []string{"a", "b"}, nc.GetConsumedInputs())
	assert.Equal(suite.T(), "1", nc.UserInputs["a"], "AppendConsumedInputs must not mutate UserInputs")
}

func (suite *ModelTestSuite) TestNodeContext_AppendConsumedInputs_EmptyIsNoop() {
	nc := &NodeContext{}

	nc.AppendConsumedInputs(nil)
	nc.AppendConsumedInputs([]string{})

	assert.Empty(suite.T(), nc.GetConsumedInputs())
}

func (suite *ModelTestSuite) TestNodeContext_ConsumeInput_AccumulatesAcrossCalls() {
	nc := &NodeContext{UserInputs: map[string]string{"a": "1", "b": "2"}}

	nc.ConsumeInput("a")
	nc.AppendConsumedInputs([]string{"c"})
	nc.ConsumeInput("b")

	assert.Equal(suite.T(), []string{"a", "c", "b"}, nc.GetConsumedInputs())
}

// ----- NodeContext initiator request -----

func (suite *ModelTestSuite) TestNodeContext_GetInitiatorRequest_NilByDefault() {
	nc := &NodeContext{}

	assert.Nil(suite.T(), nc.GetInitiatorRequest())
}

func (suite *ModelTestSuite) TestNodeContext_SetAndGetInitiatorRequest() {
	nc := &NodeContext{}
	req := &InitiatorRequest{
		Headers:     map[string][]string{"X-Custom": {"val"}},
		QueryParams: map[string][]string{"client_id": {"my-client"}},
	}

	nc.SetInitiatorRequest(req)

	got := nc.GetInitiatorRequest()
	assert.Equal(suite.T(), req, got)
	assert.Equal(suite.T(), []string{"val"}, got.Headers["X-Custom"])
	assert.Equal(suite.T(), []string{"my-client"}, got.QueryParams["client_id"])
}

func (suite *ModelTestSuite) TestNodeContext_SetInitiatorRequest_Nil() {
	nc := &NodeContext{}
	nc.SetInitiatorRequest(&InitiatorRequest{})

	nc.SetInitiatorRequest(nil)

	assert.Nil(suite.T(), nc.GetInitiatorRequest())
}

// ----- AttestationConfig -----

func (suite *ModelTestSuite) TestAttestationConfig_WithoutCredentials_NilReceiver() {
	var cfg *AttestationConfig
	assert.Nil(suite.T(), cfg.WithoutCredentials())
}

func (suite *ModelTestSuite) TestAttestationConfig_WithoutCredentials_StripsAndroidSecret() {
	cfg := &AttestationConfig{
		Android: &AndroidAttestationConfig{
			PackageName:               "com.example.app",
			CertificateSha256Digests:  []string{"AA:BB"},
			ServiceAccountCredentials: "secret",
		},
	}

	sanitized := cfg.WithoutCredentials()

	assert.Equal(suite.T(), "com.example.app", sanitized.Android.PackageName)
	assert.Equal(suite.T(), []string{"AA:BB"}, sanitized.Android.CertificateSha256Digests)
	assert.Empty(suite.T(), sanitized.Android.ServiceAccountCredentials)
}

func (suite *ModelTestSuite) TestAttestationConfig_WithoutCredentials_PassesApplePassThrough() {
	cfg := &AttestationConfig{
		Apple: &AppleAttestationConfig{TeamID: "TEAM123", BundleID: "com.example.app"},
	}

	sanitized := cfg.WithoutCredentials()

	assert.NotNil(suite.T(), sanitized.Apple)
	assert.Equal(suite.T(), "TEAM123", sanitized.Apple.TeamID)
	assert.Equal(suite.T(), "com.example.app", sanitized.Apple.BundleID)
	assert.Nil(suite.T(), sanitized.Android)
}

func (suite *ModelTestSuite) TestAttestationConfig_WithoutCredentials_PassesDevModeThrough() {
	cfg := &AttestationConfig{DevMode: true}

	sanitized := cfg.WithoutCredentials()

	assert.True(suite.T(), sanitized.DevMode)
}

// ----- Application -----

func (suite *ModelTestSuite) TestApplication_OAuthClientID() {
	app := &Application{
		InboundAuthConfig: []InboundAuthConfigWithSecret{
			{
				Type:        OAuthInboundAuthType,
				OAuthConfig: &OAuthConfigWithSecret{ClientID: "client-1"},
			},
		},
	}

	assert.Equal(suite.T(), "client-1", app.OAuthClientID())
}

func (suite *ModelTestSuite) TestApplication_OAuthClientID_NoOAuthConfig() {
	assert.Empty(suite.T(), (&Application{}).OAuthClientID())
	assert.Empty(suite.T(), (*Application)(nil).OAuthClientID())
	assert.Empty(suite.T(), (&Application{
		InboundAuthConfig: []InboundAuthConfigWithSecret{{Type: OAuthInboundAuthType}},
	}).OAuthClientID())
}

func (suite *ModelTestSuite) TestApplication_EntityCategoryIsNotSerialized() {
	out, err := yaml.Marshal(&Application{ID: "app-1", EntityCategory: EntityCategoryAgent})

	suite.Require().NoError(err)
	assert.NotContains(suite.T(), string(out), "agent")
}

// ----- AuthorizationRuleMapping -----

type AuthorizationRuleMappingModelTestSuite struct {
	suite.Suite
}

func TestAuthorizationRuleMappingModelTestSuite(t *testing.T) {
	suite.Run(t, new(AuthorizationRuleMappingModelTestSuite))
}

func (s *AuthorizationRuleMappingModelTestSuite) TestUnmarshalJSONAcceptsCurrentRulesShape() {
	raw := `{
		"claim": "level",
		"valueType": "number",
		"values": [
			{"operator": "greater_than", "value": "5", "targets": [{"type": "role", "id": "role-1"}]}
		]
	}`

	var mapping AuthorizationRuleMapping
	s.Require().NoError(json.Unmarshal([]byte(raw), &mapping))

	s.Equal(AuthorizationValueTypeNumber, mapping.ValueType)
	s.Equal([]AuthorizationRule{
		{Operator: AuthorizationOperatorGreaterThan, Value: "5", Targets: []AuthorizationTarget{
			{Type: AuthorizationTargetRole, ID: "role-1"},
		}},
	}, mapping.Values)
}

func (s *AuthorizationRuleMappingModelTestSuite) TestUnmarshalJSONHandlesMissingAndNullValues() {
	var withoutValues AuthorizationRuleMapping
	s.Require().NoError(json.Unmarshal([]byte(`{"claim": "groups"}`), &withoutValues))
	s.Empty(withoutValues.Values)

	var nullValues AuthorizationRuleMapping
	s.Require().NoError(json.Unmarshal([]byte(`{"claim": "groups", "values": null}`), &nullValues))
	s.Empty(nullValues.Values)
}

func (s *AuthorizationRuleMappingModelTestSuite) TestUnmarshalJSONRejectsMalformedValues() {
	var mapping AuthorizationRuleMapping
	s.Error(json.Unmarshal([]byte(`{"claim": "groups", "values": "not-an-object-or-array"}`), &mapping))
}

func (s *AuthorizationRuleMappingModelTestSuite) TestEffectiveValueTypeDefaultsToString() {
	s.Equal(AuthorizationValueTypeString, AuthorizationRuleMapping{}.EffectiveValueType())
	s.Equal(AuthorizationValueTypeNumber,
		AuthorizationRuleMapping{ValueType: AuthorizationValueTypeNumber}.EffectiveValueType())
}

func (s *AuthorizationRuleMappingModelTestSuite) TestAuthorizationOperatorIsValid() {
	s.True(AuthorizationOperatorEquals.IsValid())
	s.True(AuthorizationOperatorGreaterThanOrEqual.IsValid())
	s.False(AuthorizationOperator("not-a-real-operator").IsValid())
}

func (s *AuthorizationRuleMappingModelTestSuite) TestAuthorizationOperatorIsOrdering() {
	s.False(AuthorizationOperatorEquals.IsOrdering())
	s.False(AuthorizationOperatorNotEquals.IsOrdering())
	s.True(AuthorizationOperatorGreaterThan.IsOrdering())
	s.True(AuthorizationOperatorLessThan.IsOrdering())
	s.True(AuthorizationOperatorGreaterThanOrEqual.IsOrdering())
	s.True(AuthorizationOperatorLessThanOrEqual.IsOrdering())
}

func (s *AuthorizationRuleMappingModelTestSuite) TestAuthorizationValueTypeIsValid() {
	s.True(AuthorizationValueTypeString.IsValid())
	s.True(AuthorizationValueTypeNumber.IsValid())
	s.True(AuthorizationValueTypeBoolean.IsValid())
	s.True(AuthorizationValueTypeArray.IsValid())
	s.False(AuthorizationValueType("not-a-real-type").IsValid())
}

func (s *AuthorizationRuleMappingModelTestSuite) TestAuthorizationOperatorIsMembership() {
	s.True(AuthorizationOperatorIncludes.IsMembership())
	s.True(AuthorizationOperatorNotIncludes.IsMembership())
	s.False(AuthorizationOperatorEquals.IsMembership())
	s.False(AuthorizationOperatorNotEquals.IsMembership())
	s.False(AuthorizationOperatorGreaterThan.IsMembership())
}

func (s *AuthorizationRuleMappingModelTestSuite) TestIsMultiValued() {
	s.True(AuthorizationRuleMapping{ValueType: AuthorizationValueTypeArray}.IsMultiValued(),
		"an array value type is always multi-valued")
	s.True(AuthorizationRuleMapping{ValueType: AuthorizationValueTypeString, Delimiter: ","}.IsMultiValued(),
		"a string with a delimiter is multi-valued")
	s.False(AuthorizationRuleMapping{ValueType: AuthorizationValueTypeString}.IsMultiValued(),
		"a string with no delimiter is a single value")
	s.False(AuthorizationRuleMapping{}.IsMultiValued(),
		"the default (unset) value type is string with no delimiter, a single value")
	s.False(AuthorizationRuleMapping{ValueType: AuthorizationValueTypeNumber}.IsMultiValued(),
		"a number is always a single value, delimiter is not applicable to it")
	s.False(AuthorizationRuleMapping{ValueType: AuthorizationValueTypeBoolean}.IsMultiValued(),
		"a boolean is always a single value, delimiter is not applicable to it")
}

<<<<<<< HEAD
func (suite *ModelTestSuite) TestAgentOwnerLocality_JSONIsABooleanUnlessAReference() {
	cases := []struct {
		name string
		in   AgentOwner
		want string
	}{
		{name: "local", in: AgentOwner{ID: "u1", IsLocal: AgentOwnerLocal}, want: `{"id":"u1","isLocal":true}`},
		{name: "external", in: AgentOwner{ID: "u1", IsLocal: AgentOwnerExternal},
			want: `{"id":"u1","isLocal":false}`},
		{name: "unstated", in: AgentOwner{ID: "u1"}, want: `{"id":"u1"}`},
		{name: "reference", in: AgentOwner{ID: "u1", IsLocal: "var:AGENT__A__IS_LOCAL"},
			want: `{"id":"u1","isLocal":"var:AGENT__A__IS_LOCAL"}`},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			encoded, err := json.Marshal(tc.in)
			suite.Require().NoError(err)
			suite.JSONEq(tc.want, string(encoded))

			var decoded AgentOwner
			suite.Require().NoError(json.Unmarshal(encoded, &decoded))
			suite.Equal(tc.in, decoded)
=======
// ----- DCQLMeta JSON -----

func (suite *ModelTestSuite) TestDCQLMeta_MarshalJSON() {
	for name, tc := range map[string]struct {
		meta DCQLMeta
		want string
	}{
		"sd-jwt vc": {DCQLMeta{VCTValues: []string{"urn:eudi:pid:1"}}, `{"vct_values":["urn:eudi:pid:1"]}`},
		"mdoc":      {DCQLMeta{DoctypeValue: "org.iso.18013.5.1.mDL"}, `{"doctype_value":"org.iso.18013.5.1.mDL"}`},
		"w3c vc": {DCQLMeta{TypeValues: [][]string{{"https://example.org/PID"}}},
			`{"type_values":[["https://example.org/PID"]]}`},
	} {
		suite.Run(name, func() {
			data, err := json.Marshal(tc.meta)
			suite.Require().NoError(err)
			suite.JSONEq(tc.want, string(data))
>>>>>>> 349806008 (Fixes #5734)
		})
	}
}

<<<<<<< HEAD
// A null states no locality, which reads as local, as an absent one does.
func (suite *ModelTestSuite) TestAgentOwnerLocality_JSONNullIsUnstated() {
	var owner AgentOwner
	suite.Require().NoError(json.Unmarshal([]byte(`{"id":"u1","isLocal":null}`), &owner))
	suite.Equal(AgentOwnerLocality(""), owner.IsLocal)
	suite.True(owner.Local())
}

func (suite *ModelTestSuite) TestAgentOwnerLocality_JSONRejectsANumber() {
	var owner AgentOwner
	suite.Error(json.Unmarshal([]byte(`{"id":"u1","isLocal":1}`), &owner))
}

func (suite *ModelTestSuite) TestAgentOwnerLocality_YAMLReadsABooleanTextOrAReference() {
	cases := []struct {
		name string
		in   string
		want AgentOwnerLocality
	}{
		{name: "boolean", in: "isLocal: false", want: AgentOwnerExternal},
		{name: "resolved reference", in: `isLocal: "false"`, want: AgentOwnerExternal},
		{name: "reference", in: "isLocal: var:AGENT__A__IS_LOCAL", want: "var:AGENT__A__IS_LOCAL"},
		{name: "absent", in: "id: u1", want: ""},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			var owner AgentOwner
			suite.Require().NoError(yaml.Unmarshal([]byte(tc.in), &owner))
			suite.Equal(tc.want, owner.IsLocal)
		})
	}
}

// A reference is put in as a string-tagged node, which is how a stored "false" arrives once resolved.
func (suite *ModelTestSuite) TestAgentOwnerLocality_YAMLReadsAStringTaggedNode() {
	node := &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Value: "isLocal"},
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "false"},
	}}
	var owner AgentOwner
	suite.Require().NoError(node.Decode(&owner))
	suite.Equal(AgentOwnerExternal, owner.IsLocal)
	suite.False(owner.Local())
}

func (suite *ModelTestSuite) TestAgentOwnerLocality_YAMLRejectsAList() {
	var owner AgentOwner
	suite.Error(yaml.Unmarshal([]byte("isLocal: [true]"), &owner))
}

func (suite *ModelTestSuite) TestAgentOwnerLocality_YAMLWritesABooleanUnlessAReference() {
	local, err := yaml.Marshal(AgentOwner{ID: "u1", IsLocal: AgentOwnerLocal})
	suite.Require().NoError(err)
	suite.Equal("id: u1\nisLocal: true\n", string(local))

	reference, err := yaml.Marshal(AgentOwner{ID: "u1", IsLocal: "var:AGENT__A__IS_LOCAL"})
	suite.Require().NoError(err)
	suite.Equal("id: u1\nisLocal: var:AGENT__A__IS_LOCAL\n", string(reference))
}

func (suite *ModelTestSuite) TestAgentOwner_Local() {
	suite.True((&AgentOwner{}).Local())
	suite.True((&AgentOwner{IsLocal: AgentOwnerLocal}).Local())
	suite.False((&AgentOwner{IsLocal: AgentOwnerExternal}).Local())
	suite.False((&AgentOwner{IsLocal: "var:AGENT__A__IS_LOCAL"}).Local())
	suite.Equal(AgentOwnerLocal, AgentOwnerLocalityOf(true))
	suite.Equal(AgentOwnerExternal, AgentOwnerLocalityOf(false))
}

func (s *AuthorizationRuleMappingModelTestSuite) TestSyncConfigurationModes() {
	var unset *SyncConfiguration
	s.Equal(SyncModeOverrideReceived, unset.AttributesMode())
	s.Equal(SyncModeNoSync, unset.GroupsAndRolesMode())
	s.Equal(SyncModeOverrideReceived, (&SyncConfiguration{}).AttributesMode())
	s.Equal(SyncModeNoSync, (&SyncConfiguration{}).GroupsAndRolesMode())

	sync := &SyncConfiguration{Attributes: SyncModeSessionOnly, GroupsAndRoles: SyncModeOverrideAll}
	s.Equal(SyncModeSessionOnly, sync.AttributesMode())
	s.Equal(SyncModeOverrideAll, sync.GroupsAndRolesMode())
}
=======
func (suite *ModelTestSuite) TestDCQLCredentialQuery_RequireCryptographicHolderBinding_JSON() {
	enabled, disabled := true, false
	cases := []struct {
		value    *bool
		expected interface{}
		present  bool
	}{
		{value: &enabled, expected: true, present: true},
		{value: &disabled, expected: false, present: true},
		{value: nil, present: false},
	}
	for _, tc := range cases {
		out, err := json.Marshal(DCQLCredentialQuery{ID: "pid", RequireCryptographicHolderBinding: tc.value})
		suite.Require().NoError(err)
		var decoded map[string]interface{}
		suite.Require().NoError(json.Unmarshal(out, &decoded))
		value, ok := decoded["require_cryptographic_holder_binding"]
		suite.Equal(tc.present, ok)
		if tc.present {
			suite.Equal(tc.expected, value)
		}
	}
}
>>>>>>> 349806008 (Fixes #5734)
