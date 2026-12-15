// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {
  DocumentTitle,
  PageLoadingAnimation,
  QueryErrorNotice,
  SettingsCard,
  UnsavedChangesBar,
} from '@thunderid/components';
import {useCapabilitiesContext} from '@thunderid/contexts';
import {useLogger} from '@thunderid/logger/react';
import {getErrorMessage} from '@thunderid/utils';
import {Button, Chip, PageContent, PageTitle, Stack, TextField, Typography} from '@wso2/oxygen-ui';
import {ArrowLeft, KeyRound} from '@wso2/oxygen-ui-icons-react';
import {useMemo, useState, type JSX} from 'react';
import {useTranslation} from 'react-i18next';
import {Link, useNavigate, useParams} from 'react-router';
import useGetGateway from '../api/useGetGateway';
import useUpdateGateway from '../api/useUpdateGateway';
import GatewayDeleteDialog from '../components/GatewayDeleteDialog';
import RotateKeyDialog from '../components/RotateKeyDialog';
import useGatewayErrorTranslator from '../hooks/useGatewayErrorTranslator';
import useGatewayRoutes from '../hooks/useGatewayRoutes';
import type {Gateway, UpdateGatewayRequest} from '../models/gateway';

type EditableField = 'name' | 'baseUrl' | 'caCertificate';

/**
 * A gateway's page. Its body is keyed by the gateway in the URL, so moving to another gateway starts
 * it afresh: edits, an open dialog and a key typed into one belong to the gateway they were made for.
 */
export default function GatewayDetailPage(): JSX.Element {
  const {gatewayId = ''} = useParams<{gatewayId: string}>();
  return <GatewayDetail key={gatewayId} gatewayId={gatewayId} />;
}

function GatewayDetail({gatewayId}: {gatewayId: string}): JSX.Element {
  const {t} = useTranslation();
  const tForErrors = useGatewayErrorTranslator();
  const navigate = useNavigate();
  const routes = useGatewayRoutes();
  const logger = useLogger('GatewayDetailPage');
  const {can} = useCapabilitiesContext();
  const canUpdate = can('gateway', 'update');
  const {data: gateway, isLoading, error, refetch} = useGetGateway(gatewayId);
  const updateGateway = useUpdateGateway();
  const [edited, setEdited] = useState<Partial<Record<EditableField, string>>>({});
  const [rotateOpen, setRotateOpen] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);

  const valueOf = (field: EditableField, source: Gateway): string => edited[field] ?? source[field] ?? '';

  const changes = useMemo((): UpdateGatewayRequest => {
    if (!gateway) return {};
    const result: UpdateGatewayRequest = {};
    (Object.keys(edited) as EditableField[]).forEach((field) => {
      const next = (edited[field] ?? '').trim();
      if (next !== (gateway[field] ?? '').trim()) {
        result[field] = next;
      }
    });
    return result;
  }, [edited, gateway]);

  const hasChanges = Object.keys(changes).length > 0;
  const isInvalid =
    (edited.name !== undefined && !edited.name.trim()) || (edited.baseUrl !== undefined && !edited.baseUrl.trim());

  const handleChange = (field: EditableField, value: string): void => {
    if (updateGateway.isError) updateGateway.reset();
    setEdited((prev) => ({...prev, [field]: value}));
  };

  const handleReset = (): void => {
    if (updateGateway.isError) updateGateway.reset();
    setEdited({});
  };

  const handleSave = (): void => {
    if (!gateway || !hasChanges || isInvalid) return;

    updateGateway.mutate(
      {id: gateway.id, data: changes},
      {
        onSuccess: () => setEdited({}),
        onError: (err: Error) => {
          logger.error('Failed to update runtime', {error: err});
        },
      },
    );
  };

  const goToList = (): void => {
    (async (): Promise<void> => {
      await navigate(routes.list());
    })().catch((err: unknown) => {
      logger.error('Failed to navigate back to runtimes', {error: err});
    });
  };

  const resourceTypeTitle = t('gateways:list.title', 'Runtimes');

  if (isLoading) {
    return (
      <>
        <DocumentTitle title={resourceTypeTitle} />
        <PageLoadingAnimation />
      </>
    );
  }

  // A refetch that fails keeps the gateway already read, so the page stays and says so above it,
  // rather than taking away an open dialog or unsaved edits.
  if (!gateway) {
    return (
      <PageContent>
        <DocumentTitle title={resourceTypeTitle} />
        <QueryErrorNotice
          error={error ?? new Error('Runtime not found')}
          t={tForErrors}
          variant="block"
          title={t('gateways:detail.error', 'Failed to load the runtime')}
          onRetry={() => void refetch()}
          action={
            <Button onClick={goToList} startIcon={<ArrowLeft size={16} />}>
              {t('gateways:detail.back', 'Back to runtimes')}
            </Button>
          }
        />
      </PageContent>
    );
  }

  return (
    <PageContent>
      <DocumentTitle title={gateway.name} />
      <PageTitle>
        <PageTitle.BackButton component={<Link to={routes.list()} />}>
          {t('gateways:detail.back', 'Back to runtimes')}
        </PageTitle.BackButton>
        <PageTitle.Header>
          <Stack direction="row" spacing={1.5} component="span" sx={{alignItems: 'center'}}>
            <span>{gateway.name}</span>
            {gateway.isDefault && (
              <Chip size="small" color="primary" variant="outlined" label={t('gateways:default', 'Default')} />
            )}
          </Stack>
        </PageTitle.Header>
        <PageTitle.SubHeader>
          <Typography component="span" variant="body2" sx={{color: 'text.secondary', fontFamily: 'monospace'}}>
            {gateway.baseUrl}
          </Typography>
        </PageTitle.SubHeader>
      </PageTitle>

      <Stack spacing={3}>
        {error && <QueryErrorNotice error={error} t={tForErrors} variant="inline" onRetry={() => void refetch()} />}
        <SettingsCard
          title={t('gateways:detail.connection.title', 'Connection')}
          description={t('gateways:detail.connection.description', 'Where this runtime answers and how it is trusted.')}
        >
          <Stack spacing={3}>
            <TextField
              labelPlacement="top"
              label={t('gateways:form.name.label', 'Name')}
              required
              id="gateway-edit-name-input"
              fullWidth
              value={valueOf('name', gateway)}
              onChange={(e) => handleChange('name', e.target.value)}
              disabled={!canUpdate || updateGateway.isPending}
            />
            <TextField
              labelPlacement="top"
              label={t('gateways:form.baseUrl.label', 'Base URL')}
              required
              id="gateway-edit-base-url-input"
              fullWidth
              value={valueOf('baseUrl', gateway)}
              onChange={(e) => handleChange('baseUrl', e.target.value)}
              disabled={!canUpdate || updateGateway.isPending}
            />
            <TextField
              labelPlacement="top"
              label={t('gateways:form.caCertificate.label', 'CA certificate (optional)')}
              id="gateway-edit-ca-certificate-input"
              fullWidth
              multiline
              minRows={4}
              value={valueOf('caCertificate', gateway)}
              onChange={(e) => handleChange('caCertificate', e.target.value)}
              disabled={!canUpdate || updateGateway.isPending}
              helperText={t(
                'gateways:form.caCertificate.hint',
                'A PEM certificate to trust when calling this runtime, for one serving a certificate no public authority signed.',
              )}
              slotProps={{htmlInput: {sx: {fontFamily: 'monospace', fontSize: '0.8rem'}}}}
            />
          </Stack>
        </SettingsCard>

        <SettingsCard
          title={t('gateways:detail.key.title', 'Key')}
          description={t(
            'gateways:detail.key.description',
            'The key presented to this runtime is never shown after it is set. Rotate it to replace it.',
          )}
          headerAction={
            can('gateway', 'update') && (
              <Button variant="outlined" startIcon={<KeyRound size={16} />} onClick={() => setRotateOpen(true)}>
                {t('gateways:rotateKey.action', 'Rotate key')}
              </Button>
            )
          }
        >
          <Typography variant="body2" sx={{color: 'text.secondary'}}>
            {t(
              'gateways:detail.key.hint',
              'After rotating, configure the runtime with the new key so it keeps accepting configuration from here.',
            )}
          </Typography>
        </SettingsCard>

        {can('gateway', 'delete') && (
          <SettingsCard
            title={t('gateways:detail.dangerZone.title', 'Danger zone')}
            description={t(
              'gateways:detail.dangerZone.description',
              'Removing the registration stops this deployment administering the runtime.',
            )}
            headerAction={
              <Button variant="contained" color="error" onClick={() => setDeleteOpen(true)}>
                {t('gateways:delete.title', 'Remove runtime')}
              </Button>
            }
          >
            <Typography variant="body2" sx={{color: 'text.secondary'}}>
              {t(
                'gateways:delete.disclaimer',
                'The runtime itself is not changed. It keeps running with the configuration it already holds.',
              )}
            </Typography>
          </SettingsCard>
        )}
      </Stack>

      {canUpdate && (hasChanges || isInvalid) && (
        <UnsavedChangesBar
          message={t('gateways:edit.unsavedChanges', 'You have unsaved changes.')}
          resetLabel={t('common:actions.reset', 'Reset')}
          saveLabel={t('common:actions.save', 'Save')}
          savingLabel={t('common:status.saving', 'Saving...')}
          isSaving={updateGateway.isPending}
          saveDisabled={isInvalid || !can('gateway', 'update')}
          error={
            updateGateway.error
              ? getErrorMessage(updateGateway.error, tForErrors, 'edit.error', 'The runtime could not be updated.')
              : undefined
          }
          onReset={handleReset}
          onSave={handleSave}
        />
      )}

      <RotateKeyDialog
        open={rotateOpen}
        gatewayId={gateway.id}
        gatewayName={gateway.name}
        onClose={() => setRotateOpen(false)}
      />
      <GatewayDeleteDialog
        open={deleteOpen}
        gateway={gateway}
        onClose={() => setDeleteOpen(false)}
        onSuccess={() => {
          setDeleteOpen(false);
          goToList();
        }}
      />
    </PageContent>
  );
}
