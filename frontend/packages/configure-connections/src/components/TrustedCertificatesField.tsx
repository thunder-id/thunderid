// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {
  Box,
  Button,
  FormHelperText,
  FormLabel,
  IconButton,
  Stack,
  TextField,
  Tooltip,
  Typography,
} from '@wso2/oxygen-ui';
import {Plus, Trash2} from '@wso2/oxygen-ui-icons-react';
import type {JSX} from 'react';
import {useTranslation} from 'react-i18next';
import type {TrustedCertificate} from '../models/connection';
import {decodeCertificates, encodeCertificates, MAX_TRUSTED_CERTIFICATES} from '../utils/connectionFormMapping';

interface TrustedCertificatesFieldProps {
  id: string;
  label: string;
  /** The certificate list, JSON-encoded as the form state holds it. */
  value: string;
  hint?: string;
  error?: string;
  onChange: (value: string) => void;
}

/**
 * Editable list of a credential issuer's trusted certificates. A stored certificate shows its name
 * only, since the PEM is write-only; a newly added one takes a name and a PEM.
 */
export default function TrustedCertificatesField({
  id,
  label,
  value,
  hint = undefined,
  error = undefined,
  onChange,
}: TrustedCertificatesFieldProps): JSX.Element {
  const {t} = useTranslation('connections');
  const certificates: TrustedCertificate[] = decodeCertificates(value);

  const update = (next: TrustedCertificate[]): void => onChange(encodeCertificates(next));
  const edit = (index: number, change: Partial<TrustedCertificate>): void =>
    update(certificates.map((entry, i) => (i === index ? {...entry, ...change} : entry)));

  return (
    <Box id={id} role="group" aria-labelledby={`${id}-label`}>
      <FormLabel id={`${id}-label`} required>
        {label}
      </FormLabel>
      <Stack spacing={2} sx={{mt: 1}}>
        {certificates.map((entry, index) => {
          const isStored: boolean = entry.certificate === undefined;
          // A new row has no name yet, so its position names it.
          const removeLabel: string = t('form.fields.certificate.remove', 'Remove certificate {{name}}', {
            name: entry.name.trim() || String(index + 1),
          });
          return (
            <Stack
              // The rows are positional and carry no ID, so the index is their identity.
              // eslint-disable-next-line react/no-array-index-key
              key={index}
              direction="row"
              spacing={1}
              data-testid={`certificate-row-${index}`}
              sx={{alignItems: 'flex-start'}}
            >
              <Stack spacing={1} sx={{flex: 1}}>
                <TextField
                  fullWidth
                  size="small"
                  label={t('form.fields.certificateName.label', 'Certificate name')}
                  value={entry.name}
                  required={!isStored}
                  disabled={isStored}
                  onChange={(e) => edit(index, {name: e.target.value})}
                />
                {isStored ? (
                  <Typography variant="caption" sx={{color: 'text.secondary'}}>
                    {t('form.fields.certificate.stored', 'Stored. The certificate cannot be shown again.')}
                  </Typography>
                ) : (
                  <TextField
                    fullWidth
                    multiline
                    minRows={4}
                    label={t('form.fields.certificate.label', 'Certificate (PEM)')}
                    placeholder="-----BEGIN CERTIFICATE-----"
                    required
                    value={entry.certificate ?? ''}
                    onChange={(e) => edit(index, {certificate: e.target.value})}
                    slotProps={{htmlInput: {sx: {fontFamily: 'monospace'}}}}
                  />
                )}
              </Stack>
              <Tooltip title={removeLabel}>
                <IconButton aria-label={removeLabel} onClick={() => update(certificates.filter((_, i) => i !== index))}>
                  <Trash2 size={16} />
                </IconButton>
              </Tooltip>
            </Stack>
          );
        })}
        <Box>
          <Button
            size="small"
            startIcon={<Plus size={14} />}
            disabled={certificates.length >= MAX_TRUSTED_CERTIFICATES}
            onClick={() => update([...certificates, {name: '', certificate: ''}])}
          >
            {t('form.fields.certificate.add', 'Add certificate')}
          </Button>
        </Box>
      </Stack>
      {(error ?? hint) && <FormHelperText error={Boolean(error)}>{error ?? hint}</FormHelperText>}
    </Box>
  );
}
