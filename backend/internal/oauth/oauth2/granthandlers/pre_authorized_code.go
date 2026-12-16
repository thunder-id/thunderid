// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package granthandlers

import (
	"context"

	"github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/dpop"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/model"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/preauthcode"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/tokenservice"
	"github.com/thunder-id/thunderid/internal/openid4vc"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// defaultTxCodeMaxAttempts is how many wrong transaction codes a pre-authorized code survives when the
// deployment configures no limit.
const defaultTxCodeMaxAttempts = 3

// preAuthorizedCodeGrantHandler redeems OpenID4VCI pre-authorized codes (OpenID4VCI 1.0 section 6.1).
// The issuer backend identified the holder before it created the credential offer, so the wallet gets an
// access token for that user without a login. The token carries the offered credential configurations as
// scopes, which is what the credential endpoint authorizes issuance on.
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
	if rec.ClientID != "" && rec.ClientID != oauthApp.ClientID {
		h.removeOffer(ctx, rec)
		return nil, invalidPreAuthorizedCodeError()
	}
	if rec.TxCodeHash != "" && !rec.MatchesTxCode(tokenRequest.TxCode) {
		rec.FailedAttempts++
		if rec.FailedAttempts < h.attemptsAllowed(ctx, rec.ProjectID) {
			if saveErr := h.store.Save(ctx, code, rec); saveErr != nil {
				h.logger.Error(ctx, "Failed to record a wrong transaction code", log.Error(saveErr))
				return nil, tokenProcessingError()
			}
		} else {
			h.removeOffer(ctx, rec)
		}
		return nil, &model.ErrorResponse{Error: constants.ErrorInvalidGrant, ErrorDescription: "Invalid tx_code"}
	}
	h.removeOffer(ctx, rec)

	binding, err := tokenservice.ResolveBinding(providers.GrantTypePreAuthorizedCode, tokenservice.SessionBinding{})
	if err != nil {
		return nil, tokenBuildErrorResponse(ctx, h.logger, err, "Failed to generate token")
	}

	scopes := append([]string(nil), rec.CredentialConfigurationIDs...)
	accessTokenCtx := &tokenservice.AccessTokenBuildContext{
		Subject:           rec.UserID,
		Audiences:         []string{oauthApp.ResolveDefaultAudience(oauthApp.ClientID)},
		ClientID:          oauthApp.ClientID,
		Scopes:            scopes,
		SubjectAttributes: make(map[string]interface{}),
		GrantType:         string(providers.GrantTypePreAuthorizedCode),
		OAuthApp:          oauthApp,
		ValidityPeriod:    oauthApp.UserAccessTokenConfig().ValidityPeriodOrZero(),
		DPoPJkt:           dpop.GetJkt(ctx),
		TokenFamilyID:     binding.TokenFamilyID,
	}
	accessToken, err := h.tokenBuilder.BuildAccessToken(ctx, accessTokenCtx)
	if err != nil {
		return nil, tokenBuildErrorResponse(ctx, h.logger, err, "Failed to generate token")
	}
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

// attemptsAllowed is the number of wrong transaction codes that withdraws a code: the VC settings' in
// effect for the offer's project when they set one, else the configured one.
func (h *preAuthorizedCodeGrantHandler) attemptsAllowed(ctx context.Context, projectID string) int {
	if settings, ok := openid4vc.LookupProject(ctx, projectID); ok && settings.PreAuthorizedCode.TxCodeMaxAttempts > 0 {
		return settings.PreAuthorizedCode.TxCodeMaxAttempts
	}
	return h.maxAttempts
}
