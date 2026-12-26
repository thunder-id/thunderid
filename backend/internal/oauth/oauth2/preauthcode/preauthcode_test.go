// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package preauthcode

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/runtimestore/inmemory"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

type PreAuthCodeTestSuite struct {
	suite.Suite
}

func TestPreAuthCodeTestSuite(t *testing.T) {
	suite.Run(t, new(PreAuthCodeTestSuite))
}

func (s *PreAuthCodeTestSuite) newRecord() *Record {
	return &Record{UserID: "u1", CredentialConfigurationIDs: []string{"pid"}, ExpiresAt: time.Now().Add(time.Minute)}
}

func (s *PreAuthCodeTestSuite) TestSaveTakeIsSingleUse() {
	ctx := context.Background()
	runtime := inmemory.Initialize("test")
	st := Initialize(runtime)
	s.Require().NoError(st.Save(ctx, "code-1", s.newRecord()))

	// The raw code is not a key of the runtime store; its digest is.
	raw, err := runtime.Get(ctx, providers.NamespaceVCIPreAuthCode, "code-1")
	s.Require().NoError(err)
	s.Nil(raw)

	taken, err := st.Take(ctx, "code-1")
	s.Require().NoError(err)
	s.Require().NotNil(taken)
	s.Equal("u1", taken.UserID)

	again, err := st.Take(ctx, "code-1")
	s.Require().NoError(err)
	s.Nil(again)
}

// TestRemoveOffer checks that the offer served by reference, which carries the code in clear, outlives a
// take of the code (a wrong transaction code puts the record back) and is removed by RemoveOffer alone.
func (s *PreAuthCodeTestSuite) TestRemoveOffer() {
	ctx := context.Background()
	runtime := inmemory.Initialize("test")
	st := Initialize(runtime)
	s.Require().NoError(runtime.Put(ctx, providers.NamespaceVCIOffer, Digest("offer-1"), []byte(`{}`), 60))
	s.Require().NoError(runtime.Put(ctx, providers.NamespaceVCIOffer, Digest("offer-2"), []byte(`{}`), 60))
	rec := s.newRecord()
	rec.OfferID = "offer-1"
	s.Require().NoError(st.Save(ctx, "code-1", rec))

	taken, err := st.Take(ctx, "code-1")
	s.Require().NoError(err)
	s.Require().NotNil(taken)
	still, err := runtime.Get(ctx, providers.NamespaceVCIOffer, Digest("offer-1"))
	s.Require().NoError(err)
	s.NotNil(still)

	s.Require().NoError(st.RemoveOffer(ctx, taken))
	gone, err := runtime.Get(ctx, providers.NamespaceVCIOffer, Digest("offer-1"))
	s.Require().NoError(err)
	s.Nil(gone)
	kept, err := runtime.Get(ctx, providers.NamespaceVCIOffer, Digest("offer-2"))
	s.Require().NoError(err)
	s.NotNil(kept)
	s.NoError(st.RemoveOffer(ctx, s.newRecord()), "a record without offer removes nothing")
}

func (s *PreAuthCodeTestSuite) TestSaveRefusesDuplicateCode() {
	ctx := context.Background()
	st := Initialize(inmemory.Initialize("test"))
	s.Require().NoError(st.Save(ctx, "dup", s.newRecord()))
	s.ErrorIs(st.Save(ctx, "dup", s.newRecord()), errCodeExists)
}

func (s *PreAuthCodeTestSuite) TestExpiredRecordIsNotReturned() {
	ctx := context.Background()
	st := Initialize(inmemory.Initialize("test"))
	rec := s.newRecord()
	rec.ExpiresAt = time.Now().Add(-time.Second)
	s.Require().NoError(st.Save(ctx, "old", rec))
	got, err := st.Take(ctx, "old")
	s.Require().NoError(err)
	s.Nil(got)
}

func (s *PreAuthCodeTestSuite) TestConcurrentTakesRedeemOnce() {
	ctx := context.Background()
	st := Initialize(inmemory.Initialize("test"))
	s.Require().NoError(st.Save(ctx, "race", s.newRecord()))

	const workers = 32
	var wg sync.WaitGroup
	var won atomic.Int32
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if rec, err := st.Take(ctx, "race"); err == nil && rec != nil {
				won.Add(1)
			}
		}()
	}
	wg.Wait()
	s.Equal(int32(1), won.Load())
}

func (s *PreAuthCodeTestSuite) TestAttemptsAllowed() {
	s.Equal(3, (&Record{}).AttemptsAllowed(3), "a record without a value uses the server's")
	s.Equal(2, (&Record{MaxAttempts: 2}).AttemptsAllowed(3))
	s.Equal(3, (&Record{MaxAttempts: 9}).AttemptsAllowed(3), "the server's limit is a ceiling")
}

func (s *PreAuthCodeTestSuite) TestMatchesTxCode() {
	rec := &Record{TxCodeHash: Digest("493536")}
	s.True(rec.MatchesTxCode("493536"))
	s.False(rec.MatchesTxCode("000000"))
	s.False(rec.MatchesTxCode(""))

	none := &Record{}
	s.True(none.MatchesTxCode(""))
	s.False(none.MatchesTxCode("1234"))
}

func (s *PreAuthCodeTestSuite) serve(clientID string, form url.Values, header map[string]string) string {
	var seen string
	next := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen = r.FormValue("client_id")
	})
	req := httptest.NewRequest(http.MethodPost, "/oauth2/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	AnonymousClientMiddleware(clientID)(next).ServeHTTP(httptest.NewRecorder(), req)
	return seen
}

func (s *PreAuthCodeTestSuite) TestAnonymousClientMiddleware() {
	preAuth := url.Values{"grant_type": {string(providers.GrantTypePreAuthorizedCode)}, "pre-authorized_code": {"x"}}

	s.Equal("wallet", s.serve("wallet", preAuth, nil), "anonymous pre-auth request gets the wallet client")
	s.Equal("", s.serve("", preAuth, nil), "no configured client: unchanged")

	named := url.Values{"grant_type": preAuth["grant_type"], "client_id": {"lissi"}}
	s.Equal("lissi", s.serve("wallet", named, nil), "a named client is kept")

	s.Equal("", s.serve("wallet", preAuth, map[string]string{"Authorization": "Basic eDp5"}),
		"a client authenticating by header is left alone")

	s.Equal("wallet", s.serve("wallet", preAuth, map[string]string{"Authorization": "DPoP stale.access.token"}),
		"a stale access token resent by the wallet does not count as client authentication")

	other := url.Values{"grant_type": {"authorization_code"}}
	s.Equal("", s.serve("wallet", other, nil), "other grants are left alone")
}
