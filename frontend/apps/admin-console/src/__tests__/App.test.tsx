// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {render, screen, waitFor} from '@testing-library/react';
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest';
import App from '../App';

// The real ProtectedRoute runs; only the session state it reads is controlled.
const session = vi.hoisted(() => ({
  isLoading: false,
  isSignedIn: true,
  signIn: vi.fn(() => Promise.resolve()),
}));

let mockCan: (resource: string, action?: string) => boolean = () => true;
vi.mock('@thunderid/contexts', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/contexts')>()),
  useCapabilitiesContext: () => ({
    can: (r: string, a?: string) => mockCan(r, a),
    isLoading: false,
  }),
}));

vi.mock('@thunderid/react', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/react')>()),
  useThunderID: () => ({
    isLoading: session.isLoading,
    isSignedIn: session.isSignedIn,
    signIn: session.signIn,
    signInOptions: {},
    signInUrl: undefined,
    tokenRequest: undefined,
  }),
}));

vi.mock('../layouts/AdminLayout', async () => {
  const {Outlet} = await import('react-router');
  return {default: () => <Outlet />};
});

vi.mock('@thunderid/configure-users/pages/UserAddRoute', () => ({
  default: () => <div data-testid="user-add-page">User Add Page</div>,
}));

vi.mock('@thunderid/configure-users/pages/UserEditPage', () => ({
  default: ({renderSessions = undefined}: {renderSessions?: (userId: string) => React.ReactNode}) => (
    <div data-testid="user-edit-page">User Edit Page{renderSessions?.('user-123')}</div>
  ),
}));

vi.mock('@thunderid/configure-sessions/components/SessionsPanel', () => ({
  default: ({filter}: {filter: {userId: string}}) => <div data-testid="sessions-panel">{filter.userId}</div>,
}));

vi.mock('@thunderid/configure-users/pages/UsersListPage', () => ({
  default: () => <div data-testid="users-list-page">Users List Page</div>,
}));

vi.mock('@thunderid/configure-agents/pages/AgentsListPage', () => ({
  default: () => <div data-testid="agents-list-page">AgentsListPage</div>,
}));

vi.mock('@thunderid/configure-agents/pages/AgentEditPage', () => ({
  default: () => <div data-testid="agent-edit-page">AgentEditPage</div>,
}));

vi.mock('@thunderid/configure-agents/pages/AgentAddRoute', () => ({
  default: () => <div data-testid="agent-onboard-page">AgentOnboardPage</div>,
}));

vi.mock('@thunderid/configure-groups', () => ({
  GroupCreateProvider: ({children}: {children: React.ReactNode}) => children as React.ReactElement,
  GroupsListPage: () => <div data-testid="groups-list-page">GroupsListPage</div>,
  GroupEditPage: () => <div data-testid="group-edit-page">GroupEditPage</div>,
  CreateGroupPage: () => <div data-testid="create-group-page">CreateGroupPage</div>,
}));

vi.mock('@thunderid/configure-groups/pages/GroupsListPage', () => ({
  default: () => <div data-testid="groups-list-page">GroupsListPage</div>,
}));

vi.mock('@thunderid/configure-groups/pages/GroupEditPage', () => ({
  default: () => <div data-testid="group-edit-page">GroupEditPage</div>,
}));

vi.mock('@thunderid/configure-groups/pages/CreateGroupPage', () => ({
  default: () => <div data-testid="create-group-page">CreateGroupPage</div>,
}));

vi.mock('@thunderid/configure-roles', () => ({
  RoleCreateProvider: ({children}: {children: React.ReactNode}) => children as React.ReactElement,
  RolesListPage: () => <div data-testid="roles-list-page">RolesListPage</div>,
  RoleEditPage: () => <div data-testid="role-edit-page">RoleEditPage</div>,
  CreateRolePage: () => <div data-testid="create-role-page">CreateRolePage</div>,
}));

vi.mock('@thunderid/configure-roles/pages/RolesListPage', () => ({
  default: () => <div data-testid="roles-list-page">RolesListPage</div>,
}));

vi.mock('@thunderid/configure-roles/pages/RoleEditPage', () => ({
  default: () => <div data-testid="role-edit-page">RoleEditPage</div>,
}));

vi.mock('@thunderid/configure-roles/pages/CreateRolePage', () => ({
  default: () => <div data-testid="create-role-page">CreateRolePage</div>,
}));

vi.mock('@thunderid/configure-webhooks/pages/WebhooksListPage', () => ({
  default: () => <div data-testid="webhooks-list-page">WebhooksListPage</div>,
}));

vi.mock('@thunderid/configure-webhooks/pages/WebhookEditPage', () => ({
  default: () => <div data-testid="webhook-edit-page">WebhookEditPage</div>,
}));

vi.mock('@thunderid/configure-webhooks/pages/WebhookCreatePage', () => ({
  default: () => <div data-testid="webhook-create-page">WebhookCreatePage</div>,
}));

vi.mock('../layouts/FullScreenLayout', async () => {
  const {Outlet} = await import('react-router');
  return {default: () => <Outlet />};
});

const renderAt = (path: string): void => {
  window.history.pushState({}, '', path);
  render(<App />);
};

describe('App', () => {
  beforeEach(() => {
    session.isLoading = false;
    session.isSignedIn = true;
    session.signIn.mockClear();
  });

  afterEach(() => {
    mockCan = () => true;
    window.history.pushState({}, '', '/');
  });

  it('keeps every page behind sign-in', async () => {
    session.isSignedIn = false;
    renderAt('/users');
    await waitFor(() => expect(session.signIn).toHaveBeenCalledTimes(1));
    expect(screen.queryByText('Users List Page')).not.toBeInTheDocument();
  });

  it('redirects the root path to the users list', async () => {
    render(<App />);
    await waitFor(() => {
      expect(screen.getByTestId('users-list-page')).toBeInTheDocument();
    });
  });

  it('loads UserEditPage lazily at /users/:userId', async () => {
    window.history.pushState({}, '', '/users/user-123');
    render(<App />);
    await waitFor(() => {
      expect(screen.getByTestId('user-edit-page')).toBeInTheDocument();
    });
  });

  it('gives UserEditPage the sessions of the user it shows', async () => {
    window.history.pushState({}, '', '/users/user-123');
    render(<App />);
    expect(await screen.findByTestId('sessions-panel')).toHaveTextContent('user-123');
  });

  it('loads UserAddPage lazily at /users/add', async () => {
    window.history.pushState({}, '', '/users/add');
    render(<App />);
    await waitFor(() => {
      expect(screen.getByTestId('user-add-page')).toBeInTheDocument();
    });
  });

  it('loads AgentsListPage lazily at /agents', async () => {
    window.history.pushState({}, '', '/agents');
    render(<App />);
    await waitFor(() => {
      expect(screen.getByTestId('agents-list-page')).toBeInTheDocument();
    });
  });

  it('loads AgentEditPage lazily at /agents/a-1', async () => {
    window.history.pushState({}, '', '/agents/a-1');
    render(<App />);
    await waitFor(() => {
      expect(screen.getByTestId('agent-edit-page')).toBeInTheDocument();
    });
  });

  it('loads AgentOnboardPage lazily at /agents/create', async () => {
    window.history.pushState({}, '', '/agents/create');
    render(<App />);
    await waitFor(() => {
      expect(screen.getByTestId('agent-onboard-page')).toBeInTheDocument();
    });
  });

  it('loads GroupsListPage lazily at /groups', async () => {
    window.history.pushState({}, '', '/groups');
    render(<App />);
    await waitFor(() => {
      expect(screen.getByTestId('groups-list-page')).toBeInTheDocument();
    });
  });

  it('loads GroupEditPage lazily at /groups/g-1', async () => {
    window.history.pushState({}, '', '/groups/g-1');
    render(<App />);
    await waitFor(() => {
      expect(screen.getByTestId('group-edit-page')).toBeInTheDocument();
    });
  });

  it('loads CreateGroupPage lazily at /groups/create', async () => {
    window.history.pushState({}, '', '/groups/create');
    render(<App />);
    await waitFor(() => {
      expect(screen.getByTestId('create-group-page')).toBeInTheDocument();
    });
  });

  it('shows a notice instead of a create page the admin may not create on', async () => {
    mockCan = (resource, action) => !(resource === 'group' && action === 'create');
    window.history.pushState({}, '', '/groups/create');
    render(<App />);
    await waitFor(() => {
      expect(screen.getByText('You do not have permission to view this page.')).toBeInTheDocument();
    });
    expect(screen.queryByTestId('create-group-page')).not.toBeInTheDocument();
  });

  it('loads RolesListPage lazily at /roles', async () => {
    window.history.pushState({}, '', '/roles');
    render(<App />);
    await waitFor(() => {
      expect(screen.getByTestId('roles-list-page')).toBeInTheDocument();
    });
  });

  it('loads RoleEditPage lazily at /roles/r-1', async () => {
    window.history.pushState({}, '', '/roles/r-1');
    render(<App />);
    await waitFor(() => {
      expect(screen.getByTestId('role-edit-page')).toBeInTheDocument();
    });
  });

  it('loads CreateRolePage lazily at /roles/create', async () => {
    window.history.pushState({}, '', '/roles/create');
    render(<App />);
    await waitFor(() => {
      expect(screen.getByTestId('create-role-page')).toBeInTheDocument();
    });
  });

  it.each([
    ['/webhooks', 'webhooks-list-page'],
    ['/webhooks/w-1', 'webhook-edit-page'],
    ['/webhooks/create', 'webhook-create-page'],
  ])('loads the webhooks page lazily at %s', async (path, testId) => {
    window.history.pushState({}, '', path);
    render(<App />);
    await waitFor(() => {
      expect(screen.getByTestId(testId)).toBeInTheDocument();
    });
  });
});
