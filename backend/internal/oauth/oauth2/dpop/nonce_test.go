// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package dpop

import (
	"context"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thunder-id/thunderid/internal/runtimestore/inmemory"
)

// newNonceVerifier returns a verifier that requires nonces, backed by an in-memory runtime store.
func (suite *DpopTestSuite) newNonceVerifier() (*verifier, *nonceIssuer) {
	nonces := newNonceIssuer(inmemory.Initialize("test"), 10*time.Minute)
	nonces.now = func() time.Time { return suite.now }
	v := newTestVerifier(suite.T(), suite.jtiStore, suite.now)
	v.nonces = nonces
	return v, nonces
}

func (suite *DpopTestSuite) TestNonce_MissingIsChallenged() {
	v, _ := suite.newNonceVerifier()
	s := newPS256Signer(suite.T())

	params := defaultParams()
	params.RequireNonce = true
	params.Proof = s.signProof(suite.T(), nil, defaultPayload(suite.now))

	_, err := v.Verify(context.Background(), params)
	assert.ErrorIs(suite.T(), err, ErrUseNonce)
}

func (suite *DpopTestSuite) TestNonce_UnknownIsChallenged() {
	v, _ := suite.newNonceVerifier()
	s := newPS256Signer(suite.T())

	payload := defaultPayload(suite.now)
	payload["nonce"] = "never-issued"
	params := defaultParams()
	params.RequireNonce = true
	params.Proof = s.signProof(suite.T(), nil, payload)

	_, err := v.Verify(context.Background(), params)
	assert.ErrorIs(suite.T(), err, ErrUseNonce)
}

func (suite *DpopTestSuite) TestNonce_IssuedNonceAccepted() {
	expectInsert(suite.jtiStore)
	v, _ := suite.newNonceVerifier()
	s := newPS256Signer(suite.T())

	nonce, err := v.IssueNonce(context.Background())
	require.NoError(suite.T(), err)
	require.NotEmpty(suite.T(), nonce)

	payload := defaultPayload(suite.now)
	payload["nonce"] = nonce
	params := defaultParams()
	params.RequireNonce = true
	params.Proof = s.signProof(suite.T(), nil, payload)

	_, err = v.Verify(context.Background(), params)
	assert.NoError(suite.T(), err)
}

// A nonce is only checked for callers that can answer the challenge; the others, such as userinfo, are not
// locked out when the deployment turns nonces on.
func (suite *DpopTestSuite) TestNonce_NotCheckedUnlessRequested() {
	expectInsert(suite.jtiStore)
	v, _ := suite.newNonceVerifier()
	s := newPS256Signer(suite.T())

	params := defaultParams()
	params.Proof = s.signProof(suite.T(), nil, defaultPayload(suite.now))

	_, err := v.Verify(context.Background(), params)
	assert.NoError(suite.T(), err)
}

func (suite *DpopTestSuite) TestNonce_OffIssuesNothingAndChecksNothing() {
	expectInsert(suite.jtiStore)
	v := newTestVerifier(suite.T(), suite.jtiStore, suite.now)
	s := newPS256Signer(suite.T())

	nonce, err := v.IssueNonce(context.Background())
	require.NoError(suite.T(), err)
	assert.Empty(suite.T(), nonce)

	params := defaultParams()
	params.RequireNonce = true
	params.Proof = s.signProof(suite.T(), nil, defaultPayload(suite.now))
	_, err = v.Verify(context.Background(), params)
	assert.NoError(suite.T(), err)
}

func (suite *DpopTestSuite) TestNonce_RotatesAfterHalfItsLifetime() {
	_, nonces := suite.newNonceVerifier()
	ctx := context.Background()

	first, err := nonces.issue(ctx)
	require.NoError(suite.T(), err)
	again, err := nonces.issue(ctx)
	require.NoError(suite.T(), err)
	assert.Equal(suite.T(), first, again, "one nonce is handed out for half of its lifetime")

	nonces.now = func() time.Time { return suite.now.Add(6 * time.Minute) }
	next, err := nonces.issue(ctx)
	require.NoError(suite.T(), err)
	assert.NotEqual(suite.T(), first, next)

	// The replaced nonce stays valid until it expires, for clients that still hold it.
	ok, err := nonces.valid(ctx, first)
	require.NoError(suite.T(), err)
	assert.True(suite.T(), ok)
}
