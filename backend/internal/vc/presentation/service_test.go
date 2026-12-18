// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package presentation

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/connection"
	"github.com/thunder-id/thunderid/internal/idp"
	"github.com/thunder-id/thunderid/internal/ou"
	"github.com/thunder-id/thunderid/internal/sharing"
	"github.com/thunder-id/thunderid/internal/system/cmodels"
	"github.com/thunder-id/thunderid/internal/system/config"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/projectscope"
	"github.com/thunder-id/thunderid/internal/system/resourcedependency"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/thunder-id/thunderid/tests/mocks/idp/idpmock"
	"github.com/thunder-id/thunderid/tests/mocks/oumock"
	"github.com/thunder-id/thunderid/tests/mocks/sharingmock"
)

type DefinitionServiceTestSuite struct {
	suite.Suite
}

func TestDefinitionServiceTestSuite(t *testing.T) {
	suite.Run(t, new(DefinitionServiceTestSuite))
}

// SetupTest pins the store mode to mutable so the service's declarative-mode guard has a
// runtime to read. Suites in this package reset the runtime, so it is re-initialized here.
func (suite *DefinitionServiceTestSuite) SetupTest() {
	config.ResetServerRuntime()
	suite.Require().NoError(config.InitializeServerRuntime("", &config.Config{
		OpenID4VP: config.OpenID4VPConfig{Store: string(serverconst.StoreModeMutable)},
	}))
}

// newStatefulDefinitionStore returns a definitionStoreInterface mock backed by an
// in-memory map, so service tests exercise real create/read/update round-trips.
func newStatefulDefinitionStore(t *testing.T) *definitionStoreInterfaceMock {
	t.Helper()
	m := newDefinitionStoreInterfaceMock(t)
	byID := map[string]PresentationDefinitionDTO{}
	m.EXPECT().CreatePresentationDefinition(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, dto PresentationDefinitionDTO) error {
			byID[dto.ID] = dto
			return nil
		}).Maybe()
	m.EXPECT().GetPresentationDefinitionByID(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, id string) (*PresentationDefinitionDTO, error) {
			dto, ok := byID[id]
			if !ok {
				return nil, ErrNotFound
			}
			return &dto, nil
		}).Maybe()
	m.EXPECT().GetPresentationDefinitionByHandle(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, handle string) (*PresentationDefinitionDTO, error) {
			for _, dto := range byID {
				if dto.Handle == handle {
					d := dto
					return &d, nil
				}
			}
			return nil, ErrNotFound
		}).Maybe()
	m.EXPECT().ListPresentationDefinitions(mock.Anything).RunAndReturn(
		func(_ context.Context) ([]PresentationDefinitionDTO, error) {
			out := make([]PresentationDefinitionDTO, 0, len(byID))
			for _, dto := range byID {
				out = append(out, dto)
			}
			return out, nil
		}).Maybe()
	m.EXPECT().ListPresentationDefinitionSummaries(mock.Anything).RunAndReturn(
		func(_ context.Context) ([]PresentationDefinitionList, error) {
			out := make([]PresentationDefinitionList, 0, len(byID))
			for _, dto := range byID {
				out = append(out, toSummary(dto))
			}
			return out, nil
		}).Maybe()
	m.EXPECT().ListPresentationDefinitionSummariesOutsideProjects(mock.Anything).RunAndReturn(
		func(_ context.Context) ([]PresentationDefinitionList, error) {
			out := make([]PresentationDefinitionList, 0, len(byID))
			for _, dto := range byID {
				if dto.ProjectID == "" {
					out = append(out, toSummary(dto))
				}
			}
			return out, nil
		}).Maybe()
	m.EXPECT().ListPresentationDefinitionSummariesByOUID(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, ouID string) ([]PresentationDefinitionList, error) {
			out := make([]PresentationDefinitionList, 0, len(byID))
			for _, dto := range byID {
				if dto.OUID == ouID {
					out = append(out, toSummary(dto))
				}
			}
			return out, nil
		}).Maybe()
	m.EXPECT().ListPresentationDefinitionSummariesByProject(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, projectID string) ([]PresentationDefinitionList, error) {
			out := make([]PresentationDefinitionList, 0, len(byID))
			for _, dto := range byID {
				if dto.ProjectID == projectID {
					out = append(out, toSummary(dto))
				}
			}
			return out, nil
		}).Maybe()
	m.EXPECT().ListPresentationDefinitionSummariesByTrustedIssuer(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, issuerID string) ([]PresentationDefinitionList, error) {
			out := make([]PresentationDefinitionList, 0, len(byID))
			for _, dto := range byID {
				if slices.Contains(dto.TrustedIssuers, issuerID) {
					out = append(out, toSummary(dto))
				}
			}
			return out, nil
		}).Maybe()
	m.EXPECT().CountPresentationDefinitionsByProject(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, projectID string) (int, error) {
			count := 0
			for _, dto := range byID {
				if dto.ProjectID == projectID {
					count++
				}
			}
			return count, nil
		}).Maybe()
	m.EXPECT().UpdatePresentationDefinition(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, dto PresentationDefinitionDTO) error {
			byID[dto.ID] = dto
			return nil
		}).Maybe()
	m.EXPECT().DeletePresentationDefinition(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, id string) error {
			delete(byID, id)
			return nil
		}).Maybe()
	m.EXPECT().IsPresentationDefinitionDeclarative(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, _ string) (bool, error) {
			return false, nil
		}).Maybe()
	return m
}

func newTestDefinitionService(t *testing.T) (*definitionService, *definitionStoreInterfaceMock) {
	store := newStatefulDefinitionStore(t)
	svc := newServiceForTest(t, store, nil, allowAllAuthz(t), nil, false)
	return svc, store
}

// newOUServiceMock returns an OrganizationUnitServiceInterface mock backed by the
// given maps, so tests can validate/resolve OUs without a real OU service.
func newOUServiceMock(
	t *testing.T, exists map[string]bool, byPath, handles map[string]string,
) *oumock.OrganizationUnitServiceInterfaceMock {
	t.Helper()
	m := oumock.NewOrganizationUnitServiceInterfaceMock(t)
	m.EXPECT().IsOrganizationUnitExists(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, id string) (bool, *tidcommon.ServiceError) {
			return exists[id], nil
		}).Maybe()
	m.EXPECT().GetOrganizationUnitByPath(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, handlePath string) (ou.OrganizationUnit, *tidcommon.ServiceError) {
			id, ok := byPath[handlePath]
			if !ok {
				return ou.OrganizationUnit{}, &tidcommon.InternalServerError
			}
			return ou.OrganizationUnit{ID: id}, nil
		}).Maybe()
	m.EXPECT().GetOrganizationUnitHandlesByIDs(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, ids []string) (map[string]string, *tidcommon.ServiceError) {
			out := make(map[string]string, len(ids))
			for _, id := range ids {
				if h, ok := handles[id]; ok {
					out[id] = h
				}
			}
			return out, nil
		}).Maybe()
	return m
}

// newErroringDefinitionStore returns a store mock whose methods all return the
// given error (or ErrNotFound), so service error paths can be exercised.
func newErroringDefinitionStore(t *testing.T, err error) *definitionStoreInterfaceMock {
	t.Helper()
	m := newDefinitionStoreInterfaceMock(t)
	m.EXPECT().CreatePresentationDefinition(mock.Anything, mock.Anything).Return(err).Maybe()
	m.EXPECT().GetPresentationDefinitionByID(mock.Anything, mock.Anything).Return(nil, err).Maybe()
	m.EXPECT().GetPresentationDefinitionByHandle(mock.Anything, mock.Anything).Return(nil, err).Maybe()
	m.EXPECT().ListPresentationDefinitions(mock.Anything).Return(nil, err).Maybe()
	m.EXPECT().ListPresentationDefinitionSummariesByProject(mock.Anything, mock.Anything).Return(nil, err).Maybe()
	m.EXPECT().CountPresentationDefinitionsByProject(mock.Anything, mock.Anything).Return(0, err).Maybe()
	m.EXPECT().ListPresentationDefinitionSummariesByTrustedIssuer(mock.Anything, mock.Anything).
		Return(nil, err).Maybe()
	m.EXPECT().ListPresentationDefinitionSummaries(mock.Anything).Return(nil, err).Maybe()
	m.EXPECT().ListPresentationDefinitionSummariesOutsideProjects(mock.Anything).Return(nil, err).Maybe()
	m.EXPECT().ListPresentationDefinitionSummariesByOUID(mock.Anything, mock.Anything).Return(nil, err).Maybe()
	m.EXPECT().UpdatePresentationDefinition(mock.Anything, mock.Anything).Return(err).Maybe()
	m.EXPECT().DeletePresentationDefinition(mock.Anything, mock.Anything).Return(err).Maybe()
	m.EXPECT().IsPresentationDefinitionDeclarative(mock.Anything, mock.Anything).Return(false, err).Maybe()
	return m
}

// newFailingOUServiceMock returns an OU service mock whose methods all fail,
// so service OU-resolution error paths can be exercised.
func newFailingOUServiceMock(t *testing.T) *oumock.OrganizationUnitServiceInterfaceMock {
	t.Helper()
	m := oumock.NewOrganizationUnitServiceInterfaceMock(t)
	m.EXPECT().IsOrganizationUnitExists(mock.Anything, mock.Anything).
		Return(false, &tidcommon.InternalServerError).Maybe()
	m.EXPECT().GetOrganizationUnitByPath(mock.Anything, mock.Anything).
		Return(ou.OrganizationUnit{}, &tidcommon.InternalServerError).Maybe()
	m.EXPECT().GetOrganizationUnitHandlesByIDs(mock.Anything, mock.Anything).
		Return(nil, &tidcommon.InternalServerError).Maybe()
	return m
}

// testIssuers is the one trusted issuer every definition needs, for tests that are not about issuer trust.
var testIssuers = []string{"issuer-1"}

// newTestIssuer builds a credential issuer connection owned by an organization unit.
func newTestIssuer(id, ouID, subjectClaim string) *providers.IDPDTO {
	return newTestIssuerFor(id, ouID, subjectClaim, "https://"+id+".example.com")
}

// newTestIssuerFor returns a credential issuer connection for the given credential issuer.
func newTestIssuerFor(id, ouID, subjectClaim, credentialIssuer string) *providers.IDPDTO {
	prop, _ := cmodels.NewProperty(idp.PropSubjectClaim, subjectClaim, false)
	issuerProp, _ := cmodels.NewProperty(idp.PropCredentialIssuer, credentialIssuer, false)
	return &providers.IDPDTO{
		ID: id, Name: id, OUID: ouID, Type: providers.IDPTypeVCIssuer,
		Properties: []cmodels.Property{*prop, *issuerProp},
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

// newIssuerService builds a service whose identity provider serves the given connections.
func newIssuerService(
	t *testing.T, idps idp.IDPServiceInterface, sharingSvc sharing.SharingServiceInterface,
) *definitionService {
	return newPresentationDefinitionService(newStatefulDefinitionStore(t), nil,
		allowAllAuthz(t), idps, sharingSvc, nil, false)
}

func withOU(dto *PresentationDefinitionDTO) *PresentationDefinitionDTO {
	dto.OUID = "ou-1"
	return dto
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceRequiresAndValidatesOUID() {
	resolver := newOUServiceMock(suite.T(),
		map[string]bool{"ou-1": true},
		map[string]string{"default": "ou-1"},
		map[string]string{"ou-1": "default"})
	svc := newServiceForTest(
		suite.T(), newStatefulDefinitionStore(suite.T()), resolver, allowAllAuthz(suite.T()), nil, false)
	ctx := context.Background()

	_, err := svc.CreatePresentationDefinition(ctx, &PresentationDefinitionDTO{
		Handle: "eudi-pid", VCT: "urn:eudi:pid:de:1",
		TrustedIssuers: testIssuers,
	})
	suite.Require().NotNil(err)
	suite.Equal(ErrorDefinitionInvalidOU.Code, err.Code)

	created, err := svc.CreatePresentationDefinition(ctx, &PresentationDefinitionDTO{
		Handle: "eudi-pid", VCT: "urn:eudi:pid:de:1", OUID: "ou-1",
		TrustedIssuers: testIssuers,
	})
	suite.Require().Nil(err)
	suite.Equal("ou-1", created.OUID)

	got, err := svc.GetPresentationDefinition(ctx, created.ID)
	suite.Require().Nil(err)
	suite.Equal("ou-1", got.OUID)
	suite.Equal("default", got.OUHandle)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceCreatePersists() {
	svc, store := newTestDefinitionService(suite.T())
	ctx := context.Background()

	created, svcErr := svc.CreatePresentationDefinition(ctx, &PresentationDefinitionDTO{
		Handle:          "eudi-pid",
		Name:            "EUDI PID",
		VCT:             "urn:eudi:pid:de:1",
		MandatoryClaims: []string{"given_name", "family_name"},
		OptionalClaims:  []string{"birthdate"},
		TrustedIssuers:  testIssuers,
	})
	suite.Require().Nil(svcErr)
	suite.Require().NotEmpty(created.ID)
	suite.Equal(DefaultCredentialFormat, created.Format)

	// The verifier engine resolves definitions from the same store on demand.
	stored, err := store.GetPresentationDefinitionByHandle(ctx, "eudi-pid")
	suite.Require().NoError(err)
	suite.Equal(created.ID, stored.ID)
	suite.Equal("urn:eudi:pid:de:1", stored.VCT)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceCreateValidationAndConflict() {
	svc, _ := newTestDefinitionService(suite.T())
	ctx := context.Background()

	_, svcErr := svc.CreatePresentationDefinition(ctx, &PresentationDefinitionDTO{
		Handle: "", VCT: "x", TrustedIssuers: testIssuers,
	})
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorDefinitionInvalidRequest.Code, svcErr.Code)

	_, svcErr = svc.CreatePresentationDefinition(ctx, &PresentationDefinitionDTO{
		Handle: "h", VCT: "", TrustedIssuers: testIssuers,
	})
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorDefinitionInvalidRequest.Code, svcErr.Code)

	_, svcErr = svc.CreatePresentationDefinition(ctx, &PresentationDefinitionDTO{
		Handle: "dup", VCT: "v", TrustedIssuers: testIssuers,
	})
	suite.Require().Nil(svcErr)
	_, svcErr = svc.CreatePresentationDefinition(ctx, &PresentationDefinitionDTO{
		Handle: "dup", VCT: "v2", TrustedIssuers: testIssuers,
	})
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorDefinitionAlreadyExists.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceRejectsUnsupportedFormat() {
	svc, _ := newTestDefinitionService(suite.T())
	ctx := context.Background()

	// An empty format defaults to the supported SD-JWT VC format.
	created, svcErr := svc.CreatePresentationDefinition(ctx, &PresentationDefinitionDTO{
		Handle: "default-fmt", VCT: "v",
		TrustedIssuers: testIssuers,
	})
	suite.Require().Nil(svcErr)
	suite.Equal(DefaultCredentialFormat, created.Format)

	// An unsupported format is rejected.
	_, svcErr = svc.CreatePresentationDefinition(ctx, &PresentationDefinitionDTO{
		Handle: "mdoc", VCT: "v", Format: "mso_mdoc",
		TrustedIssuers: testIssuers,
	})
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorDefinitionUnsupportedFormat.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceUpdateRehandles() {
	svc, store := newTestDefinitionService(suite.T())
	ctx := context.Background()

	created, svcErr := svc.CreatePresentationDefinition(ctx, &PresentationDefinitionDTO{
		Handle: "old", VCT: "v", TrustedIssuers: testIssuers,
	})
	suite.Require().Nil(svcErr)
	_, err := store.GetPresentationDefinitionByHandle(ctx, "old")
	suite.Require().NoError(err)

	_, svcErr = svc.UpdatePresentationDefinition(ctx, created.ID, &PresentationDefinitionDTO{
		Handle: "new", VCT: "v2", TrustedIssuers: testIssuers,
	})
	suite.Require().Nil(svcErr)

	_, err = store.GetPresentationDefinitionByHandle(ctx, "old")
	suite.ErrorIs(err, ErrNotFound, "old handle should no longer resolve")
	stored, err := store.GetPresentationDefinitionByHandle(ctx, "new")
	suite.Require().NoError(err)
	suite.Equal("v2", stored.VCT)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceGetByHandle() {
	svc, _ := newTestDefinitionService(suite.T())
	ctx := context.Background()

	created, svcErr := svc.CreatePresentationDefinition(ctx, &PresentationDefinitionDTO{
		Handle: "eudi-pid", VCT: "v", TrustedIssuers: testIssuers,
	})
	suite.Require().Nil(svcErr)

	got, svcErr := svc.GetPresentationDefinitionByHandle(ctx, "eudi-pid")
	suite.Require().Nil(svcErr)
	suite.Equal(created.ID, got.ID)

	_, svcErr = svc.GetPresentationDefinitionByHandle(ctx, "missing")
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorDefinitionNotFound.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceListSummaries() {
	resolver := newOUServiceMock(suite.T(),
		map[string]bool{"ou-1": true},
		map[string]string{"default": "ou-1"},
		map[string]string{"ou-1": "default"})
	svc := newServiceForTest(
		suite.T(), newStatefulDefinitionStore(suite.T()), resolver, allowAllAuthz(suite.T()), nil, false)
	ctx := context.Background()

	_, svcErr := svc.CreatePresentationDefinition(ctx, &PresentationDefinitionDTO{
		Handle: "eudi-pid", VCT: "v", OUID: "ou-1",
		TrustedIssuers: testIssuers,
	})
	suite.Require().Nil(svcErr)

	summaries, svcErr := svc.ListOrganizationPresentationDefinitionSummaries(ctx, true)
	suite.Require().Nil(svcErr)
	suite.Require().Len(summaries, 1)
	suite.Equal("eudi-pid", summaries[0].Handle)
	// populateSummaryOUHandles resolved the OU handle for display.
	suite.Equal("default", summaries[0].OUHandle)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceListSummariesNoOUService() {
	svc, _ := newTestDefinitionService(suite.T())
	ctx := context.Background()

	_, svcErr := svc.CreatePresentationDefinition(ctx, &PresentationDefinitionDTO{
		Handle: "h", VCT: "v", TrustedIssuers: testIssuers,
	})
	suite.Require().Nil(svcErr)

	summaries, svcErr := svc.ListOrganizationPresentationDefinitionSummaries(ctx, true)
	suite.Require().Nil(svcErr)
	suite.Len(summaries, 1)
	suite.Empty(summaries[0].OUHandle)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceGetUpdateDeleteNotFound() {
	svc, store := newTestDefinitionService(suite.T())
	ctx := context.Background()

	_, svcErr := svc.GetPresentationDefinition(ctx, "missing")
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorDefinitionNotFound.Code, svcErr.Code)

	_, svcErr = svc.UpdatePresentationDefinition(ctx, "missing", &PresentationDefinitionDTO{
		Handle: "h", VCT: "v", TrustedIssuers: testIssuers,
	})
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorDefinitionNotFound.Code, svcErr.Code)

	// Delete of a missing definition is idempotent.
	suite.Require().Nil(svc.DeletePresentationDefinition(ctx, "missing"))

	created, _ := svc.CreatePresentationDefinition(ctx, &PresentationDefinitionDTO{
		Handle: "todelete", VCT: "v", TrustedIssuers: testIssuers,
	})
	suite.Require().Nil(svc.DeletePresentationDefinition(ctx, created.ID))
	_, err := store.GetPresentationDefinitionByHandle(ctx, "todelete")
	suite.ErrorIs(err, ErrNotFound)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceRejectsMissingOUID() {
	resolver := newFailingOUServiceMock(suite.T())
	svc := newServiceForTest(
		suite.T(), newStatefulDefinitionStore(suite.T()), resolver, allowAllAuthz(suite.T()), nil, false)
	ctx := context.Background()

	_, svcErr := svc.CreatePresentationDefinition(ctx, &PresentationDefinitionDTO{
		Handle: "h", VCT: "v",
		TrustedIssuers: testIssuers,
	})
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorDefinitionInvalidOU.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceResolveOUExistsCheckFails() {
	resolver := newFailingOUServiceMock(suite.T())
	svc := newServiceForTest(
		suite.T(), newStatefulDefinitionStore(suite.T()), resolver, allowAllAuthz(suite.T()), nil, false)
	ctx := context.Background()

	// OUID is supplied directly, so existence verification runs and returns an error.
	_, svcErr := svc.CreatePresentationDefinition(ctx, &PresentationDefinitionDTO{
		Handle: "h", VCT: "v", OUID: "ou-x",
		TrustedIssuers: testIssuers,
	})
	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceResolveOUNotExists() {
	resolver := newOUServiceMock(suite.T(),
		map[string]bool{"ou-1": false}, nil, nil)
	svc := newServiceForTest(
		suite.T(), newStatefulDefinitionStore(suite.T()), resolver, allowAllAuthz(suite.T()), nil, false)
	ctx := context.Background()

	_, svcErr := svc.CreatePresentationDefinition(ctx, &PresentationDefinitionDTO{
		Handle: "h", VCT: "v", OUID: "ou-1",
		TrustedIssuers: testIssuers,
	})
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorDefinitionInvalidOU.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceCreateKeepsSuppliedID() {
	svc, _ := newTestDefinitionService(suite.T())
	created, svcErr := svc.CreatePresentationDefinition(context.Background(),
		&PresentationDefinitionDTO{ID: "imported-id", Handle: "h", VCT: "v", TrustedIssuers: testIssuers})
	suite.Require().Nil(svcErr)
	suite.Equal("imported-id", created.ID)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceCreateRejectsTakenID() {
	svc, _ := newTestDefinitionService(suite.T())
	created, svcErr := svc.CreatePresentationDefinition(context.Background(),
		&PresentationDefinitionDTO{Handle: "first", VCT: "v", TrustedIssuers: testIssuers})
	suite.Require().Nil(svcErr)

	_, svcErr = svc.CreatePresentationDefinition(context.Background(),
		&PresentationDefinitionDTO{ID: created.ID, Handle: "second", VCT: "v", TrustedIssuers: testIssuers})
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorDefinitionIDConflict.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceCreateIDLookupError() {
	store := newDefinitionStoreInterfaceMock(suite.T())
	store.EXPECT().GetPresentationDefinitionByHandle(mock.Anything, mock.Anything).Return(nil, ErrNotFound)
	store.EXPECT().GetPresentationDefinitionByID(mock.Anything, "imported-id").Return(nil, errors.New("db boom"))
	svc := newServiceForTest(suite.T(), store, nil, allowAllAuthz(suite.T()), nil, false)

	_, svcErr := svc.CreatePresentationDefinition(context.Background(),
		&PresentationDefinitionDTO{ID: "imported-id", Handle: "h", VCT: "v", TrustedIssuers: testIssuers})
	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceCreateHandleLookupError() {
	svc := newServiceForTest(suite.T(),
		newErroringDefinitionStore(suite.T(), errors.New("db boom")), nil, allowAllAuthz(suite.T()), nil, false)
	ctx := context.Background()

	_, svcErr := svc.CreatePresentationDefinition(ctx, &PresentationDefinitionDTO{
		Handle: "h", VCT: "v", TrustedIssuers: testIssuers,
	})
	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceCreatePersistError() {
	store := newDefinitionStoreInterfaceMock(suite.T())
	store.EXPECT().GetPresentationDefinitionByHandle(mock.Anything, mock.Anything).Return(nil, ErrNotFound)
	store.EXPECT().CreatePresentationDefinition(mock.Anything, mock.Anything).Return(errors.New("insert failed"))
	svc := newServiceForTest(suite.T(), store, nil, allowAllAuthz(suite.T()), nil, false)
	ctx := context.Background()

	_, svcErr := svc.CreatePresentationDefinition(ctx, &PresentationDefinitionDTO{
		Handle: "h", VCT: "v", TrustedIssuers: testIssuers,
	})
	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceCreateUUIDError() {
	store := newDefinitionStoreInterfaceMock(suite.T())
	store.EXPECT().GetPresentationDefinitionByHandle(mock.Anything, mock.Anything).Return(nil, ErrNotFound)
	svc := newServiceForTest(suite.T(), store, nil, allowAllAuthz(suite.T()), nil, false)
	svc.uuid = func() (string, error) { return "", errors.New("uuid failed") }
	ctx := context.Background()

	_, svcErr := svc.CreatePresentationDefinition(ctx, &PresentationDefinitionDTO{
		Handle: "h", VCT: "v", TrustedIssuers: testIssuers,
	})
	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceGetInvalidRequest() {
	svc, _ := newTestDefinitionService(suite.T())
	_, svcErr := svc.GetPresentationDefinition(context.Background(), "  ")
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorDefinitionInvalidRequest.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceGetStoreError() {
	svc := newServiceForTest(suite.T(),
		newErroringDefinitionStore(suite.T(), errors.New("db boom")), nil, allowAllAuthz(suite.T()), nil, false)
	_, svcErr := svc.GetPresentationDefinition(context.Background(), "id-1")
	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceGetByHandleStoreError() {
	svc := newServiceForTest(suite.T(),
		newErroringDefinitionStore(suite.T(), errors.New("db boom")), nil, allowAllAuthz(suite.T()), nil, false)
	_, svcErr := svc.GetPresentationDefinitionByHandle(context.Background(), "h")
	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceListStoreError() {
	svc := newServiceForTest(suite.T(),
		newErroringDefinitionStore(suite.T(), errors.New("db boom")), nil, allowAllAuthz(suite.T()), nil, false)
	_, svcErr := svc.ListPresentationDefinitions(context.Background())
	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceListResultLimitExceeded() {
	svc := newServiceForTest(suite.T(),
		newErroringDefinitionStore(suite.T(), ErrResultLimitExceededInCompositeMode), nil,
		allowAllAuthz(suite.T()), nil, false)
	_, svcErr := svc.ListPresentationDefinitions(context.Background())
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorDefinitionResultLimitExceeded.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceListSummariesStoreError() {
	svc := newServiceForTest(suite.T(),
		newErroringDefinitionStore(suite.T(), errors.New("db boom")), nil, allowAllAuthz(suite.T()), nil, false)
	_, svcErr := svc.ListOrganizationPresentationDefinitionSummaries(context.Background(), true)
	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceListSummariesResultLimitExceeded() {
	svc := newServiceForTest(suite.T(),
		newErroringDefinitionStore(suite.T(), ErrResultLimitExceededInCompositeMode), nil,
		allowAllAuthz(suite.T()), nil, false)
	_, svcErr := svc.ListOrganizationPresentationDefinitionSummaries(context.Background(), true)
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorDefinitionResultLimitExceeded.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceListPopulatesOUHandles() {
	resolver := newOUServiceMock(suite.T(),
		map[string]bool{"ou-1": true},
		map[string]string{"default": "ou-1"},
		map[string]string{"ou-1": "default"})
	svc := newServiceForTest(
		suite.T(), newStatefulDefinitionStore(suite.T()), resolver, allowAllAuthz(suite.T()), nil, false)
	ctx := context.Background()

	_, svcErr := svc.CreatePresentationDefinition(ctx, &PresentationDefinitionDTO{
		Handle: "h", VCT: "v", OUID: "ou-1",
		TrustedIssuers: testIssuers,
	})
	suite.Require().Nil(svcErr)

	defs, svcErr := svc.ListPresentationDefinitions(ctx)
	suite.Require().Nil(svcErr)
	suite.Require().Len(defs, 1)
	suite.Equal("default", defs[0].OUHandle)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceListSummariesPopulateResolveFails() {
	resolver := newFailingOUServiceMock(suite.T())
	store := newStatefulDefinitionStore(suite.T())
	suite.Require().NoError(store.CreatePresentationDefinition(context.Background(), PresentationDefinitionDTO{
		ID: "id-1", Handle: "h", VCT: "v", OUID: "ou-1", Format: DefaultCredentialFormat,
	}))
	svc := newServiceForTest(suite.T(), store, resolver, allowAllAuthz(suite.T()), nil, false)
	ctx := context.Background()

	// Handle resolution fails, but the summaries still return with unresolved handles.
	summaries, svcErr := svc.ListOrganizationPresentationDefinitionSummaries(ctx, true)
	suite.Require().Nil(svcErr)
	suite.Require().Len(summaries, 1)
	suite.Empty(summaries[0].OUHandle)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServicePopulateOUHandleResolveFails() {
	resolver := newFailingOUServiceMock(suite.T())
	store := newStatefulDefinitionStore(suite.T())
	suite.Require().NoError(store.CreatePresentationDefinition(context.Background(), PresentationDefinitionDTO{
		ID: "id-1", Handle: "h", VCT: "v", OUID: "ou-1", Format: DefaultCredentialFormat,
	}))
	svc := newServiceForTest(suite.T(), store, resolver, allowAllAuthz(suite.T()), nil, false)
	ctx := context.Background()

	// Handle resolution fails, but the get still succeeds with an unresolved handle.
	got, svcErr := svc.GetPresentationDefinition(ctx, "id-1")
	suite.Require().Nil(svcErr)
	suite.Empty(got.OUHandle)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceUpdateInvalidRequest() {
	svc, _ := newTestDefinitionService(suite.T())
	_, svcErr := svc.UpdatePresentationDefinition(context.Background(), "  ",
		&PresentationDefinitionDTO{Handle: "h", VCT: "v", TrustedIssuers: testIssuers})
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorDefinitionInvalidRequest.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceUpdateValidationFails() {
	svc, _ := newTestDefinitionService(suite.T())
	created, svcErr := svc.CreatePresentationDefinition(context.Background(),
		&PresentationDefinitionDTO{Handle: "h", VCT: "v", TrustedIssuers: testIssuers})
	suite.Require().Nil(svcErr)
	_, svcErr = svc.UpdatePresentationDefinition(context.Background(), created.ID,
		&PresentationDefinitionDTO{Handle: "", VCT: "v", TrustedIssuers: testIssuers})
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorDefinitionInvalidRequest.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceUpdateLoadStoreError() {
	svc := newServiceForTest(suite.T(),
		newErroringDefinitionStore(suite.T(), errors.New("db boom")), nil, allowAllAuthz(suite.T()), nil, false)
	_, svcErr := svc.UpdatePresentationDefinition(context.Background(), "id-1",
		&PresentationDefinitionDTO{Handle: "h", VCT: "v", TrustedIssuers: testIssuers})
	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceUpdateHandleClashLookupError() {
	store := newDefinitionStoreInterfaceMock(suite.T())
	store.EXPECT().GetPresentationDefinitionByID(mock.Anything, mock.Anything).Return(
		&PresentationDefinitionDTO{ID: "id-1", Handle: "old", VCT: "v"}, nil)
	store.EXPECT().GetPresentationDefinitionByHandle(mock.Anything, mock.Anything).Return(
		nil, errors.New("db boom"))
	svc := newServiceForTest(suite.T(), store, nil, allowAllAuthz(suite.T()), nil, false)

	_, svcErr := svc.UpdatePresentationDefinition(context.Background(), "id-1",
		&PresentationDefinitionDTO{Handle: "new", VCT: "v", TrustedIssuers: testIssuers})
	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceUpdateHandleClashConflict() {
	store := newDefinitionStoreInterfaceMock(suite.T())
	store.EXPECT().GetPresentationDefinitionByID(mock.Anything, mock.Anything).Return(
		&PresentationDefinitionDTO{ID: "id-1", Handle: "old", VCT: "v"}, nil)
	store.EXPECT().GetPresentationDefinitionByHandle(mock.Anything, mock.Anything).Return(
		&PresentationDefinitionDTO{ID: "id-2", Handle: "new", VCT: "v"}, nil)
	svc := newServiceForTest(suite.T(), store, nil, allowAllAuthz(suite.T()), nil, false)

	_, svcErr := svc.UpdatePresentationDefinition(context.Background(), "id-1",
		&PresentationDefinitionDTO{Handle: "new", VCT: "v", TrustedIssuers: testIssuers})
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorDefinitionAlreadyExists.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceUpdateImmutable() {
	store := newDefinitionStoreInterfaceMock(suite.T())
	store.EXPECT().GetPresentationDefinitionByID(mock.Anything, mock.Anything).Return(
		&PresentationDefinitionDTO{ID: "id-1", Handle: "h", VCT: "v"}, nil)
	store.EXPECT().UpdatePresentationDefinition(mock.Anything, mock.Anything).Return(ErrDefinitionIsImmutable)
	svc := newServiceForTest(suite.T(), store, nil, allowAllAuthz(suite.T()), nil, false)

	_, svcErr := svc.UpdatePresentationDefinition(context.Background(), "id-1",
		&PresentationDefinitionDTO{Handle: "h", VCT: "v", TrustedIssuers: testIssuers})
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorDefinitionImmutable.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceUpdatePersistError() {
	store := newDefinitionStoreInterfaceMock(suite.T())
	store.EXPECT().GetPresentationDefinitionByID(mock.Anything, mock.Anything).Return(
		&PresentationDefinitionDTO{ID: "id-1", Handle: "h", VCT: "v"}, nil)
	store.EXPECT().UpdatePresentationDefinition(mock.Anything, mock.Anything).Return(errors.New("update failed"))
	svc := newServiceForTest(suite.T(), store, nil, allowAllAuthz(suite.T()), nil, false)

	_, svcErr := svc.UpdatePresentationDefinition(context.Background(), "id-1",
		&PresentationDefinitionDTO{Handle: "h", VCT: "v", TrustedIssuers: testIssuers})
	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceDeleteInvalidRequest() {
	svc, _ := newTestDefinitionService(suite.T())
	svcErr := svc.DeletePresentationDefinition(context.Background(), "  ")
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorDefinitionInvalidRequest.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceDeleteLoadStoreError() {
	svc := newServiceForTest(suite.T(),
		newErroringDefinitionStore(suite.T(), errors.New("db boom")), nil, allowAllAuthz(suite.T()), nil, false)
	svcErr := svc.DeletePresentationDefinition(context.Background(), "id-1")
	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceDeleteImmutable() {
	store := newDefinitionStoreInterfaceMock(suite.T())
	store.EXPECT().GetPresentationDefinitionByID(mock.Anything, mock.Anything).Return(
		&PresentationDefinitionDTO{ID: "id-1", Handle: "h", VCT: "v"}, nil)
	store.EXPECT().DeletePresentationDefinition(mock.Anything, mock.Anything).Return(ErrDefinitionIsImmutable)
	svc := newServiceForTest(suite.T(), store, nil, allowAllAuthz(suite.T()), nil, false)

	svcErr := svc.DeletePresentationDefinition(context.Background(), "id-1")
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorDefinitionImmutable.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceDeletePersistError() {
	store := newDefinitionStoreInterfaceMock(suite.T())
	store.EXPECT().GetPresentationDefinitionByID(mock.Anything, mock.Anything).Return(
		&PresentationDefinitionDTO{ID: "id-1", Handle: "h", VCT: "v"}, nil)
	store.EXPECT().DeletePresentationDefinition(mock.Anything, mock.Anything).Return(errors.New("delete failed"))
	svc := newServiceForTest(suite.T(), store, nil, allowAllAuthz(suite.T()), nil, false)

	svcErr := svc.DeletePresentationDefinition(context.Background(), "id-1")
	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceIsDeclarativeStoreError() {
	svc := newServiceForTest(suite.T(),
		newErroringDefinitionStore(suite.T(), errors.New("db boom")), nil, allowAllAuthz(suite.T()), nil, false)
	_, svcErr := svc.IsPresentationDefinitionDeclarative(context.Background(), "id-1")
	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceIsDeclarativeSuccess() {
	store := newStatefulDefinitionStore(suite.T())
	svc := newServiceForTest(suite.T(), store, nil, allowAllAuthz(suite.T()), nil, false)
	isDeclarative, svcErr := svc.IsPresentationDefinitionDeclarative(context.Background(), "id-1")
	suite.Require().Nil(svcErr)
	suite.False(isDeclarative)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceRejectsDuplicateClaims() {
	ctx := context.Background()

	// The same name twice within one list.
	svc, _ := newTestDefinitionService(suite.T())
	_, svcErr := svc.CreatePresentationDefinition(ctx, &PresentationDefinitionDTO{
		Handle: "dup-mandatory", VCT: "v",
		MandatoryClaims: []string{"tier", "tier"},
		TrustedIssuers:  testIssuers,
	})
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorDefinitionDuplicateClaim.Code, svcErr.Code)
	suite.Equal("tier", svcErr.ErrorDescription.Params["claim"])

	// The same name as both mandatory and optional.
	svc, _ = newTestDefinitionService(suite.T())
	_, svcErr = svc.CreatePresentationDefinition(ctx, &PresentationDefinitionDTO{
		Handle: "dup-across", VCT: "v",
		MandatoryClaims: []string{"tier"},
		OptionalClaims:  []string{"full_name", "tier"},
		TrustedIssuers:  testIssuers,
	})
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorDefinitionDuplicateClaim.Code, svcErr.Code)
	suite.Equal("tier", svcErr.ErrorDescription.Params["claim"])
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceRejectsEmptyClaimName() {
	svc, _ := newTestDefinitionService(suite.T())

	_, svcErr := svc.CreatePresentationDefinition(context.Background(), &PresentationDefinitionDTO{
		Handle: "blank-claim", VCT: "v",
		OptionalClaims: []string{"  "},
		TrustedIssuers: testIssuers,
	})
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorDefinitionEmptyClaimName.Code, svcErr.Code)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceAcceptsDistinctClaims() {
	svc, _ := newTestDefinitionService(suite.T())

	created, svcErr := svc.CreatePresentationDefinition(context.Background(), &PresentationDefinitionDTO{
		Handle: "distinct-claims", VCT: "v",
		MandatoryClaims: []string{"tier"},
		OptionalClaims:  []string{"full_name"},
		TrustedIssuers:  testIssuers,
	})
	suite.Require().Nil(svcErr)
	suite.Equal([]string{"tier"}, created.MandatoryClaims)
	suite.Equal([]string{"full_name"}, created.OptionalClaims)
}

func (suite *DefinitionServiceTestSuite) TestDefinitionServiceRejectsInvalidRequestedClaims() {
	ctx := context.Background()

	svc, _ := newTestDefinitionService(suite.T())
	_, svcErr := svc.CreatePresentationDefinition(ctx, &PresentationDefinitionDTO{
		Handle: "dup-requested", VCT: "v",
		RequestedClaims: []string{"tier", "tier"},
		TrustedIssuers:  testIssuers,
	})
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorDefinitionDuplicateClaim.Code, svcErr.Code)
	suite.Equal("tier", svcErr.ErrorDescription.Params["claim"])

	svc, _ = newTestDefinitionService(suite.T())
	_, svcErr = svc.CreatePresentationDefinition(ctx, &PresentationDefinitionDTO{
		Handle: "blank-requested", VCT: "v",
		RequestedClaims: []string{"  "},
		TrustedIssuers:  testIssuers,
	})
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorDefinitionEmptyClaimName.Code, svcErr.Code)
}

// The requested list is the full set the mandatory and optional lists partition, so repeating
// their names in it is valid and must not be read as a duplicate.
func (suite *DefinitionServiceTestSuite) TestDefinitionServiceAcceptsRequestedClaimsSupersetting() {
	svc, _ := newTestDefinitionService(suite.T())

	created, svcErr := svc.CreatePresentationDefinition(context.Background(), &PresentationDefinitionDTO{
		Handle: "requested-superset", VCT: "v",
		RequestedClaims: []string{"tier", "full_name"},
		MandatoryClaims: []string{"tier"},
		OptionalClaims:  []string{"full_name"},
		TrustedIssuers:  testIssuers,
	})
	suite.Require().Nil(svcErr)
	suite.Equal([]string{"tier", "full_name"}, created.RequestedClaims)
}

func (suite *DefinitionServiceTestSuite) TestListSummariesByOUID() {
	resolver := newOUServiceMock(suite.T(),
		map[string]bool{"ou-1": true, "ou-2": true},
		map[string]string{},
		map[string]string{"ou-1": "default"})
	svc := newServiceForTest(
		suite.T(), newStatefulDefinitionStore(suite.T()), resolver, allowAllAuthz(suite.T()), nil, false)
	ctx := context.Background()
	first := &PresentationDefinitionDTO{Handle: "first", VCT: "v1", OUID: "ou-1", TrustedIssuers: testIssuers}
	_, svcErr := svc.CreatePresentationDefinition(ctx, first)
	suite.Require().Nil(svcErr)
	second := &PresentationDefinitionDTO{
		Handle: "second", VCT: "v2", OUID: "ou-2", TrustedIssuers: testIssuers,
	}
	_, svcErr = svc.CreatePresentationDefinition(ctx, second)
	suite.Require().Nil(svcErr)

	summaries, svcErr := svc.ListPresentationDefinitionSummariesByOUID(ctx, "ou-1")
	suite.Require().Nil(svcErr)
	suite.Require().Len(summaries, 1)
	suite.Equal(first.Handle, summaries[0].Handle)
	suite.Equal("default", summaries[0].OUHandle)

	summaries, svcErr = svc.ListPresentationDefinitionSummariesByOUID(ctx, "ou-missing")
	suite.Require().Nil(svcErr)
	suite.Empty(summaries)
}

func (suite *DefinitionServiceTestSuite) TestListSummariesByOUIDErrors() {
	testCases := []struct {
		name         string
		ouID         string
		storeErr     error
		expectedCode string
	}{
		{name: "EmptyOUID", ouID: "", expectedCode: ErrorDefinitionInvalidRequest.Code},
		{name: "StoreError", ouID: "ou-1", storeErr: errors.New("boom"),
			expectedCode: tidcommon.InternalServerError.Code},
		{name: "ResultLimitExceeded", ouID: "ou-1", storeErr: ErrResultLimitExceededInCompositeMode,
			expectedCode: ErrorDefinitionResultLimitExceeded.Code},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			svc := newServiceForTest(suite.T(),
				newErroringDefinitionStore(suite.T(), tc.storeErr), nil, allowAllAuthz(suite.T()), nil, false)
			_, svcErr := svc.ListPresentationDefinitionSummariesByOUID(context.Background(), tc.ouID)
			suite.Require().NotNil(svcErr)
			suite.Equal(tc.expectedCode, svcErr.Code)
		})
	}
}

func (suite *DefinitionServiceTestSuite) TestGetResourceDependencies_OUReportsOwnedDefinitions() {
	store := newDefinitionStoreInterfaceMock(suite.T())
	store.EXPECT().ListPresentationDefinitionSummariesByOUID(mock.Anything, "ou-1").Return(
		[]PresentationDefinitionList{{ID: "pd-1", Handle: "age-check"}, {ID: "pd-2", Handle: "employment"}}, nil)
	svc := newServiceForTest(suite.T(), store, nil, allowAllAuthz(suite.T()), nil, false)

	deps, err := svc.GetResourceDependencies(context.Background(), resourcedependency.ResourceTypeOU, "ou-1")

	suite.Require().NoError(err)
	suite.Equal([]resourcedependency.ResourceDependency{
		{
			ResourceType:     resourcedependency.ResourceTypeVPDefinition,
			ID:               "pd-1",
			DisplayName:      "age-check",
			BehaviorOnDelete: resourcedependency.BehaviorRestrict,
		},
		{
			ResourceType:     resourcedependency.ResourceTypeVPDefinition,
			ID:               "pd-2",
			DisplayName:      "employment",
			BehaviorOnDelete: resourcedependency.BehaviorRestrict,
		},
	}, deps)
}

func (suite *DefinitionServiceTestSuite) TestGetResourceDependencies_OUWithoutDefinitions() {
	store := newDefinitionStoreInterfaceMock(suite.T())
	store.EXPECT().ListPresentationDefinitionSummariesByOUID(mock.Anything, "ou-1").
		Return([]PresentationDefinitionList{}, nil)
	svc := newServiceForTest(suite.T(), store, nil, allowAllAuthz(suite.T()), nil, false)

	deps, err := svc.GetResourceDependencies(context.Background(), resourcedependency.ResourceTypeOU, "ou-1")

	suite.Require().NoError(err)
	suite.NotNil(deps)
	suite.Empty(deps)
}

func (suite *DefinitionServiceTestSuite) TestGetResourceDependencies_OUStoreError() {
	store := newDefinitionStoreInterfaceMock(suite.T())
	store.EXPECT().ListPresentationDefinitionSummariesByOUID(mock.Anything, "ou-1").
		Return(nil, errors.New("boom"))
	svc := newServiceForTest(suite.T(), store, nil, allowAllAuthz(suite.T()), nil, false)

	deps, err := svc.GetResourceDependencies(context.Background(), resourcedependency.ResourceTypeOU, "ou-1")

	suite.Require().EqualError(err, "boom")
	suite.Nil(deps)
}

func (suite *DefinitionServiceTestSuite) TestGetResourceDependencies_OtherResourceTypes() {
	store := newDefinitionStoreInterfaceMock(suite.T())
	svc := newServiceForTest(suite.T(), store, nil, allowAllAuthz(suite.T()), nil, false)

	deps, err := svc.GetResourceDependencies(
		context.Background(), resourcedependency.ResourceTypeVPDefinition, "pd-1")

	suite.Require().NoError(err)
	suite.NotNil(deps)
	suite.Empty(deps)
	store.AssertNotCalled(suite.T(), "ListPresentationDefinitionSummariesByOUID", mock.Anything, mock.Anything)
}

// testProjectID is the project the project tests place presentation definitions in.
const testProjectID = "proj-1"

// newProjectDefinitionService builds a service on a deployment that serves projects, where the system
// organization unit is sys-ou and the given validator checks projects.
func (suite *DefinitionServiceTestSuite) newProjectDefinitionService(
	validator *projectOUValidatorMock,
) *definitionService {
	ouMock := newOUServiceMock(suite.T(), map[string]bool{"sys-ou": true, "ou-1": true}, nil, nil)
	ouMock.EXPECT().GetSystemOUID(mock.Anything).Return("sys-ou", nil).Maybe()
	return newServiceForTest(
		suite.T(), newStatefulDefinitionStore(suite.T()), ouMock, allowAllAuthz(suite.T()), validator, true)
}

func (suite *DefinitionServiceTestSuite) TestCreateInProjectPlacesTheDefinitionInTheSystemOU() {
	validator := newProjectOUValidatorMock(suite.T())
	validator.EXPECT().ValidateProjectOU(mock.Anything, testProjectID, "sys-ou",
		security.ResourceTypeVerifiableCredential).Return(nil)
	svc := suite.newProjectDefinitionService(validator)

	created, err := svc.CreatePresentationDefinition(context.Background(), &PresentationDefinitionDTO{
		Handle: "pid", VCT: "urn:pid", ProjectID: testProjectID,
		TrustedIssuers: testIssuers,
	})
	suite.Require().Nil(err)
	suite.Equal("sys-ou", created.OUID)
	suite.Equal(testProjectID, created.ProjectID)

	summaries, err := svc.ListPresentationDefinitionSummariesByProject(context.Background(), testProjectID)
	suite.Require().Nil(err)
	suite.Require().Len(summaries, 1)
	suite.Equal(testProjectID, summaries[0].ProjectID)

	has, err := svc.ProjectHasPresentationDefinitions(context.Background(), testProjectID)
	suite.Require().Nil(err)
	suite.True(has)
	has, err = svc.ProjectHasPresentationDefinitions(context.Background(), "proj-2")
	suite.Require().Nil(err)
	suite.False(has)
}

// newSeededOrganizationListService returns a service over a store holding one definition outside projects and
// one in a project. The validator is set when the deployment serves projects.
func (suite *DefinitionServiceTestSuite) newSeededOrganizationListService(
	validator projectOUValidator,
) *definitionService {
	store := newStatefulDefinitionStore(suite.T())
	suite.Require().NoError(store.CreatePresentationDefinition(context.Background(), PresentationDefinitionDTO{
		ID: "org-def", Handle: "org", VCT: "v", OUID: "ou-1", Format: DefaultCredentialFormat,
	}))
	suite.Require().NoError(store.CreatePresentationDefinition(context.Background(), PresentationDefinitionDTO{
		ID: "proj-def", Handle: "proj", VCT: "v", OUID: "ou-1", ProjectID: testProjectID,
		Format: DefaultCredentialFormat,
	}))
	return newPresentationDefinitionService(store, nil, allowAllAuthz(suite.T()), nil, nil, validator, false)
}

func (suite *DefinitionServiceTestSuite) TestListOrganizationSummariesExcludesProjectDefinitions() {
	svc := suite.newSeededOrganizationListService(newProjectOUValidatorMock(suite.T()))

	summaries, err := svc.ListOrganizationPresentationDefinitionSummaries(context.Background(), false)

	suite.Require().Nil(err)
	suite.Require().Len(summaries, 1)
	suite.Equal("org-def", summaries[0].ID)
}

// Where projects are required, every definition is in one, so the organization list holds them all.
func (suite *DefinitionServiceTestSuite) TestListOrganizationSummariesProjectsRequiredListsEveryDefinition() {
	svc := suite.newSeededOrganizationListService(newProjectOUValidatorMock(suite.T()))
	svc.projectRequired = true

	summaries, err := svc.ListOrganizationPresentationDefinitionSummaries(context.Background(), false)

	suite.Require().Nil(err)
	suite.Len(summaries, 2)
}

func (suite *DefinitionServiceTestSuite) TestListOrganizationSummariesIncludeAllListsEveryDefinition() {
	svc := suite.newSeededOrganizationListService(newProjectOUValidatorMock(suite.T()))

	summaries, err := svc.ListOrganizationPresentationDefinitionSummaries(context.Background(), true)

	suite.Require().Nil(err)
	suite.Len(summaries, 2)
}

// A deployment without a project validator also leaves project definitions out unless includeAll is set.
func (suite *DefinitionServiceTestSuite) TestListOrganizationSummariesWithoutProjectsExcludesProjectDefinitions() {
	svc := suite.newSeededOrganizationListService(nil)

	summaries, err := svc.ListOrganizationPresentationDefinitionSummaries(context.Background(), false)

	suite.Require().Nil(err)
	suite.Require().Len(summaries, 1)
	suite.Equal("org-def", summaries[0].ID)

	summaries, err = svc.ListOrganizationPresentationDefinitionSummaries(context.Background(), true)

	suite.Require().Nil(err)
	suite.Len(summaries, 2)
}

func (suite *DefinitionServiceTestSuite) TestListOrganizationSummariesStoreErrors() {
	for storeErr, expected := range map[error]string{
		errors.New("db boom"):                 tidcommon.InternalServerError.Code,
		ErrResultLimitExceededInCompositeMode: ErrorDefinitionResultLimitExceeded.Code,
	} {
		svc := newPresentationDefinitionService(newErroringDefinitionStore(suite.T(), storeErr), nil,
			allowAllAuthz(suite.T()), nil, nil, newProjectOUValidatorMock(suite.T()), true)

		_, err := svc.ListOrganizationPresentationDefinitionSummaries(context.Background(), false)

		suite.Require().NotNil(err)
		suite.Equal(expected, err.Code)
	}
}

func (suite *DefinitionServiceTestSuite) TestCreateRefusesTheProjectsTheValidatorRefuses() {
	for code, expected := range map[string]string{
		"PRJ-1002": ErrorDefinitionInvalidProject.Code,
		"PRJ-1010": ErrorDefinitionOUNotInProject.Code,
		"PRJ-9999": tidcommon.InternalServerError.Code,
	} {
		validator := newProjectOUValidatorMock(suite.T())
		validator.EXPECT().ValidateProjectOU(mock.Anything, testProjectID, "ou-1",
			security.ResourceTypeVerifiableCredential).
			Return(&tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: code})
		svc := suite.newProjectDefinitionService(validator)

		_, err := svc.CreatePresentationDefinition(context.Background(), &PresentationDefinitionDTO{
			Handle: "pid", VCT: "urn:pid", ProjectID: testProjectID, OUID: "ou-1",
			TrustedIssuers: testIssuers,
		})
		suite.Require().NotNil(err, code)
		suite.Equal(expected, err.Code, code)
	}
}

func (suite *DefinitionServiceTestSuite) TestCreateRequiresAProjectWhereProjectsAreServed() {
	svc := suite.newProjectDefinitionService(newProjectOUValidatorMock(suite.T()))

	_, err := svc.CreatePresentationDefinition(context.Background(), &PresentationDefinitionDTO{
		Handle: "pid", VCT: "urn:pid", OUID: "ou-1",
		TrustedIssuers: testIssuers,
	})
	suite.Require().NotNil(err)
	suite.Equal(ErrorDefinitionProjectRequired.Code, err.Code)

	err = svc.ResolvePresentationDefinitionOUHandle(context.Background(), &PresentationDefinitionDTO{OUID: "ou-1"})
	suite.Require().NotNil(err)
	suite.Equal(ErrorDefinitionProjectRequired.Code, err.Code)
}

func (suite *DefinitionServiceTestSuite) TestCreateFailsWhenTheSystemOUCannotBeRead() {
	ouMock := oumock.NewOrganizationUnitServiceInterfaceMock(suite.T())
	ouMock.EXPECT().GetSystemOUID(mock.Anything).Return("", &tidcommon.InternalServerError)
	svc := newServiceForTest(suite.T(), newStatefulDefinitionStore(suite.T()), ouMock, allowAllAuthz(suite.T()),
		newProjectOUValidatorMock(suite.T()), true)

	_, err := svc.CreatePresentationDefinition(context.Background(), &PresentationDefinitionDTO{
		Handle: "pid", VCT: "urn:pid", ProjectID: testProjectID,
		TrustedIssuers: testIssuers,
	})
	suite.Require().NotNil(err)
	suite.Equal(tidcommon.InternalServerError.Code, err.Code)
}

func (suite *DefinitionServiceTestSuite) TestCreateWithoutProjectsKeepsTheProjectUnchecked() {
	svc, _ := newTestDefinitionService(suite.T())

	created, err := svc.CreatePresentationDefinition(context.Background(), &PresentationDefinitionDTO{
		Handle: "pid", VCT: "urn:pid", ProjectID: testProjectID,
		TrustedIssuers: testIssuers,
	})
	suite.Require().Nil(err)
	suite.Equal(testProjectID, created.ProjectID)

	_, err = svc.CreatePresentationDefinition(context.Background(), &PresentationDefinitionDTO{
		Handle: "pid-2", VCT: "urn:pid", ProjectID: fmt.Sprintf("%037d", 0),
		TrustedIssuers: testIssuers,
	})
	suite.Require().NotNil(err)
	suite.Equal(ErrorDefinitionInvalidProject.Code, err.Code)
}

// A project that does not manage verifiable credentials refuses a definition.
func (suite *DefinitionServiceTestSuite) TestCreateInAProjectThatDoesNotManageCredentials() {
	validator := newProjectOUValidatorMock(suite.T())
	validator.EXPECT().ValidateProjectOU(mock.Anything, testProjectID, "sys-ou",
		security.ResourceTypeVerifiableCredential).
		Return(&tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: projectscope.TypeNotManagedErrorCode})

	_, err := suite.newProjectDefinitionService(validator).CreatePresentationDefinition(context.Background(),
		&PresentationDefinitionDTO{Handle: "pid", VCT: "urn:pid", ProjectID: testProjectID,
			TrustedIssuers: testIssuers})
	suite.Require().NotNil(err)
	suite.Equal(projectscope.TypeNotManagedErrorCode, err.Code)
}

// An update that moves a definition to another organization unit of the same project checks the project again.
func (suite *DefinitionServiceTestSuite) TestUpdateToAnotherOUInTheProjectIsChecked() {
	validator := newProjectOUValidatorMock(suite.T())
	validator.EXPECT().ValidateProjectOU(mock.Anything, testProjectID, "sys-ou",
		security.ResourceTypeVerifiableCredential).Return(nil).Once()
	validator.EXPECT().ValidateProjectOU(mock.Anything, testProjectID, "ou-1",
		security.ResourceTypeVerifiableCredential).
		Return(&tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: projectscope.OUNotInProjectErrorCode}).
		Once()
	svc := suite.newProjectDefinitionService(validator)
	ctx := context.Background()
	created, err := svc.CreatePresentationDefinition(ctx, &PresentationDefinitionDTO{
		Handle: "pid", VCT: "urn:pid", ProjectID: testProjectID,
		TrustedIssuers: testIssuers,
	})
	suite.Require().Nil(err)

	_, err = svc.UpdatePresentationDefinition(ctx, created.ID,
		&PresentationDefinitionDTO{
			Handle: "pid", VCT: "urn:pid", ProjectID: testProjectID, OUID: "ou-1",
			TrustedIssuers: testIssuers,
		})
	suite.Require().NotNil(err)
	suite.Equal(ErrorDefinitionOUNotInProject.Code, err.Code)

	stored, err := svc.GetPresentationDefinition(ctx, created.ID)
	suite.Require().Nil(err)
	suite.Equal("sys-ou", stored.OUID)
}

func (suite *DefinitionServiceTestSuite) TestUpdateKeepsOrMovesTheProject() {
	validator := newProjectOUValidatorMock(suite.T())
	validator.EXPECT().ValidateProjectOU(mock.Anything, testProjectID, "sys-ou",
		security.ResourceTypeVerifiableCredential).Return(nil).Once()
	validator.EXPECT().ValidateProjectOU(mock.Anything, "proj-2", "sys-ou",
		security.ResourceTypeVerifiableCredential).Return(nil).Once()
	validator.EXPECT().ValidateProjectOU(mock.Anything, "proj-gone", "sys-ou",
		security.ResourceTypeVerifiableCredential).
		Return(&tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "PRJ-1002"}).Once()
	svc := suite.newProjectDefinitionService(validator)
	ctx := context.Background()
	created, err := svc.CreatePresentationDefinition(ctx, &PresentationDefinitionDTO{
		Handle: "pid", VCT: "urn:pid", ProjectID: testProjectID,
		TrustedIssuers: testIssuers,
	})
	suite.Require().Nil(err)

	updated, err := svc.UpdatePresentationDefinition(ctx, created.ID,
		&PresentationDefinitionDTO{
			Handle: "pid", VCT: "urn:pid", Name: "Renamed", TrustedIssuers: testIssuers,
		})
	suite.Require().Nil(err)
	suite.Equal(testProjectID, updated.ProjectID, "an update without a project keeps it")
	suite.Equal("sys-ou", updated.OUID, "an update without an organization unit keeps it")

	updated, err = svc.UpdatePresentationDefinition(ctx, created.ID,
		&PresentationDefinitionDTO{
			Handle: "pid", VCT: "urn:pid", ProjectID: "proj-2", TrustedIssuers: testIssuers,
		})
	suite.Require().Nil(err)
	suite.Equal("proj-2", updated.ProjectID)

	_, err = svc.UpdatePresentationDefinition(ctx, created.ID,
		&PresentationDefinitionDTO{
			Handle: "pid", VCT: "urn:pid", ProjectID: "proj-gone", TrustedIssuers: testIssuers,
		})
	suite.Require().NotNil(err)
	suite.Equal(ErrorDefinitionInvalidProject.Code, err.Code)
}

func (suite *DefinitionServiceTestSuite) TestListByProject() {
	svc, _ := newTestDefinitionService(suite.T())

	summaries, err := svc.ListPresentationDefinitionSummariesByProject(context.Background(), "")
	suite.Require().Nil(err)
	suite.Empty(summaries, "an empty project lists no definition")

	errSvc := newServiceForTest(suite.T(),
		newErroringDefinitionStore(suite.T(), errors.New("db boom")), nil, allowAllAuthz(suite.T()), nil, false)
	_, err = errSvc.ListPresentationDefinitionSummariesByProject(context.Background(), testProjectID)
	suite.Require().NotNil(err)
	suite.Equal(tidcommon.InternalServerError.Code, err.Code)
	_, err = errSvc.ProjectHasPresentationDefinitions(context.Background(), testProjectID)
	suite.Require().NotNil(err)

	limitSvc := newServiceForTest(suite.T(),
		newErroringDefinitionStore(suite.T(), ErrResultLimitExceededInCompositeMode), nil,
		allowAllAuthz(suite.T()), nil, false)
	_, err = limitSvc.ListPresentationDefinitionSummariesByProject(context.Background(), testProjectID)
	suite.Require().NotNil(err)
	suite.Equal(ErrorDefinitionResultLimitExceeded.Code, err.Code)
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
			svc := newIssuerService(suite.T(), idps, sharingmock.NewSharingServiceInterfaceMock(suite.T()))
			_, svcErr := svc.CreatePresentationDefinition(context.Background(), &PresentationDefinitionDTO{
				Handle: "h", VCT: "v", OUID: "ou-1", TrustedIssuers: []string{id},
			})
			suite.Require().NotNil(svcErr)
			suite.Equal(ErrorDefinitionInvalidTrustedIssuer.Code, svcErr.Code)
		})
	}
}

func (suite *DefinitionServiceTestSuite) TestCreateReportsTheFirstUnresolvedIssuer() {
	idps := idpmock.NewIDPServiceInterfaceMock(suite.T())
	idps.EXPECT().GetIdentityProvider(mock.Anything, "missing").Return(nil, &idp.ErrorIDPNotFound)
	idps.EXPECT().GetIdentityProvider(mock.Anything, "other-ou").Return(newTestIssuer("other-ou", "ou-2", "sub"), nil)
	sharingSvc := sharingmock.NewSharingServiceInterfaceMock(suite.T())
	sharingSvc.EXPECT().IsSharedWith(mock.Anything, connection.ConnectionSharingType, "other-ou", "ou-1").
		Return(false, nil)
	svc := newIssuerService(suite.T(), idps, sharingSvc)
	cases := []struct {
		name     string
		issuers  []string
		wantCode string
		wantID   string
	}{
		{"missing first", []string{"missing", "other-ou"}, ErrorDefinitionInvalidTrustedIssuer.Code, "missing"},
		{"not visible first", []string{"other-ou", "missing"}, ErrorDefinitionTrustedIssuerNotVisible.Code, "other-ou"},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			_, svcErr := svc.CreatePresentationDefinition(context.Background(), &PresentationDefinitionDTO{
				Handle: "h", VCT: "v", OUID: "ou-1", TrustedIssuers: tc.issuers,
			})
			suite.Require().NotNil(svcErr)
			suite.Equal(tc.wantCode, svcErr.Code)
			suite.Equal(tc.wantID, svcErr.ErrorDescription.Params["id"])
		})
	}
}

func (suite *DefinitionServiceTestSuite) TestCreateReportsAnIdentityProviderFailure() {
	idps := idpmock.NewIDPServiceInterfaceMock(suite.T())
	idps.EXPECT().GetIdentityProvider(mock.Anything, "issuer-1").Return(nil, &tidcommon.InternalServerError)
	svc := newIssuerService(suite.T(), idps, sharingmock.NewSharingServiceInterfaceMock(suite.T()))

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
			svc := newIssuerService(suite.T(), idps, sharingSvc)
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
			svc := newIssuerService(suite.T(), idps, sharingmock.NewSharingServiceInterfaceMock(suite.T()))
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

// Two connections that name one credential issuer, such as an organization unit's own and one shared from its
// parent, would both match its credentials, so the definition is refused.
func (suite *DefinitionServiceTestSuite) TestDuplicateCredentialIssuer() {
	idps := idpmock.NewIDPServiceInterfaceMock(suite.T())
	idps.EXPECT().GetIdentityProvider(mock.Anything, "own").
		Return(newTestIssuerFor("own", "ou-1", "national_id", "https://issuer.example.com"), nil)
	idps.EXPECT().GetIdentityProvider(mock.Anything, "from-parent").
		Return(newTestIssuerFor("from-parent", "ou-1", "national_id", "https://issuer.example.com"), nil)
	svc := newIssuerService(suite.T(), idps, sharingmock.NewSharingServiceInterfaceMock(suite.T()))

	_, svcErr := svc.CreatePresentationDefinition(context.Background(), &PresentationDefinitionDTO{
		Handle: "h", VCT: "v", OUID: "ou-1", TrustedIssuers: []string{"own", "from-parent"},
	})

	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorDefinitionDuplicateCredentialIssuer.Code, svcErr.Code)
	suite.Equal(map[string]string{"first": "own", "second": "from-parent"}, svcErr.ErrorDescription.Params)
}

func (suite *DefinitionServiceTestSuite) TestUpdateValidatesTrustedIssuers() {
	idps := idpmock.NewIDPServiceInterfaceMock(suite.T())
	idps.EXPECT().GetIdentityProvider(mock.Anything, "issuer-1").Return(newTestIssuer("issuer-1", "ou-1", "sub"), nil)
	idps.EXPECT().GetIdentityProvider(mock.Anything, "missing").Return(nil, &idp.ErrorIDPNotFound)
	svc := newIssuerService(suite.T(), idps, sharingmock.NewSharingServiceInterfaceMock(suite.T()))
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
	svc := newIssuerService(suite.T(), idps, sharingSvc)
	mandatory := []string{"national_id"}

	cases := []struct {
		name         string
		dto          PresentationDefinitionDTO
		wantIssuers  []string
		wantCanSign  bool
		wantSubject  string
		wantComplete bool
	}{
		{"can sign in", PresentationDefinitionDTO{
			MandatoryClaims: mandatory, TrustedIssuers: []string{"by-national-id", "by-national-2"},
		}, []string{"by-national-id", "by-national-2"}, true, "national_id", true},
		{"subject claim is not mandatory", PresentationDefinitionDTO{
			MandatoryClaims: []string{"given_name"}, TrustedIssuers: []string{"by-national-id"},
		}, []string{"by-national-id"}, false, "", true},
		{"mixed subject claims", PresentationDefinitionDTO{
			MandatoryClaims: mandatory, TrustedIssuers: []string{"by-national-id", "by-passport"},
		}, []string{"by-national-id", "by-passport"}, false, "", true},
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
			suite.Equal(tc.wantComplete, resolved.Complete)
		})
	}
}

func (suite *DefinitionServiceTestSuite) TestResolveIssuersReportsAnIdentityProviderFailure() {
	idps := idpmock.NewIDPServiceInterfaceMock(suite.T())
	idps.EXPECT().GetIdentityProvider(mock.Anything, "issuer-1").Return(nil, &tidcommon.InternalServerError)
	svc := newIssuerService(suite.T(), idps, sharingmock.NewSharingServiceInterfaceMock(suite.T()))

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
	svc := newIssuerService(suite.T(), idps, sharingmock.NewSharingServiceInterfaceMock(suite.T()))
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
	store.EXPECT().ListPresentationDefinitionSummariesByTrustedIssuer(context.Background(), "issuer-1").
		Return([]PresentationDefinitionList{
			{ID: "pd-1", Handle: "uses-both"},
			{ID: "pd-3", Handle: "uses-first"},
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
	store.EXPECT().ListPresentationDefinitionSummariesByTrustedIssuer(context.Background(), "issuer-1").
		Return(nil, fmt.Errorf("db down"))
	svc := newPresentationDefinitionService(store, nil, allowAllAuthz(suite.T()),
		idpmock.NewIDPServiceInterfaceMock(suite.T()), nil, nil, false)

	deps, err := svc.GetResourceDependencies(context.Background(), resourcedependency.ResourceTypeIDP, "issuer-1")

	suite.Error(err)
	suite.Nil(deps)
}
