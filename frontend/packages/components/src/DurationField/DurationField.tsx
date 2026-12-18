// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {Box, FormHelperText, MenuItem, Stack, TextField} from '@wso2/oxygen-ui';
import {useId, useState, type JSX} from 'react';
import {useTranslation} from 'react-i18next';
import {toDurationParts, toSeconds, type DurationParts, type DurationUnit} from './duration';

interface DurationDraft {
  unit: DurationUnit;
  text: string;
}

function toDraft(seconds: number, emptyUnit: DurationUnit): DurationDraft {
  const parts: DurationParts = toDurationParts(seconds);
  return parts.value === 0 ? {unit: emptyUnit, text: ''} : {unit: parts.unit, text: String(parts.value)};
}

/** The typed number when it is a positive whole number, otherwise undefined. */
function parseWhole(text: string): number | undefined {
  const value = Number(text);
  return text.trim() !== '' && Number.isInteger(value) && value > 0 ? value : undefined;
}

/**
 * Props for {@link DurationField}.
 *
 * @public
 */
export interface DurationFieldProps {
  /** Field label. */
  label: string;
  /** Id of the first control, the number input or, when it is hidden, the unit list, for a label's `htmlFor`. */
  id?: string;
  /** The stored value, in seconds. */
  seconds: number;
  /** Called with the new value in seconds. */
  onChange: (seconds: number) => void;
  /** Helper text shown below the field. */
  helperText?: string;
  /**
   * Blocking message shown instead of the helper text. While the box is empty or not a positive whole
   * number, a message saying so is shown unless this is given.
   */
  error?: string;
  /** Whether the field is editable. */
  disabled?: boolean;
  /**
   * When given, the unit list gains an entry meaning zero, labelled with this text. Zero is a real
   * value in this configuration rather than an absent one, and it means different things per field,
   * so the caller names it.
   */
  zeroLabel?: string;
  /**
   * Test id for the number input. The unit select takes the same id with a `-unit` suffix, because
   * a screen can hold several of these fields and "the unit dropdown" is otherwise ambiguous.
   */
  testId?: string;
  /**
   * Renders without visible labels, for a field that sits inside a sentence. Both controls still carry
   * their names as `aria-label`, so neither is unnamed.
   */
  inline?: boolean;
  /** Ids of elements that describe the field, such as its hint. Both controls are described by them. */
  describedBy?: string;
  /**
   * Whether seconds are offered as a unit. Without them, a stored value that is not whole minutes
   * still shows in seconds, so it is never rewritten.
   */
  allowSeconds?: boolean;
}

/**
 * A duration entered as a number and a unit, stored as seconds. The typed text and unit are kept
 * locally and re-derived (largest exact unit) only when `seconds` changes from outside, such as on
 * load or reset. Only a positive whole number is emitted; an empty or invalid box shows an error and
 * keeps the last valid value, which it shows again on blur.
 *
 * @param props - The field's value and labels
 * @returns The rendered field
 *
 * @public
 */
export default function DurationField({
  label,
  id = undefined,
  seconds,
  onChange,
  helperText = undefined,
  error = undefined,
  disabled = false,
  zeroLabel = undefined,
  testId = undefined,
  inline = false,
  describedBy = undefined,
  allowSeconds = true,
}: DurationFieldProps): JSX.Element {
  const {t} = useTranslation();
  const emptyUnit: DurationUnit = allowSeconds ? 'seconds' : 'minutes';
  const [draft, setDraft] = useState<DurationDraft>(() => toDraft(seconds, emptyUnit));
  const [lastSeconds, setLastSeconds] = useState<number>(seconds);
  const errorId: string = useId();
  const isZero: boolean = zeroLabel !== undefined && seconds === 0;

  // A value of zero has no unit of its own, so the unit shown is kept beside the emptied box.
  const resync = (next: number): DurationDraft => (next > 0 ? toDraft(next, emptyUnit) : {unit: draft.unit, text: ''});

  if (seconds !== lastSeconds) {
    setLastSeconds(seconds);
    setDraft(resync(seconds));
  }

  const emit = (next: number): void => {
    setLastSeconds(next);
    onChange(next);
  };

  // The unit reads with the number beside it, so "1 Minute" rather than "1 Minutes".
  const one: boolean = !isZero && parseWhole(draft.text) === 1;
  const unitOptions: {value: string; label: string}[] = [
    {
      value: 'minutes',
      label: one ? t('common:units.minute', 'Minute') : t('common:units.minutes', 'Minutes'),
    },
    {
      value: 'hours',
      label: one ? t('common:units.hour', 'Hour') : t('common:units.hours', 'Hours'),
    },
    {
      value: 'days',
      label: one ? t('common:units.day', 'Day') : t('common:units.days', 'Days'),
    },
  ];
  if (allowSeconds || draft.unit === 'seconds') {
    unitOptions.push({
      value: 'seconds',
      label: one ? t('common:units.second', 'Second') : t('common:units.seconds', 'Seconds'),
    });
  }
  if (zeroLabel !== undefined) {
    unitOptions.push({value: 'zero', label: zeroLabel});
  }

  const handleUnitChange = (next: string): void => {
    if (next === 'zero') {
      emit(0);
      return;
    }
    // Keep the number shown and re-scale it, so 15 minutes becomes 15 hours.
    const unit = next as DurationUnit;
    const value: number = (isZero ? undefined : parseWhole(draft.text)) ?? 1;
    setDraft({unit, text: String(value)});
    emit(toSeconds(value, unit));
  };

  // An empty or invalid box shows the stored value again once focus leaves.
  const handleBlur = (): void => {
    if (parseWhole(draft.text) === undefined) {
      setDraft(resync(seconds));
    }
  };

  // Zero is a deliberate setting, so clearing the box never emits it.
  const handleNumberChange = (raw: string): void => {
    setDraft({...draft, text: raw});
    const value: number | undefined = parseWhole(raw);
    if (value !== undefined) {
      emit(toSeconds(value, draft.unit));
    }
  };

  // A box emptied by a value of zero from outside, such as a reset, is not the user's input.
  const emptiedFromOutside: boolean = seconds === 0 && draft.text === '';
  const invalid: boolean = !isZero && !emptiedFromOutside && parseWhole(draft.text) === undefined;
  const shownError: string | undefined =
    error ?? (invalid ? t('common:duration.invalid', 'Enter a whole number of 1 or more.') : undefined);
  const unitLabel: string = t('common:units.label', 'Unit');
  // With the number box hidden, the select carries the field's label and error.
  const selectLabel: string = isZero ? label : unitLabel;
  let selectHelperText: string | undefined;
  if (isZero && !inline) {
    selectHelperText = shownError ?? helperText;
  } else if (!inline) {
    selectHelperText = ' ';
  }

  // Inline, the message runs beneath both controls rather than squeezed under the narrow number box.
  const inlineError: string | undefined = inline ? shownError : undefined;
  const descriptions: string | undefined =
    [describedBy, inlineError ? errorId : undefined].filter(Boolean).join(' ') || undefined;

  return (
    <Box sx={{flexShrink: 0}}>
      <Stack direction="row" spacing={1} useFlexGap sx={{alignItems: 'flex-start', flexWrap: 'wrap'}}>
        {!isZero && (
          <TextField
            id={id}
            label={inline ? undefined : label}
            type="number"
            size="small"
            value={draft.text}
            disabled={disabled}
            error={Boolean(shownError)}
            helperText={inline ? undefined : (shownError ?? helperText)}
            slotProps={{
              // Set only when there is one, or it would take the place of the helper text's id.
              htmlInput: {
                min: 1,
                'aria-label': label,
                ...(descriptions ? {'aria-describedby': descriptions} : {}),
                'data-testid': testId,
              },
            }}
            onChange={(event) => handleNumberChange(event.target.value)}
            onBlur={handleBlur}
            sx={{width: inline ? 96 : 140, '& .MuiInputBase-root': {height: 40}}}
          />
        )}
        <TextField
          select
          id={isZero ? id : undefined}
          label={inline ? undefined : selectLabel}
          data-testid={testId === undefined ? undefined : `${testId}-unit`}
          size="small"
          value={isZero ? 'zero' : draft.unit}
          disabled={disabled}
          helperText={selectHelperText}
          error={isZero && Boolean(shownError)}
          onChange={(event) => handleUnitChange(event.target.value)}
          slotProps={{
            htmlInput: {'aria-label': selectLabel, ...(descriptions ? {'aria-describedby': descriptions} : {})},
          }}
          sx={{minWidth: isZero ? 220 : 140, '& .MuiInputBase-root': {height: 40}}}
        >
          {unitOptions.map((option) => (
            <MenuItem key={option.value} value={option.value}>
              {option.label}
            </MenuItem>
          ))}
        </TextField>
      </Stack>
      {inlineError && (
        <FormHelperText id={errorId} error>
          {inlineError}
        </FormHelperText>
      )}
    </Box>
  );
}
