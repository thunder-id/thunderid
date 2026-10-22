// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package oauth

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	authncm "github.com/thunder-id/thunderid/internal/authn/common"
	idpPkg "github.com/thunder-id/thunderid/internal/idp"
	oauth2const "github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	sysconst "github.com/thunder-id/thunderid/internal/system/constants"
	httpservice "github.com/thunder-id/thunderid/internal/system/http"
	"github.com/thunder-id/thunderid/internal/system/log"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// parseIDPConfig extracts the OAuth client configuration from the identity provider details.
func parseIDPConfig(idp *providers.IDPDTO) (*OAuthClientConfig, error) {
	oAuthClientConfig := OAuthClientConfig{
		AdditionalParams: make(map[string]string),
	}

	var scopesRaw string
	for _, prop := range idp.Properties {
		name := strings.TrimSpace(prop.GetName())
		value, err := prop.GetValue()
		if err != nil {
			return nil, fmt.Errorf("failed to get value for property %s: %w", name, err)
		}
		value = strings.TrimSpace(value)

		switch name {
		case idpPkg.PropClientID:
			oAuthClientConfig.ClientID = value
		case idpPkg.PropClientSecret:
			oAuthClientConfig.ClientSecret = value
		case idpPkg.PropRedirectURI:
			oAuthClientConfig.RedirectURI = value
		case idpPkg.PropScopes:
			scopesRaw = value
		case idpPkg.PropAuthorizationEndpoint:
			oAuthClientConfig.OAuthEndpoints.AuthorizationEndpoint = value
		case idpPkg.PropTokenEndpoint:
			oAuthClientConfig.OAuthEndpoints.TokenEndpoint = value
		case idpPkg.PropUserInfoEndpoint:
			oAuthClientConfig.OAuthEndpoints.UserInfoEndpoint = value
		case idpPkg.PropUserEmailEndpoint:
			oAuthClientConfig.OAuthEndpoints.UserEmailEndpoint = value
		case idpPkg.PropJwksEndpoint:
			oAuthClientConfig.OAuthEndpoints.JwksEndpoint = value
		case idpPkg.PropIssuer, idpPkg.PropTokenExchangeEnabled:
			// Server-side configuration consumed elsewhere (token exchange).
			// These must not be forwarded as query parameters on the external authorize request.
		default:
			if value != "" {
				oAuthClientConfig.AdditionalParams[name] = value
			}
		}
	}

	if scopesRaw != "" {
		oAuthClientConfig.Scopes = sysutils.ParseStringArray(scopesRaw, ",")
		if len(oAuthClientConfig.Scopes) == 1 && strings.Contains(scopesRaw, " ") &&
			!strings.Contains(scopesRaw, ",") {
			oAuthClientConfig.Scopes = sysutils.ParseStringArray(scopesRaw, " ")
		}
	}

	return &oAuthClientConfig, nil
}

// buildTokenRequest constructs the HTTP request to exchange the authorization code for tokens.
func buildTokenRequest(ctx context.Context, oAuthClientConfig *OAuthClientConfig, code string, logger *log.Logger) (
	*http.Request, *tidcommon.ServiceError) {
	form := url.Values{}
	form.Set(oauth2const.RequestParamClientID, oAuthClientConfig.ClientID)
	form.Set(oauth2const.RequestParamClientSecret, oAuthClientConfig.ClientSecret)
	form.Set(oauth2const.RequestParamRedirectURI, oAuthClientConfig.RedirectURI)
	form.Set(oauth2const.RequestParamGrantType, string(providers.GrantTypeAuthorizationCode))
	form.Set(oauth2const.RequestParamCode, code)

	httpReq, err := http.NewRequest(http.MethodPost, oAuthClientConfig.OAuthEndpoints.TokenEndpoint,
		strings.NewReader(form.Encode()))
	if err != nil {
		logger.Error(ctx, "Failed to create token request", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	httpReq.Header.Add(sysconst.ContentTypeHeaderName, sysconst.ContentTypeFormURLEncoded)
	httpReq.Header.Add(sysconst.AcceptHeaderName, sysconst.ContentTypeJSON)

	return httpReq, nil
}

// sendTokenRequest sends the token request to the identity provider and processes the response.
func sendTokenRequest(httpReq *http.Request, httpClient httpservice.HTTPClientInterface, logger *log.Logger) (
	*TokenResponse, *tidcommon.ServiceError) {
	ctx := httpReq.Context()
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		logger.Error(ctx, "Token request to identity provider failed", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			logger.Error(ctx, "Failed to close token response body", log.Error(closeErr))
		}
	}()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnauthorized {
			logger.Warn(ctx, "Identity provider rejected the token request, check the client credentials",
				log.Int("statusCode", resp.StatusCode), log.String("response", string(body)))
			return nil, &authncm.ErrorTokenRequestRejected
		}
		logger.Error(ctx, "Token endpoint returned an error response",
			log.Int("statusCode", resp.StatusCode), log.String("response", string(body)))
		return nil, &tidcommon.InternalServerError
	}

	var tokenResp tokenEndpointResponse
	if err := json.NewDecoder(resp.Body).Decode(&tokenResp); err != nil {
		logger.Error(ctx, "Failed to parse token response", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	// Some providers, such as GitHub, answer a rejected token request with 200 and an error body.
	if tokenResp.AccessToken == "" && tokenResp.Error != "" {
		logger.Warn(ctx, "Identity provider rejected the token request, check the client credentials",
			log.String("error", tokenResp.Error))
		return nil, &authncm.ErrorTokenRequestRejected
	}

	return &tokenResp.TokenResponse, nil
}

// buildUserInfoRequest constructs the HTTP request to fetch user information from the identity provider.
func buildUserInfoRequest(ctx context.Context, userInfoEndpoint string, accessToken string, logger *log.Logger) (
	*http.Request, *tidcommon.ServiceError) {
	req, err := http.NewRequest(http.MethodGet, userInfoEndpoint, nil)
	if err != nil {
		logger.Error(ctx, "Failed to create userinfo request", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	req.Header.Set(sysconst.AuthorizationHeaderName, sysconst.TokenTypeBearer+" "+accessToken)
	req.Header.Set(sysconst.AcceptHeaderName, sysconst.ContentTypeJSON)

	return req, nil
}

// sendUserInfoRequest sends the user info request to the identity provider and processes the response.
func sendUserInfoRequest(httpReq *http.Request, httpClient httpservice.HTTPClientInterface,
	logger *log.Logger) (map[string]interface{}, *tidcommon.ServiceError) {
	ctx := httpReq.Context()
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		logger.Error(ctx, "Userinfo request to identity provider failed", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			logger.Error(ctx, "Failed to close userinfo response body", log.Error(closeErr))
		}
	}()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		logger.Error(ctx, "Userinfo endpoint returned an error response",
			log.Int("statusCode", resp.StatusCode), log.String("response", string(body)))
		return nil, &ErrorUserProfileRetrievalFailed
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		logger.Error(ctx, "Failed to read userinfo response body", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	var userInfo map[string]interface{}
	if err := json.Unmarshal(body, &userInfo); err != nil {
		logger.Error(ctx, "Failed to parse userinfo response", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	keepNumericIDExact(userInfo, body)

	return userInfo, nil
}

// keepNumericIDExact replaces a numeric id with its literal text when there is no sub, since the id
// then becomes the subject. JSON numbers decode as float64, which rounds an integer above 2^53, so two
// users' ids could otherwise become the same subject. Only an integer literal is kept: up to 2^53 it reads
// as the float did, so a subject stored before stays the same. A fraction or exponent keeps the float.
func keepNumericIDExact(userInfo map[string]interface{}, body []byte) {
	if _, ok := userInfo["id"].(float64); !ok || GetStringUserClaimValue(userInfo, "sub") != "" {
		return
	}
	// A map keeps member names exactly, where a struct field would also take "ID".
	var members map[string]json.RawMessage
	if err := json.Unmarshal(body, &members); err != nil {
		return
	}
	literal := string(members["id"])
	if digits := strings.TrimPrefix(literal, "-"); digits != "" && strings.Trim(digits, "0123456789") == "" {
		userInfo["id"] = literal
	}
}

// ProcessSubClaim validates and processes the 'sub' claim in the user info.
func ProcessSubClaim(userInfo map[string]interface{}) {
	if len(userInfo) == 0 {
		return
	}
	sub := GetStringUserClaimValue(userInfo, "sub")
	if sub != "" {
		return
	}

	id := GetStringUserClaimValue(userInfo, "id")
	if id != "" {
		userInfo["sub"] = id
		delete(userInfo, "id")
		return
	}
}

// ValidateNonce checks that the nonce in the ID token claims matches the expected nonce
// from the authorization flow. Returns nil on success or an InternalServerError on mismatch.
func ValidateNonce(ctx context.Context, claims map[string]interface{}, expectedNonce string,
	logger *log.Logger) *tidcommon.ServiceError {
	claimNonce, ok := claims[oauth2const.RequestParamNonce].(string)
	if !ok || claimNonce == "" {
		logger.Error(ctx, "Nonce missing in ID token claims")
		return &tidcommon.InternalServerError
	}
	if expectedNonce == "" {
		logger.Error(ctx, "Nonce expected from authorization flow is missing")
		return &tidcommon.InternalServerError
	}
	if claimNonce != expectedNonce {
		logger.Error(ctx, "Nonce in ID token claims does not match expected nonce")
		return &tidcommon.InternalServerError
	}

	return nil
}

// GetStringUserClaimValue retrieves a string claim value from the user info map.
// It handles string, number (int, int64, float64), and boolean types by converting them to strings.
func GetStringUserClaimValue(userInfo map[string]interface{}, claim string) string {
	if len(userInfo) == 0 {
		return ""
	}
	if val, ok := userInfo[claim]; ok {
		switch v := val.(type) {
		case string:
			return v
		case int:
			return fmt.Sprintf("%d", v)
		case int64:
			return fmt.Sprintf("%d", v)
		case float64:
			// Handle JSON numbers which are parsed as float64
			if v == float64(int64(v)) {
				// If it's a whole number, format as integer
				return fmt.Sprintf("%.0f", v)
			}
			return fmt.Sprintf("%f", v)
		case bool:
			return fmt.Sprintf("%t", v)
		}
	}
	return ""
}
