// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package resourcedependency provides a registry that aggregates resource dependency
// information across services. A service that owns a resource asks the registry which
// other resources reference it; the registry fans out to all registered providers.
package resourcedependency

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/thunder-id/thunderid/internal/system/log"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

const loggerComponentName = "DependencyRegistry"

// BehaviorFallback indicates the referencing resource keeps its reference and
// resolves it to the system default at read time when the target is deleted.
const BehaviorFallback = "fallback"

// BehaviorRestrict indicates the referencing resource forbids deletion of the target while the
// reference exists; the caller must remove or reassign the reference before the target can be deleted.
const BehaviorRestrict = "restrict"

// BehaviorCascade indicates the referencing resource is removed together with the target: the provider deletes
// it from CascadeDeleteDependencies, so it does not block the target's deletion.
const BehaviorCascade = "cascade"

// isBlocking reports whether a behaviorOnDelete value forbids deletion of the referenced resource.
func isBlocking(behaviorOnDelete string) bool {
	return behaviorOnDelete == BehaviorRestrict
}

// BlockingUsages returns the dependencies in the response whose behaviorOnDelete forbids deletion
// of the target resource. Returns an empty slice when there are none.
func BlockingUsages(resp *DependenciesResponse) []ResourceDependency {
	blocking := make([]ResourceDependency, 0)
	if resp == nil {
		return blocking
	}
	for _, u := range resp.Usages {
		if isBlocking(u.BehaviorOnDelete) {
			blocking = append(blocking, u)
		}
	}
	return blocking
}

// PaginateUsages narrows resp.Usages to the [offset, offset+limit) window in place and updates
// Count to reflect the returned page. TotalResults and Summary continue to describe the full result
// set. A nil response, or one whose TotalResults is nil (usage unavailable), is returned unchanged.
func PaginateUsages(resp *DependenciesResponse, limit, offset int) *DependenciesResponse {
	if resp == nil || resp.TotalResults == nil {
		return resp
	}

	total := len(resp.Usages)
	start := offset
	if start > total {
		start = total
	}
	end := start + limit
	if end > total {
		end = total
	}

	resp.Usages = resp.Usages[start:end]
	resp.Count = len(resp.Usages)
	return resp
}

// Resource type identifiers shared across dependency providers and consumers.
const (
	ResourceTypeTheme                = "theme"
	ResourceTypeLayout               = "layout"
	ResourceTypeFlow                 = "flow"
	ResourceTypeUser                 = "user"
	ResourceTypeUserType             = "userType"
	ResourceTypeAgentType            = "agentType"
	ResourceTypeApplication          = "application"
	ResourceTypeAgent                = "agent"
	ResourceTypeGroup                = "group"
	ResourceTypeIDP                  = "idp"
	ResourceTypeNotificationSender   = "notificationSender"
	ResourceTypeAuthZENPDPConnection = "authzenPdpConnection"
	ResourceTypeHTTPConnection       = "httpConnection"
	ResourceTypeNotificationTemplate = "notificationTemplate"
	ResourceTypeOU                   = "organizationUnit"
	ResourceTypeResourceServer       = "resourceServer"
	ResourceTypeResource             = "resource"
	ResourceTypeAction               = "action"
	ResourceTypeSharingPolicy        = "sharingPolicy"
	ResourceTypeRole                 = "role"
	ResourceTypeVCIConfiguration     = "credentialConfiguration"
	ResourceTypeVPDefinition         = "presentationDefinition"
	ResourceTypeServerConfig         = "serverConfig"
)

// SummarizeBlockingUsages renders a deterministic, human-readable summary of blocking dependencies
// grouped by resource type, e.g. "2 flow(s)".
func SummarizeBlockingUsages(usages []ResourceDependency) string {
	counts := make(map[string]int)
	for _, u := range usages {
		counts[u.ResourceType]++
	}
	types := make([]string, 0, len(counts))
	for rt := range counts {
		types = append(types, rt)
	}
	sort.Strings(types)
	parts := make([]string, 0, len(types))
	for _, rt := range types {
		parts = append(parts, fmt.Sprintf("%d %s(s)", counts[rt], humanizeResourceType(rt)))
	}
	return strings.Join(parts, ", ")
}

// humanizeResourceType renders a camelCase resource type as a lowercase noun for user-facing
// summaries, e.g. "notificationSender" -> "notification sender".
func humanizeResourceType(rt string) string {
	var b strings.Builder
	for i, r := range rt {
		if i > 0 && r >= 'A' && r <= 'Z' {
			b.WriteByte(' ')
			b.WriteRune(r - 'A' + 'a')
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// ResourceDependency describes one resource that references another resource.
type ResourceDependency struct {
	ResourceType     string `json:"resourceType"`
	ID               string `json:"id"`
	DisplayName      string `json:"displayName"`
	BehaviorOnDelete string `json:"behaviorOnDelete"`
}

// DependenciesResponse is the aggregated, serialisable result of a dependency lookup.
// TotalResults and Summary are nil when dependency data is unavailable (i.e. a
// provider failed to report); callers must treat nil as "unknown" and an empty
// result as "confirmed empty".
type DependenciesResponse struct {
	TotalResults *int                 `json:"totalResults"`
	Count        int                  `json:"count"`
	Summary      map[string]int       `json:"summary"`
	Usages       []ResourceDependency `json:"usages"`
}

// Provider is the common method implemented by every service that may hold
// references to other resources. It returns the resources owned by this
// provider that reference the resource identified by (resourceType, id).
type Provider interface {
	GetResourceDependencies(ctx context.Context, resourceType, id string) ([]ResourceDependency, error)
}

// CascadeDeleter is an optional interface a Provider may implement to delete its cascade-behavior
// dependents of a target resource when the target is deleted. Implementations must be idempotent
// and return the number of dependents removed.
type CascadeDeleter interface {
	CascadeDeleteDependencies(ctx context.Context, resourceType, id string) (int, error)
}

// SuspensionDependentsLister is an optional interface a Provider may implement to list the identities it owns that
// are suspended together with a target resource, such as the personal agents of a user. The caller places and lifts
// their suspension; the provider only names them.
type SuspensionDependentsLister interface {
	SuspensionDependents(ctx context.Context, resourceType, id string) ([]string, error)
}

// UpdateValidator is an optional interface a Provider may implement to validate that its owned
// dependents remain consistent after the target resource has been updated. Called by the registry
// after the target has been persisted (typically inside the update transaction) so returning a
// non-nil ServiceError rolls back the update.
type UpdateValidator interface {
	ValidateReferenceUpdate(ctx context.Context, resourceType, id string) *tidcommon.ServiceError
}

// OUDependencyReporter is an optional interface a Provider may implement to report whether resources an organization
// unit owns depend on a target resource, such as the roles of a unit holding permissions of a resource server.
type OUDependencyReporter interface {
	HasDependenciesInOU(ctx context.Context, resourceType, id, ouID string) (bool, error)
}

// OUDependencyReleaser is an optional interface a Provider may implement to release what resources an organization
// unit owns hold of a target resource the unit can no longer use, such as the permissions of a resource server the
// unit's roles hold once the server is unshared from it. Implementations must be idempotent and return the number of
// references removed.
type OUDependencyReleaser interface {
	ReleaseDependenciesInOU(ctx context.Context, resourceType, id, ouID string) (int, error)
}

// Registry fans out dependency lookups to all registered providers.
type Registry interface {
	RegisterProvider(p Provider)
	GetDependencies(ctx context.Context, resourceType, id string) (*DependenciesResponse, error)
	CascadeDelete(ctx context.Context, resourceType, id string) (int, error)
	SuspensionDependents(ctx context.Context, resourceType, id string) ([]string, error)
	ValidateReferenceUpdate(ctx context.Context, resourceType, id string) *tidcommon.ServiceError
	HasDependenciesInOU(ctx context.Context, resourceType, id, ouID string) (bool, error)
	ReleaseDependenciesInOU(ctx context.Context, resourceType, id, ouID string) (int, error)
}

// registry is the default implementation of Registry.
type registry struct {
	providers []Provider
	logger    *log.Logger
}

// Initialize creates a dependency registry and registers the given providers.
func Initialize(providers ...Provider) Registry {
	r := newRegistry()
	for _, p := range providers {
		r.RegisterProvider(p)
	}
	return r
}

// newRegistry creates a new dependency registry.
func newRegistry() Registry {
	return &registry{
		logger: log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName)),
	}
}

// RegisterProvider adds a provider to the registry. A nil provider — e.g. a service that
// failed to initialize and was wired in regardless — is ignored so it cannot panic a later
// usage lookup.
func (r *registry) RegisterProvider(p Provider) {
	if p == nil {
		r.logger.Warn(context.Background(), "Ignoring nil usage provider registration")
		return
	}
	r.providers = append(r.providers, p)
}

// GetDependencies queries every registered provider for resources that reference
// (resourceType, id) and aggregates the results. If any provider fails, the
// response reports the result as unknown (nil TotalResults and Summary).
func (r *registry) GetDependencies(
	ctx context.Context, resourceType, id string) (*DependenciesResponse, error) {
	usages := make([]ResourceDependency, 0)
	summary := make(map[string]int)

	for _, p := range r.providers {
		providerUsages, err := p.GetResourceDependencies(ctx, resourceType, id)
		if err != nil {
			r.logger.Error(ctx, "Failed to get dependencies from provider",
				log.String("resourceType", resourceType), log.String("id", id), log.Error(err))
			return &DependenciesResponse{
				TotalResults: nil,
				Count:        0,
				Summary:      nil,
				Usages:       []ResourceDependency{},
			}, nil
		}

		usages = append(usages, providerUsages...)
		for _, u := range providerUsages {
			summary[u.ResourceType]++
		}
	}

	total := len(usages)
	return &DependenciesResponse{
		TotalResults: &total,
		Count:        total,
		Summary:      summary,
		Usages:       usages,
	}, nil
}

// CascadeDelete asks every provider that implements CascadeDeleter to remove its cascade-behavior
// dependents of (resourceType, id), returning the total number removed. It stops and returns the
// error on the first provider failure, so the caller can abort the target deletion.
func (r *registry) CascadeDelete(ctx context.Context, resourceType, id string) (int, error) {
	total := 0
	for _, p := range r.providers {
		cascader, ok := p.(CascadeDeleter)
		if !ok {
			continue
		}
		deleted, err := cascader.CascadeDeleteDependencies(ctx, resourceType, id)
		if err != nil {
			r.logger.Error(ctx, "Failed to cascade-delete dependencies from provider",
				log.String("resourceType", resourceType), log.String("id", id), log.Error(err))
			return total, err
		}
		total += deleted
	}
	return total, nil
}

// SuspensionDependents asks every provider that implements SuspensionDependentsLister for the identities suspended
// together with (resourceType, id), returning them all. It stops and returns the error on the first provider
// failure.
func (r *registry) SuspensionDependents(ctx context.Context, resourceType, id string) ([]string, error) {
	var dependents []string
	for _, p := range r.providers {
		lister, ok := p.(SuspensionDependentsLister)
		if !ok {
			continue
		}
		ids, err := lister.SuspensionDependents(ctx, resourceType, id)
		if err != nil {
			r.logger.Error(ctx, "Failed to list suspension dependents from provider",
				log.String("resourceType", resourceType), log.String("id", id), log.Error(err))
			return nil, err
		}
		dependents = append(dependents, ids...)
	}
	return dependents, nil
}

// ValidateReferenceUpdate asks every provider that implements UpdateValidator to verify that its
// owned dependents remain consistent after (resourceType, id) has been updated. It stops and
// returns the first validation error so the caller can abort the update transaction.
func (r *registry) ValidateReferenceUpdate(ctx context.Context, resourceType, id string) *tidcommon.ServiceError {
	for _, p := range r.providers {
		validator, ok := p.(UpdateValidator)
		if !ok {
			continue
		}
		if svcErr := validator.ValidateReferenceUpdate(ctx, resourceType, id); svcErr != nil {
			return svcErr
		}
	}

	return nil
}

// HasDependenciesInOU asks every provider that implements OUDependencyReporter whether resources ouID owns depend on
// (resourceType, id). It answers true on the first provider that reports a dependency, and stops and returns the error
// on the first failure.
func (r *registry) HasDependenciesInOU(ctx context.Context, resourceType, id, ouID string) (bool, error) {
	for _, p := range r.providers {
		reporter, ok := p.(OUDependencyReporter)
		if !ok {
			continue
		}
		used, err := reporter.HasDependenciesInOU(ctx, resourceType, id, ouID)
		if err != nil {
			r.logger.Error(ctx, "Failed to check the dependencies of a resource in an organization unit",
				log.String("resourceType", resourceType), log.String("id", id), log.String("ouID", ouID),
				log.Error(err))
			return false, err
		}
		if used {
			return true, nil
		}
	}
	return false, nil
}

// ReleaseDependenciesInOU asks every provider that implements OUDependencyReleaser to release what resources ouID owns
// hold of (resourceType, id), returning the total number of references removed. It stops and returns the error on the
// first provider failure, so the caller can abort the change.
func (r *registry) ReleaseDependenciesInOU(ctx context.Context, resourceType, id, ouID string) (int, error) {
	total := 0
	for _, p := range r.providers {
		releaser, ok := p.(OUDependencyReleaser)
		if !ok {
			continue
		}
		released, err := releaser.ReleaseDependenciesInOU(ctx, resourceType, id, ouID)
		if err != nil {
			r.logger.Error(ctx, "Failed to release the dependencies of a resource in an organization unit",
				log.String("resourceType", resourceType), log.String("id", id), log.String("ouID", ouID),
				log.Error(err))
			return total, err
		}
		total += released
	}
	return total, nil
}
