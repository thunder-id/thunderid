// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Query key constants for the settings feature cache management.
 */
const SettingsQueryKeys = {
  /** Base key for all server-config section queries */
  SERVER_CONFIG: 'server-config',
  /** Name segment for the CORS section */
  CORS: 'cors',
  /** Name segment for the CSP section */
  CSP: 'csp',
  /** Name segment for the account-lockout section */
  ACCOUNT_ACCESS: 'accountAccess',
  /** Name segment for the session timeouts section */
  SESSION: 'session',
  /** Name segment for the OpenID for verifiable credentials (openid4vc) section */
  OPENID4VC: 'openid4vc',
  /** Base key of the SMS and email provider lists the VC settings tab picks a sender from */
  SENDER_CONNECTIONS: 'sender-connections',
  /** Base key of the notification templates the PIN can be sent with */
  TX_CODE_TEMPLATES: 'tx-code-templates',
  /** Base key of a project's VC settings */
  OPENID4VC_SETTINGS: 'openid4vc-settings',
} as const;

export default SettingsQueryKeys;
