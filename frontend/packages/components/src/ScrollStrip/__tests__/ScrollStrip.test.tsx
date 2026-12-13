// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {fireEvent, render, screen, waitFor} from '@thunderid/test-utils';
import {Box} from '@wso2/oxygen-ui';
import {afterEach, describe, expect, it, vi} from 'vitest';
import ScrollStrip from '../ScrollStrip';

const row = (count: number) => (
  <Box data-testid="row" sx={{display: 'flex', gap: 1, width: 'max-content'}}>
    {Array.from({length: count}, (_, index) => (
      <Box key={index} sx={{width: 40, height: 20, flexShrink: 0}}>
        {index}
      </Box>
    ))}
  </Box>
);

const strip = (count: number, width: number, named = true) => (
  <Box sx={{width}}>
    <ScrollStrip
      ariaLabel={named ? 'Items' : undefined}
      scrollPreviousLabel="Scroll back"
      scrollNextLabel="Scroll forward"
    >
      {row(count)}
    </ScrollStrip>
  </Box>
);

describe('ScrollStrip', () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('offers no arrows and takes no focus when every item fits', async () => {
    render(strip(2, 400));
    const region = screen.getByRole('region', {name: 'Items'});

    await waitFor(() => expect(region).not.toHaveAttribute('tabindex'));
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
  });

  it('offers an arrow on each side that has more to scroll to', async () => {
    render(strip(10, 100));
    const region = screen.getByRole('region', {name: 'Items'});

    expect(region).toHaveAttribute('tabindex', '0');
    expect(await screen.findByRole('button', {name: 'Scroll forward'})).toBeInTheDocument();
    expect(screen.queryByRole('button', {name: 'Scroll back'})).not.toBeInTheDocument();

    region.scrollLeft = region.scrollWidth;
    fireEvent.scroll(region);

    expect(await screen.findByRole('button', {name: 'Scroll back'})).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole('button', {name: 'Scroll forward'})).not.toBeInTheDocument());
  });

  it('scrolls by most of its visible width, smoothly, when an arrow is pressed', async () => {
    render(strip(10, 100));
    const region = screen.getByRole('region', {name: 'Items'});
    const scrollBy = vi.spyOn(region, 'scrollBy');

    fireEvent.click(await screen.findByRole('button', {name: 'Scroll forward'}));

    expect(scrollBy).toHaveBeenCalledWith({left: region.clientWidth * 0.8, behavior: 'smooth'});
  });

  it('scrolls back when the back arrow is pressed', async () => {
    render(strip(10, 100));
    const region = screen.getByRole('region', {name: 'Items'});
    region.scrollLeft = region.scrollWidth;
    fireEvent.scroll(region);
    const scrollBy = vi.spyOn(region, 'scrollBy');

    fireEvent.click(await screen.findByRole('button', {name: 'Scroll back'}));

    expect(scrollBy).toHaveBeenCalledWith({left: -region.clientWidth * 0.8, behavior: 'smooth'});
  });

  it('scrolls without animation when reduced motion is asked for', async () => {
    const matchMedia = window.matchMedia.bind(window);
    vi.spyOn(window, 'matchMedia').mockImplementation((query: string) =>
      query === '(prefers-reduced-motion: reduce)'
        ? ({
            matches: true,
            media: query,
            onchange: null,
            addEventListener: vi.fn(),
            removeEventListener: vi.fn(),
            addListener: vi.fn(),
            removeListener: vi.fn(),
            dispatchEvent: vi.fn(),
          } as MediaQueryList)
        : matchMedia(query),
    );
    render(strip(10, 100));
    const region = screen.getByRole('region', {name: 'Items'});
    const scrollBy = vi.spyOn(region, 'scrollBy');

    fireEvent.click(await screen.findByRole('button', {name: 'Scroll forward'}));

    expect(scrollBy).toHaveBeenCalledWith({left: region.clientWidth * 0.8, behavior: 'auto'});
  });

  it('hides the arrow icons from assistive technology', async () => {
    render(strip(10, 100));

    const arrow = await screen.findByRole('button', {name: 'Scroll forward'});

    expect(arrow.querySelector('svg')).toHaveAttribute('aria-hidden', 'true');
  });

  it('shows the arrow label in a tooltip on hover', async () => {
    render(strip(10, 100));

    fireEvent.mouseOver(await screen.findByRole('button', {name: 'Scroll forward'}));

    expect(await screen.findByRole('tooltip')).toHaveTextContent('Scroll forward');
  });

  it('updates its arrows when the room it has changes', async () => {
    const {rerender} = render(strip(10, 100));
    expect(await screen.findByRole('button', {name: 'Scroll forward'})).toBeInTheDocument();

    rerender(strip(10, 1000));

    await waitFor(() => expect(screen.queryByRole('button')).not.toBeInTheDocument());
  });

  it('is not a focusable region when it has no name', async () => {
    render(strip(10, 100, false));

    expect(await screen.findByRole('button', {name: 'Scroll forward'})).toBeInTheDocument();
    expect(screen.queryByRole('region')).not.toBeInTheDocument();
    expect(screen.getByTestId('row').parentElement).not.toHaveAttribute('tabindex');
  });

  it('stops watching its size when it is removed', () => {
    const disconnect = vi.spyOn(ResizeObserver.prototype, 'disconnect');
    const {unmount} = render(strip(10, 100));

    unmount();

    expect(disconnect).toHaveBeenCalled();
  });
});
