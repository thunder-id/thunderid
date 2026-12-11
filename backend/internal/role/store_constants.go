// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package role

import (
	"fmt"
	"sort"
	"strings"

	dbmodel "github.com/thunder-id/thunderid/internal/system/database/model"
)

var (
	// queryCreateRole creates a new role.
	queryCreateRole = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-01",
		Query: `INSERT INTO "ROLE" (ID, OU_ID, PROJECT_ID, NAME, DESCRIPTION, DEPLOYMENT_ID) ` +
			`VALUES ($1, $2, $3, $4, $5, $6)`,
	}

	// queryGetRoleByID retrieves a role by ID.
	queryGetRoleByID = dbmodel.DBQuery{
		ID:    "RLQ-ROLE_MGT-02",
		Query: `SELECT ID, OU_ID, PROJECT_ID, NAME, DESCRIPTION FROM "ROLE" WHERE ID = $1 AND DEPLOYMENT_ID = $2`,
	}

	// queryGetRoleList retrieves a list of roles with pagination.
	queryGetRoleList = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-03",
		Query: `SELECT ID, OU_ID, PROJECT_ID, NAME, DESCRIPTION FROM "ROLE" ` +
			`WHERE DEPLOYMENT_ID = $3 ORDER BY CREATED_AT DESC LIMIT $1 OFFSET $2`,
	}

	// queryGetRoleListCount retrieves the total count of roles.
	queryGetRoleListCount = dbmodel.DBQuery{
		ID:    "RLQ-ROLE_MGT-04",
		Query: `SELECT COUNT(*) as total FROM "ROLE" WHERE DEPLOYMENT_ID = $1`,
	}

	// queryGetRoleListOutsideProjects retrieves a list of the roles that belong to no project, with pagination.
	queryGetRoleListOutsideProjects = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-53",
		Query: `SELECT ID, OU_ID, PROJECT_ID, NAME, DESCRIPTION FROM "ROLE" ` +
			`WHERE PROJECT_ID IS NULL AND DEPLOYMENT_ID = $3 ORDER BY CREATED_AT DESC LIMIT $1 OFFSET $2`,
	}

	// queryGetRoleListCountOutsideProjects retrieves the total count of the roles that belong to no project.
	queryGetRoleListCountOutsideProjects = dbmodel.DBQuery{
		ID:    "RLQ-ROLE_MGT-54",
		Query: `SELECT COUNT(*) as total FROM "ROLE" WHERE PROJECT_ID IS NULL AND DEPLOYMENT_ID = $1`,
	}

	// queryUpdateRole updates a role.
	queryUpdateRole = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-05",
		Query: `UPDATE "ROLE" SET OU_ID = $1, PROJECT_ID = $2, NAME = $3, DESCRIPTION = $4 ` +
			`WHERE ID = $5 AND DEPLOYMENT_ID = $6`,
	}

	// queryDeleteRole deletes a role.
	queryDeleteRole = dbmodel.DBQuery{
		ID:    "RLQ-ROLE_MGT-06",
		Query: `DELETE FROM "ROLE" WHERE ID = $1 AND DEPLOYMENT_ID = $2`,
	}

	// queryCreateRolePermission creates a new role permission.
	queryCreateRolePermission = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-07",
		Query: `INSERT INTO "ROLE_PERMISSION" (ROLE_ID, RESOURCE_SERVER_ID, PERMISSION, ` +
			`DEPLOYMENT_ID) VALUES ($1, $2, $3, $4)`,
	}

	// queryGetRolePermissions retrieves all permissions for a role.
	queryGetRolePermissions = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-08",
		Query: `SELECT RESOURCE_SERVER_ID, PERMISSION FROM "ROLE_PERMISSION" WHERE ` +
			`ROLE_ID = $1 AND DEPLOYMENT_ID = $2 ORDER BY CREATED_AT`,
	}

	// queryDeleteRolePermissions deletes all permissions for a role.
	queryDeleteRolePermissions = dbmodel.DBQuery{
		ID:    "RLQ-ROLE_MGT-09",
		Query: `DELETE FROM "ROLE_PERMISSION" WHERE ROLE_ID = $1 AND DEPLOYMENT_ID = $2`,
	}

	// queryGetReferencedPermissions retrieves the distinct permissions referenced by any role,
	// grouped by resource server (used to detect permissions orphaned by a resource deletion).
	queryGetReferencedPermissions = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-27",
		Query: `SELECT DISTINCT RESOURCE_SERVER_ID, PERMISSION FROM "ROLE_PERMISSION" ` +
			`WHERE DEPLOYMENT_ID = $1`,
	}

	// queryDeleteRolePermissionByValue deletes a single permission from every role that holds it
	// (used to cascade-delete permissions orphaned by a resource, action or resource server deletion).
	queryDeleteRolePermissionByValue = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-28",
		Query: `DELETE FROM "ROLE_PERMISSION" ` +
			`WHERE RESOURCE_SERVER_ID = $1 AND PERMISSION = $2 AND DEPLOYMENT_ID = $3`,
	}

	// queryCreateRoleAssignment creates a new role assignment.
	queryCreateRoleAssignment = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-10",
		Query: `INSERT INTO "ROLE_ASSIGNMENT"
			(ROLE_ID, ASSIGNMENT_OU_ID, ASSIGNEE_TYPE, ASSIGNEE_ID, SHARING_POLICY_ID, DEPLOYMENT_ID)
			VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (ROLE_ID, DEPLOYMENT_ID, ASSIGNMENT_OU_ID, ASSIGNEE_TYPE, ASSIGNEE_ID, SHARING_POLICY_ID)
			DO NOTHING`,
	}

	// queryGetRoleAssignments retrieves all assignments for a role with pagination.
	queryGetRoleAssignments = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-11",
		Query: `SELECT ASSIGNEE_ID, ASSIGNEE_TYPE, ASSIGNMENT_OU_ID, SHARING_POLICY_ID FROM "ROLE_ASSIGNMENT"
			WHERE ROLE_ID = $1 AND DEPLOYMENT_ID = $4 ORDER BY CREATED_AT LIMIT $2 OFFSET $3`,
	}

	// queryGetRoleAssignmentsCount retrieves the total count of assignments for a role.
	queryGetRoleAssignmentsCount = dbmodel.DBQuery{
		ID:    "RLQ-ROLE_MGT-12",
		Query: `SELECT COUNT(*) as total FROM "ROLE_ASSIGNMENT" WHERE ROLE_ID = $1 AND DEPLOYMENT_ID = $2`,
	}

	// queryDeleteRoleAssignmentsByIDs deletes specific direct assignments for a role.
	queryDeleteRoleAssignmentsByIDs = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-13",
		Query: `DELETE FROM "ROLE_ASSIGNMENT" ` +
			`WHERE ROLE_ID = $1 AND ASSIGNMENT_OU_ID = $2 AND ASSIGNEE_TYPE = $3 AND ASSIGNEE_ID = $4 ` +
			`AND SHARING_POLICY_ID = '' AND DEPLOYMENT_ID = $5`,
	}

	// queryDeleteAllRoleAssignments deletes all assignments for a role (used for cascade delete) and returns
	// the rows it removed.
	queryDeleteAllRoleAssignments = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-19",
		Query: `DELETE FROM "ROLE_ASSIGNMENT" WHERE ROLE_ID = $1 AND DEPLOYMENT_ID = $2 ` +
			`RETURNING ASSIGNEE_ID, ASSIGNEE_TYPE, ASSIGNMENT_OU_ID, SHARING_POLICY_ID`,
	}

	// queryDeleteRoleAssignmentsByAssignee deletes all assignments for a given assignee across roles
	// (used to cascade-delete assignments when the assignee principal is deleted).
	queryDeleteRoleAssignmentsByAssignee = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-25",
		Query: `DELETE FROM "ROLE_ASSIGNMENT" ` +
			`WHERE ASSIGNEE_TYPE = $1 AND ASSIGNEE_ID = $2 AND DEPLOYMENT_ID = $3`,
	}

	// queryCheckRoleNameExists checks if a role name already exists for a given organization unit.
	queryCheckRoleNameExists = dbmodel.DBQuery{
		ID:    "RLQ-ROLE_MGT-14",
		Query: `SELECT COUNT(*) as count FROM "ROLE" WHERE OU_ID = $1 AND NAME = $2 AND DEPLOYMENT_ID = $3`,
	}

	// queryCheckRoleNameExistsExcludingID checks if a role name exists for an OU excluding a specific role ID.
	queryCheckRoleNameExistsExcludingID = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-15",
		Query: `SELECT COUNT(*) as count FROM "ROLE"
			WHERE OU_ID = $1 AND NAME = $2 AND ID != $3 AND DEPLOYMENT_ID = $4`,
	}

	// queryCheckRoleExists checks if a role exists by its ID.
	queryCheckRoleExists = dbmodel.DBQuery{
		ID:    "RLQ-ROLE_MGT-16",
		Query: `SELECT COUNT(*) as count FROM "ROLE" WHERE ID = $1 AND DEPLOYMENT_ID = $2`,
	}

	// queryGetRoleAssignmentsByType retrieves assignments for a role filtered by assignee type with pagination.
	queryGetRoleAssignmentsByType = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-17",
		Query: `SELECT ASSIGNEE_ID, ASSIGNEE_TYPE, ASSIGNMENT_OU_ID, SHARING_POLICY_ID FROM "ROLE_ASSIGNMENT"
			WHERE ROLE_ID = $1 AND ASSIGNEE_TYPE = $5 AND DEPLOYMENT_ID = $4 ORDER BY CREATED_AT LIMIT $2 OFFSET $3`,
	}

	// queryGetRoleAssignmentsCountByType retrieves the total count of assignments for a role filtered by type.
	queryGetRoleAssignmentsCountByType = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-18",
		Query: `SELECT COUNT(*) as total FROM "ROLE_ASSIGNMENT"
			WHERE ROLE_ID = $1 AND ASSIGNEE_TYPE = $3 AND DEPLOYMENT_ID = $2`,
	}

	// queryGetRoleListByOUID retrieves a list of roles belonging to an organization unit with pagination.
	queryGetRoleListByOUID = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-23",
		Query: `SELECT ID, OU_ID, PROJECT_ID, NAME, DESCRIPTION FROM "ROLE" ` +
			`WHERE OU_ID = $1 AND DEPLOYMENT_ID = $4 ORDER BY CREATED_AT DESC LIMIT $2 OFFSET $3`,
	}

	// queryGetRoleListCountByOUID retrieves the total count of roles belonging to an organization unit.
	queryGetRoleListCountByOUID = dbmodel.DBQuery{
		ID:    "RLQ-ROLE_MGT-24",
		Query: `SELECT COUNT(*) as total FROM "ROLE" WHERE OU_ID = $1 AND DEPLOYMENT_ID = $2`,
	}

	// queryGetRoleListByProject retrieves the roles of a project with pagination.
	queryGetRoleListByProject = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-44",
		Query: `SELECT ID, OU_ID, PROJECT_ID, NAME, DESCRIPTION FROM "ROLE" ` +
			`WHERE PROJECT_ID = $1 AND DEPLOYMENT_ID = $4 ORDER BY CREATED_AT DESC, ID DESC LIMIT $2 OFFSET $3`,
	}

	// queryGetRoleListCountByProject retrieves the total count of the roles of a project.
	queryGetRoleListCountByProject = dbmodel.DBQuery{
		ID:    "RLQ-ROLE_MGT-45",
		Query: `SELECT COUNT(*) as total FROM "ROLE" WHERE PROJECT_ID = $1 AND DEPLOYMENT_ID = $2`,
	}

	// queryGetRoleListByProjectAndOUID retrieves the roles of a project that an organization unit owns,
	// with pagination.
	queryGetRoleListByProjectAndOUID = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-46",
		Query: `SELECT ID, OU_ID, PROJECT_ID, NAME, DESCRIPTION FROM "ROLE" ` +
			`WHERE PROJECT_ID = $1 AND OU_ID = $2 AND DEPLOYMENT_ID = $5 ` +
			`ORDER BY CREATED_AT DESC, ID DESC LIMIT $3 OFFSET $4`,
	}

	// queryGetRoleListCountByProjectAndOUID retrieves the total count of the roles of a project that an
	// organization unit owns.
	queryGetRoleListCountByProjectAndOUID = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-47",
		Query: `SELECT COUNT(*) as total FROM "ROLE" ` +
			`WHERE PROJECT_ID = $1 AND OU_ID = $2 AND DEPLOYMENT_ID = $3`,
	}

	// queryGetRoleAssignmentsInOU retrieves the assignments made in one organization unit for a role.
	queryGetRoleAssignmentsInOU = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-30",
		Query: `SELECT ASSIGNEE_ID, ASSIGNEE_TYPE, ASSIGNMENT_OU_ID, SHARING_POLICY_ID FROM "ROLE_ASSIGNMENT"
			WHERE ROLE_ID = $1 AND ASSIGNMENT_OU_ID = $2 AND DEPLOYMENT_ID = $5
			ORDER BY CREATED_AT LIMIT $3 OFFSET $4`,
	}

	// queryGetRoleAssignmentsCountInOU counts the assignments made in one organization unit for a role.
	queryGetRoleAssignmentsCountInOU = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-31",
		Query: `SELECT COUNT(*) as total FROM "ROLE_ASSIGNMENT"
			WHERE ROLE_ID = $1 AND ASSIGNMENT_OU_ID = $2 AND DEPLOYMENT_ID = $3`,
	}

	// queryGetRoleAssignmentsByTypeInOU retrieves the assignments of one assignee type made in one
	// organization unit for a role.
	queryGetRoleAssignmentsByTypeInOU = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-32",
		Query: `SELECT ASSIGNEE_ID, ASSIGNEE_TYPE, ASSIGNMENT_OU_ID, SHARING_POLICY_ID FROM "ROLE_ASSIGNMENT"
			WHERE ROLE_ID = $1 AND ASSIGNEE_TYPE = $2 AND ASSIGNMENT_OU_ID = $3 AND DEPLOYMENT_ID = $6
			ORDER BY CREATED_AT LIMIT $4 OFFSET $5`,
	}

	// queryGetRoleAssignmentsCountByTypeInOU counts the assignments of one assignee type made in one
	// organization unit for a role.
	queryGetRoleAssignmentsCountByTypeInOU = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-33",
		Query: `SELECT COUNT(*) as total FROM "ROLE_ASSIGNMENT"
			WHERE ROLE_ID = $1 AND ASSIGNEE_TYPE = $2 AND ASSIGNMENT_OU_ID = $3 AND DEPLOYMENT_ID = $4`,
	}

	// queryDeleteRoleAssignmentsInOU deletes every assignment made in one organization unit for a role.
	queryDeleteRoleAssignmentsInOU = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-34",
		Query: `DELETE FROM "ROLE_ASSIGNMENT" WHERE ROLE_ID = $1 AND ASSIGNMENT_OU_ID = $2 AND DEPLOYMENT_ID = $3 ` +
			`RETURNING ASSIGNEE_ID, ASSIGNEE_TYPE, ASSIGNMENT_OU_ID, SHARING_POLICY_ID`,
	}

	// queryGetMandatedAssignmentsByPolicy lists the assignments a sharing policy mandates.
	queryGetMandatedAssignmentsByPolicy = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-36",
		Query: `SELECT ROLE_ID, ASSIGNEE_ID, ASSIGNEE_TYPE, ASSIGNMENT_OU_ID, SHARING_POLICY_ID FROM "ROLE_ASSIGNMENT"
			WHERE SHARING_POLICY_ID = $1 AND DEPLOYMENT_ID = $2 ORDER BY CREATED_AT`,
	}

	// queryDeleteMandatedAssignmentsByPolicy deletes every assignment a sharing policy mandates.
	queryDeleteMandatedAssignmentsByPolicy = dbmodel.DBQuery{
		ID:    "RLQ-ROLE_MGT-37",
		Query: `DELETE FROM "ROLE_ASSIGNMENT" WHERE SHARING_POLICY_ID = $1 AND DEPLOYMENT_ID = $2`,
	}

	// queryDeleteMandatedAssignmentsByPolicyInOU deletes the assignments a sharing policy mandates in one
	// organization unit.
	queryDeleteMandatedAssignmentsByPolicyInOU = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-38",
		Query: `DELETE FROM "ROLE_ASSIGNMENT" ` +
			`WHERE SHARING_POLICY_ID = $1 AND ASSIGNMENT_OU_ID = $2 AND DEPLOYMENT_ID = $3`,
	}

	// queryGetMandatedAssignmentsByRole lists the assignments sharing policies mandate for a role.
	queryGetMandatedAssignmentsByRole = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-39",
		Query: `SELECT ASSIGNEE_ID, ASSIGNEE_TYPE, ASSIGNMENT_OU_ID, SHARING_POLICY_ID FROM "ROLE_ASSIGNMENT"
			WHERE ROLE_ID = $1 AND SHARING_POLICY_ID <> '' AND DEPLOYMENT_ID = $2`,
	}

	// queryGetMandatedAssignmentsByRoleInOU lists the assignments sharing policies mandate for a role in
	// one organization unit.
	queryGetMandatedAssignmentsByRoleInOU = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-40",
		Query: `SELECT ASSIGNEE_ID, ASSIGNEE_TYPE, ASSIGNMENT_OU_ID, SHARING_POLICY_ID FROM "ROLE_ASSIGNMENT"
			WHERE ROLE_ID = $1 AND ASSIGNMENT_OU_ID = $2 AND SHARING_POLICY_ID <> '' AND DEPLOYMENT_ID = $3`,
	}

	// queryGetMandatedAssignmentsOfAssignee lists the assignments sharing policies mandate for a role to one
	// assignee in one organization unit.
	queryGetMandatedAssignmentsOfAssignee = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-50",
		Query: `SELECT ASSIGNEE_ID, ASSIGNEE_TYPE, ASSIGNMENT_OU_ID, SHARING_POLICY_ID FROM "ROLE_ASSIGNMENT"
			WHERE ROLE_ID = $1 AND ASSIGNMENT_OU_ID = $2 AND ASSIGNEE_ID = $3 AND SHARING_POLICY_ID <> ''
			AND DEPLOYMENT_ID = $4`,
	}

	// queryGetMandatedRoleUnits lists each role a sharing policy mandates in an organization unit, once.
	queryGetMandatedRoleUnits = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-41",
		Query: `SELECT DISTINCT SHARING_POLICY_ID, ROLE_ID, ASSIGNMENT_OU_ID FROM "ROLE_ASSIGNMENT"
			WHERE SHARING_POLICY_ID <> '' AND DEPLOYMENT_ID = $1
			ORDER BY SHARING_POLICY_ID, ROLE_ID, ASSIGNMENT_OU_ID`,
	}

	// queryDeleteMandatedAssignmentsByPolicyRoleInOU deletes the assignments a sharing policy mandates for one role in
	// one organization unit.
	queryDeleteMandatedAssignmentsByPolicyRoleInOU = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-42",
		Query: `DELETE FROM "ROLE_ASSIGNMENT" ` +
			`WHERE SHARING_POLICY_ID = $1 AND ASSIGNMENT_OU_ID = $2 AND ROLE_ID = $3 AND DEPLOYMENT_ID = $4`,
	}

	// queryCountAssigneeAssignments counts an assignee's role assignments.
	queryCountAssigneeAssignments = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-43",
		Query: `SELECT COUNT(*) as count FROM "ROLE_ASSIGNMENT" ` +
			`WHERE ASSIGNEE_TYPE = $1 AND ASSIGNEE_ID = $2 AND DEPLOYMENT_ID = $3`,
	}

	// queryCountOUPermissionsOfResourceServer counts the permissions of a resource server held by the roles an
	// organization unit owns.
	queryCountOUPermissionsOfResourceServer = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-52",
		Query: `SELECT COUNT(*) as count FROM "ROLE_PERMISSION" P ` +
			`JOIN "ROLE" R ON R.ID = P.ROLE_ID AND R.DEPLOYMENT_ID = P.DEPLOYMENT_ID ` +
			`WHERE P.RESOURCE_SERVER_ID = $1 AND R.OU_ID = $2 AND P.DEPLOYMENT_ID = $3`,
	}

	// queryGetRolesByPermission retrieves the roles that grant a permission on a resource server.
	queryGetRolesByPermission = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-44",
		Query: `SELECT DISTINCT R.ID, R.OU_ID, R.NAME, R.DESCRIPTION FROM "ROLE" R ` +
			`JOIN "ROLE_PERMISSION" P ON P.ROLE_ID = R.ID AND P.DEPLOYMENT_ID = R.DEPLOYMENT_ID ` +
			`WHERE P.RESOURCE_SERVER_ID = $1 AND P.PERMISSION = $2 AND R.DEPLOYMENT_ID = $3 ORDER BY R.NAME`,
	}

	// queryGetDirectEntityRoleIDs retrieves the roles assigned directly to an entity in an organization
	// unit, leaving out the assignments a sharing policy mandates.
	queryGetDirectEntityRoleIDs = dbmodel.DBQuery{
		ID: "RLQ-ROLE_MGT-49",
		Query: `SELECT ROLE_ID FROM "ROLE_ASSIGNMENT" ` +
			`WHERE ASSIGNEE_TYPE = 'entity' AND ASSIGNEE_ID = $1 AND ASSIGNMENT_OU_ID = $2 ` +
			`AND SHARING_POLICY_ID = '' AND DEPLOYMENT_ID = $3`,
	}
)

// buildGetRolesByNamesQuery constructs a query to fetch roles by a list of names, regardless of
// organization unit. A name may match more than one role, unlike an ID.
func buildGetRolesByNamesQuery(names []string, deploymentID string) (dbmodel.DBQuery, []interface{}, error) {
	if len(names) == 0 {
		return dbmodel.DBQuery{}, nil, fmt.Errorf("names list cannot be empty")
	}
	return buildGetRolesInQuery("RLQ-ROLE_MGT-29", "NAME", len(names)), toArgs(names, deploymentID), nil
}

// buildGetRolesInQuery constructs a query selecting the roles whose column matches one of count values,
// followed by the deployment ID.
func buildGetRolesInQuery(queryID, column string, count int) dbmodel.DBQuery {
	placeholders := make([]string, count)
	for i := range count {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
	}

	deploymentPlaceholder := fmt.Sprintf("$%d", count+1)
	baseQuery := `SELECT ID, OU_ID, PROJECT_ID, NAME, DESCRIPTION FROM "ROLE" WHERE ` + column +
		` IN (%s) AND DEPLOYMENT_ID = %s`
	queryString := fmt.Sprintf(baseQuery, strings.Join(placeholders, ","), deploymentPlaceholder)

	return dbmodel.DBQuery{
		ID:    queryID,
		Query: queryString,
	}
}

// toArgs binds the values of an IN list followed by the deployment ID.
func toArgs(values []string, deploymentID string) []interface{} {
	args := make([]interface{}, 0, len(values)+1)
	for _, v := range values {
		args = append(args, v)
	}
	return append(args, deploymentID)
}

// assignmentOUCondition narrows a role assignment condition to the assignments made in one
// organization unit, numbered at index, or leaves it open when no unit is given.
func assignmentOUCondition(assignmentOUID string, index int) string {
	if assignmentOUID == "" {
		return ""
	}
	return fmt.Sprintf(" AND ra.ASSIGNMENT_OU_ID = $%d", index)
}

// buildAuthorizedPermissionsQuery constructs a database-specific query to retrieve authorized permissions
// for an entity and/or groups from their assigned roles.
func buildAuthorizedPermissionsQuery(
	entityID string,
	groupIDs, roleIDs []string,
	assignmentOUID string,
	resourceServerID string,
	requestedPermissions []string,
	deploymentID string,
) (dbmodel.DBQuery, []interface{}) {
	// Base query structure. LEFT JOIN, not INNER JOIN: a role named directly in roleIDs (an
	// externally derived role, holding no stored assignment) must still surface its permissions.
	baseQuery := `SELECT DISTINCT rp.PERMISSION
		FROM "ROLE_PERMISSION" rp
		LEFT JOIN "ROLE_ASSIGNMENT" ra ON rp.ROLE_ID = ra.ROLE_ID AND rp.DEPLOYMENT_ID = $1 AND ra.DEPLOYMENT_ID = $1
		WHERE rp.DEPLOYMENT_ID = $1 AND `

	var where []string

	// Pre-allocate args slice with estimated capacity
	argsCapacity := 1 + len(groupIDs) + len(roleIDs) + len(requestedPermissions) // +1 for DEPLOYMENT_ID
	if entityID != "" {
		argsCapacity++
	}
	if resourceServerID != "" {
		argsCapacity++
	}
	args := make([]interface{}, 0, argsCapacity)
	args = append(args, deploymentID)
	paramIndex := 2 // Start from $2 since $1 is DEPLOYMENT_ID

	// Build entity condition if entityID is provided
	if entityID != "" {
		ouCondition := assignmentOUCondition(assignmentOUID, paramIndex+1)
		where = append(where,
			fmt.Sprintf("(ra.ASSIGNEE_TYPE = 'entity' AND ra.ASSIGNEE_ID = $%d%s)", paramIndex, ouCondition))
		args = append(args, entityID)
		paramIndex++
		if assignmentOUID != "" {
			args = append(args, assignmentOUID)
			paramIndex++
		}
	}

	// Build group condition if groupIDs are provided
	if len(groupIDs) > 0 {
		groupPlaceholders := make([]string, len(groupIDs))

		for i, groupID := range groupIDs {
			groupPlaceholders[i] = fmt.Sprintf("$%d", paramIndex+i)
			args = append(args, groupID)
		}

		ouCondition := assignmentOUCondition(assignmentOUID, paramIndex+len(groupIDs))
		if assignmentOUID != "" {
			args = append(args, assignmentOUID)
		}
		where = append(where,
			fmt.Sprintf("(ra.ASSIGNEE_TYPE = 'group' AND ra.ASSIGNEE_ID IN (%s)%s)",
				strings.Join(groupPlaceholders, ","), ouCondition))
		if assignmentOUID != "" {
			paramIndex++
		}
		paramIndex += len(groupIDs)
	}

	// Build the role condition if roleIDs are provided. Matched directly against rp.ROLE_ID, not
	// through ra, so it needs no assignment row at all.
	if len(roleIDs) > 0 {
		rolePlaceholders := make([]string, len(roleIDs))

		for i, roleID := range roleIDs {
			rolePlaceholders[i] = fmt.Sprintf("$%d", paramIndex+i)
			args = append(args, roleID)
		}

		where = append(where,
			fmt.Sprintf("rp.ROLE_ID IN (%s)", strings.Join(rolePlaceholders, ",")))
		paramIndex += len(roleIDs)
	}

	var scopeWhere []string
	if resourceServerID != "" {
		scopeWhere = append(scopeWhere, fmt.Sprintf("rp.RESOURCE_SERVER_ID = $%d", paramIndex))
		args = append(args, resourceServerID)
		paramIndex++
	}

	// Build permission condition
	permPlaceholders := make([]string, len(requestedPermissions))

	for i, perm := range requestedPermissions {
		permPlaceholders[i] = fmt.Sprintf("$%d", paramIndex+i)
		args = append(args, perm)
	}

	// Construct the query: AND together the subject block, the optional
	// resource-server scope, and the permission block.
	conditions := append([]string{"(" + strings.Join(where, " OR ") + ")"}, scopeWhere...)
	if len(requestedPermissions) > 0 {
		conditions = append(conditions,
			fmt.Sprintf("rp.PERMISSION IN (%s)", strings.Join(permPlaceholders, ",")))
	}
	queryString := baseQuery + strings.Join(conditions, " AND ") + " ORDER BY rp.PERMISSION"

	query := dbmodel.DBQuery{
		ID:    "RLQ-ROLE_MGT-20",
		Query: queryString,
	}

	return query, args
}

// buildAllPermissionsForAssigneesQuery retrieves every permission granted to an entity and/or
// groups by their assigned roles, across all resource servers. Unlike
// buildAuthorizedPermissionsQuery it applies no filters, since the permissions to ask about are
// exactly what is being discovered.
func buildAllPermissionsForAssigneesQuery(
	entityID string,
	groupIDs []string,
	deploymentID string,
) (dbmodel.DBQuery, []interface{}) {
	const queryID = "RLQ-ROLE_MGT-26"

	if entityID == "" && len(groupIDs) == 0 {
		matchNothing := `SELECT RESOURCE_SERVER_ID, PERMISSION FROM "ROLE_PERMISSION" WHERE 1=0`
		return dbmodel.DBQuery{
			ID:    queryID,
			Query: matchNothing,
		}, []interface{}{}
	}

	baseQuery := `SELECT DISTINCT ra.ASSIGNMENT_OU_ID, rp.RESOURCE_SERVER_ID, rp.PERMISSION
		FROM "ROLE_PERMISSION" rp
		INNER JOIN "ROLE_ASSIGNMENT" ra ON rp.ROLE_ID = ra.ROLE_ID AND rp.DEPLOYMENT_ID = $1 AND ra.DEPLOYMENT_ID = $1
		WHERE rp.DEPLOYMENT_ID = $1 AND `

	var where []string

	argsCapacity := 1 + len(groupIDs) // +1 for DEPLOYMENT_ID
	if entityID != "" {
		argsCapacity++
	}
	args := make([]interface{}, 0, argsCapacity)
	args = append(args, deploymentID)
	paramIndex := 2 // Start from $2 since $1 is DEPLOYMENT_ID.

	if entityID != "" {
		where = append(where,
			fmt.Sprintf("(ra.ASSIGNEE_TYPE = 'entity' AND ra.ASSIGNEE_ID = $%d)", paramIndex))
		args = append(args, entityID)
		paramIndex++
	}

	if len(groupIDs) > 0 {
		groupPlaceholders := make([]string, len(groupIDs))
		for i, groupID := range groupIDs {
			groupPlaceholders[i] = fmt.Sprintf("$%d", paramIndex+i)
			args = append(args, groupID)
		}
		where = append(where,
			fmt.Sprintf("(ra.ASSIGNEE_TYPE = 'group' AND ra.ASSIGNEE_ID IN (%s))",
				strings.Join(groupPlaceholders, ",")))
	}

	orderBy := " ORDER BY ra.ASSIGNMENT_OU_ID, rp.RESOURCE_SERVER_ID, rp.PERMISSION"
	queryString := baseQuery + "(" + strings.Join(where, " OR ") + ")" + orderBy

	return dbmodel.DBQuery{
		ID:    queryID,
		Query: queryString,
	}, args
}

// buildUserRolesQuery constructs a database-specific query to retrieve role names
// assigned to an entity directly and/or through group membership.
func buildUserRolesQuery(
	entityID string,
	groupIDs []string,
	assignmentOUID string,
	deploymentID string,
) (dbmodel.DBQuery, []interface{}) {
	baseQuery := `SELECT DISTINCT r.NAME
		FROM "ROLE" r
		INNER JOIN "ROLE_ASSIGNMENT" ra ON r.ID = ra.ROLE_ID AND r.DEPLOYMENT_ID = $1 AND ra.DEPLOYMENT_ID = $1
		WHERE r.DEPLOYMENT_ID = $1 AND `

	var where []string

	argsCapacity := 1 + len(groupIDs) // +1 for DEPLOYMENT_ID
	if entityID != "" {
		argsCapacity++
	}
	args := make([]interface{}, 0, argsCapacity)
	args = append(args, deploymentID)
	paramIndex := 2 // Start from $2 since $1 is DEPLOYMENT_ID

	// Build entity condition if entityID is provided
	if entityID != "" {
		ouCondition := assignmentOUCondition(assignmentOUID, paramIndex+1)
		where = append(where,
			fmt.Sprintf("(ra.ASSIGNEE_TYPE = 'entity' AND ra.ASSIGNEE_ID = $%d%s)", paramIndex, ouCondition))
		args = append(args, entityID)
		paramIndex++
		if assignmentOUID != "" {
			args = append(args, assignmentOUID)
			paramIndex++
		}
	}

	// Build group condition if groupIDs are provided
	if len(groupIDs) > 0 {
		groupPlaceholders := make([]string, len(groupIDs))

		for i, groupID := range groupIDs {
			groupPlaceholders[i] = fmt.Sprintf("$%d", paramIndex+i)
			args = append(args, groupID)
		}

		ouCondition := assignmentOUCondition(assignmentOUID, paramIndex+len(groupIDs))
		if assignmentOUID != "" {
			args = append(args, assignmentOUID)
		}
		where = append(where,
			fmt.Sprintf("(ra.ASSIGNEE_TYPE = 'group' AND ra.ASSIGNEE_ID IN (%s)%s)",
				strings.Join(groupPlaceholders, ","), ouCondition))
	}

	// Construct the query
	queryString := baseQuery +
		"(" + strings.Join(where, " OR ") + ")" +
		" ORDER BY r.NAME"

	query := dbmodel.DBQuery{
		ID:    "RLQ-ROLE_MGT-21",
		Query: queryString,
	}

	return query, args
}

// buildEntityRoleIDsQuery constructs a database-specific query to retrieve the IDs of roles
// assigned to an entity directly and/or through group membership. Unlike buildUserRolesQuery
// this does not join the ROLE table, so it returns assignments even when the role itself
// lives only in a declarative file-based store. Used by the composite store to bridge the
// gap between DB-stored assignments and file-stored role definitions for permission lookup.
func buildEntityRoleIDsQuery(
	entityID string,
	groupIDs []string,
	assignmentOUID string,
	deploymentID string,
) (dbmodel.DBQuery, []interface{}) {
	return buildAssigneeAssignmentsQuery("RLQ-ROLE_MGT-22", "ra.ROLE_ID", entityID, groupIDs, assignmentOUID,
		deploymentID)
}

// buildEntityRoleAssignmentOUIDsQuery constructs a query for the roles assigned to an entity directly and through
// group membership, with the organization units each is assigned in.
func buildEntityRoleAssignmentOUIDsQuery(
	entityID string,
	groupIDs []string,
	deploymentID string,
) (dbmodel.DBQuery, []interface{}) {
	return buildAssigneeAssignmentsQuery("RLQ-ROLE_MGT-51", "ra.ROLE_ID, ra.ASSIGNMENT_OU_ID", entityID, groupIDs, "",
		deploymentID)
}

// buildAssigneeAssignmentsQuery constructs a query for the distinct values of columns of the role assignments
// made to an entity directly and/or through group membership, in assignmentOUID when one is given.
func buildAssigneeAssignmentsQuery(
	queryID, column string,
	entityID string,
	groupIDs []string,
	assignmentOUID string,
	deploymentID string,
) (dbmodel.DBQuery, []interface{}) {
	baseQuery := `SELECT DISTINCT ` + column + `
		FROM "ROLE_ASSIGNMENT" ra
		WHERE ra.DEPLOYMENT_ID = $1 AND `

	var where []string

	argsCapacity := 1 + len(groupIDs)
	if entityID != "" {
		argsCapacity++
	}
	args := make([]interface{}, 0, argsCapacity)
	args = append(args, deploymentID)
	paramIndex := 2

	if entityID != "" {
		ouCondition := assignmentOUCondition(assignmentOUID, paramIndex+1)
		where = append(where,
			fmt.Sprintf("(ra.ASSIGNEE_TYPE = 'entity' AND ra.ASSIGNEE_ID = $%d%s)", paramIndex, ouCondition))
		args = append(args, entityID)
		paramIndex++
		if assignmentOUID != "" {
			args = append(args, assignmentOUID)
			paramIndex++
		}
	}

	if len(groupIDs) > 0 {
		groupPlaceholders := make([]string, len(groupIDs))

		for i, groupID := range groupIDs {
			groupPlaceholders[i] = fmt.Sprintf("$%d", paramIndex+i)
			args = append(args, groupID)
		}

		ouCondition := assignmentOUCondition(assignmentOUID, paramIndex+len(groupIDs))
		if assignmentOUID != "" {
			args = append(args, assignmentOUID)
		}
		where = append(where,
			fmt.Sprintf("(ra.ASSIGNEE_TYPE = 'group' AND ra.ASSIGNEE_ID IN (%s)%s)",
				strings.Join(groupPlaceholders, ","), ouCondition))
	}

	queryString := baseQuery +
		"(" + strings.Join(where, " OR ") + ")"

	query := dbmodel.DBQuery{
		ID:    queryID,
		Query: queryString,
	}

	return query, args
}

// buildGetRolesByIDsQuery constructs a query to fetch roles by a list of IDs.
func buildGetRolesByIDsQuery(ids []string, deploymentID string) (dbmodel.DBQuery, []interface{}, error) {
	if len(ids) == 0 {
		return dbmodel.DBQuery{}, nil, fmt.Errorf("ids list cannot be empty")
	}
	return buildGetRolesInQuery("RLQ-ROLE_MGT-35", "ID", len(ids)), toArgs(ids, deploymentID), nil
}

// buildGetDirectAssignmentsQuery constructs a query selecting the direct assignments of the role in the
// organization unit to any of the assignee IDs.
func buildGetDirectAssignmentsQuery(roleID, ouID string, assigneeIDs []string, deploymentID string) (
	dbmodel.DBQuery, []interface{}, error) {
	if len(assigneeIDs) == 0 {
		return dbmodel.DBQuery{}, nil, fmt.Errorf("assignee ids list cannot be empty")
	}
	placeholders := make([]string, len(assigneeIDs))
	args := make([]interface{}, 0, len(assigneeIDs)+3)
	args = append(args, roleID, ouID)
	for i, assigneeID := range assigneeIDs {
		placeholders[i] = fmt.Sprintf("$%d", i+3)
		args = append(args, assigneeID)
	}
	args = append(args, deploymentID)

	baseQuery := `SELECT ASSIGNEE_ID, ASSIGNEE_TYPE, ASSIGNMENT_OU_ID, SHARING_POLICY_ID FROM "ROLE_ASSIGNMENT" ` +
		`WHERE ROLE_ID = %s AND ASSIGNMENT_OU_ID = %s AND SHARING_POLICY_ID = '' ` +
		`AND ASSIGNEE_ID IN (%s) AND DEPLOYMENT_ID = %s`
	queryString := fmt.Sprintf(baseQuery, "$1", "$2", strings.Join(placeholders, ","),
		fmt.Sprintf("$%d", len(assigneeIDs)+3))

	return dbmodel.DBQuery{
		ID:    "RLQ-ROLE_MGT-48",
		Query: queryString,
	}, args, nil
}

// resourcePermissionsFromMap converts a resource-server-keyed map into []ResourcePermissions,
// deduplicating and sorting so the order is stable.
func resourcePermissionsFromMap(byResourceServer map[string][]string) []ResourcePermissions {
	if len(byResourceServer) == 0 {
		return []ResourcePermissions{}
	}

	resourceServerIDs := make([]string, 0, len(byResourceServer))
	for resourceServerID := range byResourceServer {
		resourceServerIDs = append(resourceServerIDs, resourceServerID)
	}
	sort.Strings(resourceServerIDs)

	result := make([]ResourcePermissions, 0, len(resourceServerIDs))
	for _, resourceServerID := range resourceServerIDs {
		seen := make(map[string]bool, len(byResourceServer[resourceServerID]))
		permissions := make([]string, 0, len(byResourceServer[resourceServerID]))
		for _, permission := range byResourceServer[resourceServerID] {
			if seen[permission] {
				continue
			}
			seen[permission] = true
			permissions = append(permissions, permission)
		}
		sort.Strings(permissions)
		result = append(result, ResourcePermissions{
			ResourceServerID: resourceServerID,
			Permissions:      permissions,
		})
	}
	return result
}

// addPermission records a permission of a resource server under the organization unit the role holding it is
// assigned in.
func addPermission(byOU map[string]map[string][]string, ouID, resourceServerID, permission string) {
	if byOU[ouID] == nil {
		byOU[ouID] = make(map[string][]string)
	}
	byOU[ouID][resourceServerID] = append(byOU[ouID][resourceServerID], permission)
}

// permissionsByOUFromMap groups each organization unit's permissions by resource server.
func permissionsByOUFromMap(byOU map[string]map[string][]string) map[string][]ResourcePermissions {
	result := make(map[string][]ResourcePermissions, len(byOU))
	for ouID, byResourceServer := range byOU {
		result[ouID] = resourcePermissionsFromMap(byResourceServer)
	}
	return result
}

// mergePermissionsByOU unions permissions keyed by assignment organization unit from several sources.
func mergePermissionsByOU(sources ...map[string][]ResourcePermissions) map[string][]ResourcePermissions {
	byOU := make(map[string]map[string][]string)
	for _, source := range sources {
		for ouID, permissions := range source {
			for _, rp := range permissions {
				for _, permission := range rp.Permissions {
					addPermission(byOU, ouID, rp.ResourceServerID, permission)
				}
			}
		}
	}
	return permissionsByOUFromMap(byOU)
}
