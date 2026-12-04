// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"fmt"
	"net/http"
	"time"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

// Selecting a child unit sends its parent along when the gateway lacks it, marked as required by the
// child; without dependencies the same selection is refused, naming the parent. Removing the parent
// while the gateway keeps the child is refused too, and removing both goes through: the child's name
// sorts after its parent's, so it is the gateway that sends the child's removal first.
func (ts *GatewayVersionsTestSuite) TestDeployingAUnitBringsItsParent() {
	parent := fmt.Sprintf("needed-%d", time.Now().UnixNano())
	parentID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{Handle: parent, Name: parent})
	ts.Require().NoError(err)
	childID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: parent + "-child", Name: "unit under " + parent, Parent: &parentID})
	ts.Require().NoError(err)
	defer func() {
		_ = testutils.DeleteOrganizationUnit(childID)
		_ = testutils.DeleteOrganizationUnit(parentID)
	}()
	withBoth := ts.capture("a unit under another")
	ts.Require().NoError(testutils.DeleteOrganizationUnit(childID))
	ts.Require().NoError(testutils.DeleteOrganizationUnit(parentID))
	withNeither := ts.capture("without the units")
	parentKey, childKey := "organization_unit/"+parentID, "organization_unit/"+childID

	if child := ts.changeIn(ts.diff(withBoth.Version), childKey); ts.NotNil(child) {
		ts.Equal([]string{parentKey}, child.Needs, "the child does not say it needs its parent")
	}

	ts.Equal(http.StatusConflict, ts.call(http.MethodPost, "/gateways/"+ts.gatewayID+"/apply",
		map[string]any{"version": withBoth.Version, "selection": []string{childKey}, "withDependencies": false},
		nil), "a child was accepted without its parent")
	ts.Equal(http.StatusNotFound, ts.unitStatus(childID), "a refused apply reached the gateway")

	var result applyResult
	ts.Require().Equal(http.StatusOK, ts.call(http.MethodPost, "/gateways/"+ts.gatewayID+"/apply",
		map[string]any{"version": withBoth.Version, "selection": []string{childKey}}, &result))
	ts.True(result.Recorded, "the apply was not recorded: %s", result.Import)
	ts.Equal(http.StatusOK, ts.unitStatus(parentID), "the parent was not sent along")
	ts.Equal(http.StatusOK, ts.unitStatus(childID), "the child was not deployed")
	if sent := ts.changeIn(result.Diff, parentKey); ts.NotNil(sent) {
		ts.True(sent.Selected)
		ts.True(sent.Required, "the parent is not marked as sent for the child")
		ts.Equal(childKey, sent.RequiredBy)
	}
	if sent := ts.changeIn(result.Diff, childKey); ts.NotNil(sent) {
		ts.True(sent.Selected)
		ts.False(sent.Required)
	}

	// The gateway keeps the child, which names the parent, so the parent cannot go alone.
	ts.Equal(http.StatusConflict, ts.call(http.MethodPost, "/gateways/"+ts.gatewayID+"/apply",
		map[string]any{"version": withNeither.Version, "selection": []string{parentKey}}, nil),
		"the parent was removed from under its child")
	ts.Equal(http.StatusOK, ts.unitStatus(parentID), "a refused removal reached the gateway")

	ts.Require().Equal(http.StatusOK, ts.call(http.MethodPost, "/gateways/"+ts.gatewayID+"/apply",
		map[string]any{"version": withNeither.Version, "selection": []string{parentKey, childKey}}, &result))
	ts.True(result.Recorded, "the apply was not recorded: %s", result.Import)
	ts.Equal(http.StatusNotFound, ts.unitStatus(childID))
	ts.Equal(http.StatusNotFound, ts.unitStatus(parentID))
}

// Moving a unit out of its parent and removing the parent in one apply goes through: the parent's
// removal waits for the move, and is sent in a second import once the gateway has accepted it.
func (ts *GatewayVersionsTestSuite) TestRemovingAUnitAMoveFreesGoesAfterTheMove() {
	parent := fmt.Sprintf("freed-%d", time.Now().UnixNano())
	parentID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{Handle: parent, Name: parent})
	ts.Require().NoError(err)
	childHandle, childName := parent+"-child", "unit under "+parent
	childID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: childHandle, Name: childName, Parent: &parentID})
	ts.Require().NoError(err)
	defer func() {
		_ = testutils.DeleteOrganizationUnit(childID)
		_ = testutils.DeleteOrganizationUnit(parentID)
	}()
	underParent := ts.capture("a unit under another")
	ts.Require().NoError(testutils.MoveOrganizationUnitToRoot(childID, childHandle, childName))
	ts.Require().NoError(testutils.DeleteOrganizationUnit(parentID))
	moved := ts.capture("the unit moved out and its parent removed")
	parentKey, childKey := "organization_unit/"+parentID, "organization_unit/"+childID

	// The gateway takes the unit back under its parent.
	var result applyResult
	ts.Require().Equal(http.StatusOK, ts.call(http.MethodPost, "/gateways/"+ts.gatewayID+"/apply",
		map[string]any{"version": underParent.Version, "selection": []string{childKey}}, &result))
	ts.Require().True(result.Recorded, "the apply was not recorded: %s", result.Import)
	ts.Require().Equal(http.StatusOK, ts.unitStatus(parentID))

	ts.Require().Equal(http.StatusOK, ts.call(http.MethodPost, "/gateways/"+ts.gatewayID+"/apply",
		map[string]any{"version": moved.Version, "selection": []string{parentKey, childKey}}, &result),
		"a removal the same apply frees was refused")
	ts.True(result.Recorded, "the apply was not recorded: %s", result.Import)
	ts.Equal(http.StatusNotFound, ts.unitStatus(parentID), "the freed parent was not removed")
	var child map[string]any
	ts.Require().Equal(http.StatusOK, ts.call(http.MethodGet, "/organization-units/"+childID, nil, &child))
	ts.Nil(child["parent"], "the unit was not moved out")
	ts.Contains(string(result.Import), `"operation":"delete"`, "the answer lacks the second import's")
}

// A theme deleted while an application still uses it is removed from the gateway: the application falls
// back to the default theme, so its reference does not keep the theme in place.
func (ts *GatewayVersionsTestSuite) TestRemovingAThemeAnApplicationUsesGoesThrough() {
	suffix := uniqueSuffix()
	ouID := ts.createUnit("themed-" + suffix)
	themeID, err := testutils.ImportResource("theme", map[string]any{
		"handle": "themed-" + suffix, "displayName": "Themed " + suffix,
		"theme": map[string]any{"defaultColorScheme": "light"}}, false)
	ts.Require().NoError(err)
	appID, err := testutils.CreateApplication(testutils.Application{
		Name: "themed-" + suffix, Description: "Themed", OUID: ouID, Embedded: true, ThemeID: themeID})
	ts.Require().NoError(err)
	ts.T().Cleanup(func() {
		ts.tryRemoveManaged("application", appID)
		ts.tryRemoveManaged("theme", themeID)
	})
	withTheme := ts.capture("an application with its theme")
	ts.Require().NoError(testutils.DeleteImportedResource("theme", themeID))
	withoutTheme := ts.capture("the theme deleted")
	appKey, themeKey := "application/"+appID, "theme/"+themeID

	var result applyResult
	ts.Require().Equal(http.StatusOK, ts.call(http.MethodPost, "/gateways/"+ts.gatewayID+"/apply",
		map[string]any{"version": withTheme.Version, "selection": []string{appKey}}, &result))
	ts.Require().True(result.Recorded, "the apply was not recorded: %s", result.Import)
	ts.Require().Equal(http.StatusOK, ts.call(http.MethodGet, "/design/themes/"+themeID, nil, nil),
		"the theme was not sent along with the application")

	ts.Require().Equal(http.StatusOK, ts.call(http.MethodPost, "/gateways/"+ts.gatewayID+"/apply",
		map[string]any{"version": withoutTheme.Version, "selection": []string{themeKey}}, &result),
		"the removal of a theme the application falls back from was refused")
	ts.True(result.Recorded, "the apply was not recorded: %s", result.Import)
	ts.Equal(http.StatusNotFound, ts.call(http.MethodGet, "/design/themes/"+themeID, nil, nil))
	ts.Equal(http.StatusOK, ts.call(http.MethodGet, "/applications/"+appID, nil, nil))
}

// A resource server deleted and created again under the same name, with an action under it, is replaced
// in one apply that selects only the new one: the control plane takes in the old one's removal and has
// the gateway remove it, with its action, before writing the new one, which it would otherwise refuse
// for the name.
func (ts *GatewayVersionsTestSuite) TestAResourceCreatedAgainUnderItsNameIsReplacedInOneApply() {
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	ouID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: "replaced-" + suffix, Name: "replaced-" + suffix})
	ts.Require().NoError(err)
	defer func() { _ = testutils.DeleteOrganizationUnit(ouID) }()
	server := testutils.ResourceServer{Name: "replaced " + suffix, Identifier: "replaced-" + suffix, OUID: ouID}
	actions := []testutils.Action{{Name: "read", Handle: "read"}}
	oldID, err := testutils.CreateResourceServerWithActions(server, actions)
	ts.Require().NoError(err)
	defer func() { _ = testutils.DeleteResourceServerWithChildren(oldID) }()
	withOld := ts.capture("a resource server")
	ts.Require().NoError(testutils.DeleteResourceServerWithChildren(oldID))
	newID, err := testutils.CreateResourceServerWithActions(server, actions)
	ts.Require().NoError(err)
	defer func() { _ = testutils.DeleteResourceServerWithChildren(newID) }()
	withNew := ts.capture("the resource server created again under its name")
	oldKey, newKey := "resource_server/"+oldID, "resource_server/"+newID

	// The gateway takes the old one back, as one that ran the earlier version holds it.
	ts.Require().NoError(testutils.DeleteResourceServerWithChildren(newID))
	ts.applySelecting(withOld.Version, func(key string) bool { return key == oldKey })
	ts.Require().Equal(http.StatusOK, ts.call(http.MethodGet, "/resource-servers/"+oldID, nil, nil))
	if added := ts.changeIn(ts.diff(withNew.Version), newKey); ts.NotNil(added) {
		ts.Equal(oldKey, added.Replaces)
	}

	var result applyResult
	ts.Require().Equal(http.StatusOK, ts.call(http.MethodPost, "/gateways/"+ts.gatewayID+"/apply",
		map[string]any{"version": withNew.Version, "selection": []string{newKey}}, &result))
	ts.True(result.Recorded, "the apply was not recorded: %s", result.Import)
	ts.NotContains(string(result.Import), `"status":"failed"`, "the replacement was refused")
	if removed := ts.changeIn(result.Diff, oldKey); ts.NotNil(removed) {
		ts.True(removed.Selected, "the old one's removal was not taken in")
		ts.Equal(newKey, removed.RequiredBy)
	}
	ts.Equal(http.StatusNotFound, ts.call(http.MethodGet, "/resource-servers/"+oldID, nil, nil),
		"the old resource server was not removed")
	ts.Equal(http.StatusOK, ts.call(http.MethodGet, "/resource-servers/"+newID, nil, nil),
		"the new resource server was not written")
	for _, c := range ts.diff(withNew.Version).Changes {
		if (c.Key == oldKey || c.Key == newKey) && c.Change != "unchanged" {
			ts.Failf("still offered", "%s is still offered as %s", c.Key, c.Change)
		}
	}
}
