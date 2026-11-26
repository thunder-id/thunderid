// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package granthandlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	authzdetailcommon "github.com/thunder-id/thunderid/internal/authzdetail/common"
	"github.com/thunder-id/thunderid/internal/flow/session"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/model"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/revocation"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/tokenservice"
	oauth2utils "github.com/thunder-id/thunderid/internal/oauth/oauth2/utils"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// excludeRevokedScopes returns the OIDC scopes and the permission scopes not revoked since a grant was
// established, refusing the grant when it was revoked itself, when revocation leaves no scope to grant, or
// when the deny list cannot be read. ouID is the organization unit the grant was issued in, empty when unknown.
func excludeRevokedScopes(ctx context.Context, enforcementService revocation.EnforcementServiceInterface,
	grant revocation.RevocationIdentity, subject, clientID, ouID string, audiences, oidcScopes, scopes []string,
) ([]string, *model.ErrorResponse) {
	// Nil only when oauth.token_revocation is disabled, as the token validator also treats it.
	if enforcementService == nil {
		return slices.Concat(oidcScopes, scopes), nil
	}
	// Second precision, like a token's iat, so a revocation within the grant's issuing second applies.
	grant.EstablishedAt = grant.EstablishedAt.UTC().Truncate(time.Second)
	grant.Criteria = append(grant.Criteria, revocation.OUCriteria(subject, clientID, ouID, nil, nil)...)

	// One lookup answers the common case; only a match is narrowed to the grant or the revoked scopes.
	err := enforcementService.EnsureNotRevoked(ctx, revocation.RevocationIdentity{
		EstablishedAt: grant.EstablishedAt,
		Criteria:      append(scopeCriteria(subject, ouID, audiences, scopes), grant.Criteria...),
	})
	if err == nil {
		return slices.Concat(oidcScopes, scopes), nil
	}
	if !errors.Is(err, revocation.ErrTokenRevoked) {
		return nil, grantRevocationError(err)
	}
	if err := enforcementService.EnsureNotRevoked(ctx, grant); err != nil {
		return nil, grantRevocationError(err)
	}

	kept := make([]string, 0, len(scopes))
	for _, scope := range scopes {
		err := enforcementService.EnsureNotRevoked(ctx, revocation.RevocationIdentity{
			EstablishedAt: grant.EstablishedAt,
			Criteria:      scopeCriteria(subject, ouID, audiences, []string{scope}),
		})
		if err == nil {
			kept = append(kept, scope)
		} else if !errors.Is(err, revocation.ErrTokenRevoked) {
			return nil, grantRevocationError(err)
		}
	}
	// A response without scope reads as granted as requested (RFC 6749 §5.1), so nothing left is a refusal.
	if len(oidcScopes) == 0 && len(kept) == 0 {
		return nil, grantRevocationError(revocation.ErrTokenRevoked)
	}
	return slices.Concat(oidcScopes, kept), nil
}

// scopeCriteria returns the criteria revoking scopes for the subject, everywhere and within ouID, and every scope
// for an audience revoked within ouID.
func scopeCriteria(subject, ouID string, audiences, scopes []string) []revocation.Criterion {
	criteria := append(revocation.ScopeCriteria(subject, audiences, scopes),
		revocation.OUScopeCriteria(subject, ouID, audiences, scopes)...)
	if len(scopes) == 0 {
		return criteria
	}
	return append(criteria, revocation.OUAudienceCriteria(ouID, audiences)...)
}

// issuedOUID returns the organization unit a sign-in recorded as the grant's ouId attribute, empty when none.
func issuedOUID(attrs map[string]interface{}) string {
	ouID, _ := attrs[constants.ClaimOUID].(string)
	return ouID
}

// grantRevocationError maps a deny-list result to the token error refusing the grant.
func grantRevocationError(err error) *model.ErrorResponse {
	if errors.Is(err, revocation.ErrTokenRevoked) {
		return &model.ErrorResponse{
			Error:            constants.ErrorInvalidGrant,
			ErrorDescription: "The authorization grant has been revoked",
		}
	}
	return &model.ErrorResponse{
		Error:            constants.ErrorServerError,
		ErrorDescription: "Token revocation status could not be verified",
	}
}

// refreshableAuthorizationDetails returns the granted details a refresh token may carry.
func refreshableAuthorizationDetails(ctx context.Context,
	authzDetails providers.AuthorizationDetailProvider,
	granted []providers.AuthorizationDetail) ([]providers.AuthorizationDetail, *model.ErrorResponse) {
	refreshable, svcErr := authzDetails.RefreshableAuthorizationDetails(ctx, granted)
	if svcErr != nil {
		return nil, oauth2utils.AuthorizationDetailsErrorResponse(svcErr)
	}
	return refreshable, nil
}

// modifyGrantedAuthorizationDetails returns the values of the requested subset of the granted details,
// or of the whole grant, as the access token carries them.
func modifyGrantedAuthorizationDetails(ctx context.Context,
	authzDetails providers.AuthorizationDetailProvider, granted []providers.AuthorizationDetail,
	requested string) (json.RawMessage, *model.ErrorResponse) {
	if requested == "" {
		values, err := authzdetailcommon.EncodeDetailValues(granted)
		if err != nil {
			log.GetLogger().With(log.String(log.LoggerKeyComponentName, "GrantHandler")).Error(ctx,
				"Failed to encode the granted authorization details", log.Error(err))
			return nil, &model.ErrorResponse{
				Error:            constants.ErrorServerError,
				ErrorDescription: "Failed to generate token",
			}
		}
		return values, nil
	}
	modified, svcErr := authzDetails.ModifyAuthorizationDetails(ctx, granted, requested)
	if svcErr != nil {
		return nil, oauth2utils.AuthorizationDetailsErrorResponse(svcErr)
	}
	return modified, nil
}

// oidcScopeSet returns the subset of scopes that are OIDC scopes for this application, as a set for
// repeated lookup.
func oidcScopeSet(scopes []string, scopeClaims map[string][]string) map[string]struct{} {
	oidcScopes, _ := oauth2utils.SeparateOIDCAndNonOIDCScopes(tokenservice.JoinScopes(scopes), scopeClaims)
	set := make(map[string]struct{}, len(oidcScopes))
	for _, scope := range oidcScopes {
		set[scope] = struct{}{}
	}
	return set
}

// grantPermits allows exact scopes and permission descendants within the carried grant.
// Requested OIDC scopes require exact grants; held OIDC scopes cannot authorize descendants.
func grantPermits(requested string, granted []string, oidcScopes map[string]struct{}, delimiter string) bool {
	if _, isOIDC := oidcScopes[requested]; isOIDC {
		return slices.Contains(granted, requested)
	}
	for _, grant := range granted {
		if grant == requested {
			return true
		}
		if _, isOIDC := oidcScopes[grant]; isOIDC {
			continue
		}
		if security.PermissionCovers(grant, requested, delimiter) {
			return true
		}
	}
	return false
}

// hierarchyDelimiter returns the delimiter a hierarchical resource server's permissions nest on, and
// the empty delimiter, which matches exactly, for any other or for no resource server.
func hierarchyDelimiter(server *providers.ResourceServer) string {
	if server == nil || !server.HierarchicalPermissions {
		return ""
	}
	return server.Delimiter
}

// compactPermissionScopes removes covered permission strings after authorization and consent checks.
func compactPermissionScopes(scopes, oidcScopes []string,
	server *providers.ResourceServer,
) []string {
	if server == nil || !server.HierarchicalPermissions || server.Delimiter == "" {
		return scopes
	}
	result := make([]string, 0, len(scopes))
	for _, scope := range scopes {
		if slices.Contains(oidcScopes, scope) {
			result = append(result, scope)
			continue
		}
		covered := false
		for _, parent := range scopes {
			if slices.Contains(oidcScopes, parent) {
				continue
			}
			if parent != scope && security.PermissionCovers(parent, scope, server.Delimiter) {
				covered = true
				break
			}
		}
		if !covered && !slices.Contains(result, scope) {
			result = append(result, scope)
		}
	}
	return result
}

// buildDeviceSecret returns the device secret carrying the SSO sessions a grant kept for its subject. It returns
// an empty token when the grant keeps none, and a failure to build it is logged rather than failing the
// exchange, since the grant has already been spent.
func buildDeviceSecret(ctx context.Context, tokenBuilder tokenservice.TokenBuilderInterface, validity time.Duration,
	oauthApp *providers.OAuthClient, subjectID string, sessionData []model.SessionData,
	logger *log.Logger) model.TokenDTO {
	if validity == 0 || len(sessionData) == 0 {
		return model.TokenDTO{}
	}
	token, err := tokenBuilder.BuildDeviceSecret(ctx, &tokenservice.DeviceSecretBuildContext{
		OAuthApp:    oauthApp,
		SubjectID:   subjectID,
		SessionData: sessionData,
		// Each session's own deadline is checked when it is exchanged.
		ValidityPeriod: int64(math.Ceil(validity.Seconds())),
	})
	if err != nil {
		logger.Error(ctx, "Failed to build the device secret", log.Error(err))
		return model.TokenDTO{}
	}
	return *token
}

// loginSessionDeadline returns the absolute deadline of the session a login's tokens are issued under, which their
// expiry may not pass. A login without a session gets the zero time. A session that has ended or expired returns
// tokenservice.ErrSessionEnded.
func loginSessionDeadline(ctx context.Context, sessions session.Service, sessionID string) (time.Time, error) {
	if sessionID == "" || sessions == nil {
		return time.Time{}, nil
	}
	deadline, live, err := sessions.AbsoluteDeadline(ctx, sessionID, time.Now().UTC())
	if err != nil {
		return time.Time{}, fmt.Errorf("failed to read the login's session: %w", err)
	}
	if !live {
		return time.Time{}, tokenservice.ErrSessionEnded
	}
	return deadline, nil
}
