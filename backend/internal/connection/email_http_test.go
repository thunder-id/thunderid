// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package connection

import (
	"bytes"
	"context"
	"encoding/json"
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

// The merge keeps the stored API key header beside the update's headers, so the notification
// service, which validates the merged properties, sees a header that repeats it.
func (s *EmailHTTPTestSuite) TestUpdateKeepsTheAuthenticationBesideTheNewHeaders() {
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

	merged, err := mergeEmailHTTPProperties(incoming.Properties, existing.Properties)
	s.Require().NoError(err)
	config, err := outboundauth.FromProperties(merged)
	s.Require().NoError(err)
	s.Equal(outboundauth.TypeAPIKey, config.Type)
	values, err := propertyValues(merged)
	s.Require().NoError(err)
	s.JSONEq(`[{"name":"x-tenant-key","value":"other"}]`, values[ncommon.EmailHTTPPropKeyHeaders])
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

// An API-key header named like a stored property, such as "type", is normalized on update as on
// create, so it cannot replace the stored authentication type.
func (s *EmailHTTPTestSuite) TestUpdateNormalizesAPIKeyHeaderNames() {
	incoming, err := emailHTTPUpdateToSenderDTO(emailHTTPConnectionRequest{
		URL:            "https://notify.example.com/email",
		Authentication: apiKeyAuthentication(map[string]string{"type": "new-secret"}),
	})
	s.Require().NoError(err)

	merged, err := mergeEmailHTTPProperties(incoming.Properties, nil)
	s.Require().NoError(err)
	config, err := outboundauth.FromProperties(merged)
	s.Require().NoError(err)
	s.Equal(outboundauth.TypeAPIKey, config.Type)
	s.Equal(map[string]string{"Type": "new-secret"}, config.Properties)
}

// Spaces around the URL are dropped before it is stored, as the client ignores them, so an
// authenticated provider accepts the URL and an update that only adds spaces keeps the credential.
func (s *EmailHTTPTestSuite) TestURLIsStoredWithoutSurroundingSpaces() {
	existing, err := emailHTTPToSenderDTO(emailHTTPConnectionRequest{
		URL:            " https://notify.example.com/email ",
		Authentication: apiKeyAuthentication(map[string]string{"X-Api-Key": "secret"}),
	})
	s.Require().NoError(err)
	values, err := propertyValues(existing.Properties)
	s.Require().NoError(err)
	s.Equal("https://notify.example.com/email", values[ncommon.CustomPropKeyURL])

	incoming, err := emailHTTPUpdateToSenderDTO(emailHTTPConnectionRequest{URL: "https://notify.example.com/email  "})
	s.Require().NoError(err)
	merged, err := mergeEmailHTTPProperties(incoming.Properties, existing.Properties)
	s.Require().NoError(err)
	config, err := outboundauth.FromProperties(merged)
	s.Require().NoError(err)
	s.Equal(map[string]string{"X-Api-Key": "secret"}, config.Properties)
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
			s.ErrorIs(err, errInvalidEmailHTTPAuthentication)
		})
	}
}

func (s *EmailHTTPTestSuite) TestUpdateRefusesAnUnknownAuthenticationType() {
	_, err := emailHTTPUpdateToSenderDTO(emailHTTPConnectionRequest{
		URL: "https://notify.example.com/email", Authentication: &outboundauth.Authentication{Type: "digest"},
	})
	s.ErrorIs(err, errInvalidEmailHTTPAuthentication)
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
			[]httpconnection.Header{{Name: "X-Source", Value: "test-source"}},
			`[{"name":"X-Source","value":"test-source"}]`,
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
			s.ErrorIs(err, errInvalidEmailHTTPAuthentication)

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

// An HTTP email provider's authentication refusal names the rule it breaks, before the sender is
// written.
func (s *EmailHTTPTestSuite) TestCreateNamesTheBrokenAuthenticationRule() {
	body, err := json.Marshal(emailHTTPConnectionRequest{
		Name: "Relay", URL: "https://notify.example.com/email",
		Authentication: apiKeyAuthentication(map[string]string{"X-Relay-Key": "line\nbreak"}),
	})
	s.Require().NoError(err)
	req := httptest.NewRequest(http.MethodPost, "/connections/email-http", bytes.NewReader(body))
	rr := httptest.NewRecorder()
	createSenderHandler(s.handler, emailHTTPToSenderDTO, emailHTTPFromSenderDTO)(rr, req)

	s.Equal(http.StatusBadRequest, rr.Code)
	s.Contains(rr.Body.String(), "MNS-1006")
	s.Contains(rr.Body.String(), "CR or LF", "The description should name the broken rule")
	s.mockNotif.AssertNotCalled(s.T(), "CreateSender", mock.Anything, mock.Anything)
}

// An update refused in the merge names the rule too, and an SMS gateway's does not.
func (s *EmailHTTPTestSuite) TestUpdateRefusalNamesTheRuleOnlyForTheEmailProvider() {
	stored := []cmodels.Property{mustProperty(s.T(), ncommon.CustomPropKeyURL, "https://a.example.com/send", false),
		mustProperty(s.T(), "authentication_type", "bearer", false),
		mustProperty(s.T(), "authentication_token", "tok", true)}
	moved := []cmodels.Property{mustProperty(s.T(), ncommon.CustomPropKeyURL, "https://b.example.com/send", false)}

	_, err := mergeEmailHTTPProperties(moved, stored)
	s.Require().ErrorIs(err, errInvalidEmailHTTPAuthentication)
	s.NotEqual(notification.ErrorInvalidRequestFormat.ErrorDescription,
		senderMappingServiceError(err).ErrorDescription)

	_, err = mergeSMSGatewayProperties(moved, stored)
	s.Require().Error(err)
	s.NotErrorIs(err, errInvalidEmailHTTPAuthentication)
}

// storedEmailHTTPSender is an HTTP email provider as the store returns it, with a stored API key.
func (s *EmailHTTPTestSuite) storedEmailHTTPSender() *ncommon.NotificationSenderDTO {
	return &ncommon.NotificationSenderDTO{
		ID:       "eh-1",
		Name:     "Notify",
		Type:     ncommon.NotificationSenderTypeEmail,
		Provider: ncommon.NotificationProviderTypeCustom,
		Properties: []cmodels.Property{
			mustProperty(s.T(), ncommon.CustomPropKeyURL, "https://notify.example.com/email", false),
			mustProperty(s.T(), "authentication_type", string(outboundauth.TypeAPIKey), false),
			mustProperty(s.T(), "authentication_X-Api-Key", "secret", true),
		},
	}
}

// putEmailHTTP sends an update for the stored provider through the handler.
func (s *EmailHTTPTestSuite) putEmailHTTP(request emailHTTPConnectionRequest) *httptest.ResponseRecorder {
	body, err := json.Marshal(request)
	s.Require().NoError(err)
	req := httptest.NewRequest(http.MethodPut, "/connections/"+emailHTTPVendorName+"/eh-1", bytes.NewReader(body))
	req.SetPathValue("id", "eh-1")
	rr := httptest.NewRecorder()
	updateSenderHandler(s.handler, ncommon.NotificationSenderTypeEmail, ncommon.NotificationProviderTypeCustom,
		emailHTTPUpdateToSenderDTO, emailHTTPFromSenderDTO)(rr, req)
	return rr
}

// An update that leaves the authentication out, or sends it masked, keeps the stored credential
// while the URL is unchanged.
func (s *EmailHTTPTestSuite) TestUpdateHandlerKeepsTheStoredCredential() {
	for name, authentication := range map[string]*outboundauth.Authentication{
		"authentication left out": nil,
		"masked credential":       apiKeyAuthentication(map[string]string{"X-Api-Key": maskedSecretValue}),
	} {
		s.Run(name, func() {
			s.SetupTest()
			s.mockNotif.On("GetSender", mock.Anything, "eh-1").
				Return(s.storedEmailHTTPSender(), (*tidcommon.ServiceError)(nil))
			s.mockNotif.On("UpdateSender", mock.Anything, "eh-1",
				mock.MatchedBy(func(dto ncommon.NotificationSenderDTO) bool {
					for _, prop := range dto.Properties {
						if prop.GetName() == "authentication_X-Api-Key" {
							value, err := prop.GetValue()
							return err == nil && value == "secret"
						}
					}
					return false
				})).Return(s.storedEmailHTTPSender(), (*tidcommon.ServiceError)(nil))

			rr := s.putEmailHTTP(emailHTTPConnectionRequest{
				Name: "Notify", URL: "https://notify.example.com/email", Authentication: authentication,
			})

			s.Equal(http.StatusOK, rr.Code, rr.Body.String())
		})
	}
}

// An update that moves the URL without fresh credentials is refused with the rule it breaks, and
// nothing is written.
func (s *EmailHTTPTestSuite) TestUpdateHandlerRefusesTheStoredCredentialForANewURL() {
	s.mockNotif.On("GetSender", mock.Anything, "eh-1").
		Return(s.storedEmailHTTPSender(), (*tidcommon.ServiceError)(nil))

	rr := s.putEmailHTTP(emailHTTPConnectionRequest{Name: "Notify", URL: "https://other.example.com/email"})

	s.Equal(http.StatusBadRequest, rr.Code)
	s.Contains(rr.Body.String(), notification.ErrorInvalidRequestFormat.Code)
	s.Contains(rr.Body.String(), "fresh authentication is required")
	s.mockNotif.AssertNotCalled(s.T(), "UpdateSender", mock.Anything, "eh-1", mock.Anything)
}

// An update whose authentication cannot be read fails as a malformed request, without naming a
// rule, and nothing is written.
func (s *EmailHTTPTestSuite) TestUpdateRefusesAnUnreadableAuthentication() {
	s.mockNotif.On("GetSender", mock.Anything, "eh-1").
		Return(s.storedEmailHTTPSender(), (*tidcommon.ServiceError)(nil))
	unreadable, err := cmodels.DeserializePropertiesFromJSON(
		`[{"name":"authentication_type","value":"api_key","isSecret":false},` +
			`{"name":"authentication_X-Api-Key","value":"not-ciphertext","isSecret":true}]`)
	s.Require().NoError(err)
	dto := ncommon.NotificationSenderDTO{
		Name: "Notify",
		Properties: append([]cmodels.Property{
			mustProperty(s.T(), ncommon.CustomPropKeyURL, "https://notify.example.com/email", false),
		}, unreadable...),
	}

	_, svcErr := s.handler.svc.updateSender(context.Background(), ncommon.NotificationSenderTypeEmail,
		ncommon.NotificationProviderTypeCustom, "eh-1", dto)

	s.Require().NotNil(svcErr)
	s.Equal(notification.ErrorInvalidRequestFormat, *svcErr)
	s.mockNotif.AssertNotCalled(s.T(), "UpdateSender", mock.Anything, "eh-1", mock.Anything)
}

func (s *EmailHTTPTestSuite) TestGetRefusesAnSMSGatewaySender() {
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
