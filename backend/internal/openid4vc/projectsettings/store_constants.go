// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package projectsettings

import dbmodel "github.com/thunder-id/thunderid/internal/system/database/model"

var (
	// queryCreateSettings creates a settings record.
	queryCreateSettings = dbmodel.DBQuery{
		ID:    "EUQ-OPENID4VC_SETTINGS-01",
		Query: `INSERT INTO "OPENID4VC_SETTINGS" (ID, PROJECT_ID, SETTINGS, DEPLOYMENT_ID) VALUES ($1, $2, $3, $4)`,
	}

	// queryGetSettingsByID retrieves a settings record by ID.
	queryGetSettingsByID = dbmodel.DBQuery{
		ID: "EUQ-OPENID4VC_SETTINGS-02",
		Query: `SELECT ID, PROJECT_ID, SETTINGS, CREATED_AT, UPDATED_AT FROM "OPENID4VC_SETTINGS" ` +
			`WHERE ID = $1 AND DEPLOYMENT_ID = $2`,
	}

	// queryGetSettingsList retrieves a page of settings records.
	queryGetSettingsList = dbmodel.DBQuery{
		ID: "EUQ-OPENID4VC_SETTINGS-03",
		Query: `SELECT ID, PROJECT_ID, SETTINGS, CREATED_AT, UPDATED_AT FROM "OPENID4VC_SETTINGS" ` +
			`WHERE DEPLOYMENT_ID = $3 ORDER BY CREATED_AT DESC LIMIT $1 OFFSET $2`,
	}

	// queryGetSettingsListCount retrieves the number of settings records.
	queryGetSettingsListCount = dbmodel.DBQuery{
		ID:    "EUQ-OPENID4VC_SETTINGS-04",
		Query: `SELECT COUNT(*) as total FROM "OPENID4VC_SETTINGS" WHERE DEPLOYMENT_ID = $1`,
	}

	// queryUpdateSettings replaces the settings of a settings record.
	queryUpdateSettings = dbmodel.DBQuery{
		ID: "EUQ-OPENID4VC_SETTINGS-05",
		PostgresQuery: `UPDATE "OPENID4VC_SETTINGS" SET SETTINGS = $1, UPDATED_AT = NOW() ` +
			`WHERE ID = $2 AND DEPLOYMENT_ID = $3`,
		SQLiteQuery: `UPDATE "OPENID4VC_SETTINGS" SET SETTINGS = $1, UPDATED_AT = datetime('now') ` +
			`WHERE ID = $2 AND DEPLOYMENT_ID = $3`,
		Query: `UPDATE "OPENID4VC_SETTINGS" SET SETTINGS = $1, UPDATED_AT = datetime('now') ` +
			`WHERE ID = $2 AND DEPLOYMENT_ID = $3`,
	}

	// queryDeleteSettings deletes a settings record.
	queryDeleteSettings = dbmodel.DBQuery{
		ID:    "EUQ-OPENID4VC_SETTINGS-06",
		Query: `DELETE FROM "OPENID4VC_SETTINGS" WHERE ID = $1 AND DEPLOYMENT_ID = $2`,
	}

	// queryCheckSettingsExists checks whether a settings record exists.
	queryCheckSettingsExists = dbmodel.DBQuery{
		ID:    "EUQ-OPENID4VC_SETTINGS-07",
		Query: `SELECT COUNT(*) as total FROM "OPENID4VC_SETTINGS" WHERE ID = $1 AND DEPLOYMENT_ID = $2`,
	}

	// queryGetSettingsByProject retrieves the settings record of a project.
	queryGetSettingsByProject = dbmodel.DBQuery{
		ID: "EUQ-OPENID4VC_SETTINGS-08",
		Query: `SELECT ID, PROJECT_ID, SETTINGS, CREATED_AT, UPDATED_AT FROM "OPENID4VC_SETTINGS" ` +
			`WHERE PROJECT_ID = $1 AND DEPLOYMENT_ID = $2`,
	}
)
