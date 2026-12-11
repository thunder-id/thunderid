// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
)

type ValueTestSuite struct {
	suite.Suite
}

func TestValueTestSuite(t *testing.T) {
	suite.Run(t, new(ValueTestSuite))
}

func (s *ValueTestSuite) TestParseDecimal() {
	cases := []struct {
		in        string
		canonical string
		ok        bool
	}{
		{"30", "30", true},
		{"-2", "-2", true},
		{"3.5", "3.5", true},
		{"3.50", "3.5", true},
		{"3.0", "3", true},
		{"007", "7", true},
		{"0", "0", true},
		{"-0", "0", true},
		{"-0.000", "0", true},
		{"0.25", "0.25", true},
		{"1e3", "1000", true},
		{"1E3", "1000", true},
		{"+3", "3", true},
		{"-1.5e2", "-150", true},
		{"12.5e-3", "0.0125", true},
		{"125e-1", "12.5", true},
		{"1e+2", "100", true},
		{"0e5", "0", true},
		{"-0e-5", "0", true},
		{"1e400", "1" + strings.Repeat("0", 400), true},
		{"1e401", "", false},
		{"1e-401", "", false},
		{"1e", "", false},
		{"1e+", "", false},
		{"1e2.5", "", false},
		{"e3", "", false},
		{"+", "", false},
		{"+-3", "", false},
		{".5", "", false},
		{"5.", "", false},
		{"", "", false},
		{"-", "", false},
		{" 5", "", false},
		{"5 ", "", false},
		{"thirty", "", false},
		{"1.2.3", "", false},
	}
	for _, tc := range cases {
		s.Run(tc.in, func() {
			d, ok := parseDecimal(tc.in)

			s.Equal(tc.ok, ok)
			if tc.ok {
				s.Equal(tc.canonical, d.String())
			}
		})
	}
}

func (s *ValueTestSuite) TestCompareDecimal() {
	cases := []struct {
		a, b string
		want int
	}{
		{"30", "18", 1},
		{"18", "30", -1},
		{"3.0", "3", 0},
		{"10", "9", 1},
		{"-10", "-9", -1},
		{"-1", "1", -1},
		{"1", "-1", 1},
		{"0.5", "0.25", 1},
		{"0.25", "0.250", 0},
		{"-0.5", "-0.25", -1},
		{"100", "99.999", 1},
		{"1e3", "1000", 0},
		{"1e3", "999.9", 1},
		{"0", "-0", 0},
	}
	for _, tc := range cases {
		s.Run(tc.a+" vs "+tc.b, func() {
			a, _ := parseDecimal(tc.a)
			b, _ := parseDecimal(tc.b)

			s.Equal(tc.want, compareDecimal(a, b))
		})
	}
}

func (s *ValueTestSuite) TestParseInstant() {
	cases := []struct {
		in   string
		want time.Time
		ok   bool
	}{
		{"2026-01-05", time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC), true},
		{"2026-01-05T10:00:00Z", time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC), true},
		{"2026-01-05T10:00:00.5Z", time.Date(2026, 1, 5, 10, 0, 0, 500000000, time.UTC), true},
		{"2026-01-05t10:00:00Z", time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC), true},
		{"2026-01-05T10:00:00z", time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC), true},
		{"2026-01-05t10:00:00.5z", time.Date(2026, 1, 5, 10, 0, 0, 500000000, time.UTC), true},
		{"2026-01-05t15:30:00+05:30", time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC), true},
		{"2026-01-05 10:00:00Z", time.Time{}, false},
		{"2026-01-05T15:30:00+05:30", time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC), true},
		{"2026-01-05T10:00:00+23:59", time.Date(2026, 1, 4, 10, 1, 0, 0, time.UTC), true},
		{"2026-01-05T10:00:00-00:00", time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC), true},
		{"2026-01-05T10:00:00+24:00", time.Time{}, false},
		{"2026-01-05T10:00:00-24:00", time.Time{}, false},
		{"2026-01-05T10:00:00+05:60", time.Time{}, false},
		{"2026-01-05T10:00:00", time.Time{}, false},
		{"2026-13-05", time.Time{}, false},
		{"2026", time.Time{}, false},
		{"05/01/2026", time.Time{}, false},
		{"1730000000", time.Time{}, false},
	}
	for _, tc := range cases {
		s.Run(tc.in, func() {
			got, ok := parseInstant(tc.in)

			s.Equal(tc.ok, ok)
			if tc.ok {
				s.True(tc.want.Equal(got))
			}
		})
	}
}

func (s *ValueTestSuite) TestParseDuration() {
	cases := []struct {
		in   string
		want isoDuration
		ok   bool
	}{
		{"P30D", isoDuration{days: 30, exact: true}, true},
		{"PT15M", isoDuration{seconds: 900, exact: true}, true},
		{"P2W", isoDuration{days: 14, exact: true}, true},
		{"P1Y2M", isoDuration{years: 1, months: 2, calendar: true}, true},
		{"P1Y2M3DT4H5M6S", isoDuration{years: 1, months: 2, days: 3, seconds: 4*3600 + 5*60 + 6, calendar: true,
			exact: true}, true},
		{"PT1H", isoDuration{seconds: 3600, exact: true}, true},
		{"P0Y", isoDuration{calendar: true}, true},
		{"P", isoDuration{}, false},
		{"PT", isoDuration{}, false},
		{"P1DT", isoDuration{}, false},
		{"P1H", isoDuration{}, false},
		{"PT1D", isoDuration{}, false},
		{"P1D1Y", isoDuration{}, false},
		{"P1.5D", isoDuration{}, false},
		{"P1234567890D", isoDuration{}, false},
		{"30D", isoDuration{}, false},
		{"PD", isoDuration{}, false},
		{"P1DT2", isoDuration{}, false},
		{"P1DTT1H", isoDuration{}, false},
	}
	for _, tc := range cases {
		s.Run(tc.in, func() {
			got, ok := parseDuration(tc.in)

			s.Equal(tc.ok, ok)
			if tc.ok {
				s.Equal(tc.want, got)
			}
		})
	}
}

func (s *ValueTestSuite) TestDurationsOrderOnlyWithinTheirKind() {
	cases := []struct {
		a, b      string
		orderable bool
		order     int
	}{
		{"P1M", "P2M", true, -1},
		{"P1Y", "P12M", true, 0},
		{"P1Y1M", "P12M", true, 1},
		{"P1D", "PT24H", true, 0},
		{"P1W", "P6D", true, 1},
		{"P1M", "P30D", false, 1},
		{"P1Y", "P365D", false, 1},
		{"P1M2D", "P1M2D", false, 0},
		{"P1M2D", "P1M", false, 1},
		{"P1M2D", "P32D", false, 1},
	}
	for _, tc := range cases {
		s.Run(tc.a+" vs "+tc.b, func() {
			a, _ := parseDuration(tc.a)
			b, _ := parseDuration(tc.b)

			s.Equal(tc.orderable, a.orderableWith(b))
			s.Equal(tc.orderable, b.orderableWith(a))
			s.Equal(tc.order, a.compare(b))
		})
	}
}

func (s *ValueTestSuite) TestDurationAfterRollsOverInTheUTCCalendar() {
	cases := []struct {
		name     string
		start    time.Time
		duration string
		want     time.Time
	}{
		{"same day of a later month", time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC), "P1M",
			time.Date(2026, 2, 15, 12, 0, 0, 0, time.UTC)},
		{"past the end of a shorter month", time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC), "P1M",
			time.Date(2026, 3, 3, 0, 0, 0, 0, time.UTC)},
		{"leap day plus eighteen years", time.Date(2008, 2, 29, 0, 0, 0, 0, time.UTC), "P18Y",
			time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)},
		{"months then days then time", time.Date(2026, 1, 31, 12, 0, 0, 0, time.UTC), "P1M2DT1H",
			time.Date(2026, 3, 5, 13, 0, 0, 0, time.UTC)},
		{"across a year boundary", time.Date(2025, 11, 30, 12, 0, 0, 0, time.UTC), "P2M",
			time.Date(2026, 1, 30, 12, 0, 0, 0, time.UTC)},
		{"a zoned start is read in UTC", time.Date(2026, 2, 1, 1, 0, 0, 0, time.FixedZone("IST", 19800)), "P1M",
			time.Date(2026, 3, 3, 19, 30, 0, 0, time.UTC)},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			d, ok := parseDuration(tc.duration)
			s.Require().True(ok)

			got := d.after(tc.start)

			s.Equal(tc.want, got)
			s.Equal(time.UTC, got.Location())
		})
	}
}

func (s *ValueTestSuite) TestDurationBeyondDurationRange() {
	start := time.Date(2026, 3, 31, 12, 0, 0, 0, time.UTC)
	d, ok := parseDuration("PT3000000H")
	s.Require().True(ok)

	s.Equal(start.AddDate(0, 0, 125000), d.after(start))
}

func (s *ValueTestSuite) TestNewAtomClassifies() {
	cases := []struct {
		in   string
		want comparatorMask
	}{
		{"30", maskOf(cmpNumber) | maskOf(cmpText)},
		{"1e3", maskOf(cmpNumber) | maskOf(cmpText)},
		{"2026-01-05", maskOf(cmpInstant) | maskOf(cmpText)},
		{"P30D", maskOf(cmpDuration) | maskOf(cmpText)},
		{"true", maskOf(cmpBoolean) | maskOf(cmpText)},
		{"True", maskOf(cmpText)},
		{"payments-approver", maskOf(cmpText)},
		{"", maskOf(cmpText)},
	}
	for _, tc := range cases {
		s.Run(tc.in, func() {
			s.Equal(tc.want, newAtom(tc.in).classes)
		})
	}
	s.Equal("abc", newAtom("AbC").lower)
}

func (s *ValueTestSuite) TestIsBlank() {
	for _, tc := range []struct {
		in    string
		blank bool
	}{{"", true}, {" \t\n", true}, {" a ", false}} {
		a := newAtom(tc.in)
		s.Equal(tc.blank, a.isBlank())
	}
}
