// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Projects API Helper
 *
 * Thin wrapper over the Control Plane's `/projects` endpoint for E2E setup, verification and
 * teardown. Projects live on the Control Plane, which serves the console at BASE_URL, so this calls
 * it there (or at CP_SERVER_URL, where the console runs elsewhere) with an admin token issued for
 * the Control Plane's resource server, not the Data Plane helpers in `api-request`.
 */

import type { APIRequestContext, APIResponse } from "@playwright/test";
import { getAdminToken } from "../authentication";

export const cpServerUrl = process.env.CP_SERVER_URL || process.env.BASE_URL || "https://localhost:8095";

export type ApiProject = {
  id: string;
  handle: string;
  displayName: string;
  description?: string;
  managedTypes?: string[];
};

type Method = "GET" | "POST" | "DELETE";

// One Control Plane token per worker process, as `api-request` keeps one for the Data Plane. A
// failed fetch clears the memo so one flaky start does not poison every later test in the worker.
let tokenPromise: Promise<string> | undefined;

function auth(request: APIRequestContext): Promise<string> {
  tokenPromise ??= getAdminToken(request, cpServerUrl).catch((error: unknown) => {
    tokenPromise = undefined;
    throw error;
  });
  return tokenPromise;
}

export class ProjectsApi {
  constructor(private readonly request: APIRequestContext) {}

  /** Create a project that manages no resource types. */
  async create(handle: string, displayName: string, description?: string): Promise<ApiProject> {
    const response = await this.send("POST", "/projects", {
      handle,
      displayName,
      ...(description ? { description } : {}),
      managedTypes: [],
    });
    if (!response.ok()) {
      throw new Error(`POST /projects failed (${response.status()}): ${await response.text()}`);
    }
    return (await response.json()) as ApiProject;
  }

  /** The project with this handle, or undefined if there is none. Reads every page of the list. */
  async findByHandle(handle: string): Promise<ApiProject | undefined> {
    const pageSize = 100;
    for (let offset = 0; ; offset += pageSize) {
      const path = `/projects?limit=${pageSize}&offset=${offset}`;
      const response = await this.send("GET", path);
      if (!response.ok()) {
        throw new Error(`GET ${path} failed (${response.status()}): ${await response.text()}`);
      }
      const projects = ((await response.json()) as { projects?: ApiProject[] }).projects ?? [];
      const project = projects.find(item => item.handle === handle);
      if (project || projects.length < pageSize) {
        return project;
      }
    }
  }

  /**
   * Delete the project with this handle, if there is one.
   *
   * Never throws: this is only ever called from test teardown.
   */
  async deleteByHandle(handle: string): Promise<boolean> {
    try {
      const project = await this.findByHandle(handle);
      if (!project) {
        return true;
      }
      const response = await this.send("DELETE", `/projects/${project.id}`);
      return response.ok() || response.status() === 404;
    } catch (error) {
      console.warn(`Cleanup skipped for project ${handle}: ${String(error)}`);
      return false;
    }
  }

  private async send(method: Method, path: string, data?: unknown): Promise<APIResponse> {
    const fetchWith = (token: string) =>
      this.request.fetch(`${cpServerUrl}${path}`, {
        method,
        headers: { Authorization: `Bearer ${token}` },
        ignoreHTTPSErrors: true,
        ...(data === undefined ? {} : { data }),
      });

    const usedTokenPromise = auth(this.request);
    const response = await fetchWith(await usedTokenPromise);
    if (response.status() !== 401) {
      return response;
    }
    // The memoized token may have expired mid-suite; get a fresh one and retry once.
    if (tokenPromise === usedTokenPromise) {
      tokenPromise = undefined;
    }
    return fetchWith(await auth(this.request));
  }
}
