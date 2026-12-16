// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vci

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/middleware"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
	"github.com/thunder-id/thunderid/internal/vc/statuslist"
)

// maxStatusUpdateBytes bounds a status update request body.
const maxStatusUpdateBytes = 1 << 10

// statusUpdateRequest is the body of a status update.
type statusUpdateRequest struct {
	Status string `json:"status"`
}

// issuedCredentialList is the response listing a user's issued credentials.
type issuedCredentialList struct {
	Credentials []IssuedCredentialStatus `json:"credentials"`
}

// registerStatusRoutes registers the public status list endpoint, which verifiers fetch without
// credentials, and the management API, which the security middleware guards with the permission to
// issue verifiable credentials.
func registerStatusRoutes(mux *http.ServeMux, h *openID4VCIHandler) {
	opts := middleware.CORSOptions{AllowedMethods: []string{"GET"}, AllowedHeaders: middleware.DefaultAllowedHeaders,
		MaxAge: 600}
	mux.HandleFunc(middleware.WithCORS("GET "+statusListPath+"/{id}",
		middleware.CorrelationIDMiddleware(http.HandlerFunc(h.HandleStatusList)).ServeHTTP, opts))
	mux.HandleFunc(middleware.WithCORS("OPTIONS "+statusListPath+"/{id}",
		func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }, opts))
	mux.HandleFunc("GET "+issuedCredentialsPath,
		middleware.CorrelationIDMiddleware(http.HandlerFunc(h.HandleListIssuedCredentials)).ServeHTTP)
	mux.HandleFunc("PATCH "+issuedCredentialsPath+"/{id}",
		middleware.CorrelationIDMiddleware(http.HandlerFunc(h.HandleSetCredentialStatus)).ServeHTTP)
}

// HandleStatusList serves a status list token (draft-ietf-oauth-status-list section 8). It negotiates the
// form with Accept: a CWT when the verifier asks for application/statuslist+cwt, as the verifier of an
// mdoc does, and a JWT otherwise.
func (h *openID4VCIHandler) HandleStatusList(w http.ResponseWriter, r *http.Request) {
	if acceptsMediaType(r.Header.Get("Accept"), statuslist.CWTMediaType) {
		token, ttl, err := h.service.StatusListTokenCWT(r.Context(), r.PathValue("id"))
		if err != nil {
			writeOID4VCIError(w, toStatusError(r.Context(), err))
			return
		}
		w.Header().Set("Content-Type", statuslist.CWTMediaType)
		w.Header().Set("Cache-Control", "public, max-age="+strconv.Itoa(int(ttl.Seconds())))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(token) //nolint:gosec // a CWT this issuer signed, served as application/statuslist+cwt
		return
	}
	token, ttl, err := h.service.StatusListToken(r.Context(), r.PathValue("id"))
	if err != nil {
		writeOID4VCIError(w, toStatusError(r.Context(), err))
		return
	}
	w.Header().Set("Content-Type", statuslist.MediaType)
	w.Header().Set("Cache-Control", "public, max-age="+strconv.Itoa(int(ttl.Seconds())))
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, token) //nolint:gosec // a JWT this issuer signed, served as application/statuslist+jwt
}

// acceptsMediaType reports whether an Accept header names mediaType. The default form of a resource stays
// the one a client gets when it sends no Accept or accepts anything.
func acceptsMediaType(accept, mediaType string) bool {
	for _, part := range strings.Split(accept, ",") {
		name, _, _ := strings.Cut(part, ";")
		if strings.EqualFold(strings.TrimSpace(name), mediaType) {
			return true
		}
	}
	return false
}

// HandleListIssuedCredentials lists a user's unexpired issued credentials: GET ?user_id=.
func (h *openID4VCIHandler) HandleListIssuedCredentials(w http.ResponseWriter, r *http.Request) {
	userID := r.URL.Query().Get("user_id")
	if userID == "" {
		writeOID4VCIError(w, oid4vciError{Status: http.StatusBadRequest, Code: errCodeInvalidRequest,
			Description: "user_id is required"})
		return
	}
	creds, err := h.service.ListIssuedCredentials(r.Context(), userID)
	if err != nil {
		writeOID4VCIError(w, toStatusError(r.Context(), err))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	sysutils.WriteSuccessResponse(r.Context(), w, http.StatusOK, issuedCredentialList{Credentials: creds})
}

// HandleSetCredentialStatus revokes, suspends or reinstates an issued credential.
func (h *openID4VCIHandler) HandleSetCredentialStatus(w http.ResponseWriter, r *http.Request) {
	var req statusUpdateRequest
	body, err := io.ReadAll(io.LimitReader(r.Body, maxStatusUpdateBytes))
	if err != nil || json.Unmarshal(body, &req) != nil {
		writeOID4VCIError(w, toStatusError(r.Context(), ErrInvalidStatus))
		return
	}
	updated, err := h.service.SetCredentialStatus(r.Context(), r.PathValue("id"), req.Status)
	if err != nil {
		writeOID4VCIError(w, toStatusError(r.Context(), err))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	sysutils.WriteSuccessResponse(r.Context(), w, http.StatusOK, updated)
}

func toStatusError(ctx context.Context, err error) oid4vciError {
	switch {
	case errors.Is(err, ErrStatusListsDisabled), errors.Is(err, ErrUnknownStatusList),
		errors.Is(err, ErrUnknownCredential):
		return oid4vciError{Status: http.StatusNotFound, Code: "not_found", Description: "Not found"}
	case errors.Is(err, ErrUnknownOfferUser):
		return oid4vciError{Status: http.StatusNotFound, Code: "not_found",
			Description: "The user does not exist or the caller may not manage their credentials"}
	case errors.Is(err, ErrInvalidStatus):
		return oid4vciError{Status: http.StatusBadRequest, Code: errCodeInvalidRequest,
			Description: "status must be valid, invalid or suspended"}
	case errors.Is(err, ErrCredentialRevoked):
		return oid4vciError{Status: http.StatusConflict, Code: errCodeInvalidRequest,
			Description: "A revoked credential cannot be reinstated"}
	default:
		log.GetLogger().Error(ctx, "Failed to serve a credential status request", log.Error(err))
		return oid4vciError{Status: http.StatusInternalServerError, Code: "server_error"}
	}
}
