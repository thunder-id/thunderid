// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {act} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {DesignContext, type DesignContextType} from '@thunderid/design';
import {render as testRender, screen, fireEvent, waitFor} from '@thunderid/test-utils';
import {afterEach, describe, expect, it, vi, beforeEach, type MockInstance} from 'vitest';
import AcceptInviteBox, {type FlowChangeResponse} from '../AcceptInviteBox';

const {mockLogger} = vi.hoisted(() => ({
  mockLogger: {
    error: vi.fn(),
    warn: vi.fn(),
    info: vi.fn(),
    debug: vi.fn(),
  },
}));

vi.mock('@thunderid/logger/react', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@thunderid/logger/react')>();

  return {
    ...actual,
    useLogger: () => mockLogger,
  };
});

// Mock useDesign
const mockUseDesign = vi.fn();
vi.mock('@thunderid/design', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@thunderid/design')>();
  return {
    ...actual,
    // eslint-disable-next-line @typescript-eslint/no-unsafe-return
    useDesign: () => mockUseDesign(),
    mapEmbeddedFlowTextVariant: (variant: string) => {
      switch (variant) {
        case 'H1':
          return 'h1';
        case 'H2':
          return 'h2';
        default:
          return 'body1';
      }
    },
  };
});

// Wrap renders with DesignContext so real adapters inside FlowComponentRenderer can access it
const render = (ui: React.ReactElement) => {
  const designValue: DesignContextType = {
    isDesignEnabled: false,
    isLoading: false,
    ...(mockUseDesign() as Partial<DesignContextType>),
  };
  return testRender(<DesignContext.Provider value={designValue}>{ui}</DesignContext.Provider>);
};

// Mock react-i18next so a test can make a specific message key resolve to a translation, the way a
// deployment-supplied translation bundle does. Keys with no entry fall back to the caller's default
// value, matching the untranslated behavior the other tests rely on.
const {mockTranslations} = vi.hoisted(() => ({mockTranslations: {} as Record<string, string>}));
vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, defaultValue?: string) => mockTranslations[key] ?? defaultValue ?? key,
  }),
}));

// Mock useTemplateLiteralResolver
vi.mock('@thunderid/hooks', () => ({
  useTemplateLiteralResolver: () => ({
    resolve: (key: string) => key,
  }),
}));

// Mock useConfig
const mockGetServerUrl = vi.fn().mockReturnValue('https://api.example.com');
vi.mock('@thunderid/contexts', () => ({
  useConfig: () => ({
    getServerUrl: mockGetServerUrl,
  }),
}));

// Mock react-router hooks
const mockNavigate = vi.fn();
const mockSearchParams = new URLSearchParams();
vi.mock('react-router', () => ({
  useNavigate: () => mockNavigate,
  useSearchParams: () => [mockSearchParams],
}));

// Mock ThunderID BaseAcceptInvite component
const mockHandleSubmit = vi.fn().mockResolvedValue(undefined);
const mockHandleInputChange = vi.fn();

interface MockAcceptInviteRenderProps {
  values: Record<string, string>;
  fieldErrors: Record<string, string>;
  error: {message: string} | null;
  touched: Record<string, boolean>;
  handleInputChange: typeof mockHandleInputChange;
  handleSubmit: typeof mockHandleSubmit;
  isLoading: boolean;
  components: unknown[];
  isComplete: boolean;
  isValidatingToken: boolean;
  isTokenInvalid: boolean;
  isValid: boolean;
}

// Factory function to create fresh mock props for each test
const createMockAcceptInviteRenderProps = (
  overrides: Partial<MockAcceptInviteRenderProps> = {},
): MockAcceptInviteRenderProps => ({
  values: {},
  fieldErrors: {},
  error: null,
  touched: {},
  handleInputChange: mockHandleInputChange,
  handleSubmit: mockHandleSubmit,
  isLoading: false,
  components: [],
  isComplete: false,
  isValidatingToken: false,
  isTokenInvalid: false,
  isValid: true,
  ...overrides,
});

let mockAcceptInviteRenderProps: MockAcceptInviteRenderProps = createMockAcceptInviteRenderProps();

// Track props passed to BaseAcceptInvite
let capturedOnGoToSignIn: (() => void) | undefined;
let capturedOnComplete: (() => void) | undefined;
let capturedOnError: ((error: Error) => void) | undefined;
let capturedOnFlowChange: ((response: FlowChangeResponse) => void) | undefined;
let capturedOnSubmit: ((payload: Record<string, unknown>) => Promise<unknown>) | undefined;
let capturedExecutionId: string | undefined;
let capturedInviteToken: string | undefined;
const mockUseThunderID = vi.fn().mockReturnValue({
  resolveFlowTemplateLiterals: (template: string) => template,
});

vi.mock('@thunderid/react', async () => {
  const actual = await vi.importActual('@thunderid/react');
  return {
    ...actual,
    useThunderID: () => mockUseThunderID() as {resolveFlowTemplateLiterals: (t: string) => string; meta: unknown},
    BaseAcceptInvite: ({
      children,
      onSubmit,
      executionId = undefined,
      inviteToken = undefined,
      onGoToSignIn = undefined,
      onComplete = undefined,
      onError = undefined,
      onFlowChange = undefined,
    }: {
      children: (props: typeof mockAcceptInviteRenderProps) => React.ReactNode;
      onSubmit: (payload: Record<string, unknown>) => Promise<unknown>;
      executionId?: string;
      inviteToken?: string;
      onGoToSignIn?: () => void;
      onComplete?: () => void;
      onError?: (error: Error) => void;
      onFlowChange?: (response: FlowChangeResponse) => void;
    }) => {
      capturedOnSubmit = onSubmit;
      capturedExecutionId = executionId;
      capturedInviteToken = inviteToken;
      capturedOnGoToSignIn = onGoToSignIn;
      capturedOnComplete = onComplete;
      capturedOnError = onError;
      capturedOnFlowChange = onFlowChange;
      return <div data-testid="thunderid-accept-invite">{children(mockAcceptInviteRenderProps)}</div>;
    },
    EmbeddedFlowComponentType: {
      Text: 'TEXT',
      Block: 'BLOCK',
      TextInput: 'TEXT_INPUT',
      PasswordInput: 'PASSWORD_INPUT',
      Action: 'ACTION',
    },
    EmbeddedFlowEventType: {
      Submit: 'SUBMIT',
      Trigger: 'TRIGGER',
    },
  };
});

describe('AcceptInviteBox', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockUseThunderID.mockReturnValue({
      resolveFlowTemplateLiterals: (template: string) => template,
    });
    mockUseDesign.mockReturnValue({
      isDesignEnabled: false,
    });
    mockGetServerUrl.mockReturnValue('https://api.example.com');
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps();
  });

  it('renders without crashing', () => {
    const {container} = render(<AcceptInviteBox />);
    expect(container).toBeInTheDocument();
  });

  it('shows validating token message', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      isValidatingToken: true,
    });
    render(<AcceptInviteBox />);
    expect(screen.getByText(/Opening your invitation/)).toBeInTheDocument();
  });

  it('shows invalid token error', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      isTokenInvalid: true,
    });
    render(<AcceptInviteBox />);
    expect(screen.getByText(/This invitation link can’t be used/)).toBeInTheDocument();
    expect(screen.getByText(/Ask the person who invited you/)).toBeInTheDocument();
  });

  it('goes to sign in from the invalid link state', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      isTokenInvalid: true,
    });
    render(<AcceptInviteBox />);
    screen.getByRole('button', {name: 'Go to Sign In'}).click();
    expect(mockNavigate).toHaveBeenCalled();
  });

  it('shows loading spinner when loading and no components', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      isLoading: true,
      components: [],
    });
    render(<AcceptInviteBox />);
    expect(screen.getByTestId('thunderid-accept-invite')).toBeInTheDocument();
  });

  it('renders without error when sdk has not produced a branch yet', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      isLoading: false,
      components: [],
      error: null,
      isValidatingToken: false,
      isTokenInvalid: false,
    });
    render(<AcceptInviteBox />);
    expect(screen.getByTestId('thunderid-accept-invite')).toBeInTheDocument();
  });

  it('does not pass onComplete to BaseAcceptInvite', () => {
    render(<AcceptInviteBox />);

    expect(capturedOnComplete).toBeUndefined();
  });

  it('renders display components when isComplete', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      isComplete: true,
      components: [{id: 'heading', type: 'TEXT', label: 'Welcome Aboard!', variant: 'HEADING_1'}],
    });
    render(<AcceptInviteBox />);

    expect(screen.getByText('Welcome Aboard!')).toBeInTheDocument();
  });

  it('shows error alert when error is present', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      error: {message: 'Something went wrong'},
      components: [{id: 'block', type: 'BLOCK', components: []}],
    });
    render(<AcceptInviteBox />);
    expect(screen.getByText('Something went wrong')).toBeInTheDocument();
  });

  it('renders TEXT component as heading', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [
        {
          id: 'text-1',
          type: 'TEXT',
          label: 'Set Your Password',
          variant: 'H1',
        },
      ],
    });
    render(<AcceptInviteBox />);
    expect(screen.getByText('Set Your Password')).toBeInTheDocument();
  });

  it('renders TEXT_INPUT component', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [
        {
          id: 'block-1',
          type: 'BLOCK',
          components: [
            {
              id: 'name-input',
              type: 'TEXT_INPUT',
              ref: 'given_name',
              label: 'First Name',
              placeholder: 'Enter your first name',
              required: true,
            },
            {
              id: 'submit-btn',
              type: 'ACTION',
              eventType: 'SUBMIT',
              label: 'Continue',
              variant: 'PRIMARY',
            },
          ],
        },
      ],
    });
    render(<AcceptInviteBox />);
    expect(screen.getByLabelText(/First Name/)).toBeInTheDocument();
  });

  it('renders PASSWORD_INPUT component with toggle visibility', async () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [
        {
          id: 'block-1',
          type: 'BLOCK',
          components: [
            {
              id: 'password-input',
              type: 'PASSWORD_INPUT',
              ref: 'password',
              label: 'Password',
              placeholder: 'Enter your password',
              required: true,
            },
            {
              id: 'submit-btn',
              type: 'ACTION',
              eventType: 'SUBMIT',
              label: 'Set Password',
              variant: 'PRIMARY',
            },
          ],
        },
      ],
    });
    render(<AcceptInviteBox />);

    const passwordInput = screen.getByLabelText(/Password/);
    expect(passwordInput).toBeInTheDocument();
    expect(passwordInput).toHaveAttribute('type', 'password');

    // Toggle visibility
    const toggleButton = screen.getByLabelText('toggle password visibility');
    await userEvent.click(toggleButton);

    expect(passwordInput).toHaveAttribute('type', 'text');
  });

  it('renders EMAIL_INPUT component', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [
        {
          id: 'block-1',
          type: 'BLOCK',
          components: [
            {
              id: 'email-input',
              type: 'EMAIL_INPUT',
              ref: 'email',
              label: 'Email Address',
              placeholder: 'Enter email',
              required: true,
            },
            {
              id: 'submit-btn',
              type: 'ACTION',
              eventType: 'SUBMIT',
              label: 'Continue',
              variant: 'PRIMARY',
            },
          ],
        },
      ],
    });
    render(<AcceptInviteBox />);
    expect(screen.getByLabelText(/Email Address/)).toBeInTheDocument();
  });

  it('renders SELECT component', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [
        {
          id: 'block-1',
          type: 'BLOCK',
          components: [
            {
              id: 'role-select',
              type: 'SELECT',
              ref: 'role',
              label: 'Role',
              placeholder: 'Select your role',
              options: ['Developer', 'Manager', 'Admin'],
              hint: 'Select your primary role',
              required: true,
            },
            {
              id: 'submit-btn',
              type: 'ACTION',
              eventType: 'SUBMIT',
              label: 'Continue',
              variant: 'PRIMARY',
            },
          ],
        },
      ],
    });
    render(<AcceptInviteBox />);
    expect(screen.getByText('Role')).toBeInTheDocument();
    expect(screen.getByText('Select your primary role')).toBeInTheDocument();
    expect(screen.getByRole('combobox')).toBeInTheDocument();
  });

  it('renders SELECT component with object options', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [
        {
          id: 'block-1',
          type: 'BLOCK',
          components: [
            {
              id: 'role-select',
              type: 'SELECT',
              ref: 'role',
              label: 'Role',
              placeholder: 'Select your role',
              options: [
                {value: 'dev', label: 'Developer'},
                {value: 'mgr', label: 'Manager'},
              ],
              required: true,
            },
            {
              id: 'submit-btn',
              type: 'ACTION',
              eventType: 'SUBMIT',
              label: 'Continue',
              variant: 'PRIMARY',
            },
          ],
        },
      ],
    });
    render(<AcceptInviteBox />);
    expect(screen.getByText('Role')).toBeInTheDocument();
    expect(screen.getByRole('combobox')).toBeInTheDocument();
  });

  it('submits form when submit button is clicked', async () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [
        {
          id: 'block-1',
          type: 'BLOCK',
          components: [
            {
              id: 'password-input',
              type: 'PASSWORD_INPUT',
              ref: 'password',
              label: 'Password',
              required: true,
            },
            {
              id: 'submit-btn',
              type: 'ACTION',
              eventType: 'SUBMIT',
              label: 'Set Password',
              variant: 'PRIMARY',
            },
          ],
        },
      ],
    });
    render(<AcceptInviteBox />);

    const submitBtn = screen.getByText('Set Password');
    fireEvent.click(submitBtn);

    await waitFor(() => {
      expect(mockHandleSubmit).toHaveBeenCalled();
    });
  });

  it('shows validation errors for fields', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      touched: {password: true},
      fieldErrors: {password: 'Password is required'},
      components: [
        {
          id: 'block-1',
          type: 'BLOCK',
          components: [
            {
              id: 'password-input',
              type: 'PASSWORD_INPUT',
              ref: 'password',
              label: 'Password',
              required: true,
            },
            {
              id: 'submit-btn',
              type: 'ACTION',
              eventType: 'SUBMIT',
              label: 'Set Password',
              variant: 'PRIMARY',
            },
          ],
        },
      ],
    });
    render(<AcceptInviteBox />);
    expect(screen.getByText('Password is required')).toBeInTheDocument();
  });

  it('renders correctly when design is enabled', () => {
    mockUseDesign.mockReturnValue({
      isDesignEnabled: true,
    });
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [{id: 'block', type: 'BLOCK', components: []}],
    });
    render(<AcceptInviteBox />);
    expect(screen.getByTestId('thunderid-accept-invite')).toBeInTheDocument();
  });

  it('shows validation error for SELECT component', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      touched: {role: true},
      fieldErrors: {role: 'Role is required'},
      components: [
        {
          id: 'block-1',
          type: 'BLOCK',
          components: [
            {
              id: 'role-select',
              type: 'SELECT',
              ref: 'role',
              label: 'Role',
              placeholder: 'Select your role',
              options: ['Developer', 'Manager'],
              required: true,
            },
            {
              id: 'submit-btn',
              type: 'ACTION',
              eventType: 'SUBMIT',
              label: 'Continue',
              variant: 'PRIMARY',
            },
          ],
        },
      ],
    });
    render(<AcceptInviteBox />);
    expect(screen.getByText('Role is required')).toBeInTheDocument();
  });

  it('does not render block without submit action', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [
        {
          id: 'block-1',
          type: 'BLOCK',
          components: [
            {
              id: 'password-input',
              type: 'PASSWORD_INPUT',
              ref: 'password',
              label: 'Password',
              required: true,
            },
            // No submit action
          ],
        },
      ],
    });
    render(<AcceptInviteBox />);
    // Block should not render without submit action
    expect(screen.queryByLabelText(/Password/)).not.toBeInTheDocument();
  });

  it('handles input change', async () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [
        {
          id: 'block-1',
          type: 'BLOCK',
          components: [
            {
              id: 'name-input',
              type: 'TEXT_INPUT',
              ref: 'given_name',
              label: 'First Name',
              required: true,
            },
            {
              id: 'submit-btn',
              type: 'ACTION',
              eventType: 'SUBMIT',
              label: 'Continue',
              variant: 'PRIMARY',
            },
          ],
        },
      ],
    });
    render(<AcceptInviteBox />);

    const nameInput = screen.getByLabelText(/First Name/);
    await userEvent.type(nameInput, 'John');

    expect(mockHandleInputChange).toHaveBeenCalled();
  });

  it('passes onGoToSignIn to BaseAcceptInvite', () => {
    render(<AcceptInviteBox />);

    expect(capturedOnGoToSignIn).toBeDefined();
    capturedOnGoToSignIn?.();

    expect(mockNavigate).toHaveBeenCalledWith(expect.stringContaining('/signin'));
  });

  it('renders SELECT component with string options', async () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [
        {
          id: 'block-1',
          type: 'BLOCK',
          components: [
            {
              id: 'role-select',
              type: 'SELECT',
              ref: 'role',
              label: 'Role',
              placeholder: 'Select your role',
              options: ['Developer', 'Manager', 'Admin'],
              required: true,
            },
            {
              id: 'submit-btn',
              type: 'ACTION',
              eventType: 'SUBMIT',
              label: 'Continue',
              variant: 'PRIMARY',
            },
          ],
        },
      ],
    });
    render(<AcceptInviteBox />);

    const selectInput = screen.getByRole('combobox');
    await userEvent.click(selectInput);

    // Check that options are rendered
    expect(await screen.findByText('Developer')).toBeInTheDocument();
    expect(await screen.findByText('Manager')).toBeInTheDocument();
  });

  it('renders SELECT component with object options that have string value/label', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [
        {
          id: 'block-1',
          type: 'BLOCK',
          components: [
            {
              id: 'role-select',
              type: 'SELECT',
              ref: 'role',
              label: 'Role',
              placeholder: 'Select your role',
              options: [
                {value: 'dev', label: 'Developer'},
                {value: 'mgr', label: 'Manager'},
              ],
              required: true,
            },
            {
              id: 'submit-btn',
              type: 'ACTION',
              eventType: 'SUBMIT',
              label: 'Continue',
              variant: 'PRIMARY',
            },
          ],
        },
      ],
    });
    render(<AcceptInviteBox />);

    expect(screen.getByRole('combobox')).toBeInTheDocument();
  });

  it('renders SELECT component with complex object value/label', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [
        {
          id: 'block-1',
          type: 'BLOCK',
          components: [
            {
              id: 'complex-select',
              type: 'SELECT',
              ref: 'complexField',
              label: 'Complex Field',
              placeholder: 'Select option',
              options: [
                {value: {nested: 'value1'}, label: {text: 'Option 1'}},
                {value: {nested: 'value2'}, label: {text: 'Option 2'}},
              ],
              required: true,
            },
            {
              id: 'submit-btn',
              type: 'ACTION',
              eventType: 'SUBMIT',
              label: 'Continue',
              variant: 'PRIMARY',
            },
          ],
        },
      ],
    });
    render(<AcceptInviteBox />);

    expect(screen.getByText('Complex Field')).toBeInTheDocument();
  });

  it('handles SELECT change event', async () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      values: {},
      components: [
        {
          id: 'block-1',
          type: 'BLOCK',
          components: [
            {
              id: 'role-select',
              type: 'SELECT',
              ref: 'role',
              label: 'Role',
              placeholder: 'Select your role',
              options: ['Developer', 'Manager'],
              required: true,
            },
            {
              id: 'submit-btn',
              type: 'ACTION',
              eventType: 'SUBMIT',
              label: 'Continue',
              variant: 'PRIMARY',
            },
          ],
        },
      ],
    });
    render(<AcceptInviteBox />);

    const selectInput = screen.getByRole('combobox');
    await userEvent.click(selectInput);

    const option = await screen.findByText('Developer');
    await userEvent.click(option);

    expect(mockHandleInputChange).toHaveBeenCalled();
  });

  it('renders SELECT component with hint text', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [
        {
          id: 'block-1',
          type: 'BLOCK',
          components: [
            {
              id: 'role-select',
              type: 'SELECT',
              ref: 'role',
              label: 'Role',
              placeholder: 'Select your role',
              options: ['Developer', 'Manager'],
              hint: 'Choose your primary role',
              required: true,
            },
            {
              id: 'submit-btn',
              type: 'ACTION',
              eventType: 'SUBMIT',
              label: 'Continue',
              variant: 'PRIMARY',
            },
          ],
        },
      ],
    });
    render(<AcceptInviteBox />);

    expect(screen.getByText('Choose your primary role')).toBeInTheDocument();
  });

  it('handles onError callback', () => {
    const consoleSpy = vi.spyOn(console, 'error').mockImplementation(() => null);
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      error: {message: 'Test error'},
      components: [{id: 'block', type: 'BLOCK', components: []}],
    });
    render(<AcceptInviteBox />);

    // Error message is displayed
    expect(screen.getByText('Test error')).toBeInTheDocument();
    consoleSpy.mockRestore();
  });

  it('renders component without ref (should not render)', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [
        {
          id: 'block-1',
          type: 'BLOCK',
          components: [
            {
              id: 'no-ref-input',
              type: 'TEXT_INPUT',
              // No ref property
              label: 'No Ref Field',
              required: true,
            },
            {
              id: 'submit-btn',
              type: 'ACTION',
              eventType: 'SUBMIT',
              label: 'Continue',
              variant: 'PRIMARY',
            },
          ],
        },
      ],
    });
    render(<AcceptInviteBox />);

    // The field should not be rendered since it has no ref
    expect(screen.queryByLabelText(/No Ref Field/)).not.toBeInTheDocument();
  });

  it('renders EMAIL_INPUT component with change handler', async () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [
        {
          id: 'block-1',
          type: 'BLOCK',
          components: [
            {
              id: 'email-input',
              type: 'EMAIL_INPUT',
              ref: 'email',
              label: 'Email Address',
              placeholder: 'Enter email',
              required: true,
            },
            {
              id: 'submit-btn',
              type: 'ACTION',
              eventType: 'SUBMIT',
              label: 'Continue',
              variant: 'PRIMARY',
            },
          ],
        },
      ],
    });
    render(<AcceptInviteBox />);

    const emailInput = screen.getByLabelText(/Email Address/);
    await userEvent.type(emailInput, 'test@example.com');

    expect(mockHandleInputChange).toHaveBeenCalled();
  });

  it('renders PASSWORD_INPUT component with change handler', async () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [
        {
          id: 'block-1',
          type: 'BLOCK',
          components: [
            {
              id: 'password-input',
              type: 'PASSWORD_INPUT',
              ref: 'password',
              label: 'Password',
              placeholder: 'Enter password',
              required: true,
            },
            {
              id: 'submit-btn',
              type: 'ACTION',
              eventType: 'SUBMIT',
              label: 'Set Password',
              variant: 'PRIMARY',
            },
          ],
        },
      ],
    });
    render(<AcceptInviteBox />);

    const passwordInput = screen.getByLabelText(/Password/);
    await userEvent.type(passwordInput, 'mypassword123');

    expect(mockHandleInputChange).toHaveBeenCalled();
  });

  it('shows validation error for EMAIL_INPUT', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      touched: {email: true},
      fieldErrors: {email: 'Email is required'},
      components: [
        {
          id: 'block-1',
          type: 'BLOCK',
          components: [
            {
              id: 'email-input',
              type: 'EMAIL_INPUT',
              ref: 'email',
              label: 'Email',
              required: true,
            },
            {
              id: 'submit-btn',
              type: 'ACTION',
              eventType: 'SUBMIT',
              label: 'Continue',
              variant: 'PRIMARY',
            },
          ],
        },
      ],
    });
    render(<AcceptInviteBox />);
    expect(screen.getByText('Email is required')).toBeInTheDocument();
  });

  it('shows validation error for TEXT_INPUT', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      touched: {given_name: true},
      fieldErrors: {given_name: 'First name is required'},
      components: [
        {
          id: 'block-1',
          type: 'BLOCK',
          components: [
            {
              id: 'name-input',
              type: 'TEXT_INPUT',
              ref: 'given_name',
              label: 'First Name',
              required: true,
            },
            {
              id: 'submit-btn',
              type: 'ACTION',
              eventType: 'SUBMIT',
              label: 'Continue',
              variant: 'PRIMARY',
            },
          ],
        },
      ],
    });
    render(<AcceptInviteBox />);
    expect(screen.getByText('First name is required')).toBeInTheDocument();
  });

  it('renders outlined button variant for non-PRIMARY action', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [
        {
          id: 'block-1',
          type: 'BLOCK',
          components: [
            {
              id: 'name-input',
              type: 'TEXT_INPUT',
              ref: 'given_name',
              label: 'First Name',
              required: false,
            },
            {
              id: 'submit-btn',
              type: 'ACTION',
              eventType: 'SUBMIT',
              label: 'Continue',
              variant: 'SECONDARY',
            },
          ],
        },
      ],
    });
    render(<AcceptInviteBox />);

    const submitBtn = screen.getByText('Continue');
    expect(submitBtn).toBeInTheDocument();
  });

  it('handles form submission', async () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [
        {
          id: 'block-1',
          type: 'BLOCK',
          components: [
            {
              id: 'name-input',
              type: 'TEXT_INPUT',
              ref: 'given_name',
              label: 'First Name',
              required: true,
            },
            {
              id: 'submit-btn',
              type: 'ACTION',
              eventType: 'SUBMIT',
              label: 'Continue',
              variant: 'PRIMARY',
            },
          ],
        },
      ],
    });
    render(<AcceptInviteBox />);

    const submitBtn = screen.getByText('Continue');
    fireEvent.click(submitBtn);

    await waitFor(() => {
      expect(mockHandleSubmit).toHaveBeenCalled();
    });
  });

  it('renders component with values pre-filled', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      values: {given_name: 'John'},
      components: [
        {
          id: 'block-1',
          type: 'BLOCK',
          components: [
            {
              id: 'name-input',
              type: 'TEXT_INPUT',
              ref: 'given_name',
              label: 'First Name',
              required: true,
            },
            {
              id: 'submit-btn',
              type: 'ACTION',
              eventType: 'SUBMIT',
              label: 'Continue',
              variant: 'PRIMARY',
            },
          ],
        },
      ],
    });
    render(<AcceptInviteBox />);

    const nameInput = screen.getByLabelText(/First Name/);
    expect(nameInput).toHaveValue('John');
  });

  it('renders multiple TEXT components', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [
        {
          id: 'text-1',
          type: 'TEXT',
          label: 'Welcome',
          variant: 'H1',
        },
        {
          id: 'text-2',
          type: 'TEXT',
          label: 'Set up your account',
          variant: 'H2',
        },
      ],
    });
    render(<AcceptInviteBox />);

    expect(screen.getByText('Welcome')).toBeInTheDocument();
    expect(screen.getByText('Set up your account')).toBeInTheDocument();
  });

  it('renders TEXT component without variant', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [
        {
          id: 'text-1',
          type: 'TEXT',
          label: 'Some text without variant',
        },
      ],
    });
    render(<AcceptInviteBox />);

    expect(screen.getByText('Some text without variant')).toBeInTheDocument();
  });

  it('returns null for unknown component type in block', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [
        {
          id: 'block-1',
          type: 'BLOCK',
          components: [
            {
              id: 'unknown-input',
              type: 'UNKNOWN_TYPE',
              ref: 'unknown',
              label: 'Unknown Field',
            },
            {
              id: 'submit-btn',
              type: 'ACTION',
              eventType: 'SUBMIT',
              label: 'Continue',
              variant: 'PRIMARY',
            },
          ],
        },
      ],
    });
    render(<AcceptInviteBox />);

    // Unknown type should not render
    expect(screen.queryByLabelText(/Unknown Field/)).not.toBeInTheDocument();
    // But submit button should render
    expect(screen.getByText('Continue')).toBeInTheDocument();
  });

  it('returns null for unknown top-level component type', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [
        {
          id: 'unknown-1',
          type: 'UNKNOWN_TOP_LEVEL',
          label: 'Unknown',
        },
      ],
    });
    render(<AcceptInviteBox />);

    expect(screen.queryByText('Unknown')).not.toBeInTheDocument();
  });

  it('handles SELECT option with null value in object', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [
        {
          id: 'block-1',
          type: 'BLOCK',
          components: [
            {
              id: 'null-select',
              type: 'SELECT',
              ref: 'nullField',
              label: 'Null Value Field',
              placeholder: 'Select option',
              options: [{value: null, label: null}],
              required: true,
            },
            {
              id: 'submit-btn',
              type: 'ACTION',
              eventType: 'SUBMIT',
              label: 'Continue',
              variant: 'PRIMARY',
            },
          ],
        },
      ],
    });
    render(<AcceptInviteBox />);

    expect(screen.getByText('Null Value Field')).toBeInTheDocument();
  });

  it('handles non-string and non-object options', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [
        {
          id: 'block-1',
          type: 'BLOCK',
          components: [
            {
              id: 'number-select',
              type: 'SELECT',
              ref: 'numberField',
              label: 'Number Options',
              placeholder: 'Select option',
              options: [1, 2, 3],
              required: true,
            },
            {
              id: 'submit-btn',
              type: 'ACTION',
              eventType: 'SUBMIT',
              label: 'Continue',
              variant: 'PRIMARY',
            },
          ],
        },
      ],
    });
    render(<AcceptInviteBox />);

    expect(screen.getByText('Number Options')).toBeInTheDocument();
  });

  it('triggers onError callback when component has error', () => {
    const consoleSpy = vi.spyOn(console, 'error').mockImplementation(() => null);

    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      error: {message: 'Invite acceptance failed'},
      components: [{id: 'block', type: 'BLOCK', components: []}],
    });
    render(<AcceptInviteBox />);

    // The error message should be displayed
    expect(screen.getByText('Invite acceptance failed')).toBeInTheDocument();

    consoleSpy.mockRestore();
  });

  it('calls onGoToSignIn callback and navigates to sign in page', () => {
    render(<AcceptInviteBox />);

    // Verify the callback was captured
    expect(capturedOnGoToSignIn).toBeDefined();

    // Call the captured callback
    capturedOnGoToSignIn?.();

    // Verify navigate was called with sign in route
    expect(mockNavigate).toHaveBeenCalledWith('/signin');
  });

  it('handles onGoToSignIn when navigate returns a Promise', () => {
    // Mock navigate to return a Promise
    mockNavigate.mockReturnValue(Promise.resolve());

    render(<AcceptInviteBox />);

    expect(capturedOnGoToSignIn).toBeDefined();
    capturedOnGoToSignIn?.();

    expect(mockNavigate).toHaveBeenCalledWith('/signin');
  });

  it('handles onGoToSignIn when navigate returns a rejected Promise', () => {
    // Mock navigate to return a rejected Promise
    mockNavigate.mockReturnValue(Promise.reject(new Error('Navigation failed')));

    render(<AcceptInviteBox />);

    expect(capturedOnGoToSignIn).toBeDefined();

    // Call onGoToSignIn - should not throw even when navigate rejects
    // The implementation uses .catch(() => {}) to silently handle navigation failures,
    // as there's no meaningful recovery action for a failed client-side navigation
    expect(() => capturedOnGoToSignIn?.()).not.toThrow();

    expect(mockNavigate).toHaveBeenCalledWith('/signin');
  });

  it('calls onError callback with error object', () => {
    render(<AcceptInviteBox />);

    // Verify the callback was captured
    expect(capturedOnError).toBeDefined();

    // Call the captured callback with an error
    const testError = new Error('Test error message');
    capturedOnError?.(testError);

    // Verify logger.error was called with the error
    expect(mockLogger.error).toHaveBeenCalledWith('Invite acceptance error:', testError);
  });

  it('uses fallback index keys when components have undefined id', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [
        {
          type: 'TEXT',
          label: 'Accept Invite',
          variant: 'H1',
        },
        {
          type: 'BLOCK',
          components: [
            {
              type: 'TEXT_INPUT',
              ref: 'fullname',
              label: 'Full Name',
              placeholder: 'Enter name',
              required: false,
            },
            {
              type: 'PASSWORD_INPUT',
              ref: 'password',
              label: 'Password',
              placeholder: 'Enter password',
              required: false,
            },
            {
              type: 'ACTION',
              eventType: 'SUBMIT',
              label: 'Accept',
              variant: 'SECONDARY',
            },
          ],
        },
      ],
    });
    render(<AcceptInviteBox />);
    expect(screen.getByText('Accept Invite')).toBeInTheDocument();
    expect(screen.getByLabelText(/Full Name/)).toBeInTheDocument();
  });

  it('uses fallback keys for EMAIL_INPUT with undefined id in form block', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [
        {
          type: 'BLOCK',
          components: [
            {
              type: 'EMAIL_INPUT',
              ref: 'email',
              label: 'Email Address',
              placeholder: 'Enter email',
              required: false,
            },
            {
              type: 'ACTION',
              eventType: 'SUBMIT',
              label: 'Submit',
              variant: 'PRIMARY',
            },
          ],
        },
      ],
    });
    render(<AcceptInviteBox />);
    expect(screen.getByLabelText(/Email Address/)).toBeInTheDocument();
  });

  it('uses fallback keys for SELECT with undefined id in form block', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [
        {
          type: 'BLOCK',
          components: [
            {
              type: 'SELECT',
              ref: 'country',
              label: 'Country',
              placeholder: 'Select',
              options: ['US', 'UK'],
              required: false,
            },
            {
              type: 'ACTION',
              eventType: 'SUBMIT',
              label: 'Go',
              variant: 'SECONDARY',
            },
          ],
        },
      ],
    });
    render(<AcceptInviteBox />);
    // SELECT renders as MUI Select - verify the form block renders
    expect(screen.getByText('Go')).toBeInTheDocument();
  });

  it('renders with branding enabled and centered text alignment', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [
        {
          id: 'text-1',
          type: 'TEXT',
          label: 'Accept Invitation',
          variant: 'H2',
        },
      ],
    });
    render(<AcceptInviteBox />);
    expect(screen.getByText('Accept Invitation')).toBeInTheDocument();
  });

  it('renders branded logo with alt fallback', () => {
    render(<AcceptInviteBox />);
    expect(screen.getByTestId('thunderid-accept-invite')).toBeInTheDocument();
  });

  it('renders branded logo with custom alt, height, and width', () => {
    render(<AcceptInviteBox />);
    expect(screen.getByTestId('thunderid-accept-invite')).toBeInTheDocument();
  });

  it('renders block without components property', () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [
        {
          id: 'block-1',
          type: 'BLOCK',
        },
      ],
    });
    render(<AcceptInviteBox />);
    expect(screen.getByTestId('thunderid-accept-invite')).toBeInTheDocument();
  });

  describe('flow steps', () => {
    let fetchSpy: MockInstance<typeof fetch>;

    beforeEach(() => {
      fetchSpy = vi
        .spyOn(globalThis, 'fetch')
        .mockImplementation(() =>
          Promise.resolve(
            new Response(JSON.stringify({executionId: 'exec-1', flowStatus: 'INCOMPLETE'}), {status: 200}),
          ),
        );
    });

    afterEach(() => {
      fetchSpy.mockRestore();
    });

    it('sends steps to the getServerUrl result when non-null', async () => {
      render(<AcceptInviteBox />);
      await capturedOnSubmit?.({executionId: 'exec-1', inputs: {}});

      const [url, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
      expect(url).toBe('https://api.example.com/flow/execute');
      expect(JSON.parse(init.body as string)).toEqual({executionId: 'exec-1', inputs: {}, verbose: true});
    });

    it('falls back to VITE_THUNDER_BASE_URL when getServerUrl returns null', async () => {
      mockGetServerUrl.mockReturnValue(null);
      render(<AcceptInviteBox />);
      await capturedOnSubmit?.({executionId: 'exec-1', inputs: {}});

      const [url] = fetchSpy.mock.calls[0] as [string, RequestInit];
      expect(url).toBe(`${import.meta.env.VITE_THUNDER_BASE_URL as string}/flow/execute`);
    });

    it('reports a refused step with its status', async () => {
      fetchSpy.mockResolvedValue(new Response('{"code":"FES-1001"}', {status: 400}));
      render(<AcceptInviteBox />);

      await expect(capturedOnSubmit?.({executionId: 'exec-1', inputs: {}})).rejects.toMatchObject({statusCode: 400});
    });
  });

  describe('invitation links', () => {
    let fetchSpy: MockInstance<typeof fetch>;

    beforeEach(() => {
      capturedExecutionId = undefined;
      fetchSpy = vi
        .spyOn(globalThis, 'fetch')
        .mockImplementation(() =>
          Promise.resolve(new Response(JSON.stringify({executionId: 'exec-2', challengeToken: 'ct-1'}), {status: 200})),
        );
    });

    afterEach(() => {
      fetchSpy.mockRestore();
      mockSearchParams.delete('invitationId');
      mockSearchParams.delete('executionId');
      mockSearchParams.delete('inviteToken');
      mockSearchParams.delete('code');
    });

    it('opens the invitation, then hands the returned execution to the SDK', async () => {
      mockSearchParams.set('invitationId', 'inv-1');
      mockSearchParams.set('inviteToken', 'tok');
      render(<AcceptInviteBox />);

      expect(screen.getByText(/Opening your invitation/)).toBeInTheDocument();
      await waitFor(() => expect(capturedExecutionId).toBe('exec-2'));
      expect(capturedInviteToken).toBe('tok');
      expect(fetchSpy).toHaveBeenCalledTimes(1);
      const [url, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
      expect(url).toBe('https://api.example.com/flow/handoffs/inv-1/resume');
      expect(init.method).toBe('POST');
      expect(JSON.parse(init.body as string)).toEqual({token: 'tok'});
    });

    it('sends the challenge token of the resume with the first step only', async () => {
      mockSearchParams.set('invitationId', 'inv-1');
      mockSearchParams.set('inviteToken', 'tok');
      render(<AcceptInviteBox />);
      await waitFor(() => expect(capturedExecutionId).toBe('exec-2'));

      await capturedOnSubmit?.({executionId: 'exec-2', inputs: {inviteToken: 'tok'}});
      await capturedOnSubmit?.({executionId: 'exec-2', inputs: {}, challengeToken: 'ct-2'});

      const first = JSON.parse((fetchSpy.mock.calls[1] as [string, RequestInit])[1].body as string) as {
        challengeToken?: string;
      };
      const second = JSON.parse((fetchSpy.mock.calls[2] as [string, RequestInit])[1].body as string) as {
        challengeToken?: string;
      };
      expect(first.challengeToken).toBe('ct-1');
      expect(second.challengeToken).toBe('ct-2');
    });

    it('leaves an execution link to the SDK', () => {
      mockSearchParams.set('executionId', 'exec-1');
      mockSearchParams.set('inviteToken', 'tok');
      render(<AcceptInviteBox />);

      expect(fetchSpy).not.toHaveBeenCalled();
      expect(screen.getByTestId('thunderid-accept-invite')).toBeInTheDocument();
      expect(capturedExecutionId).toBe('exec-1');
    });

    it('does not open the invitation again when back from a sign-in provider', () => {
      mockSearchParams.set('invitationId', 'inv-1');
      mockSearchParams.set('inviteToken', 'tok');
      mockSearchParams.set('code', 'provider-code');
      render(<AcceptInviteBox />);

      expect(fetchSpy).not.toHaveBeenCalled();
      expect(screen.getByTestId('thunderid-accept-invite')).toBeInTheDocument();
      expect(capturedExecutionId).toBeUndefined();
    });

    it('shows the invalid link screen when the invitation is refused', async () => {
      fetchSpy.mockResolvedValue(new Response('{"code":"INV-1007"}', {status: 400}));
      mockSearchParams.set('invitationId', 'inv-1');
      mockSearchParams.set('inviteToken', 'tok');
      render(<AcceptInviteBox />);

      expect(await screen.findByText(/This invitation link can’t be used/)).toBeInTheDocument();
      expect(screen.queryByTestId('thunderid-accept-invite')).not.toBeInTheDocument();
    });

    it('shows an error, not the invalid link screen, when the server fails', async () => {
      fetchSpy.mockResolvedValue(new Response('not json', {status: 500}));
      mockSearchParams.set('invitationId', 'inv-1');
      mockSearchParams.set('inviteToken', 'tok');
      render(<AcceptInviteBox />);

      expect(await screen.findByText(/An error occurred/)).toBeInTheDocument();
      expect(screen.queryByText(/This invitation link can’t be used/)).not.toBeInTheDocument();
    });

    it('shows an error when the server cannot be reached', async () => {
      fetchSpy.mockRejectedValue(new TypeError('Failed to fetch'));
      mockSearchParams.set('invitationId', 'inv-1');
      mockSearchParams.set('inviteToken', 'tok');
      render(<AcceptInviteBox />);

      expect(await screen.findByText(/An error occurred/)).toBeInTheDocument();
    });

    it('tells the invitee when a later step is refused because the run ended', async () => {
      mockSearchParams.set('invitationId', 'inv-1');
      mockSearchParams.set('inviteToken', 'tok');
      render(<AcceptInviteBox />);
      await waitFor(() => expect(capturedExecutionId).toBe('exec-2'));

      act(() => capturedOnError?.(Object.assign(new Error('{"code":"FES-1004"}'), {statusCode: 400})));

      expect(await screen.findByText(/This invitation can no longer be used/)).toBeInTheDocument();
    });

    it('keeps the SDK message when a step of an execution link is refused', () => {
      mockSearchParams.set('executionId', 'exec-1');
      render(<AcceptInviteBox />);

      act(() => capturedOnError?.(Object.assign(new Error('{"code":"FES-1004"}'), {statusCode: 400})));

      expect(screen.queryByText(/This invitation can no longer be used/)).not.toBeInTheDocument();
    });
  });

  it('shows flowError when onFlowChange is called with an error', async () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [{id: 'block', type: 'BLOCK', components: []}],
    });
    render(<AcceptInviteBox />);

    expect(capturedOnFlowChange).toBeDefined();
    capturedOnFlowChange?.({
      error: {
        code: 'FEE-60001',
        message: {key: 'flows.errors.policy', defaultValue: 'Flow failed due to policy'},
        description: {key: 'flows.errors.policy.desc', defaultValue: 'Flow failed due to policy'},
      },
    });

    expect(await screen.findByText('Flow failed due to policy')).toBeInTheDocument();
  });

  it('clears flowError when onFlowChange is called without error', async () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      components: [{id: 'block', type: 'BLOCK', components: []}],
    });
    render(<AcceptInviteBox />);

    capturedOnFlowChange?.({
      error: {
        code: 'FEE-60001',
        message: {key: 'flows.errors.initial', defaultValue: 'Initial error'},
        description: {key: 'flows.errors.initial.desc', defaultValue: 'Initial error'},
      },
    });
    expect(await screen.findByText('Initial error')).toBeInTheDocument();

    capturedOnFlowChange?.({});
    await waitFor(() => {
      expect(screen.queryByText('Initial error')).not.toBeInTheDocument();
    });
  });

  it('prefers flowError over error.message in the alert', async () => {
    mockAcceptInviteRenderProps = createMockAcceptInviteRenderProps({
      error: {message: 'SDK error'},
      components: [{id: 'block', type: 'BLOCK', components: []}],
    });
    render(<AcceptInviteBox />);

    capturedOnFlowChange?.({
      error: {
        code: 'FEE-60001',
        message: {key: 'flows.errors.flow', defaultValue: 'Flow error'},
        description: {key: 'flows.errors.flow.desc', defaultValue: 'Flow error'},
      },
    });

    expect(await screen.findByText('Flow error')).toBeInTheDocument();
    expect(screen.queryByText('SDK error')).not.toBeInTheDocument();
  });

  describe('flow callback on completion', () => {
    beforeEach(() => {
      // Reset from any previous test and set CIBA params
      mockSearchParams.delete('auth_req_id');
      vi.unstubAllGlobals();
      mockSearchParams.set('auth_req_id', 'ciba-req-123');
      vi.stubGlobal('fetch', vi.fn());
    });

    it('calls callback with authId and assertion when flow completes', async () => {
      const mockFetch = vi.fn().mockResolvedValue({
        ok: true,
        json: () => Promise.resolve({}),
      });
      vi.stubGlobal('fetch', mockFetch);

      render(<AcceptInviteBox />);

      capturedOnFlowChange?.({
        flowStatus: 'COMPLETE',
        assertion: 'test-assertion',
      });

      await waitFor(() => {
        expect(mockFetch).toHaveBeenCalledWith(
          expect.stringContaining('/oauth2/auth/callback') as string,
          expect.objectContaining({
            method: 'POST',
            body: expect.stringContaining('"authId":"ciba-req-123"') as string,
          }) as RequestInit,
        );
      });

      const callBody = JSON.parse((mockFetch.mock.calls[0][1] as {body: string}).body) as {
        authId?: string;
        assertion?: string;
        type?: string;
      };
      expect(callBody.authId).toBe('ciba-req-123');
      expect(callBody.assertion).toBe('test-assertion');
      expect(callBody.type).toBeUndefined();
    });

    it('includes callbackType in body when present in additionalData', async () => {
      const mockFetch = vi.fn().mockResolvedValue({
        ok: true,
        json: () => Promise.resolve({}),
      });
      vi.stubGlobal('fetch', mockFetch);

      render(<AcceptInviteBox />);

      capturedOnFlowChange?.({
        flowStatus: 'COMPLETE',
        assertion: 'test-assertion',
        data: {additionalData: {callbackType: 'urn:openid:params:grant-type:ciba'}},
      });

      await waitFor(() => {
        expect(mockFetch).toHaveBeenCalled();
      });

      const callBody = JSON.parse((mockFetch.mock.calls[0][1] as {body: string}).body) as {
        type?: string;
      };
      expect(callBody.type).toBe('urn:openid:params:grant-type:ciba');
    });

    it('redirects when callback response contains redirect_uri', async () => {
      const mockFetch = vi.fn().mockResolvedValue({
        ok: true,
        json: () => Promise.resolve({redirect_uri: 'https://client.example.com/callback?code=abc'}),
      });
      vi.stubGlobal('fetch', mockFetch);
      const assignSpy = vi.fn();
      Object.defineProperty(window, 'location', {value: {href: ''}, writable: true});
      Object.defineProperty(window.location, 'href', {set: assignSpy, configurable: true});

      render(<AcceptInviteBox />);

      capturedOnFlowChange?.({flowStatus: 'COMPLETE', assertion: 'test-assertion'});

      await waitFor(() => {
        expect(assignSpy).toHaveBeenCalledWith('https://client.example.com/callback?code=abc');
      });
    });

    it('does not redirect when callback response has no redirect_uri', async () => {
      const mockFetch = vi.fn().mockResolvedValue({
        ok: true,
        json: () => Promise.resolve({}),
      });
      vi.stubGlobal('fetch', mockFetch);
      const assignSpy = vi.fn();
      Object.defineProperty(window.location, 'href', {set: assignSpy, configurable: true});

      render(<AcceptInviteBox />);

      capturedOnFlowChange?.({flowStatus: 'COMPLETE', assertion: 'test-assertion'});

      await waitFor(() => {
        expect(mockFetch).toHaveBeenCalled();
      });
      expect(assignSpy).not.toHaveBeenCalled();
    });

    it('does not call callback when authId is missing', async () => {
      mockSearchParams.delete('auth_req_id');
      const mockFetch = vi.fn();
      vi.stubGlobal('fetch', mockFetch);

      render(<AcceptInviteBox />);

      capturedOnFlowChange?.({flowStatus: 'COMPLETE', assertion: 'test-assertion'});

      await new Promise((r) => setTimeout(r, 50));
      expect(mockFetch).not.toHaveBeenCalled();
    });

    it('does not call callback when assertion is missing', async () => {
      const mockFetch = vi.fn();
      vi.stubGlobal('fetch', mockFetch);

      render(<AcceptInviteBox />);

      capturedOnFlowChange?.({flowStatus: 'COMPLETE'});

      await new Promise((r) => setTimeout(r, 50));
      expect(mockFetch).not.toHaveBeenCalled();
    });

    it('does not call callback when flow is not complete', async () => {
      const mockFetch = vi.fn();
      vi.stubGlobal('fetch', mockFetch);

      render(<AcceptInviteBox />);

      capturedOnFlowChange?.({flowStatus: 'INCOMPLETE', assertion: 'test-assertion'});

      await new Promise((r) => setTimeout(r, 50));
      expect(mockFetch).not.toHaveBeenCalled();
    });

    it('relays the errorAssertion in the shared assertion field when the flow fails', async () => {
      const mockFetch = vi.fn().mockResolvedValue({
        ok: true,
        json: () => Promise.resolve({}),
      });
      vi.stubGlobal('fetch', mockFetch);

      render(<AcceptInviteBox />);

      capturedOnFlowChange?.({
        flowStatus: 'ERROR',
        errorAssertion: 'test-error-assertion',
        data: {additionalData: {callbackType: 'urn:openid:params:grant-type:ciba'}},
      });

      await waitFor(() => {
        expect(mockFetch).toHaveBeenCalled();
      });

      const callBody = JSON.parse((mockFetch.mock.calls[0][1] as {body: string}).body) as {
        authId?: string;
        assertion?: string;
        errorAssertion?: string;
        type?: string;
      };
      expect(callBody.authId).toBe('ciba-req-123');
      // Success and failure assertions share one field; the backend tells them apart by their claims.
      expect(callBody.assertion).toBe('test-error-assertion');
      expect(callBody.errorAssertion).toBeUndefined();
      expect(callBody.type).toBe('urn:openid:params:grant-type:ciba');
    });

    it('relays the errorAssertion when the failure carries a translatable message key', async () => {
      mockTranslations['error.flowexecservice.flow_failed'] = 'Localized flow error';
      const mockFetch = vi.fn().mockResolvedValue({
        ok: true,
        json: () => Promise.resolve({}),
      });
      vi.stubGlobal('fetch', mockFetch);

      render(<AcceptInviteBox />);

      capturedOnFlowChange?.({
        flowStatus: 'ERROR',
        errorAssertion: 'test-error-assertion',
        error: {
          code: 'FEE-60001',
          message: {key: 'error.flowexecservice.flow_failed', defaultValue: 'Flow error'},
        },
      });

      // The localized message is displayed, and the failure still reaches the waiting OAuth request.
      expect(await screen.findByText('Localized flow error')).toBeInTheDocument();
      await waitFor(() => {
        expect(mockFetch).toHaveBeenCalled();
      });

      const callBody = JSON.parse((mockFetch.mock.calls[0][1] as {body: string}).body) as {
        assertion?: string;
        authId?: string;
      };
      expect(callBody.authId).toBe('ciba-req-123');
      expect(callBody.assertion).toBe('test-error-assertion');

      delete mockTranslations['error.flowexecservice.flow_failed'];
    });

    it('redirects when the failure callback returns a redirect_uri', async () => {
      const mockFetch = vi.fn().mockResolvedValue({
        ok: true,
        json: () =>
          Promise.resolve({
            redirect_uri: 'https://client.example.com/callback?error=access_denied&state=xyz',
          }),
      });
      vi.stubGlobal('fetch', mockFetch);
      const assignSpy = vi.fn();
      Object.defineProperty(window, 'location', {value: {href: ''}, writable: true});
      Object.defineProperty(window.location, 'href', {set: assignSpy, configurable: true});

      render(<AcceptInviteBox />);

      capturedOnFlowChange?.({flowStatus: 'ERROR', errorAssertion: 'test-error-assertion'});

      await waitFor(() => {
        expect(assignSpy).toHaveBeenCalledWith('https://client.example.com/callback?error=access_denied&state=xyz');
      });
    });

    it('does not call callback when the failed flow carries no errorAssertion', async () => {
      const mockFetch = vi.fn();
      vi.stubGlobal('fetch', mockFetch);

      render(<AcceptInviteBox />);

      capturedOnFlowChange?.({flowStatus: 'ERROR'});

      await new Promise((r) => setTimeout(r, 50));
      expect(mockFetch).not.toHaveBeenCalled();
    });
  });
});
