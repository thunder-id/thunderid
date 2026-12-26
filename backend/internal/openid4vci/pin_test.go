// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vci

import (
	"context"

	"github.com/thunder-id/thunderid/internal/vc/credential"
)

// credentials makes the credential configurations known by handle.
func (s *PreAuthorizedOfferTestSuite) credentials(cfgs ...*credential.CredentialConfigurationDTO) []string {
	ids := make([]string, 0, len(cfgs))
	for _, c := range cfgs {
		s.creds.EXPECT().GetCredentialConfigurationByHandle(inRuntimeContext, c.Handle).Return(c, nil)
		ids = append(ids, c.Handle)
	}
	return ids
}

// offerFor creates an offer for the credentials, with the request's tx_code, for user-1.
func (s *PreAuthorizedOfferTestSuite) offerFor(
	tx *TxCodeRequest, cfgs ...*credential.CredentialConfigurationDTO,
) (*PreAuthorizedOfferResponse, error) {
	ids := s.credentials(cfgs...)
	s.knownUser("user-1", true)
	return s.svc.CreatePreAuthorizedOffer(context.Background(), PreAuthorizedOfferRequest{
		CredentialConfigurationIDs: ids, UserID: "user-1", TxCode: tx})
}

func (s *PreAuthorizedOfferTestSuite) TestServerDefaultDecidesWhenTheCredentialSaysNothing() {
	s.svc.cfg.TxCodeRequired = true
	resp, err := s.offerFor(nil, &credential.CredentialConfigurationDTO{Handle: "pid", VCT: "v"})
	s.Require().NoError(err)
	s.Len(resp.TxCode, defaultTxCodeLength, "the server generates and returns the PIN")
	_, grant, _ := s.takeOfferCode(resp.CredentialOffer)
	s.Equal(map[string]interface{}{"input_mode": "numeric", "length": defaultTxCodeLength}, grant["tx_code"],
		"the wallet gets the specification's tx_code object only")

	s.SetupTest()
	s.svc.cfg.TxCodeRequired = false
	resp, err = s.offerFor(nil, &credential.CredentialConfigurationDTO{Handle: "pid", VCT: "v"})
	s.Require().NoError(err)
	s.Empty(resp.TxCode)
	_, grant, _ = s.takeOfferCode(resp.CredentialOffer)
	s.NotContains(grant, "tx_code")
}

func (s *PreAuthorizedOfferTestSuite) TestCredentialPINSettingBeatsTheServerDefault() {
	s.svc.cfg.TxCodeRequired = false
	resp, err := s.offerFor(nil, &credential.CredentialConfigurationDTO{Handle: "pid", VCT: "v",
		TxCode: txCodeSetting(credential.TxCodeRequired)})
	s.Require().NoError(err)
	s.NotEmpty(resp.TxCode)

	s.SetupTest()
	s.svc.cfg.TxCodeRequired = true
	resp, err = s.offerFor(nil, &credential.CredentialConfigurationDTO{Handle: "pid", VCT: "v",
		TxCode: txCodeSetting(credential.TxCodeNone)})
	s.Require().NoError(err)
	s.Empty(resp.TxCode)
}

func (s *PreAuthorizedOfferTestSuite) TestARequestCannotAskForAPINWhenTheCredentialsSayNone() {
	_, err := s.offerFor(&TxCodeRequest{},
		&credential.CredentialConfigurationDTO{Handle: "pid", VCT: "v",
			TxCode: txCodeSetting(credential.TxCodeNone)},
		&credential.CredentialConfigurationDTO{Handle: "address", VCT: "v",
			TxCode: txCodeSetting(credential.TxCodeNone)})
	s.ErrorIs(err, ErrInvalidRequest)
	s.Contains(err.Error(), "says no PIN")
}

func (s *PreAuthorizedOfferTestSuite) TestAMixedOfferAsksForAPINWhenOneCredentialRequiresIt() {
	resp, err := s.offerFor(nil,
		&credential.CredentialConfigurationDTO{Handle: "pid", VCT: "v",
			TxCode: txCodeSetting(credential.TxCodeNone)},
		&credential.CredentialConfigurationDTO{Handle: "address", VCT: "v",
			TxCode: txCodeSetting(credential.TxCodeRequired)})
	s.Require().NoError(err)
	s.NotEmpty(resp.TxCode)
}

func (s *PreAuthorizedOfferTestSuite) TestOfferRefusedWhenACredentialAllowsNoPreAuthorizedOffers() {
	off := false
	allowed := &credential.CredentialConfigurationDTO{Handle: "pid", VCT: "v"}
	refusing := &credential.CredentialConfigurationDTO{Handle: "address", VCT: "v", PreAuthorizedEnabled: &off}
	for name, cfgs := range map[string][]*credential.CredentialConfigurationDTO{
		"single": {refusing}, "several": {allowed, refusing}} {
		s.Run(name, func() {
			s.SetupTest()
			resp, err := s.offerFor(&TxCodeRequest{}, cfgs...)
			s.ErrorIs(err, ErrInvalidRequest)
			s.Contains(err.Error(), `"address"`)
			s.Nil(resp)
		})
	}
}

func (s *PreAuthorizedOfferTestSuite) TestMaxAttemptsIsStoredAndNotOfferedToTheWallet() {
	s.svc.cfg.TxCodeMaxAttempts = 5
	cfg := &credential.CredentialConfigurationDTO{Handle: "pid", VCT: "v"}
	resp, err := s.offerFor(&TxCodeRequest{MaxAttempts: 2}, cfg)
	s.Require().NoError(err)
	_, grant, rec := s.takeOfferCode(resp.CredentialOffer)
	s.Equal(2, rec.MaxAttempts)
	s.NotContains(grant["tx_code"], "max_attempts")
}

func (s *PreAuthorizedOfferTestSuite) TestMaxAttemptsAbsentFollowsTheServer() {
	resp, err := s.offerFor(&TxCodeRequest{}, &credential.CredentialConfigurationDTO{Handle: "pid", VCT: "v"})
	s.Require().NoError(err)
	_, _, rec := s.takeOfferCode(resp.CredentialOffer)
	s.Zero(rec.MaxAttempts, "no explicit value is stored: the server's limit applies at redemption")
}

func (s *PreAuthorizedOfferTestSuite) TestMaxAttemptsAboveTheServerLimitIsRefused() {
	s.svc.cfg.TxCodeMaxAttempts = 3
	for _, attempts := range []int{4, -1} {
		_, err := s.offerFor(&TxCodeRequest{MaxAttempts: attempts},
			&credential.CredentialConfigurationDTO{Handle: "pid", VCT: "v"})
		s.ErrorIs(err, ErrInvalidRequest, attempts)
		s.Contains(err.Error(), "at most 3")
	}

	// Without a configured limit the ceiling is the default, 3.
	s.svc.cfg.TxCodeMaxAttempts = 0
	cfg := &credential.CredentialConfigurationDTO{Handle: "pid", VCT: "v"}
	_, err := s.offerFor(&TxCodeRequest{MaxAttempts: 4}, cfg)
	s.ErrorIs(err, ErrInvalidRequest)
}

func (s *PreAuthorizedOfferTestSuite) TestLengthBelowTheServerFloorIsRefused() {
	s.svc.cfg.TxCodeLength = 8
	cfg := &credential.CredentialConfigurationDTO{Handle: "pid", VCT: "v"}
	_, err := s.offerFor(&TxCodeRequest{Length: 6}, cfg)
	s.ErrorIs(err, ErrInvalidRequest)
	s.Contains(err.Error(), "at least 8")

	resp, err := s.offerFor(&TxCodeRequest{Length: 10}, cfg)
	s.Require().NoError(err)
	s.Len(resp.TxCode, 10)
}

func (s *PreAuthorizedOfferTestSuite) TestTheDescriptionIsTheApplicationsOrAbsent() {
	cfg := &credential.CredentialConfigurationDTO{Handle: "pid", VCT: "v"}
	resp, err := s.offerFor(&TxCodeRequest{}, cfg)
	s.Require().NoError(err)
	_, grant, _ := s.takeOfferCode(resp.CredentialOffer)
	s.NotContains(grant["tx_code"], "description")

	s.SetupTest()
	resp, err = s.offerFor(&TxCodeRequest{Description: "Sent to your phone"}, cfg)
	s.Require().NoError(err)
	_, grant, _ = s.takeOfferCode(resp.CredentialOffer)
	s.Equal("Sent to your phone", grant["tx_code"].(map[string]interface{})["description"])
}

// txCodeSetting returns the transaction code setting of a credential configuration.
func txCodeSetting(value string) *string { return &value }
