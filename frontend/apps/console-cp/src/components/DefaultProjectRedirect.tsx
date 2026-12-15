// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {CapabilitiesErrorNotice, PageLoadingAnimation, QueryErrorNotice} from '@thunderid/components';
import {DEFAULT_PROJECT_HANDLE, isDefaultProject, useProjectSelection} from '@thunderid/configure-projects';
import {useCapabilitiesContext} from '@thunderid/contexts';
import type {JSX} from 'react';
import {useTranslation} from 'react-i18next';
import {Navigate} from 'react-router';
import RouteConfig from '../configs/RouteConfig';

/**
 * Where opening the console leads: the organization's overview, or the default project's home when the
 * deployment requires projects and has one. Where the capabilities or the projects cannot be read, it says so,
 * so a deployment that requires projects does not land on the organization's overview instead.
 */
export default function DefaultProjectRedirect(): JSX.Element {
  const {t} = useTranslation();
  const {projectsRequired, isLoading: capabilitiesLoading, error: capabilitiesError} = useCapabilitiesContext();
  const {projects, isLoading: projectsLoading, error, refetch} = useProjectSelection();
  if (capabilitiesLoading || (projectsRequired && projectsLoading)) return <PageLoadingAnimation />;
  if (capabilitiesError) return <CapabilitiesErrorNotice />;
  if (projectsRequired && error) {
    return (
      <QueryErrorNotice
        variant="inline"
        error={error}
        t={t}
        fallbackKey="projects:switcher.loadError"
        fallbackDefaultValue="Could not load the projects."
        onRetry={refetch}
      />
    );
  }
  const toDefault = projectsRequired && projects.some(isDefaultProject);
  return (
    <Navigate to={toDefault ? RouteConfig.projects.home(DEFAULT_PROJECT_HANDLE) : RouteConfig.home.list()} replace />
  );
}
