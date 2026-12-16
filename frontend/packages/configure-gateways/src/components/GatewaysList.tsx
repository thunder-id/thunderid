// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {EditOrViewAction, type EmptyListActionProps, EmptyListNotice, QueryErrorNotice} from '@thunderid/components';
import {useCapabilitiesContext} from '@thunderid/contexts';
import {useDataGridLocaleText} from '@thunderid/hooks';
import {useLogger} from '@thunderid/logger/react';
import {Chip, DataGrid, IconButton, ListingTable, Stack, Tooltip, Typography} from '@wso2/oxygen-ui';
import {Trash2} from '@wso2/oxygen-ui-icons-react';
import {useCallback, useMemo, useState, type JSX, useEffect} from 'react';
import {useTranslation} from 'react-i18next';
import {useNavigate} from 'react-router';
import GatewayDeleteDialog from './GatewayDeleteDialog';
import useGetGateways from '../api/useGetGateways';
import useGatewayErrorTranslator from '../hooks/useGatewayErrorTranslator';
import useGatewayRoutes from '../hooks/useGatewayRoutes';
import type {Gateway} from '../models/gateway';
import formatTimestamp from '../utils/formatTimestamp';

export default function GatewaysList({
  emptyAction = undefined,
  onEmptyChange = undefined,
}: EmptyListActionProps): JSX.Element {
  const navigate = useNavigate();
  const routes = useGatewayRoutes();
  const {t} = useTranslation();
  const tForErrors = useGatewayErrorTranslator();
  const logger = useLogger('GatewaysList');
  const {can} = useCapabilitiesContext();
  const dataGridLocaleText = useDataGridLocaleText();
  const {data, isLoading, error, refetch} = useGetGateways();
  const [deleteTarget, setDeleteTarget] = useState<Gateway | null>(null);

  const openDetail = useCallback(
    (id: string): void => {
      (async (): Promise<void> => {
        await navigate(routes.detail(id));
      })().catch((err: unknown) => {
        logger.error('Failed to navigate to runtime detail', {error: err});
      });
    },
    [navigate, routes, logger],
  );

  const columns: DataGrid.GridColDef<Gateway>[] = useMemo(
    () => [
      {
        field: 'name',
        headerName: t('gateways:list.columns.name', 'Name'),
        flex: 1,
        minWidth: 180,
        renderCell: (params: DataGrid.GridRenderCellParams<Gateway>) => (
          <Stack direction="row" spacing={1} sx={{alignItems: 'center', height: '100%'}}>
            <Typography variant="body2" sx={{fontWeight: 500}}>
              {params.row.name}
            </Typography>
            {params.row.isDefault && (
              <Chip size="small" color="primary" variant="outlined" label={t('gateways:default', 'Default')} />
            )}
          </Stack>
        ),
      },
      {
        field: 'baseUrl',
        headerName: t('gateways:list.columns.baseUrl', 'Base URL'),
        flex: 1.5,
        minWidth: 240,
        renderCell: (params: DataGrid.GridRenderCellParams<Gateway>) => (
          <Typography variant="body2" sx={{color: 'text.secondary', fontFamily: 'monospace', fontSize: '0.8rem'}}>
            {params.row.baseUrl}
          </Typography>
        ),
      },
      {
        field: 'createdAt',
        headerName: t('gateways:list.columns.createdAt', 'Created'),
        width: 200,
        renderCell: (params: DataGrid.GridRenderCellParams<Gateway>) => (
          <Typography variant="body2" sx={{color: 'text.secondary'}}>
            {formatTimestamp(params.row.createdAt)}
          </Typography>
        ),
      },
      {
        field: 'actions',
        headerName: t('gateways:list.columns.actions', 'Actions'),
        width: 120,
        align: 'center',
        headerAlign: 'center',
        sortable: false,
        filterable: false,
        hideable: false,
        renderCell: (params: DataGrid.GridRenderCellParams<Gateway>): JSX.Element => (
          <ListingTable.RowActions>
            <EditOrViewAction canEdit={can('gateway', 'update')} onClick={() => openDetail(params.row.id)} />
            {can('gateway', 'delete') && (
              <Tooltip title={t('common:actions.delete', 'Delete')}>
                <IconButton
                  size="small"
                  color="error"
                  aria-label={t('common:actions.delete', 'Delete')}
                  onClick={(e) => {
                    e.stopPropagation();
                    setDeleteTarget(params.row);
                  }}
                >
                  <Trash2 size={16} />
                </IconButton>
              </Tooltip>
            )}
          </ListingTable.RowActions>
        ),
      },
    ],
    [can, t, openDetail],
  );

  // An empty list shows what is missing and why it is useful, in place of an empty grid.
  const isEmpty = !isLoading && !error && !data?.length;

  // The page hides its own create action while the empty notice offers it.
  useEffect(() => {
    onEmptyChange?.(isEmpty);
  }, [isEmpty, onEmptyChange]);

  // A refetch that fails keeps the gateways already read, so the list stays and says so above it.
  if (error && !data) {
    return (
      <QueryErrorNotice
        error={error}
        t={tForErrors}
        variant="block"
        title={t('gateways:list.error', 'Failed to load runtimes')}
        onRetry={() => void refetch()}
      />
    );
  }

  return (
    <>
      {error && <QueryErrorNotice error={error} t={tForErrors} variant="inline" onRetry={() => void refetch()} />}
      {isEmpty ? (
        <EmptyListNotice
          action={emptyAction}
          title={t('gateways:listing.empty.title', 'No runtimes yet')}
          description={t('gateways:listing.empty.description', 'Register a runtime so this console can administer it.')}
        />
      ) : (
        <ListingTable.Provider variant="data-grid-card" loading={isLoading}>
          <ListingTable.Container disablePaper>
            <ListingTable.DataGrid
              rows={data ?? []}
              columns={columns}
              getRowId={(row) => (row as Gateway).id}
              onRowClick={(params) => openDetail((params.row as Gateway).id)}
              disableRowSelectionOnClick
              disableColumnFilter
              localeText={{
                ...dataGridLocaleText,
                noRowsLabel: t('gateways:list.empty', 'No runtimes are registered yet.'),
              }}
              initialState={{pagination: {paginationModel: {pageSize: 10}}}}
              pageSizeOptions={[5, 10, 25]}
              autoHeight
              sx={{'& .MuiDataGrid-row': {cursor: 'pointer'}}}
            />
          </ListingTable.Container>
        </ListingTable.Provider>
      )}

      <GatewayDeleteDialog
        open={deleteTarget !== null}
        gateway={deleteTarget}
        onClose={() => setDeleteTarget(null)}
        onSuccess={() => setDeleteTarget(null)}
      />
    </>
  );
}
