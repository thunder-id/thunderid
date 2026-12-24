// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	authncm "github.com/thunder-id/thunderid/internal/authn/common"
	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	authnprovidermgr "github.com/thunder-id/thunderid/internal/authnprovider/manager"
	entitytypemodel "github.com/thunder-id/thunderid/internal/entitytype/model"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/system/cache"
	"github.com/thunder-id/thunderid/internal/system/config"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/authnprovider/managermock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/coremock"
	"github.com/thunder-id/thunderid/tests/mocks/idp/idpmock"
)

// expectEntityReferenceResolved stubs GetEntityReference to resolve authUser to an existing local
// user, modeling account linking that matched an existing local account.
func expectEntityReferenceResolved(m *managermock.AuthnProviderManagerMock, authUser providers.AuthUser) {
	m.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: "local-user-123"}, (*tidcommon.ServiceError)(nil))
}

// expectEntityReferenceNotFound stubs GetEntityReference to report no matching local user,
// modeling account linking that did not resolve to an existing local account.
func expectEntityReferenceNotFound(m *managermock.AuthnProviderManagerMock, authUser providers.AuthUser) {
	m.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, (*providers.EntityReference)(nil),
			&tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "USER_NOT_FOUND"})
}

// setupSocialAuthExecutorMock creates the shared mocks for social auth executor constructor tests
// (GitHub, Google) and wires the CreateExecutor expectation for the given executor name.
func setupSocialAuthExecutorMock(t *testing.T, executorName string) (
	*coremock.FlowFactoryInterfaceMock,
	*idpmock.IDPServiceInterfaceMock,
	*managermock.AuthnProviderManagerMock,
) {
	t.Helper()
	mockFlowFactory := coremock.NewFlowFactoryInterfaceMock(t)
	mockIDPService := idpmock.NewIDPServiceInterfaceMock(t)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	baseExec := coremock.NewExecutorInterfaceMock(t)
	mockFlowFactory.On("CreateExecutor", executorName,
		providers.ExecutorTypeAuthentication, defaultCodeOnlyInputs, []providers.Input{}, mock.Anything).
		Return(baseExec).Once()
	return mockFlowFactory, mockIDPService, mockAuthnProvider
}

type UtilsTestSuite struct {
	suite.Suite
}

func TestUtilsTestSuite(t *testing.T) {
	suite.Run(t, new(UtilsTestSuite))
}

func (s *UtilsTestSuite) TestGetAuthnServiceName() {
	tests := []struct {
		name         string
		executorName string
		expectedName string
	}{
		{"CredentialsAuth executor", ExecutorNameCredentialsAuth, authncm.AuthenticatorCredentials},
		{"OTP executor", ExecutorNameOTPExecutor, authncm.AuthenticatorOTP},
		{"OAuth executor", ExecutorNameOAuth, authncm.AuthenticatorOAuth},
		{"OIDC Auth executor", ExecutorNameOIDCAuth, authncm.AuthenticatorOIDC},
		{"GitHub Auth executor", ExecutorNameGitHubAuth, authncm.AuthenticatorGithub},
		{"Google Auth executor", ExecutorNameGoogleAuth, authncm.AuthenticatorGoogle},
		{"MagicLink executor", ExecutorNameMagicLink, authncm.AuthenticatorMagicLink},
		{"Unknown executor returns empty string", "UnknownExecutor", ""},
		{"Provisioning executor returns empty string", ExecutorNameProvisioning, ""},
		{"AuthAssert executor returns empty string", ExecutorNameAuthAssert, ""},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			result := getAuthnServiceName(tt.executorName)
			s.Equal(tt.expectedName, result)
		})
	}
}

func (s *UtilsTestSuite) TestInputTypeForSchemaType() {
	tests := []struct {
		name         string
		schemaType   string
		expectedType string
	}{
		{"Boolean attribute is prompted as a checkbox", entitytypemodel.TypeBoolean, providers.InputTypeBoolean},
		{"Number attribute is prompted as a number input", entitytypemodel.TypeNumber, providers.InputTypeNumber},
		{"String attribute is prompted as text", entitytypemodel.TypeString, providers.InputTypeText},
		{"Unknown type falls back to text", "geo", providers.InputTypeText},
		{"Empty type falls back to text", "", providers.InputTypeText},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.expectedType, inputTypeForSchemaType(tt.schemaType))
		})
	}
}

func (s *UtilsTestSuite) TestSchemaTypeForInputType() {
	tests := []struct {
		name         string
		inputType    string
		expectedType string
	}{
		{"Checkbox maps to boolean", providers.InputTypeBoolean, entitytypemodel.TypeBoolean},
		{"Number input maps to number", providers.InputTypeNumber, entitytypemodel.TypeNumber},
		{"Text input needs no conversion", providers.InputTypeText, ""},
		{"Unset input type needs no conversion", "", ""},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.expectedType, schemaTypeForInputType(tt.inputType))
		})
	}
}

func (s *UtilsTestSuite) TestConvertToSchemaType() {
	tests := []struct {
		name          string
		value         string
		schemaType    string
		expectedValue interface{}
	}{
		{"Checked box becomes true", "true", entitytypemodel.TypeBoolean, true},
		{"Unchecked box becomes false", "false", entitytypemodel.TypeBoolean, false},
		{"Boolean accepts alternate spellings", "TRUE", entitytypemodel.TypeBoolean, true},
		{"Unparseable boolean is left for schema validation to reject", "yes", entitytypemodel.TypeBoolean, "yes"},
		{"Number becomes a float", "42", entitytypemodel.TypeNumber, float64(42)},
		{"Fractional number becomes a float", "1.5", entitytypemodel.TypeNumber, 1.5},
		{"Unparseable number is left for schema validation to reject", "many", entitytypemodel.TypeNumber, "many"},
		{"String attribute is untouched", "true", entitytypemodel.TypeString, "true"},
		{"Unknown schema type is untouched", "true", "", "true"},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.expectedValue, convertToSchemaType(tt.value, tt.schemaType))
		})
	}
}

// defaultCodeOnlyInputs is the standard default input set for OAuth/OIDC executors that only require an
// authorization code.
var defaultCodeOnlyInputs = []providers.Input{
	{Identifier: "code", Type: "string", Required: true},
}

// createMockAuthExecutor creates a mock executor for OAuth/OIDC authentication.
func createMockAuthExecutor(t *testing.T, executorName string) providers.Executor {
	mockExec := coremock.NewExecutorInterfaceMock(t)
	mockExec.On("GetName").Return(executorName).Maybe()
	mockExec.On("GetType").Return(providers.ExecutorTypeAuthentication).Maybe()
	mockExec.On("GetDefaultInputs").Return(defaultCodeOnlyInputs).Maybe()
	mockExec.On("GetPrerequisites").Return([]providers.Input{}).Maybe()
	mockExec.On("HasRequiredInputs", mock.Anything, mock.Anything).Return(
		func(ctx *providers.NodeContext, execResp *providers.ExecutorResponse) bool {
			if code, ok := ctx.UserInputs["code"]; ok && code != "" {
				return true
			}
			if len(ctx.NodeInputs) == 0 {
				return true
			}
			execResp.Inputs = []providers.Input{{Identifier: "code", Type: "string", Required: true}}
			return false
		}).Maybe()
	return mockExec
}

func (s *UtilsTestSuite) TestGetUserAttribute() {
	tests := []struct {
		name         string
		user         *providers.Entity
		attributeKey string
		expectedVal  string
		expectError  bool
	}{
		{
			name: "Success case",
			user: &providers.Entity{
				Attributes: []byte(`{"email":"user@example.com"}`),
			},
			attributeKey: "email",
			expectedVal:  "user@example.com",
			expectError:  false,
		},
		{
			name:         "Nil user",
			user:         nil,
			attributeKey: "email",
			expectError:  true,
		},
		{
			name: "Empty attributes",
			user: &providers.Entity{
				Attributes: []byte(``),
			},
			attributeKey: "email",
			expectError:  true,
		},
		{
			name: "Invalid JSON attributes",
			user: &providers.Entity{
				Attributes: []byte(`invalid-json`),
			},
			attributeKey: "email",
			expectError:  true,
		},
		{
			name: "Attribute not found",
			user: &providers.Entity{
				Attributes: []byte(`{"other":"data"}`),
			},
			attributeKey: "email",
			expectError:  true,
		},
		{
			name: "Non-string attribute value",
			user: &providers.Entity{
				Attributes: []byte(`{"email":123}`),
			},
			attributeKey: "email",
			expectError:  true,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			val, err := GetUserAttribute(tt.user, tt.attributeKey)
			if tt.expectError {
				s.Error(err)
				s.Empty(val)
			} else {
				s.NoError(err)
				s.Equal(tt.expectedVal, val)
			}
		})
	}
}

func (s *UtilsTestSuite) TestIsAuthenticationWithoutLocalUserAllowed() {
	tests := []struct {
		name       string
		properties map[string]interface{}
		expected   bool
	}{
		{
			name: "Property true",
			properties: map[string]interface{}{
				common.NodePropertyAllowAuthenticationWithoutLocalUser: true,
			},
			expected: true,
		},
		{
			name: "Property false",
			properties: map[string]interface{}{
				common.NodePropertyAllowAuthenticationWithoutLocalUser: false,
			},
			expected: false,
		},
		{
			name: "Property missing",
			properties: map[string]interface{}{
				"other": true,
			},
			expected: false,
		},
		{
			name: "Property invalid type",
			properties: map[string]interface{}{
				common.NodePropertyAllowAuthenticationWithoutLocalUser: "true",
			},
			expected: false,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			ctx := &providers.NodeContext{NodeProperties: tt.properties}
			result := isAuthenticationWithoutLocalUserAllowed(ctx)
			s.Equal(tt.expected, result)
		})
	}
}

func (s *UtilsTestSuite) TestFindInputByType() {
	tests := []struct {
		name        string
		inputs      []providers.Input
		inputType   string
		expected    providers.Input
		expectFound bool
	}{
		{
			name:        "Empty inputs",
			inputs:      []providers.Input{},
			inputType:   providers.InputTypeEmail,
			expected:    providers.Input{},
			expectFound: false,
		},
		{
			name: "Type found",
			inputs: []providers.Input{
				{Identifier: "mobile", Type: "phone"},
				{Identifier: "workEmail", Type: providers.InputTypeEmail},
			},
			inputType:   providers.InputTypeEmail,
			expected:    providers.Input{Identifier: "workEmail", Type: providers.InputTypeEmail},
			expectFound: true,
		},
		{
			name: "Type not found",
			inputs: []providers.Input{
				{Identifier: "mobile", Type: "phone"},
			},
			inputType:   providers.InputTypeEmail,
			expected:    providers.Input{},
			expectFound: false,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			res, found := findInputByType(tt.inputs, tt.inputType)
			s.Equal(tt.expectFound, found)
			s.Equal(tt.expected, res)
		})
	}
}

func (s *UtilsTestSuite) TestIsRegistrationWithExistingUserAllowed() {
	tests := []struct {
		name       string
		properties map[string]interface{}
		expected   bool
	}{
		{
			name: "Property true",
			properties: map[string]interface{}{
				common.NodePropertyAllowRegistrationWithExistingUser: true,
			},
			expected: true,
		},
		{
			name: "Property false",
			properties: map[string]interface{}{
				common.NodePropertyAllowRegistrationWithExistingUser: false,
			},
			expected: false,
		},
		{
			name: "Property missing",
			properties: map[string]interface{}{
				"other": true,
			},
			expected: false,
		},
		{
			name: "Property invalid type",
			properties: map[string]interface{}{
				common.NodePropertyAllowRegistrationWithExistingUser: 1,
			},
			expected: false,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			ctx := &providers.NodeContext{NodeProperties: tt.properties}
			result := isRegistrationWithExistingUserAllowed(ctx)
			s.Equal(tt.expected, result)
		})
	}
}

func (s *UtilsTestSuite) TestResolveInputIdentifierByType() {
	tests := []struct {
		name      string
		ctx       *providers.NodeContext
		inputType string
		fallback  string
		expected  string
	}{
		{
			name: "Type found in NodeInputs",
			ctx: &providers.NodeContext{
				NodeInputs: []providers.Input{
					{Identifier: "customEmailIdentifier", Type: providers.InputTypeEmail},
				},
			},
			inputType: providers.InputTypeEmail,
			fallback:  "defaultEmail",
			expected:  "customEmailIdentifier",
		},
		{
			name: "Type not found, returns fallback",
			ctx: &providers.NodeContext{
				NodeInputs: []providers.Input{
					{Identifier: "phone", Type: "mobile"},
				},
			},
			inputType: providers.InputTypeEmail,
			fallback:  "defaultEmail",
			expected:  "defaultEmail",
		},
		{
			name: "Empty NodeInputs, returns fallback",
			ctx: &providers.NodeContext{
				NodeInputs: []providers.Input{},
			},
			inputType: providers.InputTypeEmail,
			fallback:  "defaultEmail",
			expected:  "defaultEmail",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			result := resolveInputIdentifierByType(tt.ctx, tt.inputType, tt.fallback)
			s.Equal(tt.expected, result)
		})
	}
}

func (s *UtilsTestSuite) TestIsCrossOUProvisioningAllowed() {
	tests := []struct {
		name       string
		properties map[string]interface{}
		expected   bool
	}{
		{
			name: "Property true",
			properties: map[string]interface{}{
				common.NodePropertyAllowCrossOUProvisioning: true,
			},
			expected: true,
		},
		{
			name: "Property false",
			properties: map[string]interface{}{
				common.NodePropertyAllowCrossOUProvisioning: false,
			},
			expected: false,
		},
		{
			name: "Property missing",
			properties: map[string]interface{}{
				"other": true,
			},
			expected: false,
		},
		{
			name: "Property invalid type",
			properties: map[string]interface{}{
				common.NodePropertyAllowCrossOUProvisioning: []string{"true"},
			},
			expected: false,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			ctx := &providers.NodeContext{NodeProperties: tt.properties}
			result := isCrossOUProvisioningAllowed(ctx)
			s.Equal(tt.expected, result)
		})
	}
}

func (s *UtilsTestSuite) TestValidateFederatedIdentifierConsistency() {
	tests := []struct {
		name                 string
		idpID                string
		attributeConfig      *providers.AttributeConfiguration
		noAttributeConfig    bool
		federatedIdentifiers map[string]interface{}
		existingIdentifiers  map[string]interface{}
		ctx                  *providers.NodeContext
		expectedValid        bool
	}{
		{
			name:                 "Nil federated identifiers returns true",
			federatedIdentifiers: nil,
			existingIdentifiers:  nil,
			ctx:                  &providers.NodeContext{},
			expectedValid:        true,
		},
		{
			name:                 "Empty federated identifiers returns true",
			federatedIdentifiers: map[string]interface{}{},
			existingIdentifiers:  map[string]interface{}{},
			ctx:                  &providers.NodeContext{},
			expectedValid:        true,
		},
		{
			name: "Email matches UserInputs returns true",
			federatedIdentifiers: map[string]interface{}{
				"email": "user@example.com",
				"sub":   "sub123",
			},
			existingIdentifiers: map[string]interface{}{},
			ctx: &providers.NodeContext{
				UserInputs: map[string]string{
					"email": "user@example.com",
				},
			},
			expectedValid: true,
		},
		{
			name: "Email mismatch with UserInputs returns false",
			federatedIdentifiers: map[string]interface{}{
				"email": "user1@example.com",
				"sub":   "sub123",
			},
			existingIdentifiers: map[string]interface{}{},
			ctx: &providers.NodeContext{
				UserInputs: map[string]string{
					"email": "user2@example.com",
				},
			},
			expectedValid: false,
		},
		{
			name: "Email matches RuntimeData returns true",
			federatedIdentifiers: map[string]interface{}{
				"email": "user@example.com",
				"sub":   "sub123",
			},
			existingIdentifiers: map[string]interface{}{},
			ctx: &providers.NodeContext{
				RuntimeData: map[string]string{
					"email": "user@example.com",
				},
			},
			expectedValid: true,
		},
		{
			name: "Email mismatch with RuntimeData returns false",
			federatedIdentifiers: map[string]interface{}{
				"email": "user1@example.com",
				"sub":   "sub123",
			},
			existingIdentifiers: map[string]interface{}{},
			ctx: &providers.NodeContext{
				RuntimeData: map[string]string{
					"email": "user2@example.com",
				},
			},
			expectedValid: false,
		},
		{
			name: "Email matches existing identifiers returns true",
			federatedIdentifiers: map[string]interface{}{
				"email": "user@example.com",
				"sub":   "sub123",
			},
			existingIdentifiers: map[string]interface{}{
				"email": "user@example.com",
			},
			ctx:           &providers.NodeContext{},
			expectedValid: true,
		},
		{
			name: "Email mismatch with existing identifiers returns false",
			federatedIdentifiers: map[string]interface{}{
				"email": "user1@example.com",
				"sub":   "sub123",
			},
			existingIdentifiers: map[string]interface{}{
				"email": "user2@example.com",
			},
			ctx:           &providers.NodeContext{},
			expectedValid: false,
		},
		{
			name: "Sub under its own name in RuntimeData, UserInputs or user attributes is not compared",
			federatedIdentifiers: map[string]interface{}{
				"email": "user@example.com",
				"sub":   "sub123",
			},
			existingIdentifiers: map[string]interface{}{
				"sub": "sub789",
			},
			ctx: &providers.NodeContext{
				RuntimeData: map[string]string{
					"sub": "sub456",
				},
				UserInputs: map[string]string{
					"sub": "sub456",
				},
			},
			expectedValid: true,
		},
		{
			name: "Empty UserInputs email is skipped",
			federatedIdentifiers: map[string]interface{}{
				"email": "user@example.com",
				"sub":   "sub123",
			},
			existingIdentifiers: map[string]interface{}{},
			ctx: &providers.NodeContext{
				UserInputs: map[string]string{
					"email": "",
				},
			},
			expectedValid: true,
		},
		{
			name: "Empty RuntimeData email is skipped",
			federatedIdentifiers: map[string]interface{}{
				"email": "user@example.com",
				"sub":   "sub123",
			},
			existingIdentifiers: map[string]interface{}{},
			ctx: &providers.NodeContext{
				RuntimeData: map[string]string{
					"email": "",
				},
			},
			expectedValid: true,
		},
		{
			name: "Missing email from UserInputs and RuntimeData is allowed",
			federatedIdentifiers: map[string]interface{}{
				"email": "user@example.com",
				"sub":   "sub123",
			},
			existingIdentifiers: map[string]interface{}{},
			ctx:                 &providers.NodeContext{},
			expectedValid:       true,
		},
		{
			name:  "Same connection and sub as an earlier external identity returns true",
			idpID: "idp-first",
			federatedIdentifiers: map[string]interface{}{
				"sub": "sub-first",
			},
			ctx: &providers.NodeContext{
				RuntimeData: map[string]string{
					common.RuntimeKeyExternalIdentity: externalIdentityEntry("idp-first", "sub-first",
						map[string]interface{}{"sub": "sub-first"}),
				},
			},
			expectedValid: true,
		},
		{
			name:  "Same connection with a different sub than an earlier external identity returns false",
			idpID: "idp-first",
			federatedIdentifiers: map[string]interface{}{
				"sub": "sub-second",
			},
			ctx: &providers.NodeContext{
				RuntimeData: map[string]string{
					common.RuntimeKeyExternalIdentity: externalIdentityEntry("idp-first", "sub-first",
						map[string]interface{}{"sub": "sub-first"}),
				},
			},
			expectedValid: false,
		},
		{
			name:  "Different connection with the same sub as an earlier external identity returns false",
			idpID: "idp-second",
			federatedIdentifiers: map[string]interface{}{
				"sub": "sub-first",
			},
			ctx: &providers.NodeContext{
				RuntimeData: map[string]string{
					common.RuntimeKeyExternalIdentity: externalIdentityEntry("idp-first", "sub-first",
						map[string]interface{}{"sub": "sub-first"}),
				},
			},
			expectedValid: false,
		},
		{
			name:  "Different connection and sub than an earlier external identity returns false",
			idpID: "idp-second",
			federatedIdentifiers: map[string]interface{}{
				"sub": "sub-second",
			},
			ctx: &providers.NodeContext{
				RuntimeData: map[string]string{
					common.RuntimeKeyExternalIdentity: externalIdentityEntry("idp-first", "sub-first",
						map[string]interface{}{"sub": "sub-first"}),
				},
			},
			expectedValid: false,
		},
		{
			name:  "Earlier external identity without a subject, as OpenID4VP sets it, is not compared by sub",
			idpID: "idp-first",
			federatedIdentifiers: map[string]interface{}{
				"sub": "sub-first",
			},
			ctx: &providers.NodeContext{
				RuntimeData: map[string]string{
					common.RuntimeKeyExternalIdentity: externalIdentityEntry("", "",
						map[string]interface{}{"sub": "did:example:wallet"}),
				},
			},
			expectedValid: true,
		},
		{
			name:  "Email mismatch with an earlier external identity's claims returns false",
			idpID: "idp-first",
			federatedIdentifiers: map[string]interface{}{
				"email": "second@example.com",
				"sub":   "sub-first",
			},
			ctx: &providers.NodeContext{
				RuntimeData: map[string]string{
					common.RuntimeKeyExternalIdentity: externalIdentityEntry("idp-first", "sub-first",
						map[string]interface{}{"email": "first@example.com"}),
				},
			},
			expectedValid: false,
		},
		{
			name: "Mismatch on the local attribute a custom linking attribute maps to returns false",
			attributeConfig: &providers.AttributeConfiguration{
				AccountLinking:     &providers.AccountLinking{Attributes: []string{"phone_number"}},
				UserTypeResolution: &providers.UserTypeResolution{Default: "customer"},
				UserTypeAttributeMappings: []providers.UserTypeAttributeMapping{{
					UserType: "customer",
					Attributes: []providers.AttributeMapping{
						{ExternalAttribute: "phone_number", LocalAttribute: "mobileNumber"},
					},
				}},
			},
			federatedIdentifiers: map[string]interface{}{
				"phone_number": "+15550001",
				"mobileNumber": "+15550001",
				"sub":          "sub123",
			},
			existingIdentifiers: map[string]interface{}{
				"mobileNumber": "+15550002",
			},
			ctx:           &providers.NodeContext{},
			expectedValid: false,
		},
		{
			name: "Match on the local attribute a custom linking attribute maps to returns true",
			attributeConfig: &providers.AttributeConfiguration{
				AccountLinking:     &providers.AccountLinking{Attributes: []string{"phone_number"}},
				UserTypeResolution: &providers.UserTypeResolution{Default: "customer"},
				UserTypeAttributeMappings: []providers.UserTypeAttributeMapping{{
					UserType: "customer",
					Attributes: []providers.AttributeMapping{
						{ExternalAttribute: "phone_number", LocalAttribute: "mobileNumber"},
					},
				}},
			},
			federatedIdentifiers: map[string]interface{}{
				"phone_number": "+15550001",
				"mobileNumber": "+15550001",
				"sub":          "sub123",
			},
			ctx: &providers.NodeContext{
				UserInputs: map[string]string{"mobileNumber": "+15550001"},
			},
			expectedValid: true,
		},
		{
			name: "Email mismatch is ignored when email is not a linking attribute",
			attributeConfig: &providers.AttributeConfiguration{
				AccountLinking: &providers.AccountLinking{Attributes: []string{"username"}},
			},
			federatedIdentifiers: map[string]interface{}{
				"email":    "user1@example.com",
				"username": "user1",
				"sub":      "sub123",
			},
			existingIdentifiers: map[string]interface{}{
				"email":    "user2@example.com",
				"username": "user1",
			},
			ctx:           &providers.NodeContext{},
			expectedValid: true,
		},
		{
			name:            "Email mismatch fails when the connection has no account linking",
			attributeConfig: &providers.AttributeConfiguration{},
			federatedIdentifiers: map[string]interface{}{
				"email": "user1@example.com",
				"sub":   "sub123",
			},
			existingIdentifiers: map[string]interface{}{
				"email": "user2@example.com",
			},
			ctx:           &providers.NodeContext{},
			expectedValid: false,
		},
		{
			name: "Email mismatch fails when the connection has no account-linking attributes",
			attributeConfig: &providers.AttributeConfiguration{
				AccountLinking: &providers.AccountLinking{},
			},
			federatedIdentifiers: map[string]interface{}{
				"email": "user1@example.com",
				"sub":   "sub123",
			},
			existingIdentifiers: map[string]interface{}{
				"email": "user2@example.com",
			},
			ctx:           &providers.NodeContext{},
			expectedValid: false,
		},
		{
			name:              "Missing federated email passes when the connection has no attribute configuration",
			noAttributeConfig: true,
			federatedIdentifiers: map[string]interface{}{
				"sub": "sub123",
			},
			existingIdentifiers: map[string]interface{}{
				"email": "user2@example.com",
			},
			ctx:           &providers.NodeContext{},
			expectedValid: true,
		},
		{
			name:              "Email mismatch fails when the connection has no attribute configuration",
			noAttributeConfig: true,
			federatedIdentifiers: map[string]interface{}{
				"email": "user1@example.com",
				"sub":   "sub123",
			},
			existingIdentifiers: map[string]interface{}{
				"email": "user2@example.com",
			},
			ctx:           &providers.NodeContext{},
			expectedValid: false,
		},
		{
			name:              "Matching email passes when the connection has no attribute configuration",
			noAttributeConfig: true,
			federatedIdentifiers: map[string]interface{}{
				"email": "user1@example.com",
				"sub":   "sub123",
			},
			existingIdentifiers: map[string]interface{}{
				"email": "user1@example.com",
			},
			ctx:           &providers.NodeContext{},
			expectedValid: true,
		},
		{
			name:            "Sub mismatch still fails when the connection has no account linking",
			idpID:           "idp-first",
			attributeConfig: &providers.AttributeConfiguration{},
			federatedIdentifiers: map[string]interface{}{
				"sub": "sub-second",
			},
			ctx: &providers.NodeContext{
				RuntimeData: map[string]string{
					common.RuntimeKeyExternalIdentity: externalIdentityEntry("idp-first", "sub-first", nil),
				},
			},
			expectedValid: false,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			// Unless a case says otherwise, the connection links on email, as seeded connections do.
			attributeConfig := tt.attributeConfig
			if attributeConfig == nil && !tt.noAttributeConfig {
				attributeConfig = &providers.AttributeConfiguration{
					AccountLinking: &providers.AccountLinking{Attributes: []string{"email"}},
				}
			}
			idpDTO := &providers.IDPDTO{ID: tt.idpID, AttributeConfiguration: attributeConfig}
			valid := validateFederatedIdentifierConsistency(tt.ctx, idpDTO, tt.federatedIdentifiers,
				tt.existingIdentifiers)
			s.Equal(tt.expectedValid, valid)
		})
	}
}

// externalIdentityEntry encodes an external identity the way the federated executors set it.
func externalIdentityEntry(idpID, sub string, claims map[string]interface{}) string {
	encoded, err := json.Marshal(core.ExternalIdentity{IdpID: idpID, Sub: sub, Claims: claims})
	if err != nil {
		panic(err)
	}
	return string(encoded)
}

<<<<<<< HEAD
// externalSub reads the subject back from the external identity entry.
func externalSub(runtimeData map[string]string) string {
	if identity := core.GetExternalIdentity(runtimeData); identity != nil {
		return identity.Sub
	}
	return ""
=======
func (s *UtilsTestSuite) TestResolveAndSetMappedAuthorizationTargets_ExpandsSessionGroupsOnce() {
	mockIDPService := idpmock.NewIDPServiceInterfaceMock(s.T())
	mockIDPService.On("GetIdentityProvider", mock.Anything, "idp-123").Return(&providers.IDPDTO{
		ID: "idp-123",
		AttributeConfiguration: &providers.AttributeConfiguration{
			Sync: &providers.SyncConfiguration{GroupsAndRoles: providers.SyncModeSessionOnly},
		},
	}, (*tidcommon.ServiceError)(nil))
	mockIDPService.On("ResolveDirectAuthorizationTargets", mock.Anything, mock.Anything, mock.Anything).
		Return([]providers.AuthorizationTarget{{Type: providers.AuthorizationTargetGroup, ID: "child"}}, nil,
			(*tidcommon.ServiceError)(nil))
	mockEntityProvider := entityprovidermock.NewEntityProviderInterfaceMock(s.T())
	mockEntityProvider.On("GetTransitiveGroupAncestors", mock.Anything, "child").Return([]string{"parent"}, nil).Once()
	execResp := &providers.ExecutorResponse{}

	_, _, err := resolveAndSetMappedAuthorizationTargets(context.Background(), execResp, mockIDPService,
		mockEntityProvider, "idp-123", nil, log.GetLogger())

	s.NoError(err)
	s.Equal("child", execResp.RuntimeData[common.RuntimeKeyMappedGroupIDs])
	s.Equal("child parent", execResp.RuntimeData[common.RuntimeKeySessionGroupIDs])
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
}

// externalClaim reads one claim back from the external identity entry.
func externalClaim(runtimeData map[string]string, name string) string {
	value, _ := core.GetExternalClaim(runtimeData, name)
	return value
}

// Claims are stored only inside the external identity entry, so a claim sharing a name with flow
// control state never lands under that name.
func (s *UtilsTestSuite) TestSetExternalIdentity_KeepsClaimsOutOfFlowState() {
	execResp := &providers.ExecutorResponse{RuntimeData: map[string]string{}}

	err := setExternalIdentity(execResp, &providers.IDPDTO{ID: "idp-1"}, "sub-123", map[string]interface{}{
		"sub":                             "sub-123",
		"email":                           "user@example.com",
		"groups":                          []interface{}{"eng", "ops"},
		userAttributeUserID:               "victim-id",
		ouIDKey:                           "other-ou",
		categoryTypeKey:                   "admin",
		common.RuntimeKeyEntityState:      "exists",
		common.RuntimeKeyExternalIdentity: "forged",
	})

	s.NoError(err)
	s.Len(execResp.RuntimeData, 1)
	identity := core.GetExternalIdentity(execResp.RuntimeData)
	s.NotNil(identity)
	s.Equal("idp-1", identity.IdpID)
	s.Equal("sub-123", identity.Sub)
	s.Equal([]interface{}{"eng", "ops"}, identity.Claims["groups"])
	s.Equal("victim-id", identity.Claims[userAttributeUserID])
}

// Token metadata describes the token, not the user, so it is never kept as a claim. The sub claim
// is dropped only when it is set as the subject, and the caller's map is left untouched.
func (s *UtilsTestSuite) TestSetExternalIdentity_DropsTokenMetadata() {
	claims := map[string]interface{}{
		"sub": "sub-123", "aud": "client", "exp": float64(1), "iat": float64(1), "nbf": float64(1),
		"iss": "https://idp", "jti": "j", "at_hash": "a", "c_hash": "c", "azp": "client", "nonce": "n",
		"email": "user@example.com",
	}
	execResp := &providers.ExecutorResponse{}

	s.NoError(setExternalIdentity(execResp, &providers.IDPDTO{ID: "idp-1"}, "sub-123", claims))

	identity := core.GetExternalIdentity(execResp.RuntimeData)
	s.Equal("sub-123", identity.Sub)
	s.Equal(map[string]interface{}{"email": "user@example.com"}, identity.Claims)
	s.Len(claims, 12)

	s.NoError(setExternalIdentity(execResp, nil, "", map[string]interface{}{"sub": "holder"}))
	s.Equal("holder", core.GetExternalIdentity(execResp.RuntimeData).Claims["sub"])
}

// A connection's attributes sync mode is recorded with the identity, its default when unset. A credential
// issuer has none.
func (s *UtilsTestSuite) TestSetExternalIdentity_RecordsTheAttributesSyncMode() {
	execResp := &providers.ExecutorResponse{}
	connection := &providers.IDPDTO{ID: "idp-1", AttributeConfiguration: &providers.AttributeConfiguration{
		Sync: &providers.SyncConfiguration{Attributes: providers.SyncModeSessionOnly},
	}}

	s.NoError(setExternalIdentity(execResp, connection, "sub-123", nil))
	s.Equal(providers.SyncModeSessionOnly, core.GetExternalIdentity(execResp.RuntimeData).AttributesSync)

	s.NoError(setExternalIdentity(execResp, &providers.IDPDTO{ID: "idp-1"}, "sub-123", nil))
	s.Equal(providers.SyncModeOverrideReceived, core.GetExternalIdentity(execResp.RuntimeData).AttributesSync)

	s.NoError(setExternalIdentity(execResp, nil, "", map[string]interface{}{"email": "holder@example.com"}))
	s.Empty(core.GetExternalIdentity(execResp.RuntimeData).AttributesSync)
}

// Only a login at an identity provider, which names the connection and the subject, marks a
// federated login completed. An OpenID4VP presentation names neither and leaves no mark.
func (s *UtilsTestSuite) TestSetExternalIdentity_MarksFederatedLoginCompleted() {
	execResp := &providers.ExecutorResponse{}
	s.NoError(setExternalIdentity(execResp, nil, "", map[string]interface{}{"sub": "holder"}))
	s.Empty(execResp.SharedRuntimeData)

	s.NoError(setExternalIdentity(execResp, &providers.IDPDTO{ID: "idp-1"}, "sub-123", nil))
	s.Equal(map[string]string{common.RuntimeKeyFederatedLoginCompleted: dataValueTrue},
		execResp.SharedRuntimeData)
}

// A later sign-in replaces the earlier entry whole, so claims from two providers never mix.
func (s *UtilsTestSuite) TestSetExternalIdentity_ReplacesEarlierEntry() {
	execResp := &providers.ExecutorResponse{RuntimeData: map[string]string{
		common.RuntimeKeyExternalIdentity: externalIdentityEntry("idp-first", "sub-first",
			map[string]interface{}{"given_name": "First"}),
	}}

	err := setExternalIdentity(execResp, &providers.IDPDTO{ID: "idp-second"}, "sub-second",
		map[string]interface{}{"email": "second@example.com"})

	s.NoError(err)
	identity := core.GetExternalIdentity(execResp.RuntimeData)
	s.Equal("idp-second", identity.IdpID)
	s.Equal(map[string]interface{}{"email": "second@example.com"}, identity.Claims)
}

// setFederatedEntityState records whether the federated identity resolved to one user, several or
// none.
func (s *UtilsTestSuite) TestSetFederatedEntityState() {
	tests := []struct {
		name      string
		ref       *providers.EntityReference
		svcErr    *tidcommon.ServiceError
		wantState string
	}{
		{name: "one user", ref: &providers.EntityReference{EntityID: "user-1"}, wantState: entityStateExists},
		{name: "no user", svcErr: &authnprovidermgr.ErrorUserNotFound, wantState: entityStateNotExists},
		{name: "several users", svcErr: &authnprovidermgr.ErrorAmbiguousUser, wantState: entityStateAmbiguous},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
<<<<<<< HEAD
			authnProvider := managermock.NewAuthnProviderManagerMock(s.T())
			authnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
				Return(newAuthenticatedAuthUser(), tc.ref, tc.svcErr)
			execResp := &providers.ExecutorResponse{
				AuthUser:    newAuthenticatedAuthUser(),
				RuntimeData: map[string]string{},
=======
			s.Require().NoError(config.InitializeServerRuntime(s.T().TempDir(), &config.Config{
				Group: config.GroupConfig{Store: tc.groupStore},
				Role:  config.RoleConfig{Store: tc.roleStore},
			}))
			defer config.ResetServerRuntime()

			mockIDPService := idpmock.NewIDPServiceInterfaceMock(s.T())
			mockIDPService.On("GetIdentityProvider", mock.Anything, "idp-123").Return(&providers.IDPDTO{
				ID: "idp-123",
				AttributeConfiguration: &providers.AttributeConfiguration{
					Sync: &providers.SyncConfiguration{GroupsAndRoles: providers.SyncModeNoSync},
				},
			}, (*tidcommon.ServiceError)(nil))
			mockIDPService.On("ResolveDirectAuthorizationTargets", mock.Anything, mock.Anything, mock.Anything).
				Return([]providers.AuthorizationTarget{
					{Type: providers.AuthorizationTargetGroup, ID: "child"},
					{Type: providers.AuthorizationTargetRole, ID: "role-1"},
				}, nil, (*tidcommon.ServiceError)(nil))
			mockEntityProvider := entityprovidermock.NewEntityProviderInterfaceMock(s.T())
			if tc.expandsAncestor {
				mockEntityProvider.On("GetTransitiveGroupAncestors", mock.Anything, "child").
					Return([]string{"parent"}, nil).Once()
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
			}

			setFederatedEntityState(s.T().Context(), execResp, authnProvider)

			s.Equal(tc.wantState, execResp.RuntimeData[common.RuntimeKeyEntityState])
		})
	}
}

func (s *UtilsTestSuite) TestStatedHold_StatesOnlyTheManagerHoldCodes() {
	s.Nil(statedHold(nil))
	s.Nil(statedHold(&tidcommon.ErrorUnauthorized))
	s.Equal(&ErrAccountLocked, statedHold(&authnprovidermgr.ErrorAccountLocked))
	s.Equal(&ErrAccountSuspended, statedHold(&authnprovidermgr.ErrorAccountSuspended))
}

func (s *UtilsTestSuite) TestStatedDecision_StatesOnlyANamedHold() {
	s.Nil(statedDecision(providers.AccessDecision{}))
	s.Nil(statedDecision(providers.AccessDecision{Admitted: true}))
	s.Equal(&ErrAccountLocked, statedDecision(providers.AccessDecision{Reason: providers.AccessRefusalReasonLocked}))
	s.Equal(&ErrAccountSuspended,
		statedDecision(providers.AccessDecision{Reason: providers.AccessRefusalReasonSuspended}))
}

// Evidence that has no pin is an error rather than an absent proof.
func (s *UtilsTestSuite) TestCorruptVerificationEvidenceIsAnError() {
	for _, raw := range []string{"{", `{"passed":true}`} {
		_, err := pinnedVerificationEvidence(&providers.NodeContext{
			SharedRuntimeData: map[string]string{common.RuntimeKeyAttributeVerificationEvidence: raw}})
		s.Error(err, raw)
	}
	proof, err := pinnedVerificationEvidence(&providers.NodeContext{})
	s.NoError(err)
	s.Nil(proof)
}

// newVerificationTestFactory returns a flow factory over a fresh server runtime.
func newVerificationTestFactory(t *testing.T) core.FlowFactoryInterface {
	if err := config.InitializeServerRuntime(t.TempDir(), &config.Config{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(config.ResetServerRuntime)
	factory, _ := core.Initialize(cache.Initialize(config.GetServerRuntime().Config.Cache, "verification-test"))
	return factory
}

// verificationEvidenceData returns shared runtime data holding the given evidence.
func verificationEvidenceData(t *testing.T, proof *verificationEvidence) map[string]string {
	t.Helper()
	data, err := sharedVerificationEvidence(*proof)
	require.NoError(t, err)
	return data
}

// deliveredTo encodes the recipients as senders record them.
func deliveredTo(t *testing.T, recipients ...string) string {
	encoded, err := json.Marshal(recipients)
	require.NoError(t, err)
	return string(encoded)
}

// emailPin is a pinned email contact for user-a.
func emailPin() *providers.AttributeVerificationPin {
	return &providers.AttributeVerificationPin{Subject: "user-a", Attribute: "email",
		Value: "User@example.com", Channel: providers.VerificationChannelEmail}
}

// evidenceIn decodes the evidence a response wrote to shared runtime data.
func evidenceIn(t *testing.T, shared map[string]string) *verificationEvidence {
	t.Helper()
	proof, err := pinnedVerificationEvidence(&providers.NodeContext{SharedRuntimeData: shared})
	require.NoError(t, err)
	require.NotNil(t, proof)
	return proof
}

// testPinnedMobile is the number a mobile verification test pins.
const testPinnedMobile = "+94714627887"

// mobilePin is a pinned mobile contact for user-a.
func mobilePin() *providers.AttributeVerificationPin {
	return &providers.AttributeVerificationPin{Subject: "user-a", Attribute: "mobile_number",
		Value: testPinnedMobile, Channel: providers.VerificationChannelSMS}
}

func (suite *UtilsTestSuite) TestTakeSessionValues() {
	suite.Nil(takeSessionValues(map[string]interface{}{"sub": "s"}))

	claims := map[string]interface{}{"sub": "s", authnprovidercm.ClaimSessionValues: nil}
	suite.Equal(&authnprovidercm.SessionValues{}, takeSessionValues(claims))
	suite.NotContains(claims, authnprovidercm.ClaimSessionValues)
}

// Writing nothing clears what an earlier sign-in kept to the session.
func (suite *UtilsTestSuite) TestWriteSessionValues_ClearsWithNil() {
	execResp := &providers.ExecutorResponse{}
	suite.Require().NoError(writeSessionValues(execResp, &authnprovidercm.SessionValues{
		Attributes:            map[string]interface{}{"email": "a@example.com"},
		GroupIDs:              []string{"group-a"},
		GroupIDsWithAncestors: []string{"group-a", "parent-a"},
		RoleIDs:               []string{"role-a"},
		Permissions: []providers.AuthorizationTarget{
			{Type: providers.AuthorizationTargetPermission, ResourceServerID: "rs-1", Permission: "read"},
		},
<<<<<<< HEAD
	}))
	suite.Equal(map[string]interface{}{"email": "a@example.com"}, getSessionAttributes(execResp.RuntimeData))
	suite.Equal("group-a", execResp.RuntimeData[common.RuntimeKeySessionDirectGroupIDs])
	suite.NotEqual("[]", execResp.RuntimeData[common.RuntimeKeyMappedPermissions])
=======
	}, tc.idpErr)
	if tc.idpErr == nil {
		expectEntityReferenceResolved(authn, authUser)
		idps.On("ResolveDirectAuthorizationTargets", mock.Anything, mock.Anything, mock.Anything).
			Return(nil, nil, (*tidcommon.ServiceError)(nil))
	}
	if tc.wantSync {
		entities.On("SyncFederatedEntity", mock.Anything, "local-user-123", providers.FederatedEntitySync{
			AttributesByType: map[string]map[string]interface{}{"Person": {"email": "new@example.com"}},
		}).Return(nil, tc.syncErr).Once()
	}
	ctx := &providers.NodeContext{
		Context:        context.Background(),
		ExecutionID:    "flow-123",
		FlowType:       tc.flowType,
		UserInputs:     map[string]string{"code": "auth_code_123"},
		NodeProperties: map[string]interface{}{"idpId": "idp-123", "allowRegistrationWithExistingUser": true},
	}
	execResp := &providers.ExecutorResponse{AdditionalData: map[string]string{}, RuntimeData: map[string]string{}}
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	suite.Require().NoError(writeSessionValues(execResp, nil))
	suite.Nil(getSessionAttributes(execResp.RuntimeData))
	groups, roles := getSessionGroupAndRoleIDs(execResp.RuntimeData)
	suite.Empty(groups)
	suite.Empty(roles)
	suite.Empty(execResp.RuntimeData[common.RuntimeKeySessionDirectGroupIDs])
	suite.Equal("[]", execResp.RuntimeData[common.RuntimeKeyMappedPermissions])
}

func (suite *UtilsTestSuite) TestStatedHold_FederatedSyncFailed() {
	suite.Equal(&ErrFederatedUserSyncFailed, statedHold(&authnprovidermgr.ErrorFederatedSyncFailed))
}

func (suite *UtilsTestSuite) TestStatedHold_TokenRequestRejected() {
	suite.Equal(&ErrInvalidOAuthCode, statedHold(&authnprovidermgr.ErrorTokenRequestRejected))
}

func (s *UtilsTestSuite) TestFederatedSignInMetadata_DefersSyncInRegistrationAndOnboarding() {
	cases := map[providers.FlowType]bool{
		providers.FlowTypeAuthentication: false,
		providers.FlowTypeRegistration:   true,
		providers.FlowTypeUserOnboarding: true,
	}
	for flowType, deferred := range cases {
		metadata := federatedSignInMetadata(&providers.NodeContext{FlowType: flowType})
		s.Equal(deferred, metadata.DeferSync, string(flowType))
	}
}
