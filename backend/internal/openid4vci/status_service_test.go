// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vci

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/thunder-id/thunderid/internal/system/deployment"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/vc/credential"
	"github.com/thunder-id/thunderid/internal/vc/statuslist"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/sysauthzmock"
	"github.com/thunder-id/thunderid/tests/mocks/usermock"
	"github.com/thunder-id/thunderid/tests/mocks/vc/credentialmock"
)

// memoryStatusStore is an in-memory statusStoreInterface.
type memoryStatusStore struct {
	mu   sync.Mutex
	rows map[string]*IssuedCredentialStatus
}

func newMemoryStatusStore() *memoryStatusStore {
	return &memoryStatusStore{rows: map[string]*IssuedCredentialStatus{}}
}

func (m *memoryStatusStore) insert(_ context.Context, c IssuedCredentialStatus) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.rows {
		if r.ListID == c.ListID && r.Index == c.Index {
			return false, nil
		}
	}
	m.rows[c.ID] = &c
	return true, nil
}

func (m *memoryStatusStore) statuses(_ context.Context, listID string, now time.Time) (map[int]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[int]string{}
	for _, r := range m.rows {
		if r.ListID == listID && r.Status != credentialStatusValid && r.ExpiresAt.After(now) {
			out[r.Index] = r.Status
		}
	}
	return out, nil
}

func (m *memoryStatusStore) bySubject(_ context.Context, sub string, _ time.Time) ([]IssuedCredentialStatus, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []IssuedCredentialStatus
	for _, r := range m.rows {
		if r.SubjectID == sub {
			out = append(out, *r)
		}
	}
	return out, nil
}

func (m *memoryStatusStore) get(_ context.Context, id string) (*IssuedCredentialStatus, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r, ok := m.rows[id]; ok {
		c := *r
		return &c, nil
	}
	return nil, nil
}

func (m *memoryStatusStore) setStatus(_ context.Context, id, status string, now time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.rows[id]
	if !ok || r.Status == credentialStatusInvalid {
		return false, nil
	}
	r.Status, r.UpdatedAt = status, now
	return true, nil
}

type statusFixture struct {
	svc       *openid4vciService
	store     *memoryStatusStore
	issuerKey *ecdsa.PrivateKey
	users     *usermock.UserServiceInterfaceMock
	authz     *sysauthzmock.SystemAuthorizationServiceInterfaceMock
}

func newStatusFixture(t *testing.T, listSize int) *statusFixture {
	issuerKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	provider := newTestVerifyCryptoProvider(t)
	provider.EXPECT().Sign(mock.Anything, mock.Anything, "ES256", mock.Anything).
		RunAndReturn(func(_ context.Context, _ providers.KeyRef, _ string, content []byte) ([]byte, error) {
			digest := sha256.Sum256(content)
			return ecdsa.SignASN1(rand.Reader, issuerKey, digest[:])
		}).Maybe()
	store := newMemoryStatusStore()
	users := usermock.NewUserServiceInterfaceMock(t)
	authz := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(t)
	svc := &openid4vciService{
		cfg: serviceConfig{
			CredentialIssuer: testIssuer, BaseURL: testIssuer,
			StatusList: statusListPolicy{ListSize: listSize, TTL: time.Minute, MinValidity: 24 * time.Hour},
		},
		cryptoProvider: provider, signingKeyRef: providers.KeyRef{KeyID: "kid"}, signingAlg: "ES256",
		x5c: []string{"MIIB"}, statuses: store, userService: users, authz: authz,
	}
	return &statusFixture{svc: svc, store: store, issuerKey: issuerKey, users: users, authz: authz}
}

func (f *statusFixture) allow(userID string, allowed bool) {
	f.users.EXPECT().GetUser(inRuntimeContext, userID, false).
		Return(&providers.User{ID: userID, OUID: "ou-1"}, nil).Maybe()
	f.authz.EXPECT().IsActionAllowed(mock.Anything, security.ActionIssueVC, mock.Anything).
		Return(allowed, nil).Maybe()
}

// decodeStatusToken checks the token's signature with the issuer key and returns its header and claims.
func (f *statusFixture) decodeStatusToken(t *testing.T, token string) (map[string]interface{}, map[string]interface{}) {
	parts := strings.Split(token, ".")
	require.Len(t, parts, 3)
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	require.NoError(t, err)
	require.Len(t, sig, 64)
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	r, s := new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])
	require.True(t, ecdsa.Verify(&f.issuerKey.PublicKey, digest[:], r, s), "signed with the issuer key")
	var header, claims map[string]interface{}
	h, _ := base64.RawURLEncoding.DecodeString(parts[0])
	c, _ := base64.RawURLEncoding.DecodeString(parts[1])
	require.NoError(t, json.Unmarshal(h, &header))
	require.NoError(t, json.Unmarshal(c, &claims))
	return header, claims
}

func TestAllocateStatus(t *testing.T) {
	f := newStatusFixture(t, 1024)
	ctx := context.Background()
	now := time.Now()

	none, err := f.svc.allocateStatus(ctx, "u1", "pid", now, time.Hour, false)
	require.NoError(t, err)
	require.Nil(t, none, "a credential valid for less than the minimum carries no status")

	ref, err := f.svc.allocateStatus(ctx, "u1", "pid", now, 30*24*time.Hour, false)
	require.NoError(t, err)
	require.Equal(t, testIssuer+statusListPath+"/1", ref.URI)
	require.GreaterOrEqual(t, ref.Index, 0)
	require.Less(t, ref.Index, 1024)
	require.Len(t, f.store.rows, 1)

	// A credential that requires a status gets one however short its validity, as the eudi conformance profile asks.
	forced, err := f.svc.allocateStatus(ctx, "u1", "pid", now, time.Hour, true)
	require.NoError(t, err)
	require.NotNil(t, forced)

	f.svc.statuses = nil
	off, err := f.svc.allocateStatus(ctx, "u1", "pid", now, 30*24*time.Hour, false)
	require.NoError(t, err)
	require.Nil(t, off, "no status while status lists are off")

	// ... and it is refused when status lists are off: it could not be revoked.
	_, err = f.svc.allocateStatus(ctx, "u1", "pid", now, 30*24*time.Hour, true)
	require.ErrorIs(t, err, ErrIssuance)
}

// A full list rolls over to the next one.
func TestAllocateStatusRollsOver(t *testing.T) {
	f := newStatusFixture(t, 2)
	ctx := context.Background()
	seen := map[string]int{}
	for range 6 {
		ref, err := f.svc.allocateStatus(ctx, "u1", "pid", time.Now(), 30*24*time.Hour, false)
		require.NoError(t, err)
		seen[ref.URI]++
	}
	for uri, n := range seen {
		require.LessOrEqualf(t, n, 2, "list %s holds at most its size", uri)
	}
	require.GreaterOrEqual(t, len(seen), 3)
}

func TestStatusListTokenReflectsRevocation(t *testing.T) {
	f := newStatusFixture(t, 1024)
	f.allow("u1", true)
	ctx := context.Background()
	ref, err := f.svc.allocateStatus(ctx, "u1", "pid", time.Now(), 30*24*time.Hour, false)
	require.NoError(t, err)

	token, ttl, err := f.svc.StatusListToken(ctx, "1")
	require.NoError(t, err)
	require.Equal(t, time.Minute, ttl)
	header, claims := f.decodeStatusToken(t, token)
	require.Equal(t, statuslist.TokenType, header["typ"])
	require.Equal(t, ref.URI, claims["sub"])
	require.EqualValues(t, 60, claims["ttl"])
	require.Greater(t, claims["exp"].(float64), float64(time.Now().Unix()))
	list := claims["status_list"].(map[string]interface{})
	require.EqualValues(t, statuslist.Bits, list["bits"])
	decoded, err := statuslist.Decode(list["lst"].(string), statuslist.Bits)
	require.NoError(t, err)
	st, err := decoded.Status(ref.Index)
	require.NoError(t, err)
	require.Equal(t, statuslist.Valid, st)

	var id string
	for k := range f.store.rows {
		id = k
	}
	updated, err := f.svc.SetCredentialStatus(ctx, id, credentialStatusSuspended)
	require.NoError(t, err)
	require.Equal(t, credentialStatusSuspended, updated.Status)

	token, _, err = f.svc.StatusListToken(ctx, "1")
	require.NoError(t, err)
	_, claims = f.decodeStatusToken(t, token)
	decoded, err = statuslist.Decode(claims["status_list"].(map[string]interface{})["lst"].(string), statuslist.Bits)
	require.NoError(t, err)
	st, _ = decoded.Status(ref.Index)
	require.Equal(t, statuslist.Suspended, st, "the change is published at once, not after the cache ttl")

	_, err = f.svc.SetCredentialStatus(ctx, id, credentialStatusValid)
	require.NoError(t, err)
	_, err = f.svc.SetCredentialStatus(ctx, id, credentialStatusInvalid)
	require.NoError(t, err)
	_, err = f.svc.SetCredentialStatus(ctx, id, credentialStatusValid)
	require.ErrorIs(t, err, ErrCredentialRevoked, "revocation is final")
	again, err := f.svc.SetCredentialStatus(ctx, id, credentialStatusInvalid)
	require.NoError(t, err, "revoking twice is idempotent")
	require.Equal(t, credentialStatusInvalid, again.Status)
}

func TestStatusListTokenRejects(t *testing.T) {
	f := newStatusFixture(t, 1024)
	ctx := context.Background()
	for _, id := range []string{"0", "01", "x", "65", "-1", ""} {
		_, _, err := f.svc.StatusListToken(ctx, id)
		require.ErrorIsf(t, err, ErrUnknownStatusList, "list %q", id)
	}
	f.svc.statuses = nil
	_, _, err := f.svc.StatusListToken(ctx, "1")
	require.ErrorIs(t, err, ErrStatusListsDisabled)
	_, err = f.svc.SetCredentialStatus(ctx, "x", credentialStatusInvalid)
	require.ErrorIs(t, err, ErrStatusListsDisabled)
}

func TestSetCredentialStatusChecks(t *testing.T) {
	f := newStatusFixture(t, 1024)
	ctx := context.Background()
	_, err := f.svc.allocateStatus(ctx, "u2", "pid", time.Now(), 30*24*time.Hour, false)
	require.NoError(t, err)
	var id string
	for k := range f.store.rows {
		id = k
	}

	_, err = f.svc.SetCredentialStatus(ctx, id, "revoked")
	require.ErrorIs(t, err, ErrInvalidStatus)
	_, err = f.svc.SetCredentialStatus(ctx, "unknown", credentialStatusInvalid)
	require.ErrorIs(t, err, ErrUnknownCredential)

	f.allow("u2", false)
	_, err = f.svc.SetCredentialStatus(ctx, id, credentialStatusInvalid)
	require.ErrorIs(t, err, ErrUnknownCredential, "a caller who may not issue to the user cannot revoke")
	require.Equal(t, credentialStatusValid, f.store.rows[id].Status)
	_, err = f.svc.ListIssuedCredentials(ctx, "u2")
	require.ErrorIs(t, err, ErrUnknownOfferUser)
}

// revokedAfterReadStore revokes a credential right after it is read, as a concurrent request would.
type revokedAfterReadStore struct {
	*memoryStatusStore
}

func (r revokedAfterReadStore) get(ctx context.Context, id string) (*IssuedCredentialStatus, error) {
	c, err := r.memoryStatusStore.get(ctx, id)
	r.mu.Lock()
	r.rows[id].Status = credentialStatusInvalid
	r.mu.Unlock()
	return c, err
}

// A credential revoked between the read and the update is not reported reinstated.
func TestSetCredentialStatusConcurrentRevocation(t *testing.T) {
	f := newStatusFixture(t, 1024)
	f.allow("u1", true)
	ctx := context.Background()
	_, err := f.svc.allocateStatus(ctx, "u1", "pid", time.Now(), 30*24*time.Hour, false)
	require.NoError(t, err)
	var id string
	for k := range f.store.rows {
		id = k
	}
	f.svc.statuses = revokedAfterReadStore{f.store}

	_, err = f.svc.SetCredentialStatus(ctx, id, credentialStatusValid)
	require.ErrorIs(t, err, ErrCredentialRevoked)
	revoked, err := f.svc.SetCredentialStatus(ctx, id, credentialStatusInvalid)
	require.NoError(t, err)
	require.Equal(t, credentialStatusInvalid, revoked.Status)
	require.Equal(t, credentialStatusInvalid, f.store.rows[id].Status)
}

// A cached status list token is served only to the deployment it was built for.
func TestStatusListTokenCacheIsPerDeployment(t *testing.T) {
	f := newStatusFixture(t, 1024)
	ctxA := deployment.WithID(context.Background(), "a")
	ctxB := deployment.WithID(context.Background(), "b")
	f.svc.statusTokens.Store(statusTokenCacheKey(ctxA, "1"),
		cachedStatusToken{token: "cached-a", expires: time.Now().Add(time.Hour)})

	token, _, err := f.svc.StatusListToken(ctxA, "1")
	require.NoError(t, err)
	require.Equal(t, "cached-a", token)
	token, _, err = f.svc.StatusListToken(ctxB, "1")
	require.NoError(t, err)
	require.NotEqual(t, "cached-a", token)
}

// decodeStatusCWT checks the CWT status list token's signature with the issuer key and returns its
// protected header and claims.
func (f *statusFixture) decodeStatusCWT(t *testing.T, token []byte) (map[int]interface{}, map[int]interface{}) {
	var tagged cbor.Tag
	require.NoError(t, cbor.Unmarshal(token, &tagged))
	require.EqualValues(t, 18, tagged.Number, "a tagged COSE_Sign1")
	parts, ok := tagged.Content.([]interface{})
	require.True(t, ok)
	require.Len(t, parts, 4)
	protected, payload, sig := parts[0].([]byte), parts[2].([]byte), parts[3].([]byte)
	require.Len(t, sig, 64)
	toBeSigned, err := cbor.Marshal([]interface{}{"Signature1", protected, []byte{}, payload})
	require.NoError(t, err)
	digest := sha256.Sum256(toBeSigned)
	r, s := new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])
	require.True(t, ecdsa.Verify(&f.issuerKey.PublicKey, digest[:], r, s), "signed with the issuer key")
	var header, claims map[int]interface{}
	require.NoError(t, cbor.Unmarshal(protected, &header))
	require.NoError(t, cbor.Unmarshal(payload, &claims))
	return header, claims
}

func TestStatusListTokenCWT(t *testing.T) {
	f := newStatusFixture(t, 1024)
	f.allow("u1", true)
	ctx := context.Background()
	ref, err := f.svc.allocateStatus(ctx, "u1", "pid", time.Now(), 30*24*time.Hour, false)
	require.NoError(t, err)

	token, ttl, err := f.svc.StatusListTokenCWT(ctx, "1")
	require.NoError(t, err)
	require.Equal(t, time.Minute, ttl)
	header, claims := f.decodeStatusCWT(t, token)
	require.EqualValues(t, -7, header[1], "ES256")
	require.Equal(t, statuslist.CWTMediaType, header[16], "typ")
	require.Equal(t, ref.URI, claims[2], "sub")
	require.Equal(t, testIssuer, claims[1], "iss")
	require.EqualValues(t, 60, claims[statuslist.CWTClaimTTL])
	require.Greater(t, claims[4].(uint64), claims[6].(uint64), "exp follows iat")
	require.NotNil(t, claims[6], "iat")
	list := claims[statuslist.CWTClaimStatusList].(map[interface{}]interface{})
	require.EqualValues(t, statuslist.Bits, list["bits"])
	decoded, err := statuslist.Decode(base64.RawURLEncoding.EncodeToString(list["lst"].([]byte)), statuslist.Bits)
	require.NoError(t, err)
	st, err := decoded.Status(ref.Index)
	require.NoError(t, err)
	require.Equal(t, statuslist.Valid, st)

	var id string
	for k := range f.store.rows {
		id = k
	}
	_, err = f.svc.SetCredentialStatus(ctx, id, credentialStatusSuspended)
	require.NoError(t, err)
	token, _, err = f.svc.StatusListTokenCWT(ctx, "1")
	require.NoError(t, err)
	_, claims = f.decodeStatusCWT(t, token)
	list = claims[statuslist.CWTClaimStatusList].(map[interface{}]interface{})
	decoded, err = statuslist.Decode(base64.RawURLEncoding.EncodeToString(list["lst"].([]byte)), statuslist.Bits)
	require.NoError(t, err)
	st, _ = decoded.Status(ref.Index)
	require.Equal(t, statuslist.Suspended, st, "a status change drops the cached CWT as well as the JWT")
}

func TestStatusListTokenCWTRejects(t *testing.T) {
	f := newStatusFixture(t, 1024)
	ctx := context.Background()
	for _, id := range []string{"", "0", "abc", "01", "-1", "999999999"} {
		_, _, err := f.svc.StatusListTokenCWT(ctx, id)
		require.ErrorIs(t, err, ErrUnknownStatusList, id)
	}
	f.svc.signingAlg = "ES384"
	_, _, err := f.svc.StatusListTokenCWT(ctx, "1")
	require.ErrorIs(t, err, ErrIssuance, "a CWT token is signed with ES256 only")
	f.svc.statuses = nil
	_, _, err = f.svc.StatusListTokenCWT(ctx, "1")
	require.ErrorIs(t, err, ErrStatusListsDisabled)
}

func TestSignedMetadata(t *testing.T) {
	f := newStatusFixture(t, 1024)
	creds := credentialmock.NewCredentialConfigurationServiceInterfaceMock(t)
	creds.EXPECT().ListCredentialConfigurations(inRuntimeContext).
		Return([]credential.CredentialConfigurationDTO{{Handle: "h", VCT: "v"}}, nil)
	f.svc.creds = creds

	token, err := f.svc.SignedMetadata(context.Background())
	require.NoError(t, err)
	header, claims := f.decodeStatusToken(t, token)
	require.Equal(t, signedMetadataType, header["typ"])
	require.Equal(t, "ES256", header["alg"])
	require.Equal(t, []interface{}{"MIIB"}, header["x5c"])
	require.Equal(t, testIssuer, claims["sub"])
	require.Equal(t, testIssuer, claims["credential_issuer"], "the metadata parameters are top-level claims")
	require.Contains(t, claims, "credential_configurations_supported")
	require.InDelta(t, time.Now().Unix(), claims["iat"].(float64), 5)
	require.InDelta(t, time.Now().Add(signedMetadataLifetime).Unix(), claims["exp"].(float64), 5)
}
