// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/thunder-id/thunderid/internal/openid4vc/conformance"

	"github.com/thunder-id/thunderid/internal/system/jose/attestation"
)

// Bounds of the settings.
const (
	maxTrustedCertificates = 64
	maxListEntries         = 64
	maxSeconds             = 30 * 24 * 3600
	// maxCodeTTLSeconds bounds a pre-authorized code's life: the code alone obtains a credential, so it is
	// meant to be redeemed while the user is at the issuer, not kept for days.
	maxCodeTTLSeconds   = 24 * 3600
	minTxCodeLength     = 4
	maxTxCodeLength     = 12
	maxTxCodeAttempts   = 10
	maxIdentifierLength = 128
)

// ErrInvalidSettings is returned for settings that fail validation.
var ErrInvalidSettings = errors.New("openid4vc: invalid settings")

// Handler decodes, validates and merges the openid4vc section over the deployment base. It satisfies
// serverconfig.ServerConfigHandlerInterface.
type Handler struct {
	base Settings
}

// NewHandler builds the openid4vc section handler over the base settings.
func NewHandler(base Settings) Handler {
	return Handler{base: base}
}

// Decode parses a raw section value. Empty input yields an empty layer.
func (h Handler) Decode(raw json.RawMessage) (any, error) {
	s, err := decodeSettings(raw)
	if err != nil {
		return nil, err
	}
	return s, nil
}

// decodeSettings parses settings. Unknown fields are rejected so a misspelled key does not silently leave
// a protection off.
func decodeSettings(raw json.RawMessage) (Settings, error) {
	var s Settings
	if len(raw) == 0 {
		return s, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&s); err != nil {
		return Settings{}, err
	}
	return s, nil
}

// Validate checks each set subsection.
func (h Handler) Validate(ctx context.Context, incoming, _, _ any) error {
	s, ok := incoming.(Settings)
	if !ok {
		return fmt.Errorf("%s: unexpected config type %T", SectionName, incoming)
	}
	return h.validate(ctx, s)
}

func (h Handler) validate(ctx context.Context, s Settings) error {
	if wp := s.WalletProviders; wp != nil {
		if err := validateTrustList("walletProviders.trustedCertificates", wp.TrustedCertificates); err != nil {
			return err
		}
	}
	if ka := s.KeyAttestation; ka != nil {
		for name, list := range map[string][]string{"requiredFor": ka.RequiredFor, "keyStorage": ka.KeyStorage,
			"userAuthentication": ka.UserAuthentication} {
			if len(list) > maxListEntries {
				return invalid("keyAttestation.%s holds at most %d entries", name, maxListEntries)
			}
		}
		if err := seconds("keyAttestation.maxAgeSeconds", ka.MaxAgeSeconds); err != nil {
			return err
		}
		if len(ka.RequiredFor) > 0 && !h.trustsAProvider(s) {
			return invalid("keyAttestation.requiredFor needs at least one trusted wallet provider")
		}
	}
	if c := s.Conformance; c != nil {
		if _, err := conformance.Parse(c.DefaultProfile); err != nil {
			return invalid("conformance.defaultProfile must be empty, openid, haip or eudi")
		}
	}
	if pc := s.PreAuthorizedCode; pc != nil {
		if pc.CodeTTLSeconds < 0 || pc.CodeTTLSeconds > maxCodeTTLSeconds {
			return invalid("preAuthorizedCode.codeTtlSeconds must be between 0 and %d", maxCodeTTLSeconds)
		}
		if pc.TxCodeLength != 0 && (pc.TxCodeLength < minTxCodeLength || pc.TxCodeLength > maxTxCodeLength) {
			return invalid("preAuthorizedCode.txCodeLength must be between %d and %d", minTxCodeLength,
				maxTxCodeLength)
		}
		if pc.TxCodeMaxAttempts < 0 || pc.TxCodeMaxAttempts > maxTxCodeAttempts {
			return invalid("preAuthorizedCode.txCodeMaxAttempts must be between 0 and %d", maxTxCodeAttempts)
		}
		if err := validateTxCodeDelivery(pc.TxCodeDelivery); err != nil {
			return err
		}
	}
	if sl := s.StatusList; sl != nil {
		if sl.Enabled != h.base.StatusList.Enabled {
			return invalid("statusList.enabled follows deployment.yaml (openid4vci.status_list.enabled)")
		}
		if sl.Enabled && sl.TTLSeconds <= 0 {
			return invalid("statusList.ttlSeconds must be positive")
		}
		if err := seconds("statusList.ttlSeconds", sl.TTLSeconds); err != nil {
			return err
		}
		if err := seconds("statusList.minValiditySeconds", sl.MinValiditySeconds); err != nil {
			return err
		}
	}
	if rc := s.RegistrationCertificates; rc != nil {
		if err := validateRegistrationCertificates(ctx, *rc); err != nil {
			return err
		}
	}
	return nil
}

// validateTxCodeDelivery checks the transaction code channels: a known default channel, which must be
// configured, and well-formed sender ids, attribute names and template handles.
func validateTxCodeDelivery(d TxCodeDelivery) error {
	switch d.Channel {
	case "", TxCodeChannelResponse:
	case TxCodeChannelSMS:
		if strings.TrimSpace(d.SMS.SenderID) == "" {
			return invalid("preAuthorizedCode.txCodeDelivery.sms.senderId is required when the channel is sms")
		}
	case TxCodeChannelEmail:
		if strings.TrimSpace(d.Email.SenderID) == "" {
			return invalid("preAuthorizedCode.txCodeDelivery.email.senderId is required when the channel is email")
		}
	default:
		return invalid("preAuthorizedCode.txCodeDelivery.channel must be response, sms or email")
	}
	for name, c := range map[string]TxCodeChannel{"sms": d.SMS, "email": d.Email} {
		for field, v := range map[string]string{"senderId": c.SenderID, "userAttribute": c.UserAttribute,
			"templateHandle": c.TemplateHandle} {
			if len(v) > maxIdentifierLength || strings.ContainsAny(v, " \t\r\n") {
				return invalid("preAuthorizedCode.txCodeDelivery.%s.%s must be at most %d characters, without spaces",
					name, field, maxIdentifierLength)
			}
		}
	}
	return nil
}

// trustsAProvider reports whether the settings, laid over the base, trust a wallet provider.
func (h Handler) trustsAProvider(s Settings) bool {
	wp := h.base.over(s).WalletProviders
	return wp != nil && len(wp.TrustedCertificates) > 0
}

// validateTrustList checks a list of trusted certificates: every entry parses, and the list holds at most
// maxTrustedCertificates certificates. Certificates are counted, not entries, as one PEM entry may bundle
// several.
func validateTrustList(name string, entries []string) error {
	if len(entries) > maxTrustedCertificates {
		return invalid("%s holds at most %d certificates", name, maxTrustedCertificates)
	}
	certs, err := attestation.ParseCertificates(entries)
	if err != nil {
		return invalid("%s: %v", name, err)
	}
	if len(certs) > maxTrustedCertificates {
		return invalid("%s holds at most %d certificates", name, maxTrustedCertificates)
	}
	return nil
}

func seconds(name string, v int) error {
	if v < 0 || v > maxSeconds {
		return invalid("%s must be between 0 and %d", name, maxSeconds)
	}
	return nil
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidSettings, fmt.Sprintf(format, args...))
}

// Merge returns the configured subsections: the declarative document when one exists, otherwise the
// writable layer. Only those are exported, so a control plane deploys what was set on it and each data
// plane keeps its own deployment.yaml for the rest.
func (h Handler) Merge(readOnly, writable any) any {
	if ro, ok := readOnly.(Settings); ok && !ro.isEmpty() {
		return ro.whole()
	}
	wr, _ := writable.(Settings)
	return wr.whole()
}

// Default returns the base from deployment.yaml. A configured subsection is written whole, so laying it
// over the base replaces the base's subsection.
func (h Handler) Default() any {
	return h.base
}

// IsReadOnly reports whether a declarative document sets the section.
func (h Handler) IsReadOnly(readOnly any) bool {
	ro, ok := readOnly.(Settings)
	return ok && !ro.isEmpty()
}
