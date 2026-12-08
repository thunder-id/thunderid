// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vp

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/thunder-id/thunderid/internal/system/error/apierror"
	"github.com/thunder-id/thunderid/internal/system/log"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

const requestObjectContentType = "application/oauth-authz-req+jwt"

// Route paths for the OpenID4VP endpoints.
const (
	requestURIPath      = "/openid4vp/request"
	responseURIPath     = "/openid4vp/response"
	responseCodeURIPath = "/openid4vp/response-code"
)

// responseCodeRequestDTO is the request body for POST /openid4vp/response-code.
type responseCodeRequestDTO struct {
	State        string `json:"state"`
	ResponseCode string `json:"response_code"`
	Binding      string `json:"binding"`
}

// responseCodeResponseDTO is the response body for POST /openid4vp/response-code.
type responseCodeResponseDTO struct {
	Completed bool   `json:"completed,omitempty"`
	UserCode  string `json:"user_code,omitempty"`
	ExpiresIn int64  `json:"expires_in,omitempty"`
}

// openID4VPHandler serves the OpenID4VP endpoints.
type openID4VPHandler struct {
	walletSvc walletInterface
	logger    *log.Logger
}

// newOpenID4VPHandler creates a handler wired with the given service implementations.
func newOpenID4VPHandler(walletSvc walletInterface) *openID4VPHandler {
	return &openID4VPHandler{
		walletSvc: walletSvc,
		logger:    log.GetLogger().With(log.String(log.LoggerKeyComponentName, "OpenID4VPHandler")),
	}
}

// HandleRequestObject returns the signed authorization request JWT to the wallet
// (GET, request_uri_method=get).
func (h *openID4VPHandler) HandleRequestObject(w http.ResponseWriter, r *http.Request) {
	state := sysutils.SanitizeString(r.URL.Query().Get("state"))
	if state == "" {
		writeServiceErrorResponse(r.Context(), w, &ErrorInvalidRequest)
		return
	}
	h.writeRequestObject(w, r, state, "")
}

// HandleRequestObjectPost returns the signed authorization request JWT to the wallet
// (POST, request_uri_method=post). state stays in the query; the optional form body may
// carry wallet_metadata (a JSON object) and wallet_nonce, which is echoed in the JAR.
func (h *openID4VPHandler) HandleRequestObjectPost(w http.ResponseWriter, r *http.Request) {
	state := sysutils.SanitizeString(r.URL.Query().Get("state"))
	if state == "" {
		writeServiceErrorResponse(r.Context(), w, &ErrorInvalidRequest)
		return
	}
	if err := r.ParseForm(); err != nil {
		writeServiceErrorResponse(r.Context(), w, &ErrorInvalidRequest)
		return
	}
	if walletMetadata := r.PostForm.Get("wallet_metadata"); walletMetadata != "" {
		var metadata map[string]interface{}
		if err := json.Unmarshal([]byte(walletMetadata), &metadata); err != nil || metadata == nil {
			writeServiceErrorResponse(r.Context(), w, &ErrorInvalidRequest)
			return
		}
	}
	h.writeRequestObject(w, r, state, r.PostForm.Get("wallet_nonce"))
}

// writeRequestObject builds the request object for state and writes it as a JAR response.
func (h *openID4VPHandler) writeRequestObject(w http.ResponseWriter, r *http.Request, state, walletNonce string) {
	jar, svcErr := h.walletSvc.GetRequestObject(r.Context(), state, walletNonce)
	if svcErr != nil {
		writeServiceErrorResponse(r.Context(), w, svcErr)
		return
	}

	w.Header().Set("Content-Type", requestObjectContentType)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if _, werr := w.Write([]byte(jar)); werr != nil {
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

	// direct_post.jwt carries the encrypted response; direct_post carries the vp_token in the clear.
	resp := walletResponse{Response: r.FormValue("response"), VPToken: r.FormValue("vp_token")}
	if resp.Response == "" && resp.VPToken == "" {
		writeServiceErrorResponse(r.Context(), w, &ErrorInvalidRequest)
		return
	}

	_, redirect, svcErr := h.walletSvc.SubmitResponse(r.Context(), state, resp)
	if svcErr != nil {
		writeServiceErrorResponse(r.Context(), w, svcErr)
		return
	}

	body := map[string]string{}
	if redirect != "" {
		body["redirect_uri"] = redirect
	}
	sysutils.WriteSuccessResponse(r.Context(), w, http.StatusOK, body)
}

// HandleResponseCode exchanges the response_code from the wallet redirect for either a same-device
// completion or a user code to show on the wallet device. It is a POST so neither code lands in
// access logs or Referer headers.
func (h *openID4VPHandler) HandleResponseCode(w http.ResponseWriter, r *http.Request) {
	req, err := sysutils.DecodeJSONBody[responseCodeRequestDTO](r)
	if err != nil {
		writeServiceErrorResponse(r.Context(), w, &ErrorInvalidRequest)
		return
	}
	state := sysutils.SanitizeString(req.State)
	if state == "" || req.ResponseCode == "" {
		writeServiceErrorResponse(r.Context(), w, &ErrorInvalidRequest)
		return
	}

	exchange, svcErr := h.walletSvc.ExchangeResponseCode(r.Context(), state, req.ResponseCode, req.Binding)
	if svcErr != nil {
		writeServiceErrorResponse(r.Context(), w, svcErr)
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	sysutils.WriteSuccessResponse(r.Context(), w, http.StatusOK, responseCodeResponseDTO{
		Completed: exchange.Completed,
		UserCode:  exchange.UserCode,
		ExpiresIn: exchange.ExpiresIn,
	})
}

// writeServiceErrorResponse maps a service error to an HTTP error response.
func writeServiceErrorResponse(ctx context.Context, w http.ResponseWriter, svcErr *tidcommon.ServiceError) {
	statusCode := http.StatusInternalServerError
	if svcErr.Type == tidcommon.ClientErrorType {
		statusCode = http.StatusBadRequest
		if svcErr.Code == ErrorUnknownState.Code {
			statusCode = http.StatusNotFound
		}
	}
	sysutils.WriteErrorResponse(ctx, w, statusCode, apierror.ErrorResponse{
		Code:        svcErr.Code,
		Message:     svcErr.Error,
		Description: svcErr.ErrorDescription,
	})
}
