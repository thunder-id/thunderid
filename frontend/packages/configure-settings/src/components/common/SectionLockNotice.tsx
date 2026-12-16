// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {Alert, Box} from '@wso2/oxygen-ui';
import {Lock} from '@wso2/oxygen-ui-icons-react';
import type {JSX} from 'react';
import {Trans} from 'react-i18next';

/**
 * Props for {@link SectionLockNotice}.
 *
 * @public
 */
export interface SectionLockNoticeProps {
  /** The section's name, which also names the declarative resource file that sets it. */
  section: string;
  /**
   * Why the section is locked: a declarative resource sets it (the default), or this server doesn't accept
   * server-config changes, which then come from the control plane.
   */
  reason?: 'declarative' | 'controlPlane';
}

/**
 * Says that a server-config section can't be changed here. When a declarative resource sets it, names the
 * file where it is changed instead. When the server takes no server-config changes at all (a data plane),
 * says they are made on the control plane.
 *
 * @param props - The section, and why it is locked
 * @returns The rendered notice
 *
 * @public
 */
export default function SectionLockNotice({section, reason = 'declarative'}: SectionLockNoticeProps): JSX.Element {
  if (reason === 'controlPlane') {
    return (
      <Alert severity="info" icon={<Lock size={20} />}>
        <Trans
          i18nKey="settings:lock.controlPlane"
          defaults="This server doesn't accept changes to these settings, so they are read-only here. Change them on the control plane, or in the startup configuration."
        />
      </Alert>
    );
  }

  return (
    <Alert severity="info" icon={<Lock size={20} />}>
      <Trans
        i18nKey="settings:lock.declarative"
        defaults="These values come from a declarative resource, so they can't be changed here. To change them, edit <code>{{file}}</code> and redeploy."
        values={{file: `server_configs/${section}.yaml`}}
        components={{
          code: (
            <Box
              component="code"
              sx={{fontFamily: 'monospace', bgcolor: 'action.selected', borderRadius: 0.5, px: 0.5}}
            />
          ),
        }}
      />
    </Alert>
  );
}
