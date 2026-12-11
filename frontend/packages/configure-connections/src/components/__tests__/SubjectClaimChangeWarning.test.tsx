// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {render, screen} from '@thunderid/test-utils';
import {describe, expect, it, vi} from 'vitest';
import SubjectClaimChangeWarning from '../SubjectClaimChangeWarning';

const mockUsages = vi.fn();
vi.mock('../../api/useGetConnectionUsages', () => ({
  default: (...args: unknown[]): unknown => mockUsages(...args),
}));

describe('SubjectClaimChangeWarning', () => {
  it('warns about new users and lists the presentation definitions that use the issuer', () => {
    mockUsages.mockReturnValue({
      data: {
        usages: [
          {resourceType: 'presentationDefinition', id: 'p1', displayName: 'Age check', behaviorOnDelete: 'restrict'},
        ],
      },
    });
    render(<SubjectClaimChangeWarning connectionId="v1" />);

    expect(screen.getByTestId('subject-claim-change-warning')).toHaveTextContent('sign in as new users');
    expect(screen.getByText('Age check')).toBeInTheDocument();
    expect(mockUsages).toHaveBeenCalledWith('vc-issuer', 'v1');
  });

  it('still warns when nothing references the issuer', () => {
    mockUsages.mockReturnValue({data: {usages: []}});
    render(<SubjectClaimChangeWarning connectionId="v1" />);

    expect(screen.getByTestId('subject-claim-change-warning')).toBeInTheDocument();
    expect(screen.queryByRole('listitem')).not.toBeInTheDocument();
  });

  it('keeps the warning and shows the usages failure beside it', () => {
    mockUsages.mockReturnValue({data: undefined, error: new Error('down'), refetch: vi.fn()});
    render(<SubjectClaimChangeWarning connectionId="v1" />);

    expect(screen.getByTestId('subject-claim-change-warning')).toBeInTheDocument();
    expect(screen.getByText('Failed to load the resources that use this connection.')).toBeInTheDocument();
  });
});
