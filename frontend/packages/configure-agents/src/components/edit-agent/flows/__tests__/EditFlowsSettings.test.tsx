// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {render, screen} from '@testing-library/react';
import {describe, it, expect, vi} from 'vitest';
import type {Agent} from '../../../../models/agent';
import EditFlowsSettings from '../EditFlowsSettings';

vi.mock('@thunderid/configure-applications', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/configure-applications')>()),
  AuthenticationFlowSection: ({readOnly = false}: {readOnly?: boolean}) => (
    <div data-testid="auth-flow" data-readonly={String(readOnly)} />
  ),
  RegistrationFlowSection: ({readOnly = false}: {readOnly?: boolean}) => (
    <div data-testid="registration-flow" data-readonly={String(readOnly)} />
  ),
  DeviceGrantFlowSection: ({
    deviceGrantFlowQueryError = undefined,
    onRetryDeviceGrantFlowQuery = undefined,
  }: {
    deviceGrantFlowQueryError?: Error | null;
    onRetryDeviceGrantFlowQuery?: () => void;
  }) => (
    <div
      data-testid="device-grant-flow"
      data-query-error={deviceGrantFlowQueryError?.message ?? ''}
      data-has-retry={String(Boolean(onRetryDeviceGrantFlowQuery))}
    />
  ),
  CibaFlowSection: ({readOnly = false}: {readOnly?: boolean}) => (
    <div data-testid="ciba-flow" data-readonly={String(readOnly)} />
  ),
  // Mocked so the absence assertions below fail if the section is ever wired back in.
  RecoveryFlowSection: ({readOnly = false}: {readOnly?: boolean}) => (
    <div data-testid="recovery-flow" data-readonly={String(readOnly)} />
  ),
}));

describe('EditFlowsSettings', () => {
  const mockOnFieldChange = vi.fn();
  const baseAgent: Agent = {id: 'agent-1', ouId: 'ou-1', type: 'default', display: 'Test Agent'};

  it('renders the authentication and registration flow sections', () => {
    render(
      <EditFlowsSettings
        agent={baseAgent}
        editedAgent={{}}
        oauth2Config={{grantTypes: ['authorization_code'], responseTypes: ['code']}}
        onFieldChange={mockOnFieldChange}
      />,
    );

    expect(screen.getByTestId('auth-flow')).toBeInTheDocument();
    expect(screen.getByTestId('registration-flow')).toBeInTheDocument();
    expect(screen.getByTestId('device-grant-flow')).toBeInTheDocument();
    expect(screen.getByTestId('ciba-flow')).toBeInTheDocument();
  });

  it('passes the Device Grant flow query error and retry handler to its section', () => {
    const retry = vi.fn();
    render(
      <EditFlowsSettings
        agent={baseAgent}
        editedAgent={{}}
        oauth2Config={{grantTypes: ['urn:ietf:params:oauth:grant-type:device_code'], responseTypes: []}}
        onFieldChange={mockOnFieldChange}
        deviceGrantFlowQueryError={new Error('Could not load flows')}
        onRetryDeviceGrantFlowQuery={retry}
      />,
    );

    expect(screen.getByTestId('device-grant-flow')).toHaveAttribute('data-query-error', 'Could not load flows');
    expect(screen.getByTestId('device-grant-flow')).toHaveAttribute('data-has-retry', 'true');
  });

  it('never renders the recovery flow section, since the agent API does not persist it', () => {
    render(
      <EditFlowsSettings
        agent={baseAgent}
        editedAgent={{}}
        oauth2Config={{grantTypes: ['authorization_code'], responseTypes: ['code']}}
        onFieldChange={mockOnFieldChange}
      />,
    );

    expect(screen.queryByTestId('recovery-flow')).not.toBeInTheDocument();
  });

  it('keeps the recovery flow section hidden when Delegated mode is off', () => {
    render(
      <EditFlowsSettings
        agent={baseAgent}
        editedAgent={{}}
        oauth2Config={{grantTypes: ['client_credentials'], responseTypes: []}}
        onFieldChange={mockOnFieldChange}
      />,
    );

    expect(screen.queryByTestId('recovery-flow')).not.toBeInTheDocument();
  });

  it('keeps flows editable and hides the lock notice when Delegated mode is on', () => {
    render(
      <EditFlowsSettings
        agent={baseAgent}
        editedAgent={{}}
        oauth2Config={{grantTypes: ['authorization_code'], responseTypes: ['code']}}
        onFieldChange={mockOnFieldChange}
      />,
    );

    expect(screen.getByTestId('auth-flow')).toHaveAttribute('data-readonly', 'false');
    expect(screen.getByTestId('ciba-flow')).toHaveAttribute('data-readonly', 'false');
    expect(screen.queryByText(/These settings are frozen for this agent/)).not.toBeInTheDocument();
  });

  it('keeps flows editable when the agent signs users in through CIBA alone', () => {
    render(
      <EditFlowsSettings
        agent={baseAgent}
        editedAgent={{}}
        oauth2Config={{grantTypes: ['client_credentials', 'urn:openid:params:grant-type:ciba'], responseTypes: []}}
        onFieldChange={mockOnFieldChange}
      />,
    );

    expect(screen.getByTestId('auth-flow')).toHaveAttribute('data-readonly', 'false');
    expect(screen.getByTestId('ciba-flow')).toHaveAttribute('data-readonly', 'false');
    expect(screen.queryByText(/These settings are frozen for this agent/)).not.toBeInTheDocument();
    expect(screen.queryByText(/Sign-in flows apply only/)).not.toBeInTheDocument();
  });

  // Token exchange cannot start a flow and a JWT bearer agent never signs a user in here, so either
  // grant turns Delegated mode on without making the sign-in flows apply.
  it.each([
    ['token exchange', 'urn:ietf:params:oauth:grant-type:token-exchange'],
    ['JWT bearer', 'urn:ietf:params:oauth:grant-type:jwt-bearer'],
  ])('should lock the flows, naming the sign-in grants, for an agent delegated through %s alone', (_name, grant) => {
    render(
      <EditFlowsSettings
        agent={baseAgent}
        editedAgent={{}}
        oauth2Config={{grantTypes: ['client_credentials', grant], responseTypes: []}}
        onFieldChange={mockOnFieldChange}
      />,
    );

    expect(screen.getByTestId('auth-flow')).toHaveAttribute('data-readonly', 'true');
    expect(screen.getByTestId('registration-flow')).toHaveAttribute('data-readonly', 'true');
    expect(screen.getByTestId('ciba-flow')).toHaveAttribute('data-readonly', 'true');
    expect(
      screen.getByText(
        'Sign-in flows apply only when this agent signs users in with the authorization code or CIBA grant type.',
      ),
    ).toBeInTheDocument();
    expect(screen.queryByText(/These settings are frozen for this agent/)).not.toBeInTheDocument();
  });

  it('forces the flow sections read-only and shows the lock notice when Delegated mode is off', () => {
    render(
      <EditFlowsSettings
        agent={baseAgent}
        editedAgent={{}}
        oauth2Config={{grantTypes: ['client_credentials'], responseTypes: []}}
        onFieldChange={mockOnFieldChange}
      />,
    );

    expect(screen.getByTestId('auth-flow')).toHaveAttribute('data-readonly', 'true');
    expect(screen.getByTestId('registration-flow')).toHaveAttribute('data-readonly', 'true');
    expect(screen.getByTestId('ciba-flow')).toHaveAttribute('data-readonly', 'true');
    expect(screen.getByText(/These settings are frozen for this agent/)).toBeInTheDocument();
    expect(screen.queryByText(/Sign-in flows apply only/)).not.toBeInTheDocument();
  });

  it('stays read-only when the agent is already read-only, even with Delegated mode on', () => {
    render(
      <EditFlowsSettings
        agent={baseAgent}
        readOnly
        editedAgent={{}}
        oauth2Config={{grantTypes: ['authorization_code'], responseTypes: ['code']}}
        onFieldChange={mockOnFieldChange}
      />,
    );

    expect(screen.getByTestId('auth-flow')).toHaveAttribute('data-readonly', 'true');
    expect(screen.getByTestId('ciba-flow')).toHaveAttribute('data-readonly', 'true');
  });
});
