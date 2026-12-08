// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/thunder-id/thunderid/internal/serverconfig"
	"github.com/thunder-id/thunderid/internal/system/cmodels"
	"github.com/thunder-id/thunderid/internal/system/config"
	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
	"github.com/thunder-id/thunderid/internal/system/export"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/security"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// maxOriginLength is the longest label an apply may give for where its version came from, since each
// entry of a master it writes records it.
const maxOriginLength = 255

// latestVersion names the newest captured version.
const latestVersion = "latest"

// minHashPrefix is the fewest characters of a version's hash that name it, as many as are shown.
const minHashPrefix = 7

// hashPrefix is what a version's hash, or a prefix of it, looks like.
var hashPrefix = regexp.MustCompile(`^[0-9a-f]{` + strconv.Itoa(minHashPrefix) + `,64}$`)

// currentVersion names the configuration as it stands, read but not captured. Only a read of one
// version takes it: an apply, a revert and a diff need a version that was kept.
const currentVersion = "current"

// VersionServiceInterface captures this deployment's configuration as versions and applies them to
// the gateways it administers.
type VersionServiceInterface interface {
	// Capture records the configuration as it is now as a new version.
	Capture(ctx context.Context, req CaptureRequest) (*Version, *tidcommon.ServiceError)
	ListVersions(ctx context.Context) ([]Version, *tidcommon.ServiceError)
	GetVersion(ctx context.Context, ref string) (*Version, *tidcommon.ServiceError)
	// GetApplied reports what a gateway holds. A gateway nothing was applied to holds no version.
	GetApplied(ctx context.Context, gatewayID string) (*AppliedVersion, *tidcommon.ServiceError)
	// Diff reports how a version differs from what a gateway holds, without changing anything. With a
	// project, each change is placed in that project's sections.
	Diff(ctx context.Context, gatewayID, ref, projectID string) (*Diff, *tidcommon.ServiceError)
	// Preview reports what an apply or a revert would do, as its dry run would, without asking the
	// gateway's import: the diff marked as the apply would send it, the values the gateway's store lacks
	// or set since the last apply, and the removals it sends.
	Preview(ctx context.Context, gatewayID string, req PreviewRequest) (*Diff, *tidcommon.ServiceError)
	// ProjectStatus reports where a project stands on a gateway: the versions its own resources were
	// deployed from, and what a deploy scoped to it would change, against what a promotion from the
	// source gateway would send, or against a version when no source is given.
	ProjectStatus(ctx context.Context, gatewayID, projectID, sourceGatewayID, ref string) (*ProjectStatus,
		*tidcommon.ServiceError)
	// Apply writes a version to a gateway: what the version adds or changes, and the removal of what
	// the gateway holds that the version no longer has.
	Apply(ctx context.Context, gatewayID string, req ApplyRequest) (*ApplyResult, *tidcommon.ServiceError)
	// Promote applies the version one gateway runs to another, as a console promotes one stage to the
	// next.
	Promote(ctx context.Context, req PromoteRequest) (*ApplyResult, *tidcommon.ServiceError)
	// Revert returns a gateway to the version it held before the one it holds now.
	Revert(ctx context.Context, gatewayID string, req RevertRequest) (*ApplyResult, *tidcommon.ServiceError)
	// Forget drops what a removed gateway held, so a gateway registered later under the same id does
	// not inherit it.
	Forget(ctx context.Context, gatewayID string)
	// SetProjectAutoSync changes one project's auto sync entry in the gateway section, and
	// DeleteProjectAutoSync removes it, each without losing another project's entry written at the same
	// moment.
	SetProjectAutoSync(ctx context.Context, projectID string, req ProjectAutoSyncRequest) (*ProjectSyncSetting,
		*tidcommon.ServiceError)
	DeleteProjectAutoSync(ctx context.Context, projectID string) *tidcommon.ServiceError
	// GetMaster reports what a gateway holds, resource by resource, as the gateway last accepted each.
	GetMaster(ctx context.Context, gatewayID string) (*Master, *tidcommon.ServiceError)
	// ListMasters reports a gateway's masters, newest first, without their entries.
	ListMasters(ctx context.Context, gatewayID string) ([]Master, *tidcommon.ServiceError)
	// GetResourceHistory reports one resource's entry across a gateway's masters, newest first.
	GetResourceHistory(ctx context.Context, gatewayID, key string) (*ResourceHistory, *tidcommon.ServiceError)
}

// configurationReader reads the configuration a version captures, as an export writes it. It is not an
// export request, so it records no export.
type configurationReader interface {
	ReadResources(ctx context.Context, request *export.ExportRequest) (*export.ExportResponse,
		*tidcommon.ServiceError)
}

type versionService struct {
	gateways storeInterface
	versions versionStoreInterface
	exporter configurationReader
	client   gatewayClientInterface
	// secretFields names, by resource type, the fields a secret reference may stand in.
	secretFields map[string][]string
	names        actorNamer
	// projects reads the projects a deploy can be scoped to.
	projects ProjectDirectory
	// autoApply makes a capture of the current version apply it to the first gateway.
	autoApply autoApplySetting
	// pipeline is the stages a version moves through.
	pipeline pipeline
	// syncRuns is each project's last auto sync.
	syncRuns *syncRuns
	// syncSettings writes each project's entry of the gateway section; a plane without one keeps none.
	syncSettings serverconfig.ServerConfigService
	// unusedValues removes from a gateway's store, after an apply, the values nothing refers to any more.
	unusedValues unusedValueSweeperInterface
	// plans keeps the bundles a plan reads and the diffs it works out.
	plans  planCacheInterface
	bus    eventbus.EventBusInterface
	logger *log.Logger
}

func newVersionService(gateways storeInterface, versions versionStoreInterface,
	exporter configurationReader, client gatewayClientInterface,
	secretFields map[string][]string, names actorNamer, p pipeline,
	bus eventbus.EventBusInterface) *versionService {
	return &versionService{
		gateways:     gateways,
		versions:     versions,
		exporter:     exporter,
		client:       client,
		secretFields: secretFields,
		names:        names,
		pipeline:     p,
		projects:     noProjects{},
		syncRuns:     &syncRuns{runs: map[string]AutoSyncRun{}},
		unusedValues: noUnusedValueSweep{},
		plans:        newPlanCache(),
		bus:          bus,
		logger:       log.GetLogger().With(log.String(log.LoggerKeyComponentName, "GatewayVersionService")),
	}
}

// maxVersions is how many versions this deployment keeps.
func maxVersions() int {
	if !config.IsServerRuntimeInitialized() {
		return 1
	}
	return config.GetServerRuntime().Config.Gateway.MaxVersionCount()
}

// configurationExport asks for every resource type, users and groups included, so a gateway a
// version is applied to holds the same accounts as the deployment it was captured from. A user's
// credentials are exported as references, which the gateway fills in from its own store.
func configurationExport() *export.ExportRequest {
	all := []string{"*"}
	return &export.ExportRequest{
		Agents: all, Applications: all, Connections: all, UserTypes: all, AgentTypes: all,
		Users: all, Groups: all,
		OrganizationUnits: all, ResourceServers: all, Roles: all, Flows: all, Translations: all,
		Layouts: all, Themes: all, ServerConfigs: all, CredentialConfigurations: all,
		PresentationDefinitions: all, AuthorizationDetailTypes: all, NotificationTemplates: all,
		Options: &export.ExportOptions{IncludeDependencies: true, Format: "yaml"},
	}
}

// exportConfiguration exports the whole configuration of the deployment. It is read as the runtime, so
// a version never depends on what the caller may read, as with the capture after each change.
func (s *versionService) exportConfiguration(ctx context.Context) (*export.ExportResponse,
	*tidcommon.ServiceError) {
	return s.exporter.ReadResources(security.WithRuntimeContext(ctx), configurationExport())
}

// Capture captures the configuration as a version and answers with it, its user named.
func (s *versionService) Capture(ctx context.Context, req CaptureRequest) (*Version, *tidcommon.ServiceError) {
	version, svcErr := s.capture(ctx, req)
	s.publishCaptureEvent(ctx, version, svcErr)
	return s.named(ctx, version), svcErr
}

// capture captures the configuration as a version. Its user is left unnamed: the capture after each
// change discards the answer, so a name read for it would be an issuer call for nothing. That capture
// calls this directly and publishes no event of its own; Capture, the caller's own request, does.
func (s *versionService) capture(ctx context.Context, req CaptureRequest) (*Version, *tidcommon.ServiceError) {
	exported, svcErr := s.exportConfiguration(ctx)
	if svcErr != nil {
		return nil, svcErr
	}
	// A resource the export could not write, such as a user whose type is gone, is left out of the
	// version as the export leaves it out of its own answer, and is named in the capture's answer so
	// the administrator sees what the version is missing.
	var skipped []declarativeresource.ExportError
	if exported.Summary != nil {
		skipped = exported.Summary.Errors
	}
	for _, failed := range skipped {
		s.logger.Warn(ctx, "A resource the export could not write is left out of the version",
			log.String("resourceType", failed.ResourceType), log.MaskedString("resourceID", failed.ResourceID),
			log.String("error", failed.Error))
	}

	documents := documentsOf(exported)

	sealed := ""
	if exported.EnvFile != nil {
		variables := parseEnvFile(exported.EnvFile.Content)
		if len(variables) > 0 {
			var err *tidcommon.ServiceError
			if sealed, err = s.seal(ctx, variables); err != nil {
				return nil, err
			}
		}
	}

	content := joinBundle(documents)
	// A secret standing where no credential is kept would be refused by every gateway the version is
	// applied to, so the configuration is refused here, where the field can still be put right.
	if misplaced := misplacedSecretsIn(content, s.secretFields); len(misplaced) > 0 {
		s.logger.Warn(ctx, "The configuration refers to a secret from a field that holds no credential",
			log.String("resourceType", misplaced[0].ResourceType), log.String("field", misplaced[0].Field),
			log.Int("misplaced", len(misplaced)))
		return nil, misplacedSecretError(misplaced)
	}
	hash := versionHash(content)
	if kept, svcErr := s.latestWithHash(ctx, hash); svcErr != nil || kept != nil {
		return kept, svcErr
	}

	captured := Version{Hash: hash, Name: strings.TrimSpace(req.Name), Note: strings.TrimSpace(req.Note),
		Resources: content, variables: sealed, Current: req.Current, CreatedBy: actorOf(ctx)}
	if req.Current {
		// The current version is kept up to date in place until a gateway holds it, so a console that
		// captures on every change leaves one version for them rather than one each.
		replaced, err := s.versions.ReplaceCurrent(ctx, captured)
		if err != nil {
			// A capture of the same configuration at the same moment can be refused; it answers with
			// the version the other kept.
			if kept, svcErr := s.latestWithHash(ctx, hash); svcErr == nil && kept != nil {
				return kept, nil
			}
			s.logger.Error(ctx, "Failed to replace the current version", log.Error(err))
			return nil, &tidcommon.InternalServerError
		}
		if replaced != nil {
			s.logger.Info(ctx, "Replaced the current configuration version", log.String("version", replaced.Hash),
				log.Int("skipped", len(skipped)))
			replaced.Skipped = skipped
			return replaced, nil
		}
	}

	version, err := s.versions.Add(ctx, captured)
	if err != nil {
		// Two captures at once collide on the number they take; when they captured the same
		// configuration, the one refused answers with the version the other kept.
		if kept, svcErr := s.latestWithHash(ctx, hash); svcErr == nil && kept != nil {
			return kept, nil
		}
		s.logger.Error(ctx, "Failed to capture a version", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	if err := s.versions.Prune(ctx, version.Seq-maxVersions()); err != nil {
		// The version is captured; an older one surviving a little longer is not worth failing for.
		s.logger.Warn(ctx, "Failed to remove old versions", log.Error(err))
	}
	s.logger.Info(ctx, "Captured a configuration version", log.String("version", version.Hash),
		log.Int("skipped", len(skipped)))
	version.Skipped = skipped
	return version, nil
}

// publishCaptureEvent publishes the audit event of an attempt to capture the configuration as a version,
// named by its hash. A capture that matched a version already held created nothing and is not recorded.
// Nothing of the configuration is recorded.
func (s *versionService) publishCaptureEvent(ctx context.Context, version *Version,
	svcErr *tidcommon.ServiceError) {
	target := audit.Ref{Type: audit.TargetTypeConfigurationVersion}
	if svcErr == nil {
		if version.Unchanged {
			return
		}
		target.ID = version.Hash
	}
	eventbus.TryPublish(ctx, s.bus, eventbus.NewEvent(ctx, audit.EventConfigurationVersionCreate).With(
		audit.ChangePayload(ctx, target, audit.ActionCreate, svcErr)))
}

// named puts the name to the user a version records, through the trusted issuer's user lookup, and
// leaves the user out when no name is known.
func (s *versionService) named(ctx context.Context, version *Version) *Version {
	if version != nil {
		s.names.fill(ctx, version.CreatedBy)
		version.CreatedBy = shown(version.CreatedBy)
	}
	return version
}

// versionHash names a version by the configuration it captured, so the same configuration is always
// the same version.
func versionHash(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// latestWithHash reads the latest version, marked unchanged, when it holds the configuration a hash
// names, or nil when it does not. An older version holding it does not count: a configuration that
// went back to what an older version holds, as when a change is undone, is a new version, the latest,
// so applying the latest version undoes the change on a gateway too.
func (s *versionService) latestWithHash(ctx context.Context, hash string) (*Version, *tidcommon.ServiceError) {
	latest, err := s.versions.Latest(ctx)
	if err != nil {
		s.logger.Error(ctx, "Failed to read the latest version", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	if latest == 0 {
		return nil, nil
	}
	version, svcErr := s.bySeq(ctx, latest)
	if svcErr != nil {
		return nil, svcErr
	}
	if version.Hash != hash {
		return nil, nil
	}
	version.Unchanged = true
	return version, nil
}

func (s *versionService) ListVersions(ctx context.Context) ([]Version, *tidcommon.ServiceError) {
	versions, err := s.versions.List(ctx)
	if err != nil {
		s.logger.Error(ctx, "Failed to list the versions", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	// Only the newest version can be the current one; an older one captured as current was kept once
	// a gateway held it, and is a version like any other now.
	for i := 1; i < len(versions); i++ {
		versions[i].Current = false
	}
	actors := make([]*Actor, 0, len(versions))
	for i := range versions {
		actors = append(actors, versions[i].CreatedBy)
	}
	s.names.fill(ctx, actors...)
	for i := range versions {
		versions[i].CreatedBy = shown(versions[i].CreatedBy)
	}
	return versions, nil
}

func (s *versionService) GetVersion(ctx context.Context, ref string) (*Version, *tidcommon.ServiceError) {
	if strings.TrimSpace(ref) == currentVersion {
		return s.current(ctx)
	}
	version, svcErr := s.resolve(ctx, ref)
	if svcErr != nil {
		return nil, svcErr
	}
	read := *version
	read.References = s.plans.bundle(version.Resources).referencesOf()
	return s.named(ctx, &read), nil
}

// current reads the configuration as it stands, the way a capture reads it, without keeping it. Its
// references say what each value is for as soon as a resource is written, before any capture, and its
// hash is the one a capture would give it.
func (s *versionService) current(ctx context.Context) (*Version, *tidcommon.ServiceError) {
	exported, svcErr := s.exportConfiguration(ctx)
	if svcErr != nil {
		return nil, svcErr
	}
	content := joinBundle(documentsOf(exported))
	version := &Version{Hash: versionHash(content), CreatedAt: time.Now().UTC(), Resources: content,
		References: referencesOf(content)}
	if exported.Summary != nil {
		version.Skipped = exported.Summary.Errors
	}
	return version, nil
}

// documentsOf returns each file an export wrote as one document.
func documentsOf(exported *export.ExportResponse) []string {
	documents := make([]string, 0, len(exported.Files))
	for _, file := range exported.Files {
		documents = append(documents, strings.TrimSpace(file.Content))
	}
	return documents
}

// resolve reads the version a reference names: its hash, a prefix of at least minHashPrefix of its
// characters, or "latest" when empty.
func (s *versionService) resolve(ctx context.Context, ref string) (*Version, *tidcommon.ServiceError) {
	ref = strings.ToLower(strings.TrimSpace(ref))
	if ref == "" || ref == latestVersion {
		latest, err := s.versions.Latest(ctx)
		if err != nil {
			s.logger.Error(ctx, "Failed to read the latest version", log.Error(err))
			return nil, &tidcommon.InternalServerError
		}
		if latest == 0 {
			return nil, &ErrorNoVersions
		}
		return s.bySeq(ctx, latest)
	}
	if !hashPrefix.MatchString(ref) {
		return nil, &ErrorInvalidVersion
	}
	found, err := s.versions.Find(ctx, ref)
	if err != nil {
		s.logger.Error(ctx, "Failed to find the version", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	switch len(found) {
	case 0:
		return nil, &ErrorVersionNotFound
	case 1:
		return s.bySeq(ctx, found[0])
	default:
		return nil, &ErrorAmbiguousVersion
	}
}

// bySeq reads the version at a place in the deployment's order.
func (s *versionService) bySeq(ctx context.Context, seq int) (*Version, *tidcommon.ServiceError) {
	version, err := s.versions.Get(ctx, seq)
	if err != nil {
		s.logger.Error(ctx, "Failed to read the version", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	if version == nil {
		return nil, &ErrorVersionNotFound
	}
	return version, nil
}

func (s *versionService) GetApplied(ctx context.Context,
	gatewayID string) (*AppliedVersion, *tidcommon.ServiceError) {
	if _, svcErr := s.gateway(ctx, gatewayID); svcErr != nil {
		return nil, svcErr
	}
	applied, err := s.versions.GetApplied(ctx, gatewayID)
	if err != nil {
		s.logger.Error(ctx, "Failed to read what the gateway holds", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	if applied == nil {
		return &AppliedVersion{GatewayID: gatewayID}, nil
	}
	s.names.fill(ctx, applied.AppliedBy)
	applied.AppliedBy = shown(applied.AppliedBy)
	return applied, nil
}

func (s *versionService) Diff(ctx context.Context, gatewayID, ref, projectID string) (*Diff,
	*tidcommon.ServiceError) {
	if _, svcErr := s.gateway(ctx, gatewayID); svcErr != nil {
		return nil, svcErr
	}
	target, svcErr := s.resolve(ctx, ref)
	if svcErr != nil {
		return nil, svcErr
	}
	_, diff, master, svcErr := s.plan(ctx, gatewayID, target)
	if svcErr != nil {
		return nil, svcErr
	}
	held, svcErr := s.heldBack(ctx, gatewayID, nil)
	if svcErr != nil {
		return nil, svcErr
	}
	if _, svcErr := holdBack(diff, nil, nil, held); svcErr != nil {
		return nil, svcErr
	}
	if projectID != "" {
		if _, svcErr := s.scope(ctx, projectID, diff, target, master); svcErr != nil {
			return nil, svcErr
		}
	}
	return diff, nil
}

// Apply applies a version to a gateway.
func (s *versionService) Apply(ctx context.Context, gatewayID string,
	req ApplyRequest) (*ApplyResult, *tidcommon.ServiceError) {
	result, svcErr := s.apply(ctx, gatewayID, req)
	s.publishGatewayEvent(ctx, audit.EventGatewayApply, audit.ActionApply, gatewayID, req.DryRun, svcErr)
	return result, svcErr
}

// apply applies a version to a gateway without publishing its audit event.
func (s *versionService) apply(ctx context.Context, gatewayID string,
	req ApplyRequest) (*ApplyResult, *tidcommon.ServiceError) {
	gw, svcErr := s.gateway(ctx, gatewayID)
	if svcErr != nil {
		return nil, svcErr
	}
	origin := strings.TrimSpace(req.Origin)
	if utf8.RuneCountInString(origin) > maxOriginLength {
		return nil, &ErrorOriginTooLong
	}
	target, svcErr := s.resolve(ctx, req.Version)
	if svcErr != nil {
		return nil, svcErr
	}
	// An apply that asks for "latest" with nothing chosen and nothing confirmed is the one a burst of
	// changes repeats, so it is the one folded into the apply already running. A version named by its
	// hash, a selection, or a confirmation is a choice of its own, which a later run could not carry
	// out as asked. What the queued run would refuse for its removals is refused now instead.
	coalesce := !req.DryRun && !req.preview && req.Plan == "" && req.Selection == nil && len(req.LeaveOut) == 0 &&
		!req.ConfirmRemovals &&
		req.Project == "" && asksForLatest(req.Version)
	return s.write(ctx, gw, target, applyOptions{dryRun: req.DryRun || req.preview, preview: req.preview,
		plan:             req.Plan,
		selection:        req.Selection,
		leaveOut:         req.LeaveOut,
		withDependencies: req.WithDependencies == nil || *req.WithDependencies,
		confirmRemovals:  req.ConfirmRemovals, coalesce: coalesce, origin: origin, project: req.Project})
}

// asksForLatest reports whether a reference asks for the latest version rather than naming one.
func asksForLatest(ref string) bool {
	ref = strings.ToLower(strings.TrimSpace(ref))
	return ref == "" || ref == latestVersion
}

// refuseUnconfirmedRemovalsOf runs the removal checks an apply would, against what the gateway holds
// now, before the apply is queued behind another: a removal still needed by what the gateway keeps,
// and more removals than were confirmed.
func (s *versionService) refuseUnconfirmedRemovalsOf(ctx context.Context, gw *Gateway,
	target *Version) *tidcommon.ServiceError {
	_, diff, master, svcErr := s.plan(ctx, gw.ID, target)
	if svcErr != nil {
		return svcErr
	}
	// What the gateway holds back is not sent, so it is not counted, as the apply itself counts.
	selection, svcErr := s.holdBackOn(ctx, gw.ID, diff, nil, nil)
	if svcErr != nil {
		return svcErr
	}
	sent, svcErr := chosen(diff, s.plans.bundle(target.Resources).resources, selection, true)
	if svcErr != nil {
		return svcErr
	}
	held := s.plans.bundle(master.Resources).resources
	if svcErr := refuseRemovalsInUse(sent, held, sent.documents); svcErr != nil {
		return svcErr
	}
	dropped, _ := droppedPolicies(held, sent.documents)
	return s.refuseUnconfirmedRemovals(ctx, gw, len(sent.deletions)+len(dropped), applyOptions{})
}

// Promote applies the version the source is recorded as running to the target, as far as the source
// holds it: an addition or update is sent only when the source holds it deployed as the version has
// it, and what the target holds back stays out. The target's master records the source as the origin
// of each resource the promotion writes. It is recorded as an apply to the target, the gateway it changes.
func (s *versionService) Promote(ctx context.Context, req PromoteRequest) (*ApplyResult, *tidcommon.ServiceError) {
	result, svcErr := s.promote(ctx, req)
	s.publishGatewayEvent(ctx, audit.EventGatewayApply, audit.ActionApply, req.TargetGatewayID, req.DryRun,
		svcErr)
	return result, svcErr
}

// promote applies the version the source runs to the target without publishing its audit event.
func (s *versionService) promote(ctx context.Context, req PromoteRequest) (*ApplyResult, *tidcommon.ServiceError) {
	if req.SourceGatewayID == req.TargetGatewayID {
		return nil, &ErrorPromoteToItself
	}
	source, svcErr := s.GetApplied(ctx, req.SourceGatewayID)
	if svcErr != nil {
		return nil, svcErr
	}
	if source.Applied == "" {
		return nil, &ErrorSourceRunsNothing
	}
	master, svcErr := s.GetMaster(ctx, req.SourceGatewayID)
	if svcErr != nil {
		return nil, svcErr
	}
	gw, svcErr := s.gateway(ctx, req.TargetGatewayID)
	if svcErr != nil {
		return nil, svcErr
	}
	version, svcErr := s.resolve(ctx, source.Applied)
	if svcErr != nil {
		return nil, svcErr
	}
	// The selection is read from the diff the apply itself builds, under its lease, so what the
	// target holds is read once and the selection cannot come from an earlier read than the apply's.
	// What the source holds is promoted as it is, never widened with what the source does not hold.
	sourceName := req.SourceGatewayID
	if sourceGateway, svcErr := s.gateway(ctx, req.SourceGatewayID); svcErr == nil && sourceGateway.Name != "" {
		sourceName = sourceGateway.Name
	}
	// A project's promotion narrows the caller's selection to what the source runs. A change the target
	// holds back stays out of what it chooses itself, but one the caller names is sent, and so released.
	named := req.Project != "" && req.Selection != nil
	return s.write(ctx, gw, version, applyOptions{dryRun: req.DryRun, confirmRemovals: req.ConfirmRemovals,
		origin: req.SourceGatewayID, promotedFrom: sourceName, project: req.Project, selection: req.Selection,
		choose: func(diff *Diff) []string {
			resources := s.plans.bundle(version.Resources).resources
			if named {
				return sourceRuns(master, resources, diff, true)
			}
			return promoteSelection(master, resources, diff)
		}})
}

// promoteSelection picks the target's changes a promotion sends: a removal, or an addition or update
// the source's master holds deployed with the version's content. A resource an apply to the source left
// out was recorded with the version all the same while the source kept an earlier document, so it is
// not promoted. What the target holds back stays out: selecting it would send it and stop holding it
// back.
func promoteSelection(source *Master, version []bundleResource, target *Diff) []string {
	return sourceRuns(source, version, target, false)
}

// sourceRuns picks the target's changes the source can carry: a removal, or an addition or update the
// source's master holds deployed with the version's content. What the target holds back is left out
// unless withHeldBack is set, as a status counting what waits does: a held-back change the source runs
// is still to be brought there, though a promotion leaves it out until it is selected.
func sourceRuns(source *Master, version []bundleResource, target *Diff, withHeldBack bool) []string {
	inVersion := map[string]string{}
	for _, resource := range version {
		inVersion[resource.key()] = contentHash(resource.Content)
	}
	deployed := map[string]bool{}
	for _, entry := range source.Entries {
		if entry.State == EntryDeployed && entry.ContentHash == inVersion[entry.Key] {
			deployed[entry.Key] = true
		}
	}
	selection := []string{}
	for _, change := range target.Changes {
		if change.Change == ChangeUnchanged || (change.HeldBack && !withHeldBack) {
			continue
		}
		if (change.Change == ChangeAdded || change.Change == ChangeUpdated) && !deployed[change.Key] {
			continue
		}
		selection = append(selection, change.Key)
	}
	return selection
}

// Revert returns a gateway, or one project's resources on it, to what it held before.
func (s *versionService) Revert(ctx context.Context, gatewayID string,
	req RevertRequest) (*ApplyResult, *tidcommon.ServiceError) {
	result, svcErr := s.revert(ctx, gatewayID, req)
	s.publishGatewayEvent(ctx, audit.EventGatewayRevert, audit.ActionRevert, gatewayID, req.DryRun, svcErr)
	return result, svcErr
}

// revert returns a gateway to what it held before without publishing its audit event.
func (s *versionService) revert(ctx context.Context, gatewayID string,
	req RevertRequest) (*ApplyResult, *tidcommon.ServiceError) {
	gw, svcErr := s.gateway(ctx, gatewayID)
	if svcErr != nil {
		return nil, svcErr
	}
	if req.Project != "" {
		return s.revertProject(ctx, gw, req)
	}
	applied, err := s.versions.GetApplied(ctx, gatewayID)
	if err != nil {
		s.logger.Error(ctx, "Failed to read what the gateway holds", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	if applied == nil || applied.PreviousVersion == 0 {
		return nil, &ErrorNothingToRevert
	}
	target, svcErr := s.bySeq(ctx, applied.PreviousVersion)
	if svcErr != nil {
		return nil, svcErr
	}
	options := applyOptions{dryRun: req.DryRun || req.preview, preview: req.preview, isRevert: true,
		confirmRemovals: req.ConfirmRemovals, plan: req.Plan}
	// A revert returns the gateway to the master it held before the version it holds now, which is
	// the earlier version as far as the gateway held it. Only a gateway recorded before masters were,
	// or whose earlier master is no longer kept, is returned to the earlier version whole.
	if applied.PreviousMasterSeq > 0 {
		earlier, err := s.versions.GetMasterAt(ctx, gatewayID, applied.PreviousMasterSeq)
		if err != nil {
			s.logger.Error(ctx, "Failed to read the master to revert to", log.Error(err))
			return nil, &tidcommon.InternalServerError
		}
		if earlier != nil {
			reverted := *target
			reverted.Resources = earlier.Resources
			options.whole, options.revertTo = target, earlier
			target = &reverted
		}
	}
	return s.write(ctx, gw, target, options)
}

// publishGatewayEvent publishes the audit event of an attempt to apply a version to the gateway with
// gatewayID, or to revert it, once the attempt is over and what it recorded is committed. A dry run
// changes nothing and is not recorded. An attempt that fails after the gateway took part of its import
// is recorded as failed although the gateway may hold some of it: a known limitation.
func (s *versionService) publishGatewayEvent(ctx context.Context, event string, action audit.Action,
	gatewayID string, dryRun bool, svcErr *tidcommon.ServiceError) {
	if dryRun {
		return
	}
	publishGatewayChange(ctx, s.bus, event, action, gatewayID, svcErr)
}

func (s *versionService) Forget(ctx context.Context, gatewayID string) {
	if err := s.versions.DeleteApplied(ctx, gatewayID); err != nil {
		s.logger.Warn(ctx, "Failed to forget what a removed gateway held", log.Error(err))
	}
	if err := s.versions.DeleteExcluded(ctx, gatewayID); err != nil {
		s.logger.Warn(ctx, "Failed to forget what a removed gateway left alone", log.Error(err))
	}
	if err := s.versions.DeleteLease(ctx, gatewayID); err != nil {
		s.logger.Warn(ctx, "Failed to forget a removed gateway's apply lease", log.Error(err))
	}
	if err := s.versions.DeleteMasters(ctx, gatewayID); err != nil {
		s.logger.Warn(ctx, "Failed to forget a removed gateway's masters", log.Error(err))
	}
}

// applyOptions is how an apply or revert is to run.
type applyOptions struct {
	dryRun, isRevert bool
	// preview stops a dry run before the gateway's import, reporting what the control plane works out.
	preview bool
	// plan, when given, is the plan a preview reported, which the apply must still follow; planned is
	// the plan the apply works out.
	plan, planned string
	// confirmRemovals lets the apply remove more than the deployment's threshold of resources.
	confirmRemovals bool
	// coalesce folds the apply into one already running, to be sent again once it finishes.
	coalesce  bool
	selection *[]string
	// leaveOut names changes to hold back from this apply and the ones after it.
	leaveOut []string
	// choose, when given, picks the selection from the diff once the apply has built it and marked what
	// the gateway holds back, in place of a selection made before the apply.
	choose func(diff *Diff) []string
	// withDependencies widens the selection to what it needs that the gateway lacks.
	withDependencies bool
	// origin is the label the master records for where the version came from.
	origin string
	// promotedFrom names the gateway a promotion carries the version from, so what it cannot carry is
	// refused in a promotion's terms.
	promotedFrom string
	// project scopes the apply to one project's resources and what they need, by the project's id.
	project string
	// revertProject is the project a rollback of one project returns to its earlier master.
	revertProject string
	// plannedOn is the hash of the master the apply was planned from before it held the lease; the apply
	// is refused when the gateway holds another by then.
	plannedOn *string
	// revertTo is the earlier master a revert returns the gateway to, and whole the version recorded
	// with it; the master's documents are what is sent, and each keeps where it came from.
	revertTo *Master
	whole    *Version
}

// masterProject is the project the master an apply writes is recorded for, and whether the apply rolls
// that project back.
func (o applyOptions) masterProject() (string, bool) {
	if o.revertProject != "" {
		return o.revertProject, true
	}
	return o.project, false
}

// write applies a version to a gateway and, unless it is a dry run, records that the gateway holds it.
//
// Only what the gateway's master says it lacks or holds differently is sent, narrowed to the
// selection when there is one; the rest stays on offer. The master is then updated from the gateway's
// answer, resource by resource.
//
// After an apply, the version the gateway held becomes the one a revert returns to. After a revert,
// the gateway has no revert target until a later apply.
func (s *versionService) write(ctx context.Context, gw *Gateway, target *Version,
	options applyOptions) (*ApplyResult, *tidcommon.ServiceError) {
	dryRun, isRevert := options.dryRun, options.isRevert
	// Settled before anything is sent, the version is given back its place as the current one on
	// every way out on which the gateway received nothing: a value it lacks, a store it could not
	// answer for, or an import that never reached it.
	delivered := false
	token := ""
	var prepared time.Time
	if !dryRun {
		release, held, claimedAt, queued, svcErr := s.lease(ctx, gw.ID, options.coalesce,
			func() *tidcommon.ServiceError { return s.refuseUnconfirmedRemovalsOf(ctx, gw, target) })
		if svcErr != nil {
			return nil, svcErr
		}
		prepared = claimedAt
		if queued {
			return &ApplyResult{GatewayID: gw.ID, Queued: true, QueuedVersion: target.Hash}, nil
		}
		token = held
		defer release()
		if svcErr := s.settle(ctx, target); svcErr != nil {
			return nil, svcErr
		}
		defer func() {
			if !delivered {
				// On a context of its own: the request's may be gone by now, and the version would
				// otherwise stay settled with nothing holding it.
				restore, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
				defer cancel()
				s.unsettle(restore, target)
			}
		}()
	}
	// The master is read under the lease, before the import, so what it is updated from is what the
	// gateway held when the import was sent.
	applied, diff, previous, svcErr := s.plannedFor(ctx, gw.ID, target, &options)
	if svcErr != nil {
		return nil, svcErr
	}
	key, svcErr := s.reveal(ctx, gw.Key)
	if svcErr != nil {
		return nil, svcErr
	}
	resources := s.plans.bundle(target.Resources)
	heldDocuments := s.plans.bundle(previous.Resources).resources
	held, changed, err := s.heldValues(ctx, gw, key, resources.referencesOf(), applied)
	if err != nil {
		s.logger.Error(ctx, "Failed to read which values a gateway holds", log.String("gatewayID", gw.ID),
			log.Error(err))
		return nil, unreachable(err)
	}
	// A resource whose value was set again since the last apply is sent again, as it differs on the
	// gateway even though no document does.
	diff.Changes = markValueChanged(diff.Changes, changed)
	diff.Summary = summarize(diff.Changes)
	selection, svcErr := s.selectionFor(ctx, gw, diff, options)
	if svcErr != nil {
		return nil, svcErr
	}
	selection, withDependencies, svcErr := s.scopeSelection(ctx, options, diff, target, previous, selection)
	if svcErr != nil {
		return nil, svcErr
	}
	options.withDependencies = withDependencies
	sent, svcErr := shipmentOf(diff, resources.resources, previous, heldDocuments, selection, options)
	sentDocuments := sent.documents
	dropped, unreadable := droppedPolicies(heldDocuments, sentDocuments)
	for _, resource := range unreadable {
		s.logger.Warn(ctx, "Could not read the sharing policies of a resource, so none of its dropped policies are "+
			"sent to the gateway", log.String("gatewayID", gw.ID), log.String("resourceType", resource.Type),
			log.String("resourceID", resource.ID))
	}
	if svcErr == nil {
		svcErr = s.refuseUnconfirmedRemovals(ctx, gw, len(sent.deletions)+len(dropped), options)
	}
	if svcErr != nil {
		return nil, svcErr
	}
	values := valuesToRecord(held, resources.referencesOf(), changed, diff)
	checked := checkedResources(diff, resources.resources, sentDocuments, dryRun)
	missing, svcErr := s.missingValues(ctx, gw, held, referencesAmong(checked), dryRun)
	if svcErr != nil {
		return nil, svcErr
	}
	if options.preview {
		// The policies every change on offer would drop, so a caller can count them for any selection.
		offered, _ := droppedPolicies(heldDocuments, checked)
		diff.Plan = options.planned
		diff.RemovalsInUse = sent.inUse
		return previewOf(gw, diff, missing, changed, offered, len(sent.deletions)+len(dropped)), nil
	}
	variables, svcErr := s.revealVariables(ctx, target.variables)
	if svcErr != nil {
		return nil, svcErr
	}

	// A removal that an update in this apply frees goes after the update, once the gateway accepted it,
	// and a removal goes before those of what it needs. The removal of a resource an addition replaces
	// goes before the documents, with those of what names it.
	first, removals := replacedRemovals(orderedRemovals(sent.deletions, heldDocuments), heldDocuments,
		replacedBy(diff))
	now, after, awaiting := deferredRemovals(removals, heldDocuments, sentDocuments)
	// Who a role or group document no longer lists is taken off it before any resource is removed.
	now = append(memberRemovals(heldDocuments, sentDocuments), now...)
	request := gatewayImportRequest{
		Content:   sent.content,
		Variables: variables,
		DryRun:    dryRun,
		Options: gatewayImportOptions{
			Upsert: true, ContinueOnError: true, Target: "runtime", ForceSharingEdits: true,
		},
		Deletions:       now,
		SharingRemovals: sharingRemovalsOf(dropped),
	}
	if !dryRun {
		if svcErr := s.mayStillSend(ctx, gw, target, token, prepared); svcErr != nil {
			return nil, svcErr
		}
	}
	stillHolds := func() *tidcommon.ServiceError { return s.mayStillSend(ctx, gw, target, token, prepared) }
	answer, wrote, plain, err := s.send(ctx, gw, key, &request, first, after, awaiting, stillHolds)
	// Once the gateway may have written any of it, the version is kept as it is.
	delivered = wrote || mayHaveWritten(err)
	if err != nil {
		s.logger.Error(ctx, "Failed to apply a version to a gateway", log.String("gatewayID", gw.ID),
			log.Int("version", target.Seq), log.Error(err))
		return nil, sendFailure(err)
	}

	result := applyResultOf(gw, dryRun, diff, answer, missing, changed)
	result.DroppedPolicies = dropped
	result.PlainImport = plain
	if dryRun {
		return result, nil
	}
	// The version is recorded whether or not the gateway now holds all of it. One it holds in part, as
	// a selection or a refusal left it, is recorded as partly applied, with the master the apply left,
	// and the diff goes on offering the rest. An apply that sent nothing leaves a recorded master as it
	// is; a gateway with none is given its first, so it is not later taken to hold the whole version it
	// is recorded as applied.
	whole := target
	if options.whole != nil {
		whole = options.whole
	}
	var write *masterWrite
	if request.Content != "" || len(request.Deletions) > 0 || previous.Seq == 0 {
		write = &masterWrite{sent: sentDocuments, deletions: request.Deletions, answer: answer,
			source: target.Hash, origin: options.origin, by: actorOf(ctx), at: time.Now().UTC(),
			earlier: options.revertTo}
		write.project, write.projectRevert = options.masterProject()
	}
	var state appliedState
	master, svcErr := s.recordOutcome(ctx, previous, write, token,
		func(txCtx context.Context, master *Master) *tidcommon.ServiceError {
			state = levelWith(master, s.plans.bundle(master.Resources).resources,
				s.plans.bundle(whole.Resources).resources)
			if svcErr := s.record(txCtx, gw, target, applied, isRevert, values, token, state); svcErr != nil {
				return svcErr
			}
			// A revert, a project's included, keeps what the gateway holds back as it is: selecting a
			// change to restore it is not a choice to stop holding it back.
			if isRevert || options.revertProject != "" {
				return nil
			}
			return s.rememberHeldBack(txCtx, gw.ID, diff, options.leaveOut)
		})
	if svcErr != nil {
		return nil, svcErr
	}
	result.Master = master.Hash
	result.Recorded = true
	result.Complete = state.complete
	s.logger.Info(ctx, "Applied a configuration version to a gateway", log.String("gatewayID", gw.ID),
		log.Int("version", target.Seq), log.Bool("complete", state.complete), log.Int("held", state.held),
		log.Int("total", state.total))
	// Once the apply is recorded and the masters past the bound are gone, the values nothing kept refers
	// to are removed, after the apply has answered.
	s.unusedValues.afterApply(ctx, gw, key)
	return result, nil
}

// recordOutcome writes what an apply left: the master, from the gateway's own account of what it holds
// resource by resource, when write says what the apply sent, and the version recorded as applied, by
// recordApplied from that master. Both are written in one transaction and only while the apply's token
// holds the gateway's lease, so an apply another node took over records neither, and neither is kept
// without the other.
func (s *versionService) recordOutcome(ctx context.Context, previous *Master, write *masterWrite, token string,
	recordApplied func(txCtx context.Context, master *Master) *tidcommon.ServiceError) (
	*Master, *tidcommon.ServiceError) {
	master := previous
	var refused *tidcommon.ServiceError
	err := s.versions.Transact(ctx, func(txCtx context.Context) error {
		if write != nil {
			master, refused = s.recordMaster(txCtx, previous, *write, token)
		}
		if refused == nil {
			refused = recordApplied(txCtx, master)
		}
		if refused != nil {
			return errApplyNotRecorded
		}
		return nil
	})
	if refused != nil {
		return nil, refused
	}
	if err != nil {
		s.logger.Error(ctx, "Failed to record what the gateway holds", log.String("gatewayID", previous.GatewayID),
			log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	if master.Seq != previous.Seq {
		s.logger.Info(ctx, "Recorded the gateway's master", log.String("gatewayID", previous.GatewayID),
			log.Int("master", master.Seq), log.Int("deployed", master.Summary.Deployed),
			log.Int("failed", master.Summary.Failed), log.Int("removed", master.Summary.Removed))
		s.pruneMasters(ctx, previous.GatewayID, master.Seq)
	}
	return master, nil
}

// levelWith says how far a master holds a version: how many of the version's resources it holds
// deployed as the version has them, of how many, and whether it holds the version whole, nothing
// missing and nothing more.
func levelWith(master *Master, held, version []bundleResource) appliedState {
	state := appliedState{masterSeq: master.Seq, master: master.Hash}
	entries := make(map[string]MasterEntry, len(master.Entries))
	for _, entry := range master.Entries {
		entries[entry.Key] = entry
	}
	inVersion := map[string]bool{}
	for _, resource := range version {
		inVersion[resource.key()] = true
		state.total++
		entry, ok := entries[resource.key()]
		if ok && entry.State == EntryDeployed && entry.ContentHash == contentHash(resource.Content) {
			state.held++
		}
	}
	extra := false
	for _, resource := range held {
		if !inVersion[resource.key()] {
			extra = true
			break
		}
	}
	state.complete = state.held == state.total && !extra
	return state
}

// send writes an apply's import and returns the gateway's answer, as one, with whether the gateway
// may have written any of it. With nothing to send, the gateway is not called: its master already
// holds the version, which is recorded as applied all the same, so a revert returns to what was held
// before. A removal that waits for an update goes in a second import, once the first says the gateway
// accepted the update; one whose update was refused stays in place, and so does one the second import
// failed for or answered unreadably, while the first import's outcomes are recorded. The second import is sent only
// while stillHolds says the apply may still write the gateway, as the first was; otherwise those
// removals stay in place for a later apply. The removals in first go in an import of their own before
// the documents, since a gateway makes an import's removals after its documents and refuses a resource
// while another holds its name; the documents follow only while stillHolds. A dry run sends everything
// at once, since nothing is written. The request is left naming every removal sent.
func (s *versionService) send(ctx context.Context, gw *Gateway, key string, request *gatewayImportRequest,
	first, after []gatewayDeletion, awaiting map[string][]bundleResource,
	stillHolds func() *tidcommon.ServiceError) (json.RawMessage, bool, bool, error) {
	if request.Content == "" && len(request.Deletions) == 0 && len(first) == 0 && len(after) == 0 {
		return json.RawMessage(`{"results":[]}`), false, false, nil
	}
	if request.DryRun {
		request.Deletions = append(append(append([]gatewayDeletion{}, first...), request.Deletions...), after...)
		answer, plain, err := s.client.Import(ctx, gw, key, *request)
		if err != nil {
			return answer, false, plain, err
		}
		return rejectUnacceptedRemovals(answer, request.SharingRemovals), false, plain, nil
	}
	removedFirst, plain, err := s.removeFirst(ctx, gw, key, request.Options, first, stillHolds)
	if err != nil {
		return nil, mayHaveWritten(err), plain, err
	}
	answer, plain, err := s.client.Import(ctx, gw, key, *request)
	if err != nil {
		return nil, removedFirst != nil || mayHaveWritten(err), plain, err
	}
	answer = rejectUnacceptedRemovals(answer, request.SharingRemovals)
	if removedFirst != nil {
		merged, ok := mergeAnswers(removedFirst, answer)
		if !ok {
			s.logger.Warn(ctx, "The gateway's answer to the removals sent first could not be read, so they stay "+
				"pending", log.String("gatewayID", gw.ID))
		} else {
			answer = merged
			request.Deletions = append(append([]gatewayDeletion{}, first...), request.Deletions...)
		}
	}
	released := releasedRemovals(after, awaiting, answer)
	if len(released) == 0 || stillHolds() != nil {
		return answer, true, plain, nil
	}
	// The first import's outcomes stand whatever becomes of the second: what it wrote is recorded. The
	// removals the second was for are recorded only from an answer that says how they went; otherwise
	// they stay pending, offered again by the next diff, since the gateway may or may not have made them.
	more, _, err := s.client.Import(ctx, gw, key, gatewayImportRequest{Options: request.Options, Deletions: released})
	if err != nil {
		s.logger.Warn(ctx, "The removals an update freed were not confirmed, so they stay pending",
			log.String("gatewayID", gw.ID), log.Error(err))
		return answer, true, plain, nil
	}
	merged, ok := mergeAnswers(answer, more)
	if !ok {
		s.logger.Warn(ctx, "The gateway's answer to the removals an update freed could not be read, so they "+
			"stay pending", log.String("gatewayID", gw.ID))
		return answer, true, plain, nil
	}
	request.Deletions = append(request.Deletions, released...)
	return merged, true, plain, nil
}

// stoppedError is an apply that may no longer write the gateway after its first import, with why.
type stoppedError struct {
	cause *tidcommon.ServiceError
}

func (e *stoppedError) Error() string {
	return "the apply stopped after its first import: " + e.cause.Code
}

// sendFailure is what an apply whose import failed answers: why it stopped after its first import, or
// that the gateway could not be reached.
func sendFailure(err error) *tidcommon.ServiceError {
	var stopped *stoppedError
	if errors.As(err, &stopped) {
		return stopped.cause
	}
	return unreachable(err)
}

// removeFirst sends the removals that go before an apply's documents, in an import of their own, and
// returns the gateway's answer, or none when there are none, and whether it took the plain import. An
// apply that may no longer write the gateway stops there.
func (s *versionService) removeFirst(ctx context.Context, gw *Gateway, key string, options gatewayImportOptions,
	first []gatewayDeletion, stillHolds func() *tidcommon.ServiceError) (json.RawMessage, bool, error) {
	if len(first) == 0 {
		return nil, false, nil
	}
	answer, plain, err := s.client.Import(ctx, gw, key, gatewayImportRequest{Options: options, Deletions: first})
	if err != nil {
		return nil, plain, err
	}
	if svcErr := stillHolds(); svcErr != nil {
		return nil, plain, &stoppedError{cause: svcErr}
	}
	return answer, plain, nil
}

// mayStillSend reports whether an apply may send its import now. A lease held longer than an apply
// can run is taken over. An apply sends its import only within prepareBudget of its claim, so the
// import, bounded by importTimeout, ends before the lease could be taken over; and one whose lease
// was taken over meanwhile, on a node that stalled, sends nothing. So two applies never write the
// gateway at once.
func (s *versionService) mayStillSend(ctx context.Context, gw *Gateway, target *Version, token string,
	prepared time.Time) *tidcommon.ServiceError {
	if time.Since(prepared) > prepareBudget {
		s.logger.Warn(ctx, "An apply took too long to prepare and sends nothing", log.String("gatewayID", gw.ID),
			log.Int("version", target.Seq))
		return &ErrorApplyTookTooLong
	}
	holds, err := s.versions.HoldsLease(ctx, gw.ID, token)
	if err != nil {
		s.logger.Error(ctx, "Failed to check the gateway's apply lease", log.Error(err))
		return &tidcommon.InternalServerError
	}
	if !holds {
		s.logger.Warn(ctx, "Another apply took over the gateway before the import was sent",
			log.String("gatewayID", gw.ID), log.Int("version", target.Seq))
		return &ErrorAppliedChanged
	}
	return nil
}

// record keeps what the gateway now holds: the version applied, and as what a revert returns to, the
// version it held before. Re-applying the version a gateway already holds leaves its revert target
// where it was.
func (s *versionService) record(ctx context.Context, gw *Gateway, target *Version, applied *AppliedVersion,
	isRevert bool, values, token string, state appliedState) *tidcommon.ServiceError {
	held, previous := 0, 0
	if applied != nil {
		held, previous = applied.AppliedVersion, applied.PreviousVersion
		state.previousMasterSeq = applied.PreviousMasterSeq
	}
	// Re-applying the version a gateway already holds leaves its revert target where it was, so
	// applying the rest of a partly applied version still reverts to what was held before it. A revert
	// leaves none: reverting again would return to the version just reverted from, which is not an
	// earlier one, so the gateway goes back one step only until a later apply. The master a revert
	// returns to moves with the version.
	switch {
	case isRevert:
		previous, state.previousMasterSeq = 0, 0
	case held != target.Seq:
		previous = held
		state.previousMasterSeq = 0
		if applied != nil {
			state.previousMasterSeq = applied.MasterSeq
		}
	}
	err := s.versions.SetApplied(ctx, gw.ID, target.Seq, target.Hash, previous, held, actorOf(ctx), values, token,
		state)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errVersionRemoved):
		s.logger.Warn(ctx, "A version was removed or replaced while it was applied to a gateway",
			log.String("gatewayID", gw.ID), log.Int("version", target.Seq))
		return &ErrorVersionRemoved
	case errors.Is(err, errAppliedChanged):
		s.logger.Warn(ctx, "Another apply to the gateway finished first", log.String("gatewayID", gw.ID),
			log.Int("version", target.Seq))
		return &ErrorAppliedChanged
	default:
		s.logger.Error(ctx, "Failed to record what the gateway holds", log.Error(err))
		return &tidcommon.InternalServerError
	}
}

// refuseUnconfirmedRemovals refuses an apply that would remove more resources than the deployment's
// threshold unless the caller confirmed it. A rollback, or a version many resources were deleted
// from, removes a great deal in one go; past the threshold it goes only once the caller has seen it,
// in a dry run, and said so.
func (s *versionService) refuseUnconfirmedRemovals(ctx context.Context, gw *Gateway, removals int,
	options applyOptions) *tidcommon.ServiceError {
	if options.dryRun || options.confirmRemovals {
		return nil
	}
	limit := removalConfirmationLimit()
	if limit <= 0 || removals <= limit {
		return nil
	}
	s.logger.Info(ctx, "Refused an apply that removes more than the threshold until it is confirmed",
		log.String("gatewayID", gw.ID), log.Int("removals", removals), log.Int("threshold", limit))
	return &ErrorRemovalsNeedConfirmation
}

// plannedFor plans an apply or a revert as plan does, and names the plan on the options. One bound to the
// plan a preview reported is refused once it no longer follows it, before the gateway is asked anything.
func (s *versionService) plannedFor(ctx context.Context, gatewayID string, target *Version,
	options *applyOptions) (*AppliedVersion, *Diff, *Master, *tidcommon.ServiceError) {
	applied, diff, previous, svcErr := s.plan(ctx, gatewayID, target)
	if svcErr != nil {
		return nil, nil, nil, svcErr
	}
	held, svcErr := s.heldBack(ctx, gatewayID, nil)
	if svcErr != nil {
		return nil, nil, nil, svcErr
	}
	scope := options.project
	if options.revertProject != "" {
		scope = options.revertProject
	}
	options.planned = planOf(previous, target, options.revertTo, held, scope)
	if options.plan != "" && options.plan != options.planned {
		return nil, nil, nil, &ErrorAppliedChanged
	}
	return applied, diff, previous, nil
}

// planOf names what an apply or a revert is planned from: the master the gateway holds, the version
// sent, what the gateway holds back, the project it is scoped to and, for a revert, the master it returns
// to. Two plans with the same name send the same changes, and so make the same removals, for the same
// selection.
func planOf(previous *Master, target *Version, revertTo *Master, heldBack map[string]bool, project string) string {
	held := make([]string, 0, len(heldBack))
	for key := range heldBack {
		held = append(held, key)
	}
	sort.Strings(held)
	parts := []string{previous.Hash, target.Hash, contentHash(target.Resources), strings.Join(held, "\x1f"), project}
	if revertTo != nil {
		parts = append(parts, revertTo.Hash)
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

// previewOf assembles what a preview reports: what a dry run would, but for the gateway's own account
// of the import, with the removals the apply sends against the threshold.
func previewOf(gw *Gateway, diff *Diff, missing *MissingValues, changed *ChangedValues, dropped []DroppedPolicy,
	removals int) *ApplyResult {
	limit := removalConfirmationLimit()
	diff.Removals = &RemovalCount{Count: removals, Threshold: limit, NeedsConfirmation: limit > 0 && removals > limit}
	diff.DroppedPolicies = dropped
	result := applyResultOf(gw, true, diff, nil, missing, changed)
	result.DroppedPolicies = dropped
	return result
}

// Preview works out what an apply or a revert would do as its dry run does, but stops before the
// gateway's import, so only the gateway's store is asked, for the values it holds.
func (s *versionService) Preview(ctx context.Context, gatewayID string,
	req PreviewRequest) (*Diff, *tidcommon.ServiceError) {
	var result *ApplyResult
	var svcErr *tidcommon.ServiceError
	if req.Revert {
		result, svcErr = s.revert(ctx, gatewayID, RevertRequest{Project: req.Project, preview: true})
	} else {
		result, svcErr = s.apply(ctx, gatewayID, ApplyRequest{Version: req.Version, Project: req.Project,
			preview: true})
	}
	if svcErr != nil {
		return nil, svcErr
	}
	diff := result.Diff
	diff.Missing, diff.Changed = result.Missing, result.Changed
	return &diff, nil
}

// applyResultOf assembles what an apply reports, leaving out what is empty.
func applyResultOf(gw *Gateway, dryRun bool, diff *Diff, answer json.RawMessage, missing *MissingValues,
	changed *ChangedValues) *ApplyResult {
	result := &ApplyResult{GatewayID: gw.ID, DryRun: dryRun, Diff: *diff, Import: answer}
	if !missing.empty() {
		result.Missing = missing
	}
	if !changed.empty() {
		result.Changed = changed
	}
	return result
}

// settle keeps the version an apply sends as it is from now on, before anything is sent, so a change
// captured while the gateway imports it adds a version rather than rewriting this one under the
// apply. A version replaced or removed since it was read is refused here, before the gateway
// receives it.
func (s *versionService) settle(ctx context.Context, target *Version) *tidcommon.ServiceError {
	settled, err := s.versions.Settle(ctx, target.Seq, target.Hash)
	if err != nil {
		s.logger.Error(ctx, "Failed to settle the version to apply", log.Error(err))
		return &tidcommon.InternalServerError
	}
	if !settled {
		s.logger.Warn(ctx, "A version was removed or replaced before it was applied",
			log.Int("version", target.Seq))
		return &ErrorVersionRemoved
	}
	return nil
}

// heldValues asks the gateway's store about every value the version refers to: which were set on it
// again since the version it holds was applied, and when each was last set, as the store says, for
// the next apply to compare with. Only the store's own times are compared with each other, never with
// this plane's clock. A value set since the last apply takes effect with this one, outside any
// version, so it is reported by name and the resources that refer to it are sent again.
func (s *versionService) heldValues(ctx context.Context, gw *Gateway, key string, references []ValueReference,
	applied *AppliedVersion) (*HeldValues, *ChangedValues, error) {
	variables, secrets := referenceNames(references)
	held, err := s.client.HeldValues(ctx, gw, key, variables, secrets)
	if err != nil {
		return nil, nil, err
	}
	changed := &ChangedValues{}
	if applied != nil {
		changed = held.changedFrom(variables, secrets, applied.heldValues)
		if !changed.empty() {
			changed.References = referencesFor(references, &MissingValues{Variables: changed.Variables,
				Secrets: changed.Secrets})
		}
		addOwed(changed, stillOwed(references, owedIn(applied.heldValues)))
	}
	return held, changed, nil
}

// stillOwed returns the owed references the version still holds.
func stillOwed(references, owed []ValueReference) []ValueReference {
	if len(owed) == 0 {
		return nil
	}
	held := map[ValueReference]bool{}
	for _, reference := range references {
		held[reference] = true
	}
	var still []ValueReference
	for _, reference := range owed {
		if held[reference] {
			still = append(still, reference)
		}
	}
	return still
}

// addOwed reports each owed reference as changed, with the value it names, so the resource it is in is
// offered again until an apply sends it.
func addOwed(changed *ChangedValues, owed []ValueReference) {
	listed := map[ValueReference]bool{}
	for _, reference := range changed.References {
		listed[reference] = true
	}
	for _, reference := range owed {
		if listed[reference] {
			continue
		}
		listed[reference] = true
		changed.References = append(changed.References, reference)
		if reference.Kind == ReferenceSecret {
			if !slices.Contains(changed.Secrets, reference.Name) {
				changed.Secrets = append(changed.Secrets, reference.Name)
			}
		} else if !slices.Contains(changed.Variables, reference.Name) {
			changed.Variables = append(changed.Variables, reference.Name)
		}
	}
}

// valuesToRecord is when each value the version refers to was last set, as the apply records it for
// the next one to compare with, and the references to a value set again that the apply left unsent.
// Those are owed the new value: the next diff offers the resource each is in again, and only that
// resource, so one already sent is not offered for a value it already runs with.
func valuesToRecord(held *HeldValues, references []ValueReference, changed *ChangedValues, diff *Diff) string {
	variables, secrets := referenceNames(references)
	sent := map[string]bool{}
	for _, change := range diff.Changes {
		if change.Selected {
			sent[change.Key] = true
		}
	}
	var unsent []ValueReference
	for _, reference := range changed.References {
		if !sent[reference.key()] {
			unsent = append(unsent, reference)
		}
	}
	return held.snapshot(variables, secrets, unsent)
}

// missingValues reads, from what the gateway's store holds, the values the content to send refers to
// that it lacks. A version names values the gateway holds rather than carrying them, so one the
// gateway lacks would leave a resource unusable once applied: a dry run reports them, and an apply is
// refused while there are any. Which references are checked are checkedResources': an apply checks only
// what it sends, a dry run every change the version offers.
func (s *versionService) missingValues(ctx context.Context, gw *Gateway, held *HeldValues,
	references []ValueReference, dryRun bool) (*MissingValues, *tidcommon.ServiceError) {
	variables, secrets := referenceNames(references)
	missing := held.missing(variables, secrets)
	if !missing.empty() {
		missing.References = referencesFor(references, missing)
		if !dryRun {
			s.logger.Info(ctx, "Refused an apply while the gateway lacks values", log.String("gatewayID", gw.ID),
				log.Int("variables", len(missing.Variables)), log.Int("secrets", len(missing.Secrets)))
			return nil, ErrorMissingValues.WithParams(map[string]string{"missing": missing.names()})
		}
	}
	return missing, nil
}

// checkedResources is what an apply checks the gateway holds the values for. An apply checks what it
// sends: a resource left on offer needs nothing yet. A dry run checks every change the version offers,
// sent or not, and names the resources that use each missing value, so a caller that then ticks a change
// the gateway would otherwise hold back knows the values it needs before it applies.
func checkedResources(diff *Diff, target, sent []bundleResource, dryRun bool) []bundleResource {
	if !dryRun {
		return sent
	}
	offered := map[string]bool{}
	for _, change := range diff.Changes {
		if change.Change == ChangeAdded || change.Change == ChangeUpdated {
			offered[change.Key] = true
		}
	}
	checked := []bundleResource{}
	for _, resource := range target {
		if offered[resource.key()] {
			checked = append(checked, resource)
		}
	}
	return checked
}

// markValueChanged offers as updated each resource that refers to a value set on the gateway again
// since the last apply, so the gateway reads the new value, even though the document did not change.
func markValueChanged(changes []Change, changed *ChangedValues) []Change {
	affected := map[string]bool{}
	for _, reference := range changed.References {
		affected[reference.key()] = true
	}
	for i := range changes {
		if affected[changes[i].Key] && changes[i].Change == ChangeUnchanged {
			changes[i].Change = ChangeUpdated
			changes[i].ValueChanged = true
		}
	}
	return changes
}

// selectionFor marks what the gateway holds back on the diff and settles the selection the apply sends:
// the caller's, one chosen from the diff now that it is marked, or every change not held back. A
// revert sends what it was given.
func (s *versionService) selectionFor(ctx context.Context, gw *Gateway, diff *Diff,
	options applyOptions) (*[]string, *tidcommon.ServiceError) {
	if options.isRevert {
		return options.selection, nil
	}
	selection, svcErr := s.holdBackOn(ctx, gw.ID, diff, options.selection, options.leaveOut)
	if svcErr != nil {
		return nil, svcErr
	}
	if options.choose != nil {
		picked := options.choose(diff)
		selection = &picked
	}
	return selection, nil
}

// scopeSelection narrows an apply scoped to a project to what it may send, and reports whether the
// selection is widened to what it needs, which a scoped apply never is. An apply scoped to no project
// keeps its selection.
func (s *versionService) scopeSelection(ctx context.Context, options applyOptions, diff *Diff, target *Version,
	master *Master, selection *[]string) (*[]string, bool, *tidcommon.ServiceError) {
	if options.project == "" {
		return selection, options.withDependencies, nil
	}
	scope, svcErr := s.scope(ctx, options.project, diff, target, master)
	if svcErr != nil {
		return nil, false, svcErr
	}
	var promotable *[]string
	if options.choose != nil {
		promotable = selection
	}
	scoped, svcErr := scopedSelection(scope, options.selection, promotable)
	if svcErr != nil {
		return nil, false, svcErr
	}
	return &scoped, false, nil
}

// mayHaveWritten reports whether an import's outcome leaves open that the gateway wrote some of it.
func mayHaveWritten(err error) bool {
	return err == nil || !errors.Is(err, errImportNotWritten)
}

// unsettle gives a version back its place as the current one when the apply that settled it sent
// nothing to the gateway, so the next capture after a change replaces it in place again rather than
// adding a version beside one no gateway ever received. The store restores it only while it is still
// the newest and no gateway runs or reverted from it.
func (s *versionService) unsettle(ctx context.Context, target *Version) {
	restored, err := s.versions.Unsettle(ctx, target.Seq, target.Hash)
	if err != nil {
		s.logger.Error(ctx, "Failed to make the version current again after an apply wrote nothing",
			log.Int("version", target.Seq), log.Error(err))
		return
	}
	if !restored {
		s.logger.Debug(ctx, "The version stays settled after an apply wrote nothing",
			log.Int("version", target.Seq))
	}
}

// plan diffs a version against what a gateway holds, as its master records it, and returns the
// master with it. A resource the gateway refused on its last apply is offered again, as updated even
// when the version and the master do not differ on it, since the gateway does not run it as the
// master holds it. Each change says what its resource needs, read from the version.
func (s *versionService) plan(ctx context.Context, gatewayID string,
	target *Version) (*AppliedVersion, *Diff, *Master, *tidcommon.ServiceError) {
	applied, err := s.versions.GetApplied(ctx, gatewayID)
	if err != nil {
		s.logger.Error(ctx, "Failed to read what the gateway holds", log.Error(err))
		return nil, nil, nil, &tidcommon.InternalServerError
	}
	master, svcErr := s.master(ctx, gatewayID)
	if svcErr != nil {
		return nil, nil, nil, svcErr
	}
	diff := s.plans.diff(gatewayID, master, target, func(held, resources *parsedBundle) *Diff {
		diff := &Diff{FromMaster: master.Hash, ToVersion: target.Hash}
		diff.Changes = markFailed(diffBundles(held.resources, resources.resources), master)
		needs := resources.needsOf()
		replaces := replacementsOf(held.resources, resources.resources)
		for i := range diff.Changes {
			diff.Changes[i].Needs = needs[diff.Changes[i].Key]
			diff.Changes[i].Replaces = replaces[diff.Changes[i].Key]
		}
		diff.Summary = summarize(diff.Changes)
		// A version captured before captures refused one may still refer to a secret from a field that
		// holds no credential; the diff says so, since the gateway will refuse that resource.
		diff.MisplacedSecrets = resources.misplacedSecrets(s.secretFields)
		return diff
	})
	return applied, diff, master, nil
}

// markFailed flags the changes whose resource the gateway refused on its last apply, and offers one
// the version does not differ on as updated, so it is sent again.
func markFailed(changes []Change, master *Master) []Change {
	failed := map[string]bool{}
	for _, entry := range master.Entries {
		if entry.State == EntryFailed {
			failed[entry.Key] = true
		}
	}
	for i := range changes {
		if !failed[changes[i].Key] {
			continue
		}
		changes[i].Failed = true
		if changes[i].Change == ChangeUnchanged {
			changes[i].Change = ChangeUpdated
		}
	}
	return changes
}

// gateway reads a gateway with its stored key.
func (s *versionService) gateway(ctx context.Context, id string) (*Gateway, *tidcommon.ServiceError) {
	return findGateway(ctx, s.gateways, s.logger, id)
}

// findGateway reads a gateway with its stored key.
func findGateway(ctx context.Context, gateways storeInterface, logger *log.Logger,
	id string) (*Gateway, *tidcommon.ServiceError) {
	if strings.TrimSpace(id) == "" {
		return nil, &ErrorInvalidGatewayID
	}
	gw, err := gateways.GetByID(ctx, id)
	if err != nil {
		logger.Error(ctx, "Failed to read the gateway", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	if gw == nil {
		return nil, &ErrorGatewayNotFound
	}
	return gw, nil
}

// parseEnvFile reads the KEY=value lines an export writes beside its documents.
func parseEnvFile(content string) map[string]string {
	variables := map[string]string{}
	for _, line := range strings.Split(content, "\n") {
		name, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok || name == "" || strings.HasPrefix(name, "#") {
			continue
		}
		variables[name] = value
	}
	return variables
}

// seal encrypts a version's values as one secret. They can include credentials, so they are held the
// way any stored credential is.
func (s *versionService) seal(ctx context.Context,
	variables map[string]string) (string, *tidcommon.ServiceError) {
	encoded, err := json.Marshal(variables)
	if err != nil {
		s.logger.Error(ctx, "Failed to encode a version's values", log.Error(err))
		return "", &tidcommon.InternalServerError
	}
	property, err := cmodels.NewProperty("variables", string(encoded), true)
	if err == nil {
		var stored string
		if stored, err = cmodels.SerializePropertiesToJSONArray([]cmodels.Property{*property}); err == nil {
			return stored, nil
		}
	}
	s.logger.Error(ctx, "Failed to protect a version's values", log.Error(err))
	return "", &tidcommon.InternalServerError
}

// revealVariables opens a version's sealed values; a version that carries none has none.
func (s *versionService) revealVariables(ctx context.Context,
	sealed string) (map[string]interface{}, *tidcommon.ServiceError) {
	if sealed == "" {
		return map[string]interface{}{}, nil
	}
	opened, svcErr := s.reveal(ctx, sealed)
	if svcErr != nil {
		return nil, svcErr
	}
	stored := map[string]string{}
	if err := json.Unmarshal([]byte(opened), &stored); err != nil {
		s.logger.Error(ctx, "Failed to read a version's values", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	return importVariables(stored), nil
}

// importVariables turns a version's values into what an import resolves its placeholders with.
//
// An export writes a list as JSON text in its .env, since a .env holds strings, and the document
// ranges over it. An import needs the list itself to range over, so a value that is a JSON array is
// given as one.
func importVariables(stored map[string]string) map[string]interface{} {
	variables := make(map[string]interface{}, len(stored))
	for name, value := range stored {
		var list []interface{}
		if strings.HasPrefix(strings.TrimSpace(value), "[") && json.Unmarshal([]byte(value), &list) == nil {
			variables[name] = list
			continue
		}
		variables[name] = value
	}
	return variables
}

func (s *versionService) reveal(ctx context.Context, stored string) (string, *tidcommon.ServiceError) {
	return reveal(ctx, s.logger, stored)
}

// reveal opens a sealed secret.
//
// A key registered through the API is sealed. One declared in a file is held in memory as the file
// wrote it, since nothing about a declared gateway is stored, so a value that is not sealed is taken
// as it is.
func reveal(ctx context.Context, logger *log.Logger, stored string) (string, *tidcommon.ServiceError) {
	properties, err := cmodels.DeserializePropertiesFromJSON(stored)
	if err != nil || len(properties) == 0 {
		return stored, nil
	}
	value, err := properties[0].GetValue()
	if err != nil {
		logger.Error(ctx, "Failed to open a sealed value", log.Error(err))
		return "", &tidcommon.InternalServerError
	}
	return value, nil
}
