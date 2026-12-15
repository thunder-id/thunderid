// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import useBaseUrl from '@docusaurus/useBaseUrl';
import {Box} from '@wso2/oxygen-ui';
import {useEffect, useState, type JSX} from 'react';
import type {CommunityDaySkyline} from '@site/src/components/CommunityDay';

// Fades out the bottom of the drawing through its reflection, so the skyline dissolves into the background.
const BOTTOM_FADE = 'linear-gradient(to bottom, #000 90%, transparent 100%)';
// Where the landmark sits across the hero on wide screens, as a percentage: right of the title, clear of the text.
const WIDE_LANDMARK_LEFT = 80;
// The widest the drawing gets, in pixels (its size on a 1920px screen). Past this it stops growing, so on very wide
// screens the skyline doesn't tower over the title; it stays centred and its sides fade into the background.
const MAX_WIDTH = 2304;
const SIDE_FADE = 'linear-gradient(to right, transparent, #000 12%, #000 88%, transparent)';
// Dims the skyline in a soft-edged column behind the hero text, so the text stays readable while the skyline still
// shows through. Sized in pixels, so it matches the text column at every screen width.
const TEXT_DIMMING =
  'linear-gradient(to right, #000 calc(50% - 400px), rgb(0 0 0 / 0.45) calc(50% - 290px), rgb(0 0 0 / 0.45) calc(50% + 290px), #000 calc(50% + 400px))';

/**
 * The event city's skyline illustration across the hero, behind the logo and title, with its waterline on the event
 * details card and its main landmark beside the title.
 */
export default function HeroSkyline({
  skyline,
  waterline,
}: {
  skyline: CommunityDaySkyline;
  /** Where the waterline sits, in pixels from the top of the hero. Hidden until known. */
  waterline: number | null;
}): JSX.Element {
  const src = useBaseUrl(skyline.src);
  // Fades the skyline in once the illustration has loaded, instead of letting it paint in progressively.
  const [loaded, setLoaded] = useState(false);

  useEffect(() => {
    const image = new Image();
    image.onload = () => setLoaded(true);
    image.src = src;
  }, [src]);
  const landmarkPercent = skyline.landmarkX * 100;
  // Wide enough that the drawing still reaches both edges of the hero once the landmark is moved beside the title.
  const wideWidth = `${Math.ceil(
    Math.max(100, WIDE_LANDMARK_LEFT / skyline.landmarkX, (100 - WIDE_LANDMARK_LEFT) / (1 - skyline.landmarkX)),
  )}%`;
  // Where the landmark sits across the hero, as a percentage, for a drawing `width` percent of the hero wide: centred
  // where possible, but nudged so the drawing still reaches both edges of the hero.
  const landmarkLeft = (width: number) => {
    const min = 100 - (1 - skyline.landmarkX) * width;
    const max = skyline.landmarkX * width;

    return `${Math.min(Math.max(50, min), max).toFixed(2)}%`;
  };
  // How far the landmark sits from the drawing's left edge at the widest size, in pixels.
  const maxBefore = Math.round(skyline.landmarkX * MAX_WIDTH);

  return (
    <Box
      aria-hidden
      sx={{
        position: 'absolute',
        inset: 0,
        overflow: 'hidden',
        pointerEvents: 'none',
        opacity: loaded && waterline !== null ? 1 : 0,
        transition: 'opacity 0.6s ease',
        maskImage: TEXT_DIMMING,
        WebkitMaskImage: TEXT_DIMMING,
      }}
    >
      <Box
        sx={{
          position: 'absolute',
          top: waterline ?? 0,
          left: {xs: landmarkLeft(220), sm: landmarkLeft(160), md: landmarkLeft(130), lg: `${WIDE_LANDMARK_LEFT}%`},
          transform: `translate(-${landmarkPercent}%, -${skyline.waterlineY * 100}%)`,
          width: {xs: '220%', sm: '160%', md: '130%', lg: `min(${wideWidth}, ${MAX_WIDTH}px)`},
          aspectRatio: skyline.aspectRatio,
          opacity: 0.5,
          backgroundImage: `url(${src})`,
          backgroundSize: '100% 100%',
          backgroundRepeat: 'no-repeat',
          maskImage: BOTTOM_FADE,
          WebkitMaskImage: BOTTOM_FADE,
          // Once the drawing stops growing it no longer reaches both edges, so centre it and fade its sides.
          [`@media (min-width: ${MAX_WIDTH}px)`]: {
            left: `calc(50% + ${maxBefore - MAX_WIDTH / 2}px)`,
            maskImage: `${SIDE_FADE}, ${BOTTOM_FADE}`,
            WebkitMaskImage: `${SIDE_FADE}, ${BOTTOM_FADE}`,
            maskComposite: 'intersect',
            WebkitMaskComposite: 'source-in',
          },
        }}
      />
    </Box>
  );
}
