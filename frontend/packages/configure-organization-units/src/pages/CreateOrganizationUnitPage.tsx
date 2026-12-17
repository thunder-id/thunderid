// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {zodResolver} from '@hookform/resolvers/zod';
import {
  DocumentTitle,
  FullScreenCreationWizardLayout,
  NameSuggestion,
  OrganizationUnitSummaryChip,
} from '@thunderid/components';
import {useProjectScope} from '@thunderid/configure-projects';
import {useLogger} from '@thunderid/logger/react';
import {generateHandle, getErrorMessage} from '@thunderid/utils';
import {Box, Stack, Typography, Button, TextField, Alert} from '@wso2/oxygen-ui';
import {useState, useMemo, useRef, type JSX} from 'react';
import {useForm, Controller} from 'react-hook-form';
import {useTranslation} from 'react-i18next';
import {Navigate, useNavigate, useLocation} from 'react-router';
import {z} from 'zod';
import useCreateOrganizationUnit from '../api/useCreateOrganizationUnit';
import OrganizationUnitConstraints from '../constants/organization-unit-constraints';
import OrganizationUnitTreeConstants from '../constants/organization-unit-tree-constants';
import useOrganizationUnit from '../contexts/useOrganizationUnit';
import useOrganizationUnitRoutes from '../hooks/useOrganizationUnitRoutes';
import type {CreateOrganizationUnitRequest} from '../models/requests';

/**
 * Creates a Zod schema for the create organization unit form with i18n support.
 * Validates name and handle fields.
 */
const createFormSchema = (t: (key: string, options?: Record<string, unknown>) => string) =>
  z.object({
    name: z
      .string()
      .trim()
      .min(
        OrganizationUnitConstraints.NAME_MIN_LENGTH,
        t('organizationUnits:edit.general.name.validations.required', {defaultValue: 'Name is required'}),
      )
      .max(
        OrganizationUnitConstraints.NAME_MAX_LENGTH,
        t('organizationUnits:edit.general.name.validations.maxLength', {
          max: OrganizationUnitConstraints.NAME_MAX_LENGTH,
          defaultValue: `Name cannot exceed ${OrganizationUnitConstraints.NAME_MAX_LENGTH} characters`,
        }),
      ),
    handle: z
      .string()
      .trim()
      .min(
        OrganizationUnitConstraints.HANDLE_MIN_LENGTH,
        t('organizationUnits:edit.general.handle.validations.required', {defaultValue: 'Handle is required'}),
      )
      .max(
        OrganizationUnitConstraints.HANDLE_MAX_LENGTH,
        t('organizationUnits:edit.general.handle.validations.maxLength', {
          max: OrganizationUnitConstraints.HANDLE_MAX_LENGTH,
          defaultValue: `Handle cannot exceed ${OrganizationUnitConstraints.HANDLE_MAX_LENGTH} characters`,
        }),
      )
      .regex(/^[a-z0-9-]+$/, t('organizationUnits:edit.general.handle.validations.format')),
    parentId: z.string().nullable(),
  });

/**
 * Type definition for form data inferred from the Zod schema.
 */
type FormData = z.infer<ReturnType<typeof createFormSchema>>;

/**
 * Props for the {@link CreateOrganizationUnitPage} component.
 */
export interface CreateOrganizationUnitPageProps {
  /**
   * Create organization units only inside a project, on a deployment that places every organization unit but
   * the system one in a project. Outside a project, the page returns to the list.
   */
  createInProjectsOnly?: boolean;
}

export default function CreateOrganizationUnitPage({
  createInProjectsOnly = false,
}: CreateOrganizationUnitPageProps): JSX.Element {
  const navigate = useNavigate();
  const location = useLocation();
  const routes = useOrganizationUnitRoutes();
  const {t} = useTranslation();
  const logger = useLogger('CreateOrganizationUnitPage');
  const createOrganizationUnit = useCreateOrganizationUnit();
  const {resetTreeState} = useOrganizationUnit();
  // Inside a project, the organization unit is created in it.
  const {projectId} = useProjectScope();

  const navigationState = location.state as {parentId?: string; parentName?: string; parentHandle?: string} | null;
  const preselectedParentId = navigationState?.parentId ?? null;
  const parentDisplayName = navigationState?.parentName ?? null;
  const parentDisplayHandle = navigationState?.parentHandle ?? null;

  const [error, setError] = useState<string | null>(null);
  const isHandleManuallyEditedRef = useRef<boolean>(false);

  const formSchema = useMemo(() => createFormSchema(t), [t]);

  const {
    control,
    handleSubmit,
    setValue,
    formState: {errors, isValid},
  } = useForm<FormData>({
    resolver: zodResolver(formSchema),
    mode: 'onChange',
    defaultValues: {
      name: '',
      handle: '',
      parentId: preselectedParentId,
    },
  });

  const listUrl = routes.list();

  const handleClose = (): void => {
    (async (): Promise<void> => {
      await navigate(listUrl);
    })().catch((_error: unknown) => {
      logger.error('Failed to navigate back to organization units list', {error: _error});
    });
  };

  const handleNameChange = (newName: string): void => {
    setError(null); // a create error is stale once the form changes
    setValue('name', newName, {shouldValidate: true});
    // Auto-generate handle if user hasn't manually edited it
    if (!isHandleManuallyEditedRef.current) {
      setValue('handle', generateHandle(newName), {shouldValidate: true});
    }
  };

  const handleHandleChange = (newHandle: string): void => {
    setError(null); // a create error is stale once the form changes
    setValue('handle', newHandle, {shouldValidate: true});
    isHandleManuallyEditedRef.current = true;
  };

  const handleNameSuggestionSelect = (suggestion: string): void => {
    setError(null); // a create error is stale once the form changes
    setValue('name', suggestion, {shouldValidate: true});
    // Auto-generate handle from suggestion if user hasn't manually edited it
    if (!isHandleManuallyEditedRef.current) {
      setValue('handle', generateHandle(suggestion), {shouldValidate: true});
    }
  };

  const onSubmit = (data: FormData): void => {
    setError(null);

    const requestData: CreateOrganizationUnitRequest = {
      handle: data.handle,
      name: data.name,
      parent: data.parentId,
      ...(projectId ? {projectId} : {}),
    };

    createOrganizationUnit.mutate(requestData, {
      onSuccess: () => {
        resetTreeState();
        (async (): Promise<void> => {
          await navigate(listUrl);
        })().catch((_error: unknown) => {
          logger.error('Failed to navigate after creating organization unit', {error: _error});
        });
      },
      onError: (err: Error) => {
        setError(
          getErrorMessage(
            err,
            (key, options) => t(key.includes(':') ? key : `organizationUnits:${key}`, options),
            'create.error',
            'Failed to create organization unit. Please try again.',
          ),
        );
      },
    });
  };

  const pageTitle = t('organizationUnits:create.title', 'Create organization unit');

  if (createInProjectsOnly && !projectId) {
    return <Navigate to={listUrl} replace />;
  }

  return (
    <FullScreenCreationWizardLayout
      onClose={handleClose}
      progress={100}
      breadcrumbItems={[{key: 'create', label: pageTitle}]}
      footer={
        <Box sx={{display: 'flex', justifyContent: 'flex-end'}}>
          <Button
            type="submit"
            form="create-organization-unit-form"
            variant="contained"
            disabled={createOrganizationUnit.isPending || !isValid}
            sx={{minWidth: 100}}
          >
            {createOrganizationUnit.isPending
              ? t('common:status.saving', 'Saving...')
              : t('common:actions.create', 'Create')}
          </Button>
        </Box>
      }
    >
      <DocumentTitle title={pageTitle} />
      {error && (
        <Alert severity="error" sx={{mb: 3}} onClose={() => setError(null)}>
          {error}
        </Alert>
      )}

      <form
        id="create-organization-unit-form"
        onSubmit={(e) => {
          e.preventDefault();
          handleSubmit(onSubmit)(e).catch((err: unknown) => {
            logger.error('Form submission error', {error: err});
          });
        }}
      >
        <Stack direction="column" spacing={4}>
          <Typography variant="h1" gutterBottom>
            {t('organizationUnits:create.heading', "Let's set up your organization unit")}
          </Typography>

          <OrganizationUnitSummaryChip
            icon={OrganizationUnitTreeConstants.DEFAULT_AVATAR}
            label={t('organizationUnits:edit.general.parent.label', 'Parent organization unit')}
            value={
              parentDisplayName
                ? `${parentDisplayName}${parentDisplayHandle ? ` (${parentDisplayHandle})` : ''}`
                : t('organizationUnits:edit.general.ou.noParent.label', 'Root organization unit')
            }
          />

          {/* Name field first */}
          <Stack>
            <Controller
              name="name"
              control={control}
              render={({field}) => (
                <TextField
                  labelPlacement="top"
                  label={t('organizationUnits:edit.general.name.label', 'Name')}
                  required
                  {...field}
                  fullWidth
                  id="ou-name-input"
                  onChange={(e) => handleNameChange(e.target.value)}
                  placeholder={t('organizationUnits:edit.general.name.placeholder', 'e.g., engineering department')}
                  error={!!errors.name}
                  helperText={errors.name?.message}
                />
              )}
            />

            <NameSuggestion onSelect={handleNameSuggestionSelect} />
          </Stack>

          {/* Handle field */}
          <Controller
            name="handle"
            control={control}
            render={({field}) => (
              <TextField
                labelPlacement="top"
                label={t('organizationUnits:edit.general.handle.label', 'Handle')}
                required
                {...field}
                fullWidth
                id="ou-handle-input"
                onChange={(e) => handleHandleChange(e.target.value)}
                placeholder={t('organizationUnits:edit.general.handle.placeholder', 'e.g., engineering, sales, hr')}
                error={!!errors.handle}
                helperText={
                  errors.handle?.message ??
                  t('organizationUnits:edit.general.handle.hint', 'A unique identifier for this organization unit')
                }
              />
            )}
          />
        </Stack>
      </form>
    </FullScreenCreationWizardLayout>
  );
}
