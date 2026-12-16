// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {
  EditOrViewAction,
  type EmptyListActionProps,
  EmptyListNotice,
  QueryErrorNotice,
  ResourceAvatar,
} from '@thunderid/components';
import {useCapabilitiesContext} from '@thunderid/contexts';
import {useDataGridLocaleText} from '@thunderid/hooks';
import {getDisplayNameForCode, toFlagEmoji, useGetLanguages} from '@thunderid/i18n';
import {useLogger} from '@thunderid/logger/react';
import {Chip, DataGrid, IconButton, ListingTable, Tooltip} from '@wso2/oxygen-ui';
import {Trash2} from '@wso2/oxygen-ui-icons-react';
import {useCallback, useMemo, useState, type JSX, useEffect} from 'react';
import {useTranslation} from 'react-i18next';
import {useNavigate} from 'react-router';
import TranslationConstants from '../constants/translation-constants';
import TranslationDeleteDialog from '@/components/TranslationDeleteDialog';
import useTranslationRoutes from '@/hooks/useTranslationRoutes';

export default function TranslationsList({
  emptyAction = undefined,
  onEmptyChange = undefined,
}: EmptyListActionProps): JSX.Element {
  const {t} = useTranslation('translations');
  const navigate = useNavigate();
  const logger = useLogger('TranslationsList');
  const dataGridLocaleText = useDataGridLocaleText();
  const routes = useTranslationRoutes();
  const {can} = useCapabilitiesContext();

  const [selectedLanguage, setSelectedLanguage] = useState<string | null>(null);
  const [deleteDialogOpen, setDeleteDialogOpen] = useState<boolean>(false);

  const {data, isLoading, error, refetch} = useGetLanguages();

  const handleEditClick = useCallback(
    (language: string): void => {
      (async (): Promise<void> => {
        await navigate(routes.detail(language));
      })().catch((_error: unknown) => {
        logger.error('Failed to navigate to translation editor', {error: _error, language});
      });
    },
    [logger, navigate, routes],
  );

  const handleDeleteClick = useCallback((language: string): void => {
    setSelectedLanguage(language);
    setDeleteDialogOpen(true);
  }, []);

  const handleDeleteDialogClose = (): void => {
    setDeleteDialogOpen(false);
    setSelectedLanguage(null);
  };

  const rows = useMemo(() => (data?.languages ?? []).map((code) => ({id: code, code})), [data?.languages]);

  const columns: DataGrid.GridColDef<{id: string; code: string}>[] = useMemo(
    () => [
      {
        field: 'code',
        headerName: t('listing.columns.language'),
        flex: 1,
        minWidth: 240,
        renderCell: (params: DataGrid.GridRenderCellParams<{id: string; code: string}>): JSX.Element => (
          <ListingTable.CellIcon
            sx={{width: '100%'}}
            icon={
              <ResourceAvatar
                transparent
                variant="rounded"
                value={toFlagEmoji(params.row.code)}
                size={30}
                fallback={TranslationConstants.DEFAULT_AVATAR}
                sx={{fontSize: '1.8rem'}}
              />
            }
            primary={getDisplayNameForCode(params.row.code)}
            secondary={
              <Chip
                label={params.row.code}
                size="small"
                variant="outlined"
                sx={{fontSize: '0.7rem', fontFamily: 'monospace', height: 18}}
              />
            }
          />
        ),
      },
      {
        field: 'actions',
        headerName: t('listing.columns.actions'),
        width: 150,
        align: 'center',
        headerAlign: 'center',
        sortable: false,
        filterable: false,
        hideable: false,
        renderCell: (params: DataGrid.GridRenderCellParams<{id: string; code: string}>): JSX.Element => (
          <ListingTable.RowActions>
            <EditOrViewAction canEdit={can('i18n', 'update')} onClick={() => handleEditClick(params.row.code)} />
            {can('i18n', 'delete') && (
              <Tooltip title={t('common:actions.delete', 'Delete')}>
                <IconButton
                  size="small"
                  color="error"
                  aria-label={t('common:actions.delete', 'Delete')}
                  onClick={(e) => {
                    e.stopPropagation();
                    handleDeleteClick(params.row.code);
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
    [can, handleDeleteClick, handleEditClick, t],
  );

  // An empty list shows what is missing and why it is useful, in place of an empty grid.
  const isEmpty = !isLoading && !error && rows.length === 0;

  // The page hides its own create action while the empty notice offers it.
  useEffect(() => {
    onEmptyChange?.(isEmpty);
  }, [isEmpty, onEmptyChange]);

  if (error) {
    return (
      <QueryErrorNotice
        error={error}
        t={t}
        title={t('listing.error', 'Failed to load languages')}
        onRetry={() => void refetch()}
      />
    );
  }

  return (
    <>
      {isEmpty ? (
        <EmptyListNotice
          action={emptyAction}
          title={t('listing.empty.title', 'No languages yet')}
          description={t(
            'listing.empty.description',
            'Add a language to translate the text users see on sign-in and registration screens.',
          )}
        />
      ) : (
        <ListingTable.Provider variant="data-grid-card" loading={isLoading}>
          <ListingTable.Container disablePaper>
            <ListingTable.DataGrid
              rows={rows}
              columns={columns}
              getRowId={(row): string => (row as {id: string; code: string}).id}
              onRowClick={(params) => {
                handleEditClick((params.row as {id: string; code: string}).code);
              }}
              initialState={{
                pagination: {
                  paginationModel: {pageSize: 10},
                },
              }}
              pageSizeOptions={[5, 10, 25]}
              rowHeight={56}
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

      <TranslationDeleteDialog open={deleteDialogOpen} language={selectedLanguage} onClose={handleDeleteDialogClose} />
    </>
  );
}
