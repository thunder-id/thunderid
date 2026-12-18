// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Sharing Policies API Helper
 *
 * Thin wrapper over the `sharing-policies` endpoints the shareable resources mount under their own
 * path: applications, roles, resource servers and flows. A user's policies go through `UsersApi`.
 */

import type { APIRequestContext } from "@playwright/test";
import { sendOk } from "../api-request";

/** The terms a granted unit holds one field of the resource on, such as a flow variable or a user's roles. */
export type ApiOverlayRule = {
  editable: boolean;
  value?: string[];
  allowedValues?: string[];
  excludedValues?: string[];
};

/** A sharing policy, as any `{resource}/sharing-policies` endpoint returns it. */
export type ApiSharingPolicy = {
  id: string;
  initiatingOuId: string;
  stage: "share" | "reshare";
  version: number;
  childUnits?:
    | { mode: "all"; excludedOuIds?: string[]; overlayRules?: Record<string, ApiOverlayRule> }
    | {
        mode: "selected";
        units: { ouId: string; reach: string; overlayRules?: Record<string, ApiOverlayRule> }[];
      };
  otherTreeRoots?: { mode: "all"; excludedOuIds?: string[] } | { mode: "selected"; units: { ouId: string }[] };
};

/** A shareable resource's own path, such as `/roles/{id}`, which its sharing policies hang under. */
export type ShareableResourcePath = `/${"applications" | "roles" | "resource-servers" | "flows"}/${string}`;

export class SharingPoliciesApi {
  constructor(private readonly request: APIRequestContext) {}

  /** Record a sharing policy for the resource, issued by the unit that owns it. */
  async share(resource: ShareableResourcePath, policy: Record<string, unknown>): Promise<ApiSharingPolicy> {
    const response = await sendOk(this.request, "POST", `${resource}/sharing-policies`, policy);
    return (await response.json()) as ApiSharingPolicy;
  }

  /** Every sharing policy of the resource. */
  async list(resource: ShareableResourcePath): Promise<ApiSharingPolicy[]> {
    const response = await sendOk(this.request, "GET", `${resource}/sharing-policies?limit=100`);
    const body = (await response.json()) as { policies?: ApiSharingPolicy[] };
    return body.policies ?? [];
  }
}
