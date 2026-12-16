// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {Box, Button, FormHelperText, IconButton, Paper, Stack, TextField, Tooltip, Typography} from '@wso2/oxygen-ui';
import {Plus, Trash2} from '@wso2/oxygen-ui-icons-react';
import {type JSX} from 'react';
import {useTranslation} from 'react-i18next';
import {
  emptyClaimRow,
  emptyClaimTranslationRow,
  type ClaimDisplayErrors,
  type ClaimNameError,
  type ClaimRow,
  type ClaimTranslationRow,
} from '../models/credential-claims';
import {displayErrorText} from '../models/credential-display';

export interface ClaimsEditorProps {
  claims: ClaimRow[];
  onChange: (claims: ClaimRow[]) => void;
  /** Invalid claim names keyed by row id, as returned by findClaimNameErrors. */
  nameErrors?: Record<string, ClaimNameError>;
  /** Invalid display names and translations, as returned by findClaimDisplayErrors. */
  displayErrors?: ClaimDisplayErrors;
}

const NO_DISPLAY_ERRORS: ClaimDisplayErrors = {displayNames: {}, translations: {}, tooMany: {}};

/**
 * Per-claim editor for a credential configuration: one row per disclosed claim,
 * with the attribute name (the user-profile lookup key), a wallet display name,
 * and the display name's translations into further languages.
 */
export default function ClaimsEditor({
  claims,
  onChange,
  nameErrors = {},
  displayErrors = NO_DISPLAY_ERRORS,
}: ClaimsEditorProps): JSX.Element {
  const {t} = useTranslation('verifiable-credentials');

  const update = (id: string, patch: Partial<ClaimRow>): void =>
    onChange(claims.map((c) => (c.id === id ? {...c, ...patch} : c)));
  const add = (): void => onChange([...claims, emptyClaimRow()]);
  const remove = (id: string): void => onChange(claims.filter((c) => c.id !== id));
  const updateTranslation = (claim: ClaimRow, id: string, patch: Partial<ClaimTranslationRow>): void =>
    update(claim.id, {translations: claim.translations.map((tr) => (tr.id === id ? {...tr, ...patch} : tr))});
  const addTranslation = (claim: ClaimRow): void =>
    update(claim.id, {translations: [...claim.translations, emptyClaimTranslationRow()]});
  const removeTranslation = (claim: ClaimRow, id: string): void =>
    update(claim.id, {translations: claim.translations.filter((tr) => tr.id !== id)});

  return (
    <Stack spacing={2}>
      {claims.length === 0 && (
        <Typography variant="body2" sx={{color: 'text.secondary'}}>
          {t('claims.empty')}
        </Typography>
      )}

      {claims.map((claim) => (
        <Paper
          key={claim.id}
          variant="outlined"
          sx={{
            px: 3,
            py: 3,
            borderRadius: 2,
            position: 'relative',
            transition: 'border-color 0.2s',
            '&:hover': {borderColor: 'primary.main'},
            '&:hover .claim-delete-btn': {opacity: 1},
          }}
        >
          <Tooltip title={t('claims.remove')}>
            <IconButton
              className="claim-delete-btn"
              size="small"
              color="error"
              onClick={(): void => remove(claim.id)}
              sx={{position: 'absolute', top: 8, right: 8, opacity: 0, transition: 'opacity 0.2s'}}
            >
              <Trash2 size={16} />
            </IconButton>
          </Tooltip>

          <Box sx={{display: 'grid', gridTemplateColumns: {xs: '1fr', sm: '1fr 1fr'}, gap: 2}}>
            <TextField
              labelPlacement="top"
              label={t('claims.name')}
              size="small"
              value={claim.name}
              placeholder="given_name"
              error={nameErrors[claim.id] !== undefined}
              helperText={nameErrors[claim.id] ? t(`claims.errors.${nameErrors[claim.id]}`) : undefined}
              onChange={(e): void => update(claim.id, {name: e.target.value})}
            />
            <TextField
              labelPlacement="top"
              label={t('claims.displayName')}
              size="small"
              value={claim.displayName}
              placeholder="Given name"
              error={displayErrors.displayNames[claim.id] !== undefined}
              helperText={displayErrorText(t, displayErrors.displayNames[claim.id])}
              onChange={(e): void => update(claim.id, {displayName: e.target.value})}
            />
          </Box>
          <FormHelperText>{t('claims.nameHint')}</FormHelperText>

          <Stack spacing={1.5} sx={{mt: 2}}>
            <Typography variant="subtitle2">{t('claims.translations.title', 'Translations')}</Typography>
            <Typography variant="body2" color="text.secondary">
              {t(
                'claims.translations.description',
                'The display name in further languages. Wallets show the one matching the device language.',
              )}
            </Typography>
            {claim.translations.map((tr) => {
              const errors = displayErrors.translations[tr.id] ?? {};
              return (
                <Box
                  key={tr.id}
                  sx={{
                    display: 'grid',
                    gridTemplateColumns: {xs: '1fr', sm: '1fr 2fr auto'},
                    gap: 2,
                    alignItems: 'start',
                  }}
                >
                  <TextField
                    labelPlacement="top"
                    label={t('claims.translations.locale', 'Locale')}
                    size="small"
                    value={tr.locale}
                    placeholder="fr-FR"
                    error={errors.locale !== undefined}
                    helperText={displayErrorText(t, errors.locale)}
                    onChange={(e): void => updateTranslation(claim, tr.id, {locale: e.target.value})}
                  />
                  <TextField
                    labelPlacement="top"
                    label={t('claims.translations.name', 'Translated display name')}
                    size="small"
                    value={tr.name}
                    placeholder="Prénom"
                    error={errors.name !== undefined}
                    helperText={displayErrorText(t, errors.name)}
                    onChange={(e): void => updateTranslation(claim, tr.id, {name: e.target.value})}
                  />
                  <Tooltip title={t('claims.translations.remove', 'Remove translation')}>
                    <IconButton
                      aria-label={t('claims.translations.remove', 'Remove translation')}
                      size="small"
                      color="error"
                      onClick={(): void => removeTranslation(claim, tr.id)}
                      sx={{mt: 3.5}}
                    >
                      <Trash2 size={16} />
                    </IconButton>
                  </Tooltip>
                </Box>
              );
            })}
            {displayErrors.tooMany[claim.id] && (
              <FormHelperText error>{displayErrorText(t, displayErrors.tooMany[claim.id])}</FormHelperText>
            )}
            <Box>
              <Button
                variant="text"
                size="small"
                startIcon={<Plus size={16} />}
                onClick={(): void => addTranslation(claim)}
              >
                {t('claims.translations.add', 'Add translation')}
              </Button>
            </Box>
          </Stack>
        </Paper>
      ))}

      <Button
        variant="text"
        color="primary"
        startIcon={<Plus size={16} />}
        onClick={add}
        fullWidth
        sx={{
          py: 1.5,
          border: '1px dashed',
          borderColor: 'divider',
          '&:hover': {border: '1px dashed', borderColor: 'primary.main'},
        }}
      >
        {t('claims.add')}
      </Button>
    </Stack>
  );
}
