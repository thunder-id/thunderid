// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {DocumentTitle, ExternalLink} from '@thunderid/components';
import {useProjectScope} from '@thunderid/configure-projects';
import {useCapabilitiesContext} from '@thunderid/contexts';
import {useLogger} from '@thunderid/logger/react';
import {Button, PageContent, PageTitle} from '@wso2/oxygen-ui';
import {Plus} from '@wso2/oxygen-ui-icons-react';
import {useState, type JSX} from 'react';
import {useTranslation} from 'react-i18next';
import {useNavigate} from 'react-router';
import AgentsList from '../components/AgentsList';
import useAgentRoutes from '../hooks/useAgentRoutes';

/**
 * Props for the {@link AgentsListPage} component.
 */
export interface AgentsListPageProps {
  /**
   * Whether an agent is created in a project only. When set, an agent can be created inside a selected project and
   * not outside one.
   */
  createInProjectsOnly?: boolean;
}

export default function AgentsListPage({createInProjectsOnly = false}: AgentsListPageProps): JSX.Element {
  const routes = useAgentRoutes();
  const navigate = useNavigate();
  const {t} = useTranslation();
  const [isListEmpty, setIsListEmpty] = useState(false);
  const logger = useLogger('AgentsListPage');
  const {can} = useCapabilitiesContext();
  const {projectId} = useProjectScope();
  const canCreate = !createInProjectsOnly || Boolean(projectId);

  // The create action. While the list is empty it moves from the page title into the empty notice.
  const addAction =
    canCreate && can('agent', 'create') ? (
      <Button
        data-testid="agent-add-button"
        variant="contained"
        startIcon={<Plus size={18} />}
        onClick={() => {
          (async () => {
            await navigate(routes.agents.create());
          })().catch((error: unknown) => {
            logger.error('Failed to navigate to create agent page', {error});
          });
        }}
      >
        {t('agents:listing.addAgent', 'Add agent')}
      </Button>
    ) : undefined;

  return (
    <PageContent>
      <DocumentTitle title={t('agents:listing.title', 'Agents')} />
      <PageTitle>
        <PageTitle.Header>{t('agents:listing.title', 'Agents')}</PageTitle.Header>
        <PageTitle.SubHeader>
          {t('agents:listing.subtitle', 'Manage service identities and machine clients')}{' '}
          <ExternalLink docKey="agents" confirmBeforeNavigate={false} />
        </PageTitle.SubHeader>
        <PageTitle.Actions>{!isListEmpty && addAction}</PageTitle.Actions>
      </PageTitle>

      <AgentsList emptyAction={addAction} onEmptyChange={setIsListEmpty} />
    </PageContent>
  );
}
