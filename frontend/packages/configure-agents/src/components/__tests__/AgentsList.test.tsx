// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import userEvent from '@testing-library/user-event';
import {DeployStatusProvider} from '@thunderid/components';
import {ProjectScopeProvider} from '@thunderid/configure-projects';
import {CapabilitiesProvider} from '@thunderid/contexts';
import {render, screen, waitFor, within} from '@thunderid/test-utils';
import type {NavigateFunction} from 'react-router';
import {describe, it, expect, beforeEach, vi} from 'vitest';
import type {AgentListResponse} from '../../models/agent';
import AgentsList from '../AgentsList';

const {mockLoggerError, mockUseGetAllAgentTypes} = vi.hoisted(() => ({
  mockLoggerError: vi.fn(),
  mockUseGetAllAgentTypes: vi.fn(),
}));

// Mock the dependencies
vi.mock('../../api/useGetAgents');
vi.mock('@thunderid/configure-agent-types', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/configure-agent-types')>()),
  useGetAllAgentTypes: (): unknown => mockUseGetAllAgentTypes() as unknown,
}));
vi.mock('react-router', async () => {
  const actual = await vi.importActual('react-router');
  return {
    ...actual,
    useNavigate: vi.fn(),
  };
});
vi.mock('@thunderid/hooks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/hooks')>()),
  useDataGridLocaleText: vi.fn(),
}));

// Mock @wso2/oxygen-ui to avoid cssstyle issues with CSS variables
vi.mock('@wso2/oxygen-ui', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@wso2/oxygen-ui')>();
  return {
    ...actual,
    OxygenUIThemeProvider: ({children}: {children: React.ReactNode}) => children,
    // The theme provider is stubbed out, and the empty notice's illustration reads theme colors.
    StatusIllustration: () => null,
    ListingTable: {
      Provider: ({children}: {children: React.ReactNode}): React.ReactElement => children as React.ReactElement,
      Container: ({children}: {children: React.ReactNode}): React.ReactElement => children as React.ReactElement,
      DataGrid: ({
        rows,
        columns,
        onRowClick = undefined,
        getRowId,
      }: {
        rows: Record<string, unknown>[];
        columns: {
          field: string;
          renderCell?: (params: {row: Record<string, unknown>; tabIndex: number}) => React.ReactElement;
          valueGetter?: (value: unknown, row: Record<string, unknown>) => string;
        }[];
        onRowClick?: (params: {row: Record<string, unknown>}) => void;
        getRowId: (row: Record<string, unknown>) => string;
      }) => (
        <div role="grid" data-testid="data-grid">
          {rows.map((row: Record<string, unknown>) => (
            <div
              key={getRowId(row)}
              role="row"
              onClick={() => onRowClick?.({row})}
              onKeyDown={() => onRowClick?.({row})}
              tabIndex={0}
            >
              {columns.map(
                (col: {
                  field: string;
                  renderCell?: (params: {row: Record<string, unknown>; tabIndex: number}) => React.ReactElement;
                  valueGetter?: (value: unknown, row: Record<string, unknown>) => string;
                }) => {
                  if (col.renderCell) {
                    // The real grid hands an unfocused cell tabIndex -1.
                    return <div key={col.field}>{col.renderCell({row, tabIndex: -1})}</div>;
                  }
                  if (col.valueGetter) {
                    return <div key={col.field}>{col.valueGetter(null, row)}</div>;
                  }
                  return <div key={col.field}>{row[col.field] as string}</div>;
                },
              )}
            </div>
          ))}
          <div>
            1–{rows.length} of {rows.length}
          </div>
        </div>
      ),
      CellIcon: ({
        primary,
        secondary = undefined,
        icon = undefined,
      }: {
        primary: string;
        secondary?: string;
        icon?: React.ReactNode;
      }) => (
        <>
          {icon}
          <span>{primary}</span>
          {secondary && <span>{secondary}</span>}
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

// Mock AgentDeleteDialog to avoid MUI dialog issues
vi.mock('../AgentDeleteDialog', () => ({
  default: ({open, onClose}: {open: boolean; onClose: () => void}) =>
    open ? (
      <div role="dialog" data-testid="delete-dialog">
        <button type="button" onClick={onClose}>
          Cancel
        </button>
        <button type="button">Delete</button>
      </div>
    ) : null,
}));

vi.mock('@thunderid/logger/react', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/logger/react')>()),
  useLogger: () => ({
    error: mockLoggerError,
    info: vi.fn(),
    warn: vi.fn(),
    debug: vi.fn(),
  }),
}));

const {default: useGetAgents} = await import('../../api/useGetAgents');
const {useNavigate} = await import('react-router');
const {useDataGridLocaleText} = await import('@thunderid/hooks');

const viewOnly = {
  can: (_resource: string, action = 'view') => action === 'view',
  isLoading: false,
};

describe('AgentsList', () => {
  let mockNavigate: ReturnType<typeof vi.fn>;

  const mockAgentsData: AgentListResponse = {
    totalResults: 2,
    startIndex: 0,
    count: 2,
    agents: [
      {
        id: 'agent-1',
        ouId: 'ou-1',
        ouHandle: 'engineering',
        type: 'default',
        display: 'Test Agent 1',
        description: 'First test agent',
        clientId: 'client_id_1',
      },
      {
        id: 'agent-2',
        ouId: 'ou-2',
        type: 'default',
        display: 'Test Agent 2',
        description: 'Second test agent',
        clientId: 'client_id_2',
      },
    ],
  };

  beforeEach(() => {
    mockNavigate = vi.fn();
    mockLoggerError.mockReset();
    mockUseGetAllAgentTypes.mockReturnValue({
      data: [{id: 'type-1', handle: 'default', displayName: 'Default', ouId: 'ou-1'}],
    });
    vi.mocked(useNavigate).mockReturnValue(mockNavigate as unknown as NavigateFunction);
    vi.mocked(useDataGridLocaleText).mockReturnValue({});
  });

  const renderComponent = () => render(<AgentsList />);

  it('should render loading state', () => {
    vi.mocked(useGetAgents).mockReturnValue({
      data: undefined,
      isLoading: true,
      error: null,
    } as ReturnType<typeof useGetAgents>);

    renderComponent();

    expect(screen.getByRole('grid')).toBeInTheDocument();
  });

  it('should render error state', () => {
    const error = new Error('Failed to load agents');
    vi.mocked(useGetAgents).mockReturnValue({
      data: undefined,
      isLoading: false,
      error,
    } as ReturnType<typeof useGetAgents>);

    renderComponent();

    expect(screen.getByText('Failed to load agents')).toBeInTheDocument();
    expect(screen.getByText('Something went wrong')).toBeInTheDocument();
  });

  it('should render error state with default message when error has no message', () => {
    const error = new Error();
    error.message = '';
    vi.mocked(useGetAgents).mockReturnValue({
      data: undefined,
      isLoading: false,
      error,
    } as ReturnType<typeof useGetAgents>);

    renderComponent();

    expect(screen.getByText('Failed to load agents')).toBeInTheDocument();
    expect(screen.getByText('Something went wrong')).toBeInTheDocument();
  });

  it('should render agents list successfully', () => {
    vi.mocked(useGetAgents).mockReturnValue({
      data: mockAgentsData,
      isLoading: false,
      error: null,
    } as ReturnType<typeof useGetAgents>);

    renderComponent();

    expect(screen.getByText('Test Agent 1')).toBeInTheDocument();
    expect(screen.getByText('Test Agent 2')).toBeInTheDocument();
    expect(screen.getByText('First test agent')).toBeInTheDocument();
    expect(screen.getByText('Second test agent')).toBeInTheDocument();
  });

  it("should show each agent's access status, treating an absent status as active", () => {
    vi.mocked(useGetAgents).mockReturnValue({
      data: {
        ...mockAgentsData,
        agents: [{...mockAgentsData.agents[0], status: {value: 'SUSPENDED'}}, mockAgentsData.agents[1]],
      },
      isLoading: false,
      error: null,
    } as ReturnType<typeof useGetAgents>);

    renderComponent();

    expect(screen.getByText('Suspended')).toBeInTheDocument();
    expect(screen.getByText('Active')).toBeInTheDocument();
  });

  it('should say when an agent expires, and how long ago one expired, on hovering its status', async () => {
    const day = 24 * 3600 * 1000;
    vi.mocked(useGetAgents).mockReturnValue({
      data: {
        ...mockAgentsData,
        agents: [
          {
            ...mockAgentsData.agents[0],
            validUntil: new Date(Date.now() + 90 * day).toISOString(),
            lifespan: {phase: 'ACTIVE'},
          },
          {
            ...mockAgentsData.agents[1],
            validUntil: new Date(Date.now() - 13 * day).toISOString(),
            lifespan: {phase: 'EXPIRED'},
            status: {value: 'EXPIRED', details: {reason: 'LIFESPAN_ENDED'}},
          },
        ],
      },
      isLoading: false,
      error: null,
    } as ReturnType<typeof useGetAgents>);
    const user = userEvent.setup();

    renderComponent();

    await user.hover(screen.getByRole('img', {name: 'Active'}));
    expect(await screen.findByRole('tooltip')).toHaveTextContent('Expires in 3 months');
    await user.unhover(screen.getByRole('img', {name: 'Active'}));

    await user.hover(screen.getByRole('img', {name: 'Expired'}));
    await waitFor(() => expect(screen.getByRole('tooltip')).toHaveTextContent('Expired 13 days ago'));
  });

  it('should say an agent has no expiry date when its lifespan has no end', async () => {
    const user = userEvent.setup();
    vi.mocked(useGetAgents).mockReturnValue({
      data: {...mockAgentsData, agents: [{...mockAgentsData.agents[0], lifespan: {phase: 'UNBOUNDED'}}]},
      isLoading: false,
      error: null,
    } as ReturnType<typeof useGetAgents>);

    renderComponent();

    await user.hover(screen.getByRole('img', {name: 'Active'}));
    expect(await screen.findByRole('tooltip')).toHaveTextContent('No expiry date');
  });

  it('should keep the plain status text when the read reports no lifespan', async () => {
    const user = userEvent.setup();
    vi.mocked(useGetAgents).mockReturnValue({
      data: {...mockAgentsData, agents: [mockAgentsData.agents[0]]},
      isLoading: false,
      error: null,
    } as ReturnType<typeof useGetAgents>);

    renderComponent();

    await user.hover(screen.getByRole('img', {name: 'Active'}));
    expect(await screen.findByRole('tooltip')).toHaveTextContent('This agent can authenticate normally.');
  });

  it("should keep the status indicators in the grid's roving focus rather than the page tab order", () => {
    renderComponent();

    const indicators = screen.getAllByRole('img', {name: 'Active'});
    expect(indicators.length).toBeGreaterThan(0);
    indicators.forEach((indicator) => expect(indicator).toHaveAttribute('tabindex', '-1'));
  });

  it('should fall back to the agent id when an agent has no display value', () => {
    vi.mocked(useGetAgents).mockReturnValue({
      data: {...mockAgentsData, agents: [{...mockAgentsData.agents[0], display: undefined}]},
      isLoading: false,
      error: null,
    } as ReturnType<typeof useGetAgents>);

    renderComponent();

    expect(screen.getAllByText('agent-1').length).toBeGreaterThan(0);
    expect(screen.queryByText('Test Agent 1')).not.toBeInTheDocument();
  });

  it('should display agent ids', () => {
    vi.mocked(useGetAgents).mockReturnValue({
      data: mockAgentsData,
      isLoading: false,
      error: null,
    } as ReturnType<typeof useGetAgents>);

    renderComponent();

    expect(screen.getByText('agent-1')).toBeInTheDocument();
    expect(screen.getByText('agent-2')).toBeInTheDocument();
  });

  it("should show each agent's type by its display name", () => {
    mockUseGetAllAgentTypes.mockReturnValue({
      data: [
        {id: 'type-1', handle: 'default', displayName: 'Default', ouId: 'ou-1'},
        {id: 'type-2', handle: 'assistant', displayName: 'Research assistant', ouId: 'ou-2'},
      ],
    });
    vi.mocked(useGetAgents).mockReturnValue({
      data: {...mockAgentsData, agents: [mockAgentsData.agents[0], {...mockAgentsData.agents[1], type: 'assistant'}]},
      isLoading: false,
      error: null,
    } as ReturnType<typeof useGetAgents>);

    renderComponent();

    const [firstRow, secondRow] = screen.getAllByRole('row');
    expect(within(firstRow).getByText('Default')).toBeInTheDocument();
    expect(within(secondRow).getByText('Research assistant')).toBeInTheDocument();
    expect(within(secondRow).queryByText('Default')).not.toBeInTheDocument();
  });

  it('should show the type handle when the agent types have not loaded', () => {
    mockUseGetAllAgentTypes.mockReturnValue({data: undefined});
    vi.mocked(useGetAgents).mockReturnValue({
      data: mockAgentsData,
      isLoading: false,
      error: null,
    } as ReturnType<typeof useGetAgents>);

    renderComponent();

    expect(screen.getAllByText('default')).toHaveLength(2);
  });

  it('should display ouHandle when present and ouId otherwise', () => {
    vi.mocked(useGetAgents).mockReturnValue({
      data: mockAgentsData,
      isLoading: false,
      error: null,
    } as ReturnType<typeof useGetAgents>);

    renderComponent();

    expect(screen.getByText('engineering')).toBeInTheDocument();
    expect(screen.getByText('ou-2')).toBeInTheDocument();
  });

  it('should display "-" when both ouHandle and ouId are missing', () => {
    const dataWithMissingOu: AgentListResponse = {
      ...mockAgentsData,
      agents: [
        {
          ...mockAgentsData.agents[0],
          ouHandle: undefined,
          ouId: undefined as unknown as string,
        },
      ],
    };

    vi.mocked(useGetAgents).mockReturnValue({
      data: dataWithMissingOu,
      isLoading: false,
      error: null,
    } as ReturnType<typeof useGetAgents>);

    renderComponent();

    expect(screen.getByText('-')).toBeInTheDocument();
  });

  it('hides the edit and delete row actions when the admin may only view agents', () => {
    vi.mocked(useGetAgents).mockReturnValue({
      data: mockAgentsData,
      isLoading: false,
      error: null,
    } as ReturnType<typeof useGetAgents>);

    render(
      <CapabilitiesProvider capabilities={viewOnly}>
        <AgentsList />
      </CapabilitiesProvider>,
    );

    expect(screen.getByRole('grid')).toBeInTheDocument();
    expect(screen.queryByRole('button', {name: /delete/i})).not.toBeInTheDocument();
    expect(screen.queryByRole('button', {name: /edit/i})).not.toBeInTheDocument();
  });

  it('should open delete dialog when clicking Delete action', async () => {
    const user = userEvent.setup();

    vi.mocked(useGetAgents).mockReturnValue({
      data: mockAgentsData,
      isLoading: false,
      error: null,
    } as ReturnType<typeof useGetAgents>);

    renderComponent();

    const deleteButtons = screen.getAllByRole('button', {name: /delete/i});
    await user.click(deleteButtons[0]);

    await waitFor(() => {
      expect(screen.getByTestId('delete-dialog')).toBeInTheDocument();
    });
  });

  it('should close delete dialog when cancelled', async () => {
    const user = userEvent.setup();

    vi.mocked(useGetAgents).mockReturnValue({
      data: mockAgentsData,
      isLoading: false,
      error: null,
    } as ReturnType<typeof useGetAgents>);

    renderComponent();

    const deleteButtons = screen.getAllByRole('button', {name: /delete/i});
    await user.click(deleteButtons[0]);

    await waitFor(() => {
      expect(screen.getByTestId('delete-dialog')).toBeInTheDocument();
    });

    const cancelButton = screen.getByRole('button', {name: /cancel/i});
    await user.click(cancelButton);

    await waitFor(() => {
      expect(screen.queryByTestId('delete-dialog')).not.toBeInTheDocument();
    });
  });

  it('should navigate to agent edit page when clicking row', async () => {
    const user = userEvent.setup();

    vi.mocked(useGetAgents).mockReturnValue({
      data: mockAgentsData,
      isLoading: false,
      error: null,
    } as ReturnType<typeof useGetAgents>);

    renderComponent();

    const rows = screen.getAllByRole('row');
    await user.click(rows[0]);

    await waitFor(() => {
      expect(mockNavigate).toHaveBeenCalledWith('/agents/agent-1');
    });
  });

  it('should navigate to agent when Edit action button is clicked', async () => {
    const user = userEvent.setup();

    vi.mocked(useGetAgents).mockReturnValue({
      data: mockAgentsData,
      isLoading: false,
      error: null,
    } as ReturnType<typeof useGetAgents>);

    renderComponent();

    const editButtons = screen.getAllByRole('button', {name: /^edit$/i});
    expect(editButtons.length).toBeGreaterThan(0);
    await user.click(editButtons[0]);

    await waitFor(() => {
      expect(mockNavigate).toHaveBeenCalledWith('/agents/agent-1');
    });
  });

  it('should log error when navigation fails', async () => {
    const user = userEvent.setup();
    const navigationError = new Error('Navigation failed');
    mockNavigate.mockRejectedValueOnce(navigationError);

    vi.mocked(useGetAgents).mockReturnValue({
      data: mockAgentsData,
      isLoading: false,
      error: null,
    } as ReturnType<typeof useGetAgents>);

    renderComponent();

    const rows = screen.getAllByRole('row');
    await user.click(rows[0]);

    await waitFor(() => {
      expect(mockLoggerError).toHaveBeenCalledWith(
        'Failed to navigate to agent',
        expect.objectContaining({
          error: navigationError,
          agentId: 'agent-1',
        }),
      );
    });
  });

  it('should render the empty notice in place of the grid for an empty agents list', () => {
    vi.mocked(useGetAgents).mockReturnValue({
      data: {totalResults: 0, startIndex: 0, count: 0, agents: []},
      isLoading: false,
      error: null,
    } as unknown as ReturnType<typeof useGetAgents>);

    renderComponent();

    expect(screen.getByRole('heading', {level: 2})).toBeInTheDocument();
    expect(screen.queryByRole('grid')).not.toBeInTheDocument();
  });

  it('shows where each agent is along the deploy path only where the app says so, in the grid focus', () => {
    vi.mocked(useGetAgents).mockReturnValue({
      data: mockAgentsData,
      isLoading: false,
      error: null,
    } as ReturnType<typeof useGetAgents>);
    const {unmount} = renderComponent();
    // Without the app saying where resources are, the list has no deployment column.
    const cellsWithout = screen.getAllByRole('row')[0].children.length;
    unmount();

    render(
      <DeployStatusProvider value={{statusOf: () => ({state: 'notPromoted', target: 'Prod'}), openDeploy: vi.fn()}}>
        <AgentsList />
      </DeployStatusProvider>,
    );
    expect(screen.getAllByRole('row')[0].children.length).toBe(cellsWithout + 1);
    const chips = screen.getAllByTestId('resource-deploy-status');
    expect(chips[0]).toHaveTextContent('Not in Prod');
    chips.forEach((chip) => expect(chip).toHaveAttribute('tabindex', '-1'));
  });

  describe('personal agents', () => {
    const personalAgentsData: AgentListResponse = {
      ...mockAgentsData,
      agents: [{...mockAgentsData.agents[0], kind: 'personal-assistant'}, mockAgentsData.agents[1]],
    };

    beforeEach(() => {
      vi.mocked(useGetAgents).mockReturnValue({
        data: personalAgentsData,
        isLoading: false,
        error: null,
      } as ReturnType<typeof useGetAgents>);
    });

    it('marks only the personal agent with a Personal chip', () => {
      renderComponent();

      const rows = screen.getAllByRole('row');
      expect(within(rows[0]).getByText('Personal')).toBeInTheDocument();
      expect(within(rows[1]).queryByText('Personal')).not.toBeInTheDocument();
    });

    it('lists every agent until Personal agents is chosen', async () => {
      const user = userEvent.setup();
      renderComponent();

      expect(vi.mocked(useGetAgents)).toHaveBeenLastCalledWith({includeAll: true});

      await user.click(screen.getByRole('tab', {name: 'Personal agents'}));
      expect(vi.mocked(useGetAgents)).toHaveBeenLastCalledWith({kind: 'personal-assistant', includeAll: true});

      await user.click(screen.getByRole('tab', {name: 'All'}));
      expect(vi.mocked(useGetAgents)).toHaveBeenLastCalledWith({includeAll: true});
    });

    it('keeps the view tabs when the list fails to load, so another view can be chosen', async () => {
      const user = userEvent.setup();
      vi.mocked(useGetAgents).mockReturnValue({
        data: undefined,
        isLoading: false,
        error: new Error('Failed to load agents'),
      } as ReturnType<typeof useGetAgents>);
      renderComponent();

      await user.click(screen.getByRole('tab', {name: 'Personal agents'}));
      expect(vi.mocked(useGetAgents)).toHaveBeenLastCalledWith({kind: 'personal-assistant', includeAll: true});
      expect(screen.getByText('Failed to load agents')).toBeInTheDocument();

      await user.click(screen.getByRole('tab', {name: 'All'}));
      expect(vi.mocked(useGetAgents)).toHaveBeenLastCalledWith({includeAll: true});
    });

    it('shows the personal empty notice, with the create action, when no personal agents exist', async () => {
      const user = userEvent.setup();
      vi.mocked(useGetAgents).mockReturnValue({
        data: {totalResults: 0, startIndex: 0, count: 0, agents: []},
        isLoading: false,
        error: null,
      } as unknown as ReturnType<typeof useGetAgents>);
      render(<AgentsList emptyAction={<button type="button">Add agent</button>} />);

      await user.click(screen.getByRole('tab', {name: 'Personal agents'}));

      expect(screen.getByRole('heading', {level: 2, name: 'No personal agents yet'})).toBeInTheDocument();
      expect(screen.getByText('Agents that users own appear here.')).toBeInTheDocument();
      expect(screen.getByRole('button', {name: 'Add agent'})).toBeInTheDocument();
    });

    it('offers no personal view inside a project, whose list filters only by organization unit', () => {
      render(
        <ProjectScopeProvider project={{id: 'project-1'}}>
          <AgentsList />
        </ProjectScopeProvider>,
      );

      expect(screen.queryByRole('tab', {name: 'Personal agents'})).not.toBeInTheDocument();
      expect(vi.mocked(useGetAgents)).toHaveBeenLastCalledWith({});
    });
  });
});
