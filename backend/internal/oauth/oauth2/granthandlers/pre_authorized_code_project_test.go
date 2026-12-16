// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package granthandlers

import (
	"context"
	"time"

	"github.com/thunder-id/thunderid/internal/oauth/oauth2/preauthcode"
	"github.com/thunder-id/thunderid/internal/openid4vc"
)

type projectAttempts map[string]openid4vc.Settings

func (p projectAttempts) ProjectSettings(_ context.Context, projectID string) (openid4vc.Settings, bool, error) {
	s, ok := p[projectID]
	return s, ok, nil
}

// The project of the offer sets how many wrong PINs withdraw its code.
func (s *PreAuthorizedCodeGrantTestSuite) TestProjectSetsTheAttemptsAllowed() {
	openid4vc.Initialize(nil, openid4vc.Settings{
		WalletProviders: &openid4vc.WalletProviders{}, KeyAttestation: &openid4vc.KeyAttestation{},
		PreAuthorizedCode: &openid4vc.PreAuthorizedCode{TxCodeMaxAttempts: 5},
		StatusList:        &openid4vc.StatusList{},
	})
	openid4vc.SetProjectSource(projectAttempts{
		"gov": {PreAuthorizedCode: &openid4vc.PreAuthorizedCode{TxCodeMaxAttempts: 1}},
	})
	s.T().Cleanup(func() {
		openid4vc.Reset()
		openid4vc.ResetProjects()
	})
	ctx := context.Background()
	s.Require().NoError(s.store.Save(ctx, "code", &preauthcode.Record{UserID: testGrantSubject,
		CredentialConfigurationIDs: []string{"pid"}, TxCodeHash: preauthcode.Digest("4935"), ProjectID: "gov",
		ExpiresAt: time.Now().Add(time.Minute)}))

	_, errResp := s.handler.HandleGrant(ctx, s.request("code", "0000"), s.app)
	s.Require().NotNil(errResp)
	_, errResp = s.handler.HandleGrant(ctx, s.request("code", "4935"), s.app)
	s.Require().NotNil(errResp, "one wrong PIN withdraws the code in this project")
	s.Equal("Invalid or expired pre-authorized_code", errResp.ErrorDescription)

	handler := s.handler.(*preAuthorizedCodeGrantHandler)
	s.Equal(5, handler.attemptsAllowed(ctx, "energy"), "another project follows the deployment")
}
