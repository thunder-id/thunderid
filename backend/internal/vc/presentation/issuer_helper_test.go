// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package presentation

import (
	"context"
	"testing"

	"github.com/stretchr/testify/mock"

	"github.com/thunder-id/thunderid/internal/idp"
	"github.com/thunder-id/thunderid/internal/ou"
	"github.com/thunder-id/thunderid/internal/system/cmodels"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/idp/idpmock"
	"github.com/thunder-id/thunderid/tests/mocks/sharingmock"
)

// testIssuers is the one trusted issuer every definition needs, for tests that are not about issuer trust.
var testIssuers = []string{"issuer-1"}

// newTestIssuer builds a credential issuer connection owned by an organization unit.
func newTestIssuer(id, ouID, subjectClaim string) *providers.IDPDTO {
	prop, _ := cmodels.NewProperty(idp.PropSubjectClaim, subjectClaim, false)
	return &providers.IDPDTO{
		ID: id, Name: id, OUID: ouID, Type: providers.IDPTypeVCIssuer, Properties: []cmodels.Property{*prop},
	}
}

// newServiceForTest builds a service whose issuers resolve to credential issuers visible to every unit, for
// tests that are not about issuer trust.
func newServiceForTest(
	t *testing.T, store definitionStoreInterface, ouService ou.OrganizationUnitServiceInterface,
	authzSvc sysauthz.SystemAuthorizationServiceInterface, projectValidator projectOUValidator, projectRequired bool,
) *definitionService {
	idps := idpmock.NewIDPServiceInterfaceMock(t)
	idps.EXPECT().GetIdentityProvider(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, id string) (*providers.IDPDTO, *tidcommon.ServiceError) {
			return newTestIssuer(id, "issuer-ou", "sub"), nil
		}).Maybe()
	sharingSvc := sharingmock.NewSharingServiceInterfaceMock(t)
	sharingSvc.EXPECT().IsSharedWith(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(true, nil).Maybe()
	return newPresentationDefinitionService(store, ouService, authzSvc, idps, sharingSvc,
		projectValidator, projectRequired)
}
