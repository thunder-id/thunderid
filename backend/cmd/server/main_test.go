// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/cryptolib"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/revocationcache"
	"github.com/thunder-id/thunderid/internal/system/security"
)

func TestCreateHTTPServer_WithHTTPOnly(t *testing.T) {
	logger := log.GetLogger()

	cfg := &config.Config{
		Server: engineconfig.ServerConfig{
			Hostname: "localhost",
			Port:     0,
			HTTPOnly: true,
			Timeouts: engineconfig.ServerTimeouts{ReadHeaderSeconds: 7, WriteSeconds: 180, IdleSeconds: 90},
		},
	}

	mux := http.NewServeMux()
	server := createHTTPServer(context.Background(), logger, cfg, mux, nil, nil)

	assert.Equal(t, "localhost:0", server.Addr)
	assert.NotNil(t, server.Handler)
	// The timeouts are the configured ones, so a slow route such as an apply can be given room.
	assert.Equal(t, 7*time.Second, server.ReadHeaderTimeout)
	assert.Equal(t, 180*time.Second, server.WriteTimeout)
	assert.Equal(t, 90*time.Second, server.IdleTimeout)
}

// A configuration built without default.json still gets a server with every timeout set, so the header
// read keeps its guard against slow clients.
func TestCreateHTTPServer_UnsetTimeoutsFallBackToTheShippedOnes(t *testing.T) {
	cfg := &config.Config{Server: engineconfig.ServerConfig{Hostname: "localhost", HTTPOnly: true}}

	server := createHTTPServer(context.Background(), log.GetLogger(), cfg, http.NewServeMux(), nil, nil)

	assert.Equal(t, 10*time.Second, server.ReadHeaderTimeout)
	assert.Equal(t, 10*time.Second, server.WriteTimeout)
	assert.Equal(t, 120*time.Second, server.IdleTimeout)
}

func TestCreateListener_Success(t *testing.T) {
	logger := log.GetLogger()
	server := &http.Server{
		Addr:              "127.0.0.1:8080",
		ReadHeaderTimeout: time.Second,
	}

	stubListener := &stubNetListener{
		addr: &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 8080},
	}

	callCount := 0
	originalListen := netListen
	netListen = func(network, address string) (net.Listener, error) {
		callCount++
		assert.Equal(t, "tcp", network)
		assert.Equal(t, server.Addr, address)
		return stubListener, nil
	}
	t.Cleanup(func() {
		netListen = originalListen
	})

	ln := createListener(context.Background(), logger, server)

	assert.Equal(t, 1, callCount)
	assert.Equal(t, stubListener, ln)
}

func TestCreateListener_ExitsOnError(t *testing.T) {
	const helperEnv = "TEST_CREATE_LISTENER_EXIT"
	if os.Getenv(helperEnv) == "1" {
		originalListen := netListen
		netListen = func(_ string, _ string) (net.Listener, error) {
			return nil, errors.New("listen failure")
		}
		defer func() {
			netListen = originalListen
		}()

		logger := log.GetLogger()
		server := &http.Server{
			Addr:              "invalid-address",
			ReadHeaderTimeout: time.Second,
		}
		createListener(context.Background(), logger, server)
		return
	}

	runExitHelper(t, helperEnv, "TestCreateListener_ExitsOnError")
}

func TestCreateTLSListener_Success(t *testing.T) {
	logger := log.GetLogger()
	server := &http.Server{
		Addr:              "127.0.0.1:8443",
		ReadHeaderTimeout: time.Second,
	}
	tlsConfig := generateTestTLSConfig(t)

	stubListener := &stubNetListener{
		addr: &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 8443},
	}

	callCount := 0
	originalTLSListen := tlsListen
	tlsListen = func(network, address string, config *tls.Config) (net.Listener, error) {
		callCount++
		assert.Equal(t, "tcp", network)
		assert.Equal(t, server.Addr, address)
		assert.Equal(t, tlsConfig, config)
		return stubListener, nil
	}
	t.Cleanup(func() {
		tlsListen = originalTLSListen
	})

	ln := createTLSListener(context.Background(), logger, server, tlsConfig)

	assert.Equal(t, 1, callCount)
	assert.Equal(t, stubListener, ln)
}

func TestCreateTLSListener_ExitsOnError(t *testing.T) {
	const helperEnv = "TEST_CREATE_TLS_LISTENER_EXIT"
	if os.Getenv(helperEnv) == "1" {
		originalTLSListen := tlsListen
		tlsListen = func(_ string, _ string, _ *tls.Config) (net.Listener, error) {
			return nil, errors.New("tls listen failure")
		}
		defer func() {
			tlsListen = originalTLSListen
		}()

		logger := log.GetLogger()
		server := &http.Server{
			Addr:              "invalid-address",
			ReadHeaderTimeout: time.Second,
		}
		createTLSListener(context.Background(), logger, server, &tls.Config{MinVersion: tls.VersionTLS12})
		return
	}

	runExitHelper(t, helperEnv, "TestCreateTLSListener_ExitsOnError")
}

func TestGetThunderHome_UsesFlagValue(t *testing.T) {
	origArgs := os.Args
	origCommandLine := flag.CommandLine
	defer func() {
		os.Args = origArgs
		flag.CommandLine = origCommandLine
	}()

	tmpDir := t.TempDir()
	flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ExitOnError)
	os.Args = []string{origArgs[0], "-serverHome", tmpDir}

	got := getThunderHome(context.Background(), log.GetLogger())
	assert.Equal(t, tmpDir, got)
}

func TestGetThunderHome_DefaultsToCWD(t *testing.T) {
	origArgs := os.Args
	origCommandLine := flag.CommandLine
	origWD, _ := os.Getwd()
	defer func() {
		os.Args = origArgs
		flag.CommandLine = origCommandLine
		_ = os.Chdir(origWD)
	}()

	tmpDir := t.TempDir()
	flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ExitOnError)
	os.Args = []string{origArgs[0]}
	_ = os.Chdir(tmpDir)

	got := getThunderHome(context.Background(), log.GetLogger())
	expectedResolved, err := filepath.EvalSymlinks(tmpDir)
	assert.NoError(t, err)
	gotResolved, err := filepath.EvalSymlinks(got)
	assert.NoError(t, err)
	assert.Equal(t, expectedResolved, gotResolved)
}

type stubNetListener struct {
	addr net.Addr
}

func (s *stubNetListener) Accept() (net.Conn, error) {
	return nil, nil
}

func (s *stubNetListener) Close() error {
	return nil
}

func (s *stubNetListener) Addr() net.Addr {
	return s.addr
}

func generateTestTLSConfig(t *testing.T) *tls.Config {
	t.Helper()
	cert := generateSelfSignedCertificate(t)

	return &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{cert},
	}
}

func generateSelfSignedCertificate(t *testing.T) tls.Certificate {
	t.Helper()

	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("failed to generate private key: %v", err)
	}

	serialNumberLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serialNumber, err := rand.Int(rand.Reader, serialNumberLimit)
	if err != nil {
		t.Fatalf("failed to generate serial number: %v", err)
	}

	template := x509.Certificate{
		SerialNumber: serialNumber,
		Subject: pkix.Name{
			CommonName: "localhost",
		},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{"localhost"},
	}

	certDER, err := x509.CreateCertificate(rand.Reader, &template, &template, &privateKey.PublicKey, privateKey)
	if err != nil {
		t.Fatalf("failed to create certificate: %v", err)
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})
	keyPEM := pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(privateKey),
	})

	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatalf("failed to parse x509 key pair: %v", err)
	}

	return cert
}

func runExitHelper(t *testing.T, envKey, testName string) {
	t.Helper()

	cmd := exec.Command(os.Args[0], "-test.run="+testName, "--") //nolint:gosec // test helper uses controlled args
	cmd.Env = append(os.Environ(), envKey+"=1")
	err := cmd.Run()

	var exitErr *exec.ExitError
	if assert.ErrorAs(t, err, &exitErr) {
		assert.Equal(t, 1, exitErr.ExitCode())
	} else {
		t.Fatalf("expected process to exit with code 1, got %v", err)
	}
}

// testAuditAPIKey is the management API key the audit test presents.
const testAuditAPIKey = "pat-0123456789abcdef"

// auditLines sends standard output to a pipe until the returned function is called, which returns the
// audit lines written to it.
func auditLines(t *testing.T) func() []string {
	t.Helper()
	reader, writer, err := os.Pipe()
	require.NoError(t, err)
	original := os.Stdout
	os.Stdout = writer
	t.Cleanup(func() { os.Stdout = original })
	return func() []string {
		os.Stdout = original
		require.NoError(t, writer.Close())
		written, err := io.ReadAll(reader)
		require.NoError(t, err)
		var lines []string
		for _, line := range strings.Split(string(written), "\n") {
			if strings.HasPrefix(line, `{"log_type":"AUDIT",`) {
				lines = append(lines, line)
			}
		}
		return lines
	}
}

// Each change a service publishes while serving a request, through the whole request chain, writes one
// audit line with the actor the security layer verified, the trace ID of the response, and the peer
// address and user agent when the peer is public. With audit off it writes none.
func TestCreateHTTPServer_AuditsTheEventAServicePublishes(t *testing.T) {
	published := []struct{ event, targetType string }{
		{audit.EventUserCreate, audit.TargetTypeUser},
		{audit.EventApplicationCreate, audit.TargetTypeApplication},
	}
	cases := []struct {
		name       string
		enabled    bool
		remoteAddr string
		wantClient map[string]string
	}{
		{
			name: "a public peer keeps its address and user agent", enabled: true, remoteAddr: "8.8.8.8:52814",
			wantClient: map[string]string{"address": "8.8.8.8", "user_agent": "audit-test/1.0"},
		},
		{name: "a private peer has no client", enabled: true, remoteAddr: "10.0.0.5:52814"},
		{name: "a loopback peer has no client", enabled: true, remoteAddr: "127.0.0.1:52814"},
		{name: "audit off", enabled: false, remoteAddr: "8.8.8.8:52814"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			enabled := tc.enabled
			cfg := &config.Config{
				Server: engineconfig.ServerConfig{
					Hostname: "localhost",
					HTTPOnly: true,
					SecurityConfig: engineconfig.SecurityConfig{
						ManagementAPIKeyHash: cryptolib.HashToken(testAuditAPIKey),
					},
				},
				Audit: config.AuditConfig{Enabled: &enabled},
			}
			config.ResetServerRuntime()
			require.NoError(t, config.InitializeServerRuntime("", cfg))
			t.Cleanup(config.ResetServerRuntime)
			security.InitDataPlanePermissions("")
			enforcer, _, err := revocationcache.Initialize(revocationcache.Config{})
			require.NoError(t, err)

			read := auditLines(t)
			bus, stopper := initEventBus(context.Background(), log.GetLogger(), cfg)
			mux := http.NewServeMux()
			mux.HandleFunc("POST /import/managed", func(w http.ResponseWriter, r *http.Request) {
				ctx := r.Context()
				for _, p := range published {
					target := audit.Ref{Type: p.targetType, ID: "id-1"}
					payload := audit.NewPayload(ctx, target, audit.ActionCreate, audit.OutcomeSucceeded)
					eventbus.TryPublish(ctx, bus, eventbus.NewEvent(ctx, p.event).With(payload.WithSubject(target)))
				}
				w.WriteHeader(http.StatusOK)
			})
			server := createHTTPServer(context.Background(), log.GetLogger(), cfg, mux, nil, enforcer)

			request := httptest.NewRequest(http.MethodPost, "/import/managed", nil)
			request.RemoteAddr = tc.remoteAddr
			request.Header.Set("User-Agent", "audit-test/1.0")
			request.Header.Set(constants.APIKeyHeaderName, testAuditAPIKey)
			response := httptest.NewRecorder()
			server.Handler.ServeHTTP(response, request)
			stopper.Stop()

			require.Equal(t, http.StatusOK, response.Code)
			lines := read()
			if !enabled {
				assert.Empty(t, lines)
				return
			}
			require.Len(t, lines, len(published))
			for i, p := range published {
				var line struct {
					Event   string            `json:"event"`
					TraceID string            `json:"trace_id"`
					Actor   map[string]string `json:"actor"`
					Target  map[string]string `json:"target"`
					Client  map[string]string `json:"client"`
				}
				require.NoError(t, json.Unmarshal([]byte(lines[i]), &line))
				assert.Equal(t, p.event, line.Event)
				assert.Equal(t, p.targetType, line.Target["type"])
				assert.Equal(t, response.Header().Get(constants.CorrelationIDHeaderName), line.TraceID)
				assert.Equal(t, map[string]string{"type": "system", "id": "management-api-key"}, line.Actor)
				assert.Equal(t, tc.wantClient, line.Client)
				if tc.wantClient == nil {
					assert.NotContains(t, lines[i], `"client"`, "a line without a client has no client key")
				}
			}
		})
	}
}

// The server runs as a Data Plane, so it enforces the Data Plane's permissions: the deployment-wide system
// root and the org tree.
func TestInitSystemPermissions_UsesTheDataPlaneSet(t *testing.T) {
	t.Cleanup(func() { security.InitControlPlanePermissions("") })
	for prefix, want := range map[string]struct{ root, org string }{
		"":     {"system", "org"},
		"mgmt": {"mgmt:system", "mgmt:org"},
	} {
		t.Run("prefix="+prefix, func(t *testing.T) {
			cfg := &config.Config{}
			cfg.Server.SecurityConfig.SystemPermissionPrefix = prefix

			initSystemPermissions(cfg)

			p := security.GetSystemPermissions()
			assert.Equal(t, want.root, p.Root)
			assert.Equal(t, want.org, p.Org)
			assert.Equal(t, want.org+":user:view", p.UserView)
			assert.Equal(t, want.org, p.AdministrationFlow)
		})
	}
}
