// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {ProjectScopeProvider} from '@thunderid/configure-projects';
import {fireEvent, render, screen} from '@thunderid/test-utils';
import type {ReactElement} from 'react';
import {beforeEach, describe, expect, it, vi} from 'vitest';
import VerifiablePresentationCreatePage from '../VerifiablePresentationCreatePage';

const {mockUseHasMultipleOUs, mockUseGetOrganizationUnit, mockMutate, mockCreateState} = vi.hoisted(() => ({
  mockUseHasMultipleOUs: vi.fn(),
  mockUseGetOrganizationUnit: vi.fn(),
  mockMutate: vi.fn(),
  mockCreateState: {error: null as Error | null},
}));

vi.mock('react-router', async () => {
  const actual = await vi.importActual<typeof import('react-router')>('react-router');
  return {
    ...actual,
    useNavigate: () => vi.fn(),
    Navigate: ({to}: {to: string}) => <div data-testid="navigate" data-to={to} />,
  };
});

vi.mock('@thunderid/configure-organization-units', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/configure-organization-units')>()),
  useHasMultipleOUs: (projectId?: string): unknown => mockUseHasMultipleOUs(projectId),
  useGetOrganizationUnit: (id: string, enabled: boolean): unknown => mockUseGetOrganizationUnit(id, enabled),
  OrganizationUnitPickerScreen: ({
    projectId = undefined,
    onChange,
    onContinue,
  }: {
    projectId?: string;
    onChange: (ouId: string) => void;
    onContinue: () => void;
  }) => (
    <div data-testid="ou-step" data-project-id={projectId}>
      <button type="button" onClick={() => onChange('system-ou')}>
        pick system ou
      </button>
      <button type="button" onClick={() => onChange('ou-picked')}>
        pick ou
      </button>
      <button type="button" onClick={onContinue}>
        ou continue
      </button>
    </div>
  ),
}));

vi.mock('../../components/create-verifiable-presentation/ConfigureName', () => ({
  default: ({
    organizationUnitName = undefined,
    onNameChange,
    onHandleChange,
  }: {
    organizationUnitName?: string;
    onNameChange: (value: string) => void;
    onHandleChange: (value: string) => void;
  }) => (
    <div>
      <span data-testid="ou-name">{organizationUnitName}</span>
      <button
        type="button"
        onClick={() => {
          onNameChange('Person ID');
          onHandleChange('pid');
        }}
      >
        fill name
      </button>
    </div>
  ),
}));

vi.mock('../../components/PresentationClaimsEditor', () => ({
  default: ({onChange}: {onChange: (rows: unknown[]) => void}) => (
    <button
      type="button"
      onClick={() => onChange([{id: 'claim-1', name: 'given_name', requirement: 'mandatory', values: []}])}
    >
      fill claims
    </button>
  ),
}));

vi.mock('../../components/TrustedIssuerPicker', () => ({
  default: ({value, error, onChange}: {value: string[]; error?: string; onChange: (ids: string[]) => void}) => (
    <div>
      <span data-testid="picked-issuers">{value.join(',')}</span>
      {error && <span data-testid="issuer-error">{error}</span>}
      <button type="button" onClick={() => onChange(['issuer-a', 'issuer-b'])}>
        pick issuers
      </button>
      <button type="button" onClick={() => onChange([])}>
        clear issuers
      </button>
    </div>
  ),
}));

vi.mock('../../api/useCreateVerifiablePresentation', () => ({
  default: () => ({
    mutate: mockMutate,
    isPending: false,
    isError: mockCreateState.error !== null,
    error: mockCreateState.error,
    reset: () => {
      mockCreateState.error = null;
    },
  }),
}));

/** Renders the page in a project and returns a function that renders it again, as a settled mutation would. */
function renderInProject(): () => void {
  const page = (): ReactElement => (
    <ProjectScopeProvider project={{id: 'project-1'}}>
      <VerifiablePresentationCreatePage createInProjectsOnly />
    </ProjectScopeProvider>
  );
  const {rerender} = render(page());

  return () => rerender(page());
}

/** Fails the create request with the given error code, as the server would. */
function failCreate(code: string, rerender: () => void): void {
  mockCreateState.error = Object.assign(new Error('refused'), {
    response: {data: {code, description: {params: {}}}},
  });
  rerender();
}

function goToClaimsStep(): void {
  fireEvent.click(screen.getByRole('button', {name: 'fill name'}));
  fireEvent.click(screen.getByRole('button', {name: 'Continue'}));
  fireEvent.change(document.getElementById('vp-vct')!, {target: {value: 'urn:eudi:pid:de:1'}});
  fireEvent.click(screen.getByRole('button', {name: 'Continue'}));
  fireEvent.click(screen.getByRole('button', {name: 'fill claims'}));
}

/** Moves from the claims step to the trusted issuer step, picks issuers, and creates the definition. */
function pickIssuersAndCreate(): Record<string, unknown> {
  fireEvent.click(screen.getByRole('button', {name: 'Continue'}));
  fireEvent.click(screen.getByRole('button', {name: 'pick issuers'}));
  fireEvent.click(screen.getByRole('button', {name: 'Create'}));

  return mockMutate.mock.calls[0][0] as Record<string, unknown>;
}

function createFromNameStep(): Record<string, unknown> {
  goToClaimsStep();

  return pickIssuersAndCreate();
}

describe('VerifiablePresentationCreatePage', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockCreateState.error = null;
    mockUseHasMultipleOUs.mockReturnValue({
      hasMultipleOUs: true,
      isLoading: false,
      ouList: [{id: 'ou-a'}, {id: 'ou-b'}],
    });
    mockUseGetOrganizationUnit.mockImplementation((id: string) => ({
      data: id === 'system-ou' ? {id, name: 'Default'} : undefined,
      isLoading: false,
    }));
  });

  // A failed lookup says nothing about how many organization units exist, so the wizard neither skips the
  // step nor creates the definition without one.
  it('stays on the organization unit step and offers a retry when the organization units cannot be loaded', () => {
    const mockRefetch = vi.fn();
    mockUseHasMultipleOUs.mockReturnValue({
      hasMultipleOUs: false,
      isLoading: false,
      isError: true,
      error: new Error('Boom'),
      refetch: mockRefetch,
      ouList: [{id: 'ou-a'}],
    });
    render(<VerifiablePresentationCreatePage />);

    expect(screen.getByText('The organization units could not be loaded.')).toBeInTheDocument();
    expect(screen.queryByText('Boom')).not.toBeInTheDocument();
    expect(screen.queryByRole('button', {name: 'fill name'})).not.toBeInTheDocument();
    expect(screen.getByRole('button', {name: 'Cancel'})).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', {name: 'Refresh'}));
    expect(mockRefetch).toHaveBeenCalledTimes(1);
    expect(mockMutate).not.toHaveBeenCalled();
  });

  it('asks for an organization unit outside a project', () => {
    render(<VerifiablePresentationCreatePage />);

    expect(mockUseHasMultipleOUs).toHaveBeenCalledWith(undefined);
    expect(screen.getByTestId('ou-step')).not.toHaveAttribute('data-project-id');
  });

  it('creates the definition in the picked organization unit outside a project', () => {
    render(<VerifiablePresentationCreatePage />);

    fireEvent.click(screen.getByRole('button', {name: 'pick ou'}));
    fireEvent.click(screen.getByRole('button', {name: 'ou continue'}));
    const request = createFromNameStep();

    expect(request).toMatchObject({handle: 'pid', ouId: 'ou-picked'});
    expect(request).not.toHaveProperty('projectId');
  });

  it('skips the organization unit step inside a project that has no organization units', () => {
    mockUseHasMultipleOUs.mockReturnValue({hasMultipleOUs: false, isLoading: false, ouList: []});
    renderInProject();

    expect(mockUseHasMultipleOUs).toHaveBeenCalledWith('project-1');
    expect(screen.queryByTestId('ou-step')).not.toBeInTheDocument();
    expect(screen.queryByTestId('navigate')).not.toBeInTheDocument();

    const request = createFromNameStep();
    expect(request).toMatchObject({handle: 'pid', projectId: 'project-1'});
    expect(request).not.toHaveProperty('ouId');
  });

  it('asks for an organization unit when there is more than one', () => {
    renderInProject();

    expect(screen.getByTestId('ou-step')).toHaveAttribute('data-project-id', 'project-1');
  });

  it('creates the definition in the system organization unit the picker selects', () => {
    renderInProject();

    fireEvent.click(screen.getByRole('button', {name: 'pick system ou'}));
    fireEvent.click(screen.getByRole('button', {name: 'ou continue'}));
    expect(screen.getByTestId('ou-name')).toHaveTextContent('Default');
    const request = createFromNameStep();

    expect(request).toMatchObject({handle: 'pid', projectId: 'project-1', ouId: 'system-ou'});
  });

  it('creates the definition in the picked project organization unit', () => {
    renderInProject();

    fireEvent.click(screen.getByRole('button', {name: 'pick ou'}));
    fireEvent.click(screen.getByRole('button', {name: 'ou continue'}));
    const request = createFromNameStep();

    expect(request).toMatchObject({handle: 'pid', projectId: 'project-1', ouId: 'ou-picked'});
  });

  it('returns to the list outside a project when definitions are created in projects only', () => {
    render(<VerifiablePresentationCreatePage createInProjectsOnly />);

    expect(screen.getByTestId('navigate')).toHaveAttribute('data-to', '/verifiable-presentations');
  });

  it('blocks create until a trusted issuer is picked and sends the issuer IDs', () => {
    mockUseHasMultipleOUs.mockReturnValue({hasMultipleOUs: false, isLoading: false, ouList: []});
    renderInProject();
    goToClaimsStep();
    fireEvent.click(screen.getByRole('button', {name: 'Continue'}));

    expect(screen.getByRole('button', {name: 'Create'})).toBeDisabled();

    fireEvent.click(screen.getByRole('button', {name: 'pick issuers'}));
    fireEvent.click(screen.getByRole('button', {name: 'clear issuers'}));
    expect(screen.getByRole('button', {name: 'Create'})).toBeDisabled();

    fireEvent.click(screen.getByRole('button', {name: 'pick issuers'}));
    fireEvent.click(screen.getByRole('button', {name: 'Create'}));

    const request = mockMutate.mock.calls[0][0] as Record<string, unknown>;
    expect(request.trustedIssuers).toEqual(['issuer-a', 'issuer-b']);
    expect(request).not.toHaveProperty('trustedAuthorities');
    expect(request).not.toHaveProperty('subjectClaim');
  });

  it('shows an issuer refusal under the picker and clears it when the user edits the issuers', () => {
    mockUseHasMultipleOUs.mockReturnValue({hasMultipleOUs: false, isLoading: false, ouList: []});
    const rerender = renderInProject();
    goToClaimsStep();
    pickIssuersAndCreate();
    failCreate('VP-2025', rerender);

    expect(screen.getByTestId('issuer-error')).toHaveTextContent('use different subject claims');
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', {name: 'pick issuers'}));

    expect(screen.queryByTestId('issuer-error')).not.toBeInTheDocument();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  });

  it('clears an issuer refusal when the user goes back', () => {
    mockUseHasMultipleOUs.mockReturnValue({hasMultipleOUs: false, isLoading: false, ouList: []});
    const rerender = renderInProject();
    goToClaimsStep();
    pickIssuersAndCreate();
    failCreate('VP-2025', rerender);
    fireEvent.click(screen.getByRole('button', {name: 'Back'}));

    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    expect(screen.queryByTestId('issuer-error')).not.toBeInTheDocument();
  });

  it('shows an issuer refusal above the step when it arrives after the user left the issuer step', () => {
    mockUseHasMultipleOUs.mockReturnValue({hasMultipleOUs: false, isLoading: false, ouList: []});
    const rerender = renderInProject();
    goToClaimsStep();
    pickIssuersAndCreate();
    fireEvent.click(screen.getByRole('button', {name: 'Back'}));
    failCreate('VP-2025', rerender);

    expect(screen.getByRole('alert')).toBeInTheDocument();
    expect(screen.queryByTestId('issuer-error')).not.toBeInTheDocument();
  });

  it('shows any other create failure above the step', () => {
    mockUseHasMultipleOUs.mockReturnValue({hasMultipleOUs: false, isLoading: false, ouList: []});
    const rerender = renderInProject();
    goToClaimsStep();
    pickIssuersAndCreate();
    failCreate('VP-2003', rerender);

    expect(screen.getByRole('alert')).toHaveTextContent('same handle already exists');
    expect(screen.queryByTestId('issuer-error')).not.toBeInTheDocument();
  });
});
