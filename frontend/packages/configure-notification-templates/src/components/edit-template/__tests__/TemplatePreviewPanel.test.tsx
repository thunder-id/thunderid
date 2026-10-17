// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import userEvent from '@testing-library/user-event';
import type {TemplateWarning} from '@thunderid/configure-design';
import {render, renderHook, screen} from '@thunderid/test-utils';
import {useTranslation} from 'react-i18next';
import {describe, expect, it, vi, beforeAll, beforeEach} from 'vitest';
import TemplatePreviewPanel from '@/components/edit-template/TemplatePreviewPanel';
import {CONTEXT_TOKEN_KEYS, DESIGN_TOKEN_KEYS} from '@/constants/template-tokens';

interface UseGetThemeResult {
  data?: {theme?: Record<string, unknown>};
  isLoading?: boolean;
  isError?: boolean;
}

const {mockUseGetTheme, mockPreview, mockUseTemplateWarnings} = vi.hoisted(() => ({
  mockUseGetTheme: vi.fn<(id: string) => UseGetThemeResult>(),
  mockPreview: vi.fn(),
  mockUseTemplateWarnings: vi.fn<(options: unknown) => TemplateWarning[]>(),
}));

// Stub the shared preview and warnings hook so the panel's own wiring (selectors → preview props,
// hook result → onWarningsChange) is asserted in isolation, without exercising token resolution again.
vi.mock('@thunderid/configure-design', () => ({
  NotificationTemplatePreview: (props: Record<string, unknown>) => {
    mockPreview(props);
    return (
      <div data-testid="preview" data-color-scheme={String(props.colorScheme)} data-locale={String(props.locale)} />
    );
  },
  useTemplateWarnings: (options: unknown) => mockUseTemplateWarnings(options),
}));

vi.mock('@thunderid/design', () => ({
  useGetThemes: () => ({
    data: {themes: [{id: 'theme-1', displayName: 'Acrylic Orange'}]},
    isLoading: false,
  }),
  useGetTheme: (id: string) => mockUseGetTheme(id),
}));

vi.mock('@thunderid/i18n', () => ({
  I18nDefaultConstants: {FALLBACK_LANGUAGE: 'en-US'},
  useGetLanguages: () => ({data: {languages: ['fr-FR']}, isLoading: false}),
  getDisplayNameForCode: (code: string) => `Language(${code})`,
  toFlagEmoji: (code: string) => `Flag(${code})`,
}));

const warnings: TemplateWarning[] = [{field: 'body', severity: 'error', code: 'unsupported', token: '{{meta(x)}}'}];

const defaultProps = {
  channel: 'email' as const,
  subject: 'Hello',
  body: '<p>Body</p>',
  colorScheme: 'light' as const,
};

describe('TemplatePreviewPanel', () => {
  let t: (key: string) => string;

  beforeAll(() => {
    ({t} = renderHook(() => useTranslation()).result.current);
  });

  beforeEach(() => {
    vi.clearAllMocks();
    mockUseGetTheme.mockReturnValue({data: undefined});
    mockUseTemplateWarnings.mockReturnValue(warnings);
  });

  async function selectTheme(): Promise<void> {
    const user = userEvent.setup();
    await user.click(screen.getByText(t('notificationTemplates:editor.preview.designThemeNone')));
    await user.click(screen.getByRole('option', {name: 'Acrylic Orange'}));
  }

  describe('Email channel', () => {
    it('renders both the language and design-theme selectors', () => {
      render(<TemplatePreviewPanel {...defaultProps} />);

      expect(screen.getByText(t('notificationTemplates:editor.preview.language'))).toBeInTheDocument();
      expect(screen.getByText(t('notificationTemplates:editor.preview.designTheme'))).toBeInTheDocument();
    });

    it('passes the body, color scheme and default locale to the preview', () => {
      render(<TemplatePreviewPanel {...defaultProps} colorScheme="dark" />);

      expect(mockPreview).toHaveBeenCalledWith(
        expect.objectContaining({channel: 'email', body: '<p>Body</p>', colorScheme: 'dark', locale: 'en-US'}),
      );
    });

    it('computes the warnings for the default locale and reports them', () => {
      const onWarningsChange = vi.fn();
      render(<TemplatePreviewPanel {...defaultProps} onWarningsChange={onWarningsChange} />);

      expect(mockUseTemplateWarnings).toHaveBeenCalledWith({
        channel: 'email',
        subject: 'Hello',
        body: '<p>Body</p>',
        locale: 'en-US',
        contextKeys: CONTEXT_TOKEN_KEYS,
        designKeys: DESIGN_TOKEN_KEYS,
      });
      expect(onWarningsChange).toHaveBeenLastCalledWith(warnings);
    });

    it('keeps reporting the warnings while the selected theme loads', async () => {
      mockUseGetTheme.mockImplementation((id: string) => (id ? {isLoading: true} : {data: undefined}));
      const onWarningsChange = vi.fn();
      render(<TemplatePreviewPanel {...defaultProps} onWarningsChange={onWarningsChange} />);

      await selectTheme();

      expect(mockPreview).toHaveBeenLastCalledWith(expect.objectContaining({theme: null}));
      expect(onWarningsChange).not.toHaveBeenCalledWith([]);
      expect(onWarningsChange).toHaveBeenLastCalledWith(warnings);
    });

    it('keeps reporting the warnings when the selected theme fails to load', async () => {
      mockUseGetTheme.mockImplementation((id: string) => (id ? {isError: true} : {data: undefined}));
      const onWarningsChange = vi.fn();
      render(<TemplatePreviewPanel {...defaultProps} onWarningsChange={onWarningsChange} />);

      await selectTheme();

      expect(screen.getByRole('alert')).toBeInTheDocument();
      expect(screen.queryByTestId('preview')).not.toBeInTheDocument();
      expect(onWarningsChange).not.toHaveBeenCalledWith([]);
      expect(onWarningsChange).toHaveBeenLastCalledWith(warnings);
    });

    it('resolves and forwards the selected theme to the preview', async () => {
      mockUseGetTheme.mockReturnValue({data: {theme: {colorSchemes: {light: {palette: {}}}}}});
      render(<TemplatePreviewPanel {...defaultProps} />);

      await selectTheme();

      expect(mockUseGetTheme).toHaveBeenCalledWith('theme-1');
      expect(mockPreview).toHaveBeenLastCalledWith(
        expect.objectContaining({theme: {colorSchemes: {light: {palette: {}}}}}),
      );
    });
  });

  describe('SMS channel', () => {
    it('renders the language selector but not the design-theme selector', () => {
      render(<TemplatePreviewPanel {...defaultProps} channel="sms" subject={undefined} />);

      expect(screen.getByText(t('notificationTemplates:editor.preview.language'))).toBeInTheDocument();
      expect(screen.queryByText(t('notificationTemplates:editor.preview.designTheme'))).not.toBeInTheDocument();
    });
  });
});
