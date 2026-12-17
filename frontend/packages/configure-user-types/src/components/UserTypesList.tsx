// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {EditOrViewAction, type EmptyListActionProps, EmptyListNotice, QueryErrorNotice} from '@thunderid/components';
import {useCapabilitiesContext} from '@thunderid/contexts';
import {useDataGridLocaleText} from '@thunderid/hooks';
import {useLogger} from '@thunderid/logger/react';
import {getErrorMessage} from '@thunderid/utils';
import {
  Chip,
  IconButton,
  Stack,
  Tooltip,
  Typography,
  Alert,
  ListingTable,
  Dialog,
  DialogTitle,
  DialogContent,
  DialogContentText,
  DialogActions,
  Button,
  DataGrid,
} from '@wso2/oxygen-ui';
import {Eye, Trash2} from '@wso2/oxygen-ui-icons-react';
import {useCallback, useMemo, useState, useEffect} from 'react';
import {useTranslation} from 'react-i18next';
import {useNavigate} from 'react-router';
import useDeleteUserType from '../api/useDeleteUserType';
import useGetUserTypes from '../api/useGetUserTypes';
import useUserTypeRoutes from '../hooks/useUserTypeRoutes';
import type {UserTypeListItem} from '../types/user-types';

type GridColDef<R extends DataGrid.GridValidRowModel = DataGrid.GridValidRowModel> = DataGrid.GridColDef<R>;
type GridRenderCellParams<R extends DataGrid.GridValidRowModel = DataGrid.GridValidRowModel> =
  DataGrid.GridRenderCellParams<R>;

export default function UserTypesList({emptyAction = undefined, onEmptyChange = undefined}: EmptyListActionProps) {
  const navigate = useNavigate();
  const {t} = useTranslation();
  const logger = useLogger('UserTypesList');
  const routes = useUserTypeRoutes();
  const {can} = useCapabilitiesContext();
  const dataGridLocaleText = useDataGridLocaleText();

  const {data: userTypesData, isLoading, error: userTypesRequestError, refetch} = useGetUserTypes();
  const deleteUserTypeMutation = useDeleteUserType();

  const [selectedUserTypeId, setSelectedUserTypeId] = useState<string | null>(null);
  const [deleteDialogOpen, setDeleteDialogOpen] = useState(false);

  const handleDeleteClick = useCallback((userTypeId: string): void => {
    setSelectedUserTypeId(userTypeId);
    setDeleteDialogOpen(true);
  }, []);

  const handleViewClick = useCallback(
    (userTypeId: string): void => {
      (async (): Promise<void> => {
        await navigate(routes.detail(userTypeId));
      })().catch((_error: unknown) => {
        logger.error('Failed to navigate to user type', {error: _error, userTypeId});
      });
    },
    [logger, navigate, routes],
  );

  const handleDeleteCancel = () => {
    setDeleteDialogOpen(false);
    setSelectedUserTypeId(null);
    deleteUserTypeMutation.reset();
  };

  const handleDeleteConfirm = async () => {
    if (!selectedUserTypeId) return;

    try {
      await deleteUserTypeMutation.mutateAsync(selectedUserTypeId);
      setDeleteDialogOpen(false);
      setSelectedUserTypeId(null);
    } catch {
      // Keep dialog open so inline error is visible and user can retry
    }
  };

  const columns: GridColDef<UserTypeListItem>[] = useMemo(
    () => [
      {
        field: 'displayName',
        headerName: t('userTypes:listing.columns.name', 'Name'),
        flex: 1.5,
        minWidth: 220,
        renderCell: (params: DataGrid.GridRenderCellParams<UserTypeListItem>) => (
          <Stack sx={{justifyContent: 'center', height: '100%'}}>
            <Typography variant="body2" sx={{fontWeight: 500, lineHeight: 1.3}}>
              {params.row.displayName}
            </Typography>
            <Typography variant="caption" sx={{color: 'text.secondary', lineHeight: 1.2}}>
              {params.row.handle}
            </Typography>
          </Stack>
        ),
      },
      {
        field: 'id',
        headerName: t('userTypes:listing.columns.id', 'User type ID'),
        width: 350,
        renderCell: (params: DataGrid.GridRenderCellParams<UserTypeListItem>) => (
          <Typography variant="body2" sx={{fontFamily: 'monospace', fontSize: '0.875rem'}}>
            {params.row.id}
          </Typography>
        ),
      },
      {
        field: 'ouHandle',
        headerName: t('userTypes:listing.columns.organizationUnit', 'Organization unit'),
        flex: 1,
        minWidth: 220,
        renderCell: (params: DataGrid.GridRenderCellParams<UserTypeListItem>) => (
          <Typography variant="body2" sx={{fontFamily: 'monospace', fontSize: '0.875rem'}}>
            {params.row.ouHandle ?? params.row.ouId ?? t('common:messages.noData')}
          </Typography>
        ),
      },
      {
        field: 'allowSelfRegistration',
        headerName: t('userTypes:listing.columns.allowSelfRegistration', 'Self registration'),
        width: 200,
        renderCell: (params: GridRenderCellParams<UserTypeListItem>) => (
          <Chip
            label={params.row.allowSelfRegistration ? t('common:status.enabled') : t('common:status.disabled')}
            color={params.row.allowSelfRegistration ? 'success' : 'default'}
            size="small"
          />
        ),
      },
      {
        field: 'actions',
        headerName: t('userTypes:listing.columns.actions', 'Actions'),
        width: 150,
        align: 'center',
        headerAlign: 'center',
        sortable: false,
        filterable: false,
        hideable: false,
        renderCell: (params: GridRenderCellParams<UserTypeListItem>) => (
          <ListingTable.RowActions>
            {params.row.isReadOnly ? (
              <Tooltip title={t('common:status.readOnly', 'Read only')}>
                <IconButton
                  aria-label={t('common:status.readOnly', 'Read only')}
                  size="small"
                  disableRipple
                  sx={{cursor: 'default'}}
                >
                  <Eye size={16} />
                </IconButton>
              </Tooltip>
            ) : (
              <>
                <EditOrViewAction canEdit={can('usertype', 'update')} onClick={() => handleViewClick(params.row.id)} />
                {can('usertype', 'delete') && (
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
              </>
            )}
          </ListingTable.RowActions>
        ),
      },
    ],
    [can, t, handleDeleteClick, handleViewClick],
  );

  // An empty list shows what is missing and why it is useful, in place of an empty grid.
  const isEmpty = !isLoading && !userTypesRequestError && !userTypesData?.types?.length;

  // The page hides its own create action while the empty notice offers it.
  useEffect(() => {
    onEmptyChange?.(isEmpty);
  }, [isEmpty, onEmptyChange]);

  if (userTypesRequestError) {
    return (
      <QueryErrorNotice
        error={userTypesRequestError}
        t={(key, options) => t(key.includes(':') ? key : `userTypes:${key}`, options)}
        variant="block"
        title={t('userTypes:listing.error', 'Failed to load user types')}
        onRetry={() => void refetch()}
      />
    );
  }

  return (
    <>
      {isEmpty ? (
        <EmptyListNotice
          action={emptyAction}
          title={t('userTypes:listing.empty.title', 'No user types yet')}
          description={t(
            'userTypes:listing.empty.description',
            'Create a user type to define the attributes your users have.',
          )}
        />
      ) : (
        <ListingTable.Provider variant="data-grid-card" loading={isLoading}>
          <ListingTable.Container disablePaper>
            <ListingTable.DataGrid
              rows={userTypesData?.types ?? []}
              columns={columns}
              getRowId={(row) => (row as UserTypeListItem).id}
              onRowClick={(params) => {
                handleViewClick((params.row as UserTypeListItem).id);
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

      {/* Delete Confirmation Dialog */}
      <Dialog open={deleteDialogOpen} onClose={handleDeleteCancel}>
        <DialogTitle>{t('userTypes:deleteUserType')}</DialogTitle>
        <DialogContent>
          <DialogContentText>{t('userTypes:confirmDeleteUserType')}</DialogContentText>
          {deleteUserTypeMutation.error && (
            <Alert severity="error" sx={{mt: 2}}>
              <Typography variant="body2" sx={{fontWeight: 'bold'}}>
                {getErrorMessage(
                  deleteUserTypeMutation.error,
                  (key, options) => t(key.includes(':') ? key : `userTypes:${key}`, options),
                  'delete.error',
                  'Failed to delete user type. Please try again.',
                )}
              </Typography>
            </Alert>
          )}
        </DialogContent>
        <DialogActions>
          <Button onClick={handleDeleteCancel} disabled={deleteUserTypeMutation.isPending}>
            {t('common:actions.cancel')}
          </Button>
          <Button
            onClick={() => {
              handleDeleteConfirm().catch(() => {
                // Handle error
              });
            }}
            color="error"
            variant="contained"
            disabled={deleteUserTypeMutation.isPending}
          >
            {deleteUserTypeMutation.isPending ? t('common:status.loading') : t('common:actions.delete')}
          </Button>
        </DialogActions>
      </Dialog>
    </>
  );
}
