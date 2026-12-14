// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {QueryErrorNotice, SettingsCard} from '@thunderid/components';
import {FlowType, useGetFlows} from '@thunderid/configure-flows';
import {useTranslation} from 'react-i18next';
import FlowPicker from './FlowPicker';
import type {Application} from '../../../models/application';
import {OAuth2GrantTypes} from '../../../models/oauth';

interface CibaFlowSectionProps {
  application: Application;
  editedApp: Partial<Application>;
  onFieldChange: (field: keyof Application, value: unknown) => void;
  entityLabel?: string;
  readOnly?: boolean;
}

export default function CibaFlowSection({
  application,
  editedApp,
  onFieldChange,
  entityLabel = 'application',
  readOnly = false,
}: CibaFlowSectionProps) {
  const {t} = useTranslation();
  const inboundAuthConfig = editedApp.inboundAuthConfig ?? application.inboundAuthConfig;
  const cibaEnabled = inboundAuthConfig?.some(
    ({type, config}) => type === 'oauth2' && config.grantTypes?.includes(OAuth2GrantTypes.CIBA),
  );
  const selectedFlowId = editedApp.cibaFlowId ?? application.cibaFlowId;
  const {data, isLoading, error, refetch} = useGetFlows({
    flowType: FlowType.CIBA,
    limit: 100,
    fetchAllPages: true,
  });
  const flows = data?.flows ?? [];
  const selectedFlow = flows.find((flow) => flow.id === selectedFlowId);

  if (!cibaEnabled) return null;

  return (
    <SettingsCard
      title={t('applications:edit.flows.labels.cibaFlow', 'CIBA flow')}
      description={t(
        'applications:edit.flows.labels.cibaFlow.description',
        'Choose the flow that notifies the user and asks for approval of a backchannel authentication request for this {{entity}}.',
        {entity: entityLabel},
      )}
    >
      {error ? (
        <QueryErrorNotice error={error} t={t} variant="inline" onRetry={() => void refetch()} />
      ) : (
        <FlowPicker
          flows={flows}
          selectedFlow={selectedFlow}
          onChange={(flowId) => onFieldChange('cibaFlowId', flowId)}
          label={t('applications:edit.flows.labels.cibaFlow', 'CIBA flow')}
          placeholder={t('applications:edit.flows.cibaFlow.placeholder', 'Select a CIBA flow')}
          helperText={t(
            'applications:edit.flows.cibaFlow.hint',
            'This flow calls this {{entity}}’s Authentication flow once the user approves. Backchannel authentication requests fail until one is selected.',
            {entity: entityLabel},
          )}
          isLoading={isLoading}
          disabled={readOnly}
        />
      )}
    </SettingsCard>
  );
}
