// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vci

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	notifcm "github.com/thunder-id/thunderid/internal/notification/common"
	"github.com/thunder-id/thunderid/internal/notificationtemplate"
	"github.com/thunder-id/thunderid/internal/openid4vc"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/sysauthzmock"
	"github.com/thunder-id/thunderid/tests/mocks/usermock"
)

// fakeNotifier records the transaction codes sent, or fails.
type fakeNotifier struct {
	messages []notifcm.MessageData
	emails   []notifcm.EmailData
	senders  []string
	fail     bool
}

func (f *fakeNotifier) SendMessage(_ context.Context, channel notifcm.ChannelType, senderID string,
	data notifcm.MessageData) *tidcommon.ServiceError {
	if f.fail {
		return &tidcommon.ServiceError{Code: "NS-1", Type: tidcommon.ServerErrorType}
	}
	if channel != notifcm.ChannelTypeSMS {
		return &tidcommon.ServiceError{Code: "unexpected-channel"}
	}
	f.senders = append(f.senders, senderID)
	f.messages = append(f.messages, data)
	return nil
}

func (f *fakeNotifier) SendEmail(_ context.Context, senderID string, data notifcm.EmailData) *tidcommon.ServiceError {
	if f.fail {
		return &tidcommon.ServiceError{Code: "NS-1", Type: tidcommon.ServerErrorType}
	}
	f.senders = append(f.senders, senderID)
	f.emails = append(f.emails, data)
	return nil
}

// fakeRenderer renders "<handle>:<code>:<expiresInMinutes>".
type fakeRenderer struct {
	channels []notificationtemplate.ChannelType
	// noDefault makes the default template missing, as on a deployment that predates it.
	noDefault bool
}

func (f *fakeRenderer) Resolve(_ context.Context, channel notificationtemplate.ChannelType, handle string,
	in notificationtemplate.RenderInput) (*notificationtemplate.ResolvedContent, *tidcommon.ServiceError) {
	if handle == "missing" || (f.noDefault && handle == defaultTxCodeTemplateHandle) {
		notFound := notificationtemplate.ErrorTemplateNotFound
		return nil, &notFound
	}
	f.channels = append(f.channels, channel)
	return &notificationtemplate.ResolvedContent{Subject: "S-" + handle,
		Body: handle + ":" + in.Data["code"] + ":" + in.Data["expiresInMinutes"]}, nil
}

// TxCodeDeliveryTestSuite does not embed PreAuthorizedOfferTestSuite, whose tests assume no delivery channel.
type TxCodeDeliveryTestSuite struct {
	suite.Suite
	offers   PreAuthorizedOfferTestSuite
	svc      *openid4vciService
	users    *usermock.UserServiceInterfaceMock
	authz    *sysauthzmock.SystemAuthorizationServiceInterfaceMock
	notifier *fakeNotifier
	renderer *fakeRenderer
}

func TestTxCodeDeliveryTestSuite(t *testing.T) {
	suite.Run(t, new(TxCodeDeliveryTestSuite))
}

func (s *TxCodeDeliveryTestSuite) SetupTest() {
	s.offers = PreAuthorizedOfferTestSuite{}
	s.offers.SetT(s.T())
	s.offers.SetupTest()
	s.svc, s.users, s.authz = s.offers.svc, s.offers.users, s.offers.authz
	s.notifier = &fakeNotifier{}
	s.renderer = &fakeRenderer{}
	s.svc.txCodeNotifier = s.notifier
	s.svc.txCodeRenderer = s.renderer
	s.svc.cfg.PreAuthorizedCodeTTL = 10 * time.Minute
	s.svc.cfg.TxCodeDelivery = txCodeDeliveryPolicy{
		Channel: openid4vc.TxCodeChannelSMS,
		SMS:     txCodeChannelPolicy{SenderID: "sms-sender"},
		Email:   txCodeChannelPolicy{SenderID: "mail-sender"},
	}
}

// userWith makes user-1 exist with the given attributes and verified attributes.
func (s *TxCodeDeliveryTestSuite) userWith(attrs map[string]string, verified ...string) {
	raw, err := json.Marshal(attrs)
	s.Require().NoError(err)
	u := &providers.User{ID: "user-1", OUID: "ou-1", Attributes: raw}
	if len(verified) > 0 {
		u.VerifiedAttributes = map[string]providers.VerifiedAttribute{}
		for _, v := range verified {
			u.VerifiedAttributes[v] = providers.VerifiedAttribute{}
		}
	}
	s.users.EXPECT().GetUser(inRuntimeContext, "user-1", false).Return(u, nil)
	s.authz.EXPECT().IsActionAllowed(mock.Anything, security.ActionIssueVC,
		&sysauthz.ActionContext{ResourceType: security.ResourceTypeVerifiableCredential, OUID: "ou-1"}).
		Return(true, nil)
}

func (s *TxCodeDeliveryTestSuite) offer(tx *TxCodeRequest) (*PreAuthorizedOfferResponse, error) {
	return s.svc.CreatePreAuthorizedOffer(context.Background(), PreAuthorizedOfferRequest{
		CredentialConfigurationIDs: []string{"pid"}, UserID: "user-1", TxCode: tx})
}

func (s *TxCodeDeliveryTestSuite) TestSendsBySMSAndNeverReturnsTheCode() {
	s.offers.knownCredential()
	s.userWith(map[string]string{"mobile_number": "+47 912 34 512"})

	resp, err := s.offer(&TxCodeRequest{})
	s.Require().NoError(err)
	s.Empty(resp.TxCode, "the caller never sees a code the server sent")
	s.Equal(&TxCodeDeliveryInfo{Channel: "sms", Destination: "+47••••••12"}, resp.TxCodeDelivery)

	s.Require().Len(s.notifier.messages, 1)
	s.Equal("sms-sender", s.notifier.senders[0])
	msg := s.notifier.messages[0]
	s.Equal("+47 912 34 512", msg.Recipient)
	s.Contains(msg.Body, "valid for 10 minutes")

	_, grant, rec := s.offers.takeOfferCode(resp.CredentialOffer)
	spec := grant["tx_code"].(map[string]interface{})
	s.Equal("Enter the code sent by SMS to +47••••••12", spec["description"])
	code := strings.Fields(msg.Body)[10]
	code = strings.TrimSuffix(code, ".")
	s.True(rec.MatchesTxCode(code), "the code sent is the offer's code")
}

func (s *TxCodeDeliveryTestSuite) TestOfferMayAskForEmailAndKeepsItsDescription() {
	s.offers.knownCredential()
	s.userWith(map[string]string{"email": "jane@asgard.example"})

	resp, err := s.offer(&TxCodeRequest{Delivery: "email", Description: "Check your mailbox"})
	s.Require().NoError(err)
	s.Equal(&TxCodeDeliveryInfo{Channel: "email", Destination: "j•••@asgard.example"}, resp.TxCodeDelivery)
	s.Require().Len(s.notifier.emails, 1)
	s.Equal([]string{"jane@asgard.example"}, s.notifier.emails[0].To)
	s.Equal("mail-sender", s.notifier.senders[0])

	_, grant, _ := s.offers.takeOfferCode(resp.CredentialOffer)
	s.Equal("Check your mailbox", grant["tx_code"].(map[string]interface{})["description"])
}

func (s *TxCodeDeliveryTestSuite) TestTemplateAndCustomAttribute() {
	s.svc.cfg.TxCodeDelivery.SMS = txCodeChannelPolicy{SenderID: "sms-sender", UserAttribute: "phone",
		TemplateHandle: "vc-pin"}
	s.offers.knownCredential()
	s.userWith(map[string]string{"phone": "0612345678"})

	_, err := s.offer(&TxCodeRequest{Length: 4})
	s.Require().NoError(err)
	s.Require().Len(s.notifier.messages, 1)
	s.Equal("0612345678", s.notifier.messages[0].Recipient)
	parts := strings.Split(s.notifier.messages[0].Body, ":")
	s.Equal("vc-pin", parts[0])
	s.Len(parts[1], 4)
	s.Equal("10", parts[2])
	s.Equal([]notificationtemplate.ChannelType{notificationtemplate.ChannelTypeSMS}, s.renderer.channels)
}

func (s *TxCodeDeliveryTestSuite) TestCannotAskForTheCodeWhenTheServerSendsIt() {
	s.offers.knownCredential()
	s.userWith(map[string]string{"mobile_number": "+4791234512"})

	_, err := s.offer(&TxCodeRequest{Delivery: "response"})
	s.ErrorIs(err, ErrInvalidRequest)
	s.Empty(s.notifier.messages)
}

func (s *TxCodeDeliveryTestSuite) TestResponseChannelReturnsTheCode() {
	s.svc.cfg.TxCodeDelivery.Channel = ""
	s.offers.knownCredential()
	s.userWith(map[string]string{"mobile_number": "+4791234512"})

	resp, err := s.offer(&TxCodeRequest{})
	s.Require().NoError(err)
	s.Len(resp.TxCode, defaultTxCodeLength)
	s.Nil(resp.TxCodeDelivery)
	s.Empty(s.notifier.messages)
}

func (s *TxCodeDeliveryTestSuite) TestNoPINNoMessage() {
	s.offers.knownCredential()
	s.userWith(map[string]string{"mobile_number": "+4791234512"})

	resp, err := s.offer(nil)
	s.Require().NoError(err)
	s.Empty(resp.TxCode)
	s.Nil(resp.TxCodeDelivery)
	s.Empty(s.notifier.messages)
}

func (s *TxCodeDeliveryTestSuite) TestRefusals() {
	tests := []struct {
		name     string
		policy   func(p *txCodeDeliveryPolicy)
		attrs    map[string]string
		verified []string
		delivery string
	}{
		{"no recipient: no fallback to the response", nil, map[string]string{}, nil, ""},
		{"not a phone number", nil, map[string]string{"mobile_number": "call me"}, nil, ""},
		{"not an email address", nil, map[string]string{"email": "Jane <jane@x.example>"}, nil, "email"},
		{"unverified recipient", func(p *txCodeDeliveryPolicy) { p.RequireVerifiedRecipient = true },
			map[string]string{"mobile_number": "+4791234512"}, []string{"email"}, ""},
		{"channel without sender", func(p *txCodeDeliveryPolicy) { p.Email.SenderID = "" },
			map[string]string{"email": "jane@x.example"}, nil, "email"},
		{"unknown channel", nil, map[string]string{"mobile_number": "+4791234512"}, nil, "pigeon"},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.SetupTest()
			if tc.policy != nil {
				tc.policy(&s.svc.cfg.TxCodeDelivery)
			}
			s.offers.knownCredential()
			s.userWith(tc.attrs, tc.verified...)
			resp, err := s.offer(&TxCodeRequest{Delivery: tc.delivery})
			s.ErrorIs(err, ErrInvalidRequest)
			s.Nil(resp)
			s.Empty(s.notifier.messages)
			s.Empty(s.notifier.emails)
		})
	}
}

func (s *TxCodeDeliveryTestSuite) TestVerifiedRecipientIsAccepted() {
	s.svc.cfg.TxCodeDelivery.RequireVerifiedRecipient = true
	s.offers.knownCredential()
	s.userWith(map[string]string{"mobile_number": "+4791234512"}, "mobile_number")

	_, err := s.offer(&TxCodeRequest{})
	s.Require().NoError(err)
	s.Len(s.notifier.messages, 1)
}

func (s *TxCodeDeliveryTestSuite) TestFailedSendCreatesNoOffer() {
	s.notifier.fail = true
	s.offers.knownCredential()
	s.userWith(map[string]string{"mobile_number": "+4791234512"})

	resp, err := s.offer(&TxCodeRequest{})
	s.ErrorIs(err, ErrIssuance)
	s.Nil(resp)
}

func (s *TxCodeDeliveryTestSuite) TestMissingTemplateCreatesNoOffer() {
	s.svc.cfg.TxCodeDelivery.SMS.TemplateHandle = "missing"
	s.offers.knownCredential()
	s.userWith(map[string]string{"mobile_number": "+4791234512"})

	_, err := s.offer(&TxCodeRequest{})
	s.ErrorIs(err, ErrIssuance)
	s.Empty(s.notifier.messages)
}

func (s *TxCodeDeliveryTestSuite) TestDefaultTemplateIsRendered() {
	s.svc.cfg.TxCodeDelivery.SMS.TemplateHandle = defaultTxCodeTemplateHandle
	s.offers.knownCredential()
	s.userWith(map[string]string{"mobile_number": "+4791234512"})

	resp, err := s.offer(&TxCodeRequest{})
	s.Require().NoError(err)
	s.Require().NotNil(resp.TxCodeDelivery)
	s.Require().Len(s.notifier.messages, 1)
	s.True(strings.HasPrefix(s.notifier.messages[0].Body, defaultTxCodeTemplateHandle+":"))
}

func (s *TxCodeDeliveryTestSuite) TestMissingDefaultTemplateSendsBuiltInText() {
	s.svc.cfg.TxCodeDelivery.SMS.TemplateHandle = defaultTxCodeTemplateHandle
	s.renderer.noDefault = true
	s.offers.knownCredential()
	s.userWith(map[string]string{"mobile_number": "+4791234512"})

	resp, err := s.offer(&TxCodeRequest{})
	s.Require().NoError(err)
	s.Require().NotNil(resp.TxCodeDelivery)
	s.Require().Len(s.notifier.messages, 1)
	s.Contains(s.notifier.messages[0].Body, "Your code to add a credential to your wallet is ")
}

func (s *TxCodeDeliveryTestSuite) TestNoNotifierRefusesSending() {
	s.svc.txCodeNotifier = nil
	s.offers.knownCredential()
	s.userWith(map[string]string{"mobile_number": "+4791234512"})

	_, err := s.offer(&TxCodeRequest{})
	s.ErrorIs(err, ErrPolicy)
}

func TestMaskRecipient(t *testing.T) {
	for _, tc := range []struct{ channel, in, want string }{
		{"sms", "+47 912 34 512", "+47••••••12"},
		{"sms", "06 12 34 56 78", "••••••••78"},
		{"sms", "123", "•••"},
		{"sms", "+33 6123", "•••"},
		{"sms", "1234567", "•••"},
		{"email", "jane@asgard.example", "j•••@asgard.example"},
		{"email", "élise@x.example", "é•••@x.example"},
		{"email", "nobody", "•••"},
	} {
		if got := maskRecipient(tc.channel, tc.in); got != tc.want {
			t.Errorf("maskRecipient(%q, %q) = %q, want %q", tc.channel, tc.in, got, tc.want)
		}
	}
}

func TestTxCodeDeliveryPolicyFromSettings(t *testing.T) {
	p := txCodeDeliveryPolicyFrom(openid4vc.TxCodeDelivery{Channel: "email", RequireVerifiedRecipient: true,
		Email: openid4vc.TxCodeChannel{SenderID: "m", UserAttribute: "work_email", TemplateHandle: "t"}})
	want := txCodeDeliveryPolicy{Channel: "email", RequireVerifiedRecipient: true,
		Email: txCodeChannelPolicy{SenderID: "m", UserAttribute: "work_email", TemplateHandle: "t"}}
	if p != want {
		t.Errorf("got %+v, want %+v", p, want)
	}
}
