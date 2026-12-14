// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {CapabilitiesProvider} from '@thunderid/contexts';
import {render, screen} from '@thunderid/test-utils';
import {describe, expect, it} from 'vitest';
import QuickActionsCard from '../QuickActionsCard';

describe('QuickActionsCard', () => {
  it('opens Create version on the Deploy page with its dialog asked for', () => {
    render(<QuickActionsCard withRuntimes canRegister />);

    expect(screen.getByTestId('organization-action-create-version')).toHaveAttribute('href', '/deploy?capture=1');
    expect(screen.getByTestId('organization-action-deploy')).toHaveAttribute('href', '/deploy');
    expect(screen.getByTestId('organization-action-register-runtime')).toHaveTextContent('Add a runtime to deploy to');
  });

  it('offers Create version only to an admin who may create one', () => {
    render(
      <CapabilitiesProvider capabilities={{can: (resource) => resource !== 'configversion', isLoading: false}}>
        <QuickActionsCard withRuntimes canRegister={false} />
      </CapabilitiesProvider>,
    );

    expect(screen.queryByTestId('organization-action-create-version')).not.toBeInTheDocument();
    expect(screen.getByTestId('organization-action-deploy')).toBeInTheDocument();
  });
});
