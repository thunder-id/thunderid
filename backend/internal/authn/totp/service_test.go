// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package totp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/thunder-id/thunderid/internal/authn/common"
	authnconfig "github.com/thunder-id/thunderid/internal/authn/config"
	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	"github.com/thunder-id/thunderid/internal/entity"
	"github.com/thunder-id/thunderid/internal/entitytype"
	"github.com/thunder-id/thunderid/tests/mocks/crypto/cryptomock"
	"github.com/thunder-id/thunderid/tests/mocks/entitymock"
	"github.com/thunder-id/thunderid/tests/mocks/entitytypemock"
	"github.com/thunder-id/thunderid/tests/mocks/runtimestoreprovidermock"
)

const (
	testUserID       = "user-1"
	testSessionToken = "session-1"
	// testValiditySeconds and testMaxAttempts differ from the defaults, so a test shows the configured value
	// is the one used.
	testValiditySeconds = 600
	testMaxAttempts     = 3
	// testEnrolledIssuer differs from the configured issuer, Acme ID, so a test shows the issuer an enrollment
	// started with is the one kept.
	testEnrolledIssuer = "Acme Store"
	// testCollidingStep and the step after it produce the same code, testCollidingCode, for rfcSecret.
	testCollidingStep = uint64(910737)
	testCollidingCode = "911617"
)

// encryptedPrefix marks a value the fake crypto provider encrypted.
var encryptedPrefix = []byte("enc:")

type ServiceTestSuite struct {
	suite.Suite
	ctx          context.Context
	entities     *entitymock.EntityServiceInterfaceMock
	entityTypes  *entitytypemock.EntityTypeServiceInterfaceMock
	runtimeStore *runtimestoreprovidermock.RuntimeStoreProviderMock
	crypto       *cryptomock.RuntimeCryptoProviderMock
	svc          *totpService
	now          time.Time
	testErr      error
}

func TestServiceTestSuite(t *testing.T) {
	suite.Run(t, new(ServiceTestSuite))
}

func (s *ServiceTestSuite) SetupTest() {
	s.ctx = context.Background()
	s.entities = entitymock.NewEntityServiceInterfaceMock(s.T())
	s.entityTypes = entitytypemock.NewEntityTypeServiceInterfaceMock(s.T())
	s.runtimeStore = runtimestoreprovidermock.NewRuntimeStoreProviderMock(s.T())
	s.crypto = cryptomock.NewRuntimeCryptoProviderMock(s.T())
	s.svc, _ = newTOTPService(s.entities, s.entityTypes, s.runtimeStore, s.crypto, authnconfig.Config{
		ProductName: "Acme ID",
		TOTP: authnconfig.TOTPConfig{
			EnrollmentValidityPeriodSeconds: testValiditySeconds,
			EnrollmentMaxAttempts:           testMaxAttempts,
		},
	}).(*totpService)
	s.now = time.Unix(1111111111, 0)
	s.svc.now = func() time.Time { return s.now }
	s.testErr = errors.New("store error")
}

// fakeCrypto makes encryption reversible: it prefixes the content, and decryption removes the prefix.
func (s *ServiceTestSuite) fakeCrypto() {
	s.crypto.On("Encrypt", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(func(_ context.Context, _ *providers.KeyRef, _ string, _ map[string]interface{},
			content []byte) ([]byte, *providers.CryptoDetails, error) {
			return append(append([]byte{}, encryptedPrefix...), content...), nil, nil
		}).Maybe()
	s.crypto.On("Decrypt", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(func(_ context.Context, _ *providers.KeyRef, _ string, _ map[string]interface{},
			content []byte) ([]byte, error) {
			return bytes.TrimPrefix(content, encryptedPrefix), nil
		}).Maybe()
}

func (s *ServiceTestSuite) user() *providers.Entity {
	return &providers.Entity{ID: testUserID, Category: providers.EntityCategoryUser, Type: "employee",
		Attributes: json.RawMessage(`{"username":"alice@example.com"}`)}
}

// enrolled makes the user hold a totp credential for rfcSecret.
func (s *ServiceTestSuite) enrolled() {
	value, err := json.Marshal(storedSecret{EncryptedSecret: append(append([]byte{}, encryptedPrefix...),
		rfcSecret...), Algorithm: "SHA1", Digits: 6, Period: 30, EnrolledAt: "2026-11-20T08:15:00Z",
		Issuer: testEnrolledIssuer})
	s.Require().NoError(err)
	s.entities.On("GetCredentialsByType", mock.Anything, testUserID, authnprovidercm.CredentialTypeTOTP).
		Return([]entity.StoredCredential{{Value: string(value)}}, nil).Maybe()
}

func (s *ServiceTestSuite) notEnrolled() {
	s.entities.On("GetCredentialsByType", mock.Anything, testUserID, authnprovidercm.CredentialTypeTOTP).
		Return([]entity.StoredCredential{}, nil).Maybe()
}

// declarative makes the user declared in a resource file, or not.
func (s *ServiceTestSuite) declarative(declarative bool) {
	s.entities.On("IsEntityDeclarative", mock.Anything, testUserID).Return(declarative, nil).Once()
}

// pending stores a pending enrollment of rfcSecret for the user, started now under testEnrolledIssuer, with the
// given wrong attempts so far.
func (s *ServiceTestSuite) pending(userID string, attempts int) {
	data, err := json.Marshal(pendingEnrollment{UserID: userID,
		EncryptedSecret: append(append([]byte{}, encryptedPrefix...), rfcSecret...), Attempts: attempts,
		StartedAt: s.now.Add(-time.Minute).UnixNano(),
		ExpiresAt: s.now.Add(testValiditySeconds * time.Second).UnixMilli(), Issuer: testEnrolledIssuer})
	s.Require().NoError(err)
	s.runtimeStore.On("Get", mock.Anything, providers.NamespaceTOTPEnrollment, testSessionToken).
		Return(data, nil).Once()
}

func (s *ServiceTestSuite) currentCode() string {
	return computeCode(rfcSecret, timeStep(s.now))
}

func (s *ServiceTestSuite) assertUserResult(result *common.AuthnResult) {
	s.Require().NotNil(result)
	s.Equal(testUserID, result.Token[common.UserAttributeUserID])
	s.Equal(testUserID, result.AuthenticatedClaims[common.UserAttributeUserID])
}

func (s *ServiceTestSuite) TestStartEnrollment() {
	// A start partway through a second, so the recorded end keeps the whole lifetime.
	s.now = s.now.Add(900 * time.Millisecond)
	s.fakeCrypto()
	s.notEnrolled()
	s.declarative(false)
	s.entities.On("GetEntityProfile", mock.Anything, testUserID).Return(s.user(), nil).Once()
	s.entityTypes.On("GetDisplayAttributesByHandles", mock.Anything, entitytype.TypeCategoryUser,
		[]string{"employee"}).Return(map[string]string{"employee": "username"}, nil).Once()
	var stored []byte
	s.runtimeStore.On("Put", mock.Anything, providers.NamespaceTOTPEnrollment, mock.AnythingOfType("string"),
		mock.Anything, int64(testValiditySeconds)).
		Run(func(args mock.Arguments) { stored, _ = args.Get(3).([]byte) }).Return(nil).Once()

	data, svcErr := s.svc.StartEnrollment(s.ctx, &EnrollmentStartRequest{UserID: testUserID})

	s.Require().Nil(svcErr)
	s.Equal(int64(testValiditySeconds), data.ExpiresIn)
	s.NotEmpty(data.SessionToken)
	s.True(strings.HasPrefix(data.URI, "otpauth://totp/Acme%20ID:alice%40example.com?secret="+
		data.ManualEntryKey+"&issuer=Acme%20ID&"), data.URI)

	var pending pendingEnrollment
	s.Require().NoError(json.Unmarshal(stored, &pending))
	s.Equal(testUserID, pending.UserID)
	s.Zero(pending.Attempts)
	s.Equal(s.now.UnixNano(), pending.StartedAt, "the start is kept, so a later credential change ends it")
	s.Equal(s.now.UnixMilli()+testValiditySeconds*1000, pending.ExpiresAt)
	s.Equal("Acme ID", pending.Issuer, "the issuer the QR code shows is kept with the enrollment")
	s.True(bytes.HasPrefix(pending.EncryptedSecret, encryptedPrefix), "the pending secret is stored encrypted")
	secret := bytes.TrimPrefix(pending.EncryptedSecret, encryptedPrefix)
	s.Len(secret, secretLength)
	s.Equal(encodeSecret(secret), data.ManualEntryKey, "the key shown is the secret kept pending")
}

// Without a display value, the entry is labeled with the issuer alone, never the user ID.
func (s *ServiceTestSuite) TestStartEnrollmentLabelsTheIssuerAloneWithoutADisplayValue() {
	s.fakeCrypto()
	s.notEnrolled()
	user := s.user()
	user.Attributes = json.RawMessage(`{}`)
	s.declarative(false)
	s.entities.On("GetEntityProfile", mock.Anything, testUserID).Return(user, nil).Once()
	s.entityTypes.On("GetDisplayAttributesByHandles", mock.Anything, mock.Anything, mock.Anything).
		Return(map[string]string{"employee": "username"}, nil).Once()
	s.runtimeStore.On("Put", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil).Once()

	data, svcErr := s.svc.StartEnrollment(s.ctx, &EnrollmentStartRequest{UserID: testUserID})

	s.Require().Nil(svcErr)
	s.True(strings.HasPrefix(data.URI, "otpauth://totp/Acme%20ID?secret="), data.URI)
	s.NotContains(data.URI, testUserID)
}

// A user type with no display attribute also gets the issuer alone.
func (s *ServiceTestSuite) TestStartEnrollmentLabelsTheIssuerAloneWithoutADisplayAttribute() {
	s.fakeCrypto()
	s.notEnrolled()
	s.declarative(false)
	s.entities.On("GetEntityProfile", mock.Anything, testUserID).Return(s.user(), nil).Once()
	s.entityTypes.On("GetDisplayAttributesByHandles", mock.Anything, mock.Anything, mock.Anything).
		Return(map[string]string{}, nil).Once()
	s.runtimeStore.On("Put", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil).Once()

	data, svcErr := s.svc.StartEnrollment(s.ctx, &EnrollmentStartRequest{UserID: testUserID})

	s.Require().Nil(svcErr)
	s.True(strings.HasPrefix(data.URI, "otpauth://totp/Acme%20ID?secret="), data.URI)
	s.NotContains(data.URI, testUserID)
}

func (s *ServiceTestSuite) TestStartEnrollmentRefusals() {
	s.Run("unknown user", func() {
		s.SetupTest()
		s.entities.On("GetEntityProfile", mock.Anything, testUserID).Return(nil, entity.ErrEntityNotFound).Once()
		_, svcErr := s.svc.StartEnrollment(s.ctx, &EnrollmentStartRequest{UserID: testUserID})
		s.Equal(ErrorUserNotFound.Code, svcErr.Code)
	})
	s.Run("already enrolled", func() {
		s.SetupTest()
		s.enrolled()
		s.entities.On("GetEntityProfile", mock.Anything, testUserID).Return(s.user(), nil).Once()
		_, svcErr := s.svc.StartEnrollment(s.ctx, &EnrollmentStartRequest{UserID: testUserID})
		s.Equal(ErrorAlreadyEnrolled.Code, svcErr.Code)
	})
	// A user declared in a resource file gets no QR code, since the app could never be stored.
	s.Run("declarative user", func() {
		s.SetupTest()
		s.notEnrolled()
		s.declarative(true)
		s.entities.On("GetEntityProfile", mock.Anything, testUserID).Return(s.user(), nil).Once()
		data, svcErr := s.svc.StartEnrollment(s.ctx, &EnrollmentStartRequest{UserID: testUserID})
		s.Nil(data)
		s.Equal(ErrorDeclarativeUser.Code, svcErr.Code)
		s.runtimeStore.AssertNotCalled(s.T(), "Put", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
			mock.Anything)
	})
}

func (s *ServiceTestSuite) TestStartEnrollmentServerFailures() {
	for name, arrange := range map[string]func(){
		"profile read": func() {
			s.entities.On("GetEntityProfile", mock.Anything, testUserID).Return(nil, s.testErr).Once()
		},
		"credential read": func() {
			s.entities.On("GetEntityProfile", mock.Anything, testUserID).Return(s.user(), nil).Once()
			s.entities.On("GetCredentialsByType", mock.Anything, testUserID, mock.Anything).
				Return(nil, s.testErr).Once()
		},
		"declarative check": func() {
			s.entities.On("GetEntityProfile", mock.Anything, testUserID).Return(s.user(), nil).Once()
			s.notEnrolled()
			s.entities.On("IsEntityDeclarative", mock.Anything, testUserID).Return(false, s.testErr).Once()
		},
		"encryption": func() {
			s.entities.On("GetEntityProfile", mock.Anything, testUserID).Return(s.user(), nil).Once()
			s.notEnrolled()
			s.declarative(false)
			s.crypto.On("Encrypt", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Return(nil, nil, s.testErr).Once()
		},
		"pending write": func() {
			s.fakeCrypto()
			s.entities.On("GetEntityProfile", mock.Anything, testUserID).Return(s.user(), nil).Once()
			s.notEnrolled()
			s.declarative(false)
			s.runtimeStore.On("Put", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Return(s.testErr).Once()
		},
	} {
		s.Run(name, func() {
			s.SetupTest()
			arrange()
			data, svcErr := s.svc.StartEnrollment(s.ctx, &EnrollmentStartRequest{UserID: testUserID})
			s.Nil(data)
			s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
		})
	}
}

func (s *ServiceTestSuite) TestFinishEnrollment() {
	s.fakeCrypto()
	s.pending(testUserID, 0)
	s.notEnrolled()
	step := timeStep(s.now)
	revision := int64(3)
	s.entities.On("GetTOTPTimeStep", mock.Anything, testUserID).Return(uint64(0), revision, nil).Once()
	s.entities.On("SetTOTPTimeStep", mock.Anything, testUserID, step, revision).Return(true, nil).Once()
	var stored json.RawMessage
	s.entities.On("AddSystemCredentialIfAbsent", mock.Anything, testUserID, authnprovidercm.CredentialTypeTOTP,
		mock.Anything, s.now.Add(-time.Minute)).
		Run(func(args mock.Arguments) { stored, _ = args.Get(3).(json.RawMessage) }).
		Return(true, nil).Once()
	s.runtimeStore.On("Delete", mock.Anything, providers.NamespaceTOTPEnrollment, testSessionToken).
		Return(nil).Once()

	result, svcErr := s.svc.FinishEnrollment(s.ctx, &EnrollmentFinishRequest{UserID: testUserID,
		SessionToken: testSessionToken, Code: s.currentCode()})

	s.Require().Nil(svcErr)
	s.assertUserResult(result)
	var entries []entity.StoredCredential
	s.Require().NoError(json.Unmarshal(stored, &entries))
	s.Require().Len(entries, 1)
	var secret storedSecret
	s.Require().NoError(json.Unmarshal([]byte(entries[0].Value), &secret))
	s.Equal(append(append([]byte{}, encryptedPrefix...), rfcSecret...), secret.EncryptedSecret,
		"the stored secret is the encrypted pending secret")
	s.Equal(storedSecret{EncryptedSecret: secret.EncryptedSecret, Algorithm: "SHA1", Digits: 6, Period: 30,
		EnrolledAt: "2005-03-18T01:58:31Z", Issuer: testEnrolledIssuer}, secret,
		"the credential keeps the issuer the enrollment started with")
}

// An enrollment started partway through a second can be finished until the end of its whole lifetime.
func (s *ServiceTestSuite) TestFinishEnrollmentLastsTheWholeLifetime() {
	s.now = s.now.Add(900 * time.Millisecond)
	s.fakeCrypto()
	s.pending(testUserID, 0)
	s.notEnrolled()
	s.now = s.now.Add(testValiditySeconds*time.Second - time.Millisecond)
	s.entities.On("GetTOTPTimeStep", mock.Anything, testUserID).Return(timeStep(s.now), int64(3), nil).Once()
	s.entities.On("AddSystemCredentialIfAbsent", mock.Anything, testUserID, mock.Anything, mock.Anything,
		mock.Anything).
		Return(true, nil).Once()
	s.runtimeStore.On("Delete", mock.Anything, mock.Anything, mock.Anything).Return(nil).Once()

	_, svcErr := s.svc.FinishEnrollment(s.ctx, &EnrollmentFinishRequest{UserID: testUserID,
		SessionToken: testSessionToken, Code: s.currentCode()})

	s.Nil(svcErr)
}

// A later time step already recorded, for example by an earlier enrollment, is kept.
func (s *ServiceTestSuite) TestFinishEnrollmentKeepsALaterRecordedStep() {
	s.fakeCrypto()
	s.pending(testUserID, 0)
	s.notEnrolled()
	s.entities.On("GetTOTPTimeStep", mock.Anything, testUserID).Return(timeStep(s.now)+1, int64(3), nil).Once()
	s.entities.On("AddSystemCredentialIfAbsent", mock.Anything, testUserID, mock.Anything, mock.Anything,
		mock.Anything).
		Return(true, nil).Once()
	s.runtimeStore.On("Delete", mock.Anything, mock.Anything, mock.Anything).Return(nil).Once()

	_, svcErr := s.svc.FinishEnrollment(s.ctx, &EnrollmentFinishRequest{UserID: testUserID,
		SessionToken: testSessionToken, Code: s.currentCode()})

	s.Require().Nil(svcErr)
	s.entities.AssertNotCalled(s.T(), "SetTOTPTimeStep", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// When the conditional write stores nothing, the user's app decides the answer: an app another enrollment stored
// first keeps it, and no app means the user's credentials changed after this enrollment started, as when an
// administrator removed the app, which ends it. Either way the session is gone.
func (s *ServiceTestSuite) TestFinishEnrollmentThatStoresNothing() {
	enrolledApp, err := json.Marshal(storedSecret{EncryptedSecret: []byte("other"), Issuer: testEnrolledIssuer})
	s.Require().NoError(err)
	for name, tc := range map[string]struct {
		afterWrite []entity.StoredCredential
		readErr    error
		want       string
	}{
		"another enrollment finished first": {afterWrite: []entity.StoredCredential{{Value: string(enrolledApp)}},
			want: ErrorAlreadyEnrolled.Code},
		"credentials changed after the start": {afterWrite: []entity.StoredCredential{},
			want: ErrorInvalidEnrollmentSession.Code},
		"app read fails": {readErr: s.testErr, want: tidcommon.InternalServerError.Code},
	} {
		s.Run(name, func() {
			s.SetupTest()
			s.fakeCrypto()
			s.pending(testUserID, 0)
			s.entities.On("GetCredentialsByType", mock.Anything, testUserID, authnprovidercm.CredentialTypeTOTP).
				Return([]entity.StoredCredential{}, nil).Once()
			s.entities.On("GetTOTPTimeStep", mock.Anything, testUserID).Return(uint64(0), int64(3), nil).Once()
			s.entities.On("SetTOTPTimeStep", mock.Anything, testUserID, mock.Anything, mock.Anything).
				Return(true, nil).Once()
			s.entities.On("AddSystemCredentialIfAbsent", mock.Anything, testUserID, mock.Anything, mock.Anything,
				mock.Anything).Return(false, nil).Once()
			s.entities.On("GetCredentialsByType", mock.Anything, testUserID, authnprovidercm.CredentialTypeTOTP).
				Return(tc.afterWrite, tc.readErr).Once()
			s.runtimeStore.On("Delete", mock.Anything, providers.NamespaceTOTPEnrollment, testSessionToken).
				Return(nil).Once()

			result, svcErr := s.svc.FinishEnrollment(s.ctx, &EnrollmentFinishRequest{UserID: testUserID,
				SessionToken: testSessionToken, Code: s.currentCode()})

			s.Nil(result)
			s.Require().NotNil(svcErr)
			s.Equal(tc.want, svcErr.Code)
		})
	}
}

func (s *ServiceTestSuite) TestFinishEnrollmentWhenAlreadyEnrolled() {
	s.fakeCrypto()
	s.pending(testUserID, 0)
	s.enrolled()
	s.runtimeStore.On("Delete", mock.Anything, providers.NamespaceTOTPEnrollment, testSessionToken).
		Return(nil).Once()

	result, svcErr := s.svc.FinishEnrollment(s.ctx, &EnrollmentFinishRequest{UserID: testUserID,
		SessionToken: testSessionToken, Code: s.currentCode()})

	s.Nil(result)
	s.Equal(ErrorAlreadyEnrolled.Code, svcErr.Code)
	s.entities.AssertNotCalled(s.T(), "GetTOTPTimeStep", mock.Anything, mock.Anything)
	s.entities.AssertNotCalled(s.T(), "AddSystemCredentialIfAbsent", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything)
}

func (s *ServiceTestSuite) TestFinishEnrollmentCountsAWrongCode() {
	s.fakeCrypto()
	s.pending(testUserID, 1)
	var updated []byte
	s.runtimeStore.On("Update", mock.Anything, providers.NamespaceTOTPEnrollment, testSessionToken, mock.Anything).
		Run(func(args mock.Arguments) { updated, _ = args.Get(3).([]byte) }).Return(nil).Once()

	_, svcErr := s.svc.FinishEnrollment(s.ctx, &EnrollmentFinishRequest{UserID: testUserID,
		SessionToken: testSessionToken, Code: "000000"})

	s.Equal(ErrorInvalidCode.Code, svcErr.Code)
	var pending pendingEnrollment
	s.Require().NoError(json.Unmarshal(updated, &pending))
	s.Equal(2, pending.Attempts)
	s.entities.AssertNotCalled(s.T(), "AddSystemCredentialIfAbsent", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything)
}

// The last allowed wrong code discards the pending enrollment, so the next attempt must start again.
func (s *ServiceTestSuite) TestFinishEnrollmentDiscardsTheSessionAtTheAttemptLimit() {
	s.fakeCrypto()
	s.pending(testUserID, testMaxAttempts-1)
	s.runtimeStore.On("Delete", mock.Anything, providers.NamespaceTOTPEnrollment, testSessionToken).
		Return(nil).Once()

	_, svcErr := s.svc.FinishEnrollment(s.ctx, &EnrollmentFinishRequest{UserID: testUserID,
		SessionToken: testSessionToken, Code: "000000"})

	s.Equal(ErrorInvalidCode.Code, svcErr.Code)
	s.runtimeStore.AssertNotCalled(s.T(), "Update", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// A resumed enrollment shows the same secret, so the entry the user already scanned keeps working, and it
// neither counts an attempt nor extends the session.
func (s *ServiceTestSuite) TestResumeEnrollmentShowsTheSameSecret() {
	s.fakeCrypto()
	s.pending(testUserID, 2)
	s.notEnrolled()
	s.entities.On("GetEntityProfile", mock.Anything, testUserID).Return(s.user(), nil).Once()
	s.entityTypes.On("GetDisplayAttributesByHandles", mock.Anything, entitytype.TypeCategoryUser,
		[]string{"employee"}).Return(map[string]string{"employee": "username"}, nil).Once()
	s.now = s.now.Add(100*time.Second + 500*time.Millisecond)

	data, svcErr := s.svc.ResumeEnrollment(s.ctx, &EnrollmentResumeRequest{UserID: testUserID,
		SessionToken: testSessionToken})

	s.Require().Nil(svcErr)
	s.Equal(encodeSecret(rfcSecret), data.ManualEntryKey)
	s.Equal(buildURI(testEnrolledIssuer, "alice@example.com", rfcSecret), data.URI,
		"the issuer the enrollment started with, not the one configured now")
	s.Equal(testSessionToken, data.SessionToken)
	s.Equal(int64(testValiditySeconds-100), data.ExpiresIn, "the time left rounded up, not a fresh lifetime")
	s.runtimeStore.AssertNotCalled(s.T(), "Update", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
	s.runtimeStore.AssertNotCalled(s.T(), "Put", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything)
}

func (s *ServiceTestSuite) TestResumeEnrollmentRefusals() {
	resume := func(userID string) *tidcommon.ServiceError {
		_, svcErr := s.svc.ResumeEnrollment(s.ctx, &EnrollmentResumeRequest{UserID: userID,
			SessionToken: testSessionToken})
		return svcErr
	}
	s.Run("no pending enrollment", func() {
		s.runtimeStore.On("Get", mock.Anything, providers.NamespaceTOTPEnrollment, testSessionToken).
			Return(nil, nil).Once()
		s.Equal(ErrorInvalidEnrollmentSession.Code, resume(testUserID).Code)
	})
	s.Run("another user's session", func() {
		s.pending("user-2", 0)
		s.Equal(ErrorInvalidEnrollmentSession.Code, resume(testUserID).Code)
	})
	s.Run("session past its lifetime", func() {
		s.pending(testUserID, 0)
		s.now = s.now.Add(testValiditySeconds * time.Second)
		s.Equal(ErrorInvalidEnrollmentSession.Code, resume(testUserID).Code)
		s.now = s.now.Add(-testValiditySeconds * time.Second)
	})
	s.Run("user removed", func() {
		s.pending(testUserID, 0)
		s.notEnrolled()
		s.entities.On("GetEntityProfile", mock.Anything, testUserID).Return(nil, entity.ErrEntityNotFound).Once()
		s.Equal(ErrorUserNotFound.Code, resume(testUserID).Code)
	})
	s.Run("store failure", func() {
		s.runtimeStore.On("Get", mock.Anything, providers.NamespaceTOTPEnrollment, testSessionToken).
			Return(nil, s.testErr).Once()
		s.Equal(tidcommon.InternalServerError.Code, resume(testUserID).Code)
	})
	s.Run("decryption failure", func() {
		s.pending(testUserID, 0)
		s.notEnrolled()
		s.entities.On("GetEntityProfile", mock.Anything, testUserID).Return(s.user(), nil).Once()
		s.crypto.On("Decrypt", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(nil, s.testErr).Once()
		s.Equal(tidcommon.InternalServerError.Code, resume(testUserID).Code)
	})
	s.Run("enrollment read failure", func() {
		s.SetupTest()
		s.pending(testUserID, 0)
		s.entities.On("GetCredentialsByType", mock.Anything, testUserID, mock.Anything).
			Return(nil, s.testErr).Once()
		s.Equal(tidcommon.InternalServerError.Code, resume(testUserID).Code)
	})
	// A finished enrollment whose session was not deleted never returns its secret again.
	s.Run("user already enrolled", func() {
		s.SetupTest()
		s.pending(testUserID, 0)
		s.enrolled()
		s.runtimeStore.On("Delete", mock.Anything, providers.NamespaceTOTPEnrollment, testSessionToken).
			Return(nil).Once()
		s.Equal(ErrorInvalidEnrollmentSession.Code, resume(testUserID).Code)
		s.crypto.AssertNotCalled(s.T(), "Decrypt", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
			mock.Anything)
	})
}

func (s *ServiceTestSuite) TestFinishEnrollmentRefusals() {
	finish := func(userID, code string) *tidcommon.ServiceError {
		_, svcErr := s.svc.FinishEnrollment(s.ctx, &EnrollmentFinishRequest{UserID: userID,
			SessionToken: testSessionToken, Code: code})
		return svcErr
	}
	s.Run("expired or used session", func() {
		s.SetupTest()
		s.runtimeStore.On("Get", mock.Anything, providers.NamespaceTOTPEnrollment, testSessionToken).
			Return(nil, nil).Once()
		s.Equal(ErrorInvalidEnrollmentSession.Code, finish(testUserID, "123456").Code)
	})
	s.Run("another user's session", func() {
		s.SetupTest()
		s.pending("someone-else", 0)
		s.Equal(ErrorInvalidEnrollmentSession.Code, finish(testUserID, s.currentCode()).Code)
	})
	s.Run("session expired while it was decrypted", func() {
		s.SetupTest()
		s.pending(testUserID, 0)
		s.crypto.On("Decrypt", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Run(func(mock.Arguments) { s.now = s.now.Add(testValiditySeconds * time.Second) }).
			Return(append([]byte{}, rfcSecret...), nil).Once()
		code := computeCode(rfcSecret, timeStep(s.now.Add(testValiditySeconds*time.Second)))

		s.Equal(ErrorInvalidEnrollmentSession.Code, finish(testUserID, code).Code)
		s.entities.AssertNotCalled(s.T(), "SetTOTPTimeStep", mock.Anything, mock.Anything, mock.Anything,
			mock.Anything)
		s.entities.AssertNotCalled(s.T(), "AddSystemCredentialIfAbsent", mock.Anything, mock.Anything,
			mock.Anything, mock.Anything, mock.Anything)
	})
	s.Run("session expired while counting a wrong code", func() {
		s.SetupTest()
		s.fakeCrypto()
		s.pending(testUserID, 0)
		s.runtimeStore.On("Update", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(providers.ErrRuntimeStoreKeyNotFound).Once()
		s.Equal(ErrorInvalidEnrollmentSession.Code, finish(testUserID, "000000").Code)
	})
}

func (s *ServiceTestSuite) TestFinishEnrollmentServerFailures() {
	request := &EnrollmentFinishRequest{UserID: testUserID, SessionToken: testSessionToken}
	for name, tc := range map[string]struct {
		code    func() string
		arrange func()
	}{
		"session read": {s.currentCode, func() {
			s.runtimeStore.On("Get", mock.Anything, mock.Anything, mock.Anything).Return(nil, s.testErr).Once()
		}},
		"unreadable session": {s.currentCode, func() {
			s.runtimeStore.On("Get", mock.Anything, mock.Anything, mock.Anything).Return([]byte("{"), nil).Once()
		}},
		"decryption": {s.currentCode, func() {
			s.pending(testUserID, 0)
			s.crypto.On("Decrypt", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Return(nil, s.testErr).Once()
		}},
		"attempt write": {func() string { return "000000" }, func() {
			s.fakeCrypto()
			s.pending(testUserID, 0)
			s.runtimeStore.On("Update", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Return(s.testErr).Once()
		}},
		"enrollment read": {s.currentCode, func() {
			s.fakeCrypto()
			s.pending(testUserID, 0)
			s.entities.On("GetCredentialsByType", mock.Anything, testUserID, mock.Anything).
				Return(nil, s.testErr).Once()
		}},
		"time step read": {s.currentCode, func() {
			s.fakeCrypto()
			s.pending(testUserID, 0)
			s.notEnrolled()
			s.entities.On("GetTOTPTimeStep", mock.Anything, testUserID).Return(uint64(0), int64(0), s.testErr).Once()
		}},
		"time step write": {s.currentCode, func() {
			s.fakeCrypto()
			s.pending(testUserID, 0)
			s.notEnrolled()
			s.entities.On("GetTOTPTimeStep", mock.Anything, testUserID).Return(uint64(0), int64(0), nil).Once()
			s.entities.On("SetTOTPTimeStep", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Return(false, s.testErr).Once()
		}},
		"time step keeps changing": {s.currentCode, func() {
			s.fakeCrypto()
			s.pending(testUserID, 0)
			s.notEnrolled()
			s.entities.On("GetTOTPTimeStep", mock.Anything, testUserID).Return(uint64(0), int64(0), nil).Twice()
			s.entities.On("SetTOTPTimeStep", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Return(false, nil).Twice()
		}},
		"credential write": {s.currentCode, func() {
			s.fakeCrypto()
			s.pending(testUserID, 0)
			s.notEnrolled()
			s.entities.On("GetTOTPTimeStep", mock.Anything, testUserID).Return(uint64(0), int64(0), nil).Once()
			s.entities.On("SetTOTPTimeStep", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Return(true, nil).Once()
			s.entities.On("AddSystemCredentialIfAbsent", mock.Anything, mock.Anything, mock.Anything,
				mock.Anything, mock.Anything).Return(false, s.testErr).Once()
		}},
	} {
		s.Run(name, func() {
			s.SetupTest()
			tc.arrange()
			request.Code = tc.code()
			result, svcErr := s.svc.FinishEnrollment(s.ctx, request)
			s.Nil(result)
			s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
		})
	}
}

func (s *ServiceTestSuite) TestVerify() {
	s.fakeCrypto()
	s.enrolled()
	step := timeStep(s.now)
	revision := int64(9)
	s.entities.On("GetTOTPTimeStep", mock.Anything, testUserID).Return(step-5, revision, nil).Once()
	s.entities.On("SetTOTPTimeStep", mock.Anything, testUserID, step, revision).Return(true, nil).Once()

	result, svcErr := s.svc.Verify(s.ctx, &VerifyRequest{UserID: testUserID, Code: s.currentCode()})

	s.Require().Nil(svcErr)
	s.assertUserResult(result)
}

func (s *ServiceTestSuite) TestVerifyAcceptsThePreviousStep() {
	s.fakeCrypto()
	s.enrolled()
	previous := timeStep(s.now) - 1
	s.entities.On("GetTOTPTimeStep", mock.Anything, testUserID).Return(uint64(0), int64(1), nil).Once()
	s.entities.On("SetTOTPTimeStep", mock.Anything, testUserID, previous, mock.Anything).Return(true, nil).Once()

	_, svcErr := s.svc.Verify(s.ctx, &VerifyRequest{UserID: testUserID, Code: computeCode(rfcSecret, previous)})

	s.Nil(svcErr)
}

func (s *ServiceTestSuite) TestVerifyRefusesAReusedCode() {
	current := timeStep(s.now)
	for name, tc := range map[string]struct {
		lastStep uint64
		code     string
	}{
		"same step":                       {current, computeCode(rfcSecret, current)},
		"a step after the code's step":    {current + 1, computeCode(rfcSecret, current)},
		"a previous code after a current": {current, computeCode(rfcSecret, current-1)},
	} {
		s.Run(name, func() {
			s.SetupTest()
			s.fakeCrypto()
			s.enrolled()
			s.entities.On("GetTOTPTimeStep", mock.Anything, testUserID).Return(tc.lastStep, int64(1), nil).Once()

			_, svcErr := s.svc.Verify(s.ctx, &VerifyRequest{UserID: testUserID, Code: tc.code})

			s.Equal(ErrorInvalidCode.Code, svcErr.Code, "a reused code gets the wrong-code error")
			s.entities.AssertNotCalled(s.T(), "SetTOTPTimeStep", mock.Anything, mock.Anything, mock.Anything,
				mock.Anything)
		})
	}
}

// A later step that happens to produce the code accepted at the last step does not accept it again.
func (s *ServiceTestSuite) TestVerifyRefusesTheValueOfTheLastAcceptedCode() {
	s.fakeCrypto()
	s.enrolled()
	s.now = time.Unix(int64(testCollidingStep+1)*periodSeconds, 0)
	s.Require().Equal(testCollidingCode, computeCode(rfcSecret, testCollidingStep))
	s.Require().Equal(testCollidingCode, computeCode(rfcSecret, testCollidingStep+1))
	s.entities.On("GetTOTPTimeStep", mock.Anything, testUserID).Return(testCollidingStep, int64(1), nil).Once()

	_, svcErr := s.svc.Verify(s.ctx, &VerifyRequest{UserID: testUserID, Code: testCollidingCode})

	s.Equal(ErrorInvalidCode.Code, svcErr.Code)
	s.entities.AssertNotCalled(s.T(), "SetTOTPTimeStep", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// When another write changes the runtime row in between, the step is read and written again.
func (s *ServiceTestSuite) TestVerifyRetriesAfterAConcurrentWrite() {
	s.fakeCrypto()
	s.enrolled()
	step := timeStep(s.now)
	first, second := int64(4), int64(5)
	s.entities.On("GetTOTPTimeStep", mock.Anything, testUserID).Return(uint64(0), first, nil).Once()
	s.entities.On("SetTOTPTimeStep", mock.Anything, testUserID, step, first).Return(false, nil).Once()
	s.entities.On("GetTOTPTimeStep", mock.Anything, testUserID).Return(uint64(0), second, nil).Once()
	s.entities.On("SetTOTPTimeStep", mock.Anything, testUserID, step, second).Return(true, nil).Once()

	_, svcErr := s.svc.Verify(s.ctx, &VerifyRequest{UserID: testUserID, Code: s.currentCode()})

	s.Nil(svcErr)
}

// The concurrent write may have accepted the same code, so the re-read refuses it.
func (s *ServiceTestSuite) TestVerifyLosesARaceWithTheSameCode() {
	s.fakeCrypto()
	s.enrolled()
	step := timeStep(s.now)
	s.entities.On("GetTOTPTimeStep", mock.Anything, testUserID).Return(uint64(0), int64(4), nil).Once()
	s.entities.On("SetTOTPTimeStep", mock.Anything, testUserID, step, mock.Anything).Return(false, nil).Once()
	s.entities.On("GetTOTPTimeStep", mock.Anything, testUserID).Return(step, int64(5), nil).Once()

	_, svcErr := s.svc.Verify(s.ctx, &VerifyRequest{UserID: testUserID, Code: s.currentCode()})

	s.Equal(ErrorInvalidCode.Code, svcErr.Code)
}

func (s *ServiceTestSuite) TestVerifyRefusals() {
	s.Run("not enrolled", func() {
		s.SetupTest()
		s.notEnrolled()
		_, svcErr := s.svc.Verify(s.ctx, &VerifyRequest{UserID: testUserID, Code: "123456"})
		s.Equal(ErrorNotEnrolled.Code, svcErr.Code)
	})
	s.Run("unknown user", func() {
		s.SetupTest()
		s.entities.On("GetCredentialsByType", mock.Anything, testUserID, mock.Anything).
			Return(nil, entity.ErrEntityNotFound).Once()
		_, svcErr := s.svc.Verify(s.ctx, &VerifyRequest{UserID: testUserID, Code: "123456"})
		s.Equal(ErrorUserNotFound.Code, svcErr.Code)
	})
	s.Run("wrong code", func() {
		s.SetupTest()
		s.fakeCrypto()
		s.enrolled()
		_, svcErr := s.svc.Verify(s.ctx, &VerifyRequest{UserID: testUserID, Code: "000000"})
		s.Equal(ErrorInvalidCode.Code, svcErr.Code)
		s.entities.AssertNotCalled(s.T(), "GetTOTPTimeStep", mock.Anything, mock.Anything)
	})
}

func (s *ServiceTestSuite) TestVerifyServerFailures() {
	for name, arrange := range map[string]func(){
		"credential read": func() {
			s.entities.On("GetCredentialsByType", mock.Anything, testUserID, mock.Anything).
				Return(nil, s.testErr).Once()
		},
		"unreadable credential": func() {
			s.entities.On("GetCredentialsByType", mock.Anything, testUserID, mock.Anything).
				Return([]entity.StoredCredential{{Value: "{"}}, nil).Once()
		},
		"decryption": func() {
			s.enrolled()
			s.crypto.On("Decrypt", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Return(nil, s.testErr).Once()
		},
		"time step read": func() {
			s.fakeCrypto()
			s.enrolled()
			s.entities.On("GetTOTPTimeStep", mock.Anything, testUserID).Return(uint64(0), int64(0), s.testErr).Once()
		},
		"time step write": func() {
			s.fakeCrypto()
			s.enrolled()
			s.entities.On("GetTOTPTimeStep", mock.Anything, testUserID).Return(uint64(0), int64(0), nil).Once()
			s.entities.On("SetTOTPTimeStep", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Return(false, s.testErr).Once()
		},
		// Unrelated writes that keep changing the row refuse the code without counting it as a wrong code.
		"time step keeps changing": func() {
			s.fakeCrypto()
			s.enrolled()
			s.entities.On("GetTOTPTimeStep", mock.Anything, testUserID).Return(uint64(0), int64(1), nil).Twice()
			s.entities.On("SetTOTPTimeStep", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Return(false, nil).Twice()
		},
	} {
		s.Run(name, func() {
			s.SetupTest()
			arrange()
			result, svcErr := s.svc.Verify(s.ctx, &VerifyRequest{UserID: testUserID, Code: s.currentCode()})
			s.Nil(result)
			s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
		})
	}
}

func (s *ServiceTestSuite) TestGetEnrollment() {
	s.Run("enrolled", func() {
		s.SetupTest()
		s.enrolled()
		enrollment, svcErr := s.svc.GetEnrollment(s.ctx, testUserID)
		s.Require().Nil(svcErr)
		s.Equal(&Enrollment{Enrolled: true, EnrolledAt: "2026-11-20T08:15:00Z", Issuer: testEnrolledIssuer},
			enrollment)
		s.crypto.AssertNotCalled(s.T(), "Decrypt", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
			mock.Anything)
	})
	s.Run("not enrolled", func() {
		s.SetupTest()
		s.notEnrolled()
		s.declarative(false)
		enrollment, svcErr := s.svc.GetEnrollment(s.ctx, testUserID)
		s.Require().Nil(svcErr)
		s.Equal(&Enrollment{}, enrollment)
	})
	s.Run("declarative user", func() {
		s.SetupTest()
		s.notEnrolled()
		s.declarative(true)
		enrollment, svcErr := s.svc.GetEnrollment(s.ctx, testUserID)
		s.Require().Nil(svcErr)
		s.Equal(&Enrollment{Declarative: true}, enrollment)
	})
	s.Run("declarative check failure", func() {
		s.SetupTest()
		s.notEnrolled()
		s.entities.On("IsEntityDeclarative", mock.Anything, testUserID).Return(false, s.testErr).Once()
		_, svcErr := s.svc.GetEnrollment(s.ctx, testUserID)
		s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
	})
	s.Run("read failure", func() {
		s.SetupTest()
		s.entities.On("GetCredentialsByType", mock.Anything, testUserID, mock.Anything).
			Return(nil, s.testErr).Once()
		_, svcErr := s.svc.GetEnrollment(s.ctx, testUserID)
		s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
	})
}

// A failed delete is logged, not returned: the pending enrollment expires anyway.
func (s *ServiceTestSuite) TestAFailedSessionDeleteDoesNotFailTheEnrollment() {
	s.fakeCrypto()
	s.pending(testUserID, 0)
	s.notEnrolled()
	s.entities.On("GetTOTPTimeStep", mock.Anything, testUserID).Return(uint64(0), int64(0), nil).Once()
	s.entities.On("SetTOTPTimeStep", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(true, nil).Once()
	s.entities.On("AddSystemCredentialIfAbsent", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything).Return(true, nil).Once()
	s.runtimeStore.On("Delete", mock.Anything, mock.Anything, mock.Anything).Return(s.testErr).Once()

	_, svcErr := s.svc.FinishEnrollment(s.ctx, &EnrollmentFinishRequest{UserID: testUserID,
		SessionToken: testSessionToken, Code: s.currentCode()})

	s.Nil(svcErr)
}

func (s *ServiceTestSuite) TestIsLastAcceptedCode() {
	s.False(isLastAcceptedCode(rfcSecret, computeCode(rfcSecret, 0), 0), "no code was accepted at step 0")
	s.True(isLastAcceptedCode(rfcSecret, computeCode(rfcSecret, 5), 5))
	s.False(isLastAcceptedCode(rfcSecret, computeCode(rfcSecret, 6), 5))
}

func (s *ServiceTestSuite) TestGenerateSessionToken() {
	first := generateSessionToken()
	second := generateSessionToken()
	s.NotEqual(first, second)
	s.Len(first, 43, "32 random bytes in unpadded URL-safe base64")
}

// The configured issuer names the entry; without one, the product name does.
func (s *ServiceTestSuite) TestResolveIssuer() {
	cases := map[string]struct {
		issuer string
		want   string
	}{
		"configured":       {"Acme Corp", "Acme Corp"},
		"trimmed":          {"  Acme Corp  ", "Acme Corp"},
		"empty":            {"", "Acme ID"},
		"blank is not set": {"   ", "Acme ID"},
	}
	for name, tc := range cases {
		s.Run(name, func() {
			s.Equal(tc.want, resolveIssuer(authnconfig.Config{ProductName: "Acme ID",
				TOTP: authnconfig.TOTPConfig{Issuer: tc.issuer}}))
		})
	}
}
