// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package resource

import (
	dbmodel "github.com/thunder-id/thunderid/internal/system/database/model"
)

// Resource Server Queries
var (
	// queryCreateResourceServer creates a new resource server.
	queryCreateResourceServer = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-01",
		Query: `INSERT INTO "RESOURCE_SERVER"
			(ID, OU_ID, PROJECT_ID, NAME, DESCRIPTION, IDENTIFIER, TYPE, PROPERTIES, DEPLOYMENT_ID)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
	}

	// queryGetResourceServerByID retrieves a resource server by ID.
	queryGetResourceServerByID = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-02",
		Query: `SELECT ID, OU_ID, PROJECT_ID, NAME, DESCRIPTION, IDENTIFIER, TYPE, PROPERTIES
			FROM "RESOURCE_SERVER"
			WHERE ID = $1 AND DEPLOYMENT_ID = $2`,
	}

	// queryGetResourceServersByIDs retrieves the resource servers with the IDs in a JSON array.
	queryGetResourceServersByIDs = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-48",
		PostgresQuery: `SELECT ID, OU_ID, PROJECT_ID, NAME, DESCRIPTION, IDENTIFIER, TYPE, PROPERTIES
			FROM "RESOURCE_SERVER"
			WHERE ID IN (SELECT value::text FROM json_array_elements_text($1::json)) AND DEPLOYMENT_ID = $2`,
		SQLiteQuery: `SELECT ID, OU_ID, PROJECT_ID, NAME, DESCRIPTION, IDENTIFIER, TYPE, PROPERTIES
			FROM "RESOURCE_SERVER"
			WHERE ID IN (SELECT value FROM json_each($1)) AND DEPLOYMENT_ID = $2`,
	}

	// queryGetResourceServerList retrieves a list of resource servers with pagination.
	queryGetResourceServerList = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-03",
		Query: `SELECT ID, OU_ID, PROJECT_ID, NAME, DESCRIPTION, IDENTIFIER, TYPE, PROPERTIES
			FROM "RESOURCE_SERVER"
			WHERE DEPLOYMENT_ID = $3
			ORDER BY CREATED_AT DESC
			LIMIT $1 OFFSET $2`,
	}

	// queryGetResourceServerListCount retrieves the total count of resource servers.
	queryGetResourceServerListCount = dbmodel.DBQuery{
		ID:    "RSQ-RES_MGT-04",
		Query: `SELECT COUNT(*) as total FROM "RESOURCE_SERVER" WHERE DEPLOYMENT_ID = $1`,
	}

	// queryUpdateResourceServer updates a resource server.
	queryUpdateResourceServer = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-05",
		Query: `UPDATE "RESOURCE_SERVER"
			SET OU_ID = $1, PROJECT_ID = $2, NAME = $3, DESCRIPTION = $4, IDENTIFIER = $5, TYPE = $6,
			PROPERTIES = $7
			WHERE ID = $8 AND DEPLOYMENT_ID = $9`,
	}

	// queryDeleteResourceServer deletes a resource server.
	queryDeleteResourceServer = dbmodel.DBQuery{
		ID:    "RSQ-RES_MGT-06",
		Query: `DELETE FROM "RESOURCE_SERVER" WHERE ID = $1 AND DEPLOYMENT_ID = $2`,
	}

	// queryCheckResourceServerNameExists checks if a resource server name already exists.
	queryCheckResourceServerNameExists = dbmodel.DBQuery{
		ID:    "RSQ-RES_MGT-07",
		Query: `SELECT COUNT(*) as count FROM "RESOURCE_SERVER" WHERE NAME = $1 AND DEPLOYMENT_ID = $2`,
	}

	// queryCheckResourceServerIdentifierExists retrieves the resource server identifiers that equal an identifier
	// or match its lowercased normal form with or without a trailing "/".
	queryCheckResourceServerIdentifierExists = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-33",
		Query: `SELECT IDENTIFIER FROM "RESOURCE_SERVER"
			WHERE (IDENTIFIER = $1 OR LOWER(IDENTIFIER) IN ($2, $3)) AND DEPLOYMENT_ID = $4`,
	}

	// queryGetResourceServerByIdentifier retrieves a resource server by identifier.
	queryGetResourceServerByIdentifier = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-34",
		Query: `SELECT ID, OU_ID, PROJECT_ID, NAME, DESCRIPTION, IDENTIFIER, TYPE, PROPERTIES
			FROM "RESOURCE_SERVER"
			WHERE IDENTIFIER = $1 AND DEPLOYMENT_ID = $2`,
	}

	// queryCheckResourceServerHasDependencies checks if resource server has resources or actions.
	queryCheckResourceServerHasDependencies = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-09",
		Query: `SELECT COUNT(*) as count FROM (
			SELECT 1 FROM "RESOURCE" r
				WHERE r.RESOURCE_SERVER_ID = $1 AND r.DEPLOYMENT_ID = $2
			UNION ALL
			SELECT 1 FROM "ACTION" a
				WHERE a.RESOURCE_SERVER_ID = $1 AND a.RESOURCE_ID IS NULL AND a.DEPLOYMENT_ID = $2
			LIMIT 1
		) as dependencies`,
	}

	// queryGetResourceServerListByOUID retrieves a list of resource servers owned by an organization unit
	// with pagination.
	queryGetResourceServerListByOUID = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-41",
		Query: `SELECT ID, OU_ID, PROJECT_ID, NAME, DESCRIPTION, IDENTIFIER, TYPE, PROPERTIES
			FROM "RESOURCE_SERVER"
			WHERE OU_ID = $1 AND DEPLOYMENT_ID = $4
			ORDER BY CREATED_AT DESC, ID DESC
			LIMIT $2 OFFSET $3`,
	}

	// queryGetResourceServerListCountByOUID retrieves the total count of resource servers owned by an
	// organization unit.
	queryGetResourceServerListCountByOUID = dbmodel.DBQuery{
		ID:    "RSQ-RES_MGT-42",
		Query: `SELECT COUNT(*) as total FROM "RESOURCE_SERVER" WHERE OU_ID = $1 AND DEPLOYMENT_ID = $2`,
	}
)

// Resource server project queries
var (
	// queryGetResourceServerListByProject retrieves a list of the resource servers of a project with pagination.
	queryGetResourceServerListByProject = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-43",
		Query: `SELECT ID, OU_ID, PROJECT_ID, NAME, DESCRIPTION, IDENTIFIER, TYPE, PROPERTIES
			FROM "RESOURCE_SERVER"
			WHERE PROJECT_ID = $1 AND DEPLOYMENT_ID = $4
			ORDER BY CREATED_AT DESC, ID DESC
			LIMIT $2 OFFSET $3`,
	}

	// queryGetResourceServerListCountByProject retrieves the total count of the resource servers of a project.
	queryGetResourceServerListCountByProject = dbmodel.DBQuery{
		ID:    "RSQ-RES_MGT-44",
		Query: `SELECT COUNT(*) as total FROM "RESOURCE_SERVER" WHERE PROJECT_ID = $1 AND DEPLOYMENT_ID = $2`,
	}

	// queryGetResourceServerListByProjectAndOUID retrieves a list of the resource servers of a project that
	// an organization unit owns, with pagination.
	queryGetResourceServerListByProjectAndOUID = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-46",
		Query: `SELECT ID, OU_ID, PROJECT_ID, NAME, DESCRIPTION, IDENTIFIER, TYPE, PROPERTIES
			FROM "RESOURCE_SERVER"
			WHERE PROJECT_ID = $1 AND OU_ID = $2 AND DEPLOYMENT_ID = $5
			ORDER BY CREATED_AT DESC, ID DESC
			LIMIT $3 OFFSET $4`,
	}

	// queryGetResourceServerListCountByProjectAndOUID retrieves the total count of the resource servers of a
	// project that an organization unit owns.
	queryGetResourceServerListCountByProjectAndOUID = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-47",
		Query: `SELECT COUNT(*) as total FROM "RESOURCE_SERVER"
			WHERE PROJECT_ID = $1 AND OU_ID = $2 AND DEPLOYMENT_ID = $3`,
	}
)

// Resource server organization-level queries
var (
	// queryGetResourceServerListOutsideProjects retrieves a list of the resource servers that belong to no
	// project with pagination.
	queryGetResourceServerListOutsideProjects = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-50",
		Query: `SELECT ID, OU_ID, PROJECT_ID, NAME, DESCRIPTION, IDENTIFIER, TYPE, PROPERTIES
			FROM "RESOURCE_SERVER"
			WHERE PROJECT_ID IS NULL AND DEPLOYMENT_ID = $3
			ORDER BY CREATED_AT DESC
			LIMIT $1 OFFSET $2`,
	}

	// queryGetResourceServerListCountOutsideProjects retrieves the total count of the resource servers that
	// belong to no project.
	queryGetResourceServerListCountOutsideProjects = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-49",
		Query: `SELECT COUNT(*) as total FROM "RESOURCE_SERVER"
			WHERE PROJECT_ID IS NULL AND DEPLOYMENT_ID = $1`,
	}
)

// providers.Resource Queries
var (
	// queryCreateResource creates a new resource.
	queryCreateResource = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-10",
		Query: `INSERT INTO "RESOURCE"
		        (ID, RESOURCE_SERVER_ID, NAME, HANDLE, DESCRIPTION, PERMISSION, PROPERTIES,
				PARENT_RESOURCE_ID, DEPLOYMENT_ID)
		        VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
	}

	// queryGetResourceByID retrieves a resource by ID.
	queryGetResourceByID = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-11",
		Query: `SELECT r.ID, r.NAME, r.HANDLE, r.DESCRIPTION, r.PERMISSION,
				r.PROPERTIES, pr.ID as PARENT_RESOURCE_ID
			FROM "RESOURCE" r
			LEFT JOIN "RESOURCE" pr ON r.PARENT_RESOURCE_ID = pr.ID AND pr.DEPLOYMENT_ID = r.DEPLOYMENT_ID
			WHERE r.ID = $1 AND r.RESOURCE_SERVER_ID = $2 AND r.DEPLOYMENT_ID = $3`,
	}

	// queryGetResourceList retrieves a list of resources with pagination.
	queryGetResourceList = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-12",
		Query: `SELECT r.ID, r.NAME, r.HANDLE, r.DESCRIPTION, r.PERMISSION,
				r.PROPERTIES, pr.ID as PARENT_RESOURCE_ID
			FROM "RESOURCE" r
			LEFT JOIN "RESOURCE" pr ON r.PARENT_RESOURCE_ID = pr.ID AND pr.DEPLOYMENT_ID = r.DEPLOYMENT_ID
			WHERE r.RESOURCE_SERVER_ID = $1 AND r.DEPLOYMENT_ID = $4
			ORDER BY r.CREATED_AT DESC LIMIT $2 OFFSET $3`,
	}

	// queryGetResourceListByParent retrieves resources by parent ID with pagination.
	queryGetResourceListByParent = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-13",
		Query: `SELECT r.ID, r.NAME, r.HANDLE, r.DESCRIPTION, r.PERMISSION,
				r.PROPERTIES, pr.ID as PARENT_RESOURCE_ID
			FROM "RESOURCE" r
			LEFT JOIN "RESOURCE" pr ON r.PARENT_RESOURCE_ID = pr.ID AND pr.DEPLOYMENT_ID = r.DEPLOYMENT_ID
			WHERE r.RESOURCE_SERVER_ID = $1 AND r.PARENT_RESOURCE_ID = $2 AND r.DEPLOYMENT_ID = $5
			ORDER BY r.CREATED_AT DESC LIMIT $3 OFFSET $4`,
	}

	// queryGetResourceListByNullParent retrieves top-level resources with pagination.
	queryGetResourceListByNullParent = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-14",
		Query: `SELECT r.ID, r.NAME, r.HANDLE, r.DESCRIPTION, r.PERMISSION,
				r.PROPERTIES, pr.ID as PARENT_RESOURCE_ID
			FROM "RESOURCE" r
		        LEFT JOIN "RESOURCE" pr ON r.PARENT_RESOURCE_ID = pr.ID AND pr.DEPLOYMENT_ID = r.DEPLOYMENT_ID
		        WHERE r.RESOURCE_SERVER_ID = $1 AND r.PARENT_RESOURCE_ID IS NULL AND r.DEPLOYMENT_ID = $4
		        ORDER BY r.CREATED_AT DESC LIMIT $2 OFFSET $3`,
	}

	// queryGetResourceListCount retrieves the total count of resources.
	queryGetResourceListCount = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-15",
		Query: `SELECT COUNT(*) as total
		        FROM "RESOURCE" r
		        WHERE r.RESOURCE_SERVER_ID = $1 AND r.DEPLOYMENT_ID = $2`,
	}

	// queryGetResourceListCountByParent retrieves count of resources by parent.
	queryGetResourceListCountByParent = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-16",
		Query: `SELECT COUNT(*) as total
		        FROM "RESOURCE" r
		        WHERE r.RESOURCE_SERVER_ID = $1 AND r.PARENT_RESOURCE_ID = $2 AND r.DEPLOYMENT_ID = $3`,
	}

	// queryGetResourceListCountByNullParent retrieves count of top-level resources.
	queryGetResourceListCountByNullParent = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-17",
		Query: `SELECT COUNT(*) as total
		        FROM "RESOURCE" r
		        WHERE r.RESOURCE_SERVER_ID = $1 AND r.PARENT_RESOURCE_ID IS NULL AND r.DEPLOYMENT_ID = $2`,
	}

	// queryUpdateResource updates a resource.
	queryUpdateResource = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-18",
		Query: `UPDATE "RESOURCE"
		        SET NAME = $1,
				    DESCRIPTION = $2,
		            PROPERTIES = $3
		        WHERE ID = $4
		          AND RESOURCE_SERVER_ID = $5
		          AND DEPLOYMENT_ID = $6`,
	}

	// queryUpdateResourcePermission updates only the permission field of a resource.
	queryUpdateResourcePermission = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-36",
		Query: `UPDATE "RESOURCE"
		        SET PERMISSION = $1
		        WHERE ID = $2
		          AND RESOURCE_SERVER_ID = $3
		          AND DEPLOYMENT_ID = $4`,
	}

	// queryDeleteResource deletes a resource.
	queryDeleteResource = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-19",
		Query: `DELETE FROM "RESOURCE"
		        WHERE ID = $1
		          AND RESOURCE_SERVER_ID = $2
		          AND DEPLOYMENT_ID = $3`,
	}

	// queryCheckResourceHandleExistsUnderParent checks if resource handle exists under same parent.
	queryCheckResourceHandleExistsUnderParent = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-20",
		Query: `SELECT COUNT(*) as count
		        FROM "RESOURCE" r WHERE r.RESOURCE_SERVER_ID = $1 AND r.HANDLE = $2
				AND r.PARENT_RESOURCE_ID = $3 AND r.DEPLOYMENT_ID = $4`,
	}

	// queryCheckResourceHandleExistsUnderNullParent checks if resource handle exists at top level.
	queryCheckResourceHandleExistsUnderNullParent = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-21",
		Query: `SELECT COUNT(*) as count
		        FROM "RESOURCE" r WHERE r.RESOURCE_SERVER_ID = $1 AND r.HANDLE = $2
				AND r.PARENT_RESOURCE_ID IS NULL AND r.DEPLOYMENT_ID = $3`,
	}

	// queryCheckResourceHasDependencies checks if resource has sub-resources or actions.
	queryCheckResourceHasDependencies = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-22",
		Query: `SELECT COUNT(*) as count FROM (
			SELECT 1 FROM "RESOURCE" child
				WHERE child.PARENT_RESOURCE_ID = $1 AND child.DEPLOYMENT_ID = $2
			UNION ALL
			SELECT 1 FROM "ACTION" a
				WHERE a.RESOURCE_ID = $1 AND a.DEPLOYMENT_ID = $2
			LIMIT 1
		) as dependencies`,
	}

	// queryCheckCircularDependency checks if setting a parent would create a circular dependency.
	// It traverses UP the parent chain from newParentID to check if resourceID appears as an ancestor.
	queryCheckCircularDependency = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-23",
		Query: `WITH RECURSIVE parent_hierarchy AS (
			SELECT ID, PARENT_RESOURCE_ID, DEPLOYMENT_ID FROM "RESOURCE"
			WHERE ID = $1 AND DEPLOYMENT_ID = $3
			UNION ALL
			SELECT r.ID, r.PARENT_RESOURCE_ID, r.DEPLOYMENT_ID
			FROM "RESOURCE" r
			INNER JOIN parent_hierarchy ph ON ph.PARENT_RESOURCE_ID = r.ID
				AND ph.DEPLOYMENT_ID = r.DEPLOYMENT_ID
		)
		SELECT COUNT(*) as count FROM parent_hierarchy WHERE ID = $2`,
	}
)

// providers.Action Queries
var (
	// queryCreateAction creates a new action.
	queryCreateAction = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-24",
		Query: `INSERT INTO "ACTION"
		        (ID, RESOURCE_SERVER_ID, RESOURCE_ID, NAME, HANDLE, DESCRIPTION, PERMISSION,
				PROPERTIES, DEPLOYMENT_ID)
		        VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
	}

	// queryGetActionByID retrieves an action by ID.
	queryGetActionByID = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-25",
		Query: `SELECT a.ID, a.NAME, a.HANDLE, a.DESCRIPTION, a.PERMISSION, a.PROPERTIES
		        FROM "ACTION" a
		        WHERE a.ID = $1
		          AND a.RESOURCE_SERVER_ID = $2
		          AND (a.RESOURCE_ID = $3 OR (a.RESOURCE_ID IS NULL AND $3 IS NULL))
		          AND a.DEPLOYMENT_ID = $4`,
	}

	// queryGetActionList retrieves actions with pagination.
	queryGetActionList = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-26",
		Query: `SELECT a.ID, a.NAME, a.HANDLE, a.DESCRIPTION, a.PERMISSION, a.PROPERTIES
		        FROM "ACTION" a
		        WHERE a.RESOURCE_SERVER_ID = $1
		          AND (a.RESOURCE_ID = $2 OR (a.RESOURCE_ID IS NULL AND $2 IS NULL))
		          AND a.DEPLOYMENT_ID = $5
		        ORDER BY a.CREATED_AT DESC LIMIT $3 OFFSET $4`,
	}

	// queryGetActionListByKind retrieves actions filtered by kind (stored in PROPERTIES) with pagination.
	queryGetActionListByKind = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-39",
		PostgresQuery: `SELECT a.ID, a.NAME, a.HANDLE, a.DESCRIPTION, a.PERMISSION, a.PROPERTIES
		        FROM "ACTION" a
		        WHERE a.RESOURCE_SERVER_ID = $1
		          AND (a.RESOURCE_ID = $2 OR (a.RESOURCE_ID IS NULL AND $2 IS NULL))
		          AND a.PROPERTIES->>'kind' = $5
		          AND a.DEPLOYMENT_ID = $6
		        ORDER BY a.CREATED_AT DESC LIMIT $3 OFFSET $4`,
		SQLiteQuery: `SELECT a.ID, a.NAME, a.HANDLE, a.DESCRIPTION, a.PERMISSION, a.PROPERTIES
		        FROM "ACTION" a
		        WHERE a.RESOURCE_SERVER_ID = $1
		          AND (a.RESOURCE_ID = $2 OR (a.RESOURCE_ID IS NULL AND $2 IS NULL))
		          AND json_extract(a.PROPERTIES, '$.kind') = $5
		          AND a.DEPLOYMENT_ID = $6
		        ORDER BY a.CREATED_AT DESC LIMIT $3 OFFSET $4`,
	}

	// queryGetActionListCount retrieves count of actions.
	queryGetActionListCount = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-27",
		Query: `SELECT COUNT(*) as total
		        FROM "ACTION" a
		        WHERE a.RESOURCE_SERVER_ID = $1
		          AND (a.RESOURCE_ID = $2 OR (a.RESOURCE_ID IS NULL AND $2 IS NULL))
		          AND a.DEPLOYMENT_ID = $3`,
	}

	// queryGetActionListCountByKind retrieves count of actions filtered by kind (stored in PROPERTIES).
	queryGetActionListCountByKind = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-40",
		PostgresQuery: `SELECT COUNT(*) as total
		        FROM "ACTION" a
		        WHERE a.RESOURCE_SERVER_ID = $1
		          AND (a.RESOURCE_ID = $2 OR (a.RESOURCE_ID IS NULL AND $2 IS NULL))
		          AND a.PROPERTIES->>'kind' = $3
		          AND a.DEPLOYMENT_ID = $4`,
		SQLiteQuery: `SELECT COUNT(*) as total
		        FROM "ACTION" a
		        WHERE a.RESOURCE_SERVER_ID = $1
		          AND (a.RESOURCE_ID = $2 OR (a.RESOURCE_ID IS NULL AND $2 IS NULL))
		          AND json_extract(a.PROPERTIES, '$.kind') = $3
		          AND a.DEPLOYMENT_ID = $4`,
	}

	// queryUpdateAction updates an action.
	queryUpdateAction = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-28",
		Query: `UPDATE "ACTION"
		        SET NAME = $1, DESCRIPTION = $2, PROPERTIES = $3
		        WHERE ID = $4
		          AND RESOURCE_SERVER_ID = $5
		          AND (RESOURCE_ID = $6 OR (RESOURCE_ID IS NULL AND $6 IS NULL))
		          AND DEPLOYMENT_ID = $7`,
	}

	// queryUpdateActionPermission updates only the permission field of an action.
	queryUpdateActionPermission = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-37",
		Query: `UPDATE "ACTION"
		        SET PERMISSION = $1
		        WHERE ID = $2
		          AND RESOURCE_SERVER_ID = $3
		          AND (RESOURCE_ID = $4 OR (RESOURCE_ID IS NULL AND $4 IS NULL))
		          AND DEPLOYMENT_ID = $5`,
	}

	// queryDeleteAction deletes an action.
	queryDeleteAction = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-29",
		Query: `DELETE FROM "ACTION"
		        WHERE ID = $1
		          AND RESOURCE_SERVER_ID = $2
		          AND (RESOURCE_ID = $3 OR (RESOURCE_ID IS NULL AND $3 IS NULL))
		          AND DEPLOYMENT_ID = $4`,
	}

	// queryCheckActionExists checks if an action exists by ID.
	queryCheckActionExists = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-30",
		Query: `SELECT COUNT(*) as count
		        FROM "ACTION" a
		        WHERE a.ID = $1
		          AND a.RESOURCE_SERVER_ID = $2
		          AND (a.RESOURCE_ID = $3 OR (a.RESOURCE_ID IS NULL AND $3 IS NULL))
		          AND a.DEPLOYMENT_ID = $4`,
	}

	// queryCheckActionHandleExists checks if action handle exists.
	queryCheckActionHandleExists = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-31",
		Query: `SELECT COUNT(*) as count
		        FROM "ACTION" a
		        WHERE a.RESOURCE_SERVER_ID = $1
		          AND (a.RESOURCE_ID = $2 OR (a.RESOURCE_ID IS NULL AND $2 IS NULL))
		          AND a.HANDLE = $3
		          AND a.DEPLOYMENT_ID = $4`,
	}

	// queryValidatePermissions validates if permissions exist for a resource server.
	// Returns only the INVALID permissions (those not found in the database).
	// Parameter $3 must be a JSON array string (e.g., ["read", "write", "admin"]).
	queryValidatePermissions = dbmodel.DBQuery{
		ID: "RSQ-RES_MGT-32",
		// PostgreSQL-optimized version using json_array_elements_text()
		PostgresQuery: `SELECT p.value::text AS permission
		        FROM json_array_elements_text($3::json) AS p
		        WHERE NOT EXISTS (
		            SELECT 1
		            FROM "RESOURCE" r
		            WHERE r.RESOURCE_SERVER_ID = $1
		              AND r.DEPLOYMENT_ID = $2
		              AND r.PERMISSION = p.value::text
		        )
		        AND NOT EXISTS (
		            SELECT 1
		            FROM "ACTION" a
		            WHERE a.RESOURCE_SERVER_ID = $1
		              AND a.DEPLOYMENT_ID = $2
		              AND a.PERMISSION = p.value::text
		        )`,
		// SQLite-optimized version using json_each()
		SQLiteQuery: `SELECT p.value AS permission
		        FROM json_each($3) AS p
		        WHERE NOT EXISTS (
		            SELECT 1
		            FROM "RESOURCE" r
		            WHERE r.RESOURCE_SERVER_ID = $1
		              AND r.DEPLOYMENT_ID = $2
		              AND r.PERMISSION = p.value
		        )
		        AND NOT EXISTS (
		            SELECT 1
		            FROM "ACTION" a
		            WHERE a.RESOURCE_SERVER_ID = $1
		              AND a.DEPLOYMENT_ID = $2
		              AND a.PERMISSION = p.value
		        )`,
	}
)

// queryGetActionsByPermissions reads the actions that own the given permissions.
// Parameter $3 must be a JSON array string of permissions.
var queryGetActionsByPermissions = dbmodel.DBQuery{
	ID: "RSQ-RES_MGT-51",
	PostgresQuery: `SELECT a.ID AS id, a.NAME AS name, a.HANDLE AS handle,
		        a.DESCRIPTION AS description, a.PERMISSION AS permission
		    FROM "ACTION" a
		    WHERE a.RESOURCE_SERVER_ID = $1 AND a.DEPLOYMENT_ID = $2
		        AND a.PERMISSION IN (SELECT value::text FROM json_array_elements_text($3::json))`,
	SQLiteQuery: `SELECT a.ID AS id, a.NAME AS name, a.HANDLE AS handle,
		        a.DESCRIPTION AS description, a.PERMISSION AS permission
		    FROM "ACTION" a
		    WHERE a.RESOURCE_SERVER_ID = $1 AND a.DEPLOYMENT_ID = $2
		        AND a.PERMISSION IN (SELECT value FROM json_each($3))`,
}

// queryGetDeclaredPermissions reads covered resources and their actions without per-resource lookups.
var queryGetDeclaredPermissions = dbmodel.DBQuery{
	ID: "RSQ-RES_MGT-46",
	PostgresQuery: `WITH roots AS (
		        SELECT value::text AS permission FROM json_array_elements_text($3::json)
		    ), covered_resources AS (
		        SELECT r.ID, r.PERMISSION FROM "RESOURCE" r
		        WHERE r.RESOURCE_SERVER_ID = $1 AND r.DEPLOYMENT_ID = $2
		            AND EXISTS (SELECT 1 FROM roots p WHERE r.PERMISSION = p.permission
		                OR ($4 <> '' AND substr(r.PERMISSION, 1, length(p.permission || $4)) = p.permission || $4))
		    )
		    SELECT PERMISSION AS permission FROM covered_resources
		    UNION
		    SELECT a.PERMISSION AS permission FROM "ACTION" a
		    JOIN covered_resources r ON r.ID = a.RESOURCE_ID
		    WHERE a.RESOURCE_SERVER_ID = $1 AND a.DEPLOYMENT_ID = $2
		        AND EXISTS (SELECT 1 FROM roots p WHERE a.PERMISSION = p.permission
		            OR ($4 <> '' AND substr(a.PERMISSION, 1, length(p.permission || $4)) = p.permission || $4))
		    ORDER BY permission`,
	SQLiteQuery: `WITH roots AS (
		        SELECT value AS permission FROM json_each($3)
		    ), covered_resources AS (
		        SELECT r.ID, r.PERMISSION FROM "RESOURCE" r
		        WHERE r.RESOURCE_SERVER_ID = $1 AND r.DEPLOYMENT_ID = $2
		            AND EXISTS (SELECT 1 FROM roots p WHERE r.PERMISSION = p.permission
		                OR ($4 <> '' AND substr(r.PERMISSION, 1, length(p.permission || $4)) = p.permission || $4))
		    )
		    SELECT PERMISSION AS permission FROM covered_resources
		    UNION
		    SELECT a.PERMISSION AS permission FROM "ACTION" a
		    JOIN covered_resources r ON r.ID = a.RESOURCE_ID
		    WHERE a.RESOURCE_SERVER_ID = $1 AND a.DEPLOYMENT_ID = $2
		        AND EXISTS (SELECT 1 FROM roots p WHERE a.PERMISSION = p.permission
		            OR ($4 <> '' AND substr(a.PERMISSION, 1, length(p.permission || $4)) = p.permission || $4))
		    ORDER BY permission`,
}
