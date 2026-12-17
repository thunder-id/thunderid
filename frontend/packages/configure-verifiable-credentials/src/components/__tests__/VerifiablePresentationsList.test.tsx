// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import userEvent from '@testing-library/user-event';
import {ProjectScopeProvider} from '@thunderid/configure-projects';
import {CapabilitiesProvider} from '@thunderid/contexts';
import {render, screen, waitFor} from '@thunderid/test-utils';
import {describe, it, expect, beforeEach, vi} from 'vitest';
import type {VerifiablePresentationSummary} from '../../models/vp';
import VerifiablePresentationsList from '../VerifiablePresentationsList';

vi.mock('../../api/useGetVerifiablePresentations');

const mockNavigate = vi.fn();
vi.mock('react-router', async () => {
  const actual = await vi.importActual<typeof import('react-router')>('react-router');
  return {
    ...actual,
    useNavigate: () => mockNavigate,
  };
});
vi.mock('@thunderid/hooks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/hooks')>()),
  useDataGridLocaleText: vi.fn(),
}));

vi.mock('@wso2/oxygen-ui', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@wso2/oxygen-ui')>();
  return {
    ...actual,
    OxygenUIThemeProvider: ({children}: {children: React.ReactNode}) => children,
    // The theme provider is stubbed, so the empty notice's illustration has no palette to draw with.
    StatusIllustration: () => null,
    ListingTable: {
      Provider: ({children}: {children: React.ReactNode}): React.ReactElement => children as React.ReactElement,
      Container: ({children}: {children: React.ReactNode}): React.ReactElement => children as React.ReactElement,
      RowActions: ({children}: {children: React.ReactNode}): React.ReactElement => children as React.ReactElement,
      DataGrid: ({
        rows,
        columns,
        getRowId,
        onRowClick = undefined,
      }: {
        rows: Record<string, unknown>[];
        columns: {field: string; renderCell?: (params: {row: Record<string, unknown>}) => React.ReactElement}[];
        getRowId: (row: Record<string, unknown>) => string;
        onRowClick?: (params: {row: Record<string, unknown>}) => void;
      }) => (
        <div role="grid">
          {rows.map((row: Record<string, unknown>) => (
            <div
              key={getRowId(row)}
              role="row"
              tabIndex={0}
              onClick={() => onRowClick?.({row})}
              onKeyDown={(e) => e.key === 'Enter' && onRowClick?.({row})}
            >
              {columns.map((col) => (
                <div key={col.field}>{col.renderCell?.({row})}</div>
              ))}
            </div>
          ))}
        </div>
      ),
    },
  };
});

vi.mock('../VerificationDialog', () => ({
  default: ({open, handle, onClose}: {open: boolean; handle: string | null; onClose: () => void}) => (
    <div data-testid="verification-dialog" data-open={open} data-handle={handle ?? ''}>
      <button type="button" onClick={onClose}>
        Close
      </button>
    </div>
  ),
}));

vi.mock('../VerifiablePresentationDeleteDialog', () => ({
  default: () => null,
}));

const {default: useGetVerifiablePresentations} = await import('../../api/useGetVerifiablePresentations');

const viewOnly = {
  can: (_resource: string, action = 'view') => action === 'view',
  isLoading: false,
};

describe('VerifiablePresentationsList', () => {
  const definitions: VerifiablePresentationSummary[] = [
    {id: 'vp-1', handle: 'skyline-lounge', ouId: 'ou-1', ouHandle: 'default', name: 'Skyline', vct: 'v', format: 'f'},
  ];

  beforeEach(() => {
    mockNavigate.mockReset();
    mockNavigate.mockResolvedValue(undefined);
    vi.mocked(useGetVerifiablePresentations).mockReturnValue({
      data: definitions,
      isLoading: false,
      error: null,
      refetch: vi.fn(),
    } as unknown as ReturnType<typeof useGetVerifiablePresentations>);
  });

  it("lists only the selected project's presentation definitions", () => {
    render(
      <ProjectScopeProvider project={{id: 'project-1'}}>
        <VerifiablePresentationsList />
      </ProjectScopeProvider>,
    );

    expect(useGetVerifiablePresentations).toHaveBeenCalledWith('project-1', undefined);
  });

  it('lists the presentation definitions of every project in a console without projects', () => {
    render(<VerifiablePresentationsList />);

    expect(useGetVerifiablePresentations).toHaveBeenCalledWith(undefined, true);
  });

  it('hides the edit and delete row actions when the admin may only view', () => {
    render(
      <CapabilitiesProvider capabilities={viewOnly}>
        <VerifiablePresentationsList />
      </CapabilitiesProvider>,
    );

    expect(screen.queryByRole('button', {name: 'Edit'})).not.toBeInTheDocument();
    expect(screen.queryByRole('button', {name: 'Delete'})).not.toBeInTheDocument();
  });

  it('hides the verify action and does not mount the verification dialog by default', () => {
    render(<VerifiablePresentationsList />);

    expect(screen.getByRole('button', {name: 'Edit'})).toBeInTheDocument();
    expect(screen.queryByRole('button', {name: 'Verify'})).not.toBeInTheDocument();
    expect(screen.queryByTestId('verification-dialog')).not.toBeInTheDocument();
  });

  it('shows the verify action and opens and closes the verification dialog for the row when showWalletQr is set', async () => {
    const user = userEvent.setup();
    render(<VerifiablePresentationsList showWalletQr />);

    const dialog = screen.getByTestId('verification-dialog');
    expect(dialog).toHaveAttribute('data-open', 'false');

    await user.click(screen.getByRole('button', {name: 'Verify'}));

    expect(dialog).toHaveAttribute('data-open', 'true');
    expect(dialog).toHaveAttribute('data-handle', 'skyline-lounge');

    await user.click(screen.getByRole('button', {name: 'Close'}));

    expect(dialog).toHaveAttribute('data-open', 'false');
    expect(dialog).toHaveAttribute('data-handle', '');
  });

  it('navigates to the edit page when a row is clicked', async () => {
    const user = userEvent.setup();
    render(<VerifiablePresentationsList />);

    await user.click(screen.getByRole('row'));

    expect(mockNavigate).toHaveBeenCalledWith('/verifiable-presentations/vp-1');
  });

  it('shows the empty notice with the page action, and reports the list empty', async () => {
    vi.mocked(useGetVerifiablePresentations).mockReturnValue({
      data: [],
      isLoading: false,
      error: null,
      refetch: vi.fn(),
    } as unknown as ReturnType<typeof useGetVerifiablePresentations>);
    const onEmptyChange = vi.fn();
    render(
      <VerifiablePresentationsList
        emptyAction={<button type="button">Add profile</button>}
        onEmptyChange={onEmptyChange}
      />,
    );

    expect(screen.getByRole('heading', {level: 2, name: 'No verification profiles yet'})).toBeInTheDocument();
    expect(screen.getByRole('button', {name: 'Add profile'})).toBeInTheDocument();
    expect(screen.queryByRole('grid')).not.toBeInTheDocument();
    await waitFor(() => {
      expect(onEmptyChange).toHaveBeenLastCalledWith(true);
    });
  });

  it('reports the list not empty while it has entries', async () => {
    const onEmptyChange = vi.fn();
    render(
      <VerifiablePresentationsList
        emptyAction={<button type="button">Add profile</button>}
        onEmptyChange={onEmptyChange}
      />,
    );

    expect(screen.getByRole('grid')).toBeInTheDocument();
    expect(screen.queryByRole('button', {name: 'Add profile'})).not.toBeInTheDocument();
    await waitFor(() => {
      expect(onEmptyChange).toHaveBeenLastCalledWith(false);
    });
  });

  it('shows the grid, not the empty notice, while the list loads', async () => {
    vi.mocked(useGetVerifiablePresentations).mockReturnValue({
      data: undefined,
      isLoading: true,
      error: null,
      refetch: vi.fn(),
    } as unknown as ReturnType<typeof useGetVerifiablePresentations>);
    const onEmptyChange = vi.fn();
    render(<VerifiablePresentationsList onEmptyChange={onEmptyChange} />);

    expect(screen.getByRole('grid')).toBeInTheDocument();
    expect(screen.queryByRole('heading', {level: 2})).not.toBeInTheDocument();
    await waitFor(() => {
      expect(onEmptyChange).toHaveBeenLastCalledWith(false);
    });
  });
});
