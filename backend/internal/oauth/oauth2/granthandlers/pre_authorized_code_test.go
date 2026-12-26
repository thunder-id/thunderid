// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package granthandlers

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/model"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/preauthcode"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/tokenservice"
	"github.com/thunder-id/thunderid/internal/runtimestore/inmemory"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/oauth/oauth2/tokenservicemock"
)

type PreAuthorizedCodeGrantTestSuite struct {
	suite.Suite
	store   preauthcode.StoreInterface
	builder *tokenservicemock.TokenBuilderInterfaceMock
	handler GrantHandlerInterface
	app     *providers.OAuthClient
}

func TestPreAuthorizedCodeGrantTestSuite(t *testing.T) {
	suite.Run(t, new(PreAuthorizedCodeGrantTestSuite))
}

func (s *PreAuthorizedCodeGrantTestSuite) SetupTest() {
	s.store = preauthcode.Initialize(inmemory.Initialize("test"))
	s.builder = tokenservicemock.NewTokenBuilderInterfaceMock(s.T())
	s.handler = newPreAuthorizedCodeGrantHandler(s.store, s.builder, 0)
	s.app = &providers.OAuthClient{ClientID: "wallet"}
}

func (s *PreAuthorizedCodeGrantTestSuite) save(txCode, clientID string) {
	rec := &preauthcode.Record{UserID: testGrantSubject, CredentialConfigurationIDs: []string{"pid"},
		ClientID: clientID, ExpiresAt: time.Now().Add(time.Minute)}
	if txCode != "" {
		rec.TxCodeHash = preauthcode.Digest(txCode)
	}
	s.Require().NoError(s.store.Save(context.Background(), "code", rec))
}

func (s *PreAuthorizedCodeGrantTestSuite) request(code, txCode string) *model.TokenRequest {
	return &model.TokenRequest{GrantType: string(providers.GrantTypePreAuthorizedCode), ClientID: "wallet",
		PreAuthorizedCode: code, TxCode: txCode}
}

func (s *PreAuthorizedCodeGrantTestSuite) expectToken() {
	details := json.RawMessage(`[{"type":"openid_credential","credential_configuration_id":"pid"}]`)
	matches := func(c *tokenservice.AccessTokenBuildContext) bool {
		return c.Subject == testGrantSubject && c.SubjectEntityID == testGrantSubject && c.ClientID == "wallet" &&
			len(c.Scopes) == 0 && string(c.AuthorizationDetails) == string(details) &&
			c.GrantType == string(providers.GrantTypePreAuthorizedCode) && c.TokenFamilyID != ""
	}
	s.builder.EXPECT().BuildAccessToken(mock.Anything, mock.MatchedBy(matches)).
		Return(&model.TokenDTO{Token: "at", AuthorizationDetails: details}, nil).Once()
}

func (s *PreAuthorizedCodeGrantTestSuite) TestValidateGrant() {
	ctx := context.Background()
	s.Nil(s.handler.ValidateGrant(ctx, s.request("c", ""), s.app))

	err := s.handler.ValidateGrant(ctx, s.request("", ""), s.app)
	s.Require().NotNil(err)
	s.Equal(constants.ErrorInvalidRequest, err.Error)

	wrong := s.request("c", "")
	wrong.GrantType = string(providers.GrantTypeAuthorizationCode)
	err = s.handler.ValidateGrant(ctx, wrong, s.app)
	s.Require().NotNil(err)
	s.Equal(constants.ErrorUnsupportedGrantType, err.Error)
}

func (s *PreAuthorizedCodeGrantTestSuite) TestRedeemsOnce() {
	ctx := context.Background()
	s.save("", "")
	s.expectToken()

	resp, errResp := s.handler.HandleGrant(ctx, s.request("code", ""), s.app)
	s.Require().Nil(errResp)
	s.Equal("at", resp.AccessToken.Token)
	s.Empty(resp.AccessToken.AuthorizationDetails, "the token response does not repeat the authorization details")

	_, errResp = s.handler.HandleGrant(ctx, s.request("code", ""), s.app)
	s.Require().NotNil(errResp)
	s.Equal(constants.ErrorInvalidGrant, errResp.Error)
}

// TestTokenHasNoScope checks that the token names its credentials in the authorization details only.
func (s *PreAuthorizedCodeGrantTestSuite) TestTokenHasNoScope() {
	ctx := context.Background()
	s.Require().NoError(s.store.Save(ctx, "code", &preauthcode.Record{UserID: testGrantSubject,
		CredentialConfigurationIDs: []string{"employee-badge", "student"}, ExpiresAt: time.Now().Add(time.Minute)}))
	s.builder.EXPECT().BuildAccessToken(mock.Anything, mock.MatchedBy(
		func(c *tokenservice.AccessTokenBuildContext) bool { return len(c.Scopes) == 0 })).
		Return(&model.TokenDTO{Token: "at"}, nil).Once()

	_, errResp := s.handler.HandleGrant(ctx, s.request("code", ""), s.app)
	s.Nil(errResp)
}

// TestUserWhoCanNoLongerSignInIsRefused checks that the user of the offer is subject to the identity governance
// check at redemption, so a user suspended after the offer was created gets no token.
func (s *PreAuthorizedCodeGrantTestSuite) TestUserWhoCanNoLongerSignInIsRefused() {
	s.save("", "")
	s.builder.EXPECT().BuildAccessToken(mock.Anything, mock.MatchedBy(
		func(c *tokenservice.AccessTokenBuildContext) bool { return c.SubjectEntityID == testGrantSubject })).
		Return(nil, tokenservice.ErrIssuanceRefused).Once()

	_, errResp := s.handler.HandleGrant(context.Background(), s.request("code", ""), s.app)
	s.Require().NotNil(errResp)
	s.Equal(constants.ErrorInvalidGrant, errResp.Error)
}

func (s *PreAuthorizedCodeGrantTestSuite) TestUnknownCode() {
	_, errResp := s.handler.HandleGrant(context.Background(), s.request("nope", ""), s.app)
	s.Require().NotNil(errResp)
	s.Equal(constants.ErrorInvalidGrant, errResp.Error)
}

func (s *PreAuthorizedCodeGrantTestSuite) TestBoundToAnotherClient() {
	s.save("", "other-wallet")
	_, errResp := s.handler.HandleGrant(context.Background(), s.request("code", ""), s.app)
	s.Require().NotNil(errResp)
	s.Equal(constants.ErrorInvalidGrant, errResp.Error)
}

// TestMissingTxCodeIsNotAnAttempt checks that a request without the expected transaction code is malformed
// (OpenID4VCI 1.0 section 6.3) and does not use up the attempts.
func (s *PreAuthorizedCodeGrantTestSuite) TestMissingTxCodeIsNotAnAttempt() {
	ctx := context.Background()
	s.save("4935", "")

	for i := 0; i <= defaultTxCodeMaxAttempts; i++ {
		_, errResp := s.handler.HandleGrant(ctx, s.request("code", ""), s.app)
		s.Require().NotNil(errResp)
		s.Equal(constants.ErrorInvalidRequest, errResp.Error)
	}

	s.expectToken()
	_, errResp := s.handler.HandleGrant(ctx, s.request("code", "4935"), s.app)
	s.Nil(errResp)
}

func (s *PreAuthorizedCodeGrantTestSuite) TestTxCodeRequiredAndChecked() {
	ctx := context.Background()
	s.save("4935", "")

	_, errResp := s.handler.HandleGrant(ctx, s.request("code", "0000"), s.app)
	s.Require().NotNil(errResp)
	s.Equal(constants.ErrorInvalidGrant, errResp.Error)
	s.Equal("Invalid tx_code", errResp.ErrorDescription)

	s.expectToken()
	resp, errResp := s.handler.HandleGrant(ctx, s.request("code", "4935"), s.app)
	s.Require().Nil(errResp)
	s.Equal("at", resp.AccessToken.Token)
}

// TestOfferOutlivesAWrongTxCodeOnly checks that the offer carrying the code stays readable after a wrong
// transaction code, so the user can scan it again, and is removed once the code is redeemed or withdrawn.
func (s *PreAuthorizedCodeGrantTestSuite) TestOfferOutlivesAWrongTxCodeOnly() {
	ctx := context.Background()
	runtime := inmemory.Initialize("test")
	s.store = preauthcode.Initialize(runtime)
	s.handler = newPreAuthorizedCodeGrantHandler(s.store, s.builder, 0)
	offerExists := func(id string) bool {
		data, err := runtime.Get(ctx, providers.NamespaceVCIOffer, preauthcode.Digest(id))
		s.Require().NoError(err)
		return data != nil
	}
	saveWithOffer := func(code, offerID string) {
		s.Require().NoError(runtime.Put(ctx, providers.NamespaceVCIOffer, preauthcode.Digest(offerID),
			[]byte(`{}`), 60))
		s.Require().NoError(s.store.Save(ctx, code, &preauthcode.Record{UserID: testGrantSubject,
			CredentialConfigurationIDs: []string{"pid"}, TxCodeHash: preauthcode.Digest("4935"),
			OfferID: offerID, ExpiresAt: time.Now().Add(time.Minute)}))
	}

	saveWithOffer("code", "offer-1")
	_, errResp := s.handler.HandleGrant(ctx, s.request("code", "0000"), s.app)
	s.Require().NotNil(errResp)
	s.True(offerExists("offer-1"), "a wrong transaction code keeps the offer")
	s.expectToken()
	_, errResp = s.handler.HandleGrant(ctx, s.request("code", "4935"), s.app)
	s.Require().Nil(errResp)
	s.False(offerExists("offer-1"), "redeeming the code removes the offer")

	saveWithOffer("code-2", "offer-2")
	for i := 0; i < defaultTxCodeMaxAttempts; i++ {
		_, errResp = s.handler.HandleGrant(ctx, s.request("code-2", "0000"), s.app)
		s.Require().NotNil(errResp)
	}
	s.False(offerExists("offer-2"), "withdrawing the code removes the offer")
}

func (s *PreAuthorizedCodeGrantTestSuite) TestCodeWithdrawnAfterMaxWrongTxCodes() {
	ctx := context.Background()
	s.save("4935", "")
	for i := 0; i < defaultTxCodeMaxAttempts; i++ {
		_, errResp := s.handler.HandleGrant(ctx, s.request("code", "0000"), s.app)
		s.Require().NotNil(errResp)
	}
	// Even the right code no longer works.
	_, errResp := s.handler.HandleGrant(ctx, s.request("code", "4935"), s.app)
	s.Require().NotNil(errResp)
	s.Equal("Invalid or expired pre-authorized_code", errResp.ErrorDescription)
}

func (s *PreAuthorizedCodeGrantTestSuite) saveWithMaxAttempts(maxAttempts int) {
	rec := &preauthcode.Record{UserID: testGrantSubject, CredentialConfigurationIDs: []string{"pid"},
		TxCodeHash: preauthcode.Digest("4935"), MaxAttempts: maxAttempts, ExpiresAt: time.Now().Add(time.Minute)}
	s.Require().NoError(s.store.Save(context.Background(), "code", rec))
}

func (s *PreAuthorizedCodeGrantTestSuite) TestOfferCanAllowFewerWrongTxCodesThanTheServer() {
	ctx := context.Background()
	s.saveWithMaxAttempts(1)

	_, errResp := s.handler.HandleGrant(ctx, s.request("code", "0000"), s.app)
	s.Require().NotNil(errResp)
	s.Equal("Invalid tx_code", errResp.ErrorDescription)
	// One wrong code withdrew it: even the right one is refused as an unknown code.
	_, errResp = s.handler.HandleGrant(ctx, s.request("code", "4935"), s.app)
	s.Require().NotNil(errResp)
	s.Equal("Invalid or expired pre-authorized_code", errResp.ErrorDescription)
}

func (s *PreAuthorizedCodeGrantTestSuite) TestOfferCannotAllowMoreWrongTxCodesThanTheServer() {
	ctx := context.Background()
	s.saveWithMaxAttempts(defaultTxCodeMaxAttempts + 5)
	for i := 0; i < defaultTxCodeMaxAttempts; i++ {
		_, errResp := s.handler.HandleGrant(ctx, s.request("code", "0000"), s.app)
		s.Require().NotNil(errResp)
	}
	_, errResp := s.handler.HandleGrant(ctx, s.request("code", "4935"), s.app)
	s.Equal("Invalid or expired pre-authorized_code", errResp.ErrorDescription)
}

func (s *PreAuthorizedCodeGrantTestSuite) TestParallelWrongTxCodesAreAllCounted() {
	ctx := context.Background()
	s.save("4935", "")

	// Wrong codes sent at once cannot compare more transaction codes than the attempts allow: a request
	// compares its code only while it holds the record, and one that finds it taken is refused unchecked.
	var wg sync.WaitGroup
	var compared atomic.Int32
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errResp := s.handler.HandleGrant(ctx, s.request("code", "0000"), s.app)
			if errResp != nil && errResp.ErrorDescription == "Invalid tx_code" {
				compared.Add(1)
			}
		}()
	}
	wg.Wait()
	s.Require().LessOrEqual(compared.Load(), int32(defaultTxCodeMaxAttempts))

	// The code survives only while fewer wrong codes than allowed were compared.
	if compared.Load() < int32(defaultTxCodeMaxAttempts) {
		s.expectToken()
		_, errResp := s.handler.HandleGrant(ctx, s.request("code", "4935"), s.app)
		s.Nil(errResp)
		return
	}
	_, errResp := s.handler.HandleGrant(ctx, s.request("code", "4935"), s.app)
	s.Require().NotNil(errResp)
	s.Equal("Invalid or expired pre-authorized_code", errResp.ErrorDescription)
}

func (s *PreAuthorizedCodeGrantTestSuite) TestCodeWithdrawnWhenPresentedByAnotherClient() {
	ctx := context.Background()
	s.save("", "other-wallet")
	_, errResp := s.handler.HandleGrant(ctx, s.request("code", ""), s.app)
	s.Require().NotNil(errResp)

	// The bound client can no longer redeem the leaked code either.
	_, errResp = s.handler.HandleGrant(ctx, s.request("code", ""),
		&providers.OAuthClient{ClientID: "other-wallet"})
	s.Require().NotNil(errResp)
	s.Equal("Invalid or expired pre-authorized_code", errResp.ErrorDescription)
}

// TestUnexpectedTxCodeIsRefused checks that a transaction code the offer does not ask for is refused
// (OpenID4VCI 1.0 section 6.3), and that the code can still be redeemed.
func (s *PreAuthorizedCodeGrantTestSuite) TestUnexpectedTxCodeIsRefused() {
	ctx := context.Background()
	s.save("", "")

	_, errResp := s.handler.HandleGrant(ctx, s.request("code", "1234"), s.app)
	s.Require().NotNil(errResp)
	s.Equal(constants.ErrorInvalidRequest, errResp.Error)

	s.expectToken()
	_, errResp = s.handler.HandleGrant(ctx, s.request("code", ""), s.app)
	s.Nil(errResp)
}

// hangUpStore cancels the request as soon as a code is taken, and refuses a write whose context is cancelled, as
// a database does.
type hangUpStore struct {
	preauthcode.StoreInterface
	hangUp context.CancelFunc
}

func (h *hangUpStore) Take(ctx context.Context, code string) (*preauthcode.Record, error) {
	defer h.hangUp()
	return h.StoreInterface.Take(ctx, code)
}

func (h *hangUpStore) Save(ctx context.Context, code string, rec *preauthcode.Record) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return h.StoreInterface.Save(ctx, code, rec)
}

// TestCodeSurvivesAWalletThatHangsUp checks that a request cancelled once the code is taken puts the code back,
// with its attempts and its expiry, when the user can still try again.
func (s *PreAuthorizedCodeGrantTestSuite) TestCodeSurvivesAWalletThatHangsUp() {
	for _, tc := range []struct {
		name, txCode, wantError string
		failedAttempts          int
	}{
		{"MissingTxCode", "", constants.ErrorInvalidRequest, 0},
		{"WrongTxCode", "0000", constants.ErrorInvalidGrant, 1},
	} {
		s.Run(tc.name, func() {
			s.SetupTest()
			expiresAt := time.Now().Add(time.Minute)
			s.Require().NoError(s.store.Save(context.Background(), "code", &preauthcode.Record{
				UserID: testGrantSubject, CredentialConfigurationIDs: []string{"pid"},
				TxCodeHash: preauthcode.Digest("4935"), ExpiresAt: expiresAt}))
			ctx, cancel := context.WithCancel(context.Background())
			handler := newPreAuthorizedCodeGrantHandler(
				&hangUpStore{StoreInterface: s.store, hangUp: cancel}, s.builder, 0)

			_, errResp := handler.HandleGrant(ctx, s.request("code", tc.txCode), s.app)
			s.Require().NotNil(errResp)
			s.Equal(tc.wantError, errResp.Error)
			s.Require().Error(ctx.Err())

			rec, err := s.store.Take(context.Background(), "code")
			s.Require().NoError(err)
			s.Require().NotNil(rec, "the code can still be redeemed")
			s.Equal(tc.failedAttempts, rec.FailedAttempts)
			s.True(expiresAt.Equal(rec.ExpiresAt))
		})
	}
}

// TestParallelRedemptionsIssueOneToken checks that a second request with the right transaction code, sent while the
// token of the first is being built, is refused.
func (s *PreAuthorizedCodeGrantTestSuite) TestParallelRedemptionsIssueOneToken() {
	ctx := context.Background()
	s.save("4935", "")
	building, finish := make(chan struct{}), make(chan struct{})
	s.builder.EXPECT().BuildAccessToken(mock.Anything, mock.Anything).
		RunAndReturn(func(context.Context, *tokenservice.AccessTokenBuildContext) (*model.TokenDTO, error) {
			close(building)
			<-finish
			return &model.TokenDTO{Token: "at"}, nil
		}).Once()

	first := make(chan *model.ErrorResponse, 1)
	go func() {
		_, errResp := s.handler.HandleGrant(ctx, s.request("code", "4935"), s.app)
		first <- errResp
	}()
	<-building
	_, second := s.handler.HandleGrant(ctx, s.request("code", "4935"), s.app)
	close(finish)

	s.Nil(<-first)
	s.Require().NotNil(second)
	s.Equal(constants.ErrorInvalidGrant, second.Error)
}
