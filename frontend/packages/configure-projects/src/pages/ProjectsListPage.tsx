// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {DocumentTitle, ExternalLink, PageLoadingAnimation, QueryErrorNotice} from '@thunderid/components';
import {useCapabilitiesContext} from '@thunderid/contexts';
import {Box, Button, PageContent, PageTitle, SearchBar, Stack, Typography} from '@wso2/oxygen-ui';
import {AppWindow, Bot, FolderKanban, Plus, Sparkles, Users, Workflow} from '@wso2/oxygen-ui-icons-react';
import {useMemo, useState, type ReactNode} from 'react';
import {useTranslation} from 'react-i18next';
import {useNavigate} from 'react-router';
import ProjectCard from '../components/ProjectCard';
import ProjectDeleteDialog from '../components/ProjectDeleteDialog';
import useProjectRoutes from '../hooks/useProjectRoutes';
import useProjectSelection from '../hooks/useProjectSelection';
import type {Project} from '../models/project';

const ILLUSTRATION_TILES = [
  {key: 'app', icon: <AppWindow size={22} />, color: 'primary', sx: {top: 34, left: 18, transform: 'rotate(-14deg)'}},
  {key: 'agent', icon: <Bot size={22} />, color: 'info', sx: {top: 6, left: 82, transform: 'rotate(-6deg)'}},
  {key: 'flow', icon: <Workflow size={22} />, color: 'warning', sx: {top: 8, right: 70, transform: 'rotate(8deg)'}},
  {key: 'user', icon: <Users size={22} />, color: 'success', sx: {top: 40, right: 14, transform: 'rotate(16deg)'}},
] as const;

/** Resource tiles gathering into a project, drawn above the empty projects page. */
function ProjectsIllustration(): ReactNode {
  return (
    <Box aria-hidden sx={{position: 'relative', width: 240, height: 150}}>
      {ILLUSTRATION_TILES.map((tile) => (
        <Box
          key={tile.key}
          sx={{
            position: 'absolute',
            ...tile.sx,
            width: 48,
            height: 48,
            borderRadius: 2,
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'center',
            color: `${tile.color}.main`,
            bgcolor: 'background.paper',
            border: 1,
            borderColor: `${tile.color}.main`,
            boxShadow: 2,
          }}
        >
          {tile.icon}
        </Box>
      ))}
      <Box sx={{position: 'absolute', top: 2, left: 30, color: 'warning.main'}}>
        <Sparkles size={18} />
      </Box>
      <Box sx={{position: 'absolute', top: 64, right: 72, color: 'warning.main'}}>
        <Sparkles size={14} />
      </Box>
      <Box
        sx={{
          position: 'absolute',
          bottom: 0,
          left: '50%',
          transform: 'translateX(-50%)',
          width: 76,
          height: 64,
          borderRadius: 3,
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'center',
          color: 'primary.contrastText',
          bgcolor: 'primary.main',
          boxShadow: 4,
        }}
      >
        <FolderKanban size={32} />
      </Box>
    </Box>
  );
}

/** Shown in place of the list until the first project exists, saying what projects are for. */
function NoProjects({canCreate, onCreate}: {canCreate: boolean; onCreate: () => void}): ReactNode {
  const {t} = useTranslation();
  const {projectsRequired} = useCapabilitiesContext();

  return (
    <Stack alignItems="center" spacing={2} sx={{py: 8, textAlign: 'center'}} data-testid="projects-empty">
      <ProjectsIllustration />
      <Typography variant="h5">{t('projects:empty.title', 'Group resources by product or team')}</Typography>
      <Typography variant="body1" color="text.secondary" sx={{maxWidth: 560}}>
        {projectsRequired
          ? t(
              'projects:empty.bodyRequired',
              'Applications, agents, flows and the other resources of a product or team are created in a project, and each project is released on its own. Create a project to start.',
            )
          : t(
              'projects:empty.body',
              'Put the applications, agents and flows of one product in a project so it is managed and released on its own. Everything else stays with the organization and is shared by every project.',
            )}
      </Typography>
      {canCreate && (
        <Button variant="contained" startIcon={<Plus size={18} />} onClick={onCreate}>
          {t('projects:empty.create', 'Create a project')}
        </Button>
      )}
      <ExternalLink docKey="projects" />
    </Stack>
  );
}

/**
 * Every project in the deployment, shown once the project selection is cleared. Opening a project
 * selects it and opens its overview.
 */
export default function ProjectsListPage(): ReactNode {
  const {t} = useTranslation();
  const navigate = useNavigate();
  const routes = useProjectRoutes();
  const {can} = useCapabilitiesContext();
  const {projects, isLoading, error, refetch, selectProject} = useProjectSelection();
  const [search, setSearch] = useState('');
  const [projectToDelete, setProjectToDelete] = useState<Project | null>(null);

  const filtered = useMemo(() => {
    const query = search.trim().toLowerCase();
    if (!query) {
      return projects;
    }

    return projects.filter((project) =>
      [project.displayName, project.handle, project.description ?? ''].some((value) =>
        value.toLowerCase().includes(query),
      ),
    );
  }, [projects, search]);

  const handleOpen = (project: Project): void => {
    selectProject(project.handle);
  };

  const title = t('projects:listing.title', 'All projects');
  const hasNoProjects = !isLoading && !error && projects.length === 0;

  const openCreate = (): void => {
    void navigate(routes.projects.create());
  };

  const renderBody = (): ReactNode => {
    if (isLoading) {
      return <PageLoadingAnimation />;
    }

    if (error) {
      return <QueryErrorNotice error={error} t={t} variant="inline" onRetry={refetch} />;
    }

    if (filtered.length === 0) {
      return (
        <Typography variant="body2" color="text.secondary" sx={{py: 6, textAlign: 'center'}}>
          {t('projects:listing.noMatches', 'No matching projects')}
        </Typography>
      );
    }

    return (
      <Box sx={{display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(min(280px, 100%), 1fr))', gap: 2}}>
        {filtered.map((project) => (
          <ProjectCard key={project.id} project={project} onOpen={handleOpen} onDelete={setProjectToDelete} />
        ))}
      </Box>
    );
  };

  return (
    <PageContent>
      <DocumentTitle title={title} />
      <PageTitle>
        <PageTitle.Header>{title}</PageTitle.Header>
        <PageTitle.SubHeader>
          {t(
            'projects:listing.subtitle',
            'Projects group the resources of a product or team, each with its own deployment pipeline.',
          )}
        </PageTitle.SubHeader>
        <PageTitle.Actions>
          {can('project', 'create') && (
            <Button variant="contained" startIcon={<Plus size={18} />} onClick={openCreate}>
              {t('projects:listing.add', 'Add project')}
            </Button>
          )}
        </PageTitle.Actions>
      </PageTitle>
      {hasNoProjects ? (
        <NoProjects canCreate={can('project', 'create')} onCreate={openCreate} />
      ) : (
        <Stack spacing={3}>
          <SearchBar
            fullWidth
            size="small"
            value={search}
            onChange={(event) => setSearch(event.target.value)}
            placeholder={t('projects:listing.search', 'Search projects')}
            slotProps={{htmlInput: {'aria-label': t('projects:listing.search', 'Search projects')}}}
          />
          {renderBody()}
        </Stack>
      )}
      <ProjectDeleteDialog project={projectToDelete} onClose={() => setProjectToDelete(null)} />
    </PageContent>
  );
}
