// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {DocumentTitle} from '@thunderid/components';
import {GatewaysOverview} from '@thunderid/configure-gateways';
import {useProjectSelection} from '@thunderid/configure-projects';
import {PageContent, PageTitle, Stack} from '@wso2/oxygen-ui';
import type {JSX} from 'react';
import {useTranslation} from 'react-i18next';
import AutoDeploySwitch from '../components/AutoDeploySwitch';
import HowItWorks from '../components/HowItWorks';

/**
 * A project's gateway deployments: its versions, and the gateways they are deployed to and promoted
 * through, with every deploy and promotion scoped to the project, and how configuration moves through the gateways.
 */
export default function ProjectPipelinePage(): JSX.Element {
  const {t} = useTranslation();
  const {selectedProject: project} = useProjectSelection();
  // Where this project's pipeline is edited outside the console: its address names the project by its handle.
  const editPipelineUrl = project
    ? window.__THUNDERID_RUNTIME_CONFIG__?.deploy?.edit_pipeline_url?.replace(
        '{project}',
        encodeURIComponent(project.handle),
      )
    : undefined;
  const title = t('home:project.pipelineTitle', 'Runtime Deployments');
  return (
    <PageContent>
      <DocumentTitle title={title} />
      <PageTitle>
        <PageTitle.Header>{title}</PageTitle.Header>
        <PageTitle.SubHeader>
          {t(
            'home:project.pipelineSubtitle',
            "Deploy this project's versions to its first runtime and promote them through the rest. Changes go live in a runtime once they are deployed there. With auto deploy on, saved changes deploy to the first runtime on their own.",
          )}
        </PageTitle.SubHeader>
      </PageTitle>
      <Stack spacing={5}>
        <GatewaysOverview editPipelineUrl={editPipelineUrl} showIntro={false} pipelineActions={<AutoDeploySwitch />} />
        <HowItWorks />
      </Stack>
    </PageContent>
  );
}
