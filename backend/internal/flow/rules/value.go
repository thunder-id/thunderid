// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"cmp"
	"math"
	"strconv"
	"strings"
	"time"
)

// decimal is a decimal number in canonical form: integer digits without leading zeros and fraction
// digits without trailing zeros. Zero is never negative.
type decimal struct {
	negative bool
	integer  string
	fraction string
}

// parseDecimal reads an optional sign, one or more digits, optionally a point followed by one or more
// digits, and optionally an exponent of at most maxNumberExponent in magnitude, such as 30, -2, 3.5,
// +4 or 1e3. Spaces and a leading or trailing point are refused.
func parseDecimal(s string) (decimal, bool) {
	i := 0
	negative := false
	if i < len(s) && (s[i] == '-' || s[i] == '+') {
		negative = s[i] == '-'
		i++
	}
	intStart := i
	for i < len(s) && isDigit(s[i]) {
		i++
	}
	if i == intStart {
		return decimal{}, false
	}
	integer := s[intStart:i]
	fraction := ""
	if i < len(s) && s[i] == '.' {
		i++
		fracStart := i
		for i < len(s) && isDigit(s[i]) {
			i++
		}
		if i == fracStart {
			return decimal{}, false
		}
		fraction = s[fracStart:i]
	}
	exponent := 0
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		n, err := strconv.Atoi(s[i+1:])
		if err != nil || n > maxNumberExponent || n < -maxNumberExponent {
			return decimal{}, false
		}
		exponent = n
		i = len(s)
	}
	if i != len(s) {
		return decimal{}, false
	}
	return newDecimal(negative, integer+fraction, len(integer)+exponent), true
}

// newDecimal builds a canonical decimal from its digits and the position of the point among them.
func newDecimal(negative bool, digits string, point int) decimal {
	var d decimal
	switch {
	case point <= 0:
		d.integer, d.fraction = "", strings.Repeat("0", -point)+digits
	case point >= len(digits):
		d.integer = digits + strings.Repeat("0", point-len(digits))
	default:
		d.integer, d.fraction = digits[:point], digits[point:]
	}
	d.integer = strings.TrimLeft(d.integer, "0")
	if d.integer == "" {
		d.integer = "0"
	}
	d.fraction = strings.TrimRight(d.fraction, "0")
	d.negative = negative && (d.integer != "0" || d.fraction != "")
	return d
}

// String returns the canonical text of the number.
func (d decimal) String() string {
	var b strings.Builder
	if d.negative {
		b.WriteByte('-')
	}
	b.WriteString(d.integer)
	if d.fraction != "" {
		b.WriteByte('.')
		b.WriteString(d.fraction)
	}
	return b.String()
}

// compareDecimal returns -1, 0 or 1 as a is less than, equal to or greater than b.
func compareDecimal(a, b decimal) int {
	if a.negative != b.negative {
		if a.negative {
			return -1
		}
		return 1
	}
	c := compareMagnitude(a, b)
	if a.negative {
		return -c
	}
	return c
}

// compareMagnitude compares the absolute values of two canonical decimals.
func compareMagnitude(a, b decimal) int {
	if len(a.integer) != len(b.integer) {
		return cmp.Compare(len(a.integer), len(b.integer))
	}
	if c := strings.Compare(a.integer, b.integer); c != 0 {
		return c
	}
	for i := range max(len(a.fraction), len(b.fraction)) {
		da, db := digitAt(a.fraction, i), digitAt(b.fraction, i)
		if da != db {
			return cmp.Compare(da, db)
		}
	}
	return 0
}

// digitAt returns the digit at position i of s, or '0' past its end.
func digitAt(s string, i int) byte {
	if i < len(s) {
		return s[i]
	}
	return '0'
}

// isDigit reports whether c is an ASCII digit.
func isDigit(c byte) bool {
	return c >= '0' && c <= '9'
}

// parseInstant reads a YYYY-MM-DD date, taken as midnight UTC, or an RFC 3339 timestamp with a zone.
// RFC 3339 allows the T and Z delimiters in lowercase.
func parseInstant(s string) (time.Time, bool) {
	if len(s) == isoDateLength {
		t, err := time.Parse(time.DateOnly, s)
		return t, err == nil
	}
	if len(s) <= isoDateLength || (s[isoDateLength] != 'T' && s[isoDateLength] != 't') {
		return time.Time{}, false
	}
	b := []byte(s)
	b[isoDateLength] = 'T'
	if b[len(b)-1] == 'z' {
		b[len(b)-1] = 'Z'
	}
	normalized := string(b)
	t, err := time.Parse(time.RFC3339Nano, normalized)
	return t, err == nil && validOffset(normalized)
}

// validOffset reports whether the zone of a parsed timestamp is Z or an offset with hours 00 to 23 and
// minutes 00 to 59. time.Parse accepts offsets such as +24:00 and +05:60, which RFC 3339 does not.
func validOffset(s string) bool {
	if s[len(s)-1] == 'Z' {
		return true
	}
	zone := s[len(s)-zoneOffsetLength:]
	return zone[1:3] <= maxOffsetHours && zone[4:6] <= maxOffsetMinutes
}

// isoDuration is an ISO 8601 duration. Years and months are kept apart because their length depends
// on the date they are applied to. A duration is calendar when it uses only years and months, and
// exact when it uses only weeks, days, hours, minutes and seconds.
type isoDuration struct {
	years    int
	months   int
	days     int
	seconds  int64
	calendar bool
	exact    bool
}

// parseDuration reads an ISO 8601 duration such as P30D, PT15M or P1Y2M3DT4H5M6S. Components are
// whole numbers of at most nine digits, in the standard order, and at least one is present.
func parseDuration(s string) (isoDuration, bool) {
	var d isoDuration
	if len(s) < 3 || s[0] != 'P' {
		return d, false
	}
	units := "YMWD"
	inTime := false
	seen := 0
	i := 1
	for i < len(s) {
		if s[i] == 'T' {
			if inTime || i == len(s)-1 {
				return d, false
			}
			inTime, units = true, "HMS"
			i++
			continue
		}
		start := i
		for i < len(s) && isDigit(s[i]) {
			i++
		}
		if i == start || i-start > maxDurationDigits || i == len(s) {
			return d, false
		}
		pos := strings.IndexByte(units, s[i])
		if pos < 0 {
			return d, false
		}
		n, err := strconv.Atoi(s[start:i])
		if err != nil {
			return d, false
		}
		d.add(inTime, s[i], n)
		units = units[pos+1:]
		seen++
		i++
	}
	return d, seen > 0
}

// add adds n of the given unit to the duration.
func (d *isoDuration) add(inTime bool, unit byte, n int) {
	if inTime || (unit != 'Y' && unit != 'M') {
		d.exact = true
	} else {
		d.calendar = true
	}
	if inTime {
		switch unit {
		case 'H':
			d.seconds += int64(n) * secondsPerHour
		case 'M':
			d.seconds += int64(n) * secondsPerMinute
		default:
			d.seconds += int64(n)
		}
		return
	}
	switch unit {
	case 'Y':
		d.years += n
	case 'M':
		d.months += n
	case 'W':
		d.days += n * daysPerWeek
	default:
		d.days += n
	}
}

// orderableWith reports whether two durations can be ordered: both are calendar, or both are exact.
// A duration that mixes calendar and exact units cannot be ordered.
func (d isoDuration) orderableWith(o isoDuration) bool {
	return d.calendar != d.exact && d.calendar == o.calendar && d.exact == o.exact
}

// compare orders durations by their calendar units in months, then by their exact units in seconds,
// with a day as 24 hours. It orders two durations of the same kind, and finds two equal only when both
// parts are equal.
func (d isoDuration) compare(o isoDuration) int {
	return cmp.Or(cmp.Compare(d.totalMonths(), o.totalMonths()), cmp.Compare(d.exactSeconds(), o.exactSeconds()))
}

// totalMonths is the length of the calendar units in months.
func (d isoDuration) totalMonths() int64 {
	return int64(d.years)*monthsPerYear + int64(d.months)
}

// exactSeconds is the length of the exact units in seconds.
func (d isoDuration) exactSeconds() int64 {
	return int64(d.days)*secondsPerDay + d.seconds
}

// after returns the instant the duration ends when it starts at t. Calendar units are added in the UTC
// calendar, where a date past the end of a month rolls into the next, so P18Y from 2008-02-29 ends on
// 2026-03-01. The seconds are added in steps a time.Duration can hold, since nine digits of hours
// exceed its range.
func (d isoDuration) after(t time.Time) time.Time {
	const maxStep = math.MaxInt64 / int64(time.Second)
	t = t.UTC().AddDate(d.years, d.months, d.days)
	for rest := d.seconds; rest > 0; rest -= maxStep {
		t = t.Add(time.Duration(min(rest, maxStep)) * time.Second)
	}
	return t
}

// atom is one value of a signal or literal, read once in every way it can be compared.
type atom struct {
	text    string
	lower   string
	classes comparatorMask
	number  decimal
	instant time.Time
	period  isoDuration
}

// newAtom reads text as every inferable comparator that recognizes it.
func newAtom(text string) atom {
	a := atom{text: text, lower: strings.ToLower(text), classes: maskOf(cmpText)}
	if n, ok := parseDecimal(text); ok {
		a.number = n
		a.classes |= maskOf(cmpNumber)
	}
	if t, ok := parseInstant(text); ok {
		a.instant = t
		a.classes |= maskOf(cmpInstant)
	}
	if d, ok := parseDuration(text); ok {
		a.period = d
		a.classes |= maskOf(cmpDuration)
	}
	if text == "true" || text == "false" {
		a.classes |= maskOf(cmpBoolean)
	}
	return a
}

// newAtoms reads every value of a list.
func newAtoms(values []string) []atom {
	atoms := make([]atom, len(values))
	for i, v := range values {
		atoms[i] = newAtom(v)
	}
	return atoms
}

// isBlank reports whether the atom has no non-whitespace character.
func (a *atom) isBlank() bool {
	return strings.TrimSpace(a.text) == ""
}
