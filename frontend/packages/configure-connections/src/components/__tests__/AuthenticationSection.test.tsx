// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {decodeKeyValuePairs, encodeKeyValuePairs} from '@thunderid/components';
import {fireEvent, render, screen} from '@thunderid/test-utils';
import {type ComponentProps, useState} from 'react';
import {getI18n} from 'react-i18next';
import {beforeAll, describe, expect, it, vi} from 'vitest';
import type {OutboundAuthMethod} from '../../models/connection';
import {
  AUTH_ADDITIONAL_PROPERTIES_FIELD,
  AUTH_TYPE_FIELD,
  authPropertyField,
  MASKED_SECRET,
} from '../../utils/connectionFormMapping';
import AuthenticationSection from '../AuthenticationSection';

vi.mock('@thunderid/contexts', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/contexts')>()),
  useToast: () => ({showToast: vi.fn()}),
}));

/** The metadata the server returns for a vendor that supports the built-in methods. */
const BASIC_METHODS: OutboundAuthMethod[] = [
  {displayName: '{{t(system:outboundauth.method.none)}}', fields: [], type: 'none'},
  {
    displayName: '{{t(system:outboundauth.method.basic)}}',
    fields: [
      {
        displayName: '{{t(system:outboundauth.field.username)}}',
        key: 'username',
        required: true,
        type: 'string',
      },
      {
        credential: true,
        displayName: '{{t(system:outboundauth.field.password)}}',
        key: 'password',
        required: true,
        type: 'string',
      },
    ],
    type: 'basic',
  },
];

/** The methods the server reports for an HTTP endpoint connection. */
const HTTP_METHODS: OutboundAuthMethod[] = [
  ...BASIC_METHODS,
  {
    displayName: 'Bearer token',
    fields: [{credential: true, displayName: 'Bearer token', key: 'token', required: true, type: 'string'}],
    type: 'bearer',
  },
  {
    additionalProperties: {credential: true, displayName: 'API key headers', key: '', required: true, type: 'string'},
    displayName: 'API key',
    fields: [],
    type: 'api_key',
  },
];

/**
 * The section is controlled, so edits only show up when the parent feeds them back. This mirrors
 * how ConnectionForm's own callers behave.
 */
function ControlledAuthenticationSection({
  values: initialValues,
  onFieldChange,
  ...rest
}: ComponentProps<typeof AuthenticationSection>): ReturnType<typeof AuthenticationSection> {
  const [values, setValues] = useState(initialValues);
  return (
    <AuthenticationSection
      {...rest}
      values={values}
      onFieldChange={(name, value) => {
        onFieldChange(name, value);
        setValues((prev) => ({...prev, [name]: value}));
      }}
    />
  );
}

function renderSection(overrides: Partial<ComponentProps<typeof AuthenticationSection>> = {}): {
  onFieldChange: ReturnType<typeof vi.fn>;
} {
  const onFieldChange = vi.fn();
  render(
    <ControlledAuthenticationSection
      methods={BASIC_METHODS}
      values={{}}
      mode="create"
      secretReplacing={false}
      hasStoredSecret={false}
      onFieldChange={onFieldChange}
      onSecretReplacingChange={vi.fn()}
      {...overrides}
    />,
  );
  return {onFieldChange};
}

function field(name: string): HTMLElement {
  const element = document.getElementById(`connection-field-${name}`);
  if (!element) {
    throw new Error(`Expected field ${name} to exist`);
  }
  return element;
}

describe('AuthenticationSection', () => {
  // The server serves these labels in its system namespace, which the console loads at runtime.
  beforeAll(() => {
    getI18n().addResourceBundle('en-US', 'system', {
      'outboundauth.field.password': 'Password',
      'outboundauth.field.username': 'Username',
      'outboundauth.method.basic': 'Basic',
      'outboundauth.method.none': 'None',
    });
  });

  // A vendor whose credentials are a fixed contract advertises no methods, and must render
  // nothing rather than an empty section.
  it('renders nothing when the vendor advertises no methods', () => {
    renderSection({methods: []});
    expect(screen.queryByTestId('connection-authentication-section')).toBeNull();
  });

  it('renders the section heading by default', () => {
    renderSection();
    expect(screen.getByRole('heading', {name: 'Authentication'})).toBeInTheDocument();
  });

  it('omits the section heading when showHeading is false', () => {
    renderSection({showHeading: false});
    expect(screen.getByTestId('connection-authentication-section')).toBeInTheDocument();
    expect(screen.queryByRole('heading', {name: 'Authentication'})).toBeNull();
  });

  it('defaults to the method that sends no credentials', () => {
    renderSection();
    expect(screen.getByTestId('connection-authentication-section')).toBeInTheDocument();
    // No method is selected yet, so no credential fields are asked for.
    expect(document.getElementById(`connection-field-${authPropertyField('username')}`)).toBeNull();
  });

  // A method that takes no fields may reach the console with `fields` absent rather than as
  // an empty array. Iterating it blindly blanked the whole wizard step.
  it('renders the section for a selected method that carries no fields at all', () => {
    const methods: OutboundAuthMethod[] = [{displayName: 'None', type: 'none'}];
    renderSection({methods, values: {[AUTH_TYPE_FIELD]: 'none'}});

    expect(screen.getByTestId('connection-authentication-section')).toBeInTheDocument();
    expect(document.querySelectorAll('[id^="connection-field-authentication.properties."]')).toHaveLength(0);
  });

  it('renders the selected method fields in the order the server gave them', () => {
    renderSection({values: {[AUTH_TYPE_FIELD]: 'basic'}});

    const rendered = Array.from(
      document.querySelectorAll('input[id^="connection-field-authentication.properties."]'),
    ).map((element) => element.id);
    expect(rendered).toEqual([
      `connection-field-${authPropertyField('username')}`,
      `connection-field-${authPropertyField('password')}`,
    ]);
  });

  it('shows the validation error a field carries', () => {
    renderSection({
      values: {[AUTH_TYPE_FIELD]: 'basic', [authPropertyField('username')]: 'svc:admin'},
      errors: {[authPropertyField('username')]: 'connections:validation.basicUsernameColon'},
    });

    expect(screen.getByText(/cannot contain a colon|basicUsernameColon/)).toBeInTheDocument();
    expect(field(authPropertyField('username'))).toHaveAttribute('aria-invalid', 'true');
  });

  // Each field is stored under its own key, so editing one must leave its siblings untouched.
  it('keeps each field value under its own key', () => {
    const {onFieldChange} = renderSection({values: {[AUTH_TYPE_FIELD]: 'basic'}});

    fireEvent.change(field(authPropertyField('username')), {target: {value: 'smtp-user'}});

    expect(onFieldChange).toHaveBeenLastCalledWith(authPropertyField('username'), 'smtp-user');
    expect(field(authPropertyField('username'))).toHaveValue('smtp-user');
    expect(field(authPropertyField('password'))).toHaveValue('');
  });

  it('resolves server-supplied labels through the locale bundle', () => {
    renderSection({values: {[AUTH_TYPE_FIELD]: 'basic'}});
    const label = document.querySelector(`label[for="connection-field-${authPropertyField('username')}"]`);
    expect(label?.textContent).toContain('Username');
  });

  // A method added server-side has no locale entry, so the raw field name is all the console
  // can show. It must still render rather than showing a blank label.
  it('falls back to the raw name for a label with no locale entry', () => {
    renderSection({
      methods: [
        {
          displayName: '{{t(system:outboundauth.method.clientCredentials)}}',
          fields: [
            {displayName: '{{t(system:outboundauth.field.tokenEndpoint)}}', key: 'tokenEndpoint', type: 'string'},
          ],
          type: 'client_credentials',
        },
      ],
      values: {[AUTH_TYPE_FIELD]: 'client_credentials'},
    });

    const label = document.querySelector(`label[for="connection-field-${authPropertyField('tokenEndpoint')}"]`);
    expect(label?.textContent).toContain('tokenEndpoint');
  });

  it('reports the selected method under the namespaced key', () => {
    const {onFieldChange} = renderSection();

    fireEvent.mouseDown(screen.getByRole('combobox'));
    fireEvent.click(screen.getByRole('option', {name: 'Basic'}));

    expect(onFieldChange).toHaveBeenCalledWith(AUTH_TYPE_FIELD, 'basic');
  });

  it('reports a field edit under its namespaced key', () => {
    const {onFieldChange} = renderSection({values: {[AUTH_TYPE_FIELD]: 'basic'}});

    fireEvent.change(field(authPropertyField('username')), {target: {value: 'mailer'}});

    expect(onFieldChange).toHaveBeenCalledWith(authPropertyField('username'), 'mailer');
  });

  // A credential must never render as a plain visible input, which is what separates it from a
  // header pasted into a free-text field.
  it('renders a credential as a masked field', () => {
    renderSection({values: {[AUTH_TYPE_FIELD]: 'basic'}});
    expect(field(authPropertyField('password')).getAttribute('type')).toBe('password');
  });

  // In edit mode a stored credential stays locked behind the mask until the user replaces it.
  it('locks a credential the provider already stores', () => {
    renderSection({mode: 'edit', hasStoredSecret: true, values: {[AUTH_TYPE_FIELD]: 'basic'}});
    expect(field(authPropertyField('password'))).toBeDisabled();
    expect(screen.queryByTestId(`connection-field-${authPropertyField('password')}-replace`)).toBeInTheDocument();
  });

  // A method the provider was not saved with has no stored credential, so its credential must be
  // entered rather than shown as kept.
  it('asks for a credential the provider does not store yet', () => {
    renderSection({mode: 'edit', hasStoredSecret: false, values: {[AUTH_TYPE_FIELD]: 'basic'}});
    expect(field(authPropertyField('password'))).not.toBeDisabled();
    expect(field(authPropertyField('password')).getAttribute('type')).toBe('password');
    expect(screen.queryByTestId(`connection-field-${authPropertyField('password')}-replace`)).not.toBeInTheDocument();
  });

  it('renders an enum field as a select of its choices', () => {
    renderSection({
      methods: [
        {
          displayName: 'API key',
          fields: [{displayName: 'Placement', enum: ['header', 'query'], key: 'in', required: true, type: 'string'}],
          type: 'api_key',
        },
      ],
      values: {[AUTH_TYPE_FIELD]: 'api_key'},
    });

    const selects = screen.getAllByRole('combobox');
    // The method selector plus the enum field.
    expect(selects).toHaveLength(2);
  });

  // An unrecognized field type renders nothing rather than guessing at a widget.
  it('skips a field whose type it does not recognize', () => {
    renderSection({
      methods: [
        {
          displayName: 'Exotic',
          fields: [{displayName: 'Payload', key: 'payload', type: 'object'}],
          type: 'exotic',
        },
      ],
      values: {[AUTH_TYPE_FIELD]: 'exotic'},
    });

    expect(document.getElementById(`connection-field-${authPropertyField('payload')}`)).toBeNull();
  });

  describe('HTTP endpoint methods', () => {
    it('offers None, Basic, Bearer token and API key', () => {
      renderSection({methods: HTTP_METHODS});

      fireEvent.mouseDown(screen.getByRole('combobox'));

      expect(screen.getAllByRole('option').map((option) => option.textContent)).toEqual([
        'None',
        'Basic',
        'Bearer token',
        'API key',
      ]);
    });

    it('asks for the bearer token as a masked credential', () => {
      const {onFieldChange} = renderSection({methods: HTTP_METHODS, values: {[AUTH_TYPE_FIELD]: 'bearer'}});

      expect(field(authPropertyField('token')).getAttribute('type')).toBe('password');
      fireEvent.change(field(authPropertyField('token')), {target: {value: 'tok-1'}});

      expect(onFieldChange).toHaveBeenLastCalledWith(authPropertyField('token'), 'tok-1');
    });

    it('collects API-key headers as masked name and value rows', () => {
      const {onFieldChange} = renderSection({methods: HTTP_METHODS, values: {[AUTH_TYPE_FIELD]: 'api_key'}});
      const id = `${AUTH_ADDITIONAL_PROPERTIES_FIELD}`;

      fireEvent.change(field(`${id}-name-1`), {target: {value: 'X-Api-Key'}});
      fireEvent.change(field(`${id}-value-1`), {target: {value: 'k-1'}});

      expect(field(`${id}-value-1`).getAttribute('type')).toBe('password');
      expect(onFieldChange).toHaveBeenLastCalledWith(
        AUTH_ADDITIONAL_PROPERTIES_FIELD,
        encodeKeyValuePairs([{name: 'X-Api-Key', value: 'k-1'}], 'pairs'),
      );
    });

    it('reports a header left without its value instead of dropping it', () => {
      const {onFieldChange} = renderSection({
        methods: HTTP_METHODS,
        mode: 'edit',
        hasStoredSecret: true,
        values: {
          [AUTH_TYPE_FIELD]: 'api_key',
          [AUTH_ADDITIONAL_PROPERTIES_FIELD]: encodeKeyValuePairs([{name: 'X-Api-Key', value: MASKED_SECRET}], 'pairs'),
        },
      });
      const id = AUTH_ADDITIONAL_PROPERTIES_FIELD;

      expect(field(`${id}-value-1`)).toBeDisabled();
      fireEvent.click(screen.getByTestId(`connection-field-${id}-update-1`));

      const last: string = onFieldChange.mock.lastCall?.[1] as string;
      expect(decodeKeyValuePairs(last, 'pairs')).toEqual([{name: 'X-Api-Key', value: ''}]);
      expect(screen.getByText('Enter both a name and value for every header.')).toBeInTheDocument();
    });
  });
});
