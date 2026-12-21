// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import userEvent from '@testing-library/user-event';
import type {ResourcePermissions} from '@thunderid/configure-resource-servers';
import {ProjectScopeProvider} from '@thunderid/configure-projects';
import {CapabilitiesProvider, RoutesProvider} from '@thunderid/contexts';
import {fireEvent, render, screen, waitFor} from '@thunderid/test-utils';
import type {NavigateFunction} from 'react-router';
import {describe, it, expect, vi, beforeEach, afterEach} from 'vitest';
import EditOrganizationAccessSettings from '../../components/edit-role/organization-access/EditOrganizationAccessSettings';
import type {UpdateRoleRequest} from '../../models/requests';
import type {Role} from '../../models/role';
import RoleEditPage from '../RoleEditPage';

// Mock dependencies
vi.mock('../../api/useGetRole');
vi.mock('../../api/useUpdateRole');

vi.mock('@tanstack/react-query', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-query')>();
  return {
    ...actual,
    useIsMutating: vi.fn().mockReturnValue(0),
  };
});

vi.mock('../../components/RoleDeleteDialog', () => ({
  default: ({open}: {open: boolean}) => (open ? <div data-testid="delete-dialog">Delete Dialog</div> : null),
}));

vi.mock('../../components/edit-role/general-settings/EditGeneralSettings', () => ({
  default: () => <div data-testid="edit-general-settings" />,
}));

vi.mock('../../components/edit-role/advanced-settings/EditAdvancedSettings', () => ({
  default: ({onDeleteClick = undefined}: {onDeleteClick?: () => void}) => (
    <div data-testid="edit-advanced-settings">
      {onDeleteClick && (
        <button type="button" onClick={onDeleteClick}>
          Delete
        </button>
      )}
    </div>
  ),
}));

const mockOrganizationAccess = vi.hoisted(() => ({
  hasChanges: false,
  save: vi.fn(),
  reset: vi.fn(),
  isSaving: false,
  saveError: null as Error | null,
}));

const mockUseOrganizationAccess = vi.hoisted(() => vi.fn());

vi.mock('@thunderid/configure-resource-sharing', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/configure-resource-sharing')>()),
  useOrganizationAccess: mockUseOrganizationAccess,
}));

vi.mock('../../components/edit-role/organization-access/EditOrganizationAccessSettings', () => ({
  default: vi.fn(() => <div data-testid="organization-access-settings" />),
}));

vi.mock('../../components/edit-role/assignments-settings/EditAssignmentsSettings', () => ({
  default: ({isReadOnly = false}: {isReadOnly?: boolean}) => (
    <div data-testid="edit-assignments-settings" data-readonly={String(isReadOnly)}>
      Assignments Settings
    </div>
  ),
}));

vi.mock('../../components/edit-role/permissions-settings/EditPermissionsSettings', () => ({
  default: ({
    permissions,
    onPermissionsChange,
  }: {
    permissions: ResourcePermissions[];
    onPermissionsChange: (p: ResourcePermissions[]) => void;
    isReadOnly?: boolean;
  }) => (
    <div data-testid="permissions-settings">
      <span data-testid="permissions-selected">{JSON.stringify(permissions)}</span>
      <button
        type="button"
        data-testid="permissions-change"
        onClick={() => onPermissionsChange([{resourceServerId: 'rs-1', permissions: ['a', 'b']}])}
      >
        Change
      </button>
      <button
        type="button"
        data-testid="permissions-restore"
        onClick={() => onPermissionsChange([{resourceServerId: 'rs-1', permissions: ['a']}])}
      >
        Restore
      </button>
    </div>
  ),
}));

vi.mock('@thunderid/components', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/components')>()),
  CopyableId: vi.fn(() => null),
  PageLoadingAnimation: vi.fn(() => <div data-testid="page-loading-animation" />),
  UnsavedChangesBar: vi.fn(
    ({
      message,
      resetLabel,
      saveLabel,
      savingLabel,
      isSaving,
      saveDisabled,
      error,
      onReset,
      onSave,
    }: {
      message: string;
      resetLabel: string;
      saveLabel: string;
      savingLabel: string;
      isSaving: boolean;
      saveDisabled?: boolean;
      error?: string;
      onReset: () => void;
      onSave: () => void;
    }) => (
      <div data-testid="unsaved-changes-bar">
        {error && <div role="alert">{error}</div>}
        <span>{message}</span>
        <button type="button" onClick={onReset}>
          {resetLabel}
        </button>
        <button type="button" onClick={onSave} disabled={isSaving || saveDisabled}>
          {isSaving ? savingLabel : saveLabel}
        </button>
      </div>
    ),
  ),
}));

vi.mock('react-router', async () => {
  const actual = await vi.importActual('react-router');
  return {
    ...actual,
    useParams: vi.fn(),
    useNavigate: vi.fn(),
    Link: ({children, to}: {children: React.ReactNode; to: string}) => <a href={to}>{children}</a>,
  };
});

vi.mock('@thunderid/logger/react', () => ({
  useLogger: () => ({
    error: vi.fn(),
    info: vi.fn(),
    warn: vi.fn(),
    debug: vi.fn(),
  }),
}));

const mockShowToast = vi.fn();

vi.mock('@thunderid/contexts', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@thunderid/contexts')>();
  return {
    ...actual,
    useToast: () => ({showToast: mockShowToast}),
  };
});

const {default: useGetRole} = await import('../../api/useGetRole');
const {default: useUpdateRole} = await import('../../api/useUpdateRole');
const {useParams, useNavigate} = await import('react-router');
const {useIsMutating} = await import('@tanstack/react-query');

const viewOnly = {
  can: (_resource: string, action = 'view') => action === 'view',
  isLoading: false,
};

describe('RoleEditPage', () => {
  let mockNavigate: ReturnType<typeof vi.fn>;

  const mockRole: Role = {
    id: 'role-1',
    name: 'Admin Role',
    description: 'Administrator role',
    ouId: 'ou-1',
    permissions: [{resourceServerId: 'rs-1', permissions: ['a']}],
  };

  beforeEach(() => {
    mockNavigate = vi.fn();

    vi.mocked(useParams).mockReturnValue({roleId: 'role-1'});
    vi.mocked(useNavigate).mockReturnValue(mockNavigate as unknown as NavigateFunction);
    vi.mocked(useIsMutating).mockReturnValue(0);
    mockOrganizationAccess.hasChanges = false;
    mockOrganizationAccess.isSaving = false;
    mockOrganizationAccess.saveError = null;
    mockOrganizationAccess.save.mockReset().mockResolvedValue(undefined);
    mockOrganizationAccess.reset.mockReset();
    mockUseOrganizationAccess.mockReset().mockReturnValue(mockOrganizationAccess);

    vi.mocked(useGetRole).mockReturnValue({
      data: mockRole,
      isLoading: false,
      error: null,
      refetch: vi.fn(),
    } as unknown as ReturnType<typeof useGetRole>);

    vi.mocked(useUpdateRole).mockReturnValue({
      mutate: vi.fn(),
      mutateAsync: vi.fn(),
      isPending: false,
      isError: false,
      isSuccess: false,
      error: null,
      data: undefined,
      reset: vi.fn(),
      context: undefined,
      failureCount: 0,
      failureReason: null,
      isIdle: true,
      isPaused: false,
      status: 'idle',
      submittedAt: 0,
      variables: undefined,
    });
  });

  afterEach(() => {
    vi.clearAllMocks();
  });

  describe('Loading State', () => {
    it('should show CircularProgress while loading', () => {
      vi.mocked(useGetRole).mockReturnValue({
        data: undefined,
        isLoading: true,
        error: null,
        refetch: vi.fn(),
      } as unknown as ReturnType<typeof useGetRole>);

      render(<RoleEditPage />);

      expect(screen.getByTestId('page-loading-animation')).toBeInTheDocument();
    });
  });

  describe('Error State', () => {
    it('should show the error in place of the page content, with a way back', () => {
      vi.mocked(useGetRole).mockReturnValue({
        data: undefined,
        isLoading: false,
        error: new Error('Failed to load'),
        refetch: vi.fn(),
      } as unknown as ReturnType<typeof useGetRole>);

      render(<RoleEditPage />);

      expect(screen.getByText('Failed to load role')).toBeInTheDocument();
      expect(screen.getByRole('button', {name: 'Back to roles'})).toBeInTheDocument();
    });
  });

  describe('Rendering (with role data)', () => {
    it('should display role name in header', () => {
      render(<RoleEditPage />);

      expect(screen.getByText('Admin Role')).toBeInTheDocument();
    });

    it('should render role description', () => {
      render(<RoleEditPage />);

      expect(screen.getByText('Administrator role')).toBeInTheDocument();
    });

    it('should render five tabs', () => {
      render(<RoleEditPage />);

      const tabs = screen.getAllByRole('tab');
      expect(tabs).toHaveLength(5);
    });

    it('should show General tab panel by default', () => {
      render(<RoleEditPage />);

      expect(screen.getByTestId('edit-general-settings')).toBeInTheDocument();
    });
  });

  describe('Tab Navigation', () => {
    it('shows the permissions tab between General and Assignments', async () => {
      const user = userEvent.setup();
      render(<RoleEditPage />);

      const tabs = await screen.findAllByRole('tab');
      expect(tabs.map((tab) => tab.textContent)).toEqual([
        'General',
        'Permissions',
        'Assignments',
        'Organization Access',
        'Advanced',
      ]);

      await user.click(tabs[1]);
      expect(screen.getByTestId('permissions-settings')).toBeInTheDocument();
    });

    it('should switch to Assignments tab panel when Assignments tab clicked', async () => {
      const user = userEvent.setup();
      render(<RoleEditPage />);

      const tabs = screen.getAllByRole('tab');
      await user.click(tabs[2]);

      expect(screen.getByTestId('edit-assignments-settings')).toBeInTheDocument();
    });
  });

  describe('Save Error Flow', () => {
    it('should display the generic error inline in the save bar, not a toast', async () => {
      const user = userEvent.setup();
      vi.mocked(useUpdateRole).mockReturnValue({
        mutate: vi.fn(),
        mutateAsync: vi.fn(),
        isPending: false,
        isError: true,
        isSuccess: false,
        error: new Error('Request failed'),
        data: undefined,
        reset: vi.fn(),
        context: undefined,
        failureCount: 1,
        failureReason: null,
        isIdle: false,
        isPaused: false,
        status: 'error',
        submittedAt: 0,
        variables: undefined,
      } as unknown as ReturnType<typeof useUpdateRole>);

      render(<RoleEditPage />);

      const nameEditButton = screen.getByRole('button', {name: 'Edit role name'});
      await user.click(nameEditButton);

      const nameInput = screen.getByRole('textbox');
      await user.clear(nameInput);
      await user.type(nameInput, 'New Name');
      await user.tab();

      await waitFor(() => {
        expect(screen.getByText('Failed to update role. Please try again.')).toBeInTheDocument();
      });
      expect(mockShowToast).not.toHaveBeenCalled();
    });

    it('should display the mapped error inline when the role name conflicts on save', async () => {
      const user = userEvent.setup();
      const error = new Error('Request failed') as Error & {response?: {data?: {code: string}}};
      error.response = {data: {code: 'ROL-1004'}};
      vi.mocked(useUpdateRole).mockReturnValue({
        mutate: vi.fn(),
        mutateAsync: vi.fn(),
        isPending: false,
        isError: true,
        isSuccess: false,
        error,
        data: undefined,
        reset: vi.fn(),
        context: undefined,
        failureCount: 1,
        failureReason: null,
        isIdle: false,
        isPaused: false,
        status: 'error',
        submittedAt: 0,
        variables: undefined,
      } as unknown as ReturnType<typeof useUpdateRole>);

      render(<RoleEditPage />);

      const nameEditButton = screen.getByRole('button', {name: 'Edit role name'});
      await user.click(nameEditButton);

      const nameInput = screen.getByRole('textbox');
      await user.clear(nameInput);
      await user.type(nameInput, 'New Name');
      await user.tab();

      await waitFor(() => {
        expect(
          screen.getByText('A role with this name already exists in this organization unit. Choose a different name.'),
        ).toBeInTheDocument();
      });
      expect(mockShowToast).not.toHaveBeenCalled();
    });
  });

  describe('Delete flow', () => {
    it('should open delete dialog when delete is triggered', async () => {
      const user = userEvent.setup();
      render(<RoleEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Advanced'}));

      const deleteButton = screen.getByRole('button', {name: 'Delete'});
      await user.click(deleteButton);

      expect(screen.getByTestId('delete-dialog')).toBeInTheDocument();
    });
  });

  describe('without write access', () => {
    it('should hide delete and the name edit, and lock assignments, when the admin may only view roles', async () => {
      const user = userEvent.setup();
      render(
        <CapabilitiesProvider capabilities={viewOnly}>
          <RoleEditPage />
        </CapabilitiesProvider>,
      );

      expect(screen.queryByRole('tab', {name: 'Advanced'})).not.toBeInTheDocument();

      await user.click(screen.getByRole('tab', {name: 'Assignments'}));
      expect(screen.getByTestId('edit-assignments-settings')).toHaveAttribute('data-readonly', 'true');

      expect(screen.queryByRole('button', {name: 'Edit role name'})).not.toBeInTheDocument();
    });
  });

  describe('a role shared into the organization unit', () => {
    it('should lock the role and its assignments', async () => {
      const user = userEvent.setup();
      vi.mocked(useGetRole).mockReturnValue({
        data: {...mockRole, isOwnedByOU: false},
        isLoading: false,
        error: null,
        refetch: vi.fn(),
      } as unknown as ReturnType<typeof useGetRole>);
      render(<RoleEditPage />);

      expect(screen.queryByRole('button', {name: 'Edit role name'})).not.toBeInTheDocument();

      expect(screen.queryByRole('tab', {name: 'Advanced'})).not.toBeInTheDocument();

      await user.click(screen.getByRole('tab', {name: 'Assignments'}));
      expect(screen.getByTestId('edit-assignments-settings')).toHaveAttribute('data-readonly', 'true');
    });
  });

  describe('Save Bar concurrency gate', () => {
    it('should disable Save button while a role mutation is in flight even when updateRole.isPending is false', async () => {
      const user = userEvent.setup();
      vi.mocked(useIsMutating).mockReturnValue(1);

      render(<RoleEditPage />);

      const nameEditButton = screen.getByRole('button', {name: 'Edit role name'});
      await user.click(nameEditButton);

      const nameInput = screen.getByRole('textbox');
      await user.clear(nameInput);
      await user.type(nameInput, 'New Name');
      await user.tab();

      const saveButton = screen.getByRole('button', {name: 'Save changes'});
      expect(saveButton).toBeDisabled();
    });
  });

  describe('General field revert', () => {
    it('hides the save bar when the name is retyped back to its original value', async () => {
      const user = userEvent.setup();
      render(<RoleEditPage />);

      await user.click(screen.getByRole('button', {name: 'Edit role name'}));
      let nameInput = screen.getByRole('textbox');
      await user.clear(nameInput);
      await user.type(nameInput, 'Renamed Role');
      await user.tab();

      expect(screen.getByRole('button', {name: 'Save changes'})).toBeInTheDocument();

      await user.click(screen.getByRole('button', {name: 'Edit role name'}));
      nameInput = screen.getByRole('textbox');
      await user.clear(nameInput);
      await user.type(nameInput, 'Admin Role');
      await user.tab();

      expect(screen.queryByRole('button', {name: 'Save changes'})).not.toBeInTheDocument();
    });

    it('discards a rename that exceeds the maximum length', async () => {
      const user = userEvent.setup();
      render(<RoleEditPage />);

      const editName = async (to: string): Promise<void> => {
        await user.click(screen.getByRole('button', {name: 'Edit role name'}));
        const nameInput = screen.getByRole('textbox');
        fireEvent.change(nameInput, {target: {value: to}});
        await user.tab();
      };

      await editName('a'.repeat(101));
      expect(screen.queryByRole('button', {name: 'Save changes'})).not.toBeInTheDocument();

      expect(screen.getByText('Admin Role')).toBeInTheDocument();
    });
  });

  describe('Permissions staged save', () => {
    it('shows the save bar when permissions change and saves them in one PUT', async () => {
      const user = userEvent.setup();
      const mockMutateAsync = vi.fn().mockResolvedValue({});
      const mockRefetch = vi.fn().mockResolvedValue({});
      vi.mocked(useGetRole).mockReturnValue({
        data: mockRole,
        isLoading: false,
        error: null,
        refetch: mockRefetch,
      } as unknown as ReturnType<typeof useGetRole>);
      vi.mocked(useUpdateRole).mockReturnValue({
        mutate: vi.fn(),
        mutateAsync: mockMutateAsync,
        isPending: false,
        isError: false,
        isSuccess: false,
        error: null,
        data: undefined,
        reset: vi.fn(),
        context: undefined,
        failureCount: 0,
        failureReason: null,
        isIdle: true,
        isPaused: false,
        status: 'idle',
        submittedAt: 0,
        variables: undefined,
      });

      render(<RoleEditPage />);

      // Switch to Permissions tab
      const tabs = screen.getAllByRole('tab');
      await user.click(tabs[1]);

      // Fire the catalog's onChange via the stub
      await user.click(screen.getByTestId('permissions-change'));

      // Save bar should be visible
      const saveButton = screen.getByRole('button', {name: 'Save changes'});
      expect(saveButton).toBeInTheDocument();

      // Click Save
      await user.click(saveButton);

      // Expect mutateAsync called with General fields + changed permissions
      expect(mockMutateAsync).toHaveBeenCalledWith({
        roleId: 'role-1',
        data: expect.objectContaining({
          name: 'Admin Role',
          ouId: 'ou-1',
          permissions: [{resourceServerId: 'rs-1', permissions: ['a', 'b']}],
        }) as UpdateRoleRequest,
      });
    });

    it('clears staged permissions when edits return to the server state', async () => {
      const user = userEvent.setup();
      render(<RoleEditPage />);

      // Switch to Permissions tab
      const tabs = screen.getAllByRole('tab');
      await user.click(tabs[1]);

      // Change permissions → save bar appears
      await user.click(screen.getByTestId('permissions-change'));
      expect(screen.getByRole('button', {name: 'Save changes'})).toBeInTheDocument();

      // Restore to original (order-insensitively equal) → save bar hides
      await user.click(screen.getByTestId('permissions-restore'));
      expect(screen.queryByRole('button', {name: 'Save changes'})).not.toBeInTheDocument();
    });

    it('reset discards staged permission changes', async () => {
      const user = userEvent.setup();
      render(<RoleEditPage />);

      // Switch to Permissions tab
      const tabs = screen.getAllByRole('tab');
      await user.click(tabs[1]);

      // Change permissions
      await user.click(screen.getByTestId('permissions-change'));
      expect(screen.getByTestId('permissions-selected')).toHaveTextContent(
        JSON.stringify([{resourceServerId: 'rs-1', permissions: ['a', 'b']}]),
      );

      // Click Reset
      const resetButton = screen.getByRole('button', {name: 'Reset'});
      await user.click(resetButton);

      // Catalog selected should return to role.permissions
      expect(screen.getByTestId('permissions-selected')).toHaveTextContent(JSON.stringify(mockRole.permissions));
    });
  });

  describe('Organization Access', () => {
    it('loads the sharing policies only once the tab is opened', async () => {
      const user = userEvent.setup();
      render(<RoleEditPage />);

      expect(mockUseOrganizationAccess).toHaveBeenLastCalledWith(
        expect.objectContaining({resourcePath: 'roles/role-1', enabled: false}),
      );

      await user.click(screen.getByRole('tab', {name: 'Organization Access'}));
      await user.click(screen.getByRole('tab', {name: 'General'}));

      expect(mockUseOrganizationAccess).toHaveBeenLastCalledWith(expect.objectContaining({enabled: true}));
    });

    it('leaves the access draft unsaved when the role update is refused', async () => {
      const user = userEvent.setup();
      const mutateAsync = vi.fn().mockRejectedValue(new Error('Request failed'));
      vi.mocked(useUpdateRole).mockReturnValue({
        ...vi.mocked(useUpdateRole)(),
        mutateAsync,
      } as unknown as ReturnType<typeof useUpdateRole>);
      mockOrganizationAccess.hasChanges = true;
      render(<RoleEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Permissions'}));
      fireEvent.click(screen.getByTestId('permissions-change'));
      await user.click(screen.getByRole('button', {name: 'Save changes'}));

      await waitFor(() => expect(mutateAsync).toHaveBeenCalled());
      expect(mockOrganizationAccess.save).not.toHaveBeenCalled();
      expect(mockOrganizationAccess.reset).not.toHaveBeenCalled();
    });

    it('hands the tab the role and its access state', async () => {
      const user = userEvent.setup();
      render(<RoleEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Organization Access'}));

      expect(screen.getByTestId('organization-access-settings')).toBeInTheDocument();
      expect(vi.mocked(EditOrganizationAccessSettings).mock.calls.at(-1)?.[0]).toEqual(
        expect.objectContaining({role: mockRole, access: mockOrganizationAccess}),
      );
    });

    it('hides the tab from an admin who may not read sharing policies, keeping Advanced reachable', async () => {
      const user = userEvent.setup();
      render(
        <CapabilitiesProvider
          capabilities={{can: (_resource: string, action = 'view') => !action.startsWith('sharing:'), isLoading: false}}
        >
          <RoleEditPage />
        </CapabilitiesProvider>,
      );

      expect(screen.queryByRole('tab', {name: 'Organization Access'})).not.toBeInTheDocument();
      await user.click(screen.getByRole('tab', {name: 'Advanced'}));
      expect(screen.getByRole('tab', {name: 'Advanced'})).toHaveAttribute('aria-selected', 'true');
    });

    it('shows the access read-only to an admin who may update the role but not change its sharing', async () => {
      const user = userEvent.setup();
      render(
        <CapabilitiesProvider
          capabilities={{
            can: (_resource: string, action = 'view') => !action.startsWith('sharing:') || action === 'sharing:view',
            isLoading: false,
          }}
        >
          <RoleEditPage />
        </CapabilitiesProvider>,
      );

      await user.click(screen.getByRole('tab', {name: 'Organization Access'}));

      expect(vi.mocked(EditOrganizationAccessSettings).mock.calls.at(-1)?.[0]).toEqual(
        expect.objectContaining({readOnly: true}),
      );
    });

    const sharingOnly = {
      can: (_resource: string, action = 'view') => action === 'view' || action.startsWith('sharing:'),
      isLoading: false,
    };

    it('lets an admin who may only change the sharing save it', async () => {
      const user = userEvent.setup();
      mockOrganizationAccess.hasChanges = true;
      render(
        <CapabilitiesProvider capabilities={sharingOnly}>
          <RoleEditPage />
        </CapabilitiesProvider>,
      );

      await user.click(screen.getByRole('tab', {name: 'Organization Access'}));
      expect(vi.mocked(EditOrganizationAccessSettings).mock.calls.at(-1)?.[0]).toEqual(
        expect.objectContaining({readOnly: false}),
      );
      await user.click(screen.getByRole('button', {name: 'Save changes'}));

      await waitFor(() => expect(mockOrganizationAccess.save).toHaveBeenCalled());
    });

    it('saves the access without the role when a read-only section staged a change', async () => {
      const user = userEvent.setup();
      const mutateAsync = vi.fn();
      vi.mocked(useUpdateRole).mockReturnValue({
        ...vi.mocked(useUpdateRole)(),
        mutateAsync,
      } as unknown as ReturnType<typeof useUpdateRole>);
      mockOrganizationAccess.hasChanges = true;
      render(
        <CapabilitiesProvider capabilities={sharingOnly}>
          <RoleEditPage />
        </CapabilitiesProvider>,
      );

      await user.click(screen.getByRole('tab', {name: 'Permissions'}));
      fireEvent.click(screen.getByTestId('permissions-change'));
      await user.click(screen.getByRole('button', {name: 'Save changes'}));

      await waitFor(() => expect(mockOrganizationAccess.save).toHaveBeenCalled());
      expect(mutateAsync).not.toHaveBeenCalled();
    });

    it('saves only the access when only the access changed', async () => {
      const user = userEvent.setup();
      const mutateAsync = vi.fn();
      vi.mocked(useUpdateRole).mockReturnValue({
        ...vi.mocked(useUpdateRole)(),
        mutateAsync,
      } as unknown as ReturnType<typeof useUpdateRole>);
      mockOrganizationAccess.hasChanges = true;
      render(<RoleEditPage />);

      await user.click(screen.getByRole('button', {name: 'Save changes'}));

      await waitFor(() => expect(mockOrganizationAccess.save).toHaveBeenCalled());
      expect(mutateAsync).not.toHaveBeenCalled();
    });

    it('saves the role before its access', async () => {
      const user = userEvent.setup();
      const calls: string[] = [];
      const mutateAsync = vi.fn(() => {
        calls.push('role');
        return Promise.resolve();
      });
      vi.mocked(useUpdateRole).mockReturnValue({
        ...vi.mocked(useUpdateRole)(),
        mutateAsync,
      } as unknown as ReturnType<typeof useUpdateRole>);
      mockOrganizationAccess.hasChanges = true;
      mockOrganizationAccess.save.mockImplementation(() => {
        calls.push('access');
        return Promise.resolve();
      });
      render(<RoleEditPage />);

      await user.click(screen.getByRole('tab', {name: 'Permissions'}));
      fireEvent.click(screen.getByTestId('permissions-change'));
      await user.click(screen.getByRole('button', {name: 'Save changes'}));

      await waitFor(() => expect(calls).toEqual(['role', 'access']));
    });

    it('shows a refused access save in the save bar and resets the access with the page', async () => {
      const user = userEvent.setup();
      mockOrganizationAccess.hasChanges = true;
      mockOrganizationAccess.saveError = new Error('Request failed');
      render(<RoleEditPage />);

      expect(screen.getByRole('alert')).toHaveTextContent('Failed to update organization access. Please try again.');

      await user.click(screen.getByRole('button', {name: 'Reset'}));
      expect(mockOrganizationAccess.reset).toHaveBeenCalled();
    });
  });

  describe('inside a project', () => {
    it('should return to the list for a role of another project', async () => {
      vi.mocked(useGetRole).mockReturnValue({
        data: {...mockRole, projectId: 'project-2'},
        isLoading: false,
        error: null,
        refetch: vi.fn(),
      } as unknown as ReturnType<typeof useGetRole>);

      render(
        <ProjectScopeProvider project={{id: 'project-1'}}>
          <RoleEditPage />
        </ProjectScopeProvider>,
      );

      await waitFor(() => {
        expect(mockNavigate).toHaveBeenCalledWith('/roles', {replace: true});
      });
    });

    it('should show a role of the selected project', () => {
      vi.mocked(useGetRole).mockReturnValue({
        data: {...mockRole, projectId: 'project-1'},
        isLoading: false,
        error: null,
        refetch: vi.fn(),
      } as unknown as ReturnType<typeof useGetRole>);

      render(
        <ProjectScopeProvider project={{id: 'project-1'}}>
          <RoleEditPage />
        </ProjectScopeProvider>,
      );

      expect(screen.getAllByText('Admin Role').length).toBeGreaterThan(0);
      expect(mockNavigate).not.toHaveBeenCalledWith('/roles', {replace: true});
    });

    it("should link back to the project's roles list", () => {
      vi.mocked(useGetRole).mockReturnValue({
        data: {...mockRole, projectId: 'project-1'},
        isLoading: false,
        error: null,
        refetch: vi.fn(),
      } as unknown as ReturnType<typeof useGetRole>);

      render(
        <RoutesProvider
          paths={{
            roles: {
              list: () => '/project/shop/roles',
              detail: (id: string) => `/project/shop/roles/${id}`,
              create: () => '/project/shop/roles/create',
            },
          }}
        >
          <ProjectScopeProvider project={{id: 'project-1'}}>
            <RoleEditPage />
          </ProjectScopeProvider>
        </RoutesProvider>,
      );

      expect(screen.getByRole('link', {name: 'Back to roles'})).toHaveAttribute('href', '/project/shop/roles');
    });
  });
});
