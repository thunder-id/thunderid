// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {QueryErrorNotice} from '@thunderid/components';
import {useDataGridLocaleText} from '@thunderid/hooks';
import {formatRelativeTime, getErrorMessage} from '@thunderid/utils';
import {Alert, Chip, DataGrid, IconButton, ListingTable, Stack, Tooltip, Typography} from '@wso2/oxygen-ui';
import {RotateCcw} from '@wso2/oxygen-ui-icons-react';
import {useMemo, type ReactNode} from 'react';
import {useTranslation} from 'react-i18next';
import useGetWebhookDeliveries from '../api/useGetWebhookDeliveries';
import useRedeliverWebhook from '../api/useRedeliverWebhook';
import type {Webhook, WebhookDelivery, WebhookDeliveryStatus} from '../models/webhook';

const STATUS_COLORS: Record<WebhookDeliveryStatus, 'default' | 'success' | 'warning' | 'error'> = {
  pending: 'warning',
  delivered: 'success',
  failed: 'error',
  cancelled: 'default',
};

export interface WebhookDeliveriesProps {
  webhook: Webhook;
  canRedeliver: boolean;
}

/** A webhook's recent deliveries, refreshed while shown, with a way to send a failed one again. */
export default function WebhookDeliveries({webhook, canRedeliver}: WebhookDeliveriesProps): ReactNode {
  const {t, i18n} = useTranslation();
  const dataGridLocaleText = useDataGridLocaleText();
  const {data, isLoading, error, refetch} = useGetWebhookDeliveries(webhook.id);
  const redeliver = useRedeliverWebhook();

  const columns: DataGrid.GridColDef<WebhookDelivery>[] = useMemo(
    () => [
      {
        field: 'eventType',
        headerName: t('webhooks:deliveries.columns.event', 'Event'),
        flex: 1,
        minWidth: 200,
        renderCell: (params: DataGrid.GridRenderCellParams<WebhookDelivery>) => (
          <Stack sx={{py: 1}}>
            <Typography variant="body2" sx={{fontFamily: 'monospace'}}>
              {params.row.eventType}
            </Typography>
            <Typography variant="caption" color="text.secondary" sx={{fontFamily: 'monospace'}}>
              {params.row.eventId}
            </Typography>
          </Stack>
        ),
      },
      {
        field: 'subjectId',
        headerName: t('webhooks:deliveries.columns.subject', 'Subject'),
        flex: 1,
        minWidth: 200,
        sortable: false,
        renderCell: (params: DataGrid.GridRenderCellParams<WebhookDelivery>) => (
          <Stack sx={{py: 1}}>
            <Typography variant="body2">{params.row.subjectType}</Typography>
            <Typography variant="caption" color="text.secondary" sx={{fontFamily: 'monospace'}}>
              {params.row.subjectId}
            </Typography>
          </Stack>
        ),
      },
      {
        field: 'status',
        headerName: t('webhooks:deliveries.columns.status', 'Status'),
        width: 130,
        renderCell: (params: DataGrid.GridRenderCellParams<WebhookDelivery>) => (
          <Chip
            size="small"
            color={STATUS_COLORS[params.row.status]}
            label={t(`webhooks:deliveries.status.${params.row.status}`, params.row.status)}
          />
        ),
      },
      {
        field: 'attempts',
        headerName: t('webhooks:deliveries.columns.attempts', 'Attempts'),
        width: 100,
        type: 'number',
      },
      {
        field: 'lastResponse',
        headerName: t('webhooks:deliveries.columns.lastResponse', 'Last response'),
        flex: 1,
        minWidth: 180,
        sortable: false,
        valueGetter: (_value, row): string => {
          if (row.lastError) return row.lastError;
          if (row.lastStatusCode) return String(row.lastStatusCode);
          return '-';
        },
      },
      {
        field: 'nextAttemptAt',
        headerName: t('webhooks:deliveries.columns.nextAttempt', 'Next attempt'),
        width: 150,
        valueGetter: (_value, row): string =>
          row.nextAttemptAt ? formatRelativeTime(new Date(row.nextAttemptAt), i18n.language) : '-',
      },
      {
        field: 'createdAt',
        headerName: t('webhooks:deliveries.columns.created', 'Created'),
        width: 150,
        valueGetter: (_value, row): string => formatRelativeTime(new Date(row.createdAt), i18n.language),
      },
      {
        field: 'actions',
        headerName: t('webhooks:deliveries.columns.actions', 'Actions'),
        width: 100,
        align: 'center',
        headerAlign: 'center',
        sortable: false,
        filterable: false,
        hideable: false,
        renderCell: (params: DataGrid.GridRenderCellParams<WebhookDelivery>) =>
          canRedeliver && (params.row.status === 'failed' || params.row.status === 'cancelled') ? (
            <ListingTable.RowActions>
              <Tooltip title={t('webhooks:deliveries.redeliver.action', 'Redeliver')}>
                <IconButton
                  aria-label={t('webhooks:deliveries.redeliver.action', 'Redeliver')}
                  size="small"
                  disabled={redeliver.isPending}
                  onClick={() => redeliver.mutate({webhookId: webhook.id, deliveryId: params.row.id})}
                >
                  <RotateCcw size={16} />
                </IconButton>
              </Tooltip>
            </ListingTable.RowActions>
          ) : null,
      },
    ],
    [canRedeliver, i18n.language, redeliver, t, webhook.id],
  );

  if (error) {
    return (
      <QueryErrorNotice
        error={error}
        t={t}
        variant="block"
        title={t('webhooks:deliveries.error', 'Failed to load the deliveries')}
        onRetry={() => void refetch()}
      />
    );
  }

  return (
    <Stack spacing={2}>
      <Typography variant="body2" color="text.secondary">
        {t(
          'webhooks:deliveries.hint',
          'The most recent deliveries to this endpoint. A delivery that fails is retried with backoff for about three days.',
        )}
      </Typography>
      {redeliver.error && (
        <Alert severity="error" onClose={() => redeliver.reset()}>
          {getErrorMessage(
            redeliver.error,
            t,
            'webhooks:deliveries.redeliver.error',
            'Failed to queue the delivery again. Please try again.',
          )}
        </Alert>
      )}
      <ListingTable.Provider variant="data-grid-card" loading={isLoading}>
        <ListingTable.Container disablePaper>
          <ListingTable.DataGrid
            rows={data?.deliveries ?? []}
            columns={columns}
            getRowId={(row) => (row as WebhookDelivery).id}
            getRowHeight={() => 'auto'}
            pageSizeOptions={[10, 25, 50]}
            initialState={{pagination: {paginationModel: {pageSize: 10, page: 0}}}}
            disableRowSelectionOnClick
            disableColumnFilter
            localeText={{
              ...dataGridLocaleText,
              noRowsLabel: t('webhooks:deliveries.empty', 'No deliveries yet. Send a test event or trigger an event.'),
            }}
            autoHeight
          />
        </ListingTable.Container>
      </ListingTable.Provider>
    </Stack>
  );
}
