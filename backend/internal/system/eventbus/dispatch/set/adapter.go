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
	"github.com/thunder-id/thunderid/internal/system/eventbus/security"
	"github.com/thunder-id/thunderid/internal/system/jose/jwt"
	"github.com/thunder-id/thunderid/internal/system/log"
)

// adapter is the "set" adapter.
type adapter struct {
	jwtService jwt.JWTServiceInterface
	// tokenRevocationEventType names the token revocation event in a SET. Receivers match on it.
	tokenRevocationEventType string
	// issuer is the issuer of the revoked tokens, written in every entry.
	issuer string
}

func newAdapter(jwtService jwt.JWTServiceInterface, tokenRevocationEventType, issuer string) *adapter {
	return &adapter{jwtService: jwtService, tokenRevocationEventType: tokenRevocationEventType, issuer: issuer}
}

// Name implements dispatch.AdapterInterface.
func (a *adapter) Name() string {
	return adapterName
}

// Events implements dispatch.AdapterInterface.
func (a *adapter) Events() map[string]eventbus.Category {
	return map[string]eventbus.Category{security.EventTokenRevocation: security.CategorySecurity}
}

// CreateRenderer implements dispatch.AdapterInterface.
func (a *adapter) CreateRenderer(receiver dispatch.Receiver, raw map[string]interface{}) (
	dispatch.RendererInterface, error) {
	if !isAbsoluteURI(a.tokenRevocationEventType) {
		return nil, fmt.Errorf("token_revocation_event_type must be an absolute URI: %q", a.tokenRevocationEventType)
	}
	var parsed settings
	if err := dispatch.DecodeSettings(raw, &parsed); err != nil {
		return nil, err
	}
	if parsed.ChunkSize == 0 {
		parsed.ChunkSize = maxChunkSize
	}
	if parsed.ChunkSize < 1 || parsed.ChunkSize > maxChunkSize {
		return nil, fmt.Errorf("chunk_size must be from 1 to %d", maxChunkSize)
	}
	return &renderer{jwtService: a.jwtService, eventType: a.tokenRevocationEventType, issuer: a.issuer,
		audience: receiver.URL, dispatcherID: receiver.DispatcherID, chunkSize: parsed.ChunkSize,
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
	issuer       string
	audience     string
	dispatcherID string
	chunkSize    int
	logger       *log.Logger
}

// Build implements dispatch.RendererInterface: one SET per chunk of entries, all sharing the event's
// transaction id.
func (r *renderer) Build(ctx context.Context, env eventbus.Envelope, payload eventbus.Payload) (
	[]dispatch.Request, error) {
	revocation, ok := payload.(security.TokenRevocation)
	if !ok {
		return nil, fmt.Errorf("unsupported payload %T", payload)
	}
	entries := contractEntries(revocation.Entries, r.issuer)
	if skipped := len(revocation.Entries) - len(entries); skipped > 0 {
		r.logger.Debug(ctx, "Skipped entries the contract cannot express", log.String("dispatcherID", r.dispatcherID),
			log.String("eventID", env.ID), log.Int("skipped", skipped))
	}
	requests := make([]dispatch.Request, 0, (len(entries)+r.chunkSize-1)/r.chunkSize)
	for start := 0; start < len(entries); start += r.chunkSize {
		end := min(start+r.chunkSize, len(entries))
		token, svcErr := r.jwtService.GenerateSecurityEventToken(ctx, map[string]interface{}{
			claimAudience:    r.audience,
			claimTransaction: revocation.TransactionID,
			claimEvents: map[string]interface{}{
				r.eventType: eventBody{Revoked: entries[start:end]},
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
// missing a claim value its format needs, is left out.
func contractEntries(revocations []security.RevocationEntry, issuer string) []entry {
	entries := make([]entry, 0, len(revocations))
	for _, revocation := range revocations {
		e := entry{Iss: issuer, OUID: revocation.OUID, RevokedAt: unixSeconds(revocation.Cutoff),
			ExpiresAt: unixSecondsUp(revocation.ExpiresAt)}
		var required []string
		switch revocation.Kind {
		case security.EntryKindToken:
			e.Format, e.JTI = formatJWTID, revocation.JTI
			required = []string{e.JTI}
		case security.EntryKindTokenFamily:
			e.Format, e.TFID = formatTokenFamily, revocation.TokenFamily
			required = []string{e.TFID}
		case security.EntryKindSubject:
			e.Format, e.Sub = formatSubject, revocation.Subject
			required = []string{e.Sub}
		case security.EntryKindClient:
			e.Format, e.ClientID = formatClientID, revocation.ClientID
			required = []string{e.ClientID}
		case security.EntryKindSubjectScope:
			e.Format, e.Sub, e.Aud, e.Scope = formatSubjectScope, revocation.Subject, revocation.Audience,
				revocation.Scope
			required = []string{e.Sub, e.Aud, e.Scope}
		case security.EntryKindSubjectScopeSubtree:
			e.Format, e.Sub, e.Aud, e.Scope = formatSubjectScopeTree, revocation.Subject, revocation.Audience,
				revocation.Scope
			e.ScopeDelimiter = revocation.ScopeDelimiter
			required = []string{e.Sub, e.Aud, e.Scope, e.ScopeDelimiter}
		case security.EntryKindScope:
			e.Format, e.Aud, e.Scope = formatScope, revocation.Audience, revocation.Scope
			required = []string{e.Aud, e.Scope}
		default:
			continue
		}
		if slices.Contains(required, "") {
			continue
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
