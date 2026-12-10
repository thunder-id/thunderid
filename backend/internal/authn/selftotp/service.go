// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package selftotp serves the Self APIs through which a signed-in user reads, sets up and removes their own
// authenticator app. It is part of the Data Plane only, since setups go through the authn provider manager.
package selftotp

import (
	"context"
	"strings"
	"time"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	authncommon "github.com/thunder-id/thunderid/internal/authn/common"
	"github.com/thunder-id/thunderid/internal/authn/totp"
	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	authnprovidermgr "github.com/thunder-id/thunderid/internal/authnprovider/manager"
	"github.com/thunder-id/thunderid/internal/identitygovernance"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/user"
)

const selfTOTPLoggerComponentName = "SelfTOTPService"

// selfTOTPServiceInterface lets a signed-in user read, set up and remove their own authenticator app.
type selfTOTPServiceInterface interface {
	// GetEnrollment reports whether the user has an authenticator app set up, and since when.
	GetEnrollment(ctx context.Context, userID string) (*TOTPEnrollmentResponse, *tidcommon.ServiceError)
	// StartEnrollment starts setting up an authenticator app for a user who signed in recently and has none.
	StartEnrollment(ctx context.Context, userID string) (*TOTPEnrollmentStartResponse, *tidcommon.ServiceError)
	// FinishEnrollment stores the authenticator app of a setup the user started, once its first code matches.
	FinishEnrollment(ctx context.Context, userID string, req TOTPEnrollmentFinishRequest) (
		*TOTPEnrollmentResponse, *tidcommon.ServiceError)
	// RemoveEnrollment removes the authenticator app of a user who signed in recently, without signing them out.
	RemoveEnrollment(ctx context.Context, userID string) *tidcommon.ServiceError
}

// selfTOTPService is the default implementation of selfTOTPServiceInterface. Setups go through the authn
// provider manager, so they are audited as setups in a sign-in flow are.
type selfTOTPService struct {
	userService   user.UserServiceInterface
	totpService   totp.TOTPServiceInterface
	authnProvider providers.AuthnProviderManager
	governance    identitygovernance.IdentityGovernanceServiceInterface
	logger        *log.Logger
}

// newSelfTOTPService creates a selfTOTPService.
func newSelfTOTPService(userService user.UserServiceInterface, totpService totp.TOTPServiceInterface,
	authnProvider providers.AuthnProviderManager,
	governance identitygovernance.IdentityGovernanceServiceInterface) selfTOTPServiceInterface {
	return &selfTOTPService{
		userService:   userService,
		totpService:   totpService,
		authnProvider: authnProvider,
		governance:    governance,
		logger:        log.GetLogger().With(log.String(log.LoggerKeyComponentName, selfTOTPLoggerComponentName)),
	}
}

// GetEnrollment reports whether the user has an authenticator app set up, and since when.
func (s *selfTOTPService) GetEnrollment(ctx context.Context, userID string) (
	*TOTPEnrollmentResponse, *tidcommon.ServiceError) {
	enrollment, svcErr := s.readEnrollment(ctx, userID)
	if svcErr != nil {
		return nil, svcErr
	}
	return &TOTPEnrollmentResponse{Enrolled: enrollment.Enrolled, EnrolledAt: formatEnrolledAt(enrollment)}, nil
}

// StartEnrollment starts setting up an authenticator app for a user who signed in recently, is not held, and
// has no app.
func (s *selfTOTPService) StartEnrollment(ctx context.Context, userID string) (
	*TOTPEnrollmentStartResponse, *tidcommon.ServiceError) {
	if svcErr := security.RequireRecentAuthentication(ctx, getSelfServiceMaxAge()); svcErr != nil {
		return nil, svcErr
	}
	if svcErr := s.refuseHeld(ctx, userID); svcErr != nil {
		return nil, svcErr
	}
	if svcErr := s.refuseUnavailableEnrollment(ctx, userID); svcErr != nil {
		return nil, svcErr
	}

	result, svcErr := s.authnProvider.InitiateEnrollment(ctx, authnprovidercm.CredentialTypeTOTP,
		&totp.EnrollmentStartRequest{EntityID: userID}, nil)
	if svcErr != nil {
		return nil, s.startRefusal(ctx, userID, svcErr)
	}
	data, ok := result.(*totp.EnrollmentStartData)
	if !ok || data == nil {
		s.logger.Error(ctx, "Unexpected result from starting an authenticator app setup",
			log.MaskedString(log.LoggerKeyUserID, userID))
		return nil, &tidcommon.InternalServerError
	}
	s.logger.Debug(ctx, "Authenticator app setup started", log.MaskedString(log.LoggerKeyUserID, userID))
	return &TOTPEnrollmentStartResponse{
		OTPAuthURI:     data.URI,
		ManualEntryKey: data.Secret,
		SessionToken:   data.SessionToken,
		ExpiresIn:      data.ExpiresIn,
	}, nil
}

// FinishEnrollment stores the authenticator app of a setup the user started, once its first code matches. It needs
// no recent sign-in of its own: it finishes only a setup the same user started with one, and the setup expires.
func (s *selfTOTPService) FinishEnrollment(ctx context.Context, userID string,
	req TOTPEnrollmentFinishRequest) (*TOTPEnrollmentResponse, *tidcommon.ServiceError) {
	if strings.TrimSpace(req.SessionToken) == "" || strings.TrimSpace(req.Code) == "" {
		return nil, &user.ErrorInvalidRequestFormat
	}

	credentials := map[string]interface{}{
		authnprovidercm.CredentialTypeTOTP: &totp.EnrollmentFinishRequest{
			EntityID: userID, SessionToken: req.SessionToken, Code: req.Code,
		},
	}
	if _, _, svcErr := s.authnProvider.Enroll(ctx, nil, credentials, nil, nil,
		providers.AuthUser{}); svcErr != nil {
		return nil, s.finishRefusal(ctx, userID, req.SessionToken, svcErr)
	}
	s.logger.Debug(ctx, "Authenticator app set up", log.MaskedString(log.LoggerKeyUserID, userID))

	// The app is stored by now, so a failed read still reports it, rather than have the client set it up again.
	enrollment, svcErr := s.readEnrollment(ctx, userID)
	if svcErr != nil {
		return &TOTPEnrollmentResponse{Enrolled: true}, nil
	}
	return &TOTPEnrollmentResponse{Enrolled: true, EnrolledAt: formatEnrolledAt(enrollment)}, nil
}

// RemoveEnrollment removes the authenticator app of a user who signed in recently. It asks for no current code, so
// a user who lost the device can remove it, and signs no one out; the user's sessions are ended separately. A user
// with no app has nothing to remove, which also succeeds.
func (s *selfTOTPService) RemoveEnrollment(ctx context.Context, userID string) *tidcommon.ServiceError {
	if svcErr := security.RequireRecentAuthentication(ctx, getSelfServiceMaxAge()); svcErr != nil {
		return svcErr
	}
	removed, svcErr := s.userService.RemoveUserSystemCredential(ctx, userID, user.CredentialTypeTOTP)
	if svcErr != nil {
		return svcErr
	}
	if removed {
		s.logger.Debug(ctx, "Authenticator app removed", log.MaskedString(log.LoggerKeyUserID, userID))
	}
	return nil
}

// readEnrollment reads the user's authenticator app enrollment.
func (s *selfTOTPService) readEnrollment(ctx context.Context, userID string) (
	*totp.Enrollment, *tidcommon.ServiceError) {
	enrollment, svcErr := s.totpService.GetEnrollment(ctx, userID)
	if svcErr == nil {
		return enrollment, nil
	}
	if svcErr.Code == authncommon.ErrorUserNotFound.Code {
		return nil, &user.ErrorUserNotFound
	}
	s.logger.Error(ctx, "Failed to read the authenticator app enrollment",
		log.MaskedString(log.LoggerKeyUserID, userID), log.String("errorCode", svcErr.Code))
	return nil, &tidcommon.InternalServerError
}

// refuseUnavailableEnrollment refuses a setup for a user who has an app already.
func (s *selfTOTPService) refuseUnavailableEnrollment(ctx context.Context,
	userID string) *tidcommon.ServiceError {
	enrollment, svcErr := s.readEnrollment(ctx, userID)
	if svcErr != nil {
		return svcErr
	}
	if enrollment.Enrolled {
		return &user.ErrorTOTPAlreadyEnrolled
	}
	return nil
}

// formatEnrolledAt returns the RFC 3339 time the app was set up, empty when none is.
func formatEnrolledAt(enrollment *totp.Enrollment) string {
	if enrollment.EnrolledAt.IsZero() {
		return ""
	}
	return enrollment.EnrolledAt.UTC().Format(time.RFC3339)
}

// refuseHeld refuses a setup for a user who is suspended or whose lifespan has ended.
func (s *selfTOTPService) refuseHeld(ctx context.Context, userID string) *tidcommon.ServiceError {
	hold, svcErr := s.governance.AccessHold(ctx, userID)
	if svcErr != nil {
		s.logger.Error(ctx, "Failed to read the user's access hold",
			log.MaskedString(log.LoggerKeyUserID, userID), log.String("errorCode", svcErr.Code))
		return &tidcommon.InternalServerError
	}
	switch hold {
	case providers.AccessRefusalReasonSuspended:
		return &authncommon.ErrorAccountSuspended
	case providers.AccessRefusalReasonExpired:
		return &authncommon.ErrorAccountExpired
	}
	return nil
}

// finishRefusal turns a refused setup finish into the error for the user. The manager reports a wrong code, an
// ended setup and an app set up meanwhile alike, so the user's enrollment and the setup are read to tell them
// apart.
func (s *selfTOTPService) finishRefusal(ctx context.Context, userID, sessionToken string,
	svcErr *tidcommon.ServiceError) *tidcommon.ServiceError {
	if svcErr.Type != tidcommon.ClientErrorType {
		return &tidcommon.InternalServerError
	}
	switch svcErr.Code {
	case authnprovidermgr.ErrorEnrollmentFailed.Code:
		return s.wrongCodeOrEndedSetup(ctx, userID, sessionToken)
	case authnprovidermgr.ErrorAccountSuspended.Code:
		return &authncommon.ErrorAccountSuspended
	case authnprovidermgr.ErrorUserNotFound.Code:
		return &user.ErrorUserNotFound
	case authnprovidermgr.ErrorInvalidRequest.Code:
		enrollment, readErr := s.readEnrollment(ctx, userID)
		if readErr != nil {
			return readErr
		}
		if enrollment.Enrolled {
			return &user.ErrorTOTPAlreadyEnrolled
		}
		return &user.ErrorInvalidTOTPEnrollmentSession
	}
	s.logger.Error(ctx, "Authenticator app setup finish refused for an unknown reason",
		log.MaskedString(log.LoggerKeyUserID, userID), log.String("errorCode", svcErr.Code))
	return &tidcommon.InternalServerError
}

// wrongCodeOrEndedSetup names a refused finish that was not for an app set up meanwhile: a wrong code while the
// setup can still be finished, or an ended setup, as after the last allowed wrong code.
func (s *selfTOTPService) wrongCodeOrEndedSetup(ctx context.Context, userID,
	sessionToken string) *tidcommon.ServiceError {
	enrollment, svcErr := s.readEnrollment(ctx, userID)
	if svcErr != nil {
		return svcErr
	}
	if enrollment.Enrolled {
		return &user.ErrorTOTPAlreadyEnrolled
	}
	_, svcErr = s.totpService.ResumeEnrollment(ctx,
		&totp.EnrollmentResumeRequest{EntityID: userID, SessionToken: sessionToken})
	if svcErr == nil {
		return &user.ErrorInvalidTOTPCode
	}
	if svcErr.Code == totp.ErrorInvalidEnrollmentSession.Code {
		return &user.ErrorInvalidTOTPEnrollmentSession
	}
	s.logger.Error(ctx, "Failed to read the authenticator app setup",
		log.MaskedString(log.LoggerKeyUserID, userID), log.String("errorCode", svcErr.Code))
	return &tidcommon.InternalServerError
}

// startRefusal turns a refused setup into the error for the user, as when another setup finished after the user's
// state was checked.
func (s *selfTOTPService) startRefusal(ctx context.Context, userID string,
	svcErr *tidcommon.ServiceError) *tidcommon.ServiceError {
	if svcErr.Type != tidcommon.ClientErrorType {
		return &tidcommon.InternalServerError
	}
	switch svcErr.Code {
	case authnprovidermgr.ErrorAccountSuspended.Code:
		return &authncommon.ErrorAccountSuspended
	case authnprovidercm.ErrorCodeAlreadyEnrolled:
		return &user.ErrorTOTPAlreadyEnrolled
	case authnprovidercm.ErrorCodeCredentialsReadOnly:
		return &user.ErrorCannotModifyDeclarativeResource
	}
	s.logger.Error(ctx, "Authenticator app setup refused for an unknown reason",
		log.MaskedString(log.LoggerKeyUserID, userID), log.String("errorCode", svcErr.Code))
	return &tidcommon.InternalServerError
}
