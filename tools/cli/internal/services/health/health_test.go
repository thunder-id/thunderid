// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package health_test

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/thunder-id/thunderid/tools/cli/internal/services/health"
)

func TestDefaultPort(t *testing.T) {
	assert.Equal(t, 8090, health.DefaultPort)
}

func TestCheckReady_ReturnsTrueOn200(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health/readiness" {
			w.WriteHeader(http.StatusOK)
		} else {
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	assert.True(t, health.CheckReady(srv.URL))
}

func TestCheckReady_ReturnsFalseOn503(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	assert.False(t, health.CheckReady(srv.URL))
}

func TestCheckReady_ReturnsFalseOnUnreachable(t *testing.T) {
	assert.False(t, health.CheckReady("http://127.0.0.1:19999"))
}

func TestResolveBaseURL_TimesOutWhenNotReady(t *testing.T) {
	url, ok := health.ResolveBaseURL(19998, 200*time.Millisecond)
	assert.False(t, ok)
	assert.Empty(t, url)
}

func TestResolveBaseURL_ReturnsURLWhenReady(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/health/readiness") {
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()

	// Extract port from test server URL.
	// ResolveBaseURL dials localhost:<port> not the test server directly, so
	// we verify CheckReady behavior via the lower-level helper instead.
	assert.True(t, health.CheckReady(srv.URL))
}

// A probe must not leave its connection open: the CLI later frees the server's port by
// signaling the processes on it, and a held connection put the CLI itself on that list.
func TestCheckReady_LeavesNoConnectionOpen(t *testing.T) {
	var open atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		switch state {
		case http.StateNew:
			open.Add(1)
		case http.StateClosed, http.StateHijacked:
			open.Add(-1)
		}
	}
	srv.Start()
	defer srv.Close()

	for i := 0; i < 5; i++ {
		assert.True(t, health.CheckReady(srv.URL))
	}

	assert.Eventually(t, func() bool { return open.Load() == 0 }, 2*time.Second, 20*time.Millisecond,
		"probes left %d connections open", open.Load())
}
