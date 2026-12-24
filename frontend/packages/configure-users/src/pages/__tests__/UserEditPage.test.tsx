// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {ProjectScopeProvider} from '@thunderid/configure-projects';
import {CapabilitiesProvider} from '@thunderid/contexts';
import {render, screen, waitFor, within, userEvent} from '@thunderid/test-utils';
import type {User} from '@thunderid/types';
import type {ReactNode} from 'react';
import {describe, it, expect, vi, beforeEach} from 'vitest';
import type {ApiUserType, UserTypeListResponse} from '../../models/users';
import UserEditPage from '../UserEditPage';

const {mockLoggerError, signedIn, stagingCallbackIdentities} = vi.hoisted(() => ({
  mockLoggerError: vi.fn(),
  // The signed-in user's profile, as the SDK exposes it.
  signedIn: {user: null as Record<string, unknown> | null},
  // Every distinct onFieldChange the Attributes tab is handed.
  stagingCallbackIdentities: new Set<unknown>(),
}));

vi.mock('@thunderid/components', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@thunderid/components')>();
  return {
    ...actual,
    AccountStatusAction: ({listQueryKey, onChanged}: {listQueryKey: unknown; onChanged: () => void}) => (
      <button
        type="button"
        data-testid="account-status-action"
        data-list-query-key={JSON.stringify(listQueryKey)}
        onClick={onChanged}
      >
        status action
      </button>
    ),
    CopyableId: vi.fn(() => null),
  };
});

const mockNavigate = vi.fn();
const mockUpdateMutateAsync = vi.fn();
const mockDeleteMutate = vi.fn();
const mockResetDeleteError = vi.fn();

// Mock logger
vi.mock('@thunderid/react', async (importOriginal) => {
  const actual = await importOriginal();

  return {
    ...(actual as object),
    useThunderID: () => ({http: {request: vi.fn()}, user: signedIn.user}),
  };
});

vi.mock('@thunderid/logger/react', () => ({
  useLogger: () => ({
    info: vi.fn(),
    warn: vi.fn(),
    error: mockLoggerError,
    debug: vi.fn(),
  }),
}));

// Mock react-router
vi.mock('react-router', async () => {
  const actual = await vi.importActual<typeof import('react-router')>('react-router');
  return {
    ...actual,
    useNavigate: () => mockNavigate,
    useParams: () => ({userId: 'user123'}),
    Link: ({to, children = undefined, ...props}: {to: string; children?: ReactNode; [key: string]: unknown}) => (
      <a
        {...(props as Record<string, unknown>)}
        href={to}
        onClick={(e) => {
          e.preventDefault();
          Promise.resolve(mockNavigate(to)).catch(() => null);
        }}
      >
        {children}
      </a>
    ),
  };
});

// Mock hooks - TanStack Query interfaces
interface UseGetUserReturn {
  data: User | undefined;
  isLoading: boolean;
  error: Error | null;
  refetch: ReturnType<typeof vi.fn>;
}

interface UseGetUserTypesReturn {
  data: UserTypeListResponse | undefined;
  isLoading: boolean;
  error: Error | null;
  refetch: ReturnType<typeof vi.fn>;
}

interface UseGetUserTypeReturn {
  data: ApiUserType | undefined;
  isLoading: boolean;
  error: Error | null;
}

interface UseUpdateUserReturn {
  mutate: ReturnType<typeof vi.fn>;
  mutateAsync: ReturnType<typeof vi.fn>;
  isPending: boolean;
  error: Error | null;
  data: unknown;
  isError: boolean;
  isSuccess: boolean;
  isIdle: boolean;
  reset: () => void;
}

interface UseDeleteUserReturn {
  mutate: ReturnType<typeof vi.fn>;
  mutateAsync: ReturnType<typeof vi.fn>;
  isPending: boolean;
  error: Error | null;
  data: unknown;
  isError: boolean;
  isSuccess: boolean;
  isIdle: boolean;
  reset: () => void;
}

const mockRefetch = vi.fn();
const mockRefetchUserTypes = vi.fn();
const mockUseGetUser = vi.fn<() => UseGetUserReturn>();
const mockUseGetUserTypes = vi.fn<() => UseGetUserTypesReturn>();
const mockUseGetUserType = vi.fn<() => UseGetUserTypeReturn>();
const mockUseUpdateUser = vi.fn<() => UseUpdateUserReturn>();
const mockUseDeleteUser = vi.fn<() => UseDeleteUserReturn>();

vi.mock('@/api/useGetUser', () => ({
  default: () => mockUseGetUser(),
}));

vi.mock('@/api/useGetUserTypes', () => ({
  default: () => mockUseGetUserTypes(),
}));

vi.mock('@/api/useGetUserType', () => ({
  default: () => mockUseGetUserType(),
}));

vi.mock('@/api/useUpdateUser', () => ({
  default: () => mockUseUpdateUser(),
}));

vi.mock('@/api/useDeleteUser', () => ({
  default: () => mockUseDeleteUser(),
}));

// Mock the heavy child components — focus on page-level wiring. Their own deep behavior is
// covered by AttributesSummarySection.test.tsx and EditUserAttributes.test.tsx.
vi.mock('@/components/edit-user/QuickCopySection', () => ({
  default: () => <div data-testid="quick-copy" />,
}));

vi.mock('@/components/edit-user/AttributesSummarySection', () => ({
  default: () => <div data-testid="attributes-summary" />,
}));

vi.mock('@/components/edit-user/UserRolesSection', () => ({
  default: ({userId}: {userId: string}) => <div data-testid="user-roles" data-user-id={userId} />,
}));

vi.mock('@/components/edit-user/OwnedAgentsSection', () => ({
  default: ({userId}: {userId: string}) => <div data-testid="owned-agents" data-user-id={userId} />,
}));

vi.mock('@/components/edit-user/EditUserAttributes', () => ({
  default: ({onFieldChange}: {onFieldChange: (field: string, value: unknown) => void}) => {
    stagingCallbackIdentities.add(onFieldChange);
    return (
      <div data-testid="edit-user-attributes">
        <button type="button" onClick={() => onFieldChange('attributes', {department: 'sales'})}>
          Edit an attribute
        </button>
        {/* Emits the original saved attributes, so the page treats it as no change. */}
        <button
          type="button"
          onClick={() =>
            onFieldChange('attributes', {username: 'john_doe', email: 'john@example.com', age: 30, active: true})
          }
        >
          Revert attributes
        </button>
      </div>
    );
  },
}));

// The Affiliations tab has its own tests. The page holds its access state and saves it through its own bar.
vi.mock('@/components/edit-user/organization-access/EditOrganizationAccessSettings', () => ({
  default: ({readOnly}: {readOnly: boolean}) => (
    <div data-testid="user-organization-access" data-read-only={String(readOnly)} />
  ),
}));

const mockAccess: {
  hasChanges: boolean;
  isSaving: boolean;
  saveError: Error | null;
  save: ReturnType<typeof vi.fn>;
  reset: ReturnType<typeof vi.fn>;
} = {hasChanges: false, isSaving: false, saveError: null, save: vi.fn(), reset: vi.fn()};

const mockUseOrganizationAccess = vi.fn<(options: unknown) => typeof mockAccess>(() => mockAccess);

vi.mock('@thunderid/configure-resource-sharing', async (importOriginal) => ({
  useOrganizationAccess: (options: unknown) => mockUseOrganizationAccess(options),
  useSharingAccess: (await importOriginal<typeof import('@thunderid/configure-resource-sharing')>()).useSharingAccess,
}));

vi.mock('@/components/edit-user/CredentialsTabPanel', () => ({
  default: ({
    userId,
    credentialFields,
    resetLinkFieldNames = [],
    accessStatus = undefined,
  }: {
    userId: string;
    credentialFields: {fieldName: string}[];
    resetLinkFieldNames?: string[];
    accessStatus?: string;
  }) => (
    <div
      data-testid="credentials-tab-panel"
      data-user-id={userId}
      data-reset-link-fields={resetLinkFieldNames.join(',')}
      data-access-status={accessStatus ?? ''}
    >
      {credentialFields.map((field) => field.fieldName).join(',')}
    </div>
  ),
}));

const viewOnly = {
  can: (_resource: string, action = 'view') => action === 'view',
  isLoading: false,
};

describe('UserEditPage', () => {
  const mockUserData: User = {
    id: 'user123',
    ouId: 'test-ou',
    type: 'employee',
    attributes: {
      username: 'john_doe',
      email: 'john@example.com',
      age: 30,
      active: true,
    },
  };

  const mockSchemasData: UserTypeListResponse = {
    totalResults: 1,
    startIndex: 1,
    count: 1,
    types: [{id: 'employee', handle: 'employee', displayName: 'Employee', ouId: 'test-ou'}],
  };

  const mockSchemaData: ApiUserType = {
    id: 'employee',
    handle: 'employee',
    displayName: 'Employee',
    schema: {
      username: {type: 'string', required: true},
      email: {type: 'string', required: true},
    },
  };

  const defaultUpdateReturn: UseUpdateUserReturn = {
    mutate: vi.fn(),
    mutateAsync: mockUpdateMutateAsync,
    isPending: false,
    error: null,
    data: undefined,
    isError: false,
    isSuccess: false,
    isIdle: true,
    reset: vi.fn(),
  };

  const defaultDeleteReturn: UseDeleteUserReturn = {
    mutate: mockDeleteMutate,
    mutateAsync: vi.fn(),
    isPending: false,
    error: null,
    data: undefined,
    isError: false,
    isSuccess: false,
    isIdle: true,
    reset: mockResetDeleteError,
  };

  beforeEach(() => {
    vi.clearAllMocks();
    signedIn.user = null;
    mockAccess.hasChanges = false;
    mockAccess.saveError = null;
    stagingCallbackIdentities.clear();
    mockNavigate.mockResolvedValue(undefined);
    mockUpdateMutateAsync.mockResolvedValue(mockUserData);
    mockRefetch.mockResolvedValue({});
    mockDeleteMutate.mockImplementation((_userId: string, options?: {onSuccess?: () => void}) => {
      options?.onSuccess?.();
    });
    mockUseGetUser.mockReturnValue({
      data: mockUserData,
      isLoading: false,
      error: null,
      refetch: mockRefetch,
    });
    mockUseGetUserTypes.mockReturnValue({
      data: mockSchemasData,
      isLoading: false,
      error: null,
      refetch: mockRefetchUserTypes,
    });
    mockUseGetUserType.mockReturnValue({
      data: mockSchemaData,
      isLoading: false,
      error: null,
    });
    // A fresh object per call, like useMutation. A stable stand-in hides identity churn.
    mockUseUpdateUser.mockImplementation(() => ({...defaultUpdateReturn}));
    mockUseDeleteUser.mockReturnValue({...defaultDeleteReturn});
  });

  describe('inside a project', () => {
    it('returns to the list for a user of another project', async () => {
      mockUseGetUser.mockReturnValue({
        data: {...mockUserData, projectId: 'project-2'},
        isLoading: false,
        error: null,
        refetch: mockRefetch,
      });

      render(
        <ProjectScopeProvider project={{id: 'project-1'}}>
          <UserEditPage />
        </ProjectScopeProvider>,
      );

      await waitFor(() => {
        expect(mockNavigate).toHaveBeenCalledWith('/users', {replace: true});
      });
    });

    it('returns to the list for a user of the organization', async () => {
      render(
        <ProjectScopeProvider project={{id: 'project-1'}}>
          <UserEditPage />
        </ProjectScopeProvider>,
      );

      await waitFor(() => {
        expect(mockNavigate).toHaveBeenCalledWith('/users', {replace: true});
      });
    });

    it('shows a user of the selected project', () => {
      mockUseGetUser.mockReturnValue({
        data: {...mockUserData, projectId: 'project-1'},
        isLoading: false,
        error: null,
        refetch: mockRefetch,
      });

      render(
        <ProjectScopeProvider project={{id: 'project-1'}}>
          <UserEditPage />
        </ProjectScopeProvider>,
      );

      expect(screen.queryByRole('progressbar')).not.toBeInTheDocument();
      expect(mockNavigate).not.toHaveBeenCalledWith('/users', {replace: true});
    });
  });

  describe('Loading and Error States', () => {
    it('displays loading spinner when user data is loading', () => {
      mockUseGetUser.mockReturnValue({
        data: undefined,
        isLoading: true,
        error: null,
        refetch: mockRefetch,
      });

      render(<UserEditPage />);

      expect(screen.getByRole('progressbar')).toBeInTheDocument();
    });

    it('displays loading spinner when schema is loading', () => {
      mockUseGetUserType.mockReturnValue({
        data: undefined,
        isLoading: true,
        error: null,
      });

      render(<UserEditPage />);

      expect(screen.getByRole('progressbar')).toBeInTheDocument();
    });

    it('displays loading spinner when the user type list is loading', () => {
      mockUseGetUserTypes.mockReturnValue({
        data: undefined,
        isLoading: true,
        error: null,
        refetch: mockRefetchUserTypes,
      });

      render(<UserEditPage />);

      expect(screen.getByRole('progressbar')).toBeInTheDocument();
    });

    it('displays error alert when the user type list fails to load', () => {
      mockUseGetUserTypes.mockReturnValue({
        data: undefined,
        isLoading: false,
        error: new Error('User types list failed'),
        refetch: mockRefetchUserTypes,
      });

      render(<UserEditPage />);

      // Resolved through the i18n catalog, not the raw (unlocalized) error message.
      expect(screen.getByText('Failed to load user information')).toBeInTheDocument();
      expect(screen.getByRole('button', {name: /back to users/i})).toBeInTheDocument();
    });

    it('retries the user type list query when Refresh is clicked', async () => {
      const user = userEvent.setup();
      mockUseGetUserTypes.mockReturnValue({
        data: undefined,
        isLoading: false,
        error: new Error('User types list failed'),
        refetch: mockRefetchUserTypes,
      });

      render(<UserEditPage />);

      await user.click(screen.getByRole('button', {name: /refresh/i}));

      expect(mockRefetchUserTypes).toHaveBeenCalledTimes(1);
    });

    it('displays error alert when user fails to load', () => {
      mockUseGetUser.mockReturnValue({
        data: undefined,
        isLoading: false,
        error: new Error('User not found'),
        refetch: mockRefetch,
      });

      render(<UserEditPage />);

      // Resolved through the i18n catalog, not the raw (unlocalized) error message.
      expect(screen.getByText('Failed to load user information')).toBeInTheDocument();
      expect(screen.getByRole('button', {name: /back to users/i})).toBeInTheDocument();
    });

    it('handles navigation error when clicking back button in error state', async () => {
      const user = userEvent.setup();
      const consoleSpy = vi.spyOn(console, 'error').mockImplementation(() => undefined);

      mockUseGetUser.mockReturnValue({
        data: undefined,
        isLoading: false,
        error: new Error('User not found'),
        refetch: mockRefetch,
      });

      mockNavigate.mockRejectedValueOnce(new Error('Navigation failed'));

      render(<UserEditPage />);

      const backButton = screen.getByRole('button', {name: /back to users/i});
      await user.click(backButton);

      await waitFor(() => {
        expect(mockNavigate).toHaveBeenCalledWith('/users');
      });

      consoleSpy.mockRestore();
    });

    it('displays error alert when schema fails to load', () => {
      mockUseGetUserType.mockReturnValue({
        data: undefined,
        isLoading: false,
        error: new Error('Schema not found'),
      });

      render(<UserEditPage />);

      // Resolved through the i18n catalog, not the raw (unlocalized) error message.
      expect(screen.getByText('Failed to load user information')).toBeInTheDocument();
    });

    it('displays the generic fallback message when the error has no mapped code', () => {
      mockUseGetUser.mockReturnValue({
        data: undefined,
        isLoading: false,
        error: new Error(''),
        refetch: mockRefetch,
      });

      render(<UserEditPage />);

      expect(screen.getByText('Failed to load user information')).toBeInTheDocument();
    });

    it('displays warning when user is null but no error', () => {
      mockUseGetUser.mockReturnValue({
        data: undefined,
        isLoading: false,
        error: null,
        refetch: mockRefetch,
      });

      render(<UserEditPage />);

      expect(screen.getByRole('alert')).toHaveTextContent('User not found');
    });

    it('handles navigation error when clicking back button in user not found state', async () => {
      const user = userEvent.setup();
      const consoleSpy = vi.spyOn(console, 'error').mockImplementation(() => undefined);

      mockUseGetUser.mockReturnValue({
        data: undefined,
        isLoading: false,
        error: null,
        refetch: mockRefetch,
      });

      mockNavigate.mockRejectedValueOnce(new Error('Navigation failed'));

      render(<UserEditPage />);

      const backButton = screen.getByRole('button', {name: /back to users/i});
      await user.click(backButton);

      await waitFor(() => {
        expect(mockNavigate).toHaveBeenCalledWith('/users');
      });

      consoleSpy.mockRestore();
    });

    it('displays fallback error message when error messages are undefined', () => {
      mockUseGetUser.mockReturnValue({
        data: undefined,
        isLoading: false,
        error: new Error(),
        refetch: mockRefetch,
      });
      mockUseGetUserType.mockReturnValue({
        data: undefined,
        isLoading: false,
        error: null,
      });

      render(<UserEditPage />);

      expect(screen.getByText('Failed to load user information')).toBeInTheDocument();
    });
  });

  describe('Access status', () => {
    const renderUser = (user: Record<string, unknown>): void => {
      mockUseGetUser.mockReturnValue({
        data: {...mockUserData, ...user},
        isLoading: false,
        error: null,
        refetch: mockRefetch,
      });
      render(<UserEditPage />);
    };

    it('shows the lock banner for a locked user', () => {
      renderUser({status: {value: 'LOCKED'}});

      expect(screen.getByRole('status')).toHaveTextContent('Locked');
      expect(screen.getByRole('status')).toHaveTextContent('The account is locked');
    });

    it('shows no banner for an active user', () => {
      renderUser({});

      expect(screen.queryByRole('status')).not.toBeInTheDocument();
    });

    it('offers the lifecycle action on a writable user', () => {
      renderUser({});

      expect(screen.getByTestId('account-status-action')).toBeInTheDocument();
    });

    // The lifecycle flows change only runtime state, which a declared record keeps too.
    it('offers the lifecycle action on a read-only user', () => {
      renderUser({isReadOnly: true});

      expect(screen.getByTestId('account-status-action')).toBeInTheDocument();
    });

    it('shows the banner below the read-only notice and above the header', () => {
      renderUser({isReadOnly: true, status: {value: 'LOCKED'}});

      const notice = screen.getByText('This resource is read-only and cannot be modified.');
      const banner = screen.getByRole('status');
      expect(banner).toHaveTextContent('Locked');
      expect(notice.compareDocumentPosition(banner) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
      expect(
        banner.compareDocumentPosition(screen.getByTestId('account-status-action')) & Node.DOCUMENT_POSITION_FOLLOWING,
      ).toBeTruthy();
    });

    describe('for the signed-in user', () => {
      const signedInAs = (signedInUser: Record<string, unknown>): void => {
        signedIn.user = signedInUser;
      };

      // The server refuses every lifecycle operation on one's own account.
      it('hides the lifecycle actions on the signed-in user, matched by the token subject', () => {
        signedInAs({sub: 'user123'});
        renderUser({});

        expect(screen.queryByTestId('account-status-action')).not.toBeInTheDocument();
      });

      it('hides the lifecycle actions on the signed-in user, matched by the profile id', () => {
        signedInAs({id: 'user123'});
        renderUser({});

        expect(screen.queryByTestId('account-status-action')).not.toBeInTheDocument();
      });

      it('offers the lifecycle actions on another user', () => {
        signedInAs({id: 'admin-1', sub: 'admin-1'});
        renderUser({});

        expect(screen.getByTestId('account-status-action')).toBeInTheDocument();
      });
    });

    it('hands the users list query to the lifecycle action', () => {
      renderUser({});

      expect(screen.getByTestId('account-status-action')).toHaveAttribute('data-list-query-key', '["users"]');
    });

    it('refetches the user after a lifecycle operation', async () => {
      const user = userEvent.setup();
      renderUser({});

      await user.click(screen.getByTestId('account-status-action'));

      expect(mockRefetch).toHaveBeenCalled();
    });

    it('keeps a suspended user editable', async () => {
      const user = userEvent.setup();
      renderUser({status: {value: 'SUSPENDED'}});

      await user.click(screen.getByRole('tab', {name: 'Attributes'}));
      await user.click(screen.getByText('Edit an attribute'));

      expect(screen.getByRole('button', {name: 'Save'})).toBeEnabled();
    });
  });

  describe('View Mode', () => {
    it('renders user profile page with header', () => {
      render(<UserEditPage />);

      const headings = screen.getAllByRole('heading', {name: 'user123'});
      expect(headings.length).toBeGreaterThanOrEqual(1);
    });

    it('displays basic user information', () => {
      render(<UserEditPage />);

      expect(screen.getAllByText('user123').length).toBeGreaterThanOrEqual(1);
      expect(screen.getByText('Employee')).toBeInTheDocument();
    });

    it('renders the General, Attributes, and Advanced tabs, and the Delete button', async () => {
      const user = userEvent.setup();
      render(<UserEditPage />);

      expect(screen.getAllByRole('tab').map((tab) => tab.textContent)).toEqual([
        'General',
        'Attributes',
        'Roles',
        'Agents',
        'Affiliations',
        'Advanced',
      ]);

      await user.click(screen.getByRole('tab', {name: 'Advanced'}));
      expect(screen.getByRole('button', {name: /^delete$/i})).toBeInTheDocument();
    });

    it("shows the user's roles on the Roles tab", async () => {
      const user = userEvent.setup();
      render(<UserEditPage />);

      expect(screen.queryByTestId('user-roles')).not.toBeInTheDocument();

      await user.click(screen.getByRole('tab', {name: 'Roles'}));
      expect(screen.getByTestId('user-roles')).toHaveAttribute('data-user-id', 'user123');
    });

    it('omits the Advanced tab and offers no Save when the admin may only view users', async () => {
      const user = userEvent.setup();
      render(
        <CapabilitiesProvider capabilities={viewOnly}>
          <UserEditPage />
        </CapabilitiesProvider>,
      );

      expect(screen.queryByRole('tab', {name: 'Advanced'})).not.toBeInTheDocument();

      await user.click(screen.getByRole('tab', {name: 'Attributes'}));
      await user.click(screen.getByText('Edit an attribute'));
      expect(screen.queryByRole('button', {name: 'Save'})).not.toBeInTheDocument();
    });

    it('shows the sessions the host app renders on the Sessions tab', async () => {
      const user = userEvent.setup();
      render(<UserEditPage renderSessions={(userId) => <div data-testid="sessions-panel">{userId}</div>} />);

      await user.click(screen.getByRole('tab', {name: 'Sessions'}));
      expect(screen.getByTestId('sessions-panel')).toHaveTextContent('user123');
    });

    it('omits the Sessions tab when the host app renders no sessions', () => {
      render(<UserEditPage />);

      expect(screen.queryByRole('tab', {name: 'Sessions'})).not.toBeInTheDocument();
    });

    it('shows the read-only attributes summary and QuickCopy on the General tab', () => {
      render(<UserEditPage />);

      expect(screen.getByTestId('quick-copy')).toBeInTheDocument();
      expect(screen.getByTestId('attributes-summary')).toBeInTheDocument();
      expect(screen.queryByTestId('edit-user-attributes')).not.toBeInTheDocument();
    });

    it("lists the user's owned agents on an Agents tab before Affiliations", async () => {
      const user = userEvent.setup();
      render(<UserEditPage />);

      const names = screen.getAllByRole('tab').map((tab) => tab.textContent);
      expect(names.indexOf('Agents')).toBe(names.indexOf('Affiliations') - 1);
      expect(screen.queryByTestId('owned-agents')).not.toBeInTheDocument();

      await user.click(screen.getByRole('tab', {name: 'Agents'}));

      expect(screen.getByTestId('owned-agents')).toHaveAttribute('data-user-id', 'user123');
    });

    it('navigates back when Back button is clicked', async () => {
      const user = userEvent.setup();
      render(<UserEditPage />);

      const backButton = screen.getByRole('button', {name: /back to users/i});
      await user.click(backButton);

      await waitFor(() => {
        expect(mockNavigate).toHaveBeenCalledWith('/users');
      });
    });

    it('handles navigation error when back button is clicked', async () => {
      const user = userEvent.setup();
      const consoleSpy = vi.spyOn(console, 'error').mockImplementation(() => undefined);
      mockNavigate.mockRejectedValueOnce(new Error('Navigation failed'));

      render(<UserEditPage />);

      const backButton = screen.getByRole('button', {name: /back to users/i});
      await user.click(backButton);

      await waitFor(() => {
        expect(mockNavigate).toHaveBeenCalledWith('/users');
      });

      consoleSpy.mockRestore();
    });
  });

  describe('Attributes tab', () => {
    it('switches to the Attributes tab content when clicked', async () => {
      const user = userEvent.setup();
      render(<UserEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Attributes'}));

      expect(screen.getByTestId('edit-user-attributes')).toBeInTheDocument();
    });

    it('surfaces the page-level unsaved-changes bar when an attribute is edited', async () => {
      const user = userEvent.setup();
      render(<UserEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Attributes'}));
      await user.click(screen.getByText('Edit an attribute'));

      expect(screen.getByText('You have unsaved changes')).toBeInTheDocument();
      expect(screen.getByRole('button', {name: 'Save'})).toBeInTheDocument();
      expect(screen.getByRole('button', {name: 'Reset'})).toBeInTheDocument();
    });

    it('hides the unsaved-changes bar when attributes are manually reverted to the saved values', async () => {
      const user = userEvent.setup();
      render(<UserEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Attributes'}));
      await user.click(screen.getByText('Edit an attribute'));
      expect(screen.getByText('You have unsaved changes')).toBeInTheDocument();

      await user.click(screen.getByText('Revert attributes'));
      expect(screen.queryByText('You have unsaved changes')).not.toBeInTheDocument();
    });

    it('does not submit if user ouId is missing', async () => {
      const user = userEvent.setup();
      mockUseGetUser.mockReturnValue({
        data: {...mockUserData, ouId: undefined as unknown as string},
        isLoading: false,
        error: null,
        refetch: mockRefetch,
      });

      render(<UserEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Attributes'}));
      await user.click(screen.getByText('Edit an attribute'));
      await user.click(screen.getByRole('button', {name: 'Save'}));

      await waitFor(() => {
        expect(mockUpdateMutateAsync).not.toHaveBeenCalled();
      });
    });

    it('does not submit if user type is missing', async () => {
      const user = userEvent.setup();
      mockUseGetUser.mockReturnValue({
        data: {...mockUserData, type: undefined as unknown as string},
        isLoading: false,
        error: null,
        refetch: mockRefetch,
      });

      render(<UserEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Attributes'}));
      await user.click(screen.getByText('Edit an attribute'));
      await user.click(screen.getByRole('button', {name: 'Save'}));

      await waitFor(() => {
        expect(mockUpdateMutateAsync).not.toHaveBeenCalled();
      });
    });

    it('successfully updates the user with the staged attribute edit', async () => {
      const user = userEvent.setup();
      render(<UserEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Attributes'}));
      await user.click(screen.getByText('Edit an attribute'));
      await user.click(screen.getByRole('button', {name: 'Save'}));

      await waitFor(() => {
        expect(mockUpdateMutateAsync).toHaveBeenCalledWith({
          userId: 'user123',
          data: {
            ouId: 'test-ou',
            type: 'employee',
            attributes: {department: 'sales'},
          },
        });
      });
    });

    it('drops a staged optional attribute whose value no longer matches the schema', async () => {
      const user = userEvent.setup();
      // department is optional and typed number, but the staged value is the string 'sales'.
      mockUseGetUserType.mockReturnValue({
        data: {...mockSchemaData, schema: {...mockSchemaData.schema, department: {type: 'number'}}},
        isLoading: false,
        error: null,
      });

      render(<UserEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Attributes'}));
      await user.click(screen.getByText('Edit an attribute'));
      await user.click(screen.getByRole('button', {name: 'Save'}));

      await waitFor(() => {
        expect(mockUpdateMutateAsync).toHaveBeenCalledWith({
          userId: 'user123',
          data: {ouId: 'test-ou', type: 'employee', attributes: {}},
        });
      });
    });

    it('keeps a required attribute even when its value no longer matches the schema', async () => {
      const user = userEvent.setup();
      // department is required, so the mismatched value is kept for the backend to reject.
      mockUseGetUserType.mockReturnValue({
        data: {...mockSchemaData, schema: {...mockSchemaData.schema, department: {type: 'number', required: true}}},
        isLoading: false,
        error: null,
      });

      render(<UserEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Attributes'}));
      await user.click(screen.getByText('Edit an attribute'));
      await user.click(screen.getByRole('button', {name: 'Save'}));

      await waitFor(() => {
        expect(mockUpdateMutateAsync).toHaveBeenCalledWith({
          userId: 'user123',
          data: {ouId: 'test-ou', type: 'employee', attributes: {department: 'sales'}},
        });
      });
    });

    it('keeps the user organization unit when the user type declares a different one', async () => {
      const user = userEvent.setup();
      mockUseGetUser.mockReturnValue({
        data: {...mockUserData, ouId: 'sub-ou'},
        isLoading: false,
        error: null,
        refetch: mockRefetch,
      });
      mockUseGetUserTypes.mockReturnValue({
        data: {...mockSchemasData, types: [{...mockSchemasData.types[0], ouId: 'default-ou'}]},
        isLoading: false,
        error: null,
        refetch: mockRefetchUserTypes,
      });

      render(<UserEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Attributes'}));
      await user.click(screen.getByText('Edit an attribute'));
      await user.click(screen.getByRole('button', {name: 'Save'}));

      await waitFor(() => {
        expect(mockUpdateMutateAsync).toHaveBeenCalledWith({
          userId: 'user123',
          data: {
            ouId: 'sub-ou',
            type: 'employee',
            attributes: {department: 'sales'},
          },
        });
      });
    });

    it('sends the user organization unit when the user type declares none', async () => {
      const user = userEvent.setup();
      mockUseGetUserTypes.mockReturnValue({
        data: {...mockSchemasData, types: [{...mockSchemasData.types[0], ouId: ''}]},
        isLoading: false,
        error: null,
        refetch: mockRefetchUserTypes,
      });

      render(<UserEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Attributes'}));
      await user.click(screen.getByText('Edit an attribute'));
      await user.click(screen.getByRole('button', {name: 'Save'}));

      await waitFor(() => {
        expect(mockUpdateMutateAsync).toHaveBeenCalledWith({
          userId: 'user123',
          data: {
            ouId: 'test-ou',
            type: 'employee',
            attributes: {department: 'sales'},
          },
        });
      });
    });

    it('hands the Attributes tab one stable onFieldChange across re-renders', async () => {
      // A new callback per render refired the tab's staging effect until React stopped
      // committing renders at all, which is what broke navigation.
      const user = userEvent.setup();
      render(<UserEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Attributes'}));
      await user.click(screen.getByText('Edit an attribute'));

      expect(stagingCallbackIdentities.size).toBe(1);
    });

    it('resets a failed save mutation as soon as another field changes', async () => {
      const user = userEvent.setup();
      const mockReset = vi.fn();
      mockUseUpdateUser.mockImplementation(() => ({
        ...defaultUpdateReturn,
        error: new Error('Boom'),
        isError: true,
        reset: mockReset,
      }));

      render(<UserEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Attributes'}));
      await user.click(screen.getByText('Edit an attribute'));

      expect(mockReset).toHaveBeenCalled();
    });

    it('hides the unsaved-changes bar after a successful save', async () => {
      const user = userEvent.setup();
      render(<UserEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Attributes'}));
      await user.click(screen.getByText('Edit an attribute'));
      await user.click(screen.getByRole('button', {name: 'Save'}));

      await waitFor(() => {
        expect(screen.queryByText('You have unsaved changes')).not.toBeInTheDocument();
      });
    });

    it('keeps the bar up, saving, until the refetch after the update has finished', async () => {
      const user = userEvent.setup();
      let finishRefetch: () => void = () => undefined;
      mockRefetch.mockImplementation(
        () =>
          new Promise((resolve) => {
            finishRefetch = () => resolve({});
          }),
      );
      render(<UserEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Attributes'}));
      await user.click(screen.getByText('Edit an attribute'));
      await user.click(screen.getByRole('button', {name: 'Save'}));

      await waitFor(() => expect(mockRefetch).toHaveBeenCalled());
      expect(screen.getByText('You have unsaved changes')).toBeInTheDocument();
      expect(screen.getByRole('button', {name: 'Saving…'})).toBeDisabled();

      finishRefetch();

      await waitFor(() => {
        expect(screen.queryByText('You have unsaved changes')).not.toBeInTheDocument();
      });
    });

    it('clears the staged edit and hides the bar when Reset is clicked', async () => {
      const user = userEvent.setup();
      render(<UserEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Attributes'}));
      await user.click(screen.getByText('Edit an attribute'));
      await user.click(screen.getByRole('button', {name: 'Reset'}));

      expect(screen.queryByText('You have unsaved changes')).not.toBeInTheDocument();
      expect(mockUpdateMutateAsync).not.toHaveBeenCalled();
    });

    it('disables Save and Reset while saving', async () => {
      const user = userEvent.setup();
      const neverResolvingUpdate = vi.fn().mockImplementation(() => new Promise(() => null));
      mockUseUpdateUser.mockReturnValue({
        ...defaultUpdateReturn,
        mutateAsync: neverResolvingUpdate,
        isPending: true,
      });

      render(<UserEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Attributes'}));
      await user.click(screen.getByText('Edit an attribute'));

      expect(screen.getByRole('button', {name: 'Saving…'})).toBeDisabled();
    });

    it('logs an error when the update fails', async () => {
      const user = userEvent.setup();
      const error = new Error('Update failed');
      const failingUpdateMutateAsync = vi.fn().mockRejectedValue(error);
      mockUseUpdateUser.mockReturnValue({
        ...defaultUpdateReturn,
        mutateAsync: failingUpdateMutateAsync,
      });

      render(<UserEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Attributes'}));
      await user.click(screen.getByText('Edit an attribute'));
      await user.click(screen.getByRole('button', {name: 'Save'}));

      await waitFor(() => {
        expect(mockLoggerError).toHaveBeenCalledWith('Failed to update user', {error});
      });
    });
  });

  describe('Credentials tab', () => {
    const schemaWithCredentials: ApiUserType = {
      id: 'employee',
      handle: 'employee',
      displayName: 'Employee',
      schema: {
        username: {type: 'string', required: true},
        password: {type: 'string', required: true, credential: true},
        pin: {type: 'string', credential: true},
      },
    };

    it('does not render a Credentials tab when the schema has no credential fields', () => {
      render(<UserEditPage />);

      expect(screen.queryByRole('tab', {name: 'Credentials'})).not.toBeInTheDocument();
    });

    it('renders a Credentials tab when the schema has credential fields', () => {
      mockUseGetUserType.mockReturnValue({
        data: schemaWithCredentials,
        isLoading: false,
        error: null,
      });

      render(<UserEditPage />);

      expect(screen.getAllByRole('tab').map((tab) => tab.textContent)).toEqual([
        'General',
        'Attributes',
        'Credentials',
        'Roles',
        'Agents',
        'Affiliations',
        'Advanced',
      ]);
    });

    it('does not render a Credentials tab for a read-only user, even with credential fields', () => {
      mockUseGetUser.mockReturnValue({
        data: {...mockUserData, isReadOnly: true},
        isLoading: false,
        error: null,
        refetch: mockRefetch,
      });
      mockUseGetUserType.mockReturnValue({
        data: schemaWithCredentials,
        isLoading: false,
        error: null,
      });

      render(<UserEditPage />);

      expect(screen.queryByRole('tab', {name: 'Credentials'})).not.toBeInTheDocument();
    });

    it('keeps the Credentials tab for a suspended user', () => {
      mockUseGetUser.mockReturnValue({
        data: {...mockUserData, status: {value: 'SUSPENDED'}},
        isLoading: false,
        error: null,
        refetch: mockRefetch,
      });
      mockUseGetUserType.mockReturnValue({
        data: schemaWithCredentials,
        isLoading: false,
        error: null,
      });

      render(<UserEditPage />);

      expect(screen.getByRole('tab', {name: 'Credentials'})).toBeInTheDocument();
    });

    it('passes the userId and derived credential fields to CredentialsTabPanel when selected', async () => {
      const user = userEvent.setup();
      mockUseGetUserType.mockReturnValue({
        data: schemaWithCredentials,
        isLoading: false,
        error: null,
      });

      render(<UserEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Credentials'}));

      const panel = screen.getByTestId('credentials-tab-panel');
      expect(panel).toHaveAttribute('data-user-id', 'user123');
      expect(panel).toHaveTextContent('password,pin');
    });

    // The flow resets only a text credential, so a number credential gets no reset link.
    it('offers a reset link only for text credentials, and passes the access status', async () => {
      const user = userEvent.setup();
      mockUseGetUser.mockReturnValue({
        data: {...mockUserData, status: {value: 'SUSPENDED'}},
        isLoading: false,
        error: null,
        refetch: mockRefetch,
      });
      mockUseGetUserType.mockReturnValue({
        data: {
          ...schemaWithCredentials,
          schema: {...schemaWithCredentials.schema, pin: {type: 'number', credential: true}},
        },
        isLoading: false,
        error: null,
      });

      render(<UserEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Credentials'}));

      const panel = screen.getByTestId('credentials-tab-panel');
      expect(panel).toHaveTextContent('password,pin');
      expect(panel).toHaveAttribute('data-reset-link-fields', 'password');
      expect(panel).toHaveAttribute('data-access-status', 'SUSPENDED');
    });
  });

  describe('Affiliations tab', () => {
    it('shows the Affiliations tab for a read-only user, since a declared user can still be shared on', () => {
      mockUseGetUser.mockReturnValue({
        data: {...mockUserData, isReadOnly: true},
        isLoading: false,
        error: null,
        refetch: mockRefetch,
      });

      render(<UserEditPage />);

      expect(screen.getByRole('tab', {name: 'Affiliations'})).toBeInTheDocument();
    });

    it('shows the affiliation settings when the tab is opened', async () => {
      const user = userEvent.setup();
      render(<UserEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Affiliations'}));

      expect(screen.getByRole('tab', {name: 'Affiliations'})).toHaveAttribute('aria-selected', 'true');
      expect(screen.getByTestId('user-organization-access')).toBeInTheDocument();
    });

    it('saves a sharing change through the page bar, without touching the user', async () => {
      const user = userEvent.setup();
      mockAccess.hasChanges = true;
      mockAccess.save.mockResolvedValue(undefined);

      render(<UserEditPage />);
      await user.click(screen.getByRole('button', {name: 'Save'}));

      expect(mockAccess.save).toHaveBeenCalled();
      expect(mockUpdateMutateAsync).not.toHaveBeenCalled();
    });

    it('hides the Affiliations tab from an admin who may not read sharing policies', () => {
      render(
        <CapabilitiesProvider
          capabilities={{can: (_resource: string, action = 'view') => !action.startsWith('sharing:'), isLoading: false}}
        >
          <UserEditPage />
        </CapabilitiesProvider>,
      );

      expect(screen.queryByRole('tab', {name: 'Affiliations'})).not.toBeInTheDocument();
      expect(mockUseOrganizationAccess).toHaveBeenLastCalledWith(expect.objectContaining({enabled: false}));
    });

    it('shows the affiliations read-only to an admin who may update the user but not change its sharing', async () => {
      const user = userEvent.setup();
      render(
        <CapabilitiesProvider
          capabilities={{
            can: (_resource: string, action = 'view') => !action.startsWith('sharing:') || action === 'sharing:view',
            isLoading: false,
          }}
        >
          <UserEditPage />
        </CapabilitiesProvider>,
      );

      await user.click(screen.getByRole('tab', {name: 'Affiliations'}));

      expect(screen.getByTestId('user-organization-access')).toHaveAttribute('data-read-only', 'true');
    });

    const sharingOnly = {
      can: (_resource: string, action = 'view') => action === 'view' || action.startsWith('sharing:'),
      isLoading: false,
    };

    it('lets an admin who may only change the sharing save it', async () => {
      const user = userEvent.setup();
      mockAccess.hasChanges = true;
      mockAccess.save.mockResolvedValue(undefined);
      render(
        <CapabilitiesProvider capabilities={sharingOnly}>
          <UserEditPage />
        </CapabilitiesProvider>,
      );

      await user.click(screen.getByRole('tab', {name: 'Affiliations'}));
      expect(screen.getByTestId('user-organization-access')).toHaveAttribute('data-read-only', 'false');
      await user.click(screen.getByRole('button', {name: 'Save'}));

      expect(mockAccess.save).toHaveBeenCalled();
      expect(mockUpdateMutateAsync).not.toHaveBeenCalled();
    });

    it('saves the sharing without the user when read-only attributes were staged', async () => {
      const user = userEvent.setup();
      mockAccess.hasChanges = true;
      mockAccess.save.mockResolvedValue(undefined);
      render(
        <CapabilitiesProvider capabilities={sharingOnly}>
          <UserEditPage />
        </CapabilitiesProvider>,
      );

      await user.click(screen.getByRole('tab', {name: 'Attributes'}));
      await user.click(screen.getByRole('button', {name: 'Edit an attribute'}));
      await user.click(screen.getByRole('button', {name: 'Save'}));

      expect(mockAccess.save).toHaveBeenCalled();
      expect(mockUpdateMutateAsync).not.toHaveBeenCalled();
    });

    it('discards the sharing draft on Reset', async () => {
      const user = userEvent.setup();
      mockAccess.hasChanges = true;

      render(<UserEditPage />);
      await user.click(screen.getByRole('button', {name: 'Reset'}));

      expect(mockAccess.reset).toHaveBeenCalled();
    });

    it('keeps Save and Reset disabled until the whole save has finished', async () => {
      const user = userEvent.setup();
      mockAccess.hasChanges = true;
      let finishSave: () => void = () => undefined;
      mockAccess.save.mockReturnValueOnce(
        new Promise<void>((resolve) => {
          finishSave = resolve;
        }),
      );

      render(<UserEditPage />);
      await user.click(screen.getByRole('button', {name: 'Save'}));

      // A Reset now would discard a draft the running save still sends; a second Save would send it twice.
      expect(screen.getByRole('button', {name: 'Reset'})).toBeDisabled();
      expect(screen.getByRole('button', {name: /Saving/})).toBeDisabled();

      finishSave();
      await waitFor(() => expect(screen.getByRole('button', {name: 'Reset'})).not.toBeDisabled());
      expect(mockAccess.save).toHaveBeenCalledTimes(1);
    });
  });

  describe('Delete Functionality', () => {
    it('opens delete confirmation dialog when Delete button is clicked', async () => {
      const user = userEvent.setup();
      render(<UserEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Advanced'}));

      const deleteButton = screen.getByRole('button', {name: /^delete$/i});
      await user.click(deleteButton);

      await waitFor(() => {
        const dialog = screen.getByRole('dialog');
        expect(dialog).toBeInTheDocument();
        expect(within(dialog).getByText('Delete user')).toBeInTheDocument();
        expect(within(dialog).getByText(/Are you sure you want to delete this user/i)).toBeInTheDocument();
      });
    });

    it('calls mutateAsync with correct userId when delete is confirmed', async () => {
      const user = userEvent.setup();

      render(<UserEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Advanced'}));
      await user.click(screen.getByRole('button', {name: /^delete$/i}));

      const dialog = screen.getByRole('dialog');
      const confirmButton = within(dialog).getByRole('button', {name: /^delete$/i});
      await user.click(confirmButton);

      await waitFor(() => {
        expect(mockDeleteMutate).toHaveBeenCalledWith('user123', expect.any(Object));
      });
    });

    it('closes delete dialog when Cancel is clicked', async () => {
      const user = userEvent.setup();
      render(<UserEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Advanced'}));
      await user.click(screen.getByRole('button', {name: /^delete$/i}));

      const dialog = screen.getByRole('dialog');
      const cancelButton = within(dialog).getByRole('button', {name: /cancel/i});
      await user.click(cancelButton);

      await waitFor(() => {
        expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
      });
    });

    it('successfully deletes user and navigates to users list', async () => {
      const user = userEvent.setup();

      render(<UserEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Advanced'}));
      await user.click(screen.getByRole('button', {name: /^delete$/i}));

      const dialog = screen.getByRole('dialog');
      const confirmButton = within(dialog).getByRole('button', {name: /^delete$/i});
      await user.click(confirmButton);

      await waitFor(() => {
        expect(mockDeleteMutate).toHaveBeenCalledWith('user123', expect.any(Object));
        expect(mockNavigate).toHaveBeenCalledWith('/users');
      });
    });

    it('displays delete error in dialog', async () => {
      const user = userEvent.setup();
      const deleteError = new Error('Failed to delete user');
      mockDeleteMutate.mockImplementation((_userId: string, options?: {onError?: (err: Error) => void}) => {
        options?.onError?.(deleteError);
      });

      render(<UserEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Advanced'}));
      await user.click(screen.getByRole('button', {name: /^delete$/i}));

      const dialog = screen.getByRole('dialog');
      const confirmButton = within(dialog).getByRole('button', {name: /^delete$/i});
      await user.click(confirmButton);

      await waitFor(() => {
        expect(within(dialog).getByText('Failed to delete user. Please try again.')).toBeInTheDocument();
      });
    });

    it('disables buttons during deletion', async () => {
      const user = userEvent.setup();
      mockUseDeleteUser.mockReturnValue({
        ...defaultDeleteReturn,
        isPending: true,
        isIdle: false,
      });

      render(<UserEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Advanced'}));
      await user.click(screen.getByRole('button', {name: /^delete$/i}));

      const dialog = screen.getByRole('dialog');
      expect(within(dialog).getByRole('button', {name: /deleting.../i})).toBeDisabled();
      expect(within(dialog).getByRole('button', {name: /cancel/i})).toBeDisabled();
    });

    it('shows error message when delete fails', async () => {
      const user = userEvent.setup();
      const error = new Error('Delete failed');

      mockDeleteMutate.mockImplementation((_userId: string, options?: {onError?: (err: Error) => void}) => {
        options?.onError?.(error);
      });

      render(<UserEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Advanced'}));
      await user.click(screen.getByRole('button', {name: /^delete$/i}));

      const dialog = screen.getByRole('dialog');
      const confirmButton = within(dialog).getByRole('button', {name: /^delete$/i});
      await user.click(confirmButton);

      await waitFor(() => {
        expect(within(dialog).getByText('Failed to delete user. Please try again.')).toBeInTheDocument();
      });
    });

    it('keeps dialog open after delete error so user can retry', async () => {
      const user = userEvent.setup();
      mockDeleteMutate.mockImplementation((_userId: string, options?: {onError?: (err: Error) => void}) => {
        options?.onError?.(new Error('Delete failed'));
      });

      render(<UserEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Advanced'}));
      await user.click(screen.getByRole('button', {name: /^delete$/i}));

      const dialog = screen.getByRole('dialog');
      const confirmButton = within(dialog).getByRole('button', {name: /^delete$/i});
      await user.click(confirmButton);

      await waitFor(() => {
        expect(screen.getByRole('dialog')).toBeInTheDocument();
        expect(within(dialog).getByText('Failed to delete user. Please try again.')).toBeInTheDocument();
      });
    });
  });
});
