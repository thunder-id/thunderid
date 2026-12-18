// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {QueryErrorNotice, SettingsCard, UnsavedChangesBar} from '@thunderid/components';
import {useCapabilitiesContext} from '@thunderid/contexts';
import {getErrorMessage} from '@thunderid/utils';
import {Chip, FormControlLabel, MenuItem, Skeleton, Stack, Switch, TextField, Typography} from '@wso2/oxygen-ui';
import {useCallback, useMemo, useState, type JSX} from 'react';
import {useTranslation} from 'react-i18next';
import IssuedCredentialsCard from './IssuedCredentialsCard';
import useGetSenderConnections, {type SenderConnection} from '../../api/useGetSenderConnections';
import useGetServerConfigSection from '../../api/useGetServerConfigSection';
import useGetTxCodeTemplates, {type TxCodeTemplate} from '../../api/useGetTxCodeTemplates';
import {useGetOpenID4VCSettings, useSaveOpenID4VCSettings} from '../../api/useOpenID4VCSettings';
import useUpdateServerConfigSection from '../../api/useUpdateServerConfigSection';
import SettingsQueryKeys from '../../constants/settings-query-keys';
import {
  buildOpenID4VCPayload,
  buildProjectPayload,
  layProject,
  splitCertificates,
  toOpenID4VCDraft,
  validateOpenID4VCDraft,
  type ConformanceDefault,
  type OpenID4VCDraft,
  type OpenID4VCOverrides,
  type OpenID4VCProjectBlock,
  type OpenID4VCValue,
  type TxCodeChannel,
} from '../../models/openid4vc';
import SectionLockNotice from '../common/SectionLockNotice';

/** English text of each validation error, keyed as `validateOpenID4VCDraft` returns it. */
const ERROR_TEXT: Record<string, string> = {
  'errors.seconds': 'A whole number of seconds, at most 30 days.',
  'errors.txCodeLength': 'Between 4 and 12 characters.',
  'errors.txCodeMaxAttempts': 'Between 1 and 10.',
  'errors.tooManyCertificates': 'At most 64 certificates.',
  'errors.requiredWithoutProvider': 'Trust at least one wallet provider to require key attestations.',
  'errors.senderRequired': 'Choose the sender of this channel, or another channel.',
  'errors.identifier': 'At most 128 characters, without spaces.',
  'errors.notJwt': 'Expected a compact JWT (three dot-separated parts).',
};

/** The block of the settings each form field belongs to. */
const FIELD_BLOCK: Record<keyof OpenID4VCDraft, OpenID4VCProjectBlock | 'statusList'> = {
  certificates: 'walletProviders',
  requiredFor: 'keyAttestation',
  keyStorage: 'keyAttestation',
  userAuthentication: 'keyAttestation',
  keyAttestationMaxAge: 'keyAttestation',
  codeTtl: 'preAuthorizedCode',
  txCodeRequired: 'preAuthorizedCode',
  txCodeLength: 'preAuthorizedCode',
  txCodeMaxAttempts: 'preAuthorizedCode',
  txCodeChannel: 'preAuthorizedCode',
  smsSenderId: 'preAuthorizedCode',
  smsUserAttribute: 'preAuthorizedCode',
  smsTemplateHandle: 'preAuthorizedCode',
  emailSenderId: 'preAuthorizedCode',
  emailUserAttribute: 'preAuthorizedCode',
  emailTemplateHandle: 'preAuthorizedCode',
  requireVerifiedRecipient: 'preAuthorizedCode',
  statusListEnabled: 'statusList',
  statusListTtl: 'statusList',
  statusListMinValidity: 'statusList',
  issuerRegistrationCertificate: 'registrationCertificates',
  defaultConformance: 'conformance',
};

/** What each default profile means, in English until a locale provides it. */
const CONFORMANCE_DEFAULT_HINTS: Record<string, string> = {
  openid: 'OpenID4VCI as specified, without the HAIP restrictions.',
  haip: 'OpenID4VC HAIP 1.0: DPoP-bound tokens at issuance.',
  eudi: 'HAIP, plus a key attestation and a status list entry on every credential issued.',
};

/** The project page edits every block it may set, so a save writes them all. */
const ALL_PROJECT_BLOCKS: OpenID4VCOverrides = {
  walletProviders: true,
  keyAttestation: true,
  preAuthorizedCode: true,
  registrationCertificates: true,
  conformance: true,
};

/**
 * Props of {@link OpenID4VCSection}.
 *
 * @public
 */
export interface OpenID4VCSectionProps {
  /**
   * The project whose own VC settings the page edits. Without it, the page edits the general
   * settings of the deployment.
   */
  projectId?: string;
}

/**
 * The *VC Settings* tab: the OpenID for verifiable credentials settings of the `openid4vc` section. It sets the wallet
 * providers the server trusts for wallet and key attestations, which credentials need a key attestation,
 * the transaction code (PIN) of pre-authorized offers, and the status lists of issued
 * credentials. A change applies without a restart. Below, an issuer revokes or suspends a user's credentials.
 *
 * The tab is read-only when a declarative resource sets the section, and for an admin who may not
 * update server configuration.
 *
 * With a project, the page edits that project's VC settings instead: each block either follows the
 * general settings, shown read-only, or is set for the project. The status list stays the deployment's.
 *
 * @param props - The project, if any
 * @returns The rendered tab
 *
 * @public
 */
export default function OpenID4VCSection({projectId}: OpenID4VCSectionProps = {}): JSX.Element {
  const {t} = useTranslation();
  const {data, error, refetch} = useGetServerConfigSection<OpenID4VCValue>(SettingsQueryKeys.OPENID4VC);
  const update = useUpdateServerConfigSection<OpenID4VCValue>(
    SettingsQueryKeys.OPENID4VC,
    t('settings:openid4vc.save.success', 'Verifiable credential settings updated.'),
  );
  const settingsQuery = useGetOpenID4VCSettings(projectId);
  const saveSettings = useSaveOpenID4VCSettings(
    t('settings:openid4vc.project.save.success', "The project's settings are updated."),
  );
  const forProject = Boolean(projectId);
  const stored = settingsQuery.data ?? null;
  const {can, isLoading: capabilitiesLoading, error: capabilitiesError} = useCapabilitiesContext();
  const smsSenders = useGetSenderConnections('sms-provider');
  const emailSenders = useGetSenderConnections('email-provider');
  const smsTemplates = useGetTxCodeTemplates('sms');
  const emailTemplates = useGetTxCodeTemplates('email');
  const declarative: boolean = !forProject && Object.keys(data?.readOnly ?? {}).length > 0;
  const readOnly: boolean = forProject
    ? Boolean(stored?.isReadOnly) || !can('openid4vcsettings', stored ? 'update' : 'create')
    : declarative || !can('serverconfig', 'update');
  // A server that takes no server-config changes (a data plane) shows the tab read-only, and says why.
  const controlPlaneOnly: boolean =
    !forProject && !declarative && !capabilitiesLoading && !capabilitiesError && !can('serverconfig', 'update');
  const pending: boolean = forProject ? saveSettings.isPending : update.isPending;
  const disabled: boolean = readOnly || pending;

  const saved: OpenID4VCDraft = useMemo(
    () => toOpenID4VCDraft(forProject ? layProject(data?.merged, stored?.settings) : data?.merged),
    [data, forProject, stored],
  );
  // The admin's edits over the saved values; a save or a reset drops them.
  const [edits, setEdits] = useState<Partial<OpenID4VCDraft>>({});
  const draft: OpenID4VCDraft = {...saved, ...edits};
  const dirty: boolean = JSON.stringify(draft) !== JSON.stringify(saved);
  // The status list is the deployment's in every project; every other block is the project's to edit.
  const off = (field: keyof OpenID4VCDraft): boolean => {
    const block = FIELD_BLOCK[field];
    return disabled || (forProject && block === 'statusList');
  };
  const resetEdits = (): void => {
    setEdits({});
  };
  const errors = validateOpenID4VCDraft(draft);
  const hasErrors: boolean = Object.keys(errors).length > 0;

  const tForErrors = useCallback(
    (key: string, options?: Record<string, unknown>): string =>
      t(key.includes(':') ? key : `settings:openid4vc.${key}`, options),
    [t],
  );
  const errorText = (field: keyof OpenID4VCDraft): string | undefined => {
    const key: string | undefined = errors[field];
    return key ? t(`settings:openid4vc.${key}`, ERROR_TEXT[key] ?? key) : undefined;
  };

  const set = <K extends keyof OpenID4VCDraft>(field: K, value: OpenID4VCDraft[K]): void => {
    if (update.isError) {
      update.reset();
    }
    if (saveSettings.isError) {
      saveSettings.reset();
    }
    setEdits((current) => ({...current, [field]: value}));
  };

  const text = (field: keyof OpenID4VCDraft, label: string, hint: string, testId: string): JSX.Element => (
    <TextField
      label={label}
      value={draft[field] as string}
      onChange={(e) => set(field, e.target.value as never)}
      disabled={off(field)}
      error={Boolean(errors[field])}
      helperText={errorText(field) ?? hint}
      size="small"
      fullWidth
      slotProps={{htmlInput: {'data-testid': testId}}}
    />
  );

  // A sender picked from the providers under Connections; typed by id when the list cannot be read.
  const sender = (
    field: 'smsSenderId' | 'emailSenderId',
    label: string,
    senders: SenderConnection[] | undefined,
    testId: string,
  ): JSX.Element => {
    const hint = t(
      'settings:openid4vc.preAuthorizedCode.senderHint',
      'A provider under Connections. Leave empty to turn this channel off.',
    );
    if (!senders) {
      return text(field, label, hint, testId);
    }
    const current: string = draft[field];
    const options: SenderConnection[] =
      current && !senders.some((s) => s.id === current) ? [...senders, {id: current, name: current}] : senders;
    return (
      <TextField
        select
        label={label}
        value={current}
        onChange={(e) => set(field, e.target.value)}
        disabled={off(field)}
        error={Boolean(errors[field])}
        helperText={errorText(field) ?? hint}
        size="small"
        fullWidth
        // The empty choice is a real one (channel off, built-in text): show it and keep the label raised.
        slotProps={{select: {displayEmpty: true}, inputLabel: {shrink: true}, htmlInput: {'data-testid': testId}}}
      >
        <MenuItem value="">{t('settings:openid4vc.preAuthorizedCode.noSender', 'None (channel off)')}</MenuItem>
        {options.map((s) => (
          <MenuItem key={s.id} value={s.id}>
            {s.name}
          </MenuItem>
        ))}
      </TextField>
    );
  };

  // A template picked from Notification templates; typed by handle when the list cannot be read.
  const template = (
    field: 'smsTemplateHandle' | 'emailTemplateHandle',
    label: string,
    templates: TxCodeTemplate[] | undefined,
    testId: string,
  ): JSX.Element => {
    const hint = t(
      'settings:openid4vc.preAuthorizedCode.templateHint',
      'Edit its text under Notification templates. It receives code, expiresInMinutes and credentialIssuer.',
    );
    if (!templates) {
      return text(field, label, hint, testId);
    }
    const current: string = draft[field];
    const options: TxCodeTemplate[] =
      current && !templates.some((tp) => tp.handle === current)
        ? [...templates, {handle: current, displayName: current}]
        : templates;
    return (
      <TextField
        select
        label={label}
        value={current}
        onChange={(e) => set(field, e.target.value)}
        disabled={off(field)}
        error={Boolean(errors[field])}
        helperText={errorText(field) ?? hint}
        size="small"
        fullWidth
        // The empty choice is a real one (channel off, built-in text): show it and keep the label raised.
        slotProps={{select: {displayEmpty: true}, inputLabel: {shrink: true}, htmlInput: {'data-testid': testId}}}
      >
        <MenuItem value="">{t('settings:openid4vc.preAuthorizedCode.noTemplate', 'Built-in text (English)')}</MenuItem>
        {options.map((tp) => (
          <MenuItem key={tp.handle} value={tp.handle}>
            {tp.displayName} ({tp.handle})
          </MenuItem>
        ))}
      </TextField>
    );
  };

  const mutationError: Error | null = forProject ? saveSettings.error : update.error;
  const saveError: string | undefined = mutationError
    ? getErrorMessage(mutationError, tForErrors, 'save.error', 'Failed to update the settings.')
    : undefined;

  if (!data || (forProject && settingsQuery.isLoading)) {
    const loadError: Error | null = error ?? (forProject ? settingsQuery.error : null);
    return loadError ? (
      <QueryErrorNotice
        error={loadError}
        t={tForErrors}
        variant="inline"
        fallbackKey="settings:openid4vc.load.error"
        fallbackDefaultValue="Failed to load the settings."
        onRetry={() => {
          void refetch();
          if (forProject) {
            void settingsQuery.refetch();
          }
        }}
      />
    ) : (
      <Stack spacing={2}>
        <Skeleton variant="rounded" height={160} />
        <Skeleton variant="rounded" height={160} />
      </Stack>
    );
  }

  const certificateCount: number = splitCertificates(draft.certificates).length;

  return (
    <Stack spacing={3}>
      {declarative && <SectionLockNotice section={SettingsQueryKeys.OPENID4VC} />}
      {controlPlaneOnly && <SectionLockNotice section={SettingsQueryKeys.OPENID4VC} reason="controlPlane" />}

      <SettingsCard
        title={t('settings:openid4vc.walletProviders.title', 'Trusted wallet providers')}
        description={t(
          'settings:openid4vc.walletProviders.description',
          'Certificates of the wallet providers whose wallet attestations (attest_jwt_client_auth) and key attestations are accepted, such as a member state wallet provider. Paste one or more PEM certificates.',
        )}
      >
        <Stack spacing={1}>
          <TextField
            label={t('settings:openid4vc.walletProviders.certificates', 'Certificates (PEM)')}
            value={draft.certificates}
            onChange={(e) => set('certificates', e.target.value)}
            disabled={off('certificates')}
            error={Boolean(errors.certificates)}
            helperText={errorText('certificates')}
            multiline
            minRows={4}
            maxRows={14}
            fullWidth
            slotProps={{
              input: {sx: {fontFamily: 'monospace', fontSize: '0.75rem'}},
              htmlInput: {'data-testid': 'openid4vc-certificates'},
            }}
          />
          <Typography variant="caption" color="text.secondary">
            {t('settings:openid4vc.walletProviders.count', '{{count}} certificate(s)', {count: certificateCount})}
          </Typography>
        </Stack>
      </SettingsCard>

      <SettingsCard
        title={t('settings:openid4vc.registration.title', 'Registration certificates')}
        description={t(
          'settings:openid4vc.registration.description',
          'The registration certificate (EUDI WRPRC) says what this issuer is registered for. It is published in the credential issuer metadata for wallets to check.',
        )}
      >
        <Stack spacing={2}>
          <TextField
            label={t('settings:openid4vc.registration.issuer', 'Issuer registration certificate (JWT)')}
            value={draft.issuerRegistrationCertificate}
            onChange={(e) => set('issuerRegistrationCertificate', e.target.value)}
            disabled={off('issuerRegistrationCertificate')}
            error={Boolean(errors.issuerRegistrationCertificate)}
            helperText={
              errorText('issuerRegistrationCertificate') ??
              t(
                'settings:openid4vc.registration.issuerHint',
                'Published in the credential issuer metadata. It must list every credential this issuer offers.',
              )
            }
            multiline
            minRows={2}
            maxRows={8}
            fullWidth
            slotProps={{
              input: {sx: {fontFamily: 'monospace', fontSize: '0.75rem'}},
              htmlInput: {'data-testid': 'openid4vc-issuer-registration'},
            }}
          />
        </Stack>
      </SettingsCard>

      <SettingsCard
        title={t('settings:openid4vc.keyAttestation.title', 'Key attestation')}
        description={t(
          'settings:openid4vc.keyAttestation.description',
          'Require wallets to prove that holder keys sit in certified secure hardware before a credential is issued (HAIP).',
        )}
      >
        <Stack spacing={2}>
          {text(
            'requiredFor',
            t('settings:openid4vc.keyAttestation.requiredFor', 'Required for'),
            t(
              'settings:openid4vc.keyAttestation.requiredForHint',
              'Credential configuration handles, comma separated. * requires it for all. Empty: optional.',
            ),
            'openid4vc-required-for',
          )}
          {text(
            'keyStorage',
            t('settings:openid4vc.keyAttestation.keyStorage', 'Accepted key storage levels'),
            t('settings:openid4vc.keyAttestation.keyStorageHint', 'Such as iso_18045_high. Empty accepts any level.'),
            'openid4vc-key-storage',
          )}
          {text(
            'userAuthentication',
            t('settings:openid4vc.keyAttestation.userAuthentication', 'Accepted user authentication levels'),
            t('settings:openid4vc.keyAttestation.userAuthenticationHint', 'Empty accepts any level.'),
            'openid4vc-user-authentication',
          )}
          {text(
            'keyAttestationMaxAge',
            t('settings:openid4vc.keyAttestation.maxAge', 'Maximum age (seconds)'),
            t('settings:openid4vc.keyAttestation.maxAgeHint', '0: no limit.'),
            'openid4vc-key-attestation-max-age',
          )}
        </Stack>
      </SettingsCard>

      <SettingsCard
        title={t('settings:openid4vc.preAuthorizedCode.title', 'Pre-authorized offers and PIN')}
        description={t(
          'settings:openid4vc.preAuthorizedCode.description',
          'Credential offers an issuer backend creates for a user it has already identified. The PIN (transaction code) protects an offer seen or intercepted by someone else: the user types it in the wallet. OpenID4VCI recommends sending it over another channel than the offer.',
        )}
      >
        <Stack spacing={2}>
          <FormControlLabel
            control={
              <Switch
                checked={draft.txCodeRequired}
                onChange={(e) => set('txCodeRequired', e.target.checked)}
                disabled={off('txCodeRequired')}
              />
            }
            label={t('settings:openid4vc.preAuthorizedCode.txCodeRequired', 'Always require a PIN')}
          />
          <Typography variant="body2" color="text.secondary">
            {draft.txCodeRequired
              ? t(
                  'settings:openid4vc.preAuthorizedCode.txCodeRequiredOn',
                  'Every offer has a PIN, whatever the backend asks.',
                )
              : t(
                  'settings:openid4vc.preAuthorizedCode.txCodeRequiredOff',
                  'Each offer decides: the backend asks for a PIN (tx_code) when it creates the offer.',
                )}
          </Typography>
          <TextField
            select
            label={t('settings:openid4vc.preAuthorizedCode.txCodeChannel', 'How the user receives the PIN')}
            value={draft.txCodeChannel}
            onChange={(e) => set('txCodeChannel', e.target.value as TxCodeChannel)}
            disabled={off('txCodeChannel')}
            helperText={
              draft.txCodeChannel === 'response'
                ? t(
                    'settings:openid4vc.preAuthorizedCode.txCodeChannelResponseHint',
                    'The PIN is returned to the backend, which shows it on screen or sends it. An offer may still ask for SMS or email.',
                  )
                : t(
                    'settings:openid4vc.preAuthorizedCode.txCodeChannelSentHint',
                    'The server sends the PIN to the address in the user stored and never returns it to the backend. An offer may pick the other channel, not the screen.',
                  )
            }
            size="small"
            fullWidth
            slotProps={{htmlInput: {'data-testid': 'openid4vc-tx-code-channel'}}}
          >
            <MenuItem value="response">
              {t('settings:openid4vc.preAuthorizedCode.channel.response', 'Shown on screen (kiosk mode)')}
            </MenuItem>
            <MenuItem value="sms">{t('settings:openid4vc.preAuthorizedCode.channel.sms', 'Sent by SMS')}</MenuItem>
            <MenuItem value="email">
              {t('settings:openid4vc.preAuthorizedCode.channel.email', 'Sent by email')}
            </MenuItem>
          </TextField>
          <Typography variant="subtitle2">
            {t('settings:openid4vc.preAuthorizedCode.smsChannel', 'SMS channel')}
          </Typography>
          {sender(
            'smsSenderId',
            t('settings:openid4vc.preAuthorizedCode.smsSender', 'SMS provider'),
            smsSenders.data,
            'openid4vc-sms-sender',
          )}
          {text(
            'smsUserAttribute',
            t('settings:openid4vc.preAuthorizedCode.smsUserAttribute', 'User attribute holding the phone number'),
            t(
              'settings:openid4vc.preAuthorizedCode.userAttributeHint',
              'Read from the user stored, never from the request.',
            ),
            'openid4vc-sms-user-attribute',
          )}
          {template(
            'smsTemplateHandle',
            t('settings:openid4vc.preAuthorizedCode.smsTemplate', 'SMS template'),
            smsTemplates.data,
            'openid4vc-sms-template',
          )}
          <Typography variant="subtitle2">
            {t('settings:openid4vc.preAuthorizedCode.emailChannel', 'Email channel')}
          </Typography>
          {sender(
            'emailSenderId',
            t('settings:openid4vc.preAuthorizedCode.emailSender', 'Email provider'),
            emailSenders.data,
            'openid4vc-email-sender',
          )}
          {text(
            'emailUserAttribute',
            t('settings:openid4vc.preAuthorizedCode.emailUserAttribute', 'User attribute holding the email address'),
            t(
              'settings:openid4vc.preAuthorizedCode.userAttributeHint',
              'Read from the user stored, never from the request.',
            ),
            'openid4vc-email-user-attribute',
          )}
          {template(
            'emailTemplateHandle',
            t('settings:openid4vc.preAuthorizedCode.emailTemplate', 'Email template'),
            emailTemplates.data,
            'openid4vc-email-template',
          )}
          <FormControlLabel
            control={
              <Switch
                checked={draft.requireVerifiedRecipient}
                onChange={(e) => set('requireVerifiedRecipient', e.target.checked)}
                disabled={off('requireVerifiedRecipient')}
              />
            }
            label={t(
              'settings:openid4vc.preAuthorizedCode.requireVerifiedRecipient',
              'Send only to a verified phone number or email address',
            )}
          />
          {text(
            'txCodeLength',
            t('settings:openid4vc.preAuthorizedCode.txCodeLength', 'PIN length'),
            t(
              'settings:openid4vc.preAuthorizedCode.txCodeLengthHint',
              '4 to 12 characters, when the backend sets none.',
            ),
            'openid4vc-tx-code-length',
          )}
          {text(
            'txCodeMaxAttempts',
            t('settings:openid4vc.preAuthorizedCode.txCodeMaxAttempts', 'Wrong PINs allowed'),
            t('settings:openid4vc.preAuthorizedCode.txCodeMaxAttemptsHint', 'The offer is withdrawn after this many.'),
            'openid4vc-tx-code-max-attempts',
          )}
          {text(
            'codeTtl',
            t('settings:openid4vc.preAuthorizedCode.codeTtl', 'Offer lifetime (seconds)'),
            t('settings:openid4vc.preAuthorizedCode.codeTtlHint', 'How long the wallet can redeem the offer.'),
            'openid4vc-code-ttl',
          )}
        </Stack>
      </SettingsCard>

      <SettingsCard
        title={t('settings:openid4vc.conformance.title', 'Default conformance profile')}
        description={t(
          'settings:openid4vc.conformance.description',
          'The norm that credential templates follow when they do not pick one. Each template can still choose its own.',
        )}
      >
        <Stack spacing={2}>
          <TextField
            select
            label={t('settings:openid4vc.conformance.label', 'Default profile')}
            value={draft.defaultConformance}
            onChange={(e) => set('defaultConformance', e.target.value as ConformanceDefault)}
            disabled={off('defaultConformance')}
            helperText={t(
              `settings:openid4vc.conformance.hints.${draft.defaultConformance}`,
              CONFORMANCE_DEFAULT_HINTS[draft.defaultConformance],
            )}
            size="small"
            fullWidth
            slotProps={{htmlInput: {'data-testid': 'openid4vc-default-conformance'}}}
          >
            <MenuItem value="openid">{t('settings:openid4vc.conformance.options.openid', 'OpenID')}</MenuItem>
            <MenuItem value="haip">{t('settings:openid4vc.conformance.options.haip', 'HAIP')}</MenuItem>
            <MenuItem value="eudi">{t('settings:openid4vc.conformance.options.eudi', 'EUDI')}</MenuItem>
          </TextField>
        </Stack>
      </SettingsCard>

      {!forProject && (
        <SettingsCard
          title={t('settings:openid4vc.statusList.title', 'Revocation (status lists)')}
          description={t(
            'settings:openid4vc.statusList.description',
            'Issued credentials reference a Token Status List so the issuer can revoke or suspend them.',
          )}
        >
          <Stack spacing={2}>
            <Stack direction="row" spacing={1} sx={{alignItems: 'center'}}>
              <Typography variant="body2">
                {t('settings:openid4vc.statusList.issuer', 'Issuer status lists')}
              </Typography>
              <Chip
                size="small"
                color={draft.statusListEnabled ? 'success' : 'default'}
                label={
                  draft.statusListEnabled
                    ? t('settings:openid4vc.statusList.on', 'On')
                    : t('settings:openid4vc.statusList.off', 'Off (openid4vci.status_list.enabled in deployment.yaml)')
                }
              />
            </Stack>
            {text(
              'statusListTtl',
              t('settings:openid4vc.statusList.ttl', 'List cache lifetime (seconds)'),
              t(
                'settings:openid4vc.statusList.ttlHint',
                'How long verifiers may cache a list: a revocation shows within it.',
              ),
              'openid4vc-status-list-ttl',
            )}
            {text(
              'statusListMinValidity',
              t('settings:openid4vc.statusList.minValidity', 'Status for credentials valid at least (seconds)'),
              t(
                'settings:openid4vc.statusList.minValidityHint',
                'Credentials valid for less than this carry no status: they expire before a revocation would matter.',
              ),
              'openid4vc-status-list-min-validity',
            )}
          </Stack>
        </SettingsCard>
      )}

      {!forProject && saved.statusListEnabled && <IssuedCredentialsCard />}

      {dirty && !readOnly && (
        <UnsavedChangesBar
          message={t('settings:saveBar.unsavedChanges', 'You have unsaved changes')}
          resetLabel={t('common:actions.reset', 'Reset')}
          saveLabel={t('settings:saveBar.save', 'Save changes')}
          savingLabel={t('common:status.saving', 'Saving...')}
          isSaving={pending}
          saveDisabled={hasErrors}
          resetDisabled={pending}
          error={saveError}
          onReset={resetEdits}
          onSave={() => {
            if (hasErrors) {
              return;
            }
            if (projectId) {
              saveSettings.mutate(
                {
                  projectId,
                  current: stored,
                  settings: buildProjectPayload(draft, ALL_PROJECT_BLOCKS),
                },
                {onSuccess: resetEdits},
              );
            } else {
              update.mutate({data: buildOpenID4VCPayload(draft)}, {onSuccess: resetEdits});
            }
          }}
        />
      )}
    </Stack>
  );
}
