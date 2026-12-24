// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package totp

import (
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	authnconfig "github.com/thunder-id/thunderid/internal/authn/config"
	"github.com/thunder-id/thunderid/internal/entity"
	"github.com/thunder-id/thunderid/internal/entitytype"
	"github.com/thunder-id/thunderid/internal/identitygovernance"
)

// Initialize creates the authenticator app (TOTP) service.
func Initialize(
	entityService entity.EntityServiceInterface,
	entityTypeService entitytype.EntityTypeServiceInterface,
	runtimeStore providers.RuntimeStoreProvider,
	crypto providers.RuntimeCryptoProvider,
	governance identitygovernance.IdentityGovernanceServiceInterface,
	cfg authnconfig.TOTPConfig,
) TOTPServiceInterface {
	return newTOTPService(entityService, entityTypeService, runtimeStore, crypto, governance, cfg)
}
