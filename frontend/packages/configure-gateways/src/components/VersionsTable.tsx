// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useCapabilitiesContext} from '@thunderid/contexts';
import {
  Box,
  Button,
  Chip,
  CircularProgress,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableRow,
  Tooltip,
  Typography,
} from '@wso2/oxygen-ui';
import {Rocket} from '@wso2/oxygen-ui-icons-react';
import {useState, type JSX} from 'react';
import {useTranslation} from 'react-i18next';
import ActorName from './ActorName';
import Timestamp from './Timestamp';
import VersionName from './VersionName';
import type {Version} from '../models/deploy';

export interface VersionsTableProps {
  versions: Version[];
  isLoading?: boolean;
  /** Opens the deploy of a version; absent, the rows offer none. */
  onDeploy?: (version: Version) => void;
  /** The version whose deploy is open, drawn as pressed. */
  deploying?: string;
  /** The names of the runtimes each version runs on, by the version's key. */
  runners?: Record<string, string[]>;
  /** The names of the runtimes that hold each version only in part, by the version's key. */
  partlyRunners?: Record<string, string[]>;
  /** Every runtime a version can be deployed to, by name. */
  targets?: string[];
  /** The names of the runtimes holding a value set since the version they run was deployed. */
  targetsWithChangedValues?: string[];
}

/** How many of the newest versions are listed before the rest are folded away. */
const SHOWN = 5;

/**
 * The versions captured from the default runtime, newest first, shown in the default runtime's card, each with when
 * and for whom it was captured, its name and note, the runtimes it runs on, and a deploy to any runtime. A version every runtime already runs whole,
 * with no value set since, has nowhere to go, so its deploy is disabled.
 */
export default function VersionsTable({
  versions,
  isLoading = false,
  onDeploy = undefined,
  deploying = undefined,
  runners = {},
  partlyRunners = {},
  targets = [],
  targetsWithChangedValues = [],
}: VersionsTableProps): JSX.Element {
  const {t} = useTranslation('deploy');
  const canDeploy = useCapabilitiesContext().can('gateway', 'update');
  const [showAll, setShowAll] = useState(false);
  const listed = versions.filter(
    (version: Version, index: number) => showAll || index < SHOWN || (runners[version.version]?.length ?? 0) > 0,
  );
  const folded = versions.length - listed.length;

  const deployButton = (version: Version): JSX.Element | null => {
    if (!onDeploy || !canDeploy) return null;
    const runs = runners[version.version] ?? [];
    const partly = partlyRunners[version.version] ?? [];
    const everywhere =
      targets.length > 0 &&
      targets.every(
        (name: string) => runs.includes(name) && !partly.includes(name) && !targetsWithChangedValues.includes(name),
      );
    const button = (
      <Button
        variant="outlined"
        size="small"
        startIcon={<Rocket size={14} />}
        onClick={() => onDeploy(version)}
        disabled={everywhere || targets.length === 0}
        aria-pressed={deploying === version.version}
        data-testid={`deploy-version-deploy-${version.version}`}
      >
        {t('versions.deployTo', 'Deploy to…')}
      </Button>
    );
    if (!everywhere) return button;
    return (
      <Tooltip title={t('versions.alreadyDeployed', 'Already deployed to {{targets}}', {targets: targets.join(', ')})}>
        {/* A disabled button takes no hover, so the hint is held by what wraps it. */}
        <Box component="span">{button}</Box>
      </Tooltip>
    );
  };

  return (
    <Box component="section" aria-labelledby="deploy-versions-title" data-testid="deploy-versions">
      <Stack
        direction="row"
        spacing={2}
        sx={{alignItems: 'baseline', justifyContent: 'space-between', px: 2.5, pt: 2, pb: 1, flexWrap: 'wrap'}}
      >
        <Typography id="deploy-versions-title" variant="subtitle1" component="h2" sx={{fontWeight: 600}}>
          {t('versions.title', 'Versions')}
        </Typography>
        <Typography variant="body2" sx={{color: 'text.secondary'}}>
          {t('versions.description', 'Captured from the default runtime, newest first')}
        </Typography>
      </Stack>
      <Box sx={{overflowX: 'auto'}}>
        {isLoading && (
          <Box sx={{display: 'flex', justifyContent: 'center', py: 4}}>
            <CircularProgress size={22} />
          </Box>
        )}
        {!isLoading && versions.length === 0 && (
          <Typography variant="body2" sx={{color: 'text.secondary', px: 3, py: 3}}>
            {t('versions.empty', 'No version has been captured yet.')}
          </Typography>
        )}
        {!isLoading && versions.length > 0 && (
          <Table size="small" sx={{minWidth: 720}}>
            <TableHead>
              <TableRow>
                <TableCell>{t('versions.column.version', 'Version')}</TableCell>
                <TableCell>{t('versions.column.captured', 'Captured')}</TableCell>
                <TableCell>{t('versions.column.name', 'Name')}</TableCell>
                <TableCell>{t('versions.column.runsOn', 'Runs on')}</TableCell>
                <TableCell align="right">{t('versions.column.actions', 'Actions')}</TableCell>
              </TableRow>
            </TableHead>
            <TableBody>
              {listed.map((version: Version) => {
                const index = versions.indexOf(version);
                const number = version.number ?? versions.length - index;
                const runs = runners[version.version] ?? [];
                const partly = partlyRunners[version.version] ?? [];
                return (
                  <TableRow
                    key={`${version.version}-${String(version.number)}`}
                    data-testid={`deploy-version-${version.version}`}
                    data-latest={index === 0 ? 'true' : undefined}
                  >
                    <TableCell>
                      <Stack direction="row" spacing={1} sx={{alignItems: 'center'}}>
                        <VersionName number={number} hash={version.hash ?? version.version} />
                        {index === 0 && (
                          <Chip
                            size="small"
                            variant="outlined"
                            color="success"
                            label={t('versions.latest', 'Latest')}
                          />
                        )}
                      </Stack>
                    </TableCell>
                    <TableCell>
                      <Stack direction="row" spacing={1} sx={{alignItems: 'center'}}>
                        <Timestamp value={version.createdAt} />
                        {version.createdBy && <ActorName actor={version.createdBy} avatarOnly />}
                      </Stack>
                    </TableCell>
                    <TableCell>
                      <Typography variant="body2" color={version.name ? 'text.primary' : 'text.secondary'}>
                        {version.name ?? t('versions.noName', 'Unnamed')}
                      </Typography>
                      {version.note && (
                        <Typography variant="caption" data-testid="version-note" sx={{color: 'text.secondary'}}>
                          {version.note}
                        </Typography>
                      )}
                    </TableCell>
                    <TableCell>
                      {runs.length === 0 ? (
                        <Typography variant="body2" sx={{color: 'text.secondary'}}>
                          {t('versions.notDeployed', 'Not deployed')}
                        </Typography>
                      ) : (
                        <Stack direction="row" spacing={0.5} sx={{flexWrap: 'wrap', rowGap: 0.5}}>
                          {runs.map((name: string) => (
                            <Chip
                              key={name}
                              size="small"
                              color="primary"
                              variant={partly.includes(name) ? 'outlined' : 'filled'}
                              label={
                                partly.includes(name) ? t('versions.runsOnPartly', '{{name}} (in part)', {name}) : name
                              }
                              data-testid="version-deployed-to"
                            />
                          ))}
                        </Stack>
                      )}
                    </TableCell>
                    <TableCell align="right">{deployButton(version)}</TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        )}
        {(folded > 0 || showAll) && versions.length > SHOWN && (
          <Box sx={{borderTop: 1, borderColor: 'divider', px: 2, py: 0.75}}>
            <Button
              variant="text"
              size="small"
              color="inherit"
              onClick={() => setShowAll(!showAll)}
              data-testid="versions-show-all"
            >
              {showAll
                ? t('versions.showFewer', 'Show fewer')
                : t('versions.showOlder', 'Show {{count}} older', {count: folded})}
            </Button>
          </Box>
        )}
      </Box>
    </Box>
  );
}
