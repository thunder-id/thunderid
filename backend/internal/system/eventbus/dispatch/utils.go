// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package dispatch

import (
	"bytes"
	"crypto/x509"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/thunder-id/thunderid/internal/system/config"
	syshttp "github.com/thunder-id/thunderid/internal/system/http"
	"github.com/thunder-id/thunderid/internal/system/outboundauth"
	"github.com/thunder-id/thunderid/internal/system/outboundauth/httpauth"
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

// isValidDispatcherID reports whether id has the form a subscription id is built from.
func isValidDispatcherID(id string) bool {
	return len(id) <= maxDispatcherIDLen && dispatcherIDPattern.MatchString(id)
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

// newHTTPClient builds a dispatcher's client: no redirects, and the system roots plus the dispatcher's own
// certificate authorities when it names a file.
func newHTTPClient(clients syshttp.OutboundClientFactoryInterface, timeout time.Duration, caFile string) (
	syshttp.HTTPClientInterface, error) {
	if caFile == "" {
		return clients.NewHTTPClientWithoutRedirects(timeout), nil
	}
	if !filepath.IsAbs(caFile) {
		caFile = filepath.Join(config.GetServerRuntime().ServerHome, caFile)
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
	return clients.NewHTTPClientWithRootCAs(timeout, roots), nil
}
