// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package interceptor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// captchaInterceptor validates a captcha token submitted with a node's user inputs on PRE_NODE,
// delegating verification to a CaptchaServiceInterface.
type captchaInterceptor struct {
	core.InterceptorInterface
	captchaService providers.CaptchaValidationProvider
	logger         *log.Logger
}

var (
	_ core.InterceptorInterface           = (*captchaInterceptor)(nil)
	_ core.PromptDataInterceptorInterface = (*captchaInterceptor)(nil)
)

// captchaInterceptorInputs declares the inputs consumed by the captcha interceptor. The captcha
// token is one-time-use: the captcha provider invalidates it on first verification, so the engine
// clears it from the flow context once it has been consumed.
var captchaInterceptorInputs = []providers.Input{
	{
		Identifier: captchaTokenFieldKey,
		Type:       providers.InputTypeHidden,
		OneTimeUse: true,
	},
}

// newCaptchaInterceptor creates a new captcha interceptor.
func newCaptchaInterceptor(flowFactory core.FlowFactoryInterface,
	captchaService providers.CaptchaValidationProvider) *captchaInterceptor {
	base := flowFactory.CreateInterceptor(CaptchaInterceptor, false, BasePriorityConfigurable)

	return &captchaInterceptor{
		InterceptorInterface: base,
		captchaService:       captchaService,
		logger:               log.GetLogger().With(log.String(log.LoggerKeyComponentName, CaptchaInterceptor)),
	}
}

// GetInputs returns the inputs declared by the captcha interceptor.
func (c *captchaInterceptor) GetInputs() []providers.Input {
	return captchaInterceptorInputs
}

// Execute delegates to the appropriate handler based on the interceptor mode.
func (c *captchaInterceptor) Execute(ctx *core.InterceptorContext) (*common.InterceptorResponse, error) {
	switch ctx.Mode {
	case providers.InterceptorModePreNode:
		return c.validateCaptchaToken(ctx)
	default:
		return &common.InterceptorResponse{
			Status: common.InterceptorStatusFailure,
		}, nil
	}
}

// validateCaptchaToken validates the captcha token carried in the node's user inputs against the
// connection the interceptor's declaration names and the action of the flow's type. A token that passed
// earlier in the request against the same connection and action covers the node, since a token is verified
// only once. An invalid token fails with a client error; an unusable declaration, or an operational
// verification failure, is surfaced as an execution error so the engine rejects the request with a server error.
func (c *captchaInterceptor) validateCaptchaToken(ctx *core.InterceptorContext) (*common.InterceptorResponse, error) {
	props, err := parseCaptchaDeclaration(ctx.Properties)
	if err != nil {
		return nil, err
	}
	action := captchaAction(ctx.FlowType)
	verified := props.ConnectionID + " " + action
	if ctx.RequestData[captchaVerifiedKey] == verified {
		return &common.InterceptorResponse{Status: common.InterceptorStatusComplete}, nil
	}
	token, _ := ctx.ConsumeInput(captchaTokenFieldKey)
	if token == "" {
		return &common.InterceptorResponse{
			Status: common.InterceptorStatusFailure,
			Error:  &ErrorCaptchaInvalid,
		}, nil
	}
	result, svcErr := c.captchaService.Verify(ctx.Context, providers.CaptchaVerificationRequest{
		ConnectionID:   props.ConnectionID,
		Token:          token,
		ExpectedAction: action,
	})
	if svcErr != nil {
		return nil, fmt.Errorf("captcha verification failed: %s", svcErr.Code)
	}
	if result == nil || !result.Success {
		c.logger.Debug(ctx.Context, "Captcha token verification returned a negative verdict",
			log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))
		return &common.InterceptorResponse{
			Status: common.InterceptorStatusFailure,
			Error:  &ErrorCaptchaInvalid,
		}, nil
	}
	if ctx.RequestData != nil {
		ctx.RequestData[captchaVerifiedKey] = verified
	}

	return &common.InterceptorResponse{
		Status: common.InterceptorStatusComplete,
	}, nil
}

// GetPromptData gives the client the captcha challenge for the token the declaration with the given properties
// checks in a flow of the given type, as JSON under the captcha key. A declaration that ParseCaptchaProperties
// refuses, or a connection that cannot be read, is an error.
func (c *captchaInterceptor) GetPromptData(ctx context.Context, flowType providers.FlowType,
	properties map[string]interface{}) (map[string]string, error) {
	props, err := parseCaptchaDeclaration(properties)
	if err != nil {
		return nil, err
	}
	challenge, svcErr := c.captchaService.GetChallenge(ctx, props.ConnectionID)
	if svcErr != nil {
		return nil, fmt.Errorf("failed to describe the captcha challenge: %s", svcErr.Code)
	}
	if challenge == nil {
		return nil, errors.New("the captcha provider returned no challenge")
	}
	encoded, err := json.Marshal(captchaPromptData{
		Provider:  challenge.Provider,
		KeyType:   challenge.KeyType,
		SiteKey:   challenge.SiteKey,
		Action:    captchaAction(flowType),
		ScriptURL: challenge.ScriptURL,
	})
	if err != nil {
		return nil, err
	}
	return map[string]string{captchaPromptDataKey: string(encoded)}, nil
}

// captchaAction returns the action a captcha token is issued for in a flow of the given type: login, signup, or
// recovery for those flows, and the flow type in lowercase for the others.
func captchaAction(flowType providers.FlowType) string {
	switch flowType {
	case providers.FlowTypeAuthentication:
		return "login"
	case providers.FlowTypeRegistration:
		return "signup"
	case providers.FlowTypeRecovery:
		return "recovery"
	default:
		return strings.ToLower(string(flowType))
	}
}

// CaptchaProperties holds what a captcha interceptor declaration names.
type CaptchaProperties struct {
	// ConnectionID is the captcha connection that verifies the token.
	ConnectionID string
}

// ParseCaptchaProperties reads a captcha interceptor declaration's properties and returns the name of the first
// property whose value cannot be used, or "" when all can. Flow save and the interceptor both apply it, so they
// share one rule.
func ParseCaptchaProperties(properties map[string]interface{}) (CaptchaProperties, string) {
	var props CaptchaProperties
	if props.ConnectionID, _ = properties[PropertyKeyConnectionID].(string); props.ConnectionID == "" {
		return props, PropertyKeyConnectionID
	}
	if trigger, present := properties[PropertyKeyTrigger]; present && trigger != CaptchaTriggerAlways {
		return props, PropertyKeyTrigger
	}
	return props, ""
}

// parseCaptchaDeclaration returns what a captcha interceptor declaration names, or an error that names the
// property that cannot be used.
func parseCaptchaDeclaration(properties map[string]interface{}) (CaptchaProperties, error) {
	props, invalid := ParseCaptchaProperties(properties)
	if invalid != "" {
		return props, fmt.Errorf("captcha interceptor declaration has an unusable %s property", invalid)
	}
	return props, nil
}

// captchaPromptData is the challenge a client reads from a prompt step to get a token for the submit.
type captchaPromptData struct {
	Provider  string `json:"provider"`
	KeyType   string `json:"keyType"`
	SiteKey   string `json:"siteKey"`
	Action    string `json:"action"`
	ScriptURL string `json:"scriptUrl"`
}
