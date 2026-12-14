// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useMutation} from '@tanstack/react-query';
import {DocumentTitle, FullScreenCreationWizardLayout, QueryErrorNotice} from '@thunderid/components';
import {OrganizationUnitTreePicker} from '@thunderid/configure-organization-units';
import {useProjectScope} from '@thunderid/configure-projects';
import {useConfig} from '@thunderid/contexts';
import {useResolveDisplayName} from '@thunderid/hooks';
import {orderAttributes} from '@thunderid/utils';
import {
  Alert,
  Autocomplete,
  Box,
  Button,
  CircularProgress,
  FormControl,
  FormLabel,
  MenuItem,
  Select,
  Stack,
  TextField,
  Typography,
} from '@wso2/oxygen-ui';
import {useState, type JSX} from 'react';
import {useForm} from 'react-hook-form';
import {useTranslation} from 'react-i18next';
import {useNavigate} from 'react-router';
import useAddUserToRoles from '../api/useAddUserToRoles';
import useCreateUser from '../api/useCreateUser';
import useGetAssignableRoles from '../api/useGetAssignableRoles';
import useGetUserType from '../api/useGetUserType';
import useGetUserTypes from '../api/useGetUserTypes';
import useUserRoutes from '../hooks/useUserRoutes';
import type {CreateUserRequest, PropertyDefinition, SchemaInterface, UserRole} from '../models/users';
import getUserErrorMessage from '../utils/getUserErrorMessage';
import renderSchemaField from '../utils/renderSchemaField';

type AttributeFormData = Record<string, unknown>;

/**
 * Creates a user from a single form, without running an onboarding flow.
 *
 * Used when user creation runs natively, for example on a deployment that holds configuration only
 * and so has no /flow/execute for an embedded onboarding flow to call. It asks for what the chosen
 * user type's schema requires and posts it to the users API directly.
 */
export default function UserAddFormPage(): JSX.Element {
  const {t} = useTranslation();
  const navigate = useNavigate();
  const routes = useUserRoutes();
  const {resolveDisplayName} = useResolveDisplayName({handlers: {t}});
  const createUser = useCreateUser();
  const addToRoles = useAddUserToRoles();
  const {projectId} = useProjectScope();
  // A user added outside any project is an administrator, given the roles the console's config names.
  const {config} = useConfig();
  const administratorRoleIds: string[] = config.administrators?.role_ids ?? [];
  // The user is created and then given its roles, as one mutation, so the roles are still given if the page
  // is closed while the user is being created. Should assigning fail, the page stays and says so, since the
  // user exists without those roles.
  const addUser = useMutation<void, Error, {request: CreateUserRequest; roleIds: string[]}>({
    mutationFn: async ({request, roleIds}): Promise<void> => {
      const created = await createUser.mutateAsync(request);
      if (roleIds.length > 0) {
        await addToRoles.mutateAsync({userId: created.id, roleIds});
      }
    },
  });
  const isInProject = Boolean(projectId);
  // Inside a project the user can be given the project's roles, picked on the roles step. The step is
  // offered only when the project has roles.
  const {
    data: projectRoleList,
    error: projectRolesError,
    refetch: refetchProjectRoles,
  } = useGetAssignableRoles(projectId, isInProject);
  const projectRolesReadError = projectRoleList ? null : projectRolesError;
  const projectRoles: UserRole[] = projectRoleList?.roles ?? [];
  const [roles, setRoles] = useState<UserRole[]>([]);

  const [typeId, setTypeId] = useState<string>('');
  const [chosenOuId, setOuId] = useState<string>('');
  const {data: typeList, isLoading: typesLoading} = useGetUserTypes({limit: 100, offset: 0});
  const types: SchemaInterface[] = typeList?.types ?? [];
  // With a single user type there is nothing to choose, so it is used without offering the choice.
  const soleType: SchemaInterface | undefined = types.length === 1 ? types[0] : undefined;
  const selectedType: SchemaInterface | undefined = soleType ?? types.find((type) => type.id === typeId);
  // The type's own organization unit starts selected, as it does when a type is chosen.
  const ouId: string = chosenOuId || (soleType ? soleType.ouId : '');
  const {data: userType} = useGetUserType(selectedType?.id);

  // A previously chosen type's fields are cleared when the type changes, so they are not posted.
  const {
    control,
    handleSubmit,
    formState: {errors},
    reset,
  } = useForm<AttributeFormData>({mode: 'onBlur', shouldUnregister: true});

  const schema: Record<string, PropertyDefinition> = userType?.schema ?? {};

  const handleClose = (): void => {
    void navigate(routes.list());
  };

  const onSubmit = handleSubmit((values: AttributeFormData) => {
    if (!selectedType) return;

    // An optional field left empty is omitted rather than posted as an empty string.
    const attributes: AttributeFormData = Object.fromEntries(
      Object.entries(values).filter(([, value]) => value !== '' && value !== undefined && value !== null),
    );

    addUser.mutate(
      {
        request: {
          ...(isInProject ? {projectId} : {}),
          ...(ouId ? {ouId} : {}),
          type: selectedType.handle,
          attributes,
        },
        roleIds: isInProject ? roles.map((role) => role.id) : administratorRoleIds,
      },
      {
        onSuccess: () => {
          void navigate(routes.list());
        },
      },
    );
  });

  return (
    <FullScreenCreationWizardLayout
      onClose={handleClose}
      progress={0}
      breadcrumbItems={[{key: 'add-user', label: t('users:addUser', 'Add user')}]}
      footer={null}
    >
      <DocumentTitle title={t('users:addUser', 'Add user')} />
      <Stack spacing={3}>
        <Box>
          <Typography variant="h1" gutterBottom>
            {t('users:addUser', 'Add user')}
          </Typography>
          <Typography variant="body1" sx={{color: 'text.secondary'}}>
            {t('users:addForm.subtitle')}
          </Typography>
        </Box>

        {typesLoading && (
          <Box sx={{display: 'flex', justifyContent: 'center', py: 8}}>
            <CircularProgress />
          </Box>
        )}

        {!typesLoading && types.length === 0 && <Alert severity="info">{t('users:addForm.noUserTypes')}</Alert>}

        {createUser.isError && (
          <Alert severity="error">
            {getUserErrorMessage(
              createUser.error,
              (key, options) => t(key.includes(':') ? key : `users:${key}`, options),
              'create.error',
              'Failed to create user. Please try again.',
            )}
          </Alert>
        )}

        {addToRoles.isError && (
          <Alert
            severity="error"
            data-testid="administrator-roles-error"
            action={
              <Button
                color="inherit"
                size="small"
                disabled={addToRoles.isPending}
                onClick={() => {
                  const {variables, error} = addToRoles;
                  if (!variables || !error) return;
                  addToRoles.mutate(
                    {userId: variables.userId, roleIds: error.failedRoles.map((role) => role.id)},
                    {
                      onSuccess: () => {
                        void navigate(routes.list());
                      },
                    },
                  );
                }}
              >
                {t('users:addForm.retryRoles', 'Try again')}
              </Button>
            }
          >
            {isInProject
              ? t(
                  'users:addForm.rolesError',
                  "The user was created, but could not be given the roles {{roles}}. Try again, or assign them from the user's Roles tab.",
                  {roles: addToRoles.error.failedRoles.map((role) => role.name).join(', ')},
                )
              : t(
                  'users:addForm.administratorRolesError',
                  'The administrator was created, but could not be given the roles {{roles}}. Try again, or assign them from Roles.',
                  {roles: addToRoles.error.failedRoles.map((role) => role.name).join(', ')},
                )}
          </Alert>
        )}

        <form
          noValidate
          onSubmit={(event) => {
            void onSubmit(event);
          }}
        >
          <Stack spacing={3}>
            {!soleType && (
              <FormControl fullWidth required>
                <FormLabel htmlFor="user-type">{t('users:addForm.userType')}</FormLabel>
                <Select
                  id="user-type"
                  value={typeId}
                  displayEmpty
                  onChange={(event) => {
                    const nextTypeId = String(event.target.value);
                    setTypeId(nextTypeId);
                    // The type's own organization unit is the picker's root, so it starts selected.
                    setOuId(types.find((type) => type.id === nextTypeId)?.ouId ?? '');
                    // Another type's schema can share a field name, so its values are not carried over.
                    reset({});
                  }}
                >
                  <MenuItem value="">
                    <em>{t('users:addForm.selectUserType')}</em>
                  </MenuItem>
                  {types.map((type: SchemaInterface) => (
                    <MenuItem key={type.id} value={type.id}>
                      {resolveDisplayName(type.displayName) || type.handle}
                    </MenuItem>
                  ))}
                </Select>
              </FormControl>
            )}

            {selectedType && (
              <FormControl fullWidth required>
                <FormLabel htmlFor="user-ou">{t('users:addForm.organizationUnit')}</FormLabel>
                {/* A user of a type belongs to the type's organization unit or one beneath it. */}
                <OrganizationUnitTreePicker
                  key={selectedType.id}
                  id="user-ou"
                  value={ouId}
                  onChange={setOuId}
                  rootOuId={selectedType.ouId || undefined}
                  projectId={projectId}
                />
              </FormControl>
            )}

            {/* The type's own schema decides the rest, so a type with extra attributes needs no
                change here. */}
            {orderAttributes(schema, {onCreate: true}).map(([name, definition]: [string, PropertyDefinition]) =>
              renderSchemaField(name, definition, control, errors, resolveDisplayName),
            )}

            {selectedType && isInProject && projectRolesReadError && (
              <QueryErrorNotice
                variant="inline"
                error={projectRolesReadError}
                t={(key, options) => t(key.includes(':') ? key : `users:${key}`, options)}
                fallbackKey="users:addForm.rolesLoadError"
                fallbackDefaultValue="The roles of this project could not be loaded. You can still create the user and assign roles later."
                onRetry={() => {
                  void refetchProjectRoles();
                }}
              />
            )}

            {selectedType && isInProject && projectRoles.length > 0 && (
              <FormControl fullWidth>
                <FormLabel htmlFor="user-roles">{t('users:addForm.roles', 'Roles')}</FormLabel>
                <Autocomplete
                  id="user-roles"
                  multiple
                  fullWidth
                  filterSelectedOptions
                  // The user exists once assigning its roles is tried, so the roles are retried as they were chosen.
                  disabled={addUser.isPending || addToRoles.isError}
                  options={projectRoles}
                  value={roles}
                  getOptionLabel={(role: UserRole) => role.name}
                  isOptionEqualToValue={(option: UserRole, value: UserRole) => option.id === value.id}
                  onChange={(_event, next: UserRole[]) => setRoles(next)}
                  renderInput={(params) => (
                    <TextField
                      {...params}
                      placeholder={roles.length > 0 ? undefined : t('users:addForm.rolesPlaceholder', 'Select roles')}
                      helperText={t(
                        'users:addForm.rolesHint',
                        'Optional. The roles this user is given in the project.',
                      )}
                    />
                  )}
                />
              </FormControl>
            )}

            <Stack direction="row" spacing={1}>
              <Button
                type="submit"
                variant="contained"
                disabled={
                  !selectedType ||
                  !ouId ||
                  !userType ||
                  addUser.isPending ||
                  // The user exists once assigning its roles is tried, so submitting again would create another.
                  addToRoles.isError
                }
              >
                {addUser.isPending
                  ? t('users:addForm.creating', 'Creating...')
                  : t('users:addForm.submit', 'Create user')}
              </Button>
              <Button variant="outlined" onClick={handleClose}>
                {t('common:actions.cancel', 'Cancel')}
              </Button>
            </Stack>
          </Stack>
        </form>
      </Stack>
    </FullScreenCreationWizardLayout>
  );
}
