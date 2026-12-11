// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vp

import (
	"context"
	"errors"
	"net/http"
	"time"

	vpprotocol "github.com/thunder-id/thunderid/internal/oauth/oauth2/openid4vp"
	"github.com/thunder-id/thunderid/internal/system/error/apierror"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
	"github.com/thunder-id/thunderid/internal/vc/truststore"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// Route paths for the OpenID4VP verification session endpoints.
const (
<<<<<<< HEAD
	requestURIPath  = "/openid4vp/request"
	responseURIPath = "/openid4vp/response"
	initiateURIPath = "/openid4vp/initiate"
	statusURIPath   = "/openid4vp/status/{txn_id}"
=======
	trustAnchorsPath = "/openid4vp/trust-anchors"
	initiatePath     = "/openid4vp/initiate"
	statusPath       = "/openid4vp/status/{txn_id}"
>>>>>>> 349806008 (Fixes #5734)
)

// openID4VPHandler serves the ThunderID-specific OpenID4VP verification session endpoints.
type openID4VPHandler struct {
	verifySvc  vpprotocol.OpenID4VPServiceInterface
	trustStore truststore.TrustStoreInterface
}

<<<<<<< HEAD
// newOpenID4VPHandler creates a handler wired with the given service implementations.
func newOpenID4VPHandler(walletSvc walletInterface, verifySvc OpenID4VPServiceInterface) *openID4VPHandler {
	return &openID4VPHandler{
		walletSvc: walletSvc,
		verifySvc: verifySvc,
		logger:    log.GetLogger().With(log.String(log.LoggerKeyComponentName, "OpenID4VPHandler")),
	}
}

// HandleRequestObject returns the signed authorization request JWT to the wallet.
func (h *openID4VPHandler) HandleRequestObject(w http.ResponseWriter, r *http.Request) {
	state := sysutils.SanitizeString(r.URL.Query().Get("state"))
	if state == "" {
		writeServiceErrorResponse(r.Context(), w, &ErrorInvalidRequest)
		return
	}

	jar, svcErr := h.walletSvc.GetRequestObject(r.Context(), state)
	if svcErr != nil {
		writeServiceErrorResponse(r.Context(), w, svcErr)
		return
	}

	w.Header().Set("Content-Type", requestObjectContentType)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if _, werr := w.Write([]byte(jar)); werr != nil { //nolint:gosec // G705: server-signed JWT, not HTML
		h.logger.Error(r.Context(), "Failed to write request object response", log.Error(werr))
	}
}

// HandleResponse ingests the wallet's encrypted VP response.
func (h *openID4VPHandler) HandleResponse(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		writeServiceErrorResponse(r.Context(), w, &ErrorInvalidRequest)
		return
	}

	state := sysutils.SanitizeString(r.FormValue("state"))
	if state == "" {
		writeServiceErrorResponse(r.Context(), w, &ErrorInvalidRequest)
		return
	}

	// A wallet may post an OAuth error to the response_uri instead of a vp_token (OpenID4VP §6.4).
	if errCode := sysutils.SanitizeString(r.FormValue("error")); errCode != "" {
		if svcErr := h.walletSvc.SubmitError(r.Context(), state, errCode,
			r.FormValue("error_description")); svcErr != nil {
			writeServiceErrorResponse(r.Context(), w, svcErr)
			return
		}
		sysutils.WriteSuccessResponse(r.Context(), w, http.StatusOK, map[string]string{})
		return
	}

	response := r.FormValue("response")
	if response == "" {
		writeServiceErrorResponse(r.Context(), w, &ErrorInvalidRequest)
		return
	}

	_, redirect, svcErr := h.walletSvc.SubmitResponse(r.Context(), state, []byte(response))
	if svcErr != nil {
		writeServiceErrorResponse(r.Context(), w, svcErr)
		return
	}

	body := map[string]string{}
	if redirect != "" {
		body["redirect_uri"] = redirect
	}
	sysutils.WriteSuccessResponse(r.Context(), w, http.StatusOK, body)
=======
// newOpenID4VPHandler creates a handler backed by the given verifier service and trust store.
func newOpenID4VPHandler(
	verifySvc vpprotocol.OpenID4VPServiceInterface, trustStore truststore.TrustStoreInterface,
) *openID4VPHandler {
	return &openID4VPHandler{verifySvc: verifySvc, trustStore: trustStore}
>>>>>>> 349806008 (Fixes #5734)
}

// initiateRequestDTO is the request body for POST /openid4vp/initiate.
type initiateRequestDTO struct {
	DefinitionID string `json:"definition_id" native:"required"`
}

// HandleTrustAnchors returns the configured trust anchors (root CAs) as JSON.
func (h *openID4VPHandler) HandleTrustAnchors(w http.ResponseWriter, r *http.Request) {
	sysutils.WriteSuccessResponse(r.Context(), w, http.StatusOK, h.trustStore.ListAnchors())
}

// HandleInitiate handles POST /openid4vp/initiate and starts a VP verification session.
func (h *openID4VPHandler) HandleInitiate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	req, err := sysutils.DecodeJSONBody[initiateRequestDTO](r)
	if err != nil {
		var valErr *sysutils.ValidationError
		if errors.As(err, &valErr) {
			sysutils.WriteStructuredErrorResponse(w, http.StatusBadRequest, "Validation Failed", valErr.Errors)
			return
		}
		sysutils.WriteErrorResponse(ctx, w, http.StatusBadRequest, apierror.ErrorResponse{
			Code:    "INVALID_REQUEST",
			Message: tidcommon.I18nMessage{DefaultValue: "Invalid request format"},
		})
		return
	}

<<<<<<< HEAD
	init, svcErr := h.verifySvc.Initiate(ctx, req.DefinitionID, false)
=======
	init, svcErr := h.verifySvc.Initiate(ctx, vpprotocol.InitiateRequest{VerifierID: req.DefinitionID})
>>>>>>> 349806008 (Fixes #5734)
	if svcErr != nil {
		writeServiceErrorResponse(ctx, w, svcErr)
		return
	}

	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, map[string]string{
		"txn_id":     init.State,
		"wallet_url": init.WalletURI,
		"status_url": "/openid4vp/status/" + init.State,
		"expires_at": init.ExpiresAt.UTC().Format(time.RFC3339),
	})
}

// HandleStatus handles GET /openid4vp/status/{txn_id} — polls a VP verification session.
func (h *openID4VPHandler) HandleStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	txnID := sysutils.SanitizeString(r.PathValue("txn_id"))
	if txnID == "" {
		sysutils.WriteErrorResponse(ctx, w, http.StatusBadRequest, apierror.ErrorResponse{
			Code:    "INVALID_REQUEST",
			Message: tidcommon.I18nMessage{DefaultValue: "txn_id is required"},
		})
		return
	}

	rs, svcErr := h.verifySvc.GetResult(ctx, txnID)
	if svcErr != nil {
		writeServiceErrorResponse(ctx, w, svcErr)
		return
	}

	resp := map[string]string{"status": string(rs.Status)}
	if rs.ResultToken != "" {
		resp["result_token"] = rs.ResultToken
	}
	if rs.FailureReason != "" {
		resp["error"] = rs.FailureReason
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, resp)
}

// writeServiceErrorResponse maps a service error to an HTTP error response.
func writeServiceErrorResponse(ctx context.Context, w http.ResponseWriter, svcErr *tidcommon.ServiceError) {
	statusCode := http.StatusInternalServerError
	if svcErr.Type == tidcommon.ClientErrorType {
		statusCode = http.StatusBadRequest
		if svcErr.Code == vpprotocol.ErrorUnknownState.Code {
			statusCode = http.StatusNotFound
		}
	}
	sysutils.WriteErrorResponse(ctx, w, statusCode, apierror.ErrorResponse{
		Code:        svcErr.Code,
		Message:     svcErr.Error,
		Description: svcErr.ErrorDescription,
	})
}
