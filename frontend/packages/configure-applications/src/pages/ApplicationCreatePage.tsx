// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {DocumentTitle, FullScreenCreationWizardLayout, QueryErrorNotice} from '@thunderid/components';
import {AuthenticatorTypes, IdentityProviderTypes, useIdentityProviders} from '@thunderid/configure-connections';
import {GatePreview, VIEWPORT_WIDTHS, VIEWPORT_HEIGHTS} from '@thunderid/configure-design';
import {
  type BasicFlowDefinition,
  generateFlowGraph,
  getFlowPromptComponentsSequence,
  resolveApplicationMeta,
  resolveTemplatesDeep,
  useCreateFlow,
  useDeleteFlow,
  useGetFlowById,
} from '@thunderid/configure-flows';
import {
  OrganizationUnitPickerScreen,
  useGetOrganizationUnit,
  useGetOrganizationUnits,
  useHasMultipleOUs,
} from '@thunderid/configure-organization-units';
import {
  isRowEmpty,
  SettingsQueryKeys,
  useGetServerConfigSection,
  useUpdateServerConfigSection,
  type CorsValue,
} from '@thunderid/configure-settings';
import {useGetUserTypes} from '@thunderid/configure-user-types';
import {ManagedTypes, useManagedProjectId, useProjectScope} from '@thunderid/configure-projects';
import {useCapabilitiesContext, useToast} from '@thunderid/contexts';
import {DefaultTheme, useGetTheme, type Theme} from '@thunderid/design';
import {useTemplateLiteralResolver} from '@thunderid/hooks';
import {useLogger} from '@thunderid/logger/react';
import type {EmbeddedFlowComponent} from '@thunderid/react';
import {getErrorMessage} from '@thunderid/utils';
import {Alert, Box, Button, CircularProgress, IconButton, Typography} from '@wso2/oxygen-ui';
import {ChevronLeft, ChevronRight, Home} from '@wso2/oxygen-ui-icons-react';
import type {JSX} from 'react';
import {useState, useCallback, useEffect, useMemo, useRef} from 'react';
import {useTranslation} from 'react-i18next';
import {Navigate, useNavigate} from 'react-router';
import useCreateApplication from '../api/useCreateApplication';
import useGetApplications from '../api/useGetApplications';
import ConfigureMetadataDocument from '../components/create-application/cimd/ConfigureMetadataDocument';
import ConfigureSecuritySettings from '../components/create-application/configure-security-settings/ConfigureSecuritySettings';
import ConfigureApplicationDetails from '../components/create-application/ConfigureApplicationDetails';
import ConfigureDesign from '../components/create-application/ConfigureDesign';
import ConfigureDetails from '../components/create-application/ConfigureDetails';
import ConfigureMcpClientIdentity from '../components/create-application/mcp/ConfigureMcpClientIdentity';
import ConfigureMcpClientType from '../components/create-application/mcp/ConfigureMcpClientType';
import ApplicationConstants from '../constants/application-constants';
import TemplateConstants from '../constants/template-constants';
import useApplicationCreate from '../contexts/ApplicationCreate/useApplicationCreate';
import useApplicationRoutes from '../hooks/useApplicationRoutes';
import type {Application, ApplicationType} from '../models/application';
import {
  ApplicationCreateFlowConfiguration,
  ApplicationCreateFlowSignInApproach,
  ApplicationCreateFlowStep,
  OrganizationUnitDefaultItem,
} from '../models/application-create-flow';
import {PlatformApplicationTemplate, TechnologyApplicationTemplate} from '../models/application-templates';
import {McpClientIdentityModes} from '../models/cimd';
import type {CimdPreview, McpClientIdentityMode} from '../models/cimd';
import {McpClientTypes} from '../models/mcp-client';
import type {OAuth2Config} from '../models/oauth';
import {OAuth2GrantTypes, TokenEndpointAuthMethods} from '../models/oauth';
import type {CreateApplicationRequest} from '../models/requests';
import getApplicationErrorMessage from '../utils/getApplicationErrorMessage';
import getConfigurationTypeFromTemplate from '../utils/getConfigurationTypeFromTemplate';
import isRedirectCapableTemplate from '../utils/isRedirectCapableTemplate';
import mergeCorsOrigins from '../utils/mergeCorsOrigins';
import resolveApplicationType from '../utils/resolveApplicationType';
import resolveCreationFlow from '../utils/resolveCreationFlow';
import resolveRedirectUris from '../utils/resolveRedirectUris';

/**
 * Props for the {@link ApplicationCreatePage} component.
 */
export interface ApplicationCreatePageProps {
  /**
   * Whether an application is created in a project only. When set, the page returns to the list outside a selected
   * project, since an application created there would be refused.
   */
  createInProjectsOnly?: boolean;
}

export default function ApplicationCreatePage({createInProjectsOnly = false}: ApplicationCreatePageProps): JSX.Element {
  const routes = useApplicationRoutes();
  const {t} = useTranslation();
  const {showToast} = useToast();
  const {resolveAll} = useTemplateLiteralResolver();

  const {
    currentStep,
    setCurrentStep,
    appName,
    setAppName,
    ouId,
    setOuId,
    themeId,
    setThemeId,
    selectedTheme,
    setSelectedTheme,
    layoutId,
    setLayoutId,
    setSelectedLayout,
    appLogo,
    setAppLogo,
    integrations,
    isEmailOtpMfaEnabled,
    isSmsOtpMfaEnabled,
    isTotpMfaEnabled,
    smsOtpSenderId,
    selectedAuthFlow,
    setSelectedAuthFlow,
    signInApproach,
    setSignInApproach,
    registrationFlowId,
    isRegistrationFlowEnabled,
    recoveryFlowId,
    isRecoveryFlowEnabled,
    signOutFlowId,
    redirectUris,
    postLogoutRedirectUris,
    corsOrigins,
    ouDefaults,
    setOuDefaults,
    selectedTechnology,
    selectedPlatform,
    mcpClientType,
    setMcpClientType,
    mcpRedirectUris,
    setMcpRedirectUris,
    hostingUrl,
    setHostingUrl,
    callbackUrlFromConfig,
    setCallbackUrlFromConfig,
    relyingPartyId,
    relyingPartyName,
    selectedTemplateConfig,
    error,
    setError,
  } = useApplicationCreate();

  const isMcpClientTemplate = selectedTemplateConfig?.id === TemplateConstants.MCP_CLIENT_TEMPLATE_ID;

  const isCimdTemplate = selectedTemplateConfig?.id === TemplateConstants.CIMD_TEMPLATE_ID;
  const [mcpIdentityMode, setMcpIdentityMode] = useState<McpClientIdentityMode | null>(null);
  // Whether a user-delegated MCP client is created confidential (issued a client secret) rather than public.
  const [mcpConfidentialClient, setMcpConfidentialClient] = useState(false);
  const [cimdPreview, setCimdPreview] = useState<CimdPreview | null>(null);

  // The approved metadata document supplies the client's name, so the Details step starts from it.
  // A document always describes a client that acts for a signed-in user.
  const handleCimdPreviewChange = (preview: CimdPreview | null): void => {
    setError(null);
    setCimdPreview(preview);
    if (preview) {
      setAppName(preview.clientName);
      setMcpClientType(McpClientTypes.USER_DELEGATED);
    }
  };

  const steps: Record<ApplicationCreateFlowStep, {label: string; order: number}> = useMemo(
    () => ({
      ORGANIZATION_UNIT: {label: t('applications:onboarding.steps.organizationUnit', 'Organization unit'), order: 1},
      DETAILS: {label: t('applications:onboarding.steps.details'), order: 2},
      SECURITY: {label: t('applications:onboarding.steps.security'), order: 3},
      DESIGN: {label: t('applications:onboarding.steps.design'), order: 4},
      CONFIGURE: {
        label: t('applications:onboarding.steps.configure'),
        order: 6,
      },
      METADATA_DOCUMENT: {label: t('applications:onboarding.steps.metadataDocument', 'Metadata document'), order: 2},
      CLIENT_IDENTITY: {label: t('applications:onboarding.steps.clientIdentity', 'Client identity'), order: 2},
      CLIENT_TYPE: {label: t('applications:onboarding.steps.configure'), order: 3},
      COMPLETE: {label: t('applications:onboarding.steps.complete'), order: 7},
    }),
    [t],
  );
  const navigate = useNavigate();
  const logger = useLogger('ApplicationCreatePage');
  const createApplication = useCreateApplication();
  const {data: userTypesData} = useGetUserTypes();
  const {data: applicationsData} = useGetApplications({limit: 100, includeAll: true});
  const {data: corsConfigData} = useGetServerConfigSection<CorsValue>(SettingsQueryKeys.CORS);
  const updateCorsConfig = useUpdateServerConfigSection<CorsValue>(SettingsQueryKeys.CORS);
  const {can} = useCapabilitiesContext();
  const {projectId} = useProjectScope();
  // The project the generated sign-in flow goes to: none when the project does not manage flows.
  const flowProjectId = useManagedProjectId(ManagedTypes.FLOW);
  // Inside a project the application can go to any organization unit, picked on the organization
  // unit step. The step is offered only when there is more than one; otherwise the API places the
  // application in the system organization unit.
  const isInProject = Boolean(projectId);
  const ouLookup = useHasMultipleOUs(projectId);
  const {hasMultipleOUs, isLoading: isOuLoading} = ouLookup;
  const defaultOuId: string | undefined = isInProject
    ? ApplicationConstants.SYSTEM_ORGANIZATION_UNIT_ID
    : ouLookup.ouList[0]?.id;
  // When the project does not manage flows, the generated flow goes to the organization, in the system organization
  // unit the deployment configures. The project's placement listing names it first. Finish waits for it, and a
  // failed read is shown with a retry.
  const placementLookup = useGetOrganizationUnits(
    {limit: 1, offset: 0, projectId, placement: true},
    isInProject && !flowProjectId,
  );
  const systemOuId: string | undefined = placementLookup.data?.organizationUnits.find((ou) => ou.isSystem)?.id;
  // The organization unit picked for the application inside a project, if any.
  const pickedProjectOuId: string | undefined = isInProject && hasMultipleOUs ? ouId || undefined : undefined;

  const handleBackToTemplates = (): void => {
    void navigate(routes.applications.types());
  };

  // The organization unit whose defaults are offered on the Details step: the picked one when
  // there are multiple, or the deployment's sole one otherwise. Inside a project, the picked organization
  // unit, or the system one when there is none to pick from.
  const resolvedOuId: string | undefined = isInProject
    ? (pickedProjectOuId ?? defaultOuId)
    : hasMultipleOUs
      ? ouId || undefined
      : defaultOuId;
  const {data: resolvedOrganizationUnit} = useGetOrganizationUnit(resolvedOuId, Boolean(resolvedOuId));

  // When the Details step snapshots the organization unit's theme, the preview should reflect
  // that actual theme rather than staying unconfigured (the Design step, which normally seeds it,
  // doesn't run in that case).
  const ouThemeId = ouDefaults[OrganizationUnitDefaultItem.THEME] ? (resolvedOrganizationUnit?.themeId ?? '') : '';
  const {data: ouThemeDetails} = useGetTheme(ouThemeId);
  // Until a real theme is resolved (OU snapshot still loading, or the Design step hasn't run
  // yet), the preview falls back to the same DefaultTheme the actual gate uses (see
  // apps/gate/src/hocs/withTheme.tsx) rather than sitting on a spinner or unstyled text.
  const previewTheme: Theme | undefined =
    (ouDefaults[OrganizationUnitDefaultItem.THEME] ? ouThemeDetails?.theme : selectedTheme) ?? undefined;

  // Client ids already in use, so the wallet step can flag a duplicate before submission.
  const existingClientIds = useMemo(
    (): string[] =>
      (applicationsData?.applications ?? [])
        .map((app) => app.clientId)
        .filter((clientId): clientId is string => Boolean(clientId)),
    [applicationsData],
  );

  // Application names already in use, so the details step can flag a duplicate before submission.
  const existingAppNames = useMemo(
    (): string[] => (applicationsData?.applications ?? []).map((app) => app.name).filter(Boolean),
    [applicationsData],
  );

  const [selectedUserTypes, setSelectedUserTypes] = useState<string[]>([]);
  // Names the server rejected as duplicates (APP-1020) that weren't in the fetched existingAppNames
  // (e.g. beyond the pagination limit). Treated as additional existing names so the details step
  // flags them and blocks readiness until the name is edited, avoiding a resubmit-and-fail loop.
  const [rejectedAppNames, setRejectedAppNames] = useState<string[]>([]);
  // The applications query is invalidated on success and can briefly return the new application
  // while this wizard is still mounted for navigation.
  const [isCreationSubmitted, setIsCreationSubmitted] = useState(false);

  const knownAppNames = useMemo(
    (): string[] => [...existingAppNames, ...rejectedAppNames],
    [existingAppNames, rejectedAppNames],
  );

  const createFlow = useCreateFlow();
  const deleteFlow = useDeleteFlow();
  const {data: idpData} = useIdentityProviders();

  // Tracks the generated flow for the current inputs so failed creates can roll it back
  // and unchanged retries can reuse it without creating a duplicate.
  const generatedFlowRef = useRef<{inputsKey: string; flowId: string} | null>(null);

  // The generated flow that was pushed into selectedAuthFlow. Setting selectedAuthFlow back to null
  // on rollback would clear the create error the user has to act on (the provider clears it whenever
  // the form fingerprint changes), so the dead id is filtered out at submit time instead.
  const generatedSelectionIdRef = useRef<string | null>(null);

  const hasEnabledIntegrations = useMemo((): boolean => Object.values(integrations).some(Boolean), [integrations]);

  const previewFlowId: string | undefined =
    !hasEnabledIntegrations && selectedAuthFlow ? selectedAuthFlow.id : undefined;
  const {data: previewFlow, isLoading: isPreviewFlowLoading} = useGetFlowById(previewFlowId, Boolean(previewFlowId));

  // The raw graph both preview sources below walk carries unresolved `{{ meta(application.*) }}` /
  // `{{ t(...) }}` placeholders (the app isn't created yet, so there's no persisted Application to
  // resolve them against), so they're resolved here from the wizard's own in-progress details,
  // mirroring SimulationStepPreview's themed preview.
  const previewApplicationMeta = useMemo(
    (): Application => ({name: appName, logoUrl: appLogo ?? undefined}) as unknown as Application,
    [appName, appLogo],
  );

  // The wizard's own generated preview, as a sequence of screens: the primary sign-in screen, then
  // whatever screen(s) sequentially follow it (an MFA challenge, a magic-link "check your email"
  // wait screen, etc). Walks the exact same flow generateFlowGraph would submit on Continue — via
  // the same getFlowPromptComponentsSequence walker the pre-configured-flow case below uses — so
  // this preview can never drift from what toggling an auth method actually produces.
  const generatedPreviewScreens = useMemo((): EmbeddedFlowComponent[][] => {
    const availableIntegrations = idpData ?? [];
    const googleProvider = availableIntegrations.find((idp) => idp.type === IdentityProviderTypes.GOOGLE);
    const githubProvider = availableIntegrations.find((idp) => idp.type === IdentityProviderTypes.GITHUB);

    const generatedFlow = generateFlowGraph({
      appName,
      hasCredentialsAuth: integrations[AuthenticatorTypes.CREDENTIALS_AUTH] ?? false,
      hasPasskey: integrations[AuthenticatorTypes.PASSKEY] ?? false,
      hasMagicLink: integrations[AuthenticatorTypes.MAGIC_LINK] ?? false,
      googleIdpId: integrations[googleProvider?.id ?? ''] ? googleProvider?.id : undefined,
      githubIdpId: integrations[githubProvider?.id ?? ''] ? githubProvider?.id : undefined,
      hasSmsOtp: integrations['sms-otp'] ?? false,
      relyingPartyId: relyingPartyId || undefined,
      relyingPartyName: relyingPartyName || appName,
      hasEmailOtpMfa: isEmailOtpMfaEnabled,
      hasSmsOtpMfa: isSmsOtpMfaEnabled,
      smsOtpSenderId,
      hasTotpMfa: isTotpMfaEnabled,
    });

    const screens = getFlowPromptComponentsSequence(generatedFlow) ?? [[]];
    return screens.map(
      (screen) =>
        resolveTemplatesDeep(
          resolveApplicationMeta(screen, previewApplicationMeta),
          (raw: string) => resolveAll(raw, {t}) ?? raw,
        ) as EmbeddedFlowComponent[],
    );
  }, [
    appName,
    integrations,
    idpData,
    relyingPartyId,
    relyingPartyName,
    isEmailOtpMfaEnabled,
    isSmsOtpMfaEnabled,
    isTotpMfaEnabled,
    smsOtpSenderId,
    previewApplicationMeta,
    resolveAll,
    t,
  ]);

  // A manually-selected pre-configured flow's own screens, walked directly from its graph — may
  // have any number of sequential screens (e.g. a hand-built multi-step flow).
  const externalFlowScreens = useMemo((): EmbeddedFlowComponent[][] | null => {
    const screens = getFlowPromptComponentsSequence(previewFlow);
    if (!screens) return screens;
    return screens.map(
      (screen) =>
        resolveTemplatesDeep(
          resolveApplicationMeta(screen, previewApplicationMeta),
          (raw: string) => resolveAll(raw, {t}) ?? raw,
        ) as EmbeddedFlowComponent[],
    );
  }, [previewFlow, previewApplicationMeta, resolveAll, t]);

  const allPreviewScreens: EmbeddedFlowComponent[][] = (hasEnabledIntegrations || !selectedAuthFlow
    ? generatedPreviewScreens
    : externalFlowScreens) ?? [[]];
  const totalPreviewSteps = allPreviewScreens.length;

  // Which preview screen is shown. Reset to the first screen on every wizard-step change AND
  // whenever the preview's underlying source changes (a different flow selected, or the toggled
  // integrations or second factors change) by adjusting state during render (React's recommended
  // alternative to an effect for this) rather than committing a stale, now out-of-range index first.
  const [previewStepIndex, setPreviewStepIndex] = useState(0);
  const [previewScreenStep, setPreviewScreenStep] = useState(currentStep);
  const previewSourceKey = `${selectedAuthFlow?.id ?? ''}|${JSON.stringify(integrations)}|${JSON.stringify([
    isEmailOtpMfaEnabled,
    isSmsOtpMfaEnabled,
    isTotpMfaEnabled,
  ])}`;
  const [previewScreenSourceKey, setPreviewScreenSourceKey] = useState(previewSourceKey);
  if (currentStep !== previewScreenStep || previewSourceKey !== previewScreenSourceKey) {
    setPreviewScreenStep(currentStep);
    setPreviewScreenSourceKey(previewSourceKey);
    setPreviewStepIndex(0);
  }

  const activePreviewMock = allPreviewScreens[previewStepIndex] ?? [];

  const [stepReady, setStepReady] = useState<Record<ApplicationCreateFlowStep, boolean>>({
    ORGANIZATION_UNIT: false,
    DETAILS: false,
    SECURITY: true,
    DESIGN: true,
    CONFIGURE: true,
    METADATA_DOCUMENT: false,
    CLIENT_IDENTITY: false,
    CLIENT_TYPE: false,
    COMPLETE: true,
  });

  const [walletClientId, setWalletClientId] = useState<string>('');

  // The template is chosen on the standalone selection page before this wizard mounts. If the
  // wizard is reached directly (e.g. a bookmarked URL) with no template, send the user back to it,
  // unless the page is leaving for the list because no project is selected.
  useEffect((): void => {
    if (selectedTemplateConfig || (createInProjectsOnly && !isInProject)) return;
    void navigate(routes.applications.types());
  }, [selectedTemplateConfig, createInProjectsOnly, isInProject, navigate, routes]);

  // Derive the OAuth config from the selected template's defaults, mirroring what the removed
  // in-wizard template step used to seed on mount.
  const oauthConfig = useMemo<OAuth2Config | null>(() => {
    if (!selectedTemplateConfig) return null;

    const oauthInboundConfig: OAuth2Config = selectedTemplateConfig.defaults?.inboundAuthConfig?.[0]?.config ?? {
      publicClient: false,
      pkceRequired: false,
      grantTypes: [],
      responseTypes: [],
      redirectUris: [],
      tokenEndpointAuthMethod: TokenEndpointAuthMethods.CLIENT_SECRET_BASIC,
    };

    return {
      publicClient: oauthInboundConfig.publicClient,
      pkceRequired: oauthInboundConfig.pkceRequired,
      grantTypes: [...oauthInboundConfig.grantTypes],
      responseTypes: [...(oauthInboundConfig.responseTypes ?? [])],
      redirectUris: oauthInboundConfig.redirectUris ? [...oauthInboundConfig.redirectUris] : [],
      tokenEndpointAuthMethod: oauthInboundConfig.tokenEndpointAuthMethod,
    };
  }, [selectedTemplateConfig]);

  const effectiveOauthConfig = useMemo(() => {
    if (!oauthConfig) return oauthConfig;
    let config: OAuth2Config = {
      ...oauthConfig,
      redirectUris: resolveRedirectUris(oauthConfig.redirectUris ?? [], callbackUrlFromConfig, redirectUris),
    };
    if (walletClientId.trim()) {
      config = {...config, clientId: walletClientId.trim()};
    }
    const validPostLogoutRedirectUris = postLogoutRedirectUris.map((uri) => uri.trim()).filter(Boolean);
    if (validPostLogoutRedirectUris.length > 0) {
      config = {...config, postLogoutRedirectUris: validPostLogoutRedirectUris};
    }
    return config;
  }, [oauthConfig, callbackUrlFromConfig, walletClientId, redirectUris, postLogoutRedirectUris]);

  const creationFlow = useMemo(() => resolveCreationFlow(selectedTemplateConfig), [selectedTemplateConfig]);

  // An MCP client registers from a metadata document only when its template offers the Client
  // identity step and the administrator chose the document on it.
  const isMcpCimdRegistration =
    isMcpClientTemplate &&
    creationFlow.steps.includes(ApplicationCreateFlowStep.CLIENT_IDENTITY) &&
    mcpIdentityMode === McpClientIdentityModes.METADATA_DOCUMENT;
  const isCimdRegistration = isCimdTemplate || isMcpCimdRegistration;

  // The organization unit is the wizard's first step whenever there's a choice to make. Single-OU
  // deployments never need it, so once that's known, skip straight past it.
  // A failed lookup says nothing about how many there are, so the step stays and shows the failure instead.
  useEffect((): void => {
    if (
      isOuLoading ||
      ouLookup.isError ||
      hasMultipleOUs ||
      currentStep !== ApplicationCreateFlowStep.ORGANIZATION_UNIT
    )
      return;
    const next = creationFlow.steps[creationFlow.steps.indexOf(ApplicationCreateFlowStep.ORGANIZATION_UNIT) + 1];
    if (next) setCurrentStep(next);
  }, [isOuLoading, ouLookup.isError, hasMultipleOUs, currentStep, creationFlow, setCurrentStep]);

  // The canonical application type, resolved once from the template, falling back to the OAuth
  // profile for legacy/custom templates without an explicit type.
  const resolvedApplicationType = useMemo<ApplicationType>(
    () => resolveApplicationType(selectedTemplateConfig?.type, oauthConfig ?? undefined),
    [selectedTemplateConfig, oauthConfig],
  );

  // Whether this template's flow ever presents a hosted sign-in screen at all. Templates without
  // a SECURITY step (e.g. machine-to-machine backends) never render one, so there's nothing for
  // the wizard's sign-in preview to reflect.
  const hasSecurityStep = useMemo(
    (): boolean => creationFlow.steps.includes(ApplicationCreateFlowStep.SECURITY),
    [creationFlow],
  );
  const allowsUserLogins =
    (creationFlow.allowsUserLogins ?? true) &&
    (!isMcpClientTemplate || mcpClientType === McpClientTypes.USER_DELEGATED);

  // Whether this template's flow ever presents a Design step at all. Templates without one (e.g.
  // machine-to-machine backends) have no theme/layout of their own, so inheriting the organization
  // unit's design defaults wouldn't apply to anything.
  const hasDesignStep = useMemo(
    (): boolean => creationFlow.steps.includes(ApplicationCreateFlowStep.DESIGN),
    [creationFlow],
  );

  // Browser-based SPAs are public clients that must use the redirect-based flow, so the
  // embedded (native) sign-in approach is not offered for them. Native mobile apps (both the
  // generic Mobile platform template and the individual Android/iOS/Flutter technology
  // templates) and digital wallets are also public clients but legitimately use app-native
  // flows, so they are excluded from this rule.
  const isBrowserSpaTemplate = useMemo((): boolean => {
    if (
      selectedPlatform === PlatformApplicationTemplate.MOBILE ||
      selectedPlatform === PlatformApplicationTemplate.WALLET ||
      selectedTechnology === TechnologyApplicationTemplate.ANDROID ||
      selectedTechnology === TechnologyApplicationTemplate.IOS ||
      selectedTechnology === TechnologyApplicationTemplate.FLUTTER
    ) {
      return false;
    }
    const oauthConfig = selectedTemplateConfig?.defaults?.inboundAuthConfig?.find(
      (config) => config.type === 'oauth2',
    )?.config;
    return oauthConfig?.publicClient === true;
  }, [selectedTemplateConfig, selectedPlatform, selectedTechnology]);

  // Wallets are OID4VCI issuance flows that redirect to a hosted page; there's no native UI to
  // embed, so unlike mobile apps they get no sign-in approach choice at all.
  const isWalletTemplate = selectedPlatform === PlatformApplicationTemplate.WALLET;

  // Reset to the redirect-based approach if the embedded approach isn't allowed but is currently
  // selected (e.g. after switching away from a BYOUI-capable template).
  useEffect((): void => {
    if (isBrowserSpaTemplate && signInApproach === ApplicationCreateFlowSignInApproach.EMBEDDED) {
      setSignInApproach(ApplicationCreateFlowSignInApproach.REDIRECT_BASED);
    }
  }, [isBrowserSpaTemplate, signInApproach, setSignInApproach]);

  // Whether the template needs any of the Configure step's fields (hosting/callback URL, deep
  // link, passkey relying party). Embedded (native) sign-in doesn't redirect to hosted pages, so
  // none of the redirect/callback-oriented configuration applies to it — only passkey relying
  // party details still apply, since those are required regardless of how the user reaches
  // sign-in. This must mirror ConfigureDetails' own effectiveConfigurationType/
  // effectiveIsRedirectCapable so the step is skipped exactly when that step would render nothing.
  const needsConfigureFields = useMemo((): boolean => {
    const isPasskeyEnabled = !selectedAuthFlow && (integrations[AuthenticatorTypes.PASSKEY] ?? false);
    if (signInApproach === ApplicationCreateFlowSignInApproach.EMBEDDED) {
      return isPasskeyEnabled;
    }
    return (
      getConfigurationTypeFromTemplate(selectedTemplateConfig) !== ApplicationCreateFlowConfiguration.NONE ||
      isRedirectCapableTemplate(selectedTemplateConfig) ||
      isPasskeyEnabled
    );
  }, [selectedTemplateConfig, integrations, selectedAuthFlow, signInApproach]);

  // Browser SPAs are redirect-only (see isBrowserSpaTemplate above) and wallets are redirect-only
  // for a different reason (see isWalletTemplate above), so neither has anything to choose between
  // hosted pages and a custom UI — the Design step shows the picker for every other template.
  const showApproachSection = !isBrowserSpaTemplate && !isWalletTemplate;

  // The Configure step shows whenever the template needs configuring (hosting/callback URL, deep
  // link, passkey relying party), independent of the sign-in approach picker, which now lives on
  // the Design step.
  const showConfigureStep = needsConfigureFields;

  const visibleSteps = useMemo((): ApplicationCreateFlowStep[] => {
    return creationFlow.steps.filter((step) => {
      // Single-OU deployments have no organization unit choice to make.
      if (step === ApplicationCreateFlowStep.ORGANIZATION_UNIT) return hasMultipleOUs;
      if (step === ApplicationCreateFlowStep.CONFIGURE) return showConfigureStep;
      // A metadata document already fixes the client type and redirect URIs.
      if (step === ApplicationCreateFlowStep.CLIENT_TYPE) return !isMcpCimdRegistration;
      // Nothing left to show once the Sign In section is snapshotted from the organization
      // unit's default — Sign Up/Recovery/Sign Out live elsewhere and aren't configured here.
      if (step === ApplicationCreateFlowStep.SECURITY) return !ouDefaults[OrganizationUnitDefaultItem.SIGN_IN];
      // The Design step also hosts the sign-in approach picker, so it stays visible whenever
      // that picker is offered, regardless of the organization unit's theme/layout defaults.
      // Otherwise, nothing is left to show once every design default the organization unit
      // actually has (theme and/or layout) is snapshotted. An item the unit has no value for was
      // never available to opt into, so it shouldn't keep this step visible.
      if (step === ApplicationCreateFlowStep.DESIGN) {
        // Wallets have no approach picker but still need a theme for their hosted issuance pages,
        // so they also always keep this step regardless of the organization unit's design defaults.
        if (showApproachSection || isWalletTemplate) return true;
        const availableDesignItems = [OrganizationUnitDefaultItem.THEME, OrganizationUnitDefaultItem.LAYOUT].filter(
          (item) =>
            item === OrganizationUnitDefaultItem.THEME
              ? Boolean(resolvedOrganizationUnit?.themeId)
              : Boolean(resolvedOrganizationUnit?.layoutId),
        );
        return !(availableDesignItems.length > 0 && availableDesignItems.every((item) => ouDefaults[item]));
      }
      // COMPLETE is never rendered as a wizard step: the client secret is shown as a popup on the
      // created application's detail page instead, so it's filtered out of visibleSteps here.
      if (step === ApplicationCreateFlowStep.COMPLETE) return false;
      return true;
    });
  }, [
    creationFlow,
    hasMultipleOUs,
    showConfigureStep,
    showApproachSection,
    isWalletTemplate,
    ouDefaults,
    resolvedOrganizationUnit,
    isMcpCimdRegistration,
  ]);

  const handleClose = (): void => {
    void navigate(routes.applications.list());
  };

  const handleLogoSelect = (logoUrl: string): void => {
    setAppLogo(logoUrl);
  };

  // Both of these feed the create payload but live in page state rather than the provider, so the
  // provider's form fingerprint doesn't cover them. Clear a stale create error here instead.
  const handleUserTypesChange = (userTypes: string[]): void => {
    setError(null);
    setSelectedUserTypes(userTypes);
  };

  const handleWalletClientIdChange = (clientId: string): void => {
    setError(null);
    setWalletClientId(clientId);
  };

  // Best-effort removal of a flow this wizard generated but never bound to an application. A failure
  // is logged only: the application error is what the user has to act on, so it must stay on screen.
  const rollbackGeneratedFlow = (generated: {inputsKey: string; flowId: string}): void => {
    // Dropped up front, not on success: while the delete is in flight the flow must not be reused,
    // or a fast retry would bind the application to a flow that is about to disappear.
    if (generatedFlowRef.current?.flowId === generated.flowId) {
      generatedFlowRef.current = null;
    }

    deleteFlow.mutate(generated.flowId, {
      onError: (err: Error) => {
        logger.error('Failed to roll back the generated sign-in flow', {error: err, flowId: generated.flowId});
        generatedFlowRef.current ??= generated;
      },
    });
  };

  // True while a generated flow that selectedAuthFlow still points at is rolled back or being rolled
  // back: the memo drops it when the delete fires and restores it only if that delete fails.
  const isRolledBackGeneratedFlow = (flowId: string | undefined): boolean =>
    Boolean(flowId) && generatedSelectionIdRef.current === flowId && generatedFlowRef.current?.flowId !== flowId;

  // A known client chosen on the Client identity step registers from its validated document at once, so the
  // approved document is passed in rather than read from state that hasn't updated yet.
  const handleCreateApplication = (
    skipOAuthConfig = false,
    overrideFlowId?: string,
    knownClientDocument?: CimdPreview,
  ): void => {
    const approvedCimd: CimdPreview | null = knownClientDocument ?? cimdPreview;
    const registersFromDocument = Boolean(knownClientDocument) || isCimdRegistration;
    setError(null);

    const includesSecurity = hasSecurityStep;
    const includesDesign = creationFlow.steps.includes(ApplicationCreateFlowStep.DESIGN);

    // Each organization-unit-defaultable item resolves to either a snapshot of the organization
    // unit's current value (when its Details-step toggle is on) or the value built up elsewhere
    // in the wizard.
    const finalAuthFlowId: string | undefined = ouDefaults[OrganizationUnitDefaultItem.SIGN_IN]
      ? (resolvedOrganizationUnit?.authFlowId ?? undefined)
      : (overrideFlowId ?? (isRolledBackGeneratedFlow(selectedAuthFlow?.id) ? undefined : selectedAuthFlow?.id));
    const finalRegistrationFlowId: string | undefined = ouDefaults[OrganizationUnitDefaultItem.SIGN_UP]
      ? (resolvedOrganizationUnit?.registrationFlowId ?? undefined)
      : (registrationFlowId ?? undefined);
    const finalIsRegistrationFlowEnabled: boolean = ouDefaults[OrganizationUnitDefaultItem.SIGN_UP]
      ? Boolean(resolvedOrganizationUnit?.isRegistrationFlowEnabled)
      : isRegistrationFlowEnabled;
    const finalRecoveryFlowId: string | undefined = ouDefaults[OrganizationUnitDefaultItem.RECOVERY]
      ? (resolvedOrganizationUnit?.recoveryFlowId ?? undefined)
      : (recoveryFlowId ?? undefined);
    const finalIsRecoveryFlowEnabled: boolean = ouDefaults[OrganizationUnitDefaultItem.RECOVERY]
      ? Boolean(resolvedOrganizationUnit?.isRecoveryFlowEnabled)
      : isRecoveryFlowEnabled;
    const finalSignOutFlowId: string | undefined = ouDefaults[OrganizationUnitDefaultItem.SIGN_OUT]
      ? (resolvedOrganizationUnit?.signOutFlowId ?? undefined)
      : (signOutFlowId ?? undefined);
    const finalThemeId: string | undefined = ouDefaults[OrganizationUnitDefaultItem.THEME]
      ? (resolvedOrganizationUnit?.themeId ?? undefined)
      : (themeId ?? undefined);
    const finalLayoutId: string | undefined = ouDefaults[OrganizationUnitDefaultItem.LAYOUT]
      ? (resolvedOrganizationUnit?.layoutId ?? undefined)
      : (layoutId ?? undefined);

    // authFlowId is only required when the flow has user-facing sign-in steps
    if (includesSecurity && !finalAuthFlowId) {
      setError(t('onboarding.configure.SignInOptions.noFlowFound'));
      return;
    }

    const userTypes = userTypesData?.types ?? [];
    const allowedUserTypes = (() => {
      if (!allowsUserLogins) return undefined;
      if (userTypes.length === 1) return [userTypes[0].handle];
      if (userTypes.length > 1) return selectedUserTypes.length > 0 ? selectedUserTypes : undefined;
      return undefined;
    })();

    const effectiveOuId = isInProject ? pickedProjectOuId : hasMultipleOUs ? ouId : defaultOuId;

    const templateId = selectedTemplateConfig?.id;
    const finalTemplateId =
      templateId && signInApproach === ApplicationCreateFlowSignInApproach.EMBEDDED
        ? `${templateId}${TemplateConstants.EMBEDDED_SUFFIX}`
        : templateId;

    // The canonical application type resolved above. The MCP client template can resolve to two
    // types, so the machine-to-machine selection overrides it.
    // A metadata-document client can take any shape, so, like a DCR-registered client, it is custom.
    const applicationType: ApplicationType = isCimdTemplate
      ? 'custom'
      : isMcpClientTemplate && mcpClientType === McpClientTypes.M2M
        ? 'm2m'
        : resolvedApplicationType;

    // A metadata-document client stores the previewed OAuth values as returned, over the template's
    // seeded config: the URL is the client ID, and the redirect URIs, authentication method, grants
    // and keys come from the document.
    const cimdOAuth2Config: OAuth2Config | null =
      registersFromDocument && approvedCimd ? {...oauthConfig, ...approvedCimd.oauth2Config} : null;

    // The mcp-client template branches the oauth2 config off the template-seeded config (never
    // rebuilt from scratch): user-delegated keeps the seeded authorization_code/refresh_token/PKCE/
    // public-client shape and adds the collected redirect URIs, switching to a confidential client
    // when chosen; machine-to-machine overrides it to a confidential client_credentials shape with
    // no redirect URIs.
    const mcpOAuth2Config: OAuth2Config | null =
      isMcpClientTemplate && oauthConfig
        ? mcpClientType === McpClientTypes.M2M
          ? {
              ...oauthConfig,
              grantTypes: [OAuth2GrantTypes.CLIENT_CREDENTIALS],
              responseTypes: [],
              redirectUris: [],
              pkceRequired: false,
              publicClient: false,
              tokenEndpointAuthMethod: TokenEndpointAuthMethods.CLIENT_SECRET_BASIC,
            }
          : {
              ...oauthConfig,
              redirectUris: mcpRedirectUris.filter((uri) => uri.trim() !== ''),
              ...(mcpConfidentialClient && {
                publicClient: false,
                tokenEndpointAuthMethod: TokenEndpointAuthMethods.CLIENT_SECRET_BASIC,
              }),
            }
        : null;

    const applicationData: CreateApplicationRequest = {
      name: knownClientDocument?.clientName ?? appName,
      ...(hostingUrl && {url: hostingUrl}),
      ...(registersFromDocument &&
        approvedCimd && {
          ...(approvedCimd.clientUri && {url: approvedCimd.clientUri}),
          ...(approvedCimd.tosUri && {tosUri: approvedCimd.tosUri}),
          ...(approvedCimd.policyUri && {policyUri: approvedCimd.policyUri}),
          ...(approvedCimd.contacts.length > 0 && {contacts: approvedCimd.contacts}),
        }),
      ...(finalAuthFlowId && {authFlowId: finalAuthFlowId}),
      ...(isInProject && {projectId}),
      ...(effectiveOuId && {ouId: effectiveOuId}),
      ...(applicationType && {type: applicationType}),
      ...(finalTemplateId && {template: finalTemplateId}),
      ...(includesDesign && {
        logoUrl: appLogo ?? undefined,
        ...(finalThemeId && {themeId: finalThemeId}),
        ...(finalLayoutId && {layoutId: finalLayoutId}),
      }),
      // User attributes are not sent: the server derives them from the seeded scope-to-claims
      // mapping, intersected with the schemas of the allowed user types.
      ...(includesSecurity && {
        isRegistrationFlowEnabled: finalIsRegistrationFlowEnabled,
        ...(finalRegistrationFlowId && {registrationFlowId: finalRegistrationFlowId}),
        isRecoveryFlowEnabled: finalIsRecoveryFlowEnabled,
        ...(finalRecoveryFlowId && {recoveryFlowId: finalRecoveryFlowId}),
      }),
      ...(isMcpClientTemplate &&
        mcpClientType === McpClientTypes.USER_DELEGATED && {
          isRegistrationFlowEnabled: true,
        }),
      ...(finalSignOutFlowId && {signOutFlowId: finalSignOutFlowId}),
      ...(allowedUserTypes && {allowedUserTypes}),
      ...(!skipOAuthConfig && {
        inboundAuthConfig: [{type: 'oauth2', config: cimdOAuth2Config ?? mcpOAuth2Config ?? effectiveOauthConfig}],
      }),
    };

    setIsCreationSubmitted(true);
    createApplication.mutate(applicationData, {
      onSuccess: (createdApp: Application): void => {
        // CORS is a deployment-wide setting, not per-application, so origins entered on the
        // Configuration step are merged into the deployment's allow-list here rather than sent as
        // part of the application payload above. This is independent of application creation
        // succeeding, so it neither blocks nor is blocked by the navigation below.
        const corsAdditions = corsOrigins.filter((row) => !isRowEmpty(row));
        if (selectedTemplateConfig?.capabilities?.cors && can('serverconfig', 'update') && corsAdditions.length > 0) {
          updateCorsConfig.mutate(
            {
              data: mergeCorsOrigins(
                corsConfigData?.writable.allowedOrigins ?? [],
                corsConfigData?.readOnly.allowedOrigins ?? [],
                corsAdditions,
              ),
            },
            {
              // The application itself is already created and the wizard navigates away below, so
              // there is no form left to attach an inline error to and retrying here would risk a
              // second application. Name the one thing the admin has to redo instead, otherwise the
              // origins they entered are silently missing from the deployment's allow-list.
              onError: (err: Error) => {
                logger.error('Failed to merge the wizard CORS origins into the deployment allow-list', {
                  applicationId: createdApp.id,
                  error: err,
                });
                showToast(
                  t(
                    'applications:onboarding.configure.details.corsOrigins.saveError',
                    'The application was created, but its allowed origins were not saved. Add them under Settings, CORS.',
                  ),
                  'error',
                );
              },
            },
          );
        }

        const oauth2Config = createdApp.inboundAuthConfig?.find((config) => config.type === 'oauth2');
        const clientId = oauth2Config?.config?.clientId;
        const clientSecret = oauth2Config?.config?.clientSecret;
        const {flowSecret} = createdApp;
        // Backend / server-side apps receive a Flow Secret (top-level) even when they have no
        // OAuth client secret, so surface the save-secret popup for either credential.
        const hasSecret = Boolean(clientSecret) || Boolean(flowSecret);

        (async () => {
          if (hasSecret) {
            await navigate(routes.applications.detail(createdApp.id), {
              state: {justCreatedSecret: {appName, clientId, clientSecret, flowSecret}},
            });
          } else {
            await navigate(routes.applications.detail(createdApp.id));
          }
        })().catch((_error: unknown) => {
          logger.error('Failed to navigate to application details', {error: _error, applicationId: createdApp.id});
        });
      },
      onError: (err: Error) => {
        setIsCreationSubmitted(false);
        // The client-side pre-check can miss names beyond the fetched list; when the backend rejects
        // a name as a duplicate, record it so the details step flags it and stays un-ready until the
        // name is edited (preventing a resubmit-and-fail loop), then return there.
        // getApplicationErrorMessage resolves the errors.APP-1020 message for this case (and the
        // generic message otherwise).
        const errorCode = (err as {response?: {data?: {code?: string}}})?.response?.data?.code;
        if (errorCode === ApplicationConstants.DUPLICATE_APP_NAME_ERROR_CODE) {
          setRejectedAppNames((prev) => (prev.includes(appName) ? prev : [...prev, appName]));
          setCurrentStep(ApplicationCreateFlowStep.DETAILS);
        }
        setError(
          getApplicationErrorMessage(
            err,
            (key, options) => t(key.includes(':') ? key : `applications:${key}`, options),
            'create.error',
            'Failed to create application. Please try again.',
          ),
        );

        // The flow was persisted before the application, so a failure here leaves it orphaned.
        const generated = generatedFlowRef.current;
        if (generated) {
          rollbackGeneratedFlow(generated);
        }
      },
    });
  };

  const ensureFlowAndCreateApplication = (skipOAuthConfig = false): void => {
    const hasEnabledIntegrations = Object.values(integrations).some((v) => v);

    // A selected flow only short-circuits generation when it's a genuine manual pick (no
    // integrations enabled). Otherwise it's an auto-match riding along with active toggles, and
    // must still be regenerated below so MFA settings aren't silently dropped.
    if (selectedAuthFlow && !hasEnabledIntegrations && !isRolledBackGeneratedFlow(selectedAuthFlow.id)) {
      handleCreateApplication(skipOAuthConfig);
      return;
    }

    if (hasEnabledIntegrations) {
      const availableIntegrations = idpData ?? [];
      const googleProvider = availableIntegrations.find((idp) => idp.type === IdentityProviderTypes.GOOGLE);
      const githubProvider = availableIntegrations.find((idp) => idp.type === IdentityProviderTypes.GITHUB);

      const flowInputs = {
        appName,
        hasCredentialsAuth: integrations[AuthenticatorTypes.CREDENTIALS_AUTH] ?? false,
        hasPasskey: integrations[AuthenticatorTypes.PASSKEY] ?? false,
        hasMagicLink: integrations[AuthenticatorTypes.MAGIC_LINK] ?? false,
        googleIdpId: integrations[googleProvider?.id ?? ''] ? googleProvider?.id : undefined,
        githubIdpId: integrations[githubProvider?.id ?? ''] ? githubProvider?.id : undefined,
        hasSmsOtp: integrations['sms-otp'] ?? false,
        relyingPartyId: relyingPartyId || undefined,
        relyingPartyName: relyingPartyName || appName,
        hasEmailOtpMfa: isEmailOtpMfaEnabled,
        hasSmsOtpMfa: isSmsOtpMfaEnabled,
        smsOtpSenderId,
        hasTotpMfa: isTotpMfaEnabled,
      };

      // The generated flow belongs to the same project or organization unit as the application. When the
      // project does not manage flows, it goes to the organization, in the system organization unit.
      const flowOuId = flowProjectId
        ? pickedProjectOuId
        : isInProject
          ? systemOuId
          : !hasMultipleOUs
            ? defaultOuId
            : ouId;
      if (!flowProjectId && !flowOuId) {
        setError(t('flows:create.organizationUnit.required', 'Organization unit is required'));
        return;
      }
      const flowScope = flowProjectId
        ? {projectId: flowProjectId, ...(flowOuId && {ouId: flowOuId})}
        : {ouId: flowOuId};

      // Generation randomizes the flow handle so retries never collide, which also means a retry
      // always mints a duplicate. Keying the generated flow on its inputs and owning scope is what
      // makes the retry reuse it: same inputs, same scope, same flow.
      const inputsKey = JSON.stringify({...flowInputs, ...flowScope});
      const memoizedFlow = generatedFlowRef.current;

      if (memoizedFlow?.inputsKey === inputsKey) {
        handleCreateApplication(skipOAuthConfig, memoizedFlow.flowId);
        return;
      }

      // The inputs (or the organization unit) changed since the last attempt, so the flow
      // generated then is stale and unreferenced.
      if (memoizedFlow) {
        rollbackGeneratedFlow(memoizedFlow);
      }

      const generatedFlowRequest = {...generateFlowGraph(flowInputs), ...flowScope};

      createFlow.mutate(generatedFlowRequest, {
        onSuccess: (savedFlow) => {
          generatedFlowRef.current = {inputsKey, flowId: savedFlow.id};
          generatedSelectionIdRef.current = savedFlow.id;

          // We cast because BasicFlowDefinition is a subset of FlowDefinitionResponse
          setSelectedAuthFlow(savedFlow as unknown as BasicFlowDefinition);

          // Proceed to create application with the newly generated flow
          handleCreateApplication(skipOAuthConfig, savedFlow.id);
        },
        onError: (err) => {
          setError(
            getErrorMessage(
              err,
              (key, options) => t(key.includes(':') ? key : `flows:${key}`, options),
              'applications:create.flowGenerationError',
              'Failed to generate the authentication flow. Please try again.',
            ),
          );
        },
      });
    } else {
      // If no integrations selected, try to create application (will fail validation if flow required)
      handleCreateApplication(skipOAuthConfig);
    }
  };

  const handleNextStep = (): void => {
    // DETAILS has a special wait condition for OU loading
    if (currentStep === ApplicationCreateFlowStep.DETAILS && isOuLoading) return;

    const idx = visibleSteps.indexOf(currentStep);
    const next = visibleSteps[idx + 1];

    if (next === undefined) {
      // No more visible steps → create the application
      const skipOAuth = signInApproach === ApplicationCreateFlowSignInApproach.EMBEDDED;

      if (hasSecurityStep && !ouDefaults[OrganizationUnitDefaultItem.SIGN_IN]) {
        // user-facing flow → may need to generate the auth flow from integrations
        ensureFlowAndCreateApplication(skipOAuth);
      } else {
        // OU-default sign-in flow or m2m flow → no integrations; nothing to generate
        handleCreateApplication(skipOAuth);
      }
    } else {
      setCurrentStep(next);
    }
  };

  const handlePrevStep = (): void => {
    const idx = visibleSteps.indexOf(currentStep);
    const prev = visibleSteps[idx - 1];
    if (prev) setCurrentStep(prev);
  };

  const handleStepReadyChange = useCallback((step: ApplicationCreateFlowStep, isReady: boolean): void => {
    setStepReady((prev) => ({
      ...prev,
      [step]: isReady,
    }));
  }, []);

  const handleDetailsStepReadyChange = useCallback(
    (isReady: boolean): void => {
      handleStepReadyChange(ApplicationCreateFlowStep.DETAILS, isReady);
    },
    [handleStepReadyChange],
  );

  const handleDesignStepReadyChange = useCallback(
    (isReady: boolean): void => {
      handleStepReadyChange(ApplicationCreateFlowStep.DESIGN, isReady);
    },
    [handleStepReadyChange],
  );

  const handleSecurityStepReadyChange = useCallback(
    (isReady: boolean): void => {
      handleStepReadyChange(ApplicationCreateFlowStep.SECURITY, isReady);
    },
    [handleStepReadyChange],
  );

  const handleConfigureStepReadyChange = useCallback(
    (isReady: boolean): void => {
      handleStepReadyChange(ApplicationCreateFlowStep.CONFIGURE, isReady);
    },
    [handleStepReadyChange],
  );

  // A known client skips the remaining steps: its document supplies the name, and it always acts for a user.
  const handleKnownClientSelect = (document: CimdPreview): void => {
    setError(null);
    setCimdPreview(document);
    setAppName(document.clientName);
    setMcpClientType(McpClientTypes.USER_DELEGATED);
    handleCreateApplication(false, undefined, document);
  };

  const handleClientIdentityStepReadyChange = useCallback(
    (isReady: boolean): void => {
      handleStepReadyChange(ApplicationCreateFlowStep.CLIENT_IDENTITY, isReady);
    },
    [handleStepReadyChange],
  );

  const handleMetadataDocumentStepReadyChange = useCallback(
    (isReady: boolean): void => {
      handleStepReadyChange(ApplicationCreateFlowStep.METADATA_DOCUMENT, isReady);
    },
    [handleStepReadyChange],
  );

  const handleClientTypeStepReadyChange = useCallback(
    (isReady: boolean): void => {
      handleStepReadyChange(ApplicationCreateFlowStep.CLIENT_TYPE, isReady);
    },
    [handleStepReadyChange],
  );

  const renderStepContent = (): JSX.Element | null => {
    switch (currentStep) {
      case ApplicationCreateFlowStep.DETAILS:
        return (
          <ConfigureApplicationDetails
            hasMultipleOUs={hasMultipleOUs}
            selectedOuId={ouId}
            onChangeOu={() => setCurrentStep(ApplicationCreateFlowStep.ORGANIZATION_UNIT)}
            resolvedOuId={resolvedOuId}
            appName={appName}
            onAppNameChange={setAppName}
            appLogo={appLogo}
            onLogoSelect={handleLogoSelect}
            ouDefaults={ouDefaults}
            onOuDefaultsChange={setOuDefaults}
            hasSecurityStep={hasSecurityStep}
            hasDesignStep={hasDesignStep}
            allowsUserLogins={allowsUserLogins}
            userTypes={userTypesData?.types ?? []}
            selectedUserTypes={selectedUserTypes}
            onUserTypesChange={handleUserTypesChange}
            onReadyChange={handleDetailsStepReadyChange}
            existingAppNames={isCreationSubmitted ? knownAppNames.filter((name) => name !== appName) : knownAppNames}
          />
        );

      case ApplicationCreateFlowStep.CLIENT_IDENTITY:
        return (
          <ConfigureMcpClientIdentity
            knownClients={selectedTemplateConfig?.metadataDocumentClients ?? []}
            onKnownClientSelect={handleKnownClientSelect}
            isRegistering={createApplication.isPending}
            mode={mcpIdentityMode}
            onModeChange={(mode) => {
              setError(null);
              setMcpIdentityMode(mode);
            }}
            preview={cimdPreview}
            onPreviewChange={handleCimdPreviewChange}
            onReadyChange={handleClientIdentityStepReadyChange}
          />
        );

      case ApplicationCreateFlowStep.METADATA_DOCUMENT:
        return (
          <ConfigureMetadataDocument
            knownClients={selectedTemplateConfig?.metadataDocumentClients ?? []}
            preview={cimdPreview}
            onPreviewChange={handleCimdPreviewChange}
            onReadyChange={handleMetadataDocumentStepReadyChange}
          />
        );

      case ApplicationCreateFlowStep.CLIENT_TYPE:
        return (
          <ConfigureMcpClientType
            selectedType={mcpClientType}
            onSelect={setMcpClientType}
            redirectUris={mcpRedirectUris}
            onRedirectUrisChange={setMcpRedirectUris}
            confidentialClient={mcpConfidentialClient}
            onConfidentialClientChange={setMcpConfidentialClient}
            onReadyChange={handleClientTypeStepReadyChange}
          />
        );

      case ApplicationCreateFlowStep.DESIGN:
        return (
          <ConfigureDesign
            themeId={themeId}
            layoutId={layoutId}
            onThemeSelect={(id, config) => {
              setThemeId(id);
              setSelectedTheme(config);
            }}
            onLayoutSelect={(id, config) => {
              setLayoutId(id);
              setSelectedLayout(config);
            }}
            onReadyChange={handleDesignStepReadyChange}
            selectedApproach={signInApproach}
            onApproachChange={setSignInApproach}
            allowEmbeddedApproach={!isBrowserSpaTemplate}
            showApproachSection={showApproachSection}
          />
        );

      case ApplicationCreateFlowStep.SECURITY:
        return <ConfigureSecuritySettings onReadyChange={handleSecurityStepReadyChange} />;

      case ApplicationCreateFlowStep.CONFIGURE:
        return (
          <ConfigureDetails
            technology={selectedTechnology}
            platform={selectedPlatform}
            onHostingUrlChange={setHostingUrl}
            onCallbackUrlChange={setCallbackUrlFromConfig}
            onClientIdChange={handleWalletClientIdChange}
            existingClientIds={existingClientIds}
            selectedApproach={signInApproach}
            onReadyChange={handleConfigureStepReadyChange}
          />
        );

      default:
        return null;
    }
  };

  const getStepProgress = (): number => {
    const totalSteps = visibleSteps.length;
    const currentIndex = visibleSteps.indexOf(currentStep);
    return ((currentIndex + 1) / totalSteps) * 100;
  };

  const getBreadcrumbSteps = (): ApplicationCreateFlowStep[] => {
    const idx = visibleSteps.indexOf(currentStep);
    if (idx < 0) return visibleSteps;
    return visibleSteps.slice(0, idx + 1);
  };

  const prefixCrumbs = [
    {
      key: 'applications',
      label: t('navigation:pages.applications'),
      onClick: () => void navigate(routes.applications.list()),
    },
  ];

  // Which steps render the live sign-in preview panel is declared by the template itself
  // (`creationFlow.previewSteps`), not guessed here from the current step or platform — e.g. the
  // wallet template's CONFIGURE step has no hosted sign-in screen to preview (it just wires up
  // wallet client details and redirect URIs) and machine-to-machine templates never present a
  // hosted sign-in screen at all, so both simply omit the relevant steps from their own
  // `previewSteps` list.
  const hasNoPreview = !creationFlow.previewSteps.includes(currentStep);

  // The wizard preview has no viewport switcher of its own (see the `showToolbar={false}` below)
  // — the device frame it renders at is fixed per template via `previewDevice`, defaulting to
  // desktop when a template doesn't set it.
  const isMobilePreview = selectedTemplateConfig?.previewDevice === 'mobile';
  const previewViewport = isMobilePreview
    ? {width: VIEWPORT_WIDTHS.mobile, height: VIEWPORT_HEIGHTS.mobile}
    : undefined;

  const isFirstStep = visibleSteps.indexOf(currentStep) === 0;
  const isLastStep = visibleSteps.indexOf(currentStep) === visibleSteps.length - 1;

  // Switching the organization unit invalidates any previously inherited defaults: the new OU may
  // not offer the same defaultable items, and the Details step's reseeding effect only turns
  // items *on* for what's available on the new OU, it never turns stale ones back off.
  const handleOuIdChange = (newOuId: string): void => {
    setOuId(newOuId);
    setOuDefaults({
      [OrganizationUnitDefaultItem.SIGN_IN]: false,
      [OrganizationUnitDefaultItem.SIGN_UP]: false,
      [OrganizationUnitDefaultItem.RECOVERY]: false,
      [OrganizationUnitDefaultItem.SIGN_OUT]: false,
      [OrganizationUnitDefaultItem.THEME]: false,
      [OrganizationUnitDefaultItem.LAYOUT]: false,
    });
  };

  const pageTitle = t('applications:listing.addApplication', 'Add application');

  if (createInProjectsOnly && !isInProject) {
    return <Navigate to={routes.applications.list()} replace />;
  }

  if (currentStep === ApplicationCreateFlowStep.ORGANIZATION_UNIT) {
    if (ouLookup.error) {
      return (
        <Box sx={{minHeight: '100vh', display: 'flex', alignItems: 'center', justifyContent: 'center', px: 2}}>
          <DocumentTitle title={pageTitle} />
          <QueryErrorNotice
            error={ouLookup.error}
            t={t}
            title={t('applications:create.organizationUnitsLoadError', 'The organization units could not be loaded.')}
            onRetry={ouLookup.refetch}
            action={<Button onClick={handleClose}>{t('common:actions.cancel', 'Cancel')}</Button>}
          />
        </Box>
      );
    }

    if (isOuLoading || !hasMultipleOUs) {
      return (
        <Box sx={{minHeight: '100vh', display: 'flex', alignItems: 'center', justifyContent: 'center'}}>
          <DocumentTitle title={pageTitle} />
          <CircularProgress />
        </Box>
      );
    }

    return (
      <>
        <DocumentTitle title={pageTitle} />
        <OrganizationUnitPickerScreen
          icon={<Home size={26} />}
          title={t('applications:onboarding.organizationUnit.title')}
          subtitle={t('applications:onboarding.organizationUnit.subtitle')}
          value={ouId}
          projectId={projectId}
          onChange={handleOuIdChange}
          onBack={ouId ? () => setCurrentStep(ApplicationCreateFlowStep.DETAILS) : handleBackToTemplates}
          onContinue={handleNextStep}
          backLabel={t('common:actions.back')}
          continueLabel={t('common:actions.continue')}
        />
      </>
    );
  }

  return (
    <FullScreenCreationWizardLayout
      onClose={handleClose}
      progress={getStepProgress()}
      breadcrumbItems={[
        ...prefixCrumbs,
        ...getBreadcrumbSteps().map((step, index, array) => ({
          key: step,
          label: steps[step].label,
          onClick: index < array.length - 1 ? () => setCurrentStep(step) : undefined,
        })),
      ]}
      preview={
        hasNoPreview ? undefined : isPreviewFlowLoading ? (
          <Box sx={{display: 'flex', justifyContent: 'center', alignItems: 'center', flex: 1}}>
            <CircularProgress />
          </Box>
        ) : (
          <Box sx={{flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column'}}>
            <GatePreview
              theme={previewTheme}
              baseTheme={DefaultTheme as Theme}
              mock={activePreviewMock}
              displayName={appName ?? undefined}
              showToolbar={false}
              viewport={previewViewport}
              frameStyle={isMobilePreview ? 'phone' : 'browser'}
              footer={
                currentStep === ApplicationCreateFlowStep.SECURITY && totalPreviewSteps >= 2 ? (
                  <Box sx={{display: 'flex', alignItems: 'center', justifyContent: 'center', gap: 2, py: 1.5}}>
                    <IconButton
                      size="small"
                      disabled={previewStepIndex === 0}
                      onClick={() => setPreviewStepIndex((index) => Math.max(0, index - 1))}
                      aria-label={t('common:actions.previous')}
                      sx={{bgcolor: 'action.hover'}}
                    >
                      <ChevronLeft size={18} />
                    </IconButton>
                    <Typography variant="body2" sx={{color: 'text.secondary'}}>
                      {t('applications:onboarding.preview.stepOf', 'Step {{n}} of {{total}}', {
                        n: previewStepIndex + 1,
                        total: totalPreviewSteps,
                      })}
                    </Typography>
                    <IconButton
                      size="small"
                      disabled={previewStepIndex === totalPreviewSteps - 1}
                      onClick={() => setPreviewStepIndex((index) => Math.min(totalPreviewSteps - 1, index + 1))}
                      aria-label={t('common:actions.next')}
                      sx={{
                        bgcolor: previewStepIndex === totalPreviewSteps - 1 ? 'action.hover' : 'primary.main',
                        color: previewStepIndex === totalPreviewSteps - 1 ? undefined : 'primary.contrastText',
                        '&:hover': {
                          bgcolor: previewStepIndex === totalPreviewSteps - 1 ? 'action.hover' : 'primary.dark',
                        },
                      }}
                    >
                      <ChevronRight size={18} />
                    </IconButton>
                  </Box>
                ) : undefined
              }
            />
          </Box>
        )
      }
      footer={
        <Box sx={{display: 'flex', justifyContent: isFirstStep ? 'flex-end' : 'space-between', gap: 2}}>
          {!isFirstStep && (
            <Button
              variant="outlined"
              onClick={handlePrevStep}
              sx={{minWidth: 100}}
              disabled={createApplication.isPending}
            >
              {t('common:actions.back')}
            </Button>
          )}

          <Box sx={{display: 'flex', alignItems: 'center', gap: 2}}>
            {(createFlow.isPending || createApplication.isPending) && <CircularProgress size={20} />}
            <Button
              data-testid="application-wizard-next-button"
              variant="contained"
              disabled={
                !stepReady[currentStep] ||
                createFlow.isPending ||
                createApplication.isPending ||
                (isLastStep && placementLookup.isLoading)
              }
              sx={{minWidth: 100}}
              onClick={handleNextStep}
            >
              {isLastStep ? t('common:actions.finish') : t('common:actions.continue')}
            </Button>
          </Box>
        </Box>
      }
    >
      <DocumentTitle title={pageTitle} />
      {error && (
        <Alert severity="error" sx={{mb: 3}} onClose={() => setError(null)}>
          {error}
        </Alert>
      )}
      {placementLookup.error && (
        <QueryErrorNotice
          variant="inline"
          error={placementLookup.error}
          t={t}
          fallbackKey="applications:create.flowOrganizationUnitFailed"
          fallbackDefaultValue="Could not read the organization unit for the sign-in flow."
          onRetry={() => void placementLookup.refetch()}
        />
      )}

      {renderStepContent()}
    </FullScreenCreationWizardLayout>
  );
}
