// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/thunder-id/thunderid/internal/system/log"
)

// deployTimeout bounds one deploy that runs after a capture: auto apply to the first gateway, or the
// sync of each project. What it did not reach is deployed by the next capture, or by an apply.
const deployTimeout = 10 * time.Minute

// backgroundDeploys counts the deploys that run after a capture, so that shutdown waits for them rather
// than leaving a gateway half written.
type backgroundDeploys struct {
	// mu guards stopped, and makes counting a deploy and waiting for them exclusive.
	mu sync.Mutex
	// stopped is set by Stop, after which no deploy starts.
	stopped bool
	running sync.WaitGroup
}

// begin counts a deploy as running and reports false once Stop has been called.
func (b *backgroundDeploys) begin() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stopped {
		return false
	}
	b.running.Add(1)
	return true
}

// stop refuses further deploys and waits up to sweepStopTimeout for those running to end. It reports
// whether they all did.
func (b *backgroundDeploys) stop() bool {
	b.mu.Lock()
	b.stopped = true
	b.mu.Unlock()

	ended := make(chan struct{})
	go func() {
		b.running.Wait()
		close(ended)
	}()
	timer := time.NewTimer(sweepStopTimeout)
	defer timer.Stop()
	select {
	case <-ended:
		return true
	case <-timer.C:
		return false
	}
}

// deployInBackground runs a deploy apart from the request that captured, on a context of its own that
// keeps what the request carried, bounded by deployTimeout. A panic is logged and ends the deploy rather
// than the server, and Stop waits for it.
func (s *versionService) deployInBackground(ctx context.Context, deploy func(ctx context.Context)) {
	if !s.background.begin() {
		s.logger.Debug(ctx, "The deploy after a capture was not started: the server is stopping")
		return
	}
	s.deploys.run(func() {
		defer s.background.running.Done()
		deployCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), deployTimeout)
		defer cancel()
		defer func() {
			if recovered := recover(); recovered != nil {
				s.logger.Error(deployCtx, "A deploy after a capture stopped unexpectedly",
					log.String("cause", fmt.Sprint(recovered)))
			}
		}()
		deploy(deployCtx)
	})
}

// Stop ends the background work this service started: no deploy starts after it, those running are
// waited for, and so are the sweeps of unused values.
func (s *versionService) Stop() {
	if !s.background.stop() {
		s.logger.Warn(context.Background(), "Deploys after a capture did not end in time on shutdown")
	}
	s.unusedValues.Stop()
}
