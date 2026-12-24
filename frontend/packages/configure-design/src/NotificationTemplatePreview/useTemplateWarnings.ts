// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useGetTranslations} from '@thunderid/i18n';
import {useMemo} from 'react';
import {
  collectWarnings,
  NOTIFICATION_NAMESPACE,
  type NotificationChannel,
  type TemplateWarning,
} from './templateTokens';

export interface UseTemplateWarningsOptions {
  channel: NotificationChannel;
  /** Raw subject (email only), placeholders intact. */
  subject?: string;
  /** Raw body, placeholders intact. */
  body: string;
  /** Locale the {{t(key)}} tokens are checked against; unset → missing-translation warnings are skipped. */
  locale?: string;
  /** ctx keys the runtime can inject; a {{ctx(key)}} outside this set is flagged. Unset → unchecked. */
  contextKeys?: ReadonlySet<string>;
  /** design keys the editor offers; a {{design(key)}} outside this set is flagged. Unset → unchecked. */
  designKeys?: ReadonlySet<string>;
}

/**
 * Tokens in a notification template that won't render (see `collectWarnings`). Independent of the
 * theme, so callers can show them on their fields whatever state the preview is in.
 */
export default function useTemplateWarnings({
  channel,
  subject = undefined,
  body,
  locale = undefined,
  contextKeys = undefined,
  designKeys = undefined,
}: UseTemplateWarningsOptions): TemplateWarning[] {
  // Same query as NotificationTemplatePreview, so both share the cached translations.
  const {data: translationsData, isSuccess: translationsLoaded} = useGetTranslations({
    language: locale ?? '',
    namespace: NOTIFICATION_NAMESPACE,
    enabled: Boolean(locale),
  });
  const translations = useMemo(
    () => translationsData?.translations?.[NOTIFICATION_NAMESPACE] ?? {},
    [translationsData],
  );

  // Until translations have loaded (or when no locale is set), every {{t(key)}} would look missing;
  // suppress those warnings so the fields don't flash false errors on load or language switch.
  const skipMissingTranslation = !translationsLoaded;

  return useMemo(
    () => collectWarnings({subject, body, channel, translations, contextKeys, designKeys, skipMissingTranslation}),
    [subject, body, channel, translations, contextKeys, designKeys, skipMissingTranslation],
  );
}
