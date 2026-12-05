// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {render, screen} from '@testing-library/react';
import type {ThemeUsagesResponse} from '@thunderid/design';
import {describe, it, expect, vi, beforeEach} from 'vitest';
import ThemeUsagesSection from '../ThemeUsagesSection';

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, fallback?: unknown, options?: {count?: number}): string =>
      typeof fallback === 'string'
        ? fallback.replace('{{count}}', String(options?.count))
        : ((fallback as {defaultValue?: string} | undefined)?.defaultValue ?? key),
  }),
}));

interface UsagesState {
  data: ThemeUsagesResponse | undefined;
  isLoading: boolean;
  error: Error | null;
  refetch: () => void;
}

const {getUsagesMock} = vi.hoisted(() => ({
  getUsagesMock: vi.fn<(id: string | null) => UsagesState>(),
}));
vi.mock('@thunderid/design', () => ({
  useGetThemeUsages: (id: string | null) => getUsagesMock(id),
}));

const state = (overrides: Partial<UsagesState>): UsagesState => ({
  data: undefined,
  isLoading: false,
  error: null,
  refetch: vi.fn(),
  ...overrides,
});

describe('ThemeUsagesSection', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('requests the usages of the given theme', () => {
    getUsagesMock.mockReturnValue(state({data: {totalResults: 0, count: 0, summary: {}, usages: []}}));
    render(<ThemeUsagesSection themeId="theme-1" />);

    expect(getUsagesMock).toHaveBeenCalledWith('theme-1');
  });

  it('lists each resource using the theme with its type', () => {
    getUsagesMock.mockReturnValue(
      state({
        data: {
          totalResults: 3,
          count: 3,
          summary: {application: 1, agent: 1, organizationUnit: 1},
          usages: [
            {resourceType: 'application', id: 'app-1', displayName: 'Shop', behaviorOnDelete: 'restrict'},
            {resourceType: 'agent', id: 'agent-1', displayName: 'Helper', behaviorOnDelete: 'restrict'},
            {resourceType: 'organizationUnit', id: 'ou-1', displayName: 'Sales', behaviorOnDelete: 'restrict'},
          ],
        },
      }),
    );
    render(<ThemeUsagesSection themeId="theme-1" />);

    const list = screen.getByTestId('theme-usages-list');
    expect(list).toHaveTextContent('Shop');
    expect(list).toHaveTextContent('Application');
    expect(list).toHaveTextContent('Helper');
    expect(list).toHaveTextContent('Agent');
    expect(list).toHaveTextContent('Sales');
    expect(list).toHaveTextContent('Organization unit');
  });

  it('counts the usages beyond the first page', () => {
    getUsagesMock.mockReturnValue(
      state({
        data: {
          totalResults: 3,
          count: 1,
          summary: {application: 3},
          usages: [{resourceType: 'application', id: 'app-1', displayName: 'Shop', behaviorOnDelete: 'restrict'}],
        },
      }),
    );
    render(<ThemeUsagesSection themeId="theme-1" />);

    expect(screen.getByTestId('theme-usages-list')).toHaveTextContent('+2 more');
  });

  it('says no resources use the theme when there are none', () => {
    getUsagesMock.mockReturnValue(state({data: {totalResults: 0, count: 0, summary: {}, usages: []}}));
    render(<ThemeUsagesSection themeId="theme-1" />);

    expect(screen.getByText('No resources use this theme.')).toBeInTheDocument();
  });

  it('does not claim the theme is unused when its usages are unknown', () => {
    getUsagesMock.mockReturnValue(state({data: {totalResults: null, count: 0, summary: null, usages: []}}));
    render(<ThemeUsagesSection themeId="theme-1" />);

    expect(screen.getByText('The resources that use this theme could not be determined.')).toBeInTheDocument();
    expect(screen.queryByText('No resources use this theme.')).not.toBeInTheDocument();
  });

  it('shows an inline error when the usages cannot be loaded', () => {
    getUsagesMock.mockReturnValue(state({error: new Error('boom')}));
    render(<ThemeUsagesSection themeId="theme-1" />);

    expect(screen.getByText('Failed to load the resources that use this theme.')).toBeInTheDocument();
    expect(screen.queryByText('No resources use this theme.')).not.toBeInTheDocument();
  });
});
