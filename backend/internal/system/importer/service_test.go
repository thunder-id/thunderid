// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package importer

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	authzdetailmgt "github.com/thunder-id/thunderid/internal/authzdetail/mgt"

	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	"github.com/thunder-id/thunderid/internal/agent"
	agentmodel "github.com/thunder-id/thunderid/internal/agent/model"
	"github.com/thunder-id/thunderid/internal/application"
	"github.com/thunder-id/thunderid/internal/application/model"
	"github.com/thunder-id/thunderid/internal/connection"
	"github.com/thunder-id/thunderid/internal/connection/authzenpdp"
	"github.com/thunder-id/thunderid/internal/connection/httpconnection"
	layoutmgt "github.com/thunder-id/thunderid/internal/design/layout/mgt"
	thememgt "github.com/thunder-id/thunderid/internal/design/theme/mgt"
	"github.com/thunder-id/thunderid/internal/entitytype"
	flowmgt "github.com/thunder-id/thunderid/internal/flow/mgt"
	"github.com/thunder-id/thunderid/internal/gateway"
	"github.com/thunder-id/thunderid/internal/group"
	"github.com/thunder-id/thunderid/internal/idp"
	"github.com/thunder-id/thunderid/internal/notification"
	ncommon "github.com/thunder-id/thunderid/internal/notification/common"
	"github.com/thunder-id/thunderid/internal/notificationtemplate"
	"github.com/thunder-id/thunderid/internal/ou"
	"github.com/thunder-id/thunderid/internal/resource"
	"github.com/thunder-id/thunderid/internal/role"
	"github.com/thunder-id/thunderid/internal/sharing"
	"github.com/thunder-id/thunderid/internal/system/cmodels"
	"github.com/thunder-id/thunderid/internal/system/config"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/kmprovider/defaultkm"
	"github.com/thunder-id/thunderid/internal/system/outboundauth"
	"github.com/thunder-id/thunderid/internal/system/projectscope"
	"github.com/thunder-id/thunderid/internal/user"
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
)

// testCryptoKey is the shared key used so secret property encryption works in tests
// that round-trip a connection with a secret field through the declarative parser.
const testCryptoKey = "0579f866ac7c9273580d0ff163fa01a7b2401a7ff3ddc3e3b14ae3136fa6025e"

// TestMain wires cmodels' package-level config crypto provider once for the whole test
// binary, so secret Property encryption works regardless of which test's setup last
// reset the server runtime.
func TestMain(m *testing.M) {
	config.ResetServerRuntime()
	if err := config.InitializeServerRuntime("/tmp/test", &config.Config{
		Crypto: config.CryptoConfig{Encryption: engineconfig.EncryptionConfig{Key: testCryptoKey}},
	}); err != nil {
		fmt.Fprintf(os.Stderr, "failed to initialize server runtime: %v\n", err)
		os.Exit(1)
	}
	_, cfgCryptoSvc, err := defaultkm.Initialize(nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to initialize default crypto provider: %v\n", err)
		os.Exit(1)
	}
	cmodels.SetConfigCryptoProvider(cfgCryptoSvc)
	config.ResetServerRuntime()
	os.Exit(m.Run())
}

func boolPtr(v bool) *bool {
	return &v
}

func updateOUCommon(existing map[string]ou.OrganizationUnit, updated *[]ou.OrganizationUnitRequest,
	id string, request ou.OrganizationUnitRequest) (ou.OrganizationUnit, *tidcommon.ServiceError) {
	if _, ok := existing[id]; !ok {
		return ou.OrganizationUnit{}, &tidcommon.ServiceError{
			Type:  tidcommon.ClientErrorType,
			Code:  "OU-1003",
			Error: tidcommon.I18nMessage{DefaultValue: "not found"},
		}
	}
	*updated = append(*updated, request)
	result := ou.OrganizationUnit{
		ID:              id,
		Handle:          request.Handle,
		Name:            request.Name,
		Description:     request.Description,
		Parent:          request.Parent,
		ThemeID:         request.ThemeID,
		LayoutID:        request.LayoutID,
		LogoURL:         request.LogoURL,
		TosURI:          request.TosURI,
		PolicyURI:       request.PolicyURI,
		CookiePolicyURI: request.CookiePolicyURI,
	}
	existing[id] = result
	return result, nil
}

type fakeApplicationService struct {
	created  []*model.ApplicationDTO
	updated  []*model.ApplicationDTO
	existing map[string]*providers.Application
	// sequence records each mutation in the order it arrived. Resources are stored by id, so a
	// create and a delete of two different ids both succeed whichever way round they run; the
	// sequence is what shows which actually went first.
	sequence []string
	// updateAttempts records each update asked for, by application, whether it succeeded or not.
	updateAttempts []string
	// getErr and updateErr, when set, are what GetApplication and UpdateApplication fail with.
	getErr    *tidcommon.ServiceError
	updateErr *tidcommon.ServiceError
}

func (f *fakeApplicationService) CreateApplication(
	_ context.Context, app *model.ApplicationDTO,
) (*model.ApplicationDTO, *tidcommon.ServiceError) {
	if app.ID == "" {
		app.ID = "generated-app-id"
	}
	f.created = append(f.created, app)
	if f.existing == nil {
		f.existing = map[string]*providers.Application{}
	}
	f.existing[app.ID] = &providers.Application{ID: app.ID, Name: app.Name}
	f.sequence = append(f.sequence, "create:"+app.ID)
	return app, nil
}

func (f *fakeApplicationService) ValidateApplication(
	_ context.Context, _ *model.ApplicationDTO,
) (*model.ApplicationProcessedDTO, *providers.InboundAuthConfigWithSecret, *tidcommon.ServiceError) {
	return nil, nil, nil
}

func (f *fakeApplicationService) GetApplicationList(
	_ context.Context, _ map[string]interface{},
) (*model.ApplicationListResponse, *tidcommon.ServiceError) {
	return nil, nil
}

func (f *fakeApplicationService) GetOAuthApplication(
	_ context.Context, _ string,
) (*providers.OAuthClient, *tidcommon.ServiceError) {
	return nil, nil
}

func (f *fakeApplicationService) GetApplication(
	_ context.Context, appID string,
) (*providers.Application, *tidcommon.ServiceError) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	if app, ok := f.existing[appID]; ok {
		return app, nil
	}
	return nil, &tidcommon.ServiceError{
		Type:  tidcommon.ClientErrorType,
		Code:  application.ErrorApplicationNotFound.Code,
		Error: tidcommon.I18nMessage{DefaultValue: "not found"},
	}
}

func (f *fakeApplicationService) UpdateApplication(
	_ context.Context, appID string, app *model.ApplicationDTO,
) (*model.ApplicationDTO, *tidcommon.ServiceError) {
	f.updateAttempts = append(f.updateAttempts, appID)
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	if _, ok := f.existing[appID]; !ok {
		return nil, &tidcommon.ServiceError{
			Type:  tidcommon.ClientErrorType,
			Code:  application.ErrorApplicationNotFound.Code,
			Error: tidcommon.I18nMessage{DefaultValue: "not found"},
		}
	}
	app.ID = appID
	f.updated = append(f.updated, app)
	// An update never moves an application between organization units, so the stored owner stays
	// as it was however the document names it.
	f.existing[appID] = &providers.Application{ID: app.ID, Name: app.Name, OUID: f.existing[appID].OUID}
	f.sequence = append(f.sequence, "update:"+appID)
	return app, nil
}

func (f *fakeApplicationService) DeleteApplication(_ context.Context, appID string) *tidcommon.ServiceError {
	if _, ok := f.existing[appID]; !ok {
		return &application.ErrorApplicationNotFound
	}
	delete(f.existing, appID)
	f.sequence = append(f.sequence, "delete:"+appID)
	return nil
}

type fakeIDPService struct {
	created   []*providers.IDPDTO
	updated   []*providers.IDPDTO
	byID      map[string]*providers.IDPDTO
	byName    map[string]*providers.IDPDTO
	updateErr *tidcommon.ServiceError
	getErr    *tidcommon.ServiceError
}

func (f *fakeIDPService) ResolveIdentityProviderOU(context.Context, *providers.IDPDTO) *tidcommon.ServiceError {
	return nil
}

type fakeAuthZENPDPService struct {
	created *authzenpdp.AuthZENPDPConnection
}

func (f *fakeAuthZENPDPService) ResolveConnectionOU(
	context.Context, *authzenpdp.AuthZENPDPConnection,
) *tidcommon.ServiceError {
	return nil
}

func (f *fakeAuthZENPDPService) CreateAuthZENPDPConnection(
	_ context.Context,
	request authzenpdp.ConnectionRequest,
) (*authzenpdp.AuthZENPDPConnection, *tidcommon.ServiceError) {
	if f.created != nil {
		return f.created, nil
	}
	return &authzenpdp.AuthZENPDPConnection{ID: request.ID, Name: request.Name}, nil
}

func (f *fakeAuthZENPDPService) GetAuthZENPDP(
	_ context.Context, _ string,
) (*authzenpdp.AuthZENPDPConnection, *tidcommon.ServiceError) {
	return nil, nil
}

func (f *fakeAuthZENPDPService) UpdateAuthZENPDPConnection(
	_ context.Context,
	id string,
	request authzenpdp.ConnectionRequest,
) (*authzenpdp.AuthZENPDPConnection, *tidcommon.ServiceError) {
	return &authzenpdp.AuthZENPDPConnection{ID: id, Name: request.Name}, nil
}

func (f *fakeIDPService) CreateIdentityProvider(
	_ context.Context, idpDTO *providers.IDPDTO,
) (*providers.IDPDTO, *tidcommon.ServiceError) {
	if idpDTO.ID == "" {
		idpDTO.ID = "generated-idp-id"
	}
	f.created = append(f.created, idpDTO)
	f.byID[idpDTO.ID] = idpDTO
	f.byName[idpDTO.Name] = idpDTO
	return idpDTO, nil
}

func (f *fakeIDPService) GetIdentityProvider(
	_ context.Context, idpID string,
) (*providers.IDPDTO, *tidcommon.ServiceError) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	if v, ok := f.byID[idpID]; ok {
		return v, nil
	}
	return nil, &tidcommon.ServiceError{
		Type:  tidcommon.ClientErrorType,
		Code:  "IDP-1001",
		Error: tidcommon.I18nMessage{DefaultValue: "not found"},
	}
}

func (f *fakeIDPService) GetIdentityProviderByName(
	_ context.Context, name string,
) (*providers.IDPDTO, *tidcommon.ServiceError) {
	if v, ok := f.byName[name]; ok {
		return v, nil
	}
	return nil, &tidcommon.ServiceError{
		Type:  tidcommon.ClientErrorType,
		Code:  "IDP-1001",
		Error: tidcommon.I18nMessage{DefaultValue: "not found"},
	}
}

func (f *fakeIDPService) UpdateIdentityProvider(
	_ context.Context, idpID string, idpDTO *providers.IDPDTO,
) (*providers.IDPDTO, *tidcommon.ServiceError) {
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	if _, ok := f.byID[idpID]; !ok {
		return nil, &tidcommon.ServiceError{
			Type:  tidcommon.ClientErrorType,
			Code:  "IDP-1001",
			Error: tidcommon.I18nMessage{DefaultValue: "not found"},
		}
	}
	idpDTO.ID = idpID
	f.updated = append(f.updated, idpDTO)
	f.byID[idpID] = idpDTO
	f.byName[idpDTO.Name] = idpDTO
	return idpDTO, nil
}

// fakeSenderService is a minimal senderAdapter fake. updateErr/createErr let a test force a
// specific failure (e.g. notification.ErrorSenderNotFound to exercise the upsert-fallback path).
type fakeSenderService struct {
	created   []ncommon.NotificationSenderDTO
	updated   []ncommon.NotificationSenderDTO
	byID      map[string]*ncommon.NotificationSenderDTO
	updateErr *tidcommon.ServiceError
	createErr *tidcommon.ServiceError
	getErr    *tidcommon.ServiceError
}

func (f *fakeSenderService) ResolveSenderOU(context.Context, *ncommon.NotificationSenderDTO) *tidcommon.ServiceError {
	return nil
}

func (f *fakeSenderService) CreateSender(
	_ context.Context, sender ncommon.NotificationSenderDTO,
) (*ncommon.NotificationSenderDTO, *tidcommon.ServiceError) {
	if f.createErr != nil {
		return nil, f.createErr
	}
	if sender.ID == "" {
		sender.ID = "generated-sender-id"
	}
	f.created = append(f.created, sender)
	f.byID[sender.ID] = &sender
	return &sender, nil
}

func (f *fakeSenderService) GetSender(
	_ context.Context, id string,
) (*ncommon.NotificationSenderDTO, *tidcommon.ServiceError) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	if v, ok := f.byID[id]; ok {
		return v, nil
	}
	return nil, &notification.ErrorSenderNotFound
}

func (f *fakeSenderService) UpdateSender(
	_ context.Context, id string, sender ncommon.NotificationSenderDTO,
) (*ncommon.NotificationSenderDTO, *tidcommon.ServiceError) {
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	if _, ok := f.byID[id]; !ok {
		return nil, &notification.ErrorSenderNotFound
	}
	sender.ID = id
	f.updated = append(f.updated, sender)
	f.byID[id] = &sender
	return &sender, nil
}

type fakeFlowService struct {
	created    []*flowmgt.FlowDefinition
	updated    []*flowmgt.FlowDefinition
	byID       map[string]*providers.CompleteFlowDefinition
	byKey      map[string]*providers.CompleteFlowDefinition
	ouIDByPath map[string]string
	sharingErr *tidcommon.ServiceError
	// missingProject makes ResolveFlowOU refuse a flow that names a project, as a project not yet created is.
	missingProject bool
	// unmanagedProject makes ResolveFlowOU refuse a flow that names a project, as a project that does not
	// manage flows is.
	unmanagedProject bool
	// getErr, when set, is what GetFlow fails with for a flow the fake holds.
	getErr  *tidcommon.ServiceError
	deleted []string
	// refused records each create and update the fake refused, as the audited service would record it.
	refused []string
	// withSharing records the policies each update that came with them carried, and updateSharingErr refuses them.
	withSharing      [][]sharing.PolicyRequest
	updateSharingErr *tidcommon.ServiceError
	// updateCheck, when set, runs as an update starts and refuses it with what it returns, as the real service
	// does when a policy the flow holds no longer fits the new definition.
	updateCheck func() *tidcommon.ServiceError
	// valuesSet records the values each unit was given, in order, and valuesErr refuses them.
	valuesSet []flowmgt.SetVariablesRequest
	valuesErr *tidcommon.ServiceError
}

type fakeThemeService struct {
	created  []thememgt.CreateThemeRequestWithID
	updated  []thememgt.UpdateThemeRequest
	byID     map[string]*thememgt.Theme
	byHandle map[string]*thememgt.Theme
}

func (f *fakeThemeService) CreateTheme(_ context.Context,
	theme thememgt.CreateThemeRequestWithID,
) (*thememgt.Theme, *tidcommon.ServiceError) {
	id := theme.ID
	if id == "" {
		id = "generated-theme-id"
	}

	created := &thememgt.Theme{
		ID:          id,
		Handle:      theme.Handle,
		DisplayName: theme.DisplayName,
		Description: theme.Description,
		Theme:       theme.Theme,
	}
	f.created = append(f.created, theme)
	if f.byID == nil {
		f.byID = map[string]*thememgt.Theme{}
	}
	if f.byHandle == nil {
		f.byHandle = map[string]*thememgt.Theme{}
	}
	f.byID[created.ID] = created
	f.byHandle[created.Handle] = created
	return created, nil
}

func (f *fakeThemeService) GetTheme(_ context.Context, id string) (*thememgt.Theme, *tidcommon.ServiceError) {
	if existing, ok := f.byID[id]; ok {
		return existing, nil
	}

	return nil, &tidcommon.ServiceError{
		Type:  tidcommon.ClientErrorType,
		Code:  "THM-1003",
		Error: tidcommon.I18nMessage{DefaultValue: "not found"},
	}
}

func (f *fakeThemeService) UpdateTheme(_ context.Context,
	id string, theme thememgt.UpdateThemeRequest,
) (*thememgt.Theme, *tidcommon.ServiceError) {
	if _, ok := f.byID[id]; !ok {
		return nil, &tidcommon.ServiceError{
			Type:  tidcommon.ClientErrorType,
			Code:  "THM-1003",
			Error: tidcommon.I18nMessage{DefaultValue: "not found"},
		}
	}

	updated := &thememgt.Theme{
		ID:          id,
		Handle:      theme.Handle,
		DisplayName: theme.DisplayName,
		Description: theme.Description,
		Theme:       theme.Theme,
	}
	f.updated = append(f.updated, theme)
	f.byID[id] = updated
	f.byHandle[updated.Handle] = updated
	return updated, nil
}

type fakeLayoutService struct {
	created   []layoutmgt.CreateLayoutRequestWithID
	updated   []layoutmgt.UpdateLayoutRequest
	byID      map[string]*layoutmgt.Layout
	byHandle  map[string]*layoutmgt.Layout
	createErr *tidcommon.ServiceError
	updateErr *tidcommon.ServiceError
}

func layoutNotFoundErr() *tidcommon.ServiceError {
	return &tidcommon.ServiceError{
		Type:  tidcommon.ClientErrorType,
		Code:  layoutmgt.ErrorLayoutNotFound.Code,
		Error: tidcommon.I18nMessage{DefaultValue: "not found"},
	}
}

func (f *fakeLayoutService) CreateLayout(_ context.Context,
	layout layoutmgt.CreateLayoutRequestWithID,
) (*layoutmgt.Layout, *tidcommon.ServiceError) {
	if f.createErr != nil {
		return nil, f.createErr
	}

	id := layout.ID
	if id == "" {
		id = "generated-layout-id"
	}

	created := &layoutmgt.Layout{
		ID:          id,
		Handle:      layout.Handle,
		DisplayName: layout.DisplayName,
		Description: layout.Description,
		Layout:      layout.Layout,
	}
	f.created = append(f.created, layout)
	if f.byID == nil {
		f.byID = map[string]*layoutmgt.Layout{}
	}
	if f.byHandle == nil {
		f.byHandle = map[string]*layoutmgt.Layout{}
	}
	f.byID[created.ID] = created
	f.byHandle[created.Handle] = created
	return created, nil
}

func (f *fakeLayoutService) GetLayout(_ context.Context, id string) (*layoutmgt.Layout, *tidcommon.ServiceError) {
	if existing, ok := f.byID[id]; ok {
		return existing, nil
	}

	return nil, layoutNotFoundErr()
}

func (f *fakeLayoutService) UpdateLayout(_ context.Context,
	id string, layout layoutmgt.UpdateLayoutRequest,
) (*layoutmgt.Layout, *tidcommon.ServiceError) {
	if f.updateErr != nil {
		return nil, f.updateErr
	}

	if _, ok := f.byID[id]; !ok {
		return nil, layoutNotFoundErr()
	}

	updated := &layoutmgt.Layout{
		ID:          id,
		Handle:      layout.Handle,
		DisplayName: layout.DisplayName,
		Description: layout.Description,
		Layout:      layout.Layout,
	}
	f.updated = append(f.updated, layout)
	f.byID[id] = updated
	f.byHandle[updated.Handle] = updated
	return updated, nil
}

type fakeEntityTypeService struct {
	created          []entitytype.CreateEntityTypeRequestWithID
	updated          []entitytype.UpdateEntityTypeRequest
	updateAttempts   []string
	createCategories []entitytype.TypeCategory
	byID             map[string]*entitytype.EntityType
	byHandle         map[string]*entitytype.EntityType
	getErr           *tidcommon.ServiceError
	// handleErr, when set, is what GetEntityTypeByHandle fails with.
	handleErr *tidcommon.ServiceError
}

func (f *fakeEntityTypeService) CreateEntityType(
	_ context.Context, category entitytype.TypeCategory, request entitytype.CreateEntityTypeRequestWithID,
) (*entitytype.EntityType, *tidcommon.ServiceError) {
	id := request.ID
	if id == "" {
		id = "generated-entity-type-id"
	}
	created := &entitytype.EntityType{
		ID:                    id,
		Handle:                request.Handle,
		DisplayName:           request.DisplayName,
		OUID:                  request.OUID,
		AllowSelfRegistration: request.AllowSelfRegistration,
		SystemAttributes:      request.SystemAttributes,
		Schema:                request.Schema,
	}
	f.created = append(f.created, request)
	f.createCategories = append(f.createCategories, category)
	if f.byID == nil {
		f.byID = map[string]*entitytype.EntityType{}
	}
	if f.byHandle == nil {
		f.byHandle = map[string]*entitytype.EntityType{}
	}
	f.byID[created.ID] = created
	f.byHandle[created.Handle] = created
	return created, nil
}

func (f *fakeEntityTypeService) GetEntityType(
	_ context.Context, _ entitytype.TypeCategory, schemaID string, _ bool,
) (*entitytype.EntityType, *tidcommon.ServiceError) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	if existing, ok := f.byID[schemaID]; ok {
		return existing, nil
	}

	return nil, &tidcommon.ServiceError{
		Type:  tidcommon.ClientErrorType,
		Code:  "USRS-1002",
		Error: tidcommon.I18nMessage{DefaultValue: "not found"},
	}
}

func (f *fakeEntityTypeService) GetEntityTypeByHandle(
	_ context.Context, _ entitytype.TypeCategory, handle string,
) (*entitytype.EntityType, *tidcommon.ServiceError) {
	if f.handleErr != nil {
		return nil, f.handleErr
	}
	if existing, ok := f.byHandle[handle]; ok {
		return existing, nil
	}

	return nil, &tidcommon.ServiceError{
		Type:  tidcommon.ClientErrorType,
		Code:  "USRS-1002",
		Error: tidcommon.I18nMessage{DefaultValue: "not found"},
	}
}

func (f *fakeEntityTypeService) UpdateEntityType(
	_ context.Context, _ entitytype.TypeCategory, schemaID string, request entitytype.UpdateEntityTypeRequest,
) (*entitytype.EntityType, *tidcommon.ServiceError) {
	f.updateAttempts = append(f.updateAttempts, schemaID)
	if _, ok := f.byID[schemaID]; !ok {
		return nil, &tidcommon.ServiceError{
			Type:  tidcommon.ClientErrorType,
			Code:  "USRS-1002",
			Error: tidcommon.I18nMessage{DefaultValue: "not found"},
		}
	}

	updated := &entitytype.EntityType{
		ID:                    schemaID,
		Handle:                request.Handle,
		DisplayName:           request.DisplayName,
		OUID:                  request.OUID,
		AllowSelfRegistration: request.AllowSelfRegistration,
		SystemAttributes:      request.SystemAttributes,
		Schema:                request.Schema,
	}
	f.updated = append(f.updated, request)
	f.byID[schemaID] = updated
	f.byHandle[updated.Handle] = updated
	return updated, nil
}

type fakeOUService struct {
	created  []ou.OrganizationUnitRequestWithID
	updated  []ou.OrganizationUnitRequest
	existing map[string]ou.OrganizationUnit
	// updateAttempts counts every update called, including one of a unit that does not exist.
	updateAttempts int
}

func (f *fakeOUService) CreateOrganizationUnit(
	_ context.Context, request ou.OrganizationUnitRequestWithID,
) (ou.OrganizationUnit, *tidcommon.ServiceError) {
	id := request.ID
	if id == "" {
		id = "generated-ou-id"
	}

	created := ou.OrganizationUnit{
		ID:              id,
		Handle:          request.Handle,
		Name:            request.Name,
		Description:     request.Description,
		Parent:          request.Parent,
		ThemeID:         request.ThemeID,
		LayoutID:        request.LayoutID,
		LogoURL:         request.LogoURL,
		TosURI:          request.TosURI,
		PolicyURI:       request.PolicyURI,
		CookiePolicyURI: request.CookiePolicyURI,
	}
	f.created = append(f.created, request)
	if f.existing == nil {
		f.existing = map[string]ou.OrganizationUnit{}
	}
	f.existing[created.ID] = created
	return created, nil
}

func (f *fakeOUService) GetOrganizationUnit(
	_ context.Context, id string,
) (ou.OrganizationUnit, *tidcommon.ServiceError) {
	if existing, ok := f.existing[id]; ok {
		return existing, nil
	}

	return ou.OrganizationUnit{}, &tidcommon.ServiceError{
		Type:  tidcommon.ClientErrorType,
		Code:  "OU-1003",
		Error: tidcommon.I18nMessage{DefaultValue: "not found"},
	}
}

func (f *fakeOUService) GetOrganizationUnitByPath(
	_ context.Context, handlePath string,
) (ou.OrganizationUnit, *tidcommon.ServiceError) {
	for _, existing := range f.existing {
		if existing.Handle == handlePath {
			return existing, nil
		}
	}

	return ou.OrganizationUnit{}, &tidcommon.ServiceError{
		Type:  tidcommon.ClientErrorType,
		Code:  "OU-1003",
		Error: tidcommon.I18nMessage{DefaultValue: "not found"},
	}
}

func (f *fakeOUService) UpdateOrganizationUnit(
	_ context.Context, id string, request ou.OrganizationUnitRequestWithID,
) (ou.OrganizationUnit, *tidcommon.ServiceError) {
	f.updateAttempts++
	updateReq := ou.OrganizationUnitRequest{
		Handle:          request.Handle,
		Name:            request.Name,
		Description:     request.Description,
		Parent:          request.Parent,
		ThemeID:         request.ThemeID,
		LayoutID:        request.LayoutID,
		LogoURL:         request.LogoURL,
		TosURI:          request.TosURI,
		PolicyURI:       request.PolicyURI,
		CookiePolicyURI: request.CookiePolicyURI,
	}
	return updateOUCommon(f.existing, &f.updated, id, updateReq)
}

type fakeRoleService struct {
	created   []role.RoleCreationDetail
	updated   []role.RoleUpdateDetail
	deleted   []string
	deleteErr *tidcommon.ServiceError
}

func (f *fakeRoleService) CreateRole(
	_ context.Context, req role.RoleCreationDetail,
) (*role.RoleWithPermissionsAndAssignments, *tidcommon.ServiceError) {
	f.created = append(f.created, req)
	return &role.RoleWithPermissionsAndAssignments{ID: "role-1", Name: req.Name, OUID: req.OUID}, nil
}

func (f *fakeRoleService) GetRoleWithPermissions(
	_ context.Context, id string,
) (*role.RoleWithPermissions, *tidcommon.ServiceError) {
	if id == "role-1" {
		return &role.RoleWithPermissions{ID: id, Name: "role"}, nil
	}

	return nil, &role.ErrorRoleNotFound
}

func (f *fakeRoleService) UpdateRoleWithPermissions(
	_ context.Context, _ string, req role.RoleUpdateDetail,
) (*role.RoleWithPermissions, *tidcommon.ServiceError) {
	f.updated = append(f.updated, req)
	return &role.RoleWithPermissions{ID: "role-1", Name: req.Name, OUID: req.OUID}, nil
}

type fakeRoleAssignmentService struct {
	assignments   []role.RoleAssignment
	assignmentErr *tidcommon.ServiceError
	removals      []roleAssignmentRemoval
	removalErr    *tidcommon.ServiceError
	held          []role.RoleAssignmentWithDisplay
	lookupErr     *tidcommon.ServiceError
	// refused refuses taking off an assignee assigned in the organization unit, as the role service would.
	refused map[string]*tidcommon.ServiceError
}

// roleAssignmentRemoval is one call taking assignees off a role in an organization unit.
type roleAssignmentRemoval struct {
	roleID      string
	ouID        string
	assignments []role.RoleAssignment
}

func (f *fakeRoleAssignmentService) AddAssigneesToRoles(
	_ context.Context, assignments []role.RoleAssignment, _ []string,
) *tidcommon.ServiceError {
	if f.assignmentErr != nil {
		return f.assignmentErr
	}
	f.assignments = append(f.assignments, assignments...)
	return nil
}

// ResolveAssignmentOUs places an assignment that names no unit in "owner-ou".
func (f *fakeRoleAssignmentService) ResolveAssignmentOUs(
	_ context.Context, assignments []role.RoleAssignment,
) ([]role.RoleAssignment, *tidcommon.ServiceError) {
	resolved := make([]role.RoleAssignment, len(assignments))
	for i, a := range assignments {
		if a.OUID == "" {
			a.OUID = "owner-ou"
		}
		resolved[i] = a
	}
	return resolved, nil
}

type fakeGroupService struct {
	created   []group.CreateGroupRequest
	members   []group.Member
	memberErr *tidcommon.ServiceError
	removed   []group.Member
	removeErr *tidcommon.ServiceError
	held      []group.Member
	lookupErr *tidcommon.ServiceError
}

func (f *fakeGroupService) CreateGroup(
	_ context.Context, req group.CreateGroupRequest,
) (*group.Group, *tidcommon.ServiceError) {
	id := req.ID
	if id == "" {
		id = "generated-group-id"
	}
	f.created = append(f.created, req)
	return &group.Group{ID: id, Name: req.Name}, nil
}

func (f *fakeGroupService) GetGroup(
	_ context.Context, id string, _ bool,
) (*group.Group, *tidcommon.ServiceError) {
	if id == "group-1" {
		return &group.Group{ID: id, Name: "Admins"}, nil
	}
	return nil, &tidcommon.ServiceError{
		Type:  tidcommon.ClientErrorType,
		Code:  group.ErrorGroupNotFound.Code,
		Error: tidcommon.I18nMessage{DefaultValue: "not found"},
	}
}

func (f *fakeGroupService) UpdateGroup(
	_ context.Context, id string, req group.UpdateGroupRequest,
) (*group.Group, *tidcommon.ServiceError) {
	return &group.Group{ID: id, Name: req.Name}, nil
}

func (f *fakeGroupService) AddGroupMembers(
	_ context.Context, _ string, members []group.Member,
) (*group.Group, *tidcommon.ServiceError) {
	if f.memberErr != nil {
		return nil, f.memberErr
	}
	f.members = append(f.members, members...)
	return &group.Group{}, nil
}

type fakeUserService struct {
	created                     []*providers.User
	updateCredentialsShouldFail bool
	deleted                     []string
	// credentialUpdates records each credential update, by user.
	credentialUpdates []string
	// existing names the users GetUser finds, and getErr, when set, is what GetUser fails with instead.
	existing map[string]bool
	getErr   *tidcommon.ServiceError
	// updated records each user update, by user.
	updated []string
}

func (f *fakeUserService) CreateUser(
	_ context.Context, u *providers.User,
) (*providers.User, *tidcommon.ServiceError) {
	id := u.ID
	if id == "" {
		id = "generated-user-id"
	}
	created := *u
	created.ID = id
	f.created = append(f.created, &created)
	return &created, nil
}

func (f *fakeUserService) GetUser(
	_ context.Context, userID string, _ bool,
) (*providers.User, *tidcommon.ServiceError) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	if f.existing[userID] {
		return &providers.User{ID: userID}, nil
	}
	return nil, &tidcommon.ServiceError{
		Type:  tidcommon.ClientErrorType,
		Code:  "USR-1003",
		Error: tidcommon.I18nMessage{DefaultValue: "not found"},
	}
}

func (f *fakeUserService) UpdateUser(
	_ context.Context, userID string, u *providers.User,
) (*providers.User, *tidcommon.ServiceError) {
	f.updated = append(f.updated, userID)
	updated := *u
	updated.ID = userID
	return &updated, nil
}

func (f *fakeUserService) DeleteUser(_ context.Context, userID string) *tidcommon.ServiceError {
	f.deleted = append(f.deleted, userID)
	return nil
}

func (f *fakeUserService) UpdateUserCredentials(
	_ context.Context, userID string, _ json.RawMessage,
) *tidcommon.ServiceError {
	f.credentialUpdates = append(f.credentialUpdates, userID)
	if f.updateCredentialsShouldFail {
		return &tidcommon.ServiceError{
			Type:  tidcommon.ClientErrorType,
			Code:  "USR-2001",
			Error: tidcommon.I18nMessage{DefaultValue: "bad credentials"},
		}
	}

	return nil
}

func (f *fakeFlowService) CreateFlow(
	_ context.Context, flowDef *flowmgt.FlowDefinition,
) (*providers.CompleteFlowDefinition, *tidcommon.ServiceError) {
	if _, ok := f.byKey[string(flowDef.FlowType)+":"+flowDef.Handle]; ok {
		f.refused = append(f.refused, "create:"+flowDef.Handle)
		return nil, &tidcommon.ServiceError{
			Type:  tidcommon.ClientErrorType,
			Code:  "FLM-1013",
			Error: tidcommon.I18nMessage{DefaultValue: "Duplicate flow handle"},
		}
	}

	id := flowDef.ID
	if id == "" {
		id = "generated-flow-id"
	}
	created := &providers.CompleteFlowDefinition{
		ID:       id,
		Handle:   flowDef.Handle,
		Name:     flowDef.Name,
		FlowType: flowDef.FlowType,
		Nodes:    flowDef.Nodes,
		OUID:     flowDef.OUID,
	}
	f.created = append(f.created, flowDef)
	f.byID[id] = created
	f.byKey[string(flowDef.FlowType)+":"+flowDef.Handle] = created
	return created, nil
}

func (f *fakeFlowService) GetFlow(
	_ context.Context, flowID string,
) (*providers.CompleteFlowDefinition, *tidcommon.ServiceError) {
	if v, ok := f.byID[flowID]; ok {
		if f.getErr != nil {
			return nil, f.getErr
		}
		return v, nil
	}
	return nil, &tidcommon.ServiceError{
		Type:  tidcommon.ClientErrorType,
		Code:  "FLM-1003",
		Error: tidcommon.I18nMessage{DefaultValue: "not found"},
	}
}

func (f *fakeFlowService) GetFlowByHandle(
	_ context.Context, handle string, flowType providers.FlowType,
) (*providers.CompleteFlowDefinition, *tidcommon.ServiceError) {
	if v, ok := f.byKey[string(flowType)+":"+handle]; ok {
		return v, nil
	}
	return nil, &tidcommon.ServiceError{
		Type:  tidcommon.ClientErrorType,
		Code:  "FLM-1003",
		Error: tidcommon.I18nMessage{DefaultValue: "not found"},
	}
}

func (f *fakeFlowService) UpdateFlow(
	_ context.Context, flowID string, flowDef *flowmgt.FlowDefinition,
) (*providers.CompleteFlowDefinition, *tidcommon.ServiceError) {
	if f.updateCheck != nil {
		if svcErr := f.updateCheck(); svcErr != nil {
			f.refused = append(f.refused, "update:"+flowID)
			return nil, svcErr
		}
	}
	if _, ok := f.byID[flowID]; !ok {
		f.refused = append(f.refused, "update:"+flowID)
		return nil, &tidcommon.ServiceError{
			Type:  tidcommon.ClientErrorType,
			Code:  "FLM-1003",
			Error: tidcommon.I18nMessage{DefaultValue: "not found"},
		}
	}
	updated := &providers.CompleteFlowDefinition{
		ID:       flowID,
		Handle:   flowDef.Handle,
		Name:     flowDef.Name,
		FlowType: flowDef.FlowType,
		Nodes:    flowDef.Nodes,
		OUID:     f.byID[flowID].OUID,
	}
	f.updated = append(f.updated, flowDef)
	f.byID[flowID] = updated
	f.byKey[string(flowDef.FlowType)+":"+flowDef.Handle] = updated
	return updated, nil
}

func (f *fakeFlowService) UpdateFlowWithSharing(
	ctx context.Context, flowID string, flowDef *flowmgt.FlowDefinition, policies []sharing.PolicyRequest,
) (*providers.CompleteFlowDefinition, *tidcommon.ServiceError) {
	if f.updateSharingErr != nil {
		return nil, f.updateSharingErr
	}
	f.withSharing = append(f.withSharing, policies)
	return f.UpdateFlow(ctx, flowID, flowDef)
}

func (f *fakeFlowService) ValidateSharingPolicies(
	_ context.Context, _ string, _ []sharing.PolicyRequest,
) *tidcommon.ServiceError {
	return f.sharingErr
}

func (f *fakeFlowService) SetVariables(
	_ context.Context, _, _ string, req flowmgt.SetVariablesRequest,
) (*flowmgt.VariablesResponse, *tidcommon.ServiceError) {
	if f.valuesErr != nil {
		return nil, f.valuesErr
	}
	f.valuesSet = append(f.valuesSet, req)
	return &flowmgt.VariablesResponse{Values: req.Values}, nil
}

func (f *fakeFlowService) ResolveFlowOU(_ context.Context, flowDef *flowmgt.FlowDefinition) *tidcommon.ServiceError {
	if f.missingProject && flowDef.ProjectID != "" {
		return &flowmgt.ErrorInvalidProject
	}
	if f.unmanagedProject && flowDef.ProjectID != "" {
		return &projectscope.ErrorTypeNotManaged
	}
	if flowDef.OUID == "" {
		if flowDef.OUHandle == "" {
			return &flowmgt.ErrorFlowOURequired
		}
		ouID, ok := f.ouIDByPath[flowDef.OUHandle]
		if !ok {
			return &flowmgt.ErrorInvalidFlowOU
		}
		flowDef.OUID = ouID
	}
	flowDef.OUHandle = ""
	return nil
}

// fakeSharingService records what the importer asked it to replay.
type fakeSharingService struct {
	calls   []sharingReplayCall
	removed []sharingRemoveCall
	replay  sharing.PolicyReplay
	failure *sharing.PolicyReplayError
	// removal is what a removal answers, and removalFailure what it refuses with. onRemove runs as a removal is made,
	// so a test can see what had been written by then.
	removal        sharing.PolicyReplay
	removalFailure *sharing.PolicyReplayError
	onRemove       func()
	// refuse, when set, answers each replay in place of failure.
	refuse func(call sharingReplayCall) *sharing.PolicyReplayError
}

type sharingReplayCall struct {
	resourceType sharing.ResourceType
	resourceID   string
	owningOUID   string
	policies     []sharing.PolicyRequest
}

type sharingRemoveCall struct {
	resourceType sharing.ResourceType
	resourceID   string
	initiators   []string
	stillNamed   []string
}

func (f *fakeSharingService) RemovePolicies(
	_ context.Context, rt sharing.ResourceType, resourceID string, initiatingOUIDs, stillNamed []string,
) (sharing.PolicyReplay, *sharing.PolicyReplayError) {
	f.removed = append(f.removed, sharingRemoveCall{
		resourceType: rt, resourceID: resourceID, initiators: initiatingOUIDs, stillNamed: stillNamed})
	if f.onRemove != nil {
		f.onRemove()
	}
	return f.removal, f.removalFailure
}

func (f *fakeSharingService) ReplacePoliciesForResource(
	ctx context.Context, rt sharing.ResourceType, resourceID, owningOUID string,
	requests []sharing.PolicyRequest,
) (sharing.PolicyReplay, *sharing.PolicyReplayError) {
	call := sharingReplayCall{resourceType: rt, resourceID: resourceID, owningOUID: owningOUID, policies: requests}
	f.calls = append(f.calls, call)
	failure := f.failure
	if f.refuse != nil {
		failure = f.refuse(call)
	}
	if failure == nil {
		sharing.RecordRemoved(ctx, f.replay.Removed)
	}
	return f.replay, failure
}

// newTestImportServiceWithSharing is newTestImportService with a sharing adapter installed, the way
// Initialize installs the real one after construction.
func newTestImportServiceWithSharing(
	appSvc *fakeApplicationService, sharingSvc *fakeSharingService,
) ImportServiceInterface {
	svc := newTestImportService(appSvc)
	svc.(*importService).sharingService = sharingSvc
	return svc
}

func newTestImportService(appSvc *fakeApplicationService) ImportServiceInterface {
	if appSvc == nil {
		appSvc = &fakeApplicationService{existing: map[string]*providers.Application{}}
	}

	return newImportService(
		appSvc,
		&fakeIDPService{byID: map[string]*providers.IDPDTO{}, byName: map[string]*providers.IDPDTO{}},
		nil,
		&fakeFlowService{
			byID:  map[string]*providers.CompleteFlowDefinition{},
			byKey: map[string]*providers.CompleteFlowDefinition{},
		},
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, discardingBus{})
}

func runOAuthClientSecretImport(
	t *testing.T,
	content string,
) (*fakeApplicationService, *ImportResponse, *tidcommon.ServiceError) {
	t.Helper()

	appSvc := &fakeApplicationService{existing: map[string]*providers.Application{}}
	svc := newTestImportService(appSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: content,
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime},
	})

	return appSvc, resp, err
}

func TestImportConnectionAuthZENPDP_CreateUsesGeneratedConnectionID(t *testing.T) {
	service := &importService{
		authZENPDPService: &fakeAuthZENPDPService{
			created: &authzenpdp.AuthZENPDPConnection{
				ID:   "generated-pdp-id",
				Name: "Generated PDP",
			},
		},
	}

	outcome := service.importConnectionAuthZENPDP(context.Background(), &authzenpdp.AuthZENPDPConnection{
		Name:     "Imported PDP",
		Endpoint: "https://pdp.example.com/evaluate",
	}, nil, false)

	assert.Equal(t, statusSuccess, outcome.Status)
	assert.Equal(t, operationCreate, outcome.Operation)
	assert.Equal(t, "generated-pdp-id", outcome.ResourceID)
	assert.Equal(t, "Generated PDP", outcome.ResourceName)
}

func TestImportResources_CreateApplication(t *testing.T) {
	svc := newTestImportService(nil)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: application\nid: app-1\nname: My App\nauthFlowId: flow-1\n",
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime},
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, 1, resp.Summary.Imported)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
}

// An exported application's project reaches the application service, so the import keeps it in the
// project.
func TestApplicationRequestToDTO_KeepsProject(t *testing.T) {
	dto := applicationRequestToDTO(&model.ApplicationRequestWithID{ID: "app-1", ProjectID: "project-1"})

	assert.Equal(t, "project-1", dto.ProjectID)
}

func TestImportApplicationRemapsDeviceGrantFlowID(t *testing.T) {
	appSvc := &fakeApplicationService{existing: map[string]*providers.Application{}}
	svc := newTestImportService(appSvc)
	docs, err := parseDocuments("resource_type: application\nid: app-1\nname: My App\n" +
		"deviceGrantFlowId: old-device-grant-flow\n" +
		"deviceGrantFlowHandle: custom-device-grant\n")
	require.NoError(t, err)
	require.Len(t, docs, 1)

	outcome := svc.(*importService).importApplication(context.Background(), docs[0],
		&ImportOptions{Target: importTargetRuntime}, false,
		map[string]string{"old-device-grant-flow": "new-device-grant-flow"})

	assert.Equal(t, statusSuccess, outcome.Status)
	require.Len(t, appSvc.created, 1)
	assert.Equal(t, "new-device-grant-flow", appSvc.created[0].DeviceGrantFlowID)
	assert.Equal(t, "custom-device-grant", appSvc.created[0].DeviceGrantFlowHandle)
}

func TestImportApplicationRemapsCIBAFlowID(t *testing.T) {
	appSvc := &fakeApplicationService{existing: map[string]*providers.Application{}}
	svc := newTestImportService(appSvc)
	docs, err := parseDocuments("resource_type: application\nid: app-1\nname: My App\n" +
		"cibaFlowId: old-ciba-flow\n" +
		"cibaFlowHandle: custom-ciba\n")
	require.NoError(t, err)
	require.Len(t, docs, 1)

	outcome := svc.(*importService).importApplication(context.Background(), docs[0],
		&ImportOptions{Target: importTargetRuntime}, false,
		map[string]string{"old-ciba-flow": "new-ciba-flow"})

	assert.Equal(t, statusSuccess, outcome.Status)
	require.Len(t, appSvc.created, 1)
	assert.Equal(t, "new-ciba-flow", appSvc.created[0].CIBAFlowID)
	assert.Equal(t, "custom-ciba", appSvc.created[0].CIBAFlowHandle)
}

// stateDocuments are a document without a state and the same document with one.
func stateDocuments(doc string) []struct {
	name     string
	content  string
	warnings int
} {
	return []struct {
		name     string
		content  string
		warnings int
	}{
		{name: "without a state", content: doc, warnings: 0},
		{name: "with a state", content: doc + "state: SUSPENDED\n", warnings: 1},
	}
}

// TestImportResources_ApplicationStateIgnored verifies that a state in an application document
// does not fail the import and is reported as ignored.
func TestImportResources_ApplicationStateIgnored(t *testing.T) {
	for _, tc := range stateDocuments("resource_type: application\nid: app-1\nname: My App\nauthFlowId: flow-1\n") {
		t.Run(tc.name, func(t *testing.T) {
			appSvc := &fakeApplicationService{existing: map[string]*providers.Application{}}
			svc := newTestImportService(appSvc)

			var resp *ImportResponse
			var err *tidcommon.ServiceError
			resp, err = svc.ImportResources(context.Background(), &ImportRequest{
				Content: tc.content,
				Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true),
					Target: importTargetRuntime},
			})

			require.Nil(t, err)
			require.Len(t, resp.Results, 1)
			assert.Equal(t, statusSuccess, resp.Results[0].Status)
			assert.Equal(t, operationCreate, resp.Results[0].Operation)
			require.Len(t, appSvc.created, 1)
			assert.Equal(t, tc.warnings, strings.Count(resp.Results[0].Message, "State in the document was ignored"))
		})
	}
}

func TestImportResources_UpdateApplication(t *testing.T) {
	svc := newTestImportService(&fakeApplicationService{
		existing: map[string]*providers.Application{
			"app-1": {ID: "app-1", Name: "Existing App"},
		},
	})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: application\nid: app-1\nname: My App\nauthFlowId: flow-1\n",
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime},
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, 1, resp.Summary.Imported)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
}

// An upsert of an application that does not exist creates it without first attempting an update, so the
// application service records no failed update for it.
func TestImportResources_ApplicationUpsertCreatesAMissingApplicationWithoutAnUpdate(t *testing.T) {
	appSvc := &fakeApplicationService{existing: map[string]*providers.Application{}}
	svc := newTestImportService(appSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: application\nid: app-1\nname: My App\nauthFlowId: flow-1\n",
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime},
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status, resp.Results[0].Message)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	assert.Empty(t, appSvc.updateAttempts)
	require.Len(t, appSvc.created, 1)
	assert.Equal(t, "app-1", appSvc.created[0].ID)
}

// An application whose existence cannot be determined is neither updated nor created.
func TestImportResources_ApplicationUpsertFailsWhenTheLookupFails(t *testing.T) {
	appSvc := &fakeApplicationService{getErr: &tidcommon.InternalServerError}
	svc := newTestImportService(appSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: application\nid: app-1\nname: My App\nauthFlowId: flow-1\n",
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime},
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	assert.Equal(t, tidcommon.InternalServerError.Code, resp.Results[0].Code)
	assert.Empty(t, appSvc.updateAttempts)
	assert.Empty(t, appSvc.created)
}

// An existing application whose update fails is reported as a failed update and is not created again.
func TestImportResources_ApplicationUpsertReportsAFailedUpdate(t *testing.T) {
	appSvc := &fakeApplicationService{
		existing:  map[string]*providers.Application{"app-1": {ID: "app-1", Name: "Existing App"}},
		updateErr: &application.ErrorInvalidApplicationName,
	}
	svc := newTestImportService(appSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: application\nid: app-1\nname: My App\nauthFlowId: flow-1\n",
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime},
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	assert.Equal(t, application.ErrorInvalidApplicationName.Code, resp.Results[0].Code)
	assert.Equal(t, []string{"app-1"}, appSvc.updateAttempts)
	assert.Empty(t, appSvc.created)
}

func TestImportResources_DryRunCreateApplicationWithoutWrite(t *testing.T) {
	appSvc := &fakeApplicationService{existing: map[string]*providers.Application{}}
	svc := newTestImportService(appSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: application\nid: app-1\nname: My App\nauthFlowId: flow-1\n",
		DryRun:  true,
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime},
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	assert.Len(t, appSvc.created, 0)
	assert.Len(t, appSvc.updated, 0)
}

func TestImportResources_DryRunUpdateApplicationWithoutWrite(t *testing.T) {
	appSvc := &fakeApplicationService{
		existing: map[string]*providers.Application{
			"app-1": {ID: "app-1", Name: "Existing App"},
		},
	}
	svc := newTestImportService(appSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: application\nid: app-1\nname: My App\nauthFlowId: flow-1\n",
		DryRun:  true,
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime},
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	assert.Len(t, appSvc.created, 0)
	assert.Len(t, appSvc.updated, 0)
}

func TestImportResources_DryRunValidationFailure(t *testing.T) {
	svc := newTestImportService(nil)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: application\nid:\n- app-1\nname: My App\nauthFlowId: flow-1\n",
		DryRun:  true,
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime},
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, 1, resp.Summary.Failed)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
}

func TestImportResources_CreateIDPAndFlow(t *testing.T) {
	svc := newTestImportService(nil)

	content := strings.Join([]string{
		"resource_type: connection",
		"name: idp-one",
		"type: google",
		"clientId: abc",
		"---",
		"resource_type: flow",
		"handle: login",
		"name: Login Flow",
		"flowType: AUTHENTICATION",
		"ouId: ou-1",
		"nodes: []",
		"",
	}, "\n")
	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: content,
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime},
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, 2, resp.Summary.Imported)
	assert.Equal(t, resourceTypeConnection, resp.Results[0].ResourceType)
	assert.Equal(t, resourceTypeFlow, resp.Results[1].ResourceType)
}

func TestImportResources_ConnectionDecodeFailure(t *testing.T) {
	svc := newTestImportService(nil)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: connection\nname: bad-one\ntype: unsupported-vendor\n",
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime},
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, ErrorInvalidYAMLContent.Code, resp.Results[0].Code)
	assert.Contains(t, resp.Results[0].Message, "failed to decode connection document")
}

func TestImportResources_ConnectionIDPAdapterNotConfigured(t *testing.T) {
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: connection\nname: idp-one\ntype: google\nclientId: abc\n",
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, ErrorInvalidImportRequest.Code, resp.Results[0].Code)
	assert.Equal(t, "identity provider adapter is not configured", resp.Results[0].Message)
}

func TestImportResources_ConnectionIDPUpdateFailureNonNotFound(t *testing.T) {
	idpSvc := &fakeIDPService{
		byID: map[string]*providers.IDPDTO{"idp-1": {ID: "idp-1"}}, byName: map[string]*providers.IDPDTO{},
		updateErr: &tidcommon.ServiceError{
			Type: tidcommon.ServerErrorType, Code: "IDP-5000",
			Error: tidcommon.I18nMessage{DefaultValue: "internal error"},
		},
	}
	svc := newImportService(
		nil, idpSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: connection\nid: idp-1\nname: idp-one\ntype: google\nclientId: abc\n",
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime},
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	assert.Equal(t, "IDP-5000", resp.Results[0].Code)
}

func TestImportResources_ConnectionIDPUpsertFallsBackToCreateOnNotFound(t *testing.T) {
	idpSvc := &fakeIDPService{byID: map[string]*providers.IDPDTO{}, byName: map[string]*providers.IDPDTO{}}
	svc := newImportService(
		nil, idpSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: connection\nid: missing-idp\nname: idp-one\ntype: google\nclientId: abc\n",
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime},
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	assert.Len(t, idpSvc.updated, 0)
	require.Len(t, idpSvc.created, 1)
}

// An upsert of an identity provider that does not exist looks it up rather than attempting an update, so
// the create is not preceded by a failed update: an update attempted here would fail with updateErr.
func TestImportResources_ConnectionIDPUpsertOfAMissingIDPAttemptsNoUpdate(t *testing.T) {
	idpSvc := &fakeIDPService{
		byID: map[string]*providers.IDPDTO{}, byName: map[string]*providers.IDPDTO{},
		updateErr: &tidcommon.ServiceError{
			Type: tidcommon.ServerErrorType, Code: "IDP-5000",
			Error: tidcommon.I18nMessage{DefaultValue: "internal error"},
		},
	}
	svc := newImportService(
		nil, idpSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: connection\nid: missing-idp\nname: idp-one\ntype: google\nclientId: abc\n",
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime},
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status, resp.Results[0].Message)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	require.Len(t, idpSvc.created, 1)
}

func TestImportResources_DryRunConnectionIDPCreateWithoutWrite(t *testing.T) {
	idpSvc := &fakeIDPService{byID: map[string]*providers.IDPDTO{}, byName: map[string]*providers.IDPDTO{}}
	svc := newImportService(
		nil, idpSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: connection\nname: idp-one\ntype: google\nclientId: abc\n",
		DryRun:  true,
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime},
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	assert.Len(t, idpSvc.created, 0)
	assert.Len(t, idpSvc.updated, 0)
}

func TestImportResources_DryRunConnectionIDPUpdateWithoutWrite(t *testing.T) {
	idpSvc := &fakeIDPService{
		byID:   map[string]*providers.IDPDTO{"idp-1": {ID: "idp-1", Type: providers.IDPTypeGoogle}},
		byName: map[string]*providers.IDPDTO{},
	}
	svc := newImportService(
		nil, idpSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: connection\nid: idp-1\nname: idp-one\ntype: google\nclientId: abc\n",
		DryRun:  true,
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime},
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	assert.Len(t, idpSvc.created, 0)
	assert.Len(t, idpSvc.updated, 0)
}

func TestImportResources_DryRunConnectionIDPServiceError(t *testing.T) {
	idpSvc := &fakeIDPService{
		byID: map[string]*providers.IDPDTO{}, byName: map[string]*providers.IDPDTO{},
		getErr: &tidcommon.ServiceError{
			Type: tidcommon.ServerErrorType, Code: "IDP-5002",
			Error: tidcommon.I18nMessage{DefaultValue: "internal error"},
		},
	}
	svc := newImportService(
		nil, idpSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: connection\nid: idp-1\nname: idp-one\ntype: google\nclientId: abc\n",
		DryRun:  true,
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime},
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, "IDP-5002", resp.Results[0].Code)
}

func TestImportResources_CreateConnectionSender(t *testing.T) {
	senderSvc := &fakeSenderService{byID: map[string]*ncommon.NotificationSenderDTO{}}
	svc := newImportService(
		nil, nil, senderSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: connection\nname: sms-one\ntype: sms-gateway\nurl: https://example.com/sms\n",
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime},
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	assert.Equal(t, resourceTypeConnection, resp.Results[0].ResourceType)
	require.Len(t, senderSvc.created, 1)
	assert.Equal(t, "sms-one", senderSvc.created[0].Name)
}

func TestImportResources_UpdateConnectionSender(t *testing.T) {
	senderSvc := &fakeSenderService{byID: map[string]*ncommon.NotificationSenderDTO{
		"sender-1": {ID: "sender-1", Name: "Old Name"},
	}}
	svc := newImportService(
		nil, nil, senderSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: connection\nid: sender-1\nname: sms-one\ntype: sms-gateway\n" +
			"url: https://example.com/sms\n",
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime},
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	require.Len(t, senderSvc.updated, 1)
	assert.Equal(t, "sms-one", senderSvc.updated[0].Name)
}

func TestImportResources_ConnectionSenderUpsertFallsBackToCreateOnNotFound(t *testing.T) {
	senderSvc := &fakeSenderService{byID: map[string]*ncommon.NotificationSenderDTO{}}
	svc := newImportService(
		nil, nil, senderSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: connection\nid: missing-sender\nname: sms-one\ntype: sms-gateway\n" +
			"url: https://example.com/sms\n",
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime},
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	assert.Len(t, senderSvc.updated, 0)
	require.Len(t, senderSvc.created, 1)
}

// An upsert of a sender that does not exist looks it up and creates it, without attempting an update
// the sender service would record as failed.
func TestImportResources_ConnectionSenderUpsertLooksUpBeforeUpdating(t *testing.T) {
	senderSvc := &fakeSenderService{
		byID: map[string]*ncommon.NotificationSenderDTO{},
		updateErr: &tidcommon.ServiceError{
			Type: tidcommon.ServerErrorType, Code: "MNS-5000",
			Error: tidcommon.I18nMessage{DefaultValue: "an update must not be attempted"},
		},
	}
	svc := newImportService(
		nil, nil, senderSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: connection\nid: missing-sender\nname: sms-one\ntype: sms-gateway\n" +
			"url: https://example.com/sms\n",
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime},
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	require.Len(t, senderSvc.created, 1)
}

// A lookup that fails for a reason other than a missing sender ends the upsert as a failed update.
func TestImportResources_ConnectionSenderUpsertLookupFailure(t *testing.T) {
	senderSvc := &fakeSenderService{
		byID: map[string]*ncommon.NotificationSenderDTO{},
		getErr: &tidcommon.ServiceError{
			Type: tidcommon.ServerErrorType, Code: "SSE-5000",
			Error: tidcommon.I18nMessage{DefaultValue: "internal error"},
		},
	}
	svc := newImportService(
		nil, nil, senderSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: connection\nid: sender-1\nname: sms-one\ntype: sms-gateway\n" +
			"url: https://example.com/sms\n",
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime},
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	assert.Equal(t, "SSE-5000", resp.Results[0].Code)
	assert.Empty(t, senderSvc.created)
}

func TestImportResources_ConnectionSenderUpdateFailureNonNotFound(t *testing.T) {
	senderSvc := &fakeSenderService{
		byID: map[string]*ncommon.NotificationSenderDTO{"sender-1": {ID: "sender-1"}},
		updateErr: &tidcommon.ServiceError{
			Type: tidcommon.ServerErrorType, Code: "MNS-5000",
			Error: tidcommon.I18nMessage{DefaultValue: "internal error"},
		},
	}
	svc := newImportService(
		nil, nil, senderSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: connection\nid: sender-1\nname: sms-one\ntype: sms-gateway\n" +
			"url: https://example.com/sms\n",
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime},
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	assert.Equal(t, "MNS-5000", resp.Results[0].Code)
}

func TestImportResources_ConnectionSenderCreateFailure(t *testing.T) {
	senderSvc := &fakeSenderService{
		byID: map[string]*ncommon.NotificationSenderDTO{},
		createErr: &tidcommon.ServiceError{
			Type: tidcommon.ServerErrorType, Code: "MNS-5001",
			Error: tidcommon.I18nMessage{DefaultValue: "internal error"},
		},
	}
	svc := newImportService(
		nil, nil, senderSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: connection\nname: sms-one\ntype: sms-gateway\nurl: https://example.com/sms\n",
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime},
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	assert.Equal(t, "MNS-5001", resp.Results[0].Code)
}

func TestImportResources_ConnectionSenderAdapterNotConfigured(t *testing.T) {
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: connection\nname: sms-one\ntype: sms-gateway\nurl: https://example.com/sms\n",
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, ErrorInvalidImportRequest.Code, resp.Results[0].Code)
	assert.Equal(t, "notification sender adapter is not configured", resp.Results[0].Message)
}

func TestImportResources_DryRunConnectionSenderCreateWithoutWrite(t *testing.T) {
	senderSvc := &fakeSenderService{byID: map[string]*ncommon.NotificationSenderDTO{}}
	svc := newImportService(
		nil, nil, senderSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: connection\nname: sms-one\ntype: sms-gateway\nurl: https://example.com/sms\n",
		DryRun:  true,
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime},
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	assert.Len(t, senderSvc.created, 0)
	assert.Len(t, senderSvc.updated, 0)
}

func TestImportResources_DryRunConnectionSenderUpdateWithoutWrite(t *testing.T) {
	senderSvc := &fakeSenderService{byID: map[string]*ncommon.NotificationSenderDTO{
		"sender-1": {ID: "sender-1"},
	}}
	svc := newImportService(
		nil, nil, senderSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: connection\nid: sender-1\nname: sms-one\ntype: sms-gateway\n" +
			"url: https://example.com/sms\n",
		DryRun:  true,
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime},
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	assert.Len(t, senderSvc.created, 0)
	assert.Len(t, senderSvc.updated, 0)
}

func TestImportResources_DryRunConnectionSenderServiceError(t *testing.T) {
	senderSvc := &fakeSenderService{
		byID: map[string]*ncommon.NotificationSenderDTO{},
		getErr: &tidcommon.ServiceError{
			Type: tidcommon.ServerErrorType, Code: "MNS-5002",
			Error: tidcommon.I18nMessage{DefaultValue: "internal error"},
		},
	}
	svc := newImportService(
		nil, nil, senderSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: connection\nid: sender-1\nname: sms-one\ntype: sms-gateway\n" +
			"url: https://example.com/sms\n",
		DryRun:  true,
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime},
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, "MNS-5002", resp.Results[0].Code)
}

func TestImportResources_DefaultsToRuntimeTarget(t *testing.T) {
	appSvc := &fakeApplicationService{existing: map[string]*providers.Application{}}
	svc := newTestImportService(appSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: application\nid: app-1\nname: My App\nauthFlowId: flow-1\n",
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, 1, resp.Summary.Imported)
	assert.Len(t, appSvc.created, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
}

func TestImportResources_PreservesExplicitFalseOptions(t *testing.T) {
	appSvc := &fakeApplicationService{existing: map[string]*providers.Application{}}
	svc := newTestImportService(appSvc)

	falseVal := false
	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: application\nid: app-1\nname: My App\nauthFlowId: flow-1\n" +
			"---\nresource_type: application\nid: app-2\nname: My App 2\nauthFlowId: flow-1\n",
		Options: &ImportOptions{
			Upsert:          &falseVal,
			ContinueOnError: &falseVal,
			Target:          importTargetRuntime,
		},
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, 2, resp.Summary.Imported)
	assert.Equal(t, 0, resp.Summary.Failed)
	assert.Len(t, appSvc.created, 2)
}

func TestImportResources_ApplicationAdapterNotConfigured(t *testing.T) {
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: application\nid: app-1\nname: My App\nauthFlowId: flow-1\n",
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, ErrorAdapterNotConfigured.Code, resp.Results[0].Code)
	assert.Equal(t, "application adapter not configured", resp.Results[0].Message)
}

func TestImportResources_RoleImportIncludesAssignments(t *testing.T) {
	roleSvc := &fakeRoleService{}
	roleAssignmentSvc := &fakeRoleAssignmentService{}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, roleSvc, roleAssignmentSvc,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, discardingBus{})

	content := strings.Join([]string{
		"resource_type: role",
		"id: role-1",
		"name: Admin",
		"ouId: ou-1",
		"permissions:",
		"  - resource: api",
		"    actions:",
		"      - read",
		"assignments:",
		"  - type: group",
		"    id: g1",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	require.Len(t, roleAssignmentSvc.assignments, 1)
	assert.Equal(t, "g1", roleAssignmentSvc.assignments[0].ID)
	assert.Equal(t, role.AssigneeTypeGroup, roleAssignmentSvc.assignments[0].Type)
}

func TestImportResources_GroupImportIncludesMembers(t *testing.T) {
	groupSvc := &fakeGroupService{}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, groupSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: group",
		"id: group-new",
		"name: Engineers",
		"ouId: ou-1",
		"members:",
		"  - id: user-1",
		"    type: user",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	require.Len(t, groupSvc.members, 1)
	assert.Equal(t, "user-1", groupSvc.members[0].ID)
	assert.Equal(t, group.MemberTypeUser, groupSvc.members[0].Type)
}

func TestImportResources_RoleImportNoAssignments(t *testing.T) {
	roleSvc := &fakeRoleService{}
	roleAssignmentSvc := &fakeRoleAssignmentService{}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, roleSvc, roleAssignmentSvc,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, discardingBus{})

	content := strings.Join([]string{
		"resource_type: role",
		"id: role-new",
		"name: Viewer",
		"ouId: ou-1",
		"permissions: []",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	assert.Empty(t, roleAssignmentSvc.assignments)
}

func TestImportResources_RoleUpsertUpdateIncludesAssignments(t *testing.T) {
	roleSvc := &fakeRoleService{}
	roleAssignmentSvc := &fakeRoleAssignmentService{}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, roleSvc, roleAssignmentSvc,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, discardingBus{})

	content := strings.Join([]string{
		"resource_type: role",
		"id: role-1",
		"name: Admin",
		"ouId: ou-1",
		"permissions: []",
		"assignments:",
		"  - type: group",
		"    id: g-99",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: content,
		Options: &ImportOptions{Upsert: boolPtr(true)},
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	require.Len(t, roleAssignmentSvc.assignments, 1)
	assert.Equal(t, "g-99", roleAssignmentSvc.assignments[0].ID)
}

func TestImportResources_RoleAssignmentFailureReturnsError(t *testing.T) {
	roleSvc := &fakeRoleService{}
	roleAssignmentSvc := &fakeRoleAssignmentService{assignmentErr: &tidcommon.ServiceError{
		Type:  tidcommon.ClientErrorType,
		Code:  "ROLE-4001",
		Error: tidcommon.I18nMessage{DefaultValue: "invalid assignee"},
	}}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, roleSvc, roleAssignmentSvc,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, discardingBus{})

	// role-1 exists in the fake → update path → AddAssignments is called separately → fails
	content := strings.Join([]string{
		"resource_type: role",
		"id: role-1",
		"name: Admin",
		"ouId: ou-1",
		"permissions: []",
		"assignments:",
		"  - type: group",
		"    id: g1",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
}

func TestImportResources_GroupImportNoMembers(t *testing.T) {
	groupSvc := &fakeGroupService{}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, groupSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: group",
		"id: group-new",
		"name: Empty",
		"ouId: ou-1",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	assert.Empty(t, groupSvc.members)
}

func TestImportResources_GroupUpsertUpdateIncludesMembers(t *testing.T) {
	groupSvc := &fakeGroupService{}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, groupSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: group",
		"id: group-1",
		"name: Admins",
		"ouId: ou-1",
		"members:",
		"  - id: u-99",
		"    type: user",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: content,
		Options: &ImportOptions{Upsert: boolPtr(true)},
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	require.Len(t, groupSvc.members, 1)
	assert.Equal(t, "u-99", groupSvc.members[0].ID)
	assert.Equal(t, group.MemberTypeUser, groupSvc.members[0].Type)
}

func TestImportResources_GroupMemberFailureReturnsError(t *testing.T) {
	groupSvc := &fakeGroupService{memberErr: &tidcommon.ServiceError{
		Type:  tidcommon.ClientErrorType,
		Code:  "GRP-4001",
		Error: tidcommon.I18nMessage{DefaultValue: "invalid member"},
	}}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, groupSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: group",
		"id: group-new",
		"name: Engineers",
		"ouId: ou-1",
		"members:",
		"  - id: u1",
		"    type: user",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, "GRP-4001", resp.Results[0].Code)
	assert.Equal(t, 0, resp.Summary.Imported)
	assert.Equal(t, 1, resp.Summary.Failed)
	// A flow imported before the members may already name the group, so it is kept.
	assert.Len(t, groupSvc.created, 1)
}

func TestImportResources_UserCredentialFailureRollsBackCreate(t *testing.T) {
	userSvc := &fakeUserService{updateCredentialsShouldFail: true, existing: map[string]bool{"user-1": true}}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, userSvc, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: user",
		"id: user-1",
		"type: customer",
		"ouId: ou-1",
		"attributes:",
		"  username: alice",
		"credentials:",
		"  password: secret",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Contains(t, resp.Results[0].Message, "user profile updated but credential update failed")
	assert.Empty(t, userSvc.deleted)
}

// An update whose credential carries no value leaves the user's stored credential as it is: a server
// importing its own export names each credential it cannot export the value of. A new user is still
// refused an empty credential.
func TestImportResources_UserUpdateKeepsACredentialCarryingNoValue(t *testing.T) {
	userSvc := &fakeUserService{updateCredentialsShouldFail: true, existing: map[string]bool{"user-1": true}}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, userSvc, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})
	user := func(id string) string {
		return strings.Join([]string{
			"resource_type: user",
			"id: " + id,
			"type: customer",
			"ouId: ou-1",
			"attributes:",
			"  username: " + id,
			"credentials:",
			"  password: \"\"",
			"",
		}, "\n")
	}

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: user("user-1")})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status, resp.Results[0].Message)
	assert.Empty(t, userSvc.credentialUpdates, "an empty credential was written over the stored one")

	noUpsert := false
	resp, err = svc.ImportResources(context.Background(), &ImportRequest{Content: user("user-2"),
		Options: &ImportOptions{Upsert: &noUpsert}})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status, "a new user was created without a credential")
	assert.Equal(t, []string{"user-2"}, userSvc.credentialUpdates)
}

// A user whose type requires a credential is created with the credentials its type declares, so the
// create's schema check finds them. A credential the type does not declare is still written after the
// create, which refuses it.
func TestImportResources_UserCreateCarriesTheCredentialsItsTypeDeclares(t *testing.T) {
	userSvc := &fakeUserService{}
	typeSvc := &fakeEntityTypeService{byHandle: map[string]*entitytype.EntityType{
		"customer": {Handle: "customer", Schema: json.RawMessage(
			`{"username":{"type":"string","required":true},` +
				`"password":{"type":"string","required":true,"credential":true}}`)},
	}}
	svc := newImportService(
		nil, nil, nil, nil, nil, typeSvc, nil, nil, nil, nil, nil, nil, userSvc, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})
	user := func(id, credential string) string {
		return strings.Join([]string{
			"resource_type: user",
			"id: " + id,
			"type: customer",
			"ouId: ou-1",
			"attributes:",
			"  username: " + id,
			"credentials:",
			"  " + credential + ": secret",
			"",
		}, "\n")
	}

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: user("user-1", "password")})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status, resp.Results[0].Message)
	require.Len(t, userSvc.created, 1)
	assert.JSONEq(t, `{"username":"user-1","password":"secret"}`, string(userSvc.created[0].Attributes))
	assert.Empty(t, userSvc.credentialUpdates, "a credential the create carried was written again")

	resp, err = svc.ImportResources(context.Background(), &ImportRequest{Content: user("user-2", "pin")})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	require.Len(t, userSvc.created, 2)
	assert.JSONEq(t, `{"username":"user-2"}`, string(userSvc.created[1].Attributes))
	assert.Equal(t, []string{"user-2"}, userSvc.credentialUpdates)
}

// An upsert of a user that does not exist creates it without first attempting an update, so the user
// service records no failed update for it.
func TestImportResources_UserUpsertCreatesAMissingUserWithoutAnUpdate(t *testing.T) {
	userSvc := &fakeUserService{}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, userSvc, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: upsertedUser("user-1")})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status, resp.Results[0].Message)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	assert.Empty(t, userSvc.updated)
	require.Len(t, userSvc.created, 1)
	assert.Equal(t, "user-1", userSvc.created[0].ID)
}

func TestImportResources_UserUpsertUpdatesAnExistingUser(t *testing.T) {
	userSvc := &fakeUserService{existing: map[string]bool{"user-1": true}}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, userSvc, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: upsertedUser("user-1")})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status, resp.Results[0].Message)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	assert.Equal(t, []string{"user-1"}, userSvc.updated)
	assert.Empty(t, userSvc.created)
}

// A user whose existence cannot be determined is neither updated nor created.
func TestImportResources_UserUpsertFailsWhenTheLookupFails(t *testing.T) {
	userSvc := &fakeUserService{getErr: &tidcommon.InternalServerError}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, userSvc, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: upsertedUser("user-1")})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, tidcommon.InternalServerError.Code, resp.Results[0].Code)
	assert.Empty(t, userSvc.updated)
	assert.Empty(t, userSvc.created)
}

// upsertedUser is the document of a user with id, imported with the default upsert.
func upsertedUser(id string) string {
	return strings.Join([]string{
		"resource_type: user",
		"id: " + id,
		"type: customer",
		"ouId: ou-1",
		"attributes:",
		"  username: " + id,
		"",
	}, "\n")
}

func TestImportResources_OrganizationUnitUpsertCreatePreservesID(t *testing.T) {
	ouSvc := &fakeOUService{existing: map[string]ou.OrganizationUnit{}}
	svc := newImportService(
		nil, nil, nil, nil, ouSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: organization_unit",
		"id: ou-123",
		"handle: eng",
		"name: Engineering",
		"description: Engineering OU",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	assert.Equal(t, "ou-123", resp.Results[0].ResourceID)
	assert.Len(t, ouSvc.created, 1)
	assert.Equal(t, "ou-123", ouSvc.created[0].ID)
}

// An upsert looks the organization unit up and then creates or updates it, so creating one is never
// preceded by an update that fails, which the organization unit service would record.
func TestImportResources_OrganizationUnitUpsertLooksUpBeforeWriting(t *testing.T) {
	ouSvc := &fakeOUService{existing: map[string]ou.OrganizationUnit{
		"ou-existing": {ID: "ou-existing", Handle: "sales", Name: "Sales"},
	}}
	svc := newImportService(
		nil, nil, nil, nil, ouSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: organization_unit",
		"id: ou-new",
		"handle: eng",
		"name: Engineering",
		"---",
		"resource_type: organization_unit",
		"id: ou-existing",
		"handle: sales",
		"name: Sales and Marketing",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, err)
	require.Len(t, resp.Results, 2)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationUpdate, resp.Results[1].Operation)
	assert.Equal(t, statusSuccess, resp.Results[1].Status)
	require.Len(t, ouSvc.created, 1)
	assert.Equal(t, "ou-new", ouSvc.created[0].ID)
	assert.Equal(t, 1, ouSvc.updateAttempts, "only the unit that exists is updated")
}

func TestImportResources_OrganizationUnitCarriesDefaultFlowFields(t *testing.T) {
	ouSvc := &fakeOUService{existing: map[string]ou.OrganizationUnit{}}
	svc := newImportService(
		nil, nil, nil, nil, ouSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: organization_unit",
		"id: ou-456",
		"handle: eng",
		"name: Engineering",
		"authFlowId: auth-flow-1",
		"registrationFlowId: reg-flow-1",
		"isRegistrationFlowEnabled: true",
		"recoveryFlowId: recovery-flow-1",
		"isRecoveryFlowEnabled: true",
		"signOutFlowId: signout-flow-1",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, ouSvc.created, 1)
	assert.Equal(t, "auth-flow-1", ouSvc.created[0].AuthFlowID)
	assert.Equal(t, "reg-flow-1", ouSvc.created[0].RegistrationFlowID)
	assert.True(t, ouSvc.created[0].IsRegistrationFlowEnabled)
	assert.Equal(t, "recovery-flow-1", ouSvc.created[0].RecoveryFlowID)
	assert.True(t, ouSvc.created[0].IsRecoveryFlowEnabled)
	assert.Equal(t, "signout-flow-1", ouSvc.created[0].SignOutFlowID)
}

// plannedProjectDocument is a project document a dry run plans.
const plannedProjectDocument = "resource_type: project\nid: project-1\nhandle: shop\ndisplayName: Shop\n"

func newFlowImportService(flowSvc *fakeFlowService) ImportServiceInterface {
	return newImportService(
		nil, nil, nil, flowSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})
}

// A dry run takes a project the same import creates as there, as the real import finds it, and refuses the flow as
// the real import would when the project would not manage flows; a project it does not create is refused.
func TestImportResources_FlowDryRunTakesAPlannedProject(t *testing.T) {
	project := plannedProjectDocument
	flow := "---\nresource_type: flow\nhandle: project-login\nname: Project Login\nflowType: AUTHENTICATION\n" +
		"ouId: ou-1\nprojectId: project-1\nnodes: []\n"
	for name, tc := range map[string]struct {
		content          string
		projectsRequired bool
		status           string
		code             string
	}{
		"planned managing flows": {project + "managedTypes:\n  - flow\n" + flow, false, statusSuccess, ""},
		"planned managing other types": {project + "managedTypes:\n  - app\n" + flow, false, statusFailed,
			projectscope.TypeNotManagedErrorCode},
		"planned managing nothing where projects are optional": {project + flow, false, statusFailed,
			projectscope.TypeNotManagedErrorCode},
		"planned managing everything where projects are required": {project + flow, true, statusSuccess, ""},
		"not planned": {flow[len("---\n"):], false, statusFailed, flowmgt.ErrorInvalidProject.Code},
	} {
		flowSvc := &fakeFlowService{missingProject: true,
			byID: map[string]*providers.CompleteFlowDefinition{}, byKey: map[string]*providers.CompleteFlowDefinition{}}
		svc := newImportServiceWithProjects(nil, &fakeProjectService{required: tc.projectsRequired})
		svc.(*importService).flowService = flowSvc

		resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: tc.content, DryRun: true})

		require.Nil(t, err, name)
		last := resp.Results[len(resp.Results)-1]
		assert.Equal(t, resourceTypeFlow, last.ResourceType, name)
		assert.Equal(t, tc.status, last.Status, name)
		assert.Equal(t, tc.code, last.Code, name)
		assert.Empty(t, flowSvc.created, name)
	}
}

// A dry run checks a flow in a project the same import updates by the types the update leaves, not the stored ones:
// an update that adds flows takes the flow, and one that drops them refuses it.
func TestImportResources_FlowDryRunTakesTheTypesOfAnUpsertedProject(t *testing.T) {
	project := plannedProjectDocument
	flow := "---\nresource_type: flow\nhandle: project-login\nname: Project Login\nflowType: AUTHENTICATION\n" +
		"ouId: ou-1\nprojectId: project-1\nnodes: []\n"
	for name, tc := range map[string]struct {
		stored    []string
		declared  string
		unmanaged bool
		status    string
		code      string
	}{
		"adds flows": {[]string{"app"}, "managedTypes:\n  - app\n  - flow\n", true, statusSuccess, ""},
		"drops flows": {[]string{"app", "flow"}, "managedTypes:\n  - app\n", false, statusFailed,
			projectscope.TypeNotManagedErrorCode},
		"keeps the stored types": {[]string{"flow"}, "", false, statusSuccess, ""},
	} {
		t.Run(name, func(t *testing.T) {
			flowSvc := &fakeFlowService{unmanagedProject: tc.unmanaged,
				byID:  map[string]*providers.CompleteFlowDefinition{},
				byKey: map[string]*providers.CompleteFlowDefinition{}}
			projects := &fakeProjectService{projects: map[string]projectDocument{
				"project-1": {ID: "project-1", ManagedTypes: tc.stored}}}
			svc := newImportServiceWithProjects(&fakeOUService{}, projects)
			svc.(*importService).flowService = flowSvc

			upsert := true
			resp, err := svc.ImportResources(context.Background(), &ImportRequest{
				Content: project + tc.declared + flow, DryRun: true, Options: &ImportOptions{Upsert: &upsert}})

			require.Nil(t, err)
			require.Len(t, resp.Results, 2)
			assert.Equal(t, operationUpdate, resp.Results[0].Operation)
			assert.Equal(t, tc.status, resp.Results[1].Status)
			assert.Equal(t, tc.code, resp.Results[1].Code)
		})
	}
}

// Without upsert, a dry run reports a project that already exists as a refused create.
func TestImportResources_ProjectDryRunWithoutUpsertReportsACreate(t *testing.T) {
	conflict := &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "PRJ-1006"}
	svc := newImportServiceWithProjects(nil, &fakeProjectService{previewErr: conflict})
	noUpsert := false

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{DryRun: true,
		Content: plannedProjectDocument, Options: &ImportOptions{Upsert: &noUpsert}})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, "PRJ-1006", resp.Results[0].Code)
}

// A dry run refuses a project document as the import would, and plans no project for it.
func TestImportResources_ProjectDryRunReportsTheRefusal(t *testing.T) {
	refusal := &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "PRJ-1015"}
	svc := newImportServiceWithProjects(nil, &fakeProjectService{previewErr: refusal})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{DryRun: true,
		Content: plannedProjectDocument +
			"managedTypes:\n  - nope\n"})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, "PRJ-1015", resp.Results[0].Code)
}

// An upsert of a flow already in the project it names updates it without checking the project again, as an
// update through the API does, so re-importing a project's export works where the project does not manage flows.
func TestImportResources_FlowUpsertKeepsItsProjectUnchecked(t *testing.T) {
	content := "resource_type: flow\nid: flow-1\nhandle: project-login\nname: Project Login\n" +
		"flowType: AUTHENTICATION\nprojectId: project-1\nnodes: []\n"
	for _, dryRun := range []bool{true, false} {
		t.Run(fmt.Sprintf("dry run %t", dryRun), func(t *testing.T) {
			flowSvc := &fakeFlowService{unmanagedProject: true,
				byID: map[string]*providers.CompleteFlowDefinition{"flow-1": {ID: "flow-1",
					Handle: "project-login", FlowType: "AUTHENTICATION", OUID: "ou-1", ProjectID: "project-1"}},
				byKey: map[string]*providers.CompleteFlowDefinition{}}
			svc := newFlowImportService(flowSvc)
			upsert := true

			resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content, DryRun: dryRun,
				Options: &ImportOptions{Upsert: &upsert}})

			require.Nil(t, err)
			require.Len(t, resp.Results, 1)
			assert.Equal(t, statusSuccess, resp.Results[0].Status, resp.Results[0].Message)
			assert.Equal(t, operationUpdate, resp.Results[0].Operation)
			if !dryRun {
				require.Len(t, flowSvc.updated, 1)
				assert.Equal(t, "ou-1", flowSvc.updated[0].OUID)
				assert.Equal(t, "project-1", flowSvc.updated[0].ProjectID)
			}
		})
	}
}

// An upsert that moves a flow into another project checks that project.
func TestImportResources_FlowUpsertIntoAnotherProjectIsChecked(t *testing.T) {
	flowSvc := &fakeFlowService{unmanagedProject: true,
		byID: map[string]*providers.CompleteFlowDefinition{"flow-1": {ID: "flow-1", Handle: "project-login",
			FlowType: "AUTHENTICATION", OUID: "ou-1", ProjectID: "project-1"}},
		byKey: map[string]*providers.CompleteFlowDefinition{}}
	svc := newFlowImportService(flowSvc)
	upsert := true

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Options: &ImportOptions{Upsert: &upsert},
		Content: "resource_type: flow\nid: flow-1\nhandle: project-login\nname: Project Login\n" +
			"flowType: AUTHENTICATION\nprojectId: project-2\nnodes: []\n"})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, projectscope.TypeNotManagedErrorCode, resp.Results[0].Code)
	assert.Empty(t, flowSvc.updated)
}

// A flow that names only a planned project is owned by the system unit, as the real import resolves it.
func TestImportResources_FlowDryRunTakesSystemUnitForAPlannedProjectOnlyFlow(t *testing.T) {
	content := plannedProjectDocument +
		"managedTypes:\n  - flow\n---\n" +
		"resource_type: flow\nhandle: project-login\nname: Project Login\nflowType: AUTHENTICATION\n" +
		"projectId: project-1\nnodes: []\n"
	flowSvc := &fakeFlowService{missingProject: true,
		byID: map[string]*providers.CompleteFlowDefinition{}, byKey: map[string]*providers.CompleteFlowDefinition{}}
	svc := newImportServiceWithProjects(&fakeOUService{}, &fakeProjectService{})
	svc.(*importService).flowService = flowSvc

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content, DryRun: true})

	require.Nil(t, err)
	assert.Equal(t, statusSuccess, resp.Results[len(resp.Results)-1].Status)
}

func TestImportResources_FlowKeepsProjectID(t *testing.T) {
	flowSvc := &fakeFlowService{
		byID:  map[string]*providers.CompleteFlowDefinition{},
		byKey: map[string]*providers.CompleteFlowDefinition{},
	}

	svc := newFlowImportService(flowSvc)

	content := strings.Join([]string{
		"resource_type: flow",
		"handle: project-login",
		"name: Project Login",
		"flowType: AUTHENTICATION",
		"ouId: ou-1",
		"projectId: project-1",
		"nodes: []",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, flowSvc.created, 1)
	assert.Equal(t, "project-1", flowSvc.created[0].ProjectID)
}

func TestImportResources_FlowUpsertCreatePreservesID(t *testing.T) {
	flowSvc := &fakeFlowService{
		byID:  map[string]*providers.CompleteFlowDefinition{},
		byKey: map[string]*providers.CompleteFlowDefinition{},
	}

	svc := newFlowImportService(flowSvc)

	content := strings.Join([]string{
		"resource_type: flow",
		"id: missing-flow-id",
		"handle: registration-flow",
		"name: Updated Registration Flow",
		"flowType: REGISTRATION",
		"ouId: ou-1",
		"nodes: []",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	assert.Equal(t, "missing-flow-id", resp.Results[0].ResourceID)
	assert.Len(t, flowSvc.created, 1)
	assert.Equal(t, "missing-flow-id", flowSvc.created[0].ID)
	assert.Len(t, flowSvc.updated, 0)
	assert.Empty(t, flowSvc.refused, "the flow is looked up, so no update of it is attempted")
}

func TestImportResources_FlowKeepsItsOrganizationUnit(t *testing.T) {
	flowSvc := &fakeFlowService{
		byID:  map[string]*providers.CompleteFlowDefinition{},
		byKey: map[string]*providers.CompleteFlowDefinition{},
	}
	svc := newFlowImportService(flowSvc)
	content := strings.Join([]string{
		"resource_type: flow",
		"id: owned-flow-id",
		"handle: owned-flow",
		"name: Owned Flow",
		"flowType: AUTHENTICATION",
		"ouId: ou-1",
		"nodes: []",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, flowSvc.created, 1)
	assert.Equal(t, "ou-1", flowSvc.created[0].OUID)
}

func TestImportResources_FlowOrganizationUnit(t *testing.T) {
	flowDoc := func(owner string) string {
		lines := []string{
			"resource_type: flow",
			"id: owned-flow-id",
			"handle: owned-flow",
			"name: Owned Flow",
			"flowType: AUTHENTICATION",
		}
		if owner != "" {
			lines = append(lines, owner)
		}
		return strings.Join(append(lines, "nodes: []", ""), "\n")
	}
	existing := func() *fakeFlowService {
		flow := &providers.CompleteFlowDefinition{
			ID: "owned-flow-id", Handle: "owned-flow", Name: "Owned Flow",
			FlowType: providers.FlowTypeAuthentication, OUID: "ou-1",
		}
		return &fakeFlowService{
			byID:       map[string]*providers.CompleteFlowDefinition{"owned-flow-id": flow},
			byKey:      map[string]*providers.CompleteFlowDefinition{"AUTHENTICATION:owned-flow": flow},
			ouIDByPath: map[string]string{"default": "ou-1", "other": "ou-2"},
		}
	}

	tests := []struct {
		name         string
		owner        string
		dryRun       bool
		wantStatus   string
		wantCode     string
		wantUpdated  int
		wantOwnerSet string
	}{
		{name: "handle resolved to the id", owner: "ouHandle: default", wantStatus: statusSuccess,
			wantUpdated: 1, wantOwnerSet: "ou-1"},
		{name: "id wins over the handle", owner: "ouId: ou-1\nouHandle: other", wantStatus: statusSuccess,
			wantUpdated: 1, wantOwnerSet: "ou-1"},
		{name: "no owner is refused", owner: "", wantStatus: statusFailed, wantCode: flowmgt.ErrorFlowOURequired.Code},
		{name: "unknown handle is refused", owner: "ouHandle: nowhere", wantStatus: statusFailed,
			wantCode: flowmgt.ErrorInvalidFlowOU.Code},
		{name: "dry run without an owner is refused", owner: "", dryRun: true, wantStatus: statusFailed,
			wantCode: flowmgt.ErrorFlowOURequired.Code},
		{name: "dry run accepts the owner the flow has", owner: "ouHandle: default", dryRun: true,
			wantStatus: statusSuccess},
		{name: "dry run refuses another owner by id", owner: "ouId: ou-2", dryRun: true, wantStatus: statusFailed,
			wantCode: flowmgt.ErrorOUUpdateNotAllowed.Code},
		{name: "dry run refuses another owner by handle", owner: "ouHandle: other", dryRun: true,
			wantStatus: statusFailed, wantCode: flowmgt.ErrorOUUpdateNotAllowed.Code},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			flowSvc := existing()
			svc := newImportService(
				nil, nil, nil, flowSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
				discardingBus{})

			resp, err := svc.ImportResources(context.Background(), &ImportRequest{
				Content: flowDoc(tc.owner),
				DryRun:  tc.dryRun,
				Options: &ImportOptions{
					Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime,
				},
			})

			require.Nil(t, err)
			require.Len(t, resp.Results, 1)
			assert.Equal(t, tc.wantStatus, resp.Results[0].Status)
			assert.Equal(t, tc.wantCode, resp.Results[0].Code)
			assert.Len(t, flowSvc.updated, tc.wantUpdated)
			assert.Empty(t, flowSvc.created)
			if tc.wantOwnerSet != "" {
				assert.Equal(t, tc.wantOwnerSet, flowSvc.updated[0].OUID)
				assert.Empty(t, flowSvc.updated[0].OUHandle)
			}
		})
	}
}

func TestImportResources_FlowUpsertDuplicateHandleFallsBackToHandleUpdate(t *testing.T) {
	flowSvc := &fakeFlowService{
		byID: map[string]*providers.CompleteFlowDefinition{
			"existing-flow-id": {
				ID:       "existing-flow-id",
				Handle:   "registration-flow",
				Name:     "Existing Registration Flow",
				FlowType: providers.FlowTypeRegistration,
			},
		},
		byKey: map[string]*providers.CompleteFlowDefinition{},
	}
	flowSvc.byKey[string(providers.FlowTypeRegistration)+":registration-flow"] = flowSvc.byID["existing-flow-id"]

	svc := newFlowImportService(flowSvc)

	content := strings.Join([]string{
		"resource_type: flow",
		"id: missing-flow-id",
		"handle: registration-flow",
		"name: Updated Registration Flow",
		"flowType: REGISTRATION",
		"ouId: ou-1",
		"nodes: []",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	assert.Equal(t, "existing-flow-id", resp.Results[0].ResourceID)
	assert.Len(t, flowSvc.created, 0)
	assert.Len(t, flowSvc.updated, 1)
	assert.Equal(t, "registration-flow", flowSvc.updated[0].Handle)
	assert.Empty(t, flowSvc.refused, "the flow is looked up by handle, so no create of it is attempted")
}

func TestImportResources_ApplicationFlowReferencesAreRemappedFromFlowAlias(t *testing.T) {
	flowSvc := &fakeFlowService{
		byID: map[string]*providers.CompleteFlowDefinition{
			"existing-registration-flow-id": {
				ID:       "existing-registration-flow-id",
				Handle:   "registration-flow",
				Name:     "Existing Registration Flow",
				FlowType: providers.FlowTypeRegistration,
			},
		},
		byKey: map[string]*providers.CompleteFlowDefinition{},
	}
	flowSvc.byKey[string(providers.FlowTypeRegistration)+":registration-flow"] =
		flowSvc.byID["existing-registration-flow-id"]

	appSvc := &fakeApplicationService{existing: map[string]*providers.Application{}}
	svc := newImportService(
		appSvc, nil, nil, flowSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: flow",
		"id: missing-registration-flow-id",
		"handle: registration-flow",
		"name: Updated Registration Flow",
		"flowType: REGISTRATION",
		"ouId: ou-1",
		"nodes: []",
		"",
		"---",
		"resource_type: application",
		"name: My App",
		"authFlowId: auth-flow-1",
		"registrationFlowId: missing-registration-flow-id",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 2)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	assert.Equal(t, "existing-registration-flow-id", resp.Results[0].ResourceID)
	importedApps := append([]*model.ApplicationDTO{}, appSvc.updated...)
	importedApps = append(importedApps, appSvc.created...)
	require.Len(t, importedApps, 1)
	assert.Equal(t, "existing-registration-flow-id", importedApps[0].RegistrationFlowID)
}

//nolint:dupl // Test pattern repeated across resource types to verify ID preservation behavior
func TestImportResources_ThemeUpsertCreatePreservesID(t *testing.T) {
	themeSvc := &fakeThemeService{byID: map[string]*thememgt.Theme{}, byHandle: map[string]*thememgt.Theme{}}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, themeSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: theme",
		"id: thm-123",
		"handle: default-theme",
		"displayName: Default Theme",
		"theme:",
		"  colorSchemes:",
		"    light: {}",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	assert.Equal(t, "thm-123", resp.Results[0].ResourceID)
	assert.Len(t, themeSvc.created, 1)
	assert.Equal(t, "thm-123", themeSvc.created[0].ID)
}

// A theme document can place the theme in a project, on create and on upsert.
func TestImportResources_ThemeKeepsProject(t *testing.T) {
	themeSvc := &fakeThemeService{byID: map[string]*thememgt.Theme{}, byHandle: map[string]*thememgt.Theme{}}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, themeSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})
	content := strings.Join([]string{
		"resource_type: theme",
		"id: thm-123",
		"handle: default-theme",
		"displayName: Default Theme",
		"projectId: project-1",
		"theme:",
		"  colorSchemes:",
		"    light: {}",
		"",
	}, "\n")

	_, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})
	require.Nil(t, err)
	require.Len(t, themeSvc.created, 1)
	assert.Equal(t, "project-1", themeSvc.created[0].ProjectID)

	_, err = svc.ImportResources(context.Background(), &ImportRequest{Content: content})
	require.Nil(t, err)
	require.Len(t, themeSvc.updated, 1)
	assert.Equal(t, "project-1", themeSvc.updated[0].ProjectID)
}

func layoutImportContent() string {
	return strings.Join([]string{
		"resource_type: layout",
		"id: lay-123",
		"handle: default-layout",
		"displayName: Default Layout",
		"layout:",
		"  head:",
		"    stylesheets: []",
		"",
	}, "\n")
}

func newLayoutImportService(layoutSvc *fakeLayoutService) ImportServiceInterface {
	return newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, layoutSvc, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})
}

// Upsert with an ID that does not exist falls back to a create that preserves the ID.
func TestImportResources_LayoutUpsertCreatePreservesID(t *testing.T) {
	layoutSvc := &fakeLayoutService{byID: map[string]*layoutmgt.Layout{}, byHandle: map[string]*layoutmgt.Layout{}}
	svc := newLayoutImportService(layoutSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: layoutImportContent(),
		Options: &ImportOptions{Upsert: boolPtr(true)},
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	assert.Equal(t, "lay-123", resp.Results[0].ResourceID)
	require.Len(t, layoutSvc.created, 1)
	assert.Equal(t, "lay-123", layoutSvc.created[0].ID)
	assert.Empty(t, layoutSvc.updated)
}

// Upsert with an existing ID updates in place instead of creating.
func TestImportResources_LayoutUpsertUpdatesExisting(t *testing.T) {
	layoutSvc := &fakeLayoutService{
		byID:     map[string]*layoutmgt.Layout{"lay-123": {ID: "lay-123", Handle: "default-layout"}},
		byHandle: map[string]*layoutmgt.Layout{"default-layout": {ID: "lay-123", Handle: "default-layout"}},
	}
	svc := newLayoutImportService(layoutSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: layoutImportContent(),
		Options: &ImportOptions{Upsert: boolPtr(true)},
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	assert.Equal(t, "lay-123", resp.Results[0].ResourceID)
	require.Len(t, layoutSvc.updated, 1)
	assert.Empty(t, layoutSvc.created)
}

// An error from the update of an existing layout surfaces as a failed update outcome without attempting
// a create.
//
//nolint:dupl // Parallel error-path tests differ only by the failing operation and error code.
func TestImportResources_LayoutUpsertUpdateError(t *testing.T) {
	layoutSvc := &fakeLayoutService{
		byID:     map[string]*layoutmgt.Layout{"lay-123": {ID: "lay-123", Handle: "default-layout"}},
		byHandle: map[string]*layoutmgt.Layout{"default-layout": {ID: "lay-123", Handle: "default-layout"}},
		updateErr: &tidcommon.ServiceError{
			Type:  tidcommon.ServerErrorType,
			Code:  "LAY-5000",
			Error: tidcommon.I18nMessage{DefaultValue: "update failed"},
		},
	}
	svc := newLayoutImportService(layoutSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: layoutImportContent(),
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true)},
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	assert.Equal(t, "LAY-5000", resp.Results[0].Code)
	assert.Empty(t, layoutSvc.created)
}

// When the layout does not exist and its create fails, it surfaces as a failed create outcome.
//
//nolint:dupl // Parallel error-path tests differ only by the failing operation and error code.
func TestImportResources_LayoutUpsertCreateError(t *testing.T) {
	layoutSvc := &fakeLayoutService{
		byID:     map[string]*layoutmgt.Layout{},
		byHandle: map[string]*layoutmgt.Layout{},
		createErr: &tidcommon.ServiceError{
			Type:  tidcommon.ServerErrorType,
			Code:  "LAY-5001",
			Error: tidcommon.I18nMessage{DefaultValue: "create failed"},
		},
	}
	svc := newLayoutImportService(layoutSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: layoutImportContent(),
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true)},
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	assert.Equal(t, "LAY-5001", resp.Results[0].Code)
	assert.Empty(t, layoutSvc.updated)
}

// Without upsert, a create that preserves the ID is issued directly.
func TestImportResources_LayoutCreatePreservesID(t *testing.T) {
	layoutSvc := &fakeLayoutService{byID: map[string]*layoutmgt.Layout{}, byHandle: map[string]*layoutmgt.Layout{}}
	svc := newLayoutImportService(layoutSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: layoutImportContent(),
		Options: &ImportOptions{Upsert: boolPtr(false)},
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	assert.Equal(t, "lay-123", resp.Results[0].ResourceID)
	require.Len(t, layoutSvc.created, 1)
	assert.Equal(t, "lay-123", layoutSvc.created[0].ID)
}

// Without upsert, a create failure surfaces as a failed create outcome.
func TestImportResources_LayoutCreateError(t *testing.T) {
	layoutSvc := &fakeLayoutService{
		byID:     map[string]*layoutmgt.Layout{},
		byHandle: map[string]*layoutmgt.Layout{},
		createErr: &tidcommon.ServiceError{
			Type:  tidcommon.ServerErrorType,
			Code:  "LAY-5001",
			Error: tidcommon.I18nMessage{DefaultValue: "create failed"},
		},
	}
	svc := newLayoutImportService(layoutSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: layoutImportContent(),
		Options: &ImportOptions{Upsert: boolPtr(false), ContinueOnError: boolPtr(true)},
	})

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	assert.Equal(t, "LAY-5001", resp.Results[0].Code)
}

//nolint:dupl // Test pattern repeated across resource types to verify ID preservation behavior
func TestImportResources_EntityTypeUpsertCreatePreservesID(t *testing.T) {
	entityTypeSvc := &fakeEntityTypeService{
		byID:     map[string]*entitytype.EntityType{},
		byHandle: map[string]*entitytype.EntityType{},
	}
	svc := newImportService(
		nil, nil, nil, nil, nil, entityTypeSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: user_type",
		"id: usrs-123",
		"handle: customer",
		"displayName: Customer",
		"ouId: ou-1",
		"schema:",
		"  type: object",
		"  properties: {}",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	assert.Equal(t, "usrs-123", resp.Results[0].ResourceID)
	assert.Len(t, entityTypeSvc.created, 1)
	assert.Equal(t, "usrs-123", entityTypeSvc.created[0].ID)
	assert.Equal(t, "customer", entityTypeSvc.created[0].Handle)
	assert.Equal(t, "Customer", entityTypeSvc.created[0].DisplayName)
	assert.Equal(t, "Customer", resp.Results[0].ResourceName)
}

// An upsert of a user type that does not exist creates it without first attempting an update, so the
// entity type service records no failed update for it.
func TestImportResources_EntityTypeUpsertCreatesAMissingTypeWithoutAnUpdate(t *testing.T) {
	entityTypeSvc := &fakeEntityTypeService{}
	svc := newImportService(
		nil, nil, nil, nil, nil, entityTypeSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: upsertedUserType("usrs-1")})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status, resp.Results[0].Message)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	assert.Empty(t, entityTypeSvc.updateAttempts)
	require.Len(t, entityTypeSvc.created, 1)
	assert.Equal(t, "usrs-1", entityTypeSvc.created[0].ID)
}

func TestImportResources_EntityTypeUpsertUpdatesAnExistingType(t *testing.T) {
	entityTypeSvc := &fakeEntityTypeService{
		byID:     map[string]*entitytype.EntityType{"usrs-1": {ID: "usrs-1", Handle: "customer"}},
		byHandle: map[string]*entitytype.EntityType{},
	}
	svc := newImportService(
		nil, nil, nil, nil, nil, entityTypeSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: upsertedUserType("usrs-1")})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status, resp.Results[0].Message)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	assert.Equal(t, []string{"usrs-1"}, entityTypeSvc.updateAttempts)
	assert.Empty(t, entityTypeSvc.created)
}

// A user type whose existence cannot be determined is neither updated nor created.
func TestImportResources_EntityTypeUpsertFailsWhenTheLookupFails(t *testing.T) {
	entityTypeSvc := &fakeEntityTypeService{getErr: &tidcommon.InternalServerError}
	svc := newImportService(
		nil, nil, nil, nil, nil, entityTypeSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: upsertedUserType("usrs-1")})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, tidcommon.InternalServerError.Code, resp.Results[0].Code)
	assert.Empty(t, entityTypeSvc.updateAttempts)
	assert.Empty(t, entityTypeSvc.created)
}

// upsertedUserType is the document of a user type with id, imported with the default upsert.
func upsertedUserType(id string) string {
	return strings.Join([]string{
		"resource_type: user_type",
		"id: " + id,
		"handle: customer",
		"displayName: Customer",
		"ouId: ou-1",
		"schema:",
		"  email:",
		"    type: string",
		"",
	}, "\n")
}

func TestImportResources_UpsertCreatePreservesIDsAcrossResourceTypes(t *testing.T) {
	ouSvc := &fakeOUService{existing: map[string]ou.OrganizationUnit{}}
	themeSvc := &fakeThemeService{byID: map[string]*thememgt.Theme{}, byHandle: map[string]*thememgt.Theme{}}
	entityTypeSvc := &fakeEntityTypeService{
		byID:     map[string]*entitytype.EntityType{},
		byHandle: map[string]*entitytype.EntityType{},
	}
	flowSvc := &fakeFlowService{
		byID:  map[string]*providers.CompleteFlowDefinition{},
		byKey: map[string]*providers.CompleteFlowDefinition{},
	}

	svc := newImportService(
		nil, nil, nil, flowSvc, ouSvc, entityTypeSvc,
		nil, nil, nil, nil, themeSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, discardingBus{})

	content := strings.Join([]string{
		"resource_type: organization_unit",
		"id: ou-123",
		"handle: eng",
		"name: Engineering",
		"description: Engineering OU",
		"",
		"---",
		"resource_type: theme",
		"id: thm-123",
		"handle: default-theme",
		"displayName: Default Theme",
		"theme:",
		"  colorSchemes:",
		"    light: {}",
		"",
		"---",
		"resource_type: user_type",
		"id: usrs-123",
		"handle: customer",
		"displayName: Customer",
		"ouId: ou-123",
		"schema:",
		"  type: object",
		"  properties: {}",
		"",
		"---",
		"resource_type: flow",
		"id: flow-123",
		"handle: registration-flow",
		"name: Registration Flow",
		"flowType: REGISTRATION",
		"ouId: ou-1",
		"nodes: []",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.NotNil(t, resp.Summary)
	assert.Equal(t, 4, resp.Summary.Imported)
	assert.Equal(t, 0, resp.Summary.Failed)
	require.Len(t, resp.Results, 4)

	assert.Equal(t, "ou-123", resp.Results[0].ResourceID)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)

	assert.Equal(t, "usrs-123", resp.Results[1].ResourceID)
	assert.Equal(t, statusSuccess, resp.Results[1].Status)
	assert.Equal(t, operationCreate, resp.Results[1].Operation)

	assert.Equal(t, "flow-123", resp.Results[2].ResourceID)
	assert.Equal(t, statusSuccess, resp.Results[2].Status)
	assert.Equal(t, operationCreate, resp.Results[2].Operation)

	assert.Equal(t, "thm-123", resp.Results[3].ResourceID)
	assert.Equal(t, statusSuccess, resp.Results[3].Status)
	assert.Equal(t, operationCreate, resp.Results[3].Operation)

	require.Len(t, ouSvc.created, 1)
	assert.Equal(t, "ou-123", ouSvc.created[0].ID)

	require.Len(t, entityTypeSvc.created, 1)
	assert.Equal(t, "usrs-123", entityTypeSvc.created[0].ID)

	require.Len(t, flowSvc.created, 1)
	assert.Equal(t, "flow-123", flowSvc.created[0].ID)

	require.Len(t, themeSvc.created, 1)
	assert.Equal(t, "thm-123", themeSvc.created[0].ID)
}

func TestImportResources_EntityTypeOUHandlePassedToService(t *testing.T) {
	entityTypeSvc := &fakeEntityTypeService{
		byID:     map[string]*entitytype.EntityType{},
		byHandle: map[string]*entitytype.EntityType{},
	}
	svc := newImportService(
		nil, nil, nil, nil, nil, entityTypeSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: user_type",
		"id: usrs-123",
		"handle: customer",
		"displayName: Customer",
		"ouHandle: default",
		"schema:",
		"  type: object",
		"  properties: {}",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, entityTypeSvc.created, 1)
	assert.Equal(t, "default", entityTypeSvc.created[0].OUHandle)
	assert.Equal(t, "", entityTypeSvc.created[0].OUID)
}

func TestImportResources_AgentTypeDefaultsToAgentCategory(t *testing.T) {
	entityTypeSvc := &fakeEntityTypeService{
		byID:     map[string]*entitytype.EntityType{},
		byHandle: map[string]*entitytype.EntityType{},
	}
	svc := newImportService(
		nil, nil, nil, nil, nil, entityTypeSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: agent_type",
		"id: agtt-123",
		"handle: support-agent",
		"displayName: Support Agent",
		"ouId: ou-1",
		"schema:",
		"  type: object",
		"  properties: {}",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	assert.Equal(t, "agtt-123", resp.Results[0].ResourceID)
	require.Len(t, entityTypeSvc.created, 1)
	assert.Equal(t, "agtt-123", entityTypeSvc.created[0].ID)
	require.Len(t, entityTypeSvc.createCategories, 1)
	assert.Equal(t, entitytype.TypeCategoryAgent, entityTypeSvc.createCategories[0])
}

func TestImportResources_EntityTypeExplicitCategory(t *testing.T) {
	tests := []struct {
		name         string
		resourceType string
		id           string
		category     string
		want         entitytype.TypeCategory
	}{
		{
			name:         "agent type, explicit category takes precedence",
			resourceType: "agent_type", id: "agtt-124", category: "user",
			want: entitytype.TypeCategoryUser,
		},
		{
			name:         "user type, explicit agent category still works",
			resourceType: "user_type", id: "usrs-124", category: "agent",
			want: entitytype.TypeCategoryAgent,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entityTypeSvc := &fakeEntityTypeService{
				byID:     map[string]*entitytype.EntityType{},
				byHandle: map[string]*entitytype.EntityType{},
			}
			svc := newImportService(
				nil, nil, nil, nil, nil, entityTypeSvc, nil, nil, nil, nil,
				nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, discardingBus{})

			content := strings.Join([]string{
				"resource_type: " + tt.resourceType,
				"id: " + tt.id,
				"handle: support-agent",
				"displayName: Support Agent",
				"category: " + tt.category,
				"ouId: ou-1",
				"schema:",
				"  type: object",
				"  properties: {}",
				"",
			}, "\n")

			resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

			require.Nil(t, err)
			require.Len(t, resp.Results, 1)
			assert.Equal(t, statusSuccess, resp.Results[0].Status)
			require.Len(t, entityTypeSvc.createCategories, 1)
			assert.Equal(t, tt.want, entityTypeSvc.createCategories[0])
		})
	}
}

func TestImportResources_StripsClientSecretForPublicClientWithNoneAuthMethod(t *testing.T) {
	content := strings.Join([]string{
		"resource_type: application",
		"id: app-1",
		"name: My App",
		"authFlowId: flow-1",
		"inboundAuthConfig:",
		"  - type: oauth2",
		"    config:",
		"      clientId: app-client",
		"      clientSecret: should-be-removed",
		"      redirectUris:",
		"        - https://localhost:3000/callback",
		"      grantTypes:",
		"        - authorization_code",
		"      responseTypes:",
		"        - code",
		"      tokenEndpointAuthMethod: none",
		"      pkceRequired: true",
		"      publicClient: true",
		"",
	}, "\n")
	appSvc, resp, err := runOAuthClientSecretImport(t, content)

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, appSvc.created, 1)
	require.Len(t, appSvc.created[0].InboundAuthConfig, 1)
	require.NotNil(t, appSvc.created[0].InboundAuthConfig[0].OAuthConfig)
	assert.Equal(t, "", appSvc.created[0].InboundAuthConfig[0].OAuthConfig.ClientSecret)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
}

func TestImportResources_KeepsClientSecretForConfidentialClient(t *testing.T) {
	content := strings.Join([]string{
		"resource_type: application",
		"id: app-1",
		"name: My App",
		"authFlowId: flow-1",
		"inboundAuthConfig:",
		"  - type: oauth2",
		"    config:",
		"      clientId: app-client",
		"      clientSecret: keep-me",
		"      redirectUris:",
		"        - https://localhost:3000/callback",
		"      grantTypes:",
		"        - authorization_code",
		"      responseTypes:",
		"        - code",
		"      tokenEndpointAuthMethod: client_secret_basic",
		"      publicClient: false",
		"",
	}, "\n")
	appSvc, resp, err := runOAuthClientSecretImport(t, content)

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, appSvc.created, 1)
	require.Len(t, appSvc.created[0].InboundAuthConfig, 1)
	require.NotNil(t, appSvc.created[0].InboundAuthConfig[0].OAuthConfig)
	assert.Equal(t, "keep-me", appSvc.created[0].InboundAuthConfig[0].OAuthConfig.ClientSecret)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
}

func TestImportResources_StripsClientSecretForPrivateKeyJWTClient(t *testing.T) {
	content := strings.Join([]string{
		"resource_type: application",
		"id: app-1",
		"name: My App",
		"authFlowId: flow-1",
		"inboundAuthConfig:",
		"  - type: oauth2",
		"    config:",
		"      clientId: app-client",
		"      clientSecret: should-be-removed",
		"      redirectUris:",
		"        - https://localhost:3000/callback",
		"      grantTypes:",
		"        - authorization_code",
		"      responseTypes:",
		"        - code",
		"      tokenEndpointAuthMethod: private_key_jwt",
		"      publicClient: false",
		"      certificate:",
		"        type: JWKS_URI",
		"        value: https://localhost:3000/jwks",
		"",
	}, "\n")
	appSvc, resp, err := runOAuthClientSecretImport(t, content)

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, appSvc.created, 1)
	require.Len(t, appSvc.created[0].InboundAuthConfig, 1)
	require.NotNil(t, appSvc.created[0].InboundAuthConfig[0].OAuthConfig)
	assert.Equal(t, "", appSvc.created[0].InboundAuthConfig[0].OAuthConfig.ClientSecret)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
}

func TestImportResources_CarriesOAuthTokenBindingFlags(t *testing.T) {
	content := strings.Join([]string{
		"resource_type: application",
		"id: app-1",
		"name: My App",
		"authFlowId: flow-1",
		"inboundAuthConfig:",
		"  - type: oauth2",
		"    config:",
		"      clientId: app-client",
		"      clientSecret: keep-me",
		"      grantTypes:",
		"        - authorization_code",
		"      tokenEndpointAuthMethod: client_secret_basic",
		"      dpopBoundAccessTokens: true",
		"      includeActClaim: true",
		"",
	}, "\n")
	appSvc, resp, err := runOAuthClientSecretImport(t, content)

	require.Nil(t, err)
	require.NotNil(t, resp)
	require.Len(t, appSvc.created, 1)
	require.Len(t, appSvc.created[0].InboundAuthConfig, 1)
	require.NotNil(t, appSvc.created[0].InboundAuthConfig[0].OAuthConfig)
	assert.True(t, appSvc.created[0].InboundAuthConfig[0].OAuthConfig.DPoPBoundAccessTokens)
	assert.True(t, appSvc.created[0].InboundAuthConfig[0].OAuthConfig.IncludeActClaim)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
}

func TestOrderDocumentsByDependencies(t *testing.T) {
	docs := []parsedDocument{
		{ResourceType: resourceTypeAgent, Sequence: 4},
		{ResourceType: resourceTypeApplication, Sequence: 3},
		{ResourceType: resourceTypeFlow, Sequence: 2},
		{ResourceType: resourceTypeResourceServer, Sequence: 1},
		{ResourceType: resourceTypeConnection, Sequence: 0},
		{ResourceType: resourceTypeUser, Sequence: 5},
		{ResourceType: resourceTypeRole, Sequence: 6},
		{ResourceType: resourceTypeGroup, Sequence: 7},
	}

	ordered := orderDocumentsByDependencies(docs)
	require.Len(t, ordered, 8)
	assert.Equal(t, resourceTypeConnection, ordered[0].ResourceType)
	assert.Equal(t, resourceTypeResourceServer, ordered[1].ResourceType)
	// Groups and roles precede the flows that assign them. Their members and assignments are added after the
	// agents, in a later pass.
	assert.Equal(t, resourceTypeGroup, ordered[2].ResourceType)
	assert.Equal(t, resourceTypeRole, ordered[3].ResourceType)
	assert.Equal(t, resourceTypeFlow, ordered[4].ResourceType)
	assert.Equal(t, resourceTypeApplication, ordered[5].ResourceType)
	assert.Equal(t, resourceTypeUser, ordered[6].ResourceType)
	assert.Equal(t, resourceTypeAgent, ordered[7].ResourceType)
}

func TestOrderDocumentsByDependencies_ImportsAProjectBeforeItsAuthorizationDetailTypes(t *testing.T) {
	ordered := orderDocumentsByDependencies([]parsedDocument{
		{ResourceType: resourceTypeAuthorizationDetailType, Sequence: 0},
		{ResourceType: resourceTypeProject, Sequence: 1},
	})

	require.Len(t, ordered, 2)
	assert.Equal(t, resourceTypeProject, ordered[0].ResourceType)
	assert.Equal(t, resourceTypeAuthorizationDetailType, ordered[1].ResourceType)
}

func TestImportResources_FileTargetReturnsError(t *testing.T) {
	tempHome := t.TempDir()

	config.ResetServerRuntime()
	t.Cleanup(config.ResetServerRuntime)
	require.NoError(t, config.InitializeServerRuntime(tempHome, &config.Config{
		DeclarativeResources: config.DeclarativeResources{Enabled: true},
	}))

	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: application\nid: app-1\nname: My App\nauthFlowId: flow-1\n",
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetFile},
	})

	require.Nil(t, resp)
	require.NotNil(t, err)
	assert.Equal(t, ErrorInvalidImportRequest.Code, err.Code)
	assert.Contains(t, err.ErrorDescription.DefaultValue, "file target is not supported")
}

func TestDeleteResource_RemovesDeclarativeFile(t *testing.T) {
	tempHome := t.TempDir()

	config.ResetServerRuntime()
	t.Cleanup(config.ResetServerRuntime)
	require.NoError(t, config.InitializeServerRuntime(tempHome, &config.Config{
		DeclarativeResources: config.DeclarativeResources{Enabled: true},
	}))

	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resourceDir := filepath.Join(tempHome, "config", "resources", "applications")
	require.NoError(t, os.MkdirAll(resourceDir, 0o750))
	require.NoError(t, os.WriteFile(
		filepath.Join(resourceDir, "app-1.yaml"),
		[]byte("resource_type: application\nid: app-1\nname: My App\nauthFlowId: flow-1\n"),
		0o600,
	))

	deleteResp, deleteErr := svc.DeleteResource(context.Background(), &DeleteResourceRequest{
		ResourceType: resourceTypeApplication,
		ResourceKey:  "app-1",
	})

	require.Nil(t, deleteErr)
	require.NotNil(t, deleteResp)
	assert.Equal(t, resourceTypeApplication, deleteResp.ResourceType)
	assert.Equal(t, "app-1", deleteResp.ResourceKey)

	_, statErr := os.Stat(filepath.Join(tempHome, "config", "resources", "applications", "app-1.yaml"))
	assert.True(t, os.IsNotExist(statErr))
}

func TestImportResources_ApplicationOUHandlePassedToService(t *testing.T) {
	appSvc := &fakeApplicationService{existing: map[string]*providers.Application{}}
	svc := newImportService(
		appSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: strings.Join([]string{
			"resource_type: application",
			"name: My App",
			"ouHandle: default",
			"",
		}, "\n"),
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, appSvc.created, 1)
	assert.Equal(t, "default", appSvc.created[0].OUHandle)
}

func TestImportResources_ApplicationTypePassedToService(t *testing.T) {
	appSvc := &fakeApplicationService{existing: map[string]*providers.Application{}}
	svc := newImportService(
		appSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: strings.Join([]string{
			"resource_type: application",
			"name: My App",
			"type: browser",
			"",
		}, "\n"),
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, appSvc.created, 1)
	assert.Equal(t, model.ApplicationTypeBrowser, appSvc.created[0].Type)
}

func TestImportResources_ApplicationAttestationPassedToService(t *testing.T) {
	appSvc := &fakeApplicationService{existing: map[string]*providers.Application{}}
	svc := newImportService(
		appSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: strings.Join([]string{
			"resource_type: application",
			"name: My Mobile App",
			"type: mobile",
			"attestation:",
			"  devMode: true",
			"  android:",
			"    packageName: com.example.app",
			"    certificateSha256Digests:",
			"      - AA:BB:CC",
			"    serviceAccountCredentials: '{\"type\":\"service_account\"}'",
			"",
		}, "\n"),
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, appSvc.created, 1)

	attestation := appSvc.created[0].Attestation
	require.NotNil(t, attestation)
	assert.True(t, attestation.DevMode)
	require.NotNil(t, attestation.Android)
	assert.Equal(t, "com.example.app", attestation.Android.PackageName)
	assert.Equal(t, []string{"AA:BB:CC"}, attestation.Android.CertificateSha256Digests)
	assert.Equal(t, `{"type":"service_account"}`, attestation.Android.ServiceAccountCredentials)
}

func TestImportResources_ApplicationPasskeyAllowedOriginsPassedToService(t *testing.T) {
	appSvc := &fakeApplicationService{existing: map[string]*providers.Application{}}
	svc := newImportService(
		appSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: strings.Join([]string{
			"resource_type: application",
			"name: My App",
			"type: browser",
			"passkeyAllowedOrigins:",
			"  - https://login.example.com",
			"",
		}, "\n"),
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, appSvc.created, 1)
	assert.Equal(t, []string{"https://login.example.com"}, appSvc.created[0].PasskeyAllowedOrigins)
}

func TestImportResources_ApplicationAuthFlowHandlePassedToService(t *testing.T) {
	appSvc := &fakeApplicationService{existing: map[string]*providers.Application{}}
	svc := newImportService(
		appSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: strings.Join([]string{
			"resource_type: application",
			"name: My App",
			"authFlowHandle: login-flow",
			"",
		}, "\n"),
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, appSvc.created, 1)
	assert.Equal(t, "login-flow", appSvc.created[0].AuthFlowHandle)
}

func TestImportResources_ApplicationRegistrationFlowHandlePassedToService(t *testing.T) {
	appSvc := &fakeApplicationService{existing: map[string]*providers.Application{}}
	svc := newImportService(
		appSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: strings.Join([]string{
			"resource_type: application",
			"name: My App",
			"registrationFlowHandle: reg-flow",
			"isRegistrationFlowEnabled: true",
			"",
		}, "\n"),
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, appSvc.created, 1)
	assert.Equal(t, "reg-flow", appSvc.created[0].RegistrationFlowHandle)
	assert.True(t, appSvc.created[0].IsRegistrationFlowEnabled)
}

func TestImportResources_ApplicationRecoveryFlowHandlePassedToService(t *testing.T) {
	appSvc := &fakeApplicationService{existing: map[string]*providers.Application{}}
	svc := newImportService(
		appSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: strings.Join([]string{
			"resource_type: application",
			"name: My App",
			"recoveryFlowHandle: recovery-flow",
			"isRecoveryFlowEnabled: true",
			"",
		}, "\n"),
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, appSvc.created, 1)
	assert.Equal(t, "recovery-flow", appSvc.created[0].RecoveryFlowHandle)
	assert.True(t, appSvc.created[0].IsRecoveryFlowEnabled)
}

func TestImportResources_DryRunSkipsApplicationHandleResolution(t *testing.T) {
	// With dry-run, handle resolution is skipped — unknown handles must not cause failure.
	appSvc := &fakeApplicationService{existing: map[string]*providers.Application{}}
	svc := newImportService(
		appSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: strings.Join([]string{
			"resource_type: application",
			"name: My App",
			"ouHandle: nonexistent-ou",
			"authFlowHandle: nonexistent-flow",
			"",
		}, "\n"),
		DryRun: true,
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Len(t, appSvc.created, 0)
}

// Agent import tests

type fakeAgentService struct {
	created  []*providers.Agent
	updated  []*agentmodel.UpdateAgentRequest
	existing map[string]*agentmodel.AgentGetResponse
	// credentials records the credentials set on each agent, and credentialErr refuses every set.
	credentials   map[string]json.RawMessage
	credentialErr *tidcommon.ServiceError
	// deleted records each agent deleted, and deleteErr refuses every delete.
	deleted   []string
	deleteErr *tidcommon.ServiceError
	// createErr, when set, is what CreateAgent refuses with.
	createErr *tidcommon.ServiceError
}

func (f *fakeAgentService) CreateAgent(
	_ context.Context, req *providers.Agent,
) (*agentmodel.AgentCompleteResponse, *tidcommon.ServiceError) {
	if f.createErr != nil {
		return nil, f.createErr
	}
	id := testAgentAttributeName(req.Attributes) + "-id"
	f.created = append(f.created, req)
	if f.existing == nil {
		f.existing = map[string]*agentmodel.AgentGetResponse{}
	}
	f.existing[id] = &agentmodel.AgentGetResponse{ID: id, Attributes: req.Attributes}
	return &agentmodel.AgentCompleteResponse{ID: id, Attributes: req.Attributes}, nil
}

func (f *fakeAgentService) GetAgent(
	_ context.Context, agentID string, _ bool,
) (*agentmodel.AgentGetResponse, *tidcommon.ServiceError) {
	if a, ok := f.existing[agentID]; ok {
		return a, nil
	}
	return nil, &tidcommon.ServiceError{
		Type:  tidcommon.ClientErrorType,
		Code:  agent.ErrorAgentNotFound.Code,
		Error: tidcommon.I18nMessage{DefaultValue: "not found"},
	}
}

func (f *fakeAgentService) UpdateAgent(
	_ context.Context, agentID string, req *agentmodel.UpdateAgentRequest,
) (*agentmodel.AgentCompleteResponse, *tidcommon.ServiceError) {
	if _, ok := f.existing[agentID]; !ok {
		return nil, &tidcommon.ServiceError{
			Type:  tidcommon.ClientErrorType,
			Code:  agent.ErrorAgentNotFound.Code,
			Error: tidcommon.I18nMessage{DefaultValue: "not found"},
		}
	}
	f.updated = append(f.updated, req)
	f.existing[agentID] = &agentmodel.AgentGetResponse{ID: agentID, Attributes: req.Attributes}
	return &agentmodel.AgentCompleteResponse{ID: agentID, Attributes: req.Attributes}, nil
}

func (f *fakeAgentService) UpdateAgentCredentials(
	_ context.Context, agentID string, credentials json.RawMessage,
) *tidcommon.ServiceError {
	if f.credentialErr != nil {
		return f.credentialErr
	}
	if f.credentials == nil {
		f.credentials = map[string]json.RawMessage{}
	}
	f.credentials[agentID] = credentials
	return nil
}

func testAgentAttributeName(attributes json.RawMessage) string {
	var attrs struct {
		Name string `json:"name"`
	}
	_ = json.Unmarshal(attributes, &attrs)
	return attrs.Name
}

const testAgentLogo = "avatar:shape=circle,variant=anonymous_entity,content=bot_head,colors=0"

const agentYAML = "resource_type: agent\n" +
	"id: agent-1\ntype: default\nouId: root\nattributes:\n  name: Test Agent\ndescription: desc\n" +
	"logoUrl: \"" + testAgentLogo + "\"\n"

func TestImportAgent_Create(t *testing.T) {
	agentSvc := &fakeAgentService{existing: map[string]*agentmodel.AgentGetResponse{}}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, agentSvc, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, svcErr := svc.ImportResources(context.Background(), &ImportRequest{Content: agentYAML})

	require.Nil(t, svcErr)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	assert.Len(t, agentSvc.created, 1)
	assert.JSONEq(t, `{"name":"Test Agent"}`, string(agentSvc.created[0].Attributes))
	assert.Equal(t, testAgentLogo, agentSvc.created[0].LogoURL)
}

// An update whose credential has no value keeps the stored one, as for a user. A credential with a value is set.
func TestImportAgent_UpdateKeepsACredentialCarryingNoValue(t *testing.T) {
	agentSvc := &fakeAgentService{existing: map[string]*agentmodel.AgentGetResponse{"agent-1": {ID: "agent-1"}}}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, agentSvc, nil, nil, nil, nil, nil,
		discardingBus{})
	agentWith := func(id, password string) string {
		return "resource_type: agent\nid: " + id + "\ntype: default\nouId: root\nattributes:\n  name: " + id +
			"\ncredentials:\n  password: \"" + password + "\"\n"
	}

	resp, svcErr := svc.ImportResources(context.Background(), &ImportRequest{Content: agentWith("agent-1", "")})

	require.Nil(t, svcErr)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status, resp.Results[0].Message)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	assert.Empty(t, agentSvc.credentials, "an empty credential was written over the stored one")

	resp, svcErr = svc.ImportResources(context.Background(), &ImportRequest{Content: agentWith("agent-1", "n3w")})

	require.Nil(t, svcErr)
	assert.Equal(t, statusSuccess, resp.Results[0].Status, resp.Results[0].Message)
	assert.JSONEq(t, `{"password":"n3w"}`, string(agentSvc.credentials["agent-1"]))
}

// A personal agent's credentials are its owner's to set, so an import that carries one is refused before the
// profile is written.
func TestImportAgent_UpdateRefusesAPersonalAgentsCredentialsBeforeWriting(t *testing.T) {
	agentSvc := &fakeAgentService{existing: map[string]*agentmodel.AgentGetResponse{
		"agent-1": {ID: "agent-1", Kind: providers.AgentKindPersonalAssistant}}}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, agentSvc, nil, nil, nil, nil, nil,
		discardingBus{})
	content := "resource_type: agent\nid: agent-1\ntype: default\nouId: root\nattributes:\n  name: agent-1\n" +
		"credentials:\n  password: \"n3w\"\n"

	resp, svcErr := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, svcErr)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, agent.ErrorPersonalAgentCredentialsNotUpdatable.Code, resp.Results[0].Code)
	assert.Empty(t, agentSvc.updated, "the profile was written before the credential was refused")
	assert.Empty(t, agentSvc.credentials)
}

// TestImportAgent_StateIgnored verifies that a state in an agent document does not fail the import
// and is reported as ignored.
func TestImportAgent_StateIgnored(t *testing.T) {
	for _, tc := range stateDocuments(agentYAML) {
		t.Run(tc.name, func(t *testing.T) {
			agentSvc := &fakeAgentService{existing: map[string]*agentmodel.AgentGetResponse{}}
			svc := newImportService(
				nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, agentSvc, nil, nil, nil, nil, nil,
				discardingBus{})

			var resp *ImportResponse
			var svcErr *tidcommon.ServiceError
			resp, svcErr = svc.ImportResources(context.Background(), &ImportRequest{Content: tc.content})

			require.Nil(t, svcErr)
			require.Len(t, resp.Results, 1)
			assert.Equal(t, statusSuccess, resp.Results[0].Status)
			require.Len(t, agentSvc.created, 1)
			assert.Equal(t, tc.warnings, strings.Count(resp.Results[0].Message, "State in the document was ignored"))
		})
	}
}

// An agent is created with the credentials its type declares; others are written after the create.
func TestImportAgent_CreateCarriesTheCredentialsItsTypeDeclares(t *testing.T) {
	agentSvc := &fakeAgentService{existing: map[string]*agentmodel.AgentGetResponse{}}
	typeSvc := &fakeEntityTypeService{byHandle: map[string]*entitytype.EntityType{
		"default": {Handle: "default", Schema: json.RawMessage(
			`{"name":{"type":"string"},"apiKey":{"type":"string","required":true,"credential":true}}`)},
	}}
	svc := newImportService(
		nil, nil, nil, nil, nil, typeSvc, nil, nil, nil, nil, nil, nil, nil, nil, agentSvc, nil, nil, nil, nil, nil,
		discardingBus{})

	content := agentYAML + "credentials:\n  apiKey: key\n  pin: \"1234\"\n"
	resp, svcErr := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, svcErr)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status, resp.Results[0].Message)
	require.Len(t, agentSvc.created, 1)
	assert.JSONEq(t, `{"name":"Test Agent","apiKey":"key"}`, string(agentSvc.created[0].Attributes))
	assert.JSONEq(t, `{"pin":"1234"}`, string(agentSvc.credentials["Test Agent-id"]))
}

func TestImportAgent_CreateCarriesKind(t *testing.T) {
	agentSvc := &fakeAgentService{existing: map[string]*agentmodel.AgentGetResponse{}}
	typeSvc := &fakeEntityTypeService{byHandle: map[string]*entitytype.EntityType{
		"default": {Handle: "default", Schema: json.RawMessage(`{"name":{"type":"string"}}`)},
	}}
	svc := newImportService(
		nil, nil, nil, nil, nil, typeSvc, nil, nil, nil, nil, nil, nil, nil, nil, agentSvc, nil, nil, nil, nil, nil,
		discardingBus{})

	content := agentYAML + "owner:\n  id: user-1\nkind: " + string(providers.AgentKindPersonalAssistant) + "\n"
	resp, svcErr := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, svcErr)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, agentSvc.created, 1)
	assert.Equal(t, providers.AgentKindPersonalAssistant, agentSvc.created[0].Kind)
	assert.Equal(t, "user-1", agentSvc.created[0].Owner.ID)
}

func TestImportAgent_UpsertUpdate(t *testing.T) {
	agentSvc := &fakeAgentService{existing: map[string]*agentmodel.AgentGetResponse{
		"agent-1": {ID: "agent-1", Attributes: json.RawMessage(`{"name":"Test Agent"}`)},
	}}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, agentSvc, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, svcErr := svc.ImportResources(context.Background(), &ImportRequest{
		Content: agentYAML,
		Options: &ImportOptions{Upsert: boolPtr(true)},
	})

	require.Nil(t, svcErr)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	assert.Len(t, agentSvc.updated, 1)
	assert.Equal(t, testAgentLogo, agentSvc.updated[0].LogoURL)
}

func TestImportAgent_UpsertFallbackCreate(t *testing.T) {
	agentSvc := &fakeAgentService{existing: map[string]*agentmodel.AgentGetResponse{}}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, agentSvc, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, svcErr := svc.ImportResources(context.Background(), &ImportRequest{
		Content: agentYAML,
		Options: &ImportOptions{Upsert: boolPtr(true)},
	})

	require.Nil(t, svcErr)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	assert.Len(t, agentSvc.created, 1)
}

func TestImportAgent_DryRunCreate(t *testing.T) {
	agentSvc := &fakeAgentService{existing: map[string]*agentmodel.AgentGetResponse{}}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, agentSvc, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, svcErr := svc.ImportResources(context.Background(), &ImportRequest{
		Content: agentYAML,
		DryRun:  true,
	})

	require.Nil(t, svcErr)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	assert.Empty(t, agentSvc.created)
}

func TestImportAgent_DryRunUpsert(t *testing.T) {
	agentSvc := &fakeAgentService{existing: map[string]*agentmodel.AgentGetResponse{
		"agent-1": {ID: "agent-1", Attributes: json.RawMessage(`{"name":"Test Agent"}`)},
	}}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, agentSvc, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, svcErr := svc.ImportResources(context.Background(), &ImportRequest{
		Content: agentYAML,
		DryRun:  true,
		Options: &ImportOptions{Upsert: boolPtr(true)},
	})

	require.Nil(t, svcErr)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	assert.Empty(t, agentSvc.updated)
}

func TestImportAgent_NilAdapter(t *testing.T) {
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, svcErr := svc.ImportResources(context.Background(), &ImportRequest{Content: agentYAML})

	require.Nil(t, svcErr)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, ErrorInvalidImportRequest.Code, resp.Results[0].Code)
}

// errAgentService wraps fakeAgentService with injectable per-method errors.
type errAgentService struct {
	inner     *fakeAgentService
	createErr *tidcommon.ServiceError
	getErr    *tidcommon.ServiceError
	updateErr *tidcommon.ServiceError
}

func (e *errAgentService) UpdateAgentCredentials(
	ctx context.Context, agentID string, credentials json.RawMessage,
) *tidcommon.ServiceError {
	return e.inner.UpdateAgentCredentials(ctx, agentID, credentials)
}

func (e *errAgentService) CreateAgent(
	ctx context.Context, req *providers.Agent,
) (*agentmodel.AgentCompleteResponse, *tidcommon.ServiceError) {
	if e.createErr != nil {
		return nil, e.createErr
	}
	return e.inner.CreateAgent(ctx, req)
}

func (e *errAgentService) GetAgent(
	ctx context.Context, agentID string, includeDisplay bool,
) (*agentmodel.AgentGetResponse, *tidcommon.ServiceError) {
	if e.getErr != nil {
		return nil, e.getErr
	}
	return e.inner.GetAgent(ctx, agentID, includeDisplay)
}

func (e *errAgentService) UpdateAgent(
	ctx context.Context, agentID string, req *agentmodel.UpdateAgentRequest,
) (*agentmodel.AgentCompleteResponse, *tidcommon.ServiceError) {
	if e.updateErr != nil {
		return nil, e.updateErr
	}
	return e.inner.UpdateAgent(ctx, agentID, req)
}

func TestImportAgent_DecodeError(t *testing.T) {
	agentSvc := &fakeAgentService{existing: map[string]*agentmodel.AgentGetResponse{}}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, agentSvc, nil, nil, nil, nil, nil,
		discardingBus{})

	// ID field is a sequence, not a string — decode into AgentRequestWithID will fail.
	invalidYAML := "resource_type: agent\nid:\n  - bad\nname: Test\n"
	resp, svcErr := svc.ImportResources(context.Background(), &ImportRequest{Content: invalidYAML})

	require.Nil(t, svcErr)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, ErrorInvalidYAMLContent.Code, resp.Results[0].Code)
}

func TestImportAgent_DryRunUpsertNonNotFoundError(t *testing.T) {
	internalErr := &tidcommon.ServiceError{Code: "AGT-9999", Error: tidcommon.I18nMessage{DefaultValue: "internal"}}
	agentSvc := &errAgentService{
		inner:  &fakeAgentService{existing: map[string]*agentmodel.AgentGetResponse{}},
		getErr: internalErr,
	}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, agentSvc, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, svcErr := svc.ImportResources(context.Background(), &ImportRequest{
		Content: agentYAML,
		DryRun:  true,
		Options: &ImportOptions{Upsert: boolPtr(true)},
	})

	require.Nil(t, svcErr)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, "AGT-9999", resp.Results[0].Code)
}

func TestImportAgent_UpsertUpdateError(t *testing.T) {
	updateErr := &tidcommon.ServiceError{Code: "AGT-9998", Error: tidcommon.I18nMessage{DefaultValue: "update failed"}}
	agentSvc := &errAgentService{
		inner: &fakeAgentService{existing: map[string]*agentmodel.AgentGetResponse{
			"agent-1": {ID: "agent-1", Attributes: json.RawMessage(`{"name":"Test Agent"}`)},
		}},
		updateErr: updateErr,
	}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, agentSvc, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, svcErr := svc.ImportResources(context.Background(), &ImportRequest{
		Content: agentYAML,
		Options: &ImportOptions{Upsert: boolPtr(true)},
	})

	require.Nil(t, svcErr)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, "AGT-9998", resp.Results[0].Code)
}

func TestImportAgent_UpsertGetNonNotFoundError(t *testing.T) {
	internalErr := &tidcommon.ServiceError{Code: "AGT-9997", Error: tidcommon.I18nMessage{DefaultValue: "server error"}}
	agentSvc := &errAgentService{
		inner:  &fakeAgentService{existing: map[string]*agentmodel.AgentGetResponse{}},
		getErr: internalErr,
	}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, agentSvc, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, svcErr := svc.ImportResources(context.Background(), &ImportRequest{
		Content: agentYAML,
		Options: &ImportOptions{Upsert: boolPtr(true)},
	})

	require.Nil(t, svcErr)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, "AGT-9997", resp.Results[0].Code)
}

func TestImportAgent_CreateError(t *testing.T) {
	createErr := &tidcommon.ServiceError{Code: "AGT-9996", Error: tidcommon.I18nMessage{DefaultValue: "create failed"}}
	agentSvc := &errAgentService{
		inner:     &fakeAgentService{existing: map[string]*agentmodel.AgentGetResponse{}},
		createErr: createErr,
	}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, agentSvc, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, svcErr := svc.ImportResources(context.Background(), &ImportRequest{Content: agentYAML})

	require.Nil(t, svcErr)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, "AGT-9996", resp.Results[0].Code)
}

func TestImportAgent_FlowAliasRemapsFlowIDs(t *testing.T) {
	tests := []struct {
		name         string
		flowID       string
		flowHandle   string
		flowName     string
		flowType     string
		agentID      string
		agentName    string
		agentFlowKey string
		getFlowID    func(*providers.Agent) string
	}{
		{
			name:         "auth_flow_id remapped",
			flowID:       "old-flow-id",
			flowHandle:   "login-flow",
			flowName:     "Login",
			flowType:     "AUTHENTICATION",
			agentID:      "agent-2",
			agentName:    "Flow Agent",
			agentFlowKey: "authFlowId",
			getFlowID:    func(r *providers.Agent) string { return r.AuthFlowID },
		},
		{
			name:         "registration_flow_id remapped",
			flowID:       "old-reg-flow-id",
			flowHandle:   "reg-flow",
			flowName:     "Registration",
			flowType:     "REGISTRATION",
			agentID:      "agent-3",
			agentName:    "Reg Agent",
			agentFlowKey: "registrationFlowId",
			getFlowID:    func(r *providers.Agent) string { return r.RegistrationFlowID },
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			flowSvc := &fakeFlowService{
				byID:  map[string]*providers.CompleteFlowDefinition{},
				byKey: map[string]*providers.CompleteFlowDefinition{},
			}
			agentSvc := &fakeAgentService{existing: map[string]*agentmodel.AgentGetResponse{}}
			svc := newImportService(
				nil, nil, nil, flowSvc, nil, nil, nil, nil, nil, nil,
				nil, nil, nil, nil, agentSvc, nil, nil, nil, nil, nil, discardingBus{})

			content := strings.Join([]string{
				"resource_type: flow",
				"id: " + tc.flowID,
				"handle: " + tc.flowHandle,
				"name: " + tc.flowName,
				"flowType: " + tc.flowType,
				"ouId: ou-1",
				"nodes: []",
				"---",
				"resource_type: agent",
				"id: " + tc.agentID,
				"type: default",
				"ouId: root",
				"attributes:",
				"  name: " + tc.agentName,
				tc.agentFlowKey + ": " + tc.flowID,
				"",
			}, "\n")

			resp, svcErr := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

			require.Nil(t, svcErr)
			require.Len(t, resp.Results, 2)
			assert.Equal(t, statusSuccess, resp.Results[1].Status)
			require.Len(t, agentSvc.created, 1)
			assert.Equal(t, tc.flowID, tc.getFlowID(agentSvc.created[0]))
		})
	}
}

func TestImportAgent_StripsClientSecretForPublicAgentWithNoneAuthMethod(t *testing.T) {
	agentSvc := &fakeAgentService{existing: map[string]*agentmodel.AgentGetResponse{}}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, agentSvc, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: agent",
		"id: agent-pub",
		"type: default",
		"ouId: root",
		"attributes:",
		"  name: Public Agent",
		"inboundAuthConfig:",
		"  - type: oauth2",
		"    config:",
		"      clientId: pub-client",
		"      clientSecret: should-be-removed",
		"      tokenEndpointAuthMethod: none",
		"      publicClient: true",
		"",
	}, "\n")

	resp, svcErr := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, svcErr)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, agentSvc.created, 1)
	require.Len(t, agentSvc.created[0].InboundAuthConfig, 1)
	require.NotNil(t, agentSvc.created[0].InboundAuthConfig[0].OAuthConfig)
	assert.Equal(t, "", agentSvc.created[0].InboundAuthConfig[0].OAuthConfig.ClientSecret)
}

func TestImportAgent_StripsClientSecretForPrivateKeyJWTAgent(t *testing.T) {
	agentSvc := &fakeAgentService{existing: map[string]*agentmodel.AgentGetResponse{}}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, agentSvc, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: agent",
		"id: agent-pkjwt",
		"type: default",
		"ouId: root",
		"attributes:",
		"  name: Private Key JWT Agent",
		"inboundAuthConfig:",
		"  - type: oauth2",
		"    config:",
		"      clientId: pkjwt-client",
		"      clientSecret: should-be-removed",
		"      tokenEndpointAuthMethod: private_key_jwt",
		"      publicClient: false",
		"      certificate:",
		"        type: JWKS_URI",
		"        value: https://localhost:3000/jwks",
		"",
	}, "\n")

	resp, svcErr := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, svcErr)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, agentSvc.created, 1)
	require.Len(t, agentSvc.created[0].InboundAuthConfig, 1)
	require.NotNil(t, agentSvc.created[0].InboundAuthConfig[0].OAuthConfig)
	assert.Equal(t, "", agentSvc.created[0].InboundAuthConfig[0].OAuthConfig.ClientSecret)
}

func TestGetAgentOAuthConfigForImport_NilRequest(t *testing.T) {
	result := getAgentOAuthConfigForImport(nil)
	assert.Nil(t, result)
}

// fakeResourceServerService is a test double for the resource server adapter used by importer tests.
type fakeResourceServerService struct {
	created []providers.ResourceServer
	updated []providers.ResourceServer
	// servers are the IDs of the resource servers that already exist.
	servers []string
	// resources are the resources created under a server, in the order they were written.
	resources []providers.Resource
	// actions are the actions created under a server, in the order they were written, each with the
	// ID of the resource it was created under, empty for an action of the server itself.
	actions []importedAction
	// actionErrs are the errors CreateAction returns, by action handle.
	actionErrs map[string]*tidcommon.ServiceError
	// resourceErrs are the errors CreateResource returns, by resource handle.
	resourceErrs map[string]*tidcommon.ServiceError
	// existing are the resources GetResourceList pages through, filtered by parent.
	existing []providers.Resource
	// listCalls are the GetResourceList calls, each as "<parent ID>@<offset>".
	listCalls []string
	// stored are the resources the server already holds, and storedActions its actions by the ID of the
	// resource they belong to, empty for an action of the server itself.
	stored        []providers.Resource
	storedActions map[string][]providers.Action
	// deleted records, in order, what was removed: "resource:<id>", "action:<id>" or "server:<id>".
	deleted []string
	// updatedActions are the actions an import updated, as "<resource ID>/<action ID>", the resource ID empty
	// for an action of the server itself.
	updatedActions []string
	// updatedTo are the values the updated actions were given, in the same order.
	updatedTo []providers.Action
	// listActionsErr and updateActionErr, when set, are returned by GetActionList and UpdateAction.
	listActionsErr  *tidcommon.ServiceError
	updateActionErr *tidcommon.ServiceError
}

// importedAction is an action an import created, with the ID of the resource it was created under.
type importedAction struct {
	resourceID string
	action     providers.Action
}

func (f *fakeResourceServerService) CreateResourceServer(
	_ context.Context, rs providers.ResourceServer,
) (*providers.ResourceServer, *tidcommon.ServiceError) {
	f.created = append(f.created, rs)
	return &providers.ResourceServer{ID: rs.ID, Name: rs.Name, OUID: rs.OUID}, nil
}

func (f *fakeResourceServerService) GetResourceServer(
	_ context.Context, id string,
) (*providers.ResourceServer, *tidcommon.ServiceError) {
	if slices.Contains(f.servers, id) {
		return &providers.ResourceServer{ID: id}, nil
	}
	return nil, &tidcommon.ServiceError{
		Type:  tidcommon.ClientErrorType,
		Code:  resource.ErrorResourceServerNotFound.Code,
		Error: tidcommon.I18nMessage{DefaultValue: "not found: " + id},
	}
}

func (f *fakeResourceServerService) UpdateResourceServer(
	_ context.Context, _ string, rs providers.ResourceServer,
) (*providers.ResourceServer, *tidcommon.ServiceError) {
	f.updated = append(f.updated, rs)
	return &providers.ResourceServer{ID: rs.ID, Name: rs.Name, OUID: rs.OUID}, nil
}

func (f *fakeResourceServerService) CreateResource(
	_ context.Context, _ string, res providers.Resource,
) (*providers.Resource, *tidcommon.ServiceError) {
	if svcErr, ok := f.resourceErrs[res.Handle]; ok {
		return nil, svcErr
	}
	f.resources = append(f.resources, res)
	return &providers.Resource{ID: "id-" + res.Permission}, nil
}

func (f *fakeResourceServerService) GetResourceList(
	_ context.Context, _ string, parentID *string, limit, offset int,
) (*resource.ResourceList, *tidcommon.ServiceError) {
	parent := ""
	if parentID != nil {
		parent = *parentID
	}
	f.listCalls = append(f.listCalls, fmt.Sprintf("%s@%d", parent, offset))
	var children []providers.Resource
	for _, res := range f.existing {
		if (res.Parent == nil && parentID == nil) || (res.Parent != nil && *res.Parent == parent) {
			children = append(children, res)
		}
	}
	start := min(offset, len(children))
	end := min(offset+limit, len(children))
	return &resource.ResourceList{
		TotalResults: len(children),
		StartIndex:   offset + 1,
		Count:        end - start,
		Resources:    children[start:end],
	}, nil
}

func (f *fakeResourceServerService) GetAllResourceList(
	context.Context, string,
) ([]providers.Resource, *tidcommon.ServiceError) {
	return slices.Clone(f.stored), nil
}

func (f *fakeResourceServerService) GetActionList(
	_ context.Context, _ string, resourceID *string, _ providers.ActionKind, _, _ int,
) (*resource.ActionList, *tidcommon.ServiceError) {
	key := ""
	if resourceID != nil {
		key = *resourceID
	}
	if f.listActionsErr != nil {
		return nil, f.listActionsErr
	}
	return &resource.ActionList{Actions: f.storedActions[key]}, nil
}

func (f *fakeResourceServerService) UpdateAction(
	_ context.Context, _ string, resourceID *string, id string, action providers.Action,
) (*providers.Action, *tidcommon.ServiceError) {
	key := ""
	if resourceID != nil {
		key = *resourceID
	}
	if f.updateActionErr != nil {
		return nil, f.updateActionErr
	}
	f.updatedActions = append(f.updatedActions, key+"/"+id)
	f.updatedTo = append(f.updatedTo, action)
	action.ID = id
	return &action, nil
}

func (f *fakeResourceServerService) DeleteResource(_ context.Context, _, id string) *tidcommon.ServiceError {
	f.deleted = append(f.deleted, "resource:"+id)
	return nil
}

func (f *fakeResourceServerService) DeleteAction(
	_ context.Context, _ string, _ *string, id string,
) *tidcommon.ServiceError {
	f.deleted = append(f.deleted, "action:"+id)
	return nil
}

func (f *fakeResourceServerService) CreateAction(
	_ context.Context, _ string, resourceID *string, action providers.Action,
) (*providers.Action, *tidcommon.ServiceError) {
	if svcErr, ok := f.actionErrs[action.Handle]; ok {
		return nil, svcErr
	}
	created := importedAction{action: action}
	if resourceID != nil {
		created.resourceID = *resourceID
	}
	for _, earlier := range f.actions {
		if earlier.resourceID == created.resourceID && earlier.action.Handle == action.Handle {
			return nil, &resource.ErrorHandleConflict
		}
	}
	f.actions = append(f.actions, created)
	return &providers.Action{ID: "act-" + action.Handle, Handle: action.Handle, Name: action.Name}, nil
}

// TestImportRole_OUHandleResolved verifies that ou_handle on a role document is resolved
// to ou_id via the OU service before the role create request is built.
func TestImportRole_OUHandleResolved(t *testing.T) {
	ouSvc := &fakeOUService{existing: map[string]ou.OrganizationUnit{
		"ou-default": {ID: "ou-default", Handle: "default"},
	}}
	roleSvc := &fakeRoleService{}
	roleAssignmentSvc := &fakeRoleAssignmentService{}
	svc := newImportService(
		nil, nil, nil, nil, ouSvc, nil, roleSvc, roleAssignmentSvc,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, discardingBus{})

	content := strings.Join([]string{
		"resource_type: role",
		"id: role-new",
		"name: Viewer",
		"ouHandle: default",
		"permissions: []",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, roleSvc.created, 1)
	assert.Equal(t, "ou-default", roleSvc.created[0].OUID)
}

// TestImportRole_OUHandleNotFound verifies that an unknown ou_handle on a role document
// causes the import to fail with a clear error.
func TestImportRole_OUHandleNotFound(t *testing.T) {
	ouSvc := &fakeOUService{existing: map[string]ou.OrganizationUnit{}}
	roleSvc := &fakeRoleService{}
	roleAssignmentSvc := &fakeRoleAssignmentService{}
	svc := newImportService(
		nil, nil, nil, nil, ouSvc, nil, roleSvc, roleAssignmentSvc,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, discardingBus{})

	content := strings.Join([]string{
		"resource_type: role",
		"id: role-new",
		"name: Viewer",
		"ouHandle: missing",
		"permissions: []",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Empty(t, roleSvc.created)
}

// TestImportRole_OUIDWinsOverHandle verifies that ou_id wins when both ou_id and ou_handle
// are provided, and the OU service is never consulted.
func TestImportRole_OUIDWinsOverHandle(t *testing.T) {
	ouSvc := &fakeOUService{existing: map[string]ou.OrganizationUnit{}}
	roleSvc := &fakeRoleService{}
	roleAssignmentSvc := &fakeRoleAssignmentService{}
	svc := newImportService(
		nil, nil, nil, nil, ouSvc, nil, roleSvc, roleAssignmentSvc,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, discardingBus{})

	content := strings.Join([]string{
		"resource_type: role",
		"id: role-new",
		"name: Viewer",
		"ouId: ou-explicit",
		"ouHandle: default",
		"permissions: []",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, roleSvc.created, 1)
	assert.Equal(t, "ou-explicit", roleSvc.created[0].OUID)
}

// TestImportGroup_OUHandleResolved verifies that ou_handle on a group document is resolved
// to ou_id via the OU service before the group create request is built.
func TestImportGroup_OUHandleResolved(t *testing.T) {
	ouSvc := &fakeOUService{existing: map[string]ou.OrganizationUnit{
		"ou-default": {ID: "ou-default", Handle: "default"},
	}}
	groupSvc := &fakeGroupService{}
	svc := newImportService(
		nil, nil, nil, nil, ouSvc, nil, nil, nil, groupSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: group",
		"id: group-new",
		"name: Engineers",
		"ouHandle: default",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, groupSvc.created, 1)
	assert.Equal(t, "ou-default", groupSvc.created[0].OUID)
}

// TestImportGroup_OUHandleNotFound verifies that an unknown ou_handle on a group document
// causes the import to fail with a clear error.
func TestImportGroup_OUHandleNotFound(t *testing.T) {
	ouSvc := &fakeOUService{existing: map[string]ou.OrganizationUnit{}}
	groupSvc := &fakeGroupService{}
	svc := newImportService(
		nil, nil, nil, nil, ouSvc, nil, nil, nil, groupSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: group",
		"id: group-new",
		"name: Engineers",
		"ouHandle: missing",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Empty(t, groupSvc.created)
}

// TestImportGroup_OUIDWinsOverHandle verifies that ou_id wins when both ou_id and ou_handle
// are provided, and the OU service is never consulted.
func TestImportGroup_OUIDWinsOverHandle(t *testing.T) {
	ouSvc := &fakeOUService{existing: map[string]ou.OrganizationUnit{}}
	groupSvc := &fakeGroupService{}
	svc := newImportService(
		nil, nil, nil, nil, ouSvc, nil, nil, nil, groupSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: group",
		"id: group-new",
		"name: Engineers",
		"ouId: ou-explicit",
		"ouHandle: default",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, groupSvc.created, 1)
	assert.Equal(t, "ou-explicit", groupSvc.created[0].OUID)
}

// TestImportUser_OUHandleResolved verifies that ou_handle on a user document is resolved
// to ou_id via the OU service before the user create request is built.
func TestImportUser_OUHandleResolved(t *testing.T) {
	ouSvc := &fakeOUService{existing: map[string]ou.OrganizationUnit{
		"ou-default": {ID: "ou-default", Handle: "default"},
	}}
	userSvc := &fakeUserService{}
	svc := newImportService(
		nil, nil, nil, nil, ouSvc, nil, nil, nil, nil, nil, nil, nil, userSvc, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: user",
		"id: user-new",
		"type: person",
		"ouHandle: default",
		"attributes:",
		"  username: alice",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: content,
		Options: &ImportOptions{Upsert: boolPtr(false)},
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, userSvc.created, 1)
	assert.Equal(t, "ou-default", userSvc.created[0].OUID)
}

// TestImportUser_OUHandleNotFound verifies that an unknown ou_handle on a user document
// causes the import to fail with a clear error.
func TestImportUser_OUHandleNotFound(t *testing.T) {
	ouSvc := &fakeOUService{existing: map[string]ou.OrganizationUnit{}}
	userSvc := &fakeUserService{}
	svc := newImportService(
		nil, nil, nil, nil, ouSvc, nil, nil, nil, nil, nil, nil, nil, userSvc, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: user",
		"id: user-new",
		"type: person",
		"ouHandle: missing",
		"attributes:",
		"  username: alice",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Empty(t, userSvc.created)
}

// TestImportUser_OUIDWinsOverHandle verifies that ou_id wins when both ou_id and ou_handle
// are provided, and the OU service is never consulted.
func TestImportUser_OUIDWinsOverHandle(t *testing.T) {
	ouSvc := &fakeOUService{existing: map[string]ou.OrganizationUnit{}}
	userSvc := &fakeUserService{}
	svc := newImportService(
		nil, nil, nil, nil, ouSvc, nil, nil, nil, nil, nil, nil, nil, userSvc, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: user",
		"id: user-new",
		"type: person",
		"ouId: ou-explicit",
		"ouHandle: default",
		"attributes:",
		"  username: alice",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: content,
		Options: &ImportOptions{Upsert: boolPtr(false)},
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, userSvc.created, 1)
	assert.Equal(t, "ou-explicit", userSvc.created[0].OUID)
}

// TestImportUser_StateIgnored verifies that a state in a user document does not fail the import, is
// not passed to the user service, and is reported as ignored.
func TestImportUser_StateIgnored(t *testing.T) {
	content := strings.Join([]string{
		"resource_type: user",
		"id: user-new",
		"type: person",
		"ouId: ou-explicit",
		"attributes:",
		"  username: alice",
		"",
	}, "\n")
	for _, tc := range stateDocuments(content) {
		t.Run(tc.name, func(t *testing.T) {
			userSvc := &fakeUserService{}
			svc := newImportService(
				nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, userSvc, nil, nil, nil, nil, nil, nil, nil,
				discardingBus{})

			var resp *ImportResponse
			var err *tidcommon.ServiceError
			resp, err = svc.ImportResources(context.Background(), &ImportRequest{
				Content: tc.content,
				Options: &ImportOptions{Upsert: boolPtr(false)},
			})

			require.Nil(t, err)
			require.Len(t, resp.Results, 1)
			assert.Equal(t, statusSuccess, resp.Results[0].Status)
			require.Len(t, userSvc.created, 1)
			assert.Nil(t, userSvc.created[0].Status)
			assert.NotContains(t, string(userSvc.created[0].Attributes), "SUSPENDED")
			assert.Equal(t, tc.warnings, strings.Count(resp.Results[0].Message, "State in the document was ignored"))
		})
	}
}

// TestDocumentState verifies which top-level state values the import warns about.
func TestDocumentState(t *testing.T) {
	cases := []struct {
		name    string
		content string
		state   string
		found   bool
	}{
		{"scalar", "resource_type: user\nstate: SUSPENDED\n", "SUSPENDED", true},
		{"mapping", "resource_type: agent\nstate:\n  value: SUSPENDED\n", "", true},
		{"empty", "resource_type: application\nstate: \"\"\n", "", false},
		{"absent", "resource_type: user\nid: user-1\n", "", false},
		{"nested only", "resource_type: user\nattributes:\n  state: SUSPENDED\n", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			docs, err := parseDocuments(tc.content)
			require.NoError(t, err)
			require.Len(t, docs, 1)

			state, found := documentState(docs[0])

			assert.Equal(t, tc.found, found)
			assert.Equal(t, tc.state, state)
		})
	}
}

// TestImportResourceServer_OUHandleResolved verifies that ou_handle on a resource server
// document is resolved to ou_id via the OU service before the create request is built.
func TestImportResourceServer_OUHandleResolved(t *testing.T) {
	ouSvc := &fakeOUService{existing: map[string]ou.OrganizationUnit{
		"ou-default": {ID: "ou-default", Handle: "default"},
	}}
	rsSvc := &fakeResourceServerService{}
	svc := newImportService(
		nil, nil, nil, nil, ouSvc, nil, nil, nil, nil, rsSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: resource_server",
		"id: rs-new",
		"name: Test RS",
		"handle: test-rs",
		"identifier: test-rs",
		"ouHandle: default",
		"resources: []",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: content,
		Options: &ImportOptions{Upsert: boolPtr(false)},
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, rsSvc.created, 1)
	assert.Equal(t, "ou-default", rsSvc.created[0].OUID)
}

// resourceServerDocWithPolicies is a resource server document that shares it with every unit beneath its owner.
func resourceServerDocWithPolicies(id string) string {
	return strings.Join([]string{
		"resource_type: resource_server",
		"id: " + id,
		"name: Booking API",
		"identifier: booking",
		"ouId: owner-ou",
		"sharingPolicies:",
		"  - childUnits:",
		"      mode: all",
		"",
	}, "\n")
}

// newResourceServerImportServiceWithSharing returns an import service over the given resource server and sharing
// adapters.
func newResourceServerImportServiceWithSharing(
	rsSvc *fakeResourceServerService, sharingSvc *fakeSharingService,
) ImportServiceInterface {
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, rsSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})
	svc.(*importService).sharingService = sharingSvc
	return svc
}

func TestImportResourceServerReplaysItsSharingPolicies(t *testing.T) {
	rsSvc := &fakeResourceServerService{}
	sharingSvc := &fakeSharingService{}
	svc := newResourceServerImportServiceWithSharing(rsSvc, sharingSvc)

	resp, err := svc.ImportResources(context.Background(),
		&ImportRequest{Content: resourceServerDocWithPolicies("rs-new")})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, rsSvc.created, 1)
	require.Len(t, sharingSvc.calls, 1)
	assert.Equal(t, resource.ResourceServerSharingType, sharingSvc.calls[0].resourceType)
	assert.Equal(t, "rs-new", sharingSvc.calls[0].resourceID)
	assert.Equal(t, "owner-ou", sharingSvc.calls[0].owningOUID)
	require.Len(t, sharingSvc.calls[0].policies, 1)
	assert.Equal(t, sharing.ChildUnitsAll, sharingSvc.calls[0].policies[0].ChildUnits.Mode)
}

func TestImportResourceServerReplaysItsSharingPoliciesOnUpdate(t *testing.T) {
	rsSvc := &fakeResourceServerService{servers: []string{"rs-existing"}}
	sharingSvc := &fakeSharingService{}
	svc := newResourceServerImportServiceWithSharing(rsSvc, sharingSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: resourceServerDocWithPolicies("rs-existing"),
		Options: &ImportOptions{Upsert: boolPtr(true)},
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	require.Len(t, rsSvc.updated, 1)
	require.Len(t, sharingSvc.calls, 1)
	assert.Equal(t, "rs-existing", sharingSvc.calls[0].resourceID)
}

// A resource server's dropped policies are removed before it is written: a shared resource server cannot move to
// another organization unit or project, so a policy the document drops would otherwise refuse the move on every retry.
func TestImportResourceServerRemovesItsDroppedPoliciesBeforeWritingIt(t *testing.T) {
	rsSvc := &fakeResourceServerService{servers: []string{"rs-existing"}}
	sharingSvc := &fakeSharingService{removal: sharing.PolicyReplay{Removed: []sharing.RemovedPolicy{
		{PolicyID: "p-1", InitiatingOUID: "owner-ou"}}}}
	updatedWhenRemoved := -1
	sharingSvc.onRemove = func() { updatedWhenRemoved = len(rsSvc.updated) }
	svc := newResourceServerImportServiceWithSharing(rsSvc, sharingSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content:         resourceServerDocWithPolicies("rs-existing"),
		Options:         &ImportOptions{Upsert: boolPtr(true)},
		SharingRemovals: []SharingPolicyRemoval{{ResourceType: "resource_server", ID: "rs-existing"}},
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, 0, updatedWhenRemoved, "the resource server had already been written when its policy was removed")
	require.Len(t, rsSvc.updated, 1)
	require.Len(t, sharingSvc.removed, 1, "removed once, not again after the write")
	assert.Equal(t, resource.ResourceServerSharingType, sharingSvc.removed[0].resourceType)
	assert.Equal(t, []string{""}, sharingSvc.removed[0].initiators)
	assert.Equal(t, []RemovedSharingPolicy{{PolicyID: "p-1", InitiatingOUID: "owner-ou"}},
		resp.Results[0].RemovedSharing)
}

// A refused removal stops the resource server from being written, and fails its outcome.
func TestImportResourceServerIsNotWrittenWhenItsDroppedPolicyCannotBeRemoved(t *testing.T) {
	rsSvc := &fakeResourceServerService{servers: []string{"rs-existing"}}
	sharingSvc := &fakeSharingService{removalFailure: &sharing.PolicyReplayError{
		Err: &tidcommon.InternalServerError}}
	svc := newResourceServerImportServiceWithSharing(rsSvc, sharingSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content:         resourceServerDocWithPolicies("rs-existing"),
		Options:         &ImportOptions{Upsert: boolPtr(true)},
		SharingRemovals: []SharingPolicyRemoval{{ResourceType: "resource_server", ID: "rs-existing"}},
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	assert.Empty(t, rsSvc.updated, "the resource server was written although its policy could not be removed")
}

// A refused policy fails an update, and the resource server the import did not create is kept.
func TestImportResourceServerUpdateFailsWhenPoliciesAreRefused(t *testing.T) {
	rsSvc := &fakeResourceServerService{servers: []string{"rs-existing"}}
	sharingSvc := &fakeSharingService{failure: &sharing.PolicyReplayError{
		Index: 0, InitiatingOUID: "owner-ou", Err: &sharing.ErrorInvalidRequestFormat}}
	svc := newResourceServerImportServiceWithSharing(rsSvc, sharingSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: resourceServerDocWithPolicies("rs-existing"),
		Options: &ImportOptions{Upsert: boolPtr(true)},
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	assert.Contains(t, resp.Results[0].Message, "sharing policy 1 (organization unit owner-ou)")
	assert.Empty(t, rsSvc.deleted, "a resource server the import only updated is not removed")
}

// A refused policy undoes the create, so a retry does not meet a half-imported resource server.
func TestImportResourceServerUndoesTheCreateWhenPoliciesAreRefused(t *testing.T) {
	rsSvc := &fakeResourceServerService{}
	sharingSvc := &fakeSharingService{failure: &sharing.PolicyReplayError{
		Index: 0, InitiatingOUID: "owner-ou", Err: &sharing.ErrorInvalidRequestFormat}}
	svc := newResourceServerImportServiceWithSharing(rsSvc, sharingSvc)

	resp, err := svc.ImportResources(context.Background(),
		&ImportRequest{Content: resourceServerDocWithPolicies("rs-new")})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Contains(t, resp.Results[0].Message, "sharing policy 1 (organization unit owner-ou)")
	assert.Contains(t, rsSvc.deleted, "server:rs-new", "the resource server the refused document created was removed")
}

func TestImportResourceServerWithoutSharingAdapter(t *testing.T) {
	rsSvc := &fakeResourceServerService{}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, rsSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(),
		&ImportRequest{Content: resourceServerDocWithPolicies("rs-new")})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Contains(t, resp.Results[0].Message, "sharing adapter is not configured")
}

// TestParentsFirstEndsWithADuplicatePath verifies that two resources sharing a path are both ordered,
// and that the ordering ends rather than waiting for the second to be placed.
func TestParentsFirstEndsWithADuplicatePath(t *testing.T) {
	resources := []providers.Resource{
		{Handle: "orders", ParentHandle: "shop", Permission: "shop:orders"},
		{Handle: "shop", Permission: "shop"},
		{Handle: "orders", ParentHandle: "shop", Permission: "shop:orders"},
	}

	done := make(chan []providers.Resource, 1)
	go func() { done <- parentsFirst(resources) }()

	select {
	case ordered := <-done:
		require.Len(t, ordered, 3)
		assert.Equal(t, "shop", ordered[0].Handle)
		assert.Equal(t, "orders", ordered[1].Handle)
		assert.Equal(t, "orders", ordered[2].Handle)
	case <-time.After(2 * time.Second):
		t.Fatal("parentsFirst did not end with two resources sharing a path")
	}
}

// TestImportResourceServer_ChildBeforeParent verifies that a resource listed before its parent,
// as an export lists them newest first, is still created under that parent rather than at the top
// level: the parent is written first, whatever the document's order.
func TestImportResourceServer_ChildBeforeParent(t *testing.T) {
	ouSvc := &fakeOUService{existing: map[string]ou.OrganizationUnit{
		"ou-default": {ID: "ou-default", Handle: "default"},
	}}
	rsSvc := &fakeResourceServerService{}
	svc := newImportService(
		nil, nil, nil, nil, ouSvc, nil, nil, nil, nil, rsSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: resource_server",
		"id: rs-new",
		"name: Test RS",
		"handle: test-rs",
		"identifier: test-rs",
		"ouHandle: default",
		"resources:",
		"  - name: Drafts",
		"    handle: drafts",
		"    parent: docs",
		"  - name: Documents",
		"    handle: docs",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: content,
		Options: &ImportOptions{Upsert: boolPtr(false)},
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, rsSvc.resources, 2)
	assert.Equal(t, "docs", rsSvc.resources[0].Handle)
	assert.Equal(t, "drafts", rsSvc.resources[1].Handle)
	require.NotNil(t, rsSvc.resources[1].Parent)
	assert.Equal(t, "id-docs", *rsSvc.resources[1].Parent)
}

// TestImportResourceServer_ReusesExistingResources verifies that resources that already exist are
// matched by parent and handle, including past the first page, and that each parent's resources are
// listed only once, so their actions are imported under them.
func TestImportResourceServer_ReusesExistingResources(t *testing.T) {
	ordersID := "id-orders-existing"
	existing := []providers.Resource{{ID: "id-invoices-existing", Handle: "invoices"}}
	for i := 1; i < serverconst.MaxPageSize; i++ {
		existing = append(existing, providers.Resource{ID: fmt.Sprintf("id-%d", i), Handle: fmt.Sprintf("r%d", i)})
	}
	existing = append(existing,
		providers.Resource{ID: ordersID, Handle: "orders"},
		providers.Resource{ID: "id-items-existing", Handle: "items", Parent: &ordersID},
		providers.Resource{ID: "id-items-top", Handle: "items"},
	)
	rsSvc := &fakeResourceServerService{
		resourceErrs: map[string]*tidcommon.ServiceError{
			"invoices": &resource.ErrorHandleConflict,
			"orders":   &resource.ErrorHandleConflict,
			"items":    &resource.ErrorHandleConflict,
		},
		existing: existing,
	}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, rsSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: resource_server",
		"id: rs-new",
		"name: Test RS",
		"identifier: test-rs",
		"ouId: ou-explicit",
		"resources:",
		"  - name: Orders",
		"    handle: orders",
		"    actions:",
		"      - { name: Read, handle: read }",
		"  - name: Items",
		"    handle: items",
		"    parent: orders",
		"    actions:",
		"      - { name: List, handle: list }",
		"  - name: Invoices",
		"    handle: invoices",
		"    actions:",
		"      - { name: Pay, handle: pay }",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: content,
		Options: &ImportOptions{Upsert: boolPtr(false)},
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status, resp.Results[0].Message)
	assert.Empty(t, rsSvc.resources)
	assert.Equal(t, []string{"@0", "@100", ordersID + "@0"}, rsSvc.listCalls)
	resourceIDs := make(map[string]string, len(rsSvc.actions))
	for _, a := range rsSvc.actions {
		resourceIDs[a.action.Handle] = a.resourceID
	}
	assert.Equal(t, map[string]string{
		"read": ordersID,
		"list": "id-items-existing",
		"pay":  "id-invoices-existing",
	}, resourceIDs)
}

// TestImportResourceServer_ConflictingResourceNotListed verifies that a resource whose handle
// conflicts but which no listed resource matches is skipped along with its actions, after a full
// page of siblings is followed by the empty page that ends the listing.
func TestImportResourceServer_ConflictingResourceNotListed(t *testing.T) {
	existing := make([]providers.Resource, 0, serverconst.MaxPageSize)
	for i := range serverconst.MaxPageSize {
		existing = append(existing, providers.Resource{ID: fmt.Sprintf("id-%d", i), Handle: fmt.Sprintf("r%d", i)})
	}
	rsSvc := &fakeResourceServerService{
		resourceErrs: map[string]*tidcommon.ServiceError{"orders": &resource.ErrorHandleConflict},
		existing:     existing,
	}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, rsSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: resource_server",
		"id: rs-new",
		"name: Test RS",
		"identifier: test-rs",
		"ouId: ou-explicit",
		"resources:",
		"  - name: Orders",
		"    handle: orders",
		"    actions:",
		"      - { name: Read, handle: read }",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: content,
		Options: &ImportOptions{Upsert: boolPtr(false)},
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status, resp.Results[0].Message)
	assert.Empty(t, rsSvc.resources)
	assert.Equal(t, []string{"@0", "@100"}, rsSvc.listCalls)
	assert.Empty(t, rsSvc.actions)
}

// TestImportResourceServer_SameHandleUnderDifferentParents verifies that a repeated handle is
// imported under the parent its path names.
func TestImportResourceServer_SameHandleUnderDifferentParents(t *testing.T) {
	rsSvc := &fakeResourceServerService{}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, rsSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: resource_server",
		"id: rs-new",
		"name: Test RS",
		"identifier: test-rs",
		"ouId: ou-explicit",
		"resources:",
		"  - { name: Lead, handle: lead, parent: \"app:team:member\" }",
		"  - { name: App, handle: app }",
		"  - { name: Project, handle: project, parent: app }",
		"  - { name: Member, handle: member, parent: project }",
		"  - { name: Team, handle: team, parent: app }",
		"  - { name: Member, handle: member, parent: \"app:team\" }",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: content,
		Options: &ImportOptions{Upsert: boolPtr(false)},
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, rsSvc.resources, 6)

	parents := make(map[string]string, len(rsSvc.resources))
	for _, res := range rsSvc.resources {
		parent := ""
		if res.Parent != nil {
			parent = *res.Parent
		}
		parents[res.Permission] = parent
	}
	assert.Equal(t, map[string]string{
		"app":                  "",
		"app:project":          "id-app",
		"app:project:member":   "id-app:project",
		"app:team":             "id-app",
		"app:team:member":      "id-app:team",
		"app:team:member:lead": "id-app:team:member",
	}, parents)
}

// TestImportResourceServer_UpsertAddsResourcesUnderExistingRoot verifies that re-importing a resource
// server whose root resource already exists, as an upgraded System resource server does, creates the
// new resources under that root and their actions.
func TestImportResourceServer_UpsertAddsResourcesUnderExistingRoot(t *testing.T) {
	rsSvc := &fakeResourceServerService{
		servers:      []string{"rs-system"},
		resourceErrs: map[string]*tidcommon.ServiceError{"system": &resource.ErrorHandleConflict},
		existing:     []providers.Resource{{ID: "id-existing-system", Handle: "system"}},
	}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, rsSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: resource_server",
		"id: rs-system",
		"name: System",
		"identifier: system-rs",
		"ouId: ou-explicit",
		"delimiter: \":\"",
		"resources:",
		"  - { name: System, handle: system }",
		"  - name: Applications",
		"    handle: app",
		"    parent: system",
		"    actions:",
		"      - { name: View, handle: view }",
		"      - { name: Update, handle: update }",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: content,
		Options: &ImportOptions{Upsert: boolPtr(true)},
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status, resp.Results[0].Message)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	require.Len(t, rsSvc.resources, 1)
	assert.Equal(t, "system:app", rsSvc.resources[0].Permission)
	require.NotNil(t, rsSvc.resources[0].Parent)
	assert.Equal(t, "id-existing-system", *rsSvc.resources[0].Parent)
	assert.Equal(t, []importedAction{
		{resourceID: "id-system:app", action: providers.Action{
			Name: "View", Handle: "view", Permission: "system:app:view",
		}},
		{resourceID: "id-system:app", action: providers.Action{
			Name: "Update", Handle: "update", Permission: "system:app:update",
		}},
	}, rsSvc.actions)
}

// TestImportResourceServer_UpsertAddsActionsToExistingResource verifies that re-importing a resource
// server whose resource already exists under the root creates no resource and adds only the actions
// that resource is missing.
func TestImportResourceServer_UpsertAddsActionsToExistingResource(t *testing.T) {
	systemID := "id-existing-system"
	rsSvc := &fakeResourceServerService{
		servers: []string{"rs-system"},
		resourceErrs: map[string]*tidcommon.ServiceError{
			"system": &resource.ErrorHandleConflict,
			"app":    &resource.ErrorHandleConflict,
		},
		existing: []providers.Resource{
			{ID: systemID, Handle: "system"},
			{ID: "id-existing-app", Handle: "app", Parent: &systemID},
		},
		actionErrs: map[string]*tidcommon.ServiceError{"view": &resource.ErrorHandleConflict},
		storedActions: map[string][]providers.Action{
			"id-existing-app": {{ID: "act-view", Name: "View", Handle: "view"}},
		},
	}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, rsSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: resource_server",
		"id: rs-system",
		"name: System",
		"identifier: system-rs",
		"ouId: ou-explicit",
		"delimiter: \":\"",
		"resources:",
		"  - { name: System, handle: system }",
		"  - name: Applications",
		"    handle: app",
		"    parent: system",
		"    actions:",
		"      - { name: View, handle: view }",
		"      - { name: Update, handle: update }",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: content,
		Options: &ImportOptions{Upsert: boolPtr(true)},
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status, resp.Results[0].Message)
	assert.Empty(t, rsSvc.resources)
	assert.Equal(t, []importedAction{
		{resourceID: "id-existing-app", action: providers.Action{
			Name: "Update", Handle: "update", Permission: "system:app:update",
		}},
	}, rsSvc.actions)
}

// An upsert gives an action that already exists the document's name and description, and leaves an action
// that already matches untouched. A document without a kind does not force an update.
func TestImportResourceServer_UpsertUpdatesExistingActions(t *testing.T) {
	appID := "id-existing-app"
	rsSvc := &fakeResourceServerService{
		servers:      []string{"rs-system"},
		resourceErrs: map[string]*tidcommon.ServiceError{"app": &resource.ErrorHandleConflict},
		existing:     []providers.Resource{{ID: appID, Handle: "app"}},
		actionErrs: map[string]*tidcommon.ServiceError{
			"read_all": &resource.ErrorHandleConflict,
			"view":     &resource.ErrorHandleConflict,
			"update":   &resource.ErrorHandleConflict,
		},
		storedActions: map[string][]providers.Action{
			"": {{ID: "act-read-all", Name: "Read", Handle: "read_all"}},
			appID: {
				{ID: "act-view", Name: "View", Handle: "view", Kind: "tool"},
				{ID: "act-update", Name: "Update", Handle: "update", Kind: "tool"},
			},
		},
	}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, rsSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: resource_server",
		"id: rs-system",
		"name: System",
		"identifier: system-rs",
		"ouId: ou-explicit",
		"delimiter: \":\"",
		"actions:",
		"  - { name: Read All, handle: read_all }",
		"resources:",
		"  - name: Applications",
		"    handle: app",
		"    actions:",
		"      - { name: View, handle: view }",
		"      - { name: Update, handle: update, description: Changes an application }",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: content,
		Options: &ImportOptions{Upsert: boolPtr(true)},
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status, resp.Results[0].Message)
	assert.Empty(t, rsSvc.actions)
	assert.Equal(t, []string{"/act-read-all", appID + "/act-update"}, rsSvc.updatedActions)
	assert.Equal(t, []providers.Action{
		{Name: "Read All", Handle: "read_all", Permission: "read_all"},
		{Name: "Update", Handle: "update", Description: "Changes an application", Permission: "app:update"},
	}, rsSvc.updatedTo)
}

// An action created earlier in the same import is known to a later entry with its handle, so the later
// entry updates it instead of failing.
func TestImportResourceServer_UpsertUpdatesActionCreatedByImport(t *testing.T) {
	rsSvc := &fakeResourceServerService{
		servers:    []string{"rs-system"},
		actionErrs: map[string]*tidcommon.ServiceError{"a": &resource.ErrorHandleConflict},
		storedActions: map[string][]providers.Action{
			"": {{ID: "act-a", Name: "A", Handle: "a"}},
		},
	}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, rsSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: resource_server",
		"id: rs-system",
		"name: System",
		"identifier: system-rs",
		"ouId: ou-explicit",
		"actions:",
		"  - { name: A, handle: a }",
		"  - { name: New, handle: b }",
		"  - { name: Final, handle: b }",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: content,
		Options: &ImportOptions{Upsert: boolPtr(true)},
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status, resp.Results[0].Message)
	assert.Equal(t, []string{"/act-b"}, rsSvc.updatedActions)
	require.Len(t, rsSvc.updatedTo, 1)
	assert.Equal(t, "Final", rsSvc.updatedTo[0].Name)
}

// A document that repeats an action handle is applied in order, so the last entry decides what is stored.
func TestImportResourceServer_UpsertRepeatedActionHandle(t *testing.T) {
	rsSvc := &fakeResourceServerService{
		servers:    []string{"rs-system"},
		actionErrs: map[string]*tidcommon.ServiceError{"read_all": &resource.ErrorHandleConflict},
		storedActions: map[string][]providers.Action{
			"": {{ID: "act-read-all", Name: "Old", Handle: "read_all"}},
		},
	}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, rsSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: resource_server",
		"id: rs-system",
		"name: System",
		"identifier: system-rs",
		"ouId: ou-explicit",
		"actions:",
		"  - { name: New, handle: read_all }",
		"  - { name: New, handle: read_all }",
		"  - { name: Old, handle: read_all }",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: content,
		Options: &ImportOptions{Upsert: boolPtr(true)},
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status, resp.Results[0].Message)
	assert.Equal(t, []string{"/act-read-all", "/act-read-all"}, rsSvc.updatedActions)
	require.Len(t, rsSvc.updatedTo, 2)
	assert.Equal(t, "New", rsSvc.updatedTo[0].Name)
	assert.Equal(t, "Old", rsSvc.updatedTo[1].Name)
}

// An upsert fails when the existing actions cannot be listed or an existing action cannot be updated, and
// skips a conflicting handle that the list does not hold.
func TestImportResourceServer_UpsertExistingActionOutcomes(t *testing.T) {
	tests := []struct {
		name            string
		storedActions   map[string][]providers.Action
		listActionsErr  *tidcommon.ServiceError
		updateActionErr *tidcommon.ServiceError
		expectedStatus  string
	}{
		{
			name:           "listing fails",
			listActionsErr: &tidcommon.InternalServerError,
			expectedStatus: statusFailed,
		},
		{
			name: "update fails",
			storedActions: map[string][]providers.Action{
				"": {{ID: "act-read-all", Name: "Read", Handle: "read_all"}},
			},
			updateActionErr: &tidcommon.InternalServerError,
			expectedStatus:  statusFailed,
		},
		{
			name:           "handle not listed",
			expectedStatus: statusFailed,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rsSvc := &fakeResourceServerService{
				servers:         []string{"rs-system"},
				actionErrs:      map[string]*tidcommon.ServiceError{"read_all": &resource.ErrorHandleConflict},
				storedActions:   tc.storedActions,
				listActionsErr:  tc.listActionsErr,
				updateActionErr: tc.updateActionErr,
			}
			svc := newImportService(
				nil, nil, nil, nil, nil, nil, nil, nil, nil, rsSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
				discardingBus{})

			content := strings.Join([]string{
				"resource_type: resource_server",
				"id: rs-system",
				"name: System",
				"identifier: system-rs",
				"ouId: ou-explicit",
				"actions:",
				"  - { name: Read All, handle: read_all }",
				"",
			}, "\n")

			resp, err := svc.ImportResources(context.Background(), &ImportRequest{
				Content: content,
				Options: &ImportOptions{Upsert: boolPtr(true)},
			})

			require.Nil(t, err)
			require.Len(t, resp.Results, 1)
			assert.Equal(t, tc.expectedStatus, resp.Results[0].Status, resp.Results[0].Message)
			assert.Empty(t, rsSvc.updatedActions)
		})
	}
}

// An upsert of a resource server that does not exist looks it up rather than attempting an update, so
// the create is not preceded by a failed update.
func TestImportResourceServer_UpsertOfAMissingServerAttemptsNoUpdate(t *testing.T) {
	rsSvc := &fakeResourceServerService{}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, rsSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: resource_server\nid: rs-new\nname: New\nidentifier: new-rs\nouId: ou-explicit\n",
		Options: &ImportOptions{Upsert: boolPtr(true)},
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status, resp.Results[0].Message)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	assert.Empty(t, rsSvc.updated)
	require.Len(t, rsSvc.created, 1)
}

// TestImportResourceServer_ServerActions verifies that the actions declared on a resource server
// itself are created at the server level, with or without resources, and that an action whose handle
// already exists, and already matches, is not created again.
func TestImportResourceServer_ServerActions(t *testing.T) {
	tests := []struct {
		name      string
		resources []string
		expected  []importedAction
	}{
		{
			name: "without resources",
			expected: []importedAction{
				{action: providers.Action{Name: "Read All", Handle: "read_all", Permission: "read_all"}},
			},
		},
		{
			name: "beside resources",
			resources: []string{
				"resources:",
				"  - name: Orders",
				"    handle: orders",
				"    actions:",
				"      - { name: Read, handle: read }",
			},
			expected: []importedAction{
				{action: providers.Action{Name: "Read All", Handle: "read_all", Permission: "read_all"}},
				{resourceID: "id-orders", action: providers.Action{
					Name: "Read", Handle: "read", Permission: "orders:read",
				}},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rsSvc := &fakeResourceServerService{
				actionErrs: map[string]*tidcommon.ServiceError{"existing": &resource.ErrorHandleConflict},
				storedActions: map[string][]providers.Action{
					"": {{ID: "act-existing", Name: "Existing", Handle: "existing"}},
				},
			}
			svc := newImportService(
				nil, nil, nil, nil, nil, nil, nil, nil, nil, rsSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
				discardingBus{})

			content := strings.Join(append([]string{
				"resource_type: resource_server",
				"id: rs-new",
				"name: Test RS",
				"identifier: test-rs",
				"ouId: ou-explicit",
				"actions:",
				"  - { name: Read All, handle: read_all }",
				"  - { name: Existing, handle: existing }",
			}, append(tc.resources, "")...), "\n")

			resp, err := svc.ImportResources(context.Background(), &ImportRequest{
				Content: content,
				Options: &ImportOptions{Upsert: boolPtr(false)},
			})

			require.Nil(t, err)
			require.Len(t, resp.Results, 1)
			assert.Equal(t, statusSuccess, resp.Results[0].Status, resp.Results[0].Message)
			assert.Equal(t, tc.expected, rsSvc.actions)
		})
	}
}

// TestImportResourceServer_ServerActionError verifies that a failure to create an action of the
// resource server itself fails the import of that resource server.
func TestImportResourceServer_ServerActionError(t *testing.T) {
	rsSvc := &fakeResourceServerService{actionErrs: map[string]*tidcommon.ServiceError{
		"read_all": {
			Type:  tidcommon.ClientErrorType,
			Code:  resource.ErrorInvalidRequestFormat.Code,
			Error: tidcommon.I18nMessage{DefaultValue: "invalid action"},
		},
	}}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, rsSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: resource_server",
		"id: rs-new",
		"name: Test RS",
		"identifier: test-rs",
		"ouId: ou-explicit",
		"actions:",
		"  - { name: Read All, handle: read_all }",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: content,
		Options: &ImportOptions{Upsert: boolPtr(false)},
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, resource.ErrorInvalidRequestFormat.Code, resp.Results[0].Code)
	assert.Empty(t, rsSvc.resources)
}

// TestImportResourceServer_OUHandleNotFound verifies that an unknown ou_handle on a resource
// server document causes the import to fail with a clear error.
func TestImportResourceServer_OUHandleNotFound(t *testing.T) {
	ouSvc := &fakeOUService{existing: map[string]ou.OrganizationUnit{}}
	rsSvc := &fakeResourceServerService{}
	svc := newImportService(
		nil, nil, nil, nil, ouSvc, nil, nil, nil, nil, rsSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: resource_server",
		"id: rs-new",
		"name: Test RS",
		"handle: test-rs",
		"identifier: test-rs",
		"ouHandle: missing",
		"resources: []",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Empty(t, rsSvc.created)
}

// TestImportResourceServer_OUIDWinsOverHandle verifies that ou_id wins when both ou_id and
// ou_handle are provided, and the OU service is never consulted.
func TestImportResourceServer_OUIDWinsOverHandle(t *testing.T) {
	ouSvc := &fakeOUService{existing: map[string]ou.OrganizationUnit{}}
	rsSvc := &fakeResourceServerService{}
	svc := newImportService(
		nil, nil, nil, nil, ouSvc, nil, nil, nil, nil, rsSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: resource_server",
		"id: rs-new",
		"name: Test RS",
		"handle: test-rs",
		"identifier: test-rs",
		"ouId: ou-explicit",
		"ouHandle: default",
		"resources: []",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: content,
		Options: &ImportOptions{Upsert: boolPtr(false)},
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, rsSvc.created, 1)
	assert.Equal(t, "ou-explicit", rsSvc.created[0].OUID)
}

func TestImportResources_IDPPropertiesArePassedToService(t *testing.T) {
	config.ResetServerRuntime()
	t.Cleanup(config.ResetServerRuntime)
	require.NoError(t, config.InitializeServerRuntime("/tmp/test", &config.Config{
		Crypto: config.CryptoConfig{Encryption: engineconfig.EncryptionConfig{Key: testCryptoKey}},
	}))

	idpSvc := &fakeIDPService{byID: map[string]*providers.IDPDTO{}, byName: map[string]*providers.IDPDTO{}}
	svc := newImportService(
		nil, idpSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: connection",
		"name: google-idp",
		"type: google",
		"clientId: my-client-id",
		"clientSecret: my-client-secret",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: content,
		Options: &ImportOptions{Target: importTargetRuntime},
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, idpSvc.created, 1)

	created := idpSvc.created[0]
	require.Len(t, created.Properties, 2)
	assert.Equal(t, "client_id", created.Properties[0].GetName())
	assert.False(t, created.Properties[0].IsSecret())
	assert.Equal(t, "client_secret", created.Properties[1].GetName())
	assert.True(t, created.Properties[1].IsSecret())

	plainValue, err2 := created.Properties[0].GetValue()
	require.NoError(t, err2)
	assert.Equal(t, "my-client-id", plainValue)
}

func TestImportResources_IDPUpsertUpdatePropertiesArePassedToService(t *testing.T) {
	config.ResetServerRuntime()
	t.Cleanup(config.ResetServerRuntime)
	require.NoError(t, config.InitializeServerRuntime("/tmp/test", &config.Config{
		Crypto: config.CryptoConfig{Encryption: engineconfig.EncryptionConfig{Key: testCryptoKey}},
	}))

	existing := &providers.IDPDTO{ID: "idp-1", Name: "google-idp", Type: providers.IDPTypeGoogle}
	idpSvc := &fakeIDPService{
		byID:   map[string]*providers.IDPDTO{"idp-1": existing},
		byName: map[string]*providers.IDPDTO{"google-idp": existing},
	}
	svc := newImportService(
		nil, idpSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	content := strings.Join([]string{
		"resource_type: connection",
		"id: idp-1",
		"name: google-idp",
		"type: google",
		"clientId: updated-client-id",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: content,
		Options: &ImportOptions{Upsert: boolPtr(true), Target: importTargetRuntime},
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, idpSvc.updated, 1)

	updated := idpSvc.updated[0]
	require.Len(t, updated.Properties, 1)
	assert.Equal(t, "client_id", updated.Properties[0].GetName())

	plainValue, err2 := updated.Properties[0].GetValue()
	require.NoError(t, err2)
	assert.Equal(t, "updated-client-id", plainValue)
}

type ImportNotificationTemplateTestSuite struct {
	suite.Suite
	mockAdapter *notificationTemplateAdapterMock
	svc         *importService
	ctx         context.Context
}

func TestImportNotificationTemplateTestSuite(t *testing.T) {
	suite.Run(t, new(ImportNotificationTemplateTestSuite))
}

func (s *ImportNotificationTemplateTestSuite) SetupTest() {
	s.mockAdapter = newNotificationTemplateAdapterMock(s.T())
	s.svc = s.newService(s.mockAdapter)
	s.ctx = context.Background()
}

// newService builds an importService wired only with the notification template adapter under test.
func (s *ImportNotificationTemplateTestSuite) newService(adapter notificationTemplateAdapter) *importService {
	imp, ok := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, adapter, discardingBus{}).(*importService)
	s.Require().True(ok)
	return imp
}

// expectValidateSucceeds stubs the validation the importer always runs before the handle lookup.
func (s *ImportNotificationTemplateTestSuite) expectValidateSucceeds() {
	s.mockAdapter.EXPECT().
		ValidateTemplate(mock.Anything, notificationtemplate.ChannelTypeEmail, mock.Anything).
		Return(nil).Once()
}

const emailTemplateDoc = `
resource_type: notification_template
channel: email
handle: user-invite
displayName: User Invitation Email
description: Invite.
content:
  subject: Welcome
  body: "<p>{{ctx(inviteLink)}}</p>"
`

func parseFirstDoc(t *testing.T) parsedDocument {
	t.Helper()
	docs, err := parseDocuments(emailTemplateDoc)
	require.NoError(t, err)
	require.Len(t, docs, 1)
	return docs[0]
}

// emailTemplateDocWithOU carries an explicit ouId, used to exercise the immutable-OU rejection on the
// update path.
const emailTemplateDocWithOU = `
resource_type: notification_template
channel: email
handle: user-invite
ouId: ou-b
displayName: User Invitation Email
description: Invite.
content:
  subject: Welcome
  body: "<p>{{ctx(inviteLink)}}</p>"
`

func parseFirstDocWithOU(t *testing.T) parsedDocument {
	t.Helper()
	docs, err := parseDocuments(emailTemplateDocWithOU)
	require.NoError(t, err)
	require.Len(t, docs, 1)
	return docs[0]
}

func (s *ImportNotificationTemplateTestSuite) TestCreate() {
	// Empty options default to upsert enabled, so the importer looks the handle up (a miss) before creating.
	s.expectValidateSucceeds()
	s.mockAdapter.EXPECT().
		GetTemplateByHandle(mock.Anything, notificationtemplate.ChannelTypeEmail, "user-invite").
		Return(nil, &notificationtemplate.ErrorTemplateNotFound).Once()
	s.mockAdapter.EXPECT().CreateTemplate(mock.Anything, notificationtemplate.ChannelTypeEmail,
		mock.MatchedBy(func(req notificationtemplate.CreateTemplateRequest) bool {
			return req.Handle == "user-invite" &&
				req.Content.Subject == "Welcome" &&
				req.Content.Body == "<p>{{ctx(inviteLink)}}</p>"
		})).Return(&notificationtemplate.Template{ID: "new-user-invite", Handle: "user-invite"}, nil).Once()

	outcome := s.svc.importNotificationTemplate(
		s.ctx, parseFirstDoc(s.T()), &ImportOptions{}, false)

	s.Equal(statusSuccess, outcome.Status)
	s.Equal(operationCreate, outcome.Operation)
}

func (s *ImportNotificationTemplateTestSuite) TestCreateKeepsTheDocumentID() {
	doc, err := parseDocuments(`
resource_type: notification_template
id: 01900000-0000-7000-8000-0000000000a0
channel: email
handle: user-invite
displayName: User Invitation Email
description: Invite.
content:
  subject: Welcome
  body: "<p>{{ctx(inviteLink)}}</p>"
`)
	s.Require().NoError(err)
	s.expectValidateSucceeds()
	s.mockAdapter.EXPECT().
		GetTemplateByHandle(mock.Anything, notificationtemplate.ChannelTypeEmail, "user-invite").
		Return(nil, &notificationtemplate.ErrorTemplateNotFound).Once()
	s.mockAdapter.EXPECT().CreateTemplate(mock.Anything, notificationtemplate.ChannelTypeEmail,
		mock.MatchedBy(func(req notificationtemplate.CreateTemplateRequest) bool {
			return req.ID == "01900000-0000-7000-8000-0000000000a0"
		})).Return(&notificationtemplate.Template{ID: "01900000-0000-7000-8000-0000000000a0",
		Handle: "user-invite"}, nil).Once()

	outcome := s.svc.importNotificationTemplate(s.ctx, doc[0], &ImportOptions{}, false)

	s.Equal(statusSuccess, outcome.Status)
	s.Equal("01900000-0000-7000-8000-0000000000a0", outcome.ResourceID)
}

// importedProjectID is the project the notification template import tests place templates in.
const importedProjectID = "proj-1"

func (s *ImportNotificationTemplateTestSuite) TestImportKeepsTheProject() {
	doc, err := parseDocuments(`
resource_type: notification_template
channel: email
handle: user-invite
projectId: proj-1
displayName: User Invitation Email
content:
  subject: Welcome
  body: "<p>{{ctx(inviteLink)}}</p>"
`)
	s.Require().NoError(err)
	s.mockAdapter.EXPECT().
		ValidateTemplate(mock.Anything, notificationtemplate.ChannelTypeEmail,
			mock.MatchedBy(func(req notificationtemplate.CreateTemplateRequest) bool {
				return req.ProjectID == importedProjectID
			})).
		Return(nil).Once()
	s.mockAdapter.EXPECT().
		GetTemplateByHandle(mock.Anything, notificationtemplate.ChannelTypeEmail, "user-invite").
		Return(&notificationtemplate.Template{ID: "existing-id", Handle: "user-invite"}, nil).Once()
	s.mockAdapter.EXPECT().
		UpdateTemplate(mock.Anything, notificationtemplate.ChannelTypeEmail, "existing-id",
			mock.MatchedBy(func(req notificationtemplate.UpdateTemplateRequest) bool {
				return req.ProjectID == importedProjectID
			})).
		Return(&notificationtemplate.Template{ID: "existing-id", Handle: "user-invite"}, nil).Once()

	outcome := s.svc.importNotificationTemplate(s.ctx, doc[0], &ImportOptions{Upsert: boolPtr(true)}, false)

	s.Equal(statusSuccess, outcome.Status)
	s.Equal(operationUpdate, outcome.Operation)
}

// A template exported before templates had projects names none; an upsert of an existing one keeps its project.
// An upsert of a template already in the project it names updates it without checking the project again, as
// an update through the API does, so it imports where the project does not manage templates.
func (s *ImportNotificationTemplateTestSuite) TestUpsertInItsProjectSkipsTheProjectCheck() {
	s.mockAdapter.EXPECT().
		ValidateTemplate(mock.Anything, notificationtemplate.ChannelTypeEmail,
			mock.MatchedBy(func(req notificationtemplate.CreateTemplateRequest) bool {
				return req.ProjectID == importedProjectID
			})).
		Return(&projectscope.ErrorTypeNotManaged).Once()
	s.mockAdapter.EXPECT().
		ValidateTemplate(mock.Anything, notificationtemplate.ChannelTypeEmail,
			mock.MatchedBy(func(req notificationtemplate.CreateTemplateRequest) bool { return req.ProjectID == "" })).
		Return(nil).Once()
	s.mockAdapter.EXPECT().
		ValidateTemplate(mock.Anything, notificationtemplate.ChannelTypeEmail,
			mock.MatchedBy(func(req notificationtemplate.CreateTemplateRequest) bool {
				return req.ProjectID == "other-project"
			})).
		Return(&projectscope.ErrorTypeNotManaged).Once()
	existing := &notificationtemplate.Template{ID: "existing-id", Handle: "user-invite", ProjectID: importedProjectID}
	s.mockAdapter.EXPECT().
		GetTemplateByHandle(mock.Anything, notificationtemplate.ChannelTypeEmail, "user-invite").
		Return(existing, nil).Twice()

	svcErr := s.svc.validateImportedTemplate(s.ctx, notificationtemplate.ChannelTypeEmail,
		notificationtemplate.CreateTemplateRequest{Handle: "user-invite", ProjectID: importedProjectID}, true)
	s.Nil(svcErr)

	svcErr = s.svc.validateImportedTemplate(s.ctx, notificationtemplate.ChannelTypeEmail,
		notificationtemplate.CreateTemplateRequest{Handle: "user-invite", ProjectID: "other-project"}, true)
	s.Equal(&projectscope.ErrorTypeNotManaged, svcErr, "a move into another project is checked")
}

func (s *ImportNotificationTemplateTestSuite) TestUpsertWithoutProjectKeepsTheStoredProject() {
	s.mockAdapter.EXPECT().
		ValidateTemplate(mock.Anything, notificationtemplate.ChannelTypeEmail,
			mock.MatchedBy(func(req notificationtemplate.CreateTemplateRequest) bool { return req.ProjectID == "" })).
		Return(&notificationtemplate.ErrorProjectRequired).Twice()
	s.mockAdapter.EXPECT().
		GetTemplateByHandle(mock.Anything, notificationtemplate.ChannelTypeEmail, "user-invite").
		Return(&notificationtemplate.Template{
			ID: "existing-id", Handle: "user-invite", ProjectID: importedProjectID,
		}, nil).
		Twice()
	s.mockAdapter.EXPECT().
		UpdateTemplate(mock.Anything, notificationtemplate.ChannelTypeEmail, "existing-id",
			mock.MatchedBy(func(req notificationtemplate.UpdateTemplateRequest) bool { return req.ProjectID == "" })).
		Return(&notificationtemplate.Template{
			ID: "existing-id", Handle: "user-invite", ProjectID: importedProjectID,
		}, nil).
		Once()

	outcome := s.svc.importNotificationTemplate(
		s.ctx, parseFirstDoc(s.T()), &ImportOptions{Upsert: boolPtr(true)}, false)

	s.Equal(statusSuccess, outcome.Status)
	s.Equal(operationUpdate, outcome.Operation)
}

// A new template that names no project is still refused where one is required.
func (s *ImportNotificationTemplateTestSuite) TestUpsertWithoutProjectOfNewTemplateFails() {
	s.mockAdapter.EXPECT().
		ValidateTemplate(mock.Anything, notificationtemplate.ChannelTypeEmail, mock.Anything).
		Return(&notificationtemplate.ErrorProjectRequired).Once()
	s.mockAdapter.EXPECT().
		GetTemplateByHandle(mock.Anything, notificationtemplate.ChannelTypeEmail, "user-invite").
		Return(nil, &notificationtemplate.ErrorTemplateNotFound).Once()

	outcome := s.svc.importNotificationTemplate(
		s.ctx, parseFirstDoc(s.T()), &ImportOptions{Upsert: boolPtr(true)}, false)

	s.Equal(statusFailed, outcome.Status)
	s.Equal(notificationtemplate.ErrorProjectRequired.Code, outcome.Code)
}

func (s *ImportNotificationTemplateTestSuite) TestUpsertUpdatesExisting() {
	s.expectValidateSucceeds()
	s.mockAdapter.EXPECT().
		GetTemplateByHandle(mock.Anything, notificationtemplate.ChannelTypeEmail, "user-invite").
		Return(&notificationtemplate.Template{ID: "existing-id", Handle: "user-invite"}, nil).Once()
	s.mockAdapter.EXPECT().
		UpdateTemplate(mock.Anything, notificationtemplate.ChannelTypeEmail, "existing-id", mock.Anything).
		Return(&notificationtemplate.Template{ID: "existing-id", Handle: "user-invite"}, nil).Once()

	outcome := s.svc.importNotificationTemplate(
		s.ctx, parseFirstDoc(s.T()), &ImportOptions{Upsert: boolPtr(true)}, false)

	s.Equal(statusSuccess, outcome.Status)
	s.Equal(operationUpdate, outcome.Operation)
}

func (s *ImportNotificationTemplateTestSuite) TestUpsertRejectsOUChange() {
	// The YAML moves the template to ou-b, but the stored template belongs to ou-a; ouId is immutable,
	// so the update is rejected rather than silently keeping ou-a.
	s.expectValidateSucceeds()
	s.mockAdapter.EXPECT().
		GetTemplateByHandle(mock.Anything, notificationtemplate.ChannelTypeEmail, "user-invite").
		Return(&notificationtemplate.Template{ID: "existing-id", Handle: "user-invite", OUID: "ou-a"}, nil).Once()

	outcome := s.svc.importNotificationTemplate(
		s.ctx, parseFirstDocWithOU(s.T()), &ImportOptions{Upsert: boolPtr(true)}, false)

	s.Equal(statusFailed, outcome.Status)
	s.Equal(operationUpdate, outcome.Operation)
	s.Equal(notificationtemplate.ErrorOUImmutable.Code, outcome.Code)
}

func (s *ImportNotificationTemplateTestSuite) TestDryRunRejectsOUChange() {
	// A dry run predicts the same immutable-OU rejection the real apply would hit.
	s.expectValidateSucceeds()
	s.mockAdapter.EXPECT().
		GetTemplateByHandle(mock.Anything, notificationtemplate.ChannelTypeEmail, "user-invite").
		Return(&notificationtemplate.Template{ID: "existing-id", Handle: "user-invite", OUID: "ou-a"}, nil).Once()

	outcome := s.svc.importNotificationTemplate(
		s.ctx, parseFirstDocWithOU(s.T()), &ImportOptions{Upsert: boolPtr(true)}, true)

	s.Equal(statusFailed, outcome.Status)
	s.Equal(operationUpdate, outcome.Operation)
	s.Equal(notificationtemplate.ErrorOUImmutable.Code, outcome.Code)
}

func (s *ImportNotificationTemplateTestSuite) TestConflictWithoutUpsertFails() {
	s.expectValidateSucceeds()
	s.mockAdapter.EXPECT().CreateTemplate(mock.Anything, notificationtemplate.ChannelTypeEmail, mock.Anything).
		Return(nil, &notificationtemplate.ErrorTemplateHandleConflict).Once()

	outcome := s.svc.importNotificationTemplate(
		s.ctx, parseFirstDoc(s.T()), &ImportOptions{Upsert: boolPtr(false)}, false)

	s.Equal(statusFailed, outcome.Status)
}

func (s *ImportNotificationTemplateTestSuite) TestNoAdapter() {
	svc := s.newService(nil)

	outcome := svc.importNotificationTemplate(
		s.ctx, parseFirstDoc(s.T()), &ImportOptions{}, false)

	s.Equal(statusFailed, outcome.Status)
}

func (s *ImportNotificationTemplateTestSuite) TestDryRunReportsCreateWithoutWriting() {
	s.expectValidateSucceeds()
	s.mockAdapter.EXPECT().
		GetTemplateByHandle(mock.Anything, notificationtemplate.ChannelTypeEmail, "user-invite").
		Return(nil, &notificationtemplate.ErrorTemplateNotFound).Once()

	outcome := s.svc.importNotificationTemplate(
		s.ctx, parseFirstDoc(s.T()), &ImportOptions{}, true)

	s.Equal(statusSuccess, outcome.Status)
	s.Equal(operationCreate, outcome.Operation)
}

func (s *ImportNotificationTemplateTestSuite) TestDryRunReportsUpdateForExisting() {
	s.expectValidateSucceeds()
	s.mockAdapter.EXPECT().
		GetTemplateByHandle(mock.Anything, notificationtemplate.ChannelTypeEmail, "user-invite").
		Return(&notificationtemplate.Template{ID: "existing-id", Handle: "user-invite"}, nil).Once()

	outcome := s.svc.importNotificationTemplate(
		s.ctx, parseFirstDoc(s.T()), &ImportOptions{Upsert: boolPtr(true)}, true)

	s.Equal(statusSuccess, outcome.Status)
	s.Equal(operationUpdate, outcome.Operation)
}

func (s *ImportNotificationTemplateTestSuite) TestUpsertResolvesHandleAfterCreateConflict() {
	// The pre-create lookup misses, so the importer attempts a create. The injected conflict models a row
	// inserted concurrently; the retry lookup then resolves it and the importer falls back to an update.
	s.expectValidateSucceeds()
	s.mockAdapter.EXPECT().
		GetTemplateByHandle(mock.Anything, notificationtemplate.ChannelTypeEmail, "user-invite").
		Return(nil, &notificationtemplate.ErrorTemplateNotFound).Once()
	s.mockAdapter.EXPECT().CreateTemplate(mock.Anything, notificationtemplate.ChannelTypeEmail, mock.Anything).
		Return(nil, &notificationtemplate.ErrorTemplateHandleConflict).Once()
	s.mockAdapter.EXPECT().
		GetTemplateByHandle(mock.Anything, notificationtemplate.ChannelTypeEmail, "user-invite").
		Return(&notificationtemplate.Template{ID: "existing-user-invite", Handle: "user-invite"}, nil).Once()
	s.mockAdapter.EXPECT().
		UpdateTemplate(mock.Anything, notificationtemplate.ChannelTypeEmail, "existing-user-invite", mock.Anything).
		Return(&notificationtemplate.Template{ID: "existing-user-invite", Handle: "user-invite"}, nil).Once()

	outcome := s.svc.importNotificationTemplate(
		s.ctx, parseFirstDoc(s.T()), &ImportOptions{Upsert: boolPtr(true)}, false)

	s.Equal(statusSuccess, outcome.Status)
	s.Equal(operationUpdate, outcome.Operation)
}

func (s *ImportNotificationTemplateTestSuite) TestDryRunReportsConflictForExistingWithoutUpsert() {
	// The handle already exists and upsert is off, so the real apply would fail on the conflict; the
	// dry run must predict that failure rather than reporting a create success.
	s.expectValidateSucceeds()
	s.mockAdapter.EXPECT().
		GetTemplateByHandle(mock.Anything, notificationtemplate.ChannelTypeEmail, "user-invite").
		Return(&notificationtemplate.Template{ID: "existing-id", Handle: "user-invite"}, nil).Once()

	outcome := s.svc.importNotificationTemplate(
		s.ctx, parseFirstDoc(s.T()), &ImportOptions{Upsert: boolPtr(false)}, true)

	s.Equal(statusFailed, outcome.Status)
	s.Equal(notificationtemplate.ErrorTemplateHandleConflict.Code, outcome.Code)
}

func (s *ImportNotificationTemplateTestSuite) TestDryRunReportsValidationFailure() {
	// Validation that the real apply would run fails, so the dry run must report the failure.
	s.mockAdapter.EXPECT().
		ValidateTemplate(mock.Anything, notificationtemplate.ChannelTypeEmail, mock.Anything).
		Return(&notificationtemplate.ErrorMissingSubject).Once()

	outcome := s.svc.importNotificationTemplate(
		s.ctx, parseFirstDoc(s.T()), &ImportOptions{}, true)

	s.Equal(statusFailed, outcome.Status)
	s.Equal(notificationtemplate.ErrorMissingSubject.Code, outcome.Code)
}

// TestImportResourcesCreatesTemplate drives a notification_template document through the public
// ImportResources entry point, covering the parse and dispatch wiring the direct
// importNotificationTemplate tests skip.
func (s *ImportNotificationTemplateTestSuite) TestImportResourcesCreatesTemplate() {
	s.expectValidateSucceeds()
	s.mockAdapter.EXPECT().
		GetTemplateByHandle(mock.Anything, notificationtemplate.ChannelTypeEmail, "user-invite").
		Return(nil, &notificationtemplate.ErrorTemplateNotFound).Once()
	s.mockAdapter.EXPECT().CreateTemplate(mock.Anything, notificationtemplate.ChannelTypeEmail,
		mock.MatchedBy(func(req notificationtemplate.CreateTemplateRequest) bool {
			return req.Handle == "user-invite"
		})).Return(&notificationtemplate.Template{ID: "new-user-invite", Handle: "user-invite"}, nil).Once()

	resp, err := s.svc.ImportResources(s.ctx, &ImportRequest{
		Content: emailTemplateDoc,
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime},
	})

	s.Require().Nil(err)
	s.Require().NotNil(resp)
	s.Equal(1, resp.Summary.Imported)
	s.Require().Len(resp.Results, 1)
	s.Equal(statusSuccess, resp.Results[0].Status)
	s.Equal(operationCreate, resp.Results[0].Operation)
	s.Equal(resourceTypeNotificationTemplate, resp.Results[0].ResourceType)
}

// appDocWithPolicies is one application document carrying sharing policies.
func appDocWithPolicies(id, ouID string) string {
	return strings.Join([]string{
		"resource_type: application",
		"id: " + id,
		"name: App " + id,
		"type: m2m",
		"ouId: " + ouID,
		"sharingPolicies:",
		"  - childUnits:",
		"      mode: all",
		"",
	}, "\n")
}

// The importer applies the policies a document carries, the way it applies role assignments and
// resource server children: itself, after the resource is written.
func TestImportApplicationAppliesSharingPolicies(t *testing.T) {
	appSvc := &fakeApplicationService{existing: map[string]*providers.Application{}}
	sharingSvc := &fakeSharingService{}
	svc := newTestImportServiceWithSharing(appSvc, sharingSvc)

	resp, err := svc.ImportResources(context.Background(),
		&ImportRequest{Content: appDocWithPolicies("app-1", "owner-ou")})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, sharingSvc.calls, 1, "the importer replayed the document's policies")
	assert.Equal(t, application.ApplicationSharingType, sharingSvc.calls[0].resourceType)
	assert.Equal(t, "app-1", sharingSvc.calls[0].resourceID)
	assert.Equal(t, "owner-ou", sharingSvc.calls[0].owningOUID)
	assert.Len(t, sharingSvc.calls[0].policies, 1)
}

// A document carrying no policies asks the sharing adapter nothing.
func TestImportApplicationWithoutPoliciesAsksTheAdapterNothing(t *testing.T) {
	appSvc := &fakeApplicationService{existing: map[string]*providers.Application{}}
	sharingSvc := &fakeSharingService{}
	svc := newTestImportServiceWithSharing(appSvc, sharingSvc)

	content := strings.Join([]string{
		"resource_type: application", "id: app-2", "name: App Two", "type: m2m", "ouId: owner-ou", "",
	}, "\n")
	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, err)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Empty(t, sharingSvc.calls)
}

// An update never moves an application between organization units, so the replay uses the stored
// owner. A document naming a different one would otherwise share it from an organization unit that
// does not own it.
func TestImportApplicationReplaysAgainstTheStoredOwner(t *testing.T) {
	appSvc := &fakeApplicationService{existing: map[string]*providers.Application{
		"app-3": {ID: "app-3", Name: "App Three", OUID: "stored-owner-ou"},
	}}
	sharingSvc := &fakeSharingService{}
	svc := newTestImportServiceWithSharing(appSvc, sharingSvc)

	upsert := true
	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: appDocWithPolicies("app-3", "an-ou-the-document-named"),
		Options: &ImportOptions{Upsert: &upsert},
	})

	require.Nil(t, err)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, sharingSvc.calls, 1)
	assert.Equal(t, "stored-owner-ou", sharingSvc.calls[0].owningOUID)
}

// A refused policy has to undo the create: the caller is told the document failed and gets no id
// back, so an application left behind would hold the name and client id a retry needs.
func TestImportApplicationUndoesTheCreateWhenPoliciesAreRefused(t *testing.T) {
	appSvc := &fakeApplicationService{existing: map[string]*providers.Application{}}
	sharingSvc := &fakeSharingService{failure: &sharing.PolicyReplayError{
		Index: 1, InitiatingOUID: "child-ou", Err: &sharing.ErrorInvalidRequestFormat}}
	svc := newTestImportServiceWithSharing(appSvc, sharingSvc)

	resp, err := svc.ImportResources(context.Background(),
		&ImportRequest{Content: appDocWithPolicies("app-4", "owner-ou")})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, []string{"create:app-4", "delete:app-4"}, appSvc.sequence,
		"the application the refused document created was removed again")
}

// A document names its policies only by position, so the refusal says which one and whose it was.
func TestImportApplicationNamesTheRefusedPolicy(t *testing.T) {
	appSvc := &fakeApplicationService{existing: map[string]*providers.Application{}}
	sharingSvc := &fakeSharingService{failure: &sharing.PolicyReplayError{
		Index: 1, InitiatingOUID: "child-ou", Err: &sharing.ErrorInvalidRequestFormat}}
	svc := newTestImportServiceWithSharing(appSvc, sharingSvc)

	resp, _ := svc.ImportResources(context.Background(),
		&ImportRequest{Content: appDocWithPolicies("app-5", "owner-ou")})

	require.Len(t, resp.Results, 1)
	assert.Equal(t, sharing.ErrorInvalidRequestFormat.Code, resp.Results[0].Code)
	assert.Contains(t, resp.Results[0].Message, "sharing policy 2 (organization unit child-ou)",
		"the result names the entry by position and issuing unit")
	assert.Contains(t, resp.Results[0].Message, sharing.ErrorInvalidRequestFormat.ErrorDescription.DefaultValue,
		"and carries why it was refused")
}

// A deployment with no sharing adapter says so rather than importing the document and dropping the
// policies it carries.
func TestImportApplicationRefusesPoliciesWithoutASharingAdapter(t *testing.T) {
	appSvc := &fakeApplicationService{existing: map[string]*providers.Application{}}
	svc := newTestImportService(appSvc)

	resp, _ := svc.ImportResources(context.Background(),
		&ImportRequest{Content: appDocWithPolicies("app-6", "owner-ou")})

	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Contains(t, resp.Results[0].Message, "sharing")
}

// userDocWithPolicies is a user document in ou-1 that carries one sharing policy.
func userDocWithPolicies(id string) string {
	return strings.Join([]string{
		"resource_type: user",
		"id: " + id,
		"type: person",
		"ouId: ou-1",
		"attributes:",
		"  username: " + id,
		"sharingPolicies:",
		"  - childUnits:",
		"      mode: all",
		"",
	}, "\n")
}

// newTestUserImportWithSharing is an import service with a user adapter and, when given, a sharing
// adapter installed the way Initialize installs the real one.
func newTestUserImportWithSharing(
	userSvc *fakeUserService, sharingSvc *fakeSharingService,
) ImportServiceInterface {
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, userSvc, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})
	if sharingSvc != nil {
		svc.(*importService).sharingService = sharingSvc
	}
	return svc
}

// A user's sharing is replayed by the importer once the user exists, against the unit it lives in.
func TestImportUserAppliesSharingPolicies(t *testing.T) {
	userSvc := &fakeUserService{}
	sharingSvc := &fakeSharingService{}
	svc := newTestUserImportWithSharing(userSvc, sharingSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: userDocWithPolicies("user-1"), Options: &ImportOptions{Upsert: boolPtr(false)}})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, sharingSvc.calls, 1, "the importer replayed the document's policies")
	assert.Equal(t, user.UserSharingType, sharingSvc.calls[0].resourceType)
	assert.Equal(t, "user-1", sharingSvc.calls[0].resourceID)
	assert.Equal(t, "ou-1", sharingSvc.calls[0].owningOUID)
	assert.Len(t, sharingSvc.calls[0].policies, 1)
}

// An update replays the document's policies too.
func TestImportUserReplaysPoliciesOnUpdate(t *testing.T) {
	sharingSvc := &fakeSharingService{}
	svc := newTestUserImportWithSharing(&fakeUserService{existing: map[string]bool{"user-2": true}}, sharingSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: userDocWithPolicies("user-2"), Options: &ImportOptions{Upsert: boolPtr(true)}})

	require.Nil(t, err)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	require.Len(t, sharingSvc.calls, 1)
	assert.Equal(t, "user-2", sharingSvc.calls[0].resourceID)
}

// A document carrying no policies asks the sharing adapter nothing.
func TestImportUserWithoutPoliciesAsksTheAdapterNothing(t *testing.T) {
	sharingSvc := &fakeSharingService{}
	svc := newTestUserImportWithSharing(&fakeUserService{}, sharingSvc)

	content := strings.Join([]string{
		"resource_type: user", "id: user-3", "type: person", "ouId: ou-1", "attributes:", "  username: u3", "",
	}, "\n")
	resp, err := svc.ImportResources(context.Background(),
		&ImportRequest{Content: content, Options: &ImportOptions{Upsert: boolPtr(false)}})

	require.Nil(t, err)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Empty(t, sharingSvc.calls)
}

// A refusal of the change as a whole, such as its revocation, names no single policy of the document.
func TestImportUserReportsAWholeChangeRefusalWithoutAPolicy(t *testing.T) {
	sharingSvc := &fakeSharingService{failure: &sharing.PolicyReplayError{
		Err: &sharing.ErrorSharingChangedDuringRevocation, Whole: true}}
	svc := newTestUserImportWithSharing(&fakeUserService{}, sharingSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: userDocWithPolicies("user-5"), Options: &ImportOptions{Upsert: boolPtr(false)}})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.True(t, strings.HasPrefix(resp.Results[0].Message, "sharing policies: "), resp.Results[0].Message)
	assert.NotContains(t, resp.Results[0].Message, "organization unit )")
}

// A refused policy undoes the create, so a retry does not meet a half-imported user.
func TestImportUserUndoesTheCreateWhenPoliciesAreRefused(t *testing.T) {
	userSvc := &fakeUserService{}
	sharingSvc := &fakeSharingService{failure: &sharing.PolicyReplayError{
		Index: 0, InitiatingOUID: "ou-1", Err: &sharing.ErrorInvalidRequestFormat}}
	svc := newTestUserImportWithSharing(userSvc, sharingSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: userDocWithPolicies("user-4"), Options: &ImportOptions{Upsert: boolPtr(false)}})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Contains(t, resp.Results[0].Message, "sharing policy 1 (organization unit ou-1)")
	assert.Equal(t, []string{"user-4"}, userSvc.deleted, "the user the refused document created was removed")
}

// mandatingUserDoc is a user document in ou-1 whose sharing policy mandates roleID in ou-child.
func mandatingUserDoc(id, roleID string) string {
	return strings.Join([]string{
		"resource_type: user", "id: " + id, "type: person", "ouId: ou-1", "attributes:", "  username: " + id,
		"sharingPolicies:",
		"  - childUnits:",
		"      mode: selected",
		"      units:",
		"        - ouId: ou-child",
		"          reach: unit",
		"          overlayRules:",
		"            roles:",
		"              editable: false",
		"              value: [" + roleID + "]",
		"",
	}, "\n")
}

// mandatedIn returns the roles a replayed user's policies mandate, by organization unit.
func mandatedIn(call sharingReplayCall) map[string][]string {
	mandated := map[string][]string{}
	for _, p := range call.policies {
		if p.ChildUnits == nil {
			continue
		}
		for _, u := range p.ChildUnits.Units {
			if rule, ok := u.OverlayRules[user.RolesFieldKey]; ok && rule.Value != nil {
				mandated[u.OUID] = append(mandated[u.OUID], *rule.Value...)
			}
		}
	}
	return mandated
}

// refuseMandates is a sharing adapter refusing every user replay that mandates roles, as the role side does when
// the role is not there.
func refuseMandates() *fakeSharingService {
	return &fakeSharingService{refuse: func(call sharingReplayCall) *sharing.PolicyReplayError {
		if len(mandatedIn(call)) == 0 {
			return nil
		}
		return &sharing.PolicyReplayError{
			Index: 0, InitiatingOUID: call.owningOUID, Err: &role.ErrorMandatedRoleNotInOU}
	}}
}

// ImportGroupMemberOrderTestSuite covers when an import adds a group's members, relative to the resources it creates.
type ImportGroupMemberOrderTestSuite struct {
	suite.Suite
}

func TestImportGroupMemberOrderTestSuite(t *testing.T) {
	suite.Run(t, new(ImportGroupMemberOrderTestSuite))
}

// A document that cannot be read again for its members or assignments is refused, not half applied.
func (s *ImportGroupMemberOrderTestSuite) TestADocumentThatCannotBeReadAgainIsRefused() {
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{}).(*importService)
	for name, content := range map[string]string{
		"group": "resource_type: group\nid: group-1\nname: Engineers\nmembers: not-a-list\n",
		"role":  "resource_type: role\nid: role-1\nname: Viewer\nassignments: not-a-list\n",
	} {
		s.Run(name, func() {
			docs, err := parseDocuments(content)
			s.Require().NoError(err)
			s.Require().Len(docs, 1)

			var svcErr *tidcommon.ServiceError
			if name == "group" {
				svcErr = svc.linkGroupMembers(context.Background(), docs[0], "group-1")
			} else {
				svcErr = svc.linkRoleAssignments(context.Background(), docs[0], "role-1")
			}

			s.Require().NotNil(svcErr)
			s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
		})
	}
}

// A group is created before the flows that assign it, but its members name users imported later, so they are added once
// those exist.
func (s *ImportGroupMemberOrderTestSuite) TestGroupMembersAreAddedAfterTheUsersTheyName() {
	var order []string
	groups := newGroupAdapterMock(s.T())
	users := newUserAdapterMock(s.T())
	groups.EXPECT().CreateGroup(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, req group.CreateGroupRequest) (*group.Group, *tidcommon.ServiceError) {
			order = append(order, "group created")
			return &group.Group{ID: req.ID, Name: req.Name}, nil
		})
	users.EXPECT().CreateUser(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, u *providers.User) (*providers.User, *tidcommon.ServiceError) {
			order = append(order, "user created")
			return u, nil
		})
	groups.EXPECT().AddGroupMembers(mock.Anything, "group-new", mock.Anything).
		RunAndReturn(func(context.Context, string, []group.Member) (*group.Group, *tidcommon.ServiceError) {
			order = append(order, "members added")
			return &group.Group{}, nil
		})
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, groups, nil, nil, nil, users, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})
	content := strings.Join([]string{
		"resource_type: user", "id: u1", "type: person", "ouId: ou-1", "attributes:", "  username: u1",
		"---",
		"resource_type: group", "id: group-new", "name: Engineers", "ouId: ou-1", "members:", "  - id: u1",
		"    type: user",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(),
		&ImportRequest{Content: content, Options: &ImportOptions{Upsert: boolPtr(false)}})

	s.Require().Nil(err)
	s.Equal(2, resp.Summary.Imported)
	s.Equal([]string{"group created", "user created", "members added"}, order)
}

// ImportUserMandatedRolesTestSuite covers importing a user whose share mandates roles.
type ImportUserMandatedRolesTestSuite struct {
	suite.Suite
}

func TestImportUserMandatedRolesTestSuite(t *testing.T) {
	suite.Run(t, new(ImportUserMandatedRolesTestSuite))
}

// A user and the role its share mandates import together into an empty store: the user's share reaches the child
// unit at once without its roles, the role is imported, and the share is then replayed with the roles, which writes
// the mandates. Nothing is undone.
func (s *ImportUserMandatedRolesTestSuite) TestImportUserMandatingARoleInTheSameDocument() {
	userSvc := &fakeUserService{}
	roleSvc := &fakeRoleService{}
	mandates := map[string][]string{}
	sharingSvc := &fakeSharingService{refuse: func(call sharingReplayCall) *sharing.PolicyReplayError {
		for ouID, roleIDs := range mandatedIn(call) {
			for _, roleID := range roleIDs {
				imported := func(r role.RoleCreationDetail) bool { return r.ID == roleID }
				if !slices.ContainsFunc(roleSvc.created, imported) {
					return &sharing.PolicyReplayError{
						InitiatingOUID: call.owningOUID, Err: &role.ErrorMandatedRoleNotInOU}
				}
			}
			mandates[ouID] = roleIDs
		}
		return nil
	}}
	svc := newImportService(nil, nil, nil, nil, nil, nil, roleSvc, &fakeRoleAssignmentService{}, nil, nil, nil, nil,
		userSvc, nil, nil, nil, nil, nil, nil, nil, discardingBus{})
	svc.(*importService).sharingService = sharingSvc
	content := mandatingUserDoc("user-7", "role-1") + "---\n" + strings.Join([]string{
		"resource_type: role", "id: role-1", "name: auditor", "ouId: ou-1", "permissions: []",
		"sharingPolicies:",
		"  - childUnits:",
		"      mode: selected",
		"      units:",
		"        - ouId: ou-child",
		"          reach: unit",
		"",
	}, "\n")

	resp, err := svc.ImportResources(context.Background(),
		&ImportRequest{Content: content, Options: &ImportOptions{Upsert: boolPtr(false)}})

	s.Require().Nil(err)
	s.Assert().Equal(2, resp.Summary.Imported)
	s.Assert().Equal(0, resp.Summary.Failed)
	s.Assert().Empty(userSvc.deleted, "the user survives")
	s.Assert().Empty(roleSvc.deleted)
	s.Require().Len(sharingSvc.calls, 3)
	s.Assert().Equal(role.RoleSharingType, sharingSvc.calls[0].resourceType, "the role is imported before the user")
	s.Assert().Equal(user.UserSharingType, sharingSvc.calls[1].resourceType)
	s.Assert().Empty(mandatedIn(sharingSvc.calls[1]), "the user's reach is replayed first, without its roles")
	s.Assert().Equal(user.UserSharingType, sharingSvc.calls[2].resourceType)
	s.Assert().Equal(map[string][]string{"ou-child": {"role-1"}}, mandates)
}

// A deferred replay the role side refuses fails the user's own outcome with the refusal's code and undoes its
// create, as an immediate replay does.
func (s *ImportUserMandatedRolesTestSuite) TestImportUserMandatedRolesRefusedUndoTheCreate() {
	userSvc := &fakeUserService{}
	sharingSvc := refuseMandates()
	svc := newTestUserImportWithSharing(userSvc, sharingSvc)

	resp, err := svc.ImportResources(context.Background(),
		&ImportRequest{Content: mandatingUserDoc("user-6", "role-a"), Options: &ImportOptions{Upsert: boolPtr(false)}})

	s.Require().Nil(err)
	s.Require().Len(sharingSvc.calls, 2)
	s.Assert().Empty(mandatedIn(sharingSvc.calls[0]))
	s.Assert().Equal(map[string][]string{"ou-child": {"role-a"}}, mandatedIn(sharingSvc.calls[1]))
	s.Require().Len(resp.Results, 1)
	s.Assert().Equal(statusFailed, resp.Results[0].Status)
	s.Assert().Equal(role.ErrorMandatedRoleNotInOU.Code, resp.Results[0].Code)
	s.Assert().Contains(resp.Results[0].Message, "sharing policy 1 (organization unit ou-1)")
	s.Assert().Equal(0, resp.Summary.Imported)
	s.Assert().Equal(1, resp.Summary.Failed)
	s.Assert().Equal([]string{"user-6"}, userSvc.deleted)
}

// An existing user's policies are not replayed without their roles, which would strip the mandates its share already
// holds: the whole replay waits, and a refusal fails the update without undoing it.
func (s *ImportUserMandatedRolesTestSuite) TestImportExistingUserDefersItsMandatingPolicies() {
	userSvc := &fakeUserService{existing: map[string]bool{"user-8": true}}
	sharingSvc := refuseMandates()
	svc := newTestUserImportWithSharing(userSvc, sharingSvc)

	resp, err := svc.ImportResources(context.Background(),
		&ImportRequest{Content: mandatingUserDoc("user-8", "role-a"), Options: &ImportOptions{Upsert: boolPtr(true)}})

	s.Require().Nil(err)
	s.Require().Len(sharingSvc.calls, 1)
	s.Assert().Equal(map[string][]string{"ou-child": {"role-a"}}, mandatedIn(sharingSvc.calls[0]))
	s.Require().Len(resp.Results, 1)
	s.Assert().Equal(statusFailed, resp.Results[0].Status)
	s.Assert().Equal(operationUpdate, resp.Results[0].Operation)
	s.Assert().Equal(role.ErrorMandatedRoleNotInOU.Code, resp.Results[0].Code)
	s.Assert().Empty(userSvc.deleted)
}

// What the deferred replay of an existing user's policies removed is listed on the user's result, like an immediate
// replay's.
func (s *ImportUserMandatedRolesTestSuite) TestImportExistingUserReportsRemovalsFromItsDeferredReplay() {
	userSvc := &fakeUserService{existing: map[string]bool{"user-8": true}}
	sharingSvc := &fakeSharingService{replay: sharing.PolicyReplay{Removed: []sharing.RemovedPolicy{
		{PolicyID: "p-1", InitiatingOUID: "ou-child", Reshare: true}}}}
	svc := newTestUserImportWithSharing(userSvc, sharingSvc)

	resp, err := svc.ImportResources(context.Background(),
		&ImportRequest{Content: mandatingUserDoc("user-8", "role-a"), Options: &ImportOptions{Upsert: boolPtr(true)}})

	s.Require().Nil(err)
	s.Require().Len(resp.Results, 1)
	s.Assert().Equal(statusSuccess, resp.Results[0].Status)
	s.Assert().Equal([]RemovedSharingPolicy{{PolicyID: "p-1", InitiatingOUID: "ou-child", Reshare: true}},
		resp.Results[0].RemovedSharing)
}

// Stripping the roles for the first replay leaves the document's own policies as they were.
func (s *ImportUserMandatedRolesTestSuite) TestWithoutMandatedRolesCopies() {
	roles := []string{"role-a"}
	rules := map[string]sharing.OverlayRule{user.RolesFieldKey: {Value: &roles}}
	policies := []sharing.PolicyRequest{{
		AllUnits: &sharing.AllUnitsRequest{OverlayRules: rules},
		ChildUnits: &sharing.ChildUnitsRequest{
			OverlayRules: rules, Units: []sharing.ChildUnitRequest{{OverlayRules: rules}}},
		OtherTreeRoots: &sharing.OtherTreeRootsRequest{
			OverlayRules: rules, Units: []sharing.RootUnitRequest{{OverlayRules: rules}}},
	}}

	stripped := withoutMandatedRoles(policies)

	s.Assert().True(mandatesRoles(policies))
	s.Assert().False(mandatesRoles(stripped))
	s.Assert().Equal(rules, policies[0].ChildUnits.Units[0].OverlayRules, "the document is left unchanged")
	s.Assert().Contains(policies[0].OtherTreeRoots.Units[0].OverlayRules, user.RolesFieldKey)
}

// A deployment with no sharing adapter says so rather than importing the user and dropping its
// policies.
func TestImportUserRefusesPoliciesWithoutASharingAdapter(t *testing.T) {
	userSvc := &fakeUserService{}
	svc := newTestUserImportWithSharing(userSvc, nil)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: userDocWithPolicies("user-5"), Options: &ImportOptions{Upsert: boolPtr(false)}})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Contains(t, resp.Results[0].Message, "sharing")
	assert.Equal(t, []string{"user-5"}, userSvc.deleted)
}

type fakeAuthorizationDetailTypeService struct {
	existing    map[string]*providers.AuthorizationDetailType
	created     []providers.AuthorizationDetailType
	updated     []providers.AuthorizationDetailType
	updateErr   *tidcommon.ServiceError
	validateErr *tidcommon.ServiceError
	validated   []providers.AuthorizationDetailType
}

func (f *fakeAuthorizationDetailTypeService) DeleteAuthorizationDetailType(
	_ context.Context, id string,
) *tidcommon.ServiceError {
	delete(f.existing, id)
	return nil
}

func (f *fakeAuthorizationDetailTypeService) GetAuthorizationDetailTypeByValue(
	_ context.Context, value string,
) (*providers.AuthorizationDetailType, *tidcommon.ServiceError) {
	for _, t := range f.existing {
		if t.Type == value {
			return t, nil
		}
	}
	return nil, nil
}

func (f *fakeAuthorizationDetailTypeService) ValidateAuthorizationDetailType(
	_ context.Context, t providers.AuthorizationDetailType,
) *tidcommon.ServiceError {
	f.validated = append(f.validated, t)
	return f.validateErr
}

func (f *fakeAuthorizationDetailTypeService) CreateAuthorizationDetailType(
	_ context.Context, t providers.AuthorizationDetailType,
) (*providers.AuthorizationDetailType, *tidcommon.ServiceError) {
	f.created = append(f.created, t)
	return &t, nil
}

func (f *fakeAuthorizationDetailTypeService) GetAuthorizationDetailType(
	_ context.Context, id string,
) (*providers.AuthorizationDetailType, *tidcommon.ServiceError) {
	if t, ok := f.existing[id]; ok {
		return t, nil
	}
	return nil, &authzdetailmgt.ErrorTypeNotFound
}

func (f *fakeAuthorizationDetailTypeService) UpdateAuthorizationDetailType(
	ctx context.Context, id string, t providers.AuthorizationDetailType,
) (*providers.AuthorizationDetailType, *tidcommon.ServiceError) {
	if _, svcErr := f.GetAuthorizationDetailType(ctx, id); svcErr != nil {
		return nil, svcErr
	}
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	f.updated = append(f.updated, t)
	return &t, nil
}

// withAuthorizationDetailTypeStore initializes the server runtime with the given type store mode.
func withAuthorizationDetailTypeStore(t *testing.T, store string) {
	config.ResetServerRuntime()
	t.Cleanup(config.ResetServerRuntime)
	require.NoError(t, config.InitializeServerRuntime("/tmp/test", &config.Config{
		AuthorizationDetailType: config.AuthorizationDetailTypeConfig{Store: store},
	}))
}

func newAuthorizationDetailTypeImportService(adtSvc authorizationDetailTypeAdapter) ImportServiceInterface {
	svc := newImportService(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		nil, nil, nil, discardingBus{})
	svc.(*importService).authorizationDetailTypeService = adtSvc
	return svc
}

const authorizationDetailTypeDocument = `resource_type: authorization_detail_type
id: adt-1
type: payment_initiation
name: Payment initiation
version: 2
schema: '{"type":"object","properties":{"amount":{"type":"string"}}}'
consentTemplate: Pay {{amount}}
processor:
  endpoint: https://bank.example.com/rar
reuse: false
`

func TestImportAuthorizationDetailType_CreatesWhenAbsent(t *testing.T) {
	adtSvc := &fakeAuthorizationDetailTypeService{}
	svc := newAuthorizationDetailTypeImportService(adtSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: authorizationDetailTypeDocument})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	require.Len(t, adtSvc.created, 1)
	created := adtSvc.created[0]
	assert.Equal(t, "adt-1", created.ID, "the type keeps the id it was exported with")
	assert.Equal(t, "Pay {{amount}}", created.ConsentTemplate, "consent placeholders survive template resolution")
	assert.Equal(t, "https://bank.example.com/rar", created.Processor.Endpoint)
	assert.False(t, created.Reuse)
	assert.JSONEq(t, `{"type":"object","properties":{"amount":{"type":"string"}}}`, string(created.Schema))
}

func TestImportAuthorizationDetailType_UpdatesWhenPresent(t *testing.T) {
	adtSvc := &fakeAuthorizationDetailTypeService{existing: map[string]*providers.AuthorizationDetailType{
		"adt-1": {ID: "adt-1", Type: "payment_initiation"},
	}}
	svc := newAuthorizationDetailTypeImportService(adtSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: authorizationDetailTypeDocument})

	require.Nil(t, err)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	require.Len(t, adtSvc.updated, 1)
	assert.Empty(t, adtSvc.created)

	resp, err = svc.ImportResources(context.Background(), &ImportRequest{
		Content: authorizationDetailTypeDocument, DryRun: true,
	})
	require.Nil(t, err)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	assert.Len(t, adtSvc.updated, 1, "a dry run changes nothing")
}

func TestImportAuthorizationDetailType_ReportsDeclarativeType(t *testing.T) {
	adtSvc := &fakeAuthorizationDetailTypeService{
		existing: map[string]*providers.AuthorizationDetailType{
			"adt-1": {ID: "adt-1", IsReadOnly: true},
		},
		updateErr: &authzdetailmgt.ErrorImmutableType,
	}
	svc := newAuthorizationDetailTypeImportService(adtSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: authorizationDetailTypeDocument})

	require.Nil(t, err)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, authzdetailmgt.ErrorImmutableType.Code, resp.Results[0].Code)
	assert.Empty(t, adtSvc.created)
}

func TestImportAuthorizationDetailType_DryRunCreateAndFailures(t *testing.T) {
	withAuthorizationDetailTypeStore(t, "")
	adtSvc := &fakeAuthorizationDetailTypeService{}
	svc := newAuthorizationDetailTypeImportService(adtSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: authorizationDetailTypeDocument, DryRun: true,
	})
	require.Nil(t, err)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	assert.Empty(t, adtSvc.created)

	resp, err = svc.ImportResources(context.Background(), &ImportRequest{
		Content: "resource_type: authorization_detail_type\nid: adt-1\nname: Bad\nschema: 'not json'\n",
	})
	require.Nil(t, err)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, ErrorInvalidYAMLContent.Code, resp.Results[0].Code)

	resp, err = newAuthorizationDetailTypeImportService(nil).ImportResources(context.Background(),
		&ImportRequest{Content: authorizationDetailTypeDocument})
	require.Nil(t, err)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
}

func TestImportAuthorizationDetailType_DeletesAType(t *testing.T) {
	adtSvc := existingTypes(&providers.AuthorizationDetailType{ID: "adt-1", Type: "payment_initiation"},
		&providers.AuthorizationDetailType{ID: "adt-2", Type: "other"})
	svc := newAuthorizationDetailTypeImportService(adtSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Deletions: []ResourceDeletion{{ResourceType: resourceTypeAuthorizationDetailType, ID: "adt-1"}},
	})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, 1, resp.Summary.Deleted)
	assert.NotContains(t, adtSvc.existing, "adt-1")
	assert.Contains(t, adtSvc.existing, "adt-2", "unrelated types must be left alone")
}

// existingTypes returns an authorization details type service holding the given types.
func existingTypes(types ...*providers.AuthorizationDetailType) *fakeAuthorizationDetailTypeService {
	existing := make(map[string]*providers.AuthorizationDetailType, len(types))
	for _, t := range types {
		existing[t.ID] = t
	}
	return &fakeAuthorizationDetailTypeService{existing: existing}
}

// A dry run refuses what the real import would, reporting the operation that import would perform.
func TestImportAuthorizationDetailType_DryRunPredictsRefusals(t *testing.T) {
	invalidUpdate := existingTypes(&providers.AuthorizationDetailType{ID: "adt-1", Type: "payment_initiation"})
	invalidUpdate.validateErr = &authzdetailmgt.ErrorInvalidSchema
	cases := map[string]struct {
		service   *fakeAuthorizationDetailTypeService
		options   *ImportOptions
		store     string
		code      string
		operation string
	}{
		"invalid type": {&fakeAuthorizationDetailTypeService{validateErr: &authzdetailmgt.ErrorInvalidSchema}, nil,
			"", authzdetailmgt.ErrorInvalidSchema.Code, operationCreate},
		"invalid update": {invalidUpdate, nil, "", authzdetailmgt.ErrorInvalidSchema.Code, operationUpdate},
		"type value taken": {existingTypes(&providers.AuthorizationDetailType{ID: "adt-other",
			Type: "payment_initiation"}), nil, "", authzdetailmgt.ErrorTypeConflict.Code, operationCreate},
		"id taken without upsert": {existingTypes(&providers.AuthorizationDetailType{ID: "adt-1", Type: "other"}),
			&ImportOptions{Upsert: boolPtr(false)}, "", authzdetailmgt.ErrorTypeIDConflict.Code, operationCreate},
		"declarative type": {existingTypes(&providers.AuthorizationDetailType{ID: "adt-1",
			Type: "payment_initiation", IsReadOnly: true}), nil, "", authzdetailmgt.ErrorImmutableType.Code,
			operationUpdate},
		"type value changed": {existingTypes(&providers.AuthorizationDetailType{ID: "adt-1", Type: "other"}), nil,
			"", authzdetailmgt.ErrorTypeValueImmutable.Code, operationUpdate},
		"create in declarative-only mode": {&fakeAuthorizationDetailTypeService{}, nil, "declarative",
			authzdetailmgt.ErrorDeclarativeModeCreateNotAllowed.Code, operationCreate},
	}
	for name, tc := range cases {
		withAuthorizationDetailTypeStore(t, tc.store)
		resp, err := newAuthorizationDetailTypeImportService(tc.service).ImportResources(context.Background(),
			&ImportRequest{Content: authorizationDetailTypeDocument, DryRun: true, Options: tc.options})
		require.Nil(t, err, name)
		assert.Equal(t, statusFailed, resp.Results[0].Status, name)
		assert.Equal(t, tc.code, resp.Results[0].Code, name)
		assert.Equal(t, tc.operation, resp.Results[0].Operation, name)
		assert.Empty(t, tc.service.created, name)
		assert.Empty(t, tc.service.updated, name)
	}
}

// A dry run create checks the credential as sent, not against a stored type that holds the id, as the
// real create does.
func TestImportAuthorizationDetailType_DryRunCreateIgnoresTheStoredType(t *testing.T) {
	withAuthorizationDetailTypeStore(t, "")
	adtSvc := existingTypes(&providers.AuthorizationDetailType{ID: "adt-1", Type: "other"})

	resp, err := newAuthorizationDetailTypeImportService(adtSvc).ImportResources(context.Background(),
		&ImportRequest{Content: authorizationDetailTypeDocument, DryRun: true,
			Options: &ImportOptions{Upsert: boolPtr(false)}})

	require.Nil(t, err)
	assert.Equal(t, authzdetailmgt.ErrorTypeIDConflict.Code, resp.Results[0].Code)
	require.Len(t, adtSvc.validated, 1)
	assert.Empty(t, adtSvc.validated[0].ID)
}

// A dry run takes a project the same import creates as there, as the real import finds it, and refuses the type as
// the real import would when the project would not manage authorization details types; a project it does not
// create is refused as before.
func TestImportAuthorizationDetailType_DryRunTakesAPlannedProject(t *testing.T) {
	withAuthorizationDetailTypeStore(t, "")
	project := plannedProjectDocument
	adt := "---\n" + authorizationDetailTypeDocument + "projectId: project-1\n"
	for name, tc := range map[string]struct {
		content          string
		projectsRequired bool
		status           string
		code             string
	}{
		"planned managing the type": {project + "managedTypes:\n  - authzdetail\n" + adt, false, statusSuccess, ""},
		"planned managing other types": {project + "managedTypes:\n  - flow\n" + adt, false, statusFailed,
			projectscope.TypeNotManagedErrorCode},
		"planned managing nothing where projects are optional": {project + adt, false, statusFailed,
			projectscope.TypeNotManagedErrorCode},
		"planned managing everything where projects are required": {project + adt, true, statusSuccess, ""},
		"not planned": {adt[len("---\n"):], false, statusFailed, authzdetailmgt.ErrorInvalidProject.Code},
	} {
		adtSvc := &fakeAuthorizationDetailTypeService{validateErr: &authzdetailmgt.ErrorInvalidProject}
		svc := newImportServiceWithProjects(nil, &fakeProjectService{required: tc.projectsRequired})
		svc.(*importService).authorizationDetailTypeService = adtSvc

		resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: tc.content, DryRun: true})

		require.Nil(t, err, name)
		last := resp.Results[len(resp.Results)-1]
		assert.Equal(t, resourceTypeAuthorizationDetailType, last.ResourceType, name)
		assert.Equal(t, tc.status, last.Status, name)
		assert.Equal(t, tc.code, last.Code, name)
		assert.Empty(t, adtSvc.created, name)
	}
}

// A dry run refuses any other validation failure of a type in a planned project.
func TestImportAuthorizationDetailType_DryRunRefusesOtherFailuresInAPlannedProject(t *testing.T) {
	withAuthorizationDetailTypeStore(t, "")
	adtSvc := &fakeAuthorizationDetailTypeService{validateErr: &authzdetailmgt.ErrorProjectRequired}
	svc := newImportServiceWithProjects(nil, &fakeProjectService{})
	svc.(*importService).authorizationDetailTypeService = adtSvc

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{DryRun: true,
		Content: plannedProjectDocument +
			"managedTypes:\n  - authzdetail\n---\n" + authorizationDetailTypeDocument + "projectId: project-1\n"})

	require.Nil(t, err)
	require.Len(t, resp.Results, 2)
	assert.Equal(t, statusFailed, resp.Results[1].Status)
	assert.Equal(t, authzdetailmgt.ErrorProjectRequired.Code, resp.Results[1].Code)
}

// An id wider than the store's ID column is refused before anything is written.
func TestImportAuthorizationDetailType_RefusesAnOverlongID(t *testing.T) {
	adtSvc := &fakeAuthorizationDetailTypeService{}
	content := strings.Replace(authorizationDetailTypeDocument, "id: adt-1", "id: "+strings.Repeat("a", 256), 1)

	for _, dryRun := range []bool{false, true} {
		resp, err := newAuthorizationDetailTypeImportService(adtSvc).ImportResources(context.Background(),
			&ImportRequest{Content: content, DryRun: dryRun})
		require.Nil(t, err)
		assert.Equal(t, statusFailed, resp.Results[0].Status)
		assert.Equal(t, ErrorInvalidYAMLContent.Code, resp.Results[0].Code)
	}
	assert.Empty(t, adtSvc.created)
}

func TestDeleteResource_RemovesAuthorizationDetailTypeFile(t *testing.T) {
	tempHome := t.TempDir()
	config.ResetServerRuntime()
	t.Cleanup(config.ResetServerRuntime)
	require.NoError(t, config.InitializeServerRuntime(tempHome, &config.Config{}))

	resourceDir := filepath.Join(tempHome, "config", "resources", "authorization_detail_types")
	require.NoError(t, os.MkdirAll(resourceDir, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(resourceDir, "payment.yaml"),
		[]byte(authorizationDetailTypeDocument), 0o600))

	resp, svcErr := newAuthorizationDetailTypeImportService(nil).DeleteResource(context.Background(),
		&DeleteResourceRequest{ResourceType: resourceTypeAuthorizationDetailType, ResourceKey: "adt-1"})

	require.Nil(t, svcErr)
	assert.Equal(t, "payment.yaml", resp.DeletedFile)
	_, statErr := os.Stat(filepath.Join(resourceDir, "payment.yaml"))
	assert.True(t, os.IsNotExist(statErr))
}

// connectionKind describes how the importer drives the service of one kind of connection, so a scenario runs against
// each kind.
type connectionKind struct {
	name string
	// doc is a connection document of the kind with the given id, naming its owner by the given lines.
	doc func(id, owner string) string
	// service returns the mock of the service of the kind, and the methods the importer calls on it.
	service                                func() *mock.Mock
	resolveMethod, createMethod, getMethod string
	// created is what the service answers a create call with, and stored what it answers a get call with for a
	// connection owned by the given organization unit.
	created any
	stored  func(ouID string) any
	// updateNotAllowedCode is the code of the error the service answers an update to another owner with.
	updateNotAllowedCode string
}

// ownerCall is a call to the service to resolve the owner of a connection document.
type ownerCall struct {
	// wantOUID and wantHandle are the owner the document names, which the importer hands to the service.
	wantOUID, wantHandle string
	// setOUID is the organization unit the service resolves the owner to, when it is not empty.
	setOUID string
	// svcErr is the error the service answers with.
	svcErr *tidcommon.ServiceError
}

type ImportConnectionOUTestSuite struct {
	suite.Suite
	idpService    *idpAdapterMock
	senderService *senderAdapterMock
	pdpService    *authZENPDPAdapterMock
	svc           ImportServiceInterface
}

func TestImportConnectionOUTestSuite(t *testing.T) {
	suite.Run(t, new(ImportConnectionOUTestSuite))
}

func (s *ImportConnectionOUTestSuite) SetupTest() {
	s.idpService = newIdpAdapterMock(s.T())
	s.senderService = newSenderAdapterMock(s.T())
	s.pdpService = newAuthZENPDPAdapterMock(s.T())
	s.svc = newImportService(
		nil, s.idpService, s.senderService, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		nil, nil, discardingBus{}, s.pdpService)
}

// ownerFields returns the pointers to the ouId and the ouHandle of the connection a resolve call is made with, which
// every kind of connection holds in fields of those names.
func ownerFields(arg any) (ouID, ouHandle *string) {
	connection := reflect.ValueOf(arg).Elem()
	return connection.FieldByName("OUID").Addr().Interface().(*string),
		connection.FieldByName("OUHandle").Addr().Interface().(*string)
}

// createdOU returns the organization unit the argument of a create call names, which is a connection or a request
// that holds it in a field named OUID.
func createdOU(arg any) string {
	return reflect.Indirect(reflect.ValueOf(arg)).FieldByName("OUID").String()
}

// expectResolve expects the service of the kind to be asked to resolve the owner of the document.
func (s *ImportConnectionOUTestSuite) expectResolve(kind connectionKind, call ownerCall) {
	kind.service().On(kind.resolveMethod, mock.Anything, mock.MatchedBy(func(arg any) bool {
		ouID, ouHandle := ownerFields(arg)
		return *ouID == call.wantOUID && *ouHandle == call.wantHandle
	})).Run(func(args mock.Arguments) {
		if call.setOUID != "" {
			ouID, _ := ownerFields(args.Get(1))
			*ouID = call.setOUID
		}
	}).Return(call.svcErr).Once()
}

// expectCreate expects the connection to be created under the given organization unit.
func (s *ImportConnectionOUTestSuite) expectCreate(kind connectionKind, ouID string) {
	kind.service().On(kind.createMethod, mock.Anything, mock.MatchedBy(func(arg any) bool {
		return createdOU(arg) == ouID
	})).Return(kind.created, (*tidcommon.ServiceError)(nil)).Once()
}

// expectExisting expects the service to hold the connection of the document, owned by the given organization unit.
func (s *ImportConnectionOUTestSuite) expectExisting(kind connectionKind, ouID string) {
	kind.service().On(kind.getMethod, mock.Anything, "conn-1").
		Return(kind.stored(ouID), (*tidcommon.ServiceError)(nil)).Once()
}

// kinds returns the three kinds of connection the importer drives, each over the suite's mocks.
func (s *ImportConnectionOUTestSuite) kinds() []connectionKind {
	return []connectionKind{
		{
			name: "identity provider",
			doc: func(id, owner string) string {
				return "resource_type: connection\n" + idLine(id) + "name: idp-one\ntype: google\n" + owner +
					"clientId: abc\n"
			},
			service:       func() *mock.Mock { return &s.idpService.Mock },
			resolveMethod: "ResolveIdentityProviderOU", createMethod: "CreateIdentityProvider",
			getMethod: "GetIdentityProvider",
			created:   &providers.IDPDTO{ID: "idp-new", Name: "idp-one"},
			stored: func(ouID string) any {
				return &providers.IDPDTO{ID: "conn-1", Name: "idp-one", OUID: ouID, Type: providers.IDPTypeGoogle}
			},
			updateNotAllowedCode: idp.ErrorIDPOUUpdateNotAllowed.Code,
		},
		{
			name: "notification sender",
			doc: func(id, owner string) string {
				return "resource_type: connection\n" + idLine(id) + "name: sms\ntype: twilio\n" + owner +
					"accountSid: AC1\nauthToken: t\nsenderId: x\n"
			},
			service:       func() *mock.Mock { return &s.senderService.Mock },
			resolveMethod: "ResolveSenderOU", createMethod: "CreateSender", getMethod: "GetSender",
			created: &ncommon.NotificationSenderDTO{ID: "sender-new", Name: "sms"},
			stored: func(ouID string) any {
				return &ncommon.NotificationSenderDTO{ID: "conn-1", Name: "sms", OUID: ouID}
			},
			updateNotAllowedCode: notification.ErrorSenderOUUpdateNotAllowed.Code,
		},
		{
			name: "AuthZEN PDP",
			doc: func(id, owner string) string {
				return "resource_type: connection\n" + idLine(id) + "name: pdp\ntype: authzen-pdp\n" + owner +
					"endpoint: https://pdp.example.com\n"
			},
			service:       func() *mock.Mock { return &s.pdpService.Mock },
			resolveMethod: "ResolveConnectionOU", createMethod: "CreateAuthZENPDPConnection",
			getMethod: "GetAuthZENPDP",
			created:   &authzenpdp.AuthZENPDPConnection{ID: "pdp-new", Name: "pdp"},
			stored: func(ouID string) any {
				return &authzenpdp.AuthZENPDPConnection{ID: "conn-1", Name: "pdp", OUID: ouID}
			},
			updateNotAllowedCode: authzenpdp.ErrorOUUpdateNotAllowed.Code,
		},
	}
}

// idLine is the id line of a connection document, which is empty for a document that has no id.
func idLine(id string) string {
	if id == "" {
		return ""
	}
	return "id: " + id + "\n"
}

// importOne imports a document that holds one connection and returns its outcome.
func (s *ImportConnectionOUTestSuite) importOne(content string, dryRun bool) ImportItemOutcome {
	resp, err := s.svc.ImportResources(context.Background(), &ImportRequest{Content: content, DryRun: dryRun})
	s.Require().Nil(err)
	s.Require().Len(resp.Results, 1)
	return resp.Results[0]
}

func (s *ImportConnectionOUTestSuite) TestOwnerIsResolvedByTheServiceOfTheKind() {
	for _, kind := range s.kinds() {
		s.Run(kind.name, func() {
			s.SetupTest()
			s.expectResolve(kind, ownerCall{wantHandle: "default", setOUID: "ou-default"})
			s.expectCreate(kind, "ou-default")

			outcome := s.importOne(kind.doc("", "ouHandle: default\n"), false)

			s.Equal(statusSuccess, outcome.Status)
			s.Equal(operationCreate, outcome.Operation)
		})
	}
}

func (s *ImportConnectionOUTestSuite) TestOUIDAndHandleAreBothHandedToTheService() {
	for _, kind := range s.kinds() {
		s.Run(kind.name, func() {
			s.SetupTest()
			s.expectResolve(kind, ownerCall{wantOUID: "ou-other", wantHandle: "default"})
			s.expectCreate(kind, "ou-other")

			outcome := s.importOne(kind.doc("", "ouId: ou-other\nouHandle: default\n"), false)

			s.Equal(statusSuccess, outcome.Status)
		})
	}
}

func (s *ImportConnectionOUTestSuite) TestOwnerTheServiceCannotResolveFailsTheItem() {
	for _, kind := range s.kinds() {
		for _, dryRun := range []bool{false, true} {
			s.Run(fmt.Sprintf("%s dry run %t", kind.name, dryRun), func() {
				s.SetupTest()
				s.expectResolve(kind, ownerCall{wantHandle: "missing", svcErr: &authzenpdp.ErrorInvalidOU})

				outcome := s.importOne(kind.doc("", "ouHandle: missing\n"), dryRun)

				s.Equal(statusFailed, outcome.Status)
				s.Equal(authzenpdp.ErrorInvalidOU.Code, outcome.Code)
			})
		}
	}
}

func (s *ImportConnectionOUTestSuite) TestDryRunRefusesToMoveAnExistingConnection() {
	for _, kind := range s.kinds() {
		s.Run(kind.name, func() {
			s.SetupTest()
			s.expectResolve(kind, ownerCall{wantOUID: "ou-2"})
			s.expectExisting(kind, "ou-1")

			outcome := s.importOne(kind.doc("conn-1", "ouId: ou-2\n"), true)

			s.Equal(statusFailed, outcome.Status)
			s.Equal(kind.updateNotAllowedCode, outcome.Code)
		})
	}
}

func (s *ImportConnectionOUTestSuite) TestDryRunAcceptsTheOwnerAnExistingConnectionHas() {
	for _, kind := range s.kinds() {
		s.Run(kind.name, func() {
			s.SetupTest()
			s.expectResolve(kind, ownerCall{wantOUID: "ou-1"})
			s.expectExisting(kind, "ou-1")

			outcome := s.importOne(kind.doc("conn-1", "ouId: ou-1\n"), true)

			s.Equal(statusSuccess, outcome.Status)
			s.Equal(operationUpdate, outcome.Operation)
		})
	}
}

func (s *ImportConnectionOUTestSuite) TestDryRunRefusesAnIdentityProviderUpdateThatChangesAnImmutableField() {
	issuer := func(value string) []cmodels.Property {
		prop, err := cmodels.NewProperty(idp.PropCredentialIssuer, value, false)
		s.Require().NoError(err)
		return []cmodels.Property{*prop}
	}
	cases := []struct {
		name     string
		doc      string
		stored   *providers.IDPDTO
		wantCode string
	}{
		{
			name: "type",
			doc:  "resource_type: connection\nid: conn-1\nname: idp-one\ntype: google\nouId: ou-1\nclientId: abc\n",
			stored: &providers.IDPDTO{ID: "conn-1", Name: "idp-one", OUID: "ou-1",
				Type: providers.IDPTypeOIDC},
			wantCode: idp.ErrorIDPTypeImmutable.Code,
		},
		{
			name: "credential issuer",
			doc: "resource_type: connection\nid: conn-1\nname: issuer\ntype: vc-issuer\nouId: ou-1\n" +
				"credentialIssuer: https://other.example.com\nsubjectClaim: sub\n",
			stored: &providers.IDPDTO{ID: "conn-1", Name: "issuer", OUID: "ou-1",
				Type: providers.IDPTypeVCIssuer, Properties: issuer("https://issuer.example.com")},
			wantCode: idp.ErrorIDPCredentialIssuerImmutable.Code,
		},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			s.SetupTest()
			kind := s.kinds()[0]
			s.expectResolve(kind, ownerCall{wantOUID: "ou-1"})
			s.idpService.On("GetIdentityProvider", mock.Anything, "conn-1").
				Return(tc.stored, (*tidcommon.ServiceError)(nil)).Once()

			outcome := s.importOne(tc.doc, true)

			s.Equal(statusFailed, outcome.Status)
			s.Equal(tc.wantCode, outcome.Code)
		})
	}
}

const httpConnectionImportDoc = `resource_type: connection
id: http-1
type: http
name: Risk Engine
url: %s
timeoutMs: 5000
authentication:
  type: basic
  properties:
    username: svc-user
%s`

const (
	httpImportURL          = "https://risk.example.com/evaluate"
	httpImportPasswordLine = "    password: doc-pw\n"
)

type ImportHTTPConnectionTestSuite struct {
	suite.Suite
	adapter *httpConnectionAdapterMock
	svc     ImportServiceInterface
}

func TestImportHTTPConnectionTestSuite(t *testing.T) {
	suite.Run(t, new(ImportHTTPConnectionTestSuite))
}

func (s *ImportHTTPConnectionTestSuite) SetupTest() {
	s.adapter = newHttpConnectionAdapterMock(s.T())
	s.svc = s.newService(nil, nil, s.adapter)
}

// newService builds an import service over the connection adapters an HTTP connection test reaches.
func (s *ImportHTTPConnectionTestSuite) newService(idpSvc idpAdapter, senderSvc senderAdapter,
	httpSvc httpConnectionAdapter) ImportServiceInterface {
	svc := newImportService(newAppService(), idpSvc, senderSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		nil, nil, nil, nil, nil, nil, nil, nil, discardingBus{})
	svc.(*importService).httpConnectionService = httpSvc
	return svc
}

func (s *ImportHTTPConnectionTestSuite) importHTTPConnection(url, passwordLine string, dryRun bool) ImportItemOutcome {
	s.T().Helper()
	s.adapter.EXPECT().ResolveConnectionOU(mock.Anything, mock.Anything).Return(nil).Maybe()
	resp, err := s.svc.ImportResources(context.Background(), &ImportRequest{
		Content: fmt.Sprintf(httpConnectionImportDoc, url, passwordLine),
		DryRun:  dryRun,
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime},
	})
	s.Require().Nil(err)
	s.Require().Len(resp.Results, 1)
	return resp.Results[0]
}

func (s *ImportHTTPConnectionTestSuite) storedPassword(props []cmodels.Property) string {
	s.T().Helper()
	authConfig, err := outboundauth.FromProperties(props)
	s.Require().NoError(err)
	return authConfig.Get(outboundauth.FieldBasicPassword)
}

func (s *ImportHTTPConnectionTestSuite) stored() *httpconnection.HTTPConnection {
	authProps, err := outboundauth.ToProperties(outboundauth.Config{Type: outboundauth.TypeBasic,
		Properties: map[string]string{
			outboundauth.FieldBasicUsername: "svc-user",
			outboundauth.FieldBasicPassword: "stored-pw",
		}})
	s.Require().NoError(err)
	return &httpconnection.HTTPConnection{ID: "http-1", Name: "Risk Engine", URL: httpImportURL,
		AuthProperties: authProps}
}

// httpSharingImportDoc is an HTTP connection document that names its owner by handle only and carries one
// sharing policy.
const httpSharingImportDoc = `resource_type: connection
id: http-1
type: http
name: Risk Engine
url: https://risk.example.com/evaluate
ouHandle: root
sharingPolicies:
  - childUnits:
      mode: all
`

func (s *ImportHTTPConnectionTestSuite) importSharedHTTPConnection(sharingSvc *fakeSharingService) ImportItemOutcome {
	s.T().Helper()
	s.svc.(*importService).sharingService = sharingSvc
	resp, err := s.svc.ImportResources(context.Background(), &ImportRequest{
		Content: httpSharingImportDoc,
		Options: &ImportOptions{Upsert: boolPtr(false), Target: importTargetRuntime},
	})
	s.Require().Nil(err)
	s.Require().Len(resp.Results, 1)
	return resp.Results[0]
}

// A document that names its owner by handle is shared against the unit the handle resolves to.
func (s *ImportHTTPConnectionTestSuite) TestSharingIsReplayedAgainstTheResolvedOwner() {
	sharingSvc := &fakeSharingService{}
	s.adapter.EXPECT().ResolveConnectionOU(mock.Anything, mock.Anything).
		Run(func(_ context.Context, connection *httpconnection.HTTPConnection) { connection.OUID = "ou-root" }).
		Return(nil)
	s.adapter.EXPECT().CreateHTTPConnection(mock.Anything, mock.Anything).
		Return(&httpconnection.HTTPConnection{ID: "http-1", Name: "Risk Engine"}, nil)

	outcome := s.importSharedHTTPConnection(sharingSvc)

	s.Equal(statusSuccess, outcome.Status, outcome.Message)
	s.Require().Len(sharingSvc.calls, 1)
	s.Equal(connection.ConnectionSharingType, sharingSvc.calls[0].resourceType)
	s.Equal("http-1", sharingSvc.calls[0].resourceID)
	s.Equal("ou-root", sharingSvc.calls[0].owningOUID)
	s.Len(sharingSvc.calls[0].policies, 1)
}

// A refused policy fails the document, and a connection the import just created is removed.
func (s *ImportHTTPConnectionTestSuite) TestRefusedPoliciesRemoveTheCreatedConnection() {
	sharingSvc := &fakeSharingService{failure: &sharing.PolicyReplayError{
		Index: 0, InitiatingOUID: "ou-root", Err: &sharing.ErrorPolicyExists}}
	s.adapter.EXPECT().ResolveConnectionOU(mock.Anything, mock.Anything).
		Run(func(_ context.Context, connection *httpconnection.HTTPConnection) { connection.OUID = "ou-root" }).
		Return(nil)
	s.adapter.EXPECT().CreateHTTPConnection(mock.Anything, mock.Anything).
		Return(&httpconnection.HTTPConnection{ID: "http-1", Name: "Risk Engine"}, nil)
	s.adapter.EXPECT().GetHTTPConnection(mock.Anything, "http-1").
		Return(&httpconnection.HTTPConnection{ID: "http-1"}, nil)
	s.adapter.EXPECT().DeleteHTTPConnection(mock.Anything, "http-1").Return(nil)

	outcome := s.importSharedHTTPConnection(sharingSvc)

	s.Equal(statusFailed, outcome.Status)
}

// An owner that cannot be resolved fails the document before anything is written.
func (s *ImportHTTPConnectionTestSuite) TestAnUnresolvableOwnerWritesNothing() {
	sharingSvc := &fakeSharingService{}
	s.adapter.EXPECT().ResolveConnectionOU(mock.Anything, mock.Anything).
		Return(&httpconnection.ErrorInvalidOU)

	outcome := s.importSharedHTTPConnection(sharingSvc)

	s.Equal(statusFailed, outcome.Status)
	s.Equal(httpconnection.ErrorInvalidOU.Code, outcome.Code)
	s.Empty(sharingSvc.calls)
}

// Flows reference a connection by ID, so an imported one must keep the document's.
func (s *ImportHTTPConnectionTestSuite) TestCreateKeepsTheDocumentID() {
	s.adapter.EXPECT().GetHTTPConnection(mock.Anything, "http-1").Return(nil, &httpconnection.ErrorNotFound)
	var created httpconnection.HTTPConnection
	s.adapter.EXPECT().CreateHTTPConnection(mock.Anything, mock.Anything).
		Run(func(_ context.Context, connection httpconnection.HTTPConnection) { created = connection }).
		Return(&httpconnection.HTTPConnection{ID: "http-1", Name: "Risk Engine"}, nil)

	outcome := s.importHTTPConnection(httpImportURL, httpImportPasswordLine, false)

	s.Equal(statusSuccess, outcome.Status, outcome.Message)
	s.Equal(operationCreate, outcome.Operation)
	s.Equal("http-1", created.ID)
	s.NotContains(fmt.Sprint(created.AuthProperties), "doc-pw")
	s.Equal("doc-pw", s.storedPassword(created.AuthProperties))
}

// An upsert hands the writer the connection it read, so the retention rule is applied against it.
func (s *ImportHTTPConnectionTestSuite) TestAnUpsertUpdatesTheConnectionItRead() {
	stored := s.stored()
	s.adapter.EXPECT().GetHTTPConnection(mock.Anything, "http-1").Return(stored, nil)
	var updated httpconnection.HTTPConnection
	s.adapter.EXPECT().UpdateHTTPConnection(mock.Anything, stored, mock.Anything).
		Run(func(_ context.Context, _ *httpconnection.HTTPConnection, connection httpconnection.HTTPConnection) {
			updated = connection
		}).Return(stored, nil)

	outcome := s.importHTTPConnection("https://risk.example.com/v2", "", false)

	s.Equal(statusSuccess, outcome.Status, outcome.Message)
	s.Equal(operationUpdate, outcome.Operation)
	s.Equal("https://risk.example.com/v2", updated.URL)
	s.Empty(s.storedPassword(updated.AuthProperties), "the document's omission is the writer's to resolve")
}

func (s *ImportHTTPConnectionTestSuite) TestDryRunWritesNothing() {
	stored := s.stored()
	s.adapter.EXPECT().GetHTTPConnection(mock.Anything, "http-1").Return(stored, nil)
	s.adapter.EXPECT().ValidateHTTPConnectionUpdate(mock.Anything, stored, mock.Anything).Return(nil)

	outcome := s.importHTTPConnection(httpImportURL, httpImportPasswordLine, true)

	s.Equal(statusSuccess, outcome.Status, outcome.Message)
	s.Equal(operationUpdate, outcome.Operation)
}

func (s *ImportHTTPConnectionTestSuite) TestADryRunUpsertReportsTheUpdateRefusal() {
	stored := s.stored()
	s.adapter.EXPECT().GetHTTPConnection(mock.Anything, "http-1").Return(stored, nil)
	s.adapter.EXPECT().ValidateHTTPConnectionUpdate(mock.Anything, stored, mock.Anything).
		Return(&declarativeresource.ErrorDeclarativeResourceUpdateOperation)

	outcome := s.importHTTPConnection(httpImportURL, httpImportPasswordLine, true)

	s.Equal(statusFailed, outcome.Status)
	s.Equal(operationUpdate, outcome.Operation)
	s.Equal(declarativeresource.ErrorDeclarativeResourceUpdateOperation.Code, outcome.Code)
}

func (s *ImportHTTPConnectionTestSuite) TestADryRunCreateReportsTheValidationRefusal() {
	s.adapter.EXPECT().GetHTTPConnection(mock.Anything, "http-1").Return(nil, &httpconnection.ErrorNotFound)
	s.adapter.EXPECT().ValidateHTTPConnectionCreate(mock.Anything, mock.Anything).
		Return(&httpconnection.ErrorInvalidURL)

	outcome := s.importHTTPConnection("http://risk.example.com/evaluate", httpImportPasswordLine, true)

	s.Equal(statusFailed, outcome.Status)
	s.Equal(operationCreate, outcome.Operation)
	s.Equal(httpconnection.ErrorInvalidURL.Code, outcome.Code)
}

func (s *ImportHTTPConnectionTestSuite) TestFailsWithoutTheAdapter() {
	s.svc = s.newService(nil, nil, nil)

	outcome := s.importHTTPConnection(httpImportURL, httpImportPasswordLine, false)

	s.Equal(statusFailed, outcome.Status)
	s.Equal(ErrorInvalidImportRequest.Code, outcome.Code)
}

func (s *ImportHTTPConnectionTestSuite) TestReportsTheServiceRefusal() {
	s.adapter.EXPECT().GetHTTPConnection(mock.Anything, "http-1").Return(nil, &httpconnection.ErrorNotFound)
	s.adapter.EXPECT().CreateHTTPConnection(mock.Anything, mock.Anything).
		Return(nil, &httpconnection.ErrorInvalidURL)

	outcome := s.importHTTPConnection("http://risk.example.com/evaluate", httpImportPasswordLine, false)

	s.Equal(statusFailed, outcome.Status)
	s.Equal(httpconnection.ErrorInvalidURL.Code, outcome.Code)
}

func (s *ImportHTTPConnectionTestSuite) TestALookupFailureIsReportedWithoutWriting() {
	s.adapter.EXPECT().GetHTTPConnection(mock.Anything, "http-1").Return(nil, &tidcommon.InternalServerError)

	outcome := s.importHTTPConnection(httpImportURL, httpImportPasswordLine, false)

	s.Equal(statusFailed, outcome.Status)
	s.Equal(operationUpdate, outcome.Operation)
	s.Equal(tidcommon.InternalServerError.Code, outcome.Code)
}

// fakeProjectService records the projects it is asked to import.
type fakeProjectService struct {
	projects   map[string]projectDocument
	imported   []string
	upserts    []bool
	importErr  *tidcommon.ServiceError
	previewErr *tidcommon.ServiceError
	// required makes every project manage every type, as on a deployment that requires projects.
	required bool
}

func (f *fakeProjectService) ProjectExists(_ context.Context, id string) (bool, *tidcommon.ServiceError) {
	_, exists := f.projects[id]
	return exists, nil
}

// PreviewImportProject reports the types a project would manage: every type where projects are required,
// otherwise the declared ones, the stored ones for an update that declares none, or none for a new project.
func (f *fakeProjectService) PreviewImportProject(_ context.Context, id, _, _, _ string, managedTypes []string,
	_ bool) ([]string, bool, *tidcommon.ServiceError) {
	if f.previewErr != nil {
		return nil, false, f.previewErr
	}
	stored, exists := f.projects[id]
	switch {
	case f.required:
		types := []string{}
		for _, resourceType := range projectscope.ManagedTypes() {
			types = append(types, string(resourceType))
		}
		return types, !exists, nil
	case managedTypes != nil:
		return managedTypes, !exists, nil
	case exists:
		return stored.ManagedTypes, false, nil
	default:
		return []string{}, true, nil
	}
}

func (f *fakeProjectService) ImportProject(_ context.Context, id, handle, displayName,
	description string, managedTypes []string, upsert bool) (bool, *tidcommon.ServiceError) {
	if f.importErr != nil {
		return false, f.importErr
	}
	_, exists := f.projects[id]
	if f.projects == nil {
		f.projects = map[string]projectDocument{}
	}
	f.projects[id] = projectDocument{
		ID: id, Handle: handle, DisplayName: displayName, Description: description, ManagedTypes: managedTypes,
	}
	f.imported = append(f.imported, id)
	f.upserts = append(f.upserts, upsert)
	return !exists, nil
}

func newImportServiceWithProjects(ouSvc *fakeOUService, projectSvc *fakeProjectService) ImportServiceInterface {
	svc := newImportService(
		nil, nil, nil, nil, ouSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})
	svc.(*importService).projectService = projectSvc
	return svc
}

// A declared project brings the resource types it manages.
func TestImportResources_ProjectBringsItsManagedTypes(t *testing.T) {
	projectSvc := &fakeProjectService{}
	content := "resource_type: project\nid: project-1\nhandle: default\ndisplayName: Default\n" +
		"managedTypes:\n  - app\n  - flow\n"

	resp, err := newImportServiceWithProjects(nil, projectSvc).ImportResources(context.Background(),
		&ImportRequest{Content: content})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, []string{"app", "flow"}, projectSvc.projects["project-1"].ManagedTypes)
}

func TestImportResources_RootOrganizationUnitIsImportedWithoutAProject(t *testing.T) {
	ouSvc := &fakeOUService{existing: map[string]ou.OrganizationUnit{}}
	projectSvc := &fakeProjectService{}
	upsert := true
	content := strings.Join([]string{
		"resource_type: organization_unit",
		"id: root-ou",
		"handle: shop",
		"name: Shop",
		"",
	}, "\n")

	resp, err := newImportServiceWithProjects(ouSvc, projectSvc).ImportResources(context.Background(),
		&ImportRequest{Content: content, Options: &ImportOptions{Upsert: &upsert}})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	require.Len(t, ouSvc.created, 1)
	assert.Equal(t, "root-ou", ouSvc.created[0].ID)
	assert.Empty(t, projectSvc.imported, "only a declared project is imported")
}

const importedProjectDocuments = `resource_type: project
id: 019a3000-0000-7000-8000-0000000000p1
handle: shop
displayName: Shop
description: Online shop
---
resource_type: organization_unit
id: root-ou
handle: shop
name: Shop
projectId: 019a3000-0000-7000-8000-0000000000p1
themeId: theme-1
`

func TestImportResources_ProjectIsSkippedWhereProjectsAreNotServed(t *testing.T) {
	ouSvc := &fakeOUService{existing: map[string]ou.OrganizationUnit{}}
	svc := newImportService(
		nil, nil, nil, nil, ouSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: importedProjectDocuments})

	require.Nil(t, err)
	require.Len(t, resp.Results, 2)
	assert.Equal(t, 0, resp.Summary.Failed)
	assert.Equal(t, resourceTypeProject, resp.Results[0].ResourceType)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationSkip, resp.Results[0].Operation)
	assert.Contains(t, resp.Results[0].Message, "Control Plane")
	assert.Equal(t, resourceTypeOrganizationUnit, resp.Results[1].ResourceType)
	assert.Equal(t, statusSuccess, resp.Results[1].Status)
	require.Len(t, ouSvc.created, 1, "the root organization unit is still imported")
	assert.Equal(t, "root-ou", ouSvc.created[0].ID)
	assert.Equal(t, "019a3000-0000-7000-8000-0000000000p1", ouSvc.created[0].ProjectID,
		"the organization unit keeps its project")
}

// A project is imported before the organization units, so an organization unit in the project finds it.
func TestImportResources_ProjectIsImportedBeforeTheOrganizationUnits(t *testing.T) {
	ouSvc := &fakeOUService{existing: map[string]ou.OrganizationUnit{}}
	projectSvc := &fakeProjectService{}

	resp, err := newImportServiceWithProjects(ouSvc, projectSvc).ImportResources(context.Background(),
		&ImportRequest{Content: importedProjectDocuments})

	require.Nil(t, err)
	require.Len(t, resp.Results, 2)
	assert.Equal(t, 0, resp.Summary.Failed)
	assert.Equal(t, resourceTypeProject, resp.Results[0].ResourceType)
	assert.Equal(t, operationCreate, resp.Results[0].Operation)
	assert.Equal(t, "019a3000-0000-7000-8000-0000000000p1", resp.Results[0].ResourceID)
	assert.Equal(t, resourceTypeOrganizationUnit, resp.Results[1].ResourceType)
	require.Len(t, ouSvc.created, 1)
	assert.Equal(t, projectDocument{
		ID: "019a3000-0000-7000-8000-0000000000p1", Handle: "shop", DisplayName: "Shop",
		Description: "Online shop",
	}, projectSvc.projects["019a3000-0000-7000-8000-0000000000p1"])
	assert.Equal(t, []bool{true}, projectSvc.upserts)
}

func TestImportResources_ExistingProjectIsUpdated(t *testing.T) {
	ouSvc := &fakeOUService{existing: map[string]ou.OrganizationUnit{}}
	projectSvc := &fakeProjectService{projects: map[string]projectDocument{
		"019a3000-0000-7000-8000-0000000000p1": {ID: "019a3000-0000-7000-8000-0000000000p1"},
	}}

	resp, err := newImportServiceWithProjects(ouSvc, projectSvc).ImportResources(context.Background(),
		&ImportRequest{Content: importedProjectDocuments})

	require.Nil(t, err)
	require.Len(t, resp.Results, 2)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
}

func TestImportResources_ProjectDryRun(t *testing.T) {
	ouSvc := &fakeOUService{existing: map[string]ou.OrganizationUnit{}}
	projectSvc := &fakeProjectService{projects: map[string]projectDocument{
		"019a3000-0000-7000-8000-0000000000p1": {ID: "019a3000-0000-7000-8000-0000000000p1"},
	}}
	content := "resource_type: project\nid: 019a3000-0000-7000-8000-0000000000p1\n" +
		"handle: shop\ndisplayName: Shop\n---\nresource_type: project\nid: 019a3000-0000-7000-8000-0000000000p2\n" +
		"handle: other\ndisplayName: Other\n"

	resp, err := newImportServiceWithProjects(ouSvc, projectSvc).ImportResources(context.Background(),
		&ImportRequest{Content: content, DryRun: true})

	require.Nil(t, err)
	require.Len(t, resp.Results, 2)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	assert.Equal(t, operationCreate, resp.Results[1].Operation)
	assert.Empty(t, projectSvc.imported, "a dry run imports nothing")
}

func TestImportResources_ProjectFailureIsReported(t *testing.T) {
	ouSvc := &fakeOUService{existing: map[string]ou.OrganizationUnit{}}
	projectSvc := &fakeProjectService{importErr: &tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType, Code: "PRJ-1012",
		ErrorDescription: tidcommon.I18nMessage{DefaultValue: "handle in use"},
	}}
	content := "resource_type: project\nid: 019a3000-0000-7000-8000-0000000000p1\n" +
		"handle: shop\ndisplayName: Shop\n"

	resp, err := newImportServiceWithProjects(ouSvc, projectSvc).ImportResources(context.Background(),
		&ImportRequest{Content: content})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, "PRJ-1012", resp.Results[0].Code)
}

type ImportRoleSharingTestSuite struct {
	suite.Suite
	roleSvc           *fakeRoleService
	roleAssignmentSvc *fakeRoleAssignmentService
	sharingSvc        *fakeSharingService
	svc               ImportServiceInterface
}

func TestImportRoleSharingTestSuite(t *testing.T) {
	suite.Run(t, new(ImportRoleSharingTestSuite))
}

func (s *ImportRoleSharingTestSuite) SetupTest() {
	s.roleSvc = &fakeRoleService{}
	s.roleAssignmentSvc = &fakeRoleAssignmentService{}
	s.sharingSvc = &fakeSharingService{}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, s.roleSvc, s.roleAssignmentSvc,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, discardingBus{})
	svc.(*importService).sharingService = s.sharingSvc
	s.svc = svc
}

// roleDocWithPolicies is one role document carrying a sharing policy and its assignments.
func roleDocWithPolicies(id string) string {
	return strings.Join([]string{
		"resource_type: role",
		"id: " + id,
		"name: Support Agent",
		"ouId: ou-owner",
		"permissions: []",
		"sharingPolicies:",
		"  - id: " + id + "-policy-owner",
		"    childUnits:",
		"      mode: all",
		"assignments:",
		"  - type: group",
		"    id: group1",
		"  - type: user",
		"    id: user1",
		"    ouId: ou-child",
		"",
	}, "\n")
}

// connectionDocWithPolicies is an identity provider connection document in ou-1 that carries one sharing
// policy.
func connectionDocWithPolicies(id string) string {
	return strings.Join([]string{
		"resource_type: connection",
		"id: " + id,
		"name: idp-one",
		"type: google",
		"clientId: abc",
		"ouId: ou-1",
		"sharingPolicies:",
		"  - childUnits:",
		"      mode: all",
		"",
	}, "\n")
}

// The importer replays the policies a role document carries once the role exists, against the
// organization unit that owns it.
func (s *ImportRoleSharingTestSuite) TestPoliciesAreReplayedOnCreate() {
	resp, err := s.svc.ImportResources(context.Background(), &ImportRequest{Content: roleDocWithPolicies("role-new")})

	s.Require().Nil(err)
	s.Require().Len(resp.Results, 1)
	s.Equal(statusSuccess, resp.Results[0].Status)
	s.Require().Len(s.roleSvc.created, 1)
	s.Empty(s.roleSvc.created[0].Assignments, "assignments wait for the policies that let the role reach them")
	s.Equal([]role.RoleAssignment{
		{ID: "group1", Type: role.AssigneeTypeGroup},
		{ID: "user1", Type: role.AssigneeTypeUser, OUID: "ou-child"},
	}, s.roleAssignmentSvc.assignments, "each assignment keeps the organization unit it names")

	s.Require().Len(s.sharingSvc.calls, 1)
	call := s.sharingSvc.calls[0]
	s.Equal(role.RoleSharingType, call.resourceType)
	s.Equal("role-1", call.resourceID)
	s.Equal("ou-owner", call.owningOUID)
	s.Require().Len(call.policies, 1)
	s.Require().NotNil(call.policies[0].ChildUnits)
	s.Empty(s.roleSvc.deleted)
}

// A refused policy has to undo the create: the caller is told the document failed and gets no id
// back, so a role left behind would hold the name a retry needs.
func (s *ImportRoleSharingTestSuite) TestRefusedPoliciesUndoTheCreate() {
	s.sharingSvc.failure = &sharing.PolicyReplayError{
		Index: 0, InitiatingOUID: "ou-owner", Err: &sharing.ErrorInvalidRequestFormat}

	resp, _ := s.svc.ImportResources(context.Background(), &ImportRequest{Content: roleDocWithPolicies("role-new")})

	s.Require().Len(resp.Results, 1)
	s.Equal(statusFailed, resp.Results[0].Status)
	s.Contains(resp.Results[0].Message, "sharing policy 1 (organization unit ou-owner)")
	s.Equal([]string{"role-1"}, s.roleSvc.deleted)
}

// A role whose sharing policies were refused is reported failed even when it cannot be removed.
func (s *ImportRoleSharingTestSuite) TestRefusedPoliciesFailTheRoleEvenWhenItCannotBeRemoved() {
	s.roleSvc.deleteErr = &tidcommon.InternalServerError
	s.sharingSvc.failure = &sharing.PolicyReplayError{
		Index: 0, InitiatingOUID: "ou-owner", Err: &sharing.ErrorInvalidRequestFormat}

	resp, _ := s.svc.ImportResources(context.Background(), &ImportRequest{Content: roleDocWithPolicies("role-new")})

	s.Require().Len(resp.Results, 1)
	s.Equal(statusFailed, resp.Results[0].Status)
	s.Equal([]string{"role-1"}, s.roleSvc.deleted)
}

// A refused assignment fails the role but keeps it: a flow imported before the assignments may already assign it.
func (s *ImportRoleSharingTestSuite) TestRefusedAssignmentsFailTheRoleAndKeepIt() {
	s.roleAssignmentSvc.assignmentErr = &tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType, Code: "ROL-1026",
		Error: tidcommon.I18nMessage{DefaultValue: "Role not shared with the organization unit"},
	}

	resp, _ := s.svc.ImportResources(context.Background(), &ImportRequest{Content: roleDocWithPolicies("role-new")})

	s.Require().Len(resp.Results, 1)
	s.Equal(statusFailed, resp.Results[0].Status)
	s.Equal("ROL-1026", resp.Results[0].Code)
	s.Empty(s.roleSvc.deleted, "a flow imported meanwhile may assign the role, so it is kept")
}

// An update replays the document's policies against the role as stored, and adds its assignments as
// before.
func (s *ImportRoleSharingTestSuite) TestUpsertReplaysPolicies() {
	upsert := true
	resp, err := s.svc.ImportResources(context.Background(), &ImportRequest{
		Content: roleDocWithPolicies("role-1"),
		Options: &ImportOptions{Upsert: &upsert},
	})

	s.Require().Nil(err)
	s.Require().Len(resp.Results, 1)
	s.Equal(statusSuccess, resp.Results[0].Status)
	s.Equal(operationUpdate, resp.Results[0].Operation)
	s.Require().Len(s.sharingSvc.calls, 1)
	s.Equal("role-1", s.sharingSvc.calls[0].resourceID)
	s.Len(s.roleAssignmentSvc.assignments, 2)
	s.Empty(s.roleSvc.deleted, "an update is not undone")
}

// A document carrying no policies asks the sharing adapter nothing.
func (s *ImportRoleSharingTestSuite) TestDocumentWithoutPoliciesAsksTheAdapterNothing() {
	content := strings.Join([]string{
		"resource_type: role", "id: role-plain", "name: Plain", "ouId: ou-owner", "permissions: []", "",
	}, "\n")

	resp, err := s.svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	s.Require().Nil(err)
	s.Equal(statusSuccess, resp.Results[0].Status)
	s.Empty(s.sharingSvc.calls)
}

func (s *ImportRoleSharingTestSuite) TestDryRunFailsARoleWithoutAName() {
	content := strings.Join([]string{
		"resource_type: role", "id: role-unnamed", "ouId: ou-owner", "permissions: []", "",
	}, "\n")

	resp, err := s.svc.ImportResources(context.Background(), &ImportRequest{Content: content, DryRun: true})

	s.Require().Nil(err)
	s.Require().Len(resp.Results, 1)
	s.Equal(statusFailed, resp.Results[0].Status)
	s.Equal(role.ErrorInvalidRequestFormat.Code, resp.Results[0].Code)
	s.Empty(s.roleSvc.created)
}

// A misspelled policy field fails the document rather than being dropped, which would share the
// role with the organization unit the document meant to exclude.
func (s *ImportRoleSharingTestSuite) TestMisspelledPolicyFieldFailsTheDocument() {
	content := strings.Join([]string{
		"resource_type: role", "id: role-typo", "name: Typo", "ouId: ou-owner", "permissions: []",
		"sharingPolicies:", "  - childUnits:", "      mode: all", "      excludeOuIds: [ou-trial]", "",
	}, "\n")

	resp, err := s.svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	s.Require().Nil(err)
	s.Require().Len(resp.Results, 1)
	s.Equal(statusFailed, resp.Results[0].Status)
	s.Contains(resp.Results[0].Message, `unknown sharing policy field "excludeOuIds"`)
	s.Empty(s.roleSvc.created, "nothing is written for a document that does not decode")
	s.Empty(s.sharingSvc.calls)
}

func newTestConnectionImportWithSharing(sharingSvc *fakeSharingService) ImportServiceInterface {
	idpSvc := &fakeIDPService{byID: map[string]*providers.IDPDTO{}, byName: map[string]*providers.IDPDTO{}}
	svc := newImportService(
		nil, idpSvc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		discardingBus{})
	if sharingSvc != nil {
		svc.(*importService).sharingService = sharingSvc
	}
	return svc
}

// A connection's sharing is replayed by the importer once the connection exists, against the unit it lives in.
func TestImportConnectionAppliesSharingPolicies(t *testing.T) {
	sharingSvc := &fakeSharingService{}
	svc := newTestConnectionImportWithSharing(sharingSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: connectionDocWithPolicies("idp-1"), Options: &ImportOptions{Upsert: boolPtr(false)}})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, sharingSvc.calls, 1)
	assert.Equal(t, connection.ConnectionSharingType, sharingSvc.calls[0].resourceType)
	assert.Equal(t, "idp-1", sharingSvc.calls[0].resourceID)
	assert.Equal(t, "ou-1", sharingSvc.calls[0].owningOUID)
	assert.Len(t, sharingSvc.calls[0].policies, 1)
}

// A refused policy fails the document rather than importing a connection that is not shared as declared.
func TestImportConnectionFailsWhenPoliciesAreRefused(t *testing.T) {
	sharingSvc := &fakeSharingService{failure: &sharing.PolicyReplayError{
		Index: 0, InitiatingOUID: "ou-1", Err: &sharing.ErrorPolicyExists}}
	svc := newTestConnectionImportWithSharing(sharingSvc)

	resp, _ := svc.ImportResources(context.Background(), &ImportRequest{
		Content: connectionDocWithPolicies("idp-2"), Options: &ImportOptions{Upsert: boolPtr(false)}})

	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Contains(t, resp.Results[0].Message, "sharing policy 1")
}

func TestImportConnectionRefusesPoliciesWithoutASharingAdapter(t *testing.T) {
	svc := newTestConnectionImportWithSharing(nil)

	resp, _ := svc.ImportResources(context.Background(), &ImportRequest{
		Content: connectionDocWithPolicies("idp-3"), Options: &ImportOptions{Upsert: boolPtr(false)}})

	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Contains(t, resp.Results[0].Message, "sharing")
}

// A dry run writes nothing, so it replays nothing.
func TestImportConnectionDryRunReplaysNoPolicies(t *testing.T) {
	sharingSvc := &fakeSharingService{}
	svc := newTestConnectionImportWithSharing(sharingSvc)

	resp, _ := svc.ImportResources(context.Background(), &ImportRequest{
		Content: connectionDocWithPolicies("idp-4"), DryRun: true})

	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Empty(t, sharingSvc.calls)
}

func flowDocWithPolicies() string {
	const id = "flow-1"
	return strings.Join([]string{
		"resource_type: flow",
		"id: " + id,
		"handle: shared-flow",
		"name: Shared Flow",
		"flowType: AUTHENTICATION",
		"ouId: ou-1",
		"nodes: []",
		"sharingPolicies:",
		"  - childUnits:",
		"      mode: all",
		"",
	}, "\n")
}

func newTestFlowImportWithSharing(flowSvc *fakeFlowService, sharingSvc *fakeSharingService) ImportServiceInterface {
	svc := newFlowImportService(flowSvc)
	svc.(*importService).sharingService = sharingSvc
	return svc
}

func newFakeFlowService() *fakeFlowService {
	return &fakeFlowService{
		byID:  map[string]*providers.CompleteFlowDefinition{},
		byKey: map[string]*providers.CompleteFlowDefinition{},
	}
}

// A flow's sharing is replayed by the importer once the flow exists, against the unit that owns it.
func TestImportFlowAppliesSharingPolicies(t *testing.T) {
	flowSvc := newFakeFlowService()
	sharingSvc := &fakeSharingService{}
	svc := newTestFlowImportWithSharing(flowSvc, sharingSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: flowDocWithPolicies()})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, sharingSvc.calls, 1)
	assert.Equal(t, flowmgt.FlowSharingType, sharingSvc.calls[0].resourceType)
	assert.Equal(t, "flow-1", sharingSvc.calls[0].resourceID)
	assert.Equal(t, "ou-1", sharingSvc.calls[0].owningOUID)
	assert.Len(t, sharingSvc.calls[0].policies, 1)
	assert.Empty(t, flowSvc.deleted)
}

func flowDocWithValues() string {
	return flowDocWithPolicies() + strings.Join([]string{
		"variableValues:",
		"  - ouId: ou-child",
		"    values:",
		"      supportEmail: help@child.example",
		"      otpValiditySeconds: 300",
		"  - ouId: ou-other",
		"    values:",
		"      supportEmail: help@other.example",
		"",
	}, "\n")
}

// The values the units saved go in after the flow and its policies, one set per unit, as the units would set them.
func TestImportFlowAppliesTheValuesUnitsSaved(t *testing.T) {
	flowSvc := newFakeFlowService()
	sharingSvc := &fakeSharingService{}
	svc := newTestFlowImportWithSharing(flowSvc, sharingSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: flowDocWithValues()})

	require.Nil(t, err)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	require.Len(t, sharingSvc.calls, 1, "the policies are in before the values")
	require.Len(t, flowSvc.valuesSet, 2)
	assert.Equal(t, "ou-child", flowSvc.valuesSet[0].OUID)
	assert.EqualValues(t, 300, flowSvc.valuesSet[0].Values["otpValiditySeconds"])
	assert.Equal(t, "help@other.example", flowSvc.valuesSet[1].Values["supportEmail"])
	assert.Empty(t, flowSvc.deleted)
}

// A value the flow refuses fails the document, and a flow the import created is removed again.
func TestImportFlowWhoseValuesAreRefusedIsUndone(t *testing.T) {
	flowSvc := newFakeFlowService()
	flowSvc.valuesErr = &flowmgt.ErrorInvalidSharingPolicy
	svc := newTestFlowImportWithSharing(flowSvc, &fakeSharingService{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: flowDocWithValues()})

	require.Nil(t, err)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, []string{"flow-1"}, flowSvc.deleted)
}

// A document with no values sets none, and a dry run sets none either.
func TestImportFlowWithoutValuesOrOnADryRunSetsNone(t *testing.T) {
	flowSvc := newFakeFlowService()
	svc := newTestFlowImportWithSharing(flowSvc, &fakeSharingService{})

	_, err := svc.ImportResources(context.Background(), &ImportRequest{Content: flowDocWithPolicies()})
	require.Nil(t, err)
	_, err = svc.ImportResources(context.Background(), &ImportRequest{Content: flowDocWithValues(), DryRun: true})
	require.Nil(t, err)

	assert.Empty(t, flowSvc.valuesSet)
}

// An update puts the values in too, and a refusal leaves the flow as it was written, with nothing removed.
func TestImportFlowUpdateAppliesTheValuesAndKeepsTheFlowWhenTheyAreRefused(t *testing.T) {
	flowSvc := newFakeFlowService()
	existing := &providers.CompleteFlowDefinition{ID: "flow-1", Handle: "shared-flow", OUID: "ou-1"}
	flowSvc.byID["flow-1"] = existing
	svc := newTestFlowImportWithSharing(flowSvc, &fakeSharingService{})
	options := &ImportOptions{Upsert: boolPtr(true)}

	resp, err := svc.ImportResources(context.Background(),
		&ImportRequest{Content: flowDocWithValues(), Options: options})
	require.Nil(t, err)
	require.Equal(t, operationUpdate, resp.Results[0].Operation)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Len(t, flowSvc.valuesSet, 2)

	flowSvc.valuesErr = &flowmgt.ErrorInvalidSharingPolicy
	resp, err = svc.ImportResources(context.Background(),
		&ImportRequest{Content: flowDocWithValues(), Options: options})
	require.Nil(t, err)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Empty(t, flowSvc.deleted, "the flow existed before, so it is not removed")
}

// A dry run writes nothing, so it replays nothing.
func TestImportFlowDryRunDoesNotApplySharing(t *testing.T) {
	sharingSvc := &fakeSharingService{}
	svc := newTestFlowImportWithSharing(newFakeFlowService(), sharingSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: flowDocWithPolicies(), DryRun: true})

	require.Nil(t, err)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Empty(t, sharingSvc.calls)
}

// Terms that do not fit the variables of the flow fail the document, and a flow the import created is removed again.
func TestImportFlowWithInvalidPolicyTermsIsUndone(t *testing.T) {
	flowSvc := newFakeFlowService()
	flowSvc.sharingErr = &flowmgt.ErrorInvalidSharingPolicy
	sharingSvc := &fakeSharingService{}
	svc := newTestFlowImportWithSharing(flowSvc, sharingSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: flowDocWithPolicies()})

	require.Nil(t, err)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Empty(t, sharingSvc.calls, "terms are checked before anything is recorded")
	assert.Equal(t, []string{"flow-1"}, flowSvc.deleted)
}

// A refusal by the sharing framework fails the document and removes the flow the import created.
func TestImportFlowWhoseSharingIsRefusedIsUndone(t *testing.T) {
	flowSvc := newFakeFlowService()
	sharingSvc := &fakeSharingService{failure: &sharing.PolicyReplayError{
		Index: 0, InitiatingOUID: "ou-1", Err: &sharing.ErrorInvalidRequestFormat}}
	svc := newTestFlowImportWithSharing(flowSvc, sharingSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: flowDocWithPolicies()})

	require.Nil(t, err)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, []string{"flow-1"}, flowSvc.deleted)
}

// A document whose sharing policies cannot be read fails before anything is written.
func TestImportFlowWhoseSharingCannotBeReadWritesNothing(t *testing.T) {
	flowSvc := newFakeFlowService()
	sharingSvc := &fakeSharingService{}
	svc := newTestFlowImportWithSharing(flowSvc, sharingSvc)
	content := strings.Replace(flowDocWithPolicies(), "sharingPolicies:\n  - childUnits:\n      mode: all\n",
		"sharingPolicies: not-a-list\n", 1)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, err)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, "flow-1", resp.Results[0].ResourceID)
	assert.Empty(t, flowSvc.created)
	assert.Empty(t, flowSvc.deleted)
	assert.Empty(t, sharingSvc.calls)
}

// A flow that cannot be read back after the create fails the document and is removed.
func TestImportFlowThatCannotBeReadBackIsUndone(t *testing.T) {
	flowSvc := newFakeFlowService()
	flowSvc.getErr = &tidcommon.InternalServerError
	sharingSvc := &fakeSharingService{}
	svc := newTestFlowImportWithSharing(flowSvc, sharingSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: flowDocWithPolicies()})

	require.Nil(t, err)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, []string{"flow-1"}, flowSvc.deleted)
	assert.Empty(t, sharingSvc.calls)
}

func existingFlowService() *fakeFlowService {
	flowSvc := newFakeFlowService()
	existing := &providers.CompleteFlowDefinition{
		ID: "flow-1", Handle: "shared-flow", Name: "Shared Flow", FlowType: providers.FlowTypeAuthentication,
		OUID: "ou-1",
	}
	flowSvc.byID["flow-1"] = existing
	flowSvc.byKey[string(providers.FlowTypeAuthentication)+":shared-flow"] = existing
	return flowSvc
}

// An update takes the sharing policies of the document in the same call as the flow, so the importer has none left
// to apply.
func TestImportFlowUpdateCarriesItsSharingPolicies(t *testing.T) {
	flowSvc := existingFlowService()
	sharingSvc := &fakeSharingService{}
	svc := newTestFlowImportWithSharing(flowSvc, sharingSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: flowDocWithPolicies()})

	require.Nil(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	require.Len(t, flowSvc.withSharing, 1)
	assert.Len(t, flowSvc.withSharing[0], 1)
	assert.Empty(t, sharingSvc.calls, "the policies went in with the flow")
	assert.Empty(t, flowSvc.deleted)
}

// A document without policies updates the flow as before.
func TestImportFlowUpdateWithoutPoliciesIsAPlainUpdate(t *testing.T) {
	flowSvc := existingFlowService()
	svc := newTestFlowImportWithSharing(flowSvc, &fakeSharingService{})
	content := strings.Replace(
		flowDocWithPolicies(), "sharingPolicies:\n  - childUnits:\n      mode: all\n", "", 1)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, err)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	assert.Len(t, flowSvc.updated, 1)
	assert.Empty(t, flowSvc.withSharing)
}

// A refusal of the update or of its policies fails the document, and the flow is not deleted: it existed before.
func TestImportFlowUpdateRefusedWithItsPoliciesFailsTheDocument(t *testing.T) {
	flowSvc := existingFlowService()
	flowSvc.updateSharingErr = &flowmgt.ErrorFlowConflictsWithSharingPolicy
	svc := newTestFlowImportWithSharing(flowSvc, &fakeSharingService{})

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: flowDocWithPolicies()})

	require.Nil(t, err)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, flowmgt.ErrorFlowConflictsWithSharingPolicy.Code, resp.Results[0].Code)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	assert.Empty(t, flowSvc.deleted)
}

const agentWithPasswordYAML = agentYAML + "credentials:\n  password: s3cret\n"

func newAgentImport(agentSvc agentAdapter) ImportServiceInterface {
	return newImportService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, agentSvc, nil, nil, nil, nil, nil,
		discardingBus{})
}

// A new agent's credentials are set once the agent exists, through the agent service.
func TestImportAgent_CreateSetsTheCredentials(t *testing.T) {
	agentSvc := &fakeAgentService{existing: map[string]*agentmodel.AgentGetResponse{}}

	resp, svcErr := newAgentImport(agentSvc).ImportResources(context.Background(), &ImportRequest{
		Content: agentWithPasswordYAML,
		Options: &ImportOptions{Upsert: boolPtr(true)},
	})

	require.Nil(t, svcErr)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status, resp.Results[0].Message)
	require.Len(t, agentSvc.created, 1)
	assert.NotContains(t, string(agentSvc.created[0].Attributes), "s3cret",
		"a credential is never written as an attribute")
	assert.JSONEq(t, `{"password":"s3cret"}`, string(agentSvc.credentials["Test Agent-id"]))
}

// A personal agent's credentials are its owner's to set, so an import that creates one with a credential is refused
// before the agent is created.
func TestImportAgent_CreateRefusesAPersonalAgentsCredentials(t *testing.T) {
	agentSvc := &fakeAgentService{existing: map[string]*agentmodel.AgentGetResponse{}}
	content := agentWithPasswordYAML + "owner:\n  id: user-1\nkind: " +
		string(providers.AgentKindPersonalAssistant) + "\n"

	resp, svcErr := newAgentImport(agentSvc).ImportResources(context.Background(), &ImportRequest{
		Content: content,
		Options: &ImportOptions{Upsert: boolPtr(true)},
	})

	require.Nil(t, svcErr)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, agent.ErrorPersonalAgentCredentialsNotUpdatable.Code, resp.Results[0].Code)
	assert.Empty(t, agentSvc.created, "the agent was created before its credentials were refused")
	assert.Empty(t, agentSvc.credentials)
}

// A personal agent's password can also arrive as an attribute its type declares as a credential. That is refused
// before the agent is created too.
func TestImportAgent_CreateRefusesAPersonalAgentsCredentialAttribute(t *testing.T) {
	agentSvc := &fakeAgentService{existing: map[string]*agentmodel.AgentGetResponse{}}
	typeSvc := &fakeEntityTypeService{byHandle: map[string]*entitytype.EntityType{
		"default": {Handle: "default", Schema: json.RawMessage(
			`{"name":{"type":"string"},"password":{"type":"string","credential":true}}`)},
	}}
	svc := newImportService(
		nil, nil, nil, nil, nil, typeSvc, nil, nil, nil, nil, nil, nil, nil, nil, agentSvc, nil, nil, nil, nil, nil,
		discardingBus{})
	content := "resource_type: agent\nid: agent-1\ntype: default\nouId: root\n" +
		"attributes:\n  name: Test Agent\n  password: s3cret\nowner:\n  id: user-1\nkind: " +
		string(providers.AgentKindPersonalAssistant) + "\n"

	resp, svcErr := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

	require.Nil(t, svcErr)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, agent.ErrorPersonalAgentCredentialsNotUpdatable.Code, resp.Results[0].Code)
	assert.Empty(t, agentSvc.created, "the agent was created with its password")
}

// When reading the agent type fails, the importer cannot tell whether a personal agent's attributes hold a
// credential, so it refuses the document instead of creating the agent.
func TestImportAgent_CreateRefusesAPersonalAgentWhenItsTypeCannotBeRead(t *testing.T) {
	cases := map[string]*fakeEntityTypeService{
		"schema unusable": {byHandle: map[string]*entitytype.EntityType{
			"default": {Handle: "default", Schema: json.RawMessage(`[`)}}},
		"lookup fails":    {handleErr: &tidcommon.InternalServerError},
		"no type service": nil,
	}
	for name, typeSvc := range cases {
		t.Run(name, func(t *testing.T) {
			agentSvc := &fakeAgentService{existing: map[string]*agentmodel.AgentGetResponse{}}
			var types entityTypeAdapter
			if typeSvc != nil {
				types = typeSvc
			}
			svc := newImportService(
				nil, nil, nil, nil, nil, types, nil, nil, nil, nil, nil, nil, nil, nil, agentSvc,
				nil, nil, nil, nil, nil, discardingBus{})
			content := agentYAML + "owner:\n  id: user-1\nkind: " +
				string(providers.AgentKindPersonalAssistant) + "\n"

			resp, svcErr := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

			require.Nil(t, svcErr)
			require.Len(t, resp.Results, 1)
			assert.Equal(t, statusFailed, resp.Results[0].Status)
			assert.Equal(t, tidcommon.InternalServerError.Code, resp.Results[0].Code)
			assert.Empty(t, agentSvc.created, "the agent was created though its credentials could not be checked")
		})
	}
}

// A type that does not exist, or is not named, declares no credential, so the check lets the document through and
// the create refuses it with its own error rather than the check's internal one.
func TestImportAgent_CreateLeavesAMissingTypeToTheCreate(t *testing.T) {
	cases := map[string]struct {
		content   string
		createErr *tidcommon.ServiceError
	}{
		"type does not exist": {
			content:   agentYAML,
			createErr: &agent.ErrorAgentTypeNotFound,
		},
		"type not named": {
			content:   strings.Replace(agentYAML, "type: default\n", "", 1),
			createErr: &agent.ErrorInvalidAgentType,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			agentSvc := &fakeAgentService{
				existing:  map[string]*agentmodel.AgentGetResponse{},
				createErr: tc.createErr,
			}
			typeSvc := &fakeEntityTypeService{byHandle: map[string]*entitytype.EntityType{}}
			svc := newImportService(
				nil, nil, nil, nil, nil, typeSvc, nil, nil, nil, nil, nil, nil, nil, nil, agentSvc,
				nil, nil, nil, nil, nil, discardingBus{})
			content := tc.content + "owner:\n  id: user-1\nkind: " +
				string(providers.AgentKindPersonalAssistant) + "\n"

			resp, svcErr := svc.ImportResources(context.Background(), &ImportRequest{Content: content})

			require.Nil(t, svcErr)
			require.Len(t, resp.Results, 1)
			assert.Equal(t, statusFailed, resp.Results[0].Status)
			assert.Equal(t, tc.createErr.Code, resp.Results[0].Code)
		})
	}
}

// A dry run refuses a personal agent's credentials the way the import does, rather than reporting a success the
// import would not give.
func TestImportAgent_DryRunRefusesAPersonalAgentsCredentials(t *testing.T) {
	personal := "owner:\n  id: user-1\nkind: " + string(providers.AgentKindPersonalAssistant) + "\n"
	declaring := &fakeEntityTypeService{byHandle: map[string]*entitytype.EntityType{
		"default": {Handle: "default", Schema: json.RawMessage(
			`{"name":{"type":"string"},"password":{"type":"string","credential":true}}`)},
	}}
	cases := map[string]struct {
		content   string
		existing  map[string]*agentmodel.AgentGetResponse
		operation string
	}{
		"create with credentials": {
			content:   agentWithPasswordYAML + personal,
			existing:  map[string]*agentmodel.AgentGetResponse{},
			operation: operationCreate,
		},
		"create with a credential attribute": {
			content: strings.Replace(agentYAML, "name: Test Agent\n", "name: Test Agent\n  password: s3cret\n", 1) +
				personal,
			existing:  map[string]*agentmodel.AgentGetResponse{},
			operation: operationCreate,
		},
		"update with credentials": {
			content: agentWithPasswordYAML,
			existing: map[string]*agentmodel.AgentGetResponse{
				"agent-1": {ID: "agent-1", Kind: providers.AgentKindPersonalAssistant}},
			operation: operationUpdate,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			agentSvc := &fakeAgentService{existing: tc.existing}
			svc := newImportService(
				nil, nil, nil, nil, nil, declaring, nil, nil, nil, nil, nil, nil, nil, nil, agentSvc,
				nil, nil, nil, nil, nil, discardingBus{})

			resp, svcErr := svc.ImportResources(context.Background(), &ImportRequest{
				Content: tc.content,
				DryRun:  true,
				Options: &ImportOptions{Upsert: boolPtr(true)},
			})

			require.Nil(t, svcErr)
			require.Len(t, resp.Results, 1)
			assert.Equal(t, statusFailed, resp.Results[0].Status)
			assert.Equal(t, agent.ErrorPersonalAgentCredentialsNotUpdatable.Code, resp.Results[0].Code)
			assert.Equal(t, tc.operation, resp.Results[0].Operation)
			assert.Empty(t, agentSvc.created)
			assert.Empty(t, agentSvc.updated)
		})
	}
}

// A dry run of a personal agent that carries no credential still succeeds, for a new agent and an existing one.
func TestImportAgent_DryRunAcceptsAPersonalAgentWithoutCredentials(t *testing.T) {
	personal := "owner:\n  id: user-1\nkind: " + string(providers.AgentKindPersonalAssistant) + "\n"
	typeSvc := &fakeEntityTypeService{byHandle: map[string]*entitytype.EntityType{
		"default": {Handle: "default", Schema: json.RawMessage(`{"name":{"type":"string"}}`)},
	}}
	cases := map[string]struct {
		existing  map[string]*agentmodel.AgentGetResponse
		operation string
	}{
		"create": {existing: map[string]*agentmodel.AgentGetResponse{}, operation: operationCreate},
		"update": {
			existing: map[string]*agentmodel.AgentGetResponse{
				"agent-1": {ID: "agent-1", Kind: providers.AgentKindPersonalAssistant}},
			operation: operationUpdate,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			agentSvc := &fakeAgentService{existing: tc.existing}
			svc := newImportService(
				nil, nil, nil, nil, nil, typeSvc, nil, nil, nil, nil, nil, nil, nil, nil, agentSvc,
				nil, nil, nil, nil, nil, discardingBus{})

			resp, svcErr := svc.ImportResources(context.Background(), &ImportRequest{
				Content: agentYAML + personal,
				DryRun:  true,
				Options: &ImportOptions{Upsert: boolPtr(true)},
			})

			require.Nil(t, svcErr)
			require.Len(t, resp.Results, 1)
			assert.Equal(t, statusSuccess, resp.Results[0].Status, resp.Results[0].Message)
			assert.Equal(t, tc.operation, resp.Results[0].Operation)
		})
	}
}

// A new agent whose credentials are refused is deleted again, so a retry does not meet half of it.
func TestImportAgent_CreateCredentialFailureUndoesTheCreate(t *testing.T) {
	credErr := &tidcommon.ServiceError{Code: "AGT-1016",
		Error: tidcommon.I18nMessage{DefaultValue: "Invalid credential"}}
	agentSvc := &fakeAgentService{existing: map[string]*agentmodel.AgentGetResponse{}, credentialErr: credErr}

	resp, svcErr := newAgentImport(agentSvc).ImportResources(context.Background(), &ImportRequest{
		Content: agentWithPasswordYAML,
		Options: &ImportOptions{Upsert: boolPtr(true)},
	})

	require.Nil(t, svcErr)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, "AGT-1016", resp.Results[0].Code)
	assert.Equal(t, []string{"Test Agent-id"}, agentSvc.deleted)
}

func TestImportAgent_CreateCredentialAndRollbackFailure(t *testing.T) {
	credErr := &tidcommon.ServiceError{Code: "AGT-1016",
		Error: tidcommon.I18nMessage{DefaultValue: "Invalid credential"}}
	deleteErr := &tidcommon.ServiceError{Code: "AGT-5000", Error: tidcommon.I18nMessage{DefaultValue: "delete failed"}}
	agentSvc := &fakeAgentService{existing: map[string]*agentmodel.AgentGetResponse{},
		credentialErr: credErr, deleteErr: deleteErr}

	resp, svcErr := newAgentImport(agentSvc).ImportResources(context.Background(), &ImportRequest{
		Content: agentWithPasswordYAML,
		Options: &ImportOptions{Upsert: boolPtr(true)},
	})

	require.Nil(t, svcErr)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, "AGT-1016", resp.Results[0].Code)
	assert.Contains(t, resp.Results[0].Message, "rollback delete failed")
}

// An agent already there has its credentials set after its profile.
func TestImportAgent_UpsertSetsTheCredentials(t *testing.T) {
	agentSvc := &fakeAgentService{existing: map[string]*agentmodel.AgentGetResponse{
		"agent-1": {ID: "agent-1", Attributes: json.RawMessage(`{"name":"Test Agent"}`)},
	}}

	resp, svcErr := newAgentImport(agentSvc).ImportResources(context.Background(), &ImportRequest{
		Content: agentWithPasswordYAML,
		Options: &ImportOptions{Upsert: boolPtr(true)},
	})

	require.Nil(t, svcErr)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status, resp.Results[0].Message)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	assert.JSONEq(t, `{"password":"s3cret"}`, string(agentSvc.credentials["agent-1"]))
}

// The profile is already written when its credentials are refused, so the outcome says so.
func TestImportAgent_UpsertCredentialFailureIsAPartialFailure(t *testing.T) {
	credErr := &tidcommon.ServiceError{Code: "AGT-1016",
		Error: tidcommon.I18nMessage{DefaultValue: "Invalid credential"}}
	agentSvc := &fakeAgentService{existing: map[string]*agentmodel.AgentGetResponse{
		"agent-1": {ID: "agent-1", Attributes: json.RawMessage(`{"name":"Test Agent"}`)},
	}, credentialErr: credErr}

	resp, svcErr := newAgentImport(agentSvc).ImportResources(context.Background(), &ImportRequest{
		Content: agentWithPasswordYAML,
		Options: &ImportOptions{Upsert: boolPtr(true)},
	})

	require.Nil(t, svcErr)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusFailed, resp.Results[0].Status)
	assert.Equal(t, operationUpdate, resp.Results[0].Operation)
	assert.Equal(t, "AGT-1016", resp.Results[0].Code)
	assert.Contains(t, resp.Results[0].Message, "agent profile updated but credential update failed")
	assert.Empty(t, agentSvc.deleted, "an existing agent is never deleted")
}

func TestImportAgent_DryRunSetsNoCredentials(t *testing.T) {
	agentSvc := &fakeAgentService{existing: map[string]*agentmodel.AgentGetResponse{}}

	resp, svcErr := newAgentImport(agentSvc).ImportResources(context.Background(), &ImportRequest{
		Content: agentWithPasswordYAML,
		DryRun:  true,
		Options: &ImportOptions{Upsert: boolPtr(true)},
	})

	require.Nil(t, svcErr)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, statusSuccess, resp.Results[0].Status)
	assert.Empty(t, agentSvc.credentials)
	assert.Empty(t, agentSvc.created)
}

func TestDropUnusedClientSecret(t *testing.T) {
	tests := []struct {
		name        string
		config      *providers.OAuthConfigWithSecret
		wantDropped bool
		wantSecret  string
	}{
		{"nil config", nil, false, ""},
		{"no secret", &providers.OAuthConfigWithSecret{
			TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodPrivateKeyJWT}, false, ""},
		{"client_secret_basic keeps secret", &providers.OAuthConfigWithSecret{
			TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
			ClientSecret:            "s"}, false, "s"},
		{"private_key_jwt drops secret", &providers.OAuthConfigWithSecret{
			TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodPrivateKeyJWT,
			ClientSecret:            "s"}, true, ""},
		{"public none drops secret", &providers.OAuthConfigWithSecret{
			PublicClient: true, TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodNone,
			ClientSecret: "s"}, true, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.wantDropped, dropUnusedClientSecret(tt.config))
			if tt.config != nil {
				assert.Equal(t, tt.wantSecret, tt.config.ClientSecret)
			}
		})
	}
}

// TestDeleteResourceServer_RemovesChildrenFirst verifies that an import deletes a resource server's
// actions and resources, the deepest resource first, before the server itself.
func TestDeleteResourceServer_RemovesChildrenFirst(t *testing.T) {
	parent := "r-shop"
	rsSvc := &fakeResourceServerService{
		stored: []providers.Resource{
			{ID: "r-shop", Permission: "shop"},
			{ID: "r-orders", Permission: "shop:orders", Parent: &parent},
		},
		storedActions: map[string][]providers.Action{
			"":       {{ID: "a-admin", Permission: "admin"}},
			"r-shop": {{ID: "a-read", Permission: "shop:read"}},
		},
	}
	svc := &importService{resourceService: rsSvc}

	require.Nil(t, svc.deleteResourceServer(context.Background(), "rs-1"))
	assert.Equal(t, []string{
		"action:a-admin", "action:a-read", "resource:r-orders", "resource:r-shop", "server:rs-1",
	}, rsSvc.deleted)
}

// TestImportResourceServer_UpdateRemovesChildrenTheDocumentDropped verifies that an upsert deletes the
// resources and actions stored on the server that the document no longer holds, and keeps the rest.
func TestImportResourceServer_UpdateRemovesChildrenTheDocumentDropped(t *testing.T) {
	rsSvc := &fakeResourceServerService{
		stored: []providers.Resource{
			{ID: "r-shop", Permission: "shop"},
			{ID: "r-orders", Permission: "shop:orders"},
		},
		storedActions: map[string][]providers.Action{
			"":       {{ID: "a-admin", Permission: "admin"}},
			"r-shop": {{ID: "a-read", Permission: "shop:read"}},
		},
	}
	svc := &importService{resourceService: rsSvc}

	rs := providers.ResourceServer{
		ID: "rs-1", Name: "RS", Identifier: "rs", Delimiter: ":",
		Actions:   []providers.Action{{Name: "Admin", Handle: "admin"}},
		Resources: []providers.Resource{{Name: "Shop", Handle: "shop"}},
	}
	require.Nil(t, svc.importResourceServerChildren(context.Background(), "rs-1", rs, true))
	assert.Equal(t, []string{"action:a-read", "resource:r-orders"}, rsSvc.deleted)
}

type ImportSharingRemovalsTestSuite struct {
	suite.Suite
}

func TestImportSharingRemovalsTestSuite(t *testing.T) {
	suite.Run(t, new(ImportSharingRemovalsTestSuite))
}

// flowDocWithoutPolicies is the flow document the sharing tests use, with its policies dropped.
func flowDocWithoutPolicies() string {
	return strings.Replace(
		flowDocWithPolicies(), "sharingPolicies:\n  - childUnits:\n      mode: all\n", "", 1)
}

// A policy the document dropped is removed once its flow is written, and listed on the flow's outcome.
func (s *ImportSharingRemovalsTestSuite) TestImportRemovesTheSharingPoliciesTheRequestNames() {
	flowSvc := existingFlowService()
	sharingSvc := &fakeSharingService{removal: sharing.PolicyReplay{Removed: []sharing.RemovedPolicy{
		{PolicyID: "p-1", InitiatingOUID: "ou-1"}, {PolicyID: "p-2", InitiatingOUID: "ou-2", Reshare: true}}}}
	svc := newTestFlowImportWithSharing(flowSvc, sharingSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: flowDocWithoutPolicies(),
		SharingRemovals: []SharingPolicyRemoval{{ResourceType: "flow", ID: "flow-1"}, {
			ResourceType: "flow", ID: "flow-1", InitiatingOUID: "ou-2"}}})

	s.Require().Nil(err)
	s.Require().Len(resp.Results, 1)
	s.Equal(statusSuccess, resp.Results[0].Status)
	s.Equal([]RemovedSharingPolicy{
		{PolicyID: "p-1", InitiatingOUID: "ou-1"}, {PolicyID: "p-2", InitiatingOUID: "ou-2", Reshare: true},
	}, resp.Results[0].RemovedSharing)
	s.Require().Len(sharingSvc.removed, 1, "one call for the resource, naming every unit")
	s.Equal([]string{"", "ou-2"}, sharingSvc.removed[0].initiators)
	s.Equal(1, resp.Summary.Imported)
}

// A refused removal fails the resource's outcome, so the caller keeps the resource as not accepted.
func (s *ImportSharingRemovalsTestSuite) TestImportARefusedSharingRemovalFailsTheResource() {
	flowSvc := existingFlowService()
	sharingSvc := &fakeSharingService{removalFailure: &sharing.PolicyReplayError{
		InitiatingOUID: "ou-2", Err: &tidcommon.InternalServerError}}
	svc := newTestFlowImportWithSharing(flowSvc, sharingSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: flowDocWithoutPolicies(),
		SharingRemovals: []SharingPolicyRemoval{{ResourceType: "flow", ID: "flow-1", InitiatingOUID: "ou-2"}}})

	s.Require().Nil(err)
	s.Equal(statusFailed, resp.Results[0].Status)
	s.Equal(tidcommon.InternalServerError.Code, resp.Results[0].Code)
	s.Equal(0, resp.Summary.Imported)
	s.Equal(1, resp.Summary.Failed)
}

// A removal refused as a whole, such as by its revocation, names no single unit.
func (s *ImportSharingRemovalsTestSuite) TestImportAWholeRemovalRefusalNamesNoUnit() {
	sharingSvc := &fakeSharingService{removalFailure: &sharing.PolicyReplayError{
		Err: &sharing.ErrorSharingChangedDuringRevocation, Whole: true}}
	svc := newTestFlowImportWithSharing(existingFlowService(), sharingSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: flowDocWithoutPolicies(),
		SharingRemovals: []SharingPolicyRemoval{{ResourceType: "flow", ID: "flow-1", InitiatingOUID: "ou-2"}}})

	s.Require().Nil(err)
	s.Equal(statusFailed, resp.Results[0].Status)
	s.Equal(sharing.ErrorSharingChangedDuringRevocation.Code, resp.Results[0].Code)
	s.Contains(resp.Results[0].Message, "removing the sharing policies: ")
	s.NotContains(resp.Results[0].Message, "organization unit")
}

// A dry run removes nothing, and a resource the request did not write is left alone.
func (s *ImportSharingRemovalsTestSuite) TestImportDoesNotRemoveSharingOnADryRunOrForAResourceItDidNotWrite() {
	flowSvc := existingFlowService()
	sharingSvc := &fakeSharingService{}
	svc := newTestFlowImportWithSharing(flowSvc, sharingSvc)

	_, err := svc.ImportResources(context.Background(), &ImportRequest{Content: flowDocWithoutPolicies(),
		DryRun:          true,
		SharingRemovals: []SharingPolicyRemoval{{ResourceType: "flow", ID: "flow-1"}}})
	s.Require().Nil(err)
	_, err = svc.ImportResources(context.Background(), &ImportRequest{Content: flowDocWithoutPolicies(),
		SharingRemovals: []SharingPolicyRemoval{{ResourceType: "flow", ID: "another-flow"}}})
	s.Require().Nil(err)

	s.Empty(sharingSvc.removed)
}

// A flow's dropped policies are removed before the flow is written: the write checks the policies the flow holds
// against its new definition, and one the document drops may no longer fit it.
func (s *ImportSharingRemovalsTestSuite) TestImportRemovesAFlowsDroppedPoliciesBeforeWritingIt() {
	flowSvc := existingFlowService()
	sharingSvc := &fakeSharingService{}
	updatedWhenRemoved := -1
	sharingSvc.onRemove = func() { updatedWhenRemoved = len(flowSvc.updated) }
	svc := newTestFlowImportWithSharing(flowSvc, sharingSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: flowDocWithoutPolicies(),
		SharingRemovals: []SharingPolicyRemoval{{ResourceType: "flow", ID: "flow-1"}}})

	s.Require().Nil(err)
	s.Equal(statusSuccess, resp.Results[0].Status)
	s.Equal(0, updatedWhenRemoved, "the flow had already been written when its policy was removed")
	s.Len(flowSvc.updated, 1)
	s.Require().Len(sharingSvc.removed, 1, "removed once, not again after the write")
}

// A refused removal stops the flow from being written, and fails its outcome.
func (s *ImportSharingRemovalsTestSuite) TestImportDoesNotWriteAFlowWhoseDroppedPolicyCannotBeRemoved() {
	flowSvc := existingFlowService()
	sharingSvc := &fakeSharingService{removalFailure: &sharing.PolicyReplayError{
		Err: &tidcommon.InternalServerError}}
	svc := newTestFlowImportWithSharing(flowSvc, sharingSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: flowDocWithoutPolicies(),
		SharingRemovals: []SharingPolicyRemoval{{ResourceType: "flow", ID: "flow-1"}}})

	s.Require().Nil(err)
	s.Equal(statusFailed, resp.Results[0].Status)
	s.Equal(operationUpdate, resp.Results[0].Operation)
	s.Empty(flowSvc.updated, "the flow was written although its policy could not be removed")
	s.Equal(1, resp.Summary.Failed)
}

// A flow the DP does not hold has nothing to remove, so the removal is not attempted and the flow is created.
func (s *ImportSharingRemovalsTestSuite) TestImportDoesNotRemoveSharingFromAFlowItCreates() {
	flowSvc := newFakeFlowService()
	sharingSvc := &fakeSharingService{}
	svc := newTestFlowImportWithSharing(flowSvc, sharingSvc)

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{Content: flowDocWithoutPolicies(),
		SharingRemovals: []SharingPolicyRemoval{{ResourceType: "flow", ID: "flow-1"}}})

	s.Require().Nil(err)
	s.Equal(statusSuccess, resp.Results[0].Status)
	s.Equal(operationCreate, resp.Results[0].Operation)
	s.Empty(sharingSvc.removed)
}

// A deployment that acts on sharing removals says so, so a caller can tell an older one that ignored them.
func (s *ImportSharingRemovalsTestSuite) TestImportSaysItAcceptedTheSharingRemovals() {
	svc := newTestFlowImportWithSharing(existingFlowService(), &fakeSharingService{})

	with, err := svc.ImportResources(context.Background(), &ImportRequest{Content: flowDocWithoutPolicies(),
		SharingRemovals: []SharingPolicyRemoval{{ResourceType: "flow", ID: "flow-1"}}})
	s.Require().Nil(err)
	without, err := svc.ImportResources(context.Background(), &ImportRequest{Content: flowDocWithoutPolicies()})
	s.Require().Nil(err)

	s.True(with.SharingRemovalsAccepted)
	s.False(without.SharingRemovalsAccepted, "nothing was asked, so nothing is acknowledged")
}

// The removal is told which units the document still carries a policy for, so it can tell a unit written differently in
// two versions from one that was dropped. A flow's are read before the flow is written.
func (s *ImportSharingRemovalsTestSuite) TestImportTellsAFlowsRemovalWhatItsDocumentStillNames() {
	sharingSvc := &fakeSharingService{}
	svc := newTestFlowImportWithSharing(existingFlowService(), sharingSvc)
	content := strings.Replace(flowDocWithPolicies(), "  - childUnits:",
		"  - initiatingOuId: ou-owner\n    childUnits:", 1)

	_, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content,
		SharingRemovals: []SharingPolicyRemoval{{ResourceType: "flow", ID: "flow-1"}}})

	s.Require().Nil(err)
	s.Require().Len(sharingSvc.removed, 1)
	s.Equal([]string{""}, sharingSvc.removed[0].initiators)
	s.Equal([]string{"ou-owner"}, sharingSvc.removed[0].stillNamed)
}

// The same for a resource whose removals run after it is written.
func (s *ImportSharingRemovalsTestSuite) TestImportTellsAnotherResourcesRemovalWhatItsDocumentStillNames() {
	userSvc := &fakeUserService{existing: map[string]bool{"user-1": true}}
	sharingSvc := &fakeSharingService{}
	svc := newTestUserImportWithSharing(userSvc, sharingSvc)
	content := strings.Replace(userDocWithPolicies("user-1"), "  - childUnits:",
		"  - initiatingOuId: ou-owner\n    childUnits:", 1)

	_, err := svc.ImportResources(context.Background(), &ImportRequest{Content: content,
		Options:         &ImportOptions{Upsert: boolPtr(true)},
		SharingRemovals: []SharingPolicyRemoval{{ResourceType: "user", ID: "user-1"}}})

	s.Require().Nil(err)
	s.Require().Len(sharingSvc.removed, 1)
	s.Equal([]string{"ou-owner"}, sharingSvc.removed[0].stillNamed)
}

// The control plane names removals only for the types it lists, and the importer can remove sharing only from the types
// it maps. The two lists have to agree: a type only the importer maps is never sent a removal, and a type only the
// control plane lists makes the resource fail.
func (s *ImportSharingRemovalsTestSuite) TestTheControlPlanesSharedTypesAreTheOnesTheImporterMaps() {
	listed := gateway.SharedResourceTypes()
	for _, resourceType := range listed {
		_, mapped := sharingTypeOf(resourceType)
		s.True(mapped, "the control plane sends removals for %q, which the importer cannot apply", resourceType)
	}
	for _, resourceType := range resourceDependencyOrder {
		if _, mapped := sharingTypeOf(resourceType); mapped {
			s.Contains(listed, resourceType,
				"the importer applies sharing for %q, but the control plane never sends it a removal", resourceType)
		}
	}
}

// A policy the flow holds can stop fitting the flow's new definition, and the flow service refuses the update while it
// is held. The document drops the policy, so the control plane names it in the removals, which run before the flow is
// written and let the update through. Without the removal the same update is refused.
func (s *ImportSharingRemovalsTestSuite) TestImportWritesAFlowWhoseHeldPolicyNoLongerFitsOnceItIsRemoved() {
	setup := func() (*fakeFlowService, *fakeSharingService) {
		held := true
		flowSvc := existingFlowService()
		flowSvc.updateCheck = func() *tidcommon.ServiceError {
			if held {
				return &flowmgt.ErrorFlowConflictsWithSharingPolicy
			}
			return nil
		}
		return flowSvc, &fakeSharingService{onRemove: func() { held = false }}
	}

	flowSvc, sharingSvc := setup()
	resp, err := newTestFlowImportWithSharing(flowSvc, sharingSvc).ImportResources(context.Background(),
		&ImportRequest{Content: flowDocWithoutPolicies(),
			SharingRemovals: []SharingPolicyRemoval{{ResourceType: "flow", ID: "flow-1"}}})
	s.Require().Nil(err)
	s.Equal(statusSuccess, resp.Results[0].Status)
	s.Len(flowSvc.updated, 1)

	flowSvc, sharingSvc = setup()
	resp, err = newTestFlowImportWithSharing(flowSvc, sharingSvc).ImportResources(context.Background(),
		&ImportRequest{Content: flowDocWithoutPolicies()})
	s.Require().Nil(err)
	s.Equal(statusFailed, resp.Results[0].Status)
	s.Equal(flowmgt.ErrorFlowConflictsWithSharingPolicy.Code, resp.Results[0].Code)
	s.Empty(flowSvc.updated)
	s.Empty(sharingSvc.removed)
}
