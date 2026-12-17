// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {describe, it, expect} from 'vitest';
import validateWebhookForm, {type WebhookFormValues} from '../validateWebhookForm';

const t = (key: string): string => key;

const valid: WebhookFormValues = {
  name: 'CRM sync',
  description: '',
  url: 'https://example.com/hooks',
  eventTypes: ['user.create'],
};

describe('validateWebhookForm', () => {
  it('accepts a complete form', () => {
    expect(validateWebhookForm(valid, t)).toEqual({});
  });

  it('requires a name', () => {
    expect(validateWebhookForm({...valid, name: '   '}, t)).toEqual({name: 'webhooks:form.name.required'});
  });

  it('limits the name and the description', () => {
    expect(validateWebhookForm({...valid, name: 'a'.repeat(256), description: 'b'.repeat(1025)}, t)).toEqual({
      name: 'webhooks:form.name.maxLength',
      description: 'webhooks:form.description.maxLength',
    });
  });

  it.each(['', 'example.com', 'ftp://example.com', 'not a url'])('rejects the endpoint URL %j', (url) => {
    expect(validateWebhookForm({...valid, url}, t)).toEqual({url: 'webhooks:form.url.invalid'});
  });

  it('leaves http to the server, which accepts it only where private addresses are allowed', () => {
    expect(validateWebhookForm({...valid, url: 'http://localhost:9000'}, t)).toEqual({});
  });

  it('requires an event', () => {
    expect(validateWebhookForm({...valid, eventTypes: []}, t)).toEqual({
      eventTypes: 'webhooks:form.eventTypes.required',
    });
  });
});
