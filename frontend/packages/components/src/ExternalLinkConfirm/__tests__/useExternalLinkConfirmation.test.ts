// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {act, renderHook} from '@testing-library/react';
import {describe, it, expect, vi, beforeEach, afterEach} from 'vitest';
import useExternalLinkConfirmation from '../useExternalLinkConfirmation';

const {mockTrack} = vi.hoisted(() => ({
  mockTrack: vi.fn<(name: string, data?: Record<string, string>) => void>(),
}));

vi.mock('@thunderid/react', () => ({
  useThunderID: () => ({telemetry: {track: mockTrack}}),
}));

describe('useExternalLinkConfirmation', () => {
  beforeEach(() => {
    vi.spyOn(window, 'open').mockImplementation(() => null);
    mockTrack.mockReset();
  });

  afterEach(() => {
    vi.mocked(window.open).mockRestore();
  });

  it('starts closed with no pending URL', () => {
    const {result} = renderHook(() => useExternalLinkConfirmation());

    expect(result.current.isOpen).toBe(false);
    expect(result.current.pendingUrl).toBeUndefined();
  });

  it('opens with the requested URL', () => {
    const {result} = renderHook(() => useExternalLinkConfirmation());

    act(() => result.current.requestNavigation('https://example.com'));

    expect(result.current.isOpen).toBe(true);
    expect(result.current.pendingUrl).toBe('https://example.com');
  });

  it('opens the URL and closes on confirm', () => {
    const {result} = renderHook(() => useExternalLinkConfirmation());

    act(() => result.current.requestNavigation('https://example.com'));
    act(() => result.current.confirm());

    expect(window.open).toHaveBeenCalledWith('https://example.com', '_blank', 'noopener,noreferrer');
    expect(result.current.isOpen).toBe(false);
    expect(result.current.pendingUrl).toBeUndefined();
  });

  it('closes without opening the URL on cancel', () => {
    const {result} = renderHook(() => useExternalLinkConfirmation());

    act(() => result.current.requestNavigation('https://example.com'));
    act(() => result.current.cancel());

    expect(window.open).not.toHaveBeenCalled();
    expect(result.current.isOpen).toBe(false);
    expect(result.current.pendingUrl).toBeUndefined();
  });

  it('reports a confirmed link as link.open, and nothing when cancelled', () => {
    const {result} = renderHook(() => useExternalLinkConfirmation());

    act(() => result.current.requestNavigation('https://example.com/docs/a1'));
    act(() => result.current.cancel());
    expect(mockTrack).not.toHaveBeenCalled();

    act(() => result.current.requestNavigation('https://example.com/docs/a1'));
    act(() => result.current.confirm());
    expect(mockTrack).toHaveBeenCalledWith('link.open', {host: 'example.com', path: '/docs/{id}'});
  });

  it('uses the given report instead of link.open', () => {
    const onOpen = vi.fn<(url: string) => void>();
    const {result} = renderHook(() => useExternalLinkConfirmation({onOpen}));

    act(() => result.current.requestNavigation('https://example.com'));
    act(() => result.current.confirm());

    expect(onOpen).toHaveBeenCalledWith('https://example.com');
    expect(mockTrack).not.toHaveBeenCalled();
  });
});
