// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package totp

import (
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
)

// rfcSecret is the SHA-1 seed of the RFC 6238 Appendix B test vectors.
var rfcSecret = []byte("12345678901234567890")

type CodeTestSuite struct {
	suite.Suite
}

func TestCodeTestSuite(t *testing.T) {
	suite.Run(t, new(CodeTestSuite))
}

// The RFC lists 8-digit codes; a 6-digit code is the same value reduced to its last six digits.
func (s *CodeTestSuite) TestComputeCodeMatchesRFC6238Vectors() {
	for _, tc := range []struct {
		unix int64
		code string
	}{
		{59, "287082"},
		{1111111109, "081804"},
		{1111111111, "050471"},
		{1234567890, "005924"},
		{2000000000, "279037"},
		{20000000000, "353130"},
	} {
		s.Equal(tc.code, computeCode(rfcSecret, timeStep(time.Unix(tc.unix, 0))), "time %d", tc.unix)
	}
}

func (s *CodeTestSuite) TestTimeStep() {
	s.Equal(uint64(0), timeStep(time.Unix(29, 0)))
	s.Equal(uint64(1), timeStep(time.Unix(30, 0)))
	s.Equal(uint64(37037037), timeStep(time.Unix(1111111111, 0)))
	s.Equal(uint64(0), timeStep(time.Unix(-60, 0)), "a time before the epoch is step 0")
}

func (s *CodeTestSuite) TestMatchCodeAcceptsTheCurrentAndPreviousStep() {
	now := time.Unix(1111111111, 0)
	current := timeStep(now)

	step, ok := matchCode(rfcSecret, computeCode(rfcSecret, current), now)
	s.True(ok)
	s.Equal(current, step)

	step, ok = matchCode(rfcSecret, computeCode(rfcSecret, current-1), now)
	s.True(ok)
	s.Equal(current-1, step)
}

func (s *CodeTestSuite) TestMatchCodeRejectsOtherSteps() {
	now := time.Unix(1111111111, 0)
	current := timeStep(now)

	for _, step := range []uint64{current + 1, current - 2} {
		_, ok := matchCode(rfcSecret, computeCode(rfcSecret, step), now)
		s.False(ok, "step %d", step)
	}
}

func (s *CodeTestSuite) TestMatchCodeKeepsALeadingZero() {
	now := time.Unix(1234567890, 0)
	step, ok := matchCode(rfcSecret, "005924", now)
	s.True(ok)
	s.Equal(timeStep(now), step)

	_, ok = matchCode(rfcSecret, "5924", now)
	s.False(ok, "a code without its leading zeros is not the same code")
}

func (s *CodeTestSuite) TestMatchCodeRejectsMalformedCodes() {
	now := time.Unix(1111111111, 0)
	for _, code := range []string{"", "05047", "0504710", "05o471", " 50471", "-50471", "０５０４７１"} {
		_, ok := matchCode(rfcSecret, code, now)
		s.False(ok, "code %q", code)
	}
}

func (s *CodeTestSuite) TestMatchCodeRejectsAnotherSecret() {
	now := time.Unix(1111111111, 0)
	other := []byte("09876543210987654321")
	_, ok := matchCode(other, computeCode(rfcSecret, timeStep(now)), now)
	s.False(ok)
}

func (s *CodeTestSuite) TestMatchCodeAtTheFirstStep() {
	now := time.Unix(10, 0)
	step, ok := matchCode(rfcSecret, computeCode(rfcSecret, 0), now)
	s.True(ok)
	s.Equal(uint64(0), step)

	// There is no step before step 0, so the previous-step check must not wrap around to the largest step.
	maxStep := uint64(1<<64 - 1)
	_, ok = matchCode(rfcSecret, computeCode(rfcSecret, maxStep), now)
	s.False(ok)
}

func (s *CodeTestSuite) TestGenerateSecret() {
	first, err := generateSecret()
	s.Require().NoError(err)
	second, err := generateSecret()
	s.Require().NoError(err)

	s.Len(first, secretLength)
	s.Len(second, secretLength)
	s.NotEqual(first, second)
}

func (s *CodeTestSuite) TestEncodeSecretIsUnpaddedBase32() {
	s.Equal("GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ", encodeSecret(rfcSecret))
	s.Equal("MY", encodeSecret([]byte("f")), "no padding characters")
}

func (s *CodeTestSuite) TestBuildURI() {
	s.Equal("otpauth://totp/Acme%20Corp:alice%40example.com?secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"+
		"&issuer=Acme%20Corp&algorithm=SHA1&digits=6&period=30",
		buildURI("Acme Corp", "alice@example.com", rfcSecret))
}

func (s *CodeTestSuite) TestBuildURIWithoutAnAccountNameUsesTheIssuerAlone() {
	s.Equal("otpauth://totp/Acme%20Corp?secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"+
		"&issuer=Acme%20Corp&algorithm=SHA1&digits=6&period=30",
		buildURI("Acme Corp", "", rfcSecret))
}

func (s *CodeTestSuite) TestBuildURIWithoutAnIssuerUsesTheAccountAlone() {
	s.Equal("otpauth://totp/alice%40example.com?secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"+
		"&algorithm=SHA1&digits=6&period=30",
		buildURI("", "alice@example.com", rfcSecret))
}

func (s *CodeTestSuite) TestBuildURIRemovesAColonFromTheLabelParts() {
	uri := buildURI("Acme:Prod", "a:b", rfcSecret)
	s.Contains(uri, "otpauth://totp/AcmeProd:ab?")
	s.Contains(uri, "&issuer=AcmeProd&")
	s.NotContains(uri, "%3A")
}
