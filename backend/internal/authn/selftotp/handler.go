// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package selftotp

import (
	"context"
	"errors"
	"net/http"
	"strings"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	authncommon "github.com/thunder-id/thunderid/internal/authn/common"
	"github.com/thunder-id/thunderid/internal/system/error/apierror"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/security"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
	"github.com/thunder-id/thunderid/internal/user"
)

const selfTOTPHandlerLoggerComponentName = "SelfTOTPHandler"

// selfTOTPHandler serves the routes through which a signed-in user manages their own authenticator app. They act
// only on the user the access token names.
type selfTOTPHandler struct {
	service selfTOTPServiceInterface
}

// newSelfTOTPHandler creates a selfTOTPHandler.
func newSelfTOTPHandler(service selfTOTPServiceInterface) *selfTOTPHandler {
	return &selfTOTPHandler{service: service}
}

// HandleGetRequest reports whether the user has an authenticator app set up.
func (h *selfTOTPHandler) HandleGetRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	userID, ok := selfTOTPUserID(ctx, w)
	if !ok {
		return
	}

	enrollment, svcErr := h.service.GetEnrollment(ctx, userID)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, enrollment)
}

// HandleRegisterStartRequest starts setting up an authenticator app for the user.
func (h *selfTOTPHandler) HandleRegisterStartRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, selfTOTPHandlerLoggerComponentName))
	userID, ok := selfTOTPUserID(ctx, w)
	if !ok {
		return
	}

	setup, svcErr := h.service.StartEnrollment(ctx, userID)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK, setup)
	logger.Debug(ctx, "Authenticator app setup response sent", log.MaskedString(log.LoggerKeyUserID, userID))
}

// HandleRegisterFinishRequest finishes setting up an authenticator app with the first code the app shows.
func (h *selfTOTPHandler) HandleRegisterFinishRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, selfTOTPHandlerLoggerComponentName))
	userID, ok := selfTOTPUserID(ctx, w)
	if !ok {
		return
	}

	finishRequest, err := sysutils.DecodeJSONBody[TOTPEnrollmentFinishRequest](r)
	if err != nil {
		var valErr *sysutils.ValidationError
		if errors.As(err, &valErr) {
			sysutils.WriteStructuredErrorResponse(w, http.StatusBadRequest, "Validation Failed", valErr.Errors)
			return
		}
		handleError(ctx, w, &user.ErrorInvalidRequestFormat)
		return
	}
	if finishRequest == nil {
		handleError(ctx, w, &user.ErrorInvalidRequestFormat)
		return
	}

	enrollment, svcErr := h.service.FinishEnrollment(ctx, userID, *finishRequest)
	if svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusCreated, enrollment)
	logger.Debug(ctx, "Authenticator app setup finish response sent", log.MaskedString(log.LoggerKeyUserID, userID))
}

// HandleDeleteRequest removes the user's authenticator app.
func (h *selfTOTPHandler) HandleDeleteRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, selfTOTPHandlerLoggerComponentName))
	userID, ok := selfTOTPUserID(ctx, w)
	if !ok {
		return
	}

	if svcErr := h.service.RemoveEnrollment(ctx, userID); svcErr != nil {
		handleError(ctx, w, svcErr)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusNoContent, nil)
	logger.Debug(ctx, "Authenticator app removal response sent", log.MaskedString(log.LoggerKeyUserID, userID))
}

// selfTOTPUserID returns the user the access token names. It writes the error response and returns false when
// the token names no user or is delegated, since a user's credentials change only with their own token.
func selfTOTPUserID(ctx context.Context, w http.ResponseWriter) (string, bool) {
	userID := security.GetSubject(ctx)
	if strings.TrimSpace(userID) == "" {
		handleError(ctx, w, &user.ErrorAuthenticationFailed)
		return "", false
	}
	if security.IsDelegated(ctx) {
		handleError(ctx, w, &user.ErrorDelegatedTokenNotAllowed)
		return "", false
	}
	return userID, true
}

// handleError writes the response for a service error. The errors come from this package's service, the user
// service's checks of a credential change, and the recent sign-in check.
func handleError(ctx context.Context, w http.ResponseWriter, svcErr *tidcommon.ServiceError) {
	statusCode := http.StatusInternalServerError
	if svcErr.Type == tidcommon.ClientErrorType {
		switch svcErr.Code {
		case user.ErrorUserNotFound.Code:
			statusCode = http.StatusNotFound
		case user.ErrorTOTPAlreadyEnrolled.Code:
			statusCode = http.StatusConflict
		case user.ErrorAuthenticationFailed.Code:
			statusCode = http.StatusUnauthorized
		case apierror.ErrRecentAuthenticationRequired.Code:
			security.SetAuthenticationAgeChallenge(w, svcErr.ErrorDescription.Params[apierror.ErrorParamMaxAge])
			statusCode = http.StatusUnauthorized
		case tidcommon.ErrorUnauthorized.Code, user.ErrorSharedUserReadOnly.Code,
			user.ErrorDelegatedTokenNotAllowed.Code, authncommon.ErrorAccountSuspended.Code,
			authncommon.ErrorAccountExpired.Code:
			statusCode = http.StatusForbidden
		default:
			statusCode = http.StatusBadRequest
		}
	}
	sysutils.WriteErrorResponse(ctx, w, statusCode, apierror.ErrorResponse{
		Code:        svcErr.Code,
		Message:     svcErr.Error,
		Description: svcErr.ErrorDescription,
	})
}
