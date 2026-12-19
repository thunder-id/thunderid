// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useTemplateLiteralResolver} from '@thunderid/hooks';
import {Typography, Box, Tooltip} from '@wso2/oxygen-ui';
import {Clock} from '@wso2/oxygen-ui-icons-react';
import {Position} from '@xyflow/react';
import {type ReactElement} from 'react';
import {useTranslation} from 'react-i18next';
import NodeHandle from './NodeHandle';
import VisualFlowConstants from '../../../../constants/VisualFlowConstants';
import {ElementTypes, type Element as FlowElement} from '../../../../models/elements';
import type {Resource} from '../../../../models/resources';

/**
 * Props interface for TimerAdapter
 */
export interface TimerAdapterPropsInterface {
  resource?: Resource;
}

/**
 * A canvas placeholder for the Timer element. Features a simulated timer value
 * based on the configured text value replacing the `{time}` dynamic placeholder.
 * A timer can hold an action it sends by itself once it runs out, such as asking for a new QR code. The action
 * is not a button the user presses, so it is drawn as the timer's own exit, outlined like a step's outcomes and
 * with a handle to wire it.
 *
 * @param props - Custom props containing the resource.
 * @returns The TimerAdapter placeholder component.
 */
function TimerAdapter({resource = undefined}: TimerAdapterPropsInterface): ReactElement {
  const {t} = useTranslation();
  const {resolve} = useTemplateLiteralResolver();

  // Extract text from resource label, default to generic string if missing
  const label = (resource as {label?: string})?.label;
  const templateText = (label && (resolve(label, {t}) ?? label)) ?? 'Time remaining: {time}';

  // Replace backend dynamic variable format `{time}` with a fake canvas placeholder `05:00`
  const displayText = templateText.replace('{time}', '05:00');

  const expiredAction = ((resource as {components?: FlowElement[]})?.components ?? []).find(
    (child: FlowElement) => child.type === ElementTypes.Resend || child.type === ElementTypes.Action,
  );

  return (
    <Box sx={{width: '100%', py: 1}}>
      <Typography variant="body2" color="textSecondary" sx={{fontFamily: 'monospace'}}>
        {displayText}
      </Typography>
      {expiredAction && (
        <Tooltip
          describeChild
          placement="top"
          title={t(
            'flows:core.elements.timer.whenExpiredHint',
            "Taken automatically when the countdown ends. The user doesn't press anything.",
          )}
        >
          <Box
            data-testid="timer-expired-action"
            // Focusable, so keyboard users reach the tooltip that says the exit is taken without the user.
            tabIndex={0}
            sx={{
              alignItems: 'center',
              border: '1px solid',
              borderColor: 'divider',
              borderRadius: 1,
              display: 'flex',
              gap: 1,
              mt: 1,
              position: 'relative',
              px: 1.5,
              py: 0.75,
            }}
          >
            <Clock size={16} />
            <Typography variant="body2">
              {t('flows:core.elements.timer.whenExpired', 'When the timer runs out')}
            </Typography>
            <NodeHandle
              id={`${expiredAction.id}${VisualFlowConstants.FLOW_BUILDER_NEXT_HANDLE_SUFFIX}`}
              type="source"
              position={Position.Right}
            />
          </Box>
        </Tooltip>
      )}
    </Box>
  );
}

export default TimerAdapter;
