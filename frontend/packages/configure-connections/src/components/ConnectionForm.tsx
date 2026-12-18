// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {KeyValuePairsField, MaskedSecretField} from '@thunderid/components';
import {useConfig} from '@thunderid/contexts';
import {
  Alert,
  Box,
  Collapse,
  Divider,
  FormControl,
  FormControlLabel,
  FormHelperText,
  FormLabel,
  MenuItem,
  Select,
  Stack,
  Switch,
  TextField,
  Typography,
} from '@wso2/oxygen-ui';
import {type JSX, type ReactNode, useMemo, useState} from 'react';
import {Trans, useTranslation} from 'react-i18next';
import AuthenticationSection from './AuthenticationSection';
import ReadOnlyCopyField from './ReadOnlyCopyField';
import TrustedCertificatesField from './TrustedCertificatesField';
import useConnectionMeta from '../api/useConnectionMeta';
import {fieldsForMode, type ConnectionFieldDef, type ConnectionFieldOption} from '../config/connectionFormFields';
import type {ConnectionType, OutboundAuthMethod} from '../models/connection';
import {decodeCertificates, type ConnectionFormValues, validateConnectionForm} from '../utils/connectionFormMapping';

const NO_EXCLUDED_FIELD_NAMES: ReadonlySet<string> = new Set();

interface ConnectionFormProps {
  type: ConnectionType;
  mode: 'create' | 'edit';
  /** Full field values to display (baseline merged with any edits). */
  values: ConnectionFormValues;
  /** Whether the user has chosen to replace the stored secret. */
  secretReplacing: boolean;
  /** True when editing a connection whose secret is already stored. */
  hasStoredSecret: boolean;
  vendorDisplayName: string;
  /** External error to show on the name field (e.g. duplicate-name 409). */
  nameError?: string | null;
  /** Render the connection-name field (custom connections only; branded names are fixed). */
  showNameField?: boolean;
  excludeFieldNames?: ReadonlySet<string>;
  /** Render the authentication section inline. Off when the caller renders it separately. */
  showAuthentication?: boolean;
  onFieldChange: (name: string, value: string) => void;
  onSecretReplacingChange: (replacing: boolean) => void;
}

export default function ConnectionForm({
  type,
  mode,
  values,
  secretReplacing,
  hasStoredSecret,
  vendorDisplayName,
  nameError = null,
  showNameField = true,
  excludeFieldNames = NO_EXCLUDED_FIELD_NAMES,
  showAuthentication = true,
  onFieldChange,
  onSecretReplacingChange,
}: ConnectionFormProps): JSX.Element {
  const {t} = useTranslation('connections');
  const {config} = useConfig();
  const productName: string = config.brand.product_name;
  const fields: ConnectionFieldDef[] = useMemo(
    () =>
      fieldsForMode(type, mode).filter(
        (field) => (showNameField || field.name !== 'name') && !excludeFieldNames?.has(field.name),
      ),
    [excludeFieldNames, mode, showNameField, type],
  );
  // Authentication methods are fetched rather than hardcoded, so a method added server-side
  // reaches the form without a console change.
  const {data: connectionMeta, isError: isConnectionMetaError} = useConnectionMeta(type);
  const authenticationMethods: OutboundAuthMethod[] = connectionMeta?.authentication.methods ?? [];

  const [touched, setTouched] = useState<Record<string, boolean>>({});

  const errors: Record<string, string> = useMemo(
    () => validateConnectionForm(values, fields, mode),
    [values, fields, mode],
  );

  const setField = (name: string, value: string): void => {
    onFieldChange(name, value);
  };

  // Applies the chosen option's field defaults on create, keeping any value the user customised.
  const setSelectField = (field: ConnectionFieldDef, value: string): void => {
    setField(field.name, value);
    if (mode !== 'create') {
      return;
    }
    const options: ConnectionFieldOption[] = field.options ?? [];
    const chosen: ConnectionFieldOption | undefined = options.find((option) => option.value === value);
    Object.entries(chosen?.fieldDefaults ?? {}).forEach(([name, defaultValue]) => {
      const current: string = values[name] ?? '';
      const isDefault: boolean = options.some((option) => option.fieldDefaults?.[name] === current);
      if (current === '' || isDefault) {
        setField(name, defaultValue);
      }
    });
  };

  const fieldError = (field: ConnectionFieldDef): string | undefined => {
    if (field.name === 'name' && nameError) {
      return nameError;
    }
    // An untouched empty field has nothing to correct yet, so it never shows a "required" error early,
    // unless filling another field made it required.
    const showImmediately =
      Boolean(field.showErrorImmediately && values[field.name]?.trim()) ||
      Boolean(field.requiredWhenFilled && values[field.requiredWhenFilled]?.trim());
    if ((showImmediately || touched[field.name]) && errors[field.name]) {
      return t(errors[field.name]);
    }
    return undefined;
  };

  const isRequiredNow = (field: ConnectionFieldDef): boolean => {
    const requiredWhen: string | undefined = field.requiredWhen;
    return (
      Boolean(field.required) ||
      (requiredWhen !== undefined && values[requiredWhen] === 'true') ||
      (field.requiredWhenValue?.field !== undefined &&
        values[field.requiredWhenValue.field] === field.requiredWhenValue.value) ||
      (field.requiredWhenFilled !== undefined && (values[field.requiredWhenFilled] ?? '').trim() !== '')
    );
  };

  // Render a hint, resolving inline <code> markup in the translation to a styled code element.
  const renderHint = (hintKey: string): ReactNode => (
    <Trans
      t={t}
      i18nKey={hintKey}
      values={{productName}}
      components={{
        code: (
          <Box
            component="code"
            sx={{
              fontFamily: 'monospace',
              fontSize: '0.85em',
              color: 'primary.main',
              bgcolor: 'action.selected',
              borderRadius: 0.5,
              px: 0.5,
            }}
          />
        ),
      }}
    />
  );

  return (
    <Stack direction="column" spacing={3} data-testid="connection-form">
      {fields.map((field) => {
        const label: string = t(field.labelKey);
        const visible: boolean = !field.revealedBy || values[field.revealedBy] === 'true';

        let fieldContent: ReactNode;

        if (field.kind === 'switch') {
          fieldContent = (
            <Box>
              <FormControlLabel
                control={
                  <Switch
                    checked={values[field.name] === 'true'}
                    onChange={(e) => setField(field.name, e.target.checked ? 'true' : 'false')}
                    slotProps={{input: {'aria-label': label, role: 'switch'}}}
                  />
                }
                label={<Typography variant="subtitle2">{label}</Typography>}
              />
              {field.hintKey && (
                <Typography variant="caption" sx={{color: 'text.secondary', display: 'block', ml: '52px'}}>
                  {t(field.hintKey, {productName})}
                </Typography>
              )}
            </Box>
          );
        } else if (field.kind === 'secret') {
          fieldContent = (
            <MaskedSecretField
              id={`connection-field-${field.name}`}
              label={label}
              value={values[field.name] ?? ''}
              onChange={(value) => setField(field.name, value)}
              hasStoredSecret={hasStoredSecret}
              replacing={secretReplacing}
              onReplacingChange={onSecretReplacingChange}
              required={mode === 'create' && field.required}
              error={fieldError(field)}
              hint={field.hintKey ? t(field.hintKey, {productName}) : undefined}
            />
          );
        } else if (field.kind === 'key-value') {
          fieldContent = (
            <KeyValuePairsField
              id={`connection-field-${field.name}`}
              label={label}
              value={values[field.name] ?? ''}
              format={field.keyValueFormat}
              onChange={(next) => setField(field.name, next)}
              hint={field.hintKey ? renderHint(field.hintKey) : undefined}
              namePlaceholder={field.placeholder}
              addLabel={field.addLabelKey ? t(field.addLabelKey) : t('form.keyValue.add')}
              hasStoredValues={mode === 'edit' && hasStoredSecret && field.name !== 'smsHttpHeaders'}
              error={errors[field.name] ? t(errors[field.name]) : undefined}
            />
          );
        } else if (field.kind === 'certificates') {
          // An empty list has nothing to correct yet, so the count error waits for the first row.
          const listed: boolean = decodeCertificates(values[field.name] ?? '').length > 0;
          fieldContent = (
            <TrustedCertificatesField
              id={`connection-field-${field.name}`}
              label={label}
              value={values[field.name] ?? ''}
              hint={field.hintKey ? t(field.hintKey) : undefined}
              error={listed && errors[field.name] ? t(errors[field.name]) : undefined}
              onChange={(next) => setField(field.name, next)}
            />
          );
        } else if (field.kind === 'select') {
          // A select can only hold one of its own choices, so an error on it is always a
          // consequence of another control. It shows as soon as that control changes rather than
          // on blur, which a select never receives.
          const error: string | undefined = errors[field.name] ? t(errors[field.name]) : undefined;
          fieldContent = (
            <FormControl fullWidth required={isRequiredNow(field)} error={Boolean(error)}>
              <FormLabel htmlFor={`connection-field-${field.name}`}>{label}</FormLabel>
              <Select
                id={`connection-field-${field.name}`}
                value={values[field.name] ?? ''}
                onChange={(e) => setSelectField(field, e.target.value)}
                data-testid={`connection-field-select-${field.name}`}
              >
                {(field.options ?? []).map((option) => (
                  <MenuItem key={option.value} value={option.value}>
                    {option.label}
                  </MenuItem>
                ))}
              </Select>
              {error ? (
                <FormHelperText>{error}</FormHelperText>
              ) : (
                field.hintKey && <FormHelperText>{t(field.hintKey, {productName})}</FormHelperText>
              )}
            </FormControl>
          );
        } else if (field.kind === 'readonly-copy') {
          fieldContent = (
            <ReadOnlyCopyField
              id={`connection-field-${field.name}`}
              label={label}
              value={values[field.name] ?? ''}
              helperText={
                field.name === 'redirectUri'
                  ? t('form.fields.redirectUri.help', {vendor: vendorDisplayName})
                  : undefined
              }
            />
          );
        } else {
          const error: string | undefined = fieldError(field);
          const required: boolean = isRequiredNow(field);
          fieldContent = (
            <TextField
              labelPlacement="top"
              label={label}
              required={required}
              disabled={mode === 'edit' && field.immutable}
              id={`connection-field-${field.name}`}
              fullWidth
              type={field.kind === 'number' ? 'number' : undefined}
              value={values[field.name] ?? ''}
              placeholder={field.placeholder}
              error={Boolean(error)}
              helperText={error ?? (field.hintKey ? renderHint(field.hintKey) : undefined)}
              onChange={(e) => setField(field.name, e.target.value)}
              onBlur={() => setTouched((prev) => ({...prev, [field.name]: true}))}
            />
          );
        }

        return (
          <Box key={field.name}>
            {field.section && (
              <Box>
                <Divider sx={{mt: 3, mb: 2}} />
                <Typography variant="subtitle2" component="h3">
                  {t(field.section)}
                </Typography>
              </Box>
            )}
            {field.revealedBy ? (
              <Collapse in={visible} timeout="auto" unmountOnExit>
                <Box sx={{mt: 3}}>{fieldContent}</Box>
              </Collapse>
            ) : (
              fieldContent
            )}
          </Box>
        );
      })}

      {showAuthentication && isConnectionMetaError && (
        <Alert severity="error">{t('form.authentication.loadError')}</Alert>
      )}
      {showAuthentication && !isConnectionMetaError && (
        <AuthenticationSection
          methods={authenticationMethods}
          values={values}
          mode={mode}
          secretReplacing={secretReplacing}
          hasStoredSecret={hasStoredSecret}
          onFieldChange={onFieldChange}
          onSecretReplacingChange={onSecretReplacingChange}
        />
      )}
    </Stack>
  );
}
