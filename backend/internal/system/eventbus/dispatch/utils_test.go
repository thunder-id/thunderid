// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package dispatch

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

type UtilsTestSuite struct {
	suite.Suite
}

func TestUtilsTestSuite(t *testing.T) {
	suite.Run(t, new(UtilsTestSuite))
}

type exampleSettings struct {
	ChunkSize int    `yaml:"chunk_size"`
	Tenant    string `yaml:"tenant"`
}

func (s *UtilsTestSuite) TestDecodeSettingsReadsDeclaredKeys() {
	var got exampleSettings
	s.Require().NoError(DecodeSettings(map[string]interface{}{"chunk_size": 10, "tenant": "acme"}, &got))
	s.Equal(exampleSettings{ChunkSize: 10, Tenant: "acme"}, got)
}

// A misspelled key stops startup instead of being ignored.
func (s *UtilsTestSuite) TestDecodeSettingsRefusesUnknownKeys() {
	var got exampleSettings
	s.ErrorContains(DecodeSettings(map[string]interface{}{"chunksize": 10}, &got), "invalid settings")
}

func (s *UtilsTestSuite) TestDecodeSettingsRefusesWrongTypes() {
	var got exampleSettings
	s.Error(DecodeSettings(map[string]interface{}{"chunk_size": "ten"}, &got))
}

func (s *UtilsTestSuite) TestDecodeSettingsAcceptsNoSettings() {
	var got exampleSettings
	s.NoError(DecodeSettings(nil, &got))
	s.Zero(got)
}

func (s *UtilsTestSuite) TestReceiverURLs() {
	for raw, valid := range map[string]bool{
		"https://gw.example.com/revocations":     true,
		"http://localhost:7070/events":           true,
		"http://127.0.0.1:7070/events":           true,
		"http://gw.example.com/revocations":      false,
		"ftp://gw.example.com/revocations":       false,
		"https://u:p@gw.example.com/revocations": false,
		"gw.example.com/revocations":             false,
	} {
		_, err := parseReceiverURL(raw)
		s.Equal(valid, err == nil, raw)
	}
}
