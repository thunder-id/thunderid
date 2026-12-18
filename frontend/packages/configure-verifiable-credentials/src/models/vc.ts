// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * The norm a credential configuration follows. Empty follows the deployment default;
 * haip adds the OpenID4VC High Assurance Interoperability Profile 1.0 to openid, and eudi the European Digital
 * Identity requirements to haip.
 */
export type ConformanceProfile = '' | 'openid' | 'haip' | 'eudi';

/** Whether pre-authorized offers of a credential ask for a PIN; empty follows the verifiable credential settings. */
export type TxCodeSetting = '' | 'required' | 'none';

/** How the PIN reaches the user; empty follows the verifiable credential settings. */
export type TxCodeChannelSetting = '' | 'response' | 'sms' | 'email';

/** The PIN choices, in the order a form lists them. */
export const TX_CODE_SETTINGS: TxCodeSetting[] = ['', 'required', 'none'];

/** The PIN delivery choices, in the order a form lists them. */
export const TX_CODE_CHANNELS: TxCodeChannelSetting[] = ['', 'response', 'sms', 'email'];

/** The English text of each PIN choice, used until a locale provides it. Keyed by value, or "default". */
export const TX_CODE_OPTION_LABELS: Record<string, string> = {
  default: 'Follow default VC settings',
  required: 'Ask for a PIN',
  none: 'No PIN',
};

/** The English text of each PIN delivery choice, used until a locale provides it. Keyed by value, or "default". */
export const TX_CODE_CHANNEL_LABELS: Record<string, string> = {
  default: 'Follow default VC settings',
  response: 'Shown on screen (kiosk mode)',
  sms: 'Sent by SMS',
  email: 'Sent by email',
};

/** The conformance profiles, in the order a form lists them. */
export const CONFORMANCE_PROFILES: ConformanceProfile[] = ['', 'openid', 'haip', 'eudi'];

/** The English text of each conformance option, used until a locale provides it. Keyed by profile, or "default". */
export const CONFORMANCE_OPTION_LABELS: Record<string, string> = {
  default: 'Follow default VC settings',
  openid: 'OpenID',
  haip: 'HAIP',
  eudi: 'EUDI',
};

/** A selectively disclosable claim mapped from the user's profile attribute. */
export interface ClaimMapping {
  name: string;
  displayName?: string;
  /** Display name in further languages, keyed by BCP 47 language tag. */
  localizedDisplayNames?: Record<string, string>;
}

/** The credential's name and description in one further language. */
export interface LocalizedDisplay {
  locale: string;
  name: string;
  description?: string;
}

/** Wallet-facing display metadata with no admin-facing equivalent (name/description come from the config itself). */
export interface CredentialDisplay {
  locale?: string;
  logoUri?: string;
  logoAltText?: string;
  backgroundColor?: string;
  backgroundImageUri?: string;
  textColor?: string;
  localizations?: LocalizedDisplay[];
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
  /** The norm the credential's issuance follows; empty follows the deployment default. */
  conformanceProfile?: ConformanceProfile;
  /** Whether pre-authorized offers of the credential ask for a PIN. */
  txCode?: TxCodeSetting;
  /** How the PIN reaches the user. */
  txCodeChannel?: TxCodeChannelSetting;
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
