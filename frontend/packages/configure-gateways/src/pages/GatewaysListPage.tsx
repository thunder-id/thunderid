// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {DocumentTitle} from '@thunderid/components';
import {useCapabilitiesContext, useConfig} from '@thunderid/contexts';
import {useLogger} from '@thunderid/logger/react';
import {Alert, Box, Button, PageContent, PageTitle} from '@wso2/oxygen-ui';
import {Plus, Rocket} from '@wso2/oxygen-ui-icons-react';
import {useState, type JSX} from 'react';
import {useTranslation} from 'react-i18next';
import {useNavigate} from 'react-router';
import GatewaysList from '../components/GatewaysList';
import RegisterGatewayDialog from '../components/RegisterGatewayDialog';
import useDeployRoutes from '../hooks/useDeployRoutes';
import useGatewayRoutes from '../hooks/useGatewayRoutes';
import useRuntimeManagement from '../hooks/useRuntimeManagement';
import type {GatewayRegistration} from '../models/gateway';

export default function GatewaysListPage(): JSX.Element {
  const {t} = useTranslation();
  const [isListEmpty, setIsListEmpty] = useState(false);
  const {config} = useConfig();
  const productName = config.brand.product_name;
  const navigate = useNavigate();
  const routes = useGatewayRoutes();
  const logger = useLogger('GatewaysListPage');
  const {can} = useCapabilitiesContext();
  const [registerOpen, setRegisterOpen] = useState(false);
  const management = useRuntimeManagement();
  const deployRoutes = useDeployRoutes();

  const handleRegistered = (gateway: GatewayRegistration): void => {
    setRegisterOpen(false);
    (async (): Promise<void> => {
      await navigate(routes.detail(gateway.id));
    })().catch((err: unknown) => {
      logger.error('Failed to navigate to runtime detail', {error: err});
    });
  };

  // A deployment that may register one runtime or none has nothing here to manage, unless it has no runtime yet: the
  // first one registered is the default, which the pages that work on a runtime's resources need.
  const needsFirstRuntime = !management.isLoading && management.runtimes.length === 0 && management.max >= 1;
  if (management.disabled && !needsFirstRuntime) {
    return (
      <PageContent>
        <DocumentTitle title={t('gateways:list.title', 'Runtime management')} />
        <Alert severity="info" data-testid="runtime-management-off">
          {t(
            'gateways:list.disabled',
            'Runtime management is off. This deployment runs one runtime, as its configuration sets.',
          )}
        </Alert>
      </PageContent>
    );
  }

  // The create action. While the list is empty it moves from the page title into the empty notice.
  const addAction =
    can('gateway', 'create') && management.canRegister ? (
      <Button variant="contained" startIcon={<Plus size={18} />} onClick={() => setRegisterOpen(true)}>
        {t('gateways:list.register', 'Register runtime')}
      </Button>
    ) : undefined;

  return (
    <PageContent>
      <DocumentTitle title={t('gateways:list.title', 'Runtimes')} />
      <PageTitle>
        <PageTitle.Header>
          {t('gateways:list.title', 'Runtimes')} {/* What the runtimes are, for readers who know them by it. */}
          <Box component="span" sx={{color: 'text.secondary', fontWeight: 400}}>
            ({t('gateways:list.specTerm', '{{productName}} Instances', {productName})})
          </Box>
        </PageTitle.Header>
        <PageTitle.SubHeader>
          {t(
            'gateways:list.subtitle',
            'Register the {{productName}} identity gateway instances this deployment administers, and how the console reaches them.',
            {productName},
          )}
        </PageTitle.SubHeader>
        <PageTitle.Actions>
          {management.hasDeployTarget && (
            <Button
              variant="outlined"
              startIcon={<Rocket size={18} />}
              onClick={() => void navigate(deployRoutes.deploy.list())}
              data-testid="runtimes-deploy"
            >
              {t('gateways:list.deploy', 'Deploy')}
            </Button>
          )}
          {!isListEmpty && addAction}
        </PageTitle.Actions>
      </PageTitle>

      <GatewaysList emptyAction={addAction} onEmptyChange={setIsListEmpty} />

      <RegisterGatewayDialog
        open={registerOpen}
        onClose={() => setRegisterOpen(false)}
        onRegistered={handleRegistered}
      />
    </PageContent>
  );
}
