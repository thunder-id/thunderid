// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Resource Servers API Helper
 *
 * Thin wrapper over the backend `/resource-servers` endpoint for E2E setup and teardown.
 */

import type { APIRequestContext } from "@playwright/test";
import { send, sendOk } from "../api-request";

export type ApiResourceServer = {
  id: string;
  name: string;
  identifier: string;
  ouId: string;
};

export class ResourceServersApi {
  constructor(private readonly request: APIRequestContext) {}

  /** Create a resource server in `ouId`, with no resources. */
  async create(name: string, identifier: string, ouId: string): Promise<ApiResourceServer> {
    const response = await sendOk(this.request, "POST", "/resource-servers", { name, identifier, ouId });
    return (await response.json()) as ApiResourceServer;
  }

  /**
   * Delete by id. A 404 counts as success so retries and double-teardown stay idempotent.
   *
   * Never throws: this is only ever called from test teardown.
   */
  async deleteById(id: string): Promise<boolean> {
    try {
      const response = await send(this.request, "DELETE", `/resource-servers/${id}`);
      return response.ok() || response.status() === 404;
    } catch (error) {
      console.warn(`Cleanup skipped for resource server ${id}: ${String(error)}`);
      return false;
    }
  }
}
