// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"
	"unicode"

	"github.com/thunder-id/thunderid/internal/notification/common"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	syshttp "github.com/thunder-id/thunderid/internal/system/http"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/outboundauth"
)

const (
	customClientLoggerComponentName = "CustomMessageClient"
	// defaultPayloadKeyRecipient names the recipient field of the payload sent for a plain-text template.
	defaultPayloadKeyRecipient = "to"
	// defaultPayloadKeyMessage names the message field of the payload sent for a plain-text template.
	defaultPayloadKeyMessage = "message"
)

// CustomClient implements the NotificationClientInterface for sending messages via a custom message provider.
type CustomClient struct {
	gatewayRequester
	name        string
	contentType string
}

// newCustomClient creates a new instance of CustomClient.
func newCustomClient(ctx context.Context, sender common.NotificationSenderDTO,
	clients syshttp.OutboundClientFactoryInterface) (MessageClientInterface, error) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, customClientLoggerComponentName))

	client := &CustomClient{}
	client.name = sender.Name

	for _, prop := range sender.Properties {
		if outboundauth.OwnsPropertyKey(prop.GetName()) {
			continue
		}
		value, err := prop.GetValue()
		if err != nil {
			return nil, fmt.Errorf("failed to get property value for %s: %w", prop.GetName(), err)
		}

		if prop.GetName() == common.CustomPropKeyHTTPHeaders {
			client.httpHeaders, err = parseCustomHTTPHeaders(value)
			if err != nil {
				return nil, err
			}
			continue
		}

		switch prop.GetName() {
		case common.CustomPropKeyURL:
			client.url = value
		case common.CustomPropKeyHTTPMethod:
			client.httpMethod = strings.ToUpper(value)
		case common.CustomPropKeyContentType:
			client.contentType = strings.ToUpper(value)
		default:
			logger.Warn(ctx, "Unknown property for Custom client", log.String("property", prop.GetName()))
		}
	}
	authenticator, config, err := newGatewayAuthenticator(sender.Properties, client.httpHeaders)
	if err != nil {
		return nil, err
	}
	client.authenticator = authenticator
	if config.Enabled() {
		client.httpClient = clients.NewHTTPClientWithoutRedirects(httpClientTimeout)
	} else {
		client.httpClient = clients.NewHTTPClient(httpClientTimeout)
	}

	return client, nil
}

// GetName returns the name of the Custom client.
func (c *CustomClient) GetName() string {
	return c.name
}

// IsChannelSupported reports whether the given channel is supported by the custom client.
func (c *CustomClient) IsChannelSupported(channel common.ChannelType) bool {
	return channel == common.ChannelTypeSMS
}

// Send dispatches a notification via the requested channel.
func (c *CustomClient) Send(ctx context.Context, channel common.ChannelType, data common.MessageData) error {
	switch channel {
	case common.ChannelTypeSMS:
		return c.sendSMS(ctx, data)
	default:
		return fmt.Errorf("unsupported channel: %s", channel)
	}
}

// sendSMS sends an SMS via the custom webhook.
func (c *CustomClient) sendSMS(ctx context.Context, data common.MessageData) error {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, customClientLoggerComponentName))
	logger.Debug(ctx, "Sending SMS via custom client", log.MaskedString("to", data.Recipient))

	var contentType string
	var body io.Reader

	switch strings.ToUpper(c.contentType) {
	case common.GatewayContentTypeJSON:
		payload := []byte(data.Body)
		if !isJSONPayload(payload) {
			var err error
			payload, err = json.Marshal(map[string]string{
				defaultPayloadKeyRecipient: data.Recipient,
				defaultPayloadKeyMessage:   data.Body,
			})
			if err != nil {
				return fmt.Errorf("failed to build the JSON payload: %w", err)
			}
		}
		contentType, body = serverconst.ContentTypeJSON, bytes.NewReader(payload)
	case common.GatewayContentTypeForm:
		var formData url.Values
		if !isJSONPayload([]byte(data.Body)) {
			formData = parseFormFields(data.Body)
		}
		if len(formData) == 0 {
			formData = url.Values{}
			formData.Set(defaultPayloadKeyRecipient, data.Recipient)
			formData.Set(defaultPayloadKeyMessage, data.Body)
		}
		contentType, body = serverconst.ContentTypeFormURLEncoded, strings.NewReader(formData.Encode())
	default:
		return fmt.Errorf("unsupported content type: %s", c.contentType)
	}

	resp, err := c.send(ctx, contentType, body)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			logger.Error(ctx, "Failed to close response body", log.Error(closeErr))
		}
	}()

	logger.Debug(ctx, "Received response from custom provider", log.Int("statusCode", resp.StatusCode))

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		bodyBytes, _ := io.ReadAll(resp.Body)
		logger.Error(ctx, "Failed to send SMS via custom client", log.Int("statusCode", resp.StatusCode),
			log.String("response", string(bodyBytes)))
		return fmt.Errorf("custom SMS send failed, status: %d, response: %s", resp.StatusCode, string(bodyBytes))
	}

	return nil
}

// isJSONPayload reports whether the body is a JSON object or array.
func isJSONPayload(body []byte) bool {
	trimmed := bytes.TrimSpace(body)
	return len(trimmed) > 0 && (trimmed[0] == '{' || trimmed[0] == '[') && json.Valid(trimmed)
}

// parseFormFields reads one key=value field per non-blank line, and returns nil when any line is not a field.
func parseFormFields(body string) url.Values {
	fields := url.Values{}
	for _, line := range strings.Split(body, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !found || key == "" || strings.ContainsFunc(key, unicode.IsSpace) {
			return nil
		}
		fields.Add(key, strings.TrimSpace(value))
	}
	return fields
}

func parseCustomHTTPHeaders(value string) (map[string]string, error) {
	headers := make(map[string]string)
	if strings.TrimSpace(value) == "" {
		return headers, nil
	}
	for _, segment := range strings.Split(value, ",") {
		parts := strings.SplitN(segment, ":", 2)
		if len(parts) != 2 {
			return nil, fmt.Errorf("failed to parse legacy HTTP headers: invalid header format")
		}
		name := strings.TrimSpace(parts[0])
		headerValue := strings.TrimSpace(parts[1])
		headers[name] = headerValue
	}
	return headers, nil
}
