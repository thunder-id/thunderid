// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import type {CaptureSelection} from '../api/useVersions';

/** A resource type a capture can hold, as its selection names it. */
export type CaptureType = keyof CaptureSelection;

/** Each exported document's `resource_type`, by the selection key a capture names that type with. */
const SELECTION_KEYS: Record<string, CaptureType> = {
  application: 'applications',
  agent: 'agents',
  agent_type: 'agentTypes',
  user: 'users',
  user_type: 'userTypes',
  group: 'groups',
  role: 'roles',
  organization_unit: 'organizationUnits',
  resource_server: 'resourceServers',
  authorization_detail_type: 'authorizationDetailTypes',
  connection: 'connections',
  flow: 'flows',
  notification_template: 'notificationTemplates',
  theme: 'themes',
  layout: 'layouts',
  translation: 'translations',
  server_config: 'serverConfigs',
  credential_configuration: 'credentialConfigurations',
  presentation_definition: 'presentationDefinitions',
};

/** One resource a capture can take: its type, what a selection names it by, and what it is called. */
export interface CatalogResource {
  /** The type and the selection ID, together: unique across the catalog. */
  key: string;
  type: CaptureType;
  /** What a selection names the resource by: its ID, a translation's language or a server configuration's name. */
  id: string;
  label: string;
  projectId?: string;
}

/** A document's top-level fields, unquoted. Nested fields are left out. */
function topLevelFields(document: string): Record<string, string> {
  const fields: Record<string, string> = {};
  for (const line of document.split('\n')) {
    const match = /^([A-Za-z_]+):[ \t]*(.*)$/.exec(line);
    if (match && !(match[1] in fields)) {
      fields[match[1]] = match[2].trim().replace(/^["']|["']$/g, '');
    }
  }
  return fields;
}

/** Reads one exported document as a catalog resource, or nothing for a type a capture does not take. */
function resourceOf(document: string): CatalogResource | undefined {
  const fields = topLevelFields(document);
  const type = SELECTION_KEYS[fields['resource_type'] ?? ''];
  if (!type) {
    return undefined;
  }
  let id = fields['id'];
  if (type === 'translations') {
    id = fields['language'];
  } else if (type === 'serverConfigs') {
    id = fields['name'];
  }
  if (!id) {
    return undefined;
  }
  const username = /^[ \t]+username:[ \t]*(.+)$/m
    .exec(document)?.[1]
    ?.trim()
    .replace(/^["']|["']$/g, '');
  const label =
    [fields['name'], fields['displayName'], fields['handle'], username, fields['language']].find(
      (candidate) => candidate !== undefined && candidate !== '',
    ) ?? id;
  return {key: `${type}/${id}`, type, id, label, projectId: fields['projectId'] ? fields['projectId'] : undefined};
}

/** The resources of exported documents, as a version or the configuration as it stands holds them. */
export function parseCatalog(resources: string | undefined): CatalogResource[] {
  if (!resources) {
    return [];
  }
  const catalog: CatalogResource[] = [];
  const seen = new Set<string>();
  for (const document of resources.split(/\n---\n/)) {
    const resource = resourceOf(document);
    if (resource && !seen.has(resource.key)) {
      seen.add(resource.key);
      catalog.push(resource);
    }
  }
  return catalog;
}

/**
 * The selection a capture of the chosen resources sends: every resource of a type chosen asks for the whole type,
 * some ask for their IDs, and none leaves the type out. With every resource chosen there is no selection, a
 * capture of everything.
 */
export function selectionOf(catalog: CatalogResource[], chosen: ReadonlySet<string>): CaptureSelection | undefined {
  if (catalog.length > 0 && catalog.every((resource) => chosen.has(resource.key))) {
    return undefined;
  }
  const selection: CaptureSelection = {};
  const byType = new Map<CaptureType, CatalogResource[]>();
  for (const resource of catalog) {
    byType.set(resource.type, [...(byType.get(resource.type) ?? []), resource]);
  }
  for (const [type, resources] of byType) {
    const ids = resources.filter((resource) => chosen.has(resource.key)).map((resource) => resource.id);
    if (ids.length > 0) {
      selection[type] = ids.length === resources.length ? ['*'] : ids;
    }
  }
  return selection;
}

/** The resources a capture holds that were not chosen: what the chosen ones need, which comes with them. */
export function neededBeyond(captured: CatalogResource[], chosen: ReadonlySet<string>): CatalogResource[] {
  return captured.filter((resource) => !chosen.has(resource.key));
}
