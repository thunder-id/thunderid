// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package dispatch

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/thunder-id/thunderid/internal/system/config"
	syshttp "github.com/thunder-id/thunderid/internal/system/http"
	"github.com/thunder-id/thunderid/internal/system/outboundauth"
	"github.com/thunder-id/thunderid/internal/system/outboundauth/httpauth"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
)

// DecodeSettings decodes a dispatcher's adapter settings into target, a pointer to the adapter's settings
// struct with yaml tags. A key the struct does not declare is an error, so a misspelled setting stops startup
// instead of being ignored.
func DecodeSettings(settings map[string]interface{}, target interface{}) error {
	if len(settings) == 0 {
		return nil
	}
	encoded, err := yaml.Marshal(settings)
	if err != nil {
		return fmt.Errorf("failed to read the settings: %w", err)
	}
	decoder := yaml.NewDecoder(bytes.NewReader(encoded))
	decoder.KnownFields(true)
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("invalid settings: %w", err)
	}
	return nil
}

// isValidDispatcherID reports whether id is a handle short enough to name a subscription.
func isValidDispatcherID(id string) bool {
	return len(id) <= maxDispatcherIDLen && sysutils.IsValidHandle(id)
}

// parseReceiverURL accepts an absolute https URL, or an http URL to a loopback host, since the body carries
// user and client identifiers and often credentials.
func parseReceiverURL(raw string) (*url.URL, error) {
	parsed, ok := httpauth.ParseEndpointURL(raw)
	if !ok {
		return nil, errInvalidURL
	}
	if parsed.Scheme != "https" && !httpauth.IsLoopbackHost(parsed.Hostname()) {
		return nil, errInvalidURL
	}
	return parsed, nil
}

// newAuthenticator builds the authenticator for a dispatcher's credentials.
func newAuthenticator(cfg config.EventDispatcherAuthentication) (httpauth.Authenticator, error) {
	auth, err := httpauth.New(outboundauth.Config{Type: outboundauth.Type(cfg.Type), Properties: cfg.Properties})
	if err != nil {
		return nil, fmt.Errorf("invalid authentication: %w", err)
	}
	return auth, nil
}

// newHTTPClient builds a dispatcher's client. It dials through the factory's dialer, so the same address
// guard applies, and returns a 3xx response instead of following it. It accepts TLS 1.2 or later whatever the
// server's own minimum, since RFC 8935 section 5.3 requires only TLS 1.2 of a receiver. It trusts the system
// roots, plus the dispatcher's own certificate authorities when it names a file, read from serverHome when
// the path is relative.
func newHTTPClient(clients syshttp.OutboundClientFactoryInterface, timeout time.Duration, caFile,
	serverHome string) (syshttp.HTTPClientInterface, error) {
	roots, err := rootCAs(caFile, serverHome)
	if err != nil {
		return nil, err
	}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			DialContext: clients.NewDialer(timeout).DialContext,
			// #nosec G402 -- TLS 1.2 is the minimum RFC 8935 requires a receiver to support.
			TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots},
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, nil
}

// rootCAs returns nil, for the system roots, when caFile is empty, and otherwise the system roots plus the
// certificate authorities in caFile.
func rootCAs(caFile, serverHome string) (*x509.CertPool, error) {
	if caFile == "" {
		return nil, nil
	}
	if !filepath.IsAbs(caFile) {
		caFile = filepath.Join(serverHome, caFile)
	}
	pem, err := os.ReadFile(filepath.Clean(caFile))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errInvalidCAFile, err)
	}
	roots, err := x509.SystemCertPool()
	if err != nil || roots == nil {
		roots = x509.NewCertPool()
	}
	if !roots.AppendCertsFromPEM(pem) {
		return nil, errInvalidCAFile
	}
	return roots, nil
}
