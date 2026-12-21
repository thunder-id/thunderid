// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {
  DocumentTitle,
  PageLoadingAnimation,
  QueryErrorNotice,
  SettingsCard,
  UnsavedChangesBar,
} from '@thunderid/components';
import {
  OrganizationAccessSettings,
  useOrganizationAccess,
  useSharingAccess,
} from '@thunderid/configure-resource-sharing';
import {useProjectScope} from '@thunderid/configure-projects';
import {useCapabilitiesContext, useHiddenResources, useRecordAccess, useToast} from '@thunderid/contexts';
import {useLogger} from '@thunderid/logger/react';
import {getErrorMessage, isEqualIgnoringEmpty} from '@thunderid/utils';
import {
  Alert,
  Box,
  Button,
  Chip,
  IconButton,
  PageContent,
  PageTitle,
  Stack,
  Tab,
  Tabs,
  TextField,
  Tooltip,
  Typography,
} from '@wso2/oxygen-ui';
import {ArrowLeft, Edit} from '@wso2/oxygen-ui-icons-react';
import {useCallback, useEffect, useMemo, useState, type JSX, type SyntheticEvent} from 'react';
import {useTranslation} from 'react-i18next';
import {Link, useNavigate, useParams, useSearchParams} from 'react-router';
import useGetDefaultResourceServer from '../api/useGetDefaultResourceServer';
import useGetResourceServer from '../api/useGetResourceServer';
import useUpdateResourceServer from '../api/useUpdateResourceServer';
import AdvancedTab from '../components/resource-server-detail/AdvancedTab';
import ResourceTree from '../components/resource-tree/ResourceTree';
import ResourceServerDeleteDialog from '../components/ResourceServerDeleteDialog';
import SetDefaultResourceServerDialog from '../components/SetDefaultResourceServerDialog';
import {getResourceServerTypeLabel} from '../config/resource-server-types';
import useResourceServerRoutes from '../hooks/useResourceServerRoutes';
import {AuthorizationEngines, isDefaultEligibleType, type AuthorizationEngine} from '../models/resource-server';
import {isValidMcpServerIdentifier} from '../utils/isValidMcpServerIdentifier';

interface EditedFields {
  name: string;
  description: string;
  identifier: string;
  authorizationEngine: AuthorizationEngine;
  pdpConnectionId: string;
}

interface TabPanelProps {
  children?: React.ReactNode;
  index: number;
  value: number;
}

function TabPanel({children = undefined, value, index}: TabPanelProps): JSX.Element {
  return (
    <Box
      role="tabpanel"
      hidden={value !== index}
      id={`resource-server-tabpanel-${index}`}
      aria-labelledby={`resource-server-tab-${index}`}
      sx={{pt: 3, height: value === index ? 'auto' : 0, overflow: 'hidden'}}
    >
      {value === index && children}
    </Box>
  );
}

const TAB_RESOURCES = 0;
const TAB_ORGANIZATION_ACCESS = 1;
const TAB_ADVANCED = 2;

/**
 * A resource server's page. Its body is keyed by the resource server in the URL, so moving to another resource
 * server starts it afresh: unsaved edits and an Organization Access draft belong to the server they were made for.
 */
export default function ResourceServerEditPage(): JSX.Element {
  const {resourceServerId} = useParams<{resourceServerId: string}>();
  return <ResourceServerEdit key={resourceServerId} resourceServerId={resourceServerId} />;
}

function ResourceServerEdit({resourceServerId}: {resourceServerId: string | undefined}): JSX.Element {
  const [searchParams] = useSearchParams();
  const navigate = useNavigate();
  const routes = useResourceServerRoutes();
  const {t} = useTranslation();
  const {can} = useCapabilitiesContext();
  const {showToast} = useToast();
  const logger = useLogger('ResourceServerEditPage');

  const {data: resourceServer, isLoading, error, refetch} = useGetResourceServer(resourceServerId ?? '');
  const {readOnly: isReadOnly, canDelete} = useRecordAccess('rs', resourceServer);
  const {data: defaultConfig, isLoading: isDefaultLoading, error: defaultError} = useGetDefaultResourceServer();
  const updateRs = useUpdateResourceServer();
  const {projectId} = useProjectScope();
  // Inside a project, a resource server of another project is not shown: the page returns to the list.
  const isOtherProject = Boolean(projectId && resourceServer && resourceServer.projectId !== projectId);
  // A hidden resource server is not shown either: a deep link goes to the list instead.
  const {isHiddenResourceServer} = useHiddenResources();
  const isHidden = isHiddenResourceServer(resourceServer?.identifier);
  useEffect(() => {
    if (isOtherProject || isHidden) void navigate(routes.list(), {replace: true});
  }, [isOtherProject, isHidden, navigate, routes]);

  // Resolves an error through the `resourceServers` catalog. `t` defaults to the `common`
  // namespace, so this forwards explicit `ns:` prefixes unchanged and prefixes bare keys with
  // `resourceServers:`, per getErrorMessage's namespace-resolution contract.
  const tForErrors = useCallback(
    (key: string, options?: Record<string, unknown>): string =>
      t(key.includes(':') ? key : `resourceServers:${key}`, options),
    [t],
  );

  const initialTab = searchParams.get('tab') === 'advanced' ? TAB_ADVANCED : TAB_RESOURCES;
  const [activeTab, setActiveTab] = useState(initialTab);
  // The sharing policies load once the Organization Access tab is first opened, then stay loaded for the visit.
  const [accessTabOpened, setAccessTabOpened] = useState(false);
  const sharingAccess = useSharingAccess('rs', resourceServer);
  // Held here rather than in its tab, because inactive tabs unmount and the draft must survive them.
  const organizationAccess = useOrganizationAccess({
    resourcePath: `resource-servers/${resourceServerId}`,
    enabled: Boolean(resourceServerId) && accessTabOpened && sharingAccess.canView,
    wordingNamespace: 'resourceServers',
    // Unsharing a resource server revokes the tokens issued for it in the units that lose it.
    revokesOnUnshare: true,
  });

  const [editedFields, setEditedFields] = useState<Partial<EditedFields>>({});
  const [isEditingName, setIsEditingName] = useState(false);
  const [isEditingDescription, setIsEditingDescription] = useState(false);
  const [tempName, setTempName] = useState('');
  const [tempDescription, setTempDescription] = useState('');
  const [deleteDialogOpen, setDeleteDialogOpen] = useState(false);
  const [defaultDialogOpen, setDefaultDialogOpen] = useState(false);
  // One flag over the whole save (resource server update, then access save), so the Organization Access tab stays
  // locked until the access draft is cleared: an edit made in between would be cleared without being saved.
  const [isSubmitting, setIsSubmitting] = useState(false);

  const handleTabChange = (_e: SyntheticEvent, newValue: number): void => {
    setActiveTab(newValue);
    if (newValue === TAB_ORGANIZATION_ACCESS) setAccessTabOpened(true);
  };

  const handleFieldChange = <Field extends keyof EditedFields>(field: Field, value: EditedFields[Field]): void => {
    if (updateRs.isError) {
      updateRs.reset(); // a save error is stale once the form changes
    }
    setEditedFields((prev) => ({...prev, [field]: value}));
  };

  // Compare each edited field against its saved value, ignoring empty/null differences and
  // surrounding whitespace, so typing a value back to its original clears the unsaved bar.
  const hasFieldChanges = useMemo(() => {
    const norm = (v: unknown): unknown => (typeof v === 'string' ? v.trim() : v);
    const originalOf: Record<string, unknown> = {
      name: resourceServer?.name,
      description: resourceServer?.description,
      identifier: resourceServer?.identifier,
      authorizationEngine: resourceServer?.authorizationEngine?.type ?? AuthorizationEngines.RBAC,
      pdpConnectionId: resourceServer?.authorizationEngine?.properties?.pdpConnectionId,
    };
    return (
      !isReadOnly &&
      Object.entries(editedFields).some(([key, value]) => !isEqualIgnoringEmpty(norm(value), norm(originalOf[key])))
    );
  }, [editedFields, isReadOnly, resourceServer]);
  const hasChanges = hasFieldChanges || organizationAccess.hasChanges;

  // An MCP identifier must be an http or https URL. Like the backend, only check a value the user changed,
  // so a saved identifier from before the rule keeps the server editable.
  const editedIdentifier = editedFields.identifier?.trim() ?? '';
  const isIdentifierInvalid =
    resourceServer?.type === 'MCP' &&
    editedIdentifier.length > 0 &&
    editedIdentifier !== (resourceServer.identifier ?? '').trim() &&
    !isValidMcpServerIdentifier(editedIdentifier);

  const saveOrganizationAccess = (): void => {
    if (!organizationAccess.hasChanges) {
      setIsSubmitting(false);
      return;
    }
    organizationAccess
      .save()
      .catch((err: unknown) => {
        logger.error("Failed to update the resource server's organization access", {error: err});
      })
      .finally(() => setIsSubmitting(false));
  };

  const handleSave = (): void => {
    if (!resourceServer || isSubmitting) return;

    // The resource server is saved first, so a refused organization access change leaves its own settings saved
    // and only the access draft waiting to be retried. A refused update stops the save before the access is touched.
    if (!hasFieldChanges) {
      setIsSubmitting(true);
      saveOrganizationAccess();
      return;
    }

    const nextIdentifier =
      'identifier' in editedFields ? (editedFields.identifier ?? '').trim() : (resourceServer.identifier ?? '').trim();
    if (!nextIdentifier) {
      showToast(t('resourceServers:edit.identifierRequired', 'Identifier is required.'), 'error');
      return;
    }

    const authorizationEngineType =
      editedFields.authorizationEngine ?? resourceServer.authorizationEngine?.type ?? AuthorizationEngines.RBAC;
    const pdpConnectionId =
      'pdpConnectionId' in editedFields
        ? editedFields.pdpConnectionId
        : resourceServer.authorizationEngine?.properties?.pdpConnectionId;

    setIsSubmitting(true);
    updateRs.mutate(
      {
        id: resourceServer.id,
        data: {
          name: editedFields.name ?? resourceServer.name,
          description:
            'description' in editedFields
              ? editedFields.description?.trim()
                ? editedFields.description
                : null
              : (resourceServer.description ?? null),
          identifier: 'identifier' in editedFields ? nextIdentifier : resourceServer.identifier,
          ouId: resourceServer.ouId,
          authorizationEngine: {
            type: authorizationEngineType,
            ...(authorizationEngineType === AuthorizationEngines.AUTHZEN_PDP ? {properties: {pdpConnectionId}} : {}),
          },
        },
      },
      {
        onSuccess: () => {
          setEditedFields({});
          void refetch();
          saveOrganizationAccess();
        },
        onError: (err: Error) => {
          setIsSubmitting(false);
          logger.error('Failed to update resource server', {error: err});
        },
      },
    );
  };

  const listUrl = routes.list();

  const resourceTypeTitle = t('resourceServers:listing.title', 'Resource servers');

  if (isLoading || isOtherProject || isHidden) {
    return (
      <>
        <DocumentTitle title={resourceTypeTitle} />
        <PageLoadingAnimation />
      </>
    );
  }

  if (error) {
    return (
      <PageContent>
        <DocumentTitle title={resourceTypeTitle} />
        <QueryErrorNotice
          error={error}
          t={tForErrors}
          variant="block"
          title={t('resourceServers:edit.errorTitle', 'Failed to load resource server')}
          onRetry={() => void refetch()}
          action={
            <Button
              onClick={() => {
                (async (): Promise<void> => {
                  await navigate(listUrl);
                })().catch((err: unknown) => {
                  logger.error('Failed to navigate back', {error: err});
                });
              }}
              startIcon={<ArrowLeft size={16} />}
            >
              {t('resourceServers:edit.back', 'Back to resource servers')}
            </Button>
          }
        />
      </PageContent>
    );
  }

  if (!resourceServer) {
    return (
      <PageContent>
        <DocumentTitle title={resourceTypeTitle} />
        <Alert severity="warning" sx={{mb: 2}}>
          {t('resourceServers:edit.notFound', 'Resource server not found.')}
        </Alert>
        <Button
          startIcon={<ArrowLeft size={16} />}
          onClick={() => {
            (async (): Promise<void> => {
              await navigate(listUrl);
            })().catch((err: unknown) => {
              logger.error('Failed to navigate back', {error: err});
            });
          }}
        >
          {t('resourceServers:edit.back', 'Back to resource servers')}
        </Button>
      </PageContent>
    );
  }

  // Only trust the default config once it has resolved; otherwise the page would
  // briefly render "Set as default" for the actual default before the config loads.
  const isDefaultReady = !isDefaultLoading && !defaultError;
  const isDefault = isDefaultReady && resourceServer.id === defaultConfig?.merged?.resourceServerId;
  // A declarative (read-only) default is locked; the backend rejects any write, so the
  // action can never succeed and must not be offered.
  const isDefaultLocked = isDefaultReady && Boolean(defaultConfig?.readOnly?.resourceServerId);
  // Only API and custom servers are eligible, as in the list menu and the creation wizard. The badge
  // above is deliberately not gated on this, so a default set outside the console still shows up.
  const isDefaultEligible = isDefaultEligibleType(resourceServer.type);

  return (
    <PageContent>
      <DocumentTitle title={resourceServer.name} />
      {resourceServer.isReadOnly && (
        <Alert severity="info" sx={{mb: 2}}>
          {t('common:messages.readOnlyResource', 'This resource is read-only and cannot be modified.')}
        </Alert>
      )}

      <PageTitle>
        <PageTitle.BackButton component={<Link to={listUrl} />}>
          {t('resourceServers:edit.back', 'Back to resource servers')}
        </PageTitle.BackButton>
        <PageTitle.Header>
          <Stack direction="row" spacing={1} sx={{alignItems: 'center', mb: 1}}>
            {isEditingName ? (
              <TextField
                value={tempName}
                onChange={(e) => setTempName(e.target.value)}
                onBlur={() => {
                  if (tempName.trim()) {
                    handleFieldChange('name', tempName.trim());
                  }
                  setIsEditingName(false);
                }}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') {
                    if (tempName.trim()) {
                      handleFieldChange('name', tempName.trim());
                    }
                    setIsEditingName(false);
                  } else if (e.key === 'Escape') {
                    setIsEditingName(false);
                  }
                }}
                size="small"
              />
            ) : (
              <>
                <Typography variant="h3">{editedFields.name ?? resourceServer.name}</Typography>
                {!isReadOnly && (
                  <IconButton
                    size="small"
                    onClick={() => {
                      setTempName(editedFields.name ?? resourceServer.name);
                      setIsEditingName(true);
                    }}
                    sx={{opacity: 0.6, '&:hover': {opacity: 1}}}
                  >
                    <Edit size={16} />
                  </IconButton>
                )}
              </>
            )}
            {isDefaultReady && isDefault && (
              <Tooltip
                title={
                  isDefaultLocked
                    ? t('resourceServers:edit.defaultBadgeManaged', 'Managed by server configuration.')
                    : ''
                }
              >
                <Chip
                  label={t('resourceServers:edit.defaultBadge', 'Default resource server')}
                  size="small"
                  color="primary"
                  variant="outlined"
                />
              </Tooltip>
            )}
            {isDefaultReady && !isDefault && !isDefaultLocked && isDefaultEligible && can('serverconfig', 'update') && (
              <Button variant="contained" size="small" onClick={() => setDefaultDialogOpen(true)}>
                {t('resourceServers:actions.setAsDefault', 'Set as default')}
              </Button>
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
                  handleFieldChange('description', tempDescription.trim());
                  setIsEditingDescription(false);
                }}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' && e.ctrlKey) {
                    handleFieldChange('description', tempDescription.trim());
                    setIsEditingDescription(false);
                  } else if (e.key === 'Escape') {
                    setIsEditingDescription(false);
                  }
                }}
                size="small"
                placeholder={t('resourceServers:edit.descriptionPlaceholder', 'Add a description')}
                sx={{maxWidth: '600px', '& .MuiInputBase-root': {fontSize: '0.875rem'}}}
              />
            ) : (
              <>
                <Typography variant="body2" sx={{color: 'text.secondary'}}>
                  {editedFields.description ??
                    resourceServer.description ??
                    t('resourceServers:edit.noDescription', 'No description')}
                </Typography>
                {!isReadOnly && (
                  <IconButton
                    size="small"
                    onClick={() => {
                      setTempDescription(editedFields.description ?? resourceServer.description ?? '');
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
          <Box sx={{mt: 1, display: 'flex', gap: 1, alignItems: 'center'}}>
            <Chip
              label={getResourceServerTypeLabel(resourceServer.type, t)}
              size="small"
              color="primary"
              variant="outlined"
              sx={{fontSize: '0.7rem'}}
            />
            {resourceServer.isOwnedByOU === false ? (
              <Chip label={t('resourceServers:edit.sharedResourceServer', 'Shared')} size="small" variant="outlined" />
            ) : (
              resourceServer.isReadOnly && (
                <Chip label={t('resourceServers:edit.systemResourceServer', 'System')} size="small" color="default" />
              )
            )}
          </Box>
        </PageTitle.SubHeader>
      </PageTitle>

      <Tabs
        value={activeTab}
        onChange={handleTabChange}
        aria-label={t('resourceServers:edit.tabs', 'Resource server settings')}
      >
        <Tab
          label={
            resourceServer.type === 'MCP'
              ? t('resourceServers:edit.tab.capabilities', 'Capabilities')
              : t('resourceServers:edit.tab.resources', 'Resources')
          }
          id="resource-server-tab-0"
          aria-controls="resource-server-tabpanel-0"
          sx={{textTransform: 'none'}}
        />
        {sharingAccess.canView && (
          <Tab
            label={t('resourceServers:edit.tab.organizationAccess', 'Organization Access')}
            id="resource-server-tab-1"
            aria-controls="resource-server-tabpanel-1"
            value={TAB_ORGANIZATION_ACCESS}
            sx={{textTransform: 'none'}}
          />
        )}
        <Tab
          label={t('resourceServers:edit.tab.advanced', 'Advanced')}
          id="resource-server-tab-2"
          aria-controls="resource-server-tabpanel-2"
          value={TAB_ADVANCED}
          sx={{textTransform: 'none'}}
        />
      </Tabs>

      <TabPanel value={activeTab} index={TAB_RESOURCES}>
        <Box sx={{height: 'calc(100vh - 540px)', minHeight: 300}}>
          <ResourceTree
            resourceServer={resourceServer}
            onRefresh={() => {
              void refetch();
            }}
          />
        </Box>
      </TabPanel>

      {sharingAccess.canView && (
        <TabPanel value={activeTab} index={TAB_ORGANIZATION_ACCESS}>
          <OrganizationAccessSettings
            access={organizationAccess}
            ownerOuId={resourceServer.ouId}
            resourceName={resourceServer.name}
            readOnly={sharingAccess.readOnly || isSubmitting}
            errorNamespace="resourceServers"
          />
        </TabPanel>
      )}

      <TabPanel value={activeTab} index={TAB_ADVANCED}>
        <AdvancedTab
          key={resourceServer.id}
          resourceServer={resourceServer}
          identifier={editedFields.identifier ?? resourceServer.identifier ?? ''}
          authorizationEngine={
            editedFields.authorizationEngine ?? resourceServer.authorizationEngine?.type ?? AuthorizationEngines.RBAC
          }
          pdpConnectionId={
            editedFields.pdpConnectionId ?? resourceServer.authorizationEngine?.properties?.pdpConnectionId ?? ''
          }
          isIdentifierInvalid={isIdentifierInvalid}
          onIdentifierChange={(v) => handleFieldChange('identifier', v)}
          onAuthorizationEngineChange={(v) => handleFieldChange('authorizationEngine', v)}
          onPDPConnectionChange={(v) => handleFieldChange('pdpConnectionId', v)}
        />

        {canDelete && (
          <SettingsCard
            title={t('resourceServers:edit.dangerZone.title', 'Danger zone')}
            description={
              resourceServer.type === 'MCP'
                ? t('resourceServers:edit.dangerZone.descriptionMcp', 'Irreversible actions for this MCP server.')
                : t('resourceServers:edit.dangerZone.description', 'Irreversible actions for this resource server.')
            }
            slotProps={{root: {sx: {mt: 3}}}}
          >
            <Typography variant="h6" gutterBottom color="error">
              {resourceServer.type === 'MCP'
                ? t('resourceServers:edit.dangerZone.deleteServer.titleMcp', 'Delete MCP server')
                : t('resourceServers:edit.dangerZone.deleteServer.title', 'Delete resource server')}
            </Typography>
            <Typography variant="body2" sx={{color: 'text.secondary', mb: 3}}>
              {resourceServer.type === 'MCP'
                ? t(
                    'resourceServers:edit.dangerZone.deleteServer.descriptionMcp',
                    'Permanently delete this MCP server and all associated data. This action cannot be undone.',
                  )
                : t(
                    'resourceServers:edit.dangerZone.deleteServer.description',
                    'Permanently delete this resource server and all associated data. This action cannot be undone.',
                  )}
            </Typography>
            <Button variant="contained" color="error" onClick={() => setDeleteDialogOpen(true)}>
              {resourceServer.type === 'MCP'
                ? t('resourceServers:edit.dangerZone.deleteServerMcp', 'Delete MCP server')
                : t('resourceServers:edit.dangerZone.deleteServer', 'Delete resource server')}
            </Button>
          </SettingsCard>
        )}

        <ResourceServerDeleteDialog
          open={deleteDialogOpen}
          resourceServer={resourceServer}
          onClose={() => setDeleteDialogOpen(false)}
          onSuccess={() => {
            (async (): Promise<void> => {
              await navigate(listUrl);
            })().catch((err: unknown) => {
              logger.error('Failed to navigate after delete', {error: err});
            });
          }}
        />
      </TabPanel>

      {(hasChanges || isSubmitting) && (
        <UnsavedChangesBar
          message={t('resourceServers:edit.unsavedChanges', 'You have unsaved changes.')}
          resetLabel={t('common:actions.reset', 'Reset')}
          saveLabel={t('common:save', 'Save')}
          savingLabel={t('common:saving', 'Saving…')}
          isSaving={isSubmitting || updateRs.isPending || organizationAccess.isSaving}
          resetDisabled={isSubmitting || updateRs.isPending || organizationAccess.isSaving}
          saveDisabled={isIdentifierInvalid}
          error={
            (updateRs.error
              ? getErrorMessage(updateRs.error, tForErrors, 'edit.saveError', 'Failed to save changes.')
              : undefined) ??
            (organizationAccess.saveError
              ? getErrorMessage(
                  organizationAccess.saveError,
                  tForErrors,
                  'edit.organizationAccess.saveError',
                  'Failed to update organization access. Please try again.',
                )
              : undefined)
          }
          onReset={() => {
            if (updateRs.isError) {
              updateRs.reset(); // a save error is stale once the form resets
            }
            setEditedFields({});
            organizationAccess.reset();
          }}
          onSave={handleSave}
        />
      )}

      <SetDefaultResourceServerDialog
        open={defaultDialogOpen}
        resourceServer={resourceServer}
        onClose={() => setDefaultDialogOpen(false)}
      />
    </PageContent>
  );
}
