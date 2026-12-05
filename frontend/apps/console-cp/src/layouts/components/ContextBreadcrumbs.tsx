// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {Box, ButtonBase, Header, HeaderBreadcrumbs, Typography} from '@wso2/oxygen-ui';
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
  /** The project level, or null on pages without one. */
  project: BreadcrumbLevel | null;
}

/** The first crumb: home: the organization's overview, shown while in a project. */
function HomeCrumb(): ReactNode {
  const {t} = useTranslation();
  return (
    <>
      <ButtonBase
        component={Link}
        to={RouteConfig.home.list()}
        sx={(theme) => ({
          ...theme.typography.body1,
          px: 1,
          py: 0.5,
          borderRadius: '6px',
          color: 'text.primary',
          whiteSpace: 'nowrap',
          display: 'inline-flex',
          alignItems: 'center',
          gap: 0.75,
          '& svg': {width: 18, height: 18, color: 'text.secondary'},
          '&:hover': {bgcolor: 'action.selected'},
          '&.Mui-focusVisible': {outline: `2px solid ${theme.palette.primary.main}`, outlineOffset: 1},
        })}
        data-testid="breadcrumb-home"
      >
        <Home aria-hidden />
        {t('common:header.home', 'Home')}
      </ButtonBase>
      <Typography component="span" aria-hidden color="text.secondary" sx={{px: 0.5, userSelect: 'none'}}>
        /
      </Typography>
    </>
  );
}

function Trail({organization, project}: TrailProps): ReactNode {
  // The selection is kept in storage for the other consoles, and the last project reopens on the next visit.
  useBreadcrumbPersistence(organization, project);
  // The console works in the one organization its token names, so there is no organization to show or switch to.
  if (!project) {
    return null;
  }

  return (
    <Header.Switchers showDivider={false}>
      <Box sx={{display: 'flex', alignItems: 'center', minWidth: 0}}>
        {/* Only inside a project; outside one the trail is already at home. */}
        {project.level.selectedId && <HomeCrumb />}
        <HeaderBreadcrumbs
          levels={[project.level]}
          onSelect={(_levelId, item) => project.onSelect?.(item)}
          onNavigate={(_levelId, item) => project.onNavigate?.(item)}
          onCreate={() => project.onCreate?.()}
          onManage={() => project.onManage?.()}
        />
      </Box>
    </Header.Switchers>
  );
}

function TrailWithProject({organization}: Omit<TrailProps, 'project'>): ReactNode {
  const project = useProjectLevel();

  return <Trail organization={organization} project={project} />;
}

/**
 * Where the console is, as a breadcrumb in the header: Home, then the project. Home opens the organization's home;
 * the project's name opens the project's home and its caret switches to another project. The organization is called
 * Home rather than named, as the console only ever works in one.
 */
export default function ContextBreadcrumbs({showProject = true}: {showProject?: boolean}): ReactNode {
  const organization = useCurrentOrganization();

  // On a gateway's pages there is no project to show; the gateway is chosen in the sidebar.
  return showProject ? (
    <TrailWithProject organization={organization} />
  ) : (
    <Trail organization={organization} project={null} />
  );
}
