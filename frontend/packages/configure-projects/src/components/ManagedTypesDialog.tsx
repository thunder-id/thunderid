// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {QueryErrorNotice} from '@thunderid/components';
import {getErrorMessage} from '@thunderid/utils';
import {
  Alert,
  Box,
  Button,
  CircularProgress,
  Dialog,
  DialogActions,
  DialogContent,
  DialogContentText,
  DialogTitle,
} from '@wso2/oxygen-ui';
import {useState, type ReactNode} from 'react';
import {useTranslation} from 'react-i18next';
import ManagedTypesPicker from './ManagedTypesPicker';
import useGetProject from '../api/useGetProject';
import useUpdateProject from '../api/useUpdateProject';
import {MANAGED_TYPE_LABELS, type ManagedType} from '../models/managed-types';
import type {Project} from '../models/project';

export interface ManagedTypesDialogProps {
  /** The project whose resource types change. */
  project: Project;
  onClose: () => void;
}

/** The type a refused update could not remove because the project still holds resources of it, if known. */
function blockedType(error: Error): ManagedType | undefined {
  const data = (error as {response?: {data?: {code?: string; description?: {params?: {type?: string}}}}}).response
    ?.data;
  const type = data?.description?.params?.type;
  return data?.code === 'PRJ-1016' && type && type in MANAGED_TYPE_LABELS ? (type as ManagedType) : undefined;
}

/**
 * Adds resource types to what a project manages, or removes them. It closes once the project is updated. The
 * update replaces what the project manages, so the dialog first reads the project afresh and starts from what it
 * manages now, not from the project list, which may predate another user's change. A caller mounts it for each
 * opening.
 */
export default function ManagedTypesDialog({project, onClose}: ManagedTypesDialogProps): ReactNode {
  const {t} = useTranslation();
  const current = useGetProject(project.id);

  if (current.data) {
    return <ManagedTypesEditor project={current.data} onClose={onClose} />;
  }

  return (
    <Dialog open onClose={onClose} maxWidth="sm" fullWidth>
      <DialogTitle>{t('projects:manageTypes.title', 'Add or remove resources')}</DialogTitle>
      <DialogContent>
        {current.error ? (
          <QueryErrorNotice
            error={current.error}
            t={t}
            variant="inline"
            fallbackKey="projects:manageTypes.loadError"
            fallbackDefaultValue="The project could not be loaded."
            onRetry={() => void current.refetch()}
          />
        ) : (
          <Box sx={{display: 'flex', justifyContent: 'center', py: 3}}>
            <CircularProgress size={24} aria-label={t('projects:manageTypes.loading', 'Loading the project')} />
          </Box>
        )}
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>{t('common:actions.cancel', 'Cancel')}</Button>
      </DialogActions>
    </Dialog>
  );
}

function ManagedTypesEditor({project, onClose}: ManagedTypesDialogProps): ReactNode {
  const {t} = useTranslation();
  const updateProject = useUpdateProject();
  const [selected, setSelected] = useState<ManagedType[]>(() => project.managedTypes ?? []);
  const [error, setError] = useState<string | null>(null);

  const managed = project.managedTypes ?? [];
  const removed = managed.filter((type) => !selected.includes(type));
  const unchanged = removed.length === 0 && selected.every((type) => managed.includes(type));

  const close = (): void => {
    if (updateProject.isPending) return;
    setError(null);
    updateProject.reset();
    onClose();
  };

  const handleSave = (): void => {
    setError(null);
    updateProject.mutate(
      {
        id: project.id,
        data: {
          displayName: project.displayName,
          ...(project.description ? {description: project.description} : {}),
          managedTypes: selected,
        },
      },
      {
        onSuccess: () => onClose(),
        onError: (err: Error) => {
          const blocked = blockedType(err);
          if (blocked) {
            const {key, defaultValue} = MANAGED_TYPE_LABELS[blocked];
            setError(
              t('projects:manageTypes.typeNotEmpty', {
                type: t(key, defaultValue),
                defaultValue: 'The project still has {{type}}. Delete them first, then remove the type.',
              }),
            );
            return;
          }
          setError(
            getErrorMessage(err, t, 'projects:manageTypes.error', 'Failed to update the project. Please try again.'),
          );
        },
      },
    );
  };

  return (
    <Dialog open onClose={close} maxWidth="sm" fullWidth>
      <DialogTitle>{t('projects:manageTypes.title', 'Add or remove resources')}</DialogTitle>
      <DialogContent>
        <DialogContentText sx={{mb: 2}}>
          {t(
            'projects:manageTypes.message',
            'Choose the resources this project manages on its own. The rest stay with the organization.',
          )}
        </DialogContentText>
        <ManagedTypesPicker
          value={selected}
          onChange={(types: ManagedType[]) => {
            setError(null);
            setSelected(types);
          }}
          disabled={updateProject.isPending}
        />
        {removed.length > 0 && (
          <Alert severity="warning" sx={{mt: 2}} data-testid="managed-types-removed">
            {t(
              'projects:manageTypes.removedWarning',
              'You can remove a type only when the project has none of its resources. Delete them first.',
            )}
          </Alert>
        )}
        {error && (
          <Alert severity="error" sx={{mt: 2}}>
            {error}
          </Alert>
        )}
      </DialogContent>
      <DialogActions>
        <Button onClick={close} disabled={updateProject.isPending}>
          {t('common:actions.cancel', 'Cancel')}
        </Button>
        <Button onClick={handleSave} variant="contained" disabled={updateProject.isPending || unchanged}>
          {updateProject.isPending ? t('common:status.saving', 'Saving...') : t('common:actions.save', 'Save')}
        </Button>
      </DialogActions>
    </Dialog>
  );
}
