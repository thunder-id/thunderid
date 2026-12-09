// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {render, screen, userEvent} from '@thunderid/test-utils';
import {describe, it, expect} from 'vitest';
import InvitationStatusIndicator from '../InvitationStatusIndicator';

describe('InvitationStatusIndicator', () => {
  it('explains an expired invitation', async () => {
    render(<InvitationStatusIndicator status="EXPIRED" />);

    await userEvent.hover(screen.getByRole('img', {name: 'Expired'}));

    expect(await screen.findByText('Its validity passed before the invitee accepted.')).toBeInTheDocument();
  });

  it('explains a replaced invitation', async () => {
    render(<InvitationStatusIndicator status="EXPIRED" replaced />);

    await userEvent.hover(screen.getByRole('img', {name: 'Expired'}));

    expect(await screen.findByText('A newer invitation to the same contact replaced it.')).toBeInTheDocument();
  });
});
