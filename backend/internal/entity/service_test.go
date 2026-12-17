// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package entity

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	"github.com/thunder-id/thunderid/internal/entitytype"
	entitytypemodel "github.com/thunder-id/thunderid/internal/entitytype/model"
	"github.com/thunder-id/thunderid/internal/system/cryptolib"
	"github.com/thunder-id/thunderid/internal/system/transaction"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/crypto/hashmock"
	"github.com/thunder-id/thunderid/tests/mocks/entitytypemock"
)

type ServiceTestSuite struct {
	suite.Suite
	store       *entityStoreInterfaceMock
	hashService *hashmock.HashServiceInterfaceMock
	svc         EntityServiceInterface
	ctx         context.Context
	testErr     error
}

func TestServiceTestSuite(t *testing.T) {
	suite.Run(t, new(ServiceTestSuite))
}

func (s *ServiceTestSuite) SetupTest() {
	s.store = newEntityStoreInterfaceMock(s.T())
	s.hashService = hashmock.NewHashServiceInterfaceMock(s.T())
	// Default: hashService.Generate returns a deterministic hash for any input.
	s.hashService.On("Generate", mock.Anything).Return(cryptolib.Credential{
		Algorithm: "PBKDF2",
		Hash:      "testhash",
		Parameters: cryptolib.CredParameters{
			Salt: "testsalt", Iterations: 1, KeySize: 32,
		},
	}, nil).Maybe()
	s.svc = newEntityService(s.store, s.hashService, nil, nil, transaction.NewNoOpTransactioner())
	s.ctx = context.Background()
	s.testErr = errors.New("store error")
}

func testEntity(id string) *providers.Entity {
	attrs, _ := json.Marshal(map[string]interface{}{"username": "user-" + id})
	return &providers.Entity{
		ID:         id,
		Category:   providers.EntityCategoryUser,
		Type:       "employee",
		State:      providers.EntityStateActive,
		OUID:       "ou-1",
		Attributes: json.RawMessage(attrs),
	}
}

func (s *ServiceTestSuite) TestCreateEntity_NilEntity() {
	_, err := s.svc.CreateEntity(s.ctx, nil, nil)
	s.ErrorIs(err, ErrEntityNotFound)
}

func (s *ServiceTestSuite) TestCreateEntity_StoreCreateFails() {
	e := testEntity("e1")
	s.store.On("CreateEntity", mock.Anything, *e, json.RawMessage(nil), json.RawMessage(nil)).
		Return(s.testErr)
	_, err := s.svc.CreateEntity(s.ctx, e, nil)
	s.Error(err)
}

func (s *ServiceTestSuite) TestCreateEntity_GetAfterCreateFails() {
	e := testEntity("e2")
	s.store.On("CreateEntity", mock.Anything, *e, json.RawMessage(nil), json.RawMessage(nil)).
		Return(nil)
	s.store.On("GetEntity", mock.Anything, e.ID).Return(providers.Entity{}, s.testErr)
	_, err := s.svc.CreateEntity(s.ctx, e, nil)
	s.Error(err)
}

func (s *ServiceTestSuite) TestCreateEntity_Success() {
	e := testEntity("e3")
	s.store.On("CreateEntity", mock.Anything, *e, json.RawMessage(nil), json.RawMessage(nil)).
		Return(nil)
	s.store.On("GetEntity", mock.Anything, e.ID).Return(*e, nil)
	got, err := s.svc.CreateEntity(s.ctx, e, nil)
	s.NoError(err)
	s.Equal(e.ID, got.ID)
}

func (s *ServiceTestSuite) TestGetEntity_Success() {
	e := testEntity("e4")
	s.store.On("GetEntity", mock.Anything, e.ID).Return(*e, nil)
	got, err := s.svc.GetEntity(s.ctx, e.ID)
	s.NoError(err)
	s.Equal(e.ID, got.ID)
}

func (s *ServiceTestSuite) TestGetEntity_Error() {
	s.store.On("GetEntity", mock.Anything, "bad").Return(providers.Entity{}, s.testErr)
	_, err := s.svc.GetEntity(s.ctx, "bad")
	s.Error(err)
}

func (s *ServiceTestSuite) TestUpdateEntity_NilEntity() {
	_, err := s.svc.UpdateEntity(s.ctx, "id", nil)
	s.ErrorIs(err, ErrEntityNotFound)
}

func (s *ServiceTestSuite) TestUpdateEntity_StoreFails() {
	e := testEntity("e5")
	s.store.On("GetEntity", mock.Anything, e.ID).Return(*e, nil).Once()
	s.store.On("UpdateEntity", mock.Anything, e).Return(s.testErr)
	_, err := s.svc.UpdateEntity(s.ctx, e.ID, e)
	s.Error(err)
}

func (s *ServiceTestSuite) TestUpdateEntity_GetAfterUpdateFails() {
	e := testEntity("e6")
	s.store.On("GetEntity", mock.Anything, e.ID).Return(*e, nil).Once()
	s.store.On("UpdateEntity", mock.Anything, e).Return(nil)
	s.store.On("GetEntity", mock.Anything, e.ID).Return(providers.Entity{}, s.testErr).Once()
	_, err := s.svc.UpdateEntity(s.ctx, e.ID, e)
	s.Error(err)
}

func (s *ServiceTestSuite) TestUpdateEntity_Success() {
	e := testEntity("e7")
	s.store.On("UpdateEntity", mock.Anything, e).Return(nil)
	s.store.On("GetEntity", mock.Anything, e.ID).Return(*e, nil)
	got, err := s.svc.UpdateEntity(s.ctx, e.ID, e)
	s.NoError(err)
	s.Equal(e.ID, got.ID)
}

func (s *ServiceTestSuite) newSvcWithEntityType() (*entityService, *entitytypemock.EntityTypeServiceInterfaceMock) {
	ets := entitytypemock.NewEntityTypeServiceInterfaceMock(s.T())
	svc := newEntityService(s.store, s.hashService, ets, nil, transaction.NewNoOpTransactioner())
	return svc.(*entityService), ets
}

func (s *ServiceTestSuite) TestStripUndeclaredAttributes_DropsUndeclared() {
	svc, ets := s.newSvcWithEntityType()
	ets.On("GetAttributes", mock.Anything, mock.Anything, "employee",
		entitytype.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]entitytype.AttributeInfo{{Attribute: "username"}, {Attribute: "email"}}, nil)

	out, err := svc.stripUndeclaredAttributes(s.ctx, providers.EntityCategoryUser, "employee",
		json.RawMessage(`{"username":"a","email":"b","stale":"c"}`))
	s.NoError(err)
	var m map[string]interface{}
	s.NoError(json.Unmarshal(out, &m))
	s.Equal(map[string]interface{}{"username": "a", "email": "b"}, m)
}

func (s *ServiceTestSuite) TestStripUndeclaredAttributes_PreservesLargeIntWhileDropping() {
	svc, ets := s.newSvcWithEntityType()
	ets.On("GetAttributes", mock.Anything, mock.Anything, "employee",
		entitytype.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]entitytype.AttributeInfo{{Attribute: "bigId"}}, nil)

	// bigId is above 2^53; decoding through float64 would round it to 9007254740992.
	out, err := svc.stripUndeclaredAttributes(s.ctx, providers.EntityCategoryUser, "employee",
		json.RawMessage(`{"bigId":9007199254740993,"stale":"x"}`))
	s.NoError(err)
	s.JSONEq(`{"bigId":9007199254740993}`, string(out))
	s.Contains(string(out), "9007199254740993")
}

func (s *ServiceTestSuite) TestStripUndeclaredAttributes_NoDeclaredAttrs_NoOp() {
	svc, ets := s.newSvcWithEntityType()
	ets.On("GetAttributes", mock.Anything, mock.Anything, "employee",
		entitytype.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]entitytype.AttributeInfo{}, nil)

	in := json.RawMessage(`{"anything":"x"}`)
	out, err := svc.stripUndeclaredAttributes(s.ctx, providers.EntityCategoryUser, "employee", in)
	s.NoError(err)
	s.Equal(in, out)
}

func (s *ServiceTestSuite) TestStripUndeclaredAttributes_AllDeclared_NoOp() {
	svc, ets := s.newSvcWithEntityType()
	ets.On("GetAttributes", mock.Anything, mock.Anything, "employee",
		entitytype.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]entitytype.AttributeInfo{{Attribute: "username"}}, nil)

	in := json.RawMessage(`{"username":"x"}`)
	out, err := svc.stripUndeclaredAttributes(s.ctx, providers.EntityCategoryUser, "employee", in)
	s.NoError(err)
	s.Equal(in, out)
}

func (s *ServiceTestSuite) TestUpdateAttributes_DropsUndeclaredBeforeValidateAndStore() {
	svc, ets := s.newSvcWithEntityType()
	e := testEntity("uad1")
	s.store.On("GetEntity", mock.Anything, e.ID).Return(*e, nil)
	// strip: all declared attributes (username only).
	ets.On("GetAttributes", mock.Anything, mock.Anything, e.Type,
		entitytype.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]entitytype.AttributeInfo{{Attribute: "username"}}, nil)
	// credential extraction: no credential attributes.
	ets.On("GetAttributes", mock.Anything, mock.Anything, e.Type, entitytype.AttributeFilter{AllowCredential: true}).
		Return([]entitytype.AttributeInfo{}, nil)
	// Validation must receive the already-stripped payload, proving strip runs before validate.
	cleaned := json.RawMessage(`{"username":"new"}`)
	ets.On("ValidateEntity", mock.Anything, mock.Anything, e.Type, cleaned, true).
		Return(true, nil)
	ets.On("ValidateEntityUniqueness", mock.Anything, mock.Anything, e.Type, cleaned, mock.Anything).
		Return(true, nil)
	// The stale key is dropped before the write reaches the store.
	s.store.On("UpdateAttributes", mock.Anything, e.ID, cleaned).Return(nil)

	err := svc.UpdateAttributes(s.ctx, e.ID, json.RawMessage(`{"username":"new","stale":"x"}`))
	s.NoError(err)
}

func (s *ServiceTestSuite) TestUpdateEntity_DropsUndeclaredBeforeValidateAndStore() {
	svc, ets := s.newSvcWithEntityType()
	e := testEntity("ue-strip")
	e.Attributes = json.RawMessage(`{"username":"new","stale":"x"}`)
	// strip: only username is declared.
	ets.On("GetAttributes", mock.Anything, mock.Anything, e.Type,
		entitytype.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]entitytype.AttributeInfo{{Attribute: "username"}}, nil)
	// credential extraction: no credential attributes.
	ets.On("GetAttributes", mock.Anything, mock.Anything, e.Type, entitytype.AttributeFilter{AllowCredential: true}).
		Return([]entitytype.AttributeInfo{}, nil)
	// Validation must receive the already-stripped payload, proving strip runs before validate.
	cleaned := json.RawMessage(`{"username":"new"}`)
	ets.On("ValidateEntity", mock.Anything, mock.Anything, e.Type, cleaned, true).
		Return(true, nil)
	ets.On("ValidateEntityUniqueness", mock.Anything, mock.Anything, e.Type, cleaned, mock.Anything).
		Return(true, nil)
	// The stale key is dropped before the full-object update reaches the store.
	s.store.On("UpdateEntity", mock.Anything, mock.MatchedBy(func(ent *providers.Entity) bool {
		return string(ent.Attributes) == string(cleaned)
	})).Return(nil)
	s.store.On("GetEntity", mock.Anything, e.ID).Return(*e, nil)

	_, err := svc.UpdateEntity(s.ctx, e.ID, e)
	s.NoError(err)
}

func (s *ServiceTestSuite) TestDeleteEntity_Delegates() {
	s.store.On("DeleteEntity", mock.Anything, "del1").Return(nil)
	s.NoError(s.svc.DeleteEntity(s.ctx, "del1"))
}

func (s *ServiceTestSuite) TestUpdateAttributes_GetEntityFails() {
	attrs := json.RawMessage(`{"username":"new"}`)
	s.store.On("GetEntity", mock.Anything, "bad").Return(providers.Entity{}, s.testErr)
	err := s.svc.UpdateAttributes(s.ctx, "bad", attrs)
	s.Error(err)
}

func (s *ServiceTestSuite) TestUpdateAttributes_StoreFails() {
	e := testEntity("ua1")
	attrs := json.RawMessage(`{"username":"new"}`)
	s.store.On("GetEntity", mock.Anything, e.ID).Return(*e, nil)
	s.store.On("UpdateAttributes", mock.Anything, e.ID, attrs).Return(s.testErr)
	err := s.svc.UpdateAttributes(s.ctx, e.ID, attrs)
	s.Error(err)
}

func (s *ServiceTestSuite) TestUpdateAttributes_Success() {
	e := testEntity("ua2")
	attrs := json.RawMessage(`{"username":"new"}`)
	s.store.On("GetEntity", mock.Anything, e.ID).Return(*e, nil)
	s.store.On("UpdateAttributes", mock.Anything, e.ID, attrs).Return(nil)
	err := s.svc.UpdateAttributes(s.ctx, e.ID, attrs)
	s.NoError(err)
}

func (s *ServiceTestSuite) TestUpdateSystemCredentials_Delegates() {
	creds := json.RawMessage(`{"token":"x"}`)
	// Fetch existing (empty), hash new, merge, store.
	existingEntity := testEntity("e1")
	s.store.On("GetEntityWithCredentials", mock.Anything, "e1").
		Return(&entityWithCredentials{Entity: existingEntity, SchemaCredentials: nil, SystemCredentials: nil}, nil)
	s.store.On("UpdateSystemCredentials", mock.Anything, "e1", mock.AnythingOfType("json.RawMessage")).Return(nil)
	s.NoError(s.svc.UpdateSystemCredentials(s.ctx, "e1", creds))
}

// A password change stamps the entity so the refresh grant can reject tokens established before it.
// The stamp merges into the existing blob: the column is written wholesale and its other keys belong
// to the service that owns the entity.
func (s *ServiceTestSuite) TestUpdateCredentials_StampsCredentialMarkerPreservingOtherKeys() {
	e := testEntity("e-pw")
	e.SystemAttributes = json.RawMessage(`{"name":"App name"}`)
	s.store.On("GetEntity", mock.Anything, e.ID).Return(*e, nil)
	s.store.On("GetEntityWithCredentials", mock.Anything, e.ID).
		Return(&entityWithCredentials{Entity: e}, nil)
	s.store.On("UpdateCredentials", mock.Anything, e.ID, mock.AnythingOfType("json.RawMessage")).Return(nil)

	var written json.RawMessage
	s.store.On("UpdateSystemAttributes", mock.Anything, e.ID, mock.AnythingOfType("json.RawMessage")).
		Run(func(args mock.Arguments) {
			written, _ = args.Get(2).(json.RawMessage)
		}).Return(nil)

	s.NoError(s.svc.UpdateCredentials(s.ctx, e.ID, json.RawMessage(`{"password":"new-secret"}`)))

	var attrs map[string]interface{}
	s.Require().NoError(json.Unmarshal(written, &attrs))
	s.Equal("App name", attrs["name"], "unrelated system attributes must survive the stamp")
	s.NotEmpty(attrs[authnprovidercm.SystemAttrCredentialUpdatedAt])
}

// A client secret rotation stamps the entity, in the same transaction as the credential write.
func (s *ServiceTestSuite) TestUpdateSystemCredentials_StampsOnClientSecretRotation() {
	e := testEntity("e-cs")
	s.store.On("GetEntityWithCredentials", mock.Anything, e.ID).
		Return(&entityWithCredentials{Entity: e}, nil)
	s.store.On("UpdateSystemCredentials", mock.Anything, e.ID, mock.AnythingOfType("json.RawMessage")).
		Return(nil)
	s.store.On("UpdateSystemAttributes", mock.Anything, e.ID, mock.AnythingOfType("json.RawMessage")).
		Return(nil)

	s.NoError(s.svc.UpdateSystemCredentials(s.ctx, e.ID, json.RawMessage(`{"clientSecret":"rotated"}`)))

	s.store.AssertCalled(s.T(), "UpdateSystemAttributes", mock.Anything, e.ID,
		mock.AnythingOfType("json.RawMessage"))
}

// Enrolling a passkey adds an authentication option rather than replacing one, so it must not
// invalidate outstanding tokens. The same holds for the flow secret, which authenticates flow
// initiation rather than the client.
func (s *ServiceTestSuite) TestUpdateSystemCredentials_NoStampForOtherCredentialTypes() {
	for _, creds := range []string{`{"passkey":[{"value":"v1"}]}`, `{"flowSecret":"rotated"}`} {
		e := testEntity("e-other")
		s.store.On("GetEntityWithCredentials", mock.Anything, e.ID).
			Return(&entityWithCredentials{Entity: e}, nil).Once()
		s.store.On("UpdateSystemCredentials", mock.Anything, e.ID, mock.AnythingOfType("json.RawMessage")).
			Return(nil).Once()

		s.NoError(s.svc.UpdateSystemCredentials(s.ctx, e.ID, json.RawMessage(creds)))

		s.store.AssertNotCalled(s.T(), "UpdateSystemAttributes", mock.Anything, e.ID,
			mock.AnythingOfType("json.RawMessage"))
	}
}

func (s *ServiceTestSuite) TestGetCredentialsByType_NoCredentials() {
	e := testEntity("ecreds")
	s.store.On("GetEntityWithCredentials", mock.Anything, e.ID).
		Return(&entityWithCredentials{Entity: e, SchemaCredentials: nil, SystemCredentials: nil}, nil)
	creds, err := s.svc.GetCredentialsByType(s.ctx, e.ID, "passkey")
	s.NoError(err)
	s.Nil(creds)
}

func (s *ServiceTestSuite) TestGetCredentialsByType_FromSystemColumn() {
	e := testEntity("ecreds")
	sysCreds := json.RawMessage(`{"passkey":[{"value":"v1"},{"value":"v2"}],"otp":[{"value":"o1"}]}`)
	s.store.On("GetEntityWithCredentials", mock.Anything, e.ID).
		Return(&entityWithCredentials{Entity: e, SchemaCredentials: nil, SystemCredentials: sysCreds}, nil)
	creds, err := s.svc.GetCredentialsByType(s.ctx, e.ID, "passkey")
	s.NoError(err)
	s.Len(creds, 2)
	s.Equal("v1", creds[0].Value)
	s.Equal("v2", creds[1].Value)
}

func (s *ServiceTestSuite) TestGetCredentialsByType_FromSchemaColumn() {
	e := testEntity("ecreds")
	schemaCreds := json.RawMessage(`{"password":[{"value":"hashed-pw"}]}`)
	s.store.On("GetEntityWithCredentials", mock.Anything, e.ID).
		Return(&entityWithCredentials{Entity: e, SchemaCredentials: schemaCreds, SystemCredentials: nil}, nil)
	creds, err := s.svc.GetCredentialsByType(s.ctx, e.ID, "password")
	s.NoError(err)
	s.Len(creds, 1)
	s.Equal("hashed-pw", creds[0].Value)
}

func (s *ServiceTestSuite) TestGetCredentialsByType_SystemOverridesSchema() {
	e := testEntity("ecreds")
	schemaCreds := json.RawMessage(`{"password":[{"value":"schema-pw"}]}`)
	sysCreds := json.RawMessage(`{"password":[{"value":"system-pw"}]}`)
	s.store.On("GetEntityWithCredentials", mock.Anything, e.ID).
		Return(&entityWithCredentials{Entity: e, SchemaCredentials: schemaCreds, SystemCredentials: sysCreds}, nil)
	creds, err := s.svc.GetCredentialsByType(s.ctx, e.ID, "password")
	s.NoError(err)
	s.Len(creds, 1)
	s.Equal("system-pw", creds[0].Value, "system column should take precedence")
}

func (s *ServiceTestSuite) TestGetCredentialsByType_TypeAbsent() {
	e := testEntity("ecreds")
	sysCreds := json.RawMessage(`{"otp":[{"value":"o1"}]}`)
	s.store.On("GetEntityWithCredentials", mock.Anything, e.ID).
		Return(&entityWithCredentials{Entity: e, SchemaCredentials: nil, SystemCredentials: sysCreds}, nil)
	creds, err := s.svc.GetCredentialsByType(s.ctx, e.ID, "passkey")
	s.NoError(err)
	s.Empty(creds)
}

func (s *ServiceTestSuite) TestGetCredentialsByType_StoreError() {
	s.store.On("GetEntityWithCredentials", mock.Anything, "bad").
		Return(nil, s.testErr)
	_, err := s.svc.GetCredentialsByType(s.ctx, "bad", "passkey")
	s.Error(err)
}

func (s *ServiceTestSuite) TestGetCredentialsByType_MalformedSystemJSON() {
	e := testEntity("ecreds")
	sysCreds := json.RawMessage(`not json`)
	s.store.On("GetEntityWithCredentials", mock.Anything, e.ID).
		Return(&entityWithCredentials{Entity: e, SchemaCredentials: nil, SystemCredentials: sysCreds}, nil)
	_, err := s.svc.GetCredentialsByType(s.ctx, e.ID, "passkey")
	s.Error(err)
}

func (s *ServiceTestSuite) TestGetCredentialsByType_MalformedSchemaJSON() {
	e := testEntity("ecreds")
	schemaCreds := json.RawMessage(`not json`)
	s.store.On("GetEntityWithCredentials", mock.Anything, e.ID).
		Return(&entityWithCredentials{Entity: e, SchemaCredentials: schemaCreds, SystemCredentials: nil}, nil)
	_, err := s.svc.GetCredentialsByType(s.ctx, e.ID, "password")
	s.Error(err)
}

func (s *ServiceTestSuite) TestIdentifyEntity_Delegates() {
	filters := map[string]interface{}{"email": "x@y.com"}
	id := "found-id"
	s.store.On("IdentifyEntity", mock.Anything, filters).Return(&id, nil)
	got, err := s.svc.IdentifyEntity(s.ctx, filters)
	s.NoError(err)
	s.Equal(&id, got)
}

// A username stored HTML-escaped by the flow API is found with the raw value.
func (s *ServiceTestSuite) TestIdentifyEntity_LegacyEncodedUsername() {
	id := "legacy-id"
	s.store.On("IdentifyEntity", mock.Anything, map[string]interface{}{"username": "o'brien", "ouId": "ou1"}).
		Return(nil, ErrEntityNotFound).Once()
	s.store.On("IdentifyEntity", mock.Anything,
		map[string]interface{}{"username": "o&#39;brien", "ouId": "ou1"}).Return(&id, nil).Once()

	got, err := s.svc.IdentifyEntity(s.ctx, map[string]interface{}{"username": "o'brien", "ouId": "ou1"})
	s.NoError(err)
	s.Equal(&id, got)
}

func (s *ServiceTestSuite) TestIdentifyEntity_LegacyEncodedEmailNotFound() {
	s.store.On("IdentifyEntity", mock.Anything, map[string]interface{}{"email": "a&b@x.com"}).
		Return(nil, ErrEntityNotFound).Once()
	s.store.On("IdentifyEntity", mock.Anything, map[string]interface{}{"email": "a&amp;b@x.com"}).
		Return(nil, ErrEntityNotFound).Once()

	_, err := s.svc.IdentifyEntity(s.ctx, map[string]interface{}{"email": "a&b@x.com"})
	s.ErrorIs(err, ErrEntityNotFound)
}

// Any identifier stored HTML-escaped is found with the raw value; non-string values are kept as is.
func (s *ServiceTestSuite) TestIdentifyEntity_LegacyEncodedAnyAttribute() {
	id := "legacy-id"
	s.store.On("IdentifyEntity", mock.Anything,
		map[string]interface{}{"employeeId": "A&B-01", "mobile": "<1>", "age": 42}).
		Return(nil, ErrEntityNotFound).Once()
	s.store.On("IdentifyEntity", mock.Anything,
		map[string]interface{}{"employeeId": "A&amp;B-01", "mobile": "&lt;1&gt;", "age": 42}).
		Return(&id, nil).Once()

	got, err := s.svc.IdentifyEntity(s.ctx,
		map[string]interface{}{"employeeId": "A&B-01", "mobile": "<1>", "age": 42})
	s.NoError(err)
	s.Equal(&id, got)
}

// Values that escaping does not change are not looked up again.
func (s *ServiceTestSuite) TestIdentifyEntity_NoEscapedRetry() {
	cases := []map[string]interface{}{
		{"username": "plain"},
		{"username": 42},
	}
	for _, filters := range cases {
		s.store.On("IdentifyEntity", mock.Anything, filters).Return(nil, ErrEntityNotFound).Once()
		_, err := s.svc.IdentifyEntity(s.ctx, filters)
		s.ErrorIs(err, ErrEntityNotFound)
	}
	s.store.AssertNumberOfCalls(s.T(), "IdentifyEntity", len(cases))
}

// Errors other than not-found are returned without a second lookup.
func (s *ServiceTestSuite) TestIdentifyEntity_ErrorIsNotRetried() {
	filters := map[string]interface{}{"username": "o'brien"}
	s.store.On("IdentifyEntity", mock.Anything, filters).Return(nil, s.testErr).Once()

	_, err := s.svc.IdentifyEntity(s.ctx, filters)
	s.ErrorIs(err, s.testErr)
	s.store.AssertNumberOfCalls(s.T(), "IdentifyEntity", 1)
}

func (s *ServiceTestSuite) TestGetEntityListCount_Delegates() {
	s.store.On("GetEntityListCount", mock.Anything, "user", mock.Anything).Return(5, nil)
	count, err := s.svc.GetEntityListCount(s.ctx, providers.EntityCategoryUser, nil)
	s.NoError(err)
	s.Equal(5, count)
}

func (s *ServiceTestSuite) TestGetEntityList_Delegates() {
	e := testEntity("le1")
	s.store.On("GetEntityList", mock.Anything, "user", 10, 0, mock.Anything).Return([]providers.Entity{*e}, nil)
	list, err := s.svc.GetEntityList(s.ctx, providers.EntityCategoryUser, 10, 0, nil)
	s.NoError(err)
	s.Len(list, 1)
}

func (s *ServiceTestSuite) TestGetEntityListCountByOUIDs_Delegates() {
	s.store.On("GetEntityListCountByOUIDs", mock.Anything, "user", []string{"ou1"}, mock.Anything).
		Return(3, nil)
	count, err := s.svc.GetEntityListCountByOUIDs(s.ctx, providers.EntityCategoryUser, []string{"ou1"}, nil)
	s.NoError(err)
	s.Equal(3, count)
}

func (s *ServiceTestSuite) TestGetEntityListByOUIDs_Delegates() {
	e := testEntity("ou-e1")
	s.store.On("GetEntityListByOUIDs", mock.Anything, "user", []string{"ou1"}, 10, 0, mock.Anything).
		Return([]providers.Entity{*e}, nil)
	list, err := s.svc.GetEntityListByOUIDs(s.ctx, providers.EntityCategoryUser, []string{"ou1"}, 10, 0, nil)
	s.NoError(err)
	s.Len(list, 1)
}

func (s *ServiceTestSuite) TestValidateEntityIDs_Delegates() {
	s.store.On("ValidateEntityIDs", mock.Anything, []string{"id1", "id2"}).Return([]string{}, nil)
	invalid, err := s.svc.ValidateEntityIDs(s.ctx, []string{"id1", "id2"})
	s.NoError(err)
	s.Empty(invalid)
}

func (s *ServiceTestSuite) TestGetEntitiesByIDs_Delegates() {
	e := testEntity("bid1")
	s.store.On("GetEntitiesByIDs", mock.Anything, []string{"bid1"}).Return([]providers.Entity{*e}, nil)
	list, err := s.svc.GetEntitiesByIDs(s.ctx, []string{"bid1"})
	s.NoError(err)
	s.Len(list, 1)
}

func (s *ServiceTestSuite) TestValidateEntityIDsInOUs_Delegates() {
	s.store.On("ValidateEntityIDsInOUs", mock.Anything, []string{"id1"}, []string{"ou1"}).
		Return([]string{}, nil)
	out, err := s.svc.ValidateEntityIDsInOUs(s.ctx, []string{"id1"}, []string{"ou1"})
	s.NoError(err)
	s.Empty(out)
}

func (s *ServiceTestSuite) TestGetGroupCountForEntity_Delegates() {
	s.store.On("GetGroupCountForEntity", mock.Anything, "e1").Return(2, nil)
	count, err := s.svc.GetGroupCountForEntity(s.ctx, "e1")
	s.NoError(err)
	s.Equal(2, count)
}

func (s *ServiceTestSuite) TestGetEntityGroups_Delegates() {
	groups := []providers.EntityGroup{{ID: "g1", Name: "Group1", OUID: "ou1"}}
	s.store.On("GetEntityGroups", mock.Anything, "e1", 10, 0).Return(groups, nil)
	got, err := s.svc.GetEntityGroups(s.ctx, "e1", 10, 0)
	s.NoError(err)
	s.Len(got, 1)
}

func (s *ServiceTestSuite) TestIsEntityDeclarative_Delegates() {
	s.store.On("IsEntityDeclarative", mock.Anything, "e1").Return(true, nil)
	ok, err := s.svc.IsEntityDeclarative(s.ctx, "e1")
	s.NoError(err)
	s.True(ok)
}

func (s *ServiceTestSuite) TestLoadDeclarativeResources_MutableStore_NoOp() {
	cfg := DeclarativeLoaderConfig{
		Directory: "users",
		Category:  providers.EntityCategoryUser,
		Parser: func(data []byte) (*providers.Entity, json.RawMessage, json.RawMessage, error) {
			return nil, nil, nil, nil
		},
	}
	// store is a mock (not file/composite) → fileStore == nil → returns nil immediately
	err := s.svc.LoadDeclarativeResources(cfg)
	s.NoError(err)
}

func (s *ServiceTestSuite) TestUpdateEntity_NilEntity_ViaOldPath() {
	_, err := s.svc.UpdateEntity(s.ctx, "id", nil)
	s.ErrorIs(err, ErrEntityNotFound)
}

func (s *ServiceTestSuite) TestUpdateEntity_UpdateFails_ViaOldPath() {
	e := testEntity("uc1")
	s.store.On("GetEntity", mock.Anything, e.ID).Return(*e, nil).Once()
	s.store.On("UpdateEntity", mock.Anything, e).Return(s.testErr)
	_, err := s.svc.UpdateEntity(s.ctx, e.ID, e)
	s.Error(err)
}

func (s *ServiceTestSuite) TestUpdateEntity_GetAfterUpdateFails_ViaOldPath() {
	e := testEntity("uc3")
	s.store.On("GetEntity", mock.Anything, e.ID).Return(*e, nil).Once()
	s.store.On("UpdateEntity", mock.Anything, e).Return(nil)
	s.store.On("GetEntity", mock.Anything, e.ID).Return(providers.Entity{}, s.testErr).Once()
	_, err := s.svc.UpdateEntity(s.ctx, e.ID, e)
	s.Error(err)
}

func (s *ServiceTestSuite) TestUpdateEntity_Success_ViaOldPath() {
	e := testEntity("uc4")
	s.store.On("UpdateEntity", mock.Anything, e).Return(nil)
	s.store.On("GetEntity", mock.Anything, e.ID).Return(*e, nil)
	got, err := s.svc.UpdateEntity(s.ctx, e.ID, e)
	s.NoError(err)
	s.Equal(e.ID, got.ID)
}

func (s *ServiceTestSuite) TestSearchEntities_Success() {
	filters := map[string]interface{}{"email": "a@b.com"}
	entities := []providers.Entity{*testEntity("e1"), *testEntity("e2")}
	s.store.On("SearchEntities", mock.Anything, filters).Return(entities, nil)
	got, err := s.svc.SearchEntities(s.ctx, filters)
	s.NoError(err)
	s.Len(got, 2)
}

func (s *ServiceTestSuite) TestSearchEntities_Error() {
	filters := map[string]interface{}{"email": "a@b.com"}
	s.store.On("SearchEntities", mock.Anything, filters).Return(nil, s.testErr)
	_, err := s.svc.SearchEntities(s.ctx, filters)
	s.Error(err)
}

func testCredentialsJSON() json.RawMessage {
	return json.RawMessage(`{"password":[{` +
		`"value":"testhash","storageAlgo":"PBKDF2",` +
		`"storageAlgoParams":{"salt":"testsalt","iterations":1,"keySize":32}}]}`)
}

func (s *ServiceTestSuite) TestAuthenticateEntityByID_Success() {
	storedCreds := testCredentialsJSON()
	e := testEntity("auth-id-1")
	s.store.On("GetEntityWithCredentials", mock.Anything, e.ID).
		Return(&entityWithCredentials{Entity: e, SchemaCredentials: storedCreds}, nil)
	s.hashService.On("Verify", []byte("password123"), mock.Anything).Return(true, nil)

	result, err := s.svc.AuthenticateEntityByID(s.ctx, e.ID, map[string]interface{}{"password": "password123"})
	s.NoError(err)
	s.Equal(e.ID, result.EntityID)
	s.Equal(e.Category, result.EntityCategory)
	s.Equal(e.Type, result.EntityType)
	s.Equal(e.OUID, result.OUID)
}

func (s *ServiceTestSuite) TestAuthenticateEntityByID_EmptyID() {
	_, err := s.svc.AuthenticateEntityByID(s.ctx, "", map[string]interface{}{"password": "p"})
	s.ErrorIs(err, ErrEntityNotFound)
}

func (s *ServiceTestSuite) TestAuthenticateEntityByID_EmptyCredentials() {
	_, err := s.svc.AuthenticateEntityByID(s.ctx, "some-id", map[string]interface{}{})
	s.ErrorIs(err, ErrAuthenticationFailed)
}

func (s *ServiceTestSuite) TestAuthenticateEntityByID_EntityNotFound() {
	s.store.On("GetEntityWithCredentials", mock.Anything, "missing").
		Return(nil, ErrEntityNotFound)

	_, err := s.svc.AuthenticateEntityByID(s.ctx, "missing", map[string]interface{}{"password": "p"})
	s.ErrorIs(err, ErrEntityNotFound)
}

func (s *ServiceTestSuite) TestAuthenticateEntityByID_InactiveEntity() {
	e := testEntity("inactive-1")
	e.State = providers.EntityState("SUSPENDED")
	s.store.On("GetEntityWithCredentials", mock.Anything, e.ID).
		Return(&entityWithCredentials{Entity: e, SchemaCredentials: testCredentialsJSON()}, nil)

	_, err := s.svc.AuthenticateEntityByID(s.ctx, e.ID, map[string]interface{}{"password": "p"})
	s.ErrorIs(err, ErrEntityNotFound)
}

func (s *ServiceTestSuite) TestAuthenticateEntityByID_WrongCredentials() {
	storedCreds := testCredentialsJSON()
	e := testEntity("auth-fail-1")
	s.store.On("GetEntityWithCredentials", mock.Anything, e.ID).
		Return(&entityWithCredentials{Entity: e, SchemaCredentials: storedCreds}, nil)
	s.hashService.On("Verify", []byte("wrong"), mock.Anything).Return(false, nil)

	_, err := s.svc.AuthenticateEntityByID(s.ctx, e.ID, map[string]interface{}{"password": "wrong"})
	s.ErrorIs(err, ErrAuthenticationFailed)
}

func (s *ServiceTestSuite) TestAuthenticateEntityByID_VerifyError() {
	storedCreds := testCredentialsJSON()
	e := testEntity("auth-verify-err-1")
	s.store.On("GetEntityWithCredentials", mock.Anything, e.ID).
		Return(&entityWithCredentials{Entity: e, SchemaCredentials: storedCreds}, nil)
	s.hashService.On("Verify", []byte("password123"), mock.Anything).Return(false, s.testErr)

	_, err := s.svc.AuthenticateEntityByID(s.ctx, e.ID, map[string]interface{}{"password": "password123"})
	s.ErrorIs(err, ErrAuthenticationFailed)
}

func (s *ServiceTestSuite) TestAuthenticateEntity_DelegatesToByID() {
	id := "delegate-1"
	filters := map[string]interface{}{"username": "user1"}
	storedCreds := testCredentialsJSON()
	e := testEntity(id)

	s.store.On("IdentifyEntity", mock.Anything, filters).Return(&id, nil)
	s.store.On("GetEntityWithCredentials", mock.Anything, id).
		Return(&entityWithCredentials{Entity: e, SchemaCredentials: storedCreds}, nil)
	s.hashService.On("Verify", []byte("pass"), mock.Anything).Return(true, nil)

	result, err := s.svc.AuthenticateEntity(s.ctx, filters, map[string]interface{}{"password": "pass"})
	s.NoError(err)
	s.Equal(id, result.EntityID)
}

// --- SetGroupMembershipProvider / GetTransitiveEntityGroups ---

func (s *ServiceTestSuite) TestGetTransitiveEntityGroups_ProviderNil() {
	groups, err := s.svc.GetTransitiveEntityGroups(s.ctx, "user1")

	s.NoError(err)
	s.Empty(groups)
}

func (s *ServiceTestSuite) TestSetGroupMembershipProvider_DelegatesOnCall() {
	provider := NewGroupMembershipProviderMock(s.T())
	expected := []providers.EntityGroup{{ID: "grp1", Name: "Admins", OUID: "ou1"}}
	provider.On("GetTransitiveGroupsForEntity", s.ctx, "user1").Return(expected, nil).Once()

	s.svc.SetGroupMembershipProvider(provider)
	groups, err := s.svc.GetTransitiveEntityGroups(s.ctx, "user1")

	s.NoError(err)
	s.Equal(expected, groups)
}

func (s *ServiceTestSuite) TestGetTransitiveEntityGroups_ProviderError() {
	provider := NewGroupMembershipProviderMock(s.T())
	provider.On("GetTransitiveGroupsForEntity", s.ctx, "user1").Return(nil, s.testErr).Once()

	s.svc.SetGroupMembershipProvider(provider)
	_, err := s.svc.GetTransitiveEntityGroups(s.ctx, "user1")

	s.ErrorIs(err, s.testErr)
}

// A system-attribute blob the server cannot parse must fail the credential write rather than silently
// replacing the blob, which would drop the keys belonging to whichever service owns the entity.
func (s *ServiceTestSuite) TestSetCredentialUpdatedAt_CorruptBlobErrors() {
	_, err := setCredentialUpdatedAt(json.RawMessage(`not json`), time.Now().UTC())
	s.Error(err)
}

// An absent blob is normal for an entity that has never carried system attributes.
func (s *ServiceTestSuite) TestSetCredentialUpdatedAt_EmptyBlobStartsFresh() {
	marked, err := setCredentialUpdatedAt(nil, time.Date(2026, 8, 12, 10, 0, 0, 0, time.UTC))
	s.Require().NoError(err)

	var attrs map[string]interface{}
	s.Require().NoError(json.Unmarshal(marked, &attrs))
	s.Equal("2026-08-12T10:00:00Z", attrs[authnprovidercm.SystemAttrCredentialUpdatedAt])
}

// A service that rebuilds an entity's whole system-attribute blob, such as an application rename,
// must not drop the credential-change marker this package owns.
func (s *ServiceTestSuite) TestUpdateSystemAttributes_PreservesCredentialMarker() {
	e := testEntity("e-preserve")
	e.SystemAttributes = json.RawMessage(`{"name":"Old","credentialUpdatedAt":"2026-08-12T10:00:00Z"}`)
	s.store.On("GetEntity", mock.Anything, e.ID).Return(*e, nil)

	var written json.RawMessage
	s.store.On("UpdateSystemAttributes", mock.Anything, e.ID, mock.AnythingOfType("json.RawMessage")).
		Run(func(args mock.Arguments) { written, _ = args.Get(2).(json.RawMessage) }).Return(nil)

	s.NoError(s.svc.UpdateSystemAttributes(s.ctx, e.ID, json.RawMessage(`{"name":"New"}`)))

	var attrs map[string]interface{}
	s.Require().NoError(json.Unmarshal(written, &attrs))
	s.Equal("New", attrs["name"], "the caller's own keys are replaced")
	s.Equal("2026-08-12T10:00:00Z", attrs[authnprovidercm.SystemAttrCredentialUpdatedAt])
}

// UpdateEntity replaces the blob too, so it carries the marker across as well.
func (s *ServiceTestSuite) TestUpdateEntity_PreservesCredentialMarker() {
	stored := testEntity("e-preserve-2")
	stored.SystemAttributes = json.RawMessage(`{"credentialUpdatedAt":"2026-08-12T10:00:00Z"}`)
	s.store.On("GetEntity", mock.Anything, stored.ID).Return(*stored, nil)
	s.store.On("UpdateEntity", mock.Anything, mock.Anything).Return(nil)

	incoming := testEntity("e-preserve-2")
	incoming.SystemAttributes = json.RawMessage(`{"name":"Renamed"}`)
	_, err := s.svc.UpdateEntity(s.ctx, incoming.ID, incoming)
	s.Require().NoError(err)

	var attrs map[string]interface{}
	s.Require().NoError(json.Unmarshal(incoming.SystemAttributes, &attrs))
	s.Equal("Renamed", attrs["name"])
	s.Equal("2026-08-12T10:00:00Z", attrs[authnprovidercm.SystemAttrCredentialUpdatedAt])
}

// An entity with no marker recorded is written through untouched.
func (s *ServiceTestSuite) TestUpdateSystemAttributes_NoMarkerPassesThrough() {
	e := testEntity("e-nomarker")
	e.SystemAttributes = json.RawMessage(`{"name":"Old"}`)
	s.store.On("GetEntity", mock.Anything, e.ID).Return(*e, nil)

	var written json.RawMessage
	s.store.On("UpdateSystemAttributes", mock.Anything, e.ID, mock.AnythingOfType("json.RawMessage")).
		Run(func(args mock.Arguments) { written, _ = args.Get(2).(json.RawMessage) }).Return(nil)

	s.NoError(s.svc.UpdateSystemAttributes(s.ctx, e.ID, json.RawMessage(`{"name":"New"}`)))
	s.JSONEq(`{"name":"New"}`, string(written))
}

var syncTestSchema = []entitytype.AttributeInfo{
	{Attribute: "username"}, {Attribute: "email"}, {Attribute: "age", Type: entitytypemodel.TypeNumber},
	{Attribute: "verified", Type: entitytypemodel.TypeBoolean}, {Attribute: "tags", Type: entitytypemodel.TypeArray},
}

func (s *ServiceTestSuite) newSyncSvc() (
	*entityService, *entitytypemock.EntityTypeServiceInterfaceMock, *GroupMembershipProviderMock,
	*RoleMembershipProviderMock,
) {
	svc, ets := s.newSvcWithEntityType()
	groups := NewGroupMembershipProviderMock(s.T())
	roles := NewRoleMembershipProviderMock(s.T())
	svc.SetGroupMembershipProvider(groups)
	svc.SetRoleMembershipProvider(roles)
	return svc, ets, groups, roles
}

func syncTestUser(attributes string) providers.Entity {
	return providers.Entity{ID: "u1", Category: providers.EntityCategoryUser, Type: "employee",
		Attributes: json.RawMessage(attributes)}
}

// expectAttributeWrite stubs the schema lookups and the store write UpdateAttributes performs for
// written.
func (s *ServiceTestSuite) expectAttributeWrite(ets *entitytypemock.EntityTypeServiceInterfaceMock, written string) {
	ets.On("GetAttributes", mock.Anything, mock.Anything, "employee",
		entitytype.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).Return(syncTestSchema, nil)
	ets.On("GetAttributes", mock.Anything, mock.Anything, "employee",
		entitytype.AttributeFilter{AllowCredential: true}).
		Return([]entitytype.AttributeInfo{}, nil)
	ets.On("ValidateEntity", mock.Anything, mock.Anything, "employee", mock.Anything, true).Return(true, nil)
	ets.On("ValidateEntityUniqueness", mock.Anything, mock.Anything, "employee", mock.Anything, mock.Anything).
		Return(true, nil)
	s.store.On("UpdateAttributes", mock.Anything, "u1", mock.MatchedBy(func(got json.RawMessage) bool {
		return s.JSONEq(written, string(got))
	})).Return(nil).Once()
}

func (s *ServiceTestSuite) expectSchema(ets *entitytypemock.EntityTypeServiceInterfaceMock) {
	ets.On("GetAttributes", mock.Anything, mock.Anything, "employee",
		entitytype.AttributeFilter{AllowNonCredential: true}).Return(syncTestSchema, nil).Once()
}

func (s *ServiceTestSuite) TestSyncFederatedEntity_WritesChangedAttributesGroupsAndRoles() {
	svc, ets, groups, roles := s.newSyncSvc()
	s.store.On("GetEntity", mock.Anything, "u1").
		Return(syncTestUser(`{"username":"local","email":"old@example.com","age":30}`), nil)
	s.expectSchema(ets)
	s.expectAttributeWrite(ets,
		`{"username":"local","email":"new@example.com","age":30,"verified":true,"tags":["a"]}`)
	groups.On("ReplaceEntityGroups", mock.Anything, "u1", providers.EntityCategoryUser, []string{"g1"},
		[]string{"g2"}).Return(nil).Once()
	roles.On("ReplaceEntityRoles", mock.Anything, "u1", providers.EntityCategoryUser, []string{},
		[]string{"r2"}).Return(nil).Once()

	written, err := svc.SyncFederatedEntity(s.ctx, "u1", providers.FederatedEntitySync{
		AttributesByType: map[string]map[string]interface{}{
			"employee": {
				"email": "new@example.com", "age": "30", "verified": "true", "tags": []interface{}{"a"},
				"undeclared": "x", "username": "",
			},
			"contractor": {"email": "contractor@example.com", "username": "contractor"},
		},
		Groups: &providers.MembershipSync{IDs: []string{"g1"}, RetainIDs: []string{"g2"}},
		Roles:  &providers.MembershipSync{IDs: []string{}, RetainIDs: []string{"r2"}},
	})
	s.NoError(err)
	s.Equal(map[string]interface{}{
		"email": "new@example.com", "verified": true, "tags": []interface{}{"a"},
	}, written)
}

func (s *ServiceTestSuite) TestSyncFederatedEntity_UnchangedAttributesWriteNothing() {
	svc, ets, _, _ := s.newSyncSvc()
	s.store.On("GetEntity", mock.Anything, "u1").Return(syncTestUser(`{"email":"same@example.com","age":30}`), nil)
	s.expectSchema(ets)

	written, err := svc.SyncFederatedEntity(s.ctx, "u1", providers.FederatedEntitySync{
		AttributesByType: map[string]map[string]interface{}{
			"employee": {"email": "same@example.com", "age": 30},
		},
	})
	s.NoError(err)
	s.Nil(written)
	s.store.AssertNotCalled(s.T(), "UpdateAttributes", mock.Anything, mock.Anything, mock.Anything)
}

// An entity whose user type has no entry keeps its attributes, even when another type's values were
// received.
func (s *ServiceTestSuite) TestSyncFederatedEntity_OtherUserTypeWritesNothing() {
	svc, _, _, _ := s.newSyncSvc()
	s.store.On("GetEntity", mock.Anything, "u1").Return(syncTestUser(`{"email":"old@example.com"}`), nil)

	_, err := svc.SyncFederatedEntity(s.ctx, "u1", providers.FederatedEntitySync{
		AttributesByType: map[string]map[string]interface{}{"contractor": {"email": "new@example.com"}},
	})
	s.NoError(err)
	s.store.AssertNotCalled(s.T(), "UpdateAttributes", mock.Anything, mock.Anything, mock.Anything)
}

func (s *ServiceTestSuite) TestSyncFederatedEntity_ReadOnlyEntityKeepsAttributes() {
	svc, _, groups, _ := s.newSyncSvc()
	user := syncTestUser(`{"email":"old@example.com"}`)
	user.IsReadOnly = true
	s.store.On("GetEntity", mock.Anything, "u1").Return(user, nil)
	groups.On("ReplaceEntityGroups", mock.Anything, "u1", providers.EntityCategoryUser, []string{"g1"}, []string(nil)).
		Return(nil).Once()

	written, err := svc.SyncFederatedEntity(s.ctx, "u1", providers.FederatedEntitySync{
		AttributesByType: map[string]map[string]interface{}{"employee": {"email": "new@example.com"}},
		Groups:           &providers.MembershipSync{IDs: []string{"g1"}},
	})
	s.NoError(err)
	s.Nil(written)
}

func (s *ServiceTestSuite) TestSyncFederatedEntity_RejectedWriteIsMarked() {
	svc, _, groups, roles := s.newSyncSvc()
	s.store.On("GetEntity", mock.Anything, "u1").Return(syncTestUser(`{}`), nil)
	groups.On("ReplaceEntityGroups", mock.Anything, "u1", providers.EntityCategoryUser, []string{"g1"}, []string(nil)).
		Return(nil).Once()
	roles.On("ReplaceEntityRoles", mock.Anything, "u1", providers.EntityCategoryUser, []string{"r1"}, []string(nil)).
		Return(&tidcommon.ErrorUnauthorized).Once()

	_, err := svc.SyncFederatedEntity(s.ctx, "u1",
		providers.FederatedEntitySync{
			Groups: &providers.MembershipSync{IDs: []string{"g1"}},
			Roles:  &providers.MembershipSync{IDs: []string{"r1"}},
		})
	s.ErrorIs(err, ErrSyncRejected)
}

func (s *ServiceTestSuite) TestSyncFederatedEntity_ServerErrorIsNotMarked() {
	svc, _, groups, _ := s.newSyncSvc()
	s.store.On("GetEntity", mock.Anything, "u1").Return(syncTestUser(`{}`), nil)
	groups.On("ReplaceEntityGroups", mock.Anything, "u1", providers.EntityCategoryUser, []string{"g1"}, []string(nil)).
		Return(&tidcommon.InternalServerError).Once()

	_, err := svc.SyncFederatedEntity(s.ctx, "u1",
		providers.FederatedEntitySync{Groups: &providers.MembershipSync{IDs: []string{"g1"}}})
	s.Error(err)
	s.NotErrorIs(err, ErrSyncRejected)
}

func (s *ServiceTestSuite) TestSyncFederatedEntity_EntityNotFound() {
	svc, _, _, _ := s.newSyncSvc()
	s.store.On("GetEntity", mock.Anything, "u1").Return(providers.Entity{}, ErrEntityNotFound)

	_, err := svc.SyncFederatedEntity(s.ctx, "u1", providers.FederatedEntitySync{Groups: &providers.MembershipSync{}})
	s.ErrorIs(err, ErrEntityNotFound)
}

func (s *ServiceTestSuite) TestSyncFederatedEntity_SchemaLookupFails() {
	svc, ets, _, _ := s.newSyncSvc()
	s.store.On("GetEntity", mock.Anything, "u1").Return(syncTestUser(`{}`), nil)
	ets.On("GetAttributes", mock.Anything, mock.Anything, "employee",
		entitytype.AttributeFilter{AllowNonCredential: true}).Return(nil, &tidcommon.InternalServerError)

	_, err := svc.SyncFederatedEntity(s.ctx, "u1",
		providers.FederatedEntitySync{
			AttributesByType: map[string]map[string]interface{}{"employee": {"email": "a@example.com"}},
		})
	s.ErrorContains(err, "failed to get schema attributes")
}

func (s *ServiceTestSuite) TestSyncFederatedEntity_NoMembershipProviderRegistered() {
	s.store.On("GetEntity", mock.Anything, "u1").Return(syncTestUser(`{}`), nil)

	_, err := s.svc.SyncFederatedEntity(s.ctx, "u1", providers.FederatedEntitySync{Groups: &providers.MembershipSync{}})
	s.Error(err)
	_, err = s.svc.SyncFederatedEntity(s.ctx, "u1", providers.FederatedEntitySync{Roles: &providers.MembershipSync{}})
	s.Error(err)
}

// --- Legacy HTML-escaped credentials ---

func legacyCredentialsJSON() json.RawMessage {
	return json.RawMessage(`{"password":[{` +
		`"value":"legacyhash","storageAlgo":"PBKDF2",` +
		`"storageAlgoParams":{"salt":"legacysalt","iterations":1,"keySize":32}}],` +
		`"pin":[{"value":"pinhash","storageAlgo":"PBKDF2",` +
		`"storageAlgoParams":{"salt":"pinsalt","iterations":1,"keySize":32}}]}`)
}

func (s *ServiceTestSuite) TestAuthenticateEntityByID_LegacyEncodedPassword_MigratesToRawHash() {
	e := testEntity("legacy-1")
	// Read once for sign-in only: the migration writes against the verified credentials, not a re-read.
	s.store.On("GetEntityWithCredentials", mock.Anything, e.ID).
		Return(&entityWithCredentials{Entity: e, SchemaCredentials: legacyCredentialsJSON()}, nil).Once()
	s.hashService.On("Verify", []byte(`a'b"c&d<e>f`), mock.Anything).Return(false, nil).Once()
	s.hashService.On("Verify", []byte("a&#39;b&#34;c&amp;d&lt;e&gt;f"), mock.Anything).Return(true, nil).Once()

	var written json.RawMessage
	s.store.On("UpdateCredentialsIfUnchanged", mock.Anything, e.ID, legacyCredentialsJSON(), mock.Anything).
		Run(func(args mock.Arguments) {
			written, _ = args.Get(3).(json.RawMessage)
		}).Return(true, nil).Once()

	result, err := s.svc.AuthenticateEntityByID(s.ctx, e.ID, map[string]interface{}{"password": `a'b"c&d<e>f`})
	s.NoError(err)
	s.Equal(e.ID, result.EntityID)

	var creds map[string][]StoredCredential
	s.Require().NoError(json.Unmarshal(written, &creds))
	s.Require().Len(creds["password"], 1)
	s.Equal("testhash", creds["password"][0].Value)
	s.Equal("testsalt", creds["password"][0].StorageAlgoParams.Salt)
	s.Require().Len(creds["pin"], 1)
	s.Equal("pinhash", creds["pin"][0].Value, "other credential types must be preserved")
	s.hashService.AssertCalled(s.T(), "Generate", []byte(`a'b"c&d<e>f`))
	// A rehash is not a credential change, so outstanding tokens must stay valid.
	s.store.AssertNotCalled(s.T(), "UpdateSystemAttributes", mock.Anything, mock.Anything, mock.Anything)
}

func (s *ServiceTestSuite) TestAuthenticateEntityByID_LegacyEncodedPassword_MigrationFailureStillAuthenticates() {
	e := testEntity("legacy-2")
	s.store.On("GetEntityWithCredentials", mock.Anything, e.ID).
		Return(&entityWithCredentials{Entity: e, SchemaCredentials: legacyCredentialsJSON()}, nil)
	s.hashService.On("Verify", []byte("it's"), mock.Anything).Return(false, nil).Once()
	s.hashService.On("Verify", []byte("it&#39;s"), mock.Anything).Return(true, nil).Once()
	s.store.On("UpdateCredentialsIfUnchanged", mock.Anything, e.ID, mock.Anything, mock.Anything).
		Return(false, s.testErr).Once()

	result, err := s.svc.AuthenticateEntityByID(s.ctx, e.ID, map[string]interface{}{"password": "it's"})
	s.NoError(err)
	s.Equal(e.ID, result.EntityID)
}

// The credentials changed since they were verified (for example on another node, or a stale cached
// copy was verified), so the conditional write updates nothing and sign-in still succeeds.
func (s *ServiceTestSuite) TestAuthenticateEntityByID_LegacyEncodedPassword_SkipsWhenCredentialsChanged() {
	e := testEntity("legacy-3")
	s.store.On("GetEntityWithCredentials", mock.Anything, e.ID).
		Return(&entityWithCredentials{Entity: e, SchemaCredentials: legacyCredentialsJSON()}, nil).Once()
	s.hashService.On("Verify", []byte("it's"), mock.Anything).Return(false, nil).Once()
	s.hashService.On("Verify", []byte("it&#39;s"), mock.Anything).Return(true, nil).Once()
	s.store.On("UpdateCredentialsIfUnchanged", mock.Anything, e.ID, legacyCredentialsJSON(), mock.Anything).
		Return(false, nil).Once()

	result, err := s.svc.AuthenticateEntityByID(s.ctx, e.ID, map[string]interface{}{"password": "it's"})
	s.NoError(err)
	s.Equal(e.ID, result.EntityID)
	s.store.AssertNotCalled(s.T(), "UpdateCredentials", mock.Anything, mock.Anything, mock.Anything)
}

func (s *ServiceTestSuite) TestAuthenticateEntityByID_LegacyEncodedPassword_WrongPassword() {
	e := testEntity("legacy-4")
	s.store.On("GetEntityWithCredentials", mock.Anything, e.ID).
		Return(&entityWithCredentials{Entity: e, SchemaCredentials: legacyCredentialsJSON()}, nil)
	s.hashService.On("Verify", []byte("wrong's"), mock.Anything).Return(false, nil).Once()
	s.hashService.On("Verify", []byte("wrong&#39;s"), mock.Anything).Return(false, nil).Once()

	_, err := s.svc.AuthenticateEntityByID(s.ctx, e.ID, map[string]interface{}{"password": "wrong's"})
	s.ErrorIs(err, ErrAuthenticationFailed)
	s.store.AssertNotCalled(s.T(), "UpdateCredentialsIfUnchanged",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func (s *ServiceTestSuite) TestAuthenticateEntityByID_NoEscapableCharacters_NoLegacyCheck() {
	e := testEntity("legacy-5")
	s.store.On("GetEntityWithCredentials", mock.Anything, e.ID).
		Return(&entityWithCredentials{Entity: e, SchemaCredentials: legacyCredentialsJSON()}, nil)
	s.hashService.On("Verify", []byte("plain-password"), mock.Anything).Return(false, nil).Once()

	_, err := s.svc.AuthenticateEntityByID(s.ctx, e.ID, map[string]interface{}{"password": "plain-password"})
	s.ErrorIs(err, ErrAuthenticationFailed)
	s.hashService.AssertNumberOfCalls(s.T(), "Verify", 1)
}

func (s *ServiceTestSuite) TestAuthenticateEntityByID_ReadOnlyEntity_NoLegacyCheck() {
	e := testEntity("legacy-6")
	e.IsReadOnly = true
	s.store.On("GetEntityWithCredentials", mock.Anything, e.ID).
		Return(&entityWithCredentials{Entity: e, SchemaCredentials: legacyCredentialsJSON()}, nil)
	s.hashService.On("Verify", []byte("it's"), mock.Anything).Return(false, nil).Once()

	_, err := s.svc.AuthenticateEntityByID(s.ctx, e.ID, map[string]interface{}{"password": "it's"})
	s.ErrorIs(err, ErrAuthenticationFailed)
	s.hashService.AssertNumberOfCalls(s.T(), "Verify", 1)
}

func (s *ServiceTestSuite) TestAuthenticateEntityByID_SystemCredential_NoLegacyCheck() {
	e := testEntity("legacy-7")
	systemCreds := json.RawMessage(`{"clientSecret":[{"value":"legacyhash","storageAlgo":"PBKDF2",` +
		`"storageAlgoParams":{"salt":"s","iterations":1,"keySize":32}}]}`)
	s.store.On("GetEntityWithCredentials", mock.Anything, e.ID).
		Return(&entityWithCredentials{Entity: e, SystemCredentials: systemCreds}, nil)
	s.hashService.On("Verify", []byte("it's"), mock.Anything).Return(false, nil).Once()

	_, err := s.svc.AuthenticateEntityByID(s.ctx, e.ID, map[string]interface{}{"clientSecret": "it's"})
	s.ErrorIs(err, ErrAuthenticationFailed)
	s.hashService.AssertNumberOfCalls(s.T(), "Verify", 1)
}

func (s *ServiceTestSuite) TestAuthenticateEntityByID_InvalidSchemaCredentials() {
	e := testEntity("bad-schema-creds")
	s.store.On("GetEntityWithCredentials", mock.Anything, e.ID).
		Return(&entityWithCredentials{Entity: e, SchemaCredentials: json.RawMessage(`not-json`)}, nil)

	_, err := s.svc.AuthenticateEntityByID(s.ctx, e.ID, map[string]interface{}{"password": "p"})
	s.Error(err)
	s.NotErrorIs(err, ErrAuthenticationFailed)
}

func (s *ServiceTestSuite) TestAuthenticateEntityByID_InvalidSystemCredentials() {
	e := testEntity("bad-system-creds")
	s.store.On("GetEntityWithCredentials", mock.Anything, e.ID).
		Return(&entityWithCredentials{Entity: e, SystemCredentials: json.RawMessage(`not-json`)}, nil)

	_, err := s.svc.AuthenticateEntityByID(s.ctx, e.ID, map[string]interface{}{"clientSecret": "p"})
	s.Error(err)
	s.NotErrorIs(err, ErrAuthenticationFailed)
}

func (s *ServiceTestSuite) TestAuthenticateEntityByID_NoStoredCredentials() {
	e := testEntity("no-stored-creds")
	s.store.On("GetEntityWithCredentials", mock.Anything, e.ID).
		Return(&entityWithCredentials{Entity: e}, nil)

	_, err := s.svc.AuthenticateEntityByID(s.ctx, e.ID, map[string]interface{}{"password": "p"})
	s.ErrorIs(err, ErrAuthenticationFailed)
}

func (s *ServiceTestSuite) TestAuthenticateEntityByID_NoProvidedCredentialIsStored() {
	e := testEntity("unmatched-cred-type")
	s.store.On("GetEntityWithCredentials", mock.Anything, e.ID).
		Return(&entityWithCredentials{Entity: e, SchemaCredentials: testCredentialsJSON()}, nil)

	_, err := s.svc.AuthenticateEntityByID(s.ctx, e.ID, map[string]interface{}{"pin": "1234", "password": ""})
	s.ErrorIs(err, ErrAuthenticationFailed)
	s.hashService.AssertNotCalled(s.T(), "Verify", mock.Anything, mock.Anything)
}

// A failure to hash the raw value skips the migration without failing the sign-in.
func (s *ServiceTestSuite) TestAuthenticateEntityByID_LegacyEncodedPassword_RehashFailureStillAuthenticates() {
	hashService := hashmock.NewHashServiceInterfaceMock(s.T())
	svc := newEntityService(s.store, hashService, nil, nil, transaction.NewNoOpTransactioner())
	e := testEntity("legacy-8")
	s.store.On("GetEntityWithCredentials", mock.Anything, e.ID).
		Return(&entityWithCredentials{Entity: e, SchemaCredentials: legacyCredentialsJSON()}, nil).Once()
	hashService.On("Verify", []byte("it's"), mock.Anything).Return(false, nil).Once()
	hashService.On("Verify", []byte("it&#39;s"), mock.Anything).Return(true, nil).Once()
	hashService.On("Generate", []byte("it's")).Return(cryptolib.Credential{}, s.testErr).Once()

	result, err := svc.AuthenticateEntityByID(s.ctx, e.ID, map[string]interface{}{"password": "it's"})
	s.NoError(err)
	s.Equal(e.ID, result.EntityID)
	s.store.AssertNotCalled(s.T(), "UpdateCredentialsIfUnchanged",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// legacyIdentifierEntity returns an entity whose username the flow API stored HTML-escaped.
func legacyIdentifierEntity(id string) *providers.Entity {
	e := testEntity(id)
	e.Attributes = json.RawMessage(`{"username":"o&#39;brien","given_name":"O&#39;Brien"}`)
	return e
}

// mockLegacyIdentifierSignIn sets up a sign-in that finds the entity by its escaped username.
func (s *ServiceTestSuite) mockLegacyIdentifierSignIn(e *providers.Entity) {
	s.store.On("IdentifyEntity", mock.Anything, map[string]interface{}{"username": "o'brien"}).
		Return(nil, ErrEntityNotFound).Once()
	s.store.On("IdentifyEntity", mock.Anything, map[string]interface{}{"username": "o&#39;brien"}).
		Return(&e.ID, nil).Once()
	s.store.On("GetEntityWithCredentials", mock.Anything, e.ID).
		Return(&entityWithCredentials{Entity: e, SchemaCredentials: testCredentialsJSON()}, nil)
	s.hashService.On("Verify", []byte("pass"), mock.Anything).Return(true, nil)
}

func (s *ServiceTestSuite) signInWithLegacyIdentifier() (*AuthenticateResult, error) {
	return s.svc.AuthenticateEntity(s.ctx,
		map[string]interface{}{"username": "o'brien"}, map[string]interface{}{"password": "pass"})
}

func (s *ServiceTestSuite) TestAuthenticateEntity_LegacyEncodedIdentifier_Migrates() {
	e := legacyIdentifierEntity("legacy-ident-1")
	s.mockLegacyIdentifierSignIn(e)
	s.store.On("GetEntity", mock.Anything, e.ID).Return(*e, nil)
	s.store.On("IdentifyEntity", mock.Anything, map[string]interface{}{"username": "o'brien"}).
		Return(nil, ErrEntityNotFound).Once()
	s.store.On("UpdateAttributesIfUnchanged", mock.Anything, e.ID, e.Attributes,
		mock.MatchedBy(func(attrs json.RawMessage) bool {
			var got map[string]interface{}
			return json.Unmarshal(attrs, &got) == nil && got["username"] == "o'brien" &&
				got["given_name"] == "O&#39;Brien"
		})).Return(true, nil).Once()

	result, err := s.signInWithLegacyIdentifier()
	s.NoError(err)
	s.Equal(e.ID, result.EntityID)
}

func (s *ServiceTestSuite) TestAuthenticateEntity_LegacyEncodedIdentifier_SkipsWhenRawValueInUse() {
	for _, lookupErr := range []error{nil, ErrAmbiguousEntity} {
		s.SetupTest()
		e := legacyIdentifierEntity("legacy-ident-2")
		otherID := "other-id"
		s.mockLegacyIdentifierSignIn(e)
		s.store.On("GetEntity", mock.Anything, e.ID).Return(*e, nil)
		if lookupErr == nil {
			s.store.On("IdentifyEntity", mock.Anything, map[string]interface{}{"username": "o'brien"}).
				Return(&otherID, nil).Once()
		} else {
			s.store.On("IdentifyEntity", mock.Anything, map[string]interface{}{"username": "o'brien"}).
				Return(nil, lookupErr).Once()
		}

		result, err := s.signInWithLegacyIdentifier()
		s.NoError(err)
		s.Equal(e.ID, result.EntityID)
		s.store.AssertNotCalled(s.T(), "UpdateAttributesIfUnchanged", mock.Anything, mock.Anything,
			mock.Anything, mock.Anything)
	}
}

func (s *ServiceTestSuite) TestAuthenticateEntity_LegacyEncodedIdentifier_LookupErrorSkipsMigration() {
	e := legacyIdentifierEntity("legacy-ident-3")
	s.mockLegacyIdentifierSignIn(e)
	s.store.On("GetEntity", mock.Anything, e.ID).Return(*e, nil)
	s.store.On("IdentifyEntity", mock.Anything, map[string]interface{}{"username": "o'brien"}).
		Return(nil, s.testErr).Once()

	result, err := s.signInWithLegacyIdentifier()
	s.NoError(err)
	s.Equal(e.ID, result.EntityID)
	s.store.AssertNotCalled(s.T(), "UpdateAttributesIfUnchanged", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything)
}

// A failed or skipped migration does not affect the sign-in.
func (s *ServiceTestSuite) TestAuthenticateEntity_LegacyEncodedIdentifier_UpdateNotAppliedStillAuthenticates() {
	for _, updateErr := range []error{nil, errors.New("update failed")} {
		s.SetupTest()
		e := legacyIdentifierEntity("legacy-ident-4")
		s.mockLegacyIdentifierSignIn(e)
		s.store.On("GetEntity", mock.Anything, e.ID).Return(*e, nil)
		s.store.On("IdentifyEntity", mock.Anything, map[string]interface{}{"username": "o'brien"}).
			Return(nil, ErrEntityNotFound).Once()
		s.store.On("UpdateAttributesIfUnchanged", mock.Anything, e.ID, e.Attributes, mock.Anything).
			Return(false, updateErr).Once()

		result, err := s.signInWithLegacyIdentifier()
		s.NoError(err)
		s.Equal(e.ID, result.EntityID)
	}
}

func (s *ServiceTestSuite) TestAuthenticateEntity_LegacyEncodedIdentifier_NoMigrationNeeded() {
	readOnly := legacyIdentifierEntity("legacy-ident-5")
	readOnly.IsReadOnly = true
	invalidAttrs := legacyIdentifierEntity("legacy-ident-5")
	invalidAttrs.Attributes = json.RawMessage(`not json`)
	alreadyRaw := legacyIdentifierEntity("legacy-ident-5")
	alreadyRaw.Attributes = json.RawMessage(`{"username":"o'brien"}`)

	for _, stored := range []*providers.Entity{readOnly, invalidAttrs, alreadyRaw} {
		s.SetupTest()
		e := legacyIdentifierEntity("legacy-ident-5")
		s.mockLegacyIdentifierSignIn(e)
		s.store.On("GetEntity", mock.Anything, e.ID).Return(*stored, nil)

		result, err := s.signInWithLegacyIdentifier()
		s.NoError(err)
		s.Equal(e.ID, result.EntityID)
		s.store.AssertNotCalled(s.T(), "UpdateAttributesIfUnchanged", mock.Anything, mock.Anything,
			mock.Anything, mock.Anything)
	}
}

func (s *ServiceTestSuite) TestAuthenticateEntity_LegacyEncodedIdentifier_GetEntityErrorStillAuthenticates() {
	e := legacyIdentifierEntity("legacy-ident-6")
	s.mockLegacyIdentifierSignIn(e)
	s.store.On("GetEntity", mock.Anything, e.ID).Return(providers.Entity{}, s.testErr)

	result, err := s.signInWithLegacyIdentifier()
	s.NoError(err)
	s.Equal(e.ID, result.EntityID)
}

// A failed sign-in does not migrate the identifier.
func (s *ServiceTestSuite) TestAuthenticateEntity_LegacyEncodedIdentifier_WrongPasswordNoMigration() {
	e := legacyIdentifierEntity("legacy-ident-7")
	s.store.On("IdentifyEntity", mock.Anything, map[string]interface{}{"username": "o'brien"}).
		Return(nil, ErrEntityNotFound).Once()
	s.store.On("IdentifyEntity", mock.Anything, map[string]interface{}{"username": "o&#39;brien"}).
		Return(&e.ID, nil).Once()
	s.store.On("GetEntityWithCredentials", mock.Anything, e.ID).
		Return(&entityWithCredentials{Entity: e, SchemaCredentials: testCredentialsJSON()}, nil)
	s.hashService.On("Verify", mock.Anything, mock.Anything).Return(false, nil)

	_, err := s.signInWithLegacyIdentifier()
	s.ErrorIs(err, ErrAuthenticationFailed)
	s.store.AssertNotCalled(s.T(), "GetEntity", mock.Anything, mock.Anything)
}

// An error from the escaped lookup is returned.
func (s *ServiceTestSuite) TestIdentifyEntity_EscapedLookupError() {
	s.store.On("IdentifyEntity", mock.Anything, map[string]interface{}{"username": "o'brien"}).
		Return(nil, ErrEntityNotFound).Once()
	s.store.On("IdentifyEntity", mock.Anything, map[string]interface{}{"username": "o&#39;brien"}).
		Return(nil, s.testErr).Once()

	_, err := s.svc.IdentifyEntity(s.ctx, map[string]interface{}{"username": "o'brien"})
	s.ErrorIs(err, s.testErr)
}

// Any identifier the entity signed in with is migrated, not only the username.
func (s *ServiceTestSuite) TestAuthenticateEntity_LegacyEncodedCustomIdentifier_Migrates() {
	e := testEntity("legacy-ident-8")
	e.Attributes = json.RawMessage(`{"employeeId":"A&amp;B-01","given_name":"O&#39;Brien"}`)
	identifiers := map[string]interface{}{"employeeId": "A&B-01"}
	s.store.On("IdentifyEntity", mock.Anything, identifiers).Return(nil, ErrEntityNotFound).Twice()
	s.store.On("IdentifyEntity", mock.Anything, map[string]interface{}{"employeeId": "A&amp;B-01"}).
		Return(&e.ID, nil).Once()
	s.store.On("GetEntityWithCredentials", mock.Anything, e.ID).
		Return(&entityWithCredentials{Entity: e, SchemaCredentials: testCredentialsJSON()}, nil)
	s.hashService.On("Verify", []byte("pass"), mock.Anything).Return(true, nil)
	s.store.On("GetEntity", mock.Anything, e.ID).Return(*e, nil)
	s.store.On("UpdateAttributesIfUnchanged", mock.Anything, e.ID, e.Attributes,
		mock.MatchedBy(func(attrs json.RawMessage) bool {
			var got map[string]interface{}
			return json.Unmarshal(attrs, &got) == nil && got["employeeId"] == "A&B-01" &&
				got["given_name"] == "O&#39;Brien"
		})).Return(true, nil).Once()

	result, err := s.svc.AuthenticateEntity(s.ctx, identifiers, map[string]interface{}{"password": "pass"})
	s.NoError(err)
	s.Equal(e.ID, result.EntityID)
}
