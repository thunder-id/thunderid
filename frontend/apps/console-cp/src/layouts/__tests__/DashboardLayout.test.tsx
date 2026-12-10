// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {ProjectScopeProvider} from '@thunderid/contexts';
import {render, screen, userEvent, waitFor, within} from '@thunderid/test-utils';
import {afterEach, describe, it, expect, vi, beforeEach, type MockInstance} from 'vitest';
import DashboardLayout from '../DashboardLayout';

const mockNavigate = vi.fn();
const mockSignIn = vi.fn();
const mockSignOut = vi.fn();
const mockClearSession = vi.fn();
const mockLoggerError = vi.fn();
const mockLoggerWarn = vi.fn();
const mockUserData = vi.fn();
interface MockUseGetApplicationsResult {
  data?: {
    applications?: {
      clientId?: string;
      name?: string;
      template?: string;
    }[];
  };
  isLoading: boolean;
}

const mockUseGetApplications = vi.fn<(params: unknown) => MockUseGetApplicationsResult>();
let mockDiscovery: {wellKnown?: {end_session_endpoint?: string}} | undefined;
let mockIsTrustedIssuerGenericOidc = false;
let mockSdkConfig: Record<string, unknown> | undefined;
let mockCapabilities: {
  can: (resource: string, action?: string) => boolean;
  isLoading: boolean;
  error?: Error;
  projectsRequired?: boolean;
};
let mockPathname: string | undefined;

// The banner over every page reads the pipeline's pending changes; it has tests of its own.
vi.mock('../../components/PendingDeployBanner', () => ({default: () => null}));
// A page runs against the default gateway through its own providers, which the layout does not test.
vi.mock('../../components/GatewayScopedOutlet', async () => {
  const {Outlet} = await import('react-router');
  return {default: () => <Outlet />};
});

interface MockProject {
  id: string;
  handle: string;
  displayName: string;
  managedTypes: string[];
}

interface MockProjectSelection {
  projects: MockProject[];
  selectedProject?: MockProject;
  isLoading: boolean;
  error: Error | null;
}

const mockUseProjectSelection = vi.fn<() => MockProjectSelection>();
// The Shop project manages every type a project can, so its navigation lists each of them.
const shop: MockProject = {
  id: 'p-shop',
  handle: 'shop',
  displayName: 'Shop',
  managedTypes: [
    'app',
    'agent',
    'rs',
    'authzdetail',
    'role',
    'flow',
    'vc',
    'user',
    'group',
    'ou',
    'design',
    'notificationtemplate',
  ],
};

function projectSelection(overrides: Partial<MockProjectSelection> = {}): MockProjectSelection {
  return {
    projects: [],
    isLoading: false,
    error: null,
    ...overrides,
  };
}

/** The selection while the Shop project is open. */
const inShop = (): MockProjectSelection => projectSelection({projects: [shop], selectedProject: shop});

vi.mock('@thunderid/configure-projects', () => ({
  PROJECT_HANDLE_PARAM: 'projectHandle',
  useProjectSelection: () => mockUseProjectSelection(),
}));

// The breadcrumb is tested on its own; here it is enough to see where it shows and whether it names the project.
vi.mock('../components/ContextBreadcrumbs', () => ({
  default: ({showProject = true}: {showProject?: boolean}) => (
    <div data-testid="context-breadcrumbs" data-show-project={String(showProject)} />
  ),
}));

// The runtime choice is tested on its own.
vi.mock('../components/RuntimeSwitcher', () => ({default: () => <div data-testid="runtime-switcher" />}));

let mockProjectChanges: Record<string, number> = {};
let mockRuntimesEnabled = false;

let mockPath = '/';
vi.mock('@thunderid/configure-gateways', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@thunderid/configure-gateways')>();
  return {
    gatewayColor: actual.gatewayColor,
    gatewaySectionOf: actual.gatewaySectionOf,
    useDeployRoutes: () => actual.defaultDeployRoutePaths,
    usePipeline: () => ({
      data: {stages: [{name: 'Development', gateway: {id: 'gw-dev', name: 'dev', baseUrl: 'https://dev.test'}}]},
    }),
    useProjectChanges: () => mockProjectChanges,
    useRuntimeManagement: () => ({enabled: mockRuntimesEnabled}),
    useProjectScope: actual.useProjectScope,
    useProjectStatuses: () => ({
      byGateway: {
        'gw-dev': {
          project: {versions: [{hash: 'h37', number: 37, resources: 2}], pending: 4, required: 1},
          shared: {pending: 0, byType: []},
          needed: {differing: 0},
        },
      },
      isLoading: false,
    }),
    useVersions: () => ({data: [{version: 'h42', number: 42}]}),
  };
});

vi.mock('@thunderid/configure-applications', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/configure-applications')>()),
  useGetApplications: (params: unknown) => mockUseGetApplications(params),
}));

// Mock ThunderID
vi.mock('@thunderid/react', () => ({
  useThunderID: () => ({
    signIn: mockSignIn,
    clearSession: mockClearSession,
    discovery: mockDiscovery,
  }),
  User: ({children}: {children: (user: unknown) => React.ReactNode}) => children(mockUserData()),
  SignOutButton: ({children}: {children: (props: {signOut: () => void}) => React.ReactNode}) =>
    children({signOut: mockSignOut}),
}));

// Mock contexts
vi.mock('@thunderid/contexts', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@thunderid/contexts')>();
  return {
    ...actual,
    useCapabilitiesContext: () => mockCapabilities,
    useConfig: () => ({
      config: {
        brand: {
          product_name: 'ThunderID',
          favicon: {light: 'assets/images/favicon.ico', dark: 'assets/images/favicon-inverted.ico'},
        },
        client: {client_id: 'CONSOLE'},
        sdk: mockSdkConfig,
      },
      isTrustedIssuerGenericOidc: () => mockIsTrustedIssuerGenericOidc,
      getTrustedIssuerClientId: () => 'test-client-id',
      getClientUrl: () => 'https://localhost:5191/console',
      getServerUrl: () => 'https://localhost:8090',
    }),
  };
});

// Mock react-i18next
vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, _defaultValue?: string, options?: {count?: number}) =>
      options?.count === undefined ? key : `${key}:${options.count}`,
  }),
}));

// The badge beside a sidebar entry, if it has one.
const badgeOf = (page: string): HTMLElement | null =>
  screen.getByText(page).closest('.MuiListItemButton-root')!.querySelector<HTMLElement>('.MuiChip-root');

// What the dot beside a sidebar entry says on hover, if the entry has one.
const hintOf = (page: string): string | null | undefined => badgeOf(page)?.textContent;

// jsdom never matches :focus-visible; a browser does for focus that the keyboard moves, as in these tests.
const focusVisibleOnFocus = (): MockInstance<(selector: string) => boolean> => {
  const matches = Object.getOwnPropertyDescriptor(Element.prototype, 'matches')!.value as (
    this: Element,
    selector: string,
  ) => boolean;
  return vi.spyOn(Element.prototype, 'matches').mockImplementation(function (this: Element, selector: string) {
    return selector === ':focus-visible' ? this === document.activeElement : matches.call(this, selector);
  });
};

// The dot beside a sidebar entry, which points take to show its hint.
const dotOf = (page: string): HTMLElement => badgeOf(page)!.querySelector<HTMLElement>('[aria-hidden="true"]')!;

// Mock logger
vi.mock('@thunderid/logger/react', () => ({
  useLogger: () => ({
    error: mockLoggerError,
    warn: mockLoggerWarn,
    info: vi.fn(),
    debug: vi.fn(),
  }),
}));

// Mock Outlet
vi.mock('react-router', async () => {
  const actual = await vi.importActual<typeof import('react-router')>('react-router');
  return {
    ...actual,
    Outlet: () => <div data-testid="outlet">Outlet Content</div>,
    Link: ({children, to, onClick = undefined}: {children: React.ReactNode; to: string; onClick?: () => void}) => (
      <a href={to} data-testid="router-link" onClick={onClick}>
        {children}
      </a>
    ),
    useNavigate: () => mockNavigate,
    useLocation: () => (mockPathname ? {...actual.useLocation(), pathname: mockPathname} : actual.useLocation()),
    useMatch: (pattern: string) => actual.matchPath(pattern, mockPath),
  };
});

describe('DashboardLayout', () => {
  beforeEach(() => {
    mockRuntimesEnabled = false;
    vi.clearAllMocks();
    sessionStorage.clear();
    mockUserData.mockReturnValue({name: 'Test User', email: 'test@example.com'});
    mockIsTrustedIssuerGenericOidc = false;
    mockDiscovery = undefined;
    mockUseProjectSelection.mockReturnValue(projectSelection());
    mockProjectChanges = {};
    mockPath = '/';
    mockCapabilities = {can: () => true, isLoading: false};
    mockPathname = undefined;
    mockUseGetApplications.mockReturnValue({
      data: {applications: []},
      isLoading: false,
    });
  });

  it('renders AppShell layout', () => {
    const {rerender} = render(<DashboardLayout />);
    rerender(<DashboardLayout />);

    // Check that the outlet is rendered
    expect(screen.getByTestId('outlet')).toBeInTheDocument();
  });

  it('renders Outlet for nested routes', () => {
    render(<DashboardLayout />);

    expect(screen.getByTestId('outlet')).toBeInTheDocument();
    expect(screen.getByTestId('outlet')).toHaveTextContent('Outlet Content');
  });

  it('lets a page grow with its content, so it scrolls together with the banner', () => {
    render(<DashboardLayout />);

    expect(getComputedStyle(screen.getByTestId('outlet')).flexShrink).toBe('0');
  });

  it('fits a builder page to the space below the banner, so its panels scroll on their own', () => {
    render(<DashboardLayout fitPage />);

    const page = getComputedStyle(screen.getByTestId('outlet'));
    expect(page.flexShrink).toBe('1');
    expect(parseFloat(page.minHeight)).toBe(0);
  });

  it('shows the organization and project breadcrumb in the header', () => {
    mockUseProjectSelection.mockReturnValue(inShop());

    render(<DashboardLayout />);

    expect(screen.getByTestId('context-breadcrumbs')).toHaveAttribute('data-show-project', 'true');
  });

  it("lists the selected project's applications, agents, resource servers, flows, design and notifications under it, with what is not deployed yet", () => {
    mockUseProjectSelection.mockReturnValue(inShop());
    mockProjectChanges = {application: 2};
    render(<DashboardLayout />);

    expect(screen.getByText('navigation:pages.overview').closest('a')).toHaveAttribute('href', '/project/shop');
    // The deployment pipeline is left out of the navigation.
    expect(screen.queryByText('navigation:pages.deploymentPipeline')).not.toBeInTheDocument();
    expect(screen.getByText('navigation:categories.managedInProject')).toBeInTheDocument();
    expect(screen.getAllByText('navigation:pages.applications')).toHaveLength(1);
    expect(screen.getAllByText('navigation:pages.agents')).toHaveLength(1);
    expect(screen.getAllByText('navigation:pages.resourceServers')).toHaveLength(1);
    expect(screen.getAllByText('navigation:pages.flows')).toHaveLength(1);
    expect(screen.getAllByText('navigation:pages.design')).toHaveLength(1);
    expect(screen.getAllByText('navigation:pages.notifications')).toHaveLength(1);
    // Nothing of the organization's own is listed inside a project.
    expect(screen.queryByText('navigation:pages.home')).not.toBeInTheDocument();
    expect(screen.queryByText('navigation:pages.administrators')).not.toBeInTheDocument();
    expect(screen.queryByText('navigation:pages.userTypes')).not.toBeInTheDocument();
    expect(screen.getAllByText(/^navigation:badges\.undeployed:/).length).toBeGreaterThan(0);
  });

  it("lists the project's users, groups, organization units, design and verifiable credentials", () => {
    mockUseProjectSelection.mockReturnValue(inShop());
    render(<DashboardLayout />);

    expect(screen.getByText('navigation:pages.users').closest('a')).toHaveAttribute('href', '/project/shop/users');
    expect(screen.getByText('navigation:pages.groups').closest('a')).toHaveAttribute('href', '/project/shop/groups');
    expect(screen.getByText('navigation:pages.organizationUnits').closest('a')).toHaveAttribute(
      'href',
      '/project/shop/organization-units',
    );
    expect(screen.getByText('navigation:pages.design').closest('a')).toHaveAttribute('href', '/project/shop/design');
    expect(screen.getByText('navigation:pages.verifiableCredentials')).toBeInTheDocument();
  });

  it("badges the selected project's resource servers that are not deployed yet", () => {
    mockUseProjectSelection.mockReturnValue(inShop());
    mockProjectChanges = {resource_server: 1};
    render(<DashboardLayout />);

    expect(hintOf('navigation:pages.resourceServers')).toBe('navigation:badges.undeployed:1');
  });

  it("lists the selected project's intents under it, with what is not deployed yet", () => {
    mockUseProjectSelection.mockReturnValue(inShop());
    mockProjectChanges = {authorization_detail_type: 2};
    render(<DashboardLayout />);

    expect(screen.getByText('navigation:pages.authorizationDetailTypes').closest('a')).toHaveAttribute(
      'href',
      '/project/shop/authorization-detail-types',
    );
    expect(hintOf('navigation:pages.authorizationDetailTypes')).toBe('navigation:badges.undeployed:2');
  });

  it("lists the selected project's roles under it, with what is not deployed yet", () => {
    mockUseProjectSelection.mockReturnValue(inShop());
    mockProjectChanges = {role: 1};
    render(<DashboardLayout />);

    expect(screen.getAllByText('navigation:pages.roles')).toHaveLength(1);
    expect(hintOf('navigation:pages.roles')).toBe('navigation:badges.undeployed:1');
  });

  it("lists the selected project's themes under Design, with what is not deployed yet", () => {
    mockUseProjectSelection.mockReturnValue(inShop());
    mockProjectChanges = {theme: 2};
    render(<DashboardLayout />);

    expect(screen.getAllByText('navigation:pages.design')).toHaveLength(1);
    expect(hintOf('navigation:pages.design')).toBe('navigation:badges.undeployed:2');
  });

  it('lists every role in the organization, outside any project', () => {
    mockUseProjectSelection.mockReturnValue(projectSelection({projects: [shop]}));
    mockPath = '/home';
    render(<DashboardLayout />);

    expect(screen.getAllByText('navigation:pages.roles')).toHaveLength(1);
  });

  it("badges the selected project's flows that are not deployed yet", () => {
    mockUseProjectSelection.mockReturnValue(inShop());
    mockProjectChanges = {flow: 2};
    render(<DashboardLayout />);

    expect(hintOf('navigation:pages.flows')).toBe('navigation:badges.undeployed:2');
  });

  it("badges the selected project's design when its layouts are not deployed yet", () => {
    mockUseProjectSelection.mockReturnValue(inShop());
    mockProjectChanges = {layout: 1};
    render(<DashboardLayout />);

    expect(hintOf('navigation:pages.design')).toBe('navigation:badges.undeployed:1');
  });

  it("badges the selected project's organization units that are not deployed yet", () => {
    mockUseProjectSelection.mockReturnValue(inShop());
    mockProjectChanges = {organization_unit: 1};
    render(<DashboardLayout />);

    expect(hintOf('navigation:pages.organizationUnits')).toBe('navigation:badges.undeployed:1');
  });

  it("counts the selected project's undeployed verifiable credentials on the collapsed entry", () => {
    mockUseProjectSelection.mockReturnValue(inShop());
    mockProjectChanges = {credential_configuration: 1, presentation_definition: 2};
    render(<DashboardLayout />);

    expect(hintOf('navigation:pages.verifiableCredentials')).toBe('navigation:badges.undeployed:3');
  });

  it('badges the undeployed credential templates and presentation definitions once the entry is expanded', async () => {
    mockUseProjectSelection.mockReturnValue(inShop());
    mockProjectChanges = {credential_configuration: 1, presentation_definition: 2};
    render(<DashboardLayout />);

    const parent = screen.getByText('navigation:pages.verifiableCredentials').closest('.MuiListItemButton-root')!;
    await userEvent.click(parent);

    await waitFor(() => expect(hintOf('navigation:pages.credentials')).toBe('navigation:badges.undeployed:1'));
    expect(hintOf('navigation:pages.presentations')).toBe('navigation:badges.undeployed:2');
    expect(badgeOf('navigation:pages.verifiableCredentials')).toBeNull();
  });

  it("badges the selected project's notifications when its templates are not deployed yet", () => {
    mockUseProjectSelection.mockReturnValue(inShop());
    mockProjectChanges = {notification_template: 1};
    render(<DashboardLayout />);

    expect(hintOf('navigation:pages.notifications')).toBe('navigation:badges.undeployed:1');
  });

  it('keeps the whole label beside an undeployed dot, the dot at the end of the entry', () => {
    mockUseProjectSelection.mockReturnValue(inShop());
    mockProjectChanges = {application: 1};
    render(<DashboardLayout />);

    const label = screen.getByText('navigation:pages.applications').closest('.MuiListItemText-root')!;
    const badge = badgeOf('navigation:pages.applications')!;
    expect(getComputedStyle(label).flexGrow).toBe('1');
    expect(getComputedStyle(label).flexShrink).toBe('0');
    expect(getComputedStyle(label).overflow).toBe('visible');
    expect(getComputedStyle(badge).flexShrink).toBe('0');
    expect(label.compareDocumentPosition(badge) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it('shows no dot on an entry with nothing undeployed', () => {
    mockUseProjectSelection.mockReturnValue(inShop());
    mockProjectChanges = {flow: 1};
    render(<DashboardLayout />);

    expect(badgeOf('navigation:pages.roles')).toBeNull();
    expect(badgeOf('navigation:pages.organizationUnits')).toBeNull();
  });

  it('shows the hint when the dot is hovered', async () => {
    mockUseProjectSelection.mockReturnValue(inShop());
    mockProjectChanges = {organization_unit: 1};
    render(<DashboardLayout />);

    await userEvent.hover(dotOf('navigation:pages.organizationUnits'));

    expect(await screen.findByRole('tooltip')).toHaveTextContent('navigation:badges.undeployed:1');
  });

  it("reads the dot's hint out as part of the entry's name, the dot itself hidden from screen readers", () => {
    mockUseProjectSelection.mockReturnValue(inShop());
    mockProjectChanges = {organization_unit: 1};
    render(<DashboardLayout />);

    expect(
      screen.getByRole('link', {name: 'navigation:pages.organizationUnits navigation:badges.undeployed:1'}),
    ).toBeInTheDocument();
    expect(dotOf('navigation:pages.organizationUnits')).toHaveAttribute('aria-hidden', 'true');
  });

  it('shows the hint while the entry has keyboard focus', async () => {
    mockUseProjectSelection.mockReturnValue(inShop());
    mockProjectChanges = {organization_unit: 1};
    render(<DashboardLayout />);
    const focusVisible = focusVisibleOnFocus();

    const link = screen.getByText('navigation:pages.organizationUnits').closest('a')!;
    while (!link.contains(document.activeElement)) await userEvent.tab();

    expect(await screen.findByRole('tooltip')).toHaveTextContent('navigation:badges.undeployed:1');
    // Leaving the entry hides the hint again.
    while (link.contains(document.activeElement)) await userEvent.tab();
    await waitFor(() => expect(screen.queryByRole('tooltip')).not.toBeInTheDocument());
    focusVisible.mockRestore();
  });

  it("shows a collapsed menu's hint while its toggle has keyboard focus", async () => {
    mockUseProjectSelection.mockReturnValue(inShop());
    mockProjectChanges = {credential_configuration: 1, presentation_definition: 2};
    render(<DashboardLayout />);
    const focusVisible = focusVisibleOnFocus();

    const toggle = screen.getByText('navigation:pages.verifiableCredentials').closest<HTMLElement>('[role="button"]')!;
    while (document.activeElement !== toggle) await userEvent.tab();

    expect(await screen.findByRole('tooltip')).toHaveTextContent('navigation:badges.undeployed:3');
    focusVisible.mockRestore();
  });

  it("shows the runtime's own navigation on its organization pages, back to the organization's overview", () => {
    mockUseProjectSelection.mockReturnValue(projectSelection({projects: [shop]}));
    mockPath = '/deploy/gateways/gw-dev/values';
    render(<DashboardLayout />);

    // A gateway belongs to the organization, so the way back leads there, not to the project.
    expect(screen.getByText('navigation:pages.organizationOverview').closest('a')).toHaveAttribute('href', '/home');
    expect(screen.queryByText('Shop')).not.toBeInTheDocument();
    for (const category of [
      'navigation:categories.configure',
      'navigation:categories.test',
      'navigation:categories.releases',
    ]) {
      expect(screen.getByText(category)).toBeInTheDocument();
    }
    for (const page of [
      'navigation:pages.overview',
      'navigation:pages.variablesAndSecrets',
      'navigation:pages.endpoints',
      'navigation:pages.deployedConfiguration',
      'navigation:pages.deploymentHistory',
    ]) {
      expect(screen.getByText(page)).toBeInTheDocument();
    }
    expect(screen.queryByText('navigation:pages.applications')).not.toBeInTheDocument();
  });

  it("shows a runtime's own navigation without a project, back to the organization's overview", () => {
    mockPath = '/deploy/gateways/gw-dev';
    render(<DashboardLayout />);

    expect(screen.getByText('navigation:pages.organizationOverview').closest('a')).toHaveAttribute('href', '/home');
    expect(screen.getByText('navigation:pages.deploymentHistory')).toBeInTheDocument();
    expect(screen.getAllByText('navigation:pages.overview')).toHaveLength(1);
    expect(screen.queryByText('navigation:pages.applications')).not.toBeInTheDocument();
  });

  it("offers switching runtimes from the sidebar on a runtime's pages only", () => {
    mockUseProjectSelection.mockReturnValue(inShop());
    const {unmount} = render(<DashboardLayout />);

    expect(screen.queryByTestId('gateway-switcher')).not.toBeInTheDocument();
    unmount();

    mockUseProjectSelection.mockReturnValue(projectSelection({projects: [shop]}));
    mockPath = '/deploy/gateways/gw-dev';
    render(<DashboardLayout />);
    const switcher = screen.getByTestId('gateway-switcher');
    // Above the gateway's own pages, below the way back.
    const back = screen.getByText('navigation:pages.organizationOverview');
    expect(back.compareDocumentPosition(switcher) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(
      switcher.compareDocumentPosition(screen.getByText('navigation:pages.overview')) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });

  it("names the runtime open, ends the breadcrumb at the organization, and shows no read-only note on a runtime's pages", () => {
    mockUseProjectSelection.mockReturnValue(inShop());
    mockPath = '/deploy/gateways/gw-dev';
    render(<DashboardLayout />);

    expect(screen.getByTestId('gateway-switcher')).toHaveTextContent('Development');
    expect(screen.queryByTestId('header-read-only')).not.toBeInTheDocument();
    expect(screen.getByTestId('context-breadcrumbs')).toHaveAttribute('data-show-project', 'false');
  });

  it('lists Projects after the overview, leaves Deployment out, lists administrators, and keeps settings under Organization at the end', () => {
    mockUseProjectSelection.mockReturnValue(projectSelection({projects: [shop]}));
    mockPath = '/home';

    render(<DashboardLayout />);

    const projects = screen.getByText('navigation:pages.projects');
    expect(projects.closest('a')).toHaveAttribute('href', '/projects');
    expect(screen.getByText('navigation:pages.projectsHint')).toBeInTheDocument();
    const overview = screen.getByText('navigation:pages.overview');
    expect(overview.compareDocumentPosition(projects) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(screen.queryByTestId('gateway-switcher')).not.toBeInTheDocument();
    const organization = screen.getByText('navigation:categories.organization');
    const settings = screen.getByText('navigation:pages.settings');
    expect(screen.getByText('navigation:pages.administrators').closest('a')).toHaveAttribute('href', '/administrators');
    expect(organization.compareDocumentPosition(settings) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    // With one runtime to run on, there is no runtime to switch, and the Runtimes page has no entry of its own.
    expect(screen.queryByTestId('runtime-switcher')).not.toBeInTheDocument();
    expect(screen.queryByText('navigation:pages.gateways')).not.toBeInTheDocument();
  });

  it('shows the runtime switcher under Projects, in place of a Runtimes entry, when more than one runtime may be registered', () => {
    mockUseProjectSelection.mockReturnValue(projectSelection({projects: [shop]}));
    mockPath = '/home';
    mockRuntimesEnabled = true;

    render(<DashboardLayout />);

    const projects = screen.getByText('navigation:pages.projects');
    const switcher = screen.getByTestId('runtime-switcher');
    expect(projects.compareDocumentPosition(switcher) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(screen.queryByText('navigation:pages.gateways')).not.toBeInTheDocument();
  });

  it("shows the runtime switcher in a project's navigation too, below its overview", () => {
    mockUseProjectSelection.mockReturnValue(inShop());
    mockRuntimesEnabled = true;

    render(<DashboardLayout />);

    const overview = screen.getByText('navigation:pages.overview');
    const switcher = screen.getByTestId('runtime-switcher');
    expect(overview.compareDocumentPosition(switcher) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it("leads out of a project from the header's breadcrumb, not the navigation", () => {
    mockUseProjectSelection.mockReturnValue(inShop());
    render(<DashboardLayout />);

    expect(screen.queryByText('navigation:pages.organizationSettings')).not.toBeInTheDocument();
    expect(screen.getByTestId('context-breadcrumbs')).toBeInTheDocument();
  });

  it("shows a runtime's own navigation on its pages in a project, back to the project", () => {
    mockUseProjectSelection.mockReturnValue(inShop());
    mockPath = '/project/shop/deploy/gateways/gw-dev';
    render(<DashboardLayout />);

    expect(screen.getByTestId('gateway-switcher')).toBeInTheDocument();
    expect(screen.getByText('Shop').closest('a')).toHaveAttribute('href', '/project/shop');
  });

  it('renders navigation categories', () => {
    render(<DashboardLayout />);

    // The organization's navigation, grouped as its overview lays it out.
    for (const category of [
      'navigation:categories.build',
      'navigation:categories.identities',
      'navigation:categories.customize',
      'navigation:categories.identitySetup',
      'navigation:categories.signInExperience',
      'navigation:categories.organization',
    ]) {
      expect(screen.getByText(category)).toBeInTheDocument();
    }
    expect(screen.getByText('navigation:pages.overview')).toBeInTheDocument();
  });

  it('lists the intents not in any project at the organization level', () => {
    render(<DashboardLayout />);

    expect(screen.getByText('navigation:pages.authorizationDetailTypes').closest('a')).toHaveAttribute(
      'href',
      '/authorization-detail-types',
    );
  });

  it('lists only the resource types a project manages, with a way to add or remove them', async () => {
    mockUseProjectSelection.mockReturnValue(
      projectSelection({projects: [shop], selectedProject: {...shop, managedTypes: ['role', 'flow']}}),
    );
    const onManageTypes = vi.fn();
    const user = userEvent.setup();
    render(
      <ProjectScopeProvider project={shop} onManageTypes={onManageTypes}>
        <DashboardLayout />
      </ProjectScopeProvider>,
    );

    expect(screen.getByText('navigation:categories.managedInProject')).toBeInTheDocument();
    expect(screen.getByText('navigation:pages.roles').closest('a')).toHaveAttribute('href', '/project/shop/roles');
    expect(screen.getByText('navigation:pages.flows').closest('a')).toHaveAttribute('href', '/project/shop/flows');
    expect(screen.queryByText('navigation:pages.applications')).not.toBeInTheDocument();
    expect(screen.queryByText('navigation:pages.users')).not.toBeInTheDocument();
    expect(screen.queryByText('navigation:pages.design')).not.toBeInTheDocument();
    expect(screen.getByText('navigation:hints.inheritedFromOrganization')).toBeInTheDocument();

    await user.click(screen.getByRole('button', {name: 'navigation:actions.manageProjectTypes'}));

    expect(onManageTypes).toHaveBeenCalled();
  });

  it('offers no way to change the resource types when the project scope offers none', () => {
    mockUseProjectSelection.mockReturnValue(inShop());
    render(<DashboardLayout />);

    expect(screen.getByText('navigation:categories.managedInProject')).toBeInTheDocument();
    expect(screen.queryByRole('button', {name: 'navigation:actions.manageProjectTypes'})).not.toBeInTheDocument();
  });

  it('lists every resource type in a project, grouped, when projects are required', () => {
    mockUseProjectSelection.mockReturnValue(inShop());
    mockCapabilities = {can: () => true, isLoading: false, projectsRequired: true};
    render(<DashboardLayout />);

    expect(screen.getByText('navigation:categories.build')).toBeInTheDocument();
    expect(screen.getByText('navigation:categories.identities')).toBeInTheDocument();
    expect(screen.getByText('navigation:pages.applications').closest('a')).toHaveAttribute(
      'href',
      '/project/shop/applications',
    );
    expect(screen.getByText('navigation:pages.users').closest('a')).toHaveAttribute('href', '/project/shop/users');
    expect(screen.queryByText('navigation:categories.managedInProject')).not.toBeInTheDocument();
    expect(screen.queryByRole('button', {name: 'navigation:actions.manageProjectTypes'})).not.toBeInTheDocument();
    expect(screen.queryByText('navigation:hints.inheritedFromOrganization')).not.toBeInTheDocument();
  });

  it('lists only what every project shares at the organization level when projects are required', () => {
    mockCapabilities = {can: () => true, isLoading: false, projectsRequired: true};
    render(<DashboardLayout />);

    const shared = screen.getByTestId('nav-shared');
    expect(within(shared).getByText('navigation:categories.identitySetup')).toBeInTheDocument();
    expect(within(shared).getByText('navigation:pages.roles')).toBeInTheDocument();
    expect(within(shared).getByText('navigation:pages.groups')).toBeInTheDocument();
    expect(within(shared).getByText('navigation:pages.resourceServers')).toBeInTheDocument();
    expect(within(shared).getByText('navigation:pages.administrators')).toBeInTheDocument();
    expect(screen.queryByText('navigation:pages.applications')).not.toBeInTheDocument();
    expect(screen.queryByText('navigation:pages.flows')).not.toBeInTheDocument();
    expect(screen.queryByText('navigation:categories.build')).not.toBeInTheDocument();
  });

  it('keeps every organization resource together when projects are optional', () => {
    render(<DashboardLayout />);

    expect(screen.queryByTestId('nav-shared')).not.toBeInTheDocument();
    expect(screen.getByText('navigation:pages.applications')).toBeInTheDocument();
  });

  it('offers no Deploy in the header or the navigation', () => {
    render(<DashboardLayout />);

    expect(screen.queryByRole('link', {name: /deploy/i})).not.toBeInTheDocument();
    expect(screen.queryByTestId('header-deploy')).not.toBeInTheDocument();
  });

  it('renders navigation items', () => {
    render(<DashboardLayout />);

    // Check for navigation items using translation keys
    expect(screen.getByText('navigation:pages.administrators')).toBeInTheDocument();
    expect(screen.getByText('navigation:pages.userTypes')).toBeInTheDocument();
    expect(screen.getByText('navigation:pages.connections')).toBeInTheDocument();
    // Runtimes are reached through the runtime switcher, not the navigation.
    expect(screen.queryByText('navigation:pages.gateways')).not.toBeInTheDocument();
    // Every resource that is in no project is listed at the organization level, once.
    for (const page of [
      'navigation:pages.applications',
      'navigation:pages.agents',
      'navigation:pages.resourceServers',
      'navigation:pages.roles',
      'navigation:pages.flows',
      'navigation:pages.groups',
      'navigation:pages.organizationUnits',
      'navigation:pages.design',
      'navigation:pages.notifications',
      'navigation:pages.verifiableCredentials',
    ]) {
      expect(screen.getAllByText(page)).toHaveLength(1);
    }
  });

  it('should list Agent types under Identity setup directly after User types', () => {
    render(<DashboardLayout />);

    const userTypes = screen.getByRole('button', {name: 'navigation:pages.userTypes'});
    const agentTypes = screen.getByRole('button', {name: 'navigation:pages.agentTypes'});
    const items = screen.getAllByRole('button').filter((item) => item.textContent?.startsWith('navigation:pages.'));

    expect(items.indexOf(agentTypes)).toBe(items.indexOf(userTypes) + 1);
  });

  // Agent types pair with Agents the way User types pair with Users: the bot with a cog, beside the plain bot.
  it('should mark Agent types with the agent type icon', () => {
    render(<DashboardLayout />);

    expect(
      screen.getByRole('button', {name: 'navigation:pages.agentTypes'}).querySelector('svg.lucide-bot-cog'),
    ).toBeInTheDocument();
  });

  it.each([false, true])('keeps navigation icon sizes consistent when collapseSidebar is %s', (collapseSidebar) => {
    render(<DashboardLayout collapseSidebar={collapseSidebar} />);

    const applicationIcon = screen.getByRole('button', {name: 'navigation:pages.connections'}).querySelector('svg');
    expect(applicationIcon).toBeInTheDocument();

    const navigationIcons = screen.getByRole('navigation').querySelectorAll('.MuiListItemIcon-root svg');
    expect(navigationIcons.length).toBeGreaterThan(0);
    navigationIcons.forEach((icon) => {
      expect(icon).toHaveAttribute('width', applicationIcon?.getAttribute('width'));
      expect(icon).toHaveAttribute('height', applicationIcon?.getAttribute('height'));
    });
  });

  describe('capabilities', () => {
    it('hides the pages the admin cannot view, and groups left empty', () => {
      mockCapabilities = {can: (resource) => resource === 'project', isLoading: false};
      render(<DashboardLayout />);

      // Without the administrators and settings this admin cannot view, the Organization category has nothing left to show.
      expect(screen.queryByText('navigation:categories.organization')).not.toBeInTheDocument();
      expect(screen.getByText('navigation:pages.overview')).toBeInTheDocument();
      expect(screen.queryByText('navigation:pages.gateways')).not.toBeInTheDocument();
      expect(screen.queryByText('navigation:pages.settings')).not.toBeInTheDocument();
      expect(screen.queryByText('navigation:categories.identitySetup')).not.toBeInTheDocument();
      expect(screen.queryByText('navigation:pages.notifications')).not.toBeInTheDocument();
    });

    it("hides a project's deployment pipeline from admins who cannot view runtimes", () => {
      mockUseProjectSelection.mockReturnValue(inShop());
      mockCapabilities = {can: (resource) => resource !== 'gateway', isLoading: false};
      mockPathname = '/project/shop/pipeline';
      render(<DashboardLayout />);

      expect(screen.getByText('navigation:pages.overview')).toBeInTheDocument();
      expect(screen.queryByText('navigation:pages.deploymentPipeline')).not.toBeInTheDocument();
      expect(screen.queryByTestId('outlet')).not.toBeInTheDocument();
      expect(screen.getByText('navigation:forbidden.description')).toBeInTheDocument();
    });

    it('hides Agent types from admins who cannot view agent types', () => {
      mockCapabilities = {can: (resource) => resource !== 'agenttype', isLoading: false};
      render(<DashboardLayout />);

      expect(screen.getByRole('button', {name: 'navigation:pages.userTypes'})).toBeInTheDocument();
      expect(screen.queryByRole('button', {name: 'navigation:pages.agentTypes'})).not.toBeInTheDocument();
    });

    it('hides Projects from admins who cannot view projects', () => {
      mockCapabilities = {can: (resource) => resource !== 'project', isLoading: false};
      render(<DashboardLayout />);

      expect(screen.getByRole('button', {name: 'navigation:pages.userTypes'})).toBeInTheDocument();
      expect(screen.queryByText('navigation:pages.projects')).not.toBeInTheDocument();
    });

    it('keeps the navigation while the capabilities load', () => {
      mockCapabilities = {can: () => false, isLoading: true};
      render(<DashboardLayout />);

      expect(screen.getByText('navigation:pages.settings')).toBeInTheDocument();
      expect(screen.getByText('navigation:pages.projects')).toBeInTheDocument();
    });

    it('keeps a parent entry while one of its children is visible', () => {
      mockUseProjectSelection.mockReturnValue(inShop());
      mockCapabilities = {can: (resource) => resource === 'vc', isLoading: false};
      render(<DashboardLayout />);

      expect(screen.getByText('navigation:pages.verifiableCredentials')).toBeInTheDocument();
    });

    it("hides the project's pages the admin cannot view", () => {
      mockUseProjectSelection.mockReturnValue(inShop());
      mockCapabilities = {can: (resource) => resource === 'app', isLoading: false};
      render(<DashboardLayout />);

      expect(screen.getByText('navigation:pages.applications')).toBeInTheDocument();
      expect(screen.queryByText('navigation:pages.agents')).not.toBeInTheDocument();
      expect(screen.queryByText('navigation:pages.overview')).not.toBeInTheDocument();
    });

    it("offers a runtime's variables and secrets only to admins who can view both", () => {
      mockUseProjectSelection.mockReturnValue(inShop());
      mockPath = '/deploy/gateways/gw-dev';
      mockCapabilities = {can: (resource) => resource !== 'gatewaysecret', isLoading: false};
      render(<DashboardLayout />);

      expect(screen.getByText('navigation:pages.overview')).toBeInTheDocument();
      expect(screen.getByText('navigation:pages.deploymentHistory')).toBeInTheDocument();
      expect(screen.queryByText('navigation:pages.variablesAndSecrets')).not.toBeInTheDocument();
    });

    it("hides a runtime's releases from admins who cannot view configuration versions", () => {
      mockUseProjectSelection.mockReturnValue(inShop());
      mockPath = '/deploy/gateways/gw-dev';
      mockCapabilities = {can: (resource) => resource !== 'configversion', isLoading: false};
      render(<DashboardLayout />);

      expect(screen.queryByText('navigation:categories.releases')).not.toBeInTheDocument();
      expect(screen.queryByText('navigation:pages.deploymentHistory')).not.toBeInTheDocument();
    });

    it('offers Import / Export only to admins who can import or export', () => {
      mockCapabilities = {can: (resource) => resource !== 'import' && resource !== 'export', isLoading: false};
      const {unmount} = render(<DashboardLayout />);

      expect(screen.queryByRole('button', {name: 'navigation:pages.importExport'})).not.toBeInTheDocument();
      unmount();

      mockCapabilities = {can: (resource, action) => resource === 'export' && action === 'create', isLoading: false};
      render(<DashboardLayout />);

      expect(screen.getByRole('button', {name: 'navigation:pages.importExport'})).toBeInTheDocument();
    });

    it("opens Import / Export on the project's own resources inside a project", async () => {
      mockUseProjectSelection.mockReturnValue(inShop());
      const {unmount} = render(<DashboardLayout />);

      await userEvent.click(screen.getByRole('button', {name: 'navigation:pages.importExport'}));
      expect(mockNavigate).toHaveBeenLastCalledWith(`/project/${shop.handle}/import-export`);
      unmount();

      mockUseProjectSelection.mockReturnValue(projectSelection());
      render(<DashboardLayout />);

      await userEvent.click(screen.getByRole('button', {name: 'navigation:pages.importExport'}));
      expect(mockNavigate).toHaveBeenLastCalledWith('/import-export');
    });

    it('shows a notice instead of a page the admin cannot view', () => {
      mockCapabilities = {can: (resource) => resource !== 'gateway', isLoading: false};
      mockPathname = '/gateways';
      render(<DashboardLayout />);

      expect(screen.queryByTestId('outlet')).not.toBeInTheDocument();
      expect(screen.getByText('navigation:forbidden.description')).toBeInTheDocument();
    });

    it("shows a notice instead of a runtime's values the admin cannot view", () => {
      mockUseProjectSelection.mockReturnValue(inShop());
      mockPath = '/deploy/gateways/gw-dev/values';
      mockPathname = mockPath;
      mockCapabilities = {can: (resource) => resource !== 'gatewayvariable', isLoading: false};
      render(<DashboardLayout />);

      expect(screen.queryByTestId('outlet')).not.toBeInTheDocument();
      expect(screen.getByText('navigation:forbidden.description')).toBeInTheDocument();
    });

    it('keeps the page when the capabilities could not be read', () => {
      mockCapabilities = {can: () => false, isLoading: false, error: new Error('unavailable')};
      mockPathname = '/gateways';
      render(<DashboardLayout />);

      expect(screen.getByTestId('outlet')).toBeInTheDocument();
      expect(screen.queryByText('navigation:forbidden.description')).not.toBeInTheDocument();
    });

    it('shows the page while the capabilities load', () => {
      mockCapabilities = {can: () => false, isLoading: true};
      mockPathname = '/gateways';
      render(<DashboardLayout />);

      expect(screen.getByTestId('outlet')).toBeInTheDocument();
    });
  });

  it('renders footer', () => {
    render(<DashboardLayout />);

    const currentYear = new Date().getFullYear();
    expect(screen.getByText(new RegExp(currentYear.toString()))).toBeInTheDocument();
  });

  it('does not start a second sign-in after signing out', async () => {
    const user = userEvent.setup();
    mockSignOut.mockResolvedValue(undefined);

    render(<DashboardLayout />);

    // Open the user menu first
    const userMenuTrigger = screen.getByLabelText('Account');
    await user.click(userMenuTrigger);

    // Click sign out menu item
    const signOutButton = await screen.findByText('common:actions.signOut');
    await user.click(signOutButton);

    await waitFor(() => {
      expect(mockSignOut).toHaveBeenCalled();
    });
    expect(mockSignIn).not.toHaveBeenCalled();
  });

  it('logs error when signOut fails', async () => {
    const user = userEvent.setup();
    const signOutError = new Error('Sign out failed');
    mockSignOut.mockRejectedValue(signOutError);

    render(<DashboardLayout />);

    // Open the user menu first
    const userMenuTrigger = screen.getByLabelText('Account');
    await user.click(userMenuTrigger);

    // Click sign out menu item
    const signOutButton = await screen.findByText('common:actions.signOut');
    await user.click(signOutButton);

    await waitFor(() => {
      expect(mockSignOut).toHaveBeenCalled();
      expect(mockLoggerError).toHaveBeenCalledWith('Sign out failed', {error: signOutError});
    });
  });

  it('renders the user profile picture in the account menu when available', () => {
    mockUserData.mockReturnValue({
      name: 'Test User',
      email: 'test@example.com',
      picture: 'https://example.com/avatar.png',
    });

    render(<DashboardLayout />);

    const avatarImages = screen
      .getAllByRole<HTMLImageElement>('img')
      .filter((img) => img.src === 'https://example.com/avatar.png');
    expect(avatarImages.length).toBeGreaterThan(0);
  });

  it('renders two-letter initials in the account menu when there is no profile picture', () => {
    render(<DashboardLayout />);

    expect(screen.getAllByText('TU').length).toBeGreaterThan(0);
  });

  it('renders with fallback values when user data is missing', () => {
    mockUserData.mockReturnValue(null);

    render(<DashboardLayout />);

    expect(screen.getByTestId('outlet')).toBeInTheDocument();
  });

  it('renders with undefined user name and email', () => {
    mockUserData.mockReturnValue({name: undefined, email: undefined});

    render(<DashboardLayout />);

    expect(screen.getByTestId('outlet')).toBeInTheDocument();
  });

  describe('generic OIDC sign out', () => {
    let originalLocation: Location;

    beforeEach(() => {
      mockIsTrustedIssuerGenericOidc = true;
      mockSdkConfig = undefined;
      originalLocation = window.location;
      Object.defineProperty(window, 'location', {
        value: {...originalLocation, href: ''},
        writable: true,
        configurable: true,
      });
    });

    afterEach(() => {
      Object.defineProperty(window, 'location', {
        value: originalLocation,
        writable: true,
        configurable: true,
      });
    });

    it('clears local session and redirects to client URL when end_session_endpoint is missing', async () => {
      mockDiscovery = {wellKnown: {}};
      const user = userEvent.setup();

      render(<DashboardLayout />);

      const userMenuTrigger = screen.getByLabelText('Account');
      await user.click(userMenuTrigger);

      const signOutButton = await screen.findByText('common:actions.signOut');
      await user.click(signOutButton);

      expect(mockClearSession).toHaveBeenCalled();
      expect(mockLoggerWarn).toHaveBeenCalledWith(expect.stringContaining('end_session_endpoint missing'));
      expect(window.location.href).toBe('https://localhost:5191/console');
    });

    it('clears local session and redirects to IdP end_session_endpoint when available', async () => {
      mockDiscovery = {wellKnown: {end_session_endpoint: 'https://idp.example.com/logout'}};
      const user = userEvent.setup();

      render(<DashboardLayout />);

      const userMenuTrigger = screen.getByLabelText('Account');
      await user.click(userMenuTrigger);

      const signOutButton = await screen.findByText('common:actions.signOut');
      await user.click(signOutButton);

      expect(mockClearSession).toHaveBeenCalled();
      expect(window.location.href).toContain('https://idp.example.com/logout');
      expect(window.location.href).toContain('client_id=test-client-id');
    });

    it('logs error when clearSession throws during generic OIDC sign out', async () => {
      mockDiscovery = {wellKnown: {end_session_endpoint: 'https://idp.example.com/logout'}};
      const sessionError = new Error('session clear failed');
      mockClearSession.mockImplementation(() => {
        throw sessionError;
      });
      const user = userEvent.setup();

      render(<DashboardLayout />);

      const userMenuTrigger = screen.getByLabelText('Account');
      await user.click(userMenuTrigger);

      const signOutButton = await screen.findByText('common:actions.signOut');
      await user.click(signOutButton);

      expect(mockLoggerError).toHaveBeenCalledWith(expect.stringContaining('Failed to clear local session'), {
        error: sessionError,
      });
    });

    it('signs out through the backend when the SDK runs behind a BFF', async () => {
      mockSdkConfig = {endpoints: {backend: {signOut: '/_auth/iam/logout'}}};
      mockDiscovery = {wellKnown: {end_session_endpoint: 'https://console.example.com/oauth2/logout'}};
      mockSignOut.mockResolvedValue(undefined);
      const user = userEvent.setup();

      render(<DashboardLayout />);

      const userMenuTrigger = screen.getByLabelText('Account');
      await user.click(userMenuTrigger);

      const signOutButton = await screen.findByText('common:actions.signOut');
      await user.click(signOutButton);

      expect(mockSignOut).toHaveBeenCalled();
      expect(mockClearSession).not.toHaveBeenCalled();
      expect(window.location.href).toBe('');
    });
  });
});
