// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {
  AccessStatusBanner,
  AccountStatusAction,
  type CredentialResetField,
  DocumentTitle,
  PageLoadingAnimation,
  QueryErrorNotice,
  ResourceAvatar,
  ResourceDeployStatus,
  UnsavedChangesBar,
} from '@thunderid/components';
import {useGetAgentType, useGetAllAgentTypes} from '@thunderid/configure-agent-types';
import {
  OAuth2GrantTypes,
  type OAuth2ConfigIssue,
  getBackchannelLogoutUriServerError,
  getOAuth2ConfigIssues,
  hasUserAccess,
  isIdJagEnabled,
  validateBackchannelLogoutUri,
} from '@thunderid/configure-applications';
import {FlowType, useGetFlows} from '@thunderid/configure-flows';
import {useProjectScope} from '@thunderid/configure-projects';
import {dropNonConformingOptionalAttributes} from '@thunderid/configure-users';
import {useRecordAccess} from '@thunderid/contexts';
import {useResolveDisplayName} from '@thunderid/hooks';
import {useLogger} from '@thunderid/logger/react';
import {getErrorMessage, isEqualIgnoringEmpty} from '@thunderid/utils';
import {
  Alert,
  Box,
  Button,
  Chip,
  Dialog,
  DialogContent,
  IconButton,
  PageContent,
  PageTitle,
  Stack,
  Tab,
  Tabs,
  TextField,
  Typography,
} from '@wso2/oxygen-ui';
import {ArrowLeft, Edit} from '@wso2/oxygen-ui-icons-react';
import {type JSX, type ReactNode, type SyntheticEvent, useCallback, useEffect, useMemo, useState} from 'react';
import {useTranslation} from 'react-i18next';
import {Link, useLocation, useNavigate, useParams} from 'react-router';
import useGetAgent from '../api/useGetAgent';
import useUpdateAgent from '../api/useUpdateAgent';
import EditAccessSettings from '../components/edit-agent/access/EditAccessSettings';
import EditAdvancedSettings from '../components/edit-agent/advanced-settings/EditAdvancedSettings';
import EditAgentAttributes from '../components/edit-agent/attributes/EditAgentAttributes';
import EditCredentialsSettings from '../components/edit-agent/credentials/EditCredentialsSettings';
import EditFlowsSettings from '../components/edit-agent/flows/EditFlowsSettings';
import AgentOverview from '../components/edit-agent/overview/AgentOverview';
import EditTokensSettings from '../components/edit-agent/tokens/EditTokensSettings';
import ShowClientSecret from '../components/ShowClientSecret';
import AgentConstants from '../constants/agent-constants';
import AgentQueryKeys from '../constants/agent-query-keys';
import useAgentRoutes from '../hooks/useAgentRoutes';
import {PERSONAL_AGENT_KIND, type Agent, type OAuthAgentConfig} from '../models/agent';
import {isInvalidExternalOwner} from '../utils/externalOwner';
import isDelegatedAgent, {hasDelegationGrant} from '../utils/isDelegatedAgent';

interface TabPanelProps {
  children?: ReactNode;
  index: number;
  value: number;
}

interface JustCreatedSecret {
  agentName: string;
  clientId?: string;
  clientSecret: string;
}

function TabPanel({children = null, value, index, ...other}: TabPanelProps) {
  return (
    <div
      role="tabpanel"
      hidden={value !== index}
      id={`agent-tabpanel-${index}`}
      aria-labelledby={`agent-tab-${index}`}
      {...other}
    >
      {value === index && <Box sx={{py: 3}}>{children}</Box>}
    </div>
  );
}

export interface AgentEditPageProps {
  /**
   * Renders the "Sessions" tab content: the sessions the agent signed in to as itself. Only a host app whose server
   * keeps SSO sessions supplies it, so the tab is omitted entirely when this is not provided.
   */
  renderSessions?: (agentId: string) => ReactNode;
}

/** Page wording for each rule the OAuth2 configuration can break, as fragments of the "Before saving" sentence. */
const OAUTH2_ISSUE_MESSAGES: Record<OAuth2ConfigIssue, readonly [key: string, fallback: string]> = {
  publicClientWithClientCredentials: [
    'agents:edit.page.validation.publicClientWithClientCredentials',
    'remove the client credentials grant, because a public client cannot use it',
  ],
  publicClientWithJwtBearer: [
    'agents:edit.page.validation.publicClientWithJwtBearer',
    'remove the JWT bearer grant, because a public client cannot use it',
  ],
  publicClientWithCiba: [
    'agents:edit.page.validation.publicClientWithCiba',
    'remove the CIBA grant, because a public client cannot use it',
  ],
  missingCibaFlow: ['agents:edit.page.validation.missingCibaFlow', 'select a CIBA flow'],
};

export default function AgentEditPage({renderSessions = undefined}: AgentEditPageProps): JSX.Element {
  const routes = useAgentRoutes();
  const {t} = useTranslation();
  const navigate = useNavigate();
  const location = useLocation();
  const logger = useLogger('AgentEditPage');
  const {agentId} = useParams<{agentId: string}>();

  const {data: agent, isLoading, error, refetch} = useGetAgent(agentId ?? '');
  const {readOnly: isReadOnly, canDelete, canChangeState} = useRecordAccess('agent', agent);
  const {projectId} = useProjectScope();
  // Another project's agent is not shown in the selected one: a deep link, a stale tab or a switch of
  // project goes to the selected project's agents instead.
  const isOtherProject = Boolean(projectId && agent && agent.projectId !== projectId);
  useEffect(() => {
    if (isOtherProject) void navigate(routes.agents.list(), {replace: true});
  }, [isOtherProject, navigate, routes]);
  const updateAgent = useUpdateAgent();
  const handleStatusChanged = useCallback((): void => {
    void refetch();
  }, [refetch]);

  // Resolves an error through the `agents` catalog. `t` defaults to the `common` namespace, so
  // this forwards explicit `ns:` prefixes unchanged and prefixes bare keys with `agents:`, per
  // getErrorMessage's namespace-resolution contract.
  const tForErrors = useCallback(
    (key: string, options?: Record<string, unknown>): string => t(key.includes(':') ? key : `agents:${key}`, options),
    [t],
  );

  const justCreatedSecret = (location.state as {justCreatedSecret?: JustCreatedSecret} | null)?.justCreatedSecret;
  const [secretDialogOpen, setSecretDialogOpen] = useState(Boolean(justCreatedSecret));

  // The agent's type schema, used to drop stale attribute values on save.
  const {
    data: agentTypes,
    isLoading: isTypesLoading,
    error: agentTypesError,
    refetch: refetchAgentTypes,
  } = useGetAllAgentTypes();
  const matchedSchema = agentTypes?.find((s) => s.handle === agent?.type);
  const {
    data: agentTypeDetails,
    isLoading: isTypeLoading,
    error: agentTypeError,
    refetch: refetchAgentType,
  } = useGetAgentType(matchedSchema?.id);
  // The credentials the agent type declares, such as a password, which the Credentials tab can reset.
  const {resolveDisplayName} = useResolveDisplayName({handlers: {t}});
  const credentialFields: CredentialResetField[] = useMemo(() => {
    if (!agentTypeDetails?.schema) return [];
    return Object.entries(agentTypeDetails.schema)
      .filter(([, fieldDef]) => (fieldDef.type === 'string' || fieldDef.type === 'number') && fieldDef.credential)
      .map(([fieldName, fieldDef]) => {
        const displayName =
          'displayName' in fieldDef && fieldDef.displayName ? resolveDisplayName(fieldDef.displayName) : '';

        return {fieldName, label: displayName || fieldName};
      });
  }, [agentTypeDetails, resolveDisplayName]);
  // A reset link resets only a text credential; the flow refuses a number credential.
  const resetLinkFieldNames: string[] = useMemo(
    () =>
      Object.entries(agentTypeDetails?.schema ?? {})
        .filter(([, fieldDef]) => fieldDef.type === 'string' && fieldDef.credential)
        .map(([fieldName]) => fieldName),
    [agentTypeDetails],
  );
  // Block save until the schema settles, else stale values bypass sanitization.
  const isSchemaResolving = isTypesLoading || isTypeLoading;
  // A failed read of the schema keeps Save off rather than the whole page: viewing an agent doesn't
  // need permission to read agent types. A failed refetch of data already read changes nothing.
  const typeSchemaError =
    (agentTypesError && !agentTypes ? agentTypesError : null) ??
    (agentTypeError && !agentTypeDetails ? agentTypeError : null);

  // A link can open a tab by its key, such as `?tab=advanced` for the owner; it is shown until another
  // tab is chosen.
  const [activeTab, setActiveTab] = useState<number | string>(
    () => new URLSearchParams(location.search).get('tab') ?? 0,
  );
  const [editedAgent, setEditedAgent] = useState<Partial<Agent>>({});
  const [sectionResetKey, setSectionResetKey] = useState(0);
  const [isEditingDescription, setIsEditingDescription] = useState(false);
  const [tempDescription, setTempDescription] = useState('');
  const [validationErrorSources, setValidationErrorSources] = useState<Record<string, boolean>>({});
  const handleValidationChange = useCallback(
    (source: string) =>
      (hasError: boolean): void => {
        setValidationErrorSources((prev) => {
          if (prev[source] === hasError) return prev;
          return {...prev, [source]: hasError};
        });
      },
    [],
  );
  const hasAnyOtherValidationError = Object.values(validationErrorSources).some(Boolean);
  const [backchannelLogoutUriInvalid, setBackchannelLogoutUriInvalid] = useState(false);
  const [identityAssertionsInvalid, setIdentityAssertionsInvalid] = useState(false);
  const [lifespanInvalid, setLifespanInvalid] = useState(false);

  const oauth2Config: OAuthAgentConfig | undefined = (editedAgent.inboundAuthConfig ?? agent?.inboundAuthConfig)?.find(
    (config) => config.type === 'oauth2',
  )?.config;
  const deviceGrantEnabled = oauth2Config?.grantTypes?.includes(OAuth2GrantTypes.DEVICE_CODE) ?? false;
  const deviceGrantFlowId = editedAgent.deviceGrantFlowId ?? agent?.deviceGrantFlowId;
  const {
    data: deviceGrantFlowList,
    isLoading: isLoadingDeviceGrantFlows,
    error: deviceGrantFlowQueryError,
    refetch: refetchDeviceGrantFlows,
  } = useGetFlows({
    flowType: FlowType.DEVICE_GRANT,
    limit: 100,
    fetchAllPages: true,
    enabled: Boolean(deviceGrantEnabled && !deviceGrantFlowId),
  });

  const handleBack = async () => {
    await navigate(routes.agents.list());
  };

  const handleTabChange = (_event: SyntheticEvent, newValue: number) => {
    setActiveTab(newValue);
  };

  // useMutation returns a fresh object every render, so depending on the mutation itself gave
  // this callback a new identity every render, which looped consumers that stage from an effect.
  const {isError: isUpdateAgentError, reset: resetUpdateAgent} = updateAgent;

  const handleFieldChange = useCallback(
    (field: keyof Agent, value: unknown) => {
      if (isUpdateAgentError) {
        resetUpdateAgent(); // a save error is stale once the form changes
      }
      setEditedAgent((prev) => ({...prev, [field]: value}));
    },
    [isUpdateAgentError, resetUpdateAgent],
  );

  useEffect(() => {
    const defaultDeviceGrantFlow = deviceGrantFlowList?.flows.find(
      (flow) => flow.handle === 'default-device-grant-flow',
    );

    if (
      !deviceGrantEnabled ||
      editedAgent.deviceGrantFlowId ||
      agent?.deviceGrantFlowId ||
      !defaultDeviceGrantFlow ||
      agent?.isReadOnly
    ) {
      return;
    }

    handleFieldChange('deviceGrantFlowId', defaultDeviceGrantFlow.id);
  }, [
    agent?.deviceGrantFlowId,
    agent?.isReadOnly,
    deviceGrantEnabled,
    deviceGrantFlowList,
    editedAgent.deviceGrantFlowId,
    handleFieldChange,
  ]);

  const handleSave = useCallback(async () => {
    if (!agent || !agentId) return;

    const {certificate, display, ...updatedData} = {...agent, ...editedAgent} as Agent & {certificate?: unknown};
    void certificate;
    void display;

    // Drop stale optional attribute values so an untouched mismatch doesn't block the update.
    const attributes = dropNonConformingOptionalAttributes(updatedData.attributes ?? {}, agentTypeDetails?.schema);

    try {
      await updateAgent.mutateAsync({
        agentId,
        data: {
          ...updatedData,
          attributes,
          delegated: isDelegatedAgent(updatedData.inboundAuthConfig),
        },
      });
      setEditedAgent({});
      await refetch();
      setLifespanInvalid(false);
      setSectionResetKey((key) => key + 1);
    } catch (err) {
      logger.error('Failed to update agent', {error: err});
    }
  }, [agent, agentId, editedAgent, agentTypeDetails, updateAgent, refetch, logger]);

  const hasChanges = Object.entries(editedAgent).some(
    ([key, value]) => !isEqualIgnoringEmpty(value, agent?.[key as keyof Agent]),
  );

  const resourceTypeTitle = t('agents:listing.title', 'Agents');

  if (isLoading || isSchemaResolving || isOtherProject) {
    return (
      <>
        <DocumentTitle title={resourceTypeTitle} />
        <PageLoadingAnimation />
      </>
    );
  }

  // A failed background read, such as while a verification link is pending, keeps the agent already shown.
  if (error && !agent) {
    return (
      <PageContent>
        <DocumentTitle title={resourceTypeTitle} />
        <QueryErrorNotice
          error={error}
          t={tForErrors}
          variant="block"
          title={t('agents:edit.page.errorTitle', 'Failed to load agent')}
          onRetry={() => void refetch()}
          action={
            <Button onClick={() => void handleBack()} startIcon={<ArrowLeft size={16} />}>
              {t('agents:edit.page.back', 'Back to agents')}
            </Button>
          }
        />
      </PageContent>
    );
  }

  if (!agent) {
    return (
      <PageContent>
        <DocumentTitle title={resourceTypeTitle} />
        <Alert severity="warning" sx={{mb: 2}}>
          {t('agents:edit.page.notFound', 'Agent not found')}
        </Alert>
        <Button onClick={() => void handleBack()} startIcon={<ArrowLeft size={16} />}>
          {t('agents:edit.page.back', 'Back to agents')}
        </Button>
      </PageContent>
    );
  }

  const hasOAuth = Boolean(oauth2Config);

  // Computed directly from state rather than reported by the Advanced/Access tab content, since
  // that content unmounts when its tab isn't active — a callback-based report would be stale or
  // never fire if the user never visits the tab before saving.
  const hasAuthorizationCodeGrant = oauth2Config?.grantTypes?.includes('authorization_code') ?? false;
  const hasValidRedirectUri = (oauth2Config?.redirectUris ?? []).some((uri) => {
    if (!uri.trim()) return false;
    try {
      return Boolean(new URL(uri));
    } catch {
      return false;
    }
  });
  const isMissingRedirectUri = hasAuthorizationCodeGrant && !hasValidRedirectUri;
  const allowedUserTypes = editedAgent.allowedUserTypes ?? agent.allowedUserTypes ?? [];
  const isMissingAllowedUserType = hasAuthorizationCodeGrant && allowedUserTypes.length === 0;
  const isMissingCertificate =
    oauth2Config?.tokenEndpointAuthMethod === 'private_key_jwt' && !oauth2Config?.certificate?.value;
  const isMissingDeviceGrantFlow = Boolean(deviceGrantEnabled && !deviceGrantFlowId);
  // The field shows only with a user-facing grant, so a hidden value never blocks saving. The field
  // also reports a typed value it has not committed because it is invalid.
  const isInvalidBackchannelLogoutUri =
    hasUserAccess(oauth2Config?.grantTypes) &&
    (backchannelLogoutUriInvalid ||
      !validateBackchannelLogoutUri(oauth2Config?.backchannelLogoutUri, oauth2Config?.publicClient ?? false).valid);
  // Rules the server refuses on save, whether the configuration was stored earlier or edited here.
  const oauth2Issues = getOAuth2ConfigIssues(oauth2Config, {cibaFlowId: editedAgent.cibaFlowId ?? agent.cibaFlowId});
  // The Identity assertions card shows only in Delegated mode, so a hidden config never blocks
  // saving. An enabled config needs an allowed audience, checked here from state, and the card also
  // reports a validity period it has not committed because it is invalid.
  const isInvalidIdentityAssertions =
    hasDelegationGrant(oauth2Config?.grantTypes) &&
    isIdJagEnabled(oauth2Config) &&
    (identityAssertionsInvalid || (oauth2Config?.token?.idJag?.allowedAudiences ?? []).length === 0);
  // The Lifespan card reports a draft it could not parse only while it is shown, so a staged end that
  // has passed is checked here from state, and keeps blocking saving after the card's tab is left.
  const isInvalidLifespan =
    lifespanInvalid ||
    // eslint-disable-next-line react-hooks/purity -- Date.now() is intentional for checking the end is still ahead
    (typeof editedAgent.validUntil === 'string' && new Date(editedAgent.validUntil).getTime() <= Date.now());
  const isInvalidOwner = isInvalidExternalOwner(editedAgent.owner);
  const hasAnyValidationError =
    hasAnyOtherValidationError ||
    isInvalidOwner ||
    isMissingRedirectUri ||
    isMissingAllowedUserType ||
    isMissingCertificate ||
    isMissingDeviceGrantFlow ||
    isInvalidBackchannelLogoutUri ||
    oauth2Issues.length > 0 ||
    isInvalidIdentityAssertions ||
    isInvalidLifespan;

  // ResourceAvatar opens its picker on any avatar click while onSelect is set, so a read-only
  // agent has to withhold the callback rather than rely on `editable` alone.
  const isLogoEditable = !isReadOnly;

  // List every failing check by name rather than a single generic message, so the user knows
  // exactly what to fix instead of guessing which tab has the problem.
  const validationIssues: string[] = [];
  if (isMissingRedirectUri) {
    validationIssues.push(t('agents:edit.page.validation.missingRedirectUri', 'add a redirect URI'));
  }
  if (isMissingAllowedUserType) {
    validationIssues.push(
      t('agents:edit.page.validation.missingAllowedUserType', 'select at least one allowed user type'),
    );
  }
  if (isMissingCertificate) {
    validationIssues.push(t('agents:edit.page.validation.missingCertificate', 'add a certificate'));
  }
  if (isMissingDeviceGrantFlow) {
    validationIssues.push(
      isLoadingDeviceGrantFlows
        ? t('agents:edit.page.validation.loadingDeviceGrantFlow', 'wait for the default Device Grant flow to load')
        : deviceGrantFlowQueryError
          ? t('agents:edit.page.validation.deviceGrantFlowQueryFailed', 'retry loading the Device Grant flow list')
          : t('agents:edit.page.validation.missingDeviceGrantFlow', 'select a Device Grant flow'),
    );
  }
  if (isInvalidBackchannelLogoutUri) {
    validationIssues.push(
      t('agents:edit.page.validation.invalidBackchannelLogoutUri', 'fix the back-channel logout URI'),
    );
  }
  oauth2Issues.forEach((issue) => validationIssues.push(t(...OAUTH2_ISSUE_MESSAGES[issue])));
  if (isInvalidIdentityAssertions) {
    validationIssues.push(
      t('agents:edit.page.validation.invalidIdentityAssertions', 'fix the identity assertions (ID-JAG) settings'),
    );
  }
  if (isInvalidLifespan) {
    validationIssues.push(t('agents:edit.page.validation.invalidLifespan', 'choose a lifespan end in the future'));
  }
  if (isInvalidOwner) {
    validationIssues.push(t('agents:edit.page.validation.invalidOwner', 'enter a valid ID for the external owner'));
  }
  if (hasAnyOtherValidationError) {
    validationIssues.push(t('agents:edit.page.validation.tokenSettings', 'fix the token settings'));
  }

  const formatIssueList = (issues: string[]): string => {
    if (issues.length <= 1) return issues[0] ?? '';
    if (issues.length === 2) return `${issues[0]} and ${issues[1]}`;
    return `${issues.slice(0, -1).join(', ')}, and ${issues[issues.length - 1]}`;
  };

  const unsavedChangesMessage =
    validationIssues.length > 0
      ? t('agents:edit.page.unsavedChangesInvalid', 'Before saving, {{issues}}.', {
          issues: formatIssueList(validationIssues),
        })
      : t('agents:edit.page.unsavedChanges', 'You have unsaved changes');

  interface TabConfig {
    key: string;
    label: string;
    render: () => ReactNode;
  }

  const tabs: TabConfig[] = [
    {
      key: 'overview',
      label: t('agents:edit.page.tabs.overview', 'Overview'),
      render: () => (
        <AgentOverview
          agent={agent}
          oauth2Config={oauth2Config}
          onGoToAdvanced={() => handleNavigateToTab('advanced')}
          onGoToAccess={() => handleNavigateToTab('access')}
          onGoToFlows={hasOAuth ? () => handleNavigateToTab('flows') : undefined}
        />
      ),
    },
    {
      key: 'attributes',
      label: t('agents:edit.page.tabs.attributes', 'Attributes'),
      render: () => (
        <EditAgentAttributes
          key={sectionResetKey}
          agent={agent}
          readOnly={isReadOnly}
          editedAgent={editedAgent}
          onFieldChange={handleFieldChange}
          onLifespanValidationChange={setLifespanInvalid}
        />
      ),
    },
  ];

  if (hasOAuth || (agent.kind !== PERSONAL_AGENT_KIND && credentialFields.length > 0)) {
    tabs.push({
      key: 'credentials',
      label: t('agents:edit.page.tabs.credentials', 'Credentials'),
      render: () => (
        <EditCredentialsSettings
          agent={agent}
          readOnly={isReadOnly}
          editedAgent={editedAgent}
          oauth2Config={oauth2Config}
          onFieldChange={handleFieldChange}
          credentialFields={credentialFields}
          resetLinkFieldNames={resetLinkFieldNames}
        />
      ),
    });
  }

  // The Access tab holds only roles and groups, which a personal agent cannot have.
  if (agent.kind !== PERSONAL_AGENT_KIND) {
    tabs.push({
      key: 'access',
      label: t('agents:edit.page.tabs.access', 'Access'),
      render: () => <EditAccessSettings agent={agent} />,
    });
  }

  if (hasOAuth) {
    tabs.push({
      key: 'flows',
      label: t('agents:edit.page.tabs.flows', 'Flows'),
      render: () => (
        <EditFlowsSettings
          agent={agent}
          readOnly={isReadOnly}
          editedAgent={editedAgent}
          oauth2Config={oauth2Config}
          onFieldChange={handleFieldChange}
          deviceGrantFlowQueryError={deviceGrantFlowQueryError}
          onRetryDeviceGrantFlowQuery={() => void refetchDeviceGrantFlows()}
        />
      ),
    });

    tabs.push({
      key: 'tokens',
      label: t('agents:edit.page.tabs.tokens', 'Tokens'),
      render: () => (
        <EditTokensSettings
          agent={agent}
          readOnly={isReadOnly}
          editedAgent={editedAgent}
          oauth2Config={oauth2Config}
          onFieldChange={handleFieldChange}
          onValidationChange={handleValidationChange('token')}
          sectionResetKey={sectionResetKey}
          onNavigateToAdvanced={() => handleNavigateToTab('advanced')}
        />
      ),
    });
  }

  if (renderSessions) {
    tabs.push({
      key: 'sessions',
      label: t('agents:edit.page.tabs.sessions', 'Sessions'),
      render: () => renderSessions(agent.id),
    });
  }

  // Always present, even for entity-only agents with no OAuth2 inbound config (Owner assignment
  // and the Danger Zone apply regardless of OAuth; the OAuth-specific sections hide themselves).
  tabs.push({
    key: 'advanced',
    label: t('agents:edit.page.tabs.advanced', 'Advanced'),
    render: () => (
      <EditAdvancedSettings
        key={sectionResetKey}
        agent={agent}
        readOnly={isReadOnly}
        canDelete={canDelete}
        editedAgent={editedAgent}
        oauth2Config={oauth2Config}
        onFieldChange={handleFieldChange}
        onBackchannelLogoutUriValidationChange={setBackchannelLogoutUriInvalid}
        onIdentityAssertionsValidationChange={setIdentityAssertionsInvalid}
        onDeleteSuccess={() => {
          void handleBack();
        }}
      />
    ),
  });

  // Lets a tab's content send the user to a sibling tab, e.g. the Tokens tab pointing at where
  // Delegated mode is turned on. Resolved by key at click time, since which tabs exist depends on
  // the agent's configuration.
  const handleNavigateToTab = (key: string): void => {
    const index = tabs.findIndex((tab) => tab.key === key);
    if (index >= 0) {
      setActiveTab(index);
    }
  };

  const shownTab = typeof activeTab === 'string' ? tabs.findIndex((tab) => tab.key === activeTab) : activeTab;
  const safeActiveTab = shownTab < 0 || shownTab >= tabs.length ? 0 : shownTab;

  return (
    <PageContent>
      <DocumentTitle title={agent.display ?? agent.id} />
      {agent.isReadOnly && (
        <Alert severity="info" sx={{mb: 2}}>
          {t('common:messages.readOnlyResource', 'This resource is read-only and cannot be modified.')}
        </Alert>
      )}
      {/* A later read that failed, such as while a verification link is pending, keeps the agent shown. */}
      {error && (
        <Box sx={{mb: 2}}>
          <QueryErrorNotice
            variant="inline"
            error={error}
            t={tForErrors}
            fallbackKey="agents:edit.page.refreshError"
            fallbackDefaultValue="The agent could not be read again, so what is shown may be out of date."
            onRetry={() => void refetch()}
          />
        </Box>
      )}
      {typeSchemaError && (
        <Box sx={{mb: 2}}>
          <QueryErrorNotice
            variant="inline"
            error={typeSchemaError}
            t={tForErrors}
            fallbackKey="agents:edit.page.typeSchemaError"
            fallbackDefaultValue="The agent's type could not be loaded, so changes can't be saved."
            onRetry={() => {
              if (agentTypesError) void refetchAgentTypes();
              if (agentTypeError) void refetchAgentType();
            }}
          />
        </Box>
      )}
      <AccessStatusBanner
        status={agent.status}
        category="agent"
        personalAgent={agent.kind === PERSONAL_AGENT_KIND}
        sx={{mb: 2}}
      />
      <ResourceDeployStatus resourceType="agent" id={agent.id} variant="notice" sx={{mb: 2}} />
      <PageTitle>
        <PageTitle.BackButton component={<Link to={routes.agents.list()} />}>
          {t('agents:edit.page.back', 'Back to agents')}
        </PageTitle.BackButton>
        <PageTitle.Avatar sx={{overflow: 'visible'}}>
          <ResourceAvatar
            size={55}
            supportedShapes={['circle']}
            editable={isLogoEditable}
            value={editedAgent.logoUrl ?? agent.logoUrl}
            fallback={AgentConstants.DEFAULT_AVATAR}
            editAriaLabel={t('agents:edit.page.logoUpdate.label', 'Update logo')}
            onSelect={
              isLogoEditable
                ? (newLogoUrl: string) => {
                    // Not handleFieldChange: reverting to the original logo drops the key rather than setting it.
                    if (isUpdateAgentError) {
                      resetUpdateAgent();
                    }
                    setEditedAgent((prev) => {
                      if (newLogoUrl === agent.logoUrl) {
                        const {logoUrl, ...rest} = prev;
                        void logoUrl;
                        return rest;
                      }
                      return {...prev, logoUrl: newLogoUrl};
                    });
                  }
                : undefined
            }
            // Withheld while the staged agent is invalid: this saves the whole payload, not just
            // the logo, so it has to respect the same gate as the unsaved-changes bar.
            onSave={isLogoEditable && !hasAnyValidationError ? handleSave : undefined}
          />
        </PageTitle.Avatar>
        <PageTitle.Header>
          <Stack direction="row" spacing={1} sx={{alignItems: 'center', mb: 1}}>
            <Typography variant="h3">{agent.display ?? agent.id}</Typography>
            {agent.kind === PERSONAL_AGENT_KIND && (
              <Chip size="small" color="primary" variant="outlined" label={t('agents:kind.personal', 'Personal')} />
            )}
          </Stack>
        </PageTitle.Header>
        <PageTitle.SubHeader>
          <Stack direction="row" spacing={1} sx={{alignItems: 'flex-start'}}>
            {isEditingDescription ? (
              <TextField
                fullWidth
                multiline
                rows={2}
                value={tempDescription}
                onChange={(e) => setTempDescription(e.target.value)}
                onBlur={() => {
                  const trimmed = tempDescription.trim();
                  const currentValue = editedAgent.description ?? agent.description ?? '';
                  if (trimmed !== currentValue) {
                    handleFieldChange('description', trimmed);
                  }
                  setIsEditingDescription(false);
                }}
                onKeyDown={(e) => {
                  if (e.key === 'Escape') setIsEditingDescription(false);
                }}
                size="small"
                placeholder={t('agents:edit.page.description.placeholder', 'Add a description')}
                sx={{maxWidth: '600px', '& .MuiInputBase-root': {fontSize: '0.875rem'}}}
              />
            ) : (
              <>
                <Typography variant="body2" sx={{color: 'text.secondary'}}>
                  {editedAgent.description ??
                    agent.description ??
                    t('agents:edit.page.description.empty', 'No description')}
                </Typography>
                {!isReadOnly && (
                  <IconButton
                    size="small"
                    onClick={() => {
                      setTempDescription(editedAgent.description ?? agent.description ?? '');
                      setIsEditingDescription(true);
                    }}
                    sx={{opacity: 0.6, '&:hover': {opacity: 1}, mt: -0.5}}
                  >
                    <Edit size={14} />
                  </IconButton>
                )}
              </>
            )}
          </Stack>
        </PageTitle.SubHeader>
        {/* Declarative records too: the flows change only runtime state. The default flows need update. */}
        <PageTitle.Actions>
          {canChangeState && (
            <AccountStatusAction
              category="agent"
              subject={agent.id}
              status={agent.status}
              listQueryKey={[AgentQueryKeys.AGENTS]}
              onChanged={handleStatusChanged}
            />
          )}
        </PageTitle.Actions>
      </PageTitle>

      <Tabs value={safeActiveTab} onChange={handleTabChange} aria-label="agent settings tabs">
        {tabs.map((tab, idx) => (
          <Tab
            key={tab.key}
            label={tab.label}
            id={`agent-tab-${idx}`}
            aria-controls={`agent-tabpanel-${idx}`}
            sx={{textTransform: 'none', minHeight: 48}}
          />
        ))}
      </Tabs>

      {tabs.map((tab, idx) => (
        <TabPanel key={tab.key} value={safeActiveTab} index={idx}>
          {tab.render()}
        </TabPanel>
      ))}

      {hasChanges && (
        <UnsavedChangesBar
          message={unsavedChangesMessage}
          resetLabel={t('agents:edit.page.reset', 'Reset')}
          saveLabel={t('agents:edit.page.save', 'Save')}
          savingLabel={t('agents:edit.page.saving', 'Saving…')}
          isSaving={updateAgent.isPending}
          saveDisabled={hasAnyValidationError || isReadOnly || typeSchemaError !== null}
          error={
            updateAgent.error
              ? (getBackchannelLogoutUriServerError(updateAgent.error, tForErrors) ??
                getErrorMessage(
                  updateAgent.error,
                  tForErrors,
                  'update.error',
                  'Failed to update agent. Please try again.',
                ))
              : undefined
          }
          onReset={() => {
            if (updateAgent.isError) {
              updateAgent.reset(); // a save error is stale once the form resets
            }
            setEditedAgent({});
            setLifespanInvalid(false);
            setSectionResetKey((key) => key + 1);
          }}
          onSave={() => {
            void handleSave();
          }}
        />
      )}

      {justCreatedSecret && (
        <Dialog open={secretDialogOpen} onClose={() => setSecretDialogOpen(false)} maxWidth="sm" fullWidth>
          <DialogContent>
            <ShowClientSecret
              agentName={justCreatedSecret.agentName}
              clientId={justCreatedSecret.clientId}
              clientSecret={justCreatedSecret.clientSecret}
              onContinue={() => setSecretDialogOpen(false)}
            />
          </DialogContent>
        </Dialog>
      )}
    </PageContent>
  );
}
