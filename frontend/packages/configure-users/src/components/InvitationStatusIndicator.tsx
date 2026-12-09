// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {Box, Stack, Tooltip, Typography} from '@wso2/oxygen-ui';
import type {JSX} from 'react';
import {useTranslation} from 'react-i18next';
import type {InvitationStatus} from '../models/invitations';

const DOT_COLOR: Record<InvitationStatus, string> = {
  PENDING: 'info.main',
  EXPIRED: 'warning.main',
  ACCEPTED: 'success.main',
  DECLINED: 'text.disabled',
  REVOKED: 'text.disabled',
};

const HINT: Record<InvitationStatus, string> = {
  PENDING: 'Waiting for the invitee to accept.',
  EXPIRED: 'Its validity passed before the invitee accepted.',
  ACCEPTED: 'The invitee accepted the invitation.',
  DECLINED: 'The invitee declined the invitation.',
  REVOKED: 'An administrator revoked it, so its link no longer works.',
};

export interface InvitationStatusIndicatorProps {
  status: InvitationStatus;
  /** A newer invitation to the same contact closed this one. */
  replaced?: boolean;
  /** Tab order; a DataGrid cell passes its own. Defaults to `0`. */
  tabIndex?: number;
}

/**
 * An invitation's status as a coloured dot and a word, like the user list's access status.
 */
export default function InvitationStatusIndicator({
  status,
  replaced = false,
  tabIndex = 0,
}: InvitationStatusIndicatorProps): JSX.Element {
  const {t} = useTranslation();
  const label = t(`users:invitations.status.${status}`, status.charAt(0) + status.slice(1).toLowerCase());
  const hint = replaced
    ? t('users:invitations.statusHint.replaced', 'A newer invitation to the same contact replaced it.')
    : t(`users:invitations.statusHint.${status}`, HINT[status]);

  return (
    <Tooltip title={hint} describeChild>
      <Stack
        role="img"
        tabIndex={tabIndex}
        aria-label={label}
        direction="row"
        alignItems="center"
        spacing={1}
        sx={{display: 'inline-flex'}}
      >
        <Box aria-hidden sx={{width: 8, height: 8, borderRadius: '50%', flex: 'none', bgcolor: DOT_COLOR[status]}} />
        <Typography variant="body2">{label}</Typography>
      </Stack>
    </Tooltip>
  );
}
