// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package importer

import (
	"context"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/thunder-id/thunderid/internal/connection/authzenpdp"
	"github.com/thunder-id/thunderid/internal/connection/httpconnection"
	"github.com/thunder-id/thunderid/internal/entitytype"
	"github.com/thunder-id/thunderid/internal/group"
	"github.com/thunder-id/thunderid/internal/notification"
	ncommon "github.com/thunder-id/thunderid/internal/notification/common"
	"github.com/thunder-id/thunderid/internal/revocation"
	"github.com/thunder-id/thunderid/internal/role"
	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// The shared connection fakes live in service_test.go; the deletes the connection tests reach are
// kept here beside them.

// DeleteIdentityProvider mirrors the real service, which succeeds even when the id is absent.
func (f *fakeIDPService) DeleteIdentityProvider(_ context.Context, idpID string) *tidcommon.ServiceError {
	if v, ok := f.byID[idpID]; ok {
		delete(f.byName, v.Name)
		delete(f.byID, idpID)
	}
	return nil
}

func (f *fakeSenderService) DeleteSender(_ context.Context, id string) *tidcommon.ServiceError {
	if _, ok := f.byID[id]; !ok {
		return &notification.ErrorSenderNotFound
	}
	delete(f.byID, id)
	return nil
}

// The remaining import fakes answer a delete without acting on it. They satisfy the adapters for
// the import tests, which never delete; the deletion tests use the application and connection fakes.

func (f *fakeAuthZENPDPService) DeleteAuthZENPDPConnection(context.Context, string) *tidcommon.ServiceError {
	return nil
}

func (f *fakeFlowService) DeleteFlow(_ context.Context, id string) *tidcommon.ServiceError {
	f.deleted = append(f.deleted, id)
	return nil
}

func (f *fakeThemeService) DeleteTheme(context.Context, string) *tidcommon.ServiceError { return nil }

func (f *fakeLayoutService) DeleteLayout(context.Context, string) *tidcommon.ServiceError { return nil }

func (f *fakeEntityTypeService) DeleteEntityType(
	context.Context, entitytype.TypeCategory, string) *tidcommon.ServiceError {
	return nil
}

func (f *fakeOUService) GetSystemOUID(context.Context) (string, *tidcommon.ServiceError) {
	return "system-ou", nil
}

func (f *fakeOUService) DeleteOrganizationUnit(context.Context, string) *tidcommon.ServiceError {
	return nil
}

func (f *fakeRoleService) DeleteRole(_ context.Context, id string) *tidcommon.ServiceError {
	f.deleted = append(f.deleted, id)
	return f.deleteErr
}

func (f *fakeGroupService) DeleteGroup(context.Context, string) *tidcommon.ServiceError { return nil }

func (f *fakeGroupService) GetDirectGroupMember(
	_ context.Context, _, memberID string) (*group.Member, *tidcommon.ServiceError) {
	if f.lookupErr != nil {
		return nil, f.lookupErr
	}
	for i := range f.held {
		if f.held[i].ID == memberID {
			return &f.held[i], nil
		}
	}
	return nil, nil
}

func (f *fakeGroupService) RemoveGroupMembers(
	_ context.Context, _ string, members []group.Member) (*group.Group, *tidcommon.ServiceError) {
	if f.removeErr != nil {
		return nil, f.removeErr
	}
	f.removed = append(f.removed, members...)
	return &group.Group{}, nil
}

func (f *fakeRoleAssignmentService) GetDirectAssignment(
	_ context.Context, _, ouID, assigneeID string) (*role.RoleAssignmentWithDisplay, *tidcommon.ServiceError) {
	if f.lookupErr != nil {
		return nil, f.lookupErr
	}
	for i := range f.held {
		if f.held[i].OUID == ouID && f.held[i].ID == assigneeID {
			return &f.held[i], nil
		}
	}
	return nil, nil
}

func (f *fakeRoleAssignmentService) ValidateRemoveAssignment(
	_ context.Context, _, ouID, _ string) (*revocation.AccessRevocationTarget, *tidcommon.ServiceError) {
	return &revocation.AccessRevocationTarget{}, f.refused[ouID]
}

// RemoveAssignments records every call, refused or not, so a test sees what was attempted.
func (f *fakeRoleAssignmentService) RemoveAssignments(
	_ context.Context, roleID, ouID string, assignments []role.RoleAssignment) *tidcommon.ServiceError {
	f.removals = append(f.removals, roleAssignmentRemoval{roleID: roleID, ouID: ouID, assignments: assignments})
	return f.removalErr
}

func (f *fakeAgentService) DeleteAgent(_ context.Context, id string) *tidcommon.ServiceError {
	f.deleted = append(f.deleted, id)
	return f.deleteErr
}

func (f *errAgentService) DeleteAgent(context.Context, string) *tidcommon.ServiceError { return nil }

func (f *fakeResourceServerService) DeleteResourceServer(_ context.Context, id string) *tidcommon.ServiceError {
	f.deleted = append(f.deleted, "server:"+id)
	return nil
}

// fakeAuthZENPDPDeleteService holds AuthZEN PDP connections by id, answering a read of one it does
// not hold with nothing, as the real service does.
type fakeAuthZENPDPDeleteService struct {
	authZENPDPAdapter
	byID map[string]*authzenpdp.AuthZENPDPConnection
}

func (f *fakeAuthZENPDPDeleteService) GetAuthZENPDP(
	_ context.Context, id string,
) (*authzenpdp.AuthZENPDPConnection, *tidcommon.ServiceError) {
	return f.byID[id], nil
}

func (f *fakeAuthZENPDPDeleteService) DeleteAuthZENPDPConnection(_ context.Context, id string) *tidcommon.ServiceError {
	delete(f.byID, id)
	return nil
}

func newDeleteTestService(
	appSvc *fakeApplicationService, idpSvc *fakeIDPService, senderSvc *fakeSenderService,
	pdpSvc ...authZENPDPAdapter,
) ImportServiceInterface {
	return newImportService(
		appSvc, idpSvc, senderSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		nil, discardingBus{},
		pdpSvc...,
	)
}

func newAppService(ids ...string) *fakeApplicationService {
	existing := map[string]*providers.Application{}
	for _, id := range ids {
		existing[id] = &providers.Application{ID: id, Name: id}
	}
	return &fakeApplicationService{existing: existing}
}

func deleteOptions() *ImportOptions {
	return &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime}
}

func TestImportResources_DeletesResource(t *testing.T) {
	appSvc := newAppService("app-1", "app-2")
	svc := newDeleteTestService(appSvc, nil, nil)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Deletions: []ResourceDeletion{{ResourceType: resourceTypeApplication, ID: "app-1"}},
		Options:   deleteOptions(),
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, 1, resp.Summary.Deleted)
	assert.Equal(t, 0, resp.Summary.Failed)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, operationDelete, resp.Results[0].Operation)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)

	assert.NotContains(t, appSvc.existing, "app-1")
	assert.Contains(t, appSvc.existing, "app-2", "unrelated resources must be left alone")
}

func TestImportResources_DeleteAbsentResourceIsIdempotent(t *testing.T) {
	svc := newDeleteTestService(newAppService(), nil, nil)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Deletions: []ResourceDeletion{{ResourceType: resourceTypeApplication, ID: "ghost"}},
		Options:   deleteOptions(),
	})

	require.Nil(t, err)
	assert.Equal(t, 0, resp.Summary.Failed)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, "resource already absent", resp.Results[0].Message)
	assert.Equal(t, 0, resp.Summary.Deleted,
		"a resource that was already absent was not removed by this request")
}

func TestImportResources_UpsertAndDeleteInOneRequest(t *testing.T) {
	appSvc := newAppService("old-app")
	svc := newDeleteTestService(appSvc, nil, nil)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content:   "resource_type: application\nid: new-app\nname: New App\n",
		Deletions: []ResourceDeletion{{ResourceType: resourceTypeApplication, ID: "old-app"}},
		Options:   deleteOptions(),
	})

	require.Nil(t, err)
	assert.Equal(t, 1, resp.Summary.Imported)
	assert.Equal(t, 1, resp.Summary.Deleted)
	assert.Equal(t, 0, resp.Summary.Failed)

	assert.Contains(t, appSvc.existing, "new-app")
	assert.NotContains(t, appSvc.existing, "old-app")

	// The upsert has to land before the removal: a request that replaces a resource must have the
	// replacement in place before its predecessor is pruned. Both ids succeed in either order, so
	// the recorded sequence is the only thing that shows the ordering held.
	assert.Equal(t, []string{"create:new-app", "delete:old-app"}, appSvc.sequence)
}

func TestImportResources_DeleteDryRunDoesNotRemove(t *testing.T) {
	appSvc := newAppService("app-1")
	svc := newDeleteTestService(appSvc, nil, nil)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Deletions: []ResourceDeletion{{ResourceType: resourceTypeApplication, ID: "app-1"}},
		DryRun:    true,
		Options:   deleteOptions(),
	})

	require.Nil(t, err)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Contains(t, appSvc.existing, "app-1", "dry run must not delete")
	assert.Equal(t, 0, resp.Summary.Deleted, "a dry run removed nothing, so it counted nothing")
}

func TestImportResources_DeleteRequiresID(t *testing.T) {
	svc := newDeleteTestService(newAppService(), nil, nil)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Deletions: []ResourceDeletion{{ResourceType: resourceTypeApplication}},
		Options:   deleteOptions(),
	})

	require.Nil(t, err)
	assert.Equal(t, 0, resp.Summary.Deleted)
	assert.Equal(t, 1, resp.Summary.Failed)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, ErrorInvalidImportRequest.Code, resp.Results[0].Code)
}

func TestImportResources_DeleteUnsupportedResourceType(t *testing.T) {
	svc := newDeleteTestService(newAppService(), nil, nil)

	// Server configuration has no delete operation in its domain service, a translation cannot be
	// deleted without its adapter, and an unknown type has nothing to delete it with at all.
	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Deletions: []ResourceDeletion{
			{ResourceType: resourceTypeTranslation, ID: "fr-FR"},
			{ResourceType: resourceTypeServerConfig, ID: "oauth"},
			{ResourceType: "nonsense", ID: "x"},
		},
		Options: deleteOptions(),
	})

	require.Nil(t, err)
	assert.Equal(t, 0, resp.Summary.Deleted)
	assert.Equal(t, 3, resp.Summary.Failed)
	for _, result := range resp.Results {
		assert.Equal(t, statusFailed, result.Status)
		assert.Equal(t, ErrorDeleteNotSupported.Code, result.Code)
	}
}

func TestImportResources_DeleteTranslationClearsTheLanguage(t *testing.T) {
	translations := newTranslationAdapterMock(t)
	translations.EXPECT().ClearTranslationOverrides(mock.Anything, "fr-FR").Return(nil).Once()
	svc := newImportService(newAppService(), nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		translations, nil, nil, nil, nil, nil, nil, discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Deletions: []ResourceDeletion{{ResourceType: resourceTypeTranslation, ID: "fr-FR"}},
		Options:   deleteOptions(),
	})

	require.Nil(t, err)
	assert.Equal(t, 1, resp.Summary.Deleted)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
}

func TestImportResources_DeleteTranslationReportsARefusal(t *testing.T) {
	translations := newTranslationAdapterMock(t)
	translations.EXPECT().ClearTranslationOverrides(mock.Anything, "fr-FR").
		Return(&tidcommon.ErrorUnauthorized).Once()
	svc := newImportService(newAppService(), nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		translations, nil, nil, nil, nil, nil, nil, discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Deletions: []ResourceDeletion{{ResourceType: resourceTypeTranslation, ID: "fr-FR"}},
		Options:   deleteOptions(),
	})

	require.Nil(t, err)
	assert.Equal(t, 1, resp.Summary.Failed)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, tidcommon.ErrorUnauthorized.Code, resp.Results[0].Code)
}

func TestImportResources_DeleteUnconfiguredAdapterIsReported(t *testing.T) {
	// The flow adapter is nil, so a flow deletion cannot be served.
	svc := newDeleteTestService(newAppService(), nil, nil)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Deletions: []ResourceDeletion{{ResourceType: resourceTypeFlow, ID: "flow-1"}},
		Options:   deleteOptions(),
	})

	require.Nil(t, err)
	assert.Equal(t, 1, resp.Summary.Failed)
	assert.Equal(t, ErrorDeleteNotSupported.Code, resp.Results[0].Code)
}

func TestImportResources_DeleteConnectionRoutesToOwningService(t *testing.T) {
	idpSvc := &fakeIDPService{
		byID:   map[string]*providers.IDPDTO{"idp-1": {ID: "idp-1", Name: "Google"}},
		byName: map[string]*providers.IDPDTO{"Google": {ID: "idp-1", Name: "Google"}},
	}
	senderSvc := &fakeSenderService{
		byID: map[string]*ncommon.NotificationSenderDTO{"sender-1": {ID: "sender-1", Name: "Twilio"}},
	}
	svc := newDeleteTestService(newAppService(), idpSvc, senderSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Deletions: []ResourceDeletion{
			{ResourceType: resourceTypeConnection, ID: "idp-1"},
			{ResourceType: resourceTypeConnection, ID: "sender-1"},
		},
		Options: deleteOptions(),
	})

	require.Nil(t, err)
	assert.Equal(t, 2, resp.Summary.Deleted)
	assert.Equal(t, 0, resp.Summary.Failed)

	assert.NotContains(t, idpSvc.byID, "idp-1")
	// The identity provider delete succeeds for an unknown id, so the sender must be resolved by
	// ownership rather than by chaining deletes, otherwise this deletion would silently no-op.
	assert.NotContains(t, senderSvc.byID, "sender-1")
}

func TestOrderDeletionsByDependencies_ReversesImportOrder(t *testing.T) {
	ordered := orderDeletionsByDependencies([]ResourceDeletion{
		{ResourceType: resourceTypeOrganizationUnit, ID: "ou"},
		{ResourceType: resourceTypeConnection, ID: "conn"},
		{ResourceType: resourceTypeRole, ID: "role"},
		{ResourceType: resourceTypeApplication, ID: "app"},
	})

	got := make([]string, 0, len(ordered))
	for _, deletion := range ordered {
		got = append(got, deletion.ResourceType)
	}

	// Dependents are removed before the resources they reference.
	assert.Equal(t, []string{
		resourceTypeRole,
		resourceTypeApplication,
		resourceTypeConnection,
		resourceTypeOrganizationUnit,
	}, got)
}

func TestOrderDeletionsByDependencies_RemovesATemplateBetweenItsFlowAndItsOrganizationUnit(t *testing.T) {
	ordered := orderDeletionsByDependencies([]ResourceDeletion{
		{ResourceType: resourceTypeOrganizationUnit, ID: "ou"},
		{ResourceType: resourceTypeNotificationTemplate, ID: "template"},
		{ResourceType: resourceTypeFlow, ID: "flow"},
	})

	got := make([]string, 0, len(ordered))
	for _, deletion := range ordered {
		got = append(got, deletion.ResourceType)
	}

	assert.Equal(t, []string{
		resourceTypeFlow,
		resourceTypeNotificationTemplate,
		resourceTypeOrganizationUnit,
	}, got)
}

func TestOrderDeletionsByDependencies_RemovesAnOrganizationUnitBeforeItsThemeAndLayout(t *testing.T) {
	ordered := orderDeletionsByDependencies([]ResourceDeletion{
		{ResourceType: resourceTypeTheme, ID: "theme"},
		{ResourceType: resourceTypeLayout, ID: "layout"},
		{ResourceType: resourceTypeOrganizationUnit, ID: "ou"},
	})

	assert.Equal(t, resourceTypeOrganizationUnit, ordered[0].ResourceType)
	assert.ElementsMatch(t, []string{resourceTypeTheme, resourceTypeLayout},
		[]string{ordered[1].ResourceType, ordered[2].ResourceType})
}

func TestOrderDeletionsByDependencies_RemovesAnAuthorizationDetailTypeBeforeItsProject(t *testing.T) {
	ordered := orderDeletionsByDependencies([]ResourceDeletion{
		{ResourceType: resourceTypeProject, ID: "project"},
		{ResourceType: resourceTypeAuthorizationDetailType, ID: "type"},
	})

	assert.Equal(t, resourceTypeAuthorizationDetailType, ordered[0].ResourceType)
	assert.Equal(t, resourceTypeProject, ordered[1].ResourceType)
}

func TestOrderDeletionsByDependencies_TakesMembersOffFirst(t *testing.T) {
	ordered := orderDeletionsByDependencies([]ResourceDeletion{
		{ResourceType: resourceTypeUser, ID: "user"},
		{ResourceType: removalTypeRoleAssignment, ID: "role"},
		{ResourceType: resourceTypeRole, ID: "other-role"},
		{ResourceType: removalTypeGroupMember, ID: "group"},
	})

	got := make([]string, 0, len(ordered))
	for _, deletion := range ordered {
		got = append(got, deletion.ResourceType)
	}

	assert.Equal(t, []string{
		removalTypeRoleAssignment,
		removalTypeGroupMember,
		resourceTypeRole,
		resourceTypeUser,
	}, got)
}

func newMemberRemovalTestService(
	roleAssignments *fakeRoleAssignmentService, groups *fakeGroupService) ImportServiceInterface {
	svc := newDeleteTestService(nil, nil, nil).(*importService)
	if roleAssignments != nil {
		svc.roleAssignmentService = roleAssignments
	}
	if groups != nil {
		svc.groupService = groups
	}
	return svc
}

// directlyHeld is a role assigned to user-1 in each of the given organization units.
func directlyHeld(ouIDs ...string) []role.RoleAssignmentWithDisplay {
	held := make([]role.RoleAssignmentWithDisplay, 0, len(ouIDs))
	for _, ouID := range ouIDs {
		held = append(held, role.RoleAssignmentWithDisplay{ID: "user-1", Type: role.AssigneeTypeUser, OUID: ouID})
	}
	return held
}

// Only an assignee that holds the role directly in the named unit is taken off: one deleted since and one in a
// unit the role is no longer shared with have nothing to remove.
func TestImportResources_RemovesOnlyTheAssigneesTheRoleHolds(t *testing.T) {
	held := directlyHeld("ou-1")
	held = append(held, role.RoleAssignmentWithDisplay{ID: "group-1", Type: role.AssigneeTypeGroup, OUID: "ou-2"})
	roleAssignments := &fakeRoleAssignmentService{held: held}
	svc := newMemberRemovalTestService(roleAssignments, nil)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Deletions: []ResourceDeletion{{ResourceType: removalTypeRoleAssignment, ID: "role-1", Members: []RemovedMember{
			{ID: "user-1", Type: "user", OUID: "ou-1"},
			{ID: "deleted", Type: "user", OUID: "ou-1"},
			{ID: "user-1", Type: "user", OUID: "unshared"},
			{ID: "group-1", Type: "group", OUID: "ou-2"},
		}}},
		Options: deleteOptions(),
	})

	require.Nil(t, err)
	assert.Equal(t, 1, resp.Summary.Deleted)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, ImportItemOutcome{ResourceType: removalTypeRoleAssignment, ResourceID: "role-1",
		Operation: operationDelete, Status: statusSuccess}, resp.Results[0])
	assert.Equal(t, []roleAssignmentRemoval{
		{roleID: "role-1", ouID: "ou-1",
			assignments: []role.RoleAssignment{{ID: "user-1", Type: role.AssigneeTypeUser}}},
		{roleID: "role-1", ouID: "ou-2",
			assignments: []role.RoleAssignment{{ID: "group-1", Type: role.AssigneeTypeGroup}}},
	}, roleAssignments.removals)
}

// Every assignee is checked before any is taken off, so a refusal leaves the role as it was.
func TestImportResources_ARefusedAssigneeLeavesTheRoleAsItWas(t *testing.T) {
	roleAssignments := &fakeRoleAssignmentService{held: directlyHeld("ou-1", "ou-2"),
		refused: map[string]*tidcommon.ServiceError{"ou-2": &role.ErrorAssignmentMandated}}
	svc := newMemberRemovalTestService(roleAssignments, nil)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Deletions: []ResourceDeletion{{ResourceType: removalTypeRoleAssignment, ID: "role-1", Members: []RemovedMember{
			{ID: "user-1", Type: "user", OUID: "ou-1"}, {ID: "user-1", Type: "user", OUID: "ou-2"}}}},
		Options: deleteOptions(),
	})

	require.Nil(t, err)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, role.ErrorAssignmentMandated.Code, resp.Results[0].Code)
	assert.Empty(t, roleAssignments.removals, "an assignee was taken off before the refusal was found")
}

// An organization unit's assignees are taken off in as few requests as the role service takes.
func TestImportResources_RemovesAssigneesInBatches(t *testing.T) {
	members := make([]RemovedMember, 0, role.MaxRemovedAssignments+1)
	roleAssignments := &fakeRoleAssignmentService{}
	for i := range role.MaxRemovedAssignments + 1 {
		id := "user-" + strconv.Itoa(i)
		members = append(members, RemovedMember{ID: id, Type: "user", OUID: "ou-1"})
		roleAssignments.held = append(roleAssignments.held,
			role.RoleAssignmentWithDisplay{ID: id, Type: role.AssigneeTypeUser, OUID: "ou-1"})
	}

	resp, err := newMemberRemovalTestService(roleAssignments, nil).ImportResources(context.Background(),
		&ImportRequest{Deletions: []ResourceDeletion{{ResourceType: removalTypeRoleAssignment, ID: "role-1",
			Members: members}}, Options: deleteOptions()})

	require.Nil(t, err)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, roleAssignments.removals, 2)
	assert.Len(t, roleAssignments.removals[0].assignments, role.MaxRemovedAssignments)
	assert.Len(t, roleAssignments.removals[1].assignments, 1)
}

func TestImportResources_RemovesOnlyTheMembersTheGroupHolds(t *testing.T) {
	groups := &fakeGroupService{held: []group.Member{{ID: "user-1", Type: group.MemberTypeUser},
		{ID: "group-2", Type: group.MemberTypeGroup}, {ID: "user-3", Type: group.MemberTypeUser}}}
	svc := newMemberRemovalTestService(nil, groups)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Deletions: []ResourceDeletion{{ResourceType: removalTypeGroupMember, ID: "group-1", Members: []RemovedMember{
			{ID: "user-1", Type: "user"}, {ID: "deleted", Type: "user"}, {ID: "group-2", Type: "group"}}}},
		Options: deleteOptions(),
	})

	require.Nil(t, err)
	assert.Equal(t, 1, resp.Summary.Deleted)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, []group.Member{{ID: "user-1", Type: group.MemberTypeUser},
		{ID: "group-2", Type: group.MemberTypeGroup}}, groups.removed)

	groups = &fakeGroupService{held: []group.Member{{ID: "user-3", Type: group.MemberTypeUser}}}
	resp, err = newMemberRemovalTestService(nil, groups).ImportResources(context.Background(), &ImportRequest{
		Deletions: []ResourceDeletion{{ResourceType: removalTypeGroupMember, ID: "group-1",
			Members: []RemovedMember{{ID: "deleted", Type: "user"}}}},
		Options: deleteOptions(),
	})

	require.Nil(t, err)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Nil(t, groups.removed, "a group no longer holding the member was asked to remove it")
}

func TestImportResources_MemberRemovalOutcomes(t *testing.T) {
	assignee := []RemovedMember{{ID: "user-1", Type: "user", OUID: "ou-1"}}
	cases := []struct {
		name            string
		deletion        ResourceDeletion
		roleAssignments *fakeRoleAssignmentService
		groups          *fakeGroupService
		dryRun          bool
		status          string
		code            string
		message         string
	}{
		{
			name:            "a role already gone has no assignees left to remove",
			deletion:        ResourceDeletion{ResourceType: removalTypeRoleAssignment, ID: "role-1", Members: assignee},
			roleAssignments: &fakeRoleAssignmentService{lookupErr: &role.ErrorRoleNotFound},
			status:          statusSuccess,
			message:         "resource already absent",
		},
		{
			name:     "a group already gone has no members left to remove",
			deletion: ResourceDeletion{ResourceType: removalTypeGroupMember, ID: "group-1", Members: assignee},
			groups:   &fakeGroupService{lookupErr: &group.ErrorGroupNotFound},
			status:   statusSuccess,
			message:  "resource already absent",
		},
		{
			name:     "a removal the group service refuses is reported",
			deletion: ResourceDeletion{ResourceType: removalTypeGroupMember, ID: "group-1", Members: assignee},
			groups: &fakeGroupService{held: []group.Member{{ID: "user-1", Type: group.MemberTypeUser}},
				removeErr: &group.ErrorInvalidMemberID},
			status:  statusFailed,
			code:    group.ErrorInvalidMemberID.Code,
			message: group.ErrorInvalidMemberID.Error.DefaultValue,
		},
		{
			name:     "a deployment without a group service cannot remove members",
			deletion: ResourceDeletion{ResourceType: removalTypeGroupMember, ID: "group-1", Members: assignee},
			status:   statusFailed,
			code:     ErrorDeleteNotSupported.Code,
		},
		{
			name:     "a dry run removes nothing",
			deletion: ResourceDeletion{ResourceType: removalTypeRoleAssignment, ID: "role-1", Members: assignee},
			roleAssignments: &fakeRoleAssignmentService{held: directlyHeld("ou-1"),
				removalErr: &role.ErrorAssignmentMandated},
			dryRun: true,
			status: statusSuccess,
		},
		{
			name:            "a removal names at least one member",
			deletion:        ResourceDeletion{ResourceType: removalTypeRoleAssignment, ID: "role-1"},
			roleAssignments: &fakeRoleAssignmentService{},
			status:          statusFailed,
			code:            ErrorInvalidImportRequest.Code,
		},
		{
			name: "a role's assignee names the unit it was assigned in",
			deletion: ResourceDeletion{ResourceType: removalTypeRoleAssignment, ID: "role-1",
				Members: []RemovedMember{{ID: "user-1", Type: "user"}}},
			roleAssignments: &fakeRoleAssignmentService{held: directlyHeld("ou-1")},
			status:          statusFailed,
			code:            ErrorInvalidImportRequest.Code,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := newMemberRemovalTestService(tc.roleAssignments, tc.groups)

			resp, err := svc.ImportResources(context.Background(), &ImportRequest{
				Deletions: []ResourceDeletion{tc.deletion},
				DryRun:    tc.dryRun,
				Options:   deleteOptions(),
			})

			require.Nil(t, err)
			require.Len(t, resp.Results, 1)
			assert.Equal(t, tc.status, resp.Results[0].Status)
			assert.Equal(t, tc.code, resp.Results[0].Code)
			if tc.message != "" {
				assert.Equal(t, tc.message, resp.Results[0].Message)
			}
			assert.Equal(t, 0, resp.Summary.Deleted)
			if tc.roleAssignments != nil {
				assert.Empty(t, tc.roleAssignments.removals)
			}
		})
	}
}

func TestImportResources_EmptyRequestStillRejected(t *testing.T) {
	svc := newDeleteTestService(newAppService(), nil, nil)

	_, err := svc.ImportResources(context.Background(), &ImportRequest{Options: deleteOptions()})

	require.NotNil(t, err)
	assert.Equal(t, ErrorInvalidImportRequest.Code, err.Code)
}

// A lookup that fails for any reason other than not-found is the probe itself failing. Carrying on
// past it would let the id fall through every service and be reported as already gone, so a
// deletion that never happened would be counted as a success.
func TestImportResources_DeleteReportsALookupFailure(t *testing.T) {
	idpSvc := &fakeIDPService{
		byID:   map[string]*providers.IDPDTO{"conn-1": {ID: "conn-1", Name: "conn-1"}},
		byName: map[string]*providers.IDPDTO{},
		getErr: &tidcommon.ServiceError{
			Type:  tidcommon.ServerErrorType,
			Code:  "IDP-5000",
			Error: tidcommon.I18nMessage{DefaultValue: "the database is unreachable"},
		},
	}
	svc := newDeleteTestService(newAppService(), idpSvc, nil)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Deletions: []ResourceDeletion{{ResourceType: resourceTypeConnection, ID: "conn-1"}},
		Options:   deleteOptions(),
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status,
		"a failed lookup was reported as a successful deletion")
	assert.Equal(t, "IDP-5000", resp.Results[0].Code)
	assert.Equal(t, 0, resp.Summary.Deleted)
	assert.Equal(t, 1, resp.Summary.Failed)

	assert.Contains(t, idpSvc.byID, "conn-1", "the connection was removed despite the failed lookup")
}

// A not-found from one service is not a failure: it means the next service should be asked. A
// connection is stored as either an identity provider or a notification sender, so the id the first
// does not own has to reach the second.
func TestImportResources_DeleteFallsThroughOnNotFound(t *testing.T) {
	idpSvc := &fakeIDPService{byID: map[string]*providers.IDPDTO{}, byName: map[string]*providers.IDPDTO{}}
	senderSvc := &fakeSenderService{
		byID: map[string]*ncommon.NotificationSenderDTO{"conn-1": {ID: "conn-1"}},
	}
	svc := newDeleteTestService(newAppService(), idpSvc, senderSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Deletions: []ResourceDeletion{{ResourceType: resourceTypeConnection, ID: "conn-1"}},
		Options:   deleteOptions(),
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status, "message: %s", resp.Results[0].Message)
	assert.Equal(t, 1, resp.Summary.Deleted)
	assert.NotContains(t, senderSvc.byID, "conn-1", "the sender the id belonged to was left in place")
}

// A connection neither service owns was not removed by this request, and is reported as such.
//
// The probes have just confirmed there is nothing there, so reporting a removal would count one that
// did not happen and would drop the message that says why the outcome is a success.
func TestImportResources_DeleteAConnectionNeitherServiceOwns(t *testing.T) {
	idpSvc := &fakeIDPService{byID: map[string]*providers.IDPDTO{}, byName: map[string]*providers.IDPDTO{}}
	senderSvc := &fakeSenderService{byID: map[string]*ncommon.NotificationSenderDTO{}}
	svc := newDeleteTestService(newAppService(), idpSvc, senderSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Deletions: []ResourceDeletion{{ResourceType: resourceTypeConnection, ID: "owned-by-nobody"}},
		Options:   deleteOptions(),
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status, "an absent connection is still a success")
	assert.Equal(t, "resource already absent", resp.Results[0].Message)
	assert.Equal(t, 0, resp.Summary.Deleted, "a connection that was never there was counted as removed")
	assert.Equal(t, 0, resp.Summary.Failed)
}

// An AuthZEN PDP connection is the third store, reached only when neither of the others holds the id.
func TestImportResources_DeleteAnAuthZENPDPConnection(t *testing.T) {
	idpSvc := &fakeIDPService{byID: map[string]*providers.IDPDTO{}, byName: map[string]*providers.IDPDTO{}}
	senderSvc := &fakeSenderService{byID: map[string]*ncommon.NotificationSenderDTO{}}
	pdpSvc := &fakeAuthZENPDPDeleteService{
		byID: map[string]*authzenpdp.AuthZENPDPConnection{"pdp-1": {ID: "pdp-1"}},
	}
	svc := newDeleteTestService(newAppService(), idpSvc, senderSvc, pdpSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Deletions: []ResourceDeletion{{ResourceType: resourceTypeConnection, ID: "pdp-1"}},
		Options:   deleteOptions(),
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status, "message: %s", resp.Results[0].Message)
	assert.Empty(t, resp.Results[0].Message, "the PDP connection was reported absent rather than removed")
	assert.Equal(t, 1, resp.Summary.Deleted)
	assert.NotContains(t, pdpSvc.byID, "pdp-1", "the PDP connection was left in place")
}

// A dry run reports an unsupported type the same way a real run would, so a plan that could not be
// applied is not shown as one that could.
func TestImportResources_DeleteDryRunStillRefusesAnUnsupportedType(t *testing.T) {
	svc := newDeleteTestService(newAppService(), nil, nil)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Deletions: []ResourceDeletion{{ResourceType: resourceTypeTranslation, ID: "fr-FR"}},
		DryRun:    true,
		Options:   deleteOptions(),
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, ErrorDeleteNotSupported.Code, resp.Results[0].Code)
}

func (s *ImportHTTPConnectionTestSuite) deleteConnections(ids ...string) *ImportResponse {
	s.T().Helper()
	idpSvc := &fakeIDPService{byID: map[string]*providers.IDPDTO{}, byName: map[string]*providers.IDPDTO{}}
	senderSvc := &fakeSenderService{byID: map[string]*ncommon.NotificationSenderDTO{}}
	s.svc = s.newService(idpSvc, senderSvc, s.adapter)
	deletions := make([]ResourceDeletion, 0, len(ids))
	for _, id := range ids {
		deletions = append(deletions, ResourceDeletion{ResourceType: resourceTypeConnection, ID: id})
	}
	resp, err := s.svc.ImportResources(context.Background(), &ImportRequest{
		Deletions: deletions,
		Options:   deleteOptions(),
	})
	s.Require().Nil(err)
	s.Require().Len(resp.Results, len(ids))
	return resp
}

// The HTTP connection service is the last one asked, so it is reached only when no other holds the id.
func (s *ImportHTTPConnectionTestSuite) TestDeleteAnHTTPConnection() {
	s.adapter.EXPECT().GetHTTPConnection(mock.Anything, "http-1").
		Return(&httpconnection.HTTPConnection{ID: "http-1"}, nil)
	s.adapter.EXPECT().DeleteHTTPConnection(mock.Anything, "http-1").Return(nil)
	s.adapter.EXPECT().GetHTTPConnection(mock.Anything, "gone").Return(nil, &httpconnection.ErrorNotFound)

	resp := s.deleteConnections("http-1", "gone")

	s.Equal(statusSuccess, resp.Results[0].Status, "message: %s", resp.Results[0].Message)
	s.Empty(resp.Results[0].Message, "the HTTP connection was reported absent rather than removed")
	s.Equal(statusSuccess, resp.Results[1].Status)
	s.Equal("resource already absent", resp.Results[1].Message)
	s.Equal(1, resp.Summary.Deleted)
}

func (s *ImportHTTPConnectionTestSuite) TestDeleteADeclaredHTTPConnectionIsRefused() {
	s.adapter.EXPECT().GetHTTPConnection(mock.Anything, "file-1").
		Return(&httpconnection.HTTPConnection{ID: "file-1"}, nil)
	s.adapter.EXPECT().DeleteHTTPConnection(mock.Anything, "file-1").
		Return(&declarativeresource.ErrorDeclarativeResourceDeleteOperation)

	resp, err := s.svc.ImportResources(context.Background(), &ImportRequest{
		Deletions: []ResourceDeletion{{ResourceType: resourceTypeConnection, ID: "file-1"}},
		Options:   deleteOptions(),
	})

	s.Require().Nil(err)
	s.Require().Len(resp.Results, 1)
	s.Equal(statusFailed, resp.Results[0].Status)
	s.Equal(declarativeresource.ErrorDeclarativeResourceDeleteOperation.Code, resp.Results[0].Code)
	s.Equal(0, resp.Summary.Deleted)
}

func (s *ImportHTTPConnectionTestSuite) TestDeleteReportsAnHTTPConnectionLookupFailure() {
	s.adapter.EXPECT().GetHTTPConnection(mock.Anything, "http-1").Return(nil, &tidcommon.InternalServerError)

	resp := s.deleteConnections("http-1")

	s.Equal(statusFailed, resp.Results[0].Status)
	s.Equal(tidcommon.InternalServerError.Code, resp.Results[0].Code)
	s.Equal(0, resp.Summary.Deleted)
}
