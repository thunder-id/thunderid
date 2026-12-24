// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// Against a version, a project's status counts its own changes, what it needs that the gateway lacks,
// and what is shared, apart from another project's and what only another project needs, unless that is
// the organization's own, such as its unit, which stays shared; a gateway holding none of it was deployed
// from none.
func (s *ProjectScopeTestSuite) TestAProjectsStatusCountsEachSection() {
	s.captureDocs(docs(flow("flow-1"))...)

	status, svcErr := s.f.svc.ProjectStatus(context.Background(), "gw-1", "shop", "", "")

	s.Require().Nil(svcErr)
	s.Equal(ProjectState{Versions: []ProjectVersion{}, Pending: 1, Required: 3}, status.Project)
	s.Equal(3, status.Shared.Pending, "what only billing needs was counted as shared, or its unit was not")
	s.Equal([]TypeCount{{"organization_unit", 1}, {"translation", 1}, {"user", 1}}, status.Shared.ByType)
	s.Equal(0, status.Needed.Differing)
}

// Once deployed, the project's resources name the version they came from, and nothing of it is pending.
func (s *ProjectScopeTestSuite) TestADeployedProjectNamesItsVersion() {
	s.captureDocs(docs(flow("flow-1"))...)
	_, svcErr := s.f.svc.Apply(context.Background(), "gw-1", ApplyRequest{Project: "shop"})
	s.Require().Nil(svcErr)
	latest, svcErr := s.f.svc.GetVersion(context.Background(), "latest")
	s.Require().Nil(svcErr)

	status, svcErr := s.f.svc.ProjectStatus(context.Background(), "gw-1", "shop", "", "")

	s.Require().Nil(svcErr)
	s.Equal([]ProjectVersion{{Hash: latest.Hash, Number: latest.Seq, Resources: 1}}, status.Project.Versions)
	s.Equal(0, status.Project.Pending)
	s.Equal(0, status.Project.Required)
	s.Equal(2, status.Shared.Pending, "what the shop deploy left out is still on offer, not the translation it carried")

	billing, svcErr := s.f.svc.ProjectStatus(context.Background(), "gw-1", "billing", "", "")
	s.Require().Nil(svcErr)
	s.Empty(billing.Project.Versions)
	s.Equal(1, billing.Project.Pending)
}

// Against a source gateway, the status counts only what a promotion would send: what the source holds
// as its version has it.
func (s *ProjectScopeTestSuite) TestAgainstASourceOnlyWhatItHoldsCounts() {
	s.captureDocs(docs(flow("flow-1"))...)
	_, svcErr := s.f.svc.Apply(context.Background(), "gw-1", ApplyRequest{Project: "shop"})
	s.Require().Nil(svcErr)

	status, svcErr := s.f.svc.ProjectStatus(context.Background(), scopeTarget, "shop", "gw-1", "")

	s.Require().Nil(svcErr)
	s.Equal(1, status.Project.Pending)
	s.Equal(3, status.Project.Required)
	s.Equal(1, status.Shared.Pending, "the source holds only the translation the shop deploy carried")

	_, svcErr = s.f.svc.Promote(context.Background(), PromoteRequest{SourceGatewayID: "gw-1",
		TargetGatewayID: scopeTarget, Project: "shop"})
	s.Require().Nil(svcErr)
	status, svcErr = s.f.svc.ProjectStatus(context.Background(), scopeTarget, "shop", "gw-1", "")
	s.Require().Nil(svcErr)
	s.Equal(0, status.Project.Pending)
	s.Len(status.Project.Versions, 1)
}

// A needed resource the gateway holds in another form, which other projects use too, is counted apart,
// as a choice.
func (s *ProjectScopeTestSuite) TestANeededResourceHeldInAnotherFormIsDiffering() {
	sharedFlow := projectApp("app-bill-2", "billing", "ou-bill", "flow-1")
	s.captureDocs(append(docs("resource_type: flow\nid: flow-1\nname: old"), sharedFlow)...)
	_, svcErr := s.f.svc.Apply(context.Background(), "gw-1", ApplyRequest{})
	s.Require().Nil(svcErr)
	s.captureDocs(append(docs("resource_type: flow\nid: flow-1\nname: new"), sharedFlow)...)

	status, svcErr := s.f.svc.ProjectStatus(context.Background(), "gw-1", "shop", "", "")

	s.Require().Nil(svcErr)
	s.Equal(1, status.Needed.Differing)
	s.Equal(0, status.Project.Required)
	s.Equal(0, status.Project.Pending)
}

// A changed resource only one project's resources need is that project's pending change, and is not an
// update shared with the other projects.
func (s *ProjectScopeTestSuite) TestWhatOnlyOneProjectNeedsIsItsPendingChange() {
	s.captureDocs(docs(flow("flow-1"))...)
	_, svcErr := s.f.svc.Apply(context.Background(), "gw-1", ApplyRequest{})
	s.Require().Nil(svcErr)
	next := docs(flow("flow-1"))
	next[4] = "resource_type: flow\nid: flow-2\nname: billing login, edited"
	s.captureDocs(next...)

	billing, svcErr := s.f.svc.ProjectStatus(context.Background(), "gw-1", "billing", "", "")
	s.Require().Nil(svcErr)
	s.Equal(1, billing.Project.Pending)
	s.Equal(0, billing.Shared.Pending)
	shop, svcErr := s.f.svc.ProjectStatus(context.Background(), "gw-1", "shop", "", "")
	s.Require().Nil(svcErr)
	s.Equal(0, shop.Project.Pending)
	s.Equal(0, shop.Shared.Pending, "billing's flow was offered to the shop as shared")
}

// referringDocs is the suite's configuration with the given applications referring to one secret.
func referringDocs(apps ...string) []string {
	referring := docs(flow("flow-1"))
	docsOf := map[string]string{
		"app-shop": projectApp("app-shop", "shop", "ou-team", "flow-1"),
		"app-bill": projectApp("app-bill", "billing", "ou-bill", "flow-2"),
	}
	for _, app := range apps {
		for i, doc := range referring {
			if doc == docsOf[app] {
				referring[i] += "client_secret: \"sec:SHOP_SECRET\"\n"
			}
		}
	}
	return referring
}

// A value set on the gateway again since the project was deployed is pending for the project whose
// resource refers to it, until a deploy sends that resource.
func (s *ProjectScopeTestSuite) TestAValueSetAgainIsPendingForTheProjectReferringToIt() {
	ctx := context.Background()
	s.captureDocs(referringDocs("app-shop")...)
	set := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	s.f.client.held = map[string]bool{"SHOP_SECRET": true}
	s.f.client.heldSince = map[string]time.Time{"SHOP_SECRET": set}
	_, svcErr := s.f.svc.Apply(ctx, "gw-1", ApplyRequest{})
	s.Require().Nil(svcErr)
	s.f.client.heldSince["SHOP_SECRET"] = set.Add(time.Minute)

	shop, svcErr := s.f.svc.ProjectStatus(ctx, "gw-1", "shop", "", "")
	s.Require().Nil(svcErr)
	s.Equal(1, shop.Project.Pending, "the value set again was not pending")
	s.True(s.f.client.heldBounded, "the status waited on the gateway with no deadline")
	billing, svcErr := s.f.svc.ProjectStatus(ctx, "gw-1", "billing", "", "")
	s.Require().Nil(svcErr)
	s.Equal(0, billing.Project.Pending)

	_, svcErr = s.f.svc.Apply(ctx, "gw-1", ApplyRequest{Project: "shop"})
	s.Require().Nil(svcErr)
	shop, svcErr = s.f.svc.ProjectStatus(ctx, "gw-1", "shop", "", "")
	s.Require().Nil(svcErr)
	s.Equal(0, shop.Project.Pending, "the value was still pending once deployed")
}

// A value two projects refer to stays pending only for the project not yet deployed: deploying one
// project sends its own resource, and the other project's resource alone is owed the new value.
func (s *ProjectScopeTestSuite) TestASharedValueStaysPendingOnlyWhereItIsNotDeployed() {
	ctx := context.Background()
	s.captureDocs(referringDocs("app-shop", "app-bill")...)
	set := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	s.f.client.held = map[string]bool{"SHOP_SECRET": true}
	s.f.client.heldSince = map[string]time.Time{"SHOP_SECRET": set}
	_, svcErr := s.f.svc.Apply(ctx, "gw-1", ApplyRequest{})
	s.Require().Nil(svcErr)
	s.f.client.heldSince["SHOP_SECRET"] = set.Add(time.Minute)
	pending := func(project string) int {
		status, svcErr := s.f.svc.ProjectStatus(ctx, "gw-1", project, "", "")
		s.Require().Nil(svcErr)
		return status.Project.Pending
	}
	s.Equal(1, pending("shop"))
	s.Equal(1, pending("billing"))

	_, svcErr = s.f.svc.Apply(ctx, "gw-1", ApplyRequest{Project: "shop"})
	s.Require().Nil(svcErr)
	s.Equal(0, pending("shop"), "the deployed project stayed pending for the other project's resource")
	s.Equal(1, pending("billing"), "the project not yet deployed lost the value it is owed")

	_, svcErr = s.f.svc.Apply(ctx, "gw-1", ApplyRequest{Project: "billing"})
	s.Require().Nil(svcErr)
	s.Equal(0, pending("shop"))
	s.Equal(0, pending("billing"), "the value was still pending once both projects were deployed")
}

// A gateway that cannot be asked which values changed still has its status read, from the documents.
func (s *ProjectScopeTestSuite) TestAStatusIsReadWhenTheGatewayCannotBeAsked() {
	ctx := context.Background()
	s.captureDocs(referringDocs("app-shop")...)
	s.f.client.held = map[string]bool{"SHOP_SECRET": true}
	set := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	s.f.client.heldSince = map[string]time.Time{"SHOP_SECRET": set}
	_, svcErr := s.f.svc.Apply(ctx, "gw-1", ApplyRequest{})
	s.Require().Nil(svcErr)
	s.f.client.heldSince["SHOP_SECRET"] = set.Add(time.Minute)
	s.f.client.heldErr = errors.New("the gateway is down")

	shop, svcErr := s.f.svc.ProjectStatus(ctx, "gw-1", "shop", "", "")

	s.Require().Nil(svcErr)
	s.Equal(0, shop.Project.Pending)
}

// A source that runs nothing yet has nothing to promote, so the status says nothing waits rather than
// failing to be read.
func (s *ProjectScopeTestSuite) TestASourceThatRunsNothingHasNothingToPromote() {
	s.captureDocs(docs(flow("flow-1"))...)

	status, svcErr := s.f.svc.ProjectStatus(context.Background(), "gw-1", "shop", scopeTarget, "")

	s.Require().Nil(svcErr)
	s.Equal(0, status.Project.Pending)
	s.Equal(0, status.Project.Required)
	s.Equal(0, status.Shared.Pending)
}

// An unknown project and a promotion to itself are refused.
func (s *ProjectScopeTestSuite) TestRefusals() {
	s.captureDocs(docs(flow("flow-1"))...)
	ctx := context.Background()

	_, svcErr := s.f.svc.ProjectStatus(ctx, "gw-1", "nope", "", "")
	s.Equal(&ErrorProjectNotFound, svcErr)
	_, svcErr = s.f.svc.ProjectStatus(ctx, "gw-1", "shop", "gw-1", "")
	s.Equal(&ErrorPromoteToItself, svcErr)
	_, svcErr = s.f.svc.ProjectStatus(ctx, "gw-9", "shop", "", "")
	s.Equal(&ErrorGatewayNotFound, svcErr)
}

// A version that is no longer kept is listed last, without its number.
func TestAVersionNoLongerKeptGoesLast(t *testing.T) {
	f := newVersionFixture(t)
	svc := f.svc.(*versionService)
	master := &Master{
		Resources: joinBundle([]string{projectApp("a", "shop", "ou", "f"), projectApp("b", "shop", "ou", "f"),
			projectApp("c", "billing", "ou", "f")}),
		Entries: []MasterEntry{
			{Key: "application/a", State: EntryDeployed, SourceVersion: "gone"},
			{Key: "application/b", State: EntryDeployed, SourceVersion: "gone-too"},
			{Key: "application/c", State: EntryDeployed, SourceVersion: "other"},
		},
	}

	versions := svc.projectVersions(context.Background(), "shop", master)

	assert.Equal(t, []ProjectVersion{{Hash: "gone", Resources: 1}, {Hash: "gone-too", Resources: 1}}, versions)
}

// The status names the last write to the project's resources: a deploy, a promotion from another
// gateway, and a rollback, which is reported at its own time and by whom even when it only removed them.
func (s *ProjectScopeTestSuite) TestTheStatusNamesTheLastWrite() {
	alice := withActor(context.Background(), &Actor{ID: "u-1"})
	bob := withActor(context.Background(), &Actor{ID: "u-2"})
	s.captureDocs(docs(flow("flow-1"))...)
	_, svcErr := s.f.svc.Apply(alice, "gw-1", ApplyRequest{Project: "shop"})
	s.Require().Nil(svcErr)

	dev, svcErr := s.f.svc.ProjectStatus(alice, "gw-1", "shop", "", "")
	s.Require().Nil(svcErr)
	s.Equal(actionDeployed, dev.Project.LastAction)
	s.Equal(&Actor{ID: "u-1", Name: "alice"}, dev.Project.DeployedBy)

	_, svcErr = s.f.svc.Promote(bob, PromoteRequest{SourceGatewayID: "gw-1", TargetGatewayID: scopeTarget,
		Project: "shop"})
	s.Require().Nil(svcErr)
	promoted, svcErr := s.f.svc.ProjectStatus(bob, scopeTarget, "shop", "gw-1", "")
	s.Require().Nil(svcErr)
	s.Equal(actionPromoted, promoted.Project.LastAction)
	s.Equal(&Actor{ID: "u-2", Name: "bob"}, promoted.Project.DeployedBy)
	s.Require().NotNil(promoted.Project.DeployedAt)

	_, svcErr = s.f.svc.Revert(alice, scopeTarget, RevertRequest{Project: "shop"})
	s.Require().Nil(svcErr)
	rolledBack, svcErr := s.f.svc.ProjectStatus(alice, scopeTarget, "shop", "gw-1", "")
	s.Require().Nil(svcErr)
	s.Equal(actionRolledBack, rolledBack.Project.LastAction)
	s.Equal(&Actor{ID: "u-1", Name: "alice"}, rolledBack.Project.DeployedBy)
	s.Require().NotNil(rolledBack.Project.DeployedAt)
	s.False(rolledBack.Project.DeployedAt.Before(*promoted.Project.DeployedAt))
	s.Empty(rolledBack.Project.Versions, "the rollback did not remove the project's resources")
}

// A rollback that a later deploy of the project followed is no longer the last write.
func TestALaterDeployFollowsARollback(t *testing.T) {
	rolledAt := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	latest := &Master{Project: "shop", ProjectRevert: true, Entries: []MasterEntry{
		{Key: "application/a", At: rolledAt, By: &Actor{ID: "u-1"}}}}
	master := &Master{Resources: projectApp("a", "shop", "ou", "f"), Entries: []MasterEntry{
		{Key: "application/a", State: EntryDeployed, At: rolledAt.Add(time.Hour), Origin: "dev"}}}

	at, _, action := lastWriteOf("shop", master, latest)

	assert.Equal(t, rolledAt.Add(time.Hour), *at)
	assert.Equal(t, actionPromoted, action)
	at, by, action := lastWriteOf("shop", &Master{}, nil)
	assert.Nil(t, at)
	assert.Nil(t, by)
	assert.Empty(t, action)
}

// Removing one of the project's resources, of any type, is a write to the project: the removed entry keeps
// the project its last document named. Removing a resource of no project is not.
func TestARemovalOfAProjectsResourceIsItsLastWrite(t *testing.T) {
	deployedAt := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	master := &Master{Resources: projectApp("a", "shop", "ou", "f"), Entries: []MasterEntry{
		{Key: "application/a", State: EntryDeployed, At: deployedAt},
		{Key: "agent/ag-1", State: EntryRemoved, Project: "shop", At: deployedAt.Add(time.Hour),
			By: &Actor{ID: "u-2"}},
		{Key: "flow/f-other", State: EntryRemoved, At: deployedAt.Add(2 * time.Hour)},
		{Key: "agent/ag-2", State: EntryRemoved, Project: "billing", At: deployedAt.Add(3 * time.Hour)},
	}}

	at, by, action := lastWriteOf("shop", master, nil)

	assert.Equal(t, deployedAt.Add(time.Hour), *at)
	assert.Equal(t, &Actor{ID: "u-2"}, by)
	assert.Equal(t, actionDeployed, action)
}

// What the gateway holds back is counted apart from what is pending, section by section, so a project
// whose changes an earlier deploy left out still has something to deploy; a shared change only another
// project needs is counted for neither.
func TestHeldBackChangesAreCountedApartFromPending(t *testing.T) {
	change := func(key, section string, heldBack, required bool) Change {
		return Change{Key: key, ResourceType: "application", Change: ChangeAdded, Section: section,
			HeldBack: heldBack, Required: required}
	}
	diff := &Diff{Changes: []Change{
		change("application/own", sectionProject, false, false),
		change("application/own-left-out", sectionProject, true, false),
		change("application/required-left-out", sectionNeeded, true, true),
		change("application/shared", sectionShared, false, false),
		change("application/shared-left-out", sectionShared, true, false),
		change("application/billing-only", sectionShared, true, false),
		{Key: "application/unchanged", Change: ChangeUnchanged, Section: sectionProject, HeldBack: true},
	}}

	status := countSections(diff, nil, "shop", map[string]string{"application/billing-only": "billing"})

	assert.Equal(t, 1, status.Project.Pending)
	assert.Equal(t, 0, status.Project.Required)
	assert.Equal(t, 2, status.Project.HeldBack, "the project's own and required changes left out were not counted")
	assert.Equal(t, 1, status.Shared.Pending)
	assert.Equal(t, 1, status.Shared.HeldBack, "a shared change left out was not counted, or another project's was")
}

// Against a source gateway, a change the target holds back that the source runs is still counted, as held
// back: it is left out of what a promotion sends, not out of what waits there.
func TestAHeldBackChangeTheSourceRunsIsCountedAgainstTheSource(t *testing.T) {
	version := &Version{Resources: joinBundle(unitsOf("ou-a", "ou-b", "ou-c"))}
	source := deployedMaster("v1", "ou-a", "ou-b")
	diff := &Diff{Changes: []Change{
		{Key: "organization_unit/ou-a", ResourceType: "organization_unit", Change: ChangeAdded,
			Section: sectionShared, HeldBack: true},
		{Key: "organization_unit/ou-b", ResourceType: "organization_unit", Change: ChangeAdded, Section: sectionShared},
		{Key: "organization_unit/ou-c", ResourceType: "organization_unit", Change: ChangeAdded, Section: sectionShared},
	}}

	assert.Equal(t, []string{"organization_unit/ou-b"}, promoteSelection(source, version, diff),
		"a promotion sent what the target holds back, or what the source does not run")
	status := countSections(diff, toSet(sourceRuns(source, version, diff, true)), "shop", nil)

	assert.Equal(t, 1, status.Shared.Pending)
	assert.Equal(t, 1, status.Shared.HeldBack, "a held-back change the source runs was not counted")
}
