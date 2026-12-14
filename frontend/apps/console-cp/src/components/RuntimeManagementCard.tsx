// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {QueryErrorNotice} from '@thunderid/components';
import {RegisterGatewayDialog, useRuntimeManagement, type Gateway} from '@thunderid/configure-gateways';
import {useCapabilitiesContext} from '@thunderid/contexts';
import {useLogger} from '@thunderid/logger/react';
import {hostOf} from '@thunderid/utils';
import {Box, Button, Card, Chip, Stack, Typography} from '@wso2/oxygen-ui';
import {ArrowRight, Plus, Rocket, Server} from '@wso2/oxygen-ui-icons-react';
import {useState, type JSX} from 'react';
import {useTranslation} from 'react-i18next';
import {Link, useNavigate} from 'react-router';
import RouteConfig from '../configs/RouteConfig';

/**
 * Runtime management on the organization's overview, when the deployment may register more than one runtime: the
 * runtimes registered, with a way to add one while the limit allows, and a word on the limit once it is reached.
 * Nothing shows for a deployment that runs one runtime, or for an admin who cannot view runtimes.
 */
export default function RuntimeManagementCard(): JSX.Element | null {
  const {t} = useTranslation();
  const navigate = useNavigate();
  const logger = useLogger('RuntimeManagementCard');
  const {can} = useCapabilitiesContext();
  const management = useRuntimeManagement();
  const [registerOpen, setRegisterOpen] = useState(false);

  if (!can('gateway', 'view')) {
    return null;
  }
  if (management.isError) {
    return (
      <QueryErrorNotice
        variant="inline"
        error={management.error ?? new Error()}
        t={t}
        fallbackKey="gateways:page.gatewaysFailed"
        fallbackDefaultValue="The runtimes could not be read."
        onRetry={management.refetch}
      />
    );
  }
  if (management.mode === 'hidden') {
    return null;
  }
  const mayRegister = management.canRegister && can('gateway', 'create');

  const register = mayRegister ? (
    <>
      <Button size="small" startIcon={<Plus size={16} />} onClick={() => setRegisterOpen(true)}>
        {t('home:organization.registerRuntime', 'Register runtime')}
      </Button>
      <RegisterGatewayDialog
        open={registerOpen}
        onClose={() => setRegisterOpen(false)}
        onRegistered={(registered) => {
          setRegisterOpen(false);
          navigate(RouteConfig.gateways.detail(registered.id))?.catch((error: unknown) =>
            logger.error('Failed to open the runtime registered', {error}),
          );
        }}
      />
    </>
  ) : null;

  return (
    <Card variant="outlined" sx={{p: '20px 24px 24px', borderRadius: '14px'}} data-testid="organization-runtimes">
      <Stack direction="row" sx={{alignItems: 'center', justifyContent: 'space-between', gap: 1, mb: 2}}>
        <Typography
          sx={{
            color: 'text.secondary',
            fontSize: 12,
            fontWeight: 600,
            letterSpacing: '0.08em',
            textTransform: 'uppercase',
          }}
        >
          {t('home:organization.runtimeManagement', 'Runtime management')}
        </Typography>
        <Stack direction="row" sx={{gap: 1}}>
          {register}
          {management.hasDeployTarget && (
            <Button
              size="small"
              component={Link}
              to={RouteConfig.deploy.list()}
              startIcon={<Rocket size={16} />}
              data-testid="organization-runtimes-deploy"
            >
              {t('home:organization.deploy', 'Deploy')}
            </Button>
          )}
          <Button
            size="small"
            component={Link}
            to={RouteConfig.gateways.list()}
            endIcon={<ArrowRight size={16} />}
            data-testid="organization-runtimes-open"
          >
            {t('home:organization.openRuntimeManagement', 'Open runtime management')}
          </Button>
        </Stack>
      </Stack>
      {management.mode === 'add' && (
        <Typography variant="body2" data-testid="organization-runtime-add" sx={{color: 'text.secondary', mb: 2}}>
          {t(
            'home:organization.addRuntimeLead',
            'Everything runs on the default runtime. Add a runtime to deploy your configuration to it.',
          )}
        </Typography>
      )}
      <Box component="ul" sx={{m: 0, p: 0, listStyle: 'none', display: 'grid', gap: 1}}>
        {management.runtimes.map((runtime: Gateway) => (
          <Box
            component="li"
            key={runtime.id}
            sx={{display: 'flex', alignItems: 'center', gap: 1.5, minWidth: 0}}
            data-testid={`organization-runtime-${runtime.id}`}
          >
            <Server size={16} />
            <Typography
              component={Link}
              to={RouteConfig.gateways.detail(runtime.id)}
              variant="body2"
              sx={{color: 'text.primary', textDecoration: 'none', '&:hover': {textDecoration: 'underline'}}}
            >
              {runtime.name}
            </Typography>
            {runtime.isDefault && <Chip size="small" variant="outlined" label={t('gateways:default', 'Default')} />}
            <Typography variant="caption" noWrap sx={{color: 'text.secondary', ml: 'auto', fontFamily: 'monospace'}}>
              {hostOf(runtime.baseUrl)}
            </Typography>
          </Box>
        ))}
      </Box>
      {!management.canRegister && (
        <Typography
          variant="caption"
          data-testid="organization-runtimes-full"
          sx={{color: 'text.secondary', display: 'block', mt: 2}}
        >
          {t(
            'home:organization.runtimesFull',
            'All {{count}} runtimes this deployment allows are registered. Raise gateway.max_gateways to add another.',
            {count: management.max},
          )}
        </Typography>
      )}
    </Card>
  );
}
