// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package projectsettings manages the VC settings of a project: an openid4vc_settings resource lays the blocks
// a project sets over the deployment's openid4vc server configuration section. It also serves those
// settings to the runtime as an openid4vc.ProjectSource.
package projectsettings

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/thunder-id/thunderid/internal/openid4vc"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/deployment"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/managedresource"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
	"github.com/thunder-id/thunderid/internal/system/utils"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

const loggerComponentName = "OpenID4VCSettingsService"

// projectIDQueryParam is the query parameter that lists the settings record of one project.
const projectIDQueryParam = "projectId"

// maxProjectIDLength is the length of the PROJECT_ID column. A longer project ID names no project.
const maxProjectIDLength = 36

// maxSettingsIDLength is the length of the settings record ID column, sized for a UUID.
const maxSettingsIDLength = 36

// basePath is the path the settings records are served at.
const basePath = "/openid4vc-settings"

const (
	// cacheTTL bounds how long a project's settings are served from memory. A write on this server
	// empties the cache at once; the TTL bounds how long another server of the deployment lags.
	cacheTTL = 30 * time.Second
	// maxCacheEntries bounds the cache; it is emptied when full.
	maxCacheEntries = 1024
)

// OpenID4VCSettingsServiceInterface defines the VC settings service.
type OpenID4VCSettingsServiceInterface interface {
	openid4vc.ProjectSource
	GetSettingsList(ctx context.Context, limit, offset int) (*OpenID4VCSettingsList, *tidcommon.ServiceError)
	GetSettingsListByProject(ctx context.Context, projectID string, limit, offset int) (*OpenID4VCSettingsList,
		*tidcommon.ServiceError)
	ProjectHasSettings(ctx context.Context, projectID string) (bool, *tidcommon.ServiceError)
	CreateSettings(ctx context.Context, profile CreateOpenID4VCSettingsRequestWithID) (*OpenID4VCSettings,
		*tidcommon.ServiceError)
	GetSettings(ctx context.Context, id string) (*OpenID4VCSettings, *tidcommon.ServiceError)
	UpdateSettings(ctx context.Context, id string, profile UpdateOpenID4VCSettingsRequest) (*OpenID4VCSettings,
		*tidcommon.ServiceError)
	DeleteSettings(ctx context.Context, id string) *tidcommon.ServiceError
}

// projectChecker reports whether the project a settings record names exists.
type projectChecker interface {
	ProjectExists(ctx context.Context, id string) (bool, *tidcommon.ServiceError)
}

// cachedSettings is a project's settings as the runtime last read them.
type cachedSettings struct {
	settings openid4vc.Settings
	found    bool
	expires  time.Time
}

// openID4VCSettingsService is the default implementation of OpenID4VCSettingsServiceInterface.
type openID4VCSettingsService struct {
	authzService sysauthz.SystemAuthorizationServiceInterface
	store        openID4VCSettingsStoreInterface
	// projectChecker is nil on a deployment that serves no projects, where a project ID is kept unchecked.
	projectChecker projectChecker
	logger         *log.Logger
	bus            eventbus.EventBusInterface
	// managed says which settings records a control plane deployed, which stay read only here. Nil where nothing
	// is deployed from one.
	managed managedresource.StoreInterface
	now     func() time.Time

	cacheMu sync.Mutex
	cache   map[string]cachedSettings
}

// newOpenID4VCSettingsService creates the service.
func newOpenID4VCSettingsService(store openID4VCSettingsStoreInterface, bus eventbus.EventBusInterface,
	projectChecker projectChecker, authzService sysauthz.SystemAuthorizationServiceInterface,
) *openID4VCSettingsService {
	return &openID4VCSettingsService{
		authzService:   authzService,
		store:          store,
		projectChecker: projectChecker,
		logger:         log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName)),
		bus:            bus,
		now:            time.Now,
		cache:          map[string]cachedSettings{},
	}
}

// ProjectSettings returns the VC settings a project lays over the deployment's. ok is false when the
// project has no settings record. It implements openid4vc.ProjectSource and is served from memory.
func (s *openID4VCSettingsService) ProjectSettings(
	ctx context.Context, projectID string) (openid4vc.Settings, bool, error) {
	if projectID == "" {
		return openid4vc.Settings{}, false, nil
	}
	key := cacheKey(ctx, projectID)
	now := s.now()
	s.cacheMu.Lock()
	entry, hit := s.cache[key]
	s.cacheMu.Unlock()
	if hit && now.Before(entry.expires) {
		return entry.settings, entry.found, nil
	}

	entry = cachedSettings{expires: now.Add(cacheTTL)}
	profile, err := s.store.GetSettingsByProject(ctx, projectID)
	switch {
	case errors.Is(err, errSettingsNotFound):
	case err != nil:
		return openid4vc.Settings{}, false, fmt.Errorf("read the VC settings of project %s: %w", projectID, err)
	default:
		settings, err := openid4vc.DecodeProjectSettings(profile.Settings)
		if err != nil {
			return openid4vc.Settings{}, false, fmt.Errorf("decode the VC settings %s: %w", profile.ID, err)
		}
		entry.settings, entry.found = settings, true
	}

	s.cacheMu.Lock()
	if len(s.cache) >= maxCacheEntries {
		s.cache = map[string]cachedSettings{}
	}
	s.cache[key] = entry
	s.cacheMu.Unlock()
	return entry.settings, entry.found, nil
}

// cacheKey keys a project's cached settings by the deployment the request acts for and the project.
func cacheKey(ctx context.Context, projectID string) string {
	return deployment.Resolve(ctx) + "\x00" + projectID
}

// invalidate empties the settings cache after a write. Writes are rare, so all of it goes.
func (s *openID4VCSettingsService) invalidate() {
	s.cacheMu.Lock()
	s.cache = map[string]cachedSettings{}
	s.cacheMu.Unlock()
}

// GetSettingsList returns a page of the settings records.
func (s *openID4VCSettingsService) GetSettingsList(ctx context.Context, limit, offset int) (*OpenID4VCSettingsList,
	*tidcommon.ServiceError) {
	if err := validatePaginationParams(limit, offset); err != nil {
		return nil, err
	}
	if s.projectScoped(ctx) {
		return s.listVisibleSettings(ctx, "", limit, offset)
	}

	totalCount, err := s.store.GetSettingsListCount(ctx)
	if err != nil {
		s.logger.Error(ctx, "Failed to get VC settings count", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	profiles, err := s.store.GetSettingsList(ctx, limit, offset)
	if err != nil {
		s.logger.Error(ctx, "Failed to list VC settings", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	s.markDeployed(ctx, profiles)

	return &OpenID4VCSettingsList{
		TotalResults:      totalCount,
		OpenID4VCSettings: profiles,
		StartIndex:        offset + 1,
		Count:             len(profiles),
		Links:             buildPaginationLinks(limit, offset, totalCount, ""),
	}, nil
}

// GetSettingsListByProject returns the settings record of a project, as a list of at most one.
func (s *openID4VCSettingsService) GetSettingsListByProject(ctx context.Context, projectID string, limit, offset int) (
	*OpenID4VCSettingsList, *tidcommon.ServiceError) {
	if err := validatePaginationParams(limit, offset); err != nil {
		return nil, err
	}

	extraQuery := "&" + projectIDQueryParam + "=" + url.QueryEscape(projectID)
	profiles := []OpenID4VCSettings{}
	// A project the caller's organization unit is not in is listed as one with no settings record.
	if projectID != "" && s.mayAccessProject(ctx, projectID) {
		profile, err := s.store.GetSettingsByProject(ctx, projectID)
		switch {
		case errors.Is(err, errSettingsNotFound):
		case err != nil:
			s.logger.Error(ctx, "Failed to read the VC settings of a project", log.String("projectID", projectID),
				log.Error(err))
			return nil, &tidcommon.InternalServerError
		default:
			profiles = append(profiles, profile)
		}
	}
	total := len(profiles)
	if offset >= total {
		profiles = []OpenID4VCSettings{}
	}
	s.markDeployed(ctx, profiles)

	return &OpenID4VCSettingsList{
		TotalResults:      total,
		OpenID4VCSettings: profiles,
		StartIndex:        offset + 1,
		Count:             len(profiles),
		Links:             buildPaginationLinks(limit, offset, total, extraQuery),
	}, nil
}

// markDeployed flags the listed settings records a control plane deployed as read only.
func (s *openID4VCSettingsService) markDeployed(ctx context.Context, profiles []OpenID4VCSettings) {
	if err := managedresource.MarkDeployed(ctx, s.managed, profiles,
		func(p *OpenID4VCSettings) string { return p.ID }, func(p *OpenID4VCSettings) { p.IsReadOnly = true },
		managedresource.TypeOpenID4VCSettings); err != nil {
		// Every write to such a settings record is refused whatever the list says, so it is served without the flag.
		s.logger.Error(ctx, "Failed to read which VC settings a control plane deployed", log.Error(err))
	}
}

// ProjectHasSettings reports whether the project has a settings record.
func (s *openID4VCSettingsService) ProjectHasSettings(ctx context.Context, projectID string) (bool,
	*tidcommon.ServiceError) {
	_, err := s.store.GetSettingsByProject(ctx, projectID)
	if errors.Is(err, errSettingsNotFound) {
		return false, nil
	}
	if err != nil {
		s.logger.Error(ctx, "Failed to read the VC settings of a project", log.String("projectID", projectID),
			log.Error(err))
		return false, &tidcommon.InternalServerError
	}
	return true, nil
}

// CreateSettings creates a settings record.
func (s *openID4VCSettingsService) CreateSettings(ctx context.Context, profile CreateOpenID4VCSettingsRequestWithID) (
	*OpenID4VCSettings, *tidcommon.ServiceError) {
	created, svcErr := s.createSettings(ctx, profile)
	var id string
	if svcErr == nil {
		id = created.ID
	}
	s.publishEvent(ctx, audit.EventOpenID4VCSettingsCreate, audit.ActionCreate, id, svcErr)
	return created, svcErr
}

// createSettings creates a settings record without publishing its audit event.
func (s *openID4VCSettingsService) createSettings(ctx context.Context, req CreateOpenID4VCSettingsRequestWithID) (
	*OpenID4VCSettings, *tidcommon.ServiceError) {
	if svcErr := s.checkWriteAccess(ctx, security.ActionCreateOpenID4VCSettings); svcErr != nil {
		return nil, svcErr
	}
	if isDeclarativeModeEnabled() {
		return nil, &ErrorCannotModifyDeclarativeResource
	}
	if req.ProjectID == "" {
		return nil, &ErrorProjectRequired
	}
	if svcErr := s.validateProject(ctx, req.ProjectID); svcErr != nil {
		return nil, svcErr
	}
	if !s.mayAccessProject(ctx, req.ProjectID) {
		return nil, &tidcommon.ErrorUnauthorized
	}
	settings, svcErr := normalizeSettings(ctx, req.Settings)
	if svcErr != nil {
		return nil, svcErr
	}

	if len(req.ID) > maxSettingsIDLength {
		// The ID column holds a UUID; a longer ID from an import would fail on some databases.
		return nil, &ErrorInvalidID
	}
	if req.ID != "" {
		exists, err := s.store.IsSettingsExist(ctx, req.ID)
		if err != nil {
			s.logger.Error(ctx, "Failed to check VC settings existence", log.Error(err))
			return nil, &tidcommon.InternalServerError
		}
		if exists {
			return nil, &ErrorAlreadyExists
		}
	}
	if has, svcErr := s.ProjectHasSettings(ctx, req.ProjectID); svcErr != nil {
		return nil, svcErr
	} else if has {
		return nil, &ErrorProjectHasSettings
	}

	id := req.ID
	if id == "" {
		var err error
		if id, err = utils.GenerateUUIDv7(); err != nil {
			s.logger.Error(ctx, "Failed to generate UUID", log.Error(err))
			return nil, &tidcommon.InternalServerError
		}
	}

	profile := OpenID4VCSettings{ID: id, ProjectID: req.ProjectID, Settings: settings}
	if err := s.store.CreateSettings(ctx, profile); err != nil {
		s.logger.Error(ctx, "Failed to create VC settings", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	s.invalidate()

	s.logger.Debug(ctx, "Created VC settings", log.String("id", id))
	return s.readBack(ctx, profile), nil
}

// readBack returns a settings record as the store now holds it, with the timestamps the store set, or the
// settings record as written when it cannot be read.
func (s *openID4VCSettingsService) readBack(ctx context.Context, written OpenID4VCSettings) *OpenID4VCSettings {
	stored, err := s.store.GetSettings(ctx, written.ID)
	if err != nil {
		return &written
	}
	stored.IsReadOnly = false
	return &stored
}

// GetSettings returns a settings record by ID.
func (s *openID4VCSettingsService) GetSettings(
	ctx context.Context, id string) (*OpenID4VCSettings, *tidcommon.ServiceError) {
	if id == "" {
		return nil, &ErrorInvalidID
	}
	profile, err := s.store.GetSettings(ctx, id)
	if err != nil {
		if errors.Is(err, errSettingsNotFound) {
			return nil, &ErrorNotFound
		}
		s.logger.Error(ctx, "Failed to retrieve VC settings", log.String("id", id), log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	if !s.mayAccessProject(ctx, profile.ProjectID) {
		return nil, &ErrorNotFound
	}
	if !profile.IsReadOnly {
		deployed, err := managedresource.IsDeployed(ctx, s.managed, id, managedresource.TypeOpenID4VCSettings)
		if err != nil {
			// Every write to such a settings record is refused whatever the read says, so it is served without
			// the flag.
			//
			s.logger.Error(ctx, "Failed to read whether a control plane deployed the VC settings",
				log.String("id", id), log.Error(err))
		}
		profile.IsReadOnly = deployed
	}
	return &profile, nil
}

// refuseManaged refuses a change to a settings record a control plane deployed, unless the change is the
// managed import's.
func (s *openID4VCSettingsService) refuseManaged(ctx context.Context, id string) *tidcommon.ServiceError {
	managed, err := managedresource.IsReadOnly(ctx, s.managed, id, managedresource.TypeOpenID4VCSettings)
	if err != nil {
		s.logger.Error(ctx, "Failed to read whether a control plane deployed the VC settings",
			log.String("id", id), log.Error(err))
		return &tidcommon.InternalServerError
	}
	if managed {
		return &ErrorManagedSettings
	}
	return nil
}

// UpdateSettings replaces the settings of a settings record.
func (s *openID4VCSettingsService) UpdateSettings(ctx context.Context, id string, req UpdateOpenID4VCSettingsRequest) (
	*OpenID4VCSettings, *tidcommon.ServiceError) {
	updated, svcErr := s.updateSettings(ctx, id, req)
	s.publishEvent(ctx, audit.EventOpenID4VCSettingsUpdate, audit.ActionUpdate, id, svcErr)
	return updated, svcErr
}

// updateSettings replaces the settings of a settings record without publishing its audit event.
func (s *openID4VCSettingsService) updateSettings(ctx context.Context, id string, req UpdateOpenID4VCSettingsRequest) (
	*OpenID4VCSettings, *tidcommon.ServiceError) {
	if svcErr := s.checkWriteAccess(ctx, security.ActionUpdateOpenID4VCSettings); svcErr != nil {
		return nil, svcErr
	}
	if id == "" {
		return nil, &ErrorInvalidID
	}
	if s.store.IsSettingsDeclarative(ctx, id) {
		return nil, &ErrorCannotModifyDeclarativeResource
	}
	if svcErr := s.refuseManaged(ctx, id); svcErr != nil {
		return nil, svcErr
	}

	existing, err := s.store.GetSettings(ctx, id)
	if err != nil {
		if errors.Is(err, errSettingsNotFound) {
			return nil, &ErrorNotFound
		}
		s.logger.Error(ctx, "Failed to retrieve VC settings", log.String("id", id), log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	if !s.mayAccessProject(ctx, existing.ProjectID) {
		return nil, &ErrorNotFound
	}
	if req.ProjectID != "" && req.ProjectID != existing.ProjectID {
		return nil, &ErrorProjectImmutable
	}
	settings, svcErr := normalizeSettings(ctx, req.Settings)
	if svcErr != nil {
		return nil, svcErr
	}

	if err := s.store.UpdateSettings(ctx, id, settings); err != nil {
		s.logger.Error(ctx, "Failed to update VC settings", log.String("id", id), log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	s.invalidate()

	return s.readBack(ctx, OpenID4VCSettings{
		ID:        id,
		ProjectID: existing.ProjectID,
		Settings:  settings,
		CreatedAt: existing.CreatedAt,
	}), nil
}

// DeleteSettings deletes a settings record. Deleting one that does not exist succeeds.
func (s *openID4VCSettingsService) DeleteSettings(ctx context.Context, id string) *tidcommon.ServiceError {
	svcErr := s.deleteSettings(ctx, id)
	// A delete that found nothing to remove succeeds without an event.
	if svcErr == errNotFoundNoop {
		return nil
	}
	s.publishEvent(ctx, audit.EventOpenID4VCSettingsDelete, audit.ActionDelete, id, svcErr)
	return svcErr
}

// deleteSettings deletes a settings record without publishing its audit event.
func (s *openID4VCSettingsService) deleteSettings(ctx context.Context, id string) *tidcommon.ServiceError {
	if svcErr := s.checkWriteAccess(ctx, security.ActionDeleteOpenID4VCSettings); svcErr != nil {
		return svcErr
	}
	if id == "" {
		return &ErrorInvalidID
	}
	if s.store.IsSettingsDeclarative(ctx, id) {
		return &ErrorCannotModifyDeclarativeResource
	}
	if svcErr := s.refuseManaged(ctx, id); svcErr != nil {
		return svcErr
	}
	existing, err := s.store.GetSettings(ctx, id)
	if errors.Is(err, errSettingsNotFound) {
		return errNotFoundNoop
	}
	if err != nil {
		s.logger.Error(ctx, "Failed to retrieve VC settings", log.String("id", id), log.Error(err))
		return &tidcommon.InternalServerError
	}
	if !s.mayAccessProject(ctx, existing.ProjectID) {
		// As for one that does not exist, so the caller learns nothing of another project's settings record.
		return errNotFoundNoop
	}
	if err := s.store.DeleteSettings(ctx, id); err != nil {
		s.logger.Error(ctx, "Failed to delete VC settings", log.String("id", id), log.Error(err))
		return &tidcommon.InternalServerError
	}
	s.invalidate()
	return nil
}

// publishEvent publishes the audit event of an attempt on the settings record with id. Only the ID is recorded,
// never the settings.
func (s *openID4VCSettingsService) publishEvent(ctx context.Context, name string, action audit.Action, id string,
	svcErr *tidcommon.ServiceError) {
	target := audit.Ref{Type: audit.TargetTypeOpenID4VCSettings, ID: id}
	eventbus.TryPublish(ctx, s.bus, eventbus.NewEvent(ctx, name).With(audit.ChangePayload(ctx, target, action, svcErr)))
}

// validateProject checks that the project a settings record names exists. A deployment that serves no projects,
// such as a Data Plane, keeps the project ID as given.
func (s *openID4VCSettingsService) validateProject(ctx context.Context, projectID string) *tidcommon.ServiceError {
	if utf8.RuneCountInString(projectID) > maxProjectIDLength {
		return &ErrorInvalidProject
	}
	if s.projectChecker == nil {
		return nil
	}
	exists, svcErr := s.projectChecker.ProjectExists(ctx, projectID)
	if svcErr != nil {
		return &tidcommon.InternalServerError
	}
	if !exists {
		return &ErrorInvalidProject
	}
	return nil
}

// projectScoped reports whether the caller's reach is limited to the projects its organization unit is in.
// The system permission and the management API key, which a control plane deploys with, reach every project.
func (s *openID4VCSettingsService) projectScoped(ctx context.Context) bool {
	return !security.IsManagementAPIKey(ctx) && !security.HasSystemPermission(security.GetPermissions(ctx))
}

// mayAccessProject reports whether the caller may use the VC settings of a project: a caller bounded to an
// organization unit reaches the project that unit is in, and the system organization unit's callers reach
// every project. Where membership cannot be decided, access is refused.
func (s *openID4VCSettingsService) mayAccessProject(ctx context.Context, projectID string) bool {
	if !s.projectScoped(ctx) {
		return true
	}
	inProject, err := openid4vc.OUInProject(ctx, security.GetOUID(ctx), projectID)
	if err != nil {
		s.logger.Error(ctx, "Failed to check the caller's organization unit against a project",
			log.String("projectID", projectID), log.Error(err))
		return false
	}
	return inProject
}

// listVisibleSettings returns a page of the settings records of the projects the caller reaches. Settings records
// are few, one
// per project, so they are read whole and filtered before the page is cut.
func (s *openID4VCSettingsService) listVisibleSettings(ctx context.Context, extraQuery string, limit, offset int) (
	*OpenID4VCSettingsList, *tidcommon.ServiceError) {
	visible := []OpenID4VCSettings{}
	for start := 0; ; start += serverconst.MaxPageSize {
		page, err := s.store.GetSettingsList(ctx, serverconst.MaxPageSize, start)
		if err != nil {
			s.logger.Error(ctx, "Failed to list VC settings", log.Error(err))
			return nil, &tidcommon.InternalServerError
		}
		for _, profile := range page {
			if s.mayAccessProject(ctx, profile.ProjectID) {
				visible = append(visible, profile)
			}
		}
		if len(page) < serverconst.MaxPageSize {
			break
		}
	}
	total := len(visible)
	if offset >= total {
		visible = []OpenID4VCSettings{}
	} else {
		visible = visible[offset:min(offset+limit, total)]
	}
	s.markDeployed(ctx, visible)

	return &OpenID4VCSettingsList{
		TotalResults:      total,
		OpenID4VCSettings: visible,
		StartIndex:        offset + 1,
		Count:             len(visible),
		Links:             buildPaginationLinks(limit, offset, total, extraQuery),
	}, nil
}

// checkWriteAccess refuses a caller who may not write VC settings.
func (s *openID4VCSettingsService) checkWriteAccess(
	ctx context.Context, action security.Action) *tidcommon.ServiceError {
	allowed, svcErr := s.authzService.IsActionAllowed(ctx, action,
		&sysauthz.ActionContext{ResourceType: security.ResourceTypeOpenID4VCSettings})
	if svcErr != nil {
		return &tidcommon.InternalServerError
	}
	if !allowed {
		return &tidcommon.ErrorUnauthorized
	}
	return nil
}

// normalizeSettings checks a settings record's settings and returns them compacted. They must be a JSON object,
// with no unknown field, that validates as the deployment's openid4vc section does; statusList is refused.
func normalizeSettings(ctx context.Context, raw json.RawMessage) (json.RawMessage, *tidcommon.ServiceError) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, &ErrorMissingSettings
	}
	if trimmed[0] != '{' || !json.Valid(trimmed) {
		return nil, &ErrorMissingSettings
	}
	settings, err := openid4vc.DecodeProjectSettings(trimmed)
	if err != nil {
		return nil, invalidSettings(err)
	}
	if err := openid4vc.ValidateProjectSettings(ctx, settings); err != nil {
		return nil, invalidSettings(err)
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, trimmed); err != nil {
		return nil, invalidSettings(err)
	}
	return compact.Bytes(), nil
}

// invalidSettings is ErrorInvalidSettings described by the reason the settings were refused.
func invalidSettings(err error) *tidcommon.ServiceError {
	return tidcommon.CustomServiceError(ErrorInvalidSettings, tidcommon.I18nMessage{
		Key:          "openid4vcsettings.error.invalid_settings_description",
		DefaultValue: err.Error(),
	})
}

// validatePaginationParams validates limit and offset.
func validatePaginationParams(limit, offset int) *tidcommon.ServiceError {
	if limit < 1 || limit > serverconst.MaxPageSize {
		return tidcommon.CustomServiceError(ErrorInvalidLimitValue, tidcommon.I18nMessage{
			Key:          "error.openid4vcsettingsservice.invalid_limit_value_description",
			DefaultValue: "Limit must be between 1 and {{param(max)}}",
			Params:       map[string]string{"max": strconv.Itoa(serverconst.MaxPageSize)},
		})
	}
	if offset < 0 {
		return &ErrorInvalidOffsetValue
	}
	return nil
}

// buildPaginationLinks builds the pagination links of a page. extraQuery is appended to each link.
func buildPaginationLinks(limit, offset, totalCount int, extraQuery string) []Link {
	links := make([]Link, 0)
	if offset > 0 {
		links = append(links, Link{
			Href: fmt.Sprintf("%s?limit=%d&offset=%d%s", basePath, limit, max(offset-limit, 0), extraQuery),
			Rel:  "previous",
		})
	}
	if offset+limit < totalCount {
		links = append(links, Link{
			Href: fmt.Sprintf("%s?limit=%d&offset=%d%s", basePath, limit, offset+limit, extraQuery),
			Rel:  "next",
		})
	}
	return links
}
