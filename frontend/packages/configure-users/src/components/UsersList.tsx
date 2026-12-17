// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {
  AccessStatusIndicator,
  EditOrViewAction,
  type EmptyListActionProps,
  EmptyListNotice,
  getInitials,
  QueryErrorNotice,
  ResourceAvatar,
} from '@thunderid/components';
import {useProjectScope} from '@thunderid/configure-projects';
import {isRecordLocked, useCapabilitiesContext} from '@thunderid/contexts';
import {useDataGridLocaleText} from '@thunderid/hooks';
import {useLogger} from '@thunderid/logger/react';
import {IconButton, Tooltip, Typography, ListingTable, DataGrid} from '@wso2/oxygen-ui';
import {Eye, Trash2} from '@wso2/oxygen-ui-icons-react';
import {useMemo, useState, useCallback, useEffect} from 'react';
import {useTranslation} from 'react-i18next';
import {useNavigate} from 'react-router';
import UserDeleteDialog from './UserDeleteDialog';
import useGetUsers from '../api/useGetUsers';
import UserConstants from '../constants/user-constants';
import useUserRoutes from '../hooks/useUserRoutes';
import type {UserWithDetails} from '../models/users';

export default function UsersList({emptyAction = undefined, onEmptyChange = undefined}: EmptyListActionProps) {
  const navigate = useNavigate();
  const {t} = useTranslation();
  const logger = useLogger('UsersList');
  const dataGridLocaleText = useDataGridLocaleText();
  const routes = useUserRoutes();
  const {can} = useCapabilitiesContext();

  const [paginationModel, setPaginationModel] = useState<DataGrid.GridPaginationModel>({pageSize: 10, page: 0});
  const {projectId, includeAll} = useProjectScope();

  const usersParams = useMemo(
    () => ({
      limit: paginationModel.pageSize,
      offset: paginationModel.page * paginationModel.pageSize,
      projectId,
      includeAll,
    }),
    [paginationModel, projectId, includeAll],
  );
  const {data: userData, isLoading, isPlaceholderData, error, refetch} = useGetUsers(usersParams);

  const [selectedUserId, setSelectedUserId] = useState<string | null>(null);
  const [deleteDialogOpen, setDeleteDialogOpen] = useState(false);

  const handleDeleteClick = useCallback((userId: string): void => {
    setSelectedUserId(userId);
    setDeleteDialogOpen(true);
  }, []);

  const handleEditClick = useCallback(
    (userId: string): void => {
      (async (): Promise<void> => {
        await navigate(routes.detail(userId));
      })().catch((_error: unknown) => {
        logger.error('Failed to navigate to user details', {error: _error, userId});
      });
    },
    [logger, navigate, routes],
  );

  const handleDeleteCancel = () => {
    setDeleteDialogOpen(false);
    setSelectedUserId(null);
  };

  const columns: DataGrid.GridColDef<UserWithDetails>[] = useMemo(
    () => [
      {
        field: 'name',
        headerName: t('users:listing.columns.name', 'Name'),
        flex: 1,
        minWidth: 200,
        renderCell: (params: DataGrid.GridRenderCellParams<UserWithDetails>) => {
          const displayVal = params.row.display ?? params.row.id;
          const rawPicture = params.row.attributes?.['picture'];
          const picture = typeof rawPicture === 'string' ? rawPicture : undefined;

          return (
            <ListingTable.CellIcon
              sx={{width: '100%'}}
              icon={
                <ResourceAvatar
                  value={picture}
                  size={30}
                  fallback={`${UserConstants.DEFAULT_AVATAR_PREFIX}${getInitials(displayVal)}`}
                />
              }
              primary={displayVal}
            />
          );
        },
      },
      {
        field: 'id',
        headerName: t('users:listing.columns.userId', 'User ID'),
        flex: 1,
        minWidth: 200,
        renderCell: (params: DataGrid.GridRenderCellParams<UserWithDetails>) => (
          <Typography variant="body2" sx={{fontFamily: 'monospace', fontSize: '0.875rem'}}>
            {params.row.id}
          </Typography>
        ),
      },
      {
        field: 'status',
        headerName: t('users:listing.columns.status', 'Status'),
        flex: 0.4,
        minWidth: 110,
        sortable: false,
        renderCell: (params: DataGrid.GridRenderCellParams<UserWithDetails>) => (
          <AccessStatusIndicator status={params.row.status} tabIndex={params.tabIndex} />
        ),
      },
      {
        field: 'ouHandle',
        headerName: t('users:listing.columns.organizationUnit', 'Organization unit'),
        flex: 0.5,
        minWidth: 150,
        renderCell: (params: DataGrid.GridRenderCellParams<UserWithDetails>) => (
          <Typography variant="body2" sx={{fontFamily: 'monospace', fontSize: '0.875rem'}}>
            {params.row.ouHandle ?? params.row.ouId ?? '-'}
          </Typography>
        ),
      },
      {
        field: 'actions',
        headerName: t('users:listing.columns.actions', 'Actions'),
        width: 150,
        align: 'center',
        headerAlign: 'center',
        sortable: false,
        filterable: false,
        hideable: false,
        renderCell: (params: DataGrid.GridRenderCellParams<UserWithDetails>) => (
          <ListingTable.RowActions>
            {isRecordLocked(params.row) ? (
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
                <EditOrViewAction canEdit={can('user', 'update')} onClick={() => handleEditClick(params.row.id)} />
                {can('user', 'delete') && (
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
    [can, handleDeleteClick, handleEditClick, t],
  );

  // An empty list shows what is missing and why it is useful, in place of an empty grid.
  const isEmpty = !isLoading && !error && !userData?.totalResults;

  // The page hides its own create action while the empty notice offers it.
  useEffect(() => {
    onEmptyChange?.(isEmpty);
  }, [isEmpty, onEmptyChange]);

  if (error) {
    return (
      <QueryErrorNotice
        error={error}
        t={t}
        variant="block"
        title={t('users:listing.error', 'Failed to load users')}
        onRetry={() => void refetch()}
      />
    );
  }

  return (
    <>
      {isEmpty ? (
        <EmptyListNotice
          action={emptyAction}
          title={t('users:listing.empty.title', 'No users yet')}
          description={t('users:listing.empty.description', 'Add a user so they can sign in to your applications.')}
        />
      ) : (
        <ListingTable.Provider variant="data-grid-card" loading={isLoading || isPlaceholderData}>
          <ListingTable.Container disablePaper>
            <ListingTable.DataGrid
              rows={userData?.users ?? []}
              columns={columns}
              getRowId={(row) => (row as UserWithDetails).id}
              onRowClick={(params) => {
                handleEditClick((params.row as UserWithDetails).id);
              }}
              paginationMode="server"
              rowCount={userData?.totalResults ?? 0}
              paginationModel={paginationModel}
              onPaginationModelChange={setPaginationModel}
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
      <UserDeleteDialog open={deleteDialogOpen} userId={selectedUserId} onClose={handleDeleteCancel} />
    </>
  );
}
