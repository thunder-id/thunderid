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
	"github.com/thunder-id/thunderid/tests/mocks/identitygovernancemock"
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
	governance   *identitygovernancemock.IdentityGovernanceServiceInterfaceMock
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
	s.governance = identitygovernancemock.NewIdentityGovernanceServiceInterfaceMock(s.T())
	// Enrollments read the hold; the tests of a held entity override it.
	s.governance.On("AccessHold", mock.Anything, mock.Anything).
		Return(providers.AccessRefusalReason(""), (*tidcommon.ServiceError)(nil)).Maybe()
	s.svc, _ = newTOTPService(s.entities, s.entityTypes, s.runtimeStore, s.crypto, s.governance,
		authnconfig.TOTPConfig{
			Issuer:                          "Acme ID",
			EnrollmentValidityPeriodSeconds: testValiditySeconds,
			EnrollmentMaxAttempts:           testMaxAttempts,
		}).(*totpService)
	s.now = time.Unix(1111111111, 0).UTC()
	s.svc.now = func() time.Time { return s.now }
	s.testErr = errors.New("store error")
}

// encrypts makes one encryption reversible: it prefixes the content, which decrypts removes.
func (s *ServiceTestSuite) encrypts() {
	s.crypto.On("Encrypt", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(func(_ context.Context, _ *providers.KeyRef, _ string, _ map[string]interface{},
			content []byte) ([]byte, *providers.CryptoDetails, error) {
			return append(append([]byte{}, encryptedPrefix...), content...), nil, nil
		}).Once()
}

// decrypts removes the prefix encrypts adds, once.
func (s *ServiceTestSuite) decrypts() {
	s.crypto.On("Decrypt", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(func(_ context.Context, _ *providers.KeyRef, _ string, _ map[string]interface{},
			content []byte) ([]byte, error) {
			return bytes.TrimPrefix(content, encryptedPrefix), nil
		}).Once()
}

func (s *ServiceTestSuite) user() *providers.Entity {
	return &providers.Entity{ID: testUserID, Category: providers.EntityCategoryUser, Type: "employee",
		Attributes: json.RawMessage(`{"username":"alice@example.com"}`)}
}

// readsStep expects a read of the last accepted TOTP step.
func (s *ServiceTestSuite) readsStep() *mock.Call {
	return s.entities.On("GetLastUsedStep", mock.Anything, testUserID, providers.AuthenticationMethodTOTP)
}

// writesStep expects a guarded write of the last accepted TOTP step.
func (s *ServiceTestSuite) writesStep(step, expected interface{}) *mock.Call {
	return s.entities.On("SetLastUsedStepIfUnchanged", mock.Anything, testUserID, providers.AuthenticationMethodTOTP,
		step, expected)
}

// enrolled makes the user hold a totp credential for rfcSecret, read the given number of times.
func (s *ServiceTestSuite) enrolled(reads int) {
	value, err := json.Marshal(storedSecret{EncryptedSecret: append(append([]byte{}, encryptedPrefix...),
		rfcSecret...), Algorithm: "SHA1", Digits: 6, Period: 30, EnrolledAt: mustParseTime("2026-11-20T08:15:00Z"),
		Issuer: testEnrolledIssuer})
	s.Require().NoError(err)
	s.entities.On("GetCredentialsByType", mock.Anything, testUserID, authnprovidercm.CredentialTypeTOTP).
		Return([]entity.StoredCredential{{Value: string(value)}}, nil).Times(reads)
}

func (s *ServiceTestSuite) notEnrolled() {
	s.entities.On("GetCredentialsByType", mock.Anything, testUserID, authnprovidercm.CredentialTypeTOTP).
		Return([]entity.StoredCredential{}, nil).Once()
}

// declarative makes the user declared in a resource file, or not.
func (s *ServiceTestSuite) declarative(declarative bool) {
	s.entities.On("IsEntityDeclarative", mock.Anything, testUserID).Return(declarative, nil).Once()
}

// pending stores a pending enrollment of rfcSecret for the user, started now under testEnrolledIssuer, with the
// given wrong attempts so far.
func (s *ServiceTestSuite) pending(userID string, attempts int) {
	s.pendingUnder(testSessionToken, userID, attempts)
}

// pendingUnder stores the pending enrollment pending describes under key.
func (s *ServiceTestSuite) pendingUnder(key, userID string, attempts int) {
	data, err := json.Marshal(pendingEnrollment{EntityID: userID,
		EncryptedSecret: append(append([]byte{}, encryptedPrefix...), rfcSecret...), Attempts: attempts,
		StartedAt: s.now.Add(-time.Minute),
		ExpiresAt: s.now.Add(testValiditySeconds * time.Second), Issuer: testEnrolledIssuer})
	s.Require().NoError(err)
	s.runtimeStore.On("Get", mock.Anything, providers.NamespaceTOTPEnrollment, key).Return(data, nil).Once()
}

// held makes governance report a hold for the user, or fail to read it.
func (s *ServiceTestSuite) held(hold providers.AccessRefusalReason, holdErr *tidcommon.ServiceError) {
	s.governance.ExpectedCalls = nil
	s.governance.On("AccessHold", mock.Anything, testUserID).Return(hold, holdErr).Once()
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
	s.encrypts()
	s.notEnrolled()
	s.declarative(false)
	s.entities.On("GetEntityProfile", mock.Anything, testUserID).Return(s.user(), nil).Once()
	s.entityTypes.On("GetDisplayAttributesByHandles", mock.Anything, entitytype.TypeCategoryUser,
		[]string{"employee"}).Return(map[string]string{"employee": "username"}, nil).Once()
	var stored []byte
	s.runtimeStore.On("Put", mock.Anything, providers.NamespaceTOTPEnrollment, mock.AnythingOfType("string"),
		mock.Anything, int64(testValiditySeconds)).
		Run(func(args mock.Arguments) { stored, _ = args.Get(3).([]byte) }).Return(nil).Once()

	data, svcErr := s.svc.StartEnrollment(s.ctx, &EnrollmentStartRequest{EntityID: testUserID})

	s.Require().Nil(svcErr)
	s.Equal(int64(testValiditySeconds), data.ExpiresIn)
	s.Len(data.SessionToken, 64, "32 random bytes, hex encoded")
	s.True(strings.HasPrefix(data.URI, "otpauth://totp/Acme%20ID:alice%40example.com?secret="+
		data.Secret+"&issuer=Acme%20ID&"), data.URI)

	var pending pendingEnrollment
	s.Require().NoError(json.Unmarshal(stored, &pending))
	s.Equal(testUserID, pending.EntityID)
	s.Zero(pending.Attempts)
	s.True(s.now.Equal(pending.StartedAt), "the start is kept, so a later credential change ends it")
	s.True(s.now.Add(testValiditySeconds * time.Second).Equal(pending.ExpiresAt))
	s.Equal("Acme ID", pending.Issuer, "the issuer the QR code shows is kept with the enrollment")
	s.True(bytes.HasPrefix(pending.EncryptedSecret, encryptedPrefix), "the pending secret is stored encrypted")
	secret := bytes.TrimPrefix(pending.EncryptedSecret, encryptedPrefix)
	s.Len(secret, secretLength)
	s.Equal(encodeSecret(secret), data.Secret, "the key shown is the secret kept pending")
}

// Without a display value, the entry is labeled with the issuer alone, never the user ID.
func (s *ServiceTestSuite) TestStartEnrollmentLabelsTheIssuerAloneWithoutADisplayValue() {
	s.encrypts()
	s.notEnrolled()
	user := s.user()
	user.Attributes = json.RawMessage(`{}`)
	s.declarative(false)
	s.entities.On("GetEntityProfile", mock.Anything, testUserID).Return(user, nil).Once()
	s.entityTypes.On("GetDisplayAttributesByHandles", mock.Anything, mock.Anything, mock.Anything).
		Return(map[string]string{"employee": "username"}, nil).Once()
	s.runtimeStore.On("Put", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil).Once()

	data, svcErr := s.svc.StartEnrollment(s.ctx, &EnrollmentStartRequest{EntityID: testUserID})

	s.Require().Nil(svcErr)
	s.True(strings.HasPrefix(data.URI, "otpauth://totp/Acme%20ID?secret="), data.URI)
	s.NotContains(data.URI, testUserID)
}

// A user type with no display attribute also gets the issuer alone.
func (s *ServiceTestSuite) TestStartEnrollmentLabelsTheIssuerAloneWithoutADisplayAttribute() {
	s.encrypts()
	s.notEnrolled()
	s.declarative(false)
	s.entities.On("GetEntityProfile", mock.Anything, testUserID).Return(s.user(), nil).Once()
	s.entityTypes.On("GetDisplayAttributesByHandles", mock.Anything, mock.Anything, mock.Anything).
		Return(map[string]string{}, nil).Once()
	s.runtimeStore.On("Put", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil).Once()

	data, svcErr := s.svc.StartEnrollment(s.ctx, &EnrollmentStartRequest{EntityID: testUserID})

	s.Require().Nil(svcErr)
	s.True(strings.HasPrefix(data.URI, "otpauth://totp/Acme%20ID?secret="), data.URI)
	s.NotContains(data.URI, testUserID)
}

// The account name comes from the display attribute of the entity's own type, whatever its category.
func (s *ServiceTestSuite) TestStartEnrollmentNamesTheAccountByTheEntityCategory() {
	s.encrypts()
	s.notEnrolled()
	s.declarative(false)
	agent := &providers.Entity{ID: testUserID, Category: providers.EntityCategoryAgent, Type: "assistant",
		Attributes: json.RawMessage(`{"name":"build-bot"}`)}
	s.entities.On("GetEntityProfile", mock.Anything, testUserID).Return(agent, nil).Once()
	s.entityTypes.On("GetDisplayAttributesByHandles", mock.Anything, entitytype.TypeCategoryAgent,
		[]string{"assistant"}).Return(map[string]string{"assistant": "name"}, nil).Once()
	s.runtimeStore.On("Put", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil).Once()

	data, svcErr := s.svc.StartEnrollment(s.ctx, &EnrollmentStartRequest{EntityID: testUserID})

	s.Require().Nil(svcErr)
	s.True(strings.HasPrefix(data.URI, "otpauth://totp/Acme%20ID:build-bot?secret="), data.URI)
}

func (s *ServiceTestSuite) TestStartEnrollmentRefusals() {
	s.Run("unknown user", func() {
		s.SetupTest()
		s.entities.On("GetEntityProfile", mock.Anything, testUserID).Return(nil, entity.ErrEntityNotFound).Once()
		_, svcErr := s.svc.StartEnrollment(s.ctx, &EnrollmentStartRequest{EntityID: testUserID})
		s.Equal(common.ErrorUserNotFound.Code, svcErr.Code)
	})
	s.Run("already enrolled", func() {
		s.SetupTest()
		s.enrolled(1)
		s.entities.On("GetEntityProfile", mock.Anything, testUserID).Return(s.user(), nil).Once()
		_, svcErr := s.svc.StartEnrollment(s.ctx, &EnrollmentStartRequest{EntityID: testUserID})
		s.Equal(ErrorAlreadyEnrolled.Code, svcErr.Code)
	})
	// A user declared in a resource file gets no QR code, since the app could never be stored.
	s.Run("declarative user", func() {
		s.SetupTest()
		s.notEnrolled()
		s.declarative(true)
		s.entities.On("GetEntityProfile", mock.Anything, testUserID).Return(s.user(), nil).Once()
		data, svcErr := s.svc.StartEnrollment(s.ctx, &EnrollmentStartRequest{EntityID: testUserID})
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
			s.encrypts()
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
			data, svcErr := s.svc.StartEnrollment(s.ctx, &EnrollmentStartRequest{EntityID: testUserID})
			s.Nil(data)
			s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
		})
	}
}

func (s *ServiceTestSuite) TestFinishEnrollment() {
	s.decrypts()
	s.pending(testUserID, 0)
	s.notEnrolled()
	step := timeStep(s.now)
	s.readsStep().Return(uint64(0), nil).Once()
	s.writesStep(step, uint64(0)).Return(true, nil).Once()
	var stored json.RawMessage
	s.entities.On("AddSystemCredentialIfUnchanged", mock.Anything, testUserID, authnprovidercm.CredentialTypeTOTP,
		mock.Anything, s.now.Add(-time.Minute)).
		Run(func(args mock.Arguments) { stored, _ = args.Get(3).(json.RawMessage) }).
		Return(true, nil).Once()
	s.runtimeStore.On("Delete", mock.Anything, providers.NamespaceTOTPEnrollment, testSessionToken).
		Return(nil).Once()

	result, svcErr := s.svc.FinishEnrollment(s.ctx, &EnrollmentFinishRequest{EntityID: testUserID,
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
		EnrolledAt: mustParseTime("2005-03-18T01:58:31Z"), Issuer: testEnrolledIssuer}, secret,
		"the credential keeps the issuer the enrollment started with")
}

// An enrollment started partway through a second can be finished until the end of its whole lifetime.
func (s *ServiceTestSuite) TestFinishEnrollmentLastsTheWholeLifetime() {
	s.now = s.now.Add(900 * time.Millisecond)
	s.decrypts()
	s.pending(testUserID, 0)
	s.notEnrolled()
	s.now = s.now.Add(testValiditySeconds*time.Second - time.Millisecond)
	s.readsStep().Return(timeStep(s.now), nil).Once()
	s.entities.On("AddSystemCredentialIfUnchanged", mock.Anything, testUserID, mock.Anything, mock.Anything,
		mock.Anything).
		Return(true, nil).Once()
	s.runtimeStore.On("Delete", mock.Anything, mock.Anything, mock.Anything).Return(nil).Once()

	_, svcErr := s.svc.FinishEnrollment(s.ctx, &EnrollmentFinishRequest{EntityID: testUserID,
		SessionToken: testSessionToken, Code: s.currentCode()})

	s.Nil(svcErr)
}

// A later time step already recorded, for example by an earlier enrollment, is kept.
func (s *ServiceTestSuite) TestFinishEnrollmentKeepsALaterRecordedStep() {
	s.decrypts()
	s.pending(testUserID, 0)
	s.notEnrolled()
	s.readsStep().Return(timeStep(s.now)+1, nil).Once()
	s.entities.On("AddSystemCredentialIfUnchanged", mock.Anything, testUserID, mock.Anything, mock.Anything,
		mock.Anything).
		Return(true, nil).Once()
	s.runtimeStore.On("Delete", mock.Anything, mock.Anything, mock.Anything).Return(nil).Once()

	_, svcErr := s.svc.FinishEnrollment(s.ctx, &EnrollmentFinishRequest{EntityID: testUserID,
		SessionToken: testSessionToken, Code: s.currentCode()})

	s.Require().Nil(svcErr)
	s.entities.AssertNotCalled(s.T(), "SetLastUsedStepIfUnchanged", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything)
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
			s.decrypts()
			s.pending(testUserID, 0)
			s.entities.On("GetCredentialsByType", mock.Anything, testUserID, authnprovidercm.CredentialTypeTOTP).
				Return([]entity.StoredCredential{}, nil).Once()
			s.readsStep().Return(uint64(0), nil).Once()
			s.writesStep(mock.Anything, mock.Anything).
				Return(true, nil).Once()
			s.entities.On("AddSystemCredentialIfUnchanged", mock.Anything, testUserID, mock.Anything, mock.Anything,
				mock.Anything).Return(false, nil).Once()
			s.entities.On("GetCredentialsByType", mock.Anything, testUserID, authnprovidercm.CredentialTypeTOTP).
				Return(tc.afterWrite, tc.readErr).Once()
			s.runtimeStore.On("Delete", mock.Anything, providers.NamespaceTOTPEnrollment, testSessionToken).
				Return(nil).Once()

			result, svcErr := s.svc.FinishEnrollment(s.ctx, &EnrollmentFinishRequest{EntityID: testUserID,
				SessionToken: testSessionToken, Code: s.currentCode()})

			s.Nil(result)
			s.Require().NotNil(svcErr)
			s.Equal(tc.want, svcErr.Code)
		})
	}
}

func (s *ServiceTestSuite) TestFinishEnrollmentWhenAlreadyEnrolled() {
	s.decrypts()
	s.pending(testUserID, 0)
	s.enrolled(1)
	s.runtimeStore.On("Delete", mock.Anything, providers.NamespaceTOTPEnrollment, testSessionToken).
		Return(nil).Once()

	result, svcErr := s.svc.FinishEnrollment(s.ctx, &EnrollmentFinishRequest{EntityID: testUserID,
		SessionToken: testSessionToken, Code: s.currentCode()})

	s.Nil(result)
	s.Equal(ErrorAlreadyEnrolled.Code, svcErr.Code)
	s.entities.AssertNotCalled(s.T(), "GetLastUsedStep", mock.Anything, mock.Anything, mock.Anything)
	s.entities.AssertNotCalled(s.T(), "AddSystemCredentialIfUnchanged", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything)
}

func (s *ServiceTestSuite) TestFinishEnrollmentCountsAWrongCode() {
	s.decrypts()
	s.pending(testUserID, 1)
	var updated []byte
	s.runtimeStore.On("Update", mock.Anything, providers.NamespaceTOTPEnrollment, testSessionToken, mock.Anything).
		Run(func(args mock.Arguments) { updated, _ = args.Get(3).([]byte) }).Return(nil).Once()

	_, svcErr := s.svc.FinishEnrollment(s.ctx, &EnrollmentFinishRequest{EntityID: testUserID,
		SessionToken: testSessionToken, Code: "000000"})

	s.Equal(ErrorInvalidCode.Code, svcErr.Code)
	var pending pendingEnrollment
	s.Require().NoError(json.Unmarshal(updated, &pending))
	s.Equal(2, pending.Attempts)
	s.entities.AssertNotCalled(s.T(), "AddSystemCredentialIfUnchanged", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything)
}

// The last allowed wrong code discards the pending enrollment, so the next attempt must start again.
func (s *ServiceTestSuite) TestFinishEnrollmentDiscardsTheSessionAtTheAttemptLimit() {
	s.decrypts()
	s.pending(testUserID, testMaxAttempts-1)
	s.runtimeStore.On("Delete", mock.Anything, providers.NamespaceTOTPEnrollment, testSessionToken).
		Return(nil).Once()

	_, svcErr := s.svc.FinishEnrollment(s.ctx, &EnrollmentFinishRequest{EntityID: testUserID,
		SessionToken: testSessionToken, Code: "000000"})

	s.Equal(ErrorInvalidCode.Code, svcErr.Code)
	s.runtimeStore.AssertNotCalled(s.T(), "Update", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// A resumed enrollment shows the same secret, so the entry the user already scanned keeps working, and it
// neither counts an attempt nor extends the session.
func (s *ServiceTestSuite) TestResumeEnrollmentShowsTheSameSecret() {
	s.decrypts()
	s.pending(testUserID, 2)
	s.notEnrolled()
	s.entities.On("GetEntityProfile", mock.Anything, testUserID).Return(s.user(), nil).Once()
	s.entityTypes.On("GetDisplayAttributesByHandles", mock.Anything, entitytype.TypeCategoryUser,
		[]string{"employee"}).Return(map[string]string{"employee": "username"}, nil).Once()
	s.now = s.now.Add(100*time.Second + 500*time.Millisecond)

	data, svcErr := s.svc.ResumeEnrollment(s.ctx, &EnrollmentResumeRequest{EntityID: testUserID,
		SessionToken: testSessionToken})

	s.Require().Nil(svcErr)
	s.Equal(encodeSecret(rfcSecret), data.Secret)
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
		_, svcErr := s.svc.ResumeEnrollment(s.ctx, &EnrollmentResumeRequest{EntityID: userID,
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
		s.Equal(common.ErrorUserNotFound.Code, resume(testUserID).Code)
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
		s.enrolled(1)
		s.runtimeStore.On("Delete", mock.Anything, providers.NamespaceTOTPEnrollment, testSessionToken).
			Return(nil).Once()
		s.Equal(ErrorInvalidEnrollmentSession.Code, resume(testUserID).Code)
		s.crypto.AssertNotCalled(s.T(), "Decrypt", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
			mock.Anything)
	})
}

func (s *ServiceTestSuite) TestFinishEnrollmentRefusals() {
	finish := func(userID, code string) *tidcommon.ServiceError {
		_, svcErr := s.svc.FinishEnrollment(s.ctx, &EnrollmentFinishRequest{EntityID: userID,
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
		s.entities.AssertNotCalled(s.T(), "SetLastUsedStepIfUnchanged", mock.Anything, mock.Anything, mock.Anything,
			mock.Anything, mock.Anything)
		s.entities.AssertNotCalled(s.T(), "AddSystemCredentialIfUnchanged", mock.Anything, mock.Anything,
			mock.Anything, mock.Anything, mock.Anything)
	})
	s.Run("session expired while counting a wrong code", func() {
		s.SetupTest()
		s.decrypts()
		s.pending(testUserID, 0)
		s.runtimeStore.On("Update", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(providers.ErrRuntimeStoreKeyNotFound).Once()
		s.Equal(ErrorInvalidEnrollmentSession.Code, finish(testUserID, "000000").Code)
	})
}

func (s *ServiceTestSuite) TestFinishEnrollmentServerFailures() {
	request := &EnrollmentFinishRequest{EntityID: testUserID, SessionToken: testSessionToken}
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
			s.decrypts()
			s.pending(testUserID, 0)
			s.runtimeStore.On("Update", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Return(s.testErr).Once()
		}},
		"enrollment read": {s.currentCode, func() {
			s.decrypts()
			s.pending(testUserID, 0)
			s.entities.On("GetCredentialsByType", mock.Anything, testUserID, mock.Anything).
				Return(nil, s.testErr).Once()
		}},
		"time step read": {s.currentCode, func() {
			s.decrypts()
			s.pending(testUserID, 0)
			s.notEnrolled()
			s.readsStep().Return(uint64(0), s.testErr).Once()
		}},
		"time step write": {s.currentCode, func() {
			s.decrypts()
			s.pending(testUserID, 0)
			s.notEnrolled()
			s.readsStep().Return(uint64(0), nil).Once()
			s.writesStep(mock.Anything, mock.Anything).
				Return(false, s.testErr).Once()
		}},
		"time step keeps changing": {s.currentCode, func() {
			s.decrypts()
			s.pending(testUserID, 0)
			s.notEnrolled()
			s.readsStep().Return(uint64(0), nil).Twice()
			s.writesStep(mock.Anything, mock.Anything).
				Return(false, nil).Twice()
		}},
		"credential write": {s.currentCode, func() {
			s.decrypts()
			s.pending(testUserID, 0)
			s.notEnrolled()
			s.readsStep().Return(uint64(0), nil).Once()
			s.writesStep(mock.Anything, mock.Anything).
				Return(true, nil).Once()
			s.entities.On("AddSystemCredentialIfUnchanged", mock.Anything, mock.Anything, mock.Anything,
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
	s.decrypts()
	s.enrolled(2)
	step := timeStep(s.now)
	s.readsStep().Return(step-5, nil).Once()
	s.writesStep(step, step-5).Return(true, nil).Once()

	result, svcErr := s.svc.Authenticate(s.ctx, &AuthenticationRequest{EntityID: testUserID, Code: s.currentCode()})

	s.Require().Nil(svcErr)
	s.assertUserResult(result)
}

// A removal, or a removal and a new enrollment, that completes while a code is checked ends the app it was
// checked against, so the code is refused.
func (s *ServiceTestSuite) TestVerifyAfterTheAppChangedMeanwhile() {
	reenrolled, err := json.Marshal(storedSecret{EncryptedSecret: []byte("other"), Algorithm: "SHA1", Digits: 6,
		Period: 30, EnrolledAt: mustParseTime("2026-11-21T09:00:00Z")})
	s.Require().NoError(err)
	cases := map[string]struct {
		reread    []entity.StoredCredential
		rereadErr error
		wantCode  string
	}{
		"removed": {reread: []entity.StoredCredential{}, wantCode: ErrorNotEnrolled.Code},
		"enrolled anew": {reread: []entity.StoredCredential{{Value: string(reenrolled)}},
			wantCode: ErrorNotEnrolled.Code},
		"read failure": {rereadErr: s.testErr, wantCode: tidcommon.InternalServerError.Code},
	}
	for name, tc := range cases {
		s.Run(name, func() {
			s.SetupTest()
			s.decrypts()
			s.enrolled(1)
			step := timeStep(s.now)
			s.readsStep().Return(uint64(0), nil).Once()
			s.writesStep(step, uint64(0)).Return(true, nil).Once()
			s.entities.On("GetCredentialsByType", mock.Anything, testUserID, authnprovidercm.CredentialTypeTOTP).
				Return(tc.reread, tc.rereadErr).Once()

			result, svcErr := s.svc.Authenticate(s.ctx,
				&AuthenticationRequest{EntityID: testUserID, Code: s.currentCode()})

			s.Nil(result)
			s.Require().NotNil(svcErr)
			s.Equal(tc.wantCode, svcErr.Code)
		})
	}
}

func (s *ServiceTestSuite) TestVerifyAcceptsThePreviousStep() {
	s.decrypts()
	s.enrolled(2)
	previous := timeStep(s.now) - 1
	s.readsStep().Return(uint64(0), nil).Once()
	s.writesStep(previous, mock.Anything).Return(true, nil).Once()

	_, svcErr := s.svc.Authenticate(s.ctx,
		&AuthenticationRequest{EntityID: testUserID, Code: computeCode(rfcSecret, previous)})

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
			s.decrypts()
			s.enrolled(1)
			s.readsStep().Return(tc.lastStep, nil).Once()

			_, svcErr := s.svc.Authenticate(s.ctx, &AuthenticationRequest{EntityID: testUserID, Code: tc.code})

			s.Equal(ErrorInvalidCode.Code, svcErr.Code, "a reused code gets the wrong-code error")
			s.entities.AssertNotCalled(s.T(), "SetLastUsedStepIfUnchanged", mock.Anything, mock.Anything, mock.Anything,
				mock.Anything, mock.Anything)
		})
	}
}

// A later step that happens to produce the code accepted at the last step does not accept it again.
func (s *ServiceTestSuite) TestVerifyRefusesTheValueOfTheLastAcceptedCode() {
	s.decrypts()
	s.enrolled(1)
	s.now = time.Unix(int64(testCollidingStep+1)*periodSeconds, 0).UTC()
	s.Require().Equal(testCollidingCode, computeCode(rfcSecret, testCollidingStep))
	s.Require().Equal(testCollidingCode, computeCode(rfcSecret, testCollidingStep+1))
	s.readsStep().Return(testCollidingStep, nil).Once()

	_, svcErr := s.svc.Authenticate(s.ctx, &AuthenticationRequest{EntityID: testUserID, Code: testCollidingCode})

	s.Equal(ErrorInvalidCode.Code, svcErr.Code)
	s.entities.AssertNotCalled(s.T(), "SetLastUsedStepIfUnchanged", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything)
}

// When another request records an earlier time step in between, the step is read and written again.
func (s *ServiceTestSuite) TestVerifyRetriesAfterAConcurrentWrite() {
	s.decrypts()
	s.enrolled(2)
	step := timeStep(s.now)
	s.readsStep().Return(uint64(0), nil).Once()
	s.writesStep(step, uint64(0)).Return(false, nil).Once()
	s.readsStep().Return(step-2, nil).Once()
	s.writesStep(step, step-2).Return(true, nil).Once()

	_, svcErr := s.svc.Authenticate(s.ctx, &AuthenticationRequest{EntityID: testUserID, Code: s.currentCode()})

	s.Nil(svcErr)
}

// The concurrent write may have accepted the same code, so the re-read refuses it.
func (s *ServiceTestSuite) TestVerifyLosesARaceWithTheSameCode() {
	s.decrypts()
	s.enrolled(1)
	step := timeStep(s.now)
	s.readsStep().Return(uint64(0), nil).Once()
	s.writesStep(step, uint64(0)).Return(false, nil).Once()
	s.readsStep().Return(step, nil).Once()

	_, svcErr := s.svc.Authenticate(s.ctx, &AuthenticationRequest{EntityID: testUserID, Code: s.currentCode()})

	s.Equal(ErrorInvalidCode.Code, svcErr.Code)
}

func (s *ServiceTestSuite) TestVerifyRefusals() {
	s.Run("not enrolled", func() {
		s.SetupTest()
		s.notEnrolled()
		_, svcErr := s.svc.Authenticate(s.ctx, &AuthenticationRequest{EntityID: testUserID, Code: "123456"})
		s.Equal(ErrorNotEnrolled.Code, svcErr.Code)
	})
	s.Run("unknown user", func() {
		s.SetupTest()
		s.entities.On("GetCredentialsByType", mock.Anything, testUserID, mock.Anything).
			Return(nil, entity.ErrEntityNotFound).Once()
		_, svcErr := s.svc.Authenticate(s.ctx, &AuthenticationRequest{EntityID: testUserID, Code: "123456"})
		s.Equal(common.ErrorUserNotFound.Code, svcErr.Code)
	})
	s.Run("wrong code", func() {
		s.SetupTest()
		s.decrypts()
		s.enrolled(1)
		_, svcErr := s.svc.Authenticate(s.ctx, &AuthenticationRequest{EntityID: testUserID, Code: "000000"})
		s.Equal(ErrorInvalidCode.Code, svcErr.Code)
		s.entities.AssertNotCalled(s.T(), "GetLastUsedStep", mock.Anything, mock.Anything, mock.Anything)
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
			s.enrolled(1)
			s.crypto.On("Decrypt", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Return(nil, s.testErr).Once()
		},
		"time step read": func() {
			s.decrypts()
			s.enrolled(1)
			s.readsStep().Return(uint64(0), s.testErr).Once()
		},
		"time step write": func() {
			s.decrypts()
			s.enrolled(1)
			s.readsStep().Return(uint64(0), nil).Once()
			s.writesStep(mock.Anything, mock.Anything).
				Return(false, s.testErr).Once()
		},
		// Unrelated writes that keep changing the row refuse the code without counting it as a wrong code.
		"time step keeps changing": func() {
			s.decrypts()
			s.enrolled(1)
			s.readsStep().Return(uint64(0), nil).Twice()
			s.writesStep(mock.Anything, mock.Anything).
				Return(false, nil).Twice()
		},
	} {
		s.Run(name, func() {
			s.SetupTest()
			arrange()
			result, svcErr := s.svc.Authenticate(s.ctx,
				&AuthenticationRequest{EntityID: testUserID, Code: s.currentCode()})
			s.Nil(result)
			s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
		})
	}
}

func (s *ServiceTestSuite) TestGetEnrollment() {
	s.Run("enrolled", func() {
		s.SetupTest()
		s.enrolled(1)
		enrollment, svcErr := s.svc.GetEnrollment(s.ctx, testUserID)
		s.Require().Nil(svcErr)
		s.Equal(&Enrollment{Enrolled: true, EnrolledAt: mustParseTime("2026-11-20T08:15:00Z"),
			Issuer: testEnrolledIssuer},
			enrollment)
		s.crypto.AssertNotCalled(s.T(), "Decrypt", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
			mock.Anything)
	})
	s.Run("not enrolled", func() {
		s.SetupTest()
		s.notEnrolled()
		enrollment, svcErr := s.svc.GetEnrollment(s.ctx, testUserID)
		s.Require().Nil(svcErr)
		s.Equal(&Enrollment{}, enrollment)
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
	s.decrypts()
	s.pending(testUserID, 0)
	s.notEnrolled()
	s.readsStep().Return(uint64(0), nil).Once()
	s.writesStep(mock.Anything, mock.Anything).
		Return(true, nil).Once()
	s.entities.On("AddSystemCredentialIfUnchanged", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything).Return(true, nil).Once()
	s.runtimeStore.On("Delete", mock.Anything, mock.Anything, mock.Anything).Return(s.testErr).Once()

	_, svcErr := s.svc.FinishEnrollment(s.ctx, &EnrollmentFinishRequest{EntityID: testUserID,
		SessionToken: testSessionToken, Code: s.currentCode()})

	s.Nil(svcErr)
}

// A suspended entity, or one whose lifespan has ended, cannot start or finish an enrollment, and nothing is
// written. The hold is checked again at the finish, since it can begin after the start.
func (s *ServiceTestSuite) TestEnrollmentRefusesAHeldEntity() {
	cases := []struct {
		name    string
		hold    providers.AccessRefusalReason
		holdErr *tidcommon.ServiceError
		wantErr string
	}{
		{name: "suspended", hold: providers.AccessRefusalReasonSuspended, wantErr: common.ErrorAccountSuspended.Code},
		{name: "expired", hold: providers.AccessRefusalReasonExpired, wantErr: common.ErrorAccountExpired.Code},
		{name: "hold unreadable", holdErr: &tidcommon.InternalServerError,
			wantErr: tidcommon.InternalServerError.Code},
	}
	for _, tc := range cases {
		s.Run("start "+tc.name, func() {
			s.SetupTest()
			s.held(tc.hold, tc.holdErr)
			data, svcErr := s.svc.StartEnrollment(s.ctx, &EnrollmentStartRequest{EntityID: testUserID})
			s.Nil(data)
			s.Require().NotNil(svcErr)
			s.Equal(tc.wantErr, svcErr.Code)
			s.runtimeStore.AssertNotCalled(s.T(), "Put", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
				mock.Anything)
		})
		s.Run("finish "+tc.name, func() {
			s.SetupTest()
			s.held(tc.hold, tc.holdErr)
			result, svcErr := s.svc.FinishEnrollment(s.ctx, &EnrollmentFinishRequest{EntityID: testUserID,
				SessionToken: testSessionToken, Code: s.currentCode()})
			s.Nil(result)
			s.Require().NotNil(svcErr)
			s.Equal(tc.wantErr, svcErr.Code)
			s.entities.AssertNotCalled(s.T(), "AddSystemCredentialIfUnchanged", mock.Anything, mock.Anything,
				mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

func (s *ServiceTestSuite) TestGetTOTPEnrollment() {
	s.Run("enrolled", func() {
		s.SetupTest()
		s.enrolled(1)
		enrollment, err := s.svc.GetTOTPEnrollment(s.ctx, testUserID)
		s.Require().NoError(err)
		s.Equal(&entity.TOTPEnrollment{Enrolled: true, EnrolledAt: mustParseTime("2026-11-20T08:15:00Z")},
			enrollment)
	})
	s.Run("unknown entity", func() {
		s.SetupTest()
		s.entities.On("GetCredentialsByType", mock.Anything, testUserID, mock.Anything).
			Return(nil, entity.ErrEntityNotFound).Once()
		_, err := s.svc.GetTOTPEnrollment(s.ctx, testUserID)
		s.ErrorIs(err, entity.ErrEntityNotFound)
	})
}

// An enrollment started for the entity service is kept under the entity, so finishing it needs no session token.
func (s *ServiceTestSuite) TestStartTOTPEnrollmentKeepsTheEnrollmentUnderTheEntity() {
	s.encrypts()
	s.notEnrolled()
	s.declarative(false)
	s.entities.On("GetEntityProfile", mock.Anything, testUserID).Return(s.user(), nil).Once()
	s.entityTypes.On("GetDisplayAttributesByHandles", mock.Anything, mock.Anything, mock.Anything).
		Return(map[string]string{"employee": "username"}, nil).Once()
	s.runtimeStore.On("Put", mock.Anything, providers.NamespaceTOTPEnrollment, "entity:"+testUserID,
		mock.Anything, int64(testValiditySeconds)).Return(nil).Once()

	start, err := s.svc.StartTOTPEnrollment(s.ctx, testUserID)

	s.Require().NoError(err)
	s.Equal(int64(testValiditySeconds), start.ExpiresIn)
	s.True(strings.HasPrefix(start.URI, "otpauth://totp/Acme%20ID:alice%40example.com?secret="+start.Secret),
		start.URI)
}

func (s *ServiceTestSuite) TestStartTOTPEnrollmentRefusesAnEnrolledEntity() {
	s.enrolled(1)
	s.entities.On("GetEntityProfile", mock.Anything, testUserID).Return(s.user(), nil).Once()

	start, err := s.svc.StartTOTPEnrollment(s.ctx, testUserID)

	s.Nil(start)
	s.ErrorIs(err, entity.ErrTOTPAlreadyEnrolled)
}

func (s *ServiceTestSuite) TestFinishTOTPEnrollment() {
	key := "entity:" + testUserID
	s.decrypts()
	s.pendingUnder(key, testUserID, 0)
	s.notEnrolled()
	s.readsStep().Return(uint64(0), nil).Once()
	s.writesStep(timeStep(s.now), uint64(0)).Return(true, nil).Once()
	s.entities.On("AddSystemCredentialIfUnchanged", mock.Anything, testUserID, authnprovidercm.CredentialTypeTOTP,
		mock.Anything, s.now.Add(-time.Minute)).Return(true, nil).Once()
	s.runtimeStore.On("Delete", mock.Anything, providers.NamespaceTOTPEnrollment, key).Return(nil).Once()

	s.NoError(s.svc.FinishTOTPEnrollment(s.ctx, testUserID, s.currentCode()))
}

// A wrong code with attempts left can be tried again. The last allowed one discards the enrollment, which is then
// reported as ended, as a missing one is.
func (s *ServiceTestSuite) TestFinishTOTPEnrollmentRefusals() {
	key := "entity:" + testUserID
	s.Run("wrong code with attempts left", func() {
		s.SetupTest()
		s.decrypts()
		s.pendingUnder(key, testUserID, 0)
		s.runtimeStore.On("Update", mock.Anything, providers.NamespaceTOTPEnrollment, key, mock.Anything).
			Return(nil).Once()
		s.pendingUnder(key, testUserID, 1)
		s.ErrorIs(s.svc.FinishTOTPEnrollment(s.ctx, testUserID, "000000"), entity.ErrInvalidTOTPCode)
	})
	s.Run("last allowed wrong code", func() {
		s.SetupTest()
		s.decrypts()
		s.pendingUnder(key, testUserID, testMaxAttempts-1)
		s.runtimeStore.On("Delete", mock.Anything, providers.NamespaceTOTPEnrollment, key).Return(nil).Once()
		s.runtimeStore.On("Get", mock.Anything, providers.NamespaceTOTPEnrollment, key).
			Return([]byte(nil), nil).Once()
		s.ErrorIs(s.svc.FinishTOTPEnrollment(s.ctx, testUserID, "000000"), entity.ErrTOTPEnrollmentEnded)
	})
	s.Run("enrollment unreadable after a wrong code", func() {
		s.SetupTest()
		s.decrypts()
		s.pendingUnder(key, testUserID, 0)
		s.runtimeStore.On("Update", mock.Anything, providers.NamespaceTOTPEnrollment, key, mock.Anything).
			Return(nil).Once()
		s.runtimeStore.On("Get", mock.Anything, providers.NamespaceTOTPEnrollment, key).
			Return([]byte(nil), s.testErr).Once()
		err := s.svc.FinishTOTPEnrollment(s.ctx, testUserID, "000000")
		s.Require().Error(err)
		s.NotErrorIs(err, entity.ErrInvalidTOTPCode)
	})
	s.Run("no enrollment", func() {
		s.SetupTest()
		s.runtimeStore.On("Get", mock.Anything, providers.NamespaceTOTPEnrollment, key).
			Return([]byte(nil), nil).Once()
		s.ErrorIs(s.svc.FinishTOTPEnrollment(s.ctx, testUserID, s.currentCode()), entity.ErrTOTPEnrollmentEnded)
	})
	s.Run("suspended", func() {
		s.SetupTest()
		s.held(providers.AccessRefusalReasonSuspended, nil)
		s.ErrorIs(s.svc.FinishTOTPEnrollment(s.ctx, testUserID, s.currentCode()), entity.ErrEntitySuspended)
	})
}

// A failed delete is not returned: the enrollment expires anyway.
func (s *ServiceTestSuite) TestDiscardTOTPEnrollment() {
	for name, deleteErr := range map[string]error{"deleted": nil, "delete fails": s.testErr} {
		s.Run(name, func() {
			s.runtimeStore.On("Delete", mock.Anything, providers.NamespaceTOTPEnrollment, "entity:"+testUserID).
				Return(deleteErr).Once()

			s.svc.DiscardTOTPEnrollment(s.ctx, testUserID)
		})
	}
}

func (s *ServiceTestSuite) TestEntityError() {
	for svcErr, want := range map[*tidcommon.ServiceError]error{
		&ErrorInvalidCode:              entity.ErrInvalidTOTPCode,
		&ErrorInvalidEnrollmentSession: entity.ErrTOTPEnrollmentEnded,
		&ErrorAlreadyEnrolled:          entity.ErrTOTPAlreadyEnrolled,
		&common.ErrorUserNotFound:      entity.ErrEntityNotFound,
		&common.ErrorAccountSuspended:  entity.ErrEntitySuspended,
		&common.ErrorAccountExpired:    entity.ErrEntityExpired,
	} {
		s.ErrorIs(entityError(svcErr), want, svcErr.Code)
	}
	err := entityError(&tidcommon.InternalServerError)
	s.Require().Error(err)
	s.Contains(err.Error(), tidcommon.InternalServerError.Code)
}

func (s *ServiceTestSuite) TestIsLastAcceptedCode() {
	s.False(isLastAcceptedCode(rfcSecret, computeCode(rfcSecret, 0), 0), "no code was accepted at step 0")
	s.True(isLastAcceptedCode(rfcSecret, computeCode(rfcSecret, 5), 5))
	s.False(isLastAcceptedCode(rfcSecret, computeCode(rfcSecret, 6), 5))
}

// mustParseTime parses an RFC 3339 time a test states.
func mustParseTime(value string) time.Time {
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		panic(err)
	}
	return parsed
}
