// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {render, screen} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {describe, it, expect, vi, beforeEach} from 'vitest';
import FlowTypeContext from '../../../../../context/FlowTypeContext';
import {FlowType} from '../../../../../models/flows';
import type {Resource} from '../../../../../models/resources';
import InviteProperties from '../InviteProperties';

vi.mock('react-i18next', async (importOriginal) => ({
  ...(await importOriginal<typeof import('react-i18next')>()),
  useTranslation: () => ({
    t: (key: string) => {
      const translations: Record<string, string> = {
        'flows:core.executions.invite.description': 'Configure the Invite step behavior.',
        'flows:core.executions.invite.mode.label': 'Mode',
        'flows:core.executions.invite.mode.placeholder': 'Select an action mode',
        'flows:core.executions.invite.mode.generate': 'Generate Invite',
        'flows:core.executions.invite.mode.verify': 'Verify Invite',
        'flows:core.executions.invite.exposeInviteLink.label': 'Include the invite link in the flow response',
        'flows:core.executions.invite.exposeInviteLink.warning': 'Anyone with the link can continue the flow.',
      };
      return translations[key] ?? key;
    },
  }),
}));

describe('InviteProperties', () => {
  const mockOnChange = vi.fn();

  beforeEach(() => {
    mockOnChange.mockClear();
  });

  const renderInFlow = (resource: Resource, flowType: FlowType): void => {
    render(
      <FlowTypeContext.Provider value={flowType}>
        <InviteProperties resource={resource} onChange={mockOnChange} />
      </FlowTypeContext.Provider>,
    );
  };

  it('should render the description and mode label', () => {
    const resource = {data: {action: {executor: {mode: 'generate'}}}} as unknown as Resource;

    render(<InviteProperties resource={resource} onChange={mockOnChange} />);

    expect(screen.getByText('Configure the Invite step behavior.')).toBeInTheDocument();
    expect(screen.getByText('Mode')).toBeInTheDocument();
  });

  it('should display placeholder when no mode is selected', () => {
    const resource = {data: {action: {executor: {}}}} as unknown as Resource;

    render(<InviteProperties resource={resource} onChange={mockOnChange} />);

    expect(screen.getByRole('combobox')).toHaveTextContent('Select an action mode');
  });

  it('should call onChange with the existing display block preserved when a new mode is selected', async () => {
    const user = userEvent.setup();
    const resource = {
      data: {
        action: {executor: {mode: 'generate'}},
        display: {label: 'Generate Invite', extra: 'kept'},
      },
    } as unknown as Resource;

    render(<InviteProperties resource={resource} onChange={mockOnChange} />);

    await user.click(screen.getByRole('combobox'));
    await user.click(screen.getByText('Verify Invite'));

    expect(mockOnChange).toHaveBeenCalledWith(
      'data',
      expect.objectContaining({
        display: {label: 'Verify Invite', extra: 'kept'},
      }),
      resource,
    );
  });

  it('should default the display block when the node carries none', async () => {
    const user = userEvent.setup();
    const resource = {data: {action: {executor: {mode: 'generate'}}}} as unknown as Resource;

    render(<InviteProperties resource={resource} onChange={mockOnChange} />);

    await user.click(screen.getByRole('combobox'));
    await user.click(screen.getByText('Verify Invite'));

    expect(mockOnChange).toHaveBeenCalledWith(
      'data',
      expect.objectContaining({
        display: {label: 'Verify Invite'},
      }),
      resource,
    );
  });
  it('should create the executor when the node has an action without one', async () => {
    const user = userEvent.setup();
    const resource = {data: {action: {}}} as unknown as Resource;

    render(<InviteProperties resource={resource} onChange={mockOnChange} />);

    await user.click(screen.getByRole('combobox'));
    await user.click(screen.getByText('Generate Invite'));

    expect(mockOnChange).toHaveBeenCalledWith(
      'data',
      expect.objectContaining({action: {executor: {mode: 'generate'}}, display: {label: 'Generate Invite'}}),
      resource,
    );
  });

  it('should offer the expose invite link checkbox in generate mode, unchecked by default', () => {
    const resource = {data: {action: {executor: {mode: 'generate'}}}} as unknown as Resource;

    renderInFlow(resource, FlowType.REGISTRATION);

    expect(screen.getByRole('checkbox', {name: 'Include the invite link in the flow response'})).not.toBeChecked();
  });

  it('should not warn about the link while the checkbox is unchecked', () => {
    const resource = {data: {action: {executor: {mode: 'generate'}}}} as unknown as Resource;

    renderInFlow(resource, FlowType.REGISTRATION);

    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  });

  it('should warn that anyone with the link can continue the flow while the checkbox is checked', () => {
    const resource = {
      data: {action: {executor: {mode: 'generate'}}, properties: {exposeInviteLink: true}},
    } as unknown as Resource;

    renderInFlow(resource, FlowType.REGISTRATION);

    expect(screen.getByRole('alert')).toHaveTextContent('Anyone with the link can continue the flow.');
  });

  it('should set exposeInviteLink when the checkbox is checked', async () => {
    const user = userEvent.setup();
    const resource = {data: {action: {executor: {mode: 'generate'}}}} as unknown as Resource;

    renderInFlow(resource, FlowType.REGISTRATION);

    await user.click(screen.getByRole('checkbox', {name: 'Include the invite link in the flow response'}));

    expect(mockOnChange).toHaveBeenCalledWith('data.properties.exposeInviteLink', true, resource);
  });

  it('should clear exposeInviteLink when the checked checkbox is unchecked', async () => {
    const user = userEvent.setup();
    const resource = {
      data: {action: {executor: {mode: 'generate'}}, properties: {exposeInviteLink: true}},
    } as unknown as Resource;

    renderInFlow(resource, FlowType.REGISTRATION);

    const checkbox = screen.getByRole('checkbox', {name: 'Include the invite link in the flow response'});
    expect(checkbox).toBeChecked();
    await user.click(checkbox);

    expect(mockOnChange).toHaveBeenCalledWith('data.properties.exposeInviteLink', false, resource);
  });

  it('should not offer the checkbox in verify mode when it is off', () => {
    const resource = {data: {action: {executor: {mode: 'verify'}}}} as unknown as Resource;

    renderInFlow(resource, FlowType.REGISTRATION);

    expect(screen.queryByRole('checkbox')).not.toBeInTheDocument();
  });

  it('should keep the checkbox in verify mode while it is on, so it can be turned off', () => {
    const resource = {
      data: {action: {executor: {mode: 'verify'}}, properties: {exposeInviteLink: true}},
    } as unknown as Resource;

    renderInFlow(resource, FlowType.REGISTRATION);

    expect(screen.getByRole('checkbox', {name: 'Include the invite link in the flow response'})).toBeChecked();
  });

  it.each([
    FlowType.USER_ONBOARDING,
    FlowType.INVITATION,
    FlowType.RECOVERY,
    FlowType.AUTHENTICATION,
    FlowType.ADMIN_INITIATED,
    FlowType.SELF,
  ])('should not offer the checkbox in a %s flow, which ignores the property', (flowType) => {
    const resource = {
      data: {action: {executor: {mode: 'generate'}}, properties: {exposeInviteLink: true}},
    } as unknown as Resource;

    renderInFlow(resource, flowType);

    expect(screen.queryByRole('checkbox')).not.toBeInTheDocument();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  });

  it('should not offer the checkbox outside the flow builder, where the flow type is unknown', () => {
    const resource = {data: {action: {executor: {mode: 'generate'}}}} as unknown as Resource;

    render(<InviteProperties resource={resource} onChange={mockOnChange} />);

    expect(screen.queryByRole('checkbox')).not.toBeInTheDocument();
  });

  it('should offer the checkbox in a registration flow', () => {
    const resource = {data: {action: {executor: {mode: 'generate'}}}} as unknown as Resource;

    renderInFlow(resource, FlowType.REGISTRATION);

    expect(screen.getByRole('checkbox', {name: 'Include the invite link in the flow response'})).toBeInTheDocument();
  });
});
