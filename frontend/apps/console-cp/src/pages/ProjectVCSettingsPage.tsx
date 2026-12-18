// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {DocumentTitle} from '@thunderid/components';
import {useProjectSelection} from '@thunderid/configure-projects';
import {OpenID4VCSection} from '@thunderid/configure-settings';
import {PageContent, PageTitle} from '@wso2/oxygen-ui';
import type {JSX} from 'react';
import {useTranslation} from 'react-i18next';

/**
 * A project's VC settings, under Verifiable credentials: the wallet providers, key attestation, PIN
 * and status check its credentials and presentations follow. A block the project does not set follows
 * the general settings under Configurations.
 */
export default function ProjectVCSettingsPage(): JSX.Element {
  const {t} = useTranslation();
  const {selectedProject: project} = useProjectSelection();
  const title = t('settings:openid4vc.project.title', 'Verifiable Credential Settings');
  return (
    <PageContent>
      <DocumentTitle title={title} />
      <PageTitle>
        <PageTitle.Header>{title}</PageTitle.Header>
        <PageTitle.SubHeader>
          {t(
            'settings:openid4vc.project.subtitle',
            "What this project's credentials and presentations follow. A block left unset follows the deployment's defaults; the status lists are the same for every project.",
          )}
        </PageTitle.SubHeader>
      </PageTitle>
      {project && <OpenID4VCSection key={project.id} projectId={project.id} />}
    </PageContent>
  );
}
