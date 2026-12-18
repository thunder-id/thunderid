// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {EditOrViewAction, type EmptyListActionProps, EmptyListNotice, QueryErrorNotice} from '@thunderid/components';
import {useProjectScope} from '@thunderid/configure-projects';
import {useCapabilitiesContext} from '@thunderid/contexts';
import {useDataGridLocaleText} from '@thunderid/hooks';
import {useLogger} from '@thunderid/logger/react';
import {IconButton, Typography, Tooltip, DataGrid, ListingTable} from '@wso2/oxygen-ui';
import {QrCode as QrCodeIcon, Trash2} from '@wso2/oxygen-ui-icons-react';
import {useMemo, useCallback, useState, type JSX, useEffect} from 'react';
import {useTranslation} from 'react-i18next';
import {useNavigate} from 'react-router';
import VerifiablePresentationDeleteDialog from './VerifiablePresentationDeleteDialog';
import VerificationDialog from './VerificationDialog';
import useGetVerifiablePresentations from '../api/useGetVerifiablePresentations';
import useVerifiableCredentialRoutes from '../hooks/useVerifiableCredentialRoutes';
import type {VerifiablePresentationSummary} from '../models/vp';

export interface VerifiablePresentationsListProps extends EmptyListActionProps {
  /**
   * Shows the QR action that starts a wallet verification against the OpenID4VP verifier.
   */
  showWalletQr?: boolean;
}

/**
 * DataGrid listing of OpenID4VP presentation definitions.
 */
export default function VerifiablePresentationsList({
  showWalletQr = false,
  emptyAction = undefined,
  onEmptyChange = undefined,
}: VerifiablePresentationsListProps): JSX.Element {
  const navigate = useNavigate();
  const {t} = useTranslation();
  const logger = useLogger('VerifiablePresentationsList');
  const dataGridLocaleText = useDataGridLocaleText();
  const {can} = useCapabilitiesContext();
  const routes = useVerifiableCredentialRoutes();

  // Resolves an error through the `verifiable-presentations` catalog. `t` defaults to the `common`
  // namespace, so this forwards explicit `ns:` prefixes unchanged and prefixes bare keys, per
  // getErrorMessage's namespace-resolution contract.
  const tForErrors = useCallback(
    (key: string, options?: Record<string, unknown>): string =>
      t(key.includes(':') ? key : `verifiable-presentations:${key}`, options),
    [t],
  );

  const {projectId, includeAll} = useProjectScope();
  const {data, isLoading, error, refetch} = useGetVerifiablePresentations(projectId, includeAll);

  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [deleteDialogOpen, setDeleteDialogOpen] = useState<boolean>(false);
  const [verifyHandle, setVerifyHandle] = useState<string | null>(null);

  const handleEditClick = useCallback(
    (id: string): void => {
      (async (): Promise<void> => {
        await navigate(routes.verifiablePresentations.detail(id));
      })().catch((_error: unknown) => {
        logger.error('Failed to navigate to presentation definition', {error: _error, id});
      });
    },
    [navigate, logger, routes],
  );

  const handleDeleteClick = useCallback((id: string): void => {
    setSelectedId(id);
    setDeleteDialogOpen(true);
  }, []);

  const handleDeleteDialogClose = (): void => {
    setDeleteDialogOpen(false);
    setSelectedId(null);
  };

  const columns: DataGrid.GridColDef<VerifiablePresentationSummary>[] = useMemo(
    () => [
      {
        field: 'name',
        headerName: t('verifiable-presentations:listing.columns.name'),
        flex: 1,
        minWidth: 180,
        renderCell: (params: DataGrid.GridRenderCellParams<VerifiablePresentationSummary>): JSX.Element => (
          <Typography variant="body2">{params.row.name ?? '-'}</Typography>
        ),
      },
      {
        field: 'ouHandle',
        headerName: t('verifiable-presentations:listing.columns.organizationUnit'),
        flex: 1,
        minWidth: 160,
        renderCell: (params: DataGrid.GridRenderCellParams<VerifiablePresentationSummary>): JSX.Element => (
          <Typography variant="body2" sx={{fontFamily: 'monospace', fontSize: '0.875rem'}}>
            {params.row.ouHandle ?? params.row.ouId ?? '-'}
          </Typography>
        ),
      },
      {
        field: 'actions',
        headerName: t('verifiable-presentations:listing.columns.actions'),
        width: 160,
        align: 'center',
        headerAlign: 'center',
        sortable: false,
        filterable: false,
        hideable: false,
        renderCell: (params: DataGrid.GridRenderCellParams<VerifiablePresentationSummary>): JSX.Element => (
          <ListingTable.RowActions>
            {showWalletQr && (
              <Tooltip title={t('verifiable-presentations:listing.verify', 'Verify')}>
                <IconButton
                  aria-label={t('verifiable-presentations:listing.verify', 'Verify')}
                  size="small"
                  onClick={(e) => {
                    e.stopPropagation();
                    setVerifyHandle(params.row.handle);
                  }}
                >
                  <QrCodeIcon size={16} />
                </IconButton>
              </Tooltip>
            )}
            <EditOrViewAction canEdit={can('vc', 'update')} onClick={() => handleEditClick(params.row.id)} />
            {can('vc', 'delete') && (
              <Tooltip title={t('common:actions.delete', 'Delete')}>
                <IconButton
                  aria-label={t('common:actions.delete', 'Delete')}
                  size="small"
                  color="error"
                  onClick={(e) => {
                    e.stopPropagation();
                    handleDeleteClick(params.row.id);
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
    [can, handleDeleteClick, handleEditClick, showWalletQr, t],
  );

  // An empty list shows what is missing and why it is useful, in place of an empty grid.
  const isEmpty = !isLoading && !error && !data?.length;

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
        title={t('verifiable-presentations:listing.error', 'Failed to load verification profiles')}
        onRetry={() => void refetch()}
      />
    );
  }

  return (
    <>
      {isEmpty ? (
        <EmptyListNotice
          action={emptyAction}
          title={t('verifiable-presentations:listing.empty.title', 'No verification profiles yet')}
          description={t(
            'verifiable-presentations:listing.empty.description',
            'Create a verification profile to define which credentials wallets must present, and the issuers you trust.',
          )}
        />
      ) : (
        <ListingTable.Provider variant="data-grid-card" loading={isLoading}>
          <ListingTable.Container disablePaper>
            <ListingTable.DataGrid
              rows={data ?? []}
              columns={columns}
              getRowId={(row) => (row as VerifiablePresentationSummary).id}
              onRowClick={(params) => {
                handleEditClick((params.row as VerifiablePresentationSummary).id);
              }}
              pageSizeOptions={[5, 10, 25]}
              disableRowSelectionOnClick
              // Filtering is not wired end to end, so the column filter panel stays hidden.
              disableColumnFilter
              localeText={dataGridLocaleText}
              autoHeight
              sx={{
                '& .MuiDataGrid-row': {cursor: 'pointer'},
              }}
            />
          </ListingTable.Container>
        </ListingTable.Provider>
      )}

      <VerifiablePresentationDeleteDialog open={deleteDialogOpen} vpId={selectedId} onClose={handleDeleteDialogClose} />

      {showWalletQr && (
        <VerificationDialog
          open={verifyHandle !== null}
          handle={verifyHandle}
          onClose={(): void => setVerifyHandle(null)}
        />
      )}
    </>
  );
}
