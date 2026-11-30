// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/** Request body for creating a presentation definition. */
export interface CreateVerifiablePresentationRequest {
  handle: string;
  /**
   * The organization unit this definition belongs to. A definition in a project leaves it out to be placed in
   * the system organization unit, or names one of the project's.
   */
  ouId?: string;
  /** The project this definition belongs to. Required on the control plane. */
  projectId?: string;
  name?: string;
  description?: string;
  vct: string;
  format?: string;
  mandatoryClaims?: string[];
  optionalClaims?: string[];
  claimValues?: Record<string, string[]>;
  /** IDs of the credential issuer connections to trust, from 1 to 10. */
  trustedIssuers: string[];
}

/** Request body for updating a presentation definition. */
export type UpdateVerifiablePresentationRequest = CreateVerifiablePresentationRequest;
