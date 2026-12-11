// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package testutils

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

// ShareFlowWithChildUnits shares a flow with every organization unit beneath the one that owns it.
func ShareFlowWithChildUnits(flowID string) error {
	body, err := json.Marshal(map[string]interface{}{"childUnits": map[string]interface{}{"mode": "all"}})
	if err != nil {
		return fmt.Errorf("failed to marshal the sharing policy: %w", err)
	}
	req, err := http.NewRequest(http.MethodPost, TestServerURL+"/flows/"+flowID+"/sharing-policies",
		bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("failed to create the sharing policy request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := GetHTTPClient().Do(req)
	if err != nil {
		return fmt.Errorf("sharing policy request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		respBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("sharing the flow with child units failed with status %d: %s", resp.StatusCode, respBody)
	}
	return nil
}

// CreateFlowSharedWithAllUnits creates a flow, in the default organization unit unless it names one, and shares it
// with every organization unit in the deployment. A policy of that reach is created only through an import.
func CreateFlowSharedWithAllUnits(flow Flow) (string, error) {
	if flow.OUID == "" {
		ouID, err := DefaultOUID()
		if err != nil {
			return "", fmt.Errorf("failed to resolve the flow organization unit: %w", err)
		}
		flow.OUID = ouID
	}
	flowID, err := CreateFlow(flow)
	if err != nil {
		return "", err
	}
	if err := ShareFlowWithAllUnits(flowID, flow); err != nil {
		return "", err
	}
	return flowID, nil
}

// ShareFlowWithAllUnits shares an existing flow with every organization unit in the deployment by importing it again
// with the policy. The flow must be owned by a root organization unit.
func ShareFlowWithAllUnits(flowID string, flow Flow) error {
	if flow.OUID == "" {
		ouID, err := DefaultOUID()
		if err != nil {
			return fmt.Errorf("failed to resolve the flow organization unit: %w", err)
		}
		flow.OUID = ouID
	}
	policyID, err := newPolicyID()
	if err != nil {
		return err
	}
	document := map[string]interface{}{
		"id":              flowID,
		"name":            flow.Name,
		"handle":          flow.Handle,
		"flowType":        flow.FlowType,
		"ouId":            flow.OUID,
		"nodes":           flow.Nodes,
		"sharingPolicies": []map[string]interface{}{{"id": policyID, "allUnits": map[string]interface{}{}}},
	}
	if flow.ProjectID != "" {
		document["projectId"] = flow.ProjectID
	}
	if flow.Interceptors != nil {
		document["interceptors"] = flow.Interceptors
	}
	item, err := ImportResourceOutcome("flow", document, true)
	if err != nil {
		return err
	}
	if item.Status != "success" {
		return fmt.Errorf("sharing the flow with all units failed with %s: %s", item.Code, item.Message)
	}
	return nil
}

// newPolicyID returns a random version 4 UUID for a sharing policy an import declares.
func newPolicyID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("failed to generate a policy id: %w", err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:]), nil
}
