// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {render, screen, fireEvent} from '@testing-library/react';
import {describe, it, expect, vi, beforeEach} from 'vitest';
import type {Step} from '../../../../../models/steps';
import ExecutionMinimal from '../ExecutionMinimal';

// Mock @xyflow/react
const mockUseNodeId = vi.fn((): string | null => 'execution-node-id');

vi.mock('@xyflow/react', () => ({
  useNodeId: () => mockUseNodeId(),
  useReactFlow: vi.fn(() => ({deleteElements: vi.fn()})),
  Handle: ({
    type,
    position,
    id = '',
    'data-handle': dataHandle = '',
  }: {
    type: string;
    position: string;
    id?: string;
    'data-handle'?: string;
  }) => (
    <div
      data-testid={`handle-${type}${dataHandle ? `-${dataHandle}` : ''}`}
      data-position={position}
      data-id={id}
      data-handle={dataHandle}
    />
  ),
  Position: {
    Left: 'left',
    Right: 'right',
    Top: 'top',
    Bottom: 'bottom',
  },
}));

// Mock useInteractionState
const mockSetLastInteractedResource = vi.fn();
const mockSetLastInteractedStepId = vi.fn();

vi.mock('../../../../../hooks/useInteractionState', () => ({
  default: () => ({
    setLastInteractedResource: mockSetLastInteractedResource,
    setLastInteractedStepId: mockSetLastInteractedStepId,
  }),
}));

// Mock useUIPanelState
const mockSetIsOpenResourcePropertiesPanel = vi.fn();

vi.mock('../../../../../hooks/useUIPanelState', () => ({
  default: () => ({
    setIsOpenResourcePropertiesPanel: mockSetIsOpenResourcePropertiesPanel,
  }),
}));

// Mock react-i18next
vi.mock('react-i18next', async (importOriginal) => ({
  ...(await importOriginal<typeof import('react-i18next')>()),
  useTranslation: () => ({
    t: (key: string) => key,
  }),
}));

// Mock ExecutionFactory
vi.mock('../execution-factory/ExecutionFactory', () => ({
  default: ({resource}: {resource: Step}) => (
    <div data-testid="execution-factory" data-resource-id={resource?.id}>
      ExecutionFactory
    </div>
  ),
}));

// Mock VisualFlowConstants
vi.mock('../../../../../constants/VisualFlowConstants', () => ({
  default: {
    FLOW_BUILDER_NEXT_HANDLE_SUFFIX: '-next',
    FLOW_BUILDER_INCOMPLETE_HANDLE_SUFFIX: '-incomplete',
    FLOW_BUILDER_RESUME_HANDLE_SUFFIX: '-resume',
    FLOW_BUILDER_RESEND_HANDLE_SUFFIX: '-resend',
  },
}));

// Create mock resource
const createMockResource = (overrides: Partial<Step> = {}): Step =>
  ({
    id: 'execution-1',
    type: 'TASK_EXECUTION',
    position: {x: 0, y: 0},
    size: {width: 200, height: 100},
    display: {
      label: 'Test Executor',
      image: 'test-image.svg',
      showOnResourcePanel: true,
    },
    data: {
      action: {
        executor: {
          name: 'TestExecutor',
        },
      },
      config: {
        testConfig: 'value',
      },
    },
    config: {},
    ...overrides,
  }) as Step;

describe('ExecutionMinimal', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockUseNodeId.mockReturnValue('execution-node-id');
  });

  describe('Rendering', () => {
    it('should render the step id in the header', () => {
      const resource = createMockResource();
      render(<ExecutionMinimal resource={resource} />);

      expect(screen.getByText('execution-node-id')).toBeInTheDocument();
    });

    it('should render ExecutionFactory component', () => {
      const resource = createMockResource();
      render(<ExecutionMinimal resource={resource} />);

      expect(screen.getByTestId('execution-factory')).toBeInTheDocument();
    });

    it('should show a description hint icon in the header instead of the description text', () => {
      const resource = createMockResource({
        display: {
          label: 'Check SSO Session',
          description: 'Can the following authentication be skipped by reusing the existing session?',
          image: '',
          showOnResourcePanel: true,
        },
      });
      render(<ExecutionMinimal resource={resource} />);

      expect(screen.getByTestId('execution-description-hint')).toBeInTheDocument();
      expect(
        screen.queryByText('Can the following authentication be skipped by reusing the existing session?'),
      ).not.toBeInTheDocument();
    });

    it('should reveal the description in a tooltip when the header hint icon is hovered', async () => {
      const resource = createMockResource({
        display: {
          label: 'Check SSO Session',
          description: 'Can the following authentication be skipped by reusing the existing session?',
          image: '',
          showOnResourcePanel: true,
        },
      });
      render(<ExecutionMinimal resource={resource} />);

      fireEvent.mouseOver(screen.getByTestId('execution-description-hint'));

      expect(
        await screen.findByText('Can the following authentication be skipped by reusing the existing session?'),
      ).toBeInTheDocument();
    });

    it('should not render a description hint icon when there is no description', () => {
      const resource = createMockResource();
      render(<ExecutionMinimal resource={resource} />);

      expect(screen.queryByTestId('execution-description-hint')).not.toBeInTheDocument();
    });

    it('should render target handle on the left', () => {
      const resource = createMockResource();
      render(<ExecutionMinimal resource={resource} />);

      const targetHandle = screen.getByTestId('handle-target');
      expect(targetHandle).toHaveAttribute('data-position', 'left');
    });

    it('should render source handle on the right with correct id', () => {
      const resource = createMockResource({id: 'test-execution'});
      render(<ExecutionMinimal resource={resource} />);

      // When no branching support, the handle carries no outcome marker
      const sourceHandle = screen.getByTestId('handle-source');
      expect(sourceHandle).toHaveAttribute('data-position', 'right');
      expect(sourceHandle).toHaveAttribute('data-id', 'test-execution-next');
    });
  });

  describe('Branching Handles', () => {
    it('should render only success handle when onFailure is not present', () => {
      const resource = createMockResource({
        data: {
          action: {
            executor: {name: 'TestExecutor'},
            onSuccess: '',
          },
        },
      });
      render(<ExecutionMinimal resource={resource} />);

      // Success handle should be present (no outcome marker when no branching)
      expect(screen.getByTestId('handle-source')).toBeInTheDocument();
      // Failure handle should NOT be present
      expect(screen.queryByTestId('handle-source-execution-handle-failure')).not.toBeInTheDocument();
    });

    it('should render both success and failure handles when onFailure property exists (even if empty)', () => {
      const resource = createMockResource({
        data: {
          action: {
            executor: {name: 'TestExecutor'},
            onSuccess: '',
            onFailure: '',
          },
        },
      });
      render(<ExecutionMinimal resource={resource} />);

      // Both handles should be present
      expect(screen.getByTestId('handle-source-execution-handle-success')).toBeInTheDocument();
      expect(screen.getByTestId('handle-source-execution-handle-failure')).toBeInTheDocument();
    });

    it('should render both handles when onFailure has a value', () => {
      const resource = createMockResource({
        data: {
          action: {
            executor: {name: 'TestExecutor'},
            onSuccess: 'step-2',
            onFailure: 'step-3',
          },
        },
      });
      render(<ExecutionMinimal resource={resource} />);

      // Both handles should be present
      expect(screen.getByTestId('handle-source-execution-handle-success')).toBeInTheDocument();
      expect(screen.getByTestId('handle-source-execution-handle-failure')).toBeInTheDocument();
    });

    it('should use custom outcome labels from display.outcomes', () => {
      const resource = createMockResource({
        display: {
          label: 'SSO Check',
          image: '',
          showOnResourcePanel: true,
          outcomes: {success: 'Available', failure: 'Unavailable'},
        },
        data: {
          action: {
            executor: {name: 'SSOCheckExecutor'},
            onSuccess: '',
            onFailure: '',
          },
        },
      });
      render(<ExecutionMinimal resource={resource} />);

      expect(screen.getByLabelText('Available')).toBeInTheDocument();
      expect(screen.getByLabelText('Unavailable')).toBeInTheDocument();
    });

    it('should wrap handles in tooltips when both handles are present', () => {
      const resource = createMockResource({
        data: {
          action: {
            executor: {name: 'TestExecutor'},
            onSuccess: '',
            onFailure: '',
          },
        },
      });
      render(<ExecutionMinimal resource={resource} />);

      // Both handles should be present (tooltips are shown on hover, not as visible text)
      expect(screen.getByTestId('handle-source-execution-handle-success')).toBeInTheDocument();
      expect(screen.getByTestId('handle-source-execution-handle-failure')).toBeInTheDocument();
    });

    it('should give the content a minimum height when onFailure exists', () => {
      const resource = createMockResource({
        data: {
          action: {
            executor: {name: 'TestExecutor'},
            onSuccess: '',
            onFailure: '',
          },
        },
      });
      render(<ExecutionMinimal resource={resource} />);

      expect(screen.getByTestId('execution-minimal-step-content')).toHaveStyle({minHeight: '60px'});
    });

    it('should not give the content a minimum height when onFailure does not exist', () => {
      const resource = createMockResource({
        data: {
          action: {
            executor: {name: 'TestExecutor'},
            onSuccess: '',
          },
        },
      });
      render(<ExecutionMinimal resource={resource} />);

      expect(screen.getByTestId('execution-minimal-step-content')).not.toHaveStyle({minHeight: '60px'});
    });

    it('should render incomplete handle when onIncomplete property exists', () => {
      const resource = createMockResource({
        data: {
          action: {
            executor: {name: 'TestExecutor'},
            onSuccess: '',
            onIncomplete: '',
          },
        },
      });
      render(<ExecutionMinimal resource={resource} />);

      const incompleteHandle = screen.getByTestId('handle-source-execution-handle-incomplete');
      expect(incompleteHandle).toBeInTheDocument();
      expect(incompleteHandle).toHaveAttribute('data-position', 'top');
    });

    it('should render incomplete handle with correct id', () => {
      const resource = createMockResource({
        id: 'test-execution',
        data: {
          action: {
            executor: {name: 'TestExecutor'},
            onIncomplete: 'step-4',
          },
        },
      });
      render(<ExecutionMinimal resource={resource} />);

      const incompleteHandle = screen.getByTestId('handle-source-execution-handle-incomplete');
      expect(incompleteHandle).toHaveAttribute('data-id', 'test-execution-incomplete');
    });

    it('should render resume handle on top with the resume-suffixed id when onResume exists', () => {
      const resource = createMockResource({
        id: 'test-execution',
        data: {action: {executor: {name: 'HandoffExecutor'}, onResume: ''}},
      });
      render(<ExecutionMinimal resource={resource} />);

      const resumeHandle = screen.getByTestId('handle-source-execution-handle-resume');
      expect(resumeHandle).toHaveAttribute('data-position', 'top');
      expect(resumeHandle).toHaveAttribute('data-id', 'test-execution-resume');
      expect(screen.queryByTestId('handle-source-execution-handle-incomplete')).not.toBeInTheDocument();
    });

    it('should not render resume handle when onResume is missing', () => {
      const resource = createMockResource({
        data: {action: {executor: {name: 'TestExecutor'}, onSuccess: '', onIncomplete: ''}},
      });
      render(<ExecutionMinimal resource={resource} />);

      expect(screen.queryByTestId('handle-source-execution-handle-resume')).not.toBeInTheDocument();
    });

    it('should render resend handle at the bottom with the resend-suffixed id when onResend exists', () => {
      const resource = createMockResource({
        id: 'test-execution',
        data: {
          action: {executor: {name: 'HandoffExecutor'}, onResume: '', onResend: ''},
        },
      });
      render(<ExecutionMinimal resource={resource} />);

      const resendHandle = screen.getByTestId('handle-source-execution-handle-resend');
      expect(resendHandle).toHaveAttribute('data-position', 'bottom');
      expect(resendHandle).toHaveAttribute('data-id', 'test-execution-resend');
      expect(screen.getByTestId('handle-source-execution-handle-resume')).toBeInTheDocument();
    });

    it('should render no success or failure handle on a handoff step, which ends its run', () => {
      const resource = createMockResource({
        data: {action: {executor: {name: 'HandoffExecutor'}, onResume: '', onResend: ''}},
      });
      const {container} = render(<ExecutionMinimal resource={resource} />);

      expect(container.querySelector('[data-testid^="handle-source"][data-position="right"]')).toBeNull();
      expect(screen.queryByTestId('handle-source-execution-handle-failure')).not.toBeInTheDocument();
    });

    it('should not render resend handle when onResend is missing', () => {
      const resource = createMockResource({
        data: {action: {executor: {name: 'HandoffExecutor'}, onResume: ''}},
      });
      render(<ExecutionMinimal resource={resource} />);

      expect(screen.queryByTestId('handle-source-execution-handle-resend')).not.toBeInTheDocument();
    });

    it('should not render incomplete handle when onIncomplete property is missing', () => {
      const resource = createMockResource({
        data: {
          action: {
            executor: {name: 'TestExecutor'},
            onSuccess: '',
          },
        },
      });
      render(<ExecutionMinimal resource={resource} />);

      expect(screen.queryByTestId('handle-source-execution-handle-incomplete')).not.toBeInTheDocument();
    });
  });

  describe('Display Label (header fallback without node context)', () => {
    beforeEach(() => {
      mockUseNodeId.mockReturnValue(null);
    });

    it('should display label from resource.display.label', () => {
      const resource = createMockResource({
        display: {label: 'Custom Label', image: 'test.svg', showOnResourcePanel: true},
      });
      render(<ExecutionMinimal resource={resource} />);

      expect(screen.getByText('Custom Label')).toBeInTheDocument();
    });

    it('should fallback to executor name when display.label is not provided', () => {
      const resource = createMockResource({
        display: undefined,
        data: {
          action: {
            executor: {
              name: 'FallbackExecutor',
            },
          },
        },
      });
      render(<ExecutionMinimal resource={resource} />);

      expect(screen.getByText('FallbackExecutor')).toBeInTheDocument();
    });

    it('should fallback to "Executor" when both display.label and executor name are not provided', () => {
      const resource = createMockResource({
        display: undefined,
        data: {},
      });
      render(<ExecutionMinimal resource={resource} />);

      expect(screen.getByText('Executor')).toBeInTheDocument();
    });
  });

  describe('Config Button Click', () => {
    it('should set last interacted step id when config button is clicked', () => {
      const resource = createMockResource();
      render(<ExecutionMinimal resource={resource} />);

      const configButton = screen.getByRole('button', {name: 'flows:core.executions.tooltip.configurationHint'});
      fireEvent.click(configButton);

      expect(mockSetLastInteractedStepId).toHaveBeenCalledWith('execution-node-id');
    });

    it('should set last interacted resource with merged config when config button is clicked', () => {
      const resource = createMockResource({
        config: {field: {name: 'test', type: 'TEXT'}, styles: {}} as unknown as Step['config'],
        data: {
          action: {executor: {name: 'Test'}},
          config: {dataConfig: 'dataValue'},
        },
      });
      render(<ExecutionMinimal resource={resource} />);

      const configButton = screen.getByRole('button', {name: 'flows:core.executions.tooltip.configurationHint'});
      fireEvent.click(configButton);

      expect(mockSetLastInteractedResource).toHaveBeenCalledWith(
        expect.objectContaining({
          config: expect.objectContaining({
            dataConfig: 'dataValue',
          }) as Record<string, unknown>,
        }),
      );
    });

    it('should open resource properties panel when config button is clicked', () => {
      const resource = createMockResource();
      render(<ExecutionMinimal resource={resource} />);

      const configButton = screen.getByRole('button', {name: 'flows:core.executions.tooltip.configurationHint'});
      fireEvent.click(configButton);

      expect(mockSetIsOpenResourcePropertiesPanel).toHaveBeenCalledWith(true);
    });

    it('should set step id to empty string when useNodeId returns empty string', () => {
      mockUseNodeId.mockReturnValue('');
      const resource = createMockResource();
      render(<ExecutionMinimal resource={resource} />);

      const configButton = screen.getByRole('button', {name: 'flows:core.executions.tooltip.configurationHint'});
      fireEvent.click(configButton);

      // Empty string is not null, so setLastInteractedStepId IS called
      expect(mockSetLastInteractedStepId).toHaveBeenCalledWith('');
    });

    it('should not set step id when useNodeId returns null', () => {
      mockUseNodeId.mockReturnValue(null);
      const resource = createMockResource();
      render(<ExecutionMinimal resource={resource} />);

      const configButton = screen.getByRole('button', {name: 'flows:core.executions.tooltip.configurationHint'});
      fireEvent.click(configButton);

      expect(mockSetLastInteractedStepId).not.toHaveBeenCalled();
    });
  });

  describe('Card Click', () => {
    it('should set last interacted step id when card is clicked', () => {
      const resource = createMockResource({id: 'clicked-resource'});
      render(<ExecutionMinimal resource={resource} />);

      const executionFactory = screen.getByTestId('execution-factory');
      const card = executionFactory.parentElement;
      if (card) {
        fireEvent.click(card);
      }

      expect(mockSetLastInteractedStepId).toHaveBeenCalledWith('clicked-resource');
    });

    it('should set last interacted resource when card is clicked', () => {
      const resource = createMockResource({id: 'clicked-resource'});
      render(<ExecutionMinimal resource={resource} />);

      const executionFactory = screen.getByTestId('execution-factory');
      const card = executionFactory.parentElement;
      if (card) {
        fireEvent.click(card);
      }

      expect(mockSetLastInteractedResource).toHaveBeenCalledWith(resource);
    });
  });

  describe('Config Merging', () => {
    it('should handle undefined resource.config', () => {
      const resource = createMockResource({
        config: undefined,
        data: {
          action: {executor: {name: 'Test'}},
          config: {dataConfig: 'value'},
        },
      });
      render(<ExecutionMinimal resource={resource} />);

      const configButton = screen.getByRole('button', {name: 'flows:core.executions.tooltip.configurationHint'});
      fireEvent.click(configButton);

      expect(mockSetLastInteractedResource).toHaveBeenCalledWith(
        expect.objectContaining({
          config: expect.objectContaining({
            dataConfig: 'value',
          }) as Record<string, unknown>,
        }),
      );
    });

    it('should handle undefined data.config', () => {
      const resource = createMockResource({
        config: {field: {name: 'test', type: 'TEXT'}, styles: {}} as unknown as Step['config'],
        data: {
          action: {executor: {name: 'Test'}},
        },
      });
      render(<ExecutionMinimal resource={resource} />);

      const configButton = screen.getByRole('button', {name: 'flows:core.executions.tooltip.configurationHint'});
      fireEvent.click(configButton);

      expect(mockSetLastInteractedResource).toHaveBeenCalledWith(
        expect.objectContaining({
          config: expect.objectContaining({
            field: {name: 'test', type: 'TEXT'},
          }) as Record<string, unknown>,
        }),
      );
    });

    it('should handle null data.config', () => {
      const resource = createMockResource({
        config: {field: {name: 'test', type: 'TEXT'}, styles: {}} as unknown as Step['config'],
        data: {
          action: {executor: {name: 'Test'}},
          config: null,
        },
      });
      render(<ExecutionMinimal resource={resource} />);

      const configButton = screen.getByRole('button', {name: 'flows:core.executions.tooltip.configurationHint'});
      fireEvent.click(configButton);

      expect(mockSetLastInteractedResource).toHaveBeenCalledWith(
        expect.objectContaining({
          config: expect.objectContaining({
            field: {name: 'test', type: 'TEXT'},
          }) as Record<string, unknown>,
        }),
      );
    });
  });

  describe('Tooltip', () => {
    it('should display configuration hint tooltip on config button', () => {
      const resource = createMockResource();
      render(<ExecutionMinimal resource={resource} />);

      // The tooltip title should be the translation key
      const configButton = screen.getByRole('button', {name: 'flows:core.executions.tooltip.configurationHint'});
      expect(configButton).toBeInTheDocument();
    });
  });
});
