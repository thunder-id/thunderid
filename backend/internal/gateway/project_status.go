// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"sort"
	"time"

	"github.com/thunder-id/thunderid/internal/system/log"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// ProjectStatus is where one project stands on a gateway: the versions its own resources were deployed
// from, and what a deploy scoped to it would change, apart from what it would offer to share.
type ProjectStatus struct {
	Project ProjectState `json:"project"`
	Shared  SharedState  `json:"shared"`
	Needed  NeededState  `json:"needed"`
	// AutoSync is whether a capture deploys the project's changes to its first gateway, and how the
	// last one went.
	AutoSync ProjectAutoSync `json:"autoSync"`
}

// ProjectAutoSync is a project's auto sync: whether it is on, whether that is the deployment's default
// rather than the project's own setting, and the last one run on this node.
type ProjectAutoSync struct {
	Enabled   bool         `json:"enabled"`
	Inherited bool         `json:"inherited"`
	LastRun   *AutoSyncRun `json:"lastRun,omitempty"`
}

// ProjectState is the project's own part of a gateway.
type ProjectState struct {
	// Versions are the versions the project's own resources on the gateway were deployed from, newest
	// first, each with how many of its resources came from it. A gateway holding none has none.
	Versions []ProjectVersion `json:"versions"`
	// Pending counts the project's own changes a deploy scoped to it would send.
	Pending int `json:"pending"`
	// Required counts the changes the project's resources need that the gateway lacks or refused.
	Required int `json:"required"`
	// HeldBack counts the project's own changes, and what they need, that the gateway holds back: an
	// earlier deploy left them out for the deploys after it, so a deploy brings them only when they are
	// selected. They are not pending, but they are still to be deployed.
	HeldBack int `json:"heldBack"`
	// ByType counts the project's own changes by resource type, pending or held back: what the gateway
	// does not run as the version has it.
	ByType []TypeCount `json:"byType"`
	// DeployedAt and DeployedBy are when the project's own resources on the gateway were last written,
	// and by whose apply. A gateway holding none of them has neither.
	DeployedAt *time.Time `json:"deployedAt,omitempty"`
	DeployedBy *Actor     `json:"deployedBy,omitempty"`
	// LastAction is what that last write was: "deployed", "promoted" from another gateway, or
	// "rolledBack" by the project's rollback. A gateway holding none of the project's resources, and
	// never having rolled the project back, has none.
	LastAction string `json:"lastAction,omitempty"`
	// Rollback says whether the project can be rolled back on the gateway.
	Rollback ProjectRollbackState `json:"rollback"`
}

// ProjectRollbackState is whether a project can be rolled back on a gateway, and to which version.
type ProjectRollbackState struct {
	// Available is false while what a rollback returns to holds the project's own resources exactly as
	// the gateway holds them now: there would be nothing to undo.
	Available bool `json:"available"`
	// Changes counts the project's own resources the rollback would write or remove.
	Changes int `json:"changes"`
	// SameVersion marks a rollback to the version the project's resources are on now, which still
	// changes them, as when a resource refused then was applied since, or values changed.
	SameVersion bool `json:"sameVersion,omitempty"`
	// ToVersion is the version the project's own resources were deployed from in the master a rollback
	// returns to, the newest when they came from several. Absent while available, the gateway held none
	// of them then, so a rollback removes them.
	ToVersion *VersionRef `json:"toVersion,omitempty"`
}

// VersionRef names a version: its hash, and its number while it is kept.
type VersionRef struct {
	Hash   string `json:"hash"`
	Number int    `json:"number,omitempty"`
}

// ProjectVersion is a version some of a project's resources on a gateway were deployed from.
type ProjectVersion struct {
	Hash string `json:"hash"`
	// Number is the version's number, absent when the version is no longer kept.
	Number    int `json:"number,omitempty"`
	Resources int `json:"resources"`
}

// SharedState is what belongs to no project that a deploy could share with the gateway.
type SharedState struct {
	Pending int `json:"pending"`
	// HeldBack counts the shared changes the gateway holds back, which a deploy brings only when selected.
	HeldBack int         `json:"heldBack"`
	ByType   []TypeCount `json:"byType"`
}

// TypeCount counts changes of one resource type.
type TypeCount struct {
	ResourceType string `json:"resourceType"`
	Count        int    `json:"count"`
}

// NeededState is what the project's resources need that the gateway holds in another form.
type NeededState struct {
	Differing int `json:"differing"`
}

// ProjectStatus reports where a project stands on a gateway, against what a promotion from another
// gateway would send, or against a version when no source is given.
func (s *versionService) ProjectStatus(ctx context.Context, gatewayID, projectID, sourceGatewayID,
	ref string) (*ProjectStatus, *tidcommon.ServiceError) {
	gw, svcErr := s.gateway(ctx, gatewayID)
	if svcErr != nil {
		return nil, svcErr
	}
	target, sourceMaster, svcErr := s.statusTarget(ctx, gatewayID, sourceGatewayID, ref)
	if svcErr != nil {
		return nil, svcErr
	}
	applied, diff, master, svcErr := s.plan(ctx, gatewayID, target)
	if svcErr != nil {
		return nil, svcErr
	}
	s.markChangedValues(ctx, gw, target, applied, diff)
	held, svcErr := s.heldBack(ctx, gatewayID, nil)
	if svcErr != nil {
		return nil, svcErr
	}
	if _, svcErr := holdBack(diff, nil, nil, held); svcErr != nil {
		return nil, svcErr
	}
	if _, svcErr := s.scope(ctx, projectID, diff, target, master); svcErr != nil {
		return nil, svcErr
	}
	var promotable map[string]bool
	if sourceMaster != nil {
		// What the target holds back but the source runs is counted as held back, not dropped.
		promotable = toSet(sourceRuns(sourceMaster, s.plans.bundle(target.Resources).resources, diff, true))
	}
	status := countSections(diff, promotable, projectID, soleNeeders(s.plans.bundle(target.Resources).resources))
	status.Project.Versions = s.projectVersions(ctx, projectID, master)
	latest, svcErr := s.latestProjectMaster(ctx, gatewayID, projectID)
	if svcErr != nil {
		return nil, svcErr
	}
	status.Project.DeployedAt, status.Project.DeployedBy, status.Project.LastAction = lastWriteOf(projectID,
		master, ownersOf(s.plans.bundle(master.Resources).resources), latest)
	if status.Project.DeployedBy != nil {
		s.names.fill(ctx, status.Project.DeployedBy)
		status.Project.DeployedBy = shown(status.Project.DeployedBy)
	}
	status.AutoSync = s.projectAutoSync(ctx, projectID)
	rollback, ok, svcErr := s.projectRollbackOf(ctx, gatewayID, projectID)
	if svcErr != nil {
		return nil, svcErr
	}
	if ok {
		status.Project.Rollback = rollbackStateOf(projectID, master, rollback.before,
			s.ownersAcross(rollback.before, master),
			s.projectVersions(ctx, projectID, rollback.before), status.Project.Versions)
	}
	return status, nil
}

// statusValuesTimeout bounds asking a gateway which values changed for a status read, well inside the
// server's write timeout, so a gateway that does not answer leaves the status to the documents.
const statusValuesTimeout = 5 * time.Second

// markChangedValues offers as updated each resource that refers to a value set on the gateway again
// since its last apply, as an apply sends it. A gateway that cannot be asked leaves the diff as the
// documents have it.
func (s *versionService) markChangedValues(ctx context.Context, gw *Gateway, target *Version,
	applied *AppliedVersion, diff *Diff) {
	if applied == nil || applied.heldValues == "" {
		return
	}
	key, svcErr := s.reveal(ctx, gw.Key)
	if svcErr != nil {
		s.logger.Warn(ctx, "Failed to open a gateway's key; the status leaves changed values out",
			log.String("gatewayID", gw.ID))
		return
	}
	ctx, cancel := context.WithTimeout(ctx, statusValuesTimeout)
	defer cancel()
	_, changed, err := s.heldValues(ctx, gw, key, s.plans.bundle(target.Resources).referencesOf(), applied)
	if err != nil {
		s.logger.Warn(ctx, "Failed to read which values a gateway holds; the status leaves them out",
			log.String("gatewayID", gw.ID), log.Error(err))
		return
	}
	diff.Changes = markValueChanged(diff.Changes, changed)
}

// rollbackStateOf is what a project's rollback would undo: available only while it changes any of the
// project's own resources, with the version it returns them to.
func rollbackStateOf(projectID string, now, before *Master, owners map[string]string,
	earlier, current []ProjectVersion) ProjectRollbackState {
	state := ProjectRollbackState{Changes: projectChanges(projectID, now, before, owners)}
	if state.Changes == 0 {
		return state
	}
	state.Available = true
	if len(earlier) > 0 {
		state.ToVersion = &VersionRef{Hash: earlier[0].Hash, Number: earlier[0].Number}
		state.SameVersion = len(current) > 0 && current[0].Hash == earlier[0].Hash
	}
	return state
}

// projectChanges counts the project's own resources an earlier master holds otherwise than the gateway
// holds them now: one only one of them holds, one held in another form, and one refused in one and
// accepted in the other. Owners are the projects of the resources of both, as ownersAcross reads them.
func projectChanges(projectID string, now, before *Master, owners map[string]string) int {
	held := func(master *Master) map[string]string {
		states := map[string]string{}
		for _, entry := range master.Entries {
			if entry.State == EntryRemoved || owners[entry.Key] != projectID {
				continue
			}
			states[entry.Key] = string(entry.State) + "/" + entry.ContentHash
		}
		return states
	}
	nowHeld, beforeHeld := held(now), held(before)
	changes := 0
	for key, state := range nowHeld {
		if beforeHeld[key] != state {
			changes++
		}
	}
	for key := range beforeHeld {
		if _, ok := nowHeld[key]; !ok {
			changes++
		}
	}
	return changes
}

// Project actions a status reports the last write as.
const (
	actionDeployed   = "deployed"
	actionPromoted   = "promoted"
	actionRolledBack = "rolledBack"
)

// lastWriteOf is when the project's own resources on the gateway were last written, by whom, and how.
// A write is a promotion when it named the gateway it came from. The project's rollback, when it is the
// last write, is reported at its own time, even when it only removed the project's resources.
// Owners are the projects of the master's resources.
func lastWriteOf(projectID string, master *Master, owners map[string]string, latest *Master) (*time.Time,
	*Actor, string) {
	var last *MasterEntry
	for i := range master.Entries {
		entry := &master.Entries[i]
		if entry.State != EntryDeployed || owners[entry.Key] != projectID || entry.At.IsZero() {
			continue
		}
		if last == nil || entry.At.After(last.At) {
			last = entry
		}
	}
	if latest != nil && latest.ProjectRevert {
		if written := lastWrittenEntry(latest); written != nil && (last == nil || !written.At.Before(last.At)) {
			return timeOf(written.At), copyActor(written.By), actionRolledBack
		}
	}
	if last == nil {
		return nil, nil, ""
	}
	action := actionDeployed
	if last.Origin != "" {
		action = actionPromoted
	}
	return timeOf(last.At), copyActor(last.By), action
}

// lastWrittenEntry is the entry a master's own write recorded last: every entry its apply wrote carries
// the time of that apply, and the rest the times of earlier ones.
func lastWrittenEntry(master *Master) *MasterEntry {
	var last *MasterEntry
	for i := range master.Entries {
		entry := &master.Entries[i]
		if !entry.At.IsZero() && (last == nil || entry.At.After(last.At)) {
			last = entry
		}
	}
	return last
}

func timeOf(at time.Time) *time.Time { return &at }

func copyActor(actor *Actor) *Actor {
	if actor == nil {
		return nil
	}
	copied := *actor
	return &copied
}

// latestProjectMaster is the newest master an apply scoped to the project wrote on the gateway, or nil.
func (s *versionService) latestProjectMaster(ctx context.Context, gatewayID, projectID string) (*Master,
	*tidcommon.ServiceError) {
	masters, err := s.versions.ListMasters(ctx, gatewayID)
	if err != nil {
		s.logger.Error(ctx, "Failed to list the gateway's masters", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	for i := range masters {
		if masters[i].Project == projectID {
			return &masters[i], nil
		}
	}
	return nil, nil
}

// statusTarget is the version a project's status is read against: what a promotion from the source
// gateway would send, with what the source holds, or the version named. A source that runs nothing yet
// has nothing to promote: the status is read against the version named with an empty source master, so
// nothing is counted as waiting, rather than refused as a promotion from it would be.
func (s *versionService) statusTarget(ctx context.Context, gatewayID, sourceGatewayID,
	ref string) (*Version, *Master, *tidcommon.ServiceError) {
	if sourceGatewayID == "" {
		target, svcErr := s.resolve(ctx, ref)
		return target, nil, svcErr
	}
	if sourceGatewayID == gatewayID {
		return nil, nil, &ErrorPromoteToItself
	}
	source, svcErr := s.GetApplied(ctx, sourceGatewayID)
	if svcErr != nil {
		return nil, nil, svcErr
	}
	if source.Applied == "" {
		target, svcErr := s.resolve(ctx, ref)
		return target, &Master{}, svcErr
	}
	master, svcErr := s.GetMaster(ctx, sourceGatewayID)
	if svcErr != nil {
		return nil, nil, svcErr
	}
	target, svcErr := s.resolve(ctx, source.Applied)
	if svcErr != nil {
		return nil, nil, svcErr
	}
	return target, master, nil
}

// countSections counts a scoped diff's changes by section, leaving out what is unchanged or, for a
// promotion, what the source does not hold as the version has it. What the gateway holds back is counted
// apart, as held back rather than pending. What only this project's resources need counts as the
// project's own change; what only another project's need is that project's, and is not counted as
// shared here.
func countSections(diff *Diff, promotable map[string]bool, projectID string, sole map[string]string) *ProjectStatus {
	status := &ProjectStatus{Project: ProjectState{Versions: []ProjectVersion{}},
		Shared: SharedState{ByType: []TypeCount{}}}
	byType, ownByType := map[string]int{}, map[string]int{}
	for _, change := range diff.Changes {
		if change.Change == ChangeUnchanged || (promotable != nil && !promotable[change.Key]) {
			continue
		}
		neededBy := sole[change.Key]
		switch change.Section {
		case sectionProject:
			countChange(&status.Project.Pending, &status.Project.HeldBack, change.HeldBack)
			ownByType[change.ResourceType]++
		case sectionNeeded:
			switch {
			case change.Required:
				countChange(&status.Project.Required, &status.Project.HeldBack, change.HeldBack)
			case neededBy == projectID:
				countChange(&status.Project.Pending, &status.Project.HeldBack, change.HeldBack)
			case !change.HeldBack:
				status.Needed.Differing++
			}
		case sectionShared:
			if neededBy != "" && neededBy != projectID {
				continue
			}
			if change.HeldBack {
				status.Shared.HeldBack++
				continue
			}
			status.Shared.Pending++
			byType[change.ResourceType]++
		}
	}
	status.Shared.ByType = typeCounts(byType)
	status.Project.ByType = typeCounts(ownByType)
	return status
}

// typeCounts lists counts by resource type, the largest first.
func typeCounts(byType map[string]int) []TypeCount {
	counts := make([]TypeCount, 0, len(byType))
	for resourceType, count := range byType {
		counts = append(counts, TypeCount{ResourceType: resourceType, Count: count})
	}
	sort.Slice(counts, func(i, j int) bool {
		a, b := counts[i], counts[j]
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		return a.ResourceType < b.ResourceType
	})
	return counts
}

// projectVersions groups the project's own resources the gateway holds by the version each was deployed
// from, newest first. A version no longer kept goes last, without its number.
func (s *versionService) projectVersions(ctx context.Context, projectID string, master *Master) []ProjectVersion {
	owners := ownersOf(s.plans.bundle(master.Resources).resources)
	counts := map[string]int{}
	for _, entry := range master.Entries {
		if entry.State == EntryDeployed && entry.SourceVersion != "" && owners[entry.Key] == projectID {
			counts[entry.SourceVersion]++
		}
	}
	versions := make([]ProjectVersion, 0, len(counts))
	for hash, count := range counts {
		version := ProjectVersion{Hash: hash, Resources: count}
		found, err := s.versions.Find(ctx, hash)
		if err != nil {
			s.logger.Warn(ctx, "Failed to look for a version a project was deployed from", log.Error(err))
		} else if len(found) > 0 {
			version.Number = found[0]
		}
		versions = append(versions, version)
	}
	sort.Slice(versions, func(i, j int) bool {
		if versions[i].Number != versions[j].Number {
			return versions[i].Number > versions[j].Number
		}
		return versions[i].Hash < versions[j].Hash
	})
	return versions
}

// countChange counts a change as waiting, or as held back when the gateway holds it back.
func countChange(waiting, heldBack *int, held bool) {
	if held {
		*heldBack++
		return
	}
	*waiting++
}
