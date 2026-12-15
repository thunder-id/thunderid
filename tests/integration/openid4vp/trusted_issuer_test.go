// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vp

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const trustedIssuerVCT = "https://credentials.thunderid.local/TrustedIssuerTestCredential"

// untrustedIssuerReason is the reason a verification fails with when none of the definition's issuers matches the
// credential.
const untrustedIssuerReason = "no trusted issuer matches the credential"

var trustedIssuerTestOU = testutils.OrganizationUnit{
	Handle:      "openid4vp-trusted-issuer-ou",
	Name:        "OpenID4VP Trusted Issuer OU",
	Description: "Organization unit for OpenID4VP trusted issuer testing",
	Parent:      nil,
}

// OpenID4VPTrustedIssuerTestSuite verifies issuer trust end to end: a presentation definition accepts a
// credential only when the issuer's x5c chain verifies against a certificate of a credential issuer connection
// the definition trusts, and the credential's iss is the connection's issuer.
type OpenID4VPTrustedIssuerTestSuite struct {
	suite.Suite
	ouID          string
	definitionIDs []string
	issuerIDs     []string
}

func TestOpenID4VPTrustedIssuerTestSuite(t *testing.T) {
	suite.Run(t, new(OpenID4VPTrustedIssuerTestSuite))
}

func (ts *OpenID4VPTrustedIssuerTestSuite) SetupSuite() {
	ouID, err := testutils.CreateOrganizationUnit(trustedIssuerTestOU)
	ts.Require().NoError(err, "create test OU")
	ts.ouID = ouID
}

func (ts *OpenID4VPTrustedIssuerTestSuite) TearDownSuite() {
	for _, id := range ts.definitionIDs {
		if err := testutils.DeletePresentationDefinition(id); err != nil {
			ts.T().Logf("Failed to delete presentation definition %s: %v", id, err)
		}
	}
	for _, id := range ts.issuerIDs {
		if err := testutils.DeleteVCIssuerConnection(id); err != nil {
			ts.T().Logf("Failed to delete credential issuer connection %s: %v", id, err)
		}
	}
	if ts.ouID != "" {
		if err := testutils.DeleteOrganizationUnit(ts.ouID); err != nil {
			ts.T().Logf("Failed to delete test organization unit: %v", err)
		}
	}
}

// issuer creates a connection for the request and returns its ID.
func (ts *OpenID4VPTrustedIssuerTestSuite) issuer(conn testutils.VCIssuerConnection) string {
	id, err := testutils.CreateVCIssuerConnection(conn)
	ts.Require().NoError(err, "create credential issuer connection")
	ts.issuerIDs = append(ts.issuerIDs, id)
	return id
}

// definition returns a definition body that requests the test credential and trusts the issuers.
func (ts *OpenID4VPTrustedIssuerTestSuite) definition(
	handle string, issuerIDs ...string,
) testutils.PresentationDefinition {
	return testutils.PresentationDefinition{
		Handle:          handle,
		OUID:            ts.ouID,
		Name:            "Trusted Issuer Test Presentation",
		VCT:             trustedIssuerVCT,
		Format:          "dc+sd-jwt",
		RequestedClaims: []string{"given_name", "family_name"},
		MandatoryClaims: []string{"given_name"},
		TrustedIssuers:  issuerIDs,
	}
}

// createDefinition creates a definition and registers it for cleanup.
func (ts *OpenID4VPTrustedIssuerTestSuite) createDefinition(def testutils.PresentationDefinition) string {
	id, err := testutils.CreatePresentationDefinition(def)
	ts.Require().NoError(err, "create presentation definition")
	ts.definitionIDs = append(ts.definitionIDs, id)
	return id
}

// otherCertificate mints a certificate unrelated to any wallet issuer.
func (ts *OpenID4VPTrustedIssuerTestSuite) otherCertificate() string {
	certificate, err := testutils.NewSelfSignedCertificatePEM("Unrelated Issuer CA", time.Now().Add(24*time.Hour))
	ts.Require().NoError(err)
	return certificate
}

// present runs a verification for handle with a presentation from wallet.
func (ts *OpenID4VPTrustedIssuerTestSuite) present(
	handle string, wallet *testutils.VPWallet,
) (*testutils.VPRequestObject, int, *testutils.VPStatusResponse) {
	result, err := testutils.RunVPVerification(handle, wallet,
		map[string]any{"given_name": "Ada", "family_name": "Lovelace"})
	ts.Require().NoError(err)
	return result.Request, result.SubmitStatusCode, result.Status
}

// trustedAuthoritiesOf returns the DCQL trusted_authorities of the request object's credential query.
func trustedAuthoritiesOf(req *testutils.VPRequestObject) ([]any, bool) {
	dcql, _ := req.Raw["dcql_query"].(map[string]any)
	credentials, _ := dcql["credentials"].([]any)
	if len(credentials) == 0 {
		return nil, false
	}
	credential, _ := credentials[0].(map[string]any)
	authorities, ok := credential["trusted_authorities"].([]any)
	return authorities, ok
}

func (ts *OpenID4VPTrustedIssuerTestSuite) TestTrustedIssuerCertificateVerifies() {
	wallet, err := testutils.NewVPWallet()
	ts.Require().NoError(err)
	ts.createDefinition(ts.definition("trusted_issuer_pinned",
		ts.issuer(wallet.Connection("trusted-issuer-pinned", ts.ouID, "given_name"))))

	req, submitStatus, status := ts.present("trusted_issuer_pinned", wallet)

	ts.Equal(http.StatusOK, submitStatus)
	ts.Require().Equalf("COMPLETED", status.Status, "final status; error=%q", status.Error)
	ts.NotEmpty(status.ResultToken, "result_token missing")

	// The wallet is told which issuer key the definition trusts.
	keyID, err := wallet.IssuerKeyID()
	ts.Require().NoError(err)
	authorities, ok := trustedAuthoritiesOf(req)
	ts.Require().True(ok, "trusted_authorities missing from the DCQL query")
	ts.Equal([]any{map[string]any{"type": "aki", "values": []any{keyID}}}, authorities)
}

func (ts *OpenID4VPTrustedIssuerTestSuite) TestIssuerIsScopedToDefinition() {
	wallet, err := testutils.NewVPWallet()
	ts.Require().NoError(err)
	ts.createDefinition(ts.definition("trusted_issuer_scope_a",
		ts.issuer(wallet.Connection("trusted-issuer-scope-a", ts.ouID, "given_name"))))
	otherConnection := wallet.Connection("trusted-issuer-scope-b", ts.ouID, "given_name")
	otherConnection.TrustedCertificates = []testutils.TrustedCertificate{{Name: "other", Certificate: ts.otherCertificate()}}
	ts.createDefinition(ts.definition("trusted_issuer_scope_b", ts.issuer(otherConnection)))

	_, submitStatus, status := ts.present("trusted_issuer_scope_a", wallet)
	ts.Equal(http.StatusOK, submitStatus)
	ts.Equalf("COMPLETED", status.Status, "definition A trusts the wallet issuer; error=%q", status.Error)

	_, submitStatus, status = ts.present("trusted_issuer_scope_b", wallet)
	ts.Equal(http.StatusBadRequest, submitStatus)
	ts.Equal("FAILED", status.Status, "definition B must not trust a certificate its issuer does not hold")
	ts.Contains(status.Error, untrustedIssuerReason)
}

// A definition that trusts two issuers accepts a credential from either.
func (ts *OpenID4VPTrustedIssuerTestSuite) TestDefinitionTrustsEachOfItsIssuers() {
	first, err := testutils.NewVPWalletForIssuer("https://first-issuer.thunderid.local")
	ts.Require().NoError(err)
	second, err := testutils.NewVPWalletForIssuer("https://second-issuer.thunderid.local")
	ts.Require().NoError(err)
	ts.createDefinition(ts.definition("trusted_issuer_two",
		ts.issuer(first.Connection("trusted-issuer-first", ts.ouID, "given_name")),
		ts.issuer(second.Connection("trusted-issuer-second", ts.ouID, "given_name"))))

	for _, wallet := range []*testutils.VPWallet{first, second} {
		_, submitStatus, status := ts.present("trusted_issuer_two", wallet)
		ts.Equal(http.StatusOK, submitStatus, wallet.Issuer())
		ts.Equalf("COMPLETED", status.Status, "%s; error=%q", wallet.Issuer(), status.Error)
	}
}

// A credential whose certificate is trusted but whose iss is not the connection's issuer is refused.
func (ts *OpenID4VPTrustedIssuerTestSuite) TestIssuerClaimMustMatchTheConnection() {
	wallet, err := testutils.NewVPWallet()
	ts.Require().NoError(err)
	conn := wallet.Connection("trusted-issuer-other-name", ts.ouID, "given_name")
	conn.CredentialIssuer = "https://not-the-wallet.thunderid.local"
	ts.createDefinition(ts.definition("trusted_issuer_iss", ts.issuer(conn)))

	_, submitStatus, status := ts.present("trusted_issuer_iss", wallet)
	ts.Equal(http.StatusBadRequest, submitStatus)
	ts.Equal("FAILED", status.Status)
	ts.Contains(status.Error, untrustedIssuerReason)
}

// A credential without iss is matched by its signing certificate, which names the connection's issuer.
func (ts *OpenID4VPTrustedIssuerTestSuite) TestCredentialWithoutIssMatchesByCertificate() {
	wallet, err := testutils.NewVPWalletForIssuer("https://no-iss-issuer.thunderid.local")
	ts.Require().NoError(err)
	wallet.OmitIssuer()
	ts.createDefinition(ts.definition("trusted_issuer_no_iss",
		ts.issuer(wallet.Connection("trusted-issuer-no-iss", ts.ouID, "given_name"))))

	_, submitStatus, status := ts.present("trusted_issuer_no_iss", wallet)
	ts.Equal(http.StatusOK, submitStatus)
	ts.Equalf("COMPLETED", status.Status, "error=%q", status.Error)
}

// The connection's certificates, not the definition, drive trust: replacing a certificate on the connection stops
// trusting the wallet, and naming a certificate without its PEM keeps it.
func (ts *OpenID4VPTrustedIssuerTestSuite) TestUpdateDrivesIssuerTrust() {
	wallet, err := testutils.NewVPWallet()
	ts.Require().NoError(err)
	conn := wallet.Connection("trusted-issuer-updated", ts.ouID, "given_name")
	issuerID := ts.issuer(conn)
	ts.createDefinition(ts.definition("trusted_issuer_updated", issuerID))

	conn.TrustedCertificates = []testutils.TrustedCertificate{{Name: "wallet-issuer"}}
	conn.Description = "Renamed"
	ts.Require().NoError(testutils.UpdateVCIssuerConnection(issuerID, conn))

	_, submitStatus, status := ts.present("trusted_issuer_updated", wallet)
	ts.Equal(http.StatusOK, submitStatus)
	ts.Equalf("COMPLETED", status.Status, "kept certificate must still verify; error=%q", status.Error)

	conn.TrustedCertificates = []testutils.TrustedCertificate{{Name: "other-issuer", Certificate: ts.otherCertificate()}}
	ts.Require().NoError(testutils.UpdateVCIssuerConnection(issuerID, conn))

	_, submitStatus, status = ts.present("trusted_issuer_updated", wallet)
	ts.Equal(http.StatusBadRequest, submitStatus)
	ts.Equal("FAILED", status.Status)
	ts.Contains(status.Error, untrustedIssuerReason)
}
