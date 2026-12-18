// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/export"
	syshttp "github.com/thunder-id/thunderid/internal/system/http"
)

// testGatewayClient is a gateway client whose clients follow gateway.allow_private_addresses as the
// test has set it, as the one the service manager builds does.
func testGatewayClient() *gatewayClient {
	return newGatewayClient(syshttp.Initialize(allowPrivateAddresses()))
}

// gatewayFor serves an import over TLS and returns the gateway registered for it, trusting the
// server's certificate the way a registration naming caCertificate does.
func gatewayFor(t *testing.T, handler http.HandlerFunc) *Gateway {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	certificate := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	return &Gateway{ID: "gw-1", BaseURL: server.URL, CACertificate: string(certificate)}
}

// The import is posted to the gateway with its key in the management API key header, verified
// against the certificate authority the registration names.
func TestTheClientPostsTheImportWithTheKey(t *testing.T) {
	var got gatewayImportRequest
	var presented string
	gw := gatewayFor(t, func(w http.ResponseWriter, r *http.Request) {
		presented = r.Header.Get(constants.APIKeyHeaderName)
		assert.Equal(t, "/import/managed", r.URL.Path)
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"summary":{"failed":0}}`))
	})

	answer, plain, err := testGatewayClient().Import(context.Background(), gw, "the-key",
		gatewayImportRequest{Content: "docs", DryRun: true})

	require.NoError(t, err)
	assert.False(t, plain, "the managed import is not a fallback")
	assert.JSONEq(t, `{"summary":{"failed":0}}`, string(answer))
	assert.Equal(t, "the-key", presented)
	assert.Equal(t, "docs", got.Content)
	assert.True(t, got.DryRun)
}

// A gateway that predates the managed import answers 404 for it, so the deploy goes to the plain
// import with the same body and key.
func TestTheClientFallsBackToThePlainImportWhenThereIsNoManagedImport(t *testing.T) {
	var paths []string
	var got gatewayImportRequest
	var presented string
	gw := gatewayFor(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.URL.Path == "/import/managed" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		presented = r.Header.Get(constants.APIKeyHeaderName)
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"summary":{"failed":0}}`))
	})

	answer, plain, err := testGatewayClient().Import(context.Background(), gw, "the-key",
		gatewayImportRequest{Content: "docs"})

	require.NoError(t, err)
	assert.True(t, plain, "a deploy through the plain import is reported")
	assert.Equal(t, []string{"/import/managed", "/import"}, paths)
	assert.JSONEq(t, `{"summary":{"failed":0}}`, string(answer))
	assert.Equal(t, "the-key", presented)
	assert.Equal(t, "docs", got.Content)
}

// Only a missing route falls back: a gateway that refuses the managed import for another reason is
// not asked again through the plain one.
func TestTheClientDoesNotFallBackForOtherRefusals(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusInternalServerError} {
		var paths []string
		gw := gatewayFor(t, func(w http.ResponseWriter, r *http.Request) {
			paths = append(paths, r.URL.Path)
			w.WriteHeader(status)
		})

		_, _, err := testGatewayClient().Import(context.Background(), gw, "k", gatewayImportRequest{})

		assert.True(t, errors.Is(err, errGatewayRefused), "status %d", status)
		assert.Equal(t, []string{"/import/managed"}, paths, "status %d", status)
	}
}

// A gateway with neither import is reported as refusing, and nothing was written.
func TestTheClientReportsAGatewayWithNoImport(t *testing.T) {
	gw := gatewayFor(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) })

	_, _, err := testGatewayClient().Import(context.Background(), gw, "k", gatewayImportRequest{})

	assert.True(t, errors.Is(err, errGatewayRefused))
}

// A gateway answering with anything but success is reported as refusing.
func TestTheClientReportsARefusal(t *testing.T) {
	gw := gatewayFor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})

	_, _, err := testGatewayClient().Import(context.Background(), gw, "wrong", gatewayImportRequest{})

	assert.True(t, errors.Is(err, errGatewayRefused))
}

// A gateway the dialer refuses for its private address is never called.
func TestAnImportRefusedForAPrivateAddressIsReported(t *testing.T) {
	refusePrivateAddresses(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })

	_, _, err = testGatewayClient().Import(context.Background(),
		&Gateway{ID: "gw-1", BaseURL: "https://" + listener.Addr().String()}, "k", gatewayImportRequest{})

	require.Error(t, err)
	assert.True(t, errors.Is(err, syshttp.ErrPrivateAddress), "the dialer did not refuse the address")
}

// Verification stays on: a gateway whose certificate the registration does not trust is refused,
// and so is a certificate authority that is not a certificate.
func TestTheClientVerifiesTheGateway(t *testing.T) {
	gw := gatewayFor(t, func(http.ResponseWriter, *http.Request) {})

	untrusted := *gw
	untrusted.CACertificate = ""
	_, _, err := testGatewayClient().Import(context.Background(), &untrusted, "k", gatewayImportRequest{})
	assert.Error(t, err)

	broken := *gw
	broken.CACertificate = "not a certificate"
	_, _, err = testGatewayClient().Import(context.Background(), &broken, "k", gatewayImportRequest{})
	assert.Error(t, err)
}

// The key is never sent over plain HTTP: a gateway registered at an http address is refused.
func TestTheClientRefusesAPlainHTTPGateway(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	t.Cleanup(server.Close)

	_, _, err := testGatewayClient().Import(context.Background(), &Gateway{ID: "gw-1", BaseURL: server.URL}, "k",
		gatewayImportRequest{})

	assert.Error(t, err)
	assert.False(t, called, "the key was sent over plain HTTP")
}

// A redirect is not followed, so the key's header is never handed to where it points.
func TestTheClientFollowsNoRedirect(t *testing.T) {
	followed := false
	target := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { followed = true }))
	t.Cleanup(target.Close)
	gw := gatewayFor(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/import/managed", http.StatusTemporaryRedirect)
	})

	_, err := testGatewayClient().ListVariables(context.Background(), gw, "k", StoreListQuery{})

	var refusal *StoreRefusal
	require.ErrorAs(t, err, &refusal)
	assert.Equal(t, http.StatusTemporaryRedirect, refusal.Status)
	assert.False(t, followed, "the redirect was followed")
}

// Unless the deployment allows gateways on private addresses, a gateway whose name resolves to one
// is refused as it is dialed, so the key never reaches something inside this plane's own network.
func TestTheClientRefusesAPrivateAddressUnlessAllowed(t *testing.T) {
	refusePrivateAddresses(t)
	called := false
	gw := gatewayFor(t, func(http.ResponseWriter, *http.Request) { called = true })

	_, _, err := testGatewayClient().Import(context.Background(), gw, "k", gatewayImportRequest{})

	require.Error(t, err)
	assert.True(t, errors.Is(err, syshttp.ErrPrivateAddress), "refused for another reason: %v", err)
	assert.False(t, called, "the key was sent to a private address")

	configureGateway(5, true)
	_, _, err = testGatewayClient().Import(context.Background(), gw, "k", gatewayImportRequest{})
	assert.NoError(t, err)
	assert.True(t, called)
}

// An export is posted to the gateway with its key, and each file the gateway answers with is read.
func TestTheClientExportsWithTheKeyAndReadsEachFile(t *testing.T) {
	withRuntime(t)
	var asked export.ExportRequest
	gw := gatewayFor(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/export", r.URL.Path)
		assert.Equal(t, "the-key", r.Header.Get(constants.APIKeyHeaderName))
		assert.Equal(t, constants.ContentTypeJSON, r.Header.Get(constants.ContentTypeHeaderName))
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&asked))
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(export.JSONExportResponse{
			Files: []export.ExportFile{{ResourceType: "application", ResourceID: "app-1", Content: "name: App"}},
		})
	})

	exported, err := testGatewayClient().Export(context.Background(), gw, "the-key", &export.ExportRequest{
		Applications: []string{"app-1"}, Options: &export.ExportOptions{ValueReferences: true}})

	require.NoError(t, err)
	require.Len(t, exported.Files, 1)
	assert.Equal(t, "app-1", exported.Files[0].ResourceID)
	assert.True(t, asked.Options.ValueReferences)
}

// A gateway refusing the export is reported with its status and the code it named.
func TestTheClientReportsTheCodeAGatewayRefusedAnExportWith(t *testing.T) {
	withRuntime(t)
	gw := gatewayFor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"code":"EXP-1007"}`))
	})

	_, err := testGatewayClient().Export(context.Background(), gw, "k", &export.ExportRequest{})

	var refusal *exportRefusal
	require.ErrorAs(t, err, &refusal)
	assert.Equal(t, http.StatusForbidden, refusal.status)
	assert.Equal(t, "EXP-1007", refusal.code)
	assert.Equal(t, "EXP-1007, status 403", refusal.Error())
}

// A refusal that names no code, or whose body is not JSON, is reported by its status alone.
func TestTheClientReportsARefusedExportThatNamesNoCode(t *testing.T) {
	withRuntime(t)
	gw := gatewayFor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("<html>bad gateway</html>"))
	})

	_, err := testGatewayClient().Export(context.Background(), gw, "k", &export.ExportRequest{})

	var refusal *exportRefusal
	require.ErrorAs(t, err, &refusal)
	assert.Equal(t, "status 502", refusal.Error())
}

// An export larger than a version may hold is reported as such, not as the gateway being unreachable.
func TestTheClientReportsAnExportThatIsTooLarge(t *testing.T) {
	withRuntime(t)
	gw := gatewayFor(t, func(w http.ResponseWriter, _ *http.Request) {
		chunk := make([]byte, 1<<20)
		for written := 0; written <= maxExportAnswer; written += len(chunk) {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	})

	_, err := testGatewayClient().Export(context.Background(), gw, "k", &export.ExportRequest{})

	assert.ErrorIs(t, err, errExportTooLarge)
}

// An answer that ends before its length is an error reading the gateway's answer.
func TestTheClientReportsAnExportItCouldNotReadToTheEnd(t *testing.T) {
	withRuntime(t)
	gw := gatewayFor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("{"))
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	})

	_, err := testGatewayClient().Export(context.Background(), gw, "k", &export.ExportRequest{})

	require.Error(t, err)
	assert.NotErrorIs(t, err, errExportTooLarge)
	assert.Contains(t, err.Error(), "failed to read the gateway's answer")
}

// A success that is not an export is an error reading the gateway's export.
func TestTheClientReportsAnExportThatIsNotJSON(t *testing.T) {
	withRuntime(t)
	gw := gatewayFor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("not json"))
	})

	_, err := testGatewayClient().Export(context.Background(), gw, "k", &export.ExportRequest{})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to read the gateway's export")
}
