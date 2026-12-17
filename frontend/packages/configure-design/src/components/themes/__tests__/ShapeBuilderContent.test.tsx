// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {render, screen, fireEvent, cleanup} from '@testing-library/react';
import type {Theme} from '@thunderid/design';
import {OxygenUIThemeProvider} from '@wso2/oxygen-ui';
import {describe, it, expect, afterEach, vi} from 'vitest';
import ShapeBuilderContent from '../ShapeBuilderContent';

afterEach(() => {
  cleanup();
});

function renderEditor(draft: Theme): void {
  const onUpdate = vi.fn((updater: (d: Theme) => void) => updater(draft));
  render(
    <OxygenUIThemeProvider>
      <ShapeBuilderContent draft={draft} onUpdate={onUpdate} />
    </OxygenUIThemeProvider>,
  );
}

describe('ShapeBuilderContent', () => {
  it('adds the border radius from the slider to a theme without shape settings', () => {
    const draft = {} as Theme;
    renderEditor(draft);

    fireEvent.change(screen.getByRole('slider'), {target: {value: 12}});

    expect(draft.shape).toEqual({borderRadius: 12});
  });

  it('adds the border radius from a preset to a theme without shape settings', () => {
    const draft = {} as Theme;
    renderEditor(draft);

    fireEvent.click(screen.getByText('16'));

    expect(draft.shape).toEqual({borderRadius: 16});
  });

  it('keeps the other shape settings when the border radius changes', () => {
    const draft = {shape: {borderRadius: 4, extra: 'kept'}} as unknown as Theme;
    renderEditor(draft);

    fireEvent.change(screen.getByRole('slider'), {target: {value: 8}});

    expect(draft.shape).toEqual({borderRadius: 8, extra: 'kept'});
  });
});
