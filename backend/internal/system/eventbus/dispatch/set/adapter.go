// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package set

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/dispatch"
	"github.com/thunder-id/thunderid/internal/system/eventbus/securityevent"
	"github.com/thunder-id/thunderid/internal/system/jose/jwt"
	"github.com/thunder-id/thunderid/internal/system/log"
)

// adapter is the "set" adapter.
type adapter struct {
	jwtService jwt.JWTServiceInterface
}

// newAdapter creates the "set" adapter, which signs SETs with jwtService.
func newAdapter(jwtService jwt.JWTServiceInterface) *adapter {
	return &adapter{jwtService: jwtService}
}

// Name implements dispatch.AdapterInterface.
func (a *adapter) Name() string {
	return adapterName
}

// Events implements dispatch.AdapterInterface.
func (a *adapter) Events() map[string]eventbus.Category {
	return map[string]eventbus.Category{securityevent.EventTokenRevocation: securityevent.CategorySecurity}
}

// CreateRenderer implements dispatch.AdapterInterface.
func (a *adapter) CreateRenderer(receiver dispatch.Receiver, raw map[string]interface{}) (
	dispatch.RendererInterface, error) {
	var parsed settings
	if err := dispatch.DecodeSettings(raw, &parsed); err != nil {
		return nil, err
	}
	eventType := defaultRevocationEventType
	if parsed.TokenRevocationEventType != nil {
		eventType = *parsed.TokenRevocationEventType
	}
	if !isAbsoluteURI(eventType) {
		return nil, fmt.Errorf("token_revocation_event_type must be an absolute URI: %q", eventType)
	}
	chunkSize := maxChunkSize
	if parsed.ChunkSize != nil {
		chunkSize = *parsed.ChunkSize
	}
	if chunkSize < 1 || chunkSize > maxChunkSize {
		return nil, fmt.Errorf("chunk_size must be from 1 to %d", maxChunkSize)
	}
	return &renderer{jwtService: a.jwtService, eventType: eventType,
		audience: receiver.URL, dispatcherID: receiver.DispatcherID, chunkSize: chunkSize,
		logger: log.GetLogger().With(log.String(log.LoggerKeyComponentName, "EventDispatch"))}, nil
}

// isAbsoluteURI reports whether value is a URI with a scheme, such as an https URL or a URN.
func isAbsoluteURI(value string) bool {
	parsed, err := url.Parse(value)
	return err == nil && parsed.Scheme != ""
}

// renderer builds the SETs for one receiver.
type renderer struct {
	jwtService   jwt.JWTServiceInterface
	eventType    string
	audience     string
	dispatcherID string
	chunkSize    int
	logger       *log.Logger
}

// Build implements dispatch.RendererInterface: one SET per chunk of entries, all sharing the event's
// transaction id.
func (r *renderer) Build(ctx context.Context, env eventbus.Envelope, payload eventbus.Payload) (
	[]dispatch.Request, error) {
	revocation, ok := payload.(securityevent.TokenRevocation)
	if !ok {
		return nil, fmt.Errorf("unsupported payload %T", payload)
	}
	entries := contractEntries(revocation.Entries)
	if skipped := len(revocation.Entries) - len(entries); skipped > 0 {
		r.logger.Debug(ctx, "Skipped entries the contract cannot express", log.String("dispatcherID", r.dispatcherID),
			log.String("eventID", env.ID), log.Int("skipped", skipped))
	}
	requests := make([]dispatch.Request, 0, (len(entries)+r.chunkSize-1)/r.chunkSize)
	for chunk := range slices.Chunk(entries, r.chunkSize) {
		token, svcErr := r.jwtService.GenerateSecurityEventToken(ctx, map[string]interface{}{
			claimAudience:    r.audience,
			claimTransaction: revocation.TransactionID,
			claimEvents: map[string]interface{}{
				r.eventType: eventBody{Revoked: chunk},
			},
		})
		if svcErr != nil {
			return nil, fmt.Errorf("failed to sign the security event token: %s", svcErr.Error.DefaultValue)
		}
		requests = append(requests, dispatch.Request{
			ContentType: contentTypeSecEvent,
			Body:        []byte(token),
			Key:         env.ID + "/" + strconv.Itoa(len(requests)),
		})
	}
	return requests, nil
}

// contractEntries maps revocation entries to the contract. An entry of a kind the contract does not know, or
// missing a claim value its kind matches on, is left out.
func contractEntries(revocations []securityevent.RevocationEntry) []entry {
	entries := make([]entry, 0, len(revocations))
	for _, revocation := range revocations {
		if !revocation.IsComplete() {
			continue
		}
		e := entry{OUID: revocation.OUID, RevokedAt: unixSeconds(revocation.Cutoff),
			ExpiresAt: unixSecondsUp(revocation.ExpiresAt)}
		switch revocation.Kind {
		case securityevent.EntryKindToken:
			e.Format, e.JTI = formatJWTID, revocation.JTI
		case securityevent.EntryKindTokenFamily:
			e.Format, e.TFID = formatTokenFamily, revocation.TokenFamily
		case securityevent.EntryKindSubject:
			e.Format, e.Sub = formatSubject, revocation.Subject
		case securityevent.EntryKindClient:
			e.Format, e.ClientID = formatClientID, revocation.ClientID
		case securityevent.EntryKindSubjectScope:
			e.Format, e.Sub, e.Aud, e.Scope = formatSubjectScope, revocation.Subject, revocation.Audience,
				revocation.Scope
		case securityevent.EntryKindSubjectScopeSubtree:
			e.Format, e.Sub, e.Aud, e.Scope = formatSubjectScopeTree, revocation.Subject, revocation.Audience,
				revocation.Scope
			e.ScopeDelimiter = revocation.ScopeDelimiter
		case securityevent.EntryKindScope:
			e.Format, e.Aud, e.Scope = formatScope, revocation.Audience, revocation.Scope
		}
		entries = append(entries, e)
	}
	return entries
}

// unixSeconds is t in epoch seconds rounded down, or zero for the zero time. A cutoff rounded down still
// covers every token issued at or before it, since iat is in whole seconds.
func unixSeconds(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

// unixSecondsUp is t in epoch seconds rounded up, so a receiver never forgets an entry early.
func unixSecondsUp(t time.Time) int64 {
	seconds := t.Unix()
	if t.Nanosecond() > 0 {
		seconds++
	}
	return seconds
}
