// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package notificationtemplate

import (
	"fmt"
	"strings"

	dbmodel "github.com/thunder-id/thunderid/internal/system/database/model"
)

// A template and its design are stored in a single NOTIFICATION_TEMPLATE row: the content is a JSON
// column (CONTENT) and the design is a JSON column (DESIGN), an empty JSON object ({}) when a channel
// carries no design.
var (
	// queryCreateTemplate inserts a new notification template row.
	queryCreateTemplate = dbmodel.DBQuery{
		ID: "NTQ-NOTIF_TMPL-01",
		Query: `INSERT INTO "NOTIFICATION_TEMPLATE" ` +
			`(ID, CHANNEL, HANDLE, OU_ID, PROJECT_ID, DISPLAY_NAME, DESCRIPTION, CONTENT, DESIGN, DEPLOYMENT_ID) ` +
			`VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
	}

	// queryGetTemplateByID retrieves a template by channel and id.
	queryGetTemplateByID = dbmodel.DBQuery{
		ID: "NTQ-NOTIF_TMPL-02",
		Query: `SELECT ID, CHANNEL, HANDLE, OU_ID, PROJECT_ID, DISPLAY_NAME, DESCRIPTION, CONTENT, DESIGN ` +
			`FROM "NOTIFICATION_TEMPLATE" ` +
			`WHERE ID = $1 AND CHANNEL = $2 AND DEPLOYMENT_ID = $3`,
	}

	// queryListTemplates retrieves a page of templates of a channel. The list response is a summary
	// (id, handle, displayName, description), so CONTENT and DESIGN are not selected. OU_ID is a
	// required (NOT NULL) column, so it is selected to satisfy the row reader even though the summary
	// drops it.
	queryListTemplates = dbmodel.DBQuery{
		ID: "NTQ-NOTIF_TMPL-03",
		Query: `SELECT ID, CHANNEL, HANDLE, OU_ID, PROJECT_ID, DISPLAY_NAME, DESCRIPTION ` +
			`FROM "NOTIFICATION_TEMPLATE" ` +
			`WHERE CHANNEL = $1 AND DEPLOYMENT_ID = $4 ORDER BY CREATED_AT DESC, ID DESC LIMIT $2 OFFSET $3`,
	}

	// queryUpdateTemplate updates a template's mutable fields and its project. The handle is immutable
	// and is not touched here.
	queryUpdateTemplate = dbmodel.DBQuery{
		ID: "NTQ-NOTIF_TMPL-04",
		PostgresQuery: `UPDATE "NOTIFICATION_TEMPLATE" SET DISPLAY_NAME = $1, DESCRIPTION = $2, ` +
			`CONTENT = $3, DESIGN = $4, PROJECT_ID = $5, UPDATED_AT = NOW() ` +
			`WHERE ID = $6 AND CHANNEL = $7 AND DEPLOYMENT_ID = $8`,
		SQLiteQuery: `UPDATE "NOTIFICATION_TEMPLATE" SET DISPLAY_NAME = $1, DESCRIPTION = $2, ` +
			`CONTENT = $3, DESIGN = $4, PROJECT_ID = $5, UPDATED_AT = datetime('now') ` +
			`WHERE ID = $6 AND CHANNEL = $7 AND DEPLOYMENT_ID = $8`,
	}

	// queryDeleteTemplate deletes a template row by channel and id.
	queryDeleteTemplate = dbmodel.DBQuery{
		ID:    "NTQ-NOTIF_TMPL-05",
		Query: `DELETE FROM "NOTIFICATION_TEMPLATE" WHERE ID = $1 AND CHANNEL = $2 AND DEPLOYMENT_ID = $3`,
	}

	// queryCountTemplates counts the templates of a channel, for pagination totals.
	queryCountTemplates = dbmodel.DBQuery{
		ID: "NTQ-NOTIF_TMPL-06",
		Query: `SELECT COUNT(*) as total FROM "NOTIFICATION_TEMPLATE" ` +
			`WHERE CHANNEL = $1 AND DEPLOYMENT_ID = $2`,
	}

	// queryCheckHandleExists checks whether a template in the channel already uses a handle.
	queryCheckHandleExists = dbmodel.DBQuery{
		ID: "NTQ-NOTIF_TMPL-07",
		Query: `SELECT COUNT(*) as total FROM "NOTIFICATION_TEMPLATE" ` +
			`WHERE CHANNEL = $1 AND HANDLE = $2 AND DEPLOYMENT_ID = $3`,
	}

	// queryGetTemplateByHandle retrieves a template by channel and handle (the runtime lookup key).
	queryGetTemplateByHandle = dbmodel.DBQuery{
		ID: "NTQ-NOTIF_TMPL-08",
		Query: `SELECT ID, CHANNEL, HANDLE, OU_ID, PROJECT_ID, DISPLAY_NAME, DESCRIPTION, CONTENT, DESIGN ` +
			`FROM "NOTIFICATION_TEMPLATE" ` +
			`WHERE HANDLE = $1 AND CHANNEL = $2 AND DEPLOYMENT_ID = $3`,
	}
	// queryListTemplatesByProject retrieves a page of the templates of a channel in a project. It selects
	// the same summary columns as queryListTemplates.
	queryListTemplatesByProject = dbmodel.DBQuery{
		ID: "NTQ-NOTIF_TMPL-11",
		Query: `SELECT ID, CHANNEL, HANDLE, OU_ID, PROJECT_ID, DISPLAY_NAME, DESCRIPTION ` +
			`FROM "NOTIFICATION_TEMPLATE" ` +
			`WHERE CHANNEL = $1 AND PROJECT_ID = $2 AND DEPLOYMENT_ID = $5 ` +
			`ORDER BY CREATED_AT DESC, ID DESC LIMIT $3 OFFSET $4`,
	}

	// queryCountTemplatesByProject counts the templates of a channel in a project, for pagination totals.
	queryCountTemplatesByProject = dbmodel.DBQuery{
		ID: "NTQ-NOTIF_TMPL-12",
		Query: `SELECT COUNT(*) as total FROM "NOTIFICATION_TEMPLATE" ` +
			`WHERE CHANNEL = $1 AND PROJECT_ID = $2 AND DEPLOYMENT_ID = $3`,
	}

	// queryListTemplatesOutsideProjects retrieves a page of the templates of a channel that belong to no
	// project. It selects the same summary columns as queryListTemplates.
	queryListTemplatesOutsideProjects = dbmodel.DBQuery{
		ID: "NTQ-NOTIF_TMPL-13",
		Query: `SELECT ID, CHANNEL, HANDLE, OU_ID, PROJECT_ID, DISPLAY_NAME, DESCRIPTION ` +
			`FROM "NOTIFICATION_TEMPLATE" ` +
			`WHERE CHANNEL = $1 AND PROJECT_ID IS NULL AND DEPLOYMENT_ID = $4 ` +
			`ORDER BY CREATED_AT DESC, ID DESC LIMIT $2 OFFSET $3`,
	}

	// queryCountTemplatesOutsideProjects counts the templates of a channel that belong to no project, for
	// pagination totals.
	queryCountTemplatesOutsideProjects = dbmodel.DBQuery{
		ID: "NTQ-NOTIF_TMPL-14",
		Query: `SELECT COUNT(*) as total FROM "NOTIFICATION_TEMPLATE" ` +
			`WHERE CHANNEL = $1 AND PROJECT_ID IS NULL AND DEPLOYMENT_ID = $2`,
	}
)

// buildListTemplatesByOUIDsQuery builds the query that retrieves a page of the templates of a channel
// the given number of organization units own. It selects the same summary columns as
// queryListTemplates. The organization unit IDs are bound from $5.
func buildListTemplatesByOUIDsQuery(ouCount int) dbmodel.DBQuery {
	return dbmodel.DBQuery{
		ID: "NTQ-NOTIF_TMPL-09",
		Query: `SELECT ID, CHANNEL, HANDLE, OU_ID, PROJECT_ID, DISPLAY_NAME, DESCRIPTION ` +
			`FROM "NOTIFICATION_TEMPLATE" ` +
			`WHERE CHANNEL = $1 AND DEPLOYMENT_ID = $2 AND OU_ID IN (` + ouPlaceholders(5, ouCount) + `) ` +
			`ORDER BY CREATED_AT DESC, ID DESC LIMIT $3 OFFSET $4`,
	}
}

// buildCountTemplatesByOUIDsQuery builds the query that counts the templates of a channel the given
// number of organization units own, for pagination totals. The organization unit IDs are bound from $3.
func buildCountTemplatesByOUIDsQuery(ouCount int) dbmodel.DBQuery {
	return dbmodel.DBQuery{
		ID: "NTQ-NOTIF_TMPL-10",
		Query: `SELECT COUNT(*) as total FROM "NOTIFICATION_TEMPLATE" ` +
			`WHERE CHANNEL = $1 AND DEPLOYMENT_ID = $2 AND OU_ID IN (` + ouPlaceholders(3, ouCount) + `)`,
	}
}

// ouPlaceholders returns count positional placeholders numbered from first.
func ouPlaceholders(first, count int) string {
	placeholders := make([]string, count)
	for i := range placeholders {
		placeholders[i] = fmt.Sprintf("$%d", first+i)
	}
	return strings.Join(placeholders, ", ")
}
