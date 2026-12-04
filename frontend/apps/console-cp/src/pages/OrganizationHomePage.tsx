// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useQueries} from '@tanstack/react-query';
import {DocumentTitle} from '@thunderid/components';
import {useProjects, type Project} from '@thunderid/configure-gateways';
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
import {
  ArrowRight,
  Bot,
  LayoutGrid,
  Plus,
} from '@wso2/oxygen-ui-icons-react';
import {useState, type JSX, type ReactNode} from 'react';
import {useTranslation} from 'react-i18next';
import {Link, useNavigate} from 'react-router';
import RouteConfig from '../configs/RouteConfig';
import useProjectCounts, {agentsPath, applicationsPath, useCountReader} from '../hooks/useProjectCounts';

const applicationsOf = (project: Project): string => applicationsPath(project.id);
const agentsOf = (project: Project): string => agentsPath(project.id);

/** How many applications or agents the projects hold together, and how many projects hold any. */
function useAcross(projects: Project[], pathOf: (project: Project) => string): {total?: number; projects: number} {
  const read = useCountReader();
  const results = useQueries({
    queries: projects.map((project: Project) => ({
      queryKey: ['organization-home-count', pathOf(project)],
      queryFn: () => read(pathOf(project)),
      retry: false,
      staleTime: 60_000,
    })),
  });
  if (results.some((result) => result.data === undefined)) return {projects: 0};
  const counts = results.map((result) => result.data ?? 0);
  return {
    total: counts.reduce((sum: number, count: number) => sum + count, 0),
    projects: counts.filter((count: number) => count > 0).length,
  };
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
      <Stack direction="row" spacing={2} alignItems="flex-start" sx={{mb: children ? 2 : 0, flexWrap: 'wrap'}}>
        <Box sx={{flex: 1, minWidth: 240}}>
          <Typography variant="h6" component="h2">
            {title}
          </Typography>
          {subtitle && (
            <Typography variant="body2" color="text.secondary">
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
      <Typography variant="body1" fontWeight={500} sx={{flex: 1, minWidth: 0}} noWrap>
        {project.displayName}
      </Typography>
      <Typography variant="body2" color="text.secondary">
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
        <Typography variant="body2" fontWeight={500} noWrap>
          {project.displayName}
        </Typography>
        <Typography variant="caption" color="text.secondary">
          {counts}
        </Typography>
      </Box>
    </ButtonBase>
  );
}

/** What the project picker was opened for: a new application or agent. */
type Pick = 'application' | 'agent';

/** The rounded buttons of the overview, as the design draws them. */
const PILL = {minHeight: 40, px: 2, borderRadius: '20px', fontSize: 13, fontWeight: 600, whiteSpace: 'nowrap'};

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
 * The organization's overview: the applications and agents the projects hold, and the projects themselves.
 * How configuration moves through the gateways is on a project's gateway deployments page.
 */
export default function OrganizationHomePage({
  canCreateProject = true,
}: OrganizationHomePageProps): JSX.Element {
  const {t} = useTranslation();
  const navigate = useNavigate();
  const {can} = useCapabilitiesContext();
  const mayCreateProject = canCreateProject && can('project', 'create');
  const {projects, selectProject: select} = useProjectSelection();
  const projectList = useProjects();
  const applications = useAcross(projects, applicationsOf);
  const agents = useAcross(projects, agentsOf);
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

  const acrossTile = (
    kind: 'applications' | 'agents',
    icon: ReactNode,
    across: {total?: number; projects: number},
    lead: string,
    action: string,
    onAction: (() => void) | undefined,
  ): JSX.Element => (
    <Card
      variant="outlined"
      sx={{
        display: 'flex',
        alignItems: 'center',
        gap: 2,
        p: 2.5,
        borderRadius: '12px',
        // The same surface as the How it works card below it.
        bgcolor: 'background.paper',
        border: 1,
        borderColor: 'divider',
      }}
      data-testid={`organization-${kind}`}
    >
      <Avatar
        variant="rounded"
        sx={{
          width: 48,
          height: 48,
          borderRadius: '12px',
          bgcolor: (theme) => alpha(theme.palette.primary.main, 0.14),
          color: 'primary.main',
        }}
      >
        {icon}
      </Avatar>
      <Stack spacing={0.25} sx={{flex: '1 1 auto', minWidth: 0}}>
        <Stack direction="row" spacing={1.25} alignItems="baseline">
          <Typography component="span" sx={{fontSize: 28, fontWeight: 500, lineHeight: 1}}>
            {across.total ?? '·'}
          </Typography>
          <Typography component="span" sx={{fontSize: 16, fontWeight: 600}}>
            {kind === 'applications'
              ? t('home:organization.applicationsLabel', 'applications')
              : t('home:organization.agentsLabel', 'agents')}
          </Typography>
        </Stack>
        <Typography color="text.secondary" sx={{fontSize: 13}}>
          {lead}
        </Typography>
        <Typography color="text.secondary" sx={{fontSize: 12, opacity: 0.8}}>
          {t('home:organization.acrossProjects', {
            count: across.projects,
            defaultValue_one: 'Across {{count}} project',
            defaultValue_other: 'Across {{count}} projects',
          })}
        </Typography>
      </Stack>
      {onAction && (
        <Button
          variant="contained"
          startIcon={<Plus size={16} />}
          onClick={onAction}
          disabled={projects.length === 0}
          sx={{...PILL, flex: '0 0 auto'}}
        >
          {action}
        </Button>
      )}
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
              <Typography variant="body1" color="text.secondary">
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
          sx={{display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(min(380px, 100%), 1fr))', gap: 2}}
          data-testid="organization-applications-and-agents"
        >
          {acrossTile(
            'applications',
            <LayoutGrid size={24} />,
            applications,
            t('home:organization.applicationsLead', 'Web, mobile and API clients that sign users in'),
            t('home:organization.newApplication', 'New application'),
            can('app', 'create') ? () => pick('application') : undefined,
          )}
          {acrossTile(
            'agents',
            <Bot size={24} />,
            agents,
            t('home:organization.agentsLead', 'AI agents with their own identity and access'),
            t('home:organization.newAgent', 'New agent'),
            can('agent', 'create') ? () => pick('agent') : undefined,
          )}
        </Box>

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
      </Stack>

      <Dialog open={picking !== null} onClose={() => setPicking(null)} fullWidth maxWidth="xs">
        {picking && (
          <>
            <DialogTitle>
              {pickerText[picking].title}
              <Typography variant="body2" color="text.secondary" component="div">
                {pickerText[picking].subtitle}
              </Typography>
            </DialogTitle>
            <DialogContent>
              <Typography variant="overline" color="text.secondary">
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
              <Typography variant="caption" color="text.secondary" component="div" sx={{mt: 1.5}}>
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
