// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {QueryClient, QueryClientProvider, useQueryClient} from '@tanstack/react-query';
import {PageLoader, QueryErrorNotice, ServerCapabilitiesProvider} from '@thunderid/components';
import {
  AdministrationModes,
  AdministrationProvider,
  ConfigContext,
  RuntimeProvider,
  useConfig,
  type AdministrationConfig,
} from '@thunderid/contexts';
import {ThunderIDContext, useThunderID} from '@thunderid/react';
import {Alert, AlertTitle, Button, PageContent} from '@wso2/oxygen-ui';
import {useEffect, useMemo, useState, type JSX, type ReactNode} from 'react';
import {I18nextProvider, useTranslation} from 'react-i18next';
import {Link, Outlet} from 'react-router';
import RouteConfig from '../configs/RouteConfig';
import useDataPlane from '../hooks/useDataPlane';
import I18nProvider from '../i18n/I18nProvider';

/**
 * A gateway runs what lifecycle operations do, such as onboarding a user or an agent, through its own
 * administration flows, so that its tokens and sessions are dealt with first.
 */
const GATEWAY_ADMINISTRATION: AdministrationConfig = {mode: AdministrationModes.FLOW};

/**
 * Runs what is beneath against the chosen runtime's own management API, called from the browser with the
 * operator's token: every page beneath reads and writes the runtime's resources, sees what the signed-in admin
 * may do on the runtime, shows the runtime's own endpoints, and reads the runtime's translations, into an
 * instance of its own so that they do not reach the rest of the console. What it caches is the runtime's, kept
 * apart from this deployment's. The sign-in SDK's components, such as the one that onboards
 * a user, call the gateway too.
 */
function GatewayData({serverUrl, children}: {serverUrl: string; children: ReactNode}): JSX.Element {
  const config = useConfig();
  const parentClient = useQueryClient();
  const sdk = useThunderID();
  const {i18n: parentI18n} = useTranslation();

  const gatewayConfig = useMemo(() => ({...config, getServerUrl: () => serverUrl}), [config, serverUrl]);
  // The sign-in SDK's own components address the server it signed in at. Beneath, they address the gateway: the
  // same token is sent, to the gateway. Signing in and refreshing the token stay with the SDK, which holds its own
  // address.
  const gatewaySdk = useMemo(
    () => ({
      ...sdk,
      baseUrl: serverUrl,
      endpoints: {
        ...sdk.endpoints,
        flowExecute: `${serverUrl}/flow/execute`,
        flowMeta: `${serverUrl}/flow/meta`,
        users: `${serverUrl}/users`,
        agents: `${serverUrl}/agents`,
        applications: `${serverUrl}/applications`,
      },
    }),
    [sdk, serverUrl],
  );
  // The page is keyed by the runtime, so a client and an instance are made once per runtime. A lazy state is kept
  // where a memo may be dropped, and with it the runtime's cache.
  const [queryClient] = useState(() => new QueryClient({defaultOptions: parentClient.getDefaultOptions()}));
  const [i18n] = useState(() => parentI18n.cloneInstance({forkResourceStore: true}));
  useEffect(() => {
    const follow = (language: string): void => {
      void i18n.changeLanguage(language);
    };
    parentI18n.on('languageChanged', follow);
    return () => {
      parentI18n.off('languageChanged', follow);
    };
  }, [parentI18n, i18n]);

  return (
    <ConfigContext.Provider value={gatewayConfig}>
      <QueryClientProvider client={queryClient}>
        <ThunderIDContext.Provider value={gatewaySdk}>
          <AdministrationProvider administration={GATEWAY_ADMINISTRATION}>
            <ServerCapabilitiesProvider>
              <RuntimeProvider url={serverUrl}>
                <I18nextProvider i18n={i18n}>
                  <I18nProvider>{children}</I18nProvider>
                </I18nextProvider>
              </RuntimeProvider>
            </ServerCapabilitiesProvider>
          </AdministrationProvider>
        </ThunderIDContext.Provider>
      </QueryClientProvider>
    </ConfigContext.Provider>
  );
}

/** What a page that works on a gateway's resources shows when there is no default runtime. */
function NoGateway(): JSX.Element {
  const {t} = useTranslation();

  return (
    <PageContent>
      <Alert
        severity="info"
        action={
          <Button color="inherit" size="small" component={Link} to={RouteConfig.gateways.list()}>
            {t('gateways:dataPlane.unavailable.action', 'Open runtimes')}
          </Button>
        }
      >
        <AlertTitle>{t('gateways:dataPlane.unavailable.title', 'No default runtime')}</AlertTitle>
        {t(
          'gateways:dataPlane.unavailable.description',
          'This page works on what the default runtime holds. Register a default runtime to use it.',
        )}
      </Alert>
    </PageContent>
  );
}

/** What a page that works on a gateway's resources shows when the registered gateways could not be read. */
function GatewaysFailed({error = undefined, onRetry = undefined}: {error?: Error; onRetry?: () => void}): JSX.Element {
  const {t} = useTranslation();

  return (
    <PageContent>
      <QueryErrorNotice
        error={error ?? new Error()}
        t={t}
        fallbackKey="gateways:page.gatewaysFailed"
        fallbackDefaultValue="The runtimes could not be read."
        onRetry={onRetry}
      />
    </PageContent>
  );
}

/**
 * The outlet of a layout. A page that works on what a gateway holds runs against the runtime chosen in the switcher,
 * the default one where none is chosen; every other page is unchanged.
 */
export default function GatewayScopedOutlet(): JSX.Element {
  const dataPlane = useDataPlane();

  if (!dataPlane.active) {
    return <Outlet />;
  }
  // Nothing of the page is shown, and none of its requests made, until it is known which server they go to.
  if (dataPlane.status === 'loading') {
    return <PageLoader />;
  }
  if (dataPlane.status === 'error') {
    return <GatewaysFailed error={dataPlane.error} onRetry={dataPlane.retry} />;
  }
  if (dataPlane.status === 'unavailable' || !dataPlane.serverUrl) {
    return <NoGateway />;
  }

  // Keyed by the gateway, so the page is mounted afresh on another one: a query keeps the client it was first
  // read with, and would go on showing what the previous gateway holds.
  return (
    <GatewayData key={dataPlane.serverUrl} serverUrl={dataPlane.serverUrl}>
      <Outlet />
    </GatewayData>
  );
}
