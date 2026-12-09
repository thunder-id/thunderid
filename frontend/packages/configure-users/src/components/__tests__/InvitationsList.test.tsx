// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {CapabilitiesProvider} from '@thunderid/contexts';
import {render, screen, userEvent, waitFor, within} from '@thunderid/test-utils';
import type * as OxygenUI from '@wso2/oxygen-ui';
import type {DataGrid} from '@wso2/oxygen-ui';
import type React from 'react';
import {describe, it, expect, vi, beforeEach} from 'vitest';
import type {Invitation} from '../../models/invitations';
import InvitationsList from '../InvitationsList';

interface MockDataGridProps {
  rows?: Invitation[];
  columns?: DataGrid.GridColDef<Invitation>[];
  getRowId?: (row: Invitation) => string;
}

vi.mock('@wso2/oxygen-ui', async () => {
  const actual = await vi.importActual<typeof OxygenUI>('@wso2/oxygen-ui');
  return {
    ...actual,
    ListingTable: {
      ...actual.ListingTable,
      Provider: ({children}: {children: React.ReactNode}): React.ReactElement => children as React.ReactElement,
      Container: ({children}: {children: React.ReactNode}): React.ReactElement => children as React.ReactElement,
      DataGrid: ({rows = [], columns = [], getRowId = undefined}: MockDataGridProps) => (
        <div data-testid="data-grid">
          {rows.map((row) => (
            <div key={getRowId ? getRowId(row) : row.id} data-testid={`row-${row.id}`}>
              {columns.map((column) => (
                <div key={column.field}>
                  {column.renderCell?.({
                    row,
                    value: undefined,
                    tabIndex: -1,
                  } as unknown as DataGrid.GridRenderCellParams<Invitation>)}
                </div>
              ))}
            </div>
          ))}
        </div>
      ),
    },
  };
});

const mockUseGetInvitations = vi.fn();
vi.mock('../../api/useGetInvitations', () => ({
  default: (params: unknown, enabled?: boolean): unknown => mockUseGetInvitations(params, enabled),
}));
vi.mock('../../api/useGetOrganizationUnitHandle', () => ({
  default: (ouId?: string) => ({data: ouId === 'ou-1' ? 'customers' : undefined}),
}));
vi.mock('../../api/useGetUser', () => ({
  default: (userId?: string) => ({data: userId === 'admin-1' ? {id: 'admin-1', display: 'Priya Sen'} : undefined}),
}));
vi.mock('../ResendInvitationDialog', () => ({
  default: ({invitation}: {invitation: Invitation | null}) =>
    invitation ? <div data-testid="resend-dialog">{invitation.id}</div> : null,
}));
vi.mock('../RevokeInvitationDialog', () => ({
  default: ({invitation}: {invitation: Invitation | null}) =>
    invitation ? <div data-testid="revoke-dialog">{invitation.id}</div> : null,
}));

const base: Omit<Invitation, 'id' | 'status'> = {
  ouId: 'ou-1',
  contact: {attribute: 'email', value: 'alex@example.com', channel: 'EMAIL'},
  properties: {flowType: 'USER_ONBOARDING', invitedById: 'admin-1', invitedByType: 'user'},
  sentAt: '2026-11-30T09:12:00Z',
  expiresAt: '2026-12-07T09:12:00Z',
  resendCount: 0,
};

const invitations: Invitation[] = [
  {...base, id: 'pending', status: 'PENDING'},
  {...base, id: 'lapsed', status: 'EXPIRED'},
  {...base, id: 'replaced', status: 'EXPIRED', closedAt: '2026-12-01T09:00:00Z'},
  {
    ...base,
    id: 'accepted',
    status: 'ACCEPTED',
    closedAt: '2026-12-01T09:00:00Z',
    properties: {...base.properties, acceptedUserId: 'u-1'},
  },
  {...base, id: 'shared', status: 'REVOKED', contact: {attribute: '', value: '', channel: ''}},
];

const canAll = {can: () => true, isLoading: false};
const viewOnly = {can: (_resource: string, action = 'view') => action === 'view', isLoading: false};

function renderList(capabilities = canAll, ouId: string | undefined = undefined) {
  return render(
    <CapabilitiesProvider capabilities={capabilities}>
      <InvitationsList ouId={ouId} />
    </CapabilitiesProvider>,
  );
}

describe('InvitationsList', () => {
  beforeEach(() => {
    mockUseGetInvitations.mockReset();
    mockUseGetInvitations.mockReturnValue({
      data: {totalResults: invitations.length, startIndex: 1, count: invitations.length, invitations},
      isLoading: false,
      error: null,
      refetch: vi.fn(),
    });
  });

  it('shows each invitation with its unit, inviter and status', () => {
    renderList();

    const row = screen.getByTestId('row-pending');
    expect(row).toHaveTextContent('alex@example.com');
    expect(row).toHaveTextContent('customers');
    expect(row).toHaveTextContent('Priya Sen');
    expect(row).toHaveTextContent('Pending');
    expect(screen.getByTestId('row-shared')).toHaveTextContent('Shared link');
  });

  it('offers resend and revoke only on invitations that are still open', () => {
    renderList();

    for (const id of ['pending', 'lapsed']) {
      expect(within(screen.getByTestId(`row-${id}`)).getByRole('button', {name: 'Resend'})).toBeInTheDocument();
      expect(within(screen.getByTestId(`row-${id}`)).getByRole('button', {name: 'Revoke'})).toBeInTheDocument();
    }
    for (const id of ['replaced', 'accepted', 'shared']) {
      expect(within(screen.getByTestId(`row-${id}`)).queryByRole('button')).not.toBeInTheDocument();
    }
    expect(screen.getByTestId('row-replaced')).toHaveTextContent('Replaced by a newer invitation');
  });

  it('hides the actions from an administrator who cannot create users', () => {
    renderList(viewOnly);

    expect(screen.queryByRole('button', {name: 'Resend'})).not.toBeInTheDocument();
    expect(screen.queryByRole('button', {name: 'Revoke'})).not.toBeInTheDocument();
  });

  it('opens the resend and revoke dialogs for the chosen invitation', async () => {
    const user = userEvent.setup();
    renderList();

    const [resend] = screen.getAllByRole('button', {name: 'Resend'});
    await user.click(resend);
    expect(screen.getByTestId('resend-dialog')).toHaveTextContent('pending');

    const [, revoke] = screen.getAllByRole('button', {name: 'Revoke'});
    await user.click(revoke);
    expect(screen.getByTestId('revoke-dialog')).toHaveTextContent('lapsed');
  });

  it('asks the server for the chosen status', async () => {
    const user = userEvent.setup();
    renderList();

    await user.click(screen.getByRole('combobox', {name: 'Status'}));
    await user.click(await screen.findByRole('option', {name: 'Expired'}));

    expect(mockUseGetInvitations).toHaveBeenCalledWith(
      {status: 'EXPIRED', ouId: undefined, contactPrefix: undefined, limit: 100},
      undefined,
    );
  });

  it('filters by the units that have invitations', async () => {
    const user = userEvent.setup();
    mockUseGetInvitations.mockReturnValue({
      data: {
        totalResults: 3,
        startIndex: 1,
        count: 3,
        invitations: [...invitations.slice(0, 2), {...base, id: 'elsewhere', status: 'PENDING', ouId: 'ou-2'}],
      },
      isLoading: false,
      error: null,
      refetch: vi.fn(),
    });
    renderList();

    await user.click(screen.getByRole('combobox', {name: 'Organization unit'}));
    const options = await screen.findAllByRole('option');
    expect(options.map((option) => option.textContent)).toEqual(['All units', 'customers', 'ou-2']);
    await user.click(screen.getByRole('option', {name: 'customers'}));

    expect(mockUseGetInvitations).toHaveBeenCalledWith(
      {status: undefined, ouId: 'ou-1', contactPrefix: undefined, limit: 100},
      undefined,
    );
  });

  it('shows the status as a word with a hint', () => {
    renderList();

    expect(within(screen.getByTestId('row-shared')).getByRole('img', {name: 'Revoked'})).toBeInTheDocument();
  });

  it('asks the server for the contacts that start with the search, once typing stops, and clears every filter', async () => {
    const user = userEvent.setup();
    renderList();
    expect(screen.queryByRole('button', {name: 'Clear filters'})).not.toBeInTheDocument();

    await user.type(screen.getByRole('textbox', {name: 'Search by email or mobile number'}), ' SAM@ ');
    await waitFor(() =>
      expect(mockUseGetInvitations).toHaveBeenCalledWith(
        {status: undefined, ouId: undefined, contactPrefix: 'SAM@', limit: 100},
        undefined,
      ),
    );
    expect(mockUseGetInvitations).not.toHaveBeenCalledWith(expect.objectContaining({contactPrefix: 'S'}), undefined);

    await user.click(screen.getByRole('button', {name: 'Clear filters'}));
    expect(screen.getByRole('textbox', {name: 'Search by email or mobile number'})).toHaveValue('');
  });

  it('looks up only a user inviter, and shows an agent inviter by its ID', () => {
    mockUseGetInvitations.mockReturnValue({
      data: {
        totalResults: 2,
        startIndex: 1,
        count: 2,
        invitations: [
          invitations[0],
          {...base, id: 'by-agent', status: 'PENDING', properties: {invitedById: 'admin-1', invitedByType: 'agent'}},
        ],
      },
      isLoading: false,
      error: null,
      refetch: vi.fn(),
    });
    renderList();

    expect(screen.getByTestId('row-pending')).toHaveTextContent('Priya Sen');
    expect(screen.getByTestId('row-by-agent')).toHaveTextContent('admin-1');
    expect(screen.getByTestId('row-by-agent')).not.toHaveTextContent('Priya Sen');
  });

  it('lists only one unit when given one, without the unit column and filter', () => {
    renderList(canAll, 'ou-1');

    expect(mockUseGetInvitations).toHaveBeenCalledWith(
      {status: undefined, ouId: 'ou-1', contactPrefix: undefined, limit: 100},
      undefined,
    );
    expect(mockUseGetInvitations).toHaveBeenCalledWith({limit: 100}, false);
    expect(screen.queryByRole('combobox', {name: 'Organization unit'})).not.toBeInTheDocument();
    expect(screen.getByTestId('row-pending')).not.toHaveTextContent('customers');
  });

  it('shows a retryable error when the list fails to load', async () => {
    const refetch = vi.fn();
    mockUseGetInvitations.mockReturnValue({data: undefined, isLoading: false, error: new Error('boom'), refetch});
    const user = userEvent.setup();
    renderList();

    expect(screen.getByText('Failed to load invitations')).toBeInTheDocument();
    expect(screen.queryByTestId('data-grid')).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', {name: /retry|refresh/i}));
    expect(refetch).toHaveBeenCalled();
  });
});
