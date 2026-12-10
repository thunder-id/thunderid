// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package controlplane

import (
	"encoding/json"
	"net/http"
	"os"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

// A version names the user who captured it: by the id the trusted issuer's token carries, and by the name
// the issuer's user endpoint reports for that id, which the control plane looks up rather than stores.
func (ts *ControlPlaneTestSuite) TestAVersionNamesWhoCapturedIt() {
	type actor struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	var got struct {
		CreatedBy *actor `json:"createdBy"`
	}
	ts.registerSource()
	unit := ts.authorUnit("actor-named")
	version := ts.captureVersion("an operator's capture", map[string]any{"organizationUnits": []string{unit}})

	status, raw := ts.call(http.MethodGet, "/configuration-versions/"+version, nil, &got)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	ts.Require().NotNil(got.CreatedBy, "the version does not name who captured it")
	ts.Equal(testutils.TrustedIssuerAdminSubject, got.CreatedBy.ID)
	ts.Equal(testutils.TrustedIssuerAdminName, got.CreatedBy.Name, "the name was not looked up at the issuer")
}

// A user the issuer signs tokens for but does not know is left out of the version and of the listing:
// their id alone is not given out.
func (ts *ControlPlaneTestSuite) TestAUserTheIssuerDoesNotKnowIsLeftOut() {
	type named struct {
		Version   string          `json:"version"`
		CreatedBy json.RawMessage `json:"createdBy"`
	}
	stranger := os.Getenv(testutils.StrangerTokenEnv)
	ts.Require().NotEmpty(stranger, "the harness exports a token for a user the issuer does not know")
	ts.registerSource()
	unit := ts.authorUnit("actor-stranger")

	var captured named
	status, raw := ts.send(testutils.GetHTTPClientWithToken(stranger), http.MethodPost, "/configuration-versions",
		"application/json", []byte(`{"selection":{"organizationUnits":["`+unit+`"]}}`))
	ts.Require().Contains([]int{http.StatusCreated, http.StatusOK}, status, string(raw))
	ts.Require().NoError(json.Unmarshal(raw, &captured))
	version := captured.Version

	var got named
	status, raw = ts.call(http.MethodGet, "/configuration-versions/"+version, nil, &got)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	ts.Nil(got.CreatedBy, "a user the issuer does not know was given out: %s", string(got.CreatedBy))

	var versions []named
	status, raw = ts.call(http.MethodGet, "/configuration-versions", nil, &versions)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	for _, listed := range versions {
		if listed.Version == version {
			ts.Nil(listed.CreatedBy, "the listing gave out a user the issuer does not know: %s", string(listed.CreatedBy))
			return
		}
	}
	ts.Fail("the version left the listing", "%s", string(raw))
}
