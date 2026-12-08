// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package sharing

import (
	"context"

	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
)

// compositeStore combines the file-declared policies with the stored ones, so the service asks one
// store rather than merging two.
//
//   - Reads consult the database first and fall back to the declarations.
//   - Writes go to the database alone. A declaration is its file, and the service refuses to edit
//     or delete one before it ever reaches a store.
//   - An organization unit's own overlay values are database rows whichever store the policy
//     governing them came from, so those calls never consult the declarations at all.
type compositeStore struct {
	fileStore sharingPolicyStoreInterface
	dbStore   sharingPolicyStoreInterface
}

// newCompositeStore combines the two stores. A deployment that declares nothing gets the database
// store unwrapped, so the fallbacks below cost nothing when there is nothing to fall back to.
func newCompositeStore(fileStore, dbStore sharingPolicyStoreInterface) sharingPolicyStoreInterface {
	if fileStore == nil {
		return dbStore
	}
	return &compositeStore{fileStore: fileStore, dbStore: dbStore}
}

// CreatePolicy inserts into the database. A declared policy is seeded from its file instead, and
// never arrives here.
func (c *compositeStore) CreatePolicy(ctx context.Context, p Policy) error {
	return c.dbStore.CreatePolicy(ctx, p)
}

// GetPolicy returns a policy by id, asking the database first.
//
// The order matters for a policy whose declaration has been withdrawn from its file while a row it
// left behind survives: the row is what still applies, so it answers rather than being reported
// missing.
func (c *compositeStore) GetPolicy(ctx context.Context, id string) (Policy, error) {
	return declarativeresource.CompositeGetHelper(
		func() (Policy, error) { return c.dbStore.GetPolicy(ctx, id) },
		func() (Policy, error) { return c.fileStore.GetPolicy(ctx, id) },
		errPolicyNotFound,
	)
}

// GetPolicyByInitiator returns the one policy an organization unit holds for a resource.
//
// The two stores cannot both hold one for the same organization unit, because requireSoleGovernor
// refuses the second whichever way round it arrives. The database is still asked first, for the
// same withdrawn-declaration reason as GetPolicy.
func (c *compositeStore) GetPolicyByInitiator(
	ctx context.Context, rt ResourceType, resourceID, initiatingOUID string,
) (Policy, error) {
	return declarativeresource.CompositeGetHelper(
		func() (Policy, error) {
			return c.dbStore.GetPolicyByInitiator(ctx, rt, resourceID, initiatingOUID)
		},
		func() (Policy, error) {
			return c.fileStore.GetPolicyByInitiator(ctx, rt, resourceID, initiatingOUID)
		},
		errPolicyNotFound,
	)
}

// ListPoliciesForResource returns one page of a resource's policies across both stores.
//
// The counts go to the helper uncapped, because they are what it compares against its own cap. A
// count already cut down to the cap can never be found to exceed it, and the listing would then
// page through the first MaxCompositeStoreRecords policies as though the rest did not exist.
func (c *compositeStore) ListPoliciesForResource(
	ctx context.Context, rt ResourceType, resourceID string, limit, offset int,
) ([]Policy, error) {
	merged, limitExceeded, err := declarativeresource.CompositeMergeListHelperWithLimit(
		func() (int, error) { return c.dbStore.CountPoliciesForResource(ctx, rt, resourceID) },
		func() (int, error) { return c.fileStore.CountPoliciesForResource(ctx, rt, resourceID) },
		func(count int) ([]Policy, error) {
			return c.dbStore.ListPoliciesForResource(ctx, rt, resourceID, count, 0)
		},
		func(count int) ([]Policy, error) {
			return c.fileStore.ListPoliciesForResource(ctx, rt, resourceID, count, 0)
		},
		appendUnsuperseded,
		limit,
		offset,
		serverconst.MaxCompositeStoreRecords,
	)
	if err != nil {
		return nil, err
	}
	if limitExceeded {
		return nil, errResultLimitExceededInCompositeMode
	}
	return merged, nil
}

// ListAllPoliciesForResource returns every policy a resource has across both stores.
//
// Both halves are read whole and merged directly, without the helper the paged listing uses: that
// helper refuses above MaxCompositeStoreRecords, and refusing here would take a resource's sharing
// offline the moment it grew past the cap. The cap exists to keep a listing from materializing an
// unbounded page in memory, which is a different concern from answering a coverage question
// correctly.
func (c *compositeStore) ListAllPoliciesForResource(
	ctx context.Context, rt ResourceType, resourceID string,
) ([]Policy, error) {
	stored, err := c.dbStore.ListAllPoliciesForResource(ctx, rt, resourceID)
	if err != nil {
		return nil, err
	}
	declared, err := c.fileStore.ListAllPoliciesForResource(ctx, rt, resourceID)
	if err != nil {
		return nil, err
	}
	return appendUnsuperseded(stored, declared), nil
}

// ListPoliciesIssuedBy returns every policy one organization unit issued, from both stores. Nothing is
// merged away: the question is whether any policy depends on the unit, and either half answers it.
func (c *compositeStore) ListPoliciesIssuedBy(ctx context.Context, ouID string) ([]Policy, error) {
	stored, err := c.dbStore.ListPoliciesIssuedBy(ctx, ouID)
	if err != nil {
		return nil, err
	}
	declared, err := c.fileStore.ListPoliciesIssuedBy(ctx, ouID)
	if err != nil {
		return nil, err
	}
	return append(stored, declared...), nil
}

// CountPoliciesForResource returns how many policies one resource has across both stores.
//
// The halves are merged before counting rather than added: a declaration whose unit also holds a
// stored row is superseded by that row, and adding the two counts would report a policy that no
// listing will ever return.
func (c *compositeStore) CountPoliciesForResource(
	ctx context.Context, rt ResourceType, resourceID string,
) (int, error) {
	merged, err := c.ListPoliciesForResource(ctx, rt, resourceID,
		serverconst.MaxCompositeStoreRecords+1, 0)
	if err != nil {
		return 0, err
	}
	return len(merged), nil
}

// ListPoliciesRelevantToChain returns the policies that could cover any organization unit in the
// chain, from both stores. An empty resourceID spans every resource of the type.
func (c *compositeStore) ListPoliciesRelevantToChain(
	ctx context.Context, rt ResourceType, resourceID string, chainOUIDs []string,
) ([]Policy, error) {
	stored, err := c.dbStore.ListPoliciesRelevantToChain(ctx, rt, resourceID, chainOUIDs)
	if err != nil {
		return nil, err
	}
	declared, err := c.fileStore.ListPoliciesRelevantToChain(ctx, rt, resourceID, chainOUIDs)
	if err != nil {
		return nil, err
	}
	return appendUnsuperseded(stored, declared), nil
}

// ReplacePolicyContents rewrites a stored policy. An edit to a declared one is refused by the
// service, which knows it is declared before any store is asked.
func (c *compositeStore) ReplacePolicyContents(ctx context.Context, p Policy, expectedVersion int) error {
	return c.dbStore.ReplacePolicyContents(ctx, p, expectedVersion)
}

// DeletePolicy removes a stored policy, for the same reason.
func (c *compositeStore) DeletePolicy(ctx context.Context, id string) error {
	return c.dbStore.DeletePolicy(ctx, id)
}

// GetOverlayValues reads an organization unit's own values, which are always database rows.
func (c *compositeStore) GetOverlayValues(
	ctx context.Context, rt ResourceType, resourceID, ouID string,
) (map[string][]string, error) {
	return c.dbStore.GetOverlayValues(ctx, rt, resourceID, ouID)
}

// ListOverlayValuesForResource reads the values every organization unit holds, which are always database rows.
func (c *compositeStore) ListOverlayValuesForResource(
	ctx context.Context, rt ResourceType, resourceID string,
) (map[string]map[string][]string, error) {
	return c.dbStore.ListOverlayValuesForResource(ctx, rt, resourceID)
}

// ListOverlayValuesForOU reads the values one organization unit holds, which are always database rows.
func (c *compositeStore) ListOverlayValuesForOU(
	ctx context.Context, rt ResourceType, ouID string,
) ([]OverlayValueEntry, error) {
	return c.dbStore.ListOverlayValuesForOU(ctx, rt, ouID)
}

// SetOverlayValue records one organization unit's value for one field.
func (c *compositeStore) SetOverlayValue(
	ctx context.Context, rt ResourceType, resourceID, ouID, fieldKey string, value []string,
) error {
	return c.dbStore.SetOverlayValue(ctx, rt, resourceID, ouID, fieldKey, value)
}

// DeleteOverlayValue removes one organization unit's value for one field.
func (c *compositeStore) DeleteOverlayValue(
	ctx context.Context, rt ResourceType, resourceID, ouID, fieldKey string,
) error {
	return c.dbStore.DeleteOverlayValue(ctx, rt, resourceID, ouID, fieldKey)
}

// DeleteOverlayValuesForOU removes every value one organization unit holds for a resource.
func (c *compositeStore) DeleteOverlayValuesForOU(
	ctx context.Context, rt ResourceType, resourceID, ouID string,
) error {
	return c.dbStore.DeleteOverlayValuesForOU(ctx, rt, resourceID, ouID)
}

// DeleteField removes what is held for one field of a resource. Declared policies are files, so only the database
// holds anything to remove.
func (c *compositeStore) DeleteField(ctx context.Context, rt ResourceType, resourceID, fieldKey string) error {
	return c.dbStore.DeleteField(ctx, rt, resourceID, fieldKey)
}

// appendUnsuperseded adds the declared policies whose organization unit holds no stored policy for
// the same resource.
//
// The two sets are disjoint in practice, because requireSoleGovernor refuses a second policy for an
// organization unit whichever store the first is in. The filter is what keeps that a fact rather
// than an assumption: were a row and a declaration ever to name the same unit, reporting both would
// hand the caller two policies for one unit, which every reader here treats as impossible. The
// resource is part of the match because a listing can span every resource of a type, where one unit
// holds a policy for each resource it shares.
func appendUnsuperseded(stored, declared []Policy) []Policy {
	if len(declared) == 0 {
		return stored
	}
	type governor struct{ resourceID, ouID string }
	superseded := make(map[governor]struct{}, len(stored))
	for _, p := range stored {
		superseded[governor{p.ResourceID, p.InitiatingOUID}] = struct{}{}
	}
	for _, d := range declared {
		if _, edited := superseded[governor{d.ResourceID, d.InitiatingOUID}]; !edited {
			stored = append(stored, d)
		}
	}
	return stored
}
