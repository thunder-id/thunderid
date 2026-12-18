// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package authzen

import (
	"net/http"
	"slices"

	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/error/apierror"
	"github.com/thunder-id/thunderid/internal/system/security"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
)

// accessScope is the scope an access token must carry to call the AuthZEN access endpoints in bearer mode.
const accessScope = "authzen:access"

// bearerGuard admits only requests carrying a verified access token with the access scope. The token is
// verified, and checked for revocation, by the security middleware, which leaves its result on the
// request context; /access/** stays a public path there so that the Direct Auth Secret mode keeps working.
type bearerGuard struct{}

// newBearerGuard creates the bearer token guard.
func newBearerGuard() directAuthGuardProvider {
	return &bearerGuard{}
}

// Wrap responds 401 with a Bearer challenge when no verified token is present, and 403 when the token
// lacks the access scope.
func (g *bearerGuard) Wrap(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		if security.GetSubject(ctx) == "" || security.IsManagementAPIKey(ctx) {
			w.Header().Set(serverconst.WWWAuthenticateHeaderName, serverconst.TokenTypeBearer)
			sysutils.WriteErrorResponse(ctx, w, http.StatusUnauthorized, apierror.ErrUnauthorized)
			return
		}
		if !slices.Contains(security.GetPermissions(ctx), accessScope) {
			sysutils.WriteErrorResponse(ctx, w, http.StatusForbidden, apierror.ErrForbidden)
			return
		}
		next(w, r)
	}
}
