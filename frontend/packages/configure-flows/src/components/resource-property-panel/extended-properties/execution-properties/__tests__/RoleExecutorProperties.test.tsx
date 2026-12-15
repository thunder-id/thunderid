// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {fireEvent, render as renderInBuilder, screen, within} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type {ReactElement, ReactNode} from 'react';
import {beforeEach, describe, expect, it, vi} from 'vitest';
import FlowTypeContext from '../../../../../context/FlowTypeContext';
import type {FlowType} from '../../../../../models/flows';
import type {Resource} from '../../../../../models/resources';
import RoleExecutorProperties from '../RoleExecutorProperties';

interface MockRolesQuery {
  data: {id: string; name: string; ouId: string}[] | undefined;
  error: Error | null;
  isLoading: boolean;
  isSuccess: boolean;
  refetch: ReturnType<typeof vi.fn>;
}

const {mockRolesQuery} = vi.hoisted(() => ({
  mockRolesQuery: {current: undefined as unknown as MockRolesQuery},
}));

vi.mock('../../../../../api/useGetAllRoles', () => ({
  default: () => mockRolesQuery.current,
}));

vi.mock('react-i18next', async (importOriginal) => ({
  ...(await importOriginal<typeof import('react-i18next')>()),
  useTranslation: () => ({
    t: (key: string, defaultValue?: unknown, options?: {id?: string}) =>
      (typeof defaultValue === 'string' ? defaultValue : key).replace('{{id}}', options?.id ?? ''),
  }),
}));

let builderFlowType: FlowType | undefined;

/**
 * Renders inside the flow builder's flow type, which it knows for an unsaved draft too.
 */
function render(ui: ReactElement): ReturnType<typeof renderInBuilder> {
  return renderInBuilder(ui, {
    wrapper: ({children}: {children: ReactNode}) => (
      <FlowTypeContext.Provider value={builderFlowType}>{children}</FlowTypeContext.Provider>
    ),
  });
}

function inFlowOfType(flowType?: string): void {
  builderFlowType = flowType as FlowType | undefined;
}

/**
 * Opens the mode selector and returns the modes it offers.
 */
function offeredModes(): string[] {
  fireEvent.mouseDown(document.getElementById('role-executor-mode-select')!);

  return within(screen.getByRole('listbox'))
    .getAllByRole('option')
    .filter((option) => option.getAttribute('aria-disabled') !== 'true')
    .map((option) => option.textContent ?? '');
}

function makeResource(mode?: string, properties?: Record<string, unknown>): Resource {
  return {
    data: {
      action: {
        executor: {name: 'RoleExecutor', ...(mode ? {mode} : {})},
        type: 'EXECUTOR',
      },
      display: {label: 'Role Executor'},
      ...(properties ? {properties} : {}),
    },
    id: 'role_executor',
  } as unknown as Resource;
}

const INVITATION_MODES = ['Select Roles', 'Assign Roles'];

/**
 * The names on the chips of the selected roles.
 */
function selectedRoles(): string[] {
  return Array.from(document.querySelectorAll('.MuiChip-label')).map((chip) => chip.textContent ?? '');
}

describe('RoleExecutorProperties', () => {
  const mockOnChange = vi.fn();

  beforeEach(() => {
    vi.clearAllMocks();
    inFlowOfType('ADMINISTRATION');
    mockRolesQuery.current = {
      data: [
        {id: 'role-1', name: 'Administrator', ouId: 'ou-1'},
        {id: 'role-2', name: 'Auditor', ouId: 'ou-1'},
      ],
      error: null,
      isLoading: false,
      isSuccess: true,
      refetch: vi.fn(),
    };
  });

  it('should offer only selecting and assigning roles in an invitation flow', () => {
    inFlowOfType('INVITATION');
    render(<RoleExecutorProperties resource={makeResource()} onChange={mockOnChange} />);

    expect(offeredModes()).toEqual(INVITATION_MODES);
  });

  // Selecting and assigning roles runs only in an invitation flow; the server refuses them elsewhere.
  it('should keep a mode already on the node listed in another flow type, so it can be changed', () => {
    render(<RoleExecutorProperties resource={makeResource('role_selection')} onChange={mockOnChange} />);

    expect(offeredModes()).toEqual(['Select Roles']);
  });

  it('should offer every mode until the flow loads', () => {
    inFlowOfType(undefined);
    render(<RoleExecutorProperties resource={makeResource()} onChange={mockOnChange} />);

    expect(offeredModes()).toEqual(INVITATION_MODES);
  });

  it('should say the mode must match the access change validator only outside an invitation flow', () => {
    const {unmount} = render(<RoleExecutorProperties resource={makeResource()} onChange={mockOnChange} />);
    expect(screen.getByText(/must match the mode of the access change validator/i)).toBeInTheDocument();
    unmount();

    inFlowOfType('INVITATION');
    render(<RoleExecutorProperties resource={makeResource()} onChange={mockOnChange} />);
    expect(screen.queryByText(/must match the mode of the access change validator/i)).not.toBeInTheDocument();
  });

  it('should take the roles to assign only in Select Roles mode', () => {
    inFlowOfType('INVITATION');
    const {unmount} = render(
      <RoleExecutorProperties resource={makeResource('role_assignment')} onChange={mockOnChange} />,
    );
    expect(screen.queryByLabelText('Roles')).not.toBeInTheDocument();
    unmount();

    render(
      <RoleExecutorProperties
        resource={makeResource('role_selection', {roles: 'role-1 role-2'})}
        onChange={mockOnChange}
      />,
    );
    expect(selectedRoles()).toEqual(['Administrator', 'Auditor']);
  });

  // A sign-up flow has no admin to pick roles, so it can only assign the ones the node names.
  it('should offer only assigning roles in a sign-up flow', () => {
    inFlowOfType('REGISTRATION');
    render(<RoleExecutorProperties resource={makeResource()} onChange={mockOnChange} />);

    expect(offeredModes()).toEqual(['Assign Roles']);
  });

  it('should take the roles to assign in Assign Roles mode in a sign-up flow', () => {
    inFlowOfType('REGISTRATION');
    render(
      <RoleExecutorProperties resource={makeResource('role_assignment', {roles: 'role-1'})} onChange={mockOnChange} />,
    );

    expect(selectedRoles()).toEqual(['Administrator']);
    expect(screen.getByText(/assigned to the new user/i)).toBeInTheDocument();
    expect(screen.queryByText(/must match the mode of the access change validator/i)).not.toBeInTheDocument();
  });

  it('should store the roles picked by name as their IDs, separated by spaces', async () => {
    const user = userEvent.setup();
    inFlowOfType('REGISTRATION');
    const resource = makeResource('role_assignment', {roles: 'role-1'});
    render(<RoleExecutorProperties resource={resource} onChange={mockOnChange} />);

    await user.click(screen.getByLabelText('Roles'));
    await user.click(screen.getByRole('option', {name: 'Auditor'}));

    expect(mockOnChange).toHaveBeenCalledWith('data.properties.roles', 'role-1 role-2', resource);
  });

  it('should mark a stored role that no longer exists as unavailable', () => {
    inFlowOfType('REGISTRATION');
    render(
      <RoleExecutorProperties resource={makeResource('role_assignment', {roles: 'deleted'})} onChange={mockOnChange} />,
    );

    expect(selectedRoles()).toEqual(['Unavailable: deleted']);
  });

  it('should keep a stored value that matches no role when another role is picked', async () => {
    const user = userEvent.setup();
    inFlowOfType('REGISTRATION');
    const resource = makeResource('role_assignment', {roles: '{{ctx(selectedRoles)}}'});
    render(<RoleExecutorProperties resource={resource} onChange={mockOnChange} />);

    expect(selectedRoles()).toEqual(['Unavailable: {{ctx(selectedRoles)}}']);

    await user.click(screen.getByLabelText('Roles'));
    await user.click(screen.getByRole('option', {name: 'Auditor'}));

    expect(mockOnChange).toHaveBeenCalledWith('data.properties.roles', '{{ctx(selectedRoles)}} role-2', resource);
  });

  it('should show roles bound to a flow variable as the variable, not as an unavailable role', () => {
    inFlowOfType('REGISTRATION');
    render(
      <RoleExecutorProperties
        resource={makeResource('role_assignment', {roles: '{{var(signupRoles)}}'})}
        onChange={mockOnChange}
      />,
    );

    expect(screen.getByTestId('variable-binding-value-roles')).toHaveTextContent('signupRoles');
    expect(selectedRoles()).toEqual([]);
  });

  it('should say when no roles exist', () => {
    inFlowOfType('REGISTRATION');
    mockRolesQuery.current = {...mockRolesQuery.current, data: []};
    render(<RoleExecutorProperties resource={makeResource('role_assignment')} onChange={mockOnChange} />);

    expect(screen.getByText('No roles exist. Create one, then select it here.')).toBeInTheDocument();
  });

  it('should offer a retry when the roles fail to load', async () => {
    const user = userEvent.setup();
    inFlowOfType('REGISTRATION');
    mockRolesQuery.current = {
      ...mockRolesQuery.current,
      data: undefined,
      error: new Error('boom'),
      isSuccess: false,
    };
    render(<RoleExecutorProperties resource={makeResource('role_assignment')} onChange={mockOnChange} />);

    await user.click(screen.getByRole('button', {name: /retry|refresh/i}));

    expect(mockRolesQuery.current.refetch).toHaveBeenCalled();
  });
});
