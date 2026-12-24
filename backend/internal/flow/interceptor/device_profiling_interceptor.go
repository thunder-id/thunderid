// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package interceptor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/thunder-id/thunderid/internal/connection/httpconnection"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/system/log"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// deviceProfilingAdditionalDataKey carries the profiling script details to the client.
const deviceProfilingAdditionalDataKey = "riskSignal"

// deviceSessionIDPattern is the form a session ID sent by a client must have.
var deviceSessionIDPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)

// deviceProfilingInterceptorInputs declares the hidden input a client sends its vendor-created session ID in,
// along with the prompt's own submission. It is cleared once consumed.
var deviceProfilingInterceptorInputs = []providers.Input{
	{
		Identifier: deviceSessionIDFieldKey,
		Type:       providers.InputTypeHidden,
		OneTimeUse: true,
	},
}

// riskSignalInstruction tells the client which profiling script to load and how long to wait for it. The URL
// already carries the session ID.
type riskSignalInstruction struct {
	URL       string `json:"url"`
	TimeoutMS int64  `json:"timeoutMs"`
}

// deviceProfilingInterceptor obtains the session ID that joins a vendor's device profile to a later risk
// assessment, on PRE_NODE of the prompts it applies to. It puts the session ID in runtime data, replacing any earlier
// one, so an extension step can send it to a risk service. It never calls the vendor or runs the script.
type deviceProfilingInterceptor struct {
	core.InterceptorInterface
	connectionProvider httpconnection.HTTPConnectionProvider
	logger             *log.Logger
}

var _ core.InterceptorInterface = (*deviceProfilingInterceptor)(nil)

// newDeviceProfilingInterceptor creates a new device profiling interceptor.
func newDeviceProfilingInterceptor(flowFactory core.FlowFactoryInterface,
	connectionProvider httpconnection.HTTPConnectionProvider) *deviceProfilingInterceptor {
	base := flowFactory.CreateInterceptor(DeviceProfilingInterceptor, false, BasePriorityConfigurable)

	return &deviceProfilingInterceptor{
		InterceptorInterface: base,
		connectionProvider:   connectionProvider,
		logger:               log.GetLogger().With(log.String(log.LoggerKeyComponentName, DeviceProfilingInterceptor)),
	}
}

// GetInputs returns the inputs declared by the device profiling interceptor.
func (d *deviceProfilingInterceptor) GetInputs() []providers.Input {
	return deviceProfilingInterceptorInputs
}

// Execute obtains the session ID from the configured source. It runs on PRE_NODE only.
func (d *deviceProfilingInterceptor) Execute(ctx *core.InterceptorContext) (*common.InterceptorResponse, error) {
	if ctx.Mode != providers.InterceptorModePreNode {
		return nil, fmt.Errorf("device profiling interceptor runs on %s only, not %s",
			providers.InterceptorModePreNode, ctx.Mode)
	}
	props, invalidProperty := ParseDeviceProfilingProperties(ctx.Properties)
	if invalidProperty != "" {
		return nil, fmt.Errorf("device profiling interceptor property %s has an unusable value", invalidProperty)
	}
	if props.SessionIDSource == DeviceProfilingSessionIDSourceClient {
		return d.acceptClientSessionID(ctx), nil
	}
	return d.issueServerSessionID(ctx, props)
}

// issueServerSessionID generates a new session ID on every execution and returns the profiling script details with
// it.
func (d *deviceProfilingInterceptor) issueServerSessionID(ctx *core.InterceptorContext,
	props DeviceProfilingProperties) (*common.InterceptorResponse, error) {
	scriptURL, timeout, err := d.profilingScript(ctx.Context, props.ConnectionID)
	if err != nil {
		return nil, err
	}
	sessionID := strings.ReplaceAll(sysutils.GenerateUUID(), "-", "")
	d.logger.Debug(ctx.Context, "Issued a device profiling session ID",
		log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))
	instruction, err := json.Marshal(riskSignalInstruction{
		URL:       withQueryParam(scriptURL, props.SessionIDParam, sessionID),
		TimeoutMS: timeout.Milliseconds(),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to encode the risk signal instruction: %w", err)
	}
	return &common.InterceptorResponse{
		Status:         common.InterceptorStatusComplete,
		EngineOutputs:  map[string]string{deviceProfilingSessionIDKey(ctx.CurrentNodeID): sessionID},
		AdditionalData: map[string]string{deviceProfilingAdditionalDataKey: string(instruction)},
	}, nil
}

// acceptClientSessionID puts the session ID the client sends in the hidden input in runtime data, replacing any
// earlier one. A request without one passes through, since the screen is rendered before the client sends it.
func (d *deviceProfilingInterceptor) acceptClientSessionID(ctx *core.InterceptorContext) *common.InterceptorResponse {
	sessionID, sent := ctx.ConsumeInput(deviceSessionIDFieldKey)
	if !sent || sessionID == "" {
		return &common.InterceptorResponse{Status: common.InterceptorStatusComplete}
	}
	if !deviceSessionIDPattern.MatchString(sessionID) {
		return &common.InterceptorResponse{
			Status: common.InterceptorStatusFailure,
			Error:  &ErrorDeviceSessionIDInvalid,
		}
	}
	d.logger.Debug(ctx.Context, "Accepted a device profiling session ID from the client",
		log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))
	return &common.InterceptorResponse{
		Status:        common.InterceptorStatusComplete,
		EngineOutputs: map[string]string{deviceProfilingSessionIDKey(ctx.CurrentNodeID): sessionID},
	}
}

// profilingScript returns the profiling script URL and timeout from the connection, resolved on every execution so
// that a changed connection takes effect without editing the flow. The URL is sent to the client, so a connection
// that adds headers or credentials, or whose URL is not https, is refused: the connection can change after the flow
// is saved.
func (d *deviceProfilingInterceptor) profilingScript(ctx context.Context, connectionID string) (*url.URL,
	time.Duration, error) {
	if d.connectionProvider == nil {
		return nil, 0, errors.New("device profiling interceptor runs without an HTTP connection provider")
	}
	connection, svcErr := d.connectionProvider.GetResolvedConnection(ctx, connectionID)
	if svcErr != nil {
		if svcErr.Code == httpconnection.ErrorNotFound.Code {
			return nil, 0, fmt.Errorf("device profiling HTTP connection %s does not exist", connectionID)
		}
		return nil, 0, fmt.Errorf("failed to resolve the device profiling HTTP connection %s: %s", connectionID,
			svcErr.Code)
	}
	if len(connection.Headers) > 0 {
		return nil, 0, fmt.Errorf("device profiling HTTP connection %s sends headers or credentials", connectionID)
	}
	if !common.IsDeviceProfilingScriptURLAllowed(connection.URL) {
		return nil, 0, fmt.Errorf("device profiling HTTP connection %s does not use https", connectionID)
	}
	parsed, err := url.Parse(connection.URL)
	if err != nil {
		return nil, 0, fmt.Errorf("device profiling HTTP connection %s has an invalid URL: %w", connectionID, err)
	}
	return parsed, connection.Timeout, nil
}

// withQueryParam returns scriptURL with the query parameter key set to value, keeping its other parameters.
func withQueryParam(scriptURL *url.URL, key, value string) string {
	withParam := *scriptURL
	query := withParam.Query()
	query.Set(key, value)
	withParam.RawQuery = query.Encode()
	return withParam.String()
}

// DeviceProfilingProperties is the device profiling interceptor's configuration, read from its properties.
type DeviceProfilingProperties struct {
	SessionIDSource DeviceProfilingSessionIDSource
	SessionIDParam  string
	ConnectionID    string
}

// ParseDeviceProfilingProperties reads the device profiling interceptor's properties and returns the name of the
// first property whose value cannot be used, or "" when all can. The parameter name and connection are needed only
// for the server source, which sends the script URL to the client. Flow save and the interceptor both apply it, so
// they share one rule.
func ParseDeviceProfilingProperties(properties map[string]interface{}) (DeviceProfilingProperties, string) {
	var props DeviceProfilingProperties
	source, _ := properties[DeviceProfilingPropertySessionIDSource].(string)
	props.SessionIDSource = DeviceProfilingSessionIDSource(strings.TrimSpace(source))
	switch props.SessionIDSource {
	case DeviceProfilingSessionIDSourceClient:
		return props, ""
	case DeviceProfilingSessionIDSourceServer:
	default:
		return props, DeviceProfilingPropertySessionIDSource
	}
	param, _ := properties[DeviceProfilingPropertySessionIDParam].(string)
	if props.SessionIDParam = strings.TrimSpace(param); !deviceProfilingSessionIDParamPattern.MatchString(
		props.SessionIDParam) {
		return props, DeviceProfilingPropertySessionIDParam
	}
	connectionID, _ := properties[DeviceProfilingPropertyConnectionID].(string)
	if props.ConnectionID = strings.TrimSpace(connectionID); props.ConnectionID == "" {
		return props, DeviceProfilingPropertyConnectionID
	}
	return props, ""
}
