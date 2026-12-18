// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package entity

import (
	"encoding/json"
	"html"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/thunder-id/thunderid/internal/system/cryptolib"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/transaction"
)

// TestCredentialHashRoundTrip guards against parameter propagation regressions like #5303.
func TestCredentialHashRoundTrip(t *testing.T) {
	tests := []struct {
		name string
		cfg  cryptolib.HashConfig
	}{
		{name: "SHA256", cfg: cryptolib.HashConfig{Algorithm: cryptolib.SHA256, SaltSize: 16}},
		{name: "PBKDF2", cfg: cryptolib.HashConfig{
			Algorithm: cryptolib.PBKDF2, SaltSize: 16, Iterations: 10000, KeySize: 32,
		}},
		{name: "ARGON2ID", cfg: cryptolib.HashConfig{
			Algorithm: cryptolib.ARGON2ID, SaltSize: 16, Memory: 65536, Iterations: 3,
			Parallelism: 2, KeySize: 32,
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hashService, err := cryptolib.Initialize(tt.cfg)
			require.NoError(t, err)

			svc := &entityService{
				hashService: hashService,
				logger:      log.GetLogger(),
			}

			plaintextJSON, err := json.Marshal(map[string]interface{}{"password": "correct horse battery staple"})
			require.NoError(t, err)

			storedJSON, err := svc.hashPlaintextCredentials(plaintextJSON)
			require.NoError(t, err)

			_, err = svc.verifyCredentials(t.Context(),
				map[string]interface{}{"password": "correct horse battery staple"}, storedJSON, nil, true)
			require.NoError(t, err, "correct password must verify against the persisted credential")

			_, err = svc.verifyCredentials(t.Context(),
				map[string]interface{}{"password": "wrong password"}, storedJSON, nil, true)
			require.ErrorIs(t, err, ErrAuthenticationFailed)
		})
	}
}

// TestLegacyEncodedCredentialMigration checks, with a real hash service, that a password hashed
// from its HTML-escaped form verifies from the raw value and is rehashed so the raw value then
// verifies directly.
func TestLegacyEncodedCredentialMigration(t *testing.T) {
	hashService, err := cryptolib.Initialize(cryptolib.HashConfig{
		Algorithm: cryptolib.PBKDF2, SaltSize: 16, Iterations: 1000, KeySize: 32,
	})
	require.NoError(t, err)

	passwords := []string{`tyy5fgh'fAe`, `q"uote`, `a&b`, `<lt`, `gt>`, `all'"&<>`, `lit&#39;eral`}
	for _, raw := range passwords {
		t.Run(raw, func(t *testing.T) {
			legacyJSON, err := (&entityService{hashService: hashService}).hashPlaintextCredentials(
				mustJSON(t, map[string]interface{}{"password": html.EscapeString(raw)}))
			require.NoError(t, err)

			store := newEntityStoreInterfaceMock(t)
			e := testEntity("legacy-roundtrip")
			store.On("GetEntityWithCredentials", mock.Anything, e.ID).
				Return(&entityWithCredentials{Entity: e, SchemaCredentials: legacyJSON}, nil)
			var migrated json.RawMessage
			store.On("UpdateCredentialsIfUnchanged", mock.Anything, e.ID, legacyJSON, mock.Anything).
				Run(func(args mock.Arguments) { migrated, _ = args.Get(3).(json.RawMessage) }).
				Return(true, nil).Once()
			svc := newEntityService(store, hashService, nil, nil, transaction.NewNoOpTransactioner())

			_, err = svc.AuthenticateEntityByID(t.Context(), e.ID, map[string]interface{}{"password": raw})
			require.NoError(t, err)
			require.NotEmpty(t, migrated)

			impl := &entityService{hashService: hashService, logger: log.GetLogger()}
			legacy, err := impl.verifyCredentials(t.Context(),
				map[string]interface{}{"password": raw}, migrated, nil, true)
			require.NoError(t, err)
			require.Empty(t, legacy, "the migrated hash must match the raw value directly")

			_, err = impl.verifyCredentials(t.Context(),
				map[string]interface{}{"password": html.EscapeString(raw)}, migrated, nil, true)
			require.ErrorIs(t, err, ErrAuthenticationFailed, "the escaped form must no longer verify")
		})
	}
}

func mustJSON(t *testing.T, v interface{}) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return b
}
