// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {render, screen, userEvent} from '@thunderid/test-utils';
import {beforeEach, describe, expect, it, vi} from 'vitest';
import useDeleteVerifiablePresentation from '../../api/useDeleteVerifiablePresentation';
import VerifiablePresentationDeleteDialog from '../VerifiablePresentationDeleteDialog';

vi.mock('../../api/useDeleteVerifiablePresentation');

const mutate = vi.fn();

describe('VerifiablePresentationDeleteDialog', () => {
  beforeEach(() => {
    mutate.mockReset();
    vi.mocked(useDeleteVerifiablePresentation).mockReturnValue({mutate, isPending: false} as unknown as ReturnType<
      typeof useDeleteVerifiablePresentation
    >);
  });

  it('closes and reports success once the delete succeeds', async () => {
    mutate.mockImplementation((_id: string, options: {onSuccess: () => void}) => options.onSuccess());
    const onClose = vi.fn();
    const onSuccess = vi.fn();
    render(<VerifiablePresentationDeleteDialog open vpId="id-1" onClose={onClose} onSuccess={onSuccess} />);

    await userEvent.click(screen.getByRole('button', {name: /delete/i}));

    expect(mutate).toHaveBeenCalledWith('id-1', expect.anything());
    expect(onClose).toHaveBeenCalled();
    expect(onSuccess).toHaveBeenCalled();
  });

  it('stays open and shows the error when the delete fails', async () => {
    mutate.mockImplementation((_id: string, options: {onError: (error: Error) => void}) =>
      options.onError(new Error('unavailable')),
    );
    const onClose = vi.fn();
    render(<VerifiablePresentationDeleteDialog open vpId="id-1" onClose={onClose} />);

    await userEvent.click(screen.getByRole('button', {name: /delete/i}));

    expect(await screen.findByText('Failed to delete verification profile')).toBeInTheDocument();
    expect(onClose).not.toHaveBeenCalled();
  });
});
