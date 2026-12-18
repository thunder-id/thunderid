// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vci

import (
	"testing"
	"time"
)

func TestDeriveAgeClaim(t *testing.T) {
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		name   string
		claim  string
		attrs  map[string]interface{}
		want   interface{}
		wantOK bool
	}{
		{"adult", "age_over_18", map[string]interface{}{"birthdate": "1990-05-01"}, true, true},
		{"eighteen today", "age_over_18", map[string]interface{}{"birth_date": "2008-12-13"}, true, true},
		{"eighteen tomorrow", "age_over_18", map[string]interface{}{"birth_date": "2008-12-14"}, false, true},
		{"over 65", "age_over_65", map[string]interface{}{"birthdate": "1990-05-01"}, false, true},
		{"age in years", "age_in_years", map[string]interface{}{"birthdate": "1990-05-01"}, 36, true},
		{"birth year", "age_birth_year", map[string]interface{}{"birthdate": "1990-05-01"}, 1990, true},
		{"rfc3339", "age_over_21", map[string]interface{}{"birthdate": "2000-01-01T00:00:00Z"}, true, true},
		{"pid name first", "age_in_years",
			map[string]interface{}{"birth_date": "2000-01-01", "birthdate": "1990-01-01"}, 26, true},
		{"no birth date", "age_over_18", map[string]interface{}{"given_name": "Leo"}, nil, false},
		{"unreadable", "age_over_18", map[string]interface{}{"birthdate": "01/05/1990"}, nil, false},
		{"future", "age_over_18", map[string]interface{}{"birthdate": "2030-01-01"}, nil, false},
		{"not an age claim", "given_name", map[string]interface{}{"birthdate": "1990-05-01"}, nil, false},
		{"one digit", "age_over_8", map[string]interface{}{"birthdate": "1990-05-01"}, nil, false},
		{"three digits", "age_over_100", map[string]interface{}{"birthdate": "1990-05-01"}, nil, false},
		{"sign", "age_over_+1", map[string]interface{}{"birthdate": "1990-05-01"}, nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := deriveAgeClaim(tc.claim, tc.attrs, now)
			if ok != tc.wantOK || got != tc.want {
				t.Fatalf("deriveAgeClaim(%q) = %v, %v; want %v, %v", tc.claim, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

func TestAgeOnLeapDay(t *testing.T) {
	birth := time.Date(2008, 2, 29, 0, 0, 0, 0, time.UTC)
	if got := ageOn(birth, time.Date(2026, 2, 28, 12, 0, 0, 0, time.UTC)); got != 17 {
		t.Fatalf("on 28 February: %d, want 17", got)
	}
	if got := ageOn(birth, time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)); got != 18 {
		t.Fatalf("on 1 March: %d, want 18", got)
	}
	if got := ageOn(birth, time.Date(2028, 2, 29, 0, 0, 0, 0, time.UTC)); got != 20 {
		t.Fatalf("on 29 February of a leap year: %d, want 20", got)
	}
}
