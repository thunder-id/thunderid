// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {DocumentTitle, EditOrViewAction, QueryErrorNotice} from '@thunderid/components';
import {useCapabilitiesContext} from '@thunderid/contexts';
import {useDataGridLocaleText} from '@thunderid/hooks';
import {useLogger} from '@thunderid/logger/react';
import {
  Button,
  DataGrid,
  IconButton,
  ListingTable,
  PageContent,
  PageTitle,
  Stack,
  Tooltip,
  Typography,
} from '@wso2/oxygen-ui';
import {Plus, Trash2} from '@wso2/oxygen-ui-icons-react';
import {useCallback, useMemo, useState, type ReactNode} from 'react';
import {useTranslation} from 'react-i18next';
import {useNavigate} from 'react-router';
import useGetWebhooks from '../api/useGetWebhooks';
import WebhookDeleteDialog from '../components/WebhookDeleteDialog';
import WebhookStatusChip from '../components/WebhookStatusChip';
import useWebhookRoutes from '../hooks/useWebhookRoutes';
import type {Webhook} from '../models/webhook';

/** Every webhook subscription, with the events each receives and whether it is enabled. */
export default function WebhooksListPage(): ReactNode {
  const {t} = useTranslation();
  const navigate = useNavigate();
  const logger = useLogger('WebhooksListPage');
  const routes = useWebhookRoutes();
  const {can} = useCapabilitiesContext();
  const dataGridLocaleText = useDataGridLocaleText();
  const {data, isLoading, error, refetch} = useGetWebhooks();
  const [webhookToDelete, setWebhookToDelete] = useState<Webhook | null>(null);

  const goTo = useCallback(
    (path: string): void => {
      navigate(path)?.catch((_error: unknown) => {
        logger.error('Failed to navigate from the webhooks page', {error: _error});
      });
    },
    [navigate, logger],
  );

  const columns: DataGrid.GridColDef<Webhook>[] = useMemo(
    () => [
      {
        field: 'name',
        headerName: t('webhooks:listing.columns.name', 'Name'),
        flex: 1,
        minWidth: 240,
        renderCell: (params: DataGrid.GridRenderCellParams<Webhook>) => (
          <Stack sx={{py: 1}}>
            <Typography variant="body2">{params.row.name}</Typography>
            <Typography variant="caption" color="text.secondary" sx={{fontFamily: 'monospace'}}>
              {params.row.url}
            </Typography>
          </Stack>
        ),
      },
      {
        field: 'eventTypes',
        headerName: t('webhooks:listing.columns.events', 'Events'),
        width: 140,
        valueGetter: (_value, row): string =>
          t('webhooks:listing.eventCount', {count: row.eventTypes.length, defaultValue: '{{count}} events'}),
      },
      {
        field: 'status',
        headerName: t('webhooks:listing.columns.status', 'Status'),
        width: 130,
        renderCell: (params: DataGrid.GridRenderCellParams<Webhook>) => <WebhookStatusChip webhook={params.row} />,
      },
      {
        field: 'actions',
        headerName: t('webhooks:listing.columns.actions', 'Actions'),
        width: 150,
        align: 'center',
        headerAlign: 'center',
        sortable: false,
        filterable: false,
        hideable: false,
        renderCell: (params: DataGrid.GridRenderCellParams<Webhook>) => (
          <ListingTable.RowActions>
            <EditOrViewAction
              canEdit={can('webhook', 'update')}
              onClick={() => goTo(routes.webhooks.detail(params.row.id))}
            />
            {can('webhook', 'delete') && (
              <Tooltip title={t('common:actions.delete', 'Delete')}>
                <IconButton
                  aria-label={t('common:actions.delete', 'Delete')}
                  size="small"
                  color="error"
                  onClick={(event) => {
                    event.stopPropagation();
                    setWebhookToDelete(params.row);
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
    [can, goTo, routes.webhooks, t],
  );

  const title = t('webhooks:listing.title', 'Webhooks');

  return (
    <PageContent>
      <DocumentTitle title={title} />
      <PageTitle>
        <PageTitle.Header>{title}</PageTitle.Header>
        <PageTitle.SubHeader>
          {t('webhooks:listing.subtitle', 'Notify your systems when users change, with signed HTTP requests.')}
        </PageTitle.SubHeader>
        <PageTitle.Actions>
          {can('webhook', 'create') && (
            <Button variant="contained" startIcon={<Plus size={18} />} onClick={() => goTo(routes.webhooks.create())}>
              {t('webhooks:listing.add', 'Add webhook')}
            </Button>
          )}
        </PageTitle.Actions>
      </PageTitle>

      {error ? (
        <QueryErrorNotice
          error={error}
          t={t}
          variant="block"
          title={t('webhooks:listing.error', 'Failed to load the webhooks')}
          onRetry={() => void refetch()}
        />
      ) : (
        <ListingTable.Provider variant="data-grid-card" loading={isLoading}>
          <ListingTable.Container disablePaper>
            <ListingTable.DataGrid
              rows={data?.subscriptions ?? []}
              columns={columns}
              getRowId={(row) => (row as Webhook).id}
              getRowHeight={() => 'auto'}
              onRowClick={(params) => goTo(routes.webhooks.detail((params.row as Webhook).id))}
              pageSizeOptions={[10, 25, 50]}
              initialState={{pagination: {paginationModel: {pageSize: 10, page: 0}}}}
              disableRowSelectionOnClick
              disableColumnFilter
              localeText={{
                ...dataGridLocaleText,
                noRowsLabel: t('webhooks:listing.empty', 'There are no webhooks yet.'),
              }}
              autoHeight
              sx={{'& .MuiDataGrid-row': {cursor: 'pointer'}}}
            />
          </ListingTable.Container>
        </ListingTable.Provider>
      )}

      <WebhookDeleteDialog webhook={webhookToDelete} onClose={() => setWebhookToDelete(null)} />
    </PageContent>
  );
}
