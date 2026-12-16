// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vci

import (
	"context"

	"github.com/thunder-id/thunderid/internal/openid4vc"
	"github.com/thunder-id/thunderid/internal/system/log"
)

// policy returns the issuer configuration in effect for a request: the startup configuration with the
// openid4vc server-config section laid over it, and then the settings of the project the context names
// (openid4vc.WithProject), so an administrator's change applies without a restart. The status list size and
// whether status lists are on stay as started; the status list is the deployment's for every project.
func (s *openid4vciService) policy(ctx context.Context) serviceConfig {
	cfg := s.cfg
	projectID := openid4vc.ProjectFromContext(ctx)
	settings, ok := openid4vc.LookupProject(ctx, projectID)
	if !ok {
		return cfg
	}
	if anchors, _, err := openid4vc.WalletProviderAnchorsForProject(ctx, projectID); err == nil {
		cfg.KeyAttestation.Anchors = anchors
	} else {
		log.GetLogger().Error(ctx, "Invalid wallet provider certificates in the VC settings", log.Error(err))
	}
	cfg.DefaultProfile = settings.DefaultConformance()
	ka := settings.KeyAttestation
	cfg.KeyAttestation.RequiredFor = ka.RequiredFor
	cfg.KeyAttestation.KeyStorage = ka.KeyStorage
	cfg.KeyAttestation.UserAuthentication = ka.UserAuthentication
	cfg.KeyAttestation.MaxAge = openid4vc.Seconds(ka.MaxAgeSeconds)

	pc := settings.PreAuthorizedCode
	cfg.PreAuthorizedCodeTTL = openid4vc.Seconds(pc.CodeTTLSeconds)
	cfg.TxCodeRequired = pc.TxCodeRequired
	cfg.TxCodeLength = pc.TxCodeLength
	cfg.TxCodeDelivery = txCodeDeliveryPolicyFrom(pc.TxCodeDelivery)

	if sl := settings.StatusList; sl.TTLSeconds > 0 {
		cfg.StatusList.TTL = openid4vc.Seconds(sl.TTLSeconds)
		cfg.StatusList.MinValidity = openid4vc.Seconds(sl.MinValiditySeconds)
	}
	return cfg
}
