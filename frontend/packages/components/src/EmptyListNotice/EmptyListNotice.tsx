// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {Card} from '@wso2/oxygen-ui';
import type {JSX, ReactNode} from 'react';
import StatusNotice from '../StatusNotice/StatusNotice';

/**
 * Props for {@link EmptyListNotice}.
 *
 * @public
 */
export interface EmptyListNoticeProps {
  /** What is missing, e.g. "No groups yet". Rendered as the section heading. */
  title: string;

  /** Why the resource is useful, or what to do to create the first one. */
  description?: string;

  /** The one action that fills the list, e.g. an "Add group" button. */
  action?: ReactNode;

  /**
   * A decorative illustration in place of the default `no-records` status illustration, for a list with its own
   * drawing. The heading says what is empty, so hide it from assistive technology.
   */
  illustration?: ReactNode;
}

/**
 * Props a resource list takes so its page can move the page's create action into the
 * {@link EmptyListNotice} while the list is empty, leaving one way to start.
 *
 * @public
 */
export interface EmptyListActionProps {
  /** The page's create action, rendered in the empty notice. */
  emptyAction?: ReactNode;

  /** Called with whether the list is empty, so the page can hide its own create action. */
  onEmptyChange?: (isEmpty: boolean) => void;
}

/**
 * Renders a resource list that has nothing in it yet, in place of an empty grid. Follows Oxygen's
 * Empty State template: an outlined card with the `no-records` illustration, what is missing and
 * why it is useful, and an optional action. See `frontend/AGENTS.md`'s Error Display section for
 * its sibling, {@link QueryErrorNotice}, which a failed read renders instead.
 *
 * @public
 */
export default function EmptyListNotice({
  title,
  description = undefined,
  action = undefined,
  illustration = undefined,
}: EmptyListNoticeProps): JSX.Element {
  return (
    <Card variant="outlined">
      <StatusNotice
        status="no-records"
        illustration={illustration}
        title={title}
        description={description}
        action={action}
      />
    </Card>
  );
}
