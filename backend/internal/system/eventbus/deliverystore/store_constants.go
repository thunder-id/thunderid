// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package deliverystore

import dbmodel "github.com/thunder-id/thunderid/internal/system/database/model"

// queryInsertDelivery records one event for one at-least-once subscriber.
var queryInsertDelivery = dbmodel.DBQuery{
	ID: "EBQ-EDS-01",
	Query: `INSERT INTO "EVENT_DELIVERY" (ID, EVENT_ID, SUBSCRIBER_ID, ENVELOPE, PAYLOAD, STATUS, ATTEMPTS, ` +
		`NEXT_ATTEMPT_AT, CREATED_AT, DEPLOYMENT_ID) VALUES ($1, $2, $3, $4, $5, 'pending', 0, $6, $6, $7)`,
}

// querySelectDueDelivery finds a subscriber's oldest row that is pending, due, and unclaimed or holding an
// expired claim.
var querySelectDueDelivery = dbmodel.DBQuery{
	ID: "EBQ-EDS-02",
	Query: `SELECT ID, EVENT_ID, ENVELOPE, PAYLOAD, ATTEMPTS FROM "EVENT_DELIVERY" ` +
		`WHERE SUBSCRIBER_ID = $1 AND STATUS = 'pending' AND NEXT_ATTEMPT_AT <= $2 ` +
		`AND (CLAIM_EXPIRES_AT IS NULL OR CLAIM_EXPIRES_AT <= $2) AND DEPLOYMENT_ID = $3 ` +
		`ORDER BY NEXT_ATTEMPT_AT LIMIT 1`,
}

// queryClaimDelivery claims a row only if no other worker holds a live claim on it, so the update that
// changes a row is the one that won the race.
var queryClaimDelivery = dbmodel.DBQuery{
	ID: "EBQ-EDS-03",
	Query: `UPDATE "EVENT_DELIVERY" SET CLAIMED_BY = $1, CLAIM_EXPIRES_AT = $2, ATTEMPTS = ATTEMPTS + 1 ` +
		`WHERE ID = $3 AND STATUS = 'pending' AND (CLAIM_EXPIRES_AT IS NULL OR CLAIM_EXPIRES_AT <= $4) ` +
		`AND DEPLOYMENT_ID = $5`,
}

// queryDeleteDelivery removes a delivered row, guarded by the worker's own claim.
var queryDeleteDelivery = dbmodel.DBQuery{
	ID:    "EBQ-EDS-04",
	Query: `DELETE FROM "EVENT_DELIVERY" WHERE ID = $1 AND CLAIMED_BY = $2 AND DEPLOYMENT_ID = $3`,
}

// queryReleaseDelivery returns a failed row to pending with its next attempt time.
var queryReleaseDelivery = dbmodel.DBQuery{
	ID: "EBQ-EDS-05",
	Query: `UPDATE "EVENT_DELIVERY" SET CLAIMED_BY = NULL, CLAIM_EXPIRES_AT = NULL, NEXT_ATTEMPT_AT = $1, ` +
		`LAST_ERROR = $2 WHERE ID = $3 AND CLAIMED_BY = $4 AND DEPLOYMENT_ID = $5`,
}

// queryFailDelivery marks a row failed, so it is never claimed again.
var queryFailDelivery = dbmodel.DBQuery{
	ID: "EBQ-EDS-06",
	Query: `UPDATE "EVENT_DELIVERY" SET STATUS = 'failed', CLAIMED_BY = NULL, CLAIM_EXPIRES_AT = NULL, ` +
		`LAST_ERROR = $1 WHERE ID = $2 AND CLAIMED_BY = $3 AND DEPLOYMENT_ID = $4`,
}
