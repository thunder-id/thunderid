// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"errors"
	"fmt"
	"strings"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/thunder-id/thunderid/internal/entityprovider"
	entitytypemodel "github.com/thunder-id/thunderid/internal/entitytype/model"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/notification"
	notifcm "github.com/thunder-id/thunderid/internal/notification/common"
	notificationconfig "github.com/thunder-id/thunderid/internal/notification/config"
	"github.com/thunder-id/thunderid/internal/notificationtemplate"
	"github.com/thunder-id/thunderid/internal/serverconfig"
	"github.com/thunder-id/thunderid/internal/system/log"
	systemutils "github.com/thunder-id/thunderid/internal/system/utils"
)

// emailExecutor sends emails based on the configured email template and runtime context data.
type emailExecutor struct {
	providers.Executor
	logger           *log.Logger
	notifSenderSvc   notification.NotificationSenderServiceInterface
	templateRenderer notificationTemplateRenderer
	entityProvider   entityprovider.EntityProviderInterface
	authnProvider    providers.AuthnProviderManager
	// serverConfig reads the notification section's default email sender.
	serverConfig serverconfig.ServerConfigService
}

// newEmailExecutor creates a new instance of the email executor.
func newEmailExecutor(flowFactory core.FlowFactoryInterface,
	notifSenderSvc notification.NotificationSenderServiceInterface,
	templateRenderer notificationTemplateRenderer,
	entityProvider entityprovider.EntityProviderInterface,
	authnProvider providers.AuthnProviderManager,
	serverConfig serverconfig.ServerConfigService) *emailExecutor {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "EmailExecutor"))
	base := flowFactory.CreateExecutor(
		ExecutorNameEmailExecutor,
		providers.ExecutorTypeUtility,
		[]providers.Input{
			{Identifier: userAttributeEmail, Type: providers.InputTypeEmail, Required: true},
		},
		[]providers.Input{},
		&providers.ExecutorMeta{
			SupportedModes: []string{ExecutorModeSend},
			SupportedProperties: []providers.ExecutorSupportedProperties{
				{Property: propertyKeyEmailTemplate, IsRequired: true},
				// A node without a sender sends through the default email sender.
				{Property: propertyKeyNotificationSenderID},
				{Property: propertyKeyBestEffort},
			},
		},
	)
	return &emailExecutor{
		Executor:         base,
		logger:           logger,
		notifSenderSvc:   notifSenderSvc,
		templateRenderer: templateRenderer,
		entityProvider:   entityProvider,
		authnProvider:    authnProvider,
		serverConfig:     serverConfig,
	}
}

// Execute sends an email using the data from the runtime context.
func (e *emailExecutor) Execute(ctx *providers.NodeContext) (*providers.ExecutorResponse, error) {
	switch ctx.ExecutorMode {
	case ExecutorModeSend:
		return e.executeSend(ctx)
	default:
		return nil, fmt.Errorf("invalid executor mode for EmailExecutor: %s", ctx.ExecutorMode)
	}
}

// executeSend resolves the email template, constructs the email, and sends it.
func (e *emailExecutor) executeSend(ctx *providers.NodeContext) (*providers.ExecutorResponse, error) {
	logger := e.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))
	logger.Debug(ctx.Context, "Executing email executor in send mode")

	execResp := &providers.ExecutorResponse{
		AdditionalData: make(map[string]string),
		RuntimeData:    make(map[string]string),
	}

	if skip, ok := ctx.RuntimeData[common.RuntimeKeySkipDelivery]; ok && skip == dataValueTrue {
		logger.Debug(ctx.Context, "Delivery marked as skipped, completing without sending email")
		execResp.AdditionalData[common.DataEmailSent] = dataValueTrue
		execResp.Status = providers.ExecComplete
		return execResp, nil
	}

	// A best-effort node completes without sending, with emailSent false, rather than fail the flow.
	// The task node never sees a server failure it drops, so it is logged here; client errors are not.
	bestEffort, _ := ctx.NodeProperties[propertyKeyBestEffort].(bool)
	failOrSkip := func(err error) (*providers.ExecutorResponse, error) {
		if !bestEffort {
			return nil, err
		}
		logger.Warn(ctx.Context, "Failed to send best-effort email, continuing without it", log.Error(err))
		return bestEffortResponse(execResp), nil
	}

	if e.notifSenderSvc == nil {
		return failOrSkip(errors.New("notification sender service is not configured"))
	}

	if e.templateRenderer == nil {
		return failOrSkip(errors.New("template renderer is not configured"))
	}

	recipient, err := e.resolveRecipientEmail(ctx, execResp, logger)
	if err != nil {
		return failOrSkip(err)
	}
	if recipient == "" {
		logger.Debug(ctx.Context, "Email recipient not found")
		if bestEffort {
			return bestEffortResponse(execResp), nil
		}
		execResp.Status = providers.ExecFailure
		execResp.Error = &ErrEmailRecipientMissing
		withUndeliveredInviteLink(ctx, execResp)
		return execResp, nil
	}

	var handle string
	if tmplProp, ok := ctx.NodeProperties[propertyKeyEmailTemplate]; ok {
		tmplStr, ok := tmplProp.(string)
		if !ok {
			return failOrSkip(fmt.Errorf("invalid type for %s: expected string, got %T with value %v",
				propertyKeyEmailTemplate, tmplProp, tmplProp))
		}
		if tmplStr == "" {
			return failOrSkip(fmt.Errorf("email template property is empty in node configuration"))
		}
		handle = tmplStr
		logger.Debug(ctx.Context, "EmailExecutor: resolved email template", log.String("handle", handle))
	} else {
		return failOrSkip(fmt.Errorf("missing required property: %s", propertyKeyEmailTemplate))
	}

	// failStep ends a node that could not send with the given flow error, or completes a best-effort one.
	failStep := func(failure *tidcommon.ServiceError) (*providers.ExecutorResponse, error) {
		if bestEffort {
			return bestEffortResponse(execResp), nil
		}
		execResp.AdditionalData[common.DataEmailSent] = dataValueFalse
		execResp.Status = providers.ExecFailure
		execResp.Error = failure
		withUndeliveredInviteLink(ctx, execResp)
		return execResp, nil
	}

	senderID, isDefaultSender, err := e.resolveSenderID(ctx)
	if err != nil {
		return failOrSkip(err)
	}
	if senderID == "" {
		logger.Warn(ctx.Context, "Email not sent: no email provider on the step and no default email sender set")
		return failStep(&ErrEmailProviderNotConfigured)
	}

	templateData := e.resolveTemplateData(ctx)

	// Locale omitted (renderer falls back to system language); flow-injected locale is future work.
	rendered, svcErr := e.templateRenderer.Resolve(ctx.Context, notificationtemplate.ChannelTypeEmail, handle,
		notificationtemplate.RenderInput{
			Data:    templateData,
			ThemeID: ctx.Application.ThemeID,
		})
	if svcErr != nil {
		return failOrSkip(fmt.Errorf("failed to render email template: %s", svcErr.Code))
	}

	delivered, err := withDeliveredRecipient(ctx, recipient)
	if err != nil {
		return failOrSkip(err)
	}

	notifSvcErr := e.notifSenderSvc.SendEmail(ctx.Context, senderID, notifcm.EmailData{
		To:      []string{recipient},
		Subject: rendered.Subject,
		Body:    rendered.Body,
		IsHTML:  true,
	})
	if notifSvcErr != nil {
		// No usable provider, or a provider that could not deliver, fails the step so the flow can take
		// its failure path. A best-effort node that could not deliver logs it, like any server failure.
		var failure *tidcommon.ServiceError
		switch {
		case notifSvcErr.Type == tidcommon.ClientErrorType:
			failure = &ErrEmailProviderNotConfigured
		case notifSvcErr.Code == notification.ErrorMessageDeliveryFailed.Code && !bestEffort:
			failure = &ErrEmailDeliveryFailed
		default:
			return failOrSkip(fmt.Errorf("email send failed: %s", notifSvcErr.Code))
		}
		if isDefaultSender && notifSvcErr.Type == tidcommon.ClientErrorType {
			logger.Warn(ctx.Context, "Email not sent: the default email sender cannot be used",
				log.String("senderID", senderID), log.String("errorCode", notifSvcErr.Code))
		} else {
			logger.Debug(ctx.Context, "Email not sent", log.String("senderID", senderID),
				log.String("reason", failure.Code))
		}
		return failStep(failure)
	}

	logger.Debug(ctx.Context, "Email sent successfully", log.MaskedString("recipient", recipient))

	execResp.SharedRuntimeData = delivered
	execResp.AdditionalData[common.DataEmailSent] = dataValueTrue
	execResp.Status = providers.ExecComplete
	return execResp, nil
}

// withUndeliveredInviteLink hands an invite link the email could not carry to the screen that shows it instead.
// Only user onboarding and invitation flows have that screen, for the administrator who sends the invite. Every
// other flow delivers its link by email alone.
func withUndeliveredInviteLink(ctx *providers.NodeContext, execResp *providers.ExecutorResponse) {
	switch ctx.FlowType {
	case providers.FlowTypeUserOnboarding, providers.FlowTypeInvitation:
		if link := ctx.RuntimeData[common.RuntimeKeyInviteLink]; link != "" {
			execResp.AdditionalData[common.DataInviteLink] = link
		}
	}
}

// bestEffortResponse completes a node that sent nothing, with emailSent set to false.
func bestEffortResponse(execResp *providers.ExecutorResponse) *providers.ExecutorResponse {
	execResp.AdditionalData[common.DataEmailSent] = dataValueFalse
	execResp.Status = providers.ExecComplete
	return execResp
}

// resolveSenderID returns the sender the node names, or the default email sender when it names none,
// and whether it is the default. It returns an empty ID when neither is set.
func (e *emailExecutor) resolveSenderID(ctx *providers.NodeContext) (string, bool, error) {
	if raw, ok := ctx.NodeProperties[propertyKeyNotificationSenderID]; ok {
		senderID, ok := raw.(string)
		if !ok {
			return "", false, fmt.Errorf("invalid type for %s: expected string, got %T with value %v",
				propertyKeyNotificationSenderID, raw, raw)
		}
		if senderID = strings.TrimSpace(senderID); senderID != "" {
			return senderID, false, nil
		}
	}
	senderID, err := e.defaultSenderID(ctx)
	return senderID, senderID != "", err
}

// defaultSenderID reads the default email sender from the notification section, or "" when none is set.
func (e *emailExecutor) defaultSenderID(ctx *providers.NodeContext) (string, error) {
	if e.serverConfig == nil {
		return "", nil
	}
	value, svcErr := e.serverConfig.GetMergedConfig(ctx.Context, string(serverconfig.ConfigNameNotification))
	if svcErr != nil {
		return "", fmt.Errorf("failed to read the default email sender: %s", svcErr.Code)
	}
	section, ok := value.(notificationconfig.NotificationSectionConfig)
	if !ok {
		return "", nil
	}
	return strings.TrimSpace(section.DefaultEmailSenderID), nil
}

// resolveRecipientEmail resolves the address the email is sent to.
func (e *emailExecutor) resolveRecipientEmail(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	logger *log.Logger) (string, error) {
	emailAttr := resolveInputIdentifierByType(ctx, providers.InputTypeEmail, userAttributeEmail)

	if recipientEmail, known, err := resolveKnownRecipient(ctx, execResp, e.authnProvider, e.entityProvider,
		entitytypemodel.TypeEmail, emailAttr, logger); known || err != nil {
		return recipientEmail, err
	}

	if recipientEmail, ok := ctx.ForwardedData[emailAttr].(string); ok && recipientEmail != "" {
		return recipientEmail, nil
	}

	if recipientEmail, ok := ctx.RuntimeData[emailAttr]; ok && recipientEmail != "" {
		return recipientEmail, nil
	}

	if recipientEmail, ok := ctx.UserInputs[emailAttr]; ok && recipientEmail != "" {
		return recipientEmail, nil
	}

	// External claims are only a fallback and must never take priority over runtime data or user inputs.
	if recipientEmail, ok := core.GetExternalClaim(ctx.RuntimeData, emailAttr); ok && recipientEmail != "" {
		return recipientEmail, nil
	}

	return "", nil
}

// resolveTemplateData extracts template data from RuntimeData, Context, and ForwardedData.
func (e *emailExecutor) resolveTemplateData(ctx *providers.NodeContext) map[string]string {
	templateData := map[string]string{}

	// Claims are added first so runtime data overrides them. External claims must never take
	// priority over runtime data, but an empty runtime value does not hide a claim.
	if extIdentity := core.GetExternalIdentity(ctx.RuntimeData); extIdentity != nil {
		for k, v := range extIdentity.Claims {
			templateData[k] = systemutils.ConvertInterfaceValueToString(v)
		}
	}
	for k, v := range ctx.RuntimeData {
		if k == common.RuntimeKeyExternalIdentity {
			continue
		}
		if _, claimed := templateData[k]; claimed && v == "" {
			continue
		}
		templateData[k] = v
	}

	if ctx.Application.Name != "" {
		templateData["appName"] = ctx.Application.Name
	}
	if ctx.ForwardedData != nil {
		if forwardedTemplateData, ok := ctx.ForwardedData[common.ForwardedDataKeyTemplateData]; ok {
			switch data := forwardedTemplateData.(type) {
			case map[string]interface{}:
				for k, v := range data {
					templateData[k] = fmt.Sprintf("%v", v)
				}
			case map[string]string:
				for k, v := range data {
					templateData[k] = v
				}
			default:
				e.logger.Debug(ctx.Context, "Forwarded template data is of unknown type",
					log.String("type", fmt.Sprintf("%T", forwardedTemplateData)))
			}
		}
	}

	return templateData
}
