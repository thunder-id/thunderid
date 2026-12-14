// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {DocumentTitle, QueryErrorNotice} from '@thunderid/components';
import {useCapabilitiesContext} from '@thunderid/contexts';
import {Alert, Box, Button, CircularProgress, PageTitle, Stack, Typography} from '@wso2/oxygen-ui';
import {ArrowUpCircle, Rocket} from '@wso2/oxygen-ui-icons-react';
import {useMemo, useState, type JSX} from 'react';
import {useTranslation} from 'react-i18next';
import {useNavigate, useSearchParams} from 'react-router';
import useAppliedVersions from '../api/useAppliedVersions';
import {useTargetsWithChangedValues} from '../api/useChangedValues';
import useGateways from '../api/useGateways';
import {useVersions} from '../api/useVersions';
import CaptureVersionDialog from '../components/CaptureVersionDialog';
import DeploySource from '../components/DeploySource';
import FullScreenHeader from '../components/FullScreenHeader';
import GatewayStage from '../components/GatewayStage';
import VersionsTable from '../components/VersionsTable';
import {CAPTURE_PARAM} from '../constants/capture';
import useDeployPanels from '../hooks/useDeployPanels';
import useDeployRoutes from '../hooks/useDeployRoutes';
import type {Version} from '../models/deploy';
import type {Gateway} from '../models/gateway';
import {versionLabel} from '../utils/format';
import runnersOf from '../utils/runners';

/**
 * The Deploy page: where versions come from, the runtimes, each on the same level as the others, and the versions
 * captured from the default runtime, with the way to capture a version, to deploy any version to any runtime, to
 * roll one back, and to explore what one runs. The default runtime is where configuration is authored, so it is
 * the source of versions and never a deploy target.
 */
export default function DeployPage(): JSX.Element {
  const {t} = useTranslation('deploy');
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const canCapture = useCapabilitiesContext().can('configversion', 'create');
  const routes = useDeployRoutes();
  const gateways = useGateways();
  const versions = useVersions();
  const source = gateways.data?.find((gateway: Gateway) => gateway.isDefault);
  const list: Gateway[] = useMemo(
    () => (gateways.data ?? []).filter((gateway: Gateway) => !gateway.isDefault),
    [gateways.data],
  );
  const [capturing, setCapturing] = useState(false);
  // The overview's Create version arrives with the dialog asked for, which stays asked for until it is closed.
  const asked = canCapture && searchParams.get(CAPTURE_PARAM) !== null;
  const closeCapture = (): void => {
    setCapturing(false);
    if (searchParams.get(CAPTURE_PARAM) === null) return;
    setSearchParams(
      (current: URLSearchParams) => {
        const next = new URLSearchParams(current);
        next.delete(CAPTURE_PARAM);
        return next;
      },
      {replace: true},
    );
  };
  const applied = useAppliedVersions(list.map((gateway: Gateway) => gateway.id));

  const all: Version[] = useMemo(() => versions.data ?? [], [versions.data]);
  // The gateways holding a value set since the version they run was deployed.
  const changedIds = useTargetsWithChangedValues(
    Object.fromEntries(list.map((gateway: Gateway) => [gateway.id, applied.byGateway[gateway.id]?.appliedVersion])),
  );
  const targetsWithChangedValues = useMemo(
    () => list.filter((gateway: Gateway) => changedIds.includes(gateway.id)).map((gateway: Gateway) => gateway.name),
    [list, changedIds],
  );
  // Where each version is deployed, so the list names the gateways that run it.
  const runners = useMemo(() => runnersOf(list, applied.byGateway), [list, applied.byGateway]);
  const panels = useDeployPanels(list, all, applied.byGateway);

  // A version every gateway runs is deployed again only where it still has somewhere to go: a gateway
  // holding values set since, or one holding the version only in part. Its deploy opens on the first such
  // gateway, as that gateway's Redeploy would.
  const deploy = (version: Version): void => {
    const everywhere = list.every(
      (gateway: Gateway) => applied.byGateway[gateway.id]?.appliedVersion === version.version,
    );
    const owed = everywhere
      ? list.find(
          (gateway: Gateway) => changedIds.includes(gateway.id) || applied.byGateway[gateway.id]?.complete === false,
        )
      : undefined;
    panels.deploy(version, owed?.id);
  };

  const latest: Version | undefined = all[0];
  const latestLabel = latest ? versionLabel(latest.hash ?? latest.version, latest.number ?? all.length) : '';
  const runtime = (gateway: Gateway): JSX.Element => {
    const running = applied.byGateway[gateway.id]?.appliedVersion;
    const behind = latest !== undefined && running !== undefined && running !== latest.version;
    const owesLatest =
      latest !== undefined && (running !== latest.version || applied.byGateway[gateway.id]?.complete === false);
    return (
      <GatewayStage
        key={gateway.id}
        gateway={gateway}
        applied={applied.byGateway[gateway.id]}
        versions={all}
        onExplore={() => void navigate(routes.deploy.explore(gateway.id))}
        onConfigure={() => void navigate(routes.deploy.values(gateway.id))}
        onRevert={() => panels.revert(gateway)}
        onRedeploy={() => panels.redeploy(gateway)}
        onRetryRefused={(keys: string[]) => panels.retryRefused(gateway, keys)}
        extra={
          behind ? (
            <Stack
              direction="row"
              spacing={1}
              data-testid={`deploy-runtime-behind-${gateway.id}`}
              sx={{
                alignItems: 'center',
                px: 1.5,
                py: 1,
                borderRadius: 1,
                bgcolor: 'rgba(var(--oxygen-palette-primary-mainChannel) / 0.1)',
              }}
            >
              <Box sx={{display: 'flex', color: 'primary.main'}} aria-hidden>
                <ArrowUpCircle size={16} />
              </Box>
              <Typography variant="body2">
                {t('runtime.behind', '{{label}} is newer than what this runtime runs.', {label: latestLabel})}
              </Typography>
            </Stack>
          ) : undefined
        }
        action={
          owesLatest ? (
            <Button
              variant="contained"
              size="small"
              startIcon={<Rocket size={14} />}
              onClick={() => panels.deploy(latest, gateway.id)}
              data-testid={`deploy-runtime-latest-${gateway.id}`}
            >
              {t('runtime.deployLatest', 'Deploy {{label}}', {label: latestLabel})}
            </Button>
          ) : undefined
        }
      />
    );
  };

  return (
    <Box sx={{minHeight: '100vh', display: 'flex', flexDirection: 'column'}}>
      <DocumentTitle title={t('page.title', 'Deploy')} />
      <FullScreenHeader
        breadcrumbs={[{key: 'deploy', label: t('header.title', 'Deploy')}]}
        onExit={() => void navigate(routes.home.list())}
      />
      <Box component="main" sx={{flex: 1, px: {xs: 4, md: 10}, pt: 8, pb: 6, width: '100%'}}>
        <PageTitle>
          <PageTitle.Header>{t('page.title', 'Deploy')}</PageTitle.Header>
          <PageTitle.SubHeader>
            {t(
              'page.description',
              'Create a version from the default runtime, then deploy any version to any runtime. Every runtime is on the same level: deploy to each one on its own, in any order.',
            )}
          </PageTitle.SubHeader>
        </PageTitle>
        <CaptureVersionDialog open={capturing || asked} onClose={closeCapture} />
        {gateways.isError && (
          <QueryErrorNotice
            error={gateways.error}
            t={t}
            variant="inline"
            fallbackKey="page.gatewaysFailed"
            fallbackDefaultValue="The runtimes could not be read."
            onRetry={() => void gateways.refetch()}
          />
        )}
        {versions.isError && (
          <QueryErrorNotice
            error={versions.error}
            t={t}
            variant="inline"
            fallbackKey="page.versionsFailed"
            fallbackDefaultValue="The configuration versions could not be read."
            onRetry={() => void versions.refetch()}
          />
        )}
        {gateways.isLoading && (
          <Box sx={{display: 'flex', justifyContent: 'center', py: 8}}>
            <CircularProgress size={28} />
          </Box>
        )}
        {gateways.isSuccess && (
          <Stack spacing={4}>
            <DeploySource
              source={source}
              latest={latest}
              count={all.length}
              action={
                canCapture ? (
                  <Button variant="contained" onClick={() => setCapturing(true)} data-testid="capture-version">
                    {t('capture.open', 'Create version')}
                  </Button>
                ) : undefined
              }
            >
              <VersionsTable
                versions={all}
                isLoading={versions.isLoading}
                onDeploy={deploy}
                deploying={panels.deploying}
                runners={runners.running}
                partlyRunners={runners.partly}
                targets={list.map((gateway: Gateway) => gateway.name)}
                targetsWithChangedValues={targetsWithChangedValues}
              />
            </DeploySource>
            <Box component="section" aria-labelledby="deploy-runtimes-title" data-testid="deploy-runtimes">
              <Stack direction="row" spacing={2} sx={{alignItems: 'baseline', justifyContent: 'space-between', mb: 2}}>
                <Typography id="deploy-runtimes-title" variant="h5" component="h2">
                  {t('runtimes.title', 'Other runtimes')}
                </Typography>
                <Typography variant="body2" sx={{color: 'text.secondary'}}>
                  {t('runtimes.count', '{{count}} runtimes · deploy to each on its own', {count: list.length})}
                </Typography>
              </Stack>
              {list.length === 0 ? (
                <Alert severity="info">{t('page.noGateways', 'Register a runtime to deploy a version to it.')}</Alert>
              ) : (
                <Box
                  sx={{
                    display: 'grid',
                    gridTemplateColumns: 'repeat(auto-fill, minmax(min(360px, 100%), 1fr))',
                    gap: 2,
                    alignItems: 'stretch',
                  }}
                >
                  {list.map(runtime)}
                </Box>
              )}
            </Box>
            {panels.panels}
          </Stack>
        )}
      </Box>
    </Box>
  );
}
