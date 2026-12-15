// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {ResourceAvatar} from '@thunderid/components';
import {Alert, Box, Chip, Stack, Tooltip, Typography, useTheme} from '@wso2/oxygen-ui';
import {AlertTriangle, AppWindow, Bot, Info, Send, ShieldCheck} from '@wso2/oxygen-ui-icons-react';
import type {JSX} from 'react';
import {useTranslation} from 'react-i18next';
import type {Session, SessionNotificationStatus, SessionParticipant} from '../models/session';

export interface RevocationResultProps {
  /** The sessions the revocation ended. */
  sessions: Session[];
  /** Whether each participant's row says how many of the sessions it was in, as after revoking several. */
  grouped: boolean;
  /** Whether these are an agent's sessions, so the hints say a participant may keep the agent signed in. */
  agentSessions?: boolean;
}

/** What revoking did for one participant, across the sessions it was in. */
interface ParticipantOutcome {
  appId: string;
  type?: SessionParticipant['type'];
  appName?: string;
  appLogoUrl?: string;
  /** How many of the revoked sessions the participant was in. */
  sessions: number;
  /** Whether the participant's access was revoked. */
  revoked: boolean;
  /** How many of those sessions asked it to sign out each way. */
  statuses: Partial<Record<SessionNotificationStatus, number>>;
}

const STATUS_ORDER: SessionNotificationStatus[] = ['requested', 'not_supported', 'failed'];

/**
 * Groups the participants of the revoked sessions by application or agent. One signed in under two
 * organization units is two participants of one session, and was asked to sign out once.
 */
function outcomesByParticipant(sessions: Session[]): ParticipantOutcome[] {
  const byApp = new Map<string, ParticipantOutcome>();
  sessions.forEach((session) => {
    const counted = new Set<string>();
    session.participants.forEach((participant) => {
      let outcome = byApp.get(participant.appId);
      if (!outcome) {
        outcome = {
          appId: participant.appId,
          type: participant.type,
          appName: participant.appName,
          appLogoUrl: participant.appLogoUrl,
          sessions: 0,
          revoked: false,
          statuses: {},
        };
        byApp.set(participant.appId, outcome);
      }
      if (participant.credentials === 'revoked') {
        outcome.revoked = true;
      }
      if (counted.has(participant.appId)) {
        return;
      }
      counted.add(participant.appId);
      outcome.sessions += 1;
      const status = participant.notification ?? 'not_supported';
      outcome.statuses[status] = (outcome.statuses[status] ?? 0) + 1;
    });
  });
  return [...byApp.values()];
}

/**
 * One way a participant was asked to sign out, with the number of sessions when its row shows more than one
 * way. A status that needs attention carries a hint, shown on hover or focus.
 */
function StatusChip({
  status,
  count = undefined,
  agentSessions = false,
}: {
  status: SessionNotificationStatus;
  count?: number;
  agentSessions?: boolean;
}): JSX.Element {
  const {t} = useTranslation('sessions');
  const theme = useTheme();
  const labels: Record<SessionNotificationStatus, string> = {
    requested: t('revoke.result.requested', 'Sign-out request sent'),
    not_supported: t('revoke.result.notSupported', 'Not supported'),
    failed: t('revoke.result.failed', 'Sign-out request failed'),
  };
  const hints: Partial<Record<SessionNotificationStatus, string>> = agentSessions
    ? {
        not_supported: t(
          'revoke.result.agentNotSupportedHint',
          "Doesn't accept sign-out requests. It may keep the agent signed in until its own session ends.",
        ),
        failed: t(
          'revoke.result.agentFailedHint',
          "The sign-out request couldn't be sent. It may keep the agent signed in until its own session ends.",
        ),
      }
    : {
        not_supported: t(
          'revoke.result.notSupportedHint',
          "Doesn't accept sign-out requests. It may keep the user signed in until its own session ends.",
        ),
        failed: t(
          'revoke.result.failedHint',
          "The sign-out request couldn't be sent. It may keep the user signed in until its own session ends.",
        ),
      };
  const label =
    count === undefined
      ? labels[status]
      : t('revoke.result.withCount', '{{status}} ({{count}})', {status: labels[status], count});
  const hint = hints[status];
  let icon: JSX.Element | undefined;
  if (status === 'requested') {
    icon = <Send size={14} color={theme.vars?.palette.primary.main} aria-hidden />;
  } else if (status === 'failed') {
    icon = <AlertTriangle size={14} color={theme.vars?.palette.warning.main} aria-hidden />;
  }

  const chip = (
    <Chip
      size="small"
      variant="outlined"
      icon={icon}
      label={
        hint ? (
          <Stack component="span" direction="row" spacing={0.5} sx={{alignItems: 'center'}}>
            <span>{label}</span>
            <Info size={14} aria-hidden />
          </Stack>
        ) : (
          label
        )
      }
      // Takes focus when it has a hint, so a keyboard user can open the hint too.
      tabIndex={hint ? 0 : undefined}
    />
  );
  // Describes the chip rather than naming it, so a screen reader reads the status and then the hint.
  return hint ? (
    <Tooltip title={hint} describeChild>
      {chip}
    </Tooltip>
  ) : (
    chip
  );
}

/**
 * What revoking did for each participant of the revoked sessions: its access, once for all of them, and per
 * participant how it was asked to sign the user or agent out. It never says "signed out", since each participant
 * decides how to act on a sign-out request.
 */
export default function RevocationResult({
  sessions,
  grouped,
  agentSessions = false,
}: RevocationResultProps): JSX.Element | null {
  const {t} = useTranslation('sessions');
  const outcomes = outcomesByParticipant(sessions);
  if (outcomes.length === 0) {
    return null;
  }
  const revoked = outcomes.filter((outcome) => outcome.revoked).length;
  const asked = outcomes.some((outcome) => outcome.statuses.requested);

  return (
    <Stack spacing={2}>
      {revoked === 0 ? (
        <Alert severity="info">{t('revoke.result.accessRevokedNone', "No participant's access was revoked")}</Alert>
      ) : (
        <Alert severity="success" icon={<ShieldCheck size={20} />}>
          {revoked === outcomes.length
            ? t('revoke.result.accessRevokedAll', {
                count: outcomes.length,
                defaultValue_one: 'Access revoked for the participant',
                defaultValue_other: 'Access revoked for all {{count}} participants',
              })
            : t('revoke.result.accessRevokedSome', 'Access revoked for {{revoked}} of {{count}} participants', {
                revoked,
                count: outcomes.length,
              })}
        </Alert>
      )}
      <Box
        component="ul"
        aria-label={t('revoke.result.participants', 'Participants')}
        sx={{listStyle: 'none', m: 0, p: 0}}
      >
        {outcomes.map((outcome) => {
          const shown = STATUS_ORDER.filter((status) => outcome.statuses[status]);
          const name = outcome.appName ?? outcome.appId;
          return (
            <Box
              component="li"
              key={outcome.appId}
              sx={{display: 'flex', alignItems: 'center', gap: 2, py: 1.5, borderTop: 1, borderColor: 'divider'}}
            >
              <ResourceAvatar
                variant="rounded"
                value={outcome.appLogoUrl}
                size={28}
                fallback={outcome.type === 'agent' ? <Bot size={16} /> : <AppWindow size={16} />}
              />
              <Box sx={{flex: 1, minWidth: 0}}>
                <Typography variant="body2" noWrap>
                  {outcome.type === 'agent' ? t('participants.agent', '{{name}} (agent)', {name}) : name}
                </Typography>
                {grouped && (
                  <Typography variant="caption" component="div" sx={{color: 'text.secondary'}}>
                    {t('revoke.result.inSessions', {
                      count: outcome.sessions,
                      defaultValue_one: 'In {{count}} session',
                      defaultValue_other: 'In {{count}} sessions',
                    })}
                  </Typography>
                )}
                {!outcome.revoked && (
                  <Typography variant="caption" component="div" sx={{color: 'text.secondary'}}>
                    {t('revoke.result.accessNotRevoked', 'Access not revoked')}
                  </Typography>
                )}
              </Box>
              <Stack spacing={0.5} sx={{alignItems: 'flex-end'}}>
                {shown.map((status) => (
                  <StatusChip
                    key={status}
                    status={status}
                    count={shown.length > 1 ? outcome.statuses[status] : undefined}
                    agentSessions={agentSessions}
                  />
                ))}
              </Stack>
            </Box>
          );
        })}
      </Box>
      {asked && (
        <Typography variant="caption" sx={{color: 'text.secondary'}}>
          {t('revoke.result.footnote', 'Each participant decides how to act on a sign-out request.')}
        </Typography>
      )}
    </Stack>
  );
}
