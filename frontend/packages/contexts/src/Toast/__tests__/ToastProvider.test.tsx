// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {act, useEffect} from 'react';
import {createRoot, type Root} from 'react-dom/client';
import {beforeEach, afterEach, describe, expect, it, vi} from 'vitest';
import type {ToastSeverity} from '../ToastContext';
import ToastProvider from '../ToastProvider';
import useToast from '../useToast';

const DEFAULT_DURATION_MS = 6000;
const LONG_DURATION_MS = 12000;

// Long enough for a toast's exit transition to finish and unmount the node.
const EXIT_TRANSITION_MS = 300;

let container: HTMLDivElement;
let root: Root;
let showToast: (message: string, severity?: ToastSeverity, durationMs?: number) => void;

/**
 * Captures the context's showToast so tests can drive the provider the way callers do.
 */
function ToastTrigger() {
  const {showToast: contextShowToast} = useToast();

  useEffect(() => {
    showToast = contextShowToast;
  }, [contextShowToast]);

  return <span data-testid="child">child</span>;
}

function renderProvider(maxToasts?: number): void {
  act(() => {
    root.render(
      <ToastProvider maxToasts={maxToasts}>
        <ToastTrigger />
      </ToastProvider>,
    );
  });
}

function show(message: string, severity?: ToastSeverity, durationMs?: number): void {
  act(() => {
    showToast(message, severity, durationMs);
  });
}

function advance(ms: number): void {
  act(() => {
    vi.advanceTimersByTime(ms);
  });
}

function getAlerts(): HTMLElement[] {
  return Array.from(document.querySelectorAll<HTMLElement>('.MuiAlert-root'));
}

function getAlert(): HTMLElement | null {
  return getAlerts()[0] ?? null;
}

/**
 * A toast stays mounted while it transitions out, so presence alone does not mean
 * it is still up. Once it hides, the alert is faded to `opacity: 0`.
 */
function isVisible(alert: HTMLElement | null | undefined): boolean {
  return alert !== null && alert !== undefined && alert.style.opacity !== '0';
}

function isToastVisible(): boolean {
  return isVisible(getAlert());
}

function getVisibleTexts(): string[] {
  return getAlerts()
    .filter(isVisible)
    .map((alert) => alert.querySelector('.MuiAlert-message')?.textContent ?? '');
}

function getAlertText(): string {
  return getVisibleTexts().at(-1) ?? '';
}

beforeEach(() => {
  vi.useFakeTimers({toFake: ['setTimeout', 'clearTimeout']});
  container = document.createElement('div');
  document.body.appendChild(container);
  root = createRoot(container);
});

afterEach(() => {
  act(() => {
    root.unmount();
  });
  container.remove();
  vi.useRealTimers();
});

describe('ToastProvider', () => {
  it('renders its children and shows no toast until one is requested', () => {
    renderProvider();

    expect(container.querySelector('[data-testid="child"]')?.textContent).toBe('child');
    expect(getAlert()).toBeNull();
  });

  it('shows the requested message', () => {
    renderProvider();
    show('Saved successfully.');

    expect(getAlertText()).toBe('Saved successfully.');
    expect(isToastVisible()).toBe(true);
  });

  it('defaults to the success severity', () => {
    renderProvider();
    show('Saved successfully.');

    expect(getAlert()?.className).toContain('MuiAlert-colorSuccess');
  });

  it('applies the requested severity', () => {
    renderProvider();
    show('Something went wrong.', 'error');

    expect(getAlert()?.className).toContain('MuiAlert-colorError');
  });

  it('stacks a new toast under the one already shown instead of replacing it', () => {
    renderProvider();
    show('Saved successfully.');
    show('Something went wrong.', 'error');

    expect(getVisibleTexts()).toEqual(['Saved successfully.', 'Something went wrong.']);
    expect(getAlerts()[1].className).toContain('MuiAlert-colorError');
  });

  it('drops the oldest toast once more than three are shown', () => {
    renderProvider();
    show('First.');
    show('Second.');
    show('Third.');
    show('Fourth.');

    expect(getVisibleTexts()).toEqual(['Second.', 'Third.', 'Fourth.']);
  });

  it('keeps at most the number of toasts given by maxToasts', () => {
    renderProvider(1);
    show('First.');
    show('Second.');

    expect(getVisibleTexts()).toEqual(['Second.']);
  });

  it('auto hides after the default duration when none is given', () => {
    renderProvider();
    show('Saved successfully.');

    advance(DEFAULT_DURATION_MS - 1);
    expect(isToastVisible()).toBe(true);

    advance(1);
    expect(isToastVisible()).toBe(false);
  });

  it('unmounts the toast once it has transitioned out', () => {
    renderProvider();
    show('Saved successfully.');

    advance(DEFAULT_DURATION_MS);
    // The exit transition is only scheduled once the close has been applied.
    advance(EXIT_TRANSITION_MS);

    expect(getAlert()).toBeNull();
  });

  it('keeps a longer toast up past the default duration and hides it at the requested one', () => {
    renderProvider();
    show('A much longer error message that needs more reading time.', 'error', LONG_DURATION_MS);

    advance(DEFAULT_DURATION_MS);
    expect(isToastVisible()).toBe(true);

    advance(LONG_DURATION_MS - DEFAULT_DURATION_MS - 1);
    expect(isToastVisible()).toBe(true);

    advance(1);
    expect(isToastVisible()).toBe(false);
  });

  it('gives each stacked toast its own duration', () => {
    renderProvider();
    show('Long lived error.', 'error', LONG_DURATION_MS);
    show('Short lived success.');

    advance(DEFAULT_DURATION_MS);
    expect(getVisibleTexts()).toEqual(['Long lived error.']);

    advance(LONG_DURATION_MS - DEFAULT_DURATION_MS);
    expect(getVisibleTexts()).toEqual([]);
  });

  it('gives a toast shown while another is open its own full duration', () => {
    renderProvider();
    show('Application suspended.');

    advance(5000);
    show('Application unsuspended.');

    advance(DEFAULT_DURATION_MS - 1);
    expect(getVisibleTexts()).toEqual(['Application unsuspended.']);

    advance(1);
    expect(getVisibleTexts()).toEqual([]);
  });

  it('dismisses only the toast whose close button is clicked', () => {
    renderProvider();
    show('Saved successfully.');
    show('Something went wrong.', 'error');

    act(() => {
      getAlerts()[0].querySelector<HTMLButtonElement>('.MuiAlert-action button')?.click();
    });

    expect(getVisibleTexts()).toEqual(['Something went wrong.']);
  });

  it('dismisses the toast when the close button is clicked', () => {
    renderProvider();
    show('Saved successfully.');

    const closeButton = document.querySelector<HTMLButtonElement>('.MuiAlert-action button');
    expect(closeButton).not.toBeNull();

    act(() => {
      closeButton?.click();
    });

    expect(isToastVisible()).toBe(false);
  });

  it('pauses the auto hide timer while the pointer is over the toast', () => {
    renderProvider();
    show('A long error the user is still reading.', 'error');

    act(() => {
      getAlert()?.dispatchEvent(new MouseEvent('mouseover', {bubbles: true, relatedTarget: document.body}));
    });
    advance(DEFAULT_DURATION_MS * 2);

    expect(isToastVisible()).toBe(true);
  });

  it('closes the toast when Escape is pressed', () => {
    renderProvider();
    show('Saved successfully.');

    act(() => {
      document.dispatchEvent(new KeyboardEvent('keydown', {key: 'Escape', bubbles: true}));
    });

    expect(isToastVisible()).toBe(false);
  });

  it('keeps the toast up when the user clicks away from it', () => {
    renderProvider();
    show('Saved successfully.');

    act(() => {
      document.body.dispatchEvent(new MouseEvent('click', {bubbles: true}));
    });

    expect(isToastVisible()).toBe(true);
  });

  it('throws when useToast is used outside a provider', () => {
    expect(() => {
      act(() => {
        root.render(<ToastTrigger />);
      });
    }).toThrow('useToast must be used within a ToastProvider');
  });
});
