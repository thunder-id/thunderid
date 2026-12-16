// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package statuslist

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"

	syshttp "github.com/thunder-id/thunderid/internal/system/http"
	"github.com/thunder-id/thunderid/internal/system/jose/attestation"
)

const (
	// maxTokenBytes bounds a fetched status list token.
	maxTokenBytes = 6 << 20
	// FetchTimeout bounds a status list fetch.
	FetchTimeout = 10 * time.Second
	// minCache and defaultCache bound how long a fetched list is reused when its token gives no ttl or
	// one shorter than this.
	minCache     = 30 * time.Second
	defaultCache = 5 * time.Minute
	// maxCachedLists bounds the cache; past it, expired entries are dropped, then the cache is reset.
	maxCachedLists = 512
	// failureBackoff is how long a list that could not be downloaded is not asked again: every check of a
	// credential or certificate that points to it fails at once rather than each waiting for FetchTimeout.
	failureBackoff = 30 * time.Second
)

// ErrUnavailable is returned when a status list cannot be fetched or verified.
var ErrUnavailable = errors.New("status list unavailable")

// ChainVerifier checks the x5c chain (leaf first) of a status list token at now and returns the certificate
// that signed it. It decides whom the caller trusts to publish the list.
type ChainVerifier func(chain []*x509.Certificate, now time.Time) (*x509.Certificate, error)

// Entry is a fetched and verified status list.
type Entry struct {
	List *List
	// Signer is the certificate that signed the status list token.
	Signer *x509.Certificate
	// Chain is the token's x5c chain, leaf first.
	Chain   []*x509.Certificate
	Fetched time.Time
	Expires time.Time
}

// Fetcher fetches Token Status Lists (draft-ietf-oauth-status-list) over an SSRF-guarded outbound client,
// verifies them with the caller's chain verifier, and caches them for their ttl, bounded by a maximum. A
// cached list is verified again with the caller's verifier, so callers that trust different publishers can
// share a fetcher. A list that cannot be downloaded is not asked again for failureBackoff.
type Fetcher struct {
	client   syshttp.HTTPClientInterface
	maxCache time.Duration
	// allowPrivate accepts http and private hosts, for a deployment that allows private addresses.
	allowPrivate bool

	mu    sync.Mutex
	cache map[string]Entry
	// failures holds the lists whose download failed recently, with the error to return until it expires.
	failures map[string]failure
}

// failure is a failed download kept for failureBackoff.
type failure struct {
	err   error
	until time.Time
}

// NewFetcher builds a fetcher. maxCache bounds how long a list is reused; an hour when not positive.
func NewFetcher(client syshttp.HTTPClientInterface, maxCache time.Duration, allowPrivate bool) *Fetcher {
	if maxCache <= 0 {
		maxCache = time.Hour
	}
	return &Fetcher{client: client, maxCache: maxCache, allowPrivate: allowPrivate, cache: map[string]Entry{},
		failures: map[string]failure{}}
}

// Get returns the status list published at uri, from the cache while it is fresh. maxCache, when positive,
// overrides the fetcher's bound for this call.
func (f *Fetcher) Get(
	ctx context.Context, uri string, now time.Time, maxCache time.Duration, verify ChainVerifier,
) (Entry, error) {
	if verify == nil {
		return Entry{}, fmt.Errorf("%w: no trusted publisher", ErrUnavailable)
	}
	if maxCache <= 0 {
		maxCache = f.maxCache
	}
	f.mu.Lock()
	entry, ok := f.cache[uri]
	f.mu.Unlock()
	if ok && now.Before(entry.Expires) && now.Before(entry.Fetched.Add(maxCache)) {
		signer, err := verify(entry.Chain, now)
		if err != nil {
			return Entry{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
		}
		entry.Signer = signer
		return entry, nil
	}

	entry, err := f.fetch(ctx, uri, now, maxCache, verify)
	if err != nil {
		return Entry{}, err
	}
	f.mu.Lock()
	delete(f.failures, uri)
	defer f.mu.Unlock()
	if len(f.cache) >= maxCachedLists {
		for k, v := range f.cache {
			if !now.Before(v.Expires) {
				delete(f.cache, k)
			}
		}
		if len(f.cache) >= maxCachedLists {
			f.cache = map[string]Entry{}
		}
	}
	f.cache[uri] = entry
	return entry, nil
}

// Status returns the status of ref in its list, verified with verify. It fails when the list cannot be
// fetched or verified, or the index is outside it.
func (f *Fetcher) Status(ctx context.Context, ref Reference, verify ChainVerifier) (uint8, error) {
	entry, err := f.Get(ctx, ref.URI, time.Now(), 0, verify)
	if err != nil {
		return 0, err
	}
	status, err := entry.List.Status(ref.Index)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	return status, nil
}

// fetch downloads the list at uri and verifies it with verify. A download that failed less than
// failureBackoff ago is not tried again. Only download failures are remembered: a token that fails
// verification may pass another caller's verifier, and a request its caller cancelled says nothing of the
// list.
func (f *Fetcher) fetch(
	ctx context.Context, uri string, now time.Time, maxCache time.Duration, verify ChainVerifier,
) (Entry, error) {
	f.mu.Lock()
	last, failed := f.failures[uri]
	f.mu.Unlock()
	if failed && now.Before(last.until) {
		return Entry{}, last.err
	}
	body, err := f.download(ctx, uri)
	if err != nil {
		if ctx.Err() == nil {
			f.rememberFailure(uri, err, now)
		}
		return Entry{}, err
	}
	return ParseToken(string(body), uri, verify, now, maxCache)
}

// download reads the status list token published at uri.
func (f *Fetcher) download(ctx context.Context, uri string) ([]byte, error) {
	if f.client == nil {
		return nil, fmt.Errorf("%w: no outbound client", ErrUnavailable)
	}
	if err := f.checkURI(uri); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, uri, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	req.Header.Set("Accept", MediaType)
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: status list returned HTTP %d", ErrUnavailable, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxTokenBytes+1))
	if err != nil || len(body) > maxTokenBytes {
		return nil, fmt.Errorf("%w: unreadable status list", ErrUnavailable)
	}
	return body, nil
}

// rememberFailure keeps a failed download for failureBackoff, bounded like the cache.
func (f *Fetcher) rememberFailure(uri string, err error, now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.failures) >= maxCachedLists {
		for k, v := range f.failures {
			if !now.Before(v.until) {
				delete(f.failures, k)
			}
		}
		if len(f.failures) >= maxCachedLists {
			f.failures = map[string]failure{}
		}
	}
	f.failures[uri] = failure{err: err, until: now.Add(failureBackoff)}
}

// checkURI requires an https URL whose host is no private address literal; a deployment that allows
// private addresses also accepts http. The outbound client re-checks resolved addresses when it dials.
func (f *Fetcher) checkURI(uri string) error {
	if !f.allowPrivate {
		return syshttp.IsSSRFSafeURL(uri)
	}
	u, err := url.Parse(uri)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return fmt.Errorf("invalid status list URI")
	}
	return nil
}

// ParseToken verifies a status list token (section 5.1): typ statuslist+jwt, an x5c chain verify accepts, a
// valid signature, sub equal to the URI it was fetched from, and an unexpired exp. The entry expires at the
// token's ttl or exp, bounded by maxCache.
func ParseToken(raw, uri string, verify ChainVerifier, now time.Time, maxCache time.Duration) (Entry, error) {
	tok, err := attestation.Decode(raw)
	if err != nil {
		return Entry{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	if tok.Typ() != TokenType {
		return Entry{}, fmt.Errorf("%w: typ must be %s", ErrUnavailable, TokenType)
	}
	if verify == nil {
		return Entry{}, fmt.Errorf("%w: no trusted publisher", ErrUnavailable)
	}
	chain, err := tok.Chain()
	if err != nil {
		return Entry{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	signer, err := verify(chain, now)
	if err != nil {
		return Entry{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	if err := tok.VerifyWithKey(signer.PublicKey); err != nil {
		return Entry{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	if tok.String("sub") != uri {
		return Entry{}, fmt.Errorf("%w: sub does not match the status list URI", ErrUnavailable)
	}
	expires := now.Add(defaultCache)
	exp, hasExp := tok.Time("exp")
	if hasExp {
		if !now.Before(exp) {
			return Entry{}, fmt.Errorf("%w: status list expired", ErrUnavailable)
		}
		if exp.Before(expires) {
			expires = exp
		}
	}
	if ttl, ok := tok.Payload["ttl"].(float64); ok && ttl > 0 {
		cache := max(time.Duration(ttl)*time.Second, minCache)
		expires = now.Add(cache)
		if hasExp && exp.Before(expires) {
			expires = exp
		}
	}
	if maxCache > 0 {
		if limit := now.Add(maxCache); expires.After(limit) {
			expires = limit
		}
	}

	claim, ok := tok.Payload["status_list"].(map[string]interface{})
	if !ok {
		return Entry{}, fmt.Errorf("%w: status_list claim missing", ErrUnavailable)
	}
	bits, _ := claim["bits"].(float64)
	lst, _ := claim["lst"].(string)
	list, err := Decode(lst, int(bits))
	if err != nil {
		return Entry{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	return Entry{List: list, Signer: signer, Chain: chain, Fetched: now, Expires: expires}, nil
}
