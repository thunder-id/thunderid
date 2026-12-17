// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package webhook

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
	syshttp "github.com/thunder-id/thunderid/internal/system/http"
)

type HandlerTestSuite struct {
	suite.Suite
	stopper  StopperInterface
	receiver *httptest.Server
	api      *httptest.Server
}

func TestHandlerTestSuite(t *testing.T) {
	suite.Run(t, new(HandlerTestSuite))
}

func (s *HandlerTestSuite) SetupTest() {
	config.ResetServerRuntime()
	s.Require().NoError(config.InitializeServerRuntime("", &config.Config{}))
	s.receiver = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	mux := http.NewServeMux()
	_, stopper, err := Initialize(mux, newFakeRegistry(), syshttp.Initialize(true), Config{AllowPrivateAddresses: true})
	s.Require().NoError(err)
	s.stopper = stopper
	s.api = httptest.NewServer(mux)
}

func (s *HandlerTestSuite) TearDownTest() {
	s.api.Close()
	s.stopper.Stop()
	s.receiver.Close()
	config.ResetServerRuntime()
}

// call sends a request to the webhook API and decodes a JSON answer into out, when given.
func (s *HandlerTestSuite) call(method, path, body string, out any) int {
	req, err := http.NewRequest(method, s.api.URL+path, strings.NewReader(body))
	s.Require().NoError(err)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	s.Require().NoError(err)
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	s.Require().NoError(err)
	if out != nil && len(raw) > 0 {
		s.Require().NoError(json.NewDecoder(bytes.NewReader(raw)).Decode(out), string(raw))
	}
	return resp.StatusCode
}

func (s *HandlerTestSuite) TestSubscriptionLifecycleOverHTTP() {
	var types EventTypeList
	s.Equal(http.StatusOK, s.call(http.MethodGet, "/webhook-event-types", "", &types))
	s.Len(types.EventTypes, len(catalog))

	var created SubscriptionWithSecret
	body := `{"name":"CRM sync","url":"` + s.receiver.URL + `","eventTypes":["` + audit.EventUserCreate + `"]}`
	s.Equal(http.StatusCreated, s.call(http.MethodPost, "/webhook-subscriptions", body, &created))
	s.NotEmpty(created.Secret)
	s.Equal(subscriptionStatusEnabled, created.Status)
	path := "/webhook-subscriptions/" + created.ID

	var got map[string]any
	s.Equal(http.StatusOK, s.call(http.MethodGet, path, "", &got))
	s.NotContains(got, "secret")

	var list SubscriptionList
	s.Equal(http.StatusOK, s.call(http.MethodGet, "/webhook-subscriptions", "", &list))
	s.Equal(1, list.TotalResults)

	var updated Subscription
	body = `{"name":"Renamed","url":"` + s.receiver.URL + `","eventTypes":["` + audit.EventUserDelete +
		`"],"status":"disabled"}`
	s.Equal(http.StatusOK, s.call(http.MethodPut, path, body, &updated))
	s.Equal("Renamed", updated.Name)
	s.Equal(subscriptionStatusDisabled, updated.Status)

	var rotated RotateSecretResponse
	s.Equal(http.StatusOK, s.call(http.MethodPost, path+"/rotate-secret", "", &rotated))
	s.NotEqual(created.Secret, rotated.Secret)
	s.Equal(http.StatusConflict, s.call(http.MethodPost, path+"/rotate-secret", "", nil))

	var result TestResult
	s.Equal(http.StatusOK, s.call(http.MethodPost, path+"/test", "", &result))
	s.True(result.Delivered)
	s.Equal(http.StatusNoContent, result.StatusCode)

	var deliveries DeliveryList
	s.Equal(http.StatusOK, s.call(http.MethodGet, path+"/deliveries", "", &deliveries))
	s.Empty(deliveries.Deliveries)
	s.Equal(http.StatusNotFound, s.call(http.MethodPost, path+"/deliveries/missing/redeliver", "", nil))

	s.Equal(http.StatusNoContent, s.call(http.MethodDelete, path, "", nil))
	s.Equal(http.StatusNotFound, s.call(http.MethodGet, path, "", nil))
}

func (s *HandlerTestSuite) TestRejectsAMalformedBody() {
	s.Equal(http.StatusBadRequest, s.call(http.MethodPost, "/webhook-subscriptions", "{", nil))
	s.Equal(http.StatusBadRequest, s.call(http.MethodPost, "/webhook-subscriptions", `{"name":"n"}`, nil))
}

func (s *HandlerTestSuite) TestAnswersCORSPreflight() {
	s.Equal(http.StatusNoContent, s.call(http.MethodOptions, "/webhook-subscriptions/x/deliveries", "", nil))
}
