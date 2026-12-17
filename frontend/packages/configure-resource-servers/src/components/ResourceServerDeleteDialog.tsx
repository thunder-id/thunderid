// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useToast} from '@thunderid/contexts';
import {useLogger} from '@thunderid/logger/react';
import {getErrorMessage} from '@thunderid/utils';
import {Alert, Button, Dialog, DialogActions, DialogContent, DialogTitle, Typography} from '@wso2/oxygen-ui';
import {useCallback, useState, type JSX} from 'react';
import {useTranslation} from 'react-i18next';
import useDeleteResourceServer from '../api/useDeleteResourceServer';
import useGetDefaultResourceServer from '../api/useGetDefaultResourceServer';
import type {ResourceServer} from '../models/resource-server';

export interface ResourceServerDeleteDialogProps {
  open: boolean;
  resourceServer: ResourceServer | null;
  onClose: () => void;
  onSuccess: () => void;
}

export default function ResourceServerDeleteDialog({
  open,
  resourceServer,
  onClose,
  onSuccess,
}: ResourceServerDeleteDialogProps): JSX.Element {
  const {t} = useTranslation();
  const {showToast} = useToast();
  const logger = useLogger('ResourceServerDeleteDialog');
  const deleteResourceServer = useDeleteResourceServer();
  const {data: defaultConfig, isLoading: isDefaultLoading, error: defaultError} = useGetDefaultResourceServer();
  const [error, setError] = useState<string | null>(null);

  // Only trust the default config once it has resolved, so the warning never shows for a server that is not the default.
  const defaultId = defaultConfig?.merged?.resourceServerId;
  const isDefault = !isDefaultLoading && !defaultError && Boolean(defaultId) && resourceServer?.id === defaultId;
  // A default that declarative configuration sets is locked: the server refuses to delete the resource server it names.
  const isDefaultLocked = isDefault && Boolean(defaultConfig?.readOnly?.resourceServerId);
  // The default cannot be read for a caller who may delete resource servers but not view the default setting, so the
  // delete stays possible, and the dialog says it does not know. While the default loads, Delete waits for it.
  const isDefaultUnknown = Boolean(defaultError);

  // Resolves an error through the `resourceServers` catalog. `t` defaults to the `common`
  // namespace, so this forwards explicit `ns:` prefixes unchanged and prefixes bare keys with
  // `resourceServers:`, per getErrorMessage's namespace-resolution contract.
  const tForErrors = useCallback(
    (key: string, options?: Record<string, unknown>): string =>
      t(key.includes(':') ? key : `resourceServers:${key}`, options),
    [t],
  );

  const handleClose = (): void => {
    if (deleteResourceServer.isPending) return;
    setError(null);
    onClose();
  };

  const handleDelete = (): void => {
    if (!resourceServer) return;

    deleteResourceServer.mutate(resourceServer.id, {
      onSuccess: () => {
        setError(null);
        showToast(t('resourceServers:delete.success', 'Resource server deleted successfully.'), 'success');
        onSuccess();
      },
      onError: (err: Error) => {
        logger.error('Failed to delete resource server', {error: err});
        setError(
          getErrorMessage(err, tForErrors, 'delete.error', 'Failed to delete resource server. Please try again.'),
        );
      },
    });
  };

  return (
    <Dialog open={open} onClose={handleClose} maxWidth="xs" fullWidth>
      <DialogTitle>{t('resourceServers:delete.title', 'Delete resource server')}</DialogTitle>
      <DialogContent>
        {!isDefault && !isDefaultUnknown && (
          <Alert severity="warning" sx={{mb: 2}}>
            {t('resourceServers:delete.warning', 'This action cannot be undone.')}
          </Alert>
        )}
        {isDefaultUnknown && (
          <Alert severity="warning" sx={{mb: 2}}>
            {t(
              'resourceServers:delete.defaultUnknownWarning',
              "We couldn't check whether this is the default resource server. If it is, deleting it leaves you with no default until you choose a new one.",
            )}
          </Alert>
        )}
        {isDefault && (
          <Alert severity="warning" sx={{mb: 2}}>
            {isDefaultLocked
              ? t(
                  'resourceServers:delete.defaultLockedWarning',
                  "This is the default resource server, and it is set in a configuration file, so it can't be deleted here. To delete it, first change the default in that file.",
                )
              : t(
                  'resourceServers:delete.defaultWarning',
                  'This is the default resource server. If you delete it, there will be no default until you choose a new one, and requests that ask for permissions without naming a resource will fail in the meantime.',
                )}
          </Alert>
        )}
        <Typography variant="body2">
          {t('resourceServers:delete.confirm', 'Are you sure you want to delete')}{' '}
          <strong>{resourceServer?.name}</strong>?
        </Typography>
        {error && (
          <Alert severity="error" sx={{mt: 2}}>
            {error}
          </Alert>
        )}
      </DialogContent>
      <DialogActions>
        <Button variant="outlined" onClick={handleClose} disabled={deleteResourceServer.isPending}>
          {t('common:cancel', 'Cancel')}
        </Button>
        <Button
          variant="contained"
          color="error"
          onClick={handleDelete}
          disabled={deleteResourceServer.isPending || isDefaultLocked || isDefaultLoading}
        >
          {deleteResourceServer.isPending ? t('common:deleting', 'Deleting…') : t('common:delete', 'Delete')}
        </Button>
      </DialogActions>
    </Dialog>
  );
}
