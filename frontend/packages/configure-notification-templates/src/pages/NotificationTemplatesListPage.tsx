// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {DocumentTitle} from '@thunderid/components';
import {useProjectScope} from '@thunderid/configure-projects';
import {useCapabilitiesContext} from '@thunderid/contexts';
import {useLogger} from '@thunderid/logger/react';
import {Button, PageContent, PageTitle} from '@wso2/oxygen-ui';
import {Plus} from '@wso2/oxygen-ui-icons-react';
import {useState, type JSX} from 'react';
import {useTranslation} from 'react-i18next';
import {Navigate, useNavigate, useParams} from 'react-router';
import NotificationTemplatesList from '../components/NotificationTemplatesList';
import useNotificationTemplateRoutes from '../hooks/useNotificationTemplateRoutes';
import {isNotificationChannel} from '../models/notification-template';

/**
 * Props for the {@link NotificationTemplatesListPage} component.
 *
 * @public
 */
export interface NotificationTemplatesListPageProps {
  /**
   * Whether a template is created in a project only. When set, a template can be created inside a selected
   * project and not outside one.
   */
  createInProjectsOnly?: boolean;
}

/**
 * Landing page for a single notification channel's templates. The channel is read from the
 * `:channel` route parameter; the Email and SMS variants are reached from the sidebar.
 *
 * @public
 */
export default function NotificationTemplatesListPage({
  createInProjectsOnly = false,
}: NotificationTemplatesListPageProps): JSX.Element {
  const {t} = useTranslation('notificationTemplates');
  const [isListEmpty, setIsListEmpty] = useState(false);
  const navigate = useNavigate();
  const logger = useLogger('NotificationTemplatesListPage');
  const routes = useNotificationTemplateRoutes();
  const {can} = useCapabilitiesContext();
  const {channel: channelParam} = useParams<{channel: string}>();
  const channel = isNotificationChannel(channelParam) ? channelParam : 'email';
  const {projectId} = useProjectScope();
  const canCreate = !createInProjectsOnly || Boolean(projectId);

  const handleCreate = (): void => {
    (async (): Promise<void> => {
      await navigate(routes.notificationTemplates.create(channel));
    })().catch((error: unknown) => {
      logger.error('Failed to navigate to create notification template page', {error, channel});
    });
  };

  const title =
    channel === 'email' ? t('listing.title.email', 'Email templates') : t('listing.title.sms', 'SMS templates');
  const subtitle =
    channel === 'email'
      ? t('listing.subtitle.email', 'Create, customize, and localize the email notifications your applications send.')
      : t('listing.subtitle.sms', 'Create, customize, and localize the SMS notifications your applications send.');

  // An unknown channel segment (e.g. /notification-templates/foo) is not a real page; send it to the
  // canonical list rather than silently rendering the email channel under a bogus URL.
  if (!isNotificationChannel(channelParam)) {
    return <Navigate to={routes.notificationTemplates.list()} replace />;
  }

  // The create action. While the list is empty it moves from the page title into the empty notice.
  const addAction = (
    <Button
      data-testid="notification-template-add-button"
      variant="contained"
      startIcon={<Plus size={18} />}
      onClick={handleCreate}
    >
      {t('listing.addTemplate', 'New template')}
    </Button>
  );

  return (
    <PageContent>
      <DocumentTitle title={title} />
      <PageTitle>
        <PageTitle.Header>{title}</PageTitle.Header>
        <PageTitle.SubHeader>{subtitle}</PageTitle.SubHeader>
        {canCreate && can('notificationtemplate', 'create') && (
          <PageTitle.Actions>{!isListEmpty && addAction}</PageTitle.Actions>
        )}
      </PageTitle>

      {/* Keyed by channel so switching Email↔SMS remounts the list, resetting pagination and any
          pending delete rather than carrying the previous channel's page index over. */}
      <NotificationTemplatesList
        key={channel}
        channel={channel}
        emptyAction={addAction}
        onEmptyChange={setIsListEmpty}
      />
    </PageContent>
  );
}
