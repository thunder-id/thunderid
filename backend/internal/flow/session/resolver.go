// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"context"
	"time"
)

// Resolver loads a session from an opaque handle and returns it only when it is live. It does
// not check flow identity or version — that is the SSO-Check node's responsibility.
type Resolver interface {
	// Resolve returns the session referenced by handleID when it is ACTIVE and within its
	// deadlines at now. It returns (nil, nil) for every "no live session" case (absent,
	// ended/revoked, expired), and a non-nil error only on a store failure.
	Resolve(ctx context.Context, handleID string, now time.Time) (*Session, error)
}

type resolver struct {
	store    sessionStore
	timeouts timeoutsSource
}

// newResolver creates a Resolver backed by the given session store, which also holds a session to the
// timeouts in effect.
func newResolver(store sessionStore, timeouts timeoutsSource) Resolver {
	return &resolver{store: store, timeouts: timeouts}
}

// Resolve implements Resolver. A session is live while it is within the deadlines stored with it and
// within the timeouts in effect now, so a shorter timeout also ends an existing session that has gone
// past it, while a longer one never stretches a stored deadline.
func (r *resolver) Resolve(ctx context.Context, handleID string, now time.Time) (*Session, error) {
	if handleID == "" {
		return nil, nil
	}

	s, err := r.store.GetByHandle(ctx, handleID)
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, nil
	}
	if _, live := liveDeadline(ctx, s, r.timeouts, now); !live {
		return nil, nil
	}

	return s, nil
}

// liveDeadline reports whether the session is active and within both the deadlines stored with it and the timeouts
// in effect at now. When it is, it also returns the session's absolute deadline: the stored one or its start plus the
// absolute timeout, whichever comes first. The timeouts are read only for a session its state and stored deadlines
// leave live.
func liveDeadline(ctx context.Context, s *Session, timeouts timeoutsSource, now time.Time) (time.Time, bool) {
	if !s.live(now) {
		return time.Time{}, false
	}
	current := timeouts.current(ctx)
	idleTimeout, absoluteTimeout := current.Idle, current.Absolute
	if s.Type == TypeOffline {
		idleTimeout, absoluteTimeout = current.OfflineIdle, current.OfflineAbsolute
	}
	if expiredAfter(s.LastActiveAt, idleTimeout, now) || expiredAfter(s.CreatedAt, absoluteTimeout, now) {
		return time.Time{}, false
	}
	deadline := s.AbsoluteExpiresAt
	if !s.CreatedAt.IsZero() {
		if byTimeout := s.CreatedAt.Add(absoluteTimeout); deadline.IsZero() || byTimeout.Before(deadline) {
			deadline = byTimeout
		}
	}
	return deadline, true
}

// endedByExpiry reports whether expiry had already ended the session at now, by its stored deadlines or the timeouts in
// effect.
func endedByExpiry(sess Session, timeouts resolvedTimeouts, now time.Time) bool {
	idleTimeout, absoluteTimeout := timeouts.Idle, timeouts.Absolute
	if sess.Type == TypeOffline {
		idleTimeout, absoluteTimeout = timeouts.OfflineIdle, timeouts.OfflineAbsolute
	}
	return expired(sess.IdleExpiresAt, now) || expired(sess.AbsoluteExpiresAt, now) ||
		expiredAfter(sess.LastActiveAt, idleTimeout, now) || expiredAfter(sess.CreatedAt, absoluteTimeout, now)
}

// expired reports whether a deadline is set and has been reached at now. A zero deadline
// means "no deadline" and never expires.
func expired(deadline, now time.Time) bool {
	return !deadline.IsZero() && !now.Before(deadline)
}

// expiredAfter reports whether lifetime has passed since start at now. A zero start is unknown and never
// expires.
func expiredAfter(start time.Time, lifetime time.Duration, now time.Time) bool {
	return !start.IsZero() && expired(start.Add(lifetime), now)
}
