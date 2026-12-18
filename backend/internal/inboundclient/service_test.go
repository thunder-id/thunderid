// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package inboundclient

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/cert"
	"github.com/thunder-id/thunderid/internal/cimd"
	"github.com/thunder-id/thunderid/internal/entityprovider"
	entitytypepkg "github.com/thunder-id/thunderid/internal/entitytype"
	entitytypemodel "github.com/thunder-id/thunderid/internal/entitytype/model"
	flowcommon "github.com/thunder-id/thunderid/internal/flow/common"
	flowmgt "github.com/thunder-id/thunderid/internal/flow/mgt"
	inboundmodel "github.com/thunder-id/thunderid/internal/inboundclient/model"
	"github.com/thunder-id/thunderid/internal/sharing"
	sysconfig "github.com/thunder-id/thunderid/internal/system/config"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	syscontext "github.com/thunder-id/thunderid/internal/system/context"
	joseconfig "github.com/thunder-id/thunderid/internal/system/jose/config"
	"github.com/thunder-id/thunderid/internal/system/jose/jwe"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/resourcedependency"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/system/transaction"
	"github.com/thunder-id/thunderid/tests/mocks/certmock"
	"github.com/thunder-id/thunderid/tests/mocks/cimdmock"
	"github.com/thunder-id/thunderid/tests/mocks/crypto/cryptomock"
	"github.com/thunder-id/thunderid/tests/mocks/design/layoutmock"
	"github.com/thunder-id/thunderid/tests/mocks/design/thememock"
	"github.com/thunder-id/thunderid/tests/mocks/entityprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/entitytypemock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/flowmgtmock"
	"github.com/thunder-id/thunderid/tests/mocks/sharingmock"
)

type InboundClientServiceTestSuite struct {
	suite.Suite
	cryptoMock *cryptomock.RuntimeCryptoProviderMock
	jweService jwe.JWEServiceInterface
}

func TestInboundClientServiceTestSuite(t *testing.T) {
	suite.Run(t, new(InboundClientServiceTestSuite))
}

func (suite *InboundClientServiceTestSuite) SetupTest() {
	sysconfig.ResetServerRuntime()
	suite.Require().NoError(sysconfig.InitializeServerRuntime("/tmp/test", &sysconfig.Config{}))

	suite.cryptoMock = cryptomock.NewRuntimeCryptoProviderMock(suite.T())
	suite.cryptoMock.EXPECT().GetSupportedSigningAlgorithms().Return([]string{
		"RS256", "RS512", "PS256", "ES256", "ES384", "ES512", "EdDSA", "ML-DSA-44", "ML-DSA-65", "ML-DSA-87",
	}).Maybe()
	// Mirrors the default two-key deployment: signing algorithms derive from the configured keys,
	// which is narrower than what the crypto provider can compute.
	suite.cryptoMock.EXPECT().GetPublicKeys(mock.Anything, providers.PublicKeyFilter{}).Return(
		[]providers.PublicKeyInfo{
			{KeyID: "default-key", Algorithm: "RS256"},
			{KeyID: "ecdsa-key", Algorithm: "ES256"},
		}, nil).Maybe()
	suite.cryptoMock.EXPECT().GetSupportedEncryptionAlgorithms().Return([]string{
		"RSA-OAEP", "RSA-OAEP-256", "ECDH-ES", "ECDH-ES+A128KW", "ECDH-ES+A192KW", "ECDH-ES+A256KW",
	}).Maybe()
	suite.jweService, _ = jwe.Initialize(suite.cryptoMock, joseconfig.Config{})
}

// noopCIMDService accepts every OAuth profile, for tests that don't exercise the CIMD rules.
type noopCIMDService struct{ cimd.CIMDServiceInterface }

func (noopCIMDService) ValidateOAuthProfile(string, *providers.OAuthProfile, bool, string,
	*providers.OAuthProfile) *tidcommon.ServiceError {
	return nil
}

func newServiceForTest(store inboundClientStoreInterface) InboundClientServiceInterface {
	return newInboundClientService(store, transaction.NewNoOpTransactioner(),
		nil, nil, nil, nil, nil, nil, nil, nil, noopCIMDService{}, nil, nil)
}

func newServiceWithCert(certService cert.CertificateServiceInterface) *inboundClientService {
	svc := newInboundClientService(
		nil, transaction.NewNoOpTransactioner(), certService, nil, nil, nil, nil, nil, nil, nil,
		noopCIMDService{}, nil, nil,
	)
	return svc
}

func newServiceWithEntityType(et entitytypepkg.EntityTypeServiceInterface) *inboundClientService {
	svc := newInboundClientService(
		nil, transaction.NewNoOpTransactioner(), nil, nil, nil, nil, nil, et, nil, nil, noopCIMDService{}, nil, nil,
	)
	return svc
}

// userAttrProfile builds an OAuth profile with the three user attribute allow-lists populated.
func userAttrProfile(access, id, userinfo []string) *providers.OAuthProfile {
	return &providers.OAuthProfile{
		Token: &providers.OAuthTokenConfig{
			AccessToken: &providers.AccessTokenConfig{
				UserConfig: &providers.AccessTokenSubConfig{Attributes: access},
			},
			IDToken: &providers.IDTokenConfig{UserAttributes: id},
		},
		UserInfo: &providers.UserInfoConfig{UserAttributes: userinfo},
	}
}

func validInboundClient() inboundmodel.InboundClient {
	return inboundmodel.InboundClient{
		ID:                        "p1",
		AuthFlowID:                "flow-1",
		RegistrationFlowID:        "reg-1",
		IsRegistrationFlowEnabled: true,
	}
}

func ptrInboundClient() *inboundmodel.InboundClient {
	c := validInboundClient()
	return &c
}

func validOAuthProfile() *providers.OAuthProfile {
	return &providers.OAuthProfile{
		RedirectURIs:            []string{"https://app.example.com/cb"},
		GrantTypes:              []string{"authorization_code"},
		ResponseTypes:           []string{"code"},
		TokenEndpointAuthMethod: "client_secret_basic",
	}
}

func validOAuthProfileData() *providers.OAuthProfile {
	return &providers.OAuthProfile{
		RedirectURIs:            []string{"https://app.example.com/cb"},
		GrantTypes:              []string{"authorization_code"},
		ResponseTypes:           []string{"code"},
		TokenEndpointAuthMethod: "client_secret_basic",
	}
}

// ----- Inbound client CRUD -----

func (suite *InboundClientServiceTestSuite) TestCreateInboundClient_RunsValidationBeforePersist() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(false)
	svc := newServiceForTest(store)

	p := validOAuthProfile()
	p.GrantTypes = []string{"not_a_real_grant"}

	err := svc.CreateInboundClient(context.Background(), ptrInboundClient(), p, false)

	assert.ErrorIs(suite.T(), err, ErrOAuthInvalidGrantType)
}

func (suite *InboundClientServiceTestSuite) TestCreateInboundClient_PersistsBoth() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(false)
	store.EXPECT().CreateInboundClient(mock.Anything, mock.Anything).Return(nil)
	store.EXPECT().CreateOAuthProfile(mock.Anything, "p1", mock.Anything).Return(nil)

	svc := newServiceForTest(store)
	err := svc.CreateInboundClient(context.Background(), ptrInboundClient(),
		validOAuthProfile(), true)

	assert.NoError(suite.T(), err)
}

func (suite *InboundClientServiceTestSuite) TestCreateInboundClient_SeedsDefaultsWhenNoScopeClaimsSent() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(false)
	store.EXPECT().CreateInboundClient(mock.Anything, mock.Anything).Return(nil)
	store.EXPECT().CreateOAuthProfile(mock.Anything, "p1", mock.Anything).Return(nil)

	svc := newServiceForTest(store)
	p := validOAuthProfile()

	err := svc.CreateInboundClient(context.Background(), ptrInboundClient(), p, true)

	assert.NoError(suite.T(), err)
	// The client declares no allowed user types, so there is no schema to draw attributes from:
	// the standard scopes are seeded, but each is pruned to nothing it cannot honor.
	assert.Contains(suite.T(), p.ScopeClaims, "email")
	assert.Empty(suite.T(), p.ScopeClaims["email"])
	assert.Contains(suite.T(), p.ScopeClaims, "profile")
	assert.Empty(suite.T(), p.ScopeClaims["profile"])
	// roles is computed at runtime rather than declared in a schema, so it survives the prune.
	assert.Equal(suite.T(), []string{"roles"}, p.ScopeClaims["roles"])
	assert.NotContains(suite.T(), p.ScopeClaims, "openid", "openid is granted without a mapping entry")
}

func (suite *InboundClientServiceTestSuite) TestCreateInboundClient_PrunesSeededDefaultsToSchema() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(false)
	store.EXPECT().CreateInboundClient(mock.Anything, mock.Anything).Return(nil)
	store.EXPECT().CreateOAuthProfile(mock.Anything, "p1", mock.Anything).Return(nil)

	et := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	et.EXPECT().
		GetEntityTypeList(mock.Anything, entitytypepkg.TypeCategoryUser, mock.Anything, mock.Anything, false).
		Return(&entitytypepkg.EntityTypeListResponse{
			TotalResults: 1,
			Types:        []entitytypepkg.EntityTypeListItem{{Handle: "users"}},
		}, nil)
	et.EXPECT().
		GetAttributes(mock.Anything, entitytypepkg.TypeCategoryUser, "users",
			entitytypepkg.AttributeFilter{AllowNonCredential: true}).
		Return([]entitytypepkg.AttributeInfo{{Attribute: "email"}, {Attribute: "given_name"}}, nil)

	svc := newInboundClientService(store, transaction.NewNoOpTransactioner(),
		nil, nil, nil, nil, nil, et, nil, nil, noopCIMDService{}, nil, nil)

	client := ptrInboundClient()
	client.AllowedUserTypes = []string{"users"}
	p := validOAuthProfile()

	err := svc.CreateInboundClient(context.Background(), client, p, true)

	assert.NoError(suite.T(), err)
	// The seeded defaults are intersected with the schema: email_verified and the rest of the
	// standard profile set are dropped because the user type does not declare them.
	assert.Equal(suite.T(), []string{"email"}, p.ScopeClaims["email"])
	assert.Equal(suite.T(), []string{"given_name"}, p.ScopeClaims["profile"])
	assert.Empty(suite.T(), p.ScopeClaims["phone"])
	// The ID token allow-list is derived from the pruned mapping.
	assert.ElementsMatch(suite.T(), []string{"email", "given_name", "roles"},
		p.Token.IDToken.UserAttributes)
}

func (suite *InboundClientServiceTestSuite) TestCreateInboundClient_SeededDefaultsKeepContactVerificationClaim() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(false)
	store.EXPECT().CreateInboundClient(mock.Anything, mock.Anything).Return(nil)
	store.EXPECT().CreateOAuthProfile(mock.Anything, "p1", mock.Anything).Return(nil)

	et := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	et.EXPECT().
		GetEntityTypeList(mock.Anything, entitytypepkg.TypeCategoryUser, mock.Anything, mock.Anything, false).
		Return(&entitytypepkg.EntityTypeListResponse{
			TotalResults: 1,
			Types:        []entitytypepkg.EntityTypeListItem{{Handle: "users"}},
		}, nil)
	et.EXPECT().
		GetAttributes(mock.Anything, entitytypepkg.TypeCategoryUser, "users",
			entitytypepkg.AttributeFilter{AllowNonCredential: true}).
		Return([]entitytypepkg.AttributeInfo{{Attribute: "email", Type: "email"}}, nil)

	svc := newInboundClientService(store, transaction.NewNoOpTransactioner(),
		nil, nil, nil, nil, nil, et, nil, nil, noopCIMDService{}, nil, nil)

	client := ptrInboundClient()
	client.AllowedUserTypes = []string{"users"}
	p := validOAuthProfile()

	err := svc.CreateInboundClient(context.Background(), client, p, true)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), []string{"email", "email_verified"}, p.ScopeClaims["email"])
	assert.ElementsMatch(suite.T(), []string{"email", "email_verified", "roles"},
		p.Token.IDToken.UserAttributes)
}

func (suite *InboundClientServiceTestSuite) TestCreateInboundClient_KeepsSuppliedScopeClaimsAsSent() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(false)
	store.EXPECT().CreateInboundClient(mock.Anything, mock.Anything).Return(nil)
	store.EXPECT().CreateOAuthProfile(mock.Anything, "p1", mock.Anything).Return(nil)

	svc := newServiceForTest(store)
	p := validOAuthProfile()
	p.ScopeClaims = map[string][]string{"profile": {"name"}, "ou": {"ouId"}}

	err := svc.CreateInboundClient(context.Background(), ptrInboundClient(), p, true)

	assert.NoError(suite.T(), err)
	// A supplied mapping is the whole mapping: no standard scopes are merged in alongside it.
	assert.Equal(suite.T(), map[string][]string{"profile": {"name"}, "ou": {"ouId"}}, p.ScopeClaims)
}

func (suite *InboundClientServiceTestSuite) TestUpdateInboundClient_KeepsScopeClaimsAsStored() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(false)
	store.EXPECT().UpdateInboundClient(mock.Anything, mock.Anything).Return(nil)
	store.EXPECT().GetOAuthProfileByEntityID(mock.Anything, "p1").Return(nil, ErrInboundClientNotFound)
	store.EXPECT().CreateOAuthProfile(mock.Anything, "p1", mock.Anything).Return(nil)

	svc := newServiceForTest(store)
	p := validOAuthProfile()
	p.ScopeClaims = map[string][]string{"profile": {"name"}}

	err := svc.UpdateInboundClient(context.Background(), ptrInboundClient(), p, true, "")

	assert.NoError(suite.T(), err)
	// The mapping is authoritative after creation: removed scopes must not be seeded back.
	assert.Equal(suite.T(), map[string][]string{"profile": {"name"}}, p.ScopeClaims)
}

func (suite *InboundClientServiceTestSuite) TestCreateInboundClient_PersistsClientOnlyWhenOAuthNil() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(false)
	store.EXPECT().CreateInboundClient(mock.Anything, mock.Anything).Return(nil)

	svc := newServiceForTest(store)
	err := svc.CreateInboundClient(context.Background(), ptrInboundClient(), nil, false)

	assert.NoError(suite.T(), err)
}

func (suite *InboundClientServiceTestSuite) TestCreateInboundClient_CertificateRequiresClientID() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(false)
	svc := newServiceForTest(store)

	p := &providers.OAuthProfile{
		TokenEndpointAuthMethod: "private_key_jwt",
		Certificate:             &inboundmodel.Certificate{Type: cert.CertificateTypeJWKS, Value: "{}"},
	}

	err := svc.CreateInboundClient(context.Background(), ptrInboundClient(), p, false)

	assert.ErrorIs(suite.T(), err, ErrOAuthCertificateRequiresClientID)
}

func (suite *InboundClientServiceTestSuite) TestCreateInboundClient_RefusesDeclarative() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(true)

	svc := newServiceForTest(store)
	err := svc.CreateInboundClient(context.Background(), ptrInboundClient(), nil, false)

	assert.ErrorIs(suite.T(), err, ErrCannotModifyDeclarative)
}

func (suite *InboundClientServiceTestSuite) TestUpdateInboundClient_RefusesDeclarative() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(true)

	svc := newServiceForTest(store)
	err := svc.UpdateInboundClient(context.Background(), ptrInboundClient(), nil, false, "")

	assert.ErrorIs(suite.T(), err, ErrCannotModifyDeclarative)
}

func (suite *InboundClientServiceTestSuite) TestUpdateInboundClient_CertificateRequiresClientID() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(false)
	store.EXPECT().GetOAuthProfileByEntityID(mock.Anything, "p1").Return(nil, ErrInboundClientNotFound)
	svc := newServiceForTest(store)

	p := &providers.OAuthProfile{
		TokenEndpointAuthMethod: "private_key_jwt",
		Certificate:             &inboundmodel.Certificate{Type: cert.CertificateTypeJWKS, Value: "{}"},
	}

	err := svc.UpdateInboundClient(context.Background(), ptrInboundClient(), p, false, "")

	assert.ErrorIs(suite.T(), err, ErrOAuthCertificateRequiresClientID)
}

func (suite *InboundClientServiceTestSuite) TestDeleteInboundClient_RefusesDeclarative() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(true)

	svc := newServiceForTest(store)
	err := svc.DeleteInboundClient(context.Background(), "p1")

	assert.ErrorIs(suite.T(), err, ErrCannotModifyDeclarative)
}

func (suite *InboundClientServiceTestSuite) TestDelegatesPlainReads() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().GetInboundClientList(mock.Anything, mock.Anything).
		Return([]inboundmodel.InboundClient{validInboundClient()}, nil)
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(true)

	svc := newServiceForTest(store)
	list, err := svc.GetInboundClientList(context.Background())
	assert.NoError(suite.T(), err)
	assert.Len(suite.T(), list, 1)

	assert.True(suite.T(), svc.IsDeclarative(context.Background(), "p1"))
}

func (suite *InboundClientServiceTestSuite) TestDeleteInboundClient() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(false)
	store.EXPECT().DeleteInboundClient(mock.Anything, "p1").Return(nil)

	svc := newServiceForTest(store)
	assert.NoError(suite.T(), svc.DeleteInboundClient(context.Background(), "p1"))
}

func (suite *InboundClientServiceTestSuite) TestStorePropagatesErrors() {
	storeErr := errors.New("db error")
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(false)
	store.EXPECT().CreateInboundClient(mock.Anything, mock.Anything).Return(storeErr)

	svc := newServiceForTest(store)
	err := svc.CreateInboundClient(context.Background(), ptrInboundClient(), nil, false)

	assert.ErrorIs(suite.T(), err, storeErr)
}

// ----- ValidateCertificateInput -----

func (suite *InboundClientServiceTestSuite) TestValidateCertificateInput_Empty() {
	c, err := validateCertificateInput("ref-1", "", nil)

	suite.Nil(c)
	suite.Nil(err)
}

func (suite *InboundClientServiceTestSuite) TestValidateCertificateInput_JWKS_Success() {
	c, err := validateCertificateInput("ref-1", "existing",
		&inboundmodel.Certificate{Type: cert.CertificateTypeJWKS, Value: `{"keys":[]}`})

	suite.Nil(err)
	suite.NotNil(c)
	suite.Equal("existing", c.ID)
	suite.Equal(cert.CertificateTypeJWKS, c.Type)
	suite.Equal(cert.CertificateReferenceTypeOAuthApp, c.RefType)
	suite.Equal("ref-1", c.RefID)
}

func (suite *InboundClientServiceTestSuite) TestValidateCertificateInput_JWKS_MissingValue() {
	c, err := validateCertificateInput("ref-1", "",
		&inboundmodel.Certificate{Type: cert.CertificateTypeJWKS, Value: ""})

	suite.Nil(c)
	suite.ErrorIs(err, ErrCertValueRequired)
}

func (suite *InboundClientServiceTestSuite) TestValidateCertificateInput_JWKSURI_Success() {
	c, err := validateCertificateInput("ref-1", "",
		&inboundmodel.Certificate{Type: cert.CertificateTypeJWKSURI, Value: "https://example.com/jwks"})

	suite.Nil(err)
	suite.Equal(cert.CertificateTypeJWKSURI, c.Type)
}

func (suite *InboundClientServiceTestSuite) TestValidateCertificateInput_JWKSURI_Invalid() {
	c, err := validateCertificateInput("ref-1", "",
		&inboundmodel.Certificate{Type: cert.CertificateTypeJWKSURI, Value: "not-a-uri"})

	suite.Nil(c)
	suite.ErrorIs(err, ErrCertInvalidJWKSURI)
}

func (suite *InboundClientServiceTestSuite) TestValidateCertificateInput_InvalidType() {
	c, err := validateCertificateInput("ref-1", "",
		&inboundmodel.Certificate{Type: "bogus", Value: "x"})

	suite.Nil(c)
	suite.ErrorIs(err, ErrCertInvalidType)
}

// ----- CreateCertificate -----

func (suite *InboundClientServiceTestSuite) TestCreateCertificate_Nil() {
	svc := newServiceWithCert(certmock.NewCertificateServiceInterfaceMock(suite.T()))

	out, opErr, vErr := svc.createCertificate(context.Background(), "ref-1", nil)

	suite.Nil(out)
	suite.Nil(vErr)
	suite.Nil(opErr)
}

func (suite *InboundClientServiceTestSuite) TestCreateCertificate_Success() {
	mockCert := certmock.NewCertificateServiceInterfaceMock(suite.T())
	mockCert.EXPECT().CreateCertificate(mock.Anything, mock.Anything).
		Return(&cert.Certificate{}, nil)
	svc := newServiceWithCert(mockCert)

	in := &inboundmodel.Certificate{Type: cert.CertificateTypeJWKS, Value: `{}`}
	out, opErr, vErr := svc.createCertificate(context.Background(), "ref-1", in)

	suite.Nil(vErr)
	suite.Nil(opErr)
	suite.Equal(cert.CertificateTypeJWKS, out.Type)
	suite.Equal(`{}`, out.Value)
}

func (suite *InboundClientServiceTestSuite) TestCreateCertificate_InvalidInput() {
	svc := newServiceWithCert(certmock.NewCertificateServiceInterfaceMock(suite.T()))

	in := &inboundmodel.Certificate{Type: cert.CertificateTypeJWKSURI, Value: "not-a-uri"}
	out, opErr, vErr := svc.createCertificate(context.Background(), "ref-1", in)

	suite.Nil(out)
	suite.Nil(opErr)
	suite.ErrorIs(vErr, ErrCertInvalidJWKSURI)
}

func (suite *InboundClientServiceTestSuite) TestCreateCertificate_ServiceError() {
	mockCert := certmock.NewCertificateServiceInterfaceMock(suite.T())
	clientErr := &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "C-1"}
	mockCert.EXPECT().CreateCertificate(mock.Anything, mock.Anything).Return(nil, clientErr)
	svc := newServiceWithCert(mockCert)

	in := &inboundmodel.Certificate{Type: cert.CertificateTypeJWKS, Value: `{}`}
	out, opErr, vErr := svc.createCertificate(context.Background(), "ref-1", in)

	suite.Nil(out)
	suite.Nil(vErr)
	suite.Equal(CertOpCreate, opErr.Operation)
	suite.Same(clientErr, opErr.Underlying)
	suite.True(opErr.IsClientError())
}

// ----- GetCertificate -----

func (suite *InboundClientServiceTestSuite) TestGetCertificate_NotFound() {
	mockCert := certmock.NewCertificateServiceInterfaceMock(suite.T())
	mockCert.EXPECT().
		GetCertificateByReference(mock.Anything, cert.CertificateReferenceTypeOAuthApp, "ref-1").
		Return(nil, &cert.ErrorCertificateNotFound)
	svc := newServiceWithCert(mockCert)

	out, err := svc.GetCertificate(context.Background(), cert.CertificateReferenceTypeOAuthApp, "ref-1")

	suite.Nil(out)
	suite.Nil(err)
}

func (suite *InboundClientServiceTestSuite) TestGetCertificate_Success() {
	mockCert := certmock.NewCertificateServiceInterfaceMock(suite.T())
	mockCert.EXPECT().
		GetCertificateByReference(mock.Anything, cert.CertificateReferenceTypeOAuthApp, "ref-1").
		Return(&cert.Certificate{Type: cert.CertificateTypeJWKS, Value: `{}`}, nil)
	svc := newServiceWithCert(mockCert)

	out, err := svc.GetCertificate(context.Background(), cert.CertificateReferenceTypeOAuthApp, "ref-1")

	suite.Nil(err)
	suite.Equal(cert.CertificateTypeJWKS, out.Type)
}

func (suite *InboundClientServiceTestSuite) TestGetCertificate_ServerError() {
	mockCert := certmock.NewCertificateServiceInterfaceMock(suite.T())
	srvErr := &tidcommon.ServiceError{Type: tidcommon.ServerErrorType, Code: "S-1"}
	mockCert.EXPECT().
		GetCertificateByReference(mock.Anything, cert.CertificateReferenceTypeOAuthApp, "ref-1").
		Return(nil, srvErr)
	svc := newServiceWithCert(mockCert)

	out, err := svc.GetCertificate(context.Background(), cert.CertificateReferenceTypeOAuthApp, "ref-1")

	suite.Nil(out)
	suite.Equal(CertOpRetrieve, err.Operation)
	suite.False(err.IsClientError())
}

// ----- DeleteCertificate -----

func (suite *InboundClientServiceTestSuite) TestDeleteCertificate_Success() {
	mockCert := certmock.NewCertificateServiceInterfaceMock(suite.T())
	mockCert.EXPECT().
		DeleteCertificateByReference(mock.Anything, cert.CertificateReferenceTypeOAuthApp, "ref-1").
		Return(nil)
	svc := newServiceWithCert(mockCert)

	err := svc.deleteCertificate(context.Background(), "ref-1")

	suite.Nil(err)
}

func (suite *InboundClientServiceTestSuite) TestDeleteCertificate_Error() {
	mockCert := certmock.NewCertificateServiceInterfaceMock(suite.T())
	clientErr := &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "D-1"}
	mockCert.EXPECT().
		DeleteCertificateByReference(mock.Anything, cert.CertificateReferenceTypeOAuthApp, "ref-1").
		Return(clientErr)
	svc := newServiceWithCert(mockCert)

	err := svc.deleteCertificate(context.Background(), "ref-1")

	suite.NotNil(err)
	suite.Equal(CertOpDelete, err.Operation)
	suite.Equal(cert.CertificateReferenceTypeOAuthApp, err.RefType)
}

// ----- SyncCertificate -----

func (suite *InboundClientServiceTestSuite) TestSyncCertificate_NoOp_NoExistingNoInput() {
	mockCert := certmock.NewCertificateServiceInterfaceMock(suite.T())
	mockCert.EXPECT().
		GetCertificateByReference(mock.Anything, mock.Anything, mock.Anything).
		Return(nil, &cert.ErrorCertificateNotFound)
	svc := newServiceWithCert(mockCert)

	out, opErr, vErr := svc.syncCertificate(context.Background(), "ref-1", nil)

	suite.Nil(out)
	suite.Nil(vErr)
	suite.Nil(opErr)
}

func (suite *InboundClientServiceTestSuite) TestSyncCertificate_CreateWhenAbsent() {
	mockCert := certmock.NewCertificateServiceInterfaceMock(suite.T())
	mockCert.EXPECT().
		GetCertificateByReference(mock.Anything, mock.Anything, mock.Anything).
		Return(nil, &cert.ErrorCertificateNotFound)
	mockCert.EXPECT().CreateCertificate(mock.Anything, mock.Anything).
		Return(&cert.Certificate{}, nil)
	svc := newServiceWithCert(mockCert)

	out, opErr, vErr := svc.syncCertificate(context.Background(), "ref-1",
		&inboundmodel.Certificate{Type: cert.CertificateTypeJWKS, Value: `{}`})

	suite.Nil(vErr)
	suite.Nil(opErr)
	suite.NotNil(out)
}

func (suite *InboundClientServiceTestSuite) TestSyncCertificate_UpdateWhenPresent() {
	mockCert := certmock.NewCertificateServiceInterfaceMock(suite.T())
	mockCert.EXPECT().
		GetCertificateByReference(mock.Anything, mock.Anything, mock.Anything).
		Return(&cert.Certificate{ID: "cert-1"}, nil)
	mockCert.EXPECT().UpdateCertificateByID(mock.Anything, "cert-1", mock.Anything).
		Return(&cert.Certificate{}, nil)
	svc := newServiceWithCert(mockCert)

	out, opErr, vErr := svc.syncCertificate(context.Background(), "ref-1",
		&inboundmodel.Certificate{Type: cert.CertificateTypeJWKS, Value: `{}`})

	suite.Nil(vErr)
	suite.Nil(opErr)
	suite.NotNil(out)
}

func (suite *InboundClientServiceTestSuite) TestSyncCertificate_DeleteWhenInputEmpty() {
	mockCert := certmock.NewCertificateServiceInterfaceMock(suite.T())
	mockCert.EXPECT().
		GetCertificateByReference(mock.Anything, mock.Anything, mock.Anything).
		Return(&cert.Certificate{ID: "cert-1"}, nil)
	mockCert.EXPECT().
		DeleteCertificateByReference(mock.Anything, mock.Anything, mock.Anything).
		Return(nil)
	svc := newServiceWithCert(mockCert)

	out, opErr, vErr := svc.syncCertificate(context.Background(), "ref-1", nil)

	suite.Nil(out)
	suite.Nil(vErr)
	suite.Nil(opErr)
}

func (suite *InboundClientServiceTestSuite) TestSyncCertificate_ValidationError() {
	mockCert := certmock.NewCertificateServiceInterfaceMock(suite.T())
	mockCert.EXPECT().
		GetCertificateByReference(mock.Anything, mock.Anything, mock.Anything).
		Return(nil, &cert.ErrorCertificateNotFound)
	svc := newServiceWithCert(mockCert)

	out, opErr, vErr := svc.syncCertificate(context.Background(), "ref-1",
		&inboundmodel.Certificate{Type: "bogus", Value: "x"})

	suite.Nil(out)
	suite.Nil(opErr)
	suite.ErrorIs(vErr, ErrCertInvalidType)
}

func (suite *InboundClientServiceTestSuite) TestGetInboundClientByEntityID_Delegates() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	want := &inboundmodel.InboundClient{ID: "p1"}
	store.EXPECT().GetInboundClientByEntityID(mock.Anything, "p1").Return(want, nil)

	svc := newServiceForTest(store)
	got, err := svc.GetInboundClientByEntityID(context.Background(), "p1")

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "p1", got.ID)
}

func (suite *InboundClientServiceTestSuite) TestGetOAuthProfileByEntityID_Delegates() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	want := &providers.OAuthProfile{GrantTypes: []string{"authorization_code"}}
	store.EXPECT().GetOAuthProfileByEntityID(mock.Anything, "p1").Return(want, nil)

	svc := newServiceForTest(store)
	got, err := svc.GetOAuthProfileByEntityID(context.Background(), "p1")

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), want, got)
}

func (suite *InboundClientServiceTestSuite) TestUpdateInboundClient_ValidationFails() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(false)
	store.EXPECT().GetOAuthProfileByEntityID(mock.Anything, "p1").Return(nil, ErrInboundClientNotFound)
	svc := newServiceForTest(store)

	p := validOAuthProfile()
	p.GrantTypes = []string{"not_a_real_grant"}

	err := svc.UpdateInboundClient(context.Background(), ptrInboundClient(), p, false, "")
	assert.ErrorIs(suite.T(), err, ErrOAuthInvalidGrantType)
}

func (suite *InboundClientServiceTestSuite) TestUpdateInboundClient_IDJAGWithoutTokenExchangeFails() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(false)
	store.EXPECT().GetOAuthProfileByEntityID(mock.Anything, "p1").Return(nil, ErrInboundClientNotFound)
	svc := newServiceForTest(store)

	p := validOAuthProfile()
	p.Token = &providers.OAuthTokenConfig{IDJAG: &providers.IDJAGConfig{Enabled: true}}

	err := svc.UpdateInboundClient(context.Background(), ptrInboundClient(), p, true, "")
	assert.ErrorIs(suite.T(), err, ErrOAuthClientIDJAGRequiresTokenExchange)
}

func (suite *InboundClientServiceTestSuite) TestUpdateInboundClient_Succeeds() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(false)
	store.EXPECT().UpdateInboundClient(mock.Anything, mock.Anything).Return(nil)
	// syncOAuthProfile path: GetOAuthProfileByEntityID returns not found → CreateOAuthProfile
	store.EXPECT().GetOAuthProfileByEntityID(mock.Anything, "p1").Return(nil, ErrInboundClientNotFound)
	store.EXPECT().CreateOAuthProfile(mock.Anything, "p1", mock.Anything).Return(nil)

	svc := newInboundClientService(store, transaction.NewNoOpTransactioner(),
		nil, nil, nil, nil, nil, nil, nil, nil, noopCIMDService{}, nil, nil)
	err := svc.UpdateInboundClient(context.Background(), ptrInboundClient(), validOAuthProfile(), true, "")
	assert.NoError(suite.T(), err)
}

func (suite *InboundClientServiceTestSuite) TestStripUndeclaredUserAttributes_StripsFromAllLists() {
	et := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	et.EXPECT().
		GetAttributes(mock.Anything, entitytypepkg.TypeCategoryUser, "users",
			entitytypepkg.AttributeFilter{AllowNonCredential: true}).
		Return([]entitytypepkg.AttributeInfo{{Attribute: "email"}}, nil)
	svc := newServiceWithEntityType(et)

	// "custom2" is undeclared; "groups"/"roles"/"ouId" are computed and must survive.
	assertion := &inboundmodel.AssertionConfig{UserAttributes: []string{"email", "custom2", "groups"}}
	profile := userAttrProfile(
		[]string{"email", "custom2"},
		[]string{"custom2", "roles"},
		[]string{"email", "custom2", "ouId"},
	)

	err := svc.stripUndeclaredUserAttributes(context.Background(), []string{"users"}, assertion, profile)
	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), []string{"email", "groups"}, assertion.UserAttributes)
	assert.Equal(suite.T(), []string{"email"}, profile.Token.AccessToken.UserConfig.Attributes)
	assert.Equal(suite.T(), []string{"roles"}, profile.Token.IDToken.UserAttributes)
	assert.Equal(suite.T(), []string{"email", "ouId"}, profile.UserInfo.UserAttributes)
}

func (suite *InboundClientServiceTestSuite) TestStripUndeclaredUserAttributes_NoOpWhenNoAllowedTypes() {
	et := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	svc := newServiceWithEntityType(et)

	assertion := &inboundmodel.AssertionConfig{UserAttributes: []string{"custom2"}}
	err := svc.stripUndeclaredUserAttributes(context.Background(), nil, assertion, nil)
	assert.NoError(suite.T(), err)
	// No allowed types → skip; list untouched and no schema lookup performed.
	assert.Equal(suite.T(), []string{"custom2"}, assertion.UserAttributes)
}

func (suite *InboundClientServiceTestSuite) TestStripUndeclaredUserAttributes_NoOpWhenEntityTypeNil() {
	svc := newServiceWithEntityType(nil)

	assertion := &inboundmodel.AssertionConfig{UserAttributes: []string{"custom2"}}
	err := svc.stripUndeclaredUserAttributes(context.Background(), []string{"users"}, assertion, nil)
	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), []string{"custom2"}, assertion.UserAttributes)
}

func (suite *InboundClientServiceTestSuite) TestValidateUserAttributes_RejectsUndeclared() {
	et := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	et.EXPECT().
		GetAttributes(mock.Anything, entitytypepkg.TypeCategoryUser, "users",
			entitytypepkg.AttributeFilter{AllowNonCredential: true}).
		Return([]entitytypepkg.AttributeInfo{{Attribute: "email"}}, nil)
	svc := newServiceWithEntityType(et)

	// Create/Validate keep rejecting undeclared attrs after the reject→strip refactor.
	assertion := &inboundmodel.AssertionConfig{UserAttributes: []string{"custom2"}}
	err := svc.validateUserAttributesAgainstAllowedTypes(
		context.Background(), []string{"users"}, assertion, nil)
	assert.ErrorIs(suite.T(), err, ErrInvalidUserAttribute)
}

func (suite *InboundClientServiceTestSuite) TestValidateUserAttributes_NoConfiguredAttrsSkipsSchemaLookup() {
	et := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	svc := newServiceWithEntityType(et)

	// No configured attributes → return early without a schema lookup (GetAttributes never expected).
	err := svc.validateUserAttributesAgainstAllowedTypes(
		context.Background(), []string{"users"}, nil, nil)
	assert.NoError(suite.T(), err)
}

func (suite *InboundClientServiceTestSuite) TestUpdateInboundClient_StripsUndeclaredUserAttributes() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(false)
	store.EXPECT().UpdateInboundClient(mock.Anything, mock.Anything).Return(nil)
	store.EXPECT().GetOAuthProfileByEntityID(mock.Anything, "p1").Return(nil, ErrInboundClientNotFound)
	store.EXPECT().CreateOAuthProfile(mock.Anything, "p1", mock.Anything).Return(nil)

	et := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	et.EXPECT().
		GetEntityTypeList(mock.Anything, entitytypepkg.TypeCategoryUser, mock.Anything, mock.Anything, false).
		Return(&entitytypepkg.EntityTypeListResponse{
			TotalResults: 1,
			Types:        []entitytypepkg.EntityTypeListItem{{Handle: "users"}},
		}, nil)
	// Exactly one schema lookup per allowed user type on the update path.
	et.EXPECT().
		GetAttributes(mock.Anything, entitytypepkg.TypeCategoryUser, "users",
			entitytypepkg.AttributeFilter{AllowNonCredential: true}).
		Return([]entitytypepkg.AttributeInfo{{Attribute: "email"}}, nil).
		Once()

	svc := newInboundClientService(store, transaction.NewNoOpTransactioner(),
		nil, nil, nil, nil, nil, et, nil, nil, noopCIMDService{}, nil, nil)

	client := ptrInboundClient()
	client.AllowedUserTypes = []string{"users"}
	client.Assertion = &inboundmodel.AssertionConfig{UserAttributes: []string{"email", "custom2"}}
	profile := validOAuthProfile()
	profile.Token = &providers.OAuthTokenConfig{
		IDToken: &providers.IDTokenConfig{UserAttributes: []string{"email", "custom2"}},
	}
	profile.UserInfo = &providers.UserInfoConfig{UserAttributes: []string{"custom2"}}

	err := svc.UpdateInboundClient(context.Background(), client, profile, true, "")
	assert.NoError(suite.T(), err)

	// The undeclared "custom2" is stripped from every allow-list; declared "email" survives.
	assert.NotContains(suite.T(), client.Assertion.UserAttributes, "custom2")
	assert.Contains(suite.T(), client.Assertion.UserAttributes, "email")
	if profile.Token != nil && profile.Token.IDToken != nil {
		assert.NotContains(suite.T(), profile.Token.IDToken.UserAttributes, "custom2")
	}
	if profile.UserInfo != nil {
		assert.NotContains(suite.T(), profile.UserInfo.UserAttributes, "custom2")
	}
}

func (suite *InboundClientServiceTestSuite) TestUpdateInboundClient_PrunesScopeClaimsToSchema() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(false)
	store.EXPECT().UpdateInboundClient(mock.Anything, mock.Anything).Return(nil)
	store.EXPECT().GetOAuthProfileByEntityID(mock.Anything, "p1").Return(nil, ErrInboundClientNotFound)
	store.EXPECT().CreateOAuthProfile(mock.Anything, "p1", mock.Anything).Return(nil)

	et := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	et.EXPECT().
		GetEntityTypeList(mock.Anything, entitytypepkg.TypeCategoryUser, mock.Anything, mock.Anything, false).
		Return(&entitytypepkg.EntityTypeListResponse{
			TotalResults: 1,
			Types:        []entitytypepkg.EntityTypeListItem{{Handle: "users"}},
		}, nil)
	et.EXPECT().
		GetAttributes(mock.Anything, entitytypepkg.TypeCategoryUser, "users",
			entitytypepkg.AttributeFilter{AllowNonCredential: true}).
		Return([]entitytypepkg.AttributeInfo{{Attribute: "email"}}, nil)

	svc := newInboundClientService(store, transaction.NewNoOpTransactioner(),
		nil, nil, nil, nil, nil, et, nil, nil, noopCIMDService{}, nil, nil)

	client := ptrInboundClient()
	client.AllowedUserTypes = []string{"users"}
	profile := validOAuthProfile()
	profile.ScopeClaims = map[string][]string{
		"email":   {"email", "email_verified"},
		"profile": {"middle_name"},
		"roles":   {"roles"},
	}

	err := svc.UpdateInboundClient(context.Background(), client, profile, true, "")
	assert.NoError(suite.T(), err)

	// Undeclared attributes are pruned, computed ones are kept, and a scope emptied by the prune
	// keeps its key so it stays grantable.
	assert.Equal(suite.T(), []string{"email"}, profile.ScopeClaims["email"])
	assert.Equal(suite.T(), []string{"roles"}, profile.ScopeClaims["roles"])
	assert.Contains(suite.T(), profile.ScopeClaims, "profile")
	assert.Empty(suite.T(), profile.ScopeClaims["profile"])
}

func (suite *InboundClientServiceTestSuite) TestCreateInboundClient_SeedsAttributeListsFromScopeClaims() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(false)
	store.EXPECT().CreateInboundClient(mock.Anything, mock.Anything).Return(nil)
	store.EXPECT().CreateOAuthProfile(mock.Anything, "p1", mock.Anything).Return(nil)

	et := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	et.EXPECT().
		GetEntityTypeList(mock.Anything, entitytypepkg.TypeCategoryUser, mock.Anything, mock.Anything, false).
		Return(&entitytypepkg.EntityTypeListResponse{
			TotalResults: 1,
			Types:        []entitytypepkg.EntityTypeListItem{{Handle: "users"}},
		}, nil)
	et.EXPECT().
		GetAttributes(mock.Anything, entitytypepkg.TypeCategoryUser, "users",
			entitytypepkg.AttributeFilter{AllowNonCredential: true}).
		Return([]entitytypepkg.AttributeInfo{
			{Attribute: "email"}, {Attribute: "given_name"}, {Attribute: "family_name"},
		}, nil)

	svc := newInboundClientService(store, transaction.NewNoOpTransactioner(),
		nil, nil, nil, nil, nil, et, nil, nil, noopCIMDService{}, nil, nil)

	client := ptrInboundClient()
	client.AllowedUserTypes = []string{"users"}
	profile := validOAuthProfile()

	err := svc.CreateInboundClient(context.Background(), client, profile, true)
	assert.NoError(suite.T(), err)

	// The seeded mapping is pruned to the schema, and the OIDC attribute lists are derived from it.
	// "roles" survives the prune without being schema-declared because it is computed at runtime.
	expected := []string{"email", "family_name", "given_name", "roles"}
	assert.Equal(suite.T(), expected, profile.Token.IDToken.UserAttributes)
	assert.Equal(suite.T(), expected, profile.UserInfo.UserAttributes)
	assert.Equal(suite.T(), []string{"email"}, profile.ScopeClaims["email"])

	// The access token and the assertion are not scope-driven, so neither is seeded from the mapping.
	assert.Empty(suite.T(), profile.Token.AccessToken.UserConfig.Attributes)
	assert.Empty(suite.T(), client.Assertion.UserAttributes)
}

func (suite *InboundClientServiceTestSuite) TestCreateInboundClient_NoAttributesForClientWithoutOAuthProfile() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(false)
	store.EXPECT().CreateInboundClient(mock.Anything, mock.Anything).Return(nil)

	et := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	et.EXPECT().
		GetEntityTypeList(mock.Anything, entitytypepkg.TypeCategoryUser, mock.Anything, mock.Anything, false).
		Return(&entitytypepkg.EntityTypeListResponse{
			TotalResults: 1,
			Types:        []entitytypepkg.EntityTypeListItem{{Handle: "users"}},
		}, nil)
	et.EXPECT().
		GetAttributes(mock.Anything, entitytypepkg.TypeCategoryUser, "users",
			entitytypepkg.AttributeFilter{AllowNonCredential: true}).
		Return([]entitytypepkg.AttributeInfo{{Attribute: "email"}, {Attribute: "given_name"}}, nil)

	svc := newInboundClientService(store, transaction.NewNoOpTransactioner(),
		nil, nil, nil, nil, nil, et, nil, nil, noopCIMDService{}, nil, nil)

	client := ptrInboundClient()
	client.AllowedUserTypes = []string{"users"}

	// App-native clients have no scope-to-claims mapping, so nothing is derived for them: they
	// carry only the attributes they were explicitly configured with.
	err := svc.CreateInboundClient(context.Background(), client, nil, false)
	assert.NoError(suite.T(), err)

	assert.Empty(suite.T(), client.Assertion.UserAttributes)
}

func (suite *InboundClientServiceTestSuite) TestCreateInboundClient_KeepsSuppliedAttributeLists() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(false)
	store.EXPECT().CreateInboundClient(mock.Anything, mock.Anything).Return(nil)
	store.EXPECT().CreateOAuthProfile(mock.Anything, "p1", mock.Anything).Return(nil)

	et := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	et.EXPECT().
		GetEntityTypeList(mock.Anything, entitytypepkg.TypeCategoryUser, mock.Anything, mock.Anything, false).
		Return(&entitytypepkg.EntityTypeListResponse{
			TotalResults: 1,
			Types:        []entitytypepkg.EntityTypeListItem{{Handle: "users"}},
		}, nil)
	et.EXPECT().
		GetAttributes(mock.Anything, entitytypepkg.TypeCategoryUser, "users",
			entitytypepkg.AttributeFilter{AllowNonCredential: true}).
		Return([]entitytypepkg.AttributeInfo{{Attribute: "email"}, {Attribute: "given_name"}}, nil)

	svc := newInboundClientService(store, transaction.NewNoOpTransactioner(),
		nil, nil, nil, nil, nil, et, nil, nil, noopCIMDService{}, nil, nil)

	client := ptrInboundClient()
	client.AllowedUserTypes = []string{"users"}
	profile := validOAuthProfile()
	profile.Token = &providers.OAuthTokenConfig{
		IDToken: &providers.IDTokenConfig{UserAttributes: []string{"email"}},
	}

	err := svc.CreateInboundClient(context.Background(), client, profile, true)
	assert.NoError(suite.T(), err)

	assert.Equal(suite.T(), []string{"email"}, profile.Token.IDToken.UserAttributes)
}

func (suite *InboundClientServiceTestSuite) TestCreateInboundClient_NoAllowedUserTypesLeavesAttributesEmpty() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(false)
	store.EXPECT().CreateInboundClient(mock.Anything, mock.Anything).Return(nil)
	store.EXPECT().CreateOAuthProfile(mock.Anything, "p1", mock.Anything).Return(nil)

	svc := newServiceForTest(store)

	client := ptrInboundClient()
	client.AllowedUserTypes = nil
	profile := validOAuthProfile()

	err := svc.CreateInboundClient(context.Background(), client, profile, true)
	assert.NoError(suite.T(), err)

	// With no allowed user types there is no schema to derive from, so the seeded scopes are kept
	// but carry no attributes, and nothing is added to the token allow-lists.
	assert.Empty(suite.T(), client.Assertion.UserAttributes)
	assert.Empty(suite.T(), profile.Token.IDToken.UserAttributes)
	assert.Contains(suite.T(), profile.ScopeClaims, "profile")
	assert.Empty(suite.T(), profile.ScopeClaims["profile"])
}

func (suite *InboundClientServiceTestSuite) TestValidate_ValidProfile() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	svc := newServiceForTest(store)

	err := svc.Validate(context.Background(), ptrInboundClient(), validOAuthProfile(), true, "")
	assert.NoError(suite.T(), err)
}

const testCIMDClientID = "https://client.example.com/oauth/client.json"

// cimdEntityProvider resolves the entity "p1" to the given OAuth client ID.
func (suite *InboundClientServiceTestSuite) cimdEntityProvider(
	clientID string) *entityprovidermock.EntityProviderInterfaceMock {
	ep := entityprovidermock.NewEntityProviderInterfaceMock(suite.T())
	ep.EXPECT().GetEntityProfile(mock.Anything, "p1").Return(&providers.Entity{
		ID: "p1", SystemAttributes: json.RawMessage(`{"clientId":"` + clientID + `"}`),
	}, nil)
	return ep
}

func (suite *InboundClientServiceTestSuite) TestCreateInboundClient_CIMDRuleViolation() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(false)
	p := validOAuthProfile()
	p.ClientIDMetadataDocument = true
	cimdService := cimdmock.NewCIMDServiceInterfaceMock(suite.T())
	cimdService.EXPECT().ValidateOAuthProfile(testCIMDClientID, p, false, "", (*providers.OAuthProfile)(nil)).
		Return(&cimd.ErrorInvalidRedirectURI)
	svc := newInboundClientService(store, transaction.NewNoOpTransactioner(), nil,
		suite.cimdEntityProvider(testCIMDClientID), nil, nil, nil, nil, nil, nil, cimdService, nil, nil)

	err := svc.CreateInboundClient(context.Background(), ptrInboundClient(), p, false)

	var cimdErr *CIMDValidationError
	suite.Require().ErrorAs(err, &cimdErr)
	assert.Equal(suite.T(), &cimd.ErrorInvalidRedirectURI, cimdErr.Underlying)
}

func (suite *InboundClientServiceTestSuite) TestUpdateInboundClient_CIMDChecksStoredProfile() {
	const newClientID = "https://client.example.com/oauth/other.json"
	stored := &providers.OAuthProfile{ClientIDMetadataDocument: true}
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(false)
	store.EXPECT().GetOAuthProfileByEntityID(mock.Anything, "p1").Return(stored, nil)
	p := validOAuthProfile()
	p.ClientIDMetadataDocument = true
	cimdService := cimdmock.NewCIMDServiceInterfaceMock(suite.T())
	cimdService.EXPECT().ValidateOAuthProfile(newClientID, p, false, testCIMDClientID, stored).
		Return(&cimd.ErrorImmutable)
	svc := newInboundClientService(store, transaction.NewNoOpTransactioner(), nil,
		suite.cimdEntityProvider(testCIMDClientID), nil, nil, nil, nil, nil, nil, cimdService, nil, nil)

	err := svc.UpdateInboundClient(context.Background(), ptrInboundClient(), p, false, newClientID)

	var cimdErr *CIMDValidationError
	suite.Require().ErrorAs(err, &cimdErr)
	assert.Equal(suite.T(), &cimd.ErrorImmutable, cimdErr.Underlying)
}

func (suite *InboundClientServiceTestSuite) TestValidate_CIMDRuleViolation() {
	p := validOAuthProfile()
	p.ClientIDMetadataDocument = true
	cimdService := cimdmock.NewCIMDServiceInterfaceMock(suite.T())
	cimdService.EXPECT().ValidateOAuthProfile(testCIMDClientID, p, false, "", (*providers.OAuthProfile)(nil)).
		Return(&cimd.ErrorInvalidRedirectURI)
	svc := newInboundClientService(newInboundClientStoreInterfaceMock(suite.T()),
		transaction.NewNoOpTransactioner(), nil, nil, nil, nil, nil, nil, nil, nil, cimdService, nil, nil)

	err := svc.Validate(context.Background(), ptrInboundClient(), p, false, testCIMDClientID)

	var cimdErr *CIMDValidationError
	suite.Require().ErrorAs(err, &cimdErr)
	assert.Equal(suite.T(), &cimd.ErrorInvalidRedirectURI, cimdErr.Underlying)
}

func (suite *InboundClientServiceTestSuite) TestValidate_DefaultAudienceTooLong() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	svc := newServiceForTest(store)

	p := validOAuthProfile()
	p.Token = &providers.OAuthTokenConfig{
		AccessToken: &providers.AccessTokenConfig{
			DefaultAudience: strings.Repeat("a", maxDefaultAudienceLength+1),
		},
	}

	err := svc.Validate(context.Background(), ptrInboundClient(), p, false, "")
	assert.ErrorIs(suite.T(), err, ErrOAuthDefaultAudienceTooLong)
}

func (suite *InboundClientServiceTestSuite) TestValidate_InvalidGrantType() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	svc := newServiceForTest(store)

	p := validOAuthProfile()
	p.GrantTypes = []string{"bogus_grant"}

	err := svc.Validate(context.Background(), ptrInboundClient(), p, false, "")
	assert.ErrorIs(suite.T(), err, ErrOAuthInvalidGrantType)
}

func (suite *InboundClientServiceTestSuite) TestValidateRedirectURIs_WildcardInHost_Rejected() {
	p := &providers.OAuthProfile{
		RedirectURIs: []string{"https://*.example.com/cb"},
		GrantTypes:   []string{"authorization_code"},
	}
	err := validateRedirectURIs(p)
	assert.ErrorIs(suite.T(), err, ErrOAuthInvalidRedirectURI)
}

func (suite *InboundClientServiceTestSuite) TestValidateRedirectURIs_WildcardInQuery_Rejected() {
	p := &providers.OAuthProfile{
		RedirectURIs: []string{"https://app.example.com/cb?foo=*"},
		GrantTypes:   []string{"authorization_code"},
	}
	err := validateRedirectURIs(p)
	assert.ErrorIs(suite.T(), err, ErrOAuthInvalidRedirectURI)
}

func (suite *InboundClientServiceTestSuite) TestValidatePublicClient_PKCENotRequired_Fails() {
	p := &providers.OAuthProfile{
		PublicClient:            true,
		PKCERequired:            false,
		TokenEndpointAuthMethod: "none",
	}
	err := validatePublicClient(p)
	assert.ErrorIs(suite.T(), err, ErrOAuthPublicClientMustHavePKCE)
}

func (suite *InboundClientServiceTestSuite) TestValidateTokenEndpointAuthMethod_InvalidMethod() {
	p := &providers.OAuthProfile{
		TokenEndpointAuthMethod: "bogus_method",
	}
	err := validateTokenEndpointAuthMethod(p, false)
	assert.ErrorIs(suite.T(), err, ErrOAuthInvalidTokenEndpointAuthMethod)
}

func (suite *InboundClientServiceTestSuite) TestValidateTokenEndpoint_CertAllowedWhenUserInfoNeedsIt() {
	p := &providers.OAuthProfile{
		TokenEndpointAuthMethod: "client_secret_basic",
		Certificate:             &inboundmodel.Certificate{Type: cert.CertificateTypeJWKS, Value: "{}"},
		UserInfo:                &providers.UserInfoConfig{EncryptionAlg: "RSA-OAEP-256"},
	}
	assert.NoError(suite.T(), validateTokenEndpointAuthMethod(p, true))
}

func (suite *InboundClientServiceTestSuite) TestValidateTokenEndpoint_CertAllowedUnderClientSecret() {
	// A certificate is allowed under client_secret auth even without encryption configured: it may
	// be staged before enabling an encrypted token format, and an unused certificate is harmless.
	p := &providers.OAuthProfile{
		TokenEndpointAuthMethod: "client_secret_basic",
		Certificate:             &inboundmodel.Certificate{Type: cert.CertificateTypeJWKS, Value: "{}"},
	}
	assert.NoError(suite.T(), validateTokenEndpointAuthMethod(p, true))
}

func (suite *InboundClientServiceTestSuite) TestValidateTokenEndpointAuthMethod_PrivateKeyJWTHappy() {
	p := &providers.OAuthProfile{
		TokenEndpointAuthMethod: "private_key_jwt",
		Certificate:             &inboundmodel.Certificate{Type: cert.CertificateTypeJWKS, Value: "{}"},
	}
	assert.NoError(suite.T(), validateTokenEndpointAuthMethod(p, false))
}

func (suite *InboundClientServiceTestSuite) TestValidateTokenEndpointAuthMethod_PrivateKeyJWTMissingCert() {
	p := &providers.OAuthProfile{TokenEndpointAuthMethod: "private_key_jwt"}
	err := validateTokenEndpointAuthMethod(p, false)
	assert.ErrorIs(suite.T(), err, ErrOAuthPrivateKeyJWTRequiresCertificate)
}

func (suite *InboundClientServiceTestSuite) TestValidateTokenEndpointAuthMethod_PrivateKeyJWTWithSecret() {
	p := &providers.OAuthProfile{
		TokenEndpointAuthMethod: "private_key_jwt",
		Certificate:             &inboundmodel.Certificate{Type: cert.CertificateTypeJWKS, Value: "{}"},
	}
	err := validateTokenEndpointAuthMethod(p, true)
	assert.ErrorIs(suite.T(), err, ErrOAuthPrivateKeyJWTCannotHaveClientSecret)
}

func (suite *InboundClientServiceTestSuite) TestValidateTokenEndpointAuthMethod_NoneRequiresPublicClient() {
	p := &providers.OAuthProfile{TokenEndpointAuthMethod: "none"}
	err := validateTokenEndpointAuthMethod(p, false)
	assert.ErrorIs(suite.T(), err, ErrOAuthNoneAuthRequiresPublicClient)
}

func (suite *InboundClientServiceTestSuite) TestValidateTokenEndpointAuthMethod_NoneAllowsCert() {
	// A certificate is allowed under none auth (e.g. to encrypt tokens to a public client's key);
	// only a client secret is rejected.
	p := &providers.OAuthProfile{
		TokenEndpointAuthMethod: "none",
		PublicClient:            true,
		Certificate:             &inboundmodel.Certificate{Type: cert.CertificateTypeJWKS, Value: "{}"},
	}
	assert.NoError(suite.T(), validateTokenEndpointAuthMethod(p, false))
}

func (suite *InboundClientServiceTestSuite) TestValidateTokenEndpointAuthMethod_NoneRejectsSecret() {
	p := &providers.OAuthProfile{
		TokenEndpointAuthMethod: "none",
		PublicClient:            true,
	}
	err := validateTokenEndpointAuthMethod(p, true)
	assert.ErrorIs(suite.T(), err, ErrOAuthNoneAuthCannotHaveSecret)
}

func (suite *InboundClientServiceTestSuite) TestValidateTokenEndpointAuthMethod_NoneClientCredentialsRejected() {
	p := &providers.OAuthProfile{
		TokenEndpointAuthMethod: "none",
		PublicClient:            true,
		GrantTypes:              []string{"client_credentials"},
	}
	err := validateTokenEndpointAuthMethod(p, false)
	assert.ErrorIs(suite.T(), err, ErrOAuthClientCredentialsCannotUseNoneAuth)
}

func (suite *InboundClientServiceTestSuite) TestValidateTokenEndpointAuthMethod_NoneJWTBearerRejected() {
	p := &providers.OAuthProfile{
		TokenEndpointAuthMethod: "none",
		PublicClient:            true,
		GrantTypes:              []string{string(providers.GrantTypeJWTBearer)},
	}
	err := validateTokenEndpointAuthMethod(p, false)
	assert.ErrorIs(suite.T(), err, ErrOAuthClientJWTBearerCannotUseNoneAuth)
}

func (suite *InboundClientServiceTestSuite) TestValidateTokenEndpointAuthMethod_NoneCIBARejected() {
	p := &providers.OAuthProfile{
		TokenEndpointAuthMethod: "none",
		PublicClient:            true,
		GrantTypes: []string{
			string(providers.GrantTypeAuthorizationCode),
			string(providers.GrantTypeCIBA),
		},
	}
	err := validateTokenEndpointAuthMethod(p, false)
	assert.ErrorIs(suite.T(), err, ErrOAuthClientCIBACannotUseNoneAuth)
}

func (suite *InboundClientServiceTestSuite) TestValidateTokenEndpointAuthMethod_ClientSecretCIBAAllowed() {
	p := &providers.OAuthProfile{
		TokenEndpointAuthMethod: "client_secret_basic",
		GrantTypes:              []string{string(providers.GrantTypeCIBA)},
	}
	err := validateTokenEndpointAuthMethod(p, true)
	assert.NoError(suite.T(), err)
}

func (suite *InboundClientServiceTestSuite) TestValidateTokenEndpointAuthMethod_NoneIDJAGConfigRejected() {
	p := &providers.OAuthProfile{
		TokenEndpointAuthMethod: "none",
		PublicClient:            true,
		Token: &providers.OAuthTokenConfig{
			IDJAG: &providers.IDJAGConfig{Enabled: true},
		},
	}
	err := validateTokenEndpointAuthMethod(p, false)
	assert.ErrorIs(suite.T(), err, ErrOAuthClientIDJAGCannotUseNoneAuth)
}

// validateUserInfoConfig — happy paths

func (suite *InboundClientServiceTestSuite) TestValidateUserInfoConfig_NilUserInfo() {
	assert.NoError(suite.T(),
		validateUserInfoConfig(context.Background(), &providers.OAuthProfile{}, suite.cryptoMock, suite.jweService))
}

func (suite *InboundClientServiceTestSuite) TestValidateUserInfoConfig_PlainJSON() {
	p := &providers.OAuthProfile{
		UserInfo: &providers.UserInfoConfig{ResponseType: providers.UserInfoResponseTypeJSON},
	}
	assert.NoError(suite.T(), validateUserInfoConfig(context.Background(), p, suite.cryptoMock, suite.jweService))
}

func (suite *InboundClientServiceTestSuite) TestValidateUserInfoConfig_JWSHappy() {
	p := &providers.OAuthProfile{
		UserInfo: &providers.UserInfoConfig{
			ResponseType: providers.UserInfoResponseTypeJWS,
			SigningAlg:   "RS256",
		},
	}
	assert.NoError(suite.T(), validateUserInfoConfig(context.Background(), p, suite.cryptoMock, suite.jweService))
}

func (suite *InboundClientServiceTestSuite) TestValidateUserInfoConfig_JWEHappy() {
	p := &providers.OAuthProfile{
		Certificate: &inboundmodel.Certificate{Type: cert.CertificateTypeJWKS, Value: "{}"},
		UserInfo: &providers.UserInfoConfig{
			ResponseType:  providers.UserInfoResponseTypeJWE,
			EncryptionAlg: "RSA-OAEP-256",
			EncryptionEnc: "A256GCM",
		},
	}
	assert.NoError(suite.T(), validateUserInfoConfig(context.Background(), p, suite.cryptoMock, suite.jweService))
}

func (suite *InboundClientServiceTestSuite) TestValidateUserInfoConfig_NestedJWTHappy() {
	p := &providers.OAuthProfile{
		Certificate: &inboundmodel.Certificate{Type: cert.CertificateTypeJWKS, Value: "{}"},
		UserInfo: &providers.UserInfoConfig{
			ResponseType:  providers.UserInfoResponseTypeNESTEDJWT,
			SigningAlg:    "RS256",
			EncryptionAlg: "RSA-OAEP-256",
			EncryptionEnc: "A256GCM",
		},
	}
	assert.NoError(suite.T(), validateUserInfoConfig(context.Background(), p, suite.cryptoMock, suite.jweService))
}

func (suite *InboundClientServiceTestSuite) TestValidateUserInfoConfig_NestedJWTWithoutSigningAlg() {
	p := &providers.OAuthProfile{
		Certificate: &inboundmodel.Certificate{Type: cert.CertificateTypeJWKS, Value: "{}"},
		UserInfo: &providers.UserInfoConfig{
			ResponseType:  providers.UserInfoResponseTypeNESTEDJWT,
			EncryptionAlg: "RSA-OAEP-256",
			EncryptionEnc: "A256GCM",
		},
	}
	assert.NoError(suite.T(), validateUserInfoConfig(context.Background(), p, suite.cryptoMock, suite.jweService))
}

// validateUserInfoConfig — error paths

func (suite *InboundClientServiceTestSuite) TestValidateUserInfoConfig_UnsupportedSigningAlg() {
	p := &providers.OAuthProfile{
		UserInfo: &providers.UserInfoConfig{SigningAlg: "BOGUS"},
	}
	assert.ErrorIs(suite.T(), validateUserInfoConfig(context.Background(), p, suite.cryptoMock, suite.jweService),
		ErrOAuthUserInfoUnsupportedSigningAlg)
}

// TestConfiguredSigningAlgorithms covers the algorithms derived from the deployment's configured
// keys, including deduplication across keys sharing an algorithm and the failure path when the
// keys cannot be read, where no algorithm can be treated as usable.
func (suite *InboundClientServiceTestSuite) TestConfiguredSigningAlgorithms() {
	suite.Run("DerivesAndDeduplicates", func() {
		cryptoMock := cryptomock.NewRuntimeCryptoProviderMock(suite.T())
		cryptoMock.EXPECT().GetPublicKeys(mock.Anything, providers.PublicKeyFilter{}).Return(
			[]providers.PublicKeyInfo{
				{KeyID: "rsa-1", Algorithm: "RS256"},
				{KeyID: "ec-1", Algorithm: "ES256"},
				{KeyID: "rsa-2", Algorithm: "RS256"},
				{KeyID: "no-alg", Algorithm: ""},
			}, nil).Once()

		algs, err := configuredSigningAlgorithms(context.Background(), cryptoMock)
		assert.NoError(suite.T(), err)
		assert.Equal(suite.T(), []string{"RS256", "ES256"}, algs)
	})

	suite.Run("ReturnsErrorWhenKeysUnavailable", func() {
		cryptoMock := cryptomock.NewRuntimeCryptoProviderMock(suite.T())
		cryptoMock.EXPECT().GetPublicKeys(mock.Anything, providers.PublicKeyFilter{}).
			Return(nil, errors.New("keystore unavailable")).Once()

		algs, err := configuredSigningAlgorithms(context.Background(), cryptoMock)
		assert.Nil(suite.T(), algs)
		assert.ErrorContains(suite.T(), err, "keystore unavailable")
	})
}

// TestValidateSigningAlgWhenKeysUnavailable verifies that a keystore failure surfaces as the
// lookup error rather than an unsupported-algorithm verdict, so the caller reports an operational
// fault instead of rejecting the client's metadata as invalid.
func (suite *InboundClientServiceTestSuite) TestValidateSigningAlgWhenKeysUnavailable() {
	cryptoMock := cryptomock.NewRuntimeCryptoProviderMock(suite.T())
	cryptoMock.EXPECT().GetPublicKeys(mock.Anything, providers.PublicKeyFilter{}).
		Return(nil, errors.New("keystore unavailable")).Twice()

	idTokenProfile := &providers.OAuthProfile{
		Token: &providers.OAuthTokenConfig{
			IDToken: &providers.IDTokenConfig{SigningAlg: "RS256"},
		},
	}
	idTokenErr := validateIDTokenConfig(context.Background(), idTokenProfile, cryptoMock, suite.jweService)
	assert.ErrorContains(suite.T(), idTokenErr, "keystore unavailable")
	assert.NotErrorIs(suite.T(), idTokenErr, ErrOAuthIDTokenUnsupportedSigningAlg)

	userInfoProfile := &providers.OAuthProfile{
		UserInfo: &providers.UserInfoConfig{SigningAlg: "RS256"},
	}
	userInfoErr := validateUserInfoConfig(context.Background(), userInfoProfile, cryptoMock, suite.jweService)
	assert.ErrorContains(suite.T(), userInfoErr, "keystore unavailable")
	assert.NotErrorIs(suite.T(), userInfoErr, ErrOAuthUserInfoUnsupportedSigningAlg)
}

// TestValidateUserInfoConfig_AlgWithoutConfiguredKey covers an algorithm the crypto provider can
// compute but the deployment has no key for. Validating against the configured keys instead of the
// provider's capability list is what stops a client registering an algorithm nothing can sign.
func (suite *InboundClientServiceTestSuite) TestValidateUserInfoConfig_AlgWithoutConfiguredKey() {
	p := &providers.OAuthProfile{
		UserInfo: &providers.UserInfoConfig{SigningAlg: "PS256"},
	}
	assert.ErrorIs(suite.T(), validateUserInfoConfig(context.Background(), p, suite.cryptoMock, suite.jweService),
		ErrOAuthUserInfoUnsupportedSigningAlg)
}

// TestValidateIDTokenConfig_SigningAlg covers ID token signing algorithm validation on the shared
// inbound client path, so the management, agent and DCR routes all reject unusable algorithms.
func (suite *InboundClientServiceTestSuite) TestValidateIDTokenConfig_SigningAlg() {
	testCases := []struct {
		name      string
		alg       string
		expectErr bool
	}{
		{name: "ConfiguredAlgAccepted", alg: "ES256"},
		{name: "PreferredAlgAccepted", alg: "RS256"},
		{name: "EmptyAlgAccepted", alg: ""},
		{name: "AlgWithoutConfiguredKeyRejected", alg: "PS256", expectErr: true},
		{name: "NotAnAlgorithmRejected", alg: "bogus-alg", expectErr: true},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			p := &providers.OAuthProfile{
				Token: &providers.OAuthTokenConfig{
					IDToken: &providers.IDTokenConfig{SigningAlg: tc.alg},
				},
			}
			err := validateIDTokenConfig(context.Background(), p, suite.cryptoMock, suite.jweService)
			if tc.expectErr {
				assert.ErrorIs(suite.T(), err, ErrOAuthIDTokenUnsupportedSigningAlg)
			} else {
				assert.NoError(suite.T(), err)
			}
		})
	}
}

func (suite *InboundClientServiceTestSuite) TestValidateUserInfoConfig_EncryptionEncWithoutAlg() {
	p := &providers.OAuthProfile{
		UserInfo: &providers.UserInfoConfig{EncryptionEnc: "A256GCM"},
	}
	assert.ErrorIs(suite.T(), validateUserInfoConfig(context.Background(), p, suite.cryptoMock, suite.jweService),
		ErrOAuthUserInfoEncryptionEncRequiresAlg)
}

func (suite *InboundClientServiceTestSuite) TestValidateUserInfoConfig_UnsupportedEncryptionAlg() {
	p := &providers.OAuthProfile{
		UserInfo: &providers.UserInfoConfig{EncryptionAlg: "BOGUS", EncryptionEnc: "A256GCM"},
	}
	assert.ErrorIs(suite.T(), validateUserInfoConfig(context.Background(), p, suite.cryptoMock, suite.jweService),
		ErrOAuthUserInfoUnsupportedEncryptionAlg)
}

func (suite *InboundClientServiceTestSuite) TestValidateUserInfoConfig_EncryptionAlgWithoutEnc() {
	p := &providers.OAuthProfile{
		UserInfo: &providers.UserInfoConfig{EncryptionAlg: "RSA-OAEP-256"},
	}
	assert.ErrorIs(suite.T(), validateUserInfoConfig(context.Background(), p, suite.cryptoMock, suite.jweService),
		ErrOAuthUserInfoEncryptionAlgRequiresEnc)
}

func (suite *InboundClientServiceTestSuite) TestValidateUserInfoConfig_UnsupportedEncryptionEnc() {
	p := &providers.OAuthProfile{
		UserInfo: &providers.UserInfoConfig{EncryptionAlg: "RSA-OAEP-256", EncryptionEnc: "BOGUS"},
	}
	assert.ErrorIs(suite.T(), validateUserInfoConfig(context.Background(), p, suite.cryptoMock, suite.jweService),
		ErrOAuthUserInfoUnsupportedEncryptionEnc)
}

func (suite *InboundClientServiceTestSuite) TestValidateUserInfoConfig_EncryptionRequiresCertificate() {
	p := &providers.OAuthProfile{
		UserInfo: &providers.UserInfoConfig{EncryptionAlg: "RSA-OAEP-256", EncryptionEnc: "A256GCM"},
	}
	assert.ErrorIs(suite.T(), validateUserInfoConfig(context.Background(), p, suite.cryptoMock, suite.jweService),
		ErrOAuthUserInfoEncryptionRequiresCertificate)
}

func (suite *InboundClientServiceTestSuite) TestValidateUserInfoConfig_JWKSURISSRFRejection() {
	p := &providers.OAuthProfile{
		Certificate: &inboundmodel.Certificate{Type: cert.CertificateTypeJWKSURI, Value: "http://127.0.0.1/jwks"},
		UserInfo: &providers.UserInfoConfig{
			EncryptionAlg: "RSA-OAEP-256", EncryptionEnc: "A256GCM",
		},
	}
	assert.ErrorIs(suite.T(), validateUserInfoConfig(context.Background(), p, suite.cryptoMock, suite.jweService),
		ErrOAuthUserInfoJWKSURINotSSRFSafe)
}

func (suite *InboundClientServiceTestSuite) TestValidateUserInfoConfig_JWSWithoutSigningAlg() {
	p := &providers.OAuthProfile{
		UserInfo: &providers.UserInfoConfig{ResponseType: providers.UserInfoResponseTypeJWS},
	}
	assert.NoError(suite.T(), validateUserInfoConfig(context.Background(), p, suite.cryptoMock, suite.jweService))
}

func (suite *InboundClientServiceTestSuite) TestValidateUserInfoConfig_JWEMissingEncryption() {
	p := &providers.OAuthProfile{
		UserInfo: &providers.UserInfoConfig{ResponseType: providers.UserInfoResponseTypeJWE},
	}
	assert.ErrorIs(suite.T(), validateUserInfoConfig(context.Background(), p, suite.cryptoMock, suite.jweService),
		ErrOAuthUserInfoJWERequiresEncryption)
}

func (suite *InboundClientServiceTestSuite) TestValidateUserInfoConfig_NestedJWTMissingFields() {
	p := &providers.OAuthProfile{
		UserInfo: &providers.UserInfoConfig{ResponseType: providers.UserInfoResponseTypeNESTEDJWT},
	}
	assert.ErrorIs(suite.T(), validateUserInfoConfig(context.Background(), p, suite.cryptoMock, suite.jweService),
		ErrOAuthUserInfoNestedJWTRequiresAll)
}

func (suite *InboundClientServiceTestSuite) TestValidateUserInfoConfig_UnsupportedResponseType() {
	p := &providers.OAuthProfile{
		UserInfo: &providers.UserInfoConfig{ResponseType: "BOGUS"},
	}
	assert.ErrorIs(suite.T(), validateUserInfoConfig(context.Background(), p, suite.cryptoMock, suite.jweService),
		ErrOAuthUserInfoUnsupportedResponseType)
}

func (suite *InboundClientServiceTestSuite) TestValidateUserInfoConfig_SigningAlgRequiresResponseType() {
	p := &providers.OAuthProfile{
		UserInfo: &providers.UserInfoConfig{SigningAlg: "RS256"},
	}
	assert.ErrorIs(suite.T(), validateUserInfoConfig(context.Background(), p, suite.cryptoMock, suite.jweService),
		ErrOAuthUserInfoAlgRequiresResponseType)
}

func (suite *InboundClientServiceTestSuite) TestValidateUserInfoConfig_EncryptionAlgRequiresResponseType() {
	p := &providers.OAuthProfile{
		Certificate: &inboundmodel.Certificate{Type: cert.CertificateTypeJWKS, Value: "{}"},
		UserInfo: &providers.UserInfoConfig{
			EncryptionAlg: "RSA-OAEP-256", EncryptionEnc: "A256GCM",
		},
	}
	assert.ErrorIs(suite.T(), validateUserInfoConfig(context.Background(), p, suite.cryptoMock, suite.jweService),
		ErrOAuthUserInfoAlgRequiresResponseType)
}

func (suite *InboundClientServiceTestSuite) TestValidateUserInfoConfig_AllAlgsRequireResponseType() {
	p := &providers.OAuthProfile{
		Certificate: &inboundmodel.Certificate{Type: cert.CertificateTypeJWKS, Value: "{}"},
		UserInfo: &providers.UserInfoConfig{
			SigningAlg: "RS256", EncryptionAlg: "RSA-OAEP-256", EncryptionEnc: "A256GCM",
		},
	}
	assert.ErrorIs(suite.T(), validateUserInfoConfig(context.Background(), p, suite.cryptoMock, suite.jweService),
		ErrOAuthUserInfoAlgRequiresResponseType)
}

// validateIDTokenConfig — happy paths

func (suite *InboundClientServiceTestSuite) TestValidateIDTokenConfig_NilToken() {
	assert.NoError(suite.T(),
		validateIDTokenConfig(context.Background(), &providers.OAuthProfile{}, suite.cryptoMock, suite.jweService))
}

func (suite *InboundClientServiceTestSuite) TestValidateIDTokenConfig_NilIDToken() {
	p := &providers.OAuthProfile{
		Token: &providers.OAuthTokenConfig{},
	}
	assert.NoError(suite.T(), validateIDTokenConfig(context.Background(), p, suite.cryptoMock, suite.jweService))
}

func (suite *InboundClientServiceTestSuite) TestValidateIDTokenConfig_NoEncryption() {
	p := &providers.OAuthProfile{
		Token: &providers.OAuthTokenConfig{IDToken: &providers.IDTokenConfig{ValidityPeriod: 3600}},
	}
	assert.NoError(suite.T(), validateIDTokenConfig(context.Background(), p, suite.cryptoMock, suite.jweService))
}

func (suite *InboundClientServiceTestSuite) TestValidateIDTokenConfig_ValidAlgEncWithCert() {
	p := &providers.OAuthProfile{
		Certificate: &inboundmodel.Certificate{Type: cert.CertificateTypeJWKS, Value: "{}"},
		Token: &providers.OAuthTokenConfig{IDToken: &providers.IDTokenConfig{
			ResponseType:  providers.IDTokenResponseTypeJWE,
			EncryptionAlg: "RSA-OAEP-256",
			EncryptionEnc: "A256GCM",
		}},
	}
	assert.NoError(suite.T(), validateIDTokenConfig(context.Background(), p, suite.cryptoMock, suite.jweService))
}

// validateIDTokenConfig — error paths

func (suite *InboundClientServiceTestSuite) TestValidateIDTokenConfig_EncryptionEncWithoutAlg() {
	p := &providers.OAuthProfile{
		Token: &providers.OAuthTokenConfig{IDToken: &providers.IDTokenConfig{
			ResponseType:  providers.IDTokenResponseTypeJWE,
			EncryptionEnc: "A256GCM",
		}},
	}
	assert.ErrorIs(suite.T(),
		validateIDTokenConfig(context.Background(),
			p, suite.cryptoMock, suite.jweService), ErrOAuthIDTokenEncryptionEncRequiresAlg)
}

func (suite *InboundClientServiceTestSuite) TestValidateIDTokenConfig_EncryptionAlgWithoutEnc() {
	p := &providers.OAuthProfile{
		Certificate: &inboundmodel.Certificate{Type: cert.CertificateTypeJWKS, Value: "{}"},
		Token: &providers.OAuthTokenConfig{IDToken: &providers.IDTokenConfig{
			ResponseType:  providers.IDTokenResponseTypeJWE,
			EncryptionAlg: "RSA-OAEP-256",
		}},
	}
	assert.ErrorIs(suite.T(),
		validateIDTokenConfig(context.Background(),
			p, suite.cryptoMock, suite.jweService), ErrOAuthIDTokenEncryptionAlgRequiresEnc)
}

func (suite *InboundClientServiceTestSuite) TestValidateIDTokenConfig_UnsupportedEncryptionAlg() {
	p := &providers.OAuthProfile{
		Certificate: &inboundmodel.Certificate{Type: cert.CertificateTypeJWKS, Value: "{}"},
		Token: &providers.OAuthTokenConfig{IDToken: &providers.IDTokenConfig{
			ResponseType:  providers.IDTokenResponseTypeJWE,
			EncryptionAlg: "BOGUS",
			EncryptionEnc: "A256GCM",
		}},
	}
	assert.ErrorIs(suite.T(),
		validateIDTokenConfig(context.Background(),
			p, suite.cryptoMock, suite.jweService), ErrOAuthIDTokenUnsupportedEncryptionAlg)
}

func (suite *InboundClientServiceTestSuite) TestValidateIDTokenConfig_UnsupportedEncryptionEnc() {
	p := &providers.OAuthProfile{
		Certificate: &inboundmodel.Certificate{Type: cert.CertificateTypeJWKS, Value: "{}"},
		Token: &providers.OAuthTokenConfig{IDToken: &providers.IDTokenConfig{
			ResponseType:  providers.IDTokenResponseTypeJWE,
			EncryptionAlg: "RSA-OAEP-256",
			EncryptionEnc: "BOGUS",
		}},
	}
	assert.ErrorIs(suite.T(),
		validateIDTokenConfig(context.Background(),
			p, suite.cryptoMock, suite.jweService), ErrOAuthIDTokenUnsupportedEncryptionEnc)
}

func (suite *InboundClientServiceTestSuite) TestValidateIDTokenConfig_EncryptionRequiresCertificate() {
	p := &providers.OAuthProfile{
		Token: &providers.OAuthTokenConfig{IDToken: &providers.IDTokenConfig{
			ResponseType:  providers.IDTokenResponseTypeJWE,
			EncryptionAlg: "RSA-OAEP-256",
			EncryptionEnc: "A256GCM",
		}},
	}
	assert.ErrorIs(suite.T(),
		validateIDTokenConfig(context.Background(),
			p, suite.cryptoMock, suite.jweService), ErrOAuthIDTokenEncryptionRequiresCertificate)
}

func (suite *InboundClientServiceTestSuite) TestValidateIDTokenConfig_JWKSURISSRFRejection() {
	p := &providers.OAuthProfile{
		Certificate: &inboundmodel.Certificate{Type: cert.CertificateTypeJWKSURI, Value: "http://127.0.0.1/jwks"},
		Token: &providers.OAuthTokenConfig{IDToken: &providers.IDTokenConfig{
			ResponseType:  providers.IDTokenResponseTypeJWE,
			EncryptionAlg: "RSA-OAEP-256",
			EncryptionEnc: "A256GCM",
		}},
	}
	assert.ErrorIs(suite.T(),
		validateIDTokenConfig(context.Background(), p, suite.cryptoMock, suite.jweService),
		ErrOAuthIDTokenJWKSURINotSSRFSafe)
}

func (suite *InboundClientServiceTestSuite) TestValidateIDTokenConfig_EmptyResponseType_DefaultsToJWT() {
	p := &providers.OAuthProfile{
		Token: &providers.OAuthTokenConfig{IDToken: &providers.IDTokenConfig{ValidityPeriod: 3600}},
	}
	assert.NoError(suite.T(), validateIDTokenConfig(context.Background(), p, suite.cryptoMock, suite.jweService))
}

func (suite *InboundClientServiceTestSuite) TestValidateIDTokenConfig_JWTResponseType_NoEncryption() {
	p := &providers.OAuthProfile{
		Token: &providers.OAuthTokenConfig{IDToken: &providers.IDTokenConfig{
			ResponseType: providers.IDTokenResponseTypeJWT,
		}},
	}
	assert.NoError(suite.T(), validateIDTokenConfig(context.Background(), p, suite.cryptoMock, suite.jweService))
}

func (suite *InboundClientServiceTestSuite) TestValidateIDTokenConfig_JWTResponseType_WithEncryptionAlg() {
	p := &providers.OAuthProfile{
		Token: &providers.OAuthTokenConfig{IDToken: &providers.IDTokenConfig{
			ResponseType:  providers.IDTokenResponseTypeJWT,
			EncryptionAlg: "RSA-OAEP-256",
		}},
	}
	assert.ErrorIs(suite.T(),
		validateIDTokenConfig(context.Background(),
			p, suite.cryptoMock, suite.jweService), ErrOAuthIDTokenEncryptionFieldsNotAllowed)
}

func (suite *InboundClientServiceTestSuite) TestValidateIDTokenConfig_NESTEDJWTResponseType_ValidFullConfig() {
	p := &providers.OAuthProfile{
		Certificate: &inboundmodel.Certificate{Type: cert.CertificateTypeJWKS, Value: "{}"},
		Token: &providers.OAuthTokenConfig{IDToken: &providers.IDTokenConfig{
			ResponseType:  providers.IDTokenResponseTypeNESTEDJWT,
			EncryptionAlg: "RSA-OAEP-256",
			EncryptionEnc: "A256GCM",
		}},
	}
	assert.NoError(suite.T(), validateIDTokenConfig(context.Background(), p, suite.cryptoMock, suite.jweService))
}

func (suite *InboundClientServiceTestSuite) TestValidateIDTokenConfig_NESTEDJWTResponseType_MissingAlg() {
	p := &providers.OAuthProfile{
		Certificate: &inboundmodel.Certificate{Type: cert.CertificateTypeJWKS, Value: "{}"},
		Token: &providers.OAuthTokenConfig{IDToken: &providers.IDTokenConfig{
			ResponseType:  providers.IDTokenResponseTypeNESTEDJWT,
			EncryptionEnc: "A256GCM",
		}},
	}
	assert.ErrorIs(suite.T(),
		validateIDTokenConfig(context.Background(),
			p, suite.cryptoMock, suite.jweService), ErrOAuthIDTokenEncryptionEncRequiresAlg)
}

func (suite *InboundClientServiceTestSuite) TestValidateIDTokenConfig_UnsupportedResponseType() {
	p := &providers.OAuthProfile{
		Token: &providers.OAuthTokenConfig{IDToken: &providers.IDTokenConfig{
			ResponseType: "INVALID",
		}},
	}
	assert.ErrorIs(suite.T(),
		validateIDTokenConfig(context.Background(),
			p, suite.cryptoMock, suite.jweService), ErrOAuthIDTokenUnsupportedResponseType)
}

func (suite *InboundClientServiceTestSuite) TestResolveUserInfo_DefaultsResponseTypeToJSON() {
	out := resolveUserInfo(nil, nil)
	assert.Equal(suite.T(), providers.UserInfoResponseTypeJSON, out.ResponseType)
}

func (suite *InboundClientServiceTestSuite) TestResolveUserInfo_DefaultsResponseTypeToJSONForPartialConfig() {
	out := resolveUserInfo(&providers.UserInfoConfig{UserAttributes: []string{"email"}}, nil)
	assert.Equal(suite.T(), providers.UserInfoResponseTypeJSON, out.ResponseType)
}

func (suite *InboundClientServiceTestSuite) TestResolveUserInfo_PreservesExplicitResponseType() {
	in := &providers.UserInfoConfig{ResponseType: providers.UserInfoResponseTypeJWS, SigningAlg: "RS256"}
	out := resolveUserInfo(in, nil)
	assert.Equal(suite.T(), providers.UserInfoResponseTypeJWS, out.ResponseType)
}

func (suite *InboundClientServiceTestSuite) TestResolveUserInfo_FallsBackToIDTokenAttributes() {
	idToken := &providers.IDTokenConfig{UserAttributes: []string{"email"}}
	out := resolveUserInfo(&providers.UserInfoConfig{}, idToken)
	assert.Equal(suite.T(), []string{"email"}, out.UserAttributes)
	assert.Equal(suite.T(), providers.UserInfoResponseTypeJSON, out.ResponseType)
}

func (suite *InboundClientServiceTestSuite) TestResolveUserInfo_PreservesUserAttributesOverIDToken() {
	idToken := &providers.IDTokenConfig{UserAttributes: []string{"sub"}}
	out := resolveUserInfo(&providers.UserInfoConfig{UserAttributes: []string{"email"}}, idToken)
	assert.Equal(suite.T(), []string{"email"}, out.UserAttributes)
}

// validateOAuthProfile — verifies UserInfo validation is wired in.

func (suite *InboundClientServiceTestSuite) TestValidateOAuthProfile_PropagatesUserInfoErrors() {
	p := &providers.OAuthProfile{
		RedirectURIs:            []string{"https://app.example.com/cb"},
		GrantTypes:              []string{"authorization_code"},
		ResponseTypes:           []string{"code"},
		TokenEndpointAuthMethod: "client_secret_basic",
		UserInfo:                &providers.UserInfoConfig{SigningAlg: "BOGUS"},
	}
	assert.ErrorIs(suite.T(),
		validateOAuthProfile(context.Background(), p, true, suite.cryptoMock, suite.jweService, false),
		ErrOAuthUserInfoUnsupportedSigningAlg)
}

func (suite *InboundClientServiceTestSuite) TestValidateOAuthProfile_IDJAGRequiresTokenExchange() {
	p := &providers.OAuthProfile{
		RedirectURIs:            []string{"https://app.example.com/cb"},
		GrantTypes:              []string{"authorization_code"},
		ResponseTypes:           []string{"code"},
		TokenEndpointAuthMethod: "client_secret_basic",
		Token: &providers.OAuthTokenConfig{
			IDJAG: &providers.IDJAGConfig{Enabled: true},
		},
	}
	assert.ErrorIs(suite.T(),
		validateOAuthProfile(context.Background(), p, true, suite.cryptoMock, suite.jweService, false),
		ErrOAuthClientIDJAGRequiresTokenExchange)
}

func (suite *InboundClientServiceTestSuite) TestValidateIDJAGConfig() {
	tokenExchange := string(providers.GrantTypeTokenExchange)
	audiences := []string{"https://target-rs.example.com"}
	cases := []struct {
		name       string
		grantTypes []string
		token      *providers.OAuthTokenConfig
		wantErr    error
	}{
		{name: "no token config", grantTypes: []string{"client_credentials"}},
		{
			name: "no ID-JAG config", grantTypes: []string{"client_credentials"},
			token: &providers.OAuthTokenConfig{},
		},
		{
			name: "ID-JAG disabled without token exchange or audiences", grantTypes: []string{"client_credentials"},
			token: &providers.OAuthTokenConfig{IDJAG: &providers.IDJAGConfig{Enabled: false}},
		},
		{
			name:       "ID-JAG enabled with token exchange and audiences",
			grantTypes: []string{"client_credentials", tokenExchange},
			token: &providers.OAuthTokenConfig{
				IDJAG: &providers.IDJAGConfig{Enabled: true, AllowedAudiences: audiences},
			},
		},
		{
			name:       "ID-JAG enabled with token exchange and no audiences",
			grantTypes: []string{"client_credentials", tokenExchange},
			token:      &providers.OAuthTokenConfig{IDJAG: &providers.IDJAGConfig{Enabled: true}},
			wantErr:    ErrOAuthClientIDJAGRequiresAllowedAudience,
		},
		{
			name:       "ID-JAG enabled with token exchange and empty audiences",
			grantTypes: []string{"client_credentials", tokenExchange},
			token: &providers.OAuthTokenConfig{
				IDJAG: &providers.IDJAGConfig{Enabled: true, AllowedAudiences: []string{}},
			},
			wantErr: ErrOAuthClientIDJAGRequiresAllowedAudience,
		},
		{
			name:       "ID-JAG enabled with a blank audience",
			grantTypes: []string{"client_credentials", tokenExchange},
			token: &providers.OAuthTokenConfig{
				IDJAG: &providers.IDJAGConfig{Enabled: true, AllowedAudiences: []string{audiences[0], "  "}},
			},
			wantErr: ErrOAuthClientIDJAGRequiresAllowedAudience,
		},
		{
			name:       "ID-JAG enabled with only an empty audience",
			grantTypes: []string{"client_credentials", tokenExchange},
			token: &providers.OAuthTokenConfig{
				IDJAG: &providers.IDJAGConfig{Enabled: true, AllowedAudiences: []string{""}},
			},
			wantErr: ErrOAuthClientIDJAGRequiresAllowedAudience,
		},
		{
			name: "ID-JAG enabled without token exchange", grantTypes: []string{"client_credentials"},
			token:   &providers.OAuthTokenConfig{IDJAG: &providers.IDJAGConfig{Enabled: true}},
			wantErr: ErrOAuthClientIDJAGRequiresTokenExchange,
		},
		{
			name: "ID-JAG enabled with jwt-bearer only", grantTypes: []string{string(providers.GrantTypeJWTBearer)},
			token:   &providers.OAuthTokenConfig{IDJAG: &providers.IDJAGConfig{Enabled: true}},
			wantErr: ErrOAuthClientIDJAGRequiresTokenExchange,
		},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			err := validateIDJAGConfig(&providers.OAuthProfile{GrantTypes: tc.grantTypes, Token: tc.token})
			if tc.wantErr != nil {
				assert.ErrorIs(suite.T(), err, tc.wantErr)
				return
			}
			assert.NoError(suite.T(), err)
		})
	}
}

func (suite *InboundClientServiceTestSuite) TestValidateOAuthProfile_NilProfile() {
	assert.NoError(suite.T(),
		validateOAuthProfile(context.Background(), nil, false, suite.cryptoMock, suite.jweService, false))
}

// ----- BuildOAuthClient -----

func (suite *InboundClientServiceTestSuite) TestBuildOAuthClient_MapsAllFields() {
	dao := &providers.OAuthProfile{
		RedirectURIs:                       []string{"https://app/cb"},
		GrantTypes:                         []string{"authorization_code", "refresh_token"},
		ResponseTypes:                      []string{"code"},
		TokenEndpointAuthMethod:            "client_secret_basic",
		PKCERequired:                       true,
		PublicClient:                       false,
		RequirePushedAuthorizationRequests: true,
		IncludeActClaim:                    true,
		Scopes:                             []string{"openid"},
		ScopeClaims:                        map[string][]string{"profile": {"name"}},
	}
	client := BuildOAuthClient("entity-1", "client-1", "ou-1", providers.EntityCategoryApp, dao)

	assert.Equal(suite.T(), "entity-1", client.ID)
	assert.Equal(suite.T(), "client-1", client.ClientID)
	assert.Equal(suite.T(), "ou-1", client.OUID)
	assert.Equal(suite.T(), providers.EntityCategoryApp, client.EntityCategory)
	assert.True(suite.T(), client.IncludeActClaim)
	assert.Equal(suite.T(), []string{"https://app/cb"}, client.RedirectURIs)
	assert.Equal(suite.T(), providers.TokenEndpointAuthMethod("client_secret_basic"), client.TokenEndpointAuthMethod)
	assert.True(suite.T(), client.PKCERequired)
	assert.True(suite.T(), client.RequirePushedAuthorizationRequests)
	assert.Equal(suite.T(), []providers.GrantType{"authorization_code", "refresh_token"}, client.GrantTypes)
	assert.Equal(suite.T(), []providers.ResponseType{"code"}, client.ResponseTypes)
}

// ----- resolveAssertion -----

func (suite *InboundClientServiceTestSuite) TestResolveAssertion_NilInputUsesDefault() {
	out := resolveAssertion(nil, &inboundmodel.AssertionConfig{ValidityPeriod: 3600})
	assert.Equal(suite.T(), int64(3600), out.ValidityPeriod)
	assert.NotNil(suite.T(), out.UserAttributes)
}

func (suite *InboundClientServiceTestSuite) TestResolveAssertion_BothNilZeroValues() {
	out := resolveAssertion(nil, nil)
	assert.Equal(suite.T(), int64(0), out.ValidityPeriod)
	assert.NotNil(suite.T(), out.UserAttributes)
}

func (suite *InboundClientServiceTestSuite) TestResolveAssertion_InputZeroValidityFallsBack() {
	out := resolveAssertion(
		&inboundmodel.AssertionConfig{ValidityPeriod: 0, UserAttributes: []string{"sub"}},
		&inboundmodel.AssertionConfig{ValidityPeriod: 600},
	)
	assert.Equal(suite.T(), int64(600), out.ValidityPeriod)
	assert.Equal(suite.T(), []string{"sub"}, out.UserAttributes)
}

func (suite *InboundClientServiceTestSuite) TestResolveAssertion_InputOverridesDefault() {
	out := resolveAssertion(
		&inboundmodel.AssertionConfig{ValidityPeriod: 1200, UserAttributes: []string{"email"}},
		&inboundmodel.AssertionConfig{ValidityPeriod: 600},
	)
	assert.Equal(suite.T(), int64(1200), out.ValidityPeriod)
}

// ----- resolveIDJAG -----

func (suite *InboundClientServiceTestSuite) TestResolveIDJAG_NilReturnsNil() {
	assert.Nil(suite.T(), resolveIDJAG(nil))
	assert.Nil(suite.T(), resolveIDJAG(&providers.OAuthTokenConfig{}))
}

func (suite *InboundClientServiceTestSuite) TestResolveIDJAG_NegativeValidityDefaults() {
	out := resolveIDJAG(&providers.OAuthTokenConfig{
		IDJAG: &providers.IDJAGConfig{
			Enabled:          true,
			AllowedAudiences: []string{"https://rs.example.com"},
			ValidityPeriod:   -5,
		},
	})
	assert.NotNil(suite.T(), out)
	assert.True(suite.T(), out.Enabled)
	assert.Equal(suite.T(), providers.DefaultIDJAGValidityPeriod, out.ValidityPeriod)
	assert.Equal(suite.T(), []string{"https://rs.example.com"}, out.AllowedAudiences)
}

func (suite *InboundClientServiceTestSuite) TestResolveIDJAG_ZeroValidityDefaults() {
	out := resolveIDJAG(&providers.OAuthTokenConfig{
		IDJAG: &providers.IDJAGConfig{ValidityPeriod: 0},
	})
	assert.NotNil(suite.T(), out)
	assert.Equal(suite.T(), providers.DefaultIDJAGValidityPeriod, out.ValidityPeriod)
}

func (suite *InboundClientServiceTestSuite) TestResolveIDJAG_PositiveValidityPreserved() {
	out := resolveIDJAG(&providers.OAuthTokenConfig{
		IDJAG: &providers.IDJAGConfig{ValidityPeriod: 900},
	})
	assert.NotNil(suite.T(), out)
	assert.Equal(suite.T(), int64(900), out.ValidityPeriod)
}

func (suite *InboundClientServiceTestSuite) TestResolveIDJAG_PropagatesEnabled() {
	out := resolveIDJAG(&providers.OAuthTokenConfig{
		IDJAG: &providers.IDJAGConfig{
			Enabled:          true,
			AllowedAudiences: []string{"https://rs.example.com"},
		},
	})
	assert.NotNil(suite.T(), out)
	assert.True(suite.T(), out.Enabled)
	assert.Equal(suite.T(), []string{"https://rs.example.com"}, out.AllowedAudiences)
}

// ----- resolveOAuthTokens -----

func (suite *InboundClientServiceTestSuite) TestResolveOAuthTokens_NilInputUsesAssertion() {
	sysconfig.GetServerRuntime().Config.OAuth.RefreshToken.ValidityPeriod = 86400

	assertion := &inboundmodel.AssertionConfig{ValidityPeriod: 900, UserAttributes: []string{"email"}}
	at, idt, rt := resolveOAuthTokens(nil, assertion)

	assert.Equal(suite.T(), int64(900), at.UserConfig.ValidityPeriod)
	assert.Equal(suite.T(), []string{"email"}, at.UserConfig.Attributes)
	assert.Equal(suite.T(), int64(900), idt.ValidityPeriod)
	assert.Equal(suite.T(), int64(86400), rt.ValidityPeriod)
}

func (suite *InboundClientServiceTestSuite) TestResolveOAuthTokens_InputOverrides() {
	in := &providers.OAuthTokenConfig{
		AccessToken: &providers.AccessTokenConfig{
			UserConfig: &providers.AccessTokenSubConfig{ValidityPeriod: 60, Attributes: []string{"sub"}},
		},
		IDToken:      &providers.IDTokenConfig{ValidityPeriod: 120, UserAttributes: []string{"email"}},
		RefreshToken: &providers.RefreshTokenConfig{ValidityPeriod: 1800},
	}
	at, idt, rt := resolveOAuthTokens(in, &inboundmodel.AssertionConfig{ValidityPeriod: 900})
	assert.Equal(suite.T(), int64(60), at.UserConfig.ValidityPeriod)
	assert.Equal(suite.T(), int64(120), idt.ValidityPeriod)
	assert.Equal(suite.T(), int64(1800), rt.ValidityPeriod)
}

// TestResolveOAuthTokens_PreservesIDTokenAlgFields guards the field-by-field copy: an omitted
// field here is silently dropped between the API and the token builder, so the client's
// configured algorithm would never reach signing.
func (suite *InboundClientServiceTestSuite) TestResolveOAuthTokens_PreservesIDTokenAlgFields() {
	in := &providers.OAuthTokenConfig{
		IDToken: &providers.IDTokenConfig{
			ResponseType:  providers.IDTokenResponseTypeNESTEDJWT,
			SigningAlg:    "ES256",
			EncryptionAlg: "RSA-OAEP",
			EncryptionEnc: "A256GCM",
		},
	}
	_, idt, _ := resolveOAuthTokens(in, &inboundmodel.AssertionConfig{ValidityPeriod: 900})

	assert.Equal(suite.T(), providers.IDTokenResponseTypeNESTEDJWT, idt.ResponseType)
	assert.Equal(suite.T(), "ES256", idt.SigningAlg)
	assert.Equal(suite.T(), "RSA-OAEP", idt.EncryptionAlg)
	assert.Equal(suite.T(), "A256GCM", idt.EncryptionEnc)
}

func (suite *InboundClientServiceTestSuite) TestResolveOAuthTokens_NilAssertionDoesNotPanic() {
	at, idt, rt := resolveOAuthTokens(nil, nil)
	assert.NotNil(suite.T(), at)
	assert.NotNil(suite.T(), idt)
	assert.NotNil(suite.T(), rt)
}

func (suite *InboundClientServiceTestSuite) TestResolveOAuthTokens_ZeroValidityFallsBack() {
	sysconfig.GetServerRuntime().Config.OAuth.RefreshToken.ValidityPeriod = 86400

	in := &providers.OAuthTokenConfig{
		AccessToken: &providers.AccessTokenConfig{
			UserConfig: &providers.AccessTokenSubConfig{ValidityPeriod: 0},
		},
		IDToken:      &providers.IDTokenConfig{ValidityPeriod: 0},
		RefreshToken: &providers.RefreshTokenConfig{ValidityPeriod: 0},
	}
	at, idt, rt := resolveOAuthTokens(in, &inboundmodel.AssertionConfig{ValidityPeriod: 1800})
	assert.Equal(suite.T(), int64(1800), at.UserConfig.ValidityPeriod)
	assert.Equal(suite.T(), int64(1800), idt.ValidityPeriod)
	assert.Equal(suite.T(), int64(86400), rt.ValidityPeriod)
}

func (suite *InboundClientServiceTestSuite) TestResolveOAuthTokens_CarriesDefaultAudience() {
	in := &providers.OAuthTokenConfig{
		AccessToken: &providers.AccessTokenConfig{DefaultAudience: "https://api.example.com"},
	}
	at, _, _ := resolveOAuthTokens(in, &inboundmodel.AssertionConfig{ValidityPeriod: 900})
	assert.Equal(suite.T(), "https://api.example.com", at.DefaultAudience)
}

// ----- validateRedirectURIs error branches -----

// A redirect URI that is wholly a variable reference is no address, so a deployment that resolves
// references refuses one typed in.
func (suite *InboundClientServiceTestSuite) TestValidateRedirectURIs_VariableReferenceRefused() {
	p := &providers.OAuthProfile{
		RedirectURIs: []string{"var:APPLICATION_ORDERS_REDIRECT_URIS"},
		GrantTypes:   []string{"authorization_code"},
	}
	service := &inboundClientService{}
	assert.ErrorIs(suite.T(), validateRedirectURIs(service.profileToValidate(p)), ErrOAuthInvalidRedirectURI)
}

// A control plane keeps a reference to the redirect URIs each deployment holds, so it checks the
// reference as a valid address and leaves the profile it stores as it was. A secret reference, or one
// inside a longer value, is still checked as an address.
func (suite *InboundClientServiceTestSuite) TestValidateRedirectURIs_ControlPlaneKeepsAVariableReference() {
	service := &inboundClientService{}
	KeepingValueReferences()(service)
	p := &providers.OAuthProfile{
		RedirectURIs: []string{"var:APPLICATION_ORDERS_REDIRECT_URIS", "https://app/cb"},
		GrantTypes:   []string{"authorization_code"},
	}

	assert.NoError(suite.T(), validateRedirectURIs(service.profileToValidate(p)))
	assert.Equal(suite.T(), "var:APPLICATION_ORDERS_REDIRECT_URIS", p.RedirectURIs[0], "the stored profile changed")

	for _, uri := range []string{"sec:APPLICATION_ORDERS_REDIRECT_URIS", "var:NOT A NAME"} {
		p.RedirectURIs = []string{uri}
		assert.ErrorIs(suite.T(), validateRedirectURIs(service.profileToValidate(p)), ErrOAuthInvalidRedirectURI, uri)
	}
	assert.Nil(suite.T(), service.profileToValidate(nil))
}

func (suite *InboundClientServiceTestSuite) TestValidateRedirectURIs_SchemeWildcardRejected() {
	p := &providers.OAuthProfile{
		RedirectURIs: []string{"htt*://app/cb"},
		GrantTypes:   []string{"authorization_code"},
	}
	assert.ErrorIs(suite.T(), validateRedirectURIs(p), ErrOAuthInvalidRedirectURI)
}

func (suite *InboundClientServiceTestSuite) TestValidateRedirectURIs_DisallowedSchemeRejected() {
	for _, uri := range []string{
		"javascript:/alert(1)",
		"JavaScript://example.com/%0aalert(1)",
		"data:/text/html,hello",
		"vbscript:/msgbox(1)",
	} {
		p := &providers.OAuthProfile{
			RedirectURIs: []string{uri},
			GrantTypes:   []string{"authorization_code"},
		}
		assert.ErrorIs(suite.T(), validateRedirectURIs(p), ErrOAuthInvalidRedirectURI, uri)
	}
}

func (suite *InboundClientServiceTestSuite) TestValidateRedirectURIs_FragmentRejected() {
	p := &providers.OAuthProfile{
		RedirectURIs: []string{"https://app/cb#frag"},
		GrantTypes:   []string{"authorization_code"},
	}
	assert.ErrorIs(suite.T(), validateRedirectURIs(p), ErrOAuthRedirectURIFragmentNotAllowed)
}

func (suite *InboundClientServiceTestSuite) TestValidateRedirectURIs_HostWildcardRejected() {
	p := &providers.OAuthProfile{
		RedirectURIs: []string{"https://*.app.com/cb"},
		GrantTypes:   []string{"authorization_code"},
	}
	assert.ErrorIs(suite.T(), validateRedirectURIs(p), ErrOAuthInvalidRedirectURI)
}

func (suite *InboundClientServiceTestSuite) TestValidateRedirectURIs_QueryWildcardRejected() {
	p := &providers.OAuthProfile{
		RedirectURIs: []string{"https://app/cb?x=*"},
		GrantTypes:   []string{"authorization_code"},
	}
	assert.ErrorIs(suite.T(), validateRedirectURIs(p), ErrOAuthInvalidRedirectURI)
}

// ----- Host wildcard registration with allow_wildcard_redirect_uri = true -----

func (suite *InboundClientServiceTestSuite) enableWildcardConfig() {
	sysconfig.ResetServerRuntime()
	cfg := &sysconfig.Config{}
	cfg.OAuth.AllowWildcardRedirectURI = true
	suite.Require().NoError(sysconfig.InitializeServerRuntime("/tmp/test", cfg))
}

func (suite *InboundClientServiceTestSuite) TestValidateRedirectURIs_HostWildcardLabelInternal_Accepted() {
	suite.enableWildcardConfig()
	p := &providers.OAuthProfile{
		RedirectURIs:  []string{"https://tenant-app-*-*.gateway.example.com/cb"},
		GrantTypes:    []string{"authorization_code"},
		ResponseTypes: []string{"code"},
	}
	assert.NoError(suite.T(), validateRedirectURIs(p))
}

func (suite *InboundClientServiceTestSuite) TestValidateRedirectURIs_HostWildcardSimplePattern_Accepted() {
	suite.enableWildcardConfig()
	p := &providers.OAuthProfile{
		RedirectURIs:  []string{"https://app-*.example.com/cb"},
		GrantTypes:    []string{"authorization_code"},
		ResponseTypes: []string{"code"},
	}
	assert.NoError(suite.T(), validateRedirectURIs(p))
}

func (suite *InboundClientServiceTestSuite) TestValidateRedirectURIs_HostWildcardWholeLabel_Rejected() {
	suite.enableWildcardConfig()
	p := &providers.OAuthProfile{
		RedirectURIs: []string{"https://*.example.com/cb"},
		GrantTypes:   []string{"authorization_code"},
	}
	assert.ErrorIs(suite.T(), validateRedirectURIs(p), ErrOAuthInvalidRedirectURI)
}

func (suite *InboundClientServiceTestSuite) TestValidateRedirectURIs_HostWildcardInPort_Rejected() {
	suite.enableWildcardConfig()
	p := &providers.OAuthProfile{
		RedirectURIs: []string{"https://app.example.com:80*0/cb"},
		GrantTypes:   []string{"authorization_code"},
	}
	assert.ErrorIs(suite.T(), validateRedirectURIs(p), ErrOAuthInvalidRedirectURI)
}

func (suite *InboundClientServiceTestSuite) TestValidateRedirectURIs_HostWildcardWithPort_Accepted() {
	suite.enableWildcardConfig()
	p := &providers.OAuthProfile{
		RedirectURIs:  []string{"https://app-*.example.com:8443/cb"},
		GrantTypes:    []string{"authorization_code"},
		ResponseTypes: []string{"code"},
	}
	assert.NoError(suite.T(), validateRedirectURIs(p))
}

func (suite *InboundClientServiceTestSuite) TestValidateRedirectURIs_HostWildcardFlagOff_Rejected() {
	// SetupTest already initializes with AllowWildcardRedirectURI = false.
	p := &providers.OAuthProfile{
		RedirectURIs: []string{"https://app-*.example.com/cb"},
		GrantTypes:   []string{"authorization_code"},
	}
	assert.ErrorIs(suite.T(), validateRedirectURIs(p), ErrOAuthInvalidRedirectURI)
}

func (suite *InboundClientServiceTestSuite) TestValidateRedirectURIs_HostWildcardMixedWithPath_Accepted() {
	suite.enableWildcardConfig()
	p := &providers.OAuthProfile{
		RedirectURIs:  []string{"https://app-*.example.com/cb/*"},
		GrantTypes:    []string{"authorization_code"},
		ResponseTypes: []string{"code"},
	}
	assert.NoError(suite.T(), validateRedirectURIs(p))
}

func (suite *InboundClientServiceTestSuite) TestValidateRedirectURIs_MissingSchemeRejected() {
	p := &providers.OAuthProfile{
		RedirectURIs: []string{"//app/cb"},
		GrantTypes:   []string{"authorization_code"},
	}
	assert.ErrorIs(suite.T(), validateRedirectURIs(p), ErrOAuthInvalidRedirectURI)
}

func (suite *InboundClientServiceTestSuite) TestValidateRedirectURIs_AuthCodeWithoutURIs() {
	p := &providers.OAuthProfile{
		GrantTypes: []string{"authorization_code"},
	}
	assert.ErrorIs(suite.T(), validateRedirectURIs(p), ErrOAuthAuthCodeRequiresRedirectURIs)
}

// ----- containsInvalidWildcardSegment -----

func (suite *InboundClientServiceTestSuite) TestContainsInvalidWildcardSegment_PartialWildcard() {
	assert.True(suite.T(), containsInvalidWildcardSegment("/foo*"))
}

func (suite *InboundClientServiceTestSuite) TestContainsInvalidWildcardSegment_RegexMetachars() {
	assert.True(suite.T(), containsInvalidWildcardSegment("/[a-z]+"))
	assert.True(suite.T(), containsInvalidWildcardSegment("/foo|bar"))
	assert.True(suite.T(), containsInvalidWildcardSegment("/foo(x)"))
	assert.True(suite.T(), containsInvalidWildcardSegment("/foo$"))
}

func (suite *InboundClientServiceTestSuite) TestContainsInvalidWildcardSegment_Allowed() {
	assert.False(suite.T(), containsInvalidWildcardSegment("/foo/*/bar"))
	assert.False(suite.T(), containsInvalidWildcardSegment("/foo/**"))
	assert.False(suite.T(), containsInvalidWildcardSegment("/plain/path"))
}

// ----- FK validators -----

func (suite *InboundClientServiceTestSuite) TestValidateAuthFlowID_EmptyOrNoMgtIsNoOp() {
	svc := &inboundClientService{}
	assert.NoError(suite.T(), svc.validateAuthFlowID(context.Background(), ""))
}

func (suite *InboundClientServiceTestSuite) TestValidateAuthFlowID_InvalidReturnsError() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().IsValidFlow(mock.Anything, "bad-flow", providers.FlowTypeAuthentication).
		Return(false, nil)
	svc := &inboundClientService{flowMgt: flowMgt}
	assert.ErrorIs(suite.T(), svc.validateAuthFlowID(context.Background(), "bad-flow"), ErrFKInvalidAuthFlow)
}

func (suite *InboundClientServiceTestSuite) TestValidateAuthFlowID_ServerErrorPropagated() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().IsValidFlow(mock.Anything, "fid", providers.FlowTypeAuthentication).
		Return(false, &tidcommon.ServiceError{Code: "X"})
	svc := &inboundClientService{flowMgt: flowMgt}
	assert.ErrorIs(suite.T(), svc.validateAuthFlowID(context.Background(), "fid"), ErrFKFlowServerError)
}

func (suite *InboundClientServiceTestSuite) TestValidateAuthFlowID_ValidNoError() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().IsValidFlow(mock.Anything, "good", providers.FlowTypeAuthentication).
		Return(true, nil)
	svc := &inboundClientService{flowMgt: flowMgt}
	assert.NoError(suite.T(), svc.validateAuthFlowID(context.Background(), "good"))
}

func (suite *InboundClientServiceTestSuite) testValidateFlowID(
	flowType providers.FlowType,
	validateFn func(*inboundClientService, context.Context, string) error,
	invalidErr, serverErr error,
) {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().IsValidFlow(mock.Anything, "x", flowType).Return(false, nil).Once()
	flowMgt.EXPECT().IsValidFlow(mock.Anything, "y", flowType).
		Return(false, &tidcommon.ServiceError{Code: "E"}).Once()
	flowMgt.EXPECT().IsValidFlow(mock.Anything, "z", flowType).Return(true, nil).Once()
	svc := &inboundClientService{flowMgt: flowMgt}
	assert.ErrorIs(suite.T(), validateFn(svc, context.Background(), "x"), invalidErr)
	assert.ErrorIs(suite.T(), validateFn(svc, context.Background(), "y"), serverErr)
	assert.NoError(suite.T(), validateFn(svc, context.Background(), "z"))
	assert.NoError(suite.T(), validateFn(&inboundClientService{}, context.Background(), ""))
}

func (suite *InboundClientServiceTestSuite) TestValidateRegistrationFlowID_AllBranches() {
	suite.testValidateFlowID(
		providers.FlowTypeRegistration,
		(*inboundClientService).validateRegistrationFlowID,
		ErrFKInvalidRegistrationFlow,
		ErrFKFlowServerError,
	)
}

func (suite *InboundClientServiceTestSuite) TestValidateRecoveryFlowID_AllBranches() {
	suite.testValidateFlowID(
		providers.FlowTypeRecovery,
		(*inboundClientService).validateRecoveryFlowID,
		ErrFKInvalidRecoveryFlow,
		ErrFKFlowServerError,
	)
}

//nolint:dupl // Theme and layout validators share the same branch structure with type-specific services.
func (suite *InboundClientServiceTestSuite) TestValidateThemeID_AllBranches() {
	tm := thememock.NewThemeMgtServiceInterfaceMock(suite.T())
	tm.EXPECT().IsThemeExist(mock.Anything, "missing").Return(false, nil).Once()
	tm.EXPECT().IsThemeExist(mock.Anything, "err").Return(false, &tidcommon.ServiceError{Code: "X"}).Once()
	tm.EXPECT().IsThemeExist(mock.Anything, "ok").Return(true, nil).Once()
	svc := &inboundClientService{themeMgt: tm}
	assert.ErrorIs(suite.T(), svc.validateThemeID(context.Background(), "", "missing"), ErrFKThemeNotFound)
	assert.ErrorIs(suite.T(), svc.validateThemeID(context.Background(), "app-1", "err"), ErrFKThemeNotFound)
	assert.NoError(suite.T(), svc.validateThemeID(context.Background(), "", "ok"))
	assert.NoError(suite.T(), (&inboundClientService{}).validateThemeID(context.Background(), "", ""))
}

//nolint:dupl // Theme and layout validators share the same branch structure with type-specific services.
func (suite *InboundClientServiceTestSuite) TestValidateLayoutID_AllBranches() {
	lm := layoutmock.NewLayoutMgtServiceInterfaceMock(suite.T())
	lm.EXPECT().IsLayoutExist(mock.Anything, "missing").Return(false, nil).Once()
	lm.EXPECT().IsLayoutExist(mock.Anything, "err").Return(false, &tidcommon.ServiceError{Code: "X"}).Once()
	lm.EXPECT().IsLayoutExist(mock.Anything, "ok").Return(true, nil).Once()
	svc := &inboundClientService{layoutMgt: lm}
	assert.ErrorIs(suite.T(), svc.validateLayoutID(context.Background(), "", "missing"), ErrFKLayoutNotFound)
	assert.ErrorIs(suite.T(), svc.validateLayoutID(context.Background(), "app-1", "err"), ErrFKLayoutNotFound)
	assert.NoError(suite.T(), svc.validateLayoutID(context.Background(), "", "ok"))
	assert.NoError(suite.T(), (&inboundClientService{}).validateLayoutID(context.Background(), "", ""))
}

// A theme or layout the stored client already holds is kept after it is deleted; a newly set one must exist.
func (suite *InboundClientServiceTestSuite) TestValidateThemeAndLayoutID_KeepADeletedOneTheClientHolds() {
	stored := &inboundmodel.InboundClient{ID: "app-1", ThemeID: "gone-theme", LayoutID: "gone-layout"}
	for name, tc := range map[string]struct {
		client    inboundmodel.InboundClient
		stored    *inboundmodel.InboundClient
		storedErr error
		wantErr   error
	}{
		"keeps a theme it holds": {
			client: inboundmodel.InboundClient{ID: "app-1", ThemeID: "gone-theme"},
			stored: stored,
		},
		"keeps a layout it holds": {
			client: inboundmodel.InboundClient{ID: "app-1", LayoutID: "gone-layout"},
			stored: stored,
		},
		"refuses a new deleted theme": {
			client:  inboundmodel.InboundClient{ID: "app-1", ThemeID: "other-theme"},
			stored:  stored,
			wantErr: ErrFKThemeNotFound,
		},
		"refuses a new deleted layout": {
			client:  inboundmodel.InboundClient{ID: "app-1", LayoutID: "other-layout"},
			stored:  stored,
			wantErr: ErrFKLayoutNotFound,
		},
		"refuses a deleted theme on a client not stored yet": {
			client:    inboundmodel.InboundClient{ID: "app-1", ThemeID: "gone-theme"},
			storedErr: ErrInboundClientNotFound,
			wantErr:   ErrFKThemeNotFound,
		},
		"fails when the stored client cannot be read": {
			client:    inboundmodel.InboundClient{ID: "app-1", ThemeID: "gone-theme"},
			storedErr: errors.New("store down"),
			wantErr:   errors.New("store down"),
		},
	} {
		suite.Run(name, func() {
			tm := thememock.NewThemeMgtServiceInterfaceMock(suite.T())
			if tc.client.ThemeID != "" {
				tm.EXPECT().IsThemeExist(mock.Anything, tc.client.ThemeID).Return(false, nil).Once()
			}
			lm := layoutmock.NewLayoutMgtServiceInterfaceMock(suite.T())
			if tc.client.LayoutID != "" {
				lm.EXPECT().IsLayoutExist(mock.Anything, tc.client.LayoutID).Return(false, nil).Once()
			}
			store := newInboundClientStoreInterfaceMock(suite.T())
			store.EXPECT().GetInboundClientByEntityID(mock.Anything, "app-1").Return(tc.stored, tc.storedErr).Once()
			svc := &inboundClientService{themeMgt: tm, layoutMgt: lm, store: store}

			err := svc.validateThemeID(context.Background(), tc.client.ID, tc.client.ThemeID)
			if err == nil {
				err = svc.validateLayoutID(context.Background(), tc.client.ID, tc.client.LayoutID)
			}

			switch {
			case tc.wantErr == nil:
				suite.NoError(err)
			case errors.Is(tc.wantErr, ErrFKThemeNotFound) || errors.Is(tc.wantErr, ErrFKLayoutNotFound):
				suite.ErrorIs(err, tc.wantErr)
			default:
				suite.EqualError(err, tc.wantErr.Error())
			}
		})
	}
}

// DropDeletedDesign clears a deleted theme or layout and keeps one whose existence cannot be read.
func (suite *InboundClientServiceTestSuite) TestDropDeletedDesign() {
	tm := thememock.NewThemeMgtServiceInterfaceMock(suite.T())
	tm.EXPECT().IsThemeExist(mock.Anything, "theme-ok").Return(true, nil).Once()
	tm.EXPECT().IsThemeExist(mock.Anything, "theme-gone").Return(false, nil).Once()
	tm.EXPECT().IsThemeExist(mock.Anything, "theme-err").Return(false, &tidcommon.InternalServerError).Once()
	lm := layoutmock.NewLayoutMgtServiceInterfaceMock(suite.T())
	lm.EXPECT().IsLayoutExist(mock.Anything, "layout-gone").Return(false, nil).Once()
	lm.EXPECT().IsLayoutExist(mock.Anything, "layout-ok").Return(true, nil).Once()
	lm.EXPECT().IsLayoutExist(mock.Anything, "layout-err").Return(false, &tidcommon.InternalServerError).Once()
	svc := &inboundClientService{themeMgt: tm, layoutMgt: lm, logger: log.GetLogger()}
	ctx := context.Background()

	themeID, layoutID := svc.DropDeletedDesign(ctx, "theme-ok", "layout-gone")
	suite.Equal("theme-ok", themeID)
	suite.Empty(layoutID)

	themeID, layoutID = svc.DropDeletedDesign(ctx, "theme-gone", "layout-ok")
	suite.Empty(themeID)
	suite.Equal("layout-ok", layoutID)

	themeID, layoutID = svc.DropDeletedDesign(ctx, "theme-err", "layout-err")
	suite.Equal("theme-err", themeID)
	suite.Equal("layout-err", layoutID)
}

func (suite *InboundClientServiceTestSuite) TestValidateAllowedUserTypes_NoOpWhenEmpty() {
	svc := &inboundClientService{}
	assert.NoError(suite.T(), svc.validateAllowedUserTypes(context.Background(), nil))
}

func (suite *InboundClientServiceTestSuite) TestValidateAllowedUserTypes_AllExist() {
	us := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	us.EXPECT().GetEntityTypeList(mock.Anything, mock.Anything, mock.Anything, 0, false).Return(
		&entitytypepkg.EntityTypeListResponse{
			TotalResults: 1,
			Types:        []entitytypepkg.EntityTypeListItem{{Handle: "person"}},
		}, nil)
	svc := &inboundClientService{entityType: us, logger: log.GetLogger()}
	assert.NoError(suite.T(), svc.validateAllowedUserTypes(context.Background(), []string{"person"}))
}

func (suite *InboundClientServiceTestSuite) TestValidateAllowedUserTypes_MissingType() {
	us := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	us.EXPECT().GetEntityTypeList(mock.Anything, mock.Anything, mock.Anything, 0, false).Return(
		&entitytypepkg.EntityTypeListResponse{
			TotalResults: 1,
			Types:        []entitytypepkg.EntityTypeListItem{{Handle: "person"}},
		}, nil)
	svc := &inboundClientService{entityType: us, logger: log.GetLogger()}
	err := svc.validateAllowedUserTypes(context.Background(), []string{"ghost"})
	assert.ErrorIs(suite.T(), err, ErrFKInvalidUserType)
}

func (suite *InboundClientServiceTestSuite) TestValidateAllowedUserTypes_EmptyTypeRejected() {
	us := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	us.EXPECT().GetEntityTypeList(mock.Anything, mock.Anything, mock.Anything, 0, false).Return(
		&entitytypepkg.EntityTypeListResponse{TotalResults: 0}, nil)
	svc := &inboundClientService{entityType: us, logger: log.GetLogger()}
	assert.ErrorIs(suite.T(), svc.validateAllowedUserTypes(context.Background(), []string{""}), ErrFKInvalidUserType)
}

func (suite *InboundClientServiceTestSuite) TestValidateAllowedUserTypes_ServiceErrorPropagated() {
	us := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	us.EXPECT().GetEntityTypeList(mock.Anything, mock.Anything, mock.Anything, 0, false).
		Return(nil, &tidcommon.ServiceError{Code: "ERR"})
	svc := &inboundClientService{entityType: us, logger: log.GetLogger()}
	err := svc.validateAllowedUserTypes(context.Background(), []string{"a"})
	assert.ErrorIs(suite.T(), err, ErrUserSchemaLookupFailed)
}

func (suite *InboundClientServiceTestSuite) TestValidateAllowedAgentTypes_NoOpWhenEmpty() {
	svc := &inboundClientService{}
	assert.NoError(suite.T(), svc.validateAllowedAgentTypes(context.Background(), nil))
}

func (suite *InboundClientServiceTestSuite) TestValidateAllowedAgentTypes_AllExist() {
	us := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	us.EXPECT().GetEntityTypeList(mock.Anything, entitytypepkg.TypeCategoryAgent, mock.Anything, 0, false).Return(
		&entitytypepkg.EntityTypeListResponse{
			TotalResults: 1,
			Types:        []entitytypepkg.EntityTypeListItem{{Handle: "default"}},
		}, nil)
	svc := &inboundClientService{entityType: us, logger: log.GetLogger()}
	assert.NoError(suite.T(), svc.validateAllowedAgentTypes(context.Background(), []string{"default"}))
}

func (suite *InboundClientServiceTestSuite) TestValidateAllowedAgentTypes_MissingType() {
	us := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	us.EXPECT().GetEntityTypeList(mock.Anything, entitytypepkg.TypeCategoryAgent, mock.Anything, 0, false).Return(
		&entitytypepkg.EntityTypeListResponse{
			TotalResults: 1,
			Types:        []entitytypepkg.EntityTypeListItem{{Handle: "default"}},
		}, nil)
	svc := &inboundClientService{entityType: us, logger: log.GetLogger()}
	err := svc.validateAllowedAgentTypes(context.Background(), []string{"ghost"})
	assert.ErrorIs(suite.T(), err, ErrFKInvalidAgentType)
}

func (suite *InboundClientServiceTestSuite) TestValidateAllowedAgentTypes_ServiceErrorPropagated() {
	us := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	us.EXPECT().GetEntityTypeList(mock.Anything, entitytypepkg.TypeCategoryAgent, mock.Anything, 0, false).
		Return(nil, &tidcommon.ServiceError{Code: "ERR"})
	svc := &inboundClientService{entityType: us, logger: log.GetLogger()}
	err := svc.validateAllowedAgentTypes(context.Background(), []string{"default"})
	assert.ErrorIs(suite.T(), err, ErrAgentSchemaLookupFailed)
}

func (suite *InboundClientServiceTestSuite) TestValidateAllowedAgentTypes_AnyAgentTypeAccepted() {
	// No entity type lookup is expected: the wildcard names no handle.
	us := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	svc := &inboundClientService{entityType: us, logger: log.GetLogger()}
	assert.NoError(suite.T(), svc.validateAllowedAgentTypes(context.Background(), []string{"*"}))
}

func (suite *InboundClientServiceTestSuite) TestValidateAllowedAgentTypes_AnyAgentTypeWithOtherEntriesRejected() {
	for _, allowed := range [][]string{{"*", "default"}, {"default", "*"}, {"*", "*"}} {
		us := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
		svc := &inboundClientService{entityType: us, logger: log.GetLogger()}
		err := svc.validateAllowedAgentTypes(context.Background(), allowed)
		assert.ErrorIs(suite.T(), err, ErrFKAnyAgentTypeNotAlone, "allowedAgentTypes %v", allowed)
	}
}

func (suite *InboundClientServiceTestSuite) TestValidateAllowedUserTypes_AnyAgentTypeIsNotAUserType() {
	us := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	us.EXPECT().GetEntityTypeList(mock.Anything, entitytypepkg.TypeCategoryUser, mock.Anything, 0, false).Return(
		&entitytypepkg.EntityTypeListResponse{
			TotalResults: 1,
			Types:        []entitytypepkg.EntityTypeListItem{{Handle: "customer"}},
		}, nil)
	svc := &inboundClientService{entityType: us, logger: log.GetLogger()}
	err := svc.validateAllowedUserTypes(context.Background(), []string{"*"})
	assert.ErrorIs(suite.T(), err, ErrFKInvalidUserType)
}

// ----- resolveFlowDefaults -----

func (suite *InboundClientServiceTestSuite) TestResolveFlowDefaults_NilOrNoMgtIsNoOp() {
	svc := &inboundClientService{}
	c := validInboundClient()
	assert.NoError(suite.T(), svc.resolveFlowDefaults(context.Background(), &c, nil))

	svc2 := &inboundClientService{flowMgt: nil}
	c2 := validInboundClient()
	assert.NoError(suite.T(), svc2.resolveFlowDefaults(context.Background(), &c2, nil))
}

func (suite *InboundClientServiceTestSuite) TestResolveFlowDefaults_RequiresDeviceGrantFlowWhenGrantEnabled() {
	svc := &inboundClientService{}
	client := &inboundmodel.InboundClient{ID: "app-1"}
	oauthProfile := &providers.OAuthProfile{
		GrantTypes: []string{string(providers.GrantTypeDeviceCode)},
	}

	err := svc.resolveFlowDefaults(context.Background(), client, oauthProfile)
	assert.ErrorIs(suite.T(), err, ErrFKDeviceGrantFlowRequired)
}

func (suite *InboundClientServiceTestSuite) TestResolveFlowDefaults_UsesExplicitDeviceGrantFlow() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().ResolveEffectiveFlowID(
		mock.Anything, "", "", providers.FlowTypeAuthentication).Return("", nil).Once()
	flowMgt.EXPECT().ResolveEffectiveFlowID(
		mock.Anything, "", "", providers.FlowTypeSignOut).Return("", nil).Once()
	svc := &inboundClientService{flowMgt: flowMgt}
	client := &inboundmodel.InboundClient{ID: "app-1", DeviceGrantFlowID: "device-flow-1"}
	oauthProfile := &providers.OAuthProfile{
		GrantTypes: []string{string(providers.GrantTypeDeviceCode)},
	}

	err := svc.resolveFlowDefaults(context.Background(), client, oauthProfile)

	suite.NoError(err)
	suite.Equal("device-flow-1", client.DeviceGrantFlowID)
}

func (suite *InboundClientServiceTestSuite) TestResolveFlowDefaults_DropsCIBAFlowWhenGrantNotEnabled() {
	svc := &inboundClientService{}
	client := &inboundmodel.InboundClient{ID: "app-1", CIBAFlowID: "ciba-flow-1"}
	oauthProfile := &providers.OAuthProfile{GrantTypes: []string{string(providers.GrantTypeAuthorizationCode)}}

	suite.NoError(svc.resolveFlowDefaults(context.Background(), client, oauthProfile))

	suite.Empty(client.CIBAFlowID)
}

func (suite *InboundClientServiceTestSuite) TestResolveFlowDefaults_KeepsCIBAFlowWhenGrantEnabled() {
	svc := &inboundClientService{}
	client := &inboundmodel.InboundClient{ID: "app-1", CIBAFlowID: "ciba-flow-1"}
	oauthProfile := &providers.OAuthProfile{GrantTypes: []string{string(providers.GrantTypeCIBA)}}

	suite.NoError(svc.resolveFlowDefaults(context.Background(), client, oauthProfile))

	suite.Equal("ciba-flow-1", client.CIBAFlowID)
}

func (suite *InboundClientServiceTestSuite) TestResolveFlowDefaults_RequiresCIBAFlowWhenGrantEnabled() {
	svc := &inboundClientService{}
	client := &inboundmodel.InboundClient{ID: "app-1"}
	oauthProfile := &providers.OAuthProfile{GrantTypes: []string{string(providers.GrantTypeCIBA)}}

	err := svc.resolveFlowDefaults(context.Background(), client, oauthProfile)

	suite.ErrorIs(err, ErrFKCIBAFlowRequired)
}

func (suite *InboundClientServiceTestSuite) TestResolveFlowDefaults_AllowsNoCIBAFlowWhenGrantNotEnabled() {
	svc := &inboundClientService{}
	client := &inboundmodel.InboundClient{ID: "app-1"}
	oauthProfile := &providers.OAuthProfile{GrantTypes: []string{string(providers.GrantTypeAuthorizationCode)}}

	suite.NoError(svc.resolveFlowDefaults(context.Background(), client, oauthProfile))

	suite.Empty(client.CIBAFlowID)
}

func (suite *InboundClientServiceTestSuite) TestResolveFlowDefaults_RecoveryFlowDisabledWhenEmpty() {
	c := &inboundmodel.InboundClient{
		ID:             "p1",
		AuthFlowID:     "auth-1",
		RecoveryFlowID: "",
	}
	svc := &inboundClientService{}
	err := svc.resolveFlowDefaults(context.Background(), c, nil)
	assert.NoError(suite.T(), err)
	assert.False(suite.T(), c.IsRecoveryFlowEnabled)
}

func (suite *InboundClientServiceTestSuite) TestResolveFlowDefaults_RecoveryFlowEnabledWhenPopulated() {
	c := &inboundmodel.InboundClient{
		ID:                    "p1",
		AuthFlowID:            "auth-1",
		RecoveryFlowID:        "recovery-1",
		IsRecoveryFlowEnabled: true,
	}
	svc := &inboundClientService{}
	err := svc.resolveFlowDefaults(context.Background(), c, nil)
	assert.NoError(suite.T(), err)
	assert.True(suite.T(), c.IsRecoveryFlowEnabled)
	assert.Equal(suite.T(), "recovery-1", c.RecoveryFlowID)
}

// All four flow types use the same explicit -> OU -> server default chain via ResolveEffectiveFlowID.
func (suite *InboundClientServiceTestSuite) TestResolveFlowDefaults_ResolvesAllFlowTypes() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().ResolveEffectiveFlowID(
		mock.Anything, "auth-1", "", providers.FlowTypeAuthentication).Return("auth-1", nil).Once()
	flowMgt.EXPECT().ResolveEffectiveFlowID(
		mock.Anything, "reg-1", "", providers.FlowTypeRegistration).Return("reg-1", nil).Once()
	flowMgt.EXPECT().ResolveEffectiveFlowID(
		mock.Anything, "rec-1", "", providers.FlowTypeRecovery).Return("rec-1", nil).Once()
	flowMgt.EXPECT().ResolveEffectiveFlowID(
		mock.Anything, "so-1", "", providers.FlowTypeSignOut).Return("so-1", nil).Once()
	svc := &inboundClientService{flowMgt: flowMgt}
	c := &inboundmodel.InboundClient{
		ID:                        "p1",
		AuthFlowID:                "auth-1",
		RegistrationFlowID:        "reg-1",
		IsRegistrationFlowEnabled: true,
		RecoveryFlowID:            "rec-1",
		IsRecoveryFlowEnabled:     true,
		SignOutFlowID:             "so-1",
	}
	err := svc.resolveFlowDefaults(context.Background(), c, nil)
	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "auth-1", c.AuthFlowID)
	assert.Equal(suite.T(), "reg-1", c.RegistrationFlowID)
	assert.True(suite.T(), c.IsRegistrationFlowEnabled)
	assert.Equal(suite.T(), "rec-1", c.RecoveryFlowID)
	assert.True(suite.T(), c.IsRecoveryFlowEnabled)
	assert.Equal(suite.T(), "so-1", c.SignOutFlowID)
}

// SignOut resolves to empty when no explicit or OU override exists (its server-default handle
// is intentionally unconfigured). Registration/recovery are skipped entirely because their
// enable flags are false — the caller has not asked for those bindings.
func (suite *InboundClientServiceTestSuite) TestResolveFlowDefaults_NonAuthFlowsEmptyWhenNoOverride() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().ResolveEffectiveFlowID(
		mock.Anything, "auth-1", "", providers.FlowTypeAuthentication).Return("auth-1", nil).Once()
	flowMgt.EXPECT().ResolveEffectiveFlowID(
		mock.Anything, "", "", providers.FlowTypeSignOut).Return("", nil).Once()
	svc := &inboundClientService{flowMgt: flowMgt}
	c := &inboundmodel.InboundClient{ID: "p1", AuthFlowID: "auth-1"}
	err := svc.resolveFlowDefaults(context.Background(), c, nil)
	assert.NoError(suite.T(), err)
	assert.Empty(suite.T(), c.RegistrationFlowID)
	assert.False(suite.T(), c.IsRegistrationFlowEnabled)
	assert.Empty(suite.T(), c.RecoveryFlowID)
	assert.False(suite.T(), c.IsRecoveryFlowEnabled)
	assert.Empty(suite.T(), c.SignOutFlowID)
}

// When the enable flag is false, an incoming registration/recovery flow ID is cleared and no
// default resolution runs.
func (suite *InboundClientServiceTestSuite) TestResolveFlowDefaults_DisabledFlagClearsFlowIDs() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().ResolveEffectiveFlowID(
		mock.Anything, "auth-1", "", providers.FlowTypeAuthentication).Return("auth-1", nil).Once()
	flowMgt.EXPECT().ResolveEffectiveFlowID(
		mock.Anything, "", "", providers.FlowTypeSignOut).Return("", nil).Once()
	svc := &inboundClientService{flowMgt: flowMgt}
	c := &inboundmodel.InboundClient{
		ID:                        "p1",
		AuthFlowID:                "auth-1",
		RegistrationFlowID:        "reg-1",
		IsRegistrationFlowEnabled: false,
		RecoveryFlowID:            "rec-1",
		IsRecoveryFlowEnabled:     false,
	}
	err := svc.resolveFlowDefaults(context.Background(), c, nil)
	assert.NoError(suite.T(), err)
	assert.Empty(suite.T(), c.RegistrationFlowID)
	assert.False(suite.T(), c.IsRegistrationFlowEnabled)
	assert.Empty(suite.T(), c.RecoveryFlowID)
	assert.False(suite.T(), c.IsRecoveryFlowEnabled)
}

// ResolveEffectiveFlowID errors are mapped to the correct sentinel errors for each flow type.
func (suite *InboundClientServiceTestSuite) TestResolveFlowDefaults_ResolveErrors() {
	tests := []struct {
		name        string
		flowType    providers.FlowType
		resolveErr  *tidcommon.ServiceError
		expectedErr error
	}{
		{"auth server error", providers.FlowTypeAuthentication,
			&tidcommon.ServiceError{Type: tidcommon.ServerErrorType, Code: "SRV"}, ErrFKFlowServerError},
		{"auth other error", providers.FlowTypeAuthentication,
			&tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "OTHER"},
			ErrFKFlowDefinitionRetrievalFailed},
		{"reg server error", providers.FlowTypeRegistration,
			&tidcommon.ServiceError{Type: tidcommon.ServerErrorType, Code: "SRV"}, ErrFKFlowServerError},
		{"rec server error", providers.FlowTypeRecovery,
			&tidcommon.ServiceError{Type: tidcommon.ServerErrorType, Code: "SRV"}, ErrFKFlowServerError},
		{"signout server error", providers.FlowTypeSignOut,
			&tidcommon.ServiceError{Type: tidcommon.ServerErrorType, Code: "SRV"}, ErrFKFlowServerError},
	}
	for _, tt := range tests {
		suite.Run(tt.name, func() {
			flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
			if tt.flowType != providers.FlowTypeAuthentication {
				flowMgt.EXPECT().ResolveEffectiveFlowID(
					mock.Anything, mock.Anything, "", providers.FlowTypeAuthentication).Return("auth-1", nil).Once()
			}
			if tt.flowType == providers.FlowTypeSignOut {
				// The IsRegistrationFlowEnabled / IsRecoveryFlowEnabled flags are true in the
				// test client below, so both reg and recovery resolves precede the sign-out call.
				flowMgt.EXPECT().ResolveEffectiveFlowID(
					mock.Anything, mock.Anything, "", providers.FlowTypeRegistration).Return("", nil).Once()
				flowMgt.EXPECT().ResolveEffectiveFlowID(
					mock.Anything, mock.Anything, "", providers.FlowTypeRecovery).Return("", nil).Once()
			}
			if tt.flowType == providers.FlowTypeRecovery {
				flowMgt.EXPECT().ResolveEffectiveFlowID(
					mock.Anything, mock.Anything, "", providers.FlowTypeRegistration).Return("", nil).Once()
			}
			flowMgt.EXPECT().ResolveEffectiveFlowID(
				mock.Anything, mock.Anything, "", tt.flowType).Return("", tt.resolveErr).Once()
			svc := &inboundClientService{flowMgt: flowMgt}
			c := &inboundmodel.InboundClient{
				ID:                        "p1",
				AuthFlowID:                "auth-1",
				IsRegistrationFlowEnabled: true,
				IsRecoveryFlowEnabled:     true,
			}
			err := svc.resolveFlowDefaults(context.Background(), c, nil)
			assert.ErrorIs(suite.T(), err, tt.expectedErr)
		})
	}
}

// ----- ResolveInboundAuthProfileHandles -----

func (suite *InboundClientServiceTestSuite) TestResolveInboundAuthProfileHandles_NilFlowMgtIsNoOp() {
	svc := &inboundClientService{}
	profile := &providers.InboundAuthProfile{AuthFlowHandle: "some-handle"}
	assert.NoError(suite.T(), svc.ResolveInboundAuthProfileHandles(context.Background(), profile))
	assert.Empty(suite.T(), profile.AuthFlowID)
}

func (suite *InboundClientServiceTestSuite) TestResolveInboundAuthProfileHandles_ResolvesAuthFlowHandle() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().GetFlowByHandle(mock.Anything, "auth-handle", providers.FlowTypeAuthentication).
		Return(&providers.CompleteFlowDefinition{ID: "auth-id"}, nil).Once()
	svc := &inboundClientService{flowMgt: flowMgt}
	profile := &providers.InboundAuthProfile{AuthFlowHandle: "auth-handle"}
	assert.NoError(suite.T(), svc.ResolveInboundAuthProfileHandles(context.Background(), profile))
	assert.Equal(suite.T(), "auth-id", profile.AuthFlowID)
}

func (suite *InboundClientServiceTestSuite) TestResolveInboundAuthProfileHandles_AuthFlowHandleNotFound() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().GetFlowByHandle(mock.Anything, "bad-handle", providers.FlowTypeAuthentication).
		Return(nil, &tidcommon.ServiceError{Code: "NOT_FOUND"}).Once()
	svc := &inboundClientService{flowMgt: flowMgt}
	profile := &providers.InboundAuthProfile{AuthFlowHandle: "bad-handle"}
	assert.ErrorIs(suite.T(), svc.ResolveInboundAuthProfileHandles(context.Background(), profile), ErrFKInvalidAuthFlow)
}

func (suite *InboundClientServiceTestSuite) TestResolveInboundAuthProfileHandles_ResolvesRegistrationFlowHandle() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().GetFlowByHandle(mock.Anything, "reg-handle", providers.FlowTypeRegistration).
		Return(&providers.CompleteFlowDefinition{ID: "reg-id"}, nil).Once()
	svc := &inboundClientService{flowMgt: flowMgt}
	profile := &providers.InboundAuthProfile{RegistrationFlowHandle: "reg-handle"}
	assert.NoError(suite.T(), svc.ResolveInboundAuthProfileHandles(context.Background(), profile))
	assert.Equal(suite.T(), "reg-id", profile.RegistrationFlowID)
}

func (suite *InboundClientServiceTestSuite) TestResolveInboundAuthProfileHandles_RegistrationFlowHandleNotFound() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().GetFlowByHandle(mock.Anything, "bad-reg", providers.FlowTypeRegistration).
		Return(nil, &tidcommon.ServiceError{Code: "NOT_FOUND"}).Once()
	svc := &inboundClientService{flowMgt: flowMgt}
	profile := &providers.InboundAuthProfile{RegistrationFlowHandle: "bad-reg"}
	err := svc.ResolveInboundAuthProfileHandles(context.Background(), profile)
	assert.ErrorIs(suite.T(), err, ErrFKInvalidRegistrationFlow)
}

func (suite *InboundClientServiceTestSuite) TestResolveInboundAuthProfileHandles_ResolvesRecoveryFlowHandle() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().GetFlowByHandle(mock.Anything, "rec-handle", providers.FlowTypeRecovery).
		Return(&providers.CompleteFlowDefinition{ID: "rec-id"}, nil).Once()
	svc := &inboundClientService{flowMgt: flowMgt}
	profile := &providers.InboundAuthProfile{RecoveryFlowHandle: "rec-handle"}
	assert.NoError(suite.T(), svc.ResolveInboundAuthProfileHandles(context.Background(), profile))
	assert.Equal(suite.T(), "rec-id", profile.RecoveryFlowID)
}

func (suite *InboundClientServiceTestSuite) TestResolveInboundAuthProfileHandles_RecoveryFlowHandleNotFound() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().GetFlowByHandle(mock.Anything, "bad-rec", providers.FlowTypeRecovery).
		Return(nil, &tidcommon.ServiceError{Code: "NOT_FOUND"}).Once()
	svc := &inboundClientService{flowMgt: flowMgt}
	profile := &providers.InboundAuthProfile{RecoveryFlowHandle: "bad-rec"}
	err := svc.ResolveInboundAuthProfileHandles(context.Background(), profile)
	assert.ErrorIs(suite.T(), err, ErrFKInvalidRecoveryFlow)
}

func (suite *InboundClientServiceTestSuite) TestResolveInboundAuthProfileHandles_SkipsWhenIDAlreadySet() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	svc := &inboundClientService{flowMgt: flowMgt}
	profile := &providers.InboundAuthProfile{
		AuthFlowID:             "existing-auth",
		AuthFlowHandle:         "auth-handle",
		RegistrationFlowID:     "existing-reg",
		RegistrationFlowHandle: "reg-handle",
		RecoveryFlowID:         "existing-rec",
		RecoveryFlowHandle:     "rec-handle",
	}
	assert.NoError(suite.T(), svc.ResolveInboundAuthProfileHandles(context.Background(), profile))
	assert.Equal(suite.T(), "existing-auth", profile.AuthFlowID)
	assert.Equal(suite.T(), "existing-reg", profile.RegistrationFlowID)
	assert.Equal(suite.T(), "existing-rec", profile.RecoveryFlowID)
	flowMgt.AssertNotCalled(suite.T(), "GetFlowByHandle", mock.Anything, mock.Anything, mock.Anything)
}

func (suite *InboundClientServiceTestSuite) TestCreateInboundClient_DisabledRegistrationClearsID() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(false)
	store.EXPECT().CreateInboundClient(mock.Anything, mock.MatchedBy(func(c inboundmodel.InboundClient) bool {
		return c.RegistrationFlowID == "" && !c.IsRegistrationFlowEnabled
	})).Return(nil)

	svc := newServiceForTest(store)
	client := ptrInboundClient()
	client.RegistrationFlowID = "reg-stale"
	client.IsRegistrationFlowEnabled = false
	err := svc.CreateInboundClient(context.Background(), client, nil, false)

	assert.NoError(suite.T(), err)
}

func (suite *InboundClientServiceTestSuite) TestUpdateInboundClient_DisabledRecoveryClearsID() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(false)
	store.EXPECT().UpdateInboundClient(mock.Anything, mock.MatchedBy(func(c inboundmodel.InboundClient) bool {
		return c.RecoveryFlowID == "" && !c.IsRecoveryFlowEnabled
	})).Return(nil)
	store.EXPECT().GetOAuthProfileByEntityID(mock.Anything, "p1").Return(nil, ErrInboundClientNotFound)

	svc := newInboundClientService(store, transaction.NewNoOpTransactioner(),
		nil, nil, nil, nil, nil, nil, nil, nil, noopCIMDService{}, nil, nil)
	client := ptrInboundClient()
	client.RecoveryFlowID = "rec-stale"
	client.IsRecoveryFlowEnabled = false
	err := svc.UpdateInboundClient(context.Background(), client, nil, false, "")

	assert.NoError(suite.T(), err)
}

func (suite *InboundClientServiceTestSuite) TestCreateInboundClient_WithoutRecoveryFlow() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(false)
	store.EXPECT().CreateInboundClient(mock.Anything, mock.MatchedBy(func(c inboundmodel.InboundClient) bool {
		// Verify that when RecoveryFlowID is empty, IsRecoveryFlowEnabled is false
		return c.RecoveryFlowID == "" && !c.IsRecoveryFlowEnabled
	})).Return(nil)

	svc := newServiceForTest(store)
	client := ptrInboundClient()
	client.RecoveryFlowID = ""
	client.IsRecoveryFlowEnabled = false
	err := svc.CreateInboundClient(context.Background(), client, nil, false)

	assert.NoError(suite.T(), err)
}

func (suite *InboundClientServiceTestSuite) TestUpdateInboundClient_WithRecoveryFlow() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(false)
	store.EXPECT().UpdateInboundClient(mock.Anything, mock.MatchedBy(func(c inboundmodel.InboundClient) bool {
		// Verify that when RecoveryFlowID is set, IsRecoveryFlowEnabled can be true
		return c.RecoveryFlowID == "recovery-1" && c.IsRecoveryFlowEnabled
	})).Return(nil)
	store.EXPECT().GetOAuthProfileByEntityID(mock.Anything, "p1").Return(nil, ErrInboundClientNotFound)

	svc := newInboundClientService(store, transaction.NewNoOpTransactioner(),
		nil, nil, nil, nil, nil, nil, nil, nil, noopCIMDService{}, nil, nil)
	client := ptrInboundClient()
	client.RecoveryFlowID = "recovery-1"
	client.IsRecoveryFlowEnabled = true
	err := svc.UpdateInboundClient(context.Background(), client, nil, false, "")

	assert.NoError(suite.T(), err)
}

// ----- validateFKs aggregate -----

func (suite *InboundClientServiceTestSuite) TestValidateFKs_NilNoOp() {
	svc := &inboundClientService{}
	assert.NoError(suite.T(), svc.validateFKs(context.Background(), nil))
}

// ----- error wrappers -----

func TestCertOperationError_ErrorAndIsClientError(t *testing.T) {
	e := &CertOperationError{Underlying: &tidcommon.ServiceError{
		Type:             tidcommon.ClientErrorType,
		ErrorDescription: tidcommon.I18nMessage{DefaultValue: "bad cert"},
	}}
	assert.Equal(t, "bad cert", e.Error())
	assert.True(t, e.IsClientError())

	empty := &CertOperationError{}
	assert.Equal(t, "certificate operation failed", empty.Error())
	assert.False(t, empty.IsClientError())
}

func TestUsesClientSecret(t *testing.T) {
	tests := []struct {
		name   string
		config providers.OAuthConfigWithSecret
		want   bool
	}{
		{"client_secret_basic", providers.OAuthConfigWithSecret{
			TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic}, true},
		{"client_secret_post", providers.OAuthConfigWithSecret{
			TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretPost}, true},
		{"private_key_jwt", providers.OAuthConfigWithSecret{
			TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodPrivateKeyJWT}, false},
		{"none", providers.OAuthConfigWithSecret{
			TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodNone}, false},
		{"public client", providers.OAuthConfigWithSecret{PublicClient: true}, false},
		{"unset method", providers.OAuthConfigWithSecret{}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, UsesClientSecret(&tt.config))
		})
	}
	assert.False(t, UsesClientSecret(nil))
}

// ----- validateGrantAndResponseTypes branch coverage -----

func (suite *InboundClientServiceTestSuite) TestValidateGrantAndResponseTypes_InvalidResponseType() {
	p := &providers.OAuthProfile{
		GrantTypes:    []string{"authorization_code"},
		ResponseTypes: []string{"bogus_rt"},
	}
	assert.ErrorIs(suite.T(), validateGrantAndResponseTypes(p), ErrOAuthInvalidResponseType)
}

func (suite *InboundClientServiceTestSuite) TestValidateGrantAndResponseTypes_ClientCredsWithResponseType() {
	p := &providers.OAuthProfile{
		GrantTypes:    []string{"client_credentials"},
		ResponseTypes: []string{"code"},
	}
	assert.ErrorIs(suite.T(), validateGrantAndResponseTypes(p),
		ErrOAuthClientCredentialsCannotUseResponseTypes)
}

func (suite *InboundClientServiceTestSuite) TestValidateGrantAndResponseTypes_AuthCodeMissingCodeRT() {
	p := &providers.OAuthProfile{
		GrantTypes:    []string{"authorization_code"},
		ResponseTypes: []string{},
	}
	assert.ErrorIs(suite.T(), validateGrantAndResponseTypes(p),
		ErrOAuthAuthCodeRequiresCodeResponseType)
}

func (suite *InboundClientServiceTestSuite) TestValidateGrantAndResponseTypes_RefreshTokenSole() {
	p := &providers.OAuthProfile{
		GrantTypes: []string{"refresh_token"},
	}
	assert.ErrorIs(suite.T(), validateGrantAndResponseTypes(p),
		ErrOAuthRefreshTokenRequiresTokenIssuingGrant)
}

func (suite *InboundClientServiceTestSuite) TestValidateGrantAndResponseTypes_RefreshTokenWithClientCredentials() {
	p := &providers.OAuthProfile{
		GrantTypes: []string{"client_credentials", "refresh_token"},
	}
	assert.ErrorIs(suite.T(), validateGrantAndResponseTypes(p),
		ErrOAuthRefreshTokenRequiresTokenIssuingGrant)
}

func (suite *InboundClientServiceTestSuite) TestValidateGrantAndResponseTypes_RefreshTokenWithAuthCode() {
	p := &providers.OAuthProfile{
		GrantTypes:    []string{"authorization_code", "refresh_token"},
		ResponseTypes: []string{"code"},
	}
	assert.NoError(suite.T(), validateGrantAndResponseTypes(p))
}

func (suite *InboundClientServiceTestSuite) TestValidateGrantAndResponseTypes_RefreshTokenWithCIBA() {
	p := &providers.OAuthProfile{
		GrantTypes: []string{string(providers.GrantTypeCIBA), "refresh_token"},
	}
	assert.NoError(suite.T(), validateGrantAndResponseTypes(p))
}

func (suite *InboundClientServiceTestSuite) TestValidateGrantAndResponseTypes_PKCEWithoutAuthCode() {
	p := &providers.OAuthProfile{
		GrantTypes:   []string{"client_credentials"},
		PKCERequired: true,
	}
	assert.ErrorIs(suite.T(), validateGrantAndResponseTypes(p), ErrOAuthPKCERequiresAuthCode)
}

func (suite *InboundClientServiceTestSuite) TestValidateGrantAndResponseTypes_ResponseTypeWithoutAuthCode() {
	p := &providers.OAuthProfile{
		GrantTypes:    []string{"client_credentials"},
		ResponseTypes: []string{"code"},
	}
	// client_credentials + response_types triggers the earlier rule
	assert.Error(suite.T(), validateGrantAndResponseTypes(p))
}

func (suite *InboundClientServiceTestSuite) TestValidateGrantAndResponseTypes_HappyAuthCode() {
	p := &providers.OAuthProfile{
		GrantTypes:    []string{"authorization_code"},
		ResponseTypes: []string{"code"},
	}
	assert.NoError(suite.T(), validateGrantAndResponseTypes(p))
}

func (suite *InboundClientServiceTestSuite) TestValidateGrantAndResponseTypes_HappyClientCredentials() {
	p := &providers.OAuthProfile{
		GrantTypes: []string{"client_credentials"},
	}
	assert.NoError(suite.T(), validateGrantAndResponseTypes(p))
}

// ----- allow-list enforcement (validateWithAllowed*) -----

func (suite *InboundClientServiceTestSuite) configureAllowedGrantTypes(allowed []string) {
	sysconfig.ResetServerRuntime()
	cfg := &sysconfig.Config{}
	cfg.OAuth.AllowedGrantTypes = allowed
	suite.Require().NoError(sysconfig.InitializeServerRuntime("/tmp/test", cfg))
}

func (suite *InboundClientServiceTestSuite) configureAllowedResponseTypes(allowed []string) {
	sysconfig.ResetServerRuntime()
	cfg := &sysconfig.Config{}
	cfg.OAuth.AllowedResponseTypes = allowed
	suite.Require().NoError(sysconfig.InitializeServerRuntime("/tmp/test", cfg))
}

func (suite *InboundClientServiceTestSuite) configureAllowedAuthMethods(allowed []string) {
	sysconfig.ResetServerRuntime()
	cfg := &sysconfig.Config{}
	cfg.OAuth.AllowedAuthMethods = allowed
	suite.Require().NoError(sysconfig.InitializeServerRuntime("/tmp/test", cfg))
}

func (suite *InboundClientServiceTestSuite) TestValidateWithAllowedGrantTypes_EmptyAllowList_PermitsAny() {
	err := validateWithAllowedGrantTypes([]string{"authorization_code", "client_credentials"})
	assert.NoError(suite.T(), err)
}

func (suite *InboundClientServiceTestSuite) TestValidateWithAllowedGrantTypes_NotInAllowList_Rejected() {
	suite.configureAllowedGrantTypes([]string{"client_credentials"})
	err := validateWithAllowedGrantTypes([]string{"authorization_code"})
	assert.ErrorIs(suite.T(), err, ErrOAuthInvalidGrantType)
}

func (suite *InboundClientServiceTestSuite) TestValidateWithAllowedGrantTypes_InAllowList_Allowed() {
	suite.configureAllowedGrantTypes([]string{"authorization_code", "refresh_token"})
	err := validateWithAllowedGrantTypes([]string{"authorization_code"})
	assert.NoError(suite.T(), err)
}

func (suite *InboundClientServiceTestSuite) TestValidateWithAllowedGrantTypes_InvalidGrantTypeStillRejected() {
	// An allow-list entry does not bypass the underlying IsValid() check.
	suite.configureAllowedGrantTypes([]string{"bogus_grant"})
	err := validateWithAllowedGrantTypes([]string{"bogus_grant"})
	assert.ErrorIs(suite.T(), err, ErrOAuthInvalidGrantType)
}

func (suite *InboundClientServiceTestSuite) TestValidateWithAllowedResponseTypes_EmptyAllowList_PermitsAny() {
	err := validateWithAllowedResponseTypes([]string{"code"})
	assert.NoError(suite.T(), err)
}

func (suite *InboundClientServiceTestSuite) TestValidateWithAllowedResponseTypes_NotInAllowList_Rejected() {
	suite.configureAllowedResponseTypes([]string{"code"})
	err := validateWithAllowedResponseTypes([]string{"id_token"})
	assert.ErrorIs(suite.T(), err, ErrOAuthInvalidResponseType)
}

func (suite *InboundClientServiceTestSuite) TestValidateWithAllowedResponseTypes_InAllowList_Allowed() {
	suite.configureAllowedResponseTypes([]string{"code"})
	err := validateWithAllowedResponseTypes([]string{"code"})
	assert.NoError(suite.T(), err)
}

func (suite *InboundClientServiceTestSuite) TestValidateWithAllowedTokenEndpointAuthMethod_EmptyAllowList_PermitsAny() {
	err := validateWithAllowedTokenEndpointAuthMethod("client_secret_basic")
	assert.NoError(suite.T(), err)
}

func (suite *InboundClientServiceTestSuite) TestValidateWithAllowedTokenEndpointAuthMethod_NotInAllowList_Rejected() {
	suite.configureAllowedAuthMethods([]string{"client_secret_basic"})
	err := validateWithAllowedTokenEndpointAuthMethod("none")
	assert.ErrorIs(suite.T(), err, ErrOAuthInvalidTokenEndpointAuthMethod)
}

func (suite *InboundClientServiceTestSuite) TestValidateWithAllowedTokenEndpointAuthMethod_InAllowList_Allowed() {
	suite.configureAllowedAuthMethods([]string{"client_secret_basic"})
	err := validateWithAllowedTokenEndpointAuthMethod("client_secret_basic")
	assert.NoError(suite.T(), err)
}

// ----- allow-list enforcement wired into the higher-level validators -----

func (suite *InboundClientServiceTestSuite) TestValidateGrantAndResponseTypes_GrantTypeNotAllowed() {
	suite.configureAllowedGrantTypes([]string{"client_credentials"})
	p := &providers.OAuthProfile{
		GrantTypes: []string{"authorization_code"},
	}
	assert.ErrorIs(suite.T(), validateGrantAndResponseTypes(p), ErrOAuthInvalidGrantType)
}

func (suite *InboundClientServiceTestSuite) TestValidateGrantAndResponseTypes_ResponseTypeNotAllowed() {
	suite.configureAllowedResponseTypes([]string{"code"})
	p := &providers.OAuthProfile{
		GrantTypes:    []string{"authorization_code"},
		ResponseTypes: []string{"id_token"},
	}
	assert.ErrorIs(suite.T(), validateGrantAndResponseTypes(p), ErrOAuthInvalidResponseType)
}

func (suite *InboundClientServiceTestSuite) TestValidateTokenEndpointAuthMethod_NotAllowed() {
	suite.configureAllowedAuthMethods([]string{"client_secret_basic"})
	p := &providers.OAuthProfile{TokenEndpointAuthMethod: "private_key_jwt"}
	err := validateTokenEndpointAuthMethod(p, false)
	assert.ErrorIs(suite.T(), err, ErrOAuthInvalidTokenEndpointAuthMethod)
}

// ----- validatePublicClient branch coverage -----

func (suite *InboundClientServiceTestSuite) TestValidatePublicClient_NonNoneAuthMethod() {
	p := &providers.OAuthProfile{
		TokenEndpointAuthMethod: "client_secret_basic",
		PKCERequired:            true,
	}
	assert.ErrorIs(suite.T(), validatePublicClient(p), ErrOAuthPublicClientMustUseNoneAuth)
}

func (suite *InboundClientServiceTestSuite) TestValidatePublicClient_HappyPath() {
	p := &providers.OAuthProfile{
		TokenEndpointAuthMethod: "none",
		PKCERequired:            true,
	}
	assert.NoError(suite.T(), validatePublicClient(p))
}

// ----- validateFKs aggregate paths -----

func (suite *InboundClientServiceTestSuite) TestValidateFKs_AuthFlowErrorPropagated() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().IsValidFlow(mock.Anything, "bad", providers.FlowTypeAuthentication).Return(false, nil)
	svc := &inboundClientService{flowMgt: flowMgt}
	c := &inboundmodel.InboundClient{AuthFlowID: "bad"}
	assert.ErrorIs(suite.T(), svc.validateFKs(context.Background(), c), ErrFKInvalidAuthFlow)
}

func (suite *InboundClientServiceTestSuite) TestValidateFKs_RecoveryFlowErrorPropagated() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().IsValidFlow(mock.Anything, "bad", providers.FlowTypeRecovery).Return(false, nil)
	svc := &inboundClientService{flowMgt: flowMgt}
	c := &inboundmodel.InboundClient{RecoveryFlowID: "bad"}
	assert.ErrorIs(suite.T(), svc.validateFKs(context.Background(), c), ErrFKInvalidRecoveryFlow)
}

func (suite *InboundClientServiceTestSuite) TestValidateFKs_DeviceGrantFlowErrorPropagated() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().IsValidFlow(mock.Anything, "bad", providers.FlowTypeDeviceGrant).Return(false, nil)
	svc := &inboundClientService{flowMgt: flowMgt}
	c := &inboundmodel.InboundClient{DeviceGrantFlowID: "bad"}
	assert.ErrorIs(suite.T(), svc.validateFKs(context.Background(), c), ErrFKInvalidDeviceGrantFlow)
}

func (suite *InboundClientServiceTestSuite) TestValidateFKs_AllPassWithEmptyOptionals() {
	svc := &inboundClientService{}
	c := &inboundmodel.InboundClient{}
	assert.NoError(suite.T(), svc.validateFKs(context.Background(), c))
}

// ----- RevalidateFKs -----

func (suite *InboundClientServiceTestSuite) TestRevalidateFKs_MissingInboundClientIsNoOp() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().GetInboundClientByEntityID(mock.Anything, "app-1").
		Return(nil, ErrInboundClientNotFound)
	svc := newServiceForTest(store).(*inboundClientService)
	assert.NoError(suite.T(), svc.RevalidateFKs(context.Background(), "app-1"))
}

func (suite *InboundClientServiceTestSuite) TestRevalidateFKs_StoreErrorPropagated() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	storeErr := errors.New("boom")
	store.EXPECT().GetInboundClientByEntityID(mock.Anything, "app-1").Return(nil, storeErr)
	svc := newServiceForTest(store).(*inboundClientService)
	assert.ErrorIs(suite.T(), svc.RevalidateFKs(context.Background(), "app-1"), storeErr)
}

func (suite *InboundClientServiceTestSuite) TestRevalidateFKs_FlowMismatchSurfaced() {
	client := &inboundmodel.InboundClient{
		ID: "app-1", AuthFlowID: "auth", RegistrationFlowID: "reg-a",
	}
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().GetInboundClientByEntityID(mock.Anything, "app-1").Return(client, nil)
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().IsValidFlow(mock.Anything, "auth", providers.FlowTypeAuthentication).
		Return(true, nil)
	flowMgt.EXPECT().IsValidFlow(mock.Anything, "reg-a", providers.FlowTypeRegistration).
		Return(true, nil)
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "auth").Return(
		[]flowmgt.CallTarget{{FlowID: "reg-b", FlowType: providers.FlowTypeRegistration}}, nil)
	svc := newInboundClientService(store, transaction.NewNoOpTransactioner(),
		nil, nil, nil, nil, flowMgt, nil, nil, nil, noopCIMDService{}, nil, nil)

	err := svc.RevalidateFKs(context.Background(), "app-1")
	var fm *FlowMismatchError
	suite.Require().True(errors.As(err, &fm))
	assert.Equal(suite.T(), providers.FlowTypeAuthentication, fm.SourceFlowType)
	assert.Equal(suite.T(), providers.FlowTypeRegistration, fm.FlowType)
}

// ----- validateUniqueInboundClientID -----

func (suite *InboundClientServiceTestSuite) TestValidateUniqueInboundClientID_NotExisting() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().InboundClientExists(mock.Anything, "x").Return(false, nil)
	c := &inboundmodel.InboundClient{ID: "x"}
	assert.NoError(suite.T(), validateUniqueInboundClientID(context.Background(), store, c))
}

func (suite *InboundClientServiceTestSuite) TestValidateUniqueInboundClientID_DuplicateRejected() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().InboundClientExists(mock.Anything, "x").Return(true, nil)
	c := &inboundmodel.InboundClient{ID: "x"}
	err := validateUniqueInboundClientID(context.Background(), store, c)
	assert.ErrorContains(suite.T(), err, "duplicate entity ID")
}

func (suite *InboundClientServiceTestSuite) TestValidateUniqueInboundClientID_StoreErrorPropagated() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().InboundClientExists(mock.Anything, "x").Return(false, errors.New("db down"))
	c := &inboundmodel.InboundClient{ID: "x"}
	err := validateUniqueInboundClientID(context.Background(), store, c)
	assert.ErrorContains(suite.T(), err, "failed to check inbound client existence")
}

// ----- GetOAuthClientByClientID -----

func (suite *InboundClientServiceTestSuite) TestGetOAuthClientByClientID_NoEntityProvider() {
	svc := newServiceForTest(newInboundClientStoreInterfaceMock(suite.T())).(*inboundClientService)
	got, err := svc.GetOAuthClientByClientID(context.Background(), "client-1")
	assert.ErrorContains(suite.T(), err, "entity provider not configured")
	assert.Nil(suite.T(), got)
}

func (suite *InboundClientServiceTestSuite) TestGetOAuthClientByClientID_EmptyClientID() {
	ep := entityprovidermock.NewEntityProviderInterfaceMock(suite.T())
	svc := &inboundClientService{
		entityProvider: ep,
		store:          newInboundClientStoreInterfaceMock(suite.T()),
	}
	got, err := svc.GetOAuthClientByClientID(context.Background(), "")
	assert.NoError(suite.T(), err)
	assert.Nil(suite.T(), got)
}

func (suite *InboundClientServiceTestSuite) TestGetOAuthClientByClientID_EntityNotFound() {
	ep := entityprovidermock.NewEntityProviderInterfaceMock(suite.T())
	ep.EXPECT().IdentifyEntity(mock.Anything, mock.Anything).Return(nil, &entityprovider.EntityProviderError{
		Code: entityprovider.ErrorCodeEntityNotFound,
	})
	svc := &inboundClientService{entityProvider: ep, store: newInboundClientStoreInterfaceMock(suite.T())}
	got, err := svc.GetOAuthClientByClientID(context.Background(), "missing")
	assert.NoError(suite.T(), err)
	assert.Nil(suite.T(), got)
}

func (suite *InboundClientServiceTestSuite) TestGetOAuthClientByClientID_IdentifyErrorPropagated() {
	ep := entityprovidermock.NewEntityProviderInterfaceMock(suite.T())
	ep.EXPECT().IdentifyEntity(mock.Anything, mock.Anything).Return(nil, &entityprovider.EntityProviderError{
		Code: entityprovider.ErrorCodeSystemError, Message: "boom",
	})
	svc := &inboundClientService{entityProvider: ep, store: newInboundClientStoreInterfaceMock(suite.T())}
	got, err := svc.GetOAuthClientByClientID(context.Background(), "x")
	assert.ErrorContains(suite.T(), err, "failed to resolve client_id")
	assert.Nil(suite.T(), got)
}

func (suite *InboundClientServiceTestSuite) TestGetOAuthClientByClientID_NilEntityID() {
	ep := entityprovidermock.NewEntityProviderInterfaceMock(suite.T())
	ep.EXPECT().IdentifyEntity(mock.Anything, mock.Anything).Return(nil, nil)
	svc := &inboundClientService{entityProvider: ep, store: newInboundClientStoreInterfaceMock(suite.T())}
	got, err := svc.GetOAuthClientByClientID(context.Background(), "x")
	assert.NoError(suite.T(), err)
	assert.Nil(suite.T(), got)
}

const testServiceEntityID = "ent-1"

func (suite *InboundClientServiceTestSuite) TestGetOAuthClientByClientID_GetEntityNotFound() {
	id := testServiceEntityID
	ep := entityprovidermock.NewEntityProviderInterfaceMock(suite.T())
	ep.EXPECT().IdentifyEntity(mock.Anything, mock.Anything).Return(&id, nil)
<<<<<<< HEAD
	ep.EXPECT().GetEntityProfile(mock.Anything, id).Return(nil, &entityprovider.EntityProviderError{
=======
	ep.EXPECT().GetEntity(mock.Anything, id).Return(nil, &entityprovider.EntityProviderError{
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		Code: entityprovider.ErrorCodeEntityNotFound,
	})
	svc := &inboundClientService{entityProvider: ep, store: newInboundClientStoreInterfaceMock(suite.T())}
	got, err := svc.GetOAuthClientByClientID(context.Background(), "x")
	assert.NoError(suite.T(), err)
	assert.Nil(suite.T(), got)
}

func (suite *InboundClientServiceTestSuite) TestGetOAuthClientByClientID_OAuthProfileNotFoundReturnsNil() {
	id := testServiceEntityID
	ep := entityprovidermock.NewEntityProviderInterfaceMock(suite.T())
	ep.EXPECT().IdentifyEntity(mock.Anything, mock.Anything).Return(&id, nil)
<<<<<<< HEAD
	ep.EXPECT().GetEntityProfile(mock.Anything, id).Return(&providers.Entity{ID: id, OUID: "ou-1"}, nil)
=======
	ep.EXPECT().GetEntity(mock.Anything, id).Return(&providers.Entity{ID: id, OUID: "ou-1"}, nil)
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().GetOAuthProfileByEntityID(mock.Anything, id).Return(nil, ErrInboundClientNotFound)

	svc := &inboundClientService{entityProvider: ep, store: store}
	got, err := svc.GetOAuthClientByClientID(context.Background(), "x")
	assert.NoError(suite.T(), err)
	assert.Nil(suite.T(), got)
}

// A registered CIMD client resolves like any application.
func (suite *InboundClientServiceTestSuite) TestGetOAuthClientByClientID_CIMDClient() {
	clientID := "https://client.example.com/client.json"
	id := testServiceEntityID
	ep := entityprovidermock.NewEntityProviderInterfaceMock(suite.T())
	ep.EXPECT().IdentifyEntity(mock.Anything, mock.Anything).Return(&id, nil)
	ep.EXPECT().GetEntityProfile(mock.Anything, id).Return(&providers.Entity{ID: id, OUID: "ou-1"}, nil)
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().GetOAuthProfileByEntityID(mock.Anything, id).Return(&providers.OAuthProfile{
		ClientIDMetadataDocument: true,
		TokenEndpointAuthMethod:  string(providers.TokenEndpointAuthMethodNone),
		PublicClient:             true,
	}, nil)
	certSvc := certmock.NewCertificateServiceInterfaceMock(suite.T())
	certSvc.EXPECT().GetCertificateByReference(mock.Anything, cert.CertificateReferenceTypeOAuthApp,
		clientID).Return(nil, &cert.ErrorCertificateNotFound)
	svc := &inboundClientService{entityProvider: ep, store: store, certService: certSvc}

	got, err := svc.GetOAuthClientByClientID(context.Background(), clientID)

	suite.NoError(err)
	suite.Require().NotNil(got)
	suite.True(got.ClientIDMetadataDocument)
}

func (suite *InboundClientServiceTestSuite) TestGetOAuthClientByClientID_StoreErrorPropagated() {
	id := testServiceEntityID
	ep := entityprovidermock.NewEntityProviderInterfaceMock(suite.T())
	ep.EXPECT().IdentifyEntity(mock.Anything, mock.Anything).Return(&id, nil)
<<<<<<< HEAD
	ep.EXPECT().GetEntityProfile(mock.Anything, id).Return(&providers.Entity{ID: id, OUID: "ou-1"}, nil)
=======
	ep.EXPECT().GetEntity(mock.Anything, id).Return(&providers.Entity{ID: id, OUID: "ou-1"}, nil)
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	storeErr := errors.New("db down")
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().GetOAuthProfileByEntityID(mock.Anything, id).Return(nil, storeErr)

	svc := &inboundClientService{entityProvider: ep, store: store}
	got, err := svc.GetOAuthClientByClientID(context.Background(), "x")
	assert.ErrorIs(suite.T(), err, storeErr)
	assert.Nil(suite.T(), got)
}

// ----- GetOAuthClientByEntityID -----

func (suite *InboundClientServiceTestSuite) TestGetOAuthClientByEntityID_NoEntityProvider() {
	svc := newServiceForTest(newInboundClientStoreInterfaceMock(suite.T())).(*inboundClientService)
	got, err := svc.GetOAuthClientByEntityID(context.Background(), testServiceEntityID)
	assert.ErrorContains(suite.T(), err, "entity provider not configured")
	assert.Nil(suite.T(), got)
}

func (suite *InboundClientServiceTestSuite) TestGetOAuthClientByEntityID_EmptyEntityID() {
	svc := &inboundClientService{
		entityProvider: entityprovidermock.NewEntityProviderInterfaceMock(suite.T()),
		store:          newInboundClientStoreInterfaceMock(suite.T()),
	}
	got, err := svc.GetOAuthClientByEntityID(context.Background(), "")
	assert.NoError(suite.T(), err)
	assert.Nil(suite.T(), got)
}

func (suite *InboundClientServiceTestSuite) TestGetOAuthClientByEntityID_EntityNotFound() {
	ep := entityprovidermock.NewEntityProviderInterfaceMock(suite.T())
	ep.EXPECT().GetEntityProfile(mock.Anything, testServiceEntityID).Return(nil, &entityprovider.EntityProviderError{
		Code: entityprovider.ErrorCodeEntityNotFound,
	})
	svc := &inboundClientService{entityProvider: ep, store: newInboundClientStoreInterfaceMock(suite.T())}
	got, err := svc.GetOAuthClientByEntityID(context.Background(), testServiceEntityID)
	assert.NoError(suite.T(), err)
	assert.Nil(suite.T(), got)
}

func (suite *InboundClientServiceTestSuite) TestGetOAuthClientByEntityID_NoClientIDReturnsNil() {
	ep := entityprovidermock.NewEntityProviderInterfaceMock(suite.T())
	ep.EXPECT().GetEntityProfile(mock.Anything, testServiceEntityID).
		Return(&providers.Entity{ID: testServiceEntityID}, nil)
	svc := &inboundClientService{entityProvider: ep, store: newInboundClientStoreInterfaceMock(suite.T())}
	got, err := svc.GetOAuthClientByEntityID(context.Background(), testServiceEntityID)
	assert.NoError(suite.T(), err)
	assert.Nil(suite.T(), got)
}

func (suite *InboundClientServiceTestSuite) TestGetOAuthClientByEntityID_BuildsClient() {
	ep := entityprovidermock.NewEntityProviderInterfaceMock(suite.T())
	ep.EXPECT().GetEntityProfile(mock.Anything, testServiceEntityID).Return(&providers.Entity{
		ID:               testServiceEntityID,
		OUID:             "ou-1",
		SystemAttributes: json.RawMessage(`{"clientId":"client-1"}`),
	}, nil)
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().GetOAuthProfileByEntityID(mock.Anything, testServiceEntityID).Return(
		&providers.OAuthProfile{BackchannelLogoutURI: "https://rp.example.com/bcl"}, nil)
	mockCert := certmock.NewCertificateServiceInterfaceMock(suite.T())
	mockCert.EXPECT().
		GetCertificateByReference(mock.Anything, cert.CertificateReferenceTypeOAuthApp, "client-1").
		Return(nil, &cert.ErrorCertificateNotFound)
	svc := &inboundClientService{entityProvider: ep, store: store, certService: mockCert}

	got, err := svc.GetOAuthClientByEntityID(context.Background(), testServiceEntityID)

	assert.NoError(suite.T(), err)
	suite.Require().NotNil(got)
	assert.Equal(suite.T(), testServiceEntityID, got.ID)
	assert.Equal(suite.T(), "client-1", got.ClientID)
	assert.Equal(suite.T(), "ou-1", got.OUID)
	assert.Equal(suite.T(), "https://rp.example.com/bcl", got.BackchannelLogoutURI)
}

func (suite *InboundClientServiceTestSuite) TestCollectConfiguredUserAttributes_AllNil() {
	out := collectConfiguredUserAttributes(nil, nil)
	assert.Empty(suite.T(), out)
}

func (suite *InboundClientServiceTestSuite) TestCollectConfiguredUserAttributes_AssertionOnly() {
	assertion := &inboundmodel.AssertionConfig{UserAttributes: []string{"email", "name"}}
	out := collectConfiguredUserAttributes(assertion, nil)
	assert.Len(suite.T(), out, 2)
	assert.True(suite.T(), out["email"])
	assert.True(suite.T(), out["name"])
}

func (suite *InboundClientServiceTestSuite) TestCollectConfiguredUserAttributes_AccessTokenOnly() {
	p := &providers.OAuthProfile{
		Token: &providers.OAuthTokenConfig{
			AccessToken: &providers.AccessTokenConfig{
				UserConfig: &providers.AccessTokenSubConfig{Attributes: []string{"email"}},
			},
		},
	}
	out := collectConfiguredUserAttributes(nil, p)
	assert.Len(suite.T(), out, 1)
	assert.True(suite.T(), out["email"])
}

func (suite *InboundClientServiceTestSuite) TestCollectConfiguredUserAttributes_IDTokenOnly() {
	p := &providers.OAuthProfile{
		Token: &providers.OAuthTokenConfig{
			IDToken: &providers.IDTokenConfig{UserAttributes: []string{"sub"}},
		},
	}
	out := collectConfiguredUserAttributes(nil, p)
	assert.Len(suite.T(), out, 1)
	assert.True(suite.T(), out["sub"])
}

func (suite *InboundClientServiceTestSuite) TestCollectConfiguredUserAttributes_UserInfoOnly() {
	p := &providers.OAuthProfile{
		UserInfo: &providers.UserInfoConfig{UserAttributes: []string{"phone"}},
	}
	out := collectConfiguredUserAttributes(nil, p)
	assert.Len(suite.T(), out, 1)
	assert.True(suite.T(), out["phone"])
}

func (suite *InboundClientServiceTestSuite) TestCollectConfiguredUserAttributes_DedupsAcrossAllSources() {
	assertion := &inboundmodel.AssertionConfig{UserAttributes: []string{"email"}}
	p := &providers.OAuthProfile{
		Token: &providers.OAuthTokenConfig{
			AccessToken: &providers.AccessTokenConfig{
				UserConfig: &providers.AccessTokenSubConfig{Attributes: []string{"email", "name"}},
			},
			IDToken: &providers.IDTokenConfig{UserAttributes: []string{"name", "phone"}},
		},
		UserInfo: &providers.UserInfoConfig{UserAttributes: []string{"email", "picture"}},
	}
	out := collectConfiguredUserAttributes(assertion, p)
	assert.Len(suite.T(), out, 4)
	assert.True(suite.T(), out["email"])
	assert.True(suite.T(), out["name"])
	assert.True(suite.T(), out["phone"])
	assert.True(suite.T(), out["picture"])
}

func (suite *InboundClientServiceTestSuite) TestCollectConfiguredUserAttributes_NilSubFields() {
	p := &providers.OAuthProfile{
		Token:    &providers.OAuthTokenConfig{},
		UserInfo: nil,
	}
	out := collectConfiguredUserAttributes(nil, p)
	assert.Empty(suite.T(), out)
}

// ----- validateUserAttributesAgainstAllowedTypes -----

func (suite *InboundClientServiceTestSuite) TestValidateUserAttributes_NoOpWhenNoAllowedTypes() {
	svc := &inboundClientService{}
	assertion := &inboundmodel.AssertionConfig{UserAttributes: []string{"email"}}
	assert.NoError(suite.T(), svc.validateUserAttributesAgainstAllowedTypes(
		context.Background(), nil, assertion, nil))
}

func (suite *InboundClientServiceTestSuite) TestValidateUserAttributes_NoOpWhenNoEntityTypeService() {
	svc := &inboundClientService{}
	assertion := &inboundmodel.AssertionConfig{UserAttributes: []string{"email"}}
	assert.NoError(suite.T(), svc.validateUserAttributesAgainstAllowedTypes(
		context.Background(), []string{"employee"}, assertion, nil))
}

func (suite *InboundClientServiceTestSuite) TestValidateUserAttributes_NoOpWhenNoAttributesConfigured() {
	us := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	svc := &inboundClientService{entityType: us, logger: log.GetLogger()}
	assert.NoError(suite.T(), svc.validateUserAttributesAgainstAllowedTypes(
		context.Background(), []string{"employee"}, nil, nil))
}

func (suite *InboundClientServiceTestSuite) TestValidateUserAttributes_ValidAssertionAttribute() {
	us := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	us.EXPECT().GetAttributes(mock.Anything, entitytypepkg.TypeCategoryUser, "employee",
		entitytypepkg.AttributeFilter{AllowNonCredential: true}).
		Return([]entitytypepkg.AttributeInfo{{Attribute: "email"}, {Attribute: "name"}}, nil)
	svc := &inboundClientService{entityType: us, logger: log.GetLogger()}

	assertion := &inboundmodel.AssertionConfig{UserAttributes: []string{"email"}}
	assert.NoError(suite.T(), svc.validateUserAttributesAgainstAllowedTypes(
		context.Background(), []string{"employee"}, assertion, nil))
}

func (suite *InboundClientServiceTestSuite) TestValidateUserAttributes_InvalidAssertionAttribute() {
	us := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	us.EXPECT().GetAttributes(mock.Anything, entitytypepkg.TypeCategoryUser, "employee",
		entitytypepkg.AttributeFilter{AllowNonCredential: true}).
		Return([]entitytypepkg.AttributeInfo{{Attribute: "email"}}, nil)
	svc := &inboundClientService{entityType: us, logger: log.GetLogger()}

	assertion := &inboundmodel.AssertionConfig{UserAttributes: []string{"banana"}}
	assert.ErrorIs(suite.T(), svc.validateUserAttributesAgainstAllowedTypes(
		context.Background(), []string{"employee"}, assertion, nil), ErrInvalidUserAttribute)
}

func (suite *InboundClientServiceTestSuite) TestValidateUserAttributes_VerificationClaims() {
	tests := []struct {
		name      string
		attribute string
		wantErr   error
	}{
		{name: "email contact", attribute: "email_verified"},
		{name: "mobile contact", attribute: "mobile_verified"},
		{name: "not a contact", attribute: "name_verified", wantErr: ErrInvalidUserAttribute},
	}
	for _, tc := range tests {
		suite.Run(tc.name, func() {
			us := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
			us.EXPECT().GetAttributes(mock.Anything, entitytypepkg.TypeCategoryUser, "employee",
				entitytypepkg.AttributeFilter{AllowNonCredential: true}).
				Return([]entitytypepkg.AttributeInfo{{Attribute: "email", Type: "email"},
					{Attribute: "mobile", Type: "mobile"}, {Attribute: "name", Type: "string"}}, nil)
			svc := &inboundClientService{entityType: us, logger: log.GetLogger()}

			assertion := &inboundmodel.AssertionConfig{UserAttributes: []string{tc.attribute}}
			err := svc.validateUserAttributesAgainstAllowedTypes(
				context.Background(), []string{"employee"}, assertion, nil)
			if tc.wantErr != nil {
				assert.ErrorIs(suite.T(), err, tc.wantErr)
				return
			}
			assert.NoError(suite.T(), err)
		})
	}
}

func (suite *InboundClientServiceTestSuite) TestValidateUserAttributes_ValidAccessTokenAttribute() {
	us := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	us.EXPECT().GetAttributes(mock.Anything, entitytypepkg.TypeCategoryUser, "employee",
		entitytypepkg.AttributeFilter{AllowNonCredential: true}).
		Return([]entitytypepkg.AttributeInfo{{Attribute: "email"}}, nil)
	svc := &inboundClientService{entityType: us, logger: log.GetLogger()}

	p := &providers.OAuthProfile{
		Token: &providers.OAuthTokenConfig{
			AccessToken: &providers.AccessTokenConfig{
				UserConfig: &providers.AccessTokenSubConfig{Attributes: []string{"email"}},
			},
		},
	}
	assert.NoError(suite.T(), svc.validateUserAttributesAgainstAllowedTypes(
		context.Background(), []string{"employee"}, nil, p))
}

func (suite *InboundClientServiceTestSuite) TestValidateUserAttributes_InvalidAccessTokenAttribute() {
	us := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	us.EXPECT().GetAttributes(mock.Anything, entitytypepkg.TypeCategoryUser, "employee",
		entitytypepkg.AttributeFilter{AllowNonCredential: true}).
		Return([]entitytypepkg.AttributeInfo{{Attribute: "email"}}, nil)
	svc := &inboundClientService{entityType: us, logger: log.GetLogger()}

	p := &providers.OAuthProfile{
		Token: &providers.OAuthTokenConfig{
			AccessToken: &providers.AccessTokenConfig{
				UserConfig: &providers.AccessTokenSubConfig{Attributes: []string{"unknown_attr"}},
			},
		},
	}
	assert.ErrorIs(suite.T(), svc.validateUserAttributesAgainstAllowedTypes(
		context.Background(), []string{"employee"}, nil, p), ErrInvalidUserAttribute)
}

func (suite *InboundClientServiceTestSuite) TestValidateUserAttributes_InvalidIDTokenAttribute() {
	us := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	us.EXPECT().GetAttributes(mock.Anything, entitytypepkg.TypeCategoryUser, "employee",
		entitytypepkg.AttributeFilter{AllowNonCredential: true}).
		Return([]entitytypepkg.AttributeInfo{{Attribute: "email"}}, nil)
	svc := &inboundClientService{entityType: us, logger: log.GetLogger()}

	p := &providers.OAuthProfile{
		Token: &providers.OAuthTokenConfig{
			IDToken: &providers.IDTokenConfig{UserAttributes: []string{"ghost"}},
		},
	}
	assert.ErrorIs(suite.T(), svc.validateUserAttributesAgainstAllowedTypes(
		context.Background(), []string{"employee"}, nil, p), ErrInvalidUserAttribute)
}

func (suite *InboundClientServiceTestSuite) TestValidateUserAttributes_InvalidUserInfoAttribute() {
	us := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	us.EXPECT().GetAttributes(mock.Anything, entitytypepkg.TypeCategoryUser, "employee",
		entitytypepkg.AttributeFilter{AllowNonCredential: true}).
		Return([]entitytypepkg.AttributeInfo{{Attribute: "email"}}, nil)
	svc := &inboundClientService{entityType: us, logger: log.GetLogger()}

	p := &providers.OAuthProfile{
		UserInfo: &providers.UserInfoConfig{UserAttributes: []string{"ghost"}},
	}
	assert.ErrorIs(suite.T(), svc.validateUserAttributesAgainstAllowedTypes(
		context.Background(), []string{"employee"}, nil, p), ErrInvalidUserAttribute)
}

func (suite *InboundClientServiceTestSuite) TestValidateUserAttributes_ClientErrorMapsToFKError() {
	us := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	us.EXPECT().GetAttributes(mock.Anything, entitytypepkg.TypeCategoryUser, "employee",
		entitytypepkg.AttributeFilter{AllowNonCredential: true}).
		Return(nil, &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "ERR"})
	svc := &inboundClientService{entityType: us, logger: log.GetLogger()}

	assertion := &inboundmodel.AssertionConfig{UserAttributes: []string{"email"}}
	assert.ErrorIs(suite.T(), svc.validateUserAttributesAgainstAllowedTypes(
		context.Background(), []string{"employee"}, assertion, nil), ErrFKInvalidUserType)
}

func (suite *InboundClientServiceTestSuite) TestValidateUserAttributes_ServerErrorMapsToLookupFailed() {
	us := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	us.EXPECT().GetAttributes(mock.Anything, entitytypepkg.TypeCategoryUser, "employee",
		entitytypepkg.AttributeFilter{AllowNonCredential: true}).
		Return(nil, &tidcommon.ServiceError{Type: tidcommon.ServerErrorType, Code: "SRV"})
	svc := &inboundClientService{entityType: us, logger: log.GetLogger()}

	assertion := &inboundmodel.AssertionConfig{UserAttributes: []string{"email"}}
	assert.ErrorIs(suite.T(), svc.validateUserAttributesAgainstAllowedTypes(
		context.Background(), []string{"employee"}, assertion, nil), ErrUserSchemaLookupFailed)
}

func (suite *InboundClientServiceTestSuite) TestValidateUserAttributes_UnionAcrossMultipleTypes() {
	us := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	us.EXPECT().GetAttributes(mock.Anything, entitytypepkg.TypeCategoryUser, "employee",
		entitytypepkg.AttributeFilter{AllowNonCredential: true}).
		Return([]entitytypepkg.AttributeInfo{{Attribute: "email"}}, nil)
	us.EXPECT().GetAttributes(mock.Anything, entitytypepkg.TypeCategoryUser, "contractor",
		entitytypepkg.AttributeFilter{AllowNonCredential: true}).
		Return([]entitytypepkg.AttributeInfo{{Attribute: "agency_name"}}, nil)
	svc := &inboundClientService{entityType: us, logger: log.GetLogger()}

	// "agency_name" only exists in contractor — still valid because union semantics are used.
	assertion := &inboundmodel.AssertionConfig{UserAttributes: []string{"email", "agency_name"}}
	assert.NoError(suite.T(), svc.validateUserAttributesAgainstAllowedTypes(
		context.Background(), []string{"employee", "contractor"}, assertion, nil))
}

func (suite *InboundClientServiceTestSuite) TestValidateUserAttributes_ComputedAttributesSkipSchemaCheck() {
	us := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	us.EXPECT().GetAttributes(mock.Anything, entitytypepkg.TypeCategoryUser, "employee",
		entitytypepkg.AttributeFilter{AllowNonCredential: true}).
		Return([]entitytypepkg.AttributeInfo{{Attribute: "email"}}, nil)
	svc := &inboundClientService{entityType: us, logger: log.GetLogger()}

	// Computed attributes (groups, roles, ouId, ouName, ouHandle, userType) are derived at runtime
	// and are not in the entity schema — they must be accepted without failing validation.
	p := &providers.OAuthProfile{
		Token: &providers.OAuthTokenConfig{
			AccessToken: &providers.AccessTokenConfig{
				UserConfig: &providers.AccessTokenSubConfig{
					Attributes: []string{"email", "groups", "ouId", "ouName", "ouHandle", "roles", "userType"},
				},
			},
			IDToken: &providers.IDTokenConfig{
				UserAttributes: []string{"groups", "ouId"},
			},
		},
		UserInfo: &providers.UserInfoConfig{
			UserAttributes: []string{"groups", "roles"},
		},
	}
	assert.NoError(suite.T(), svc.validateUserAttributesAgainstAllowedTypes(
		context.Background(), []string{"employee"}, nil, p))
}

// ----- CreateInboundClient / UpdateInboundClient / Validate — user attribute validation wired in -----

func (suite *InboundClientServiceTestSuite) TestCreateInboundClient_RejectsInvalidUserAttribute() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(false)

	us := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	// validateAllowedUserTypes (called by validateFKs) checks entity type existence via GetEntityTypeList.
	us.EXPECT().GetEntityTypeList(mock.Anything, mock.Anything, mock.Anything, 0, false).Return(
		&entitytypepkg.EntityTypeListResponse{
			TotalResults: 1,
			Types:        []entitytypepkg.EntityTypeListItem{{Handle: "employee"}},
		}, nil)
	us.EXPECT().GetAttributes(mock.Anything, entitytypepkg.TypeCategoryUser, "employee",
		entitytypepkg.AttributeFilter{AllowNonCredential: true}).
		Return([]entitytypepkg.AttributeInfo{{Attribute: "email"}}, nil)

	svc := newInboundClientService(store, transaction.NewNoOpTransactioner(),
		nil, nil, nil, nil, nil, us, nil, nil, noopCIMDService{}, nil, nil)

	c := validInboundClient()
	c.AllowedUserTypes = []string{"employee"}
	c.Assertion = &inboundmodel.AssertionConfig{UserAttributes: []string{"not_a_real_attr"}}

	err := svc.CreateInboundClient(context.Background(), &c, nil, false)
	assert.ErrorIs(suite.T(), err, ErrInvalidUserAttribute)
}

func (suite *InboundClientServiceTestSuite) TestValidate_RejectsInvalidUserAttribute() {
	store := newInboundClientStoreInterfaceMock(suite.T())

	us := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	// validateAllowedUserTypes (called by validateFKs) checks entity type existence via GetEntityTypeList.
	us.EXPECT().GetEntityTypeList(mock.Anything, mock.Anything, mock.Anything, 0, false).Return(
		&entitytypepkg.EntityTypeListResponse{
			TotalResults: 1,
			Types:        []entitytypepkg.EntityTypeListItem{{Handle: "employee"}},
		}, nil)
	us.EXPECT().GetAttributes(mock.Anything, entitytypepkg.TypeCategoryUser, "employee",
		entitytypepkg.AttributeFilter{AllowNonCredential: true}).
		Return([]entitytypepkg.AttributeInfo{{Attribute: "email"}}, nil)

	svc := newInboundClientService(store, transaction.NewNoOpTransactioner(),
		nil, nil, nil, nil, nil, us, nil, nil, noopCIMDService{}, nil, nil)

	c := validInboundClient()
	c.AllowedUserTypes = []string{"employee"}
	p := validOAuthProfileData()
	p.Token = &providers.OAuthTokenConfig{
		AccessToken: &providers.AccessTokenConfig{
			UserConfig: &providers.AccessTokenSubConfig{Attributes: []string{"bad_attr"}},
		},
	}

	err := svc.Validate(context.Background(), &c, p, true, "")
	assert.ErrorIs(suite.T(), err, ErrInvalidUserAttribute)
}

// --- GetEntityIDsByThemeID service tests ---

func (suite *InboundClientServiceTestSuite) TestGetEntityIDsByThemeID_NegativeLimit() {
	svc := newServiceForTest(newInboundClientStoreInterfaceMock(suite.T()))
	_, _, err := svc.GetEntityIDsByReference(
		context.Background(), resourcedependency.ResourceTypeTheme, "theme-1", -1, 0)
	assert.Error(suite.T(), err)
	assert.Contains(suite.T(), err.Error(), "limit")
}

func (suite *InboundClientServiceTestSuite) TestGetEntityIDsByThemeID_NegativeOffset() {
	svc := newServiceForTest(newInboundClientStoreInterfaceMock(suite.T()))
	_, _, err := svc.GetEntityIDsByReference(
		context.Background(), resourcedependency.ResourceTypeTheme, "theme-1", 10, -1)
	assert.Error(suite.T(), err)
	assert.Contains(suite.T(), err.Error(), "offset")
}

func (suite *InboundClientServiceTestSuite) TestGetEntityIDsByThemeID_StoreError() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().GetEntityIDsByReference(mock.Anything, resourcedependency.ResourceTypeTheme, "theme-1", 10, 0).
		Return(nil, 0, errors.New("db error"))
	svc := newServiceForTest(store)
	_, _, err := svc.GetEntityIDsByReference(
		context.Background(), resourcedependency.ResourceTypeTheme, "theme-1", 10, 0)
	assert.Error(suite.T(), err)
}

func (suite *InboundClientServiceTestSuite) TestGetEntityIDsByThemeID_Success() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().GetEntityIDsByReference(mock.Anything, resourcedependency.ResourceTypeTheme, "theme-1", 10, 0).
		Return([]string{"app-1", "app-2"}, 2, nil)
	svc := newServiceForTest(store)
	ids, total, err := svc.GetEntityIDsByReference(
		context.Background(), resourcedependency.ResourceTypeTheme, "theme-1", 10, 0)
	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), 2, total)
	assert.Equal(suite.T(), []string{"app-1", "app-2"}, ids)
}

// ----- Inbound client attributes -----

func (suite *InboundClientServiceTestSuite) TestExtractConfiguredAttributes() {
	tests := []struct {
		name    string
		client  *providers.InboundClient
		profile *providers.OAuthProfile
		want    []string
	}{
		{
			name:    "nil client and profile",
			client:  nil,
			profile: nil,
			want:    []string{},
		},
		{
			name: "assertion attributes only",
			client: &providers.InboundClient{
				Assertion: &providers.AssertionConfig{UserAttributes: []string{"email", "name"}},
			},
			profile: nil,
			want:    []string{"email", "name"},
		},
		{
			name:   "attributes merged and deduplicated across all sources",
			client: &providers.InboundClient{Assertion: &providers.AssertionConfig{UserAttributes: []string{"email"}}},
			profile: &providers.OAuthProfile{
				Token: &providers.OAuthTokenConfig{
					AccessToken: &providers.AccessTokenConfig{
						UserConfig: &providers.AccessTokenSubConfig{Attributes: []string{"email", "phone"}},
					},
					IDToken: &providers.IDTokenConfig{UserAttributes: []string{"name"}},
				},
				UserInfo: &providers.UserInfoConfig{UserAttributes: []string{"phone", "address"}},
			},
			want: []string{"email", "phone", "name", "address"},
		},
	}

	for _, tt := range tests {
		suite.Run(tt.name, func() {
			got := extractConfiguredAttributes(tt.client, tt.profile)
			assert.ElementsMatch(suite.T(), tt.want, got)
		})
	}
}

func (suite *InboundClientServiceTestSuite) TestGetInboundClientAttributes_MissingClientTreatedAsNoAttributes() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().GetInboundClientByEntityID(mock.Anything, "app1").
		Return(nil, ErrInboundClientNotFound)
	svc := newServiceForTest(store)

	got, err := svc.GetInboundClientAttributes(context.Background(), "app1")

	suite.Require().NoError(err)
	suite.Require().NotNil(got)
	assert.Equal(suite.T(), "app1", got.InboundClientID)
	assert.Empty(suite.T(), got.Attributes)
}

func (suite *InboundClientServiceTestSuite) TestGetInboundClientAttributes_MissingProfileTreatedAsNil() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	client := &providers.InboundClient{
		ID:        "app1",
		Assertion: &providers.AssertionConfig{UserAttributes: []string{"email"}},
	}
	store.EXPECT().GetInboundClientByEntityID(mock.Anything, "app1").Return(client, nil)
	store.EXPECT().GetOAuthProfileByEntityID(mock.Anything, "app1").
		Return(nil, ErrInboundClientNotFound)
	svc := newServiceForTest(store)

	got, err := svc.GetInboundClientAttributes(context.Background(), "app1")

	suite.Require().NoError(err)
	suite.Require().NotNil(got)
	assert.Equal(suite.T(), "app1", got.InboundClientID)
	assert.ElementsMatch(suite.T(), []string{"email"}, got.Attributes)
}

func (suite *InboundClientServiceTestSuite) TestListInboundClientAttributes() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().GetInboundClientList(mock.Anything, serverconst.MaxCompositeStoreRecords).
		Return([]providers.InboundClient{
			{ID: "app1", Assertion: &providers.AssertionConfig{UserAttributes: []string{"email"}}},
			{ID: "app2"},
		}, nil)
	store.EXPECT().GetOAuthProfileByEntityID(mock.Anything, "app1").
		Return(&providers.OAuthProfile{UserInfo: &providers.UserInfoConfig{UserAttributes: []string{"name"}}}, nil)
	store.EXPECT().GetOAuthProfileByEntityID(mock.Anything, "app2").
		Return(nil, ErrInboundClientNotFound)
	svc := newServiceForTest(store)

	got, err := svc.ListInboundClientAttributes(context.Background())

	suite.Require().NoError(err)
	suite.Require().Len(got, 2)
	assert.Equal(suite.T(), "app1", got[0].InboundClientID)
	assert.ElementsMatch(suite.T(), []string{"email", "name"}, got[0].Attributes)
	assert.Equal(suite.T(), "app2", got[1].InboundClientID)
	assert.Empty(suite.T(), got[1].Attributes)
}

// ----- reconcileReferencedFlows -----

func (suite *InboundClientServiceTestSuite) TestReconcileReferencedFlows_NilFlowMgtSkips() {
	svc := &inboundClientService{}
	c := &inboundmodel.InboundClient{AuthFlowID: "auth"}
	assert.NoError(suite.T(), svc.reconcileReferencedFlows(context.Background(), c))
}

func (suite *InboundClientServiceTestSuite) TestReconcileReferencedFlows_DoesNotAutoFillMissingRegistration() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "auth").Return(
		[]flowmgt.CallTarget{{FlowID: "reg-b", FlowType: providers.FlowTypeRegistration}}, nil)
	svc := &inboundClientService{flowMgt: flowMgt}
	c := &inboundmodel.InboundClient{AuthFlowID: "auth"}
	suite.Require().NoError(svc.reconcileReferencedFlows(context.Background(), c))
	assert.Empty(suite.T(), c.RegistrationFlowID, "reconcile must not auto-fill RegistrationFlowID")
	assert.False(suite.T(), c.IsRegistrationFlowEnabled)
}

func (suite *InboundClientServiceTestSuite) TestReconcileReferencedFlows_DoesNotAutoFillMissingRecovery() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "auth").Return(
		[]flowmgt.CallTarget{{FlowID: "rec-b", FlowType: providers.FlowTypeRecovery}}, nil)
	svc := &inboundClientService{flowMgt: flowMgt}
	c := &inboundmodel.InboundClient{AuthFlowID: "auth"}
	suite.Require().NoError(svc.reconcileReferencedFlows(context.Background(), c))
	assert.Empty(suite.T(), c.RecoveryFlowID, "reconcile must not auto-fill RecoveryFlowID")
	assert.False(suite.T(), c.IsRecoveryFlowEnabled)
}

func (suite *InboundClientServiceTestSuite) TestReconcileReferencedFlows_AutoFillsMissingSignOut() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "auth").Return(
		[]flowmgt.CallTarget{{FlowID: "so-b", FlowType: providers.FlowTypeSignOut}}, nil)
	svc := &inboundClientService{flowMgt: flowMgt}
	c := &inboundmodel.InboundClient{AuthFlowID: "auth"}
	suite.Require().NoError(svc.reconcileReferencedFlows(context.Background(), c))
	assert.Equal(suite.T(), "so-b", c.SignOutFlowID)
}

func (suite *InboundClientServiceTestSuite) TestReconcileReferencedFlows_MatchingBindingPreservesEnableFlag() {
	// When the app already has RegistrationFlowID set and it matches the referenced target,
	// reconcile must not touch the IsRegistrationFlowEnabled flag.
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "auth").Return(
		[]flowmgt.CallTarget{{FlowID: "reg-a", FlowType: providers.FlowTypeRegistration}}, nil)
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "reg-a").Return(nil, nil)
	svc := &inboundClientService{flowMgt: flowMgt}
	c := &inboundmodel.InboundClient{
		AuthFlowID:                "auth",
		RegistrationFlowID:        "reg-a",
		IsRegistrationFlowEnabled: true,
	}
	suite.Require().NoError(svc.reconcileReferencedFlows(context.Background(), c))
	assert.True(suite.T(), c.IsRegistrationFlowEnabled)
}

func (suite *InboundClientServiceTestSuite) TestReconcileReferencedFlows_MismatchStillRejects() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "auth").Return(
		[]flowmgt.CallTarget{{FlowID: "reg-b", FlowType: providers.FlowTypeRegistration}}, nil)
	svc := &inboundClientService{flowMgt: flowMgt}
	c := &inboundmodel.InboundClient{AuthFlowID: "auth", RegistrationFlowID: "reg-a"}
	err := svc.reconcileReferencedFlows(context.Background(), c)
	var fm *FlowMismatchError
	suite.Require().True(errors.As(err, &fm))
	assert.Equal(suite.T(), providers.FlowTypeRegistration, fm.FlowType)
	assert.Equal(suite.T(), "reg-a", c.RegistrationFlowID, "mismatch must not clobber the existing binding")
}

func (suite *InboundClientServiceTestSuite) TestReconcileReferencedFlows_MismatchedCIBATargetRejects() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "auth").Return(
		[]flowmgt.CallTarget{{FlowID: "ciba-b", FlowType: providers.FlowTypeCIBA}}, nil)
	svc := &inboundClientService{flowMgt: flowMgt}
	c := &inboundmodel.InboundClient{AuthFlowID: "auth", CIBAFlowID: "ciba-a"}
	err := svc.reconcileReferencedFlows(context.Background(), c)
	var fm *FlowMismatchError
	suite.Require().True(errors.As(err, &fm))
	assert.Equal(suite.T(), providers.FlowTypeAuthentication, fm.SourceFlowType)
	assert.Equal(suite.T(), providers.FlowTypeCIBA, fm.FlowType)
}

func (suite *InboundClientServiceTestSuite) TestReconcileReferencedFlows_MismatchedAuthTargetRejects() {
	// A recovery flow referencing an AUTHENTICATION target different from the app's AuthFlowID
	// must be rejected — direct-init auth for the app runs a different flow than the recovery
	// path composes with, which is an invariant violation.
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "auth-a").Return(nil, nil)
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "rec-a").Return(
		[]flowmgt.CallTarget{{FlowID: "auth-b", FlowType: providers.FlowTypeAuthentication}}, nil)
	svc := &inboundClientService{flowMgt: flowMgt}
	c := &inboundmodel.InboundClient{AuthFlowID: "auth-a", RecoveryFlowID: "rec-a"}
	err := svc.reconcileReferencedFlows(context.Background(), c)
	var fm *FlowMismatchError
	suite.Require().True(errors.As(err, &fm))
	assert.Equal(suite.T(), providers.FlowTypeRecovery, fm.SourceFlowType)
	assert.Equal(suite.T(), providers.FlowTypeAuthentication, fm.FlowType)
}

func (suite *InboundClientServiceTestSuite) TestReconcileReferencedFlows_UnsetAuthAllowsAnyAuthTarget() {
	// When the app has no AuthFlowID configured, a recovery flow referencing an AUTHENTICATION
	// target must be allowed — there is no direct-init auth binding to conflict with, and
	// AuthFlowID has no disable toggle so we do not auto-fill it either.
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "rec-a").Return(
		[]flowmgt.CallTarget{{FlowID: "auth-x", FlowType: providers.FlowTypeAuthentication}}, nil)
	svc := &inboundClientService{flowMgt: flowMgt}
	c := &inboundmodel.InboundClient{RecoveryFlowID: "rec-a"}
	suite.Require().NoError(svc.reconcileReferencedFlows(context.Background(), c))
	assert.Empty(suite.T(), c.AuthFlowID, "reconcile must not auto-fill AuthFlowID")
}

func (suite *InboundClientServiceTestSuite) TestReconcileReferencedFlows_SameTypeCallIsSubroutine() {
	// A registration flow that CALLs another registration flow is subroutine composition, not an
	// alternate entry point — must not be flagged even when the target differs from the app's
	// RegistrationFlowID.
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "auth").Return(nil, nil)
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "reg-a").Return(
		[]flowmgt.CallTarget{{FlowID: "reg-helper", FlowType: providers.FlowTypeRegistration}}, nil)
	svc := &inboundClientService{flowMgt: flowMgt}
	c := &inboundmodel.InboundClient{AuthFlowID: "auth", RegistrationFlowID: "reg-a"}
	suite.Require().NoError(svc.reconcileReferencedFlows(context.Background(), c))
	assert.Equal(suite.T(), "reg-a", c.RegistrationFlowID)
}

// ----- validateReferencedFlows -----

func (suite *InboundClientServiceTestSuite) TestValidateReferencedFlows_NilFlowMgtSkips() {
	svc := &inboundClientService{}
	c := &inboundmodel.InboundClient{AuthFlowID: "auth", RegistrationFlowID: "reg-a"}
	assert.NoError(suite.T(), svc.validateReferencedFlows(context.Background(), c))
}

func (suite *InboundClientServiceTestSuite) TestValidateReferencedFlows_MatchingTargetsPass() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "auth").Return(
		[]flowmgt.CallTarget{
			{FlowID: "reg-a", FlowType: providers.FlowTypeRegistration},
			{FlowID: "rec-a", FlowType: providers.FlowTypeRecovery},
		}, nil)
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "reg-a").Return(nil, nil)
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "rec-a").Return(nil, nil)
	svc := &inboundClientService{flowMgt: flowMgt}
	c := &inboundmodel.InboundClient{
		AuthFlowID: "auth", RegistrationFlowID: "reg-a", RecoveryFlowID: "rec-a",
	}
	assert.NoError(suite.T(), svc.validateReferencedFlows(context.Background(), c))
}

func (suite *InboundClientServiceTestSuite) TestValidateReferencedFlows_CrossTypeMismatchRejected() {
	// Cross-type CALL from the auth flow to a reg/recovery/signout flow whose ID differs from the
	// app's binding of that type must be rejected. The three target types share this behavior;
	// exercise them via a table so the linter does not flag three near-identical bodies.
	cases := []struct {
		name       string
		target     flowmgt.CallTarget
		configured func(*inboundmodel.InboundClient)
		typeLabel  string
	}{
		{
			name:       "registration",
			target:     flowmgt.CallTarget{FlowID: "reg-b", FlowType: providers.FlowTypeRegistration},
			configured: func(c *inboundmodel.InboundClient) { c.RegistrationFlowID = "reg-a" },
			typeLabel:  "registration",
		},
		{
			name:       "recovery",
			target:     flowmgt.CallTarget{FlowID: "rec-b", FlowType: providers.FlowTypeRecovery},
			configured: func(c *inboundmodel.InboundClient) { c.RecoveryFlowID = "rec-a" },
			typeLabel:  "recovery",
		},
		{
			name:       "signout",
			target:     flowmgt.CallTarget{FlowID: "so-b", FlowType: providers.FlowTypeSignOut},
			configured: func(c *inboundmodel.InboundClient) { c.SignOutFlowID = "so-a" },
			typeLabel:  "signout",
		},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
			flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "auth").Return(
				[]flowmgt.CallTarget{tc.target}, nil)
			flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, mock.Anything).
				Return(nil, nil).Maybe()
			svc := &inboundClientService{flowMgt: flowMgt}
			c := &inboundmodel.InboundClient{AuthFlowID: "auth"}
			tc.configured(c)

			err := svc.validateReferencedFlows(context.Background(), c)

			var fm *FlowMismatchError
			suite.Require().True(errors.As(err, &fm))
			assert.Equal(suite.T(), providers.FlowTypeAuthentication, fm.SourceFlowType)
			assert.Equal(suite.T(), tc.target.FlowType, fm.FlowType)
			assert.Contains(suite.T(), fm.Error(), "invokes a "+tc.typeLabel+" flow")
			assert.Contains(suite.T(), fm.Error(), "not the configured "+tc.typeLabel+" flow")
		})
	}
}

func (suite *InboundClientServiceTestSuite) TestValidateReferencedFlows_RegistrationMissingOnAppIsAllowed() {
	// Validate-only path (used from RevalidateFKs during flow updates) must NOT reject when the
	// referencing app has an unset registration binding — we can't mutate apps from that path.
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "auth").Return(
		[]flowmgt.CallTarget{{FlowID: "reg-b", FlowType: providers.FlowTypeRegistration}}, nil)
	svc := &inboundClientService{flowMgt: flowMgt}
	c := &inboundmodel.InboundClient{AuthFlowID: "auth"}
	assert.NoError(suite.T(), svc.validateReferencedFlows(context.Background(), c))
	assert.Empty(suite.T(), c.RegistrationFlowID, "validate-only path must not mutate the client")
}

func (suite *InboundClientServiceTestSuite) TestValidateReferencedFlows_RecoveryMissingOnAppIsAllowed() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "auth").Return(
		[]flowmgt.CallTarget{{FlowID: "rec-b", FlowType: providers.FlowTypeRecovery}}, nil)
	svc := &inboundClientService{flowMgt: flowMgt}
	c := &inboundmodel.InboundClient{AuthFlowID: "auth"}
	assert.NoError(suite.T(), svc.validateReferencedFlows(context.Background(), c))
	assert.Empty(suite.T(), c.RecoveryFlowID)
}

func (suite *InboundClientServiceTestSuite) TestValidateReferencedFlows_AuthTargetMatchingPasses() {
	// A reachable AUTHENTICATION target that matches the app's AuthFlowID must not be flagged.
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "auth").Return(nil, nil)
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "reg-a").Return(
		[]flowmgt.CallTarget{{FlowID: "auth", FlowType: providers.FlowTypeAuthentication}}, nil)
	svc := &inboundClientService{flowMgt: flowMgt}
	c := &inboundmodel.InboundClient{AuthFlowID: "auth", RegistrationFlowID: "reg-a"}
	assert.NoError(suite.T(), svc.validateReferencedFlows(context.Background(), c))
}

func (suite *InboundClientServiceTestSuite) TestValidateReferencedFlows_AuthTargetMismatchFromRegistration() {
	// A registration flow that calls an AUTHENTICATION flow different from the app's AuthFlowID is a mismatch.
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "auth").Return(nil, nil)
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "reg-a").Return(
		[]flowmgt.CallTarget{{FlowID: "other-auth", FlowType: providers.FlowTypeAuthentication}}, nil)
	svc := &inboundClientService{flowMgt: flowMgt}
	c := &inboundmodel.InboundClient{AuthFlowID: "auth", RegistrationFlowID: "reg-a"}
	err := svc.validateReferencedFlows(context.Background(), c)
	var fm *FlowMismatchError
	suite.Require().True(errors.As(err, &fm))
	assert.Equal(suite.T(), providers.FlowTypeRegistration, fm.SourceFlowType)
	assert.Equal(suite.T(), providers.FlowTypeAuthentication, fm.FlowType)
	assert.Contains(suite.T(), fm.Error(), "registration flow invokes a authentication flow")
	assert.Contains(suite.T(), fm.Error(), "not the configured authentication flow")
}

func (suite *InboundClientServiceTestSuite) TestValidateReferencedFlows_AuthMissingWhenReferencedIsAllowed() {
	// The validate-only path treats an unset app field as OK — the reconcile path handles auth
	// differently (it does not auto-fill AuthFlowID since there's no disable toggle).
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "rec-a").Return(
		[]flowmgt.CallTarget{{FlowID: "auth-x", FlowType: providers.FlowTypeAuthentication}}, nil)
	svc := &inboundClientService{flowMgt: flowMgt}
	c := &inboundmodel.InboundClient{RecoveryFlowID: "rec-a"}
	assert.NoError(suite.T(), svc.validateReferencedFlows(context.Background(), c))
	assert.Empty(suite.T(), c.AuthFlowID)
}

func (suite *InboundClientServiceTestSuite) TestValidateReferencedFlows_SignOutTargetMatchingPasses() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "auth").Return(
		[]flowmgt.CallTarget{{FlowID: "so-a", FlowType: providers.FlowTypeSignOut}}, nil)
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "so-a").Return(nil, nil)
	svc := &inboundClientService{flowMgt: flowMgt}
	c := &inboundmodel.InboundClient{AuthFlowID: "auth", SignOutFlowID: "so-a"}
	assert.NoError(suite.T(), svc.validateReferencedFlows(context.Background(), c))
}

func (suite *InboundClientServiceTestSuite) TestValidateReferencedFlows_SignOutMissingOnAppIsAllowed() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "auth").Return(
		[]flowmgt.CallTarget{{FlowID: "so-b", FlowType: providers.FlowTypeSignOut}}, nil)
	svc := &inboundClientService{flowMgt: flowMgt}
	c := &inboundmodel.InboundClient{AuthFlowID: "auth"}
	assert.NoError(suite.T(), svc.validateReferencedFlows(context.Background(), c))
	assert.Empty(suite.T(), c.SignOutFlowID)
}

func (suite *InboundClientServiceTestSuite) TestValidateReferencedFlows_SignOutStartWalksAndAllowsUnsetReg() {
	// Walking must start from SignOutFlowID too when set. Under the validate-only path an unset
	// RegistrationFlowID is not a rejection.
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "so-a").Return(
		[]flowmgt.CallTarget{{FlowID: "reg-b", FlowType: providers.FlowTypeRegistration}}, nil)
	svc := &inboundClientService{flowMgt: flowMgt}
	c := &inboundmodel.InboundClient{SignOutFlowID: "so-a"}
	assert.NoError(suite.T(), svc.validateReferencedFlows(context.Background(), c))
	assert.Empty(suite.T(), c.RegistrationFlowID)
}

func (suite *InboundClientServiceTestSuite) TestValidateReferencedFlows_WalkerServerErrorMapped() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "auth").Return(nil, &tidcommon.ServiceError{Code: "E"})
	svc := &inboundClientService{flowMgt: flowMgt}
	c := &inboundmodel.InboundClient{AuthFlowID: "auth"}
	assert.ErrorIs(suite.T(),
		svc.validateReferencedFlows(context.Background(), c),
		ErrFKFlowServerError)
}

func subjectAttrFilter() entitytypepkg.AttributeFilter {
	return entitytypepkg.AttributeFilter{
		AllowNonCredential: true, RequiredOnly: true, UniqueOnly: true,
	}
}

func (suite *InboundClientServiceTestSuite) TestValidateSubjectAttributeMapping_NoOpWhenNilMapping() {
	svc := &inboundClientService{entityType: entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())}
	assert.NoError(suite.T(), svc.validateSubjectAttributeMapping(
		context.Background(), nil, []string{"employee"}))
}

func (suite *InboundClientServiceTestSuite) TestValidateSubjectAttributeMapping_NoOpWhenEmptyMapping() {
	svc := &inboundClientService{entityType: entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())}
	assert.NoError(suite.T(), svc.validateSubjectAttributeMapping(
		context.Background(), map[string]string{}, []string{"employee"}))
}

func (suite *InboundClientServiceTestSuite) TestValidateSubjectAttributeMapping_RejectsEmptyAttribute() {
	svc := &inboundClientService{
		entityType: entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T()), logger: log.GetLogger()}
	assert.ErrorIs(suite.T(), svc.validateSubjectAttributeMapping(
		context.Background(), map[string]string{"employee": ""}, []string{"employee"}),
		ErrFKInvalidSubjectAttributeMapping)
}

func (suite *InboundClientServiceTestSuite) TestValidateSubjectAttributeMapping_RejectsUserTypeNotAllowed() {
	svc := &inboundClientService{
		entityType: entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T()), logger: log.GetLogger()}
	assert.ErrorIs(suite.T(), svc.validateSubjectAttributeMapping(
		context.Background(), map[string]string{"contractor": "email"}, []string{"employee"}),
		ErrFKInvalidSubjectAttributeMapping)
}

func (suite *InboundClientServiceTestSuite) TestValidateSubjectAttributeMapping_RejectsNonQualifyingAttribute() {
	us := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	us.EXPECT().GetAttributes(mock.Anything, entitytypepkg.TypeCategoryUser, "employee", subjectAttrFilter()).
		Return([]entitytypepkg.AttributeInfo{{Attribute: "empNo"}}, nil)
	svc := &inboundClientService{entityType: us, logger: log.GetLogger()}
	assert.ErrorIs(suite.T(), svc.validateSubjectAttributeMapping(
		context.Background(), map[string]string{"employee": "email"}, []string{"employee"}),
		ErrFKInvalidSubjectAttributeMapping)
}

func (suite *InboundClientServiceTestSuite) TestValidateSubjectAttributeMapping_Valid() {
	for _, kind := range []string{entitytypemodel.TypeString, entitytypemodel.TypeEmail, entitytypemodel.TypeMobile} {
		suite.Run(kind, func() {
			schema, err := entitytypemodel.CompileSchema(
				json.RawMessage(`{"contact":{"type":"` + kind + `","required":true,"unique":true}}`))
			suite.Require().NoError(err)
			us := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
			us.EXPECT().GetAttributes(mock.Anything, entitytypepkg.TypeCategoryUser, "employee", subjectAttrFilter()).
				Return(schema.GetAttributes(subjectAttrFilter()), nil)
			svc := &inboundClientService{entityType: us, logger: log.GetLogger()}
			assert.NoError(suite.T(), svc.validateSubjectAttributeMapping(
				context.Background(), map[string]string{"employee": "contact"}, []string{"employee"}))
		})
	}
}

func (suite *InboundClientServiceTestSuite) TestValidateSubjectAttributeMapping_RejectsIneligibleTypesAndConstraints() {
	for _, definition := range []string{
		`{"type":"number","required":true,"unique":true}`,
		`{"type":"email","required":false,"unique":true}`,
		`{"type":"mobile","required":true,"unique":false}`,
		`{"type":"string","required":true,"unique":true,"credential":true}`,
	} {
		suite.Run(definition, func() {
			schema, err := entitytypemodel.CompileSchema(json.RawMessage(`{"contact":` + definition + `}`))
			suite.Require().NoError(err)
			us := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
			us.EXPECT().GetAttributes(mock.Anything, entitytypepkg.TypeCategoryUser, "employee", subjectAttrFilter()).
				Return(schema.GetAttributes(subjectAttrFilter()), nil)
			svc := &inboundClientService{entityType: us, logger: log.GetLogger()}
			assert.ErrorIs(suite.T(), svc.validateSubjectAttributeMapping(
				context.Background(), map[string]string{"employee": "contact"}, []string{"employee"}),
				ErrFKInvalidSubjectAttributeMapping)
		})
	}
}

func (suite *InboundClientServiceTestSuite) TestValidateSubjectAttributeMapping_SchemaLookupError() {
	us := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	us.EXPECT().GetAttributes(mock.Anything, entitytypepkg.TypeCategoryUser, "employee", subjectAttrFilter()).
		Return(nil, &tidcommon.ServiceError{Code: "ERR"})
	svc := &inboundClientService{entityType: us, logger: log.GetLogger()}
	assert.ErrorIs(suite.T(), svc.validateSubjectAttributeMapping(
		context.Background(), map[string]string{"employee": "email"}, []string{"employee"}),
		ErrUniqueAttributeLookupFailed)
}

func (suite *InboundClientServiceTestSuite) TestValidateBackchannelLogoutURI() {
	cases := []struct {
		name   string
		uri    string
		public bool
		want   error
	}{
		{"empty is allowed", "", false, nil},
		{"https", "https://rp.example.com/backchannel-logout", false, nil},
		{"https for a public client", "https://spa.example.com/bcl", true, nil},
		{"http for a confidential client", "http://rp.internal:8080/bcl", false, nil},
		{"loopback rejected by default", "https://127.0.0.1/bcl", false, ErrOAuthBackchannelLogoutURIPrivateHost},
		{"http for a public client", "http://spa.example.com/bcl", true, ErrOAuthBackchannelLogoutURIRequiresHTTPS},
		{"custom scheme", "myapp://logout", false, ErrOAuthInvalidBackchannelLogoutURI},
		{"no host", "https:///bcl", false, ErrOAuthInvalidBackchannelLogoutURI},
		{"port without host", "https://:443/bcl", false, ErrOAuthInvalidBackchannelLogoutURI},
		{"relative", "/bcl", false, ErrOAuthInvalidBackchannelLogoutURI},
		{"fragment", "https://rp.example.com/bcl#x", false, ErrOAuthInvalidBackchannelLogoutURI},
		{"empty fragment", "https://rp.example.com/bcl#", false, ErrOAuthInvalidBackchannelLogoutURI},
		{"userinfo", "https://user:secret@rp.example.com/bcl", false, ErrOAuthInvalidBackchannelLogoutURI},
		{"port, path and query are allowed", "https://rp.example.com:8443/bcl?tenant=a", false, nil},
		{"wildcard in host", "https://*.example.com/bcl", false, ErrOAuthInvalidBackchannelLogoutURI},
		{"wildcard in path", "https://rp.example.com/*", false, ErrOAuthInvalidBackchannelLogoutURI},
		{"unparsable", "https://rp.example.com/%zz", false, ErrOAuthInvalidBackchannelLogoutURI},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			p := &providers.OAuthProfile{BackchannelLogoutURI: tc.uri, PublicClient: tc.public}
			assert.ErrorIs(suite.T(), validateBackchannelLogoutURI(p, false), tc.want)
		})
	}
}

// With private addresses not allowed, as default.json ships server.allow_private_addresses, the guard is on.
func (suite *InboundClientServiceTestSuite) TestValidateBackchannelLogoutURI_RejectPrivateAddresses() {
	rejected := []string{
		"https://localhost/bcl", "https://app.localhost/bcl", "http://127.0.0.1:8080/bcl", "https://[::1]/bcl",
		"https://169.254.169.254/latest", "https://10.0.0.5/bcl", "https://172.16.1.1/bcl",
		"https://192.168.1.10/bcl", "https://[fd00::1]/bcl", "https://0.0.0.0/bcl",
	}
	for _, uri := range rejected {
		p := &providers.OAuthProfile{BackchannelLogoutURI: uri}
		assert.ErrorIs(suite.T(), validateBackchannelLogoutURI(p, false), ErrOAuthBackchannelLogoutURIPrivateHost, uri)
	}
	allowed := []string{"https://rp.example.com/bcl", "https://8.8.8.8/bcl", "https://rp.internal/bcl"}
	for _, uri := range allowed {
		p := &providers.OAuthProfile{BackchannelLogoutURI: uri}
		assert.NoError(suite.T(), validateBackchannelLogoutURI(p, false), uri)
	}
}

// An operator with relying parties on internal networks can turn the guard off with
// server.allow_private_addresses.
func (suite *InboundClientServiceTestSuite) TestValidateBackchannelLogoutURI_GuardOffAcceptsPrivateHosts() {
	for _, uri := range []string{"https://localhost/bcl", "http://127.0.0.1:8080/bcl", "https://10.0.0.5/bcl"} {
		p := &providers.OAuthProfile{BackchannelLogoutURI: uri}
		assert.NoError(suite.T(), validateBackchannelLogoutURI(p, true), uri)
	}
}

const (
	admittedClientID = "m2m-client"
	admittedAppID    = "m2m-app"
	ownerOUID        = "m2m-root"
	otherOUID        = "m2m-child-a"
	appSharingType   = sharing.ResourceType("application")
)

// AccessingOUTestSuite covers the rule that decides which organization units a client may be used
// on behalf of. The caller asks it explicitly; resolution itself stays global.
type AccessingOUTestSuite struct {
	suite.Suite
	sharingSvc *sharingmock.SharingServiceInterfaceMock
}

func TestAccessingOUTestSuite(t *testing.T) {
	suite.Run(t, new(AccessingOUTestSuite))
}

func (s *AccessingOUTestSuite) SetupTest() {
	s.sharingSvc = sharingmock.NewSharingServiceInterfaceMock(s.T())
}

// check asks the rule about a client owned by ownerOUID, for the unit named on ctx.
func (s *AccessingOUTestSuite) check(
	ctx context.Context, sharingSvc sharing.SharingServiceInterface, category providers.EntityCategory,
) (bool, *tidcommon.ServiceError) {
	// Applications are the only shareable category.
	sharedTypes := NewSharedTypeResolverMock(s.T())
	sharedTypes.EXPECT().GetSharedResourceType(mock.Anything).RunAndReturn(
		func(category providers.EntityCategory) (sharing.ResourceType, bool) {
			return appSharingType, category == providers.EntityCategoryApp
		}).Maybe()
	svc := &inboundClientService{
		sharingService: sharingSvc,
		sharedTypes:    sharedTypes,
		logger:         log.GetLogger(),
	}
	return svc.IsClientAccessibleFromOU(ctx, &providers.OAuthClient{
		ID: admittedAppID, ClientID: admittedClientID, OUID: ownerOUID, EntityCategory: category,
	}, syscontext.GetAccessingOUID(ctx))
}

// admits asserts the rule answered yes without failing.
func (s *AccessingOUTestSuite) admits(accessible bool, svcErr *tidcommon.ServiceError) {
	s.Require().Nil(svcErr)
	s.True(accessible)
}

// refuses asserts the rule answered no, which is a decision rather than a failure.
func (s *AccessingOUTestSuite) refuses(accessible bool, svcErr *tidcommon.ServiceError) {
	s.Require().Nil(svcErr, "a refusal is an answer, not an error")
	s.False(accessible)
}

// A request naming no organization unit is the ordinary one, and the rule stays out of its way
// entirely: nothing is asked of the sharing framework.
func (s *AccessingOUTestSuite) TestNoAccessingOULeavesResolutionUntouched() {
	s.admits(s.check(context.Background(), s.sharingSvc, providers.EntityCategoryApp))
	s.sharingSvc.AssertNotCalled(s.T(), "IsVisible", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// A client's own organization unit needs no policy. The framework would answer the same, but only
// after resolving ownership, and this is the common case on the token path.
func (s *AccessingOUTestSuite) TestOwnOrganizationUnitNeedsNoPolicy() {
	ctx := syscontext.WithAccessingOUID(context.Background(), ownerOUID)

	s.admits(s.check(ctx, s.sharingSvc, providers.EntityCategoryApp))
	s.sharingSvc.AssertNotCalled(s.T(), "IsVisible", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// A runtime context must NOT skip the check. The token endpoint is a public path, and the security
// layer marks every public request as an internal runtime caller so the authorization layer lets it
// through; treating that as "trusted, skip" would disable admission on exactly the requests it
// exists for, admitting every organization unit that merely exists.
func (s *AccessingOUTestSuite) TestARuntimeContextStillGetsAccessChecked() {
	ctx := security.WithRuntimeContext(syscontext.WithAccessingOUID(context.Background(), otherOUID))
	s.sharingSvc.EXPECT().IsVisible(mock.Anything, appSharingType, admittedAppID, otherOUID).
		Return(false, nil).Once()

	s.refuses(s.check(ctx, s.sharingSvc, providers.EntityCategoryApp))
}

// Another organization unit resolves exactly when a sharing policy reached it.
func (s *AccessingOUTestSuite) TestReachedOrganizationUnitResolves() {
	ctx := syscontext.WithAccessingOUID(context.Background(), otherOUID)
	s.sharingSvc.EXPECT().IsVisible(mock.Anything, appSharingType, admittedAppID, otherOUID).
		Return(true, nil).Once()

	s.admits(s.check(ctx, s.sharingSvc, providers.EntityCategoryApp))
}

// An organization unit no policy reached does not resolve the client at all. Refusing in resolution
// rather than at a grant handler is what keeps one registration usable everywhere it is allowed and
// nowhere else.
func (s *AccessingOUTestSuite) TestUnreachedOrganizationUnitIsRefused() {
	ctx := syscontext.WithAccessingOUID(context.Background(), otherOUID)
	s.sharingSvc.EXPECT().IsVisible(mock.Anything, appSharingType, admittedAppID, otherOUID).
		Return(false, nil).Once()

	s.refuses(s.check(ctx, s.sharingSvc, providers.EntityCategoryApp))
}

// Outside the server there is no sharing framework, so nothing can say a client was shared. That
// refuses every organization unit but the client's own, rather than admitting on the strength of a
// check that cannot run.
func (s *AccessingOUTestSuite) TestMissingFrameworkRefusesEveryOtherOrganizationUnit() {
	ctx := syscontext.WithAccessingOUID(context.Background(), otherOUID)

	s.refuses(s.check(ctx, nil, providers.EntityCategoryApp))
}

// A kind of client no resource type is registered for cannot be shared, so it is usable in its own
// organization unit alone. Agents become shareable by gaining an entry, not by changing this.
func (s *AccessingOUTestSuite) TestAnUnshareableKindIsRefusedElsewhere() {
	ctx := syscontext.WithAccessingOUID(context.Background(), otherOUID)

	s.refuses(s.check(ctx, s.sharingSvc, providers.EntityCategoryAgent))
	s.sharingSvc.AssertNotCalled(s.T(), "IsVisible", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// A failed lookup is not an answer. Reporting it as "not shared" would turn a broken dependency
// into a refusal the caller would spend time trying to fix in its own configuration.
func (s *AccessingOUTestSuite) TestLookupFailureIsNotARefusal() {
	ctx := syscontext.WithAccessingOUID(context.Background(), otherOUID)
	s.sharingSvc.EXPECT().IsVisible(mock.Anything, appSharingType, admittedAppID, otherOUID).
		Return(false, &tidcommon.InternalServerError).Once()

	accessible, svcErr := s.check(ctx, s.sharingSvc, providers.EntityCategoryApp)

	s.Require().NotNil(svcErr, "a broken dependency must not read as a policy decision")
	s.False(accessible)
}

// An organization unit that does not exist comes back as the client error it is, for the caller to refuse.
func (s *AccessingOUTestSuite) TestUnknownUnitIsReturnedAsAClientError() {
	ctx := syscontext.WithAccessingOUID(context.Background(), "no-such-ou")
	notFound := &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "OU-1003"}
	s.sharingSvc.EXPECT().IsVisible(mock.Anything, appSharingType, admittedAppID, "no-such-ou").
		Return(false, notFound).Once()

	accessible, svcErr := s.check(ctx, s.sharingSvc, providers.EntityCategoryApp)

	s.Equal(notFound, svcErr)
	s.False(accessible)
}

// serviceForEntity returns a service whose entity provider finds admittedAppID, owned by ownerOUID, of
// the given category, or answers with entityErr.
func (s *AccessingOUTestSuite) serviceForEntity(
	category providers.EntityCategory, entityErr *entityprovider.EntityProviderError,
) *inboundClientService {
	sharedTypes := NewSharedTypeResolverMock(s.T())
	sharedTypes.EXPECT().GetSharedResourceType(mock.Anything).RunAndReturn(
		func(category providers.EntityCategory) (sharing.ResourceType, bool) {
			return appSharingType, category == providers.EntityCategoryApp
		}).Maybe()
	ep := entityprovidermock.NewEntityProviderInterfaceMock(s.T())
	if entityErr != nil {
		ep.EXPECT().GetEntityProfile(mock.Anything, admittedAppID).Return(nil, entityErr).Maybe()
	} else {
		ep.EXPECT().GetEntityProfile(mock.Anything, admittedAppID).Return(
			&providers.Entity{ID: admittedAppID, OUID: ownerOUID, Category: category}, nil).Maybe()
	}
	return &inboundClientService{
		entityProvider: ep,
		sharingService: s.sharingSvc,
		sharedTypes:    sharedTypes,
		logger:         log.GetLogger(),
	}
}

// The entity-addressed check answers the same rule from the client's entity, so it serves clients
// with no OAuth configuration.
func (s *AccessingOUTestSuite) TestAccessByEntityIDFollowsTheSameRule() {
	s.Run("no unit named", func() {
		s.admits(s.serviceForEntity(providers.EntityCategoryApp, nil).
			IsClientAccessibleFromOUByEntityID(context.Background(), admittedAppID, ""))
	})
	s.Run("its own unit", func() {
		s.admits(s.serviceForEntity(providers.EntityCategoryApp, nil).
			IsClientAccessibleFromOUByEntityID(context.Background(), admittedAppID, ownerOUID))
	})
	s.Run("a unit a policy reached", func() {
		s.sharingSvc.EXPECT().IsVisible(mock.Anything, appSharingType, admittedAppID, otherOUID).
			Return(true, nil).Once()
		s.admits(s.serviceForEntity(providers.EntityCategoryApp, nil).
			IsClientAccessibleFromOUByEntityID(context.Background(), admittedAppID, otherOUID))
	})
	s.Run("a unit no policy reached", func() {
		s.sharingSvc.EXPECT().IsVisible(mock.Anything, appSharingType, admittedAppID, otherOUID).
			Return(false, nil).Once()
		s.refuses(s.serviceForEntity(providers.EntityCategoryApp, nil).
			IsClientAccessibleFromOUByEntityID(context.Background(), admittedAppID, otherOUID))
	})
	s.Run("an unshareable kind", func() {
		s.refuses(s.serviceForEntity(providers.EntityCategoryAgent, nil).
			IsClientAccessibleFromOUByEntityID(context.Background(), admittedAppID, otherOUID))
	})
}

// An entity that does not exist is accessible from no unit; one that cannot be read is a failure.
func (s *AccessingOUTestSuite) TestAccessByEntityIDOfAMissingOrUnreadableEntity() {
	s.refuses(s.serviceForEntity(providers.EntityCategoryApp, &entityprovider.EntityProviderError{
		Code: entityprovider.ErrorCodeEntityNotFound,
	}).IsClientAccessibleFromOUByEntityID(context.Background(), admittedAppID, otherOUID))

	accessible, svcErr := s.serviceForEntity(providers.EntityCategoryApp, &entityprovider.EntityProviderError{
		Code: entityprovider.ErrorCodeSystemError,
	}).IsClientAccessibleFromOUByEntityID(context.Background(), admittedAppID, otherOUID)
	s.False(accessible)
	s.Equal(&tidcommon.InternalServerError, svcErr)
	s.sharingSvc.AssertNotCalled(s.T(), "IsVisible", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// A client is shared exactly when its resource type holds a policy for it.
func (s *AccessingOUTestSuite) TestClientIsSharedWhenAPolicyExists() {
	s.Run("a policy exists", func() {
		s.sharingSvc.EXPECT().ListPolicies(mock.Anything, appSharingType, admittedAppID).
			Return([]sharing.Policy{{ID: "policy-1"}}, nil).Once()
		shared, svcErr := s.serviceForEntity(providers.EntityCategoryApp, nil).
			IsClientShared(context.Background(), admittedAppID)
		s.Require().Nil(svcErr)
		s.True(shared)
	})
	s.Run("no policy exists", func() {
		s.sharingSvc.EXPECT().ListPolicies(mock.Anything, appSharingType, admittedAppID).
			Return([]sharing.Policy{}, nil).Once()
		shared, svcErr := s.serviceForEntity(providers.EntityCategoryApp, nil).
			IsClientShared(context.Background(), admittedAppID)
		s.Require().Nil(svcErr)
		s.False(shared)
	})
}

// A client that cannot hold a policy is not shared, and nothing is asked of the sharing framework.
func (s *AccessingOUTestSuite) TestClientThatCannotHoldAPolicyIsNotShared() {
	cases := map[string]*inboundClientService{
		"an unshareable kind": s.serviceForEntity(providers.EntityCategoryAgent, nil),
		"an entity that does not exist": s.serviceForEntity(providers.EntityCategoryApp,
			&entityprovider.EntityProviderError{Code: entityprovider.ErrorCodeEntityNotFound}),
		"no sharing framework": {logger: log.GetLogger()},
	}
	for name, svc := range cases {
		s.Run(name, func() {
			shared, svcErr := svc.IsClientShared(context.Background(), admittedAppID)
			s.Require().Nil(svcErr)
			s.False(shared)
		})
	}
	s.sharingSvc.AssertNotCalled(s.T(), "ListPolicies", mock.Anything, mock.Anything, mock.Anything)
}

// A failed lookup is a failure, not an answer that the client is unshared.
func (s *AccessingOUTestSuite) TestSharedLookupFailureIsNotAnAnswer() {
	s.sharingSvc.EXPECT().ListPolicies(mock.Anything, appSharingType, admittedAppID).
		Return(nil, &tidcommon.InternalServerError).Once()

	shared, svcErr := s.serviceForEntity(providers.EntityCategoryApp, nil).
		IsClientShared(context.Background(), admittedAppID)

	s.False(shared)
	s.Equal(&tidcommon.InternalServerError, svcErr)
}

// deletionFlows records the system flows run around a client's deletion and the deletion between them,
// failing the run of the handle named failing, and the deletion with deleteErr.
func (suite *InboundClientServiceTestSuite) deletionFlows(failing string, deleteErr error) (
	InboundClientServiceInterface,
	*inboundClientStoreInterfaceMock, *[]string, *[]*flowcommon.SystemFlowContext) {
	order := []string{}
	runs := []*flowcommon.SystemFlowContext{}
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(false)
	store.EXPECT().DeleteInboundClient(mock.Anything, "p1").
		Run(func(context.Context, string) { order = append(order, "deleted") }).Return(deleteErr).Maybe()
	flows := newSystemFlowProviderMock(suite.T())
	flows.EXPECT().ExecuteSystemFlow(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, sysCtx *flowcommon.SystemFlowContext) (*flowcommon.SystemFlowResult,
			*tidcommon.ServiceError) {
			runs = append(runs, sysCtx)
			order = append(order, sysCtx.Handle)
			if sysCtx.Handle == failing {
				return nil, &tidcommon.InternalServerError
			}
			return &flowcommon.SystemFlowResult{RuntimeData: map[string]string{"plan": sysCtx.Handle}}, nil
		})
	svc := newServiceForTest(store)
	suite.Require().NoError(SetSystemFlowProvider(svc, flows))
	return svc, store, &order, &runs
}

// Deleting a client revokes what it issued before it goes, and moves the cutoff past the deletion with what
// the first flow shared.
func (suite *InboundClientServiceTestSuite) TestDeleteInboundClient_RevokesAroundTheDeletion() {
	svc, _, order, runs := suite.deletionFlows("", nil)

	suite.Require().NoError(svc.DeleteInboundClient(context.Background(), "p1"))

	inputs := map[string]string{systemFlowInputEntity: "p1"}
	assert.Equal(suite.T(), []*flowcommon.SystemFlowContext{
		{Handle: systemFlowInboundClientDeletePre, Inputs: inputs},
		{Handle: systemFlowRevocationPost, Inputs: inputs,
			RuntimeData: map[string]string{"plan": systemFlowInboundClientDeletePre}},
	}, *runs)
	assert.Equal(suite.T(), []string{systemFlowInboundClientDeletePre, "deleted",
		systemFlowRevocationPost}, *order)
}

// A revocation that fails before the deletion deletes nothing.
func (suite *InboundClientServiceTestSuite) TestDeleteInboundClient_RevocationFailureDeletesNothing() {
	svc, store, order, _ := suite.deletionFlows(systemFlowInboundClientDeletePre, nil)

	assert.ErrorIs(suite.T(), svc.DeleteInboundClient(context.Background(), "p1"), errRevocationFailed)
	assert.Equal(suite.T(), []string{systemFlowInboundClientDeletePre}, *order)
	store.AssertNotCalled(suite.T(), "DeleteInboundClient", mock.Anything, mock.Anything)
}

// A revocation that fails after the deletion is logged, and the deletion reported as done, since the client
// is gone and deleting again could not revoke anything more.
func (suite *InboundClientServiceTestSuite) TestDeleteInboundClient_FailedPostFlowStillDeletes() {
	svc, _, order, _ := suite.deletionFlows(systemFlowRevocationPost, nil)

	assert.NoError(suite.T(), svc.DeleteInboundClient(context.Background(), "p1"))
	assert.Equal(suite.T(), []string{systemFlowInboundClientDeletePre, "deleted",
		systemFlowRevocationPost}, *order)
}

// A deletion that fails after the pre flow is returned, and the post flow does not run.
func (suite *InboundClientServiceTestSuite) TestDeleteInboundClient_FailedDeletionRunsOnlyThePreFlow() {
	storeErr := errors.New("store down")
	svc, _, order, _ := suite.deletionFlows("", storeErr)

	assert.ErrorIs(suite.T(), svc.DeleteInboundClient(context.Background(), "p1"), storeErr)
	assert.Equal(suite.T(), []string{systemFlowInboundClientDeletePre, "deleted"}, *order)
}

// A declarative client is refused before anything is revoked.
func (suite *InboundClientServiceTestSuite) TestDeleteInboundClient_DeclarativeRunsNoFlow() {
	store := newInboundClientStoreInterfaceMock(suite.T())
	store.EXPECT().IsDeclarative(mock.Anything, "p1").Return(true)
	svc := newServiceForTest(store)
	suite.Require().NoError(SetSystemFlowProvider(svc, newSystemFlowProviderMock(suite.T())))

	assert.ErrorIs(suite.T(), svc.DeleteInboundClient(context.Background(), "p1"), ErrCannotModifyDeclarative)
}

// The server injects the flow engine once it exists; a service that cannot take it is reported.
func (suite *InboundClientServiceTestSuite) TestSetSystemFlowProvider() {
	service := &inboundClientService{}
	provider := newSystemFlowProviderMock(suite.T())

	suite.NoError(SetSystemFlowProvider(service, provider))
	suite.Same(provider, service.systemFlows)
	suite.Error(SetSystemFlowProvider(NewInboundClientServiceInterfaceMock(suite.T()), provider))
	suite.Error(SetSystemFlowProvider(nil, provider))
}

func (suite *InboundClientServiceTestSuite) TestResolveInboundAuthProfileHandles_ResolvesCIBAFlowHandle() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().GetFlowByHandle(mock.Anything, "ciba-handle", providers.FlowTypeCIBA).
		Return(&providers.CompleteFlowDefinition{ID: "ciba-id"}, nil).Once()
	svc := &inboundClientService{flowMgt: flowMgt}
	profile := &providers.InboundAuthProfile{CIBAFlowHandle: "ciba-handle"}
	assert.NoError(suite.T(), svc.ResolveInboundAuthProfileHandles(context.Background(), profile))
	assert.Equal(suite.T(), "ciba-id", profile.CIBAFlowID)
}

func (suite *InboundClientServiceTestSuite) TestResolveInboundAuthProfileHandles_CIBAFlowHandleNotFound() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().GetFlowByHandle(mock.Anything, "bad-handle", providers.FlowTypeCIBA).
		Return(nil, &tidcommon.ServiceError{Code: "NOT_FOUND"}).Once()
	svc := &inboundClientService{flowMgt: flowMgt}
	profile := &providers.InboundAuthProfile{CIBAFlowHandle: "bad-handle"}
	assert.ErrorIs(suite.T(), svc.ResolveInboundAuthProfileHandles(context.Background(), profile), ErrFKInvalidCIBAFlow)
}

func (suite *InboundClientServiceTestSuite) TestValidateFKs_CIBAFlowErrorPropagated() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().IsValidFlow(mock.Anything, "bad", providers.FlowTypeCIBA).Return(false, nil)
	svc := &inboundClientService{flowMgt: flowMgt}
	c := &inboundmodel.InboundClient{CIBAFlowID: "bad"}
	assert.ErrorIs(suite.T(), svc.validateFKs(context.Background(), c), ErrFKInvalidCIBAFlow)
}

func (suite *InboundClientServiceTestSuite) TestValidateFKs_CIBAFlowServerError() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().IsValidFlow(mock.Anything, "ciba", providers.FlowTypeCIBA).
		Return(false, &tidcommon.InternalServerError)
	svc := &inboundClientService{flowMgt: flowMgt}
	c := &inboundmodel.InboundClient{CIBAFlowID: "ciba"}
	assert.ErrorIs(suite.T(), svc.validateFKs(context.Background(), c), ErrFKFlowServerError)
}

func (suite *InboundClientServiceTestSuite) TestReconcileReferencedFlows_CIBAFlowMustCallAnAuthenticationFlow() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "ciba").Return(nil, nil)
	svc := &inboundClientService{flowMgt: flowMgt}
	c := &inboundmodel.InboundClient{CIBAFlowID: "ciba"}
	assert.ErrorIs(suite.T(), svc.reconcileReferencedFlows(context.Background(), c), ErrFKInvalidCIBAFlow)
}

func (suite *InboundClientServiceTestSuite) TestReconcileReferencedFlows_CIBAFlowCallingTheConfiguredAuthFlow() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "auth").Return(nil, nil)
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "ciba").Return(
		[]flowmgt.CallTarget{{FlowID: "auth", FlowType: providers.FlowTypeAuthentication}}, nil)
	svc := &inboundClientService{flowMgt: flowMgt}
	c := &inboundmodel.InboundClient{AuthFlowID: "auth", CIBAFlowID: "ciba"}
	assert.NoError(suite.T(), svc.reconcileReferencedFlows(context.Background(), c))
}

func (suite *InboundClientServiceTestSuite) TestReconcileReferencedFlows_CIBAFlowCallingAnotherAuthFlowIsRefused() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "auth").Return(nil, nil)
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "ciba").Return(
		[]flowmgt.CallTarget{{FlowID: "other-auth", FlowType: providers.FlowTypeAuthentication}}, nil)
	svc := &inboundClientService{flowMgt: flowMgt}
	c := &inboundmodel.InboundClient{AuthFlowID: "auth", CIBAFlowID: "ciba"}
	var mismatch *FlowMismatchError
	assert.ErrorAs(suite.T(), svc.reconcileReferencedFlows(context.Background(), c), &mismatch)
}

func (suite *InboundClientServiceTestSuite) TestReconcileReferencedFlows_UnresolvableCIBAFlowIsInvalid() {
	flowMgt := flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	flowMgt.EXPECT().GetReachableCallTargets(mock.Anything, "ciba").Return(
		nil, &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "NOT_FOUND"})
	svc := &inboundClientService{flowMgt: flowMgt}
	c := &inboundmodel.InboundClient{CIBAFlowID: "ciba"}
	assert.ErrorIs(suite.T(), svc.reconcileReferencedFlows(context.Background(), c), ErrFKInvalidCIBAFlow)
}
