// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {Box, IconButton, Tooltip, useMediaQuery, useTheme} from '@wso2/oxygen-ui';
import {ChevronLeft, ChevronRight} from '@wso2/oxygen-ui-icons-react';
import {useCallback, useEffect, useRef, useState, type JSX, type ReactNode} from 'react';

/** How much of the visible width one press of an arrow scrolls by. */
const SCROLL_STEP = 0.8;

export interface ScrollStripProps {
  /** What scrolls: the items, wrapped in one element that lays them out on a row as wide as they need. */
  children: ReactNode;
  /** Accessible name and tooltip of the arrow that scrolls back. */
  scrollPreviousLabel: string;
  /** Accessible name and tooltip of the arrow that scrolls forward. */
  scrollNextLabel: string;
  /**
   * Accessible name of the strip. When given, the strip is a region that takes focus while it has more to
   * scroll to, so it can be scrolled from the keyboard. Leave it out when the items take focus themselves.
   */
  ariaLabel?: string;
}

/**
 * A row of items that scrolls sideways when they do not fit. Each side that has more to scroll to fades out
 * and offers an arrow that scrolls that way.
 */
export default function ScrollStrip({
  children,
  scrollPreviousLabel,
  scrollNextLabel,
  ariaLabel = undefined,
}: ScrollStripProps): JSX.Element {
  const theme = useTheme();
  const reduceMotion = useMediaQuery('(prefers-reduced-motion: reduce)');
  const stripRef = useRef<HTMLDivElement>(null);
  const [more, setMore] = useState({previous: false, next: false});

  const measure = useCallback((): void => {
    const strip = stripRef.current;
    if (!strip) {
      return;
    }
    // A pixel of slack absorbs the rounding of fractional scroll positions.
    const previous = strip.scrollLeft > 1;
    const next = strip.scrollLeft + strip.clientWidth < strip.scrollWidth - 1;
    setMore((current) => (current.previous === previous && current.next === next ? current : {previous, next}));
  }, []);

  // Which sides have more changes with the room the strip has and with the size of its items.
  useEffect(() => {
    const strip = stripRef.current;
    if (!strip) {
      return undefined;
    }
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(strip);
    Array.from(strip.children).forEach((child) => observer.observe(child));
    const frame = requestAnimationFrame(measure);
    return (): void => {
      cancelAnimationFrame(frame);
      observer.disconnect();
    };
  }, [measure, children]);

  const scrollable = more.previous || more.next;
  const fade = theme.spacing(3);

  const arrow = (direction: 1 | -1): JSX.Element => {
    const label = direction < 0 ? scrollPreviousLabel : scrollNextLabel;
    return (
      <Tooltip title={label}>
        <IconButton
          size="small"
          aria-label={label}
          onClick={() => {
            const strip = stripRef.current;
            strip?.scrollBy({
              left: direction * strip.clientWidth * SCROLL_STEP,
              behavior: reduceMotion ? 'auto' : 'smooth',
            });
          }}
          sx={{
            position: 'absolute',
            top: '50%',
            transform: 'translateY(-50%)',
            zIndex: 2,
            p: 0.25,
            border: 1,
            borderColor: 'divider',
            bgcolor: 'background.paper',
            ...(direction < 0 ? {left: 0} : {right: 0}),
          }}
        >
          {direction < 0 ? <ChevronLeft size={16} aria-hidden /> : <ChevronRight size={16} aria-hidden />}
        </IconButton>
      </Tooltip>
    );
  };

  return (
    <Box sx={{position: 'relative', display: 'flex', minWidth: 0}}>
      {more.previous && arrow(-1)}
      <Box
        ref={stripRef}
        onScroll={measure}
        role={ariaLabel ? 'region' : undefined}
        aria-label={ariaLabel}
        tabIndex={ariaLabel && scrollable ? 0 : undefined}
        sx={{
          flex: 1,
          minWidth: 0,
          overflowX: 'auto',
          scrollbarWidth: 'none',
          '&::-webkit-scrollbar': {display: 'none'},
          // Fades each side that has more to scroll to. A mask, so it works on any background.
          maskImage: `linear-gradient(to right, ${more.previous ? 'transparent' : 'black'}, black ${fade}, black calc(100% - ${fade}), ${more.next ? 'transparent' : 'black'})`,
        }}
      >
        {children}
      </Box>
      {more.next && arrow(1)}
    </Box>
  );
}
