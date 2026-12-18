// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vc

import (
	"context"
	"crypto/x509"
	"strings"
	"sync"

	"github.com/thunder-id/thunderid/internal/openid4vc/regcert"
	"github.com/thunder-id/thunderid/internal/system/log"
)

// maxRegistrationCertificateLength bounds a registration certificate.
const maxRegistrationCertificateLength = 64 << 10

// The running server's part of the issuer registration certificate checks: the signing certificate of the
// issuer, whose organizationIdentifier a certificate's sub must equal, and the credential configurations the
// issuer offers. Each is installed at the composition root by the plane that has it; one that is missing
// leaves its check with a warning.
var (
	regMu      sync.RWMutex
	issuerCert *x509.Certificate
	offeredFn  func(ctx context.Context) []regcert.OfferedCredential
)

// SetIssuerAccessCertificate installs the certificate that signs the issued credentials.
func SetIssuerAccessCertificate(c *x509.Certificate) {
	regMu.Lock()
	defer regMu.Unlock()
	issuerCert = c
}

// SetOfferedCredentials installs the source of the credential configurations the issuer offers.
func SetOfferedCredentials(fn func(ctx context.Context) []regcert.OfferedCredential) {
	regMu.Lock()
	defer regMu.Unlock()
	offeredFn = fn
}

// issuerInstalled reports whether the issuer has installed its signing certificate yet.
func issuerInstalled() bool {
	regMu.RLock()
	defer regMu.RUnlock()
	return issuerCert != nil
}

// ResetRegistration removes what the Set functions installed. Tests use it.
func ResetRegistration() {
	regMu.Lock()
	defer regMu.Unlock()
	issuerCert, offeredFn = nil, nil
}

// RegistrationCertificatesFor returns the registration certificate settings in effect for a project, the
// deployment's for an empty project. It is empty until Initialize runs.
func RegistrationCertificatesFor(ctx context.Context, projectID string) RegistrationCertificates {
	s, ok := LookupProject(ctx, projectID)
	if !ok || s.RegistrationCertificates == nil {
		return RegistrationCertificates{}
	}
	return *s.RegistrationCertificates
}

// VerifyIssuerCertificate checks the issuer's registration certificate of the settings against the
// signing certificate and the credential configurations the issuer offers. ok is false when the settings
// name none. The chain and the status of the certificate are left to the wallets: the server holds no
// registrar trust anchors, so those checks report that they were not made.
func VerifyIssuerCertificate(
	ctx context.Context, rc RegistrationCertificates,
) (cert *regcert.Certificate, report regcert.Report, ok bool) {
	if strings.TrimSpace(rc.IssuerCertificate) == "" {
		return nil, nil, false
	}
	regMu.RLock()
	issuer, offered := issuerCert, offeredFn
	regMu.RUnlock()
	opts := regcert.Options{Role: regcert.RoleIssuer, DeferTrust: true,
		ExpectedSubject: regcert.OrganizationIdentifier(issuer)}
	if offered != nil {
		opts.Offered = offered(ctx)
	}
	cert, report = regcert.Verify(ctx, strings.TrimSpace(rc.IssuerCertificate), opts)
	return cert, report, true
}

// validateRegistrationCertificates checks the registration certificates block: an issuer certificate that
// passes its checks. A check that passes with a warning, such as a credential configuration the
// certificate does not list, is logged, not refused.
func validateRegistrationCertificates(ctx context.Context, rc RegistrationCertificates) error {
	if len(rc.IssuerCertificate) > maxRegistrationCertificateLength {
		return invalid("registrationCertificates.issuerCertificate is longer than %d bytes",
			maxRegistrationCertificateLength)
	}
	if !issuerInstalled() {
		// Declarative settings are validated while the server starts, before the issuer installs its
		// signing certificate, and a control plane has no issuer at all: only the token can be checked
		// then. The issuer checks the certificate in full when it serves its metadata.
		if strings.TrimSpace(rc.IssuerCertificate) != "" {
			if _, err := regcert.Parse(rc.IssuerCertificate); err != nil {
				return invalid("registrationCertificates.issuerCertificate: %v", err)
			}
		}
		return nil
	}
	_, report, ok := VerifyIssuerCertificate(ctx, rc)
	if !ok {
		return nil
	}
	if report.HasErrors() {
		return invalid("registrationCertificates.issuerCertificate failed these checks: %s",
			regcert.Summary(report.Failed()))
	}
	if warnings := report.Warnings(); len(warnings) > 0 {
		log.GetLogger().With(log.String(log.LoggerKeyComponentName, "OpenID4VC")).Warn(ctx,
			"The issuer's registration certificate passed with warnings",
			log.String("warnings", regcert.Summary(warnings)))
	}
	return nil
}
