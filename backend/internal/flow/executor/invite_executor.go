// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"context"
	"fmt"
	"net/url"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/flowhandoff"
	oauth2const "github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/system/utils"
)

// inviteLinkExposableFlowTypes are the flow types whose Generate Invite step reads exposeInviteLink.
var inviteLinkExposableFlowTypes = map[providers.FlowType]bool{
	providers.FlowTypeRegistration: true,
}

// handoffLinks keeps the invitation of a flow that hands off, on the record its handoff step completes.
type handoffLinks interface {
	IssueLink(ctx context.Context, id string, req flowhandoff.IssueRequest) (string, *tidcommon.ServiceError)
	ReissueLink(ctx context.Context, id string) (string, *tidcommon.ServiceError)
	VerifyLinkToken(ctx context.Context, id, token string) *tidcommon.ServiceError
	Complete(ctx context.Context, id, userID string) *tidcommon.ServiceError
	Decline(ctx context.Context, id string) *tidcommon.ServiceError
}

// inviteExecutor generates an invite link for the user to complete registration. In a flow that hands off, or a run
// started from a handoff, the invitation is kept on the handoff's record.
type inviteExecutor struct {
	providers.Executor
	links  handoffLinks
	actors providers.ActorProvider
	logger *log.Logger
}

// newInviteExecutor creates a new instance of the invite executor.
func newInviteExecutor(flowFactory core.FlowFactoryInterface, links handoffLinks) *inviteExecutor {
	defaultInputs := []providers.Input{
		{
			Identifier: userInputInviteToken,
			Type:       "HIDDEN",
			Required:   true,
		},
	}
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "InviteExecutor"))
	base := flowFactory.CreateExecutor(
		ExecutorNameInviteExecutor,
		providers.ExecutorTypeUtility,
		defaultInputs,
		[]providers.Input{},
		&providers.ExecutorMeta{
			SupportedModes: []string{ExecutorModeGenerate, ExecutorModeVerify, ExecutorModeAccept,
				ExecutorModeDecline},
			SupportedProperties: []providers.ExecutorSupportedProperties{
				{Property: propertyKeyInviteBaseURL},
				{Property: propertyKeyExposeInviteLink},
			},
		},
	)
	return &inviteExecutor{
		Executor: base,
		links:    links,
		logger:   logger,
	}
}

// GetExecutionPolicy returns the execution policy for the given mode.
// The verify mode skips challenge token validation because the invite token itself serves as the challenge.
func (e *inviteExecutor) GetExecutionPolicy(mode string) *providers.ExecutionPolicy {
	if mode == ExecutorModeVerify {
		return &providers.ExecutionPolicy{
			SkipChallengeValidation: true,
			AllowSegmentRestart:     true,
		}
	}
	return nil
}

// Execute delegates to the appropriate mode handler based on the executor mode.
func (e *inviteExecutor) Execute(ctx *providers.NodeContext) (*providers.ExecutorResponse, error) {
	switch ctx.ExecutorMode {
	case ExecutorModeGenerate:
		return e.executeGenerate(ctx)
	case ExecutorModeVerify:
		return e.executeVerify(ctx)
	case ExecutorModeAccept:
		return e.executeAccept(ctx)
	case ExecutorModeDecline:
		return e.executeDecline(ctx)
	default:
		return nil, fmt.Errorf("invalid executor mode for InviteExecutor: %s", ctx.ExecutorMode)
	}
}

// executeGenerate generates the invite token and link.
func (e *inviteExecutor) executeGenerate(ctx *providers.NodeContext) (*providers.ExecutorResponse, error) {
	logger := e.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))
	logger.Debug(ctx.Context, "Executing invite executor in generate mode")

	execResp := &providers.ExecutorResponse{
		AdditionalData: make(map[string]string),
		RuntimeData:    make(map[string]string),
		ForwardedData:  make(map[string]interface{}),
	}

	var inviteLink string
	if ctx.HandsOff && e.links != nil {
		// The handoff step after this one records the handoff under the same ID, which makes the link work.
		handoffID := ctx.SharedRuntimeData[common.RuntimeKeyHandoffID]
		if handoffID == "" {
			var err error
			if handoffID, err = utils.GenerateUUIDv7(); err != nil {
				return nil, fmt.Errorf("failed to generate an invitation ID: %w", err)
			}
		}
		token, svcErr := e.issueLink(ctx, handoffID)
		if svcErr != nil {
			if svcErr.Type == tidcommon.ServerErrorType {
				return nil, fmt.Errorf("failed to issue the invitation: %s", svcErr.Code)
			}
			execResp.Status = providers.ExecFailure
			execResp.Error = issueFlowError(svcErr)
			return execResp, nil
		}
		inviteLink = e.generateInviteLink(ctx, url.Values{
			queryParamInvitationID: []string{handoffID}, userInputInviteToken: []string{token}})
		execResp.SharedRuntimeData = map[string]string{common.RuntimeKeyHandoffID: handoffID}
	} else {
		inviteToken, err := e.getOrGenerateToken(ctx)
		if err != nil {
			logger.Debug(ctx.Context, "Failed to get or generate invite token", log.Error(err))
			execResp.Status = providers.ExecFailure
			execResp.Error = &ErrInviteTokenGenerationFailed
			return execResp, nil
		}
		inviteLink = e.generateInviteLink(ctx, url.Values{
			queryParamExecutionID: []string{ctx.ExecutionID}, userInputInviteToken: []string{inviteToken}})
		execResp.RuntimeData[common.RuntimeKeyStoredInviteToken] = inviteToken
	}

	execResp.RuntimeData[common.RuntimeKeyInviteLink] = inviteLink

	execResp.ForwardedData[common.ForwardedDataKeyTemplateData] = map[string]interface{}{
		"inviteLink": inviteLink,
		"appName":    ctx.Application.Name,
	}

	exposeLink, err := e.isExposingInviteLink(ctx)
	if err != nil {
		return nil, err
	}
	if exposeLink {
		execResp.AdditionalData[common.DataInviteLink] = inviteLink
	}

	execResp.Status = providers.ExecComplete
	return execResp, nil
}

// isExposingInviteLink reports whether the step adds the invite link to the flow response. The onboarding admin
// always gets it, for a screen that shows it when no email can be sent. A registration node gets it only when it sets
// exposeInviteLink, and never while a contact is pinned, where opening the link must prove the person got it.
// Elsewhere the link proves control of an account, so it never leaves the flow: an invitation's admin could accept
// for an existing user, so the email step surfaces it only when sending fails.
func (e *inviteExecutor) isExposingInviteLink(ctx *providers.NodeContext) (bool, error) {
	if ctx.FlowType == providers.FlowTypeUserOnboarding {
		return true, nil
	}
	if !inviteLinkExposableFlowTypes[ctx.FlowType] {
		return false, nil
	}
	if expose, _ := ctx.NodeProperties[propertyKeyExposeInviteLink].(bool); !expose {
		return false, nil
	}
	proof, err := pinnedVerificationEvidence(ctx)
	if err != nil {
		return false, err
	}
	return proof == nil, nil
}

// executeVerify validates the user-provided invite token against the handoff record, or against the token the
// execution stored when the flow keeps no record.
func (e *inviteExecutor) executeVerify(ctx *providers.NodeContext) (*providers.ExecutorResponse, error) {
	logger := e.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))
	logger.Debug(ctx.Context, "Executing invite executor in verify mode")

	execResp := &providers.ExecutorResponse{
		AdditionalData: make(map[string]string),
		RuntimeData:    make(map[string]string),
	}

	proof, err := pinnedVerificationEvidence(ctx)
	if err != nil {
		return nil, err
	}

	// If the user has not yet provided the invite token, request it
	if !e.HasRequiredInputs(ctx, execResp) {
		execResp.Status = providers.ExecUserInputRequired
		return execResp, nil
	}

	// User has provided the invite token, validate it against the handoff record or the stored token
	inviteTokenInput := ctx.UserInputs[userInputInviteToken]
	if handoffID, ok := e.handoffRecord(ctx); ok {
		if svcErr := e.links.VerifyLinkToken(ctx.Context, handoffID, inviteTokenInput); svcErr != nil {
			if svcErr.Type == tidcommon.ServerErrorType {
				return nil, fmt.Errorf("failed to verify the invitation: %s", svcErr.Code)
			}
			execResp.Status = providers.ExecFailure
			execResp.Error = &ErrInvalidInviteToken
			return execResp, nil
		}
		return e.completeVerify(ctx, execResp, proof, logger)
	}
	storedToken, hasStoredToken := ctx.RuntimeData[common.RuntimeKeyStoredInviteToken]

	if !hasStoredToken || storedToken == "" {
		logger.Debug(ctx.Context, "No invite token found in runtime data")
		execResp.Status = providers.ExecFailure
		execResp.Error = &ErrInvalidInviteToken
		return execResp, nil
	}

	if inviteTokenInput != storedToken {
		logger.Debug(ctx.Context, "Invite token mismatch",
			log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))
		execResp.Status = providers.ExecFailure
		execResp.Error = &ErrInvalidInviteToken
		return execResp, nil
	}

	return e.completeVerify(ctx, execResp, proof, logger)
}

// completeVerify completes a verified invite, recording the proof the flow pinned if any.
func (e *inviteExecutor) completeVerify(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	proof *verificationEvidence, logger *log.Logger) (*providers.ExecutorResponse, error) {
	if proof != nil {
		proof.Passed = true
		shared, err := sharedVerificationEvidence(*proof)
		if err != nil {
			return nil, err
		}

		execResp.SharedRuntimeData = shared
	}

	logger.Debug(ctx.Context, "Invite token validated successfully")
	execResp.Status = providers.ExecComplete
	return execResp, nil
}

// executeAccept closes the invitation of the handoff the run was started from as accepted by the user earlier
// steps provisioned or identified. A run without a handoff completes without writing anything.
func (e *inviteExecutor) executeAccept(ctx *providers.NodeContext) (*providers.ExecutorResponse, error) {
	return e.closeInvitation(ctx, func(handoffID string) (*tidcommon.ServiceError, error) {
		userID := ctx.RuntimeData[userAttributeUserID]
		if userID == "" {
			return nil, fmt.Errorf("no user to accept the invitation for: accept must follow a step that provisions " +
				"or identifies the user")
		}
		return e.links.Complete(ctx.Context, handoffID, userID), nil
	})
}

// executeDecline closes the invitation of the handoff the run was started from as declined. A run without a
// handoff completes without writing anything.
func (e *inviteExecutor) executeDecline(ctx *providers.NodeContext) (*providers.ExecutorResponse, error) {
	return e.closeInvitation(ctx, func(handoffID string) (*tidcommon.ServiceError, error) {
		return e.links.Decline(ctx.Context, handoffID), nil
	})
}

// closeInvitation closes the invitation of the run's handoff with closeFn.
func (e *inviteExecutor) closeInvitation(ctx *providers.NodeContext,
	closeFn func(handoffID string) (*tidcommon.ServiceError, error)) (*providers.ExecutorResponse, error) {
	execResp := &providers.ExecutorResponse{
		AdditionalData: make(map[string]string),
		RuntimeData:    make(map[string]string),
	}
	handoffID, ok := e.handoffRecord(ctx)
	if !ok {
		execResp.Status = providers.ExecComplete
		return execResp, nil
	}
	svcErr, err := closeFn(handoffID)
	if err != nil {
		return nil, err
	}
	if svcErr != nil {
		if svcErr.Type == tidcommon.ServerErrorType {
			return nil, fmt.Errorf("failed to close the invitation: %s", svcErr.Code)
		}
		execResp.Status = providers.ExecFailure
		execResp.Error = &ErrInvitationNotOpen
		return execResp, nil
	}
	execResp.Status = providers.ExecComplete
	return execResp, nil
}

// handoffRecord returns the ID of the handoff the run recorded or was started from, which is its invitation's.
func (e *inviteExecutor) handoffRecord(ctx *providers.NodeContext) (string, bool) {
	id := ctx.SharedRuntimeData[common.RuntimeKeyHandoffID]
	return id, id != "" && e.links != nil
}

// issueLink returns the link token of the invitation handoffID names. A resend's replay gives the sent invitation a
// new token, which stops the links sent before; any other run writes a new invitation.
func (e *inviteExecutor) issueLink(ctx *providers.NodeContext, handoffID string) (string, *tidcommon.ServiceError) {
	if ctx.SharedRuntimeData[common.RuntimeKeyHandoffReplay] == dataValueTrue {
		return e.links.ReissueLink(ctx.Context, handoffID)
	}
	return e.links.IssueLink(ctx.Context, handoffID, e.issueRequest(ctx))
}

// issueRequest describes the invitation this step sends, from what earlier steps collected.
func (e *inviteExecutor) issueRequest(ctx *providers.NodeContext) flowhandoff.IssueRequest {
	inviter := ctx.RuntimeData[common.RuntimeKeyInviter]
	if inviter == "" {
		inviter = security.GetSubject(ctx.Context)
	}
	attribute, value, channel := e.inviteeContact(ctx)
	// Same unit provisioning uses: the resolved one, else the user type's.
	ouID := ctx.RuntimeData[ouIDKey]
	if ouID == "" {
		ouID = ctx.RuntimeData[defaultOUIDKey]
	}
	req := flowhandoff.IssueRequest{
		OUID:             ouID,
		UserType:         ctx.RuntimeData[categoryTypeKey],
		ContactAttribute: attribute,
		ContactValue:     value,
		Channel:          channel,
		InitiatorType:    e.entityCategory(ctx, inviter),
		InitiatorID:      inviter,
		FlowID:           ctx.FlowID,
		FlowType:         ctx.FlowType,
	}
	return req
}

// setActorProvider gives the step the actor provider it reads the inviter's kind of entity from.
func (e *inviteExecutor) setActorProvider(provider providers.ActorProvider) {
	e.actors = provider
}

// entityCategory returns whether id is a user, an application or an agent, and empty when it is not an entity,
// such as the management API key.
func (e *inviteExecutor) entityCategory(ctx *providers.NodeContext, id string) string {
	if id == "" || e.actors == nil {
		return ""
	}
	entity, svcErr := e.actors.GetActor(security.WithRuntimeContext(ctx.Context), id)
	if svcErr != nil || entity == nil {
		if svcErr != nil && svcErr.Type != tidcommon.ClientErrorType {
			e.logger.Error(ctx.Context, "Failed to read the inviter", log.String("errorCode", svcErr.Code))
		}
		return ""
	}
	return string(entity.Category)
}

// inviteeContact returns the attribute, value and channel the invitation is sent on: the email address or mobile
// number earlier steps collected, email first, and otherwise the one this request submits. The step's EMAIL_INPUT
// and PHONE_INPUT inputs name the attributes, as on the email and SMS steps. A link the flow only shows still
// records the contact collected before it. All are empty when none was collected.
func (e *inviteExecutor) inviteeContact(ctx *providers.NodeContext) (string, string, string) {
	contacts := []struct{ attribute, channel string }{
		{resolveInputIdentifierByType(ctx, providers.InputTypeEmail, userAttributeEmail), flowhandoff.ChannelEmail},
		{resolveInputIdentifierByType(ctx, providers.InputTypePhone, common.AttributeMobileNumber),
			flowhandoff.ChannelSMS},
	}
	for _, source := range []map[string]string{ctx.RuntimeData, ctx.UserInputs} {
		for _, contact := range contacts {
			if value := source[contact.attribute]; value != "" {
				return contact.attribute, value, contact.channel
			}
		}
	}
	return "", "", ""
}

// issueFlowError returns the flow error for an invitation the service refused to send.
func issueFlowError(svcErr *tidcommon.ServiceError) *tidcommon.ServiceError {
	switch svcErr.Code {
	case flowhandoff.ErrorInvitationAlreadyPending.Code:
		return &ErrInvitationAlreadyPending
	case flowhandoff.ErrorInvalidContact.Code:
		return &ErrInvitationContactInvalid
	default:
		return &ErrInvitationNotIssued
	}
}

// getOrGenerateToken retrieves the existing invite token from runtime data or generates a new one.
func (e *inviteExecutor) getOrGenerateToken(ctx *providers.NodeContext) (string, error) {
	if storedToken, exists := ctx.RuntimeData[common.RuntimeKeyStoredInviteToken]; exists && storedToken != "" {
		return storedToken, nil
	}

	return utils.GenerateUUIDv7()
}

// generateInviteLink constructs the invite link from the given query. If the node declares an inviteBaseURL
// property it is used as the base; otherwise the GateClient configuration is the fallback.
func (e *inviteExecutor) generateInviteLink(ctx *providers.NodeContext, queryParams url.Values) string {
	if ctx.EntityID != "" {
		queryParams.Set(oauth2const.AppID, ctx.EntityID)
	}
	if authReqID, ok := ctx.RuntimeData[common.RuntimeKeyAuthorizationRequestID]; ok && authReqID != "" {
		queryParams.Set(oauth2const.RequestParamAuthReqID, authReqID)
	}

	if baseURL, ok := ctx.NodeProperties[propertyKeyInviteBaseURL].(string); ok && baseURL != "" {
		if u, err := url.Parse(baseURL); err == nil {
			q := u.Query()
			for k, vals := range queryParams {
				q[k] = vals
			}
			u.RawQuery = q.Encode()
			return u.String()
		}
	}

	gateConfig := config.GetServerRuntime().Config.GateClient
	gateAppURL := fmt.Sprintf("%s://%s:%d%s",
		gateConfig.Scheme,
		gateConfig.Hostname,
		gateConfig.Port,
		gateConfig.Path)

	return fmt.Sprintf("%s/invite?%s", gateAppURL, queryParams.Encode())
}
