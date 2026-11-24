// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import userEvent from '@testing-library/user-event';
import type {CredentialResetLinkOption, CredentialResetSectionProps} from '@thunderid/components';
import {render, screen} from '@thunderid/test-utils';
import {FlowExecutionFailure} from '@thunderid/utils';
import {beforeEach, describe, it, expect, vi} from 'vitest';
import type {Agent, OAuthAgentConfig} from '../../../../models/agent';
import EditCredentialsSettings from '../EditCredentialsSettings';

const {mockMutateAsync, mockCan, mockSendReset, resetLink} = vi.hoisted(() => ({
  mockMutateAsync: vi.fn(),
  mockCan: vi.fn(),
  mockSendReset: vi.fn(),
  resetLink: {handle: 'agent-reset-flow', heldReason: ''},
}));

vi.mock('../../../../api/useUpdateAgentCredentials', () => ({default: () => ({mutateAsync: mockMutateAsync})}));
vi.mock('../../../../api/useSendAgentCredentialReset', () => ({default: () => ({mutateAsync: mockSendReset})}));
vi.mock('../../../../hooks/useAgentCredentialResetLink', () => ({
  default: (...args: unknown[]) => mockUseResetLink(...args),
}));

const mockUseResetLink = vi.fn<(...args: unknown[]) => typeof resetLink>(() => resetLink);
let lastLink: CredentialResetLinkOption | undefined;

vi.mock('@thunderid/contexts', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/contexts')>()),
  useCapabilitiesContext: () => ({can: mockCan}),
}));

// The shared section is tested in @thunderid/components. This stand-in exposes what the agent hands it.
vi.mock('@thunderid/components', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/components')>()),
  CredentialResetSection: ({fields, disabled, onReset, getErrorMessage, getResetLink}: CredentialResetSectionProps) => (
    <div data-testid="credential-reset" data-disabled={String(disabled)}>
      <button type="button" onClick={() => void onReset(fields[0], 'new-pass')}>
        reset
      </button>
      <span data-testid="reset-error">{getErrorMessage(new Error('boom'))}</span>
      {fields.map((field) => {
        const link = getResetLink?.(field);
        if (link) lastLink = link;
        return link ? (
          <button
            key={field.fieldName}
            type="button"
            data-testid={`link-${field.fieldName}`}
            data-label={link.label}
            data-message={link.message}
            data-warning={link.warning}
            data-held={link.heldReason}
            onClick={() => void link.onSend()}
          >
            {link.getErrorMessage(new Error('boom'))}
          </button>
        ) : null;
      })}
    </div>
  ),
}));

vi.mock('../ClientIdSection', () => ({default: () => <div data-testid="client-id" />}));
vi.mock('../ClientSecretSection', () => ({default: () => <div data-testid="client-secret" />}));
vi.mock('../CertificateSection', () => ({
  default: ({onCertificateChange}: {onCertificateChange: (cert: unknown) => void}) => (
    <button type="button" data-testid="certificate" onClick={() => onCertificateChange({type: 'jwks', value: '{}'})}>
      cert
    </button>
  ),
}));

describe('EditCredentialsSettings', () => {
  const mockAgent: Agent = {
    id: 'agent-1',
    ouId: 'ou-1',
    type: 'default',
    display: 'Test Agent',
    inboundAuthConfig: [{type: 'oauth2', config: {grantTypes: [], responseTypes: []} as OAuthAgentConfig}],
  };
  const mockOnFieldChange = vi.fn();
  const password = [{fieldName: 'password', label: 'Password'}];

  beforeEach(() => {
    vi.clearAllMocks();
    mockCan.mockReturnValue(true);
    mockMutateAsync.mockResolvedValue(undefined);
    mockSendReset.mockResolvedValue(undefined);
    resetLink.handle = 'agent-reset-flow';
    resetLink.heldReason = '';
  });

  describe('reset link', () => {
    const credentials = [
      {fieldName: 'password', label: 'Password'},
      {fieldName: 'pin', label: 'PIN'},
    ];
    const renderLinks = (props: {readOnly?: boolean} = {}) =>
      render(
        <EditCredentialsSettings
          agent={mockAgent}
          editedAgent={{}}
          onFieldChange={mockOnFieldChange}
          credentialFields={credentials}
          resetLinkFieldNames={['password']}
          {...props}
        />,
      );

    it('offers the owner a link for a text credential and sends it through the configured flow', async () => {
      const user = userEvent.setup();
      renderLinks();

      const link = screen.getByTestId('link-password');
      expect(link).toHaveAttribute('data-label', "Email the agent's owner a link to set a new password");
      expect(link).toHaveAttribute(
        'data-message',
        "The agent's owner will receive an email with a link to set a new password. The link never goes to the agent.",
      );
      expect(link.getAttribute('data-warning')).toMatch(
        /^Password stops working .* until the owner sets a new value from the link and gives it to the agent\.$/,
      );
      expect(link).toHaveTextContent('Could not send the reset link. Please try again.');
      expect(screen.queryByTestId('link-pin')).not.toBeInTheDocument();

      await user.click(link);

      expect(mockSendReset).toHaveBeenCalledWith({
        agentId: 'agent-1',
        credential: 'password',
        label: 'Password',
        handle: 'agent-reset-flow',
      });
    });

    it.each([
      {code: 'AGT-1073', message: /owner has no email address the reset link can go to/},
      {code: 'AGT-1074', message: /owner is suspended or their account has expired/},
      {code: 'AGT-1075', message: /external owner has not verified their email address/},
      {code: 'AGT-1063', message: /deployed from the control plane/},
      {code: 'FET-1146', message: 'The email provider could not deliver the email. Try again later.'},
      {code: 'FET-1114', message: 'This agent is suspended. Unsuspend the agent and try again.'},
    ])('explains a refused send with the agent message for $code', ({code, message}) => {
      render(
        <EditCredentialsSettings
          agent={mockAgent}
          editedAgent={{}}
          onFieldChange={mockOnFieldChange}
          credentialFields={credentials}
          resetLinkFieldNames={['password']}
        />,
      );
      expect(lastLink?.getErrorMessage(new FlowExecutionFailure({code}, 'refused'))).toMatch(message);
    });

    it('checks the owner chosen on the page against the saved one', () => {
      const owner = {id: 'owner-2', idType: 'uuid' as const, isLocal: true};
      render(<EditCredentialsSettings agent={mockAgent} editedAgent={{owner}} onFieldChange={mockOnFieldChange} />);

      expect(mockUseResetLink).toHaveBeenCalledWith(mockAgent, owner);
    });

    it('passes on why the link is held', () => {
      resetLink.heldReason = 'Unsuspend the agent to send a reset link.';
      renderLinks();

      expect(screen.getByTestId('link-password')).toHaveAttribute(
        'data-held',
        'Unsuspend the agent to send a reset link.',
      );
    });

    it.each([
      {name: 'no flow is configured', setUp: () => (resetLink.handle = ''), props: {}},
      {name: 'the agent is read-only', setUp: () => undefined, props: {readOnly: true}},
    ])('offers no link when $name', ({setUp, props}) => {
      setUp();
      renderLinks(props);

      expect(screen.queryByTestId('link-password')).not.toBeInTheDocument();
    });
  });

  it('renders all sections', () => {
    render(
      <EditCredentialsSettings
        agent={mockAgent}
        editedAgent={{}}
        oauth2Config={{grantTypes: [], responseTypes: []}}
        onFieldChange={mockOnFieldChange}
      />,
    );

    expect(screen.getByTestId('client-id')).toBeInTheDocument();
    expect(screen.getByTestId('client-secret')).toBeInTheDocument();
    expect(screen.getByTestId('certificate')).toBeInTheDocument();
  });

  it('merges certificate updates into inboundAuthConfig on field change', async () => {
    const user = userEvent.setup();
    render(
      <EditCredentialsSettings
        agent={mockAgent}
        editedAgent={{}}
        oauth2Config={{grantTypes: [], responseTypes: []}}
        onFieldChange={mockOnFieldChange}
      />,
    );

    await user.click(screen.getByTestId('certificate'));

    expect(mockOnFieldChange).toHaveBeenCalledWith(
      'inboundAuthConfig',
      expect.arrayContaining([
        expect.objectContaining({
          type: 'oauth2',
          config: expect.objectContaining({
            certificate: {type: 'jwks', value: '{}'},
          }) as Record<string, unknown>,
        }),
      ]),
    );
  });

  it('shows the credential reset when the agent type declares a credential', () => {
    render(
      <EditCredentialsSettings
        agent={mockAgent}
        editedAgent={{}}
        oauth2Config={{grantTypes: [], responseTypes: []}}
        onFieldChange={mockOnFieldChange}
        credentialFields={password}
      />,
    );

    expect(screen.getByTestId('credential-reset')).toBeInTheDocument();
  });

  it('resets the credential of this agent through the agent update call', async () => {
    const user = userEvent.setup();
    render(
      <EditCredentialsSettings
        agent={mockAgent}
        editedAgent={{}}
        onFieldChange={mockOnFieldChange}
        credentialFields={password}
      />,
    );

    await user.click(screen.getByRole('button', {name: 'reset'}));

    expect(mockMutateAsync).toHaveBeenCalledWith({agentId: 'agent-1', data: {credentials: {password: 'new-pass'}}});
  });

  it('shows the agent catalog message for a failed reset', () => {
    render(
      <EditCredentialsSettings
        agent={mockAgent}
        editedAgent={{}}
        onFieldChange={mockOnFieldChange}
        credentialFields={password}
      />,
    );

    expect(screen.getByTestId('reset-error')).toHaveTextContent('Failed to update credentials. Please try again.');
  });

  it('turns the reset off when read-only', () => {
    render(
      <EditCredentialsSettings
        agent={mockAgent}
        readOnly
        editedAgent={{}}
        onFieldChange={mockOnFieldChange}
        credentialFields={password}
      />,
    );

    expect(screen.getByTestId('credential-reset')).toHaveAttribute('data-disabled', 'true');
  });

  it('leaves the reset on when not read-only', () => {
    render(
      <EditCredentialsSettings
        agent={mockAgent}
        editedAgent={{}}
        onFieldChange={mockOnFieldChange}
        credentialFields={password}
      />,
    );

    expect(screen.getByTestId('credential-reset')).toHaveAttribute('data-disabled', 'false');
  });

  it('does not offer the administrator reset or secret regeneration for a personal agent', () => {
    render(
      <EditCredentialsSettings
        agent={{...mockAgent, kind: 'personal-assistant'}}
        editedAgent={{}}
        oauth2Config={{grantTypes: [], responseTypes: []}}
        onFieldChange={mockOnFieldChange}
        credentialFields={password}
      />,
    );

    expect(screen.queryByTestId('credential-reset')).not.toBeInTheDocument();
    expect(screen.queryByTestId('client-secret')).not.toBeInTheDocument();
    expect(screen.getByTestId('client-id')).toBeInTheDocument();
    expect(screen.getByTestId('certificate')).toBeInTheDocument();
  });

  it('shows only the reset for an agent with no OAuth configuration', () => {
    render(
      <EditCredentialsSettings
        agent={{...mockAgent, inboundAuthConfig: []}}
        editedAgent={{}}
        onFieldChange={mockOnFieldChange}
        credentialFields={password}
      />,
    );

    expect(screen.getByTestId('credential-reset')).toBeInTheDocument();
    expect(screen.queryByTestId('client-id')).not.toBeInTheDocument();
    expect(screen.queryByTestId('certificate')).not.toBeInTheDocument();
  });
});
