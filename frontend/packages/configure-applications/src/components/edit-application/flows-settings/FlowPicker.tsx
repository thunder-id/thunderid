// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import type {BasicFlowDefinition} from '@thunderid/configure-flows';
import {Autocomplete, Box, CircularProgress, TextField, Typography} from '@wso2/oxygen-ui';
import {useTranslation} from 'react-i18next';

/**
 * Props for the {@link FlowPicker} component.
 */
interface FlowPickerProps {
  /**
   * The flows to choose from
   */
  flows: BasicFlowDefinition[];
  /**
   * The currently selected flow, if any
   */
  selectedFlow?: BasicFlowDefinition;
  /**
   * Callback invoked with the chosen flow's id, or an empty string when the selection is cleared
   */
  onChange: (flowId: string) => void;
  /**
   * Accessible name of the input
   */
  label: string;
  placeholder: string;
  helperText: string;
  isLoading?: boolean;
  disabled?: boolean;
}

/**
 * Autocomplete used by the flow sections of an application or agent to pick one flow by name.
 *
 * @param props - Component props
 * @returns A flow selector that shows each flow's name and handle
 */
export default function FlowPicker({
  flows,
  selectedFlow = undefined,
  onChange,
  label,
  placeholder,
  helperText,
  isLoading = false,
  disabled = false,
}: FlowPickerProps) {
  const {t} = useTranslation();

  return (
    <Autocomplete
      fullWidth
      options={flows}
      getOptionLabel={(option) => (typeof option === 'string' ? option : option.name)}
      value={selectedFlow ?? null}
      onChange={(_event, newValue) => onChange(newValue?.id ?? '')}
      loading={isLoading}
      disabled={disabled}
      renderInput={(params) => (
        <TextField
          {...params}
          placeholder={placeholder}
          helperText={helperText}
          slotProps={{
            ...params.slotProps,

            htmlInput: {...params.slotProps.htmlInput, 'aria-label': label},
            input: {
              ...params.slotProps.input,
              endAdornment: (
                <>
                  {isLoading ? (
                    <CircularProgress color="inherit" size={20} aria-label={t('common:status.loading', 'Loading...')} />
                  ) : null}
                  {params.slotProps.input.endAdornment}
                </>
              ),
            },
          }}
        />
      )}
      renderOption={(props, option) => (
        <li {...props} key={option.id}>
          <Box>
            <Typography variant="body1">{option.name}</Typography>
            <Typography variant="caption" sx={{color: 'text.secondary'}}>
              {option.handle}
            </Typography>
          </Box>
        </li>
      )}
    />
  );
}
