// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useQueries, useQuery} from '@tanstack/react-query';
import {DocumentTitle} from '@thunderid/components';
import {useProjects, useRuntimeManagement, useVersions, type Project} from '@thunderid/configure-gateways';
import {useProjectSelection} from '@thunderid/configure-projects';
import {useCapabilitiesContext} from '@thunderid/contexts';
import {User} from '@thunderid/react';
import {
  Avatar,
  Box,
  Button,
  ButtonBase,
  Card,
  CircularProgress,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  PageContent,
  Radio,
  Stack,
  Typography,
  alpha,
} from '@wso2/oxygen-ui';
import {ArrowRight, Bot, Folder, Layers, LayoutGrid} from '@wso2/oxygen-ui-icons-react';
import {useState, type JSX, type ReactNode} from 'react';
import {useTranslation} from 'react-i18next';
import {Link, useNavigate} from 'react-router';
import DefaultEndpointsCard from '../components/DefaultEndpointsCard';
import QuickActionsCard from '../components/QuickActionsCard';
import RecentActivityCard from '../components/RecentActivityCard';
import RuntimeManagementCard from '../components/RuntimeManagementCard';
import RouteConfig from '../configs/RouteConfig';
import useProjectCounts, {agentsPath, applicationsPath, countKey, useCountReader} from '../hooks/useProjectCounts';

const applicationsOf = (project: Project): string => applicationsPath(project.id);
const agentsOf = (project: Project): string => agentsPath(project.id);

/**
 * How many applications or agents there are, and how many projects hold any. Where projects are optional,
 * the total also counts those of the organization, read from everyPath; otherwise every one is in a project.
 */
function useAcross(
  projects: Project[],
  pathOf: (project: Project) => string,
  everyPath: string | undefined,
): {total?: number; projects: number} {
  const {read, runtimeId, ready} = useCountReader();
  const results = useQueries({
    queries: projects.map((project: Project) => ({
      queryKey: countKey(runtimeId, pathOf(project)),
      queryFn: () => read(pathOf(project)),
      enabled: ready,
      retry: false,
      staleTime: 60_000,
    })),
  });
  const every = useQuery<number>({
    queryKey: countKey(runtimeId, everyPath),
    queryFn: () => read(everyPath ?? ''),
    enabled: ready && everyPath !== undefined,
    retry: false,
    staleTime: 60_000,
  });
  const allRead = results.every((result) => result.data !== undefined);
  const counts = results.map((result) => result.data ?? 0);
  const projectsHolding = allRead ? counts.filter((count: number) => count > 0).length : 0;
  // Where the total is read on its own, it does not wait on the projects' counts.
  if (everyPath !== undefined) {
    return every.data === undefined ? {projects: projectsHolding} : {total: every.data, projects: projectsHolding};
  }
  if (!allRead) return {projects: 0};
  return {total: counts.reduce((sum: number, count: number) => sum + count, 0), projects: projectsHolding};
}

/** A section of the overview: a heading with what it holds. */
function Section({
  title,
  subtitle = undefined,
  action = undefined,
  children = undefined,
  testId,
}: {
  title: ReactNode;
  subtitle?: string;
  action?: ReactNode;
  children?: ReactNode;
  testId: string;
}): JSX.Element {
  return (
    <Card variant="outlined" sx={{p: 3}} component="section" data-testid={testId}>
      <Stack direction="row" spacing={2} sx={{alignItems: 'flex-start', mb: children ? 2 : 0, flexWrap: 'wrap'}}>
        <Box sx={{flex: 1, minWidth: 240}}>
          <Typography variant="h6" component="h2">
            {title}
          </Typography>
          {subtitle && (
            <Typography variant="body2" sx={{color: 'text.secondary'}}>
              {subtitle}
            </Typography>
          )}
        </Box>
        {action}
      </Stack>
      {children}
    </Card>
  );
}

/** One project, with how many applications and agents it holds; it opens the project. */
function ProjectRow({project, onOpen}: {project: Project; onOpen: () => void}): JSX.Element {
  const counts = useProjectCounts(project.id);
  return (
    <ButtonBase
      onClick={onOpen}
      sx={{
        display: 'flex',
        justifyContent: 'flex-start',
        gap: 2,
        width: '100%',
        textAlign: 'left',
        px: 2,
        py: 1.5,
        border: 1,
        borderColor: 'divider',
        borderRadius: 1,
        '&:hover': {bgcolor: 'action.hover'},
      }}
      data-testid={`organization-project-${project.id}`}
    >
      <Typography variant="body1" noWrap sx={{fontWeight: 500, flex: 1, minWidth: 0}}>
        {project.displayName}
      </Typography>
      <Typography variant="body2" sx={{color: 'text.secondary'}}>
        {counts}
      </Typography>
      <ArrowRight size={16} />
    </ButtonBase>
  );
}

/** One project to choose in the picker, with what it holds. */
function PickerOption({
  project,
  checked,
  onChoose,
}: {
  project: Project;
  checked: boolean;
  onChoose: () => void;
}): JSX.Element {
  const counts = useProjectCounts(project.id);
  return (
    <ButtonBase
      onClick={onChoose}
      role="radio"
      aria-checked={checked}
      sx={{
        display: 'flex',
        justifyContent: 'flex-start',
        gap: 1,
        width: '100%',
        textAlign: 'left',
        px: 1,
        py: 1,
        border: 1,
        borderColor: checked ? 'primary.main' : 'divider',
        borderRadius: 1,
      }}
      data-testid={`project-picker-${project.id}`}
    >
      <Radio checked={checked} size="small" tabIndex={-1} />
      <Box sx={{flex: 1, minWidth: 0}}>
        <Typography variant="body2" noWrap sx={{fontWeight: 500}}>
          {project.displayName}
        </Typography>
        <Typography variant="caption" sx={{color: 'text.secondary'}}>
          {counts}
        </Typography>
      </Box>
    </ButtonBase>
  );
}

/** What the project picker was opened for: a new application or agent. */
type Pick = 'application' | 'agent';

/** A person's first name, as their profile gives it. */
const firstNameOf = (user: unknown): string | undefined => {
  const name = (user as {name?: unknown} | null)?.name;
  return typeof name === 'string' && name ? name.split(' ')[0] : undefined;
};

export interface OrganizationHomePageProps {
  /** Offers to create a project, where the console can. */
  canCreateProject?: boolean;
}

/**
 * The organization's overview: how configuration moves from the runtime it is authored on, through versions, to the
 * runtimes it is deployed to, the applications and agents the projects hold on the runtime chosen, and the projects
 * themselves.
 */
export default function OrganizationHomePage({canCreateProject = true}: OrganizationHomePageProps): JSX.Element {
  const {t} = useTranslation();
  const navigate = useNavigate();
  const {can, projectsRequired} = useCapabilitiesContext();
  const mayCreateProject = canCreateProject && can('project', 'create');
  const {enabled: multiRuntime, canRegister} = useRuntimeManagement();
  const versions = useVersions();
  const {projects, selectProject: select} = useProjectSelection();
  const projectList = useProjects();
  const applications = useAcross(
    projects,
    applicationsOf,
    projectsRequired ? undefined : '/applications?includeAll=true',
  );
  const agents = useAcross(projects, agentsOf, projectsRequired ? undefined : '/agents?includeAll=true');
  const [picking, setPicking] = useState<Pick | null>(null);
  const [chosen, setChosen] = useState<string | null>(null);

  const handleOf = (id: string): string | undefined => projects.find((project) => project.id === id)?.handle;
  const openProject = (id: string): void => {
    const handle = handleOf(id);
    if (handle) select(handle);
  };
  const pick = (purpose: Pick, preferred: string | undefined = undefined): void => {
    setChosen(preferred ?? projects[0]?.id ?? null);
    setPicking(purpose);
  };
  // On a deployment that requires projects a new application or agent is created in a project the admin picks;
  // otherwise it is created at the organization level.
  const createIn = (purpose: Pick, path: string): void => {
    if (projectsRequired) pick(purpose);
    else void navigate(path);
  };
  const proceed = (): void => {
    const handle = chosen ? handleOf(chosen) : undefined;
    if (!handle || !picking) return;
    setPicking(null);
    if (picking === 'application') select(handle, RouteConfig.applications.types());
    else if (picking === 'agent') select(handle, RouteConfig.agents.create());
    else select(handle);
  };

  const pickerText: Record<Pick, {title: string; subtitle: string; note: string}> = {
    application: {
      title: t('home:organization.newApplication', 'New application'),
      subtitle: t(
        'home:organization.pickApplicationSubtitle',
        'Applications belong to a project. Choose where this one lives.',
      ),
      note: t('home:organization.pickCreateNote', "It will be deployed through this project's pipeline."),
    },
    agent: {
      title: t('home:organization.newAgent', 'New agent'),
      subtitle: t('home:organization.pickAgentSubtitle', 'Agents belong to a project. Choose where this one lives.'),
      note: t('home:organization.pickCreateNote', "It will be deployed through this project's pipeline."),
    },
  };

  const kpiTile = (testId: string, icon: ReactNode, count: number | undefined, label: string): JSX.Element => (
    <Card
      variant="outlined"
      sx={{
        display: 'flex',
        alignItems: 'center',
        gap: 2,
        p: 2.25,
        borderRadius: '12px',
        // The same surface as the How it works card below it.
        bgcolor: 'background.paper',
        border: 1,
        borderColor: 'divider',
      }}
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
      <Stack spacing={0.5}>
        <Typography component="span" sx={{fontSize: 28, fontWeight: 500, lineHeight: 1}}>
          {count ?? '·'}
        </Typography>
        <Typography component="span" sx={{color: 'text.secondary', fontSize: 13}}>
          {label}
        </Typography>
      </Stack>
    </Card>
  );

  return (
    <PageContent>
      <DocumentTitle title={t('home:organization.title', 'Overview')} />
      <Stack spacing={4}>
        <User>
          {(user) => (
            <Box>
              <Typography variant="h1" sx={{fontSize: {xs: '2rem', md: '2.5rem'}, fontWeight: 500}} gutterBottom>
                {t('home:organization.hello', 'Hello, {{name}}', {
                  name: firstNameOf(user) ?? t('home:organization.there', 'there'),
                })}
              </Typography>
              <Typography variant="body1" sx={{color: 'text.secondary'}}>
                {t(
                  'home:organization.lead',
                  'Shared settings here apply to every project. Each project manages its resources in isolation and propagates them to production through a dedicated pipeline.',
                )}
              </Typography>
            </Box>
          )}
        </User>

        <Box
          component="section"
          aria-label={t('home:organization.applicationsAndAgents', 'Applications and agents')}
          sx={{display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(min(220px, 100%), 1fr))', gap: 2}}
          data-testid="organization-applications-and-agents"
        >
          {kpiTile(
            'organization-applications',
            <LayoutGrid size={22} />,
            applications.total,
            t('home:organization.applicationsTitle', 'Applications'),
          )}
          {kpiTile(
            'organization-agents',
            <Bot size={22} />,
            agents.total,
            t('home:organization.agentsTitle', 'Agents'),
          )}
          {kpiTile(
            'organization-project-count',
            <Folder size={22} />,
            projects.length,
            t('home:organization.projectsTitle', 'Projects'),
          )}
          {multiRuntime &&
            kpiTile(
              'organization-versions',
              <Layers size={22} />,
              versions.data?.length,
              t('home:organization.versionsCaptured', 'Versions captured'),
            )}
        </Box>

        <DefaultEndpointsCard />

        <RuntimeManagementCard />

        <QuickActionsCard
          onNewApplication={
            can('app', 'create') ? () => createIn('application', RouteConfig.applications.types()) : undefined
          }
          onNewAgent={can('agent', 'create') ? () => createIn('agent', RouteConfig.agents.create()) : undefined}
          withRuntimes={multiRuntime}
          canRegister={canRegister && can('gateway', 'create')}
        />

        <Box sx={{display: 'flex', flexWrap: 'wrap', gap: 2.5, alignItems: 'stretch'}}>
          <Box sx={{flex: '1 1 420px', minWidth: 0, display: 'flex', '& > *': {flex: 1}}}>
            <Section
              title={t('home:organization.projectsCount', 'Projects · {{count}}', {count: projects.length})}
              subtitle={t('home:organization.projectsLead', 'Each project holds its own applications and agents.')}
              action={
                mayCreateProject ? (
                  <Button variant="outlined" size="small" onClick={() => void navigate(RouteConfig.projects.create())}>
                    {t('home:organization.createProject', 'Create project')}
                  </Button>
                ) : undefined
              }
              testId="organization-projects"
            >
              {projectList.isLoading && <CircularProgress size={20} />}
              <Stack spacing={1}>
                {projects.map((project: Project) => (
                  <ProjectRow key={project.id} project={project} onOpen={() => openProject(project.id)} />
                ))}
              </Stack>
            </Section>
          </Box>
          {multiRuntime && <RecentActivityCard />}
        </Box>
      </Stack>

      <Dialog open={picking !== null} onClose={() => setPicking(null)} fullWidth maxWidth="xs">
        {picking && (
          <>
            <DialogTitle>
              {pickerText[picking].title}
              <Typography variant="body2" component="div" sx={{color: 'text.secondary'}}>
                {pickerText[picking].subtitle}
              </Typography>
            </DialogTitle>
            <DialogContent>
              <Typography variant="overline" sx={{color: 'text.secondary'}}>
                {t('home:organization.pickProject', 'Project')}
              </Typography>
              <Stack spacing={1} role="radiogroup" data-testid="project-picker">
                {projects.map((project: Project) => (
                  <PickerOption
                    key={project.id}
                    project={project}
                    checked={chosen === project.id}
                    onChoose={() => setChosen(project.id)}
                  />
                ))}
              </Stack>
              <Typography variant="caption" component="div" sx={{color: 'text.secondary', mt: 1.5}}>
                {pickerText[picking].note}{' '}
                {mayCreateProject && (
                  <Box
                    component={Link}
                    to={RouteConfig.projects.create()}
                    sx={{color: 'primary.main'}}
                    onClick={() => setPicking(null)}
                  >
                    {t('home:organization.needProject', 'Need a new project? Create one.')}
                  </Box>
                )}
              </Typography>
            </DialogContent>
            <DialogActions>
              <Button onClick={() => setPicking(null)}>{t('home:organization.pickCancel', 'Cancel')}</Button>
              <Button variant="contained" onClick={proceed} disabled={!chosen} data-testid="project-picker-continue">
                {t('home:organization.pickContinue', 'Continue')}
              </Button>
            </DialogActions>
          </>
        )}
      </Dialog>
    </PageContent>
  );
}
