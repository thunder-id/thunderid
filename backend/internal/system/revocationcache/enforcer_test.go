// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package revocationcache

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/revocation"
	"github.com/thunder-id/thunderid/internal/system/security"
)

func TestEnforcer_FailsClosedBeforeInitialSnapshot(t *testing.T) {
	e := newEnforcer(newRevokedCache())
	assert.ErrorIs(t, e.EnsureNotRevoked(context.Background(), security.RevocationIdentity{}), errCacheUnavailable)
}

func TestEnforcer_FailsClosedWhenLastSnapshotExceedsSyncInterval(t *testing.T) {
	cache := newRevokedCache()
	cache.maxAge = 10 * time.Millisecond
	cache.replace(revokedSnapshot{})
	e := newEnforcer(cache)
	identity := security.RevocationIdentity{JTI: "not-in-snapshot"}

	assert.NoError(t, e.EnsureNotRevoked(context.Background(), identity))
	time.Sleep(20 * time.Millisecond)
	assert.ErrorIs(t, e.EnsureNotRevoked(context.Background(), identity), errCacheUnavailable,
		"a last-known-good snapshot must not authorize tokens indefinitely after source refreshes stop")
}

func TestEnforcer_EnsureNotRevoked(t *testing.T) {
	cache := newRevokedCache()
	cache.replace(revokedSnapshot{
		Tokens:   []revokedEntry{{Value: "revoked-jti", ExpiryTime: time.Now().Add(time.Hour)}},
		Families: []revokedEntry{{Value: "revoked-tfid", ExpiryTime: time.Now().Add(time.Hour)}},
		Subjects: []revokedEntry{{Value: "revoked-user", ExpiryTime: time.Now().Add(time.Hour)}},
		AppKeys:  []revokedEntry{{Value: "deleted-client", ExpiryTime: time.Now().Add(time.Hour)}},
	})
	e := newEnforcer(cache)

	assert.NoError(t, e.EnsureNotRevoked(context.Background(), security.RevocationIdentity{}),
		"empty ids are a no-op")
	assert.NoError(t, e.EnsureNotRevoked(context.Background(), security.RevocationIdentity{
		JTI: "active-jti", TokenFamilyID: "active-tfid", Subject: "active-user", AppKey: "active-client",
	}),
		"a token with a clean jti and family may proceed")
	assert.ErrorIs(t, e.EnsureNotRevoked(context.Background(),
		security.RevocationIdentity{JTI: "revoked-jti"}), errTokenRevoked,
		"a jti on the deny list is rejected")
	assert.ErrorIs(t, e.EnsureNotRevoked(context.Background(), security.RevocationIdentity{
		JTI: "active-jti", TokenFamilyID: "revoked-tfid",
	}), errTokenRevoked,
		"a token whose family is revoked is rejected even with a clean jti")
	assert.ErrorIs(t, e.EnsureNotRevoked(context.Background(), security.RevocationIdentity{
		Subject: "revoked-user",
	}), errTokenRevoked, "a token whose subject is revoked is rejected")
	assert.ErrorIs(t, e.EnsureNotRevoked(context.Background(), security.RevocationIdentity{
		JTI: "active-jti", AppKey: "deleted-client",
	}), errTokenRevoked,
		"a token issued to a revoked application is rejected even with a clean jti")
}

// TestEnforcer_AppKeyBoundary covers the secret-regeneration case: the entry is bounded, so a token
// established before the rotation is rejected while one minted after it passes.
func TestEnforcer_ConsentBoundary(t *testing.T) {
	revokedAt := time.Now().Add(-time.Minute)
	cache := newRevokedCache()
	cache.replace(revokedSnapshot{
		Consents: []revokedEntry{{
			Value: "consent-1", ExpiryTime: time.Now().Add(24 * time.Hour),
			RevokedAt: revokedAt, Boundary: true,
		}},
	})
	e := newEnforcer(cache)

	assert.ErrorIs(t, e.EnsureNotRevoked(context.Background(), security.RevocationIdentity{
		ConsentID: "consent-1", EstablishedAt: revokedAt.Add(-time.Second),
	}), errTokenRevoked, "tokens issued before consent withdrawal are rejected")
	assert.ErrorIs(t, e.EnsureNotRevoked(context.Background(), security.RevocationIdentity{
		ConsentID: "consent-1", EstablishedAt: revokedAt,
	}), errTokenRevoked, "tokens established at the consent withdrawal cutoff are rejected")
	assert.NoError(t, e.EnsureNotRevoked(context.Background(), security.RevocationIdentity{
		ConsentID: "consent-1", EstablishedAt: revokedAt.Add(time.Second),
	}), "a grant explicitly re-consented after the cutoff may proceed")
}

func TestEnforcer_AppKeyBoundary(t *testing.T) {
	rotatedAt := time.Now().Add(-time.Minute)
	cache := newRevokedCache()
	cache.replace(revokedSnapshot{
		AppKeys: []revokedEntry{{
			Value:      "rotated-client",
			ExpiryTime: time.Now().Add(time.Hour),
			RevokedAt:  rotatedAt,
			Boundary:   true,
		}},
	})
	e := newEnforcer(cache)

	assert.ErrorIs(t, e.EnsureNotRevoked(context.Background(), security.RevocationIdentity{
		AppKey: "rotated-client", EstablishedAt: rotatedAt.Add(-time.Second),
	}), errTokenRevoked, "a token issued before the secret rotation is rejected")
	assert.ErrorIs(t, e.EnsureNotRevoked(context.Background(), security.RevocationIdentity{
		AppKey: "rotated-client", EstablishedAt: rotatedAt,
	}), errTokenRevoked, "a token established in the same instant as the cutoff is rejected")
	assert.NoError(t, e.EnsureNotRevoked(context.Background(), security.RevocationIdentity{
		AppKey: "rotated-client", EstablishedAt: rotatedAt.Add(time.Second),
	}), "a token minted with the new secret passes")
	assert.ErrorIs(t, e.EnsureNotRevoked(context.Background(), security.RevocationIdentity{
		AppKey: "rotated-client",
	}), errTokenRevoked, "an unknown establishment time fails closed")
}

// TestEnforcer_AppKeyTerminalIgnoresEstablishment covers application deletion: the entry is terminal, so
// even a token minted after the revocation is rejected.
func TestEnforcer_AppKeyTerminalIgnoresEstablishment(t *testing.T) {
	deletedAt := time.Now().Add(-time.Minute)
	cache := newRevokedCache()
	cache.replace(revokedSnapshot{
		AppKeys: []revokedEntry{{
			Value:      "deleted-client",
			ExpiryTime: time.Now().Add(time.Hour),
			RevokedAt:  deletedAt,
			Boundary:   false,
		}},
	})
	e := newEnforcer(cache)

	assert.ErrorIs(t, e.EnsureNotRevoked(context.Background(), security.RevocationIdentity{
		AppKey: "deleted-client", EstablishedAt: deletedAt.Add(time.Hour),
	}), errTokenRevoked, "a terminal application revocation ignores establishment time")
}

// TestEnforcer_AppKeyExpiredEntry confirms an entry past its expiry stops matching, so the deny list
// does not outlive the artifacts it governs.
func TestEnforcer_AppKeyExpiredEntry(t *testing.T) {
	cache := newRevokedCache()
	cache.replace(revokedSnapshot{
		AppKeys: []revokedEntry{{Value: "old-client", ExpiryTime: time.Now().Add(-time.Second)}},
	})
	e := newEnforcer(cache)

	assert.NoError(t, e.EnsureNotRevoked(context.Background(), security.RevocationIdentity{
		AppKey: "old-client",
	}), "an expired app-key entry no longer rejects")
}

func TestNoopEnforcer_AlwaysAllows(t *testing.T) {
	var e EnforcerInterface = noopEnforcer{}
	assert.NoError(t, e.EnsureNotRevoked(context.Background(), security.RevocationIdentity{JTI: "anything"}))
	assert.NoError(t, e.EnsureNotRevoked(context.Background(), security.RevocationIdentity{}))
}

type EnforcerScopeTestSuite struct {
	suite.Suite
}

func TestEnforcerScopeTestSuite(t *testing.T) {
	suite.Run(t, new(EnforcerScopeTestSuite))
}

func (s *EnforcerScopeTestSuite) TestScopeRevocationIsScopedToItsAudience() {
	const (
		user       = "user-1"
		california = "https://api.dmv.ca.gov"
		ohio       = "https://api.dmv.oh.gov"
	)
	revokedAt := time.Now().Add(-time.Hour)
	cache := newRevokedCache()
	cache.replace(revokedSnapshot{
		EntityScopes: []revokedEntry{{
			Value:      revocation.EntityScopeCriterionValue(user, ohio, "license"),
			ExpiryTime: time.Now().Add(time.Hour),
			RevokedAt:  revokedAt,
			Boundary:   true,
		}},
	})
	e := newEnforcer(cache)

	ohioToken := security.RevocationIdentity{
		Subject: user, Audiences: []string{ohio}, Scopes: []string{"openid", "license"},
		EstablishedAt: revokedAt.Add(-time.Minute),
	}
	s.ErrorIs(e.EnsureNotRevoked(context.Background(), ohioToken), errTokenRevoked,
		"the token bound to the audience the scope was revoked on is rejected")

	californiaToken := ohioToken
	californiaToken.Audiences = []string{california}
	s.NoError(e.EnsureNotRevoked(context.Background(), californiaToken),
		"the same scope on a different resource server is a different scope and must survive")

	bothAudiences := ohioToken
	bothAudiences.Audiences = []string{california, ohio}
	s.ErrorIs(e.EnsureNotRevoked(context.Background(), bothAudiences), errTokenRevoked,
		"a scope revoked on any audience the token names is rejected")

	otherUser := ohioToken
	otherUser.Subject = "user-2"
	s.NoError(e.EnsureNotRevoked(context.Background(), otherUser),
		"another principal holding the same scope is unaffected")

	later := ohioToken
	later.EstablishedAt = revokedAt.Add(time.Minute)
	s.NoError(e.EnsureNotRevoked(context.Background(), later),
		"a token established after a boundary revocation may proceed")
}

func (s *EnforcerScopeTestSuite) TestScopeDimensionAppliesToEveryPrincipal() {
	const california = "https://api.dmv.ca.gov"
	cache := newRevokedCache()
	cache.replace(revokedSnapshot{
		Scopes: []revokedEntry{{
			Value:      revocation.ScopeCriterionValue(california, "vehicle-registration"),
			ExpiryTime: time.Now().Add(time.Hour),
		}},
	})
	e := newEnforcer(cache)

	s.ErrorIs(e.EnsureNotRevoked(context.Background(), security.RevocationIdentity{
		Subject: "anyone", Audiences: []string{california}, Scopes: []string{"vehicle-registration"},
	}), errTokenRevoked)
	s.NoError(e.EnsureNotRevoked(context.Background(), security.RevocationIdentity{
		Subject: "anyone", Audiences: []string{california}, Scopes: []string{"license"},
	}), "an unrelated scope on the same server is unaffected")
}

func (s *EnforcerScopeTestSuite) TestTokenWithoutAudienceCarriesNoScopeDimensions() {
	cache := newRevokedCache()
	cache.replace(revokedSnapshot{
		Scopes: []revokedEntry{{
			Value:      revocation.ScopeCriterionValue("", "openid"),
			ExpiryTime: time.Now().Add(time.Hour),
		}},
	})
	e := newEnforcer(cache)

	s.NoError(e.EnsureNotRevoked(context.Background(), security.RevocationIdentity{
		Subject: "user-1", Scopes: []string{"openid"},
	}))
}

func (s *EnforcerScopeTestSuite) TestSubtreeRulesKeepExactAndTimeBoundaries() {
	cutoff := time.Now().Add(-time.Minute)
	tests := []struct {
		name, scope, audience, subject string
		after, exact, revoked          bool
	}{
		{"child", "reservations:create", "api", "user", false, false, true},
		{"root", "reservations", "api", "user", false, false, true},
		{"new token", "reservations:create", "api", "user", true, false, false},
		{"other audience", "reservations:create", "other", "user", false, false, false},
		{"other subject", "reservations:create", "api", "other", false, false, false},
		{"different delimiter", "reservations/create", "api", "user", false, false, false},
		{"text prefix", "reservations2:create", "api", "user", false, false, false},
		{"old exact root does not cover child", "reservations:create", "api", "user", false, true, false},
	}
	for _, test := range tests {
		s.Run(test.name, func() {
			entry := revokedEntry{
				Value:     revocation.EntityScopeSubtreeCriterionValue("user", "api", "reservations", ":"),
				RevokedAt: cutoff, ExpiryTime: time.Now().Add(time.Hour), Boundary: true}
			snapshot := revokedSnapshot{EntityScopeSubtrees: []revokedEntry{entry}}
			if test.exact {
				entry.Value = revocation.EntityScopeCriterionValue("user", "api", "reservations")
				snapshot = revokedSnapshot{EntityScopes: []revokedEntry{entry}}
			}
			cache := newRevokedCache()
			cache.replace(snapshot)
			established := cutoff.Add(-time.Second)
			if test.after {
				established = cutoff.Add(time.Second)
			}
			err := newEnforcer(cache).EnsureNotRevoked(context.Background(), security.RevocationIdentity{
				Subject: test.subject, Audiences: []string{test.audience},
				Scopes: []string{test.scope}, EstablishedAt: established,
			})
			if test.revoked {
				s.ErrorIs(err, errTokenRevoked)
			} else {
				s.NoError(err)
			}
		})
	}
}

func (s *EnforcerScopeTestSuite) TestUnitScopedRevocationRejectsOnlyTokensIssuedInThatUnit() {
	const user, client, audience = "user-1", "client-1", "https://api.example.com"
	revokedAt := time.Now().Add(-time.Hour)
	entry := func(value string) revokedEntry {
		return revokedEntry{Value: value, ExpiryTime: time.Now().Add(time.Hour), RevokedAt: revokedAt, Boundary: true}
	}
	cases := map[string]revokedSnapshot{
		"subject": {SubjectOUs: []revokedEntry{entry(revocation.SubjectOUCriterionValue(user, "ou-a"))}},
		"application key": {AppKeyOUs: []revokedEntry{
			entry(revocation.ApplicationKeyOUCriterionValue(client, "ou-a"))}},
		"entity scope": {EntityScopeOUs: []revokedEntry{
			entry(revocation.EntityScopeOUCriterionValue(user, audience, "read", "ou-a"))}},
		"entity scope subtree": {EntityScopeSubtreeOUs: []revokedEntry{
			entry(revocation.EntityScopeSubtreeOUCriterionValue(user, audience, "reports", ":", "ou-a"))}},
		"audience": {AudienceOUs: []revokedEntry{
			entry(revocation.OUAudienceCriteria("ou-a", []string{audience})[0].Value)}},
	}
	for name, snapshot := range cases {
		s.Run(name, func() {
			cache := newRevokedCache()
			cache.replace(snapshot)
			e := newEnforcer(cache)
			token := security.RevocationIdentity{
				Subject: user, AppKey: client, Audiences: []string{audience}, Scopes: []string{"read", "reports:view"},
				OUID: "ou-a", EstablishedAt: revokedAt.Add(-time.Minute),
			}

			s.ErrorIs(e.EnsureNotRevoked(context.Background(), token), errTokenRevoked)

			otherUnit := token
			otherUnit.OUID = "ou-b"
			s.NoError(e.EnsureNotRevoked(context.Background(), otherUnit), "a token issued in another unit survives")

			noUnit := token
			noUnit.OUID = ""
			s.NoError(e.EnsureNotRevoked(context.Background(), noUnit), "a token stating no unit is not matched")

			later := token
			later.EstablishedAt = revokedAt.Add(time.Minute)
			s.NoError(e.EnsureNotRevoked(context.Background(), later), "a token issued after the cutoff proceeds")
		})
	}
}

func (s *EnforcerScopeTestSuite) TestUnitScopedEntryOfOneTypeDoesNotMatchAnother() {
	cache := newRevokedCache()
	cache.replace(revokedSnapshot{AppKeyOUs: []revokedEntry{
		{Value: revocation.SubjectOUCriterionValue("user-1", "ou-a"), ExpiryTime: time.Now().Add(time.Hour)},
	}})
	e := newEnforcer(cache)

	s.NoError(e.EnsureNotRevoked(context.Background(), security.RevocationIdentity{
		Subject: "user-1", OUID: "ou-a", EstablishedAt: time.Now(),
	}))
}
