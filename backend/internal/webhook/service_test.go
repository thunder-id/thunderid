// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package webhook

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
	"github.com/thunder-id/thunderid/internal/system/eventbus/webhookevent"
	syshttp "github.com/thunder-id/thunderid/internal/system/http"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
)

const testUserID = "01900000-0000-7000-8000-000000000042"

// received is one request the test receiver got.
type received struct {
	header http.Header
	body   []byte
}

type ServiceTestSuite struct {
	suite.Suite
	registry *fakeRegistry
	service  WebhookServiceInterface
	stopper  StopperInterface
	receiver *httptest.Server
	status   int
	mu       sync.Mutex
	requests chan received
}

func TestServiceTestSuite(t *testing.T) {
	suite.Run(t, new(ServiceTestSuite))
}

func (s *ServiceTestSuite) SetupTest() {
	config.ResetServerRuntime()
	s.Require().NoError(config.InitializeServerRuntime("", &config.Config{}))
	s.status = http.StatusOK
	s.requests = make(chan received, 10)
	s.receiver = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		s.requests <- received{header: r.Header.Clone(), body: body}
		s.mu.Lock()
		defer s.mu.Unlock()
		w.WriteHeader(s.status)
	}))

	s.registry = newFakeRegistry()
	service, stopper, err := Initialize(http.NewServeMux(), s.registry, syshttp.Initialize(true),
		Config{AllowPrivateAddresses: true})
	s.Require().NoError(err)
	s.service, s.stopper = service, stopper
}

func (s *ServiceTestSuite) TearDownTest() {
	s.stopper.Stop()
	s.receiver.Close()
	config.ResetServerRuntime()
}

func (s *ServiceTestSuite) create(eventTypes ...string) *SubscriptionWithSecret {
	created, svcErr := s.service.CreateSubscription(context.Background(), &SubscriptionRequest{
		Name: "CRM sync", URL: s.receiver.URL, EventTypes: eventTypes,
	})
	s.Require().Nil(svcErr)
	return created
}

func (s *ServiceTestSuite) publish(name string, actor audit.Actor, outcome audit.Outcome) string {
	eventID, err := sysutils.GenerateUUIDv7()
	s.Require().NoError(err)
	target := audit.Ref{Type: audit.TargetTypeUser, ID: testUserID}
	payload := audit.NewPayload(context.Background(), target, audit.ActionCreate, outcome).WithActor(actor)
	s.Require().NoError(s.registry.handOver(eventID, name, payload))
	return eventID
}

func (s *ServiceTestSuite) next() received {
	select {
	case r := <-s.requests:
		return r
	case <-time.After(5 * time.Second):
		s.FailNow("the receiver got no request")
		return received{}
	}
}

func (s *ServiceTestSuite) assertNoRequest() {
	select {
	case r := <-s.requests:
		s.Failf("unexpected request", "%s", r.body)
	case <-time.After(300 * time.Millisecond):
	}
}

func (s *ServiceTestSuite) waitForDelivery(subscriptionID, status string) Delivery {
	var delivery Delivery
	s.Eventually(func() bool {
		list, svcErr := s.service.ListDeliveries(context.Background(), subscriptionID)
		if svcErr != nil || len(list.Deliveries) == 0 {
			return false
		}
		delivery = list.Deliveries[0]
		return delivery.Status == status
	}, 5*time.Second, 20*time.Millisecond)
	return delivery
}

func (s *ServiceTestSuite) TestACommittedUserCreateIsDeliveredSigned() {
	created := s.create(audit.EventUserCreate)

	s.publish(audit.EventUserCreate, audit.Actor{Type: audit.ActorTypeUser, ID: "admin-1"}, audit.OutcomeSucceeded)

	r := s.next()
	var body eventBody
	s.Require().NoError(json.Unmarshal(r.body, &body))
	s.Equal(audit.EventUserCreate, body.Type)
	s.Equal(map[string]string{
		"subjectType": subjectTypeUser, "subjectId": testUserID, "initiatingEntity": "admin",
	}, body.Data)
	s.NotEmpty(body.EventID)

	timestamp, err := strconv.ParseInt(r.header.Get(headerWebhookTimestamp), 10, 64)
	s.Require().NoError(err)
	want, err := signatureHeader([]string{created.Secret}, r.header.Get(headerWebhookID), timestamp, r.body)
	s.Require().NoError(err)
	s.Equal(want, r.header.Get(headerWebhookSignature))
	s.Equal("application/json", r.header.Get("Content-Type"))

	delivery := s.waitForDelivery(created.ID, deliveryStatusDelivered)
	s.Equal(r.header.Get(headerWebhookID), delivery.ID)
	s.Equal(subjectTypeUser, delivery.SubjectType)
	s.Equal(testUserID, delivery.SubjectID)
}

func (s *ServiceTestSuite) TestASecondHandOverOfAnEventIsNotDeliveredAgain() {
	created := s.create(audit.EventUserCreate)
	target := audit.Ref{Type: audit.TargetTypeUser, ID: testUserID}
	payload := audit.NewPayload(context.Background(), target, audit.ActionCreate, audit.OutcomeSucceeded).
		WithActor(audit.Actor{Type: audit.ActorTypeSystem})
	const eventID = "01900000-0000-7000-8000-000000000099"

	s.Require().NoError(s.registry.handOver(eventID, audit.EventUserCreate, payload))
	s.Require().NoError(s.registry.handOver(eventID, audit.EventUserCreate, payload))

	s.next()
	s.assertNoRequest()
	deliveries, svcErr := s.service.ListDeliveries(context.Background(), created.ID)
	s.Require().Nil(svcErr)
	s.Len(deliveries.Deliveries, 1)
}

func (s *ServiceTestSuite) TestTheWebhookCategoryIsAtLeastOnce() {
	s.Equal(eventbus.AtLeastOnce, s.registry.guarantees[webhookevent.Category])
}

func (s *ServiceTestSuite) TestAFailedAttemptOrAnUnlistedTypeIsNotDelivered() {
	s.create(audit.EventUserDelete)

	s.publish(audit.EventUserDelete, audit.Actor{Type: audit.ActorTypeSystem}, audit.OutcomeFailed("usr_1003"))
	s.publish(audit.EventUserCreate, audit.Actor{Type: audit.ActorTypeSystem}, audit.OutcomeSucceeded)
	s.publish(audit.EventUserUpdate, audit.Actor{Type: audit.ActorTypeSystem}, audit.OutcomeSucceeded)

	s.assertNoRequest()
}

func (s *ServiceTestSuite) TestADisabledSubscriptionReceivesNothing() {
	created := s.create(audit.EventUserCreate)
	_, svcErr := s.service.UpdateSubscription(context.Background(), created.ID, &SubscriptionRequest{
		Name: created.Name, URL: created.URL, EventTypes: created.EventTypes, Status: subscriptionStatusDisabled,
	})
	s.Require().Nil(svcErr)

	s.publish(audit.EventUserCreate, audit.Actor{Type: audit.ActorTypeSystem}, audit.OutcomeSucceeded)

	s.assertNoRequest()
}

func (s *ServiceTestSuite) TestAServerErrorIsRetried() {
	s.status = http.StatusServiceUnavailable
	created := s.create(audit.EventUserCreate)

	s.publish(audit.EventUserCreate, audit.Actor{Type: audit.ActorTypeSystem}, audit.OutcomeSucceeded)
	s.next()

	delivery := s.waitForDelivery(created.ID, deliveryStatusPending)
	s.Eventually(func() bool {
		list, _ := s.service.ListDeliveries(context.Background(), created.ID)
		delivery = list.Deliveries[0]
		return delivery.Attempts == 1
	}, 5*time.Second, 20*time.Millisecond)
	s.Equal(http.StatusServiceUnavailable, delivery.LastStatusCode)
	s.NotNil(delivery.NextAttemptAt)
}

func (s *ServiceTestSuite) TestGoneDisablesTheSubscriptionAndRedeliveryIsRefused() {
	s.status = http.StatusGone
	created := s.create(audit.EventUserCreate)

	s.publish(audit.EventUserCreate, audit.Actor{Type: audit.ActorTypeSystem}, audit.OutcomeSucceeded)
	s.next()

	delivery := s.waitForDelivery(created.ID, deliveryStatusFailed)
	sub, svcErr := s.service.GetSubscription(context.Background(), created.ID)
	s.Require().Nil(svcErr)
	s.Equal(subscriptionStatusDisabled, sub.Status)
	s.Equal(disabledReasonGone, sub.DisabledReason)

	_, svcErr = s.service.Redeliver(context.Background(), created.ID, delivery.ID)
	s.Equal(&ErrorRedeliveryNotAllowed, svcErr)
}

func (s *ServiceTestSuite) TestRedeliveryKeepsTheDeliveryID() {
	s.status = http.StatusGone
	created := s.create(audit.EventUserCreate)
	s.publish(audit.EventUserCreate, audit.Actor{Type: audit.ActorTypeSystem}, audit.OutcomeSucceeded)
	first := s.next()
	failed := s.waitForDelivery(created.ID, deliveryStatusFailed)

	s.mu.Lock()
	s.status = http.StatusOK
	s.mu.Unlock()
	_, svcErr := s.service.UpdateSubscription(context.Background(), created.ID, &SubscriptionRequest{
		Name: created.Name, URL: created.URL, EventTypes: created.EventTypes, Status: subscriptionStatusEnabled,
	})
	s.Require().Nil(svcErr)
	_, svcErr = s.service.Redeliver(context.Background(), created.ID, failed.ID)
	s.Require().Nil(svcErr)

	second := s.next()
	s.Equal(first.header.Get(headerWebhookID), second.header.Get(headerWebhookID))
	s.Equal(first.body, second.body)
	s.waitForDelivery(created.ID, deliveryStatusDelivered)
}

func (s *ServiceTestSuite) TestRotationSignsWithBothSecretsDuringTheOverlap() {
	created := s.create(audit.EventUserCreate)
	rotated, svcErr := s.service.RotateSecret(context.Background(), created.ID)
	s.Require().Nil(svcErr)

	_, svcErr = s.service.RotateSecret(context.Background(), created.ID)
	s.Equal(&ErrorRotationInProgress, svcErr)

	result, svcErr := s.service.SendTestEvent(context.Background(), created.ID)
	s.Require().Nil(svcErr)
	s.True(result.Delivered)
	r := s.next()
	timestamp, err := strconv.ParseInt(r.header.Get(headerWebhookTimestamp), 10, 64)
	s.Require().NoError(err)
	want, err := signatureHeader([]string{rotated.Secret, created.Secret}, r.header.Get(headerWebhookID),
		timestamp, r.body)
	s.Require().NoError(err)
	s.Equal(want, r.header.Get(headerWebhookSignature))

	var body eventBody
	s.Require().NoError(json.Unmarshal(r.body, &body))
	s.Equal(eventTypeTest, body.Type)
	s.Equal(map[string]string{"subscriptionId": created.ID}, body.Data)
}

func (s *ServiceTestSuite) TestViewShowsThePreviousSecretExpiryOnlyDuringTheOverlap() {
	now := time.Now()
	expiresAt := now.Add(time.Hour)
	sub := storedSubscription{subscription: Subscription{ID: "s", PreviousSecretExpiresAt: &expiresAt}}

	s.Equal(&expiresAt, view(sub, now).PreviousSecretExpiresAt)
	s.Nil(view(sub, expiresAt).PreviousSecretExpiresAt)
	s.Equal(&expiresAt, sub.subscription.PreviousSecretExpiresAt)
}

func (s *ServiceTestSuite) TestValidation() {
	cases := []struct {
		name string
		req  *SubscriptionRequest
		want string
	}{
		{"no name", &SubscriptionRequest{URL: "https://example.com", EventTypes: []string{audit.EventUserCreate}},
			ErrorInvalidName.Code},
		{"bad url", &SubscriptionRequest{Name: "n", URL: "example.com", EventTypes: []string{audit.EventUserCreate}},
			ErrorInvalidURL.Code},
		{"no event types", &SubscriptionRequest{Name: "n", URL: "https://example.com"}, ErrorInvalidEventTypes.Code},
		{"unknown event type", &SubscriptionRequest{Name: "n", URL: "https://example.com",
			EventTypes: []string{audit.EventUserUpdate}}, ErrorInvalidEventTypes.Code},
		{"bad status", &SubscriptionRequest{Name: "n", URL: "https://example.com",
			EventTypes: []string{audit.EventUserCreate}, Status: "paused"}, ErrorInvalidStatus.Code},
	}
	for _, c := range cases {
		_, svcErr := s.service.CreateSubscription(context.Background(), c.req)
		s.Require().NotNil(svcErr, c.name)
		s.Equal(c.want, svcErr.Code, c.name)
	}
}

func (s *ServiceTestSuite) TestAReadNeverCarriesTheSecret() {
	created := s.create(audit.EventUserCreate)
	s.NotEmpty(created.Secret)

	sub, svcErr := s.service.GetSubscription(context.Background(), created.ID)
	s.Require().Nil(svcErr)
	encoded, err := json.Marshal(sub)
	s.Require().NoError(err)
	s.NotContains(string(encoded), created.Secret)
	s.NotContains(string(encoded), `"secret"`)
}

func (s *ServiceTestSuite) TestDeleteRemovesTheSubscription() {
	created := s.create(audit.EventUserCreate)

	s.service.DeleteSubscription(context.Background(), created.ID)
	s.service.DeleteSubscription(context.Background(), created.ID)

	_, svcErr := s.service.GetSubscription(context.Background(), created.ID)
	s.Equal(&ErrorSubscriptionNotFound, svcErr)
	s.Empty(s.service.ListSubscriptions(context.Background()).Subscriptions)
}
