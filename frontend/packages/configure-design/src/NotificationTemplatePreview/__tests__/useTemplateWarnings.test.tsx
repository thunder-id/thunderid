// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {renderHook} from '@thunderid/test-utils';
import {describe, it, expect, vi, beforeEach} from 'vitest';
import useTemplateWarnings from '../useTemplateWarnings';

interface UseGetTranslationsResult {
  data: {translations: Record<string, Record<string, string>>} | undefined;
  isSuccess: boolean;
}

const {mockUseGetTranslations} = vi.hoisted(() => ({
  mockUseGetTranslations: vi.fn<(options: unknown) => UseGetTranslationsResult>(),
}));

vi.mock('@thunderid/i18n', () => ({
  useGetTranslations: (options: unknown) => mockUseGetTranslations(options),
}));

function setTranslations(notification: Record<string, string> = {}, isSuccess = true): void {
  mockUseGetTranslations.mockReturnValue({data: {translations: {notification}}, isSuccess});
}

describe('useTemplateWarnings', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    setTranslations();
  });

  it('fetches the notification translations for the locale', () => {
    renderHook(() => useTemplateWarnings({channel: 'email', body: 'hi', locale: 'fr-FR'}));

    expect(mockUseGetTranslations).toHaveBeenCalledWith({language: 'fr-FR', namespace: 'notification', enabled: true});
  });

  it('does not fetch translations without a locale', () => {
    renderHook(() => useTemplateWarnings({channel: 'email', body: 'hi'}));

    expect(mockUseGetTranslations).toHaveBeenCalledWith({language: '', namespace: 'notification', enabled: false});
  });

  it('returns no warnings for supported, resolvable tokens', () => {
    setTranslations({'otp.subject': 'Your verification code'});

    const {result} = renderHook(() =>
      useTemplateWarnings({
        channel: 'email',
        subject: '{{t(otp.subject)}}',
        body: '<p>{{ctx(otpCode)}}</p>',
        locale: 'en-US',
        contextKeys: new Set(['otpCode']),
      }),
    );

    expect(result.current).toEqual([]);
  });

  it('warns about an unsupported token', () => {
    const {result} = renderHook(() =>
      useTemplateWarnings({channel: 'email', body: '{{meta(application.name)}}', locale: 'en-US'}),
    );

    expect(result.current).toEqual([
      {field: 'body', severity: 'error', code: 'unsupported', token: '{{meta(application.name)}}'},
    ]);
  });

  it('warns when a design token is used in the subject', () => {
    const {result} = renderHook(() =>
      useTemplateWarnings({channel: 'email', subject: '{{design(palette.primary.main)}}', body: 'hi', locale: 'en-US'}),
    );

    expect(result.current).toEqual([
      {field: 'subject', severity: 'error', code: 'designNotAllowed', token: '{{design(palette.primary.main)}}'},
    ]);
  });

  it('warns when a translation has no value for the locale', () => {
    const {result} = renderHook(() =>
      useTemplateWarnings({channel: 'email', body: '{{t(missing.key)}}', locale: 'en-US'}),
    );

    expect(result.current).toEqual([
      {field: 'body', severity: 'error', code: 'missingTranslation', token: '{{t(missing.key)}}'},
    ]);
  });

  it('warns when an unknown context token is used', () => {
    const {result} = renderHook(() =>
      useTemplateWarnings({
        channel: 'email',
        body: '{{ctx(unknownKey)}}',
        locale: 'en-US',
        contextKeys: new Set(['otpCode']),
      }),
    );

    expect(result.current).toEqual([
      {field: 'body', severity: 'error', code: 'unknownContext', token: '{{ctx(unknownKey)}}'},
    ]);
  });

  it('leaves ctx tokens unchecked when no context catalog is provided', () => {
    const {result} = renderHook(() =>
      useTemplateWarnings({channel: 'email', body: '{{ctx(unknownKey)}}', locale: 'en-US'}),
    );

    expect(result.current).toEqual([]);
  });

  it('suppresses missing-translation warnings until translations have loaded', () => {
    // Fetch still in flight: translations empty and not yet successful.
    setTranslations({}, false);

    const {result} = renderHook(() =>
      useTemplateWarnings({channel: 'email', body: '{{t(missing.key)}}', locale: 'en-US'}),
    );

    expect(result.current).toEqual([]);
  });

  it('clears the warnings once a bad token is fixed', () => {
    const {result, rerender} = renderHook(
      ({body}: {body: string}) => useTemplateWarnings({channel: 'email', body, locale: 'en-US'}),
      {initialProps: {body: '{{meta(x)}}'}},
    );
    expect(result.current).toEqual([{field: 'body', severity: 'error', code: 'unsupported', token: '{{meta(x)}}'}]);

    rerender({body: '{{ctx(otpCode)}}'});

    expect(result.current).toEqual([]);
  });

  it('returns the same list while its inputs are unchanged', () => {
    const {result, rerender} = renderHook(() =>
      useTemplateWarnings({channel: 'email', body: '{{meta(x)}}', locale: 'en-US'}),
    );
    const first = result.current;

    rerender();

    expect(result.current).toBe(first);
  });
});
