// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import type {ApiReferenceConfiguration} from '@scalar/api-reference-react';
import {useCallback, useEffect, useState} from 'react';

/**
 * Where the API reference sends Test Request calls, and the access token it sends with them. An empty
 * server URL keeps what the spec defines for each API; an empty token leaves authentication to the
 * spec's own schemes.
 */
export interface ApiReferenceSettings {
  serverUrl: string;
  token: string;
}

export const EMPTY_API_REFERENCE_SETTINGS: ApiReferenceSettings = {serverUrl: '', token: ''};

/** The security scheme the reader's token is sent through. Scalar labels it by this key, capitalized. */
const BEARER_SCHEME = 'Bearer';

export interface ParsedServerUrl {
  /** The URL requests are sent to: scheme, host, any port, and any base path, without a trailing slash. */
  baseUrl: string;
  host: string;
  /** The port the URL names, or the scheme's default port when it names none. */
  port: string;
  /** Whether `port` is the scheme's default rather than one the URL names. */
  defaultPort: boolean;
}

/**
 * Reads the host and port from a server URL, such as `https://id.example.com` or
 * `https://localhost:8090`. A URL without a scheme is taken as `https`. Returns `null` when the
 * value isn't an http(s) URL.
 */
export function parseServerUrl(value: string): ParsedServerUrl | null {
  const trimmed = value.trim();
  // Browsers' URL parsers percent-encode stray spaces into the host instead of rejecting them.
  if (!trimmed || /\s/.test(trimmed)) return null;

  let url: URL;
  try {
    url = new URL(/^[a-z][a-z\d+.-]*:\/\//i.test(trimmed) ? trimmed : `https://${trimmed}`);
  } catch {
    return null;
  }
  if (url.protocol !== 'https:' && url.protocol !== 'http:') return null;
  if (!/^(\[[\da-f:.]+\]|[a-z\d-]+(\.[a-z\d-]+)*)$/i.test(url.hostname)) return null;

  return {
    baseUrl: `${url.origin}${url.pathname.replace(/\/+$/, '')}`,
    host: url.hostname,
    port: url.port || (url.protocol === 'https:' ? '443' : '80'),
    defaultPort: !url.port,
  };
}

const STORAGE_KEY = 'thunderid-api-reference-settings';

/** Reads the stored settings, keeping only fields of the expected type. */
function readStoredSettings(): ApiReferenceSettings {
  try {
    const stored: unknown = JSON.parse(window.localStorage.getItem(STORAGE_KEY) ?? 'null');
    if (stored && typeof stored === 'object') {
      const {serverUrl, token} = stored as Record<string, unknown>;
      return {
        serverUrl: typeof serverUrl === 'string' ? serverUrl : EMPTY_API_REFERENCE_SETTINGS.serverUrl,
        token: typeof token === 'string' ? token : EMPTY_API_REFERENCE_SETTINGS.token,
      };
    }
  } catch {
    // Storage can be unavailable (private windows, blocked site data) or hold malformed JSON; the
    // spec's defaults still work.
  }
  return EMPTY_API_REFERENCE_SETTINGS;
}

// One snapshot shared by every component on the page. Saving updates it even when storage fails, so the
// settings hold for the rest of the page view.
let snapshot: ApiReferenceSettings | null = null;
const listeners = new Set<(settings: ApiReferenceSettings) => void>();

function currentSettings(): ApiReferenceSettings {
  snapshot ??= readStoredSettings();
  return snapshot;
}

function publish(next: ApiReferenceSettings): void {
  snapshot = next;
  listeners.forEach((listener) => listener(next));
}

/**
 * The reader's API reference settings, kept in this browser's storage and shared by every component
 * that uses this hook on the page.
 */
export function useApiReferenceSettings(): [ApiReferenceSettings, (next: ApiReferenceSettings) => void] {
  const [settings, setSettings] = useState<ApiReferenceSettings>(currentSettings);

  useEffect(() => {
    listeners.add(setSettings);
    // Another tab saved its settings.
    const onStorage = (e: StorageEvent) => {
      if (e.key === STORAGE_KEY) publish(readStoredSettings());
    };
    window.addEventListener('storage', onStorage);
    return () => {
      listeners.delete(setSettings);
      window.removeEventListener('storage', onStorage);
    };
  }, []);

  const save = useCallback((next: ApiReferenceSettings) => {
    try {
      window.localStorage.setItem(STORAGE_KEY, JSON.stringify(next));
    } catch {
      // The snapshot below still holds the settings for this page view.
    }
    publish(next);
  }, []);

  return [settings, save];
}

type Json = Record<string, unknown>;

const HTTP_METHODS = ['get', 'post', 'put', 'delete', 'patch', 'head', 'options', 'trace'];

/**
 * Offers a bearer token wherever the spec accepts OAuth2, so the reader's token can be sent without
 * running an OAuth2 flow. The scheme exists only in the page's copy of the spec.
 */
function addBearerScheme(spec: Json): Json {
  const withBearer = (security: unknown) => {
    if (!Array.isArray(security) || !security.some((requirement: Json) => 'OAuth2' in requirement)) return security;
    return [{[BEARER_SCHEME]: []}, ...(security as Json[])];
  };

  const paths = Object.fromEntries(
    Object.entries((spec.paths as Record<string, Json>) ?? {}).map(([path, pathItem]) => {
      const item: Json = {...pathItem};
      for (const method of HTTP_METHODS) {
        const op = item[method] as Json | undefined;
        if (op?.security) item[method] = {...op, security: withBearer(op.security)};
      }
      return [path, item];
    }),
  );

  const components = (spec.components as Json) ?? {};
  return {
    ...spec,
    security: withBearer(spec.security),
    paths,
    components: {
      ...components,
      securitySchemes: {
        ...(components.securitySchemes as Json),
        [BEARER_SCHEME]: {type: 'http', scheme: 'bearer', description: 'The access token set under Environment.'},
      },
    },
  };
}

/** Scalar's authentication configuration: the reader's token, preselected wherever it can be used. */
export function scalarAuthentication(settings: ApiReferenceSettings): ApiReferenceConfiguration['authentication'] {
  if (!settings.token) return undefined;
  return {
    preferredSecurityScheme: BEARER_SCHEME,
    securitySchemes: {[BEARER_SCHEME]: {token: settings.token}},
  };
}

/** Applies the reader's settings to the page's copy of the combined spec. */
export function applySettingsToSpec(spec: Json, settings: ApiReferenceSettings): Json {
  const withToken = settings.token ? addBearerScheme(spec) : spec;
  return applyServerUrl(withToken, settings);
}

/** Points every server and OAuth2 endpoint in the combined spec at the reader's server URL. */
function applyServerUrl(spec: Json, settings: ApiReferenceSettings): Json {
  const server = parseServerUrl(settings.serverUrl);
  if (!server) return spec;

  // The specs' servers are `https://{host}:{port}` templates, which can't express a URL without a
  // port, so each is replaced with the reader's URL outright.
  const servers = [{url: server.baseUrl}];
  const rewriteUrl = (url: unknown) =>
    typeof url === 'string' ? url.replace(/^https?:\/\/[^/]+/, server.baseUrl) : url;

  const paths = Object.fromEntries(
    Object.entries((spec.paths as Record<string, Json>) ?? {}).map(([path, pathItem]) => {
      const item: Json = {...pathItem};
      if (item.servers) item.servers = servers;
      for (const method of HTTP_METHODS) {
        const op = item[method] as Json | undefined;
        if (op?.servers) item[method] = {...op, servers};
      }
      return [path, item];
    }),
  );

  const components = (spec.components as Json) ?? {};
  const securitySchemes = Object.fromEntries(
    Object.entries((components.securitySchemes as Record<string, Json>) ?? {}).map(([name, scheme]) => {
      if (scheme.type !== 'oauth2' || !scheme.flows) return [name, scheme];
      const flows = Object.fromEntries(
        Object.entries(scheme.flows as Record<string, Json>).map(([flowName, flow]) => [
          flowName,
          {...flow, authorizationUrl: rewriteUrl(flow.authorizationUrl), tokenUrl: rewriteUrl(flow.tokenUrl)},
        ]),
      );
      return [name, {...scheme, flows}];
    }),
  );

  return {...spec, servers, paths, components: {...components, securitySchemes}};
}
