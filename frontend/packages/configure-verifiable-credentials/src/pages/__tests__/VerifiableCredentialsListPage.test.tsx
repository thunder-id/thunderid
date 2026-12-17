// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import userEvent from '@testing-library/user-event';
import {ProjectScopeProvider} from '@thunderid/configure-projects';
import {CapabilitiesProvider} from '@thunderid/contexts';
import {render, screen, waitFor, within} from '@thunderid/test-utils';
import type {JSX, ReactNode} from 'react';
import {describe, it, expect, beforeEach, vi} from 'vitest';
import VerifiableCredentialsListPage from '../VerifiableCredentialsListPage';

const listState = vi.hoisted(() => ({empty: false}));

vi.mock('../../components/VerifiableCredentialsList', async () => {
  const {useEffect} = await import('react');
  function MockVerifiableCredentialsList({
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
      <div data-testid="credentials-list" data-show-wallet-qr={String(showWalletQr)}>
        {listState.empty && emptyAction}
      </div>
    );
  }
  return {default: MockVerifiableCredentialsList};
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

describe('VerifiableCredentialsListPage', () => {
  beforeEach(() => {
    mockNavigate.mockReset();
    mockNavigate.mockResolvedValue(undefined);
    mockLoggerError.mockReset();
  });

  it('hides the Add issuance profile button when the admin may not create templates', () => {
    render(
      <CapabilitiesProvider capabilities={viewOnly}>
        <VerifiableCredentialsListPage />
      </CapabilitiesProvider>,
    );

    expect(screen.queryByRole('button', {name: 'Add issuance profile'})).not.toBeInTheDocument();
  });

  it('hides the wallet QR action in the list by default', () => {
    render(<VerifiableCredentialsListPage />);

    expect(screen.getByTestId('credentials-list')).toHaveAttribute('data-show-wallet-qr', 'false');
  });

  it('offers the create action by default', () => {
    render(<VerifiableCredentialsListPage />);

    expect(screen.getByTestId('vc-add-button')).toBeInTheDocument();
  });

  it('offers no create action outside a project when configurations are created in projects only', () => {
    render(<VerifiableCredentialsListPage createInProjectsOnly />);

    expect(screen.queryByTestId('vc-add-button')).not.toBeInTheDocument();
  });

  it('offers the create action inside a project when configurations are created in projects only', () => {
    render(
      <ProjectScopeProvider project={{id: 'project-1'}}>
        <VerifiableCredentialsListPage createInProjectsOnly />
      </ProjectScopeProvider>,
    );

    expect(screen.getByTestId('vc-add-button')).toBeInTheDocument();
  });

  it('passes showWalletQr through to the list', () => {
    render(<VerifiableCredentialsListPage showWalletQr />);

    expect(screen.getByTestId('credentials-list')).toHaveAttribute('data-show-wallet-qr', 'true');
  });

  it('navigates to the create page when the create action is clicked', async () => {
    const user = userEvent.setup();
    render(<VerifiableCredentialsListPage />);

    await user.click(screen.getByRole('button', {name: 'Add issuance profile'}));

    expect(mockNavigate).toHaveBeenCalledWith('/verifiable-credentials/create');
    expect(mockLoggerError).not.toHaveBeenCalled();
  });

  it('logs an error when navigating to the create page fails', async () => {
    const user = userEvent.setup();
    const error = new Error('Navigation failed');
    mockNavigate.mockRejectedValue(error);
    render(<VerifiableCredentialsListPage />);

    await user.click(screen.getByRole('button', {name: 'Add issuance profile'}));

    await waitFor(() => {
      expect(mockLoggerError).toHaveBeenCalledWith('Failed to navigate to create page', {error});
    });
  });

  it('moves the create action into the list while the list is empty', async () => {
    listState.empty = true;
    try {
      render(<VerifiableCredentialsListPage />);

      await waitFor(() => {
        expect(screen.getAllByRole('button', {name: 'Add issuance profile'})).toHaveLength(1);
      });
      expect(
        within(screen.getByTestId('credentials-list')).getByRole('button', {name: 'Add issuance profile'}),
      ).toBeInTheDocument();
    } finally {
      listState.empty = false;
    }
  });

  it('keeps the create action in the page title while the list has entries', () => {
    render(<VerifiableCredentialsListPage />);

    expect(screen.getAllByRole('button', {name: 'Add issuance profile'})).toHaveLength(1);
    expect(within(screen.getByTestId('credentials-list')).queryByRole('button')).not.toBeInTheDocument();
  });
});
