// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"testing"

	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/notification/common"
	"github.com/thunder-id/thunderid/internal/system/cmodels"
	"github.com/thunder-id/thunderid/internal/system/config"
)

type ClientFactoryTestSuite struct {
	suite.Suite
	factory ClientFactoryInterface
}

func TestClientFactoryTestSuite(t *testing.T) {
	suite.Run(t, new(ClientFactoryTestSuite))
}

func (suite *ClientFactoryTestSuite) SetupSuite() {
	testConfig := &config.Config{
		Crypto: config.CryptoConfig{
			Encryption: engineconfig.EncryptionConfig{
				Key: "0579f866ac7c9273580d0ff163fa01a7b2401a7ff3ddc3e3b14ae3136fa6025e",
			},
		},
	}
	err := config.InitializeServerRuntime("", testConfig)
	if err != nil {
		suite.T().Fatalf("Failed to initialize server runtime: %v", err)
	}
}

func (suite *ClientFactoryTestSuite) SetupTest() {
	suite.factory = newClientFactory(privateAllowed)
}

func (suite *ClientFactoryTestSuite) TestNewNotificationClientFactory() {
	provider := newClientFactory(privateAllowed)

	suite.NotNil(provider)
	suite.Implements((*ClientFactoryInterface)(nil), provider)
}

func (suite *ClientFactoryTestSuite) TestGetClient() {
	cases := []struct {
		name     string
		sender   common.NotificationSenderDTO
		expected string
	}{
		{
			name: "twilio",
			sender: common.NotificationSenderDTO{
				Name:     "Test Twilio",
				Type:     common.NotificationSenderTypeMessage,
				Provider: common.NotificationProviderTypeTwilio,
				Properties: []cmodels.Property{
					createTestProperty("account_sid", "AC00112233445566778899aabbccddeeff", true),
					createTestProperty("auth_token", "test-token", true),
					createTestProperty("sender_id", "+15551234567", false),
				},
			},
			expected: "Test Twilio",
		},
		{
			name: "vonage",
			sender: common.NotificationSenderDTO{
				Name:     "Test Vonage",
				Type:     common.NotificationSenderTypeMessage,
				Provider: common.NotificationProviderTypeVonage,
				Properties: []cmodels.Property{
					createTestProperty("api_key", "test-key", true),
					createTestProperty("api_secret", "test-secret", true),
					createTestProperty("sender_id", "TestSender", false),
				},
			},
			expected: "Test Vonage",
		},
		{
			name: "custom",
			sender: common.NotificationSenderDTO{
				Name:     "Test Custom",
				Type:     common.NotificationSenderTypeMessage,
				Provider: common.NotificationProviderTypeCustom,
				Properties: []cmodels.Property{
					createTestProperty("url", "https://api.example.com/sms", false),
					createTestProperty("http_method", "POST", false),
					createTestProperty("content_type", "JSON", false),
				},
			},
			expected: "Test Custom",
		},
		{
			name: "smtp",
			sender: common.NotificationSenderDTO{
				Name:     "Test SMTP",
				Type:     common.NotificationSenderTypeEmail,
				Provider: common.NotificationProviderTypeSMTP,
				Properties: []cmodels.Property{
					createTestProperty(common.SMTPPropKeyHost, "smtp.example.com", false),
					createTestProperty(common.SMTPPropKeyPort, "587", false),
					createTestProperty(common.SMTPPropKeyFromAddress, "noreply@example.com", false),
				},
			},
			expected: "Test SMTP",
		},
		{
			name: "email_http",
			sender: common.NotificationSenderDTO{
				Name:     "Test HTTP Email Provider",
				Type:     common.NotificationSenderTypeEmail,
				Provider: common.NotificationProviderTypeCustom,
				Properties: []cmodels.Property{
					createTestProperty(common.CustomPropKeyURL, "https://notify.example.com/email", false),
				},
			},
			expected: "Test HTTP Email Provider",
		},
	}

	for _, tc := range cases {
		suite.T().Run(tc.name, func(t *testing.T) {
			client, err := suite.factory.GetClient(context.Background(), tc.sender)
			suite.Nil(err)
			suite.NotNil(client)
			suite.Equal(tc.expected, client.GetName())
		})
	}
}

func (suite *ClientFactoryTestSuite) TestGetClientWithError() {
	makeInvalidSecretProps := func(propName string) []cmodels.Property {
		jsonStr := `[{"name":"` + propName + `","value":"not-encrypted-value","isSecret":true}` + `]`
		props, err := cmodels.DeserializePropertiesFromJSON(jsonStr)
		if err != nil {
			return []cmodels.Property{}
		}
		return props
	}

	cases := []struct {
		name   string
		sender common.NotificationSenderDTO
	}{
		{
			name: "twilio_decryption_error",
			sender: common.NotificationSenderDTO{
				Name:     "Bad Twilio",
				Type:     common.NotificationSenderTypeMessage,
				Provider: common.NotificationProviderTypeTwilio,
				// account_sid is required and marked secret but value will fail decryption
				Properties: append(makeInvalidSecretProps("account_sid"),
					createTestProperty("auth_token", "test-token", true)),
			},
		},
		{
			name: "vonage_decryption_error",
			sender: common.NotificationSenderDTO{
				Name:     "Bad Vonage",
				Type:     common.NotificationSenderTypeMessage,
				Provider: common.NotificationProviderTypeVonage,
				Properties: append(makeInvalidSecretProps("api_key"),
					createTestProperty("api_secret", "test-secret", true)),
			},
		},
		{
			name: "custom_decryption_error",
			sender: common.NotificationSenderDTO{
				Name:     "Bad Custom",
				Type:     common.NotificationSenderTypeMessage,
				Provider: common.NotificationProviderTypeCustom,
				// url is secret here and invalid ciphertext
				Properties: makeInvalidSecretProps("url"),
			},
		},
	}

	for _, tc := range cases {
		suite.T().Run(tc.name, func(t *testing.T) {
			client, err := suite.factory.GetClient(context.Background(), tc.sender)
			suite.NotNil(err)
			if err != nil {
				suite.Equal(tidcommon.InternalServerError.Code, err.Code)
			}
			suite.Nil(client)
		})
	}
}

func (suite *ClientFactoryTestSuite) TestGetClient_InvalidProvider() {
	sender := common.NotificationSenderDTO{
		Name:     "Test Sender",
		Provider: "invalid-provider",
	}

	client, err := suite.factory.GetClient(context.Background(), sender)

	suite.Nil(client)
	suite.NotNil(err)
	suite.Equal(ErrorInvalidProvider.Code, err.Code)
}

func createTestProperty(name, value string, isSecret bool) cmodels.Property {
	prop, _ := cmodels.NewProperty(name, value, isSecret)
	return *prop
}
