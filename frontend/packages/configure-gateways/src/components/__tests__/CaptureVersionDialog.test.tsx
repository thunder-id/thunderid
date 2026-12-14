// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import userEvent from '@testing-library/user-event';
import {renderWithProviders, screen, within} from '@thunderid/test-utils';
import {beforeEach, describe, expect, it, vi} from 'vitest';
import CaptureVersionDialog from '../CaptureVersionDialog';

let mockResources: string;
let mockPreview: string | undefined;
const mockMutate = vi.fn();
const mockReset = vi.fn();
let mockFailed = false;
let mockReadError: Error | undefined;
let mockPreviewError: Error | undefined;
const mockRefetchRead = vi.fn();
const mockRefetchPreview = vi.fn();
vi.mock('../../api/useVersions', () => ({
  useVersion: () =>
    mockReadError
      ? {
          data: undefined,
          isSuccess: false,
          isError: true,
          isLoading: false,
          error: mockReadError,
          refetch: mockRefetchRead,
        }
      : {data: {resources: mockResources}, isSuccess: true, isPending: false},
  useCaptureVersion: () => ({
    mutate: mockMutate,
    isPending: false,
    isError: mockFailed,
    error: null,
    reset: mockReset,
  }),
  useCapturePreview: () => ({
    data: mockPreview ? {resources: mockPreview} : undefined,
    isFetching: false,
    isError: mockPreviewError !== undefined,
    error: mockPreviewError,
    refetch: mockRefetchPreview,
  }),
}));
vi.mock('../../api/usePipeline', () => ({useProjects: () => ({data: []})}));
vi.mock('../../api/useGateways', () => ({
  default: () => ({data: [{id: 'gw-dp', name: 'dp', baseUrl: 'https://dp.example.com', isDefault: true}]}),
}));

const shop = 'resource_type: application\nid: app-1\nname: Shop';
const admin = 'resource_type: application\nid: app-2\nname: Admin portal';
const login = 'resource_type: flow\nid: flow-1\nname: Shop login';
const user = 'resource_type: user\nid: user-1\nattributes:\n  username: alice\n';

describe('CaptureVersionDialog', () => {
  beforeEach(() => {
    mockResources = [shop, admin, login].join('\n---\n');
    mockPreview = undefined;
    mockMutate.mockReset();
    mockReset.mockReset();
    mockFailed = false;
    mockReadError = undefined;
    mockPreviewError = undefined;
    mockRefetchRead.mockReset();
    mockRefetchPreview.mockReset();
  });

  it('takes everything to begin with, naming where it comes from and what it holds', async () => {
    const actor = userEvent.setup();
    renderWithProviders(<CaptureVersionDialog open onClose={vi.fn()} />);

    expect(screen.getByText(/A snapshot of what dp holds now/)).toBeInTheDocument();
    expect(within(screen.getByTestId('capture-scope-all')).getByRole('radio')).toBeChecked();
    expect(screen.getByTestId('capture-holds-applications')).toHaveTextContent('2');
    expect(screen.getByTestId('capture-holds-flows')).toHaveTextContent('1');
    expect(screen.getByTestId('capture-users-note')).toHaveTextContent('Users: none to include.');
    expect(screen.getByTestId('capture-summary')).toHaveTextContent('3 in this version');

    await actor.click(screen.getByRole('button', {name: 'Create version (3)'}));
    expect(mockMutate).toHaveBeenCalledWith(expect.objectContaining({selection: undefined}), expect.anything());
  });

  it('is named by its title', () => {
    renderWithProviders(<CaptureVersionDialog open onClose={vi.fn()} />);

    expect(screen.getByRole('dialog', {name: 'Create a version'})).toBeInTheDocument();
  });

  it('offers to read again what the default runtime holds when that failed, keeping what was typed', async () => {
    const actor = userEvent.setup();
    mockReadError = new Error('down');
    renderWithProviders(<CaptureVersionDialog open onClose={vi.fn()} />);
    await actor.type(screen.getByRole('textbox', {name: /name/i}), 'x');

    await actor.click(screen.getByRole('button', {name: 'Refresh'}));

    expect(mockRefetchRead).toHaveBeenCalled();
    expect(screen.getByRole('textbox', {name: /name/i})).toHaveValue('x');
  });

  it('offers to work out again what a choice needs when that failed', async () => {
    const actor = userEvent.setup();
    mockPreviewError = new Error('down');
    renderWithProviders(<CaptureVersionDialog open onClose={vi.fn()} />);
    await actor.click(within(screen.getByTestId('capture-scope-choose')).getByRole('radio'));

    await actor.click(screen.getByRole('button', {name: 'Refresh'}));

    expect(mockRefetchPreview).toHaveBeenCalled();
  });

  it('clears an error that was shown when the form is edited', async () => {
    const actor = userEvent.setup();
    mockFailed = true;
    renderWithProviders(<CaptureVersionDialog open onClose={vi.fn()} />);
    mockReset.mockClear();

    await actor.type(screen.getByRole('textbox', {name: /name/i}), 'x');

    expect(mockReset).toHaveBeenCalled();
  });

  it('lists the resources grouped by type when choosing, and opens a group to choose within it', async () => {
    const actor = userEvent.setup();
    renderWithProviders(<CaptureVersionDialog open onClose={vi.fn()} />);

    await actor.click(within(screen.getByTestId('capture-scope-choose')).getByRole('radio'));
    expect(screen.getByTestId('capture-open-applications')).toHaveTextContent('2 of 2');
    expect(screen.queryByTestId('capture-resource-applications/app-1')).not.toBeInTheDocument();

    await actor.click(screen.getByTestId('capture-open-applications'));
    await actor.click(within(screen.getByTestId('capture-resource-applications/app-2')).getByRole('checkbox'));

    expect(screen.getByTestId('capture-open-applications')).toHaveTextContent('1 of 2');
  });

  it('opens every group a search finds something in', async () => {
    const actor = userEvent.setup();
    renderWithProviders(<CaptureVersionDialog open onClose={vi.fn()} />);

    await actor.click(within(screen.getByTestId('capture-scope-choose')).getByRole('radio'));
    await actor.type(screen.getByRole('textbox', {name: 'Search every resource'}), 'shop');

    expect(screen.getByTestId('capture-resource-applications/app-1')).toBeInTheDocument();
    expect(screen.getByTestId('capture-resource-flows/flow-1')).toBeInTheDocument();
    expect(screen.queryByTestId('capture-resource-applications/app-2')).not.toBeInTheDocument();
  });

  it('shows what the choice needs in its own group, and counts it in the version', async () => {
    const actor = userEvent.setup();
    mockPreview = [shop, login].join('\n---\n');
    renderWithProviders(<CaptureVersionDialog open onClose={vi.fn()} />);

    await actor.click(within(screen.getByTestId('capture-scope-choose')).getByRole('radio'));
    await actor.click(screen.getByTestId('capture-open-applications'));
    await actor.click(within(screen.getByTestId('capture-resource-applications/app-2')).getByRole('checkbox'));
    await actor.click(within(screen.getByTestId('capture-type-flows')).getByRole('checkbox', {name: 'Flows'}));

    expect(await screen.findByText('1 chosen + 1 needed = 2 in this version')).toBeInTheDocument();
    expect(screen.getByTestId('capture-open-flows')).toHaveTextContent('1 needed');
    await actor.click(screen.getByTestId('capture-open-flows'));
    expect(screen.getByTestId('capture-needed-flows/flow-1')).toHaveTextContent('Needed by what you chose');
  });

  it('lists the users there are to capture, and says the administrator is never among them', async () => {
    const actor = userEvent.setup();
    mockResources = [shop, user].join('\n---\n');
    renderWithProviders(<CaptureVersionDialog open onClose={vi.fn()} />);

    await actor.click(within(screen.getByTestId('capture-scope-choose')).getByRole('radio'));
    await actor.click(screen.getByTestId('capture-open-users'));

    expect(screen.getByTestId('capture-open-users')).toHaveTextContent('1 of 1');
    expect(screen.getByTestId('capture-resource-users/user-1')).toBeInTheDocument();
    expect(screen.getByTestId('capture-users-note')).toHaveTextContent("dp's own administrator is never captured.");
  });
});
