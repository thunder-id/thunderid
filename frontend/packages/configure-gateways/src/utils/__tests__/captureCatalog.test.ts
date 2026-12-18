// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {describe, expect, it} from 'vitest';
import {neededBeyond, parseCatalog, selectionOf} from '../captureCatalog';

const resources = [
  'resource_type: application\nid: app-1\nname: Shop web\nprojectId: shop',
  'resource_type: application\nid: app-2\nname: "Admin portal"',
  'resource_type: flow\nid: flow-1\nhandle: shop-login\nname: Shop login\nprojectId: shop',
  'resource_type: user\nid: user-1\ntype: person\nattributes:\n  username: alice\n  email: alice@example.com',
  'resource_type: translation\nid: tr-1\nlanguage: en-US',
  'resource_type: server_config\nname: cors\nvalue:\n  allowedOrigins: []',
  'resource_type: project\nid: shop\nhandle: shop',
].join('\n---\n');

describe('parseCatalog', () => {
  it('reads each resource a capture can take, by the ID a selection names it with, and what it is called', () => {
    const catalog = parseCatalog(resources);

    expect(catalog).toEqual([
      {key: 'applications/app-1', type: 'applications', id: 'app-1', label: 'Shop web', projectId: 'shop'},
      {key: 'applications/app-2', type: 'applications', id: 'app-2', label: 'Admin portal', projectId: undefined},
      {key: 'flows/flow-1', type: 'flows', id: 'flow-1', label: 'Shop login', projectId: 'shop'},
      {key: 'users/user-1', type: 'users', id: 'user-1', label: 'alice', projectId: undefined},
      {key: 'translations/en-US', type: 'translations', id: 'en-US', label: 'en-US', projectId: undefined},
      {key: 'serverConfigs/cors', type: 'serverConfigs', id: 'cors', label: 'cors', projectId: undefined},
    ]);
  });

  it('reads nothing from nothing', () => {
    expect(parseCatalog(undefined)).toEqual([]);
    expect(parseCatalog('')).toEqual([]);
  });
});

describe('selectionOf', () => {
  const catalog = parseCatalog(resources);
  const every = new Set(catalog.map((resource) => resource.key));

  it('sends no selection when everything is chosen', () => {
    expect(selectionOf(catalog, every)).toBeUndefined();
  });

  it('asks for a whole type, for some of a type by ID, and leaves out a type with nothing chosen', () => {
    const chosen = new Set(['applications/app-1', 'flows/flow-1', 'translations/en-US']);

    expect(selectionOf(catalog, chosen)).toEqual({
      applications: ['app-1'],
      flows: ['*'],
      translations: ['*'],
    });
  });
});

describe('neededBeyond', () => {
  it('names what a capture holds that was not chosen', () => {
    const captured = parseCatalog(resources);

    expect(neededBeyond(captured, new Set(['applications/app-1', 'users/user-1'])).map((r) => r.key)).toEqual([
      'applications/app-2',
      'flows/flow-1',
      'translations/en-US',
      'serverConfigs/cors',
    ]);
  });
});
