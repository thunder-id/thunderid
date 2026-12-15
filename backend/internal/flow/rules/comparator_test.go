// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

type ComparatorTestSuite struct {
	suite.Suite
}

func TestComparatorTestSuite(t *testing.T) {
	suite.Run(t, new(ComparatorTestSuite))
}

// inferred returns a comparison with no declared comparator for an operator with the given needs.
func inferred(need ability) *comparison {
	return &comparison{pinned: cmpNone, allowed: inferredFor(need), need: need}
}

func (s *ComparatorTestSuite) TestInferenceTakesMostSpecificComparator() {
	cases := []struct {
		name string
		a, b string
		need ability
		want comparatorID
	}{
		{"numbers for equality read text", "30", "30.0", abilityEquality, cmpText},
		{"numbers for order", "30", "18", abilityOrdering, cmpNumber},
		{"dates", "2026-01-05", "2025-12-01", abilityOrdering, cmpInstant},
		{"durations", "PT15M", "PT1H", abilityOrdering, cmpDuration},
		{"booleans for equality read text", "true", "false", abilityEquality, cmpText},
		{"dates for equality read text", "2026-01-05", "2026-01-05T00:00:00Z", abilityEquality, cmpText},
		{"words", "payments-approver", "treasury", abilityEquality, cmpText},
		{"number and word", "30", "thirty", abilityEquality, cmpText},
		{"words cannot be ordered", "a", "b", abilityOrdering, cmpNone},
		{"booleans cannot be ordered", "true", "false", abilityOrdering, cmpNone},
		{"number and word cannot be ordered", "30", "thirty", abilityOrdering, cmpNone},
		{"text match on numbers reads text", "30", "3", abilityText, cmpText},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			a, b := newAtom(tc.a), newAtom(tc.b)

			s.Equal(tc.want, inferred(tc.need).pick(&a, &b))
		})
	}
}

func (s *ComparatorTestSuite) TestInferenceOrderDecidesTheComparator() {
	s.Equal([...]comparatorID{cmpInstant, cmpDuration, cmpNumber, cmpBoolean, cmpText}, inferenceOrder)

	// Between any two comparators that can both read a pair of values, the earlier one in the order wins.
	for i, earlier := range inferenceOrder {
		s.Equal(earlier, infer(maskOf(earlier)))
		for _, later := range inferenceOrder[i+1:] {
			s.Equal(earlier, infer(maskOf(earlier)|maskOf(later)), "%s before %s", earlier.displayName(),
				later.displayName())
		}
	}
	s.Equal(cmpNone, infer(0))
}

func (s *ComparatorTestSuite) TestEqualityOfAnUndeclaredSignalComparesText() {
	s.Equal(maskOf(cmpText), inferredFor(abilityEquality))
	s.Equal(inferableWith(abilityOrdering), inferredFor(abilityOrdering))
	s.Equal(inferableWith(abilityText), inferredFor(abilityText))

	// Equality compares the spelling, so identifiers that look like numbers keep their leading zeros.
	equality := inferred(abilityEquality)
	for _, pair := range [][2]string{{"00123", "123"}, {"1.0", "1"}, {"PT60M", "PT1H"}} {
		a, b := newAtom(pair[0]), newAtom(pair[1])
		s.Equal(cmpText, equality.pick(&a, &b), pair[0])
		s.False(equality.equal(cmpText, &a, &b), pair[0])
	}
	same := newAtom("00123")
	s.True(equality.equal(equality.pick(&same, &same), &same, &same))

	// Ordering still reads values by number, date or duration.
	ordering := inferred(abilityOrdering)
	one, onePointZero := newAtom("1"), newAtom("1.0")
	s.Equal(cmpNumber, ordering.pick(&one, &onePointZero))
	s.Equal(0, ordering.order(cmpNumber, &one, &onePointZero))

	// A signal declared as a number still compares by value for equality.
	number := &comparison{pinned: cmpNumber, allowed: inferredFor(abilityEquality), need: abilityEquality}
	s.Equal(cmpNumber, number.pick(&one, &onePointZero))
	s.True(number.equal(cmpNumber, &one, &onePointZero))
}

func (s *ComparatorTestSuite) TestOnlyTheInferenceOrderIsInferred() {
	for c := range comparators {
		id := comparatorID(c)
		inferable := inferableWith(comparators[c].abilities)&maskOf(id) != 0
		s.Equal(inferenceRank(id) > 0, inferable, string(id.displayName()))
	}
	s.Equal(0, inferenceRank(cmpNone))
}

func (s *ComparatorTestSuite) TestDeclaredComparator() {
	text := &comparison{pinned: cmpText, allowed: inferredFor(abilityEquality), need: abilityEquality}
	a, b := newAtom("0123"), newAtom("123")
	s.Equal(cmpText, text.pick(&a, &b))
	s.False(text.equal(cmpText, &a, &b))

	number := &comparison{pinned: cmpNumber, allowed: inferredFor(abilityOrdering), need: abilityOrdering}
	word := newAtom("thirty")
	s.Equal(cmpNone, number.pick(&a, &word))
	s.False(number.recognizes(&word))
	s.True(number.recognizes(&a))

	ordering := &comparison{pinned: cmpText, allowed: inferredFor(abilityOrdering), need: abilityOrdering}
	s.Equal(cmpNone, ordering.pick(&a, &b))

	instant := &comparison{pinned: cmpInstant, need: abilityEquality}
	unix := newAtom("1730000000")
	s.False(instant.recognizes(&unix))
	s.True((&comparison{pinned: cmpNone}).recognizes(&unix))
}

func (s *ComparatorTestSuite) TestEqualAndOrder() {
	c := inferred(abilityEquality)
	three, threePointZero := newAtom("3"), newAtom("3.0")
	s.True(c.equal(cmpNumber, &three, &threePointZero))
	s.False(c.equal(cmpText, &three, &threePointZero))

	upper, lower := newAtom("Finance"), newAtom("finance")
	s.False(c.equal(cmpText, &upper, &lower))
	c.ci = true
	s.True(c.equal(cmpText, &upper, &lower))
	s.Equal("finance", c.textOf(&upper))

	t1, t2 := newAtom("2026-01-05"), newAtom("2026-01-05T00:00:00Z")
	s.True(c.equal(cmpInstant, &t1, &t2))
	d1, d2 := newAtom("PT60M"), newAtom("PT1H")
	s.True(c.equal(cmpDuration, &d1, &d2))
	yes := newAtom("true")
	s.True(c.equal(cmpBoolean, &yes, &yes))
	s.Equal(-1, c.order(cmpDuration, &newAtoms([]string{"P1D"})[0], &newAtoms([]string{"P2D"})[0]))
	s.Equal(1, c.order(cmpDuration, &newAtoms([]string{"P100Y"})[0], &newAtoms([]string{"P1D"})[0]))
	s.Equal(0, c.order(cmpText, &upper, &lower))
}

func (s *ComparatorTestSuite) TestRegistryHelpers() {
	s.Equal(cmpNumber, comparatorByName(ComparatorNumber))
	s.Equal(cmpNone, comparatorByName("scale"))
	s.Equal(cmpNone, comparatorByName(""))
	s.Equal(cmpNone, comparatorByName("currency"))
	s.Equal(ComparatorText, cmpText.displayName())
	s.Equal(ComparatorName(""), cmpNone.displayName())
	s.False(cmpNone.offers(abilityEquality))
	s.Equal(maskOf(cmpText), inferableWith(abilityText))
	s.Equal(maskOf(cmpInstant)|maskOf(cmpDuration)|maskOf(cmpNumber), inferableWith(abilityOrdering))
}

func (s *ComparatorTestSuite) TestMatchText() {
	s.True(matchText(opStartsWith, "alice@example.com", "alice"))
	s.True(matchText(opEndsWith, "alice@example.com", "@example.com"))
	s.True(matchText(opContains, "alice@example.com", "@"))
	s.False(matchText(opEndsWith, "alice@example.com.evil.test", "@example.com"))
}
