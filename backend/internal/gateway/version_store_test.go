// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/deployment"
	"github.com/thunder-id/thunderid/tests/mocks/database/providermock"
)

type VersionStoreTestSuite struct {
	suite.Suite
	providerMock *providermock.DBProviderInterfaceMock
	dbClientMock *providermock.DBClientInterfaceMock
	store        *versionStore
}

func TestVersionStoreTestSuite(t *testing.T) {
	suite.Run(t, new(VersionStoreTestSuite))
}

func (s *VersionStoreTestSuite) SetupTest() {
	s.providerMock = providermock.NewDBProviderInterfaceMock(s.T())
	s.dbClientMock = providermock.NewDBClientInterfaceMock(s.T())
	s.store = &versionStore{dbProvider: s.providerMock}
	s.providerMock.On("GetConfigDBClient").Return(s.dbClientMock, nil).Maybe()
}

// A capture is placed in order by the statement itself, scoped to the deployment, and keeps its hash,
// its name and who it was captured for.
func (s *VersionStoreTestSuite) TestAddPlacesTheVersionWithinTheDeployment() {
	s.dbClientMock.On("QueryContext", mock.Anything, queryInsertVersion, mock.Anything, "abc123", "Spring",
		"docs", "sealed", "note", "0", "u-1", storeDeploymentID, storeDeploymentID).
		Return([]map[string]interface{}{{"seq": int64(3)}}, nil).Once()

	v, err := s.store.Add(scoped(),
		Version{Hash: "abc123", Name: "Spring", Note: "note", Resources: "docs", variables: "sealed",
			CreatedBy: &Actor{ID: "u-1", Name: "alice"}})

	s.Require().NoError(err)
	s.Equal(3, v.Seq)
	s.Equal("abc123", v.Hash)
	s.Equal("Spring", v.Name)
	s.Equal("docs", v.Resources)
	s.Equal(&Actor{ID: "u-1", Name: "alice"}, v.CreatedBy)
	s.Empty(v.variables, "a capture's answer carried its sealed values")
}

// A version is settled by one statement that matches its number and hash within the deployment; a
// version with neither is not settled.
func (s *VersionStoreTestSuite) TestSettleKeepsTheVersionWithItsHash() {
	s.dbClientMock.On("ExecuteContext", mock.Anything, querySettleVersion, 4, "fff999", storeDeploymentID).
		Return(int64(1), nil).Once()
	s.dbClientMock.On("ExecuteContext", mock.Anything, querySettleVersion, 4, "eee888", storeDeploymentID).
		Return(int64(0), nil).Once()
	s.dbClientMock.On("ExecuteContext", mock.Anything, querySettleVersion, 5, "ddd777", storeDeploymentID).
		Return(int64(0), errors.New("database is down")).Once()

	settled, err := s.store.Settle(scoped(), 4, "fff999")
	s.Require().NoError(err)
	s.True(settled)

	settled, err = s.store.Settle(scoped(), 4, "eee888")
	s.Require().NoError(err)
	s.False(settled)

	_, err = s.store.Settle(scoped(), 5, "ddd777")
	s.Error(err)
}

// The current version is replaced by one statement scoped to the deployment; nothing replaced means
// there is no current version to replace.
func (s *VersionStoreTestSuite) TestReplaceCurrentUpdatesTheNewestVersionInPlace() {
	s.dbClientMock.On("QueryContext", mock.Anything, queryReplaceCurrentVersion, "fff999", "", "docs", "",
		"", nil, storeDeploymentID, storeDeploymentID, storeDeploymentID, storeDeploymentID).
		Return([]map[string]interface{}{{"seq": int64(4)}}, nil).Once()
	s.dbClientMock.On("QueryContext", mock.Anything, queryReplaceCurrentVersion, "eee888", "", "docs", "",
		"", nil, storeDeploymentID, storeDeploymentID, storeDeploymentID, storeDeploymentID).
		Return([]map[string]interface{}{}, nil).Once()

	replaced, err := s.store.ReplaceCurrent(scoped(), Version{Hash: "fff999", Resources: "docs"})
	s.Require().NoError(err)
	s.Equal(4, replaced.Seq)
	s.True(replaced.Current)
	none, err := s.store.ReplaceCurrent(scoped(), Version{Hash: "eee888", Resources: "docs"})
	s.Require().NoError(err)
	s.Nil(none)
}

// A prefix is looked up within the deployment, and at most two versions are read back.
func (s *VersionStoreTestSuite) TestFindLooksUpAHashPrefix() {
	s.dbClientMock.On("QueryContext", mock.Anything, queryFindVersions, "abc1234%", storeDeploymentID).
		Return([]map[string]interface{}{{"seq": int64(5)}, {"seq": int64(2)}}, nil).Once()

	found, err := s.store.Find(scoped(), "abc1234")

	s.Require().NoError(err)
	s.Equal([]int{5, 2}, found)
}

func (s *VersionStoreTestSuite) TestReadsAreDeploymentScoped() {
	s.dbClientMock.On("QueryContext", mock.Anything, queryListVersions, storeDeploymentID).
		Return([]map[string]interface{}{{"seq": int64(3), "is_current": "2", "created_by": "u-1",
			"created_by_name": "alice"}, {"seq": int64(2), "is_current": "1"},
			{"seq": int64(1), "is_current": "0"}}, nil).Once()
	s.dbClientMock.On("QueryContext", mock.Anything, queryGetVersion, 2, storeDeploymentID).
		Return([]map[string]interface{}{{"seq": int64(2), "resources": "docs", "variables": "sealed",
			"created_by": "u-2"}}, nil).Once()
	s.dbClientMock.On("QueryContext", mock.Anything, queryGetVersion, 9, storeDeploymentID).
		Return([]map[string]interface{}{}, nil).Once()
	s.dbClientMock.On("QueryContext", mock.Anything, queryLatestVersion, storeDeploymentID).
		Return([]map[string]interface{}{{"latest": int64(2)}}, nil).Once()

	listed, err := s.store.List(scoped())
	s.Require().NoError(err)
	s.Require().Len(listed, 3)
	s.True(listed[0].Current, "a version kept as it is was not read as current")
	s.True(listed[1].Current)
	s.False(listed[2].Current)
	s.Equal(&Actor{ID: "u-1"}, listed[0].CreatedBy)
	s.Nil(listed[1].CreatedBy, "a version captured for no one names someone")

	v, err := s.store.Get(scoped(), 2)
	s.Require().NoError(err)
	s.Equal("sealed", v.variables)
	s.Equal(&Actor{ID: "u-2"}, v.CreatedBy)

	absent, err := s.store.Get(scoped(), 9)
	s.Require().NoError(err)
	s.Nil(absent)

	latest, err := s.store.Latest(scoped())
	s.Require().NoError(err)
	s.Equal(2, latest)
}

// manifestNaming is a stored manifest with one entry per state, each naming its own source.
func manifestNaming(deployed, failed, removed string) string {
	manifest, err := manifestOf([]MasterEntry{
		{Key: "organization_unit/ou-a", ResourceType: "organization_unit", ID: "ou-a", State: EntryDeployed,
			SourceVersion: deployed},
		{Key: "organization_unit/ou-b", ResourceType: "organization_unit", ID: "ou-b", State: EntryFailed,
			SourceVersion: failed},
		{Key: "organization_unit/ou-c", ResourceType: "organization_unit", ID: "ou-c", State: EntryRemoved,
			SourceVersion: removed},
	})
	if err != nil {
		panic(err)
	}
	return manifest
}

// Pruning removes the versions past the bound that no gateway holds or could revert to, except one a kept
// master records a deployed resource as coming from. A refused or removed resource's source keeps nothing.
func (s *VersionStoreTestSuite) TestPruneKeepsOnlyTheVersionsDeployedResourcesCameFrom() {
	s.dbClientMock.On("QueryContext", mock.Anything, queryPrunableVersions, 4,
		storeDeploymentID, storeDeploymentID, storeDeploymentID).
		Return([]map[string]interface{}{{"seq": int64(1), "hash": "h1"}, {"seq": int64(2), "hash": "h2"},
			{"seq": int64(3), "hash": "h3"}, {"seq": int64(4), "hash": "h4"}}, nil).Once()
	s.expectMastersMark(2, 3)
	s.dbClientMock.On("QueryContext", mock.Anything, queryMasterManifests, storeDeploymentID).
		Return([]map[string]interface{}{{"manifest": manifestNaming("h1", "h2", "h3")},
			{"manifest": ""}}, nil).Once()
	for _, version := range []struct {
		seq  int
		hash string
	}{{2, "h2"}, {3, "h3"}, {4, "h4"}} {
		s.dbClientMock.On("ExecuteContext", mock.Anything, queryPruneVersion, version.seq, version.hash,
			storeDeploymentID, storeDeploymentID, storeDeploymentID).Return(int64(1), nil).Once()
	}

	s.Require().NoError(s.store.Prune(scoped(), 4))

	s.dbClientMock.AssertNotCalled(s.T(), "ExecuteContext", mock.Anything, queryPruneVersion, 1, "h1",
		storeDeploymentID, storeDeploymentID, storeDeploymentID)
	s.Require().NoError(s.store.Prune(scoped(), 0), "nothing to prune below the bound")
}

// A manifest that cannot be read stops the pruning: a version it names could otherwise go.
func (s *VersionStoreTestSuite) TestPruneRemovesNothingWhenAMasterCannotBeRead() {
	s.dbClientMock.On("QueryContext", mock.Anything, queryPrunableVersions, 4,
		storeDeploymentID, storeDeploymentID, storeDeploymentID).
		Return([]map[string]interface{}{{"seq": int64(1), "hash": "h1"}}, nil).Once()
	s.expectMastersMark(1, 1)
	s.dbClientMock.On("QueryContext", mock.Anything, queryMasterManifests, storeDeploymentID).
		Return([]map[string]interface{}{{"manifest": "not json"}}, nil).Once()

	s.Error(s.store.Prune(scoped(), 4))
	s.dbClientMock.AssertNotCalled(s.T(), "ExecuteContext", mock.Anything, queryPruneVersion,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// The masters are read once while they and the listed versions stay as they are: a pass that kept every
// listed version would keep them again. A master written or removed since has them read again.
func (s *VersionStoreTestSuite) TestPruneReadsTheMastersAgainOnlyOnceSomethingChanged() {
	listed := []map[string]interface{}{{"seq": int64(1), "hash": "h1"}}
	s.dbClientMock.On("QueryContext", mock.Anything, queryPrunableVersions, 4,
		storeDeploymentID, storeDeploymentID, storeDeploymentID).Return(listed, nil).Times(3)
	s.expectMastersMark(2, 3)
	s.expectMastersMark(2, 3)
	s.expectMastersMark(2, 5)
	s.dbClientMock.On("QueryContext", mock.Anything, queryMasterManifests, storeDeploymentID).
		Return([]map[string]interface{}{{"manifest": manifestNaming("h1", "", "")}}, nil).Twice()

	s.Require().NoError(s.store.Prune(scoped(), 4))
	s.Require().NoError(s.store.Prune(scoped(), 4), "nothing changed, so the masters are not read again")
	s.Require().NoError(s.store.Prune(scoped(), 4), "a master was written, so they are read again")

	s.dbClientMock.AssertNumberOfCalls(s.T(), "QueryContext", 8)
	s.dbClientMock.AssertNotCalled(s.T(), "ExecuteContext", mock.Anything, queryPruneVersion,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// expectMastersMark answers the next count of the deployment's masters and the sum of their numbers.
func (s *VersionStoreTestSuite) expectMastersMark(masters, numbers int64) {
	s.dbClientMock.On("QueryContext", mock.Anything, queryMastersMark, storeDeploymentID).
		Return([]map[string]interface{}{{"masters": masters, "numbers": numbers}}, nil).Once()
}

// With nothing past the bound to prune, the masters are not read.
func (s *VersionStoreTestSuite) TestPruneReadsNoMasterWhenNothingIsPrunable() {
	s.dbClientMock.On("QueryContext", mock.Anything, queryPrunableVersions, 4,
		storeDeploymentID, storeDeploymentID, storeDeploymentID).Return([]map[string]interface{}{}, nil).Once()

	s.Require().NoError(s.store.Prune(scoped(), 4))
	s.dbClientMock.AssertNotCalled(s.T(), "QueryContext", mock.Anything, queryMasterManifests, mock.Anything)
}

// A row an earlier build wrote holds no master and no partial apply: it reads as the version held
// whole, with no master to revert to.
func (s *VersionStoreTestSuite) TestAppliedStateRecordedBeforeMastersReadsAsWhole() {
	s.dbClientMock.On("QueryContext", mock.Anything, queryGetAppliedVersion, "gw-1", storeDeploymentID).
		Return([]map[string]interface{}{{"applied_seq": int64(2), "previous_seq": int64(1), "applied_hash": "abc123",
			"previous_hash": "def456", "applied_by": nil, "held_values": nil, "complete": nil,
			"master_seq": nil, "master_hash": nil, "previous_master_seq": nil, "resources_held": nil,
			"resources_total": nil}}, nil).Once()

	held, err := s.store.GetApplied(scoped(), "gw-1")

	s.Require().NoError(err)
	s.True(held.Complete, "a row without complete reads as partly applied")
	s.Equal([4]int{0, 0, 0, 0}, [4]int{held.MasterSeq, held.PreviousMasterSeq, held.ResourcesHeld,
		held.ResourcesTotal})
	s.Empty(held.Master)
	s.Equal([2]int{2, 1}, [2]int{held.AppliedVersion, held.PreviousVersion})
	s.Nil(held.AppliedBy)
}

func (s *VersionStoreTestSuite) TestAppliedStateIsReadWrittenAndForgotten() {
	s.dbClientMock.On("QueryContext", mock.Anything, queryGetAppliedVersion, "gw-1", storeDeploymentID).
		Return([]map[string]interface{}{{"applied_seq": int64(2), "previous_seq": nil, "applied_hash": "abc123",
			"previous_hash": nil, "applied_by": "u-1", "held_values": `{"secrets":{}}`, "complete": int64(0),
			"master_seq": int64(4), "master_hash": "mmm", "previous_master_seq": int64(2),
			"resources_held": int64(1), "resources_total": int64(3)}}, nil).Once()
	s.dbClientMock.On("QueryContext", mock.Anything, queryGetAppliedVersion, "gw-2", storeDeploymentID).
		Return([]map[string]interface{}{}, nil).Once()
	s.dbClientMock.On("ExecuteContext", mock.Anything, queryUpsertAppliedVersion, "gw-1", 3, 2, "u-2",
		storeDeploymentID, 3, "abc123", storeDeploymentID, 2, "tok", `{"variables":{}}`, false, 4, "mmm", 2, 1, 3).
		Return(int64(1), nil).Once()
	s.dbClientMock.On("ExecuteContext", mock.Anything, queryUpsertAppliedVersion, "gw-1", 1, nil, nil,
		storeDeploymentID, 1, "def456", storeDeploymentID, 0, "tok", nil, true, nil, nil, nil, 0, 0).
		Return(int64(1), nil).Once()
	s.dbClientMock.On("ExecuteContext", mock.Anything, queryDeleteAppliedVersion, "gw-1",
		storeDeploymentID).Return(int64(1), nil).Once()

	held, err := s.store.GetApplied(scoped(), "gw-1")
	s.Require().NoError(err)
	s.Equal(2, held.AppliedVersion)
	s.Equal("abc123", held.Applied)
	s.Zero(held.PreviousVersion, "a NULL previous version reads as none")
	s.Empty(held.Previous)
	s.Equal(&Actor{ID: "u-1"}, held.AppliedBy, "the name was stored")
	s.Equal(`{"secrets":{}}`, held.heldValues, "the values held at the apply were not read")
	s.False(held.Complete)
	s.Equal([4]int{4, 2, 1, 3}, [4]int{held.MasterSeq, held.PreviousMasterSeq, held.ResourcesHeld,
		held.ResourcesTotal})
	s.Equal("mmm", held.Master)

	nothing, err := s.store.GetApplied(scoped(), "gw-2")
	s.Require().NoError(err)
	s.Nil(nothing)

	s.Require().NoError(s.store.SetApplied(scoped(), "gw-1", 3, "abc123", 2, 2, &Actor{ID: "u-2"},
		`{"variables":{}}`, "tok", appliedState{masterSeq: 4, master: "mmm", previousMasterSeq: 2, held: 1, total: 3}),
		"an actor is stored by id")
	s.Require().NoError(s.store.SetApplied(scoped(), "gw-1", 1, "def456", 0, 0, nil, "", "tok",
		appliedState{complete: true}),
		"no previous and no actor are stored as NULL")
	s.Require().NoError(s.store.DeleteApplied(scoped(), "gw-1"))
}

// Nothing recorded means either the version was removed while it was applied, or another apply to the
// gateway finished first, and the store says which.
func (s *VersionStoreTestSuite) TestAnUnrecordedApplySaysWhy() {
	s.dbClientMock.On("ExecuteContext", mock.Anything, queryUpsertAppliedVersion, "gw-1", 3, 2, nil,
		storeDeploymentID, 3, "abc123", storeDeploymentID, 2, "tok", nil, true, nil, nil, nil, 0, 0).
		Return(int64(0), nil).Times(3)
	s.dbClientMock.On("QueryContext", mock.Anything, queryGetVersion, 3, storeDeploymentID).
		Return([]map[string]interface{}{}, nil).Once()
	s.dbClientMock.On("QueryContext", mock.Anything, queryGetVersion, 3, storeDeploymentID).
		Return([]map[string]interface{}{{"seq": int64(3), "hash": "abc123", "resources": "", "note": ""}}, nil).Once()
	s.dbClientMock.On("QueryContext", mock.Anything, queryGetVersion, 3, storeDeploymentID).
		Return([]map[string]interface{}{{"seq": int64(3), "hash": "fff999", "resources": "", "note": ""}}, nil).Once()

	whole := appliedState{complete: true}
	s.ErrorIs(s.store.SetApplied(scoped(), "gw-1", 3, "abc123", 2, 2, nil, "", "tok", whole), errVersionRemoved)
	s.ErrorIs(s.store.SetApplied(scoped(), "gw-1", 3, "abc123", 2, 2, nil, "", "tok", whole), errAppliedChanged)
	s.ErrorIs(s.store.SetApplied(scoped(), "gw-1", 3, "abc123", 2, 2, nil, "", "tok", whole), errVersionRemoved,
		"a version replaced as current while it was applied was recorded")
}

// What a gateway was set to leave alone before masters were recorded is read, and forgotten with the
// gateway, within the deployment.
func (s *VersionStoreTestSuite) TestExclusionsAreReadAndForgotten() {
	s.dbClientMock.On("QueryContext", mock.Anything, queryGetExcluded, "gw-1", storeDeploymentID).
		Return([]map[string]interface{}{{"resource_key": "organization_unit/ou-a",
			"resource_type": "organization_unit", "resource_id": "ou-a", "resource_name": nil, "once": false}},
			nil).Once()
	s.dbClientMock.On("ExecuteContext", mock.Anything, queryDeleteExcluded, "gw-1", storeDeploymentID).
		Return(int64(1), nil).Once()

	excluded, err := s.store.GetExcluded(scoped(), "gw-1")
	s.Require().NoError(err)
	s.Equal([]excludedResource{{Key: "organization_unit/ou-a", Type: "organization_unit", ID: "ou-a"}}, excluded)
	s.Require().NoError(s.store.DeleteExcluded(scoped(), "gw-1"))
}

func (s *VersionStoreTestSuite) TestEveryCallReportsAFailure() {
	failure := errors.New("database is down")
	s.dbClientMock.On("QueryContext", mock.Anything, mock.Anything, mock.Anything).Return(nil, failure).Maybe()
	s.dbClientMock.On("QueryContext", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil, failure).Maybe()
	s.dbClientMock.On("QueryContext", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil, failure).Maybe()
	s.dbClientMock.On("QueryContext", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil, failure).Maybe()
	s.dbClientMock.On("QueryContext", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything).Return(nil, failure).Maybe()
	s.dbClientMock.On("ExecuteContext", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything).Return(int64(0), failure).Maybe()
	s.dbClientMock.On("ExecuteContext", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything).Return(int64(0), failure).Maybe()
	s.dbClientMock.On("ExecuteContext", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).Return(int64(0), failure).Maybe()
	recordArgs := make([]interface{}, 19)
	for i := range recordArgs {
		recordArgs[i] = mock.Anything
	}
	s.dbClientMock.On("ExecuteContext", recordArgs...).Return(int64(0), failure).Maybe()
	s.dbClientMock.On("ExecuteContext", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(int64(0), failure).Maybe()
	s.dbClientMock.On("ExecuteContext", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything).Return(int64(0), failure).Maybe()
	s.dbClientMock.On("ExecuteContext", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything).Return(int64(0), failure).Maybe()
	s.dbClientMock.On("ExecuteContext", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(int64(0), failure).Maybe()

	ctx := scoped()
	_, err := s.store.Add(ctx, Version{})
	s.Error(err)
	_, err = s.store.ReplaceCurrent(ctx, Version{})
	s.Error(err)
	_, err = s.store.Find(ctx, "abc1234")
	s.Error(err)
	_, err = s.store.List(ctx)
	s.Error(err)
	_, err = s.store.Get(ctx, 1)
	s.Error(err)
	_, err = s.store.Latest(ctx)
	s.Error(err)
	_, err = s.store.GetApplied(ctx, "gw-1")
	s.Error(err)
	s.Error(s.store.Prune(ctx, 1))
	s.Error(s.store.SetApplied(ctx, "gw-1", 1, "def456", 0, 0, nil, "", "tok", appliedState{}))
	s.Error(s.store.DeleteApplied(ctx, "gw-1"))
	_, err = s.store.GetExcluded(ctx, "gw-1")
	s.Error(err)
	s.Error(s.store.DeleteExcluded(ctx, "gw-1"))
}

func (s *VersionStoreTestSuite) TestAProviderFailureIsReported() {
	provider := providermock.NewDBProviderInterfaceMock(s.T())
	provider.On("GetConfigDBClient").Return(nil, errors.New("no database"))
	store := &versionStore{dbProvider: provider}

	_, err := store.List(scoped())
	s.Error(err)
	s.Error(store.DeleteApplied(scoped(), "gw-1"))
}

// Versions, what a gateway runs and what it leaves alone are read in each request's own deployment,
// so one organization never reads another's.
func (s *VersionStoreTestSuite) TestEachRequestIsScopedToItsOwnDeployment() {
	s.dbClientMock.On("QueryContext", mock.Anything, queryListVersions, "org-a").
		Return([]map[string]interface{}{{"seq": int64(1)}}, nil).Once()
	s.dbClientMock.On("QueryContext", mock.Anything, queryListVersions, "org-b").
		Return([]map[string]interface{}{}, nil).Once()
	s.dbClientMock.On("QueryContext", mock.Anything, queryGetAppliedVersion, "gw-1", "org-b").
		Return([]map[string]interface{}{}, nil).Once()
	s.dbClientMock.On("QueryContext", mock.Anything, queryGetExcluded, "gw-1", "org-b").
		Return([]map[string]interface{}{}, nil).Once()
	orgA := deployment.WithID(context.Background(), "org-a")
	orgB := deployment.WithID(context.Background(), "org-b")

	a, err := s.store.List(orgA)
	s.Require().NoError(err)
	b, err := s.store.List(orgB)
	s.Require().NoError(err)
	_, err = s.store.GetApplied(orgB, "gw-1")
	s.Require().NoError(err)
	_, err = s.store.GetExcluded(orgB, "gw-1")
	s.Require().NoError(err)

	s.Len(a, 1)
	s.Empty(b)
}

// A settled version is made current again by one guarded statement; the store reports whether any
// row was changed.
func (s *VersionStoreTestSuite) TestUnsettleRestoresTheCurrentVersionWhenNothingHoldsIt() {
	s.dbClientMock.On("ExecuteContext", mock.Anything, queryUnsettleVersion, 4, "fff999", storeDeploymentID,
		storeDeploymentID, storeDeploymentID, storeDeploymentID).Return(int64(1), nil).Once()
	s.dbClientMock.On("ExecuteContext", mock.Anything, queryUnsettleVersion, 3, "eee888", storeDeploymentID,
		storeDeploymentID, storeDeploymentID, storeDeploymentID).Return(int64(0), nil).Once()
	s.dbClientMock.On("ExecuteContext", mock.Anything, queryUnsettleVersion, 2, "ddd777", storeDeploymentID,
		storeDeploymentID, storeDeploymentID, storeDeploymentID).Return(int64(0), errors.New("database is down")).Once()

	restored, err := s.store.Unsettle(scoped(), 4, "fff999")
	s.Require().NoError(err)
	s.True(restored)
	restored, err = s.store.Unsettle(scoped(), 3, "eee888")
	s.Require().NoError(err)
	s.False(restored)
	_, err = s.store.Unsettle(scoped(), 2, "ddd777")
	s.Error(err)
}
