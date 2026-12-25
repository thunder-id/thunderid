// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package thememgt

import dbmodel "github.com/thunder-id/thunderid/internal/system/database/model"

var (
	// queryCreateTheme creates a new theme configuration.
	queryCreateTheme = dbmodel.DBQuery{
		ID: "THQ-THEME_MGT-01",
		Query: `INSERT INTO "THEME" (ID, HANDLE, DISPLAY_NAME, DESCRIPTION, THEME, PROJECT_ID, DEPLOYMENT_ID) ` +
			`VALUES ($1, $2, $3, $4, $5, $6, $7)`,
	}

	// queryGetThemeByID retrieves a theme configuration by ID.
	queryGetThemeByID = dbmodel.DBQuery{
		ID: "THQ-THEME_MGT-02",
		Query: `SELECT ID, HANDLE, DISPLAY_NAME, DESCRIPTION, PROJECT_ID, THEME, CREATED_AT, UPDATED_AT ` +
			`FROM "THEME" WHERE ID = $1 AND DEPLOYMENT_ID = $2`,
	}

	// queryGetThemeList retrieves a list of theme configurations with pagination.
	queryGetThemeList = dbmodel.DBQuery{
		ID: "THQ-THEME_MGT-03",
		Query: `SELECT ID, HANDLE, DISPLAY_NAME, DESCRIPTION, PROJECT_ID, THEME, CREATED_AT, UPDATED_AT ` +
			`FROM "THEME" WHERE DEPLOYMENT_ID = $3 ORDER BY CREATED_AT DESC, ID DESC LIMIT $1 OFFSET $2`,
	}

	// queryGetThemeListCount retrieves the total count of theme configurations.
	queryGetThemeListCount = dbmodel.DBQuery{
		ID:    "THQ-THEME_MGT-04",
		Query: `SELECT COUNT(*) as total FROM "THEME" WHERE DEPLOYMENT_ID = $1`,
	}

	// queryUpdateTheme updates a theme configuration.
	queryUpdateTheme = dbmodel.DBQuery{
		ID: "THQ-THEME_MGT-05",
		PostgresQuery: `UPDATE "THEME" SET DISPLAY_NAME = $1, DESCRIPTION = $2, THEME = $3, PROJECT_ID = $4, ` +
			`UPDATED_AT = NOW() WHERE ID = $5 AND DEPLOYMENT_ID = $6`,
		SQLiteQuery: `UPDATE "THEME" SET DISPLAY_NAME = $1, DESCRIPTION = $2, THEME = $3, PROJECT_ID = $4, ` +
			`UPDATED_AT = datetime('now') WHERE ID = $5 AND DEPLOYMENT_ID = $6`,
		Query: `UPDATE "THEME" SET DISPLAY_NAME = $1, DESCRIPTION = $2, THEME = $3, PROJECT_ID = $4, ` +
			`UPDATED_AT = datetime('now') WHERE ID = $5 AND DEPLOYMENT_ID = $6`,
	}

	// queryDeleteTheme deletes a theme configuration.
	queryDeleteTheme = dbmodel.DBQuery{
		ID:    "THQ-THEME_MGT-06",
		Query: `DELETE FROM "THEME" WHERE ID = $1 AND DEPLOYMENT_ID = $2`,
	}

	// queryCheckThemeExists checks if a theme exists.
	queryCheckThemeExists = dbmodel.DBQuery{
		ID:    "THQ-THEME_MGT-07",
		Query: `SELECT COUNT(*) as total FROM "THEME" WHERE ID = $1 AND DEPLOYMENT_ID = $2`,
	}

	// queryCheckThemeHandleConflict checks if a theme handle already exists for a deployment (excluding a given ID).
	queryCheckThemeHandleConflict = dbmodel.DBQuery{
		ID:    "THQ-THEME_MGT-09",
		Query: `SELECT COUNT(*) as total FROM "THEME" WHERE HANDLE = $1 AND DEPLOYMENT_ID = $2 AND ID != $3`,
	}

	// queryGetThemeListByProject retrieves a page of the themes of a project.
	queryGetThemeListByProject = dbmodel.DBQuery{
		ID: "THQ-THEME_MGT-10",
		Query: `SELECT ID, HANDLE, DISPLAY_NAME, DESCRIPTION, PROJECT_ID, THEME, CREATED_AT, UPDATED_AT ` +
			`FROM "THEME" WHERE PROJECT_ID = $3 AND DEPLOYMENT_ID = $4 ` +
			`ORDER BY CREATED_AT DESC, ID DESC LIMIT $1 OFFSET $2`,
	}

	// queryGetThemeListCountByProject retrieves the number of themes of a project.
	queryGetThemeListCountByProject = dbmodel.DBQuery{
		ID:    "THQ-THEME_MGT-11",
		Query: `SELECT COUNT(*) as total FROM "THEME" WHERE PROJECT_ID = $1 AND DEPLOYMENT_ID = $2`,
	}

	// queryGetThemeListOutsideProjects retrieves a page of the themes that belong to no project.
	queryGetThemeListOutsideProjects = dbmodel.DBQuery{
		ID: "THQ-THEME_MGT-12",
		Query: `SELECT ID, HANDLE, DISPLAY_NAME, DESCRIPTION, PROJECT_ID, THEME, CREATED_AT, UPDATED_AT ` +
			`FROM "THEME" WHERE PROJECT_ID IS NULL AND DEPLOYMENT_ID = $3 ` +
			`ORDER BY CREATED_AT DESC, ID DESC LIMIT $1 OFFSET $2`,
	}

	// queryGetThemeListCountOutsideProjects retrieves the number of themes that belong to no project.
	queryGetThemeListCountOutsideProjects = dbmodel.DBQuery{
		ID:    "THQ-THEME_MGT-13",
		Query: `SELECT COUNT(*) as total FROM "THEME" WHERE PROJECT_ID IS NULL AND DEPLOYMENT_ID = $1`,
	}
)
