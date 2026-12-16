// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {ReadOnlyFieldset, SettingsCard, UnsavedChangesBar} from '@thunderid/components';
import {OrganizationUnitTreePicker, useHasMultipleOUs} from '@thunderid/configure-organization-units';
import {useCapabilitiesContext} from '@thunderid/contexts';
import {
  Box,
  Button,
  FormControl,
  FormHelperText,
  FormLabel,
  IconButton,
  InputAdornment,
  MenuItem,
  Select,
  Stack,
  Tab,
  Tabs,
  TextField,
  Tooltip,
  Typography,
} from '@wso2/oxygen-ui';
import {Check, Copy, Plus, Trash2} from '@wso2/oxygen-ui-icons-react';
import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ChangeEvent,
  type JSX,
  type ReactNode,
  type SyntheticEvent,
} from 'react';
import {useTranslation} from 'react-i18next';
import ClaimsEditor from './CredentialClaimsEditor';
import {
  claimRowsToRequest,
  credentialToClaimRows,
  findClaimDisplayErrors,
  findClaimNameErrors,
  hasClaimDisplayErrors,
  type ClaimRow,
} from '../models/credential-claims';
import {
  credentialToDisplayState,
  displayErrorText,
  displayStateToRequest,
  emptyLocalizationRow,
  findDisplayErrors,
  hasDisplayErrors,
  type DisplayError,
  type DisplayFormState,
  type LocalizationRow,
} from '../models/credential-display';
import type {CreateVerifiableCredentialRequest} from '../models/credential-requests';
import {
  CONFORMANCE_OPTION_LABELS,
  CONFORMANCE_PROFILES,
  TX_CODE_CHANNEL_LABELS,
  TX_CODE_CHANNELS,
  TX_CODE_OPTION_LABELS,
  TX_CODE_SETTINGS,
  type ConformanceProfile,
  type TxCodeChannelSetting,
  type TxCodeSetting,
  type VerifiableCredential,
} from '../models/vc';

/** What each conformance profile asks of the issuance of a credential, in English until a locale provides it. */
const CREDENTIAL_CONFORMANCE_HINTS: Record<string, string> = {
  default: 'The credential follows the profile set in VC Settings.',
  openid: 'OpenID4VCI as specified, without the HAIP restrictions.',
  haip: 'OpenID4VC HAIP 1.0: the access token must be DPoP-bound, and the wallet registered as HAIP asks.',
  eudi: 'HAIP, plus a key attestation on every request and a status list entry on every credential.',
};

export interface VerifiableCredentialFormProps {
  initial?: VerifiableCredential;
  /** Name, edited inline in the page header rather than in this form. */
  name: string;
  /** Description, edited inline in the page header rather than in this form. */
  description: string;
  onNameChange: (name: string) => void;
  onDescriptionChange: (description: string) => void;
  submitting: boolean;
  submitLabel: string;
  onSubmit: (data: CreateVerifiableCredentialRequest) => void;
  onDelete?: () => void;
  /** Whether the form is shown without edit controls. */
  readOnly?: boolean;
  /** Resolved message from the last failed save, shown in the unsaved-changes bar. */
  error?: string;
  /** Called to clear a stale save error once the user edits a field or resets the form. */
  onErrorClear?: () => void;
}

interface TabPanelProps {
  children: ReactNode;
  value: number;
  index: number;
  disabled?: boolean;
}

function TabPanel({children, value, index, disabled = false}: TabPanelProps): JSX.Element {
  return (
    <div role="tabpanel" hidden={value !== index}>
      {value === index && (
        <Box sx={{pb: 3}}>
          <ReadOnlyFieldset readOnly={disabled}>{children}</ReadOnlyFieldset>
        </Box>
      )}
    </div>
  );
}

/**
 * Tabbed create/edit form for an OpenID4VCI credential configuration: a General
 * tab (identity, format, display) and a Claims tab (attribute -> display name).
 */
export default function VerifiableCredentialForm({
  initial = undefined,
  name,
  description,
  onNameChange,
  onDescriptionChange,
  submitting,
  submitLabel,
  onSubmit,
  onDelete = undefined,
  readOnly = false,
  error = undefined,
  onErrorClear = undefined,
}: VerifiableCredentialFormProps): JSX.Element {
  const {t} = useTranslation('verifiable-credentials');
  const {can} = useCapabilitiesContext();

  const {hasMultipleOUs, ouList} = useHasMultipleOUs();

  const [tab, setTab] = useState<number>(0);
  const [handle, setHandle] = useState<string>(initial?.handle ?? '');
  const [ouId, setOuId] = useState<string>(initial?.ouId ?? '');
  const [vct, setVct] = useState<string>(initial?.vct ?? '');
  const [format, setFormat] = useState<string>(initial?.format ?? 'dc+sd-jwt');
  const [conformanceProfile, setConformanceProfile] = useState<ConformanceProfile>(initial?.conformanceProfile ?? '');
  const [txCode, setTxCode] = useState<TxCodeSetting>(initial?.txCode ?? '');
  const [txCodeChannel, setTxCodeChannel] = useState<TxCodeChannelSetting>(initial?.txCodeChannel ?? '');
  const [display, setDisplay] = useState<DisplayFormState>(credentialToDisplayState(initial));
  const [claims, setClaims] = useState<ClaimRow[]>(credentialToClaimRows(initial));

  // A save error is stale once the form's data changes.
  const handleOuIdChange = (v: string): void => {
    onErrorClear?.();
    setOuId(v);
  };
  const handleVctChange = (v: string): void => {
    onErrorClear?.();
    setVct(v);
  };
  const handleFormatChange = (v: string): void => {
    onErrorClear?.();
    setFormat(v);
  };
  const handleConformanceProfileChange = (v: ConformanceProfile): void => {
    onErrorClear?.();
    setConformanceProfile(v);
  };
  const handleTxCodeChange = (v: TxCodeSetting): void => {
    onErrorClear?.();
    setTxCode(v);
  };
  const handleTxCodeChannelChange = (v: TxCodeChannelSetting): void => {
    onErrorClear?.();
    setTxCodeChannel(v);
  };
  const handleDisplayChange = (patch: Partial<DisplayFormState>): void => {
    onErrorClear?.();
    setDisplay((current: DisplayFormState): DisplayFormState => ({...current, ...patch}));
  };
  const updateLocalization = (id: string, patch: Partial<LocalizationRow>): void =>
    handleDisplayChange({
      localizations: display.localizations.map(
        (row: LocalizationRow): LocalizationRow => (row.id === id ? {...row, ...patch} : row),
      ),
    });
  const handleClaimsChange = (v: ClaimRow[]): void => {
    onErrorClear?.();
    setClaims(v);
  };

  const configurationId = initial?.id;
  const [copiedField, setCopiedField] = useState<string | null>(null);
  const copyTimeoutRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  useEffect(
    () => () => {
      if (copyTimeoutRef.current) {
        clearTimeout(copyTimeoutRef.current);
      }
    },
    [],
  );
  const handleCopy = useCallback(async (value: string, field: string): Promise<void> => {
    await navigator.clipboard.writeText(value);
    setCopiedField(field);
    if (copyTimeoutRef.current) {
      clearTimeout(copyTimeoutRef.current);
    }
    copyTimeoutRef.current = setTimeout(() => setCopiedField(null), 2000);
  }, []);

  // In a single-OU deployment the sole OU is used implicitly; otherwise the picker drives ouId.
  const effectiveOuId = ouId !== '' ? ouId : !hasMultipleOUs && ouList.length === 1 ? ouList[0].id : '';

  const claimNameErrors = findClaimNameErrors(claims);
  const displayErrors = findDisplayErrors(display);
  const claimDisplayErrors = findClaimDisplayErrors(claims, display.locale);

  const valid =
    handle.trim() !== '' &&
    vct.trim() !== '' &&
    effectiveOuId !== '' &&
    Object.keys(claimNameErrors).length === 0 &&
    !hasDisplayErrors(displayErrors) &&
    !hasClaimDisplayErrors(claimDisplayErrors);

  const buildRequest = (): CreateVerifiableCredentialRequest => {
    return {
      handle: handle.trim(),
      ouId: effectiveOuId,
      name: name.trim() || undefined,
      description: description.trim() || undefined,
      vct: vct.trim(),
      format: format.trim() || undefined,
      conformanceProfile,
      txCode,
      txCodeChannel,
      claims: claimRowsToRequest(claims),
      display: displayStateToRequest(display),
    };
  };

  const snapshot = (req: CreateVerifiableCredentialRequest): string => JSON.stringify(req);
  const initialSnapshot = useMemo(() => {
    return snapshot({
      handle: (initial?.handle ?? '').trim(),
      ouId: initial?.ouId ?? '',
      name: (initial?.name ?? '').trim() || undefined,
      description: (initial?.description ?? '').trim() || undefined,
      vct: (initial?.vct ?? '').trim(),
      format: (initial?.format ?? '').trim() || undefined,
      conformanceProfile: initial?.conformanceProfile ?? '',
      txCode: initial?.txCode ?? '',
      txCodeChannel: initial?.txCodeChannel ?? '',
      claims: claimRowsToRequest(credentialToClaimRows(initial)),
      display: displayStateToRequest(credentialToDisplayState(initial)),
    });
  }, [initial]);
  const dirty = snapshot(buildRequest()) !== initialSnapshot;

  const handleReset = (): void => {
    setHandle(initial?.handle ?? '');
    setOuId(initial?.ouId ?? '');
    onNameChange(initial?.name ?? '');
    onDescriptionChange(initial?.description ?? '');
    setVct(initial?.vct ?? '');
    setFormat(initial?.format ?? 'dc+sd-jwt');
    setConformanceProfile(initial?.conformanceProfile ?? '');
    setTxCode(initial?.txCode ?? '');
    setTxCodeChannel(initial?.txCodeChannel ?? '');
    setDisplay(credentialToDisplayState(initial));
    setClaims(credentialToClaimRows(initial));
    onErrorClear?.();
  };

  const text = (
    id: string,
    label: string,
    value: string,
    setValue: (v: string) => void,
    placeholder?: string,
    required?: boolean,
    helperText?: string,
    fieldError?: DisplayError,
  ): JSX.Element => (
    <TextField
      labelPlacement="top"
      label={label}
      required={required}
      fullWidth
      id={id}
      value={value}
      placeholder={placeholder}
      error={fieldError !== undefined}
      helperText={displayErrorText(t, fieldError) ?? helperText}
      onChange={(e: ChangeEvent<HTMLInputElement>): void => setValue(e.target.value)}
    />
  );

  return (
    <Stack spacing={3}>
      <Tabs
        value={tab}
        onChange={(_e: SyntheticEvent, v: number): void => setTab(v)}
        aria-label={t('form.tabsLabel', 'Issuance profile')}
      >
        <Tab label={t('form.tabs.general')} />
        <Tab label={t('form.tabs.protocolSettings')} />
        <Tab label={t('form.tabs.claims')} />
        {initial?.id && onDelete && can('vc', 'delete') && <Tab label={t('form.tabs.advanced', 'Advanced')} />}
      </Tabs>

      <TabPanel value={tab} index={0}>
        <Stack spacing={3}>
          {configurationId && (
            <SettingsCard title={t('form.quickCopy.title')} description={t('form.quickCopy.description')}>
              <Stack spacing={3}>
                <TextField
                  labelPlacement="top"
                  label={t('form.id.label')}
                  fullWidth
                  id="vc-id"
                  value={configurationId}
                  helperText={t('form.quickCopy.idHint')}
                  sx={{'& input': {fontFamily: 'monospace', fontSize: '0.875rem'}}}
                  slotProps={{
                    input: {
                      readOnly: true,
                      endAdornment: (
                        <InputAdornment position="end">
                          <Tooltip title={copiedField === 'id' ? t('common:actions.copied') : t('form.copyId')}>
                            <IconButton
                              aria-label={t('form.copyId')}
                              edge="end"
                              onClick={(): void => {
                                handleCopy(configurationId, 'id').catch(() => null);
                              }}
                            >
                              {copiedField === 'id' ? <Check size={16} /> : <Copy size={16} />}
                            </IconButton>
                          </Tooltip>
                        </InputAdornment>
                      ),
                    },
                  }}
                />
                <TextField
                  labelPlacement="top"
                  label={t('form.handle.label')}
                  fullWidth
                  id="vc-handle"
                  value={handle}
                  helperText={t('form.handle.hint')}
                  sx={{'& input': {fontFamily: 'monospace', fontSize: '0.875rem'}}}
                  slotProps={{
                    input: {
                      readOnly: true,
                      endAdornment: (
                        <InputAdornment position="end">
                          <Tooltip
                            title={copiedField === 'handle' ? t('common:actions.copied') : t('common:actions.copy')}
                          >
                            <IconButton
                              aria-label={t('common:actions.copy')}
                              edge="end"
                              onClick={(): void => {
                                handleCopy(handle, 'handle').catch(() => null);
                              }}
                            >
                              {copiedField === 'handle' ? <Check size={16} /> : <Copy size={16} />}
                            </IconButton>
                          </Tooltip>
                        </InputAdornment>
                      ),
                    },
                  }}
                />
              </Stack>
            </SettingsCard>
          )}

          <SettingsCard title={t('form.organizationUnit.title')} description={t('form.organizationUnit.description')}>
            <Stack spacing={3}>
              {!initial && hasMultipleOUs && (
                <FormControl fullWidth required>
                  <FormLabel>{t('form.organizationUnit.label')}</FormLabel>
                  <OrganizationUnitTreePicker
                    id="vc-ou-picker"
                    value={effectiveOuId}
                    onChange={handleOuIdChange}
                    maxHeight={320}
                    helperText={t('form.organizationUnit.pickerHint')}
                  />
                </FormControl>
              )}
              {initial && (
                <>
                  <TextField
                    labelPlacement="top"
                    label={t('form.organizationUnit.handleLabel')}
                    id="vc-ou-handle"
                    fullWidth
                    size="small"
                    value={initial.ouHandle ?? '-'}
                    helperText={t('form.organizationUnit.handleHint')}
                    sx={{'& input': {fontFamily: 'monospace', fontSize: '0.875rem'}}}
                    slotProps={{
                      input: {
                        readOnly: true,
                        endAdornment: initial.ouHandle ? (
                          <InputAdornment position="end">
                            <Tooltip
                              title={copiedField === 'ouHandle' ? t('common:actions.copied') : t('common:actions.copy')}
                            >
                              <IconButton
                                aria-label={t('common:actions.copy')}
                                edge="end"
                                onClick={(): void => {
                                  handleCopy(initial.ouHandle!, 'ouHandle').catch(() => null);
                                }}
                              >
                                {copiedField === 'ouHandle' ? <Check size={16} /> : <Copy size={16} />}
                              </IconButton>
                            </Tooltip>
                          </InputAdornment>
                        ) : undefined,
                      },
                    }}
                  />
                  <TextField
                    labelPlacement="top"
                    label={t('form.organizationUnit.idLabel')}
                    id="vc-ou-id"
                    fullWidth
                    size="small"
                    value={initial.ouId}
                    helperText={t('form.organizationUnit.idHint')}
                    sx={{'& input': {fontFamily: 'monospace', fontSize: '0.875rem'}}}
                    slotProps={{
                      input: {
                        readOnly: true,
                        endAdornment: (
                          <InputAdornment position="end">
                            <Tooltip
                              title={copiedField === 'ouId' ? t('common:actions.copied') : t('common:actions.copy')}
                            >
                              <IconButton
                                aria-label={t('common:actions.copy')}
                                edge="end"
                                onClick={(): void => {
                                  handleCopy(initial.ouId, 'ouId').catch(() => null);
                                }}
                              >
                                {copiedField === 'ouId' ? <Check size={16} /> : <Copy size={16} />}
                              </IconButton>
                            </Tooltip>
                          </InputAdornment>
                        ),
                      },
                    }}
                  />
                </>
              )}
            </Stack>
          </SettingsCard>
        </Stack>
      </TabPanel>

      <TabPanel value={tab} index={1} disabled={readOnly}>
        <Stack spacing={3}>
          <SettingsCard title={t('form.protocol.title')} description={t('form.protocol.description')}>
            <Stack spacing={3}>
              {text('vc-vct', t('form.vct.label'), vct, handleVctChange, 'urn:eudi:pid:de:1', true, t('form.vct.hint'))}
              <FormControl fullWidth>
                <FormLabel htmlFor="vc-format">{t('form.format.label')}</FormLabel>
                <Select
                  id="vc-format"
                  value={format}
                  disabled={readOnly}
                  onChange={(e): void => handleFormatChange(e.target.value)}
                >
                  <MenuItem value="dc+sd-jwt">{t('form.format.sdJwt')}</MenuItem>
                  <MenuItem value="mso_mdoc">{t('form.format.mdoc', 'ISO mdoc (mso_mdoc)')}</MenuItem>
                </Select>
                <FormHelperText>{t('form.format.hint')}</FormHelperText>
              </FormControl>
              {text(
                'vc-locale',
                t('form.display.locale'),
                display.locale,
                (v: string): void => handleDisplayChange({locale: v}),
                'en-US',
                false,
                t('form.display.localeHint'),
                displayErrors.fields.locale,
              )}
            </Stack>
          </SettingsCard>

          <SettingsCard
            title={t('form.conformance.title', 'Conformance')}
            description={t(
              'form.conformance.description',
              'The norm this credential follows when it is issued. It replaces the VC Settings default for this credential only.',
            )}
          >
            <FormControl fullWidth>
              <FormLabel htmlFor="vc-conformance">{t('form.conformance.label', 'Conformance profile')}</FormLabel>
              <Select
                id="vc-conformance"
                inputProps={{'aria-label': t('form.conformance.label', 'Conformance profile')}}
                value={conformanceProfile}
                disabled={readOnly}
                displayEmpty
                onChange={(e): void => handleConformanceProfileChange(e.target.value as ConformanceProfile)}
              >
                {CONFORMANCE_PROFILES.map(
                  (profile: ConformanceProfile): JSX.Element => (
                    <MenuItem key={profile || 'default'} value={profile}>
                      {t(
                        `form.conformance.options.${profile || 'default'}`,
                        CONFORMANCE_OPTION_LABELS[profile || 'default'],
                      )}
                    </MenuItem>
                  ),
                )}
              </Select>
              <FormHelperText>
                {t(
                  `form.conformance.hints.${conformanceProfile || 'default'}`,
                  CREDENTIAL_CONFORMANCE_HINTS[conformanceProfile || 'default'],
                )}
              </FormHelperText>
            </FormControl>
          </SettingsCard>

          <SettingsCard
            title={t('form.offer.title', 'Pre-authorized offers')}
            description={t(
              'form.offer.description',
              'Whether an offer of this credential asks for a PIN, and how the PIN reaches the user. It replaces the VC Settings default for this credential only.',
            )}
          >
            <Stack spacing={3}>
              <FormControl fullWidth>
                <FormLabel htmlFor="vc-tx-code">{t('form.offer.txCode.label', 'PIN')}</FormLabel>
                <Select
                  id="vc-tx-code"
                  inputProps={{'aria-label': t('form.offer.txCode.label', 'PIN')}}
                  value={txCode}
                  disabled={readOnly}
                  displayEmpty
                  onChange={(e): void => handleTxCodeChange(e.target.value as TxCodeSetting)}
                >
                  {TX_CODE_SETTINGS.map(
                    (setting: TxCodeSetting): JSX.Element => (
                      <MenuItem key={setting || 'default'} value={setting}>
                        {t(
                          `form.offer.txCode.options.${setting || 'default'}`,
                          TX_CODE_OPTION_LABELS[setting || 'default'],
                        )}
                      </MenuItem>
                    ),
                  )}
                </Select>
              </FormControl>
              <FormControl fullWidth>
                <FormLabel htmlFor="vc-tx-code-channel">{t('form.offer.channel.label', 'PIN delivery')}</FormLabel>
                <Select
                  id="vc-tx-code-channel"
                  inputProps={{'aria-label': t('form.offer.channel.label', 'PIN delivery')}}
                  value={txCodeChannel}
                  disabled={readOnly}
                  displayEmpty
                  onChange={(e): void => handleTxCodeChannelChange(e.target.value as TxCodeChannelSetting)}
                >
                  {TX_CODE_CHANNELS.map(
                    (channel: TxCodeChannelSetting): JSX.Element => (
                      <MenuItem key={channel || 'default'} value={channel}>
                        {t(
                          `form.offer.channel.options.${channel || 'default'}`,
                          TX_CODE_CHANNEL_LABELS[channel || 'default'],
                        )}
                      </MenuItem>
                    ),
                  )}
                </Select>
                <FormHelperText>
                  {t(
                    'form.offer.channel.hint',
                    'The server sends the PIN by SMS or email only when VC Settings has a provider for that channel.',
                  )}
                </FormHelperText>
              </FormControl>
            </Stack>
          </SettingsCard>

          <SettingsCard
            title={t('form.appearance.title', 'Wallet appearance')}
            description={t(
              'form.appearance.description',
              'How wallets draw the credential card. These values apply to every language.',
            )}
          >
            <Stack spacing={3}>
              {text(
                'vc-logo',
                t('form.display.logo'),
                display.logoUri,
                (v: string): void => handleDisplayChange({logoUri: v}),
                'https://example.com/logo.png',
                false,
                t('form.display.logoHint'),
                displayErrors.fields.logoUri,
              )}
              {text(
                'vc-logo-alt',
                t('form.appearance.logoAltText', 'Logo alternative text'),
                display.logoAltText,
                (v: string): void => handleDisplayChange({logoAltText: v}),
                undefined,
                false,
                t('form.appearance.logoAltTextHint', 'Describes the logo for screen readers in the wallet.'),
                displayErrors.fields.logoAltText,
              )}
              {text(
                'vc-background-image',
                t('form.appearance.backgroundImage', 'Background image URI'),
                display.backgroundImageUri,
                (v: string): void => handleDisplayChange({backgroundImageUri: v}),
                'https://example.com/card.png',
                false,
                t('form.appearance.backgroundImageHint', 'A hosted https image drawn behind the credential card.'),
                displayErrors.fields.backgroundImageUri,
              )}
              {text(
                'vc-background-color',
                t('form.appearance.backgroundColor', 'Background color'),
                display.backgroundColor,
                (v: string): void => handleDisplayChange({backgroundColor: v}),
                '#12107C',
                false,
                t('form.appearance.backgroundColorHint', 'The card color as a hex value.'),
                displayErrors.fields.backgroundColor,
              )}
              {text(
                'vc-text-color',
                t('form.appearance.textColor', 'Text color'),
                display.textColor,
                (v: string): void => handleDisplayChange({textColor: v}),
                '#FFFFFF',
                false,
                t('form.appearance.textColorHint', 'The color of text on the card as a hex value.'),
                displayErrors.fields.textColor,
              )}
            </Stack>
          </SettingsCard>

          <SettingsCard
            title={t('form.localizations.title', 'Translations')}
            description={t(
              'form.localizations.description',
              'The credential name and description in further languages. Wallets show the one matching the device language, and some show raw identifiers when none matches.',
            )}
          >
            <Stack spacing={2}>
              {display.localizations.map((row: LocalizationRow): JSX.Element => {
                const rowErrors = displayErrors.localizations[row.id] ?? {};
                return (
                  <Box
                    key={row.id}
                    sx={{
                      display: 'grid',
                      gridTemplateColumns: {xs: '1fr', sm: '1fr 2fr 3fr auto'},
                      gap: 2,
                      alignItems: 'start',
                    }}
                  >
                    <TextField
                      labelPlacement="top"
                      label={t('form.localizations.locale', 'Locale')}
                      size="small"
                      value={row.locale}
                      placeholder="fr-FR"
                      error={rowErrors.locale !== undefined}
                      helperText={displayErrorText(t, rowErrors.locale)}
                      onChange={(e: ChangeEvent<HTMLInputElement>): void =>
                        updateLocalization(row.id, {locale: e.target.value})
                      }
                    />
                    <TextField
                      labelPlacement="top"
                      label={t('form.localizations.name', 'Name')}
                      size="small"
                      value={row.name}
                      error={rowErrors.name !== undefined}
                      helperText={displayErrorText(t, rowErrors.name)}
                      onChange={(e: ChangeEvent<HTMLInputElement>): void =>
                        updateLocalization(row.id, {name: e.target.value})
                      }
                    />
                    <TextField
                      labelPlacement="top"
                      label={t('form.localizations.descriptionLabel', 'Description')}
                      size="small"
                      value={row.description}
                      error={rowErrors.description !== undefined}
                      helperText={displayErrorText(t, rowErrors.description)}
                      onChange={(e: ChangeEvent<HTMLInputElement>): void =>
                        updateLocalization(row.id, {description: e.target.value})
                      }
                    />
                    <Tooltip title={t('form.localizations.remove', 'Remove translation')}>
                      <IconButton
                        aria-label={t('form.localizations.remove', 'Remove translation')}
                        size="small"
                        color="error"
                        onClick={(): void =>
                          handleDisplayChange({
                            localizations: display.localizations.filter(
                              (r: LocalizationRow): boolean => r.id !== row.id,
                            ),
                          })
                        }
                        sx={{mt: 3.5}}
                      >
                        <Trash2 size={16} />
                      </IconButton>
                    </Tooltip>
                  </Box>
                );
              })}
              {displayErrors.fields.localizations && (
                <FormHelperText error>{displayErrorText(t, displayErrors.fields.localizations)}</FormHelperText>
              )}
              <Box>
                <Button
                  variant="text"
                  size="small"
                  startIcon={<Plus size={16} />}
                  onClick={(): void =>
                    handleDisplayChange({localizations: [...display.localizations, emptyLocalizationRow()]})
                  }
                >
                  {t('form.localizations.add', 'Add translation')}
                </Button>
              </Box>
            </Stack>
          </SettingsCard>
        </Stack>
      </TabPanel>

      <TabPanel value={tab} index={2} disabled={readOnly}>
        <ClaimsEditor
          claims={claims}
          onChange={handleClaimsChange}
          nameErrors={claimNameErrors}
          displayErrors={claimDisplayErrors}
        />
      </TabPanel>

      {initial?.id && onDelete && can('vc', 'delete') && (
        <TabPanel value={tab} index={3}>
          <SettingsCard title={t('form.dangerZone.title')} description={t('form.dangerZone.description')}>
            <Typography variant="h6" gutterBottom color="error">
              {t('form.dangerZone.delete')}
            </Typography>
            <Typography variant="body2" sx={{color: 'text.secondary', mb: 3}}>
              {t('form.dangerZone.deleteDescription')}
            </Typography>
            <Button variant="contained" color="error" onClick={onDelete}>
              {t('common:actions.delete')}
            </Button>
          </SettingsCard>
        </TabPanel>
      )}

      {dirty && !readOnly && (
        <UnsavedChangesBar
          message={t('form.unsavedChanges')}
          resetLabel={t('common:actions.reset')}
          saveLabel={submitLabel}
          savingLabel={t('common:status.saving')}
          isSaving={submitting}
          saveDisabled={!valid || !can('vc', 'update')}
          error={error}
          onReset={handleReset}
          onSave={(): void => onSubmit(buildRequest())}
        />
      )}
    </Stack>
  );
}
