// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package interceptor

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/connection/httpconnection"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/connection/httpconnectionmock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/coremock"
)

const (
	testProfilingConnectionID = "conn-profiling"
	testProfilingNodeID       = "prompt_credentials"
	testProfilingScriptURL    = "https://profiling.vendor.example/profile.js?account_id=abc123"
)

type DeviceProfilingInterceptorTestSuite struct {
	suite.Suite
	connections *httpconnectionmock.HTTPConnectionServiceInterfaceMock
	interceptor *deviceProfilingInterceptor
}

func TestDeviceProfilingInterceptorSuite(t *testing.T) {
	suite.Run(t, new(DeviceProfilingInterceptorTestSuite))
}

func (s *DeviceProfilingInterceptorTestSuite) SetupTest() {
	s.connections = httpconnectionmock.NewHTTPConnectionServiceInterfaceMock(s.T())
	factory := coremock.NewFlowFactoryInterfaceMock(s.T())
	base := coremock.NewInterceptorInterfaceMock(s.T())
	base.On("GetName").Return(DeviceProfilingInterceptor).Maybe()
	factory.On("CreateInterceptor", DeviceProfilingInterceptor, false, BasePriorityConfigurable).Return(base)
	s.interceptor = newDeviceProfilingInterceptor(factory, s.connections)
}

// context returns the PRE_NODE context of the interceptor with the given source and inputs.
func (s *DeviceProfilingInterceptorTestSuite) context(source DeviceProfilingSessionIDSource,
	inputs map[string]string) *core.InterceptorContext {
	return &core.InterceptorContext{
		Context:       context.Background(),
		ExecutionID:   "exec-1",
		Mode:          providers.InterceptorModePreNode,
		CurrentNodeID: testProfilingNodeID,
		Properties: map[string]interface{}{
			DeviceProfilingPropertySessionIDSource: string(source),
			DeviceProfilingPropertySessionIDParam:  "session_id",
			DeviceProfilingPropertyConnectionID:    testProfilingConnectionID,
		},
		UserInputs: inputs,
		SharedData: map[string]string{},
	}
}

// resolveTo makes the profiling connection resolve to url with headers.
func (s *DeviceProfilingInterceptorTestSuite) resolveTo(url string, headers http.Header) {
	s.connections.EXPECT().GetResolvedConnection(mock.Anything, testProfilingConnectionID).
		Return(&httpconnection.ResolvedHTTPConnection{URL: url, Timeout: 2500 * time.Millisecond, Headers: headers},
			nil)
}

// instruction decodes the riskSignal entry of a response.
func (s *DeviceProfilingInterceptorTestSuite) instruction(resp *common.InterceptorResponse) riskSignalInstruction {
	var instruction riskSignalInstruction
	s.Require().NoError(json.Unmarshal([]byte(resp.AdditionalData[deviceProfilingAdditionalDataKey]),
		&instruction))
	return instruction
}

func (s *DeviceProfilingInterceptorTestSuite) TestGetInputs_DeclaresTheHiddenOneTimeSessionIDInput() {
	s.Equal([]providers.Input{
		{Identifier: deviceSessionIDFieldKey, Type: providers.InputTypeHidden, OneTimeUse: true},
	}, s.interceptor.GetInputs())
}

func (s *DeviceProfilingInterceptorTestSuite) TestServerSource_IssuesSessionIDAndScript() {
	s.resolveTo(testProfilingScriptURL, http.Header{})
	ctx := s.context(DeviceProfilingSessionIDSourceServer, map[string]string{})

	resp, err := s.interceptor.Execute(ctx)

	s.Require().NoError(err)
	s.Equal(common.InterceptorStatusComplete, resp.Status)
	sessionID := resp.EngineOutputs[deviceProfilingSessionIDKey(testProfilingNodeID)]
	s.Regexp(`^[0-9a-f]{32}$`, sessionID)
	s.Empty(ctx.SharedData)
	s.Equal(riskSignalInstruction{
		URL:       "https://profiling.vendor.example/profile.js?account_id=abc123&session_id=" + sessionID,
		TimeoutMS: 2500,
	}, s.instruction(resp))
}

func (s *DeviceProfilingInterceptorTestSuite) TestServerSource_IssuesANewSessionIDOnEveryExecution() {
	s.connections.EXPECT().GetResolvedConnection(mock.Anything, testProfilingConnectionID).
		Return(&httpconnection.ResolvedHTTPConnection{URL: testProfilingScriptURL}, nil).Times(2)
	key := deviceProfilingSessionIDKey(testProfilingNodeID)

	first, err := s.interceptor.Execute(s.context(DeviceProfilingSessionIDSourceServer, map[string]string{}))
	s.Require().NoError(err)
	second, err := s.interceptor.Execute(s.context(DeviceProfilingSessionIDSourceServer, map[string]string{}))
	s.Require().NoError(err)

	s.NotEqual(first.EngineOutputs[key], second.EngineOutputs[key])
}

func (s *DeviceProfilingInterceptorTestSuite) TestServerSource_ReplacesASessionIDParameterInTheConnectionURL() {
	s.resolveTo("https://profiling.vendor.example/profile.js?session_id=stale&account_id=abc123", nil)
	ctx := s.context(DeviceProfilingSessionIDSourceServer, map[string]string{})

	resp, err := s.interceptor.Execute(ctx)

	s.Require().NoError(err)
	s.Equal("https://profiling.vendor.example/profile.js?account_id=abc123&session_id="+
		resp.EngineOutputs[deviceProfilingSessionIDKey(testProfilingNodeID)], s.instruction(resp).URL)
}

func (s *DeviceProfilingInterceptorTestSuite) TestServerSource_RefusesAConnectionThatIsNotPublic() {
	cases := []struct {
		name    string
		url     string
		headers http.Header
	}{
		{"headers", testProfilingScriptURL, http.Header{"Authorization": {"Bearer secret"}}},
		{"plain http to a remote host", "http://profiling.vendor.example/profile.js", nil},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.resolveTo(tc.url, tc.headers)

			resp, err := s.interceptor.Execute(s.context(DeviceProfilingSessionIDSourceServer, nil))

			s.Error(err)
			s.Nil(resp)
		})
	}
}

func (s *DeviceProfilingInterceptorTestSuite) TestServerSource_ConnectionErrors() {
	cases := map[string]*tidcommon.ServiceError{
		"not found":    &httpconnection.ErrorNotFound,
		"server error": &tidcommon.InternalServerError,
	}
	for name, svcErr := range cases {
		s.Run(name, func() {
			s.SetupTest()
			s.connections.EXPECT().GetResolvedConnection(mock.Anything, testProfilingConnectionID).
				Return(nil, svcErr)

			resp, err := s.interceptor.Execute(s.context(DeviceProfilingSessionIDSourceServer, nil))

			s.Error(err)
			s.Nil(resp)
		})
	}
}

func (s *DeviceProfilingInterceptorTestSuite) TestServerSource_WithoutConnectionProvider() {
	s.interceptor.connectionProvider = nil

	resp, err := s.interceptor.Execute(s.context(DeviceProfilingSessionIDSourceServer, nil))

	s.Error(err)
	s.Nil(resp)
}

func (s *DeviceProfilingInterceptorTestSuite) TestExecute_RefusesOtherModesAndUnusableProperties() {
	otherMode := s.context(DeviceProfilingSessionIDSourceServer, nil)
	otherMode.Mode = providers.InterceptorModePreRequest
	badProperty := s.context("browser", nil)

	for name, ctx := range map[string]*core.InterceptorContext{"other mode": otherMode, "bad property": badProperty} {
		s.Run(name, func() {
			resp, err := s.interceptor.Execute(ctx)

			s.Error(err)
			s.Nil(resp)
		})
	}
}

func (s *DeviceProfilingInterceptorTestSuite) TestClientSource_PassesThroughWithoutASessionID() {
	ctx := s.context(DeviceProfilingSessionIDSourceClient, map[string]string{})

	resp, err := s.interceptor.Execute(ctx)

	s.Require().NoError(err)
	s.Equal(common.InterceptorStatusComplete, resp.Status)
	s.Empty(resp.EngineOutputs)
	s.Empty(resp.AdditionalData)
	s.Empty(ctx.SharedData)
}

func (s *DeviceProfilingInterceptorTestSuite) TestClientSource_AcceptsTheSessionID() {
	ctx := s.context(DeviceProfilingSessionIDSourceClient,
		map[string]string{deviceSessionIDFieldKey: "sdk-session.01:ab"})

	resp, err := s.interceptor.Execute(ctx)

	s.Require().NoError(err)
	s.Equal(common.InterceptorStatusComplete, resp.Status)
	s.Equal("sdk-session.01:ab", resp.EngineOutputs[deviceProfilingSessionIDKey(testProfilingNodeID)])
	s.Empty(ctx.SharedData)
	s.Equal([]string{deviceSessionIDFieldKey}, ctx.GetConsumedInputs())
	s.Empty(resp.AdditionalData)
}

func (s *DeviceProfilingInterceptorTestSuite) TestClientSource_RefusesAMalformedSessionID() {
	for name, sessionID := range map[string]string{
		"disallowed characters": "id with spaces",
		"too long":              strings.Repeat("a", 129),
	} {
		s.Run(name, func() {
			ctx := s.context(DeviceProfilingSessionIDSourceClient,
				map[string]string{deviceSessionIDFieldKey: sessionID})

			resp, err := s.interceptor.Execute(ctx)

			s.Require().NoError(err)
			s.Equal(common.InterceptorStatusFailure, resp.Status)
			s.Equal(&ErrorDeviceSessionIDInvalid, resp.Error)
			s.Empty(ctx.SharedData)
		})
	}
}

func (s *DeviceProfilingInterceptorTestSuite) TestParseDeviceProfilingProperties_ServerSource() {
	props, invalid := ParseDeviceProfilingProperties(map[string]interface{}{
		DeviceProfilingPropertySessionIDSource: " server ",
		DeviceProfilingPropertySessionIDParam:  " session_id ",
		DeviceProfilingPropertyConnectionID:    " conn-1 ",
	})

	s.Empty(invalid)
	s.Equal(DeviceProfilingProperties{
		SessionIDSource: DeviceProfilingSessionIDSourceServer,
		SessionIDParam:  "session_id",
		ConnectionID:    "conn-1",
	}, props)
}

func (s *DeviceProfilingInterceptorTestSuite) TestParseDeviceProfilingProperties_ClientSourceNeedsNothingElse() {
	props, invalid := ParseDeviceProfilingProperties(map[string]interface{}{
		DeviceProfilingPropertySessionIDSource: "client",
	})

	s.Empty(invalid)
	s.Equal(DeviceProfilingSessionIDSourceClient, props.SessionIDSource)
}

func (s *DeviceProfilingInterceptorTestSuite) TestParseDeviceProfilingProperties_UnusableValues() {
	cases := []struct {
		name     string
		property string
		value    interface{}
	}{
		{"missing source", DeviceProfilingPropertySessionIDSource, nil},
		{"source in another case", DeviceProfilingPropertySessionIDSource, "SERVER"},
		{"missing parameter name", DeviceProfilingPropertySessionIDParam, nil},
		{"parameter name with a slash", DeviceProfilingPropertySessionIDParam, "a/b"},
		{"parameter name with a query separator", DeviceProfilingPropertySessionIDParam, "a&b=c"},
		{"blank connection", DeviceProfilingPropertyConnectionID, "  "},
		{"non-string connection", DeviceProfilingPropertyConnectionID, 1},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			properties := map[string]interface{}{
				DeviceProfilingPropertySessionIDSource: "server",
				DeviceProfilingPropertySessionIDParam:  "session_id",
				DeviceProfilingPropertyConnectionID:    "conn-1",
			}
			properties[tc.property] = tc.value

			_, invalid := ParseDeviceProfilingProperties(properties)

			s.Equal(tc.property, invalid)
		})
	}
}
