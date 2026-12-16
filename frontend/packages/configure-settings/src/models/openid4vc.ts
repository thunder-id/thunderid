// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * The `openid4vc` server-config section: the European Digital Identity settings. In a stored layer a
 * subsection left out keeps deployment.yaml's value; a subsection written replaces it whole.
 *
 * @public
 */
export interface OpenID4VCValue {
  walletProviders?: {trustedCertificates: string[]};
  keyAttestation?: {
    requiredFor: string[];
    keyStorage: string[];
    userAuthentication: string[];
    maxAgeSeconds: number;
  };
  preAuthorizedCode?: {
    codeTtlSeconds: number;
    txCodeRequired: boolean;
    txCodeLength: number;
    txCodeMaxAttempts: number;
    txCodeDelivery?: TxCodeDeliveryValue;
  };
  statusList?: {enabled: boolean; ttlSeconds: number; minValiditySeconds: number};
  registrationCertificates?: RegistrationCertificatesValue;
  conformance?: {defaultProfile: ConformanceDefault};
}

/** The profile credentials follow when they name none. */
export type ConformanceDefault = 'openid' | 'haip' | 'eudi';

/** The issuer's registration certificate (EUDI WRPRC). */
export interface RegistrationCertificatesValue {
  /** The issuer's registration certificate, a compact JWT, published in the credential issuer metadata. */
  issuerCertificate: string;
}

/** A channel that sends transaction codes; an empty sender turns it off. */
export interface TxCodeChannelValue {
  senderId: string;
  userAttribute: string;
  templateHandle: string;
}

/** How users receive the transaction code (PIN) of pre-authorized offers. */
export interface TxCodeDeliveryValue {
  /** The default channel: `response` returns the PIN to the issuer backend; `sms` and `email` send it. */
  channel: TxCodeChannel;
  sms: TxCodeChannelValue;
  email: TxCodeChannelValue;
  requireVerifiedRecipient: boolean;
}

/** The channels of a transaction code. */
export type TxCodeChannel = 'response' | 'sms' | 'email';

/**
 * The form state of the VC settings tab: lists as text, numbers as text, so a field holds what the admin typed.
 *
 * @public
 */
export interface OpenID4VCDraft {
  certificates: string;
  requiredFor: string;
  keyStorage: string;
  userAuthentication: string;
  keyAttestationMaxAge: string;
  codeTtl: string;
  txCodeRequired: boolean;
  txCodeLength: string;
  txCodeMaxAttempts: string;
  txCodeChannel: TxCodeChannel;
  smsSenderId: string;
  smsUserAttribute: string;
  smsTemplateHandle: string;
  emailSenderId: string;
  emailUserAttribute: string;
  emailTemplateHandle: string;
  requireVerifiedRecipient: boolean;
  statusListEnabled: boolean;
  statusListTtl: string;
  statusListMinValidity: string;
  issuerRegistrationCertificate: string;
  defaultConformance: ConformanceDefault;
}

export type OpenID4VCDraftErrors = Partial<Record<keyof OpenID4VCDraft, string>>;

const MAX_SECONDS = 30 * 24 * 3600;
const MAX_CODE_TTL_SECONDS = 24 * 3600;
const CERT_END = '-----END CERTIFICATE-----';

/** Splits PEM text into certificates, keeping each block whole. */
export function splitCertificates(text: string): string[] {
  const out: string[] = [];
  let rest = text.trim();
  while (rest.length > 0) {
    const end = rest.indexOf(CERT_END);
    if (end < 0) {
      out.push(rest.trim());
      break;
    }
    out.push(rest.slice(0, end + CERT_END.length).trim());
    rest = rest.slice(end + CERT_END.length).trim();
  }
  return out.filter((c) => c.length > 0);
}

const splitList = (text: string): string[] =>
  text
    .split(/[\s,]+/)
    .map((v) => v.trim())
    .filter((v) => v.length > 0);

const asChannel = (value: string | undefined): TxCodeChannel =>
  value === 'sms' || value === 'email' ? value : 'response';

const asConformance = (value: string | undefined): ConformanceDefault =>
  value === 'haip' || value === 'eudi' ? value : 'openid';

const nonEmptyOr = (value: string | undefined, fallback: string): string =>
  value !== undefined && value !== '' ? value : fallback;

const positiveOr = (value: number | undefined, fallback: number): number =>
  value !== undefined && value > 0 ? value : fallback;

/** Builds the form state from the section's effective value. */
export function toOpenID4VCDraft(merged: OpenID4VCValue | undefined): OpenID4VCDraft {
  return {
    certificates: (merged?.walletProviders?.trustedCertificates ?? []).map((c) => c.trim()).join('\n'),
    requiredFor: (merged?.keyAttestation?.requiredFor ?? []).join(', '),
    keyStorage: (merged?.keyAttestation?.keyStorage ?? []).join(', '),
    userAuthentication: (merged?.keyAttestation?.userAuthentication ?? []).join(', '),
    keyAttestationMaxAge: String(merged?.keyAttestation?.maxAgeSeconds ?? 0),
    codeTtl: String(merged?.preAuthorizedCode?.codeTtlSeconds ?? 300),
    txCodeRequired: merged?.preAuthorizedCode?.txCodeRequired ?? false,
    txCodeLength: String(positiveOr(merged?.preAuthorizedCode?.txCodeLength, 6)),
    txCodeMaxAttempts: String(positiveOr(merged?.preAuthorizedCode?.txCodeMaxAttempts, 3)),
    txCodeChannel: asChannel(merged?.preAuthorizedCode?.txCodeDelivery?.channel),
    smsSenderId: merged?.preAuthorizedCode?.txCodeDelivery?.sms?.senderId ?? '',
    smsUserAttribute: nonEmptyOr(merged?.preAuthorizedCode?.txCodeDelivery?.sms?.userAttribute, 'mobile_number'),
    smsTemplateHandle: merged?.preAuthorizedCode?.txCodeDelivery?.sms?.templateHandle ?? '',
    emailSenderId: merged?.preAuthorizedCode?.txCodeDelivery?.email?.senderId ?? '',
    emailUserAttribute: nonEmptyOr(merged?.preAuthorizedCode?.txCodeDelivery?.email?.userAttribute, 'email'),
    emailTemplateHandle: merged?.preAuthorizedCode?.txCodeDelivery?.email?.templateHandle ?? '',
    requireVerifiedRecipient: merged?.preAuthorizedCode?.txCodeDelivery?.requireVerifiedRecipient ?? false,
    statusListEnabled: merged?.statusList?.enabled ?? false,
    statusListTtl: String(merged?.statusList?.ttlSeconds ?? 300),
    statusListMinValidity: String(merged?.statusList?.minValiditySeconds ?? 86400),
    issuerRegistrationCertificate: merged?.registrationCertificates?.issuerCertificate ?? '',
    // OpenID is the base profile: with none set, the server follows its startup HAIP setting, which a page showing a
    // profile cannot name, so the form starts from OpenID.
    defaultConformance: asConformance(merged?.conformance?.defaultProfile),
  };
}

const integerIn = (text: string, min: number, max: number): boolean =>
  /^\d+$/.test(text.trim()) && Number(text) >= min && Number(text) <= max;

/**
 * Checks the form against the server's bounds. The keys of the result name the fields in error, with
 * an i18n key under `settings:openid4vc.` for each.
 */
export function validateOpenID4VCDraft(draft: OpenID4VCDraft): OpenID4VCDraftErrors {
  const errors: OpenID4VCDraftErrors = {};
  const seconds = (field: keyof OpenID4VCDraft, min = 0): void => {
    if (!integerIn(String(draft[field]), min, MAX_SECONDS)) {
      errors[field] = 'errors.seconds';
    }
  };
  seconds('keyAttestationMaxAge');
  if (!integerIn(String(draft.codeTtl), 0, MAX_CODE_TTL_SECONDS)) {
    errors.codeTtl = 'errors.codeTtl';
  }
  seconds('statusListTtl', draft.statusListEnabled ? 1 : 0);
  seconds('statusListMinValidity');
  if (!integerIn(draft.txCodeLength, 4, 12)) {
    errors.txCodeLength = 'errors.txCodeLength';
  }
  if (!integerIn(draft.txCodeMaxAttempts, 1, 10)) {
    errors.txCodeMaxAttempts = 'errors.txCodeMaxAttempts';
  }
  if (draft.txCodeChannel === 'sms' && draft.smsSenderId.trim() === '') {
    errors.smsSenderId = 'errors.senderRequired';
  }
  if (draft.txCodeChannel === 'email' && draft.emailSenderId.trim() === '') {
    errors.emailSenderId = 'errors.senderRequired';
  }
  const identifiers: (keyof OpenID4VCDraft)[] = [
    'smsSenderId',
    'smsUserAttribute',
    'smsTemplateHandle',
    'emailSenderId',
    'emailUserAttribute',
    'emailTemplateHandle',
  ];
  for (const field of identifiers) {
    const value = String(draft[field]);
    if (!errors[field] && (value.length > 128 || /\s/.test(value))) {
      errors[field] = 'errors.identifier';
    }
  }
  const certificates = splitCertificates(draft.certificates);
  if (certificates.length > 64) {
    errors.certificates = 'errors.tooManyCertificates';
  }
  if (splitList(draft.requiredFor).length > 0 && certificates.length === 0) {
    errors.requiredFor = 'errors.requiredWithoutProvider';
  }
  const issuerCertificate = draft.issuerRegistrationCertificate.trim();
  if (issuerCertificate !== '' && !/^[\w-]+\.[\w-]+\.[\w-]+$/.test(issuerCertificate)) {
    errors.issuerRegistrationCertificate = 'errors.notJwt';
  }
  return errors;
}

/** Builds the writable value to save: every subsection, from the form. */
export function buildOpenID4VCPayload(draft: OpenID4VCDraft): OpenID4VCValue {
  return {
    walletProviders: {trustedCertificates: splitCertificates(draft.certificates)},
    keyAttestation: {
      requiredFor: splitList(draft.requiredFor),
      keyStorage: splitList(draft.keyStorage),
      userAuthentication: splitList(draft.userAuthentication),
      maxAgeSeconds: Number(draft.keyAttestationMaxAge),
    },
    preAuthorizedCode: {
      codeTtlSeconds: Number(draft.codeTtl),
      txCodeRequired: draft.txCodeRequired,
      txCodeLength: Number(draft.txCodeLength),
      txCodeMaxAttempts: Number(draft.txCodeMaxAttempts),
      txCodeDelivery: {
        channel: draft.txCodeChannel,
        sms: {
          senderId: draft.smsSenderId.trim(),
          userAttribute: draft.smsUserAttribute.trim(),
          templateHandle: draft.smsTemplateHandle.trim(),
        },
        email: {
          senderId: draft.emailSenderId.trim(),
          userAttribute: draft.emailUserAttribute.trim(),
          templateHandle: draft.emailTemplateHandle.trim(),
        },
        requireVerifiedRecipient: draft.requireVerifiedRecipient,
      },
    },
    statusList: {
      enabled: draft.statusListEnabled,
      ttlSeconds: Number(draft.statusListTtl),
      minValiditySeconds: Number(draft.statusListMinValidity),
    },
    registrationCertificates: {issuerCertificate: draft.issuerRegistrationCertificate.trim()},
    conformance: {defaultProfile: draft.defaultConformance},
  };
}

/** A credential issued over OpenID4VCI, with its status. */
export interface IssuedCredential {
  id: string;
  listId: string;
  userId: string;
  credentialConfigurationId: string;
  status: 'valid' | 'invalid' | 'suspended';
  issuedAt: string;
  updatedAt: string;
  expiresAt: string;
}

/**
 * The blocks of the VC settings a project may set for itself. The status list is one per issuer, so
 * it stays the deployment's.
 *
 * @public
 */
export type OpenID4VCProjectBlock =
  | 'walletProviders'
  | 'keyAttestation'
  | 'preAuthorizedCode'
  | 'registrationCertificates'
  | 'conformance';

/** The blocks a project may set, in page order. */
export const OPENID4VC_PROJECT_BLOCKS: OpenID4VCProjectBlock[] = [
  'walletProviders',
  'keyAttestation',
  'preAuthorizedCode',
  'registrationCertificates',
  'conformance',
];

/** Which blocks a project sets, read from its settings record. */
export type OpenID4VCOverrides = Record<OpenID4VCProjectBlock, boolean>;

/** The blocks a settings record sets; every block is off without one. */
export function overridesFrom(settings: OpenID4VCValue | undefined): OpenID4VCOverrides {
  return {
    walletProviders: Boolean(settings?.walletProviders),
    keyAttestation: Boolean(settings?.keyAttestation),
    preAuthorizedCode: Boolean(settings?.preAuthorizedCode),
    registrationCertificates: Boolean(settings?.registrationCertificates),
    conformance: Boolean(settings?.conformance),
  };
}

/** Lays a project's blocks over the general settings, as the server does. */
export function layProject(general: OpenID4VCValue | undefined, project: OpenID4VCValue | undefined): OpenID4VCValue {
  const merged: OpenID4VCValue = {...general};
  for (const block of OPENID4VC_PROJECT_BLOCKS) {
    if (project?.[block]) {
      (merged as Record<string, unknown>)[block] = project[block];
    }
  }
  return merged;
}

/** Builds a project's profile from the form: only the blocks it sets. */
export function buildProjectPayload(draft: OpenID4VCDraft, overrides: OpenID4VCOverrides): OpenID4VCValue {
  const full: OpenID4VCValue = buildOpenID4VCPayload(draft);
  const payload: OpenID4VCValue = {};
  for (const block of OPENID4VC_PROJECT_BLOCKS) {
    if (overrides[block]) {
      (payload as Record<string, unknown>)[block] = full[block];
    }
  }
  return payload;
}
