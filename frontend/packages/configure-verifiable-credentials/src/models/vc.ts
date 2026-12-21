// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/** Whether pre-authorized offers of a credential ask for a PIN; empty follows the server configuration. */
export type TxCodeSetting = '' | 'required' | 'none';

/** The PIN choices, in the order a form lists them. A form never offers the empty (server default) one. */
export const TX_CODE_SETTINGS: Exclude<TxCodeSetting, ''>[] = ['required', 'none'];

/** What a credential configuration with no stored PIN setting shows, and what a new one starts with. */
export const DEFAULT_TX_CODE: Exclude<TxCodeSetting, ''> = 'required';

/** The English text of each PIN choice, used until a locale provides it. */
export const TX_CODE_OPTION_LABELS: Record<string, string> = {
  required: 'PIN required',
  none: 'No PIN',
};

/** A selectively disclosable claim mapped from the user's profile attribute. */
export interface ClaimMapping {
  name: string;
  displayName?: string;
}

/** Wallet-facing display metadata with no admin-facing equivalent (name/description come from the config itself). */
export interface CredentialDisplay {
  locale?: string;
  logoUri?: string;
}

/**
 * An OpenID4VCI credential configuration managed in the console. The handle is
 * the credential_configuration_id and the OAuth scope.
 */
export interface VerifiableCredential {
  id: string;
  handle: string;
  ouId: string;
  ouHandle?: string;
  /** The project this configuration belongs to. */
  projectId?: string;
  name?: string;
  description?: string;
  format: string;
  vct: string;
  claims?: ClaimMapping[];
  display?: CredentialDisplay;
  validitySeconds?: number;
  /** Whether pre-authorized offers of the credential ask for a PIN. */
  txCode?: TxCodeSetting;
  /** Whether offers that skip the wallet sign-in may be created for the credential; absent means true. */
  preAuthorizedEnabled?: boolean;
}

/**
 * Minimal projection returned by the list endpoint — only the fields the
 * management table renders. Use VerifiableCredential for the detail view.
 */
export interface VerifiableCredentialSummary {
  id: string;
  handle: string;
  ouId: string;
  ouHandle?: string;
  /** The project this configuration belongs to. */
  projectId?: string;
  format: string;
  vct: string;
  name?: string;
}

/** The list endpoint returns a plain array of credential configuration summaries. */
export type VCListResponse = VerifiableCredentialSummary[];

/** Response of the issuer-initiated credential offer endpoint. */
export interface CredentialOfferResponse {
  credential_offer: Record<string, unknown>;
  credential_offer_uri: string;
}
