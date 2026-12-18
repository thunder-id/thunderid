// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {
  AUTHENTICATION_METHOD_FIELD_NAMES,
  decodeKeyValuePairs,
  DocumentTitle,
  getServiceAuthenticationState,
  MASKED_SECRET,
  outboundAuthenticationFromFormValues,
  QueryErrorNotice,
  ReadOnlyFieldset,
  ServiceAuthenticationMethods,
  SettingsCard,
  UnsavedChangesBar,
  StatusNotice,
} from '@thunderid/components';
import {useCapabilitiesContext, useConfig, useGateCallbackUrl, useRecordAccess} from '@thunderid/contexts';
import {getErrorMessage} from '@thunderid/utils';
import {Alert, Box, Button, Chip, PageContent, Skeleton, Stack, Tab, Tabs, Tooltip, Typography} from '@wso2/oxygen-ui';
import {ChevronLeft, Trash2} from '@wso2/oxygen-ui-icons-react';
import {type JSX, type ReactNode, type SyntheticEvent, useEffect, useMemo, useState} from 'react';
import {useTranslation} from 'react-i18next';
import {useNavigate, useParams} from 'react-router';
import useConnection from '../api/useConnection';
import useConnectionInstances from '../api/useConnectionInstances';
import useConnectionMeta from '../api/useConnectionMeta';
import useDeleteConnection from '../api/useDeleteConnection';
import useEmailProviders from '../api/useEmailProviders';
import useGetNotificationConfig from '../api/useGetNotificationConfig';
import useUpdateConnection from '../api/useUpdateConnection';
import AccountLinkingSection from '../components/AccountLinkingSection';
import AttributeMappingSection from '../components/AttributeMappingSection';
import AuthenticationSection from '../components/AuthenticationSection';
import AuthorizationMappingSection from '../components/AuthorizationMappingSection';
import ConnectionDeleteDialog from '../components/ConnectionDeleteDialog';
import ConnectionForm from '../components/ConnectionForm';
import ConnectionUsagesSection from '../components/ConnectionUsagesSection';
import OrganizationUnitSection from '../components/OrganizationUnitSection';
import ReadOnlyCopyField from '../components/ReadOnlyCopyField';
import SetDefaultEmailSenderDialog from '../components/SetDefaultEmailSenderDialog';
import SubjectClaimChangeWarning from '../components/SubjectClaimChangeWarning';
import SubjectMappingSection from '../components/SubjectMappingSection';
import SyncSection from '../components/SyncSection';
import {CONNECTION_FORM_FIELDS} from '../config/connectionFormFields';
import {VENDOR_META_BY_TYPE} from '../config/connectionVendorMeta';
import ConnectionConstants from '../constants/connection-constants';
import useConnectionRoutes from '../hooks/useConnectionRoutes';
import type {
  AccountLinking,
  AttributeConfiguration,
  AuthorizationDirectMapping,
  AuthorizationRuleMapping,
  ConnectionRequest,
  ConnectionType,
  OutboundAuthField,
  OutboundAuthMethod,
  SubjectMappingValues,
  SyncConfiguration,
  SyncMode,
} from '../models/connection';
import {ConnectionTypes} from '../models/connection';
import {
  AUTH_ADDITIONAL_PROPERTIES_FIELD,
  AUTH_TYPE_FIELD,
  AUTH_TYPE_NONE,
  authenticationAdditionalPropertiesError,
  authPropertyField,
  type ConnectionFormValues,
  formValuesToRequest,
  HTTPS_REQUIRED_WITH_AUTHENTICATION_ERROR,
  responseToFormValues,
  smtpServerChanged,
  urlFieldOriginsChanged,
  urlOriginChanged,
  validateConnectionForm,
} from '../utils/connectionFormMapping';
import isConflictError from '../utils/isConflictError';
import {hasDuplicateSubjectAttributes, normalizeSubjectAttributeMappings} from '../utils/subjectMapping';

interface TabPanelProps {
  children: ReactNode;
  index: number;
  value: number;
}

function TabPanel({children, value, index}: TabPanelProps): JSX.Element {
  return (
    <div role="tabpanel" hidden={value !== index} id={`connection-tabpanel-${index}`}>
      {value === index && <Box sx={{py: 3}}>{children}</Box>}
    </div>
  );
}

const SYNC_SETTINGS: (keyof SyncConfiguration)[] = ['attributes', 'groupsAndRoles'];

/** The mode a sync setting takes, with an unset one taking its server default. */
function effectiveSyncMode(sync: SyncConfiguration | undefined, setting: keyof SyncConfiguration): SyncMode {
  return sync?.[setting] ?? ConnectionConstants.DEFAULT_SYNC_MODES[setting];
}

/** Canonical serialization of an attribute configuration for dirty-checking (order-independent). */
function canonicalAttr(config: AttributeConfiguration | undefined): string {
  const resolution = config?.userTypeResolution;
  const valueMapping = Object.entries(resolution?.valueMapping ?? {})
    .map(([value, userType]) => `${value}=${userType}`)
    .sort();
  const groups = (config?.userTypeAttributeMappings ?? [])
    .map((group) => ({
      userType: group.userType,
      maps: group.attributes.map((m) => `${m.externalAttribute}=${m.localAttribute}`).sort(),
    }))
    .sort((a, b) => a.userType.localeCompare(b.userType));
  return JSON.stringify({
    default: resolution?.default ?? '',
    externalAttribute: resolution?.externalAttribute ?? '',
    valueMapping,
    groups,
  });
}

export default function ConnectionDetailPage(): JSX.Element | null {
  const {t} = useTranslation('connections');
  const {can} = useCapabilitiesContext();
  const navigate = useNavigate();
  const routes = useConnectionRoutes();
  const {config: appConfig} = useConfig();
  const productName: string = appConfig.brand.product_name;
  const {type, id} = useParams<{type: string; id?: string}>();

  const connectionType = type as ConnectionType;
  const meta = VENDOR_META_BY_TYPE[connectionType];
  const isCustom: boolean = meta?.presentation === 'custom';
  const supportsAttributes: boolean = meta?.supportsAttributeMapping ?? false;
  const supportsSubjectMapping: boolean = meta?.supportsSubjectMapping ?? false;
  const supportsAuthentication: boolean = meta?.supportsAuthentication ?? false;
  const hasGenericAuthenticationSection =
    !supportsAuthentication && connectionType !== ConnectionTypes.SMS_GATEWAY && !meta?.hasNoAuthentication;
  const generalSettingsCardCopy = meta?.generalSettingsCardCopy ?? 'credentials';
  const isEmailSender: boolean = meta?.categories.includes('email') ?? false;

  // Branded vendors are singletons and route without an id — resolve the single instance.
  const instancesQuery = useConnectionInstances(connectionType, {enabled: Boolean(meta) && !id});
  const resolvedId: string | undefined = id ?? instancesQuery.data?.[0]?.id;
  const connectionQuery = useConnection(connectionType, resolvedId);
  const {readOnly, canDelete} = useRecordAccess('connection', connectionQuery.data);
  const canUpdate = !readOnly;

  const [activeTab, setActiveTab] = useState(0);
  const [editedValues, setEditedValues] = useState<ConnectionFormValues>({});
  const [editedSubjectMapping, setEditedSubjectMapping] = useState<Partial<SubjectMappingValues>>({});
  const [secretReplacing, setSecretReplacing] = useState(false);
  const [editedAttr, setEditedAttr] = useState<AttributeConfiguration | undefined | null>(null);
  const [attrValid, setAttrValid] = useState(true);
  const [attrsKey, setAttrsKey] = useState(0);
  const [editedAuthzMappings, setEditedAuthzMappings] = useState<AuthorizationRuleMapping[] | undefined | null>(null);
  const [authzMappingsValid, setAuthzMappingsValid] = useState(true);
  const [editedDirectMappings, setEditedDirectMappings] = useState<AuthorizationDirectMapping[] | undefined | null>(
    null,
  );
  const [directMappingsValid, setDirectMappingsValid] = useState(true);
  const [editedLinking, setEditedLinking] = useState<AccountLinking | undefined | null>(null);
  const [editedSync, setEditedSync] = useState<SyncConfiguration | null>(null);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [nameError, setNameError] = useState<string | null>(null);
  const [generalError, setGeneralError] = useState<string | null>(null);
  const [deleteError, setDeleteError] = useState<string | null>(null);
  const [defaultDialogOpen, setDefaultDialogOpen] = useState(false);

  const updateMutation = useUpdateConnection(connectionType, resolvedId ?? '');
  const deleteMutation = useDeleteConnection(connectionType);
  const {
    data: notificationConfig,
    isLoading: isNotificationConfigLoading,
    error: notificationConfigError,
    refetch: refetchNotificationConfig,
  } = useGetNotificationConfig({enabled: isEmailSender});
  const {data: emailProviders} = useEmailProviders({enabled: isEmailSender});

  // Only trust the default once the section has resolved, so the action does not flash for the
  // current default. A declarative (read-only) default is locked: the backend rejects any write.
  const isDefaultReady = isEmailSender && !isNotificationConfigLoading && !notificationConfigError;
  const isDefault =
    isDefaultReady && Boolean(resolvedId) && resolvedId === notificationConfig?.merged?.defaultEmailSenderId;
  const isDefaultLocked = isDefaultReady && Boolean(notificationConfig?.readOnly?.defaultEmailSenderId);
  // The section keeps a deleted sender's ID, so only an existing sender counts as a default to replace.
  const currentDefaultId = notificationConfig?.merged?.defaultEmailSenderId;
  const replacesDefault =
    Boolean(currentDefaultId) && (emailProviders?.some((p) => p.id === currentDefaultId) ?? false);
  const {data: connectionMeta, isError: isConnectionMetaError} = useConnectionMeta(connectionType);
  const authenticationMethods: OutboundAuthMethod[] = useMemo(
    () => connectionMeta?.authentication.methods ?? [],
    [connectionMeta],
  );

  useEffect(() => {
    if (!meta) {
      void navigate(routes.connections.list());
    }
  }, [meta, navigate, routes]);

  const fields = useMemo(() => (meta ? CONNECTION_FORM_FIELDS[connectionType] : []), [meta, connectionType]);
  const redirectUri = useGateCallbackUrl();
  const data = connectionQuery.data;

  const baseline = useMemo<ConnectionFormValues>(
    () => (data ? responseToFormValues(data, fields, redirectUri, authenticationMethods) : {}),
    [data, fields, redirectUri, authenticationMethods],
  );
  const baselineAttr: AttributeConfiguration | undefined = data?.attributeConfiguration;
  const baselineAuthzMappings: AuthorizationRuleMapping[] | undefined =
    data?.attributeConfiguration?.authorizationMapping?.rules;
  const baselineDirectMappings: AuthorizationDirectMapping[] | undefined =
    data?.attributeConfiguration?.authorizationMapping?.direct;
  const baselineLinking: AccountLinking | undefined = data?.attributeConfiguration?.accountLinking;
  const baselineSubjectMapping: SubjectMappingValues = {
    subjectAttributeMappings: normalizeSubjectAttributeMappings(data?.subjectAttributeMappings),
  };
  const baselineSync: SyncConfiguration | undefined = data?.attributeConfiguration?.sync;

  if (!meta) {
    return null;
  }

  const values: ConnectionFormValues = {...baseline, ...editedValues};

  const isResolving: boolean = (!id && instancesQuery.isLoading) || connectionQuery.isLoading;
  const notFound: boolean = !isResolving && !data;

  const resetEdits = (): void => {
    setEditedValues({});
    setEditedSubjectMapping({});
    setSecretReplacing(false);
    setEditedAttr(null);
    setAttrValid(true);
    setAttrsKey((k) => k + 1);
    setEditedAuthzMappings(null);
    setAuthzMappingsValid(true);
    setEditedDirectMappings(null);
    setDirectMappingsValid(true);
    setEditedLinking(null);
    setEditedSync(null);
    setNameError(null);
    setGeneralError(null);
  };

  const formDirty: boolean = JSON.stringify(values) !== JSON.stringify(baseline) || secretReplacing;
  const attrDirty: boolean = editedAttr !== null && canonicalAttr(editedAttr) !== canonicalAttr(baselineAttr);
  const subjectMappingValues: SubjectMappingValues = {...baselineSubjectMapping, ...editedSubjectMapping};
  const subjectMappingDirty: boolean =
    supportsSubjectMapping && JSON.stringify(subjectMappingValues) !== JSON.stringify(baselineSubjectMapping);
  const subjectMappingValid = !hasDuplicateSubjectAttributes(subjectMappingValues.subjectAttributeMappings);
  const authzMappingsDirty: boolean =
    editedAuthzMappings !== null &&
    JSON.stringify(editedAuthzMappings ?? []) !== JSON.stringify(baselineAuthzMappings ?? []);
  const directMappingsDirty: boolean =
    editedDirectMappings !== null &&
    JSON.stringify(editedDirectMappings ?? []) !== JSON.stringify(baselineDirectMappings ?? []);
  const linkingDirty: boolean =
    editedLinking !== null &&
    JSON.stringify(editedLinking?.attributes ?? []) !== JSON.stringify(baselineLinking?.attributes ?? []);
  const syncDirty: boolean =
    editedSync !== null &&
    SYNC_SETTINGS.some(
      (setting) => effectiveSyncMode(editedSync, setting) !== effectiveSyncMode(baselineSync, setting),
    );
  const dirty: boolean =
    formDirty ||
    attrDirty ||
    subjectMappingDirty ||
    authzMappingsDirty ||
    directMappingsDirty ||
    linkingDirty ||
    syncDirty ||
    !authzMappingsValid ||
    !directMappingsValid;
  const authenticationTargetChanged =
    supportsAuthentication &&
    (connectionType === ConnectionTypes.SMS_GATEWAY
      ? (values['url'] ?? '').trim() !== (data?.url ?? '').trim()
      : (values['endpoint'] ?? '').trim() !== (data?.endpoint ?? '').trim() ||
        (values['batchEndpoint'] ?? '').trim() !== (data?.batchEndpoint ?? '').trim());
  const {
    selectedAuthenticationScheme,
    requiresFreshCredentials,
    hasStoredCredentialForSelectedScheme,
    hasStoredHTTPHeaders,
    storedHTTPHeaders,
    authenticationErrors,
    hasRequiredAuthenticationCredential,
    authenticationChanged,
  } = getServiceAuthenticationState(values, data?.authentication, {
    replacing: secretReplacing,
    targetChanged: authenticationTargetChanged,
    requiredMessage: t('validation.required', 'This field is required.'),
  });
  // A provider's credential is stored only for the method it was saved with, and comes back
  // masked. Switching to another method leaves nothing stored for it, so its credential has to
  // be entered rather than shown as kept.
  const hasStoredOutboundCredential: boolean =
    (values[AUTH_TYPE_FIELD] || AUTH_TYPE_NONE) === data?.authentication?.type &&
    Object.values(data?.authentication?.properties ?? {}).includes(MASKED_SECRET);
  const reentersCredentialsOnOriginChange: boolean = meta?.reentersCredentialsOnOriginChange ?? false;
  const selectedOutboundMethod: OutboundAuthMethod | undefined = authenticationMethods.find(
    (method) => method.type === (values[AUTH_TYPE_FIELD] || AUTH_TYPE_NONE),
  );
  const selectedOutboundFields: OutboundAuthField[] = selectedOutboundMethod?.fields ?? [];
  const outboundAdditionalProperties = decodeKeyValuePairs(values[AUTH_ADDITIONAL_PROPERTIES_FIELD] ?? '', 'pairs');
  const outboundFieldValue = (field: OutboundAuthField): string => (values[authPropertyField(field.key)] ?? '').trim();
  const outboundIdentityChanged: boolean = selectedOutboundFields.some(
    (field) => !field.credential && outboundFieldValue(field) !== (baseline[authPropertyField(field.key)] ?? '').trim(),
  );
  const isCustomServiceVendor: boolean =
    connectionType === ConnectionTypes.AUTHENTICATION_ENDPOINT ||
    connectionType === ConnectionTypes.CUSTOM_IDENTITY_PROVIDER;
  let credentialsTargetChanged: boolean;
  if (connectionType === ConnectionTypes.SMTP) {
    credentialsTargetChanged = smtpServerChanged(baseline, values) || outboundIdentityChanged;
  } else if (isCustomServiceVendor) {
    credentialsTargetChanged = outboundIdentityChanged || urlFieldOriginsChanged(baseline, values, fields);
  } else {
    credentialsTargetChanged = urlOriginChanged(baseline['url'] ?? '', values['url'] ?? '');
  }
  // The stored credentials must not follow the URL to another origin, or an SMTP password to another
  // server or username, so they are entered again. A custom vendor also re-enters them when the
  // username or the origin of either URL changes.
  const credentialsMustBeReentered: boolean =
    reentersCredentialsOnOriginChange && hasStoredOutboundCredential && credentialsTargetChanged;
  // A credential typed while the origin gate was engaged stays visible if the URL is changed back.
  const outboundSecretReplacing: boolean =
    secretReplacing ||
    (reentersCredentialsOnOriginChange &&
      (credentialsMustBeReentered ||
        selectedOutboundFields.some((field) => field.credential && outboundFieldValue(field) !== '')));
  // A stored additional property still holds the mask, which the server cannot carry to a new origin.
  const outboundAuthenticationIncomplete: boolean =
    reentersCredentialsOnOriginChange &&
    (selectedOutboundFields.some(
      (field) =>
        field.required &&
        outboundFieldValue(field) === '' &&
        (!field.credential || credentialsMustBeReentered || !hasStoredOutboundCredential),
    ) ||
      (Boolean(selectedOutboundMethod?.additionalProperties?.required) && outboundAdditionalProperties.length === 0) ||
      (credentialsMustBeReentered && outboundAdditionalProperties.some(({value}) => value === MASKED_SECRET)));
  const outboundAdditionalPropertiesError: string | undefined = authenticationAdditionalPropertiesError(
    values,
    authenticationMethods,
  );
  const fieldErrors: Record<string, string> = validateConnectionForm(values, fields, 'edit');
  const valid: boolean =
    Object.keys(fieldErrors).length === 0 &&
    !outboundAuthenticationIncomplete &&
    !outboundAdditionalPropertiesError &&
    attrValid &&
    authzMappingsValid &&
    directMappingsValid &&
    subjectMappingValid &&
    hasRequiredAuthenticationCredential;
  const authenticationTabIndex = 1;
  const attributeMappingTabIndex = 1 + (supportsAuthentication ? 1 : 0);
  const subjectMappingTabIndex = attributeMappingTabIndex + (supportsAttributes ? 1 : 0);
  const advancedTabIndex = subjectMappingTabIndex + (supportsSubjectMapping ? 1 : 0);

  // A save failure is stale once the user edits any field. Only reset the mutation once it has
  // actually failed: resetting while it's still pending would flip isPending back to false and
  // re-enable save before the in-flight request settles.
  const clearSaveError = (): void => {
    setNameError(null);
    setGeneralError(null);
    if (updateMutation.isError) {
      updateMutation.reset();
    }
  };

  const handleFieldChange = (name: string, value: string): void => {
    clearSaveError();
    setEditedValues((prev) => ({...prev, [name]: value}));
  };

  const handleSave = (): void => {
    if (!valid || !resolvedId) {
      return;
    }
    setNameError(null);
    setGeneralError(null);
    // null means untouched (fall back to the server's last-fetched value); undefined means the user
    // explicitly cleared the section, which must be respected rather than falling back too — `??`
    // cannot tell those apart, since it treats undefined the same as null.
    const effectiveAttr = editedAttr !== null ? editedAttr : baselineAttr;
    const effectiveAuthzMappings = editedAuthzMappings !== null ? editedAuthzMappings : baselineAuthzMappings;
    const effectiveDirectMappings = editedDirectMappings !== null ? editedDirectMappings : baselineDirectMappings;
    const effectiveLinking = editedLinking !== null ? editedLinking : baselineLinking;
    const hasAuthzMappings = Boolean(effectiveAuthzMappings && effectiveAuthzMappings.length > 0);
    const hasDirectMappings = Boolean(effectiveDirectMappings && effectiveDirectMappings.length > 0);
    const hasLinking = Boolean(effectiveLinking && effectiveLinking.attributes.length > 0);
    const effectiveSync: SyncConfiguration | undefined = editedSync ?? baselineSync;
    const hasSync = Boolean(effectiveSync?.attributes ?? effectiveSync?.groupsAndRoles);
    // userTypeResolution is required by the wire type, but a connection may carry only authorization
    // mappings or only account linking (e.g. a token-exchange-only connection with no attribute mapping
    // configured at all). The empty default is inert: GetMappedUserType treats it identically to no
    // userTypeResolution. authorizationMapping/accountLinking are set explicitly (not spread
    // conditionally) so clearing either drops it from the payload instead of leaking effectiveAttr's
    // stale value (baselineAttr, when unedited, still carries whatever the server last returned).
    const mergedAttributeConfiguration: AttributeConfiguration | undefined =
      effectiveAttr || hasAuthzMappings || hasDirectMappings || hasLinking || hasSync
        ? {
            userTypeResolution: {default: ''},
            ...effectiveAttr,
            authorizationMapping:
              hasAuthzMappings || hasDirectMappings
                ? {rules: effectiveAuthzMappings, direct: effectiveDirectMappings}
                : undefined,
            accountLinking: hasLinking ? effectiveLinking : undefined,
            sync: hasSync ? effectiveSync : undefined,
          }
        : undefined;
    const requestFields = supportsAuthentication
      ? fields.filter((field) => !AUTHENTICATION_METHOD_FIELD_NAMES.has(field.name))
      : fields;
    // The spread cannot identify which connection request type uses this authentication shape.
    const payload = {
      ...formValuesToRequest(values, requestFields, {
        mode: 'edit',
        secretReplaced: secretReplacing,
        excludeGenericAuthentication: supportsAuthentication,
        authenticationMethods,
      }),
      ...(supportsAuthentication && authenticationChanged
        ? {authentication: outboundAuthenticationFromFormValues(values)}
        : {}),
      ...(supportsAttributes ? {attributeConfiguration: mergedAttributeConfiguration} : {}),
      ...(supportsSubjectMapping ? subjectMappingValues : {}),
    } as ConnectionRequest;
    updateMutation
      .mutateAsync(payload)
      .then(() => connectionQuery.refetch())
      .then(() => resetEdits())
      .catch((error: unknown) => {
        if (isConflictError(error)) {
          setNameError(t('error.duplicateName', 'A connection with this name already exists.'));
        } else {
          setGeneralError(getErrorMessage(error as Error, t, 'update.error', 'Failed to update connection.'));
        }
      });
  };

  const handleDelete = (): void => {
    if (!resolvedId) {
      return;
    }
    deleteMutation.mutate(resolvedId, {
      onSuccess: () => {
        setDeleteOpen(false);
        void navigate(routes.connections.list());
      },
      onError: (error) => {
        setDeleteError(getErrorMessage(error, t, 'delete.error', 'Failed to delete connection.'));
      },
    });
  };

  return (
    <PageContent>
      <DocumentTitle title={data?.name ?? t('navigation:pages.connections', 'Connections')} />
      <Button
        variant="text"
        startIcon={<ChevronLeft size={16} />}
        onClick={() => void navigate(routes.connections.list())}
        sx={{mb: 2, alignSelf: 'flex-start'}}
      >
        {t('detail.backToConnections')}
      </Button>

      {isResolving ? (
        <Skeleton variant="rounded" height={480} />
      ) : connectionQuery.error ? (
        <QueryErrorNotice
          error={connectionQuery.error}
          t={t}
          variant="block"
          title={t('detail.loadError.title', 'Failed to load connection')}
          onRetry={() => void connectionQuery.refetch()}
        />
      ) : notFound ? (
        <StatusNotice
          status={404}
          title={t('detail.notFound.title', 'Connection not found')}
          description={t(
            'detail.notFound.description',
            'This connection may have been deleted or the link is incorrect.',
          )}
          action={
            <Button variant="outlined" onClick={() => void navigate(routes.connections.list())}>
              {t('detail.backToConnections')}
            </Button>
          }
        />
      ) : (
        <>
          <Stack direction="row" spacing={2} sx={{alignItems: 'flex-start', mb: 3}}>
            <Box
              sx={{
                width: 52,
                height: 52,
                borderRadius: 2,
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'center',
                bgcolor: 'action.hover',
                flexShrink: 0,
              }}
            >
              {meta.logo}
            </Box>
            <Stack direction="column" spacing={0.5}>
              <Stack direction="row" spacing={1} sx={{alignItems: 'center'}}>
                <Typography variant="h5" sx={{fontWeight: 700}}>
                  {data?.name ?? meta.displayName}
                </Typography>
                {isDefault && (
                  <Tooltip
                    title={isDefaultLocked ? t('detail.defaultBadgeManaged', 'Managed by server configuration.') : ''}
                  >
                    <Chip
                      label={t('card.default', 'Default')}
                      size="small"
                      color="primary"
                      variant="outlined"
                      data-testid="connection-default-chip"
                    />
                  </Tooltip>
                )}
                {isDefaultReady && !isDefault && can('serverconfig', 'update') && (
                  <Tooltip
                    title={
                      isDefaultLocked
                        ? t(
                            'setDefault.lockedReason',
                            'The default email sender is fixed by the deployment configuration.',
                          )
                        : ''
                    }
                  >
                    <span>
                      <Button
                        variant="contained"
                        size="small"
                        disabled={isDefaultLocked}
                        data-testid="connection-set-default-button"
                        onClick={() => setDefaultDialogOpen(true)}
                      >
                        {t('setDefault.action', 'Set as default')}
                      </Button>
                    </span>
                  </Tooltip>
                )}
              </Stack>
              <Stack direction="row" spacing={0.75} sx={{alignItems: 'center'}}>
                <Box sx={{width: 8, height: 8, borderRadius: '50%', bgcolor: 'success.main'}} />
                <Typography variant="body2" sx={{color: 'text.secondary'}}>
                  {t('card.configured')}
                </Typography>
              </Stack>
            </Stack>
          </Stack>

          {isEmailSender && notificationConfigError && (
            <Box sx={{mb: 3}}>
              <QueryErrorNotice
                error={notificationConfigError}
                t={t}
                variant="inline"
                fallbackKey="defaultSender.loadError"
                fallbackDefaultValue="Failed to load the default email sender."
                onRetry={() => void refetchNotificationConfig()}
              />
            </Box>
          )}

          {generalError && (
            <Alert severity="error" onClose={clearSaveError} sx={{mb: 3}}>
              {generalError}
            </Alert>
          )}

          {requiresFreshCredentials && !hasRequiredAuthenticationCredential && (
            <Alert severity="warning" sx={{mb: 3}}>
              {connectionType === ConnectionTypes.SMS_GATEWAY
                ? t(
                    'detail.authentication.gatewayUrlChanged',
                    'The SMS gateway URL changed. Enter fresh credentials before saving.',
                  )
                : t(
                    'detail.authentication.endpointChanged',
                    'The PDP endpoint changed. Enter fresh credentials before saving.',
                  )}{' '}
              <Button size="small" onClick={() => setActiveTab(authenticationTabIndex)}>
                {t('detail.tabs.authentication', 'Authentication')}
              </Button>
            </Alert>
          )}

          <Tabs
            value={activeTab}
            onChange={(_e: SyntheticEvent, v: number) => setActiveTab(v)}
            aria-label="connection settings tabs"
          >
            <Tab label={t('detail.tabs.general')} sx={{textTransform: 'none'}} data-testid="connection-tab-general" />
            {supportsAuthentication && (
              <Tab
                label={t('detail.tabs.authentication', 'Authentication')}
                aria-invalid={!hasRequiredAuthenticationCredential}
                sx={{textTransform: 'none', color: hasRequiredAuthenticationCredential ? undefined : 'error.main'}}
                data-testid="connection-tab-authentication"
              />
            )}
            {supportsAttributes && (
              <Tab
                label={t('detail.tabs.attributeMapping')}
                sx={{textTransform: 'none'}}
                data-testid="connection-tab-attributes"
              />
            )}
            {supportsSubjectMapping && (
              <Tab
                label={t('detail.tabs.subjectMapping', 'Attribute configuration')}
                sx={{textTransform: 'none'}}
                data-testid="connection-tab-subject-mapping"
              />
            )}
            {canDelete && (
              <Tab
                label={t('detail.tabs.advanced', 'Advanced')}
                sx={{textTransform: 'none'}}
                data-testid="connection-tab-advanced"
              />
            )}
          </Tabs>

          <TabPanel value={activeTab} index={0}>
            <Stack direction="column" spacing={4}>
              <SettingsCard title={t('detail.quickCopy.title')} description={t('detail.quickCopy.description')}>
                <ReadOnlyCopyField
                  id="connection-id"
                  label={t('detail.connectionId')}
                  value={data?.id ?? ''}
                  helperText={t('detail.connectionId.hint')}
                />
              </SettingsCard>

              {data?.ouId && <OrganizationUnitSection ouId={data.ouId} />}

              <SettingsCard
                title={
                  generalSettingsCardCopy === 'configuration'
                    ? t('detail.configuration.title', 'Connection configuration')
                    : t('detail.credentials.title', 'Credentials')
                }
                description={
                  generalSettingsCardCopy === 'configuration'
                    ? t(
                        'detail.configuration.description',
                        'Provide the details {{productName}} needs to connect to this service.',
                        {productName},
                      )
                    : t(
                        'detail.credentials.description',
                        'Credentials and endpoints for this connection. Secrets are stored write-only.',
                      )
                }
              >
                <ReadOnlyFieldset readOnly={!canUpdate}>
                  <ConnectionForm
                    type={connectionType}
                    mode="edit"
                    values={values}
                    secretReplacing={secretReplacing}
                    hasStoredSecret
                    vendorDisplayName={meta.displayName}
                    nameError={nameError}
                    showNameField={isCustom}
                    excludeFieldNames={supportsAuthentication ? AUTHENTICATION_METHOD_FIELD_NAMES : undefined}
                    showAuthentication={false}
                    onFieldChange={handleFieldChange}
                    onSecretReplacingChange={setSecretReplacing}
                  />
                </ReadOnlyFieldset>
                {connectionType === ConnectionTypes.VC_ISSUER &&
                  resolvedId &&
                  (values['subjectClaim'] ?? '').trim() !== (baseline['subjectClaim'] ?? '').trim() && (
                    <SubjectClaimChangeWarning connectionId={resolvedId} />
                  )}
                {credentialsMustBeReentered && (
                  <Alert severity="warning" sx={{mt: 2}}>
                    {connectionType === ConnectionTypes.SMTP
                      ? t(
                          'detail.authentication.smtpServerChanged',
                          'The SMTP host, port, or username changed. Enter the password again under Authentication before saving.',
                        )
                      : isCustomServiceVendor
                        ? t(
                            'detail.authentication.originOrUsernameChanged',
                            'The URL origin or username changed. Enter the credentials again under Authentication before saving.',
                          )
                        : t(
                            'detail.authentication.originChanged',
                            'The URL origin changed. Enter the credentials again under Authentication before saving.',
                          )}
                  </Alert>
                )}
              </SettingsCard>

              {hasGenericAuthenticationSection && isConnectionMetaError && (
                <SettingsCard title={t('detail.authentication.title')}>
                  <Alert severity="error">{t('form.authentication.loadError')}</Alert>
                </SettingsCard>
              )}
              {hasGenericAuthenticationSection && !isConnectionMetaError && authenticationMethods.length > 0 && (
                <SettingsCard
                  title={t('detail.authentication.title')}
                  description={t('detail.outboundAuthentication.description', {productName})}
                >
                  <ReadOnlyFieldset readOnly={!canUpdate}>
                    <AuthenticationSection
                      methods={authenticationMethods}
                      values={values}
                      errors={fieldErrors}
                      mode="edit"
                      secretReplacing={outboundSecretReplacing}
                      hasStoredSecret={hasStoredOutboundCredential && !credentialsMustBeReentered}
                      showHeading={false}
                      onFieldChange={handleFieldChange}
                      onSecretReplacingChange={setSecretReplacing}
                    />
                  </ReadOnlyFieldset>
                  {[fieldErrors['url'], fieldErrors['initiateUrl']].includes(
                    HTTPS_REQUIRED_WITH_AUTHENTICATION_ERROR,
                  ) && (
                    <Alert severity="error" sx={{mt: 2}}>
                      {t(
                        HTTPS_REQUIRED_WITH_AUTHENTICATION_ERROR,
                        'Use an https URL when an authentication method is set, or set the method to None.',
                      )}
                    </Alert>
                  )}
                </SettingsCard>
              )}

              {meta.showsUsages && resolvedId && (
                <ConnectionUsagesSection connectionType={connectionType} connectionId={resolvedId} />
              )}
            </Stack>
          </TabPanel>

          {supportsAuthentication && (
            <TabPanel value={activeTab} index={authenticationTabIndex}>
              <SettingsCard
                title={t('detail.authentication.title', 'Authentication')}
                description={
                  connectionType === ConnectionTypes.SMS_GATEWAY
                    ? t(
                        'detail.authentication.gatewayDescription',
                        'Configure how {{productName}} authenticates requests sent to this SMS gateway.',
                        {productName},
                      )
                    : t(
                        'detail.authentication.description',
                        'Configure how {{productName}} authenticates requests sent to this policy decision point.',
                        {productName},
                      )
                }
              >
                <ReadOnlyFieldset readOnly={!canUpdate}>
                  <ServiceAuthenticationMethods
                    method={selectedAuthenticationScheme}
                    bearerToken={values['bearerToken'] ?? ''}
                    basicUsername={values['basicUsername'] ?? ''}
                    basicPassword={values['basicPassword'] ?? ''}
                    httpHeaders={values['httpHeaders'] ?? ''}
                    hasStoredHTTPHeaders={hasStoredHTTPHeaders}
                    storedHTTPHeaders={storedHTTPHeaders}
                    hasStoredSecret={hasStoredCredentialForSelectedScheme}
                    replacing={secretReplacing}
                    errors={authenticationErrors}
                    onChange={(name, value) => {
                      clearSaveError();
                      if (name === 'authenticationScheme') {
                        setSecretReplacing(false);
                        setEditedValues((prev) => ({
                          ...prev,
                          authenticationScheme: value,
                          bearerToken: '',
                          basicUsername: '',
                          basicPassword: '',
                          httpHeaders: '',
                        }));
                        return;
                      }
                      setEditedValues((prev) => ({...prev, [name]: value}));
                    }}
                    onReplacingChange={setSecretReplacing}
                  />
                </ReadOnlyFieldset>
              </SettingsCard>
            </TabPanel>
          )}

          {supportsAttributes && (
            <TabPanel value={activeTab} index={attributeMappingTabIndex}>
              <Stack direction="column" spacing={4}>
                {isCustomServiceVendor && (
                  <Alert severity="info" data-testid="connection-custom-service-attributes-note">
                    {t(
                      'attributeMapping.customServiceNote',
                      'Nothing is preset for a custom service. Attributes it returns keep their names unless you map them, and without account linking a user is matched by the username attribute, or named directly by a userID attribute.',
                    )}
                  </Alert>
                )}
                <ReadOnlyFieldset readOnly={!canUpdate}>
                  <AttributeMappingSection
                    key={`attrs-${resolvedId}-${attrsKey}`}
                    initialConfig={baselineAttr}
                    onChange={(config, isValid) => {
                      setEditedAttr(config);
                      setAttrValid(isValid);
                    }}
                  />
                </ReadOnlyFieldset>
                {/* Locks its own controls, so the permission tree can still be expanded to read. */}
                <AuthorizationMappingSection
                  readOnly={!canUpdate}
                  key={`authz-${resolvedId}-${attrsKey}`}
                  ouId={data?.ouId}
                  initialRuleConfig={baselineAuthzMappings}
                  initialDirectConfig={baselineDirectMappings}
                  onRuleChange={(mappings, isValid) => {
                    setEditedAuthzMappings(mappings);
                    setAuthzMappingsValid(isValid);
                  }}
                  onDirectChange={(mappings, isValid) => {
                    setEditedDirectMappings(mappings);
                    setDirectMappingsValid(isValid);
                  }}
                />
                <ReadOnlyFieldset readOnly={!canUpdate}>
                  <AccountLinkingSection
                    key={`linking-${resolvedId}-${attrsKey}`}
                    initialConfig={baselineLinking}
                    onChange={(linking) => setEditedLinking(linking)}
                  />
                </ReadOnlyFieldset>
                <ReadOnlyFieldset readOnly={!canUpdate}>
                  <SyncSection
                    sync={editedSync ?? baselineSync}
                    onChange={(sync) => {
                      clearSaveError();
                      // A setting changed back to its stored mode keeps the stored value, so an unset
                      // mode stays unset instead of being saved as its default.
                      const normalized: SyncConfiguration = {...sync};
                      SYNC_SETTINGS.forEach(<K extends keyof SyncConfiguration>(setting: K) => {
                        if (effectiveSyncMode(sync, setting) === effectiveSyncMode(baselineSync, setting)) {
                          normalized[setting] = baselineSync?.[setting];
                        }
                      });
                      setEditedSync(normalized);
                    }}
                  />
                </ReadOnlyFieldset>
              </Stack>
            </TabPanel>
          )}

          {supportsSubjectMapping && (
            <TabPanel value={activeTab} index={subjectMappingTabIndex}>
              <ReadOnlyFieldset readOnly={!canUpdate}>
                <SubjectMappingSection
                  values={subjectMappingValues}
                  onChange={(field, value) => {
                    clearSaveError();
                    setEditedSubjectMapping((prev) => ({...prev, [field]: value}));
                  }}
                />
              </ReadOnlyFieldset>
            </TabPanel>
          )}

          {canDelete && (
            <TabPanel value={activeTab} index={advancedTabIndex}>
              <Stack direction="column" spacing={4}>
                <SettingsCard title={t('detail.dangerZone.title')} description={t('detail.dangerZone.description')}>
                  <Typography variant="h6" gutterBottom color="error">
                    {t('detail.dangerZone.delete.title')}
                  </Typography>
                  <Typography variant="body2" sx={{color: 'text.secondary', mb: 3}}>
                    {t(meta.deleteDescriptionKey ?? 'detail.dangerZone.delete.description')}
                  </Typography>
                  <Button
                    variant="contained"
                    color="error"
                    startIcon={<Trash2 size={16} />}
                    onClick={() => {
                      setDeleteError(null);
                      setDeleteOpen(true);
                    }}
                    data-testid="connection-delete-button"
                  >
                    {t('form.actions.delete')}
                  </Button>
                </SettingsCard>
              </Stack>
            </TabPanel>
          )}

          {dirty && canUpdate && (
            <UnsavedChangesBar
              message={t('detail.saveBar.unsaved', 'You have unsaved changes.')}
              resetLabel={t('detail.saveBar.reset', 'Reset')}
              saveLabel={t('detail.saveBar.save', 'Save changes')}
              savingLabel={t('detail.saveBar.saving', 'Saving changes...')}
              isSaving={updateMutation.isPending}
              saveDisabled={!valid}
              onReset={resetEdits}
              onSave={handleSave}
            />
          )}

          <ConnectionDeleteDialog
            open={deleteOpen}
            connectionType={connectionType}
            connectionId={resolvedId ?? ''}
            connectionName={data?.name ?? ''}
            isDefaultEmailSender={isDefault}
            isPending={deleteMutation.isPending}
            error={deleteError}
            onConfirm={handleDelete}
            onClose={() => {
              setDeleteOpen(false);
              setDeleteError(null);
            }}
          />

          {isEmailSender && resolvedId && (
            <SetDefaultEmailSenderDialog
              open={defaultDialogOpen}
              senderId={resolvedId}
              senderName={data?.name ?? ''}
              replacesDefault={replacesDefault}
              onClose={() => setDefaultDialogOpen(false)}
            />
          )}
        </>
      )}
    </PageContent>
  );
}
