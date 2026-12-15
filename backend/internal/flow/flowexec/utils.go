// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package flowexec

import (
	"context"
	"time"

	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// actsForCaller reports whether a flow of flowType acts with the authority of the caller who started it. The
// other flows act for whoever drives them, often an anonymous caller, so their nodes run with the server's
// authority. An unknown type acts for its caller.
func actsForCaller(flowType providers.FlowType) bool {
	switch flowType {
	case providers.FlowTypeAuthentication, providers.FlowTypeRegistration, providers.FlowTypeRecovery,
		providers.FlowTypeSignOut, providers.FlowTypeDeviceGrant, providers.FlowTypeCIBA, providers.FlowTypeSelf,
		providers.FlowTypeSystem:
		return false
	default:
		return true
	}
}

// identifiesSignInSubject reports whether a flow of flowType identifies the subject a sign-in to the application is
// for: an authentication flow, which signs the subject in, and a CIBA flow, which identifies the user a request names
// and calls the flow that signs them in.
func identifiesSignInSubject(flowType providers.FlowType) bool {
	return flowType == providers.FlowTypeAuthentication || flowType == providers.FlowTypeCIBA
}

// recordsAuthority reports whether a flow of flowType records the caller who started it, to run its later steps
// with. An invitation flow does not: each step runs with the request's own context, the admin's token on the
// admin's steps and the server's authority on the invitee's, and its role step records the admin itself.
func recordsAuthority(flowType providers.FlowType) bool {
	return actsForCaller(flowType) && flowType != providers.FlowTypeInvitation
}

// selfSubjectSource reports whether the caller starting a self flow presented their own token or a delegated one.
func selfSubjectSource(ctx context.Context) providers.BoundSubjectSource {
	if security.IsDelegated(ctx) {
		return providers.BoundSubjectSourceDelegatedToken
	}
	return providers.BoundSubjectSourceOwnToken
}

// ssoHandleTTL is how long an SSO handle issued now stays usable: as long as the session it names can
// last. It is zero without SSO sessions, where no handle is issued.
func ssoHandleTTL(ctx context.Context, sessions sessionLifetime) time.Duration {
	if sessions == nil {
		return 0
	}
	return sessions.AbsoluteTimeout(ctx)
}

// requestedProjectIDKey carries the project a flow start asked to create its entities in.
type requestedProjectIDKey struct{}

// withRequestedProjectID records the project a flow start named.
func withRequestedProjectID(ctx context.Context, projectID string) context.Context {
	return context.WithValue(ctx, requestedProjectIDKey{}, projectID)
}

// requestedProjectID returns the project a flow start named, or "" when it named none.
func requestedProjectID(ctx context.Context) string {
	projectID, _ := ctx.Value(requestedProjectIDKey{}).(string)
	return projectID
}

// requestedMaxAgeKey carries the maximum authentication age a flow start asked for.
type requestedMaxAgeKey struct{}

// withRequestedMaxAge returns a context carrying the maximum authentication age a flow start asked for.
func withRequestedMaxAge(ctx context.Context, maxAge int64) context.Context {
	return context.WithValue(ctx, requestedMaxAgeKey{}, maxAge)
}

// requestedMaxAge returns the maximum authentication age a flow start asked for, if any.
func requestedMaxAge(ctx context.Context) (int64, bool) {
	maxAge, ok := ctx.Value(requestedMaxAgeKey{}).(int64)
	return maxAge, ok
}
