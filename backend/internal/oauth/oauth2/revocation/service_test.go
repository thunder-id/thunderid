// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package revocation

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	sharedrevocation "github.com/thunder-id/thunderid/internal/revocation"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
	"github.com/thunder-id/thunderid/internal/system/eventbus/securityevent"
	"github.com/thunder-id/thunderid/internal/system/observability/event"
	serviceerror "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/jose/jwtmock"
	"github.com/thunder-id/thunderid/tests/mocks/observability/observabilitymock"
)

const (
	testClientID            = "test-client-id"
	testMaxEntriesPerChange = 100
)

type RevocationServiceTestSuite struct {
	suite.Suite
	jwtServiceMock *jwtmock.JWTServiceInterfaceMock
	storeMock      *revocationStoreInterfaceMock
	obsMock        *observabilitymock.ObservabilityServiceInterfaceMock
	service        RevocationServiceInterface
}

func TestRevocationServiceTestSuite(t *testing.T) {
	suite.Run(t, new(RevocationServiceTestSuite))
}

func (s *RevocationServiceTestSuite) SetupTest() {
	s.jwtServiceMock = jwtmock.NewJWTServiceInterfaceMock(s.T())
	s.storeMock = newRevocationStoreInterfaceMock(s.T())
	s.obsMock = observabilitymock.NewObservabilityServiceInterfaceMock(s.T())
	s.service = newRevocationService(s.jwtServiceMock, s.storeMock, time.Hour, 0, true, true, s.obsMock,
		testMaxEntriesPerChange, nil)
}

// buildToken constructs a JWT-shaped string with the given claims. DecodeJWT only base64-decodes the
// header/payload (signature verification is mocked), so a dummy signature segment is sufficient.
func buildToken(claims map[string]interface{}) string {
	header, _ := json.Marshal(map[string]interface{}{"alg": "RS256", "typ": "JWT"})
	payload, _ := json.Marshal(claims)
	return base64.RawURLEncoding.EncodeToString(header) + "." +
		base64.RawURLEncoding.EncodeToString(payload) + ".sig"
}

func (s *RevocationServiceTestSuite) TestRevokeToken_Success() {
	token := buildToken(map[string]interface{}{
		"jti":       "jti-123",
		"client_id": testClientID,
		"exp":       float64(time.Now().Add(time.Hour).Unix()),
	})
	s.jwtServiceMock.On("VerifyJWTSignature", mock.Anything, token).Return(nil)
	s.storeMock.On("InsertRevokedToken", mock.Anything, mock.MatchedBy(func(rt RevokedToken) bool {
		return rt.JTI == "jti-123" && rt.RevocationReason == RevocationReasonExplicit
	})).Return(true, nil)
	s.obsMock.On("IsEnabled").Return(false)

	revokeOutcome, err := s.service.RevokeToken(context.Background(), token, "", testClientID, testAppID, testActor)
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), RevokeOutcomeRevoked, revokeOutcome)
}

func (s *RevocationServiceTestSuite) TestRevokeToken_RevokesTokenFamily() {
	token := buildToken(map[string]interface{}{
		"jti":       "jti-fam",
		"client_id": testClientID,
		"tfid":      "tfid-77",
		"exp":       float64(time.Now().Add(time.Hour).Unix()),
	})
	s.jwtServiceMock.On("VerifyJWTSignature", mock.Anything, token).Return(nil)
	s.storeMock.On("InsertRevokedToken", mock.Anything, mock.Anything).Return(true, nil)
	s.storeMock.On("insertCriterion", mock.Anything, mock.MatchedBy(func(c revocationCriterion) bool {
		return c.Type == CriterionTypeTokenFamily && c.Value == "tfid-77" &&
			c.Reason == RevocationReasonExplicitTokenFamily
	})).Return(nil)
	s.obsMock.On("IsEnabled").Return(false)

	revokeOutcome, err := s.service.RevokeToken(context.Background(), token, "", testClientID, testAppID, testActor)
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), RevokeOutcomeRevoked, revokeOutcome)
}

// testAppID is the revoking client's application, and testActor the client as the actor of the session's audit
// events.
const testAppID = "app-1"

var testActor = audit.Actor{Type: audit.ActorTypeApplication, ID: testAppID}

// expectTokenRevoked sets up the revocation of a token of the test client that carries tfid-77, and returns it.
func (s *RevocationServiceTestSuite) expectTokenRevoked() string {
	token := buildToken(map[string]interface{}{
		"jti": "jti-fam", "client_id": testClientID, "tfid": "tfid-77",
		"exp": float64(time.Now().Add(time.Hour).Unix()),
	})
	s.jwtServiceMock.On("VerifyJWTSignature", mock.Anything, token).Return(nil)
	s.storeMock.On("InsertRevokedToken", mock.Anything, mock.Anything).Return(true, nil)
	s.obsMock.On("IsEnabled").Return(false)
	return token
}

// expectFamilyRevoked sets up the revocation of that token and of its family, tfid-77, and returns the token.
func (s *RevocationServiceTestSuite) expectFamilyRevoked() string {
	token := s.expectTokenRevoked()
	s.storeMock.On("insertCriterion", mock.Anything, mock.MatchedBy(func(c revocationCriterion) bool {
		return c.Type == CriterionTypeTokenFamily && c.Value == "tfid-77" &&
			c.Reason == RevocationReasonExplicitTokenFamily
	})).Return(nil).Once()
	return token
}

// Revoking a token family takes the revoking application's participant out of its session, with the client as the
// actor.
func (s *RevocationServiceTestSuite) TestRevokeToken_RemovesTheRevokingApplicationsParticipant() {
	token := s.expectFamilyRevoked()
	sessions := newParticipantRemoverMock(s.T())
	sessions.EXPECT().RemoveParticipant(mock.Anything, "tfid-77", "app-1",
		audit.Actor{Type: audit.ActorTypeApplication, ID: "app-1"}).Return(nil).Once()
	s.Require().NoError(SetParticipantRemover(s.service, sessions))

	revokeOutcome, err := s.service.RevokeToken(context.Background(), token, "", testClientID, testAppID, testActor)

	s.NoError(err)
	s.Equal(RevokeOutcomeRevoked, revokeOutcome)
}

// The token is revoked whether or not its participant can be removed, so a failed removal still succeeds.
func (s *RevocationServiceTestSuite) TestRevokeToken_AFailedParticipantRemovalStillSucceeds() {
	token := s.expectFamilyRevoked()
	sessions := newParticipantRemoverMock(s.T())
	sessions.EXPECT().RemoveParticipant(mock.Anything, "tfid-77", "app-1", mock.Anything).
		Return(errors.New("db down")).Once()
	s.Require().NoError(SetParticipantRemover(s.service, sessions))

	revokeOutcome, err := s.service.RevokeToken(context.Background(), token, "", testClientID, testAppID, testActor)

	s.NoError(err)
	s.Equal(RevokeOutcomeRevoked, revokeOutcome)
}

// Without a session service, nothing tracks the participant to remove.
func (s *RevocationServiceTestSuite) TestRevokeToken_WithoutSessionsRemovesNoParticipant() {
	token := s.expectFamilyRevoked()

	revokeOutcome, err := s.service.RevokeToken(context.Background(), token, "", testClientID, testAppID, testActor)

	s.NoError(err)
	s.Equal(RevokeOutcomeRevoked, revokeOutcome)
}

// Without the revoking client's application there is no participant to remove.
func (s *RevocationServiceTestSuite) TestRevokeToken_WithoutAnApplicationRemovesNoParticipant() {
	token := s.expectFamilyRevoked()
	// No expectation is set, so a removal fails the case.
	s.Require().NoError(SetParticipantRemover(s.service, newParticipantRemoverMock(s.T())))

	revokeOutcome, err := s.service.RevokeToken(context.Background(), token, "", testClientID, "", testActor)

	s.NoError(err)
	s.Equal(RevokeOutcomeRevoked, revokeOutcome)
}

// With family revocation off, a revocation revokes only its token, so it leaves the participant in its session.
func (s *RevocationServiceTestSuite) TestRevokeToken_WithoutFamilyRevocationRemovesNoParticipant() {
	s.service = newRevocationService(s.jwtServiceMock, s.storeMock, time.Hour, 0, false, true, s.obsMock,
		testMaxEntriesPerChange, nil)
	token := s.expectTokenRevoked()
	s.Require().NoError(SetParticipantRemover(s.service, newParticipantRemoverMock(s.T())))

	revokeOutcome, err := s.service.RevokeToken(context.Background(), token, "", testClientID, testAppID, testActor)

	s.NoError(err)
	s.Equal(RevokeOutcomeRevoked, revokeOutcome)
	s.storeMock.AssertNotCalled(s.T(), "insertCriterion", mock.Anything, mock.Anything)
}

func (s *RevocationServiceTestSuite) TestSetParticipantRemover_RejectsAnotherService() {
	err := SetParticipantRemover(NewRevocationServiceInterfaceMock(s.T()), newParticipantRemoverMock(s.T()))

	s.ErrorContains(err, "does not support participant remover injection")
}

func (s *RevocationServiceTestSuite) TestRevokeToken_PublishesAuditEvent() {
	token := buildToken(map[string]interface{}{"jti": "jti-evt", "client_id": testClientID})
	s.jwtServiceMock.On("VerifyJWTSignature", mock.Anything, token).Return(nil)
	s.storeMock.On("InsertRevokedToken", mock.Anything, mock.Anything).Return(true, nil)
	s.obsMock.On("IsEnabled").Return(true)
	s.obsMock.On("PublishEvent", mock.Anything, mock.Anything).Return()

	revokeOutcome, err := s.service.RevokeToken(context.Background(), token, "refresh_token", testClientID, testAppID,
		testActor)
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), RevokeOutcomeRevoked, revokeOutcome)
}

func (s *RevocationServiceTestSuite) TestRevokeToken_InvalidSignatureIsNoOp() {
	token := buildToken(map[string]interface{}{"jti": "jti-123", "client_id": testClientID})
	s.jwtServiceMock.On("VerifyJWTSignature", mock.Anything, token).Return(&serviceerror.ServiceError{
		Type: serviceerror.ServerErrorType, Code: "INVALID_SIGNATURE",
	})

	revokeOutcome, err := s.service.RevokeToken(context.Background(), token, "", testClientID, testAppID, testActor)
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), RevokeOutcomeRevoked, revokeOutcome)
	s.storeMock.AssertNotCalled(s.T(), "InsertRevokedToken", mock.Anything, mock.Anything)
}

func (s *RevocationServiceTestSuite) TestRevokeToken_ExpiredTokenStillRevocable() {
	token := buildToken(map[string]interface{}{
		"jti":       "jti-expired",
		"client_id": testClientID,
		"exp":       float64(time.Now().Add(-time.Hour).Unix()),
	})
	s.jwtServiceMock.On("VerifyJWTSignature", mock.Anything, token).Return(nil)
	s.storeMock.On("InsertRevokedToken", mock.Anything, mock.Anything).Return(true, nil)
	s.obsMock.On("IsEnabled").Return(false)

	revokeOutcome, err := s.service.RevokeToken(context.Background(), token, "", testClientID, testAppID, testActor)
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), RevokeOutcomeRevoked, revokeOutcome)
}

func (s *RevocationServiceTestSuite) TestRevokeToken_NotOwnedByClient() {
	token := buildToken(map[string]interface{}{"jti": "jti-123", "client_id": "another-client"})
	s.jwtServiceMock.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	revokeOutcome, err := s.service.RevokeToken(context.Background(), token, "", testClientID, testAppID, testActor)
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), RevokeOutcomeNotOwned, revokeOutcome)
	s.storeMock.AssertNotCalled(s.T(), "InsertRevokedToken", mock.Anything, mock.Anything)
}

// A refresh token carries no client_id claim (its owning client is the subject), so ownership must be
// enforced via sub: a refresh token presented by a different client is rejected per RFC 7009 §2.1.
func (s *RevocationServiceTestSuite) TestRevokeToken_RefreshTokenNotOwnedByClient() {
	token := buildToken(map[string]interface{}{"jti": "rt-jti", "sub": "another-client"})
	s.jwtServiceMock.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	revokeOutcome, err := s.service.RevokeToken(context.Background(), token, "", testClientID, testAppID, testActor)
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), RevokeOutcomeNotOwned, revokeOutcome)
	s.storeMock.AssertNotCalled(s.T(), "InsertRevokedToken", mock.Anything, mock.Anything)
}

// A refresh token whose subject is the authenticated client is owned by it and revoked.
func (s *RevocationServiceTestSuite) TestRevokeToken_RefreshTokenOwnedBySubjectSucceeds() {
	token := buildToken(map[string]interface{}{"jti": "rt-jti", "sub": testClientID})
	s.jwtServiceMock.On("VerifyJWTSignature", mock.Anything, token).Return(nil)
	s.storeMock.On("InsertRevokedToken", mock.Anything, mock.Anything).Return(true, nil)
	s.obsMock.On("IsEnabled").Return(false)

	revokeOutcome, err := s.service.RevokeToken(context.Background(), token, "", testClientID, testAppID, testActor)
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), RevokeOutcomeRevoked, revokeOutcome)
}

func (s *RevocationServiceTestSuite) TestRevokeToken_NoJtiIsNoOp() {
	token := buildToken(map[string]interface{}{"client_id": testClientID})
	s.jwtServiceMock.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	revokeOutcome, err := s.service.RevokeToken(context.Background(), token, "", testClientID, testAppID, testActor)
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), RevokeOutcomeRevoked, revokeOutcome)
	s.storeMock.AssertNotCalled(s.T(), "InsertRevokedToken", mock.Anything, mock.Anything)
}

func (s *RevocationServiceTestSuite) TestRevokeToken_StoreErrorReturnsError() {
	token := buildToken(map[string]interface{}{"jti": "jti-123", "client_id": testClientID})
	s.jwtServiceMock.On("VerifyJWTSignature", mock.Anything, token).Return(nil)
	s.storeMock.On("InsertRevokedToken", mock.Anything, mock.Anything).Return(false, errors.New("db error"))

	revokeOutcome, err := s.service.RevokeToken(context.Background(), token, "", testClientID, testAppID, testActor)
	assert.Error(s.T(), err)
	assert.Equal(s.T(), RevokeOutcomeRevoked, revokeOutcome)
	assert.Contains(s.T(), err.Error(), "failed to record token revocation")
}

func (s *RevocationServiceTestSuite) TestRevokeRefreshToken_RecordsWithRotationReason() {
	revoker := s.service.(RefreshTokenRevokerInterface)
	expiry := time.Now().Add(time.Hour).UTC()
	s.storeMock.On("InsertRevokedToken", mock.Anything, mock.MatchedBy(func(rt RevokedToken) bool {
		return rt.JTI == "rotated-jti" &&
			rt.RevocationReason == RevocationReasonRefreshRotation &&
			rt.ExpiryTime.Equal(expiry)
	})).Return(true, nil)

	err := revoker.RevokeRefreshToken(context.Background(), "rotated-jti", expiry)
	assert.NoError(s.T(), err)
}

func (s *RevocationServiceTestSuite) TestRevokeRefreshToken_EmptyJTIIsNoOp() {
	revoker := s.service.(RefreshTokenRevokerInterface)

	err := revoker.RevokeRefreshToken(context.Background(), "", time.Now().UTC())
	assert.NoError(s.T(), err)
	s.storeMock.AssertNotCalled(s.T(), "InsertRevokedToken", mock.Anything, mock.Anything)
}

func (s *RevocationServiceTestSuite) TestRevokeRefreshToken_StoreErrorPropagates() {
	revoker := s.service.(RefreshTokenRevokerInterface)
	s.storeMock.On("InsertRevokedToken", mock.Anything, mock.Anything).
		Return(false, errors.New("runtime persistent database unavailable"))

	err := revoker.RevokeRefreshToken(context.Background(), "jti-x", time.Now().UTC())
	assert.Error(s.T(), err)
}

func TestRevokeTokenFamily_WritesTokenFamilyCriterion(t *testing.T) {
	store := newRevocationStoreInterfaceMock(t)
	var captured revocationCriterion
	store.On("insertCriterion", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			captured = args.Get(1).(revocationCriterion)
		}).
		Return(nil)

	revoker := newRevocationService(nil, store, time.Hour, 0, false, true, nil, testMaxEntriesPerChange, nil)
	err := revoker.RevokeTokenFamily(context.Background(), "tfid-abc", RevocationReasonSessionLogout)

	assert.NoError(t, err)
	assert.Equal(t, CriterionTypeTokenFamily, captured.Type)
	assert.Equal(t, "tfid-abc", captured.Value)
	assert.Equal(t, RevocationReasonSessionLogout, captured.Reason)
	assert.WithinDuration(t, captured.RevokedAt.Add(time.Hour), captured.ExpiryTime, time.Second)
}

func TestRevokeTokenFamily_EmptyIDIsNoOp(t *testing.T) {
	store := newRevocationStoreInterfaceMock(t)
	// No insertCriterion expectation: an empty tfid must not write.
	revoker := newRevocationService(nil, store, time.Hour, 0, false, true, nil, testMaxEntriesPerChange, nil)

	err := revoker.RevokeTokenFamily(context.Background(), "", RevocationReasonSessionLogout)
	assert.NoError(t, err)
	store.AssertNotCalled(t, "insertCriterion", mock.Anything, mock.Anything)
}

func TestIsTokenFamilyRevoked_ReadsTheDenyList(t *testing.T) {
	cases := []struct {
		name     string
		revoked  bool
		storeErr error
	}{
		{name: "revoked family", revoked: true},
		{name: "live family"},
		{name: "deny list unavailable", storeErr: errors.New("db down")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := newRevocationStoreInterfaceMock(t)
			store.On("areCriteriaRevoked", mock.Anything,
				[]Criterion{{Type: CriterionTypeTokenFamily, Value: "tfid-1"}}, mock.Anything).
				Return(tc.revoked, tc.storeErr)
			revoker := newRevocationService(nil, store, time.Hour, 0, false, true, nil, testMaxEntriesPerChange, nil)

			revoked, err := revoker.IsTokenFamilyRevoked(context.Background(), "tfid-1")

			assert.ErrorIs(t, err, tc.storeErr)
			assert.Equal(t, tc.revoked, revoked)
		})
	}
}

func TestIsTokenFamilyRevoked_SkipsTheDenyList(t *testing.T) {
	cases := []struct {
		name             string
		denyListEnforced bool
		tokenFamilyID    string
	}{
		{name: "token revocation disabled", tokenFamilyID: "tfid-1"},
		{name: "empty family", denyListEnforced: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// No areCriteriaRevoked expectation: the check must not read the deny list.
			store := newRevocationStoreInterfaceMock(t)
			revoker := newRevocationService(nil, store, time.Hour, 0, false, tc.denyListEnforced, nil,
				testMaxEntriesPerChange, nil)

			revoked, err := revoker.IsTokenFamilyRevoked(context.Background(), tc.tokenFamilyID)

			assert.NoError(t, err)
			assert.False(t, revoked)
		})
	}
}

func (s *RevocationServiceTestSuite) TestRevokeCriteriaBatch_UsesCutoffAsRevokedAt() {
	store := newRevocationStoreInterfaceMock(s.T())
	cutoff := time.Now().UTC().Add(-time.Minute).Truncate(time.Second)
	store.On("insertCriteria", mock.Anything, mock.MatchedBy(func(rows []revocationCriterion) bool {
		return len(rows) == 1 && rows[0].Type == CriterionTypeApplicationID &&
			rows[0].Value == "app-123" &&
			rows[0].Reason == RevocationReasonApplicationSecretRegenerated &&
			rows[0].RevokedAt.Equal(cutoff)
	})).Return(nil)

	revoker := newRevocationService(nil, store, time.Hour, 0, false, true, nil, testMaxEntriesPerChange, nil)
	svcErr := revoker.RevokeCriteriaBatch(context.Background(), []CriteriaRevocation{{
		Criterion: Criterion{Type: CriterionTypeApplicationID, Value: "app-123"},
		Mode:      RevocationModeBeforeAction,
		Cutoff:    cutoff,
		Reason:    RevocationReasonApplicationSecretRegenerated,
	}})

	s.Nil(svcErr)
}

func (s *RevocationServiceTestSuite) TestRevokeCriteriaBatch_WritesTheOrganizationUnitScopedTypes() {
	types := []CriterionType{CriterionTypeSubjectOU, CriterionTypeApplicationKeyOU, CriterionTypeEntityScopeOU,
		CriterionTypeEntityScopeSubtreeOU, CriterionTypeAudienceOU}
	store := newRevocationStoreInterfaceMock(s.T())
	store.On("insertCriteria", mock.Anything, mock.MatchedBy(func(rows []revocationCriterion) bool {
		if len(rows) != len(types) {
			return false
		}
		for i, row := range rows {
			if row.Type != types[i] {
				return false
			}
		}
		return true
	})).Return(nil)
	revocations := make([]CriteriaRevocation, 0, len(types))
	for _, criterionType := range types {
		revocations = append(revocations, CriteriaRevocation{
			Criterion: Criterion{Type: criterionType, Value: "digest-" + string(criterionType)},
			Mode:      RevocationModeBeforeAction,
			Cutoff:    time.Now().UTC(),
			Reason:    RevocationReason("resource_unshared"),
		})
	}

	revoker := newRevocationService(nil, store, time.Hour, 0, false, true, nil, testMaxEntriesPerChange, nil)

	s.Nil(revoker.RevokeCriteriaBatch(context.Background(), revocations))
}

func TestRevokeTokenFamily_PropagatesStoreError(t *testing.T) {
	store := newRevocationStoreInterfaceMock(t)
	store.On("insertCriterion", mock.Anything, mock.Anything).Return(errors.New("db down"))

	revoker := newRevocationService(nil, store, time.Hour, 0, false, true, nil, testMaxEntriesPerChange, nil)
	err := revoker.RevokeTokenFamily(context.Background(), "tfid-abc", RevocationReasonRefreshReplay)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "db down")
}

func TestRevokeTokenFamily_NonPositiveTTLFallsBack(t *testing.T) {
	store := newRevocationStoreInterfaceMock(t)
	var captured revocationCriterion
	store.On("insertCriterion", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			captured = args.Get(1).(revocationCriterion)
		}).
		Return(nil)

	revoker := newRevocationService(nil, store, 0, 0, false, true, nil, testMaxEntriesPerChange, nil)
	err := revoker.RevokeTokenFamily(context.Background(), "tfid-abc", RevocationReasonCodeReplay)
	assert.NoError(t, err)
	assert.WithinDuration(t, captured.RevokedAt.Add(defaultTokenFamilyRevocationTTL), captured.ExpiryTime, time.Second)
}

func (s *RevocationServiceTestSuite) TestRevokeCriteriaBatch_RequestedTTLExtendsTheRow() {
	store := newRevocationStoreInterfaceMock(s.T())
	requested := 30 * 24 * time.Hour
	before := time.Now().UTC()
	store.On("insertCriteria", mock.Anything, mock.MatchedBy(func(rows []revocationCriterion) bool {
		return len(rows) == 1 && rows[0].ExpiryTime.After(before.Add(requested-time.Minute)) &&
			rows[0].ExpiryTime.Before(before.Add(requested+time.Minute))
	})).Return(nil)

	revoker := newRevocationService(nil, store, time.Hour, 0, false, true, nil, testMaxEntriesPerChange, nil)
	svcErr := revoker.RevokeCriteriaBatch(context.Background(), []CriteriaRevocation{{
		Criterion: Criterion{Type: CriterionTypeApplicationKey, Value: "client-long-lived"},
		Mode:      RevocationModeAll,
		Reason:    RevocationReasonUserDeleted,
		TTL:       requested,
	}})

	s.Nil(svcErr)
}

func (s *RevocationServiceTestSuite) TestRevokeCriteriaBatch_ShorterRequestedTTLKeepsTheConfiguredLifetime() {
	store := newRevocationStoreInterfaceMock(s.T())
	configured := 24 * time.Hour
	before := time.Now().UTC()
	store.On("insertCriteria", mock.Anything, mock.MatchedBy(func(rows []revocationCriterion) bool {
		return len(rows) == 1 && rows[0].ExpiryTime.After(before.Add(configured-time.Minute))
	})).Return(nil)

	revoker := newRevocationService(nil, store, configured, 0, false, true, nil, testMaxEntriesPerChange, nil)
	svcErr := revoker.RevokeCriteriaBatch(context.Background(), []CriteriaRevocation{{
		Criterion: Criterion{Type: CriterionTypeApplicationKey, Value: "client-short-lived"},
		Mode:      RevocationModeAll,
		Reason:    RevocationReasonUserDeleted,
		TTL:       time.Minute,
	}})

	s.Nil(svcErr)
}

func (s *RevocationServiceTestSuite) TestRevokeCriteriaBatch_ZeroTTLUsesTheConfiguredLifetime() {
	store := newRevocationStoreInterfaceMock(s.T())
	configured := 2 * time.Hour
	before := time.Now().UTC()
	store.On("insertCriteria", mock.Anything, mock.MatchedBy(func(rows []revocationCriterion) bool {
		return len(rows) == 1 && rows[0].ExpiryTime.After(before.Add(configured-time.Minute)) &&
			rows[0].ExpiryTime.Before(before.Add(configured+time.Minute))
	})).Return(nil)

	revoker := newRevocationService(nil, store, configured, 0, false, true, nil, testMaxEntriesPerChange, nil)
	svcErr := revoker.RevokeCriteriaBatch(context.Background(), []CriteriaRevocation{{
		Criterion: Criterion{Type: CriterionTypeSubject, Value: "user-1"},
		Mode:      RevocationModeAll,
		Reason:    RevocationReasonUserDeleted,
		TTL:       0,
	}})

	s.Nil(svcErr)
}

func (s *RevocationServiceTestSuite) TestRevokeCriteriaBatch_EmptySliceSkipsTheStore() {
	store := newRevocationStoreInterfaceMock(s.T())

	revoker := newRevocationService(nil, store, time.Hour, 0, false, true, nil, testMaxEntriesPerChange, nil)
	svcErr := revoker.RevokeCriteriaBatch(context.Background(), nil)

	s.Nil(svcErr)
	store.AssertNotCalled(s.T(), "insertCriteria", mock.Anything, mock.Anything)
}

func (s *RevocationServiceTestSuite) TestRevokeCriteriaBatch_EmptyValuesAreFilteredNotWritten() {
	store := newRevocationStoreInterfaceMock(s.T())

	revoker := newRevocationService(nil, store, time.Hour, 0, false, true, nil, testMaxEntriesPerChange, nil)
	svcErr := revoker.RevokeCriteriaBatch(context.Background(), []CriteriaRevocation{
		{Criterion: Criterion{Type: CriterionTypeSubject, Value: ""}, Mode: RevocationModeAll,
			Reason: RevocationReasonUserDeleted},
	})

	s.Nil(svcErr)
	store.AssertNotCalled(s.T(), "insertCriteria", mock.Anything, mock.Anything)
}

func (s *RevocationServiceTestSuite) TestRevokeCriteriaBatch_OneInvalidEntryWritesNothing() {
	store := newRevocationStoreInterfaceMock(s.T())

	revoker := newRevocationService(nil, store, time.Hour, 0, false, true, nil, testMaxEntriesPerChange, nil)
	svcErr := revoker.RevokeCriteriaBatch(context.Background(), []CriteriaRevocation{
		{Criterion: Criterion{Type: CriterionTypeEntityScope, Value: "digest-1"},
			Mode: RevocationModeBeforeAction, Cutoff: time.Now().UTC(),
			Reason: RevocationReasonRoleAssignmentRemoved},
		{Criterion: Criterion{Type: CriterionTypeEntityScope, Value: "digest-2"},
			Mode: RevocationModeBeforeAction, Reason: RevocationReasonRoleAssignmentRemoved},
	})

	s.Require().NotNil(svcErr)
	s.Equal(serviceerror.InternalServerError.Code, svcErr.Code)
	store.AssertNotCalled(s.T(), "insertCriteria", mock.Anything, mock.Anything)
}

func (s *RevocationServiceTestSuite) TestRevokeCriteriaBatch_WritesEveryEntryInOneCall() {
	store := newRevocationStoreInterfaceMock(s.T())
	before := time.Now().UTC()
	boundaryCutoff := before.Add(-time.Minute).Truncate(time.Second)
	store.On("insertCriteria", mock.Anything, mock.MatchedBy(func(rows []revocationCriterion) bool {
		if len(rows) != 2 {
			return false
		}
		// A terminal entry's RevokedAt is the time of the call.
		return rows[0].Type == CriterionTypeApplicationKey && rows[0].Value == "client-1" &&
			!rows[0].RevokedAt.Before(before) &&
			rows[1].Type == CriterionTypeEntityScope && rows[1].Value == "digest-1" &&
			rows[1].RevokedAt.Equal(boundaryCutoff)
	})).Return(nil)

	revoker := newRevocationService(nil, store, time.Hour, 0, false, true, nil, testMaxEntriesPerChange, nil)
	svcErr := revoker.RevokeCriteriaBatch(context.Background(), []CriteriaRevocation{
		{Criterion: Criterion{Type: CriterionTypeApplicationKey, Value: "client-1"},
			Mode: RevocationModeAll, Reason: RevocationReasonUserDeleted},
		{Criterion: Criterion{Type: CriterionTypeEntityScope, Value: "digest-1"},
			Mode: RevocationModeBeforeAction, Cutoff: boundaryCutoff,
			Reason: RevocationReasonRoleAssignmentRemoved},
	})

	s.Nil(svcErr)
}

func (s *RevocationServiceTestSuite) TestRevokeCriteriaBatch_PropagatesStoreError() {
	store := newRevocationStoreInterfaceMock(s.T())
	store.On("insertCriteria", mock.Anything, mock.Anything).Return(errors.New("db down"))

	revoker := newRevocationService(nil, store, time.Hour, 0, false, true, nil, testMaxEntriesPerChange, nil)
	svcErr := revoker.RevokeCriteriaBatch(context.Background(), []CriteriaRevocation{
		{Criterion: Criterion{Type: CriterionTypeSubject, Value: "user-1"}, Mode: RevocationModeAll,
			Reason: RevocationReasonUserDeleted},
	})

	s.Require().NotNil(svcErr)
	s.Equal(serviceerror.InternalServerError.Code, svcErr.Code)
}

func (s *RevocationServiceTestSuite) TestRevokeCriteriaBatch_OverTheCapWritesNothing() {
	store := newRevocationStoreInterfaceMock(s.T())
	cutoff := time.Now().UTC()

	revoker := newRevocationService(nil, store, time.Hour, 0, false, true, nil, 1, nil)
	svcErr := revoker.RevokeCriteriaBatch(context.Background(), []CriteriaRevocation{
		{Criterion: Criterion{Type: CriterionTypeEntityScope, Value: "digest-1"},
			Mode: RevocationModeBeforeAction, Cutoff: cutoff, Reason: RevocationReasonRoleDeleted},
		{Criterion: Criterion{Type: CriterionTypeEntityScope, Value: "digest-2"},
			Mode: RevocationModeBeforeAction, Cutoff: cutoff, Reason: RevocationReasonRoleDeleted},
	})

	s.Require().NotNil(svcErr)
	s.Equal(serviceerror.ClientErrorType, svcErr.Type)
	s.Equal(sharedrevocation.ErrorEntryLimitExceeded.Code, svcErr.Code)
	s.Equal("The change would record 2 revocation entries, more than the 1 allowed for one change",
		svcErr.ErrorDescription.String())
	store.AssertNotCalled(s.T(), "insertCriteria", mock.Anything, mock.Anything)
}

func (s *RevocationServiceTestSuite) TestRevokeCriteriaBatch_ExactlyTheCapIsWritten() {
	store := newRevocationStoreInterfaceMock(s.T())
	store.On("insertCriteria", mock.Anything, mock.MatchedBy(func(rows []revocationCriterion) bool {
		return len(rows) == 2
	})).Return(nil)
	cutoff := time.Now().UTC()

	revoker := newRevocationService(nil, store, time.Hour, 0, false, true, nil, 2, nil)
	svcErr := revoker.RevokeCriteriaBatch(context.Background(), []CriteriaRevocation{
		{Criterion: Criterion{Type: CriterionTypeEntityScope, Value: "digest-1"},
			Mode: RevocationModeBeforeAction, Cutoff: cutoff, Reason: RevocationReasonRoleDeleted},
		{Criterion: Criterion{Type: CriterionTypeEntityScope, Value: "digest-2"},
			Mode: RevocationModeBeforeAction, Cutoff: cutoff, Reason: RevocationReasonRoleDeleted},
	})

	s.Nil(svcErr)
}

func (s *RevocationServiceTestSuite) TestRevokeCriteriaBatch_ZeroCapRefusesEveryRevocation() {
	store := newRevocationStoreInterfaceMock(s.T())

	revoker := newRevocationService(nil, store, time.Hour, 0, false, true, nil, 0, nil)
	svcErr := revoker.RevokeCriteriaBatch(context.Background(), []CriteriaRevocation{
		{Criterion: Criterion{Type: CriterionTypeSubject, Value: "user-1"}, Mode: RevocationModeAll,
			Reason: RevocationReasonUserDeleted},
	})

	s.Require().NotNil(svcErr)
	s.Equal(sharedrevocation.ErrorEntryLimitExceeded.Code, svcErr.Code)
	store.AssertNotCalled(s.T(), "insertCriteria", mock.Anything, mock.Anything)
}

func (s *RevocationServiceTestSuite) TestRevokeCriteriaBatch_RepeatedCriterionIsWrittenOnceAndCountedOnce() {
	store := newRevocationStoreInterfaceMock(s.T())
	store.On("insertCriteria", mock.Anything, mock.MatchedBy(func(rows []revocationCriterion) bool {
		return len(rows) == 1 && rows[0].Value == "digest-1"
	})).Return(nil).Once()
	cutoff := time.Now().UTC()
	repeated := CriteriaRevocation{Criterion: Criterion{Type: CriterionTypeEntityScope, Value: "digest-1"},
		Mode: RevocationModeBeforeAction, Cutoff: cutoff, Reason: RevocationReasonRolePermissionRemoved}

	revoker := newRevocationService(nil, store, time.Hour, 0, false, true, nil, 1, nil)
	svcErr := revoker.RevokeCriteriaBatch(context.Background(), []CriteriaRevocation{repeated, repeated})

	s.Nil(svcErr)
}

func (s *RevocationServiceTestSuite) TestRevokeCriteriaBatch_DifferingRepeatsAreWrittenOnceAndCountedOnce() {
	cutoff := time.Now().UTC()
	boundary := CriteriaRevocation{Criterion: Criterion{Type: CriterionTypeEntityScope, Value: "digest-1"},
		Mode: RevocationModeBeforeAction, Cutoff: cutoff, Reason: RevocationReasonRolePermissionRemoved}
	later := boundary
	later.Cutoff = cutoff.Add(time.Minute)
	store := newRevocationStoreInterfaceMock(s.T())
	store.On("insertCriteria", mock.Anything, mock.MatchedBy(func(rows []revocationCriterion) bool {
		return len(rows) == 1 && rows[0].Value == boundary.Criterion.Value && rows[0].RevokedAt.Equal(cutoff)
	})).Return(nil).Once()

	revoker := newRevocationService(nil, store, time.Hour, 0, false, true, nil, 1, nil)
	svcErr := revoker.RevokeCriteriaBatch(context.Background(), []CriteriaRevocation{boundary, later})

	s.Nil(svcErr)
}

// A boundary row lives until the last token it covers has expired and its leeway has passed: that
// token was issued at the cutoff, which a suspension sets ahead of the write.
func (s *RevocationServiceTestSuite) TestRevokeCriteriaBatch_ExpiryCountsFromACutoffAheadAndAddsTheLeeway() {
	store := newRevocationStoreInterfaceMock(s.T())
	configured := time.Hour
	leeway := 30 * time.Second
	cutoff := time.Now().UTC().Add(leeway)
	store.On("insertCriteria", mock.Anything, mock.MatchedBy(func(rows []revocationCriterion) bool {
		return len(rows) == 1 && rows[0].RevokedAt.Equal(cutoff) &&
			rows[0].ExpiryTime.Equal(cutoff.Add(configured+leeway))
	})).Return(nil)

	revoker := newRevocationService(nil, store, configured, leeway, false, true, nil, testMaxEntriesPerChange, nil)
	svcErr := revoker.RevokeCriteriaBatch(context.Background(), []CriteriaRevocation{{
		Criterion: Criterion{Type: CriterionTypeSubject, Value: "user-1"},
		Mode:      RevocationModeBeforeAction,
		Cutoff:    cutoff,
		Reason:    RevocationReasonIdentitySuspended,
	}})

	s.Nil(svcErr)
}

// A criteria revocation that cannot be stored is published for an operator to alert on, naming the
// reason and the target.
func (s *RevocationServiceTestSuite) TestRevokeCriteriaBatch_StoreFailureIsPublished() {
	for _, tc := range []struct {
		criterion Criterion
		dataKey   string
	}{
		{Criterion{Type: CriterionTypeSubject, Value: "user-1"}, event.DataKey.Subject},
		{Criterion{Type: CriterionTypeApplicationKey, Value: "client-1"}, event.DataKey.ClientID},
	} {
		s.Run(string(tc.criterion.Type), func() {
			store := newRevocationStoreInterfaceMock(s.T())
			store.On("insertCriteria", mock.Anything, mock.Anything).Return(errors.New("db unavailable"))
			obsMock := observabilitymock.NewObservabilityServiceInterfaceMock(s.T())
			obsMock.On("IsEnabled").Return(true)
			var published *providers.Event
			obsMock.On("PublishEvent", mock.Anything, mock.Anything).
				Run(func(args mock.Arguments) { published = args.Get(1).(*providers.Event) }).Once()

			revoker := newRevocationService(nil, store, time.Hour, 0, false, true, obsMock,
				testMaxEntriesPerChange, nil)
			svcErr := revoker.RevokeCriteriaBatch(context.Background(), []CriteriaRevocation{{
				Criterion: tc.criterion,
				Mode:      RevocationModeBeforeAction,
				Cutoff:    time.Now().UTC(),
				Reason:    RevocationReasonIdentitySuspended,
			}})

			s.Require().NotNil(svcErr)
			s.Equal(serviceerror.ServerErrorType, svcErr.Type)
			s.Require().NotNil(published)
			s.Equal(string(event.EventTypeTokenRevocationFailed), published.Type)
			s.Equal(providers.StatusFailure, published.Status)
			s.Equal(string(RevocationReasonIdentitySuspended), published.Data[event.DataKey.RevocationReason])
			s.Equal(string(tc.criterion.Type), published.Data[event.DataKey.CriterionType])
			s.Equal(tc.criterion.Value, published.Data[tc.dataKey])
		})
	}
}

// A terminal row counts from the write, plus the leeway.
func (s *RevocationServiceTestSuite) TestRevokeCriteriaBatch_TerminalExpiryAddsTheLeeway() {
	store := newRevocationStoreInterfaceMock(s.T())
	configured := time.Hour
	leeway := 30 * time.Second
	before := time.Now().UTC()
	store.On("insertCriteria", mock.Anything, mock.MatchedBy(func(rows []revocationCriterion) bool {
		return len(rows) == 1 && !rows[0].ExpiryTime.Before(before.Add(configured+leeway)) &&
			rows[0].ExpiryTime.Before(before.Add(configured+leeway+time.Minute))
	})).Return(nil)

	revoker := newRevocationService(nil, store, configured, leeway, false, true, nil, testMaxEntriesPerChange, nil)
	svcErr := revoker.RevokeCriteriaBatch(context.Background(), []CriteriaRevocation{{
		Criterion: Criterion{Type: CriterionTypeSubject, Value: "user-1"},
		Mode:      RevocationModeAll,
		Reason:    RevocationReasonUserDeleted,
	}})

	s.Nil(svcErr)
}

// A token is accepted until exp plus the leeway, so its row lives that long too.
func (s *RevocationServiceTestSuite) TestRevokeToken_ExpiryAddsTheLeeway() {
	leeway := 30 * time.Second
	exp := time.Now().Add(time.Hour).Truncate(time.Second).UTC()
	token := buildToken(map[string]interface{}{"jti": "jti-leeway", "client_id": testClientID,
		"exp": float64(exp.Unix())})
	s.jwtServiceMock.On("VerifyJWTSignature", mock.Anything, token).Return(nil)
	s.storeMock.On("InsertRevokedToken", mock.Anything, mock.MatchedBy(func(rt RevokedToken) bool {
		return rt.JTI == "jti-leeway" && rt.ExpiryTime.Equal(exp.Add(leeway))
	})).Return(true, nil)
	s.obsMock.On("IsEnabled").Return(false)

	revoker := newRevocationService(s.jwtServiceMock, s.storeMock, time.Hour, leeway, false, true, s.obsMock,
		testMaxEntriesPerChange, nil)
	revokeOutcome, err := revoker.RevokeToken(context.Background(), token, "", testClientID, testAppID, testActor)

	s.NoError(err)
	s.Equal(RevokeOutcomeRevoked, revokeOutcome)
}

func (s *RevocationServiceTestSuite) TestRevokeRefreshToken_ExpiryAddsTheLeeway() {
	leeway := 30 * time.Second
	expiry := time.Now().Add(time.Hour).UTC()
	s.storeMock.On("InsertRevokedToken", mock.Anything, mock.MatchedBy(func(rt RevokedToken) bool {
		return rt.JTI == "rotated-jti" && rt.ExpiryTime.Equal(expiry.Add(leeway))
	})).Return(true, nil)

	revoker := newRevocationService(nil, s.storeMock, time.Hour, leeway, false, true, nil, testMaxEntriesPerChange, nil)
	err := revoker.(RefreshTokenRevokerInterface).RevokeRefreshToken(context.Background(), "rotated-jti", expiry)

	s.NoError(err)
}

// A token family row lives the configured lifetime plus the leeway.
func (s *RevocationServiceTestSuite) TestRevokeTokenFamily_ExpiryAddsTheLeeway() {
	leeway := 30 * time.Second
	var captured revocationCriterion
	s.storeMock.On("insertCriterion", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) { captured = args.Get(1).(revocationCriterion) }).Return(nil)

	revoker := newRevocationService(nil, s.storeMock, time.Hour, leeway, false, true, nil, testMaxEntriesPerChange, nil)
	err := revoker.RevokeTokenFamily(context.Background(), "tfid-1", RevocationReasonExplicitTokenFamily)

	s.Require().NoError(err)
	s.WithinDuration(captured.RevokedAt.Add(time.Hour+leeway), captured.ExpiryTime, time.Second)
}

func (s *RevocationServiceTestSuite) TestRevokeTokenFamily_StoreFailureIsPublished() {
	s.storeMock.On("insertCriterion", mock.Anything, mock.Anything).Return(errors.New("db unavailable"))
	s.obsMock.On("IsEnabled").Return(true)
	var published *providers.Event
	s.obsMock.On("PublishEvent", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) { published = args.Get(1).(*providers.Event) }).Once()

	err := s.service.RevokeTokenFamily(context.Background(), "tfid-1", RevocationReasonExplicitTokenFamily)

	s.Require().Error(err)
	s.Require().NotNil(published)
	s.Equal(string(event.EventTypeTokenRevocationFailed), published.Type)
	s.Equal(providers.StatusFailure, published.Status)
	s.Equal(string(CriterionTypeTokenFamily), published.Data[event.DataKey.CriterionType])
	s.Equal(string(RevocationReasonExplicitTokenFamily), published.Data[event.DataKey.RevocationReason])
}

// RevocationPublishTestSuite covers the token.revocation event the service publishes after its writes.
type RevocationPublishTestSuite struct {
	suite.Suite
	jwtServiceMock *jwtmock.JWTServiceInterfaceMock
	storeMock      *revocationStoreInterfaceMock
	obsMock        *observabilitymock.ObservabilityServiceInterfaceMock
	service        RevocationServiceInterface
	published      chan published
	// commit holds the function the service asked to run on commit.
	commit func()
}

// published is one event the test subscriber received.
type published struct {
	name    string
	payload securityevent.TokenRevocation
}

func TestRevocationPublishTestSuite(t *testing.T) {
	suite.Run(t, new(RevocationPublishTestSuite))
}

func (s *RevocationPublishTestSuite) SetupTest() {
	s.jwtServiceMock = jwtmock.NewJWTServiceInterfaceMock(s.T())
	s.storeMock = newRevocationStoreInterfaceMock(s.T())
	s.obsMock = observabilitymock.NewObservabilityServiceInterfaceMock(s.T())
	s.obsMock.On("IsEnabled").Return(false).Maybe()

	bus, registry, stopper := eventbus.Initialize()
	s.T().Cleanup(stopper.Stop)
	s.published = make(chan published, 4)
	s.Require().NoError(eventbus.Subscribe(registry, "test", recorder(s.published)))
	s.service = newRevocationService(s.jwtServiceMock, s.storeMock, time.Hour, 0, true, true, s.obsMock,
		testMaxEntriesPerChange, bus)
}

// holdCommit makes the store keep the publish until the test commits.
func (s *RevocationPublishTestSuite) holdCommit() {
	s.storeMock.On("onCommit", mock.Anything, mock.Anything).Run(func(args mock.Arguments) {
		s.commit = args.Get(1).(func())
	}).Return(nil).Once()
}

// next returns the next published event, failing when none arrives.
func (s *RevocationPublishTestSuite) next() published {
	select {
	case event := <-s.published:
		return event
	case <-time.After(2 * time.Second):
		s.FailNow("no token.revocation event was published")
		return published{}
	}
}

// nothing asserts that no event has been published. Publishing runs only through the commit hook, which each
// caller holds or asserts was never registered, so there is nothing to wait for.
func (s *RevocationPublishTestSuite) nothing() {
	select {
	case event := <-s.published:
		s.Failf("unexpected event", "%+v", event)
	default:
	}
}

func (s *RevocationPublishTestSuite) TestRevokeToken_PublishesTheTokenAndItsFamilyAfterCommit() {
	exp := time.Now().Add(time.Hour).Truncate(time.Second)
	token := buildToken(map[string]interface{}{
		"jti": "jti-1", "client_id": testClientID, "sub": "user-1", "tfid": "tfid-1",
		"exp": float64(exp.Unix()),
	})
	s.jwtServiceMock.On("VerifyJWTSignature", mock.Anything, token).Return(nil)
	s.storeMock.On("InsertRevokedToken", mock.Anything, mock.Anything).Return(true, nil)
	s.storeMock.On("insertCriterion", mock.Anything, mock.Anything).Return(nil)
	s.holdCommit()

	_, err := s.service.RevokeToken(context.Background(), token, "", testClientID, testAppID, testActor)
	s.Require().NoError(err)
	s.nothing()

	s.commit()
	event := s.next()
	s.Equal(securityevent.EventTokenRevocation, event.name)
	s.NotEmpty(event.payload.TransactionID)
	s.Require().Len(event.payload.Entries, 2)
	s.Equal(securityevent.RevocationEntry{Kind: securityevent.EntryKindToken, JTI: "jti-1", Subject: "user-1",
		ClientID: testClientID, ExpiresAt: exp.UTC()}, event.payload.Entries[0])
	family := event.payload.Entries[1]
	s.Equal(securityevent.EntryKindTokenFamily, family.Kind)
	s.Equal("tfid-1", family.TokenFamily)
	s.Equal("user-1", family.Subject)
	s.Equal(testClientID, family.ClientID)
	s.True(family.Cutoff.IsZero(), "a token family revocation is terminal")
}

// Revoking a token whose jti and family are both on the deny list announces nothing, even though its
// family is written again.
func (s *RevocationPublishTestSuite) TestRevokeToken_AlreadyRevokedPublishesNothing() {
	token := buildToken(map[string]interface{}{
		"jti": "jti-1", "client_id": testClientID, "sub": "user-1", "tfid": "tfid-1",
		"exp": float64(time.Now().Add(time.Hour).Unix()),
	})
	s.jwtServiceMock.On("VerifyJWTSignature", mock.Anything, token).Return(nil)
	s.storeMock.On("InsertRevokedToken", mock.Anything, mock.Anything).Return(false, nil)
	s.storeMock.On("areCriteriaRevoked", mock.Anything,
		[]Criterion{{Type: CriterionTypeTokenFamily, Value: "tfid-1"}}, mock.Anything).Return(true, nil)
	s.storeMock.On("insertCriterion", mock.Anything, mock.Anything).Return(nil)

	_, err := s.service.RevokeToken(context.Background(), token, "", testClientID, testAppID, testActor)

	s.Require().NoError(err)
	s.nothing()
}

// Refresh rotation deny-lists the old refresh token without announcing anything, so revoking that token
// later still announces its family when nothing revoked the family before. A failed read of the family
// announces it too, since a repeat is harmless to receivers.
func (s *RevocationPublishTestSuite) TestRevokeToken_RotatedRefreshTokenPublishesItsFamily() {
	for name, read := range map[string]struct {
		recorded bool
		err      error
	}{
		"family not revoked": {},
		"failed read":        {err: errors.New("db down")},
	} {
		s.Run(name, func() {
			s.SetupTest()
			token := buildToken(map[string]interface{}{
				"jti": "rt-1", "sub": testClientID, "access_token_sub": "user-1", "tfid": "tfid-1",
				"exp": float64(time.Now().Add(time.Hour).Unix()),
			})
			s.jwtServiceMock.On("VerifyJWTSignature", mock.Anything, token).Return(nil)
			s.storeMock.On("InsertRevokedToken", mock.Anything, mock.Anything).Return(false, nil)
			s.storeMock.On("areCriteriaRevoked", mock.Anything,
				[]Criterion{{Type: CriterionTypeTokenFamily, Value: "tfid-1"}}, mock.Anything).
				Return(read.recorded, read.err)
			s.storeMock.On("insertCriterion", mock.Anything, mock.Anything).Return(nil)
			s.holdCommit()

			_, err := s.service.RevokeToken(context.Background(), token, "", testClientID, testAppID, testActor)
			s.Require().NoError(err)
			s.commit()

			event := s.next()
			s.Require().Len(event.payload.Entries, 1)
			s.Equal(securityevent.EntryKindTokenFamily, event.payload.Entries[0].Kind)
			s.Equal("tfid-1", event.payload.Entries[0].TokenFamily)
			s.Equal("user-1", event.payload.Entries[0].Subject)
		})
	}
}

// A refresh token's jti is not announced, since receivers enforce access tokens; its family is, with the
// user its access_token_sub claim names.
func (s *RevocationPublishTestSuite) TestRevokeToken_RefreshTokenPublishesOnlyItsFamily() {
	token := buildToken(map[string]interface{}{
		"jti": "rt-1", "sub": testClientID, "access_token_sub": "user-1", "tfid": "tfid-1",
		"exp": float64(time.Now().Add(time.Hour).Unix()),
	})
	s.jwtServiceMock.On("VerifyJWTSignature", mock.Anything, token).Return(nil)
	s.storeMock.On("InsertRevokedToken", mock.Anything, mock.Anything).Return(true, nil)
	s.storeMock.On("insertCriterion", mock.Anything, mock.Anything).Return(nil)
	s.holdCommit()

	_, err := s.service.RevokeToken(context.Background(), token, "", testClientID, testAppID, testActor)
	s.Require().NoError(err)
	s.commit()

	event := s.next()
	s.Require().Len(event.payload.Entries, 1)
	s.Equal(securityevent.EntryKindTokenFamily, event.payload.Entries[0].Kind)
	s.Equal("user-1", event.payload.Entries[0].Subject)
}

func (s *RevocationPublishTestSuite) TestRevokeTokenFamily_PublishesTheFamily() {
	s.storeMock.On("areCriteriaRevoked", mock.Anything, mock.Anything, mock.Anything).Return(false, nil)
	s.storeMock.On("insertCriterion", mock.Anything, mock.Anything).Return(nil)
	s.holdCommit()

	s.Require().NoError(s.service.RevokeTokenFamily(context.Background(), "tfid-9",
		RevocationReasonSessionLogout))
	s.commit()

	event := s.next()
	s.Require().Len(event.payload.Entries, 1)
	s.Equal(securityevent.RevocationEntry{Kind: securityevent.EntryKindTokenFamily, TokenFamily: "tfid-9",
		ExpiresAt: event.payload.Entries[0].ExpiresAt}, event.payload.Entries[0])
	s.False(event.payload.Entries[0].ExpiresAt.IsZero())
}

// A replayed refresh token or authorization code revokes its family again on every attempt; once the family
// is on the deny list, the attempts write it again but announce nothing, so they cannot fill the queues.
func (s *RevocationPublishTestSuite) TestRevokeTokenFamily_AlreadyRevokedPublishesNothing() {
	s.storeMock.On("areCriteriaRevoked", mock.Anything,
		[]Criterion{{Type: CriterionTypeTokenFamily, Value: "tfid-9"}}, mock.Anything).Return(true, nil)
	s.storeMock.On("insertCriterion", mock.Anything, mock.Anything).Return(nil).Once()

	s.Require().NoError(s.service.RevokeTokenFamily(context.Background(), "tfid-9",
		RevocationReasonRefreshReplay))

	s.storeMock.AssertNotCalled(s.T(), "onCommit", mock.Anything, mock.Anything)
	s.nothing()
}

// Only the types token validation enforces are announced, and a scope or organization unit criterion only
// with the claims its digest stands for. An organization unit criterion is announced in its plain kind, limited
// to the unit. A boundary criterion carries its cutoff.
func (s *RevocationPublishTestSuite) TestRevokeCriteriaBatch_PublishesEnforcedTypesInClaimTerms() {
	cutoff := time.Now().UTC().Add(-time.Minute).Truncate(time.Second)
	s.storeMock.On("insertCriteria", mock.Anything, mock.Anything).Return(nil)
	s.holdCommit()
	boundary := func(criterion Criterion, claims CriterionClaims) CriteriaRevocation {
		return CriteriaRevocation{Criterion: criterion, Mode: RevocationModeBeforeAction, Cutoff: cutoff,
			Reason: RevocationReasonRoleDeleted, Claims: claims}
	}

	svcErr := s.service.RevokeCriteriaBatch(context.Background(), []CriteriaRevocation{
		boundary(Criterion{Type: CriterionTypeSubject, Value: "user-1"}, CriterionClaims{}),
		boundary(Criterion{Type: CriterionTypeApplicationKey, Value: "client-1"}, CriterionClaims{}),
		boundary(Criterion{Type: CriterionTypeEntityScope, Value: "digest-1"},
			CriterionClaims{Subject: "user-1", Audience: "https://api.example.com", Scope: "orders:read"}),
		boundary(Criterion{Type: CriterionTypeEntityScopeSubtree, Value: "digest-2"},
			CriterionClaims{Subject: "user-1", Audience: "https://api.example.com", Scope: "billing",
				Delimiter: ":"}),
		boundary(Criterion{Type: CriterionTypeScope, Value: "digest-3"},
			CriterionClaims{Audience: "https://api.example.com", Scope: "orders:write"}),
		boundary(Criterion{Type: CriterionTypeSubjectOU, Value: "digest-4"},
			CriterionClaims{Subject: "user-1", OUID: "ou-a"}),
		boundary(Criterion{Type: CriterionTypeApplicationKeyOU, Value: "digest-5"},
			CriterionClaims{ClientID: "client-1", OUID: "ou-a"}),
		boundary(Criterion{Type: CriterionTypeEntityScope, Value: "digest-without-claims"}, CriterionClaims{}),
		boundary(Criterion{Type: CriterionTypeSubjectOU, Value: "digest-without-claims"},
			CriterionClaims{Subject: "user-1"}),
		boundary(Criterion{Type: CriterionTypeApplicationKeyOU, Value: "digest-without-claims"},
			CriterionClaims{OUID: "ou-a"}),
		boundary(Criterion{Type: CriterionTypeEntityScopeOU, Value: "digest-6"},
			CriterionClaims{Subject: "user-1", Audience: "https://api.example.com", Scope: "orders:read",
				OUID: "ou-a"}),
		boundary(Criterion{Type: CriterionTypeEntityScopeSubtreeOU, Value: "digest-7"},
			CriterionClaims{Subject: "user-1", Audience: "https://api.example.com", Scope: "billing",
				Delimiter: ":", OUID: "ou-a"}),
		boundary(Criterion{Type: CriterionTypeEntityScopeOU, Value: "digest-without-claims"},
			CriterionClaims{Subject: "user-1", Audience: "https://api.example.com", Scope: "orders:read"}),
		boundary(Criterion{Type: CriterionTypeRole, Value: "role-1"}, CriterionClaims{}),
	})
	s.Require().Nil(svcErr)
	s.commit()

	entries := s.next().payload.Entries
	s.Require().Len(entries, 9)
	for _, entry := range entries {
		s.True(entry.Cutoff.Equal(cutoff), "%s keeps the cutoff", entry.Kind)
	}
	s.Equal(securityevent.EntryKindSubject, entries[0].Kind)
	s.Equal("user-1", entries[0].Subject)
	s.Equal(securityevent.EntryKindClient, entries[1].Kind)
	s.Equal("client-1", entries[1].ClientID)
	s.Equal(securityevent.EntryKindSubjectScope, entries[2].Kind)
	s.Equal([]string{"user-1", "https://api.example.com", "orders:read"},
		[]string{entries[2].Subject, entries[2].Audience, entries[2].Scope})
	s.Equal(securityevent.EntryKindSubjectScopeSubtree, entries[3].Kind)
	s.Equal(":", entries[3].ScopeDelimiter)
	s.Equal(securityevent.EntryKindScope, entries[4].Kind)
	s.Empty(entries[4].Subject)
	for _, entry := range entries[:5] {
		s.Empty(entry.OUID, "%s is not limited to a unit", entry.Kind)
	}
	s.Equal(securityevent.EntryKindSubject, entries[5].Kind)
	s.Equal([]string{"user-1", "ou-a"}, []string{entries[5].Subject, entries[5].OUID})
	s.Equal(securityevent.EntryKindClient, entries[6].Kind)
	s.Equal([]string{"client-1", "ou-a"}, []string{entries[6].ClientID, entries[6].OUID})
	s.Equal(securityevent.EntryKindSubjectScope, entries[7].Kind)
	s.Equal([]string{"user-1", "https://api.example.com", "orders:read", "ou-a"},
		[]string{entries[7].Subject, entries[7].Audience, entries[7].Scope, entries[7].OUID})
	s.Equal(securityevent.EntryKindSubjectScopeSubtree, entries[8].Kind)
	s.Equal([]string{"billing", ":", "ou-a"}, []string{entries[8].Scope, entries[8].ScopeDelimiter, entries[8].OUID})
}

// A batch that writes only types receivers cannot enforce publishes nothing and waits for no commit.
func (s *RevocationPublishTestSuite) TestRevokeCriteriaBatch_NothingEnforceablePublishesNothing() {
	s.storeMock.On("insertCriteria", mock.Anything, mock.Anything).Return(nil)

	svcErr := s.service.RevokeCriteriaBatch(context.Background(), []CriteriaRevocation{{
		Criterion: Criterion{Type: CriterionTypeRole, Value: "role-1"},
		Mode:      RevocationModeAll, Reason: RevocationReasonUserDeleted,
	}})

	s.Require().Nil(svcErr)
	s.storeMock.AssertNotCalled(s.T(), "onCommit", mock.Anything, mock.Anything)
	s.nothing()
}

// With token revocation disabled, ThunderID writes the rows but does not enforce them, so nothing is announced.
func (s *RevocationPublishTestSuite) TestNothingIsPublishedWhileTheDenyListIsNotEnforced() {
	bus, registry, stopper := eventbus.Initialize()
	s.T().Cleanup(stopper.Stop)
	s.Require().NoError(eventbus.Subscribe(registry, "test", recorder(s.published)))
	service := newRevocationService(s.jwtServiceMock, s.storeMock, time.Hour, 0, true, false, s.obsMock,
		testMaxEntriesPerChange, bus)
	s.storeMock.On("insertCriterion", mock.Anything, mock.Anything).Return(nil)
	s.storeMock.On("insertCriteria", mock.Anything, mock.Anything).Return(nil)

	s.Require().NoError(service.RevokeTokenFamily(context.Background(), "tfid-1", RevocationReasonSessionLogout))
	s.Require().Nil(service.RevokeCriteriaBatch(context.Background(), []CriteriaRevocation{{
		Criterion: Criterion{Type: CriterionTypeSubject, Value: "user-1"},
		Mode:      RevocationModeAll, Reason: RevocationReasonUserDeleted,
	}}))

	s.storeMock.AssertCalled(s.T(), "insertCriteria", mock.Anything, mock.Anything)
	s.storeMock.AssertNotCalled(s.T(), "onCommit", mock.Anything, mock.Anything)
	s.nothing()
}

// Refresh token rotation deny-lists the old refresh token but announces nothing: receivers enforce access tokens
// only (AC2.2).
func (s *RevocationPublishTestSuite) TestRevokeRefreshToken_PublishesNothing() {
	s.storeMock.On("InsertRevokedToken", mock.Anything, mock.Anything).Return(true, nil).Once()

	s.Require().NoError(s.service.RevokeRefreshToken(context.Background(), "refresh-jti-1",
		time.Now().Add(time.Hour)))

	s.storeMock.AssertNotCalled(s.T(), "onCommit", mock.Anything, mock.Anything)
	s.nothing()
}

// When the family write fails, the token's own row is already written and enforced, so it is still announced;
// the caller gets the error.
func (s *RevocationPublishTestSuite) TestRevokeToken_FailedFamilyWriteStillPublishesTheToken() {
	token := buildToken(map[string]interface{}{
		"jti": "jti-1", "client_id": testClientID, "sub": "user-1", "tfid": "tfid-1",
		"exp": float64(time.Now().Add(time.Hour).Unix()),
	})
	s.jwtServiceMock.On("VerifyJWTSignature", mock.Anything, token).Return(nil)
	s.storeMock.On("InsertRevokedToken", mock.Anything, mock.Anything).Return(true, nil)
	s.storeMock.On("insertCriterion", mock.Anything, mock.Anything).Return(errors.New("db down"))
	s.holdCommit()

	_, err := s.service.RevokeToken(context.Background(), token, "", testClientID, testAppID, testActor)

	s.Require().Error(err)
	s.commit()
	event := s.next()
	s.Require().Len(event.payload.Entries, 1)
	s.Equal(securityevent.EntryKindToken, event.payload.Entries[0].Kind)
	s.Equal("jti-1", event.payload.Entries[0].JTI)
}

// When the commit hook cannot be reached the write has already been made, so the event goes out at once.
func (s *RevocationPublishTestSuite) TestPublishesAtOnceWhenTheCommitHookFails() {
	s.storeMock.On("areCriteriaRevoked", mock.Anything, mock.Anything, mock.Anything).Return(false, nil)
	s.storeMock.On("insertCriterion", mock.Anything, mock.Anything).Return(nil)
	s.storeMock.On("onCommit", mock.Anything, mock.Anything).Return(errors.New("no database client"))

	s.Require().NoError(s.service.RevokeTokenFamily(context.Background(), "tfid-1",
		RevocationReasonRefreshReplay))

	s.Equal("tfid-1", s.next().payload.Entries[0].TokenFamily)
}

// A failed write publishes nothing.
func (s *RevocationPublishTestSuite) TestFailedWritePublishesNothing() {
	s.storeMock.On("areCriteriaRevoked", mock.Anything, mock.Anything, mock.Anything).Return(false, nil)
	s.storeMock.On("insertCriterion", mock.Anything, mock.Anything).Return(errors.New("db down"))

	s.Error(s.service.RevokeTokenFamily(context.Background(), "tfid-1", RevocationReasonRefreshReplay))

	s.storeMock.AssertNotCalled(s.T(), "onCommit", mock.Anything, mock.Anything)
	s.nothing()
}

// recorder is a test subscriber that forwards every token.revocation event it receives.
type recorder chan published

func (r recorder) Handle(_ context.Context, env eventbus.Envelope, payload securityevent.TokenRevocation) error {
	r <- published{name: env.Name, payload: payload}
	return nil
}
