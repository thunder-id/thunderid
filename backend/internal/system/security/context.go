// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package security

import (
	"context"
	"time"
)

type contextKey string

const (
	// securityContextKey is the context key for storing security context.
	securityContextKey contextKey = "security_context"

	// runtimeContextKey is the context key for marking a context as an internal runtime caller.
	runtimeContextKey contextKey = "runtime_context"

	// provenByContextKey is the context key for the user who proved control on behalf of another identity.
	provenByContextKey contextKey = "proven_by"
)

// SecurityContext holds immutable authenticated subject information.
type SecurityContext struct {
	subject             string
	ouID                string
	token               string
	revocationID        string
	tokenFamilyID       string
	revocationSubject   string
	revocationAppKey    string
	revocationAudiences []string
	revocationOUID      string
	selfIssued          bool
	recorded            bool
	establishedAt       time.Time
	permissions         []string
	attributes          map[string]interface{}
}

// newSecurityContext creates a new immutable SecurityContext.
func newSecurityContext(subject, ouID, token string,
	permissions []string, attributes map[string]interface{}) *SecurityContext {
	return &SecurityContext{
		subject:     subject,
		ouID:        ouID,
		token:       token,
		permissions: permissions,
		attributes:  attributes,
	}
}

// revocationIdentity returns the token attributes the revocation enforcer checks.
func (c *SecurityContext) revocationIdentity() RevocationIdentity {
	return RevocationIdentity{
		JTI:           c.revocationID,
		TokenFamilyID: c.tokenFamilyID,
		Subject:       c.revocationSubject,
		AppKey:        c.revocationAppKey,
		Audiences:     c.revocationAudiences,
		Scopes:        c.permissions,
		OUID:          c.revocationOUID,
		EstablishedAt: c.establishedAt,
	}
}

// withSecurityContext adds security context to the request context.
func withSecurityContext(ctx context.Context, authCtx *SecurityContext) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, securityContextKey, authCtx)
}

// GetSubject retrieves the authenticated subject from the context.
// Returns empty string if no security context is present.
func GetSubject(ctx context.Context) string {
	authCtx := getSecurityContext(ctx)
	if authCtx != nil {
		return authCtx.subject
	}
	return ""
}

// GetToken returns the bearer token the caller presented, for a call this deployment makes to another on
// the caller's behalf. It is empty for a management API key and a context without a security context.
func GetToken(ctx context.Context) string {
	authCtx := getSecurityContext(ctx)
	if authCtx != nil {
		return authCtx.token
	}
	return ""
}

// IsSelfIssued reports whether the caller presented a token this deployment issued. It is false for a
// trusted-issuer token, a management API key and a context without a security context.
func IsSelfIssued(ctx context.Context) bool {
	authCtx := getSecurityContext(ctx)
	return authCtx != nil && authCtx.selfIssued
}

// GetOUID retrieves the organization unit ID from the context.
// Returns empty string if no security context is present.
func GetOUID(ctx context.Context) string {
	authCtx := getSecurityContext(ctx)
	if authCtx != nil {
		return authCtx.ouID
	}
	return ""
}

// IsManagementAPIKey reports whether the context was authenticated by the management API key. Only
// that authenticator builds a context with its subject and no token, so a bearer token whose sub
// claim carries the same string is not taken for the key.
func IsManagementAPIKey(ctx context.Context) bool {
	authCtx := getSecurityContext(ctx)
	return authCtx != nil && authCtx.subject == managementAPIKeySubject && authCtx.token == ""
}

// GetPermissions retrieves the granted permissions for the authenticated caller from the context.
// Returns a defensive copy to prevent callers from modifying the underlying permissions data.
func GetPermissions(ctx context.Context) []string {
	authCtx := getSecurityContext(ctx)
	if authCtx != nil {
		result := make([]string, len(authCtx.permissions))
		copy(result, authCtx.permissions)
		return result
	}
	return []string{}
}

// IsDelegated reports whether the verified token on the context is a delegated token: one issued to a
// client acting for a user, which carries the client in an "act" claim (RFC 8693 §4.1). It reads only the
// verified token claims, so a request cannot supply or hide the answer.
func IsDelegated(ctx context.Context) bool {
	authCtx := getSecurityContext(ctx)
	if authCtx == nil {
		return false
	}
	return authCtx.attributes[claimActor] != nil
}

// GetClientID returns the OAuth client the verified token on the context was issued to, read from its
// client_id claim. It is empty when there is no token or the token names no client.
func GetClientID(ctx context.Context) string {
	clientID, _ := GetAttribute(ctx, claimClientID).(string)
	return clientID
}

// GetAttribute retrieves a specific attribute from the security token.
// Returns defensive copies for mutable types (slices, maps) to prevent modification.
// Returns nil if no security context is present or attribute doesn't exist.
func GetAttribute(ctx context.Context, key string) interface{} {
	authCtx := getSecurityContext(ctx)
	if authCtx == nil {
		return nil
	}

	value, exists := authCtx.attributes[key]
	if !exists {
		return nil
	}

	// Return defensive copies for mutable types to prevent modification
	switch v := value.(type) {
	case []string:
		result := make([]string, len(v))
		copy(result, v)
		return result
	case []interface{}:
		result := make([]interface{}, len(v))
		copy(result, v)
		return result
	case map[string]interface{}:
		result := make(map[string]interface{}, len(v))
		for k, val := range v {
			result[k] = val
		}
		return result
	default:
		// Immutable types (string, int, bool, etc.) are safe to return directly
		return value
	}
}

// WithSecurityContext attaches sc to ctx, so GetSubject, GetOUID, GetPermissions, and GetAttribute
// resolve for it. Exported for authenticated surfaces outside the REST gate (e.g. the MCP server)
// that build their own request context after calling BearerAuthenticator.Authenticate directly,
// rather than going through the securityService middleware that attaches it for REST requests.
func WithSecurityContext(ctx context.Context, sc *SecurityContext) context.Context {
	return withSecurityContext(ctx, sc)
}

// WithRecordedCaller rebuilds a caller recorded earlier in the same flow, for a step that caller started but
// does not send. The result is never a runtime context.
func WithRecordedCaller(ctx context.Context, subject, ouID string, permissions []string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx = context.WithValue(ctx, runtimeContextKey, false)
	sc := newSecurityContext(subject, ouID, "", permissions, nil)
	sc.recorded = true
	return withSecurityContext(ctx, sc)
}

// IsRecordedCaller reports whether the caller was rebuilt by WithRecordedCaller rather than presenting a
// credential on this request.
func IsRecordedCaller(ctx context.Context) bool {
	authCtx := getSecurityContext(ctx)
	return authCtx != nil && authCtx.recorded
}

// WithRuntimeContext marks the context as an internal runtime caller.
// Runtime contexts bypass standard subject-based authorization checks without requiring an
// authenticated subject. This is intended for internal system operations initiated from public
// paths (e.g., flow executors during registration, token enrichment) where no user token is available.
func WithRuntimeContext(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, runtimeContextKey, true)
}

// WithProvenBy records the user who proved control of an identity on its behalf, such as the owner of an agent
// completing a reset of its credential, so a self-service operation on that identity is attributed to the user.
func WithProvenBy(ctx context.Context, userID string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, provenByContextKey, userID)
}

// GetProvenBy returns the user WithProvenBy recorded, or an empty string when there is none.
func GetProvenBy(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	userID, _ := ctx.Value(provenByContextKey).(string)
	return userID
}

// IsRuntimeContext returns true if the context was marked as an internal runtime caller
// via WithRuntimeContext.
func IsRuntimeContext(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(runtimeContextKey).(bool)
	return v
}

// getSecurityContext is an internal helper to retrieve the security context.
// This function is unexported to prevent downstream services from accessing the raw context object.
func getSecurityContext(ctx context.Context) *SecurityContext {
	if ctx == nil {
		return nil
	}
	authCtx, _ := ctx.Value(securityContextKey).(*SecurityContext)
	return authCtx
}
