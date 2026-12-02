// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {renderHook} from '@testing-library/react';
import {describe, it, expect, vi, beforeEach} from 'vitest';
import useReportExternalLink from '../useReportExternalLink';

const {mockTrack} = vi.hoisted(() => ({
  mockTrack: vi.fn<(name: string, data?: Record<string, string>) => void>(),
}));

vi.mock('@thunderid/react', () => ({
  useThunderID: () => ({telemetry: {track: mockTrack}}),
}));

describe('useReportExternalLink', () => {
  beforeEach(() => {
    mockTrack.mockReset();
  });

  it('reports the host and the path with only a plain first segment kept', () => {
    const {result} = renderHook(() => useReportExternalLink());

    result.current('https://thunderid.dev/docs/next/guides/users?tab=1#top');
    result.current('https://gate.example.com/u-12ab/settings');

    expect(mockTrack.mock.calls).toEqual([
      ['link.open', {host: 'thunderid.dev', path: '/docs/{id}/{id}/{id}'}],
      ['link.open', {host: 'gate.example.com', path: '/{id}/{id}'}],
    ]);
  });

  it("reports nothing for the console's own origin, another scheme or an invalid URL", () => {
    const {result} = renderHook(() => useReportExternalLink());

    result.current(`${window.location.origin}/console/users`);
    result.current('mailto:admin@example.com');
    result.current('http://[');

    expect(mockTrack).not.toHaveBeenCalled();
  });
});
