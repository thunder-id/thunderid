// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package rules

import "strings"

// comparatorID identifies a comparator. The order of the constants only numbers them: the order in
// which comparators are inferred is inferenceOrder.
type comparatorID uint8

// Comparators.
const (
	cmpInstant comparatorID = iota
	cmpDuration
	cmpNumber
	cmpBoolean
	cmpText
	cmpNone
)

// inferenceOrder is the order in which comparators are tried for a signal that declares none: two
// values are compared by the first comparator in this list that can read both. It is part of the rule
// language, so changing it changes results. Equality does not infer a comparator: see inferredFor. A
// comparator that is not in the list is used only when a signal declares it.
var inferenceOrder = [...]comparatorID{cmpInstant, cmpDuration, cmpNumber, cmpBoolean, cmpText}

// comparatorMask is a set of comparators, one bit each. It says which comparators can read a value,
// not which one is preferred.
type comparatorMask uint8

// ability is what an operator needs a comparator to do.
type ability uint8

// Abilities.
const (
	abilityEquality ability = 1 << iota
	abilityOrdering
	abilityText
)

// comparatorInfo describes one comparator.
type comparatorInfo struct {
	name      ComparatorName
	abilities ability
}

// comparators describes every comparator, indexed by comparatorID.
var comparators = [...]comparatorInfo{
	cmpInstant:  {ComparatorInstant, abilityEquality | abilityOrdering},
	cmpDuration: {ComparatorDuration, abilityEquality | abilityOrdering},
	cmpNumber:   {ComparatorNumber, abilityEquality | abilityOrdering},
	cmpBoolean:  {ComparatorBoolean, abilityEquality},
	cmpText:     {ComparatorText, abilityEquality | abilityText},
}

// maskOf returns the mask holding one comparator.
func maskOf(c comparatorID) comparatorMask {
	return 1 << c
}

// inferableWith returns the comparators of the inference order that offer the ability.
func inferableWith(need ability) comparatorMask {
	var m comparatorMask
	for _, c := range inferenceOrder {
		if c.offers(need) {
			m |= maskOf(c)
		}
	}
	return m
}

// inferredFor returns the comparators that may be inferred for an operator with the given need, on a
// signal that declares no comparator. Equality compares text: values that look like numbers in sign-in
// flows are mostly identifiers, so "00123" eq "123" is false. Operators that order values infer a
// comparator from the inference order.
func inferredFor(need ability) comparatorMask {
	if need == abilityEquality {
		return maskOf(cmpText)
	}
	return inferableWith(need)
}

// infer returns the first comparator of the inference order that the mask holds, or cmpNone.
func infer(m comparatorMask) comparatorID {
	for _, c := range inferenceOrder {
		if m&maskOf(c) != 0 {
			return c
		}
	}
	return cmpNone
}

// inferenceRank returns the position of a comparator in the inference order, counting from 1, or 0
// when it is not inferred.
func inferenceRank(c comparatorID) int {
	for i, candidate := range inferenceOrder {
		if candidate == c {
			return i + 1
		}
	}
	return 0
}

// comparatorByName returns the comparator with the given name, or cmpNone.
func comparatorByName(name ComparatorName) comparatorID {
	for c, info := range comparators {
		if info.name == name {
			return comparatorID(c)
		}
	}
	return cmpNone
}

// offers reports whether the comparator offers the ability.
func (c comparatorID) offers(need ability) bool {
	return c < cmpNone && comparators[c].abilities&need == need
}

// displayName returns the comparator's name, or an empty name for cmpNone.
func (c comparatorID) displayName() ComparatorName {
	if c >= cmpNone {
		return ""
	}
	return comparators[c].name
}

// comparison is how one leaf reads its values: a declared comparator, or inference among those that
// offer the ability its operator needs.
type comparison struct {
	pinned  comparatorID
	allowed comparatorMask
	need    ability
	ci      bool
}

// pick returns the comparator for one pair of values, or cmpNone when no comparator can compare them.
// Durations of different kinds, or that mix calendar and exact units, cannot be ordered.
func (c *comparison) pick(a, b *atom) comparatorID {
	id := c.pinned
	if id == cmpNone {
		id = infer(a.classes & b.classes & c.allowed)
		if id == cmpNone {
			return cmpNone
		}
	} else if !id.offers(c.need) || a.classes&b.classes&maskOf(id) == 0 {
		return cmpNone
	}
	if id == cmpDuration && c.need&abilityOrdering != 0 && !a.period.orderableWith(b.period) {
		return cmpNone
	}
	return id
}

// recognizes reports whether the declared comparator can read the atom. Without a declared
// comparator, every atom is readable.
func (c *comparison) recognizes(a *atom) bool {
	return c.pinned == cmpNone || a.classes&maskOf(c.pinned) != 0
}

// equal reports whether two atoms are equal under the comparator.
func (c *comparison) equal(cmp comparatorID, a, b *atom) bool {
	switch cmp {
	case cmpText:
		if c.ci {
			return a.lower == b.lower
		}
		return a.text == b.text
	case cmpBoolean:
		return a.text == b.text
	}
	return c.order(cmp, a, b) == 0
}

// order returns -1, 0 or 1 as a is before, equal to or after b under an ordering comparator.
func (c *comparison) order(id comparatorID, a, b *atom) int {
	switch id {
	case cmpNumber:
		return compareDecimal(a.number, b.number)
	case cmpInstant:
		return a.instant.Compare(b.instant)
	case cmpDuration:
		return a.period.compare(b.period)
	}
	return 0
}

// textOf returns the text the atom is matched by, folded when the comparison ignores case.
func (c *comparison) textOf(a *atom) string {
	if c.ci {
		return a.lower
	}
	return a.text
}

// matchText applies a text operator to two strings.
func matchText(op, s, sub string) bool {
	switch op {
	case opStartsWith:
		return strings.HasPrefix(s, sub)
	case opEndsWith:
		return strings.HasSuffix(s, sub)
	}
	return strings.Contains(s, sub)
}
