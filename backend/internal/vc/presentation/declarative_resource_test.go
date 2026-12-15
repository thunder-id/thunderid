// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package presentation

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"
	"gopkg.in/yaml.v3"

	"github.com/thunder-id/thunderid/internal/connection"
	"github.com/thunder-id/thunderid/internal/idp"
	"github.com/thunder-id/thunderid/internal/ou"
	"github.com/thunder-id/thunderid/internal/system/config"
	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/security"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	"github.com/thunder-id/thunderid/tests/mocks/idp/idpmock"
	"github.com/thunder-id/thunderid/tests/mocks/oumock"
	"github.com/thunder-id/thunderid/tests/mocks/sharingmock"
)

type DefinitionExporterTestSuite struct {
	suite.Suite
	svc      *definitionService
	store    *definitionStoreInterfaceMock
	exporter declarativeresource.ResourceExporter
	logger   *log.Logger
}

func TestDefinitionExporterTestSuite(t *testing.T) {
	suite.Run(t, new(DefinitionExporterTestSuite))
}

func (s *DefinitionExporterTestSuite) SetupTest() {
	s.svc, s.store = newTestDefinitionService(s.T())
	s.exporter = newDefinitionExporter(s.svc)
	s.logger = log.GetLogger()
}

func (s *DefinitionExporterTestSuite) seed(id, handle, vct string) {
	s.Require().NoError(s.store.CreatePresentationDefinition(context.Background(), PresentationDefinitionDTO{
		ID:     id,
		Handle: handle,
		VCT:    vct,
		Format: DefaultCredentialFormat,
	}))
}

func (s *DefinitionExporterTestSuite) TestGetResourceType() {
	s.Equal("presentation_definition", s.exporter.GetResourceType())
}

func (s *DefinitionExporterTestSuite) TestGetParameterizerType() {
	s.Equal("PresentationDefinition", s.exporter.GetParameterizerType())
}

func (s *DefinitionExporterTestSuite) TestGetAllResourceIDs_Success() {
	s.seed("def1", "handle-1", "urn:eudi:pid:1")
	s.seed("def2", "handle-2", "urn:eudi:pid:2")

	ids, err := s.exporter.GetAllResourceIDs(context.Background())

	s.Nil(err)
	s.Len(ids, 2)
	s.ElementsMatch([]string{"def1", "def2"}, ids)
}

func (s *DefinitionExporterTestSuite) TestGetAllResourceIDs_EmptyList() {
	ids, err := s.exporter.GetAllResourceIDs(context.Background())

	s.Nil(err)
	s.Len(ids, 0)
}

func (s *DefinitionExporterTestSuite) TestGetProjectResourceIDs() {
	store := newDefinitionStoreInterfaceMock(s.T())
	store.EXPECT().ListPresentationDefinitions(mock.Anything).Return([]PresentationDefinitionDTO{
		{ID: "def-org"},
		{ID: "def-project", ProjectID: "project-1"},
		{ID: "def-declared", ProjectID: "project-1"},
	}, nil)
	store.EXPECT().IsPresentationDefinitionDeclarative(mock.Anything, "def-project").Return(false, nil)
	store.EXPECT().IsPresentationDefinitionDeclarative(mock.Anything, "def-declared").Return(true, nil)
	svc := newPresentationDefinitionService(store, nil, allowAllAuthz(s.T()), nil, nil, nil, false)
	exporter := newDefinitionExporter(svc)

	ids, err := exporter.GetProjectResourceIDs(context.Background(), "project-1")

	s.Nil(err)
	s.Equal([]string{"def-project"}, ids)
}

func (s *DefinitionExporterTestSuite) TestGetProjectResourceIDs_ListError() {
	store := newDefinitionStoreInterfaceMock(s.T())
	store.EXPECT().ListPresentationDefinitions(mock.Anything).Return(nil, errors.New("db boom"))
	svc := newPresentationDefinitionService(store, nil, allowAllAuthz(s.T()), nil, nil, nil, false)
	exporter := newDefinitionExporter(svc)

	ids, err := exporter.GetProjectResourceIDs(context.Background(), "project-1")
	s.Nil(ids)
	s.Require().NotNil(err)
	s.Equal(tidcommon.InternalServerError.Code, err.Code)
}

func (s *DefinitionExporterTestSuite) TestGetResourceProjectID() {
	exporter := s.exporter.(declarativeresource.ProjectScopedExporter)

	s.Equal("project-1", exporter.GetResourceProjectID(&PresentationDefinitionDTO{ProjectID: "project-1"}))
	s.Empty(exporter.GetResourceProjectID(&PresentationDefinitionDTO{}))
	s.Empty(exporter.GetResourceProjectID("not a presentation definition"))
}

func (s *DefinitionExporterTestSuite) TestGetResourceByID_Success() {
	s.seed("def1", "handle-1", "urn:eudi:pid:1")

	resource, name, err := s.exporter.GetResourceByID(context.Background(), "def1")

	s.Nil(err)
	s.Equal("handle-1", name)
	dto, ok := resource.(*PresentationDefinitionDTO)
	s.Require().True(ok)
	s.Equal("def1", dto.ID)
	s.Equal("urn:eudi:pid:1", dto.VCT)
	// A gateway from before issuer trust was mandatory reads a missing value as not enforced.
	exported, marshalErr := yaml.Marshal(dto)
	s.Require().NoError(marshalErr)
	s.Contains(string(exported), "enforceTrustedIssuer: true")
}

func (s *DefinitionExporterTestSuite) TestGetResourceByID_NotFound() {
	resource, name, err := s.exporter.GetResourceByID(context.Background(), "missing")

	s.Nil(resource)
	s.Empty(name)
	s.Require().NotNil(err)
	s.Equal(ErrorDefinitionNotFound.Code, err.Code)
}

func (s *DefinitionExporterTestSuite) TestValidateResource_Success() {
	dto := &PresentationDefinitionDTO{ID: "def1", Handle: "handle-1", VCT: "v", TrustedIssuers: testIssuers}

	name, err := s.exporter.ValidateResource(context.Background(), dto, "def1", s.logger)

	s.Nil(err)
	s.Equal("handle-1", name)
}

func (s *DefinitionExporterTestSuite) TestValidateResource_InvalidType() {
	name, err := s.exporter.ValidateResource(context.Background(), "not-a-definition", "def1", s.logger)

	s.Empty(name)
	s.Require().NotNil(err)
	s.Equal("presentation_definition", err.ResourceType)
	s.Equal("def1", err.ResourceID)
	s.Equal("INVALID_TYPE", err.Code)
}

func (s *DefinitionExporterTestSuite) TestValidateResource_EmptyHandle() {
	dto := &PresentationDefinitionDTO{ID: "def1", Handle: "", VCT: "v", TrustedIssuers: testIssuers}

	name, err := s.exporter.ValidateResource(context.Background(), dto, "def1", s.logger)

	s.Empty(name)
	s.Require().NotNil(err)
	s.Equal("presentation_definition", err.ResourceType)
	s.Equal("def1", err.ResourceID)
}

func (s *DefinitionExporterTestSuite) TestGetResourceRules() {
	rules := s.exporter.GetResourceRules()

	s.Require().NotNil(rules)
	s.Empty(rules.ArrayVariables)
	s.Contains(rules.DynamicPropertyFields, "ClaimValues")
}

// testIssuersYAML is testIssuers as the trustedIssuers of a declarative definition.
const testIssuersYAML = "trustedIssuers:\n  - issuer-1\n"

func (s *DefinitionExporterTestSuite) TestParseToDefinitionDTO() {
	yamlDoc := []byte(`
id: def-1
handle: eudi-pid
name: EUDI PID
vct: urn:eudi:pid:de:1
format: dc+sd-jwt
mandatoryClaims:
  - given_name
  - family_name
optionalClaims:
  - birthdate
claimValues:
  address.country:
    - DE
    - AT
enforceTrustedIssuer: true
trustedIssuers:
  - issuer-a
  - issuer-b
`)

	dto, err := parseToDefinitionDTO(yamlDoc)
	s.Require().NoError(err)
	s.Equal("def-1", dto.ID)
	s.Equal("eudi-pid", dto.Handle)
	s.Equal("urn:eudi:pid:de:1", dto.VCT)
	s.Equal(DefaultCredentialFormat, dto.Format)
	s.Equal([]string{"given_name", "family_name"}, dto.MandatoryClaims)
	s.Equal([]string{"DE", "AT"}, dto.ClaimValues["address.country"])
	s.Equal([]string{"issuer-a", "issuer-b"}, dto.TrustedIssuers)
}

func (s *DefinitionExporterTestSuite) TestLoadResourcesThroughStorer() {
	// IDExtractor + Validator wiring: parse a YAML doc and store it via the storer
	// the loader writes through, then read it back from the file store.
	fileStore := newDefinitionFileBasedStore()
	s.Require().NoError(fileStore.GenericFileBasedStore.ClearByType())
	storer := &definitionStorer{store: fileStore}

	dto, err := parseToDefinitionDTO([]byte("id: def-1\nhandle: h\nvct: v\nouId: ou-1\n" + testIssuersYAML))
	s.Require().NoError(err)
	s.Require().NoError(validateDefinitionWrapper(dto, fileStore, nil, nil))
	s.Require().NoError(storer.Create(dto.ID, dto))

	got, err := fileStore.GetPresentationDefinitionByID(context.Background(), "def-1")
	s.Require().NoError(err)
	s.Equal("h", got.Handle)
}

func (s *DefinitionExporterTestSuite) TestExportImportRoundTrip() {
	// The export parameterizer serializes a resource using its struct yaml tags
	// (field.Tag.Get("yaml")), which is exactly what yaml.Marshal does. Re-importing
	// the result through the loader parser must reproduce the definition exactly —
	// proving the exported keys match the keys the importer expects. Without yaml tags
	// on the DTO, every field would be dropped and this fails.
	original := &PresentationDefinitionDTO{
		ID:              "def-1",
		Handle:          "eudi-pid",
		Name:            "EUDI PID",
		VCT:             "urn:eudi:pid:de:1",
		Format:          DefaultCredentialFormat,
		RequestedClaims: []string{"given_name"},
		MandatoryClaims: []string{"given_name", "family_name"},
		OptionalClaims:  []string{"birthdate"},
		ClaimValues:     map[string][]string{"address.country": {"DE", "AT"}},
		TrustedIssuers:  []string{"issuer-a", "issuer-b"},
	}

	exported, err := yaml.Marshal(original)
	s.Require().NoError(err)

	reimported, err := parseToDefinitionDTO(exported)
	s.Require().NoError(err)
	s.Equal(original, reimported, "exported YAML must round-trip back to the same definition")
}

func (s *DefinitionExporterTestSuite) TestValidateDefinitionWrapperRejectsMissingID() {
	dto := &PresentationDefinitionDTO{Handle: "h", VCT: "v", TrustedIssuers: testIssuers}
	s.Error(validateDefinitionWrapper(dto, nil, nil, nil))
}

func (s *DefinitionExporterTestSuite) TestValidateDefinitionWrapperRejectsInvalidDefinition() {
	// ID is present, so the wrapper proceeds to validateDefinition, which rejects
	// the missing VCT.
	dto := &PresentationDefinitionDTO{ID: "def-1", Handle: "h", VCT: "", TrustedIssuers: testIssuers}
	s.Error(validateDefinitionWrapper(dto, nil, nil, nil))
}

func (s *DefinitionExporterTestSuite) TestParseToDefinitionDTOInvalidYAML() {
	_, err := parseToDefinitionDTO([]byte("id: [unterminated"))
	s.Error(err)
}

func (s *DefinitionExporterTestSuite) TestGetAllResourceIDsListError() {
	store := newDefinitionStoreInterfaceMock(s.T())
	store.EXPECT().ListPresentationDefinitions(mock.Anything).Return(nil, errors.New("db boom"))
	svc := newServiceForTest(s.T(), store, nil, allowAllAuthz(s.T()), nil, false)
	exporter := newDefinitionExporter(svc)

	_, err := exporter.GetAllResourceIDs(context.Background())
	s.Require().NotNil(err)
	s.Equal(tidcommon.InternalServerError.Code, err.Code)
}

func (s *DefinitionExporterTestSuite) TestGetAllResourceIDsIsDeclarativeError() {
	store := newDefinitionStoreInterfaceMock(s.T())
	store.EXPECT().ListPresentationDefinitions(mock.Anything).Return(
		[]PresentationDefinitionDTO{{ID: "def-1", Handle: "h", VCT: "v"}}, nil)
	store.EXPECT().IsPresentationDefinitionDeclarative(mock.Anything, mock.Anything).Return(
		false, errors.New("db boom"))
	svc := newServiceForTest(s.T(), store, nil, allowAllAuthz(s.T()), nil, false)
	exporter := newDefinitionExporter(svc)

	_, err := exporter.GetAllResourceIDs(context.Background())
	s.Require().NotNil(err)
	s.Equal(tidcommon.InternalServerError.Code, err.Code)
}

func (s *DefinitionExporterTestSuite) TestGetAllResourceIDsExcludesDeclarative() {
	store := newDefinitionStoreInterfaceMock(s.T())
	store.EXPECT().ListPresentationDefinitions(mock.Anything).Return(
		[]PresentationDefinitionDTO{
			{ID: "mutable", Handle: "h1", VCT: "v"},
			{ID: "declarative", Handle: "h2", VCT: "v"},
		}, nil)
	store.EXPECT().IsPresentationDefinitionDeclarative(mock.Anything, "mutable").Return(false, nil)
	store.EXPECT().IsPresentationDefinitionDeclarative(mock.Anything, "declarative").Return(true, nil)
	svc := newServiceForTest(s.T(), store, nil, allowAllAuthz(s.T()), nil, false)
	exporter := newDefinitionExporter(svc)

	ids, err := exporter.GetAllResourceIDs(context.Background())
	s.Nil(err)
	s.Equal([]string{"mutable"}, ids)
}

func (s *DefinitionExporterTestSuite) TestValidateDefinitionWrapperRejectsWrongType() {
	s.Error(validateDefinitionWrapper("not-a-dto", nil, nil, nil))
}

func (s *DefinitionExporterTestSuite) TestParseToDefinitionDTOWrapper() {
	parsed, err := parseToDefinitionDTOWrapper([]byte("id: def-1\nhandle: h\nvct: v\n"))
	s.Require().NoError(err)
	dto, ok := parsed.(*PresentationDefinitionDTO)
	s.Require().True(ok)
	s.Equal("def-1", dto.ID)
	s.Equal("h", dto.Handle)
}

func (s *DefinitionExporterTestSuite) TestLoadDeclarativeResourcesNoResources() {
	// With a server home that has no resources directory, the loader resolves to an
	// empty resource set and completes without error, exercising loadDeclarativeResources.
	config.ResetServerRuntime()
	s.T().Cleanup(config.ResetServerRuntime)
	s.Require().NoError(config.InitializeServerRuntime(s.T().TempDir(), &config.Config{}))

	fileStore := newDefinitionFileBasedStore()
	s.Require().NoError(fileStore.GenericFileBasedStore.ClearByType())

	s.Require().NoError(loadDeclarativeResources(fileStore, nil, nil))
}

// TestDeclarativeYAMLCarriesOU verifies the declarative YAML shape accepts the same
// organization unit the management API requires, by ID or by handle.
func (s *DefinitionExporterTestSuite) TestDeclarativeYAMLCarriesOU() {
	dto, err := parseToDefinitionDTO([]byte("id: def-1\nhandle: h\nvct: v\nouId: ou-123\n"))
	s.Require().NoError(err)
	s.Equal("ou-123", dto.OUID)

	dto, err = parseToDefinitionDTO([]byte("id: def-2\nhandle: h2\nvct: v\nouHandle: root/eng\n"))
	s.Require().NoError(err)
	s.Equal("root/eng", dto.OUHandle)
}

// TestValidateResolvesOUHandle verifies an ouHandle is resolved to an ouId at load time
// and that only the resolved ID is retained on the stored resource.
func (s *DefinitionExporterTestSuite) TestValidateResolvesOUHandle() {
	ouSvc := newOUServiceMock(s.T(), map[string]bool{"ou-123": true},
		map[string]string{"root/eng": "ou-123"}, map[string]string{"ou-123": "root/eng"})

	dto := &PresentationDefinitionDTO{
		ID: "def-1", Handle: "h", VCT: "v", OUHandle: "root/eng", TrustedIssuers: testIssuers,
	}
	s.Require().NoError(validateDefinitionWrapper(dto, nil, nil,
		newServiceForTest(s.T(), nil, ouSvc, allowAllAuthz(s.T()), nil, false)))
	s.Equal("ou-123", dto.OUID)
}

// TestValidateRejectsUnknownOUHandle verifies an unresolvable handle fails the load
// rather than silently producing a definition with no organization unit.
func (s *DefinitionExporterTestSuite) TestValidateRejectsUnknownOUHandle() {
	ouSvc := newOUServiceMock(s.T(), map[string]bool{}, map[string]string{}, map[string]string{})

	dto := &PresentationDefinitionDTO{
		ID: "def-1", Handle: "h", VCT: "v", OUHandle: "no/such/ou", TrustedIssuers: testIssuers,
	}
	err := validateDefinitionWrapper(dto, nil, nil, newServiceForTest(
		s.T(), nil, ouSvc, allowAllAuthz(s.T()), nil, false))
	s.Require().Error(err)
	s.Contains(err.Error(), "no/such/ou")
}

// TestValidateResolvesOUHandleUsesRuntimeContext verifies the ouHandle lookup carries a runtime
// context. Declarative resources load at server boot with no authenticated caller, and
// GetOrganizationUnitByPath's authorization check denies unauthenticated, non-runtime callers;
// a plain context here would make every ouHandle-based resource fail to load with a misleading
// "organization unit ... not found" error even though the OU exists. Regression test for that.
func (s *DefinitionExporterTestSuite) TestValidateResolvesOUHandleUsesRuntimeContext() {
	ouSvc := oumock.NewOrganizationUnitServiceInterfaceMock(s.T())
	ouSvc.EXPECT().
		GetOrganizationUnitByPath(mock.MatchedBy(security.IsRuntimeContext), "root/eng").
		Return(ou.OrganizationUnit{ID: "ou-123"}, nil).Once()
	ouSvc.EXPECT().IsOrganizationUnitExists(mock.Anything, "ou-123").Return(true, nil).Once()

	dto := &PresentationDefinitionDTO{
		ID: "def-1", Handle: "h", VCT: "v", OUHandle: "root/eng", TrustedIssuers: testIssuers,
	}
	s.Require().NoError(validateDefinitionWrapper(dto, nil, nil,
		newServiceForTest(s.T(), nil, ouSvc, allowAllAuthz(s.T()), nil, false)))
	s.Equal("ou-123", dto.OUID)
}

// TestValidateOUIDWinsOverOUHandle verifies explicit declarative ownership does
// not depend on, or attempt to resolve, a supplemental OU handle.
func (s *DefinitionExporterTestSuite) TestValidateOUIDWinsOverOUHandle() {
	ouSvc := oumock.NewOrganizationUnitServiceInterfaceMock(s.T())
	ouSvc.EXPECT().IsOrganizationUnitExists(mock.Anything, "ou-123").Return(true, nil).Once()

	dto := &PresentationDefinitionDTO{
		ID: "def-1", Handle: "h", VCT: "v", OUID: "ou-123", OUHandle: "wrong/path",
		TrustedIssuers: testIssuers,
	}
	s.Require().NoError(validateDefinitionWrapper(dto, nil, nil,
		newServiceForTest(s.T(), nil, ouSvc, allowAllAuthz(s.T()), nil, false)))
	s.Equal("ou-123", dto.OUID)
}

// TestValidateRejectsMissingOU verifies a declarative definition without an organization
// unit is rejected, matching what the management API enforces on create.
func (s *DefinitionExporterTestSuite) TestValidateRejectsMissingOU() {
	dto := &PresentationDefinitionDTO{ID: "def-1", Handle: "h", VCT: "v", TrustedIssuers: testIssuers}
	err := validateDefinitionWrapper(dto, nil, nil, nil)
	s.Require().Error(err)
	s.Contains(err.Error(), "ouId or ouHandle is required")
}

// TestValidateRejectsUnknownExplicitOUID verifies an explicit ouId that names no real
// organization unit is rejected, rather than loading the resource under a dangling owner.
func (s *DefinitionExporterTestSuite) TestValidateRejectsUnknownExplicitOUID() {
	ouSvc := newOUServiceMock(s.T(), map[string]bool{}, map[string]string{}, map[string]string{})

	dto := &PresentationDefinitionDTO{
		ID: "def-1", Handle: "h", VCT: "v", OUID: "no-such-ou", TrustedIssuers: testIssuers,
	}
	err := validateDefinitionWrapper(dto, nil, nil, newServiceForTest(
		s.T(), nil, ouSvc, allowAllAuthz(s.T()), nil, false))
	s.Require().Error(err)
	s.Contains(err.Error(), "no-such-ou")
}

// TestValidateRejectsDuplicateIDAndHandle verifies a second declarative file cannot
// silently overwrite or shadow a definition already loaded from another file.
func (s *DefinitionExporterTestSuite) TestValidateRejectsDuplicateIDAndHandle() {
	fileStore := newDefinitionFileBasedStore()
	s.Require().NoError(fileStore.GenericFileBasedStore.ClearByType())
	storer := &definitionStorer{store: fileStore}

	first := &PresentationDefinitionDTO{
		ID: "def-1", Handle: "h", VCT: "v", OUID: "ou-1", TrustedIssuers: testIssuers,
	}
	s.Require().NoError(validateDefinitionWrapper(first, fileStore, nil, nil))
	s.Require().NoError(storer.Create(first.ID, first))

	dupID := &PresentationDefinitionDTO{
		ID: "def-1", Handle: "other", VCT: "v", OUID: "ou-1", TrustedIssuers: testIssuers,
	}
	err := validateDefinitionWrapper(dupID, fileStore, nil, nil)
	s.Require().Error(err)
	s.Contains(err.Error(), "duplicate presentation definition ID")

	dupHandle := &PresentationDefinitionDTO{
		ID: "def-2", Handle: "h", VCT: "v", OUID: "ou-1", TrustedIssuers: testIssuers,
	}
	err = validateDefinitionWrapper(dupHandle, fileStore, nil, nil)
	s.Require().Error(err)
	s.Contains(err.Error(), "duplicate presentation definition handle")
}

// TestValidateRejectsHandleAlreadyInDatabase verifies a declarative definition cannot claim
// a handle a runtime definition already owns under a different ID. The composite store
// resolves reads by checking the database first, so an unnoticed collision here would let
// the database entry silently shadow the declarative one on every read.
func (s *DefinitionExporterTestSuite) TestValidateRejectsHandleAlreadyInDatabase() {
	dbStore := newStatefulDefinitionStore(s.T())
	s.Require().NoError(dbStore.CreatePresentationDefinition(context.Background(),
		PresentationDefinitionDTO{ID: "def-db", Handle: "shared_handle", VCT: "v", OUID: "ou-1"}))

	dto := &PresentationDefinitionDTO{
		ID: "def-decl", Handle: "shared_handle", VCT: "v", OUID: "ou-1", TrustedIssuers: testIssuers,
	}
	err := validateDefinitionWrapper(dto, nil, dbStore, nil)
	s.Require().Error(err)
	s.Contains(err.Error(), "duplicate presentation definition handle")
	s.Contains(err.Error(), "already used in the database store")
}

// TestValidateRejectsIDAlreadyInDatabase verifies a declarative definition cannot claim an
// ID a runtime definition already owns, which in composite mode would otherwise be shadowed
// by the database entry on every read.
func (s *DefinitionExporterTestSuite) TestValidateRejectsIDAlreadyInDatabase() {
	dbStore := newStatefulDefinitionStore(s.T())
	s.Require().NoError(dbStore.CreatePresentationDefinition(context.Background(),
		PresentationDefinitionDTO{ID: "def-db", Handle: "runtime_handle", VCT: "v", OUID: "ou-1"}))

	dto := &PresentationDefinitionDTO{
		ID: "def-db", Handle: "declarative_handle", VCT: "v", OUID: "ou-1", TrustedIssuers: testIssuers,
	}
	err := validateDefinitionWrapper(dto, nil, dbStore, nil)
	s.Require().Error(err)
	s.Contains(err.Error(), "already exists in the database store")
}

// TestValidateAllowsUnusedIDWithDatabaseStore verifies the composite-mode duplicate check
// lets a fresh ID through rather than rejecting every declarative resource.
func (s *DefinitionExporterTestSuite) TestValidateAllowsUnusedIDWithDatabaseStore() {
	dbStore := newStatefulDefinitionStore(s.T())

	dto := &PresentationDefinitionDTO{
		ID: "def-fresh", Handle: "fresh_handle", VCT: "v", OUID: "ou-1", TrustedIssuers: testIssuers,
	}
	s.NoError(validateDefinitionWrapper(dto, nil, dbStore, nil))
}

// TestValidateSurfacesDatabaseLookupFailure verifies a database error during the duplicate
// check fails the load instead of being mistaken for "no duplicate".
func (s *DefinitionExporterTestSuite) TestValidateSurfacesDatabaseLookupFailure() {
	dbStore := newDefinitionStoreInterfaceMock(s.T())
	dbStore.EXPECT().GetPresentationDefinitionByID(mock.Anything, mock.Anything).
		Return(nil, errors.New("db boom"))

	dto := &PresentationDefinitionDTO{
		ID: "def-x", Handle: "h", VCT: "v", OUID: "ou-1", TrustedIssuers: testIssuers,
	}
	err := validateDefinitionWrapper(dto, nil, dbStore, nil)
	s.Require().Error(err)
	s.Contains(err.Error(), "failed to check for duplicate")
}

// TestValidateSurfacesDatabaseHandleLookupFailure verifies a database error during the
// handle half of the duplicate check fails the load instead of being mistaken for "no duplicate".
func (s *DefinitionExporterTestSuite) TestValidateSurfacesDatabaseHandleLookupFailure() {
	dbStore := newDefinitionStoreInterfaceMock(s.T())
	dbStore.EXPECT().GetPresentationDefinitionByID(mock.Anything, mock.Anything).
		Return(nil, ErrNotFound)
	dbStore.EXPECT().GetPresentationDefinitionByHandle(mock.Anything, mock.Anything).
		Return(nil, errors.New("db boom"))

	dto := &PresentationDefinitionDTO{
		ID: "def-x", Handle: "h", VCT: "v", OUID: "ou-1", TrustedIssuers: testIssuers,
	}
	err := validateDefinitionWrapper(dto, nil, dbStore, nil)
	s.Require().Error(err)
	s.Contains(err.Error(), "failed to check for duplicate")
}

// TestLoadDeclarativeResourcesRejectsInvalidFile verifies a malformed declarative file
// fails the load, so the server refuses to start rather than silently skipping it.
func (s *DefinitionExporterTestSuite) TestLoadDeclarativeResourcesRejectsInvalidFile() {
	home := s.T().TempDir()
	dir := filepath.Join(home, "config", "resources", "presentation_definitions")
	s.Require().NoError(os.MkdirAll(dir, 0o750))
	s.Require().NoError(os.WriteFile(filepath.Join(dir, "bad.yaml"), []byte("id: [unterminated"), 0o600))

	config.ResetServerRuntime()
	s.T().Cleanup(config.ResetServerRuntime)
	s.Require().NoError(config.InitializeServerRuntime(home, &config.Config{}))

	fileStore := newDefinitionFileBasedStore()
	s.Require().NoError(fileStore.GenericFileBasedStore.ClearByType())

	err := loadDeclarativeResources(fileStore, nil, nil)
	s.Require().Error(err, "a malformed declarative file must fail the load")
	s.Contains(err.Error(), "failed to load presentation definition resources")
}

// TestLoadDeclarativeResourcesRejectsDefinitionWithoutTrustedIssuers verifies a definition that trusts
// no issuer fails the load (VP-2016), so the server refuses to start rather than serving a
// definition that rejects every presentation.
func (s *DefinitionExporterTestSuite) TestLoadDeclarativeResourcesRejectsDefinitionWithoutTrustedIssuers() {
	home := s.T().TempDir()
	dir := filepath.Join(home, "config", "resources", "presentation_definitions")
	s.Require().NoError(os.MkdirAll(dir, 0o750))
	s.Require().NoError(os.WriteFile(filepath.Join(dir, "def.yaml"),
		[]byte("id: def-untrusted\nhandle: untrusted_handle\nvct: urn:example:vct\nouId: ou-123\n"), 0o600))

	config.ResetServerRuntime()
	s.T().Cleanup(config.ResetServerRuntime)
	s.Require().NoError(config.InitializeServerRuntime(home, &config.Config{}))

	fileStore := newDefinitionFileBasedStore()
	s.Require().NoError(fileStore.GenericFileBasedStore.ClearByType())

	err := loadDeclarativeResources(fileStore, nil, nil)
	s.Require().Error(err, "a definition without trusted issuers must fail the load")
	s.Contains(err.Error(), ErrorDefinitionNoTrustedIssuers.Error.DefaultValue)
}

// TestLoadDeclarativeResourcesFromDisk exercises the whole loader path against a real file:
// parse, validate, resolve the organization unit handle, and store under the resource ID.
func (s *DefinitionExporterTestSuite) TestLoadDeclarativeResourcesFromDisk() {
	home := s.T().TempDir()
	dir := filepath.Join(home, "config", "resources", "presentation_definitions")
	s.Require().NoError(os.MkdirAll(dir, 0o750))
	s.Require().NoError(os.WriteFile(filepath.Join(dir, "def.yaml"), []byte(
		"id: def-disk\nhandle: disk_handle\nvct: urn:example:vct\nouHandle: root/eng\n"+testIssuersYAML), 0o600))

	config.ResetServerRuntime()
	s.T().Cleanup(config.ResetServerRuntime)
	s.Require().NoError(config.InitializeServerRuntime(home, &config.Config{}))

	ouSvc := newOUServiceMock(s.T(), map[string]bool{"ou-123": true},
		map[string]string{"root/eng": "ou-123"}, map[string]string{"ou-123": "root/eng"})

	fileStore := newDefinitionFileBasedStore()
	s.Require().NoError(fileStore.GenericFileBasedStore.ClearByType())
	s.Require().NoError(loadDeclarativeResources(fileStore, nil,
		newServiceForTest(s.T(), nil, ouSvc, allowAllAuthz(s.T()), nil, false)))

	got, err := fileStore.GetPresentationDefinitionByID(context.Background(), "def-disk")
	s.Require().NoError(err)
	s.Equal("disk_handle", got.Handle)
	s.Equal("ou-123", got.OUID, "ouHandle must be resolved to an ouId at load time")
}

func (s *DefinitionExporterTestSuite) TestDeclarativeDefinitionInAProject() {
	dto, err := parseToDefinitionDTO([]byte("id: def-p\nhandle: pid-p\nvct: urn:pid\nprojectId: proj-1\n" +
		testIssuersYAML))
	s.Require().NoError(err)
	s.Equal("proj-1", dto.ProjectID)

	ouMock := oumock.NewOrganizationUnitServiceInterfaceMock(s.T())
	ouMock.EXPECT().GetSystemOUID(mock.Anything).Return("sys-ou", nil)
	ouMock.EXPECT().IsOrganizationUnitExists(mock.Anything, "sys-ou").Return(true, nil).Maybe()
	svc := newServiceForTest(s.T(), newDefinitionStoreInterfaceMock(s.T()), ouMock, allowAllAuthz(s.T()),
		newProjectOUValidatorMock(s.T()), true)
	s.Require().NoError(validateDefinitionWrapper(dto, nil, nil, svc))
	s.Equal("sys-ou", dto.OUID,
		"a declarative definition in a project without an organization unit is in the system one")

	withoutProject, err := parseToDefinitionDTO([]byte("id: def-q\nhandle: pid-q\nvct: urn:pid\nouId: sys-ou\n" +
		testIssuersYAML))
	s.Require().NoError(err)
	s.Require().ErrorContains(validateDefinitionWrapper(withoutProject, nil, nil, svc),
		"missing the required projectId")
}

func (s *DefinitionExporterTestSuite) TestDeclarativeInAProjectWhenTheSystemOUCannotBeRead() {
	dto, err := parseToDefinitionDTO([]byte("id: def-s\nhandle: pid-s\nvct: urn:pid\nprojectId: proj-1\n" +
		testIssuersYAML))
	s.Require().NoError(err)

	ouMock := oumock.NewOrganizationUnitServiceInterfaceMock(s.T())
	ouMock.EXPECT().GetSystemOUID(mock.Anything).Return("", &tidcommon.InternalServerError)
	svc := newServiceForTest(s.T(), newDefinitionStoreInterfaceMock(s.T()), ouMock, allowAllAuthz(s.T()),
		newProjectOUValidatorMock(s.T()), true)
	s.Require().ErrorContains(validateDefinitionWrapper(dto, nil, nil, svc), "in the system organization unit")
}

func (s *DefinitionExporterTestSuite) TestValidateDefinitionWrapperChecksTrustedIssuers() {
	idps := idpmock.NewIDPServiceInterfaceMock(s.T())
	idps.EXPECT().GetIdentityProvider(mock.Anything, "issuer-1").Return(newTestIssuer("issuer-1", "ou-1", "sub"), nil)
	idps.EXPECT().GetIdentityProvider(mock.Anything, "missing").Return(nil, &idp.ErrorIDPNotFound)
	sharingSvc := sharingmock.NewSharingServiceInterfaceMock(s.T())
	sharingSvc.EXPECT().IsSharedWith(mock.Anything, connection.ConnectionSharingType, "issuer-1", "ou-2").
		Return(false, nil)
	svc := newIssuerService(s.T(), idps, sharingSvc)

	valid := &PresentationDefinitionDTO{ID: "pd-1", Handle: "h", VCT: "v", OUID: "ou-1", TrustedIssuers: testIssuers}
	s.Require().NoError(validateDefinitionWrapper(valid, nil, nil, svc))

	unknown := &PresentationDefinitionDTO{
		ID: "pd-2", Handle: "h2", VCT: "v", OUID: "ou-1", TrustedIssuers: []string{"missing"},
	}
	err := validateDefinitionWrapper(unknown, nil, nil, svc)
	s.Require().Error(err)
	s.Contains(err.Error(), ErrorDefinitionInvalidTrustedIssuer.Error.DefaultValue)
	s.Contains(err.Error(), "'missing'")

	otherOU := &PresentationDefinitionDTO{
		ID: "pd-3", Handle: "h3", VCT: "v", OUID: "ou-2", TrustedIssuers: testIssuers,
	}
	s.Error(validateDefinitionWrapper(otherOU, nil, nil, svc))
}
