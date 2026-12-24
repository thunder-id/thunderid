// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vp

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	sdjwtDefinitionHandle        = "sdjwt_verification_presentation"
	sdjwtTrustedDefinitionHandle = "sdjwt_verification_trusted_presentation"
	sdjwtVCT                     = "https://credentials.thunderid.local/SDJWTVerificationCredential"

	// verificationFailedCode is the error code the response endpoint returns for a rejected presentation.
	verificationFailedCode = "EUDI-1003"
	// keyThumbprintURNPrefix prefixes the subject of a credential with no sub claim.
	keyThumbprintURNPrefix = "urn:ietf:params:oauth:jwk-thumbprint:sha-256:"
)

var sdjwtTestOU = testutils.OrganizationUnit{
	Handle:      "openid4vp-sdjwt-test-ou",
	Name:        "OpenID4VP SD-JWT Verification Test OU",
	Description: "Organization unit for OpenID4VP SD-JWT verification testing",
}

// SDJWTVerificationTestSuite checks how the verifier treats valid and invalid SD-JWT VC presentations
// posted to the response endpoint.
type SDJWTVerificationTestSuite struct {
	suite.Suite
	ouID          string
	definitionIDs []string
}

func TestSDJWTVerificationTestSuite(t *testing.T) {
	suite.Run(t, new(SDJWTVerificationTestSuite))
}

func (ts *SDJWTVerificationTestSuite) SetupSuite() {
	ouID, err := testutils.CreateOrganizationUnit(sdjwtTestOU)
	ts.Require().NoError(err, "create test OU")
	ts.ouID = ouID

	enforceTrustedIssuer := false
	ts.createDefinition(testutils.PresentationDefinition{
		Handle:               sdjwtDefinitionHandle,
		OUID:                 ts.ouID,
		Name:                 "SD-JWT Verification Presentation",
		VCT:                  sdjwtVCT,
		Format:               "dc+sd-jwt",
		RequestedClaims:      []string{"given_name", "family_name", "nationality", "age_over_18"},
		MandatoryClaims:      []string{"given_name"},
		ClaimValues:          map[string][]string{"nationality": {"DE", "FR"}, "age_over_18": {"true"}},
		EnforceTrustedIssuer: &enforceTrustedIssuer,
	})

	enforceTrustedIssuer = true
	ts.createDefinition(testutils.PresentationDefinition{
		Handle:               sdjwtTrustedDefinitionHandle,
		OUID:                 ts.ouID,
		Name:                 "SD-JWT Verification Trusted Issuer Presentation",
		VCT:                  sdjwtVCT,
		Format:               "dc+sd-jwt",
		RequestedClaims:      []string{"given_name"},
		MandatoryClaims:      []string{"given_name"},
		EnforceTrustedIssuer: &enforceTrustedIssuer,
	})
}

func (ts *SDJWTVerificationTestSuite) TearDownSuite() {
	for _, id := range ts.definitionIDs {
		_ = testutils.DeletePresentationDefinition(id)
	}
	if ts.ouID != "" {
		_ = testutils.DeleteOrganizationUnit(ts.ouID)
	}
}

func (ts *SDJWTVerificationTestSuite) createDefinition(def testutils.PresentationDefinition) {
	id, err := testutils.CreatePresentationDefinition(def)
	ts.Require().NoErrorf(err, "create presentation definition %s", def.Handle)
	ts.definitionIDs = append(ts.definitionIDs, id)
}

// startSession initiates a session for definition and fetches its request object as the wallet does.
func (ts *SDJWTVerificationTestSuite) startSession(definition string) (string, *testutils.VPRequestObject) {
	res, init, err := testutils.InitiateVP(definition)
	ts.Require().NoError(err)
	ts.Require().Equalf(http.StatusOK, res.StatusCode, "initiate: %s", string(res.Body))

	res, jar, _, err := testutils.FetchVPRequestObject(init.TxnID)
	ts.Require().NoError(err)
	ts.Require().Equalf(http.StatusOK, res.StatusCode, "request object: %s", string(res.Body))
	req, err := testutils.ParseVPRequestObject(jar)
	ts.Require().NoError(err)
	return init.TxnID, req
}

// submit encrypts responseObj for the session and posts it to the response endpoint.
func (ts *SDJWTVerificationTestSuite) submit(
	txnID string, wallet *testutils.VPWallet, req *testutils.VPRequestObject, responseObj map[string]any,
) *testutils.VCHTTPResult {
	response, err := wallet.EncryptResponseObject(req, responseObj)
	ts.Require().NoError(err)
	res, err := testutils.SubmitVPResponse(txnID, response)
	ts.Require().NoError(err)
	return res
}

// present runs a session for definition with a presentation of claims built with opts.
func (ts *SDJWTVerificationTestSuite) present(
	definition string, claims map[string]any, opts testutils.VPPresentationOptions,
) (string, *testutils.VCHTTPResult) {
	txnID, req := ts.startSession(definition)
	wallet, err := testutils.NewVPWallet()
	ts.Require().NoError(err)
	presentation, err := wallet.BuildPresentationWithOptions(req, claims, opts)
	ts.Require().NoError(err)
	return txnID, ts.submit(txnID, wallet, req, vpTokenResponse(req, presentation))
}

// vpTokenResponse is the authorization response carrying presentation for the request's credential query.
func vpTokenResponse(req *testutils.VPRequestObject, presentation any) map[string]any {
	return map[string]any{
		"state":    req.State,
		"vp_token": map[string]any{req.CredentialID: []any{presentation}},
	}
}

// assertAccepted checks the response was accepted and returns the verified result token claims.
func (ts *SDJWTVerificationTestSuite) assertAccepted(txnID string, res *testutils.VCHTTPResult) map[string]any {
	ts.Require().Equalf(http.StatusOK, res.StatusCode, "submit response: %s", string(res.Body))
	status, err := testutils.PollVPStatusUntilTerminal(txnID, 10, 200*time.Millisecond)
	ts.Require().NoError(err)
	ts.Require().Equalf("COMPLETED", status.Status, "final status; error=%q", status.Error)
	claims, err := testutils.DecodeJWTPayloadMap(status.ResultToken)
	ts.Require().NoError(err)
	return claims
}

// assertRejected checks the response was rejected as a failed verification and that the session
// failed with a reason containing reason.
func (ts *SDJWTVerificationTestSuite) assertRejected(txnID string, res *testutils.VCHTTPResult, reason string) {
	ts.Require().Equalf(http.StatusBadRequest, res.StatusCode, "submit response: %s", string(res.Body))
	var body map[string]any
	ts.Require().NoError(json.Unmarshal(res.Body, &body), "error body: %s", string(res.Body))
	ts.Equal(verificationFailedCode, body["code"])

	status, err := testutils.PollVPStatusUntilTerminal(txnID, 10, 200*time.Millisecond)
	ts.Require().NoError(err)
	ts.Require().Equal("FAILED", status.Status)
	ts.Containsf(status.Error, reason, "failure reason %q", status.Error)
}

// verifiedClaims returns the verified_claims of result token claims.
func (ts *SDJWTVerificationTestSuite) verifiedClaims(claims map[string]any) map[string]any {
	verified, ok := claims["verified_claims"].(map[string]any)
	ts.Require().Truef(ok, "verified_claims missing from result token: %v", claims)
	return verified
}

// Positive cases.

// TestAccept_AllRequestedClaims accepts a presentation disclosing every requested claim.
func (ts *SDJWTVerificationTestSuite) TestAccept_AllRequestedClaims() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{
		"given_name": "Ada", "family_name": "Lovelace", "nationality": "DE",
	}, testutils.VPPresentationOptions{})

	claims := ts.assertAccepted(txnID, res)
	ts.Equal(sdjwtDefinitionHandle, claims["definition_id"])
	verified := ts.verifiedClaims(claims)
	ts.Equal("Ada", verified["given_name"])
	ts.Equal("Lovelace", verified["family_name"])
	ts.Equal("DE", verified["nationality"])
}

// TestAccept_MandatoryClaimOnly accepts a presentation that leaves out the optional claims.
func (ts *SDJWTVerificationTestSuite) TestAccept_MandatoryClaimOnly() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada"},
		testutils.VPPresentationOptions{})

	verified := ts.verifiedClaims(ts.assertAccepted(txnID, res))
	ts.Equal("Ada", verified["given_name"])
	ts.NotContains(verified, "family_name")
}

// TestAccept_AllowedClaimValue accepts a constrained claim holding another of its allowed values.
func (ts *SDJWTVerificationTestSuite) TestAccept_AllowedClaimValue() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada", "nationality": "FR"},
		testutils.VPPresentationOptions{})

	ts.Equal("FR", ts.verifiedClaims(ts.assertAccepted(txnID, res))["nationality"])
}

// TestAccept_SubjectFromSubClaim uses the credential's sub claim as the subject.
func (ts *SDJWTVerificationTestSuite) TestAccept_SubjectFromSubClaim() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada"},
		testutils.VPPresentationOptions{IssuerPayload: map[string]any{"sub": "holder-sub-001"}})

	claims := ts.assertAccepted(txnID, res)
	ts.Equal("holder-sub-001", claims["subject"])
	ts.Equal("holder-sub-001", claims["sub"])
}

// TestAccept_SubjectFromKeyBinding uses the holder key thumbprint as the subject when there is no sub.
func (ts *SDJWTVerificationTestSuite) TestAccept_SubjectFromKeyBinding() {
	txnID, req := ts.startSession(sdjwtDefinitionHandle)
	wallet, err := testutils.NewVPWallet()
	ts.Require().NoError(err)
	presentation, err := wallet.BuildPresentation(req, map[string]any{"given_name": "Ada"})
	ts.Require().NoError(err)

	claims := ts.assertAccepted(txnID, ts.submit(txnID, wallet, req, vpTokenResponse(req, presentation)))
	ts.Equal(keyThumbprintURNPrefix+wallet.HolderKey().JKT, claims["subject"])
}

// TestAccept_IssuerInferredFromCertificate accepts a credential with no iss, whose issuer is the
// DNS SAN of its x5c certificate.
func (ts *SDJWTVerificationTestSuite) TestAccept_IssuerInferredFromCertificate() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada"},
		testutils.VPPresentationOptions{IssuerPayload: map[string]any{"iss": nil}})

	ts.assertAccepted(txnID, res)
}

// Negative cases: key binding.

// TestReject_KeyBindingNonceMismatch rejects a Key Binding JWT over another request's nonce.
func (ts *SDJWTVerificationTestSuite) TestReject_KeyBindingNonceMismatch() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada"},
		testutils.VPPresentationOptions{KeyBindingPayload: map[string]any{"nonce": "another-nonce"}})

	ts.assertRejected(txnID, res, "nonce mismatch")
}

// TestReject_KeyBindingAudienceMismatch rejects a Key Binding JWT for another verifier.
func (ts *SDJWTVerificationTestSuite) TestReject_KeyBindingAudienceMismatch() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada"},
		testutils.VPPresentationOptions{KeyBindingPayload: map[string]any{"aud": "x509_san_dns:other.example"}})

	ts.assertRejected(txnID, res, "audience mismatch")
}

// TestReject_KeyBindingWrongKey rejects a Key Binding JWT not signed by the key bound in cnf.
func (ts *SDJWTVerificationTestSuite) TestReject_KeyBindingWrongKey() {
	otherKey, err := testutils.GenerateDPoPKey("ES256")
	ts.Require().NoError(err)
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada"},
		testutils.VPPresentationOptions{KeyBindingKey: otherKey})

	ts.assertRejected(txnID, res, "key binding signature verification failed")
}

// TestReject_KeyBindingSDHashMismatch rejects a Key Binding JWT over another presentation.
func (ts *SDJWTVerificationTestSuite) TestReject_KeyBindingSDHashMismatch() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada"},
		testutils.VPPresentationOptions{KeyBindingPayload: map[string]any{"sd_hash": "bm90LXRoZS1zZC1oYXNo"}})

	ts.assertRejected(txnID, res, "sd_hash mismatch")
}

// TestReject_KeyBindingIssuedInFuture rejects a Key Binding JWT whose iat is in the future.
func (ts *SDJWTVerificationTestSuite) TestReject_KeyBindingIssuedInFuture() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada"},
		testutils.VPPresentationOptions{KeyBindingPayload: map[string]any{"iat": time.Now().Add(time.Hour).Unix()}})

	ts.assertRejected(txnID, res, "iat is in the future")
}

// TestReject_KeyBindingMissingIat rejects a Key Binding JWT with no iat.
func (ts *SDJWTVerificationTestSuite) TestReject_KeyBindingMissingIat() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada"},
		testutils.VPPresentationOptions{KeyBindingPayload: map[string]any{"iat": nil}})

	ts.assertRejected(txnID, res, "missing iat")
}

// TestReject_KeyBindingWrongType rejects a Key Binding JWT whose typ is not kb+jwt.
func (ts *SDJWTVerificationTestSuite) TestReject_KeyBindingWrongType() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada"},
		testutils.VPPresentationOptions{KeyBindingHeader: map[string]any{"typ": "JWT"}})

	ts.assertRejected(txnID, res, "unexpected typ")
}

// TestReject_KeyBindingMissing rejects a presentation without a Key Binding JWT, which the verifier
// requires by default.
func (ts *SDJWTVerificationTestSuite) TestReject_KeyBindingMissing() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada"},
		testutils.VPPresentationOptions{OmitKeyBinding: true})

	ts.assertRejected(txnID, res, "key binding JWT required but missing")
}

// TestReject_MissingConfirmationKey rejects a key bound presentation whose credential has no cnf.
func (ts *SDJWTVerificationTestSuite) TestReject_MissingConfirmationKey() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada"},
		testutils.VPPresentationOptions{IssuerPayload: map[string]any{"cnf": nil}})

	ts.assertRejected(txnID, res, "missing cnf.jwk confirmation key")
}

// Negative cases: issuer JWT.

// TestReject_ForgedIssuerSignature rejects an issuer JWT not signed by the x5c certificate key.
func (ts *SDJWTVerificationTestSuite) TestReject_ForgedIssuerSignature() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada"},
		testutils.VPPresentationOptions{ForgeIssuerSignature: true})

	ts.assertRejected(txnID, res, "issuer signature verification failed")
}

// TestReject_MissingX5C rejects an issuer JWT without an x5c header.
func (ts *SDJWTVerificationTestSuite) TestReject_MissingX5C() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada"},
		testutils.VPPresentationOptions{IssuerHeader: map[string]any{"x5c": nil}})

	ts.assertRejected(txnID, res, "issuer JWT missing x5c header")
}

// TestReject_MalformedX5C rejects an x5c entry that is not a certificate.
func (ts *SDJWTVerificationTestSuite) TestReject_MalformedX5C() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada"},
		testutils.VPPresentationOptions{IssuerHeader: map[string]any{"x5c": []string{"bm90LWEtY2VydGlmaWNhdGU="}}})

	ts.assertRejected(txnID, res, "invalid credential")
}

// TestReject_WrongCredentialType rejects an issuer JWT whose typ is not dc+sd-jwt.
func (ts *SDJWTVerificationTestSuite) TestReject_WrongCredentialType() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada"},
		testutils.VPPresentationOptions{IssuerHeader: map[string]any{"typ": "vc+sd-jwt"}})

	ts.assertRejected(txnID, res, `unexpected typ "vc+sd-jwt"`)
}

// TestReject_IssuerNotBoundToCertificate rejects an iss that is not a SAN of the x5c certificate.
func (ts *SDJWTVerificationTestSuite) TestReject_IssuerNotBoundToCertificate() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada"},
		testutils.VPPresentationOptions{IssuerPayload: map[string]any{"iss": "dns:other-issuer.example"}})

	ts.assertRejected(txnID, res, "is not bound to the issuer certificate")
}

// TestReject_EmptyIssuer rejects an empty iss.
func (ts *SDJWTVerificationTestSuite) TestReject_EmptyIssuer() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada"},
		testutils.VPPresentationOptions{IssuerPayload: map[string]any{"iss": ""}})

	ts.assertRejected(txnID, res, "iss must be a non-empty string")
}

// TestAccept_WithoutNotBefore accepts a credential that carries exp but no nbf.
func (ts *SDJWTVerificationTestSuite) TestAccept_WithoutNotBefore() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada"},
		testutils.VPPresentationOptions{IssuerPayload: map[string]any{"nbf": nil}})

	ts.assertAccepted(txnID, res)
}

// TestAccept_WithinValidityPeriod accepts a credential whose nbf has passed and whose exp is ahead.
func (ts *SDJWTVerificationTestSuite) TestAccept_WithinValidityPeriod() {
	now := time.Now()
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada"},
		testutils.VPPresentationOptions{IssuerPayload: map[string]any{
			"nbf": now.Add(-time.Hour).Unix(),
			"exp": now.Add(time.Hour).Unix(),
		}})

	ts.assertAccepted(txnID, res)
}

// TestReject_Expired rejects a credential whose exp has passed.
func (ts *SDJWTVerificationTestSuite) TestReject_Expired() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada"},
		testutils.VPPresentationOptions{IssuerPayload: map[string]any{
			"exp": time.Now().Add(-24 * time.Hour).Unix(),
		}})

	ts.assertRejected(txnID, res, "token has expired")
}

// TestReject_WithoutExpiry rejects a credential that carries no exp.
func (ts *SDJWTVerificationTestSuite) TestReject_WithoutExpiry() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada"},
		testutils.VPPresentationOptions{IssuerPayload: map[string]any{"exp": nil}})

	ts.assertRejected(txnID, res, "missing exp")
}

// TestReject_NotYetValid rejects a credential whose nbf is still ahead.
func (ts *SDJWTVerificationTestSuite) TestReject_NotYetValid() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada"},
		testutils.VPPresentationOptions{IssuerPayload: map[string]any{
			"nbf": time.Now().Add(24 * time.Hour).Unix(),
		}})

	ts.assertRejected(txnID, res, "token is not yet valid")
}

// TestReject_ExpNotNumeric rejects a credential whose exp is not a NumericDate.
func (ts *SDJWTVerificationTestSuite) TestReject_ExpNotNumeric() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada"},
		testutils.VPPresentationOptions{IssuerPayload: map[string]any{"exp": "2099-01-01"}})

	ts.assertRejected(txnID, res, "exp is not a number")
}

// TestReject_UntrustedIssuer rejects a self-signed issuer when the definition enforces issuer trust.
func (ts *SDJWTVerificationTestSuite) TestReject_UntrustedIssuer() {
	txnID, res := ts.present(sdjwtTrustedDefinitionHandle, map[string]any{"given_name": "Ada"},
		testutils.VPPresentationOptions{})

	ts.assertRejected(txnID, res, "untrusted credential issuer")
}

// Negative cases: credential type.

// TestReject_MissingVCT rejects a credential with no vct.
func (ts *SDJWTVerificationTestSuite) TestReject_MissingVCT() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada"},
		testutils.VPPresentationOptions{IssuerPayload: map[string]any{"vct": nil}})

	ts.assertRejected(txnID, res, "credential missing vct")
}

// TestReject_UnexpectedVCT rejects a credential type the definition did not request.
func (ts *SDJWTVerificationTestSuite) TestReject_UnexpectedVCT() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada"},
		testutils.VPPresentationOptions{
			IssuerPayload: map[string]any{"vct": "https://credentials.thunderid.local/OtherCredential"},
		})

	ts.assertRejected(txnID, res, "unexpected credential type")
}

// Negative cases: disclosures and claims.

// TestReject_TamperedDisclosure rejects a disclosure changed after the issuer signed its digest.
func (ts *SDJWTVerificationTestSuite) TestReject_TamperedDisclosure() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada"},
		testutils.VPPresentationOptions{TamperDisclosure: true})

	ts.assertRejected(txnID, res, "disclosure does not match any digest")
}

// TestReject_DisclosedReservedClaim rejects a selectively disclosed claim that must stay in the clear.
func (ts *SDJWTVerificationTestSuite) TestReject_DisclosedReservedClaim() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{
		"given_name": "Ada", "nbf": time.Now().Add(-time.Minute).Unix(),
	}, testutils.VPPresentationOptions{})

	ts.assertRejected(txnID, res, "claim nbf must not be selectively disclosed")
}

// TestReject_UnrequestedClaim rejects a disclosure the definition did not request.
func (ts *SDJWTVerificationTestSuite) TestReject_UnrequestedClaim() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada", "birthdate": "1815-12-10"},
		testutils.VPPresentationOptions{})

	ts.assertRejected(txnID, res, "disclosed claim was not requested: birthdate")
}

// TestReject_MissingMandatoryClaim rejects a presentation without the mandatory given_name.
func (ts *SDJWTVerificationTestSuite) TestReject_MissingMandatoryClaim() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"family_name": "Lovelace"},
		testutils.VPPresentationOptions{})

	ts.assertRejected(txnID, res, "requested claims missing: given_name")
}

// TestReject_ClaimValueNotAllowed rejects a constrained claim holding a value outside its allowed set.
func (ts *SDJWTVerificationTestSuite) TestReject_ClaimValueNotAllowed() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada", "nationality": "GB"},
		testutils.VPPresentationOptions{})

	ts.assertRejected(txnID, res, "claim value not allowed: nationality")
}

// TestAccept_BooleanClaimValue accepts the boolean true for a claim constrained to "true": a
// presentation definition can only hold allowed values as strings.
func (ts *SDJWTVerificationTestSuite) TestAccept_BooleanClaimValue() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada", "age_over_18": true},
		testutils.VPPresentationOptions{})

	claims := ts.verifiedClaims(ts.assertAccepted(txnID, res))
	ts.Equal(true, claims["age_over_18"])
}

// TestReject_BooleanClaimValueNotAllowed rejects the boolean false for a claim constrained to "true".
func (ts *SDJWTVerificationTestSuite) TestReject_BooleanClaimValueNotAllowed() {
	txnID, res := ts.present(sdjwtDefinitionHandle, map[string]any{"given_name": "Ada", "age_over_18": false},
		testutils.VPPresentationOptions{})

	ts.assertRejected(txnID, res, "claim value not allowed: age_over_18")
}

// TestReject_PresentationNotString rejects a vp_token entry that is not an SD-JWT string.
func (ts *SDJWTVerificationTestSuite) TestReject_PresentationNotString() {
	txnID, req := ts.startSession(sdjwtDefinitionHandle)
	wallet, err := testutils.NewVPWallet()
	ts.Require().NoError(err)

	res := ts.submit(txnID, wallet, req, vpTokenResponse(req, map[string]any{"given_name": "Ada"}))
	ts.assertRejected(txnID, res, "must be a JSON string")
}

// TestReject_MalformedPresentation rejects a vp_token entry that is not a valid SD-JWT.
func (ts *SDJWTVerificationTestSuite) TestReject_MalformedPresentation() {
	txnID, req := ts.startSession(sdjwtDefinitionHandle)
	wallet, err := testutils.NewVPWallet()
	ts.Require().NoError(err)

	res := ts.submit(txnID, wallet, req, vpTokenResponse(req, strings.Repeat("x", 16)))
	ts.assertRejected(txnID, res, "invalid credential")
}
