// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package webhook

import (
	"context"

	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/webhookevent"
)

// eventListener is the fan-out: the subscriber of the webhook category. The bus records each event for it
// in the shared EVENT_DELIVERY table and hands it over until Handle returns nil, so Handle returns nil only
// once the event's deliveries are recorded.
type eventListener struct {
	service *webhookService
}

// Handle records one delivery of the event for each matching subscription. The bus may hand the same event
// over more than once, and a subscription that already has a delivery of it gets no second one.
func (l eventListener) Handle(_ context.Context, env eventbus.Envelope, payload webhookevent.Payload) error {
	return l.service.fanOut(webhookEvent{
		eventType:   env.Name,
		eventID:     env.ID,
		timestamp:   env.Time,
		subjectType: payload.SubjectType,
		subjectID:   payload.SubjectID,
		data:        payload.Data,
	})
}
