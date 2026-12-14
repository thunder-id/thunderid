// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {render, cleanup} from '@testing-library/react';
import {Button, Fab, LinearProgress, Link, OxygenUIThemeProvider} from '@wso2/oxygen-ui';
import type {ReactNode} from 'react';
import {afterEach, describe, expect, it} from 'vitest';
import DefaultTheme from '../DefaultTheme';

// Normalize any CSS color to its `rgb(...)` form so hex and rgb values compare equal.
function toRgb(color: string): string {
  const probe = document.createElement('span');
  probe.style.color = color;
  document.body.appendChild(probe);
  const resolved = getComputedStyle(probe).color;
  probe.remove();
  return resolved;
}

// The "r g b" channel MUI stores for alpha tints: the colour's red, green and blue in decimals. Oxygen gives some
// of its colours as rgb() rather than hex, so either form is read.
function channelOf(color: string): string {
  const rgb = /^rgba?\((\d+),\s*(\d+),\s*(\d+)/.exec(color);
  if (rgb) {
    return `${rgb[1]} ${rgb[2]} ${rgb[3]}`;
  }
  const n = parseInt(color.slice(1), 16);
  return `${(n >> 16) & 255} ${(n >> 8) & 255} ${n & 255}`;
}

const PALETTE_COLORS = ['primary', 'secondary', 'error', 'warning', 'info', 'success'] as const;
const CHANNEL_VARIANTS = ['main', 'light', 'dark'] as const;

// Oxygen's frozen orange primary channel — what mainChannel resolves to if override is dropped.
const OXYGEN_ORANGE_CHANNEL = '255 115 0';

interface PaletteColor {
  main: string;
  light?: string;
  dark?: string;
  mainChannel?: string;
  lightChannel?: string;
  darkChannel?: string;
}

function palette(scheme: 'light' | 'dark'): Record<(typeof PALETTE_COLORS)[number], PaletteColor> {
  const {colorSchemes} = DefaultTheme as unknown as {
    colorSchemes: Record<'light' | 'dark', {palette: Record<(typeof PALETTE_COLORS)[number], PaletteColor>}>;
  };
  return colorSchemes[scheme].palette;
}

// createOxygenTheme merges our palette over Oxygen's base but doesn't recompute the baked
// channels, so each must be set explicitly or MUI tints resolve to Oxygen's defaults. Asserting
// each channel against its own colour keeps this robust to future colour changes.
describe('DefaultTheme transparent-tint channels', () => {
  afterEach(() => {
    cleanup();
  });

  it('derives every colour channel from its own hex, not the Oxygen defaults', () => {
    (['light', 'dark'] as const).forEach((scheme) => {
      const colors = palette(scheme);

      PALETTE_COLORS.flatMap((name) =>
        CHANNEL_VARIANTS.filter((variant) => typeof colors[name][variant] === 'string').map((variant) => ({
          actual: colors[name][`${variant}Channel`],
          expected: channelOf(colors[name][variant]!),
        })),
      ).forEach(({actual, expected}) => {
        expect(actual).toBe(expected);
      });

      expect(colors.primary.mainChannel).not.toBe(OXYGEN_ORANGE_CHANNEL);
    });
  });

  it('resolves a primary-tinted surface to primary.main at runtime', () => {
    const {container} = render(
      <OxygenUIThemeProvider
        themes={[{key: 'default', label: 'Default Theme', theme: DefaultTheme}]}
        initialTheme="default"
      >
        <div data-testid="tint" style={{backgroundColor: 'rgba(var(--oxygen-palette-primary-mainChannel) / 1)'}} />
      </OxygenUIThemeProvider>,
    );

    const tint = container.querySelector('[data-testid="tint"]');
    expect(tint).not.toBeNull();

    const bg = toRgb(getComputedStyle(tint!).backgroundColor);
    expect(bg).toBe(toRgb(palette('light').primary.main));
  });
});

function renderWithTheme(children: ReactNode): ReturnType<typeof render> {
  return render(
    <OxygenUIThemeProvider
      themes={[{key: 'default', label: 'Default Theme', theme: DefaultTheme}]}
      initialTheme="default"
    >
      {children}
    </OxygenUIThemeProvider>,
  );
}

const styleOf = (container: HTMLElement, testId: string): CSSStyleDeclaration =>
  getComputedStyle(container.querySelector(`[data-testid="${testId}"]`)!);

// ThunderID's buttons in place of Oxygen's: the blue gradient on contained primary, which Oxygen fills with a solid
// primary.main that white text misses AA contrast on, and ThunderID's blues where Oxygen would use its orange.
describe('DefaultTheme buttons', () => {
  afterEach(() => {
    cleanup();
  });

  it('fills a contained primary button with the blue gradient and a white label', () => {
    const {container} = renderWithTheme(
      <Button data-testid="contained" variant="contained">
        Save
      </Button>,
    );

    const style = styleOf(container, 'contained');
    expect(style.backgroundImage).toContain('linear-gradient');
    expect(toRgb(style.color)).toBe(toRgb('#ffffff'));
  });

  it("drops the gradient on a disabled contained primary button, for Oxygen's flat disabled fill", () => {
    const {container} = renderWithTheme(
      <Button data-testid="disabled" variant="contained" disabled>
        Save
      </Button>,
    );

    expect(styleOf(container, 'disabled').backgroundImage).toBe('none');
  });

  it("outlines primary and secondary buttons in ThunderID's colours", () => {
    const {container} = renderWithTheme(
      <>
        <Button data-testid="outlined-primary" variant="outlined">
          Edit
        </Button>
        <Button data-testid="outlined-secondary" variant="outlined" color="secondary">
          Edit
        </Button>
        <Button data-testid="text-secondary" variant="text" color="secondary">
          More
        </Button>
        <Button data-testid="contained-secondary" variant="contained" color="secondary">
          Go
        </Button>
      </>,
    );

    const colors = palette('light');
    expect(toRgb(styleOf(container, 'outlined-primary').color)).toBe(toRgb(colors.primary.main));
    expect(toRgb(styleOf(container, 'outlined-primary').borderTopColor)).toBe(toRgb(colors.primary.main));
    expect(toRgb(styleOf(container, 'outlined-secondary').color)).toBe(toRgb(colors.secondary.main));
    expect(toRgb(styleOf(container, 'text-secondary').color)).toBe(toRgb(colors.secondary.main));
    expect(toRgb(styleOf(container, 'contained-secondary').backgroundColor)).toBe(toRgb(colors.secondary.main));
  });

  it('fills a primary Fab with primary.main', () => {
    const {container} = renderWithTheme(
      <Fab data-testid="fab" color="primary" aria-label="Add">
        +
      </Fab>,
    );

    expect(toRgb(styleOf(container, 'fab').backgroundColor)).toBe(toRgb(palette('light').primary.main));
  });
});

describe('DefaultTheme progress and links', () => {
  afterEach(() => {
    cleanup();
  });

  it('draws a primary LinearProgress in primary.main over a faint primary track', () => {
    const {container} = renderWithTheme(<LinearProgress data-testid="progress" variant="determinate" value={50} />);

    const track = container.querySelector<HTMLElement>('[data-testid="progress"]')!;
    const bar = track.querySelector<HTMLElement>('.MuiLinearProgress-bar')!;
    const primary = palette('light').primary;
    expect(getComputedStyle(track).backgroundColor).toBe(
      toRgb(`rgba(${primary.mainChannel!.replace(/ /g, ', ')}, 0.2)`),
    );
    expect(toRgb(getComputedStyle(bar).backgroundColor)).toBe(toRgb(primary.main));
  });

  // On light surfaces Oxygen sets primary text in primary.dark, as primary.main misses WCAG AA contrast there.
  it('colours links primary.dark on light surfaces', () => {
    const {container} = renderWithTheme(
      <Link data-testid="link" href="#docs">
        Docs
      </Link>,
    );

    expect(toRgb(styleOf(container, 'link').color)).toBe(toRgb(palette('light').primary.dark!));
  });
});
