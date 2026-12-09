// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package flowhandoff

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/error/apierror"
	"github.com/thunder-id/thunderid/internal/system/filter"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// invitationHandler serves the invitation management API.
type invitationHandler struct {
	service FlowHandoffServiceInterface
}

// newInvitationHandler creates an invitation handler.
func newInvitationHandler(service FlowHandoffServiceInterface) *invitationHandler {
	return &invitationHandler{service: service}
}

// HandleListRequest lists invitations.
func (h *invitationHandler) HandleListRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	query := r.URL.Query()
	listFilter, svcErr := parseListFilter(query)
	if svcErr != nil {
		writeError(ctx, w, svcErr)
		return
	}
	var err error
	if v := query.Get("limit"); v != "" {
		if listFilter.Limit, err = strconv.Atoi(v); err != nil || listFilter.Limit <= 0 {
			writeError(ctx, w, ErrorInvalidLimit.WithParams(
				map[string]string{"max": strconv.Itoa(serverconst.MaxPageSize)}))
			return
		}
	}
	if v := query.Get("offset"); v != "" {
		if listFilter.Offset, err = strconv.Atoi(v); err != nil {
			writeError(ctx, w, &ErrorInvalidOffset)
			return
		}
	}

	resp, svcErr := h.service.List(ctx, listFilter)
	if svcErr != nil {
		writeError(ctx, w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, resp)
}

// parseListFilter reads the filter query parameter: ouId eq, status eq and contact.value eq or sw terms joined with
// "and", each at most once.
func parseListFilter(query url.Values) (ListFilter, *tidcommon.ServiceError) {
	var listFilter ListFilter
	if len(query[sysutils.QueryParamFilter]) > 1 {
		return listFilter, &ErrorInvalidFilter
	}
	group, err := filter.ParseFilterParam(query)
	if err != nil {
		return listFilter, &ErrorInvalidFilter
	}
	if group == nil {
		return listFilter, nil
	}
	seen := map[string]bool{}
	for _, clause := range group.Clauses {
		value, ok := clause.Expr.Value.(string)
		value = sysutils.SanitizeString(value)
		attribute, operator := clause.Expr.Attribute, clause.Expr.Operator
		if !ok || value == "" || seen[attribute] ||
			(clause.Connector != "" && clause.Connector != tidcommon.LogicalAnd) {
			return listFilter, &ErrorInvalidFilter
		}
		seen[attribute] = true
		switch {
		case attribute == filter.AttributeOUID && operator == tidcommon.OperatorEq:
			listFilter.OUID = value
		case attribute == filterAttributeStatus && operator == tidcommon.OperatorEq:
			listFilter.Status = Status(value)
		case attribute == filterAttributeContact &&
			(operator == tidcommon.OperatorEq || operator == tidcommon.OperatorSw):
			listFilter.Contact = normalizeContact(value)
			listFilter.ContactPrefix = operator == tidcommon.OperatorSw
			if listFilter.Contact == "" {
				return listFilter, &ErrorInvalidFilter
			}
		default:
			return listFilter, &ErrorInvalidFilter
		}
	}
	return listFilter, nil
}

// HandleGetRequest returns one invitation.
func (h *invitationHandler) HandleGetRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	resp, svcErr := h.service.Get(ctx, sysutils.SanitizeString(r.PathValue("id")))
	if svcErr != nil {
		writeError(ctx, w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, resp)
}

// HandleResendRequest sends an invitation again.
func (h *invitationHandler) HandleResendRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	resp, svcErr := h.service.Resend(ctx, sysutils.SanitizeString(r.PathValue("id")))
	if svcErr != nil {
		writeError(ctx, w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, resp)
}

// HandleRevokeRequest withdraws an invitation.
func (h *invitationHandler) HandleRevokeRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	resp, svcErr := h.service.Revoke(ctx, sysutils.SanitizeString(r.PathValue("id")))
	if svcErr != nil {
		writeError(ctx, w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, resp)
}

// HandleResumeRequest starts the next person's run from a handoff's link. It takes no access token: the link's
// token is the proof.
func (h *invitationHandler) HandleResumeRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	req, err := sysutils.DecodeJSONBody[ResumeRequest](r)
	if err != nil {
		writeError(ctx, w, &ErrorInvitationNotUsable)
		return
	}
	resp, svcErr := h.service.Resume(ctx, sysutils.SanitizeString(r.PathValue("id")), req.Token)
	if svcErr != nil {
		writeError(ctx, w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, resp)
}

// writeError writes a service error as an API error.
func writeError(ctx context.Context, w http.ResponseWriter, svcErr *tidcommon.ServiceError) {
	statusCode := http.StatusInternalServerError
	if svcErr.Type == tidcommon.ClientErrorType {
		switch svcErr.Code {
		case ErrorInvitationNotFound.Code:
			statusCode = http.StatusNotFound
		case ErrorInvitationClosed.Code, ErrorInvitationAlreadyPending.Code, ErrorInvitationNotResendable.Code:
			statusCode = http.StatusConflict
		case ErrorInvitationSentRecently.Code:
			statusCode = http.StatusTooManyRequests
		default:
			statusCode = http.StatusBadRequest
		}
	}
	sysutils.WriteErrorResponse(ctx, w, statusCode, apierror.ErrorResponse{
		Code: svcErr.Code, Message: svcErr.Error, Description: svcErr.ErrorDescription,
	})
}
