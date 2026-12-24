// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package role

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/declarative_resource/entity"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/transaction"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

type fileBasedStore struct {
	*declarativeresource.GenericFileBasedStore
	logger *log.Logger
}

// newFileBasedStore creates a new file-based store for roles.
func newFileBasedStore() (roleStoreInterface, providers.Transactioner) {
	return &fileBasedStore{
		GenericFileBasedStore: declarativeresource.NewGenericFileBasedStore(entity.KeyTypeRole),
		logger:                log.GetLogger().With(log.String(log.LoggerKeyComponentName, "RoleFileBasedStore")),
	}, transaction.NewNoOpTransactioner()
}

// Create implements declarativeresource.Storer interface for resource loader.
func (f *fileBasedStore) Create(id string, data interface{}) error {
	role, ok := data.(*RoleWithPermissionsAndAssignments)
	if !ok {
		return ErrRoleDataCorrupted
	}
	if role.ID == "" {
		role.ID = id
	}
	return f.GenericFileBasedStore.Create(id, role)
}

// GetRoleListCount returns the total count of roles in the file-based store.
func (f *fileBasedStore) GetRoleListCount(ctx context.Context) (int, error) {
	return f.GenericFileBasedStore.Count()
}

// GetRoleList returns the list of roles from the file-based store.
func (f *fileBasedStore) GetRoleList(ctx context.Context, limit, offset int) ([]Role, error) {
	if limit <= 0 {
		return []Role{}, nil
	}
	if offset < 0 {
		offset = 0
	}

	list, err := f.GenericFileBasedStore.List()
	if err != nil {
		return nil, err
	}

	roles := make([]Role, 0, len(list))
	for _, item := range list {
		roleData, err := roleFromDeclarativeData(item.ID.ID, item.Data)
		if err != nil {
			// Log warning for malformed declarative entry
			log.GetLogger().Warn(ctx, "Skipping malformed role in GetRoleList",
				log.String("roleID", item.ID.ID),
				log.Error(err))
			continue
		}
		roles = append(roles, Role{
			ID:          roleData.ID,
			Name:        roleData.Name,
			Description: roleData.Description,
			OUID:        roleData.OUID,
			ProjectID:   roleData.ProjectID,
			IsReadOnly:  true,
		})
	}

	start := offset
	if start >= len(roles) {
		return []Role{}, nil
	}
	end := start + limit
	if end > len(roles) {
		end = len(roles)
	}

	return roles[start:end], nil
}

// GetRoleListCountOutsideProjects returns the count of the declared roles that belong to no project.
func (f *fileBasedStore) GetRoleListCountOutsideProjects(ctx context.Context) (int, error) {
	roles, err := f.rolesOutsideProjects(ctx)
	if err != nil {
		return 0, err
	}
	return len(roles), nil
}

// GetRoleListOutsideProjects returns a page of the declared roles that belong to no project.
func (f *fileBasedStore) GetRoleListOutsideProjects(ctx context.Context, limit, offset int) ([]Role, error) {
	if limit <= 0 {
		return []Role{}, nil
	}

	roles, err := f.rolesOutsideProjects(ctx)
	if err != nil {
		return nil, err
	}

	start := max(offset, 0)
	if start >= len(roles) {
		return []Role{}, nil
	}
	end := min(start+limit, len(roles))
	return roles[start:end], nil
}

// rolesOutsideProjects returns the declared roles that belong to no project.
func (f *fileBasedStore) rolesOutsideProjects(ctx context.Context) ([]Role, error) {
	list, err := f.GenericFileBasedStore.List()
	if err != nil {
		return nil, err
	}

	roles := make([]Role, 0, len(list))
	for _, item := range list {
		roleData, err := roleFromDeclarativeData(item.ID.ID, item.Data)
		if err != nil {
			log.GetLogger().Warn(ctx, "Skipping malformed role in rolesOutsideProjects",
				log.String("roleID", item.ID.ID), log.Error(err))
			continue
		}
		if roleData.ProjectID != "" {
			continue
		}
		roles = append(roles, Role{
			ID:          roleData.ID,
			Name:        roleData.Name,
			Description: roleData.Description,
			OUID:        roleData.OUID,
			IsReadOnly:  true,
		})
	}
	return roles, nil
}

// GetRoleListCountByOUID returns the count of roles belonging to the given organization unit
// in the file-based store.
func (f *fileBasedStore) GetRoleListCountByOUID(ctx context.Context, ouID string) (int, error) {
	roles, err := f.rolesByOUID(ctx, ouID)
	if err != nil {
		return 0, err
	}
	return len(roles), nil
}

// GetRoleListByOUID returns the list of roles belonging to the given organization unit from the
// file-based store, with pagination.
func (f *fileBasedStore) GetRoleListByOUID(ctx context.Context, ouID string, limit, offset int) ([]Role, error) {
	if limit <= 0 {
		return []Role{}, nil
	}
	if offset < 0 {
		offset = 0
	}

	roles, err := f.rolesByOUID(ctx, ouID)
	if err != nil {
		return nil, err
	}

	start := offset
	if start >= len(roles) {
		return []Role{}, nil
	}
	end := start + limit
	if end > len(roles) {
		end = len(roles)
	}

	return roles[start:end], nil
}

// rolesByOUID returns all roles belonging to the given organization unit from the file-based store.
func (f *fileBasedStore) rolesByOUID(ctx context.Context, ouID string) ([]Role, error) {
	list, err := f.GenericFileBasedStore.List()
	if err != nil {
		return nil, err
	}

	roles := make([]Role, 0, len(list))
	for _, item := range list {
		roleData, err := roleFromDeclarativeData(item.ID.ID, item.Data)
		if err != nil {
			// Log warning for malformed declarative entry
			log.GetLogger().Warn(ctx, "Skipping malformed role in rolesByOUID",
				log.String("roleID", item.ID.ID),
				log.Error(err))
			continue
		}
		if roleData.OUID != ouID {
			continue
		}
		roles = append(roles, Role{
			ID:          roleData.ID,
			Name:        roleData.Name,
			Description: roleData.Description,
			OUID:        roleData.OUID,
			ProjectID:   roleData.ProjectID,
			IsReadOnly:  true,
		})
	}

	return roles, nil
}

// GetRoleListCountByProject returns the number of declared roles of a project, narrowed to the ones an
// organization unit owns when ouID is set.
func (f *fileBasedStore) GetRoleListCountByProject(ctx context.Context, projectID, ouID string) (int, error) {
	roles, err := f.rolesByProject(ctx, projectID, ouID)
	if err != nil {
		return 0, err
	}
	return len(roles), nil
}

// GetRoleListByProject returns a page of the declared roles of a project, narrowed to the ones an
// organization unit owns when ouID is set.
func (f *fileBasedStore) GetRoleListByProject(
	ctx context.Context, projectID, ouID string, limit, offset int,
) ([]Role, error) {
	roles, err := f.rolesByProject(ctx, projectID, ouID)
	if err != nil {
		return nil, err
	}

	start := max(offset, 0)
	if start >= len(roles) {
		return []Role{}, nil
	}
	end := min(start+max(limit, 0), len(roles))
	return roles[start:end], nil
}

// rolesByProject returns the declared roles of a project, narrowed to the ones an organization unit owns
// when ouID is set.
func (f *fileBasedStore) rolesByProject(ctx context.Context, projectID, ouID string) ([]Role, error) {
	list, err := f.GenericFileBasedStore.List()
	if err != nil {
		return nil, err
	}

	roles := make([]Role, 0, len(list))
	for _, item := range list {
		roleData, err := roleFromDeclarativeData(item.ID.ID, item.Data)
		if err != nil {
			log.GetLogger().Warn(ctx, "Skipping malformed role in rolesByProject",
				log.String("roleID", item.ID.ID), log.Error(err))
			continue
		}
		if roleData.ProjectID != projectID || (ouID != "" && roleData.OUID != ouID) {
			continue
		}
		roles = append(roles, Role{
			ID:          roleData.ID,
			Name:        roleData.Name,
			Description: roleData.Description,
			OUID:        roleData.OUID,
			ProjectID:   roleData.ProjectID,
		})
	}
	return roles, nil
}

// CreateRole is not supported in file-based store.
func (f *fileBasedStore) CreateRole(ctx context.Context, id string, role RoleCreationDetail) error {
	return errors.New("CreateRole is not supported in file-based store")
}

// GetRole returns a role from the file-based store.
func (f *fileBasedStore) GetRole(ctx context.Context, id string) (RoleWithPermissions, error) {
	data, err := f.GenericFileBasedStore.Get(id)
	if err != nil {
		// Distinguish "not found" from other storage errors
		if isEntityNotFoundError(err) {
			return RoleWithPermissions{}, ErrRoleNotFound
		}
		// Propagate other storage errors
		return RoleWithPermissions{}, err
	}

	roleData, err := roleFromDeclarativeData(id, data)
	if err != nil {
		// Propagate parsing errors
		return RoleWithPermissions{}, err
	}

	return RoleWithPermissions{
		ID:          roleData.ID,
		Name:        roleData.Name,
		Description: roleData.Description,
		OUID:        roleData.OUID,
		ProjectID:   roleData.ProjectID,
		Permissions: roleData.Permissions,
	}, nil
}

// GetRolesByNames returns roles matching any of the given names, regardless of organization unit.
func (f *fileBasedStore) GetRolesByNames(ctx context.Context, names []string) ([]Role, error) {
	if len(names) == 0 {
		return []Role{}, nil
	}

	wanted := make(map[string]bool, len(names))
	for _, name := range names {
		wanted[name] = true
	}

	list, err := f.GenericFileBasedStore.List()
	if err != nil {
		return nil, err
	}

	roles := make([]Role, 0, len(names))
	for _, item := range list {
		roleData, err := roleFromDeclarativeData(item.ID.ID, item.Data)
		if err != nil {
			log.GetLogger().Warn(ctx, "Skipping malformed role in GetRolesByNames",
				log.String("roleID", item.ID.ID),
				log.Error(err))
			continue
		}
		if !wanted[roleData.Name] {
			continue
		}
		roles = append(roles, Role{
			ID:          roleData.ID,
			Name:        roleData.Name,
			Description: roleData.Description,
			OUID:        roleData.OUID,
			ProjectID:   roleData.ProjectID,
			IsReadOnly:  true,
		})
	}

	return roles, nil
}

// GetRolesByIDs returns the declared roles with the given IDs. An ID naming no role is left out.
func (f *fileBasedStore) GetRolesByIDs(ctx context.Context, ids []string) ([]Role, error) {
	roles := make([]Role, 0, len(ids))
	for _, id := range ids {
		role, err := f.GetRole(ctx, id)
		if err != nil {
			if errors.Is(err, ErrRoleNotFound) {
				continue
			}
			return nil, err
		}
		roles = append(roles, Role{
			ID:          role.ID,
			Name:        role.Name,
			Description: role.Description,
			OUID:        role.OUID,
			ProjectID:   role.ProjectID,
		})
	}
	return roles, nil
}

// IsResourceServerUsedInOU reports whether a declared role the organization unit owns holds a permission of the
// resource server.
func (f *fileBasedStore) IsResourceServerUsedInOU(ctx context.Context, resourceServerID, ouID string) (bool, error) {
	list, err := f.GenericFileBasedStore.List()
	if err != nil {
		return false, err
	}
	for _, item := range list {
		roleData, err := roleFromDeclarativeData(item.ID.ID, item.Data)
		if err != nil {
			f.logger.Warn(ctx, "Skipping malformed role in IsResourceServerUsedInOU",
				log.String("roleID", item.ID.ID), log.Error(err))
			continue
		}
		if roleData.OUID != ouID {
			continue
		}
		for _, p := range roleData.Permissions {
			if p.ResourceServerID == resourceServerID && len(p.Permissions) > 0 {
				return true, nil
			}
		}
	}
	return false, nil
}

// IsRoleExist checks if a role exists in the file-based store.
func (f *fileBasedStore) IsRoleExist(ctx context.Context, id string) (bool, error) {
	_, err := f.GenericFileBasedStore.Get(id)
	if err != nil {
		// Distinguish "not found" from other storage errors
		if isEntityNotFoundError(err) {
			return false, nil
		}
		// Propagate other storage errors
		return false, err
	}
	return true, nil
}

// GetRoleAssignments returns role assignments from the file-based store.
func (f *fileBasedStore) GetRoleAssignments(
	ctx context.Context,
	id, ouID string,
	limit, offset int,
) ([]RoleAssignment, error) {
	return f.GetRoleAssignmentsByType(ctx, id, ouID, limit, offset, "")
}

// GetRoleAssignmentsByType returns assignments for a role filtered by assignee type.
func (f *fileBasedStore) GetRoleAssignmentsByType(
	ctx context.Context,
	id, ouID string,
	limit, offset int,
	assigneeType string,
) ([]RoleAssignment, error) {
	if limit <= 0 {
		return []RoleAssignment{}, nil
	}
	if offset < 0 {
		offset = 0
	}

	data, err := f.GenericFileBasedStore.Get(id)
	if err != nil {
		// Distinguish "not found" from other storage errors
		if isEntityNotFoundError(err) {
			return []RoleAssignment{}, nil
		}
		// Propagate other storage errors
		return nil, err
	}

	roleData, err := roleFromDeclarativeData(id, data)
	if err != nil {
		// Propagate parsing errors
		return nil, err
	}

	assignments := declaredAssignments(roleData, ouID, assigneeType)
	start := offset
	if start >= len(assignments) {
		return []RoleAssignment{}, nil
	}
	end := start + limit
	if end > len(assignments) {
		end = len(assignments)
	}

	return assignments[start:end], nil
}

// GetRoleAssignmentsCount returns the assignment count for a role in the file-based store.
func (f *fileBasedStore) GetRoleAssignmentsCount(ctx context.Context, id, ouID string) (int, error) {
	return f.GetRoleAssignmentsCountByType(ctx, id, ouID, "")
}

// GetRoleAssignmentsCountByType returns the assignment count for a role filtered by type.
func (f *fileBasedStore) GetRoleAssignmentsCountByType(
	ctx context.Context, id, ouID string, assigneeType string,
) (int, error) {
	data, err := f.GenericFileBasedStore.Get(id)
	if err != nil {
		// Distinguish "not found" from other storage errors
		if isEntityNotFoundError(err) {
			return 0, nil
		}
		// Propagate other storage errors
		return 0, err
	}

	roleData, err := roleFromDeclarativeData(id, data)
	if err != nil {
		// Propagate parsing errors
		return 0, err
	}

	return len(declaredAssignments(roleData, ouID, assigneeType)), nil
}

// GetDirectAssignments returns the declared role's assignments in ouID to any of assigneeIDs.
func (f *fileBasedStore) GetDirectAssignments(
	_ context.Context, roleID, ouID string, assigneeIDs []string) ([]RoleAssignment, error) {
	data, err := f.GenericFileBasedStore.Get(roleID)
	if err != nil {
		if isEntityNotFoundError(err) {
			return []RoleAssignment{}, nil
		}
		return nil, err
	}
	roleData, err := roleFromDeclarativeData(roleID, data)
	if err != nil {
		return nil, err
	}
	assignments := []RoleAssignment{}
	for _, a := range declaredAssignments(roleData, ouID, "") {
		if slices.Contains(assigneeIDs, a.ID) {
			assignments = append(assignments, a)
		}
	}
	return assignments, nil
}

// declaredAssignments returns a declared role's assignments of one type made in ouID, or in every
// organization unit when ouID is empty. One whose organization unit could not be settled at load is
// made in the role's owner.
func declaredAssignments(role RoleWithPermissionsAndAssignments, ouID, assigneeType string) []RoleAssignment {
	filtered := filterAssignmentsByType(role.Assignments, assigneeType)
	assignments := make([]RoleAssignment, 0, len(filtered))
	for _, a := range filtered {
		assignmentOUID := a.OUID
		if assignmentOUID == "" {
			assignmentOUID = role.OUID
		}
		if ouID == "" || assignmentOUID == ouID {
			assignments = append(assignments, RoleAssignment{ID: a.ID, Type: a.Type, OUID: assignmentOUID})
		}
	}
	return assignments
}

// filterAssignmentsByType filters assignments by assignee type. If assigneeType is empty, all assignments are returned.
func filterAssignmentsByType(assignments []RoleAssignment, assigneeType string) []RoleAssignment {
	if assigneeType == "" {
		return assignments
	}
	filtered := make([]RoleAssignment, 0)
	for _, a := range assignments {
		if string(a.Type) == assigneeType {
			filtered = append(filtered, a)
		}
	}
	return filtered
}

// UpdateRole is not supported in file-based store.
func (f *fileBasedStore) UpdateRole(ctx context.Context, id string, role RoleUpdateDetail) error {
	return errors.New("UpdateRole is not supported in file-based store")
}

// DeleteRole is not supported in file-based store.
func (f *fileBasedStore) DeleteRole(ctx context.Context, id string) error {
	return errors.New("DeleteRole is not supported in file-based store")
}

// DeleteAssignmentsByRoleID is not supported in file-based store.
func (f *fileBasedStore) DeleteAssignmentsByRoleID(ctx context.Context, id string) ([]RoleAssignment, error) {
	return nil, errors.New("DeleteAssignmentsByRoleID is not supported in file-based store")
}

// DeleteAssignmentsInOU is a no-op for the file-based store: a declared assignment outside the role's
// owner is made only where declared policies reach, and those cannot be withdrawn at runtime.
func (f *fileBasedStore) DeleteAssignmentsInOU(_ context.Context, _, _ string) ([]RoleAssignment, error) {
	return nil, nil
}

// DeleteAssignmentsByAssignee is a no-op for the file-based store: declarative roles hold no
// mutable runtime assignments to cascade-delete, so there is nothing to remove.
func (f *fileBasedStore) DeleteAssignmentsByAssignee(
	_ context.Context, _, _ string) (int64, error) {
	return 0, nil
}

// HasAssigneeAssignments reports whether a declared role assigns the assignee.
func (f *fileBasedStore) HasAssigneeAssignments(
	ctx context.Context, assigneeType, assigneeID string) (bool, error) {
	list, err := f.GenericFileBasedStore.List()
	if err != nil {
		return false, err
	}

	for _, item := range list {
		roleData, err := roleFromDeclarativeData(item.ID.ID, item.Data)
		if err != nil {
			log.GetLogger().Warn(ctx, "Skipping malformed role in HasAssigneeAssignments",
				log.String("roleID", item.ID.ID),
				log.Error(err))
			continue
		}
		for _, a := range declaredAssignments(roleData, "", assigneeType) {
			if a.ID == assigneeID {
				return true, nil
			}
		}
	}
	return false, nil
}

// GetReferencedPermissions returns no permissions for the file-based store: declarative role
// permissions are immutable, so they are never pruned.
func (f *fileBasedStore) GetReferencedPermissions(_ context.Context) ([]ResourcePermissions, error) {
	return []ResourcePermissions{}, nil
}

// GetRolesByPermission returns the declared roles that grant a permission on a resource server.
func (f *fileBasedStore) GetRolesByPermission(
	ctx context.Context, resourceServerID, permission string) ([]Role, error) {
	list, err := f.GenericFileBasedStore.List()
	if err != nil {
		return nil, err
	}

	roles := make([]Role, 0)
	for _, item := range list {
		roleData, err := roleFromDeclarativeData(item.ID.ID, item.Data)
		if err != nil {
			log.GetLogger().Warn(ctx, "Skipping malformed role in GetRolesByPermission",
				log.String("roleID", item.ID.ID),
				log.Error(err))
			continue
		}
		if !grantsPermission(roleData.Permissions, resourceServerID, permission) {
			continue
		}
		roles = append(roles, Role{
			ID:          roleData.ID,
			Name:        roleData.Name,
			Description: roleData.Description,
			OUID:        roleData.OUID,
			IsReadOnly:  true,
		})
	}
	return roles, nil
}

// DeleteResourceServerPermissionsInOU is a no-op for the file-based store: declarative role permissions are
// immutable, so a declared role keeps them and they confer nothing where the resource server is not available.
func (f *fileBasedStore) DeleteResourceServerPermissionsInOU(_ context.Context, _, _ string) (int64, error) {
	return 0, nil
}

// DeleteRolePermission is a no-op for the file-based store: declarative role permissions are
// immutable, so there is nothing to remove.
func (f *fileBasedStore) DeleteRolePermission(
	_ context.Context, _, _ string) (int64, error) {
	return 0, nil
}

// AddAssignments is not supported in file-based store.
func (f *fileBasedStore) AddAssignments(ctx context.Context, id string, assignments []RoleAssignment) error {
	return errors.New("AddAssignments is not supported in file-based store")
}

// RemoveAssignments is not supported in file-based store.
func (f *fileBasedStore) RemoveAssignments(ctx context.Context, id string, assignments []RoleAssignment) error {
	return errors.New("RemoveAssignments is not supported in file-based store")
}

// AddMandatedAssignments is not supported in file-based store.
func (f *fileBasedStore) AddMandatedAssignments(
	_ context.Context, _, _, _ string, _ RoleAssignment) error {
	return errors.New("AddMandatedAssignments is not supported in file-based store")
}

// ListMandatedAssignments is not supported in file-based store.
func (f *fileBasedStore) ListMandatedAssignments(_ context.Context, _ string) ([]MandatedAssignment, error) {
	return nil, errors.New("ListMandatedAssignments is not supported in file-based store")
}

// DeleteMandatedAssignments is not supported in file-based store.
func (f *fileBasedStore) DeleteMandatedAssignments(_ context.Context, _ string, _ MandatedFilter) error {
	return errors.New("DeleteMandatedAssignments is not supported in file-based store")
}

// ListMandatedRoleUnits returns no roles, since the file-based store holds no mandated assignments.
func (f *fileBasedStore) ListMandatedRoleUnits(_ context.Context) ([]MandatedRoleUnit, error) {
	return []MandatedRoleUnit{}, nil
}

// ListMandatedAssignmentsForRole returns no assignments, since the file-based store holds no mandated ones.
func (f *fileBasedStore) ListMandatedAssignmentsForRole(_ context.Context, _, _ string) ([]RoleAssignment, error) {
	return []RoleAssignment{}, nil
}

// ListMandatedAssignmentsOfAssignee returns no assignments, since the file-based store holds no mandated ones.
func (f *fileBasedStore) ListMandatedAssignmentsOfAssignee(
	_ context.Context, _, _, _ string) ([]RoleAssignment, error) {
	return []RoleAssignment{}, nil
}

// CheckRoleNameExists checks if a role with the given name exists in the file-based store.
func (f *fileBasedStore) CheckRoleNameExists(ctx context.Context, ouID, name string) (bool, error) {
	list, err := f.GenericFileBasedStore.List()
	if err != nil {
		return false, err
	}

	for _, item := range list {
		roleData, err := roleFromDeclarativeData(item.ID.ID, item.Data)
		if err != nil {
			// Log warning for malformed declarative entry
			log.GetLogger().Warn(ctx, "Skipping malformed role in CheckRoleNameExists",
				log.String("roleID", item.ID.ID),
				log.Error(err))
			continue
		}
		if roleData.OUID == ouID && roleData.Name == name {
			return true, nil
		}
	}

	return false, nil
}

// CheckRoleNameExistsExcludingID checks for a role name conflict excluding a specific role ID.
func (f *fileBasedStore) CheckRoleNameExistsExcludingID(
	ctx context.Context,
	ouID, name, excludeRoleID string,
) (bool, error) {
	list, err := f.GenericFileBasedStore.List()
	if err != nil {
		return false, err
	}

	for _, item := range list {
		roleData, err := roleFromDeclarativeData(item.ID.ID, item.Data)
		if err != nil {
			// Log warning for malformed declarative entry
			log.GetLogger().Warn(ctx, "Skipping malformed role in CheckRoleNameExistsExcludingID",
				log.String("roleID", item.ID.ID),
				log.Error(err))
			continue
		}
		if roleData.ID == excludeRoleID {
			continue
		}
		if roleData.OUID == ouID && roleData.Name == name {
			return true, nil
		}
	}

	return false, nil
}

// GetAllPermissionsForAssignees returns every permission granted to the entity and/or groups by
// declarative roles assigned to them, keyed by assignment organization unit and grouped by resource server.
func (f *fileBasedStore) GetAllPermissionsForAssignees(
	ctx context.Context, entityID string, groupIDs []string,
) (map[string][]ResourcePermissions, error) {
	if entityID == "" && len(groupIDs) == 0 {
		return map[string][]ResourcePermissions{}, nil
	}

	roles, groupSet, err := f.listForAssignees(ctx, groupIDs)
	if err != nil {
		return nil, err
	}

	byOU := make(map[string]map[string][]string)
	for _, roleData := range roles {
		for _, assignment := range declaredAssignments(roleData, "", "") {
			if !matchesAssignee([]RoleAssignment{assignment}, entityID, groupSet) {
				continue
			}
			for _, resourcePerms := range roleData.Permissions {
				for _, permission := range resourcePerms.Permissions {
					addPermission(byOU, assignment.OUID, resourcePerms.ResourceServerID, permission)
				}
			}
		}
	}

	return permissionsByOUFromMap(byOU), nil
}

// GetEntityRoleAssignmentOUIDs returns, for each declarative role assigned to the entity and/or groups, the
// organization units it is assigned in.
func (f *fileBasedStore) GetEntityRoleAssignmentOUIDs(
	ctx context.Context, entityID string, groupIDs []string,
) (map[string][]string, error) {
	if entityID == "" && len(groupIDs) == 0 {
		return map[string][]string{}, nil
	}
	roles, groupSet, err := f.listForAssignees(ctx, groupIDs)
	if err != nil {
		return nil, err
	}

	ouIDsByRole := make(map[string][]string)
	for _, roleData := range roles {
		for _, assignment := range declaredAssignments(roleData, "", "") {
			if matchesAssignee([]RoleAssignment{assignment}, entityID, groupSet) &&
				!slices.Contains(ouIDsByRole[roleData.ID], assignment.OUID) {
				ouIDsByRole[roleData.ID] = append(ouIDsByRole[roleData.ID], assignment.OUID)
			}
		}
	}
	return ouIDsByRole, nil
}

// listForAssignees reads every declarative role for an enumeration that feeds an authorization decision, with the
// groups as a set. A malformed role fails the read rather than being skipped:
// GetAuthorizedPermissionsByResourceServer keeps skipping, since it filters against an explicit requested set.
func (f *fileBasedStore) listForAssignees(
	ctx context.Context, groupIDs []string,
) ([]RoleWithPermissionsAndAssignments, map[string]bool, error) {
	list, err := f.GenericFileBasedStore.List()
	if err != nil {
		return nil, nil, err
	}

	groupSet := make(map[string]bool, len(groupIDs))
	for _, groupID := range groupIDs {
		groupSet[groupID] = true
	}

	roles := make([]RoleWithPermissionsAndAssignments, 0, len(list))
	for _, item := range list {
		roleData, err := roleFromDeclarativeData(item.ID.ID, item.Data)
		if err != nil {
			f.logger.Error(ctx, "Malformed declarative role while enumerating permissions",
				log.String("roleID", item.ID.ID),
				log.Error(err))
			return nil, nil, fmt.Errorf("declarative role %q could not be parsed while enumerating "+
				"permissions: %w", item.ID.ID, err)
		}
		roles = append(roles, roleData)
	}
	return roles, groupSet, nil
}

// GetAuthorizedPermissionsByResourceServer returns permissions from roles assigned to the entity or groups in
// the file store, scoped to a resource server when provided.
func (f *fileBasedStore) GetAuthorizedPermissionsByResourceServer(
	ctx context.Context,
	entityID string,
	groupIDs, roleIDs []string,
	assignmentOUID, resourceServerID string,
	requestPermissions []string,
) ([]string, error) {
	if len(requestPermissions) == 0 {
		return []string{}, nil
	}
	return f.getPermissions(ctx, entityID, groupIDs, roleIDs, assignmentOUID, resourceServerID, requestPermissions)
}

// GetHeldPermissionsByResourceServer lists declared grants without filtering permission names.
func (f *fileBasedStore) GetHeldPermissionsByResourceServer(
	ctx context.Context, entityID string, groupIDs, roleIDs []string, assignmentOUID, resourceServerID string,
) ([]string, error) {
	return f.getPermissions(ctx, entityID, groupIDs, roleIDs, assignmentOUID, resourceServerID, nil)
}

// getPermissions resolves declared assignments and mapped roles, optionally filtering permission names.
func (f *fileBasedStore) getPermissions(
	ctx context.Context, entityID string, groupIDs, roleIDs []string, assignmentOUID, resourceServerID string,
	requestPermissions []string,
) ([]string, error) {
	if entityID == "" && len(groupIDs) == 0 && len(roleIDs) == 0 {
		return []string{}, nil
	}

	list, err := f.GenericFileBasedStore.List()
	if err != nil {
		return nil, err
	}

	requestedSet := make(map[string]bool, len(requestPermissions))
	for _, perm := range requestPermissions {
		requestedSet[perm] = true
	}

	groupSet := make(map[string]bool, len(groupIDs))
	for _, groupID := range groupIDs {
		groupSet[groupID] = true
	}

	roleIDSet := make(map[string]bool, len(roleIDs))
	for _, roleID := range roleIDs {
		roleIDSet[roleID] = true
	}

	permitted := make(map[string]bool)
	for _, item := range list {
		roleData, err := roleFromDeclarativeData(item.ID.ID, item.Data)
		if err != nil {
			// Log warning for malformed declarative entry
			log.GetLogger().Warn(ctx, "Skipping malformed role in GetAuthorizedPermissions",
				log.String("roleID", item.ID.ID),
				log.Error(err))
			continue
		}
		// A role named directly in roleIDs counts even with no matching assignment, the same way
		// the DB store matches it against ROLE_PERMISSION without requiring a ROLE_ASSIGNMENT row.
		assignments := declaredAssignments(roleData, assignmentOUID, "")
		if !matchesAssignee(assignments, entityID, groupSet) && !roleIDSet[item.ID.ID] {
			continue
		}
		for _, resourcePerms := range roleData.Permissions {
			if resourceServerID != "" && resourcePerms.ResourceServerID != resourceServerID {
				continue
			}
			for _, perm := range resourcePerms.Permissions {
				if requestPermissions == nil || requestedSet[perm] {
					permitted[perm] = true
				}
			}
		}
	}

	if requestPermissions == nil {
		return slices.Sorted(maps.Keys(permitted)), nil
	}
	result := make([]string, 0, len(permitted))
	for _, perm := range requestPermissions {
		if permitted[perm] {
			result = append(result, perm)
		}
	}
	return result, nil
}

// GetUserRoles retrieves the names of roles assigned to an entity directly and/or through group membership.
func (f *fileBasedStore) GetUserRoles(
	ctx context.Context, entityID string, groupIDs []string, assignmentOUID string,
) ([]string, error) {
	if entityID == "" && len(groupIDs) == 0 {
		return []string{}, nil
	}

	list, err := f.GenericFileBasedStore.List()
	if err != nil {
		return nil, err
	}

	groupSet := make(map[string]bool, len(groupIDs))
	for _, groupID := range groupIDs {
		groupSet[groupID] = true
	}

	roleNames := make([]string, 0)
	for _, item := range list {
		roleData, err := roleFromDeclarativeData(item.ID.ID, item.Data)
		if err != nil {
			log.GetLogger().Warn(ctx, "Skipping malformed role in GetUserRoles",
				log.String("roleID", item.ID.ID),
				log.Error(err))
			continue
		}
		if !matchesAssignee(declaredAssignments(roleData, assignmentOUID, ""), entityID, groupSet) {
			continue
		}
		roleNames = append(roleNames, roleData.Name)
	}

	return roleNames, nil
}

// GetEntityRoleIDs returns roles with matching declared assignments in the requested organization unit.
func (f *fileBasedStore) GetEntityRoleIDs(
	ctx context.Context, entityID string, groupIDs []string, assignmentOUID string,
) ([]string, error) {
	roleIDs := make([]string, 0)
	if entityID == "" && len(groupIDs) == 0 {
		return roleIDs, nil
	}
	list, err := f.GenericFileBasedStore.List()
	if err != nil {
		return nil, err
	}
	groupSet := make(map[string]bool, len(groupIDs))
	for _, groupID := range groupIDs {
		groupSet[groupID] = true
	}
	for _, item := range list {
		roleData, err := roleFromDeclarativeData(item.ID.ID, item.Data)
		if err != nil {
			return nil, err
		}
		if matchesAssignee(declaredAssignments(roleData, assignmentOUID, ""), entityID, groupSet) {
			roleIDs = append(roleIDs, item.ID.ID)
		}
	}
	return roleIDs, nil
}

// GetDirectEntityRoleIDs returns nothing for the file-based store: declared assignments are not
// writable.
func (f *fileBasedStore) GetDirectEntityRoleIDs(_ context.Context, _, _ string) ([]string, error) {
	return nil, nil
}

// IsRoleDeclarative returns true for roles in the file-based store because they are declarative.
func (f *fileBasedStore) IsRoleDeclarative(ctx context.Context, roleID string) (bool, error) {
	exists, err := f.IsRoleExist(ctx, roleID)
	if err != nil {
		return false, err
	}
	return exists, nil
}

// roleFromDeclarativeData converts raw data from the declarative store into a RoleWithPermissionsAndAssignments struct.
func roleFromDeclarativeData(id string, data interface{}) (RoleWithPermissionsAndAssignments, error) {
	role, ok := data.(*RoleWithPermissionsAndAssignments)
	if !ok || role == nil {
		declarativeresource.LogTypeAssertionError("role", id)
		return RoleWithPermissionsAndAssignments{}, ErrRoleDataCorrupted
	}

	return *role, nil
}

// isEntityNotFoundError checks if an error indicates an entity was not found.
// This function checks for error messages from both GenericFileBasedStore
// and the underlying entity store.
func isEntityNotFoundError(err error) bool {
	if err == nil {
		return false
	}
	errMsg := err.Error()
	return errMsg == "entity not found" || strings.Contains(errMsg, "not found")
}

// matchesAssignee returns true when the entity or any of the entity's groups is assigned.
func matchesAssignee(assignments []RoleAssignment, entityID string, groupSet map[string]bool) bool {
	for _, assignment := range assignments {
		if assignment.Type == assigneeTypeEntity && assignment.ID == entityID {
			return true
		}
		if assignment.Type == AssigneeTypeGroup && groupSet[assignment.ID] {
			return true
		}
	}
	return false
}
