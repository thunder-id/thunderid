// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/thunder-id/thunderid/internal/serverconfig"
	"github.com/thunder-id/thunderid/internal/system/error/apierror"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// handler serves the gateway registry.
type handler struct {
	service ServiceInterface
	// afterDelete runs once a gateway is removed, so what was applied to it is forgotten with it.
	afterDelete func(ctx context.Context, id string)
}

func newHandler(service ServiceInterface) *handler {
	return &handler{service: service}
}

// handleList returns the registered gateways. Credentials are never included.
func (h *handler) handleList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	gateways, svcErr := h.service.List(ctx)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, gateways)
}

// handlePipeline returns the stages a version is deployed and promoted through.
func (h *handler) handlePipeline(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p, svcErr := h.service.GetPipeline(ctx)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, p)
}

// handleGet returns one gateway.
func (h *handler) handleGet(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	gw, svcErr := h.service.Get(ctx, r.PathValue("id"))
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, gw)
}

// handleRegister records a gateway this control plane administers.
func (h *handler) handleRegister(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	req, ok := decodeRegistration(w, r)
	if !ok {
		return
	}
	gw, svcErr := h.service.Register(ctx, *req)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusCreated, gw)
}

// handleUpdate changes a registration. What the body omits is left as it is.
func (h *handler) handleUpdate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req UpdateRequest
	if !decodeBody(w, r, &req) {
		return
	}
	gw, svcErr := h.service.Update(ctx, r.PathValue("id"), req)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, gw)
}

// handleDelete removes a gateway from the registry. The gateway itself is untouched.
func (h *handler) handleDelete(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if svcErr := h.service.Delete(ctx, r.PathValue("id")); svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}
	if h.afterDelete != nil {
		h.afterDelete(ctx, r.PathValue("id"))
	}
	w.WriteHeader(http.StatusNoContent)
}

// decodeRegistration reads the request body as a registration, writing the response itself when it
// cannot. It reports whether the caller should carry on.
//
// A body has to be one JSON object and nothing else. Decode stops at the end of the first value, so
// without the second read a request carrying a valid registration followed by more JSON would be
// accepted, and the caller would be told that whatever it sent afterwards had been understood.
func decodeRegistration(w http.ResponseWriter, r *http.Request) (*RegisterRequest, bool) {
	var req RegisterRequest
	if !decodeBody(w, r, &req) {
		return nil, false
	}
	return &req, true
}

// decodeBody reads the request body as one JSON object into target, on the terms
// decodeRegistration describes.
func decodeBody(w http.ResponseWriter, r *http.Request, target any) bool {
	return decodeJSON(w, r, target, false)
}

// decodeStrictBody reads the request body as decodeBody does, and refuses one that carries a field the
// target does not have, so a field no longer accepted is not silently dropped.
func decodeStrictBody(w http.ResponseWriter, r *http.Request, target any) bool {
	return decodeJSON(w, r, target, true)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any, strict bool) bool {
	decoder := json.NewDecoder(r.Body)
	if strict {
		decoder.DisallowUnknownFields()
	}
	if err := decoder.Decode(target); err != nil {
		handleError(r.Context(), w, &ErrorInvalidRegistrationBody)
		return false
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		handleError(r.Context(), w, &ErrorInvalidRegistrationBody)
		return false
	}
	return true
}

// handleError maps a service error to an HTTP error response.
func handleError(ctx context.Context, w http.ResponseWriter, svcErr *common.ServiceError) {
	statusCode := http.StatusInternalServerError
	if svcErr.Type == common.ClientErrorType {
		statusCode = http.StatusBadRequest
	}
	if svcErr.Code == ErrorGatewayNotFound.Code || svcErr.Code == ErrorVersionNotFound.Code ||
		svcErr.Code == ErrorResourceNotDeployed.Code || svcErr.Code == ErrorProjectNotFound.Code {
		statusCode = http.StatusNotFound
	}
	if svcErr.Code == ErrorGatewayUnreachable.Code || svcErr.Code == ErrorGatewayPrivateAddress.Code {
		statusCode = http.StatusBadGateway
	}
	if svcErr.Code == ErrorApplyTookTooLong.Code {
		statusCode = http.StatusServiceUnavailable
	}
	if svcErr.Code == serverconfig.ErrorDeclarativeConfig.Code {
		statusCode = http.StatusForbidden
	}
	if svcErr.Code == ErrorGatewayLimitReached.Code || svcErr.Code == ErrorGatewayNameTaken.Code ||
		svcErr.Code == ErrorGatewayAlreadyRegistered.Code || svcErr.Code == ErrorMissingValues.Code ||
		svcErr.Code == ErrorVersionRemoved.Code || svcErr.Code == ErrorAppliedChanged.Code ||
		svcErr.Code == ErrorApplyInProgress.Code || svcErr.Code == ErrorRemovalsNeedConfirmation.Code ||
		svcErr.Code == ErrorDependencyNotDeployed.Code || svcErr.Code == ErrorRemovalInUse.Code ||
		svcErr.Code == ErrorPromotionIncomplete.Code ||
		svcErr.Code == serverconfig.ErrorConfigWriteConflict.Code {
		statusCode = http.StatusConflict
	}

	sysutils.WriteErrorResponse(ctx, w, statusCode, apierror.ErrorResponse{
		Code:        svcErr.Code,
		Message:     svcErr.Error,
		Description: svcErr.ErrorDescription,
	})
}
