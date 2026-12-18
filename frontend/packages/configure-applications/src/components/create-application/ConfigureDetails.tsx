// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {zodResolver} from '@hookform/resolvers/zod';
import {AuthenticatorTypes} from '@thunderid/configure-connections';
import {useLogger} from '@thunderid/logger/react';
import {getUserTypeLabel} from '@thunderid/utils';
import {
  Typography,
  Stack,
  TextField,
  Radio,
  RadioGroup,
  FormControlLabel,
  Alert,
  FormControl,
  FormLabel,
  Autocomplete,
  Chip,
  Card,
  Grid,
  Box,
  Tooltip,
  useTheme,
} from '@wso2/oxygen-ui';
import type {JSX} from 'react';
import {useEffect, useState} from 'react';
import {useForm, Controller, useWatch} from 'react-hook-form';
import {useTranslation} from 'react-i18next';
import {z} from 'zod';
import ConfigureRedirectUris from './ConfigureRedirectUris';
import {CUSTOM_WALLET_VENDOR, WALLET_VENDORS} from '../../constants/wallet-vendors';
import useApplicationCreate from '../../contexts/ApplicationCreate/useApplicationCreate';
import {
  ApplicationCreateFlowConfiguration,
  ApplicationCreateFlowSignInApproach,
} from '../../models/application-create-flow';
import type {PlatformApplicationTemplate, TechnologyApplicationTemplate} from '../../models/application-templates';
import getConfigurationTypeFromTemplate from '../../utils/getConfigurationTypeFromTemplate';
import hasInvalidCorsRows from '../../utils/hasInvalidCorsRows';
import isRedirectCapableTemplate from '../../utils/isRedirectCapableTemplate';
import isValidRedirectUriFormat from '../../utils/isValidRedirectUriFormat';

/**
 * Zod schema for validating URL inputs (hosting URLs and callback URLs).
 * Ensures URLs are properly formatted with http:// or https:// protocol.
 *
 * @internal
 */
const urlSchema: z.ZodString = z
  .string()
  .trim()
  .min(1, 'URL is required')
  .url('Please enter a valid URL')
  .refine((url) => url.startsWith('http://') || url.startsWith('https://'), {
    message: 'URL must start with http:// or https://',
  });

/**
 * Zod schema for validating deep links and universal links for mobile applications.
 * Accepts custom URL schemes (e.g., myapp://) or universal links (https://).
 *
 * @internal
 */
const deeplinkSchema: z.ZodString = z
  .string()
  .trim()
  .min(1, 'Deep link is required')
  .refine(
    (link) =>
      // Allow custom URL schemes (e.g., myapp://) or universal links (https://)
      /^[a-zA-Z][a-zA-Z0-9+.-]*:\/\/.+/.test(link),
    {
      message:
        'Please enter a valid deep link or universal link (e.g., myapp://callback or https://example.com/callback)',
    },
  );

/**
 * Zod schema for the configuration details form.
 * Validates hosting URLs, callback URLs, deep links, and user type selections
 * based on the configuration type required by the selected application template.
 *
 * @internal
 */
const formSchema = z
  .object({
    hostingUrl: z.string().optional(),
    callbackUrl: z.string().optional(),
    callbackMode: z.enum(['same', 'custom']),
    deeplink: z.string().optional(),
    relyingPartyId: z.string().optional(),
    relyingPartyName: z.string().optional(),
  })
  .superRefine((data, ctx) => {
    // Validate hostingUrl for URL-based platforms
    if (data.hostingUrl !== undefined && data.hostingUrl !== '') {
      const result = urlSchema.safeParse(data.hostingUrl);
      if (!result.success) {
        ctx.addIssue({
          code: z.ZodIssueCode.custom,
          message: result.error.issues[0]?.message || 'Invalid URL',
          path: ['hostingUrl'],
        });
      }
    }

    // Validate callbackUrl when custom mode
    if (data.callbackMode === 'custom' && data.callbackUrl) {
      const result = urlSchema.safeParse(data.callbackUrl);
      if (!result.success) {
        ctx.addIssue({
          code: z.ZodIssueCode.custom,
          message: result.error.issues[0]?.message || 'Invalid callback URL',
          path: ['callbackUrl'],
        });
      }
    }

    // Validate deeplink for mobile platforms
    if (data.deeplink !== undefined && data.deeplink !== '') {
      const result = deeplinkSchema.safeParse(data.deeplink);
      if (!result.success) {
        ctx.addIssue({
          code: z.ZodIssueCode.custom,
          message: result.error.issues[0]?.message || 'Invalid deep link',
          path: ['deeplink'],
        });
      }
    }
  });

/**
 * Type definition for form data inferred from the Zod schema.
 *
 * @internal
 */
type FormData = z.infer<typeof formSchema>;

/**
 * User type structure for selection
 */
export interface UserType {
  id: string;
  handle: string;
  displayName: string;
  ouId: string;
  allowSelfRegistration: boolean;
}

/**
 * Props for the {@link ConfigureDetails} component.
 *
 * @public
 */
export interface ConfigureDetailsProps {
  /**
   * The selected technology template (e.g., React, Next.js, Angular)
   */
  technology: TechnologyApplicationTemplate | null;

  /**
   * The selected platform template (e.g., Browser, Mobile, Backend)
   */
  platform: PlatformApplicationTemplate | null;

  /**
   * Callback function invoked when the hosting URL changes
   */
  onHostingUrlChange: (url: string) => void;

  /**
   * Callback function invoked when the callback URL (or deep link) changes
   */
  onCallbackUrlChange: (url: string) => void;

  /**
   * Callback invoked when the wallet client id changes (wallet template only).
   */
  onClientIdChange?: (clientId: string) => void;

  /** Client IDs already in use, so the wallet step can flag a duplicate before submission. */
  existingClientIds?: string[];

  /**
   * Currently selected sign-in approach.
   */
  selectedApproach: ApplicationCreateFlowSignInApproach;

  /**
   * Callback function to notify parent component whether this step is ready to proceed
   */
  onReadyChange: (isReady: boolean) => void;

  /**
   * Available user types for selection (optional)
   */
  userTypes?: UserType[];

  /**
   * Currently selected user type names (optional)
   */
  selectedUserTypes?: string[];

  /**
   * Callback function invoked when user type selection changes (optional)
   */
  onUserTypesChange?: (userTypes: string[]) => void;
}

/**
 * React component that renders the configuration details step in the
 * application creation onboarding flow.
 *
 * This component dynamically displays configuration options based on the selected
 * application template's requirements. It handles three configuration types:
 *
 * 1. **URL Configuration** (Browser/Server applications):
 *    - Hosting URL input for where the application is hosted
 *    - Callback URL configuration with options to use the same URL or a custom one
 *    - Real-time validation and synchronization of callback URL when "same as hosting" is selected
 *
 * 2. **Deep Link Configuration** (Mobile applications):
 *    - Deep link or universal link input for mobile app authentication redirects
 *    - Validation for custom URL schemes (e.g., myapp://) and universal links
 *
 * 3. **No Configuration** (Backend services):
 *    - Displays a message indicating no additional configuration is needed
 *
 * Additionally, if the selected template requires user type selection (indicated by an empty
 * allowedUserTypes array) and multiple user types are available, the component displays
 * a multi-select autocomplete for choosing applicable user types.
 *
 * The component uses React Hook Form with Zod validation to provide real-time form
 * validation and error messages. It notifies the parent component of readiness status
 * based on form validity and configuration requirements.
 *
 * @param props - The component props
 * @param props.technology - Selected technology template
 * @param props.platform - Selected platform template
 * @param props.onHostingUrlChange - Callback for hosting URL changes
 * @param props.onCallbackUrlChange - Callback for callback URL changes
 * @param props.onReadyChange - Callback for step readiness changes
 * @param props.userTypes - Available user types for selection
 * @param props.selectedUserTypes - Currently selected user type handles
 * @param props.onUserTypesChange - Callback for user type selection changes
 *
 * @returns JSX element displaying the appropriate configuration interface
 *
 * @example
 * ```tsx
 * import ConfigureDetails from './ConfigureDetails';
 *
 * function OnboardingFlow() {
 *   const [hostingUrl, setHostingUrl] = useState('');
 *   const [callbackUrl, setCallbackUrl] = useState('');
 *   const [isReady, setIsReady] = useState(false);
 *
 *   return (
 *     <ConfigureDetails
 *       technology="react"
 *       platform="browser"
 *       onHostingUrlChange={setHostingUrl}
 *       onCallbackUrlChange={setCallbackUrl}
 *       onReadyChange={setIsReady}
 *       userTypes={[{id: '1', handle: 'customer', displayName: 'Customer'}, {id: '2', handle: 'employee', displayName: 'Employee'}]}
 *       selectedUserTypes={['customer']}
 *       onUserTypesChange={(types) => console.log('Selected types:', types)}
 *     />
 *   );
 * }
 * ```
 *
 * @public
 */
export default function ConfigureDetails({
  onHostingUrlChange,
  onCallbackUrlChange,
  onClientIdChange = () => null,
  onReadyChange,
  userTypes = [],
  selectedUserTypes = [],
  onUserTypesChange = () => null,
  existingClientIds = [],
  selectedApproach,
}: ConfigureDetailsProps): JSX.Element {
  const {t} = useTranslation();
  const theme = useTheme();
  const logger = useLogger('ConfigureDetails');
  const {
    selectedTemplateConfig,
    integrations,
    selectedAuthFlow,
    setRelyingPartyId,
    relyingPartyName: contextRelyingPartyName,
    setRelyingPartyName,
    appName,
    corsOrigins,
    redirectUris,
    postLogoutRedirectUris,
  } = useApplicationCreate();
  const {
    control,
    formState: {errors, isValid},
    setValue,
    trigger,
  } = useForm<FormData>({
    resolver: zodResolver(formSchema),
    mode: 'onChange',
    defaultValues: {
      hostingUrl: '',
      callbackUrl: '',
      callbackMode: 'same',
      deeplink: '',
      relyingPartyId: '',
      relyingPartyName: '',
    },
  });

  const isPasskeyConfigEnabled: boolean = !selectedAuthFlow && (integrations[AuthenticatorTypes.PASSKEY] ?? false);

  const isRedirectCapable = isRedirectCapableTemplate(selectedTemplateConfig);

  const configurationType: ApplicationCreateFlowConfiguration =
    getConfigurationTypeFromTemplate(selectedTemplateConfig);

  // Embedded (native) sign-in doesn't redirect to hosted pages, so none of the
  // redirect/callback-oriented configuration below is needed for it — only passkey relying party
  // details still apply, since those are required regardless of how the user reaches sign-in.
  const isEmbeddedApproach = selectedApproach === ApplicationCreateFlowSignInApproach.EMBEDDED;
  const effectiveConfigurationType: ApplicationCreateFlowConfiguration = isEmbeddedApproach
    ? ApplicationCreateFlowConfiguration.NONE
    : configurationType;
  const effectiveIsRedirectCapable = isEmbeddedApproach ? false : isRedirectCapable;

  // Guarded on the same condition that renders the CORS editor, so rows left over from a previously
  // selected template can't block a step that no longer shows them.
  const showsCorsEditor: boolean = effectiveIsRedirectCapable && Boolean(selectedTemplateConfig?.capabilities?.cors);
  const hasInvalidCorsOrigins: boolean = showsCorsEditor && hasInvalidCorsRows(corsOrigins);

  // The URL and deep link configurations always contribute a callback URL, so only a template
  // without one depends on the redirect URI editor for the application's required redirect URI.
  const isRedirectUriRequired: boolean = effectiveConfigurationType === ApplicationCreateFlowConfiguration.NONE;
  const enteredRedirectUris: string[] = redirectUris.map((uri) => uri.trim()).filter(Boolean);
  const enteredPostLogoutRedirectUris: string[] = postLogoutRedirectUris.map((uri) => uri.trim()).filter(Boolean);
  const hasRedirectUriErrors: boolean =
    effectiveIsRedirectCapable &&
    ((isRedirectUriRequired && enteredRedirectUris.length === 0) ||
      [...enteredRedirectUris, ...enteredPostLogoutRedirectUris].some((uri) => !isValidRedirectUriFormat(uri)));

  const isWallet: boolean = selectedTemplateConfig?.id === 'wallet';
  const [walletVendor, setWalletVendor] = useState<string>(CUSTOM_WALLET_VENDOR);
  const [customClientId, setCustomClientId] = useState<string>('');
  const isWalletCustom: boolean = walletVendor === CUSTOM_WALLET_VENDOR;
  const selectedVendor = WALLET_VENDORS.find((v) => v.id === walletVendor);

  // The client id this wallet would be created with (custom entry or the vendor's fixed id), flagged if already taken.
  const effectiveWalletClientId: string = (isWalletCustom ? customClientId : (selectedVendor?.clientId ?? '')).trim();
  const isDuplicateWalletClientId: boolean =
    isWallet && effectiveWalletClientId !== '' && existingClientIds.includes(effectiveWalletClientId);

  // Known wallets present a fixed client id + redirect URI, so selecting one
  // prefills both; "Custom" lets the admin enter them for any other wallet.
  const applyVendor = (vendorId: string): void => {
    setWalletVendor(vendorId);
    if (vendorId === CUSTOM_WALLET_VENDOR) {
      onClientIdChange(customClientId.trim());
      setValue('deeplink', '', {shouldValidate: true});
      return;
    }
    const vendor = WALLET_VENDORS.find((v) => v.id === vendorId);
    onClientIdChange(vendor?.clientId ?? '');
    setValue('deeplink', vendor?.redirectUri ?? '', {shouldValidate: true});
  };

  const applyCustomClientId = (value: string): void => {
    setCustomClientId(value);
    if (walletVendor === CUSTOM_WALLET_VENDOR) {
      onClientIdChange(value.trim());
    }
  };

  const hostingUrl: string = useWatch({control, name: 'hostingUrl'}) ?? '';
  const callbackUrl: string = useWatch({control, name: 'callbackUrl'}) ?? '';
  const callbackMode: 'same' | 'custom' = useWatch({control, name: 'callbackMode'}) ?? 'same';
  const deeplink: string = useWatch({control, name: 'deeplink'}) ?? '';
  const relyingPartyId: string = useWatch({control, name: 'relyingPartyId'}) ?? '';
  const relyingPartyName: string = useWatch({control, name: 'relyingPartyName'}) ?? '';
  const defaultHostDisplay: string = hostingUrl;

  /**
   * Sync callback URL with hosting URL when checkbox is checked.
   */
  useEffect((): void => {
    const syncCallbackUrl = async (): Promise<void> => {
      if (callbackMode === 'same') {
        setValue('callbackUrl', hostingUrl);
        onCallbackUrlChange(hostingUrl);

        try {
          await trigger('callbackUrl');
        } catch (error) {
          logger.error('Failed to trigger callback URL validation', {error});
        }
      }
    };

    syncCallbackUrl().catch((): void => {
      // optional: swallow/handle error
    });
  }, [callbackMode, hostingUrl, setValue, onCallbackUrlChange, trigger, logger]);

  /**
   * Initialize relying party fields with defaults if empty.
   */
  useEffect(() => {
    if (isPasskeyConfigEnabled && !relyingPartyName && !contextRelyingPartyName) {
      setValue('relyingPartyName', appName);
    }
  }, [isPasskeyConfigEnabled, relyingPartyName, contextRelyingPartyName, appName, setValue]);

  /**
   * Sync relying party fields with context.
   */
  useEffect(() => {
    setRelyingPartyId(relyingPartyId);
  }, [relyingPartyId, setRelyingPartyId]);

  useEffect(() => {
    setRelyingPartyName(relyingPartyName);
  }, [relyingPartyName, setRelyingPartyName]);

  /**
   * Notify parent of hosting URL changes.
   */
  useEffect((): void => {
    onHostingUrlChange(hostingUrl);
  }, [hostingUrl, onHostingUrlChange]);

  /**
   * Notify parent of callback URL changes (when not using same as hosting).
   */
  useEffect((): void => {
    if (callbackMode === 'custom') {
      onCallbackUrlChange(callbackUrl);
    }
  }, [callbackUrl, callbackMode, onCallbackUrlChange]);

  /**
   * Notify parent of deep link changes for mobile platforms.
   */
  useEffect((): void => {
    if (effectiveConfigurationType === ApplicationCreateFlowConfiguration.DEEPLINK) {
      onCallbackUrlChange(deeplink);
    }
  }, [deeplink, effectiveConfigurationType, onCallbackUrlChange]);

  /**
   * Determine if step is ready based on validity and configuration type.
   */
  useEffect((): void => {
    let ready: boolean;

    if (isPasskeyConfigEnabled && (!relyingPartyName || (isEmbeddedApproach && !relyingPartyId))) {
      // Embedded sign-in runs passkeys on the application's own page, so the gate host cannot stand in.
      ready = false;
    } else if (effectiveConfigurationType === ApplicationCreateFlowConfiguration.NONE) {
      // Even if no base config needed, if Passkey is enabled we need those fields valid, which the
      // check above has already accounted for.
      ready = true;
    } else if (effectiveConfigurationType === ApplicationCreateFlowConfiguration.URL) {
      // For URL-based config, need valid hosting URL
      const hasValidHostingUrl: boolean = !!hostingUrl && !errors.hostingUrl;
      const hasValidCallbackUrl: boolean = callbackMode === 'same' || (!!callbackUrl && !errors.callbackUrl);
      ready = !!hasValidHostingUrl && !!hasValidCallbackUrl;
    } else if (effectiveConfigurationType === ApplicationCreateFlowConfiguration.DEEPLINK) {
      // For deeplink config, need valid deeplink. For wallets, also block if the resolved client
      // id is already taken by another application (would otherwise fail only on submit).
      ready = !!deeplink && !errors.deeplink && !isDuplicateWalletClientId;
    } else {
      ready = isValid;
    }

    // A malformed CORS origin used to be dropped on submit without a word, so block here instead.
    // This reads the same rows that get merged into the allow-list, so the two cannot disagree.
    onReadyChange(ready && !hasInvalidCorsOrigins && !hasRedirectUriErrors);
  }, [
    isValid,
    effectiveConfigurationType,
    hostingUrl,
    callbackUrl,
    callbackMode,
    deeplink,
    relyingPartyId,
    relyingPartyName,
    isPasskeyConfigEnabled,
    isEmbeddedApproach,
    errors,
    onReadyChange,
    selectedTemplateConfig,
    isDuplicateWalletClientId,
    hasInvalidCorsOrigins,
    hasRedirectUriErrors,
  ]);

  // For platforms that don't require configuration AND no passkey configuration needed AND the
  // template doesn't need a redirect URI confirmed/edited, once the sign-in approach (if any
  // choice is offered) is accounted for.
  const showNoConfigMessage =
    effectiveConfigurationType === ApplicationCreateFlowConfiguration.NONE &&
    !isPasskeyConfigEnabled &&
    !effectiveIsRedirectCapable;

  return (
    <Stack spacing={3} data-testid="application-configure-details">
      {/* User Type Selection - shown when template requires it and user types are available */}
      {!showNoConfigMessage &&
        userTypes &&
        userTypes.length > 0 &&
        selectedTemplateConfig?.defaults?.allowedUserTypes !== undefined &&
        Array.isArray(selectedTemplateConfig.defaults?.allowedUserTypes) &&
        selectedTemplateConfig.defaults?.allowedUserTypes.length === 0 && (
          <FormControl fullWidth>
            <FormLabel htmlFor="user-types-select">
              {t('applications:onboarding.configure.details.userTypes.label')}
            </FormLabel>
            <Autocomplete
              multiple
              id="user-types-select"
              options={userTypes.map((ut) => ut.handle)}
              getOptionLabel={(option: string) => getUserTypeLabel(userTypes, option)}
              value={selectedUserTypes}
              onChange={(_event, newValue) => {
                if (onUserTypesChange) {
                  onUserTypesChange(newValue);
                }
              }}
              renderInput={(params) => (
                <TextField
                  {...params}
                  placeholder={t('applications:onboarding.configure.details.userTypes.placeholder')}
                  helperText={t('applications:onboarding.configure.details.userTypes.helperText')}
                />
              )}
              renderValue={(value: string[], getItemProps) =>
                value.map((option: string, index: number) => (
                  <Chip {...getItemProps({index})} key={option} label={getUserTypeLabel(userTypes, option)} />
                ))
              }
            />
          </FormControl>
        )}

      {/* Mobile / wallet platform - Deep link / Universal link configuration */}
      {effectiveConfigurationType === ApplicationCreateFlowConfiguration.DEEPLINK && (
        <>
          {/* Mobile (non-wallet): the admin enters the app's deep link directly. */}
          {!isWallet && (
            <>
              <Controller
                name="deeplink"
                control={control}
                render={({field}) => (
                  <TextField
                    labelPlacement="top"
                    label={t('applications:onboarding.configure.details.deeplink.label')}
                    required
                    {...field}
                    fullWidth
                    id="deeplink-input"
                    placeholder={t('applications:onboarding.configure.details.deeplink.placeholder')}
                    error={!!errors.deeplink}
                    helperText={
                      errors.deeplink?.message ?? t('applications:onboarding.configure.details.deeplink.helperText')
                    }
                  />
                )}
              />
              <Alert severity="info">{t('applications:onboarding.configure.details.mobile.info')}</Alert>
            </>
          )}

          {/* Wallet: pick a vendor first. Known wallets prefill client id + redirect and have
              nothing left to configure, so those fields only show for "Custom". */}
          {isWallet && (
            <>
              <Typography variant="h1" gutterBottom>
                {t('applications:onboarding.configure.details.wallet.title', 'Wallet')}
              </Typography>

              <Grid container spacing={2}>
                {WALLET_VENDORS.map((vendor) => {
                  const isSelected = vendor.id === walletVendor;
                  const Logo = vendor.logo;
                  // Each known wallet can only be connected once — a card for a vendor that's
                  // already taken is shown disabled, with the reason on hover, instead of letting
                  // the admin pick it and only then finding out via the alert below.
                  const isTaken = vendor.id !== CUSTOM_WALLET_VENDOR && existingClientIds.includes(vendor.clientId);

                  return (
                    <Grid key={vendor.id} size={{xs: 6, sm: 4, md: 3}}>
                      <Tooltip
                        title={
                          isTaken
                            ? t('applications:onboarding.configure.details.wallet.duplicate.known', {
                                vendor: vendor.label,
                              })
                            : ''
                        }
                      >
                        <Card
                          data-testid={`wallet-vendor-card-${vendor.id}`}
                          onClick={(): void => {
                            if (!isTaken) applyVendor(vendor.id);
                          }}
                          sx={{
                            cursor: isTaken ? 'not-allowed' : 'pointer',
                            opacity: isTaken ? 0.5 : 1,
                            border: isSelected ? `2px solid ${theme.vars?.palette.primary.main}` : undefined,
                            '&:hover': isTaken
                              ? undefined
                              : {
                                  borderColor: 'primary.main',
                                  boxShadow: '0 4px 20px rgba(0,0,0,0.1)',
                                },
                          }}
                        >
                          <Box
                            sx={{
                              aspectRatio: '4/3',
                              display: 'flex',
                              alignItems: 'center',
                              justifyContent: 'center',
                              bgcolor: vendor.cardBackground ?? 'action.hover',
                              color: vendor.logoColor,
                            }}
                          >
                            {Logo ? (
                              <Logo height={28} />
                            ) : (
                              <Typography variant="body2" sx={{color: 'text.secondary'}}>
                                {t('applications:onboarding.configure.details.wallet.vendor.custom')}
                              </Typography>
                            )}
                          </Box>
                          <Box sx={{px: 1.25, py: 0.75, borderTop: '1px solid', borderColor: 'divider'}}>
                            <Typography variant="body2" sx={{fontWeight: isSelected ? 600 : 500, textAlign: 'center'}}>
                              {vendor.id === CUSTOM_WALLET_VENDOR
                                ? t('applications:onboarding.configure.details.wallet.vendor.custom')
                                : vendor.label}
                            </Typography>
                          </Box>
                        </Card>
                      </Tooltip>
                    </Grid>
                  );
                })}
              </Grid>

              {isWalletCustom && (
                <TextField
                  labelPlacement="top"
                  label={t('applications:onboarding.configure.details.wallet.clientId.label')}
                  fullWidth
                  id="wallet-client-id-input"
                  value={customClientId}
                  error={isDuplicateWalletClientId}
                  placeholder={t('applications:onboarding.configure.details.wallet.clientId.placeholder')}
                  helperText={t('applications:onboarding.configure.details.wallet.clientId.helperText')}
                  onChange={(e): void => applyCustomClientId(e.target.value)}
                />
              )}

              {isDuplicateWalletClientId && (
                <Alert severity="warning" data-testid="wallet-duplicate-client-id-alert">
                  {isWalletCustom
                    ? t('applications:onboarding.configure.details.wallet.duplicate.custom')
                    : t('applications:onboarding.configure.details.wallet.duplicate.known', {
                        vendor: selectedVendor?.label ?? '',
                      })}
                </Alert>
              )}

              {isWalletCustom && (
                <Controller
                  name="deeplink"
                  control={control}
                  render={({field}) => (
                    <TextField
                      labelPlacement="top"
                      label={t('applications:onboarding.configure.details.deeplink.label')}
                      required
                      {...field}
                      fullWidth
                      id="wallet-deeplink-input"
                      placeholder={t('applications:onboarding.configure.details.deeplink.placeholder')}
                      error={!!errors.deeplink}
                      helperText={
                        errors.deeplink?.message ?? t('applications:onboarding.configure.details.deeplink.helperText')
                      }
                    />
                  )}
                />
              )}
            </>
          )}
        </>
      )}

      {/* URLs - hosting/callback URL fields and/or the redirect URI editor below, whichever
          apply, sharing a single title since both are URL configuration for the same app. */}
      {(effectiveConfigurationType === ApplicationCreateFlowConfiguration.URL || effectiveIsRedirectCapable) && (
        <Stack spacing={3}>
          <Typography variant="h1" gutterBottom>
            {t('applications:onboarding.configure.details.urls.title', 'URLs')}
          </Typography>

          {effectiveConfigurationType === ApplicationCreateFlowConfiguration.URL && (
            <Stack spacing={3}>
              {/* Hosting URL */}
              <Controller
                name="hostingUrl"
                control={control}
                render={({field}) => (
                  <TextField
                    labelPlacement="top"
                    label={t('applications:onboarding.configure.details.hostingUrl.label')}
                    required
                    {...field}
                    fullWidth
                    id="hosting-url-input"
                    placeholder={t('applications:onboarding.configure.details.hostingUrl.placeholder')}
                    error={!!errors.hostingUrl}
                    helperText={
                      errors.hostingUrl?.message ?? t('applications:onboarding.configure.details.hostingUrl.helperText')
                    }
                  />
                )}
              />

              {/* After Sign-in URL (Callback URL) */}
              <Stack spacing={2}>
                <FormControl component="fieldset">
                  <FormLabel id="callback-url-label">
                    {t('applications:onboarding.configure.details.callbackUrl.label')}
                  </FormLabel>
                  <Controller
                    name="callbackMode"
                    control={control}
                    render={({field}) => (
                      <RadioGroup {...field} aria-labelledby="callback-url-label">
                        <FormControlLabel
                          value="same"
                          control={<Radio />}
                          label={
                            <Stack direction="row" spacing={1} sx={{alignItems: 'center'}}>
                              <Typography variant="body1">
                                {t('applications:onboarding.configure.details.callbackMode.same')}
                              </Typography>
                              {defaultHostDisplay && (
                                <Typography variant="body2" sx={{color: 'text.secondary'}}>
                                  ({defaultHostDisplay})
                                </Typography>
                              )}
                            </Stack>
                          }
                        />
                        <FormControlLabel
                          value="custom"
                          control={<Radio />}
                          label={t('applications:onboarding.configure.details.callbackMode.custom')}
                        />
                      </RadioGroup>
                    )}
                  />
                </FormControl>

                {callbackMode === 'custom' && (
                  <Controller
                    name="callbackUrl"
                    control={control}
                    render={({field}) => (
                      <TextField
                        labelPlacement="top"
                        label={t('applications:onboarding.configure.details.callbackUrl.label')}
                        {...field}
                        fullWidth
                        id="callback-url-input"
                        placeholder={t('applications:onboarding.configure.details.callbackUrl.placeholder')}
                        error={!!errors.callbackUrl}
                        helperText={
                          errors.callbackUrl?.message ??
                          t('applications:onboarding.configure.details.callbackUrl.helperText')
                        }
                      />
                    )}
                  />
                )}

                <Alert severity="info">{t('applications:onboarding.configure.details.callbackUrl.info')}</Alert>
              </Stack>
            </Stack>
          )}

          {effectiveIsRedirectCapable && <ConfigureRedirectUris redirectUriRequired={isRedirectUriRequired} />}
        </Stack>
      )}

      {/* Passkey Relying Party Configuration */}
      {isPasskeyConfigEnabled && (
        <Stack spacing={2}>
          <Typography variant="h1" gutterBottom>
            {t('applications:onboarding.configure.details.passkey.title') || 'Passkeys'}
          </Typography>
          <Controller
            name="relyingPartyId"
            control={control}
            render={({field}) => (
              <TextField
                labelPlacement="top"
                label={t('applications:onboarding.configure.details.relyingPartyId.label') || 'Relying party ID'}
                required={isEmbeddedApproach}
                {...field}
                fullWidth
                id="relying-party-id-input"
                placeholder={
                  t('applications:onboarding.configure.details.relyingPartyId.placeholder') || 'e.g., example.com'
                }
                error={!!errors.relyingPartyId}
                helperText={
                  errors.relyingPartyId?.message ??
                  (isEmbeddedApproach
                    ? t(
                        'applications:onboarding.configure.details.relyingPartyId.embeddedHelperText',
                        'The domain of your application, where users create and use their passkeys.',
                      )
                    : t(
                        'applications:onboarding.configure.details.relyingPartyId.helperText',
                        'The domain where the passkey is valid. Leave empty to use the host of the sign-in page.',
                      ))
                }
              />
            )}
          />
          <Controller
            name="relyingPartyName"
            control={control}
            render={({field}) => (
              <TextField
                labelPlacement="top"
                label={t('applications:onboarding.configure.details.relyingPartyName.label') || 'Relying party name'}
                required
                {...field}
                fullWidth
                id="relying-party-name-input"
                placeholder={
                  t('applications:onboarding.configure.details.relyingPartyName.placeholder') || 'e.g., My App'
                }
                error={!!errors.relyingPartyName}
                helperText={
                  errors.relyingPartyName?.message ??
                  t('applications:onboarding.configure.details.relyingPartyName.helperText')
                }
              />
            )}
          />
        </Stack>
      )}
    </Stack>
  );
}
