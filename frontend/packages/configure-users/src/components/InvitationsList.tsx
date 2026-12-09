// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {QueryErrorNotice} from '@thunderid/components';
import {useCapabilitiesContext} from '@thunderid/contexts';
import {useDataGridLocaleText, useDebouncedValue} from '@thunderid/hooks';
import {Button, DataGrid, ListingTable, MenuItem, SearchBar, Stack, TextField, Typography} from '@wso2/oxygen-ui';
import {Ban, Link as LinkIcon, Mail, RotateCw, Smartphone} from '@wso2/oxygen-ui-icons-react';
import {useCallback, useMemo, useState, type JSX} from 'react';
import {useTranslation} from 'react-i18next';
import InvitationStatusIndicator from './InvitationStatusIndicator';
import ResendInvitationDialog from './ResendInvitationDialog';
import RevokeInvitationDialog from './RevokeInvitationDialog';
import useGetInvitations from '../api/useGetInvitations';
import useGetOrganizationUnitHandle from '../api/useGetOrganizationUnitHandle';
import useGetUser from '../api/useGetUser';
import type {Invitation, InvitationStatus} from '../models/invitations';
import getUserErrorMessage from '../utils/getUserErrorMessage';

const STATUSES: InvitationStatus[] = ['PENDING', 'EXPIRED', 'ACCEPTED', 'DECLINED', 'REVOKED'];

const DAY_MS = 24 * 60 * 60 * 1000;

const SEARCH_DELAY = 300;

// An expired invitation with a close time was replaced by a newer one to the same contact and can't be resent.
function isOpen(row: Invitation): boolean {
  return row.status === 'PENDING' || (row.status === 'EXPIRED' && !row.closedAt);
}

function formatDate(value: string | undefined, locale: string): string {
  if (!value) return '-';
  return new Date(value).toLocaleString(locale, {dateStyle: 'medium', timeStyle: 'short'});
}

function formatRelative(value: string, locale: string): string {
  const diff = new Date(value).getTime() - Date.now();
  const rtf = new Intl.RelativeTimeFormat(locale, {numeric: 'auto'});
  if (Math.abs(diff) < DAY_MS) {
    return rtf.format(Math.round(diff / (60 * 60 * 1000)), 'hour');
  }
  return rtf.format(Math.round(diff / DAY_MS), 'day');
}

function OrganizationUnitCell({ouId}: {ouId: string}): JSX.Element {
  const {data: handle} = useGetOrganizationUnitHandle(ouId || undefined);
  return (
    <Typography variant="body2" sx={{fontFamily: 'monospace', fontSize: '0.875rem'}}>
      {handle ?? (ouId || '-')}
    </Typography>
  );
}

function OrganizationUnitName({ouId}: {ouId: string}): JSX.Element {
  const {data: handle} = useGetOrganizationUnitHandle(ouId);
  return <span>{handle ?? ouId}</span>;
}

// Only a user inviter is looked up; an application or agent shows its ID.
function InviterCell({id = '', type = ''}: {id?: string; type?: string}): JSX.Element {
  const {data: user} = useGetUser(type === 'user' && id ? id : undefined);
  return <Typography variant="body2">{user?.display ?? (id === '' ? '-' : id)}</Typography>;
}

export interface InvitationsListProps {
  /** Lists only the invitations into this organization unit, without the unit column and filter. */
  ouId?: string;
}

/**
 * Lists the invitations the signed-in administrator may see, with resend and revoke for open ones.
 */
export default function InvitationsList({ouId = undefined}: InvitationsListProps = {}): JSX.Element {
  const {t, i18n} = useTranslation();
  const dataGridLocaleText = useDataGridLocaleText();
  const {can} = useCapabilitiesContext();
  const canManage = can('user', 'create');
  const locale = i18n.language;

  const [status, setStatus] = useState<InvitationStatus | ''>('');
  const [unit, setUnit] = useState('');
  const [search, setSearch] = useState('');
  const [resendTarget, setResendTarget] = useState<Invitation | null>(null);
  const [revokeTarget, setRevokeTarget] = useState<Invitation | null>(null);

  const contactPrefix = useDebouncedValue(search.trim(), SEARCH_DELAY);
  const {data, isLoading, error, refetch} = useGetInvitations({
    status: status || undefined,
    ouId: ouId ?? (unit || undefined),
    contactPrefix: contactPrefix || undefined,
    limit: 100,
  });
  // The unit filter offers the units that have invitations; an invitation sent before its flow chose a unit has none.
  const {data: everything} = useGetInvitations({limit: 100}, ouId === undefined);
  const units = useMemo(
    () => [...new Set((everything?.invitations ?? []).map((row) => row.ouId).filter(Boolean))],
    [everything],
  );

  const rows = useMemo(() => data?.invitations ?? [], [data]);
  const filtered = Boolean(status || unit || search.trim());

  const statusLabel = useCallback(
    (value: InvitationStatus): string =>
      t(`users:invitations.status.${value}`, value.charAt(0) + value.slice(1).toLowerCase()),
    [t],
  );

  const columns: DataGrid.GridColDef<Invitation>[] = useMemo(
    () => [
      {
        field: 'contact',
        headerName: t('users:invitations.columns.invitee', 'Invitee'),
        flex: 1.2,
        minWidth: 240,
        sortable: false,
        renderCell: (params: DataGrid.GridRenderCellParams<Invitation>) => {
          const {contact, properties} = params.row;
          let icon = <LinkIcon size={16} />;
          if (contact.channel === 'EMAIL') icon = <Mail size={16} />;
          if (contact.channel === 'SMS') icon = <Smartphone size={16} />;
          return (
            <ListingTable.CellIcon
              sx={{width: '100%'}}
              icon={icon}
              primary={contact.value || t('users:invitations.contact.link', 'Shared link')}
              secondary={
                properties.flowType === 'INVITATION'
                  ? t('users:invitations.kind.invitation', 'Invitation into a unit')
                  : t('users:invitations.kind.onboarding', 'User onboarding')
              }
            />
          );
        },
      },
      ...(ouId === undefined
        ? [
            {
              field: 'ouId',
              headerName: t('users:invitations.columns.organizationUnit', 'Organization unit'),
              flex: 0.7,
              minWidth: 160,
              sortable: false,
              renderCell: (params: DataGrid.GridRenderCellParams<Invitation>) => (
                <OrganizationUnitCell ouId={params.row.ouId} />
              ),
            },
          ]
        : []),
      {
        field: 'invitedBy',
        headerName: t('users:invitations.columns.invitedBy', 'Invited by'),
        flex: 0.7,
        minWidth: 160,
        sortable: false,
        renderCell: (params: DataGrid.GridRenderCellParams<Invitation>) => (
          <InviterCell id={params.row.properties.invitedById} type={params.row.properties.invitedByType} />
        ),
      },
      {
        field: 'status',
        headerName: t('users:invitations.columns.status', 'Status'),
        flex: 0.4,
        minWidth: 110,
        sortable: false,
        renderCell: (params: DataGrid.GridRenderCellParams<Invitation>) => (
          <InvitationStatusIndicator
            status={params.row.status}
            replaced={params.row.status === 'EXPIRED' && Boolean(params.row.closedAt)}
            tabIndex={params.tabIndex}
          />
        ),
      },
      {
        field: 'sentAt',
        headerName: t('users:invitations.columns.sent', 'Sent'),
        flex: 0.7,
        minWidth: 170,
        renderCell: (params: DataGrid.GridRenderCellParams<Invitation>) => (
          <Stack sx={{py: 1}}>
            <Typography variant="body2">{formatDate(params.row.sentAt, locale)}</Typography>
            <Typography variant="caption" color="text.secondary">
              {params.row.resendCount === 0
                ? t('users:invitations.resends.none', 'Not resent')
                : t('users:invitations.resends.count', 'Resent {{count}} times', {count: params.row.resendCount})}
            </Typography>
          </Stack>
        ),
      },
      {
        field: 'expiresAt',
        headerName: t('users:invitations.columns.expires', 'Expires'),
        flex: 0.7,
        minWidth: 170,
        renderCell: (params: DataGrid.GridRenderCellParams<Invitation>) => {
          const row = params.row;
          const open = isOpen(row);
          let closedNote = t('users:invitations.closedAt', '{{status}} {{date}}', {
            status: statusLabel(row.status),
            date: formatDate(row.closedAt, locale),
          });
          if (row.status === 'EXPIRED') {
            closedNote = t('users:invitations.replaced', 'Replaced by a newer invitation');
          }
          return (
            <Stack sx={{py: 1}}>
              <Typography variant="body2">{formatDate(row.expiresAt, locale)}</Typography>
              <Typography variant="caption" color={row.status === 'EXPIRED' ? 'warning.main' : 'text.secondary'}>
                {open ? formatRelative(row.expiresAt, locale) : closedNote}
              </Typography>
            </Stack>
          );
        },
      },
      {
        field: 'actions',
        headerName: t('users:invitations.columns.actions', 'Actions'),
        width: 210,
        align: 'right',
        headerAlign: 'right',
        sortable: false,
        filterable: false,
        hideable: false,
        renderCell: (params: DataGrid.GridRenderCellParams<Invitation>) => {
          const row = params.row;
          if (!canManage || !isOpen(row)) {
            return null;
          }
          return (
            <ListingTable.RowActions>
              <Button size="small" startIcon={<RotateCw size={14} />} onClick={() => setResendTarget(row)}>
                {t('users:invitations.actions.resend', 'Resend')}
              </Button>
              <Button size="small" color="error" startIcon={<Ban size={14} />} onClick={() => setRevokeTarget(row)}>
                {t('users:invitations.actions.revoke', 'Revoke')}
              </Button>
            </ListingTable.RowActions>
          );
        },
      },
    ],
    [canManage, locale, ouId, statusLabel, t],
  );

  return (
    <>
      <Stack direction={{xs: 'column', sm: 'row'}} spacing={2} sx={{mb: 2}} alignItems={{sm: 'center'}}>
        <SearchBar
          size="small"
          value={search}
          onChange={(event) => setSearch(event.target.value)}
          placeholder={t('users:invitations.filter.search', 'Search by email or mobile number')}
          slotProps={{
            htmlInput: {'aria-label': t('users:invitations.filter.search', 'Search by email or mobile number')},
          }}
          sx={{flex: 1, minWidth: 0}}
        />
        <TextField
          select
          size="small"
          value={status}
          onChange={(event) => setStatus(event.target.value as InvitationStatus | '')}
          slotProps={{
            select: {
              displayEmpty: true,
              SelectDisplayProps: {'aria-label': t('users:invitations.filter.status', 'Status')},
            },
          }}
          sx={{width: {sm: 180}}}
        >
          <MenuItem value="">{t('users:invitations.filter.all', 'All statuses')}</MenuItem>
          {STATUSES.map((value) => (
            <MenuItem key={value} value={value}>
              {statusLabel(value)}
            </MenuItem>
          ))}
        </TextField>
        {ouId === undefined && (
          <TextField
            select
            size="small"
            value={unit}
            onChange={(event) => setUnit(event.target.value)}
            slotProps={{
              select: {
                displayEmpty: true,
                SelectDisplayProps: {'aria-label': t('users:invitations.filter.organizationUnit', 'Organization unit')},
              },
            }}
            sx={{width: {sm: 200}}}
          >
            <MenuItem value="">{t('users:invitations.filter.allUnits', 'All units')}</MenuItem>
            {units.map((value) => (
              <MenuItem key={value} value={value}>
                <OrganizationUnitName ouId={value} />
              </MenuItem>
            ))}
          </TextField>
        )}
        {filtered && (
          <Button
            variant="text"
            onClick={() => {
              setSearch('');
              setStatus('');
              setUnit('');
            }}
            sx={{flex: 'none'}}
          >
            {t('users:invitations.filter.clear', 'Clear filters')}
          </Button>
        )}
      </Stack>

      {error ? (
        <QueryErrorNotice
          error={error}
          t={t}
          variant="block"
          title={t('users:invitations.error', 'Failed to load invitations')}
          resolveErrorMessage={(err: Error) =>
            getUserErrorMessage(
              err,
              t,
              'users:invitations.loadError',
              'The invitations could not be loaded. Try again.',
            )
          }
          onRetry={() => void refetch()}
        />
      ) : (
        <ListingTable.Provider variant="data-grid-card" loading={isLoading}>
          <ListingTable.Container disablePaper>
            <ListingTable.DataGrid
              rows={rows}
              columns={columns}
              getRowId={(row) => (row as Invitation).id}
              getRowHeight={() => 'auto'}
              initialState={{pagination: {paginationModel: {pageSize: 10}}}}
              pageSizeOptions={[5, 10, 25, 50]}
              disableRowSelectionOnClick
              disableColumnFilter
              localeText={{
                ...dataGridLocaleText,
                noRowsLabel: filtered
                  ? t('users:invitations.emptyFiltered', 'No invitations match these filters.')
                  : t('users:invitations.empty', 'No invitations yet. Invitations appear here once they are sent.'),
              }}
              autoHeight
            />
          </ListingTable.Container>
        </ListingTable.Provider>
      )}

      <Typography variant="body2" color="text.secondary" sx={{mt: 2}}>
        {t(
          'users:invitations.footnote',
          'An invitation is expired once its validity passes without acceptance. Resending a pending or expired invitation sends a new link, stops the one sent before, and restarts its validity.',
        )}
      </Typography>

      <ResendInvitationDialog invitation={resendTarget} onClose={() => setResendTarget(null)} />
      <RevokeInvitationDialog invitation={revokeTarget} onClose={() => setRevokeTarget(null)} />
    </>
  );
}
