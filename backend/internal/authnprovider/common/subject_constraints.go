// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package common

import (
	"context"
	"slices"

	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// SubjectTypeConstraints are the request-scoped limits on which entities the application/agent driving
// the current authentication accepts as its subject. They are carried on the Go context.Context rather
// than a NodeContext field or the AuthnMetadata contract, so they reach the authentication providers
// below the flow graph: a flow author cannot omit the check by rewriting a flow definition, and no
// executor has to opt in.
type SubjectTypeConstraints struct {
	// AllowedUserTypes are the user type handles accepted as a subject. Empty accepts a user of any type.
	AllowedUserTypes []string
	// AllowedAgentTypes are the agent type handles accepted as a subject. Empty accepts no agent, and
	// providers.AnyAgentType as the only entry accepts an agent of any agent type.
	AllowedAgentTypes []string
	// RequiredSubjectID, when set, is the entity ID of the only subject accepted, whatever its category:
	// a personal agent accepts only its owner. Empty leaves the subject to the type constraints.
	RequiredSubjectID string
}

// PermitsSubject reports whether an entity of the given category and type may authenticate under
// these constraints. An empty user type list leaves users unrestricted, so an application that lists
// no user types keeps accepting every user.
func (c SubjectTypeConstraints) PermitsSubject(category providers.EntityCategory, entityType string) bool {
	switch category {
	case providers.EntityCategoryAgent:
		return slices.Equal(c.AllowedAgentTypes, []string{providers.AnyAgentType}) ||
			slices.Contains(c.AllowedAgentTypes, entityType)
	case providers.EntityCategoryUser:
		return len(c.AllowedUserTypes) == 0 || slices.Contains(c.AllowedUserTypes, entityType)
	}
	return true
}

// PermitsSubjectID reports whether the entity with the given ID may authenticate under these constraints:
// any entity when no subject is required, otherwise only the required one.
func (c SubjectTypeConstraints) PermitsSubjectID(entityID string) bool {
	return c.RequiredSubjectID == "" || c.RequiredSubjectID == entityID
}

type subjectTypeConstraintsContextKey struct{}

// WithSubjectTypeConstraints returns a context carrying the subject type constraints of the
// application/agent driving the current authentication.
func WithSubjectTypeConstraints(ctx context.Context, c SubjectTypeConstraints) context.Context {
	return context.WithValue(ctx, subjectTypeConstraintsContextKey{}, c)
}

// SubjectTypeConstraintsFrom returns the subject type constraints carried on the context. The
// second return value reports whether any were set: entry points that are not scoped to an
// application (the credentials authentication API, admin operations) set none, and callers must
// skip the check rather than fall back to the zero value, which denies every agent.
func SubjectTypeConstraintsFrom(ctx context.Context) (SubjectTypeConstraints, bool) {
	c, ok := ctx.Value(subjectTypeConstraintsContextKey{}).(SubjectTypeConstraints)
	return c, ok
}

// SubjectAllowed reports whether the subject type constraints carried on the context accept the entity.
// A context without constraints, or no entity, accepts.
func SubjectAllowed(ctx context.Context, entityRef *providers.EntityReference) bool {
	constraints, ok := SubjectTypeConstraintsFrom(ctx)
	return !ok || entityRef == nil || constraints.PermitsSubjectID(entityRef.EntityID) &&
		constraints.PermitsSubject(providers.EntityCategory(entityRef.EntityCategory), entityRef.EntityType)
}
