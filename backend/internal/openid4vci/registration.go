// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vci

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
	"sync"

	"github.com/thunder-id/thunderid/internal/openid4vc"
	"github.com/thunder-id/thunderid/internal/openid4vc/regcert"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/vc/credential"
)

// registrationCertificateParameter is the credential issuer metadata parameter that carries the issuer's
// registration certificate by value. ETSI TS 119 472-3 is to name it; until that is confirmed the
// parameter is registration_certificate.
const registrationCertificateParameter = "registration_certificate"

// registeredOfferings lists the credential configurations the issuer offers, as the coverage check of its
// registration certificate reads them.
func registeredOfferings(
	ctx context.Context, creds credential.CredentialConfigurationServiceInterface,
) []regcert.OfferedCredential {
	configs, svcErr := creds.ListCredentialConfigurations(security.WithRuntimeContext(ctx))
	if svcErr != nil {
		log.GetLogger().Error(ctx, "Failed to list credential configurations for the registration certificate check")
		return nil
	}
	return toOffered(configs)
}

func toOffered(configs []credential.CredentialConfigurationDTO) []regcert.OfferedCredential {
	out := make([]regcert.OfferedCredential, 0, len(configs))
	for _, c := range configs {
		format := c.Format
		if format == "" {
			format = credential.DefaultCredentialFormat
		}
		out = append(out, regcert.OfferedCredential{ID: c.Handle, Format: format, Type: c.VCT})
	}
	return out
}

// registrationCoverage remembers the issuer certificate and credential configurations last checked, so a
// coverage gap is logged once when either changes rather than on every metadata request.
type registrationCoverage struct {
	mu  sync.Mutex
	key string
}

// addRegistrationCertificate publishes the deployment's issuer registration certificate in the metadata,
// and logs, once per change, a credential configuration it does not register. Issuance is not refused:
// the wallet decides.
func (s *openid4vciService) addRegistrationCertificate(
	ctx context.Context, metadata map[string]interface{}, configs []credential.CredentialConfigurationDTO,
) {
	rc := openid4vc.RegistrationCertificatesFor(ctx, "")
	cert := strings.TrimSpace(rc.IssuerCertificate)
	if cert == "" {
		return
	}
	metadata[registrationCertificateParameter] = cert

	offered := toOffered(configs)
	parts := make([]string, 0, len(offered)+1)
	for _, o := range offered {
		parts = append(parts, o.ID+"\x00"+o.Format+"\x00"+o.Type)
	}
	sort.Strings(parts)
	digest := sha256.Sum256([]byte(cert + "\x01" + strings.Join(parts, "\x01")))
	key := hex.EncodeToString(digest[:])
	s.registration.mu.Lock()
	changed := s.registration.key != key
	s.registration.key = key
	s.registration.mu.Unlock()
	if !changed {
		return
	}
	_, report, _ := openid4vc.VerifyIssuerCertificate(ctx, rc)
	if failed := report.Failed(); len(failed) > 0 {
		log.GetLogger().Warn(ctx, "The issuer's registration certificate fails its checks; publishing it",
			log.String("checks", regcert.Summary(failed)))
	}
	if coverage, ok := report.Get(regcert.CheckCoverage); ok && coverage.State != regcert.StateOK {
		log.GetLogger().Warn(ctx, "The issuer's registration certificate does not register every credential "+
			"configuration", log.String("coverage", coverage.Message))
	}
}
