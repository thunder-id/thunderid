// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package projectsettings

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thunder-id/thunderid/internal/openid4vc"
	"github.com/thunder-id/thunderid/internal/system/security"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// scopedFixture holds one settings record in each of two projects, and installs an OU resolver in which "ou-1" is in
// testProjectID, "ou-2" in "proj-2" and "ou-system" is the system organization unit.
type scopedFixture struct {
	svc            *openID4VCSettingsService
	mine, theirs   OpenID4VCSettings
	asOne, asOther context.Context
}

func newScopedFixture(t *testing.T) scopedFixture {
	t.Helper()
	svc, store, _ := newTestService(t, nil)
	f := scopedFixture{
		svc:    svc,
		mine:   OpenID4VCSettings{ID: "p-1", ProjectID: testProjectID, Settings: []byte(validSettings)},
		theirs: OpenID4VCSettings{ID: "p-2", ProjectID: "proj-2", Settings: []byte(validSettings)},
	}
	require.NoError(t, store.CreateSettings(context.Background(), f.mine))
	require.NoError(t, store.CreateSettings(context.Background(), f.theirs))

	openid4vc.SetOUProjectResolver(NewOUResolver(fakeOUs{"ou-1": testProjectID, "ou-2": "proj-2"}, "OU-404"))
	t.Cleanup(openid4vc.ResetProjects)
	f.asOne = security.WithRecordedCaller(context.Background(), "admin-1", "ou-1", []string{"org"})
	f.asOther = security.WithRecordedCaller(context.Background(), "admin-2", "ou-2", []string{"org"})
	return f
}

// A caller reaches the settings record of its own project and none of another's: reading, listing, changing and
// deleting the other's are refused as for a settings record that does not exist.
func TestCallerReachesOnlyItsProjectsSettings(t *testing.T) {
	f := newScopedFixture(t)

	got, svcErr := f.svc.GetSettings(f.asOne, f.mine.ID)
	require.Nil(t, svcErr)
	assert.Equal(t, f.mine.ID, got.ID)
	_, svcErr = f.svc.GetSettings(f.asOne, f.theirs.ID)
	assert.Equal(t, ErrorNotFound.Code, svcErr.Code)

	list, svcErr := f.svc.GetSettingsList(f.asOne, 10, 0)
	require.Nil(t, svcErr)
	require.Len(t, list.OpenID4VCSettings, 1)
	assert.Equal(t, 1, list.TotalResults)
	assert.Equal(t, f.mine.ID, list.OpenID4VCSettings[0].ID)

	byProject, svcErr := f.svc.GetSettingsListByProject(f.asOne, "proj-2", 10, 0)
	require.Nil(t, svcErr)
	assert.Empty(t, byProject.OpenID4VCSettings)

	_, svcErr = f.svc.UpdateSettings(f.asOne, f.theirs.ID,
		UpdateOpenID4VCSettingsRequest{Settings: []byte(validSettings)})
	assert.Equal(t, ErrorNotFound.Code, svcErr.Code)

	// The delete of another project's settings record succeeds as a no-op and leaves it in place.
	require.Nil(t, f.svc.DeleteSettings(f.asOne, f.theirs.ID))
	_, svcErr = f.svc.GetSettings(f.asOther, f.theirs.ID)
	assert.Nil(t, svcErr)
}

// A caller may not create the settings record of a project its organization unit is not in.
func TestCallerCannotCreateAnotherProjectsSettings(t *testing.T) {
	svc, _, _ := newTestService(t, nil)
	openid4vc.SetOUProjectResolver(NewOUResolver(fakeOUs{"ou-1": testProjectID}, "OU-404"))
	t.Cleanup(openid4vc.ResetProjects)
	caller := security.WithRecordedCaller(context.Background(), "admin-1", "ou-1", []string{"org"})

	_, svcErr := svc.CreateSettings(caller, CreateOpenID4VCSettingsRequestWithID{ProjectID: "proj-2",
		Settings: []byte(validSettings)})
	require.NotNil(t, svcErr)
	assert.Equal(t, tidcommon.ErrorUnauthorized.Code, svcErr.Code)

	created, svcErr := svc.CreateSettings(caller, CreateOpenID4VCSettingsRequestWithID{ProjectID: testProjectID,
		Settings: []byte(validSettings)})
	require.Nil(t, svcErr)
	assert.Equal(t, testProjectID, created.ProjectID)
}

// The system organization unit is in every project, and the system permission reaches every project.
func TestSystemCallersReachEveryProject(t *testing.T) {
	f := newScopedFixture(t)
	security.InitDataPlanePermissions("")

	for name, caller := range map[string]context.Context{
		"system organization unit": security.WithRecordedCaller(context.Background(), "root", "ou-system",
			[]string{"org"}),
		"system permission": security.WithRecordedCaller(context.Background(), "root", "ou-1",
			[]string{security.GetSystemRootPermission()}),
	} {
		list, svcErr := f.svc.GetSettingsList(caller, 10, 0)
		require.Nil(t, svcErr, name)
		assert.Len(t, list.OpenID4VCSettings, 2, name)
	}
}

// A caller whose organization unit cannot be read reaches no settings record.
func TestUnreadableOrganizationUnitReachesNoSettings(t *testing.T) {
	f := newScopedFixture(t)
	caller := security.WithRecordedCaller(context.Background(), "admin", "broken", []string{"org"})

	list, svcErr := f.svc.GetSettingsList(caller, 10, 0)
	require.Nil(t, svcErr)
	assert.Empty(t, list.OpenID4VCSettings)
	_, svcErr = f.svc.GetSettings(caller, f.mine.ID)
	assert.Equal(t, ErrorNotFound.Code, svcErr.Code)
}
