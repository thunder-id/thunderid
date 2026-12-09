// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package backchannel

import (
	"time"

	"github.com/thunder-id/thunderid/internal/flow/session"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// termination is what one terminated session queues: a job for each participating application to
// deliver to, built from the listener's copy of the event, so the caller's data never crosses into a
// goroutine.
type termination struct {
	traceID   string
	sessionID string
	jobs      []*job
}

// job is one participant of one termination: the dispatcher's unit of work.
type job struct {
	traceID   string
	sessionID string
	subjectID string
	appID     string
	// trigger is what ended the session, which the job's audit event records.
	trigger session.TerminationReason
	client  *providers.OAuthClient
	attempt int
	// bulk marks a job of a bulk termination, which waits in the backlog rather than on the retry queue.
	bulk bool
}

// outcome classifies one attempt.
type outcome struct {
	delivered  bool
	retryable  bool
	reason     failureReason
	status     int
	retryAfter time.Duration
	// err is the cause of a failure, logged with the retry or the terminal record.
	err error
}
