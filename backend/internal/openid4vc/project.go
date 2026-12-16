// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vc

import (
	"context"
	"encoding/json"
	"strings"
	"sync"

	"github.com/thunder-id/thunderid/internal/system/jose/attestation"
	"github.com/thunder-id/thunderid/internal/system/log"
)

// ProjectSource reads the VC settings a project lays over the deployment's: only the blocks the
// project sets. ok is false when the project sets none.
type ProjectSource interface {
	ProjectSettings(ctx context.Context, projectID string) (s Settings, ok bool, err error)
}

// OUProjectResolver names the project an organization unit belongs to; empty when it belongs to none.
type OUProjectResolver interface {
	ProjectOfOU(ctx context.Context, ouID string) (string, error)
}

// OUProjectMembership decides whether an organization unit is one a project includes. A resolver that
// implements it lets OUInProject refuse resources of another project.
type OUProjectMembership interface {
	OUInProject(ctx context.Context, ouID, projectID string) (bool, error)
}

var (
	projectMu  sync.RWMutex
	projectSrc ProjectSource
	ouResolver OUProjectResolver

	// projectAnchors caches parsed trust anchors by certificate list, across projects.
	projectAnchorsMu sync.Mutex
	projectAnchors   = map[string]*attestation.Anchors{}
)

// maxCachedAnchorSets bounds the anchor cache; it is emptied when full.
const maxCachedAnchorSets = 64

// SetProjectSource installs the source of project settings. It is called once at the composition root
// of a plane that serves them.
func SetProjectSource(src ProjectSource) {
	projectMu.Lock()
	defer projectMu.Unlock()
	projectSrc = src
}

// SetOUProjectResolver installs the resolver of an organization unit's project.
func SetOUProjectResolver(r OUProjectResolver) {
	projectMu.Lock()
	defer projectMu.Unlock()
	ouResolver = r
}

// ResetProjects removes the installed project source and resolver. Tests use it.
func ResetProjects() {
	projectMu.Lock()
	defer projectMu.Unlock()
	projectSrc, ouResolver = nil, nil
	projectAnchorsMu.Lock()
	projectAnchors = map[string]*attestation.Anchors{}
	projectAnchorsMu.Unlock()
}

// ProjectOfOU returns the project of an organization unit, or empty when it has none or it cannot be
// read. A project's settings then do not apply: the deployment's do.
func ProjectOfOU(ctx context.Context, ouID string) string {
	projectMu.RLock()
	r := ouResolver
	projectMu.RUnlock()
	if r == nil || ouID == "" {
		return ""
	}
	projectID, err := r.ProjectOfOU(ctx, ouID)
	if err != nil {
		log.GetLogger().With(log.String(log.LoggerKeyComponentName, "OpenID4VC")).Warn(ctx,
			"Failed to read the project of an organization unit; using the deployment's VC settings",
			log.String("ouId", ouID), log.Error(err))
		return ""
	}
	return projectID
}

// OUInProject reports whether an organization unit is one the project includes, so a resource of that project
// may be used for the organization unit's users. A resource in no project is unscoped and always matches. Unlike
// ProjectOfOU it fails closed: an error is returned when membership cannot be decided, and the caller must refuse.
// A deployment that installs no resolver serves no projects, so every organization unit matches.
func OUInProject(ctx context.Context, ouID, projectID string) (bool, error) {
	if projectID == "" {
		return true, nil
	}
	projectMu.RLock()
	r := ouResolver
	projectMu.RUnlock()
	membership, ok := r.(OUProjectMembership)
	if !ok {
		return true, nil
	}
	return membership.OUInProject(ctx, ouID, projectID)
}

// LookupProject returns the settings in effect for a project: the project's blocks laid over the
// deployment's settings (Lookup). An empty project, a project that sets nothing, or one whose settings
// cannot be read gets the deployment's settings. The status list is the deployment's in every case.
func LookupProject(ctx context.Context, projectID string) (Settings, bool) {
	global, ok := Lookup(ctx)
	if !ok || projectID == "" {
		return global, ok
	}
	projectMu.RLock()
	src := projectSrc
	projectMu.RUnlock()
	if src == nil {
		return global, true
	}
	layer, found, err := src.ProjectSettings(ctx, projectID)
	if err != nil {
		log.GetLogger().With(log.String(log.LoggerKeyComponentName, "OpenID4VC")).Error(ctx,
			"Failed to read a project's VC settings; using the deployment's", log.String("projectId", projectID),
			log.Error(err))
		return global, true
	}
	if !found {
		return global, true
	}
	layer.StatusList = nil
	return global.over(layer), true
}

// WalletProviderAnchorsForProject returns the parsed trust anchors of the wallet providers a project
// trusts: its own list when it sets one, otherwise the deployment's. A project's list never applies to
// another project. ok is false until Initialize runs.
func WalletProviderAnchorsForProject(ctx context.Context, projectID string) (*attestation.Anchors, bool, error) {
	if projectID == "" {
		return WalletProviderAnchors(ctx)
	}
	s, ok := LookupProject(ctx, projectID)
	if !ok {
		return nil, false, nil
	}
	certs := s.WalletProviders.TrustedCertificates
	key := strings.Join(certs, "\x00")
	projectAnchorsMu.Lock()
	defer projectAnchorsMu.Unlock()
	if a, hit := projectAnchors[key]; hit {
		return a, true, nil
	}
	anchors, err := attestation.ParseAnchors(certs)
	if err != nil {
		return nil, true, err
	}
	if len(projectAnchors) >= maxCachedAnchorSets {
		projectAnchors = map[string]*attestation.Anchors{}
	}
	projectAnchors[key] = anchors
	return anchors, true, nil
}

// DecodeProjectSettings parses a project's settings. Unknown fields are rejected, so a misspelled key
// does not silently leave a protection off.
func DecodeProjectSettings(raw json.RawMessage) (Settings, error) {
	s, err := decodeSettings(raw)
	if err != nil {
		return Settings{}, invalid("%v", err)
	}
	return s, nil
}

// ValidateProjectSettings checks a project's settings as the deployment's section is checked, over the
// deployment's current settings. A project may not set the status list, which is one per issuer.
func ValidateProjectSettings(ctx context.Context, s Settings) error {
	if s.StatusList != nil {
		return invalid("statusList is set for the whole deployment, not per project")
	}
	// Before Initialize, Lookup gives empty settings: the project's blocks are then checked on their own.
	global, _ := Lookup(ctx)
	return Handler{base: global}.validate(ctx, s)
}

type projectContextKey struct{}

// WithProject returns a context whose VC settings are the project's: the issuer reads it to
// apply a project's settings in calls that do not carry the project themselves.
func WithProject(ctx context.Context, projectID string) context.Context {
	return context.WithValue(ctx, projectContextKey{}, projectID)
}

// ProjectFromContext returns the project WithProject set, or empty.
func ProjectFromContext(ctx context.Context) string {
	projectID, _ := ctx.Value(projectContextKey{}).(string)
	return projectID
}
