// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {DocumentTitle, FullScreenCreationWizardLayout} from '@thunderid/components';
import {useLogger} from '@thunderid/logger/react';
import {getErrorMessage} from '@thunderid/utils';
import {Alert, Box, Button, Typography} from '@wso2/oxygen-ui';
import {useMemo, useState, type FormEvent, type ReactNode} from 'react';
import {useTranslation} from 'react-i18next';
import {useNavigate} from 'react-router';
import useCreateWebhook from '../api/useCreateWebhook';
import WebhookForm from '../components/WebhookForm';
import WebhookSecretDialog from '../components/WebhookSecretDialog';
import useWebhookRoutes from '../hooks/useWebhookRoutes';
import type {WebhookWithSecret} from '../models/webhook';
import validateWebhookForm, {type WebhookFormValues} from '../utils/validateWebhookForm';

const EMPTY_FORM: WebhookFormValues = {name: '', description: '', url: '', eventTypes: []};

/**
 * Creates a webhook. The signing secret is shown once, then the new webhook's page opens.
 */
export default function WebhookCreatePage(): ReactNode {
  const navigate = useNavigate();
  const routes = useWebhookRoutes();
  const {t} = useTranslation();
  const logger = useLogger('WebhookCreatePage');
  const createWebhook = useCreateWebhook();

  const [values, setValues] = useState<WebhookFormValues>(EMPTY_FORM);
  const [submitted, setSubmitted] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [created, setCreated] = useState<WebhookWithSecret | null>(null);

  const errors = useMemo(() => validateWebhookForm(values, t), [values, t]);
  const isValid = Object.keys(errors).length === 0;

  const goTo = (path: string): void => {
    navigate(path)?.catch((_error: unknown) => {
      logger.error('Failed to navigate from the create webhook page', {error: _error});
    });
  };

  const handleChange = (next: WebhookFormValues): void => {
    setError(null); // a create error is stale once the form changes
    setValues(next);
  };

  const handleSubmit = (event: FormEvent): void => {
    event.preventDefault();
    setSubmitted(true);
    if (!isValid) return;

    setError(null);
    const description = values.description.trim();
    createWebhook.mutate(
      {
        name: values.name.trim(),
        url: values.url.trim(),
        eventTypes: values.eventTypes,
        ...(description ? {description} : {}),
      },
      {
        onSuccess: setCreated,
        onError: (err: Error) => {
          setError(getErrorMessage(err, t, 'webhooks:create.error', 'Failed to create the webhook. Please try again.'));
        },
      },
    );
  };

  const pageTitle = t('webhooks:create.title', 'Add a webhook');

  return (
    <FullScreenCreationWizardLayout
      onClose={() => goTo(routes.webhooks.list())}
      progress={100}
      breadcrumbItems={[{key: 'create', label: pageTitle}]}
      footer={
        <Box sx={{display: 'flex', justifyContent: 'flex-end'}}>
          <Button
            type="submit"
            form="create-webhook-form"
            variant="contained"
            disabled={createWebhook.isPending || (submitted && !isValid)}
            sx={{minWidth: 100}}
          >
            {createWebhook.isPending ? t('common:status.saving', 'Saving...') : t('common:actions.create', 'Create')}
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

      <form id="create-webhook-form" noValidate onSubmit={handleSubmit}>
        <Typography variant="h1" gutterBottom sx={{mb: 4}}>
          {t('webhooks:create.heading', 'Where should events go?')}
        </Typography>
        <WebhookForm values={values} errors={errors} onChange={handleChange} showAllErrors={submitted} />
      </form>

      <WebhookSecretDialog
        secret={created?.secret ?? null}
        onClose={() => {
          if (created) goTo(routes.webhooks.detail(created.id));
        }}
      />
    </FullScreenCreationWizardLayout>
  );
}
