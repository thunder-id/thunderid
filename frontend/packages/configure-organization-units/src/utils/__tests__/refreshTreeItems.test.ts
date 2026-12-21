// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {describe, it, expect} from 'vitest';
import type {OrganizationUnit} from '../../models/organization-unit';
import buildTreeItems from '../buildTreeItems';
import refreshTreeItems from '../refreshTreeItems';

describe('refreshTreeItems', () => {
  const root: OrganizationUnit = {id: 'root', handle: 'acme', name: 'Acme', description: null, parent: null};
  const child: OrganizationUnit = {
    id: 'child',
    handle: 'sales',
    name: 'Sales',
    description: 'Sales team',
    parent: 'root',
  };

  const buildTree = () => [{...buildTreeItems([root])[0], children: buildTreeItems([child])}];

  it('should return the same array when no organization unit changed', () => {
    const items = buildTree();

    expect(refreshTreeItems(items, [root, child])).toBe(items);
  });

  it('should copy the latest details onto matching items and keep their children', () => {
    const items = buildTree();

    const result = refreshTreeItems(items, [{...child, name: 'Sales EMEA', handle: 'sales-emea', logoUrl: 'logo'}]);

    expect(result).not.toBe(items);
    expect(result[0].label).toBe('Acme');
    expect(result[0].children?.[0]).toMatchObject({
      id: 'child',
      label: 'Sales EMEA',
      handle: 'sales-emea',
      description: 'Sales team',
      logoUrl: 'logo',
    });
    expect(result[0].children?.[0].children).toBe(items[0].children?.[0].children);
  });
});
