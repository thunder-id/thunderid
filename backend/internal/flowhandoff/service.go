// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package flowhandoff keeps the record of each handoff a flow records, apart from the flow execution that recorded
// it: a link with a token starts the next person's run from it. It serves the records of type MEMBER, invitations
// to join an organization unit, as the invitation API, where administrators list, resend and revoke them.
package flowhandoff

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"

	flowcommon "github.com/thunder-id/thunderid/internal/flow/common"
	flowconfig "github.com/thunder-id/thunderid/internal/flow/config"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/cryptolib"
	"github.com/thunder-id/thunderid/internal/system/filter"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// FlowHandoffServiceInterface manages handoff records for the invitation API. Its methods authorize the caller
// against the record's organization unit, except Resume, which the link's token authorizes.
type FlowHandoffServiceInterface interface {
	// Resume starts the next person's run of the flow that recorded an open handoff, at the handoff's onResume
	// node, and returns its execution ID and first challenge token. A run started from it earlier ends.
	Resume(ctx context.Context, id, token string) (*ResumeResponse, *tidcommon.ServiceError)
	// List lists the invitations into the organization units the caller may list users in.
	List(ctx context.Context, filter ListFilter) (*InvitationListResponse, *tidcommon.ServiceError)
	// Get returns an invitation the caller may read users in the unit of.
	Get(ctx context.Context, id string) (*InvitationResponse, *tidcommon.ServiceError)
	// Resend sends the link of a pending or expired invitation again and restarts its validity.
	Resend(ctx context.Context, id string) (*ResendResponse, *tidcommon.ServiceError)
	// Revoke withdraws a pending invitation.
	Revoke(ctx context.Context, id string) (*InvitationResponse, *tidcommon.ServiceError)
}

// HandoffRecorderInterface writes handoff records for the handoff and link steps of a running flow. It does not
// authorize the caller: the flow definition is the authorization, so only the flow's executors hold it.
type HandoffRecorderInterface interface {
	// RecordHandoff records a flow's handoff on the draft its link step wrote, which makes the link work. A record
	// already sent keeps its own handoff.
	RecordHandoff(ctx context.Context, handoff *flowcommon.FlowHandoff) *tidcommon.ServiceError
	// IssueLink writes the draft of a handoff record and returns its link token, which works once the handoff is
	// recorded. A contact with a pending record into the unit is refused.
	IssueLink(ctx context.Context, id string, req IssueRequest) (string, *tidcommon.ServiceError)
	// ReissueLink gives a pending record a new link token, which stops the links sent before, and returns it.
	ReissueLink(ctx context.Context, id string) (string, *tidcommon.ServiceError)
	// VerifyLinkToken checks a link token against an open record.
	VerifyLinkToken(ctx context.Context, id, token string) *tidcommon.ServiceError
	// Complete closes an open record as accepted by userID.
	Complete(ctx context.Context, id, userID string) *tidcommon.ServiceError
	// Decline closes an open record as declined.
	Decline(ctx context.Context, id string) *tidcommon.ServiceError
}

// flowRunner starts and ends runs of the flow that recorded a handoff.
type flowRunner interface {
	ResumeHandoff(ctx context.Context, handoff *flowcommon.FlowHandoff) (string, string, *tidcommon.ServiceError)
	// ReplayHandoff returns nil data when the run did not start or stopped to wait for input.
	ReplayHandoff(ctx context.Context, handoff *flowcommon.FlowHandoff, nodeID string) (map[string]string,
		*tidcommon.ServiceError)
	AbortExecution(ctx context.Context, executionID string) *tidcommon.ServiceError
}

// flowHandoffService is the default FlowHandoffServiceInterface.
type flowHandoffService struct {
	store        handoffStoreInterface
	authz        sysauthz.SystemAuthorizationServiceInterface
	serverConfig flowconfig.ServerConfigReader
	cryptoSvc    providers.RuntimeCryptoProvider
	runner       flowRunner
	now          func() time.Time
	logger       *log.Logger
}

// newFlowHandoffService creates a flow handoff service.
func newFlowHandoffService(store handoffStoreInterface, authz sysauthz.SystemAuthorizationServiceInterface,
	serverConfig flowconfig.ServerConfigReader, cryptoSvc providers.RuntimeCryptoProvider) *flowHandoffService {
	return &flowHandoffService{
		store:        store,
		authz:        authz,
		serverConfig: serverConfig,
		cryptoSvc:    cryptoSvc,
		now:          func() time.Time { return time.Now().UTC() },
		logger:       log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowHandoffService")),
	}
}

// RecordHandoff records a flow's handoff on the draft its invite step wrote and sends the record: from now on its
// link works. A handoff with no invite step before it is kept as a draft. A sent record keeps its own handoff, so
// a resend that runs through the step changes nothing.
func (s *flowHandoffService) RecordHandoff(ctx context.Context,
	handoff *flowcommon.FlowHandoff) *tidcommon.ServiceError {
	if handoff == nil || handoff.ID == "" {
		return &tidcommon.InternalServerError
	}
	data, err := json.Marshal(handoff)
	if err != nil {
		s.logger.Error(ctx, "Failed to serialize a handoff", log.Error(err))
		return &tidcommon.InternalServerError
	}
	sealed, svcErr := s.encrypt(ctx, data)
	if svcErr != nil {
		return svcErr
	}

	now := s.now()
	expiry, retention := s.lifetimes(ctx, handoff.FlowType)
	existing, svcErr := s.getRecord(ctx, handoff.ID)
	switch {
	case svcErr == nil && existing.Status != statusDraft:
		return nil
	case svcErr == nil:
		draft := *existing
		draft.Handoff = sealed
		draft.OriginExecutionID = handoff.ExecutionID
		if draft.TokenHash != "" {
			draft.Status = StatusPending
			draft.SentAt = now
			draft.ExpiresAt = now.Add(expiry)
			draft.ExpiryTime = now.Add(expiry + retention)
		}
		return s.writeDraft(ctx, &draft)
	case svcErr.Code != ErrorInvitationNotFound.Code:
		return svcErr
	}

	// A draft no flow sends is purged once a record sent now would expire.
	draft := &HandoffRecord{ID: handoff.ID, FlowID: handoff.FlowID, Status: statusDraft, Revision: 1, Handoff: sealed,
		OriginExecutionID: handoff.ExecutionID, SentAt: now, CreatedAt: now, ExpiresAt: now.Add(expiry),
		ExpiryTime: now.Add(expiry)}
	if err := s.store.CreateHandoff(ctx, draft); err != nil {
		s.logger.Error(ctx, "Failed to record a handoff", log.String("handoffID", handoff.ID), log.Error(err))
		return &tidcommon.InternalServerError
	}
	return nil
}

// IssueLink writes the draft of the record req describes, with a new link token, and returns the token.
// The link works once the flow's handoff step records the handoff. A run sent back to its invite step before that
// writes the draft again; a sent record is refused.
func (s *flowHandoffService) IssueLink(ctx context.Context, id string, req IssueRequest) (
	string, *tidcommon.ServiceError) {
	if id == "" {
		return "", &tidcommon.InternalServerError
	}
	existing, svcErr := s.getRecord(ctx, id)
	switch {
	case svcErr == nil && existing.Status != statusDraft:
		return "", &ErrorInvitationClosed
	case svcErr != nil && svcErr.Code != ErrorInvitationNotFound.Code:
		return "", svcErr
	}

	attribute, value := req.ContactAttribute, normalizeContact(req.ContactValue)
	if len(value) > maxContactLength {
		return "", ErrorInvalidContact.WithParams(map[string]string{"max": strconv.Itoa(maxContactLength)})
	}
	// A record with no contact is a link the flow only shows; nothing tells two of them apart. Two requests at
	// the same moment can both pass this check.
	if value != "" {
		if svcErr := s.closeStalePending(ctx, req.OUID, req.FlowID, attribute, value); svcErr != nil {
			return "", svcErr
		}
	}

	token, err := cryptolib.GenerateSecureToken()
	if err != nil {
		s.logger.Error(ctx, "Failed to generate a record token", log.Error(err))
		return "", &tidcommon.InternalServerError
	}
	now := s.now()
	expiry, _ := s.lifetimes(ctx, req.FlowType)
	draft := &HandoffRecord{ID: id, Status: statusDraft, Revision: 1, CreatedAt: now}
	if existing != nil {
		draft = existing
	}
	draft.OUID = req.OUID
	draft.FlowID = req.FlowID
	draft.UserType = req.UserType
	draft.ContactAttribute = attribute
	draft.ContactValue = value
	draft.InitiatorType = req.InitiatorType
	draft.InitiatorID = req.InitiatorID
	draft.FlowType = req.FlowType
	draft.Channel = req.Channel
	draft.TokenHash = cryptolib.HashToken(token)
	draft.SentAt = now
	draft.ExpiresAt = now.Add(expiry)
	draft.ExpiryTime = now.Add(expiry)

	if existing == nil {
		if err := s.store.CreateHandoff(ctx, draft); err != nil {
			s.logger.Error(ctx, "Failed to write a record", log.String("handoffID", id), log.Error(err))
			return "", &tidcommon.InternalServerError
		}
		return token, nil
	}
	if svcErr := s.writeDraft(ctx, draft); svcErr != nil {
		return "", svcErr
	}
	return token, nil
}

// writeDraft writes inv over its draft. A draft another request sent since the read is left as it is.
func (s *flowHandoffService) writeDraft(ctx context.Context, inv *HandoffRecord) *tidcommon.ServiceError {
	written, err := s.store.WriteDraft(ctx, inv)
	if err != nil {
		s.logger.Error(ctx, "Failed to write a record draft", log.String("handoffID", inv.ID),
			log.Error(err))
		return &tidcommon.InternalServerError
	}
	if !written {
		return &ErrorInvitationClosed
	}
	return nil
}

// ReissueLink gives a pending record a new link token, which stops the links sent before, and returns it. A write
// since the read, such as the invitee opening the link, is read again once.
func (s *flowHandoffService) ReissueLink(ctx context.Context, id string) (string, *tidcommon.ServiceError) {
	token, err := cryptolib.GenerateSecureToken()
	if err != nil {
		s.logger.Error(ctx, "Failed to generate a record token", log.Error(err))
		return "", &tidcommon.InternalServerError
	}
	for attempt := 0; attempt < 2; attempt++ {
		inv, svcErr := s.getRecord(ctx, id)
		if svcErr != nil {
			return "", svcErr
		}
		if inv.Status != StatusPending {
			return "", &ErrorInvitationClosed
		}
		reissued := *inv
		reissued.TokenHash = cryptolib.HashToken(token)
		written, err := s.store.UpdateHandoff(ctx, &reissued, inv.Revision)
		if err != nil {
			s.logger.Error(ctx, "Failed to reissue a record link", log.String("handoffID", id), log.Error(err))
			return "", &tidcommon.InternalServerError
		}
		if written {
			return token, nil
		}
	}
	return "", &ErrorInvitationClosed
}

// VerifyLinkToken checks a link token against an open record.
func (s *flowHandoffService) VerifyLinkToken(ctx context.Context, id, token string) *tidcommon.ServiceError {
	_, svcErr := s.getOpen(ctx, id, token)
	return svcErr
}

// Complete closes an open record as accepted by userID.
func (s *flowHandoffService) Complete(ctx context.Context, id, userID string) *tidcommon.ServiceError {
	return s.closeOpen(ctx, id, StatusAccepted, userID)
}

// Decline closes an open record as declined.
func (s *flowHandoffService) Decline(ctx context.Context, id string) *tidcommon.ServiceError {
	return s.closeOpen(ctx, id, StatusDeclined, "")
}

// Resume starts the next person's run from an open record's handoff.
func (s *flowHandoffService) Resume(ctx context.Context, id, token string) (
	*ResumeResponse, *tidcommon.ServiceError) {
	inv, svcErr := s.getOpen(ctx, id, token)
	if svcErr != nil {
		return nil, svcErr
	}
	handoff, svcErr := s.openHandoff(ctx, inv)
	if svcErr != nil {
		return nil, svcErr
	}
	executionID, challengeToken, svcErr := s.runner.ResumeHandoff(ctx, handoff)
	if svcErr != nil {
		if svcErr.Type == tidcommon.ClientErrorType {
			return nil, &ErrorInvitationNotUsable
		}
		return nil, svcErr
	}

	started := *inv
	started.ResumedExecutionID = executionID
	written, err := s.store.UpdateHandoff(ctx, &started, inv.Revision)
	if err == nil && !written {
		// A resend may write it since the read; record the run on it as it is then, if it is still open.
		if current, openErr := s.getOpen(ctx, id, token); openErr == nil {
			inv = current
			started = *inv
			started.ResumedExecutionID = executionID
			written, err = s.store.UpdateHandoff(ctx, &started, inv.Revision)
		}
	}
	if err != nil || !written {
		// Closed, resent or opened again by another request since it was read.
		s.abort(ctx, executionID)
		if err != nil {
			s.logger.Error(ctx, "Failed to record the next person's run", log.String("handoffID", id), log.Error(err))
			return nil, &tidcommon.InternalServerError
		}
		return nil, &ErrorInvitationNotUsable
	}
	// One run per record: opening the link again ends the run opened before.
	s.abort(ctx, inv.ResumedExecutionID)
	s.logger.Debug(ctx, "Started a run from a handoff", log.String("handoffID", id),
		log.String("originExecutionID", inv.OriginExecutionID), log.String(log.LoggerKeyExecutionID, executionID))
	return &ResumeResponse{ExecutionID: executionID, ChallengeToken: challengeToken}, nil
}

// List lists the records into the organization units the caller may list users in.
func (s *flowHandoffService) List(ctx context.Context, filter ListFilter) (
	*InvitationListResponse, *tidcommon.ServiceError) {
	if filter.Limit <= 0 {
		filter.Limit = serverconst.DefaultPageSize
	}
	if filter.Limit > serverconst.MaxPageSize {
		return nil, ErrorInvalidLimit.WithParams(map[string]string{"max": strconv.Itoa(serverconst.MaxPageSize)})
	}
	if filter.Offset < 0 {
		return nil, &ErrorInvalidOffset
	}
	if filter.Status != "" && !isKnownStatus(filter.Status) {
		return nil, &ErrorInvalidFilter
	}

	ouIDs, all, svcErr := sysauthz.ResolveListOUs(ctx, s.authz, s.logger, security.ActionListUsers, filter.OUID)
	if svcErr != nil {
		return nil, svcErr
	}
	if !all && len(ouIDs) == 0 {
		return &InvitationListResponse{StartIndex: filter.Offset + 1, Invitations: []InvitationResponse{},
			Links: []sysutils.Link{}}, nil
	}
	now := s.now()
	storeFilter := storeListFilter{OUIDs: ouIDs, Status: filter.Status, Contact: filter.Contact,
		ContactPrefix: filter.ContactPrefix, Now: now, Limit: filter.Limit, Offset: filter.Offset}

	records, total, err := s.store.ListHandoffs(ctx, storeFilter)
	if err != nil {
		s.logger.Error(ctx, "Failed to list records", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	resp := &InvitationListResponse{
		TotalResults: total,
		StartIndex:   filter.Offset + 1,
		Count:        len(records),
		Invitations:  make([]InvitationResponse, 0, len(records)),
		Links: sysutils.BuildPaginationLinks(invitationsPath, filter.Limit, filter.Offset, total,
			filterQuery(filter)),
	}
	for i := range records {
		resp.Invitations = append(resp.Invitations, toResponse(&records[i], now))
	}
	return resp, nil
}

// Get returns a record the caller may read users in the unit of.
func (s *flowHandoffService) Get(ctx context.Context, id string) (
	*InvitationResponse, *tidcommon.ServiceError) {
	inv, svcErr := s.getAuthorized(ctx, id, security.ActionReadUser)
	if svcErr != nil {
		return nil, svcErr
	}
	resp := toResponse(inv, s.now())
	return &resp, nil
}

// Resend sends a pending or expired record again and restarts its validity. The flow runs again from the node its
// handoff step names in onResend: from the invite step, which gives the record a new link and stops the old one, or
// from a later step, which sends the same link. With none, the validity is renewed, and an onboarding flow's link
// is returned.
func (s *flowHandoffService) Resend(ctx context.Context, id string) (
	*ResendResponse, *tidcommon.ServiceError) {
	inv, svcErr := s.getAuthorized(ctx, id, security.ActionCreateUser)
	if svcErr != nil {
		return nil, svcErr
	}
	if inv.Status != StatusPending {
		return nil, &ErrorInvitationClosed
	}
	if s.now().Sub(inv.SentAt) < resendCooldown {
		return nil, ErrorInvitationSentRecently.WithParams(
			map[string]string{"seconds": strconv.Itoa(int(resendCooldown.Seconds()))})
	}
	handoff, svcErr := s.openHandoff(ctx, inv)
	if svcErr != nil {
		if svcErr.Code == ErrorInvitationNotUsable.Code {
			return nil, &ErrorInvitationNotResendable
		}
		return nil, svcErr
	}

	var data map[string]string
	if handoff.ResendNodeID != "" {
		data, svcErr = s.runner.ReplayHandoff(ctx, handoff, handoff.ResendNodeID)
		if data == nil {
			// The run did not start, such as when the flow no longer has the node, or it stopped to wait for input.
			if svcErr != nil && svcErr.Type == tidcommon.ClientErrorType {
				return nil, &ErrorInvitationNotResendable
			}
			return nil, svcErr
		}
	}

	updated, svcErr := s.renew(ctx, inv)
	if svcErr != nil {
		return nil, svcErr
	}
	resp := &ResendResponse{Invitation: toResponse(updated, s.now())}
	// The link goes back only when it was not delivered: the one the replay returned, which may be new, or with no
	// replay the one the handoff carries, which only an onboarding flow shows its administrator.
	switch {
	case handoff.ResendNodeID == "":
		if inv.FlowType == providers.FlowTypeUserOnboarding {
			resp.InviteLink = handoff.RuntimeData[flowcommon.RuntimeKeyInviteLink]
		}
	case data[flowcommon.DataEmailSent] != "true" && data[flowcommon.DataSMSSent] != "true":
		resp.InviteLink = data[flowcommon.DataInviteLink]
	}
	return resp, nil
}

// renew restarts the validity of a pending record, as read, and counts the resend. Another resend since the read
// is reported as sent recently; one written for another reason, such as its new link or the next person opening it,
// is renewed as it is then.
func (s *flowHandoffService) renew(ctx context.Context, inv *HandoffRecord) (*HandoffRecord, *tidcommon.ServiceError) {
	expiry, retention := s.lifetimes(ctx, inv.FlowType)
	for attempt := 0; ; attempt++ {
		now := s.now()
		renewed := *inv
		renewed.ResendCount++
		renewed.SentAt = now
		renewed.ExpiresAt = now.Add(expiry)
		renewed.ExpiryTime = now.Add(expiry + retention)
		written, err := s.store.UpdateHandoff(ctx, &renewed, inv.Revision)
		if err != nil {
			s.logger.Error(ctx, "Failed to renew a record", log.String("handoffID", inv.ID), log.Error(err))
			return nil, &tidcommon.InternalServerError
		}
		if written {
			return s.getRecord(ctx, inv.ID)
		}
		current, svcErr := s.getRecord(ctx, inv.ID)
		if svcErr != nil {
			return nil, svcErr
		}
		if current.Status != StatusPending {
			return nil, &ErrorInvitationClosed
		}
		if current.ResendCount != inv.ResendCount || attempt > 0 {
			return nil, ErrorInvitationSentRecently.WithParams(
				map[string]string{"seconds": strconv.Itoa(int(resendCooldown.Seconds()))})
		}
		inv = current
	}
}

// Revoke withdraws a pending record.
func (s *flowHandoffService) Revoke(ctx context.Context, id string) (
	*InvitationResponse, *tidcommon.ServiceError) {
	inv, svcErr := s.getAuthorized(ctx, id, security.ActionCreateUser)
	if svcErr != nil {
		return nil, svcErr
	}
	if inv.Status != StatusPending {
		return nil, &ErrorInvitationClosed
	}
	closed, svcErr := s.close(ctx, inv, StatusRevoked, "")
	if svcErr == nil && !closed {
		// A resend since the read moved the revision on; revoke the record as it is now.
		if inv, svcErr = s.getRecord(ctx, id); svcErr == nil && inv.Status == StatusPending {
			closed, svcErr = s.close(ctx, inv, StatusRevoked, "")
		}
	}
	if svcErr != nil {
		return nil, svcErr
	}
	if !closed {
		return nil, &ErrorInvitationClosed
	}
	s.abort(ctx, inv.ResumedExecutionID)
	updated, svcErr := s.getRecord(ctx, id)
	if svcErr != nil {
		return nil, svcErr
	}
	resp := toResponse(updated, s.now())
	return &resp, nil
}

// closeStalePending clears the way for a new record of a contact into a unit from a flow. A pending record past its
// validity is closed as expired, so it shows as expired with a close time and can no longer be resent, and a run
// the next person started from it ends. One that is still open refuses the contact.
func (s *flowHandoffService) closeStalePending(ctx context.Context, ouID, flowID, attribute,
	value string) *tidcommon.ServiceError {
	existing, err := s.store.GetPendingHandoff(ctx, ouID, contactKey(attribute, value), flowID)
	if errors.Is(err, errHandoffNotFound) {
		return nil
	}
	if err != nil {
		s.logger.Error(ctx, "Failed to read the pending record of a contact", log.Error(err))
		return &tidcommon.InternalServerError
	}
	if existing.EffectiveStatus(s.now()) == StatusPending {
		return &ErrorInvitationAlreadyPending
	}
	if _, svcErr := s.close(ctx, existing, StatusExpired, ""); svcErr != nil {
		return svcErr
	}
	s.abort(ctx, existing.ResumedExecutionID)
	return nil
}

// close closes a pending record, as read, with status, and clears its link token and handoff. It reports whether
// one was closed: nothing changes when another request wrote the record since it was read.
func (s *flowHandoffService) close(ctx context.Context, inv *HandoffRecord, status Status,
	userID string) (bool, *tidcommon.ServiceError) {
	now := s.now()
	_, retention := s.lifetimes(ctx, inv.FlowType)
	closed := *inv
	closed.Status = status
	closed.TokenHash = ""
	closed.ClosedAt = now
	closed.AcceptedUserID = userID
	closed.ExpiryTime = now.Add(retention)
	written, err := s.store.UpdateHandoff(ctx, &closed, inv.Revision)
	if err != nil {
		s.logger.Error(ctx, "Failed to close a record", log.String("handoffID", inv.ID), log.Error(err))
		return false, &tidcommon.InternalServerError
	}
	return written, nil
}

// closeOpen closes a pending record with status from the next person's run. Its validity is checked when the run
// starts, so one that expired since is closed too.
func (s *flowHandoffService) closeOpen(ctx context.Context, id string, status Status,
	userID string) *tidcommon.ServiceError {
	// A resend since the read moves the revision on; close the record as it is then.
	for attempt := 0; attempt < 2; attempt++ {
		inv, svcErr := s.getRecord(ctx, id)
		if svcErr != nil {
			if svcErr.Code == ErrorInvitationNotFound.Code {
				return &ErrorInvitationNotUsable
			}
			return svcErr
		}
		if inv.Status != StatusPending {
			return &ErrorInvitationNotUsable
		}
		closed, svcErr := s.close(ctx, inv, status, userID)
		if svcErr != nil || closed {
			return svcErr
		}
	}
	return &ErrorInvitationNotUsable
}

// getOpen returns a record that is pending, within its validity, and whose link token is token.
func (s *flowHandoffService) getOpen(ctx context.Context, id, token string) (*HandoffRecord, *tidcommon.ServiceError) {
	inv, svcErr := s.getRecord(ctx, id)
	if svcErr != nil {
		if svcErr.Code == ErrorInvitationNotFound.Code {
			return nil, &ErrorInvitationNotUsable
		}
		return nil, svcErr
	}
	if inv.EffectiveStatus(s.now()) != StatusPending || token == "" ||
		!cryptolib.ValidateTokenHash(token, inv.TokenHash) {
		return nil, &ErrorInvitationNotUsable
	}
	return inv, nil
}

// openHandoff returns the handoff a record starts from.
func (s *flowHandoffService) openHandoff(ctx context.Context, inv *HandoffRecord) (
	*flowcommon.FlowHandoff, *tidcommon.ServiceError) {
	if s.runner == nil || inv.Handoff == "" {
		return nil, &ErrorInvitationNotUsable
	}
	if s.cryptoSvc == nil {
		return nil, &tidcommon.InternalServerError
	}
	// A handoff sealed under another key, such as before a key change, can't be used.
	data, svcErr := s.decrypt(ctx, inv.Handoff)
	if svcErr != nil {
		return nil, &ErrorInvitationNotUsable
	}
	var handoff flowcommon.FlowHandoff
	if err := json.Unmarshal([]byte(data), &handoff); err != nil {
		s.logger.Error(ctx, "Failed to read the handoff of a record", log.String("handoffID", inv.ID),
			log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	handoff.ID = inv.ID
	handoff.ExecutionID = inv.OriginExecutionID
	return &handoff, nil
}

// abort ends a run the next person started. A run that already ended needs nothing.
func (s *flowHandoffService) abort(ctx context.Context, executionID string) {
	if executionID == "" || s.runner == nil {
		return
	}
	if svcErr := s.runner.AbortExecution(ctx, executionID); svcErr != nil {
		s.logger.Warn(ctx, "Failed to end the next person's run", log.String(log.LoggerKeyExecutionID, executionID),
			log.String("error", svcErr.Code))
	}
}

// encrypt encrypts data with the runtime key.
func (s *flowHandoffService) encrypt(ctx context.Context, data []byte) (string, *tidcommon.ServiceError) {
	if s.cryptoSvc == nil {
		return "", &tidcommon.InternalServerError
	}
	ciphertext, _, err := s.cryptoSvc.Encrypt(ctx, nil, string(cryptolib.AlgorithmAESGCM), nil, data)
	if err != nil {
		s.logger.Error(ctx, "Failed to encrypt record data", log.Error(err))
		return "", &tidcommon.InternalServerError
	}
	return string(ciphertext), nil
}

// decrypt decrypts what encrypt returned.
func (s *flowHandoffService) decrypt(ctx context.Context, sealed string) (string, *tidcommon.ServiceError) {
	if s.cryptoSvc == nil || sealed == "" {
		return "", &tidcommon.InternalServerError
	}
	data, err := s.cryptoSvc.Decrypt(ctx, nil, string(cryptolib.AlgorithmAESGCM), nil, []byte(sealed))
	if err != nil {
		s.logger.Error(ctx, "Failed to decrypt record data", log.Error(err))
		return "", &tidcommon.InternalServerError
	}
	return string(data), nil
}

// getAuthorized returns a record the caller may perform action on users in its unit. One the caller may not
// see is reported as not found.
func (s *flowHandoffService) getAuthorized(ctx context.Context, id string, action security.Action) (
	*HandoffRecord, *tidcommon.ServiceError) {
	inv, svcErr := s.getRecord(ctx, id)
	if svcErr != nil {
		return nil, svcErr
	}
	// A draft is a handoff no flow has sent yet; it is not a record.
	if inv.Status == statusDraft {
		return nil, &ErrorInvitationNotFound
	}
	allowed, svcErr := s.authz.IsActionAllowed(ctx, action,
		&sysauthz.ActionContext{ResourceType: security.ResourceTypeUser, OUID: inv.OUID})
	if svcErr == nil && allowed && inv.OUID == "" {
		// Sent before its flow chose a unit: only a caller who may act in every unit can see it, as in the list.
		var accessible *sysauthz.AccessibleResources
		accessible, svcErr = s.authz.GetAccessibleResources(ctx, action, security.ResourceTypeOU)
		allowed = svcErr == nil && accessible.AllAllowed
	}
	if svcErr != nil {
		s.logger.Error(ctx, "Failed to authorize a record action", log.String("action", string(action)),
			log.String("error", svcErr.Code))
		return nil, &tidcommon.InternalServerError
	}
	if !allowed {
		return nil, &ErrorInvitationNotFound
	}
	return inv, nil
}

// getRecord reads a record by ID.
func (s *flowHandoffService) getRecord(ctx context.Context, id string) (*HandoffRecord, *tidcommon.ServiceError) {
	if id == "" {
		return nil, &ErrorInvitationNotFound
	}
	inv, err := s.store.GetHandoff(ctx, id)
	if errors.Is(err, errHandoffNotFound) {
		return nil, &ErrorInvitationNotFound
	}
	if err != nil {
		s.logger.Error(ctx, "Failed to read a record", log.String("handoffID", id), log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	return inv, nil
}

// lifetimes returns how long a record of flowType stays valid, as long as a paused run of that flow type, and how
// long it is kept after it closes.
func (s *flowHandoffService) lifetimes(ctx context.Context,
	flowType providers.FlowType) (time.Duration, time.Duration) {
	cfg := flowconfig.ReadFlowSectionConfig(ctx, s.serverConfig)
	expiry := time.Duration(cfg.ExpirySeconds(flowType)) * time.Second
	retention := defaultRetention
	if seconds := cfg.Invitation.RetentionSeconds; seconds > 0 {
		retention = time.Duration(seconds) * time.Second
	}
	return expiry, retention
}

// normalizeContact returns the form a contact value is stored and matched in.
func normalizeContact(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

// isKnownStatus reports whether status is one a record can present.
func isKnownStatus(status Status) bool {
	switch status {
	case StatusPending, StatusAccepted, StatusDeclined, StatusRevoked, StatusExpired:
		return true
	default:
		return false
	}
}

// toResponse returns a record as the API presents it at now.
func toResponse(inv *HandoffRecord, now time.Time) InvitationResponse {
	resp := InvitationResponse{
		ID:     inv.ID,
		OUID:   inv.OUID,
		Status: inv.EffectiveStatus(now),
		Contact: ContactResponse{
			Attribute: inv.ContactAttribute, Value: inv.ContactValue, Channel: inv.Channel,
		},
		SentAt:      inv.SentAt.UTC().Format(time.RFC3339),
		ExpiresAt:   inv.ExpiresAt.UTC().Format(time.RFC3339),
		ResendCount: inv.ResendCount,
		Properties:  map[string]string{},
	}
	if !inv.ClosedAt.IsZero() {
		resp.ClosedAt = inv.ClosedAt.UTC().Format(time.RFC3339)
	}
	for key, value := range map[string]string{
		propertyFlowType:       string(inv.FlowType),
		propertyInvitedByID:    inv.InitiatorID,
		propertyInvitedByType:  inv.InitiatorType,
		propertyUserType:       inv.UserType,
		propertyAcceptedUserID: inv.AcceptedUserID,
	} {
		if value != "" {
			resp.Properties[key] = value
		}
	}
	return resp
}

// filterQuery renders the list filter as the filter query parameter the page links repeat.
func filterQuery(listFilter ListFilter) string {
	var terms []string
	if listFilter.OUID != "" {
		terms = append(terms, filter.AttributeOUID+` eq "`+listFilter.OUID+`"`)
	}
	if listFilter.Status != "" {
		terms = append(terms, filterAttributeStatus+` eq "`+string(listFilter.Status)+`"`)
	}
	if listFilter.Contact != "" {
		operator := tidcommon.OperatorEq
		if listFilter.ContactPrefix {
			operator = tidcommon.OperatorSw
		}
		terms = append(terms, filterAttributeContact+" "+string(operator)+` "`+listFilter.Contact+`"`)
	}
	if len(terms) == 0 {
		return ""
	}
	return "&" + sysutils.QueryParamFilter + "=" + url.QueryEscape(strings.Join(terms, " and "))
}
