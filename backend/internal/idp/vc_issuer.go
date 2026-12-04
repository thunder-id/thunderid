// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package idp

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/thunder-id/thunderid/internal/system/cmodels"
	"github.com/thunder-id/thunderid/internal/system/log"
)

type expiredCertificatesAllowedKey struct{}

// WithExpiredCertificatesAllowed marks a context as one that loads a credential issuer connection that
// already exists elsewhere (declarative load, import, gateway apply). An expired trusted certificate is
// then accepted with a warning, since only the management API refuses a newly supplied expired one.
func WithExpiredCertificatesAllowed(ctx context.Context) context.Context {
	return context.WithValue(ctx, expiredCertificatesAllowedKey{}, true)
}

func expiredCertificatesAllowed(ctx context.Context) bool {
	allowed, _ := ctx.Value(expiredCertificatesAllowedKey{}).(bool)
	return allowed
}

// TrustedCertificate is a named X.509 certificate a credential issuer connection trusts to sign the
// credentials it issues.
type TrustedCertificate struct {
	Name        string `json:"name" yaml:"name"`
	Certificate string `json:"certificate" yaml:"certificate"`
}

// errInvalidCertificatePEM is returned when a trusted certificate is not a single PEM-encoded X.509 certificate.
var errInvalidCertificatePEM = errors.New("certificate is not a single PEM-encoded X.509 certificate")

// ParseTrustedCertificate parses a PEM-encoded X.509 certificate. The input must hold exactly one
// CERTIFICATE block.
func ParseTrustedCertificate(certificatePEM string) (*x509.Certificate, error) {
	block, rest := pem.Decode([]byte(certificatePEM))
	if block == nil || block.Type != pemBlockTypeCertificate || len(bytes.TrimSpace(rest)) != 0 {
		return nil, errInvalidCertificatePEM
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errInvalidCertificatePEM, err)
	}
	return cert, nil
}

// TrustedCertificates decodes the trusted certificates of a credential issuer connection. It returns
// nil when the connection carries none.
func TrustedCertificates(dto *providers.IDPDTO) ([]TrustedCertificate, error) {
	if dto == nil {
		return nil, nil
	}
	raw := GetPropertyValue(dto.Properties, PropTrustedCertificates)
	if raw == "" {
		return nil, nil
	}
	var certificates []TrustedCertificate
	if err := json.Unmarshal([]byte(raw), &certificates); err != nil {
		return nil, err
	}
	return certificates, nil
}

// vcIssuerInvalid returns the invalid property error for a credential issuer property, with the reason.
func vcIssuerInvalid(property, reason string) *tidcommon.ServiceError {
	return tidcommon.CustomServiceError(ErrorInvalidIDPProperty, tidcommon.I18nMessage{
		Key:          "error.idpservice.vc_issuer_property_invalid_description",
		DefaultValue: "property '{{param(property)}}' is invalid: {{param(reason)}}",
		Params:       map[string]string{"property": property, "reason": reason},
	})
}

// trimProperty rewrites a property in place with its value trimmed, and returns the trimmed value.
func trimProperty(properties []cmodels.Property, name string) string {
	value := GetPropertyValue(properties, name)
	trimmed := strings.TrimSpace(value)
	if trimmed == value {
		return trimmed
	}
	for i := range properties {
		if properties[i].GetName() == name {
			if prop, err := cmodels.NewProperty(name, trimmed, false); err == nil {
				properties[i] = *prop
			}
		}
	}
	return trimmed
}

// validateVCIssuerProperties validates the properties of a credential issuer connection. When
// blankCertificates is set, a trusted certificate with an empty PEM is accepted unchecked, since an
// update fills it in from the stored one afterwards. An expired trusted certificate is refused unless
// the context allows it. The credential issuer and subject claim are stored trimmed, and the issuer's
// scheme and host must be lowercase, with no user info, query or fragment, as the issuer is compared
// exactly with a credential's iss.
func validateVCIssuerProperties(ctx context.Context, properties []cmodels.Property,
	blankCertificates bool) *tidcommon.ServiceError {
	issuer := trimProperty(properties, PropCredentialIssuer)
	parsed, err := url.Parse(issuer)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return vcIssuerInvalid(PropCredentialIssuer, "must be an absolute https URL with a host")
	}
	if !strings.HasPrefix(issuer, "https://") || parsed.Host != strings.ToLower(parsed.Host) {
		return vcIssuerInvalid(PropCredentialIssuer, "scheme and host must be lowercase")
	}
	if parsed.User != nil || strings.ContainsAny(issuer, "?#") {
		return vcIssuerInvalid(PropCredentialIssuer, "must not contain user info, a query or a fragment")
	}

	subjectClaim := trimProperty(properties, PropSubjectClaim)
	if subjectClaim == "" || strings.Contains(subjectClaim, ":") {
		return vcIssuerInvalid(PropSubjectClaim, "must be a claim name without ':'")
	}

	certificates, err := TrustedCertificates(&providers.IDPDTO{Properties: properties})
	if err != nil {
		return vcIssuerInvalid(PropTrustedCertificates, "must be a JSON array of named certificates")
	}
	return validateTrustedCertificates(ctx, certificates, blankCertificates, !expiredCertificatesAllowed(ctx))
}

// validateTrustedCertificates enforces named, unique trusted certificates that each parse as one X.509
// certificate, within the supported limit. At least one is required. A blank certificate is skipped
// when blankCertificates is set. An expired one is rejected when rejectExpired is set, and logged as a
// warning otherwise.
func validateTrustedCertificates(ctx context.Context, certificates []TrustedCertificate, blankCertificates,
	rejectExpired bool) *tidcommon.ServiceError {
	if len(certificates) == 0 {
		return vcIssuerInvalid(PropTrustedCertificates, "at least one trusted certificate is required")
	}
	if len(certificates) > maxTrustedCertificates {
		return vcIssuerInvalid(PropTrustedCertificates,
			"at most "+strconv.Itoa(maxTrustedCertificates)+" trusted certificates are allowed")
	}
	now := time.Now()
	names := make(map[string]bool, len(certificates))
	raws := make(map[string]bool, len(certificates))
	for _, entry := range certificates {
		name := strings.TrimSpace(entry.Name)
		if name == "" {
			return vcIssuerInvalid(PropTrustedCertificates, "every trusted certificate needs a name")
		}
		if names[name] {
			return vcIssuerInvalid(PropTrustedCertificates, "trusted certificate name '"+name+"' is repeated")
		}
		names[name] = true
		if blankCertificates && entry.Certificate == "" {
			continue
		}
		cert, err := ParseTrustedCertificate(entry.Certificate)
		if err != nil {
			return vcIssuerInvalid(PropTrustedCertificates,
				"trusted certificate '"+name+"' is not a single PEM-encoded X.509 certificate")
		}
		if raws[string(cert.Raw)] {
			return vcIssuerInvalid(PropTrustedCertificates,
				"trusted certificate '"+name+"' duplicates another certificate")
		}
		raws[string(cert.Raw)] = true
		if now.After(cert.NotAfter) {
			if rejectExpired {
				return vcIssuerInvalid(PropTrustedCertificates, "trusted certificate '"+name+"' has expired")
			}
			log.GetLogger().Warn(ctx, "Trusted certificate of a credential issuer connection has expired",
				log.String("certificateName", name))
		}
	}
	return nil
}

// reconcileVCIssuerUpdate checks an update of a credential issuer connection against the stored one.
// The credential issuer cannot change, and a trusted certificate sent without its PEM keeps the stored
// certificate of the same name. The request's properties are rewritten with the carried certificates.
func reconcileVCIssuerUpdate(ctx context.Context, requested, stored *providers.IDPDTO) *tidcommon.ServiceError {
	if GetPropertyValue(requested.Properties, PropCredentialIssuer) !=
		GetPropertyValue(stored.Properties, PropCredentialIssuer) {
		return &ErrorIDPCredentialIssuerImmutable
	}

	requestedCerts, err := TrustedCertificates(requested)
	if err != nil {
		return &tidcommon.InternalServerError
	}
	storedCerts, err := TrustedCertificates(stored)
	if err != nil {
		return &tidcommon.InternalServerError
	}
	storedByName := make(map[string]string, len(storedCerts))
	for _, entry := range storedCerts {
		storedByName[entry.Name] = entry.Certificate
	}
	for i, entry := range requestedCerts {
		if entry.Certificate != "" {
			continue
		}
		certificate, ok := storedByName[entry.Name]
		if !ok {
			return ErrorIDPTrustedCertificateMissing.WithParams(map[string]string{"name": entry.Name})
		}
		requestedCerts[i].Certificate = certificate
	}

	encoded, err := json.Marshal(requestedCerts)
	if err != nil {
		return &tidcommon.InternalServerError
	}
	prop, err := cmodels.NewProperty(PropTrustedCertificates, string(encoded), false)
	if err != nil {
		return &tidcommon.InternalServerError
	}
	for i := range requested.Properties {
		if requested.Properties[i].GetName() == PropTrustedCertificates {
			requested.Properties[i] = *prop
		}
	}
	return validateTrustedCertificates(ctx, requestedCerts, false, false)
}
