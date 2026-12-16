// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package statuslist

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func publisher(t *testing.T) (*ecdsa.PrivateKey, *x509.Certificate) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "publisher"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	cert, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	return key, cert
}

func token(t *testing.T, key *ecdsa.PrivateKey, cert *x509.Certificate, sub string, statuses map[int]uint8) string {
	t.Helper()
	lst, err := Encode(64, statuses)
	require.NoError(t, err)
	header, _ := json.Marshal(map[string]interface{}{"alg": "ES256", "typ": TokenType,
		"x5c": []string{base64.StdEncoding.EncodeToString(cert.Raw)}})
	claims, _ := json.Marshal(map[string]interface{}{"sub": sub, "iat": time.Now().Unix(),
		"exp": time.Now().Add(time.Hour).Unix(), "ttl": 60,
		"status_list": map[string]interface{}{"bits": 2, "lst": lst}})
	input := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(claims)
	digest := sha256.Sum256([]byte(input))
	r, s, err := ecdsa.Sign(rand.Reader, key, digest[:])
	require.NoError(t, err)
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func trusting(cert *x509.Certificate) ChainVerifier {
	return func(chain []*x509.Certificate, _ time.Time) (*x509.Certificate, error) {
		if len(chain) > 0 && chain[0].Equal(cert) {
			return chain[0], nil
		}
		return nil, errors.New("untrusted")
	}
}

func TestFetcherStatus(t *testing.T) {
	key, cert := publisher(t)
	_, other := publisher(t)
	var hits atomic.Int32
	var body atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(body.Load().(string)))
	}))
	t.Cleanup(srv.Close)
	uri := srv.URL + "/list"
	body.Store(token(t, key, cert, uri, map[int]uint8{2: Invalid}))
	f := NewFetcher(srv.Client(), 0, true)
	ctx := context.Background()

	status, err := f.Status(ctx, Reference{Index: 2, URI: uri}, trusting(cert))
	require.NoError(t, err)
	require.Equal(t, Invalid, status)
	status, err = f.Status(ctx, Reference{Index: 1, URI: uri}, trusting(cert))
	require.NoError(t, err)
	require.Equal(t, Valid, status)
	require.EqualValues(t, 1, hits.Load(), "cached")

	// A cached list is verified again with the caller's verifier.
	_, err = f.Status(ctx, Reference{Index: 1, URI: uri}, trusting(other))
	require.ErrorIs(t, err, ErrUnavailable)
	_, err = f.Status(ctx, Reference{Index: 1000, URI: uri}, trusting(cert))
	require.ErrorIs(t, err, ErrUnavailable)
	_, err = f.Status(ctx, Reference{Index: 1, URI: uri}, nil)
	require.ErrorIs(t, err, ErrUnavailable)

	// Without private addresses, a plain http URL is refused; without a client nothing is fetched.
	_, err = NewFetcher(srv.Client(), time.Minute, false).Status(ctx, Reference{Index: 1, URI: uri}, trusting(cert))
	require.ErrorIs(t, err, ErrUnavailable)
	_, err = NewFetcher(nil, time.Minute, true).Status(ctx, Reference{Index: 1, URI: uri}, trusting(cert))
	require.ErrorIs(t, err, ErrUnavailable)
}

func TestFetcherFailureBackoff(t *testing.T) {
	key, cert := publisher(t)
	var hits atomic.Int32
	var up atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if !up.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(token(t, key, cert, "http://"+r.Host+r.URL.Path, nil)))
	}))
	t.Cleanup(srv.Close)
	uri := srv.URL + "/list"
	f := NewFetcher(srv.Client(), 0, true)
	ctx := context.Background()
	now := time.Now()

	// A failed download is not tried again until failureBackoff has passed.
	_, err := f.Get(ctx, uri, now, 0, trusting(cert))
	require.ErrorIs(t, err, ErrUnavailable)
	up.Store(true)
	_, err = f.Get(ctx, uri, now.Add(failureBackoff/2), 0, trusting(cert))
	require.ErrorIs(t, err, ErrUnavailable)
	require.EqualValues(t, 1, hits.Load(), "failure remembered")
	_, err = f.Get(ctx, uri, now.Add(failureBackoff), 0, trusting(cert))
	require.NoError(t, err)
	require.EqualValues(t, 2, hits.Load())

	// A token that fails verification is not remembered: another caller may trust its publisher.
	_, other := publisher(t)
	g := NewFetcher(srv.Client(), 0, true)
	_, err = g.Get(ctx, uri, now, 0, trusting(other))
	require.ErrorIs(t, err, ErrUnavailable)
	_, err = g.Get(ctx, uri, now, 0, trusting(cert))
	require.NoError(t, err)

	// A request its caller cancelled is not remembered either.
	up.Store(false)
	h := NewFetcher(srv.Client(), 0, true)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = h.Get(cancelled, uri, now, 0, trusting(cert))
	require.ErrorIs(t, err, ErrUnavailable)
	up.Store(true)
	_, err = h.Get(ctx, uri, now, 0, trusting(cert))
	require.NoError(t, err)
}

func TestParseTokenFailures(t *testing.T) {
	key, cert := publisher(t)
	good := token(t, key, cert, "https://x/l", nil)
	now := time.Now()
	_, err := ParseToken(good, "https://x/other", trusting(cert), now, time.Hour)
	require.ErrorIs(t, err, ErrUnavailable)
	_, err = ParseToken(good, "https://x/l", nil, now, time.Hour)
	require.ErrorIs(t, err, ErrUnavailable)
	_, err = ParseToken("garbage", "https://x/l", trusting(cert), now, time.Hour)
	require.ErrorIs(t, err, ErrUnavailable)
	entry, err := ParseToken(good, "https://x/l", trusting(cert), now, time.Minute)
	require.NoError(t, err)
	require.False(t, entry.Expires.After(now.Add(time.Minute)))
	require.Len(t, entry.Chain, 1)
}
