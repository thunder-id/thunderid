// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vci

import (
	"strconv"
	"strings"
	"time"
)

// Age claims of ISO/IEC 18013-5 (section 7.2.5), the EUDI PID rulebook and the EU Proof of Age profile
// (doctype eu.europa.ec.av.1). A credential configuration that lists one of them gets it derived from the
// user's birth date when the user has no attribute of that name, so a proof of age carries no personal data.
const (
	ageOverPrefix     = "age_over_"
	ageInYearsClaim   = "age_in_years"
	ageBirthYearClaim = "age_birth_year"
	birthDateLayout   = "2006-01-02"
)

// birthDateAttributes are the user attributes a birth date is read from, in order: the PID rulebook name,
// then the OpenID Connect standard claim.
var birthDateAttributes = []string{"birth_date", "birthdate"}

// isAgeClaim reports whether a claim name is one of the derivable age claims.
func isAgeClaim(name string) bool {
	if name == ageInYearsClaim || name == ageBirthYearClaim {
		return true
	}
	_, ok := ageOverThreshold(name)
	return ok
}

// ageOverThreshold returns NN of an age_over_NN claim, two digits as ISO/IEC 18013-5 names them.
func ageOverThreshold(name string) (int, bool) {
	digits, ok := strings.CutPrefix(name, ageOverPrefix)
	if !ok || len(digits) != 2 || digits[0] < '0' || digits[0] > '9' || digits[1] < '0' || digits[1] > '9' {
		return 0, false
	}
	n, err := strconv.Atoi(digits)
	return n, err == nil
}

// birthDateOf reads the user's birth date, a full date (YYYY-MM-DD) or the date part of an RFC 3339 time.
func birthDateOf(attrs map[string]interface{}) (time.Time, bool) {
	for _, name := range birthDateAttributes {
		value, ok := attrs[name].(string)
		if !ok || len(value) < len(birthDateLayout) {
			continue
		}
		birth, err := time.Parse(birthDateLayout, value[:len(birthDateLayout)])
		if err == nil {
			return birth, true
		}
	}
	return time.Time{}, false
}

// ageOn returns the age in whole years of someone born on birth, on the calendar day of now (UTC). Someone born
// on 29 February comes of age on 1 March of a common year.
func ageOn(birth, now time.Time) int {
	now = now.UTC()
	age := now.Year() - birth.Year()
	if now.YearDay() < birthdayOf(birth, now.Year()).YearDay() {
		age--
	}
	return age
}

// birthdayOf returns the birthday of someone born on birth in the given year.
func birthdayOf(birth time.Time, year int) time.Time {
	return time.Date(year, birth.Month(), birth.Day(), 0, 0, 0, 0, time.UTC)
}

// deriveAgeClaim computes an age claim from the birth date in attrs. It returns false when the claim is not an
// age claim, the user has no readable birth date, or the birth date lies in the future.
func deriveAgeClaim(name string, attrs map[string]interface{}, now time.Time) (interface{}, bool) {
	if !isAgeClaim(name) {
		return nil, false
	}
	birth, ok := birthDateOf(attrs)
	if !ok || birth.After(now.UTC()) {
		return nil, false
	}
	switch name {
	case ageBirthYearClaim:
		return birth.Year(), true
	case ageInYearsClaim:
		return ageOn(birth, now), true
	default:
		threshold, _ := ageOverThreshold(name)
		return ageOn(birth, now) >= threshold, true
	}
}
