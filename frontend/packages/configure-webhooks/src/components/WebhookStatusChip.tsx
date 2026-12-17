// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {Chip, Tooltip} from '@wso2/oxygen-ui';
import type {ReactNode} from 'react';
import {useTranslation} from 'react-i18next';
import type {Webhook} from '../models/webhook';

export interface WebhookStatusChipProps {
  webhook: Pick<Webhook, 'status' | 'disabledReason'>;
}

/** Whether a webhook receives events, and why the server stopped it when it did. */
export default function WebhookStatusChip({webhook}: WebhookStatusChipProps): ReactNode {
  const {t} = useTranslation();

  if (webhook.status === 'enabled') {
    return <Chip size="small" color="success" label={t('webhooks:status.enabled', 'Enabled')} />;
  }

  const chip = <Chip size="small" label={t('webhooks:status.disabled', 'Disabled')} />;
  if (webhook.disabledReason === 'gone') {
    return (
      <Tooltip
        title={t(
          'webhooks:status.gone',
          'The endpoint answered 410 Gone, so the webhook was disabled. Enable it again once the endpoint is back.',
        )}
      >
        {chip}
      </Tooltip>
    );
  }
  return chip;
}
