// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {ProjectScopeProvider} from '@thunderid/configure-projects';
import {render, screen} from '@thunderid/test-utils';
import {beforeEach, describe, expect, it, vi} from 'vitest';
import VerifiablePresentationEditPage from '../VerifiablePresentationEditPage';

const {mockUseGetPresentation, mockUpdateState} = vi.hoisted(() => ({
  mockUseGetPresentation: vi.fn(),
  mockUpdateState: {error: null as Error | null},
}));

vi.mock('react-router', async () => {
  const actual = await vi.importActual<typeof import('react-router')>('react-router');
  return {
    ...actual,
    useParams: () => ({vpId: 'vp-1'}),
    Navigate: ({to}: {to: string}) => <div data-testid="navigate" data-to={to} />,
  };
});

vi.mock('../../api/useGetVerifiablePresentation', () => ({default: mockUseGetPresentation}));
vi.mock('../../api/useUpdateVerifiablePresentation', () => ({
  default: () => ({
    mutate: vi.fn(),
    isPending: false,
    isError: mockUpdateState.error !== null,
    error: mockUpdateState.error,
    reset: vi.fn(),
  }),
}));
vi.mock('../../components/VerifiablePresentationForm', () => ({
  default: ({error, issuerError}: {error?: string; issuerError?: string}) => (
    <div data-testid="presentation-form">
      <span data-testid="form-error">{error}</span>
      <span data-testid="form-issuer-error">{issuerError}</span>
    </div>
  ),
}));
vi.mock('../../components/VerifiablePresentationDeleteDialog', () => ({default: () => null}));

describe('VerifiablePresentationEditPage', () => {
  beforeEach(() => {
    mockUpdateState.error = null;
    mockUseGetPresentation.mockReturnValue({
      data: {id: 'vp-1', handle: 'pid', ouId: 'ou-1', projectId: 'project-2', vct: 'v', format: 'f'},
      isLoading: false,
      error: null,
      refetch: vi.fn(),
    });
  });

  it('returns to the list for a definition of another project than the selected one', () => {
    render(
      <ProjectScopeProvider project={{id: 'project-1'}}>
        <VerifiablePresentationEditPage />
      </ProjectScopeProvider>,
    );

    expect(screen.getByTestId('navigate')).toHaveAttribute('data-to', '/verifiable-presentations');
    expect(screen.queryByTestId('presentation-form')).not.toBeInTheDocument();
  });

  it('opens a definition of the selected project', () => {
    render(
      <ProjectScopeProvider project={{id: 'project-2'}}>
        <VerifiablePresentationEditPage />
      </ProjectScopeProvider>,
    );

    expect(screen.getByTestId('presentation-form')).toBeInTheDocument();
  });

  it.each([
    ['VP-2024', 'form-issuer-error', 'form-error', 'not available to the organization unit'],
    ['VP-2003', 'form-error', 'form-issuer-error', 'same handle already exists'],
  ])('routes a %s save failure to the %s', (code, shownIn, hiddenIn, message) => {
    mockUpdateState.error = Object.assign(new Error('refused'), {response: {data: {code}}});
    render(
      <ProjectScopeProvider project={{id: 'project-2'}}>
        <VerifiablePresentationEditPage />
      </ProjectScopeProvider>,
    );

    expect(screen.getByTestId(shownIn)).toHaveTextContent(message);
    expect(screen.getByTestId(hiddenIn)).toBeEmptyDOMElement();
  });
});
