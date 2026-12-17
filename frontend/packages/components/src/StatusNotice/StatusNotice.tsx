// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {Stack, StatusIllustration, type StatusIllustrationStatus, Typography} from '@wso2/oxygen-ui';
import type {JSX, ReactNode} from 'react';

/**
 * Props for {@link StatusNotice}.
 *
 * @public
 */
export interface StatusNoticeProps {
  /** Oxygen status illustration to draw, such as `'no-records'`, `'failed'` or `404`. */
  status: StatusIllustrationStatus;

  /** What happened, e.g. "Failed to load agents". Rendered as the section heading. */
  title?: string;

  /** More detail, or what to do next. */
  description?: string;

  /** The action to take next, e.g. a "Refresh" button. */
  action?: ReactNode;

  /**
   * A decorative illustration in place of the `status` one. The heading says what happened, so hide it from
   * assistive technology.
   */
  illustration?: ReactNode;
}

/**
 * Renders a page or list state that has no content to show (an empty list, a failed read, a missing
 * resource) as a centered illustration, heading, description and action. Oxygen's
 * `ListingTable.EmptyState` sizes its illustration as an icon, so a full status illustration is drawn here.
 *
 * {@link EmptyListNotice} wraps it in a card for an empty list, and {@link QueryErrorNotice} renders it for a
 * failed read.
 *
 * @public
 */
export default function StatusNotice({
  status,
  title = undefined,
  description = undefined,
  action = undefined,
  illustration = undefined,
}: StatusNoticeProps): JSX.Element {
  return (
    <Stack spacing={2} sx={{alignItems: 'center', textAlign: 'center', py: 8, px: 3}}>
      {/* The heading below says what happened, so the illustration is decorative. */}
      {illustration ?? (
        <StatusIllustration status={status} width={360} decorative sx={{maxWidth: '100%', height: 'auto'}} />
      )}
      {title && (
        <Typography variant="h5" component="h2">
          {title}
        </Typography>
      )}
      {description && (
        <Typography variant="body2" color="text.secondary" sx={{maxWidth: 420}}>
          {description}
        </Typography>
      )}
      {action}
    </Stack>
  );
}
