// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package totp implements authenticator app codes (TOTP, RFC 6238): enrollment and verification.
package totp

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/thunder-id/thunderid/internal/authn/common"
	authnconfig "github.com/thunder-id/thunderid/internal/authn/config"
	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	"github.com/thunder-id/thunderid/internal/entity"
	"github.com/thunder-id/thunderid/internal/entitytype"
	"github.com/thunder-id/thunderid/internal/system/cryptolib"
	"github.com/thunder-id/thunderid/internal/system/log"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
)

// TOTPServiceInterface enrolls authenticator apps and verifies their codes.
type TOTPServiceInterface interface {
	// StartEnrollment generates a secret for a user who has no authenticator app and keeps it pending until
	// the user confirms it with a code.
	StartEnrollment(ctx context.Context, req *EnrollmentStartRequest) (
		*EnrollmentStartData, *tidcommon.ServiceError)
	// FinishEnrollment confirms a pending enrollment with the first code and stores the secret as the user's
	// totp credential.
	FinishEnrollment(ctx context.Context, req *EnrollmentFinishRequest) (
		*common.AuthnResult, *tidcommon.ServiceError)
	// ResumeEnrollment returns the QR data of a pending enrollment again, for the user who started it.
	ResumeEnrollment(ctx context.Context, req *EnrollmentResumeRequest) (
		*EnrollmentStartData, *tidcommon.ServiceError)
	// Verify checks a code for an enrolled user and records its time step, so the code cannot be used again.
	Verify(ctx context.Context, req *VerifyRequest) (*common.AuthnResult, *tidcommon.ServiceError)
	// GetEnrollment reports whether the user has an authenticator app enrolled.
	GetEnrollment(ctx context.Context, userID string) (*Enrollment, *tidcommon.ServiceError)
}

// totpService is the default implementation of TOTPServiceInterface.
type totpService struct {
	entityService     entity.EntityServiceInterface
	entityTypeService entitytype.EntityTypeServiceInterface
	runtimeStore      providers.RuntimeStoreProvider
	crypto            providers.RuntimeCryptoProvider
	// issuer is the name authenticator apps show for the entry.
	issuer string
	// enrollmentValiditySeconds is how long a pending enrollment can be finished.
	enrollmentValiditySeconds int64
	// enrollmentMaxAttempts is how many wrong codes a pending enrollment accepts before it is discarded.
	enrollmentMaxAttempts int
	now                   func() time.Time
	logger                *log.Logger
}

// newTOTPService creates the authenticator app service.
func newTOTPService(entityService entity.EntityServiceInterface,
	entityTypeService entitytype.EntityTypeServiceInterface, runtimeStore providers.RuntimeStoreProvider,
	crypto providers.RuntimeCryptoProvider, cfg authnconfig.Config) TOTPServiceInterface {
	return &totpService{
		entityService:             entityService,
		entityTypeService:         entityTypeService,
		runtimeStore:              runtimeStore,
		crypto:                    crypto,
		issuer:                    resolveIssuer(cfg),
		enrollmentValiditySeconds: int64(cfg.TOTP.EnrollmentValidityPeriodSeconds),
		enrollmentMaxAttempts:     cfg.TOTP.EnrollmentMaxAttempts,
		now:                       time.Now,
		logger:                    log.GetLogger().With(log.String(log.LoggerKeyComponentName, "TOTPService")),
	}
}

// StartEnrollment generates a secret for a user who has no authenticator app and keeps it, encrypted, in the
// runtime store under a random session token until the user confirms it.
func (s *totpService) StartEnrollment(ctx context.Context, req *EnrollmentStartRequest) (
	*EnrollmentStartData, *tidcommon.ServiceError) {
	user, svcErr := s.getUser(ctx, req.UserID)
	if svcErr != nil {
		return nil, svcErr
	}
	enrolled, svcErr := s.readSecret(ctx, req.UserID)
	if svcErr != nil {
		return nil, svcErr
	}
	if enrolled != nil {
		return nil, &ErrorAlreadyEnrolled
	}
	declarative, svcErr := s.isDeclarative(ctx, req.UserID)
	if svcErr != nil {
		return nil, svcErr
	}
	if declarative {
		return nil, &ErrorDeclarativeUser
	}

	secret := generateSecret()
	encrypted, svcErr := s.encrypt(ctx, req.UserID, secret)
	if svcErr != nil {
		return nil, svcErr
	}
	sessionToken := generateSessionToken()
	now := s.now()
	pending, err := json.Marshal(pendingEnrollment{UserID: req.UserID, EncryptedSecret: encrypted,
		StartedAt: now.UnixNano(),
		ExpiresAt: now.Add(time.Duration(s.enrollmentValiditySeconds) * time.Second).UnixMilli(),
		Issuer:    s.issuer})
	if err != nil {
		return nil, s.serverError(ctx, "Failed to marshal the pending enrollment", req.UserID, err)
	}
	if err := s.runtimeStore.Put(ctx, providers.NamespaceTOTPEnrollment, sessionToken, pending,
		s.enrollmentValiditySeconds); err != nil {
		return nil, s.serverError(ctx, "Failed to store the pending enrollment", req.UserID, err)
	}

	return &EnrollmentStartData{
		URI:            buildURI(s.issuer, s.accountName(ctx, user), secret),
		ManualEntryKey: encodeSecret(secret),
		SessionToken:   sessionToken,
		ExpiresIn:      s.enrollmentValiditySeconds,
	}, nil
}

// FinishEnrollment confirms a pending enrollment with the first code. A wrong code counts against the session's
// attempts; the last allowed wrong code discards it. A correct code records its time step, stores the secret
// only if the user holds no totp credential by then, and ends the session.
func (s *totpService) FinishEnrollment(ctx context.Context, req *EnrollmentFinishRequest) (
	*common.AuthnResult, *tidcommon.ServiceError) {
	pending, svcErr := s.readPending(ctx, req.UserID, req.SessionToken)
	if svcErr != nil {
		return nil, svcErr
	}
	if pending == nil || pending.UserID != req.UserID {
		return nil, &ErrorInvalidEnrollmentSession
	}
	secret, svcErr := s.decrypt(ctx, req.UserID, pending.EncryptedSecret)
	if svcErr != nil {
		return nil, svcErr
	}
	// The store returns only unexpired sessions, but the session may expire while it is being read and
	// decrypted, so a code is never accepted for a session past its end.
	if pending.ExpiresAt <= s.now().UnixMilli() {
		return nil, &ErrorInvalidEnrollmentSession
	}

	step, ok := matchCode(secret, req.Code, s.now())
	if !ok {
		return nil, s.countWrongEnrollmentCode(ctx, req.SessionToken, pending)
	}

	// A user who enrolled through another session in the meantime keeps that app. This session records no
	// time step, so it cannot refuse a code of the enrolled app.
	enrolled, svcErr := s.readSecret(ctx, req.UserID)
	if svcErr != nil {
		return nil, svcErr
	}
	if enrolled != nil {
		s.deletePending(ctx, req.SessionToken)
		return nil, &ErrorAlreadyEnrolled
	}

	// The time step is recorded before the secret is stored, so a failure leaves nothing stored and the user
	// can retry with the same session.
	if svcErr := s.advanceTimeStep(ctx, req.UserID, step); svcErr != nil {
		return nil, svcErr
	}
	added, svcErr := s.storeSecret(ctx, req.UserID, pending)
	if svcErr != nil {
		return nil, svcErr
	}
	s.deletePending(ctx, req.SessionToken)
	if !added {
		// Either another enrollment stored an app first, or the user's credentials changed after this one
		// started, as when an administrator removed the app, which ends it.
		if enrolled, svcErr := s.readSecret(ctx, req.UserID); svcErr != nil || enrolled != nil {
			return nil, cmp.Or(svcErr, &ErrorAlreadyEnrolled)
		}
		return nil, &ErrorInvalidEnrollmentSession
	}

	return authnResultFor(req.UserID), nil
}

// ResumeEnrollment returns the QR data of a pending enrollment again, for the user who started it, so a user who
// entered a wrong code keeps the entry they already scanned. It neither counts an attempt nor extends the
// session, and it reports the time the session has left. A user who is already enrolled gets no session back,
// so a finished enrollment never returns its secret again.
func (s *totpService) ResumeEnrollment(ctx context.Context, req *EnrollmentResumeRequest) (
	*EnrollmentStartData, *tidcommon.ServiceError) {
	pending, svcErr := s.readPending(ctx, req.UserID, req.SessionToken)
	if svcErr != nil {
		return nil, svcErr
	}
	if pending == nil || pending.UserID != req.UserID {
		return nil, &ErrorInvalidEnrollmentSession
	}
	left := pending.ExpiresAt - s.now().UnixMilli()
	if left <= 0 {
		return nil, &ErrorInvalidEnrollmentSession
	}
	enrolled, svcErr := s.readSecret(ctx, req.UserID)
	if svcErr != nil {
		return nil, svcErr
	}
	if enrolled != nil {
		s.deletePending(ctx, req.SessionToken)
		return nil, &ErrorInvalidEnrollmentSession
	}
	user, svcErr := s.getUser(ctx, req.UserID)
	if svcErr != nil {
		return nil, svcErr
	}
	secret, svcErr := s.decrypt(ctx, req.UserID, pending.EncryptedSecret)
	if svcErr != nil {
		return nil, svcErr
	}

	return &EnrollmentStartData{
		URI:            buildURI(pending.Issuer, s.accountName(ctx, user), secret),
		ManualEntryKey: encodeSecret(secret),
		SessionToken:   req.SessionToken,
		// Rounded up, so a session that has not ended never reports no time left.
		ExpiresIn: (left + 999) / 1000,
	}, nil
}

// Verify checks a code against the user's secret for the current and previous time step. A code is accepted
// only for a time step later than the last accepted one, and never with the same value as the last accepted
// code. The time step is recorded with a compare-and-set, so concurrent requests with one code cannot both
// succeed. A wrong code and a reused one return the same error.
func (s *totpService) Verify(ctx context.Context, req *VerifyRequest) (
	*common.AuthnResult, *tidcommon.ServiceError) {
	userID, code := req.UserID, req.Code
	stored, svcErr := s.readSecret(ctx, userID)
	if svcErr != nil {
		return nil, svcErr
	}
	if stored == nil {
		return nil, &ErrorNotEnrolled
	}
	secret, svcErr := s.decrypt(ctx, userID, stored.EncryptedSecret)
	if svcErr != nil {
		return nil, svcErr
	}

	step, ok := matchCode(secret, code, s.now())
	if !ok {
		return nil, &ErrorInvalidCode
	}
	for range timeStepWriteAttempts {
		lastStep, revision, err := s.entityService.GetTOTPTimeStep(ctx, userID)
		if err != nil {
			return nil, s.serverError(ctx, "Failed to read the last accepted time step", userID, err)
		}
		if step <= lastStep || isLastAcceptedCode(secret, code, lastStep) {
			return nil, &ErrorInvalidCode
		}
		written, err := s.entityService.SetTOTPTimeStep(ctx, userID, step, revision)
		if err != nil {
			return nil, s.serverError(ctx, "Failed to record the time step", userID, err)
		}
		if written {
			return authnResultFor(userID), nil
		}
	}
	// Another write changed the row on every try, usually an unrelated runtime write. The code is still refused,
	// since one of those writes may have accepted it, but as a server failure, not counted toward the lockout.
	return nil, s.serverError(ctx, "Failed to record the time step", userID,
		errors.New("the runtime row kept changing"))
}

// GetEnrollment reports whether the user has an authenticator app enrolled, and since when, and for a user with
// none, whether one can be set up.
func (s *totpService) GetEnrollment(ctx context.Context, userID string) (*Enrollment, *tidcommon.ServiceError) {
	stored, svcErr := s.readSecret(ctx, userID)
	if svcErr != nil {
		return nil, svcErr
	}
	if stored == nil {
		declarative, svcErr := s.isDeclarative(ctx, userID)
		if svcErr != nil {
			return nil, svcErr
		}
		return &Enrollment{Declarative: declarative}, nil
	}
	return &Enrollment{Enrolled: true, EnrolledAt: stored.EnrolledAt, Issuer: stored.Issuer}, nil
}

// getUser reads the user's profile.
func (s *totpService) getUser(ctx context.Context, userID string) (*providers.Entity, *tidcommon.ServiceError) {
	user, err := s.entityService.GetEntityProfile(ctx, userID)
	if errors.Is(err, entity.ErrEntityNotFound) {
		return nil, &ErrorUserNotFound
	}
	if err != nil {
		return nil, s.serverError(ctx, "Failed to read the user", userID, err)
	}
	return user, nil
}

// isDeclarative reports whether the user is declared in a resource file, whose credentials cannot be changed.
func (s *totpService) isDeclarative(ctx context.Context, userID string) (bool, *tidcommon.ServiceError) {
	declarative, err := s.entityService.IsEntityDeclarative(ctx, userID)
	if err != nil {
		return false, s.serverError(ctx, "Failed to check whether the user is declarative", userID, err)
	}
	return declarative, nil
}

// readSecret returns the user's stored totp credential, or nil when the user has none.
func (s *totpService) readSecret(ctx context.Context, userID string) (*storedSecret, *tidcommon.ServiceError) {
	entries, err := s.entityService.GetCredentialsByType(ctx, userID, authnprovidercm.CredentialTypeTOTP)
	if errors.Is(err, entity.ErrEntityNotFound) {
		return nil, &ErrorUserNotFound
	}
	if err != nil {
		return nil, s.serverError(ctx, "Failed to read the authenticator app credential", userID, err)
	}
	if len(entries) == 0 {
		return nil, nil
	}
	var stored storedSecret
	if err := json.Unmarshal([]byte(entries[0].Value), &stored); err != nil {
		return nil, s.serverError(ctx, "Failed to parse the authenticator app credential", userID, err)
	}
	return &stored, nil
}

// storeSecret stores the pending enrollment's encrypted secret and issuer as the user's totp credential, only if
// the user holds none and their credentials have not changed since the enrollment started, and reports whether
// it did.
func (s *totpService) storeSecret(ctx context.Context, userID string,
	pending *pendingEnrollment) (bool, *tidcommon.ServiceError) {
	value, err := json.Marshal(storedSecret{
		EncryptedSecret: pending.EncryptedSecret,
		Algorithm:       uriAlgorithm,
		Digits:          codeDigits,
		Period:          periodSeconds,
		EnrolledAt:      s.now().UTC().Format(time.RFC3339),
		Issuer:          pending.Issuer,
	})
	if err != nil {
		return false, s.serverError(ctx, "Failed to marshal the authenticator app credential", userID, err)
	}
	entries, err := json.Marshal([]entity.StoredCredential{{Value: string(value)}})
	if err != nil {
		return false, s.serverError(ctx, "Failed to marshal the authenticator app credential", userID, err)
	}
	added, err := s.entityService.AddSystemCredentialIfAbsent(ctx, userID, authnprovidercm.CredentialTypeTOTP,
		entries, time.Unix(0, pending.StartedAt))
	if err != nil {
		return false, s.serverError(ctx, "Failed to store the authenticator app credential", userID, err)
	}
	return added, nil
}

// advanceTimeStep records a time step as the last accepted one, unless a later one is already recorded.
func (s *totpService) advanceTimeStep(ctx context.Context, userID string, step uint64) *tidcommon.ServiceError {
	for range timeStepWriteAttempts {
		lastStep, revision, err := s.entityService.GetTOTPTimeStep(ctx, userID)
		if err != nil {
			return s.serverError(ctx, "Failed to read the last accepted time step", userID, err)
		}
		if step <= lastStep {
			return nil
		}
		written, err := s.entityService.SetTOTPTimeStep(ctx, userID, step, revision)
		if err != nil {
			return s.serverError(ctx, "Failed to record the time step", userID, err)
		}
		if written {
			return nil
		}
	}
	return s.serverError(ctx, "Failed to record the time step", userID, errors.New("the runtime row kept changing"))
}

// readPending returns the pending enrollment of a session token, or nil when it is missing or expired.
func (s *totpService) readPending(ctx context.Context, userID, sessionToken string) (
	*pendingEnrollment, *tidcommon.ServiceError) {
	data, err := s.runtimeStore.Get(ctx, providers.NamespaceTOTPEnrollment, sessionToken)
	if err != nil {
		return nil, s.serverError(ctx, "Failed to read the pending enrollment", userID, err)
	}
	if data == nil {
		return nil, nil
	}
	var pending pendingEnrollment
	if err := json.Unmarshal(data, &pending); err != nil {
		return nil, s.serverError(ctx, "Failed to parse the pending enrollment", userID, err)
	}
	return &pending, nil
}

// countWrongEnrollmentCode counts a wrong code against the pending enrollment and discards the enrollment at
// the attempt limit. The wrong code is reported either way.
func (s *totpService) countWrongEnrollmentCode(ctx context.Context, sessionToken string,
	pending *pendingEnrollment) *tidcommon.ServiceError {
	pending.Attempts++
	if pending.Attempts >= s.enrollmentMaxAttempts {
		s.deletePending(ctx, sessionToken)
		return &ErrorInvalidCode
	}
	data, err := json.Marshal(pending)
	if err != nil {
		return s.serverError(ctx, "Failed to marshal the pending enrollment", pending.UserID, err)
	}
	err = s.runtimeStore.Update(ctx, providers.NamespaceTOTPEnrollment, sessionToken, data)
	if errors.Is(err, providers.ErrRuntimeStoreKeyNotFound) {
		return &ErrorInvalidEnrollmentSession
	}
	if err != nil {
		return s.serverError(ctx, "Failed to update the pending enrollment", pending.UserID, err)
	}
	return &ErrorInvalidCode
}

// deletePending ends a pending enrollment. A failure is logged and not returned: the entry expires anyway.
func (s *totpService) deletePending(ctx context.Context, sessionToken string) {
	if err := s.runtimeStore.Delete(ctx, providers.NamespaceTOTPEnrollment, sessionToken); err != nil {
		s.logger.Warn(ctx, "Failed to delete a pending enrollment; it ends when it expires", log.Error(err))
	}
}

// encrypt encrypts a secret with the server encryption key.
func (s *totpService) encrypt(ctx context.Context, userID string, secret []byte) (
	[]byte, *tidcommon.ServiceError) {
	encrypted, _, err := s.crypto.Encrypt(ctx, nil, string(cryptolib.AlgorithmAESGCM), nil, secret)
	if err != nil {
		return nil, s.serverError(ctx, "Failed to encrypt a secret", userID, err)
	}
	return encrypted, nil
}

// decrypt decrypts a secret with the server encryption key.
func (s *totpService) decrypt(ctx context.Context, userID string, encrypted []byte) (
	[]byte, *tidcommon.ServiceError) {
	secret, err := s.crypto.Decrypt(ctx, nil, string(cryptolib.AlgorithmAESGCM), nil, encrypted)
	if err != nil {
		return nil, s.serverError(ctx, "Failed to decrypt a secret", userID, err)
	}
	return secret, nil
}

// accountName returns the account name the authenticator app shows under the issuer: the user's value for the
// user type's display attribute, or empty when the type has none or the user has no value. The user ID is never
// used, since it tells the user nothing.
func (s *totpService) accountName(ctx context.Context, user *providers.Entity) string {
	paths := entitytype.ResolveDisplayAttributePaths(ctx, entitytype.TypeCategoryUser, []string{user.Type},
		s.entityTypeService, s.logger)
	return sysutils.ExtractDisplayValue(user.Attributes, paths[user.Type])
}

// serverError logs a server failure with the masked user and returns the internal server error.
func (s *totpService) serverError(ctx context.Context, message, userID string, err error) *tidcommon.ServiceError {
	s.logger.Error(ctx, message, log.MaskedString(log.LoggerKeyEntityID, userID), log.Error(err))
	return &tidcommon.InternalServerError
}

// resolveIssuer returns the issuer the authenticator app shows for the entry: the configured one, or the
// product name when it is empty or blank.
func resolveIssuer(cfg authnconfig.Config) string {
	return cmp.Or(strings.TrimSpace(cfg.TOTP.Issuer), cfg.ProductName)
}

// isLastAcceptedCode reports whether a code has the value of the code accepted at the last recorded time
// step. A later time step can produce the same six digits, and that value must not be accepted again.
func isLastAcceptedCode(secret []byte, code string, lastStep uint64) bool {
	return lastStep != 0 && subtle.ConstantTimeCompare([]byte(computeCode(secret, lastStep)), []byte(code)) == 1
}

// generateSessionToken returns a random token that identifies a pending enrollment.
func generateSessionToken() string {
	token := make([]byte, sessionTokenLength)
	_, _ = rand.Read(token)
	return base64.RawURLEncoding.EncodeToString(token)
}

// authnResultFor returns the result of a successful enrollment or verification for a user.
func authnResultFor(userID string) *common.AuthnResult {
	return &common.AuthnResult{
		Token:               map[string]interface{}{common.UserAttributeUserID: userID},
		AuthenticatedClaims: map[string]interface{}{common.UserAttributeUserID: userID},
	}
}
