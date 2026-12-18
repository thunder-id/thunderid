// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vci

import (
	"context"
	"errors"
	"slices"

	"github.com/stretchr/testify/mock"

	"github.com/thunder-id/thunderid/internal/openid4vc"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
	"github.com/thunder-id/thunderid/internal/vc/credential"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

type projectSettings map[string]openid4vc.Settings

func (p projectSettings) ProjectSettings(_ context.Context, projectID string) (openid4vc.Settings, bool, error) {
	s, ok := p[projectID]
	return s, ok, nil
}

// projectCredentials makes "pid" a configuration of the project gov, and "tax" one of energy.
func (s *PreAuthorizedOfferTestSuite) projectCredentials() {
	s.creds.EXPECT().GetCredentialConfigurationByHandle(inRuntimeContext, "pid").
		Return(&credential.CredentialConfigurationDTO{Handle: "pid", VCT: "v", ProjectID: "gov"}, nil).Maybe()
	s.creds.EXPECT().GetCredentialConfigurationByHandle(inRuntimeContext, "tax").
		Return(&credential.CredentialConfigurationDTO{Handle: "tax", VCT: "t", ProjectID: "energy"}, nil).Maybe()
}

// A project's PIN policy applies to the offers of its credentials, and the code remembers the project.
func (s *PreAuthorizedOfferTestSuite) TestProjectSettingsGovernTheOffer() {
	s.installOpenID4VC(`{}`)
	openid4vc.SetProjectSource(projectSettings{"gov": {
		PreAuthorizedCode: &openid4vc.PreAuthorizedCode{CodeTTLSeconds: 90, TxCodeRequired: true, TxCodeLength: 8},
	}})
	s.T().Cleanup(openid4vc.ResetProjects)
	s.projectCredentials()
	s.knownUser("user-1", true)

	resp, err := s.svc.CreatePreAuthorizedOffer(context.Background(), PreAuthorizedOfferRequest{
		CredentialConfigurationIDs: []string{"pid"}, UserID: "user-1"})
	s.Require().NoError(err)
	s.Len(resp.TxCode, 8, "the project requires a PIN of 8")
	s.EqualValues(90, resp.ExpiresIn)
	_, _, rec := s.takeOfferCode(resp.CredentialOffer)
	s.Equal("gov", rec.ProjectID)
}

// The project's PIN length is a floor: the issuer backend may ask for a longer PIN, not a shorter one.
func (s *PreAuthorizedOfferTestSuite) TestProjectTxCodeLengthIsAMinimum() {
	s.installOpenID4VC(`{}`)
	openid4vc.SetProjectSource(projectSettings{"gov": {
		PreAuthorizedCode: &openid4vc.PreAuthorizedCode{TxCodeRequired: true, TxCodeLength: 8},
	}})
	s.T().Cleanup(openid4vc.ResetProjects)
	s.projectCredentials()
	s.knownUser("user-1", true)

	_, err := s.svc.CreatePreAuthorizedOffer(context.Background(), PreAuthorizedOfferRequest{
		CredentialConfigurationIDs: []string{"pid"}, UserID: "user-1", TxCode: &TxCodeRequest{Length: 4}})
	s.ErrorIs(err, ErrInvalidRequest)

	resp, err := s.svc.CreatePreAuthorizedOffer(context.Background(), PreAuthorizedOfferRequest{
		CredentialConfigurationIDs: []string{"pid"}, UserID: "user-1", TxCode: &TxCodeRequest{Length: 10}})
	s.Require().NoError(err)
	s.Len(resp.TxCode, 10)
}

// Another project's offers keep the deployment's settings.
func (s *PreAuthorizedOfferTestSuite) TestOtherProjectKeepsTheDeploymentSettings() {
	s.installOpenID4VC(`{}`)
	openid4vc.SetProjectSource(projectSettings{"gov": {
		PreAuthorizedCode: &openid4vc.PreAuthorizedCode{TxCodeRequired: true, TxCodeLength: 8},
	}})
	s.T().Cleanup(openid4vc.ResetProjects)
	s.projectCredentials()
	s.knownUser("user-1", true)

	resp, err := s.svc.CreatePreAuthorizedOffer(context.Background(), PreAuthorizedOfferRequest{
		CredentialConfigurationIDs: []string{"tax"}, UserID: "user-1"})
	s.Require().NoError(err)
	s.Empty(resp.TxCode)
	s.EqualValues(60, resp.ExpiresIn)
}

// An offer may not mix the credentials of two projects.
func (s *PreAuthorizedOfferTestSuite) TestOfferMixingProjectsIsRefused() {
	s.projectCredentials()

	_, err := s.svc.CreatePreAuthorizedOffer(context.Background(), PreAuthorizedOfferRequest{
		CredentialConfigurationIDs: []string{"pid", "tax"}, UserID: "user-1"})
	s.ErrorIs(err, ErrInvalidRequest)
}

// ouProjects is an OU resolver in which each organization unit is in the projects it lists.
type ouProjects map[string][]string

func (o ouProjects) ProjectOfOU(context.Context, string) (string, error) { return "", nil }

func (o ouProjects) OUInProject(_ context.Context, ouID, projectID string) (bool, error) {
	if ouID == "broken" {
		return false, errors.New("the organization unit cannot be read")
	}
	return slices.Contains(o[ouID], projectID), nil
}

// A caller who may issue in a user's organization unit cannot issue the credentials of a project the unit is
// not in: the offer is refused as for an unknown credential, and no code is stored.
func (s *PreAuthorizedOfferTestSuite) TestOfferOfAnotherProjectIsRefused() {
	openid4vc.SetOUProjectResolver(ouProjects{"ou-1": {"energy"}})
	s.T().Cleanup(openid4vc.ResetProjects)
	s.projectCredentials()
	s.knownUser("user-1", true)

	_, err := s.svc.CreatePreAuthorizedOffer(context.Background(), PreAuthorizedOfferRequest{
		CredentialConfigurationIDs: []string{"pid"}, UserID: "user-1"})
	s.ErrorIs(err, ErrUnsupportedCredential)
}

// The credentials of the user's own project are offered.
func (s *PreAuthorizedOfferTestSuite) TestOfferOfTheUsersProjectIsAllowed() {
	s.installOpenID4VC(`{}`)
	openid4vc.SetOUProjectResolver(ouProjects{"ou-1": {"gov"}})
	s.T().Cleanup(openid4vc.ResetProjects)
	s.projectCredentials()
	s.knownUser("user-1", true)

	_, err := s.svc.CreatePreAuthorizedOffer(context.Background(), PreAuthorizedOfferRequest{
		CredentialConfigurationIDs: []string{"pid"}, UserID: "user-1"})
	s.NoError(err)
}

// When the project of the user's unit cannot be decided, the offer is refused rather than made.
func (s *PreAuthorizedOfferTestSuite) TestOfferFailsClosedWhenTheProjectCannotBeChecked() {
	openid4vc.SetOUProjectResolver(ouProjects{})
	s.T().Cleanup(openid4vc.ResetProjects)
	s.projectCredentials()
	s.users.EXPECT().GetUser(inRuntimeContext, "user-1", false).
		Return(&providers.User{ID: "user-1", OUID: "broken"}, nil)
	s.authz.EXPECT().IsActionAllowed(mock.Anything, security.ActionIssueVC,
		&sysauthz.ActionContext{ResourceType: security.ResourceTypeVerifiableCredential, OUID: "broken"}).
		Return(true, nil)

	_, err := s.svc.CreatePreAuthorizedOffer(context.Background(), PreAuthorizedOfferRequest{
		CredentialConfigurationIDs: []string{"pid"}, UserID: "user-1"})
	s.ErrorIs(err, ErrIssuance)
}

// A credential can ask for a PIN, or go without one, in place of the settings'.
func (s *PreAuthorizedOfferTestSuite) TestCredentialDecidesTheTxCode() {
	s.installOpenID4VC(`{}`)
	s.creds.EXPECT().GetCredentialConfigurationByHandle(inRuntimeContext, "pin").
		Return(&credential.CredentialConfigurationDTO{
			Handle: "pin", VCT: "v", TxCode: credential.TxCodeRequired}, nil).Maybe()
	s.creds.EXPECT().GetCredentialConfigurationByHandle(inRuntimeContext, "open").
		Return(&credential.CredentialConfigurationDTO{
			Handle: "open", VCT: "v", TxCode: credential.TxCodeNone}, nil).Maybe()
	s.creds.EXPECT().GetCredentialConfigurationByHandle(inRuntimeContext, "plain").
		Return(&credential.CredentialConfigurationDTO{Handle: "plain", VCT: "v"}, nil).Maybe()
	s.knownUser("user-1", true)

	offer := func(handles ...string) *PreAuthorizedOfferResponse {
		resp, err := s.svc.CreatePreAuthorizedOffer(context.Background(), PreAuthorizedOfferRequest{
			CredentialConfigurationIDs: handles, UserID: "user-1"})
		s.Require().NoError(err)
		return resp
	}
	s.NotEmpty(offer("pin").TxCode, "the credential asks for a PIN")
	s.Empty(offer("open").TxCode, "all the credentials of the offer go without")
	s.Empty(offer("plain").TxCode, "no choice follows the settings, which ask for none")
	s.NotEmpty(offer("open", "pin").TxCode, "one credential asking for a PIN is enough")
	s.Empty(offer("open", "plain").TxCode, "a credential that names no choice does not make the offer ask for one")
}

// Credentials that send their PIN differently leave the offer to name how.
func (s *PreAuthorizedOfferTestSuite) TestCredentialsDisagreeingOnTheTxCodeChannel() {
	s.installOpenID4VC(`{}`)
	s.creds.EXPECT().GetCredentialConfigurationByHandle(inRuntimeContext, "a").
		Return(&credential.CredentialConfigurationDTO{Handle: "a", VCT: "v", TxCodeChannel: "sms"}, nil).Maybe()
	s.creds.EXPECT().GetCredentialConfigurationByHandle(inRuntimeContext, "b").
		Return(&credential.CredentialConfigurationDTO{Handle: "b", VCT: "v", TxCodeChannel: "email"}, nil).Maybe()

	_, err := s.svc.CreatePreAuthorizedOffer(context.Background(), PreAuthorizedOfferRequest{
		CredentialConfigurationIDs: []string{"a", "b"}, UserID: "user-1"})
	s.ErrorIs(err, ErrInvalidRequest)
}
