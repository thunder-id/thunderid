// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import type {UseQueryResult, UseMutationResult} from '@tanstack/react-query';
import userEvent from '@testing-library/user-event';
import {useGetFlows} from '@thunderid/configure-flows';
import {ProjectScopeProvider} from '@thunderid/configure-projects';
import {CapabilitiesProvider, HiddenResourcesProvider} from '@thunderid/contexts';
import {render, screen, waitFor, fireEvent, within} from '@thunderid/test-utils';
import {useState} from 'react';
import {useNavigate} from 'react-router';
import {describe, it, expect, vi, beforeEach, afterEach} from 'vitest';
import useGetApplication from '../../api/useGetApplication';
import useUpdateApplication from '../../api/useUpdateApplication';
import EditAccessSettings from '../../components/edit-application/access/EditAccessSettings';
import EditAdvancedSettings from '../../components/edit-application/advanced-settings/EditAdvancedSettings';
import EditCredentialsSettings from '../../components/edit-application/credentials/EditCredentialsSettings';
import EditCustomizationSettings from '../../components/edit-application/customization-settings/EditCustomizationSettings';
import McpConnectTab from '../../components/edit-application/mcp/McpConnectTab';
import EditOrganizationAccessSettings from '../../components/edit-application/organization-access/EditOrganizationAccessSettings';
import EditTokenSettings from '../../components/edit-application/token-settings/EditTokenSettings';
import EditTokenSettingsTabs from '../../components/edit-application/token-settings/EditTokenSettingsTabs';
import ApplicationConstants from '../../constants/application-constants';
import type {Application} from '../../models/application';
import {OAuth2GrantTypes} from '../../models/oauth';
import {getIntegrationGuideForTemplate} from '../../utils/getIntegrationGuidesForTemplate';
import getTemplateMetadata from '../../utils/getTemplateMetadata';
import ApplicationEditPage, {type ApplicationEditPageProps} from '../ApplicationEditPage';

// Mock dependencies
vi.mock('react-router', async () => {
  const actual = await vi.importActual('react-router');
  return {
    ...actual,
    useNavigate: vi.fn(() => vi.fn()),
    useParams: vi.fn(() => ({applicationId: 'test-app-id'})),
    useLocation: vi.fn(() => ({state: null})),
  };
});

const APPLICATIONS_TRANSLATIONS: Record<string, string> = {
  'applications:edit.page.back': 'Back to Applications',
  'applications:edit.page.logoUpdate.label': 'Update Logo',
  'applications:edit.page.loading': 'Loading application...',
  'applications:edit.page.notFound.title': 'Application Not Found',
  'applications:edit.page.notFound.description': 'The application you are looking for does not exist.',
  'applications:edit.page.description.placeholder': 'Add a description',
  'applications:edit.page.description.empty': 'No description provided',
  'applications:edit.page.tabs.overview': 'Overview',
  'applications:edit.page.tabs.general': 'General',
  'applications:edit.page.tabs.flows': 'Flows',
  'applications:edit.page.tabs.customization': 'Customization',
  'applications:edit.page.tabs.token': 'Token',
  'applications:edit.page.tabs.sessions': 'Sessions',
  'applications:edit.page.tabs.advanced': 'Advanced',
  'applications:edit.page.unsavedChanges': 'You have unsaved changes',
  'applications:edit.page.reset': 'Reset',
  'applications:edit.page.save': 'Save Changes',
  'applications:edit.page.saving': 'Saving...',
  'applications:update.error': 'Failed to update application. Please try again.',
  'applications:errors.APP-1020': 'An application with this name already exists. Choose a different name.',
};

vi.mock('react-i18next', () => ({
  Trans: () => null,
  useTranslation: () => ({
    t: (key: string, fallbackOrOptions?: string | {defaultValue?: string}) => {
      if (APPLICATIONS_TRANSLATIONS[key] !== undefined) return APPLICATIONS_TRANSLATIONS[key];
      if (typeof fallbackOrOptions === 'string') return fallbackOrOptions;
      if (fallbackOrOptions && 'defaultValue' in fallbackOrOptions) return fallbackOrOptions.defaultValue ?? key;
      return key;
    },
  }),
}));

const mockOrganizationAccess = vi.hoisted(() => ({
  hasChanges: false,
  save: vi.fn(),
  reset: vi.fn(),
  isSaving: false,
  saveError: null as Error | null,
}));

vi.mock('@thunderid/configure-resource-sharing', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/configure-resource-sharing')>()),
  useOrganizationAccess: () => mockOrganizationAccess,
}));

vi.mock('../../components/edit-application/organization-access/EditOrganizationAccessSettings', () => ({
  default: vi.fn(() => <div data-testid="organization-access-settings" />),
}));

vi.mock('../../api/useGetApplication', () => ({
  default: vi.fn(),
}));

vi.mock('../../api/useUpdateApplication', () => ({
  default: vi.fn(),
}));

vi.mock('@thunderid/configure-flows', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/configure-flows')>()),
  useGetFlows: vi.fn(),
}));

vi.mock('../../utils/getTemplateMetadata', () => ({
  default: vi.fn(),
}));

vi.mock('../../utils/getIntegrationGuidesForTemplate', () => ({
  default: vi.fn(),
  getIntegrationGuideForTemplate: vi.fn(),
}));

// Mock child components
vi.mock('../../components/edit-application/access/EditAccessSettings', () => ({
  default: vi.fn(() => <div data-testid="edit-access-settings">Access Settings</div>),
}));

vi.mock('../../components/edit-application/credentials/EditCredentialsSettings', () => ({
  default: vi.fn(() => <div data-testid="edit-credentials-settings">Credentials Settings</div>),
}));

vi.mock('../../components/edit-application/flows-settings/EditFlowsSettings', () => ({
  default: vi.fn(({onFieldChange}: {onFieldChange: (field: keyof Application, value: unknown) => void}) => (
    <div data-testid="edit-flows-settings">
      Flows Settings
      <button type="button" data-testid="change-flow-draft" onClick={() => onFieldChange('description', 'changed')}>
        Change flow settings
      </button>
    </div>
  )),
}));

vi.mock('../../components/edit-application/customization-settings/EditCustomizationSettings', () => ({
  default: vi.fn(() => <div data-testid="edit-customization-settings">Customization Settings</div>),
}));

vi.mock('../../components/edit-application/token-settings/EditTokenSettings', () => ({
  default: vi.fn(function MockEditTokenSettings() {
    // Mimics EditTokenSettings' real react-hook-form-backed Token Validity fields
    const [clicks, setClicks] = useState(0);
    return (
      <div data-testid="edit-token-settings">
        Token Settings, Clicks: {clicks}
        <button type="button" data-testid="edit-token-settings-bump" onClick={() => setClicks((c) => c + 1)}>
          Bump
        </button>
      </div>
    );
  }),
}));

vi.mock('../../components/edit-application/token-settings/EditTokenSettingsTabs', () => ({
  default: vi.fn(() => <div data-testid="edit-token-settings">Token Settings</div>),
}));

vi.mock('../../components/edit-application/advanced-settings/EditAdvancedSettings', () => ({
  default: vi.fn(
    ({
      onDeleteSuccess,
      onFieldChange,
    }: {
      onDeleteSuccess?: () => void;
      onFieldChange?: (field: string, value: unknown) => void;
    }) => (
      <div data-testid="edit-advanced-settings">
        Advanced
        <button
          type="button"
          data-testid="type-malformed-redirect-uri"
          onClick={() =>
            onFieldChange?.('inboundAuthConfig', [
              {
                type: 'oauth2',
                config: {
                  grantTypes: ['authorization_code'],
                  redirectUris: ['https://example.com/callback', 'ht'],
                  pkceRequired: false,
                },
              },
            ])
          }
        >
          Malformed URI
        </button>
        {onDeleteSuccess && (
          <button type="button" data-testid="trigger-delete-success" onClick={onDeleteSuccess}>
            Delete Success
          </button>
        )}
      </div>
    ),
  ),
}));

vi.mock('../../components/edit-application/cimd/CimdDocumentSection', () => ({
  default: () => <div data-testid="cimd-document-section">Metadata document</div>,
}));

vi.mock('../../components/edit-application/integration-guides/IntegrationGuides', () => ({
  default: vi.fn(({onGoToFlows, onGoToCustomization}: {onGoToFlows?: () => void; onGoToCustomization?: () => void}) => (
    <div data-testid="integration-guides">
      Integration Guides
      {onGoToFlows && (
        <button type="button" data-testid="go-to-flows" onClick={onGoToFlows}>
          Go to Flows
        </button>
      )}
      {onGoToCustomization && (
        <button type="button" data-testid="go-to-customization" onClick={onGoToCustomization}>
          Go to Customization
        </button>
      )}
    </div>
  )),
}));

vi.mock('../../components/edit-application/mcp/McpConnectTab', () => ({
  default: vi.fn(
    ({
      onValidationChange,
      onGoToCredentials,
    }: {
      onValidationChange?: (hasErrors: boolean) => void;
      onGoToCredentials?: () => void;
    }) => (
      <div data-testid="mcp-connect-tab">
        Connect Tab
        <button type="button" data-testid="mcp-connect-tab-report-invalid" onClick={() => onValidationChange?.(true)}>
          Report invalid
        </button>
        {onGoToCredentials && (
          <button type="button" data-testid="go-to-credentials" onClick={onGoToCredentials}>
            Go to Credentials
          </button>
        )}
      </div>
    ),
  ),
}));

vi.mock('@thunderid/components', async (importOriginal) => {
  const React = await import('react');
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
    AppleIcon: vi.fn(() => null),
    AndroidLogo: vi.fn(() => null),
    FlutterLogo: vi.fn(() => null),
    CopyableId: vi.fn(() => null),
    EmojiPicker: vi.fn(() => null),
    PageLoadingAnimation: vi.fn(() => <div data-testid="page-loading-animation" />),
    UnsavedChangesBar: vi.fn(
      ({
        message,
        resetLabel,
        saveLabel,
        savingLabel,
        isSaving,
        saveDisabled,
        resetDisabled,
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
        resetDisabled?: boolean;
        error?: string;
        onReset: () => void;
        onSave: () => void;
      }) => (
        <div data-testid="unsaved-changes-bar">
          {error && <div role="alert">{error}</div>}
          <span>{message}</span>
          <button type="button" onClick={onReset} disabled={resetDisabled}>
            {resetLabel}
          </button>
          <button type="button" onClick={onSave} disabled={isSaving || saveDisabled}>
            {isSaving ? savingLabel : saveLabel}
          </button>
        </div>
      ),
    ),
    ResourceAvatar: vi.fn(function MockResourceAvatar({
      value,
      onSelect,
      onSave,
      saveError,
      editAriaLabel,
    }: {
      value?: string;
      onSelect?: (v: string) => void;
      onSave?: () => void | Promise<void>;
      saveError?: string;
      editAriaLabel?: string;
    }) {
      const [open, setOpen] = React.useState(false);
      const [imgError, setImgError] = React.useState(false);
      const isUrl = typeof value === 'string' && (value.startsWith('http://') || value.startsWith('https://'));
      const displayValue =
        typeof value === 'string' && value.startsWith('emoji:') ? value.slice('emoji:'.length) : value;
      return (
        <>
          {isUrl && (
            <button type="button" onClick={() => setOpen(true)}>
              <img src={value} alt="logo" onError={() => setImgError(true)} style={imgError ? {display: 'none'} : {}} />
            </button>
          )}
          {!isUrl && displayValue && <span>{displayValue}</span>}
          {editAriaLabel && onSelect && (
            <button type="button" aria-label={editAriaLabel} onClick={() => setOpen(true)} />
          )}
          <div data-testid="emoji-picker" style={{display: open ? 'block' : 'none'}}>
            {saveError && <div role="alert">{saveError}</div>}
            <button
              type="button"
              onClick={() => {
                onSelect?.('emoji:🚀');
                setOpen(false);
              }}
            >
              Select Icon
            </button>
            <button
              type="button"
              onClick={() => {
                Promise.resolve(onSave?.())
                  .then(() => setOpen(false))
                  .catch(() => null);
              }}
            >
              Save Logo
            </button>
            <button type="button" onClick={() => setOpen(false)}>
              Close
            </button>
          </div>
        </>
      );
    }),
  };
});

const mockUseGetApplication = useGetApplication as ReturnType<typeof vi.fn>;
const mockUseUpdateApplication = useUpdateApplication as ReturnType<typeof vi.fn>;
const mockGetTemplateMetadata = getTemplateMetadata as ReturnType<typeof vi.fn>;
const mockGetIntegrationGuidesForTemplate = getIntegrationGuideForTemplate as ReturnType<typeof vi.fn>;

// Edits the inline name/description field displaying `currentValue` to `newValue` and commits with Enter.
async function editInlineField(user: ReturnType<typeof userEvent.setup>, currentValue: string, newValue: string) {
  const section = screen.getByText(currentValue).closest('div');
  const editButton = section?.querySelector('button');
  await user.click(editButton!);

  const input = screen.getByRole('textbox');
  await user.clear(input);
  await user.type(input, `${newValue}{Enter}`);
}

async function mountSectionTab(user: ReturnType<typeof userEvent.setup>, tabName: string, testId: string) {
  await user.click(screen.getByRole('tab', {name: tabName}));
  await waitFor(() => {
    expect(screen.getByTestId(testId)).toBeInTheDocument();
  });
}

// Edits a field, clicks reset, and returns the sectionResetKey `mockedComponent` was called with
// before and after the click. The caller is responsible for asserting on the returned keys.
async function editFieldAndResetSection<P>(
  user: ReturnType<typeof userEvent.setup>,
  mockedComponent: (props: P) => unknown,
  currentName: string,
  newName: string,
): Promise<{initialKey: number | undefined; keyAfterReset: number | undefined}> {
  const readSectionResetKey = () =>
    (vi.mocked(mockedComponent).mock.calls.at(-1)?.[0] as {sectionResetKey?: number} | undefined)?.sectionResetKey;

  const initialKey = readSectionResetKey();

  await editInlineField(user, currentName, newName);

  await waitFor(() => {
    expect(screen.getByRole('button', {name: /reset/i})).toBeInTheDocument();
  });
  await user.click(screen.getByRole('button', {name: /reset/i}));

  let keyAfterReset: number | undefined;
  await waitFor(() => {
    keyAfterReset = readSectionResetKey();
    expect(keyAfterReset).toBe((initialKey ?? 0) + 1);
  });

  return {initialKey, keyAfterReset};
}

const viewOnly = {
  can: (_resource: string, action = 'view') => action === 'view',
  isLoading: false,
};

describe('ApplicationEditPage', () => {
  const mockApplication: Application = {
    id: 'test-app-id',
    name: 'Test Application',
    description: 'Test application description',
    template: 'react',
    logoUrl: 'https://example.com/logo.png',
    url: 'https://example.com',
    allowedUserTypes: ['user'],
    inboundAuthConfig: [
      {
        type: 'oauth2',
        config: {
          responseTypes: ['code'],
          clientId: 'test-client-id',
          clientSecret: 'test-client-secret',
          grantTypes: ['authorization_code'],
          redirectUris: ['https://example.com/callback'],
          pkceRequired: true,
          publicClient: false,
          tokenEndpointAuthMethod: 'client_secret_basic',
        },
      },
    ],
  };

  const mockUpdateApplicationMutate = vi.fn();
  const mockUpdateApplicationMutateAsync = vi.fn().mockResolvedValue(mockApplication);

  beforeEach(() => {
    vi.clearAllMocks();

    // Default mock implementations
    mockGetTemplateMetadata.mockReturnValue({
      displayName: 'React',
      icon: <div>React Icon</div>,
    });

    // Return null by default to indicate no integration guides
    mockGetIntegrationGuidesForTemplate.mockReturnValue(null);

    mockUseGetApplication.mockReturnValue({
      data: mockApplication,
      isLoading: false,
      isError: false,
      error: null,
    } as UseQueryResult<Application>);
    vi.mocked(useGetFlows).mockReturnValue({data: {flows: []}, isLoading: false} as unknown as ReturnType<
      typeof useGetFlows
    >);

    mockUseUpdateApplication.mockReturnValue({
      mutate: mockUpdateApplicationMutate,
      mutateAsync: mockUpdateApplicationMutateAsync,
      isPending: false,
      isError: false,
      error: null,
      reset: vi.fn(),
    } as unknown as UseMutationResult<Application, Error, Partial<Application>>);
  });

  const renderComponent = (props: ApplicationEditPageProps = {}) => render(<ApplicationEditPage {...props} />);
  const renderSessions = (appId: string) => <div data-testid="sessions-panel">{`app-sessions:${appId}`}</div>;

  describe('Project scope', () => {
    it("goes to the selected project's applications when the application belongs to another project", async () => {
      const navigate = vi.fn();
      vi.mocked(useNavigate).mockReturnValue(navigate);
      mockUseGetApplication.mockReturnValue({
        data: {...mockApplication, projectId: 'project-b'},
        isLoading: false,
        isError: false,
        error: null,
      } as UseQueryResult<Application>);

      render(
        <ProjectScopeProvider project={{id: 'project-a'}}>
          <ApplicationEditPage />
        </ProjectScopeProvider>,
      );

      await waitFor(() => {
        expect(navigate).toHaveBeenCalledWith('/applications', {replace: true});
      });
      expect(screen.queryByRole('button', {name: 'Save Changes'})).not.toBeInTheDocument();
    });

    it('shows the application when it belongs to the selected project', () => {
      const navigate = vi.fn();
      vi.mocked(useNavigate).mockReturnValue(navigate);
      mockUseGetApplication.mockReturnValue({
        data: {...mockApplication, projectId: 'project-a'},
        isLoading: false,
        isError: false,
        error: null,
      } as UseQueryResult<Application>);

      render(
        <ProjectScopeProvider project={{id: 'project-a'}}>
          <ApplicationEditPage />
        </ProjectScopeProvider>,
      );

      expect(navigate).not.toHaveBeenCalledWith('/applications', {replace: true});
    });
  });

  describe('Hidden applications', () => {
    it('goes to the applications when the application is hidden by its client id', async () => {
      const navigate = vi.fn();
      vi.mocked(useNavigate).mockReturnValue(navigate);
      mockUseGetApplication.mockReturnValue({
        data: mockApplication,
        isLoading: false,
        isError: false,
        error: null,
      } as UseQueryResult<Application>);

      render(
        <HiddenResourcesProvider hidden={{applicationClientIds: ['TEST-CLIENT-ID']}}>
          <ApplicationEditPage />
        </HiddenResourcesProvider>,
      );

      await waitFor(() => {
        expect(navigate).toHaveBeenCalledWith('/applications', {replace: true});
      });
      expect(screen.queryByRole('button', {name: 'Save Changes'})).not.toBeInTheDocument();
    });

    it('shows the application when another client id is hidden', () => {
      const navigate = vi.fn();
      vi.mocked(useNavigate).mockReturnValue(navigate);
      mockUseGetApplication.mockReturnValue({
        data: mockApplication,
        isLoading: false,
        isError: false,
        error: null,
      } as UseQueryResult<Application>);

      render(
        <HiddenResourcesProvider hidden={{applicationClientIds: ['HIDDEN_APP']}}>
          <ApplicationEditPage />
        </HiddenResourcesProvider>,
      );

      expect(navigate).not.toHaveBeenCalledWith('/applications', {replace: true});
    });
  });

  describe('Device Grant flow selection', () => {
    const deviceGrantApplication = (): Application => ({
      ...mockApplication,
      inboundAuthConfig: [
        {
          ...mockApplication.inboundAuthConfig![0],
          config: {
            ...mockApplication.inboundAuthConfig![0].config,
            grantTypes: ['authorization_code', OAuth2GrantTypes.DEVICE_CODE],
          },
        },
      ],
    });

    it('assigns the default Device Grant flow and saves its ID', async () => {
      const user = userEvent.setup();
      mockUseGetApplication.mockReturnValue({
        data: deviceGrantApplication(),
        isLoading: false,
        isError: false,
        error: null,
        refetch: vi.fn().mockResolvedValue({data: deviceGrantApplication()}),
      } as unknown as UseQueryResult<Application>);
      vi.mocked(useGetFlows).mockReturnValue({
        data: {flows: [{id: 'default-device-flow', name: 'Default Device Grant', handle: 'default-device-grant-flow'}]},
        isLoading: false,
      } as unknown as ReturnType<typeof useGetFlows>);

      renderComponent();

      const saveButton = await screen.findByRole('button', {name: 'Save Changes'});
      await user.click(saveButton);
      await waitFor(() => expect(mockUpdateApplicationMutateAsync).toHaveBeenCalled());
      const updateRequest = mockUpdateApplicationMutateAsync.mock.calls.at(-1)?.[0] as {data: Application} | undefined;
      expect(updateRequest?.data.deviceGrantFlowId).toBe('default-device-flow');
    });

    it('blocks saving when Device Grant is enabled but no flow is available', async () => {
      const user = userEvent.setup();
      mockUseGetApplication.mockReturnValue({
        data: deviceGrantApplication(),
        isLoading: false,
        isError: false,
        error: null,
      } as UseQueryResult<Application>);

      renderComponent();
      await user.click(screen.getByRole('tab', {name: 'Flows'}));
      await user.click(await screen.findByTestId('change-flow-draft'));

      expect(screen.getByText('Select a Device Grant flow in the Flows tab before saving.')).toBeInTheDocument();
      expect(screen.getByRole('button', {name: 'Save Changes'})).toBeDisabled();
    });

    it('asks the user to wait while the Device Grant flow list is loading', async () => {
      const user = userEvent.setup();
      mockUseGetApplication.mockReturnValue({
        data: deviceGrantApplication(),
        isLoading: false,
        isError: false,
        error: null,
      } as UseQueryResult<Application>);
      vi.mocked(useGetFlows).mockReturnValue({data: undefined, isLoading: true} as ReturnType<typeof useGetFlows>);

      renderComponent();
      await user.click(screen.getByRole('tab', {name: 'Flows'}));
      await user.click(await screen.findByTestId('change-flow-draft'));

      expect(
        screen.getByText('The default Device Grant flow is loading. Please wait before saving.'),
      ).toBeInTheDocument();
      expect(screen.getByRole('button', {name: 'Save Changes'})).toBeDisabled();
    });
  });

  describe('Loading State', () => {
    it('should display loading state while fetching application', () => {
      mockUseGetApplication.mockReturnValue({
        data: undefined,
        isLoading: true,
        isError: false,
        error: null,
      } as UseQueryResult<Application>);

      renderComponent();

      // When loading, the component shows a loading indicator
      expect(screen.getByTestId('page-loading-animation')).toBeInTheDocument();
    });
  });

  describe('Error State', () => {
    it('should display error state when application is not found', () => {
      mockUseGetApplication.mockReturnValue({
        data: undefined,
        isLoading: false,
        isError: true,
        error: new Error('Not found'),
      } as unknown as UseQueryResult<Application>);

      renderComponent();

      // Check for error UI elements
      expect(screen.getByRole('button', {name: /back to applications/i})).toBeInTheDocument();
    });

    it('should display back button in error state', () => {
      mockUseGetApplication.mockReturnValue({
        data: undefined,
        isLoading: false,
        isError: true,
        error: new Error('Not found'),
      } as unknown as UseQueryResult<Application>);

      renderComponent();

      expect(screen.getByRole('button', {name: /back to applications/i})).toBeInTheDocument();
    });

    it('should navigate back when back button is clicked in error state', () => {
      mockUseGetApplication.mockReturnValue({
        data: undefined,
        isLoading: false,
        isError: true,
        error: new Error('Not found'),
      } as unknown as UseQueryResult<Application>);

      renderComponent();

      fireEvent.click(screen.getByRole('button', {name: /back to applications/i}));

      // Button should still be present after click (navigation is async)
      expect(screen.getByRole('button', {name: /back to applications/i})).toBeInTheDocument();
    });
  });

  describe('Successful Load', () => {
    it('should render application details correctly', () => {
      renderComponent();

      expect(screen.getByText('Test Application')).toBeInTheDocument();
      expect(screen.getByText('Test application description')).toBeInTheDocument();
    });

    it('should display application logo', () => {
      renderComponent();

      const logo = screen.getByRole('img');
      expect(logo).toHaveAttribute('src', 'https://example.com/logo.png');
    });

    it('should display template chip when template metadata is available', () => {
      renderComponent();

      expect(screen.getByText('React')).toBeInTheDocument();
    });

    it('should display back button', () => {
      renderComponent();

      expect(screen.getByRole('button', {name: /back to applications/i})).toBeInTheDocument();
    });

    it('should handle empty description', () => {
      mockUseGetApplication.mockReturnValue({
        data: {...mockApplication, description: undefined},
        isLoading: false,
        isError: false,
        error: null,
      } as UseQueryResult<Application>);

      renderComponent();

      expect(screen.getByText('No description provided')).toBeInTheDocument();
    });
  });

  describe('Access status', () => {
    const refetch = vi.fn().mockResolvedValue({});
    const renderApplication = (application: Partial<Application>): void => {
      mockUseGetApplication.mockReturnValue({
        data: {...mockApplication, ...application},
        isLoading: false,
        isError: false,
        error: null,
        refetch,
      } as unknown as UseQueryResult<Application>);

      renderComponent();
    };

    it('shows the suspension banner for a suspended application', () => {
      renderApplication({status: {value: 'SUSPENDED'}});

      expect(screen.getByRole('status')).toHaveTextContent('Suspended');
      expect(screen.getByRole('status')).toHaveTextContent('The application is suspended');
    });

    it('shows no banner for an active application', () => {
      renderApplication({});

      expect(screen.queryByRole('status')).not.toBeInTheDocument();
    });

    it('offers the lifecycle action on a writable application', () => {
      renderApplication({});

      expect(screen.getByTestId('account-status-action')).toBeInTheDocument();
    });

    // The lifecycle flows change only runtime state, which a declared record keeps too.
    it('offers the lifecycle action on a read-only application', () => {
      renderApplication({isReadOnly: true});

      expect(screen.getByTestId('account-status-action')).toBeInTheDocument();
    });

    it('shows the banner below the read-only notice and above the header', () => {
      renderApplication({isReadOnly: true, status: {value: 'SUSPENDED'}});

      const notice = screen.getByText('This resource is read-only and cannot be modified.');
      const banner = screen.getByRole('status');
      expect(banner).toHaveTextContent('Suspended');
      expect(notice.compareDocumentPosition(banner) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
      expect(
        banner.compareDocumentPosition(screen.getByTestId('account-status-action')) & Node.DOCUMENT_POSITION_FOLLOWING,
      ).toBeTruthy();
    });

    it('hands the applications list query to the lifecycle action', () => {
      renderApplication({});

      expect(screen.getByTestId('account-status-action')).toHaveAttribute('data-list-query-key', '["applications"]');
    });

    it("hides the lifecycle action on the Console's own client", () => {
      const [oauth2] = mockApplication.inboundAuthConfig ?? [];
      renderApplication({
        inboundAuthConfig: [{...oauth2, config: {...oauth2.config, clientId: 'console'}}],
      } as Partial<Application>);

      expect(screen.queryByTestId('account-status-action')).not.toBeInTheDocument();
    });

    it('refetches the application after a lifecycle operation', async () => {
      const user = userEvent.setup();
      renderApplication({});

      await user.click(screen.getByTestId('account-status-action'));

      expect(refetch).toHaveBeenCalled();
    });

    it('keeps a suspended application editable', async () => {
      const user = userEvent.setup();
      renderApplication({status: {value: 'SUSPENDED'}});

      await editInlineField(user, 'Test Application', 'Updated Application');

      expect(await screen.findByRole('button', {name: /save changes/i})).toBeEnabled();
    });
  });

  describe('Tab Navigation', () => {
    it('shows the sessions that joined the application on the Sessions tab', async () => {
      mockUseGetApplication.mockReturnValue({
        data: mockApplication,
        isLoading: false,
        isError: false,
        error: null,
      } as UseQueryResult<Application>);

      const user = userEvent.setup();
      renderComponent({renderSessions});

      await user.click(screen.getByRole('tab', {name: 'Sessions'}));
      expect(screen.getByTestId('sessions-panel')).toHaveTextContent('app-sessions:test-app-id');
    });

    it('omits the Sessions tab when the host app renders no sessions', () => {
      mockUseGetApplication.mockReturnValue({
        data: mockApplication,
        isLoading: false,
        isError: false,
        error: null,
      } as UseQueryResult<Application>);

      renderComponent();

      expect(screen.queryByRole('tab', {name: 'Sessions'})).not.toBeInTheDocument();
    });

    it('should show the metadata document instead of credentials for a Client ID Metadata Document client', async () => {
      mockUseGetApplication.mockReturnValue({
        data: {
          ...mockApplication,
          template: 'cimd',
          inboundAuthConfig: [
            {
              type: 'oauth2',
              config: {
                clientId: 'https://vscode.dev/oauth/client-metadata.json',
                clientIdMetadataDocument: true,
                grantTypes: ['authorization_code'],
                responseTypes: ['code'],
                redirectUris: ['http://127.0.0.1/callback'],
                pkceRequired: true,
                publicClient: true,
                tokenEndpointAuthMethod: 'none',
              },
            },
          ],
        },
        isLoading: false,
        isError: false,
        error: null,
      } as UseQueryResult<Application>);

      const user = userEvent.setup();
      renderComponent();

      expect(screen.queryByRole('tab', {name: /credentials/i})).not.toBeInTheDocument();
      await user.click(screen.getByRole('tab', {name: /metadata document/i}));
      expect(screen.getByTestId('cimd-document-section')).toBeInTheDocument();
    });

    it('should render all tabs without integration guides', () => {
      renderComponent();

      expect(screen.getByRole('tab', {name: /^access$/i})).toBeInTheDocument();
      expect(screen.getByRole('tab', {name: /credentials/i})).toBeInTheDocument();
      expect(screen.getByRole('tab', {name: /flows/i})).toBeInTheDocument();
      expect(screen.getByRole('tab', {name: /customization/i})).toBeInTheDocument();
      expect(screen.getByRole('tab', {name: /token/i})).toBeInTheDocument();
      expect(screen.getByRole('tab', {name: /advanced/i})).toBeInTheDocument();
    });

    it('should render overview tab when integration guides are available', () => {
      mockGetIntegrationGuidesForTemplate.mockReturnValue(['react-vite']);

      renderComponent();

      expect(screen.getByRole('tab', {name: 'Overview'})).toBeInTheDocument();
    });

    it('should display the overview tab by default even when there are no integration guides', () => {
      // Mock returns null by default (no integration guides) — the Overview tab still shows,
      // since it also surfaces application identifiers and endpoints regardless of guides.
      renderComponent();

      const overviewTab = screen.getByRole('tab', {name: 'Overview'});
      expect(overviewTab).toHaveAttribute('aria-selected', 'true');
    });

    it('should display overview tab by default when integration guides are available', async () => {
      mockGetIntegrationGuidesForTemplate.mockReturnValue(['react-vite']);

      renderComponent();

      await waitFor(() => {
        expect(screen.getByTestId('integration-guides')).toBeInTheDocument();
      });
    });

    it('should switch to access tab when clicked', async () => {
      const user = userEvent.setup();
      renderComponent();

      const accessTab = screen.getByRole('tab', {name: /^access$/i});
      await user.click(accessTab);

      await waitFor(() => {
        expect(screen.getByTestId('edit-access-settings')).toBeInTheDocument();
      });
    });

    it('should switch to credentials tab when clicked', async () => {
      const user = userEvent.setup();
      renderComponent();

      const credentialsTab = screen.getByRole('tab', {name: /credentials/i});
      await user.click(credentialsTab);

      await waitFor(() => {
        expect(screen.getByTestId('edit-credentials-settings')).toBeInTheDocument();
      });
    });

    it('should switch to flows tab when clicked', async () => {
      const user = userEvent.setup();
      renderComponent();

      const flowsTab = screen.getByRole('tab', {name: /flows/i});
      await user.click(flowsTab);

      await waitFor(() => {
        expect(screen.getByTestId('edit-flows-settings')).toBeInTheDocument();
      });
    });

    it('should switch to customization tab when clicked', async () => {
      const user = userEvent.setup();
      renderComponent();

      const customizationTab = screen.getByRole('tab', {name: /customization/i});
      await user.click(customizationTab);

      await waitFor(() => {
        expect(screen.getByTestId('edit-customization-settings')).toBeInTheDocument();
      });
    });

    it('should switch to token tab when clicked', async () => {
      const user = userEvent.setup();
      renderComponent();

      const tokenTab = screen.getByRole('tab', {name: /token/i});
      await user.click(tokenTab);

      await waitFor(() => {
        expect(screen.getByTestId('edit-token-settings')).toBeInTheDocument();
      });
    });

    it('should switch to advanced tab when clicked', async () => {
      const user = userEvent.setup();
      renderComponent();

      const advancedTab = screen.getByRole('tab', {name: /advanced/i});
      await user.click(advancedTab);

      await waitFor(() => {
        expect(screen.getByTestId('edit-advanced-settings')).toBeInTheDocument();
      });
    });

    it('should switch to flows tab when onGoToFlows is triggered from IntegrationGuides', async () => {
      const user = userEvent.setup();
      renderComponent();

      await user.click(screen.getByTestId('go-to-flows'));

      await waitFor(() => {
        expect(screen.getByTestId('edit-flows-settings')).toBeInTheDocument();
      });
    });

    it('should switch to customization tab when onGoToCustomization is triggered from IntegrationGuides', async () => {
      const user = userEvent.setup();
      renderComponent();

      await user.click(screen.getByTestId('go-to-customization'));

      await waitFor(() => {
        expect(screen.getByTestId('edit-customization-settings')).toBeInTheDocument();
      });
    });

    it('should not pass allowedGrantTypes to EditAdvancedSettings for non-mcp-client templates', async () => {
      const user = userEvent.setup();
      renderComponent();

      const advancedTab = screen.getByRole('tab', {name: /advanced/i});
      await user.click(advancedTab);

      await waitFor(() => {
        expect(screen.getByTestId('edit-advanced-settings')).toBeInTheDocument();
      });

      const lastCallProps = vi.mocked(EditAdvancedSettings).mock.calls.at(-1)?.[0];
      expect(lastCallProps?.allowedGrantTypes).toBeUndefined();
    });

    it('locks the Advanced tab and withholds delete for an application shared into the organization unit', async () => {
      const user = userEvent.setup();
      mockUseGetApplication.mockReturnValue({
        data: {...mockApplication, isOwnedByOU: false},
        isLoading: false,
        isError: false,
        error: null,
      } as UseQueryResult<Application>);
      renderComponent();

      await user.click(screen.getByRole('tab', {name: /advanced/i}));
      await waitFor(() => {
        expect(screen.getByTestId('edit-advanced-settings')).toBeInTheDocument();
      });

      const lastCallProps = vi.mocked(EditAdvancedSettings).mock.calls.at(-1)?.[0];
      expect(lastCallProps?.readOnly).toBe(true);
      expect(lastCallProps?.canDelete).toBe(false);
    });
  });

  describe('Inline Editing', () => {
    it('should enable name editing when edit icon is clicked', async () => {
      const user = userEvent.setup();
      renderComponent();

      const nameSection = screen.getByText('Test Application').closest('div');
      const editButton = nameSection?.querySelector('button');
      expect(editButton).toBeInTheDocument();

      await user.click(editButton!);

      const nameInput = screen.getByRole('textbox');
      expect(nameInput).toHaveValue('Test Application');
    });

    it('should save name changes on blur', async () => {
      const user = userEvent.setup();
      renderComponent();

      // Click edit button
      const nameSection = screen.getByText('Test Application').closest('div');
      const editButton = nameSection?.querySelector('button');
      await user.click(editButton!);

      // Change name
      const nameInput = screen.getByRole('textbox');
      await user.clear(nameInput);
      await user.type(nameInput, 'Updated Application');

      // Blur to save
      await user.tab();

      await waitFor(() => {
        expect(screen.getByText('Updated Application')).toBeInTheDocument();
      });
    });

    it('should save name changes on Enter key', async () => {
      const user = userEvent.setup();
      renderComponent();

      // Click edit button
      const nameSection = screen.getByText('Test Application').closest('div');
      const editButton = nameSection?.querySelector('button');
      await user.click(editButton!);

      // Change name and press Enter
      const nameInput = screen.getByRole('textbox');
      await user.clear(nameInput);
      await user.type(nameInput, 'Updated Application{Enter}');

      await waitFor(() => {
        expect(screen.getByText('Updated Application')).toBeInTheDocument();
      });
    });

    it('should cancel name editing on Escape key', async () => {
      const user = userEvent.setup();
      renderComponent();

      // Click edit button
      const nameSection = screen.getByText('Test Application').closest('div');
      const editButton = nameSection?.querySelector('button');
      await user.click(editButton!);

      // Change name and press Escape
      const nameInput = screen.getByRole('textbox');
      await user.clear(nameInput);
      await user.type(nameInput, 'Updated Application{Escape}');

      await waitFor(() => {
        expect(screen.getByText('Test Application')).toBeInTheDocument();
        expect(screen.queryByDisplayValue('Updated Application')).not.toBeInTheDocument();
      });
    });

    it('should enable description editing when edit icon is clicked', async () => {
      const user = userEvent.setup();
      renderComponent();

      const descriptionSection = screen.getByText('Test application description').closest('div');
      const editButton = descriptionSection?.querySelector('button');
      expect(editButton).toBeInTheDocument();

      await user.click(editButton!);

      const descriptionInput = screen.getByPlaceholderText('Add a description');
      expect(descriptionInput).toHaveValue('Test application description');
    });

    it('should save description changes on blur', async () => {
      const user = userEvent.setup();
      renderComponent();

      // Click edit button
      const descriptionSection = screen.getByText('Test application description').closest('div');
      const editButton = descriptionSection?.querySelector('button');
      await user.click(editButton!);

      // Change description
      const descriptionInput = screen.getByPlaceholderText('Add a description');
      await user.clear(descriptionInput);
      await user.type(descriptionInput, 'Updated description');

      // Blur to save
      fireEvent.blur(descriptionInput);

      await waitFor(() => {
        expect(screen.getByText('Updated description')).toBeInTheDocument();
      });
    });

    it('should save description changes on Ctrl+Enter', async () => {
      const user = userEvent.setup();
      renderComponent();

      // Click edit button
      const descriptionSection = screen.getByText('Test application description').closest('div');
      const editButton = descriptionSection?.querySelector('button');
      await user.click(editButton!);

      // Change description
      const descriptionInput = screen.getByPlaceholderText('Add a description');
      await user.clear(descriptionInput);
      await user.type(descriptionInput, 'Description via Ctrl+Enter');

      // Press Ctrl+Enter to save
      await user.keyboard('{Control>}{Enter}{/Control}');

      await waitFor(() => {
        expect(screen.getByText('Description via Ctrl+Enter')).toBeInTheDocument();
      });
    });

    it('should cancel description editing on Escape key', async () => {
      const user = userEvent.setup();
      renderComponent();

      // Click edit button
      const descriptionSection = screen.getByText('Test application description').closest('div');
      const editButton = descriptionSection?.querySelector('button');
      await user.click(editButton!);

      // Change description and press Escape
      const descriptionInput = screen.getByPlaceholderText('Add a description');
      await user.clear(descriptionInput);
      await user.type(descriptionInput, 'Changed description');
      await user.keyboard('{Escape}');

      await waitFor(() => {
        expect(screen.getByText('Test application description')).toBeInTheDocument();
        expect(screen.queryByDisplayValue('Changed description')).not.toBeInTheDocument();
      });
    });

    it('should not save empty name on blur', async () => {
      const user = userEvent.setup();
      renderComponent();

      // Click edit button
      const nameSection = screen.getByText('Test Application').closest('div');
      const editButton = nameSection?.querySelector('button');
      await user.click(editButton!);

      // Clear name
      const nameInput = screen.getByRole('textbox');
      await user.clear(nameInput);

      // Blur without entering text
      await user.tab();

      await waitFor(() => {
        expect(screen.getByText('Test Application')).toBeInTheDocument();
      });
    });
  });

  describe('Logo Update', () => {
    it('should render logo update modal', () => {
      renderComponent();

      // Modal should be in the DOM (hidden by default)
      expect(screen.getByTestId('emoji-picker')).toBeInTheDocument();
    });

    it('should open logo modal when avatar is clicked', async () => {
      const user = userEvent.setup();
      renderComponent();

      // Click on the avatar to open the modal
      const avatar = screen.getByRole('img');
      await user.click(avatar);

      await waitFor(() => {
        const modal = screen.getByTestId('emoji-picker');
        expect(modal).toHaveStyle({display: 'block'});
      });
    });

    it('should ask for confirmation before leaving through the back link when there are unsaved changes', async () => {
      const mockNavigate = vi.fn();
      vi.mocked(useNavigate).mockReturnValue(mockNavigate);
      const user = userEvent.setup();
      renderComponent();

      await user.click(screen.getByRole('img'));
      await user.click(within(screen.getByTestId('emoji-picker')).getByRole('button', {name: /select icon/i}));
      await waitFor(() => {
        expect(screen.getByText('You have unsaved changes')).toBeInTheDocument();
      });

      await user.click(screen.getByRole('link', {name: /Back to Applications/i}));

      expect(await screen.findByTestId('discard-changes-dialog')).toBeInTheDocument();
      expect(mockNavigate).not.toHaveBeenCalled();

      await user.click(screen.getByTestId('discard-changes-confirm-button'));

      await waitFor(() => {
        expect(mockNavigate).toHaveBeenCalledWith('/applications');
      });
    });

    it('should let a modified click on the back link through without the discard dialog', async () => {
      const user = userEvent.setup();
      renderComponent();

      await user.click(screen.getByRole('img'));
      await user.click(within(screen.getByTestId('emoji-picker')).getByRole('button', {name: /select icon/i}));
      await waitFor(() => {
        expect(screen.getByText('You have unsaved changes')).toBeInTheDocument();
      });

      const link = screen.getByRole('link', {name: /Back to Applications/i});
      link.addEventListener('click', (event) => event.preventDefault());
      fireEvent.click(link, {ctrlKey: true});

      expect(screen.queryByTestId('discard-changes-dialog')).not.toBeInTheDocument();
    });

    it('should keep Save disabled for a malformed redirect URI after leaving the Advanced tab', async () => {
      const user = userEvent.setup();
      renderComponent();

      await user.click(screen.getByRole('tab', {name: /advanced/i}));
      await user.click(await screen.findByTestId('type-malformed-redirect-uri'));
      expect(screen.getByRole('button', {name: 'Save Changes'})).toBeDisabled();

      await user.click(screen.getByRole('tab', {name: 'Overview'}));
      await waitFor(() => {
        expect(screen.queryByTestId('edit-advanced-settings')).not.toBeInTheDocument();
      });

      expect(screen.getByRole('button', {name: 'Save Changes'})).toBeDisabled();
    });

    it('should not save a malformed redirect URI draft from the logo dialog', async () => {
      const user = userEvent.setup();
      renderComponent();

      await user.click(screen.getByRole('tab', {name: /advanced/i}));
      await user.click(await screen.findByTestId('type-malformed-redirect-uri'));
      fireEvent.click(
        within(screen.getByTestId('emoji-picker')).getByRole('button', {name: /save logo/i, hidden: true}),
      );

      expect(mockUpdateApplicationMutateAsync).not.toHaveBeenCalled();
      expect(within(screen.getByTestId('emoji-picker')).getByRole('alert', {hidden: true})).toHaveTextContent(
        'A redirect URI is not valid.',
      );
    });

    it('should clear the logo dialog error once the redirect URI draft changes', async () => {
      const user = userEvent.setup();
      renderComponent();

      await user.click(screen.getByRole('tab', {name: /advanced/i}));
      await user.click(await screen.findByTestId('type-malformed-redirect-uri'));
      fireEvent.click(
        within(screen.getByTestId('emoji-picker')).getByRole('button', {name: /save logo/i, hidden: true}),
      );
      expect(within(screen.getByTestId('emoji-picker')).getByRole('alert', {hidden: true})).toBeInTheDocument();

      await user.click(screen.getByTestId('type-malformed-redirect-uri'));

      expect(within(screen.getByTestId('emoji-picker')).queryByRole('alert', {hidden: true})).not.toBeInTheDocument();
    });

    it('should name the malformed redirect URI in the save bar after leaving the Advanced tab', async () => {
      const user = userEvent.setup();
      renderComponent();

      await user.click(screen.getByRole('tab', {name: /advanced/i}));
      await user.click(await screen.findByTestId('type-malformed-redirect-uri'));
      await user.click(screen.getByRole('tab', {name: 'Overview'}));

      expect(
        within(screen.getByTestId('unsaved-changes-bar')).getByText('A redirect URI is not valid.'),
      ).toBeInTheDocument();
    });

    it('should not show the discard dialog on the back link when there are no unsaved changes', async () => {
      const user = userEvent.setup();
      renderComponent();

      await user.click(screen.getByRole('link', {name: /Back to Applications/i}));

      expect(screen.queryByTestId('discard-changes-dialog')).not.toBeInTheDocument();
    });

    it('should update logo and close modal when logo is updated', async () => {
      const user = userEvent.setup();
      renderComponent();

      // Open the modal
      const avatar = screen.getByRole('img');
      await user.click(avatar);

      // Click update logo button in modal
      const modal = screen.getByTestId('emoji-picker');
      const selectIconButton = within(modal).getByRole('button', {name: /select icon/i});
      await user.click(selectIconButton);

      await waitFor(() => {
        // Should show unsaved changes since logo was updated
        expect(screen.getByText('You have unsaved changes')).toBeInTheDocument();
      });

      // Modal should be closed
      await waitFor(() => {
        const closedModal = screen.getByTestId('emoji-picker');
        expect(closedModal).toHaveStyle({display: 'none'});
      });
    });

    it('should close logo modal when close button is clicked', async () => {
      const user = userEvent.setup();
      renderComponent();

      // Open the modal
      const avatar = screen.getByRole('img');
      await user.click(avatar);

      // Click close button
      const closeButton = screen.getByRole('button', {name: /close/i});
      await user.click(closeButton);

      await waitFor(() => {
        const modal = screen.getByTestId('emoji-picker');
        expect(modal).toHaveStyle({display: 'none'});
      });
    });
  });

  describe('Save Functionality', () => {
    it('should show floating action bar when changes are made', async () => {
      const user = userEvent.setup();
      renderComponent();

      // Make a change to name
      const nameSection = screen.getByText('Test Application').closest('div');
      const editButton = nameSection?.querySelector('button');
      await user.click(editButton!);

      const nameInput = screen.getByRole('textbox');
      await user.clear(nameInput);
      await user.type(nameInput, 'Updated Application{Enter}');

      await waitFor(() => {
        expect(screen.getByText('You have unsaved changes')).toBeInTheDocument();
      });
    });

    it('keeps save enabled for a user-facing client with a redirect URI but no allowed user types', async () => {
      const user = userEvent.setup();
      mockUseGetApplication.mockReturnValue({
        data: {...mockApplication, allowedUserTypes: []},
        isLoading: false,
        isError: false,
        error: null,
      } as unknown as UseQueryResult<Application>);
      renderComponent();

      const nameSection = screen.getByText('Test Application').closest('div');
      const editButton = nameSection?.querySelector('button');
      await user.click(editButton!);
      const nameInput = screen.getByRole('textbox');
      await user.clear(nameInput);
      await user.type(nameInput, 'Updated Application{Enter}');

      await waitFor(() => {
        expect(screen.getByRole('button', {name: /save changes/i})).toBeEnabled();
      });
    });

    it('offers the name and description edits when the admin may update applications', () => {
      renderComponent();

      expect(screen.getByRole('button', {name: 'Edit application name'})).toBeInTheDocument();
      expect(screen.getByRole('button', {name: 'Edit description'})).toBeInTheDocument();
    });

    it('offers no name edit when the admin may not update applications', () => {
      render(
        <CapabilitiesProvider capabilities={viewOnly}>
          <ApplicationEditPage />
        </CapabilitiesProvider>,
      );

      expect(screen.queryByRole('button', {name: 'Edit application name'})).not.toBeInTheDocument();
      expect(screen.queryByRole('button', {name: 'Edit description'})).not.toBeInTheDocument();
      expect(screen.queryByRole('button', {name: /save changes/i})).not.toBeInTheDocument();
    });

    it('disables save with a named issue when authorization_code has no redirect URI', async () => {
      const user = userEvent.setup();
      mockUseGetApplication.mockReturnValue({
        data: {
          ...mockApplication,
          inboundAuthConfig: [
            {type: 'oauth2', config: {grantTypes: ['authorization_code'], responseTypes: ['code'], redirectUris: []}},
          ],
        },
        isLoading: false,
        isError: false,
        error: null,
      } as unknown as UseQueryResult<Application>);
      renderComponent();

      const nameSection = screen.getByText('Test Application').closest('div');
      const editButton = nameSection?.querySelector('button');
      await user.click(editButton!);
      const nameInput = screen.getByRole('textbox');
      await user.clear(nameInput);
      await user.type(nameInput, 'Updated Application{Enter}');

      await waitFor(() => {
        expect(screen.getByText(/A redirect URI is required\./)).toBeInTheDocument();
      });
      expect(screen.getByRole('button', {name: /save changes/i})).toBeDisabled();
    });

    it('disables save with a named issue when the stored back-channel logout URI is http on a public client', async () => {
      const user = userEvent.setup();
      mockUseGetApplication.mockReturnValue({
        data: {
          ...mockApplication,
          inboundAuthConfig: [
            {
              type: 'oauth2',
              config: {
                grantTypes: ['authorization_code'],
                responseTypes: ['code'],
                redirectUris: ['https://app.example.com/cb'],
                publicClient: true,
                backchannelLogoutUri: 'http://app.example.com/bcl',
              },
            },
          ],
        },
        isLoading: false,
        isError: false,
        error: null,
      } as unknown as UseQueryResult<Application>);
      renderComponent();

      const nameSection = screen.getByText('Test Application').closest('div');
      const editButton = nameSection?.querySelector('button');
      await user.click(editButton!);
      const nameInput = screen.getByRole('textbox');
      await user.clear(nameInput);
      await user.type(nameInput, 'Updated Application{Enter}');

      // The Advanced tab is not mounted, so this comes from the page's own check of the stored value.
      await waitFor(() => {
        expect(screen.getByText(/The back-channel logout URI is not valid\./)).toBeInTheDocument();
      });
      expect(screen.getByRole('button', {name: /save changes/i})).toBeDisabled();
    });

    it('disables save with a named issue when a stored public client holds the CIBA grant', async () => {
      const user = userEvent.setup();
      mockUseGetApplication.mockReturnValue({
        data: {
          ...mockApplication,
          cibaFlowId: 'ciba-flow-1',
          inboundAuthConfig: [
            {
              type: 'oauth2',
              config: {
                grantTypes: ['authorization_code', 'urn:openid:params:grant-type:ciba'],
                responseTypes: ['code'],
                redirectUris: ['https://app.example.com/cb'],
                publicClient: true,
              },
            },
          ],
        },
        isLoading: false,
        isError: false,
        error: null,
      } as unknown as UseQueryResult<Application>);
      renderComponent();

      const nameSection = screen.getByText('Test Application').closest('div');
      const editButton = nameSection?.querySelector('button');
      await user.click(editButton!);
      const nameInput = screen.getByRole('textbox');
      await user.clear(nameInput);
      await user.type(nameInput, 'Updated Application{Enter}');

      await waitFor(() => {
        expect(screen.getByText(/A public client cannot use the CIBA grant\./)).toBeInTheDocument();
      });
      expect(screen.getByRole('button', {name: /save changes/i})).toBeDisabled();
    });

    const renameApplication = async (user: ReturnType<typeof userEvent.setup>) => {
      const nameSection = screen.getByText('Test Application').closest('div');
      const editButton = nameSection?.querySelector('button');
      await user.click(editButton!);
      const nameInput = screen.getByRole('textbox');
      await user.clear(nameInput);
      await user.type(nameInput, 'Updated Application{Enter}');
    };

    const cibaApplication = (extra: Record<string, unknown> = {}) =>
      ({
        data: {
          ...mockApplication,
          ...extra,
          inboundAuthConfig: [
            {
              type: 'oauth2',
              config: {
                grantTypes: ['authorization_code', 'urn:openid:params:grant-type:ciba'],
                responseTypes: ['code'],
                redirectUris: ['https://app.example.com/cb'],
                publicClient: false,
                tokenEndpointAuthMethod: 'client_secret_basic',
              },
            },
          ],
        },
        isLoading: false,
        isError: false,
        error: null,
      }) as unknown as UseQueryResult<Application>;

    it('blocks save and points to the Flows tab when the CIBA grant has no CIBA flow', async () => {
      const user = userEvent.setup();
      mockUseGetApplication.mockReturnValue(cibaApplication());
      renderComponent();

      await renameApplication(user);

      await waitFor(() => {
        expect(screen.getByText('Select a CIBA flow in the Flows tab before saving.')).toBeInTheDocument();
      });
      expect(screen.getByRole('button', {name: /save changes/i})).toBeDisabled();
    });

    it('lets the change be saved once a CIBA flow is selected', async () => {
      const user = userEvent.setup();
      mockUseGetApplication.mockReturnValue(cibaApplication({cibaFlowId: 'ciba-flow-1'}));
      renderComponent();

      await renameApplication(user);

      await waitFor(() => {
        expect(screen.getByRole('button', {name: /save changes/i})).toBeEnabled();
      });
      expect(screen.queryByText('Select a CIBA flow in the Flows tab before saving.')).not.toBeInTheDocument();
    });

    it('freezes the flows tab when no user-facing grant is granted', async () => {
      const user = userEvent.setup();
      mockUseGetApplication.mockReturnValue({
        data: {
          ...mockApplication,
          inboundAuthConfig: [{type: 'oauth2', config: {grantTypes: ['client_credentials'], responseTypes: []}}],
        },
        isLoading: false,
        isError: false,
        error: null,
      } as unknown as UseQueryResult<Application>);
      renderComponent();

      await user.click(screen.getByRole('tab', {name: /flows/i}));

      expect(
        screen.getByText(
          'These settings apply only to user-facing flows. Enable a user-facing grant (e.g. authorization code) in the Advanced tab to configure them.',
        ),
      ).toBeInTheDocument();
    });

    it('should display reset and save buttons in action bar', async () => {
      const user = userEvent.setup();
      renderComponent();

      // Make a change
      const nameSection = screen.getByText('Test Application').closest('div');
      const editButton = nameSection?.querySelector('button');
      await user.click(editButton!);

      const nameInput = screen.getByRole('textbox');
      await user.clear(nameInput);
      await user.type(nameInput, 'Updated Application{Enter}');

      await waitFor(() => {
        expect(screen.getByRole('button', {name: /reset/i})).toBeInTheDocument();
        expect(screen.getByRole('button', {name: /save changes/i})).toBeInTheDocument();
      });
    });

    it('should hide the action bar when a field is manually retyped back to its original value', async () => {
      const user = userEvent.setup();
      renderComponent();

      await editInlineField(user, 'Test Application', 'Updated Application');

      await waitFor(() => {
        expect(screen.getByText('You have unsaved changes')).toBeInTheDocument();
      });

      // Retype the exact original value
      await editInlineField(user, 'Updated Application', 'Test Application');

      await waitFor(() => {
        expect(screen.queryByText('You have unsaved changes')).not.toBeInTheDocument();
      });
    });

    it('should discard a rename that exceeds the maximum length', async () => {
      const user = userEvent.setup();
      renderComponent();

      const section = screen.getByText('Test Application').closest('div');
      await user.click(section!.querySelector('button')!);
      const input = screen.getByRole('textbox');
      fireEvent.change(input, {target: {value: 'a'.repeat(ApplicationConstants.NAME_MAX_LENGTH + 1)}});
      fireEvent.keyDown(input, {key: 'Enter'});

      await waitFor(() => {
        expect(screen.getByText('Test Application')).toBeInTheDocument();
      });
      expect(screen.queryByText('You have unsaved changes')).not.toBeInTheDocument();
    });

    it('should keep the action bar visible if only one of two edited fields is reverted', async () => {
      const user = userEvent.setup();
      renderComponent();

      // Edit name
      await editInlineField(user, 'Test Application', 'Updated Application');

      // Edit description
      await editInlineField(user, 'Test application description', 'Updated description');

      await waitFor(() => {
        expect(screen.getByText('You have unsaved changes')).toBeInTheDocument();
      });

      // Revert only the name
      await editInlineField(user, 'Updated Application', 'Test Application');

      // Description is still changed, so the bar must stay visible
      await waitFor(() => {
        expect(screen.getByText('You have unsaved changes')).toBeInTheDocument();
      });
    });

    it('should reset changes when reset button is clicked', async () => {
      const user = userEvent.setup();
      renderComponent();

      // Make a change
      const nameSection = screen.getByText('Test Application').closest('div');
      const editButton = nameSection?.querySelector('button');
      await user.click(editButton!);

      const nameInput = screen.getByRole('textbox');
      await user.clear(nameInput);
      await user.type(nameInput, 'Updated Application{Enter}');

      // Click reset
      await waitFor(() => {
        expect(screen.getByRole('button', {name: /reset/i})).toBeInTheDocument();
      });

      const resetButton = screen.getByRole('button', {name: /reset/i});
      await user.click(resetButton);

      await waitFor(() => {
        expect(screen.queryByText('You have unsaved changes')).not.toBeInTheDocument();
      });
    });

    it('should bump sectionResetKey passed to EditAccessSettings when reset is clicked', async () => {
      const user = userEvent.setup();
      renderComponent();

      // EditAccessSettings only mounts once its TabPanel is active
      await mountSectionTab(user, 'Access', 'edit-access-settings');

      const {initialKey, keyAfterReset} = await editFieldAndResetSection(
        user,
        EditAccessSettings,
        'Test Application',
        'Updated Application',
      );
      expect(keyAfterReset).toBe((initialKey ?? 0) + 1);
    });

    it('should bump sectionResetKey passed to EditCustomizationSettings when reset is clicked', async () => {
      const user = userEvent.setup();
      renderComponent();

      // EditCustomizationSettings only mounts once its TabPanel is active
      await mountSectionTab(user, 'Customization', 'edit-customization-settings');

      const {initialKey, keyAfterReset} = await editFieldAndResetSection(
        user,
        EditCustomizationSettings,
        'Test Application',
        'Updated Application',
      );
      expect(keyAfterReset).toBe((initialKey ?? 0) + 1);
    });

    it('should bump sectionResetKey passed to EditTokenSettingsTabs when reset is clicked', async () => {
      const user = userEvent.setup();
      renderComponent();

      // EditTokenSettingsTabs only mounts once its TabPanel is active
      await mountSectionTab(user, 'Token', 'edit-token-settings');

      const {initialKey, keyAfterReset} = await editFieldAndResetSection(
        user,
        EditTokenSettingsTabs,
        'Test Application',
        'Updated Application',
      );
      expect(keyAfterReset).toBe((initialKey ?? 0) + 1);
    });

    it('should save changes when save button is clicked', async () => {
      const user = userEvent.setup();
      const mockMutateAsync = vi.fn().mockResolvedValue(mockApplication);

      mockUseUpdateApplication.mockReturnValue({
        mutate: mockUpdateApplicationMutate,
        mutateAsync: mockMutateAsync,
        isPending: false,
        isError: false,
        error: null,
        reset: vi.fn(),
      } as unknown as UseMutationResult<Application, Error, Partial<Application>>);

      renderComponent();

      // Make a change
      const nameSection = screen.getByText('Test Application').closest('div');
      const editButton = nameSection?.querySelector('button');
      await user.click(editButton!);

      const nameInput = screen.getByRole('textbox');
      await user.clear(nameInput);
      await user.type(nameInput, 'Updated Application{Enter}');

      // Click save
      await waitFor(() => {
        expect(screen.getByRole('button', {name: /save changes/i})).toBeInTheDocument();
      });

      const saveButton = screen.getByRole('button', {name: /save changes/i});
      await user.click(saveButton);

      await waitFor(() => {
        expect(mockMutateAsync).toHaveBeenCalled();
        const callArgs = mockMutateAsync.mock.calls[0][0] as {applicationId: string; data: Partial<Application>};
        expect(callArgs).toHaveProperty('applicationId', 'test-app-id');
        expect(callArgs).toHaveProperty('data');
        expect(callArgs.data).toHaveProperty('name', 'Updated Application');
      });
    });

    it('should bump sectionResetKey passed to EditAccessSettings when save succeeds', async () => {
      const user = userEvent.setup();
      mockUseUpdateApplication.mockReturnValue({
        mutate: mockUpdateApplicationMutate,
        mutateAsync: vi.fn().mockResolvedValue(mockApplication),
        isPending: false,
        isError: false,
        error: null,
        reset: vi.fn(),
      } as unknown as UseMutationResult<Application, Error, Partial<Application>>);

      // The bump only fires after refetch() resolves
      mockUseGetApplication.mockReturnValue({
        data: mockApplication,
        isLoading: false,
        isError: false,
        error: null,
        refetch: vi.fn().mockResolvedValue({data: mockApplication}),
      } as unknown as UseQueryResult<Application>);

      renderComponent();

      // EditAccessSettings only mounts once its TabPanel is active
      await mountSectionTab(user, 'Access', 'edit-access-settings');

      const initialKey = vi.mocked(EditAccessSettings).mock.calls.at(-1)?.[0].sectionResetKey;

      await editInlineField(user, 'Test Application', 'Updated Application');

      await waitFor(() => {
        expect(screen.getByRole('button', {name: /save changes/i})).toBeInTheDocument();
      });

      await user.click(screen.getByRole('button', {name: /save changes/i}));

      await waitFor(() => {
        const keyAfterSave = vi.mocked(EditAccessSettings).mock.calls.at(-1)?.[0].sectionResetKey;
        expect(keyAfterSave).toBe((initialKey ?? 0) + 1);
      });
    });

    it('should disable save button while saving', async () => {
      const user = userEvent.setup();

      mockUseUpdateApplication.mockReturnValue({
        mutate: mockUpdateApplicationMutate,
        mutateAsync: vi.fn().mockResolvedValue(mockApplication),
        isPending: true,
        isError: false,
        error: null,
        reset: vi.fn(),
      } as unknown as UseMutationResult<Application, Error, Partial<Application>>);

      renderComponent();

      // Make a change first to show the action bar
      const nameSection = screen.getByText('Test Application').closest('div');
      const editButton = nameSection?.querySelector('button');
      await user.click(editButton!);

      const nameInput = screen.getByRole('textbox');
      await user.clear(nameInput);
      await user.type(nameInput, 'Updated Application{Enter}');

      await waitFor(() => {
        const saveButton = screen.getByRole('button', {name: /saving/i});
        expect(saveButton).toBeDisabled();
      });
    });

    it('should navigate back when onDeleteSuccess is triggered from EditAdvancedSettings', async () => {
      const mockNavigate = vi.fn();
      const {useNavigate} = await import('react-router');
      (useNavigate as ReturnType<typeof vi.fn>).mockReturnValue(mockNavigate);

      const user = userEvent.setup();
      renderComponent();

      const advancedTab = screen.getByRole('tab', {name: /advanced/i});
      await user.click(advancedTab);

      await waitFor(() => {
        expect(screen.getByTestId('edit-advanced-settings')).toBeInTheDocument();
      });

      await user.click(screen.getByTestId('trigger-delete-success'));

      await waitFor(() => {
        expect(mockNavigate).toHaveBeenCalled();
      });

      // Restore the default mock
      (useNavigate as ReturnType<typeof vi.fn>).mockReturnValue(vi.fn());
    });

    it('should hide action bar after successful save', async () => {
      const user = userEvent.setup();
      const mockMutateAsync = vi.fn().mockResolvedValue({...mockApplication, name: 'Updated Application'});

      mockUseUpdateApplication.mockReturnValue({
        mutate: mockUpdateApplicationMutate,
        mutateAsync: mockMutateAsync,
        isPending: false,
        isError: false,
        error: null,
        reset: vi.fn(),
      } as unknown as UseMutationResult<Application, Error, Partial<Application>>);

      renderComponent();

      // Make a change
      const nameSection = screen.getByText('Test Application').closest('div');
      const editButton = nameSection?.querySelector('button');
      await user.click(editButton!);

      const nameInput = screen.getByRole('textbox');
      await user.clear(nameInput);
      await user.type(nameInput, 'Updated Application{Enter}');

      // Wait for action bar to appear
      await waitFor(() => {
        expect(screen.getByRole('button', {name: /save changes/i})).toBeInTheDocument();
      });

      // Click save
      const saveButton = screen.getByRole('button', {name: /save changes/i});
      await user.click(saveButton);

      await waitFor(
        () => {
          expect(screen.queryByText('You have unsaved changes')).not.toBeInTheDocument();
        },
        {timeout: 10000},
      );
    });
  });

  describe('Accessibility', () => {
    it('should have proper ARIA labels for tabs', () => {
      renderComponent();

      const accessTab = screen.getByRole('tab', {name: /^access$/i});
      expect(accessTab).toHaveAttribute('id');
      expect(accessTab).toHaveAttribute('aria-controls');
    });

    it('should show editable input during inline editing', async () => {
      const user = userEvent.setup();
      renderComponent();

      const nameSection = screen.getByText('Test Application').closest('div');
      const editButton = nameSection?.querySelector('button');
      await user.click(editButton!);

      expect(screen.getByRole('textbox')).toBeInTheDocument();
    });
  });

  describe('Application Not Found', () => {
    it('should display warning when application is null', () => {
      mockUseGetApplication.mockReturnValue({
        data: null,
        isLoading: false,
        isError: false,
        error: null,
      } as unknown as UseQueryResult<Application>);

      renderComponent();

      expect(screen.getByText('applications:edit.page.notFound')).toBeInTheDocument();
      expect(screen.getByRole('button', {name: /back to applications/i})).toBeInTheDocument();
    });

    it('should navigate back when back button is clicked in not found state', () => {
      mockUseGetApplication.mockReturnValue({
        data: null,
        isLoading: false,
        isError: false,
        error: null,
      } as unknown as UseQueryResult<Application>);

      renderComponent();

      fireEvent.click(screen.getByRole('button', {name: /back to applications/i}));

      // Button should still be present after click (navigation is async)
      expect(screen.getByRole('button', {name: /back to applications/i})).toBeInTheDocument();
    });
  });

  describe('Error Handling', () => {
    it('should resolve a mapped error code instead of raw server text', () => {
      mockUseGetApplication.mockReturnValue({
        data: undefined,
        isLoading: false,
        isError: true,
        error: {message: 'raw server text', response: {data: {code: 'APP-1020'}}},
      } as unknown as UseQueryResult<Application>);

      renderComponent();

      expect(
        screen.getByText('An application with this name already exists. Choose a different name.'),
      ).toBeInTheDocument();
      expect(screen.queryByText('raw server text')).not.toBeInTheDocument();
    });

    it('should display a generic fallback message when the error has no mapped code', () => {
      mockUseGetApplication.mockReturnValue({
        data: undefined,
        isLoading: false,
        isError: true,
        error: {},
      } as unknown as UseQueryResult<Application>);

      renderComponent();

      expect(screen.getByText('Something went wrong')).toBeInTheDocument();
    });

    it('should handle save failure gracefully', async () => {
      const user = userEvent.setup();
      const mockMutateAsync = vi.fn().mockRejectedValue(new Error('Save failed'));

      mockUseUpdateApplication.mockReturnValue({
        mutate: mockUpdateApplicationMutate,
        mutateAsync: mockMutateAsync,
        isPending: false,
        isError: false,
        error: null,
        reset: vi.fn(),
      } as unknown as UseMutationResult<Application, Error, Partial<Application>>);

      renderComponent();

      // Make a change
      const nameSection = screen.getByText('Test Application').closest('div');
      const editButton = nameSection?.querySelector('button');
      await user.click(editButton!);

      const nameInput = screen.getByRole('textbox');
      await user.clear(nameInput);
      await user.type(nameInput, 'Updated Application{Enter}');

      // Click save
      await waitFor(() => {
        expect(screen.getByRole('button', {name: /save changes/i})).toBeInTheDocument();
      });

      const saveButton = screen.getByRole('button', {name: /save changes/i});
      await user.click(saveButton);

      // Should have called mutateAsync (even if it failed)
      await waitFor(() => {
        expect(mockMutateAsync).toHaveBeenCalled();
      });
    });

    it('should not save when application or applicationId is missing', async () => {
      const user = userEvent.setup();

      // Mock useParams to return undefined applicationId
      const {useParams} = await import('react-router');
      (useParams as ReturnType<typeof vi.fn>).mockReturnValue({applicationId: undefined});

      const mockMutateAsync = vi.fn().mockResolvedValue(mockApplication);
      mockUseUpdateApplication.mockReturnValue({
        mutate: mockUpdateApplicationMutate,
        mutateAsync: mockMutateAsync,
        isPending: false,
        isError: false,
        error: null,
        reset: vi.fn(),
      } as unknown as UseMutationResult<Application, Error, Partial<Application>>);

      renderComponent();

      // Make a change to trigger the floating save bar
      const nameSection = screen.getByText('Test Application').closest('div');
      const editButton = nameSection?.querySelector('button');
      await user.click(editButton!);

      const nameInput = screen.getByRole('textbox');
      await user.clear(nameInput);
      await user.type(nameInput, 'Updated Application{Enter}');

      // Click save — handleSave should return early due to missing applicationId
      await waitFor(() => {
        expect(screen.getByRole('button', {name: /save changes/i})).toBeInTheDocument();
      });

      const saveButton = screen.getByRole('button', {name: /save changes/i});
      await user.click(saveButton);

      // mutateAsync should not have been called since applicationId is missing
      expect(mockMutateAsync).not.toHaveBeenCalled();

      // Restore original mock
      (useParams as ReturnType<typeof vi.fn>).mockReturnValue({applicationId: 'test-app-id'});
    });

    it('should display an update error inline in the save bar, not a toast', async () => {
      const user = userEvent.setup();
      const mockReset = vi.fn();

      mockUseUpdateApplication.mockReturnValue({
        mutate: mockUpdateApplicationMutate,
        mutateAsync: vi.fn(),
        isPending: false,
        isError: true,
        error: Object.assign(new Error('Request failed'), {response: {data: {code: 'APP-1020'}}}),
        reset: mockReset,
      } as unknown as UseMutationResult<Application, Error, Partial<Application>>);

      renderComponent();

      // Make a change to trigger the floating save bar
      const nameSection = screen.getByText('Test Application').closest('div');
      const editButton = nameSection?.querySelector('button');
      await user.click(editButton!);

      const nameInput = screen.getByRole('textbox');
      await user.clear(nameInput);
      await user.type(nameInput, 'Updated Application{Enter}');

      await waitFor(() => {
        expect(
          screen.getByText('An application with this name already exists. Choose a different name.'),
        ).toBeInTheDocument();
      });
    });

    it('should clear the update error when Reset is clicked', async () => {
      const user = userEvent.setup();
      const mockReset = vi.fn();

      mockUseUpdateApplication.mockReturnValue({
        mutate: mockUpdateApplicationMutate,
        mutateAsync: vi.fn(),
        isPending: false,
        isError: true,
        error: new Error('Request failed'),
        reset: mockReset,
      } as unknown as UseMutationResult<Application, Error, Partial<Application>>);

      renderComponent();

      const nameSection = screen.getByText('Test Application').closest('div');
      const editButton = nameSection?.querySelector('button');
      await user.click(editButton!);

      const nameInput = screen.getByRole('textbox');
      await user.clear(nameInput);
      await user.type(nameInput, 'Updated Application{Enter}');

      await waitFor(() => {
        expect(screen.getByRole('button', {name: /reset/i})).toBeInTheDocument();
      });

      const resetButton = screen.getByRole('button', {name: /reset/i});
      await user.click(resetButton);

      expect(mockReset).toHaveBeenCalled();
    });

    it('should clear a stale update error as soon as another field changes', async () => {
      const user = userEvent.setup();
      const mockReset = vi.fn();

      mockUseUpdateApplication.mockReturnValue({
        mutate: mockUpdateApplicationMutate,
        mutateAsync: vi.fn(),
        isPending: false,
        isError: true,
        error: new Error('Request failed'),
        reset: mockReset,
      } as unknown as UseMutationResult<Application, Error, Partial<Application>>);

      renderComponent();

      const nameSection = screen.getByText('Test Application').closest('div');
      const editButton = nameSection?.querySelector('button');
      await user.click(editButton!);

      const nameInput = screen.getByRole('textbox');
      await user.clear(nameInput);
      await user.type(nameInput, 'Updated Application{Enter}');

      expect(mockReset).toHaveBeenCalled();
    });

    it('should clear a stale update error when the logo changes', async () => {
      const user = userEvent.setup();
      const mockReset = vi.fn();

      mockUseUpdateApplication.mockReturnValue({
        mutate: mockUpdateApplicationMutate,
        mutateAsync: vi.fn(),
        isPending: false,
        isError: true,
        error: new Error('Request failed'),
        reset: mockReset,
      } as unknown as UseMutationResult<Application, Error, Partial<Application>>);

      renderComponent();

      // The logo goes through ResourceAvatar.onSelect, which sets editedApp directly rather than
      // going through handleFieldChange, so it needs its own reset.
      await user.click(screen.getByRole('img'));
      const modal = screen.getByTestId('emoji-picker');
      await user.click(within(modal).getByRole('button', {name: /select icon/i}));

      expect(mockReset).toHaveBeenCalled();
    });
  });

  describe('Logo Image Error Handling', () => {
    it('should handle logo image loading error', () => {
      renderComponent();

      const logo = screen.getByRole('img');

      // Simulate image load error
      logo.dispatchEvent(new Event('error'));

      // The component should still be functional
      expect(screen.getByText('Test Application')).toBeInTheDocument();
    });
  });

  describe('Template Metadata', () => {
    it('should not display template chip when template metadata is null', () => {
      mockGetTemplateMetadata.mockReturnValue(null);

      renderComponent();

      expect(screen.queryByText('React')).not.toBeInTheDocument();
    });

    it('should handle application without template', () => {
      mockUseGetApplication.mockReturnValue({
        data: {...mockApplication, template: undefined},
        isLoading: false,
        isError: false,
        error: null,
      } as unknown as UseQueryResult<Application>);

      renderComponent();

      // Should render without crashing
      expect(screen.getByText('Test Application')).toBeInTheDocument();
    });
  });

  describe('OAuth2 Config', () => {
    it('should handle application without inboundAuthConfig', () => {
      mockUseGetApplication.mockReturnValue({
        data: {...mockApplication, inboundAuthConfig: undefined},
        isLoading: false,
        isError: false,
        error: null,
      } as unknown as UseQueryResult<Application>);

      renderComponent();

      // Should render without crashing
      expect(screen.getByText('Test Application')).toBeInTheDocument();
    });

    it('should handle application with non-oauth2 inboundAuthConfig', () => {
      mockUseGetApplication.mockReturnValue({
        data: {
          ...mockApplication,
          inboundAuthConfig: [{type: 'saml', config: {issuer: 'test'}}],
        },
        isLoading: false,
        isError: false,
        error: null,
      } as unknown as UseQueryResult<Application>);

      renderComponent();

      // Should render without crashing
      expect(screen.getByText('Test Application')).toBeInTheDocument();
    });
  });

  describe('Name and Description Editing Edge Cases', () => {
    it('should not save empty name on Enter', async () => {
      const user = userEvent.setup();
      renderComponent();

      // Click edit button
      const nameSection = screen.getByText('Test Application').closest('div');
      const editButton = nameSection?.querySelector('button');
      await user.click(editButton!);

      // Clear and press Enter
      const nameInput = screen.getByRole('textbox');
      await user.clear(nameInput);
      await user.keyboard('{Enter}');

      await waitFor(() => {
        // Original name should be preserved
        expect(screen.getByText('Test Application')).toBeInTheDocument();
      });
    });

    it('should save empty description when cleared', async () => {
      const user = userEvent.setup();
      renderComponent();

      // Click edit button for description
      const descriptionSection = screen.getByText('Test application description').closest('div');
      const editButton = descriptionSection?.querySelector('button');
      await user.click(editButton!);

      // Clear description and blur
      const descriptionInput = screen.getByPlaceholderText('Add a description');
      await user.clear(descriptionInput);
      await user.tab();

      await waitFor(() => {
        // Should show unsaved changes indicator
        expect(screen.getByText('You have unsaved changes')).toBeInTheDocument();
      });
    });

    it('does not raise an unsaved-changes diff when description editor is opened and closed without changes', async () => {
      const user = userEvent.setup();
      renderComponent();

      // Open the description editor (description is non-empty: 'Test application description')
      const descriptionSection = screen.getByText('Test application description').closest('div');
      const editButton = descriptionSection?.querySelector('button');
      await user.click(editButton!);

      // Blur immediately without typing — value is unchanged.
      const descriptionInput = screen.getByPlaceholderText('Add a description');
      fireEvent.blur(descriptionInput);

      // No diff should be created → no unsaved-changes bar.
      expect(screen.queryByText('You have unsaved changes')).not.toBeInTheDocument();
    });

    it('should handle description when original is empty and new is empty', async () => {
      mockUseGetApplication.mockReturnValue({
        data: {...mockApplication, description: undefined},
        isLoading: false,
        isError: false,
        error: null,
      } as UseQueryResult<Application>);

      const user = userEvent.setup();
      renderComponent();

      // Click edit button for description - when description is undefined, the component shows 'No description provided'
      const descriptionSection = screen.getByText('No description provided').closest('div');
      const editButton = descriptionSection?.querySelector('button');
      await user.click(editButton!);

      // Just blur without typing
      const descriptionInput = screen.getByPlaceholderText('Add a description');
      await user.click(descriptionInput);
      await user.tab();

      // Should not show unsaved changes since nothing changed
      expect(screen.queryByText('You have unsaved changes')).not.toBeInTheDocument();
    });
  });

  describe('Edit Icon Click for Logo', () => {
    it('should open logo modal when edit icon button is clicked', async () => {
      renderComponent();

      fireEvent.click(screen.getByRole('button', {name: 'Update Logo'}));

      await waitFor(() => {
        expect(screen.getByTestId('emoji-picker')).toHaveStyle({display: 'block'});
      });
    });
  });

  describe('Avatar Image Error', () => {
    it('should hide avatar image when image fails to load', () => {
      renderComponent();

      const avatar = screen.getByRole('img');

      // Simulate image load error via the onError handler
      fireEvent.error(avatar);

      // The image should be hidden
      expect(avatar).toHaveStyle({display: 'none'});
    });
  });

  describe('Edited App Fallbacks', () => {
    it('should display edited name when editedApp has name', async () => {
      const user = userEvent.setup();
      renderComponent();

      // Edit the name
      const nameSection = screen.getByText('Test Application').closest('div');
      const editButton = nameSection?.querySelector('button');
      await user.click(editButton!);

      const nameInput = screen.getByRole('textbox');
      await user.clear(nameInput);
      await user.type(nameInput, 'New App Name{Enter}');

      await waitFor(() => {
        expect(screen.getByText('New App Name')).toBeInTheDocument();
      });

      // Now click edit again - tempName should be set from editedApp.name
      const updatedNameSection = screen.getByText('New App Name').closest('div');
      const editButtonAgain = updatedNameSection?.querySelector('button');
      await user.click(editButtonAgain!);

      const nameInputAgain = screen.getByRole('textbox');
      expect(nameInputAgain).toHaveValue('New App Name');
    });

    it('should display edited description when editedApp has description', async () => {
      const user = userEvent.setup();
      renderComponent();

      // Edit description
      const descriptionSection = screen.getByText('Test application description').closest('div');
      const editButton = descriptionSection?.querySelector('button');
      await user.click(editButton!);

      const descriptionInput = screen.getByPlaceholderText('Add a description');
      await user.clear(descriptionInput);
      await user.type(descriptionInput, 'New description');
      fireEvent.blur(descriptionInput);

      await waitFor(() => {
        expect(screen.getByText('New description')).toBeInTheDocument();
      });

      // Click edit again - tempDescription should use editedApp.description
      const updatedSection = screen.getByText('New description').closest('div');
      const editButtonAgain = updatedSection?.querySelector('button');
      await user.click(editButtonAgain!);

      const descriptionInputAgain = screen.getByPlaceholderText('Add a description');
      expect(descriptionInputAgain).toHaveValue('New description');
    });

    it('should display edited logoUrl in avatar when editedApp has logoUrl', async () => {
      const user = userEvent.setup();
      renderComponent();

      // Open modal and update logo
      const avatar = screen.getByRole('img');
      await user.click(avatar);

      const logoModal = screen.getByTestId('emoji-picker');
      const selectIconButton = within(logoModal).getByRole('button', {name: /select icon/i});
      await user.click(selectIconButton);

      await waitFor(() => {
        // Avatar now displays the selected emoji '🚀' (from mock)
        expect(screen.getByText('🚀')).toBeInTheDocument();
      });
    });

    it('should handle application with no logoUrl', () => {
      mockUseGetApplication.mockReturnValue({
        data: {...mockApplication, logoUrl: undefined},
        isLoading: false,
        isError: false,
        error: null,
      } as UseQueryResult<Application>);

      renderComponent();

      // Should render without crashing - avatar will use fallback icon
      expect(screen.getByText('Test Application')).toBeInTheDocument();
    });
  });

  describe('Tab Navigation with Integration Guides', () => {
    it('should switch to access tab when overview is first tab', async () => {
      const user = userEvent.setup();
      mockGetIntegrationGuidesForTemplate.mockReturnValue(['react-vite']);

      renderComponent();

      // Click Access tab (second tab when integration guides are present)
      const accessTab = screen.getByRole('tab', {name: /^access$/i});
      await user.click(accessTab);

      await waitFor(() => {
        expect(screen.getByTestId('edit-access-settings')).toBeInTheDocument();
      });
    });

    it('should switch to flows tab when integration guides exist', async () => {
      const user = userEvent.setup();
      mockGetIntegrationGuidesForTemplate.mockReturnValue(['react-vite']);

      renderComponent();

      const flowsTab = screen.getByRole('tab', {name: /flows/i});
      await user.click(flowsTab);

      await waitFor(() => {
        expect(screen.getByTestId('edit-flows-settings')).toBeInTheDocument();
      });
    });
  });

  describe('Description Escape with Edited Value', () => {
    it('should restore edited description on Escape key when editedApp has description', async () => {
      const user = userEvent.setup();
      renderComponent();

      // First, edit the description to set editedApp.description
      const descriptionSection = screen.getByText('Test application description').closest('div');
      const editButton = descriptionSection?.querySelector('button');
      await user.click(editButton!);

      const descriptionInput = screen.getByPlaceholderText('Add a description');
      await user.clear(descriptionInput);
      await user.type(descriptionInput, 'Edited description');
      fireEvent.blur(descriptionInput);

      await waitFor(() => {
        expect(screen.getByText('Edited description')).toBeInTheDocument();
      });

      // Now edit again and press Escape - should restore the editedApp.description
      const updatedSection = screen.getByText('Edited description').closest('div');
      const editButtonAgain = updatedSection?.querySelector('button');
      await user.click(editButtonAgain!);

      const descriptionInputAgain = screen.getByPlaceholderText('Add a description');
      await user.clear(descriptionInputAgain);
      await user.type(descriptionInputAgain, 'Something else');
      await user.keyboard('{Escape}');

      await waitFor(() => {
        // Should revert to the editedApp.description value
        expect(screen.getByText('Edited description')).toBeInTheDocument();
      });
    });
  });

  describe('Name Editing with Edited Value', () => {
    it('should restore edited name on Escape when editedApp has name', async () => {
      const user = userEvent.setup();
      renderComponent();

      // First, edit name to set editedApp.name
      const nameSection = screen.getByText('Test Application').closest('div');
      const editButton = nameSection?.querySelector('button');
      await user.click(editButton!);

      const nameInput = screen.getByRole('textbox');
      await user.clear(nameInput);
      await user.type(nameInput, 'Edited Name{Enter}');

      await waitFor(() => {
        expect(screen.getByText('Edited Name')).toBeInTheDocument();
      });

      // Edit again and press Escape - should restore editedApp.name
      const updatedNameSection = screen.getByText('Edited Name').closest('div');
      const editButtonAgain = updatedNameSection?.querySelector('button');
      await user.click(editButtonAgain!);

      const nameInputAgain = screen.getByRole('textbox');
      await user.clear(nameInputAgain);
      await user.type(nameInputAgain, 'Something else{Escape}');

      await waitFor(() => {
        expect(screen.getByText('Edited Name')).toBeInTheDocument();
      });
    });
  });

  describe('MCP Tab Set', () => {
    const mockMcpApplication: Application = {
      id: 'test-mcp-app-id',
      name: 'Test MCP Client',
      description: 'Test MCP client description',
      template: 'mcp-client',
      inboundAuthConfig: [
        {
          type: 'oauth2',
          config: {
            responseTypes: ['code'],
            clientId: 'test-mcp-client-id',
            grantTypes: ['authorization_code', 'refresh_token'],
            redirectUris: ['http://127.0.0.1:8080/callback'],
            pkceRequired: true,
            publicClient: true,
            tokenEndpointAuthMethod: 'none',
          },
        },
      ],
    };

    const mockMcpM2mApplication: Application = {
      ...mockMcpApplication,
      inboundAuthConfig: [
        {
          type: 'oauth2',
          config: {
            responseTypes: [],
            clientId: 'test-mcp-m2m-client-id',
            grantTypes: ['client_credentials'],
            tokenEndpointAuthMethod: 'client_secret_basic',
            publicClient: false,
          },
        },
      ],
    };

    it('renders the MCP tab set for an mcp-client template application', () => {
      mockUseGetApplication.mockReturnValue({
        data: mockMcpApplication,
        isLoading: false,
        isError: false,
        error: null,
      } as UseQueryResult<Application>);

      renderComponent({renderSessions});

      expect(screen.getByRole('tab', {name: 'General'})).toBeInTheDocument();
      expect(screen.getByRole('tab', {name: 'Flows'})).toBeInTheDocument();
      expect(screen.getByRole('tab', {name: 'Customization'})).toBeInTheDocument();
      expect(screen.getByRole('tab', {name: 'Token'})).toBeInTheDocument();
      expect(screen.getByRole('tab', {name: 'Sessions'})).toBeInTheDocument();
      expect(screen.getByRole('tab', {name: 'Advanced'})).toBeInTheDocument();
      expect(screen.getByRole('tab', {name: 'Organization Access'})).toBeInTheDocument();
    });

    it('renders the Overview tab panel by default, and the General tab panel once selected', async () => {
      mockUseGetApplication.mockReturnValue({
        data: mockMcpApplication,
        isLoading: false,
        isError: false,
        error: null,
      } as UseQueryResult<Application>);

      const user = userEvent.setup();
      renderComponent();

      expect(screen.getByTestId('integration-guides')).toBeInTheDocument();
      expect(screen.queryByTestId('mcp-connect-tab')).not.toBeInTheDocument();

      await user.click(screen.getByRole('tab', {name: 'General'}));

      expect(screen.getByTestId('mcp-connect-tab')).toBeInTheDocument();
    });

    it('should switch to flows tab when onGoToFlows is triggered from MCP overview', async () => {
      mockUseGetApplication.mockReturnValue({
        data: mockMcpApplication,
        isLoading: false,
        isError: false,
        error: null,
      } as UseQueryResult<Application>);

      const user = userEvent.setup();
      renderComponent();

      await user.click(screen.getByTestId('go-to-flows'));

      await waitFor(() => {
        expect(screen.getByTestId('edit-flows-settings')).toBeInTheDocument();
      });
    });

    it('should switch to customization tab when onGoToCustomization is triggered from MCP overview', async () => {
      mockUseGetApplication.mockReturnValue({
        data: mockMcpApplication,
        isLoading: false,
        isError: false,
        error: null,
      } as UseQueryResult<Application>);

      const user = userEvent.setup();
      renderComponent();

      await user.click(screen.getByTestId('go-to-customization'));

      await waitFor(() => {
        expect(screen.getByTestId('edit-customization-settings')).toBeInTheDocument();
      });
    });

    it('hides the Flows and Customization tabs for a machine-to-machine client', () => {
      mockUseGetApplication.mockReturnValue({
        data: mockMcpM2mApplication,
        isLoading: false,
        isError: false,
        error: null,
      } as UseQueryResult<Application>);

      renderComponent();

      expect(screen.getByRole('tab', {name: 'General'})).toBeInTheDocument();
      expect(screen.getByRole('tab', {name: 'Token'})).toBeInTheDocument();
      expect(screen.getByRole('tab', {name: 'Advanced'})).toBeInTheDocument();
      expect(screen.queryByRole('tab', {name: 'Flows'})).not.toBeInTheDocument();
      expect(screen.queryByRole('tab', {name: 'Customization'})).not.toBeInTheDocument();
    });

    it('passes allowedGrantTypes to EditAdvancedSettings for the mcp-client Advanced tab', async () => {
      mockUseGetApplication.mockReturnValue({
        data: mockMcpApplication,
        isLoading: false,
        isError: false,
        error: null,
      } as UseQueryResult<Application>);

      const user = userEvent.setup();
      renderComponent();

      await user.click(screen.getByRole('tab', {name: 'Advanced'}));

      await waitFor(() => {
        expect(screen.getByTestId('edit-advanced-settings')).toBeInTheDocument();
      });

      const lastCallProps = vi.mocked(EditAdvancedSettings).mock.calls.at(-1)?.[0];
      expect(lastCallProps?.allowedGrantTypes).toEqual([
        'authorization_code',
        'refresh_token',
        'client_credentials',
        'urn:ietf:params:oauth:grant-type:token-exchange',
        'urn:ietf:params:oauth:grant-type:jwt-bearer',
      ]);
    });

    it('should bump sectionResetKey passed to McpConnectTab when reset is clicked', async () => {
      mockUseGetApplication.mockReturnValue({
        data: mockMcpApplication,
        isLoading: false,
        isError: false,
        error: null,
      } as UseQueryResult<Application>);

      const user = userEvent.setup();
      renderComponent();

      // McpConnectTab only mounts once its General TabPanel is active
      await mountSectionTab(user, 'General', 'mcp-connect-tab');

      // Make a change via the page header, which is shared across MCP and non-MCP layouts
      const {initialKey, keyAfterReset} = await editFieldAndResetSection(
        user,
        McpConnectTab,
        'Test MCP Client',
        'Updated MCP Client',
      );
      expect(keyAfterReset).toBe((initialKey ?? 0) + 1);
    });

    it('should bump sectionResetKey passed to EditCustomizationSettings when reset is clicked in an mcp-client', async () => {
      mockUseGetApplication.mockReturnValue({
        data: mockMcpApplication,
        isLoading: false,
        isError: false,
        error: null,
      } as UseQueryResult<Application>);

      const user = userEvent.setup();
      renderComponent();

      // EditCustomizationSettings only mounts once its TabPanel is active
      await mountSectionTab(user, 'Customization', 'edit-customization-settings');

      // Make a change via the page header, which is shared across MCP and non-MCP layouts
      const {initialKey, keyAfterReset} = await editFieldAndResetSection(
        user,
        EditCustomizationSettings,
        'Test MCP Client',
        'Updated MCP Client',
      );
      expect(keyAfterReset).toBe((initialKey ?? 0) + 1);
    });

    it('does not remount EditTokenSettings, but bumps sectionResetKey, when reset is clicked in an mcp-client', async () => {
      mockUseGetApplication.mockReturnValue({
        data: mockMcpApplication,
        isLoading: false,
        isError: false,
        error: null,
      } as UseQueryResult<Application>);

      const user = userEvent.setup();
      renderComponent();

      // EditTokenSettings only mounts once its TabPanel is active
      await mountSectionTab(user, 'Token', 'edit-token-settings');

      await user.click(screen.getByTestId('edit-token-settings-bump'));
      expect(screen.getByTestId('edit-token-settings')).toHaveTextContent('Clicks: 1');

      // Make a change via the page header, which is shared across MCP and non-MCP layouts
      const {initialKey, keyAfterReset} = await editFieldAndResetSection(
        user,
        EditTokenSettings,
        'Test MCP Client',
        'Updated MCP Client',
      );
      expect(keyAfterReset).toBe((initialKey ?? 0) + 1);

      expect(screen.getByTestId('edit-token-settings')).toHaveTextContent('Clicks: 1');
    });

    it('locks the PKCE constraint for a user-delegated mcp-client Advanced tab', async () => {
      mockUseGetApplication.mockReturnValue({
        data: mockMcpApplication,
        isLoading: false,
        isError: false,
        error: null,
      } as UseQueryResult<Application>);

      const user = userEvent.setup();
      renderComponent();

      await user.click(screen.getByRole('tab', {name: 'Advanced'}));

      await waitFor(() => {
        expect(screen.getByTestId('edit-advanced-settings')).toBeInTheDocument();
      });

      const lastCallProps = vi.mocked(EditAdvancedSettings).mock.calls.at(-1)?.[0];
      expect(lastCallProps?.oauth2Constraints?.pkceRequired).toEqual({readOnly: true, value: true});
    });

    it('does not lock the PKCE constraint for an M2M-only mcp-client Advanced tab', async () => {
      mockUseGetApplication.mockReturnValue({
        data: mockMcpM2mApplication,
        isLoading: false,
        isError: false,
        error: null,
      } as UseQueryResult<Application>);

      const user = userEvent.setup();
      renderComponent();

      await user.click(screen.getByRole('tab', {name: 'Advanced'}));

      await waitFor(() => {
        expect(screen.getByTestId('edit-advanced-settings')).toBeInTheDocument();
      });

      const lastCallProps = vi.mocked(EditAdvancedSettings).mock.calls.at(-1)?.[0];
      expect(lastCallProps?.oauth2Constraints).toBeUndefined();
    });

    describe('Credentials tab', () => {
      const mockMcpCimdApplication: Application = {
        ...mockMcpApplication,
        inboundAuthConfig: [
          {
            type: 'oauth2',
            config: {
              responseTypes: ['code'],
              clientId: 'https://vscode.dev/oauth/client-metadata.json',
              clientIdMetadataDocument: true,
              grantTypes: ['authorization_code', 'refresh_token'],
              redirectUris: ['http://127.0.0.1/callback'],
              pkceRequired: true,
              publicClient: false,
              tokenEndpointAuthMethod: 'private_key_jwt',
            },
          },
        ],
      };

      const mockMcpPrivateKeyJwtApplication: Application = {
        ...mockMcpApplication,
        inboundAuthConfig: [
          {
            type: 'oauth2',
            config: {
              responseTypes: ['code'],
              clientId: 'test-mcp-client-id',
              grantTypes: ['authorization_code', 'refresh_token'],
              redirectUris: ['http://127.0.0.1:8080/callback'],
              pkceRequired: true,
              publicClient: false,
              tokenEndpointAuthMethod: 'private_key_jwt',
            },
          },
        ],
      };

      const renameApplication = async (user: ReturnType<typeof userEvent.setup>, name: string) => {
        const nameSection = screen.getByText('Test MCP Client').closest('div');
        await user.click(nameSection!.querySelector('button')!);
        const nameInput = screen.getByRole('textbox');
        await user.clear(nameInput);
        await user.type(nameInput, `${name}{Enter}`);
      };

      it('shows a Credentials tab right after General for a non-CIMD MCP client', () => {
        mockUseGetApplication.mockReturnValue({
          data: mockMcpApplication,
          isLoading: false,
          isError: false,
          error: null,
        } as UseQueryResult<Application>);

        renderComponent();

        const tabNames = screen.getAllByRole('tab').map((tab) => tab.textContent);
        expect(tabNames.indexOf('Credentials')).toBe(tabNames.indexOf('General') + 1);
      });

      it('renders the shared credentials settings without attestation on the Credentials tab', async () => {
        mockUseGetApplication.mockReturnValue({
          data: mockMcpM2mApplication,
          isLoading: false,
          isError: false,
          error: null,
        } as UseQueryResult<Application>);

        const user = userEvent.setup();
        renderComponent();

        await user.click(screen.getByRole('tab', {name: 'Credentials'}));

        expect(screen.getByTestId('edit-credentials-settings')).toBeInTheDocument();
        const lastCallProps = vi.mocked(EditCredentialsSettings).mock.calls.at(-1)?.[0];
        expect(lastCallProps?.showAttestation).toBe(false);
        expect(lastCallProps?.oauth2Config?.clientId).toBe('test-mcp-m2m-client-id');
      });

      it('switches to the Credentials tab when the Connect tab asks for it', async () => {
        mockUseGetApplication.mockReturnValue({
          data: mockMcpM2mApplication,
          isLoading: false,
          isError: false,
          error: null,
        } as UseQueryResult<Application>);

        const user = userEvent.setup();
        renderComponent();

        await mountSectionTab(user, 'General', 'mcp-connect-tab');
        await user.click(screen.getByTestId('go-to-credentials'));

        expect(screen.getByTestId('edit-credentials-settings')).toBeInTheDocument();
        expect(screen.getByRole('tab', {name: 'Credentials'})).toHaveAttribute('aria-selected', 'true');
      });

      it('has no Credentials tab, and no link to one, for a CIMD MCP client', async () => {
        mockUseGetApplication.mockReturnValue({
          data: mockMcpCimdApplication,
          isLoading: false,
          isError: false,
          error: null,
        } as UseQueryResult<Application>);

        const user = userEvent.setup();
        renderComponent();

        expect(screen.queryByRole('tab', {name: 'Credentials'})).not.toBeInTheDocument();

        await mountSectionTab(user, 'General', 'mcp-connect-tab');

        expect(screen.queryByTestId('go-to-credentials')).not.toBeInTheDocument();
      });

      it('requires a certificate for a non-CIMD MCP client using private_key_jwt', async () => {
        mockUseGetApplication.mockReturnValue({
          data: mockMcpPrivateKeyJwtApplication,
          isLoading: false,
          isError: false,
          error: null,
        } as UseQueryResult<Application>);

        const user = userEvent.setup();
        renderComponent();

        await renameApplication(user, 'Edited MCP Client');

        await waitFor(() => {
          expect(screen.getByTestId('unsaved-changes-bar')).toBeInTheDocument();
        });
        expect(screen.getByText('A certificate is required.')).toBeInTheDocument();
        expect(screen.getByRole('button', {name: 'Save Changes'})).toBeDisabled();
      });

      it('does not require a certificate for a CIMD MCP client, whose keys come from its document', async () => {
        mockUseGetApplication.mockReturnValue({
          data: mockMcpCimdApplication,
          isLoading: false,
          isError: false,
          error: null,
        } as UseQueryResult<Application>);

        const user = userEvent.setup();
        renderComponent();

        await renameApplication(user, 'Edited MCP Client');

        await waitFor(() => {
          expect(screen.getByTestId('unsaved-changes-bar')).toBeInTheDocument();
        });
        expect(screen.queryByText('A certificate is required.')).not.toBeInTheDocument();
        expect(screen.getByRole('button', {name: 'Save Changes'})).toBeEnabled();
      });
    });

    describe('JWT bearer-only client', () => {
      const mockMcpJwtBearerApplication: Application = {
        ...mockMcpApplication,
        inboundAuthConfig: [
          {
            type: 'oauth2',
            config: {
              responseTypes: [],
              clientId: 'test-mcp-jwt-bearer-client-id',
              grantTypes: ['urn:ietf:params:oauth:grant-type:jwt-bearer'],
              redirectUris: [],
              pkceRequired: false,
              publicClient: false,
              tokenEndpointAuthMethod: 'client_secret_basic',
            },
          },
        ],
      };

      it('hides the Flows and Customization tabs', () => {
        mockUseGetApplication.mockReturnValue({
          data: mockMcpJwtBearerApplication,
          isLoading: false,
          isError: false,
          error: null,
        } as UseQueryResult<Application>);

        renderComponent();

        expect(screen.getByRole('tab', {name: 'General'})).toBeInTheDocument();
        expect(screen.getByRole('tab', {name: 'Credentials'})).toBeInTheDocument();
        expect(screen.queryByRole('tab', {name: 'Flows'})).not.toBeInTheDocument();
        expect(screen.queryByRole('tab', {name: 'Customization'})).not.toBeInTheDocument();
      });

      it('does not lock the PKCE constraint on the Advanced tab', async () => {
        mockUseGetApplication.mockReturnValue({
          data: mockMcpJwtBearerApplication,
          isLoading: false,
          isError: false,
          error: null,
        } as UseQueryResult<Application>);

        const user = userEvent.setup();
        renderComponent();

        await user.click(screen.getByRole('tab', {name: 'Advanced'}));

        await waitFor(() => {
          expect(screen.getByTestId('edit-advanced-settings')).toBeInTheDocument();
        });

        const lastCallProps = vi.mocked(EditAdvancedSettings).mock.calls.at(-1)?.[0];
        expect(lastCallProps?.oauth2Constraints).toBeUndefined();
      });
    });

    it('keeps the generic tab set unchanged for non-mcp-client templates', () => {
      // mockApplication (template: 'react') is the default mock from the outer describe block.
      renderComponent();

      expect(screen.getByRole('tab', {name: /^access$/i})).toBeInTheDocument();
      expect(screen.queryByTestId('mcp-connect-tab')).not.toBeInTheDocument();
    });

    it('disables the Save button when the MCP access section reports invalid', async () => {
      mockUseGetApplication.mockReturnValue({
        data: mockMcpApplication,
        isLoading: false,
        isError: false,
        error: null,
      } as UseQueryResult<Application>);

      const user = userEvent.setup();
      renderComponent();

      // McpConnectTab only mounts once its General TabPanel is active
      await mountSectionTab(user, 'General', 'mcp-connect-tab');

      await user.click(screen.getByTestId('mcp-connect-tab-report-invalid'));

      // Trigger a change so the Save bar is rendered.
      const nameSection = screen.getByText('Test MCP Client').closest('div');
      const editButton = nameSection?.querySelector('button');
      await user.click(editButton!);
      const nameInput = screen.getByRole('textbox');
      await user.clear(nameInput);
      await user.type(nameInput, 'Edited MCP Client{Enter}');

      await waitFor(() => {
        expect(screen.getByTestId('unsaved-changes-bar')).toBeInTheDocument();
      });

      expect(screen.getByRole('button', {name: 'Save Changes'})).toBeDisabled();
    });
  });

  describe('Organization Access', () => {
    const m2mApplication: Application = {
      ...mockApplication,
      inboundAuthConfig: [
        {
          type: 'oauth2',
          config: {
            responseTypes: [],
            clientId: 'test-client-id',
            grantTypes: ['client_credentials'],
            redirectUris: [],
            pkceRequired: false,
            publicClient: false,
            tokenEndpointAuthMethod: 'client_secret_basic',
          },
        },
      ],
    };

    beforeEach(() => {
      mockUseGetApplication.mockReturnValue({
        data: m2mApplication,
        isLoading: false,
        isError: false,
        error: null,
      } as unknown as UseQueryResult<Application>);
      mockOrganizationAccess.hasChanges = false;
      mockOrganizationAccess.isSaving = false;
      mockOrganizationAccess.saveError = null;
      mockOrganizationAccess.save.mockReset().mockResolvedValue(undefined);
      mockOrganizationAccess.reset.mockReset();
    });

    it.each([
      ['signs users in', mockApplication],
      ['only requests tokens for itself', m2mApplication],
    ])('is offered to an application that %s', (_kind, application) => {
      mockUseGetApplication.mockReturnValue({
        data: application,
        isLoading: false,
        isError: false,
        error: null,
      } as unknown as UseQueryResult<Application>);
      renderComponent();

      expect(screen.getByRole('tab', {name: 'Organization Access'})).toBeInTheDocument();
    });

    it('places the Organization Access tab just before Advanced', () => {
      renderComponent();

      const tabs = screen.getAllByRole('tab').map((tab) => tab.textContent);
      expect(tabs.indexOf('Organization Access')).toBe(tabs.indexOf('Advanced') - 1);
    });

    it('hands the tab the application and its access state', async () => {
      const user = userEvent.setup();
      renderComponent();

      await mountSectionTab(user, 'Organization Access', 'organization-access-settings');

      expect(vi.mocked(EditOrganizationAccessSettings).mock.calls.at(-1)?.[0]).toEqual(
        expect.objectContaining({application: m2mApplication, readOnly: false, access: mockOrganizationAccess}),
      );
    });

    it('saves only the organization access when nothing else changed', async () => {
      const user = userEvent.setup();
      const mockMutateAsync = vi.fn();
      mockUseUpdateApplication.mockReturnValue({
        mutateAsync: mockMutateAsync,
        isPending: false,
        error: null,
        reset: vi.fn(),
      } as unknown as UseMutationResult<Application, Error, unknown>);
      mockOrganizationAccess.hasChanges = true;
      renderComponent();

      await user.click(screen.getByRole('button', {name: /save changes/i}));

      await waitFor(() => expect(mockOrganizationAccess.save).toHaveBeenCalled());
      expect(mockMutateAsync).not.toHaveBeenCalled();
    });

    it('shows an organization access save failure in the save bar', () => {
      mockOrganizationAccess.hasChanges = true;
      mockOrganizationAccess.saveError = Object.assign(new Error('refused'), {
        response: {data: {code: 'APP-1054'}},
      });
      renderComponent();

      expect(screen.getByRole('alert')).toHaveTextContent('Failed to update organization access. Please try again.');
    });

    it('resets the organization access with the rest of the page', async () => {
      const user = userEvent.setup();
      mockOrganizationAccess.hasChanges = true;
      renderComponent();

      await user.click(screen.getByRole('button', {name: /reset/i}));

      expect(mockOrganizationAccess.reset).toHaveBeenCalled();
    });

    it('keeps Save and Reset disabled until the whole save has finished', async () => {
      const user = userEvent.setup();
      mockUseUpdateApplication.mockReturnValue({
        mutateAsync: vi.fn(),
        isPending: false,
        error: null,
        reset: vi.fn(),
      } as unknown as UseMutationResult<Application, Error, unknown>);
      mockOrganizationAccess.hasChanges = true;
      let finishSave: () => void = () => undefined;
      mockOrganizationAccess.save.mockImplementationOnce(
        () =>
          new Promise<void>((resolve) => {
            finishSave = resolve;
          }),
      );
      renderComponent();

      await user.click(screen.getByRole('button', {name: /save changes/i}));

      // A Reset now would discard a draft the running save still sends; a second Save would send it twice.
      expect(screen.getByRole('button', {name: /reset/i})).toBeDisabled();
      expect(screen.getByRole('button', {name: /saving/i})).toBeDisabled();

      finishSave();
      await waitFor(() => expect(screen.getByRole('button', {name: /reset/i})).not.toBeDisabled());
      expect(mockOrganizationAccess.save).toHaveBeenCalledTimes(1);
    });
  });

  describe('Client Secret Popup (just created)', () => {
    afterEach(async () => {
      const {useLocation, useNavigate} = await import('react-router');
      (useLocation as ReturnType<typeof vi.fn>).mockReturnValue({state: null});
      (useNavigate as ReturnType<typeof vi.fn>).mockReturnValue(vi.fn());
    });

    it('should not render the secret dialog when there is no justCreatedSecret navigation state', () => {
      renderComponent();

      expect(screen.queryByTestId('application-show-client-secret')).not.toBeInTheDocument();
    });

    it('should render the secret dialog when justCreatedSecret is present in location state', async () => {
      const {useLocation} = await import('react-router');
      (useLocation as ReturnType<typeof vi.fn>).mockReturnValue({
        state: {
          justCreatedSecret: {
            appName: 'My New App',
            clientId: 'new-client-id',
            clientSecret: 'brand-new-secret',
          },
        },
      });

      renderComponent();

      expect(screen.getByTestId('application-show-client-secret')).toBeInTheDocument();
      expect(screen.getByDisplayValue('brand-new-secret')).toBeInTheDocument();
    });

    it('should close the secret dialog when Continue is clicked', async () => {
      const {useLocation} = await import('react-router');
      (useLocation as ReturnType<typeof vi.fn>).mockReturnValue({
        state: {
          justCreatedSecret: {
            appName: 'My New App',
            clientSecret: 'brand-new-secret',
          },
        },
      });

      renderComponent();

      const user = userEvent.setup();
      await user.click(screen.getByTestId('application-client-secret-continue'));

      await waitFor(() => {
        expect(screen.queryByTestId('application-show-client-secret')).not.toBeInTheDocument();
      });
    });

    it('should clear justCreatedSecret from the history entry while still showing the secret', async () => {
      const mockNavigate = vi.fn();
      const {useLocation, useNavigate} = await import('react-router');
      (useNavigate as ReturnType<typeof vi.fn>).mockReturnValue(mockNavigate);
      (useLocation as ReturnType<typeof vi.fn>).mockReturnValue({
        pathname: '/applications/test-app-id',
        state: {
          justCreatedSecret: {
            appName: 'My New App',
            clientSecret: 'brand-new-secret',
          },
        },
      });

      const {rerender} = renderComponent();

      expect(mockNavigate).toHaveBeenCalledWith('/applications/test-app-id', {replace: true, state: null});

      // The replaced history entry no longer carries the secret, but the open dialog keeps it.
      (useLocation as ReturnType<typeof vi.fn>).mockReturnValue({pathname: '/applications/test-app-id', state: null});
      rerender(<ApplicationEditPage />);

      expect(screen.getByDisplayValue('brand-new-secret')).toBeInTheDocument();
      expect(mockNavigate).toHaveBeenCalledTimes(1);
    });

    it('should not replace the history entry when there is no justCreatedSecret navigation state', async () => {
      const mockNavigate = vi.fn();
      const {useNavigate} = await import('react-router');
      (useNavigate as ReturnType<typeof vi.fn>).mockReturnValue(mockNavigate);

      renderComponent();

      expect(mockNavigate).not.toHaveBeenCalled();
    });
  });
});
