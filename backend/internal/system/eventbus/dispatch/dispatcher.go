// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package dispatch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	syshttp "github.com/thunder-id/thunderid/internal/system/http"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/outboundauth/httpauth"
)

// dispatcher sends one event to one receiver. It runs on its own event bus subscription, so its queue and
// worker are its own and a slow receiver delays only itself.
type dispatcher struct {
	id       string
	event    string
	category eventbus.Category
	url      *url.URL
	renderer RendererInterface
	client   syshttp.HTTPClientInterface
	auth     httpauth.Authenticator
	logger   *log.Logger
}

// handle receives every event of the dispatcher's category and sends its own event. A request the receiver
// answers with a failure is logged and the next is still sent. A request that gets no answer at all ends the
// event, so a receiver that is down costs one timeout per event, not one per request, and the queue keeps
// moving. Only a failure to build the requests is returned to the bus.
func (d *dispatcher) handle(ctx context.Context, env eventbus.Envelope, payload eventbus.Payload) error {
	if env.Name != d.event {
		return nil
	}
	requests, err := d.renderer.Build(ctx, env, payload)
	if err != nil {
		return fmt.Errorf("dispatcher %s failed to build its requests: %w", d.id, err)
	}
	for i, request := range requests {
		if !d.send(ctx, env, request) {
			if skipped := len(requests) - i - 1; skipped > 0 {
				d.logger.Warn(ctx, "Skipped the rest of an event's requests, the receiver did not answer",
					log.String("dispatcherID", d.id), log.String("eventID", env.ID), log.Int("skipped", skipped))
			}
			return nil
		}
	}
	return nil
}

// send makes one request once, logs the outcome, and reports whether the receiver answered. Any 2xx is
// delivered; any other status or a redirect is a failure the receiver answered; a timeout, a network error or
// a request that could not be built or authenticated got no answer. Neither the body nor the headers are
// logged.
func (d *dispatcher) send(ctx context.Context, env eventbus.Envelope, request Request) bool {
	start := time.Now()
	status, err := d.do(ctx, request)
	fields := []log.Field{
		log.String("dispatcherID", d.id),
		log.String("eventID", env.ID),
		log.String("request", request.Key),
		log.Int("statusCode", status),
		log.Int("durationMs", int(time.Since(start).Milliseconds())),
	}
	if err != nil {
		d.logger.Warn(ctx, "Failed to deliver an event", append(fields, log.Error(err))...)
		return status != 0
	}
	d.logger.Debug(ctx, "Delivered an event", fields...)
	return true
}

// do sends the request and returns the response status, or an error when it was not delivered.
func (d *dispatcher) do(ctx context.Context, request Request) (int, error) {
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, d.url.String(),
		bytes.NewReader(request.Body))
	if err != nil {
		return 0, fmt.Errorf("failed to build the request: %w", err)
	}
	if request.ContentType != "" {
		httpRequest.Header.Set(serverconst.ContentTypeHeaderName, request.ContentType)
	}
	// RFC 8935 section 2.1: the transmitter accepts a JSON error response.
	httpRequest.Header.Set(serverconst.AcceptHeaderName, serverconst.ContentTypeJSON)
	if err := d.auth.Authenticate(ctx, httpRequest); err != nil {
		return 0, fmt.Errorf("failed to add the receiver's credentials: %w", err)
	}

	response, err := d.client.Do(httpRequest)
	if err != nil {
		// The client's error names the URL, whose query may carry a credential, so only its cause is kept.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			return 0, urlErr.Err
		}
		return 0, err
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, responseDrainLimit))
		_ = response.Body.Close()
	}()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return response.StatusCode, fmt.Errorf("the receiver answered %d", response.StatusCode)
	}
	return response.StatusCode, nil
}
