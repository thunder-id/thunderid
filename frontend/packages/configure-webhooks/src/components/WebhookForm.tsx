// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {QueryErrorNotice} from '@thunderid/components';
import {
  Checkbox,
  CircularProgress,
  FormControl,
  FormControlLabel,
  FormGroup,
  FormHelperText,
  FormLabel,
  Stack,
  TextField,
  Typography,
} from '@wso2/oxygen-ui';
import {useState, type ReactNode} from 'react';
import {useTranslation} from 'react-i18next';
import useGetWebhookEventTypes from '../api/useGetWebhookEventTypes';
import type {WebhookFormErrors, WebhookFormValues} from '../utils/validateWebhookForm';

export interface WebhookFormProps {
  values: WebhookFormValues;
  errors: WebhookFormErrors;
  onChange: (values: WebhookFormValues) => void;
  /** Shows every error at once, e.g. after a submit attempt, instead of only those of fields left. */
  showAllErrors?: boolean;
  readOnly?: boolean;
}

/** The name, endpoint URL and events of a webhook, shared by the create page and the edit page. */
export default function WebhookForm({
  values,
  errors,
  onChange,
  showAllErrors = false,
  readOnly = false,
}: WebhookFormProps): ReactNode {
  const {t} = useTranslation();
  const {data, isLoading, error, refetch} = useGetWebhookEventTypes();
  const [touched, setTouched] = useState<Partial<Record<keyof WebhookFormValues, boolean>>>({});

  const errorOf = (field: keyof WebhookFormValues): string | undefined =>
    showAllErrors || touched[field] ? errors[field] : undefined;
  const touch = (field: keyof WebhookFormValues) => (): void => setTouched((prev) => ({...prev, [field]: true}));

  const toggleEventType = (type: string, checked: boolean): void => {
    const eventTypes = checked ? [...values.eventTypes, type] : values.eventTypes.filter((item) => item !== type);
    setTouched((prev) => ({...prev, eventTypes: true}));
    onChange({...values, eventTypes});
  };

  const renderEventTypes = (): ReactNode => {
    if (isLoading) {
      return <CircularProgress size={20} />;
    }
    if (error) {
      return <QueryErrorNotice error={error} t={t} variant="inline" onRetry={() => void refetch()} />;
    }
    return (
      <FormGroup>
        {(data?.eventTypes ?? []).map((eventType) => (
          <FormControlLabel
            key={eventType.type}
            disabled={readOnly}
            control={
              <Checkbox
                checked={values.eventTypes.includes(eventType.type)}
                onChange={(event) => toggleEventType(eventType.type, event.target.checked)}
              />
            }
            label={
              <Stack>
                <Typography variant="body2" sx={{fontFamily: 'monospace'}}>
                  {eventType.type}
                </Typography>
                <Typography variant="caption" color="text.secondary">
                  {eventType.description}
                </Typography>
              </Stack>
            }
            sx={{alignItems: 'flex-start', mb: 1, '& .MuiCheckbox-root': {pt: 0.5}}}
          />
        ))}
      </FormGroup>
    );
  };

  return (
    <Stack direction="column" spacing={4}>
      <FormControl fullWidth required>
        <FormLabel htmlFor="webhook-name-input">{t('webhooks:form.name.label', 'Name')}</FormLabel>
        <TextField
          fullWidth
          id="webhook-name-input"
          value={values.name}
          disabled={readOnly}
          onChange={(event) => onChange({...values, name: event.target.value})}
          onBlur={touch('name')}
          placeholder={t('webhooks:form.name.placeholder', 'e.g., CRM sync')}
          error={Boolean(errorOf('name'))}
          helperText={errorOf('name')}
        />
      </FormControl>

      <FormControl fullWidth>
        <FormLabel htmlFor="webhook-description-input">{t('webhooks:form.description.label', 'Description')}</FormLabel>
        <TextField
          fullWidth
          multiline
          minRows={2}
          id="webhook-description-input"
          value={values.description}
          disabled={readOnly}
          onChange={(event) => onChange({...values, description: event.target.value})}
          onBlur={touch('description')}
          placeholder={t('webhooks:form.description.placeholder', 'What does this endpoint do with the events?')}
          error={Boolean(errorOf('description'))}
          helperText={errorOf('description')}
        />
      </FormControl>

      <FormControl fullWidth required>
        <FormLabel htmlFor="webhook-url-input">{t('webhooks:form.url.label', 'Endpoint URL')}</FormLabel>
        <TextField
          fullWidth
          id="webhook-url-input"
          value={values.url}
          disabled={readOnly}
          onChange={(event) => onChange({...values, url: event.target.value})}
          onBlur={touch('url')}
          placeholder="https://example.com/webhooks"
          error={Boolean(errorOf('url'))}
          helperText={
            errorOf('url') ??
            t('webhooks:form.url.hint', 'Events are sent here as signed POST requests, following Standard Webhooks.')
          }
        />
      </FormControl>

      <FormControl fullWidth required error={Boolean(errorOf('eventTypes'))} component="fieldset">
        <FormLabel component="legend" sx={{mb: 1}}>
          {t('webhooks:form.eventTypes.label', 'Events')}
        </FormLabel>
        {renderEventTypes()}
        {errorOf('eventTypes') && <FormHelperText>{errorOf('eventTypes')}</FormHelperText>}
      </FormControl>
    </Stack>
  );
}
