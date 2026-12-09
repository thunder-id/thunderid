// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {CapabilitiesProvider} from '@thunderid/contexts';
import {render, screen, waitFor, userEvent} from '@thunderid/test-utils';
import {describe, it, expect, vi, beforeEach} from 'vitest';
import UsersListPage from '../UsersListPage';

const mockNavigate = vi.fn();
const mockLoggerError = vi.fn();

// Mock logger
vi.mock('@thunderid/logger/react', () => ({
  useLogger: () => ({
    info: vi.fn(),
    error: mockLoggerError,
    debug: vi.fn(),
    warn: vi.fn(),
  }),
}));

// Mock react-router
vi.mock('react-router', async () => {
  const actual = await vi.importActual<typeof import('react-router')>('react-router');
  return {
    ...actual,
    useNavigate: () => mockNavigate,
  };
});

vi.mock('@/components/InvitationsList', () => ({
  default: () => <div data-testid="invitations-list">Invitations List Component</div>,
}));

// Mock the UsersList component
vi.mock('@/components/UsersList', () => ({
  default: () => <div data-testid="users-list">Users List Component</div>,
}));

const viewOnly = {
  can: (_resource: string, action = 'view') => action === 'view',
  isLoading: false,
};

describe('UsersListPage', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockLoggerError.mockReset();
  });

  it('renders page title', () => {
    render(<UsersListPage />);

    expect(screen.getByRole('heading', {name: 'Users'})).toBeInTheDocument();
  });

  it('renders only the users list without the invitations prop', () => {
    render(<UsersListPage />);

    expect(screen.queryByRole('tablist')).not.toBeInTheDocument();
    expect(screen.getByTestId('users-list')).toBeInTheDocument();
    expect(screen.queryByTestId('invitations-list')).not.toBeInTheDocument();
  });

  it('shows the users list by default', () => {
    render(<UsersListPage showInvitations />);

    expect(screen.getByRole('tab', {name: 'Users', selected: true})).toBeInTheDocument();
    expect(screen.getByTestId('users-list')).toBeInTheDocument();
    expect(screen.queryByTestId('invitations-list')).not.toBeInTheDocument();
  });

  it('switches to the invitations list from its tab', async () => {
    const user = userEvent.setup();
    render(<UsersListPage showInvitations />);

    await user.click(screen.getByRole('tab', {name: 'Invitations'}));

    expect(screen.getByTestId('invitations-list')).toBeInTheDocument();
    expect(screen.queryByTestId('users-list')).not.toBeInTheDocument();
  });

  it('sets the document title', async () => {
    render(<UsersListPage />);

    await waitFor(() => expect(document.title).toBe('Users | ThunderID'));
  });

  it('renders page description', () => {
    render(<UsersListPage />);

    expect(screen.getByText('Manage users, roles, and permissions across your organization')).toBeInTheDocument();
  });

  it('renders create user button', () => {
    render(<UsersListPage />);

    const createButton = screen.getByRole('button', {name: /add user/i});
    expect(createButton).toBeInTheDocument();
  });

  it('hides the add user button when the admin may not create users', () => {
    render(
      <CapabilitiesProvider capabilities={viewOnly}>
        <UsersListPage />
      </CapabilitiesProvider>,
    );

    expect(screen.queryByRole('button', {name: /add user/i})).not.toBeInTheDocument();
  });

  it('navigates to add user flow when create button is clicked', async () => {
    const user = userEvent.setup();
    render(<UsersListPage />);

    const createButton = screen.getByRole('button', {name: /add user/i});
    await user.click(createButton);

    await waitFor(() => {
      expect(mockNavigate).toHaveBeenCalledWith('/users/add');
    });
  });

  it('renders UsersList component', () => {
    render(<UsersListPage />);

    expect(screen.getByTestId('users-list')).toBeInTheDocument();
  });

  it('renders plus icon in create user button', () => {
    render(<UsersListPage />);

    const createButton = screen.getByRole('button', {name: /add user/i});
    const icon = createButton.querySelector('svg');
    expect(icon).toBeInTheDocument();
  });

  it('has correct heading level', () => {
    render(<UsersListPage />);

    const heading = screen.getByRole('heading', {level: 1, name: /^users$/i});
    expect(heading).toBeInTheDocument();
  });

  it('create user button has contained variant', () => {
    render(<UsersListPage />);

    const createButton = screen.getByRole('button', {name: /add user/i});
    expect(createButton).toHaveClass('MuiButton-contained');
  });

  it('handles navigation error gracefully', async () => {
    const navigationError = new Error('Navigation failed');
    mockNavigate.mockRejectedValueOnce(navigationError);

    const user = userEvent.setup();
    render(<UsersListPage />);

    const createButton = screen.getByRole('button', {name: /add user/i});
    await user.click(createButton);

    await waitFor(() => {
      expect(mockNavigate).toHaveBeenCalledWith('/users/add');
    });

    await waitFor(() => {
      expect(mockLoggerError).toHaveBeenCalledWith(
        'Failed to navigate to add user page',
        expect.objectContaining({error: navigationError}),
      );
    });
  });
});
