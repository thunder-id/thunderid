// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vci

import (
	"context"
	"encoding/json"

	"github.com/thunder-id/thunderid/internal/openid4vc"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

type openid4vcReader struct{ value any }

func (r openid4vcReader) GetMergedConfig(_ context.Context, _ string) (any, *common.ServiceError) {
	return r.value, nil
}

// installOpenID4VC makes the openid4vc section hold writable over the base, as an administrator's change would.
func (s *PreAuthorizedOfferTestSuite) installOpenID4VC(writable string) {
	base := openid4vc.Settings{
		WalletProviders:   &openid4vc.WalletProviders{TrustedCertificates: []string{}},
		KeyAttestation:    &openid4vc.KeyAttestation{},
		PreAuthorizedCode: &openid4vc.PreAuthorizedCode{CodeTTLSeconds: 60},
		StatusList:        &openid4vc.StatusList{},
	}
	h := openid4vc.NewHandler(base)
	layer, err := h.Decode(json.RawMessage(writable))
	s.Require().NoError(err)
	s.Require().NoError(h.Validate(context.Background(), layer, nil, nil))
	openid4vc.Initialize(openid4vcReader{value: h.Merge(nil, layer)}, base)
	s.T().Cleanup(openid4vc.Reset)
}

// The VC settings apply to the next offer without a restart: a required transaction code of the set
// length, and the set code lifetime.
func (s *PreAuthorizedOfferTestSuite) TestOpenID4VCSettingsRequireTxCode() {
	s.installOpenID4VC(`{"preAuthorizedCode": {"codeTtlSeconds": 120, "txCodeRequired": true, "txCodeLength": 8,
		"txCodeMaxAttempts": 3}}`)
	s.knownCredential()
	s.knownUser("user-1", true)

	resp, err := s.svc.CreatePreAuthorizedOffer(context.Background(), PreAuthorizedOfferRequest{
		CredentialConfigurationIDs: []string{"pid"}, UserID: "user-1"})
	s.Require().NoError(err)
	s.Len(resp.TxCode, 8, "the backend asked for no code, the settings require one")
	s.EqualValues(120, resp.ExpiresIn)
	_, grant, rec := s.takeOfferCode(resp.CredentialOffer)
	s.Contains(grant, "tx_code")
	s.True(rec.MatchesTxCode(resp.TxCode))
}

// Without the setting, an offer the backend asks no code for has none.
func (s *PreAuthorizedOfferTestSuite) TestOpenID4VCSettingsOptionalTxCode() {
	s.installOpenID4VC(`{}`)
	s.knownCredential()
	s.knownUser("user-1", true)

	resp, err := s.svc.CreatePreAuthorizedOffer(context.Background(), PreAuthorizedOfferRequest{
		CredentialConfigurationIDs: []string{"pid"}, UserID: "user-1"})
	s.Require().NoError(err)
	s.Empty(resp.TxCode)
}
