// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useProjectRoutes, useProjectSelection} from '@thunderid/configure-projects';
import {useCapabilitiesContext} from '@thunderid/contexts';
import type {HeaderBreadcrumbsItem, HeaderBreadcrumbsLevel} from '@wso2/oxygen-ui';
import {BoxIcon} from '@wso2/oxygen-ui-icons-react';
import {useTranslation} from 'react-i18next';
import {useLocation, useNavigate} from 'react-router';

/** A breadcrumb level, and the console's handlers for the events HeaderBreadcrumbs raises on it. */
export interface BreadcrumbLevel {
  level: HeaderBreadcrumbsLevel;
  /** A different entry was picked in the level's menu. */
  onSelect?: (item: HeaderBreadcrumbsItem) => void;
  /** The level's name was clicked, to go to that entry's page. */
  onNavigate?: (item: HeaderBreadcrumbsItem) => void;
  /** "New" was picked in the level's menu. Without it the level offers none. */
  onCreate?: () => void;
  /** "Manage" was picked in the level's menu. Without it the level offers none. */
  onManage?: () => void;
  /** The level's menu opened. Reads the level again when the last read failed. */
  onOpen?: () => void;
}

export const PROJECT_LEVEL = 'project';

/**
 * The project level of the header's breadcrumb: the deployment's projects, keyed by handle, the name a project's
 * pages are under. With no projects its items are empty; the trail hides then, and the stored selection still follows.
 * A failed read keeps the level, with its error, and opening its menu reads the projects again.
 */
export default function useProjectLevel(): BreadcrumbLevel {
  const {t} = useTranslation();
  const navigate = useNavigate();
  const routes = useProjectRoutes();
  const {pathname} = useLocation();
  const {projects, selectedProject, isLoading, error, refetch, selectProject} = useProjectSelection();
  const {can} = useCapabilitiesContext();

  // A project's description shows under its name, and a project without one shows its name alone.
  const items: HeaderBreadcrumbsItem[] = projects.map((project) => ({
    id: project.handle,
    name: project.displayName,
    description: project.description,
  }));

  // The other project opens on the same section; a resource of this project has no page in the other. Opened from
  // outside a project, it starts on its overview.
  const switchTo = (handle: string): void => {
    if (!selectedProject) {
      selectProject(handle);
      return;
    }
    const home = routes.projects.home(selectedProject.handle);
    const section = pathname.startsWith(`${home}/`) ? pathname.slice(home.length + 1).split('/')[0] : '';
    selectProject(handle, section ? `/${section}` : undefined);
  };

  const canCreate = can('project', 'create');

  return {
    level: {
      id: PROJECT_LEVEL,
      label: t('common:header.project', 'Project'),
      pluralLabel: t('common:header.projects', 'Projects'),
      icon: <BoxIcon />,
      items,
      selectedId: selectedProject?.handle ?? null,
      loading: isLoading,
      error: error ? t('projects:switcher.loadError', 'Could not load the projects.') : undefined,
      createAction: canCreate ? undefined : false,
    },
    onSelect: (item) => switchTo(item.id),
    // The project's name opens its home.
    onNavigate: (item) => selectProject(item.id),
    onCreate: canCreate ? () => void navigate(routes.projects.create()) : undefined,
    // Leaving the project for the list takes the place of the selector's clear button.
    onManage: () => void navigate(routes.projects.list()),
    onOpen: error ? refetch : undefined,
  };
}
