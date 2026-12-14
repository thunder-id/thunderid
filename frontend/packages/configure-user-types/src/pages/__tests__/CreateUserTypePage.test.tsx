// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {fireEvent, render, screen, waitFor, userEvent, within} from '@thunderid/test-utils';
import type {ReactNode} from 'react';
import {describe, it, expect, vi, beforeEach} from 'vitest';
import type useCreateUserTypeHook from '../../api/useCreateUserType';
import UserTypeConstraints from '../../constants/user-type-constraints';
import UserTypeCreateProvider from '../../contexts/UserTypeCreate/UserTypeCreateProvider';
import type {LibraryAttribute} from '../../types/user-types';
import CreateUserTypePage from '../CreateUserTypePage';

const mockNavigate = vi.fn();
const mockMutateAsync = vi.fn();

const {ouState} = vi.hoisted(() => ({
  ouState: {error: null as Error | null, refetch: vi.fn()},
}));

// Mock react-router
vi.mock('react-router', async () => {
  const actual = await vi.importActual<typeof import('react-router')>('react-router');
  return {
    ...actual,
    useNavigate: () => mockNavigate,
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

// Mock useCreateUserType hook
const mockUseCreateUserType = vi.fn<() => ReturnType<typeof useCreateUserTypeHook>>();

vi.mock('../../api/useCreateUserType', () => ({
  default: () => mockUseCreateUserType(),
}));

// Mock the static attribute library (powers the attribute library panel).
// The library attributes have no displayName, so the left-panel button label and
// the property row header both show the attribute name, and the serialized schema
// omits displayName. Names are chosen so none is a substring of another.
const {mockAttributes} = vi.hoisted(() => ({
  mockAttributes: [
    {
      name: 'email',
      displayName: '',
      type: 'string',
      required: false,
      unique: false,
      credential: false,
      enum: [],
      regex: '',
    },
    {
      name: 'username',
      displayName: '',
      type: 'string',
      required: true,
      unique: true,
      credential: false,
      enum: [],
      regex: '',
    },
    {
      name: 'age',
      displayName: '',
      type: 'number',
      required: false,
      unique: false,
      credential: false,
      enum: [],
      regex: '',
    },
    {
      name: 'code',
      displayName: '',
      type: 'string',
      required: false,
      unique: false,
      credential: false,
      enum: [],
      regex: '',
    },
    {
      name: 'password',
      displayName: '',
      type: 'string',
      required: false,
      unique: false,
      credential: true,
      enum: [],
      regex: '',
    },
    {
      name: 'employeeId',
      displayName: '',
      type: 'number',
      required: false,
      unique: false,
      credential: false,
      enum: [],
      regex: '',
    },
    {
      name: 'workMail',
      displayName: '',
      type: 'email',
      required: false,
      unique: false,
      credential: false,
      enum: [],
      regex: '^[^\\s@]+@[^\\s@]+$',
    },
    {
      name: 'altMail',
      displayName: '',
      type: 'email',
      required: false,
      unique: false,
      credential: false,
      enum: [],
      regex: '^[^\\s@]+@[^\\s@]+$',
    },
    {
      name: 'phone',
      displayName: '',
      type: 'mobile',
      required: false,
      unique: false,
      credential: false,
      enum: [],
      regex: '^\\+[1-9]\\d{1,14}$',
    },
  ] as LibraryAttribute[],
}));

vi.mock('../../constants/attributes', () => ({default: mockAttributes}));

// Mock useHasMultipleOUs and the full-screen OU picker (rendered as the wizard's first step)
vi.mock('@thunderid/configure-organization-units', () => ({
  useHasMultipleOUs: () => ({
    hasMultipleOUs: ouState.error === null,
    isLoading: false,
    isError: ouState.error !== null,
    error: ouState.error,
    refetch: ouState.refetch,
    ouList: [
      {id: 'root-ou', name: 'Root Organization', handle: 'root', description: null, parent: null},
      {id: 'child-ou', name: 'Child Organization', handle: 'child', description: null, parent: 'root-ou'},
    ],
  }),
  useGetOrganizationUnit: (id?: string) => ({
    data: id ? {id, name: id === 'root-ou' ? 'Root Organization' : id} : undefined,
    isLoading: false,
  }),
  OrganizationUnitTreeConstants: {
    DEFAULT_AVATAR: 'avatar:shape=rounded,variant=anonymous_entity,content=pavilion,colors=0',
  },
  OrganizationUnitPickerScreen: ({
    value,
    onChange,
    onBack,
    onContinue,
    backLabel,
    continueLabel,
  }: {
    value: string;
    onChange: (id: string) => void;
    onBack: () => void;
    onContinue: () => void;
    backLabel: string;
    continueLabel: string;
  }) => (
    <div data-testid="organization-unit-picker-screen">
      <span data-testid="ou-value">{value}</span>
      <button type="button" data-testid="select-ou" onClick={() => onChange('root-ou')}>
        Select OU
      </button>
      <button type="button" data-testid="select-other-ou" onClick={() => onChange('ou-123')}>
        Select Other OU
      </button>
      <button type="button" onClick={onBack}>
        {backLabel}
      </button>
      <button type="button" onClick={onContinue}>
        {continueLabel}
      </button>
    </div>
  ),
}));

vi.mock('@thunderid/utils', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@thunderid/utils')>();
  return {
    ...actual,
    generateRandomHumanReadableIdentifiers: () => ['Alpha Users', 'Beta Users', 'Gamma Users'],
  };
});

/**
 * Helper to render the wizard page wrapped in provider.
 */
function renderPage() {
  return render(
    <UserTypeCreateProvider>
      <CreateUserTypePage />
    </UserTypeCreateProvider>,
  );
}

/**
 * Helper to pick the organization unit on the wizard's first step (using the default "root-ou"
 * choice unless a different testid is given) and continue to the Name step.
 */
async function pickOrganizationUnit(user: ReturnType<typeof userEvent.setup>, ouTestId = 'select-ou') {
  await waitFor(() => {
    expect(screen.getByTestId('organization-unit-picker-screen')).toBeInTheDocument();
  });
  await user.click(screen.getByTestId(ouTestId));
  await user.click(screen.getByRole('button', {name: /Continue/i}));
  await waitFor(() => {
    expect(screen.getByTestId('configure-name')).toBeInTheDocument();
  });
}

/**
 * Helper to navigate from the organization unit step to the Properties step by picking an OU,
 * typing a name and clicking Continue.
 */
async function goToPropertiesStep(user: ReturnType<typeof userEvent.setup>, name = 'Employee') {
  await pickOrganizationUnit(user);
  await user.type(screen.getByLabelText(/User type name/i), name);
  await user.click(screen.getByRole('button', {name: /Continue/i}));
  await waitFor(() => {
    expect(screen.getByTestId('configure-properties')).toBeInTheDocument();
  });
}

/**
 * Helper to add a basic attribute to the schema by clicking its button in the
 * left-hand attribute library panel. The button's accessible name is the
 * attribute display name, which falls back to the id for our library.
 */
async function addAttribute(user: ReturnType<typeof userEvent.setup>, id: string) {
  const panel = within(screen.getByRole('region', {name: /available properties/i}));
  await user.click(panel.getByRole('button', {name: new RegExp(`^${id}$`, 'i')}));
  // The added attribute is removed from the library panel.
  await waitFor(() => {
    expect(panel.queryByRole('button', {name: new RegExp(`^${id}$`, 'i')})).not.toBeInTheDocument();
  });
}

/** The property-name inputs (one per expanded property card). */
const getPropertyNameInputs = () => screen.queryAllByPlaceholderText(/e\.g\., email, age, address/i);

describe('CreateUserTypePage', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    ouState.error = null;
    mockUseCreateUserType.mockReturnValue({
      mutateAsync: mockMutateAsync,
      isPending: false,
      error: null,
      isError: false,
      reset: vi.fn(),
    } as unknown as ReturnType<typeof useCreateUserTypeHook>);
  });

  // ============================================================================
  // Step 0: Organization Unit
  // ============================================================================

  // A failed lookup says nothing about how many organization units exist, so the wizard neither
  // skips the step nor creates the user type without one.
  it('stays on the organization unit step and offers a retry when the organization units cannot be loaded', async () => {
    const user = userEvent.setup();
    ouState.error = new Error('Boom');
    renderPage();

    expect(await screen.findByText('Failed to load organization units')).toBeInTheDocument();
    expect(screen.queryByText('Boom')).not.toBeInTheDocument();
    expect(screen.queryByTestId('configure-name')).not.toBeInTheDocument();
    expect(screen.queryByTestId('organization-unit-picker-screen')).not.toBeInTheDocument();

    await user.click(screen.getByRole('button', {name: 'Refresh'}));
    expect(ouState.refetch).toHaveBeenCalledTimes(1);
    expect(mockMutateAsync).not.toHaveBeenCalled();

    await user.click(screen.getByRole('button', {name: 'Cancel'}));
    expect(mockNavigate).toHaveBeenCalledWith('/user-types');
  });

  it('renders the organization unit picker initially', () => {
    renderPage();

    expect(screen.getByTestId('organization-unit-picker-screen')).toBeInTheDocument();
  });

  it('navigates to the user types list when Back is clicked on the organization unit step', async () => {
    const user = userEvent.setup();
    renderPage();

    await waitFor(() => {
      expect(screen.getByTestId('organization-unit-picker-screen')).toBeInTheDocument();
    });
    await user.click(screen.getByRole('button', {name: /Back/i}));

    await waitFor(() => {
      expect(mockNavigate).toHaveBeenCalledWith('/user-types');
    });
  });

  it('allows selecting a different organization unit', async () => {
    const user = userEvent.setup();
    renderPage();

    await waitFor(() => {
      expect(screen.getByTestId('organization-unit-picker-screen')).toBeInTheDocument();
    });
    await user.click(screen.getByTestId('select-other-ou'));

    expect(screen.getByTestId('ou-value')).toHaveTextContent('ou-123');
  });

  // ============================================================================
  // Step 1: Name
  // ============================================================================

  it('renders the Name step after picking an organization unit', async () => {
    const user = userEvent.setup();
    renderPage();

    await pickOrganizationUnit(user);

    expect(screen.getByTestId('configure-name')).toBeInTheDocument();
    expect(screen.getByText("Let's collect some details about your user type")).toBeInTheDocument();
    expect(screen.getByLabelText(/User type name/i)).toBeInTheDocument();
  });

  it('closes wizard when X button is clicked', async () => {
    const user = userEvent.setup();
    renderPage();

    await pickOrganizationUnit(user);

    // The X (close) button navigates back to /user-types
    const closeButtons = screen.getAllByRole('button');
    // The X close button is the first IconButton in the header
    const closeButton = closeButtons[0];
    await user.click(closeButton);

    await waitFor(() => {
      expect(mockNavigate).toHaveBeenCalledWith('/user-types');
    });
  });

  it('allows user to enter user type name', async () => {
    const user = userEvent.setup();
    renderPage();

    await pickOrganizationUnit(user);

    const nameInput = screen.getByLabelText(/User type name/i);
    await user.type(nameInput, 'Employee');

    expect(nameInput).toHaveValue('Employee');
  });

  it('disables Continue button when name is empty', async () => {
    const user = userEvent.setup();
    renderPage();

    await pickOrganizationUnit(user);

    const continueButton = screen.getByRole('button', {name: /Continue/i});
    expect(continueButton).toBeDisabled();
  });

  it('enables Continue button when name is entered', async () => {
    const user = userEvent.setup();
    renderPage();

    await pickOrganizationUnit(user);
    await user.type(screen.getByLabelText(/User type name/i), 'Employee');

    const continueButton = screen.getByRole('button', {name: /Continue/i});
    expect(continueButton).not.toBeDisabled();
  });

  it('enables Continue button for a single character name', async () => {
    const user = userEvent.setup();
    renderPage();

    await pickOrganizationUnit(user);
    await user.type(screen.getByLabelText(/User type name/i), 'E');

    expect(screen.getByRole('button', {name: /Continue/i})).not.toBeDisabled();
  });

  it('blocks Continue and shows an error when the name exceeds the maximum length', async () => {
    const user = userEvent.setup();
    renderPage();

    await pickOrganizationUnit(user);
    fireEvent.change(screen.getByLabelText(/User type name/i), {
      target: {value: 'a'.repeat(UserTypeConstraints.NAME_MAX_LENGTH + 1)},
    });

    expect(screen.getByText('User type name cannot exceed 100 characters')).toBeInTheDocument();
    expect(screen.getByRole('button', {name: /Continue/i})).toBeDisabled();
  });

  it('generates the handle from the name until the handle is edited', async () => {
    const user = userEvent.setup();
    renderPage();

    await pickOrganizationUnit(user);
    const handleInput = screen.getByTestId('user-type-handle-input');

    await user.type(screen.getByLabelText(/User type name/i), 'Customer Accounts');
    expect(handleInput).toHaveValue('customer-accounts');

    await user.clear(handleInput);
    await user.type(handleInput, 'custom_handle');
    await user.type(screen.getByLabelText(/User type name/i), ' Extra');

    expect(handleInput).toHaveValue('custom_handle');
  });

  it('blocks Continue and shows an error when the handle format is invalid', async () => {
    const user = userEvent.setup();
    renderPage();

    await pickOrganizationUnit(user);
    await user.type(screen.getByLabelText(/User type name/i), 'Employee');
    await user.clear(screen.getByTestId('user-type-handle-input'));
    await user.type(screen.getByTestId('user-type-handle-input'), 'employee-');

    expect(screen.getByText(/Handle must start and end with a lowercase letter or number/i)).toBeInTheDocument();
    expect(screen.getByRole('button', {name: /Continue/i})).toBeDisabled();
  });

  it('blocks Continue when the handle is empty', async () => {
    const user = userEvent.setup();
    renderPage();

    await pickOrganizationUnit(user);
    await user.type(screen.getByLabelText(/User type name/i), 'Employee');
    await user.clear(screen.getByTestId('user-type-handle-input'));

    expect(screen.getByRole('button', {name: /Continue/i})).toBeDisabled();
  });

  it('allows toggling self-registration on the Details step', async () => {
    const user = userEvent.setup();
    renderPage();

    await pickOrganizationUnit(user);

    const selfRegistrationCheckbox = screen.getByLabelText(/Allow self registration/i);
    expect(selfRegistrationCheckbox).not.toBeChecked();

    await user.click(selfRegistrationCheckbox);
    expect(selfRegistrationCheckbox).toBeChecked();
  });

  // ============================================================================
  // Step 3: Properties
  // ============================================================================

  it('navigates to Properties step', async () => {
    const user = userEvent.setup();
    renderPage();

    await goToPropertiesStep(user);

    expect(screen.getByTestId('configure-properties')).toBeInTheDocument();
  });

  it('starts the Properties step with no property cards', async () => {
    const user = userEvent.setup();
    renderPage();

    await goToPropertiesStep(user);

    // No properties until an attribute is added via the library panel.
    expect(getPropertyNameInputs()).toHaveLength(0);
    expect(screen.getByRole('button', {name: /^email$/i})).toBeInTheDocument();
  });

  it('adds a property by clicking an attribute in the library panel', async () => {
    const user = userEvent.setup();
    renderPage();

    await goToPropertiesStep(user);

    await addAttribute(user, 'email');

    const nameInputs = getPropertyNameInputs();
    expect(nameInputs).toHaveLength(1);
    expect(nameInputs[0]).toHaveValue('email');
    expect(nameInputs[0]).not.toBeDisabled();
  });

  it('removes a property when the delete icon is clicked', async () => {
    const user = userEvent.setup();
    renderPage();

    await goToPropertiesStep(user);

    await addAttribute(user, 'email');
    await addAttribute(user, 'age');

    const removeButtons = screen.getAllByRole('button', {name: /remove property/i});
    expect(removeButtons).toHaveLength(2);

    await user.click(removeButtons[removeButtons.length - 1]);

    await waitFor(() => {
      expect(screen.getAllByRole('button', {name: /remove property/i})).toHaveLength(1);
    });
  });

  it('removes an added attribute from the library panel', async () => {
    const user = userEvent.setup();
    renderPage();

    await goToPropertiesStep(user);

    const panel = within(screen.getByRole('region', {name: /available properties/i}));
    expect(panel.getByRole('button', {name: /^email$/i})).toBeInTheDocument();

    await addAttribute(user, 'email');

    await waitFor(() => {
      expect(panel.queryByRole('button', {name: /^email$/i})).not.toBeInTheDocument();
    });
    // Other attributes remain available.
    expect(panel.getByRole('button', {name: /^age$/i})).toBeInTheDocument();
  });

  it('allows editing the name and type of a library attribute', async () => {
    const user = userEvent.setup();
    renderPage();

    await goToPropertiesStep(user);

    await addAttribute(user, 'email');

    await waitFor(() => {
      expect(getPropertyNameInputs()).toHaveLength(1);
    });
    const [nameInput] = getPropertyNameInputs();
    expect(nameInput).toHaveValue('email');
    // The name is editable even for a library-seeded attribute.
    expect(nameInput).not.toBeDisabled();

    // The property type select is editable too.
    const lockedSelect = screen.getAllByRole('combobox').find((c) => c.getAttribute('aria-disabled') === 'true');
    expect(lockedSelect).toBeUndefined();
  });

  it('renders unique and credential checkboxes as editable', async () => {
    const user = userEvent.setup();
    renderPage();

    await goToPropertiesStep(user);

    await addAttribute(user, 'email');

    await screen.findByLabelText(/required/i);
    expect(screen.getByLabelText(/unique/i)).not.toBeDisabled();
    expect(screen.getByLabelText(/credential/i)).not.toBeDisabled();
    expect(screen.getByLabelText(/required/i)).not.toBeDisabled();
  });

  it('seeds default flags from the picked attribute definition', async () => {
    const user = userEvent.setup();
    renderPage();

    await goToPropertiesStep(user);

    // username is defined as required + unique in the library.
    await addAttribute(user, 'username');

    await screen.findByLabelText(/required/i);
    expect(screen.getByLabelText(/required/i)).toBeChecked();
    expect(screen.getByLabelText(/unique/i)).toBeChecked();
  });

  it('allows toggling the required checkbox', async () => {
    const user = userEvent.setup();
    renderPage();

    await goToPropertiesStep(user);

    await addAttribute(user, 'email');

    const requiredCheckbox = await screen.findByLabelText(/required/i);
    expect(requiredCheckbox).not.toBeChecked();

    await user.click(requiredCheckbox);
    expect(requiredCheckbox).toBeChecked();

    await user.click(requiredCheckbox);
    expect(requiredCheckbox).not.toBeChecked();
  });

  it('allows editing the display name', async () => {
    const user = userEvent.setup();
    renderPage();

    await goToPropertiesStep(user);

    await addAttribute(user, 'email');

    const displayNameInput = await screen.findByPlaceholderText(/e.g., First Name/i);
    await user.type(displayNameInput, 'Email address');

    expect(displayNameInput).toHaveValue('Email address');
  });

  it('allows adding a regex pattern for a string property', async () => {
    const user = userEvent.setup();
    renderPage();

    await goToPropertiesStep(user);

    await addAttribute(user, 'email');

    const regexInput = await screen.findByPlaceholderText('e.g., ^[a-zA-Z0-9]+$');
    await user.click(regexInput);
    await user.paste('^[a-z]+$');

    expect(regexInput).toHaveValue('^[a-z]+$');
  });

  it('allows selecting a display attribute', async () => {
    const user = userEvent.setup();
    renderPage();

    await goToPropertiesStep(user);

    await addAttribute(user, 'email');
    await addAttribute(user, 'code');

    // Added rows auto-expand, so each contributes its own Type combobox; the
    // display attribute select is rendered last, in the footer.
    const comboboxes = screen.getAllByRole('combobox');
    const displayAttributeSelect = comboboxes[comboboxes.length - 1];
    await user.click(displayAttributeSelect);

    const listbox = await screen.findByRole('listbox');
    await user.click(within(listbox).getByRole('option', {name: 'code'}));

    await waitFor(() => {
      expect(displayAttributeSelect).toHaveTextContent('code');
    });
  });

  it('navigates back to Details step when Back is clicked on Properties step', async () => {
    const user = userEvent.setup();
    renderPage();

    await goToPropertiesStep(user);

    await user.click(screen.getByRole('button', {name: /Back/i}));

    await waitFor(() => {
      expect(screen.getByTestId('configure-name')).toBeInTheDocument();
    });
  });

  // ============================================================================
  // Full wizard flow: submission
  // ============================================================================

  it('successfully creates user type with valid data', async () => {
    const user = userEvent.setup();
    mockMutateAsync.mockResolvedValue(undefined);

    renderPage();

    // Step 0: Organization Unit
    await pickOrganizationUnit(user);

    // Step 1: Details
    await user.type(screen.getByLabelText(/User type name/i), 'Employee');
    await user.click(screen.getByRole('button', {name: /Continue/i}));

    // Step 2: Properties
    await waitFor(() => {
      expect(screen.getByTestId('configure-properties')).toBeInTheDocument();
    });
    await addAttribute(user, 'email');

    const requiredCheckbox = await screen.findByLabelText(/required/i);
    await user.click(requiredCheckbox);

    // Submit
    const submitButton = screen.getByRole('button', {name: /Create user type/i});
    await user.click(submitButton);

    await waitFor(() => {
      expect(mockMutateAsync).toHaveBeenCalledWith({
        handle: 'employee',
        displayName: 'Employee',
        ouId: 'root-ou',
        schema: {
          email: {
            type: 'string',
            required: true,
          },
        },
        systemAttributes: {display: 'email'},
      });
    });

    await waitFor(() => {
      expect(mockNavigate).toHaveBeenCalledWith('/user-types');
    });
  });

  it('submits organization unit and registration flag when provided', async () => {
    const user = userEvent.setup();
    mockMutateAsync.mockResolvedValue(undefined);

    renderPage();

    // Step 0: Organization Unit - pick a different OU
    await pickOrganizationUnit(user, 'select-other-ou');

    // Step 1: Details - enable self-registration
    await user.type(screen.getByLabelText(/User type name/i), 'Employee');
    await user.click(screen.getByLabelText(/Allow self registration/i));
    await user.click(screen.getByRole('button', {name: /Continue/i}));

    // Step 2: Properties
    await waitFor(() => {
      expect(screen.getByTestId('configure-properties')).toBeInTheDocument();
    });
    await addAttribute(user, 'email');

    await user.click(screen.getByRole('button', {name: /Create user type/i}));

    await waitFor(() => {
      expect(mockMutateAsync).toHaveBeenCalledWith({
        handle: 'employee',
        displayName: 'Employee',
        ouId: 'ou-123',
        allowSelfRegistration: true,
        schema: {
          email: {
            type: 'string',
            required: false,
          },
        },
        systemAttributes: {display: 'email'},
      });
    });
  });

  it('disables submit when no attributes have been added', async () => {
    const user = userEvent.setup();
    renderPage();

    await goToPropertiesStep(user);

    // The Create User Type button should be disabled when no attribute has been added.
    const submitButton = screen.getByRole('button', {name: /Create user type/i});
    expect(submitButton).toBeDisabled();

    expect(mockMutateAsync).not.toHaveBeenCalled();
  });

  it('displays error from API', async () => {
    const user = userEvent.setup();
    const error = new Error('Failed to create user type');

    mockUseCreateUserType.mockReturnValue({
      mutateAsync: mockMutateAsync,
      isPending: false,
      error,
      isError: true,
      reset: vi.fn(),
    } as unknown as ReturnType<typeof useCreateUserTypeHook>);

    renderPage();

    await pickOrganizationUnit(user);

    expect(screen.getByText('Failed to create user type. Please try again.')).toBeInTheDocument();
  });

  it('resets the create error as soon as a field changes', async () => {
    const user = userEvent.setup();
    const mockReset = vi.fn();
    const error = new Error('Failed to create user type');

    mockUseCreateUserType.mockReturnValue({
      mutateAsync: mockMutateAsync,
      isPending: false,
      error,
      isError: true,
      reset: mockReset,
    } as unknown as ReturnType<typeof useCreateUserTypeHook>);

    renderPage();

    await pickOrganizationUnit(user);

    expect(screen.getByText('Failed to create user type. Please try again.')).toBeInTheDocument();

    await user.type(screen.getByLabelText(/User type name/i), 'A');

    expect(mockReset).toHaveBeenCalled();
  });

  it('does not reset a pending create mutation when a field changes', async () => {
    const user = userEvent.setup();
    const mockReset = vi.fn();

    mockUseCreateUserType.mockReturnValue({
      mutateAsync: mockMutateAsync,
      isPending: true,
      error: null,
      isError: false,
      reset: mockReset,
    } as unknown as ReturnType<typeof useCreateUserTypeHook>);

    renderPage();

    await pickOrganizationUnit(user);

    await user.type(screen.getByLabelText(/User type name/i), 'A');

    expect(mockReset).not.toHaveBeenCalled();
  });

  it('shows loading state during submission on last step', async () => {
    const user = userEvent.setup();
    renderPage();

    // Navigate to properties step with loading=false (default from beforeEach)
    await goToPropertiesStep(user);

    // Add an attribute so the step is "ready"
    await addAttribute(user, 'email');
    await screen.findByLabelText(/required/i);

    // Now switch to loading state
    mockUseCreateUserType.mockReturnValue({
      mutateAsync: mockMutateAsync,
      isPending: true,
      error: null,
      isError: false,
      reset: vi.fn(),
    } as unknown as ReturnType<typeof useCreateUserTypeHook>);

    // Trigger a re-render by toggling a checkbox (the hook return value will update)
    await user.click(screen.getByLabelText(/required/i));

    await waitFor(() => {
      expect(screen.getByText('Saving...')).toBeInTheDocument();
    });
    expect(screen.getByRole('button', {name: /Saving/i})).toBeDisabled();
  });

  it('creates schema with string property containing regex pattern', async () => {
    const user = userEvent.setup();
    mockMutateAsync.mockResolvedValue(undefined);

    renderPage();

    await goToPropertiesStep(user, 'RegexTest');

    await addAttribute(user, 'code');

    // Add regex pattern
    const regexInput = await screen.findByPlaceholderText('e.g., ^[a-zA-Z0-9]+$');
    await user.click(regexInput);
    await user.paste('^[A-Z]{3}$');

    // Submit
    const submitButton = screen.getByRole('button', {name: /Create user type/i});
    await user.click(submitButton);

    await waitFor(() => {
      expect(mockMutateAsync).toHaveBeenCalledWith({
        handle: 'regextest',
        displayName: 'RegexTest',
        ouId: 'root-ou',
        schema: {
          code: {
            type: 'string',
            required: false,
            regex: '^[A-Z]{3}$',
          },
        },
        systemAttributes: {display: 'code'},
      });
    });
  });

  it('creates schema with a number property seeded from the attribute', async () => {
    const user = userEvent.setup();
    mockMutateAsync.mockResolvedValue(undefined);

    renderPage();

    await goToPropertiesStep(user, 'NumberTest');

    await addAttribute(user, 'employeeId');

    // employeeId is a number type from the library; the type select reflects it.
    await waitFor(() => {
      const typeSelect = screen.getAllByRole('combobox').find((c) => c.textContent?.includes('Number'));
      expect(typeSelect).toBeDefined();
    });

    // Submit
    const submitButton = screen.getByRole('button', {name: /Create user type/i});
    await user.click(submitButton);

    await waitFor(() => {
      expect(mockMutateAsync).toHaveBeenCalledWith({
        handle: 'numbertest',
        displayName: 'NumberTest',
        ouId: 'root-ou',
        schema: {
          employeeId: {
            type: 'number',
            required: false,
          },
        },
        systemAttributes: {display: 'employeeId'},
      });
    });
  });

  it('submits the sole email and mobile attributes as primary contacts', async () => {
    const user = userEvent.setup();
    mockMutateAsync.mockResolvedValue(undefined);

    renderPage();

    await goToPropertiesStep(user, 'Contacts');
    await addAttribute(user, 'workMail');
    await addAttribute(user, 'phone');

    await user.click(screen.getByRole('button', {name: /Create user type/i}));

    await waitFor(() => {
      expect(mockMutateAsync).toHaveBeenCalledWith(
        expect.objectContaining({
          schema: {
            workMail: {
              type: 'email',
              required: false,
              display: {order: 0},
              regex: '^[^\\s@]+@[^\\s@]+$',
            },
            phone: {
              type: 'mobile',
              required: false,
              display: {order: 1},
              regex: '^\\+[1-9]\\d{1,14}$',
            },
          },
          systemAttributes: expect.objectContaining({primaryEmail: 'workMail', primaryMobile: 'phone'}) as unknown,
        }),
      );
    });
  });

  it('submits the selected primary email when several email attributes exist', async () => {
    const user = userEvent.setup();
    mockMutateAsync.mockResolvedValue(undefined);

    renderPage();

    await goToPropertiesStep(user, 'Contacts');
    await addAttribute(user, 'workMail');
    await addAttribute(user, 'altMail');

    const [workPrimary, altPrimary] = screen.getAllByLabelText('Primary');
    expect(workPrimary).toBeChecked();
    expect(altPrimary).not.toBeChecked();
    await user.click(altPrimary);

    await user.click(screen.getByRole('button', {name: /Create user type/i}));

    await waitFor(() => {
      expect(mockMutateAsync).toHaveBeenCalledWith(
        expect.objectContaining({
          systemAttributes: expect.objectContaining({primaryEmail: 'altMail'}) as unknown,
        }),
      );
    });
  });

  it.each(['workMail', 'phone'])('submits named properties while ignoring an unnamed %s row', async (attribute) => {
    const user = userEvent.setup();
    mockMutateAsync.mockResolvedValue(undefined);
    renderPage();

    await goToPropertiesStep(user, 'Contacts');
    await addAttribute(user, 'username');
    await addAttribute(user, attribute);
    await user.clear(getPropertyNameInputs()[1]);

    const submit = screen.getByRole('button', {name: /Create user type/i});
    expect(submit).toBeEnabled();
    await user.click(submit);

    await waitFor(() => {
      expect(mockMutateAsync).toHaveBeenCalledWith({
        handle: 'contacts',
        displayName: 'Contacts',
        ouId: 'root-ou',
        schema: {username: {type: 'string', required: true, unique: true}},
        systemAttributes: {display: 'username'},
      });
    });
  });

  it('disables submit when a contact attribute has no regex', async () => {
    const user = userEvent.setup();
    renderPage();

    await goToPropertiesStep(user, 'Contacts');
    await addAttribute(user, 'workMail');

    await user.clear(screen.getByDisplayValue('^[^\\s@]+@[^\\s@]+$'));

    expect(screen.getByRole('button', {name: /Create user type/i})).toBeDisabled();
    expect(mockMutateAsync).not.toHaveBeenCalled();
  });

  it.each([
    ['workMail', '', 'email', 'primaryEmail'],
    ['workMail', ' ', 'email', 'primaryEmail'],
    ['phone', '', 'mobile', 'primaryMobile'],
    ['phone', ' ', 'mobile', 'primaryMobile'],
  ] as const)(
    'submits a sole named %s after an unnamed same-type draft (%j)',
    async (attribute, draftName, type, primaryKey) => {
      const user = userEvent.setup();
      mockMutateAsync.mockResolvedValue(undefined);
      renderPage();

      await goToPropertiesStep(user, 'Contacts');
      await addAttribute(user, attribute);
      await user.clear(getPropertyNameInputs()[0]);
      if (draftName) await user.type(getPropertyNameInputs()[0], draftName);
      await addAttribute(user, attribute);

      const [draftPrimary, namedPrimary] = screen.getAllByLabelText('Primary');
      expect(draftPrimary).not.toBeChecked();
      expect(namedPrimary).toBeChecked();
      const submit = screen.getByRole('button', {name: /Create user type/i});
      expect(submit).toBeEnabled();
      await user.click(submit);

      await waitFor(() => {
        expect(mockMutateAsync).toHaveBeenCalledWith({
          handle: 'contacts',
          displayName: 'Contacts',
          ouId: 'root-ou',
          schema: {
            [attribute]: {
              type,
              required: false,
              regex: type === 'email' ? '^[^\\s@]+@[^\\s@]+$' : '^\\+[1-9]\\d{1,14}$',
            },
          },
          systemAttributes: {display: attribute, [primaryKey]: attribute},
        });
      });
    },
  );

  it('selects the remaining named email when the previous primary name is cleared', async () => {
    const user = userEvent.setup();
    mockMutateAsync.mockResolvedValue(undefined);
    renderPage();

    await goToPropertiesStep(user, 'Contacts');
    await addAttribute(user, 'username');
    await addAttribute(user, 'workMail');
    await addAttribute(user, 'altMail');
    await user.clear(getPropertyNameInputs()[1]);

    const [draftPrimary, namedPrimary] = screen.getAllByLabelText('Primary');
    expect(draftPrimary).not.toBeChecked();
    expect(namedPrimary).toBeChecked();
    await user.click(screen.getByRole('button', {name: /Create user type/i}));
    await waitFor(() => {
      expect(mockMutateAsync).toHaveBeenCalledWith({
        handle: 'contacts',
        displayName: 'Contacts',
        ouId: 'root-ou',
        schema: {
          username: {type: 'string', required: true, unique: true},
          altMail: {
            type: 'email',
            required: false,
            regex: '^[^\\s@]+@[^\\s@]+$',
          },
        },
        systemAttributes: {display: 'username', primaryEmail: 'altMail'},
      });
    });
  });

  it('handles create error gracefully', async () => {
    const user = userEvent.setup();
    mockMutateAsync.mockRejectedValue(new Error('Create failed'));

    renderPage();

    await goToPropertiesStep(user);

    await addAttribute(user, 'email');

    const submitButton = screen.getByRole('button', {name: /Create user type/i});
    await user.click(submitButton);

    await waitFor(() => {
      expect(mockMutateAsync).toHaveBeenCalled();
      expect(mockNavigate).not.toHaveBeenCalledWith('/user-types');
    });
  });

  // ============================================================================
  // Breadcrumb navigation
  // ============================================================================

  it('shows breadcrumbs reflecting current step', async () => {
    const user = userEvent.setup();
    renderPage();

    // The organization unit step itself has no breadcrumb chrome (full-screen picker).
    await pickOrganizationUnit(user);

    // Step 1: Only the Details step breadcrumb
    const breadcrumb1 = screen.getByRole('navigation', {name: /breadcrumb/i});
    expect(within(breadcrumb1).getByText('Details')).toBeInTheDocument();

    await user.type(screen.getByLabelText(/User type name/i), 'Employee');
    await user.click(screen.getByRole('button', {name: /Continue/i}));
    await waitFor(() => {
      expect(screen.getByTestId('configure-properties')).toBeInTheDocument();
    });

    // Step 2: "Organization unit" > "Details" > "Properties" breadcrumbs
    const breadcrumb2 = screen.getByRole('navigation', {name: /breadcrumb/i});
    expect(within(breadcrumb2).getByText('Organization unit')).toBeInTheDocument();
    expect(within(breadcrumb2).getByText('Details')).toBeInTheDocument();
    expect(within(breadcrumb2).getByText('Properties')).toBeInTheDocument();
  });

  it('allows navigating back via breadcrumb click', async () => {
    const user = userEvent.setup();
    renderPage();

    await goToPropertiesStep(user);

    // Click on Details step breadcrumb to go back
    const breadcrumb = screen.getByRole('navigation', {name: /breadcrumb/i});
    await user.click(within(breadcrumb).getByText('Details'));

    await waitFor(() => {
      expect(screen.getByTestId('configure-name')).toBeInTheDocument();
    });
  });

  // ============================================================================
  // Progress bar
  // ============================================================================

  it('shows progress bar', async () => {
    const user = userEvent.setup();
    renderPage();

    // The organization unit step itself has no progress bar (full-screen picker).
    await pickOrganizationUnit(user);

    expect(screen.getByRole('progressbar')).toBeInTheDocument();
  });
});
