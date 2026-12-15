// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package idp

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/url"
	"slices"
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

// decodeTrustedCertificates decodes the trusted certificates a credential issuer connection request carries.
func decodeTrustedCertificates(dto *providers.IDPDTO) ([]TrustedCertificate, *tidcommon.ServiceError) {
	certificates, err := TrustedCertificates(dto)
	if err != nil {
		return nil, invalidTrustedCertificates()
	}
	return certificates, nil
}

// invalidTrustedCertificates returns the error for trusted certificates that are not a list of named
// certificates within the supported count.
func invalidTrustedCertificates() *tidcommon.ServiceError {
	return ErrorIDPInvalidTrustedCertificates.WithParams(map[string]string{
		"max": strconv.Itoa(maxTrustedCertificates)})
}

// validateVCIssuerProperties validates the credential issuer and subject claim of a credential issuer
// connection, and stores both trimmed. The issuer's scheme and host must be lowercase, with no user info,
// query or fragment, as the issuer is compared exactly with a credential's iss.
func validateVCIssuerProperties(properties []cmodels.Property) *tidcommon.ServiceError {
	issuer := trimProperty(properties, PropCredentialIssuer)
	parsed, err := url.Parse(issuer)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || !strings.HasPrefix(issuer, "https://") ||
		parsed.Host != strings.ToLower(parsed.Host) || parsed.User != nil || strings.ContainsAny(issuer, "?#") {
		return &ErrorIDPInvalidCredentialIssuer
	}

	subjectClaim := trimProperty(properties, PropSubjectClaim)
	if strings.Contains(subjectClaim, ":") || slices.Contains(strings.Split(subjectClaim, "."), "") {
		return &ErrorIDPInvalidSubjectClaim
	}
	return nil
}

// validateTrustedCertificates enforces named, unique trusted certificates that each parse as one X.509
// certificate, within the supported limit. At least one is required. An expired certificate is refused
// unless the context allows it or an update carried it over from the stored connection, and is logged as a
// warning otherwise.
func validateTrustedCertificates(ctx context.Context, certificates []TrustedCertificate, carried map[string]bool,
	logger *log.Logger) *tidcommon.ServiceError {
	if len(certificates) == 0 || len(certificates) > maxTrustedCertificates {
		return invalidTrustedCertificates()
	}
	now := time.Now()
	names := make(map[string]bool, len(certificates))
	raws := make(map[string]bool, len(certificates))
	for _, entry := range certificates {
		name := strings.TrimSpace(entry.Name)
		if name == "" {
			return invalidTrustedCertificates()
		}
		if names[name] {
			return ErrorIDPDuplicateTrustedCertificate.WithParams(map[string]string{"name": name})
		}
		names[name] = true
		cert, err := ParseTrustedCertificate(entry.Certificate)
		if err != nil {
			return ErrorIDPInvalidTrustedCertificate.WithParams(map[string]string{"name": name})
		}
		if raws[string(cert.Raw)] {
			return ErrorIDPDuplicateTrustedCertificate.WithParams(map[string]string{"name": name})
		}
		raws[string(cert.Raw)] = true
		if now.After(cert.NotAfter) {
			if !carried[entry.Name] && !expiredCertificatesAllowed(ctx) {
				return ErrorIDPTrustedCertificateExpired.WithParams(map[string]string{"name": name})
			}
			logger.Warn(ctx, "Trusted certificate of a credential issuer connection has expired",
				log.String("certificateName", name))
		}
	}
	return nil
}

// reconcileVCIssuerUpdate checks the trusted certificates of a credential issuer connection update against the
// stored ones. A trusted certificate sent without its PEM keeps the stored certificate of the same name. The
// request's properties are rewritten with the carried certificates.
func reconcileVCIssuerUpdate(ctx context.Context, requested, stored *providers.IDPDTO,
	logger *log.Logger) *tidcommon.ServiceError {
	requestedCerts, svcErr := decodeTrustedCertificates(requested)
	if svcErr != nil {
		return svcErr
	}
	storedCerts, err := TrustedCertificates(stored)
	if err != nil {
		logger.Error(ctx, "Failed to decode the stored trusted certificates of a credential issuer connection",
			log.Error(err), log.String(log.LoggerKeyIDPID, stored.ID))
		return &tidcommon.InternalServerError
	}
	storedByName := make(map[string]string, len(storedCerts))
	for _, entry := range storedCerts {
		storedByName[entry.Name] = entry.Certificate
	}
	carried := make(map[string]bool, len(requestedCerts))
	for i, entry := range requestedCerts {
		// An unnamed entry is left for validateTrustedCertificates to refuse.
		if entry.Certificate != "" || strings.TrimSpace(entry.Name) == "" {
			continue
		}
		certificate, ok := storedByName[entry.Name]
		if !ok {
			return ErrorIDPTrustedCertificateMissing.WithParams(map[string]string{"name": entry.Name})
		}
		requestedCerts[i].Certificate = certificate
		carried[entry.Name] = true
	}
	if svcErr := validateTrustedCertificates(ctx, requestedCerts, carried, logger); svcErr != nil {
		return svcErr
	}

	encoded, err := json.Marshal(requestedCerts)
	if err != nil {
		logger.Error(ctx, "Failed to encode the trusted certificates of a credential issuer connection",
			log.Error(err), log.String(log.LoggerKeyIDPID, stored.ID))
		return &tidcommon.InternalServerError
	}
	prop, err := cmodels.NewProperty(PropTrustedCertificates, string(encoded), false)
	if err != nil {
		logger.Error(ctx, "Failed to create property", log.String("propertyName", PropTrustedCertificates),
			log.Error(err))
		return &tidcommon.InternalServerError
	}
	for i := range requested.Properties {
		if requested.Properties[i].GetName() == PropTrustedCertificates {
			requested.Properties[i] = *prop
		}
	}
	return nil
}
