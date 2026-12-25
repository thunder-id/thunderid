// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package granthandlers

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/thunder-id/thunderid/internal/actorprovider"
	"github.com/thunder-id/thunderid/internal/attributecache"
	"github.com/thunder-id/thunderid/internal/flow/session"
	oauthconfig "github.com/thunder-id/thunderid/internal/oauth/config"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/authz"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/dpop"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/model"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/resourceindicators"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/revocation"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/tokenservice"
	oauth2utils "github.com/thunder-id/thunderid/internal/oauth/oauth2/utils"
	syscontext "github.com/thunder-id/thunderid/internal/system/context"
	"github.com/thunder-id/thunderid/internal/system/jose/jwt"
	"github.com/thunder-id/thunderid/internal/system/log"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// tokenExchangeGrantHandler handles the token exchange grant type.
type tokenExchangeGrantHandler struct {
	tokenBuilder    tokenservice.TokenBuilderInterface
	tokenValidator  tokenservice.TokenValidatorInterface
	resourceService providers.ResourceServerProvider
	authzService    providers.AuthorizationProvider
	actorProvider   providers.ActorProvider
	// authorizeService authorizes a client silently with an SSO session it presents.
	authorizeService authz.AuthorizeServiceInterface
	// codeGrant issues the tokens of the authorization code that silent authorization yields, exactly as
	// the code grant does. It is nil when the authorization code grant is not enabled.
	codeGrant *authorizationCodeGrantHandler
	attrCache attributecache.AttributeCacheServiceInterface
	// ssoSession reads the absolute deadline of an auth assertion's session, which caps the exchanged token's expiry.
	ssoSession session.Service
	cfg        oauthconfig.Config
}

// newTokenExchangeGrantHandler creates a new instance of tokenExchangeGrantHandler.
func newTokenExchangeGrantHandler(
	tokenBuilder tokenservice.TokenBuilderInterface,
	tokenValidator tokenservice.TokenValidatorInterface,
	resourceService providers.ResourceServerProvider,
	authzService providers.AuthorizationProvider,
	actorProvider providers.ActorProvider,
	authorizeService authz.AuthorizeServiceInterface,
	codeGrant *authorizationCodeGrantHandler,
	attrCache attributecache.AttributeCacheServiceInterface,
	ssoSession session.Service,
	cfg oauthconfig.Config,
) GrantHandlerInterface {
	return &tokenExchangeGrantHandler{
		tokenBuilder:     tokenBuilder,
		tokenValidator:   tokenValidator,
		resourceService:  resourceService,
		authzService:     authzService,
		actorProvider:    actorProvider,
		authorizeService: authorizeService,
		codeGrant:        codeGrant,
		attrCache:        attrCache,
		ssoSession:       ssoSession,
		cfg:              cfg,
	}
}

// ValidateGrant validates the token exchange grant type request.
func (h *tokenExchangeGrantHandler) ValidateGrant(ctx context.Context, tokenRequest *model.TokenRequest,
	oauthApp *providers.OAuthClient) *model.ErrorResponse {
	if providers.GrantType(tokenRequest.GrantType) != providers.GrantTypeTokenExchange {
		return &model.ErrorResponse{
			Error:            constants.ErrorUnsupportedGrantType,
			ErrorDescription: "Unsupported grant type",
		}
	}

	// The organization-unit-scoped endpoint exchanges a device secret only.
	if syscontext.GetAccessingOUID(ctx) != "" && !isDeviceSecretSubjectToken(tokenRequest) {
		return &model.ErrorResponse{
			Error:            constants.ErrorInvalidRequest,
			ErrorDescription: constants.OUScopedGrantRefusal,
		}
	}

	if tokenRequest.SubjectToken == "" {
		return &model.ErrorResponse{
			Error:            constants.ErrorInvalidRequest,
			ErrorDescription: "Missing required parameter: subject_token",
		}
	}

	if tokenRequest.SubjectTokenType == "" {
		return &model.ErrorResponse{
			Error:            constants.ErrorInvalidRequest,
			ErrorDescription: "Missing required parameter: subject_token_type",
		}
	}

	if !constants.TokenTypeIdentifier(tokenRequest.SubjectTokenType).IsValid() {
		return &model.ErrorResponse{
			Error:            constants.ErrorInvalidRequest,
			ErrorDescription: "Unsupported subject_token_type",
		}
	}

	if errResp := resourceindicators.ValidateResourceURIs(tokenRequest.Resources); errResp != nil {
		return errResp
	}

	if tokenRequest.ActorToken != "" && tokenRequest.ActorTokenType == "" {
		return &model.ErrorResponse{
			Error:            constants.ErrorInvalidRequest,
			ErrorDescription: "actor_token_type is required when actor_token is provided",
		}
	}

	if tokenRequest.ActorTokenType != "" {
		if tokenRequest.ActorToken == "" {
			return &model.ErrorResponse{
				Error:            constants.ErrorInvalidRequest,
				ErrorDescription: "actor_token_type must not be provided without actor_token",
			}
		}
		if !constants.TokenTypeIdentifier(tokenRequest.ActorTokenType).IsValid() {
			return &model.ErrorResponse{
				Error:            constants.ErrorInvalidRequest,
				ErrorDescription: "Unsupported actor_token_type",
			}
		}
	}

	if tokenRequest.RequestedTokenType != "" {
		requestedType := constants.TokenTypeIdentifier(tokenRequest.RequestedTokenType)

		if !requestedType.IsValid() {
			return &model.ErrorResponse{
				Error:            constants.ErrorInvalidRequest,
				ErrorDescription: "Unsupported requested_token_type",
			}
		}
		// TODO: Add support for other token types if needed
		if requestedType != constants.TokenTypeIdentifierAccessToken &&
			requestedType != constants.TokenTypeIdentifierJWT &&
			requestedType != constants.TokenTypeIdentifierIDJAG {
			return &model.ErrorResponse{
				Error: constants.ErrorInvalidRequest,
				ErrorDescription: "Unsupported requested_token_type. Only access tokens, JWT tokens, " +
					"and ID-JAGs are supported",
			}
		}

		// The draft restricts the subject token to an identity assertion; we support only ID tokens in v1.
		if requestedType == constants.TokenTypeIdentifierIDJAG &&
			tokenRequest.SubjectTokenType != string(constants.TokenTypeIdentifierIDToken) {
			return &model.ErrorResponse{
				Error: constants.ErrorInvalidRequest,
				ErrorDescription: "ID-JAG requests require subject_token_type " +
					"urn:ietf:params:oauth:token-type:id_token",
			}
		}
	}

	// A client registered from a metadata document belongs to a third party, so token exchange serves it
	// only for ID-JAG requests.
	if oauthApp.ClientIDMetadataDocument &&
		constants.TokenTypeIdentifier(tokenRequest.RequestedTokenType) != constants.TokenTypeIdentifierIDJAG {
		return &model.ErrorResponse{
			Error: constants.ErrorUnauthorizedClient,
			ErrorDescription: "A client registered from a metadata document can use token exchange only " +
				"to request ID-JAGs",
		}
	}

	return nil
}

// HandleGrant handles the token exchange grant type.
func (h *tokenExchangeGrantHandler) HandleGrant(ctx context.Context, tokenRequest *model.TokenRequest,
	oauthApp *providers.OAuthClient) (
	*model.TokenResponseDTO, *model.ErrorResponse) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "TokenExchangeGrantHandler"))

	// A device secret follows its own path: the client's flow runs silently on the session the token
	// names, and the client gets the tokens a login would give it.
	if isDeviceSecretSubjectToken(tokenRequest) {
		return h.handleDeviceSecretGrant(ctx, tokenRequest, oauthApp, logger)
	}

	// An ID-JAG request (draft-ietf-oauth-identity-assertion-authz-grant) follows a distinct path:
	// it exchanges a self-issued ID token for a JWT authorization grant targeted at an external
	// resource authorization server, rather than issuing an access token.
	if constants.TokenTypeIdentifier(tokenRequest.RequestedTokenType) == constants.TokenTypeIdentifierIDJAG {
		return h.handleIDJAGGrant(ctx, tokenRequest, oauthApp)
	}

	// Enforce RFC 9068 on the subject token: one declared as an access token must carry the at+jwt typ
	// header. This runs before ValidateSubjectToken because validating a subject auth assertion spends
	// it, and a token rejected on its typ should not have been spent first.
	if errResp := h.validateAccessTokenType(tokenRequest.SubjectToken,
		tokenRequest.SubjectTokenType, "subject_token"); errResp != nil {
		return nil, errResp
	}

	// Validate and extract subject token claims. ValidateSubjectToken enforces the RFC 7009 deny list
	// for self-issued tokens; a revoked token is rejected as invalid_request like any other invalid
	// subject_token, while an unavailable deny list fails closed with server_error.
	subjectClaims, err := h.tokenValidator.ValidateSubjectToken(ctx, tokenRequest.SubjectToken, oauthApp)
	if err != nil { //nolint:dupl // Mirrors the actor_token classification below; only the wording differs.
		logger.Debug(ctx, "Failed to validate subject token", log.Error(err))
		switch {
		case errors.Is(err, revocation.ErrEnforcementUnavailable):
			return nil, &model.ErrorResponse{
				Error:            constants.ErrorServerError,
				ErrorDescription: "Token revocation status could not be verified",
			}
		case errors.Is(err, tokenservice.ErrAuthorizationMappingUnavailable):
			return nil, &model.ErrorResponse{
				Error:            constants.ErrorServerError,
				ErrorDescription: "Authorization mapping could not be resolved",
			}
		case errors.Is(err, tokenservice.ErrTokenExpired):
			return nil, &model.ErrorResponse{
				Error:            constants.ErrorInvalidRequest,
				ErrorDescription: "The subject_token has expired",
			}
		case errors.Is(err, tokenservice.ErrIssuerNotTrusted):
			return nil, &model.ErrorResponse{
				Error:            constants.ErrorInvalidRequest,
				ErrorDescription: "The subject_token issuer is not registered as a trusted token exchange issuer",
			}
		case errors.Is(err, tokenservice.ErrAudienceNotAccepted):
			return nil, &model.ErrorResponse{
				Error: constants.ErrorInvalidRequest,
				ErrorDescription: "The subject_token audience does not contain this server's issuer or the " +
					"trusted token audience configured for its issuer",
			}
		case errors.Is(err, tokenservice.ErrAssertionReplayed):
			return nil, &model.ErrorResponse{
				Error:            constants.ErrorInvalidRequest,
				ErrorDescription: "The subject_token has already been redeemed",
			}
		default:
			return nil, &model.ErrorResponse{
				Error:            constants.ErrorInvalidRequest,
				ErrorDescription: "Invalid subject_token",
			}
		}
	}

	// Enforce subject_token DPoP binding. The proof's jkt is verified earlier in the
	// token service and propagated via context.
	if errResp := dpop.VerifyProofBinding(ctx, subjectClaims.CnfJkt, "subject_token"); errResp != nil {
		return nil, errResp
	}

	// Validate and extract actor token claims if present
	var actorClaims *tokenservice.SubjectTokenClaims
	if tokenRequest.ActorToken != "" {
		actorClaims, err = h.tokenValidator.ValidateActorToken(ctx, tokenRequest.ActorToken, oauthApp)
		if err != nil {
			logger.Debug(ctx, "Failed to validate actor token", log.Error(err))
			// Attribute the actor_token rejection the same way as the subject_token above.
			switch {
			case errors.Is(err, revocation.ErrEnforcementUnavailable):
				return nil, &model.ErrorResponse{
					Error:            constants.ErrorServerError,
					ErrorDescription: "Token revocation status could not be verified",
				}
			case errors.Is(err, tokenservice.ErrAuthorizationMappingUnavailable):
				return nil, &model.ErrorResponse{
					Error:            constants.ErrorServerError,
					ErrorDescription: "Authorization mapping could not be resolved",
				}
			case errors.Is(err, tokenservice.ErrTokenExpired):
				return nil, &model.ErrorResponse{
					Error:            constants.ErrorInvalidRequest,
					ErrorDescription: "The actor_token has expired",
				}
			case errors.Is(err, tokenservice.ErrIssuerNotTrusted):
				return nil, &model.ErrorResponse{
					Error:            constants.ErrorInvalidRequest,
					ErrorDescription: "The actor_token issuer is not registered as a trusted token exchange issuer",
				}
			case errors.Is(err, tokenservice.ErrAudienceNotAccepted):
				return nil, &model.ErrorResponse{
					Error: constants.ErrorInvalidRequest,
					ErrorDescription: "The actor_token audience does not contain this server's issuer or the " +
						"trusted token audience configured for its issuer",
				}
			default:
				return nil, &model.ErrorResponse{
					Error:            constants.ErrorInvalidRequest,
					ErrorDescription: "Invalid actor_token",
				}
			}
		}

		// Apply the same RFC 9068 access-token typ enforcement to the actor_token.
		if errResp := h.validateAccessTokenType(tokenRequest.ActorToken,
			tokenRequest.ActorTokenType, "actor_token"); errResp != nil {
			return nil, errResp
		}
	}

	// With no actor_token, the acting party is the authenticated client itself. Agents (and
	// applications that opt in) record that delegation as an RFC 8693 act claim, matching the
	// authorization_code and CIBA paths, so a token an agent exchanges on a user's behalf stays
	// attributable to the agent. An explicit actor_token identifies the actor and takes precedence.
	if actorClaims == nil && oauthApp.ShouldAppendActorClaim() {
		actorClaims = &tokenservice.SubjectTokenClaims{Sub: oauthApp.ID}
	}
	extendDelegationChain(actorClaims, subjectClaims, h.cfg.JWT.Issuer)

	subjectEntityID, subjectCategory, errResp := h.resolveExchangeParties(ctx, subjectClaims, actorClaims, logger)
	if errResp != nil {
		return nil, errResp
	}

	// An external subject token's sub names no local account, so its permission scopes come only from
	// its connection's authorization mapping; without one, none. Its own scope claim is not an authority.
	externalSubject := subjectClaims.Iss != h.cfg.JWT.Issuer

	// Determine final scopes
	delimiter := h.exchangeDelimiter(ctx, tokenRequest, externalSubject)
	finalScopes, errResp := h.getScopes(
		tokenRequest, subjectClaims.Scopes, oauthApp.ScopeClaims, delimiter, externalSubject)
	if errResp != nil {
		return nil, errResp
	}

	// Retain OIDC scopes (governed by the app's scope-to-claims mapping); only permission scopes
	// are downscoped to the target resource server.
	oidcScopes, permissionScopes := oauth2utils.SeparateOIDCAndNonOIDCScopes(
		tokenservice.JoinScopes(finalScopes), oauthApp.ScopeClaims)

	// Bind the token to a single target resource server (RFC 8707 resource or configured default).
	// The RFC 8693 audience parameter is not honored. A request that resolves no permission scopes
	// and carries no resource is not bound to a resource server: its audience is the app's configured
	// default audiences, falling back to the client_id.
	targetRS, resErr := resourceindicators.ResolveAudienceBinding(
		ctx, h.resourceService, tokenRequest.Resources, permissionScopes, false)
	if resErr != nil {
		return nil, resErr
	}

	var finalAudiences []string
	if targetRS == nil {
		finalAudiences = []string{oauthApp.ResolveDefaultAudience(tokenRequest.ClientID)}
		finalScopes = oidcScopes
	} else {
		permissionScopes, resErr = resourceindicators.DownscopeToResourceServer(
			ctx, h.resourceService, targetRS.ID, permissionScopes)
		if resErr != nil {
			return nil, resErr
		}

		permissionScopes, errResp = tokenservice.ApplyMappedAuthorization(
			ctx, h.authzService, h.actorProvider, subjectClaims.Authorization.Targets, targetRS.ID,
			permissionScopes, externalSubject, logger)
		if errResp != nil {
			return nil, errResp
		}

		finalScopes = make([]string, 0, len(oidcScopes)+len(permissionScopes))
		finalScopes = append(finalScopes, oidcScopes...)
		finalScopes = append(finalScopes, permissionScopes...)

		finalAudiences = []string{targetRS.Identifier}
	}

	finalScopes = compactPermissionScopes(finalScopes, oidcScopes, targetRS)

	binding, sessionDeadline, errResp := h.exchangeBindingAndDeadline(ctx, subjectClaims, logger)
	if errResp != nil {
		return nil, errResp
	}

	// Build access token using token builder. It joins the subject token's token family, so revoking the grant
	// it came from, or ending the session that grant belongs to, also revokes it.
	userSubConfig := oauthApp.UserAccessTokenConfig()
	accessToken, err := h.tokenBuilder.BuildAccessToken(ctx, &tokenservice.AccessTokenBuildContext{
		Subject:            subjectClaims.Sub,
		Audiences:          finalAudiences,
		ClientID:           tokenRequest.ClientID,
		Scopes:             finalScopes,
		SubjectAttributes:  tokenservice.FilterAttributesByAllowList(subjectClaims.UserAttributes, userSubConfig),
		GrantType:          string(providers.GrantTypeTokenExchange),
		OAuthApp:           oauthApp,
		ActorClaims:        actorClaims,
		ValidityPeriod:     userSubConfig.ValidityPeriodOrZero(),
		DPoPJkt:            dpop.GetJkt(ctx),
		TokenFamilyID:      binding.TokenFamilyID,
		ConsentID:          subjectClaims.ConsentID,
		SubjectEntityID:    subjectEntityID,
		SubjectCategory:    subjectCategory,
		SourceIDP:          subjectClaims.SourceIDP,
		AuthTime:           subjectClaims.AuthTime,
		SessionDeadline:    sessionDeadline,
		SubjectTokenExpiry: subjectClaims.AccessTokenExpiry,
	})
	if err != nil {
		return nil, h.exchangeErrorResponse(ctx, logger, err, "Failed to generate token")
	}

	return &model.TokenResponseDTO{
		AccessToken: *accessToken,
	}, nil
}

// exchangeBindingAndDeadline returns the binding the exchanged token carries and, for an auth assertion or an
// ID token, the absolute deadline of the session it names, which caps the token.
func (h *tokenExchangeGrantHandler) exchangeBindingAndDeadline(ctx context.Context,
	subjectClaims *tokenservice.SubjectTokenClaims, logger *log.Logger) (
	tokenservice.SessionBinding, time.Time, *model.ErrorResponse) {
	binding, err := tokenservice.ResolveBinding(providers.GrantTypeTokenExchange,
		tokenservice.SessionBinding{TokenFamilyID: subjectClaims.TokenFamilyID})
	if err != nil {
		return tokenservice.SessionBinding{}, time.Time{}, tokenBuildErrorResponse(ctx, logger, err,
			"Failed to generate token")
	}
	sessionDeadline, err := loginSessionDeadline(ctx, h.ssoSession, subjectClaims.SessionID)
	if err != nil {
		return tokenservice.SessionBinding{}, time.Time{}, h.exchangeErrorResponse(ctx, logger, err,
			"Session state could not be verified")
	}
	return binding, sessionDeadline, nil
}

// exchangeErrorResponse returns the response for an exchange that could not issue its token. A subject_token whose
// session has ended, or that expires while the token is built, answers invalid_request, as RFC 8693 does for any
// subject_token it can't accept.
func (h *tokenExchangeGrantHandler) exchangeErrorResponse(ctx context.Context, logger *log.Logger, err error,
	description string) *model.ErrorResponse {
	switch {
	case errors.Is(err, tokenservice.ErrSessionEnded):
		logger.Debug(ctx, "Token exchange refused", log.Error(err))
		return &model.ErrorResponse{
			Error:            constants.ErrorInvalidRequest,
			ErrorDescription: "The subject_token's session has ended",
		}
	case errors.Is(err, tokenservice.ErrTokenExpired):
		logger.Debug(ctx, "Token exchange refused", log.Error(err))
		return &model.ErrorResponse{
			Error:            constants.ErrorInvalidRequest,
			ErrorDescription: "The subject_token has expired",
		}
	}
	return tokenBuildErrorResponse(ctx, logger, err, description)
}

// handleDeviceSecretGrant exchanges a device secret: it runs the client's authentication flow silently
// on the session the token names, as prompt=none does, and issues the tokens the authorization code
// grant would, with a refresh token when the client allows that grant. A flow that cannot complete
// without the user is answered with interaction_required.
func (h *tokenExchangeGrantHandler) handleDeviceSecretGrant(ctx context.Context, tokenRequest *model.TokenRequest,
	oauthApp *providers.OAuthClient, logger *log.Logger) (*model.TokenResponseDTO, *model.ErrorResponse) {
	if tokenRequest.ActorToken != "" {
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorInvalidRequest,
			ErrorDescription: "A device secret cannot be exchanged with an actor_token",
		}
	}
	if requested := constants.TokenTypeIdentifier(tokenRequest.RequestedTokenType); requested != "" &&
		requested != constants.TokenTypeIdentifierAccessToken {
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorInvalidRequest,
			ErrorDescription: "Only an access token can be requested with a device secret",
		}
	}
	if h.authorizeService == nil || h.codeGrant == nil {
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorInvalidRequest,
			ErrorDescription: "device secrets are not accepted",
		}
	}

	claims, err := h.tokenValidator.ValidateDeviceSecret(ctx, tokenRequest.SubjectToken)
	if err != nil {
		logger.Debug(ctx, "Failed to validate device secret", log.Error(err))
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorInvalidRequest,
			ErrorDescription: "Invalid subject_token",
		}
	}

	authCode, authErr := h.authorizeService.AuthorizeWithSSOSession(ctx, oauthApp, authz.SSOSessionAuthorization{
		SessionData: claims.SessionData,
		Scope:       tokenRequest.Scope,
		Resources:   tokenRequest.Resources,
	})
	if authErr != nil {
		switch authErr.Code {
		case constants.ErrorServerError:
			return nil, &model.ErrorResponse{
				Error:            constants.ErrorServerError,
				ErrorDescription: "Failed to process token request",
			}
		case constants.ErrorLoginRequired:
			return nil, &model.ErrorResponse{
				Error:            constants.ErrorInteractionRequired,
				ErrorDescription: "The SSO session cannot be used without user interaction",
			}
		default:
			return nil, &model.ErrorResponse{Error: authErr.Code, ErrorDescription: authErr.Message}
		}
	}
	// The sessions are kept as the caller posted them, so the session the flow ran on must be the
	// device secret subject's; another user's session posted in its place is refused here. The entity
	// ID is compared, not the token subject, which each application may map to its own attribute.
	if authCode.SubjectID == "" || authCode.SubjectID != claims.Subject {
		logger.Debug(ctx, "Device secret session belongs to another subject")
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorInvalidGrant,
			ErrorDescription: "The device secret's session does not belong to its subject",
		}
	}

	tokenResponse, errResp := h.codeGrant.issueTokens(ctx, tokenRequest, oauthApp, authCode,
		providers.GrantTypeTokenExchange, logger)
	if errResp != nil {
		return nil, errResp
	}
	tokenResponse.IssuesRefreshToken = true
	return tokenResponse, nil
}

// isDeviceSecretSubjectToken reports whether the subject token is a device secret: a JWT, as its
// subject_token_type says, whose typ header names it one.
func isDeviceSecretSubjectToken(tokenRequest *model.TokenRequest) bool {
	if constants.TokenTypeIdentifier(tokenRequest.SubjectTokenType) != constants.TokenTypeIdentifierJWT {
		return false
	}
	header, err := jwt.DecodeJWTHeader(tokenRequest.SubjectToken)
	if err != nil {
		return false
	}
	typ, _ := header["typ"].(string)
	return typ == jwt.TokenTypeDeviceSecret
}

// handleIDJAGGrant issues an ID-JAG (Identity Assertion Authorization Grant) in response to a
// token-exchange request with requested_token_type=urn:ietf:params:oauth:token-type:id-jag. The
// subject_token must be a self-issued token, and the audience parameter must match one of the
// application's configured allowed audiences. DPoP binding is out of scope for ID-JAGs.
func (h *tokenExchangeGrantHandler) handleIDJAGGrant(ctx context.Context, tokenRequest *model.TokenRequest,
	oauthApp *providers.OAuthClient) (*model.TokenResponseDTO, *model.ErrorResponse) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "TokenExchangeGrantHandler"))

	// The resource parameter (RFC 8707) is optional for ID-JAG requests; when present it is validated
	// up front and later embedded in the ID-JAG's `resource` claim for the resource AS to process.
	if errResp := resourceindicators.ValidateResourceURIs(tokenRequest.Resources); errResp != nil {
		return nil, errResp
	}

	// The deployment must allow ID-JAG issuance, and the application must have ID-JAG enabled and
	// configured with at least one allowed audience.
	if !h.cfg.OAuth.IDJAG.Issuance.IsEnabled() ||
		oauthApp == nil || oauthApp.Token == nil || oauthApp.Token.IDJAG == nil ||
		!oauthApp.Token.IDJAG.Enabled || len(oauthApp.Token.IDJAG.AllowedAudiences) == 0 {
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorInvalidTarget,
			ErrorDescription: "The client is not permitted to request ID-JAGs",
		}
	}

	// Only confidential clients may request ID-JAGs; a public client cannot safely hold the grant.
	if oauthApp.TokenEndpointAuthMethod == providers.TokenEndpointAuthMethodNone {
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorInvalidClient,
			ErrorDescription: "ID-JAG requests require a confidential client",
		}
	}

	// The audience parameter is required and must exactly match a configured allowed audience. Exactly
	// one audience is permitted so the issued ID-JAG is unambiguously targeted at a single RS.
	if len(tokenRequest.Audiences) == 0 {
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorInvalidTarget,
			ErrorDescription: "The audience parameter is required for ID-JAG requests",
		}
	}
	if len(tokenRequest.Audiences) > 1 {
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorInvalidTarget,
			ErrorDescription: "Exactly one audience is required for ID-JAG requests",
		}
	}
	audience := tokenRequest.Audiences[0]
	if !slices.Contains(oauthApp.Token.IDJAG.AllowedAudiences, audience) {
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorInvalidTarget,
			ErrorDescription: "The requested audience is not permitted for this client",
		}
	}

	// The subject token must be a genuine self-issued ID token. ValidateIDJAGSubjectToken rejects
	// access tokens (typ at+jwt), refresh tokens (access_token_sub claim), and external-issuer subject
	// tokens, so a re-audienced token-exchange access token cannot be laundered into an ID-JAG.
	subjectClaims, err := h.tokenValidator.ValidateIDJAGSubjectToken(ctx, tokenRequest.SubjectToken, oauthApp)
	if err != nil {
		logger.Debug(ctx, "Failed to validate subject token for ID-JAG request", log.Error(err))
		if errors.Is(err, revocation.ErrEnforcementUnavailable) {
			return nil, &model.ErrorResponse{
				Error:            constants.ErrorServerError,
				ErrorDescription: "Token revocation status could not be verified",
			}
		}
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorInvalidRequest,
			ErrorDescription: "subject_token must be an ID token issued to this client",
		}
	}

	// Bind the subject token to the authenticated client: the draft requires the assertion's audience
	// to match the client_id of the client authentication.
	if len(subjectClaims.Aud) == 0 || !slices.Contains(subjectClaims.Aud, tokenRequest.ClientID) {
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorInvalidRequest,
			ErrorDescription: "subject_token audience does not match the authenticated client",
		}
	}

	// As for any exchange of an ID token, its session caps the ID-JAG, and once ended refuses it.
	sessionDeadline, err := loginSessionDeadline(ctx, h.ssoSession, subjectClaims.SessionID)
	if err != nil {
		return nil, h.exchangeErrorResponse(ctx, logger, err, "Session state could not be verified")
	}

	grantedScopes := tokenservice.ParseScopes(tokenRequest.Scope)

	idjag, err := h.tokenBuilder.BuildIDJAG(ctx, &tokenservice.IDJAGBuildContext{
		Subject:         subjectClaims.Sub,
		Audience:        audience,
		ClientID:        tokenRequest.ClientID,
		Scopes:          grantedScopes,
		Resources:       tokenRequest.Resources,
		UserAttributes:  subjectClaims.UserAttributes,
		OAuthApp:        oauthApp,
		SessionDeadline: sessionDeadline,
	})
	if err != nil {
		return nil, h.exchangeErrorResponse(ctx, logger, err, "Failed to generate token")
	}

	return &model.TokenResponseDTO{
		AccessToken: *idjag,
	}, nil
}

// validateAccessTokenType enforces the RFC 9068 typ header for a token presented as an access token.
// When the declared token type is urn:ietf:params:oauth:token-type:access_token, the token's typ
// header must be at+jwt.
func (h *tokenExchangeGrantHandler) validateAccessTokenType(
	token string,
	tokenType string,
	tokenLabel string,
) *model.ErrorResponse {
	if constants.TokenTypeIdentifier(tokenType) != constants.TokenTypeIdentifierAccessToken {
		return nil
	}

	header, err := jwt.DecodeJWTHeader(token)
	if err != nil {
		return &model.ErrorResponse{
			Error:            constants.ErrorInvalidRequest,
			ErrorDescription: "Invalid " + tokenLabel,
		}
	}

	if typ, _ := header["typ"].(string); !jwt.IsAccessTokenType(typ) {
		return &model.ErrorResponse{
			Error:            constants.ErrorInvalidRequest,
			ErrorDescription: "The " + tokenLabel + " is not an access token (missing at+jwt typ header)",
		}
	}

	return nil
}

// getScopes validates and determines the scopes for the new token. When authorityIsMapping (an external
// subject token), the subject token's own scope claim is skipped; requested scopes are only candidates
// for ApplyMappedAuthorization to decide, with no fallback when the mapping resolves nothing or the
// connection has none.
func (h *tokenExchangeGrantHandler) getScopes(
	tokenRequest *model.TokenRequest,
	subjectScopes []string,
	scopeClaims map[string][]string,
	delimiter string,
	authorityIsMapping bool,
) ([]string, *model.ErrorResponse) {
	if tokenRequest.Scope == "" {
		if authorityIsMapping {
			// Nothing was requested to evaluate against the mapping, and the subject token's own
			// scope claim is not an authority here, so there is nothing to grant.
			return []string{}, nil
		}
		return subjectScopes, nil
	}

	requestedScopes := tokenservice.ParseScopes(tokenRequest.Scope)
	if len(requestedScopes) == 0 {
		return []string{}, nil
	}

	if authorityIsMapping {
		return requestedScopes, nil
	}

	// If subject token has no scopes, reject requests asking for scopes: for a self-issued subject
	// token, its own scope claim is the only authority.
	if len(subjectScopes) == 0 {
		return nil, &model.ErrorResponse{
			Error: constants.ErrorInvalidScope,
			ErrorDescription: "Cannot request scopes when the subject token has no scopes. " +
				"Requested scopes must be a subset of the subject token's scopes.",
		}
	}

	// Hierarchical permission grants can narrow to descendants; OIDC grants stay exact.
	oidcScopes := oidcScopeSet(slices.Concat(subjectScopes, requestedScopes), scopeClaims)
	validRequestedScopes := []string{}
	for _, requestedScope := range requestedScopes {
		if grantPermits(requestedScope, subjectScopes, oidcScopes, delimiter) {
			validRequestedScopes = append(validRequestedScopes, requestedScope)
		}
	}

	return validRequestedScopes, nil
}

// extendDelegationChain nests a self-issued subject token's act claim under the current actor, keeping
// the delegation history (RFC 8693 Section 4.1). It replaces the actor_token's own chain and does not
// repeat an actor that already heads it. An external issuer's chain is not carried, since it names
// actors in that issuer's namespace.
func extendDelegationChain(actorClaims, subjectClaims *tokenservice.SubjectTokenClaims, serverIssuer string) {
	subjectAct := subjectClaims.NestedAct
	if actorClaims == nil || len(subjectAct) == 0 || subjectClaims.Iss != serverIssuer {
		return
	}
	if isCurrentActor(subjectAct, actorClaims, serverIssuer) {
		subjectAct, _ = subjectAct["act"].(map[string]interface{})
	}
	actorClaims.NestedAct = subjectAct
}

// isCurrentActor reports whether the act claim names the given actor. A missing issuer on either side
// means this server, which records the authenticated client as an actor without one.
func isCurrentActor(
	act map[string]interface{}, actorClaims *tokenservice.SubjectTokenClaims, serverIssuer string,
) bool {
	sub, _ := act["sub"].(string)
	iss, _ := act["iss"].(string)
	// act.iss is the actor's source IdP when the actor is an external identity provider's subject.
	return sub == actorClaims.Sub &&
		cmp.Or(iss, serverIssuer) == cmp.Or(actorClaims.SourceIDP, actorClaims.Iss, serverIssuer)
}

// resolveExchangeParties names the subject and the actor by resource ID and category, even where the
// issuing application mapped sub to an attribute, so the token builder checks and caps the exchanged
// token by those entities. It returns the subject's and records the actor's on actorClaims.
func (h *tokenExchangeGrantHandler) resolveExchangeParties(ctx context.Context,
	subjectClaims, actorClaims *tokenservice.SubjectTokenClaims, logger *log.Logger) (
	string, string, *model.ErrorResponse) {
	subjectEntityID, subjectCategory, errResp := h.resolveExchangedEntity(ctx, subjectClaims, "subject_token", logger)
	if errResp != nil {
		return "", "", errResp
	}
	if actorClaims != nil {
		actorClaims.EntityID, _, errResp = h.resolveExchangedEntity(ctx, actorClaims, "actor_token", logger)
		if errResp != nil {
			return "", "", errResp
		}
	}
	return subjectEntityID, subjectCategory, nil
}

// resolveExchangedEntity returns the resource ID and category of the entity a self-issued subject or
// actor token names, and empty strings when it cannot tell. An external identity provider's sub names
// no local account, even when it equals a local entity's ID, so it is never resolved, whether the token
// came from that provider or was issued here for its subject. The category is empty when the attribute
// cache entry does not record it.
// sub is the resource ID unless the issuing application mapped it to an attribute, in which case the
// token's aci entry records the entity, as the refresh grant relies on. A sub the actor provider does
// not find, or cannot look up because the entity provider does not support it, falls back to that
// entry; any other lookup failure fails the exchange, since an unresolved party is neither checked nor
// capped. An entry that has expired, or was created before entries recorded the entity, leaves the
// entity unresolved rather than failing the exchange.
func (h *tokenExchangeGrantHandler) resolveExchangedEntity(ctx context.Context,
	claims *tokenservice.SubjectTokenClaims, slot string, logger *log.Logger) (
	string, string, *model.ErrorResponse) {
	if h.actorProvider == nil || claims.Sub == "" || claims.Iss != h.cfg.JWT.Issuer || claims.SourceIDP != "" {
		return "", "", nil
	}

	entity, svcErr := h.actorProvider.GetActor(ctx, claims.Sub)
	if svcErr == nil {
		if entity == nil {
			return claims.Sub, "", nil
		}
		return claims.Sub, string(entity.Category), nil
	}
	if svcErr.Type != tidcommon.ClientErrorType && svcErr.Code != actorprovider.ErrorActorLookupNotSupported.Code {
		logger.Error(ctx, "Failed to resolve the "+slot+" subject",
			log.String("error", svcErr.Error.DefaultValue))
		return "", "", &model.ErrorResponse{
			Error:            constants.ErrorServerError,
			ErrorDescription: "Failed to resolve the " + slot + " subject",
		}
	}
	logger.Debug(ctx, "The "+slot+" subject does not resolve to an entity",
		log.String("error", svcErr.Error.DefaultValue))

	if claims.AttributeCacheID == "" {
		return "", "", nil
	}
	entry, cacheErr := h.attrCache.GetAttributeCache(ctx, claims.AttributeCacheID)
	if cacheErr != nil && cacheErr.Type != tidcommon.ClientErrorType {
		logger.Error(ctx, "Failed to read the "+slot+" attribute cache entry",
			log.String("error", cacheErr.ErrorDescription.DefaultValue))
		return "", "", &model.ErrorResponse{
			Error:            constants.ErrorServerError,
			ErrorDescription: "Failed to resolve the " + slot + " subject",
		}
	}
	if cacheErr != nil || entry == nil || entry.SubjectID == "" {
		logger.Debug(ctx, "Attribute cache entry of the "+slot+" not found or names no subject",
			log.String("cache_id", claims.AttributeCacheID))
		return "", "", nil
	}
	return entry.SubjectID, entry.SubjectCategory, nil
}

// exchangeDelimiter returns the target server's enabled hierarchy delimiter when requested scopes are
// narrowed against the subject token, which the mapping replaces as the authority for an external one.
// Missing or unreadable metadata preserves exact matching; audience binding is validated later.
func (h *tokenExchangeGrantHandler) exchangeDelimiter(ctx context.Context, tokenRequest *model.TokenRequest,
	authorityIsMapping bool) string {
	if tokenRequest.Scope == "" || authorityIsMapping {
		return ""
	}
	targetRS, errResp := resourceindicators.ResolveTargetResourceServer(ctx, h.resourceService, tokenRequest.Resources)
	if errResp != nil {
		return ""
	}
	return hierarchyDelimiter(targetRS)
}
