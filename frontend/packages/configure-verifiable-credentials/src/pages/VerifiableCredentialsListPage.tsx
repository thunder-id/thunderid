// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {DocumentTitle, ExternalLink} from '@thunderid/components';
import {useProjectScope} from '@thunderid/configure-projects';
import {useCapabilitiesContext} from '@thunderid/contexts';
import {useLogger} from '@thunderid/logger/react';
import {Box, PageContent, PageTitle, Stack, Button} from '@wso2/oxygen-ui';
import {Plus} from '@wso2/oxygen-ui-icons-react';
import {useState, type JSX} from 'react';
import {useTranslation} from 'react-i18next';
import {useNavigate} from 'react-router';
import VerifiableCredentialsList, {type VerifiableCredentialsListProps} from '../components/VerifiableCredentialsList';
import useVerifiableCredentialRoutes from '../hooks/useVerifiableCredentialRoutes';

export interface VerifiableCredentialsListPageProps extends VerifiableCredentialsListProps {
  /**
   * Whether a credential configuration is created in a project only. When set, a configuration can be created
   * inside a selected project and not outside one.
   */
  createInProjectsOnly?: boolean;
}

export default function VerifiableCredentialsListPage({
  showWalletQr = false,
  createInProjectsOnly = false,
}: VerifiableCredentialsListPageProps): JSX.Element {
  const navigate = useNavigate();
  const {projectId} = useProjectScope();
  const canCreate = !createInProjectsOnly || Boolean(projectId);
  const {t} = useTranslation();
  const [isListEmpty, setIsListEmpty] = useState(false);
  const logger = useLogger('VerifiableCredentialsListPage');
  const routes = useVerifiableCredentialRoutes();
  const {can} = useCapabilitiesContext();

  // The create action. While the list is empty it moves from the page title into the empty notice.
  const addAction = (
    <Button
      data-testid="vc-add-button"
      variant="contained"
      startIcon={<Plus size={18} />}
      onClick={() => {
        (async () => {
          await navigate(routes.verifiableCredentials.create());
        })().catch((error: unknown) => {
          logger.error('Failed to navigate to create page', {error});
        });
      }}
    >
      {t('verifiable-credentials:listing.add')}
    </Button>
  );

  return (
    <PageContent>
      <DocumentTitle title={t('verifiable-credentials:listing.title', 'Issuance profiles')} />
      <PageTitle>
        <PageTitle.Header>
          {t('verifiable-credentials:listing.title')} {/* The name the specification uses, for readers who know it. */}
          <Box component="span" sx={{color: 'text.secondary', fontWeight: 400}}>
            ({t('verifiable-credentials:listing.specTerm', 'Credential configurations')})
          </Box>
        </PageTitle.Header>
        <PageTitle.SubHeader>
          {t('verifiable-credentials:listing.subtitle')}{' '}
          <ExternalLink docKey="verifiableCredentials.credentials" confirmBeforeNavigate={false} />
        </PageTitle.SubHeader>
        {canCreate && can('vc', 'create') && (
          <PageTitle.Actions>
            <Stack direction="row" spacing={2}>
              {!isListEmpty && addAction}
            </Stack>
          </PageTitle.Actions>
        )}
      </PageTitle>

      <VerifiableCredentialsList showWalletQr={showWalletQr} emptyAction={addAction} onEmptyChange={setIsListEmpty} />
    </PageContent>
  );
}
