// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {
  Box,
  Button,
  FormControl,
  FormHelperText,
  FormLabel,
  IconButton,
  InputAdornment,
  Stack,
  TextField,
  Typography,
} from '@wso2/oxygen-ui';
import {Eye, EyeOff, Plus, RotateCcw, Trash2} from '@wso2/oxygen-ui-icons-react';
import {type JSX, type ReactNode, useEffect, useRef, useState} from 'react';
import {useTranslation} from 'react-i18next';
import {
  decodeKeyValuePairs,
  encodeKeyValuePairs,
  sanitizeKeyValuePart,
  type KeyValueFormat,
  type KeyValuePair,
} from './keyValuePairs';
import {MASKED_SECRET} from '../ServiceAuthenticationMethods/outboundAuthentication';

interface KeyedPair extends KeyValuePair {
  /** Stable React key, so editing one row never remounts the others. */
  key: number;
  /** Mask value returned by the API while a stored credential is being replaced. */
  storedValue?: string;
  /** Original stored header name, restored when replacement is cancelled. */
  storedName?: string;
  /** Whether the stored name and value are being replaced. */
  replacing?: boolean;
}

/** A problem with one pair, shown on the part it is about. */
export interface KeyValueRowError {
  part: 'name' | 'value';
  message: string;
}

export interface KeyValuePairsFieldProps {
  id: string;
  label?: string;
  /** Form value holding the rows, in `format`. */
  value: string;
  format?: KeyValueFormat;
  onChange: (value: string) => void;
  error?: string;
  /**
   * Problems of the pairs in the value, in order. When any is given, it is shown on its row instead
   * of `error` being shown on every row.
   */
  rowErrors?: (KeyValueRowError | undefined)[];
  hint?: ReactNode;
  /** Masks value inputs and adds a per-row visibility toggle. */
  maskValues?: boolean;
  namePlaceholder?: string;
  addLabel: string;
  hasStoredValues?: boolean;
  /** Shows the pairs without letting them be edited. */
  disabled?: boolean;
}

interface RowsState {
  rows: KeyedPair[];
  /** Highest key handed out so far, carried in state so new rows never reuse one. */
  seq: number;
  /** Wire value these rows were built from, so a change made outside re-derives them. */
  synced: string;
}

/** Width of the row actions, kept the same on every row so the inputs line up. */
const ACTIONS_WIDTH = 136;

/** Rows for the given wire value, always keeping one blank row to type into. */
function buildRows(raw: string, format: KeyValueFormat, fromSeq: number): RowsState {
  const parsed: KeyValuePair[] = decodeKeyValuePairs(raw, format);
  const pairs: KeyValuePair[] = parsed.length > 0 ? parsed : [{name: '', value: ''}];
  return {
    rows: pairs.map((pair, index) => ({
      key: fromSeq + index + 1,
      name: pair.name,
      value: pair.value,
      storedValue: pair.value === MASKED_SECRET ? MASKED_SECRET : undefined,
      storedName: pair.value === MASKED_SECRET ? pair.name : undefined,
    })),
    seq: fromSeq + pairs.length,
    synced: raw,
  };
}

/**
 * Row-per-pair editor for a key-value field held as one form value in `format`. Rows are local
 * state (a row being typed has no name yet, so it cannot round-trip through the serialized value),
 * synced back out on every edit and re-derived when the value changes from outside, e.g. a reset.
 */
export default function KeyValuePairsField({
  id,
  label = undefined,
  value,
  format = 'string',
  onChange,
  error = undefined,
  rowErrors = [],
  hint = undefined,
  maskValues = false,
  namePlaceholder = undefined,
  addLabel,
  hasStoredValues = false,
  disabled = false,
}: KeyValuePairsFieldProps): JSX.Element {
  const {t} = useTranslation('common');

  const [state, setState] = useState<RowsState>(() => buildRows(value, format, 0));
  const [visibleValueKeys, setVisibleValueKeys] = useState<Set<number>>(() => new Set());
  // The element to focus once a row's Update or Cancel has rendered, so focus is not lost.
  const pendingFocusId = useRef<string | null>(null);

  useEffect(() => {
    if (pendingFocusId.current) {
      document.getElementById(pendingFocusId.current)?.focus();
      pendingFocusId.current = null;
    }
  });

  // Re-derive when the value changes from outside the editor, e.g. the detail page's Reset. Rows
  // cannot simply be computed from the value on every render: a row being typed has no name yet,
  // so it would not survive the round trip through the serialized form.
  if (value !== state.synced) {
    setState(buildRows(value, format, state.seq));
  }

  const {rows} = state;

  const commit = (next: KeyedPair[], seq: number): void => {
    const included = next
      .filter((row) => row.replacing === true || row.name.trim() !== '' || row.value.trim() !== '')
      .map((row): KeyValuePair => {
        if (row.storedValue !== undefined && !row.replacing) {
          return {name: row.storedName ?? row.name, value: row.storedValue};
        }
        return {name: row.name.trim(), value: row.value.trim()};
      });
    const serialized: string =
      format === 'pairs'
        ? encodeKeyValuePairs(included, 'pairs')
        : included.map((row) => `${row.name}: ${row.value}`).join(', ');
    setState({rows: next, seq, synced: serialized});
    onChange(serialized);
  };

  const updateRow = (key: number, part: 'name' | 'value', text: string): void => {
    const next: KeyedPair[] = rows.map((row) => {
      if (row.key !== key) return row;
      // A stored row edited while it cannot be kept is replaced, so its masked value is dropped.
      const editable: KeyedPair =
        row.storedValue !== undefined && !row.replacing ? {...row, value: '', replacing: true} : row;
      return {...editable, [part]: sanitizeKeyValuePart(text, part, format)};
    });
    commit(next, state.seq);
  };

  const removeRow = (key: number): void => {
    const remaining: KeyedPair[] = rows.filter((row) => row.key !== key);
    if (remaining.length > 0) {
      commit(remaining, state.seq);
      return;
    }
    commit([{key: state.seq + 1, name: '', value: ''}], state.seq + 1);
  };

  const replaceRow = (key: number, valueId: string): void => {
    pendingFocusId.current = valueId;
    const next: KeyedPair[] = rows.map((row) => (row.key === key ? {...row, replacing: true, value: ''} : row));
    commit(next, state.seq);
  };

  const cancelReplacingRow = (key: number, updateId: string): void => {
    pendingFocusId.current = updateId;
    const next: KeyedPair[] = rows.map((row) =>
      row.key === key
        ? {...row, name: row.storedName ?? row.name, value: row.storedValue ?? '', replacing: false}
        : row,
    );
    commit(next, state.seq);
  };

  // Adding a blank row does not change the serialized value, so the parent is not notified.
  const addRow = (): void =>
    setState((prev) => ({...prev, rows: [...prev.rows, {key: prev.seq + 1, name: '', value: ''}], seq: prev.seq + 1}));

  const toggleValueVisibility = (key: number): void => {
    setVisibleValueKeys((previous) => {
      const next = new Set(previous);
      if (next.has(key)) {
        next.delete(key);
      } else {
        next.add(key);
      }
      return next;
    });
  };

  const lastRowIsEmpty: boolean =
    rows.length > 0 && rows[rows.length - 1].name.trim() === '' && rows[rows.length - 1].value.trim() === '';

  // Row errors follow the pairs of the value, which leave out blank rows, as commit does.
  const errorOfRow: (KeyValueRowError | undefined)[] = [];
  let pairIndex = 0;
  for (const row of rows) {
    if (row.replacing !== true && row.name.trim() === '' && row.value.trim() === '') {
      errorOfRow.push(undefined);
    } else {
      errorOfRow.push(rowErrors[pairIndex]);
      pairIndex += 1;
    }
  }
  const showsRowErrors: boolean = errorOfRow.some(Boolean);
  const helperText: ReactNode = showsRowErrors ? hint : (error ?? hint);

  return (
    <FormControl fullWidth error={Boolean(error)}>
      {label && <FormLabel htmlFor={`${id}-name-1`}>{label}</FormLabel>}
      <Stack direction="column" spacing={1.5} sx={label ? {mt: 1} : undefined} data-testid={`${id}-rows`}>
        <Stack direction="row" spacing={1.5}>
          <Typography variant="caption" sx={{color: 'text.secondary', fontWeight: 600, flex: 1}}>
            {t('keyValuePairsField.name', 'Name')}
          </Typography>
          <Typography variant="caption" sx={{color: 'text.secondary', fontWeight: 600, flex: 1}}>
            {t('keyValuePairsField.value', 'Value')}
          </Typography>
          <Box sx={{width: ACTIONS_WIDTH, flexShrink: 0}} />
        </Stack>

        {rows.map((row, index) => {
          const isOnlyEmptyRow: boolean = rows.length === 1 && row.name === '' && row.value === '';
          const valueVisible: boolean = visibleValueKeys.has(row.key);
          const isStoredRow: boolean = hasStoredValues && row.storedValue !== undefined;
          const isStoredValueLocked: boolean = isStoredRow && !row.replacing;
          const rowError: KeyValueRowError | undefined = errorOfRow[index];
          const nameError: boolean = showsRowErrors ? rowError?.part === 'name' : Boolean(error);
          const valueError: boolean = showsRowErrors ? rowError?.part === 'value' : Boolean(error);
          const valueId = `${id}-value-${index + 1}`;
          const updateId = `${id}-update-${index + 1}`;
          let displayedValue: string = row.value;
          if (isStoredValueLocked) displayedValue = '••••••••••••••••';
          // A stored value that cannot be kept is entered again, starting empty.
          else if (row.storedValue !== undefined && !row.replacing) displayedValue = '';
          return (
            <Box key={row.key}>
              <Stack direction="row" spacing={1.5} sx={{alignItems: 'center'}}>
                <TextField
                  fullWidth
                  id={`${id}-name-${index + 1}`}
                  value={row.name}
                  placeholder={namePlaceholder}
                  disabled={disabled || isStoredValueLocked}
                  onChange={(e) => updateRow(row.key, 'name', e.target.value)}
                  error={nameError}
                  slotProps={{input: {'aria-label': t('keyValuePairsField.name', 'Name')}}}
                />
                <TextField
                  fullWidth
                  id={valueId}
                  type={maskValues && !valueVisible ? 'password' : 'text'}
                  value={displayedValue}
                  disabled={disabled || isStoredValueLocked}
                  onChange={(e) => updateRow(row.key, 'value', e.target.value)}
                  error={valueError}
                  slotProps={{
                    input: {
                      'aria-label': t('keyValuePairsField.value', 'Value'),
                      endAdornment:
                        maskValues && !isStoredValueLocked ? (
                          <InputAdornment position="end">
                            <IconButton
                              onClick={() => toggleValueVisibility(row.key)}
                              edge="end"
                              size="small"
                              aria-label={
                                valueVisible
                                  ? t('keyValuePairsField.hideValue', 'Hide value')
                                  : t('keyValuePairsField.showValue', 'Show value')
                              }
                            >
                              {valueVisible ? <EyeOff size={16} /> : <Eye size={16} />}
                            </IconButton>
                          </InputAdornment>
                        ) : undefined,
                    },
                  }}
                />
                <Stack
                  direction="row"
                  spacing={0.5}
                  sx={{width: ACTIONS_WIDTH, flexShrink: 0, justifyContent: 'flex-end'}}
                >
                  {!disabled && isStoredRow && !row.replacing && (
                    <Button
                      id={updateId}
                      variant="outlined"
                      size="small"
                      startIcon={<RotateCcw size={16} />}
                      onClick={() => replaceRow(row.key, valueId)}
                      data-testid={`${id}-update-${index + 1}`}
                    >
                      {t('keyValuePairsField.update', 'Update')}
                    </Button>
                  )}
                  {!disabled && isStoredRow && row.replacing && (
                    <Button
                      variant="text"
                      size="small"
                      onClick={() => cancelReplacingRow(row.key, updateId)}
                      data-testid={`${id}-cancel-${index + 1}`}
                    >
                      {t('keyValuePairsField.cancel', 'Cancel')}
                    </Button>
                  )}
                  {!disabled && !isOnlyEmptyRow && (
                    <IconButton
                      onClick={() => removeRow(row.key)}
                      aria-label={t('keyValuePairsField.remove', 'Remove')}
                      data-testid={`${id}-remove-${index + 1}`}
                    >
                      <Trash2 size={16} />
                    </IconButton>
                  )}
                </Stack>
              </Stack>
              {rowError && (
                <FormHelperText error data-testid={`${id}-error-${index + 1}`}>
                  {rowError.message}
                </FormHelperText>
              )}
            </Box>
          );
        })}

        {!disabled && (
          <Box>
            <Button
              variant="text"
              size="small"
              startIcon={<Plus size={16} />}
              onClick={addRow}
              disabled={lastRowIsEmpty}
              data-testid={`${id}-add`}
            >
              {addLabel}
            </Button>
          </Box>
        )}

        {helperText && <FormHelperText error={!showsRowErrors && Boolean(error)}>{helperText}</FormHelperText>}
      </Stack>
    </FormControl>
  );
}
