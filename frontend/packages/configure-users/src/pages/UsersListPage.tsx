// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {DocumentTitle, ExternalLink} from '@thunderid/components';
import {useCapabilitiesContext} from '@thunderid/contexts';
import {useLogger} from '@thunderid/logger/react';
import {Button, PageContent, PageTitle, Tab, Tabs} from '@wso2/oxygen-ui';
import {Plus} from '@wso2/oxygen-ui-icons-react';
import type {JSX, ReactNode} from 'react';
import {useTranslation} from 'react-i18next';
import {useNavigate, useSearchParams} from 'react-router';
import InvitationsList from '../components/InvitationsList';
import UsersList from '../components/UsersList';
import useUserRoutes from '../hooks/useUserRoutes';

export interface UsersListPageProps {
  /** The page's title, "Users" otherwise, for a console whose users are of one kind, such as administrators. */
  title?: string;
  /** Shown above the list, such as what the users are for. */
  notice?: ReactNode;
  /** Adds an Invitations tab beside the users list, for a server that serves the invitation API. */
  showInvitations?: boolean;
}

export default function UsersListPage({
  title = undefined,
  notice = undefined,
  showInvitations = false,
}: UsersListPageProps = {}): JSX.Element {
  const navigate = useNavigate();
  const {t} = useTranslation();
  const logger = useLogger('UsersListPage');
  const routes = useUserRoutes();
  const {can} = useCapabilitiesContext();
  const [searchParams, setSearchParams] = useSearchParams();
  const view = showInvitations && searchParams.get('view') === 'invitations' ? 'invitations' : 'users';

  return (
    <PageContent>
      <DocumentTitle title={title ?? t('users:title', 'Users')} />
      {/* Header */}
      <PageTitle>
        <PageTitle.Header>{title ?? t('users:title')}</PageTitle.Header>
        <PageTitle.SubHeader>
          {t('users:subtitle')} <ExternalLink docKey="users" />
        </PageTitle.SubHeader>
        <PageTitle.Actions>
          {can('user', 'create') && (
            <Button
              variant="contained"
              startIcon={<Plus size={20} />}
              onClick={() => {
                (async () => {
                  await navigate(routes.add());
                })().catch((error: unknown) => {
                  logger.error('Failed to navigate to add user page', {error});
                });
              }}
            >
              {t('users:addUser')}
            </Button>
          )}
        </PageTitle.Actions>
      </PageTitle>

      {notice}
      {showInvitations && (
        <Tabs
          value={view}
          aria-label={t('users:invitations.tabs.label', 'Users or invitations')}
          onChange={(_event, next: string) => setSearchParams(next === 'invitations' ? {view: next} : {})}
          sx={{mb: 2}}
        >
          <Tab value="users" label={t('users:invitations.tabs.users', 'Users')} />
          <Tab value="invitations" label={t('users:invitations.tabs.invitations', 'Invitations')} />
        </Tabs>
      )}
      {view === 'invitations' ? <InvitationsList /> : <UsersList />}
    </PageContent>
  );
}
