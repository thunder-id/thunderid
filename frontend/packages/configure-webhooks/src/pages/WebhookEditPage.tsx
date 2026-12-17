// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {DocumentTitle, PageLoadingAnimation, QueryErrorNotice, UnsavedChangesBar} from '@thunderid/components';
import {useCapabilitiesContext} from '@thunderid/contexts';
import {getErrorMessage} from '@thunderid/utils';
import {
  Alert,
  Box,
  Button,
  Card,
  CardContent,
  FormControlLabel,
  PageContent,
  PageTitle,
  Stack,
  Switch,
  Tab,
  Tabs,
  Typography,
} from '@wso2/oxygen-ui';
import {Send} from '@wso2/oxygen-ui-icons-react';
import {useMemo, useState, type ReactNode} from 'react';
import {useTranslation} from 'react-i18next';
import {Link, useNavigate, useParams} from 'react-router';
import useGetWebhook from '../api/useGetWebhook';
import useRotateWebhookSecret from '../api/useRotateWebhookSecret';
import useSendWebhookTest from '../api/useSendWebhookTest';
import useUpdateWebhook from '../api/useUpdateWebhook';
import WebhookDeleteDialog from '../components/WebhookDeleteDialog';
import WebhookDeliveries from '../components/WebhookDeliveries';
import WebhookForm from '../components/WebhookForm';
import WebhookSecretDialog from '../components/WebhookSecretDialog';
import WebhookStatusChip from '../components/WebhookStatusChip';
import useWebhookRoutes from '../hooks/useWebhookRoutes';
import type {RotateWebhookSecretResponse, Webhook, WebhookStatus} from '../models/webhook';
import validateWebhookForm, {type WebhookFormValues} from '../utils/validateWebhookForm';

interface Draft extends WebhookFormValues {
  status: WebhookStatus;
}

function toDraft(webhook: Webhook): Draft {
  return {
    name: webhook.name,
    description: webhook.description ?? '',
    url: webhook.url,
    eventTypes: webhook.eventTypes,
    status: webhook.status,
  };
}

function isSameDraft(a: Draft, b: Draft): boolean {
  return (
    a.name.trim() === b.name.trim() &&
    a.description.trim() === b.description.trim() &&
    a.url.trim() === b.url.trim() &&
    a.status === b.status &&
    a.eventTypes.length === b.eventTypes.length &&
    a.eventTypes.every((type) => b.eventTypes.includes(type))
  );
}

/**
 * One webhook: its settings, its recent deliveries, a test event, and rotating or deleting it.
 */
export default function WebhookEditPage(): ReactNode {
  const {webhookId = ''} = useParams<{webhookId: string}>();
  const navigate = useNavigate();
  const routes = useWebhookRoutes();
  const {t} = useTranslation();
  const {can} = useCapabilitiesContext();
  const canUpdate = can('webhook', 'update');
  const canDelete = can('webhook', 'delete');

  const {data: webhook, isLoading, error, refetch} = useGetWebhook(webhookId);
  const updateWebhook = useUpdateWebhook();
  const sendTest = useSendWebhookTest();
  const rotateSecret = useRotateWebhookSecret();

  const [activeTab, setActiveTab] = useState(0);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [rotated, setRotated] = useState<RotateWebhookSecretResponse | null>(null);
  const [deleteOpen, setDeleteOpen] = useState(false);

  const saved = useMemo(() => (webhook ? toDraft(webhook) : null), [webhook]);
  const values = draft ?? saved;
  const errors = useMemo(() => (values ? validateWebhookForm(values, t) : {}), [values, t]);
  const hasChanges = Boolean(draft && saved && !isSameDraft(draft, saved));
  const listUrl = routes.webhooks.list();

  if (isLoading) {
    return <PageLoadingAnimation />;
  }

  if (error || !webhook || !values) {
    return (
      <PageContent>
        <PageTitle>
          <PageTitle.BackButton component={<Link to={listUrl} />}>
            {t('webhooks:edit.back', 'Back to webhooks')}
          </PageTitle.BackButton>
        </PageTitle>
        {error ? (
          <QueryErrorNotice
            error={error}
            t={t}
            variant="block"
            title={t('webhooks:edit.error', 'Failed to load the webhook')}
            onRetry={() => void refetch()}
          />
        ) : (
          <Alert severity="warning">{t('webhooks:edit.notFound', 'Webhook not found')}</Alert>
        )}
      </PageContent>
    );
  }

  const handleChange = (next: Draft): void => {
    updateWebhook.reset(); // a save error is stale once the form changes
    setDraft(next);
  };

  const handleSave = (): void => {
    if (!draft || Object.keys(errors).length > 0) return;
    const description = draft.description.trim();
    updateWebhook.mutate(
      {
        id: webhook.id,
        data: {
          name: draft.name.trim(),
          url: draft.url.trim(),
          eventTypes: draft.eventTypes,
          status: draft.status,
          ...(description ? {description} : {}),
        },
      },
      {onSuccess: () => setDraft(null)},
    );
  };

  // The server sends the previous secret's expiry only while that secret still signs deliveries.
  const rotationInProgress = Boolean(webhook.previousSecretExpiresAt);

  const renderTestResult = (): ReactNode => {
    if (sendTest.error) {
      return (
        <Alert severity="error" sx={{mb: 2}} onClose={() => sendTest.reset()}>
          {getErrorMessage(sendTest.error, t, 'webhooks:test.error', 'Failed to send the test event.')}
        </Alert>
      );
    }
    if (!sendTest.data) return null;
    const {delivered, statusCode, error: reason} = sendTest.data;
    return (
      <Alert severity={delivered ? 'success' : 'warning'} sx={{mb: 2}} onClose={() => sendTest.reset()}>
        {delivered
          ? t('webhooks:test.delivered', 'The endpoint accepted the test event with status {{status}}.', {
              status: statusCode,
            })
          : t('webhooks:test.notDelivered', 'The endpoint did not accept the test event: {{reason}}.', {
              reason: reason ?? statusCode,
            })}
      </Alert>
    );
  };

  return (
    <PageContent>
      <DocumentTitle title={webhook.name} />
      <PageTitle>
        <PageTitle.BackButton component={<Link to={listUrl} />}>
          {t('webhooks:edit.back', 'Back to webhooks')}
        </PageTitle.BackButton>
        <PageTitle.Header>
          <Stack direction="row" alignItems="center" spacing={1.5}>
            <span>{webhook.name}</span>
            <WebhookStatusChip webhook={webhook} />
          </Stack>
        </PageTitle.Header>
        <PageTitle.SubHeader>
          <Typography component="span" variant="body2" color="text.secondary" sx={{fontFamily: 'monospace'}}>
            {webhook.url}
          </Typography>
        </PageTitle.SubHeader>
        <PageTitle.Actions>
          {canUpdate && (
            <Button
              variant="outlined"
              startIcon={<Send size={16} />}
              disabled={sendTest.isPending || webhook.status !== 'enabled'}
              onClick={() => sendTest.mutate(webhook.id)}
            >
              {sendTest.isPending
                ? t('webhooks:test.sending', 'Sending...')
                : t('webhooks:test.action', 'Send test event')}
            </Button>
          )}
        </PageTitle.Actions>
      </PageTitle>

      {renderTestResult()}

      <Tabs
        value={activeTab}
        onChange={(_event, next: number) => setActiveTab(next)}
        aria-label={t('webhooks:edit.tabs.label', 'Webhook settings tabs')}
      >
        <Tab label={t('webhooks:edit.tabs.general', 'General')} sx={{textTransform: 'none'}} />
        <Tab label={t('webhooks:edit.tabs.deliveries', 'Deliveries')} sx={{textTransform: 'none'}} />
        {(canUpdate || canDelete) && (
          <Tab label={t('webhooks:edit.tabs.advanced', 'Advanced')} sx={{textTransform: 'none'}} />
        )}
      </Tabs>

      <Box sx={{py: 3}}>
        {activeTab === 0 && (
          <Stack spacing={4} sx={{maxWidth: 720}}>
            <FormControlLabel
              disabled={!canUpdate}
              control={
                <Switch
                  checked={values.status === 'enabled'}
                  onChange={(event) => handleChange({...values, status: event.target.checked ? 'enabled' : 'disabled'})}
                />
              }
              label={t('webhooks:edit.enabled', 'Send events to this endpoint')}
            />
            <WebhookForm
              values={values}
              errors={errors}
              onChange={(next) => handleChange({...values, ...next})}
              readOnly={!canUpdate}
            />
          </Stack>
        )}

        {activeTab === 1 && <WebhookDeliveries webhook={webhook} canRedeliver={canUpdate} />}

        {activeTab === 2 && (
          <Stack spacing={3} sx={{maxWidth: 720}}>
            {canUpdate && (
              <Card variant="outlined">
                <CardContent>
                  <Typography variant="h6" gutterBottom>
                    {t('webhooks:rotate.title', 'Rotate signing secret')}
                  </Typography>
                  <Typography variant="body2" color="text.secondary" sx={{mb: 2}}>
                    {t(
                      'webhooks:rotate.description',
                      'Issue a new secret. For the next 24 hours each delivery carries a signature from both the new and the previous secret.',
                    )}
                  </Typography>
                  {rotationInProgress && (
                    <Alert severity="info" sx={{mb: 2}}>
                      {t('webhooks:rotate.inProgress', 'A rotation is in progress until {{time}}.', {
                        time: new Date(webhook.previousSecretExpiresAt ?? '').toLocaleString(),
                      })}
                    </Alert>
                  )}
                  {rotateSecret.error && (
                    <Alert severity="error" sx={{mb: 2}} onClose={() => rotateSecret.reset()}>
                      {getErrorMessage(rotateSecret.error, t, 'webhooks:rotate.error', 'Failed to rotate the secret.')}
                    </Alert>
                  )}
                  <Button
                    variant="outlined"
                    disabled={rotationInProgress || rotateSecret.isPending}
                    onClick={() => rotateSecret.mutate(webhook.id, {onSuccess: setRotated})}
                  >
                    {t('webhooks:rotate.action', 'Rotate secret')}
                  </Button>
                </CardContent>
              </Card>
            )}
            {canDelete && (
              <Card variant="outlined" sx={{borderColor: 'error.main'}}>
                <CardContent>
                  <Typography variant="h6" gutterBottom>
                    {t('webhooks:delete.title', 'Delete webhook')}
                  </Typography>
                  <Typography variant="body2" color="text.secondary" sx={{mb: 2}}>
                    {t(
                      'webhooks:delete.disclaimer',
                      'This action cannot be undone. Events stop going to the endpoint, and its pending deliveries are dropped.',
                    )}
                  </Typography>
                  <Button variant="contained" color="error" onClick={() => setDeleteOpen(true)}>
                    {t('common:actions.delete', 'Delete')}
                  </Button>
                </CardContent>
              </Card>
            )}
          </Stack>
        )}
      </Box>

      <WebhookSecretDialog
        secret={rotated?.secret ?? null}
        previousSecretExpiresAt={rotated?.previousSecretExpiresAt}
        onClose={() => setRotated(null)}
      />
      <WebhookDeleteDialog
        webhook={deleteOpen ? webhook : null}
        onClose={() => setDeleteOpen(false)}
        onDeleted={() => void navigate(listUrl)}
      />

      {(hasChanges || updateWebhook.isPending) && (
        <UnsavedChangesBar
          message={t('webhooks:edit.unsavedChanges', 'You have unsaved changes')}
          resetLabel={t('common:actions.reset', 'Reset')}
          saveLabel={t('common:actions.save', 'Save changes')}
          savingLabel={t('common:status.saving', 'Saving...')}
          isSaving={updateWebhook.isPending}
          resetDisabled={updateWebhook.isPending}
          saveDisabled={Object.keys(errors).length > 0}
          error={
            updateWebhook.error
              ? getErrorMessage(
                  updateWebhook.error,
                  t,
                  'webhooks:update.error',
                  'Failed to update the webhook. Please try again.',
                )
              : undefined
          }
          onReset={() => {
            updateWebhook.reset();
            setDraft(null);
          }}
          onSave={handleSave}
        />
      )}
    </PageContent>
  );
}
