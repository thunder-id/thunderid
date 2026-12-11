// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {Box, Card, Chip, Divider, Stack, Typography} from '@wso2/oxygen-ui';
import {Server} from '@wso2/oxygen-ui-icons-react';
import type {JSX, ReactNode} from 'react';
import {useTranslation} from 'react-i18next';
import Timestamp from './Timestamp';
import VersionName from './VersionName';
import type {Version} from '../models/deploy';
import type {Gateway} from '../models/gateway';

export interface DeploySourceProps {
  /** The default runtime, where versions are captured from; absent while unknown or when there is none. */
  source?: Gateway;
  /** The newest version, absent until one is captured. */
  latest?: Version;
  /** How many versions there are, to number the newest when it carries no number. */
  count: number;
  /** The source's own action, at the end of its header, such as creating a version from it. */
  action?: ReactNode;
  /** Shown in the card under the source, such as the versions captured from it. */
  children?: ReactNode;
}

/** Where a host is reached, for a person to tell runtimes apart. */
const hostOf = (url: string): string => {
  try {
    return new URL(url).host;
  } catch {
    return url;
  }
};

/**
 * Where versions come from: the default runtime, where configuration is authored and versions are captured,
 * which is never deployed to, with the newest version captured from it and, below, what is given, such as every
 * version. It is a card like each runtime's.
 */
export default function DeploySource({
  source = undefined,
  latest = undefined,
  count,
  action = undefined,
  children = undefined,
}: DeploySourceProps): JSX.Element {
  const {t} = useTranslation('deploy');
  return (
    <Card variant="outlined" component="section" aria-label={t('source.label', 'Source')} data-testid="deploy-source">
      <Box
        sx={{
          display: 'flex',
          flexWrap: 'wrap',
          alignItems: 'center',
          gap: 2,
          px: 2.5,
          py: 2,
        }}
      >
        <Box
          aria-hidden
          sx={{
            width: 40,
            height: 40,
            borderRadius: 1,
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'center',
            color: 'primary.main',
            bgcolor: 'rgba(var(--oxygen-palette-primary-mainChannel) / 0.1)',
          }}
        >
          <Server size={20} />
        </Box>
        <Stack spacing={0.25} sx={{flex: '1 1 280px', minWidth: 0}}>
          <Stack direction="row" alignItems="center" spacing={1} sx={{flexWrap: 'wrap', rowGap: 0.5}}>
            <Typography
              variant="caption"
              color="text.secondary"
              sx={{textTransform: 'uppercase', letterSpacing: '0.05em'}}
            >
              {t('source.label', 'Source')}
            </Typography>
            <Typography variant="body1" fontWeight={600}>
              {source?.name ?? t('source.none', 'No default runtime')}
            </Typography>
            {source && (
              <Chip size="small" variant="outlined" color="primary" label={t('source.default', 'Default runtime')} />
            )}
            {source && (
              <Typography variant="body2" color="text.secondary" sx={{fontFamily: 'monospace'}}>
                {hostOf(source.baseUrl)}
              </Typography>
            )}
          </Stack>
          <Typography variant="body2" color="text.secondary">
            {t(
              'source.description',
              'Configuration is authored here and versions are captured from here. It is never a deploy target.',
            )}
          </Typography>
        </Stack>
        <Stack spacing={0.25} alignItems="flex-end" data-testid="deploy-source-latest">
          <Typography variant="caption" color="text.secondary">
            {t('source.latest', 'Latest version')}
          </Typography>
          {latest ? (
            <Stack direction="row" alignItems="center" spacing={1}>
              <VersionName number={latest.number ?? count} hash={latest.hash ?? latest.version} />
              <Timestamp value={latest.createdAt} />
            </Stack>
          ) : (
            <Typography variant="body2" color="text.secondary">
              {t('source.noVersion', 'None captured yet')}
            </Typography>
          )}
        </Stack>
        {action}
      </Box>
      {children && (
        <>
          <Divider />
          {children}
        </>
      )}
    </Card>
  );
}
