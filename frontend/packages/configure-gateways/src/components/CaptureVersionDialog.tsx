// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {QueryErrorNotice} from '@thunderid/components';
import {useLogger} from '@thunderid/logger/react';
import {getErrorMessage} from '@thunderid/utils';
import {
  Alert,
  Box,
  Button,
  ButtonBase,
  Checkbox,
  CircularProgress,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControlLabel,
  IconButton,
  MenuItem,
  Radio,
  RadioGroup,
  Stack,
  TextField,
  Typography,
} from '@wso2/oxygen-ui';
import {ChevronDown, ChevronRight, Lock, X} from '@wso2/oxygen-ui-icons-react';
import {Fragment, useEffect, useMemo, useState, type JSX} from 'react';
import {useTranslation} from 'react-i18next';
import useGateways from '../api/useGateways';
import {useProjects} from '../api/usePipeline';
import {useCapturePreview, useCaptureVersion, useVersion} from '../api/useVersions';
import useGatewayErrorTranslator from '../hooks/useGatewayErrorTranslator';
import type {Version} from '../models/deploy';
import type {Gateway} from '../models/gateway';
import type {Project} from '../models/project';
import {neededBeyond, parseCatalog, selectionOf, type CaptureType, type CatalogResource} from '../utils/captureCatalog';

export interface CaptureVersionDialogProps {
  open: boolean;
  onClose: () => void;
  /** Called with the version the capture answered with. */
  onCaptured?: (version: Version) => void;
}

/** The resource types a version can hold, in the order they are listed, with what each is called. */
const TYPE_LABELS: [CaptureType, string][] = [
  ['applications', 'Applications'],
  ['agents', 'Agents'],
  ['agentTypes', 'Agent types'],
  ['users', 'Users'],
  ['userTypes', 'User types'],
  ['groups', 'Groups'],
  ['roles', 'Roles'],
  ['organizationUnits', 'Organization units'],
  ['resourceServers', 'Resource servers'],
  ['authorizationDetailTypes', 'Authorization detail types'],
  ['connections', 'Connections'],
  ['flows', 'Flows'],
  ['notificationTemplates', 'Notification templates'],
  ['themes', 'Themes'],
  ['layouts', 'Layouts'],
  ['translations', 'Translations'],
  ['serverConfigs', 'Server configuration'],
  ['credentialConfigurations', 'Credential configurations'],
  ['presentationDefinitions', 'Presentation definitions'],
];

/** How long the choice has to stay put before what comes with it is read again. */
const PREVIEW_DELAY_MS = 400;

/** A project filter that keeps every resource. */
const ALL_PROJECTS = '';

/** What a version takes: everything the default runtime holds, or the resources chosen one by one. */
type Scope = 'all' | 'choose';

/**
 * Creates a version from the default runtime: everything it holds, or the resources chosen one by one in a list
 * grouped by type, with what they need, which comes with them and is shown in its own group. What the choice pulls
 * in is read from the server as the choice changes.
 */
export default function CaptureVersionDialog({
  open,
  onClose,
  onCaptured = undefined,
}: CaptureVersionDialogProps): JSX.Element {
  const {t} = useTranslation('deploy');
  const tForErrors = useGatewayErrorTranslator();
  const logger = useLogger('CaptureVersionDialog');
  const capture = useCaptureVersion();
  const current = useVersion('current', open);
  const projects = useProjects();
  const gateways = useGateways();
  const sourceName = gateways.data?.find((gateway: Gateway) => gateway.isDefault)?.name;
  const catalog = useMemo(() => parseCatalog(current.data?.resources), [current.data?.resources]);

  const [name, setName] = useState('');
  const [note, setNote] = useState('');
  const [scope, setScope] = useState<Scope>('all');
  const [chosen, setChosen] = useState<Set<string> | null>(null);
  const [expanded, setExpanded] = useState<Set<CaptureType>>(new Set());
  const [project, setProject] = useState(ALL_PROJECTS);
  const [search, setSearch] = useState('');

  const choosing = scope === 'choose';
  // Until a resource is unchosen, everything the default runtime holds is chosen.
  const picked = useMemo(() => chosen ?? new Set(catalog.map((resource) => resource.key)), [chosen, catalog]);
  const typesHeld = useMemo(
    () => TYPE_LABELS.filter(([type]) => catalog.some((resource) => resource.type === type)),
    [catalog],
  );
  const usersHeld = catalog.some((resource) => resource.type === 'users');
  const needle = search.trim().toLowerCase();
  const matches = (resource: CatalogResource): boolean =>
    (project === ALL_PROJECTS || resource.projectId === project) &&
    (!needle || resource.label.toLowerCase().includes(needle) || resource.id.toLowerCase().includes(needle));
  const ofType = (type: CaptureType): CatalogResource[] =>
    catalog.filter((resource) => resource.type === type && matches(resource));

  const selection = useMemo(() => (choosing ? selectionOf(catalog, picked) : undefined), [choosing, catalog, picked]);
  const [previewed, setPreviewed] = useState(selection);
  useEffect(() => {
    const timer = setTimeout(() => setPreviewed(selection), PREVIEW_DELAY_MS);
    return () => clearTimeout(timer);
  }, [selection]);
  // Read once the choice has stayed put. A capture of everything holds nothing beyond what is chosen, so it needs
  // no preview.
  const preview = useCapturePreview(
    previewed,
    open && choosing && current.isSuccess && picked.size > 0 && previewed !== undefined && previewed === selection,
  );
  const needed = useMemo(
    () => (!choosing || previewed === undefined ? [] : neededBeyond(parseCatalog(preview.data?.resources), picked)),
    [choosing, previewed, preview.data?.resources, picked],
  );
  const settled = !choosing || (previewed === selection && !preview.isFetching);

  // An error stays next to a form that no longer matches what was refused, so it goes when the form changes.
  useEffect(() => {
    if (capture.isError) capture.reset();
    // eslint-disable-next-line react-hooks/exhaustive-deps -- only an edit of the form clears the error.
  }, [name, note, scope, picked]);

  const close = (): void => {
    capture.reset();
    setName('');
    setNote('');
    setScope('all');
    setChosen(null);
    setExpanded(new Set());
    setProject(ALL_PROJECTS);
    setSearch('');
    onClose();
  };

  /** Chooses the resources, or unchooses them when every one of them is already chosen. */
  const toggle = (resources: CatalogResource[]): void => {
    const every = resources.length > 0 && resources.every((resource) => picked.has(resource.key));
    const next = new Set(picked);
    resources.forEach((resource) => (every ? next.delete(resource.key) : next.add(resource.key)));
    setChosen(next);
  };
  const toggleOpen = (type: CaptureType): void => {
    const next = new Set(expanded);
    if (next.has(type)) next.delete(type);
    else next.add(type);
    setExpanded(next);
  };

  const submit = (): void => {
    capture.mutate(
      {name: name.trim() || undefined, note: note.trim() || undefined, selection},
      {
        onSuccess: (version: Version) => {
          onCaptured?.(version);
          close();
        },
        onError: (error: Error) => logger.error('Failed to capture a version', {error}),
      },
    );
  };

  const typeLabel = (type: CaptureType): string =>
    t(`capture.type.${type}`, TYPE_LABELS.find(([key]) => key === type)?.[1] ?? type);
  const projectName = (id: string): string =>
    projects.data?.find((candidate: Project) => candidate.id === id)?.displayName ?? id;
  const total = choosing ? picked.size + needed.length : catalog.length;
  const source = sourceName ?? t('capture.sourceFallback', 'the default runtime');

  const usersNote = (
    <Stack
      direction="row"
      spacing={1.5}
      data-testid="capture-users-note"
      sx={{alignItems: 'center', px: 2, py: 1, color: 'text.secondary'}}
    >
      <Lock size={14} />
      <Typography variant="body2" sx={{color: 'inherit'}}>
        {usersHeld
          ? t('capture.usersNote', "{{source}}'s own administrator is never captured.", {source})
          : t('capture.usersNone', "Users: none to include. {{source}}'s own administrator is never captured.", {
              source,
            })}
      </Typography>
    </Stack>
  );

  const group = ([type]: [CaptureType, string]): JSX.Element | null => {
    const resources = ofType(type);
    const neededHere = needed.filter((resource) => resource.type === type);
    if (resources.length === 0 && neededHere.length === 0) return null;
    const all = catalog.filter((resource) => resource.type === type);
    const count = all.filter((resource) => picked.has(resource.key)).length;
    // A search opens every group it finds something in.
    const isOpen = expanded.has(type) || (needle !== '' && resources.length > 0);
    return (
      <Fragment key={type}>
        <Stack
          direction="row"
          spacing={1}
          data-testid={`capture-type-${type}`}
          sx={{
            alignItems: 'center',
            px: 1,
            py: 0.25,
            borderBottom: 1,
            borderColor: 'divider',
            bgcolor: isOpen ? 'action.hover' : undefined,
          }}
        >
          <IconButton
            size="small"
            aria-expanded={isOpen}
            aria-label={t('capture.toggleType', 'Show or hide {{type}}', {type: typeLabel(type)})}
            onClick={() => toggleOpen(type)}
          >
            {isOpen ? <ChevronDown size={16} /> : <ChevronRight size={16} />}
          </IconButton>
          <Checkbox
            size="small"
            checked={resources.length > 0 && resources.every((resource) => picked.has(resource.key))}
            indeterminate={
              resources.some((resource) => picked.has(resource.key)) &&
              !resources.every((resource) => picked.has(resource.key))
            }
            disabled={resources.length === 0}
            onChange={() => toggle(resources)}
            slotProps={{input: {'aria-label': typeLabel(type)}}}
          />
          <ButtonBase
            onClick={() => toggleOpen(type)}
            sx={{flex: 1, justifyContent: 'space-between', gap: 1, py: 0.75, textAlign: 'left'}}
            data-testid={`capture-open-${type}`}
          >
            <Typography variant="body2" sx={{fontWeight: isOpen ? 600 : 400}}>
              {typeLabel(type)}
            </Typography>
            <Stack direction="row" spacing={1} sx={{alignItems: 'center'}}>
              {neededHere.length > 0 && (
                <Typography
                  variant="caption"
                  sx={{
                    px: 1,
                    borderRadius: 10,
                    color: 'primary.main',
                    bgcolor: 'rgba(var(--oxygen-palette-primary-mainChannel) / 0.1)',
                  }}
                >
                  {t('capture.neededCount', '{{count}} needed', {count: neededHere.length})}
                </Typography>
              )}
              <Typography variant="caption" sx={{color: 'text.secondary', fontVariantNumeric: 'tabular-nums'}}>
                {t('capture.countOf', '{{count}} of {{total}}', {count, total: all.length})}
              </Typography>
            </Stack>
          </ButtonBase>
        </Stack>
        {isOpen &&
          resources.map((resource) => (
            <Stack
              key={resource.key}
              direction="row"
              spacing={1}
              data-testid={`capture-resource-${resource.key}`}
              sx={{alignItems: 'center', pl: 6, pr: 2, borderBottom: 1, borderColor: 'divider', minWidth: 0}}
            >
              <Checkbox
                size="small"
                checked={picked.has(resource.key)}
                onChange={() => toggle([resource])}
                slotProps={{input: {'aria-label': resource.label}}}
              />
              <Typography variant="body2" noWrap sx={{flex: 1, minWidth: 0}}>
                {resource.label}
              </Typography>
              {resource.projectId && (
                <Typography variant="caption" noWrap sx={{color: 'text.secondary'}}>
                  {projectName(resource.projectId)}
                </Typography>
              )}
            </Stack>
          ))}
        {isOpen &&
          neededHere.map((resource) => (
            <Stack
              key={resource.key}
              direction="row"
              spacing={1.5}
              data-testid={`capture-needed-${resource.key}`}
              sx={{
                alignItems: 'center',
                pl: 7,
                pr: 2,
                py: 1,
                borderBottom: 1,
                borderColor: 'divider',
                color: 'text.secondary',
              }}
            >
              <Box sx={{display: 'flex', color: 'primary.main'}}>
                <Lock size={14} />
              </Box>
              <Typography variant="body2" noWrap sx={{color: 'text.primary', flex: 1, minWidth: 0}}>
                {resource.label}
              </Typography>
              <Typography variant="caption" sx={{color: 'inherit'}}>
                {t('capture.neededRow', 'Needed by what you chose')}
              </Typography>
            </Stack>
          ))}
      </Fragment>
    );
  };

  const scopeOption = (value: Scope, title: string, description: string): JSX.Element => (
    <FormControlLabel
      value={value}
      control={<Radio size="small" sx={{mt: -0.5}} />}
      data-testid={`capture-scope-${value}`}
      label={
        <Stack spacing={0.25}>
          <Typography variant="body2" sx={{fontWeight: 600}}>
            {title}
          </Typography>
          <Typography variant="caption" sx={{color: 'text.secondary'}}>
            {description}
          </Typography>
        </Stack>
      }
      sx={{
        m: 0,
        alignItems: 'flex-start',
        p: 1.5,
        border: 1,
        borderRadius: 1,
        borderColor: scope === value ? 'primary.main' : 'divider',
        bgcolor: scope === value ? 'rgba(var(--oxygen-palette-primary-mainChannel) / 0.08)' : undefined,
      }}
    />
  );

  return (
    <Dialog open={open} onClose={close} maxWidth="md" fullWidth data-testid="capture-version-dialog">
      <DialogTitle sx={{pr: 8}}>{t('capture.title', 'Create a version')}</DialogTitle>
      <IconButton
        aria-label={t('capture.close', 'Close')}
        onClick={close}
        sx={{position: 'absolute', top: 12, right: 16}}
      >
        <X size={18} />
      </IconButton>
      <DialogContent>
        <Stack spacing={2.5} sx={{pt: 1}}>
          <Typography variant="body2" sx={{color: 'text.secondary'}}>
            {t('capture.subtitle', 'A snapshot of what {{source}} holds now. Deploy it to any runtime afterwards.', {
              source,
            })}
          </Typography>
          <Box sx={{display: 'grid', gridTemplateColumns: {xs: '1fr', sm: 'repeat(2, minmax(0, 1fr))'}, gap: 2}}>
            <TextField
              id="capture-name"
              label={t('capture.name', 'Name')}
              placeholder={t('capture.namePlaceholder', 'For example, sign-in flow update')}
              value={name}
              onChange={(event) => setName(event.target.value)}
              size="small"
              fullWidth
            />
            <TextField
              id="capture-note"
              label={t('capture.note', 'Note')}
              placeholder={t('capture.notePlaceholder', 'Optional. What changed and why')}
              value={note}
              onChange={(event) => setNote(event.target.value)}
              size="small"
              fullWidth
            />
          </Box>

          {current.isError && (
            <QueryErrorNotice
              variant="inline"
              error={current.error}
              t={tForErrors}
              fallbackKey="capture.readError"
              fallbackDefaultValue="What the default runtime holds could not be read."
              onRetry={() => void current.refetch()}
            />
          )}
          {current.isLoading && (
            <Box sx={{display: 'flex', justifyContent: 'center', py: 6}}>
              <CircularProgress size={24} aria-label={t('capture.loading', 'Reading what the default runtime holds')} />
            </Box>
          )}

          {current.isSuccess && (
            <>
              <RadioGroup
                aria-label={t('capture.scope', 'What goes in')}
                value={scope}
                onChange={(event) => setScope(event.target.value as Scope)}
                sx={{display: 'grid', gridTemplateColumns: {xs: '1fr', sm: 'repeat(2, minmax(0, 1fr))'}, gap: 1.5}}
              >
                {scopeOption(
                  'all',
                  t('capture.scopeAll', 'Everything'),
                  t('capture.scopeAllHint', 'All {{count}} resources {{source}} holds', {
                    count: catalog.length,
                    source,
                  }),
                )}
                {scopeOption(
                  'choose',
                  t('capture.scopeChoose', 'Choose resources'),
                  t('capture.scopeChooseHint', 'Pick what goes in. What those need comes with them.'),
                )}
              </RadioGroup>

              {choosing ? (
                <Box sx={{border: 1, borderColor: 'divider', borderRadius: 1, overflow: 'hidden'}}>
                  <Stack
                    direction={{xs: 'column', sm: 'row'}}
                    spacing={1}
                    sx={{p: 1.5, borderBottom: 1, borderColor: 'divider'}}
                  >
                    <TextField
                      id="capture-search"
                      placeholder={t('capture.search', 'Search every resource')}
                      value={search}
                      onChange={(event) => setSearch(event.target.value)}
                      size="small"
                      fullWidth
                      slotProps={{htmlInput: {'aria-label': t('capture.search', 'Search every resource')}}}
                    />
                    <TextField
                      id="capture-project"
                      select
                      label={t('capture.project', 'Project')}
                      value={project}
                      onChange={(event) => setProject(event.target.value)}
                      size="small"
                      sx={{minWidth: 180}}
                      slotProps={{select: {displayEmpty: true}, inputLabel: {shrink: true}}}
                    >
                      <MenuItem value={ALL_PROJECTS}>{t('capture.allProjects', 'All projects')}</MenuItem>
                      {(projects.data ?? []).map((candidate: Project) => (
                        <MenuItem key={candidate.id} value={candidate.id}>
                          {candidate.displayName}
                        </MenuItem>
                      ))}
                    </TextField>
                  </Stack>
                  <Box sx={{maxHeight: 340, overflowY: 'auto'}} data-testid="capture-groups">
                    {TYPE_LABELS.filter(([type]) => type !== 'users' || usersHeld).map(group)}
                    {usersNote}
                  </Box>
                </Box>
              ) : (
                <Box sx={{border: 1, borderColor: 'divider', borderRadius: 1, p: 2}} data-testid="capture-holds">
                  <Typography variant="body2" sx={{fontWeight: 600, mb: 1.5}}>
                    {t('capture.holds', 'This version holds')}
                  </Typography>
                  <Box
                    sx={{
                      display: 'grid',
                      gridTemplateColumns: 'repeat(auto-fill, minmax(min(180px, 100%), 1fr))',
                      gap: 1,
                    }}
                  >
                    {typesHeld.map(([type]) => (
                      <Box key={type} sx={{px: 1.5, py: 1, borderRadius: 1, bgcolor: 'action.hover'}}>
                        <Typography variant="h6" component="p" data-testid={`capture-holds-${type}`}>
                          {catalog.filter((resource) => resource.type === type).length}
                        </Typography>
                        <Typography variant="caption" sx={{color: 'text.secondary'}}>
                          {typeLabel(type)}
                        </Typography>
                      </Box>
                    ))}
                  </Box>
                  <Box sx={{mx: -2, mb: -1, mt: 1}}>{usersNote}</Box>
                </Box>
              )}

              <Stack
                direction="row"
                spacing={2}
                sx={{
                  alignItems: 'center',
                  flexWrap: 'wrap',
                  rowGap: 1,
                  px: 2,
                  py: 1.25,
                  borderRadius: 1,
                  bgcolor: 'action.hover',
                }}
              >
                <Typography variant="body2" data-testid="capture-summary" sx={{fontWeight: 600}}>
                  {choosing && needed.length > 0
                    ? t('capture.summaryNeeded', '{{chosen}} chosen + {{needed}} needed = {{total}} in this version', {
                        chosen: picked.size,
                        needed: needed.length,
                        total,
                      })
                    : t('capture.summary', '{{total}} in this version', {total})}
                </Typography>
                {!settled && (
                  <CircularProgress
                    size={14}
                    aria-label={t('capture.previewing', 'Working out what this choice needs')}
                  />
                )}
                <Stack direction="row" spacing={1} sx={{alignItems: 'center', ml: 'auto', color: 'text.secondary'}}>
                  <Lock size={14} />
                  <Typography variant="caption" sx={{color: 'inherit'}}>
                    {t(
                      'capture.neverCaptured',
                      "Never included: each runtime's own administrator, group, role and console, and the Control Plane sign-in.",
                    )}
                  </Typography>
                </Stack>
              </Stack>
              {preview.isError && choosing && (
                <QueryErrorNotice
                  variant="inline"
                  error={preview.error}
                  t={tForErrors}
                  fallbackKey="capture.previewError"
                  fallbackDefaultValue="What this choice needs could not be worked out."
                  onRetry={() => void preview.refetch()}
                />
              )}
            </>
          )}

          {capture.error && (
            <Alert severity="error">
              {getErrorMessage(
                capture.error,
                tForErrors,
                'capture.error',
                'The version could not be created. Please try again.',
              )}
            </Alert>
          )}
        </Stack>
      </DialogContent>
      <DialogActions sx={{px: 3, py: 2, borderTop: 1, borderColor: 'divider'}}>
        <Button onClick={close}>{t('capture.cancel', 'Cancel')}</Button>
        <Button
          variant="contained"
          onClick={submit}
          disabled={!current.isSuccess || (choosing && picked.size === 0) || capture.isPending}
          data-testid="capture-version-submit"
        >
          {settled && current.isSuccess
            ? t('capture.submitCount', 'Create version ({{count}})', {count: total})
            : t('capture.submit', 'Create version')}
        </Button>
      </DialogActions>
    </Dialog>
  );
}
