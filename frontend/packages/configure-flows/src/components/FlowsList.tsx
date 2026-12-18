// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {type EmptyListActionProps, EmptyListNotice, QueryErrorNotice, useFlowListColumns} from '@thunderid/components';
import {useProjectScope} from '@thunderid/configure-projects';
import {useCapabilitiesContext} from '@thunderid/contexts';
import {useDataGridLocaleText} from '@thunderid/hooks';
import {useLogger} from '@thunderid/logger/react';
import {ListingTable} from '@wso2/oxygen-ui';
import {useCallback, useState, type JSX, useEffect} from 'react';
import {useTranslation} from 'react-i18next';
import {useNavigate} from 'react-router';
import FlowDeleteDialog from './FlowDeleteDialog';
import useGetFlows from '../api/useGetFlows';
import useFlowRoutes from '../hooks/useFlowRoutes';
import type {BasicFlowDefinition} from '../models/responses';

export default function FlowsList({
  emptyAction = undefined,
  onEmptyChange = undefined,
}: EmptyListActionProps): JSX.Element {
  const navigate = useNavigate();
  const flowRoutes = useFlowRoutes();
  const {t} = useTranslation();
  const logger = useLogger('FlowsList');
  const dataGridLocaleText = useDataGridLocaleText();
  const {projectId, includeAll} = useProjectScope();
  const {can} = useCapabilitiesContext();
  const {data, isLoading, error, refetch} = useGetFlows({projectId, includeAll});
  const visibleFlows = data?.flows ?? [];

  // Resolves an error through the `flows` catalog. `t` defaults to the `common` namespace, so
  // this forwards explicit `ns:` prefixes unchanged and prefixes bare keys with `flows:`, per
  // getErrorMessage's namespace-resolution contract.
  const tForErrors = useCallback(
    (key: string, options?: Record<string, unknown>): string => t(key.includes(':') ? key : `flows:${key}`, options),
    [t],
  );

  const [selectedFlow, setSelectedFlow] = useState<BasicFlowDefinition | null>(null);
  const [deleteDialogOpen, setDeleteDialogOpen] = useState<boolean>(false);

  const handleDeleteClick = useCallback((flow: BasicFlowDefinition): void => {
    setSelectedFlow(flow);
    setDeleteDialogOpen(true);
  }, []);

  const handleDeleteDialogClose = (): void => {
    setDeleteDialogOpen(false);
    setSelectedFlow(null);
  };

  const handleOpenClick = useCallback(
    (flow: BasicFlowDefinition): void => {
      (async (): Promise<void> => {
        await navigate(flowRoutes.flows.detail(flow.id));
      })().catch((_error: unknown) => {
        logger.error('Failed to navigate to flow builder', {error: _error, flowId: flow.id});
      });
    },
    [flowRoutes, logger, navigate],
  );

  const columns = useFlowListColumns<BasicFlowDefinition>({
    onOpen: handleOpenClick,
    onDelete: can('flow', 'delete') ? handleDeleteClick : undefined,
  });

  // An empty list shows what is missing and why it is useful, in place of an empty grid.
  const isEmpty = !isLoading && !error && visibleFlows.length === 0;

  // The page hides its own create action while the empty notice offers it.
  useEffect(() => {
    onEmptyChange?.(isEmpty);
  }, [isEmpty, onEmptyChange]);

  if (error) {
    return (
      <QueryErrorNotice
        error={error}
        t={tForErrors}
        variant="block"
        title={t('flows:listing.error.title')}
        fallbackKey="listing.error.unknown"
        fallbackDefaultValue="An unknown error occurred"
        onRetry={() => void refetch()}
      />
    );
  }

  return (
    <>
      {isEmpty ? (
        <EmptyListNotice
          action={emptyAction}
          title={t('flows:listing.empty.title', 'No flows yet')}
          description={t(
            'flows:listing.empty.description',
            'Create a flow to define how users sign in to or register for your applications.',
          )}
        />
      ) : (
        <ListingTable.Provider variant="data-grid-card" loading={isLoading}>
          <ListingTable.Container disablePaper>
            <ListingTable.DataGrid
              rows={visibleFlows}
              columns={columns}
              getRowId={(row): string => (row as BasicFlowDefinition).id}
              onRowClick={(params) => {
                handleOpenClick(params.row as BasicFlowDefinition);
              }}
              initialState={{
                pagination: {
                  paginationModel: {pageSize: 10},
                },
              }}
              pageSizeOptions={[5, 10, 25, 50]}
              disableRowSelectionOnClick
              // Filtering is not wired end to end, so the column filter panel stays hidden.
              disableColumnFilter
              localeText={dataGridLocaleText}
              autoHeight
              sx={{
                '& .MuiDataGrid-row': {
                  cursor: 'pointer',
                },
              }}
            />
          </ListingTable.Container>
        </ListingTable.Provider>
      )}

      <FlowDeleteDialog open={deleteDialogOpen} flowId={selectedFlow?.id ?? null} onClose={handleDeleteDialogClose} />
    </>
  );
}
