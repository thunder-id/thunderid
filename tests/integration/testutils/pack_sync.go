// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package testutils

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Configuration is authored on the pack's default gateway, the Data Plane, and reaches another gateway
// only as a version the operator captures and deploys. The pack has a second Data Plane for that, the
// staging gateway. PackDeployToStaging is the barrier a test waits on: it captures a version of what
// was authored, supplies the values the version refers to, applies it to the staging gateway and checks
// that the gateway then holds it in full, and reports what stopped it rather than sleeping.

// packSyncPoll is how long a deploy waits before it asks again.
const packSyncPoll = 500 * time.Millisecond

// packVersion is a captured configuration version.
type packVersion struct {
	Hash string `json:"version"`
}

// packApplied is what a gateway holds.
type packApplied struct {
	Applied  string `json:"appliedVersion"`
	Complete bool   `json:"complete"`
}

// packApplyOutcome is the answer of an apply.
type packApplyOutcome struct {
	Recorded bool   `json:"recorded"`
	Complete bool   `json:"complete"`
	Queued   bool   `json:"queued"`
	Code     string `json:"code"`
}

// PackValue is a value a version refers to, which the operator sets on the gateway it is deployed to
// before the apply. A deploy copies none from the default gateway.
type PackValue struct {
	// Name is the name the version refers to the value by.
	Name  string
	Value string
	// Secret sets the value in the gateway's secret store rather than its variables.
	Secret bool
}

// PackGatewayID returns the ID the Control Plane knows a registered gateway by.
func PackGatewayID(cp *PackPlane, name string) (string, error) {
	var gateways []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	status, raw, err := cp.Do(http.MethodGet, "/gateways", nil, &gateways)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("listing the gateways answered %d: %s", status, raw)
	}
	for _, gateway := range gateways {
		if gateway.Name == name {
			return gateway.ID, nil
		}
	}
	return "", fmt.Errorf("the control plane has no gateway named %q: %s", name, raw)
}

// PackDeployToStaging captures a version of the default gateway and deploys it to the staging
// gateway, which holds it in full when this returns. selection names what the version holds, as an
// export request does, and what those resources name comes with them; a nil selection captures every
// resource. values are set on the staging gateway first, since an apply is refused while a value its
// version refers to is missing there.
func PackDeployToStaging(selection map[string]any, values []PackValue) error {
	cp := PackCP()
	gatewayID, err := PackGatewayID(cp, PackStagingGatewayName)
	if err != nil {
		return err
	}

	staging := PackStagingManagement()
	for _, value := range values {
		kind := "variables"
		if value.Secret {
			kind = "secrets"
		}
		status, raw, err := staging.Do(http.MethodPut, "/"+kind+"/"+value.Name, map[string]any{"value": value.Value}, nil)
		if err != nil {
			return err
		}
		if status >= http.StatusBadRequest {
			return fmt.Errorf("setting %s on the staging gateway answered %d: %s", value.Name, status, raw)
		}
	}

	request := map[string]any{}
	if selection != nil {
		request["selection"] = selection
	}
	var captured packVersion
	status, raw, err := cp.Do(http.MethodPost, "/configuration-versions", request, &captured)
	if err != nil {
		return err
	}
	if status != http.StatusCreated && status != http.StatusOK {
		return fmt.Errorf("capturing a version answered %d: %s", status, raw)
	}

	deadline := time.Now().Add(packSyncTimeout)
	lastProblem := "no attempt was made"
	for time.Now().Before(deadline) {
		var outcome packApplyOutcome
		status, raw, err = cp.Do(http.MethodPost, "/gateways/"+gatewayID+"/apply",
			map[string]any{"version": captured.Hash}, &outcome)
		if err != nil {
			return err
		}
		switch {
		case status == http.StatusOK && outcome.Recorded:
			held, err := packAppliedVersion(cp, gatewayID)
			if err != nil {
				return err
			}
			if held.Applied == captured.Hash && held.Complete {
				return nil
			}
			if held.Applied == captured.Hash {
				return fmt.Errorf("the staging gateway holds version %q only in part: %s", captured.Hash, raw)
			}
			lastProblem = fmt.Sprintf("the staging gateway holds version %q, not %q", held.Applied, captured.Hash)
		case status == http.StatusAccepted && outcome.Queued:
			lastProblem = "the apply is queued behind one already running"
		default:
			return fmt.Errorf("applying version %q answered %d: %s", captured.Hash, status, raw)
		}
		time.Sleep(packSyncPoll)
	}
	return fmt.Errorf("the staging gateway did not catch up within %s: %s", packSyncTimeout, lastProblem)
}

// packAppliedVersion reads the version a gateway holds.
func packAppliedVersion(cp *PackPlane, gatewayID string) (packApplied, error) {
	var held packApplied
	status, raw, err := cp.Do(http.MethodGet, "/gateways/"+gatewayID+"/applied-version", nil, &held)
	if err != nil {
		return held, err
	}
	if status != http.StatusOK {
		return held, fmt.Errorf("reading the applied version answered %d: %s", status, raw)
	}
	return held, nil
}

// PackExportVariable is the name a version refers to a resource's value by, for a resource of the type.
func PackExportVariable(resourceType, id, field string) string {
	return ExportVariableName(strings.ToUpper(resourceType), id, field)
}
