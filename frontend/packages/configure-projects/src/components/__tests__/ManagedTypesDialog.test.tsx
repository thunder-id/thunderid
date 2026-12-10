// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {render, screen, userEvent} from '@thunderid/test-utils';
import {describe, it, expect, beforeEach, vi} from 'vitest';
import type {UpdateProjectVariables} from '../../api/useUpdateProject';
import type {Project} from '../../models/project';
import ManagedTypesDialog from '../ManagedTypesDialog';

const mockMutate =
  vi.fn<(variables: UpdateProjectVariables, options: {onSuccess?: () => void; onError?: (e: Error) => void}) => void>();

vi.mock('../../api/useUpdateProject', () => ({
  default: () => ({mutate: mockMutate, isPending: false, reset: vi.fn()}),
}));

const current = vi.hoisted(() => ({
  value: {data: undefined, error: null, refetch: vi.fn()} as {
    data: unknown;
    error: Error | null;
    refetch: () => void;
  },
}));

vi.mock('../../api/useGetProject', () => ({
  default: () => current.value,
}));

const project: Project = {
  id: 'p1',
  handle: 'shop',
  displayName: 'Shop',
  description: 'Storefront',
  managedTypes: ['app', 'flow'],
  createdAt: '2026-10-01T00:00:00Z',
};

describe('ManagedTypesDialog', () => {
  beforeEach(() => {
    mockMutate.mockReset();
    current.value = {data: project, error: null, refetch: vi.fn()};
  });

  it('starts from what the project manages now, not from the list it was opened from', async () => {
    current.value = {data: {...project, managedTypes: ['app', 'flow', 'user']}, error: null, refetch: vi.fn()};
    const user = userEvent.setup();
    render(<ManagedTypesDialog project={project} onClose={vi.fn()} />);

    expect(screen.getByRole('checkbox', {name: 'Users'})).toBeChecked();
    await user.click(screen.getByRole('checkbox', {name: 'Roles'}));
    await user.click(screen.getByRole('button', {name: 'Save'}));

    expect(mockMutate).toHaveBeenCalledWith(
      {
        id: 'p1',
        data: {displayName: 'Shop', description: 'Storefront', managedTypes: ['app', 'role', 'flow', 'user']},
      },
      expect.anything(),
    );
  });

  it('waits for the project before offering the types', () => {
    current.value = {data: undefined, error: null, refetch: vi.fn()};
    render(<ManagedTypesDialog project={project} onClose={vi.fn()} />);

    expect(screen.getByRole('progressbar')).toBeInTheDocument();
    expect(screen.queryByRole('checkbox')).not.toBeInTheDocument();
    expect(screen.queryByRole('button', {name: 'Save'})).not.toBeInTheDocument();
  });

  it('reports a project that could not be read, and reads it again on retry', async () => {
    const refetch = vi.fn();
    const onClose = vi.fn();
    current.value = {data: undefined, error: new Error('down'), refetch};
    const user = userEvent.setup();
    render(<ManagedTypesDialog project={project} onClose={onClose} />);

    expect(screen.queryByRole('checkbox')).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', {name: 'Refresh'}));
    expect(refetch).toHaveBeenCalled();
    await user.click(screen.getByRole('button', {name: 'Cancel'}));
    expect(onClose).toHaveBeenCalled();
  });

  it('starts from the types the project manages, with nothing to save yet', () => {
    render(<ManagedTypesDialog project={project} onClose={vi.fn()} />);

    expect(screen.getByRole('checkbox', {name: 'Applications'})).toBeChecked();
    expect(screen.getByRole('checkbox', {name: 'Flows'})).toBeChecked();
    expect(screen.getByRole('checkbox', {name: 'Roles'})).not.toBeChecked();
    expect(screen.getByRole('button', {name: 'Save'})).toBeDisabled();
  });

  it('adds a type to what the project manages and closes', async () => {
    mockMutate.mockImplementation((_variables, options) => options.onSuccess?.());
    const onClose = vi.fn();
    const user = userEvent.setup();
    render(<ManagedTypesDialog project={project} onClose={onClose} />);

    await user.click(screen.getByRole('checkbox', {name: 'Roles'}));
    await user.click(screen.getByRole('button', {name: 'Save'}));

    expect(mockMutate).toHaveBeenCalledWith(
      {id: 'p1', data: {displayName: 'Shop', description: 'Storefront', managedTypes: ['app', 'role', 'flow']}},
      expect.anything(),
    );
    expect(onClose).toHaveBeenCalled();
  });

  it('removes a type, warning that the project must have none of its resources', async () => {
    const user = userEvent.setup();
    render(<ManagedTypesDialog project={project} onClose={vi.fn()} />);

    expect(screen.queryByTestId('managed-types-removed')).not.toBeInTheDocument();
    await user.click(screen.getByRole('checkbox', {name: 'Flows'}));
    expect(screen.getByTestId('managed-types-removed')).toBeInTheDocument();
    await user.click(screen.getByRole('button', {name: 'Save'}));

    expect(mockMutate).toHaveBeenCalledWith(
      {id: 'p1', data: {displayName: 'Shop', description: 'Storefront', managedTypes: ['app']}},
      expect.anything(),
    );
  });

  it('explains why a type with resources in the project cannot be removed', async () => {
    mockMutate.mockImplementation((_variables, options) =>
      options.onError?.(
        Object.assign(new Error('Conflict'), {
          response: {
            data: {
              code: 'PRJ-1016',
              description: {
                key: 'error.projectservice.managed_type_not_empty_description',
                defaultValue: "Delete the project's resources of type flow, then try again",
                params: {type: 'flow'},
              },
            },
          },
        }),
      ),
    );
    const onClose = vi.fn();
    const user = userEvent.setup();
    render(<ManagedTypesDialog project={project} onClose={onClose} />);

    await user.click(screen.getByRole('checkbox', {name: 'Flows'}));
    await user.click(screen.getByRole('button', {name: 'Save'}));

    expect(
      screen.getByText('The project still has Flows. Delete them first, then remove the type.'),
    ).toBeInTheDocument();
    expect(onClose).not.toHaveBeenCalled();

    // Choosing Flows again clears the error, as the project no longer would drop the type.
    await user.click(screen.getByRole('checkbox', {name: 'Flows'}));
    expect(
      screen.queryByText('The project still has Flows. Delete them first, then remove the type.'),
    ).not.toBeInTheDocument();
  });

  it('stays open and shows the error when the update fails', async () => {
    mockMutate.mockImplementation((_variables, options) => options.onError?.(new Error('Forbidden')));
    const onClose = vi.fn();
    const user = userEvent.setup();
    render(<ManagedTypesDialog project={project} onClose={onClose} />);

    await user.click(screen.getByRole('checkbox', {name: 'Roles'}));
    await user.click(screen.getByRole('button', {name: 'Save'}));

    expect(screen.getByRole('alert')).toBeInTheDocument();
    expect(onClose).not.toHaveBeenCalled();
  });

  it('does not show the text the server sent when no message is known for the error', async () => {
    mockMutate.mockImplementation((_variables, options) =>
      options.onError?.(
        Object.assign(new Error('Not found'), {
          response: {data: {code: 'PRJ-9999', description: {key: 'x', defaultValue: 'Server wording'}}},
        }),
      ),
    );
    const user = userEvent.setup();
    render(<ManagedTypesDialog project={project} onClose={vi.fn()} />);

    await user.click(screen.getByRole('checkbox', {name: 'Roles'}));
    await user.click(screen.getByRole('button', {name: 'Save'}));

    expect(screen.queryByText('Server wording')).not.toBeInTheDocument();
    expect(screen.getByText('Failed to update the project. Please try again.')).toBeInTheDocument();
  });
});
