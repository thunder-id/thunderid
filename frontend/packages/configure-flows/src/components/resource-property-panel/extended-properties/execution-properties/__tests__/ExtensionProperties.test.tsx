// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {render, screen, within} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {describe, it, expect, vi, beforeEach} from 'vitest';
import executors from '../../../../../data/executors.json';
import type {Resource} from '../../../../../models/resources';
import ExtensionProperties from '../ExtensionProperties';

vi.mock('react-i18next', async (importOriginal) => ({
  ...(await importOriginal<typeof import('react-i18next')>()),
  useTranslation: () => ({
    t: (key: string, fallback?: unknown) => {
      if (typeof fallback === 'string') {
        return fallback;
      }
      const options = (fallback ?? {}) as Record<string, string>;
      return (options['defaultValue'] ?? key).replace(/\{\{(\w+)\}\}/g, (_match, name: string) => options[name] ?? '');
    },
  }),
}));

interface ConnectionsState {
  data?: {id: string; name: string}[];
  isLoading: boolean;
  isSuccess: boolean;
  error: Error | null;
  refetch: () => void;
}

const {mockFieldError} = vi.hoisted(() => ({mockFieldError: vi.fn<(resourceId?: string, field?: string) => string>()}));
vi.mock('../../../../../hooks/useResourceFieldError', () => ({
  default: (resourceId?: string, field?: string): string => mockFieldError(resourceId, field),
}));

const mockConnections = vi.fn<() => ConnectionsState>();
const mockUseConnectionInstances = vi.fn((type: string) => {
  expect(['http', 'authentication-endpoint', 'custom-identity-provider']).toContain(type);
  return mockConnections();
});
vi.mock('@thunderid/configure-connections', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/configure-connections')>()),
  useConnectionInstances: (type: string) => mockUseConnectionInstances(type),
}));

const loaded = (data: {id: string; name: string}[]): ConnectionsState => ({
  data,
  isLoading: false,
  isSuccess: true,
  error: null,
  refetch: vi.fn(),
});

const createResource = (properties: Record<string, unknown> = {}): Resource =>
  ({
    id: 'extension-1',
    data: {
      action: {executor: {name: 'ExtensionExecutor'}},
      properties,
    },
  }) as unknown as Resource;

describe('ExtensionProperties', () => {
  const mockOnChange = vi.fn();

  beforeEach(() => {
    vi.clearAllMocks();
    mockFieldError.mockReturnValue('');
    mockConnections.mockReturnValue(
      loaded([
        {id: 'conn-1', name: 'Risk Engine'},
        {id: 'conn-2', name: 'PIN Authenticator'},
      ]),
    );
  });

  describe('connection selector', () => {
    it('lists service endpoint connections and stores the selected id as connectionId', async () => {
      const user = userEvent.setup();
      render(<ExtensionProperties resource={createResource({connectionId: ''})} onChange={mockOnChange} />);

      await user.click(screen.getByRole('combobox', {name: /connection/i}));
      const listbox = screen.getByRole('listbox');
      expect(within(listbox).getByText('Risk Engine')).toBeInTheDocument();
      await user.click(within(listbox).getByText('PIN Authenticator'));

      expect(mockOnChange).toHaveBeenCalledWith('data.properties.connectionId', 'conn-2', expect.anything());
    });

    it('shows the required error from validation on the connection selector', () => {
      mockFieldError.mockImplementation((resourceId, field) =>
        resourceId === 'extension-1' && field === 'data.properties.connectionId' ? 'Connection is required' : '',
      );
      render(<ExtensionProperties resource={createResource({connectionId: ''})} onChange={mockOnChange} />);

      expect(screen.getByText('Connection is required')).toHaveClass('Mui-error');
      expect(screen.queryByText(/come from the connection/)).not.toBeInTheDocument();
    });

    it('shows the connection hint when there is no validation error', () => {
      render(<ExtensionProperties resource={createResource({connectionId: 'conn-1'})} onChange={mockOnChange} />);

      expect(screen.getByText(/come from the connection/)).not.toHaveClass('Mui-error');
    });

    it('shows the selected connection by name', () => {
      render(<ExtensionProperties resource={createResource({connectionId: 'conn-1'})} onChange={mockOnChange} />);

      expect(screen.getByRole('combobox', {name: /connection/i})).toHaveTextContent('Risk Engine');
    });

    it('offers no URL, headers or timeout fields', () => {
      render(<ExtensionProperties resource={createResource()} onChange={mockOnChange} />);

      expect(screen.queryByRole('textbox', {name: /url|header|timeout/i})).not.toBeInTheDocument();
      expect(screen.getAllByRole('spinbutton').map((field) => field.id)).toEqual(['extension-max-attempts']);
      expect(screen.getAllByRole('combobox')).toHaveLength(4);
    });

    it('tells the administrator to create a connection when none exist', () => {
      mockConnections.mockReturnValue(loaded([]));
      render(<ExtensionProperties resource={createResource()} onChange={mockOnChange} />);

      expect(screen.getByText(/No service endpoint connections exist/)).toBeInTheDocument();
    });

    it('shows an error instead of a selected item when the stored connection no longer exists', () => {
      render(<ExtensionProperties resource={createResource({connectionId: 'deleted-id'})} onChange={mockOnChange} />);

      expect(screen.getByRole('combobox', {name: /connection/i})).not.toHaveTextContent('deleted-id');
      expect(screen.getByText('This connection no longer exists. Select another connection.')).toHaveClass('Mui-error');
      expect(screen.queryByText(/come from the connection/)).not.toBeInTheDocument();
    });

    it('prefers the validation error over the missing connection error', () => {
      mockFieldError.mockReturnValue('Connection is required');
      render(<ExtensionProperties resource={createResource({connectionId: 'deleted-id'})} onChange={mockOnChange} />);

      expect(screen.getByText('Connection is required')).toHaveClass('Mui-error');
      expect(screen.queryByText(/no longer exists/)).not.toBeInTheDocument();
    });

    it('shows an inline error when the connections cannot be loaded', () => {
      mockConnections.mockReturnValue({
        data: undefined,
        isLoading: false,
        isSuccess: false,
        error: new Error('boom'),
        refetch: vi.fn(),
      });
      render(<ExtensionProperties resource={createResource()} onChange={mockOnChange} />);

      expect(screen.getByText('Failed to load service endpoint connections.')).toBeInTheDocument();
    });

    it('keeps the stored connection id visible when the connections cannot be loaded', () => {
      mockConnections.mockReturnValue({
        data: undefined,
        isLoading: false,
        isSuccess: false,
        error: new Error('boom'),
        refetch: vi.fn(),
      });
      render(<ExtensionProperties resource={createResource({connectionId: 'conn-1'})} onChange={mockOnChange} />);

      expect(screen.getByRole('combobox', {name: /connection/i})).toHaveTextContent('conn-1');
      expect(screen.queryByText(/no longer exists/)).not.toBeInTheDocument();
    });
  });

  describe('inputs to send', () => {
    it('stores added inputs as a list in inputKeys', async () => {
      const user = userEvent.setup();
      render(<ExtensionProperties resource={createResource({inputKeys: ['username']})} onChange={mockOnChange} />);

      await user.type(screen.getByRole('combobox', {name: 'Inputs to send'}), 'password{Enter}');

      expect(mockOnChange).toHaveBeenLastCalledWith(
        'data.properties.inputKeys',
        ['username', 'password'],
        expect.anything(),
      );
    });

    it('removes inputKeys rather than storing an empty list when every input is removed', async () => {
      const user = userEvent.setup();
      render(
        <ExtensionProperties
          resource={createResource({connectionId: 'conn-1', inputKeys: ['username']})}
          onChange={mockOnChange}
        />,
      );

      await user.click(within(screen.getByRole('button', {name: 'username'})).getByTestId('CancelIcon'));

      expect(mockOnChange).toHaveBeenLastCalledWith('data.properties', {connectionId: 'conn-1'}, expect.anything());
    });

    it('ignores a duplicate input', async () => {
      const user = userEvent.setup();
      render(<ExtensionProperties resource={createResource({inputKeys: ['username']})} onChange={mockOnChange} />);

      await user.type(screen.getByRole('combobox', {name: 'Inputs to send'}), ' username {Enter}');

      expect(mockOnChange).toHaveBeenLastCalledWith('data.properties.inputKeys', ['username'], expect.anything());
    });
  });

  it.each(['inputKeys', 'runtimeDataKeys'])('does not read %s from a comma-separated string', (property) => {
    render(<ExtensionProperties resource={createResource({[property]: 'username, email'})} onChange={mockOnChange} />);

    expect(screen.queryByRole('button', {name: 'username'})).not.toBeInTheDocument();
    expect(screen.queryByRole('button', {name: 'username, email'})).not.toBeInTheDocument();
  });

  describe('runtime data to send', () => {
    it('stores added keys as a list in runtimeDataKeys', async () => {
      const user = userEvent.setup();
      render(<ExtensionProperties resource={createResource()} onChange={mockOnChange} />);

      await user.type(
        screen.getByRole('combobox', {name: 'Runtime data to send'}),
        'extension.risk_check.riskTier{Enter}',
      );

      expect(mockOnChange).toHaveBeenLastCalledWith(
        'data.properties.runtimeDataKeys',
        ['extension.risk_check.riskTier'],
        expect.anything(),
      );
    });

    it('accepts userID and keys an earlier extension stored without an error', () => {
      render(
        <ExtensionProperties
          resource={createResource({runtimeDataKeys: ['userID', 'extension.risk_check.riskScore', 'extension.']})}
          onChange={mockOnChange}
        />,
      );

      expect(screen.queryByText(/can be sent/)).not.toBeInTheDocument();
      expect(screen.getByText(/When empty, only the user ID is sent/)).not.toHaveClass('Mui-error');
    });

    it.each([['applicationID'], ['riskTier']])('shows an error for the key %j', (key) => {
      render(
        <ExtensionProperties resource={createResource({runtimeDataKeys: ['userID', key]})} onChange={mockOnChange} />,
      );

      expect(
        screen.getByText(`Only userID and keys that start with "extension." can be sent. Remove ${key}.`),
      ).toHaveClass('Mui-error');
    });

    it('removes runtimeDataKeys when the last key is removed', async () => {
      const user = userEvent.setup();
      render(
        <ExtensionProperties
          resource={createResource({connectionId: 'conn-1', runtimeDataKeys: ['userID']})}
          onChange={mockOnChange}
        />,
      );

      await user.click(within(screen.getByRole('button', {name: 'userID'})).getByTestId('CancelIcon'));

      expect(mockOnChange).toHaveBeenLastCalledWith('data.properties', {connectionId: 'conn-1'}, expect.anything());
    });
  });

  describe('stored response fields', () => {
    it('stores added fields as a list in responseKeys', async () => {
      const user = userEvent.setup();
      render(<ExtensionProperties resource={createResource()} onChange={mockOnChange} />);

      await user.type(screen.getByRole('combobox', {name: 'Stored response fields'}), 'riskScore{Enter}');

      expect(mockOnChange).toHaveBeenLastCalledWith('data.properties.responseKeys', ['riskScore'], expect.anything());
    });

    it('reads a comma-separated responseKeys string as a list', () => {
      render(
        <ExtensionProperties resource={createResource({responseKeys: 'username, email'})} onChange={mockOnChange} />,
      );

      expect(screen.getByRole('button', {name: 'username'})).toBeInTheDocument();
      expect(screen.getByRole('button', {name: 'email'})).toBeInTheDocument();
    });

    it('removes responseKeys when the last field is removed', async () => {
      const user = userEvent.setup();
      render(
        <ExtensionProperties
          resource={createResource({connectionId: 'conn-1', responseKeys: ['username']})}
          onChange={mockOnChange}
        />,
      );

      await user.click(within(screen.getByRole('button', {name: 'username'})).getByTestId('CancelIcon'));

      expect(mockOnChange).toHaveBeenLastCalledWith('data.properties', {connectionId: 'conn-1'}, expect.anything());
    });
  });

  describe('stored field namespace', () => {
    it('names the namespace of this step in the stored fields hint', () => {
      render(<ExtensionProperties resource={createResource()} onChange={mockOnChange} />);

      expect(screen.getByText(/stored with the extension\.extension-1\. prefix\. /)).toBeInTheDocument();
      expect(screen.getByText(/extension\.extension-1\.riskScore/)).toBeInTheDocument();
      expect(
        screen.getByText(
          /When empty, every top-level field except actionStatus, failureReason, failureDescription, redirectUrl and null values is stored/,
        ),
      ).toBeInTheDocument();
      expect(screen.queryByText(/every allowed field is stored/)).not.toBeInTheDocument();
    });

    it('tells the administrator to name data from an earlier extension by its full key', () => {
      render(<ExtensionProperties resource={createResource()} onChange={mockOnChange} />);

      expect(screen.getByText(/named by its full key such as extension\.risk_check\.riskScore/)).toBeInTheDocument();
      expect(screen.queryByText(/application ID/)).not.toBeInTheDocument();
    });
  });

  describe('max attempts', () => {
    const maxAttemptsField = (): HTMLElement => screen.getByRole('spinbutton', {name: 'Max attempts'});

    it('shows the default of 5 when maxAttempts is unset', () => {
      render(<ExtensionProperties resource={createResource()} onChange={mockOnChange} />);

      expect(maxAttemptsField()).toHaveValue(5);
      expect(
        screen.getByText(/How many FAILED or INCOMPLETE answers this step accepts in one flow execution/),
      ).toBeInTheDocument();
    });

    it('shows the stored maxAttempts', () => {
      render(<ExtensionProperties resource={createResource({maxAttempts: 3})} onChange={mockOnChange} />);

      expect(maxAttemptsField()).toHaveValue(3);
    });

    it('stores a value from 1 to 20 as a number', async () => {
      const user = userEvent.setup();
      render(<ExtensionProperties resource={createResource()} onChange={mockOnChange} />);

      await user.clear(maxAttemptsField());
      await user.type(maxAttemptsField(), '12');
      await user.tab();

      expect(mockOnChange).toHaveBeenLastCalledWith('data.properties.maxAttempts', 12, expect.anything());
    });

    it.each([
      ['0', 1],
      ['21', 20],
      ['2.5', 2],
      ['', 1],
    ])('clamps %j to %i before storing it', async (input, expected) => {
      const user = userEvent.setup();
      render(<ExtensionProperties resource={createResource({maxAttempts: 3})} onChange={mockOnChange} />);

      await user.clear(maxAttemptsField());
      if (input !== '') {
        await user.type(maxAttemptsField(), input);
      }
      await user.tab();

      expect(mockOnChange).toHaveBeenLastCalledWith('data.properties.maxAttempts', expected, expect.anything());
      expect(maxAttemptsField()).toHaveValue(expected);
    });

    it('stores a value being typed when the field unmounts', async () => {
      const user = userEvent.setup();
      const {unmount} = render(<ExtensionProperties resource={createResource()} onChange={mockOnChange} />);

      await user.clear(maxAttemptsField());
      await user.type(maxAttemptsField(), '9');
      unmount();

      expect(mockOnChange).toHaveBeenLastCalledWith('data.properties.maxAttempts', 9, expect.anything());
    });
  });

  it('adds the extension step from the resource panel without an empty key list', () => {
    const template = (executors as {data?: {action?: {executor?: {name?: string}}; properties?: object}}[]).find(
      (entry) => entry.data?.action?.executor?.name === 'ExtensionExecutor',
    );

    expect(template?.data?.properties).toBeDefined();
    Object.values(template?.data?.properties ?? {}).forEach((value) => {
      expect(Array.isArray(value) && value.length === 0).toBe(false);
    });
  });
});

describe('ExtensionProperties as the extension authentication step', () => {
  const mockOnChange = vi.fn();
  const authResource = (properties: Record<string, unknown> = {}): Resource =>
    ({
      id: 'ext-auth-1',
      data: {action: {executor: {name: 'ExtensionAuthenticationExecutor'}}, properties},
    }) as unknown as Resource;

  beforeEach(() => {
    vi.clearAllMocks();
    mockFieldError.mockReturnValue('');
    mockConnections.mockReturnValue(loaded([{id: 'auth-1', name: 'Org Login'}]));
  });

  it('says the authentication step never stores authenticatedUser', () => {
    render(<ExtensionProperties variant="authentication" resource={authResource()} onChange={mockOnChange} />);

    expect(
      screen.getByText(
        /redirectUrl, authenticatedUser and null values is stored\. authenticatedUser signs the user in/,
      ),
    ).toBeInTheDocument();
  });

  it('lists only authentication endpoint connections', () => {
    render(
      <ExtensionProperties
        variant="authentication"
        resource={authResource({connectionId: 'auth-1'})}
        onChange={mockOnChange}
      />,
    );

    expect(mockUseConnectionInstances).toHaveBeenCalledWith('authentication-endpoint');
    expect(mockUseConnectionInstances).not.toHaveBeenCalledWith('http');
    expect(screen.getByText('Org Login')).toBeInTheDocument();
  });

  it('does not offer runtime data to send, which the server refuses on this step', () => {
    render(<ExtensionProperties variant="authentication" resource={authResource()} onChange={mockOnChange} />);

    expect(screen.queryByText('Runtime data to send')).not.toBeInTheDocument();
    expect(screen.getByText('Inputs to send')).toBeInTheDocument();
  });

  it('offers the two federated sign-in toggles that the extension step does not', () => {
    const {unmount} = render(
      <ExtensionProperties variant="authentication" resource={authResource()} onChange={mockOnChange} />,
    );

    expect(screen.getByText('Allow authentication without local user')).toBeInTheDocument();
    expect(screen.getByText('Allow registration with existing user')).toBeInTheDocument();
    unmount();

    render(<ExtensionProperties resource={createResource()} onChange={mockOnChange} />);
    expect(screen.queryByText('Allow authentication without local user')).not.toBeInTheDocument();
  });

  it('stores a toggle as a boolean property', async () => {
    const user = userEvent.setup();
    render(<ExtensionProperties variant="authentication" resource={authResource()} onChange={mockOnChange} />);

    await user.click(screen.getByRole('checkbox', {name: /allow authentication without local user/i}));

    expect(mockOnChange).toHaveBeenCalledWith(
      'data.properties.allowAuthenticationWithoutLocalUser',
      true,
      expect.anything(),
    );
  });

  it('tells the administrator to create an authentication endpoint connection when none exist', () => {
    mockConnections.mockReturnValue(loaded([]));

    render(<ExtensionProperties variant="authentication" resource={authResource()} onChange={mockOnChange} />);

    expect(screen.getByText(/No authentication endpoint connections exist/)).toBeInTheDocument();
  });

  it('adds the extension authentication step from the resource panel with only a connection id', () => {
    const template = (
      executors as {
        display?: {showOnResourcePanel?: boolean};
        data?: {action?: {executor?: {name?: string}}; properties?: object};
      }[]
    ).find((entry) => entry.data?.action?.executor?.name === 'ExtensionAuthenticationExecutor');

    expect(template?.display).toMatchObject({label: 'Authentication endpoint (Custom)', showOnResourcePanel: true});
    expect(template?.data?.properties).toEqual({connectionId: ''});
  });
});

describe('ExtensionProperties as the Identity Provider (Custom) step', () => {
  const mockOnChange = vi.fn();
  const federationResource = (properties: Record<string, unknown> = {}): Resource =>
    ({
      id: 'ext-fed-1',
      data: {action: {executor: {name: 'ExtensionFederationExecutor'}}, properties},
    }) as unknown as Resource;

  beforeEach(() => {
    vi.clearAllMocks();
    mockFieldError.mockReturnValue('');
    mockConnections.mockReturnValue(loaded([{id: 'idp-1', name: 'Partner IdP'}]));
  });

  it('lists only Identity Provider (Custom) connections', () => {
    render(
      <ExtensionProperties
        variant="federation"
        resource={federationResource({connectionId: 'idp-1'})}
        onChange={mockOnChange}
      />,
    );

    expect(mockUseConnectionInstances).toHaveBeenCalledWith('custom-identity-provider');
    expect(mockUseConnectionInstances).not.toHaveBeenCalledWith('http');
    expect(mockUseConnectionInstances).not.toHaveBeenCalledWith('authentication-endpoint');
    expect(screen.getByText('Partner IdP')).toBeInTheDocument();
  });

  it('offers the connection and the two sign-in toggles, and nothing for the call', () => {
    render(<ExtensionProperties variant="federation" resource={federationResource()} onChange={mockOnChange} />);

    expect(screen.getByText('Allow authentication without local user')).toBeInTheDocument();
    expect(screen.getByText('Allow registration with existing user')).toBeInTheDocument();
    expect(screen.queryByText('Inputs to send')).not.toBeInTheDocument();
    expect(screen.queryByText('Runtime data to send')).not.toBeInTheDocument();
    expect(screen.queryByText('Stored response fields')).not.toBeInTheDocument();
    expect(screen.queryByText('Max attempts')).not.toBeInTheDocument();
  });

  it('stores a toggle as a boolean property', async () => {
    const user = userEvent.setup();
    render(<ExtensionProperties variant="federation" resource={federationResource()} onChange={mockOnChange} />);

    await user.click(screen.getByRole('checkbox', {name: /allow registration with existing user/i}));

    expect(mockOnChange).toHaveBeenCalledWith(
      'data.properties.allowRegistrationWithExistingUser',
      true,
      expect.anything(),
    );
  });

  it('tells the administrator to create an Identity Provider (Custom) connection when none exist', () => {
    mockConnections.mockReturnValue(loaded([]));

    render(<ExtensionProperties variant="federation" resource={federationResource()} onChange={mockOnChange} />);

    expect(screen.getByText(/No Identity Provider \(Custom\) connections exist/)).toBeInTheDocument();
  });

  it('adds the step from the resource panel with a connection id and both toggles off', () => {
    const template = (
      executors as {
        display?: {label?: string; showOnResourcePanel?: boolean};
        data?: {action?: {executor?: {name?: string}}; properties?: object};
      }[]
    ).find((entry) => entry.data?.action?.executor?.name === 'ExtensionFederationExecutor');

    expect(template?.display).toMatchObject({label: 'Identity Provider (Custom)', showOnResourcePanel: true});
    expect(template?.data?.properties).toEqual({
      connectionId: '',
      allowAuthenticationWithoutLocalUser: false,
      allowRegistrationWithExistingUser: false,
    });
  });
});
