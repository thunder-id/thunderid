// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/export"
)

// VersionSelectionTestSuite covers what a version captured from a selection is never used for, how
// the deploys after a capture run, and where the default gateway stands when versions are captured from it.
type VersionSelectionTestSuite struct {
	suite.Suite
	f   *versionFixture
	svc *versionService
}

func TestVersionSelectionTestSuite(t *testing.T) {
	suite.Run(t, new(VersionSelectionTestSuite))
}

func (s *VersionSelectionTestSuite) SetupTest() {
	s.f = newVersionFixture(s.T())
	s.svc = s.f.svc.(*versionService)
}

// captureSelection captures a selection as the newest version.
func (s *VersionSelectionTestSuite) captureSelection(ids ...string) *Version {
	s.f.exporter.response = exportOf("", ids...)
	version, svcErr := s.f.svc.Capture(context.Background(),
		CaptureRequest{Selection: &export.ExportRequest{OrganizationUnits: ids}})
	s.Require().Nil(svcErr)
	return version
}

// A version captured from a selection is kept marked as such, and one of the whole configuration is not.
func (s *VersionSelectionTestSuite) TestASelectionVersionIsKeptMarkedPartial() {
	full := s.f.capture(s.T(), "ou-a")
	partial := s.captureSelection("ou-b")

	kept, err := s.f.versions.Get(context.Background(), full.Seq)
	s.Require().NoError(err)
	s.False(kept.partial)
	kept, err = s.f.versions.Get(context.Background(), partial.Seq)
	s.Require().NoError(err)
	s.True(kept.partial)
}

// "latest" is the newest capture of the whole configuration, so a selection captured meanwhile is never
// what an apply of the latest sends.
func (s *VersionSelectionTestSuite) TestLatestIsTheNewestWholeCapture() {
	full := s.f.capture(s.T(), "ou-a")
	partial := s.captureSelection("ou-b")

	for _, ref := range []string{"", latestVersion} {
		resolved, svcErr := s.svc.resolve(context.Background(), ref)
		s.Require().Nil(svcErr)
		s.Equal(full.Seq, resolved.Seq)
	}
	named, svcErr := s.svc.resolve(context.Background(), partial.Hash)
	s.Require().Nil(svcErr)
	s.Equal(partial.Seq, named.Seq, "a selection named by its hash is still applied")
}

// With only selections captured, there is no latest.
func (s *VersionSelectionTestSuite) TestWithOnlySelectionsThereIsNoLatest() {
	s.captureSelection("ou-a")

	_, svcErr := s.svc.resolve(context.Background(), latestVersion)

	s.Equal(&ErrorNoVersions, svcErr)
}

// A run queued behind an apply applies the newest whole capture, not a selection captured since.
func (s *VersionSelectionTestSuite) TestAQueuedRunAppliesTheNewestWholeCapture() {
	full := s.f.capture(s.T(), "ou-a")
	s.captureSelection("ou-b")

	s.svc.applyLatestAgain(context.Background(), "gw-1")

	held, svcErr := s.f.svc.GetApplied(context.Background(), "gw-1")
	s.Require().Nil(svcErr)
	s.Equal(full.Seq, held.AppliedVersion)
	s.Require().Len(s.f.client.sent, 1)
	s.Equal(unit("ou-a"), s.f.client.last().Content)
}

// A queued run with no whole capture to apply is dropped, sending nothing.
func (s *VersionSelectionTestSuite) TestAQueuedRunIsDroppedWhenOnlySelectionsRemain() {
	s.captureSelection("ou-b")

	s.svc.applyLatestAgain(context.Background(), "gw-1")

	s.Empty(s.f.client.sent)
}

// Auto apply names the captured version as "latest" only while it is the newest whole capture.
func (s *VersionSelectionTestSuite) TestAutoApplyIgnoresASelectionCapturedAfterIt() {
	full := s.f.capture(s.T(), "ou-a")
	s.captureSelection("ou-b")

	s.Equal(latestVersion, s.svc.autoApplyRef(context.Background(), full))
}

// A deploy after a capture runs with a deadline, and a panic in it is recovered rather than taking the
// server down.
func (s *VersionSelectionTestSuite) TestABackgroundDeployHasADeadlineAndRecoversAPanic() {
	s.svc.deploys = inlineRunner{}
	var deadline time.Time
	var hasDeadline bool

	s.svc.deployInBackground(context.Background(), func(ctx context.Context) {
		deadline, hasDeadline = ctx.Deadline()
	})
	s.True(hasDeadline)
	s.WithinDuration(time.Now().Add(deployTimeout), deadline, time.Minute)

	s.NotPanics(func() {
		s.svc.deployInBackground(context.Background(), func(context.Context) { panic("boom") })
	})
	// The deploy was counted done, so a stop does not wait for it.
	s.True(s.svc.background.stop())
}

// Stop waits for a deploy that is running, and no deploy starts after it.
func (s *VersionSelectionTestSuite) TestStopWaitsForARunningDeploy() {
	s.svc.deploys = goroutineRunner{}
	started, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	s.svc.deployInBackground(context.Background(), func(context.Context) {
		close(started)
		<-release
	})
	<-started

	go func() {
		s.svc.Stop()
		close(finished)
	}()
	select {
	case <-finished:
		s.Fail("Stop returned while a deploy was running")
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		s.Fail("Stop did not return once the deploy ended")
	}

	ran := false
	s.svc.deployInBackground(context.Background(), func(context.Context) { ran = true })
	time.Sleep(50 * time.Millisecond)
	s.False(ran, "a deploy started after Stop")
}

// Where versions are captured from the default gateway, a promotion naming it as the source is refused:
// it is never deployed to, so it runs no version to promote.
func (s *VersionSelectionTestSuite) TestPromotingFromTheDefaultGatewayIsRefused() {
	second := s.f.gateways.gateways[0]
	second.ID, second.Name = scopeTarget, testProdName
	s.f.gateways.gateways[0].IsDefault = true
	s.f.gateways.gateways = append(s.f.gateways.gateways, second)
	s.svc.pipeline.defaultIsSource = true
	s.f.capture(s.T(), "ou-a")

	_, svcErr := s.f.svc.Promote(context.Background(), PromoteRequest{SourceGatewayID: "gw-1", TargetGatewayID: "gw-2"})

	s.Equal(&ErrorDeployToSource, svcErr)
	s.Empty(s.f.client.sent)
}

// The default gateway cannot be a project's first gateway when versions are captured from it.
func (s *VersionSelectionTestSuite) TestTheDefaultGatewayIsRefusedAsAProjectsFirstGateway() {
	s.svc.projects = &fakeProjects{projects: map[string]string{"shop": "Shop"}}
	s.svc.syncSettings = &sectionStore{}
	s.f.gateways.gateways[0].IsDefault = true
	s.svc.pipeline.defaultIsSource = true
	first := testGatewayID

	_, svcErr := s.f.svc.SetProjectAutoSync(context.Background(), "shop", ProjectAutoSyncRequest{FirstGateway: &first})
	s.Equal(&ErrorDeployToSource, svcErr)

	s.svc.pipeline.defaultIsSource = false
	_, svcErr = s.f.svc.SetProjectAutoSync(context.Background(), "shop", ProjectAutoSyncRequest{FirstGateway: &first})
	s.Nil(svcErr, "another plane may name its default gateway")
}

// A first gateway kept from before the upgrade, naming the default gateway, is no target: the project is
// not synced, rather than refused on every capture.
func (s *VersionSelectionTestSuite) TestAStoredDefaultFirstGatewayIsNoTarget() {
	s.f.gateways.gateways[0].IsDefault = true
	s.svc.pipeline.defaultIsSource = true

	id, svcErr := s.svc.firstGatewayOf(context.Background(), "gw-1")

	s.Nil(svcErr)
	s.Empty(id)
}
