// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package log

const (
	// LoggerKeyComponentName is the key used to identify the component name in the logger.
	LoggerKeyComponentName = "component"
	// LoggerKeyExecutorName is the key used to identify the executor ID in the logger.
	LoggerKeyExecutorName = "executorName"
	// LoggerKeyExecutionID is the key used to identify the flow execution ID in the logger.
	LoggerKeyExecutionID = "executionID"
	// LoggerKeyOriginExecutionID is the key of the flow execution that recorded the handoff a run started from.
	LoggerKeyOriginExecutionID = "originExecutionID"
	// LoggerKeyNodeID is the key used to identify the node ID in the logger.
	LoggerKeyNodeID = "nodeID"
	// LoggerKeyIDPID is the key used to identify the identity provider ID in the logger.
	LoggerKeyIDPID = "idpID"
	// LoggerKeyTraceID is the key used to identify the trace ID (correlation ID) in the logger.
	LoggerKeyTraceID = "trace_id"
	// LoggerKeyUserID is the key used to identify the user ID in the logger.
	LoggerKeyUserID = "userID"
	// LoggerKeyEntityID is the key used to identify the ID of an entity of any category in the logger.
	LoggerKeyEntityID = "entityID"
)
