// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package webhook

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
)

type UtilsTestSuite struct {
	suite.Suite
}

func TestUtilsTestSuite(t *testing.T) {
	suite.Run(t, new(UtilsTestSuite))
}

// The vector from the Standard Webhooks reference libraries.
func (s *UtilsTestSuite) TestSignatureMatchesTheStandardWebhooksVector() {
	signature, err := signatureHeader([]string{"whsec_MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw"},
		"msg_p5jXN8AQM9LWM0D4loKWxJek", 1614265330, []byte(`{"test": 2432232314}`))

	s.Require().NoError(err)
	s.Equal("v1,g0hM9SsE+OTPJTGt/tmIKtSyZlE3uFJELVlNIOLJ1OE=", signature)
}

func (s *UtilsTestSuite) TestEachSecretAddsASignature() {
	first, err := generateSecret()
	s.Require().NoError(err)
	second, err := generateSecret()
	s.Require().NoError(err)

	signature, err := signatureHeader([]string{first, second}, "id", 1, []byte("{}"))

	s.Require().NoError(err)
	parts := strings.Split(signature, " ")
	s.Len(parts, 2)
	s.NotEqual(parts[0], parts[1])
	for _, part := range parts {
		s.True(strings.HasPrefix(part, "v1,"))
	}
}

func (s *UtilsTestSuite) TestASecretIsThirtyTwoRandomBytesAfterThePrefix() {
	secret, err := generateSecret()

	s.Require().NoError(err)
	s.True(strings.HasPrefix(secret, secretPrefix))
	key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, secretPrefix))
	s.Require().NoError(err)
	s.Len(key, secretBytes)
}

func (s *UtilsTestSuite) TestAMalformedSecretIsRefused() {
	for _, secret := range []string{"MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw", "whsec_not base64!"} {
		_, err := signatureHeader([]string{secret}, "id", 1, []byte("{}"))
		s.ErrorIs(err, errInvalidSecret, secret)
	}
}

func (s *UtilsTestSuite) TestEndpointURL() {
	cases := []struct {
		url       string
		allowHTTP bool
		valid     bool
	}{
		{"https://example.com/hooks", false, true},
		{"http://localhost:9000/hooks", false, false},
		{"http://localhost:9000/hooks", true, true},
		{"https://user:pass@example.com/hooks", false, false},
		{"https://example.com/hooks#frag", false, false},
		{"/hooks", false, false},
		{"ftp://example.com", true, false},
	}
	for _, c := range cases {
		s.Equal(c.valid, isValidEndpointURL(c.url, c.allowHTTP), c.url)
	}
}

func (s *UtilsTestSuite) TestJitterAddsAtMostTenPercent() {
	for range 100 {
		delay := withJitter(time.Minute)
		s.GreaterOrEqual(delay, time.Minute)
		s.LessOrEqual(delay, time.Minute+6*time.Second)
	}
}
