// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {
  DocumentTitle,
  EmptyListNotice,
  ExternalLink,
  PageLoadingAnimation,
  QueryErrorNotice,
} from '@thunderid/components';
import {useCapabilitiesContext} from '@thunderid/contexts';
import {Box, Button, PageContent, PageTitle, SearchBar, Stack, StatusIllustration, Typography} from '@wso2/oxygen-ui';
import {Plus} from '@wso2/oxygen-ui-icons-react';
import {useMemo, useState, type ReactNode} from 'react';
import {useTranslation} from 'react-i18next';
import {useNavigate} from 'react-router';
import ProjectCard from '../components/ProjectCard';
import ProjectDeleteDialog from '../components/ProjectDeleteDialog';
import useProjectRoutes from '../hooks/useProjectRoutes';
import useProjectSelection from '../hooks/useProjectSelection';
import type {Project} from '../models/project';

/** Shown in place of the list until the first project exists, saying what projects are for. */
function NoProjects({canCreate, onCreate}: {canCreate: boolean; onCreate: () => void}): ReactNode {
  const {t} = useTranslation();
  const {projectsRequired} = useCapabilitiesContext();

  return (
    <Box data-testid="projects-empty">
      <EmptyListNotice
        illustration={
          <StatusIllustration status="create-project" width={360} decorative sx={{maxWidth: '100%', height: 'auto'}} />
        }
        title={t('projects:empty.title', 'Scope resources to a product or team')}
        description={
          projectsRequired
            ? t(
                'projects:empty.bodyRequired',
                'Applications, agents, flows and the other resources of a product or team are created in a project, and each project is released on its own. Create a project to start.',
              )
            : t(
                'projects:empty.body',
                'A project holds the applications, agents, flows and other resources of one product, so they are managed and deployed on their own. What the organization holds, such as connections and identity types, is shared by every project.',
              )
        }
        action={
          <Stack spacing={1} sx={{alignItems: 'center'}}>
            {canCreate && (
              <Button variant="contained" startIcon={<Plus size={18} />} onClick={onCreate}>
                {t('projects:empty.create', 'Create a project')}
              </Button>
            )}
            <ExternalLink docKey="projects" />
          </Stack>
        }
      />
    </Box>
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

  const title = t('projects:listing.title', 'Projects');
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
        <Typography variant="body2" sx={{color: 'text.secondary', py: 6, textAlign: 'center'}}>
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
          {t('projects:listing.subtitle', 'Manage your projects and the resources scoped to them')}
        </PageTitle.SubHeader>
        <PageTitle.Actions>
          {/* While there are no projects, the empty notice offers the create action in place of the title. */}
          {can('project', 'create') && !hasNoProjects && (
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
