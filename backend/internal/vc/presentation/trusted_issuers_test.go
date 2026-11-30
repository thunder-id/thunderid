// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package presentation

import (
	"context"
	"fmt"

	"github.com/stretchr/testify/mock"

	"github.com/thunder-id/thunderid/internal/connection"
	"github.com/thunder-id/thunderid/internal/idp"
	"github.com/thunder-id/thunderid/internal/sharing"
	"github.com/thunder-id/thunderid/internal/system/resourcedependency"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/idp/idpmock"
	"github.com/thunder-id/thunderid/tests/mocks/sharingmock"
)

// newIssuerService builds a service whose identity provider serves the given connections.
func (suite *DefinitionServiceTestSuite) newIssuerService(
	idps idp.IDPServiceInterface, sharingSvc sharing.SharingServiceInterface,
) *definitionService {
	return newPresentationDefinitionService(newStatefulDefinitionStore(suite.T()), nil,
		allowAllAuthz(suite.T()), idps, sharingSvc, nil, false)
}

func (suite *DefinitionServiceTestSuite) TestCreateStoresTrustedIssuers() {
	svc, store := newTestDefinitionService(suite.T())

	created, svcErr := svc.CreatePresentationDefinition(context.Background(), &PresentationDefinitionDTO{
		Handle: "h", VCT: "v", TrustedIssuers: []string{"issuer-a", "issuer-b"},
	})
	suite.Require().Nil(svcErr)

	stored, err := store.GetPresentationDefinitionByID(context.Background(), created.ID)
	suite.Require().NoError(err)
	suite.Equal([]string{"issuer-a", "issuer-b"}, stored.TrustedIssuers)
}

func (suite *DefinitionServiceTestSuite) TestCreateTrustedIssuerListValidation() {
	tooMany := make([]string, 0, maxTrustedIssuers+1)
	for i := range maxTrustedIssuers + 1 {
		tooMany = append(tooMany, fmt.Sprintf("issuer-%d", i))
	}
	cases := []struct {
		name     string
		issuers  []string
		wantCode string
	}{
		{"no issuers", nil, ErrorDefinitionNoTrustedIssuers.Code},
		{"duplicate issuer", []string{"issuer-a", "issuer-a"}, ErrorDefinitionDuplicateTrustedIssuer.Code},
		{"too many issuers", tooMany, ErrorDefinitionTooManyTrustedIssuers.Code},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			svc, _ := newTestDefinitionService(suite.T())
			_, svcErr := svc.CreatePresentationDefinition(context.Background(), &PresentationDefinitionDTO{
				Handle: "h", VCT: "v", TrustedIssuers: tc.issuers,
			})
			suite.Require().NotNil(svcErr)
			suite.Equal(tc.wantCode, svcErr.Code)
		})
	}
}

func (suite *DefinitionServiceTestSuite) TestCreateAcceptsTheMaximumTrustedIssuers() {
	svc, _ := newTestDefinitionService(suite.T())
	issuers := make([]string, 0, maxTrustedIssuers)
	for i := range maxTrustedIssuers {
		issuers = append(issuers, fmt.Sprintf("issuer-%d", i))
	}

	_, svcErr := svc.CreatePresentationDefinition(context.Background(), &PresentationDefinitionDTO{
		Handle: "h", VCT: "v", TrustedIssuers: issuers,
	})
	suite.Nil(svcErr)
}

func (suite *DefinitionServiceTestSuite) TestCreateRejectsIssuersThatAreNotCredentialIssuers() {
	other := newTestIssuer("social", "ou-1", "sub")
	other.Type = providers.IDPTypeGoogle
	idps := idpmock.NewIDPServiceInterfaceMock(suite.T())
	idps.EXPECT().GetIdentityProvider(mock.Anything, "social").Return(other, nil)
	idps.EXPECT().GetIdentityProvider(mock.Anything, "missing").Return(nil, &idp.ErrorIDPNotFound)

	for name, id := range map[string]string{"unknown connection": "missing", "other connection type": "social"} {
		suite.Run(name, func() {
			svc := suite.newIssuerService(idps, sharingmock.NewSharingServiceInterfaceMock(suite.T()))
			_, svcErr := svc.CreatePresentationDefinition(context.Background(), &PresentationDefinitionDTO{
				Handle: "h", VCT: "v", OUID: "ou-1", TrustedIssuers: []string{id},
			})
			suite.Require().NotNil(svcErr)
			suite.Equal(ErrorDefinitionInvalidTrustedIssuer.Code, svcErr.Code)
		})
	}
}

func (suite *DefinitionServiceTestSuite) TestCreateReportsAnIdentityProviderFailure() {
	idps := idpmock.NewIDPServiceInterfaceMock(suite.T())
	idps.EXPECT().GetIdentityProvider(mock.Anything, "issuer-1").Return(nil, &tidcommon.InternalServerError)
	svc := suite.newIssuerService(idps, sharingmock.NewSharingServiceInterfaceMock(suite.T()))

	_, svcErr := svc.CreatePresentationDefinition(context.Background(), &PresentationDefinitionDTO{
		Handle: "h", VCT: "v", OUID: "ou-1", TrustedIssuers: testIssuers,
	})

	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestIssuerVisibilityToTheDefinitionOU() {
	idps := idpmock.NewIDPServiceInterfaceMock(suite.T())
	idps.EXPECT().GetIdentityProvider(mock.Anything, "issuer-1").Return(newTestIssuer("issuer-1", "ou-1", "sub"), nil)
	cases := []struct {
		name       string
		ouID       string
		shared     bool
		sharingErr *tidcommon.ServiceError
		wantCode   string
	}{
		{"owned by the unit", "ou-1", false, nil, ""},
		{"shared into the unit", "ou-2", true, nil, ""},
		{"not visible to the unit", "ou-2", false, nil, ErrorDefinitionTrustedIssuerNotVisible.Code},
		{"sharing failure", "ou-2", false, &tidcommon.InternalServerError, tidcommon.InternalServerError.Code},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			sharingSvc := sharingmock.NewSharingServiceInterfaceMock(suite.T())
			sharingSvc.EXPECT().IsSharedWith(mock.Anything, connection.ConnectionSharingType, "issuer-1", tc.ouID).
				Return(tc.shared, tc.sharingErr).Maybe()
			svc := suite.newIssuerService(idps, sharingSvc)
			_, svcErr := svc.CreatePresentationDefinition(context.Background(), &PresentationDefinitionDTO{
				Handle: "h", VCT: "v", OUID: tc.ouID, TrustedIssuers: testIssuers,
			})
			if tc.wantCode == "" {
				suite.Nil(svcErr)
				return
			}
			suite.Require().NotNil(svcErr)
			suite.Equal(tc.wantCode, svcErr.Code)
		})
	}
}

func (suite *DefinitionServiceTestSuite) TestIssuerOfAnotherUnitIsNotVisibleWithoutASharingService() {
	idps := idpmock.NewIDPServiceInterfaceMock(suite.T())
	idps.EXPECT().GetIdentityProvider(mock.Anything, "issuer-1").Return(newTestIssuer("issuer-1", "ou-1", "sub"), nil)
	svc := newPresentationDefinitionService(
		newStatefulDefinitionStore(suite.T()), nil, allowAllAuthz(suite.T()), idps, nil, nil, false)

	_, svcErr := svc.CreatePresentationDefinition(context.Background(), &PresentationDefinitionDTO{
		Handle: "h", VCT: "v", OUID: "ou-2", TrustedIssuers: testIssuers,
	})

	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorDefinitionTrustedIssuerNotVisible.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestMixedSubjectClaims() {
	idps := idpmock.NewIDPServiceInterfaceMock(suite.T())
	idps.EXPECT().GetIdentityProvider(mock.Anything, "by-national-id").
		Return(newTestIssuer("by-national-id", "ou-1", "national_id"), nil)
	idps.EXPECT().GetIdentityProvider(mock.Anything, "by-passport").
		Return(newTestIssuer("by-passport", "ou-1", "passport_no"), nil)
	idps.EXPECT().GetIdentityProvider(mock.Anything, "by-national-2").
		Return(newTestIssuer("by-national-2", "ou-1", "national_id"), nil)
	cases := []struct {
		name      string
		issuers   []string
		mandatory []string
		wantCode  string
	}{
		{"mixed with one mandatory", []string{"by-national-id", "by-passport"}, []string{"national_id"},
			ErrorDefinitionMixedSubjectClaims.Code},
		{"mixed with both mandatory", []string{"by-national-id", "by-passport"},
			[]string{"national_id", "passport_no"}, ErrorDefinitionMixedSubjectClaims.Code},
		{"mixed and verify only", []string{"by-national-id", "by-passport"}, []string{"given_name"}, ""},
		{"shared mandatory claim", []string{"by-national-id", "by-national-2"}, []string{"national_id"}, ""},
		{"single issuer", []string{"by-passport"}, []string{"passport_no"}, ""},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			svc := suite.newIssuerService(idps, sharingmock.NewSharingServiceInterfaceMock(suite.T()))
			_, svcErr := svc.CreatePresentationDefinition(context.Background(), &PresentationDefinitionDTO{
				Handle: "h", VCT: "v", OUID: "ou-1", MandatoryClaims: tc.mandatory, TrustedIssuers: tc.issuers,
			})
			if tc.wantCode == "" {
				suite.Nil(svcErr)
				return
			}
			suite.Require().NotNil(svcErr)
			suite.Equal(tc.wantCode, svcErr.Code)
		})
	}
}

func (suite *DefinitionServiceTestSuite) TestUpdateValidatesTrustedIssuers() {
	idps := idpmock.NewIDPServiceInterfaceMock(suite.T())
	idps.EXPECT().GetIdentityProvider(mock.Anything, "issuer-1").Return(newTestIssuer("issuer-1", "ou-1", "sub"), nil)
	idps.EXPECT().GetIdentityProvider(mock.Anything, "missing").Return(nil, &idp.ErrorIDPNotFound)
	svc := suite.newIssuerService(idps, sharingmock.NewSharingServiceInterfaceMock(suite.T()))
	ctx := context.Background()
	created, svcErr := svc.CreatePresentationDefinition(ctx, &PresentationDefinitionDTO{
		Handle: "h", VCT: "v", OUID: "ou-1", TrustedIssuers: testIssuers,
	})
	suite.Require().Nil(svcErr)

	_, svcErr = svc.UpdatePresentationDefinition(ctx, created.ID, &PresentationDefinitionDTO{
		Handle: "h", VCT: "v", OUID: "ou-1", TrustedIssuers: []string{"missing"},
	})
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorDefinitionInvalidTrustedIssuer.Code, svcErr.Code)

	_, svcErr = svc.UpdatePresentationDefinition(ctx, created.ID, &PresentationDefinitionDTO{
		Handle: "h", VCT: "v", OUID: "ou-1",
	})
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorDefinitionNoTrustedIssuers.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestResolveIssuers() {
	idps := idpmock.NewIDPServiceInterfaceMock(suite.T())
	idps.EXPECT().GetIdentityProvider(mock.Anything, "by-national-id").
		Return(newTestIssuer("by-national-id", "ou-1", "national_id"), nil)
	idps.EXPECT().GetIdentityProvider(mock.Anything, "by-national-2").
		Return(newTestIssuer("by-national-2", "ou-1", "national_id"), nil)
	idps.EXPECT().GetIdentityProvider(mock.Anything, "by-passport").
		Return(newTestIssuer("by-passport", "ou-1", "passport_no"), nil)
	idps.EXPECT().GetIdentityProvider(mock.Anything, "other-ou").
		Return(newTestIssuer("other-ou", "ou-2", "national_id"), nil)
	idps.EXPECT().GetIdentityProvider(mock.Anything, "social").
		Return(&providers.IDPDTO{ID: "social", Type: providers.IDPTypeGoogle}, nil)
	idps.EXPECT().GetIdentityProvider(mock.Anything, "gone").Return(nil, &idp.ErrorIDPNotFound)
	sharingSvc := sharingmock.NewSharingServiceInterfaceMock(suite.T())
	sharingSvc.EXPECT().IsSharedWith(mock.Anything, connection.ConnectionSharingType, "other-ou", "ou-1").
		Return(false, nil)
	svc := suite.newIssuerService(idps, sharingSvc)
	mandatory := []string{"national_id"}

	cases := []struct {
		name         string
		dto          PresentationDefinitionDTO
		wantIssuers  []string
		wantCanSign  bool
		wantSubject  string
		wantInternal bool
	}{
		{"can sign in", PresentationDefinitionDTO{
			MandatoryClaims: mandatory, TrustedIssuers: []string{"by-national-id", "by-national-2"},
		}, []string{"by-national-id", "by-national-2"}, true, "national_id", false},
		{"subject claim is not mandatory", PresentationDefinitionDTO{
			MandatoryClaims: []string{"given_name"}, TrustedIssuers: []string{"by-national-id"},
		}, []string{"by-national-id"}, false, "", false},
		{"mixed subject claims", PresentationDefinitionDTO{
			MandatoryClaims: mandatory, TrustedIssuers: []string{"by-national-id", "by-passport"},
		}, []string{"by-national-id", "by-passport"}, false, "", false},
		{"an issuer was deleted", PresentationDefinitionDTO{
			MandatoryClaims: mandatory, TrustedIssuers: []string{"by-national-id", "gone"},
		}, []string{"by-national-id"}, false, "", false},
		{"an issuer is no longer a credential issuer", PresentationDefinitionDTO{
			MandatoryClaims: mandatory, TrustedIssuers: []string{"by-national-id", "social"},
		}, []string{"by-national-id"}, false, "", false},
		{"an issuer is no longer visible", PresentationDefinitionDTO{
			MandatoryClaims: mandatory, TrustedIssuers: []string{"by-national-id", "other-ou"},
		}, []string{"by-national-id"}, false, "", false},
		{"no issuers", PresentationDefinitionDTO{MandatoryClaims: mandatory}, nil, false, "", false},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			resolved, svcErr := svc.ResolveIssuers(context.Background(), withOU(&tc.dto))
			suite.Require().Nil(svcErr)
			ids := make([]string, 0, len(resolved.Issuers))
			for _, issuer := range resolved.Issuers {
				ids = append(ids, issuer.ID)
			}
			if tc.wantIssuers == nil {
				suite.Empty(ids)
			} else {
				suite.Equal(tc.wantIssuers, ids)
			}
			suite.Equal(tc.wantCanSign, resolved.CanSignIn)
			suite.Equal(tc.wantSubject, resolved.SubjectClaim)
		})
	}
}

func (suite *DefinitionServiceTestSuite) TestResolveIssuersReportsAnIdentityProviderFailure() {
	idps := idpmock.NewIDPServiceInterfaceMock(suite.T())
	idps.EXPECT().GetIdentityProvider(mock.Anything, "issuer-1").Return(nil, &tidcommon.InternalServerError)
	svc := suite.newIssuerService(idps, sharingmock.NewSharingServiceInterfaceMock(suite.T()))

	dto := &PresentationDefinitionDTO{OUID: "ou-1", TrustedIssuers: testIssuers}

	resolved, svcErr := svc.ResolveIssuers(context.Background(), dto)

	suite.Nil(resolved)
	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestResolveIssuersReadsTheCurrentSubjectClaim() {
	idps := idpmock.NewIDPServiceInterfaceMock(suite.T())
	idps.EXPECT().GetIdentityProvider(mock.Anything, "issuer-1").
		Return(newTestIssuer("issuer-1", "ou-1", "national_id"), nil).Once()
	idps.EXPECT().GetIdentityProvider(mock.Anything, "issuer-1").
		Return(newTestIssuer("issuer-1", "ou-1", "passport_no"), nil).Once()
	svc := suite.newIssuerService(idps, sharingmock.NewSharingServiceInterfaceMock(suite.T()))
	dto := &PresentationDefinitionDTO{
		OUID: "ou-1", MandatoryClaims: []string{"national_id"}, TrustedIssuers: testIssuers,
	}

	resolved, _ := svc.ResolveIssuers(context.Background(), dto)
	suite.True(resolved.CanSignIn)

	resolved, _ = svc.ResolveIssuers(context.Background(), dto)
	suite.False(resolved.CanSignIn)
}

func (suite *DefinitionServiceTestSuite) TestGetResourceDependenciesOfAnIssuer() {
	store := newDefinitionStoreInterfaceMock(suite.T())
	store.EXPECT().ListPresentationDefinitions(context.Background()).Return([]PresentationDefinitionDTO{
		{ID: "pd-1", Handle: "uses-both", TrustedIssuers: []string{"issuer-1", "issuer-2"}},
		{ID: "pd-2", Handle: "uses-other", TrustedIssuers: []string{"issuer-2"}},
		{ID: "pd-3", Handle: "uses-first", TrustedIssuers: []string{"issuer-1"}},
	}, nil)
	svc := newPresentationDefinitionService(store, nil, allowAllAuthz(suite.T()),
		idpmock.NewIDPServiceInterfaceMock(suite.T()), nil, nil, false)

	deps, err := svc.GetResourceDependencies(context.Background(), resourcedependency.ResourceTypeIDP, "issuer-1")

	suite.Require().NoError(err)
	suite.Equal([]resourcedependency.ResourceDependency{
		{ResourceType: resourcedependency.ResourceTypeVPDefinition, ID: "pd-1", DisplayName: "uses-both",
			BehaviorOnDelete: resourcedependency.BehaviorRestrict},
		{ResourceType: resourcedependency.ResourceTypeVPDefinition, ID: "pd-3", DisplayName: "uses-first",
			BehaviorOnDelete: resourcedependency.BehaviorRestrict},
	}, deps)
}

func (suite *DefinitionServiceTestSuite) TestGetResourceDependenciesOfAnIssuerReportsStoreFailure() {
	store := newDefinitionStoreInterfaceMock(suite.T())
	store.EXPECT().ListPresentationDefinitions(context.Background()).Return(nil, fmt.Errorf("db down"))
	svc := newPresentationDefinitionService(store, nil, allowAllAuthz(suite.T()),
		idpmock.NewIDPServiceInterfaceMock(suite.T()), nil, nil, false)

	deps, err := svc.GetResourceDependencies(context.Background(), resourcedependency.ResourceTypeIDP, "issuer-1")

	suite.Error(err)
	suite.Nil(deps)
}

func (suite *DefinitionServiceTestSuite) TestGetResourceDependenciesOfOtherTypesAreNone() {
	svc, _ := newTestDefinitionService(suite.T())

	deps, err := svc.GetResourceDependencies(context.Background(), resourcedependency.ResourceTypeRole, "role-1")

	suite.NoError(err)
	suite.Empty(deps)
}

func (suite *DefinitionServiceTestSuite) TestValidateDefinitionWrapperChecksTrustedIssuers() {
	idps := idpmock.NewIDPServiceInterfaceMock(suite.T())
	idps.EXPECT().GetIdentityProvider(mock.Anything, "issuer-1").Return(newTestIssuer("issuer-1", "ou-1", "sub"), nil)
	idps.EXPECT().GetIdentityProvider(mock.Anything, "missing").Return(nil, &idp.ErrorIDPNotFound)
	sharingSvc := sharingmock.NewSharingServiceInterfaceMock(suite.T())
	sharingSvc.EXPECT().IsSharedWith(mock.Anything, connection.ConnectionSharingType, "issuer-1", "ou-2").
		Return(false, nil)
	svc := suite.newIssuerService(idps, sharingSvc)

	valid := &PresentationDefinitionDTO{ID: "pd-1", Handle: "h", VCT: "v", OUID: "ou-1", TrustedIssuers: testIssuers}
	suite.Require().NoError(validateDefinitionWrapper(valid, nil, nil, svc))

	unknown := &PresentationDefinitionDTO{
		ID: "pd-2", Handle: "h2", VCT: "v", OUID: "ou-1", TrustedIssuers: []string{"missing"},
	}
	err := validateDefinitionWrapper(unknown, nil, nil, svc)
	suite.Require().Error(err)
	suite.Contains(err.Error(), ErrorDefinitionInvalidTrustedIssuer.Error.DefaultValue)

	otherOU := &PresentationDefinitionDTO{
		ID: "pd-3", Handle: "h3", VCT: "v", OUID: "ou-2", TrustedIssuers: testIssuers,
	}
	suite.Error(validateDefinitionWrapper(otherOU, nil, nil, svc))
}

func withOU(dto *PresentationDefinitionDTO) *PresentationDefinitionDTO {
	dto.OUID = "ou-1"
	return dto
}
