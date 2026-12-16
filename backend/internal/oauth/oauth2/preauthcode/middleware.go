// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package preauthcode

import (
	"net/http"
	"strings"

	"github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/jose/attestation"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// AnonymousClientMiddleware attributes a pre-authorized_code token request that names no client to the
// configured wallet application. OpenID4VCI 1.0 section 6.1 lets a wallet redeem a pre-authorized code
// without a client_id when the authorization server allows anonymous access; the rest of the token
// endpoint still works on a known client. Requests that identify a client, and every other grant, pass
// through unchanged. With an empty clientID the middleware does nothing.
func AnonymousClientMiddleware(clientID string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if clientID == "" {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := r.ParseForm(); err != nil ||
				r.PostForm.Get(constants.RequestParamGrantType) != string(providers.GrantTypePreAuthorizedCode) {
				next.ServeHTTP(w, r)
				return
			}
			// Only HTTP Basic authenticates a client here. Some wallets resend the access token of an
			// earlier issuance as "Authorization: DPoP <token>" on the token request; that names
			// no client, so it is dropped rather than failing client authentication. A DPoP proof, sent
			// in its own header, is kept and still binds the new access token.
			if auth := r.Header.Get(serverconst.AuthorizationHeaderName); auth != "" &&
				!strings.HasPrefix(strings.ToLower(auth), "basic ") {
				r.Header.Del(serverconst.AuthorizationHeaderName)
			}
			if r.Header.Get(serverconst.AuthorizationHeaderName) == "" &&
				r.Form.Get(constants.RequestParamClientID) == "" &&
				r.Form.Get(constants.RequestParamClientSecret) == "" &&
				r.Form.Get(constants.RequestParamClientAssertion) == "" &&
				r.Form.Get(constants.RequestParamClientAssertionType) == "" &&
				r.Header.Get(attestation.HeaderClientAttestation) == "" {
				r.Form.Set(constants.RequestParamClientID, clientID)
				r.PostForm.Set(constants.RequestParamClientID, clientID)
			}
			next.ServeHTTP(w, r)
		})
	}
}
