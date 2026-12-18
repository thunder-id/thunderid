// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vci

import (
	"context"
	"encoding/json"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	notifcm "github.com/thunder-id/thunderid/internal/notification/common"
	"github.com/thunder-id/thunderid/internal/notificationtemplate"
	"github.com/thunder-id/thunderid/internal/openid4vc"
	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/log"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// Default user attributes holding a transaction code's recipient.
const (
	defaultSMSRecipientAttribute   = "mobile_number"
	defaultEmailRecipientAttribute = "email"
)

// phoneNumberPattern accepts an international or national phone number with common separators.
var phoneNumberPattern = regexp.MustCompile(`^\+?[0-9][0-9 ().-]{5,23}$`)

// txCodeNotifier sends the transaction code; the notification sender service satisfies it.
type txCodeNotifier interface {
	SendMessage(ctx context.Context, channel notifcm.ChannelType, senderID string,
		data notifcm.MessageData) *tidcommon.ServiceError
	SendEmail(ctx context.Context, senderID string, data notifcm.EmailData) *tidcommon.ServiceError
}

// txCodeRenderer renders a notification template; the notification template renderer satisfies it.
type txCodeRenderer interface {
	Resolve(ctx context.Context, channel notificationtemplate.ChannelType, handle string,
		in notificationtemplate.RenderInput) (*notificationtemplate.ResolvedContent, *tidcommon.ServiceError)
}

// txCodeDeliveryPolicy says how users receive transaction codes.
type txCodeDeliveryPolicy struct {
	// Channel is the default channel; empty means response.
	Channel string
	// SMS and Email configure the channels that send the code.
	SMS   txCodeChannelPolicy
	Email txCodeChannelPolicy
	// RequireVerifiedRecipient sends the code only to a verified phone number or email address.
	RequireVerifiedRecipient bool
}

// txCodeChannelPolicy configures one channel that sends transaction codes.
type txCodeChannelPolicy struct {
	SenderID       string
	UserAttribute  string
	TemplateHandle string
}

func txCodeDeliveryPolicyFrom(d openid4vc.TxCodeDelivery) txCodeDeliveryPolicy {
	channel := func(c openid4vc.TxCodeChannel) txCodeChannelPolicy {
		return txCodeChannelPolicy{SenderID: c.SenderID, UserAttribute: c.UserAttribute,
			TemplateHandle: c.TemplateHandle}
	}
	return txCodeDeliveryPolicy{
		Channel:                  d.Channel,
		SMS:                      channel(d.SMS),
		Email:                    channel(d.Email),
		RequireVerifiedRecipient: d.RequireVerifiedRecipient,
	}
}

func txCodeDeliveryPolicyFromConfig(d config.TxCodeDeliveryConfig) txCodeDeliveryPolicy {
	channel := func(c config.TxCodeChannelConfig) txCodeChannelPolicy {
		return txCodeChannelPolicy{SenderID: c.SenderID, UserAttribute: c.UserAttribute,
			TemplateHandle: c.TemplateHandle}
	}
	return txCodeDeliveryPolicy{
		Channel:                  d.Channel,
		SMS:                      channel(d.SMS),
		Email:                    channel(d.Email),
		RequireVerifiedRecipient: d.RequireVerifiedRecipient,
	}
}

// txCodeDelivery is a planned delivery of a transaction code to the user.
type txCodeDelivery struct {
	channel       string
	recipient     string
	channelPolicy txCodeChannelPolicy
}

// planTxCodeDelivery chooses how the user receives an offer's transaction code: nil when it is returned to
// the caller. The caller may ask for a channel; it cannot ask for the code when the server sends it by
// default. The recipient comes from the user's profile, never from the request.
func (s *openid4vciService) planTxCodeDelivery(
	policy txCodeDeliveryPolicy, requested string, u *providers.User,
) (*txCodeDelivery, error) {
	defaultChannel := policy.Channel
	if defaultChannel == "" {
		defaultChannel = openid4vc.TxCodeChannelResponse
	}
	channel := requested
	if channel == "" {
		channel = defaultChannel
	}

	var cp txCodeChannelPolicy
	attr := ""
	switch channel {
	case openid4vc.TxCodeChannelResponse:
		if defaultChannel != openid4vc.TxCodeChannelResponse {
			return nil, fmt.Errorf("%w: the server sends transaction codes by %s; tx_code delivery cannot be "+
				"response", ErrInvalidRequest, defaultChannel)
		}
		return nil, nil
	case openid4vc.TxCodeChannelSMS:
		cp, attr = policy.SMS, defaultSMSRecipientAttribute
	case openid4vc.TxCodeChannelEmail:
		cp, attr = policy.Email, defaultEmailRecipientAttribute
	default:
		return nil, fmt.Errorf("%w: tx_code delivery must be response, sms or email", ErrInvalidRequest)
	}
	if strings.TrimSpace(cp.SenderID) == "" {
		return nil, fmt.Errorf("%w: the server does not send transaction codes by %s", ErrInvalidRequest, channel)
	}
	if s.txCodeNotifier == nil {
		return nil, fmt.Errorf("%w: transaction codes cannot be sent by %s", ErrPolicy, channel)
	}
	if cp.UserAttribute != "" {
		attr = cp.UserAttribute
	}

	recipient, err := recipientFrom(u, attr)
	if err != nil {
		return nil, err
	}
	if policy.RequireVerifiedRecipient {
		if _, ok := u.VerifiedAttributes[attr]; !ok {
			return nil, fmt.Errorf("%w: the user's %s is not verified", ErrInvalidRequest, attr)
		}
	}
	switch channel {
	case openid4vc.TxCodeChannelSMS:
		if !phoneNumberPattern.MatchString(recipient) {
			return nil, fmt.Errorf("%w: the user's %s is not a phone number", ErrInvalidRequest, attr)
		}
	case openid4vc.TxCodeChannelEmail:
		if a, err := mail.ParseAddress(recipient); err != nil || a.Address != recipient {
			return nil, fmt.Errorf("%w: the user's %s is not an email address", ErrInvalidRequest, attr)
		}
	}
	return &txCodeDelivery{channel: channel, recipient: recipient, channelPolicy: cp}, nil
}

// recipientFrom reads the recipient from a user attribute.
func recipientFrom(u *providers.User, attr string) (string, error) {
	var attrs map[string]interface{}
	if len(u.Attributes) > 0 {
		if err := json.Unmarshal(u.Attributes, &attrs); err != nil {
			return "", fmt.Errorf("%w: failed to decode user attributes: %w", ErrIssuance, err)
		}
	}
	v, _ := attrs[attr].(string)
	v = strings.TrimSpace(v)
	if v == "" {
		return "", fmt.Errorf("%w: the user has no %s to send the transaction code to", ErrInvalidRequest, attr)
	}
	return v, nil
}

// description tells the user where the code was sent; the wallet shows it next to the code input.
func (d *txCodeDelivery) description() string {
	text := "Enter the code sent by SMS to " + d.maskedRecipient()
	if d.channel == openid4vc.TxCodeChannelEmail {
		text = "Enter the code sent by email to " + d.maskedRecipient()
	}
	if utf8.RuneCountInString(text) > maxTxCodeDescriptionLength {
		return ""
	}
	return text
}

// maskedRecipient hides most of the recipient: the end of a phone number, the first letter and the domain of
// an email address stay visible.
func (d *txCodeDelivery) maskedRecipient() string {
	return maskRecipient(d.channel, d.recipient)
}

func maskRecipient(channel, recipient string) string {
	if channel == openid4vc.TxCodeChannelEmail {
		local, domain, ok := strings.Cut(recipient, "@")
		if !ok || local == "" {
			return "•••"
		}
		first, _ := utf8.DecodeRuneInString(local)
		return string(first) + "•••@" + domain
	}
	digits := make([]rune, 0, len(recipient))
	for _, r := range recipient {
		if r >= '0' && r <= '9' {
			digits = append(digits, r)
		}
	}
	// Showing the last two digits of a short number would reveal most of it.
	if len(digits) < 8 {
		return "•••"
	}
	prefix := ""
	if strings.HasPrefix(recipient, "+") {
		prefix = "+" + string(digits[:2])
		digits = digits[2:]
	}
	return prefix + strings.Repeat("•", len(digits)-2) + string(digits[len(digits)-2:])
}

// defaultTxCodeTemplateHandle is the handle of the SMS and email templates the default resources
// provide for the transaction code. When it is configured and the template is missing, the built-in
// text is sent instead; any other missing template fails the offer.
const defaultTxCodeTemplateHandle = "wallet-tx-code"

// send sends the code; on failure the offer is not created.
func (s *openid4vciService) sendTxCode(ctx context.Context, d *txCodeDelivery, code string, ttl time.Duration) error {
	minutes := int(ttl.Round(time.Minute) / time.Minute)
	if minutes < 1 {
		minutes = 1
	}
	subject := "Your code to add a credential to your wallet"
	body := fmt.Sprintf("Your code to add a credential to your wallet is %s. It is valid for %d minutes. "+
		"Never share it: %s will not ask you for it.", code, minutes, s.cfg.CredentialIssuer)

	if handle := d.channelPolicy.TemplateHandle; handle != "" {
		if s.txCodeRenderer == nil {
			return fmt.Errorf("%w: notification templates are not available", ErrPolicy)
		}
		tmplChannel := notificationtemplate.ChannelTypeSMS
		if d.channel == openid4vc.TxCodeChannelEmail {
			tmplChannel = notificationtemplate.ChannelTypeEmail
		}
		rendered, svcErr := s.txCodeRenderer.Resolve(ctx, tmplChannel, handle, notificationtemplate.RenderInput{
			Data: map[string]string{
				"code":             code,
				"expiresInMinutes": fmt.Sprint(minutes),
				"credentialIssuer": s.cfg.CredentialIssuer,
			},
		})
		switch {
		case svcErr != nil && handle == defaultTxCodeTemplateHandle &&
			svcErr.Code == notificationtemplate.ErrorTemplateNotFound.Code:
			// The default template was removed, or this deployment predates it: send the built-in text.
			log.GetLogger().Warn(ctx, "The default transaction code template is missing; sending the built-in text",
				log.String("channel", d.channel), log.String("handle", handle))
		case svcErr != nil:
			return fmt.Errorf("%w: failed to render the transaction code template %q: %s",
				ErrIssuance, handle, svcErr.Code)
		default:
			body = rendered.Body
			if rendered.Subject != "" {
				subject = rendered.Subject
			}
		}
	}

	var svcErr *tidcommon.ServiceError
	if d.channel == openid4vc.TxCodeChannelEmail {
		svcErr = s.txCodeNotifier.SendEmail(ctx, d.channelPolicy.SenderID, notifcm.EmailData{
			To: []string{d.recipient}, Subject: subject, Body: body,
		})
	} else {
		svcErr = s.txCodeNotifier.SendMessage(ctx, notifcm.ChannelTypeSMS, d.channelPolicy.SenderID,
			notifcm.MessageData{Recipient: d.recipient, Body: body})
	}
	if svcErr != nil {
		log.GetLogger().Error(ctx, "Failed to send a transaction code",
			log.String("channel", d.channel), log.String("code", svcErr.Code))
		return fmt.Errorf("%w: failed to send the transaction code by %s", ErrIssuance, d.channel)
	}
	return nil
}
