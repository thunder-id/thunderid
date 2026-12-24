// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package totp implements authenticator app codes (TOTP, RFC 6238): enrollment and verification.
package totp

import (
	"cmp"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/thunder-id/thunderid/internal/authn/common"
	authnconfig "github.com/thunder-id/thunderid/internal/authn/config"
	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	"github.com/thunder-id/thunderid/internal/entity"
	"github.com/thunder-id/thunderid/internal/entitytype"
	"github.com/thunder-id/thunderid/internal/identitygovernance"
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
	// Authenticate checks a code for an enrolled user and records its time step, so the code cannot be used again.
	Authenticate(ctx context.Context, req *AuthenticationRequest) (*common.AuthnResult, *tidcommon.ServiceError)
	// GetEnrollment reports whether the user has an authenticator app enrolled.
	GetEnrollment(ctx context.Context, entityID string) (*Enrollment, *tidcommon.ServiceError)

	// GetTOTPEnrollment reports, for the entity service, whether the entity has an authenticator app enrolled.
	GetTOTPEnrollment(ctx context.Context, entityID string) (*entity.TOTPEnrollment, error)
	// StartTOTPEnrollment starts, for the entity service, an enrollment kept under the entity rather than a
	// session token, replacing one the entity started before.
	StartTOTPEnrollment(ctx context.Context, entityID string) (*entity.TOTPEnrollmentStart, error)
	// FinishTOTPEnrollment finishes, for the entity service, the enrollment kept under the entity.
	FinishTOTPEnrollment(ctx context.Context, entityID, code string) error
	// DiscardTOTPEnrollment ends, for the entity service, the enrollment kept under the entity.
	DiscardTOTPEnrollment(ctx context.Context, entityID string)
}

// totpService is the default implementation of TOTPServiceInterface.
type totpService struct {
	entityService     entity.EntityServiceInterface
	entityTypeService entitytype.EntityTypeServiceInterface
	runtimeStore      providers.RuntimeStoreProvider
	crypto            providers.RuntimeCryptoProvider
	governance        identitygovernance.IdentityGovernanceServiceInterface
	cfg               authnconfig.TOTPConfig
	now               func() time.Time
	logger            *log.Logger
}

// newTOTPService creates the authenticator app service.
func newTOTPService(entityService entity.EntityServiceInterface,
	entityTypeService entitytype.EntityTypeServiceInterface, runtimeStore providers.RuntimeStoreProvider,
	crypto providers.RuntimeCryptoProvider, governance identitygovernance.IdentityGovernanceServiceInterface,
	cfg authnconfig.TOTPConfig) TOTPServiceInterface {
	return &totpService{
		entityService:     entityService,
		entityTypeService: entityTypeService,
		runtimeStore:      runtimeStore,
		crypto:            crypto,
		governance:        governance,
		cfg:               cfg,
		now:               time.Now,
		logger:            log.GetLogger().With(log.String(log.LoggerKeyComponentName, "TOTPService")),
	}
}

// StartEnrollment generates a secret for a user who has no authenticator app and keeps it, encrypted, in the
// runtime store under a random session token until the user confirms it.
func (s *totpService) StartEnrollment(ctx context.Context, req *EnrollmentStartRequest) (
	*EnrollmentStartData, *tidcommon.ServiceError) {
	sessionToken, err := cryptolib.GenerateSecureToken()
	if err != nil {
		return nil, s.serverError(ctx, "Failed to generate the enrollment session token", req.EntityID, err)
	}
	return s.startEnrollment(ctx, req.EntityID, sessionToken)
}

// FinishEnrollment confirms a pending enrollment with the first code. A wrong code counts against the session's
// attempts; the last allowed wrong code discards it. A correct code records its time step, stores the secret
// only if the user holds no totp credential by then, and ends the session. The hold is checked again, since the
// user can be held after the enrollment started.
func (s *totpService) FinishEnrollment(ctx context.Context, req *EnrollmentFinishRequest) (
	*common.AuthnResult, *tidcommon.ServiceError) {
	if svcErr := s.refuseHeldEnrollment(ctx, req.EntityID); svcErr != nil {
		return nil, svcErr
	}
	pending, svcErr := s.readPending(ctx, req.EntityID, req.SessionToken)
	if svcErr != nil {
		return nil, svcErr
	}
	if pending == nil || pending.EntityID != req.EntityID {
		return nil, &ErrorInvalidEnrollmentSession
	}
	secret, svcErr := s.decrypt(ctx, req.EntityID, pending.EncryptedSecret)
	if svcErr != nil {
		return nil, svcErr
	}
	// The store returns only unexpired sessions, but the session may expire while it is being read and
	// decrypted, so a code is never accepted for a session past its end.
	if !s.now().Before(pending.ExpiresAt) {
		return nil, &ErrorInvalidEnrollmentSession
	}

	step, ok := matchCode(secret, req.Code, s.now())
	if !ok {
		return nil, s.countWrongEnrollmentCode(ctx, req.SessionToken, pending)
	}

	// A user who enrolled through another session in the meantime keeps that app. This session records no
	// time step, so it cannot refuse a code of the enrolled app.
	enrolled, svcErr := s.readSecret(ctx, req.EntityID)
	if svcErr != nil {
		return nil, svcErr
	}
	if enrolled != nil {
		s.deletePending(ctx, req.SessionToken)
		return nil, &ErrorAlreadyEnrolled
	}

	// The time step is recorded before the secret is stored, so a failure leaves nothing stored and the user
	// can retry with the same session. A later time step already recorded needs nothing recorded.
	if _, svcErr := s.recordTimeStep(ctx, req.EntityID, step, nil); svcErr != nil {
		return nil, svcErr
	}
	added, svcErr := s.storeSecret(ctx, req.EntityID, pending)
	if svcErr != nil {
		return nil, svcErr
	}
	s.deletePending(ctx, req.SessionToken)
	if !added {
		// Either another enrollment stored an app first, or the user's credentials changed after this one
		// started, as when an administrator removed the app, which ends it.
		if enrolled, svcErr := s.readSecret(ctx, req.EntityID); svcErr != nil || enrolled != nil {
			return nil, cmp.Or(svcErr, &ErrorAlreadyEnrolled)
		}
		return nil, &ErrorInvalidEnrollmentSession
	}

	return authnResultFor(req.EntityID), nil
}

// ResumeEnrollment returns the QR data of a pending enrollment again, for the user who started it, so a user who
// entered a wrong code keeps the entry they already scanned. It neither counts an attempt nor extends the
// session, and it reports the time the session has left. A user who is already enrolled gets no session back,
// so a finished enrollment never returns its secret again.
func (s *totpService) ResumeEnrollment(ctx context.Context, req *EnrollmentResumeRequest) (
	*EnrollmentStartData, *tidcommon.ServiceError) {
	pending, svcErr := s.readPending(ctx, req.EntityID, req.SessionToken)
	if svcErr != nil {
		return nil, svcErr
	}
	if pending == nil || pending.EntityID != req.EntityID {
		return nil, &ErrorInvalidEnrollmentSession
	}
	left := pending.ExpiresAt.Sub(s.now())
	if left <= 0 {
		return nil, &ErrorInvalidEnrollmentSession
	}
	enrolled, svcErr := s.readSecret(ctx, req.EntityID)
	if svcErr != nil {
		return nil, svcErr
	}
	if enrolled != nil {
		s.deletePending(ctx, req.SessionToken)
		return nil, &ErrorInvalidEnrollmentSession
	}
	profile, svcErr := s.getProfile(ctx, req.EntityID)
	if svcErr != nil {
		return nil, svcErr
	}
	secret, svcErr := s.decrypt(ctx, req.EntityID, pending.EncryptedSecret)
	if svcErr != nil {
		return nil, svcErr
	}

	return &EnrollmentStartData{
		URI:          buildURI(pending.Issuer, s.accountName(ctx, profile), secret),
		Secret:       encodeSecret(secret),
		SessionToken: req.SessionToken,
		// Rounded up, so a session that has not ended never reports no time left.
		ExpiresIn: int64((left + time.Second - 1) / time.Second),
	}, nil
}

// Authenticate checks a code against the user's secret for the current and previous time step. A code is accepted
// only for a time step later than the last accepted one, and never with the same value as the last accepted
// code. The time step is recorded with a compare-and-set, so concurrent requests with one code cannot both
// succeed. A wrong code and a reused one return the same error.
func (s *totpService) Authenticate(ctx context.Context, req *AuthenticationRequest) (
	*common.AuthnResult, *tidcommon.ServiceError) {
	entityID, code := req.EntityID, req.Code
	stored, svcErr := s.readSecret(ctx, entityID)
	if svcErr != nil {
		return nil, svcErr
	}
	if stored == nil {
		return nil, &ErrorNotEnrolled
	}
	secret, svcErr := s.decrypt(ctx, entityID, stored.EncryptedSecret)
	if svcErr != nil {
		return nil, svcErr
	}

	step, ok := matchCode(secret, code, s.now())
	if !ok {
		return nil, &ErrorInvalidCode
	}
	recorded, svcErr := s.recordTimeStep(ctx, entityID, step, func(lastStep uint64) bool {
		return isLastAcceptedCode(secret, code, lastStep)
	})
	if svcErr != nil {
		return nil, svcErr
	}
	if !recorded {
		return nil, &ErrorInvalidCode
	}
	// A removal that completed while the code was checked ends the app the code was checked against.
	current, svcErr := s.readSecret(ctx, entityID)
	if svcErr != nil {
		return nil, svcErr
	}
	if current == nil || !current.EnrolledAt.Equal(stored.EnrolledAt) {
		return nil, &ErrorNotEnrolled
	}
	return authnResultFor(entityID), nil
}

// GetEnrollment reports whether the user has an authenticator app enrolled, and since when.
func (s *totpService) GetEnrollment(ctx context.Context, entityID string) (*Enrollment, *tidcommon.ServiceError) {
	stored, svcErr := s.readSecret(ctx, entityID)
	if svcErr != nil {
		return nil, svcErr
	}
	if stored == nil {
		return &Enrollment{}, nil
	}
	return &Enrollment{Enrolled: true, EnrolledAt: stored.EnrolledAt, Issuer: stored.Issuer}, nil
}

// GetTOTPEnrollment reports whether the entity has an authenticator app enrolled, and since when.
func (s *totpService) GetTOTPEnrollment(ctx context.Context, entityID string) (*entity.TOTPEnrollment, error) {
	enrollment, svcErr := s.GetEnrollment(ctx, entityID)
	if svcErr != nil {
		return nil, entityError(svcErr)
	}
	return &entity.TOTPEnrollment{Enrolled: enrollment.Enrolled, EnrolledAt: enrollment.EnrolledAt}, nil
}

// StartTOTPEnrollment starts an enrollment kept under the entity, so finishing it needs no session token. There is
// one per entity: starting again replaces it, with a new secret and its attempts counted afresh.
func (s *totpService) StartTOTPEnrollment(ctx context.Context, entityID string) (
	*entity.TOTPEnrollmentStart, error) {
	data, svcErr := s.startEnrollment(ctx, entityID, entityEnrollmentKey(entityID))
	if svcErr != nil {
		return nil, entityError(svcErr)
	}
	return &entity.TOTPEnrollmentStart{URI: data.URI, Secret: data.Secret, ExpiresIn: data.ExpiresIn}, nil
}

// FinishTOTPEnrollment finishes the enrollment kept under the entity. A wrong code with attempts left is
// ErrInvalidTOTPCode. The last allowed one discards the enrollment, so it is ErrTOTPEnrollmentEnded, as an
// expired, removed or missing enrollment is.
func (s *totpService) FinishTOTPEnrollment(ctx context.Context, entityID, code string) error {
	key := entityEnrollmentKey(entityID)
	_, svcErr := s.FinishEnrollment(ctx, &EnrollmentFinishRequest{EntityID: entityID, SessionToken: key, Code: code})
	if svcErr == nil {
		return nil
	}
	if svcErr.Code == ErrorInvalidCode.Code {
		pending, readErr := s.readPending(ctx, entityID, key)
		if readErr != nil {
			return entityError(readErr)
		}
		if pending == nil {
			return entity.ErrTOTPEnrollmentEnded
		}
	}
	return entityError(svcErr)
}

// DiscardTOTPEnrollment ends the enrollment kept under the entity, so a code sent for it later finds none.
func (s *totpService) DiscardTOTPEnrollment(ctx context.Context, entityID string) {
	s.deletePending(ctx, entityEnrollmentKey(entityID))
}

// startEnrollment generates a secret for an entity that is not held and has no authenticator app, and keeps it,
// encrypted, in the runtime store under key until the entity confirms it. A pending enrollment already under key
// is replaced.
func (s *totpService) startEnrollment(ctx context.Context, entityID, key string) (
	*EnrollmentStartData, *tidcommon.ServiceError) {
	if svcErr := s.refuseHeldEnrollment(ctx, entityID); svcErr != nil {
		return nil, svcErr
	}
	profile, svcErr := s.getProfile(ctx, entityID)
	if svcErr != nil {
		return nil, svcErr
	}
	enrolled, svcErr := s.readSecret(ctx, entityID)
	if svcErr != nil {
		return nil, svcErr
	}
	if enrolled != nil {
		return nil, &ErrorAlreadyEnrolled
	}
	declarative, svcErr := s.isDeclarative(ctx, entityID)
	if svcErr != nil {
		return nil, svcErr
	}
	if declarative {
		return nil, &ErrorDeclarativeUser
	}

	secret := generateSecret()
	encrypted, svcErr := s.encrypt(ctx, entityID, secret)
	if svcErr != nil {
		return nil, svcErr
	}
	validity := int64(s.cfg.EnrollmentValidityPeriodSeconds)
	now := s.now()
	pending, err := json.Marshal(pendingEnrollment{EntityID: entityID, EncryptedSecret: encrypted,
		StartedAt: now,
		ExpiresAt: now.Add(time.Duration(validity) * time.Second),
		Issuer:    s.cfg.Issuer})
	if err != nil {
		return nil, s.serverError(ctx, "Failed to marshal the pending enrollment", entityID, err)
	}
	if err := s.runtimeStore.Put(ctx, providers.NamespaceTOTPEnrollment, key, pending, validity); err != nil {
		return nil, s.serverError(ctx, "Failed to store the pending enrollment", entityID, err)
	}

	return &EnrollmentStartData{
		URI:          buildURI(s.cfg.Issuer, s.accountName(ctx, profile), secret),
		Secret:       encodeSecret(secret),
		SessionToken: key,
		ExpiresIn:    validity,
	}, nil
}

// refuseHeldEnrollment refuses an enrollment for an entity that is suspended or whose lifespan has ended.
func (s *totpService) refuseHeldEnrollment(ctx context.Context, entityID string) *tidcommon.ServiceError {
	hold, svcErr := s.governance.AccessHold(ctx, entityID)
	if svcErr != nil {
		s.logger.Error(ctx, "Failed to read the access hold", log.MaskedString(log.LoggerKeyEntityID, entityID),
			log.String("errorCode", svcErr.Code))
		return &tidcommon.InternalServerError
	}
	switch hold {
	case providers.AccessRefusalReasonSuspended:
		s.logger.Debug(ctx, "Refused an enrollment for a suspended entity",
			log.MaskedString(log.LoggerKeyEntityID, entityID))
		return &common.ErrorAccountSuspended
	case providers.AccessRefusalReasonExpired:
		s.logger.Debug(ctx, "Refused an enrollment for an entity whose lifespan has ended",
			log.MaskedString(log.LoggerKeyEntityID, entityID))
		return &common.ErrorAccountExpired
	}
	return nil
}

// getProfile reads the entity's profile.
func (s *totpService) getProfile(ctx context.Context, entityID string) (*providers.Entity, *tidcommon.ServiceError) {
	profile, err := s.entityService.GetEntityProfile(ctx, entityID)
	if errors.Is(err, entity.ErrEntityNotFound) {
		return nil, &common.ErrorUserNotFound
	}
	if err != nil {
		return nil, s.serverError(ctx, "Failed to read the entity", entityID, err)
	}
	return profile, nil
}

// isDeclarative reports whether the user is declared in a resource file, whose credentials cannot be changed.
func (s *totpService) isDeclarative(ctx context.Context, entityID string) (bool, *tidcommon.ServiceError) {
	declarative, err := s.entityService.IsEntityDeclarative(ctx, entityID)
	if err != nil {
		return false, s.serverError(ctx, "Failed to check whether the user is declarative", entityID, err)
	}
	return declarative, nil
}

// readSecret returns the user's stored totp credential, or nil when the user has none.
func (s *totpService) readSecret(ctx context.Context, entityID string) (*storedSecret, *tidcommon.ServiceError) {
	entries, err := s.entityService.GetCredentialsByType(ctx, entityID, authnprovidercm.CredentialTypeTOTP)
	if errors.Is(err, entity.ErrEntityNotFound) {
		return nil, &common.ErrorUserNotFound
	}
	if err != nil {
		return nil, s.serverError(ctx, "Failed to read the authenticator app credential", entityID, err)
	}
	if len(entries) == 0 {
		return nil, nil
	}
	var stored storedSecret
	if err := json.Unmarshal([]byte(entries[0].Value), &stored); err != nil {
		return nil, s.serverError(ctx, "Failed to parse the authenticator app credential", entityID, err)
	}
	return &stored, nil
}

// storeSecret stores the pending enrollment's encrypted secret and issuer as the user's totp credential, only if
// the user holds none and their credentials have not changed since the enrollment started, and reports whether
// it did.
func (s *totpService) storeSecret(ctx context.Context, entityID string,
	pending *pendingEnrollment) (bool, *tidcommon.ServiceError) {
	value, err := json.Marshal(storedSecret{
		EncryptedSecret: pending.EncryptedSecret,
		Algorithm:       uriAlgorithm,
		Digits:          codeDigits,
		Period:          periodSeconds,
		EnrolledAt:      s.now().UTC(),
		Issuer:          pending.Issuer,
	})
	if err != nil {
		return false, s.serverError(ctx, "Failed to marshal the authenticator app credential", entityID, err)
	}
	entries, err := json.Marshal([]entity.StoredCredential{{Value: string(value)}})
	if err != nil {
		return false, s.serverError(ctx, "Failed to marshal the authenticator app credential", entityID, err)
	}
	added, err := s.entityService.AddSystemCredentialIfUnchanged(ctx, entityID, authnprovidercm.CredentialTypeTOTP,
		entries, pending.StartedAt)
	if err != nil {
		return false, s.serverError(ctx, "Failed to store the authenticator app credential", entityID, err)
	}
	return added, nil
}

// recordTimeStep records a time step as the last accepted one and reports whether it did. It records nothing
// when the last accepted time step is the same or later, or when reused, if given, reports the code a reuse of
// the last accepted one. The write is a compare-and-set on the recorded time step, so of concurrent requests only
// one records a time step, and the other reads it on its next try.
func (s *totpService) recordTimeStep(ctx context.Context, entityID string, step uint64,
	reused func(lastStep uint64) bool) (bool, *tidcommon.ServiceError) {
	for range timeStepWriteAttempts {
		lastStep, err := s.entityService.GetLastUsedStep(ctx, entityID, providers.AuthenticationMethodTOTP)
		if err != nil {
			return false, s.serverError(ctx, "Failed to read the last accepted time step", entityID, err)
		}
		if step <= lastStep || (reused != nil && reused(lastStep)) {
			return false, nil
		}
		written, err := s.entityService.SetLastUsedStepIfUnchanged(ctx, entityID, providers.AuthenticationMethodTOTP,
			step, lastStep)
		if err != nil {
			return false, s.serverError(ctx, "Failed to record the time step", entityID, err)
		}
		if written {
			return true, nil
		}
	}
	// Another request recorded a time step on every try. It is refused as a server failure, not counted toward
	// the lockout.
	return false, s.serverError(ctx, "Failed to record the time step", entityID,
		errors.New("the recorded time step kept changing"))
}

// readPending returns the pending enrollment of a session token, or nil when it is missing or expired.
func (s *totpService) readPending(ctx context.Context, entityID, sessionToken string) (
	*pendingEnrollment, *tidcommon.ServiceError) {
	data, err := s.runtimeStore.Get(ctx, providers.NamespaceTOTPEnrollment, sessionToken)
	if err != nil {
		return nil, s.serverError(ctx, "Failed to read the pending enrollment", entityID, err)
	}
	if data == nil {
		return nil, nil
	}
	var pending pendingEnrollment
	if err := json.Unmarshal(data, &pending); err != nil {
		return nil, s.serverError(ctx, "Failed to parse the pending enrollment", entityID, err)
	}
	return &pending, nil
}

// countWrongEnrollmentCode counts a wrong code against the pending enrollment and discards the enrollment at
// the attempt limit. The wrong code is reported either way.
func (s *totpService) countWrongEnrollmentCode(ctx context.Context, sessionToken string,
	pending *pendingEnrollment) *tidcommon.ServiceError {
	pending.Attempts++
	if pending.Attempts >= s.cfg.EnrollmentMaxAttempts {
		s.deletePending(ctx, sessionToken)
		return &ErrorInvalidCode
	}
	data, err := json.Marshal(pending)
	if err != nil {
		return s.serverError(ctx, "Failed to marshal the pending enrollment", pending.EntityID, err)
	}
	err = s.runtimeStore.Update(ctx, providers.NamespaceTOTPEnrollment, sessionToken, data)
	if errors.Is(err, providers.ErrRuntimeStoreKeyNotFound) {
		return &ErrorInvalidEnrollmentSession
	}
	if err != nil {
		return s.serverError(ctx, "Failed to update the pending enrollment", pending.EntityID, err)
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
func (s *totpService) encrypt(ctx context.Context, entityID string, secret []byte) (
	[]byte, *tidcommon.ServiceError) {
	encrypted, _, err := s.crypto.Encrypt(ctx, nil, string(cryptolib.AlgorithmAESGCM), nil, secret)
	if err != nil {
		return nil, s.serverError(ctx, "Failed to encrypt a secret", entityID, err)
	}
	return encrypted, nil
}

// decrypt decrypts a secret with the server encryption key.
func (s *totpService) decrypt(ctx context.Context, entityID string, encrypted []byte) (
	[]byte, *tidcommon.ServiceError) {
	secret, err := s.crypto.Decrypt(ctx, nil, string(cryptolib.AlgorithmAESGCM), nil, encrypted)
	if err != nil {
		return nil, s.serverError(ctx, "Failed to decrypt a secret", entityID, err)
	}
	return secret, nil
}

// accountName returns the account name the authenticator app shows under the issuer: the entity's value for its
// type's display attribute, or empty when the type has none or the entity has no value. The ID is never used,
// since it tells the user nothing.
func (s *totpService) accountName(ctx context.Context, profile *providers.Entity) string {
	paths := entitytype.ResolveDisplayAttributePaths(ctx, entitytype.TypeCategory(profile.Category),
		[]string{profile.Type}, s.entityTypeService, s.logger)
	return sysutils.ExtractDisplayValue(profile.Attributes, paths[profile.Type])
}

// serverError logs a server failure with the masked user and returns the internal server error.
func (s *totpService) serverError(ctx context.Context, message, entityID string, err error) *tidcommon.ServiceError {
	s.logger.Error(ctx, message, log.MaskedString(log.LoggerKeyEntityID, entityID), log.Error(err))
	return &tidcommon.InternalServerError
}

// isLastAcceptedCode reports whether a code has the value of the code accepted at the last recorded time
// step. A later time step can produce the same six digits, and that value must not be accepted again.
func isLastAcceptedCode(secret []byte, code string, lastStep uint64) bool {
	return lastStep != 0 && subtle.ConstantTimeCompare([]byte(computeCode(secret, lastStep)), []byte(code)) == 1
}

// authnResultFor returns the result of a successful enrollment or verification for a user.
func authnResultFor(entityID string) *common.AuthnResult {
	return &common.AuthnResult{
		Token:               map[string]interface{}{common.UserAttributeUserID: entityID},
		AuthenticatedClaims: map[string]interface{}{common.UserAttributeUserID: entityID},
	}
}

// entityEnrollmentKey returns the runtime store key of the enrollment kept under an entity.
func entityEnrollmentKey(entityID string) string {
	return entityEnrollmentKeyPrefix + entityID
}

// entityError turns a refusal of this service into the entity service's error for it. The service logs its
// server failures, so any other error is returned as a failure without logging again.
func entityError(svcErr *tidcommon.ServiceError) error {
	switch svcErr.Code {
	case ErrorInvalidCode.Code:
		return entity.ErrInvalidTOTPCode
	case ErrorInvalidEnrollmentSession.Code:
		return entity.ErrTOTPEnrollmentEnded
	case ErrorAlreadyEnrolled.Code:
		return entity.ErrTOTPAlreadyEnrolled
	case common.ErrorUserNotFound.Code:
		return entity.ErrEntityNotFound
	case common.ErrorAccountSuspended.Code:
		return entity.ErrEntitySuspended
	case common.ErrorAccountExpired.Code:
		return entity.ErrEntityExpired
	}
	return fmt.Errorf("authenticator app enrollment failed: %s", svcErr.Code)
}
