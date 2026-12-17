// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import userEvent from '@testing-library/user-event';
import {ProjectScopeProvider} from '@thunderid/configure-projects';
import {CapabilitiesProvider} from '@thunderid/contexts';
import {render, screen, waitFor, within} from '@thunderid/test-utils';
import type {JSX, ReactNode} from 'react';
import {describe, it, expect, beforeEach, vi} from 'vitest';
import VerifiablePresentationsListPage from '../VerifiablePresentationsListPage';

const listState = vi.hoisted(() => ({empty: false}));

vi.mock('../../components/VerifiablePresentationsList', async () => {
  const {useEffect} = await import('react');
  function MockVerifiablePresentationsList({
    showWalletQr = undefined,
    emptyAction = undefined,
    onEmptyChange = undefined,
  }: {
    showWalletQr?: boolean;
    emptyAction?: ReactNode;
    onEmptyChange?: (isEmpty: boolean) => void;
  }): JSX.Element {
    useEffect(() => {
      onEmptyChange?.(listState.empty);
    }, [onEmptyChange]);
    return (
      <div data-testid="presentations-list" data-show-wallet-qr={String(showWalletQr)}>
        {listState.empty && emptyAction}
      </div>
    );
  }
  return {default: MockVerifiablePresentationsList};
});

const mockNavigate = vi.fn();
vi.mock('react-router', async () => {
  const actual = await vi.importActual<typeof import('react-router')>('react-router');
  return {
    ...actual,
    useNavigate: () => mockNavigate,
  };
});

const {mockLoggerError} = vi.hoisted(() => ({mockLoggerError: vi.fn()}));
vi.mock('@thunderid/logger/react', () => ({
  useLogger: () => ({error: mockLoggerError, info: vi.fn(), warn: vi.fn(), debug: vi.fn()}),
}));

const viewOnly = {
  can: (_resource: string, action = 'view') => action === 'view',
  isLoading: false,
};

describe('VerifiablePresentationsListPage', () => {
  beforeEach(() => {
    mockNavigate.mockReset();
    mockNavigate.mockResolvedValue(undefined);
    mockLoggerError.mockReset();
  });

  it('hides the Add verification profile button when the admin may not create definitions', () => {
    render(
      <CapabilitiesProvider capabilities={viewOnly}>
        <VerifiablePresentationsListPage />
      </CapabilitiesProvider>,
    );

    expect(screen.queryByRole('button', {name: 'Add verification profile'})).not.toBeInTheDocument();
  });

  it('hides the wallet QR action in the list by default', () => {
    render(<VerifiablePresentationsListPage />);

    expect(screen.getByTestId('presentations-list')).toHaveAttribute('data-show-wallet-qr', 'false');
  });

  it('offers the create action by default', () => {
    render(<VerifiablePresentationsListPage />);

    expect(screen.getByTestId('vp-add-button')).toBeInTheDocument();
  });

  it('offers no create action outside a project when definitions are created in projects only', () => {
    render(<VerifiablePresentationsListPage createInProjectsOnly />);

    expect(screen.queryByTestId('vp-add-button')).not.toBeInTheDocument();
  });

  it('offers the create action inside a project when definitions are created in projects only', () => {
    render(
      <ProjectScopeProvider project={{id: 'project-1'}}>
        <VerifiablePresentationsListPage createInProjectsOnly />
      </ProjectScopeProvider>,
    );

    expect(screen.getByTestId('vp-add-button')).toBeInTheDocument();
  });

  it('passes showWalletQr through to the list', () => {
    render(<VerifiablePresentationsListPage showWalletQr />);

    expect(screen.getByTestId('presentations-list')).toHaveAttribute('data-show-wallet-qr', 'true');
  });

  it('navigates to the create page when the create action is clicked', async () => {
    const user = userEvent.setup();
    render(<VerifiablePresentationsListPage />);

    await user.click(screen.getByRole('button', {name: 'Add verification profile'}));

    expect(mockNavigate).toHaveBeenCalledWith('/verifiable-presentations/create');
    expect(mockLoggerError).not.toHaveBeenCalled();
  });

  it('logs an error when navigating to the create page fails', async () => {
    const user = userEvent.setup();
    const error = new Error('Navigation failed');
    mockNavigate.mockRejectedValue(error);
    render(<VerifiablePresentationsListPage />);

    await user.click(screen.getByRole('button', {name: 'Add verification profile'}));

    await waitFor(() => {
      expect(mockLoggerError).toHaveBeenCalledWith('Failed to navigate to create page', {error});
    });
  });

  it('moves the create action into the list while the list is empty', async () => {
    listState.empty = true;
    try {
      render(<VerifiablePresentationsListPage />);

      await waitFor(() => {
        expect(screen.getAllByRole('button', {name: 'Add verification profile'})).toHaveLength(1);
      });
      expect(
        within(screen.getByTestId('presentations-list')).getByRole('button', {name: 'Add verification profile'}),
      ).toBeInTheDocument();
    } finally {
      listState.empty = false;
    }
  });

  it('keeps the create action in the page title while the list has entries', () => {
    render(<VerifiablePresentationsListPage />);

    expect(screen.getAllByRole('button', {name: 'Add verification profile'})).toHaveLength(1);
    expect(within(screen.getByTestId('presentations-list')).queryByRole('button')).not.toBeInTheDocument();
  });
});
