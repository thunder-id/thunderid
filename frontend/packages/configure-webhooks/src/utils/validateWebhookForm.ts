// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/** Limits the webhook API applies. */
const NAME_MAX_LENGTH = 255;
const DESCRIPTION_MAX_LENGTH = 1024;

export interface WebhookFormValues {
  name: string;
  description: string;
  url: string;
  eventTypes: string[];
}

export type WebhookFormErrors = Partial<Record<keyof WebhookFormValues, string>>;

type TranslateFn = (key: string, options?: Record<string, unknown>) => string;

/**
 * The problems with the form's values, by field. The server decides which endpoint URLs it accepts
 * (https only, unless private addresses are allowed), so only the shape of the URL is checked here.
 */
export default function validateWebhookForm(values: WebhookFormValues, t: TranslateFn): WebhookFormErrors {
  const errors: WebhookFormErrors = {};
  const name = values.name.trim();
  if (!name) {
    errors.name = t('webhooks:form.name.required', {defaultValue: 'Name is required'});
  } else if (name.length > NAME_MAX_LENGTH) {
    errors.name = t('webhooks:form.name.maxLength', {
      max: NAME_MAX_LENGTH,
      defaultValue: `Name cannot exceed ${NAME_MAX_LENGTH} characters`,
    });
  }
  if (values.description.trim().length > DESCRIPTION_MAX_LENGTH) {
    errors.description = t('webhooks:form.description.maxLength', {
      max: DESCRIPTION_MAX_LENGTH,
      defaultValue: `Description cannot exceed ${DESCRIPTION_MAX_LENGTH} characters`,
    });
  }
  if (!isHttpUrl(values.url.trim())) {
    errors.url = t('webhooks:form.url.invalid', {defaultValue: 'Enter a URL that starts with https://'});
  }
  if (values.eventTypes.length === 0) {
    errors.eventTypes = t('webhooks:form.eventTypes.required', {defaultValue: 'Choose at least one event'});
  }
  return errors;
}

function isHttpUrl(value: string): boolean {
  try {
    const url = new URL(value);
    return url.protocol === 'https:' || url.protocol === 'http:';
  } catch {
    return false;
  }
}
