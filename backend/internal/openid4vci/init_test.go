// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vci

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/config"
)

type InitTestSuite struct {
	suite.Suite
}

func TestInitTestSuite(t *testing.T) {
	suite.Run(t, new(InitTestSuite))
}

func (s *InitTestSuite) TestRegisterRoutes() {
	svc := NewOpenID4VCIServiceInterfaceMock(s.T())
	svc.EXPECT().GetMetadata(mock.Anything).Return(map[string]interface{}{"credential_issuer": "https://i"}).Maybe()
	svc.EXPECT().GenerateNonce(mock.Anything).Return("nonce", nil).Maybe()

	mux := http.NewServeMux()
	registerRoutes(mux, newOpenID4VCIHandler(svc, nil, "https://i/credential", time.Minute))

	cases := []struct {
		method string
		path   string
		status int
	}{
		{http.MethodGet, metadataPath, http.StatusOK},
		{http.MethodPost, noncePath, http.StatusOK},
		{http.MethodOptions, metadataPath, http.StatusNoContent},
		{http.MethodOptions, credentialOfferPath + "/abc", http.StatusNoContent},
	}
	for _, c := range cases {
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, httptest.NewRequest(c.method, c.path, nil))
		s.Equal(c.status, rr.Code, "%s %s", c.method, c.path)
	}
}

// Initialize disables the issuer engine (nil service) when no signing key is configured.
func (s *InitTestSuite) TestInitializeDisabledWithoutSigningKey() {
	config.ResetServerRuntime()
	s.Require().NoError(config.InitializeServerRuntime("", &config.Config{}))
	defer config.ResetServerRuntime()

	svc, err := Initialize(http.NewServeMux(), nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	s.Require().NoError(err)
	s.Nil(svc)
}

func (s *InitTestSuite) TestHasCountry() {
	s.True(hasCountry(&x509.Certificate{Subject: pkix.Name{Country: []string{"SE"}, CommonName: "Issuer"}}))
	s.False(hasCountry(&x509.Certificate{Subject: pkix.Name{CommonName: "Issuer", Organization: []string{"Org"}}}))
	s.NotPanics(func() {
		warnIfNoCountry(&x509.Certificate{Subject: pkix.Name{CommonName: "Issuer"}})
		warnIfNoCountry(&x509.Certificate{Subject: pkix.Name{Country: []string{"SE"}}})
	})
}

func (s *InitTestSuite) TestCheckIssuerCertificate() {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	s.Require().NoError(err)
	der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Issuer"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		DNSNames: []string{"issuer.example"},
	}, &x509.Certificate{Subject: pkix.Name{CommonName: "Issuer"}}, &key.PublicKey, key)
	s.Require().NoError(err)

	s.NoError(checkIssuerCertificate(der, "https://issuer.example", true), "the certificate names the issuer")
	s.NoError(checkIssuerCertificate(der, "https://other.example", false), "a lenient server only warns")
	s.ErrorContains(checkIssuerCertificate(der, "https://other.example", true), "does not name the credential issuer")
	s.NoError(checkIssuerCertificate([]byte{1, 2, 3}, "https://other.example", true),
		"an unparsable certificate is reported elsewhere")
}

func (s *InitTestSuite) TestOfferScheme() {
	for in, want := range map[string]string{
		"": "openid-credential-offer://", "openid-credential-offer": "openid-credential-offer://",
		"haip-vci": "haip-vci://",
	} {
		got, err := offerSchemeFrom(in)
		s.Require().NoError(err)
		s.Equal(want, got)
	}
	_, err := offerSchemeFrom("haip-vp")
	s.ErrorIs(err, ErrPolicy)

	svc := &openid4vciService{}
	s.True(strings.HasPrefix(svc.offerLink("https://i/offer/1"), "openid-credential-offer://?credential_offer_uri="))
	svc.cfg.OfferScheme = "haip-vci://"
	link := svc.offerLink("https://i/offer/1")
	s.True(strings.HasPrefix(link, "haip-vci://?credential_offer_uri="), link)
	s.Contains(link, "https%3A%2F%2Fi%2Foffer%2F1")
}
