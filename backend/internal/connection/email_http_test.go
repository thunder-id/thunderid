// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package connection

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/connection/httpconnection"
	"github.com/thunder-id/thunderid/internal/notification"
	ncommon "github.com/thunder-id/thunderid/internal/notification/common"
	"github.com/thunder-id/thunderid/internal/system/cmodels"
	"github.com/thunder-id/thunderid/internal/system/outboundauth"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/tests/mocks/idp/idpmock"
	"github.com/thunder-id/thunderid/tests/mocks/notification/notificationmock"
)

type EmailHTTPTestSuite struct {
	suite.Suite
	handler   *handler
	mockIDP   *idpmock.IDPServiceInterfaceMock
	mockNotif *notificationmock.NotificationSenderMgtSvcInterfaceMock
}

func TestEmailHTTPSuite(t *testing.T) {
	suite.Run(t, new(EmailHTTPTestSuite))
}

func (s *EmailHTTPTestSuite) SetupTest() {
	s.handler, s.mockIDP, s.mockNotif = newConnectionTestHandler(s.T())
}

func (s *EmailHTTPTestSuite) TestToSenderDTOMapsFields() {
	dto, err := emailHTTPToSenderDTO(emailHTTPConnectionRequest{
		Name: "Notify", Description: "Notification service", OUID: "ou-1",
		URL:     "https://notify.example.com/email",
		Headers: []httpconnection.Header{{Name: "Accept", Value: "application/json, text/plain"}},
		Authentication: &outboundauth.Authentication{
			Type: string(outboundauth.TypeBearer), Properties: map[string]string{"token": "secret"},
		},
		FromAddress: "no-reply@example.com", FromName: "Example",
	})
	s.Require().NoError(err)
	s.Equal(ncommon.NotificationSenderTypeEmail, dto.Type)
	s.Equal(ncommon.NotificationProviderTypeCustom, dto.Provider)
	s.Equal("ou-1", dto.OUID)

	values, err := propertyValues(dto.Properties)
	s.Require().NoError(err)
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	s.ElementsMatch([]string{ncommon.CustomPropKeyURL, ncommon.EmailHTTPPropKeyHeaders,
		ncommon.EmailHTTPPropKeyFromAddress, ncommon.EmailHTTPPropKeyFromName,
		outboundauth.PropertyKeyType, "authentication_token"}, names)
	s.Equal("https://notify.example.com/email", values[ncommon.CustomPropKeyURL])
	s.JSONEq(`[{"name":"Accept","value":"application/json, text/plain"}]`, values[ncommon.EmailHTTPPropKeyHeaders])
	s.Equal("no-reply@example.com", values[ncommon.EmailHTTPPropKeyFromAddress])
	s.Equal("Example", values[ncommon.EmailHTTPPropKeyFromName])
	s.Equal(string(outboundauth.TypeBearer), values[outboundauth.PropertyKeyType])
}

func (s *EmailHTTPTestSuite) TestToSenderDTOOmitsEmptyOptionalFields() {
	dto, err := emailHTTPToSenderDTO(emailHTTPConnectionRequest{
		Name: "Notify", URL: "https://notify.example.com/email",
	})
	s.Require().NoError(err)

	values, err := propertyValues(dto.Properties)
	s.Require().NoError(err)
	s.Equal(map[string]string{ncommon.CustomPropKeyURL: "https://notify.example.com/email"}, values)
}

func (s *EmailHTTPTestSuite) TestToSenderDTORefusesCredentialOverPlainHTTP() {
	_, err := emailHTTPToSenderDTO(emailHTTPConnectionRequest{
		Name: "Notify", URL: "http://notify.example.com/email",
		Authentication: apiKeyAuthentication(map[string]string{"X-Api-Key": "secret"}),
	})
	s.True(errors.Is(err, errInvalidEndpointAuthentication))

	svcErr := senderMappingServiceError(err)
	s.Equal(notification.ErrorInvalidRequestFormat.Code, svcErr.Code)
	s.Contains(svcErr.ErrorDescription.DefaultValue, "HTTPS is required")
	s.NotContains(svcErr.ErrorDescription.DefaultValue, "secret")
}

func (s *EmailHTTPTestSuite) TestToSenderDTORefusesHeaderRepeatingAuthentication() {
	_, err := emailHTTPToSenderDTO(emailHTTPConnectionRequest{
		Name: "Notify", URL: "https://notify.example.com/email",
		Headers:        []httpconnection.Header{{Name: "x-api-key", Value: "other"}},
		Authentication: apiKeyAuthentication(map[string]string{"X-Api-Key": "secret"}),
	})
	s.True(errors.Is(err, errInvalidEndpointAuthentication))
}

// A header is checked against the authentication the update ends with, so one that repeats the stored
// API key header is refused even when the update leaves the authentication out.
func (s *EmailHTTPTestSuite) TestUpdateRefusesHeaderRepeatingTheKeptAuthentication() {
	existing, err := emailHTTPToSenderDTO(emailHTTPConnectionRequest{
		URL:            "https://notify.example.com/email",
		Authentication: apiKeyAuthentication(map[string]string{"X-Tenant-Key": "secret"}),
	})
	s.Require().NoError(err)
	incoming, err := emailHTTPUpdateToSenderDTO(emailHTTPConnectionRequest{
		URL:     "https://notify.example.com/email",
		Headers: []httpconnection.Header{{Name: "x-tenant-key", Value: "other"}},
	})
	s.Require().NoError(err)

	_, err = mergeEmailHTTPProperties(incoming.Properties, existing.Properties)
	s.True(errors.Is(err, errInvalidEndpointAuthentication), "got %v", err)
}

func (s *EmailHTTPTestSuite) TestUpdateRetainsMaskedCredentialWhileURLUnchanged() {
	existing, err := emailHTTPToSenderDTO(emailHTTPConnectionRequest{
		URL: "https://notify.example.com/email", FromAddress: "no-reply@example.com",
		Authentication: apiKeyAuthentication(map[string]string{"X-Api-Key": "secret"}),
	})
	s.Require().NoError(err)
	incoming, err := emailHTTPUpdateToSenderDTO(emailHTTPConnectionRequest{
		URL: "https://notify.example.com/email", FromAddress: "alerts@example.com",
		Authentication: apiKeyAuthentication(map[string]string{"X-Api-Key": "******"}),
	})
	s.Require().NoError(err)

	merged, err := mergeEmailHTTPProperties(incoming.Properties, existing.Properties)
	s.Require().NoError(err)
	config, err := outboundauth.FromProperties(merged)
	s.Require().NoError(err)
	s.Equal(map[string]string{"X-Api-Key": "secret"}, config.Properties)
	values, err := propertyValues(merged)
	s.Require().NoError(err)
	s.Equal("alerts@example.com", values[ncommon.EmailHTTPPropKeyFromAddress])
}

func (s *EmailHTTPTestSuite) TestUpdateWithoutAuthenticationRetainsCredentialWhileURLUnchanged() {
	existing, err := emailHTTPToSenderDTO(emailHTTPConnectionRequest{
		URL:            "https://notify.example.com/email",
		Authentication: apiKeyAuthentication(map[string]string{"X-Api-Key": "secret"}),
	})
	s.Require().NoError(err)
	incoming, err := emailHTTPUpdateToSenderDTO(emailHTTPConnectionRequest{URL: "https://notify.example.com/email"})
	s.Require().NoError(err)

	merged, err := mergeEmailHTTPProperties(incoming.Properties, existing.Properties)
	s.Require().NoError(err)
	config, err := outboundauth.FromProperties(merged)
	s.Require().NoError(err)
	s.Equal(outboundauth.TypeAPIKey, config.Type)
	s.Equal(map[string]string{"X-Api-Key": "secret"}, config.Properties)
}

func (s *EmailHTTPTestSuite) TestUpdateKeepsAnOmittedOrMaskedSecretForTheSameMethodFields() {
	basic := func(username, password string) *outboundauth.Authentication {
		return &outboundauth.Authentication{Type: string(outboundauth.TypeBasic), Properties: map[string]string{
			"username": username, "password": password,
		}}
	}
	bearer := func(token string) *outboundauth.Authentication {
		return &outboundauth.Authentication{Type: string(outboundauth.TypeBearer), Properties: map[string]string{
			"token": token,
		}}
	}
	kept := map[string]string{"username": "relay", "password": "secret"}
	for name, test := range map[string]struct {
		stored, update *outboundauth.Authentication
		want           map[string]string
	}{
		"omitted password": {basic("relay", "secret"), basic("relay", ""), kept},
		"masked password":  {basic("relay", "secret"), basic("relay", "******"), kept},
		"omitted token":    {bearer("secret"), bearer(""), map[string]string{"token": "secret"}},
		"masked token":     {bearer("secret"), bearer("******"), map[string]string{"token": "secret"}},
	} {
		s.Run(name, func() {
			existing, err := emailHTTPToSenderDTO(emailHTTPConnectionRequest{
				URL: "https://notify.example.com/email", Authentication: test.stored,
			})
			s.Require().NoError(err)
			incoming, err := emailHTTPUpdateToSenderDTO(emailHTTPConnectionRequest{
				URL: "https://notify.example.com/email", Authentication: test.update,
			})
			s.Require().NoError(err)

			merged, err := mergeEmailHTTPProperties(incoming.Properties, existing.Properties)
			s.Require().NoError(err)
			config, err := outboundauth.FromProperties(merged)
			s.Require().NoError(err)
			s.Equal(test.want, config.Properties)
		})
	}
}

func (s *EmailHTTPTestSuite) TestUpdateRefusesAMissingSecretItCannotKeep() {
	stored := &outboundauth.Authentication{Type: string(outboundauth.TypeBasic), Properties: map[string]string{
		"username": "relay", "password": "secret",
	}}
	existing, err := emailHTTPToSenderDTO(emailHTTPConnectionRequest{
		URL: "https://notify.example.com/email", Authentication: stored,
	})
	s.Require().NoError(err)

	for name, update := range map[string]*outboundauth.Authentication{
		"changed username, omitted password": {Type: string(outboundauth.TypeBasic), Properties: map[string]string{
			"username": "other",
		}},
		"changed username, masked password": {Type: string(outboundauth.TypeBasic), Properties: map[string]string{
			"username": "other", "password": "******",
		}},
		"another method without its secret": {Type: string(outboundauth.TypeBearer)},
	} {
		s.Run(name, func() {
			incoming, err := emailHTTPUpdateToSenderDTO(emailHTTPConnectionRequest{
				URL: "https://notify.example.com/email", Authentication: update,
			})
			s.Require().NoError(err)

			_, err = mergeEmailHTTPProperties(incoming.Properties, existing.Properties)
			s.True(errors.Is(err, errInvalidEndpointAuthentication))
		})
	}
}

func (s *EmailHTTPTestSuite) TestUpdateRefusesAnUnknownAuthenticationType() {
	_, err := emailHTTPUpdateToSenderDTO(emailHTTPConnectionRequest{
		URL: "https://notify.example.com/email", Authentication: &outboundauth.Authentication{Type: "digest"},
	})
	s.True(errors.Is(err, errInvalidEndpointAuthentication))
}

func (s *EmailHTTPTestSuite) TestUpdateReplacesHeaders() {
	existing, err := emailHTTPToSenderDTO(emailHTTPConnectionRequest{
		URL: "https://notify.example.com/email", Headers: []httpconnection.Header{{Name: "X-Tenant", Value: "acme"}},
	})
	s.Require().NoError(err)

	for name, test := range map[string]struct {
		headers []httpconnection.Header
		want    string
	}{
		"omitted headers are removed": {nil, ""},
		"given headers replace the stored ones": {
			[]httpconnection.Header{{Name: "X-Source", Value: "thunder"}}, `[{"name":"X-Source","value":"thunder"}]`,
		},
	} {
		s.Run(name, func() {
			incoming, err := emailHTTPUpdateToSenderDTO(emailHTTPConnectionRequest{
				URL: "https://notify.example.com/email", Headers: test.headers,
			})
			s.Require().NoError(err)
			merged, err := mergeEmailHTTPProperties(incoming.Properties, existing.Properties)
			s.Require().NoError(err)
			merged = mergeStoredSecrets(merged, existing.Properties)
			values, err := propertyValues(merged)
			s.Require().NoError(err)
			s.Equal(test.want, values[ncommon.EmailHTTPPropKeyHeaders])
		})
	}
}

func (s *EmailHTTPTestSuite) TestUpdateRefusesRetainedCredentialAfterURLChange() {
	existing, err := emailHTTPToSenderDTO(emailHTTPConnectionRequest{
		URL:            "https://notify.example.com/email",
		Authentication: apiKeyAuthentication(map[string]string{"X-Api-Key": "secret"}),
	})
	s.Require().NoError(err)

	for name, authentication := range map[string]*outboundauth.Authentication{
		"authentication left out": nil,
		"masked credential":       apiKeyAuthentication(map[string]string{"X-Api-Key": "******"}),
	} {
		s.Run(name, func() {
			incoming, err := emailHTTPUpdateToSenderDTO(emailHTTPConnectionRequest{
				URL: "https://other.example.com/email", Authentication: authentication,
			})
			s.Require().NoError(err)

			_, err = mergeEmailHTTPProperties(incoming.Properties, existing.Properties)
			s.True(errors.Is(err, errInvalidEndpointAuthentication))

			svcErr := senderMappingServiceError(err)
			s.Equal(notification.ErrorInvalidRequestFormat.Code, svcErr.Code)
			s.Contains(svcErr.ErrorDescription.DefaultValue, "fresh authentication is required")
		})
	}
}

func (s *EmailHTTPTestSuite) TestCreateReturnsMaskedCredential() {
	s.mockNotif.On("CreateSender", mock.Anything, mock.MatchedBy(func(dto ncommon.NotificationSenderDTO) bool {
		return dto.Type == ncommon.NotificationSenderTypeEmail && dto.Provider == ncommon.NotificationProviderTypeCustom
	})).Return(&ncommon.NotificationSenderDTO{
		ID:       "eg-1",
		Name:     "Notify",
		Type:     ncommon.NotificationSenderTypeEmail,
		Provider: ncommon.NotificationProviderTypeCustom,
		Properties: []cmodels.Property{
			mustProperty(s.T(), ncommon.CustomPropKeyURL, "https://notify.example.com/email", false),
			mustProperty(s.T(), "authentication_type", "api_key", false),
			mustProperty(s.T(), "authentication_X-Api-Key", "secret", true),
			mustProperty(s.T(), ncommon.EmailHTTPPropKeyFromAddress, "no-reply@example.com", false),
			mustProperty(s.T(), ncommon.EmailHTTPPropKeyFromName, "Example", false),
		},
	}, (*tidcommon.ServiceError)(nil))

	body, _ := json.Marshal(emailHTTPConnectionRequest{
		Name: "Notify", URL: "https://notify.example.com/email",
		Authentication: apiKeyAuthentication(map[string]string{"X-Api-Key": "secret"}),
		FromAddress:    "no-reply@example.com", FromName: "Example",
	})
	req := httptest.NewRequest(http.MethodPost, "/connections/email-http", bytes.NewReader(body))
	rr := httptest.NewRecorder()
	createSenderHandler(s.handler, emailHTTPToSenderDTO, emailHTTPFromSenderDTO)(rr, req)

	s.Equal(http.StatusCreated, rr.Code)
	var resp emailHTTPConnectionResponse
	s.Require().NoError(json.NewDecoder(rr.Body).Decode(&resp))
	s.Equal("eg-1", resp.ID)
	s.Equal(emailHTTPVendorName, resp.Type)
	s.Equal("https://notify.example.com/email", resp.URL)
	s.Equal(map[string]string{"X-Api-Key": maskedSecretValue}, resp.Authentication.Properties)
	s.Equal("no-reply@example.com", resp.FromAddress)
	s.Equal("Example", resp.FromName)
}

func (s *EmailHTTPTestSuite) TestGetSMSGatewayReturnsNotFound() {
	s.mockNotif.On("GetSender", mock.Anything, "sg-1").
		Return(&ncommon.NotificationSenderDTO{
			ID: "sg-1", Type: ncommon.NotificationSenderTypeMessage, Provider: ncommon.NotificationProviderTypeCustom,
		}, (*tidcommon.ServiceError)(nil))

	req := httptest.NewRequest(http.MethodGet, "/connections/email-http/sg-1", nil)
	req.SetPathValue("id", "sg-1")
	rr := httptest.NewRecorder()
	getSenderHandler(s.handler, ncommon.NotificationSenderTypeEmail,
		ncommon.NotificationProviderTypeCustom, emailHTTPFromSenderDTO)(rr, req)

	s.Equal(http.StatusNotFound, rr.Code)
}

func (s *EmailHTTPTestSuite) TestExportResolvesVendorBySenderType() {
	properties := []cmodels.Property{
		mustProperty(s.T(), ncommon.CustomPropKeyURL, "https://notify.example.com/email", false),
		mustProperty(s.T(), ncommon.EmailHTTPPropKeyFromAddress, "no-reply@example.com", false),
	}

	email, err := connectionModelFromSenderDTO(ncommon.NotificationSenderDTO{
		ID: "eg-1", Type: ncommon.NotificationSenderTypeEmail, Provider: ncommon.NotificationProviderTypeCustom,
		Properties: properties,
	})
	s.Require().NoError(err)
	s.Equal(emailHTTPVendorName, email.Type)
	s.Equal("https://notify.example.com/email", email.URL)
	s.Equal("no-reply@example.com", email.FromAddress)

	sms, err := connectionModelFromSenderDTO(ncommon.NotificationSenderDTO{
		ID: "sg-1", Type: ncommon.NotificationSenderTypeMessage, Provider: ncommon.NotificationProviderTypeCustom,
		Properties: properties,
	})
	s.Require().NoError(err)
	s.Equal(smsGatewayVendorName, sms.Type)
	s.Empty(sms.FromAddress)
}

func (s *EmailHTTPTestSuite) TestViewResolvesEmailHTTP() {
	view, err := viewSenderConnection(ncommon.NotificationSenderDTO{
		ID: "eg-1", Type: ncommon.NotificationSenderTypeEmail, Provider: ncommon.NotificationProviderTypeCustom,
		Properties: []cmodels.Property{
			mustProperty(s.T(), ncommon.CustomPropKeyURL, "https://notify.example.com/email", false),
		},
	})
	s.Require().NoError(err)
	s.IsType(emailHTTPConnectionResponse{}, view)
}

func (s *EmailHTTPTestSuite) TestImportBuildsEmailSender() {
	_, dto, err := connectionModelToDTO(connectionExportModel{
		ID: "eg-1", Type: emailHTTPVendorName, Name: "Notify", OUID: "ou-1",
		URL: "https://notify.example.com/email", Headers: []httpconnection.Header{{Name: "X-Tenant", Value: "acme"}},
		FromAddress: "no-reply@example.com", FromName: "Example",
	})
	s.Require().NoError(err)
	s.Equal("eg-1", dto.ID)
	s.Equal(ncommon.NotificationSenderTypeEmail, dto.Type)
	s.Equal(ncommon.NotificationProviderTypeCustom, dto.Provider)
	values, err := propertyValues(dto.Properties)
	s.Require().NoError(err)
	s.JSONEq(`[{"name":"X-Tenant","value":"acme"}]`, values[ncommon.EmailHTTPPropKeyHeaders])
	s.Equal("no-reply@example.com", values[ncommon.EmailHTTPPropKeyFromAddress])
	s.Equal("Example", values[ncommon.EmailHTTPPropKeyFromName])
}
