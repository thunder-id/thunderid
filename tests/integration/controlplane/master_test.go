// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package controlplane

import (
	"net/http"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

type masterEntry struct {
	Key           string `json:"key"`
	SourceVersion string `json:"sourceVersion"`
	Origin        string `json:"origin"`
	State         string `json:"state"`
	ContentHash   string `json:"contentHash"`
}

type gatewayMaster struct {
	Number    int    `json:"number"`
	Master    string `json:"master"`
	Resources string `json:"resources"`
	Summary   struct {
		Deployed int `json:"deployed"`
		Failed   int `json:"failed"`
		Removed  int `json:"removed"`
	} `json:"summary"`
	Entries []masterEntry `json:"entries"`
}

func (ts *ControlPlaneTestSuite) masterOf(gatewayID string) gatewayMaster {
	ts.T().Helper()
	var held gatewayMaster
	status, raw := ts.call(http.MethodGet, "/gateways/"+gatewayID+"/master", nil, &held)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	return held
}

// Applied to a gateway, a version the Control Plane captured from the default gateway leaves a master that records the
// resource deployed from it, none refused; a later version that dropped the resource leaves it
// recorded removed.
//
// The gateway is shared with the suite's other tests, so the apply sends only the test's own unit,
// which needs no variable or secret: the rest of the configuration is left alone, and the second apply
// removes the unit, leaving the gateway as it found it.
func (ts *ControlPlaneTestSuite) TestApplyingToTheDataPlaneRecordsItsMaster() {
	ts.registerSource()
	gatewayID := ts.registerTarget()
	ouID := ts.authorUnit("mastered")
	key := "organization_unit/" + ouID

	withUnit := ts.captureVersion("with the unit", map[string]any{"organizationUnits": []string{ouID}})
	ts.atSource(func() { ts.Require().NoError(testutils.DeleteOrganizationUnit(ouID)) })
	withoutUnit := ts.captureVersion("without the unit", nil)

	var applied struct {
		Recorded bool   `json:"recorded"`
		Master   string `json:"master"`
		Import   any    `json:"import"`
	}
	status, raw := ts.applyToTarget(gatewayID, map[string]any{
		"version": withUnit, "origin": "control-plane", "selection": []string{key},
	}, &applied)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	ts.Require().True(applied.Recorded, "the apply was not recorded: %s", raw)

	held := ts.masterOf(gatewayID)
	ts.Equal(applied.Master, held.Master)
	ts.Equal(1, held.Number)
	ts.Zero(held.Summary.Failed, "the data plane refused something: %v", applied.Import)
	ts.Zero(held.Summary.Removed)
	ts.Equal(1, held.Summary.Deployed, "more than the selected unit was recorded deployed")
	ts.Contains(held.Resources, ouID)
	ts.Require().Len(held.Entries, 1)
	entry := held.Entries[0]
	ts.Equal(key, entry.Key)
	ts.Equal("deployed", entry.State)
	ts.Equal(withUnit, entry.SourceVersion)
	ts.Equal("control-plane", entry.Origin)
	ts.Len(entry.ContentHash, 64)

	status, raw = ts.applyToTarget(gatewayID,
		map[string]any{"version": withoutUnit, "selection": []string{key}}, &applied)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	ts.Require().True(applied.Recorded, "the apply was not recorded: %s", raw)

	held = ts.masterOf(gatewayID)
	ts.Equal(2, held.Number)
	ts.Zero(held.Summary.Failed, "the data plane refused something: %v", applied.Import)
	ts.Zero(held.Summary.Deployed)
	ts.Equal(1, held.Summary.Removed)
	ts.NotContains(held.Resources, ouID)
	ts.Require().Len(held.Entries, 1)
	ts.Equal(key, held.Entries[0].Key)
	ts.Equal("removed", held.Entries[0].State)
	ts.Equal(withoutUnit, held.Entries[0].SourceVersion)
	ts.Empty(held.Entries[0].ContentHash)
}
