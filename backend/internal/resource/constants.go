// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package resource

// The system flows this service runs, and the one the sharing service runs for it, by handle, before a change is
// written and after, and the inputs naming what they act on.
const (
	systemFlowActionDeletePre = "system-action-delete-pre"
	// systemFlowResourceServerUnsharePre revokes, in a unit a sharing change takes the resource server from, every
	// token issued there for it.
	systemFlowResourceServerUnsharePre = "system-resource-server-unshare-pre"
	// systemFlowRevocationPost follows every change whose pre flow revokes up to a cutoff, moving the
	// cutoff past the write.
	systemFlowRevocationPost      = "system-revocation-post"
	systemFlowInputResourceServer = "targetResourceServerId"
	systemFlowInputResource       = "targetResourceId"
	systemFlowInputAction         = "targetActionId"
)

const (
	// defaultToolPageSize is the number of resource servers an MCP tool list returns when no limit is given.
	defaultToolPageSize = 30
)
