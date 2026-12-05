// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package revocation

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/security"
	"github.com/thunder-id/thunderid/tests/mocks/jose/jwtmock"
	"github.com/thunder-id/thunderid/tests/mocks/observability/observabilitymock"
)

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
	payload security.TokenRevocation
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

// nothing asserts that no event was published.
func (s *RevocationPublishTestSuite) nothing() {
	select {
	case event := <-s.published:
		s.Failf("unexpected event", "%+v", event)
	case <-time.After(100 * time.Millisecond):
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

	_, err := s.service.RevokeToken(context.Background(), token, "", testClientID)
	s.Require().NoError(err)
	s.nothing()

	s.commit()
	event := s.next()
	s.Equal(security.EventTokenRevocation, event.name)
	s.NotEmpty(event.payload.TransactionID)
	s.Require().Len(event.payload.Entries, 2)
	s.Equal(security.RevocationEntry{Kind: security.EntryKindToken, JTI: "jti-1", Subject: "user-1",
		ClientID: testClientID, ExpiresAt: exp.UTC()}, event.payload.Entries[0])
	family := event.payload.Entries[1]
	s.Equal(security.EntryKindTokenFamily, family.Kind)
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

	_, err := s.service.RevokeToken(context.Background(), token, "", testClientID)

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

			_, err := s.service.RevokeToken(context.Background(), token, "", testClientID)
			s.Require().NoError(err)
			s.commit()

			event := s.next()
			s.Require().Len(event.payload.Entries, 1)
			s.Equal(security.EntryKindTokenFamily, event.payload.Entries[0].Kind)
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

	_, err := s.service.RevokeToken(context.Background(), token, "", testClientID)
	s.Require().NoError(err)
	s.commit()

	event := s.next()
	s.Require().Len(event.payload.Entries, 1)
	s.Equal(security.EntryKindTokenFamily, event.payload.Entries[0].Kind)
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
	s.Equal(security.RevocationEntry{Kind: security.EntryKindTokenFamily, TokenFamily: "tfid-9",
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
	s.Equal(security.EntryKindSubject, entries[0].Kind)
	s.Equal("user-1", entries[0].Subject)
	s.Equal(security.EntryKindClient, entries[1].Kind)
	s.Equal("client-1", entries[1].ClientID)
	s.Equal(security.EntryKindSubjectScope, entries[2].Kind)
	s.Equal([]string{"user-1", "https://api.example.com", "orders:read"},
		[]string{entries[2].Subject, entries[2].Audience, entries[2].Scope})
	s.Equal(security.EntryKindSubjectScopeSubtree, entries[3].Kind)
	s.Equal(":", entries[3].ScopeDelimiter)
	s.Equal(security.EntryKindScope, entries[4].Kind)
	s.Empty(entries[4].Subject)
	for _, entry := range entries[:5] {
		s.Empty(entry.OUID, "%s is not limited to a unit", entry.Kind)
	}
	s.Equal(security.EntryKindSubject, entries[5].Kind)
	s.Equal([]string{"user-1", "ou-a"}, []string{entries[5].Subject, entries[5].OUID})
	s.Equal(security.EntryKindClient, entries[6].Kind)
	s.Equal([]string{"client-1", "ou-a"}, []string{entries[6].ClientID, entries[6].OUID})
	s.Equal(security.EntryKindSubjectScope, entries[7].Kind)
	s.Equal([]string{"user-1", "https://api.example.com", "orders:read", "ou-a"},
		[]string{entries[7].Subject, entries[7].Audience, entries[7].Scope, entries[7].OUID})
	s.Equal(security.EntryKindSubjectScopeSubtree, entries[8].Kind)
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
	s.storeMock.On("areCriteriaRevoked", mock.Anything, mock.Anything, mock.Anything).Return(false, nil)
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

func (r recorder) Handle(_ context.Context, env eventbus.Envelope, payload security.TokenRevocation) error {
	r <- published{name: env.Name, payload: payload}
	return nil
}
