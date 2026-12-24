// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useIsMutating} from '@tanstack/react-query';
import {DocumentTitle, PageLoadingAnimation, QueryErrorNotice, UnsavedChangesBar} from '@thunderid/components';
import {arePermissionsEqual, type ResourcePermissions} from '@thunderid/configure-resource-servers';
import {useOrganizationAccess, useSharingAccess} from '@thunderid/configure-resource-sharing';
import {useProjectScope} from '@thunderid/configure-projects';
import {useRecordAccess} from '@thunderid/contexts';
import {useLogger} from '@thunderid/logger/react';
import {getErrorMessage, isEqualIgnoringEmpty} from '@thunderid/utils';
import {
  Box,
  Stack,
  Typography,
  Button,
  TextField,
  Alert,
  IconButton,
  Tabs,
  Tab,
  PageContent,
  PageTitle,
} from '@wso2/oxygen-ui';
import {ArrowLeft, Edit} from '@wso2/oxygen-ui-icons-react';
import {useState, useCallback, useEffect, useMemo, useRef} from 'react';
import type {ReactNode, SyntheticEvent, JSX} from 'react';
import {useTranslation} from 'react-i18next';
import {Link, useNavigate, useParams} from 'react-router';
import useGetRole from '../api/useGetRole';
import useUpdateRole, {ROLE_MUTATION_KEY} from '../api/useUpdateRole';
import EditAdvancedSettings from '../components/edit-role/advanced-settings/EditAdvancedSettings';
import EditAssignmentsSettings from '../components/edit-role/assignments-settings/EditAssignmentsSettings';
import EditGeneralSettings from '../components/edit-role/general-settings/EditGeneralSettings';
import EditOrganizationAccessSettings from '../components/edit-role/organization-access/EditOrganizationAccessSettings';
import EditPermissionsSettings from '../components/edit-role/permissions-settings/EditPermissionsSettings';
import RoleDeleteDialog from '../components/RoleDeleteDialog';
import RoleConstraints from '../constants/role-constraints';
import useRoleRoutes from '../hooks/useRoleRoutes';
import type {Role} from '../models/role';

// The Organization Access tab's position, whose first opening loads the role's sharing policies.
const ORGANIZATION_ACCESS_TAB_INDEX = 3;
// The Advanced tab's position, which stays the same when the Organization Access tab is hidden.
const ADVANCED_TAB_INDEX = 4;

interface TabPanelProps {
  children?: ReactNode;
  index: number;
  value: number;
}

function TabPanel({children = null, value, index, ...other}: TabPanelProps): JSX.Element {
  return (
    <div
      role="tabpanel"
      hidden={value !== index}
      id={`role-tabpanel-${index}`}
      aria-labelledby={`role-tab-${index}`}
      style={value !== index ? {display: 'none'} : undefined}
      {...other}
    >
      <Box sx={{py: 3}}>{children}</Box>
    </div>
  );
}

export default function RoleEditPage(): JSX.Element {
  const {roleId} = useParams<{roleId: string}>();
  const navigate = useNavigate();
  const routes = useRoleRoutes();
  const {t} = useTranslation('roles');
  const logger = useLogger('RoleEditPage');

  const {data: role, isLoading, error: fetchError, refetch} = useGetRole(roleId ?? '');
  const {readOnly: isReadOnly, canDelete} = useRecordAccess('role', role);
  const {projectId} = useProjectScope();
  // Inside a project, a role of another project is not shown: the page returns to the list.
  const isOtherProject = Boolean(projectId && role && role.projectId !== projectId);
  useEffect(() => {
    if (isOtherProject) void navigate(routes.roles.list(), {replace: true});
  }, [isOtherProject, navigate, routes]);
  const updateRole = useUpdateRole();
  const isRoleUpdating = useIsMutating({mutationKey: ROLE_MUTATION_KEY}) > 0;
  const [activeTab, setActiveTab] = useState(0);
  // The sharing policies load once the Organization Access tab is first opened, not on every visit to
  // the role, and then stay loaded for the rest of the visit.
  const [accessTabOpened, setAccessTabOpened] = useState(false);
  const sharingAccess = useSharingAccess('role', role);
  // Held here rather than in its tab, because inactive tabs unmount and the draft must survive them.
  const organizationAccess = useOrganizationAccess({
    resourcePath: `roles/${roleId}`,
    enabled: Boolean(roleId) && accessTabOpened && sharingAccess.canView,
    // The tab's sentences say what access means for a role: `roles:organizationAccess.*`.
    wordingNamespace: 'roles',
    // Unsharing a role revokes its permissions from its holders' tokens in the units that lose it.
    revokesOnUnshare: true,
  });

  const [editedRole, setEditedRole] = useState<Partial<Role>>({});
  const [deleteDialogOpen, setDeleteDialogOpen] = useState<boolean>(false);
  const [isEditingName, setIsEditingName] = useState(false);
  const [isEditingDescription, setIsEditingDescription] = useState(false);
  // One flag over the whole save (role update, refetch, then access save), so the bar's Save and Reset
  // stay disabled between the steps. The ref also drops a second click before the re-render lands.
  const [isSubmitting, setIsSubmitting] = useState(false);
  const submittingRef = useRef(false);
  const [tempName, setTempName] = useState('');
  const [tempDescription, setTempDescription] = useState('');
  const listUrl = routes.roles.list();

  const handleBack = async (): Promise<void> => {
    await navigate(listUrl);
  };

  const handleTabChange = (_event: SyntheticEvent, newValue: number): void => {
    setActiveTab(newValue);
    if (newValue === ORGANIZATION_ACCESS_TAB_INDEX) setAccessTabOpened(true);
  };

  const handleFieldChange = useCallback(
    (field: keyof Role, value: unknown): void => {
      updateRole.reset(); // a save error is stale once the form changes
      setEditedRole((prev) => ({...prev, [field]: value}));
    },
    [updateRole],
  );

  const serverPermissions = useMemo(() => role?.permissions ?? [], [role]);

  const handlePermissionsChange = useCallback(
    (next: ResourcePermissions[]): void => {
      updateRole.reset(); // a save error is stale once the form changes
      setEditedRole((prev) => {
        if (arePermissionsEqual(next, serverPermissions)) {
          const {permissions: _permissions, ...rest} = prev;
          void _permissions;
          return rest;
        }
        return {...prev, permissions: next};
      });
    },
    [serverPermissions, updateRole],
  );

  const hasRoleChanges = useMemo(
    () =>
      !isReadOnly &&
      Object.entries(editedRole).some(([key, value]) => !isEqualIgnoringEmpty(value, role?.[key as keyof Role])),
    [editedRole, isReadOnly, role],
  );
  const hasChanges = hasRoleChanges || organizationAccess.hasChanges;

  const handleSave = useCallback(async (): Promise<void> => {
    if (submittingRef.current || !role || !roleId) return;

    // The role is saved first, so a refused organization access change leaves the role's own settings
    // saved and only the access draft waiting to be retried. A refused role update stops the save
    // before the access is touched.
    submittingRef.current = true;
    setIsSubmitting(true);
    try {
      if (hasRoleChanges) {
        const updatedData = {
          name: editedRole.name ?? role.name,
          description: 'description' in editedRole ? editedRole.description : role.description,
          ouId: role.ouId,
          permissions: editedRole.permissions ?? role.permissions ?? [],
        };
        try {
          await updateRole.mutateAsync({roleId, data: updatedData});
        } catch (err: unknown) {
          logger.error('Failed to update role', {error: err});
          return;
        }
        setEditedRole({});
        await refetch();
      }
      if (organizationAccess.hasChanges) {
        await organizationAccess.save().catch((err: unknown) => {
          logger.error("Failed to update the role's organization access", {error: err});
        });
      }
    } finally {
      submittingRef.current = false;
      setIsSubmitting(false);
    }
  }, [role, roleId, hasRoleChanges, editedRole, updateRole, refetch, organizationAccess, logger]);

  const effectiveDescription = 'description' in editedRole ? (editedRole.description ?? '') : (role?.description ?? '');

  const handleDeleteSuccess = (): void => {
    (async (): Promise<void> => {
      await navigate(listUrl);
    })().catch((_error: unknown) => {
      logger.error('Failed to navigate after deleting role', {error: _error});
    });
  };

  const resourceTypeTitle = t('navigation:pages.roles', 'Roles');

  if (isLoading || isOtherProject) {
    return (
      <>
        <DocumentTitle title={resourceTypeTitle} />
        <PageLoadingAnimation />
      </>
    );
  }

  if (fetchError) {
    return (
      <PageContent>
        <DocumentTitle title={resourceTypeTitle} />
        <QueryErrorNotice
          error={fetchError}
          t={t}
          variant="block"
          title={t('edit.page.error', 'Failed to load role')}
          onRetry={() => void refetch()}
          action={
            <Button
              onClick={() => {
                handleBack().catch((error: unknown) => {
                  logger.error('Failed to navigate back', {error});
                });
              }}
              startIcon={<ArrowLeft size={16} />}
            >
              {t('edit.page.back', 'Back to roles')}
            </Button>
          }
        />
      </PageContent>
    );
  }

  if (!role) {
    return (
      <PageContent>
        <DocumentTitle title={resourceTypeTitle} />
        <Alert severity="warning" sx={{mb: 2}}>
          {t('edit.page.notFound', 'Role not found')}
        </Alert>
        <Button
          onClick={() => {
            handleBack().catch((error: unknown) => {
              logger.error('Failed to navigate back', {error});
            });
          }}
          startIcon={<ArrowLeft size={16} />}
        >
          {t('edit.page.back', 'Back to roles')}
        </Button>
      </PageContent>
    );
  }

  return (
    <PageContent>
      <DocumentTitle title={role.name} />
      {role.isReadOnly && (
        <Alert severity="info" sx={{mb: 2}}>
          {t('common:messages.readOnlyResource', 'This resource is read-only and cannot be modified.')}
        </Alert>
      )}
      {/* Header */}
      <PageTitle>
        <PageTitle.BackButton component={<Link to={listUrl} />}>
          {t('edit.page.back', 'Back to roles')}
        </PageTitle.BackButton>
        <PageTitle.Header>
          <Stack direction="row" spacing={1} sx={{alignItems: 'center', mb: 1}}>
            {isEditingName ? (
              <TextField
                // eslint-disable-next-line jsx-a11y/no-autofocus
                autoFocus
                value={tempName}
                onChange={(e) => setTempName(e.target.value)}
                onBlur={() => {
                  const trimmed = tempName.trim();
                  const current = (editedRole.name ?? role.name).trim();
                  // The API rejects names outside these bounds, so an out of range rename is discarded here.
                  if (
                    trimmed !== current &&
                    trimmed.length >= RoleConstraints.NAME_MIN_LENGTH &&
                    trimmed.length <= RoleConstraints.NAME_MAX_LENGTH
                  ) {
                    handleFieldChange('name', trimmed);
                  }
                  setIsEditingName(false);
                }}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') {
                    (e.target as HTMLInputElement).blur();
                  } else if (e.key === 'Escape') {
                    setTempName(editedRole.name ?? role.name);
                    (e.target as HTMLInputElement).blur();
                  }
                }}
                size="small"
              />
            ) : (
              <>
                <Typography variant="h3">{editedRole.name ?? role.name}</Typography>
                {!isReadOnly && (
                  <IconButton
                    size="small"
                    aria-label={t('edit.page.editName', 'Edit role name')}
                    onClick={() => {
                      setTempName(editedRole.name ?? role.name);
                      setIsEditingName(true);
                    }}
                    sx={{opacity: 0.6, '&:hover': {opacity: 1}}}
                  >
                    <Edit size={16} />
                  </IconButton>
                )}
              </>
            )}
          </Stack>
        </PageTitle.Header>
        <PageTitle.SubHeader component="div">
          <Stack direction="row" spacing={1} sx={{alignItems: 'flex-start'}}>
            {isEditingDescription ? (
              <TextField
                // eslint-disable-next-line jsx-a11y/no-autofocus
                autoFocus
                fullWidth
                multiline
                rows={2}
                value={tempDescription}
                onChange={(e) => setTempDescription(e.target.value)}
                onBlur={() => {
                  const trimmed = tempDescription.trim();
                  if (trimmed !== effectiveDescription) {
                    handleFieldChange('description', trimmed || undefined);
                  }
                  setIsEditingDescription(false);
                }}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' && e.ctrlKey) {
                    (e.target as HTMLInputElement).blur();
                  } else if (e.key === 'Escape') {
                    setTempDescription(effectiveDescription);
                    (e.target as HTMLInputElement).blur();
                  }
                }}
                size="small"
                placeholder={t('edit.page.description.placeholder', 'Add a description...')}
                sx={{maxWidth: '600px', '& .MuiInputBase-root': {fontSize: '0.875rem'}}}
              />
            ) : (
              <>
                <Typography component="span" variant="body2" sx={{color: 'text.secondary'}}>
                  {effectiveDescription || t('edit.page.description.empty', 'No description')}
                </Typography>
                {!isReadOnly && (
                  <IconButton
                    size="small"
                    aria-label={t('edit.page.editDescription', 'Edit role description')}
                    onClick={() => {
                      setTempDescription(effectiveDescription);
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
      </PageTitle>

      {/* Tabs */}
      <Tabs value={activeTab} onChange={handleTabChange} aria-label={t('edit.page.settingsTabs', 'Role settings tabs')}>
        <Tab
          label={t('edit.page.tabs.general', 'General')}
          id="role-tab-0"
          aria-controls="role-tabpanel-0"
          sx={{textTransform: 'none'}}
        />
        <Tab
          label={t('edit.page.tabs.permissions', 'Permissions')}
          id="role-tab-1"
          aria-controls="role-tabpanel-1"
          sx={{textTransform: 'none'}}
        />
        <Tab
          label={t('edit.page.tabs.assignments', 'Assignments')}
          id="role-tab-2"
          aria-controls="role-tabpanel-2"
          sx={{textTransform: 'none'}}
        />
        {sharingAccess.canView && (
          <Tab
            label={t('edit.page.tabs.organizationAccess', 'Organization Access')}
            id="role-tab-3"
            aria-controls="role-tabpanel-3"
            value={ORGANIZATION_ACCESS_TAB_INDEX}
            sx={{textTransform: 'none'}}
          />
        )}
        {canDelete && (
          <Tab
            label={t('edit.page.tabs.advanced', 'Advanced')}
            id="role-tab-4"
            aria-controls="role-tabpanel-4"
            value={ADVANCED_TAB_INDEX}
            sx={{textTransform: 'none'}}
          />
        )}
      </Tabs>

      {/* Tab Panels */}
      <>
        <TabPanel value={activeTab} index={0}>
          <EditGeneralSettings role={role} />
        </TabPanel>

        <TabPanel value={activeTab} index={1}>
          <EditPermissionsSettings
            permissions={editedRole.permissions ?? serverPermissions}
            onPermissionsChange={handlePermissionsChange}
            isReadOnly={isReadOnly}
            // A role can hold permissions only of the resource servers its organization unit owns or is shared. A
            // role shared in, or otherwise read only, lists every server the admin can see, so its permissions show.
            ouId={isReadOnly ? undefined : role.ouId}
          />
        </TabPanel>

        <TabPanel value={activeTab} index={2}>
          <EditAssignmentsSettings roleId={role.id} ouId={role.ouId} isReadOnly={isReadOnly} />
        </TabPanel>

        {sharingAccess.canView && (
          <TabPanel value={activeTab} index={ORGANIZATION_ACCESS_TAB_INDEX}>
            <EditOrganizationAccessSettings role={role} readOnly={sharingAccess.readOnly} access={organizationAccess} />
          </TabPanel>
        )}

        {canDelete && (
          <TabPanel value={activeTab} index={ADVANCED_TAB_INDEX}>
            <EditAdvancedSettings onDeleteClick={() => setDeleteDialogOpen(true)} />
          </TabPanel>
        )}
      </>

      {/* Delete Dialog */}
      <RoleDeleteDialog
        open={deleteDialogOpen}
        roleId={roleId ?? null}
        onClose={() => setDeleteDialogOpen(false)}
        onSuccess={handleDeleteSuccess}
      />

      {/* Floating Action Bar */}
      {(hasChanges || isSubmitting) && (
        <UnsavedChangesBar
          message={t('edit.page.unsavedChanges', 'You have unsaved changes')}
          resetLabel={t('edit.page.reset', 'Reset')}
          saveLabel={t('edit.page.save', 'Save changes')}
          savingLabel={t('edit.page.saving', 'Saving...')}
          isSaving={isSubmitting || updateRole.isPending || organizationAccess.isSaving}
          resetDisabled={isSubmitting || updateRole.isPending || organizationAccess.isSaving}
          saveDisabled={isRoleUpdating}
          error={
            (updateRole.error
              ? getErrorMessage(updateRole.error, t, 'update.error', 'Failed to update role. Please try again.')
              : undefined) ??
            (organizationAccess.saveError
              ? getErrorMessage(
                  organizationAccess.saveError,
                  t,
                  'edit.organizationAccess.save.error',
                  'Failed to update organization access. Please try again.',
                )
              : undefined)
          }
          onReset={() => {
            updateRole.reset();
            setEditedRole({});
            organizationAccess.reset();
          }}
          onSave={() => {
            handleSave().catch(() => {
              /* noop */
            });
          }}
        />
      )}
    </PageContent>
  );
}
