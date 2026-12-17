// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package webhookevent defines the webhook category of the event bus: the payload an emitter attaches to the
// event of a committed change that subscribed endpoints may receive. It is a category of its own, so audit
// data never reaches a webhook.
package webhookevent

import (
	"slices"

	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
)

// Category is the category of webhook payloads. Its events are delivered at least once.
const Category eventbus.Category = "webhook"

// SubjectTypeUser is the subject type of the user events.
const SubjectTypeUser = "user"

const (
	initiatingEntityUser   = "user"
	initiatingEntityAdmin  = "admin"
	initiatingEntityPolicy = "policy"
	initiatingEntitySystem = "system"
)

// EventNames are the events that carry a webhook payload, named as the event bus names the same change.
var EventNames = []string{
	audit.EventUserCreate,
	audit.EventUserCredentialUpdate,
	audit.EventUserCredentialInvalidate,
	audit.EventUserSuspend,
	audit.EventUserUnsuspend,
	audit.EventUserLock,
	audit.EventUserUnlock,
	audit.EventUserDelete,
}

// Payload is what a webhook may say about a change: the subject and the event's fields. It holds no actor
// identity, client, or other audit detail.
type Payload struct {
	SubjectType string            `json:"subjectType"`
	SubjectID   string            `json:"subjectId"`
	Data        map[string]string `json:"data"`
}

// Category implements eventbus.Payload.
func (Payload) Category() eventbus.Category {
	return Category
}

// Attach adds the webhook payload of the change that the audit payload p records to evt, an event named
// name. It adds nothing unless the change is a webhook event that succeeded on a user.
func Attach(evt *eventbus.Event, name string, p audit.Payload) *eventbus.Event {
	payload, ok := FromAudit(name, p)
	if !ok {
		return evt
	}
	return evt.With(payload)
}

// FromAudit projects the audit payload of the change an event named name records onto the fields a webhook
// may carry. It reports false unless the change is a webhook event that succeeded on a user.
func FromAudit(name string, p audit.Payload) (Payload, bool) {
	target := p.Target()
	if !slices.Contains(EventNames, name) || p.Outcome().Result != audit.ResultSucceeded ||
		target.Type != audit.TargetTypeUser || target.ID == "" {
		return Payload{}, false
	}
	data := map[string]string{
		"subjectType":      SubjectTypeUser,
		"subjectId":        target.ID,
		"initiatingEntity": initiatingEntity(name, p.Actor(), target.ID),
	}
	switch name {
	case audit.EventUserCredentialInvalidate:
		if credentialType := p.Details()[audit.DetailCredentialType]; credentialType != "" {
			data["credentialType"] = credentialType
		}
	case audit.EventUserLock:
		if method := p.Details()[audit.DetailAuthenticationMethod]; method != "" {
			data["scope"] = method
		}
	}
	return Payload{SubjectType: SubjectTypeUser, SubjectID: target.ID, Data: data}, true
}

// initiatingEntity returns who caused a change to the user with userID: the user themselves, an
// administrator, ThunderID by policy, or the system.
func initiatingEntity(eventType string, actor audit.Actor, userID string) string {
	switch {
	case actor.Type == audit.ActorTypeUser && actor.ID == userID:
		return initiatingEntityUser
	case eventType == audit.EventUserLock:
		return initiatingEntityPolicy
	case eventType == audit.EventUserCreate && actor.Type == audit.ActorTypeAnonymous:
		// Self-registration runs before the user exists, so it has no authenticated actor.
		return initiatingEntityUser
	case actor.Type == audit.ActorTypeSystem || actor.Type == audit.ActorTypeAnonymous:
		return initiatingEntitySystem
	default:
		return initiatingEntityAdmin
	}
}
