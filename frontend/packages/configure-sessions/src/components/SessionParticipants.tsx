// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {ResourceAvatar, ScrollStrip} from '@thunderid/components';
import {Box, Tooltip} from '@wso2/oxygen-ui';
import {AppWindow, Bot} from '@wso2/oxygen-ui-icons-react';
import type {JSX} from 'react';
import {useTranslation} from 'react-i18next';
import type {SessionParticipant} from '../models/session';

export interface SessionParticipantsProps {
  participants: SessionParticipant[];
  /** Icon size in pixels. */
  size: number;
}

/**
 * The applications and agents that joined a session, as a strip of icons named by tooltips. When the
 * icons don't fit, the strip scrolls sideways, and each side that has more fades out and offers an arrow.
 */
export default function SessionParticipants({participants, size}: SessionParticipantsProps): JSX.Element | null {
  const {t} = useTranslation('sessions');

  if (participants.length === 0) {
    return null;
  }

  // Says whether the participant is an application or an agent, since a logo doesn't tell them apart.
  const participantLabel = (participant: SessionParticipant): string => {
    const name = participant.appName ?? participant.appId;
    if (participant.type === 'agent') {
      return t('participants.agent', '{{name}} (agent)', {name});
    }
    if (participant.type === 'app') {
      return t('participants.app', '{{name}} (application)', {name});
    }
    return name;
  };

  return (
    <ScrollStrip
      ariaLabel={t('details.participants', 'Participants')}
      scrollPreviousLabel={t('participants.scrollLeft', 'Scroll participants left')}
      scrollNextLabel={t('participants.scrollRight', 'Scroll participants right')}
    >
      <Box
        sx={{
          display: 'flex',
          alignItems: 'center',
          gap: 0.5,
          width: 'max-content',
          // Padding keeps the icons' rings and focus outlines inside the scroll area, which would clip them.
          p: 0.5,
        }}
      >
        {participants.map((participant) => (
          <Tooltip key={`${participant.appId}:${participant.ouId ?? ''}`} title={participantLabel(participant)}>
            <Box
              role="img"
              tabIndex={0}
              aria-label={participantLabel(participant)}
              sx={{
                display: 'flex',
                flexShrink: 0,
                borderRadius: 1,
              }}
            >
              <ResourceAvatar
                variant="rounded"
                value={participant.appLogoUrl}
                size={size}
                fallback={participant.type === 'agent' ? <Bot size={size * 0.6} /> : <AppWindow size={size * 0.6} />}
              />
            </Box>
          </Tooltip>
        ))}
      </Box>
    </ScrollStrip>
  );
}
