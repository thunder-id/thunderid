// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {SettingsCard} from '@thunderid/components';
import {FormControl, FormHelperText, FormLabel, Stack, Switch, TextField, Typography} from '@wso2/oxygen-ui';
import type {JSX} from 'react';
import {useTranslation} from 'react-i18next';
import ConnectionConstants from '../constants/connection-constants';
import type {UserIdMapping} from '../models/connection';
import type {UserIdMappingErrors} from '../utils/userIdMapping';

export interface UserIdSectionProps {
  userId?: UserIdMapping;
  errors?: UserIdMappingErrors;
  onChange: (userId: UserIdMapping | undefined) => void;
}

/**
 * Sets whether a user created by a sign-in through the connection gets their ID from an external
 * attribute instead of a generated one.
 */
export default function UserIdSection({
  userId = undefined,
  errors = undefined,
  onChange,
}: UserIdSectionProps): JSX.Element {
  const {t} = useTranslation('connections');
  const toggleLabel: string = t('attributeMapping.userId.toggle.label', 'Use an external attribute as the user ID');

  const attributeHints: Record<NonNullable<UserIdMappingErrors['externalAttribute']>, string> = {
    required: t('attributeMapping.userId.externalAttribute.required', 'Enter an external attribute.'),
    metadata: t(
      'attributeMapping.userId.externalAttribute.metadata',
      'This attribute describes the token, not the user. Use another one.',
    ),
    overwritten: t(
      'attributeMapping.userId.externalAttribute.overwritten',
      'An attribute mapping writes to this attribute. Use another one, or change the mapping.',
    ),
  };

  return (
    <SettingsCard
      title={t('attributeMapping.userId.title', 'User ID')}
      description={t(
        'attributeMapping.userId.description',
        'Choose the ID a user gets when a sign-in creates their account.',
      )}
    >
      <Stack direction="column" spacing={3}>
        <Stack direction="row" spacing={2} sx={{alignItems: 'center', justifyContent: 'space-between'}}>
          <Typography variant="subtitle2">{toggleLabel}</Typography>
          <Switch
            checked={userId !== undefined}
            onChange={(e) =>
              onChange(e.target.checked ? {externalAttribute: ConnectionConstants.SUBJECT_ATTRIBUTE} : undefined)
            }
            slotProps={{input: {role: 'switch', 'aria-label': toggleLabel}}}
          />
        </Stack>
        {userId && (
          <>
            <FormControl fullWidth error={Boolean(errors?.externalAttribute)}>
              <FormLabel htmlFor="user-id-external-attribute">
                {t('attributeMapping.externalAttribute.label', 'External attribute')}
              </FormLabel>
              <TextField
                id="user-id-external-attribute"
                fullWidth
                value={userId.externalAttribute}
                error={Boolean(errors?.externalAttribute)}
                onChange={(e) => onChange({...userId, externalAttribute: e.target.value})}
                slotProps={{htmlInput: {'aria-describedby': 'user-id-external-attribute-hint'}}}
              />
              <FormHelperText id="user-id-external-attribute-hint">
                {errors?.externalAttribute
                  ? attributeHints[errors.externalAttribute]
                  : t(
                      'attributeMapping.userId.externalAttribute.hint',
                      'Use an attribute that is unique to each user and never changes, such as sub. A sign-in that sends no usable value creates no account.',
                    )}
              </FormHelperText>
            </FormControl>
            <FormControl fullWidth error={Boolean(errors?.prefix)}>
              <FormLabel htmlFor="user-id-prefix">
                {t('attributeMapping.userId.prefix.label', 'Prefix (optional)')}
              </FormLabel>
              <TextField
                id="user-id-prefix"
                fullWidth
                value={userId.prefix ?? ''}
                error={Boolean(errors?.prefix)}
                onChange={(e) => onChange({...userId, prefix: e.target.value})}
                slotProps={{htmlInput: {'aria-describedby': 'user-id-prefix-hint'}}}
              />
              <FormHelperText id="user-id-prefix-hint">
                {errors?.prefix
                  ? t(
                      'attributeMapping.userId.prefix.invalid',
                      'Use only letters, digits and - _ . : @ |, with fewer than {{max}} characters.',
                      {max: ConnectionConstants.MAX_USER_ID_LENGTH},
                    )
                  : t(
                      'attributeMapping.userId.prefix.hint',
                      'The ID can have up to {{max}} characters, including the prefix. Existing users keep their ID.',
                      {max: ConnectionConstants.MAX_USER_ID_LENGTH},
                    )}
              </FormHelperText>
            </FormControl>
          </>
        )}
      </Stack>
    </SettingsCard>
  );
}
