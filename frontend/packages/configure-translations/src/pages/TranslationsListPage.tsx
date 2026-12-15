// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {DocumentTitle, ExternalLink} from '@thunderid/components';
import {useCapabilitiesContext} from '@thunderid/contexts';
import {useLogger} from '@thunderid/logger/react';
import {Button, PageContent, PageTitle} from '@wso2/oxygen-ui';
import {Plus} from '@wso2/oxygen-ui-icons-react';
import {useState, useCallback, type JSX} from 'react';
import {useTranslation} from 'react-i18next';
import {useNavigate} from 'react-router';
import TranslationsList from '@/components/TranslationsList';
import useTranslationRoutes from '@/hooks/useTranslationRoutes';

/**
 * Page that lists all configured translation languages in a data grid.
 *
 * Displays each language with its flag emoji, display name, and BCP 47 code.
 * Provides an "Add Language" action that navigates to the creation wizard, and
 * a per-row actions menu with an "Edit" option that navigates to the edit page
 * for that language.
 *
 * @returns JSX element rendering the translations list page
 *
 * @example
 * ```tsx
 * // Rendered automatically by the router at /translations
 * import TranslationsListPage from './TranslationsListPage';
 *
 * function App() {
 *   return <TranslationsListPage />;
 * }
 * ```
 *
 * @public
 */
export default function TranslationsListPage(): JSX.Element {
  const {t} = useTranslation('translations');
  const [isListEmpty, setIsListEmpty] = useState(false);
  const navigate = useNavigate();
  const logger = useLogger('TranslationsListPage');
  const routes = useTranslationRoutes();
  const {can} = useCapabilitiesContext();

  const handleAddLanguage = useCallback(() => {
    (async (): Promise<void> => {
      await navigate(routes.create());
    })().catch((_error: unknown) => {
      logger.error('Failed to navigate to translation create page', {error: _error});
    });
  }, [navigate, logger, routes]);

  // The create action. While the list is empty it moves from the page title into the empty notice.
  const addAction = can('i18n', 'create') ? (
    <Button variant="contained" startIcon={<Plus size={18} />} onClick={handleAddLanguage}>
      {t('listing.addLanguage')}
    </Button>
  ) : undefined;

  return (
    <PageContent>
      <DocumentTitle title={t('page.title', 'Translations')} />
      <PageTitle>
        <PageTitle.Header>{t('page.title')}</PageTitle.Header>
        <PageTitle.SubHeader>
          {t('page.subtitle')} <ExternalLink docKey="translations" />
        </PageTitle.SubHeader>
        <PageTitle.Actions>{!isListEmpty && addAction}</PageTitle.Actions>
      </PageTitle>

      <TranslationsList emptyAction={addAction} onEmptyChange={setIsListEmpty} />
    </PageContent>
  );
}
