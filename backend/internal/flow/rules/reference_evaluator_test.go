// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
)

// referenceEvaluator interprets a parsed decision directly, written from the specification alone. It
// shares no comparison or evaluation code with the compiled evaluator, does not short-circuit, and
// does not reorder anything, so the two can be checked against each other.
type referenceEvaluator struct {
	catalog map[string]SignalSpec
	states  map[string]state
	now     time.Time
	leaves  map[string]Truth
	rules   []Truth
}

// referenceOutcome is the decision the reference evaluator reaches.
type referenceOutcome struct {
	selectedBy SelectedBy
	ruleID     string
	nextNode   string
}

var (
	refNumber   = regexp.MustCompile(`^[+-]?[0-9]+(\.[0-9]+)?(?:[eE]([+-]?[0-9]+))?$`)
	refDate     = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)
	refDuration = regexp.MustCompile(`^P(?:([0-9]{1,9})Y)?(?:([0-9]{1,9})M)?(?:([0-9]{1,9})W)?(?:([0-9]{1,9})D)?` +
		`(?:T(?:([0-9]{1,9})H)?(?:([0-9]{1,9})M)?(?:([0-9]{1,9})S)?)?$`)
)

// refKinds are the inferable ways of reading a value, in the order the specification tries them.
var refKinds = []ComparatorName{ComparatorInstant, ComparatorDuration, ComparatorNumber, ComparatorBoolean,
	ComparatorText}

// decide applies the FIRST hit policy to the decision.
func (r *referenceEvaluator) decide(d *Decision) referenceOutcome {
	r.leaves = map[string]Truth{}
	truths := make([]Truth, len(d.Rules))
	for i := range d.Rules {
		truths[i] = r.truth(d.Rules[i].When, "rules["+strconv.Itoa(i)+"].when")
	}
	r.rules = truths
	for i, t := range truths {
		switch t {
		case TruthTrue:
			return referenceOutcome{SelectedByRule, d.Rules[i].ID, d.Rules[i].NextNode}
		case TruthUnknown:
			return referenceOutcome{SelectedByUnknown, d.Rules[i].ID, d.Unknown.NextNode}
		}
	}
	return referenceOutcome{SelectedByDefault, "", d.Default.NextNode}
}

// truth evaluates a condition with Kleene's three-valued logic, recording every leaf by path.
func (r *referenceEvaluator) truth(p *Predicate, path string) Truth {
	switch p.Op {
	case opAll, opAny:
		results := make([]Truth, len(p.Of))
		for i, child := range p.Of {
			results[i] = r.truth(child, path+".of["+strconv.Itoa(i)+"]")
		}
		return refCombine(p.Op, results)
	case opNot:
		switch r.truth(p.Of[0], path+".of") {
		case TruthTrue:
			return TruthFalse
		case TruthFalse:
			return TruthTrue
		}
		return TruthUnknown
	}
	t := r.leafTruth(p)
	r.leaves[path] = t
	return t
}

// refCombine combines group results: for all, any false is false, else any unknown is unknown; any
// is the dual.
func refCombine(op string, results []Truth) Truth {
	decisive, opposite := TruthFalse, TruthTrue
	if op == opAny {
		decisive, opposite = TruthTrue, TruthFalse
	}
	sawUnknown := false
	for _, t := range results {
		if t == decisive {
			return decisive
		}
		if t == TruthUnknown {
			sawUnknown = true
		}
	}
	if sawUnknown {
		return TruthUnknown
	}
	return opposite
}

// leafTruth evaluates one leaf.
func (r *referenceEvaluator) leafTruth(p *Predicate) Truth {
	st, fetched := r.states[p.Signal]
	switch p.Op {
	case opExists:
		switch {
		case !fetched || st.unresolved:
			return TruthUnknown
		case st.absent:
			return TruthFalse
		}
		return TruthTrue
	case opIsEmpty:
		switch {
		case !fetched || st.unresolved:
			return TruthUnknown
		case st.absent:
			return TruthTrue
		}
		for _, v := range st.values {
			if strings.TrimSpace(v) != "" {
				return TruthFalse
			}
		}
		return TruthTrue
	}
	if !fetched || st.unresolved || st.absent {
		return TruthUnknown
	}
	right := []string{}
	if p.Value != nil {
		right = p.Value.Atoms()
	}
	if p.Ref != "" {
		ref, refFetched := r.states[p.Ref]
		if !refFetched || ref.unresolved || ref.absent {
			return TruthUnknown
		}
		right = ref.values
	}
	return r.quantify(p, st.values, right)
}

// quantify applies the leaf to every left value: some by default, every when asked.
func (r *referenceEvaluator) quantify(p *Predicate, left, right []string) Truth {
	if p.Every && len(left) == 0 {
		return TruthUnknown
	}
	results := make([]Truth, len(left))
	for i, a := range left {
		pairs := make([]Truth, len(right), len(right)+1)
		for j, b := range right {
			pairs[j] = r.pair(p, a, b)
		}
		if p.Op == opOlderThan {
			pairs = []Truth{r.older(p, a, right[0])}
		}
		results[i] = refCombine(opAny, append(pairs, TruthFalse))
	}
	if p.Every {
		return refCombine(opAll, append(results, TruthTrue))
	}
	return refCombine(opAny, append(results, TruthFalse))
}

// pair compares one left value with one right value.
func (r *referenceEvaluator) pair(p *Predicate, a, b string) Truth {
	kind, ok := r.kindFor(p, a, b)
	if !ok {
		return TruthUnknown
	}
	switch p.Op {
	case opEq:
		return refTruth(r.compare(p, kind, a, b) == 0)
	case opGt:
		return refTruth(r.compare(p, kind, a, b) > 0)
	case opGte:
		return refTruth(r.compare(p, kind, a, b) >= 0)
	}
	if p.CI {
		a, b = strings.ToLower(a), strings.ToLower(b)
	}
	switch p.Op {
	case opStartsWith:
		return refTruth(strings.HasPrefix(a, b))
	case opEndsWith:
		return refTruth(strings.HasSuffix(a, b))
	}
	return refTruth(strings.Contains(a, b))
}

// older decides olderThan for one left value: the instant plus the duration is before now. Calendar
// units roll over in the UTC calendar, so a date past the end of a month lands in the next one.
func (r *referenceEvaluator) older(p *Predicate, a, period string) Truth {
	declared := r.catalog[p.Signal].Comparator
	if declared != "" && declared != ComparatorInstant {
		return TruthUnknown
	}
	t, isInstant := refInstant(a)
	if !isInstant || !refIsDuration(period) {
		return TruthUnknown
	}
	n := refDurationParts(period)
	t = t.UTC()
	end := time.Date(t.Year()+int(n[0]), t.Month()+time.Month(n[1]), t.Day()+int(n[2]*7+n[3]), t.Hour()+int(n[4]),
		t.Minute()+int(n[5]), t.Second()+int(n[6]), t.Nanosecond(), time.UTC)
	return refTruth(end.Before(r.now))
}

// kindFor chooses how to read a pair: the signal's declared comparator, text for equality, or the first
// inferable one that reads both values and can answer the operator.
func (r *referenceEvaluator) kindFor(p *Predicate, a, b string) (ComparatorName, bool) {
	declared := r.catalog[p.Signal].Comparator
	if declared != "" {
		if !r.canCompare(p.Op, declared, a, b) {
			return "", false
		}
		return declared, true
	}
	if p.Op == opEq {
		return ComparatorText, true
	}
	for _, kind := range refKinds {
		if r.canCompare(p.Op, kind, a, b) {
			return kind, true
		}
	}
	return "", false
}

// canCompare reports whether a way of reading values reads both values and can answer the operator for
// them. Durations order only when both use only years and months, or both use none of them.
func (r *referenceEvaluator) canCompare(op string, kind ComparatorName, a, b string) bool {
	if !refCanAnswer(op, kind) || !r.reads(kind, a) || !r.reads(kind, b) {
		return false
	}
	if kind == ComparatorDuration && op != opEq {
		ka, kb := refDurationKind(a), refDurationKind(b)
		return ka == kb && ka != "mixed"
	}
	return true
}

// refCanAnswer reports whether a way of reading values can answer an operator.
func refCanAnswer(op string, kind ComparatorName) bool {
	switch op {
	case opEq:
		return true
	case opGt, opGte:
		return kind != ComparatorText && kind != ComparatorBoolean
	}
	return kind == ComparatorText
}

// reads reports whether a value can be read in the given way.
func (r *referenceEvaluator) reads(kind ComparatorName, v string) bool {
	switch kind {
	case ComparatorNumber:
		m := refNumber.FindStringSubmatch(v)
		if m == nil {
			return false
		}
		exponent, err := strconv.Atoi(m[2])
		return m[2] == "" || (err == nil && exponent >= -400 && exponent <= 400)
	case ComparatorInstant:
		_, ok := refInstant(v)
		return ok
	case ComparatorDuration:
		return refIsDuration(v)
	case ComparatorBoolean:
		return v == "true" || v == "false"
	}
	return true
}

// compare orders two values read in the given way.
func (r *referenceEvaluator) compare(p *Predicate, kind ComparatorName, a, b string) int {
	switch kind {
	case ComparatorNumber:
		x, _ := new(big.Rat).SetString(a)
		y, _ := new(big.Rat).SetString(b)
		return x.Cmp(y)
	case ComparatorInstant:
		x, _ := refInstant(a)
		y, _ := refInstant(b)
		return x.Compare(y)
	case ComparatorDuration:
		x, y := refDurationParts(a), refDurationParts(b)
		if c := refCompareInt(x[0]*12+x[1], y[0]*12+y[1]); c != 0 {
			return c
		}
		return refCompareInt(refExactSeconds(x), refExactSeconds(y))
	case ComparatorText:
		if p.CI {
			a, b = strings.ToLower(a), strings.ToLower(b)
		}
	}
	if a == b {
		return 0
	}
	return 1
}

// refInstant reads a date or an RFC 3339 timestamp with a zone.
func refInstant(v string) (time.Time, bool) {
	if refDate.MatchString(v) {
		t, err := time.Parse("2006-01-02", v)
		return t, err == nil
	}
	if !strings.Contains(v, "T") {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, v)
	return t, err == nil
}

// refIsDuration reports whether v is an ISO 8601 duration with at least one component.
func refIsDuration(v string) bool {
	m := refDuration.FindStringSubmatch(v)
	if m == nil || strings.HasSuffix(v, "T") {
		return false
	}
	for _, part := range m[1:] {
		if part != "" {
			return true
		}
	}
	return false
}

// refDurationParts returns the years, months, weeks, days, hours, minutes and seconds of a duration.
func refDurationParts(v string) [7]int64 {
	m := refDuration.FindStringSubmatch(v)
	var parts [7]int64
	for i := range parts {
		parts[i], _ = strconv.ParseInt(m[i+1], 10, 64)
	}
	return parts
}

// refExactSeconds is the length in seconds of the weeks, days, hours, minutes and seconds of a
// duration.
func refExactSeconds(parts [7]int64) int64 {
	return (parts[2]*7+parts[3])*86400 + parts[4]*3600 + parts[5]*60 + parts[6]
}

// refDurationKind is calendar when a duration has only years and months, exact when it has neither,
// and mixed otherwise.
func refDurationKind(v string) string {
	m := refDuration.FindStringSubmatch(v)
	calendar := m[1] != "" || m[2] != ""
	exact := strings.Join(m[3:], "") != ""
	switch {
	case calendar && exact:
		return "mixed"
	case calendar:
		return "calendar"
	}
	return "exact"
}

// refCompareInt compares two integers.
func refCompareInt(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// refTruth converts a boolean to a truth value.
func refTruth(b bool) Truth {
	if b {
		return TruthTrue
	}
	return TruthFalse
}

type ReferenceEvaluatorTestSuite struct {
	suite.Suite
}

func TestReferenceEvaluatorTestSuite(t *testing.T) {
	suite.Run(t, new(ReferenceEvaluatorTestSuite))
}

func (s *ReferenceEvaluatorTestSuite) TestDecidesTheRunningExample() {
	d, diagnostics := Initialize().Parse([]byte(accessCheck))
	s.Require().Empty(diagnostics)
	r := &referenceEvaluator{catalog: testSignals(), now: testNow, states: map[string]state{
		"user.groups": vals("treasury"), "request.network": vals("public"), "external.age": vals("30"),
	}}

	s.Equal(referenceOutcome{SelectedByRule, "privileged", "mfa_prompt"}, r.decide(d))
	s.Equal(TruthTrue, r.leaves["rules[0].when.of[0]"])
	s.Equal(TruthTrue, r.leaves["rules[1].when.of"])
}

func (s *ReferenceEvaluatorTestSuite) TestReadsValuesAsTheSpecificationSays() {
	r := &referenceEvaluator{catalog: testSignals()}

	s.True(r.reads(ComparatorNumber, "3.50"))
	s.True(r.reads(ComparatorNumber, "1e3"))
	s.True(r.reads(ComparatorNumber, "+4"))
	s.False(r.reads(ComparatorNumber, "1e401"))
	s.False(r.reads(ComparatorNumber, ".5"))
	s.True(r.reads(ComparatorInstant, "2026-01-05T10:00:00+05:30"))
	s.False(r.reads(ComparatorInstant, "2026-01-05T10:00:00"))
	s.True(r.reads(ComparatorDuration, "P1Y2M3DT4H"))
	s.False(r.reads(ComparatorDuration, "P"))
	s.False(r.reads(ComparatorDuration, "P1DT"))
	s.Equal(int64(90061), refExactSeconds(refDurationParts("P1DT1H1M1S")))
	s.Equal("calendar", refDurationKind("P1Y2M"))
	s.Equal("exact", refDurationKind("P2WT1S"))
	s.Equal("mixed", refDurationKind("P1M2D"))
}
