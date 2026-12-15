// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package sharing

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	oupkg "github.com/thunder-id/thunderid/internal/ou"
	"github.com/thunder-id/thunderid/internal/system/cache"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/resourcedependency"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/tests/mocks/cachemock"
	"github.com/thunder-id/thunderid/tests/mocks/oumock"
	"github.com/thunder-id/thunderid/tests/mocks/sysauthzmock"
	"github.com/thunder-id/thunderid/tests/mocks/transactionmock"
)

const (
	testType = ResourceType("role")
	// fieldlessType declares no overlay field. Sharing it grants the right to be named and nothing
	// else, which is the whole of what sharing means for a resource whose configuration is global
	// rather than per-organization-unit state layered on a shared definition.
	fieldlessType = ResourceType("fieldless")
	// editableOnlyType declares one field a policy may only switch on or off.
	editableOnlyType = ResourceType("editable-only")
	testResource     = "resource-1"
	ownerOU          = "owner-ou"
	rootOU           = "root-ou"
	childOU          = "child-ou"
	grandOU          = "grand-ou"
	otherOU          = "other-ou"
	// nestedOwnerOU owns a resource while sitting inside a tree, which is the case the cross-tree
	// restriction exists for.
	nestedOwnerOU = "nested-owner-ou"
	greatOU       = "great-ou"
	// declaredID is the id a declaration carries, the way a declared role carries its own. The
	// same value is reused when a test re-applies the file, which is what makes that an upsert.
	declaredID = "01900000-0000-7000-8000-0000000000d1"
)

// fieldlessDeclaration is a resource type that declares no field. It brings the two required
// capabilities and nothing more: with no field to name, there is no delimiter to resolve, no member
// to validate and no per-organization-unit state to clean up when visibility goes.
type fieldlessDeclaration struct{}

func (d *fieldlessDeclaration) ResourceType() ResourceType { return fieldlessType }
func (d *fieldlessDeclaration) Fields() []FieldDeclaration { return nil }
func (d *fieldlessDeclaration) OwningOUID(
	_ context.Context, _ string,
) (string, *tidcommon.ServiceError) {
	return ownerOU, nil
}

// editableOnlyDeclaration is a resource type whose one field a policy may only switch on or off.
type editableOnlyDeclaration struct{}

func (d *editableOnlyDeclaration) ResourceType() ResourceType { return editableOnlyType }
func (d *editableOnlyDeclaration) Fields() []FieldDeclaration {
	return []FieldDeclaration{{
		Key: "assignments", Kind: FieldReferenceSet, EditableOnly: true,
		Default: &OverlayRule{Editable: true},
	}}
}
func (d *editableOnlyDeclaration) OwningOUID(
	_ context.Context, _ string,
) (string, *tidcommon.ServiceError) {
	return ownerOU, nil
}

// storeState is the in-memory state behind the generated store mock. The mock supplies the
// interface, so a change to sharingPolicyStoreInterface breaks compilation here rather than going
// unnoticed; this type supplies the behavior, because the service's orchestration is what the
// tests exercise and a create followed by a read has to give the policy back.
type storeState struct {
	policies map[string]Policy
	// order is the fake's CREATED_AT: the ids in the order they were inserted. A map alone gives
	// reads a random order, which a paginated listing cannot be tested against.
	order    []string
	values   map[string]map[string][]string
	failNext error
	// failDelete makes DeleteOverlayValue fail.
	failDelete error
	// failList makes ListOverlayValuesForOU fail.
	failList error
	// beforeCreate runs at the start of CreatePolicy, so a test can simulate another writer
	// committing in the window between the pre-flight check and this insert.
	beforeCreate func()
	// replaced records the id of every policy whose contents were rewritten, so a test can assert
	// that an edit left one alone. A write followed by a delete looks the same from the outside as
	// no write at all, so the write itself is what has to be observed.
	replaced []string
}

// mustMockStore is newMockStore for the tests that build their own service and never touch the
// state directly.
func mustMockStore(t interface {
	mock.TestingT
	Cleanup(func())
}) *sharingPolicyStoreInterfaceMock {
	m, _ := newMockStore(t)
	return m
}

// newStoreState returns empty store state.
func newStoreState() *storeState {
	return &storeState{policies: map[string]Policy{}, values: map[string]map[string][]string{}}
}

// newMockStore returns a generated store mock backed by fresh state, along with that state so a
// test can seed it or inject a failure. Every method is wired as Maybe, since no test needs every
// one of them and an unused one is not a failure.
func newMockStore(t interface {
	mock.TestingT
	Cleanup(func())
}) (*sharingPolicyStoreInterfaceMock, *storeState) {
	st := newStoreState()
	m := newSharingPolicyStoreInterfaceMock(t)
	e := m.EXPECT()
	a := mock.Anything
	e.CreatePolicy(a, a).RunAndReturn(st.CreatePolicy).Maybe()
	e.GetPolicy(a, a).RunAndReturn(st.GetPolicy).Maybe()
	e.GetPolicyByInitiator(a, a, a, a).RunAndReturn(st.GetPolicyByInitiator).Maybe()
	e.ListPoliciesForResource(a, a, a, a, a).RunAndReturn(st.ListPoliciesForResource).Maybe()
	e.ListAllPoliciesForResource(a, a, a).RunAndReturn(st.ListAllPoliciesForResource).Maybe()
	e.ListPoliciesIssuedBy(a, a).RunAndReturn(st.ListPoliciesIssuedBy).Maybe()
	e.CountPoliciesForResource(a, a, a).RunAndReturn(st.CountPoliciesForResource).Maybe()
	e.ListPoliciesRelevantToChain(a, a, a, a).RunAndReturn(st.ListPoliciesRelevantToChain).Maybe()
	e.ReplacePolicyContents(a, a, a).RunAndReturn(st.ReplacePolicyContents).Maybe()
	e.DeletePolicy(a, a).RunAndReturn(st.DeletePolicy).Maybe()
	e.GetOverlayValues(a, a, a, a).RunAndReturn(st.GetOverlayValues).Maybe()
	e.ListOverlayValuesForResource(a, a, a).RunAndReturn(st.ListOverlayValuesForResource).Maybe()
	e.ListOverlayValuesForOU(a, a, a).RunAndReturn(st.ListOverlayValuesForOU).Maybe()
	e.SetOverlayValue(a, a, a, a, a, a).RunAndReturn(st.SetOverlayValue).Maybe()
	e.DeleteOverlayValue(a, a, a, a, a).RunAndReturn(st.DeleteOverlayValue).Maybe()
	e.DeleteOverlayValuesForOU(a, a, a, a).RunAndReturn(st.DeleteOverlayValuesForOU).Maybe()
	e.DeleteField(a, a, a, a).RunAndReturn(st.DeleteField).Maybe()
	return m, st
}

// CreatePolicy records a policy, honoring the beforeCreate and failNext hooks a test may set.
// asStored mirrors what a read from the database gives back. hydrate only ever appends rule rows,
// so a policy that stores none comes back with Rules still nil rather than an empty slice, and a
// fake that kept the empty slice would hide every nil-versus-empty difference from the tests.
func asStored(p Policy) Policy {
	if len(p.Rules) == 0 {
		p.Rules = nil
	}
	return p
}

func (f *storeState) CreatePolicy(_ context.Context, p Policy) error {
	if f.beforeCreate != nil {
		f.beforeCreate()
	}
	if f.failNext != nil {
		err := f.failNext
		f.failNext = nil
		return err
	}
	if _, existing := f.policies[p.ID]; !existing {
		f.order = append(f.order, p.ID)
	}
	f.policies[p.ID] = asStored(p)
	return nil
}

// GetPolicy returns one policy by id.
func (f *storeState) GetPolicy(_ context.Context, id string) (Policy, error) {
	p, ok := f.policies[id]
	if !ok {
		return Policy{}, errPolicyNotFound
	}
	return p, nil
}

// GetPolicyByInitiator returns the one policy an organization unit holds for a resource.
func (f *storeState) GetPolicyByInitiator(
	_ context.Context, rt ResourceType, resourceID, initiatingOUID string,
) (Policy, error) {
	for _, p := range f.policies {
		if p.ResourceType == rt && p.ResourceID == resourceID && p.InitiatingOUID == initiatingOUID {
			return p, nil
		}
	}
	return Policy{}, errPolicyNotFound
}

// ListAllPoliciesForResource returns the whole ordered set, as the unbounded query does.
func (f *storeState) ListAllPoliciesForResource(
	_ context.Context, rt ResourceType, resourceID string,
) ([]Policy, error) {
	if f.failNext != nil {
		err := f.failNext
		f.failNext = nil
		return nil, err
	}
	return f.forResource(rt, resourceID), nil
}

// ListPoliciesIssuedBy returns every policy one organization unit issued, in creation order.
func (f *storeState) ListPoliciesIssuedBy(_ context.Context, ouID string) ([]Policy, error) {
	if f.failNext != nil {
		err := f.failNext
		f.failNext = nil
		return nil, err
	}
	out := []Policy{}
	for _, id := range f.order {
		if p, ok := f.policies[id]; ok && p.InitiatingOUID == ouID {
			out = append(out, p)
		}
	}
	return out, nil
}

// ListPoliciesForResource cuts a page from the ordered set, which is what LIMIT and OFFSET do to
// the query's ORDER BY.
func (f *storeState) ListPoliciesForResource(
	_ context.Context, rt ResourceType, resourceID string, limit, offset int,
) ([]Policy, error) {
	if f.failNext != nil {
		err := f.failNext
		f.failNext = nil
		return nil, err
	}
	all := f.forResource(rt, resourceID)
	if offset >= len(all) {
		return nil, nil
	}
	return all[offset:min(offset+limit, len(all))], nil
}

// CountPoliciesForResource mirrors the COUNT the database answers with.
func (f *storeState) CountPoliciesForResource(
	_ context.Context, rt ResourceType, resourceID string,
) (int, error) {
	if f.failNext != nil {
		err := f.failNext
		f.failNext = nil
		return 0, err
	}
	return len(f.forResource(rt, resourceID)), nil
}

// forResource returns a resource's policies in insertion order, as ORDER BY CREATED_AT, ID does.
func (f *storeState) forResource(rt ResourceType, resourceID string) []Policy {
	out := make([]Policy, 0, len(f.policies))
	for _, id := range f.order {
		if p := f.policies[id]; p.ResourceType == rt && p.ResourceID == resourceID {
			out = append(out, p)
		}
	}
	return out
}

// ListPoliciesRelevantToChain mirrors the SQL predicate rather than returning everything, so a test
// that depends on the narrowed fetch being correct actually exercises it. A policy reaches the
// chain through a deployment-wide grant or through a grant anchored on one of its members; whether it
// really covers the asking unit is decided by the engine afterwards, exactly as in the database.
func (f *storeState) ListPoliciesRelevantToChain(
	_ context.Context, rt ResourceType, resourceID string, chainOUIDs []string,
) ([]Policy, error) {
	inChain := make(map[string]struct{}, len(chainOUIDs))
	for _, id := range chainOUIDs {
		inChain[id] = struct{}{}
	}

	out := make([]Policy, 0, len(f.policies))
	for _, p := range f.policies {
		if p.ResourceType != rt {
			continue
		}
		if resourceID != "" && p.ResourceID != resourceID {
			continue
		}
		for _, g := range p.grants() {
			_, anchored := inChain[g.ouID]
			if g.scope == scopeAllOUs || g.scope == scopeAllRoots || anchored {
				out = append(out, p)
				break
			}
		}
	}
	return out, nil
}

// ReplacePolicyContents rewrites a policy, refusing the write when the expected version is stale.
func (f *storeState) ReplacePolicyContents(_ context.Context, p Policy, expectedVersion int) error {
	current, ok := f.policies[p.ID]
	if !ok || current.Version != expectedVersion {
		return errPolicyNotFound
	}
	f.replaced = append(f.replaced, p.ID)
	p.Version = current.Version + 1
	f.policies[p.ID] = asStored(p)
	return nil
}

// DeletePolicy removes a policy.
func (f *storeState) DeletePolicy(_ context.Context, id string) error {
	// No cascade: PARENT_POLICY_ID carries no foreign key, so dependent policies are removed by the
	// service rather than by the database.
	delete(f.policies, id)
	f.order = slices.DeleteFunc(f.order, func(existing string) bool { return existing == id })
	return nil
}

// GetOverlayValues returns one organization unit's own values for a resource, by field.
func (f *storeState) GetOverlayValues(
	_ context.Context, rt ResourceType, resourceID, ouID string,
) (map[string][]string, error) {
	return f.values[string(rt)+resourceID+ouID], nil
}

// ListOverlayValuesForResource returns the values every organization unit holds for a resource.
func (f *storeState) ListOverlayValuesForResource(
	_ context.Context, rt ResourceType, resourceID string,
) (map[string]map[string][]string, error) {
	prefix := string(rt) + resourceID
	out := map[string]map[string][]string{}
	for key, values := range f.values {
		if ouID, ok := strings.CutPrefix(key, prefix); ok && ouID != "" {
			out[ouID] = values
		}
	}
	return out, nil
}

// ListOverlayValuesForOU returns the values one organization unit holds for the resources of a type.
func (f *storeState) ListOverlayValuesForOU(
	_ context.Context, rt ResourceType, ouID string,
) ([]OverlayValueEntry, error) {
	if f.failList != nil {
		return nil, f.failList
	}
	var out []OverlayValueEntry
	for key, values := range f.values {
		rest, ok := strings.CutPrefix(key, string(rt))
		if !ok {
			continue
		}
		resourceID, ok := strings.CutSuffix(rest, ouID)
		if !ok || resourceID == "" {
			continue
		}
		for field, value := range values {
			out = append(out, OverlayValueEntry{ResourceID: resourceID, FieldKey: field, Value: value})
		}
	}
	return out, nil
}

// SetOverlayValue records one organization unit's value for one field.
func (f *storeState) SetOverlayValue(
	_ context.Context, rt ResourceType, resourceID, ouID, fieldKey string, value []string,
) error {
	key := string(rt) + resourceID + ouID
	if f.values[key] == nil {
		f.values[key] = map[string][]string{}
	}
	f.values[key][fieldKey] = value
	return nil
}

// DeleteOverlayValue removes one organization unit's value for one field.
func (f *storeState) DeleteOverlayValue(
	_ context.Context, rt ResourceType, resourceID, ouID, fieldKey string,
) error {
	if f.failDelete != nil {
		return f.failDelete
	}
	delete(f.values[string(rt)+resourceID+ouID], fieldKey)
	return nil
}

// DeleteOverlayValuesForOU removes every value one organization unit holds for a resource.
func (f *storeState) DeleteOverlayValuesForOU(
	_ context.Context, rt ResourceType, resourceID, ouID string,
) error {
	delete(f.values, string(rt)+resourceID+ouID)
	return nil
}

// DeleteField removes the rule each policy of a resource states for one field, and the value every unit holds for it.
func (f *storeState) DeleteField(_ context.Context, rt ResourceType, resourceID, fieldKey string) error {
	for key, values := range f.values {
		if strings.HasPrefix(key, string(rt)+resourceID) {
			delete(values, fieldKey)
		}
	}
	for id, policy := range f.policies {
		if policy.ResourceType != rt || policy.ResourceID != resourceID {
			continue
		}
		kept := make([]StoredRule, 0, len(policy.Rules))
		for _, rule := range policy.Rules {
			if rule.FieldKey != fieldKey {
				kept = append(kept, rule)
			}
		}
		policy.Rules = kept
		f.policies[id] = policy
	}
	return nil
}

// cleanerDeclaration keeps its organization units' values somewhere of its own, which is what
// OverlayCleaner exists for, and records what it was asked to delete. answer, when set, is what it
// returns for a unit.
type cleanerDeclaration struct {
	testDeclaration
	cleaned []string
	answer  func(ouID string) error
}

// The test cleaner and write hooks must keep implementing their interfaces, which are only found by type assertion.
var (
	_ OverlayCleaner   = (*cleanerDeclaration)(nil)
	_ PolicyWriteHooks = (*writeHookDeclaration)(nil)
)

// DeleteOverlayValues makes the declaration an OverlayCleaner.
func (d *cleanerDeclaration) DeleteOverlayValues(_ context.Context, _, ouID string) ([]string, error) {
	d.cleaned = append(d.cleaned, ouID)
	if d.answer == nil {
		return nil, nil
	}
	return nil, d.answer(ouID)
}

// unresolvedOwnerDeclaration resolves no owner until resolvable is set, which is the window the
// ownership-before-cache ordering exists to survive.
type unresolvedOwnerDeclaration struct {
	testDeclaration
	resolvable bool
}

// OwningOUID reports the owner as unknown until the resource type can answer.
func (d *unresolvedOwnerDeclaration) OwningOUID(
	_ context.Context, _ string,
) (string, *tidcommon.ServiceError) {
	if !d.resolvable {
		return "", nil
	}
	return ownerOU, nil
}

// ouTree is the fixed hierarchy behind the generated resolver mocks. The mocks supply the two
// interfaces, so a change to either breaks compilation here; this supplies the behavior, because
// the service walks the same tree upwards and downwards and the two directions have to agree.
type ouTree struct{ ancestors map[string][]string }

// GetAncestorOUIDs returns the fixed ancestor chain for an organization unit. An organization unit
// the tree does not hold answers the way the real resolver does, with a not-found error, so a test
// cannot pass on a walk the real one would have stopped.
func (f *ouTree) GetAncestorOUIDs(_ context.Context, ouID string) ([]string, *tidcommon.ServiceError) {
	chain, known := f.ancestors[ouID]
	if !known {
		return nil, &oupkg.ErrorOrganizationUnitNotFound
	}
	return chain, nil
}

// IsAncestor reports whether one organization unit sits above another in the fixed tree.
func (f *ouTree) IsAncestor(
	_ context.Context, ancestorOUID, descendantOUID string,
) (bool, *tidcommon.ServiceError) {
	for _, id := range f.ancestors[descendantOUID] {
		if id == ancestorOUID {
			return true, nil
		}
	}
	return false, nil
}

// DescendantOUIDs and AllOUIDs answer the enumerator half, deriving the downward view by
// inverting the same ancestor table the upward walks use.
func (f *ouTree) DescendantOUIDs(_ context.Context, ouID string) ([]string, *tidcommon.ServiceError) {
	out := []string{}
	for id, ancestors := range f.ancestors {
		for _, a := range ancestors {
			if a == ouID {
				out = append(out, id)
				break
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

// RootOUIDs returns the organization units in the fixed tree that have no parent.
func (f *ouTree) RootOUIDs(_ context.Context) ([]string, *tidcommon.ServiceError) {
	out := []string{}
	for id, ancestors := range f.ancestors {
		if len(ancestors) == 0 {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out, nil
}

// AllOUIDs returns every organization unit in the fixed tree.
func (f *ouTree) AllOUIDs(_ context.Context) ([]string, *tidcommon.ServiceError) {
	out := make([]string, 0, len(f.ancestors))
	for id := range f.ancestors {
		out = append(out, id)
	}
	sort.Strings(out)
	return out, nil
}

// inlineTx returns the generated transaction mock, set to run the work it is handed. Nothing here
// has anything to roll back: the store is in memory, so commit-on-success is the whole behavior.
func inlineTx(t interface {
	mock.TestingT
	Cleanup(func())
}) *transactionmock.TransactionerMock {
	tx := transactionmock.NewTransactionerMock(t)
	tx.EXPECT().Transact(mock.Anything, mock.Anything).RunAndReturn(
		func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }).Maybe()
	return tx
}

// txMarker is the context key rollbackTx sets on the context of a transaction, so a test can tell a call ran in it.
type txMarker struct{}

// rollbackTx is inlineTx with the half that matters for a multi-write operation: the database
// transactioner joins a call made inside another and rolls back to where the outermost one
// started, so a fake that only ran the function would let a test pass on writes the real one would
// have undone.
func rollbackTx(t interface {
	mock.TestingT
	Cleanup(func())
}, st *storeState) *transactionmock.TransactionerMock {
	tx := transactionmock.NewTransactionerMock(t)
	depth := 0
	var snapshot storeState
	tx.EXPECT().Transact(mock.Anything, mock.Anything).RunAndReturn(
		func(ctx context.Context, fn func(context.Context) error) error {
			if depth == 0 {
				snapshot = st.clone()
				ctx = context.WithValue(ctx, txMarker{}, true)
			}
			depth++
			err := fn(ctx)
			depth--
			if err != nil && depth == 0 {
				*st = snapshot
			}
			return err
		}).Maybe()
	return tx
}

// clone copies the rows a transaction could change, deeply enough that restoring the copy undoes
// every write made inside it. A policy's sections are built fresh by every write and never changed
// in place afterwards, so the copy shares them.
func (f *storeState) clone() storeState {
	out := storeState{
		policies: make(map[string]Policy, len(f.policies)),
		order:    slices.Clone(f.order),
		values:   make(map[string]map[string][]string, len(f.values)),
		replaced: slices.Clone(f.replaced),
	}
	for id, p := range f.policies {
		p.Rules = slices.Clone(p.Rules)
		out.policies[id] = p
	}
	for k, inner := range f.values {
		copied := make(map[string][]string, len(inner))
		for field, vals := range inner {
			copied[field] = slices.Clone(vals)
		}
		out.values[k] = copied
	}
	return out
}

// importCreate replays one policy the way a document does. The create that keeps the document's id
// is private, because only this package replays documents, so a test reaches it through the
// concrete service.
func (s *ServiceTestSuite) importCreate(
	ctx context.Context, resourceID, owningOUID string, req PolicyRequest,
) (Policy, *tidcommon.ServiceError) {
	return s.svc.(*sharingService).createPolicy(
		ctx, testType, resourceID, owningOUID, req, false)
}

// testDeclaration is a resource type with one editable reference-set field and one non-editable
// hierarchy field, which is enough to exercise both containment kinds.
type testDeclaration struct {
	owner     string
	lostCalls []lostVisibilityCall
}

type lostVisibilityCall struct {
	resourceID string
	ouID       string
}

// ResourceType identifies the declared type.
func (d *testDeclaration) ResourceType() ResourceType { return testType }

// OwningOUID makes the declaration an OwnerResolver, which is how the framework learns who owns a
// resource it stores no row for.
func (d *testDeclaration) OwningOUID(_ context.Context, _ string) (string, *tidcommon.ServiceError) {
	if d.owner == "" {
		return ownerOU, nil
	}
	return d.owner, nil
}

// FieldDelimiter makes the declaration a FieldDelimiterResolver, which a type declaring a
// hierarchical field has to be.
// Deliberately not the engine's default of ":", so a test that passes only because both happen to
// agree is not mistaken for one that exercises the resource type's own separator.
func (d *testDeclaration) FieldDelimiter(
	_ context.Context, _, _ string,
) (string, *tidcommon.ServiceError) {
	return "/", nil
}

// hierarchyWithoutDelimiter declares a hierarchical field and is not a FieldDelimiterResolver at
// all. It deliberately embeds nothing, because embedding a declaration that resolves one would make
// this a resolver too and there would be nothing left to test.
type hierarchyWithoutDelimiter struct{}

func (d *hierarchyWithoutDelimiter) ResourceType() ResourceType { return testType }

func (d *hierarchyWithoutDelimiter) Fields() []FieldDeclaration {
	locked := OverlayRule{Editable: false}
	return []FieldDeclaration{{Key: "permissions", Kind: FieldHierarchy, Default: &locked}}
}

func (d *hierarchyWithoutDelimiter) OwningOUID(
	_ context.Context, _ string,
) (string, *tidcommon.ServiceError) {
	return ownerOU, nil
}

// emptyDelimiterDeclaration resolves a separator, but an empty one, which leaves the field compared
// by raw string prefixing exactly as if it had resolved none.
type emptyDelimiterDeclaration struct{ hierarchyWithoutDelimiter }

func (d *emptyDelimiterDeclaration) FieldDelimiter(
	_ context.Context, _, _ string,
) (string, *tidcommon.ServiceError) {
	return "", nil
}

// Fields declares one editable reference-set field and one non-editable hierarchy field.
func (d *testDeclaration) Fields() []FieldDeclaration {
	editable := OverlayRule{Editable: true}
	locked := OverlayRule{Editable: false}
	return []FieldDeclaration{
		{Key: "assignments", Kind: FieldReferenceSet, Default: &editable},
		{Key: "assignments.user", FallbackKey: "assignments", Kind: FieldReferenceSet, Default: &editable},
		{Key: "permissions", Kind: FieldHierarchy, Default: &locked},
	}
}

// OnVisibilityLost makes the declaration a PolicyHooks, recording each call so a test can assert
// which organization units were cleaned up.
func (d *testDeclaration) OnVisibilityLost(_ context.Context, resourceID, ouID string) error {
	d.lostCalls = append(d.lostCalls, lostVisibilityCall{resourceID, ouID})
	return nil
}

type ServiceTestSuite struct {
	suite.Suite
	// storeMock is the generated mock itself, kept so a test can assert which store method a code
	// path reached rather than only what it returned.
	storeMock *sharingPolicyStoreInterfaceMock
	store     *storeState
	declStore *fileBasedStore
	decl      *testDeclaration
	svc       SharingServiceInterface
}

// TestServiceTestSuite runs the sharing service suite.
func TestServiceTestSuite(t *testing.T) {
	suite.Run(t, new(ServiceTestSuite))
}

// SetupTest rebuilds the store, declaration and service, so each test starts from a clean slate.
func (s *ServiceTestSuite) SetupTest() {
	storeMock, storeState := newMockStore(s.T())
	s.storeMock = storeMock
	s.store = storeState
	// The service carries a declarative store, because a declared policy is now only ever held in
	// memory: it never reaches the database, so a test that needs one has to seed it here.
	s.declStore = newFileBasedStore()
	s.decl = &testDeclaration{}
	hierarchy, enumerator := testResolver(s.T())
	s.svc = newSharingService(storeMock, s.declStore, hierarchy, enumerator,
		inlineTx(s.T()), nil, nil, false)
	s.svc.RegisterResourceType(s.decl)
	s.svc.RegisterResourceType(&fieldlessDeclaration{})
	s.svc.RegisterResourceType(&editableOnlyDeclaration{})
}

// testResolver returns the generated hierarchy and enumerator mocks over the fixture tree: two
// roots, one of which has a child and a grandchild, plus a non-root organization unit that owns a
// resource of its own. Both are wired as Maybe, since no test walks the tree in both directions.
func testResolver(t interface {
	mock.TestingT
	Cleanup(func())
}) (*sysauthzmock.OUHierarchyResolverMock, *oumock.HierarchyEnumeratorInterfaceMock) {
	return resolverOver(t, fixtureTree())
}

// fixtureTree is the organization unit tree every service test runs against.
func fixtureTree() *ouTree {
	return &ouTree{ancestors: map[string][]string{
		rootOU:        {},
		childOU:       {rootOU},
		grandOU:       {childOU, rootOU},
		otherOU:       {},
		ownerOU:       {},
		nestedOwnerOU: {rootOU},
		greatOU:       {grandOU, childOU, rootOU},
	}}
}

// resolverOver wires the hierarchy and enumerator mocks over one tree.
func resolverOver(t interface {
	mock.TestingT
	Cleanup(func())
}, tree *ouTree) (*sysauthzmock.OUHierarchyResolverMock, *oumock.HierarchyEnumeratorInterfaceMock) {
	a := mock.Anything
	hierarchy := sysauthzmock.NewOUHierarchyResolverMock(t)
	hierarchy.EXPECT().GetAncestorOUIDs(a, a).RunAndReturn(tree.GetAncestorOUIDs).Maybe()
	hierarchy.EXPECT().IsAncestor(a, a, a).RunAndReturn(tree.IsAncestor).Maybe()
	enumerator := oumock.NewHierarchyEnumeratorInterfaceMock(t)
	enumerator.EXPECT().DescendantOUIDs(a, a).RunAndReturn(tree.DescendantOUIDs).Maybe()
	enumerator.EXPECT().AllOUIDs(a).RunAndReturn(tree.AllOUIDs).Maybe()
	enumerator.EXPECT().RootOUIDs(a).RunAndReturn(tree.RootOUIDs).Maybe()
	return hierarchy, enumerator
}

// declarative returns a service backed by the suite's own store and declaration, with a declarative
// policy store attached. The deployment-wide scopes are only reachable through this path, so a test
// that needs one has to come in through here.
func (s *ServiceTestSuite) declarative() SharingServiceInterface {
	return s.svc
}

// withRollback rebuilds the suite's service over the same store with a transactioner that rolls
// back, which is what a multi-write operation has to be judged against.
func (s *ServiceTestSuite) withRollback() {
	hierarchy, enumerator := testResolver(s.T())
	s.svc = newSharingService(s.storeMock, s.declStore, hierarchy, enumerator,
		rollbackTx(s.T(), s.store), nil, nil, false)
	s.svc.RegisterResourceType(s.decl)
	s.svc.RegisterResourceType(&fieldlessDeclaration{})
	s.svc.RegisterResourceType(&editableOnlyDeclaration{})
}

// storedAllChildren issues the one blanket policy an API can create: the owner reaching its own
// subtree. A deployment-wide policy is declarative-only and never editable, so this is what an edit
// test on a blanket policy has to start from.
func (s *ServiceTestSuite) storedAllChildren(rules map[string]OverlayRule) Policy {
	p, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, rootOU,
		PolicyRequest{ChildUnits: allChildrenWith(rules)})
	s.Require().Nil(svcErr)
	return p
}

// declaredBlanket declares a deployment-wide policy, which is the only way one can be created.
//
// It stays in memory: a declared policy never reaches the database, so nothing is written to the
// store here and the policy cannot be edited or deleted through the API.
func (s *ServiceTestSuite) declaredBlanket(req PolicyRequest) Policy {
	req.ID = declaredID
	p, svcErr := s.svc.CreateDeclarativePolicy(context.Background(), testType, testResource,
		ownerOU, req)
	s.Require().Nil(svcErr)
	return p
}

// share issues the owner's policy reaching one root.
func (s *ServiceTestSuite) share(rules map[string]OverlayRule) Policy {
	p, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU, PolicyRequest{
		OtherTreeRoots: roots(rootWith(rootOU, rules)),
	})
	s.Require().Nil(svcErr)
	return p
}

// The framework knows nothing about a type that never registered its declaration.
func (s *ServiceTestSuite) TestCreateRejectsAnUnregisteredResourceType() {
	_, svcErr := s.svc.CreatePolicy(context.Background(), "unknown", testResource, ownerOU, PolicyRequest{
		OtherTreeRoots: allRoots(),
	})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorResourceTypeNotRegistered.Code, svcErr.Code)
}

// A policy is the decisions it states, so a request stating none decides nothing. A resource
// shared with nobody has no policy at all.
func (s *ServiceTestSuite) TestCreateRejectsAPolicyStatingNoSection() {
	_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
		PolicyRequest{})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorInvalidRequestFormat.Code, svcErr.Code)
	s.Contains(svcErr.ErrorDescription.DefaultValue, "reaches no organization unit")
}

// A section is either one blanket grant or a list of named units, and each mode takes the fields
// that mean something for it. A field supplied where it has nothing to apply to would be silently
// dropped, and a list left empty would state a decision to reach nobody.
//
// This is also what keeps one policy from reaching a unit twice. A blanket grant has one set of
// terms for everything it reaches, so a unit cannot be named beside it on terms of its own, and
// reaching every organization unit leaves nothing for the other two sections to add.
//
// The refusal names the section and what is wrong with it. A declarative load reports nothing else,
// so a bare "malformed request" would leave the operator to find the bad section by hand.
func (s *ServiceTestSuite) TestCreateRejectsASectionWhoseModeAndFieldsDisagree() {
	rules := map[string]OverlayRule{"assignments": {Editable: true}}
	tests := []struct {
		name   string
		req    PolicyRequest
		detail string
	}{
		{
			"all child units naming a unit",
			PolicyRequest{ChildUnits: &ChildUnitsRequest{
				Mode: ChildUnitsAll, Units: []ChildUnitRequest{unit(childOU)},
			}},
			"childUnits with mode all takes no units",
		},
		{
			"selected child units carrying an exclusion",
			PolicyRequest{ChildUnits: &ChildUnitsRequest{
				Mode: ChildUnitsSelected, Units: []ChildUnitRequest{unit(childOU)},
				ExcludedOUIDs: []string{childOU},
			}},
			"childUnits with mode selected takes no excludedOuIds",
		},
		{
			"selected child units carrying terms for the whole section",
			PolicyRequest{ChildUnits: &ChildUnitsRequest{
				Mode: ChildUnitsSelected, Units: []ChildUnitRequest{unit(childOU)}, OverlayRules: rules,
			}},
			"childUnits with mode selected takes no overlayRules of its own",
		},
		{
			"selected child units naming none",
			PolicyRequest{ChildUnits: &ChildUnitsRequest{Mode: ChildUnitsSelected}},
			"childUnits with mode selected names no organization unit",
		},
		{
			"a child unit naming none",
			PolicyRequest{ChildUnits: children(ChildUnitRequest{Reach: ReachUnit})},
			"a child unit needs an ouId",
		},
		{
			"a child unit with no reach",
			PolicyRequest{ChildUnits: children(ChildUnitRequest{OUID: childOU})},
			`unknown reach "" for ` + childOU,
		},
		{
			"a child unit with an unknown reach",
			PolicyRequest{ChildUnits: children(ChildUnitRequest{OUID: childOU, Reach: "sideways"})},
			`unknown reach "sideways" for ` + childOU,
		},
		{
			"child units with no mode",
			PolicyRequest{ChildUnits: &ChildUnitsRequest{}},
			`unknown childUnits mode ""`,
		},
		{
			"child units with an unknown mode",
			PolicyRequest{ChildUnits: &ChildUnitsRequest{Mode: "some"}},
			`unknown childUnits mode "some"`,
		},
		{
			"every tree naming a top unit",
			PolicyRequest{OtherTreeRoots: &OtherTreeRootsRequest{
				Mode: OtherTreeRootsAll, Units: []RootUnitRequest{root(rootOU)},
			}},
			"otherTreeRoots with mode all takes no units",
		},
		{
			"selected trees carrying an exclusion",
			PolicyRequest{OtherTreeRoots: &OtherTreeRootsRequest{
				Mode: OtherTreeRootsSelected, Units: []RootUnitRequest{root(rootOU)},
				ExcludedOUIDs: []string{rootOU},
			}},
			"otherTreeRoots with mode selected takes no excludedOuIds",
		},
		{
			"selected trees carrying terms for the whole section",
			PolicyRequest{OtherTreeRoots: &OtherTreeRootsRequest{
				Mode: OtherTreeRootsSelected, Units: []RootUnitRequest{root(rootOU)}, OverlayRules: rules,
			}},
			"otherTreeRoots with mode selected takes no overlayRules of its own",
		},
		{
			"selected trees naming none",
			PolicyRequest{OtherTreeRoots: &OtherTreeRootsRequest{Mode: OtherTreeRootsSelected}},
			"otherTreeRoots with mode selected names no organization unit",
		},
		{
			"a top unit naming none",
			PolicyRequest{OtherTreeRoots: roots(RootUnitRequest{})},
			"a root unit needs an ouId",
		},
		{
			"other trees with an unknown mode",
			PolicyRequest{OtherTreeRoots: &OtherTreeRootsRequest{Mode: "some"}},
			`unknown otherTreeRoots mode "some"`,
		},
		{
			"every organization unit beside child units",
			PolicyRequest{AllUnits: allUnits(), ChildUnits: allChildren()},
			"allUnits cannot be combined with childUnits or otherTreeRoots",
		},
		{
			"every organization unit beside a named top unit",
			PolicyRequest{AllUnits: allUnits(), OtherTreeRoots: roots(root(rootOU))},
			"allUnits cannot be combined with childUnits or otherTreeRoots",
		},
		{
			"every organization unit beside every tree",
			PolicyRequest{AllUnits: allUnits(), OtherTreeRoots: allRoots()},
			"allUnits cannot be combined with childUnits or otherTreeRoots",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			// A rejected case writes nothing, but a regression does, and the policy it leaves
			// behind would fail the next case as a duplicate policy rather than on its section.
			s.SetupTest()

			req := tt.req
			req.ID = declaredID
			_, svcErr := s.declarative().CreateDeclarativePolicy(context.Background(), testType,
				testResource, rootOU, req)

			s.Require().NotNil(svcErr)
			s.Equal(ErrorInvalidRequestFormat.Code, svcErr.Code)
			s.Contains(svcErr.ErrorDescription.DefaultValue, tt.detail)
		})
	}
}

// The two sections that may be stated together reach different parts of the deployment, so they
// sit side by side: there is no unit for them to disagree over.
func (s *ServiceTestSuite) TestCreateAcceptsChildUnitsBesideOtherTreeRoots() {
	tests := []struct {
		name string
		req  PolicyRequest
	}{
		{
			"the initiator's own subtree beside the top unit of another tree",
			PolicyRequest{ChildUnits: allChildren(), OtherTreeRoots: roots(root(otherOU))},
		},
		{
			"two top units",
			PolicyRequest{OtherTreeRoots: roots(root(rootOU), root(otherOU))},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.SetupTest()

			p, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU, tt.req)

			s.Require().Nil(svcErr)
			s.Len(p.grants(), 2)
		})
	}
}

// Reaching every child unit carries its issuer as an anchor but never reaches it, so carving that
// unit out withholds nothing. It is refused for naming something that is not a direct child.
func (s *ServiceTestSuite) TestCreateRejectsAllChildUnitsExcludingTheirOwnIssuer() {
	_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, rootOU,
		PolicyRequest{ChildUnits: allChildren(rootOU)})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorExclusionNotADirectChild.Code, svcErr.Code)
}

// The framework accepts deployment-wide reach on every path. Whether a management API may offer
// it is that API's decision, so the refusal lives there rather than here.
func (s *ServiceTestSuite) TestCreateAcceptsDeploymentWideGrants() {
	for _, req := range deploymentWideRequests() {
		s.SetupTest()

		p, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU, req)

		s.Require().Nil(svcErr)
		s.Require().Len(p.grants(), 1)
	}
}

// The same two grants are exactly what a resource file is allowed to declare.
func (s *ServiceTestSuite) TestCreateDeclarativeAllowsDeploymentWideGrants() {
	for _, req := range deploymentWideRequests() {
		s.SetupTest()

		req.ID = declaredID
		p, svcErr := s.declarative().CreateDeclarativePolicy(context.Background(), testType,
			testResource, ownerOU, req)

		s.Require().Nil(svcErr)
		s.Require().Len(p.grants(), 1)
	}
}

// Naming roots individually is a snapshot of the roots that exist today, and it still answers to
// the cross-tree gate.
func (s *ServiceTestSuite) TestCreateAllowsNamedRoots() {
	_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
		PolicyRequest{OtherTreeRoots: roots(root(rootOU), root(otherOU))})

	s.Require().Nil(svcErr)
}

// An edit cannot widen a policy into a deployment-wide scope: the scope-family and blanket rules
// shut every route into one. That is what lets an API that refuses these grants do so on create
// alone.
func (s *ServiceTestSuite) TestUpdateCannotIntroduceADeploymentWideScope() {
	// The policy being edited names one root, so it is refused for changing how broadly it reaches.
	// Telling its author that a blanket policy may only be narrowed would describe a policy they are
	// not editing.
	s.Run("from a selective policy", func() {
		s.SetupTest()
		p := s.share(nil)

		_, svcErr := s.svc.UpdatePolicy(context.Background(), p.ID, PolicyRequest{
			AllUnits: allUnits(),
			Version:  p.Version,
		})

		s.Require().NotNil(svcErr)
		s.Equal(ErrorScopeFamilyChange.Code, svcErr.Code)
	})

	// Owner-issued, so the edit gets past the owner-only guard and is stopped by the blanket rule
	// itself rather than before it. Both scopes are blanket, so this is the narrowing rule rather
	// than a change of family.
	s.Run("from a blanket policy of another kind", func() {
		s.SetupTest()
		p, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
			PolicyRequest{ChildUnits: allChildren()})
		s.Require().Nil(svcErr)

		_, svcErr = s.svc.UpdatePolicy(context.Background(), p.ID, PolicyRequest{
			OtherTreeRoots: allRoots(),
			Version:        p.Version,
		})

		s.Require().NotNil(svcErr)
		s.Equal(ErrorBlanketNarrowOnly.Code, svcErr.Code)
	})
}

// The constraint the whole design rests on: one policy per organization unit per resource is what
// makes an edit well-defined and ends duplicate accumulation.
func (s *ServiceTestSuite) TestCreateRefusesASecondPolicyForTheSameOU() {
	first := s.share(nil)

	_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU, PolicyRequest{
		OtherTreeRoots: roots(root(otherOU)),
	})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorPolicyExists.Code, svcErr.Code)
	s.Contains(svcErr.ErrorDescription.DefaultValue, first.ID,
		"the refusal names the policy to edit instead")
}

// Blanket and root scopes are the owner's call alone; a sharee reshares downward only.
func (s *ServiceTestSuite) TestCreateRejectsOwnerOnlyScopesFromASharee() {
	s.share(nil)

	// Declaratively, because that is the only path these grants travel now. The owner-only rule
	// lives in buildSections and applies to both paths alike, so the claim is unchanged.
	for _, req := range deploymentWideRequests() {
		req.ID, req.InitiatingOUID = declaredID, rootOU
		_, svcErr := s.declarative().CreateDeclarativePolicy(context.Background(), testType, testResource,
			ownerOU, req)

		s.Require().NotNil(svcErr)
		s.Equal(ErrorInvalidTargetOU.Code, svcErr.Code)
	}
}

// An organization unit that cannot see the resource has nothing to pass on.
func (s *ServiceTestSuite) TestCreateRejectsAReshareFromAnOUWithNoStanding() {
	_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU, PolicyRequest{
		InitiatingOUID: otherOU,
		ChildUnits:     allChildren(),
	})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorNotShared.Code, svcErr.Code)
}

// A reshare records its stage and the covering policy it derives from, which fixes export order.
func (s *ServiceTestSuite) TestCreateRecordsStageAndParent() {
	owner := s.share(nil)

	reshared, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
		PolicyRequest{InitiatingOUID: rootOU, ChildUnits: allChildren()})

	s.Require().Nil(svcErr)
	s.Equal(stageReshare, reshared.Stage)
	s.Equal(owner.ID, reshared.ParentPolicyID, "the covering policy is the parent")
}

// Which field keys are valid is the resource type's own declaration, so naming another is refused
// rather than stored and silently ignored.
func (s *ServiceTestSuite) TestCreateRejectsAnUnknownFieldKey() {
	_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU, PolicyRequest{
		OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{
			"nonsense": {
				Editable: true,
			},
		})),
	})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorUnknownFieldKey.Code, svcErr.Code)
	s.Contains(svcErr.ErrorDescription.DefaultValue, "nonsense", "the rejection names the field")
}

// A field a policy may only switch on or off refuses a rule naming members, and one leaving editable
// out, rather than storing members nothing checks or reading the omission as off.
func (s *ServiceTestSuite) TestCreateRejectsMoreThanEditableForAnEditableOnlyField() {
	for _, tc := range []struct {
		name string
		rule OverlayRule
	}{
		{"editable left out", OverlayRule{editableMissing: true}},
		{"value named", OverlayRule{Editable: false, Value: members("u1")}},
		{"allowed values named", OverlayRule{Editable: true, AllowedValues: members("u1")}},
		{"excluded values named", OverlayRule{Editable: true, ExcludedValues: members()}},
	} {
		s.Run(tc.name, func() {
			_, svcErr := s.svc.CreatePolicy(context.Background(), editableOnlyType, testResource, ownerOU,
				PolicyRequest{OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{"assignments": tc.rule}))})

			s.Require().NotNil(svcErr)
			s.Equal(ErrorEditableOnlyRule.Code, svcErr.Code)
			s.Contains(svcErr.ErrorDescription.DefaultValue, "assignments", "the rejection names the field")
		})
	}
}

// A rule stating editable alone is what an editable-only field takes, either way it is set.
func (s *ServiceTestSuite) TestCreateAcceptsEditableAloneForAnEditableOnlyField() {
	for resourceID, editable := range map[string]bool{"resource-on": true, "resource-off": false} {
		policy, svcErr := s.svc.CreatePolicy(context.Background(), editableOnlyType, resourceID, ownerOU,
			PolicyRequest{OtherTreeRoots: roots(rootWith(rootOU,
				map[string]OverlayRule{"assignments": {Editable: editable}}))})

		s.Require().Nil(svcErr)
		s.Require().Len(policy.Rules, 1)
		s.Equal(OverlayRule{Editable: editable}, policy.Rules[0].Resolved)
	}
}

// A sharee may not hand on more than it holds, and the rejection says which field was at fault.
func (s *ServiceTestSuite) TestCreateRejectsARuleThatWidens() {
	s.share(map[string]OverlayRule{"assignments": {Editable: false}})

	_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
		PolicyRequest{
			InitiatingOUID: rootOU,
			ChildUnits: allChildrenWith(map[string]OverlayRule{
				"assignments": {
					Editable: true,
				},
			}),
		})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorRuleWidens.Code, svcErr.Code)
	s.Contains(svcErr.ErrorDescription.DefaultValue, "assignments")
}

// A field no policy named resolves to the type's declared default.
func (s *ServiceTestSuite) TestResolveFallsBackToTheDeclaredDefault() {
	s.share(nil)

	resolved, svcErr := s.svc.ResolveOverlayRules(context.Background(), testType, testResource, rootOU)

	s.Require().Nil(svcErr)
	s.Equal(SourceDefault, resolved.Sources["permissions"],
		"a field no policy named comes from the declaration, and says so")
	s.False(resolved.Rules["permissions"].Editable)
	s.True(resolved.Rules["assignments"].Editable)
}

// A field a policy did name is reported as coming from the policy, not the default.
func (s *ServiceTestSuite) TestResolveReportsAPolicySource() {
	s.share(map[string]OverlayRule{"assignments": {Editable: false}})

	resolved, svcErr := s.svc.ResolveOverlayRules(context.Background(), testType, testResource, rootOU)

	s.Require().Nil(svcErr)
	s.Equal(SourcePolicy, resolved.Sources["assignments"])
	s.False(resolved.Rules["assignments"].Editable)
	s.NotEmpty(resolved.PolicyIDs, "an intersection is traceable to its inputs")
}

// The diamond the intersection resolver exists for: two policies cover one organization unit, and
// the narrower one must win on every dimension rather than the deeper one winning wholesale.
func (s *ServiceTestSuite) TestResolveIntersectsEveryCoveringPolicy() {
	s.share(map[string]OverlayRule{"assignments": {Editable: true}})
	_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU, PolicyRequest{
		InitiatingOUID: rootOU,
		ChildUnits: allChildrenWith(map[string]OverlayRule{
			"assignments": {
				Editable: false,
			},
		}),
	})
	s.Require().Nil(svcErr)

	resolved, svcErr := s.svc.ResolveOverlayRules(context.Background(), testType, testResource, childOU)

	s.Require().Nil(svcErr)
	s.False(resolved.Rules["assignments"].Editable,
		"the narrower covering policy decides, whichever depth it sits at")
}

// One policy differentiates between the children it names: the overlay rules ride on the named unit,
// not on the policy, so an initiator sharing to two children on different terms needs one policy
// rather than two. A child brought with its subtree hands its own terms down; a child named alone
// does not.
//
// This is what the one-policy-per-organization-unit rule rests on. Were a named unit's rules to store
// against the section, every child of the policy would silently get whichever rule was written last.
func (s *ServiceTestSuite) TestEachNamedChildGetsItsOwnRules() {
	ctx := context.Background()
	policy, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, rootOU,
		PolicyRequest{
			ChildUnits: children(subtreeWith(childOU, map[string]OverlayRule{
				"assignments": {Editable: true, AllowedValues: members("a", "b")},
			}), unitWith(nestedOwnerOU, map[string]OverlayRule{
				"assignments": {Editable: false, Value: members("c")},
			}))})
	s.Require().Nil(svcErr)

	// Each rule is stored against the unit it was stated beside, not against the policy.
	governed := make(map[string]OverlayRule, len(policy.Rules))
	for _, r := range policy.Rules {
		s.Equal(SectionChildUnits, r.Grant.Section)
		s.Require().NotEmpty(r.Grant.OUID, "a named unit's rule must not store as the section's own")
		governed[r.Grant.OUID] = r.Resolved
	}
	s.Require().Len(governed, 2)
	s.True(governed[childOU].Editable)
	s.ElementsMatch([]string{"a", "b"}, *governed[childOU].AllowedValues)
	s.False(governed[nestedOwnerOU].Editable)
	s.ElementsMatch([]string{"c"}, *governed[nestedOwnerOU].Value)

	// And resolution hands each organization unit its own terms.
	for _, tc := range []struct {
		ouID     string
		editable bool
	}{
		{childOU, true},
		{grandOU, true}, // beneath childOU, reached through its subtree
		{nestedOwnerOU, false},
	} {
		resolved, svcErr := s.svc.ResolveOverlayRules(ctx, testType, testResource, tc.ouID)
		s.Require().Nil(svcErr)
		s.True(resolved.Visible, tc.ouID+" is reached by the policy")
		s.Equal(tc.editable, resolved.Rules["assignments"].Editable,
			tc.ouID+" holds the terms stated beside the unit that reached it")
	}
}

// Visibility is carried hop by hop down the organization unit chain.
func (s *ServiceTestSuite) TestIsVisibleFollowsTheChain() {
	s.share(nil)

	rootVisible, _ := s.svc.IsVisible(context.Background(), testType, testResource, rootOU)
	childVisible, _ := s.svc.IsVisible(context.Background(), testType, testResource, childOU)
	otherVisible, _ := s.svc.IsVisible(context.Background(), testType, testResource, otherOU)

	s.True(rootVisible)
	s.False(childVisible, "a child is not visible merely because its root is")
	s.False(otherVisible)
}

// IsSharedWith answers from the policies alone, leaving ownership to a caller that has read the owner already.
func (s *ServiceTestSuite) TestIsSharedWithLeavesOwnershipOut() {
	s.share(nil)

	rootShared, svcErr := s.svc.IsSharedWith(context.Background(), testType, testResource, rootOU)
	s.Require().Nil(svcErr)
	childShared, svcErr := s.svc.IsSharedWith(context.Background(), testType, testResource, childOU)
	s.Require().Nil(svcErr)

	s.True(rootShared)
	s.False(childShared)
}

// Without the version check two administrators editing one policy silently last-write-wins, and
// the loser's carve-outs are exactly what must not vanish.
func (s *ServiceTestSuite) TestUpdateRejectsAStaleVersion() {
	p := s.share(nil)

	_, svcErr := s.svc.UpdatePolicy(context.Background(), p.ID, PolicyRequest{
		OtherTreeRoots: roots(root(rootOU)),
		Version:        p.Version + 1,
	})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorVersionMismatch.Code, svcErr.Code)
}

// A selective policy may grow within the one-hop rule.
func (s *ServiceTestSuite) TestUpdateGrowsASelectivePolicy() {
	p := s.share(nil)

	updated, svcErr := s.svc.UpdatePolicy(context.Background(), p.ID, PolicyRequest{
		OtherTreeRoots: roots(root(rootOU), root(otherOU)),
		Version:        p.Version,
	})

	s.Require().Nil(svcErr)
	s.Require().NotNil(updated.OtherTreeRoots)
	s.Len(updated.OtherTreeRoots.Units, 2, "a selected section may name units it could have named at creation")
}

// A blanket policy already reaches everything in its family, so converting it would change the
// meaning of every reshare derived from it.
func (s *ServiceTestSuite) TestUpdateRefusesToConvertABlanketPolicy() {
	p := s.storedAllChildren(nil)

	_, svcErr := s.svc.UpdatePolicy(context.Background(), p.ID, PolicyRequest{
		InitiatingOUID: rootOU,
		ChildUnits:     children(unit(childOU)),
		Version:        p.Version,
	})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorScopeFamilyChange.Code, svcErr.Code, "the refusal is the change of family, both ways")
}

// Both directions of a family change are refused, and both say the same thing: what is wrong is the
// conversion, not which side of it the policy started on.
func (s *ServiceTestSuite) TestAFamilyChangeReadsTheSameWhicheverWayItGoes() {
	ctx := context.Background()

	selective := s.share(nil)
	_, widening := s.svc.UpdatePolicy(ctx, selective.ID, PolicyRequest{
		ChildUnits: allChildren(),
		Version:    selective.Version,
	})

	s.SetupTest()
	blanket := s.storedAllChildren(nil)
	_, narrowing := s.svc.UpdatePolicy(ctx, blanket.ID, PolicyRequest{
		InitiatingOUID: rootOU,
		ChildUnits:     children(unit(childOU)),
		Version:        blanket.Version,
	})

	s.Require().NotNil(widening)
	s.Require().NotNil(narrowing)
	s.Equal(ErrorScopeFamilyChange.Code, widening.Code)
	s.Equal(*widening, *narrowing, "one conversion rule, one answer")
	s.NotEqual(ErrorBlanketNarrowOnly.Code, widening.Code,
		"a selective policy is not refused for what blanket policies may do")
}

// Exclusions are the only thing that narrows a blanket policy, so an edit may add them.
func (s *ServiceTestSuite) TestUpdateEditsExclusionsOnABlanketPolicyBothWays() {
	ctx := context.Background()
	p := s.storedAllChildren(nil)

	added, svcErr := s.svc.UpdatePolicy(ctx, p.ID, PolicyRequest{
		InitiatingOUID: rootOU,
		ChildUnits:     allChildren(childOU),
		Version:        p.Version,
	})
	s.Require().Nil(svcErr)
	s.Require().NotNil(added.ChildUnits)
	s.Equal([]string{childOU}, added.ChildUnits.ExcludedOUIDs)

	// Dropping it again hands the resource back, which is the issuer reversing its own decision.
	dropped, svcErr := s.svc.UpdatePolicy(ctx, p.ID, PolicyRequest{
		InitiatingOUID: rootOU,
		ChildUnits:     allChildren(),
		Version:        added.Version,
	})
	s.Require().Nil(svcErr, "an exclusion may be removed as well as added")
	s.Require().NotNil(dropped.ChildUnits)
	s.Empty(dropped.ChildUnits.ExcludedOUIDs)

	visible, svcErr := s.svc.IsVisible(ctx, testType, testResource, childOU)
	s.Require().Nil(svcErr)
	s.True(visible, "childOU can see the resource again")
}

// Deleting one of two covering policies must not wipe state the surviving one still authorizes,
// which is why the cleanup is driven by visibility after the delete rather than by target lists.
func (s *ServiceTestSuite) TestDeleteOnlyCleansUpOUsThatActuallyLoseVisibility() {
	first := s.share(map[string]OverlayRule{"assignments": {Editable: true}})
	_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU, PolicyRequest{
		InitiatingOUID: rootOU,
		ChildUnits:     children(unit(childOU)),
	})
	s.Require().Nil(svcErr)

	// Removing the owner's policy cuts the root off, and everything under it with it.
	s.Require().Nil(s.svc.DeletePolicy(context.Background(), first.ID))

	notified := make([]string, 0, len(s.decl.lostCalls))
	for _, c := range s.decl.lostCalls {
		notified = append(notified, c.ouID)
		s.Equal(testResource, c.resourceID, "the hook names the resource, not a field of it")
	}
	s.ElementsMatch([]string{rootOU, childOU, grandOU, greatOU, nestedOwnerOU}, notified)
}

// The candidate set is what a removed target could have reached; the hook only fires for those that
// no longer see the resource once the delete has happened.
func (s *ServiceTestSuite) TestReshareRefusedWhenCoveringPolicyReachesBelow() {
	cases := []struct {
		name  string
		setUp func()
	}{
		{
			name:  "deployment wide",
			setUp: func() { s.declaredBlanket(PolicyRequest{AllUnits: allUnits()}) },
		},
		{
			name: "a frontier unit's whole subtree",
			setUp: func() {
				s.share(nil)
				_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
					PolicyRequest{InitiatingOUID: rootOU, ChildUnits: allChildren()})
				s.Require().Nil(svcErr)
			},
		},
		{
			name: "a named unit brought with its subtree",
			setUp: func() {
				s.share(nil)
				_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
					PolicyRequest{InitiatingOUID: rootOU,
						ChildUnits: children(subtree(childOU))})
				s.Require().Nil(svcErr)
			},
		},
	}

	for _, tt := range cases {
		s.Run(tt.name, func() {
			s.SetupTest()
			tt.setUp()

			_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
				PolicyRequest{InitiatingOUID: childOU, ChildUnits: entry(grandOU)})

			s.Require().NotNil(svcErr, "the covering policy already reaches grandOU")
			s.Equal(ErrorReshareNotPermitted.Code, svcErr.Code)
		})
	}
}

// A blanket grant carries one set of terms for everything it reaches. A unit excluded from it is
// withheld, not handed the resource on terms of its own: terms differ per unit only where units are
// named one by one.
func (s *ServiceTestSuite) TestAllChildUnitsHoldTheResourceOnOneSetOfTerms() {
	ctx := context.Background()
	_, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, rootOU, PolicyRequest{
		ChildUnits: allChildrenWith(map[string]OverlayRule{"assignments": {Editable: false}}, childOU),
	})
	s.Require().Nil(svcErr)

	// A sibling of the excluded child, so the carve-out does not take it along with the subtree.
	rest, svcErr := s.svc.ResolveOverlayRules(ctx, testType, testResource, nestedOwnerOU)
	s.Require().Nil(svcErr)
	s.Require().True(rest.Visible, "the grant still reaches the other children")
	s.False(rest.Rules["assignments"].Editable, "on the one set of terms it carries")

	for _, ouID := range []string{childOU, grandOU} {
		withheld, svcErr := s.svc.ResolveOverlayRules(ctx, testType, testResource, ouID)
		s.Require().Nil(svcErr)
		s.False(withheld.Visible, ouID+" is excluded, and holds the resource on no terms at all")
	}
}

// A unit the covering policy named and stopped at holds reach of its own, and may hand it on.
func (s *ServiceTestSuite) TestReshareAllowedFromAFrontierUnit() {
	s.share(nil)

	_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
		PolicyRequest{InitiatingOUID: rootOU, ChildUnits: entry(childOU)})
	s.Require().Nil(svcErr, "rootOU was named by a root target, which stops at it")

	_, svcErr = s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
		PolicyRequest{InitiatingOUID: childOU, ChildUnits: entry(grandOU)})
	s.Require().Nil(svcErr, "childOU was named alone in turn")

	visible, covering, svcErr := s.svc.(*sharingService).resolveVisibility(context.Background(), testType,
		testResource, ownerOU, grandOU)
	s.Require().Nil(svcErr)
	s.True(visible)
	s.Len(covering, 1, "handing reach on one unit at a time leaves exactly one policy covering each")
}

// Replaying an export in order keeps every step valid, so a parent has to precede what it covers.
func (s *ServiceTestSuite) TestExportOrdersParentsBeforeTheirReshares() {
	ownerPolicy := s.share(nil)
	_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU, PolicyRequest{
		InitiatingOUID: rootOU,
		ChildUnits:     allChildren(),
	})
	s.Require().Nil(svcErr)

	exported, svcErr := s.svc.ExportPolicies(context.Background(), testType, testResource)

	s.Require().Nil(svcErr)
	require.Len(s.T(), exported, 2)
	s.Equal(ownerOU, exported[0].InitiatingOUID, "replaying in order keeps every step valid")
	s.Equal(rootOU, exported[1].InitiatingOUID)
	_ = ownerPolicy
}

// An exported policy carries back the sections that recreate it.
func (s *ServiceTestSuite) TestExportRoundTripsTheSections() {
	s.share(nil)

	exported, svcErr := s.svc.ExportPolicies(context.Background(), testType, testResource)

	s.Require().Nil(svcErr)
	require.Len(s.T(), exported, 1)
	assert.Equal(s.T(), roots(root(rootOU)), exported[0].Request.OtherTreeRoots)
	s.Nil(exported[0].Request.AllUnits)
	s.Nil(exported[0].Request.ChildUnits)
}

// A declared policy owns its id, so the export has to carry it: without it the replay is refused for
// having no id, and a reshare beneath it would point at a parent that no longer exists.
func (s *ServiceTestSuite) TestExportRoundTripsADeclaredPolicyID() {
	s.declaredBlanket(PolicyRequest{AllUnits: allUnits()})

	exported, svcErr := s.svc.ExportPolicies(context.Background(), testType, testResource)
	s.Require().Nil(svcErr)
	require.Len(s.T(), exported, 1)
	s.Equal(declaredID, exported[0].Request.ID)

	replayed, svcErr := s.declarative().CreateDeclarativePolicy(context.Background(), testType,
		testResource, ownerOU, exported[0].Request)
	s.Require().Nil(svcErr, "replaying an export has to recreate the policy it came from")
	s.Equal(declaredID, replayed.ID)
}

// The file owns whether the policy exists, so an unedited declared policy cannot be deleted.
func (s *ServiceTestSuite) TestAnUneditedDeclaredPolicyCannotBeDeleted() {
	declStore := newFileBasedStore()
	hierarchy, enumerator := testResolver(s.T())
	svc := newSharingService(s.store, declStore, hierarchy, enumerator, inlineTx(s.T()), nil, nil, false)
	svc.RegisterResourceType(s.decl)
	ctx := context.Background()

	declared, svcErr := svc.CreateDeclarativePolicy(ctx, testType, testResource, ownerOU,
		PolicyRequest{ID: declaredID, AllUnits: allUnits()})
	s.Require().Nil(svcErr)

	svcErr = svc.DeletePolicy(ctx, declared.ID)
	s.Require().NotNil(svcErr)
	s.Equal(ErrorPolicyDeclared.Code, svcErr.Code)
}

// Re-loading a file replaces its policy rather than appending, which is what stops restarts
// accumulating duplicates.
func (s *ServiceTestSuite) TestDeclarativeReplayIsIdempotent() {
	declStore := newFileBasedStore()
	first := Policy{ID: "a", ResourceType: testType, ResourceID: testResource, InitiatingOUID: ownerOU}
	second := Policy{ID: "b", ResourceType: testType, ResourceID: testResource, InitiatingOUID: ownerOU}

	declStore.seed(first)
	declStore.seed(second)

	s.Len(declStore.listForResource(testType, testResource), 1)
}

// The helpers below build the sections of a request, so a test states which organization units a
// policy reaches without the struct literals around them.

// unit names a direct child reached as that unit alone.
func unit(ouID string) ChildUnitRequest {
	return ChildUnitRequest{OUID: ouID, Reach: ReachUnit}
}

// unitWith is unit, holding the resource on the given terms.
func unitWith(ouID string, rules map[string]OverlayRule) ChildUnitRequest {
	return ChildUnitRequest{OUID: ouID, Reach: ReachUnit, OverlayRules: rules}
}

// subtree names a direct child reached together with everything beneath it.
func subtree(ouID string) ChildUnitRequest {
	return ChildUnitRequest{OUID: ouID, Reach: ReachSubtree}
}

// subtreeWith is subtree, holding the resource on the given terms.
func subtreeWith(ouID string, rules map[string]OverlayRule) ChildUnitRequest {
	return ChildUnitRequest{OUID: ouID, Reach: ReachSubtree, OverlayRules: rules}
}

// children is a child-units section naming the given direct children.
func children(units ...ChildUnitRequest) *ChildUnitsRequest {
	return &ChildUnitsRequest{Mode: ChildUnitsSelected, Units: units}
}

// entry is a child-units section naming one direct child, reached as that unit alone.
func entry(ouID string) *ChildUnitsRequest {
	return children(unit(ouID))
}

// entryWith is entry, with the named child holding the resource on the given terms.
func entryWith(ouID string, rules map[string]OverlayRule) *ChildUnitsRequest {
	return children(unitWith(ouID, rules))
}

// allChildren is a child-units section reaching everything beneath the initiator, less what it
// excludes.
func allChildren(excluded ...string) *ChildUnitsRequest {
	return &ChildUnitsRequest{Mode: ChildUnitsAll, ExcludedOUIDs: excluded}
}

// allChildrenWith is allChildren, with everything reached holding the resource on the given terms.
func allChildrenWith(rules map[string]OverlayRule, excluded ...string) *ChildUnitsRequest {
	return &ChildUnitsRequest{Mode: ChildUnitsAll, ExcludedOUIDs: excluded, OverlayRules: rules}
}

// root names the root organization unit of one tree.
func root(ouID string) RootUnitRequest {
	return RootUnitRequest{OUID: ouID}
}

// rootWith is root, holding the resource on the given terms.
func rootWith(ouID string, rules map[string]OverlayRule) RootUnitRequest {
	return RootUnitRequest{OUID: ouID, OverlayRules: rules}
}

// roots is an other-tree-roots section naming the given root units.
func roots(named ...RootUnitRequest) *OtherTreeRootsRequest {
	return &OtherTreeRootsRequest{Mode: OtherTreeRootsSelected, Units: named}
}

// allRoots is an other-tree-roots section reaching every other tree's root, less what it excludes.
func allRoots(excluded ...string) *OtherTreeRootsRequest {
	return &OtherTreeRootsRequest{Mode: OtherTreeRootsAll, ExcludedOUIDs: excluded}
}

// allUnits is the section reaching every organization unit, less what it excludes.
func allUnits(excluded ...string) *AllUnitsRequest {
	return &AllUnitsRequest{ExcludedOUIDs: excluded}
}

// allUnitsWith is allUnits, with everything reached holding the resource on the given terms.
func allUnitsWith(rules map[string]OverlayRule, excluded ...string) *AllUnitsRequest {
	return &AllUnitsRequest{ExcludedOUIDs: excluded, OverlayRules: rules}
}

// deploymentWideRequests are the two requests whose reach is not bounded by where the initiator
// sits, which only a resource file may make.
func deploymentWideRequests() []PolicyRequest {
	return []PolicyRequest{{AllUnits: allUnits()}, {OtherTreeRoots: allRoots()}}
}

// The one-hop rule: a policy may only name organization units directly beneath its initiator, so
// naming a grandchild, a sibling tree or the initiator itself is refused.
func (s *ServiceTestSuite) TestCreateRejectsTargetsThatAreNotDirectChildren() {
	tests := []struct {
		name  string
		ouID  string
		claim string
	}{
		{"a grandchild skips a hop", grandOU, "reaching two levels down is the child's decision"},
		{"a foreign tree", otherOU, "a target outside the initiator's tree is not beneath it"},
		{"a root above the initiator", rootOU, "an ancestor is not a child"},
		{"the initiator itself", ownerOU, "a policy cannot target its own initiator"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
				PolicyRequest{ChildUnits: entry(tt.ouID)})

			s.Require().NotNil(svcErr, tt.claim)
			s.Equal(ErrorInvalidTargetOU.Code, svcErr.Code)
		})
	}
}

// The ordinary case the one-hop rule allows.
func (s *ServiceTestSuite) TestCreateAcceptsADirectChildTarget() {
	_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, rootOU,
		PolicyRequest{ChildUnits: entry(childOU)})

	s.Require().Nil(svcErr)
}

// A unit carrying its subtree is still named one hop down; the depth beneath it comes from its reach.
func (s *ServiceTestSuite) TestCreateAcceptsADirectChildCarryingItsSubtree() {
	p, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, rootOU,
		PolicyRequest{ChildUnits: children(subtree(childOU), subtree(nestedOwnerOU))})

	s.Require().Nil(svcErr)
	s.Require().NotNil(p.ChildUnits)
	s.Equal([]ChildUnit{
		{OUID: childOU, Reach: ReachSubtree},
		{OUID: nestedOwnerOU, Reach: ReachSubtree},
	}, p.ChildUnits.Units)
}

// Each named organization unit carries its own overlay rules, so a repeat has no winner to pick.
// The pair differing only in reach is the same clash: one unit cannot both stop the resource and
// carry it on.
func (s *ServiceTestSuite) TestCreateRejectsARepeatedChildUnit() {
	tests := []struct {
		name string
		req  PolicyRequest
	}{
		{
			"the same organization unit twice",
			PolicyRequest{ChildUnits: children(unit(childOU), unit(childOU))},
		},
		{
			"differing only in the subtree",
			PolicyRequest{ChildUnits: children(unit(childOU), subtree(childOU))},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			// A rejected case writes nothing, but a regression does, and the policy it leaves
			// behind would fail the next case as a duplicate policy rather than as a repeat.
			s.SetupTest()

			_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, rootOU, tt.req)

			s.Require().NotNil(svcErr)
			s.Equal(ErrorInvalidTargetOU.Code, svcErr.Code)
			s.Contains(svcErr.ErrorDescription.DefaultValue, childOU+" is named more than once")
		})
	}
}

// A top unit is named once for the same reason: two entries would carry two sets of terms.
func (s *ServiceTestSuite) TestCreateRejectsARepeatedTopUnit() {
	_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
		PolicyRequest{OtherTreeRoots: roots(root(rootOU), root(rootOU))})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorInvalidTargetOU.Code, svcErr.Code)
	s.Contains(svcErr.ErrorDescription.DefaultValue, rootOU+" is named more than once")
}

// Root targeting names a tree root; an organization unit with ancestors is not one.
func (s *ServiceTestSuite) TestCreateRejectsANamedRootThatIsNotARoot() {
	_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
		PolicyRequest{OtherTreeRoots: roots(root(childOU))})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorInvalidTargetOU.Code, svcErr.Code)
}

// A root organization unit reaching other roots is the ordinary business-to-business case.
func (s *ServiceTestSuite) TestCreateAllowsARootOwnerToReachAnotherTree() {
	_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
		PolicyRequest{OtherTreeRoots: roots(root(otherOU))})

	s.Require().Nil(svcErr)
}

// An owner sitting inside a tree is what the configuration gates.
func (s *ServiceTestSuite) TestCreateRejectsCrossTreeReachFromANestedOwner() {
	tests := []struct {
		name string
		req  PolicyRequest
		// declared routes the row through the declarative path. The cross-tree gate runs there
		// too, so a declared policy is still refused; it is simply the only way these two grants
		// reach the gate at all.
		declared bool
	}{
		{"a named foreign root", PolicyRequest{OtherTreeRoots: roots(root(otherOU))}, false},
		{"every root", PolicyRequest{OtherTreeRoots: allRoots()}, true},
		{"every organization unit", PolicyRequest{AllUnits: allUnits()}, true},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			create := s.svc.CreatePolicy
			if tt.declared {
				create = s.declarative().CreateDeclarativePolicy
			}

			req := tt.req
			req.ID = declaredID
			_, svcErr := create(context.Background(), testType, testResource, nestedOwnerOU, req)

			s.Require().NotNil(svcErr)
			s.Equal(ErrorCrossTreeShareRestricted.Code, svcErr.Code)
			s.Contains(svcErr.ErrorDescription.DefaultValue, nestedOwnerOU+" is not a root organization unit")
		})
	}
}

// The initiator's own tree is not another tree. A unit inside a tree handing the resource up to its
// own root would let that root hand it back down over the unit's head, and a root naming itself
// reaches nobody, so the root of the initiator's own tree is refused either way.
func (s *ServiceTestSuite) TestCreateRejectsTheRootOfTheInitiatorsOwnTree() {
	tests := []struct {
		name  string
		owner string
	}{
		{"a unit inside the tree naming its root", nestedOwnerOU},
		{"a root naming itself", rootOU},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, tt.owner,
				PolicyRequest{OtherTreeRoots: roots(root(rootOU))})

			s.Require().NotNil(svcErr)
			s.Equal(ErrorInvalidTargetOU.Code, svcErr.Code)
			s.Contains(svcErr.ErrorDescription.DefaultValue, rootOU+" is the root of the initiator's own tree")
		})
	}
}

// Reaching every other tree's root leaves out the initiator's own tree for the same reason, whether
// or not the request says so. The root is recorded as excluded, so the stored policy and an export
// of it both state what is actually reached.
func (s *ServiceTestSuite) TestAllRootsLeavesOutTheInitiatorsOwnTree() {
	ctx := context.Background()
	// A unit inside a tree only reaches other trees where the deployment allows it.
	permissive := func(owner string) SharingServiceInterface {
		hierarchy, enumerator := testResolver(s.T())
		svc := newSharingService(mustMockStore(s.T()), newFileBasedStore(), hierarchy, enumerator,
			inlineTx(s.T()), nil, nil, true)
		svc.RegisterResourceType(&testDeclaration{owner: owner})
		return svc
	}

	s.Run("a unit inside a tree does not reach its own root", func() {
		svc := permissive(nestedOwnerOU)

		p, svcErr := svc.CreateDeclarativePolicy(ctx, testType, testResource, nestedOwnerOU,
			PolicyRequest{ID: declaredID, OtherTreeRoots: allRoots()})

		s.Require().Nil(svcErr)
		s.Require().NotNil(p.OtherTreeRoots)
		s.Equal([]string{rootOU}, p.OtherTreeRoots.ExcludedOUIDs)

		ownRoot, svcErr := svc.IsVisible(ctx, testType, testResource, rootOU)
		s.Require().Nil(svcErr)
		s.False(ownRoot, "the root of the owner's own tree is not another tree's root")

		otherRoot, svcErr := svc.IsVisible(ctx, testType, testResource, otherOU)
		s.Require().Nil(svcErr)
		s.True(otherRoot, "every other tree is still reached at its root")
	})

	s.Run("stating the exclusion as well does not record it twice", func() {
		p, svcErr := permissive(nestedOwnerOU).CreateDeclarativePolicy(ctx, testType, testResource,
			nestedOwnerOU, PolicyRequest{ID: declaredID, OtherTreeRoots: allRoots(otherOU, rootOU)})

		s.Require().Nil(svcErr)
		s.Equal([]string{otherOU, rootOU}, p.OtherTreeRoots.ExcludedOUIDs)
	})

	// A root is its own tree's root and always holds its own resource, so there is nothing to
	// withhold from it.
	s.Run("a root has nothing of its own to leave out", func() {
		p, svcErr := permissive(ownerOU).CreateDeclarativePolicy(ctx, testType, testResource,
			ownerOU, PolicyRequest{ID: declaredID, OtherTreeRoots: allRoots()})

		s.Require().Nil(svcErr)
		s.Empty(p.OtherTreeRoots.ExcludedOUIDs)
	})
}

// The cross-tree restriction is a deployment setting, so it can be turned off deliberately.
func (s *ServiceTestSuite) TestCreateAllowsCrossTreeReachWhenConfigured() {
	hierarchy, enumerator := testResolver(s.T())
	permissive := newSharingService(mustMockStore(s.T()), nil, hierarchy, enumerator,
		inlineTx(s.T()), nil, nil, true)
	permissive.RegisterResourceType(&testDeclaration{})

	_, svcErr := permissive.CreatePolicy(context.Background(), testType, testResource,
		nestedOwnerOU, PolicyRequest{OtherTreeRoots: roots(root(otherOU))})

	s.Require().Nil(svcErr)
}

// Editing a policy rebuilds its targets, so an edit is not a way around the one-hop rule.
func (s *ServiceTestSuite) TestUpdateRejectsATargetThatIsNotADirectChild() {
	created, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, rootOU,
		PolicyRequest{ChildUnits: entry(childOU)})
	s.Require().Nil(svcErr)

	_, svcErr = s.svc.UpdatePolicy(context.Background(), created.ID,
		PolicyRequest{ChildUnits: entry(grandOU), Version: created.Version})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorInvalidTargetOU.Code, svcErr.Code)
}

// The restriction applies to edits too, not only to the first create.
func (s *ServiceTestSuite) TestUpdateRejectsCrossTreeReachFromANestedOwner() {
	// childOU owns the resource from inside a tree, and starts by reaching only its own child.
	created, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, childOU,
		PolicyRequest{ChildUnits: entry(grandOU)})
	s.Require().Nil(svcErr)

	_, svcErr = s.svc.UpdatePolicy(context.Background(), created.ID, PolicyRequest{
		ChildUnits:     entry(grandOU),
		OtherTreeRoots: roots(root(otherOU)),
		Version:        created.Version,
	})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorCrossTreeShareRestricted.Code, svcErr.Code)
}

// A policy a resource file declares runs the identical validation, so a file cannot assert reach
// its initiator does not have.
func (s *ServiceTestSuite) TestCreateDeclarativeRejectsInvalidTargets() {
	hierarchy, enumerator := testResolver(s.T())
	declSvc := newSharingService(mustMockStore(s.T()), newFileBasedStore(), hierarchy, enumerator,
		inlineTx(s.T()), nil, nil, false)
	declSvc.RegisterResourceType(&testDeclaration{})

	tests := []struct {
		name  string
		owner string
		req   PolicyRequest
		code  string
	}{
		{
			"a grandchild skips a hop", rootOU,
			PolicyRequest{ChildUnits: entry(grandOU)}, ErrorInvalidTargetOU.Code,
		},
		{
			"a nested owner reaching a foreign tree", nestedOwnerOU,
			PolicyRequest{OtherTreeRoots: roots(root(otherOU))}, ErrorCrossTreeShareRestricted.Code,
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			req := tt.req
			req.ID = declaredID
			_, svcErr := declSvc.CreateDeclarativePolicy(context.Background(), testType, testResource,
				tt.owner, req)

			s.Require().NotNil(svcErr)
			s.Equal(tt.code, svcErr.Code)
		})
	}
}

// buildFrontierChain hands the resource down a branch one organization unit at a time.
//
// Every policy names the unit below it and stops there, which makes each named unit a frontier
// free to hand the resource on in turn. Each unit is covered by exactly one policy, so the bound
// at the bottom is whatever the tightest step above it allows.
func (s *ServiceTestSuite) buildFrontierChain() (upper, mid, reshare Policy) {
	ctx := context.Background()
	// Only the owner names a bound; every reshare below inherits it, which is what lets a narrowing
	// anywhere above show up at the bottom.
	inherit := map[string]OverlayRule{"assignments": {Editable: true}}

	_, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, ownerOU,
		PolicyRequest{OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{
			"assignments": {Editable: true, AllowedValues: members("a", "b", "c")},
		}))})
	s.Require().Nil(svcErr)

	upper, svcErr = s.svc.CreatePolicy(ctx, testType, testResource, ownerOU, PolicyRequest{
		InitiatingOUID: rootOU,
		ChildUnits:     entryWith(childOU, inherit),
	})
	s.Require().Nil(svcErr)

	mid, svcErr = s.svc.CreatePolicy(ctx, testType, testResource, ownerOU, PolicyRequest{
		InitiatingOUID: childOU,
		ChildUnits:     entryWith(grandOU, inherit),
	})
	s.Require().Nil(svcErr)

	reshare, svcErr = s.svc.CreatePolicy(ctx, testType, testResource, ownerOU, PolicyRequest{
		InitiatingOUID: grandOU,
		ChildUnits:     entryWith(greatOU, inherit),
	})
	s.Require().Nil(svcErr)

	s.Require().Equal([]string{"a", "b", "c"}, s.resolvedBound(reshare.ID),
		"the reshare starts at the owner's bound, inherited down the chain")
	return upper, mid, reshare
}

// resolvedBound reads the stored allowed set of a policy's assignments rule.
func (s *ServiceTestSuite) resolvedBound(policyID string) []string {
	p, svcErr := s.svc.GetPolicy(context.Background(), policyID)
	s.Require().Nil(svcErr)
	for _, r := range p.Rules {
		if r.FieldKey == "assignments" {
			s.Require().NotNil(r.Resolved.AllowedValues)
			return *r.Resolved.AllowedValues
		}
	}
	s.Require().Fail("no assignments rule stored on " + policyID)
	return nil
}

// Narrowing any policy on the chain has to reach the reshare beneath it, however many hops down.
func (s *ServiceTestSuite) TestUpdateRematerializesDownTheChain() {
	narrow := map[string]OverlayRule{"assignments": {Editable: true, AllowedValues: members("a")}}

	s.Run("narrowing the policy two hops up", func() {
		s.SetupTest()
		upper, _, reshare := s.buildFrontierChain()

		_, svcErr := s.svc.UpdatePolicy(context.Background(), upper.ID, PolicyRequest{
			InitiatingOUID: rootOU,
			ChildUnits:     entryWith(childOU, narrow),
			Version:        upper.Version,
		})
		s.Require().Nil(svcErr)

		s.Equal([]string{"a"}, s.resolvedBound(reshare.ID))
	})

	s.Run("narrowing the policy one hop up", func() {
		s.SetupTest()
		_, mid, reshare := s.buildFrontierChain()

		_, svcErr := s.svc.UpdatePolicy(context.Background(), mid.ID, PolicyRequest{
			InitiatingOUID: childOU,
			ChildUnits:     entryWith(grandOU, narrow),
			Version:        mid.Version,
		})
		s.Require().Nil(svcErr)

		s.Equal([]string{"a"}, s.resolvedBound(reshare.ID))
	})
}

// Recomputing every reshare must not rewrite the ones that did not change, or an unrelated edit
// would bump their version and fail a concurrent editor holding a perfectly current read.
func (s *ServiceTestSuite) TestUpdateLeavesUnaffectedPoliciesAtTheirVersion() {
	upper, _, reshare := s.buildFrontierChain()
	narrowed := PolicyRequest{
		InitiatingOUID: rootOU,
		ChildUnits: entryWith(childOU, map[string]OverlayRule{
			"assignments": {
				Editable:      true,
				AllowedValues: members("a"),
			},
		}),
	}

	narrowed.Version = upper.Version
	updated, svcErr := s.svc.UpdatePolicy(context.Background(), upper.ID, narrowed)
	s.Require().Nil(svcErr)

	afterChange, svcErr := s.svc.GetPolicy(context.Background(), reshare.ID)
	s.Require().Nil(svcErr)
	s.Greater(afterChange.Version, reshare.Version, "a reshare whose ceiling moved is rewritten")

	// The same edit again resolves to the same rules, so nothing beneath it should be touched.
	narrowed.Version = updated.Version
	_, svcErr = s.svc.UpdatePolicy(context.Background(), upper.ID, narrowed)
	s.Require().Nil(svcErr)

	afterNoChange, svcErr := s.svc.GetPolicy(context.Background(), reshare.ID)
	s.Require().Nil(svcErr)
	s.Equal(afterChange.Version, afterNoChange.Version, "an unchanged reshare keeps its version")
}

// A declared policy and a stored one can only collide on id through a uuid collision, but the
// export has to stay total if they ever do: one must not silently stand in for the other.
func (s *ServiceTestSuite) TestExportKeepsBothPoliciesWhenIDsCollide() {
	declStore := newFileBasedStore()
	hierarchy, enumerator := testResolver(s.T())
	svc := newSharingService(mustMockStore(s.T()), declStore, hierarchy, enumerator,
		inlineTx(s.T()), nil, nil, false)
	svc.RegisterResourceType(&testDeclaration{})

	stored, svcErr := svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
		PolicyRequest{OtherTreeRoots: roots(root(rootOU))})
	s.Require().Nil(svcErr)

	declStore.seed(Policy{
		ID:             stored.ID,
		ResourceType:   testType,
		ResourceID:     testResource,
		OwningOUID:     ownerOU,
		InitiatingOUID: otherOU,
		Stage:          stageShare,
		Declared:       true,
		OtherTreeRoots: &OtherTreeRoots{Mode: OtherTreeRootsSelected, Units: []string{otherOU}},
	})

	exported, svcErr := svc.ExportPolicies(context.Background(), testType, testResource)
	s.Require().Nil(svcErr)

	s.Require().Len(exported, 2)
	s.ElementsMatch([]string{ownerOU, otherOU},
		[]string{exported[0].InitiatingOUID, exported[1].InitiatingOUID},
		"one policy stood in for the other instead of both being exported")
}

// cacheState is the in-memory state behind a generated cache mock, along with the read and write
// counts a test needs to tell a recomputed answer from a served one. The mock supplies the
// interface; this supplies the behavior, because a read that populates the cache has to be served
// from it the next time.
type cacheState[T any] struct {
	values map[string]T
	gets   int
	sets   int
}

// newMockCache returns a generated cache mock backed by fresh state, along with that state so a
// test can inspect it. Every method is wired as Maybe, since no test needs all eight.
func newMockCache[T any](t interface {
	mock.TestingT
	Cleanup(func())
}) (*cachemock.CacheInterfaceMock[T], *cacheState[T]) {
	st := &cacheState[T]{values: map[string]T{}}
	m := cachemock.NewCacheInterfaceMock[T](t)
	e := m.EXPECT()
	a := mock.Anything
	e.GetName().Return("mock-cache").Maybe()
	e.Get(a, a).RunAndReturn(st.Get).Maybe()
	e.Set(a, a, a).RunAndReturn(st.Set).Maybe()
	e.Delete(a, a).RunAndReturn(st.Delete).Maybe()
	e.Clear(a).RunAndReturn(st.Clear).Maybe()
	e.IsEnabled().Return(true).Maybe()
	e.GetStats().Return(cache.CacheStat{}).Maybe()
	e.CleanupExpired().Return().Maybe()
	return m, st
}

// Get reads a cached value, counting the read.
func (c *cacheState[T]) Get(_ context.Context, key cache.CacheKey) (T, bool) {
	c.gets++
	v, ok := c.values[key.Key]
	return v, ok
}

// Set writes a cached value, counting the write.
func (c *cacheState[T]) Set(_ context.Context, key cache.CacheKey, value T) error {
	c.sets++
	c.values[key.Key] = value
	return nil
}

// Delete drops one cached value.
func (c *cacheState[T]) Delete(_ context.Context, key cache.CacheKey) error {
	delete(c.values, key.Key)
	return nil
}

// Clear drops every cached value.
func (c *cacheState[T]) Clear(_ context.Context) error {
	c.values = map[string]T{}
	return nil
}

// The owner can see its own resource before anyone has shared anything, so visibility cannot be
// derived from the policies alone: there are none to derive it from.
func (s *ServiceTestSuite) TestOwnerSeesAResourceWithNoPolicies() {
	visible, svcErr := s.svc.IsVisible(context.Background(), testType, testResource, ownerOU)

	s.Require().Nil(svcErr)
	s.True(visible)
}

// An organization unit no policy reaches sees nothing, even with the resource present.
func (s *ServiceTestSuite) TestAStrangerSeesNothingWithNoPolicies() {
	visible, svcErr := s.svc.IsVisible(context.Background(), testType, testResource, otherOU)

	s.Require().Nil(svcErr)
	s.False(visible)
}

// A contract guard rather than a regression test for the short-circuit: while every policy for the
// resource is fetched, the engine still finds the owner on policies[0] and answers this correctly on
// its own. It becomes load-bearing once fetching is narrowed to the asking unit's chain, because a
// policy aimed at another tree would then not be fetched at all.
func (s *ServiceTestSuite) TestOwnerSeesAResourceSharedOnlyElsewhere() {
	s.share(nil)

	visible, svcErr := s.svc.IsVisible(context.Background(), testType, testResource, ownerOU)

	s.Require().Nil(svcErr)
	s.True(visible)
}

// A blanket section already reaches everything in its family, so the only edit open to it is a
// narrowing one. That holds for its overlay rules as much as for its reach: the error the service
// returns has always promised "exclusions or narrower overlay rules", and the rules half is what
// these cover.
func (s *ServiceTestSuite) TestUpdateHoldsABlanketPolicysRulesToNarrowOnly() {
	// blanketWith creates the owner's all-children policy, bounded to a and b.
	blanketWith := func() Policy {
		s.SetupTest()
		return s.storedAllChildren(map[string]OverlayRule{
			"assignments": {Editable: true, AllowedValues: members("a", "b")},
		})
	}

	rejected := []struct {
		name  string
		rules map[string]OverlayRule
		claim string
	}{
		{
			"dropping the rule entirely",
			nil,
			"the field would fall back to the type's default, which the rule was overriding",
		},
		{
			"dropping the bound but keeping the rule",
			map[string]OverlayRule{"assignments": {Editable: true}},
			"a rule with no bound reaches the whole universe",
		},
		{
			"growing the bound",
			map[string]OverlayRule{
				"assignments": {Editable: true, AllowedValues: members("a", "b", "c")},
			},
			"c was never within this policy's reach",
		},
	}
	for _, tt := range rejected {
		s.Run(tt.name, func() {
			p := blanketWith()

			_, svcErr := s.svc.UpdatePolicy(context.Background(), p.ID, PolicyRequest{
				InitiatingOUID: rootOU,
				ChildUnits:     allChildrenWith(tt.rules),
				Version:        p.Version,
			})

			s.Require().NotNil(svcErr, tt.claim)
			s.Equal(ErrorBlanketNarrowOnly.Code, svcErr.Code)
		})
	}

	s.Run("narrowing the bound is still allowed", func() {
		p := blanketWith()

		updated, svcErr := s.svc.UpdatePolicy(context.Background(), p.ID,
			PolicyRequest{InitiatingOUID: rootOU,
				ChildUnits: allChildrenWith(map[string]OverlayRule{
					"assignments": {Editable: true, AllowedValues: members("a")},
				}), Version: p.Version})

		s.Require().Nil(svcErr)
		s.Require().Len(updated.Rules, 1)
		s.Equal([]string{"a"}, *updated.Rules[0].Resolved.AllowedValues)
	})

	s.Run("pinning a field the policy left editable is a narrowing", func() {
		p := blanketWith()

		_, svcErr := s.svc.UpdatePolicy(context.Background(), p.ID,
			PolicyRequest{InitiatingOUID: rootOU,
				ChildUnits: allChildrenWith(map[string]OverlayRule{
					"assignments": {Editable: false, Value: members("a")},
				}), Version: p.Version})

		s.Require().Nil(svcErr)
	})

	// The rule belongs to the blanket section, not to a section naming units beside it. A named
	// top unit holds the resource on terms of its own, so those stay editable both ways.
	s.Run("a top unit named beside the blanket section may still grow its terms", func() {
		p := blanketWith()
		blanketRules := map[string]OverlayRule{
			"assignments": {Editable: true, AllowedValues: members("a", "b")},
		}

		named, svcErr := s.svc.UpdatePolicy(context.Background(), p.ID, PolicyRequest{
			ChildUnits: allChildrenWith(blanketRules),
			OtherTreeRoots: roots(rootWith(otherOU, map[string]OverlayRule{
				"assignments": {Editable: true, AllowedValues: members("a")},
			})),
			Version: p.Version,
		})
		s.Require().Nil(svcErr, "a selected section may be stated beside a blanket one")

		_, svcErr = s.svc.UpdatePolicy(context.Background(), p.ID, PolicyRequest{
			ChildUnits: allChildrenWith(blanketRules),
			OtherTreeRoots: roots(rootWith(otherOU, map[string]OverlayRule{
				"assignments": {Editable: true, AllowedValues: members("a", "b")},
			})),
			Version: named.Version,
		})
		s.Require().Nil(svcErr, "the named top unit's terms are not held to the blanket section's rule")

		// The blanket section beside it is still held to its own rule.
		_, svcErr = s.svc.UpdatePolicy(context.Background(), p.ID, PolicyRequest{
			ChildUnits:     allChildren(),
			OtherTreeRoots: roots(root(otherOU)),
			Version:        named.Version + 1,
		})
		s.Require().NotNil(svcErr)
		s.Equal(ErrorBlanketNarrowOnly.Code, svcErr.Code)
	})
}

// The narrow-only rule belongs to the blanket family alone. A selective policy may grow within the
// one-hop rule, and re-materialization is built to restore what an ancestor had clamped, so holding
// it to its own previous rules would make that one-way.
func (s *ServiceTestSuite) TestUpdateStillLetsASelectivePolicyWidenItsRules() {
	p, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
		PolicyRequest{OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{
			"assignments": {Editable: true, AllowedValues: members("a")},
		}))})
	s.Require().Nil(svcErr)

	updated, svcErr := s.svc.UpdatePolicy(context.Background(), p.ID,
		PolicyRequest{OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{
			"assignments": {Editable: true, AllowedValues: members("a", "b")},
		})), Version: p.Version})

	s.Require().Nil(svcErr)
	s.Require().Len(updated.Rules, 1)
	s.ElementsMatch([]string{"a", "b"}, *updated.Rules[0].Resolved.AllowedValues)
}

// A wrong answer that gets cached stays wrong for the life of the cache, so the owner's result must
// never reach it.
func (s *ServiceTestSuite) TestOwnerVisibilityIsNeverCached() {
	visibilityMock, visibility := newMockCache[bool](s.T())
	hierarchy, enumerator := testResolver(s.T())
	svc := newSharingService(mustMockStore(s.T()), nil, hierarchy, enumerator,
		inlineTx(s.T()), visibilityMock, nil, false)
	svc.RegisterResourceType(&testDeclaration{})

	for range 2 {
		visible, svcErr := svc.IsVisible(context.Background(), testType, testResource, ownerOU)
		s.Require().Nil(svcErr)
		s.True(visible)
	}

	s.Zero(visibility.sets, "the owner's answer was written to the cache")
}

// lateOwnerDeclaration resolves no owner until its owner field is set, which is what ownerOf
// reports as "not known" rather than as an error.
type lateOwnerDeclaration struct {
	*testDeclaration
	owner string
}

// OwningOUID reports no owner until the owner field is set.
func (d *lateOwnerDeclaration) OwningOUID(
	_ context.Context, _ string,
) (string, *tidcommon.ServiceError) {
	return d.owner, nil
}

// Ownership is asked before the cache is read, not merely kept out of it. While the resource type
// resolves no owner the policy-derived false is cached under the owner's own key, and only a policy
// write ever clears this cache, so a cache read placed first would keep serving that false long
// after ownership became resolvable.
func (s *ServiceTestSuite) TestOwnerIsAnsweredOverAStaleCachedDenial() {
	visibilityMock, visibility := newMockCache[bool](s.T())
	decl := &lateOwnerDeclaration{testDeclaration: &testDeclaration{}}
	hierarchy, enumerator := testResolver(s.T())
	svc := newSharingService(mustMockStore(s.T()), nil, hierarchy, enumerator, inlineTx(s.T()),
		visibilityMock, nil, false)
	svc.RegisterResourceType(decl)
	ctx := context.Background()

	visible, svcErr := svc.IsVisible(ctx, testType, testResource, ownerOU)
	s.Require().Nil(svcErr)
	s.Require().False(visible, "no owner is resolvable yet and no policy reaches this unit")
	s.Require().Equal(1, visibility.sets, "the denial is cached under the owner's own key")

	decl.owner = ownerOU

	visible, svcErr = svc.IsVisible(ctx, testType, testResource, ownerOU)
	s.Require().Nil(svcErr)
	s.True(visible, "the owner is answered rather than served the cached denial")
}

// One policy per organization unit is enforced by the database, not by the check that precedes the
// insert, so the request that loses the race has to be told which policy already holds the slot.
func (s *ServiceTestSuite) TestCreateNamesTheWinnerWhenTwoCreatesRace() {
	winner := Policy{
		ID:             "winning-policy",
		ResourceType:   testType,
		ResourceID:     testResource,
		OwningOUID:     ownerOU,
		InitiatingOUID: ownerOU,
		Stage:          stageShare,
		Version:        1,
	}
	s.store.beforeCreate = func() {
		s.store.policies[winner.ID] = winner
		s.store.failNext = errors.New("duplicate key value violates unique constraint")
		s.store.beforeCreate = nil
	}

	_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
		PolicyRequest{OtherTreeRoots: roots(root(rootOU))})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorPolicyExists.Code, svcErr.Code)
	s.Contains(svcErr.ErrorDescription.DefaultValue, winner.ID,
		"the refusal names the policy to edit instead of reporting a server error")
}

// A failure that is not a lost race still has to surface as one, or a real write fault would be
// reported as a routine conflict.
func (s *ServiceTestSuite) TestCreateStillReportsAGenuineWriteFailure() {
	s.store.failNext = errors.New("disk on fire")

	_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
		PolicyRequest{OtherTreeRoots: roots(root(rootOU))})

	s.Require().NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

// Deleting an all-children policy takes visibility away from every unit beneath the initiator, so
// each of them needs its state cleaned up.
func (s *ServiceTestSuite) TestDeleteCleansUpEveryOUBeneathAnAllChildrenTarget() {
	s.share(nil)
	reshare, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
		PolicyRequest{
			InitiatingOUID: rootOU,
			ChildUnits: allChildrenWith(map[string]OverlayRule{
				"assignments": {
					Editable: true,
				},
			}),
		})
	s.Require().Nil(svcErr)

	s.Require().Nil(s.svc.DeletePolicy(context.Background(), reshare.ID))

	notified := make([]string, 0, len(s.decl.lostCalls))
	for _, c := range s.decl.lostCalls {
		notified = append(notified, c.ouID)
	}
	// Every unit beneath rootOU, at any depth, not just the target's named anchor.
	s.ElementsMatch([]string{childOU, grandOU, greatOU, nestedOwnerOU}, notified,
		"every unit the policy reached lost visibility and must be cleaned up")
}

// A blanket target carries no organization unit id at all, so reading the targets alone cleans up
// nobody. Losing a root also cuts off everything beneath it.
func (s *ServiceTestSuite) TestDeleteCleansUpAfterABlanketTarget() {
	p := s.storedAllChildren(map[string]OverlayRule{"assignments": {Editable: true}})

	s.Require().Nil(s.svc.DeletePolicy(context.Background(), p.ID))

	notified := make([]string, 0, len(s.decl.lostCalls))
	for _, c := range s.decl.lostCalls {
		notified = append(notified, c.ouID)
	}
	s.ElementsMatch([]string{childOU, grandOU, greatOU, nestedOwnerOU}, notified,
		"an all-children target reaches the issuer's whole subtree, the issuer itself excluded")
}

// A subtree target names its anchor, but reaches everything under it too.
func (s *ServiceTestSuite) TestDeleteCleansUpBeneathASubtreeTarget() {
	s.share(nil)
	p, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
		PolicyRequest{
			InitiatingOUID: rootOU,
			ChildUnits: children(subtreeWith(childOU, map[string]OverlayRule{
				"assignments": {
					Editable: true,
				},
			})),
		})
	s.Require().Nil(svcErr)

	s.Require().Nil(s.svc.DeletePolicy(context.Background(), p.ID))

	notified := make([]string, 0, len(s.decl.lostCalls))
	for _, c := range s.decl.lostCalls {
		notified = append(notified, c.ouID)
	}
	s.ElementsMatch([]string{childOU, grandOU, greatOU}, notified)
}

// Resolution inside a write must not read the cache, or it applies the ceiling as it stood before
// the edit, and must not populate it, or a rolled-back transaction leaves its state behind.
func (s *ServiceTestSuite) TestWritesDoNotConsultTheOverlayCache() {
	overlayMock, overlay := newMockCache[ResolvedOverlay](s.T())
	hierarchy, enumerator := testResolver(s.T())
	svc := newSharingService(s.store, nil, hierarchy, enumerator, inlineTx(s.T()), nil, overlayMock, false)
	svc.RegisterResourceType(&testDeclaration{})
	ctx := context.Background()

	owner, svcErr := svc.CreatePolicy(ctx, testType, testResource, ownerOU,
		PolicyRequest{OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{
			"assignments": {Editable: true, AllowedValues: members("a", "b")},
		}))})
	s.Require().Nil(svcErr)

	overlay.gets, overlay.sets = 0, 0

	// A reshare resolves its initiator's ceiling, which is exactly the read that used to be cached.
	_, svcErr = svc.CreatePolicy(ctx, testType, testResource, ownerOU, PolicyRequest{
		InitiatingOUID: rootOU,
		ChildUnits: entryWith(childOU, map[string]OverlayRule{
			"assignments": {
				Editable: true,
			},
		}),
	})
	s.Require().Nil(svcErr)

	s.Zero(overlay.gets, "the write path read the cache")
	s.Zero(overlay.sets, "the write path populated the cache from inside the transaction")
	s.NotNil(owner)
}

// The cached entry point still caches, so the fix does not simply disable the cache.
func (s *ServiceTestSuite) TestReadsStillUseTheOverlayCache() {
	overlayMock, overlay := newMockCache[ResolvedOverlay](s.T())
	hierarchy, enumerator := testResolver(s.T())
	svc := newSharingService(s.store, nil, hierarchy, enumerator, inlineTx(s.T()), nil, overlayMock, false)
	svc.RegisterResourceType(&testDeclaration{})
	ctx := context.Background()

	_, svcErr := svc.CreatePolicy(ctx, testType, testResource, ownerOU, PolicyRequest{
		OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{
			"assignments": {
				Editable: true,
			},
		})),
	})
	s.Require().Nil(svcErr)
	overlay.sets = 0

	_, svcErr = svc.ResolveOverlayRules(ctx, testType, testResource, rootOU)
	s.Require().Nil(svcErr)
	s.Equal(1, overlay.sets, "a read populates the cache")

	_, svcErr = svc.ResolveOverlayRules(ctx, testType, testResource, rootOU)
	s.Require().Nil(svcErr)
	s.Equal(1, overlay.sets, "a second read is served from it")
}

// A type declaring a hierarchical field has to resolve a separator for it. Both ways of failing to
// are refused as an internal failure rather than defaulted, because comparing such a field with no
// separator is raw string prefixing: a policy bounded to "billing" would hand over "billingx".
//
// Refusing is what makes the capability required in practice. A resource type that skipped it while
// the framework defaulted would ship a policy that quietly grants more than it names.
func (s *ServiceTestSuite) TestAHierarchicalFieldWithoutAResolvedDelimiterIsRefused() {
	for _, tc := range []struct {
		name string
		decl ResourceOverlayFieldDeclaration
	}{
		{"the capability is not implemented", &hierarchyWithoutDelimiter{}},
		{"the capability resolves an empty separator", &emptyDelimiterDeclaration{}},
	} {
		s.Run(tc.name, func() {
			hierarchy, enumerator := testResolver(s.T())
			svc := newSharingService(mustMockStore(s.T()), newFileBasedStore(), hierarchy, enumerator,
				inlineTx(s.T()), nil, nil, false)
			svc.RegisterResourceType(tc.decl)

			_, svcErr := svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
				PolicyRequest{
					OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{
						"permissions": {Editable: false, Value: members("billing")},
					}))})

			s.Require().NotNil(svcErr, "the field cannot be compared, so the policy cannot be written")
			s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
		})
	}
}

// A hierarchy compared with no delimiter is raw string prefixing, under which a sibling path that
// merely starts with the same characters would be treated as living beneath it.
func (s *ServiceTestSuite) TestHierarchyNarrowingUsesTheResourceTypeDelimiter() {
	// reshareWithPath shares from the owner bounded to "billing", then reshares asking for path.
	reshareWithPath := func(path string) *tidcommon.ServiceError {
		s.SetupTest()
		ctx := context.Background()
		_, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, ownerOU,
			PolicyRequest{
				OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{
					"permissions": {Editable: false, Value: members("billing")},
				}))})
		s.Require().Nil(svcErr)

		_, svcErr = s.svc.CreatePolicy(ctx, testType, testResource, ownerOU,
			PolicyRequest{InitiatingOUID: rootOU, ChildUnits: entryWith(childOU, map[string]OverlayRule{
				"permissions": {Editable: false, Value: members(path)},
			})})
		return svcErr
	}

	s.Run("a path beneath the bound is within it", func() {
		s.Nil(reshareWithPath("billing/invoice"))
	})

	s.Run("the bound itself is within it", func() {
		s.Nil(reshareWithPath("billing"))
	})

	s.Run("a sibling sharing a character prefix is not", func() {
		svcErr := reshareWithPath("billingx")
		s.Require().NotNil(svcErr, "billingx does not live beneath billing")
		s.Equal(ErrorRuleWidens.Code, svcErr.Code)
	})

	// The engine defaults to ":" when no delimiter is resolved, so a path joined with it must not
	// be read as a descendant of a resource type that separates with "/".
	s.Run("the engine default separator is not the resource type's", func() {
		svcErr := reshareWithPath("billing:invoice")
		s.Require().NotNil(svcErr)
		s.Equal(ErrorRuleWidens.Code, svcErr.Code)
	})
}

// An organization unit the resource never reached has nothing it may do with it. Answering with the
// type's declared defaults would read as though it held the resource on default terms.
func (s *ServiceTestSuite) TestResolveGivesAnUnreachedOUNoRules() {
	s.share(nil)

	resolved, svcErr := s.svc.ResolveOverlayRules(context.Background(), testType, testResource, otherOU)

	s.Require().Nil(svcErr)
	s.False(resolved.Visible, "no policy reaches this organization unit")
	s.Empty(resolved.Rules, "an organization unit that cannot see the resource is given no rules")
	s.Empty(resolved.Sources)
	s.Empty(resolved.PolicyIDs)
}

// The owner always holds its own resource, so it is answered even with no policy at all.
func (s *ServiceTestSuite) TestResolveAnswersTheOwnerWithNoPolicy() {
	resolved, svcErr := s.svc.ResolveOverlayRules(context.Background(), testType, testResource, ownerOU)

	s.Require().Nil(svcErr)
	s.True(resolved.Visible)
}

// A reached organization unit still falls back to the declared defaults for fields no policy named.
func (s *ServiceTestSuite) TestResolveStillDefaultsForAReachedOU() {
	s.share(nil)

	resolved, svcErr := s.svc.ResolveOverlayRules(context.Background(), testType, testResource, rootOU)

	s.Require().Nil(svcErr)
	s.True(resolved.Visible)
	s.Equal(SourceDefault, resolved.Sources["permissions"])
}

func (s *ServiceTestSuite) TestListOverlayValuesReturnsWhatEveryUnitHolds() {
	p := s.storedAllChildren(map[string]OverlayRule{"assignments": {Editable: true}})
	s.Require().NotNil(p)
	s.Require().NoError(s.store.SetOverlayValue(
		context.Background(), testType, testResource, childOU, "assignments", []string{"a"}))
	s.Require().NoError(s.store.SetOverlayValue(
		context.Background(), testType, testResource, grandOU, "assignments", []string{"b", "c"}))

	values, svcErr := s.svc.ListOverlayValues(context.Background(), testType, testResource)

	s.Require().Nil(svcErr)
	s.Equal(map[string]map[string][]string{
		childOU: {"assignments": {"a"}},
		grandOU: {"assignments": {"b", "c"}},
	}, values)
}

func (s *ServiceTestSuite) TestListOverlayValuesOfAResourceNoUnitHoldsAnyFor() {
	values, svcErr := s.svc.ListOverlayValues(context.Background(), testType, testResource)

	s.Require().Nil(svcErr)
	s.Empty(values)
}

// An edit narrows reach as much as a delete does, so a unit an exclusion carves out has to be
// cleaned up exactly as one whose policy was removed.
func (s *ServiceTestSuite) TestUpdateCleansUpAfterAnExclusionRemovesReach() {
	p := s.storedAllChildren(map[string]OverlayRule{"assignments": {Editable: true}})
	s.Require().NoError(s.store.SetOverlayValue(
		context.Background(), testType, testResource, childOU, "assignments", []string{"a"}))

	// The rule is carried through unchanged: leaving it out would be a widening, which a blanket
	// policy refuses, and this test is about the exclusion rather than the rules.
	_, svcErr := s.svc.UpdatePolicy(context.Background(), p.ID, PolicyRequest{
		InitiatingOUID: rootOU,
		ChildUnits: allChildrenWith(map[string]OverlayRule{
			"assignments": {
				Editable: true,
			},
		}, childOU),
		Version: p.Version,
	})
	s.Require().Nil(svcErr)

	notified := make([]string, 0, len(s.decl.lostCalls))
	for _, c := range s.decl.lostCalls {
		notified = append(notified, c.ouID)
	}
	s.Contains(notified, childOU, "the excluded unit lost the resource and must be cleaned up")
	s.Empty(s.store.values[string(testType)+testResource+childOU],
		"its own values for the resource go with it")
}

// A unit that goes dark cannot hold up what it shared onward, so the loss has to follow the
// reshares it issued rather than stopping at the edited policy's own targets.
func (s *ServiceTestSuite) TestCleanUpCascadesThroughReshares() {
	owner := s.share(map[string]OverlayRule{"assignments": {Editable: true}})
	_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
		PolicyRequest{
			InitiatingOUID: rootOU,
			ChildUnits: children(unitWith(childOU, map[string]OverlayRule{
				"assignments": {
					Editable: true,
				},
			})),
		})
	s.Require().Nil(svcErr)
	s.decl.lostCalls = nil

	// Removing the owner's policy takes rootOU's visibility, and childOU only ever had the
	// resource through the policy rootOU issued.
	s.Require().Nil(s.svc.DeletePolicy(context.Background(), owner.ID))

	notified := make([]string, 0, len(s.decl.lostCalls))
	for _, c := range s.decl.lostCalls {
		notified = append(notified, c.ouID)
	}
	s.Contains(notified, rootOU, "the unit the removed policy named lost the resource")
	s.Contains(notified, childOU, "and so did the unit reached only through that unit's reshare")
}

// A unit can be reached twice by one cascade: once because the removed policy's target covered it,
// and again because a reshare issued beneath that target named it. The hook is called once per unit
// all the same, which is what its contract promises a resource type. Calling it twice would run a
// type's cleanup a second time against state the first call already dropped.
func (s *ServiceTestSuite) TestAUnitReachedTwiceByOneCascadeIsNotifiedOnce() {
	ctx := context.Background()
	// The owner's target carries rootOU's whole subtree, so childOU is covered by it directly.
	owner, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, ownerOU, PolicyRequest{
		OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{
			"assignments": {
				Editable: true,
			},
		})),
	})
	s.Require().Nil(svcErr)
	// And rootOU names childOU again in a reshare of its own, so the cascade reaches it a second
	// time when rootOU goes dark.
	_, svcErr = s.svc.CreatePolicy(ctx, testType, testResource, ownerOU, PolicyRequest{
		InitiatingOUID: rootOU,
		ChildUnits: children(subtreeWith(childOU, map[string]OverlayRule{
			"assignments": {
				Editable: true,
			},
		})),
	})
	s.Require().Nil(svcErr)
	s.decl.lostCalls = nil

	s.Require().Nil(s.svc.DeletePolicy(ctx, owner.ID))

	perUnit := map[string]int{}
	for _, c := range s.decl.lostCalls {
		perUnit[c.ouID]++
	}
	s.Require().Contains(perUnit, childOU, "childOU lost the resource by both routes")
	for ouID, calls := range perUnit {
		s.Equal(1, calls, "the hook fires once per unit, and "+ouID+" was notified "+
			"more than once")
	}
}

// A resource type that stores its units' values elsewhere is called instead of the framework's own
// table, since the framework holds nothing for it to delete.
func (s *ServiceTestSuite) TestOverlayCleanupIsOverridablePerResourceType() {
	storeMock, store := newMockStore(s.T())
	decl := &cleanerDeclaration{}
	hierarchy, enumerator := testResolver(s.T())
	svc := newSharingService(storeMock, nil, hierarchy, enumerator, inlineTx(s.T()), nil, nil, false)
	svc.RegisterResourceType(decl)

	p, svcErr := svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
		PolicyRequest{OtherTreeRoots: roots(root(rootOU))})
	s.Require().Nil(svcErr)
	s.Require().NoError(store.SetOverlayValue(
		context.Background(), testType, testResource, rootOU, "assignments", []string{"a"}))

	s.Require().Nil(svc.DeletePolicy(context.Background(), p.ID))

	s.Contains(decl.cleaned, rootOU, "the type's own cleaner was called for the unit that lost it")
	s.NotEmpty(store.values[string(testType)+testResource+rootOU],
		"and the framework left its own table alone, since this type does not use it")
}

// ownerlessDeclaration is a resource type that never implements OwnerResolver, which the framework
// cannot work without: ownership is asked of the type and read nowhere else.
type ownerlessDeclaration struct {
	fields []FieldDeclaration
}

func (d *ownerlessDeclaration) ResourceType() ResourceType { return testType }
func (d *ownerlessDeclaration) Fields() []FieldDeclaration { return d.fields }

// A type that cannot answer who owns a resource is refused at registration rather than onboarded.
//
// Onboarding it would answer its owner with a denial: the chain-scoped fetch returns the policies
// bearing on the asking organization unit, and an owner's own policies point at other units, so the
// owner's question fetches nothing and nothing else knows who the owner is. Refusing is louder,
// because the first call then says the type is not registered.
func (s *ServiceTestSuite) TestATypeThatCannotResolveOwnershipIsNotRegistered() {
	ctx := context.Background()
	hierarchy, enumerator := testResolver(s.T())
	svc := newSharingService(mustMockStore(s.T()), newFileBasedStore(), hierarchy, enumerator,
		inlineTx(s.T()), nil, nil, false)

	svc.RegisterResourceType(&ownerlessDeclaration{})

	_, svcErr := svc.CreatePolicy(ctx, testType, testResource, rootOU, PolicyRequest{
		ChildUnits: entry(childOU),
	})
	s.Require().NotNil(svcErr, "the type never registered, so nothing can be shared for it")
	s.Equal(ErrorResourceTypeNotRegistered.Code, svcErr.Code)
}

// The overlay cache must not hand the owner a denial that was computed while the resource type
// could not yet say who the owner was. Only a policy write clears that cache, so the owner would be
// told it holds nothing about its own resource for as long as the entry survived.
func (s *ServiceTestSuite) TestResolveOverlayRulesNeverServesTheOwnerAStaleDenial() {
	decl := &unresolvedOwnerDeclaration{}
	hierarchy, enumerator := testResolver(s.T())
	overlayMock, overlay := newMockCache[ResolvedOverlay](s.T())
	svc := newSharingService(mustMockStore(s.T()), nil, hierarchy, enumerator, inlineTx(s.T()), nil, overlayMock, false)
	svc.RegisterResourceType(decl)

	// Ownership is unresolvable, so the owner's own answer is a denial, and it lands in the cache.
	first, svcErr := svc.ResolveOverlayRules(context.Background(), testType, testResource, ownerOU)
	s.Require().Nil(svcErr)
	s.Require().False(first.Visible)
	s.Require().NotEmpty(overlay.values, "the denial was cached under the owner's own key")

	decl.resolvable = true

	second, svcErr := svc.ResolveOverlayRules(context.Background(), testType, testResource, ownerOU)
	s.Require().Nil(svcErr)
	s.True(second.Owned, "the owner is recognized once the resource type can answer")
	s.True(second.Visible, "and is not served the denial cached while ownership was unknown")
}

// Everyone else keeps their cached answer, because it never depended on ownership being resolvable.
func (s *ServiceTestSuite) TestResolveOverlayRulesStillServesTheCacheToNonOwners() {
	hierarchy, enumerator := testResolver(s.T())
	overlayMock, overlay := newMockCache[ResolvedOverlay](s.T())
	svc := newSharingService(s.store, nil, hierarchy, enumerator, inlineTx(s.T()), nil, overlayMock, false)
	svc.RegisterResourceType(s.decl)

	_, svcErr := svc.ResolveOverlayRules(context.Background(), testType, testResource, childOU)
	s.Require().Nil(svcErr)
	setsAfterFirst := overlay.sets

	_, svcErr = svc.ResolveOverlayRules(context.Background(), testType, testResource, childOU)
	s.Require().Nil(svcErr)

	s.Equal(setsAfterFirst, overlay.sets, "the second read was served from the cache")
}

// A reshare that carries no overlay rules must come out of re-materialization untouched. Rewriting
// it would bump a version nothing changed, and the next concurrent editor holding a current read of
// that reshare would fail on a mismatch it had no part in.
func (s *ServiceTestSuite) TestRematerializeLeavesARuleLessReshareAlone() {
	owner := s.share(map[string]OverlayRule{"assignments": {Editable: true}})

	reshare, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
		PolicyRequest{InitiatingOUID: rootOU, ChildUnits: children(unit(childOU))})
	s.Require().Nil(svcErr)
	s.Require().Empty(reshare.Rules, "this reshare carries no overlay rules at all")
	versionBefore := s.store.policies[reshare.ID].Version

	// Edit the owner's policy, which re-materializes every reshare of the resource.
	_, svcErr = s.svc.UpdatePolicy(context.Background(), owner.ID, PolicyRequest{
		OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{
			"assignments": {
				Editable: true,
			},
		})),
		Version: owner.Version,
	})
	s.Require().Nil(svcErr)

	s.Equal(versionBefore, s.store.policies[reshare.ID].Version,
		"a reshare with nothing to rebuild must not be rewritten")
}

// Reaching every child unit names organization units the way a selected section does, one hop
// below the issuer, so that is all it may carve out.
func (s *ServiceTestSuite) TestAllChildUnitsMayOnlyExcludeADirectChild() {
	cases := []struct {
		name string
		// wantCode is empty where the exclusion is accepted.
		wantCode string
		excluded string
	}{
		{name: "a direct child", excluded: childOU},
		{
			// Carving out a grandchild decides for the child over its head, and beneath a cascading
			// grant that child holds no policy of its own to reverse it with.
			name:     "a grandchild",
			wantCode: ErrorExclusionNotADirectChild.Code,
			excluded: grandOU,
		},
		{
			name:     "a unit in another tree",
			wantCode: ErrorExclusionNotADirectChild.Code,
			excluded: otherOU,
		},
	}

	for _, tt := range cases {
		s.Run(tt.name, func() {
			s.SetupTest()
			s.share(nil)

			_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
				PolicyRequest{InitiatingOUID: rootOU, ChildUnits: allChildren(tt.excluded)})

			if tt.wantCode == "" {
				s.Require().Nil(svcErr)
				return
			}
			s.Require().NotNil(svcErr)
			s.Equal(tt.wantCode, svcErr.Code)
		})
	}
}

// An exclusion only means something inside the reach of the section carrying it. Every tree is
// reached at its top unit and no deeper, so a unit below one is not there to withhold.
func (s *ServiceTestSuite) TestEveryTreeMayOnlyExcludeATopUnit() {
	_, svcErr := s.declarative().CreateDeclarativePolicy(context.Background(), testType, testResource,
		ownerOU, PolicyRequest{ID: declaredID, OtherTreeRoots: allRoots(childOU)})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorExclusionOutOfReach.Code, svcErr.Code)

	declared, svcErr := s.declarative().CreateDeclarativePolicy(context.Background(), testType,
		testResource, ownerOU, PolicyRequest{ID: declaredID, OtherTreeRoots: allRoots(rootOU)})

	s.Require().Nil(svcErr)
	s.Require().NotNil(declared.OtherTreeRoots)
	s.Equal([]string{rootOU}, declared.OtherTreeRoots.ExcludedOUIDs)

	visible, svcErr := s.svc.IsVisible(context.Background(), testType, testResource, rootOU)
	s.Require().Nil(svcErr)
	s.False(visible, "the excluded top unit is withheld")
	visible, svcErr = s.svc.IsVisible(context.Background(), testType, testResource, otherOU)
	s.Require().Nil(svcErr)
	s.True(visible, "and every other tree is still reached at its top unit")
}

// A deployment-wide policy is not bounded by where its issuer sits, so the one-hop rule has nothing
// to say about what it may carve out: any unit at all is a valid thing for it to withhold.
func (s *ServiceTestSuite) TestDeploymentWidePolicyMayExcludeAnyUnit() {
	_, svcErr := s.declarative().CreateDeclarativePolicy(context.Background(), testType, testResource,
		ownerOU, PolicyRequest{
			ID:       declaredID,
			AllUnits: allUnits(otherOU, grandOU),
		})

	s.Require().Nil(svcErr)
}

// A unit that has handed the resource on cannot have the reach above it widened over its head:
// everything it granted would then be covered twice.
func (s *ServiceTestSuite) TestEditCannotReachPastAUnitThatSharedOn() {
	ctx := context.Background()
	s.share(nil)

	upper, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, ownerOU,
		PolicyRequest{InitiatingOUID: rootOU, ChildUnits: entry(childOU)})
	s.Require().Nil(svcErr)

	_, svcErr = s.svc.CreatePolicy(ctx, testType, testResource, ownerOU,
		PolicyRequest{InitiatingOUID: childOU, ChildUnits: entry(grandOU)})
	s.Require().Nil(svcErr)

	_, svcErr = s.svc.UpdatePolicy(ctx, upper.ID, PolicyRequest{
		InitiatingOUID: rootOU,
		ChildUnits:     children(subtree(childOU)),
		Version:        upper.Version,
	})

	s.Require().NotNil(svcErr, "childOU has already shared the resource on")
	s.Equal(ErrorReshareNotPermitted.Code, svcErr.Code)

	_, covering, svcErr := s.svc.(*sharingService).resolveVisibility(ctx, testType, testResource, ownerOU, grandOU)
	s.Require().Nil(svcErr)
	s.Len(covering, 1, "the refusal is what keeps exactly one policy covering each unit")
}

// What strips a unit of its standing to hand the resource on is a grant that carries on past it. A
// grant that stops at the unit it names does not, and neither does one the unit is excluded from:
// an exclusion takes everything beneath it out of reach.
func (s *ServiceTestSuite) TestOnlyAGrantThatCarriesOnPastAUnitReachesIt() {
	chainOf := map[string][]string{
		childOU:       {rootOU, childOU},
		grandOU:       {rootOU, childOU, grandOU},
		nestedOwnerOU: {rootOU, nestedOwnerOU},
		otherOU:       {otherOU},
	}
	issuedByRoot := func(p Policy) []grant {
		p.InitiatingOUID = rootOU
		return p.grants()
	}
	allChildUnits := func(excluded ...string) []grant {
		return issuedByRoot(Policy{ChildUnits: &ChildUnits{Mode: ChildUnitsAll, ExcludedOUIDs: excluded}})
	}
	namedChild := func(reach UnitReach) []grant {
		return issuedByRoot(Policy{ChildUnits: &ChildUnits{
			Mode: ChildUnitsSelected, Units: []ChildUnit{{OUID: childOU, Reach: reach}},
		}})
	}
	allUnits := func(excluded ...string) []grant {
		return issuedByRoot(Policy{AllUnits: &AllUnits{ExcludedOUIDs: excluded}})
	}

	tests := []struct {
		name   string
		grants []grant
		ouID   string
		want   bool
	}{
		{"all child units reaches a child", allChildUnits(), childOU, true},
		{"all child units reaches a grandchild", allChildUnits(), grandOU, true},
		{"all child units does not reach another tree", allChildUnits(), otherOU, false},
		{"an excluded child is not reached", allChildUnits(childOU), childOU, false},
		{"nor is anything beneath it", allChildUnits(childOU), grandOU, false},
		{"its sibling still is", allChildUnits(childOU), nestedOwnerOU, true},
		{"a child named with its subtree is reached", namedChild(ReachSubtree), childOU, true},
		{"and so is what lies beneath it", namedChild(ReachSubtree), grandOU, true},
		{"a child named alone is where the grant stops", namedChild(ReachUnit), childOU, false},
		{"all units reaches any unit", allUnits(), otherOU, true},
		{"all units does not reach a unit it excludes", allUnits(childOU), childOU, false},
		{"nor a unit beneath one it excludes", allUnits(childOU), grandOU, false},
		{
			"a named root is where the grant stops",
			issuedByRoot(Policy{OtherTreeRoots: &OtherTreeRoots{
				Mode: OtherTreeRootsSelected, Units: []string{otherOU},
			}}),
			otherOU, false,
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, reachedByCascadingGrant(tt.grants, tt.ouID, chainOf[tt.ouID]))
		})
	}
}

// The same widening is fine while nothing below has been handed on.
func (s *ServiceTestSuite) TestEditMayWidenWhenNothingWasSharedOn() {
	ctx := context.Background()
	s.share(nil)

	upper, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, ownerOU,
		PolicyRequest{InitiatingOUID: rootOU, ChildUnits: entry(childOU)})
	s.Require().Nil(svcErr)

	_, svcErr = s.svc.UpdatePolicy(ctx, upper.ID, PolicyRequest{
		InitiatingOUID: rootOU,
		ChildUnits:     children(subtree(childOU)),
		Version:        upper.Version,
	})

	s.Require().Nil(svcErr)
}

// memberValidatingDeclaration is a resource type that vets the members a rule names, refusing the
// ones in refuse with whatever reason it is given for them.
type memberValidatingDeclaration struct {
	testDeclaration
	refuse map[string]*tidcommon.ServiceError
}

func (d *memberValidatingDeclaration) ValidateMembers(
	_ context.Context, _, _, _ string, members []string,
) *tidcommon.ServiceError {
	for _, m := range members {
		if svcErr, ok := d.refuse[m]; ok {
			return svcErr
		}
	}
	return nil
}

// memberRefusal is a resource type's own client-side rejection of a member, which is the only error
// class that means the members were actually refused.
func memberRefusal(reason string) *tidcommon.ServiceError {
	return &tidcommon.ServiceError{
		Type:  tidcommon.ClientErrorType,
		Code:  "TST-0001",
		Error: tidcommon.I18nMessage{DefaultValue: reason},
	}
}

// A refusal must not say why. "No such member" and "that member is not yours to name" have to be
// indistinguishable, or a caller can enumerate what exists in OUs it cannot see by reading the
// difference. The member itself is never echoed back either.
func (s *ServiceTestSuite) TestMemberRefusalRevealsNothingAboutTheMember() {
	decl := &memberValidatingDeclaration{refuse: map[string]*tidcommon.ServiceError{
		"ghost":  memberRefusal("no permission with that name exists"),
		"hidden": memberRefusal("permission exists but belongs to another organization unit"),
	}}
	hierarchy, enumerator := testResolver(s.T())
	svc := newSharingService(mustMockStore(s.T()), newFileBasedStore(), hierarchy, enumerator,
		inlineTx(s.T()), nil, nil, false)
	svc.RegisterResourceType(decl)

	refuse := func(member string) *tidcommon.ServiceError {
		_, svcErr := svc.CreatePolicy(context.Background(), testType, testResource+member, ownerOU,
			PolicyRequest{
				OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{
					"assignments": {Editable: true, AllowedValues: members(member)},
				}))})
		s.Require().NotNil(svcErr, member+" is refused by the resource type")
		return svcErr
	}

	ghost, hidden := refuse("ghost"), refuse("hidden")

	s.Equal(ErrorMemberNotVisible.Code, ghost.Code)
	s.Equal(*ghost, *hidden, "the two refusals must be byte-identical")

	for _, svcErr := range []*tidcommon.ServiceError{ghost, hidden} {
		body := svcErr.Error.DefaultValue + " " + svcErr.ErrorDescription.DefaultValue
		s.NotContains(body, "ghost", "the refusal must not echo the member back")
		s.NotContains(body, "hidden")
		s.NotContains(body, "exists", "the refusal must not hint at existence either way")
		s.Contains(body, "assignments", "naming the field is what makes the error actionable")
	}
}

// A validator that could not run has refused nothing. Reporting its failure as "member not visible"
// would send the caller to fix a request that was fine, and hide a broken dependency behind a 400.
func (s *ServiceTestSuite) TestAFailedMemberCheckIsNotReportedAsARefusal() {
	decl := &memberValidatingDeclaration{refuse: map[string]*tidcommon.ServiceError{
		"unreachable": &tidcommon.InternalServerError,
	}}
	hierarchy, enumerator := testResolver(s.T())
	svc := newSharingService(mustMockStore(s.T()), newFileBasedStore(), hierarchy, enumerator,
		inlineTx(s.T()), nil, nil, false)
	svc.RegisterResourceType(decl)

	_, svcErr := svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
		PolicyRequest{OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{
			"assignments": {Editable: true, AllowedValues: members("unreachable")},
		}))})

	s.Require().NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
	s.NotEqual(ErrorMemberNotVisible.Code, svcErr.Code)
}

// Deleting a policy cascades to the reshares beneath it, so cleanup has to know what those reshares
// reached. A policy naming one organization unit reaches only that unit, so the units below it are
// known only from the reshares, and reading the policy list after the delete sees none of them.
func (s *ServiceTestSuite) TestDeleteCleansUpOUsReachedOnlyThroughACascadedReshare() {
	ctx := context.Background()
	// rootOU owns the resource, so its policy can name childOU alone: reach stops at childOU.
	owner, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, rootOU,
		PolicyRequest{ChildUnits: entry(childOU)})
	s.Require().Nil(svcErr)
	_, svcErr = s.svc.CreatePolicy(ctx, testType, testResource, rootOU,
		PolicyRequest{InitiatingOUID: childOU, ChildUnits: entry(grandOU)})
	s.Require().Nil(svcErr)

	// grandOU holds a value of its own, which is what cleanup exists to remove.
	s.Require().NoError(s.store.SetOverlayValue(ctx, testType, testResource, grandOU, "assignments",
		[]string{"a"}))

	s.Require().Nil(s.svc.DeletePolicy(ctx, owner.ID))

	visible, _, svcErr := s.svc.(*sharingService).resolveVisibility(ctx, testType, testResource, rootOU, grandOU)
	s.Require().Nil(svcErr)
	s.Require().False(visible, "the chain above grandOU is gone, so it cannot see the resource")

	values, err := s.store.GetOverlayValues(ctx, testType, testResource, grandOU)
	s.Require().NoError(err)
	s.Empty(values, "grandOU's values must be cleared, not left behind a policy that no longer exists")

	cleaned := make([]string, 0, len(s.decl.lostCalls))
	for _, c := range s.decl.lostCalls {
		cleaned = append(cleaned, c.ouID)
	}
	s.Contains(cleaned, grandOU, "the type's cleanup hook has to fire for grandOU too")
}

// A field the policy never named can still hold state: the type declares an editable default, so an
// organization unit may write the field with no policy mentioning it. Cleanup has to cover that too,
// which is why the hook names the resource rather than a list of fields derived from the policy.
func (s *ServiceTestSuite) TestCleanupCoversFieldsNoPolicyNamed() {
	ctx := context.Background()
	// The owner's policy names one field only. "permissions" is declared with a default and is
	// never mentioned by any policy here.
	owner := s.share(map[string]OverlayRule{"assignments": {Editable: true}})

	s.Require().NoError(s.store.SetOverlayValue(ctx, testType, testResource, rootOU, "assignments",
		[]string{"a"}))
	s.Require().NoError(s.store.SetOverlayValue(ctx, testType, testResource, rootOU, "permissions",
		[]string{"billing"}))

	s.Require().Nil(s.svc.DeletePolicy(ctx, owner.ID))

	values, err := s.store.GetOverlayValues(ctx, testType, testResource, rootOU)
	s.Require().NoError(err)
	s.Empty(values, "every field goes, including the one no policy named")

	cleaned := make([]string, 0, len(s.decl.lostCalls))
	for _, c := range s.decl.lostCalls {
		cleaned = append(cleaned, c.ouID)
		s.Equal(testResource, c.resourceID,
			"the hook is told the resource, so the type clears whatever it holds for it")
	}
	s.Contains(cleaned, rootOU)
}

// Evaluation must read through the unbounded method. Routing it at the paged one would answer a
// coverage question from a page, which reads as a resource an organization unit has lost access to
// rather than as a truncated list.
func (s *ServiceTestSuite) TestEvaluationNeverReadsThroughThePagedListing() {
	ctx := context.Background()
	owner := s.share(nil)

	// Every path that asks a coverage question: the create's frontier check, the edit's, the
	// re-materialization an edit and a delete each trigger, and a plain visibility read.
	reshare, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, ownerOU,
		PolicyRequest{InitiatingOUID: rootOU, ChildUnits: entry(childOU)})
	s.Require().Nil(svcErr)
	visible, svcErr := s.svc.IsVisible(ctx, testType, testResource, childOU)
	s.Require().Nil(svcErr)
	s.True(visible)
	_, svcErr = s.svc.UpdatePolicy(ctx, owner.ID, PolicyRequest{
		OtherTreeRoots: roots(root(rootOU)),
		Version:        owner.Version,
	})
	s.Require().Nil(svcErr)
	s.Require().Nil(s.svc.DeletePolicy(ctx, reshare.ID))

	s.storeMock.AssertNotCalled(s.T(), "ListPoliciesForResource",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// A management API serves a page at a time, so the listing is the one read in the framework that
// may answer with part of a resource's policies. These cover what a page has to get right; every
// evaluation read goes through ListPolicies and is asserted on elsewhere.

// Paging walks the whole set once: each page carries its own slice, the total stays the resource's
// total rather than the page's, and no policy is dropped or repeated across the boundary.
func (s *ServiceTestSuite) TestPagingWalksEveryPolicyExactlyOnce() {
	ctx := context.Background()
	// Three policies, because one organization unit holds only one: the owner reaches rootOU, which
	// reshares to childOU, which reshares in turn.
	s.share(nil)
	for _, reshare := range []struct{ initiator, target string }{
		{rootOU, childOU},
		{childOU, grandOU},
	} {
		_, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, ownerOU, PolicyRequest{
			InitiatingOUID: reshare.initiator, ChildUnits: entry(reshare.target),
		})
		s.Require().Nil(svcErr)
	}

	seen := make([]string, 0, 3)
	for offset := 0; offset < 3; offset += 2 {
		page, svcErr := s.svc.GetPolicyList(ctx, testType, testResource, 2, offset)
		s.Require().Nil(svcErr)
		s.Equal(3, page.TotalResults, "the total counts the resource's policies, not the page's")
		s.Equal(offset+1, page.StartIndex)
		s.Equal(len(page.Policies), page.Count)
		for _, p := range page.Policies {
			seen = append(seen, p.ID)
		}
	}

	s.Len(seen, 3)
	s.Len(slices.Compact(slices.Sorted(slices.Values(seen))), 3, "no policy is returned twice")
}

// A page past the end is empty rather than an error: a listing whose last page was deleted between
// two requests is a race, not a bad request.
func (s *ServiceTestSuite) TestAPageBeyondTheEndIsEmpty() {
	s.share(nil)

	page, svcErr := s.svc.GetPolicyList(context.Background(), testType, testResource, 10, 50)

	s.Require().Nil(svcErr)
	s.Empty(page.Policies)
	s.Equal(1, page.TotalResults, "the resource still has its policy; this page just starts past it")
	s.Equal(0, page.Count)
}

// A resource nobody has shared lists as empty, not as missing. The framework stores no resource
// rows, so it cannot tell a resource with no policies from one that does not exist, and answering
// "not found" would be a claim it has no basis for.
func (s *ServiceTestSuite) TestAResourceWithNoPoliciesListsEmpty() {
	page, svcErr := s.svc.GetPolicyList(context.Background(), testType, "never-shared", 10, 0)

	s.Require().Nil(svcErr)
	s.Equal(0, page.TotalResults)
	s.Empty(page.Policies)
	s.Equal(1, page.StartIndex, "the first index is one even when there is nothing at it")
}

// The page parameters are checked before the store is asked, so a bad request is a client error
// rather than a query.
func (s *ServiceTestSuite) TestAnUnusablePageIsRefused() {
	tests := []struct {
		name          string
		limit, offset int
		expected      string
	}{
		{"a page of nothing", 0, 0, ErrorInvalidLimit.Code},
		{"a negative page", -1, 0, ErrorInvalidLimit.Code},
		{"a page larger than the maximum", serverconst.MaxPageSize + 1, 0, ErrorInvalidLimit.Code},
		{"starting before the first result", 10, -1, ErrorInvalidOffset.Code},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			_, svcErr := s.svc.GetPolicyList(context.Background(), testType, testResource, tt.limit, tt.offset)

			s.Require().NotNil(svcErr)
			s.Equal(tt.expected, svcErr.Code)
			s.Equal(tidcommon.ClientErrorType, svcErr.Type)
		})
	}
}

// A resource with more policies than the two stores can be merged across is the caller's problem,
// not the operator's: the answer names the limit so the listing can be narrowed, rather than
// reporting an internal failure nobody can act on.
func (s *ServiceTestSuite) TestTheMergeLimitIsReportedAsSuch() {
	s.share(nil)
	s.store.failNext = errResultLimitExceededInCompositeMode

	_, svcErr := s.svc.GetPolicyList(context.Background(), testType, testResource, 10, 0)

	s.Require().NotNil(svcErr)
	s.Equal(ErrorResultLimitExceededInCompositeMode.Code, svcErr.Code)
	s.Equal(tidcommon.ClientErrorType, svcErr.Type)
}

// The count can succeed and the page read still fail, so that half has its own answer. Returning an
// empty page there would read as a resource nobody shares, while the total above it said otherwise.
func (s *ServiceTestSuite) TestAFailedPageReadIsReportedSeparatelyFromTheCount() {
	hierarchy, enumerator := testResolver(s.T())
	storeMock := newSharingPolicyStoreInterfaceMock(s.T())
	storeMock.EXPECT().CountPoliciesForResource(mock.Anything, testType, testResource).
		Return(3, nil).Once()
	storeMock.EXPECT().
		ListPoliciesForResource(mock.Anything, testType, testResource, mock.Anything, mock.Anything).
		Return(nil, errors.New("connection refused")).Once()
	svc := newSharingService(storeMock, nil, hierarchy, enumerator, inlineTx(s.T()), nil, nil, false)
	svc.RegisterResourceType(&testDeclaration{})

	_, svcErr := svc.GetPolicyList(context.Background(), testType, testResource, 10, 0)

	s.Require().NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

// The unbounded read every evaluation depends on fails loudly too. Answering with no policies would
// resolve as a resource nobody can see, which is an outage wearing the shape of an empty list.
func (s *ServiceTestSuite) TestAFailedWholeSetReadIsNotAnEmptyList() {
	s.share(nil)
	s.store.failNext = errors.New("connection refused")

	_, svcErr := s.svc.ListPolicies(context.Background(), testType, testResource)

	s.Require().NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

// A store that cannot be read is an internal failure, not an empty page. A listing that answered
// with nothing here would read as a resource nobody shares.
func (s *ServiceTestSuite) TestAFailedListingIsNotAnEmptyPage() {
	s.share(nil)
	s.store.failNext = errors.New("connection refused")

	_, svcErr := s.svc.GetPolicyList(context.Background(), testType, testResource, 10, 0)

	s.Require().NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

// An owner tightening its own resource must succeed even when a reshare below asked for more than
// the new ceiling allows. The reshare is cut back to fit; refusing the edit would let a sharee's old
// request veto the owner, which AC9.4 does not permit.
func (s *ServiceTestSuite) TestOwnerMayTightenPastAReshareThatAskedForMore() {
	ctx := context.Background()
	owner := s.share(map[string]OverlayRule{
		"assignments": {Editable: true, AllowedValues: members("a", "b", "c")},
	})
	reshare, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, ownerOU, PolicyRequest{
		InitiatingOUID: rootOU,
		ChildUnits: entryWith(childOU, map[string]OverlayRule{
			"assignments": {
				Editable:      true,
				AllowedValues: members("b", "c"),
			},
		}),
	})
	s.Require().Nil(svcErr)
	s.Require().Equal([]string{"b", "c"}, s.resolvedBound(reshare.ID))

	updated, svcErr := s.svc.UpdatePolicy(ctx, owner.ID, PolicyRequest{
		OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{
			"assignments": {
				Editable:      true,
				AllowedValues: members("a", "b"),
			},
		})),
		Version: owner.Version,
	})
	s.Require().Nil(svcErr, "the owner narrowing its own resource must not be refused")
	s.Equal([]string{"b"}, s.resolvedBound(reshare.ID),
		"the reshare keeps only what both the old request and the new ceiling allow")

	// Widening back restores what the clamp took, which is why the request is stored alongside it.
	_, svcErr = s.svc.UpdatePolicy(ctx, owner.ID, PolicyRequest{
		OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{
			"assignments": {
				Editable:      true,
				AllowedValues: members("a", "b", "c"),
			},
		})),
		Version: updated.Version,
	})
	s.Require().Nil(svcErr)
	s.Equal([]string{"b", "c"}, s.resolvedBound(reshare.ID),
		"the original request is replayed, so widening restores rather than ratcheting down")
}

// A declared policy is its file. Editing it through the API is refused, so it never acquires a
// stored row, and what an organization unit it reached may do instead is issue a policy of its own.
func (s *ServiceTestSuite) TestADeclaredPolicyCannotBeEditedThroughTheAPI() {
	ctx := context.Background()
	declared := s.declaredBlanket(PolicyRequest{AllUnits: allUnits(childOU)})

	_, svcErr := s.svc.UpdatePolicy(ctx, declared.ID, PolicyRequest{
		AllUnits: allUnits(),
		Version:  declared.Version,
	})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorPolicyDeclared.Code, svcErr.Code)

	stored, err := s.store.ListAllPoliciesForResource(ctx, testType, testResource)
	s.Require().NoError(err)
	s.Empty(stored, "a refused edit must not have written the policy to the database")
}

// Re-applying a declaration replaces what it declared, which is how an exclusion is removed from a
// blanket policy: the file is the source of truth, so the same policy comes back without it.
func (s *ServiceTestSuite) TestReapplyingADeclarationDropsAnExclusion() {
	ctx := context.Background()
	s.declaredBlanket(PolicyRequest{AllUnits: allUnits(childOU)})

	visible, svcErr := s.svc.IsVisible(ctx, testType, testResource, childOU)
	s.Require().Nil(svcErr)
	s.Require().False(visible, "childOU is excluded to begin with")

	again, svcErr := s.svc.CreateDeclarativePolicy(ctx, testType, testResource, ownerOU,
		PolicyRequest{ID: declaredID, AllUnits: allUnits()})
	s.Require().Nil(svcErr, "re-applying the file must replace what it declared, not collide with it")
	s.Require().NotNil(again.AllUnits)
	s.Empty(again.AllUnits.ExcludedOUIDs)

	visible, svcErr = s.svc.IsVisible(ctx, testType, testResource, childOU)
	s.Require().Nil(svcErr)
	s.True(visible, "dropping the exclusion hands the resource back to childOU")

	stored, err := s.store.ListAllPoliciesForResource(ctx, testType, testResource)
	s.Require().NoError(err)
	s.Empty(stored, "a declared policy never reaches the database")
}

// A declaration carries its own id, so a reshare beneath it records which policy it depends on.
// An id minted here would differ on every startup and the reference would be stale immediately.
func (s *ServiceTestSuite) TestAReshareRecordsADeclaredParent() {
	ctx := context.Background()
	// rootOU owns the resource and its declaration names childOU alone, which makes childOU a
	// frontier free to reshare.
	declared, svcErr := s.svc.CreateDeclarativePolicy(ctx, testType, testResource, rootOU,
		PolicyRequest{ID: declaredID, ChildUnits: entry(childOU)})
	s.Require().Nil(svcErr)
	s.Require().Equal(declaredID, declared.ID, "the declaration's own id is what the policy carries")

	reshare, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, rootOU,
		PolicyRequest{InitiatingOUID: childOU, ChildUnits: entry(grandOU)})
	s.Require().Nil(svcErr)

	s.Equal(declaredID, reshare.ParentPolicyID,
		"a declared parent is recorded like any other, as a plain id rather than a foreign key")
}

// The id has to come from the file, because nothing else survives a restart.
func (s *ServiceTestSuite) TestADeclarationWithoutAnIDIsRefused() {
	_, svcErr := s.svc.CreateDeclarativePolicy(context.Background(), testType, testResource, ownerOU,
		PolicyRequest{AllUnits: allUnits()})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorDeclaredPolicyIDRequired.Code, svcErr.Code)
}

// Two declarations sharing one id would re-parent each other's reshares.
func (s *ServiceTestSuite) TestTwoDeclarationsCannotShareAnID() {
	ctx := context.Background()
	s.declaredBlanket(PolicyRequest{AllUnits: allUnits()})

	_, svcErr := s.svc.CreateDeclarativePolicy(ctx, testType, "another-resource", ownerOU,
		PolicyRequest{ID: declaredID, AllUnits: allUnits()})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorDeclaredPolicyIDConflict.Code, svcErr.Code)
}

// Re-applying the same declaration keeps its id, which is what makes it an upsert rather than a
// conflict, and what keeps the reshares beneath it pointing at the same policy.
func (s *ServiceTestSuite) TestReapplyingADeclarationKeepsItsID() {
	ctx := context.Background()
	first := s.declaredBlanket(PolicyRequest{AllUnits: allUnits(childOU)})

	again, svcErr := s.svc.CreateDeclarativePolicy(ctx, testType, testResource, ownerOU,
		PolicyRequest{ID: declaredID, AllUnits: allUnits()})

	s.Require().Nil(svcErr)
	s.Equal(first.ID, again.ID)
}

// With no foreign key there is no cascade, so the service deletes the policies a unit issued once
// that unit can no longer see the resource. Leaving them would strand rows pointing at nothing.
func (s *ServiceTestSuite) TestDeleteRemovesTheReshareRowsBeneathIt() {
	ctx := context.Background()
	owner, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, rootOU,
		PolicyRequest{ChildUnits: entry(childOU)})
	s.Require().Nil(svcErr)
	reshare, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, rootOU,
		PolicyRequest{InitiatingOUID: childOU, ChildUnits: entry(grandOU)})
	s.Require().Nil(svcErr)

	s.Require().Nil(s.svc.DeletePolicy(ctx, owner.ID))

	remaining, err := s.store.ListAllPoliciesForResource(ctx, testType, testResource)
	s.Require().NoError(err)
	s.Empty(remaining, "the reshare beneath the deleted policy has to go with it")
	_, err = s.store.GetPolicy(ctx, reshare.ID)
	s.ErrorIs(err, errPolicyNotFound)
}

// A declaration can disappear from its resource file, and no delete runs for that: a file that
// stopped mentioning a policy looks exactly like one that never did. The reshares beneath it are
// left pointing at a parent that is not there, and a grant nobody made must not still grant.
func (s *ServiceTestSuite) TestAnOrphanedReshareGrantsNothing() {
	ctx := context.Background()
	// rootOU's file declares a policy naming childOU, and childOU reshares to grandOU beneath it.
	_, svcErr := s.svc.CreateDeclarativePolicy(ctx, testType, testResource, rootOU,
		PolicyRequest{ID: declaredID, ChildUnits: entry(childOU)})
	s.Require().Nil(svcErr)
	_, svcErr = s.svc.CreatePolicy(ctx, testType, testResource, rootOU,
		PolicyRequest{InitiatingOUID: childOU, ChildUnits: entry(grandOU)})
	s.Require().Nil(svcErr)

	visible, svcErr := s.svc.IsVisible(ctx, testType, testResource, grandOU)
	s.Require().Nil(svcErr)
	s.Require().True(visible, "grandOU sees the resource while the declaration stands")

	// The operator removes the declaration from the file, so the next startup never seeds it.
	s.declStore.policies = nil

	visible, svcErr = s.svc.IsVisible(ctx, testType, testResource, grandOU)
	s.Require().Nil(svcErr)
	s.False(visible, "the reshare's parent is gone, so the reshare grants nothing")

	visible, svcErr = s.svc.IsVisible(ctx, testType, testResource, childOU)
	s.Require().Nil(svcErr)
	s.False(visible, "childOU only ever saw it through the declaration")

	ids, svcErr := s.svc.ListVisibleResourceIDs(ctx, testType, grandOU)
	s.Require().Nil(svcErr)
	s.NotContains(ids, testResource, "the reverse lookup has to agree with the forward one")
}

// An organization unit holding only an orphaned reshare cannot pass the resource on: it cannot see
// the resource itself, so there is nothing for it to share.
func (s *ServiceTestSuite) TestAnOrphanedReshareCannotShareOnward() {
	ctx := context.Background()
	_, svcErr := s.svc.CreateDeclarativePolicy(ctx, testType, testResource, rootOU,
		PolicyRequest{ID: declaredID, ChildUnits: entry(childOU)})
	s.Require().Nil(svcErr)
	_, svcErr = s.svc.CreatePolicy(ctx, testType, testResource, rootOU,
		PolicyRequest{InitiatingOUID: childOU, ChildUnits: entry(grandOU)})
	s.Require().Nil(svcErr)

	s.declStore.policies = nil

	_, svcErr = s.svc.CreatePolicy(ctx, testType, testResource, rootOU,
		PolicyRequest{InitiatingOUID: grandOU, ChildUnits: entry(greatOU)})

	s.Require().NotNil(svcErr, "grandOU's own visibility came through an orphan")
	s.Equal(ErrorNotShared.Code, svcErr.Code)
}

// Putting the declaration back restores the branch, which is why an orphan is ignored rather than
// deleted: the reshares beneath it were never wrong, only unsupported.
func (s *ServiceTestSuite) TestRestoringADeclarationRevivesTheBranch() {
	ctx := context.Background()
	declared := PolicyRequest{ID: declaredID, ChildUnits: entry(childOU)}
	_, svcErr := s.svc.CreateDeclarativePolicy(ctx, testType, testResource, rootOU, declared)
	s.Require().Nil(svcErr)
	_, svcErr = s.svc.CreatePolicy(ctx, testType, testResource, rootOU,
		PolicyRequest{InitiatingOUID: childOU, ChildUnits: entry(grandOU)})
	s.Require().Nil(svcErr)

	s.declStore.policies = nil
	visible, svcErr := s.svc.IsVisible(ctx, testType, testResource, grandOU)
	s.Require().Nil(svcErr)
	s.Require().False(visible)

	// The same declaration, carrying the same id, is loaded again.
	_, svcErr = s.svc.CreateDeclarativePolicy(ctx, testType, testResource, rootOU, declared)
	s.Require().Nil(svcErr)

	visible, svcErr = s.svc.IsVisible(ctx, testType, testResource, grandOU)
	s.Require().Nil(svcErr)
	s.True(visible, "the branch comes back, because the reshare still points at the same id")
}

// A field that declares a coarser one is governed by it when no policy names the field itself.
// Otherwise locking the coarse field would leave the finer one answered by its own default, and
// naming the finer field would be a way around the lock.
func (s *ServiceTestSuite) TestALockedCoarseFieldLocksTheFieldThatFallsBackToIt() {
	ctx := context.Background()
	_, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, ownerOU, PolicyRequest{
		OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{
			"assignments": {
				Editable: false,
			},
		})),
	})
	s.Require().Nil(svcErr)

	eff, svcErr := s.svc.ResolveOverlayRules(ctx, testType, testResource, rootOU)
	s.Require().Nil(svcErr)

	s.False(eff.Rules["assignments"].Editable)
	s.False(eff.Rules["assignments.user"].Editable,
		"assignments.user declares assignments as its fallback, so the lock reaches it")
	s.Equal(SourcePolicy, eff.Sources["assignments.user"],
		"a policy decided it, through the coarser field, so it is not the declared default")
}

// A field naming its own rule is not overridden by the coarser one: the fallback applies only when
// nothing names the field itself.
func (s *ServiceTestSuite) TestAFieldNamedDirectlyBeatsItsFallback() {
	ctx := context.Background()
	_, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, ownerOU,
		PolicyRequest{OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{
			"assignments":      {Editable: true, AllowedValues: members("a", "b")},
			"assignments.user": {Editable: true, AllowedValues: members("a")},
		}))})
	s.Require().Nil(svcErr)

	eff, svcErr := s.svc.ResolveOverlayRules(ctx, testType, testResource, rootOU)
	s.Require().Nil(svcErr)

	s.Equal([]string{"a"}, *eff.Rules["assignments.user"].AllowedValues,
		"the field's own rule stands, not the coarser one")
}

// The same lock has to hold on the write path. An organization unit whose coarse field is locked
// cannot hand the finer one on as editable, which would launder the lock through a reshare.
func (s *ServiceTestSuite) TestALockedCoarseFieldCannotBeLaunderedThroughTheFinerOne() {
	ctx := context.Background()
	_, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, ownerOU, PolicyRequest{
		OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{
			"assignments": {
				Editable: false,
			},
		})),
	})
	s.Require().Nil(svcErr)

	_, svcErr = s.svc.CreatePolicy(ctx, testType, testResource, ownerOU, PolicyRequest{
		InitiatingOUID: rootOU,
		ChildUnits: entryWith(childOU, map[string]OverlayRule{
			"assignments.user": {
				Editable: true,
			},
		}),
	})

	s.Require().NotNil(svcErr, "rootOU holds assignments locked, so it holds assignments.user locked")
	s.Equal(ErrorRuleWidens.Code, svcErr.Code)
}

// An edit can take the resource away from an organization unit that had reshared it. Re-materializing
// runs before cleanup, so it meets that unit mid-edit with no ceiling left. Resolution answers an
// invisible unit with empty rules, and reading that as "no policy has an opinion" would clamp the
// dead policy against the type's defaults, which can be wider than the ceiling it actually held.
func (s *ServiceTestSuite) TestAnEditDoesNotRewriteAPolicyItIsAboutToKill() {
	ctx := context.Background()
	owner := s.share(map[string]OverlayRule{
		"assignments": {Editable: true, AllowedValues: members("a", "b", "c")},
	})
	reshare, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, ownerOU,
		PolicyRequest{InitiatingOUID: rootOU, ChildUnits: entryWith(childOU, map[string]OverlayRule{
			"assignments": {Editable: true, AllowedValues: members("a", "b", "c")},
		})})
	s.Require().Nil(svcErr)

	// The owner narrows, so the reshare is clamped to [a] while its request still asks for [a b c].
	owner, svcErr = s.svc.UpdatePolicy(ctx, owner.ID, PolicyRequest{
		OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{
			"assignments": {
				Editable:      true,
				AllowedValues: members("a"),
			},
		})),
		Version: owner.Version,
	})
	s.Require().Nil(svcErr)
	s.Require().Equal([]string{"a"}, s.resolvedBound(reshare.ID))

	// Only the next edit's writes matter, so the earlier legitimate rewrite is not counted.
	s.store.replaced = nil

	// Now the owner moves the target away, so rootOU loses the resource in this same edit.
	_, svcErr = s.svc.UpdatePolicy(ctx, owner.ID, PolicyRequest{
		OtherTreeRoots: roots(rootWith(otherOU, map[string]OverlayRule{
			"assignments": {
				Editable:      true,
				AllowedValues: members("a"),
			},
		})),
		Version: owner.Version,
	})
	s.Require().Nil(svcErr, "the owner may always move its own target")

	visible, svcErr := s.svc.IsVisible(ctx, testType, testResource, rootOU)
	s.Require().Nil(svcErr)
	s.False(visible)

	remaining, err := s.store.ListAllPoliciesForResource(ctx, testType, testResource)
	s.Require().NoError(err)
	for _, p := range remaining {
		s.NotEqual(rootOU, p.InitiatingOUID, "the reshare goes with the visibility it depended on")
	}
	s.NotContains(s.store.replaced, reshare.ID,
		"the dead reshare must not be rewritten on the way out, since the only ceiling left to "+
			"clamp it against is the type's default, which is wider than the one it held")
}

// shareWithRule shares the resource to rootOU under one rule for "assignments", which is the setup
// every overlay value test starts from.
func (s *ServiceTestSuite) shareWithRule(rule OverlayRule) {
	_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
		PolicyRequest{
			OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{
				"assignments": rule,
			})),
		})
	s.Require().Nil(svcErr)
}

// A value the rule permits is stored and comes back as the organization unit's own, which is the
// whole point of an editable field: the unit holds something the owner did not choose for it.
func (s *ServiceTestSuite) TestAnOrganizationUnitChoosesItsOwnValue() {
	s.shareWithRule(OverlayRule{Editable: true, AllowedValues: members("a", "b", "c")})
	ctx := context.Background()

	s.Require().Nil(s.svc.SetOverlayValue(ctx, testType, testResource, rootOU, "assignments",
		[]string{"a", "c"}))

	resolved, svcErr := s.svc.ResolveOverlayValues(ctx, testType, testResource, rootOU)
	s.Require().Nil(svcErr)
	s.True(resolved.Visible)
	s.ElementsMatch([]string{"a", "c"}, resolved.Values["assignments"].Value)
	s.Equal(SourceOverlay, resolved.Values["assignments"].Source)
	s.True(resolved.Values["assignments"].Editable)
}

// A unit that has chosen nothing holds what the rule carries, not an empty set. The two are
// different answers: one is "the owner shared this", the other is "the unit cleared it".
func (s *ServiceTestSuite) TestAnUnchosenFieldHoldsTheRuleValue() {
	s.shareWithRule(OverlayRule{Editable: true, Value: members("a", "b")})

	resolved, svcErr := s.svc.ResolveOverlayValues(context.Background(), testType, testResource, rootOU)
	s.Require().Nil(svcErr)
	s.ElementsMatch([]string{"a", "b"}, resolved.Values["assignments"].Value)
	s.Equal(SourceRule, resolved.Values["assignments"].Source)
}

// The rule's own bound is enforced at write time rather than silently trimmed, so a unit is never
// left believing it holds a value that was never stored.
func (s *ServiceTestSuite) TestAValueOutsideTheAllowedSetIsRefused() {
	s.shareWithRule(OverlayRule{Editable: true, AllowedValues: members("a", "b")})

	svcErr := s.svc.SetOverlayValue(context.Background(), testType, testResource, rootOU,
		"assignments", []string{"a", "z"})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorValueNotPermitted.Code, svcErr.Code)
}

// Exclusions are subtracted last, so a member the rule carved out is refused even though the menu
// still covers it. Without this the carve-out would be advisory.
func (s *ServiceTestSuite) TestAnExcludedMemberIsRefused() {
	s.shareWithRule(OverlayRule{
		Editable:       true,
		AllowedValues:  members("a", "b", "c"),
		ExcludedValues: members("b"),
	})

	svcErr := s.svc.SetOverlayValue(context.Background(), testType, testResource, rootOU,
		"assignments", []string{"b"})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorValueNotPermitted.Code, svcErr.Code)
}

// An exclusion also has to survive resolution, which is where the rule's carve-outs are finally
// applied: the rule carries them rather than baking them into its value, so nothing removes them
// until a value is read.
func (s *ServiceTestSuite) TestAnExcludedMemberIsDroppedFromTheRuleValue() {
	s.shareWithRule(OverlayRule{
		Editable:       true,
		Value:          members("a", "b"),
		ExcludedValues: members("b"),
	})

	resolved, svcErr := s.svc.ResolveOverlayValues(context.Background(), testType, testResource, rootOU)
	s.Require().Nil(svcErr)
	s.Equal([]string{"a"}, resolved.Values["assignments"].Value,
		"the carved-out member survived into the value the unit was told it holds")
}

// A pinned field is the owner's decision, not an opening position, so there is nothing for the
// target to write.
func (s *ServiceTestSuite) TestAPinnedFieldCannotBeWritten() {
	s.shareWithRule(OverlayRule{Editable: false, Value: members("a")})

	svcErr := s.svc.SetOverlayValue(context.Background(), testType, testResource, rootOU,
		"assignments", []string{"a"})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorFieldNotEditable.Code, svcErr.Code)
}

// A unit the resource never reached holds nothing, and must not be able to write as though it did.
func (s *ServiceTestSuite) TestAnOrganizationUnitOutsideTheShareCannotWrite() {
	s.shareWithRule(OverlayRule{Editable: true})
	ctx := context.Background()

	svcErr := s.svc.SetOverlayValue(ctx, testType, testResource, otherOU, "assignments", []string{"a"})
	s.Require().NotNil(svcErr)
	s.Equal(ErrorNotShared.Code, svcErr.Code)

	resolved, svcErr := s.svc.ResolveOverlayValues(ctx, testType, testResource, otherOU)
	s.Require().Nil(svcErr)
	s.False(resolved.Visible)
	s.Empty(resolved.Values, "an invisible resource reports no values, the way it reports no rules")
}

// A field the resource type does not declare is rejected before any resolution, since there is no
// rule that could govern it.
func (s *ServiceTestSuite) TestAnUndeclaredFieldCannotBeWritten() {
	s.shareWithRule(OverlayRule{Editable: true})

	svcErr := s.svc.SetOverlayValue(context.Background(), testType, testResource, rootOU,
		"nonexistent", []string{"a"})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorUnknownFieldKey.Code, svcErr.Code)
}

// The read path clamps rather than refuses, which is what lets an owner narrow a field after a
// target has already chosen a value: the stored choice is cut back to the new bound instead of
// standing in the owner's way.
func (s *ServiceTestSuite) TestAStoredChoiceIsClampedWhenTheRuleNarrows() {
	ctx := context.Background()
	owner, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, ownerOU,
		PolicyRequest{OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{
			"assignments": {Editable: true, AllowedValues: members("a", "b")},
		}))})
	s.Require().Nil(svcErr)
	s.Require().Nil(s.svc.SetOverlayValue(ctx, testType, testResource, rootOU, "assignments",
		[]string{"a", "b"}))

	_, svcErr = s.svc.UpdatePolicy(ctx, owner.ID,
		PolicyRequest{OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{
			"assignments": {Editable: true, AllowedValues: members("a")},
		})), Version: owner.Version})
	s.Require().Nil(svcErr)

	resolved, svcErr := s.svc.ResolveOverlayValues(ctx, testType, testResource, rootOU)
	s.Require().Nil(svcErr)
	s.Equal([]string{"a"}, resolved.Values["assignments"].Value,
		"the half of the stored choice the owner withdrew is still being reported")
}

// Pinning a field takes the value a unit saved for it with it. Left in place it would be checked by the resource when
// that changes, with the unit unable to clear it, and would come back in effect if the field were opened again.
func (s *ServiceTestSuite) TestPinningAFieldDropsTheValuesUnitsSavedForIt() {
	ctx := context.Background()
	open := PolicyRequest{OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{
		"assignments": {Editable: true},
	}))}
	owner, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, ownerOU, open)
	s.Require().Nil(svcErr)
	s.Require().Nil(s.svc.SetOverlayValue(ctx, testType, testResource, rootOU, "assignments", []string{"chosen"}))

	pinned := PolicyRequest{OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{
		"assignments": {Editable: false, Value: members("pinned")},
	})), Version: owner.Version}
	updated, svcErr := s.svc.UpdatePolicy(ctx, owner.ID, pinned)
	s.Require().Nil(svcErr)

	held, svcErr := s.svc.ListOverlayValues(ctx, testType, testResource)
	s.Require().Nil(svcErr)
	s.NotContains(held[rootOU], "assignments", "the value the unit saved before the pin is gone")

	// Opened again, the field starts from the rule, not from what the unit once chose.
	reopened := PolicyRequest{OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{
		"assignments": {Editable: true, Value: members("fresh")},
	})), Version: updated.Version}
	_, svcErr = s.svc.UpdatePolicy(ctx, owner.ID, reopened)
	s.Require().Nil(svcErr)
	resolved, svcErr := s.svc.ResolveOverlayValues(ctx, testType, testResource, rootOU)
	s.Require().Nil(svcErr)
	s.Equal([]string{"fresh"}, resolved.Values["assignments"].Value)
	s.Equal(SourceRule, resolved.Values["assignments"].Source)
}

// A type's default is the owner's standing, not terms for a unit, so a value a unit saved goes when no policy names the
// field any more, though the default would let it be set.
func (s *ServiceTestSuite) TestAValueIsDroppedWhenNoPolicyNamesTheFieldAnyMore() {
	ctx := context.Background()
	owner, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, ownerOU, PolicyRequest{
		OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{"assignments": {Editable: true}})),
	})
	s.Require().Nil(svcErr)
	s.Require().Nil(s.svc.SetOverlayValue(ctx, testType, testResource, rootOU, "assignments", []string{"chosen"}))

	_, svcErr = s.svc.UpdatePolicy(ctx, owner.ID, PolicyRequest{
		OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{"permissions": {Editable: false}})),
		Version:        owner.Version,
	})
	s.Require().Nil(svcErr)

	held, svcErr := s.svc.ListOverlayValues(ctx, testType, testResource)
	s.Require().Nil(svcErr)
	s.NotContains(held[rootOU], "assignments")
}

// A unit that saved values can be deleted while the values stay. They are dropped, as any unit's are once it cannot
// hold them, and are not the reason every later change to the policies of the resource, or its delete, fails.
func (s *ServiceTestSuite) TestValuesOfADeletedOrganizationUnitAreDroppedAndDoNotBlockTheResource() {
	ctx := context.Background()
	owner, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, ownerOU, PolicyRequest{
		OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{"assignments": {Editable: true}})),
	})
	s.Require().Nil(svcErr)
	const deletedOU = "ou-deleted"
	s.Require().NoError(
		s.store.SetOverlayValue(ctx, testType, testResource, deletedOU, "assignments", []string{"a"}))
	s.Require().NoError(s.store.SetOverlayValue(ctx, testType, testResource, rootOU, "assignments", []string{"b"}))

	s.Require().NoError(s.svc.(*sharingService).dropObsoleteValues(ctx, testType, testResource))

	held, err := s.store.ListOverlayValuesForResource(ctx, testType, testResource)
	s.Require().NoError(err)
	s.NotContains(held, deletedOU, "the deleted unit's values are gone")
	s.Equal([]string{"b"}, held[rootOU]["assignments"], "a unit that still exists keeps what its rule lets it hold")

	// The policy can still be deleted afterwards.
	s.Nil(s.svc.DeletePolicy(ctx, owner.ID))
}

// A field that stays editable keeps what units saved, and so does a field the edit did not touch.
func (s *ServiceTestSuite) TestEditingAPolicyKeepsTheValuesTheRuleStillLetsAUnitHold() {
	ctx := context.Background()
	owner, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, ownerOU, PolicyRequest{
		OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{
			"assignments": {Editable: true, AllowedValues: members("a", "b")},
		})),
	})
	s.Require().Nil(svcErr)
	s.Require().Nil(s.svc.SetOverlayValue(ctx, testType, testResource, rootOU, "assignments", []string{"a"}))

	_, svcErr = s.svc.UpdatePolicy(ctx, owner.ID, PolicyRequest{
		OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{
			"assignments": {Editable: true, AllowedValues: members("a", "b", "c")},
		})),
		Version: owner.Version,
	})
	s.Require().Nil(svcErr)

	held, svcErr := s.svc.ListOverlayValues(ctx, testType, testResource)
	s.Require().Nil(svcErr)
	s.Equal([]string{"a"}, held[rootOU]["assignments"])
}

// A resource type that keeps its units' values in its own storage drops them there, so the framework leaves them.
func (s *ServiceTestSuite) TestObsoleteValuesAreLeftToAResourceTypeThatKeepsItsOwn() {
	decl := &cleanerDeclaration{}
	hierarchy, enumerator := testResolver(s.T())
	storeMock := newSharingPolicyStoreInterfaceMock(s.T())
	svc := newSharingService(storeMock, nil, hierarchy, enumerator, inlineTx(s.T()), nil, nil, false)
	svc.RegisterResourceType(decl)

	s.Require().NoError(svc.(*sharingService).dropObsoleteValues(context.Background(), testType, testResource))
}

// The values are replaced together: the fields the call names are set, and one it leaves out goes back to the rule.
func (s *ServiceTestSuite) TestReplacingTheValuesSetsTheNamedFieldsAndClearsTheRest() {
	s.shareWithRule(OverlayRule{Editable: true})
	ctx := context.Background()
	s.Require().Nil(s.svc.SetOverlayValue(ctx, testType, testResource, rootOU, "assignments", []string{"old"}))
	s.Require().Nil(s.svc.SetOverlayValue(ctx, testType, testResource, rootOU, "assignments.user", []string{"gone"}))

	replaceErr := s.svc.ReplaceOverlayValues(ctx, testType, testResource, rootOU,
		[]string{"assignments", "assignments.user"}, map[string][]string{"assignments": {"new"}})

	s.Require().Nil(replaceErr)
	held, svcErr := s.svc.ListOverlayValues(ctx, testType, testResource)
	s.Require().Nil(svcErr)
	s.Equal(map[string][]string{"assignments": {"new"}}, held[rootOU])
}

// A refusal of any field undoes the ones written before it, and names the field it was.
func (s *ServiceTestSuite) TestReplacingTheValuesIsAllOrNothing() {
	s.withRollback()
	s.shareWithRule(OverlayRule{Editable: true, AllowedValues: members("a", "b")})
	ctx := context.Background()
	s.Require().Nil(s.svc.SetOverlayValue(ctx, testType, testResource, rootOU, "assignments", []string{"a"}))

	replaceErr := s.svc.ReplaceOverlayValues(ctx, testType, testResource, rootOU,
		[]string{"assignments", "assignments.user"},
		map[string][]string{"assignments": {"b"}, "assignments.user": {"not allowed"}})

	s.Require().NotNil(replaceErr)
	s.Equal("assignments.user", replaceErr.FieldKey)
	s.Equal(ErrorValueNotPermitted.Code, replaceErr.Err.Code)
	held, svcErr := s.svc.ListOverlayValues(ctx, testType, testResource)
	s.Require().Nil(svcErr)
	s.Equal([]string{"a"}, held[rootOU]["assignments"], "the field written before the refusal is back as it was")
}

func (s *ServiceTestSuite) TestReplacingTheValuesReportsAStoreFailureAsAServerError() {
	storeMock := newSharingPolicyStoreInterfaceMock(s.T())
	storeMock.EXPECT().GetOverlayValues(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil, errors.New("store unreachable"))
	hierarchy, enumerator := testResolver(s.T())
	svc := newSharingService(storeMock, nil, hierarchy, enumerator, inlineTx(s.T()), nil, nil, false)
	svc.RegisterResourceType(&testDeclaration{})

	replaceErr := svc.ReplaceOverlayValues(context.Background(), testType, testResource, ownerOU,
		[]string{"assignments"}, nil)

	s.Require().NotNil(replaceErr)
	s.Equal(tidcommon.InternalServerError.Code, replaceErr.Err.Code)
	s.Empty(replaceErr.FieldKey)
}

// A choice made before the field was pinned is not a choice the unit still holds, so the pin wins
// outright rather than the two being merged.
func (s *ServiceTestSuite) TestAStoredChoiceIsIgnoredOnceTheFieldIsPinned() {
	ctx := context.Background()
	owner, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, ownerOU, PolicyRequest{
		OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{
			"assignments": {
				Editable: true,
			},
		})),
	})
	s.Require().Nil(svcErr)
	s.Require().Nil(s.svc.SetOverlayValue(ctx, testType, testResource, rootOU, "assignments",
		[]string{"chosen"}))

	_, svcErr = s.svc.UpdatePolicy(ctx, owner.ID, PolicyRequest{
		OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{
			"assignments": {
				Editable: false,
				Value:    members("pinned"),
			},
		})),
		Version: owner.Version,
	})
	s.Require().Nil(svcErr)

	resolved, svcErr := s.svc.ResolveOverlayValues(ctx, testType, testResource, rootOU)
	s.Require().Nil(svcErr)
	s.Equal([]string{"pinned"}, resolved.Values["assignments"].Value)
	s.Equal(SourceRule, resolved.Values["assignments"].Source,
		"a value the unit can no longer change is not the unit's own")
	s.False(resolved.Values["assignments"].Editable)
}

// Deleting a choice returns the field to the rule, which is what makes the write reversible.
func (s *ServiceTestSuite) TestDeletingAChoiceReturnsTheFieldToTheRule() {
	s.shareWithRule(OverlayRule{Editable: true, Value: members("a"), AllowedValues: members("a", "b")})
	ctx := context.Background()
	s.Require().Nil(s.svc.SetOverlayValue(ctx, testType, testResource, rootOU, "assignments",
		[]string{"b"}))

	s.Require().Nil(s.svc.DeleteOverlayValue(ctx, testType, testResource, rootOU, "assignments"))

	resolved, svcErr := s.svc.ResolveOverlayValues(ctx, testType, testResource, rootOU)
	s.Require().Nil(svcErr)
	s.Equal([]string{"a"}, resolved.Values["assignments"].Value)
	s.Equal(SourceRule, resolved.Values["assignments"].Source)
}

// A finer field no policy names is governed by the coarser one it falls back to, and a value
// written to it is checked against that rule. Otherwise naming the finer key would be a way around
// the bound the coarse key carries.
func (s *ServiceTestSuite) TestAFallbackFieldIsWrittenAgainstTheCoarseRule() {
	s.shareWithRule(OverlayRule{Editable: true, AllowedValues: members("a")})
	ctx := context.Background()

	svcErr := s.svc.SetOverlayValue(ctx, testType, testResource, rootOU, "assignments.user",
		[]string{"z"})
	s.Require().NotNil(svcErr)
	s.Equal(ErrorValueNotPermitted.Code, svcErr.Code)

	s.Require().Nil(s.svc.SetOverlayValue(ctx, testType, testResource, rootOU, "assignments.user",
		[]string{"a"}), "the coarse rule permits this member, so the finer field takes it")
}

// The owner is answered too. It holds the resource without any policy reaching it, so a values
// lookup that only served sharees would report nothing for the one unit that owns the thing.
func (s *ServiceTestSuite) TestTheOwnerResolvesItsOwnValues() {
	ctx := context.Background()
	s.Require().Nil(s.svc.SetOverlayValue(ctx, testType, testResource, ownerOU, "assignments",
		[]string{"a"}))

	resolved, svcErr := s.svc.ResolveOverlayValues(ctx, testType, testResource, ownerOU)
	s.Require().Nil(svcErr)
	s.True(resolved.Owned)
	s.True(resolved.Visible)
	s.Equal([]string{"a"}, resolved.Values["assignments"].Value)
}

// A resource type keeping its own overlay values has opted out of the framework's table, and
// cleanup already defers to it. Writing there anyway would leave rows nothing ever deletes.
func (s *ServiceTestSuite) TestATypeHoldingItsOwnValuesIsNotServedFromTheFrameworkTable() {
	storeMock, store := newMockStore(s.T())
	hierarchy, enumerator := testResolver(s.T())
	svc := newSharingService(storeMock, nil, hierarchy, enumerator, inlineTx(s.T()), nil, nil, false)
	svc.RegisterResourceType(&cleanerDeclaration{})
	ctx := context.Background()

	svcErr := svc.SetOverlayValue(ctx, testType, testResource, rootOU, "assignments", []string{"a"})
	s.Require().NotNil(svcErr)
	s.Empty(store.values, "a value was written to a table the type's own cleanup never visits")

	_, svcErr = svc.ResolveOverlayValues(ctx, testType, testResource, rootOU)
	s.Require().NotNil(svcErr, "reporting no choices for a unit that has made some would be wrong")
}

// Clearing a field is something the unit did, so the rule's value must not reappear under it. The
// difference rides on nil versus empty, and a cleared set round-trips through the store as null.
func (s *ServiceTestSuite) TestAClearedFieldStaysCleared() {
	s.shareWithRule(OverlayRule{Editable: true, Value: members("a")})
	ctx := context.Background()

	s.Require().Nil(s.svc.SetOverlayValue(ctx, testType, testResource, rootOU, "assignments", nil))

	resolved, svcErr := s.svc.ResolveOverlayValues(ctx, testType, testResource, rootOU)
	s.Require().Nil(svcErr)
	s.Empty(resolved.Values["assignments"].Value, "the rule's value came back under a cleared field")
	s.Equal(SourceOverlay, resolved.Values["assignments"].Source)
}

// A field the resource stops declaring takes its rule and every unit's value with it, including a value the unit
// can no longer change because the rule that allowed it was pinned afterwards, which no other call can clear.
func (s *ServiceTestSuite) TestRemovingAFieldDropsItsRulesAndEveryUnitsValue() {
	s.shareWithRule(OverlayRule{Editable: true, Value: members("a"), AllowedValues: members("a", "b")})
	ctx := context.Background()
	s.Require().Nil(s.svc.SetOverlayValue(ctx, testType, testResource, rootOU, "assignments", []string{"b"}))
	policies, svcErr := s.svc.ListPolicies(ctx, testType, testResource)
	s.Require().Nil(svcErr)
	s.Require().NotEmpty(policies[0].Rules)

	s.Require().Nil(s.svc.RemoveField(ctx, testType, testResource, "assignments"))

	values, svcErr := s.svc.ListOverlayValues(ctx, testType, testResource)
	s.Require().Nil(svcErr)
	for _, byField := range values {
		s.NotContains(byField, "assignments")
	}
	policies, svcErr = s.svc.ListPolicies(ctx, testType, testResource)
	s.Require().Nil(svcErr)
	for _, policy := range policies {
		for _, rule := range policy.Rules {
			s.NotEqual("assignments", rule.FieldKey)
		}
	}
}

// A store that cannot remove the field is an internal failure, so a caller does not carry on as if it had.
func (s *ServiceTestSuite) TestRemovingAFieldReportsAStoreFailure() {
	storeMock := newSharingPolicyStoreInterfaceMock(s.T())
	storeMock.EXPECT().DeleteField(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(errors.New("store unreachable"))
	hierarchy, enumerator := testResolver(s.T())
	svc := newSharingService(storeMock, nil, hierarchy, enumerator, inlineTx(s.T()), nil, nil, false)

	svcErr := svc.RemoveField(context.Background(), testType, testResource, "assignments")

	s.Require().NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

// A store that cannot be reached is reported as an internal failure rather than as an empty answer.
// Answering a failed read with no values would tell an organization unit it holds nothing, and
// answering a failed write with success would lose the value it just chose.
func (s *ServiceTestSuite) TestAStoreFailureIsNotReportedAsAnEmptyAnswer() {
	storeMock := newSharingPolicyStoreInterfaceMock(s.T())
	a := mock.Anything
	boom := errors.New("store unreachable")
	storeMock.EXPECT().ListPoliciesRelevantToChain(a, a, a, a).Return(nil, nil).Maybe()
	storeMock.EXPECT().GetOverlayValues(a, a, a, a).Return(nil, boom).Maybe()
	storeMock.EXPECT().SetOverlayValue(a, a, a, a, a, a).Return(boom).Maybe()
	storeMock.EXPECT().DeleteOverlayValue(a, a, a, a, a).Return(boom).Maybe()

	hierarchy, enumerator := testResolver(s.T())
	svc := newSharingService(storeMock, nil, hierarchy, enumerator, inlineTx(s.T()), nil, nil, false)
	svc.RegisterResourceType(&testDeclaration{})
	ctx := context.Background()

	// The owner is visible without any policy, so these reach the store with nothing else in the way.
	svcErr := svc.SetOverlayValue(ctx, testType, testResource, ownerOU, "assignments", []string{"a"})
	s.Require().NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)

	svcErr = svc.DeleteOverlayValue(ctx, testType, testResource, ownerOU, "assignments")
	s.Require().NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)

	_, svcErr = svc.ResolveOverlayValues(ctx, testType, testResource, ownerOU)
	s.Require().NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

// A file declaring a policy for an organization unit the API already recorded one for is refused.
// Nothing folds the two stores together, so allowing it would leave the unit governed by a file and
// a database row at once, and the next startup would seed the declaration beside the row.
func (s *ServiceTestSuite) TestADeclarationCannotGovernAnOUAStoredPolicyAlreadyDoes() {
	ctx := context.Background()
	stored, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, ownerOU,
		PolicyRequest{OtherTreeRoots: roots(root(rootOU))})
	s.Require().Nil(svcErr)

	_, svcErr = s.svc.CreateDeclarativePolicy(ctx, testType, testResource, ownerOU, PolicyRequest{
		ID:             declaredID,
		OtherTreeRoots: roots(root(otherOU)),
	})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorDeclaredPolicyConflictsWithStored.Code, svcErr.Code)
	s.Contains(svcErr.ErrorDescription.DefaultValue, stored.ID,
		"the rejection has to name the row standing in the way, or an operator cannot go remove it")
}

// The refusal has to survive a restart, which is the case the reviewer raised: the declaration is
// replayed against a database that already holds the row, and must still be refused rather than
// seeded beside it.
func (s *ServiceTestSuite) TestAReplayedDeclarationIsStillRefusedAgainstAStoredPolicy() {
	ctx := context.Background()
	_, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, ownerOU,
		PolicyRequest{OtherTreeRoots: roots(root(rootOU))})
	s.Require().Nil(svcErr)

	// A restart replays the file against the same database, through a service holding no declared
	// state of its own.
	declStore := newFileBasedStore()
	hierarchy, enumerator := testResolver(s.T())
	restarted := newSharingService(s.store, declStore, hierarchy, enumerator,
		inlineTx(s.T()), nil, nil, false)
	restarted.RegisterResourceType(&testDeclaration{})

	_, svcErr = restarted.CreateDeclarativePolicy(ctx, testType, testResource, ownerOU, PolicyRequest{
		ID:             declaredID,
		OtherTreeRoots: roots(root(otherOU)),
	})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorDeclaredPolicyConflictsWithStored.Code, svcErr.Code)
	s.Empty(declStore.listForResource(testType, testResource),
		"the refused declaration was seeded anyway, so the unit is governed by both stores")
}

// The other order is refused too, so the guard does not depend on which arrived first.
func (s *ServiceTestSuite) TestAStoredPolicyCannotGovernAnOUADeclarationAlreadyDoes() {
	ctx := context.Background()
	_, svcErr := s.svc.CreateDeclarativePolicy(ctx, testType, testResource, ownerOU, PolicyRequest{
		ID:             declaredID,
		OtherTreeRoots: roots(root(rootOU)),
	})
	s.Require().Nil(svcErr)

	_, svcErr = s.svc.CreatePolicy(ctx, testType, testResource, ownerOU,
		PolicyRequest{OtherTreeRoots: roots(root(otherOU))})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorPolicyExists.Code, svcErr.Code)
}

// Re-applying the same file is still an upsert. The guard has to separate a declaration colliding
// with a stored row from one replacing what it declared itself, or every restart would fail.
func (s *ServiceTestSuite) TestAReappliedDeclarationStillReplacesItsOwn() {
	ctx := context.Background()
	_, svcErr := s.svc.CreateDeclarativePolicy(ctx, testType, testResource, ownerOU, PolicyRequest{
		ID:             declaredID,
		OtherTreeRoots: roots(root(rootOU)),
	})
	s.Require().Nil(svcErr)

	again, svcErr := s.svc.CreateDeclarativePolicy(ctx, testType, testResource, ownerOU, PolicyRequest{
		ID:             declaredID,
		OtherTreeRoots: roots(root(otherOU)),
	})

	s.Require().Nil(svcErr, "a file re-applying itself is an upsert, not a conflict")
	s.Equal(declaredID, again.ID)
	s.Len(s.declStore.listForResource(testType, testResource), 1,
		"the replay appended a second declared policy instead of replacing the first")
}

// A declaration for a different organization unit is unaffected: the rule is one policy per unit
// per resource, not one policy per resource.
func (s *ServiceTestSuite) TestADeclarationForAnotherOUIsUnaffectedByAStoredPolicy() {
	ctx := context.Background()
	_, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, ownerOU,
		PolicyRequest{OtherTreeRoots: roots(root(rootOU))})
	s.Require().Nil(svcErr)

	_, svcErr = s.svc.CreateDeclarativePolicy(ctx, testType, testResource, ownerOU, PolicyRequest{
		ID:             declaredID,
		InitiatingOUID: rootOU,
		ChildUnits:     entry(childOU),
	})

	s.Require().Nil(svcErr)
}

// A resource type that declares no overlay field is the second shape the framework has to serve.
// Sharing one hands over visibility and nothing else: there is no field to narrow, no value to
// choose and nothing to clean up. These cover that shape; everything above exercises a type whose
// fields are the point.

// declareFieldless issues the one kind of policy a fieldless type can carry: a reach, and no rules.
func (s *ServiceTestSuite) declareFieldless(id string, req PolicyRequest) *tidcommon.ServiceError {
	req.ID = id
	_, svcErr := s.svc.CreateDeclarativePolicy(context.Background(), fieldlessType, testResource,
		ownerOU, req)
	return svcErr
}

// A blanket policy reaches every organization unit, which is all sharing a fieldless type means:
// those units may be named, and nothing about the resource changes.
func (s *ServiceTestSuite) TestABlanketPolicyOnAFieldlessTypeReachesAllUnits() {
	s.Require().Nil(s.declareFieldless(declaredID, PolicyRequest{AllUnits: allUnits()}))

	for _, ouID := range []string{rootOU, childOU, grandOU, otherOU} {
		visible, svcErr := s.svc.IsVisible(context.Background(), fieldlessType, testResource, ouID)
		s.Require().Nil(svcErr)
		s.True(visible, ouID+" is reached by a deployment-wide policy")
	}
}

// A carve-out takes the branch beneath it, so a resource shared to everyone except one unit is not
// reachable by that unit's children either.
func (s *ServiceTestSuite) TestACarveOutOnAFieldlessTypeTakesTheBranchBeneathIt() {
	s.Require().Nil(s.declareFieldless(declaredID,
		PolicyRequest{AllUnits: allUnits(childOU)}))

	for ouID, want := range map[string]bool{rootOU: true, childOU: false, grandOU: false, otherOU: true} {
		visible, svcErr := s.svc.IsVisible(context.Background(), fieldlessType, testResource, ouID)
		s.Require().Nil(svcErr)
		s.Equal(want, visible, ouID)
	}
}

// The owner needs no policy of its own, so a fieldless resource nobody has shared is still visible
// in the organization unit that owns it.
func (s *ServiceTestSuite) TestTheOwnerOfAFieldlessTypeNeedsNoPolicy() {
	visible, svcErr := s.svc.IsVisible(context.Background(), fieldlessType, testResource, ownerOU)

	s.Require().Nil(svcErr)
	s.True(visible)
}

// Being reached hands over no field. This is what "a sharee may not edit anything" means in the
// framework: a policy can only speak about fields the type declares, and this type declares none.
func (s *ServiceTestSuite) TestBeingReachedHandsOverNoFieldWhenNoneAreDeclared() {
	s.Require().Nil(s.declareFieldless(declaredID, PolicyRequest{AllUnits: allUnits()}))

	resolved, svcErr := s.svc.ResolveOverlayRules(context.Background(), fieldlessType, testResource, childOU)

	s.Require().Nil(svcErr)
	s.True(resolved.Visible)
	s.Empty(resolved.Rules, "there is no field to hold a rule")
	s.Empty(resolved.Sources)
}

// A rule naming a field the type never declared is refused rather than stored and ignored, so a file
// that tries to hand part of the resource over fails at startup instead of taking no effect.
func (s *ServiceTestSuite) TestARuleOnAFieldlessTypeIsRefusedHavingNoFieldToName() {
	_, svcErr := s.svc.CreateDeclarativePolicy(context.Background(), fieldlessType, testResource, ownerOU,
		PolicyRequest{
			ID: declaredID,
			AllUnits: allUnitsWith(map[string]OverlayRule{
				"anything": {
					Editable: true,
				},
			}),
		})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorUnknownFieldKey.Code, svcErr.Code)
}

// The file owns the policy, so it cannot be deleted through the API: a resource shared by a file
// stays shared until that file says otherwise.
func (s *ServiceTestSuite) TestADeclaredPolicyOnAFieldlessTypeCannotBeDeleted() {
	s.Require().Nil(s.declareFieldless(declaredID, PolicyRequest{AllUnits: allUnits()}))

	svcErr := s.svc.DeletePolicy(context.Background(), declaredID)

	s.Require().NotNil(svcErr)
	s.Equal(ErrorPolicyDeclared.Code, svcErr.Code)
}

// Re-declaring for the same organization unit replaces what was declared rather than adding to it,
// which is what makes replaying a file on every startup idempotent instead of accumulating.
//
// The replacement is keyed on the resource and the initiating organization unit, not on the policy
// id, so a file that rewrites its policy under a new id still replaces the old one. The consequence
// worth knowing: two separate documents declaring policies for one resource and one initiator
// collapse to whichever loaded last, rather than being reported as a conflict.
func (s *ServiceTestSuite) TestRedeclaringForTheSameInitiatorReplacesIt() {
	ctx := context.Background()
	s.Require().Nil(s.declareFieldless(declaredID, PolicyRequest{AllUnits: allUnits()}))
	reachedBefore, svcErr := s.svc.IsVisible(ctx, fieldlessType, testResource, otherOU)
	s.Require().Nil(svcErr)
	s.Require().True(reachedBefore, "a deployment-wide policy reaches another tree")

	s.Require().Nil(s.declareFieldless("a-second-policy-id", PolicyRequest{ChildUnits: allChildren()}))

	held, svcErr := s.svc.ListPolicies(ctx, fieldlessType, testResource)
	s.Require().Nil(svcErr)
	s.Require().Len(held, 1, "one organization unit holds one policy, however often it is declared")
	s.Equal("a-second-policy-id", held[0].ID, "the latest application of the file is what stands")

	reachedAfter, svcErr := s.svc.IsVisible(ctx, fieldlessType, testResource, otherOU)
	s.Require().Nil(svcErr)
	s.False(reachedAfter, "and the reach it replaced is gone with it")
}

// What a create may not introduce, an edit may still carry. A policy imported with a
// deployment-wide reach is an ordinary stored policy: its exclusions are rewritten, and it is
// deleted, through the same API as any other. Only widening is out of reach, which is what keeps
// the create-time refusal from being walked around by editing a narrower policy into one of these
// grants.
func (s *ServiceTestSuite) TestImportedDeploymentWidePolicyIsEditableAndDeletable() {
	ctx := context.Background()

	imported, svcErr := s.importCreate(ctx, testResource, ownerOU,
		PolicyRequest{AllUnits: allUnits()})
	s.Require().Nil(svcErr)
	s.Require().False(imported.Declared, "an imported policy is stored, not declared")

	edited, svcErr := s.svc.UpdatePolicy(ctx, imported.ID, PolicyRequest{
		Version:  imported.Version,
		AllUnits: allUnits(childOU),
	})
	s.Require().Nil(svcErr, "restating the section carries its exclusions")
	s.Require().NotNil(edited.AllUnits)
	s.Equal([]string{childOU}, edited.AllUnits.ExcludedOUIDs)
	s.Equal(imported.Version+1, edited.Version)

	// Handing the unit back is the same edit in the other direction.
	handedBack, svcErr := s.svc.UpdatePolicy(ctx, imported.ID, PolicyRequest{
		Version:  edited.Version,
		AllUnits: allUnits(),
	})
	s.Require().Nil(svcErr)
	s.Empty(handedBack.AllUnits.ExcludedOUIDs)

	s.Nil(s.svc.DeletePolicy(ctx, imported.ID))
}

// The row answers to two constraints, and a replay that brings its own id can lose on either. Here
// the winner holds the id but belongs to a different organization unit, so the lookup by initiator
// finds nothing and only the id names it. Without that second lookup this is a server error, which
// describes neither constraint.
func (s *ServiceTestSuite) TestCreateNamesTheWinnerWhenTwoReplaysShareAnID() {
	const replayedID = "01900000-0000-7000-8000-00000000beef"
	winner := Policy{
		ID:             replayedID,
		ResourceType:   testType,
		ResourceID:     testResource,
		OwningOUID:     ownerOU,
		InitiatingOUID: childOU,
		Stage:          stageShare,
		Version:        1,
	}
	s.store.beforeCreate = func() {
		s.store.policies[winner.ID] = winner
		s.store.failNext = errors.New("duplicate key value violates unique constraint")
		s.store.beforeCreate = nil
	}

	_, svcErr := s.importCreate(context.Background(), testResource, ownerOU,
		PolicyRequest{ID: replayedID, OtherTreeRoots: roots(root(rootOU))})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorPolicyExists.Code, svcErr.Code)
	s.Contains(svcErr.ErrorDescription.DefaultValue, replayedID,
		"the refusal names the id that was taken rather than reporting a server error")
}

// An id has to be free in both stores, not only among declarations. A lookup by id answers from
// the database first, so a declaration keeping an id a stored policy holds would be unreachable by
// that id while still listed under its own resource, and a reshare naming it as its parent would
// resolve to the other policy.
func (s *ServiceTestSuite) TestADeclarationCannotTakeAStoredPolicysID() {
	ctx := context.Background()
	stored, svcErr := s.importCreate(ctx, testResource, rootOU,
		PolicyRequest{ID: declaredID, ChildUnits: allChildren()})
	s.Require().Nil(svcErr)

	_, svcErr = s.svc.CreateDeclarativePolicy(ctx, testType, "another-resource", ownerOU,
		PolicyRequest{ID: declaredID, AllUnits: allUnits()})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorDeclaredPolicyIDConflict.Code, svcErr.Code)

	// The stored policy keeps the id, and keeps answering by it.
	got, svcErr := s.svc.GetPolicy(ctx, declaredID)
	s.Require().Nil(svcErr)
	s.Equal(stored.ResourceID, got.ResourceID)
}

// A request carrying an id is a replay of a policy that already existed, so it keeps that id. An
// export writes it into the document, and a reshare beneath it points at it, so minting a new one
// on the way back in would orphan the reference.
func (s *ServiceTestSuite) TestReplayKeepsAnIDTheDocumentCarries() {
	p, svcErr := s.importCreate(context.Background(), testResource, ownerOU,
		PolicyRequest{
			ID:             "0195a2c0-6f3e-7a21-9f2a-2c4f8f1d9a10",
			OtherTreeRoots: roots(root(rootOU)),
		})

	s.Require().Nil(svcErr)
	s.Equal("0195a2c0-6f3e-7a21-9f2a-2c4f8f1d9a10", p.ID)
}

// A version counts the edits made to a policy in this deployment. A document's version describes
// edits made elsewhere, so a policy the replay creates starts at the first version.
func (s *ServiceTestSuite) TestReplayStartsANewPolicyAtTheFirstVersion() {
	p, svcErr := s.importCreate(context.Background(), testResource, ownerOU,
		PolicyRequest{Version: 7, OtherTreeRoots: roots(root(rootOU))})

	s.Require().Nil(svcErr)
	s.Equal(1, p.Version, "a new policy starts at the first version, whatever the document says")
}

// A fresh create starts at the first version, whether the request says nothing or says zero.
func (s *ServiceTestSuite) TestCreateStartsAtTheFirstVersionWithoutOne() {
	for _, version := range []int{0, -3} {
		s.SetupTest()
		p, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
			PolicyRequest{Version: version, OtherTreeRoots: roots(root(rootOU))})

		s.Require().Nil(svcErr)
		s.Equal(1, p.Version)
	}
}

// A request carrying none is a fresh create and is given one.
func (s *ServiceTestSuite) TestCreateMintsAnIDWhenTheRequestCarriesNone() {
	p, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
		PolicyRequest{OtherTreeRoots: roots(root(rootOU))})

	s.Require().Nil(svcErr)
	s.NotEmpty(p.ID)
}

// An id another policy already holds is answered as a conflict rather than left to fail as a
// duplicate key deep in the store.
func (s *ServiceTestSuite) TestReplayRefusesAnIDAnotherPolicyOfTheResourceHolds() {
	first, svcErr := s.importCreate(context.Background(), testResource, ownerOU,
		PolicyRequest{ID: "taken", OtherTreeRoots: roots(root(rootOU))})
	s.Require().Nil(svcErr)

	_, svcErr = s.importCreate(context.Background(), testResource, ownerOU,
		PolicyRequest{ID: first.ID, InitiatingOUID: rootOU, ChildUnits: children(unit(childOU))})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorPolicyExists.Code, svcErr.Code)
}

// A document copied to make another resource still carries the source's policy ids. Nothing in it
// depends on them, so the copy's policy is stored under a fresh id and the source keeps its own.
func (s *ServiceTestSuite) TestReplayMintsAnIDAnotherResourceHolds() {
	ctx := context.Background()
	source, svcErr := s.importCreate(ctx, testResource, ownerOU,
		PolicyRequest{ID: "taken", OtherTreeRoots: roots(root(rootOU))})
	s.Require().Nil(svcErr)

	copied, svcErr := s.importCreate(ctx, "another-resource", ownerOU,
		PolicyRequest{ID: source.ID, OtherTreeRoots: roots(root(rootOU))})

	s.Require().Nil(svcErr)
	s.NotEmpty(copied.ID)
	s.NotEqual(source.ID, copied.ID, "the copy is given an id of its own")
	still, svcErr := s.svc.GetPolicy(ctx, source.ID)
	s.Require().Nil(svcErr)
	s.Equal(testResource, still.ResourceID, "and the source keeps its id")
}

// An export replayed through the create path reproduces the policy it was taken from, id included,
// which is what makes export and import a round trip rather than a copy.
func (s *ServiceTestSuite) TestAnExportedPolicyReplaysUnderItsOwnID() {
	original := s.share(nil)

	exported, svcErr := s.svc.ExportPolicies(context.Background(), testType, testResource)
	s.Require().Nil(svcErr)
	s.Require().Len(exported, 1)
	s.Require().Equal(original.ID, exported[0].Request.ID)

	s.Require().Nil(s.svc.DeletePolicy(context.Background(), original.ID))

	replayed, svcErr := s.importCreate(context.Background(), testResource, ownerOU,
		exported[0].Request)

	s.Require().Nil(svcErr)
	s.Equal(original.ID, replayed.ID, "a replay reproduces the policy, id included")
	s.Equal(1, replayed.Version, "and, being new here, at the first version")
}

// Every path into the framework records a deployment-wide grant the same way. Only where the policy
// is kept differs: a resource file's in memory, the others stored.
func (s *ServiceTestSuite) TestDeploymentWideGrantIsAcceptedOnEveryPath() {
	for _, tc := range []struct {
		name string
		req  PolicyRequest
	}{
		{"allUnits", PolicyRequest{AllUnits: allUnits()}},
		{"otherTreeRoots with mode all", PolicyRequest{OtherTreeRoots: allRoots()}},
	} {
		req := func() PolicyRequest {
			out := tc.req
			out.ID = declaredID
			return out
		}

		s.Run(tc.name+" through the public create", func() {
			s.SetupTest()

			p, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
				req())

			s.Require().Nil(svcErr)
			s.Require().Len(p.grants(), 1)
			s.False(p.Declared)
		})

		s.Run(tc.name+" imported from a document", func() {
			s.SetupTest()

			p, svcErr := s.importCreate(context.Background(), testResource, ownerOU,
				req())

			s.Require().Nil(svcErr)
			s.Require().Len(p.grants(), 1)
			s.Equal(tc.req.AllUnits != nil, p.AllUnits != nil)
			s.Equal(tc.req.OtherTreeRoots != nil, p.OtherTreeRoots != nil)
			s.False(p.Declared, "an import is stored, not held in memory")
		})

		s.Run(tc.name+" declared in a resource file", func() {
			s.SetupTest()

			p, svcErr := s.declarative().CreateDeclarativePolicy(context.Background(), testType,
				testResource, ownerOU, req())

			s.Require().Nil(svcErr)
			s.True(p.Declared)
		})
	}
}

// Everything else an import is held to is unchanged: it is stored like any other policy, and the
// one-hop rule still bounds what it may name.
func (s *ServiceTestSuite) TestImportIsStillHeldToEveryOtherRule() {
	_, svcErr := s.importCreate(context.Background(), testResource, ownerOU,
		PolicyRequest{ChildUnits: children(unit(grandOU))})

	s.Require().NotNil(svcErr, "a grandchild is not a direct child, imported or not")
	s.Equal(ErrorInvalidTargetOU.Code, svcErr.Code)
}

// The public create supplies the id and the version itself. Keeping a document's own is what a
// replay does, and only this package replays documents.
func (s *ServiceTestSuite) TestThePublicCreateIgnoresACallersIDAndVersion() {
	created, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
		PolicyRequest{
			ID:         "an-id-the-caller-chose",
			Version:    7,
			ChildUnits: allChildren(),
		})

	s.Require().Nil(svcErr)
	s.NotEqual("an-id-the-caller-chose", created.ID, "the framework mints the id")
	s.Equal(1, created.Version, "a create starts at version one")
}

// A policy created either way is stored, so neither can be mistaken for a declaration and so
// escape an edit or a delete.
func (s *ServiceTestSuite) TestNeitherPathProducesADeclaredPolicy() {
	s.Run("request", func() {
		s.SetupTest()
		p, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
			PolicyRequest{OtherTreeRoots: roots(root(rootOU))})
		s.Require().Nil(svcErr)
		s.False(p.Declared)
	})

	s.Run("replay", func() {
		s.SetupTest()
		p, svcErr := s.importCreate(context.Background(), testResource, ownerOU,
			PolicyRequest{OtherTreeRoots: roots(root(rootOU))})
		s.Require().Nil(svcErr)
		s.False(p.Declared)
	})
}

// A document whose organization unit holds no policy yet records a new one, with the id the
// document carries: a replay that minted its own would orphan anything pointing at the old one.
func (s *ServiceTestSuite) TestReplayCreatesWhatIsMissing() {
	replay, replayErr := s.svc.ReplacePoliciesForResource(context.Background(), testType,
		testResource, rootOU, []PolicyRequest{{
			ID:         declaredID,
			ChildUnits: allChildren(),
		}})

	s.Require().Nil(replayErr)
	s.Empty(replay.Skipped)
	stored, svcErr := s.svc.GetPolicy(context.Background(), declaredID)
	s.Require().Nil(svcErr)
	s.Equal(rootOU, stored.InitiatingOUID)
	s.False(stored.Declared, "a replay stores its policies rather than declaring them")
}

// A replay matches on the organization unit that issues the policy, not on the id the document
// carries, which is what makes re-importing a rewritten document an edit rather than a collision.
func (s *ServiceTestSuite) TestReplayReplacesWhatTheUnitAlreadyHolds() {
	ctx := context.Background()
	first, svcErr := s.importCreate(ctx, testResource, rootOU,
		PolicyRequest{ChildUnits: allChildren()})
	s.Require().Nil(svcErr)

	_, replayErr := s.svc.ReplacePoliciesForResource(ctx, testType, testResource, rootOU,
		[]PolicyRequest{{
			ID:         "an-id-the-document-made-up",
			ChildUnits: allChildren(childOU),
		}})

	s.Require().Nil(replayErr)
	all, _ := s.svc.ListPolicies(ctx, testType, testResource)
	s.Require().Len(all, 1, "the unit's one policy was replaced, not joined by a second")
	s.Equal(first.ID, all[0].ID, "matched on the initiating unit, not the document's id")
	s.Equal([]string{childOU}, all[0].ChildUnits.ExcludedOUIDs)
}

// A declared policy belongs to the file that declares it, so the document's policy for that unit is
// dropped and reported rather than applied.
func (s *ServiceTestSuite) TestReplaySkipsADeclaredPolicy() {
	declared := s.declaredBlanket(PolicyRequest{AllUnits: allUnits()})

	replay, replayErr := s.svc.ReplacePoliciesForResource(context.Background(), testType,
		testResource, ownerOU, []PolicyRequest{{ChildUnits: allChildren()}})

	s.Require().Nil(replayErr)
	s.Require().Len(replay.Skipped, 1)
	s.Equal(0, replay.Skipped[0].Index)
	s.Equal(ownerOU, replay.Skipped[0].InitiatingOUID)
	s.Equal(declared.ID, replay.Skipped[0].DeclaredPolicyID)
}

// A document is one decision, so a refusal partway leaves none of it applied. The whole replay is
// one transaction, so this is a rollback rather than a compensating write.
func (s *ServiceTestSuite) TestReplayUndoesWhatItCreatedWhenALaterPolicyFails() {
	ctx := context.Background()
	s.withRollback()

	replay, replayErr := s.svc.ReplacePoliciesForResource(ctx, testType, testResource, rootOU,
		[]PolicyRequest{
			{InitiatingOUID: rootOU, ChildUnits: allChildren()},
			{InitiatingOUID: childOU, ChildUnits: &ChildUnitsRequest{Mode: "sideways"}},
		})

	s.Require().NotNil(replayErr)
	s.Equal(1, replayErr.Index, "the refusal names where in the document the policy sat")
	s.Equal(childOU, replayErr.InitiatingOUID)
	s.Empty(replay.Skipped)

	all, _ := s.svc.ListPolicies(ctx, testType, testResource)
	s.Empty(all, "the policy the replay created before the refusal was removed")
}

// The same holds for a policy the replay replaced: its previous contents go back.
func (s *ServiceTestSuite) TestReplayRestoresWhatItReplacedWhenALaterPolicyFails() {
	ctx := context.Background()
	s.withRollback()
	original, svcErr := s.importCreate(ctx, testResource, rootOU,
		PolicyRequest{ChildUnits: allChildren()})
	s.Require().Nil(svcErr)

	_, replayErr := s.svc.ReplacePoliciesForResource(ctx, testType, testResource, rootOU,
		[]PolicyRequest{
			{InitiatingOUID: rootOU, ChildUnits: allChildren(childOU)},
			{InitiatingOUID: childOU, ChildUnits: &ChildUnitsRequest{Mode: "sideways"}},
		})

	s.Require().NotNil(replayErr)
	restored, svcErr := s.svc.GetPolicy(ctx, original.ID)
	s.Require().Nil(svcErr)
	s.Empty(restored.ChildUnits.ExcludedOUIDs, "the exclusion the document added was taken back off")
}

// The reason the replay is one transaction rather than a compensating write: a narrowing edit
// deletes the reshares its sharees issued, and the document cannot recreate those. Rolling back is
// the only thing that brings them back.
func (s *ServiceTestSuite) TestReplayRestoresReshareslostToANarrowingEdit() {
	ctx := context.Background()
	s.withRollback()

	// The owner's policy stops at the child, so the child may reshare below it.
	owner, svcErr := s.importCreate(ctx, testResource, rootOU,
		PolicyRequest{ChildUnits: children(unit(childOU))})
	s.Require().Nil(svcErr)
	reshare, svcErr := s.importCreate(ctx, testResource, rootOU,
		PolicyRequest{InitiatingOUID: childOU, ChildUnits: children(unit(grandOU))})
	s.Require().Nil(svcErr)

	// A document that drops the child, then names a policy the framework refuses. Dropping the
	// child takes its reshare with it, and the refusal has to bring both back.
	_, replayErr := s.svc.ReplacePoliciesForResource(ctx, testType, testResource, rootOU,
		[]PolicyRequest{
			{InitiatingOUID: rootOU, OtherTreeRoots: roots(root(otherOU))},
			{InitiatingOUID: rootOU, ChildUnits: &ChildUnitsRequest{Mode: "sideways"}},
		})
	s.Require().NotNil(replayErr)

	stillOwner, svcErr := s.svc.GetPolicy(ctx, owner.ID)
	s.Require().Nil(svcErr, "the owner's policy is back")
	s.Require().NotNil(stillOwner.ChildUnits)
	s.Equal([]ChildUnit{{OUID: childOU, Reach: ReachUnit}}, stillOwner.ChildUnits.Units)

	stillReshare, svcErr := s.svc.GetPolicy(ctx, reshare.ID)
	s.Require().Nil(svcErr, "the child's reshare is back, which no compensating write could do")
	s.Equal([]ChildUnit{{OUID: grandOU, Reach: ReachUnit}}, stillReshare.ChildUnits.Units)
}

// A policy for an organization unit the document does not name is left alone: the document says
// nothing about it, so a replay is not a reconciliation.
func (s *ServiceTestSuite) TestReplayLeavesPoliciesTheDocumentDoesNotName() {
	ctx := context.Background()
	// The owner's policy stops at the child, which is what leaves the child free to reshare below
	// it: a policy already reaching past it would set those terms itself.
	_, svcErr := s.importCreate(ctx, testResource, rootOU,
		PolicyRequest{ChildUnits: children(unit(childOU))})
	s.Require().Nil(svcErr)
	untouched, svcErr := s.importCreate(ctx, testResource, rootOU,
		PolicyRequest{InitiatingOUID: childOU, ChildUnits: children(unit(grandOU))})
	s.Require().Nil(svcErr)

	// A document carrying only the owner's policy.
	_, replayErr := s.svc.ReplacePoliciesForResource(ctx, testType, testResource, rootOU,
		[]PolicyRequest{{InitiatingOUID: rootOU, ChildUnits: children(unit(childOU))}})

	s.Require().Nil(replayErr)
	all, _ := s.svc.ListPolicies(ctx, testType, testResource)
	s.Require().Len(all, 2, "the child's own policy is still there")
	still, svcErr := s.svc.GetPolicy(ctx, untouched.ID)
	s.Require().Nil(svcErr)
	s.Equal([]ChildUnit{{OUID: grandOU, Reach: ReachUnit}}, still.ChildUnits.Units)
}

// Exporting, replaying and exporting again has to agree with itself. Every edit bumps the version,
// so a replay that rewrote identical contents would hand back a different document each round.
func (s *ServiceTestSuite) TestReplayOfAnUnchangedDocumentIsAFixedPoint() {
	ctx := context.Background()
	original, svcErr := s.importCreate(ctx, testResource, rootOU,
		PolicyRequest{ChildUnits: allChildren(childOU)})
	s.Require().Nil(svcErr)

	for range 3 {
		exported, svcErr := s.svc.ExportPolicies(ctx, testType, testResource)
		s.Require().Nil(svcErr)
		s.Require().Len(exported, 1)
		s.Equal(original.Version, exported[0].Request.Version,
			"the export says the same version every time")

		_, replayErr := s.svc.ReplacePoliciesForResource(ctx, testType, testResource, rootOU,
			[]PolicyRequest{exported[0].Request})
		s.Require().Nil(replayErr)
	}

	settled, svcErr := s.svc.GetPolicy(ctx, original.ID)
	s.Require().Nil(svcErr)
	s.Equal(original.Version, settled.Version, "replaying what was exported changed nothing")

	// A document that does differ is still applied, so the comparison is not swallowing edits.
	_, replayErr := s.svc.ReplacePoliciesForResource(ctx, testType, testResource, rootOU,
		[]PolicyRequest{{InitiatingOUID: rootOU, ChildUnits: allChildren()}})
	s.Require().Nil(replayErr)
	edited, svcErr := s.svc.GetPolicy(ctx, original.ID)
	s.Require().Nil(svcErr)
	s.Equal(original.Version+1, edited.Version)
	s.Empty(edited.ChildUnits.ExcludedOUIDs, "the exclusion the document dropped was taken off")
}

// A document carrying no policies asks the framework nothing.
func (s *ServiceTestSuite) TestReplayWithoutPoliciesDoesNothing() {
	replay, replayErr := s.svc.ReplacePoliciesForResource(context.Background(), testType,
		testResource, rootOU, nil)

	s.Nil(replayErr)
	s.Empty(replay.Skipped)
}

// A resource's delete has to take its policies with it, reshares included, because nothing else
// removes the rows and a resource later created with the same id would come back already shared.
func (s *ServiceTestSuite) TestDeletePoliciesForResourceRemovesEverythingIncludingReshares() {
	ctx := context.Background()
	// The owner's policy stops at the child, so the child may reshare below it.
	owner, svcErr := s.importCreate(ctx, testResource, rootOU,
		PolicyRequest{ChildUnits: children(unit(childOU))})
	s.Require().Nil(svcErr)
	reshare, svcErr := s.importCreate(ctx, testResource, rootOU,
		PolicyRequest{InitiatingOUID: childOU, ChildUnits: children(unit(grandOU))})
	s.Require().Nil(svcErr)

	s.Require().Nil(s.svc.DeletePoliciesForResource(ctx, testType, testResource))

	remaining, svcErr := s.svc.ListPolicies(ctx, testType, testResource)
	s.Require().Nil(svcErr)
	s.Empty(remaining, "the resource holds no policy afterwards")
	_, svcErr = s.svc.GetPolicy(ctx, owner.ID)
	s.Require().NotNil(svcErr)
	_, svcErr = s.svc.GetPolicy(ctx, reshare.ID)
	s.Require().NotNil(svcErr, "the reshare went with the policy that carried it")
}

// A resource holding no policy is the ordinary case for every resource nobody shared, so the purge
// asks the framework nothing and succeeds.
func (s *ServiceTestSuite) TestDeletePoliciesForResourceIsFineWithNone() {
	s.Nil(s.svc.DeletePoliciesForResource(context.Background(), testType, "a-resource-nobody-shared"))
}

// A declaration is its file, so a resource delete leaves it alone rather than failing on it.
func (s *ServiceTestSuite) TestDeletePoliciesForResourceLeavesADeclarationAlone() {
	declared := s.declaredBlanket(PolicyRequest{AllUnits: allUnits()})

	s.Require().Nil(s.svc.DeletePoliciesForResource(context.Background(), testType, testResource))

	still, svcErr := s.svc.GetPolicy(context.Background(), declared.ID)
	s.Require().Nil(svcErr)
	s.True(still.Declared)
}

// A document is read entry by entry against the state the replay has reached, not against a list
// taken before it started. An earlier entry that narrows the owner's policy takes the reshare
// beneath it, and the entry describing that reshare must not be read as unchanged and skipped.
func (s *ServiceTestSuite) TestReplayDoesNotSkipAReshareAnEarlierEntryRemoved() {
	ctx := context.Background()
	s.withRollback()

	// The owner stops at the child, so the child may reshare below it.
	_, svcErr := s.importCreate(ctx, testResource, rootOU,
		PolicyRequest{ChildUnits: children(unit(childOU))})
	s.Require().Nil(svcErr)
	reshare, svcErr := s.importCreate(ctx, testResource, rootOU,
		PolicyRequest{InitiatingOUID: childOU, ChildUnits: children(unit(grandOU))})
	s.Require().Nil(svcErr)

	// The document narrows the owner's policy away from the child, then restates the child's
	// reshare unchanged. The first entry takes the reshare with it, so the second describes a
	// policy that no longer exists and whose issuer can no longer see the resource.
	_, replayErr := s.svc.ReplacePoliciesForResource(ctx, testType, testResource, rootOU,
		[]PolicyRequest{
			{InitiatingOUID: rootOU, OtherTreeRoots: roots(root(otherOU))},
			{InitiatingOUID: childOU, ChildUnits: children(unit(grandOU))},
		})

	s.Require().NotNil(replayErr, "the document is refused rather than reporting success")
	s.Equal(1, replayErr.Index, "the refusal names the entry that can no longer be applied")
	s.Equal(childOU, replayErr.InitiatingOUID)

	// The refusal rolls the whole document back, so the reshare is still there.
	still, svcErr := s.svc.GetPolicy(ctx, reshare.ID)
	s.Require().Nil(svcErr)
	s.Equal([]ChildUnit{{OUID: grandOU, Reach: ReachUnit}}, still.ChildUnits.Units)
}

// An organization unit a policy names can be deleted while the policy still names it. Cleanup has
// nothing to do for that unit, so the policy must still be removable: failing on the missing unit
// would make every retry stop at the same place and leave the policy permanently undeletable.
func (s *ServiceTestSuite) TestDeletePolicyToleratesANamedOUThatIsGone() {
	// Each case is a policy naming an organization unit the tree does not hold, which is what a
	// policy looks like after its named unit is deleted. A subtree or root reach also walks down
	// from the missing unit, so the walk has to come back empty rather than fail.
	cases := []struct {
		name   string
		id     string
		policy func(id string) Policy
	}{
		{"a child unit alone", "01900000-0000-7000-8000-0000000000d1", func(id string) Policy {
			return goneUnitPolicy(id, &ChildUnits{Mode: ChildUnitsSelected,
				Units: []ChildUnit{{OUID: "an-ou-since-deleted", Reach: ReachUnit}}}, nil)
		}},
		{"a child unit and its subtree", "01900000-0000-7000-8000-0000000000d2", func(id string) Policy {
			return goneUnitPolicy(id, &ChildUnits{Mode: ChildUnitsSelected,
				Units: []ChildUnit{{OUID: "an-ou-since-deleted", Reach: ReachSubtree}}}, nil)
		}},
		{"the root of another tree", "01900000-0000-7000-8000-0000000000d3", func(id string) Policy {
			return goneUnitPolicy(id, nil, &OtherTreeRoots{Mode: OtherTreeRootsSelected,
				Units: []string{"an-ou-since-deleted"}})
		}},
	}

	for _, tc := range cases {
		s.Run(tc.name, func() {
			ctx := context.Background()
			stored := tc.policy(tc.id)
			s.store.policies[stored.ID] = stored
			s.store.order = append(s.store.order, stored.ID)

			s.Require().Nil(s.svc.DeletePolicy(ctx, stored.ID), "the policy is removable")

			_, svcErr := s.svc.GetPolicy(ctx, stored.ID)
			s.Require().NotNil(svcErr, "and it is gone")
		})
	}
}

// goneUnitPolicy is the owner's policy for the test resource, stored as is.
func goneUnitPolicy(id string, childUnits *ChildUnits, otherTreeRoots *OtherTreeRoots) Policy {
	return Policy{
		ID:             id,
		ResourceType:   testType,
		ResourceID:     testResource,
		OwningOUID:     rootOU,
		InitiatingOUID: rootOU,
		Stage:          stageShare,
		Version:        1,
		ChildUnits:     childUnits,
		OtherTreeRoots: otherTreeRoots,
	}
}

// forgetOU points the service at a tree that no longer holds ouID, which is what it sees once that
// organization unit is deleted.
func (s *ServiceTestSuite) forgetOU(ouID string) {
	tree := fixtureTree()
	delete(tree.ancestors, ouID)
	hierarchy, enumerator := resolverOver(s.T(), tree)
	svc := s.svc.(*sharingService)
	svc.ouHierarchyResolver = hierarchy
	svc.ouEnumerator = enumerator
}

// moveOU points the service at a tree where ouID, a unit with nothing beneath it, sits under
// newParent, which is what it sees once that organization unit is moved.
func (s *ServiceTestSuite) moveOU(ouID, newParent string) {
	tree := fixtureTree()
	tree.ancestors[ouID] = append([]string{newParent}, tree.ancestors[newParent]...)
	hierarchy, enumerator := resolverOver(s.T(), tree)
	svc := s.svc.(*sharingService)
	svc.ouHierarchyResolver = hierarchy
	svc.ouEnumerator = enumerator
}

// seedLeafReshare shares the resource with a unit that has no children of its own, stopping there,
// and has that unit share it on to every child it may later have. A leaf is the unit an
// organization unit delete reaches first.
func (s *ServiceTestSuite) seedLeafReshare() (owner, reshare Policy) {
	ctx := context.Background()
	owner, svcErr := s.importCreate(ctx, testResource, rootOU,
		PolicyRequest{ChildUnits: children(unit(nestedOwnerOU), unit(childOU))})
	s.Require().Nil(svcErr)
	reshare, svcErr = s.importCreate(ctx, testResource, rootOU,
		PolicyRequest{InitiatingOUID: nestedOwnerOU, ChildUnits: allChildren()})
	s.Require().Nil(svcErr)
	return owner, reshare
}

// The owner's own policy is exported without an issuer, so a replay gives it to whichever unit owns
// the resource where the document lands. A reshare keeps its issuer, which is what tells it apart.
func (s *ServiceTestSuite) TestExportLeavesTheIssuerOffTheOwnersPolicy() {
	ctx := context.Background()
	_, svcErr := s.importCreate(ctx, testResource, rootOU, PolicyRequest{ChildUnits: children(unit(childOU))})
	s.Require().Nil(svcErr)
	_, svcErr = s.importCreate(ctx, testResource, rootOU,
		PolicyRequest{InitiatingOUID: childOU, ChildUnits: children(unit(grandOU))})
	s.Require().Nil(svcErr)

	exported, svcErr := s.svc.ExportPolicies(ctx, testType, testResource)

	s.Require().Nil(svcErr)
	s.Require().Len(exported, 2)
	s.Empty(exported[0].Request.InitiatingOUID, "the owner's policy names no issuer")
	s.Equal(rootOU, exported[0].InitiatingOUID, "though the export still says whose it was")
	s.Equal(childOU, exported[1].Request.InitiatingOUID, "a reshare keeps its issuer")
}

// Replayed onto a resource with a different owner, the exported owner's policy is issued by that
// owner. Read under the unit the document came from, it would be someone else's reshare.
func (s *ServiceTestSuite) TestAnExportedOwnerPolicyReplaysUnderTheStoredOwner() {
	ctx := context.Background()
	original, svcErr := s.importCreate(ctx, testResource, rootOU, PolicyRequest{ChildUnits: allChildren()})
	s.Require().Nil(svcErr)
	exported, svcErr := s.svc.ExportPolicies(ctx, testType, testResource)
	s.Require().Nil(svcErr)
	s.Require().Nil(s.svc.DeletePolicy(ctx, original.ID))

	_, replayErr := s.svc.ReplacePoliciesForResource(ctx, testType, "resource-2", ownerOU,
		[]PolicyRequest{exported[0].Request})

	s.Require().Nil(replayErr)
	held, svcErr := s.svc.ListPolicies(ctx, testType, "resource-2")
	s.Require().Nil(svcErr)
	s.Require().Len(held, 1)
	s.Equal(ownerOU, held[0].InitiatingOUID)
	s.Equal(stageShare, held[0].Stage)
}

// A unit that issued a policy can be deleted while the policy stays. Edits of the resource then
// still go through, and the cleanup after the edit takes the policy of the unit that is gone.
func (s *ServiceTestSuite) TestAnEditStillWorksAfterAReshareIssuerIsDeleted() {
	ctx := context.Background()
	s.withRollback()
	owner, reshare := s.seedLeafReshare()
	s.forgetOU(nestedOwnerOU)

	_, svcErr := s.svc.UpdatePolicy(ctx, owner.ID,
		PolicyRequest{ChildUnits: children(unit(childOU)), Version: owner.Version})

	s.Require().Nil(svcErr, "the unit that is gone neither blocks the edit nor needs re-narrowing")
	_, svcErr = s.svc.GetPolicy(ctx, reshare.ID)
	s.Require().NotNil(svcErr, "and its reshare goes with the cleanup")
	s.Equal(ErrorPolicyNotFound.Code, svcErr.Code)
}

// The same holds for an import that changes the owner's policy.
func (s *ServiceTestSuite) TestAReplayStillWorksAfterAReshareIssuerIsDeleted() {
	ctx := context.Background()
	s.withRollback()
	_, reshare := s.seedLeafReshare()
	s.forgetOU(nestedOwnerOU)

	_, replayErr := s.svc.ReplacePoliciesForResource(ctx, testType, testResource, rootOU,
		[]PolicyRequest{{InitiatingOUID: rootOU, ChildUnits: children(unit(childOU))}})

	s.Require().Nil(replayErr)
	_, svcErr := s.svc.GetPolicy(ctx, reshare.ID)
	s.Require().NotNil(svcErr)
	s.Equal(ErrorPolicyNotFound.Code, svcErr.Code)
}

// Deleting the policy that reached a unit that is gone takes that unit's own policy too, rather
// than leaving it behind with no issuer and no parent.
func (s *ServiceTestSuite) TestDeletingAPolicyTakesTheReshareOfAUnitThatIsGone() {
	ctx := context.Background()
	s.withRollback()
	owner, reshare := s.seedLeafReshare()
	s.forgetOU(nestedOwnerOU)

	s.Require().Nil(s.svc.DeletePolicy(ctx, owner.ID))

	all, svcErr := s.svc.ListPolicies(ctx, testType, testResource)
	s.Require().Nil(svcErr)
	s.Empty(all, "nothing is left behind")
	_, svcErr = s.svc.GetPolicy(ctx, reshare.ID)
	s.Require().NotNil(svcErr)
}

// A unit that issued a policy is reported as depended on, so it cannot be deleted while the policy
// stands. A unit that is only named by a policy is not: cleanup already handles a named unit that
// is gone.
func (s *ServiceTestSuite) TestAnIssuingUnitIsReportedAsDependedOn() {
	ctx := context.Background()
	_, reshare := s.seedLeafReshare()

	deps, err := s.svc.GetResourceDependencies(ctx, resourcedependency.ResourceTypeOU, nestedOwnerOU)

	s.Require().NoError(err)
	s.Require().Len(deps, 1)
	s.Equal(resourcedependency.ResourceDependency{
		ResourceType:     resourcedependency.ResourceTypeSharingPolicy,
		ID:               reshare.ID,
		DisplayName:      string(testType) + " " + testResource,
		BehaviorOnDelete: resourcedependency.BehaviorRestrict,
	}, deps[0])

	named, err := s.svc.GetResourceDependencies(ctx, resourcedependency.ResourceTypeOU, childOU)
	s.Require().NoError(err)
	s.Empty(named, "being named by a policy does not block a delete")

	other, err := s.svc.GetResourceDependencies(ctx, resourcedependency.ResourceTypeUser, nestedOwnerOU)
	s.Require().NoError(err)
	s.Empty(other, "only organization units are asked about")
}

// A failed read is reported rather than read as a unit nobody depends on, so the delete fails
// closed.
func (s *ServiceTestSuite) TestAFailedIssuedByReadIsReported() {
	s.store.failNext = errors.New("query error")

	_, err := s.svc.GetResourceDependencies(context.Background(), resourcedependency.ResourceTypeOU, rootOU)

	s.Error(err)
}

// peekingDeclaration reads visibility through the service while it is being told a unit lost the
// resource, the way a resource type's own cleanup might. That read runs inside the transaction, so
// it sees, and caches, a state a rollback can still undo.
type peekingDeclaration struct {
	*testDeclaration
	svc  SharingServiceInterface
	fail error
}

// OnVisibilityLost reads the unit's visibility, then reports the configured failure.
func (d *peekingDeclaration) OnVisibilityLost(ctx context.Context, resourceID, ouID string) error {
	_, _ = d.svc.IsVisible(ctx, testType, resourceID, ouID)
	return d.fail
}

// cachingServiceWithPeekingHook builds a rolling-back service with a visibility cache, where the
// resource type's hook reads visibility mid-transaction, and shares the resource with childOU.
func (s *ServiceTestSuite) cachingServiceWithPeekingHook(hookFailure error) SharingServiceInterface {
	visibilityMock, _ := newMockCache[bool](s.T())
	hierarchy, enumerator := testResolver(s.T())
	svc := newSharingService(s.storeMock, s.declStore, hierarchy, enumerator,
		rollbackTx(s.T(), s.store), visibilityMock, nil, false)
	svc.RegisterResourceType(&peekingDeclaration{testDeclaration: &testDeclaration{}, svc: svc, fail: hookFailure})
	_, svcErr := svc.CreatePolicy(context.Background(), testType, testResource, rootOU,
		PolicyRequest{ChildUnits: children(unit(childOU))})
	s.Require().Nil(svcErr)
	return svc
}

// A refused purge rolls its deletes back, so a visibility answer cached while they were in flight
// describes a state that never committed. The caches are cleared whichever way the purge ends.
func (s *ServiceTestSuite) TestARefusedPurgeLeavesNoStaleVisibility() {
	ctx := context.Background()
	svc := s.cachingServiceWithPeekingHook(errors.New("hook failed"))

	s.Require().NotNil(svc.DeletePoliciesForResource(ctx, testType, testResource))

	visible, svcErr := svc.IsVisible(ctx, testType, testResource, childOU)
	s.Require().Nil(svcErr)
	s.True(visible, "the rolled-back purge took nothing away")
}

// The same for a refused replay: its entry narrows the owner's policy away from childOU, the
// resource type's cleanup fails after reading childOU's visibility, and the document rolls back.
func (s *ServiceTestSuite) TestARefusedReplayLeavesNoStaleVisibility() {
	ctx := context.Background()
	svc := s.cachingServiceWithPeekingHook(errors.New("hook failed"))

	_, replayErr := svc.ReplacePoliciesForResource(ctx, testType, testResource, rootOU, []PolicyRequest{
		{InitiatingOUID: rootOU, OtherTreeRoots: roots(root(otherOU))},
	})
	s.Require().NotNil(replayErr)

	visible, svcErr := svc.IsVisible(ctx, testType, testResource, childOU)
	s.Require().Nil(svcErr)
	s.True(visible, "the rolled-back replay took nothing away")
}

// Without an authoritative replay, a change the edit rules refuse stays refused and says how to make it.
func (s *ServiceTestSuite) TestReplayRefusingASectionChangeSaysHowToMakeIt() {
	ctx := context.Background()
	s.withRollback()
	_, svcErr := s.importCreate(ctx, testResource, rootOU, PolicyRequest{ChildUnits: children(unit(childOU))})
	s.Require().Nil(svcErr)

	_, replayErr := s.svc.ReplacePoliciesForResource(ctx, testType, testResource, rootOU,
		[]PolicyRequest{{InitiatingOUID: rootOU, ChildUnits: allChildren()}})

	s.Require().NotNil(replayErr)
	s.Equal(ErrorScopeFamilyChange.Code, replayErr.Err.Code)
	s.Contains(replayErr.Err.ErrorDescription.DefaultValue,
		"delete the policy through the sharing policies API, then import again")
}

// A replay never removes a policy for being left out of the document, with forced edits or without: removals are
// named, through RemovePolicies.
func (s *ServiceTestSuite) TestReplayKeepsWhatTheDocumentDoesNotName() {
	ctx := WithForcedEdits(context.Background())
	s.withRollback()
	_, svcErr := s.importCreate(ctx, testResource, rootOU, PolicyRequest{ChildUnits: children(unit(childOU))})
	s.Require().Nil(svcErr)

	replay, replayErr := s.svc.ReplacePoliciesForResource(ctx, testType, testResource, rootOU, nil)

	s.Require().Nil(replayErr)
	s.Empty(replay.Removed)
	all, _ := s.svc.ListPolicies(ctx, testType, testResource)
	s.Len(all, 1)
}

// A change the edit rules of the API refuse, here a different reach, is applied by a replay as a
// rewrite of the policy the owner issued, since the document is the source of truth for it.
func (s *ServiceTestSuite) TestReplayAppliesASectionChangeTheEditRulesRefuse() {
	ctx := WithForcedEdits(context.Background())
	s.withRollback()
	first, svcErr := s.importCreate(ctx, testResource, rootOU, PolicyRequest{ChildUnits: children(unit(childOU))})
	s.Require().Nil(svcErr)

	_, replayErr := s.svc.ReplacePoliciesForResource(ctx, testType, testResource, rootOU,
		[]PolicyRequest{{InitiatingOUID: rootOU, ChildUnits: allChildren()}})

	s.Require().Nil(replayErr)
	all, _ := s.svc.ListPolicies(ctx, testType, testResource)
	s.Require().Len(all, 1)
	s.Equal(first.ID, all[0].ID)
	s.Equal(ChildUnitsAll, all[0].ChildUnits.Mode)
}

// Naming the owner removes the policy it issued, and an unknown or absent one is left.
func (s *ServiceTestSuite) TestRemovePoliciesRemovesTheNamedPolicy() {
	ctx := context.Background()
	s.withRollback()
	_, svcErr := s.importCreate(ctx, testResource, rootOU, PolicyRequest{ChildUnits: children(unit(childOU))})
	s.Require().Nil(svcErr)

	replay, replayErr := s.svc.RemovePolicies(ctx, testType, testResource, []string{rootOU, otherOU}, nil)

	s.Require().Nil(replayErr)
	s.Require().Len(replay.Removed, 1)
	s.False(replay.Removed[0].Reshare)
	all, _ := s.svc.ListPolicies(ctx, testType, testResource)
	s.Empty(all)
}

// A policy a removal leaves alone stays: only the named unit's policy goes.
func (s *ServiceTestSuite) TestRemovePoliciesLeavesWhatItIsNotToldToRemove() {
	ctx := context.Background()
	s.withRollback()
	_, svcErr := s.importCreate(ctx, testResource, rootOU, PolicyRequest{ChildUnits: children(unit(childOU))})
	s.Require().Nil(svcErr)

	replay, replayErr := s.svc.RemovePolicies(ctx, testType, testResource, []string{otherOU}, nil)

	s.Require().Nil(replayErr)
	s.Empty(replay.Removed)
	all, _ := s.svc.ListPolicies(ctx, testType, testResource)
	s.Len(all, 1)
}

// A removal comes from comparing how two versions write each unit, so the owner written as an explicit id in one and
// left blank in the other reads as dropped. The owner is resolved on both lists, and a unit the document still names is
// kept whichever way it is written.
func (s *ServiceTestSuite) TestRemovePoliciesKeepsAUnitTheDocumentStillNamesWhateverTheSpelling() {
	cases := map[string]struct{ removal, stillNamed string }{
		"blank removed, the owner named by id":   {removal: "", stillNamed: rootOU},
		"owner id removed, the owner left blank": {removal: rootOU, stillNamed: ""},
		"blank removed, blank still named":       {removal: "", stillNamed: ""},
	}
	for name, c := range cases {
		s.Run(name, func() {
			ctx := context.Background()
			s.SetupTest()
			s.withRollback()
			s.decl.owner = rootOU
			_, svcErr := s.importCreate(ctx, testResource, rootOU,
				PolicyRequest{ChildUnits: children(unit(childOU))})
			s.Require().Nil(svcErr)

			replay, replayErr := s.svc.RemovePolicies(ctx, testType, testResource,
				[]string{c.removal}, []string{c.stillNamed})

			s.Require().Nil(replayErr)
			s.Empty(replay.Removed, "the policy the document still carries was removed")
			all, _ := s.svc.ListPolicies(ctx, testType, testResource)
			s.Len(all, 1)
		})
	}
}

// A unit the document does not name any more is still removed when another unit is named.
func (s *ServiceTestSuite) TestRemovePoliciesStillRemovesAUnitTheDocumentDoesNotName() {
	ctx := context.Background()
	s.withRollback()
	s.decl.owner = rootOU
	_, svcErr := s.importCreate(ctx, testResource, rootOU, PolicyRequest{ChildUnits: children(unit(childOU))})
	s.Require().Nil(svcErr)

	replay, replayErr := s.svc.RemovePolicies(ctx, testType, testResource, []string{""}, []string{childOU})

	s.Require().Nil(replayErr)
	s.Len(replay.Removed, 1)
}

// A reshare goes with the policy that made its issuer see the resource, and is reported as removed.
func (s *ServiceTestSuite) TestRemovePoliciesRemovesTheResharesOfARemovedPolicy() {
	ctx := context.Background()
	s.withRollback()
	_, svcErr := s.importCreate(ctx, testResource, rootOU, PolicyRequest{ChildUnits: children(unit(childOU))})
	s.Require().Nil(svcErr)
	_, svcErr = s.importCreate(ctx, testResource, rootOU,
		PolicyRequest{InitiatingOUID: childOU, ChildUnits: entry(grandOU)})
	s.Require().Nil(svcErr)

	replay, replayErr := s.svc.RemovePolicies(ctx, testType, testResource, []string{rootOU}, nil)

	s.Require().Nil(replayErr)
	s.Len(replay.Removed, 2)
	s.Equal(1, countReshares(replay.Removed))
	all, _ := s.svc.ListPolicies(ctx, testType, testResource)
	s.Empty(all)
}

// What a replay took away through a rewrite is recorded to the report a caller put on the context, so a caller that
// replays through another service can still say what the change cost.
func (s *ServiceTestSuite) TestReplayRecordsWhatItRemovedToTheReport() {
	ctx, report := WithReplayReport(WithForcedEdits(context.Background()))
	s.withRollback()
	_, svcErr := s.importCreate(ctx, testResource, rootOU, PolicyRequest{ChildUnits: children(unit(childOU))})
	s.Require().Nil(svcErr)
	_, svcErr = s.importCreate(ctx, testResource, rootOU,
		PolicyRequest{InitiatingOUID: childOU, ChildUnits: entry(grandOU)})
	s.Require().Nil(svcErr)

	replay, replayErr := s.svc.ReplacePoliciesForResource(ctx, testType, testResource, rootOU,
		[]PolicyRequest{{InitiatingOUID: rootOU, ChildUnits: allChildren(childOU)}})

	s.Require().Nil(replayErr)
	s.Equal(replay.Removed, report.Removed())
	s.Equal(1, countReshares(report.Removed()))
}

// A removal reports what it took away through the replay it returns and not through the report, so a caller that reads
// both is never told of one policy twice.
func (s *ServiceTestSuite) TestRemovePoliciesDoesNotRecordToTheReport() {
	ctx, report := WithReplayReport(context.Background())
	s.withRollback()
	_, svcErr := s.importCreate(ctx, testResource, rootOU, PolicyRequest{ChildUnits: children(unit(childOU))})
	s.Require().Nil(svcErr)

	replay, replayErr := s.svc.RemovePolicies(ctx, testType, testResource, []string{rootOU}, nil)

	s.Require().Nil(replayErr)
	s.Len(replay.Removed, 1)
	s.Empty(report.Removed())
}

func countReshares(removed []RemovedPolicy) int {
	n := 0
	for _, r := range removed {
		if r.Reshare {
			n++
		}
	}
	return n
}

// A reshare the new policy still covers is kept when the policy changes.
func (s *ServiceTestSuite) TestReplayKeepsTheResharesTheNewPolicyStillCovers() {
	ctx := WithForcedEdits(context.Background())
	s.withRollback()
	_, svcErr := s.importCreate(ctx, testResource, rootOU, PolicyRequest{ChildUnits: children(unit(childOU))})
	s.Require().Nil(svcErr)
	_, svcErr = s.importCreate(ctx, testResource, rootOU,
		PolicyRequest{InitiatingOUID: childOU, ChildUnits: entry(grandOU)})
	s.Require().Nil(svcErr)

	replay, replayErr := s.svc.ReplacePoliciesForResource(ctx, testType, testResource, rootOU,
		[]PolicyRequest{{InitiatingOUID: rootOU, ChildUnits: allChildren()}})

	s.Require().Nil(replayErr)
	s.Empty(replay.Removed)
	all, _ := s.svc.ListPolicies(ctx, testType, testResource)
	s.Len(all, 2)
}

// A reshare whose issuer the new policy no longer reaches is removed and reported.
func (s *ServiceTestSuite) TestReplayRemovesTheResharesTheNewPolicyNoLongerCovers() {
	ctx := WithForcedEdits(context.Background())
	s.withRollback()
	_, svcErr := s.importCreate(ctx, testResource, rootOU, PolicyRequest{ChildUnits: children(unit(childOU))})
	s.Require().Nil(svcErr)
	_, svcErr = s.importCreate(ctx, testResource, rootOU,
		PolicyRequest{InitiatingOUID: childOU, ChildUnits: entry(grandOU)})
	s.Require().Nil(svcErr)

	replay, replayErr := s.svc.ReplacePoliciesForResource(ctx, testType, testResource, rootOU,
		[]PolicyRequest{{InitiatingOUID: rootOU, ChildUnits: allChildren(childOU)}})

	s.Require().Nil(replayErr)
	s.Require().Len(replay.Removed, 1)
	s.True(replay.Removed[0].Reshare)
	s.Equal(childOU, replay.Removed[0].InitiatingOUID)
}

// requireReachMatchesVisibility checks ListResourceSharedOUIDs against the chain walk: every unit it lists
// is visible, every unit it leaves out is not, and the owner alone is visible without being listed.
func (s *ServiceTestSuite) requireReachMatchesVisibility(owner string, want ...string) {
	ctx := context.Background()
	got, svcErr := s.svc.ListResourceSharedOUIDs(ctx, testType, testResource)
	s.Require().Nil(svcErr)
	s.ElementsMatch(want, got)

	for _, ouID := range []string{rootOU, childOU, grandOU, greatOU, otherOU, ownerOU, nestedOwnerOU} {
		visible, svcErr := s.svc.IsVisible(ctx, testType, testResource, ouID)
		s.Require().Nil(svcErr)
		s.Equal(visible, ouID == owner || slices.Contains(got, ouID), "visibility of %s", ouID)
	}
}

func (s *ServiceTestSuite) TestListResourceSharedOUIDsWithoutPolicies() {
	s.requireReachMatchesVisibility(ownerOU)
}

func (s *ServiceTestSuite) TestListResourceSharedOUIDsForANamedUnit() {
	s.decl.owner = rootOU
	_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, rootOU, PolicyRequest{
		ChildUnits: &ChildUnitsRequest{Mode: ChildUnitsSelected, Units: []ChildUnitRequest{
			{OUID: childOU, Reach: ReachUnit},
		}},
	})
	s.Require().Nil(svcErr)
	s.requireReachMatchesVisibility(rootOU, childOU)
}

func (s *ServiceTestSuite) TestListResourceSharedOUIDsForANamedSubtree() {
	s.decl.owner = rootOU
	_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, rootOU, PolicyRequest{
		ChildUnits: &ChildUnitsRequest{Mode: ChildUnitsSelected, Units: []ChildUnitRequest{
			{OUID: childOU, Reach: ReachSubtree},
		}},
	})
	s.Require().Nil(svcErr)
	s.requireReachMatchesVisibility(rootOU, childOU, grandOU, greatOU)
}

func (s *ServiceTestSuite) TestListResourceSharedOUIDsFollowsAReshare() {
	s.decl.owner = rootOU
	ctx := context.Background()
	_, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, rootOU, PolicyRequest{
		ChildUnits: &ChildUnitsRequest{Mode: ChildUnitsSelected, Units: []ChildUnitRequest{
			{OUID: childOU, Reach: ReachUnit},
		}},
	})
	s.Require().Nil(svcErr)
	_, svcErr = s.svc.CreatePolicy(ctx, testType, testResource, rootOU, PolicyRequest{
		InitiatingOUID: childOU,
		ChildUnits: &ChildUnitsRequest{Mode: ChildUnitsSelected, Units: []ChildUnitRequest{
			{OUID: grandOU, Reach: ReachUnit},
		}},
	})
	s.Require().Nil(svcErr)
	s.requireReachMatchesVisibility(rootOU, childOU, grandOU)
}

func (s *ServiceTestSuite) TestListResourceSharedOUIDsLeavesOutAnExcludedSubtree() {
	s.decl.owner = rootOU
	_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, rootOU, PolicyRequest{
		ChildUnits: allChildrenWith(nil, childOU),
	})
	s.Require().Nil(svcErr)
	s.requireReachMatchesVisibility(rootOU, nestedOwnerOU)
}

func (s *ServiceTestSuite) TestListResourceSharedOUIDsForANamedRoot() {
	_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU, PolicyRequest{
		OtherTreeRoots: roots(root(otherOU)),
	})
	s.Require().Nil(svcErr)
	s.requireReachMatchesVisibility(ownerOU, otherOU)
}

func (s *ServiceTestSuite) TestListResourceSharedOUIDsForEveryUnitLessAnExclusion() {
	s.declaredBlanket(PolicyRequest{AllUnits: &AllUnitsRequest{ExcludedOUIDs: []string{childOU}}})
	s.requireReachMatchesVisibility(ownerOU, rootOU, otherOU, nestedOwnerOU)
}

func (s *ServiceTestSuite) TestListResourceSharedOUIDsForEveryRoot() {
	s.declaredBlanket(PolicyRequest{OtherTreeRoots: &OtherTreeRootsRequest{Mode: OtherTreeRootsAll}})
	s.requireReachMatchesVisibility(ownerOU, rootOU, otherOU)
}

func (s *ServiceTestSuite) TestListResourceSharedOUIDsAsksOnlyForRootsForAnEveryRootShare() {
	s.declaredBlanket(PolicyRequest{OtherTreeRoots: &OtherTreeRootsRequest{Mode: OtherTreeRootsAll}})
	// Only RootOUIDs is answered, so walking the trees beneath the roots fails the test.
	enumerator := oumock.NewHierarchyEnumeratorInterfaceMock(s.T())
	enumerator.EXPECT().RootOUIDs(mock.Anything).RunAndReturn(fixtureTree().RootOUIDs).Once()
	s.svc.(*sharingService).ouEnumerator = enumerator

	got, svcErr := s.svc.ListResourceSharedOUIDs(context.Background(), testType, testResource)

	s.Require().Nil(svcErr)
	s.ElementsMatch([]string{rootOU, otherOU}, got)
}

func (s *ServiceTestSuite) TestListResourceSharedOUIDsDropsANamedUnitMovedOutOfReach() {
	s.decl.owner = rootOU
	_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, rootOU, PolicyRequest{
		ChildUnits: children(unit(nestedOwnerOU)),
	})
	s.Require().Nil(svcErr)
	s.moveOU(nestedOwnerOU, otherOU)
	s.requireReachMatchesVisibility(rootOU)
}

func (s *ServiceTestSuite) TestListResourceSharedOUIDsKeepsANamedUnitMovedUnderAReachedOne() {
	s.decl.owner = rootOU
	_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, rootOU, PolicyRequest{
		ChildUnits: &ChildUnitsRequest{Mode: ChildUnitsSelected, Units: []ChildUnitRequest{
			{OUID: childOU, Reach: ReachSubtree},
			{OUID: nestedOwnerOU, Reach: ReachUnit},
		}},
	})
	s.Require().Nil(svcErr)
	s.moveOU(nestedOwnerOU, grandOU)
	s.requireReachMatchesVisibility(rootOU, childOU, grandOU, greatOU, nestedOwnerOU)
}

func (s *ServiceTestSuite) TestListResourceSharedOUIDsDropsANamedRootThatIsNoLongerARoot() {
	_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU, PolicyRequest{
		OtherTreeRoots: roots(root(otherOU)),
	})
	s.Require().Nil(svcErr)
	s.moveOU(otherOU, rootOU)
	s.requireReachMatchesVisibility(ownerOU)
}

func (s *ServiceTestSuite) TestListResourceSharedOUIDsDoesNotWalkBeneathANamedRoot() {
	_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU, PolicyRequest{
		OtherTreeRoots: roots(root(otherOU)),
	})
	s.Require().Nil(svcErr)
	// The enumerator expects no call, so a walk beneath the root fails here, as it does against a
	// root with more children than the composite store lists.
	s.svc.(*sharingService).ouEnumerator = oumock.NewHierarchyEnumeratorInterfaceMock(s.T())

	got, svcErr := s.svc.ListResourceSharedOUIDs(context.Background(), testType, testResource)

	s.Require().Nil(svcErr)
	s.Equal([]string{otherOU}, got)
}

func (s *ServiceTestSuite) TestListResourceSharedOUIDsFailsWithoutAnEnumerator() {
	s.svc.(*sharingService).ouEnumerator = nil

	_, svcErr := s.svc.ListResourceSharedOUIDs(context.Background(), testType, testResource)

	s.Require().NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (s *ServiceTestSuite) TestListResourceSharedOUIDsSkipsADeletedUnit() {
	s.decl.owner = rootOU
	_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, rootOU, PolicyRequest{
		ChildUnits: children(unit(childOU), unit(nestedOwnerOU)),
	})
	s.Require().Nil(svcErr)
	s.forgetOU(childOU)

	got, svcErr := s.svc.ListResourceSharedOUIDs(context.Background(), testType, testResource)

	s.Require().Nil(svcErr)
	s.Equal([]string{nestedOwnerOU}, got)
}

// The chain walk counts the owner as covered, so a policy relevant to the owner's own chain must not
// bring back a resource it owns: the reverse lookup answers what is shared into a unit.
func (s *ServiceTestSuite) TestTheReverseLookupLeavesOutWhatTheUnitOwns() {
	ctx := context.Background()
	s.decl.owner = rootOU
	_, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, rootOU, PolicyRequest{ChildUnits: allChildren()})
	s.Require().Nil(svcErr)

	owned, svcErr := s.svc.ListVisibleResourceIDs(ctx, testType, rootOU)
	s.Require().Nil(svcErr)
	s.Empty(owned)

	shared, svcErr := s.svc.ListVisibleResourceIDs(ctx, testType, childOU)
	s.Require().Nil(svcErr)
	s.Equal([]string{testResource}, shared)
}

// Callers page over the reverse lookup, so it comes back in one order however the policies were
// fetched.
func (s *ServiceTestSuite) TestTheReverseLookupIsSortedByResource() {
	ctx := context.Background()
	for _, resourceID := range []string{"resource-c", "resource-a", "resource-b"} {
		_, svcErr := s.svc.CreatePolicy(ctx, testType, resourceID, ownerOU,
			PolicyRequest{AllUnits: &AllUnitsRequest{}})
		s.Require().Nil(svcErr)
	}

	ids, svcErr := s.svc.ListVisibleResourceIDs(ctx, testType, childOU)

	s.Require().Nil(svcErr)
	s.Equal([]string{"resource-a", "resource-b", "resource-c"}, ids)
}

// A single field key resolves without being one the type enumerates, and reports where its rule came from.
func (s *ServiceTestSuite) TestResolveFieldRule() {
	s.share(map[string]OverlayRule{"assignments.user": {Editable: false}})

	got, svcErr := s.svc.ResolveFieldRule(context.Background(), testType, testResource, rootOU, "assignments.user")

	s.Require().Nil(svcErr)
	s.True(got.Visible)
	s.False(got.Owned)
	s.Equal(SourcePolicy, got.Source)
	s.False(got.Rule.Editable)

	fallback, svcErr := s.svc.ResolveFieldRule(context.Background(), testType, testResource, rootOU, "permissions")
	s.Require().Nil(svcErr)
	s.Equal(SourceDefault, fallback.Source, "a field no policy named takes the declared default")
}

// Several keys resolve together and each answer is the one ResolveFieldRule gives for it.
func (s *ServiceTestSuite) TestResolveFieldRulesAnswersEveryKeyLikeResolveFieldRule() {
	s.share(map[string]OverlayRule{"assignments.user": {Editable: false}})
	ctx := context.Background()
	keys := []string{"assignments.user", "permissions"}

	got, svcErr := s.svc.ResolveFieldRules(ctx, testType, testResource, rootOU, keys)

	s.Require().Nil(svcErr)
	s.Require().Len(got, 2)
	for _, key := range keys {
		single, svcErr := s.svc.ResolveFieldRule(ctx, testType, testResource, rootOU, key)
		s.Require().Nil(svcErr)
		s.Equal(single, got[key], key)
	}
	s.Equal(SourcePolicy, got["assignments.user"].Source)
	s.Equal(SourceDefault, got["permissions"].Source)
}

// What an organization unit stands in with respect to the resource is worked out once for all the keys.
func (s *ServiceTestSuite) TestResolveFieldRulesWorksOutTheStandingOnce() {
	storeMock := newSharingPolicyStoreInterfaceMock(s.T())
	storeMock.EXPECT().ListPoliciesRelevantToChain(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil, nil).Once()
	hierarchy, enumerator := testResolver(s.T())
	svc := newSharingService(storeMock, nil, hierarchy, enumerator, inlineTx(s.T()), nil, nil, false)
	svc.RegisterResourceType(&testDeclaration{})

	got, svcErr := svc.ResolveFieldRules(context.Background(), testType, testResource, ownerOU,
		[]string{"assignments", "assignments.user", "permissions"})

	s.Require().Nil(svcErr)
	s.Len(got, 3)
}

func (s *ServiceTestSuite) TestResolveFieldRulesForNoKeysOrAnUnknownOne() {
	s.share(nil)

	none, svcErr := s.svc.ResolveFieldRules(context.Background(), testType, testResource, rootOU, nil)
	s.Require().Nil(svcErr)
	s.Empty(none)

	_, svcErr = s.svc.ResolveFieldRules(context.Background(), testType, testResource, rootOU,
		[]string{"assignments", "nope"})
	s.Require().NotNil(svcErr)
	s.Equal(ErrorUnknownFieldKey.Code, svcErr.Code)

	hidden, svcErr := s.svc.ResolveFieldRules(context.Background(), testType, testResource, otherOU,
		[]string{"assignments"})
	s.Require().Nil(svcErr)
	s.False(hidden["assignments"].Visible)
}

// An organization unit that cannot see the resource holds no rule, and a key the type does not declare is refused.
func (s *ServiceTestSuite) TestResolveFieldRuleVisibilityAndUnknownKey() {
	s.share(nil)

	hidden, svcErr := s.svc.ResolveFieldRule(context.Background(), testType, testResource, otherOU, "assignments")
	s.Require().Nil(svcErr)
	s.False(hidden.Visible)
	s.Empty(hidden.Source)

	_, svcErr = s.svc.ResolveFieldRule(context.Background(), testType, testResource, rootOU, "nope")
	s.Require().NotNil(svcErr)
	s.Equal(ErrorUnknownFieldKey.Code, svcErr.Code)
}

// writeHookDeclaration is testDeclaration with PolicyWriteHooks, recording every call and asserting each runs in the
// transaction of the change it reports. answer, when set, decides what each call returns.
type writeHookDeclaration struct {
	*testDeclaration
	assert  *assert.Assertions
	written []Policy
	removed []Policy
	answer  func(p Policy, removal bool) *tidcommon.ServiceError
}

// OnPolicyWritten records the policy written.
func (d *writeHookDeclaration) OnPolicyWritten(ctx context.Context, p Policy) ([]Revocation,
	*tidcommon.ServiceError) {
	d.assert.NotNil(ctx.Value(txMarker{}), "the hook for %s is handed the transaction's context", p.ID)
	d.written = append(d.written, p)
	if d.answer == nil {
		return nil, nil
	}
	return nil, d.answer(p, false)
}

// OnPolicyRemoved records the policy removed.
func (d *writeHookDeclaration) OnPolicyRemoved(ctx context.Context, p Policy) ([]Revocation,
	*tidcommon.ServiceError) {
	d.assert.NotNil(ctx.Value(txMarker{}), "the hook for %s is handed the transaction's context", p.ID)
	d.removed = append(d.removed, p)
	if d.answer == nil {
		return nil, nil
	}
	return nil, d.answer(p, true)
}

// withWriteHooks rebuilds the suite's service over the same stores with a rolling-back transactioner, registering the
// test type through a declaration that implements PolicyWriteHooks.
func (s *ServiceTestSuite) withWriteHooks() *writeHookDeclaration {
	hooks := &writeHookDeclaration{testDeclaration: s.decl, assert: s.Assert()}
	hierarchy, enumerator := testResolver(s.T())
	s.svc = newSharingService(s.storeMock, s.declStore, hierarchy, enumerator,
		rollbackTx(s.T(), s.store), nil, nil, false)
	s.svc.RegisterResourceType(hooks)
	s.svc.RegisterResourceType(&fieldlessDeclaration{})
	s.svc.RegisterResourceType(&editableOnlyDeclaration{})
	return hooks
}

// policyIDs lists the ids of the policies a hook was called with, in call order.
func policyIDs(policies []Policy) []string {
	out := make([]string, 0, len(policies))
	for _, p := range policies {
		out = append(out, p.ID)
	}
	return out
}

func (s *ServiceTestSuite) TestWriteHooksAreToldOfEachPolicyWritten() {
	ctx := context.Background()
	hooks := s.withWriteHooks()

	owner := s.share(map[string]OverlayRule{"assignments": {Editable: true, AllowedValues: members("a", "b")}})
	reshare, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, ownerOU,
		PolicyRequest{InitiatingOUID: rootOU, ChildUnits: entry(childOU)})
	s.Require().Nil(svcErr)
	s.Equal([]Policy{owner, reshare}, hooks.written, "each create is reported with the policy it stored")

	updated, svcErr := s.svc.UpdatePolicy(ctx, owner.ID, PolicyRequest{
		OtherTreeRoots: roots(rootWith(rootOU, map[string]OverlayRule{
			"assignments": {Editable: true, AllowedValues: members("a", "b", "c")},
		})),
		Version: owner.Version,
	})
	s.Require().Nil(svcErr)

	s.Equal([]string{owner.ID, reshare.ID, owner.ID}, policyIDs(hooks.written),
		"the reshare carries no rule, so the edit above it leaves it unwritten")
	stored, svcErr := s.svc.GetPolicy(ctx, owner.ID)
	s.Require().Nil(svcErr)
	s.Equal(stored, hooks.written[2], "an edit is reported with the contents and version it stored")
	s.Equal(updated, hooks.written[2])
	s.Empty(hooks.removed)
}

func (s *ServiceTestSuite) TestWriteHooksAreToldOfEachReshareAnEditRewrites() {
	ctx := context.Background()
	hooks := s.withWriteHooks()
	upper, mid, reshare := s.buildFrontierChain()
	hooks.written = nil

	narrowed := PolicyRequest{
		InitiatingOUID: rootOU,
		ChildUnits: entryWith(childOU, map[string]OverlayRule{
			"assignments": {Editable: true, AllowedValues: members("a")},
		}),
		Version: upper.Version,
	}
	updated, svcErr := s.svc.UpdatePolicy(ctx, upper.ID, narrowed)
	s.Require().Nil(svcErr)

	s.Equal([]string{upper.ID, mid.ID, reshare.ID}, policyIDs(hooks.written),
		"the edited policy, then each reshare re-narrowed beneath it, shallowest first")
	for _, written := range hooks.written {
		stored, svcErr := s.svc.GetPolicy(ctx, written.ID)
		s.Require().Nil(svcErr)
		s.Equal(stored, written, "each is reported as stored")
	}

	// The same edit again moves no ceiling, so nothing beneath it is written.
	hooks.written = nil
	narrowed.Version = updated.Version
	_, svcErr = s.svc.UpdatePolicy(ctx, upper.ID, narrowed)
	s.Require().Nil(svcErr)
	s.Equal([]string{upper.ID}, policyIDs(hooks.written))
	s.Empty(hooks.removed)
}

func (s *ServiceTestSuite) TestWriteHooksAreToldOfEachPolicyADeleteRemoves() {
	ctx := context.Background()
	hooks := s.withWriteHooks()
	upper, mid, reshare := s.buildFrontierChain()
	ids := []string{upper.ID, mid.ID, reshare.ID}
	before := make([]Policy, 0, len(ids))
	for _, id := range ids {
		p, svcErr := s.svc.GetPolicy(ctx, id)
		s.Require().Nil(svcErr)
		before = append(before, p)
	}
	hooks.written = nil

	s.Require().Nil(s.svc.DeletePolicy(ctx, upper.ID))

	s.Equal(before, hooks.removed,
		"the deleted policy, then each reshare whose issuer lost the resource, as each stood before")
	s.Empty(hooks.written)
}

func (s *ServiceTestSuite) TestWriteHooksAreToldOfAReshareAnEditTakesAway() {
	ctx := context.Background()
	hooks := s.withWriteHooks()
	owner := s.share(nil)
	reshare, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, ownerOU,
		PolicyRequest{InitiatingOUID: rootOU, ChildUnits: entry(childOU)})
	s.Require().Nil(svcErr)
	before, svcErr := s.svc.GetPolicy(ctx, reshare.ID)
	s.Require().Nil(svcErr)
	hooks.written = nil

	_, svcErr = s.svc.UpdatePolicy(ctx, owner.ID,
		PolicyRequest{OtherTreeRoots: roots(root(otherOU)), Version: owner.Version})
	s.Require().Nil(svcErr)

	s.Equal([]string{owner.ID}, policyIDs(hooks.written))
	s.Equal([]Policy{before}, hooks.removed, "rootOU lost the resource, and the policy it issued went with it")
}

func (s *ServiceTestSuite) TestWriteHooksAreToldOfADeclaredPolicy() {
	hooks := s.withWriteHooks()

	declared := s.declaredBlanket(PolicyRequest{AllUnits: allUnits()})

	s.Equal([]Policy{declared}, hooks.written)
}

// A hook refusing any one policy a change touches undoes the whole change, its own writes included, and the caller
// is answered with the refusal itself.
func (s *ServiceTestSuite) TestAWriteHookRefusalRollsTheChangeBack() {
	var owner, upper Policy
	narrowUpper := func(ctx context.Context) *tidcommon.ServiceError {
		_, svcErr := s.svc.UpdatePolicy(ctx, upper.ID, PolicyRequest{
			InitiatingOUID: rootOU,
			ChildUnits: entryWith(childOU, map[string]OverlayRule{
				"assignments": {Editable: true, AllowedValues: members("a")},
			}),
			Version: upper.Version,
		})
		return svcErr
	}
	moveOwnerAway := func(ctx context.Context) *tidcommon.ServiceError {
		_, svcErr := s.svc.UpdatePolicy(ctx, owner.ID,
			PolicyRequest{OtherTreeRoots: roots(root(otherOU)), Version: owner.Version})
		return svcErr
	}
	shareWithReshare := func() string {
		owner = s.share(nil)
		reshare, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU,
			PolicyRequest{InitiatingOUID: rootOU, ChildUnits: entry(childOU)})
		s.Require().Nil(svcErr)
		return reshare.ID
	}
	frontierChain := func() string {
		var reshare Policy
		upper, _, reshare = s.buildFrontierChain()
		return reshare.ID
	}

	tests := []struct {
		name    string
		removal bool
		// arrange writes what the change needs and returns the id of the policy the hook refuses; empty refuses any.
		arrange func() string
		change  func(ctx context.Context) *tidcommon.ServiceError
	}{
		{
			name:    "create",
			arrange: func() string { return "" },
			change: func(ctx context.Context) *tidcommon.ServiceError {
				_, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, ownerOU,
					PolicyRequest{OtherTreeRoots: roots(root(rootOU))})
				return svcErr
			},
		},
		{
			name:    "update",
			arrange: func() string { owner = s.share(nil); return owner.ID },
			change:  moveOwnerAway,
		},
		{
			name:    "delete",
			removal: true,
			arrange: func() string { owner = s.share(nil); return owner.ID },
			change:  func(ctx context.Context) *tidcommon.ServiceError { return s.svc.DeletePolicy(ctx, owner.ID) },
		},
		{
			name:    "a reshare an edit rewrites",
			arrange: frontierChain,
			change:  narrowUpper,
		},
		{
			name:    "a reshare an edit takes away",
			removal: true,
			arrange: shareWithReshare,
			change:  moveOwnerAway,
		},
		{
			name:    "a reshare a delete takes with it",
			removal: true,
			arrange: frontierChain,
			change:  func(ctx context.Context) *tidcommon.ServiceError { return s.svc.DeletePolicy(ctx, upper.ID) },
		},
		{
			name:    "an import",
			arrange: func() string { return "" },
			change: func(ctx context.Context) *tidcommon.ServiceError {
				_, replayErr := s.svc.ReplacePoliciesForResource(ctx, testType, testResource, ownerOU,
					[]PolicyRequest{{OtherTreeRoots: roots(root(rootOU))}})
				if replayErr == nil {
					return nil
				}
				return replayErr.Err
			},
		},
		{
			name:    "a resource's purge",
			removal: true,
			arrange: shareWithReshare,
			change: func(ctx context.Context) *tidcommon.ServiceError {
				return s.svc.DeletePoliciesForResource(ctx, testType, testResource)
			},
		},
		{
			name:    "a declaration",
			arrange: func() string { return "" },
			change: func(ctx context.Context) *tidcommon.ServiceError {
				_, svcErr := s.svc.CreateDeclarativePolicy(ctx, testType, testResource, ownerOU,
					PolicyRequest{ID: declaredID, AllUnits: allUnits()})
				return svcErr
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.SetupTest()
			ctx := context.Background()
			hooks := s.withWriteHooks()
			target := tt.arrange()
			before := s.store.clone()
			refusal := &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "TST-1001"}
			hooks.answer = func(p Policy, removal bool) *tidcommon.ServiceError {
				// The hook writes before it refuses, the way a resource type acting on the change would.
				s.Require().NoError(s.store.SetOverlayValue(ctx, testType, "hook-state", otherOU, "assignments",
					[]string{p.ID}))
				if removal != tt.removal || (target != "" && p.ID != target) {
					return nil
				}
				return refusal
			}

			svcErr := tt.change(ctx)

			s.Same(refusal, svcErr, "the caller is answered with the hook's refusal as it was given")
			s.Equal(before, s.store.clone(), "nothing the change or the hook wrote is left behind")
			s.Empty(s.declStore.listForType(testType), "and nothing is declared")
		})
	}
}

// A purge skips a policy it no longer finds, because an earlier delete took it with a cascade. A hook's refusal is not
// that, even carrying the same code, so it still stops the purge rather than letting the rest commit.
func (s *ServiceTestSuite) TestAPurgeStopsOnAHookRefusalCarryingTheNotFoundCode() {
	ctx := context.Background()
	hooks := s.withWriteHooks()
	s.share(nil)
	reshare, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, ownerOU,
		PolicyRequest{InitiatingOUID: rootOU, ChildUnits: entry(childOU)})
	s.Require().Nil(svcErr)
	before := s.store.clone()
	refusal := &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: ErrorPolicyNotFound.Code}
	hooks.answer = func(p Policy, removal bool) *tidcommon.ServiceError {
		if removal && p.ID == reshare.ID {
			return refusal
		}
		return nil
	}

	svcErr = s.svc.DeletePoliciesForResource(ctx, testType, testResource)

	s.Same(refusal, svcErr)
	s.Equal(before, s.store.clone(), "the purge rolled back whole")
}

// withCleaner rebuilds the suite's service over the same stores with a rolling-back transactioner, registering the
// test type through a declaration that implements OverlayCleaner.
func (s *ServiceTestSuite) withCleaner() *cleanerDeclaration {
	cleaner := &cleanerDeclaration{}
	hierarchy, enumerator := testResolver(s.T())
	s.svc = newSharingService(s.storeMock, s.declStore, hierarchy, enumerator,
		rollbackTx(s.T(), s.store), nil, nil, false)
	s.svc.RegisterResourceType(cleaner)
	s.svc.RegisterResourceType(&fieldlessDeclaration{})
	s.svc.RegisterResourceType(&editableOnlyDeclaration{})
	return cleaner
}

// A resource type refusing to give up a unit's values, through an error wrapped with NewResourceTypeError, refuses
// the change that took the resource from the unit: everything rolls back, the cleaner's own writes included, and the
// caller is answered with the refusal itself.
func (s *ServiceTestSuite) TestACleanerRefusalRollsTheChangeBack() {
	var owner Policy
	tests := []struct {
		name   string
		change func(ctx context.Context) *tidcommon.ServiceError
	}{
		{
			name: "an edit narrowing the unit away",
			change: func(ctx context.Context) *tidcommon.ServiceError {
				_, svcErr := s.svc.UpdatePolicy(ctx, owner.ID,
					PolicyRequest{OtherTreeRoots: roots(root(otherOU)), Version: owner.Version})
				return svcErr
			},
		},
		{
			name:   "a delete",
			change: func(ctx context.Context) *tidcommon.ServiceError { return s.svc.DeletePolicy(ctx, owner.ID) },
		},
		{
			name: "an import narrowing the unit away",
			change: func(ctx context.Context) *tidcommon.ServiceError {
				_, replayErr := s.svc.ReplacePoliciesForResource(ctx, testType, testResource, ownerOU,
					[]PolicyRequest{{OtherTreeRoots: roots(root(otherOU))}})
				if replayErr == nil {
					return nil
				}
				return replayErr.Err
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.SetupTest()
			ctx := context.Background()
			cleaner := s.withCleaner()
			owner = s.share(nil)
			before := s.store.clone()
			refusal := &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "TST-1002"}
			cleaner.answer = func(ouID string) error {
				s.Require().NoError(s.store.SetOverlayValue(ctx, testType, "cleaner-state", otherOU, "assignments",
					[]string{ouID}))
				if ouID != rootOU {
					return nil
				}
				return NewResourceTypeError(refusal)
			}

			svcErr := tt.change(ctx)

			s.Same(refusal, svcErr, "the caller is answered with the cleaner's refusal as it was given")
			s.Contains(cleaner.cleaned, rootOU)
			s.Equal(before, s.store.clone(), "nothing the change or the cleaner wrote is left behind")
		})
	}
}

// A cleaner that fails rather than refuses, or returns an error it did not wrap, rolls the change back as an internal
// error.
func (s *ServiceTestSuite) TestACleanerFailureIsAnInternalError() {
	for name, failure := range map[string]error{
		"a wrapped server error": NewResourceTypeError(
			&tidcommon.ServiceError{Type: tidcommon.ServerErrorType, Code: "TST-5001"}),
		"a plain error": errors.New("store down"),
	} {
		s.Run(name, func() {
			s.SetupTest()
			cleaner := s.withCleaner()
			owner := s.share(nil)
			before := s.store.clone()
			cleaner.answer = func(string) error { return failure }

			svcErr := s.svc.DeletePolicy(context.Background(), owner.ID)

			s.Require().NotNil(svcErr)
			s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
			s.Equal(before, s.store.clone())
		})
	}
}

// A cleaner that does not refuse is called for the unit an edit narrows away, and the edit goes ahead.
func (s *ServiceTestSuite) TestACleanerThatDoesNotRefuseLetsTheNarrowingThrough() {
	cleaner := s.withCleaner()
	owner := s.share(nil)

	updated, svcErr := s.svc.UpdatePolicy(context.Background(), owner.ID,
		PolicyRequest{OtherTreeRoots: roots(root(otherOU)), Version: owner.Version})

	s.Require().Nil(svcErr)
	s.Contains(cleaner.cleaned, rootOU, "the unit the edit took the resource from is cleaned")
	s.NotContains(cleaner.cleaned, otherOU, "and the unit it now reaches is not")
	stored, svcErr := s.svc.GetPolicy(context.Background(), owner.ID)
	s.Require().Nil(svcErr)
	s.Equal(updated, stored)
}

// A hook that fails rather than refuses rolls the change back as an internal error.
func (s *ServiceTestSuite) TestAWriteHookFailureIsAnInternalError() {
	ctx := context.Background()
	hooks := s.withWriteHooks()
	owner := s.share(nil)
	before := s.store.clone()
	hooks.answer = func(Policy, bool) *tidcommon.ServiceError { return &tidcommon.InternalServerError }

	_, svcErr := s.svc.UpdatePolicy(ctx, owner.ID,
		PolicyRequest{OtherTreeRoots: roots(root(otherOU)), Version: owner.Version})
	s.Require().NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)

	svcErr = s.svc.DeletePolicy(ctx, owner.ID)
	s.Require().NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)

	_, svcErr = s.svc.CreateDeclarativePolicy(ctx, testType, "resource-2", ownerOU,
		PolicyRequest{ID: declaredID, AllUnits: allUnits()})
	s.Require().NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)

	s.Equal(before, s.store.clone())
	s.Empty(s.declStore.listForType(testType))
}

// A type without PolicyWriteHooks is written as before: another type's hooks hear nothing of its policies, and its
// declarations open no transaction.
func (s *ServiceTestSuite) TestATypeWithoutWriteHooksIsUnaffected() {
	ctx := context.Background()
	hooks := s.withWriteHooks()

	p, svcErr := s.svc.CreatePolicy(ctx, fieldlessType, testResource, ownerOU,
		PolicyRequest{OtherTreeRoots: roots(root(rootOU))})
	s.Require().Nil(svcErr)
	_, svcErr = s.svc.UpdatePolicy(ctx, p.ID,
		PolicyRequest{OtherTreeRoots: roots(root(otherOU)), Version: p.Version})
	s.Require().Nil(svcErr)
	s.Require().Nil(s.svc.DeletePolicy(ctx, p.ID))
	s.Empty(hooks.written)
	s.Empty(hooks.removed)

	// The transactioner expects no call, so a declaration opening a transaction fails the test.
	hierarchy, enumerator := testResolver(s.T())
	svc := newSharingService(s.storeMock, newFileBasedStore(), hierarchy, enumerator,
		transactionmock.NewTransactionerMock(s.T()), nil, nil, false)
	svc.RegisterResourceType(&testDeclaration{})
	_, svcErr = svc.CreateDeclarativePolicy(ctx, testType, testResource, ownerOU,
		PolicyRequest{ID: declaredID, AllUnits: allUnits()})
	s.Require().Nil(svcErr)
}

// shareableType is the resource type of shareableDeclaration.
const shareableType = ResourceType("shareable")

// shareableDeclaration is testDeclaration for a type that may be shared into a child unit.
type shareableDeclaration struct {
	testDeclaration
	refusal    *tidcommon.ServiceError
	ownerErr   *tidcommon.ServiceError
	noOwner    bool
	authorized []string
}

// OwningOUID answers with the configured lookup failure, no owner, or the owner testDeclaration names.
func (d *shareableDeclaration) OwningOUID(ctx context.Context, resourceID string) (string, *tidcommon.ServiceError) {
	if d.ownerErr != nil || d.noOwner {
		return "", d.ownerErr
	}
	return d.testDeclaration.OwningOUID(ctx, resourceID)
}

// ResourceType identifies the shareable type.
func (d *shareableDeclaration) ResourceType() ResourceType { return shareableType }

// AuthorizeShareInto records each check and answers with the configured refusal.
func (d *shareableDeclaration) AuthorizeShareInto(
	_ context.Context, resourceID, targetOUID string,
) *tidcommon.ServiceError {
	d.authorized = append(d.authorized, resourceID+"→"+targetOUID)
	return d.refusal
}

// shareable registers a shareable type whose resources the root owns.
func (s *ServiceTestSuite) shareable() *shareableDeclaration {
	decl := &shareableDeclaration{testDeclaration: testDeclaration{owner: rootOU}}
	s.svc.RegisterResourceType(decl)
	return decl
}

func (s *ServiceTestSuite) TestShareIntoChildOU_TypeThatCannotBeShared() {
	ctx := context.Background()
	for _, rt := range []ResourceType{testType, ResourceType("unregistered")} {
		svcErr := s.svc.ValidateShareIntoChildOU(ctx, rt, testResource, "", childOU)
		s.Require().NotNil(svcErr, string(rt))
		s.Equal(ErrorResourceTypeNotShareable.Code, svcErr.Code, string(rt))
		svcErr = s.svc.ShareIntoChildOU(ctx, rt, testResource, childOU)
		s.Require().NotNil(svcErr, string(rt))
		s.Equal(ErrorResourceTypeNotShareable.Code, svcErr.Code, string(rt))
	}
}

func (s *ServiceTestSuite) TestValidateShareIntoChildOU_AuthorizesAndWritesNothing() {
	decl := s.shareable()

	s.Require().Nil(s.svc.ValidateShareIntoChildOU(context.Background(), shareableType, testResource, "", childOU))

	s.Equal([]string{testResource + "→" + childOU}, decl.authorized)
	policies, svcErr := s.svc.ListPolicies(context.Background(), shareableType, testResource)
	s.Require().Nil(svcErr)
	s.Empty(policies)
}

func (s *ServiceTestSuite) TestValidateShareIntoChildOU_ANewResourceNamesItsOwner() {
	decl := s.shareable()
	decl.owner = ownerOU

	s.Require().Nil(s.svc.ValidateShareIntoChildOU(context.Background(), shareableType, "", rootOU, childOU))
	s.Equal([]string{"→" + childOU}, decl.authorized)
}

func (s *ServiceTestSuite) TestValidateShareIntoChildOU_AuthorizerRefusal() {
	decl := s.shareable()
	decl.refusal = &tidcommon.ErrorUnauthorized

	svcErr := s.svc.ValidateShareIntoChildOU(context.Background(), shareableType, testResource, "", childOU)

	s.Require().NotNil(svcErr)
	s.Equal(tidcommon.ErrorUnauthorized.Code, svcErr.Code)
}

func (s *ServiceTestSuite) TestShareIntoChildOU_OnlyIntoADirectChild() {
	s.shareable()
	ctx := context.Background()

	svcErr := s.svc.ValidateShareIntoChildOU(ctx, shareableType, testResource, "", grandOU)
	s.Require().NotNil(svcErr)
	s.Equal(ErrorTargetNotDirectChild.Code, svcErr.Code)
	svcErr = s.svc.ShareIntoChildOU(ctx, shareableType, testResource, grandOU)
	s.Require().NotNil(svcErr)
	s.Equal(ErrorTargetNotDirectChild.Code, svcErr.Code)

	policies, listErr := s.svc.ListPolicies(ctx, shareableType, testResource)
	s.Require().Nil(listErr)
	s.Empty(policies)
}

func (s *ServiceTestSuite) TestShareIntoChildOU_CreatesTheOwnersPolicyWithoutAuthorizing() {
	decl := s.shareable()
	ctx := context.Background()

	s.Require().Nil(s.svc.ShareIntoChildOU(ctx, shareableType, testResource, childOU))

	s.Empty(decl.authorized, "the write trusts the validation the caller ran earlier")
	policies, svcErr := s.svc.ListPolicies(ctx, shareableType, testResource)
	s.Require().Nil(svcErr)
	s.Require().Len(policies, 1)
	s.Equal(rootOU, policies[0].InitiatingOUID)
	s.Equal(&ChildUnits{Mode: ChildUnitsSelected, Units: []ChildUnit{{OUID: childOU, Reach: ReachUnit}}},
		policies[0].ChildUnits)
	visible, svcErr := s.svc.IsVisible(ctx, shareableType, testResource, childOU)
	s.Require().Nil(svcErr)
	s.True(visible)
}

func (s *ServiceTestSuite) TestShareIntoChildOU_AddsToTheOwnersPolicy() {
	s.shareable()
	ctx := context.Background()
	existing, svcErr := s.svc.CreatePolicy(ctx, shareableType, testResource, rootOU, PolicyRequest{
		ChildUnits: &ChildUnitsRequest{Mode: ChildUnitsSelected,
			Units: []ChildUnitRequest{{OUID: nestedOwnerOU, Reach: ReachUnit}}},
	})
	s.Require().Nil(svcErr)

	s.Require().Nil(s.svc.ShareIntoChildOU(ctx, shareableType, testResource, childOU))

	updated, svcErr := s.svc.GetPolicy(ctx, existing.ID)
	s.Require().Nil(svcErr)
	s.Equal(existing.Version+1, updated.Version)
	s.Equal([]ChildUnit{{OUID: nestedOwnerOU, Reach: ReachUnit}, {OUID: childOU, Reach: ReachUnit}},
		updated.ChildUnits.Units)
}

func (s *ServiceTestSuite) TestShareIntoChildOU_AlreadyVisibleWritesNothing() {
	s.shareable()
	ctx := context.Background()
	s.Require().Nil(s.svc.ShareIntoChildOU(ctx, shareableType, testResource, childOU))
	policies, _ := s.svc.ListPolicies(ctx, shareableType, testResource)
	s.Require().Len(policies, 1)

	s.Require().Nil(s.svc.ShareIntoChildOU(ctx, shareableType, testResource, childOU))

	again, svcErr := s.svc.GetPolicy(ctx, policies[0].ID)
	s.Require().Nil(svcErr)
	s.Equal(policies[0].Version, again.Version)
}

func (s *ServiceTestSuite) TestShareIntoChildOU_WithheldByTheOwnersBlanketPolicy() {
	s.shareable()
	ctx := context.Background()
	_, svcErr := s.svc.CreatePolicy(ctx, shareableType, testResource, rootOU, PolicyRequest{
		ChildUnits: &ChildUnitsRequest{Mode: ChildUnitsAll, ExcludedOUIDs: []string{childOU}},
	})
	s.Require().Nil(svcErr)

	svcErr = s.svc.ShareIntoChildOU(ctx, shareableType, testResource, childOU)

	s.Require().NotNil(svcErr)
	s.Equal(ErrorChildUnitWithheld.Code, svcErr.Code)
}

// concurrentEdits makes the next n reads of the policy find it edited by another writer since the share read it.
func (s *ServiceTestSuite) concurrentEdits(policyID string, n int) {
	edits := 0
	s.storeMock.EXPECT().GetPolicy(mock.Anything, policyID).RunAndReturn(
		func(ctx context.Context, id string) (Policy, error) {
			if edits < n {
				edits++
				p := s.store.policies[id]
				p.Version++
				s.store.policies[id] = p
			}
			return s.store.GetPolicy(ctx, id)
		})
	// The suite wires every store method as Maybe; the newest expectation goes first so it is the one matched.
	calls := s.storeMock.ExpectedCalls
	s.storeMock.ExpectedCalls = append([]*mock.Call{calls[len(calls)-1]}, calls[:len(calls)-1]...)
}

func (s *ServiceTestSuite) ownersPolicy() Policy {
	s.shareable()
	existing, svcErr := s.svc.CreatePolicy(context.Background(), shareableType, testResource, rootOU, PolicyRequest{
		ChildUnits: &ChildUnitsRequest{Mode: ChildUnitsSelected,
			Units: []ChildUnitRequest{{OUID: nestedOwnerOU, Reach: ReachUnit}}},
	})
	s.Require().Nil(svcErr)
	return existing
}

// An edit of the owner's policy that lands between the share's read and its write is worked out again, once.
func (s *ServiceTestSuite) TestShareIntoChildOU_RetriesOnceAfterAConcurrentEdit() {
	existing := s.ownersPolicy()
	s.concurrentEdits(existing.ID, 1)

	s.Require().Nil(s.svc.ShareIntoChildOU(context.Background(), shareableType, testResource, childOU))

	updated, svcErr := s.svc.GetPolicy(context.Background(), existing.ID)
	s.Require().Nil(svcErr)
	s.Equal([]ChildUnit{{OUID: nestedOwnerOU, Reach: ReachUnit}, {OUID: childOU, Reach: ReachUnit}},
		updated.ChildUnits.Units)
}

func (s *ServiceTestSuite) TestShareIntoChildOU_ASecondConcurrentEditIsReported() {
	existing := s.ownersPolicy()
	s.concurrentEdits(existing.ID, 2)

	svcErr := s.svc.ShareIntoChildOU(context.Background(), shareableType, testResource, childOU)

	s.Require().NotNil(svcErr)
	s.Equal(ErrorVersionMismatch.Code, svcErr.Code)
	visible, visErr := s.svc.IsVisible(context.Background(), shareableType, testResource, childOU)
	s.Require().Nil(visErr)
	s.False(visible)
}

// A failed or empty answer to who owns the resource stops the share before anything is checked or written.
func (s *ServiceTestSuite) TestShareIntoChildOU_OwnerLookupFailures() {
	cases := map[string]struct {
		ownerErr *tidcommon.ServiceError
		noOwner  bool
		want     string
	}{
		"lookup fails":  {ownerErr: &tidcommon.InternalServerError, want: tidcommon.InternalServerError.Code},
		"owner unknown": {noOwner: true, want: ErrorInvalidRequestFormat.Code},
	}
	for name, tc := range cases {
		s.Run(name, func() {
			s.SetupTest()
			decl := s.shareable()
			decl.ownerErr, decl.noOwner = tc.ownerErr, tc.noOwner
			ctx := context.Background()

			svcErr := s.svc.ValidateShareIntoChildOU(ctx, shareableType, testResource, "", childOU)
			s.Require().NotNil(svcErr)
			s.Equal(tc.want, svcErr.Code)
			svcErr = s.svc.ShareIntoChildOU(ctx, shareableType, testResource, childOU)
			s.Require().NotNil(svcErr)
			s.Equal(tc.want, svcErr.Code)

			s.Empty(decl.authorized)
			policies, listErr := s.svc.ListPolicies(ctx, shareableType, testResource)
			s.Require().Nil(listErr)
			s.Empty(policies)
		})
	}
}

// holderType is a resource type whose per-organization-unit values name a resource of another type.
const holderType = ResourceType("holder")

// referenceHolderDeclaration is a resource type that implements ReferenceHolder: each organization unit holds one
// value for the field "refs" of holder-1 that may name a resource of the test type.
type referenceHolderDeclaration struct {
	asked []string
	fail  error
	// resourceType overrides holderType, so a test can register more than one holder.
	resourceType ResourceType
}

func (d *referenceHolderDeclaration) ResourceType() ResourceType {
	if d.resourceType != "" {
		return d.resourceType
	}
	return holderType
}

func (d *referenceHolderDeclaration) Fields() []FieldDeclaration { return nil }

func (d *referenceHolderDeclaration) OwningOUID(_ context.Context, _ string) (string, *tidcommon.ServiceError) {
	return ownerOU, nil
}

// OverlayValuesNaming reports the values the unit holds that name the lost resource.
func (d *referenceHolderDeclaration) OverlayValuesNaming(
	_ context.Context, rt ResourceType, resourceID string, held []OverlayValueEntry,
) ([]OverlayValueRef, error) {
	d.asked = append(d.asked, resourceID)
	if d.fail != nil {
		return nil, d.fail
	}
	if rt != testType {
		return nil, nil
	}
	var refs []OverlayValueRef
	for _, entry := range held {
		if slices.Contains(entry.Value, resourceID) {
			refs = append(refs, OverlayValueRef{
				ResourceType: d.ResourceType(), ResourceID: entry.ResourceID, FieldKey: entry.FieldKey})
		}
	}
	return refs, nil
}

// holdValue records a value a unit holds for holder-1 that names the resource.
func (s *ServiceTestSuite) holdValue(ouID string, value []string) {
	s.Require().Nil(s.svc.(*sharingService).store.SetOverlayValue(
		context.Background(), holderType, "holder-1", ouID, "refs", value))
}

// A unit that loses a resource outright cannot keep using it, so the values it holds in other resources that name it
// are deleted. A unit that still sees the resource keeps its own.
func (s *ServiceTestSuite) TestVisibilityLossDropsValuesNamingTheLostResource() {
	holder := &referenceHolderDeclaration{}
	s.svc.RegisterResourceType(holder)
	first := s.share(map[string]OverlayRule{"assignments": {Editable: true}})
	_, svcErr := s.svc.CreatePolicy(context.Background(), testType, testResource, ownerOU, PolicyRequest{
		InitiatingOUID: rootOU,
		ChildUnits:     children(unit(childOU)),
	})
	s.Require().Nil(svcErr)
	s.holdValue(childOU, []string{testResource})
	s.holdValue(otherOU, []string{testResource})

	s.Require().Nil(s.svc.DeletePolicy(context.Background(), first.ID))

	s.Empty(s.store.values[string(holderType)+"holder-1"+childOU],
		"a unit that lost the resource no longer holds a value naming it")
	s.Equal([]string{testResource}, s.store.values[string(holderType)+"holder-1"+otherOU]["refs"],
		"a unit the change did not reach keeps its value")
}

// The loss follows the reshares a unit issued, so a unit reached only through another unit's reshare loses the resource
// with it, and the values it holds that name the resource are deleted too.
func (s *ServiceTestSuite) TestVisibilityLossDropsValuesNamingTheLostResourceDownstream() {
	holder := &referenceHolderDeclaration{}
	s.svc.RegisterResourceType(holder)
	ctx := context.Background()
	// rootOU owns the resource, so its policy can name childOU alone: reach stops at childOU.
	owner, svcErr := s.svc.CreatePolicy(ctx, testType, testResource, rootOU,
		PolicyRequest{ChildUnits: entry(childOU)})
	s.Require().Nil(svcErr)
	_, svcErr = s.svc.CreatePolicy(ctx, testType, testResource, rootOU,
		PolicyRequest{InitiatingOUID: childOU, ChildUnits: entry(grandOU)})
	s.Require().Nil(svcErr)
	s.holdValue(childOU, []string{testResource})
	s.holdValue(grandOU, []string{testResource})
	s.holdValue(otherOU, []string{testResource})

	s.Require().Nil(s.svc.DeletePolicy(ctx, owner.ID))

	s.Empty(s.store.values[string(holderType)+"holder-1"+childOU],
		"the unit the removed policy named no longer holds a value naming the resource")
	s.Empty(s.store.values[string(holderType)+"holder-1"+grandOU],
		"nor does the unit reached only through that unit's reshare")
	s.Equal([]string{testResource}, s.store.values[string(holderType)+"holder-1"+otherOU]["refs"],
		"a unit the cascade did not reach keeps its value")
}

// Losing a resource asks every holder type about the unit that lost it, whichever type the resource is.
func (s *ServiceTestSuite) TestVisibilityLossAsksEveryReferenceHolder() {
	first := &referenceHolderDeclaration{}
	second := &referenceHolderDeclaration{resourceType: ResourceType("holder-two")}
	s.svc.RegisterResourceType(first)
	s.svc.RegisterResourceType(second)
	policy := s.share(map[string]OverlayRule{"assignments": {Editable: true}})

	s.Require().Nil(s.svc.DeletePolicy(context.Background(), policy.ID))

	for _, h := range []*referenceHolderDeclaration{first, second} {
		s.NotEmpty(h.asked, "every holder type is asked")
		for _, resourceID := range h.asked {
			s.Equal(testResource, resourceID)
		}
	}
}

// A value that cannot be deleted fails the change, which the real transaction then rolls back, so a unit is never left
// holding a value naming a resource it lost.
func (s *ServiceTestSuite) TestVisibilityLossFailsWhenAValueCannotBeDropped() {
	s.svc.RegisterResourceType(&referenceHolderDeclaration{})
	first := s.share(map[string]OverlayRule{"assignments": {Editable: true}})
	s.holdValue(rootOU, []string{testResource})
	s.store.failDelete = errors.New("store down")

	svcErr := s.svc.DeletePolicy(context.Background(), first.ID)

	s.Require().NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

// A unit's values that cannot be read fail the change, which the real transaction then rolls back.
func (s *ServiceTestSuite) TestVisibilityLossFailsWhenTheUnitsValuesCannotBeRead() {
	s.svc.RegisterResourceType(&referenceHolderDeclaration{})
	first := s.share(map[string]OverlayRule{"assignments": {Editable: true}})
	s.store.failList = errors.New("store down")

	svcErr := s.svc.DeletePolicy(context.Background(), first.ID)

	s.Require().NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

// A holder that cannot say what a unit holds fails the change, which the real transaction then rolls back, so a unit
// is never left holding a value it should have lost.
func (s *ServiceTestSuite) TestVisibilityLossFailsWhenAHolderFails() {
	s.svc.RegisterResourceType(&referenceHolderDeclaration{fail: errors.New("store down")})
	first := s.share(map[string]OverlayRule{"assignments": {Editable: true}})

	svcErr := s.svc.DeletePolicy(context.Background(), first.ID)

	s.Require().NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}
