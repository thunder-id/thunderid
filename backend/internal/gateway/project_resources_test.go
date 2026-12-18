// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/projectscope"
	"github.com/thunder-id/thunderid/internal/system/security"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

type ProjectResourcesTestSuite struct {
	suite.Suite
	client *defaultGatewayClientInterfaceMock
}

func TestProjectResourcesTestSuite(t *testing.T) {
	suite.Run(t, new(ProjectResourcesTestSuite))
}

func (s *ProjectResourcesTestSuite) SetupTest() {
	s.client = newDefaultGatewayClientInterfaceMock(s.T())
}

// runtime reaches the default gateway among gateways through the suite's client.
func (s *ProjectResourcesTestSuite) runtime(gateways ...Gateway) DefaultGatewayInterface {
	return newDefaultGatewayRuntime(&fakeStore{gateways: gateways}, s.client)
}

// countAnswers makes the default gateway's list at path answer with count, as the operator.
func (s *ProjectResourcesTestSuite) countAnswers(path string, count int) {
	isDefault := mock.MatchedBy(func(gw *Gateway) bool { return gw.ID == defaultGateway().ID })
	s.client.EXPECT().CountAs(mock.Anything, isDefault, "operator-token", path).Return(count, nil).Once()
}

func (s *ProjectResourcesTestSuite) TestEveryTypeAProjectManagesIsListedOnTheDefaultGateway() {
	for _, resourceType := range projectscope.ManagedTypes() {
		s.NotEmpty(projectResourceLists[resourceType], string(resourceType))
	}
}

func (s *ProjectResourcesTestSuite) TestProjectHasResourcesListsTheProjectsResourcesAsTheOperator() {
	s.countAnswers("/applications?projectId=proj-1&limit=1", 1)

	has, svcErr := s.runtime(Gateway{ID: "gw-other"}, defaultGateway()).ProjectHasResources(operatorContext(),
		"proj-1", []security.ResourceType{security.ResourceTypeApplication})

	s.Require().Nil(svcErr)
	s.True(has)
}

func (s *ProjectResourcesTestSuite) TestProjectHasResourcesEscapesTheProjectID() {
	s.countAnswers("/roles?projectId=proj+1%261&limit=1", 0)

	has, svcErr := s.runtime(defaultGateway()).ProjectHasResources(operatorContext(), "proj 1&1",
		[]security.ResourceType{security.ResourceTypeRole})

	s.Require().Nil(svcErr)
	s.False(has)
}

func (s *ProjectResourcesTestSuite) TestProjectHasResourcesReadsEveryListOfTheType() {
	s.Run("a resource in the last list", func() {
		s.SetupTest()
		s.countAnswers("/design/themes?projectId=proj-1&limit=1", 0)
		s.countAnswers("/design/layouts?projectId=proj-1&limit=1", 2)

		has, svcErr := s.runtime(defaultGateway()).ProjectHasResources(operatorContext(), "proj-1",
			[]security.ResourceType{security.ResourceTypeDesign})

		s.Require().Nil(svcErr)
		s.True(has)
	})
	s.Run("no resource in any list", func() {
		s.SetupTest()
		s.countAnswers("/notification-templates/email/templates?projectId=proj-1&limit=1", 0)
		s.countAnswers("/notification-templates/sms/templates?projectId=proj-1&limit=1", 0)

		has, svcErr := s.runtime(defaultGateway()).ProjectHasResources(operatorContext(), "proj-1",
			[]security.ResourceType{security.ResourceTypeNotificationTemplate})

		s.Require().Nil(svcErr)
		s.False(has)
	})
	s.Run("a resource in the first list stops the reading", func() {
		s.SetupTest()
		s.countAnswers("/openid4vci/credential-configurations?projectId=proj-1&limit=1", 1)

		has, svcErr := s.runtime(defaultGateway()).ProjectHasResources(operatorContext(), "proj-1",
			[]security.ResourceType{security.ResourceTypeVerifiableCredential})

		s.Require().Nil(svcErr)
		s.True(has)
		s.client.AssertNumberOfCalls(s.T(), "CountAs", 1)
	})
}

func (s *ProjectResourcesTestSuite) TestProjectHasResourcesReadsEveryTypeAskedFor() {
	s.countAnswers("/applications?projectId=proj-1&limit=1", 0)
	s.countAnswers("/organization-units?projectId=proj-1&limit=1", 1)

	has, svcErr := s.runtime(defaultGateway()).ProjectHasResources(operatorContext(), "proj-1",
		[]security.ResourceType{security.ResourceTypeApplication, security.ResourceTypeOU,
			security.ResourceTypeRole})

	s.Require().Nil(svcErr)
	s.True(has)
	s.client.AssertNumberOfCalls(s.T(), "CountAs", 2)
}

func (s *ProjectResourcesTestSuite) TestProjectHasResourcesFindsNoneOfNoType() {
	has, svcErr := s.runtime(defaultGateway()).ProjectHasResources(operatorContext(), "proj-1", nil)

	s.Require().Nil(svcErr)
	s.False(has)
	s.client.AssertNotCalled(s.T(), "CountAs", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func (s *ProjectResourcesTestSuite) TestProjectHasResourcesFindsNoneWithoutADefaultGateway() {
	has, svcErr := s.runtime(Gateway{ID: "gw-other"}).ProjectHasResources(operatorContext(), "proj-1",
		[]security.ResourceType{security.ResourceTypeApplication})

	s.Require().Nil(svcErr)
	s.False(has)
	s.client.AssertNotCalled(s.T(), "CountAs", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// A call without the operator's token, such as a management API key import that removes a managed type,
// finds nothing where no default gateway is registered, rather than failing.
func (s *ProjectResourcesTestSuite) TestProjectHasResourcesFindsNoneWithoutADefaultGatewayOrAToken() {
	has, svcErr := s.runtime(Gateway{ID: "gw-other"}).ProjectHasResources(context.Background(), "proj-1",
		[]security.ResourceType{security.ResourceTypeUser})

	s.Require().Nil(svcErr)
	s.False(has)
	s.client.AssertNotCalled(s.T(), "CountAs", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func (s *ProjectResourcesTestSuite) TestProjectHasResourcesFindsNoneOfATypeNoProjectManages() {
	has, svcErr := s.runtime(defaultGateway()).ProjectHasResources(operatorContext(), "proj-1",
		[]security.ResourceType{security.ResourceTypeGateway})

	s.Require().Nil(svcErr)
	s.False(has)
	s.client.AssertNotCalled(s.T(), "CountAs", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func (s *ProjectResourcesTestSuite) TestProjectHasResourcesIsNotReadWithoutTheOperatorsToken() {
	_, svcErr := s.runtime(defaultGateway()).ProjectHasResources(context.Background(), "proj-1",
		[]security.ResourceType{security.ResourceTypeApplication})

	s.Require().NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
	s.client.AssertNotCalled(s.T(), "CountAs", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func (s *ProjectResourcesTestSuite) TestProjectHasResourcesReportsWhatTheGatewayAnswers() {
	cases := []struct {
		name string
		err  error
		code string
	}{
		{"a denial", &exportRefusal{status: http.StatusForbidden, code: "AUTH-1"},
			ErrorDefaultGatewayDeniedList.Code},
		{"a refusal", &exportRefusal{status: http.StatusBadRequest, code: "APP-1001"},
			ErrorDefaultGatewayRefused.Code},
		{"an unauthenticated call", &exportRefusal{status: http.StatusUnauthorized, code: "AUTH-2"},
			ErrorDefaultGatewayRefused.Code},
		{"a gateway without the list", &exportRefusal{status: http.StatusNotFound},
			ErrorDefaultGatewayRefused.Code},
		{"a gateway failing", &exportRefusal{status: http.StatusBadGateway}, ErrorGatewayUnreachable.Code},
		{"a list it cannot read", errors.New("the gateway's list answered without totalResults"),
			ErrorGatewayUnreachable.Code},
		{"a gateway it cannot reach", errors.New("connection refused"), ErrorGatewayUnreachable.Code},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.client.EXPECT().CountAs(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(0, tc.err)

			has, svcErr := s.runtime(defaultGateway()).ProjectHasResources(operatorContext(), "proj-1",
				[]security.ResourceType{security.ResourceTypeApplication})

			s.Require().NotNil(svcErr)
			s.Equal(tc.code, svcErr.Code)
			s.False(has)
		})
	}
}

func (s *ProjectResourcesTestSuite) TestTheClientCountsAListWithTheOperatorsToken() {
	cases := []struct {
		name   string
		answer string
		count  int
	}{
		{"a page", `{"totalResults":3,"startIndex":1,"count":1,"applications":[{"id":"a"}]}`, 3},
		{"an array", `[{"id":"a"},{"id":"b"}]`, 2},
		{"an empty array", `[]`, 0},
		{"an empty page", `{"totalResults":0,"applications":[]}`, 0},
		{"an array after white space", " \n[{\"id\":\"a\"}]", 1},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			t := s.T()
			withRuntime(t)
			var method, presented, key, uri, contentType string
			gw := gatewayFor(t, func(w http.ResponseWriter, r *http.Request) {
				method = r.Method
				presented = r.Header.Get(constants.AuthorizationHeaderName)
				key = r.Header.Get(constants.APIKeyHeaderName)
				contentType = r.Header.Get(constants.ContentTypeHeaderName)
				uri = r.URL.RequestURI()
				_, _ = w.Write([]byte(tc.answer))
			})

			count, err := testGatewayClient().CountAs(context.Background(), gw, "operator-token",
				"/applications?projectId=proj-1&limit=1")

			require.NoError(t, err)
			assert.Equal(t, tc.count, count)
			assert.Equal(t, http.MethodGet, method)
			assert.Equal(t, "/applications?projectId=proj-1&limit=1", uri)
			assert.Equal(t, "Bearer operator-token", presented)
			assert.Empty(t, key, "the gateway's key is not presented for an operator")
			assert.Empty(t, contentType, "a list carries no body")
		})
	}
}

func (s *ProjectResourcesTestSuite) TestTheClientReportsTheCodeAGatewayRefusedAListWith() {
	t := s.T()
	withRuntime(t)
	gw := gatewayFor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"code":"AUTH-1"}`))
	})

	_, err := testGatewayClient().CountAs(context.Background(), gw, "operator-token", "/roles?projectId=p&limit=1")

	var refusal *exportRefusal
	require.ErrorAs(t, err, &refusal)
	assert.Equal(t, http.StatusForbidden, refusal.status)
	assert.Equal(t, "AUTH-1", refusal.code)
}

func (s *ProjectResourcesTestSuite) TestTheClientReportsAListItCannotRead() {
	cases := []struct {
		name   string
		answer []byte
	}{
		{"not JSON", []byte("<html></html>")},
		{"null", []byte("null")},
		{"an object without totalResults", []byte(`{"applications":[]}`)},
		{"an empty object", []byte(`{}`)},
		{"an array that is not one", []byte(`[{"id":"a"}`)},
		{"too large", []byte(`{"totalResults":1,"x":"` + string(make([]byte, maxListAnswer)) + `"}`)},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			t := s.T()
			withRuntime(t)
			gw := gatewayFor(t, func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write(tc.answer)
			})

			_, err := testGatewayClient().CountAs(context.Background(), gw, "operator-token",
				"/roles?projectId=p&limit=1")

			require.Error(t, err)
			var refusal *exportRefusal
			assert.False(t, errors.As(err, &refusal), "an answer that cannot be read is not a refusal")
		})
	}
}

func (s *ProjectResourcesTestSuite) TestTheClientReportsAListItCouldNotMake() {
	t := s.T()
	withRuntime(t)

	_, err := testGatewayClient().CountAs(context.Background(), &Gateway{ID: "gw-1", BaseURL: "http://plain.example"},
		"operator-token", "/roles?projectId=p&limit=1")

	require.Error(t, err)
	var refusal *exportRefusal
	assert.False(t, errors.As(err, &refusal), "a call that did not complete is not a refusal")
}
