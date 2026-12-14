// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {DocumentTitle} from '@thunderid/components';
import {useRuntimeManagement, useVersions, versionLabel, type Gateway} from '@thunderid/configure-gateways';
import {ManagedTypes, useProjectSelection, type ManagedType} from '@thunderid/configure-projects';
import {useCapabilitiesContext, useRoutes} from '@thunderid/contexts';
import {
  Avatar,
  Box,
  Button,
  Card,
  CardActionArea,
  PageContent,
  Stack,
  Typography,
  alpha,
  type SxProps,
  type Theme,
} from '@wso2/oxygen-ui';
import {
  ArrowRight,
  Bot,
  ChevronRight,
  Cpu,
  Globe,
  LayoutGrid,
  MCP,
  Rocket,
  Smartphone,
  Users,
  UsersRound,
  Wallet,
  Webhook,
} from '@wso2/oxygen-ui-icons-react';
import {Fragment, type JSX, type ReactNode} from 'react';
import {useTranslation} from 'react-i18next';
import {Link, useNavigate} from 'react-router';
import type RouteConfig from '../configs/RouteConfig';
import {agentsPath, applicationsPath, useCount, usersPath} from '../hooks/useProjectCounts';

/** One kind of resource to set up, and where its setup starts. */
interface Onboarding {
  id: string;
  icon: ReactNode;
  title: string;
  /** What the kind is for. */
  description: string;
  path: string;
  /** The resource type the kind creates, as a project's managed types name it. */
  type?: ManagedType;
}

/** One step of the pipeline: a runtime or the version between them. */
interface Stage {
  id: string;
  name: string;
  detail: string;
}

/** The surface every card of the overview shares. */
const CARD: SxProps<Theme> = {borderRadius: '14px', bgcolor: 'background.paper', border: 1, borderColor: 'divider'};

/** A count the project holds, with its mark. */
function CountTile({
  testId,
  icon,
  count,
  label,
}: {
  testId: string;
  icon: ReactNode;
  count: number | undefined;
  label: string;
}): JSX.Element {
  return (
    <Card
      variant="outlined"
      sx={{...CARD, display: 'flex', alignItems: 'center', gap: 2, p: 2.25}}
      data-testid={testId}
    >
      <Avatar
        variant="rounded"
        sx={{
          width: 44,
          height: 44,
          borderRadius: '12px',
          bgcolor: (theme) => alpha(theme.palette.primary.main, 0.14),
          color: 'primary.main',
        }}
      >
        {icon}
      </Avatar>
      <Box>
        <Typography sx={{fontSize: 28, fontWeight: 500, lineHeight: 1}}>{count ?? '·'}</Typography>
        <Typography sx={{color: 'text.secondary', fontSize: 13, mt: 0.5}}>{label}</Typography>
      </Box>
    </Card>
  );
}

/** One kind of resource, opening its own setup in the project. */
function OnboardCard({kind}: {kind: Onboarding}): JSX.Element {
  const navigate = useNavigate();
  return (
    <Card
      variant="outlined"
      sx={{
        borderRadius: '12px',
        bgcolor: 'background.default',
        '&:hover': {borderColor: (theme) => alpha(theme.palette.primary.main, 0.5)},
      }}
      data-testid={`project-onboard-${kind.id}`}
    >
      <CardActionArea
        onClick={() => void navigate(kind.path)}
        sx={{display: 'flex', alignItems: 'center', justifyContent: 'flex-start', gap: 1.5, minHeight: 72, px: 2}}
      >
        <Avatar
          aria-hidden
          variant="rounded"
          sx={{
            width: 40,
            height: 40,
            borderRadius: '10px',
            bgcolor: (theme) => alpha(theme.palette.primary.main, 0.14),
            color: 'primary.main',
          }}
        >
          {kind.icon}
        </Avatar>
        <Box sx={{flex: '1 1 auto', minWidth: 0}}>
          <Typography variant="subtitle2" noWrap>
            {kind.title}
          </Typography>
          <Typography noWrap sx={{color: 'text.secondary', fontSize: 12}}>
            {kind.description}
          </Typography>
        </Box>
        <ChevronRight size={16} aria-hidden />
      </CardActionArea>
    </Card>
  );
}

/** The kinds of resource a project secures, each opening its own setup in the project. */
function OnboardResources(): JSX.Element | null {
  const {t} = useTranslation();
  const paths = useRoutes<typeof RouteConfig>();
  const {projectsRequired} = useCapabilitiesContext();
  const {selectedProject: project} = useProjectSelection();
  // An application of one type, created through the application wizard with that type chosen.
  const applicationOf = (type: string): string => `${paths.applications.types()}?type=${type}`;
  const offered: Onboarding[] = [
    {
      id: 'web',
      icon: <Globe size={20} />,
      title: t('home:project.onboard.web', 'Web application'),
      description: t('home:project.onboard.webHint', 'Sign users in with OpenID Connect'),
      path: applicationOf('FULL_STACK'),
      type: ManagedTypes.APP,
    },
    {
      id: 'mobile',
      icon: <Smartphone size={20} />,
      title: t('home:project.onboard.mobile', 'Mobile app'),
      description: t('home:project.onboard.mobileHint', 'Native sign-in with PKCE'),
      path: applicationOf('MOBILE'),
      type: ManagedTypes.APP,
    },
    {
      id: 'm2m',
      icon: <Cpu size={20} />,
      title: t('home:project.onboard.m2m', 'M2M / service'),
      description: t('home:project.onboard.m2mHint', 'Client credentials for backends'),
      path: applicationOf('BACKEND'),
      type: ManagedTypes.APP,
    },
    {
      id: 'api',
      icon: <Webhook size={20} />,
      title: t('home:project.onboard.api', 'API'),
      description: t('home:project.onboard.apiHint', 'Protect endpoints with scopes'),
      path: paths.resourceServers.create(),
      type: ManagedTypes.RESOURCE_SERVER,
    },
    {
      id: 'agent',
      icon: <Bot size={20} />,
      title: t('home:project.onboard.agent', 'AI agent'),
      description: t('home:project.onboard.agentHint', 'Give an agent its own identity'),
      path: paths.agents.create(),
      type: ManagedTypes.AGENT,
    },
    {
      id: 'mcp',
      icon: <MCP size={20} />,
      title: t('home:project.onboard.mcp', 'MCP server or client'),
      description: t('home:project.onboard.mcpHint', 'Secure tool access for agents'),
      path: applicationOf('MCP_CLIENT'),
      type: ManagedTypes.APP,
    },
    {
      id: 'workforce',
      icon: <UsersRound size={20} />,
      title: t('home:project.onboard.workforce', 'Workforce SSO'),
      description: t('home:project.onboard.workforceHint', 'Employee sign-in to your apps'),
      path: paths.connections.create(),
    },
    {
      id: 'wallet',
      icon: <Wallet size={20} />,
      title: t('home:project.onboard.wallet', 'Digital wallet'),
      description: t('home:project.onboard.walletHint', 'Issue and verify credentials'),
      path: applicationOf('WALLET'),
      type: ManagedTypes.APP,
    },
  ];
  // Where projects are optional, a project offers only the kinds it manages.
  const kinds = projectsRequired
    ? offered
    : offered.filter(
        (kind: Onboarding) => kind.type !== undefined && project?.managedTypes.some((managed) => managed === kind.type),
      );
  if (kinds.length === 0) {
    return null;
  }
  return (
    <Card
      variant="outlined"
      component="section"
      aria-label={t('home:project.onboard.title', 'Onboard the resources you want to secure')}
      sx={{...CARD, p: '24px 28px'}}
      data-testid="project-onboard"
    >
      <Typography
        sx={{
          color: 'text.secondary',
          fontSize: 11,
          fontWeight: 600,
          letterSpacing: '0.08em',
          textTransform: 'uppercase',
        }}
      >
        {t('home:project.onboard.eyebrow', 'Get started')}
      </Typography>
      <Typography component="h2" sx={{fontSize: 18, fontWeight: 600, mt: 0.5, mb: 2}}>
        {t('home:project.onboard.title', 'Onboard the resources you want to secure')}
      </Typography>
      <Box
        sx={{
          display: 'grid',
          gridTemplateColumns: {xs: '1fr', sm: 'repeat(2, 1fr)', lg: 'repeat(4, 1fr)'},
          gap: 1.5,
        }}
      >
        {kinds.map((kind: Onboarding) => (
          <OnboardCard key={kind.id} kind={kind} />
        ))}
      </Box>
    </Card>
  );
}

/**
 * A project's home: what it holds and what to set up in it. Its versions and runtimes are on its deployment
 * pipeline page, which a deployment that runs one runtime has no use for.
 */
export default function ProjectHomePage(): JSX.Element {
  const {t} = useTranslation();
  const paths = useRoutes<typeof RouteConfig>();
  const {selectedProject: project} = useProjectSelection();
  const {enabled: multiRuntime, runtimes} = useRuntimeManagement();
  const latestVersion = useVersions().data?.[0];
  const pipelinePath = paths.deploy.pipeline?.();
  const applications = useCount(project ? applicationsPath(project.id) : undefined);
  const agents = useCount(project ? agentsPath(project.id) : undefined);
  const users = useCount(project ? usersPath(project.id) : undefined);
  const defaultRuntime = runtimes.find((runtime: Gateway) => runtime.isDefault);
  const stages: Stage[] = [
    ...(defaultRuntime
      ? [
          {
            id: 'source',
            name: defaultRuntime.name,
            detail: t('home:project.stageSource', 'Default runtime, where you author'),
          },
        ]
      : []),
    ...(latestVersion
      ? [
          {
            id: 'version',
            name: versionLabel(latestVersion.version, latestVersion.number),
            detail: t('home:project.stageVersion', 'Latest version'),
          },
        ]
      : []),
    ...runtimes
      .filter((runtime: Gateway) => !runtime.isDefault)
      .map((runtime: Gateway) => ({
        id: runtime.id,
        name: runtime.name,
        detail: t('home:project.stageTarget', 'Deployed from a version'),
      })),
  ];
  return (
    <PageContent>
      <DocumentTitle title={project?.displayName} />
      <Stack spacing={4}>
        <Box>
          <Typography
            color="primary"
            sx={{fontSize: 11, fontWeight: 600, letterSpacing: '0.08em', textTransform: 'uppercase', mb: 1}}
          >
            {t('home:project.eyebrow', 'Project')}
          </Typography>
          <Typography variant="h1" sx={{fontSize: {xs: '2rem', md: '2.5rem'}, fontWeight: 500}} gutterBottom>
            {project?.displayName}
          </Typography>
          <Typography variant="body1" sx={{color: 'text.secondary'}}>
            {t(
              'home:project.leadOverview',
              'Everything in this project: applications, agents, users and the access rules that bind them.',
            )}
          </Typography>
        </Box>

        <Box
          sx={{display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(min(220px, 100%), 1fr))', gap: 2}}
          data-testid="project-counts"
        >
          <CountTile
            testId="project-applications"
            icon={<LayoutGrid size={22} />}
            count={applications}
            label={t('home:project.applications', 'Applications')}
          />
          <CountTile
            testId="project-agents"
            icon={<Bot size={22} />}
            count={agents}
            label={t('home:project.agents', 'Agents')}
          />
          <CountTile
            testId="project-users"
            icon={<Users size={22} />}
            count={users}
            label={t('home:project.users', 'Users')}
          />
        </Box>

        {multiRuntime && pipelinePath && (
          <Card variant="outlined" component="section" sx={{...CARD, p: '24px 28px'}} data-testid="project-pipeline">
            <Stack
              direction="row"
              sx={{alignItems: 'center', justifyContent: 'space-between', gap: 2, flexWrap: 'wrap'}}
            >
              <Box>
                <Typography
                  sx={{
                    color: 'text.secondary',
                    fontSize: 11,
                    fontWeight: 600,
                    letterSpacing: '0.08em',
                    textTransform: 'uppercase',
                  }}
                >
                  {t('home:project.pipelineEyebrow', 'Deployment pipeline')}
                </Typography>
                <Typography component="h2" sx={{fontSize: 18, fontWeight: 600, mt: 0.5}}>
                  {t('home:project.headline', 'Organized resources, promoted like code')}
                </Typography>
              </Box>
              <Button
                component={Link}
                to={pipelinePath}
                variant="contained"
                startIcon={<Rocket size={16} />}
                endIcon={<ArrowRight size={16} />}
                sx={{borderRadius: '20px', fontWeight: 600}}
              >
                {t('home:project.openPipeline', 'Open the pipeline')}
              </Button>
            </Stack>
            <Stack direction="row" sx={{alignItems: 'stretch', gap: 1.5, flexWrap: 'wrap', mt: 2.5}}>
              {stages.map((stage: Stage, index: number) => (
                <Fragment key={stage.id}>
                  {index > 0 && <ArrowRight size={18} aria-hidden style={{alignSelf: 'center', flex: 'none'}} />}
                  <Box
                    sx={{
                      flex: '1 1 180px',
                      minWidth: 0,
                      p: 1.75,
                      border: 1,
                      borderColor: 'divider',
                      borderRadius: '12px',
                    }}
                    data-testid={`project-stage-${stage.id}`}
                  >
                    <Typography sx={{fontWeight: 600}} noWrap>
                      {stage.name}
                    </Typography>
                    <Typography noWrap sx={{color: 'text.secondary', fontSize: 12}}>
                      {stage.detail}
                    </Typography>
                  </Box>
                </Fragment>
              ))}
            </Stack>
          </Card>
        )}

        <OnboardResources />
      </Stack>
    </PageContent>
  );
}
