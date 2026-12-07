// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {Box, ButtonBase, Header, HeaderBreadcrumbs} from '@wso2/oxygen-ui';
import {Home} from '@wso2/oxygen-ui-icons-react';
import type {ReactNode} from 'react';
import {useTranslation} from 'react-i18next';
import {Link} from 'react-router';
import useBreadcrumbPersistence from './useBreadcrumbPersistence';
import useCurrentOrganization, {type CurrentOrganization} from './useCurrentOrganization';
import useProjectLevel, {type BreadcrumbLevel} from './useProjectLevel';
import RouteConfig from '../../configs/RouteConfig';

interface TrailProps {
  /** The organization the token names, kept in storage for the other consoles. */
  organization: CurrentOrganization | undefined;
  /** The organization is still being looked up, so nothing is stored yet. */
  organizationLoading: boolean;
  /** The project level, or null on pages without one. */
  project: BreadcrumbLevel | null;
}

/** Between crumbs, as HeaderBreadcrumbs puts it between its levels. */
const SEPARATOR = '/';

/**
 * The first crumb: home, the organization's overview, shown while in a project. HeaderBreadcrumbs has no place for a
 * crumb ahead of its levels, so this one follows its look with the theme's own values: its name's type, padding and
 * hover, the theme's corner radius and ButtonBase focus ring, and its separator's colour and spacing.
 */
function HomeCrumb(): ReactNode {
  const {t} = useTranslation();
  return (
    <>
      <ButtonBase
        component={Link}
        to={RouteConfig.home.list()}
        sx={{
          typography: 'body1',
          px: 1,
          py: 0.5,
          borderRadius: 1,
          color: 'text.primary',
          whiteSpace: 'nowrap',
          gap: 0.75,
          '& svg': {width: 18, height: 18, color: 'text.secondary'},
          '&:hover': {bgcolor: 'action.selected'},
        }}
        data-testid="breadcrumb-home"
      >
        <Home aria-hidden />
        {t('common:header.home', 'Home')}
      </ButtonBase>
      <Box component="span" aria-hidden sx={{flex: 'none', px: 0.5, color: 'text.secondary', userSelect: 'none'}}>
        {SEPARATOR}
      </Box>
    </>
  );
}

function Trail({organization, organizationLoading, project}: TrailProps): ReactNode {
  // The selection is kept in storage for the other consoles. This console never reads it back: it opens wherever its
  // URL says, and / leads to the organization's home.
  useBreadcrumbPersistence(organization, organizationLoading, project);
  // The console works in the one organization its token names, so there is no organization to show or switch to.
  // With no projects there is no project to show either, nor a project to be in, so nothing needs a way back: the
  // pages are the organization's, and its home is first in the sidebar. A failed read stays, so its menu shows the
  // error and opening it reads the projects again.
  if (!project || (!project.level.loading && !project.level.error && project.level.items.length === 0)) {
    return null;
  }

  return (
    <Header.Switchers showDivider={false}>
      <Box sx={{display: 'flex', alignItems: 'center', minWidth: 0}}>
        {/* Only inside a project; outside one the trail is already at home. */}
        {project.level.selectedId && <HomeCrumb />}
        <HeaderBreadcrumbs
          levels={[project.level]}
          separator={SEPARATOR}
          onSelect={(_levelId, item) => project.onSelect?.(item)}
          onNavigate={(_levelId, item) => project.onNavigate?.(item)}
          onCreate={() => project.onCreate?.()}
          onManage={() => project.onManage?.()}
          onOpen={() => project.onOpen?.()}
        />
      </Box>
    </Header.Switchers>
  );
}

function TrailWithProject({organization, organizationLoading}: Omit<TrailProps, 'project'>): ReactNode {
  const project = useProjectLevel();

  return <Trail organization={organization} organizationLoading={organizationLoading} project={project} />;
}

/**
 * Where the console is, as a breadcrumb in the header: Home, then the project. Home opens the organization's home;
 * the project's name opens the project's home and its caret switches to another project. The organization is called
 * Home rather than named, as the console only ever works in one.
 */
export default function ContextBreadcrumbs({showProject = true}: {showProject?: boolean}): ReactNode {
  const {organization, isLoading: organizationLoading} = useCurrentOrganization();

  // On a gateway's pages there is no project to show; the gateway is chosen in the sidebar.
  return showProject ? (
    <TrailWithProject organization={organization} organizationLoading={organizationLoading} />
  ) : (
    <Trail organization={organization} organizationLoading={organizationLoading} project={null} />
  );
}
