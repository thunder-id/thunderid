// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Authenticated Backend Request Helpers
 *
 * The plumbing every API helper needs: a server's base URL, an admin bearer token, the
 * self-signed-cert allowance, and one consistent error carrying the status and body.
 *
 * `createApiClient` builds that for one server, with its own token for that server's resource
 * server. `send` and `sendOk` are the Data Plane's client, which most helpers use; helpers for
 * another server, such as the Control Plane, make their own.
 *
 * Exported as functions rather than a base class: the helpers are peers, not a hierarchy,
 * and each client's only state (its token) is deliberately process-wide.
 */

import type { APIRequestContext, APIResponse } from "@playwright/test";
import { getAdminToken } from "../authentication";

export const serverUrl = process.env.SERVER_URL || "https://localhost:8090";

/** The effective access status a user, agent or application read carries. */
export type ApiAccessStatus = {
  value: "ACTIVE" | "LOCKED" | "SUSPENDED";
  details?: { reason?: string; operatorNote?: string };
};

type Method = "GET" | "POST" | "PUT" | "DELETE";

/** Authenticated calls against one server. */
export type ApiClient = {
  /** Authenticated call. Returns the response as-is, non-2xx included. */
  send: (request: APIRequestContext, method: Method, path: string, data?: unknown) => Promise<APIResponse>;
  /** Same as `send`, but a non-2xx becomes an error carrying the status and response body. */
  sendOk: (request: APIRequestContext, method: Method, path: string, data?: unknown) => Promise<APIResponse>;
};

/**
 * A client for the server at `baseUrl`, with an admin token for `resource` (the Data Plane's resource
 * server when left out).
 */
export function createApiClient(baseUrl: string, resource?: string): ApiClient {
  // One token per worker process, shared by every helper that uses this client. getAdminToken costs
  // two /flow/execute round trips plus a token exchange, and the access token outlives a suite run.
  // A failed fetch clears the memo so one flaky start does not poison every later test in the worker.
  let tokenPromise: Promise<string> | undefined;

  const auth = (request: APIRequestContext): Promise<string> => {
    tokenPromise ??= getAdminToken(request, resource).catch((error: unknown) => {
      tokenPromise = undefined;
      throw error;
    });
    return tokenPromise;
  };

  const send: ApiClient["send"] = async (request, method, path, data) => {
    const fetchWith = (token: string) =>
      request.fetch(`${baseUrl}${path}`, {
        method,
        headers: { Authorization: `Bearer ${token}` },
        ignoreHTTPSErrors: true,
        ...(data === undefined ? {} : { data }),
      });

    const usedTokenPromise = auth(request);
    const response = await fetchWith(await usedTokenPromise);
    if (response.status() !== 401) {
      return response;
    }
    // The memoized token may have expired mid-suite; get a fresh one and retry once.
    if (tokenPromise === usedTokenPromise) {
      tokenPromise = undefined;
    }
    return fetchWith(await auth(request));
  };

  const sendOk: ApiClient["sendOk"] = async (request, method, path, data) => {
    const response = await send(request, method, path, data);
    if (!response.ok()) {
      throw new Error(`${method} ${path} failed (${response.status()}): ${await response.text()}`);
    }
    return response;
  };

  return { send, sendOk };
}

/** The Data Plane's client, which the API helpers call by default. */
export const { send, sendOk } = createApiClient(serverUrl);

/**
 * Writes a server configuration section through an import with the Data Plane's management API
 * key (MANAGEMENT_API_KEY), the only way a Data Plane takes one. Fails unless the section imports.
 */
export async function importServerConfigOk(request: APIRequestContext, name: string, value: unknown): Promise<void> {
  const apiKey = process.env.MANAGEMENT_API_KEY;
  if (!apiKey) {
    throw new Error("MANAGEMENT_API_KEY environment variable is required to write server configuration");
  }
  const response = await request.post(`${serverUrl}/import`, {
    headers: { "API-Key": apiKey },
    ignoreHTTPSErrors: true,
    data: {
      content: JSON.stringify({ resource_type: "server_config", name, value }),
      options: { upsert: true },
    },
  });
  const body = await response.text();
  if (!response.ok() || JSON.parse(body).summary?.failed !== 0) {
    throw new Error(`Importing server config ${name} failed (${response.status()}): ${body}`);
  }
}
