// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {
  AccessStatusBanner,
  AccountStatusAction,
  type CredentialResetField,
  DocumentTitle,
  PageLoadingAnimation,
  QueryErrorNotice,
  ResourceAvatar,
  SettingsCard,
  UnsavedChangesBar,
  getInitials,
} from '@thunderid/components';
import {useOrganizationAccess, useSharingAccess} from '@thunderid/configure-resource-sharing';
import {useProjectScope} from '@thunderid/configure-projects';
import {useRecordAccess} from '@thunderid/contexts';
import {useResolveDisplayName} from '@thunderid/hooks';
import {useLogger} from '@thunderid/logger/react';
import {useThunderID} from '@thunderid/react';
import type {User} from '@thunderid/types';
import {isEqualIgnoringEmpty} from '@thunderid/utils';
import {
  Box,
  Stack,
  Typography,
  Button,
  Alert,
  Chip,
  Tabs,
  Tab,
  TextField,
  InputAdornment,
  Tooltip,
  IconButton,
  PageContent,
  PageTitle,
} from '@wso2/oxygen-ui';
import {ArrowLeft, Copy, Check} from '@wso2/oxygen-ui-icons-react';
import {useState, useEffect, useMemo, useCallback, useRef, type SyntheticEvent, type ReactNode, type JSX} from 'react';
import {useTranslation} from 'react-i18next';
import {Link, useNavigate, useParams} from 'react-router';
import useGetUser from '../api/useGetUser';
import useGetUserType from '../api/useGetUserType';
import useGetUserTypes from '../api/useGetUserTypes';
import useUpdateUser from '../api/useUpdateUser';
import AttributesSummarySection from '../components/edit-user/AttributesSummarySection';
import CredentialsTabPanel from '../components/edit-user/CredentialsTabPanel';
import EditUserAttributes from '../components/edit-user/EditUserAttributes';
import EditOrganizationAccessSettings from '../components/edit-user/organization-access/EditOrganizationAccessSettings';
import OwnedAgentsSection from '../components/edit-user/OwnedAgentsSection';
import QuickCopySection from '../components/edit-user/QuickCopySection';
import UserRolesSection from '../components/edit-user/UserRolesSection';
import UserDeleteDialog from '../components/UserDeleteDialog';
import UserConstants from '../constants/user-constants';
import UserQueryKeys from '../constants/user-query-keys';
import useUserRoutes from '../hooks/useUserRoutes';
import {dropNonConformingOptionalAttributes} from '../utils/dropNonConformingAttributes';
import getUserErrorMessage from '../utils/getUserErrorMessage';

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
      id={`user-tabpanel-${index}`}
      aria-labelledby={`user-tab-${index}`}
      {...other}
    >
      {value === index && <Box sx={{py: 3}}>{children}</Box>}
    </div>
  );
}

interface TabConfig {
  key: string;
  label: string;
  render: () => ReactNode;
}

export interface UserEditPageProps {
  /**
   * Renders the "Sessions" tab content. Only a host app whose server keeps SSO sessions supplies it, so
   * the tab is omitted entirely when this is not provided.
   */
  renderSessions?: (userId: string) => ReactNode;
}

export default function UserEditPage({renderSessions = undefined}: UserEditPageProps) {
  const navigate = useNavigate();
  const {t} = useTranslation();
  const logger = useLogger('UserEditPage');
  const {resolveDisplayName} = useResolveDisplayName({handlers: {t}});
  const {userId} = useParams<{userId: string}>();
  const routes = useUserRoutes();

  const [activeTab, setActiveTab] = useState(0);
  const [editedUser, setEditedUser] = useState<Partial<User>>({});
  // Bumped on Save/Reset to force EditUserAttributes to remount with a clean form — it keeps
  // its own react-hook-form state locally, which a `setEditedUser({})` alone wouldn't reset.
  const [attributesResetKey, setAttributesResetKey] = useState(0);
  const [deleteDialogOpen, setDeleteDialogOpen] = useState(false);
  const [copiedField, setCopiedField] = useState<string | null>(null);
  const copyTimeoutRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  const {data: user, isLoading: isUserLoading, error: userError, refetch} = useGetUser(userId);
  const {readOnly, canDelete, canChangeState} = useRecordAccess('user', user);
  const {projectId} = useProjectScope();
  // Inside a project, a user of another project or of the organization is not shown: the page returns to
  // the list.
  const isOtherProject = Boolean(projectId && user && user.projectId !== projectId);
  useEffect(() => {
    if (isOtherProject) void navigate(routes.list(), {replace: true});
  }, [isOtherProject, navigate, routes]);
  const updateUserMutation = useUpdateUser();
  const {user: signedInUser} = useThunderID() as {user?: Record<string, unknown> | null};
  // The server refuses every lifecycle operation on the operator's own account.
  const isSignedInUser = Boolean(userId && (signedInUser?.['sub'] === userId || signedInUser?.['id'] === userId));
  const handleStatusChanged = useCallback((): void => {
    void refetch();
  }, [refetch]);

  // Get all schemas to find the schema ID from the schema handle
  const {
    data: userTypeList,
    isLoading: isUserTypeListLoading,
    error: userTypeListError,
    refetch: refetchUserTypeList,
  } = useGetUserTypes();

  // Find the schema ID based on the user's type (which is the schema handle)
  const matchedSchema = userTypeList?.types?.find((s) => s.handle === user?.type);

  const schemaId = matchedSchema?.id;

  const {
    data: userTypeDetails,
    isLoading: isSchemaLoading,
    error: schemaError,
    refetch: refetchUserType,
  } = useGetUserType(schemaId);

  const credentialFields: CredentialResetField[] = useMemo(() => {
    if (!userTypeDetails?.schema) return [];
    return Object.entries(userTypeDetails.schema)
      .filter(([, fieldDef]) => (fieldDef.type === 'string' || fieldDef.type === 'number') && fieldDef.credential)
      .map(([fieldName, fieldDef]) => {
        let label = fieldName;
        if (fieldDef.displayName) {
          const resolved = resolveDisplayName(fieldDef.displayName);
          if (resolved) label = resolved;
        }
        return {fieldName, label};
      });
  }, [userTypeDetails, resolveDisplayName]);

  // A reset link resets only a text credential; the flow refuses a number credential.
  const resetLinkFieldNames: string[] = useMemo(
    () =>
      Object.entries(userTypeDetails?.schema ?? {})
        .filter(([, fieldDef]) => fieldDef.type === 'string' && fieldDef.credential)
        .map(([fieldName]) => fieldName),
    [userTypeDetails],
  );

  const displayName = user?.display ?? user?.id ?? '';

  useEffect(
    () => () => {
      if (copyTimeoutRef.current) {
        clearTimeout(copyTimeoutRef.current);
      }
    },
    [],
  );

  const handleCopyToClipboard = useCallback(async (text: string, fieldName: string): Promise<void> => {
    await navigator.clipboard.writeText(text);
    setCopiedField(fieldName);
    if (copyTimeoutRef.current) {
      clearTimeout(copyTimeoutRef.current);
    }
    copyTimeoutRef.current = setTimeout(() => {
      setCopiedField(null);
    }, 2000);
  }, []);

  const handleTabChange = (_event: SyntheticEvent, newValue: number) => {
    setActiveTab(newValue);
  };

  const sharingAccess = useSharingAccess('user', user);
  // Held here rather than in its tab, because inactive tabs unmount and the draft must survive them.
  const organizationAccess = useOrganizationAccess({
    resourcePath: `users/${userId}`,
    enabled: Boolean(userId) && sharingAccess.canView,
    // The tab's sentences say what access means for a user (affiliation): `users:organizationAccess.*`.
    wordingNamespace: 'users',
    // Unsharing a user revokes the user's tokens in the units that lose it.
    revokesOnUnshare: true,
  });

  // useMutation returns a fresh object every render, so depending on the mutation itself gave
  // this callback a new identity every render, which looped consumers that stage from an effect.
  const {isError: isUpdateUserError, reset: resetUpdateUser} = updateUserMutation;

  const handleFieldChange = useCallback(
    (field: keyof User, value: unknown) => {
      // A save error is stale once the form changes.
      if (isUpdateUserError) {
        resetUpdateUser();
      }
      setEditedUser((prev) => ({...prev, [field]: value}));
    },
    [isUpdateUserError, resetUpdateUser],
  );

  // The attributes form stages its values even when read-only, so a refetched user can differ from them.
  const hasUserChanges = useMemo(
    () =>
      !readOnly &&
      Object.entries(editedUser).some(([key, value]) => !isEqualIgnoringEmpty(value, user?.[key as keyof User])),
    [editedUser, readOnly, user],
  );
  const hasChanges = hasUserChanges || organizationAccess.hasChanges;

  // One flag over the whole save (user update, refetch, then access save), so the bar's Save and Reset
  // stay disabled between the steps. The ref also drops a second click before the re-render lands.
  const [isSubmitting, setIsSubmitting] = useState(false);
  const submittingRef = useRef(false);

  const handleSave = useCallback(async () => {
    if (submittingRef.current || !userId || !user?.ouId || !user.type) return;

    // Drop stale optional attribute values so an untouched mismatch doesn't block the update.
    const attributes = dropNonConformingOptionalAttributes(
      editedUser.attributes ?? user.attributes ?? {},
      userTypeDetails?.schema,
    );

    // The user is saved first, so a refused access change leaves the user's own changes saved and
    // only the access draft waiting to be retried.
    submittingRef.current = true;
    setIsSubmitting(true);
    try {
      if (hasUserChanges) {
        await updateUserMutation.mutateAsync({
          userId,
          data: {
            ouId: user.ouId,
            type: user.type,
            attributes,
          },
        });
        setEditedUser({});
        await refetch();
        setAttributesResetKey((key) => key + 1);
      }
      if (organizationAccess.hasChanges) {
        await organizationAccess.save();
      }
    } catch (err) {
      logger.error('Failed to update user', {error: err});
    } finally {
      submittingRef.current = false;
      setIsSubmitting(false);
    }
  }, [
    user,
    userId,
    editedUser,
    hasUserChanges,
    userTypeDetails,
    updateUserMutation,
    organizationAccess,
    refetch,
    logger,
  ]);

  const handleBack = async () => {
    await navigate(routes.list());
  };

  const handleDeleteSuccess = () => {
    (async () => {
      await navigate(routes.list());
    })().catch((error: unknown) => {
      logger.error('Failed to navigate after deleting user', {error});
    });
  };

  // Loading state
  if (isUserLoading || isOtherProject || isUserTypeListLoading || isSchemaLoading) {
    return (
      <>
        <DocumentTitle title={t('navigation:pages.users', 'Users')} />
        <PageLoadingAnimation />
      </>
    );
  }

  // Error state
  if (userError ?? userTypeListError ?? schemaError) {
    return (
      <PageContent>
        <DocumentTitle title={t('navigation:pages.users', 'Users')} />
        <QueryErrorNotice
          error={(userError ?? userTypeListError ?? schemaError)!}
          t={(key, options) => t(key.includes(':') ? key : `users:${key}`, options)}
          resolveErrorMessage={getUserErrorMessage}
          variant="block"
          title={t('users:manageUser.loadError', 'Failed to load user information')}
          onRetry={() => {
            // The error state covers all three queries, so retry only the one(s) that failed.
            if (userError) void refetch();
            if (userTypeListError) void refetchUserTypeList();
            if (schemaError) void refetchUserType();
          }}
          action={
            <Button
              onClick={() => {
                handleBack().catch(() => null);
              }}
              startIcon={<ArrowLeft size={16} />}
            >
              {t('users:manageUser.back', 'Back to users')}
            </Button>
          }
        />
      </PageContent>
    );
  }

  // No user found
  if (!user) {
    return (
      <PageContent>
        <DocumentTitle title={t('navigation:pages.users', 'Users')} />
        <Alert severity="warning" sx={{mb: 2}}>
          {t('users:manageUser.notFound', 'User not found')}
        </Alert>
        <Button
          onClick={() => {
            handleBack().catch(() => null);
          }}
          startIcon={<ArrowLeft size={16} />}
        >
          {t('users:manageUser.back')}
        </Button>
      </PageContent>
    );
  }

  const picture = user.attributes?.['picture'] as string | undefined;

  const tabs: TabConfig[] = [
    {
      key: 'general',
      label: t('users:manageUser.tabs.general', 'General'),
      render: () => (
        <Stack spacing={3}>
          <QuickCopySection user={user} copiedField={copiedField} onCopyToClipboard={handleCopyToClipboard} />

          <AttributesSummarySection user={user} />

          {/* Organization Unit */}
          <SettingsCard
            title={t('users:manageUser.sections.organizationUnit.title', 'Organization unit')}
            description={t(
              'users:manageUser.sections.organizationUnit.description',
              'The organization unit this user belongs to.',
            )}
          >
            <Stack spacing={2}>
              <TextField
                labelPlacement="top"
                label={t('users:manageUser.sections.organizationUnit.handleLabel', 'Handle')}
                id="ou-handle-input"
                value={user.ouHandle ?? '-'}
                fullWidth
                size="small"
                slotProps={{
                  input: {
                    readOnly: true,
                    endAdornment: user.ouHandle ? (
                      <InputAdornment position="end">
                        <Tooltip
                          title={
                            copiedField === 'ouHandle'
                              ? t('common:actions.copied')
                              : t(
                                  'users:manageUser.sections.organizationUnit.copyHandle',
                                  'Copy organization unit handle',
                                )
                          }
                        >
                          <IconButton
                            aria-label={t(
                              'users:manageUser.sections.organizationUnit.copyHandle',
                              'Copy organization unit handle',
                            )}
                            onClick={() => {
                              handleCopyToClipboard(user.ouHandle!, 'ouHandle').catch(() => null);
                            }}
                            edge="end"
                          >
                            {copiedField === 'ouHandle' ? <Check size={16} /> : <Copy size={16} />}
                          </IconButton>
                        </Tooltip>
                      </InputAdornment>
                    ) : undefined,
                  },
                }}
                sx={{'& input': {fontFamily: 'monospace', fontSize: '0.875rem'}}}
              />
              <TextField
                labelPlacement="top"
                label={t('users:manageUser.sections.organizationUnit.idLabel', 'ID')}
                id="ou-id-input"
                value={user.ouId}
                fullWidth
                size="small"
                slotProps={{
                  input: {
                    readOnly: true,
                    endAdornment: (
                      <InputAdornment position="end">
                        <Tooltip
                          title={
                            copiedField === 'ouId'
                              ? t('common:actions.copied')
                              : t('users:manageUser.sections.organizationUnit.copyId', 'Copy organization unit ID')
                          }
                        >
                          <IconButton
                            aria-label={t(
                              'users:manageUser.sections.organizationUnit.copyId',
                              'Copy organization unit ID',
                            )}
                            onClick={() => {
                              handleCopyToClipboard(user.ouId, 'ouId').catch(() => null);
                            }}
                            edge="end"
                          >
                            {copiedField === 'ouId' ? <Check size={16} /> : <Copy size={16} />}
                          </IconButton>
                        </Tooltip>
                      </InputAdornment>
                    ),
                  },
                }}
                sx={{'& input': {fontFamily: 'monospace', fontSize: '0.875rem'}}}
              />
            </Stack>
          </SettingsCard>
        </Stack>
      ),
    },
    {
      key: 'attributes',
      label: t('users:manageUser.tabs.attributes', 'Attributes'),
      render: () => (
        <EditUserAttributes
          key={attributesResetKey}
          user={user}
          readOnly={readOnly}
          editedUser={editedUser}
          onFieldChange={handleFieldChange}
        />
      ),
    },
  ];

  if (!readOnly && credentialFields.length > 0) {
    tabs.push({
      key: 'credentials',
      label: t('users:manageUser.tabs.credentials', 'Credentials'),
      render: () => (
        <CredentialsTabPanel
          userId={userId!}
          credentialFields={credentialFields}
          resetLinkFieldNames={resetLinkFieldNames}
          accessStatus={user.status?.value}
        />
      ),
    });
  }

  if (renderSessions) {
    tabs.push({
      key: 'sessions',
      label: t('users:manageUser.tabs.sessions', 'Sessions'),
      render: () => renderSessions(userId!),
    });
  }

  tabs.push({
    key: 'roles',
    label: t('users:manageUser.tabs.roles', 'Roles'),
    render: () => <UserRolesSection userId={user.id} />,
  });

  tabs.push({
    key: 'agents',
    label: t('users:manageUser.tabs.agents', 'Agents'),
    render: () => <OwnedAgentsSection userId={user.id} />,
  });

  if (sharingAccess.canView) {
    tabs.push({
      key: 'affiliations',
      label: t('users:manageUser.tabs.affiliations', 'Affiliations'),
      render: () => (
        <EditOrganizationAccessSettings user={user} readOnly={sharingAccess.readOnly} access={organizationAccess} />
      ),
    });
  }

  if (canDelete) {
    tabs.push({
      key: 'advanced',
      label: t('users:manageUser.tabs.advanced', 'Advanced'),
      render: () => (
        <Stack spacing={3}>
          <SettingsCard
            title={t('users:manageUser.sections.dangerZone.title', 'Danger zone')}
            description={t('users:manageUser.sections.dangerZone.description', 'Irreversible and destructive actions.')}
          >
            <Typography variant="h6" gutterBottom color="error">
              {t('users:manageUser.sections.dangerZone.deleteUser', 'Delete user')}
            </Typography>
            <Typography variant="body2" sx={{color: 'text.secondary', mb: 3}}>
              {t(
                'users:manageUser.sections.dangerZone.deleteUserDescription',
                'Once deleted, this user cannot be recovered. All associated data will be permanently removed.',
              )}
            </Typography>
            <Button variant="contained" color="error" onClick={() => setDeleteDialogOpen(true)}>
              {t('common:actions.delete', 'Delete')}
            </Button>
          </SettingsCard>
        </Stack>
      ),
    });
  }

  const tForUserErrors = (key: string, options?: Record<string, unknown>): string =>
    t(key.includes(':') ? key : `users:${key}`, options);

  const safeActiveTab = activeTab >= tabs.length ? 0 : activeTab;

  return (
    <PageContent>
      <DocumentTitle title={displayName} />
      {user.isReadOnly && (
        <Alert severity="info" sx={{mb: 2}}>
          {t('common:messages.readOnlyResource', 'This resource is read-only and cannot be modified.')}
        </Alert>
      )}
      <AccessStatusBanner status={user.status} sx={{mb: 2}} />
      {/* Header */}
      <PageTitle>
        <PageTitle.BackButton component={<Link to={routes.list()} />}>
          {t('users:manageUser.back', 'Back to users')}
        </PageTitle.BackButton>
        <PageTitle.Avatar>
          <ResourceAvatar
            value={picture}
            fallback={`${UserConstants.DEFAULT_AVATAR_PREFIX}${getInitials(displayName)}`}
            size={55}
          />
        </PageTitle.Avatar>
        <PageTitle.Header>
          <Typography variant="h3">{displayName}</Typography>
        </PageTitle.Header>
        <PageTitle.SubHeader>
          <Stack direction="row" spacing={1} sx={{alignItems: 'center'}}>
            <Chip label={matchedSchema?.displayName ?? user.type} size="small" sx={{px: 0.5}} />
          </Stack>
        </PageTitle.SubHeader>
        {/* Declarative records too: the flows change only runtime state. The default flows need update. */}
        {!isSignedInUser && canChangeState && (
          <PageTitle.Actions>
            <AccountStatusAction
              category="user"
              subject={user.id}
              status={user.status}
              listQueryKey={[UserQueryKeys.USERS]}
              onChanged={handleStatusChanged}
            />
          </PageTitle.Actions>
        )}
      </PageTitle>

      {/* Tabs */}
      <Tabs value={safeActiveTab} onChange={handleTabChange} aria-label="user settings tabs">
        {tabs.map((tab, idx) => (
          <Tab
            key={tab.key}
            label={tab.label}
            id={`user-tab-${idx}`}
            aria-controls={`user-tabpanel-${idx}`}
            sx={{textTransform: 'none'}}
          />
        ))}
      </Tabs>

      {tabs.map((tab, idx) => (
        <TabPanel key={tab.key} value={safeActiveTab} index={idx}>
          {tab.render()}
        </TabPanel>
      ))}

      {/* Delete Dialog */}
      <UserDeleteDialog
        open={deleteDialogOpen}
        userId={userId ?? null}
        onClose={() => setDeleteDialogOpen(false)}
        onSuccess={handleDeleteSuccess}
      />

      {/* Kept up until the whole save finishes: an attributes save clears the staged edit before the
          refetch, so `hasChanges` alone would drop the bar while the form still shows the old values. */}
      {(hasChanges || isSubmitting) && (
        <UnsavedChangesBar
          message={t('users:manageUser.unsavedChanges', 'You have unsaved changes')}
          resetLabel={t('users:manageUser.reset', 'Reset')}
          saveLabel={t('users:manageUser.save', 'Save')}
          savingLabel={t('users:manageUser.saving', 'Saving…')}
          isSaving={isSubmitting || updateUserMutation.isPending || organizationAccess.isSaving}
          resetDisabled={isSubmitting || updateUserMutation.isPending || organizationAccess.isSaving}
          error={
            (updateUserMutation.error
              ? getUserErrorMessage(
                  updateUserMutation.error,
                  tForUserErrors,
                  'update.error',
                  'Failed to update user. Please try again.',
                )
              : undefined) ??
            (organizationAccess.saveError
              ? getUserErrorMessage(
                  organizationAccess.saveError,
                  tForUserErrors,
                  'organizationAccess.save.error',
                  'Failed to update affiliations. Please try again.',
                )
              : undefined)
          }
          onReset={() => {
            updateUserMutation.reset();
            setEditedUser({});
            setAttributesResetKey((key) => key + 1);
            organizationAccess.reset();
          }}
          onSave={() => {
            void handleSave();
          }}
        />
      )}
    </PageContent>
  );
}
