// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {ResourceAvatar} from '@thunderid/components';
import {Box, IconButton, Tooltip, useTheme} from '@wso2/oxygen-ui';
import {AppWindow, Bot, ChevronLeft, ChevronRight} from '@wso2/oxygen-ui-icons-react';
import {useCallback, useEffect, useRef, useState, type JSX} from 'react';
import {useTranslation} from 'react-i18next';
import type {SessionParticipant} from '../models/session';

export interface SessionParticipantsProps {
  participants: SessionParticipant[];
  /** Icon size in pixels. */
  size: number;
}

// How many icons one press of a scroll arrow moves the strip by.
const ICONS_PER_SCROLL = 3;

/**
 * The applications and agents that joined a session, as a strip of icons named by tooltips. When the
 * icons don't fit, the strip scrolls sideways, and each side that has more fades out and offers an arrow.
 */
export default function SessionParticipants({participants, size}: SessionParticipantsProps): JSX.Element | null {
  const {t} = useTranslation('sessions');
  const theme = useTheme();
  const stripRef = useRef<HTMLDivElement>(null);
  const [more, setMore] = useState({left: false, right: false});

  const updateMore = useCallback((): void => {
    const strip = stripRef.current;
    if (!strip) {
      return;
    }
    // A pixel of slack absorbs the rounding of fractional scroll positions.
    setMore({
      left: strip.scrollLeft > 1,
      right: strip.scrollLeft + strip.clientWidth < strip.scrollWidth - 1,
    });
  }, []);

  useEffect(() => {
    const strip = stripRef.current;
    if (!strip) {
      return undefined;
    }
    updateMore();
    const observer = new ResizeObserver(updateMore);
    observer.observe(strip);
    return (): void => observer.disconnect();
  }, [updateMore, participants.length]);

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

  const fade = theme.spacing(3);
  const arrow = (direction: 1 | -1): JSX.Element => {
    const label =
      direction < 0
        ? t('participants.scrollLeft', 'Scroll participants left')
        : t('participants.scrollRight', 'Scroll participants right');
    return (
      <Tooltip title={label}>
        <IconButton
          size="small"
          onClick={() => stripRef.current?.scrollBy({left: direction * size * ICONS_PER_SCROLL, behavior: 'smooth'})}
          aria-label={label}
          sx={{
            position: 'absolute',
            top: '50%',
            transform: 'translateY(-50%)',
            zIndex: 2,
            p: 0.25,
            border: 1,
            borderColor: 'divider',
            bgcolor: 'background.paper',
            ...(direction < 0 ? {left: 0} : {right: 0}),
          }}
        >
          {direction < 0 ? <ChevronLeft size={14} /> : <ChevronRight size={14} />}
        </IconButton>
      </Tooltip>
    );
  };

  return (
    <Box sx={{position: 'relative', display: 'flex', minWidth: 0}}>
      {more.left && arrow(-1)}
      <Box
        ref={stripRef}
        onScroll={updateMore}
        role="region"
        aria-label={t('details.participants', 'Participants')}
        tabIndex={more.left || more.right ? 0 : undefined}
        sx={{
          display: 'flex',
          alignItems: 'center',
          gap: 0.5,
          minWidth: 0,
          overflowX: 'auto',
          scrollbarWidth: 'none',
          '&::-webkit-scrollbar': {display: 'none'},
          // Padding keeps the icons' rings and focus outlines inside the scroll area, which would clip them.
          p: 0.5,
          // Fades each side that has more to scroll to. A mask, so it works on any background.
          maskImage: `linear-gradient(to right, ${more.left ? 'transparent' : 'black'}, black ${fade}, black calc(100% - ${fade}), ${more.right ? 'transparent' : 'black'})`,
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
      {more.right && arrow(1)}
    </Box>
  );
}
