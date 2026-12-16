// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package regcert

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thunder-id/thunderid/internal/openid4vc/regcert/regcerttest"
	"github.com/thunder-id/thunderid/internal/vc/mdoc"
	"github.com/thunder-id/thunderid/internal/vc/statuslist"
)

// testPayload is the payload of a verifier's certificate that also registers the PID address and the mDL
// age_over_18, and carries a claim this package does not know.
func testPayload() map[string]interface{} {
	p := regcerttest.VerifierPayload()
	pid := p["credentials"].([]interface{})[0].(map[string]interface{})
	pid["claim"] = append(pid["claim"].([]interface{}), map[string]interface{}{"path": []interface{}{"address"}})
	p["credentials"] = append(p["credentials"].([]interface{}), map[string]interface{}{
		"format": "mso_mdoc",
		"meta":   map[string]interface{}{"doctype_value": "org.iso.18013.5.1.mDL"},
		"claim": []interface{}{
			map[string]interface{}{"path": []interface{}{"org.iso.18013.5.1.mDL", "age_over_18"}},
		},
	})
	p["privacy_policy"] = "https://bank.example/privacy"
	p["x-unknown"] = "kept"
	return p
}

// issue signs testPayload, changed by edit when set.
func issue(t *testing.T, r *regcerttest.Registrar, edit func(header, payload map[string]interface{})) string {
	t.Helper()
	return r.Issue(t, testPayload(), edit)
}

type fakeStatus struct {
	status uint8
	err    error
	calls  int
}

func (f *fakeStatus) Status(_ context.Context, ref statuslist.Reference, verify statuslist.ChainVerifier) (
	uint8, error) {
	f.calls++
	if ref.URI == "" {
		return 0, errors.New("no uri")
	}
	if verify == nil {
		return 0, errors.New("no verifier")
	}
	return f.status, f.err
}

func pidRequest(claims ...string) RequestedCredential {
	req := RequestedCredential{ID: "pid", Format: "dc+sd-jwt", Type: "urn:eudi:pid:1"}
	for _, c := range claims {
		req.Claims = append(req.Claims, strings.Split(c, "."))
	}
	return req
}

func options(r *regcerttest.Registrar, requested ...RequestedCredential) Options {
	return Options{
		Role: RoleVerifier, TrustedProviders: []*x509.Certificate{r.CA},
		ExpectedSubject: regcerttest.Subject, Requested: requested,
	}
}

func state(t *testing.T, report Report, check string) State {
	t.Helper()
	c, ok := report.Get(check)
	require.True(t, ok, "check %s ran", check)
	return c.State
}

func TestVerifyValid(t *testing.T) {
	r := regcerttest.NewRegistrar(t)
	jws := issue(t, r, nil)
	mdl := RequestedCredential{ID: "mdl", Format: mdoc.Format, Type: "org.iso.18013.5.1.mDL",
		Claims: [][]string{{"org.iso.18013.5.1.mDL", "age_over_18"}}}
	cert, report := Verify(context.Background(), jws,
		options(r, pidRequest("given_name", "address.street_address"), mdl))
	require.NotNil(t, cert)
	require.False(t, report.HasErrors(), Summary(report.Failed()))
	require.Empty(t, report.Warnings())
	require.Equal(t, []string{CheckFormat, CheckSignature, CheckTrust, CheckValidity, CheckStatus, CheckSubject,
		CheckEntitlement, CheckCoverage}, checkNames(report))
	require.Equal(t, "NTRSE-123456", cert.Subject)
	require.Equal(t, "Bank of Asgard AB", cert.DisplayLegalName())
	require.Equal(t, "account-opening", cert.IntendedUseID)
	require.Equal(t, []LocalizedText{{Lang: "en", Value: "Open an account"}}, cert.Purpose)
	require.Len(t, cert.Credentials, 2)
	require.Equal(t, "kept", cert.Claims["x-unknown"])
	require.Contains(t, cert.Provider(), "Test Registrar")
}

func checkNames(report Report) []string {
	out := make([]string, 0, len(report))
	for _, c := range report {
		out = append(out, c.Check)
	}
	return out
}

func TestVerifyOverAsking(t *testing.T) {
	r := regcerttest.NewRegistrar(t)
	jws := issue(t, r, nil)
	_, report := Verify(context.Background(), jws, options(r, pidRequest("given_name", "birth_date")))
	require.Equal(t, StateError, state(t, report, CheckCoverage))
	c, _ := report.Get(CheckCoverage)
	require.Contains(t, c.Message, "birth_date")
	require.Equal(t, ReasonNotRegistered, c.Reason)
	require.Equal(t, map[string]string{"missing": "birth_date (pid (urn:eudi:pid:1))"}, c.Params)

	other := RequestedCredential{ID: "diploma", Format: "dc+sd-jwt", Type: "urn:diploma", Claims: [][]string{{"x"}}}
	_, report = Verify(context.Background(), jws, options(r, other))
	require.Equal(t, StateError, state(t, report, CheckCoverage))

	// The format must match too: the PID type registered as SD-JWT does not cover an mdoc request.
	mdocPID := RequestedCredential{ID: "pid", Format: mdoc.Format, Type: "urn:eudi:pid:1",
		Claims: [][]string{{"urn:eudi:pid:1", "given_name"}}}
	_, report = Verify(context.Background(), jws, options(r, mdocPID))
	require.Equal(t, StateError, state(t, report, CheckCoverage))
}

func TestVerifyMdocPaths(t *testing.T) {
	r := regcerttest.NewRegistrar(t)
	jws := issue(t, r, nil)
	mdl := func(element string) RequestedCredential {
		return RequestedCredential{ID: "mdl", Format: mdoc.Format, Type: "org.iso.18013.5.1.mDL",
			Claims: [][]string{{"org.iso.18013.5.1.mDL", element}}}
	}
	_, report := Verify(context.Background(), jws, options(r, mdl("age_over_18")))
	require.Equal(t, StateOK, state(t, report, CheckCoverage))
	_, report = Verify(context.Background(), jws, options(r, mdl("portrait")))
	require.Equal(t, StateError, state(t, report, CheckCoverage))
}

func TestVerifyCredentialWithoutClaimsCoversAll(t *testing.T) {
	r := regcerttest.NewRegistrar(t)
	jws := issue(t, r, func(_, p map[string]interface{}) {
		p["credentials"] = []interface{}{map[string]interface{}{
			"format": "dc+sd-jwt", "meta": map[string]interface{}{"vct_values": []interface{}{"urn:eudi:pid:1"}},
		}}
	})
	_, report := Verify(context.Background(), jws, options(r, pidRequest("anything.at.all")))
	require.Equal(t, StateOK, state(t, report, CheckCoverage))
}

func TestPathCovers(t *testing.T) {
	require.True(t, pathCovers([]interface{}{"address"}, []string{"address", "street"}))
	require.True(t, pathCovers([]interface{}{"nationalities", nil}, []string{"nationalities", "0"}))
	require.True(t, pathCovers([]interface{}{"list", float64(2)}, []string{"list", "2"}))
	require.False(t, pathCovers([]interface{}{"address", "street"}, []string{"address"}))
	require.False(t, pathCovers([]interface{}{}, []string{"a"}))
	require.False(t, pathCovers([]interface{}{true}, []string{"a"}))
}

func TestVerifyUntrustedChain(t *testing.T) {
	r := regcerttest.NewRegistrar(t)
	other := regcerttest.NewRegistrar(t)
	jws := issue(t, r, nil)
	opts := options(r)
	opts.TrustedProviders = []*x509.Certificate{other.CA}
	_, report := Verify(context.Background(), jws, opts)
	require.Equal(t, StateError, state(t, report, CheckTrust))

	// With no provider configured nothing vouches for the certificate, so a self-signed one is refused.
	opts.TrustedProviders = nil
	_, report = Verify(context.Background(), jws, opts)
	require.Equal(t, StateError, state(t, report, CheckTrust), "no provider configured is an error")
	require.True(t, report.HasErrors())
	c, _ := report.Get(CheckTrust)
	require.Equal(t, ReasonNoTrustedProvider, c.Reason)
	require.Empty(t, c.Params)
}

func TestVerifyBadSignature(t *testing.T) {
	r := regcerttest.NewRegistrar(t)
	other := regcerttest.NewRegistrar(t)
	jws := issue(t, r, func(h, _ map[string]interface{}) {
		h["x5c"] = []string{base64.StdEncoding.EncodeToString(other.Signer.Raw)}
	})
	_, report := Verify(context.Background(), jws, options(r))
	require.Equal(t, StateError, state(t, report, CheckSignature))

	jws = issue(t, r, func(h, _ map[string]interface{}) { delete(h, "x5c") })
	_, report = Verify(context.Background(), jws, options(r))
	require.Equal(t, StateError, state(t, report, CheckSignature))
}

func TestVerifyValidity(t *testing.T) {
	r := regcerttest.NewRegistrar(t)
	expired := issue(t, r, func(_, p map[string]interface{}) {
		p["iat"] = time.Now().Add(-48 * time.Hour).Unix()
		p["exp"] = time.Now().Add(-time.Hour).Unix()
	})
	_, report := Verify(context.Background(), expired, options(r))
	require.Equal(t, StateError, state(t, report, CheckValidity))
	c, _ := report.Get(CheckValidity)
	require.Equal(t, ReasonExpired, c.Reason)
	require.NotEmpty(t, c.Params["expiresAt"], "the date is a param so a client can format it")

	future := issue(t, r, func(_, p map[string]interface{}) { p["iat"] = time.Now().Add(time.Hour).Unix() })
	_, report = Verify(context.Background(), future, options(r))
	require.Equal(t, StateError, state(t, report, CheckValidity))

	noIat := issue(t, r, func(_, p map[string]interface{}) { delete(p, "iat") })
	_, report = Verify(context.Background(), noIat, options(r))
	require.Equal(t, StateError, state(t, report, CheckValidity))

	long := issue(t, r, func(_, p map[string]interface{}) {
		p["exp"] = time.Now().Add(2 * 365 * 24 * time.Hour).Unix()
	})
	_, report = Verify(context.Background(), long, options(r))
	require.Equal(t, StateWarning, state(t, report, CheckValidity))

	noExp := issue(t, r, func(_, p map[string]interface{}) { delete(p, "exp") })
	_, report = Verify(context.Background(), noExp, options(r))
	require.Equal(t, StateOK, state(t, report, CheckValidity))
}

func TestVerifyStatus(t *testing.T) {
	r := regcerttest.NewRegistrar(t)
	withStatus := issue(t, r, func(_, p map[string]interface{}) {
		p["status"] = map[string]interface{}{
			"status_list": map[string]interface{}{"idx": 3, "uri": "https://registrar.example/status/1"},
		}
	})
	cases := map[string]struct {
		checker *fakeStatus
		want    State
		reason  string
	}{
		"valid":       {&fakeStatus{status: statuslist.Valid}, StateOK, ""},
		"revoked":     {&fakeStatus{status: statuslist.Invalid}, StateError, ReasonRevoked},
		"suspended":   {&fakeStatus{status: statuslist.Suspended}, StateError, ReasonSuspended},
		"unreachable": {&fakeStatus{err: errors.New("timeout")}, StateWarning, ReasonStatusUnavailable},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			opts := options(r)
			opts.Status = tc.checker
			cert, report := Verify(context.Background(), withStatus, opts)
			require.Equal(t, tc.want, state(t, report, CheckStatus))
			c, _ := report.Get(CheckStatus)
			require.Equal(t, tc.reason, c.Reason)
			require.Equal(t, 1, tc.checker.calls)
			require.Equal(t, 3, cert.Status.Index)
		})
	}

	_, report := Verify(context.Background(), withStatus, options(r))
	require.Equal(t, StateWarning, state(t, report, CheckStatus), "no checker leaves the status unchecked")

	plain := issue(t, r, nil)
	checker := &fakeStatus{}
	opts := options(r)
	opts.Status = checker
	_, report = Verify(context.Background(), plain, opts)
	require.Equal(t, StateOK, state(t, report, CheckStatus))
	require.Zero(t, checker.calls)
}

func TestStatusVerifier(t *testing.T) {
	r := regcerttest.NewRegistrar(t)
	verify := statusVerifier([]*x509.Certificate{r.CA})
	// A status list signed under the registrar CA is accepted, one from another registrar is not.
	signer, err := verify([]*x509.Certificate{r.Signer}, time.Now())
	require.NoError(t, err)
	require.True(t, signer.Equal(r.Signer))
	other := regcerttest.NewRegistrar(t)
	_, err = verify([]*x509.Certificate{other.Signer}, time.Now())
	require.Error(t, err)
	_, err = verify(nil, time.Now())
	require.Error(t, err)
}

func TestVerifySubject(t *testing.T) {
	r := regcerttest.NewRegistrar(t)
	jws := issue(t, r, nil)
	opts := options(r)
	opts.ExpectedSubject = "NTRSE-999"
	_, report := Verify(context.Background(), jws, opts)
	require.Equal(t, StateError, state(t, report, CheckSubject))
	c, _ := report.Get(CheckSubject)
	require.Equal(t, ReasonSubjectMismatch, c.Reason)
	require.Equal(t, "NTRSE-999", c.Params["expected"])

	opts.ExpectedSubject = ""
	_, report = Verify(context.Background(), jws, opts)
	require.Equal(t, StateWarning, state(t, report, CheckSubject))

	noSub := issue(t, r, func(_, p map[string]interface{}) { delete(p, "sub") })
	_, report = Verify(context.Background(), noSub, options(r))
	require.Equal(t, StateError, state(t, report, CheckSubject))
}

func TestVerifyEntitlement(t *testing.T) {
	r := regcerttest.NewRegistrar(t)
	missing := issue(t, r, func(_, p map[string]interface{}) { delete(p, "entitlements") })
	_, report := Verify(context.Background(), missing, options(r))
	require.Equal(t, StateError, state(t, report, CheckEntitlement))

	wrong := issue(t, r, func(_, p map[string]interface{}) {
		p["entitlements"] = []interface{}{EntitlementPIDProvider}
	})
	_, report = Verify(context.Background(), wrong, options(r))
	require.Equal(t, StateError, state(t, report, CheckEntitlement))

	short := issue(t, r, func(_, p map[string]interface{}) {
		p["entitlements"] = []interface{}{"Service_Provider"}
	})
	_, report = Verify(context.Background(), short, options(r))
	require.Equal(t, StateOK, state(t, report, CheckEntitlement))
}

func TestVerifyLegacyTyp(t *testing.T) {
	r := regcerttest.NewRegistrar(t)
	legacy := issue(t, r, func(h, _ map[string]interface{}) { h["typ"] = TypLegacy })
	cert, report := Verify(context.Background(), legacy, options(r))
	require.NotNil(t, cert)
	require.Equal(t, StateWarning, state(t, report, CheckFormat))
	c, _ := report.Get(CheckFormat)
	require.Equal(t, ReasonLegacyType, c.Reason)
	require.Equal(t, map[string]string{"type": TypLegacy, "expected": TypWRP}, c.Params)
	require.False(t, report.HasErrors())

	wrong := issue(t, r, func(h, _ map[string]interface{}) { h["typ"] = "JWT" })
	cert, report = Verify(context.Background(), wrong, options(r))
	require.Nil(t, cert)
	require.Equal(t, Report{{Check: CheckFormat, State: StateError, Reason: ReasonUnreadable,
		Params: map[string]string{"detail": report[0].Message}, Message: report[0].Message}}, report)

	malformed := issue(t, r, func(_, p map[string]interface{}) { p["entitlements"] = "Service_Provider" })
	cert, report = Verify(context.Background(), malformed, options(r))
	require.Nil(t, cert, "a claim of another shape than TS 119 475 gives it is refused")
	require.True(t, report.HasErrors())

	cert, report = Verify(context.Background(), "not-a-jws", options(r))
	require.Nil(t, cert)
	require.True(t, report.HasErrors())
}

func TestVerifyIssuer(t *testing.T) {
	r := regcerttest.NewRegistrar(t)
	jws := issue(t, r, func(_, p map[string]interface{}) {
		p["entitlements"] = []interface{}{EntitlementPubEAAProvider}
		p["provides_attestations"] = []interface{}{map[string]interface{}{
			"format": "dc+sd-jwt", "meta": map[string]interface{}{"vct_values": []interface{}{"urn:asgard:student"}},
		}}
	})
	opts := Options{Role: RoleIssuer, TrustedProviders: []*x509.Certificate{r.CA}, ExpectedSubject: "NTRSE-123456",
		Offered: []OfferedCredential{{ID: "student", Format: "dc+sd-jwt", Type: "urn:asgard:student"}}}
	cert, report := Verify(context.Background(), jws, opts)
	require.False(t, report.HasErrors(), Summary(report.Failed()))
	require.Equal(t, StateOK, state(t, report, CheckCoverage))
	require.Len(t, cert.Provides, 1)

	opts.Offered = append(opts.Offered,
		OfferedCredential{ID: "pid", Format: mdoc.Format, Type: "eu.europa.ec.eudi.pid.1"})
	_, report = Verify(context.Background(), jws, opts)
	require.Equal(t, StateWarning, state(t, report, CheckCoverage), "an issuer's coverage gap is a warning")
	require.False(t, report.HasErrors())

	// A verifier's certificate does not register an issuer.
	_, report = Verify(context.Background(), issue(t, r, nil), opts)
	require.Equal(t, StateError, state(t, report, CheckEntitlement))
}

func TestOrganizationIdentifier(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	name := pkix.Name{CommonName: "Verifier", ExtraNames: []pkix.AttributeTypeAndValue{
		{Type: asn1.ObjectIdentifier{2, 5, 4, 97}, Value: "NTRSE-123456"},
	}}
	cert := regcerttest.NewCertificate(t, name, &key.PublicKey, nil, key, false)
	require.Equal(t, "NTRSE-123456", OrganizationIdentifier(cert))
	plain := regcerttest.NewCertificate(t, pkix.Name{CommonName: "Plain"}, &key.PublicKey, nil, key, false)
	require.Empty(t, OrganizationIdentifier(plain))
	require.Empty(t, OrganizationIdentifier(nil))
}

func TestEncodeData(t *testing.T) {
	require.Equal(t, "a.b.c", EncodeData("a.b.c", EncodingJWS))
	require.Equal(t, base64.RawURLEncoding.EncodeToString([]byte("a.b.c")), EncodeData("a.b.c", ""))
	require.Equal(t, base64.RawURLEncoding.EncodeToString([]byte("a.b.c")), EncodeData("a.b.c", EncodingBase64URL))
}

func TestReportHelpers(t *testing.T) {
	report := Report{{Check: "a", State: StateOK}, {Check: "b", State: StateError, Message: "bad"},
		{Check: "c", State: StateWarning}, {Check: "d", State: StateError}}
	require.True(t, report.HasErrors())
	require.Equal(t, "b (bad); d", Summary(report.Failed()))
	require.Len(t, report.Warnings(), 1)
	_, ok := report.Get("z")
	require.False(t, ok)
}

func TestDescribe(t *testing.T) {
	r := regcerttest.NewRegistrar(t)
	cert, report := Verify(context.Background(), issue(t, r, nil), options(r))
	info := Describe(cert, report)
	require.Equal(t, "NTRSE-123456", info.Subject)
	require.Equal(t, "Bank of Asgard AB", info.LegalName)
	require.Equal(t, "account-opening", info.IntendedUseID)
	require.NotEmpty(t, info.IssuedAt)
	require.NotEmpty(t, info.ExpiresAt)
	require.Contains(t, info.Provider, "Test Registrar")
	require.Len(t, info.Report, 8)
	raw, err := json.Marshal(info)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"intendedUseId":"account-opening"`)
	require.Contains(t, string(raw), `"credentials":[{"format":"dc+sd-jwt"`)

	empty := Describe(nil, nil)
	require.NotNil(t, empty.Report)
	require.Empty(t, empty.Subject)
}
