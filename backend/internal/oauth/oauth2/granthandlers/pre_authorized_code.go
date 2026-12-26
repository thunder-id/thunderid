// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package granthandlers

import (
	"context"
	"time"

	"github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/dpop"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/model"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/preauthcode"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/tokenservice"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// defaultTxCodeMaxAttempts is how many wrong transaction codes a pre-authorized code survives when the
// deployment configures no limit.
const defaultTxCodeMaxAttempts = 3

// settleTimeout bounds the store writes that follow the taking of a code.
const settleTimeout = 5 * time.Second

// preAuthorizedCodeGrantHandler redeems OpenID4VCI pre-authorized codes (OpenID4VCI 1.0 section 6.1).
// The issuer backend identified the holder before it created the credential offer, so the wallet gets an
// access token for that user without a login. The token only serves to obtain the offered credentials: it
// names them as authorization details, which the credential endpoint authorizes issuance on, and has no scope.
type preAuthorizedCodeGrantHandler struct {
	store        preauthcode.StoreInterface
	tokenBuilder tokenservice.TokenBuilderInterface
	maxAttempts  int
	logger       *log.Logger
}

// newPreAuthorizedCodeGrantHandler creates a Pre-Authorized Code grant handler.
func newPreAuthorizedCodeGrantHandler(
	store preauthcode.StoreInterface, tokenBuilder tokenservice.TokenBuilderInterface, maxAttempts int,
) GrantHandlerInterface {
	if maxAttempts <= 0 {
		maxAttempts = defaultTxCodeMaxAttempts
	}
	return &preAuthorizedCodeGrantHandler{
		store:        store,
		tokenBuilder: tokenBuilder,
		maxAttempts:  maxAttempts,
		logger: log.GetLogger().With(
			log.String(log.LoggerKeyComponentName, "PreAuthorizedCodeGrantHandler")),
	}
}

// ValidateGrant checks that the request is a Pre-Authorized Code grant carrying a code.
func (h *preAuthorizedCodeGrantHandler) ValidateGrant(
	_ context.Context, tokenRequest *model.TokenRequest, _ *providers.OAuthClient,
) *model.ErrorResponse {
	if providers.GrantType(tokenRequest.GrantType) != providers.GrantTypePreAuthorizedCode {
		return &model.ErrorResponse{
			Error: constants.ErrorUnsupportedGrantType, ErrorDescription: "Unsupported grant type"}
	}
	if tokenRequest.PreAuthorizedCode == "" {
		return &model.ErrorResponse{
			Error: constants.ErrorInvalidRequest, ErrorDescription: "pre-authorized_code is required"}
	}
	return nil
}

// HandleGrant redeems the pre-authorized code once and issues an access token for the offer's user.
//
// Every attempt takes the code's record out of the store atomically, so concurrent requests for one code
// are handled one at a time: no two of them can redeem it. A request that finds the record taken by another
// is refused as an unknown code without its transaction code being compared, so parallel guesses cannot
// compare more transaction codes than the attempts allow. A wrong transaction code puts the record back
// with one more failed attempt until the attempts run out, which withdraws the code. A code presented by
// another client than the one the offer names is withdrawn, since it has leaked.
//
// Once the record is taken, the store writes that settle the attempt do not depend on the request any more: a
// wallet that hangs up neither loses a code it can still use nor leaves its offer behind.
func (h *preAuthorizedCodeGrantHandler) HandleGrant(
	ctx context.Context, tokenRequest *model.TokenRequest, oauthApp *providers.OAuthClient,
) (*model.TokenResponseDTO, *model.ErrorResponse) {
	code := tokenRequest.PreAuthorizedCode
	rec, err := h.store.Take(ctx, code)
	if err != nil {
		h.logger.Error(ctx, "Failed to redeem pre-authorized code", log.Error(err))
		return nil, tokenProcessingError()
	}
	if rec == nil {
		return nil, invalidPreAuthorizedCodeError()
	}
	settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), settleTimeout)
	defer cancel()
	if rec.ClientID != "" && rec.ClientID != oauthApp.ClientID {
		h.removeOffer(settleCtx, rec)
		return nil, invalidPreAuthorizedCodeError()
	}
	// Sending no transaction code when one is expected, or one when none is, is a malformed request (OpenID4VCI
	// 1.0 section 6.3), not a wrong guess: the record goes back as it was.
	if (rec.TxCodeHash == "") != (tokenRequest.TxCode == "") {
		if saveErr := h.store.Save(settleCtx, code, rec); saveErr != nil {
			h.logger.Error(ctx, "Failed to keep a pre-authorized code", log.Error(saveErr))
			return nil, tokenProcessingError()
		}
		description := "tx_code is required"
		if rec.TxCodeHash == "" {
			description = "tx_code is not expected"
		}
		return nil, &model.ErrorResponse{Error: constants.ErrorInvalidRequest, ErrorDescription: description}
	}
	if !rec.MatchesTxCode(tokenRequest.TxCode) {
		rec.FailedAttempts++
		if rec.FailedAttempts < rec.AttemptsAllowed(h.maxAttempts) {
			if saveErr := h.store.Save(settleCtx, code, rec); saveErr != nil {
				h.logger.Error(ctx, "Failed to record a wrong transaction code", log.Error(saveErr))
				return nil, tokenProcessingError()
			}
		} else {
			h.removeOffer(settleCtx, rec)
		}
		return nil, &model.ErrorResponse{Error: constants.ErrorInvalidGrant, ErrorDescription: "Invalid tx_code"}
	}
	h.removeOffer(settleCtx, rec)

	binding, err := tokenservice.ResolveBinding(providers.GrantTypePreAuthorizedCode, tokenservice.SessionBinding{})
	if err != nil {
		return nil, tokenBuildErrorResponse(ctx, h.logger, err, "Failed to generate token")
	}

	authorizationDetails, err := preauthcode.AuthorizationDetails(rec.CredentialConfigurationIDs)
	if err != nil {
		return nil, tokenBuildErrorResponse(ctx, h.logger, err, "Failed to generate token")
	}
	accessTokenCtx := &tokenservice.AccessTokenBuildContext{
		Subject: rec.UserID,
		// Names the user to the identity governance check, which refuses a suspended user.
		SubjectEntityID:      rec.UserID,
		Audiences:            []string{oauthApp.ResolveDefaultAudience(oauthApp.ClientID)},
		ClientID:             oauthApp.ClientID,
		SubjectAttributes:    make(map[string]interface{}),
		GrantType:            string(providers.GrantTypePreAuthorizedCode),
		OAuthApp:             oauthApp,
		ValidityPeriod:       oauthApp.UserAccessTokenConfig().ValidityPeriodOrZero(),
		DPoPJkt:              dpop.GetJkt(ctx),
		TokenFamilyID:        binding.TokenFamilyID,
		AuthorizationDetails: authorizationDetails,
	}
	accessToken, err := h.tokenBuilder.BuildAccessToken(ctx, accessTokenCtx)
	if err != nil {
		return nil, tokenBuildErrorResponse(ctx, h.logger, err, "Failed to generate token")
	}
	// The token response does not repeat the authorization details: there, each would need the
	// credential_identifiers (OpenID4VCI 1.0 section 6.2) that the credential endpoint does not support.
	accessToken.AuthorizationDetails = nil
	return &model.TokenResponseDTO{AccessToken: *accessToken}, nil
}

// removeOffer removes the offer of a code that is redeemed or withdrawn. A failure is only logged: the
// offer then expires on its own, and the code it carries can no longer be redeemed.
func (h *preAuthorizedCodeGrantHandler) removeOffer(ctx context.Context, rec *preauthcode.Record) {
	if err := h.store.RemoveOffer(ctx, rec); err != nil {
		h.logger.Warn(ctx, "Failed to remove the credential offer of a pre-authorized code", log.Error(err))
	}
}

// invalidPreAuthorizedCodeError returns the token endpoint error for an unknown, used or expired code.
func invalidPreAuthorizedCodeError() *model.ErrorResponse {
	return &model.ErrorResponse{Error: constants.ErrorInvalidGrant,
		ErrorDescription: "Invalid or expired pre-authorized_code"}
}
