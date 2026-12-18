// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {QueryErrorNotice} from '@thunderid/components';
import {Alert, Box, CircularProgress, Stack, Typography} from '@wso2/oxygen-ui';
import {MoveRight} from '@wso2/oxygen-ui-icons-react';
import {Fragment, useMemo, type JSX, type ReactNode} from 'react';
import {useTranslation} from 'react-i18next';
import {useNavigate} from 'react-router';
import GatewayCard, {type GatewayStanding} from './GatewayCard';
import GatewaysStrip from './GatewaysStrip';
import type {VersionRunner} from './GatewayTag';
import PipelineVersions from './PipelineVersions';
import useAppliedVersions from '../api/useAppliedVersions';
import {useTargetsWithChangedValues} from '../api/useChangedValues';
import {useApplyCheck} from '../api/useGatewayVersions';
import {usePipeline} from '../api/usePipeline';
import {useProjectStatuses} from '../api/useProjectStatus';
import {useVersions} from '../api/useVersions';
import useProjectScope from '../contexts/ProjectScope';
import useDeployPanels from '../hooks/useDeployPanels';
import useDeployRoutes from '../hooks/useDeployRoutes';
import type {AppliedVersion, Change, Version} from '../models/deploy';
import type {Gateway} from '../models/gateway';
import type {PipelineStage} from '../models/pipeline';
import type {ProjectStatus} from '../models/projectStatus';
import {versionLabel} from '../utils/format';
import {projectRollbackOf} from '../utils/rollback';

export interface GatewaysOverviewProps {
  /** Opens a gateway's own page; its route otherwise. */
  onOpenGateway?: (gatewayId: string) => void;
  /** Above the headline, such as the project the gateways are shown for. */
  eyebrow?: string;
  /** Where the gateways and the pipeline between them are edited; linked beside the gateways when set. */
  editPipelineUrl?: string;
  /** The headline, in place of the one about deploying like code. */
  headline?: string;
  /** What the headline is followed by, in place of the one about the pipeline. */
  lead?: string;
  /** Shown between the headline and the pipeline, such as what to set up first. */
  beforePipeline?: ReactNode;
  /** A heading over the versions and the gateways. */
  pipelineTitle?: string;
  /** Controls shown in the gateways' header, such as a switch for the whole pipeline. */
  pipelineActions?: ReactNode;
  /** Shows the eyebrow, headline and lead, and what follows them. */
  showIntro?: boolean;
  /** Shows the versions and the gateways they are deployed and promoted through. */
  showPipeline?: boolean;
}

/** No gateways, for when there is no project to read the status of. */
const NO_STAGES: PipelineStage[] = [];

/** The arrow from the versions to the first gateway, which is where every deploy enters. */
function DeployJoint({testId}: {testId: string}): JSX.Element {
  const {t} = useTranslation('deploy');
  return (
    <Stack
      data-testid={testId}
      sx={{alignItems: 'center', justifyContent: 'center', flex: '0 0 auto', pt: 5, px: 0.5, color: 'primary.main'}}
    >
      <Typography variant="caption" sx={{fontWeight: 600, color: 'inherit'}}>
        {t('pipeline.deployJoint', 'Deploy')}
      </Typography>
      <Box sx={{display: 'flex', alignItems: 'center', height: 16}} aria-hidden>
        <MoveRight size={44} strokeWidth={1.5} />
      </Box>
    </Stack>
  );
}

/** What joins one gateway to the next: the way promotion goes. Each gateway's card offers its own deploy. */
function PromoteJoint({testId}: {testId: string}): JSX.Element {
  const {t} = useTranslation('deploy');
  return (
    <Stack
      data-testid={testId}
      sx={{alignItems: 'center', justifyContent: 'center', flex: '0 0 auto', px: 0.5, color: 'text.secondary'}}
    >
      <Typography variant="caption" sx={{fontWeight: 600, color: 'inherit'}}>
        {t('gateways.promote', 'Promote')}
      </Typography>
      <Box sx={{display: 'flex', alignItems: 'center', height: 16}} aria-hidden>
        <MoveRight size={32} strokeWidth={1.5} />
      </Box>
    </Stack>
  );
}

/**
 * How many changes a deploy check found, which is how far the first gateway is behind. For a
 * project, only its own changes and what they cannot run without count.
 */
function changeCount(changes: Change[] | undefined): number | undefined {
  if (!changes) return undefined;
  return changes.filter(
    (change: Change) =>
      change.change !== 'unchanged' &&
      (change.section === undefined || change.section === 'project' || change.required === true),
  ).length;
}

/**
 * The gateways configuration is deployed and promoted through, in order, beside the versions it is
 * captured as: a deploy enters at the first gateway, and each later one is promoted to from the one
 * before it. The gateways sit on one row that scrolls sideways, each saying how it stands.
 */
export default function GatewaysOverview({
  onOpenGateway = undefined,
  eyebrow = undefined,
  headline = undefined,
  lead = undefined,
  beforePipeline = undefined,
  pipelineTitle = undefined,
  editPipelineUrl = undefined,
  showIntro = true,
  showPipeline = true,
  pipelineActions = undefined,
}: GatewaysOverviewProps): JSX.Element {
  const {t} = useTranslation('deploy');
  const navigate = useNavigate();
  const routes = useDeployRoutes();
  const project = useProjectScope();
  const pipeline = usePipeline();
  const versions = useVersions();
  const stages: PipelineStage[] = useMemo(() => pipeline.data?.stages ?? [], [pipeline.data]);
  const gateways: Gateway[] = useMemo(() => stages.map((stage: PipelineStage) => stage.gateway), [stages]);
  const applied = useAppliedVersions(gateways.map((gateway: Gateway) => gateway.id));
  const statuses = useProjectStatuses(project ? stages : NO_STAGES);
  const statusOf = (gatewayId: string): ProjectStatus | undefined => statuses.byGateway[gatewayId];
  // What of the project's own waits there: its changes and what they need that the gateway lacks.
  const projectOwes = (gatewayId: string): number => {
    const status = statusOf(gatewayId);
    return status ? status.project.pending + status.project.required : 0;
  };
  // What an earlier deploy left out there, of the project's own or shared: not waiting, but still to be
  // brought, so the gateway stays open to a deploy or promotion that ticks it.
  const heldBackAt = (gatewayId: string): number => {
    const status = statusOf(gatewayId);
    return status ? (status.project.heldBack ?? 0) + (status.shared.heldBack ?? 0) : 0;
  };
  // The gateways holding a value set since the version they run was deployed: no version changed, but
  // the value takes effect only with a deploy, so they stay open to one.
  const running = useMemo(
    () =>
      Object.fromEntries(
        gateways.map((gateway: Gateway) => [gateway.id, applied.byGateway[gateway.id]?.appliedVersion ?? undefined]),
      ),
    [gateways, applied.byGateway],
  );
  const withChangedValues = useTargetsWithChangedValues(running);
  const valuesChangedAt = (gatewayId: string): boolean => withChangedValues.includes(gatewayId);
  const all: Version[] = useMemo(() => versions.data ?? [], [versions.data]);
  const panels = useDeployPanels(gateways, all, applied.byGateway, stages);
  const first = stages[0];
  const latest = all[0];
  const firstApplied: AppliedVersion | undefined = first ? applied.byGateway[first.gateway.id] : undefined;
  const firstRuns = firstApplied?.appliedVersion ?? undefined;
  // Behind only once what it runs is known, so a card does not flash "behind" while it loads.
  const firstBehind =
    Boolean(first && latest) &&
    !applied.isLoading &&
    (firstRuns !== latest?.version || firstApplied?.complete === false);
  // How many changes the latest version would bring to the first gateway, as a deploy would check.
  const check = useApplyCheck(first?.gateway.id ?? '', latest?.version, firstBehind);
  const firstChanges = changeCount(check.data?.diff.changes);
  // A project is behind only by changes of its own: the latest version can differ in another's alone.
  const firstOwes = firstBehind && firstChanges !== 0;

  // The versions each gateway runs: for a project, the versions its own resources there came from,
  // since a gateway can run another project's newer version.
  const runners = useMemo(() => {
    const byHash: Record<string, VersionRunner[]> = {};
    stages.forEach((stage: PipelineStage, index: number) => {
      const hashes = project
        ? (statuses.byGateway[stage.gateway.id]?.project.versions ?? []).map((share) => share.hash)
        : [applied.byGateway[stage.gateway.id]?.appliedVersion].filter((hash): hash is string => Boolean(hash));
      hashes.forEach((hash: string) => {
        byHash[hash] = [...(byHash[hash] ?? []), {name: stage.name, index}];
      });
    });
    return byHash;
  }, [stages, applied.byGateway, project, statuses.byGateway]);

  const positionOf = (hash: string | undefined): number =>
    hash ? all.findIndex((version: Version) => version.version === hash) : -1;

  const standingOf = (index: number): GatewayStanding | undefined => {
    if (project) {
      // A project is described by its own resources: a promotion can carry part of a version, so what
      // the gateway last received says nothing about the project.
      const status = statusOf(stages[index].gateway.id);
      if (!status) return undefined;
      const owes = projectOwes(stages[index].gateway.id);
      if (index === 0) return owes > 0 ? {kind: 'behind', changes: owes} : {kind: 'inSync'};
      const previous = stages[index - 1].name;
      return owes > 0 ? {kind: 'projectBehindPrevious', count: owes, previous} : {kind: 'matches', previous};
    }
    if (applied.isLoading) return undefined;
    if (index === 0) {
      if (!latest) return undefined;
      return firstOwes ? {kind: 'behind', changes: firstChanges} : {kind: 'inSync'};
    }
    const previous = stages[index - 1];
    const before = applied.byGateway[previous.gateway.id]?.appliedVersion;
    const here = applied.byGateway[stages[index].gateway.id]?.appliedVersion;
    if (!before) return undefined;
    if (here === before) return {kind: 'matches', previous: previous.name};
    const behind = positionOf(here) - positionOf(before);
    if (positionOf(here) >= 0 && positionOf(before) >= 0 && behind > 0)
      return {kind: 'versionsBehind', previous: previous.name, count: behind};
    return {kind: 'ready', previous: previous.name};
  };

  // Promoting takes the version the gateway before runs to this one. There is nothing to promote
  // while that one runs nothing, or while this one already runs all of it.
  const promotable = (index: number): Version | undefined => {
    const before = applied.byGateway[stages[index - 1].gateway.id];
    const here = applied.byGateway[stages[index].gateway.id];
    if (!before?.appliedVersion) return undefined;
    if (project) {
      // A project's promotion is offered while its own changes, what they need or shared updates wait.
      const gatewayId = stages[index].gateway.id;
      const status = statusOf(gatewayId);
      if (
        !status ||
        (projectOwes(gatewayId) === 0 &&
          status.shared.pending === 0 &&
          heldBackAt(gatewayId) === 0 &&
          !valuesChangedAt(gatewayId))
      ) {
        return undefined;
      }
      return all.find((version: Version) => version.version === before.appliedVersion);
    }
    if (
      here?.appliedVersion === before.appliedVersion &&
      here.complete !== false &&
      !valuesChangedAt(stages[index].gateway.id)
    ) {
      return undefined;
    }
    return all.find((version: Version) => version.version === before.appliedVersion);
  };

  const deployToFirst = (version: Version): void => {
    if (first) panels.deploy(version, first.gateway.id, undefined, [first.gateway]);
  };

  // A gateway's card promotes onward: what it runs, to the gateway after it, while that one runs something
  // else. The last gateway has nowhere onward to promote to.
  const promoteOnward = (index: number): (() => void) | undefined => {
    const next = stages[index + 1];
    const version = next ? promotable(index + 1) : undefined;
    return next && version ? () => panels.deploy(version, next.gateway.id, undefined, [next.gateway]) : undefined;
  };

  const cardOf = (stage: PipelineStage, index: number, version: Version | undefined): JSX.Element => {
    const {gateway} = stage;
    return (
      <GatewayCard
        stage={stage}
        index={index}
        applied={applied.byGateway[gateway.id]}
        versions={all}
        standing={standingOf(index)}
        projectStatus={project ? statusOf(gateway.id) : undefined}
        inProject={Boolean(project)}
        statusFailed={Boolean(project) && Boolean(statuses.failed[gateway.id])}
        onRetryStatus={() => statuses.retry(gateway.id)}
        previousName={index > 0 ? stages[index - 1].name : undefined}
        onReview={
          index === 0
            ? latest && (() => deployToFirst(latest))
            : version && (() => panels.deploy(version, gateway.id, undefined, [gateway]))
        }
        onOpen={() =>
          // A gateway belongs to the organization, so it opens on its own pages, never a project's.
          onOpenGateway ? onOpenGateway(gateway.id) : void navigate(routes.deploy.gateway(gateway.id))
        }
        onRevert={() => {
          const back = projectRollbackOf(statusOf(gateway.id));
          panels.revert(gateway, back ? versionLabel(back.to.hash, back.to.number) : undefined, back?.undo);
        }}
        onPromote={promoteOnward(index)}
      />
    );
  };

  // A project that runs in one gateway says so; its gateway shows as a pipeline's first does.
  const single = Boolean(project) && stages.length === 1;
  // The lead names production as where promotions end only when the last gateway is it.
  const lastIsProduction = /^prod(uction)?$/i.test(stages[stages.length - 1]?.name.trim() ?? '');
  // How many changes the latest version brings to the first gateway, as its card says.
  const latestChanges =
    project && first ? (statusOf(first.gateway.id) ? projectOwes(first.gateway.id) : undefined) : firstChanges;

  // The versions a deploy enters at the first gateway with, and the way into it, beside the gateways
  // whether there is one or more.
  const deployEntry = first ? (
    <>
      <PipelineVersions
        versions={all}
        isLoading={versions.isLoading}
        runners={runners}
        firstRuns={project ? (statusOf(first.gateway.id)?.project.versions[0]?.hash ?? undefined) : firstRuns}
        firstHoldsAll={
          !valuesChangedAt(first.gateway.id) &&
          (project
            ? projectOwes(first.gateway.id) === 0 && heldBackAt(first.gateway.id) === 0
            : firstApplied?.complete !== false)
        }
        firstName={first.name}
        latestChanges={latestChanges}
        onDeploy={deployToFirst}
        deploying={panels.deploying}
      />
      <DeployJoint testId={`gateway-connector-${first.gateway.id}`} />
    </>
  ) : null;

  return (
    <Stack spacing={5} component="section" aria-label={t('gateways.title', 'Runtimes')}>
      {showIntro && (
        <Stack spacing={1.25} sx={{maxWidth: 900}}>
          <Typography variant="overline" color="primary" sx={{fontWeight: 600, letterSpacing: '0.08em'}}>
            {(eyebrow ?? t('pipeline.eyebrow', 'Runtimes')).toUpperCase()}
          </Typography>
          <Typography variant="h1" sx={{fontSize: {xs: '2rem', md: '2.5rem'}, fontWeight: 400, lineHeight: 1.15}}>
            {headline ?? t('pipeline.headline', 'Identity and access, deployed like code')}
          </Typography>
          <Typography variant="body1" sx={{color: 'text.secondary'}}>
            {lead ??
              (single
                ? t(
                    'pipeline.leadProjectSingle',
                    'This project runs in one runtime. Your configuration deploys straight to it.',
                  )
                : stages.length > 1
                  ? lastIsProduction
                    ? t(
                        'pipeline.leadProduction',
                        'Set up your applications, sign-in flows and access rules once. Deploy them to your first runtime, then promote them through each runtime to production, just like a CI/CD pipeline. Changes go live in a runtime only when you deploy them there.',
                      )
                    : t(
                        'pipeline.lead',
                        'Set up your applications, sign-in flows and access rules once. Deploy them to your first runtime, then promote them through each runtime to the last, just like a CI/CD pipeline. Changes go live in a runtime only when you deploy them there.',
                      )
                  : t(
                      'pipeline.leadSingle',
                      'Set up your applications, sign-in flows and access rules once, then deploy them to your runtime. Changes go live there only when you deploy them.',
                    ))}
          </Typography>
        </Stack>
      )}
      {showIntro && beforePipeline}
      {showPipeline && (
        <>
          {pipelineTitle && (
            <Typography component="h2" sx={{fontSize: 20, fontWeight: 600, mb: -2}}>
              {pipelineTitle}
            </Typography>
          )}
          {pipeline.isError && (
            <QueryErrorNotice
              error={pipeline.error}
              t={t}
              variant="inline"
              fallbackKey="gateways.failed"
              fallbackDefaultValue="The runtimes could not be read."
              onRetry={() => void pipeline.refetch()}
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
          {pipeline.isLoading && (
            <Box sx={{display: 'flex', justifyContent: 'center', py: 6}}>
              <CircularProgress size={28} />
            </Box>
          )}
          {pipeline.isSuccess && stages.length === 0 && (
            <Alert severity="info">{t('gateways.none', 'Register a runtime to have a runtime to deploy to.')}</Alert>
          )}
          {first && (
            <Box
              component="section"
              aria-label={t('pipeline.region', 'Deployment pipeline')}
              sx={{display: 'flex', flexWrap: 'wrap', alignItems: 'stretch', gap: 2}}
            >
              {deployEntry}
              <GatewaysStrip count={stages.length} editUrl={editPipelineUrl} actions={pipelineActions}>
                {stages.map((stage: PipelineStage, index: number) => {
                  const {gateway} = stage;
                  const version = index === 0 ? undefined : promotable(index);
                  return (
                    <Fragment key={gateway.id}>
                      {index > 0 && <PromoteJoint testId={`gateway-promote-${gateway.id}`} />}
                      {cardOf(stage, index, version)}
                    </Fragment>
                  );
                })}
              </GatewaysStrip>
            </Box>
          )}
          {panels.panels}
        </>
      )}
    </Stack>
  );
}
