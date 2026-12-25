// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/* eslint-disable react/require-default-props */

import {
  render as rtlRender,
  screen,
  fireEvent,
  waitFor,
  type RenderOptions,
  type RenderResult,
} from '@testing-library/react';
import {ProjectScopeProvider} from '@thunderid/configure-projects';
import {CapabilitiesProvider} from '@thunderid/contexts';
import {DataGrid} from '@wso2/oxygen-ui';
import type {JSX, ReactElement, ReactNode} from 'react';
import {MemoryRouter} from 'react-router';
import {describe, it, expect, vi, beforeEach} from 'vitest';
import type {BasicFlowDefinition} from '../../models/responses';
import FlowsList from '../FlowsList';

// The admin may do everything, so the component's actions show; a test nests its own provider to restrict them.
function AllowAll({children}: {children: ReactNode}): JSX.Element {
  return <CapabilitiesProvider capabilities={{can: () => true, isLoading: false}}>{children}</CapabilitiesProvider>;
}

const render = (ui: ReactElement, options?: RenderOptions): RenderResult =>
  rtlRender(ui, {wrapper: AllowAll, ...options});

// Mock logger with accessible mock functions
const mockLoggerError = vi.fn();
const mockRefetch = vi.fn();
vi.mock('@thunderid/logger/react', () => ({
  useLogger: () => ({
    debug: vi.fn(),
    info: vi.fn(),
    warn: vi.fn(),
    error: mockLoggerError,
    withComponent: vi.fn(() => ({
      debug: vi.fn(),
      info: vi.fn(),
      warn: vi.fn(),
      error: mockLoggerError,
    })),
  }),
}));

// Mock react-i18next
vi.mock('react-i18next', async (importOriginal) => ({
  ...(await importOriginal<typeof import('react-i18next')>()),
  useTranslation: () => ({
    t: (key: string, options?: string | Record<string, unknown>) => {
      const translations: Record<string, string> = {
        'flows:listing.columns.name': 'Name',
        'flows:listing.columns.flowType': 'Type',
        'flows:listing.columns.updatedAt': 'Updated At',
        'flows:listing.columns.actions': 'Actions',
        'flows:listing.error.title': 'Error loading flows',
        'flows:listing.error.unknown': 'Unknown error occurred',
        'common:actions.edit': 'Edit',
        'common:actions.delete': 'Delete',
        'common:actions.refresh': 'Refresh',
      };
      if (translations[key] !== undefined) return translations[key];
      if (typeof options === 'string') return options || key;
      if (options && typeof options === 'object' && 'defaultValue' in options) {
        return (options['defaultValue'] as string) || '';
      }
      return key;
    },
  }),
}));

// Mock useNavigate
const mockNavigate = vi.fn();
vi.mock('react-router', async () => {
  const actual = await vi.importActual('react-router');
  return {
    ...actual,
    useNavigate: () => mockNavigate,
  };
});

// Mock useDataGridLocaleText
vi.mock('@thunderid/hooks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/hooks')>()),
  useDataGridLocaleText: () => ({}),
}));

// Mock useGetFlows
const mockFlowsData: {flows: BasicFlowDefinition[]} = {
  flows: [
    {
      id: 'flow-1',
      handle: 'login-flow',
      name: 'Login Flow',
      flowType: 'AUTHENTICATION',
      activeVersion: 1,
      createdAt: '2025-01-01T09:00:00Z',
      updatedAt: '2025-01-01T10:00:00Z',
    },
    {
      id: 'flow-2',
      handle: 'registration-flow',
      name: 'Registration Flow',
      flowType: 'REGISTRATION',
      activeVersion: 2,
      createdAt: '2025-01-02T14:00:00Z',
      updatedAt: '2025-01-02T15:30:00Z',
    },
  ],
};

const mockUseGetFlowsParams = vi.fn();
let mockUseGetFlowsReturn = {
  data: mockFlowsData,
  isLoading: false,
  error: null as Error | null,
  refetch: mockRefetch,
};

vi.mock('../../api/useGetFlows', () => ({
  default: (params?: {projectId?: string}) => {
    mockUseGetFlowsParams(params);
    return mockUseGetFlowsReturn;
  },
}));

// Mock FlowDeleteDialog
vi.mock('../FlowDeleteDialog', () => ({
  default: ({open, flowId, onClose}: {open: boolean; flowId: string | null; onClose: () => void}) =>
    open ? (
      <div data-testid="flow-delete-dialog" data-flow-id={flowId}>
        <button type="button" onClick={onClose}>
          Close
        </button>
      </div>
    ) : null,
}));

interface MockColumn {
  field: string;
  headerName: string;
}

interface MockRow {
  id: string;
  name: string;
  flowType: string;
  activeVersion: number;
  updatedAt: string;
}

interface MockDataGridProps {
  rows: MockRow[] | undefined;
  columns: MockColumn[];
  loading: boolean;
  onRowClick?: (params: {row: MockRow}) => void;
  getRowId: (row: MockRow) => string;
}

// Use vi.hoisted for captured variables so they're available in the mock
const {capturedColumns, capturedOnRowClick} = vi.hoisted(() => ({
  capturedColumns: {value: [] as DataGrid.GridColDef<BasicFlowDefinition>[]},
  capturedOnRowClick: {value: undefined as ((params: {row: {id: string; flowType: string}}) => void) | undefined},
}));

// Mock DataGrid - captures columns for testing
vi.mock('@wso2/oxygen-ui', async () => {
  const actual = await vi.importActual('@wso2/oxygen-ui');
  return {
    ...actual,
    // No theme provider wraps these tests, and the empty notice's illustration reads theme colors.
    StatusIllustration: () => null,
    DataGrid: {
      ...((actual as {DataGrid?: Record<string, unknown>}).DataGrid ?? {}),
      GridColDef: {},
      GridRenderCellParams: {},
    },
    ListingTable: {
      Provider: ({children, loading}: {children: React.ReactNode; loading?: boolean}) => (
        <div data-testid="listing-table-provider" data-loading={loading ? 'true' : 'false'}>
          {children}
        </div>
      ),
      Container: ({children}: {children: React.ReactNode}): React.ReactElement => children as React.ReactElement,
      DataGrid: ({rows, columns, loading, onRowClick, getRowId}: MockDataGridProps) => {
        // Capture columns and onRowClick for testing
        capturedColumns.value = columns as unknown as DataGrid.GridColDef<BasicFlowDefinition>[];
        capturedOnRowClick.value = onRowClick as typeof capturedOnRowClick.value;
        return (
          <div data-testid="data-grid" data-loading={loading}>
            <table>
              <thead>
                <tr>
                  {columns.map((col: MockColumn) => (
                    <th key={col.field}>{col.headerName}</th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {rows?.map((row: MockRow) => {
                  const rowId: string = getRowId(row);
                  const handleClick = (): void => onRowClick?.({row});
                  return (
                    <tr
                      key={rowId}
                      data-testid={`row-${rowId}`}
                      onClick={handleClick}
                      style={{cursor: row.flowType === 'AUTHENTICATION' ? 'pointer' : 'default'}}
                    >
                      <td>{row.name}</td>
                      <td>{row.flowType}</td>
                      <td>{row.updatedAt}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        );
      },
      CellIcon: ({primary, icon}: {primary: string; icon?: React.ReactNode}) => (
        <>
          {icon}
          <span>{primary}</span>
        </>
      ),
      RowActions: ({children}: {children: React.ReactNode}): React.ReactElement => children as React.ReactElement,
      EmptyState: ({
        title = undefined,
        description = undefined,
        action = undefined,
      }: {
        title?: string;
        description?: string;
        action?: React.ReactNode;
      }): React.ReactElement => (
        <div>
          {title && <h2>{title}</h2>}
          {description && <p>{description}</p>}
          {action}
        </div>
      ),
    },
  };
});

const viewOnly = {
  can: (_resource: string, action = 'view') => action === 'view',
  isLoading: false,
};

describe('FlowsList', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockUseGetFlowsReturn = {
      data: mockFlowsData,
      isLoading: false,
      error: null,
      refetch: mockRefetch,
    };
    capturedColumns.value = [];
  });

  describe('Project scope', () => {
    it('lists the flows of the selected project', () => {
      render(
        <MemoryRouter>
          <ProjectScopeProvider project={{id: 'project-1'}}>
            <FlowsList />
          </ProjectScopeProvider>
        </MemoryRouter>,
      );

      expect(mockUseGetFlowsParams).toHaveBeenCalledWith({projectId: 'project-1'});
    });

    it('lists every flow without a selected project', () => {
      render(
        <MemoryRouter>
          <FlowsList />
        </MemoryRouter>,
      );

      expect(mockUseGetFlowsParams).toHaveBeenCalledWith({projectId: undefined, includeAll: true});
    });
  });

  describe('Rendering', () => {
    it('should render DataGrid component', () => {
      render(
        <MemoryRouter>
          <FlowsList />
        </MemoryRouter>,
      );

      expect(screen.getByTestId('data-grid')).toBeInTheDocument();
    });

    it('should render column headers', () => {
      render(
        <MemoryRouter>
          <FlowsList />
        </MemoryRouter>,
      );

      expect(screen.getByText('Name')).toBeInTheDocument();
      expect(screen.getByText('Type')).toBeInTheDocument();
      expect(screen.getByText('Updated At')).toBeInTheDocument();
      // Actions appears multiple times (header + rows), use getAllByText
      expect(screen.getAllByText('Actions').length).toBeGreaterThanOrEqual(1);
    });

    it('should render flow data in rows', () => {
      render(
        <MemoryRouter>
          <FlowsList />
        </MemoryRouter>,
      );

      // All flows are shown
      expect(screen.getByText('Login Flow')).toBeInTheDocument();
      expect(screen.getByText('AUTHENTICATION')).toBeInTheDocument();
      expect(screen.getByText('Registration Flow')).toBeInTheDocument();
      expect(screen.getByText('REGISTRATION')).toBeInTheDocument();
    });
  });

  describe('Loading State', () => {
    it('should pass loading state to DataGrid', () => {
      mockUseGetFlowsReturn = {
        data: null as unknown as {flows: BasicFlowDefinition[]},
        isLoading: true,
        error: null,
        refetch: mockRefetch,
      };

      render(
        <MemoryRouter>
          <FlowsList />
        </MemoryRouter>,
      );

      expect(screen.getByTestId('listing-table-provider')).toHaveAttribute('data-loading', 'true');
    });
  });

  describe('Error State', () => {
    it('should render a resolved error message via QueryErrorNotice, never the raw server text', () => {
      mockUseGetFlowsReturn = {
        data: null as unknown as {flows: BasicFlowDefinition[]},
        isLoading: false,
        error: new Error('Failed to fetch flows'),
        refetch: mockRefetch,
      };

      render(
        <MemoryRouter>
          <FlowsList />
        </MemoryRouter>,
      );

      expect(screen.getByText('Error loading flows')).toBeInTheDocument();
      expect(screen.getByText('Unknown error occurred')).toBeInTheDocument();
      expect(screen.queryByText('Failed to fetch flows')).not.toBeInTheDocument();
    });

    it('should display unknown error message when error has no message', () => {
      mockUseGetFlowsReturn = {
        data: null as unknown as {flows: BasicFlowDefinition[]},
        isLoading: false,
        error: {} as Error,
        refetch: mockRefetch,
      };

      render(
        <MemoryRouter>
          <FlowsList />
        </MemoryRouter>,
      );

      expect(screen.getByText('Error loading flows')).toBeInTheDocument();
      expect(screen.getByText('Unknown error occurred')).toBeInTheDocument();
    });

    it('should call refetch when the retry action is clicked', () => {
      mockUseGetFlowsReturn = {
        data: null as unknown as {flows: BasicFlowDefinition[]},
        isLoading: false,
        error: new Error('Failed to fetch flows'),
        refetch: mockRefetch,
      };

      render(
        <MemoryRouter>
          <FlowsList />
        </MemoryRouter>,
      );

      fireEvent.click(screen.getByRole('button', {name: 'Refresh'}));

      expect(mockRefetch).toHaveBeenCalledTimes(1);
    });
  });

  describe('Row Click Navigation', () => {
    it('should navigate to flow page when authentication flow row is clicked', async () => {
      render(
        <MemoryRouter>
          <FlowsList />
        </MemoryRouter>,
      );

      const authFlowRow = screen.getByTestId('row-flow-1');
      fireEvent.click(authFlowRow);

      await waitFor(() => {
        expect(mockNavigate).toHaveBeenCalledWith('/flows/flow-1');
      });
    });

    it('should navigate when a non-authentication flow row is clicked', async () => {
      render(
        <MemoryRouter>
          <FlowsList />
        </MemoryRouter>,
      );

      // All flow rows are rendered and clickable
      const registrationFlowRow = screen.getByTestId('row-flow-2');
      fireEvent.click(registrationFlowRow);

      await waitFor(() => {
        expect(mockNavigate).toHaveBeenCalledWith('/flows/flow-2');
      });
    });

    it('should navigate when a read-only flow row is clicked', async () => {
      mockUseGetFlowsReturn = {
        data: {flows: [{...mockFlowsData.flows[0], isReadOnly: true}]},
        isLoading: false,
        error: null,
        refetch: mockRefetch,
      };

      render(
        <MemoryRouter>
          <FlowsList />
        </MemoryRouter>,
      );

      fireEvent.click(screen.getByTestId('row-flow-1'));

      await waitFor(() => {
        expect(mockNavigate).toHaveBeenCalledWith('/flows/flow-1');
      });
    });
  });

  describe('Empty State', () => {
    it('should render the empty notice in place of the table when no flows exist', () => {
      mockUseGetFlowsReturn = {
        data: {flows: []},
        isLoading: false,
        error: null,
        refetch: mockRefetch,
      };

      render(
        <MemoryRouter>
          <FlowsList />
        </MemoryRouter>,
      );

      expect(screen.getByRole('heading', {level: 2})).toBeInTheDocument();
      expect(screen.queryByTestId('data-grid')).not.toBeInTheDocument();
    });

    it('should handle undefined data gracefully', () => {
      mockUseGetFlowsReturn = {
        data: undefined as unknown as {flows: BasicFlowDefinition[]},
        isLoading: false,
        error: null,
        refetch: mockRefetch,
      };

      render(
        <MemoryRouter>
          <FlowsList />
        </MemoryRouter>,
      );

      expect(screen.getByRole('heading', {level: 2})).toBeInTheDocument();
      expect(screen.queryByTestId('data-grid')).not.toBeInTheDocument();
    });
  });

  describe('Actions Menu', () => {
    it('should have actions renderCell for authentication rows', () => {
      render(
        <MemoryRouter>
          <FlowsList />
        </MemoryRouter>,
      );

      const actionsColumn = capturedColumns.value.find((col) => col.field === 'actions');
      expect(actionsColumn?.renderCell).toBeDefined();

      // AUTHENTICATION flow should render buttons
      const {container: authContainer} = render(
        actionsColumn!.renderCell!({row: mockFlowsData.flows[0]} as DataGrid.GridRenderCellParams<BasicFlowDefinition>),
      );
      expect(authContainer.querySelectorAll('button').length).toBeGreaterThan(0);

      // REGISTRATION flow should also render buttons
      const {container: regContainer} = render(
        actionsColumn!.renderCell!({row: mockFlowsData.flows[1]} as DataGrid.GridRenderCellParams<BasicFlowDefinition>),
      );
      expect(regContainer.querySelectorAll('button').length).toBeGreaterThan(0);
    });

    it('omits the delete row action when the admin may not delete flows', () => {
      render(
        <CapabilitiesProvider capabilities={viewOnly}>
          <MemoryRouter>
            <FlowsList />
          </MemoryRouter>
        </CapabilitiesProvider>,
      );

      const actionsColumn = capturedColumns.value.find((col) => col.field === 'actions');
      const {container} = render(
        actionsColumn!.renderCell!({row: mockFlowsData.flows[0]} as DataGrid.GridRenderCellParams<BasicFlowDefinition>),
      );

      expect(container.querySelectorAll('button').length).toBe(1);
      expect(container.querySelector('[aria-label="Delete"]')).toBeNull();
    });

    it('should render a read-only flow with a single view action that navigates', async () => {
      render(
        <MemoryRouter>
          <FlowsList />
        </MemoryRouter>,
      );

      const actionsColumn = capturedColumns.value.find((col) => col.field === 'actions');

      const {container} = render(
        actionsColumn!.renderCell!({
          row: {...mockFlowsData.flows[0], isReadOnly: true},
        } as DataGrid.GridRenderCellParams<BasicFlowDefinition>),
      );

      // Read-only flows expose view only: no edit, no delete.
      const buttons = container.querySelectorAll('button');
      expect(buttons.length).toBe(1);

      fireEvent.click(buttons[0]);

      await waitFor(() => {
        expect(mockNavigate).toHaveBeenCalledWith('/flows/flow-1');
      });
    });
  });

  describe('Navigation Error Handling', () => {
    it('should navigate when a non-AUTHENTICATION flow row is clicked via onRowClick', async () => {
      render(
        <MemoryRouter>
          <FlowsList />
        </MemoryRouter>,
      );

      // All flows navigate when clicked
      capturedOnRowClick.value?.({row: {id: 'flow-2', flowType: 'REGISTRATION'}});

      await waitFor(() => {
        expect(mockNavigate).toHaveBeenCalledWith('/flows/flow-2');
      });
    });

    it('should handle navigation errors gracefully', async () => {
      mockNavigate.mockRejectedValue(new Error('Navigation failed'));

      render(
        <MemoryRouter>
          <FlowsList />
        </MemoryRouter>,
      );

      const authFlowRow = screen.getByTestId('row-flow-1');
      fireEvent.click(authFlowRow);

      // Verify navigation was attempted and error was logged
      await waitFor(() => {
        expect(mockNavigate).toHaveBeenCalled();
        expect(mockLoggerError).toHaveBeenCalledWith(
          'Failed to navigate to flow builder',
          expect.objectContaining({
            error: expect.any(Error) as Error,
            flowId: 'flow-1',
          }),
        );
      });

      // Verify component is still rendered (no crash)
      expect(authFlowRow).toBeInTheDocument();
    });
  });

  describe('Row Styling', () => {
    it('should apply different cursor style based on flow type', () => {
      render(
        <MemoryRouter>
          <FlowsList />
        </MemoryRouter>,
      );

      const authFlowRow = screen.getByTestId('row-flow-1');
      // Authentication flows should have pointer cursor
      expect(authFlowRow).toHaveStyle({cursor: 'pointer'});
      // Registration flow row is also rendered
      const regFlowRow = screen.getByTestId('row-flow-2');
      expect(regFlowRow).toBeInTheDocument();
    });
  });

  describe('Column RenderCell Functions', () => {
    it('should capture column definitions', () => {
      render(
        <MemoryRouter>
          <FlowsList />
        </MemoryRouter>,
      );

      // Verify columns are captured
      expect(capturedColumns.value.length).toBeGreaterThan(0);

      // Verify expected columns exist
      const nameColumn = capturedColumns.value.find((col) => col.field === 'name');
      const flowTypeColumn = capturedColumns.value.find((col) => col.field === 'flowType');
      const updatedAtColumn = capturedColumns.value.find((col) => col.field === 'updatedAt');
      const actionsColumn = capturedColumns.value.find((col) => col.field === 'actions');

      expect(nameColumn).toBeDefined();
      expect(flowTypeColumn).toBeDefined();
      expect(updatedAtColumn).toBeDefined();
      expect(actionsColumn).toBeDefined();
    });

    it('should have renderCell functions defined for columns', () => {
      render(
        <MemoryRouter>
          <FlowsList />
        </MemoryRouter>,
      );

      const flowTypeColumn = capturedColumns.value.find((col) => col.field === 'flowType');
      const actionsColumn = capturedColumns.value.find((col) => col.field === 'actions');

      expect(flowTypeColumn?.renderCell).toBeDefined();
      expect(actionsColumn?.renderCell).toBeDefined();
    });

    it('should format the date of the updatedAt column', () => {
      render(
        <MemoryRouter>
          <FlowsList />
        </MemoryRouter>,
      );

      const updatedAtColumn = capturedColumns.value.find((col) => col.field === 'updatedAt');
      expect(updatedAtColumn?.valueGetter).toBeDefined();
      expect(updatedAtColumn?.valueFormatter).toBeDefined();

      const value = (updatedAtColumn!.valueGetter as (value: unknown, row: unknown) => Date)(
        undefined,
        mockFlowsData.flows[0],
      );
      const formattedDate = (updatedAtColumn!.valueFormatter as (value: Date) => string)(value);
      // Check that the formatted date contains expected parts
      expect(formattedDate).toContain('2025');
      expect(formattedDate).toContain('Jan');
    });
  });

  describe('Menu Interactions', () => {
    it('should have actions column with renderCell defined', () => {
      render(
        <MemoryRouter>
          <FlowsList />
        </MemoryRouter>,
      );

      const actionsColumn = capturedColumns.value.find((col) => col.field === 'actions');
      expect(actionsColumn).toBeDefined();
      expect(actionsColumn?.renderCell).toBeDefined();
    });
  });

  describe('Delete Dialog Integration', () => {
    it('should render delete dialog component', () => {
      render(
        <MemoryRouter>
          <FlowsList />
        </MemoryRouter>,
      );

      // Delete dialog is rendered but not visible initially
      expect(screen.queryByTestId('flow-delete-dialog')).not.toBeInTheDocument();
    });
  });

  describe('Column RenderCell Execution', () => {
    it('should have name column without renderCell (plain text)', () => {
      render(
        <MemoryRouter>
          <FlowsList />
        </MemoryRouter>,
      );

      const nameColumn = capturedColumns.value.find((col) => col.field === 'name');
      expect(nameColumn).toBeDefined();
      expect(nameColumn?.renderCell).toBeUndefined();
    });

    it('should render actions cell with IconButton', () => {
      render(
        <MemoryRouter>
          <FlowsList />
        </MemoryRouter>,
      );

      const actionsColumn = capturedColumns.value.find((col) => col.field === 'actions');
      expect(actionsColumn?.renderCell).toBeDefined();

      const {container} = render(
        actionsColumn!.renderCell!({row: mockFlowsData.flows[0]} as DataGrid.GridRenderCellParams<BasicFlowDefinition>),
      );
      // Authentication flows should render action buttons (Pencil + Trash2)
      const buttons = container.querySelectorAll('button');
      expect(buttons.length).toBeGreaterThan(0);
    });

    it('should not throw when action button is clicked in renderCell', () => {
      render(
        <MemoryRouter>
          <FlowsList />
        </MemoryRouter>,
      );

      const actionsColumn = capturedColumns.value.find((col) => col.field === 'actions');
      expect(actionsColumn?.renderCell).toBeDefined();

      const {container} = render(
        actionsColumn!.renderCell!({row: mockFlowsData.flows[0]} as DataGrid.GridRenderCellParams<BasicFlowDefinition>),
      );
      const buttons = container.querySelectorAll('button');
      expect(buttons.length).toBeGreaterThan(0);

      // Click should not throw
      expect(() => fireEvent.click(buttons[0])).not.toThrow();
    });
  });

  describe('Menu Handler Functions', () => {
    it('should open delete dialog when Trash2 button is clicked', async () => {
      render(
        <MemoryRouter>
          <FlowsList />
        </MemoryRouter>,
      );

      const actionsColumn = capturedColumns.value.find((col) => col.field === 'actions');
      expect(actionsColumn?.renderCell).toBeDefined();

      const {container} = render(
        actionsColumn!.renderCell!({row: mockFlowsData.flows[0]} as DataGrid.GridRenderCellParams<BasicFlowDefinition>),
      );

      // Find the error (delete) button - Trash2
      const deleteButton = container.querySelector('button.MuiIconButton-colorError');
      expect(deleteButton).toBeInTheDocument();
      fireEvent.click(deleteButton!);

      await waitFor(() => {
        expect(screen.getByTestId('flow-delete-dialog')).toBeInTheDocument();
        expect(screen.getByTestId('flow-delete-dialog')).toHaveAttribute('data-flow-id', 'flow-1');
      });
    });

    it('should close delete dialog and reset selected flow', async () => {
      render(
        <MemoryRouter>
          <FlowsList />
        </MemoryRouter>,
      );

      const actionsColumn = capturedColumns.value.find((col) => col.field === 'actions');
      expect(actionsColumn?.renderCell).toBeDefined();

      const {container} = render(
        actionsColumn!.renderCell!({row: mockFlowsData.flows[0]} as DataGrid.GridRenderCellParams<BasicFlowDefinition>),
      );

      const deleteButton = container.querySelector('button.MuiIconButton-colorError');
      expect(deleteButton).toBeInTheDocument();
      fireEvent.click(deleteButton!);

      await waitFor(() => {
        expect(screen.getByTestId('flow-delete-dialog')).toBeInTheDocument();
      });

      fireEvent.click(screen.getByText('Close'));

      await waitFor(() => {
        expect(screen.queryByTestId('flow-delete-dialog')).not.toBeInTheDocument();
      });
    });

    it('should navigate to flow builder when Pencil button is clicked for authentication flow', async () => {
      mockNavigate.mockResolvedValue(undefined);

      render(
        <MemoryRouter>
          <FlowsList />
        </MemoryRouter>,
      );

      const actionsColumn = capturedColumns.value.find((col) => col.field === 'actions');
      expect(actionsColumn?.renderCell).toBeDefined();

      const {container} = render(
        actionsColumn!.renderCell!({row: mockFlowsData.flows[0]} as DataGrid.GridRenderCellParams<BasicFlowDefinition>),
      );

      // First button is Pencil (edit)
      const buttons = container.querySelectorAll('button');
      expect(buttons.length).toBeGreaterThanOrEqual(1);
      fireEvent.click(buttons[0]);

      await waitFor(() => {
        expect(mockNavigate).toHaveBeenCalledWith('/flows/flow-1');
      });
    });

    it('should log error when navigation fails', async () => {
      mockNavigate.mockRejectedValue(new Error('Navigation failed'));

      render(
        <MemoryRouter>
          <FlowsList />
        </MemoryRouter>,
      );

      const actionsColumn = capturedColumns.value.find((col) => col.field === 'actions');
      expect(actionsColumn?.renderCell).toBeDefined();

      const {container} = render(
        actionsColumn!.renderCell!({row: mockFlowsData.flows[0]} as DataGrid.GridRenderCellParams<BasicFlowDefinition>),
      );

      const buttons = container.querySelectorAll('button');
      fireEvent.click(buttons[0]);

      await waitFor(() => {
        expect(mockLoggerError).toHaveBeenCalledWith(
          'Failed to navigate to flow builder',
          expect.objectContaining({
            error: expect.any(Error) as Error,
            flowId: 'flow-1',
          }),
        );
      });
    });
  });
});
