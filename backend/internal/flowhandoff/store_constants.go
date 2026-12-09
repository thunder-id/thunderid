// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package flowhandoff

import (
	"strconv"

	dbmodel "github.com/thunder-id/thunderid/internal/system/database/model"
)

// memberHandoffType is the record type this package keeps: an invitation for a person to join an organization unit,
// from an onboarding or an invitation flow.
const memberHandoffType = "MEMBER"

// typeCondition limits a query to the records this package keeps.
const typeCondition = `TYPE = '` + memberHandoffType + `'`

// summaryColumns are the columns a record is read from, without its stored state.
const summaryColumns = `ID, OU_ID, FLOW_ID, STATUS, REVISION, EXPIRES_AT, CREATED_AT, EXPIRY_TIME, DATA`

// queryCreateHandoff inserts a record with the handoff it starts from.
var queryCreateHandoff = dbmodel.DBQuery{
	ID: "FHQ-HO-01",
	Query: `INSERT INTO "FLOW_HANDOFF" (` + summaryColumns + `, TYPE, CONTACT_KEY, CONTEXT, DEPLOYMENT_ID) ` +
		`VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, '` + memberHandoffType + `', $10, $11, $12)`,
}

// queryGetHandoff reads a record, with its stored state, by ID.
var queryGetHandoff = dbmodel.DBQuery{
	ID: "FHQ-HO-02",
	Query: `SELECT ` + summaryColumns + `, CONTEXT FROM "FLOW_HANDOFF" WHERE ID = $1 AND ` + typeCondition +
		` AND DEPLOYMENT_ID = $2`,
}

// queryGetPendingHandoff reads the pending record of a contact into an organization unit from a flow.
var queryGetPendingHandoff = dbmodel.DBQuery{
	ID: "FHQ-HO-03",
	Query: `SELECT ` + summaryColumns + `, CONTEXT FROM "FLOW_HANDOFF" WHERE ` + typeCondition +
		` AND OU_ID = $1 AND CONTACT_KEY = $2 AND FLOW_ID = $3 AND STATUS = 'PENDING' AND DEPLOYMENT_ID = $4`,
}

// queryUpdateHandoff writes a pending record read at the given revision, and moves the revision on, so a
// write that read the earlier revision changes nothing.
var queryUpdateHandoff = dbmodel.DBQuery{
	ID: "FHQ-HO-04",
	Query: `UPDATE "FLOW_HANDOFF" SET STATUS = $2, EXPIRES_AT = $3, EXPIRY_TIME = $4, DATA = $5, ` +
		`REVISION = REVISION + 1 WHERE ID = $1 AND STATUS = 'PENDING' AND REVISION = $6 AND DEPLOYMENT_ID = $7`,
}

// queryCloseHandoff writes a pending record as closed, like queryUpdateHandoff, and drops the handoff it
// started from.
var queryCloseHandoff = dbmodel.DBQuery{
	ID: "FHQ-HO-08",
	Query: `UPDATE "FLOW_HANDOFF" SET STATUS = $2, EXPIRES_AT = $3, EXPIRY_TIME = $4, DATA = $5, CONTEXT = '', ` +
		`REVISION = REVISION + 1 WHERE ID = $1 AND STATUS = 'PENDING' AND REVISION = $6 AND DEPLOYMENT_ID = $7`,
}

// queryWriteDraft writes a draft again, or as the record its flow sent, with its handoff.
var queryWriteDraft = dbmodel.DBQuery{
	ID: "FHQ-HO-09",
	Query: `UPDATE "FLOW_HANDOFF" SET OU_ID = $2, FLOW_ID = $3, STATUS = $4, CONTACT_KEY = $5, EXPIRES_AT = $6, ` +
		`EXPIRY_TIME = $7, DATA = $8, CONTEXT = $9, REVISION = REVISION + 1 WHERE ID = $1 AND ` + typeCondition +
		` AND STATUS = 'DRAFT' AND DEPLOYMENT_ID = $10`,
}

// queryCountHandoffs counts the records that match a list condition.
func queryCountHandoffs(where string) dbmodel.DBQuery {
	return dbmodel.DBQuery{ID: "FHQ-HO-06", Query: `SELECT COUNT(*) AS TOTAL FROM "FLOW_HANDOFF" WHERE ` + where}
}

// queryListHandoffs reads a page of the records that match a list condition, newest first. The limit and
// offset are the placeholders at limitPos and the one after it.
func queryListHandoffs(where string, limitPos int) dbmodel.DBQuery {
	return dbmodel.DBQuery{ID: "FHQ-HO-07", Query: `SELECT ` + summaryColumns + ` FROM "FLOW_HANDOFF" WHERE ` +
		where + ` ORDER BY CREATED_AT DESC, ID DESC LIMIT $` + strconv.Itoa(limitPos) +
		` OFFSET $` + strconv.Itoa(limitPos+1)}
}
