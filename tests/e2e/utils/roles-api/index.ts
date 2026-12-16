// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Roles API Helper
 *
 * Thin wrapper over the backend `/roles` endpoint for E2E setup, verification and teardown.
 */

import type { APIRequestContext, APIResponse } from "@playwright/test";
import { send, sendOk } from "../api-request";

export type ApiRoleAssignment = {
  id: string;
  type: "user" | "group" | "app" | "agent";
  /** The organization unit the assignment holds in. */
  ouId?: string;
  isReadOnly?: boolean;
};

export type ApiRole = {
  id: string;
  name: string;
  ouId: string;
};

export class RolesApi {
  constructor(private readonly request: APIRequestContext) {}

  /** Create a role in `ouId` with no permissions and the given assignments. */
  async create(name: string, ouId: string, assignments: ApiRoleAssignment[]): Promise<ApiRole> {
    const response = await sendOk(this.request, "POST", "/roles", { name, ouId, permissions: [], assignments });
    return (await response.json()) as ApiRole;
  }

  /** The role's assignments, of every type. */
  async listAssignments(roleId: string): Promise<ApiRoleAssignment[]> {
    const response = await sendOk(this.request, "GET", `/roles/${roleId}/assignments?limit=100`);
    const body = (await response.json()) as { assignments?: ApiRoleAssignment[] };
    return body.assignments ?? [];
  }

  /** Remove assignments the role holds in `ouId`. Returns the response as-is, so a refusal can be checked. */
  async removeAssignments(
    roleId: string,
    ouId: string,
    assignments: Pick<ApiRoleAssignment, "id" | "type">[]
  ): Promise<APIResponse> {
    return send(this.request, "POST", `/roles/${roleId}/assignments/remove`, { ouId, assignments });
  }

  /**
   * Delete by id. A 404 counts as success so retries and double-teardown stay idempotent.
   *
   * Never throws: this is only ever called from test teardown.
   */
  async deleteById(id: string): Promise<boolean> {
    try {
      const response = await send(this.request, "DELETE", `/roles/${id}`);
      return response.ok() || response.status() === 404;
    } catch (error) {
      console.warn(`Cleanup skipped for role ${id}: ${String(error)}`);
      return false;
    }
  }
}
