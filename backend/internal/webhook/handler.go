// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package webhook

import (
	"context"
	"net/http"

	"github.com/thunder-id/thunderid/internal/system/error/apierror"
	"github.com/thunder-id/thunderid/internal/system/log"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// webhookHandler serves the webhook management API.
type webhookHandler struct {
	service WebhookServiceInterface
	logger  *log.Logger
}

// newWebhookHandler creates a handler over service.
func newWebhookHandler(service WebhookServiceInterface) *webhookHandler {
	return &webhookHandler{
		service: service,
		logger:  log.GetLogger().With(log.String(log.LoggerKeyComponentName, "WebhookHandler")),
	}
}

// HandleEventTypesRequest lists the event type catalog.
func (h *webhookHandler) HandleEventTypesRequest(w http.ResponseWriter, r *http.Request) {
	sysutils.WriteSuccessResponse(r.Context(), w, http.StatusOK, h.service.GetEventTypes())
}

// HandleListRequest lists the subscriptions.
func (h *webhookHandler) HandleListRequest(w http.ResponseWriter, r *http.Request) {
	sysutils.WriteSuccessResponse(r.Context(), w, http.StatusOK, h.service.ListSubscriptions(r.Context()))
}

// HandleCreateRequest creates a subscription.
func (h *webhookHandler) HandleCreateRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	req, err := sysutils.DecodeJSONBody[SubscriptionRequest](r)
	if err != nil {
		h.handleError(ctx, w, r, &ErrorInvalidRequestFormat)
		return
	}
	created, svcErr := h.service.CreateSubscription(ctx, req)
	if svcErr != nil {
		h.handleError(ctx, w, r, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusCreated, created)
}

// HandleGetRequest reads a subscription.
func (h *webhookHandler) HandleGetRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sub, svcErr := h.service.GetSubscription(ctx, r.PathValue("id"))
	if svcErr != nil {
		h.handleError(ctx, w, r, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, sub)
}

// HandleUpdateRequest replaces a subscription.
func (h *webhookHandler) HandleUpdateRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	req, err := sysutils.DecodeJSONBody[SubscriptionRequest](r)
	if err != nil {
		h.handleError(ctx, w, r, &ErrorInvalidRequestFormat)
		return
	}
	sub, svcErr := h.service.UpdateSubscription(ctx, r.PathValue("id"), req)
	if svcErr != nil {
		h.handleError(ctx, w, r, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, sub)
}

// HandleDeleteRequest deletes a subscription.
func (h *webhookHandler) HandleDeleteRequest(w http.ResponseWriter, r *http.Request) {
	h.service.DeleteSubscription(r.Context(), r.PathValue("id"))
	w.WriteHeader(http.StatusNoContent)
}

// HandleRotateSecretRequest rotates a subscription's signing secret.
func (h *webhookHandler) HandleRotateSecretRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rotated, svcErr := h.service.RotateSecret(ctx, r.PathValue("id"))
	if svcErr != nil {
		h.handleError(ctx, w, r, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, rotated)
}

// HandleTestRequest sends a test event.
func (h *webhookHandler) HandleTestRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	result, svcErr := h.service.SendTestEvent(ctx, r.PathValue("id"))
	if svcErr != nil {
		h.handleError(ctx, w, r, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, result)
}

// HandleDeliveriesRequest lists a subscription's deliveries.
func (h *webhookHandler) HandleDeliveriesRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	deliveries, svcErr := h.service.ListDeliveries(ctx, r.PathValue("id"))
	if svcErr != nil {
		h.handleError(ctx, w, r, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, deliveries)
}

// HandleRedeliverRequest sends a failed or cancelled delivery again.
func (h *webhookHandler) HandleRedeliverRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	delivery, svcErr := h.service.Redeliver(ctx, r.PathValue("id"), r.PathValue("deliveryId"))
	if svcErr != nil {
		h.handleError(ctx, w, r, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, delivery)
}

// handleError writes svcErr with the status code its kind maps to.
func (h *webhookHandler) handleError(ctx context.Context, w http.ResponseWriter, r *http.Request,
	svcErr *tidcommon.ServiceError) {
	statusCode := http.StatusBadRequest
	switch svcErr.Code {
	case ErrorSubscriptionNotFound.Code, ErrorDeliveryNotFound.Code:
		statusCode = http.StatusNotFound
	case ErrorRotationInProgress.Code, ErrorRedeliveryNotAllowed.Code:
		statusCode = http.StatusConflict
	}
	if svcErr.Type != tidcommon.ClientErrorType {
		statusCode = http.StatusInternalServerError
		h.logger.Error(ctx, "Internal server error processing a webhook request",
			log.String("method", r.Method), log.String("path", r.URL.Path), log.String("error_code", svcErr.Code))
	}
	sysutils.WriteErrorResponse(ctx, w, statusCode, apierror.ErrorResponse{
		Code:        svcErr.Code,
		Message:     svcErr.Error,
		Description: svcErr.ErrorDescription,
	})
}
