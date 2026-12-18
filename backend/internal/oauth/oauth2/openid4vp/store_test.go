// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vp

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/runtimestore/inmemory"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// identityCrypto is a no-op RuntimeCryptoProvider for tests: it exercises the
// marshal/encrypt/decrypt/parse path without a real symmetric key.
type identityCrypto struct {
	providers.RuntimeCryptoProvider
}

func (identityCrypto) Encrypt(
	_ context.Context, _ *providers.KeyRef, _ string, _ map[string]interface{}, content []byte,
) ([]byte, *providers.CryptoDetails, error) {
	return content, nil, nil
}

func (identityCrypto) Decrypt(
	_ context.Context, _ *providers.KeyRef, _ string, _ map[string]interface{}, content []byte,
) ([]byte, error) {
	return content, nil
}

// failingDecryptCrypto encrypts as identity but fails to decrypt, to exercise the read error path.
type failingDecryptCrypto struct{ identityCrypto }

func (failingDecryptCrypto) Decrypt(
	_ context.Context, _ *providers.KeyRef, _ string, _ map[string]interface{}, _ []byte,
) ([]byte, error) {
	return nil, errors.New("decrypt failed")
}

// failingEncryptCrypto fails to encrypt, to exercise the write error path.
type failingEncryptCrypto struct{ identityCrypto }

func (failingEncryptCrypto) Encrypt(
	_ context.Context, _ *providers.KeyRef, _ string, _ map[string]interface{}, _ []byte,
) ([]byte, *providers.CryptoDetails, error) {
	return nil, nil, errors.New("encrypt failed")
}

// errRuntimeStore is a RuntimeStoreProvider whose reads and writes always fail,
// to exercise the store-error handling paths.
type errRuntimeStore struct{}

func (errRuntimeStore) Put(context.Context, providers.RuntimeStoreNamespace, string, []byte, int64) error {
	return errors.New("store failure")
}

func (errRuntimeStore) PutIfNotExists(
	context.Context, providers.RuntimeStoreNamespace, string, []byte, int64,
) (bool, error) {
	return false, errors.New("store failure")
}

func (errRuntimeStore) Get(context.Context, providers.RuntimeStoreNamespace, string) ([]byte, error) {
	return nil, errors.New("store failure")
}

func (errRuntimeStore) Update(context.Context, providers.RuntimeStoreNamespace, string, []byte) error {
	return errors.New("store failure")
}

func (errRuntimeStore) Delete(context.Context, providers.RuntimeStoreNamespace, string) error {
	return errors.New("store failure")
}

func (errRuntimeStore) Take(context.Context, providers.RuntimeStoreNamespace, string) ([]byte, error) {
	return nil, errors.New("store failure")
}

func (errRuntimeStore) ExtendTTL(context.Context, providers.RuntimeStoreNamespace, string, int64) error {
	return errors.New("store failure")
}

func (errRuntimeStore) CompareFieldAndSwap(
	context.Context, providers.RuntimeStoreNamespace, string, string, string, []byte,
) (bool, error) {
	return false, errors.New("store failure")
}

// OpenID4VPStoreTestSuite exercises the openID4VPStore adapter against a real in-memory
// runtime store, verifying the encrypt/marshal/namespace round-trip and not-found semantics.
type OpenID4VPStoreTestSuite struct {
	suite.Suite
	store openID4VPStoreInterface
	ctx   context.Context
}

func TestOpenID4VPStoreTestSuite(t *testing.T) {
	suite.Run(t, new(OpenID4VPStoreTestSuite))
}

func (suite *OpenID4VPStoreTestSuite) SetupTest() {
	suite.store = newOpenID4VPStore(identityCrypto{}, inmemory.Initialize("test-deployment"))
	suite.ctx = context.Background()
}

func (suite *OpenID4VPStoreTestSuite) TestRoundTripCompleted() {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	suite.Require().NoError(err)

	expiry := time.Now().Add(time.Minute)
	st := &RequestState{
		State:        "state-1",
		VerifierID:   "eudi-pid",
		ResponseMode: providers.ResponseModeDirectPost,
		Nonce:        "nonce-1",
		EphemeralKey: key,
		ClientID:     "x509_hash:abc",
		RequestURI:   "https://verifier.example/openid4vp/request?state=state-1",
		WalletURI:    "openid4vp://?client_id=x509_hash%3Aabc",
		Status:       StatusCompleted,
		Result: &VerifiedPresentation{
			KeyBindingThumbprint: "jkt-1",
			Claims:               map[string]interface{}{"given_name": "Erika"},
		},
		ExpiresAt:     expiry,
		ClientName:    "Shop",
		ClientLogoURI: "https://shop.example/logo.png",
	}
	suite.Require().NoError(suite.store.SaveRequestState(suite.ctx, st))

	rs, ok := suite.store.GetRequestState(suite.ctx, "state-1")
	suite.Require().True(ok)
	suite.Equal("Shop", rs.ClientName)
	suite.Equal("https://shop.example/logo.png", rs.ClientLogoURI)
	suite.Require().NotNil(rs)
	suite.Equal("state-1", rs.State)
	suite.Equal("eudi-pid", rs.VerifierID)
	suite.Equal(providers.ResponseModeDirectPost, rs.ResponseMode)
	suite.Equal("nonce-1", rs.Nonce)
	suite.Equal("openid4vp://?client_id=x509_hash%3Aabc", rs.WalletURI)
	suite.Equal(StatusCompleted, rs.Status)
	suite.Require().NotNil(rs.EphemeralKey)
	suite.True(key.Equal(rs.EphemeralKey))
	suite.Require().NotNil(rs.Result)
	suite.Equal("Erika", rs.Result.Claims["given_name"])
	suite.WithinDuration(expiry, rs.ExpiresAt, time.Second)
}

func (suite *OpenID4VPStoreTestSuite) TestRoundTripPending() {
	st := &RequestState{State: "state-2", Status: StatusPending, ExpiresAt: time.Now().Add(time.Minute)}
	suite.Require().NoError(suite.store.SaveRequestState(suite.ctx, st))

	rs, ok := suite.store.GetRequestState(suite.ctx, "state-2")
	suite.Require().True(ok)
	suite.Equal(StatusPending, rs.Status)
	suite.Nil(rs.EphemeralKey)
	suite.Nil(rs.Result)
	suite.Nil(rs.ValidatedVP)
}

func (suite *OpenID4VPStoreTestSuite) TestRoundTripVerified() {
	st := &RequestState{
		State:                       "state-3",
		Status:                      StatusVerified,
		Result:                      &VerifiedPresentation{KeyBindingThumbprint: "jkt-1"},
		ValidatedVP:                 json.RawMessage(`"vp-token"`),
		RequireUserCodeConfirmation: true,
		ExpiresAt:                   time.Now().Add(time.Minute),
	}
	suite.Require().NoError(suite.store.SaveRequestState(suite.ctx, st))

	rs, ok := suite.store.GetRequestState(suite.ctx, "state-3")
	suite.Require().True(ok)
	suite.Equal(StatusVerified, rs.Status)
	suite.Equal(json.RawMessage(`"vp-token"`), rs.ValidatedVP)
	suite.True(rs.RequireUserCodeConfirmation)
}

func (suite *OpenID4VPStoreTestSuite) TestRoundTripUserCodeIssued() {
	userCodeExpiry := time.Now().Add(30 * time.Second)
	st := &RequestState{
		State:                     "state-user-code",
		Status:                    StatusUserCodeIssued,
		UserCodeHash:              "user-code-hash",
		UserCodeExpiresAt:         userCodeExpiry,
		UserCodeAttemptsRemaining: 2,
		ExpiresAt:                 time.Now().Add(time.Minute),
	}
	suite.Require().NoError(suite.store.SaveRequestState(suite.ctx, st))

	rs, ok := suite.store.GetRequestState(suite.ctx, "state-user-code")
	suite.Require().True(ok)
	suite.Equal(StatusUserCodeIssued, rs.Status)
	suite.Equal("user-code-hash", rs.UserCodeHash)
	suite.WithinDuration(userCodeExpiry, rs.UserCodeExpiresAt, time.Second)
	suite.Equal(2, rs.UserCodeAttemptsRemaining)
}

func (suite *OpenID4VPStoreTestSuite) TestRoundTripObjectPresentation() {
	// Key order, duplicate keys, whitespace, unescaped characters and large numbers are all kept.
	vp := json.RawMessage(`{ "type": ["VerifiablePresentation"], "name": "Erika  M & <Co> ",` +
		` "id": 9007199254740993, "a": 1, "a": 2 }`)
	st := &RequestState{
		State: "state-4", Status: StatusCompleted, ValidatedVP: vp, ExpiresAt: time.Now().Add(time.Minute),
	}
	suite.Require().NoError(suite.store.SaveRequestState(suite.ctx, st))

	// The presentation must not be embedded as JSON, which a JSONB column would rewrite.
	data, err := (&openID4VPStore{}).encode(suite.ctx, st)
	suite.Require().NoError(err)
	var stored map[string]interface{}
	suite.Require().NoError(json.Unmarshal(data, &stored))
	suite.IsType("", stored["ValidatedVP"])

	rs, ok := suite.store.GetRequestState(suite.ctx, "state-4")
	suite.Require().True(ok)
	suite.Equal(string(vp), string(rs.ValidatedVP))
}

// SaveRequestState overwrites the existing entry, so status transitions are persisted.
func (suite *OpenID4VPStoreTestSuite) TestUpsertOverwrites() {
	st := &RequestState{State: "state-3", Status: StatusPending, ExpiresAt: time.Now().Add(time.Minute)}
	suite.Require().NoError(suite.store.SaveRequestState(suite.ctx, st))

	st.Status = StatusFailed
	st.FailureReason = "untrusted_issuer"
	suite.Require().NoError(suite.store.SaveRequestState(suite.ctx, st))

	rs, ok := suite.store.GetRequestState(suite.ctx, "state-3")
	suite.Require().True(ok)
	suite.Equal(StatusFailed, rs.Status)
	suite.Equal("untrusted_issuer", rs.FailureReason)
}

func (suite *OpenID4VPStoreTestSuite) TestGetNotFound() {
	rs, ok := suite.store.GetRequestState(suite.ctx, "missing")
	suite.False(ok)
	suite.Nil(rs)
}

func (suite *OpenID4VPStoreTestSuite) TestDelete() {
	st := &RequestState{State: "state-4", Status: StatusPending, ExpiresAt: time.Now().Add(time.Minute)}
	suite.Require().NoError(suite.store.SaveRequestState(suite.ctx, st))
	suite.Require().NoError(suite.store.DeleteRequestState(suite.ctx, "state-4"))

	_, ok := suite.store.GetRequestState(suite.ctx, "state-4")
	suite.False(ok)
}

// Only the first take of a state reports it as removed.
func (suite *OpenID4VPStoreTestSuite) TestTake() {
	st := &RequestState{State: "state-5", Status: StatusCompleted, ExpiresAt: time.Now().Add(time.Minute)}
	suite.Require().NoError(suite.store.SaveRequestState(suite.ctx, st))

	taken, err := suite.store.TakeRequestState(suite.ctx, "state-5")
	suite.Require().NoError(err)
	suite.True(taken)
	_, ok := suite.store.GetRequestState(suite.ctx, "state-5")
	suite.False(ok)

	taken, err = suite.store.TakeRequestState(suite.ctx, "state-5")
	suite.Require().NoError(err)
	suite.False(taken)
}

func (suite *OpenID4VPStoreTestSuite) TestTakeStoreError() {
	store := newOpenID4VPStore(identityCrypto{}, errRuntimeStore{})
	taken, err := store.TakeRequestState(suite.ctx, "s")
	suite.False(taken)
	suite.ErrorContains(err, "failed to take request state")
}

// A decrypt failure on read yields not-found rather than a partially built state.
func (suite *OpenID4VPStoreTestSuite) TestReadDecryptError() {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	suite.Require().NoError(err)

	store := newOpenID4VPStore(failingDecryptCrypto{}, inmemory.Initialize("test-deployment"))
	st := &RequestState{
		State: "state-5", EphemeralKey: key, Status: StatusPending, ExpiresAt: time.Now().Add(time.Minute),
	}
	suite.Require().NoError(store.SaveRequestState(suite.ctx, st))

	rs, ok := store.GetRequestState(suite.ctx, "state-5")
	suite.False(ok)
	suite.Nil(rs)
}

// A runtime-store error on write is surfaced as an error.
func (suite *OpenID4VPStoreTestSuite) TestSaveStoreError() {
	store := newOpenID4VPStore(identityCrypto{}, errRuntimeStore{})
	st := &RequestState{State: "s", Status: StatusPending, ExpiresAt: time.Now().Add(time.Minute)}
	suite.Error(store.SaveRequestState(suite.ctx, st))
}

// An ephemeral-key encryption failure is surfaced as an error.
func (suite *OpenID4VPStoreTestSuite) TestSaveEncryptError() {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	suite.Require().NoError(err)
	store := newOpenID4VPStore(failingEncryptCrypto{}, inmemory.Initialize("test-deployment"))
	st := &RequestState{State: "s", EphemeralKey: key, Status: StatusPending, ExpiresAt: time.Now().Add(time.Minute)}
	suite.Error(store.SaveRequestState(suite.ctx, st))
}

// A state whose result cannot be marshaled is surfaced as an error.
func (suite *OpenID4VPStoreTestSuite) TestSaveMarshalError() {
	store := newOpenID4VPStore(identityCrypto{}, inmemory.Initialize("test-deployment"))
	st := &RequestState{
		State: "s", Status: StatusPending, ExpiresAt: time.Now().Add(time.Minute),
		Result: &VerifiedPresentation{Claims: map[string]interface{}{"bad": make(chan int)}},
	}
	suite.Error(store.SaveRequestState(suite.ctx, st))
}

// A runtime-store error on read is logged and reported as not-found.
func (suite *OpenID4VPStoreTestSuite) TestGetStoreError() {
	store := newOpenID4VPStore(identityCrypto{}, errRuntimeStore{})
	rs, ok := store.GetRequestState(suite.ctx, "s")
	suite.False(ok)
	suite.Nil(rs)
}

// A malformed stored record is logged and reported as not-found.
func (suite *OpenID4VPStoreTestSuite) TestGetUnmarshalError() {
	prov := inmemory.Initialize("test-deployment")
	suite.Require().NoError(prov.Put(suite.ctx, providers.NamespaceVPState, "bad", []byte("not-json"), 60))
	rs, ok := newOpenID4VPStore(identityCrypto{}, prov).GetRequestState(suite.ctx, "bad")
	suite.False(ok)
	suite.Nil(rs)
}

// A stored ephemeral key that is not valid PKCS#8 is reported as not-found.
func (suite *OpenID4VPStoreTestSuite) TestGetBadEphemeralKey() {
	prov := inmemory.Initialize("test-deployment")
	blob := []byte(`{"State":"s","EphemeralKey":"bm90LWtleQ==","Status":"PENDING"}`)
	suite.Require().NoError(prov.Put(suite.ctx, providers.NamespaceVPState, "s", blob, 60))
	rs, ok := newOpenID4VPStore(identityCrypto{}, prov).GetRequestState(suite.ctx, "s")
	suite.False(ok)
	suite.Nil(rs)
}

// A stored ephemeral key that is valid PKCS#8 but not an EC key is reported as not-found.
func (suite *OpenID4VPStoreTestSuite) TestGetNonECEphemeralKey() {
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	suite.Require().NoError(err)
	pkcs8, err := x509.MarshalPKCS8PrivateKey(rsaKey)
	suite.Require().NoError(err)
	blob, err := json.Marshal(storedRequestState{State: "s", Status: StatusPending, EphemeralKey: pkcs8})
	suite.Require().NoError(err)

	prov := inmemory.Initialize("test-deployment")
	suite.Require().NoError(prov.Put(suite.ctx, providers.NamespaceVPState, "s", blob, 60))
	rs, ok := newOpenID4VPStore(identityCrypto{}, prov).GetRequestState(suite.ctx, "s")
	suite.False(ok)
	suite.Nil(rs)
}

// A swap succeeds when the stored revision matches, persists the new state with the next revision,
// and advances the caller's revision.
func (suite *OpenID4VPStoreTestSuite) TestCompareAndSwapMatchingRevision() {
	st := &RequestState{State: "s", Nonce: "n", Status: StatusPending, ExpiresAt: time.Now().Add(time.Minute)}
	suite.Require().NoError(suite.store.SaveRequestState(suite.ctx, st))

	updated := *st
	updated.Status = StatusFailed
	updated.FailureReason = "rejected"
	swapped, err := suite.store.CompareAndSwapRequestState(suite.ctx, &updated)
	suite.Require().NoError(err)
	suite.True(swapped)
	suite.Equal("1", updated.Revision)

	got, ok := suite.store.GetRequestState(suite.ctx, "s")
	suite.Require().True(ok)
	suite.Equal(StatusFailed, got.Status)
	suite.Equal("rejected", got.FailureReason)
	suite.Equal("n", got.Nonce)
	suite.Equal("1", got.Revision)
}

// Two writers that loaded the same revision cannot both swap, even when the status is unchanged.
func (suite *OpenID4VPStoreTestSuite) TestCompareAndSwapStaleRevision() {
	st := &RequestState{State: "s", Status: StatusVerified, ExpiresAt: time.Now().Add(time.Minute)}
	suite.Require().NoError(suite.store.SaveRequestState(suite.ctx, st))

	first := *st
	first.FailureReason = "first"
	second := *st
	second.FailureReason = "second"

	swapped, err := suite.store.CompareAndSwapRequestState(suite.ctx, &first)
	suite.Require().NoError(err)
	suite.True(swapped)

	swapped, err = suite.store.CompareAndSwapRequestState(suite.ctx, &second)
	suite.Require().NoError(err)
	suite.False(swapped)
	suite.Equal("", second.Revision)

	got, ok := suite.store.GetRequestState(suite.ctx, "s")
	suite.Require().True(ok)
	suite.Equal("first", got.FailureReason)
	suite.Equal("1", got.Revision)

	// Retrying from the freshly read state succeeds.
	got.FailureReason = "second"
	swapped, err = suite.store.CompareAndSwapRequestState(suite.ctx, got)
	suite.Require().NoError(err)
	suite.True(swapped)
	suite.Equal("2", got.Revision)
}

func (suite *OpenID4VPStoreTestSuite) TestNextRevision() {
	suite.Equal("1", nextRevision(""))
	suite.Equal("2", nextRevision("1"))
	suite.Equal("10", nextRevision("9"))
}

// A swap on an absent state is rejected without error.
func (suite *OpenID4VPStoreTestSuite) TestCompareAndSwapNotFound() {
	st := &RequestState{State: "missing", Status: StatusFailed, ExpiresAt: time.Now().Add(time.Minute)}
	swapped, err := suite.store.CompareAndSwapRequestState(suite.ctx, st)
	suite.NoError(err)
	suite.False(swapped)
}

// A runtime-store error during the swap is surfaced as an error.
func (suite *OpenID4VPStoreTestSuite) TestCompareAndSwapStoreError() {
	store := newOpenID4VPStore(identityCrypto{}, errRuntimeStore{})
	st := &RequestState{State: "s", Status: StatusFailed, ExpiresAt: time.Now().Add(time.Minute)}
	swapped, err := store.CompareAndSwapRequestState(suite.ctx, st)
	suite.Error(err)
	suite.False(swapped)
}

// An encoding failure is surfaced as an error before the store is touched.
func (suite *OpenID4VPStoreTestSuite) TestCompareAndSwapEncodeError() {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	suite.Require().NoError(err)
	store := newOpenID4VPStore(failingEncryptCrypto{}, inmemory.Initialize("test-deployment"))
	st := &RequestState{State: "s", EphemeralKey: key, Status: StatusFailed, ExpiresAt: time.Now().Add(time.Minute)}
	swapped, err := store.CompareAndSwapRequestState(suite.ctx, st)
	suite.Error(err)
	suite.False(swapped)
}

func (suite *OpenID4VPStoreTestSuite) TestTTLUntil() {
	suite.Equal(int64(1), ttlUntil(time.Now().Add(-time.Minute)))
	suite.GreaterOrEqual(ttlUntil(time.Now().Add(90*time.Second)), int64(90))
}
