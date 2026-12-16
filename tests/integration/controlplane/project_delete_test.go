// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package controlplane

import (
	"fmt"
	"net/http"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

// A project is not deleted while its default gateway, where the configuration is authored, holds a resource
// of it, and is deleted once the resource is gone.
func (ts *ControlPlaneTestSuite) TestAProjectIsNotDeletedWhileTheDefaultGatewayHoldsItsResources() {
	ts.registerSource()
	projectID := uniqueID()
	unitID := uniqueID()
	ts.T().Cleanup(func() { ts.call(http.MethodDelete, "/projects/"+projectID, nil, nil) })
	ts.removeSourceUnit(unitID)
	content := fmt.Sprintf("resource_type: project\nid: %s\nhandle: %s\ndisplayName: Held\n---\n%s",
		projectID, unique("held-project"), unitDocument(unitID, unique("held-unit"))+"projectId: "+projectID+"\n")
	var outcome importOutcome
	status, raw := ts.call(http.MethodPost, "/import", map[string]any{
		"content": content,
		"options": throughDefaultGateway,
	}, &outcome)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	ts.Require().Equal(0, outcome.Summary.Failed, string(raw))
	ts.Require().Equal(projectID, ts.sourceUnitProject(unitID), "the unit is the project's on the default gateway")

	status, raw = ts.call(http.MethodGet, "/projects/"+projectID+"/deletion-check", nil, nil)
	ts.Equal(http.StatusConflict, status, string(raw))
	ts.Contains(string(raw), "PRJ-1013")
	status, raw = ts.call(http.MethodDelete, "/projects/"+projectID, nil, nil)
	ts.Equal(http.StatusConflict, status, string(raw))
	ts.Contains(string(raw), "PRJ-1013")

	status, raw = ts.callAtSource(http.MethodDelete, "/organization-units/"+unitID, nil, nil)
	ts.Require().Equal(http.StatusNoContent, status, string(raw))
	status, raw = ts.call(http.MethodDelete, "/projects/"+projectID, nil, nil)
	ts.Equal(http.StatusNoContent, status, string(raw))
}

// A delete that cannot read the default gateway is refused, rather than deleting a project the gateway may
// still hold resources of.
func (ts *ControlPlaneTestSuite) TestAProjectIsNotDeletedWhileTheDefaultGatewayCannotBeReached() {
	var project struct {
		ID string `json:"id"`
	}
	status, raw := ts.call(http.MethodPost, "/projects",
		map[string]any{"handle": unique("unreached"), "displayName": "Unreached"}, &project)
	ts.Require().Equal(http.StatusCreated, status, string(raw))
	ts.T().Cleanup(func() { ts.call(http.MethodDelete, "/projects/"+project.ID, nil, nil) })
	// Registered after the project's cleanup, so it is removed first and the project's delete then succeeds.
	var gateway struct {
		ID string `json:"id"`
	}
	status, raw = ts.call(http.MethodPost, "/gateways", map[string]any{
		"name": unique("unreached"), "baseUrl": "https://127.0.0.1:1", "isDefault": true,
	}, &gateway)
	ts.Require().Equal(http.StatusCreated, status, string(raw))
	ts.T().Cleanup(func() { ts.call(http.MethodDelete, "/gateways/"+gateway.ID, nil, nil) })

	status, raw = ts.call(http.MethodDelete, "/projects/"+project.ID, nil, nil)
	ts.Equal(http.StatusInternalServerError, status, string(raw))
	ts.Contains(string(raw), "GTW-5001")
	status, raw = ts.call(http.MethodGet, "/projects/"+project.ID, nil, nil)
	ts.Equal(http.StatusOK, status, "the project is kept: %s", raw)
}

// Where projects are optional, a managed type is not removed while the default gateway holds a resource of
// that type in the project. A management API key import carries no operator token, so it cannot list there
// and cannot remove a type while a default gateway is registered.
func (ts *ControlPlaneTestSuite) TestATypeIsNotRemovedWhileTheDefaultGatewayHoldsItsResources() {
	projectsRequired := func(required bool) map[string]any {
		return map[string]any{"project": map[string]any{"required": required}}
	}
	ts.Require().NoError(testutils.PatchDeploymentConfig(projectsRequired(false)))
	// Registered before the restart, so a restart that fails still puts the shared configuration back.
	defer func() {
		ts.Assert().NoError(testutils.PatchDeploymentConfig(projectsRequired(true)))
		ts.Assert().NoError(testutils.RestartServer(), "Failed to restart the control plane after the restore")
	}()
	ts.Require().NoError(testutils.RestartServer(), "Failed to restart the control plane with optional projects")

	ts.registerSource()
	projectID := uniqueID()
	handle := unique("held-type")
	unitID := uniqueID()
	ts.T().Cleanup(func() { ts.call(http.MethodDelete, "/projects/"+projectID, nil, nil) })
	ts.removeSourceUnit(unitID)
	content := fmt.Sprintf("resource_type: project\nid: %s\nhandle: %s\ndisplayName: Held\n"+
		"managedTypes:\n- ou\n- flow\n---\n%s", projectID, handle,
		unitDocument(unitID, unique("held-type-unit"))+"projectId: "+projectID+"\n")
	var outcome importOutcome
	status, raw := ts.call(http.MethodPost, "/import", map[string]any{
		"content": content,
		"options": throughDefaultGateway,
	}, &outcome)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	ts.Require().Equal(0, outcome.Summary.Failed, string(raw))
	ts.Require().Equal(projectID, ts.sourceUnitProject(unitID), "the unit is the project's on the default gateway")

	status, raw = ts.call(http.MethodPut, "/projects/"+projectID,
		map[string]any{"displayName": "Held", "managedTypes": []string{"flow"}}, nil)
	ts.Equal(http.StatusConflict, status, string(raw))
	ts.Contains(string(raw), "PRJ-1016")
	ts.Contains(string(raw), "ou", "the refusal names the type")

	item, err := testutils.ImportResourceOutcome("project", map[string]any{
		"id": projectID, "handle": handle, "displayName": "Held", "managedTypes": []string{"ou"},
	}, true)
	ts.Require().NoError(err)
	ts.Equal("failed", item.Status, "a key import has no token to list the default gateway with")
	ts.Equal("SSE-5000", item.Code)

	var held struct {
		ManagedTypes []string `json:"managedTypes"`
	}
	status, raw = ts.call(http.MethodGet, "/projects/"+projectID, nil, &held)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	ts.ElementsMatch([]string{"ou", "flow"}, held.ManagedTypes, "a refused update changes no type")
}
