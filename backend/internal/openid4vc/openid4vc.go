// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package openid4vc holds the runtime settings of the OpenID for verifiable credentials features (OpenID4VCI and
// OpenID4VP): the wallet
// providers the server trusts, the key attestation policy, the pre-authorized code policy, the status lists
// of issued credentials, and the issuer's registration certificate. They form the
// openid4vc server-config section, which an administrator reads and changes through /server-config/openid4vc or a
// declarative document; deployment.yaml gives the base each subsection falls back to.
package openid4vc

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/thunder-id/thunderid/internal/openid4vc/conformance"

	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/jose/attestation"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// SectionName is the server-config section of the VC settings.
const SectionName = "openid4vc"

// Settings are the VC settings. In a stored layer a nil subsection leaves the base one; a set subsection
// replaces it whole, so a client always writes a subsection with every field.
type Settings struct {
	WalletProviders          *WalletProviders          `json:"walletProviders,omitempty"`
	KeyAttestation           *KeyAttestation           `json:"keyAttestation,omitempty"`
	PreAuthorizedCode        *PreAuthorizedCode        `json:"preAuthorizedCode,omitempty"`
	StatusList               *StatusList               `json:"statusList,omitempty"`
	RegistrationCertificates *RegistrationCertificates `json:"registrationCertificates,omitempty"`
	Conformance              *Conformance              `json:"conformance,omitempty"`
}

// Conformance is the conformance profile that credential configurations follow when they name none.
type Conformance struct {
	// DefaultProfile is openid, haip or eudi; empty leaves the startup haip_strict settings in charge.
	DefaultProfile string `json:"defaultProfile"`
}

// DefaultConformance returns the profile the settings set for configurations that name none; it is empty
// when no default is set.
func (s Settings) DefaultConformance() conformance.Profile {
	if s.Conformance == nil {
		return conformance.Default
	}
	p, _ := conformance.Parse(s.Conformance.DefaultProfile)
	return p
}

// WalletProviders are the wallet providers whose wallet instance attestations (OAuth 2.0
// Attestation-Based Client Authentication) and key attestations (OpenID4VCI 1.0 Appendix D) the server
// accepts.
type WalletProviders struct {
	// TrustedCertificates are the providers' certificates, PEM or base64 DER.
	TrustedCertificates []string `json:"trustedCertificates"`
}

// KeyAttestation is the issuer's key attestation policy (OpenID4VCI 1.0 Appendix D).
type KeyAttestation struct {
	// RequiredFor lists the credential configuration handles that require a key attestation; "*" all.
	RequiredFor []string `json:"requiredFor"`
	// KeyStorage, when set, lists the accepted key_storage levels, such as iso_18045_high.
	KeyStorage []string `json:"keyStorage"`
	// UserAuthentication, when set, lists the accepted user_authentication levels.
	UserAuthentication []string `json:"userAuthentication"`
	// MaxAgeSeconds, when positive, bounds the age of a key attestation.
	MaxAgeSeconds int `json:"maxAgeSeconds"`
}

// PreAuthorizedCode is the policy of the pre-authorized code flow of credential offers (OpenID4VCI 1.0),
// including its transaction code (tx_code).
type PreAuthorizedCode struct {
	// CodeTTLSeconds bounds how long an offer's code can be redeemed.
	CodeTTLSeconds int `json:"codeTtlSeconds"`
	// TxCodeRequired gives every offer a transaction code, even when the issuer backend asks for none.
	TxCodeRequired bool `json:"txCodeRequired"`
	// TxCodeLength is the length of a transaction code the issuer backend does not size, 4 to 12.
	TxCodeLength int `json:"txCodeLength"`
	// TxCodeMaxAttempts is the number of wrong transaction codes that withdraws a code.
	TxCodeMaxAttempts int `json:"txCodeMaxAttempts"`
	// TxCodeDelivery says how the user receives the transaction code.
	TxCodeDelivery TxCodeDelivery `json:"txCodeDelivery"`
}

// Transaction code delivery channels.
const (
	// TxCodeChannelResponse returns the code to the issuer backend.
	TxCodeChannelResponse = "response"
	// TxCodeChannelSMS sends the code by SMS.
	TxCodeChannelSMS = "sms"
	// TxCodeChannelEmail sends the code by email.
	TxCodeChannelEmail = "email"
)

// TxCodeDelivery says how the user receives the transaction code of a pre-authorized offer.
type TxCodeDelivery struct {
	// Channel is the default channel: response (empty means response), sms or email. When it is sms or
	// email an offer cannot ask for the code in the response.
	Channel string `json:"channel"`
	// SMS configures sending the code by SMS.
	SMS TxCodeChannel `json:"sms"`
	// Email configures sending the code by email.
	Email TxCodeChannel `json:"email"`
	// RequireVerifiedRecipient sends the code only to a phone number or email address the user verified.
	RequireVerifiedRecipient bool `json:"requireVerifiedRecipient"`
}

// TxCodeChannel configures one channel that sends transaction codes.
type TxCodeChannel struct {
	// SenderID is the notification sender; empty leaves the channel off.
	SenderID string `json:"senderId"`
	// UserAttribute holds the recipient; mobile_number for SMS, email for email when empty.
	UserAttribute string `json:"userAttribute"`
	// TemplateHandle is the notification template of the message; the built-in text when empty.
	TemplateHandle string `json:"templateHandle"`
}

// StatusList is the issuer's status list policy (IETF Token Status List). Enabled follows deployment.yaml:
// turning status lists on needs the ISSUED_CREDENTIAL table and a restart.
type StatusList struct {
	Enabled bool `json:"enabled"`
	// TTLSeconds is how long a signed status list token is served from cache and may be reused.
	TTLSeconds int `json:"ttlSeconds"`
	// MinValiditySeconds exempts credentials valid for less from a status list entry: they expire
	// before a revocation would matter.
	MinValiditySeconds int `json:"minValiditySeconds"`
}

// RegistrationCertificates holds the issuer's registration certificate (WRPRC, ETSI TS 119 475).
type RegistrationCertificates struct {
	// IssuerCertificate is the issuer's registration certificate, a compact JWS published in the credential
	// issuer metadata; empty for none.
	IssuerCertificate string `json:"issuerCertificate"`
}

// isEmpty reports whether a layer sets nothing.
func (s Settings) isEmpty() bool {
	return s.WalletProviders == nil && s.KeyAttestation == nil && s.PreAuthorizedCode == nil &&
		s.StatusList == nil && s.RegistrationCertificates == nil && s.Conformance == nil
}

// whole writes each set subsection's lists as empty rather than absent, so laying the subsection over the
// base field by field replaces the base's subsection whole: an absent list would keep the base's.
func (s Settings) whole() Settings {
	if wp := s.WalletProviders; wp != nil {
		s.WalletProviders = &WalletProviders{TrustedCertificates: nonNil(wp.TrustedCertificates)}
	}
	if ka := s.KeyAttestation; ka != nil {
		copied := *ka
		copied.RequiredFor, copied.KeyStorage = nonNil(ka.RequiredFor), nonNil(ka.KeyStorage)
		copied.UserAuthentication = nonNil(ka.UserAuthentication)
		s.KeyAttestation = &copied
	}
	return s
}

// over lays layer's set subsections over s.
func (s Settings) over(layer Settings) Settings {
	if layer.WalletProviders != nil {
		s.WalletProviders = layer.WalletProviders
	}
	if layer.KeyAttestation != nil {
		s.KeyAttestation = layer.KeyAttestation
	}
	if layer.PreAuthorizedCode != nil {
		s.PreAuthorizedCode = layer.PreAuthorizedCode
	}
	if layer.StatusList != nil {
		s.StatusList = layer.StatusList
	}
	if layer.RegistrationCertificates != nil {
		s.RegistrationCertificates = layer.RegistrationCertificates
	}
	if layer.Conformance != nil {
		s.Conformance = layer.Conformance
	}
	return s
}

// BaseFrom builds the base settings from the deployment configuration. Every subsection is set.
func BaseFrom(cfg *config.Config) Settings {
	vci := cfg.OpenID4VCI
	trusted := cfg.OAuth.ClientAssertion.Attestation.TrustedCertificates
	keyTrusted := vci.KeyAttestation.TrustedCertificates
	if len(keyTrusted) > 0 {
		// A deployment that trusts other providers for key attestations keeps them: the section's list
		// then covers both, as the page shows one list of wallet providers.
		trusted = appendMissing(trusted, keyTrusted)
	}
	return Settings{
		WalletProviders: &WalletProviders{TrustedCertificates: nonNil(trusted)},
		KeyAttestation: &KeyAttestation{
			RequiredFor:        nonNil(vci.KeyAttestation.RequiredFor),
			KeyStorage:         nonNil(vci.KeyAttestation.KeyStorage),
			UserAuthentication: nonNil(vci.KeyAttestation.UserAuthentication),
			MaxAgeSeconds:      vci.KeyAttestation.MaxAgeSeconds,
		},
		PreAuthorizedCode: &PreAuthorizedCode{
			CodeTTLSeconds:    vci.PreAuthorizedCode.CodeTTLSeconds,
			TxCodeRequired:    vci.PreAuthorizedCode.TxCodeRequired,
			TxCodeLength:      vci.PreAuthorizedCode.TxCodeLength,
			TxCodeMaxAttempts: vci.PreAuthorizedCode.TxCodeMaxAttempts,
			TxCodeDelivery:    txCodeDeliveryFrom(vci.PreAuthorizedCode.TxCodeDelivery),
		},
		StatusList: &StatusList{
			Enabled:            vci.StatusList.Enabled,
			TTLSeconds:         vci.StatusList.TTLSeconds,
			MinValiditySeconds: vci.StatusList.MinValiditySeconds,
		},
		Conformance:              &Conformance{},
		RegistrationCertificates: &RegistrationCertificates{IssuerCertificate: vci.RegistrationCertificate},
	}
}

func txCodeDeliveryFrom(d config.TxCodeDeliveryConfig) TxCodeDelivery {
	channel := func(c config.TxCodeChannelConfig) TxCodeChannel {
		return TxCodeChannel{SenderID: c.SenderID, UserAttribute: c.UserAttribute, TemplateHandle: c.TemplateHandle}
	}
	return TxCodeDelivery{
		Channel:                  d.Channel,
		SMS:                      channel(d.SMS),
		Email:                    channel(d.Email),
		RequireVerifiedRecipient: d.RequireVerifiedRecipient,
	}
}

func nonNil(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

// appendMissing returns dst with the entries of src it does not hold yet, ignoring surrounding spaces.
func appendMissing(dst, src []string) []string {
	out := slices.Clone(dst)
	for _, s := range src {
		if !slices.ContainsFunc(out, func(d string) bool { return strings.TrimSpace(d) == strings.TrimSpace(s) }) {
			out = append(out, s)
		}
	}
	return out
}

// ConfigReader reads the merged value of a server-config section. The server-config service satisfies
// it; the narrow interface keeps this package from importing serverconfig.
type ConfigReader interface {
	GetMergedConfig(ctx context.Context, name string) (any, *common.ServiceError)
}

var (
	mu     sync.RWMutex
	reader ConfigReader
	base   *Settings

	anchorsMu  sync.Mutex
	anchorsKey string
	anchorsVal *attestation.Anchors
)

// Initialize installs the base settings and the server-config reader. It is called once at the
// composition root.
func Initialize(r ConfigReader, b Settings) {
	mu.Lock()
	defer mu.Unlock()
	reader, base = r, &b
}

// Reset removes the installed reader and base, as before Initialize. Tests use it to restore the
// package state.
func Reset() {
	mu.Lock()
	defer mu.Unlock()
	reader, base = nil, nil
}

// Lookup returns the effective settings, the section's value laid over the base, with every subsection
// set. ok is false until Initialize runs, as on a plane without the section, where callers keep their own
// configuration. A section that cannot be read falls back to the base.
func Lookup(ctx context.Context) (Settings, bool) {
	mu.RLock()
	r, b := reader, base
	mu.RUnlock()
	if b == nil {
		return Settings{}, false
	}
	if r == nil {
		return *b, true
	}
	value, svcErr := r.GetMergedConfig(ctx, SectionName)
	if svcErr != nil {
		log.GetLogger().With(log.String(log.LoggerKeyComponentName, "OpenID4VC")).Warn(ctx,
			"Failed to read the openid4vc server config; using deployment.yaml", log.String("code", svcErr.Code))
		return *b, true
	}
	s, ok := value.(Settings)
	if !ok {
		return *b, true
	}
	return b.over(s), true
}

// WalletProviderAnchors returns the parsed trust anchors of the current wallet providers; ok is false
// until Initialize runs. The parse is cached until the list changes.
func WalletProviderAnchors(ctx context.Context) (*attestation.Anchors, bool, error) {
	s, ok := Lookup(ctx)
	if !ok {
		return nil, false, nil
	}
	certs := s.WalletProviders.TrustedCertificates
	key := strings.Join(certs, "\x00")
	anchorsMu.Lock()
	defer anchorsMu.Unlock()
	if anchorsVal != nil && key == anchorsKey {
		return anchorsVal, true, nil
	}
	anchors, err := attestation.ParseAnchors(certs)
	if err != nil {
		return nil, true, err
	}
	anchorsKey, anchorsVal = key, anchors
	return anchors, true, nil
}

// Seconds converts a number of seconds to a duration.
func Seconds(n int) time.Duration {
	return time.Duration(n) * time.Second
}
