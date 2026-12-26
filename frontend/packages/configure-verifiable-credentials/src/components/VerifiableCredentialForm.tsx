// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {ReadOnlyFieldset, SettingsCard, UnsavedChangesBar} from '@thunderid/components';
import {OrganizationUnitTreePicker, useHasMultipleOUs} from '@thunderid/configure-organization-units';
import {useCapabilitiesContext, useConfig} from '@thunderid/contexts';
import {
  Box,
  Button,
  FormControl,
  FormControlLabel,
  FormHelperText,
  FormLabel,
  IconButton,
  InputAdornment,
  MenuItem,
  Select,
  Stack,
  Switch,
  Tab,
  Tabs,
  TextField,
  Tooltip,
  Typography,
} from '@wso2/oxygen-ui';
import {Check, Copy} from '@wso2/oxygen-ui-icons-react';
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
  findClaimNameErrors,
  type ClaimRow,
} from '../models/credential-claims';
import type {CreateVerifiableCredentialRequest} from '../models/credential-requests';
import {
  DEFAULT_TX_CODE,
  TX_CODE_OPTION_LABELS,
  TX_CODE_SETTINGS,
  type TxCodeSetting,
  type VerifiableCredential,
} from '../models/vc';

/** The PIN setting the form starts with. An existing credential without one follows the server configuration, and stays so until the PIN is changed. */
function txCodeOf(initial: VerifiableCredential | undefined): TxCodeSetting {
  return initial ? (initial.txCode ?? '') : DEFAULT_TX_CODE;
}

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
  const {config} = useConfig();

  const {hasMultipleOUs, ouList} = useHasMultipleOUs();

  const [tab, setTab] = useState<number>(0);
  const [handle, setHandle] = useState<string>(initial?.handle ?? '');
  const [ouId, setOuId] = useState<string>(initial?.ouId ?? '');
  const [vct, setVct] = useState<string>(initial?.vct ?? '');
  const [format, setFormat] = useState<string>(initial?.format ?? 'dc+sd-jwt');
  // Credentials loaded without the setting, and new ones, allow pre-authorized offers.
  const initialPreAuthorizedEnabled = initial?.preAuthorizedEnabled ?? true;
  const [preAuthorizedEnabled, setPreAuthorizedEnabled] = useState<boolean>(initialPreAuthorizedEnabled);
  const initialTxCode = txCodeOf(initial);
  const [txCode, setTxCode] = useState<TxCodeSetting>(initialTxCode);
  const [locale, setLocale] = useState<string>(initial?.display?.locale ?? '');
  const [logoUri, setLogoUri] = useState<string>(initial?.display?.logoUri ?? '');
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
  const handlePreAuthorizedEnabledChange = (v: boolean): void => {
    onErrorClear?.();
    setPreAuthorizedEnabled(v);
  };
  const handleTxCodeChange = (v: TxCodeSetting): void => {
    onErrorClear?.();
    setTxCode(v);
  };
  const handleLocaleChange = (v: string): void => {
    onErrorClear?.();
    setLocale(v);
  };
  const handleLogoUriChange = (v: string): void => {
    onErrorClear?.();
    setLogoUri(v);
  };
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

  const valid =
    handle.trim() !== '' && vct.trim() !== '' && effectiveOuId !== '' && Object.keys(claimNameErrors).length === 0;

  const buildRequest = (): CreateVerifiableCredentialRequest => {
    const display =
      locale.trim() || logoUri.trim()
        ? {
            locale: locale.trim() || undefined,
            logoUri: logoUri.trim() || undefined,
          }
        : undefined;
    return {
      handle: handle.trim(),
      ouId: effectiveOuId,
      name: name.trim() || undefined,
      description: description.trim() || undefined,
      vct: vct.trim(),
      format: format.trim() || undefined,
      preAuthorizedEnabled,
      txCode,
      claims: claimRowsToRequest(claims),
      display,
    };
  };

  const snapshot = (req: CreateVerifiableCredentialRequest): string => JSON.stringify(req);
  const initialSnapshot = useMemo(() => {
    const loc = (initial?.display?.locale ?? '').trim();
    const logo = (initial?.display?.logoUri ?? '').trim();
    return snapshot({
      handle: (initial?.handle ?? '').trim(),
      ouId: initial?.ouId ?? '',
      name: (initial?.name ?? '').trim() || undefined,
      description: (initial?.description ?? '').trim() || undefined,
      vct: (initial?.vct ?? '').trim(),
      format: (initial?.format ?? '').trim() || undefined,
      preAuthorizedEnabled: initialPreAuthorizedEnabled,
      txCode: initialTxCode,
      claims: claimRowsToRequest(credentialToClaimRows(initial)),
      display: loc || logo ? {locale: loc || undefined, logoUri: logo || undefined} : undefined,
    });
  }, [initial, initialTxCode, initialPreAuthorizedEnabled]);
  const dirty = snapshot(buildRequest()) !== initialSnapshot;

  const handleReset = (): void => {
    setHandle(initial?.handle ?? '');
    setOuId(initial?.ouId ?? '');
    onNameChange(initial?.name ?? '');
    onDescriptionChange(initial?.description ?? '');
    setVct(initial?.vct ?? '');
    setFormat(initial?.format ?? 'dc+sd-jwt');
    setPreAuthorizedEnabled(initialPreAuthorizedEnabled);
    setTxCode(initialTxCode);
    setLocale(initial?.display?.locale ?? '');
    setLogoUri(initial?.display?.logoUri ?? '');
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
  ): JSX.Element => (
    <TextField
      labelPlacement="top"
      label={label}
      required={required}
      fullWidth
      id={id}
      value={value}
      placeholder={placeholder}
      helperText={helperText}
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
              </Select>
              <FormHelperText>{t('form.format.hint')}</FormHelperText>
            </FormControl>
            {text(
              'vc-locale',
              t('form.display.locale'),
              locale,
              handleLocaleChange,
              'en-US',
              false,
              t('form.display.localeHint'),
            )}
            {text(
              'vc-logo',
              t('form.display.logo'),
              logoUri,
              handleLogoUriChange,
              'https://example.com/logo.png',
              false,
              t('form.display.logoHint'),
            )}
          </Stack>
        </SettingsCard>

        <SettingsCard
          title={t('form.offer.title', 'Pre-authorized credential')}
          description={t(
            'form.offer.description',
            'Whether offers that skip the wallet sign-in may be created for this credential, and whether they ask for a PIN. It applies to this credential only.',
          )}
        >
          <Stack spacing={3}>
            <FormControl fullWidth>
              <FormControlLabel
                control={
                  <Switch
                    id="vc-pre-authorized-enabled"
                    checked={preAuthorizedEnabled}
                    disabled={readOnly}
                    onChange={(e): void => handlePreAuthorizedEnabledChange(e.target.checked)}
                  />
                }
                label={t('form.offer.enabled.label', 'Allow pre-authorized credential')}
              />
              <FormHelperText>
                {t(
                  'form.offer.enabled.hint',
                  'On: your application can ask {{productName}} for a pre-authorized offer. {{productName}} returns an offer link, which your application turns into a QR code or a button, and the wallet gets the credential without signing in again. Off: {{productName}} refuses to create that offer, and wallets sign in to {{productName}} to get this credential.',
                  {productName: config.brand.product_name},
                )}
              </FormHelperText>
            </FormControl>
            {preAuthorizedEnabled && (
              <FormControl fullWidth>
                <FormLabel htmlFor="vc-tx-code">{t('form.offer.txCode.label', 'PIN')}</FormLabel>
                <Select
                  id="vc-tx-code"
                  inputProps={{'aria-label': t('form.offer.txCode.label', 'PIN')}}
                  value={txCode}
                  displayEmpty
                  renderValue={(setting: TxCodeSetting): string =>
                    setting === ''
                      ? t('form.offer.txCode.inherited', 'Set by the server configuration')
                      : t(`form.offer.txCode.options.${setting}`, TX_CODE_OPTION_LABELS[setting])
                  }
                  disabled={readOnly}
                  onChange={(e): void => handleTxCodeChange(e.target.value as TxCodeSetting)}
                >
                  {TX_CODE_SETTINGS.map(
                    (setting): JSX.Element => (
                      <MenuItem key={setting} value={setting}>
                        {t(`form.offer.txCode.options.${setting}`, TX_CODE_OPTION_LABELS[setting])}
                      </MenuItem>
                    ),
                  )}
                </Select>
                <FormHelperText>
                  {t(
                    'form.offer.txCode.hint',
                    '{{productName}} returns the PIN to your application when it creates the offer. Your application gives it to the user, by a channel other than the QR code.',
                    {productName: config.brand.product_name},
                  )}
                </FormHelperText>
              </FormControl>
            )}
          </Stack>
        </SettingsCard>
      </TabPanel>

      <TabPanel value={tab} index={2} disabled={readOnly}>
        <ClaimsEditor claims={claims} onChange={handleClaimsChange} nameErrors={claimNameErrors} />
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
